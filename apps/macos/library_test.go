package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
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

func TestRecoveryServerServesUIAndHidesLibraryFiles(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("recovery UI"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.js"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.js"), filepath.Join(root, "escape.js")); err != nil {
		t.Fatal(err)
	}
	server, err := startLibraryRecoveryServer(root)
	if err != nil {
		t.Fatal(err)
	}
	defer server.stop()

	body, status := getRecovery(t, server.url+"/")
	if status != http.StatusOK || body != "recovery UI" {
		t.Fatalf("index = %d %q", status, body)
	}
	if _, status := getRecovery(t, server.url+"/api/settings"); status != http.StatusNotFound {
		t.Fatalf("api status %d", status)
	}
	if _, status := getRecovery(t, server.url+"/escape.js"); status != http.StatusNotFound {
		t.Fatalf("escape status %d", status)
	}
	req, err := http.NewRequest(http.MethodPost, server.url+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("post status %d", res.StatusCode)
	}
}

func getRecovery(t *testing.T, raw string) (string, int) {
	t.Helper()
	res, err := http.Get(raw)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data)), res.StatusCode
}
