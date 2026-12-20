package main

import (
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
