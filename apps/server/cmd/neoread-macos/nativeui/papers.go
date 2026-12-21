package nativeui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"neoread.local/server/internal/neoread"
)

func renderPaperLibrary(app *AppStore) {
	ui.Show(func() bool { return app.ActiveNav.Get() == ViewGraph }, func() {
		renderPaperGraph(app)
	}, func() {
		ui.Split(app.InspectorWidth, func() {
			renderPaperTablePane(app)
		}, func() {
			renderPaperDetail(app)
		}).
			Second().
			Collapsed(func() bool { return !app.InspectorOpen.Get() }).
			Reset(340).
			Limits(ui.SplitLimits{FirstMin: 420, SecondMin: 280, SecondMax: 520}).
			Style(s.Width(s.Fill), s.Height(s.Fill))
	})
}

func renderPaperTablePane(app *AppStore) {
	sortOrder := ui.NewSignal(ui.SortOrder{Column: "createdAt", Descending: true})
	colLayout := ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal)

	// Keep AppStore.SelectedDocID synced when multi-selection has a focused row.
	ui.Watch(func() string {
		keys := app.SelectedIDs.Keys()
		if len(keys) == 0 {
			return ""
		}
		return keys[len(keys)-1]
	}, func(last, _ string) {
		if last != "" && app.SelectedDocID.Peek() != last {
			app.SelectedDocID.Set(last)
		}
	})

	filteredPapers := ui.NewMemoFunc(func() []neoread.Document {
		docs := app.Docs.Get()
		nav := app.ActiveNav.Get()
		query := app.SearchQuery.Get()
		tag := app.ActiveTag.Get()
		status := app.StatusFilter.Get()
		order := sortOrder.Get()

		out := make([]neoread.Document, 0, len(docs))
		for _, d := range docs {
			if app.MatchesDocumentFilter(d, ModePapers, nav, query, tag, status) {
				out = append(out, d)
			}
		}

		slices.SortStableFunc(out, func(a, b neoread.Document) int {
			var cmp int
			switch order.Column {
			case "title":
				cmp = strings.Compare(strings.ToLower(docDisplayTitle(a)), strings.ToLower(docDisplayTitle(b)))
			case "author":
				cmp = strings.Compare(strings.ToLower(a.Author), strings.ToLower(b.Author))
			case "year":
				cmp = DocumentYear(a) - DocumentYear(b)
			case "venue":
				cmp = strings.Compare(strings.ToLower(a.Metadata.Venue), strings.ToLower(b.Metadata.Venue))
			case "status":
				cmp = strings.Compare(a.ReadingStatus, b.ReadingStatus)
			case "rating":
				cmp = a.Metadata.Rating - b.Metadata.Rating
			case "progress":
				if a.Percentage < b.Percentage {
					cmp = -1
				} else if a.Percentage > b.Percentage {
					cmp = 1
				}
			default:
				cmp = strings.Compare(a.CreatedAt, b.CreatedAt)
			}
			if order.Descending {
				return -cmp
			}
			return cmp
		})
		return out
	}, nil)

	cols := []ui.TableColumn{
		{ID: "title", Title: "标题", Sortable: true, MinWidth: 220},
		{ID: "author", Title: "作者", Width: 150, MinWidth: 90, Sortable: true},
		{ID: "year", Title: "年份", Width: 64, MinWidth: 52, Align: s.Center, Sortable: true},
		{ID: "venue", Title: "期刊 / 会议", Width: 150, MinWidth: 90, Sortable: true},
		{ID: "status", Title: "状态", Width: 76, MinWidth: 64, Align: s.Center, Sortable: true},
		{ID: "rating", Title: "评分", Width: 72, MinWidth: 56, Align: s.Center, Sortable: true},
		{ID: "tags", Title: "标签", Width: 140, MinWidth: 80},
		{ID: "progress", Title: "进度", Width: 68, MinWidth: 56, Align: s.End, Sortable: true},
		{ID: "createdAt", Title: "添加时间", Width: 102, MinWidth: 84, Align: s.End, Sortable: true},
	}

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// Filter & management bar.
		ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12, 8, 12), s.Gap(8), s.Align(s.Center), s.Wrap(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorBorderSubtle)).Children(func() {
			for _, opt := range []struct {
				id    string
				label string
			}{
				{"", "全部"},
				{"unread", "未读"},
				{"reading", "在读"},
				{"done", "已读"},
			} {
				opt := opt
				ui.Button(opt.label).Style(s.Dynamic(func() s.Attr {
					if app.StatusFilter.Get() == opt.id {
						return s.Of(s.Background(colorBrandSoft), s.TextColor(colorBrand), s.FontSize(12))
					}
					return s.FontSize(12)
				})).OnClick(func() {
					app.StatusFilter.Set(opt.id)
				})
			}

			ui.Show(func() bool { return app.ActiveTag.Get() != "" }, func() {
				ui.Button(func() string { return "#" + app.ActiveTag.Get() + " ×" }).
					Style(styleBrandPill).
					OnClick(func() { app.ActiveTag.Set("") })
			})

			ui.Spacer()

			ui.MenuButton("导入", func(m *ui.Menu) {
				m.Item("选择本地 PDF…").OnClick(func() {
					folder := ""
					if nav := app.ActiveNav.Peek(); strings.HasPrefix(nav, "folder:") {
						folder = strings.TrimPrefix(nav, "folder:")
					}
					triggerImportPDFDialog(app, folder)
				})
				m.Item("通过 DOI / arXiv / 链接导入…").OnClick(func() { app.ActiveDialog.Set("import-paper") })
				m.Separator()
				m.Item("从 Zotero 导入…").OnClick(func() { app.ActiveDialog.Set("zotero") })
				m.Item("从 EndNote 导入…").OnClick(func() { app.ActiveDialog.Set("endnote") })
			}).Label("论文导入菜单")

			ui.MenuButton("管理", func(m *ui.Menu) {
				m.Item("新建 / 管理分类…").OnClick(func() { app.ActiveDialog.Set("category") })
				m.Item("新建智能分类…").OnClick(func() { app.ActiveDialog.Set("smart-category") })
				m.Item("标签清理与合并…").OnClick(func() { app.ActiveDialog.Set("tag-cleanup") })
				m.Separator()
				m.Item("合并重复论文…").OnClick(func() { app.ActiveDialog.Set("merge") })
				m.Item("导出引用…").OnClick(func() { app.ActiveDialog.Set("cite-export") })
				m.Item("打开引用图谱").OnClick(func() { app.ActiveNav.Set(ViewGraph) })
				m.Separator()
				m.Item("补全中文双语标题").OnClick(func() {
					if app.Client == nil {
						return
					}
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
						defer cancel()
						if _, err := app.Client.BackfillPaperTitles(ctx); err != nil {
							app.Notify(err.Error(), true)
							return
						}
						app.Notify("已触发双语标题补全", false)
					}()
				})
			}).Label("论文管理菜单")

			ui.Text(func() string {
				return fmt.Sprintf("%d 篇", len(filteredPapers.Get()))
			}).Style(styleMuted)
		})

		// Batch action bar when rows are selected.
		ui.Show(func() bool { return app.SelectedIDs.Len() > 0 }, func() {
			renderPaperBatchBar(app)
		})

		// Empty state vs virtualized paper table.
		ui.Show(func() bool { return len(filteredPapers.Get()) == 0 }, func() {
			ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(24)).Children(func() {
				ui.Text("暂无论文").Style(styleSubtitle)
				ui.Text("拖入 PDF 文件，或点击“导入”从本地、DOI、Zotero、EndNote 添加论文").Style(styleMuted)
				ui.Row().Style(s.Gap(8)).Children(func() {
					ui.PrimaryButton("导入 PDF").OnClick(func() { triggerImportPDFDialog(app, "") })
					ui.Button("通过 DOI 导入").OnClick(func() { app.ActiveDialog.Set("import-paper") })
				})
			})
		}, func() {
			ui.Table(filteredPapers, func(d neoread.Document) string { return d.ID }, cols, func(d neoread.Document, col int) {
				switch col {
				case 0: // Title + translated title + favorite + processing
					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
						if d.Favorite {
							ui.Text("★").Style(s.FontSize(12), s.TextColor(colorBrand), s.Shrink(0))
						}
						title := docDisplayTitle(d)
						if d.Metadata.TranslatedTitle != "" && d.Metadata.TranslatedTitle != title {
							title += " — " + d.Metadata.TranslatedTitle
						}
						ui.Text(title).Style(s.FontSize(13), s.NoWrap(true), s.MaxLines(1), s.Ellipsis("…"), s.Grow(1))
						ui.Show(func() bool {
							p, ok := app.Processing.Get()[d.ID]
							return ok && p.Status == "running"
						}, func() {
							ui.Badge("解析中")
						})
					})
				case 1: // Author
					author := d.Author
					if author == "" {
						author = "—"
					}
					ui.Text(author).Style(s.FontSize(12), s.Opacity(0.78), s.NoWrap(true), s.MaxLines(1), s.Ellipsis("…"), s.Width(s.Fill))
				case 2: // Year
					y := DocumentYear(d)
					label := "—"
					if y > 0 {
						label = fmt.Sprint(y)
					}
					ui.Text(label).Style(s.FontSize(12), s.Opacity(0.78), s.NoWrap(true))
				case 3: // Venue + rank badge
					ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
						venue := d.Metadata.VenueShort
						if venue == "" {
							venue = d.Metadata.Venue
						}
						if venue == "" {
							venue = "—"
						}
						ui.Text(venue).Style(s.FontSize(12), s.Opacity(0.78), s.NoWrap(true), s.MaxLines(1), s.Ellipsis("…"), s.Grow(1))
						if badge := inferVenueRankBadge(d.Metadata.Venue, d.Metadata.VenueShort); badge != "" {
							ui.Text(badge).Style(s.Of(styleBrandPill, s.Shrink(0)))
						}
					})
				case 4: // Reading status
					ui.Text(readingStatusLabel(d.ReadingStatus)).Style(s.Of(stylePill, s.TextColor(colorInk), s.NoWrap(true)))
				case 5: // Rating
					r := "—"
					if d.Metadata.Rating > 0 {
						r = strings.Repeat("★", min(d.Metadata.Rating, 5))
						ui.Text(r).Style(s.FontSize(12), s.TextColor(colorWarn), s.NoWrap(true))
					} else {
						ui.Text(r).Style(s.FontSize(12), s.Opacity(0.65), s.NoWrap(true))
					}
				case 6: // Tags
					tags := "—"
					if len(d.Tags) > 0 {
						tags = strings.Join(d.Tags, ", ")
					}
					ui.Text(tags).Style(s.FontSize(11), s.Opacity(0.72), s.NoWrap(true), s.MaxLines(1), s.Ellipsis("…"), s.Width(s.Fill))
				case 7: // Progress
					ui.Text(fmt.Sprintf("%.0f%%", d.Percentage*100)).Style(s.FontSize(12), s.Opacity(0.72), s.NoWrap(true))
				case 8: // CreatedAt
					dateStr := d.CreatedAt
					if len(dateStr) >= 10 {
						dateStr = dateStr[:10]
					}
					ui.Text(dateStr).Style(s.FontSize(11), s.Opacity(0.72), s.NoWrap(true))
				}
			}).
				Sort(sortOrder).
				Columns(colLayout).
				SelectMany(app.SelectedIDs).
				RowHeight(34).
				RowLabel(func(d neoread.Document) string { return docDisplayTitle(d) }).
				OnActivate(func(d neoread.Document) {
					app.SelectedDocID.Set(d.ID)
					app.OpenDocument(d)
				}).
				HeaderMenu(func(m *ui.Menu, _ int) {
					m.Item("重置列宽与顺序").OnClick(func() {
						colLayout.Set(ui.TableLayout{})
					})
				}).
				CellMenu(func(m *ui.Menu, d neoread.Document, _ int) {
					m.Item("打开阅读").OnClick(func() { app.OpenDocument(d) })
					favLabel := "收藏"
					if d.Favorite {
						favLabel = "取消收藏"
					}
					m.Item(favLabel).OnClick(func() {
						patchDocumentAsync(app, d.ID, map[string]any{"favorite": !d.Favorite}, "已更新收藏状态")
					})
					m.Submenu("标记阅读状态", func(sm *ui.Menu) {
						sm.Item("未读").OnClick(func() { patchDocumentAsync(app, d.ID, map[string]any{"readingStatus": "unread"}, "已标记为未读") })
						sm.Item("在读").OnClick(func() { patchDocumentAsync(app, d.ID, map[string]any{"readingStatus": "reading"}, "已标记为在读") })
						sm.Item("已读").OnClick(func() { patchDocumentAsync(app, d.ID, map[string]any{"readingStatus": "done"}, "已标记为已读") })
					})
					m.Separator()
					m.Item("联网补全元数据").OnClick(func() { lookupMetadataAsync(app, d.ID, "") })
					m.Item("文档概览").OnClick(func() {
						app.DialogDocID.Set(d.ID)
						app.ActiveDialog.Set("overview")
					})
					m.Item("导出引用…").OnClick(func() {
						app.SelectedIDs.Replace(d.ID)
						app.ActiveDialog.Set("cite-export")
					})
					m.Item("合并重复论文…").OnClick(func() {
						app.DialogDocID.Set(d.ID)
						app.ActiveDialog.Set("merge")
					})
					m.Separator()
					m.Item("移至回收站").OnClick(func() { trashDocumentsAsync(app, []string{d.ID}) })
				}).
				Label("论文列表").
				Style(s.Width(s.Fill), s.Grow(1))
		})
	})
}

