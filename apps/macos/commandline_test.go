package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCommandLineUnsupportedInDevelopment(t *testing.T) {
	status, err := readCommandLineStatus(false, "/tmp/neoread", "/tmp/bin/neoread")
	if err != nil {
		t.Fatal(err)
	}
	if status.Supported || status.Installed {
		t.Fatalf("%+v", status)
	}
	if _, err := setCommandLineInstalled(false, "/tmp/neoread", "/tmp/bin/neoread", true); err == nil {
		t.Fatal("expected development install to fail")
	}
}

func TestCommandLineInstallsAndRemovesOwnLink(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "bin", "neoread")
	target := filepath.Join(dir, "NeoRead.app", "Contents", "Resources", "bin", "neoread")
	status, err := setCommandLineInstalled(true, link, target, true)
	if err != nil {
		t.Fatal(err)
	}
	if !status.Installed {
		t.Fatalf("%+v", status)
	}
	got, err := os.Readlink(link)
	if err != nil {
		t.Fatal(err)
	}
	if got != target {
		t.Fatalf("link %s", got)
	}
	status, err = setCommandLineInstalled(true, link, target, false)
	if err != nil {
		t.Fatal(err)
	}
	if status.Installed {
		t.Fatal("expected uninstall")
	}
}

func TestCommandLineRefusesForeignFile(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "neoread")
	if err := os.WriteFile(link, []byte("other"), 0o755); err != nil {
		t.Fatal(err)
	}
	status, err := readCommandLineStatus(true, link, filepath.Join(dir, "target"))
	if err != nil {
		t.Fatal(err)
	}
	if !status.Conflict {
		t.Fatalf("%+v", status)
	}
	if _, err := setCommandLineInstalled(true, link, filepath.Join(dir, "target"), true); err == nil {
		t.Fatal("expected conflict")
	}
}
