package nativeui

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
	"neoread.local/server/internal/neoread"
)

var iconPlus = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><line x1="12" y1="5" x2="12" y2="19"/><line x1="5" y1="12" x2="19" y2="12"/></svg>`))

// MainView returns the root view function for the macOS native main window.
// Per MyGo 1.0 rules, it runs once when the window opens; all updates flow
// through reactive signals.
func MainView(app *AppStore) func() {
	return func() {
		c := ui.Current()
		app.BindUI(c)

		if app.Recovery {
			renderRecoveryView(app)
			return
		}

		// Trigger initial real-backend hydration off the main thread.
		if app.Client != nil {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				_ = app.RefreshAll(ctx)
			}()
		}

		pal := &command.State{
			Open:        app.QuickFindOpen,
			Query:       ui.NewSignal(""),
			Label:       "快速查找",
			Placeholder: "搜索论文、书籍、标签或操作…",
			EmptyText:   "没有找到匹配项",
		}

		// Dynamic window shortcuts bound to app.Shortcuts so changes in Settings take immediate effect.
		shortcutKey := ui.NewMemo(func() string {
			m := app.Shortcuts.Get()
			return strings.Join([]string{
				m["quickFind"],
				m["openSettings"],
				m["toggleSidebar"],
				m["closeTab"],
			}, "|")
		})
		ui.DynamicOn(shortcutKey.Get, func(_ string) {
			m := app.Shortcuts.Peek()
			bind := func(name string, def ui.KeyShortcut, fn func()) {
				ks := def
				if raw := strings.TrimSpace(m[name]); raw != "" {
					if parsed, err := ui.ParseKeyShortcut(raw); err == nil && parsed.Key != 0 {
						ks = parsed
					}
				}
				ui.Shortcut(ks.Mods, ks.Key, fn)
			}
			bind("quickFind", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyK}, func() {
				app.QuickFindOpen.Set(!app.QuickFindOpen.Peek())
			})
			bind("openSettings", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyComma}, func() {
				app.SettingsOpen.Set(true)
			})
			bind("toggleSidebar", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyB}, func() {
				app.SidebarCollapsed.Update(func(v bool) bool { return !v })
			})
			bind("closeTab", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyW}, func() {
				if app.ShowReader.Peek() {
					idx := app.ActiveTab.Peek()
					if idx >= 0 {
						app.CloseTab(idx)
					}
				}
			})
		})
		ui.Shortcut(ui.Cmd, ui.KeyR, func() {
			if app.Client != nil {
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
					defer cancel()
					_ = app.RefreshLibrary(ctx)
				}()
			}
		})

		paletteItems := ui.NewMemoFunc(func() []command.Item {
			lang := app.Lang.Get()
			items := []command.Item{
				{ID: "action:import", Title: tr(lang, "导入 PDF 文件…", "Import PDF Files…"), Keywords: "import add pdf"},
				{ID: "action:import-paper", Title: tr(lang, "通过 DOI / arXiv / 链接导入论文…", "Import Paper by DOI / arXiv / URL…"), Keywords: "doi arxiv paper"},
				{ID: "action:settings", Title: tr(lang, "打开设置", "Open Settings"), Keywords: "preferences settings config", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyComma}},
				{ID: "action:mode-papers", Title: tr(lang, "切换到论文库", "Switch to Papers Library"), Keywords: "papers library"},
				{ID: "action:mode-books", Title: tr(lang, "切换到书籍库", "Switch to Books Library"), Keywords: "books library"},
				{ID: "action:toggle-sidebar", Title: tr(lang, "切换侧边栏显示", "Toggle Sidebar"), Keywords: "sidebar panel", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyB}},
				{ID: "nav:" + ViewAll, Title: tr(lang, "全部文档", "All Documents"), Keywords: "all"},
				{ID: "nav:" + ViewFavorites, Title: tr(lang, "收藏", "Favorites"), Keywords: "star favorite"},
				{ID: "nav:" + ViewTrash, Title: tr(lang, "回收站", "Trash"), Keywords: "trash deleted"},
			}
			for _, d := range app.Docs.Get() {
				detail := d.Author
				if d.Metadata.Venue != "" {
					if detail != "" {
						detail += " · " + d.Metadata.Venue
					} else {
						detail = d.Metadata.Venue
					}
				}
				items = append(items, command.Item{
					ID:       "doc:" + d.ID,
					Title:    docDisplayTitle(d),
					Detail:   detail,
					Keywords: strings.Join(append([]string{d.Author, d.Metadata.DOI, d.Metadata.Venue}, d.Tags...), " "),
				})
			}
			return items
		}, nil)

		command.Palette(pal, paletteItems, func(id string) {
			switch {
			case id == "action:import":
				triggerImportPDFDialog(app, "")
			case id == "action:import-paper":
				app.ActiveDialog.Set("import-paper")
			case id == "action:settings":
				app.SettingsOpen.Set(true)
			case id == "action:mode-papers":
				switchLibraryMode(app, ModePapers)
			case id == "action:mode-books":
				switchLibraryMode(app, ModeBooks)
			case id == "action:toggle-sidebar":
				app.SidebarCollapsed.Update(func(v bool) bool { return !v })
			case strings.HasPrefix(id, "nav:"):
				app.ShowReader.Set(false)
				app.ActiveNav.Set(strings.TrimPrefix(id, "nav:"))
			case strings.HasPrefix(id, "doc:"):
				docID := strings.TrimPrefix(id, "doc:")
				if doc, ok := app.DocumentByID(docID); ok {
					app.OpenDocument(doc)
				}
			}
		})

		ui.Column().
			Style(styleRoot).
			OnFileDrop(func(files []string) {
				var pdfs []string
				for _, f := range files {
					if strings.HasSuffix(strings.ToLower(f), ".pdf") {
						pdfs = append(pdfs, f)
					}
				}
				if len(pdfs) == 0 {
					app.Notify(tr(app.Lang.Peek(), "请拖入 PDF 文件（已不再支持 EPUB）", "Drop PDF files (EPUB is not supported)"), true)
					return
				}
				app.Notify(fmt.Sprintf(tr(app.Lang.Peek(), "正在导入 %d 个 PDF…", "Importing %d PDF(s)…"), len(pdfs)), false)
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
					defer cancel()
					app.OpenFilesFromOS(ctx, pdfs)
				}()
			}).
			Children(func() {
				ui.Show(app.ShowReader, func() {
					renderReaderHost(app)
				}, func() {
					ui.Split(app.SidebarWidth, func() {
						renderSidebar(app)
					}, func() {
						renderLibraryWorkspace(app)
					}).
						Collapsed(app.SidebarCollapsed).
						Reset(236).
						Limits(ui.SplitLimits{FirstMin: 190, FirstMax: 340, SecondMin: 640}).
						Style(s.Width(s.Fill), s.Height(s.Fill))
				})
			})

		renderSettingsDialog(app)
		renderActiveDialogs(app)
	}
}

func renderSidebar(app *AppStore) {
	c := ui.Current()
	bar := c.TitleBar()
	foldersOpen := ui.NewSignal(true)
	smartOpen := ui.NewSignal(true)
	boardsOpen := ui.NewSignal(true)
	tagsOpen := ui.NewSignal(true)

	initialMode := 0
	if app.LibraryMode.Peek() == ModeBooks {
		initialMode = 1
	}
	modeIndex := ui.NewSignal(initialMode)
	ui.Watch(app.LibraryMode.Get, func(m, _ string) {
		want := 0
		if m == ModeBooks {
			want = 1
		}
		if modeIndex.Peek() != want {
			modeIndex.Set(want)
		}
	})

	// Derived folder list (papers mode).
	foldersMemo := ui.NewMemoFunc(func() []string {
		seen := map[string]struct{}{}
		for _, f := range app.CustomFolds.Get() {
			if trimmed := strings.TrimSpace(f); trimmed != "" {
				seen[trimmed] = struct{}{}
			}
		}
		for _, d := range app.Docs.Get() {
			if docLibrary(d) != ModePapers {
				continue
			}
			for _, f := range d.Folders {
				if trimmed := strings.TrimSpace(f); trimmed != "" {
					seen[trimmed] = struct{}{}
				}
			}
		}
		out := make([]string, 0, len(seen))
		for f := range seen {
			out = append(out, f)
		}
		sort.Strings(out)
		return out
	}, slices.Equal)

	// Derived tag list for active library mode.
	tagsMemo := ui.NewMemoFunc(func() []string {
		mode := app.LibraryMode.Get()
		seen := map[string]struct{}{}
		for _, d := range app.Docs.Get() {
			if docLibrary(d) != mode {
				continue
			}
			for _, tag := range d.Tags {
				if trimmed := strings.TrimSpace(tag); trimmed != "" {
					seen[trimmed] = struct{}{}
				}
			}
		}
		out := make([]string, 0, len(seen))
		for t := range seen {
			out = append(out, t)
		}
		sort.Strings(out)
		return out
	}, slices.Equal)

	ui.Column().Style(styleSidebarSurface).Children(func() {
		// Top drag bar reserving room for macOS traffic lights.
		ui.Row().DragWindow().Style(s.Dynamic(func() s.Attr {
			b := bar.Get()
			h := max(b.Height, 42)
			left := b.Left + 8
			if left < 12 {
				left = 12
			}
			return s.Of(
				s.Width(s.Fill),
				s.Height(h),
				s.Padding(0, 10, 0, left),
				s.Align(s.Center),
				s.Justify(s.End),
				s.Gap(4),
			)
		})).Children(func() {
			ui.Button("收起侧边栏").Label("收起侧边栏").
				Style(s.FontSize(11), s.Padding(3, 7, 3, 7)).
				OnClick(func() { app.SidebarCollapsed.Set(true) })
		})

		// Library mode switcher (Papers / Books).
		ui.Box().Style(s.Width(s.Fill), s.Padding(4, 10, 8, 10)).Children(func() {
			ui.Segmented(modeIndex, "论文", "书籍").Label("书库模式").Style(s.Width(s.Fill)).OnChange(func() {
				if modeIndex.Peek() == 1 {
					switchLibraryMode(app, ModeBooks)
				} else {
					switchLibraryMode(app, ModePapers)
				}
			})
		})

		// Primary source list.
		ui.Sidebar(app.ActiveNav, func() {
			ui.SidebarSection(func() string {
				return tr(app.Lang.Get(), "书库", "Library")
			}, nil, func() {
				ui.SidebarItem(ViewAll, nil, func() string { return tr(app.Lang.Get(), "全部文档", "All") }).Children(func() {
					ui.Badge(func() string {
						mode := app.LibraryMode.Get()
						n := 0
						for _, d := range app.Docs.Get() {
							if docLibrary(d) == mode {
								n++
							}
						}
						return fmt.Sprint(n)
					})
				})
				ui.SidebarItem(ViewRecent, nil, func() string { return tr(app.Lang.Get(), "最近阅读", "Recent") })
				ui.SidebarItem(ViewFavorites, nil, func() string { return tr(app.Lang.Get(), "收藏", "Favorites") })
				ui.SidebarItem(ViewUnclassified, nil, func() string { return tr(app.Lang.Get(), "未分类", "Unclassified") })

				ui.Show(func() bool { return app.LibraryMode.Get() == ModePapers }, func() {
					ui.SidebarItem(ViewUnread, nil, func() string { return tr(app.Lang.Get(), "未读", "Unread") })
					ui.SidebarItem(ViewReading, nil, func() string { return tr(app.Lang.Get(), "在读", "Reading") })
					ui.SidebarItem(ViewDone, nil, func() string { return tr(app.Lang.Get(), "已读", "Finished") })
					ui.SidebarItem(ViewGraph, nil, func() string { return tr(app.Lang.Get(), "引用图谱", "Citation Graph") })
				})
			})

			// Papers mode: Folders + Smart Categories.
			ui.Show(func() bool { return app.LibraryMode.Get() == ModePapers }, func() {
				ui.SidebarSectionWith(func() string {
					return tr(app.Lang.Get(), "分类", "Folders")
				}, foldersOpen, ui.SidebarSectionOptions{
					Action: &ui.SidebarAction{
						Icon:    iconPlus,
						Label:   "新建分类",
						OnClick: func() { app.ActiveDialog.Set("category") },
					},
				}, func() {
					ui.For(foldersMemo, func(f string) string { return f }, func(folder string) {
						label := folder
						if idx := strings.LastIndex(folder, "/"); idx >= 0 {
							depth := strings.Count(folder, "/")
							label = strings.Repeat("  ", depth) + folder[idx+1:]
						}
						ui.SidebarItem("folder:"+folder, nil, label)
					})
				})

				ui.SidebarSectionWith(func() string {
					return tr(app.Lang.Get(), "智能分类", "Smart Folders")
				}, smartOpen, ui.SidebarSectionOptions{
					Action: &ui.SidebarAction{
						Icon:    iconPlus,
						Label:   "新建智能分类",
						OnClick: func() { app.ActiveDialog.Set("smart-category") },
					},
				}, func() {
					ui.For(app.SmartCats, func(sc SmartCategory) string { return sc.ID }, func(sc SmartCategory) {
						ui.SidebarItem("smart:"+sc.ID, nil, sc.Name)
					})
				})
			})

			// Books mode: Tag Boards.
			ui.Show(func() bool { return app.LibraryMode.Get() == ModeBooks }, func() {
				ui.SidebarSectionWith(func() string {
					return tr(app.Lang.Get(), "标签看板", "Tag Boards")
				}, boardsOpen, ui.SidebarSectionOptions{
					Action: &ui.SidebarAction{
						Icon:  iconPlus,
						Label: "新建标签看板",
						OnClick: func() {
							app.DialogBoardID.Set("")
							app.ActiveDialog.Set("tag-board")
						},
					},
				}, func() {
					ui.For(app.TagBoards, func(b neoread.TagBoard) string { return b.ID }, func(b neoread.TagBoard) {
						ui.SidebarItem("board:"+b.ID, nil, b.Name)
					})
				})
			})

			// Tags section (both modes).
			ui.SidebarSection(func() string {
				return tr(app.Lang.Get(), "标签", "Tags")
			}, tagsOpen, func() {
				ui.For(tagsMemo, func(tag string) string { return tag }, func(tag string) {
					ui.SidebarItem("tag:"+tag, nil, "#"+tag)
				})
			})

			// Trash.
			ui.SidebarSection(func() string {
				return tr(app.Lang.Get(), "其他", "Other")
			}, nil, func() {
				ui.SidebarItem(ViewTrash, nil, func() string { return tr(app.Lang.Get(), "回收站", "Trash") }).Children(func() {
					ui.Show(func() bool { return len(app.Trash.Get()) > 0 }, func() {
						ui.Badge(func() string { return fmt.Sprint(len(app.Trash.Get())) })
					})
				})
			})
		}).Label("导航侧边栏").Style(s.Width(s.Fill), s.Grow(1))

		// Footer app actions (restrained, icon/text only, no slogans).
		ui.Divider()
		ui.Row().Style(s.Width(s.Fill), s.Padding(8, 10, 10, 10), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Button(func() string { return tr(app.Lang.Get(), "导入", "Import") }).
				Label("导入 PDF").
				OnClick(func() { triggerImportPDFDialog(app, "") })
			ui.Button(func() string { return tr(app.Lang.Get(), "查找", "Find") }).
				Label("快速查找").
				OnClick(func() { app.QuickFindOpen.Set(true) })
			ui.Spacer()
			ui.Button(func() string { return tr(app.Lang.Get(), "设置", "Settings") }).
				Label("打开设置").
				OnClick(func() { app.SettingsOpen.Set(true) })
		})
	})
}

func renderLibraryWorkspace(app *AppStore) {
	c := ui.Current()
	bar := c.TitleBar()

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(colorBg)).Children(func() {
		// Top toolbar; reserves left room for traffic lights when sidebar is collapsed.
		ui.Row().DragWindow().Style(s.Dynamic(func() s.Attr {
			b := bar.Get()
			h := max(b.Height, 42)
			left := float32(12)
			if app.SidebarCollapsed.Get() && b.Left > 0 {
				left = b.Left + 12
			}
			return s.Of(
				s.Width(s.Fill),
				s.Height(h),
				s.Padding(0, 12, 0, left),
				s.Gap(8),
				s.Align(s.Center),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(colorBorderSubtle),
				s.Background(colorBg),
			)
		})).Children(func() {
			ui.Show(app.SidebarCollapsed, func() {
				ui.Button("展开侧边栏").Label("展开侧边栏").
					OnClick(func() { app.SidebarCollapsed.Set(false) })
			})

			ui.Text(func() string {
				return navHeading(app.Lang.Get(), app.LibraryMode.Get(), app.ActiveNav.Get(), app.TagBoards.Get(), app.SmartCats.Get())
			}).Style(styleTitle)

			ui.Show(func() bool { return len(app.OpenTabs.Get()) > 0 }, func() {
				ui.Button(func() string {
					return fmt.Sprintf(tr(app.Lang.Get(), "返回阅读 (%d)", "Reader (%d)"), len(app.OpenTabs.Get()))
				}).Style(styleBrandPill).OnClick(func() {
					app.ShowReader.Set(true)
				})
			})

			ui.Spacer()

			ui.SearchField(app.SearchQuery).
				Placeholder("筛选标题、作者、标签…").
				Label("书库搜索").
				Style(s.Width(240))

			ui.Show(func() bool { return app.LibraryMode.Get() == ModePapers && app.ActiveNav.Get() != ViewTrash }, func() {
				ui.Button(func() string { return tr(app.Lang.Get(), "导入论文", "Add Paper") }).
					OnClick(func() { app.ActiveDialog.Set("import-paper") })
			})

			ui.Show(func() bool { return app.ActiveNav.Get() != ViewTrash }, func() {
				ui.Button(func() string {
					if app.InspectorOpen.Get() {
						return tr(app.Lang.Get(), "隐藏详情", "Hide Inspector")
					}
					return tr(app.Lang.Get(), "显示详情", "Show Inspector")
				}).OnClick(func() {
					app.InspectorOpen.Update(func(v bool) bool { return !v })
				})
			})
		})

		// Error banner if backend load failed.
		ui.Show(func() bool { return app.LastError.Get() != "" }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12, 8, 12), s.Background(colorBrandSoft), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(app.LastError).Style(s.FontSize(12), s.TextColor(colorDanger))
				ui.Spacer()
				ui.Button("重试").OnClick(func() {
					if app.Client != nil {
						go func() {
							ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
							defer cancel()
							_ = app.RefreshAll(ctx)
						}()
					}
				})
			})
		})

		// Main body switches between Trash, Paper Library, and Book Library.
		ui.Box().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Show(func() bool { return app.ActiveNav.Get() == ViewTrash }, func() {
				renderTrashView(app)
			}, func() {
				ui.Show(func() bool { return app.LibraryMode.Get() == ModePapers }, func() {
					renderPaperLibrary(app)
				}, func() {
					renderBookLibrary(app)
				})
			})
		})
	})
}

func renderRecoveryView(app *AppStore) {
	c := ui.Current()
	bar := c.TitleBar()
	info := LibraryInfo{}
	if app.Host != nil {
		info = app.Host.LibraryInfo()
	}
	status := ui.NewSignal("")

	ui.Column().Style(styleRoot).Children(func() {
		ui.Row().DragWindow().Style(s.Dynamic(func() s.Attr {
			return s.Of(s.Width(s.Fill), s.Height(max(bar.Get().Height, 42)))
		}))
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(24)).Children(func() {
			ui.Column().Style(s.Of(styleCard, s.Width(520), s.Padding(24), s.Gap(14))).Children(func() {
				ui.Text("无法打开当前书库").Style(s.FontSize(18), s.FontWeight(s.Semibold))
				if info.Current != "" {
					ui.Text("当前路径：" + info.Current).Style(styleMuted)
				}
				if info.Warning != "" {
					ui.Text(info.Warning).Style(s.FontSize(13), s.TextColor(colorDanger))
				}
				ui.Show(func() bool { return status.Get() != "" }, func() {
					ui.Text(status).Style(s.FontSize(12), s.TextColor(colorInkSecondary))
				})
				ui.Row().Style(s.Gap(8), s.Padding(8, 0, 0, 0)).Children(func() {
					ui.PrimaryButton("选择已有书库…").OnClick(func() {
						if app.Host == nil {
							return
						}
						go func() {
							ok, err := app.Host.ChooseExistingLibrary()
							if err != nil {
								app.PostUI(func() { status.Set(err.Error()) })
							} else if ok {
								app.PostUI(func() { status.Set("正在切换并重启…") })
							}
						}()
					})
					ui.Button("改用默认书库").OnClick(func() {
						if app.Host == nil {
							return
						}
						go func() {
							ok, err := app.Host.ResetLibraryToDefault()
							if err != nil {
								app.PostUI(func() { status.Set(err.Error()) })
							} else if ok {
								app.PostUI(func() { status.Set("正在重置并重启…") })
							}
						}()
					})
				})
			})
		})
	})
}

func switchLibraryMode(app *AppStore, mode string) {
	if mode != ModePapers && mode != ModeBooks {
		return
	}
	app.LibraryMode.Set(mode)
	app.ActiveNav.Set(ViewAll)
	app.SelectedDocID.Set("")
	app.SelectedIDs.Clear()
	app.ActiveTag.Set("")
	app.StatusFilter.Set("")
	saveSettingsPatch(app, map[string]any{"libraryMode": mode}, "")
}

func triggerImportPDFDialog(app *AppStore, folder string) {
	if app.Host == nil {
		app.ActiveDialog.Set("import-paper")
		return
	}
	go func() {
		paths, err := app.Host.OpenPDFDialog(true)
		if err != nil {
			app.Notify(err.Error(), true)
			return
		}
		if len(paths) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		n, err := app.ImportPaths(ctx, paths, folder)
		if err != nil {
			app.Notify(err.Error(), true)
			return
		}
		if n > 0 {
			app.Notify(fmt.Sprintf(tr(app.Lang.Peek(), "已导入 %d 篇 PDF", "Imported %d PDF(s)"), n), false)
		}
	}()
}

func docLibrary(d neoread.Document) string {
	if d.Library == "" {
		return ModeBooks
	}
	return d.Library
}

func docDisplayTitle(d neoread.Document) string {
	if t := strings.TrimSpace(d.Title); t != "" {
		return t
	}
	if t := strings.TrimSpace(d.Metadata.SuggestedTitle); t != "" {
		return t
	}
	return "未命名文档"
}

func navHeading(lang, mode, nav string, boards []neoread.TagBoard, smarts []SmartCategory) string {
	switch {
	case nav == ViewTrash:
		return tr(lang, "回收站", "Trash")
	case nav == ViewRecent:
		return tr(lang, "最近阅读", "Recent")
	case nav == ViewFavorites:
		return tr(lang, "收藏", "Favorites")
	case nav == ViewUnclassified:
		return tr(lang, "未分类", "Unclassified")
	case nav == ViewUnread:
		return tr(lang, "未读论文", "Unread")
	case nav == ViewReading:
		return tr(lang, "在读论文", "Reading")
	case nav == ViewDone:
		return tr(lang, "已读论文", "Finished")
	case nav == ViewGraph:
		return tr(lang, "论文引用图谱", "Citation Graph")
	case strings.HasPrefix(nav, "folder:"):
		return strings.TrimPrefix(nav, "folder:")
	case strings.HasPrefix(nav, "tag:"):
		return "#" + strings.TrimPrefix(nav, "tag:")
	case strings.HasPrefix(nav, "board:"):
		id := strings.TrimPrefix(nav, "board:")
		for _, b := range boards {
			if b.ID == id {
				return b.Name
			}
		}
		return tr(lang, "标签看板", "Tag Board")
	case strings.HasPrefix(nav, "smart:"):
		id := strings.TrimPrefix(nav, "smart:")
		for _, sc := range smarts {
			if sc.ID == id {
				return sc.Name
			}
		}
		return tr(lang, "智能分类", "Smart Folder")
	default:
		if mode == ModeBooks {
			return tr(lang, "全部书籍", "All Books")
		}
		return tr(lang, "全部论文", "All Papers")
	}
}