func renderPaperBatchBar(app *AppStore) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(6, 12, 6, 12), s.Gap(8), s.Align(s.Center), s.Background(colorBrandSoft), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorBorder)).Children(func() {
		ui.Text(func() string {
			return fmt.Sprintf("已选 %d 篇", app.SelectedIDs.Len())
		}).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(colorBrand))

		ui.Button("导出引用").OnClick(func() { app.ActiveDialog.Set("cite-export") })

		ui.Show(func() bool { return app.SelectedIDs.Len() >= 2 }, func() {
			ui.Button("合并重复").OnClick(func() { app.ActiveDialog.Set("merge") })
		})

		ui.Button("标记已读").OnClick(func() {
			ids := app.SelectedIDs.PeekKeys()
			for _, id := range ids {
				patchDocumentAsync(app, id, map[string]any{"readingStatus": "done"}, "")
			}
			app.Notify(fmt.Sprintf("已将 %d 篇标记为已读", len(ids)), false)
		})

		ui.Button("移至回收站").OnClick(func() {
			ids := app.SelectedIDs.PeekKeys()
			trashDocumentsAsync(app, ids)
			app.SelectedIDs.Clear()
		})

		ui.Spacer()

		ui.Button("取消选择").OnClick(func() { app.SelectedIDs.Clear() })
	})
}

