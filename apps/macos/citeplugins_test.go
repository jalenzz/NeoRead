package main

import (
	"os"
	"path/filepath"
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
	status := readCitePluginStatus(home, plugins)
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
	if err := installWordCitePlugin(home, plugins); err == nil {
		t.Fatal("expected missing Word to fail")
	}
}
