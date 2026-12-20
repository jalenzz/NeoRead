package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLibraryDirectoryUsesSavedLocation(t *testing.T) {
	userData := t.TempDir()
	moved := filepath.Join(userData, "moved")
	if err := os.MkdirAll(moved, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moved, "neoread.sqlite"), []byte("db"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := saveLibraryDirectory(userData, moved); err != nil {
		t.Fatal(err)
	}
	got, err := libraryDirectory(userData)
	if err != nil {
		t.Fatal(err)
	}
	if got != moved {
		t.Fatalf("got %s want %s", got, moved)
	}
}

func TestLibraryDirectoryRejectsInvalidSavedLocation(t *testing.T) {
	userData := t.TempDir()
	if err := os.WriteFile(filepath.Join(userData, "library-location.json"), []byte(`{"directory":"relative"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := libraryDirectory(userData); err == nil {
		t.Fatal("expected invalid saved location")
	}
}

func TestLibraryDirectoryRejectsMissingSavedLibrary(t *testing.T) {
	userData := t.TempDir()
	missing := filepath.Join(userData, "gone")
	if err := saveLibraryDirectory(userData, missing); err != nil {
		t.Fatal(err)
	}
	if _, err := libraryDirectory(userData); err == nil {
		t.Fatal("expected missing library")
	}
	if err := resetLibraryDirectory(userData); err != nil {
		t.Fatal(err)
	}
	got, err := libraryDirectory(userData)
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(userData, "library") {
		t.Fatalf("got %s", got)
	}
}

func TestHasLibraryDatabaseRecognizesCurrentAndLegacyFiles(t *testing.T) {
	dir := t.TempDir()
	if hasLibraryDatabase(dir) {
		t.Fatal("empty directory should not count as a library")
	}
	if err := os.WriteFile(filepath.Join(dir, "reader.sqlite"), []byte("db"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !hasLibraryDatabase(dir) {
		t.Fatal("legacy reader.sqlite should count as a library")
	}
}
