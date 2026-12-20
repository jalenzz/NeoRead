package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCommitExportFileWritesExactBytes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "notes.pdf")
	if err := commitExportFile(path, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string([]byte{1, 2, 3}) {
		t.Fatalf("got %v", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o044 == 0 {
		t.Fatalf("exported file should remain readable (not 0600), got %o", info.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "notes.pdf" {
		t.Fatalf("leftover files: %v", entries)
	}
}

func TestCommitExportFileKeepsExistingDestinationOnFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "notes.md")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := commitExportFile(path, []byte("new")); err == nil {
		t.Fatal("expected rename onto a directory to fail")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() {
		t.Fatal("existing destination was replaced")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("temp file left behind: %v", entries)
	}
}

func TestSanitizePrintHTMLRemovesScripts(t *testing.T) {
	got := sanitizePrintHTML(`<p>译文</p><script>alert(1)</script><img src="x" onerror="alert(2)">`)
	if got != `<p>译文</p><img src="x">` {
		t.Fatalf("%s", got)
	}
}

func TestSaveExportFileRejectsInvalidNameBeforeDialog(t *testing.T) {
	if _, err := saveExportFile(nil, "../notes.pdf", []byte("x")); err == nil {
		t.Fatal("expected invalid name")
	}
	if _, err := saveExportFile(nil, "notes.pdf", nil); err == nil {
		t.Fatal("expected missing bytes")
	}
}
