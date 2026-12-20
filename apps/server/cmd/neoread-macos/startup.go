package main

import "github.com/egoist/mygo"

const startupHTML = `<!doctype html><html lang="zh-CN"><head>
<meta charset="utf-8"><meta name="color-scheme" content="light dark"><title>NeoRead</title>
<style>
:root { color-scheme: light dark; --bg: #ffffff; --ink: #1f1e1d; --muted: #8a8580; --line: rgba(31, 30, 29, .08); background: var(--bg); color: var(--ink) }
@media (prefers-color-scheme: dark) { :root { --bg: #211e21; --ink: #f7f6f2; --muted: #8f8a86; --line: rgba(247, 246, 242, .1) } }
body { margin: 0; height: 100vh; display: grid; place-content: center; justify-items: center; font: 12px/1.4 system-ui, sans-serif; -webkit-app-region: drag; user-select: none }
main { display: grid; justify-items: center; margin-top: -4vh }
.word { font: 600 46px/1 "Bradley Hand", cursive }
.track { width: 64px; height: 2px; margin-top: 22px; border-radius: 1px; overflow: hidden; background: var(--line) }
.bead { width: 16px; height: 2px; border-radius: 1px; background: #c2643f; animation: slide 1.8s infinite cubic-bezier(.45,0,.55,1) }
.caption { margin: 12px 0 0; color: var(--muted) }
@keyframes slide { from { transform: translateX(-100%) } to { transform: translateX(400%) } }
@media (prefers-reduced-motion: reduce) { .bead { animation: none; transform: none } }
</style></head><body><main>
<div class="word">NeoRead</div>
<div class="track" aria-hidden="true"><div class="bead"></div></div>
<p class="caption">正在启动…</p>
</main></body></html>`

func openStartupWindow(onClose func()) *mygo.Window {
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:                "NeoRead",
		Width:                1440,
		Height:               940,
		MinWidth:             1000,
		MinHeight:            660,
		TitleBarStyle:        mygo.TitleBarHidden,
		TrafficLightPosition: &mygo.Point{X: 20, Y: 14},
		BackgroundColor:      "light-dark(#ffffff, #211e21)",
	})
	win.Page().LoadHTML(startupHTML, "")
	win.Page().SetPermissionHandler(func(mygo.PermissionRequest) bool { return false })
	win.Page().SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
	win.Page().OnWillNavigate(func(e *mygo.NavigateEvent) { e.PreventDefault() })
	win.OnClose(func(e *mygo.CloseEvent) {
		onClose()
	})
	return win
}
