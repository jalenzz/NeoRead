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

func TestAdminShellScriptArgsUsesQuotedArgv(t *testing.T) {
	args := adminShellScriptArgs("mkdir -p /usr/local/bin && ln -sfn", "/Applications/NeoRead Beta.app/Contents/Resources/bin/neoread", "/usr/local/bin/neoread")
	if len(args) != 8 {
		t.Fatalf("unexpected args length: %#v", args)
	}
	wantLine := `do shell script "mkdir -p /usr/local/bin && ln -sfn " & quoted form of (item 1 of argv) & " " & quoted form of (item 2 of argv) & "" with administrator privileges`
	if args[3] != wantLine {
		t.Fatalf("got %q\nwant %q", args[3], wantLine)
	}
	if args[6] != "/Applications/NeoRead Beta.app/Contents/Resources/bin/neoread" || args[7] != "/usr/local/bin/neoread" {
		t.Fatalf("unexpected trailing argv: %#v", args[6:])
	}
}
