package nativeui

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"neoread.local/server/cmd/neoread-macos/nativeclient"
	"neoread.local/server/internal/neoread"
)

func renderActiveDialogs(app *AppStore) {
	ui.DialogFor(app.ActiveDialog, func(kind string, panel ui.Element) {
		switch kind {
		case "import-paper":
			renderImportPaperDialog(app, panel)
		case "zotero":
			renderZoteroDialog(app, panel)
		case "endnote":
			renderEndNoteDialog(app, panel)
		case "category":
			renderCategoryDialog(app, panel)
		case "smart-category":
			renderSmartCategoryDialog(app, panel)
		case "merge":
			renderMergeDialog(app, panel)
		case "cite-export":
			renderCiteExportDialog(app, panel)
		case "tag-cleanup":
			renderTagCleanupDialog(app, panel)
		case "tag-board":
			renderTagBoardDialog(app, panel)
		case "overview":
			renderDocumentOverviewDialog(app, panel)
		case "export-doc":
			renderExportDocumentDialog(app, panel)
		case "usage":
			renderProcessingUsageDialog(app, panel)
		case "figure-preview":
			renderFigurePreviewDialog(app, panel)
		default:
			panel.Label(kind)
			ui.Column().Style(s.Gap(10)).Children(func() {
				ui.Text(kind).Style(styleTitle)
				ui.Button("关闭").OnClick(func() { app.ActiveDialog.Set("") })
			})
		}
	})
}

func renderFigurePreviewDialog(app *AppStore, panel ui.Element) {
	fig := app.FigurePreview.Peek()
	title := strings.TrimSpace(fig.Title)
	if title == "" {
		title = "原图预览"
	}
	panel.Label(title).Style(s.Width(760), s.MaxWidth(920))

	bmpSig := ui.NewSignalFunc[ui.ImageSource](nil, nil)
	if len(fig.ImageBytes) > 0 {
		if bmp, err := ui.DecodeBitmap(fig.ImageBytes); err == nil && bmp != nil {
			bmpSig.Set(bmp)
		}
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text(title).Style(styleTitle)
			if fig.Page > 0 {
				ui.Badge(fmt.Sprintf("第 %d 页", fig.Page))
			}
		})

		ui.Box().Style(s.Width(s.Fill), s.Height(460), s.Radius(8), s.BorderWidth(1), s.BorderColor(colorBorder), s.Background(colorSurface), s.Padding(8)).Children(func() {
			ui.Show(func() bool { return bmpSig.Get() != nil }, func() {
				ui.Image(bmpSig).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
			}, func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text("无法解码矢量图像预览").Style(styleMuted)
				})
			})
		})

		if strings.TrimSpace(fig.Caption) != "" {
			ui.Text(fig.Caption).Style(styleBody)
		}

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			if len(fig.ImageBytes) > 0 && app.Host != nil {
				ui.Button("另存为 PNG…").OnClick(func() {
					raw := append([]byte(nil), fig.ImageBytes...)
					go func() {
						outPath, err := app.Host.SaveFileDialog("figure.png", "png")
						if err != nil || outPath == "" {
							return
						}
						if wErr := os.WriteFile(outPath, raw, 0644); wErr != nil {
							app.Notify(wErr.Error(), true)
							return
						}
						app.Notify("图片已保存", false)
					}()
				})
			}
			ui.PrimaryButton("关闭").OnClick(func() { app.ActiveDialog.Set("") })
		})
	})
}

