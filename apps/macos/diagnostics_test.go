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

func TestRedactDiagnosticRemovesSecretsPathsAndURLs(t *testing.T) {
	got := redactDiagnostic(`Bearer abc.def token=secret https://example.com/x /Users/lume/Library/NeoRead`)
	if got != "[AUTH] token=[REDACTED] [URL] [PATH]" {
		t.Fatalf("%s", got)
	}
}
