package nativeui

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"neoread.local/server/cmd/neoread-macos/nativeclient"
	"neoread.local/server/cmd/neoread-macos/pdfslot"
	"neoread.local/server/internal/neoread"
)

func renderReaderHost(app *AppStore) {
	c := ui.Current()
	bar := c.TitleBar()

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(colorBg)).Children(func() {
		// Top multi-document tab bar reserving macOS traffic lights room.
		ui.Row().DragWindow().Style(s.Dynamic(func() s.Attr {
			b := bar.Get()
			h := max(b.Height, 42)
			left := b.Left + 10
			if left < 12 {
				left = 12
			}
			return s.Of(
				s.Width(s.Fill),
				s.Height(h),
				s.Padding(0, 10, 0, left),
				s.Gap(8),
				s.Align(s.Center),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(colorBorderSubtle),
				s.Background(colorSidebarBg),
			)
		})).Children(func() {
			ui.Button(func() string { return tr(app.Lang.Get(), "书库", "Library") }).
				Label("返回书库").
				OnClick(func() { app.ReturnToLibrary() })

			// Reorderable, closable document tab bar.
			tabs := ui.TabsBase(app.ActiveTab)
			tabs.Reorder(func(from, to int) {
				next := ui.MoveItems(app.OpenTabs.Peek(), []int{from}, to)
				app.OpenTabs.Set(next)
				if to >= 0 && to < len(next) {
					app.ActiveTab.Set(to)
					app.ReaderFocus.Set(next[to].DocID)
				}
			})
			tabs.OnClose(func(i int) {
				app.CloseTab(i)
			})
			tabs.List.Style(
				s.Direction(s.Horizontal),
				s.Gap(4),
				s.Grow(1),
				s.Align(s.Center),
				s.Overflow(s.ScrollX),
			).ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: 3, ThumbWidth: 3}).Children(func() {
				ui.For(app.OpenTabs, func(t OpenTab) string { return t.DocID }, func(tab OpenTab) {
					tabs.Tab().
						Label(tab.Title).
						Style(s.Of(
							s.Direction(s.Horizontal),
							s.Align(s.Center),
							s.Gap(6),
							s.Padding(5, 10, 5, 10),
							s.Radius(7),
							s.FontSize(12),
							s.Background(colorSurface),
							s.Checked(s.Background(colorBg), s.BorderWidth(1), s.BorderColor(colorBorder)),
							s.Hover(s.Background(colorSurfaceHover)),
						)).
						OnClick(func() {
							app.ReaderFocus.Set(tab.DocID)
						}).
						ContextMenu(func(m *ui.Menu) {
							m.Item("关闭当前标签").OnClick(func() {
								for i, item := range app.OpenTabs.Peek() {
									if item.DocID == tab.DocID {
										app.CloseTab(i)
										return
									}
								}
							})
							m.Item("关闭其他标签").OnClick(func() {
								app.OpenTabs.Set([]OpenTab{tab})
								app.ActiveTab.Set(0)
								app.ReaderFocus.Set(tab.DocID)
							})
							m.Separator()
							m.Item("返回书库").OnClick(func() { app.ReturnToLibrary() })
						}).
						Children(func() {
							ui.Text(tab.Title).Style(s.FontSize(12), s.NoWrap(true), s.MaxWidth(180))
							tabs.CloseButton().Label("关闭标签 " + tab.Title).Style(s.Padding(0, 3, 0, 3), s.Radius(4), s.Hover(s.Background(colorSurfaceActive))).Children(func() {
								ui.Text("×").Style(s.FontSize(12), s.TextColor(colorInkMuted))
							})
						})
				})
			})

			ui.Button("+").Label("打开新文档").OnClick(func() {
				app.QuickFindOpen.Set(true)
			})
			ui.Button(func() string { return tr(app.Lang.Get(), "设置", "Settings") }).
				Label("阅读器打开设置").
				OnClick(func() { app.SettingsOpen.Set(true) })
		})

		// Sync ReaderFocus whenever ActiveTab index changes via keyboard arrows.
		ui.Watch(app.ActiveTab.Get, func(idx, _ int) {
			list := app.OpenTabs.Peek()
			if idx >= 0 && idx < len(list) && app.ReaderFocus.Peek() != list[idx].DocID {
				app.ReaderFocus.Set(list[idx].DocID)
			}
		})

		// Active document workspace keyed by ReaderFocus.
		ui.Box().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.DynamicOn(app.ReaderFocus.Get, func(docID string) {
				doc, ok := app.DocumentByID(docID)
				if !ok {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
						ui.Text("未打开 PDF 文档").Style(styleSubtitle)
						ui.PrimaryButton("返回书库").OnClick(func() { app.ReturnToLibrary() })
					})
					return
				}
				renderDocumentWorkspace(app, doc)
			})
		})
	})
}

