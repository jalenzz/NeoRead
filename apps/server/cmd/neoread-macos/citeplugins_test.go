package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestCitePluginStatusReportsWordAvailability(t *testing.T) {
	home := t.TempDir()
	plugins := t.TempDir()
	if err := os.MkdirAll(filepath.Join(plugins, "word"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plugins, "word", "NeoRead.dotm"), []byte("template"), 0o644); err != nil {
		t.Fatal(err)
	}
	status, err := readCitePluginStatus(home, plugins)
	if err != nil {
		t.Fatal(err)
	}
	if len(status) != 2 || status[0].Kind != "word" || !status[0].Available || status[0].Installed {
		t.Fatalf("%+v", status)
	}
	if status[1].Kind != "wps" || status[1].Supported {
		t.Fatalf("macOS WPS should stay unsupported: %+v", status[1])
	}
}

func TestInstallWordCitePluginRequiresWord(t *testing.T) {
	home := t.TempDir()
	plugins := t.TempDir()
	if err := installWordCitePlugin(citePluginOptions{home: home, plugins: plugins}); err == nil {
		t.Fatal("expected missing Word to fail")
	}
}

func TestWordAccessFolderMatchesOfficeSubtree(t *testing.T) {
	home := t.TempDir()
	office, template, _ := wordPluginPaths(home)
	err := &os.PathError{Op: "stat", Path: template, Err: syscall.EPERM}
	got := wordAccessFolder(err, home)
	if got != filepath.Dir(template) {
		t.Fatalf("got %q want %q", got, filepath.Dir(template))
	}
	officeErr := &os.PathError{Op: "stat", Path: office, Err: syscall.EACCES}
	if got := wordAccessFolder(officeErr, home); got != office {
		t.Fatalf("got %q want %q", got, office)
	}
	outsideErr := &os.PathError{Op: "stat", Path: filepath.Join(home, "Other", "x"), Err: syscall.EPERM}
	if got := wordAccessFolder(outsideErr, home); got != "" {
		t.Fatalf("unexpected folder %q for path outside office", got)
	}
}

func TestAuthorizeWordPluginAccessValidatesSelection(t *testing.T) {
	dir := t.TempDir()
	other := t.TempDir()
	if err := authorizeWordPluginAccess(dir, func(string) (string, error) { return "", nil }); err == nil {
		t.Fatal("expected cancel error")
	}
	if err := authorizeWordPluginAccess(dir, func(string) (string, error) { return other, nil }); err == nil {
		t.Fatal("expected wrong folder error")
	}
	if err := authorizeWordPluginAccess(dir, func(folder string) (string, error) { return folder, nil }); err != nil {
		t.Fatalf("expected success, got %v", err)
	}
}

func TestWordFileOperationAuthorizesNearestExistingFolderAndRetries(t *testing.T) {
	base := t.TempDir()
	existing := filepath.Join(base, "Office")
	if err := os.MkdirAll(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(existing, "User Content.localized", "Startup.localized", "Word", "NeoRead.dotm")
	attempts := 0
	var requested string
	err := wordFileOperation(target, func(folder string) (string, error) {
		requested = folder
		return folder, nil
	}, func() error {
		attempts++
		if attempts == 1 {
			return &os.PathError{Op: "mkdir", Path: filepath.Dir(target), Err: syscall.EPERM}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if attempts != 2 {
		t.Fatalf("attempts = %d want 2", attempts)
	}
	if requested != existing {
		t.Fatalf("requested folder %q want nearest existing %q", requested, existing)
	}
	if err := wordFileOperation(target, nil, func() error {
		return errors.New("other")
	}); err == nil {
		t.Fatal("expected non-permission error to propagate")
	}
}
