package main

import (
	"os"
	"path/filepath"
	"testing"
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
