package nativeui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Stubs below are incrementally replaced by full implementations in Tasks 3-6.

func renderPaperLibrary(app *AppStore) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
		ui.Text("论文库").Style(styleTitle)
		ui.Text(func() string {
			n := 0
			for _, d := range app.Docs.Get() {
				if docLibrary(d) == ModePapers {
					n++
				}
			}
			return fmt.Sprintf("共 %d 篇文档", n)
		}).Style(styleMuted)
	})
}

func renderBookLibrary(app *AppStore) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
		ui.Text("书籍库").Style(styleTitle)
		ui.Text(func() string {
			n := 0
			for _, d := range app.Docs.Get() {
				if docLibrary(d) == ModeBooks {
					n++
				}
			}
			return fmt.Sprintf("共 %d 本 PDF", n)
		}).Style(styleMuted)
	})
}

func renderTrashView(app *AppStore) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
		ui.Text("回收站").Style(styleTitle)
		ui.Text(func() string { return fmt.Sprintf("共 %d 项", len(app.Trash.Get())) }).Style(styleMuted)
	})
}

func renderReaderHost(app *AppStore) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Button("返回书库").OnClick(func() { app.ReturnToLibrary() })
			ui.Text(func() string {
				if doc, ok := app.DocumentByID(app.ReaderFocus.Get()); ok {
					return docDisplayTitle(doc)
				}
				return "阅读器"
			}).Style(styleTitle)
		})
	})
}

func renderSettingsDialog(app *AppStore) {
	ui.Dialog(app.SettingsOpen, func(panel ui.Element) {
		panel.Label("设置").Style(s.Width(720), s.Height(520))
		ui.Column().Style(s.Gap(12), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Row().Style(s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				ui.Text("设置").Style(styleTitle)
				ui.Button("关闭").OnClick(func() { app.SettingsOpen.Set(false) })
			})
		})
	})
}

func renderActiveDialogs(app *AppStore) {
	ui.DialogFor(app.ActiveDialog, func(kind string, panel ui.Element) {
		panel.Label(kind)
		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.Text(kind).Style(styleTitle)
			ui.Button("关闭").OnClick(func() { app.ActiveDialog.Set("") })
		})
	})
}
