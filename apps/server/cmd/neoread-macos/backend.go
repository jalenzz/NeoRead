package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"neoread.local/server/internal/diagnostics"
	"neoread.local/server/internal/neoread"
)

// neoreadVersion and buildCommit are set by the build, as for neoread-server.
var neoreadVersion = "dev"
var buildCommit = "unknown"

var serverStopTimeout = 10 * time.Second

// localServer is the library service running inside the app process. Desktop
// code reaches its API in process through client; external programs use the
// loopback listener at url.
type localServer struct {
	rt     *neoread.Runtime
	url    string
	token  string
	client *http.Client
	logs   *diagnosticLogs
}

// openServerLogs records the library service's structured events, and the
// app's own slog output, in the session's server log.
func openServerLogs(paths runtimePaths, logs *diagnosticLogs) *diagnostics.Store {
	session := ""
	if logs != nil {
		session = logs.session
	}
	recorder, err := diagnostics.New(paths.logs, session)
	if err != nil {
		logs.recordEntry("desktop", "warn", "server.logs_unavailable", err.Error(), nil)
		return nil
	}
	slog.SetDefault(recorder.Logger())
	recorder.Environment = map[string]any{"mode": "desktop", "appVersion": neoreadVersion, "buildCommit": buildCommit, "os": runtime.GOOS, "architecture": runtime.GOARCH, "goVersion": runtime.Version()}
	return recorder
}

// startServer opens the library and starts its service in this process.
func startServer(paths runtimePaths, logs *diagnosticLogs, recorder *diagnostics.Store) (*localServer, error) {
	for key, value := range map[string]string{
		"NEOREAD_NODE":      paths.node,
		"NEOREAD_AGENT":     paths.agent,
		"NEOREAD_PROCESSOR": paths.processor,
	} {
		if err := os.Setenv(key, value); err != nil {
			return nil, err
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		_ = os.Setenv("NEOREAD_DOCUMENTS_DIRECTORY", filepath.Join(home, "Documents"))
	}
	slog.Info("server.start", "appVersion", neoreadVersion, "buildCommit", buildCommit, "goVersion", runtime.Version())
	rt, err := neoread.Run(neoread.RunOptions{
		Root:        paths.library,
		Port:        "0",
		Connector:   paths.enableConnector,
		CitePlugins: paths.citePlugin,
		Version:     neoreadVersion,
		Diagnostics: recorder,
	})
	if err != nil {
		logs.recordEntry("desktop", "error", "server.start_failed", err.Error(), nil)
		return nil, err
	}
	logs.record("server.ready", "")
	return newLocalServer(rt, logs), nil
}

func newLocalServer(rt *neoread.Runtime, logs *diagnosticLogs) *localServer {
	return &localServer{
		rt:     rt,
		url:    rt.URL,
		token:  rt.Token,
		client: &http.Client{Transport: handlerTransport{rt.Server.Handler()}},
		logs:   logs,
	}
}

func (s *localServer) stop() error {
	if s == nil || s.rt == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), serverStopTimeout)
	defer cancel()
	err := s.rt.Close(ctx)
	if ctx.Err() != nil {
		s.logs.recordEntry("desktop", "warn", "server.stop_failed", "", map[string]any{"reasonCode": "timeout"})
	}
	return err
}

// wait blocks until the loopback listener stops.
func (s *localServer) wait() error {
	<-s.rt.Done()
	return s.rt.Err()
}

func (s *localServer) request(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, s.url+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	return req, nil
}

func (s *localServer) postJSON(path string, body any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := s.request(ctx, http.MethodPost, path, strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("请求失败：%s", path)
	}
	return nil
}

func (s *localServer) getJSON(path string, dest any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := s.request(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("无法读取 %s", path)
	}
	return json.NewDecoder(res.Body).Decode(dest)
}
