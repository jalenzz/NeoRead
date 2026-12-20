package nativeui

import (
	"context"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"neoread.local/server/internal/neoread"
)

func renderBookLibrary(app *AppStore) {
	ui.Split(app.InspectorWidth, func() {
		renderBookGridPane(app)
	}, func() {
		renderBookDetail(app)
	}).
		Second().
		Collapsed(func() bool { return !app.InspectorOpen.Get() }).
		Reset(320).
		Limits(ui.SplitLimits{FirstMin: 420, SecondMin: 260, SecondMax: 480}).
		Style(s.Width(s.Fill), s.Height(s.Fill))
}

func renderBookGridPane(app *AppStore) {
	sortBy := ui.NewSignal("recent") // recent | created | title | progress
	cardWidth := ui.NewSignal(float64(180))

	filteredBooks := ui.NewMemoFunc(func() []neoread.Document {
		docs := app.Docs.Get()
		nav := app.ActiveNav.Get()
		query := app.SearchQuery.Get()
		tag := app.ActiveTag.Get()
		sb := sortBy.Get()

		out := make([]neoread.Document, 0, len(docs))
		for _, d := range docs {
			if app.MatchesDocumentFilter(d, ModeBooks, nav, query, tag, "") {
				out = append(out, d)
			}
		}
		slices.SortStableFunc(out, func(a, b neoread.Document) int {
			switch sb {
			case "title":
				return strings.Compare(strings.ToLower(docDisplayTitle(a)), strings.ToLower(docDisplayTitle(b)))
			case "progress":
				if a.Percentage > b.Percentage {
					return -1
				}
				if a.Percentage < b.Percentage {
					return 1
				}
				return 0
			case "created":
				return strings.Compare(b.CreatedAt, a.CreatedAt)
			default: // recent
				if a.LastOpenedAt != b.LastOpenedAt {
					return strings.Compare(b.LastOpenedAt, a.LastOpenedAt)
				}
				return strings.Compare(b.CreatedAt, a.CreatedAt)
			}
		})
		return out
	}, nil)

	activeBoard := ui.NewMemoFunc(func() *neoread.TagBoard {
		nav := app.ActiveNav.Get()
		if !strings.HasPrefix(nav, "board:") {
			return nil
		}
		id := strings.TrimPrefix(nav, "board:")
		for _, b := range app.TagBoards.Get() {
			if b.ID == id {
				cp := b
				return &cp
			}
		}
		return nil
	}, nil)

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// Top controls: sort, card size, board actions, import PDF.
		ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12, 8, 12), s.Gap(8), s.Align(s.Center), s.Wrap(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorBorderSubtle)).Children(func() {
			ui.Text("排序").Style(styleSmall)
			ui.SelectNamed(sortBy, []string{"recent", "created", "title", "progress"}, func(v string) string {
				switch v {
				case "created":
					return "添加时间"
				case "title":
					return "标题"
				case "progress":
					return "阅读进度"
				default:
					return "最近阅读"
				}
			}).Label("书籍排序")

			ui.Show(func() bool { return app.ActiveTag.Get() != "" }, func() {
				ui.Button(func() string { return "#" + app.ActiveTag.Get() + " ×" }).
					Style(styleBrandPill).
					OnClick(func() { app.ActiveTag.Set("") })
			})

			ui.Spacer()

			ui.Text("封面大小").Style(styleSmall)
			ui.Slider(cardWidth, 148, 240).Label("封面缩放").Style(s.Width(96))

			ui.Button("新建看板").OnClick(func() {
				app.DialogBoardID.Set("")
				app.ActiveDialog.Set("tag-board")
			})

			ui.PrimaryButton("导入 PDF").OnClick(func() { triggerImportPDFDialog(app, "") })

			ui.Text(func() string {
				return fmt.Sprintf("%d 本", len(filteredBooks.Get()))
			}).Style(styleMuted)
		})

		// Active TagBoard banner with edit/delete actions.
		ui.Show(func() bool { return activeBoard.Get() != nil }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12, 8, 12), s.Gap(8), s.Align(s.Center), s.Background(colorSurface), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorBorderSubtle)).Children(func() {
				ui.Text(func() string {
					if b := activeBoard.Get(); b != nil {
						matchLabel := "匹配任一标签"
						if b.Match == "all" {
							matchLabel = "匹配全部标签"
						}
						return fmt.Sprintf("看板：%s · %s (%s)", b.Name, strings.Join(b.Tags, ", "), matchLabel)
					}
					return ""
				}).Style(styleBody)
				ui.Spacer()
				ui.Button("编辑看板").OnClick(func() {
					if b := activeBoard.Peek(); b != nil {
						app.DialogBoardID.Set(b.ID)
						app.ActiveDialog.Set("tag-board")
					}
				})
				ui.Button("删除看板").OnClick(func() {
					b := activeBoard.Peek()
					if b == nil {
						return
					}
					deleteTagBoardAsync(app, b.ID)
				})
			})
		})

		// Empty state vs virtualized cover GridView bound reactively to cardWidth zoom slider.
		cardStep := ui.NewMemo(func() int {
			return int(math.Round(cardWidth.Get()/12.0)) * 12
		})
		ui.Show(func() bool { return len(filteredBooks.Get()) == 0 }, func() {
			ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(24)).Children(func() {
				ui.Text("暂无 PDF 书籍").Style(styleSubtitle)
				ui.Text("拖入 PDF 文档或点击“导入 PDF”添加到书库").Style(styleMuted)
				ui.PrimaryButton("导入 PDF").OnClick(func() { triggerImportPDFDialog(app, "") })
			})
		}, func() {
			ui.Box().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
				ui.DynamicOn(cardStep.Get, func(w int) {
					if w < 140 {
						w = 148
					}
					h := int(float64(w) * 1.42)
					ui.GridView(filteredBooks, func(d neoread.Document) string { return d.ID }, func(d neoread.Document, r ui.ListRow) {
						renderBookCard(app, d, r)
					}).
						CellSize(float32(w), float32(h)).
						Select(app.SelectedDocID).
						ItemLabel(func(d neoread.Document) string { return docDisplayTitle(d) }).
						OnActivate(func(d neoread.Document) {
							app.SelectedDocID.Set(d.ID)
							app.OpenDocument(d)
						}).
						Label("书籍封面网格").
						Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(16))
				})
			})
		})
	})
}