func renderDocumentWorkspace(app *AppStore, doc neoread.Document) {
	c := ui.Current()
	leftOpen := ui.NewSignal(true)
	leftWidth := ui.NewSignal[float32](220)
	leftTab := ui.NewSignal(0) // 0=目录, 1=批注, 2=搜索

	rightOpen := ui.NewSignal(true)
	rightWidth := ui.NewSignal[float32](310)

	initialLoc := DecodePDFLocation(doc.Progress)
	if pp := app.PendingPage.Peek(); pp > 0 {
		initialLoc.Page = pp
	}
	currentPage := ui.NewSignal(initialLoc.Page)
	pageCount := ui.NewSignal(1)
	zoomPct := ui.NewSignal(100)
	fitWidth := ui.NewSignal(true)
	initialTheme := "light"
	if app.Appearance.Peek() == "dark" {
		initialTheme = "dark"
	} else if app.Appearance.Peek() == "sepia" {
		initialTheme = "sepia"
	}
	readerTheme := ui.NewSignal(initialTheme)

	tocItems := ui.NewSignalFunc([]pdfslot.TOCItem{}, nil)
	annotations := ui.NewSignalFunc([]neoread.Annotation{}, nil)
	activeAnnID := ui.NewSignal("")
	hoveredAnnID := ui.NewSignal("")
	annKindFilter := ui.NewSignal("") // "" | highlight | note | question | bookmark
	annSearch := ui.NewSignal("")
	docSearchQuery := ui.NewSignal("")
	docSearchHits := ui.NewSignalFunc([]pdfslot.SearchResult{}, nil)
	selectionSig := ui.NewSignalFunc(pdfslot.Selection{}, nil)
	assistance := ui.NewSignal(nativeclient.AssistanceState{})
	backStack := ui.NewSignalFunc([]pdfslot.Location{}, nil)

	noteBody := ui.NewSignal("")
	noteDirty := ui.NewSignal(false)
	noteSaving := ui.NewSignal(false)

	var (
		ctrl       pdfslot.Controller
		blocksMu   sync.RWMutex
		blocksList []pdfslot.Block
		blocksByID = map[string]pdfslot.Block{}
	)

	buildThemeConfig := func(mode string, cfg map[string]any) pdfslot.ThemeConfig {
		return pdfslot.ThemeConfig{
			Mode:          mode,
			DarkContrast:  settingString(cfg, "pdfDarkContrast", "soft"),
			DarkImageMode: settingString(cfg, "pdfDarkImageMode", "preserve"),
		}
	}

	toSlotAnnotations := func(list []neoread.Annotation) []pdfslot.Annotation {
		out := make([]pdfslot.Annotation, 0, len(list))
		for _, a := range list {
			out = append(out, pdfslot.Annotation{
				ID:       a.ID,
				Kind:     a.Kind,
				Location: DecodePDFLocation(a.Location),
				Quote:    a.Quote,
				Note:     a.Note,
				Color:    a.Color,
				Card:     DecodeAnnotationCard(a.Card),
			})
		}
		return out
	}

	toSlotBlocks := func(list []neoread.PDFBlock) []pdfslot.Block {
		out := make([]pdfslot.Block, 0, len(list))
		for _, b := range list {
			var lines []pdfslot.OCRLine
			if len(b.OCRLines) > 0 {
				lines = make([]pdfslot.OCRLine, len(b.OCRLines))
				for i, l := range b.OCRLines {
					lines[i] = pdfslot.OCRLine{
						Text: l.Text,
						Bounds: pdfslot.Rect{
							X: l.Bounds.X, Y: l.Bounds.Y, Width: l.Bounds.Width, Height: l.Bounds.Height,
						},
					}
				}
			}
			labelLower := strings.ToLower(strings.TrimSpace(b.Label))
			isImg := b.Image != "" || labelLower == "figure" || labelLower == "table" || labelLower == "image"
			out = append(out, pdfslot.Block{
				ID:       b.ID,
				Page:     b.Page,
				Label:    b.Label,
				Bounds:   pdfslot.Rect{X: b.Bounds.X, Y: b.Bounds.Y, Width: b.Bounds.Width, Height: b.Bounds.Height},
				Text:     b.Text,
				OCR:      b.OCR,
				OCRLines: lines,
				IsImage:  isImg,
				Caption:  b.Caption,
			})
		}
		return out
	}

	// Hydrate real annotations, layout blocks (figure/OCR), note, and translation/assistance state from backend.
	if app.Client != nil {
		go func(id string) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if list, err := app.Client.ListAnnotations(ctx, id); err == nil {
				app.PostUI(func() {
					annotations.Set(list)
					if ctrl != nil {
						ctrl.SetAnnotations(toSlotAnnotations(list))
						if annID := app.PendingAnnotation.Peek(); annID != "" {
							for _, a := range list {
								if a.ID == annID {
									_ = ctrl.JumpToAnnotation(DecodePDFLocation(a.Location))
									app.PendingAnnotation.Set("")
									break
								}
							}
						}
					}
				})
			}
			if rawBlocks, err := app.Client.ListBlocks(ctx, id); err == nil && len(rawBlocks) > 0 {
				slotBlocks := toSlotBlocks(rawBlocks)
				m := make(map[string]pdfslot.Block, len(slotBlocks))
				for _, b := range slotBlocks {
					m[b.ID] = b
				}
				blocksMu.Lock()
				blocksList = slotBlocks
				blocksByID = m
				blocksMu.Unlock()
				app.PostUI(func() {
					if rich, ok := ctrl.(pdfslot.RichController); ok {
						rich.SetBlocks(slotBlocks)
					}
				})
			}
			if note, err := app.Client.GetNote(ctx, id); err == nil {
				app.PostUI(func() {
					if !noteDirty.Peek() {
						noteBody.Set(note.Body)
						noteDirty.Set(false)
					}
				})
			}
			if st, err := app.Client.GetAssistance(ctx, id); err == nil {
				app.PostUI(func() { assistance.Set(st) })
			}
		}(doc.ID)
	}

	saveNoteNow := func() {
		body := noteBody.Peek()
		if app.Client == nil {
			noteDirty.Set(false)
			app.ClearNoteDirty(doc.ID)
			app.Notify("笔记已保存", false)
			return
		}
		noteSaving.Set(true)
		go func(id, text string) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, err := app.Client.SaveNote(ctx, id, text)
			app.PostUI(func() {
				noteSaving.Set(false)
				if err != nil {
					app.Notify(err.Error(), true)
					return
				}
				noteDirty.Set(false)
				app.ClearNoteDirty(id)
				app.Notify("笔记已保存", false)
			})
		}(doc.ID, body)
	}

	createAnnotation := func(kind, quote, note, color string, loc pdfslot.Location) {
		ann := neoread.Annotation{
			ID:         fmt.Sprintf("ann-%d", time.Now().UnixNano()),
			DocumentID: doc.ID,
			Kind:       kind,
			Location:   EncodePDFLocation(loc),
			Quote:      quote,
			Note:       note,
			Color:      color,
			CreatedAt:  time.Now().UTC().Format(time.RFC3339),
		}
		if app.Client == nil {
			next := append(slices.Clone(annotations.Peek()), ann)
			annotations.Set(next)
			if ctrl != nil {
				ctrl.SetAnnotations(toSlotAnnotations(next))
			}
			app.Notify("已添加批注", false)
			return
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			saved, err := app.Client.SaveAnnotation(ctx, doc.ID, ann)
			if err != nil {
				app.Notify(err.Error(), true)
				return
			}
			app.PostUI(func() {
				next := append(slices.Clone(annotations.Peek()), saved)
				annotations.Set(next)
				if ctrl != nil {
					ctrl.SetAnnotations(toSlotAnnotations(next))
				}
				app.Notify("已添加批注", false)
			})
		}()
	}

	deleteAnnotation := func(annID string) {
		if app.Client == nil {
			next := slices.DeleteFunc(slices.Clone(annotations.Peek()), func(a neoread.Annotation) bool { return a.ID == annID })
			annotations.Set(next)
			if ctrl != nil {
				ctrl.SetAnnotations(toSlotAnnotations(next))
			}
			return
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := app.Client.DeleteAnnotation(ctx, doc.ID, annID); err != nil {
				app.Notify(err.Error(), true)
				return
			}
			list, err := app.Client.ListAnnotations(ctx, doc.ID)
			if err == nil {
				app.PostUI(func() {
					annotations.Set(list)
					if ctrl != nil {
						ctrl.SetAnnotations(toSlotAnnotations(list))
					}
				})
			}
		}()
	}

	undoAnnotation := func() {
		if app.Client == nil {
			app.Notify("已撤销批注操作", false)
			return
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := app.Client.UndoAnnotation(ctx, doc.ID); err != nil {
				app.Notify(err.Error(), true)
				return
			}
			if list, err := app.Client.ListAnnotations(ctx, doc.ID); err == nil {
				app.PostUI(func() {
					annotations.Set(list)
					if ctrl != nil {
						ctrl.SetAnnotations(toSlotAnnotations(list))
					}
				})
			}
		}()
	}

	// Shortcuts scoped to the active reading workspace (follows Settings -> Shortcuts).
	saveShortcutMemo := ui.NewMemo(func() string {
		return app.Shortcuts.Get()["saveNote"]
	})
	ui.DynamicOn(saveShortcutMemo.Get, func(raw string) {
		ks := ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyS}
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			if parsed, err := ui.ParseKeyShortcut(trimmed); err == nil && parsed.Key != 0 {
				ks = parsed
			}
		}
		ui.Shortcut(ks.Mods, ks.Key, func() { saveNoteNow() })
	})

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// Reading toolbar (compact, single-line, zero clipping even at 1000px width).
		ui.Row().Style(s.Of(styleToolbar, s.Gap(6))).Children(func() {
			ui.Button(func() string {
				if leftOpen.Get() {
					return "目录"
				}
				return "显示目录"
			}).Label("切换目录面板").Style(s.Shrink(0)).OnClick(func() { leftOpen.Update(func(v bool) bool { return !v }) })

			ui.Divider()

			ui.Button("‹").Label("工具栏上一页").Style(s.Shrink(0)).OnClick(func() {
				if ctrl != nil {
					_ = ctrl.Previous()
				}
			})
			ui.Textf("%d / %d", currentPage, pageCount).Style(s.Of(styleMuted, s.NoWrap(true), s.Shrink(0), s.Padding(0, 2, 0, 2)))
			ui.Button("›").Label("工具栏下一页").Style(s.Shrink(0)).OnClick(func() {
				if ctrl != nil {
					_ = ctrl.Next()
				}
			})

			ui.Show(func() bool { return len(backStack.Get()) > 0 }, func() {
				ui.Button(func() string {
					st := backStack.Get()
					if len(st) == 0 {
						return "返回"
					}
					return fmt.Sprintf("← 返回 p.%d", st[len(st)-1].Page)
				}).Label("返回上一跳转位置").Style(s.Shrink(0)).OnClick(func() {
					st := backStack.Peek()
					if len(st) == 0 || ctrl == nil {
						return
					}
					prev := st[len(st)-1]
					backStack.Set(slices.Clone(st[:len(st)-1]))
					_ = ctrl.GoTo(prev)
				})
			})

			ui.Divider()

			ui.Button("−").Label("缩小阅读视图").Style(s.Shrink(0)).OnClick(func() {
				if ctrl != nil {
					next := max(0.5, ctrl.CurrentZoom()-0.15)
					ctrl.SetZoom(next, false)
				}
			})
			ui.Button(func() string {
				if fitWidth.Get() {
					return "适宽"
				}
				return fmt.Sprintf("%d%%", zoomPct.Get())
			}).Label("适应页面宽度").Style(s.Shrink(0)).OnClick(func() {
				if ctrl != nil {
					ctrl.SetZoom(1.0, true)
				}
			})
			ui.Button("+").Label("放大阅读视图").Style(s.Shrink(0)).OnClick(func() {
				if ctrl != nil {
					next := min(3.0, ctrl.CurrentZoom()+0.15)
					ctrl.SetZoom(next, false)
				}
			})

			ui.Spacer()

			ui.SearchField(docSearchQuery).Placeholder("文内搜索…").OnSubmit(func() {
				if ctrl == nil {
					return
				}
				hits, err := ctrl.Search(docSearchQuery.Peek())
				if err != nil {
					app.Notify(err.Error(), true)
					return
				}
				docSearchHits.Set(hits)
				leftOpen.Set(true)
				leftTab.Set(2)
			}).Label("文档内搜索").Style(s.Width(136), s.Shrink(0))

			ui.SelectNamed(readerTheme, []string{"light", "sepia", "dark"}, func(v string) string {
				switch v {
				case "sepia":
					return "护眼"
				case "dark":
					return "深色"
				default:
					return "浅色"
				}
			}).Label("阅读器主题").Style(s.Width(76), s.Shrink(0))
			readerPrefsMemo := ui.NewMemoFunc(func() struct {
				theme       pdfslot.ThemeConfig
				alwaysCards bool
			} {
				cfg := app.Settings.Get()
				return struct {
					theme       pdfslot.ThemeConfig
					alwaysCards bool
				}{
					theme:       buildThemeConfig(readerTheme.Get(), cfg),
					alwaysCards: settingBool(cfg, "alwaysShowNoteCards", false),
				}
			}, nil)
			ui.Watch(readerPrefsMemo.Get, func(next, _ struct {
				theme       pdfslot.ThemeConfig
				alwaysCards bool
			}) {
				if ctrl != nil {
					ctrl.SetTheme(next.theme)
					if rich, ok := ctrl.(pdfslot.RichController); ok {
						rich.SetAlwaysShowCards(next.alwaysCards, 0.85)
					}
				}
			})

			ui.Button(func() string {
				st := assistance.Get()
				if st.IsActive() {
					if st.TranslationsTotal > 0 {
						return fmt.Sprintf("暂停 (%d/%d)", st.TranslationsDone, st.TranslationsTotal)
					}
					return "暂停翻译"
				}
				if st.Status == "paused" {
					return "继续翻译"
				}
				return "翻译"
			}).Label("双语翻译").Style(s.Shrink(0)).OnClick(func() {
				cur := assistance.Peek()
				action := "start"
				if cur.IsActive() {
					action = "pause"
				} else if cur.Status == "paused" {
					action = "resume"
				}
				if app.Client == nil {
					nextStatus := "running"
					if action == "pause" {
						nextStatus = "paused"
					}
					assistance.Set(nativeclient.AssistanceState{Enabled: action != "pause", Status: nextStatus})
					return
				}
				go func(act string) {
					ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
					defer cancel()
					st, err := app.Client.SetAssistance(ctx, doc.ID, act)
					if err != nil {
						app.Notify(err.Error(), true)
						return
					}
					app.PostUI(func() { assistance.Set(st) })
				}(action)
			})

			ui.Button("重解析").Style(s.Shrink(0)).OnClick(func() { reparseDocumentAsync(app, doc.ID) })

			ui.Button("导出").Label("导出…").Style(s.Shrink(0)).OnClick(func() {
				app.DialogDocID.Set(doc.ID)
				app.ActiveDialog.Set("export-doc")
			})

			ui.Button(func() string {
				if rightOpen.Get() {
					return "笔记"
				}
				return "显示笔记"
			}).Label("切换笔记面板").Style(s.Shrink(0)).OnClick(func() { rightOpen.Update(func(v bool) bool { return !v }) })
		})

		// Active PDF selection bar (appears when PDF reader reports a selection and selectionToolsEnabled is on).
		ui.Show(func() bool {
			return selectionSig.Get().Active && settingBool(app.Settings.Get(), "selectionToolsEnabled", true)
		}, func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(6, 12, 6, 12), s.Gap(8), s.Align(s.Center), s.Background(colorBrandSoft), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorBorder)).Children(func() {
				ui.Text(func() string {
					sel := selectionSig.Get()
					txt := sel.Text
					if len([]rune(txt)) > 64 {
						txt = string([]rune(txt)[:64]) + "…"
					}
					prefix := fmt.Sprintf("选区 (p.%d)", sel.Location.Page)
					if sel.FromOCR {
						prefix = fmt.Sprintf("OCR 选区 (p.%d)", sel.Location.Page)
					}
					return fmt.Sprintf("%s: %s", prefix, txt)
				}).Style(s.FontSize(12), s.TextColor(colorInk), s.Grow(1))

				ui.Button("高亮").OnClick(func() {
					sel := selectionSig.Peek()
					color := settingString(app.Settings.Peek(), "highlightColorYellow", "#f6d365")
					createAnnotation("highlight", sel.Text, "", color, sel.Location)
					if ctrl != nil {
						ctrl.ClearSelection()
					}
				})
				ui.Button("记为批注").OnClick(func() {
					sel := selectionSig.Peek()
					color := settingString(app.Settings.Peek(), "highlightColorBlue", "#93c5fd")
					createAnnotation("note", sel.Text, "", color, sel.Location)
					leftOpen.Set(true)
					leftTab.Set(1)
					if ctrl != nil {
						ctrl.ClearSelection()
					}
				})
				ui.Button("引用到笔记").OnClick(func() {
					sel := selectionSig.Peek()
					snippet := fmt.Sprintf("\n> %s (p. %d)\n\n", strings.TrimSpace(sel.Text), sel.Location.Page)
					next := noteBody.Peek() + snippet
					noteBody.Set(next)
					noteDirty.Set(true)
					app.MarkNoteDirty(doc.ID, next)
					rightOpen.Set(true)
					if ctrl != nil {
						ctrl.ClearSelection()
					}
				})
				ui.Button("复制").OnClick(func() {
					c.WriteClipboard(selectionSig.Peek().Text)
					app.Notify("已复制选区文本", false)
				})
				ui.Button("清除").OnClick(func() {
					if ctrl != nil {
						ctrl.ClearSelection()
					}
				})
			})
		})

		// Non-intrusive annotation hover preview bar (shown on PDF annotation hover without stealing sidebar tab focus).
		hoveredAnnMemo := ui.NewMemoFunc(func() *neoread.Annotation {
			id := hoveredAnnID.Get()
			if id == "" {
				return nil
			}
			for _, a := range annotations.Get() {
				if a.ID == id {
					cp := a
					return &cp
				}
			}
			return nil
		}, nil)
		ui.Show(func() bool {
			return !selectionSig.Get().Active && hoveredAnnMemo.Get() != nil
		}, func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(5, 12, 5, 12), s.Gap(8), s.Align(s.Center), s.Background(colorSurface), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorBorder)).Children(func() {
				ui.Text(func() string {
					ann := hoveredAnnMemo.Get()
					if ann == nil {
						return ""
					}
					loc := DecodePDFLocation(ann.Location)
					summary := strings.TrimSpace(ann.Note)
					if summary == "" {
						summary = strings.TrimSpace(ann.Quote)
					}
					if len([]rune(summary)) > 72 {
						summary = string([]rune(summary)[:72]) + "…"
					}
					return fmt.Sprintf("批注悬停 (%s · p.%d): %s", annotationKindLabel(ann.Kind), loc.Page, summary)
				}).Style(s.FontSize(12), s.TextColor(colorInkSecondary), s.Grow(1))
				ui.Button("定位到批注").OnClick(func() {
					if ann := hoveredAnnMemo.Peek(); ann != nil {
						activeAnnID.Set(ann.ID)
						leftOpen.Set(true)
						leftTab.Set(1)
					}
				})
			})
		})

		// Three-pane split: Left (TOC / Annotations / Search) | Center (PDF Slot) | Right (Note Editor).
		ui.Split(leftWidth, func() {
			renderReaderLeftPanel(leftTab, tocItems, annotations, activeAnnID, hoveredAnnID, annKindFilter, annSearch, docSearchHits, func(loc pdfslot.Location) {
				if ctrl != nil {
					_ = ctrl.GoTo(loc)
				}
			}, func(hit pdfslot.SearchResult) {
				if ctrl != nil {
					_ = ctrl.GoTo(hit.Location)
					ctrl.FlashLocation(hit.Location, hit.Excerpt)
				}
			}, func(a neoread.Annotation) {
				activeAnnID.Set(a.ID)
				if ctrl != nil {
					_ = ctrl.JumpToAnnotation(DecodePDFLocation(a.Location))
				}
			}, func() {
				page := currentPage.Peek()
				createAnnotation("bookmark", fmt.Sprintf("第 %d 页书签", page), "", "#c96442", pdfslot.Location{Page: page})
			}, deleteAnnotation, undoAnnotation)
		}, func() {
			ui.Split(rightWidth, func() {
				// Center: PDF Reader Slot mount point.
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					filePath := ""
					if app.Host != nil {
						filePath = app.Host.DocumentFilePath(doc)
					}
					var fallbackTOC []pdfslot.TOCItem
					if _, isPlaceholder := app.PDFSlot.(pdfslot.PlaceholderProvider); isPlaceholder {
						fallbackTOC = []pdfslot.TOCItem{
							{ID: "toc-1", Depth: 0, Label: "1. 摘要 / 引言", Location: pdfslot.Location{Page: 1}},
							{ID: "toc-2", Depth: 0, Label: "2. 方法与架构", Location: pdfslot.Location{Page: 3}},
							{ID: "toc-3", Depth: 0, Label: "3. 实验与结论", Location: pdfslot.Location{Page: 6}},
						}
					}
					cfg := app.Settings.Peek()
					blocksMu.RLock()
					initialBlocks := append([]pdfslot.Block(nil), blocksList...)
					blocksMu.RUnlock()
					mounted, err := app.PDFSlot.Mount(pdfslot.MountOptions{
						DocumentID:      doc.ID,
						Title:           docDisplayTitle(doc),
						FilePath:        filePath,
						InitialLoc:      initialLoc,
						InitialZoom:     1.0,
						FitWidth:        true,
						Theme:           buildThemeConfig(readerTheme.Peek(), cfg),
						Annotations:     toSlotAnnotations(annotations.Peek()),
						TOC:             fallbackTOC,
						Blocks:          initialBlocks,
						AlwaysShowCards: settingBool(cfg, "alwaysShowNoteCards", false),
						CardOpacity:     0.85,
					})
					if err != nil {
						ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Text("无法挂载 PDF 阅读器：" + err.Error()).Style(s.TextColor(colorDanger))
						})
						return
					}
					ctrl = mounted
					app.RegisterController(doc.ID, ctrl)
					if app.PendingPage.Peek() > 0 {
						c.Post(func() { app.PendingPage.Set(0) })
					}
					if pc := ctrl.PageCount(); pc > 0 {
						c.Post(func() { pageCount.Set(pc) })
					}
					if items, err := ctrl.GetTOC(); err == nil {
						c.Post(func() { tocItems.Set(items) })
					}

					locSub := ctrl.OnLocation(func(loc pdfslot.Location, pct float64) {
						app.MarkProgressDirty(doc.ID, loc, pct)
						c.Post(func() { currentPage.Set(loc.Page) })
					})
					zoomSub := ctrl.OnZoom(func(z float64, fw bool) {
						c.Post(func() {
							zoomPct.Set(int(z * 100))
							fitWidth.Set(fw)
						})
					})
					selSub := ctrl.OnSelection(func(sel pdfslot.Selection) {
						c.Post(func() {
							selectionSig.Set(sel)
							if sel.Active && settingBool(app.Settings.Peek(), "selectionAutoCopy", false) {
								c.WriteClipboard(sel.Text)
							}
						})
					})
					annClickSub := ctrl.OnAnnotationClick(func(ids []string) {
						if len(ids) == 0 {
							return
						}
						targetID := ids[0]
						c.Post(func() {
							activeAnnID.Set(targetID)
							leftOpen.Set(true)
							leftTab.Set(1)
						})
					})
					linkSub := ctrl.OnExternalLink(func(rawURL string) {
						if app.Host != nil {
							_ = app.Host.OpenExternalURL(rawURL)
						}
					})

					var extraClosers []func()
					if rich, ok := ctrl.(pdfslot.RichController); ok {
						annHoverSub := rich.OnAnnotationHover(func(ids []string) {
							nextID := ""
							if len(ids) > 0 {
								nextID = ids[0]
							}
							c.Post(func() {
								if hoveredAnnID.Peek() != nextID {
									hoveredAnnID.Set(nextID)
								}
							})
						})
						cardSub := rich.OnAnnotationCardChanged(func(annID string, card pdfslot.AnnotationCard) {
							payload := EncodeAnnotationCard(card)
							rawCard, _ := json.Marshal(payload)
							c.Post(func() {
								cur := slices.Clone(annotations.Peek())
								for i := range cur {
									if cur[i].ID == annID {
										cur[i].Card = rawCard
										break
									}
								}
								annotations.Set(cur)
							})
							if app.Client != nil {
								go func(id string, p map[string]any) {
									ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
									defer cancel()
									if _, err := app.Client.UpdateAnnotationCard(ctx, doc.ID, id, p); err != nil {
										app.LogDiagnostic("warn", "native.annotation.card_save_failed", err.Error(), map[string]any{"docId": doc.ID, "annotationId": id})
									}
								}(annID, payload)
							}
						})
						actionSub := rich.OnBlockAction(func(blockID, action string) {
							blocksMu.RLock()
							blk, hasBlk := blocksByID[blockID]
							blocksMu.RUnlock()
							switch action {
							case "copy":
								txt := strings.TrimSpace(blk.Text)
								if txt == "" {
									txt = strings.TrimSpace(blk.Caption)
								}
								if txt != "" {
									c.Post(func() {
										c.WriteClipboard(txt)
										app.Notify("已复制块文本", false)
									})
								}
							case "note":
								txt := strings.TrimSpace(blk.Text)
								if txt == "" {
									txt = strings.TrimSpace(blk.Caption)
								}
								if txt != "" {
									pg := blk.Page
									if pg < 1 {
										pg = currentPage.Peek()
									}
									c.Post(func() {
										snippet := fmt.Sprintf("\n> %s (p. %d)\n\n", txt, pg)
										next := noteBody.Peek() + snippet
										noteBody.Set(next)
										noteDirty.Set(true)
										app.MarkNoteDirty(doc.ID, next)
										rightOpen.Set(true)
										app.Notify("已引用到笔记", false)
									})
								}
							case "preview":
								go func() {
									pngBytes, err := rich.RenderBlockImage(blockID, 1400)
									if err != nil || len(pngBytes) == 0 {
										app.Notify("无法生成高清矢量预览", true)
										return
									}
									title := "图表原图预览"
									caption := ""
									page := 0
									if hasBlk {
										caption = blk.Caption
										page = blk.Page
										if strings.EqualFold(blk.Label, "table") {
											title = "表格原图预览"
										}
									}
									app.PostUI(func() {
										app.FigurePreview.Set(FigurePreviewState{
											Title:      title,
											Caption:    caption,
											Page:       page,
											ImageBytes: pngBytes,
										})
										app.ActiveDialog.Set("figure-preview")
									})
								}()
							case "translate":
								if app.Client != nil {
									go func() {
										ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
										defer cancel()
										if st, err := app.Client.SetAssistance(ctx, doc.ID, "start"); err == nil {
											app.PostUI(func() {
												assistance.Set(st)
												app.Notify("已启动文档翻译", false)
											})
										}
									}()
								}
							}
						})
						focusSub := rich.OnBlockFocus(func(blockID string) {
							if blockID == "" {
								return
							}
							_ = rich.FocusBlock(blockID, "source")
						})
						internalSub := rich.OnInternalLink(func(origin pdfslot.Location) {
							c.Post(func() {
								next := append(slices.Clone(backStack.Peek()), origin)
								if len(next) > 20 {
									next = next[len(next)-20:]
								}
								backStack.Set(next)
							})
						})
						extraClosers = append(extraClosers,
							func() { _ = annHoverSub.Close() },
							func() { _ = cardSub.Close() },
							func() { _ = actionSub.Close() },
							func() { _ = focusSub.Close() },
							func() { _ = internalSub.Close() },
						)
					}

					ui.OnCleanup(func() {
						_ = locSub.Close()
						_ = zoomSub.Close()
						_ = selSub.Close()
						_ = annClickSub.Close()
						_ = linkSub.Close()
						for _, fn := range extraClosers {
							fn()
						}
						app.UnregisterController(doc.ID, ctrl)
						_ = ctrl.Close()
					})
				})
			}, func() {
				renderNoteEditorPane(app, doc, noteBody, noteDirty, noteSaving, currentPage, saveNoteNow)
			}).
				Second().
				Collapsed(func() bool { return !rightOpen.Get() }).
				Reset(340).
				Limits(ui.SplitLimits{FirstMin: 360, SecondMin: 260, SecondMax: 560}).
				Style(s.Width(s.Fill), s.Height(s.Fill))
		}).
			Collapsed(func() bool { return !leftOpen.Get() }).
			Reset(270).
			Limits(ui.SplitLimits{FirstMin: 200, FirstMax: 420, SecondMin: 480}).
			Style(s.Width(s.Fill), s.Height(s.Fill))
	})
}