func readingStatusLabel(st string) string {
	switch st {
	case "reading":
		return "在读"
	case "done":
		return "已读"
	default:
		return "未读"
	}
}

func inferVenueRankBadge(venue, short string) string {
	text := strings.ToUpper(venue + " " + short)
	switch {
	case strings.Contains(text, "NEURIPS") || strings.Contains(text, "ICML") || strings.Contains(text, "ICLR") ||
		strings.Contains(text, "CVPR") || strings.Contains(text, "ICCV") || strings.Contains(text, "ACL") ||
		strings.Contains(text, "SIGMOD") || strings.Contains(text, "OSDI") || strings.Contains(text, "SOSP") ||
		strings.Contains(text, "SIGGRAPH") || strings.Contains(text, "AAAI") || strings.Contains(text, "IJCAI") ||
		strings.Contains(text, "SIGIR") || strings.Contains(text, "KDD") || strings.Contains(text, "CCS"):
		return "CCF-A"
	case strings.Contains(text, "NATURE") || strings.Contains(text, "SCIENCE") || strings.Contains(text, "CELL") ||
		strings.Contains(text, "TPAMI") || strings.Contains(text, "JMLR") || strings.Contains(text, "TOG"):
		return "Q1"
	case strings.Contains(text, "EMNLP") || strings.Contains(text, "ECCV") || strings.Contains(text, "NAACL") ||
		strings.Contains(text, "COLING") || strings.Contains(text, "ICRA"):
		return "CCF-B"
	default:
		return ""
	}
}