func renderBookCard(app *AppStore, d neoread.Document, _ ui.ListRow) {
	title := docDisplayTitle(d)
	author := strings.TrimSpace(d.Author)
	if author == "" {
		author = "未知作者"
	}

	// Load real PDF cover image asynchronously from disk if available.
	coverBmp := ui.NewSignalFunc[ui.ImageSource](nil, nil)
	if app.Host != nil {
		if coverPath := app.Host.DocumentCoverPath(d); coverPath != "" {
			c := ui.Current()
			post := c.Post
			go func(path string) {
				raw, err := os.ReadFile(path)
				if err != nil || len(raw) == 0 {
					return
				}
				bmp, err := ui.DecodeBitmap(raw)
				if err != nil || bmp == nil {
					return
				}
				post(func() { coverBmp.Set(bmp) })
			}(coverPath)
		}
	}

	ui.Column().
		Style(s.Of(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Padding(10),
			s.Gap(8),
			s.Radius(10),
			s.BorderWidth(1),
			s.BorderColor(colorBorder),
			s.Background(colorSurface),
		)).
		ContextMenu(func(m *ui.Menu) {
			m.Item("打开阅读").OnClick(func() { app.OpenDocument(d) })
			favLabel := "收藏"
			if d.Favorite {
				favLabel = "取消收藏"
			}
			m.Item(favLabel).OnClick(func() {
				patchDocumentAsync(app, d.ID, map[string]any{"favorite": !d.Favorite}, "已更新收藏")
			})
			m.Item("文档概览").OnClick(func() {
				app.DialogDocID.Set(d.ID)
				app.ActiveDialog.Set("overview")
			})
			m.Item("处理统计").OnClick(func() {
				app.DialogDocID.Set(d.ID)
				app.ActiveDialog.Set("usage")
			})
			m.Item("重新解析版面").OnClick(func() { reparseDocumentAsync(app, d.ID) })
			m.Separator()
			m.Item("移至回收站").OnClick(func() { trashDocumentsAsync(app, []string{d.ID}) })
		}).
		Children(func() {
			// Cover surface with real cover image (when available), single-stage processing badge, and progress bar.
			ui.Column().Style(s.Of(
				s.Width(s.Fill),
				s.Grow(1),
				s.Padding(8),
				s.Radius(8),
				s.Justify(s.SpaceBetween),
				s.Background(coverTintForID(d.ID)),
				s.BorderWidth(1),
				s.BorderColor(colorBorderSubtle),
			)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
					ui.Text("PDF").Style(s.Of(stylePill, s.FontSize(10)))
					if d.Favorite {
						ui.Text("★").Style(s.FontSize(12), s.TextColor(colorBrand))
					}
				})

				ui.Show(func() bool { return coverBmp.Get() != nil }, func() {
					ui.Image(coverBmp).Fit(ui.Cover).Style(s.Width(s.Fill), s.Grow(1), s.Radius(6))
				})

				// Single-stage background processing overlay on the cover (hidden once completed).
				ui.Show(func() bool {
					p, ok := app.Processing.Get()[d.ID]
					return ok && (p.Status == "running" || p.Status == "queued" || p.Status == "failed")
				}, func() {
					ui.Column().Style(s.Width(s.Fill), s.Padding(6, 8, 6, 8), s.Radius(6), s.Background(colorBg), s.Gap(4)).Children(func() {
						ui.Text(func() string {
							p := app.Processing.Get()[d.ID]
							stage := p.Detail
							if stage == "" {
								stage = p.Phase
							}
							if p.Status == "failed" {
								return "处理失败：" + stage
							}
							if p.Phase == "translating" && p.TranslationsTotal > 0 {
								return fmt.Sprintf("翻译中 (%d/%d)", p.TranslationsDone, p.TranslationsTotal)
							}
							if p.PagesTotal > 0 {
								return fmt.Sprintf("%s (%d/%d)", stage, p.PagesDone, p.PagesTotal)
							}
							if stage == "" {
								return "正在处理…"
							}
							return stage
						}).Style(s.FontSize(11), s.NoWrap(true), s.TextColor(colorInk))
					})
				})

				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.ProgressBar(d.Percentage).Style(s.Width(s.Fill), s.Height(3))
				})
			})

			// Truncated title and author (AGENTS.md: library titles must truncate within cards).
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.NoWrap(true), s.TextColor(colorInk))
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(4)).Children(func() {
					ui.Text(author).Style(s.FontSize(11), s.NoWrap(true), s.TextColor(colorInkMuted), s.Grow(1))
					ui.Text(fmt.Sprintf("%.0f%%", d.Percentage*100)).Style(s.FontSize(11), s.TextColor(colorInkMuted))
				})
			})
		})
}

