package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/netproxy"
	"neoread.local/server/internal/networkprobe"
	"neoread.local/server/internal/runtimeenv"
)

const proxyCheckTimeout = 15 * time.Second

type proxySettings struct {
	Mode string `json:"mode"`
	Host string `json:"host,omitempty"`
	Port int    `json:"port,omitempty"`
}

type proxySettingsState struct {
	Settings        proxySettings `json:"settings"`
	RestartRequired bool          `json:"restartRequired"`
	Warning         string        `json:"warning,omitempty"`
}

type proxyCheckResult struct {
	Connected bool   `json:"connected"`
	Route     string `json:"route"`
	ElapsedMs int64  `json:"elapsedMs"`
	Status    int    `json:"status,omitempty"`
	Message   string `json:"message,omitempty"`
	Warning   string `json:"warning,omitempty"`
}

type proxyService struct {
	mu          sync.Mutex
	directory   string
	saved       proxySettings
	active      proxySettings
	env         map[string]string
	warning     string
	checking    bool
	probeCancel context.CancelFunc
}

var proxyHostLabel = regexp.MustCompile(`(?i)^[a-z\d](?:[a-z\d-]{0,61}[a-z\d])?$`)

func validateProxySettings(value proxySettings) (proxySettings, error) {
	if value.Mode == "system" || value.Mode == "direct" {
		return proxySettings{Mode: value.Mode}, nil
	}
	if value.Mode != "manual" {
		return proxySettings{}, fmt.Errorf("请选择有效的代理模式。")
	}
	host := strings.ToLower(strings.TrimSpace(value.Host))
	host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	if host == "" {
		return proxySettings{}, fmt.Errorf("请输入代理地址。")
	}
	if ip := net.ParseIP(host); ip == nil {
		parts := strings.Split(host, ".")
		ok := len(host) <= 253
		for _, part := range parts {
			if !proxyHostLabel.MatchString(part) {
				ok = false
			}
		}
		if !ok || regexp.MustCompile(`^[\d.]+$`).MatchString(host) {
			return proxySettings{}, fmt.Errorf("代理地址应为 IP 或主机名，不含协议、端口或路径。")
		}
	}
	if value.Port < 1 || value.Port > 65535 {
		return proxySettings{}, fmt.Errorf("代理端口应为 1–65535 的整数。")
	}
	return proxySettings{Mode: "manual", Host: host, Port: value.Port}, nil
}

func openProxyService(directory string) (*proxyService, error) {
	service := &proxyService{
		directory: directory,
		saved:     proxySettings{Mode: "system"},
		active:    proxySettings{Mode: "system"},
	}
	data, err := os.ReadFile(filepath.Join(directory, "proxy-settings.json"))
	if err != nil && !os.IsNotExist(err) {
		service.warning = "保存的代理设置无法读取，本次使用系统代理。"
	} else if err == nil {
		var raw proxySettings
		if json.Unmarshal(data, &raw) != nil {
			service.warning = "保存的代理设置无法读取，本次使用系统代理。"
		} else if settings, err := validateProxySettings(raw); err != nil {
			service.warning = "保存的代理设置无法读取，本次使用系统代理。"
		} else {
			service.saved = settings
			service.active = settings
		}
	}
	env, warning := resolveProxyEnvironment(service.active)
	service.env = env
	if warning != "" {
		service.warning = warning
	}
	return service, nil
}

func (s *proxyService) state() proxySettingsState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stateLocked()
}

func (s *proxyService) stateLocked() proxySettingsState {
	return proxySettingsState{
		Settings:        s.saved,
		RestartRequired: s.saved != s.active,
		Warning:         s.warning,
	}
}

func (s *proxyService) save(value proxySettings) (proxySettingsState, error) {
	settings, err := validateProxySettings(value)
	if err != nil {
		return proxySettingsState{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.directory, 0o700); err != nil {
		return proxySettingsState{}, err
	}
	payload, err := json.Marshal(settings)
	if err != nil {
		return proxySettingsState{}, err
	}
	suffix := make([]byte, 8)
	_, _ = rand.Read(suffix)
	temporary := filepath.Join(s.directory, "proxy-settings."+hex.EncodeToString(suffix)+".tmp")
	if err := os.WriteFile(temporary, append(payload, '\n'), 0o600); err != nil {
		return proxySettingsState{}, err
	}
	if err := os.Rename(temporary, filepath.Join(s.directory, "proxy-settings.json")); err != nil {
		_ = os.Remove(temporary)
		return proxySettingsState{}, err
	}
	s.saved = settings
	return s.stateLocked(), nil
}

func (s *proxyService) stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	cancel := s.probeCancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// proxyProbe checks reachability through a proxy selection; tests replace it.
var proxyProbe = networkprobe.RunWithProxy

func (s *proxyService) check(value proxySettings) (proxyCheckResult, error) {
	settings, err := validateProxySettings(value)
	if err != nil {
		return proxyCheckResult{}, err
	}
	s.mu.Lock()
	if s.checking {
		s.mu.Unlock()
		return proxyCheckResult{}, fmt.Errorf("正在检测连接，请稍候。")
	}
	s.checking = true
	ctx, cancel := context.WithTimeout(context.Background(), proxyCheckTimeout)
	s.probeCancel = cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		s.checking = false
		s.probeCancel = nil
		s.mu.Unlock()
	}()
	probe := proxyProbe(ctx, proxySelection(settings))
	return proxyCheckResult{
		Connected: probe.Connected,
		Route:     probe.Route,
		ElapsedMs: probe.ElapsedMS,
		Status:    probe.Status,
		Message:   probe.Message,
	}, nil
}

