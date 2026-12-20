package neoread

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPageHandlerServesAppPagesWithoutToken(t *testing.T) {
	s := testServer(t)
	assets := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("renderer " + r.URL.Path))
	})
	allowed := true
	h := s.PageHandler(assets, func(*http.Request) bool { return allowed })

	r := httptest.NewRequest("GET", "mygo://localhost/api/documents", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("api without token: %d %s", w.Code, w.Body)
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "connect-src 'self'") {
		t.Fatal(w.Header().Get("Content-Security-Policy"))
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("same-origin pages need no CORS")
	}

	r = httptest.NewRequest("GET", "mygo://localhost/library", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || w.Body.String() != "renderer /library" {
		t.Fatalf("renderer: %d %q", w.Code, w.Body)
	}

	r = httptest.NewRequest("GET", "mygo://localhost/pub/app/0123456789abcdef0123456789abcdef/original.pdf", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatalf("page capability should pass to the document lookup: %d", w.Code)
	}

	allowed = false
	r = httptest.NewRequest("GET", "mygo://localhost/api/documents", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("foreign page: %d", w.Code)
	}
}

func TestLoopbackRejectsPageCapability(t *testing.T) {
	s := testServer(t)
	w := request(t, s, "GET", "/pub/app/0123456789abcdef0123456789abcdef/original.pdf", nil)
	if w.Code != 403 {
		t.Fatalf("loopback must require the token capability: %d", w.Code)
	}
}

func TestPublicationBaseHidesTokenFromAppPages(t *testing.T) {
	s := testServer(t)
	page := context.WithValue(context.Background(), appPageKey{}, true)
	if got := s.publicationBase(page, "doc"); got != "/pub/app/doc/" {
		t.Fatal(got)
	}
	if got := s.publicationBase(context.Background(), "doc"); got != "/pub/test-secret/doc/" {
		t.Fatal(got)
	}
}

func TestRunAndClose(t *testing.T) {
	root := t.TempDir()
	rt, err := Run(RunOptions{Root: root, Token: "run-secret"})
	if err != nil {
		t.Fatal(err)
	}
	discovery := filepath.Join(root, "server.json")
	data, err := os.ReadFile(discovery)
	if err != nil {
		t.Fatal(err)
	}
	var saved Discovery
	if err := json.Unmarshal(data, &saved); err != nil || saved.URL != rt.URL || saved.Token != "run-secret" {
		t.Fatalf("discovery %s", data)
	}
	req, _ := http.NewRequest("GET", rt.URL+"/api/documents", nil)
	req.Header.Set("Authorization", "Bearer run-secret")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
	if _, err := LockLibrary(root); err == nil {
		t.Fatal("library must stay locked while running")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := rt.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rt.Close(ctx); err != nil {
		t.Fatal("second Close must be a no-op")
	}
	if _, err := os.Stat(discovery); !os.IsNotExist(err) {
		t.Fatal("server.json must be removed")
	}
	select {
	case <-rt.Done():
	default:
		t.Fatal("listener must stop")
	}
	unlock, err := LockLibrary(root)
	if err != nil {
		t.Fatal("library must be unlocked after Close:", err)
	}
	unlock()
}