// 1. Import Paper Dialog (DOI / arXiv / ISBN / URL + Local PDF).
func renderImportPaperDialog(app *AppStore, panel ui.Element) {
	panel.Label("导入论文").Style(s.Width(480))
	refSig := ui.NewSignal("")
	folderSig := ui.NewSignal("")
	busy := ui.NewSignal(false)
	errMsg := ui.NewSignal("")

	ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Text("导入论文").Style(styleTitle)
		ui.Text("输入 DOI、arXiv ID、ISBN 或论文网页链接，或选择本地 PDF 文件。").Style(styleMuted)

		labeledField("标识符 / 链接", refSig, "例如 10.48550/arXiv.1706.03762 或 https://arxiv.org/abs/...")
		labeledField("目标分类（可选）", folderSig, "例如 AI/LLM")

		ui.Show(func() bool { return errMsg.Get() != "" }, func() {
			ui.Text(errMsg).Style(s.FontSize(12), s.TextColor(colorDanger))
		})

		ui.Row().Style(s.Gap(8), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Button("选择本地 PDF…").OnClick(func() {
				folder := strings.TrimSpace(folderSig.Peek())
				app.ActiveDialog.Set("")
				triggerImportPDFDialog(app, folder)
			})
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button("取消").OnClick(func() { app.ActiveDialog.Set("") })
				ui.PrimaryButton("解析并导入").Disabled(busy).OnClick(func() {
					ref := strings.TrimSpace(refSig.Peek())
					if ref == "" {
						errMsg.Set("请输入 DOI、arXiv ID 或链接")
						return
					}
					if app.Client == nil {
						errMsg.Set("本地服务未就绪")
						return
					}
					busy.Set(true)
					errMsg.Set("")
					folder := strings.TrimSpace(folderSig.Peek())
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
						defer cancel()
						_, err := app.Client.ResolveDocument(ctx, ref, ModePapers, folder, "", false)
						if err == nil {
							_ = app.RefreshLibrary(ctx)
						}
						app.PostUI(func() {
							busy.Set(false)
							if err != nil {
								errMsg.Set(err.Error())
								return
							}
							app.ActiveDialog.Set("")
							app.Notify("论文导入成功", false)
						})
					}()
				})
			})
		})
	})
}