// proxySelection is how Go requests pick a proxy under settings. "system"
// asks the operating system for each URL, so PAC scripts, exceptions and
// changes made while the app runs apply.
func proxySelection(settings proxySettings) func(*http.Request) (*url.URL, error) {
	switch settings.Mode {
	case "manual":
		return http.ProxyURL(&url.URL{Scheme: "http", Host: net.JoinHostPort(settings.Host, strconv.Itoa(settings.Port))})
	case "system":
		return func(req *http.Request) (*url.URL, error) { return systemProxy(req.URL), nil }
	default:
		return func(*http.Request) (*url.URL, error) { return nil, nil }
	}
}

// systemProxy resolves the system proxy for a URL; tests replace it.
var systemProxy = netproxy.System

// applyProxy makes the app's own Go requests follow settings. The runtime
// environment carries the same choice to Node helpers.
func applyProxy(settings proxySettings) {
	if settings.Mode == "system" {
		runtimeenv.SetSystemProxy(func(target *url.URL) *url.URL { return systemProxy(target) })
		return
	}
	runtimeenv.SetSystemProxy(nil)
}

func resolveProxyEnvironment(settings proxySettings) (map[string]string, string) {
	env := map[string]string{
		"HTTP_PROXY": "", "HTTPS_PROXY": "", "ALL_PROXY": "",
		"http_proxy": "", "https_proxy": "", "all_proxy": "",
		"NO_PROXY": "localhost,127.0.0.1,::1", "no_proxy": "localhost,127.0.0.1,::1",
	}
	set := func(key string, proxy *url.URL) {
		if proxy == nil {
			return
		}
		env[key] = proxy.String()
		env[strings.ToLower(key)] = proxy.String()
	}
	switch settings.Mode {
	case "manual":
		proxy := &url.URL{Scheme: "http", Host: net.JoinHostPort(settings.Host, strconv.Itoa(settings.Port))}
		set("HTTP_PROXY", proxy)
		set("HTTPS_PROXY", proxy)
	case "system":
		// Node helpers read environment variables only. Resolve the system's
		// choice for the model providers' scheme; Go requests ask per URL.
		set("HTTP_PROXY", systemProxy(&url.URL{Scheme: "http", Host: "chatgpt.com", Path: "/"}))
		set("HTTPS_PROXY", systemProxy(&url.URL{Scheme: "https", Host: "chatgpt.com", Path: "/"}))
	}
	return env, ""
}

// networkValues turns a resolved environment into runtimeenv's values, an
// empty value unsetting its variable.
func networkValues(env map[string]string) map[string]*string {
	network := map[string]*string{}
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy"} {
		if value := env[key]; value != "" {
			network[key] = &value
		} else {
			network[key] = nil
		}
	}
	return network
}

// systemProxyInterval is how often the system proxy is read again;
// netproxy caches its answers for five seconds.
const systemProxyInterval = 15 * time.Second

// followSystemProxy keeps Node helpers on the system's current proxy while
// the library service runs. Go requests ask the system per URL already;
// helpers read variables when they start, so the variables follow the
// system and the resident worker is replaced when they change.
func followSystemProxy(settings proxySettings, server *localServer, interval time.Duration) {
	if settings.Mode != "system" || server == nil || server.rt == nil {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-server.rt.Done():
			return
		case <-ticker.C:
		}
		env, _ := resolveProxyEnvironment(settings)
		changed, err := runtimeenv.Default.Refresh(networkValues(env))
		if err != nil {
			slog.Warn("proxy.system_refresh_failed", "error", err)
			continue
		}
		if changed {
			slog.Info("proxy.system_changed")
			server.rt.Server.RefreshHelpers()
		}
	}
}
