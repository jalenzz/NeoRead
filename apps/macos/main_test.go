package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPreloadScriptInjectsTokenAndAPIBase(t *testing.T) {
	script := preloadScript("session-token", "http://127.0.0.1:52363")
	if !strings.HasPrefix(script, "window.neoreadHost = ") {
		t.Fatal(script)
	}
	raw := strings.TrimSuffix(strings.TrimPrefix(script, "window.neoreadHost = "), ";")
	var host map[string]string
	if err := json.Unmarshal([]byte(raw), &host); err != nil {
		t.Fatal(err)
	}
	if host["token"] != "session-token" || host["apiBase"] != "http://127.0.0.1:52363" {
		t.Fatal(host)
	}
}