// 2. Zotero Import Dialog.
func renderZoteroDialog(app *AppStore, panel ui.Element) {
	panel.Label("从 Zotero 导入").Style(s.Width(580))
	dataDir := ui.NewSignal("")
	linkedBase := ui.NewSignal("")
	autoTranslate := ui.NewSignal(false)
	scanResult := ui.NewSignalFunc((*nativeclient.ImportScanResult)(nil), nil)
	progressMsg := ui.NewSignal("")
	busy := ui.NewSignal(false)
	errMsg := ui.NewSignal("")

	if app.Client != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			if dir, err := app.Client.ZoteroDefaults(ctx); err == nil && dir != "" {
				app.PostUI(func() {
					if dataDir.Peek() == "" {
						dataDir.Set(dir)
					}
				})
			}
		}()
	}

	ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Text("从 Zotero 导入").Style(styleTitle)
		ui.Text("选择本地 Zotero 数据目录（包含 zotero.sqlite 与 storage/），扫描后逐篇导入论文、笔记与批注。").Style(styleMuted)

		ui.Row().Style(s.Gap(8), s.Align(s.End)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
				ui.Text("Zotero 数据目录").Style(styleSmall)
				ui.TextInput(dataDir).Placeholder("~/Zotero").Label("Zotero 数据目录").Style(s.Width(s.Fill))
			})
			ui.Button("浏览…").OnClick(func() {
				if app.Host == nil {
					return
				}
				go func() {
					dir, err := app.Host.OpenFolderDialog("选择 Zotero 数据目录")
					if err == nil && dir != "" {
						app.PostUI(func() { dataDir.Set(dir) })
					}
				}()
			})
		})
		labeledField("链接附件根目录（可选）", linkedBase, "若使用了 ZotFile / 链接附件，可填写其根目录")
		ui.Checkbox(autoTranslate, "导入后自动翻译新论文")

		ui.Show(func() bool { return scanResult.Get() != nil }, func() {
			ui.Column().Style(s.Of(styleCard, s.Width(s.Fill), s.Gap(6))).Children(func() {
				ui.Text(func() string {
					sr := scanResult.Get()
					if sr == nil {
						return ""
					}
					valid := 0
					for _, e := range sr.Entries {
						if e.Issue == "" {
							valid++
						}
					}
					return fmt.Sprintf("已扫描 %d 条记录，其中 %d 篇 PDF 可直接导入", len(sr.Entries), valid)
				}).Style(styleBody)
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(140)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						ui.For(func() []nativeclient.ImportScanEntry {
							if sr := scanResult.Get(); sr != nil {
								if len(sr.Entries) > 30 {
									return sr.Entries[:30]
								}
								return sr.Entries
							}
							return nil
						}, func(e nativeclient.ImportScanEntry) string { return e.ID }, func(e nativeclient.ImportScanEntry) {
							line := e.Title
							if line == "" {
								line = e.Filename
							}
							if e.Issue != "" {
								line += "（跳过：" + e.Issue + "）"
							}
							ui.Text(line).Style(styleSmall)
						})
					})
				})
			})
		})
		ui.Show(func() bool { return progressMsg.Get() != "" }, func() {
			ui.Text(progressMsg).Style(s.FontSize(12), s.TextColor(colorBrand))
		})
		ui.Show(func() bool { return errMsg.Get() != "" }, func() {
			ui.Text(errMsg).Style(s.FontSize(12), s.TextColor(colorDanger))
		})

		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("取消").OnClick(func() { app.ActiveDialog.Set("") })
			ui.Button("扫描目录").Disabled(busy).OnClick(func() {
				dir := strings.TrimSpace(dataDir.Peek())
				if dir == "" || app.Client == nil {
					errMsg.Set("请先填写 Zotero 数据目录")
					return
				}
				busy.Set(true)
				errMsg.Set("")
				progressMsg.Set("")
				linked := strings.TrimSpace(linkedBase.Peek())
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
					defer cancel()
					res, err := app.Client.ScanZotero(ctx, dir, linked)
					app.PostUI(func() {
						busy.Set(false)
						if err != nil {
							errMsg.Set(err.Error())
							return
						}
						cp := res
						scanResult.Set(&cp)
					})
				}()
			})
			ui.PrimaryButton("开始导入").Disabled(func() bool { return busy.Get() || scanResult.Get() == nil }).OnClick(func() {
				sr := scanResult.Peek()
				if sr == nil || app.Client == nil {
					errMsg.Set("请先扫描 Zotero 数据目录")
					return
				}
				busy.Set(true)
				errMsg.Set("")
				autoTr := autoTranslate.Peek()
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
					defer cancel()
					imported, failed := 0, 0
					var firstErr error
					for i, entry := range sr.Entries {
						if entry.Issue != "" {
							continue
						}
						idx := i + 1
						total := len(sr.Entries)
						app.PostUI(func() {
							progressMsg.Set(fmt.Sprintf("正在导入 %d / %d…", idx, total))
						})
						if _, err := app.Client.ImportZoteroEntry(ctx, sr.ID, entry.ID, ModePapers, false, autoTr); err != nil {
							failed++
							if firstErr == nil {
								firstErr = err
							}
							continue
						}
						imported++
					}
					_ = app.RefreshLibrary(ctx)
					app.LogDiagnostic("info", "native.import.zotero_finish", "", map[string]any{"imported": imported, "failed": failed})
					app.PostUI(func() {
						busy.Set(false)
						if imported == 0 && firstErr != nil {
							errMsg.Set(firstErr.Error())
							return
						}
						app.ActiveDialog.Set("")
						app.Notify(fmt.Sprintf("Zotero 导入完成：成功 %d 篇，失败 %d 篇", imported, failed), failed > 0 && imported == 0)
					})
				}()
			})
		})
	})
}

