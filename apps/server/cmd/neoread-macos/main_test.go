package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"neoread.local/server/internal/neoread"
)

// testLocalServer runs a library service in this process for a test.
func testLocalServer(t *testing.T) *localServer {
	t.Helper()
	rt, err := neoread.Run(neoread.RunOptions{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	local := newLocalServer(rt, nil)
	t.Cleanup(func() { _ = local.stop() })
	return local
}

func TestPreloadScriptCarriesNoSession(t *testing.T) {
	script, err := preloadScript(startupAppearance{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(script, "neoreadHost") || strings.Contains(script, "token") {
		t.Fatal("pages must not receive the session token")
	}
}

func TestRendererFilesRequiresIndexHTML(t *testing.T) {
	dir := t.TempDir()
	if _, err := rendererFiles(dir, false); err == nil {
		t.Fatal("expected error when index.html is missing")
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := rendererFiles(dir, false); err != nil {
		t.Fatal(err)
	}
}

func TestRendererHandlerPinsModuleTypes(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"index.html": "<!doctype html>", "pdf.worker.mjs": "export {}", "x.wasm": "\x00asm"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h := rendererHandler(os.DirFS(dir))
	for path, want := range map[string]string{"/pdf.worker.mjs": "text/javascript; charset=utf-8", "/x.wasm": "application/wasm", "/library": "text/html; charset=utf-8"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "mygo://localhost"+path, nil))
		if got := w.Header().Get("Content-Type"); got != want {
			t.Fatalf("%s: %q", path, got)
		}
	}
}

func TestPageHostRefusesPagesOutsideTheAppWindows(t *testing.T) {
	host := &pageHost{windows: nil}
	host.setAssets(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "renderer") }))
	w := httptest.NewRecorder()
	host.ServeHTTP(w, httptest.NewRequest("GET", "mygo://localhost/", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("a request without a calling window must be refused: %d", w.Code)
	}
	local := testLocalServer(t)
	host.attach(local)
	w = httptest.NewRecorder()
	host.ServeHTTP(w, httptest.NewRequest("GET", "mygo://localhost/api/documents", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("API requests without a calling window must be refused: %d", w.Code)
	}
}

func TestInProcessTransportStreams(t *testing.T) {
	release := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	client := &http.Client{Transport: handlerTransport{handler}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1/api/cite/events", nil)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	buf := make([]byte, len("data: first\n\n"))
	if _, err := io.ReadFull(res.Body, buf); err != nil || string(buf) != "data: first\n\n" {
		t.Fatalf("first event must arrive before the handler returns: %q %v", buf, err)
	}
	close(release)
}

func TestInProcessClientReachesTheLibrary(t *testing.T) {
	local := testLocalServer(t)
	var documents []map[string]any
	if err := local.getJSON("/api/documents", &documents); err != nil {
		t.Fatal(err)
	}
}
