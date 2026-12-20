package nativeui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Stubs below are incrementally replaced by full implementations in Tasks 5-6.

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

func renderExportDocumentDialog(app *AppStore, panel ui.Element) {
	panel.Label("导出文档")
	ui.Column().Style(s.Gap(10)).Children(func() {
		ui.Text("导出文档").Style(styleTitle)
		ui.Button("关闭").OnClick(func() { app.ActiveDialog.Set("") })
	})
}