// 3. EndNote Import Dialog.
func renderEndNoteDialog(app *AppStore, panel ui.Element) {
	panel.Label("从 EndNote 导入").Style(s.Width(580))
	sourcePath := ui.NewSignal("")
	autoTranslate := ui.NewSignal(false)
	scanResult := ui.NewSignalFunc((*nativeclient.ImportScanResult)(nil), nil)
	progressMsg := ui.NewSignal("")
	busy := ui.NewSignal(false)
	errMsg := ui.NewSignal("")

	ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Text("从 EndNote 导入").Style(styleTitle)
		ui.Text("选择 EndNote 书库目录（包含 .enl 与 .Data），扫描后批量导入论文。").Style(styleMuted)

		ui.Row().Style(s.Gap(8), s.Align(s.End)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
				ui.Text("EndNote 书库目录").Style(styleSmall)
				ui.TextInput(sourcePath).Placeholder("/path/to/MyLibrary.Data").Label("EndNote 源路径").Style(s.Width(s.Fill))
			})
			ui.Button("选择目录…").OnClick(func() {
				if app.Host == nil {
					return
				}
				go func() {
					p, err := app.Host.OpenFolderDialog("选择 EndNote 书库目录")
					if err == nil && p != "" {
						app.PostUI(func() { sourcePath.Set(p) })
					}
				}()
			})
		})
		ui.Checkbox(autoTranslate, "导入后自动翻译新论文")

		ui.Show(func() bool { return scanResult.Get() != nil }, func() {
			ui.Column().Style(s.Of(styleCard, s.Width(s.Fill), s.Gap(6))).Children(func() {
				ui.Text(func() string {
					sr := scanResult.Get()
					if sr == nil {
						return ""
					}
					valid := 0
					for _, e := range sr.Entries {
						if e.Issue == "" {
							valid++
						}
					}
					return fmt.Sprintf("已扫描 %d 条记录，其中 %d 篇 PDF 可直接导入", len(sr.Entries), valid)
				}).Style(styleBody)
			})
		})
		ui.Show(func() bool { return progressMsg.Get() != "" }, func() {
			ui.Text(progressMsg).Style(s.FontSize(12), s.TextColor(colorBrand))
		})
		ui.Show(func() bool { return errMsg.Get() != "" }, func() {
			ui.Text(errMsg).Style(s.FontSize(12), s.TextColor(colorDanger))
		})

		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("取消").OnClick(func() { app.ActiveDialog.Set("") })
			ui.Button("扫描").Disabled(busy).OnClick(func() {
				p := strings.TrimSpace(sourcePath.Peek())
				if p == "" || app.Client == nil {
					errMsg.Set("请先选择 EndNote 书库目录")
					return
				}
				busy.Set(true)
				errMsg.Set("")
				progressMsg.Set("")
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
					defer cancel()
					res, err := app.Client.ScanEndNote(ctx, p)
					app.PostUI(func() {
						busy.Set(false)
						if err != nil {
							errMsg.Set(err.Error())
							return
						}
						cp := res
						scanResult.Set(&cp)
					})
				}()
			})
			ui.PrimaryButton("开始导入").Disabled(func() bool { return busy.Get() || scanResult.Get() == nil }).OnClick(func() {
				sr := scanResult.Peek()
				if sr == nil || app.Client == nil {
					errMsg.Set("请先扫描 EndNote 书库")
					return
				}
				busy.Set(true)
				errMsg.Set("")
				autoTr := autoTranslate.Peek()
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
					defer cancel()
					imported, failed := 0, 0
					var firstErr error
					for i, entry := range sr.Entries {
						if entry.Issue != "" {
							continue
						}
						idx := i + 1
						total := len(sr.Entries)
						app.PostUI(func() {
							progressMsg.Set(fmt.Sprintf("正在导入 %d / %d…", idx, total))
						})
						if _, err := app.Client.ImportEndNoteEntry(ctx, sr.ID, entry.ID, ModePapers, false, autoTr); err != nil {
							failed++
							if firstErr == nil {
								firstErr = err
							}
							continue
						}
						imported++
					}
					_ = app.RefreshLibrary(ctx)
					app.LogDiagnostic("info", "native.import.endnote_finish", "", map[string]any{"imported": imported, "failed": failed})
					app.PostUI(func() {
						busy.Set(false)
						if imported == 0 && firstErr != nil {
							errMsg.Set(firstErr.Error())
							return
						}
						app.ActiveDialog.Set("")
						app.Notify(fmt.Sprintf("EndNote 导入完成：成功 %d 篇，失败 %d 篇", imported, failed), failed > 0 && imported == 0)
					})
				}()
			})
		})
	})
}

