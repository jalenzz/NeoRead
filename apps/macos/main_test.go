package main

import (
	"encoding/json"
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