func patchDocumentAsync(app *AppStore, docID string, patch map[string]any, okMsg string) {
	if app.Client == nil {
		// Offline/in-memory update for headless unit tests.
		docs := slices.Clone(app.Docs.Peek())
		for i := range docs {
			if docs[i].ID == docID {
				if v, ok := patch["favorite"].(bool); ok {
					docs[i].Favorite = v
				}
				if v, ok := patch["readingStatus"].(string); ok {
					docs[i].ReadingStatus = v
				}
				if v, ok := patch["title"].(string); ok {
					docs[i].Title = v
				}
				if v, ok := patch["author"].(string); ok {
					docs[i].Author = v
				}
				if v, ok := patch["tags"].([]string); ok {
					docs[i].Tags = v
				}
				if v, ok := patch["folders"].([]string); ok {
					docs[i].Folders = v
				}
				if v, ok := patch["category"].(string); ok {
					docs[i].Category = v
				}
			}
		}
		app.Docs.Set(docs)
		if okMsg != "" {
			app.Notify(okMsg, false)
		}
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := app.Client.UpdateDocument(ctx, docID, patch); err != nil {
			app.Notify(err.Error(), true)
			return
		}
		_ = app.RefreshLibrary(ctx)
		if okMsg != "" {
			app.Notify(okMsg, false)
		}
	}()
}

