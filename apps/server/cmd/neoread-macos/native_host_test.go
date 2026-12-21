package main

import (
	"os"
	"path/filepath"
	"testing"

	"neoread.local/server/internal/neoread"
)

func TestNativeHostPathsMatchStoreLayout(t *testing.T) {
	libDir := t.TempDir()
	st, err := neoread.OpenStore(libDir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.DB.Close()

	s := newAppState()
	s.paths.library = libDir
	host := newNativeHost(s)

	for _, doc := range []neoread.Document{
		{ID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Type: "pdf", Library: "papers"},
		{ID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Type: "pdf", Library: "books"},
	} {
		got := host.DocumentFilePath(doc)
		want := st.File(doc)
		if got != want {
			t.Fatalf("DocumentFilePath(%s/%s) = %q, want %q (Store.File)", doc.Library, doc.ID, got, want)
		}
	}

	// Cover image lives at <library>/cache/<doc.ID>/cover/first-page.jpg (internal/neoread/book_info.go).
	book := neoread.Document{ID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Type: "pdf", Library: "books"}
	if got := host.DocumentCoverPath(book); got != "" {
		t.Fatalf("expected empty cover path when absent, got %q", got)
	}
	coverFile := filepath.Join(libDir, "cache", book.ID, "cover", "first-page.jpg")
	if err := os.MkdirAll(filepath.Dir(coverFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(coverFile, []byte("jpg"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := host.DocumentCoverPath(book); got != coverFile {
		t.Fatalf("DocumentCoverPath = %q, want %q", got, coverFile)
	}
}
