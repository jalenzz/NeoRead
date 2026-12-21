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

func renderPaperDetail(app *AppStore) {
	detailTab := ui.NewSignal(0) // 0=信息, 1=附件, 2=关联, 3=笔记

	// Editable signals synchronized with the currently selected paper.
	titleSig := ui.NewSignal("")
	transTitleSig := ui.NewSignal("")
	authorSig := ui.NewSignal("")
	venueSig := ui.NewSignal("")
	dateSig := ui.NewSignal("")
	doiSig := ui.NewSignal("")
	arxivSig := ui.NewSignal("")
	statusSig := ui.NewSignal("unread")
	ratingSig := ui.NewSignal("0")
	remarkSig := ui.NewSignal("")
	abstractSig := ui.NewSignal("")
	newTagSig := ui.NewSignal("")
	newFolderSig := ui.NewSignal("")
	newLinkTitle := ui.NewSignal("")
	newLinkURL := ui.NewSignal("")
	relatePickID := ui.NewSignal("")

	attachments := ui.NewSignalFunc([]neoread.PaperAttachment{}, nil)
	noteBody := ui.NewSignal("")
	noteSaving := ui.NewSignal(false)

	syncFromSelected := func(docID string) {
		doc, ok := app.DocumentByID(docID)
		if !ok {
			return
		}
		titleSig.Set(doc.Title)
		transTitleSig.Set(doc.Metadata.TranslatedTitle)
		authorSig.Set(doc.Author)
		venueSig.Set(doc.Metadata.Venue)
		dateSig.Set(doc.Metadata.Date)
		doiSig.Set(doc.Metadata.DOI)
		arxivSig.Set(doc.Metadata.ArXiv)
		st := doc.ReadingStatus
		if st == "" {
			st = "unread"
		}
		statusSig.Set(st)
		ratingSig.Set(fmt.Sprint(doc.Metadata.Rating))
		remarkSig.Set(doc.Metadata.Remark)
		abstractSig.Set(doc.Metadata.Abstract)

		if app.Client != nil {
			go func(id string) {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if items, err := app.Client.ListAttachments(ctx, id); err == nil {
					app.PostUI(func() {
						if app.SelectedDocID.Peek() == id {
							attachments.Set(items)
						}
					})
				}
				if note, err := app.Client.GetNote(ctx, id); err == nil {
					app.PostUI(func() {
						if app.SelectedDocID.Peek() == id {
							noteBody.Set(note.Body)
						}
					})
				}
			}(doc.ID)
		}
	}

	ui.Watch(app.SelectedDocID.Get, func(docID, _ string) {
		if docID != "" {
			syncFromSelected(docID)
		}
	})

	selectedDoc := ui.NewMemoFunc(func() *neoread.Document {
		id := app.SelectedDocID.Get()
		for _, d := range app.Docs.Get() {
			if d.ID == id {
				copyDoc := d
				return &copyDoc
			}
		}
		return nil
	}, nil)

	ui.Column().Style(styleInspectorSurface).Children(func() {
		ui.Show(func() bool { return selectedDoc.Get() == nil }, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(20), s.Gap(6)).Children(func() {
				ui.Text("未选择论文").Style(styleSubtitle)
				ui.Text("点击列表中的论文以查看和编辑元数据、附件、关联与笔记").Style(styleMuted)
			})
		}, func() {
			// Header & quick actions.
			ui.Column().Style(s.Width(s.Fill), s.Padding(12, 12, 8, 12), s.Gap(8), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorBorderSubtle)).Children(func() {
				ui.Text(func() string {
					if d := selectedDoc.Get(); d != nil {
						return docDisplayTitle(*d)
					}
					return ""
				}).Style(s.FontSize(14), s.FontWeight(s.Semibold))

				ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
					ui.PrimaryButton("打开阅读").OnClick(func() {
						if d := selectedDoc.Peek(); d != nil {
							app.OpenDocument(*d)
						}
					})
					ui.Button("概览").OnClick(func() {
						if d := selectedDoc.Peek(); d != nil {
							app.DialogDocID.Set(d.ID)
							app.ActiveDialog.Set("overview")
						}
					})
					ui.Button("引用").OnClick(func() {
						if d := selectedDoc.Peek(); d != nil {
							app.SelectedIDs.Replace(d.ID)
							app.ActiveDialog.Set("cite-export")
						}
					})
					ui.Button("统计").OnClick(func() {
						if d := selectedDoc.Peek(); d != nil {
							app.DialogDocID.Set(d.ID)
							app.ActiveDialog.Set("usage")
						}
					})
				})

				ui.Tabs(detailTab, "信息", "附件", "关联", "笔记").Style(s.Width(s.Fill))
			})

			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
				ui.TabPanels(detailTab,
					// Panel 0: Metadata + folders + tags.
					func() {
						ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(10)).Children(func() {
							labeledField("标题", titleSig, "论文标题")
							labeledField("中文译题", transTitleSig, "可选中文标题")
							labeledField("作者", authorSig, "作者列表")
							labeledField("期刊 / 会议", venueSig, "如 NeurIPS, Nature")
							labeledField("日期", dateSig, "YYYY 或 YYYY-MM-DD")
							labeledField("DOI", doiSig, "10.xxxx/...")
							labeledField("arXiv", arxivSig, "2401.00001")

							ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
								ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
									ui.Text("状态").Style(s.Of(styleSmall, s.NoWrap(true)))
									ui.SelectNamed(statusSig, []string{"unread", "reading", "done"}, readingStatusLabel).Label("阅读状态").Style(s.Width(s.Fill))
								})
								ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
									ui.Text("评分").Style(s.Of(styleSmall, s.NoWrap(true)))
									ui.Select(ratingSig, []string{"0", "1", "2", "3", "4", "5"}).Label("论文评分").Style(s.Width(s.Fill))
								})
							})

							labeledField("备注", remarkSig, "个人备注")

							ui.Column().Style(s.Gap(4)).Children(func() {
								ui.Text("摘要").Style(styleSmall)
								ui.TextArea(abstractSig).Label("论文摘要").Style(s.Width(s.Fill), s.Height(84))
							})

							ui.Row().Style(s.Gap(8)).Children(func() {
								ui.PrimaryButton("保存元数据").OnClick(func() {
									d := selectedDoc.Peek()
									if d == nil {
										return
									}
									rating := 0
									_, _ = fmt.Sscanf(ratingSig.Peek(), "%d", &rating)
									// Only send manually editable fields accepted by internal/neoread/metadata.go
									// (never include internal fields such as sources/lookup/lookedUpAt).
									metaPatch := map[string]any{
										"translatedTitle": strings.TrimSpace(transTitleSig.Peek()),
										"venue":           strings.TrimSpace(venueSig.Peek()),
										"date":            strings.TrimSpace(dateSig.Peek()),
										"doi":             strings.TrimSpace(doiSig.Peek()),
										"arxiv":           strings.TrimSpace(arxivSig.Peek()),
										"remark":          strings.TrimSpace(remarkSig.Peek()),
										"abstract":        strings.TrimSpace(abstractSig.Peek()),
										"rating":          rating,
									}

									patchDocumentAsync(app, d.ID, map[string]any{
										"title":         strings.TrimSpace(titleSig.Peek()),
										"author":        strings.TrimSpace(authorSig.Peek()),
										"readingStatus": statusSig.Peek(),
										"metadata":      metaPatch,
									}, "元数据已保存")
								})
								ui.Button("联网补全").OnClick(func() {
									if d := selectedDoc.Peek(); d != nil {
										lookupMetadataAsync(app, d.ID, doiSig.Peek())
									}
								})
							})

							ui.Divider()

							// Folders section.
							ui.Text("所属分类").Style(styleSectionHeader)
							ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
								ui.For(func() []string {
									if d := selectedDoc.Get(); d != nil {
										return d.Folders
									}
									return nil
								}, func(f string) string { return f }, func(folder string) {
									ui.Button(folder + " ×").Style(stylePill).OnClick(func() {
										d := selectedDoc.Peek()
										if d == nil {
											return
										}
										next := slices.DeleteFunc(slices.Clone(d.Folders), func(v string) bool { return v == folder })
										patchDocumentAsync(app, d.ID, map[string]any{"folders": next}, "已移除分类")
									})
								})
							})
							ui.Row().Style(s.Gap(6)).Children(func() {
								ui.TextInput(newFolderSig).Placeholder("输入分类路径，如 AI/LLM").Label("添加分类").Style(s.Grow(1))
								ui.Button("添加").Label("添加分类按钮").OnClick(func() {
									d := selectedDoc.Peek()
									f := strings.TrimSpace(newFolderSig.Peek())
									if d == nil || f == "" {
										return
									}
									next := slices.Clone(d.Folders)
									if !slices.Contains(next, f) {
										next = append(next, f)
									}
									newFolderSig.Set("")
									patchDocumentAsync(app, d.ID, map[string]any{"folders": next}, "已添加分类")
								})
							})

							ui.Divider()

							// Tags section.
							ui.Text("标签").Style(styleSectionHeader)
							ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
								ui.For(func() []string {
									if d := selectedDoc.Get(); d != nil {
										return d.Tags
									}
									return nil
								}, func(t string) string { return t }, func(tag string) {
									ui.Button("#" + tag + " ×").Style(stylePill).OnClick(func() {
										d := selectedDoc.Peek()
										if d == nil {
											return
										}
										next := slices.DeleteFunc(slices.Clone(d.Tags), func(v string) bool { return v == tag })
										patchDocumentAsync(app, d.ID, map[string]any{"tags": next}, "已移除标签")
									})
								})
							})
							ui.Row().Style(s.Gap(6)).Children(func() {
								ui.TextInput(newTagSig).Placeholder("新标签名").Label("添加标签").Style(s.Grow(1))
								ui.Button("添加").Label("添加标签按钮").OnClick(func() {
									d := selectedDoc.Peek()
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
						})
					},

					// Panel 1: Attachments.
					func() {
						ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(10)).Children(func() {
							ui.Row().Style(s.Gap(8)).Children(func() {
								ui.Button("添加文件附件…").OnClick(func() {
									d := selectedDoc.Peek()
									if d == nil || app.Host == nil || app.Client == nil {
										return
									}
									go func(docID string) {
										path, err := app.Host.OpenFileDialog("选择附件文件", nil)
										if err != nil || path == "" {
											return
										}
										ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
										defer cancel()
										if _, err := app.Client.AddAttachmentFile(ctx, docID, path, ""); err != nil {
											app.Notify(err.Error(), true)
											return
										}
										if items, err := app.Client.ListAttachments(ctx, docID); err == nil {
											app.PostUI(func() { attachments.Set(items) })
										}
										app.Notify("附件已添加", false)
									}(d.ID)
								})
							})

							ui.Column().Style(styleCard).Children(func() {
								ui.Text("添加网页链接附件").Style(styleSmall)
								ui.TextInput(newLinkTitle).Placeholder("名称（如 Code / Slides）").Label("链接名称").Style(s.Width(s.Fill))
								ui.TextInput(newLinkURL).Placeholder("https://...").Label("链接地址").Style(s.Width(s.Fill))
								ui.Button("添加链接").OnClick(func() {
									d := selectedDoc.Peek()
									rawURL := strings.TrimSpace(newLinkURL.Peek())
									title := strings.TrimSpace(newLinkTitle.Peek())
									if d == nil || rawURL == "" || app.Client == nil {
										return
									}
									go func(docID string) {
										ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
										defer cancel()
										if _, err := app.Client.AddAttachmentURL(ctx, docID, title, rawURL); err != nil {
											app.Notify(err.Error(), true)
											return
										}
										if items, err := app.Client.ListAttachments(ctx, docID); err == nil {
											app.PostUI(func() {
												attachments.Set(items)
												newLinkTitle.Set("")
												newLinkURL.Set("")
											})
										}
										app.Notify("链接附件已添加", false)
									}(d.ID)
								})
							})

							ui.Show(func() bool { return len(attachments.Get()) == 0 }, func() {
								ui.Text("暂无附件").Style(styleMuted)
							}, func() {
								ui.For(attachments, func(a neoread.PaperAttachment) string { return a.ID }, func(att neoread.PaperAttachment) {
									ui.Row().Style(s.Of(styleCard, s.Justify(s.SpaceBetween), s.Align(s.Center))).Children(func() {
										ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
											label := att.Title
											if label == "" {
												label = att.Filename
											}
											if label == "" {
												label = att.URL
											}
											ui.Text(label).Style(styleBody)
											ui.Text(att.Kind).Style(styleSmall)
										})
										if att.URL != "" {
											ui.Button("打开").OnClick(func() {
												if app.Host != nil {
													_ = app.Host.OpenExternalURL(att.URL)
												}
											})
										}
										ui.Button("删除").OnClick(func() {
											d := selectedDoc.Peek()
											if d == nil || app.Client == nil {
												return
											}
											go func(docID, attID string) {
												ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
												defer cancel()
												if err := app.Client.DeleteAttachment(ctx, docID, attID); err != nil {
													app.Notify(err.Error(), true)
													return
												}
												if items, err := app.Client.ListAttachments(ctx, docID); err == nil {
													app.PostUI(func() { attachments.Set(items) })
												}
											}(d.ID, att.ID)
										})
									})
								})
							})
						})
					},

					// Panel 2: Related Papers.
					func() {
						ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(10)).Children(func() {
							ui.Text("已关联论文").Style(styleSectionHeader)
							ui.For(func() []string {
								if d := selectedDoc.Get(); d != nil {
									return d.Related
								}
								return nil
							}, func(id string) string { return id }, func(relID string) {
								ui.Row().Style(s.Of(styleCard, s.Justify(s.SpaceBetween), s.Align(s.Center))).Children(func() {
									ui.Button(func() string {
										if other, ok := app.DocumentByID(relID); ok {
											return docDisplayTitle(other)
										}
										return relID
									}).OnClick(func() {
										app.SelectedDocID.Set(relID)
									})
									ui.Button("解除").OnClick(func() {
										d := selectedDoc.Peek()
										if d == nil || app.Client == nil {
											return
										}
										go func(id, other string) {
											ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
											defer cancel()
											if err := app.Client.UnrelateDocuments(ctx, id, other); err != nil {
												app.Notify(err.Error(), true)
												return
											}
											_ = app.RefreshLibrary(ctx)
										}(d.ID, relID)
									})
								})
							})

							ui.Divider()
							ui.Text("添加关联论文").Style(styleSectionHeader)
							otherPaperIDs := ui.NewMemoFunc(func() []string {
								cur := app.SelectedDocID.Get()
								var ids []string
								for _, d := range app.Docs.Get() {
									if docLibrary(d) == ModePapers && d.ID != cur {
										ids = append(ids, d.ID)
									}
								}
								return ids
							}, slices.Equal)
							ui.SelectNamed(relatePickID, otherPaperIDs, func(id string) string {
								if d, ok := app.DocumentByID(id); ok {
									return docDisplayTitle(d)
								}
								return id
							}).Label("选择关联论文")
							ui.Button("建立关联").OnClick(func() {
								d := selectedDoc.Peek()
								target := relatePickID.Peek()
								if d == nil || target == "" || app.Client == nil {
									return
								}
								go func(id, other string) {
									ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
									defer cancel()
									if err := app.Client.RelateDocuments(ctx, id, other); err != nil {
										app.Notify(err.Error(), true)
										return
									}
									_ = app.RefreshLibrary(ctx)
									app.Notify("已关联论文", false)
								}(d.ID, target)
							})
						})
					},

					// Panel 3: Quick Paper Note.
					func() {
						ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(10)).Children(func() {
							ui.Text("论文笔记 (Markdown)").Style(styleSectionHeader)
							ui.TextArea(noteBody).Label("论文快速笔记").Style(s.Width(s.Fill), s.Height(280)).OnChange(func() {
								if d := selectedDoc.Peek(); d != nil {
									app.MarkNoteDirty(d.ID, noteBody.Peek())
								}
							})
							ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.PrimaryButton("保存笔记").Disabled(noteSaving).OnClick(func() {
									d := selectedDoc.Peek()
									if d == nil {
										return
									}
									body := noteBody.Peek()
									if app.Client == nil {
										app.ClearNoteDirty(d.ID)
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
											app.ClearNoteDirty(id)
											app.Notify("笔记已保存", false)
										})
									}(d.ID, body)
								})
							})
						})
					},
				)
			})
		})
	})
}

func labeledField(label string, sig *ui.Signal[string], placeholder string) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
		ui.Text(label).Style(styleSmall)
		ui.TextInput(sig).Placeholder(placeholder).Label(label).Style(s.Width(s.Fill))
	})
}
