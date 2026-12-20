package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"neoread.local/server/cmd/neoread-macos/nativeclient"
	"neoread.local/server/cmd/neoread-macos/nativeui"
	"neoread.local/server/cmd/neoread-macos/pdfslot"
	"neoread.local/server/internal/runtimeenv"
)

var (
	flushEvent          = mygo.NewEvent[struct{}]("neoread:flush")
	openFilesEvent      = mygo.NewEvent[openedFiles]("neoread:open-files")
	libraryChangedEvent = mygo.NewEvent[struct{}]("neoread:library-changed")
	openLinkEvent       = mygo.NewEvent[neoReadLinkTarget]("neoread:open-link")
)

type pendingLibraryMove struct {
	source      string
	destination string
	existing    bool
	userData    string
	resolve     func(bool)
}

type lifecycleHooks struct {
	quit                func()
	relaunch            func()
	stopBackend         func() error
	validateLibrary     func(destination string) error
	migrateLibrary      func(source, destination string) error
	saveLibrary         func(userData, destination string) error
	flush               func(win *mygo.Window) flushResult
	confirmFlushFailure func(win *mygo.Window, detail string) bool // true = continue exit
	notifyNoteDiscarded func(win *mygo.Window)
	notifyMoveFailure   func(win *mygo.Window, existing bool, err error)
	hideWindow          func(win *mygo.Window)
	showWindow          func(win *mygo.Window)
	closeWindow         func(win *mygo.Window)
	destroyWindow       func(win *mygo.Window)
	isDarwin            bool
}

type appState struct {
	mu               sync.Mutex
	desktop          *Desktop
	server           *localServer
	recovery         bool
	citation         *citationService
	diagnostics      *diagnosticLogs
	startup          *startupWindow
	window           *mygo.Window
	appStore         *nativeui.AppStore
	paths            runtimePaths
	pageReady        bool
	opening          bool
	closing          bool
	flushed          bool
	quitRequested    bool
	restartRequested bool
	quitting         bool
	pendingMove      *pendingLibraryMove
	pendingMigration *readerMigrationState
	migrationCancel  context.CancelFunc
	pending          []string
	hooks            *lifecycleHooks
}

var state = newAppState()

func newAppState() *appState {
	s := &appState{desktop: newDesktop()}
	s.desktop.onNeedWindow = func() {
		_ = s.openMainWindow()
	}
	return s
}

func (s *appState) activeHooks() lifecycleHooks {
	if s.hooks != nil {
		return *s.hooks
	}
	return lifecycleHooks{
		quit:            func() { mygo.App.Quit() },
		relaunch:        func() { mygo.App.Relaunch() },
		stopBackend:     s.stopBackendForLibraryChange,
		validateLibrary: validateLibraryDirectory,
		migrateLibrary:  migrateLibrary,
		saveLibrary:     saveLibraryDirectory,
		flush: func(win *mygo.Window) flushResult {
			s.mu.Lock()
			store := s.appStore
			s.mu.Unlock()
			if store != nil {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				res := store.FlushPending(ctx)
				errText := ""
				if res.Err != nil {
					errText = res.Err.Error()
				}
				return flushResult{error: errText, noteSaveDiscarded: res.NoteSaveDiscarded}
			}
			wait := s.desktop.beginFlush()
			defer s.desktop.endFlush()
			if win != nil {
				_ = flushEvent.Emit(win, struct{}{})
			}
			select {
			case result := <-wait:
				return result
			case <-time.After(10 * time.Second):
				return flushResult{error: "保存超时，请重试。"}
			}
		},
		confirmFlushFailure: func(win *mygo.Window, detail string) bool {
			answer, _ := mygo.Dialog.Message(mygo.MessageOptions{
				Parent:  win,
				Type:    mygo.MessageWarning,
				Message: "阅读数据尚未保存",
				Detail:  detail,
				Buttons: []string{"返回阅读", "仍然退出"},
			})
			return answer.Button != 0
		},
		notifyNoteDiscarded: func(win *mygo.Window) {
			_, _ = mygo.Dialog.Message(mygo.MessageOptions{
				Parent:  win,
				Type:    mygo.MessageWarning,
				Message: "论文笔记保存失败",
				Detail:  "本次未保存的修改已丢弃。",
				Buttons: []string{"知道了"},
			})
		},
		notifyMoveFailure: func(win *mygo.Window, existing bool, err error) {
			message := "书库迁移失败"
			if existing {
				message = "打开书库失败"
			}
			_, _ = mygo.Dialog.Message(mygo.MessageOptions{
				Parent:  win,
				Type:    mygo.MessageError,
				Message: message,
				Detail:  err.Error() + "\n原书库已保留，将重新打开原来的位置。",
				Buttons: []string{"重新打开 NeoRead"},
			})
		},
		hideWindow: func(win *mygo.Window) {
			if win != nil {
				win.Hide()
			}
		},
		showWindow: func(win *mygo.Window) {
			if win != nil {
				win.Show()
			}
		},
		closeWindow: func(win *mygo.Window) {
			if win != nil {
				win.Close()
			}
		},
		destroyWindow: func(win *mygo.Window) {
			if win != nil {
				win.Destroy()
			}
		},
		isDarwin: runtime.GOOS == "darwin",
	}
}

