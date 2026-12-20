package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestChatFilesRememberKnownAndOpen(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "我的 笔记 1.pdf")
	if err := os.WriteFile(file, []byte("%PDF"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := newChatFileStore(filepath.Join(dir, "state", "paths.json"))
	if err := store.remember([]string{"local-abc", "local-def"}, file); err != nil {
		t.Fatal(err)
	}
	restarted := newChatFileStore(store.path)
	var opened string
	if err := restarted.open("local-def", func(path string) error {
		opened = path
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if opened != file {
		t.Fatalf("opened %s", opened)
	}
	got := restarted.known([]string{"local-abc", "local-zzz", "../x"})
	if len(got) != 3 || !got[0] || got[1] || got[2] {
		t.Fatalf("%v", got)
	}
}

func TestChatFilesRememberBytesWhenFileHasNoPath(t *testing.T) {
	dir := t.TempDir()
	store := newChatFileStore(filepath.Join(dir, "paths.json"))
	if err := store.rememberBytes([]string{"local-abc"}, "notes.pdf", []byte("%PDF"), filepath.Join(dir, "chat-files")); err != nil {
		t.Fatal(err)
	}
	if !store.known([]string{"local-abc"})[0] {
		t.Fatal("cached attachment should be openable")
	}
	var opened string
	if err := store.open("local-abc", func(path string) error {
		opened = path
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if filepath.Base(opened) != "notes.pdf" {
		t.Fatalf("opened %s", opened)
	}
}

func TestChatFilesRejectUnsupportedOpen(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "run.sh")
	if err := os.WriteFile(file, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	store := newChatFileStore(filepath.Join(dir, "paths.json"))
	if err := store.remember([]string{"local-abc"}, file); err != nil {
		t.Fatal(err)
	}
	if store.known([]string{"local-abc"})[0] {
		t.Fatal("unsupported type should not be remembered")
	}
}

func TestChatFilesRememberBytesRejectsPathTraversalBeforeWrite(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(root, "cache", "chat-files")
	store := newChatFileStore(filepath.Join(root, "paths.json"))
	escaped := filepath.Join(root, "pwn.pdf")

	for _, badIDs := range [][]string{
		{"../.."},
		{"../../.."},
		{"local-valid", "../escape"},
		{"local-1", "local-2", "local-3"},
		{"not-local-123"},
	} {
		if err := store.rememberBytes(badIDs, "pwn.pdf", []byte("%PDF"), cacheDir); err != nil {
			t.Fatalf("unexpected error for %v: %v", badIDs, err)
		}
	}
	if _, err := os.Stat(escaped); !os.IsNotExist(err) {
		t.Fatalf("traversal wrote outside cache dir: %v", err)
	}
	if _, err := os.Stat(cacheDir); !os.IsNotExist(err) {
		t.Fatalf("cache dir should not be created for invalid ids: %v", err)
	}
}

func TestChatFilesConcurrentRememberAndKnown(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "doc.pdf")
	if err := os.WriteFile(file, []byte("%PDF"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := newChatFileStore(filepath.Join(dir, "paths.json"))
	done := make(chan error, 8)
	for i := 0; i < 4; i++ {
		id := "local-" + string(rune('a'+i)) + "000"
		go func() {
			for j := 0; j < 20; j++ {
				if err := store.remember([]string{id}, file); err != nil {
					done <- err
					return
				}
			}
			done <- nil
		}()
		go func() {
			for j := 0; j < 20; j++ {
				_ = store.known([]string{id})
			}
			done <- nil
		}()
	}
	for i := 0; i < 8; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

func TestChatFilesEvictOldestBeyondLimit(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "note.pdf")
	if err := os.WriteFile(file, []byte("%PDF"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := newChatFileStore(filepath.Join(dir, "paths.json"))
	store.limit = 3
	for i := 0; i < 20; i++ {
		if err := store.remember([]string{fmt.Sprintf("local-%02x", i)}, file); err != nil {
			t.Fatal(err)
		}
		// Re-remembering an old id moves it to the newest position.
		if i == 10 {
			if err := store.remember([]string{"local-00"}, file); err != nil {
				t.Fatal(err)
			}
		}
	}
	got := store.known([]string{"local-11", "local-12", "local-13", "local-10", "local-00"})
	want := []bool{true, true, true, false, false}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	if err := store.remember([]string{"local-aa", "local-aa"}, file); err != nil {
		t.Fatal(err)
	}
	if got := store.known([]string{"local-12", "local-13", "local-aa"}); !got[0] || !got[1] || !got[2] {
		t.Fatalf("duplicate ids must take one slot: %v", got)
	}
}
