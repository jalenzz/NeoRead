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

func renderTrashView(app *AppStore) {
	confirmEmpty := ui.NewSignal(false)

	filteredTrash := ui.NewMemoFunc(func() []neoread.Document {
		q := strings.ToLower(strings.TrimSpace(app.SearchQuery.Get()))
		items := app.Trash.Get()
		if q == "" {
			return items
		}
		var out []neoread.Document
		for _, d := range items {
			if strings.Contains(strings.ToLower(docDisplayTitle(d)+" "+d.Author), q) {
				out = append(out, d)
			}
		}
		return out
	}, nil)

	ui.AlertDialog(confirmEmpty, "清空回收站？", "此操作将彻底删除回收站中的所有 PDF 文档、批注和笔记，且无法撤销。",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{
			Label:       "彻底清空",
			Destructive: true,
			OnClick: func() {
				emptyTrashAsync(app)
			},
		},
	)

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(styleToolbar).Children(func() {
			ui.Text(func() string {
				return fmt.Sprintf("回收站共 %d 项", len(filteredTrash.Get()))
			}).Style(styleMuted)
			ui.Spacer()
			ui.Button("全部恢复").Disabled(func() bool { return len(app.Trash.Get()) == 0 }).OnClick(func() {
				for _, d := range app.Trash.Peek() {
					restoreDocumentAsync(app, d.ID)
				}
			})
			ui.Button("清空回收站").Disabled(func() bool { return len(app.Trash.Get()) == 0 }).OnClick(func() {
				confirmEmpty.Set(true)
			})
		})

		ui.Show(func() bool { return len(filteredTrash.Get()) == 0 }, func() {
			ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
				ui.Text("回收站为空").Style(styleSubtitle)
				ui.Text("移至回收站的论文和书籍将显示在这里，可随时恢复或彻底删除。").Style(styleMuted)
			})
		}, func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
					ui.For(filteredTrash, func(d neoread.Document) string { return d.ID }, func(d neoread.Document) {
						libLabel := "书籍"
						if docLibrary(d) == ModePapers {
							libLabel = "论文"
						}
						deletedAt := d.DeletedAt
						if len(deletedAt) >= 10 {
							deletedAt = deletedAt[:10]
						}
						ui.Row().Style(s.Of(styleCard, s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12))).Children(func() {
							ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
								ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
									ui.Text(docDisplayTitle(d)).Style(styleSubtitle)
									ui.Text(libLabel).Style(stylePill)
								})
								meta := d.Author
								if deletedAt != "" {
									if meta != "" {
										meta += " · "
									}
									meta += "删除于 " + deletedAt
								}
								if meta != "" {
									ui.Text(meta).Style(styleMuted)
								}
							})
							ui.Row().Style(s.Gap(8)).Children(func() {
								ui.Button("恢复").OnClick(func() { restoreDocumentAsync(app, d.ID) })
								ui.Button("彻底删除").OnClick(func() { deleteDocumentPermanentlyAsync(app, d.ID) })
							})
						})
					})
				})
			})
		})
	})
}

func restoreDocumentAsync(app *AppStore, docID string) {
	if app.Client == nil {
		var restored *neoread.Document
		kept := make([]neoread.Document, 0)
		for _, d := range app.Trash.Peek() {
			if d.ID == docID {
				cp := d
				cp.DeletedAt = ""
				restored = &cp
			} else {
				kept = append(kept, d)
			}
		}
		app.Trash.Set(kept)
		if restored != nil {
			app.Docs.Set(append(slices.Clone(app.Docs.Peek()), *restored))
		}
		app.Notify("文档已恢复", false)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := app.Client.RestoreDocument(ctx, docID); err != nil {
			app.Notify(err.Error(), true)
			return
		}
		_ = app.RefreshLibrary(ctx)
		app.Notify("文档已恢复", false)
	}()
}

func deleteDocumentPermanentlyAsync(app *AppStore, docID string) {
	if app.Client == nil {
		app.Trash.Set(slices.DeleteFunc(slices.Clone(app.Trash.Peek()), func(d neoread.Document) bool { return d.ID == docID }))
		app.Notify("已彻底删除", false)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := app.Client.DeleteDocument(ctx, docID); err != nil {
			app.Notify(err.Error(), true)
			return
		}
		_ = app.RefreshLibrary(ctx)
		app.Notify("已彻底删除", false)
	}()
}

func emptyTrashAsync(app *AppStore) {
	if app.Client == nil {
		app.Trash.Set([]neoread.Document{})
		app.Notify("回收站已清空", false)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		for _, lib := range []string{ModePapers, ModeBooks} {
			if err := app.Client.EmptyTrash(ctx, lib); err != nil {
				app.Notify(err.Error(), true)
				return
			}
		}
		_ = app.RefreshLibrary(ctx)
		app.Notify("回收站已清空", false)
	}()
}