// 4. Category (Paper Folder) Dialog.
func renderCategoryDialog(app *AppStore, panel ui.Element) {
	panel.Label("分类管理").Style(s.Width(460))
	newName := ui.NewSignal("")
	renameFrom := ui.NewSignal("")
	renameTo := ui.NewSignal("")

	ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Text("论文分类管理").Style(styleTitle)
		labeledField("新建分类路径", newName, "例如 AI/Agents")
		ui.PrimaryButton("创建分类").OnClick(func() {
			name := strings.Trim(strings.TrimSpace(newName.Peek()), "/")
			if name == "" {
				return
			}
			folds := slices.Clone(app.CustomFolds.Peek())
			if !slices.Contains(folds, name) {
				folds = append(folds, name)
				app.CustomFolds.Set(folds)
			}
			newName.Set("")
			if app.Client != nil {
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					_ = app.SaveLibraryPreferences(ctx)
				}()
			}
			app.Notify("分类已创建："+name, false)
		})

		ui.Divider()
		ui.Text("重命名 / 合并已有分类").Style(styleSectionHeader)
		labeledField("原分类路径", renameFrom, "原分类名")
		labeledField("目标分类路径", renameTo, "新分类名（留空则删除该分类）")

		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("关闭").OnClick(func() { app.ActiveDialog.Set("") })
			ui.Button("应用更改").OnClick(func() {
				from := strings.TrimSpace(renameFrom.Peek())
				to := strings.TrimSpace(renameTo.Peek())
				if from == "" {
					return
				}
				if app.Client == nil {
					folds := slices.DeleteFunc(slices.Clone(app.CustomFolds.Peek()), func(v string) bool { return v == from })
					if to != "" && !slices.Contains(folds, to) {
						folds = append(folds, to)
					}
					app.CustomFolds.Set(folds)
					app.ActiveDialog.Set("")
					return
				}
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
					defer cancel()
					if _, err := app.Client.ChangeLibraryFolders(ctx, ModePapers, from, to); err != nil {
						app.Notify(err.Error(), true)
						return
					}
					_ = app.RefreshLibrary(ctx)
					app.PostUI(func() { app.ActiveDialog.Set("") })
					app.Notify("分类已更新", false)
				}()
			})
		})
	})
}