func coverTintForID(id string) s.Color {
	palette := []s.Color{
		s.LightDark(s.Hex("#f3efe6"), s.Hex("#2d2926")),
		s.LightDark(s.Hex("#eef2f0"), s.Hex("#242c29")),
		s.LightDark(s.Hex("#f0eef4"), s.Hex("#2a2630")),
		s.LightDark(s.Hex("#f5edea"), s.Hex("#302523")),
	}
	sum := 0
	for i := 0; i < len(id); i++ {
		sum += int(id[i])
	}
	return palette[sum%len(palette)]
}

func renderBookDetail(app *AppStore) {
	titleSig := ui.NewSignal("")
	authorSig := ui.NewSignal("")
	catSig := ui.NewSignal("")
	newTagSig := ui.NewSignal("")

	ui.Watch(app.SelectedDocID.Get, func(docID, _ string) {
		if d, ok := app.DocumentByID(docID); ok && docLibrary(d) == ModeBooks {
			titleSig.Set(d.Title)
			authorSig.Set(d.Author)
			catSig.Set(d.Category)
		}
	})

	selectedBook := ui.NewMemoFunc(func() *neoread.Document {
		id := app.SelectedDocID.Get()
		for _, d := range app.Docs.Get() {
			if d.ID == id && docLibrary(d) == ModeBooks {
				cp := d
				return &cp
			}
		}
		return nil
	}, nil)

	ui.Column().Style(styleInspectorSurface).Children(func() {
		ui.Show(func() bool { return selectedBook.Get() == nil }, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(20), s.Gap(6)).Children(func() {
				ui.Text("未选择书籍").Style(styleSubtitle)
				ui.Text("点击书库中的 PDF 书籍查看详情、标签与概览").Style(styleMuted)
			})
		}, func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(14), s.Gap(12)).Children(func() {
					ui.Text(func() string {
						if d := selectedBook.Get(); d != nil {
							return docDisplayTitle(*d)
						}
						return ""
					}).Style(styleTitle)

					ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
						ui.PrimaryButton("打开阅读").OnClick(func() {
							if d := selectedBook.Peek(); d != nil {
								app.OpenDocument(*d)
							}
						})
						ui.Button("文档概览").OnClick(func() {
							if d := selectedBook.Peek(); d != nil {
								app.DialogDocID.Set(d.ID)
								app.ActiveDialog.Set("overview")
							}
						})
						ui.Button("统计").OnClick(func() {
							if d := selectedBook.Peek(); d != nil {
								app.DialogDocID.Set(d.ID)
								app.ActiveDialog.Set("usage")
							}
						})
					})

					ui.Divider()

					labeledField("书名", titleSig, "书籍标题")
					labeledField("作者", authorSig, "作者")
					ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
						ui.Text("文档类型").Style(styleSmall)
						ui.SelectNamed(catSig, []string{"", "book", "article", "paper"}, func(v string) string {
							switch v {
							case "book":
								return "书籍 (book)"
							case "article":
								return "文章 (article)"
							case "paper":
								return "论文 (paper)"
							default:
								return "未设置"
							}
						}).Label("书籍分类")
					})

					ui.Row().Style(s.Gap(8)).Children(func() {
						ui.PrimaryButton("保存信息").OnClick(func() {
							d := selectedBook.Peek()
							if d == nil {
								return
							}
							patch := map[string]any{
								"title":  strings.TrimSpace(titleSig.Peek()),
								"author": strings.TrimSpace(authorSig.Peek()),
							}
							// Backend strictly accepts category ∈ {"book", "article", "paper"}.
							if cat := strings.TrimSpace(catSig.Peek()); cat == "book" || cat == "article" || cat == "paper" {
								patch["category"] = cat
							}
							patchDocumentAsync(app, d.ID, patch, "书籍信息已保存")
						})
						ui.Button(func() string {
							if d := selectedBook.Get(); d != nil && d.Favorite {
								return "取消收藏"
							}
							return "收藏"
						}).OnClick(func() {
							if d := selectedBook.Peek(); d != nil {
								patchDocumentAsync(app, d.ID, map[string]any{"favorite": !d.Favorite}, "已更新收藏")
							}
						})
					})

					ui.Divider()

					ui.Text("标签").Style(styleSectionHeader)
					ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
						ui.For(func() []string {
							if d := selectedBook.Get(); d != nil {
								return d.Tags
							}
							return nil
						}, func(t string) string { return t }, func(tag string) {
							ui.Button("#" + tag + " ×").Style(stylePill).OnClick(func() {
								d := selectedBook.Peek()
								if d == nil {
									return
								}
								next := slices.DeleteFunc(slices.Clone(d.Tags), func(v string) bool { return v == tag })
								patchDocumentAsync(app, d.ID, map[string]any{"tags": next}, "已移除标签")
							})
						})
					})
					ui.Row().Style(s.Gap(6)).Children(func() {
						ui.TextInput(newTagSig).Placeholder("添加标签").Label("书籍新标签").Style(s.Grow(1))
						ui.Button("添加").Label("添加书籍标签").OnClick(func() {
							d := selectedBook.Peek()
							tag := strings.TrimSpace(newTagSig.Peek())
							if d == nil || tag == "" {
								return
							}
							next := slices.Clone(d.Tags)
							if !containsFold(next, tag) {
								next = append(next, tag)
							}
							newTagSig.Set("")
							patchDocumentAsync(app, d.ID, map[string]any{"tags": next}, "已添加标签")
						})
					})

					ui.Divider()

					ui.Column().Style(s.Gap(4)).Children(func() {
						ui.Text(func() string {
							if d := selectedBook.Get(); d != nil {
								return fmt.Sprintf("阅读进度：%.0f%% · 批注 %d · 高亮 %d", d.Percentage*100, d.NoteCount, d.HighlightCount)
							}
							return ""
						}).Style(styleMuted)
						ui.Text(func() string {
							if d := selectedBook.Get(); d != nil {
								return fmt.Sprintf("文件大小：%.1f MB", float64(d.Size)/(1024*1024))
							}
							return ""
						}).Style(styleMuted)
					})

					ui.Row().Style(s.Gap(8)).Children(func() {
						ui.Button("重新解析").OnClick(func() {
							if d := selectedBook.Peek(); d != nil {
								reparseDocumentAsync(app, d.ID)
							}
						})
						ui.Button("移至回收站").OnClick(func() {
							if d := selectedBook.Peek(); d != nil {
								trashDocumentsAsync(app, []string{d.ID})
								app.SelectedDocID.Set("")
							}
						})
					})
				})
			})
		})
	})
}

func reparseDocumentAsync(app *AppStore, docID string) {
	if app.Client == nil {
		app.Notify("已请求重新解析", false)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := app.Client.ReparseDocument(ctx, docID, true); err != nil {
			app.Notify(err.Error(), true)
			return
		}
		_ = app.RefreshLibrary(ctx)
		app.Notify("已加入重新解析队列", false)
	}()
}

func deleteTagBoardAsync(app *AppStore, boardID string) {
	if app.Client == nil {
		next := slices.DeleteFunc(slices.Clone(app.TagBoards.Peek()), func(b neoread.TagBoard) bool { return b.ID == boardID })
		app.TagBoards.Set(next)
		app.ActiveNav.Set(ViewAll)
		app.Notify("标签看板已删除", false)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := app.Client.DeleteTagBoard(ctx, boardID); err != nil {
			app.Notify(err.Error(), true)
			return
		}
		_ = app.RefreshLibrary(ctx)
		app.PostUI(func() {
			if app.ActiveNav.Peek() == "board:"+boardID {
				app.ActiveNav.Set(ViewAll)
			}
		})
		app.Notify("标签看板已删除", false)
	}()
}
