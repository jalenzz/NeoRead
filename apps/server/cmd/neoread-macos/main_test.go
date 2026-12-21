package main

import (
	"context"
	"io"
	"net/http"
	"os"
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

func TestMainAndCitationWindowsUsePureNativeUI(t *testing.T) {
	for _, file := range []string{"main.go", "citation.go", "startup.go"} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		src := string(raw)
		if strings.Contains(src, "mygo.PageOptions") || strings.Contains(src, "PreloadScript") || strings.Contains(src, "mygo://") {
			t.Fatalf("%s must not host a WKWebView page", file)
		}
		if !strings.Contains(src, "Content:") || !strings.Contains(src, "ui.View(") {
			t.Fatalf("%s must mount a pure MyGo native ui.View", file)
		}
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
