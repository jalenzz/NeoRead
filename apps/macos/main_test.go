package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreloadScriptInjectsTokenAndAPIBase(t *testing.T) {
	script, err := preloadScript(startupAppearance{}, "session-token", "http://127.0.0.1:52363")
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "window.neoreadHost = "
	start := strings.Index(script, prefix)
	if start < 0 {
		t.Fatal(script)
	}
	raw := script[start+len(prefix):]
	end := strings.Index(raw, ";")
	if end < 0 {
		t.Fatal(script)
	}
	var host map[string]string
	if err := json.Unmarshal([]byte(raw[:end]), &host); err != nil {
		t.Fatal(err)
	}
	if host["token"] != "session-token" || host["apiBase"] != "http://127.0.0.1:52363" {
		t.Fatal(host)
	}
}

func TestHostedPageOrigin(t *testing.T) {
	t.Setenv("MYGO_DEV_URL", "")
	if got := hostedPageOrigin(); got != "mygo://localhost" {
		t.Fatalf("expected mygo://localhost, got %q", got)
	}
	t.Setenv("MYGO_DEV_URL", "http://127.0.0.1:5173/")
	if got := hostedPageOrigin(); got != "http://127.0.0.1:5173" {
		t.Fatalf("expected dev origin, got %q", got)
	}
}

func TestAttachFrontendRequiresIndexHTML(t *testing.T) {
	t.Setenv("MYGO_DEV_URL", "")
	dir := t.TempDir()
	if err := attachFrontend(dir); err == nil {
		t.Fatal("expected error when index.html is missing")
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := attachFrontend(dir); err != nil {
		t.Fatal(err)
	}
}

func TestHostedPageOriginIgnoresDevURLInProduction(t *testing.T) {
	t.Setenv("MYGO_DEV_URL", "http://localhost:5173")
	t.Setenv("MYGO_ENV", "production")
	if origin := hostedPageOrigin(); origin != "mygo://localhost" {
		t.Fatal(origin)
	}
	t.Setenv("MYGO_ENV", "")
	if origin := hostedPageOrigin(); origin != "http://localhost:5173" {
		t.Fatal(origin)
	}
}
