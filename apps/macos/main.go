package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/egoist/mygo"
)

func attachFrontend() {
	if os.Getenv("MYGO_DEV_URL") != "" {
		return
	}
	root, err := repoRoot()
	if err != nil {
		return
	}
	dist := filepath.Join(root, "apps/web/dist")
	if _, err := os.Stat(filepath.Join(dist, "index.html")); err != nil {
		return
	}
	mygo.SetFrontend(os.DirFS(dist))
}

type readyMessage struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

type hostSession struct {
	cmd   *exec.Cmd
	stdin io.Closer
	url   string
	token string
}

func main() {
	mygo.App.SetName("NeoRead")
	attachFrontend()
	session, err := startServer()
	if err != nil {
		log.Fatal(err)
	}
	defer session.stop()

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:  "NeoRead",
			URL:    "/",
			Width:  1280,
			Height: 840,
			Page: mygo.PageOptions{
				PreloadScript: preloadScript(session.token, session.url),
			},
		})
		win.OnClose(func(*mygo.CloseEvent) { session.stop() })
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func preloadScript(token, apiBase string) string {
	payload, _ := json.Marshal(map[string]string{
		"token":   token,
		"apiBase": apiBase,
	})
	return "window.neoreadHost = " + string(payload) + ";"
}

func startServer() (*hostSession, error) {
	root, err := repoRoot()
	if err != nil {
		return nil, err
	}
	server := firstExisting(
		os.Getenv("NEOREAD_SERVER"),
		filepath.Join(root, "apps/desktop/bin", serverBinaryName()),
	)
	if server == "" {
		return nil, fmt.Errorf("找不到 neoread-server，请先构建本地服务")
	}
	node := firstExisting(os.Getenv("NEOREAD_NODE"), lookPath("node"))
	if node == "" {
		return nil, fmt.Errorf("找不到 Node.js")
	}
	token, err := randomToken()
	if err != nil {
		return nil, err
	}
	data := os.Getenv("NEOREAD_DATA")
	if data == "" {
		config, configErr := os.UserConfigDir()
		if configErr != nil {
			return nil, configErr
		}
		data = filepath.Join(config, "NeoRead", "library")
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		return nil, err
	}
	cmd := exec.Command(server,
		"--port", "0",
		"--data", data,
		"--shutdown-on-stdin",
		"--connector=false",
	)
	cmd.Env = append(os.Environ(),
		"NEOREAD_TOKEN="+token,
		"NEOREAD_NODE="+node,
		"NEOREAD_AGENT="+filepath.Join(root, "apps/agent/dist/main.mjs"),
		"NEOREAD_PROCESSOR="+filepath.Join(root, "apps/processor/dist/main.mjs"),
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	ready := make(chan readyMessage, 1)
	fail := make(chan error, 1)
	go func() {
		line, readErr := bufio.NewReader(stdout).ReadString('\n')
		if readErr != nil {
			fail <- readErr
			return
		}
		var message readyMessage
		if json.Unmarshal([]byte(line), &message) != nil || message.URL == "" {
			fail <- fmt.Errorf("本地服务返回了无效启动信息")
			return
		}
		if message.Token != "" {
			token = message.Token
		}
		ready <- message
	}()
	select {
	case message := <-ready:
		log.Printf("server.ready url=%s", message.URL)
		return &hostSession{cmd: cmd, stdin: stdin, url: message.URL, token: token}, nil
	case err := <-fail:
		_ = cmd.Process.Kill()
		return nil, err
	case <-time.After(20 * time.Second):
		_ = cmd.Process.Kill()
		return nil, fmt.Errorf("本地服务启动超时")
	}
}

func (s *hostSession) stop() {
	if s == nil || s.cmd == nil || s.cmd.Process == nil {
		return
	}
	if s.stdin != nil {
		_ = s.stdin.Close()
		s.stdin = nil
	}
	done := make(chan struct{})
	go func() {
		_ = s.cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		_ = s.cmd.Process.Kill()
	}
	s.cmd = nil
}

func repoRoot() (string, error) {
	if root := os.Getenv("NEOREAD_ROOT"); root != "" {
		return root, nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if root := findRepoRoot(wd); root != "" {
		return root, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if root := findRepoRoot(filepath.Dir(exe)); root != "" {
		return root, nil
	}
	return "", fmt.Errorf("找不到 NeoRead 仓库根目录")
}

func findRepoRoot(start string) string {
	for dir := start; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "apps/server/go.mod")); err == nil {
			return dir
		}
	}
	return ""
}

func firstExisting(paths ...string) string {
	for _, path := range paths {
		if path == "" {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

func lookPath(name string) string {
	path, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	return path
}

func serverBinaryName() string {
	if runtime.GOOS == "windows" {
		return "neoread-server.exe"
	}
	return "neoread-server"
}

func randomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
