package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	proxyCheckTimeout  = 15 * time.Second
	systemProxyTimeout = 5 * time.Second
)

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

func (s *proxyService) check(value proxySettings, binary string) (proxyCheckResult, error) {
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
	active := s.active
	activeEnv := s.env
	activeWarning := s.warning
	directory := s.directory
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

	started := time.Now()
	var env map[string]string
	var warning string
	if settings.Mode == "system" && active.Mode == "system" {
		env = activeEnv
		warning = activeWarning
	} else {
		env, warning = resolveProxyEnvironmentWithContext(ctx, settings)
	}
	cmd := exec.CommandContext(ctx, binary, "--probe-network")
	cmd.Dir = directory
	cmd.Env = applyProxyEnv(os.Environ(), env)
	out, err := cmd.Output()
	elapsed := time.Since(started).Milliseconds()
	if err != nil {
		return proxyCheckResult{
			Route:     "unknown",
			ElapsedMs: elapsed,
			Message:   "无法完成连接检测，请重试或重新打开 NeoRead。",
			Warning:   warning,
		}, nil
	}
	var result proxyCheckResult
	if json.Unmarshal(out, &result) != nil || (result.Route != "direct" && result.Route != "proxy" && result.Route != "unknown") {
		return proxyCheckResult{
			Route:     "unknown",
			ElapsedMs: elapsed,
			Message:   "无法完成连接检测，请重试或重新打开 NeoRead。",
			Warning:   warning,
		}, nil
	}
	result.Warning = warning
	return result, nil
}

func resolveProxyEnvironment(settings proxySettings) (map[string]string, string) {
	ctx, cancel := context.WithTimeout(context.Background(), systemProxyTimeout)
	defer cancel()
	return resolveProxyEnvironmentWithContext(ctx, settings)
}

func resolveProxyEnvironmentWithContext(ctx context.Context, settings proxySettings) (map[string]string, string) {
	if settings.Mode == "direct" {
		return proxyEnvironment(nil), ""
	}
	if settings.Mode == "manual" {
		return proxyEnvironment(map[string]any{
			"HTTPEnable":  1,
			"HTTPProxy":   settings.Host,
			"HTTPPort":    settings.Port,
			"HTTPSEnable": 1,
			"HTTPSProxy":  settings.Host,
			"HTTPSPort":   settings.Port,
		}), ""
	}
	config, err := readSystemProxy(ctx)
	if err != nil {
		return inheritedProxyEnv(), "无法读取系统代理设置，请改用手动代理。"
	}
	env, err := systemProxyEnvironment(config)
	if err != nil {
		return inheritedProxyEnv(), err.Error()
	}
	return env, ""
}

func readSystemProxy(ctx context.Context) (map[string]any, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", `ObjC.import("SystemConfiguration");
JSON.stringify(ObjC.deepUnwrap(ObjC.castRefToObject($.SCDynamicStoreCopyProxies(null))));`)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var config map[string]any
	if err := json.Unmarshal(out, &config); err != nil {
		return nil, err
	}
	return config, nil
}

func inheritedProxyEnv() map[string]string {
	env := map[string]string{}
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy"} {
		if value := os.Getenv(key); value != "" {
			env[key] = value
		}
	}
	return env
}

func proxyEnvironment(config map[string]any) map[string]string {
	env, _ := systemProxyEnvironment(config)
	return env
}

func systemProxyEnvironment(config map[string]any) (map[string]string, error) {
	if config == nil {
		config = map[string]any{}
	}
	if truthy(config["ProxyAutoConfigEnable"]) || truthy(config["ProxyAutoDiscoveryEnable"]) {
		return nil, fmt.Errorf("暂不支持 PAC 自动代理，请改用手动代理。")
	}
	env := map[string]string{
		"HTTP_PROXY": "", "HTTPS_PROXY": "", "ALL_PROXY": "",
		"http_proxy": "", "https_proxy": "", "all_proxy": "",
		"NO_PROXY": "localhost,127.0.0.1,::1", "no_proxy": "localhost,127.0.0.1,::1",
	}
	if !truthy(config["HTTPEnable"]) && !truthy(config["HTTPSEnable"]) && !truthy(config["SOCKSEnable"]) {
		return env, nil
	}
	if truthy(config["ExcludeSimpleHostnames"]) {
		return nil, fmt.Errorf("暂不支持简单主机名直连规则，请改用手动代理。")
	}
	for _, item := range []struct{ kind, key, scheme string }{
		{"HTTP", "HTTP_PROXY", "http"},
		{"HTTPS", "HTTPS_PROXY", "http"},
		{"SOCKS", "ALL_PROXY", "socks5"},
	} {
		if !truthy(config[item.kind+"Enable"]) {
			continue
		}
		host, _ := config[item.kind+"Proxy"].(string)
		port := asInt(config[item.kind+"Port"])
		if host == "" || strings.ContainsAny(host, " /@?#") || port < 1 || port > 65535 {
			return nil, fmt.Errorf("%s 系统代理地址无效", item.kind)
		}
		authority := host
		if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
			authority = "[" + host + "]"
		}
		address := item.scheme + "://" + authority + ":" + strconv.Itoa(port)
		env[item.key] = address
		env[strings.ToLower(item.key)] = address
	}
	return env, nil
}

func applyProxyEnv(base []string, proxy map[string]string) []string {
	filtered := make([]string, 0, len(base)+len(proxy))
	for _, entry := range base {
		key, _, _ := strings.Cut(entry, "=")
		if regexp.MustCompile(`(?i)^(http|https|all|no)_proxy$`).MatchString(key) {
			continue
		}
		filtered = append(filtered, entry)
	}
	for key, value := range proxy {
		if value == "" {
			continue
		}
		filtered = append(filtered, key+"="+value)
	}
	return filtered
}

func truthy(value any) bool {
	switch v := value.(type) {
	case bool:
		return v
	case float64:
		return v != 0
	case int:
		return v != 0
	default:
		return false
	}
}

func asInt(value any) int {
	switch v := value.(type) {
	case float64:
		return int(v)
	case int:
		return v
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	default:
		return 0
	}
}