// 5. Smart Category Dialog.
func renderSmartCategoryDialog(app *AppStore, panel ui.Element) {
	panel.Label("新建智能分类").Style(s.Width(480))
	nameSig := ui.NewSignal("")
	querySig := ui.NewSignal("")
	tagsSig := ui.NewSignal("")
	venueSig := ui.NewSignal("")
	yearFromSig := ui.NewSignal("")
	yearToSig := ui.NewSignal("")
	statusSig := ui.NewSignal("")
	favOnly := ui.NewSignal(false)

	ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
		ui.Text("新建智能分类").Style(styleTitle)
		labeledField("名称", nameSig, "例如 2024+ 顶会论文")
		labeledField("关键词", querySig, "匹配标题、作者或摘要")
		labeledField("包含标签（逗号分隔）", tagsSig, "llm, reasoning")
		labeledField("期刊 / 会议包含", venueSig, "NeurIPS")
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
				ui.Text("起始年份").Style(styleSmall)
				ui.TextInput(yearFromSig).Placeholder("2022").Label("起始年份")
			})
			ui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
				ui.Text("结束年份").Style(styleSmall)
				ui.TextInput(yearToSig).Placeholder("2026").Label("结束年份")
			})
		})
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text("阅读状态").Style(styleSmall)
			ui.SelectNamed(statusSig, []string{"", "unread", "reading", "done"}, func(v string) string {
				if v == "" {
					return "不限"
				}
				return readingStatusLabel(v)
			}).Label("智能分类状态")
			ui.Checkbox(favOnly, "仅限收藏")
		})

		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("取消").OnClick(func() { app.ActiveDialog.Set("") })
			ui.PrimaryButton("保存智能分类").OnClick(func() {
				name := strings.TrimSpace(nameSig.Peek())
				if name == "" {
					return
				}
				var tags []string
				for _, t := range strings.Split(tagsSig.Peek(), ",") {
					if trimmed := strings.TrimSpace(t); trimmed != "" {
						tags = append(tags, trimmed)
					}
				}
				yf, _ := strconv.Atoi(strings.TrimSpace(yearFromSig.Peek()))
				yt, _ := strconv.Atoi(strings.TrimSpace(yearToSig.Peek()))
				sc := SmartCategory{
					ID:            fmt.Sprintf("smart-%d", time.Now().UnixNano()),
					Name:          name,
					Query:         strings.TrimSpace(querySig.Peek()),
					Tags:          tags,
					ReadingStatus: statusSig.Peek(),
					FavoriteOnly:  favOnly.Peek(),
					Venue:         strings.TrimSpace(venueSig.Peek()),
					YearFrom:      yf,
					YearTo:        yt,
				}
				next := append(slices.Clone(app.SmartCats.Peek()), sc)
				app.SmartCats.Set(next)
				app.ActiveNav.Set("smart:" + sc.ID)
				app.ActiveDialog.Set("")
				if app.Client != nil {
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
						defer cancel()
						_ = app.SaveLibraryPreferences(ctx)
					}()
				}
				app.Notify("智能分类已保存："+name, false)
			})
		})
	})
}

// 6. Merge Duplicate Papers Dialog.
func renderMergeDialog(app *AppStore, panel ui.Element) {
	panel.Label("合并重复论文").Style(s.Width(500))
	candidateIDs := app.SelectedIDs.PeekKeys()
	if len(candidateIDs) < 2 {
		if id := app.DialogDocID.Peek(); id != "" && !slices.Contains(candidateIDs, id) {
			candidateIDs = append(candidateIDs, id)
		}
		for _, d := range app.Docs.Peek() {
			if docLibrary(d) == ModePapers && !slices.Contains(candidateIDs, d.ID) && len(candidateIDs) < 2 {
				candidateIDs = append(candidateIDs, d.ID)
			}
		}
	}
	initialTarget := ""
	if len(candidateIDs) > 0 {
		initialTarget = candidateIDs[0]
	}
	targetID := ui.NewSignal(initialTarget)
	busy := ui.NewSignal(false)

	ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Text("合并重复论文").Style(styleTitle)
		ui.Text("选择要保留为主条目的论文，其余论文的标签、分类、笔记与批注将并入主条目。").Style(styleMuted)

		if len(candidateIDs) < 2 {
			ui.Text("请至少选择两篇论文后再执行合并。").Style(s.FontSize(12), s.TextColor(colorWarn))
		} else {
			ui.RadioGroup(func() {
				for _, id := range candidateIDs {
					label := id
					if d, ok := app.DocumentByID(id); ok {
						label = docDisplayTitle(d)
					}
					ui.Radio(targetID, id, label)
				}
			})
		}

		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("取消").OnClick(func() { app.ActiveDialog.Set("") })
			ui.PrimaryButton("确认合并").Disabled(func() bool { return busy.Get() || len(candidateIDs) < 2 }).OnClick(func() {
				target := targetID.Peek()
				var from []string
				for _, id := range candidateIDs {
					if id != target {
						from = append(from, id)
					}
				}
				if target == "" || len(from) == 0 {
					return
				}
				if app.Client == nil {
					app.ActiveDialog.Set("")
					app.Notify("合并完成", false)
					return
				}
				busy.Set(true)
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					defer cancel()
					_, err := app.Client.MergeDocuments(ctx, target, from)
					if err == nil {
						_ = app.RefreshLibrary(ctx)
					}
					app.PostUI(func() {
						busy.Set(false)
						if err != nil {
							app.Notify(err.Error(), true)
							return
						}
						app.SelectedIDs.Replace(target)
						app.SelectedDocID.Set(target)
						app.ActiveDialog.Set("")
						app.Notify("论文合并成功", false)
					})
				}()
			})
		})
	})
}