func trashDocumentsAsync(app *AppStore, ids []string) {
	if len(ids) == 0 {
		return
	}
	if app.Client == nil {
		idSet := map[string]struct{}{}
		for _, id := range ids {
			idSet[id] = struct{}{}
		}
		var kept []neoread.Document
		trashed := slices.Clone(app.Trash.Peek())
		for _, d := range app.Docs.Peek() {
			if _, ok := idSet[d.ID]; ok {
				trashed = append(trashed, d)
			} else {
				kept = append(kept, d)
			}
		}
		app.Docs.Set(kept)
		app.Trash.Set(trashed)
		app.Notify(fmt.Sprintf("已将 %d 篇移至回收站", len(ids)), false)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		for _, id := range ids {
			if err := app.Client.TrashDocument(ctx, id); err != nil {
				app.Notify(err.Error(), true)
				return
			}
		}
		_ = app.RefreshLibrary(ctx)
		app.Notify(fmt.Sprintf("已将 %d 篇移至回收站", len(ids)), false)
	}()
}

func lookupMetadataAsync(app *AppStore, docID, ref string) {
	if app.Client == nil {
		app.Notify("本地服务未就绪", true)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if _, err := app.Client.LookupMetadata(ctx, docID, ref); err != nil {
			app.Notify(err.Error(), true)
			return
		}
		_ = app.RefreshLibrary(ctx)
		app.Notify("元数据补全完成", false)
	}()
}
