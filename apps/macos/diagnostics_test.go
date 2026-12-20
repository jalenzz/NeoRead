package main

import (
	"archive/zip"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDiagnosticExportIncludesLogsAndOmitsLibraryFiles(t *testing.T) {
	dir := t.TempDir()
	logs := newDiagnosticLogs(dir)
	logs.record("desktop.start", "token=secret")
	if err := os.WriteFile(filepath.Join(dir, "neoread.sqlite"), []byte("db"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "diagnostics.zip")
	if err := logs.exportZip(out, dir); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	names := map[string]bool{}
	for _, file := range reader.File {
		names[file.Name] = true
	}
	if !names["manifest.json"] || !names["README.txt"] || !names["desktop-"+logs.session+".jsonl"] {
		t.Fatalf("%v", names)
	}
	if names["neoread.sqlite"] {
		t.Fatal("library database must stay out of the diagnostic bundle")
	}
}

func TestDiagnosticLogsServerStderrAndConcurrentWrites(t *testing.T) {
	dir := t.TempDir()
	logs := newDiagnosticLogs(dir)
	done := make(chan struct{}, 4)
	for i := 0; i < 4; i++ {
		go func() {
			for j := 0; j < 20; j++ {
				logs.record("desktop.ping", "https://example.com/path")
				logs.recordServerStderr("Bearer secret-token /Users/alice/doc.pdf")
			}
			done <- struct{}{}
		}()
	}
	for i := 0; i < 4; i++ {
		<-done
	}
	stderrFile := filepath.Join(dir, "server-stderr-"+logs.session+".jsonl")
	raw, err := os.ReadFile(stderrFile)
	if err != nil {
		t.Fatalf("expected server-stderr log file: %v", err)
	}
	text := string(raw)
	if text == "" {
		t.Fatal("expected non-empty server-stderr log")
	}
	if containsAny(text, "secret-token", "/Users/alice") {
		t.Fatalf("stderr log leaked sensitive info: %s", text)
	}
	out := filepath.Join(t.TempDir(), "diag.zip")
	if err := logs.exportZip(out, ""); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	found := false
	for _, f := range reader.File {
		if f.Name == "server-stderr-"+logs.session+".jsonl" {
			found = true
		}
	}
	if !found {
		t.Fatal("expected server-stderr log in exported diagnostic zip")
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if len(sub) > 0 && len(s) >= len(sub) {
			for i := 0; i+len(sub) <= len(s); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
		}
	}
	return false
}

func TestRedactDiagnosticRemovesSecretsPathsAndURLs(t *testing.T) {
	got := redactDiagnostic(`Bearer abc.def token=secret https://example.com/x /Users/lume/Library/NeoRead`)
	if got != "[AUTH] token=[REDACTED] [URL] [PATH]" {
		t.Fatalf("%s", got)
	}
}

func TestRendererDiagnosticValidation(t *testing.T) {
	level, event, detail, extra, ok := validRendererDiagnostic(map[string]any{
		"level": "error", "event": "api.failed", "detail": "TypeError", "route": "/api/documents", "status": float64(500),
	})
	if !ok || level != "error" || event != "api.failed" || detail != "TypeError" || extra["route"] != "/api/documents" || extra["status"] != float64(500) {
		t.Fatalf("valid event rejected: %v %v %v %v %v", ok, level, event, detail, extra)
	}
	for name, value := range map[string]map[string]any{
		"unknown level":   {"level": "fatal", "event": "x"},
		"bad event name":  {"level": "info", "event": "Desktop.Start"},
		"unknown field":   {"level": "info", "event": "x", "userMessage": "hi"},
		"long detail":     {"level": "info", "event": "x", "detail": strings.Repeat("a", 513)},
		"negative status": {"level": "info", "event": "x", "status": float64(-1)},
		"string status":   {"level": "info", "event": "x", "status": "500"},
	} {
		if _, _, _, _, ok := validRendererDiagnostic(value); ok {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestDesktopRecordsRendererEventsInRendererStream(t *testing.T) {
	dir := t.TempDir()
	logs := newDiagnosticLogs(dir)
	d := &Desktop{diagnostics: logs}
	d.RecordDiagnostic(map[string]any{"level": "warn", "event": "reader.slow", "durationMs": float64(12)})
	d.RecordDiagnostic(map[string]any{"level": "warn", "event": "reader.slow", "text": "document text"})
	data, err := os.ReadFile(filepath.Join(dir, "renderer-"+logs.session+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 {
		t.Fatalf("want one accepted event, got %q", lines)
	}
	var entry map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &entry); err != nil {
		t.Fatal(err)
	}
	if entry["source"] != "renderer" || entry["level"] != "warn" || entry["durationMs"] != float64(12) {
		t.Fatalf("%v", entry)
	}
	if _, err := os.Stat(filepath.Join(dir, "desktop-"+logs.session+".jsonl")); !os.IsNotExist(err) {
		t.Fatal("renderer events must not be written as desktop events")
	}
}

func TestDiagnosticSettingsSnapshotIsAllowlistedAndExported(t *testing.T) {
	dir := t.TempDir()
	logs := newDiagnosticLogs(dir)
	d := &Desktop{diagnostics: logs}
	d.DiagnosticSettings(map[string]any{
		"appearance":       "dark",
		"autoTranslatePDF": true,
		"fontSize":         float64(1.2),
		"provider":         "openai",
		"apiKey":           "sk-secret",
		"endpoint":         "https://example.com",
		"chatModel":        strings.Repeat("m", 120),
		"brandColors":      map[string]any{"light": "#112233", "dark": "red"},
	})
	out := filepath.Join(t.TempDir(), "diagnostics.zip")
	if err := logs.exportZip(out, ""); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var settings map[string]any
	for _, file := range reader.File {
		if file.Name != "settings.json" {
			continue
		}
		in, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		if err := json.NewDecoder(in).Decode(&settings); err != nil {
			t.Fatal(err)
		}
		in.Close()
	}
	want := map[string]any{
		"appearance":       "dark",
		"autoTranslatePDF": true,
		"provider":         "openai",
		"brandColors":      map[string]any{"light": "#112233"},
	}
	if !reflect.DeepEqual(settings, want) {
		t.Fatalf("got %v\nwant %v", settings, want)
	}
}

func TestServerStopRecordsFailureWhenKilled(t *testing.T) {
	previous := serverStopTimeout
	serverStopTimeout = 50 * time.Millisecond
	defer func() { serverStopTimeout = previous }()
	dir := t.TempDir()
	logs := newDiagnosticLogs(dir)
	cmd := exec.Command("/bin/sleep", "30")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	server := &localServer{cmd: cmd, stdin: stdin, done: make(chan struct{}), logs: logs}
	go func() {
		server.exitErr = cmd.Wait()
		close(server.done)
	}()
	_ = server.stop()
	data, err := os.ReadFile(filepath.Join(dir, "desktop-"+logs.session+".jsonl"))
	if err != nil || !strings.Contains(string(data), `"event":"server.stop_failed"`) || !strings.Contains(string(data), `"level":"warn"`) {
		t.Fatalf("missing server.stop_failed: %s %v", data, err)
	}
}