// 7. Citation Export Dialog (BibTeX / RIS / APA / GB/T 7714 / MLA).
func renderCiteExportDialog(app *AppStore, panel ui.Element) {
	c := ui.Current()
	panel.Label("导出引用").Style(s.Width(580))
	formatSig := ui.NewSignal("bibtex")

	docsToExport := func() []neoread.Document {
		ids := app.SelectedIDs.PeekKeys()
		if len(ids) == 0 {
			if sel := app.SelectedDocID.Peek(); sel != "" {
				ids = []string{sel}
			}
		}
		var out []neoread.Document
		for _, id := range ids {
			if d, ok := app.DocumentByID(id); ok {
				out = append(out, d)
			}
		}
		return out
	}

	previewText := ui.NewMemo(func() string {
		format := formatSig.Get()
		docs := docsToExport()
		if len(docs) == 0 {
			return "未选择任何论文"
		}
		return FormatCitations(docs, format)
	})

	ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text("导出引用").Style(styleTitle)
			ui.SelectNamed(formatSig, []string{"bibtex", "ris", "apa", "gbt7714", "mla"}, func(v string) string {
				switch v {
				case "bibtex":
					return "BibTeX (.bib)"
				case "ris":
					return "RIS (.ris)"
				case "apa":
					return "APA 7th"
				case "gbt7714":
					return "GB/T 7714"
				default:
					return "MLA 9th"
				}
			}).Label("引用格式")
		})

		ui.ScrollView().Style(s.Width(s.Fill), s.Height(260), s.Padding(10), s.Radius(8), s.BorderWidth(1), s.BorderColor(colorBorder), s.Background(colorSurface)).Children(func() {
			ui.Text(previewText).Style(s.FontSize(12))
		})

		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("关闭").OnClick(func() { app.ActiveDialog.Set("") })
			ui.Button("保存到文件…").OnClick(func() {
				if app.Host == nil {
					return
				}
				content := previewText.Peek()
				ext := "txt"
				if formatSig.Peek() == "bibtex" {
					ext = "bib"
				} else if formatSig.Peek() == "ris" {
					ext = "ris"
				}
				go func() {
					path, err := app.Host.SaveFileDialog("citations."+ext, ext)
					if err != nil || path == "" {
						return
					}
					if err := os.WriteFile(path, []byte(content), 0644); err != nil {
						app.Notify(err.Error(), true)
						return
					}
					app.Notify("引用已保存", false)
				}()
			})
			ui.PrimaryButton("复制到剪贴板").OnClick(func() {
				c.WriteClipboard(previewText.Peek())
				app.Notify("已复制引用到剪贴板", false)
			})
		})
	})
}

