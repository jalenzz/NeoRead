package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverEndNoteFindsLibrariesAndSkipsHidden(t *testing.T) {
	root := t.TempDir()
	library := filepath.Join(root, "refs.enl")
	if err := os.WriteFile(library, []byte("enl"), 0o600); err != nil {
		t.Fatal(err)
	}
	hidden := filepath.Join(root, ".secret.enl")
	if err := os.WriteFile(hidden, []byte("enl"), 0o600); err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(root, "Study.enlp")
	if err := os.Mkdir(pkg, 0o700); err != nil {
		t.Fatal(err)
	}
	got := discoverEndNote(context.Background(), []string{root})
	if got.TimedOut {
		t.Fatal("search should finish")
	}
	names := map[string]bool{}
	for _, item := range got.Candidates {
		names[item.Name] = true
	}
	if !names["refs.enl"] || !names["Study.enlp"] || names[".secret.enl"] {
		t.Fatalf("%+v", got.Candidates)
	}
}