// mainTitleBarHeight centers the traffic lights in the sidebar header; the
// renderer reads their room from MyGo's --mygo-titlebar-* variables.
const mainTitleBarHeight = 42

func allowPagePermission(req mygo.PermissionRequest, allowedOrigin string) bool {
	if allowedOrigin == "" || req.Origin != allowedOrigin || len(req.Permissions) == 0 {
		return false
	}
	for _, perm := range req.Permissions {
		if perm != mygo.Permission("local-fonts") {
			return false
		}
	}
	return true
}

func main() {
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	if err := mygo.Protocol.Handle(pageScheme, pages); err != nil {
		log.Fatal(err)
	}
	// Go requests of the library service follow the proxy chosen in settings.
	http.DefaultTransport.(*http.Transport).Proxy = runtimeenv.Proxy
	mygo.Bind(state.desktop)
	mygo.Intercept(recordDesktopCall)
	mygo.App.OnOpenURL(func(raw string) {
		target := parseNeoReadLink(raw)
		if target == nil {
			return
		}
		state.mu.Lock()
		store := state.appStore
		win := state.window
		state.mu.Unlock()
		if store != nil && win != nil {
			store.HandleDeepLink(target.ID, target.Page)
			win.Show()
			win.Focus()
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
		if state.handleBeforeQuit() {
			e.PreventDefault()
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
				state.mu.Lock()
				quitting := state.quitting || state.quitRequested
				diagnostics := state.diagnostics
				state.mu.Unlock()
				if quitting {
					return
				}
				slog.Error("desktop.start_failed", "error", err.Error())
				diagnostics.recordEntry("desktop", "error", "desktop.start_failed", err.Error(), nil)
				_, _ = mygo.Dialog.Message(mygo.MessageOptions{
					Type:    mygo.MessageError,
					Message: "无法打开 NeoRead",
					Detail:  err.Error(),
				})
				state.mu.Lock()
				state.quitting = true
				state.flushed = true
				state.mu.Unlock()
				mygo.App.Quit()
			}
		}()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (s *appState) canStartLibraryAction() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.closing && !s.restartRequested && !s.quitting
}

func (s *appState) handleBeforeQuit() (prevent bool) {
	hooks := s.activeHooks()
	s.mu.Lock()
	cancelMigration := s.migrationCancel
	if s.quitting || s.flushed || s.window == nil {
		s.quitting = true
		s.mu.Unlock()
		if cancelMigration != nil {
			cancelMigration()
		}
		return false
	}
	s.quitRequested = true
	win := s.window
	alreadyClosing := s.closing
	s.mu.Unlock()
	if cancelMigration != nil {
		cancelMigration()
	}
	if !alreadyClosing && win != nil {
		hooks.closeWindow(win)
	}
	return true
}

func (s *appState) requestRestart(move *pendingLibraryMove) bool {
	hooks := s.activeHooks()
	s.mu.Lock()
	if s.closing || s.restartRequested || s.quitting {
		s.mu.Unlock()
		return false
	}
	s.restartRequested = true
	s.pendingMove = move
	win := s.window
	flushed := s.flushed
	s.mu.Unlock()

	if win != nil && !flushed {
		hooks.closeWindow(win)
		return true
	}

	if move != nil {
		s.mu.Lock()
		s.pendingMove = nil
		s.quitting = true
		s.mu.Unlock()
		s.executePendingLibraryMove(move, nil, hooks)
	} else {
		s.mu.Lock()
		s.quitting = true
		s.flushed = true
		s.mu.Unlock()
	}
	hooks.relaunch()
	return true
}

func (s *appState) start() error {
	// Never hold s.mu across openStartupWindow: mygo.NewWindow runs synchronously
	// on the main thread, where OnOpenFile/OnBeforeQuit may try to lock s.mu.
	startup := openStartupWindow(func() {
		s.mu.Lock()
		quitting := s.quitting || s.quitRequested
		s.mu.Unlock()
		if !quitting {
			mygo.App.Quit()
		}
	})
	s.mu.Lock()
	if s.quitting || s.quitRequested {
		s.mu.Unlock()
		startup.Destroy()
		return nil
	}
	s.startup = startup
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
	renderer, err := rendererFiles(paths.web, paths.packaged)
	if err != nil {
		return err
	}
	pages.setAssets(rendererHandler(renderer))
	diagnostics := newDiagnosticLogs(paths.logs)
	diagnostics.record("desktop.start", "")
	recorder := openServerLogs(paths, diagnostics)
	s.mu.Lock()
	s.diagnostics = diagnostics
	s.paths = paths
	s.mu.Unlock()
	s.desktop.mu.Lock()
	s.desktop.diagnostics = diagnostics
	s.desktop.mu.Unlock()

	var completedMigration *readerMigrationState
	if paths.packaged {
		detection, err := detectReaderMigration(paths.appData, paths.userData)
		if err != nil {
			return err
		}
		diagnostics.recordEntry("desktop", "info", "migration.detected", "", map[string]any{"status": detection})
		s.mu.Lock()
		quitting := s.quitting || s.quitRequested
		s.mu.Unlock()
		if quitting {
			return nil
		}
		shouldMigrate := detection == "none"
		if detection == "required" || detection == "resume" {
			confirmed := confirmReaderMigrationDialog(startup.Window, detection == "resume")
			if confirmed {
				diagnostics.record("migration.confirmed", "")
			} else {
				diagnostics.record("migration.declined", "")
			}
			s.mu.Lock()
			quitting = s.quitting || s.quitRequested
			s.mu.Unlock()
			if quitting {
				return nil
			}
			if !confirmed {
				if err := declineReaderMigration(paths.userData); err != nil {
					diagnostics.record("migration.decline_save_failed", err.Error())
				}
			}
			shouldMigrate = confirmed
		}
		if shouldMigrate {
			ctx, cancel := context.WithCancel(context.Background())
			s.mu.Lock()
			s.migrationCancel = cancel
			quitting = s.quitting || s.quitRequested
			s.mu.Unlock()
			if quitting {
				cancel()
				return nil
			}
			startup.setCaption("正在迁移旧版 Reader 数据…")
			result, err := migrateReaderData(ctx, paths.appData, paths.userData, diagnostics)
			cancel()
			s.mu.Lock()
			s.migrationCancel = nil
			quitting = s.quitting || s.quitRequested
			s.mu.Unlock()
			if quitting {
				return nil
			}
			if err != nil {
				return err
			}
			completedMigration = &result
		}
	}

	if err := resolveLibraryIntoPaths(&paths); err != nil {
		return err
	}
	if paths.libraryWarn != "" {
		diagnostics.recordEntry("desktop", "warn", "library.unavailable", paths.libraryWarn, nil)
	}

	proxy, err := openProxyService(paths.userData)
	if err != nil {
		return err
	}
	paths.proxyEnv = proxy.env
	s.mu.Lock()
	s.paths = paths
	s.pendingMigration = completedMigration
	s.mu.Unlock()
	s.desktop.mu.Lock()
	s.desktop.proxy = proxy
	s.desktop.mu.Unlock()

	applyProxy(proxy.active)
	if paths.libraryWarn != "" {
		s.mu.Lock()
		s.recovery = true
		s.pageReady = true
		s.mu.Unlock()
		s.desktop.configure(paths, nil)
		return s.openMainWindow()
	}

	runtimeenv.Default = runtimeenv.New(true)
	startup.setCaption("正在打开书库…")
	server, err := startServer(paths, diagnostics, recorder)
	if err != nil {
		return err
	}
	if err := runtimeenv.Default.Apply("network", networkValues(proxy.env)); err != nil {
		diagnostics.record("startup.network_delivery_failed", err.Error())
	}
	pages.attach(server)
	citation := startCitationService(server)
	s.mu.Lock()
	if s.quitting || s.quitRequested {
		s.mu.Unlock()
		citation.stop()
		pages.attach(nil)
		_ = server.stop()
		return nil
	}
	s.server = server
	s.citation = citation
	s.pageReady = true
	pending := append([]string{}, s.pending...)
	s.pending = nil
	s.mu.Unlock()
	s.desktop.configure(paths, citation)
	go s.watchServer(server)
	go followSystemProxy(proxy.active, server, systemProxyInterval)
	if err := s.openMainWindow(); err != nil {
		pages.attach(nil)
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

func (s *appState) stopBackendForLibraryChange() error {
	s.mu.Lock()
	citation := s.citation
	server := s.server
	s.citation = nil
	s.server = nil
	s.mu.Unlock()
	s.desktop.mu.Lock()
	proxy := s.desktop.proxy
	s.desktop.mu.Unlock()
	if proxy != nil {
		proxy.stop()
	}
	if citation != nil {
		citation.stop()
	}
	if server != nil {
		pages.attach(nil)
		return server.stop()
	}
	return nil
}

func (s *appState) shutdown() {
	s.mu.Lock()
	cancelMigration := s.migrationCancel
	citation := s.citation
	server := s.server
	s.migrationCancel = nil
	s.citation = nil
	s.server = nil
	s.quitting = true
	s.mu.Unlock()
	s.desktop.mu.Lock()
	proxy := s.desktop.proxy
	s.desktop.mu.Unlock()
	if cancelMigration != nil {
		cancelMigration()
	}
	if proxy != nil {
		proxy.stop()
	}
	if citation != nil {
		citation.stop()
	}
	if server != nil {
		pages.attach(nil)
		_ = server.stop()
	}
}

func (s *appState) watchServer(server *localServer) {
	err := server.wait()
	s.mu.Lock()
	current := s.server == server
	quitting := s.quitting
	diagnostics := s.diagnostics
	s.mu.Unlock()
	level := "error"
	if quitting || !current {
		level = "info"
	}
	detail := ""
	if err != nil {
		detail = err.Error()
	}
	diagnostics.recordEntry("desktop", level, "server.exited", detail, nil)
	if !current || quitting {
		return
	}
	slog.Error("server.exited", "error", fmt.Sprint(err))
	s.mu.Lock()
	s.quitRequested = true
	s.flushed = true
	s.quitting = true
	citation := s.citation
	s.citation = nil
	s.mu.Unlock()
	if citation != nil {
		citation.stop()
	}
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{
		Type:    mygo.MessageError,
		Message: "NeoRead 本地服务已停止",
		Detail:  "已保存的文档和笔记仍保留在本地。请重新打开 NeoRead。",
	})
	mygo.App.Quit()
}

func (s *appState) openMainWindow() error {
	s.mu.Lock()
	if s.window != nil || s.opening || !s.pageReady || s.quitting || s.quitRequested || s.restartRequested {
		s.mu.Unlock()
		return nil
	}
	s.opening = true
	s.flushed = false
	s.closing = false
	recovery := s.recovery
	server := s.server
	paths := s.paths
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

	var client *nativeclient.Client
	if server != nil && !recovery {
		client = nativeclient.New(server.url, server.token, server.client)
	}
	store := nativeui.NewAppStore(client, newNativeHost(s), pdfslot.PlaceholderProvider{DefaultPages: 12}, recovery)
	if appearance.Appearance != "" {
		store.Appearance.Set(appearance.Appearance)
	}
	if lang, ok := settings["language"].(string); ok && (lang == "zh" || lang == "en") {
		store.Lang.Set(lang)
	}
	if mode, ok := settings["libraryMode"].(string); ok && (mode == nativeui.ModePapers || mode == nativeui.ModeBooks) {
		store.LibraryMode.Set(mode)
	}

	win := mygo.NewWindow(mygo.WindowOptions{
		Title:          "NeoRead",
		Width:          1440,
		Height:         940,
		MinWidth:       1000,
		MinHeight:      660,
		Hidden:         true,
		TitleBarStyle:  mygo.TitleBarHidden,
		TitleBarHeight: mainTitleBarHeight,
		BackgroundColor: windowBackground(appearance.Appearance, appearancePalettes{
			PDFDarkContrast:    appearance.PDFDarkContrast,
			SystemLightMode:    appearance.SystemLightMode,
			SystemDarkContrast: appearance.SystemDarkContrast,
		}, mygo.Theme.IsDark()),
		Content: ui.View(nativeui.MainView(store)),
	})
	win.OnClose(func(e *mygo.CloseEvent) {
		s.handleClose(e)
	})
	win.OnClosed(func() {
		s.mu.Lock()
		if s.window == win {
			s.window = nil
			s.appStore = nil
			s.desktop.attach(s.server, nil, s.paths.library, s.paths.userData)
		}
		s.mu.Unlock()
	})
	s.mu.Lock()
	if s.quitting || s.quitRequested || s.restartRequested {
		s.mu.Unlock()
		win.Destroy()
		return nil
	}
	s.window = win
	s.appStore = store
	startup := s.startup
	s.startup = nil
	migration := s.pendingMigration
	s.pendingMigration = nil
	pathsSnapshot := s.paths
	s.desktop.attach(server, win, paths.library, paths.userData)
	s.mu.Unlock()

	if startup != nil {
		startup.Destroy()
	}
	win.Show()
	if migration != nil {
		go promptLegacyCleanup(win, pathsSnapshot.appData, pathsSnapshot.userData, *migration)
	}
	// Replay any deep links queued before the native window opened.
	if links := s.desktop.TakeLinks(); len(links) > 0 {
		for _, link := range links {
			store.HandleDeepLink(link.ID, link.Page)
		}
	}
	return nil
}

func preloadScript(appearance startupAppearance) (string, error) {
	payload, err := json.Marshal(appearance)
	if err != nil {
		return "", err
	}
	// The renderer's desktop bridge is the generated client in apps/web; the
	// page only needs the appearance to paint its first frame.
	return "window.__NEOREAD_STARTUP_APPEARANCE__=" + string(payload) + ";", nil
}

func (s *appState) handleClose(e *mygo.CloseEvent) {
	hooks := s.activeHooks()
	s.mu.Lock()
	if s.flushed {
		s.mu.Unlock()
		return
	}
	if s.closing {
		if e.Quitting {
			s.quitRequested = true
		}
		s.mu.Unlock()
		e.PreventDefault()
		return
	}
	s.closing = true
	if e.Quitting {
		s.quitRequested = true
	}
	win := s.window
	recovery := s.recovery
	hasPendingMove := s.pendingMove != nil
	shouldExit := s.quitRequested || s.restartRequested
	s.mu.Unlock()
	e.PreventDefault()
	if recovery {
		s.mu.Lock()
		s.flushed = true
		s.closing = false
		restart := s.restartRequested
		quit := s.quitRequested || !hooks.isDarwin
		if restart || quit {
			s.quitting = true
		}
		s.mu.Unlock()
		hooks.destroyWindow(win)
		if restart {
			hooks.relaunch()
		} else if quit {
			hooks.quit()
		}
		return
	}
	if !hasPendingMove && !shouldExit {
		hooks.hideWindow(win)
	}
	go s.finishClose(win)
}

func (s *appState) executePendingLibraryMove(move *pendingLibraryMove, win *mygo.Window, hooks lifecycleHooks) {
	var err error
	if move.existing {
		if stopErr := hooks.stopBackend(); stopErr != nil {
			err = stopErr
		} else if valErr := hooks.validateLibrary(move.destination); valErr != nil {
			err = valErr
		} else {
			err = hooks.saveLibrary(move.userData, move.destination)
		}
	} else {
		if stopErr := hooks.stopBackend(); stopErr != nil {
			err = stopErr
		} else if migErr := hooks.migrateLibrary(move.source, move.destination); migErr != nil {
			err = migErr
		} else {
			err = hooks.saveLibrary(move.userData, move.destination)
		}
	}
	if err != nil {
		hooks.showWindow(win)
		hooks.notifyMoveFailure(win, move.existing, err)
		if move.resolve != nil {
			move.resolve(false)
		}
		return
	}
	if move.resolve != nil {
		move.resolve(true)
	}
}

func (s *appState) finishClose(win *mygo.Window) {
	hooks := s.activeHooks()
	result := hooks.flush(win)
	if result.error != "" {
		s.mu.Lock()
		move := s.pendingMove
		s.pendingMove = nil
		diagnostics := s.diagnostics
		s.mu.Unlock()
		if move != nil && move.resolve != nil {
			move.resolve(false)
		}
		diagnostics.recordEntry("desktop", "error", "reading.flush_failed", result.error, nil)
		hooks.showWindow(win)
		if !hooks.confirmFlushFailure(win, result.error) {
			s.mu.Lock()
			s.closing = false
			s.quitRequested = false
			s.restartRequested = false
			s.mu.Unlock()
			return
		}
	}
	if result.noteSaveDiscarded {
		hooks.showWindow(win)
		hooks.notifyNoteDiscarded(win)
	}
	s.mu.Lock()
	move := s.pendingMove
	s.pendingMove = nil
	if move != nil {
		s.quitting = true
	}
	s.mu.Unlock()
	if move != nil {
		s.executePendingLibraryMove(move, win, hooks)
	}
	s.mu.Lock()
	s.flushed = true
	s.closing = false
	restart := s.restartRequested
	quit := s.quitRequested || !hooks.isDarwin
	if restart || quit {
		s.quitting = true
	}
	s.mu.Unlock()
	hooks.destroyWindow(win)
	if restart {
		hooks.relaunch()
	} else if quit {
		hooks.quit()
	}
}

func (s *appState) flushOpened() {
	time.Sleep(100 * time.Millisecond)
	s.mu.Lock()
	paths := s.pending
	s.pending = nil
	store := s.appStore
	s.mu.Unlock()
	if store != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		store.OpenFilesFromOS(ctx, paths)
		return
	}
	s.desktop.importOpened(paths)
}

func init() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
}
