package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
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
