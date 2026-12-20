package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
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
	openLinkEvent       = mygo.NewEvent[neoReadLinkTarget]("neoread:open-link")
)

type appState struct {
	mu       sync.Mutex
	desktop  *Desktop
	server   *localServer
	recovery *recoveryServer
	citation *citationService
	startup  *mygo.Window
	window   *mygo.Window
	paths    runtimePaths
	pageURL  string
	token    string
	opening  bool
	closing  bool
	flushed  bool
	quitting bool
	pending  []string
}

var state = &appState{desktop: newDesktop()}

func hostedPageOrigin() string {
	if dev := os.Getenv("MYGO_DEV_URL"); dev != "" {
		return originOf(dev)
	}
	return "mygo://localhost"
}

func attachFrontend(web string) error {
	if os.Getenv("MYGO_DEV_URL") != "" {
		return nil
	}
	index := filepath.Join(web, "index.html")
	if _, err := os.Stat(index); err != nil {
		return fmt.Errorf("缺少前端页面 %s: %w", index, err)
	}
	mygo.SetFrontend(os.DirFS(web))
	return nil
}

func main() {
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	mygo.Bind(state.desktop)
	mygo.App.OnOpenURL(func(raw string) {
		target := parseNeoReadLink(raw)
		if target == nil {
			return
		}
		state.desktop.queueLink(*target)
		go state.openMainWindow()
	})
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
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		state.mu.Lock()
		win := state.window
		flushed := state.flushed
		state.quitting = true
		state.mu.Unlock()
		if win != nil && !flushed {
			e.PreventDefault()
			win.Close()
		}
	})
	mygo.App.OnQuit(func() {
		state.shutdown()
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
	s.mu.Lock()
	s.startup = openStartupWindow(func() {
		s.mu.Lock()
		quitting := s.quitting
		s.mu.Unlock()
		if !quitting {
			mygo.App.Quit()
		}
	})
	s.mu.Unlock()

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
	if err := attachFrontend(paths.web); err != nil {
		return err
	}
	proxy, err := openProxyService(userData)
	if err != nil {
		return err
	}
	paths.proxyEnv = proxy.env
	diagnostics := newDiagnosticLogs(filepath.Join(userData, "logs"))
	diagnostics.record("desktop.start", "")
	s.mu.Lock()
	s.paths = paths
	s.mu.Unlock()
	s.desktop.mu.Lock()
	s.desktop.proxy = proxy
	s.desktop.diagnostics = diagnostics
	s.desktop.mu.Unlock()

	if paths.libraryWarn != "" {
		recovery, err := startLibraryRecoveryServer(paths.web)
		if err != nil {
			return err
		}
		s.mu.Lock()
		s.recovery = recovery
		s.pageURL = recovery.url
		s.token = ""
		s.mu.Unlock()
		s.desktop.configure(paths, nil)
		return s.openMainWindow()
	}

	server, err := startServer(paths)
	if err != nil {
		return err
	}
	network := map[string]any{}
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy"} {
		if value := proxy.env[key]; value != "" {
			network[key] = value
		} else {
			network[key] = nil
		}
	}
	if err := server.postJSON("/api/desktop-runtime/network", network); err != nil {
		diagnostics.record("startup.network_delivery_failed", err.Error())
		_ = server.stop()
		return err
	}
	preload, err := preloadScript(startupAppearance{}, server.token, server.url)
	if err != nil {
		_ = server.stop()
		return err
	}
	citation := startCitationService(server.url, server.token, preload)
	s.mu.Lock()
	s.server = server
	s.citation = citation
	s.pageURL = server.url
	s.token = server.token
	pending := append([]string{}, s.pending...)
	s.pending = nil
	s.mu.Unlock()
	s.desktop.configure(paths, citation)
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

func (s *appState) shutdown() {
	s.mu.Lock()
	citation := s.citation
	server := s.server
	recovery := s.recovery
	s.citation = nil
	s.server = nil
	s.recovery = nil
	s.mu.Unlock()
	if citation != nil {
		citation.stop()
	}
	if server != nil {
		_ = server.stop()
	}
	if recovery != nil {
		recovery.stop()
	}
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
	if s.window != nil || s.opening || s.pageURL == "" {
		s.mu.Unlock()
		return nil
	}
	s.opening = true
	s.flushed = false
	s.closing = false
	pageURL := s.pageURL
	token := s.token
	recovery := s.recovery != nil
	server := s.server
	paths := s.paths
	startup := s.startup
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.opening = false
		s.mu.Unlock()
	}()

	settings := map[string]any{}
	if server != nil {
		_ = server.getJSON("/api/settings?startup=1", &settings)
	}
	appearance := appearanceOnly(settings)
	mygo.Theme.SetSource(themeSource(appearance.Appearance))
	preload, err := preloadScript(appearance, token, pageURL)
	if err != nil {
		return err
	}
	origin := originOf(pageURL)
	target := pageURL + "/"
	if recovery {
		target += "?libraryRecovery=1"
	} else {
		origin = hostedPageOrigin()
		target = "/"
	}
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:                "NeoRead",
		URL:                  target,
		Width:                1440,
		Height:               940,
		MinWidth:             1000,
		MinHeight:            660,
		Hidden:               true,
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
		parsed, err := url.Parse(e.URL)
		if err != nil || parsed.Scheme+"://"+parsed.Host != origin {
			e.PreventDefault()
		}
	})
	win.OnReadyToShow(func() {
		if startup != nil {
			startup.Destroy()
		}
		s.mu.Lock()
		s.startup = nil
		s.mu.Unlock()
		win.Show()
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

func preloadScript(appearance startupAppearance, token, apiBase string) (string, error) {
	payload, err := json.Marshal(appearance)
	if err != nil {
		return "", err
	}
	host, err := json.Marshal(map[string]string{"token": token, "apiBase": apiBase})
	if err != nil {
		return "", err
	}
	return "window.__NEOREAD_STARTUP_APPEARANCE__=" + string(payload) + ";\nwindow.neoreadHost = " + string(host) + ";\n" + preloadJS, nil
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
	recovery := s.recovery != nil
	s.mu.Unlock()
	e.PreventDefault()
	if recovery {
		s.mu.Lock()
		s.flushed = true
		s.closing = false
		quitting := e.Quitting
		s.mu.Unlock()
		if win != nil {
			win.Destroy()
		}
		if quitting || runtime.GOOS != "darwin" {
			mygo.App.Quit()
		}
		return
	}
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
			s.quitting = false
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