// FormatCitations builds BibTeX / RIS / APA / GB/T 7714 / MLA citations for docs.
func FormatCitations(docs []neoread.Document, format string) string {
	var parts []string
	for _, d := range docs {
		title := docDisplayTitle(d)
		author := d.Author
		if author == "" {
			author = "Unknown"
		}
		year := DocumentYear(d)
		yearStr := ""
		if year > 0 {
			yearStr = fmt.Sprint(year)
		}
		venue := d.Metadata.Venue
		key := citationKey(d)
		switch format {
		case "bibtex":
			entryType := "article"
			if d.Metadata.ItemType == "conference" {
				entryType = "inproceedings"
			}
			var b strings.Builder
			fmt.Fprintf(&b, "@%s{%s,\n", entryType, key)
			fmt.Fprintf(&b, "  title = {%s},\n", title)
			fmt.Fprintf(&b, "  author = {%s},\n", author)
			if yearStr != "" {
				fmt.Fprintf(&b, "  year = {%s},\n", yearStr)
			}
			if venue != "" {
				field := "journal"
				if entryType == "inproceedings" {
					field = "booktitle"
				}
				fmt.Fprintf(&b, "  %s = {%s},\n", field, venue)
			}
			if d.Metadata.DOI != "" {
				fmt.Fprintf(&b, "  doi = {%s},\n", d.Metadata.DOI)
			}
			b.WriteString("}")
			parts = append(parts, b.String())
		case "ris":
			var b strings.Builder
			b.WriteString("TY  - JOUR\n")
			fmt.Fprintf(&b, "TI  - %s\n", title)
			fmt.Fprintf(&b, "AU  - %s\n", author)
			if yearStr != "" {
				fmt.Fprintf(&b, "PY  - %s\n", yearStr)
			}
			if venue != "" {
				fmt.Fprintf(&b, "JO  - %s\n", venue)
			}
			if d.Metadata.DOI != "" {
				fmt.Fprintf(&b, "DO  - %s\n", d.Metadata.DOI)
			}
			b.WriteString("ER  -")
			parts = append(parts, b.String())
		case "gbt7714":
			line := fmt.Sprintf("%s. %s[J]. %s", author, title, venue)
			if yearStr != "" {
				line += ", " + yearStr
			}
			line += "."
			parts = append(parts, line)
		case "mla":
			line := fmt.Sprintf("%s. \"%s.\" %s", author, title, venue)
			if yearStr != "" {
				line += ", " + yearStr
			}
			line += "."
			parts = append(parts, line)
		default: // apa
			yr := "n.d."
			if yearStr != "" {
				yr = yearStr
			}
			line := fmt.Sprintf("%s (%s). %s.", author, yr, title)
			if venue != "" {
				line += " " + venue + "."
			}
			if d.Metadata.DOI != "" {
				line += " https://doi.org/" + d.Metadata.DOI
			}
			parts = append(parts, line)
		}
	}
	return strings.Join(parts, "\n\n")
}

func citationKey(d neoread.Document) string {
	first := "paper"
	if fields := strings.Fields(d.Author); len(fields) > 0 {
		first = strings.ToLower(strings.Trim(fields[0], ",.;:"))
	}
	if y := DocumentYear(d); y > 0 {
		return fmt.Sprintf("%s%d", first, y)
	}
	if len(d.ID) >= 6 {
		return first + d.ID[:6]
	}
	return first
}

// 8. Tag Cleanup Dialog.
func renderTagCleanupDialog(app *AppStore, panel ui.Element) {
	panel.Label("标签清理与合并").Style(s.Width(480))
	sourceTag := ui.NewSignal("")
	targetTag := ui.NewSignal("")

	ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Text("标签清理与合并").Style(styleTitle)
		ui.Text("重命名标签、将重复标签合并到目标标签，或留空目标名称以从整个书库移除。").Style(styleMuted)
		labeledField("源标签", sourceTag, "要重命名或删除的标签")
		labeledField("目标标签（留空表示删除）", targetTag, "合并后的新标签名")

		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("关闭").OnClick(func() { app.ActiveDialog.Set("") })
			ui.PrimaryButton("执行").OnClick(func() {
				from := strings.TrimSpace(sourceTag.Peek())
				to := strings.TrimSpace(targetTag.Peek())
				if from == "" {
					return
				}
				lib := app.LibraryMode.Peek()
				if app.Client == nil {
					app.ActiveDialog.Set("")
					app.Notify("标签已更新", false)
					return
				}
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
					defer cancel()
					if _, err := app.Client.ChangeLibraryTags(ctx, lib, from, to); err != nil {
						app.Notify(err.Error(), true)
						return
					}
					_ = app.RefreshLibrary(ctx)
					app.PostUI(func() { app.ActiveDialog.Set("") })
					app.Notify("标签清理完成", false)
				}()
			})
		})
	})
}
