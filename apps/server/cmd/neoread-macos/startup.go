package main

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	startupBackground = s.LightDark(s.Hex("#ffffff"), s.Hex("#211e21"))
	startupInk        = s.LightDark(s.Hex("#1f1e1d"), s.Hex("#f7f6f2"))
	startupMuted      = s.LightDark(s.Hex("#8a8580"), s.Hex("#8f8a86"))

	startupPage = s.Of(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(startupBackground),
	)
	startupBody    = s.Of(s.Align(s.Center), s.Gap(18), s.Margin(0, 0, 40, 0))
	startupWord    = s.Of(s.Font("Bradley Hand"), s.FontSize(46), s.FontWeight(s.Bold), s.TextColor(startupInk))
	startupCaption = s.Of(s.FontSize(12), s.TextColor(startupMuted))
	startupSpinner = s.Of(s.Width(16), s.Height(16), s.TextColor(startupMuted))
)

// startupScreen is the native view shown while the library opens. The view
// runs once; caption is the only state, set through the window from the
// startup goroutine.
type startupScreen struct {
	caption *ui.Signal[string]
}

func (v *startupScreen) view() {
	v.caption = ui.NewSignal("正在启动…")
	ui.Column().DragWindow().Style(startupPage).Children(func() {
		ui.Column().Style(startupBody).Children(func() {
			ui.Text("NeoRead").Style(startupWord)
			ui.Spinner().Label("正在启动").Style(startupSpinner)
			ui.Text(v.caption).Style(startupCaption)
		})
	})
}

type startupWindow struct {
	*mygo.Window
	screen *startupScreen
}

// setCaption changes the line under the spinner from any goroutine.
func (w *startupWindow) setCaption(text string) {
	if w == nil || w.Window == nil {
		return
	}
	w.Update(func() {
		if w.screen.caption != nil {
			w.screen.caption.Set(text)
		}
	})
}

func openStartupWindow(onClose func()) *startupWindow {
	screen := &startupScreen{}
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:           "NeoRead",
		Width:           1440,
		Height:          940,
		MinWidth:        1000,
		MinHeight:       660,
		TitleBarStyle:   mygo.TitleBarHidden,
		TitleBarHeight:  mainTitleBarHeight,
		BackgroundColor: "light-dark(#ffffff, #211e21)",
		Content:         ui.View(screen.view),
	})
	win.OnClose(func(e *mygo.CloseEvent) {
		onClose()
	})
	return &startupWindow{Window: win, screen: screen}
}
