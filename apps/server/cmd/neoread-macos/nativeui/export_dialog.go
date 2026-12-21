package nativeui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"neoread.local/server/cmd/neoread-macos/pdfslot"
)

func renderExportDocumentDialog(app *AppStore, panel ui.Element) {
	c := ui.Current()
	docID := app.DialogDocID.Peek()
	doc, hasDoc := app.DocumentByID(docID)
	panel.Label("导出文档").Style(s.Width(520))

	exportKind := ui.NewSignal("annotated-pdf") // annotated-pdf | translation | notes-md
	includeOutline := ui.NewSignal(true)
	translationFmt := ui.NewSignal("markdown")
	busy := ui.NewSignal(false)
	statusMsg := ui.NewSignal("")

	ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Text("导出文档").Style(styleTitle)
		if hasDoc {
			ui.Text(docDisplayTitle(doc)).Style(styleMuted)
		}

		ui.RadioGroup(func() {
			ui.Radio(exportKind, "annotated-pdf", "带批注 PDF（通过原生 PDF 阅读器写出批注与书签目录）")
			ui.Radio(exportKind, "translation", "双语 / 译文导出（Markdown / ZIP 资源包）")
			ui.Radio(exportKind, "notes-md", "笔记与批注摘要（Markdown）")
		})

		ui.Show(func() bool { return exportKind.Get() == "annotated-pdf" }, func() {
			ui.Checkbox(includeOutline, "写入目录书签（Outline）")
		})

		ui.Show(func() bool { return exportKind.Get() == "translation" }, func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("译文格式").Style(styleSmall)
				ui.SelectNamed(translationFmt, []string{"markdown", "zip"}, func(v string) string {
					if v == "zip" {
						return "ZIP（含图片资源）"
					}
					return "Markdown"
				}).Label("译文导出格式")
			})
		})

		ui.Show(func() bool { return statusMsg.Get() != "" }, func() {
			ui.Text(statusMsg).Style(s.FontSize(12), s.TextColor(colorInkSecondary))
		})

		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("关闭").OnClick(func() { app.ActiveDialog.Set("") })
			ui.PrimaryButton("导出…").Disabled(busy).OnClick(func() {
				if !hasDoc {
					return
				}
				kind := exportKind.Peek()
				switch kind {
				case "annotated-pdf":
					ctrl := app.ActiveController(doc.ID)
					if ctrl == nil {
						statusMsg.Set("请先在阅读器中打开该 PDF 再导出带批注 PDF")
						return
					}
					busy.Set(true)
					go func() {
						outPath := ""
						if app.Host != nil {
							var err error
							outPath, err = app.Host.SaveFileDialog(docDisplayTitle(doc)+"-annotated.pdf", "pdf")
							if err != nil || outPath == "" {
								app.PostUI(func() { busy.Set(false) })
								return
							}
						} else {
							outPath = "/tmp/annotated.pdf"
						}
						var slotAnns []pdfslot.Annotation
						if app.Client != nil {
							ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
							if list, err := app.Client.ListAnnotations(ctx, doc.ID); err == nil {
								for _, a := range list {
									slotAnns = append(slotAnns, pdfslot.Annotation{
										ID: a.ID, Kind: a.Kind, Location: DecodePDFLocation(a.Location),
										Quote: a.Quote, Note: a.Note, Color: a.Color,
										Card: DecodeAnnotationCard(a.Card),
									})
								}
							}
							cancel()
						}
						toc, _ := ctrl.GetTOC()
						res, err := ctrl.ExportPDF(outPath, slotAnns, toc, includeOutline.Peek())
						app.PostUI(func() {
							busy.Set(false)
							if err != nil {
								statusMsg.Set("导出失败：" + err.Error())
								return
							}
							statusMsg.Set(fmt.Sprintf("导出完成：批注 %d 条，目录 %d 项", res.ExportedAnnotations, res.ExportedOutlines))
							app.Notify("PDF 导出完成", false)
						})
					}()

				case "translation":
					if app.Client == nil {
						statusMsg.Set("本地服务未就绪")
						return
					}
					busy.Set(true)
					format := translationFmt.Peek()
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
						defer cancel()
						var sources []string
						if format == "zip" {
							sources = []string{"translation"}
						}
						data, _, err := app.Client.ExportTranslation(ctx, doc.ID, format, "", sources)
						if err != nil {
							app.PostUI(func() {
								busy.Set(false)
								statusMsg.Set("导出失败：" + err.Error())
							})
							return
						}
						ext := "md"
						if format == "zip" {
							ext = "zip"
						}
						if app.Host != nil {
							outPath, err := app.Host.SaveFileDialog(docDisplayTitle(doc)+"-translation."+ext, ext)
							if err == nil && outPath != "" {
								if wErr := os.WriteFile(outPath, data, 0644); wErr != nil {
									app.PostUI(func() {
										busy.Set(false)
										statusMsg.Set(wErr.Error())
									})
									return
								}
							}
						}
						app.PostUI(func() {
							busy.Set(false)
							statusMsg.Set("译文导出完成")
							app.Notify("译文导出完成", false)
						})
					}()

				default: // notes-md
					busy.Set(true)
					go func() {
						var b strings.Builder
						fmt.Fprintf(&b, "# %s\n\n", docDisplayTitle(doc))
						if app.Client != nil {
							ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
							if note, err := app.Client.GetNote(ctx, doc.ID); err == nil && strings.TrimSpace(note.Body) != "" {
								b.WriteString("## 笔记\n\n")
								b.WriteString(note.Body)
								b.WriteString("\n\n")
							}
							if anns, err := app.Client.ListAnnotations(ctx, doc.ID); err == nil && len(anns) > 0 {
								b.WriteString("## 批注与高亮\n\n")
								for _, a := range anns {
									loc := DecodePDFLocation(a.Location)
									fmt.Fprintf(&b, "- **[p.%d %s]** %s", loc.Page, annotationKindLabel(a.Kind), a.Quote)
									if a.Note != "" {
										fmt.Fprintf(&b, " — %s", a.Note)
									}
									b.WriteString("\n")
								}
							}
							cancel()
						}
						md := b.String()
						if app.Host != nil {
							outPath, err := app.Host.SaveFileDialog(docDisplayTitle(doc)+"-notes.md", "md")
							if err == nil && outPath != "" {
								_ = os.WriteFile(outPath, []byte(md), 0644)
							}
						}
						app.PostUI(func() {
							busy.Set(false)
							c.WriteClipboard(md)
							statusMsg.Set("已导出并复制到剪贴板")
							app.Notify("笔记 Markdown 导出完成", false)
						})
					}()
				}
			})
		})
	})
}
