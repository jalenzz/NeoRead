package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type runtimePaths struct {
	root       string
	server     string
	web        string
	agent      string
	processor  string
	citePlugin string
	node       string
	library    string
	logs       string
	userData   string
}

func findRepoRoot(starts ...string) (string, error) {
	if root := os.Getenv("NEOREAD_ROOT"); root != "" {
		if isRepoRoot(root) {
			return filepath.Abs(root)
		}
		return "", fmt.Errorf("NEOREAD_ROOT 不是 NeoRead 仓库：%s", root)
	}
	seen := map[string]bool{}
	for _, start := range starts {
		if start == "" {
			continue
		}
		dir, err := filepath.Abs(start)
		if err != nil {
			continue
		}
		for {
			if seen[dir] {
				break
			}
			seen[dir] = true
			if isRepoRoot(dir) {
				return dir, nil
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return "", fmt.Errorf("找不到 NeoRead 仓库根目录")
}

func isRepoRoot(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "apps", "server", "cmd", "neoread-server", "main.go"))
	return err == nil
}

func lookNode() (string, error) {
	if node := os.Getenv("NEOREAD_NODE"); node != "" {
		return node, nil
	}
	path, err := exec.LookPath("node")
	if err != nil {
		return "", fmt.Errorf("开发启动需要 Node.js，请安装后重试")
	}
	return path, nil
}

func resolveRuntime(userData, logs string) (runtimePaths, error) {
	cwd, _ := os.Getwd()
	exe, _ := os.Executable()
	root, err := findRepoRoot(cwd, filepath.Dir(exe))
	if err != nil {
		return runtimePaths{}, err
	}
	node, err := lookNode()
	if err != nil {
		return runtimePaths{}, err
	}
	server := filepath.Join(root, "apps", "desktop", "bin", "neoread-server")
	web := filepath.Join(root, "apps", "web", "dist")
	agent := filepath.Join(root, "apps", "agent", "dist", "main.mjs")
	processor := filepath.Join(root, "apps", "processor", "dist", "main.mjs")
	for _, path := range []string{server, web, agent, processor} {
		if _, err := os.Stat(path); err != nil {
			return runtimePaths{}, fmt.Errorf("缺少开发产物 %s，请先构建服务、网页、Agent 和处理器", path)
		}
	}
	library := filepath.Join(userData, "library")
	if err := os.MkdirAll(library, 0o700); err != nil {
		return runtimePaths{}, err
	}
	if err := os.MkdirAll(logs, 0o700); err != nil {
		return runtimePaths{}, err
	}
	return runtimePaths{
		root:       root,
		server:     server,
		web:        web,
		agent:      agent,
		processor:  processor,
		citePlugin: filepath.Join(root, "apps", "cite-plugins"),
		node:       node,
		library:    library,
		logs:       logs,
		userData:   userData,
	}, nil
}

func originOf(raw string) string {
	raw = strings.TrimRight(raw, "/")
	return raw
}