func renderReaderLeftPanel(
	tab *ui.Signal[int],
	toc *ui.Signal[[]pdfslot.TOCItem],
	annotations *ui.Signal[[]neoread.Annotation],
	activeAnnID *ui.Signal[string],
	hoveredAnnID *ui.Signal[string],
	kindFilter *ui.Signal[string],
	annSearch *ui.Signal[string],
	searchHits *ui.Signal[[]pdfslot.SearchResult],
	onGoTo func(pdfslot.Location),
	onGoToSearchHit func(pdfslot.SearchResult),
	onJumpAnn func(neoread.Annotation),
	onAddBookmark func(),
	onDeleteAnn func(string),
	onUndoAnn func(),
) {
	filteredAnns := ui.NewMemoFunc(func() []neoread.Annotation {
		list := annotations.Get()
		k := kindFilter.Get()
		q := strings.ToLower(strings.TrimSpace(annSearch.Get()))
		var out []neoread.Annotation
		for _, a := range list {
			if k != "" && a.Kind != k {
				continue
			}
			if q != "" && !strings.Contains(strings.ToLower(a.Quote+" "+a.Note), q) {
				continue
			}
			out = append(out, a)
		}
		return out
	}, nil)

	ui.Column().Style(styleSidebarSurface).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Padding(8, 10, 6, 10)).Children(func() {
			ui.Tabs(tab, "目录", "批注", "搜索").Style(s.Width(s.Fill))
		})

		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.TabPanels(tab,
				// 0: TOC Outline
				func() {
					ui.Column().Style(s.Width(s.Fill), s.Padding(8, 10, 12, 10), s.Gap(4)).Children(func() {
						ui.Show(func() bool { return len(toc.Get()) == 0 }, func() {
							ui.Text("暂无目录条目").Style(styleMuted)
						}, func() {
							ui.For(toc, func(item pdfslot.TOCItem) string { return item.ID }, func(item pdfslot.TOCItem) {
								padLeft := float32(8 + item.Depth*14)
								ui.Row().
									Style(s.Of(
										s.Width(s.Fill),
										s.Padding(6, 8, 6, padLeft),
										s.Radius(6),
										s.Justify(s.SpaceBetween),
										s.Align(s.Center),
										s.Hover(s.Background(colorSurfaceHover)),
									)).
									OnClick(func() { onGoTo(item.Location) }).
									Children(func() {
										ui.Text(item.Label).Style(s.FontSize(12), s.NoWrap(true), s.Grow(1))
										ui.Text(fmt.Sprintf("p.%d", item.Location.Page)).Style(styleSmall)
									})
							})
						})
					})
				},

				// 1: Annotations & Highlights
				func() {
					ui.Column().Style(s.Width(s.Fill), s.Padding(8, 10, 12, 10), s.Gap(8)).Children(func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Button("+ 书签").OnClick(onAddBookmark)
							ui.Button("撤销").OnClick(onUndoAnn)
							ui.Spacer()
							ui.Text(func() string {
								return fmt.Sprintf("%d 条", len(filteredAnns.Get()))
							}).Style(styleSmall)
						})

						ui.SearchField(annSearch).Placeholder("筛选批注…").Label("筛选批注").Style(s.Width(s.Fill))

						ui.Row().Style(s.Gap(4), s.Wrap(true)).Children(func() {
							for _, opt := range []struct{ id, label string }{
								{"", "全部"},
								{"highlight", "高亮"},
								{"note", "笔记"},
								{"bookmark", "书签"},
							} {
								opt := opt
								ui.Button(opt.label).Style(s.Dynamic(func() s.Attr {
									if kindFilter.Get() == opt.id {
										return styleBrandPill
									}
									return stylePill
								})).OnClick(func() { kindFilter.Set(opt.id) })
							}
						})

						ui.Show(func() bool { return len(filteredAnns.Get()) == 0 }, func() {
							ui.Text("暂无批注，可在 PDF 中划词高亮或添加书签").Style(styleMuted)
						}, func() {
							ui.For(filteredAnns, func(a neoread.Annotation) string { return a.ID }, func(a neoread.Annotation) {
								loc := DecodePDFLocation(a.Location)
								ui.Column().Style(s.Dynamic(func() s.Attr {
									if activeAnnID.Get() == a.ID {
										return s.Of(styleCard, s.Width(s.Fill), s.Gap(6), s.BorderColor(colorBrand), s.Background(colorBrandSoft))
									}
									if hoveredAnnID.Get() == a.ID {
										return s.Of(styleCard, s.Width(s.Fill), s.Gap(6), s.BorderColor(colorBrand), s.Background(colorSurfaceHover))
									}
									return s.Of(styleCard, s.Width(s.Fill), s.Gap(6))
								})).OnClick(func() {
									onJumpAnn(a)
								}).Children(func() {
									ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
										ui.Text(fmt.Sprintf("%s · p.%d", annotationKindLabel(a.Kind), loc.Page)).Style(styleSmall)
										ui.Button("删除").Style(s.FontSize(11)).OnClick(func() { onDeleteAnn(a.ID) })
									})
									if strings.TrimSpace(a.Quote) != "" {
										ui.Text(a.Quote).Style(s.FontSize(12), s.TextColor(colorInk))
									}
									if strings.TrimSpace(a.Note) != "" {
										ui.Text(a.Note).Style(s.FontSize(12), s.TextColor(colorInkSecondary))
									}
								})
							})
						})
					})
				},

				// 2: In-document search hits
				func() {
					ui.Column().Style(s.Width(s.Fill), s.Padding(8, 10, 12, 10), s.Gap(6)).Children(func() {
						ui.Show(func() bool { return len(searchHits.Get()) == 0 }, func() {
							ui.Text("在上方输入关键词并按回车搜索文档").Style(styleMuted)
						}, func() {
							ui.For(searchHits, func(h pdfslot.SearchResult) string { return h.ID }, func(hit pdfslot.SearchResult) {
								ui.Column().Style(s.Of(styleCard, s.Width(s.Fill), s.Gap(4))).OnClick(func() {
									onGoToSearchHit(hit)
								}).Children(func() {
									ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
										ui.Text(fmt.Sprintf("第 %d 页", hit.Location.Page)).Style(styleSmall)
										if hit.FromOCR {
											ui.Badge("OCR")
										}
									})
									ui.Text(hit.Excerpt).Style(styleBody)
								})
							})
						})
					})
				},
			)
		})
	})
}

func annotationKindLabel(kind string) string {
	switch kind {
	case "highlight":
		return "高亮"
	case "underline":
		return "下划线"
	case "note":
		return "笔记"
	case "question":
		return "提问"
	case "bookmark":
		return "书签"
	default:
		return "批注"
	}
}

// unused json import guard helper for future location metadata helpers.
var _ = json.Valid
