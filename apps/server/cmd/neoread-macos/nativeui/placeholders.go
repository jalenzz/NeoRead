package nativeui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Stub below is replaced in Task 6 (native-settings-center).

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
