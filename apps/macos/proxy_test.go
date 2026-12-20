package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestValidateProxySettingsNormalizesManualHost(t *testing.T) {
	got, err := validateProxySettings(proxySettings{Mode: "manual", Host: " [::1] ", Port: 7890})
	if err != nil {
		t.Fatal(err)
	}
	if got.Host != "::1" || got.Port != 7890 {
		t.Fatalf("%+v", got)
	}
	if _, err := validateProxySettings(proxySettings{Mode: "manual", Host: "http://127.0.0.1", Port: 7890}); err == nil {
		t.Fatal("expected host with protocol to fail")
	}
}

func TestProxySettingsSaveRequiresRestart(t *testing.T) {
	dir := t.TempDir()
	service, err := openProxyService(dir)
	if err != nil {
		t.Fatal(err)
	}
	next, err := service.save(proxySettings{Mode: "manual", Host: "127.0.0.1", Port: 7890})
	if err != nil {
		t.Fatal(err)
	}
	if next.Settings.Host != "127.0.0.1" || !next.RestartRequired {
		t.Fatalf("%+v", next)
	}
	reopened, err := openProxyService(dir)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.state().Settings.Mode != "manual" || reopened.state().RestartRequired {
		t.Fatalf("%+v", reopened.state())
	}
	if _, err := os.Stat(filepath.Join(dir, "proxy-settings.json")); err != nil {
		t.Fatal(err)
	}
}

func TestDirectProxyClearsInheritedProxyVariables(t *testing.T) {
	env, warning := resolveProxyEnvironment(proxySettings{Mode: "direct"})
	if warning != "" {
		t.Fatal(warning)
	}
	if env["HTTP_PROXY"] != "" || env["NO_PROXY"] == "" {
		t.Fatalf("%v", env)
	}
}

func TestProxyServiceRejectsConcurrentCheckAndHandlesConcurrentSave(t *testing.T) {
	dir := t.TempDir()
	service, err := openProxyService(dir)
	if err != nil {
		t.Fatal(err)
	}
	started := filepath.Join(dir, "started")
	script := filepath.Join(dir, "slow-probe.sh")
	body := "#!/bin/sh\ntouch '" + started + "'\nsleep 0.4\nprintf '{\"connected\":true,\"route\":\"direct\",\"elapsedMs\":10,\"status\":200}'\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	firstDone := make(chan error, 1)
	go func() {
		_, err := service.check(proxySettings{Mode: "direct"}, script)
		firstDone <- err
	}()
	// Wait until the first probe has actually started running.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(started); err == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := os.Stat(started); err != nil {
		t.Fatal("first probe did not start in time")
	}
	_, secondErr := service.check(proxySettings{Mode: "direct"}, script)
	if err := <-firstDone; err != nil {
		t.Fatalf("first check failed: %v", err)
	}
	if secondErr == nil {
		t.Fatal("expected concurrent check to be rejected")
	}

	saveDone := make(chan error, 4)
	for i := 0; i < 4; i++ {
		port := 7890 + i
		go func() {
			_, err := service.save(proxySettings{Mode: "manual", Host: "127.0.0.1", Port: port})
			_ = service.state()
			saveDone <- err
		}()
	}
	for i := 0; i < 4; i++ {
		if err := <-saveDone; err != nil {
			t.Fatal(err)
		}
	}
}
