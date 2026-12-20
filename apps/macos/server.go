package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type readyInfo struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

var serverStopTimeout = 10 * time.Second

type localServer struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	url     string
	token   string
	done    chan struct{}
	exitErr error
	stopMu  sync.Mutex
	logs    *diagnosticLogs
}

func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func parseReadyLine(line string) (readyInfo, error) {
	var ready readyInfo
	if err := json.Unmarshal([]byte(line), &ready); err != nil {
		return readyInfo{}, fmt.Errorf("本地服务返回了无效启动信息")
	}
	if ready.URL == "" || ready.Token == "" {
		return readyInfo{}, fmt.Errorf("本地服务返回了无效启动信息")
	}
	return ready, nil
}

func startServer(paths runtimePaths, diagnostics *diagnosticLogs) (*localServer, error) {
	token, err := newToken()
	if err != nil {
		return nil, err
	}
	args := []string{
		"--port", "0",
		"--logs", paths.logs,
		"--data", paths.library,
		"--shutdown-on-stdin",
		"--desktop-runtime",
		"--web", paths.web,
		"--cite-plugins", paths.citePlugin,
	}
	if diagnostics != nil && diagnostics.session != "" {
		args = append(args, "--session", diagnostics.session)
	}
	if !paths.enableConnector {
		args = append(args, "--connector=false")
	}
	cmd := exec.Command(paths.server, args...)
	cmd.Env = applyProxyEnv(os.Environ(), paths.proxyEnv)
	cmd.Env = append(cmd.Env,
		"NEOREAD_TOKEN="+token,
		"NEOREAD_NODE="+paths.node,
		"NEOREAD_AGENT="+paths.agent,
		"NEOREAD_PROCESSOR="+paths.processor,
	)
	if documents, err := os.UserHomeDir(); err == nil {
		cmd.Env = append(cmd.Env, "NEOREAD_DOCUMENTS_DIRECTORY="+documents+"/Documents")
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		diagnostics.recordEntry("desktop", "error", "server.spawn_failed", err.Error(), nil)
		return nil, err
	}
	go func() {
		scanner := bufio.NewScanner(stderr)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			slog.Error("server.stderr", "detail", line)
			diagnostics.recordServerStderr(line)
		}
	}()
	server := &localServer{cmd: cmd, stdin: stdin, token: token, done: make(chan struct{}), logs: diagnostics}
	go func() {
		server.exitErr = cmd.Wait()
		close(server.done)
	}()
	readyCh := make(chan readyInfo, 1)
	errCh := make(chan error, 1)
	go func() {
		line, err := bufio.NewReader(stdout).ReadString('\n')
		if err != nil {
			errCh <- fmt.Errorf("本地服务已退出")
			return
		}
		ready, err := parseReadyLine(strings.TrimSpace(line))
		if err != nil {
			errCh <- err
			return
		}
		readyCh <- ready
	}()
	select {
	case ready := <-readyCh:
		if ready.Token != token {
			_ = server.stop()
			return nil, fmt.Errorf("本地服务返回了无效启动信息")
		}
		server.url = ready.URL
		slog.Info("server.ready", "url", ready.URL)
		diagnostics.record("server.ready", "")
		return server, nil
	case err := <-errCh:
		_ = server.stop()
		return nil, err
	case <-server.done:
		return nil, fmt.Errorf("本地服务已退出 (%v)", server.exitErr)
	case <-time.After(20 * time.Second):
		_ = server.stop()
		return nil, fmt.Errorf("本地服务启动超时")
	}
}

func (s *localServer) stop() error {
	s.stopMu.Lock()
	defer s.stopMu.Unlock()
	if s.cmd == nil {
		return nil
	}
	if s.stdin != nil {
		_ = s.stdin.Close()
		s.stdin = nil
	}
	select {
	case <-s.done:
		s.cmd = nil
		return s.exitErr
	case <-time.After(serverStopTimeout):
		// Stdin EOF should let Go close sessions; record when it had to be killed.
		s.logs.recordEntry("desktop", "warn", "server.stop_failed", "", map[string]any{"reasonCode": "timeout"})
		_ = s.cmd.Process.Kill()
		<-s.done
		s.cmd = nil
		return s.exitErr
	}
}

func (s *localServer) wait() error {
	<-s.done
	return s.exitErr
}

func (s *localServer) postJSON(path string, body any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, s.url+path, strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 5 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("无法传递启动环境")
	}
	return nil
}

func (s *localServer) getJSON(path string, dest any) error {
	req, err := http.NewRequest(http.MethodGet, s.url+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	client := &http.Client{Timeout: 3 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("无法读取 %s", path)
	}
	return json.NewDecoder(res.Body).Decode(dest)
}
