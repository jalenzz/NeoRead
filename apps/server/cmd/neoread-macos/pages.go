package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/egoist/mygo"
)

// pageScheme serves the app's pages, its API and publication resources from
// one origin, mygo://localhost. It must not be "neoread", the deep-link
// scheme.
const pageScheme = "mygo"

const pageOrigin = pageScheme + "://localhost"

// The packaging script copies apps/web/dist here before `mygo build`; the
// repository keeps only a placeholder, and development builds read the
// renderer from the checkout instead.
//
//go:embed all:web
var embeddedWeb embed.FS

// rendererFiles returns the built renderer: the copy embedded in a packaged
// app, or in development the checkout's apps/web/dist, so that a rebuild of
// the renderer shows without repackaging.
func rendererFiles(checkout string, packaged bool) (fs.FS, error) {
	if packaged || checkout == "" {
		if sub, err := fs.Sub(embeddedWeb, "web"); err == nil {
			if _, err := fs.Stat(sub, "index.html"); err == nil {
				return sub, nil
			}
		}
		return nil, fmt.Errorf("缺少前端页面")
	}
	if _, err := os.Stat(filepath.Join(checkout, "index.html")); err != nil {
		return nil, fmt.Errorf("缺少前端页面 %s: %w", checkout, err)
	}
	return os.DirFS(checkout), nil
}

// rendererHandler serves the renderer's files with the content types its
// ES modules and WebAssembly need, whatever the host MIME database says.
func rendererHandler(files fs.FS) http.Handler {
	server := mygo.FileServer(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch strings.ToLower(filepath.Ext(r.URL.Path)) {
		case ".js", ".mjs":
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		case ".css":
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		case ".wasm":
			w.Header().Set("Content-Type", "application/wasm")
		}
		server.ServeHTTP(w, r)
	})
}

// pageHost is the handler of pageScheme. Before the library opens, and when
// it cannot open (library recovery), it serves the renderer alone.
type pageHost struct {
	mu      sync.RWMutex
	assets  http.Handler
	api     http.Handler
	windows map[*mygo.Window]bool
}

var pages = &pageHost{windows: map[*mygo.Window]bool{}}

// allow lets win's page use the scheme; its requests are the app's own.
func (h *pageHost) allow(win *mygo.Window) {
	h.mu.Lock()
	h.windows[win] = true
	h.mu.Unlock()
}

func (h *pageHost) forget(win *mygo.Window) {
	h.mu.Lock()
	delete(h.windows, win)
	h.mu.Unlock()
}

func (h *pageHost) setAssets(assets http.Handler) {
	h.mu.Lock()
	h.assets = assets
	h.mu.Unlock()
}

// attach serves the library's API to the app's windows; nil detaches it
// while the library stops.
func (h *pageHost) attach(server *localServer) {
	var api http.Handler
	if server != nil {
		h.mu.RLock()
		assets := h.assets
		h.mu.RUnlock()
		api = server.rt.Server.PageHandler(assets, h.authorized)
	}
	h.mu.Lock()
	h.api = api
	h.mu.Unlock()
}

// authorized reports whether the request comes from one of the app's own
// windows. Other pages, such as the untrusted Markdown print window, may
// still send requests to the scheme and are refused.
func (h *pageHost) authorized(r *http.Request) bool {
	win := mygo.CallerWindow(r.Context())
	if win == nil {
		return false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.windows[win]
}

func (h *pageHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if recovered := recover(); recovered != nil {
			slog.Error("desktop.page_panic", "stack", string(debug.Stack()))
			panic(recovered)
		}
	}()
	h.mu.RLock()
	api, assets := h.api, h.assets
	h.mu.RUnlock()
	if api != nil {
		api.ServeHTTP(w, r)
		return
	}
	if !h.authorized(r) {
		http.Error(w, "invalid page", http.StatusForbidden)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/pub/") || assets == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "书库尚未打开"})
		return
	}
	assets.ServeHTTP(w, r)
}
