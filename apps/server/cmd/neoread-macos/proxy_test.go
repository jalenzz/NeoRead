package main

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"neoread.local/server/internal/networkprobe"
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
	started := make(chan struct{})
	release := make(chan struct{})
	previousProbe := proxyProbe
	proxyProbe = func(ctx context.Context, _ func(*http.Request) (*url.URL, error)) networkprobe.Result {
		close(started)
		<-release
		return networkprobe.Result{Connected: true, Route: "direct", Status: 200}
	}
	t.Cleanup(func() { proxyProbe = previousProbe })
	firstDone := make(chan error, 1)
	go func() {
		_, err := service.check(proxySettings{Mode: "direct"})
		firstDone <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("first probe did not start in time")
	}
	_, secondErr := service.check(proxySettings{Mode: "direct"})
	close(release)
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

func TestSystemProxyFollowsTheSystemResolver(t *testing.T) {
	previous := systemProxy
	systemProxy = func(target *url.URL) *url.URL {
		if target.Scheme == "https" {
			return &url.URL{Scheme: "http", Host: "pac.example:8080"}
		}
		return nil
	}
	t.Cleanup(func() { systemProxy = previous })
	env, warning := resolveProxyEnvironment(proxySettings{Mode: "system"})
	if warning != "" || env["HTTPS_PROXY"] != "http://pac.example:8080" || env["HTTP_PROXY"] != "" {
		t.Fatalf("%v %q", env, warning)
	}
	req, _ := http.NewRequest("GET", "https://api.example/v1", nil)
	got, err := proxySelection(proxySettings{Mode: "system"})(req)
	if err != nil || got == nil || got.Host != "pac.example:8080" {
		t.Fatalf("%v %v", got, err)
	}
	manual, _ := proxySelection(proxySettings{Mode: "manual", Host: "::1", Port: 7890})(req)
	if manual.String() != "http://[::1]:7890" {
		t.Fatal(manual)
	}
}
