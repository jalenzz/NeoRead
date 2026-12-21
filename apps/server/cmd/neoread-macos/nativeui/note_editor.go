package nativeui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"neoread.local/server/internal/neoread"
)

func renderNoteEditorPane(
	app *AppStore,
	doc neoread.Document,
	noteBody *ui.Signal[string],
	noteDirty *ui.Signal[bool],
	noteSaving *ui.Signal[bool],
	currentPage *ui.Signal[int],
	onSave func(),
) {
	viewMode := ui.NewSignal(1) // 0=编辑, 1=分栏, 2=预览
	var mdOpts markdown.Options

	appendSnippet := func(snippet string) {
		next := noteBody.Peek() + snippet
		noteBody.Set(next)
		noteDirty.Set(true)
		app.MarkNoteDirty(doc.ID, next)
	}

	ui.Column().Style(styleInspectorSurface).Children(func() {
		// Note editor header (two-tier layout so title and dirty badge never wrap in narrow panes).
		ui.Row().Style(s.Width(s.Fill), s.Padding(8, 10, 8, 10), s.Gap(6), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorBorderSubtle)).Children(func() {
			ui.Text("文档笔记").Style(s.Of(styleSubtitle, s.NoWrap(true), s.Shrink(0)))
			ui.Show(noteDirty, func() {
				ui.Text("未保存").Style(s.Of(styleBrandPill, s.NoWrap(true), s.Shrink(0)))
			})
			ui.Spacer()
			ui.PrimaryButton("保存").Style(s.Shrink(0)).Disabled(noteSaving).OnClick(onSave)
		})

		// Mode switcher + pure-native Markdown formatting toolbar.
		ui.Row().Style(s.Width(s.Fill), s.Padding(6, 10, 6, 10), s.Gap(6), s.Wrap(true), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorBorderSubtle)).Children(func() {
			ui.Segmented(viewMode, "编辑", "分栏", "预览").Label("笔记视图模式").Style(s.Shrink(0))
			ui.Row().Style(s.Gap(4), s.Wrap(true)).Children(func() {
				ui.Button("H2").OnClick(func() { appendSnippet("\n## 小节标题\n") })
				ui.Button("粗体").OnClick(func() { appendSnippet("**重点**") })
				ui.Button("列表").OnClick(func() { appendSnippet("\n- 要点\n") })
				ui.Button("引用").OnClick(func() { appendSnippet("\n> 引用内容\n") })
				ui.Button("页码锚点").OnClick(func() {
					appendSnippet(fmt.Sprintf(" [p.%d] ", currentPage.Peek()))
				})
			})
		})

		// Editor / Split / Markdown Preview body.
		ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Padding(10)).Children(func() {
			ui.Show(func() bool { return viewMode.Get() == 0 }, func() {
				renderNoteTextArea(app, doc.ID, noteBody, noteDirty)
			}, func() {
				ui.Show(func() bool { return viewMode.Get() == 2 }, func() {
					renderNotePreview(noteBody, &mdOpts)
				}, func() {
					// Split view: editor top, live Markdown preview bottom.
					splitPct := ui.NewSignal[float32](52)
					ui.SplitVerticalPercent(splitPct, func() {
						renderNoteTextArea(app, doc.ID, noteBody, noteDirty)
					}, func() {
						renderNotePreview(noteBody, &mdOpts)
					}).Style(s.Width(s.Fill), s.Height(s.Fill))
				})
			})
		})
	})
}

func renderNoteTextArea(app *AppStore, docID string, noteBody *ui.Signal[string], noteDirty *ui.Signal[bool]) {
	ui.TextArea(noteBody).
		Label("文档 Markdown 笔记编辑器").
		Placeholder("在此记录阅读笔记，支持 Markdown、公式与页码引用…").
		Style(s.Width(s.Fill), s.Height(s.Fill)).
		OnChange(func() {
			noteDirty.Set(true)
			app.MarkNoteDirty(docID, noteBody.Peek())
		})
}

func renderNotePreview(noteBody *ui.Signal[string], opts *markdown.Options) {
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(8), s.Radius(8), s.Background(colorBg), s.BorderWidth(1), s.BorderColor(colorBorderSubtle)).Children(func() {
		markdown.View(func() string {
			v := noteBody.Get()
			if v == "" {
				return "_暂无笔记内容_"
			}
			return v
		}, opts)
	})
}
