package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"net/url"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

//go:embed preload.js
var preloadJS string

var (
	flushEvent          = mygo.NewEvent[struct{}]("neoread:flush")
	openFilesEvent      = mygo.NewEvent[openedFiles]("neoread:open-files")
	libraryChangedEvent = mygo.NewEvent[struct{}]("neoread:library-changed")
)

type appState struct {
	mu       sync.Mutex
	desktop  *Desktop
	server   *localServer
	window   *mygo.Window
	paths    runtimePaths
	opening  bool
	closing  bool
	flushed  bool
	quitting bool
	pending  []string
}

var state = &appState{desktop: newDesktop()}

func main() {
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	mygo.Bind(state.desktop)
	mygo.App.OnOpenFile(func(path string) {
		state.mu.Lock()
		state.pending = append(state.pending, path)
		ready := state.server != nil
		state.mu.Unlock()
		if ready {
			go state.flushOpened()
		}
	})
	mygo.App.OnWindowAllClosed(func() {
		if runtime.GOOS != "darwin" {
			mygo.App.Quit()
		}
	})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			go state.openMainWindow()
		}
	})
	mygo.App.OnQuit(func() {
		state.mu.Lock()
		server := state.server
		state.server = nil
		state.mu.Unlock()
		if server != nil {
			_ = server.stop()
		}
	})
	mygo.App.WhenReady(func() {
		if os.Getenv("MYGO_GENERATE") != "" {
			return
		}
		go func() {
			if err := state.start(); err != nil {
				slog.Error("desktop.start_failed", "error", err.Error())
				_, _ = mygo.Dialog.Message(mygo.MessageOptions{
					Type:    mygo.MessageError,
					Message: "无法打开 NeoRead",
					Detail:  err.Error(),
				})
				mygo.App.Quit()
			}
		}()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (s *appState) start() error {
	userData, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return err
	}
	logs, err := mygo.App.Path(mygo.PathLogs)
	if err != nil {
		return err
	}
	paths, err := resolveRuntime(userData, logs)
	if err != nil {
		return err
	}
	server, err := startServer(paths)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.paths = paths
	s.server = server
	pending := append([]string{}, s.pending...)
	s.pending = nil
	s.mu.Unlock()
	go s.watchServer(server)
	if err := s.openMainWindow(); err != nil {
		_ = server.stop()
		return err
	}
	if len(pending) > 0 {
		s.mu.Lock()
		s.pending = append(s.pending, pending...)
		s.mu.Unlock()
		s.flushOpened()
	}
	return nil
}

func (s *appState) watchServer(server *localServer) {
	err := server.wait()
	s.mu.Lock()
	current := s.server == server
	quitting := s.quitting
	s.mu.Unlock()
	if !current || quitting {
		return
	}
	slog.Error("server.exited", "error", fmt.Sprint(err))
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{
		Type:    mygo.MessageError,
		Message: "NeoRead 本地服务已停止",
		Detail:  "已保存的文档和笔记仍保留在本地。请重新打开 NeoRead。",
	})
	mygo.App.Quit()
}

func (s *appState) openMainWindow() error {
	s.mu.Lock()
	if s.window != nil || s.opening || s.server == nil {
		s.mu.Unlock()
		return nil
	}
	s.opening = true
	s.flushed = false
	s.closing = false
	server := s.server
	paths := s.paths
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.opening = false
		s.mu.Unlock()
	}()

	settings := map[string]any{}
	_ = server.getJSON("/api/settings?startup=1", &settings)
	appearance := appearanceOnly(settings)
	mygo.Theme.SetSource(themeSource(appearance.Appearance))
	preload, err := preloadScript(appearance)
	if err != nil {
		return err
	}
	origin := originOf(server.url)
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:                "NeoRead",
		URL:                  server.url + "/#token=" + url.QueryEscape(server.token),
		Width:                1440,
		Height:               940,
		MinWidth:             1000,
		MinHeight:            660,
		TitleBarStyle:        mygo.TitleBarHidden,
		TrafficLightPosition: &mygo.Point{X: 20, Y: 14},
		BackgroundColor: windowBackground(appearance.Appearance, appearancePalettes{
			PDFDarkContrast:    appearance.PDFDarkContrast,
			SystemLightMode:    appearance.SystemLightMode,
			SystemDarkContrast: appearance.SystemDarkContrast,
		}, mygo.Theme.IsDark()),
		Page: mygo.PageOptions{
			PreloadScript:  preload,
			TrustedOrigins: []string{origin},
		},
	})
	win.Page().SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions {
		return nil
	})
	win.Page().OnWillNavigate(func(e *mygo.NavigateEvent) {
		target, err := url.Parse(e.URL)
		if err != nil || target.Scheme+"://"+target.Host != origin {
			e.PreventDefault()
		}
	})
	win.OnClose(func(e *mygo.CloseEvent) {
		s.handleClose(e)
	})
	win.OnClosed(func() {
		s.mu.Lock()
		if s.window == win {
			s.window = nil
			s.desktop.attach(s.server, nil, s.paths.library, s.paths.userData)
		}
		s.mu.Unlock()
	})
	s.mu.Lock()
	s.window = win
	s.desktop.attach(server, win, paths.library, paths.userData)
	s.mu.Unlock()
	return nil
}

func preloadScript(appearance startupAppearance) (string, error) {
	payload, err := json.Marshal(appearance)
	if err != nil {
		return "", err
	}
	return "window.__NEOREAD_STARTUP_APPEARANCE__=" + string(payload) + ";\n" + preloadJS, nil
}

func (s *appState) handleClose(e *mygo.CloseEvent) {
	s.mu.Lock()
	if s.flushed {
		s.mu.Unlock()
		return
	}
	if s.closing {
		e.PreventDefault()
		s.mu.Unlock()
		return
	}
	s.closing = true
	win := s.window
	s.mu.Unlock()
	e.PreventDefault()
	if win != nil && !e.Quitting {
		win.Hide()
	}
	go s.finishClose(win, e.Quitting)
}

func (s *appState) finishClose(win *mygo.Window, quitting bool) {
	wait := s.desktop.beginFlush()
	if win != nil {
		_ = flushEvent.Emit(win, struct{}{})
	}
	var result flushResult
	select {
	case result = <-wait:
	case <-time.After(10 * time.Second):
		result.error = "保存超时，请重试。"
	}
	s.desktop.endFlush()
	if result.error != "" {
		if win != nil {
			win.Show()
		}
		answer, _ := mygo.Dialog.Message(mygo.MessageOptions{
			Parent:  win,
			Type:    mygo.MessageWarning,
			Message: "阅读数据尚未保存",
			Detail:  result.error,
			Buttons: []string{"返回阅读", "仍然退出"},
		})
		if answer.Button == 0 {
			s.mu.Lock()
			s.closing = false
			s.mu.Unlock()
			return
		}
	}
	if result.noteSaveDiscarded {
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{
			Parent:  win,
			Type:    mygo.MessageWarning,
			Message: "论文笔记保存失败",
			Detail:  "本次未保存的修改已丢弃。",
			Buttons: []string{"知道了"},
		})
	}
	s.mu.Lock()
	s.flushed = true
	s.closing = false
	if quitting {
		s.quitting = true
	}
	s.mu.Unlock()
	if win != nil {
		win.Destroy()
	}
	if quitting {
		mygo.App.Quit()
	}
}

func (s *appState) flushOpened() {
	time.Sleep(100 * time.Millisecond)
	s.mu.Lock()
	paths := s.pending
	s.pending = nil
	s.mu.Unlock()
	s.desktop.importOpened(paths)
}

func init() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
}
