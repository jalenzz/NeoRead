package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
)

type runtimePaths struct {
	root         string
	server       string
	web          string
	agent        string
	processor    string
	citePlugin   string
	cli          string
	node         string
	library      string
	libraryWarn  string
	logs         string
	userData     string
	installation string
	packaged     bool
	proxyEnv     map[string]string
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

func packagedRuntime(resources string) (runtimePaths, bool) {
	server := filepath.Join(resources, "bin", "neoread-server")
	if _, err := os.Stat(server); err != nil {
		return runtimePaths{}, false
	}
	node := filepath.Join(resources, "bin", "node")
	if override := os.Getenv("NEOREAD_NODE"); override != "" {
		node = override
	}
	return runtimePaths{
		server:       server,
		web:          filepath.Join(resources, "web"),
		agent:        filepath.Join(resources, "agent", "dist", "main.mjs"),
		processor:    filepath.Join(resources, "processor", "main.mjs"),
		citePlugin:   filepath.Join(resources, "cite-plugins"),
		cli:          filepath.Join(resources, "bin", "neoread"),
		node:         node,
		installation: resources,
		packaged:     true,
	}, true
}

func resolveRuntime(userData, logs string) (runtimePaths, error) {
	var paths runtimePaths
	if resources, err := mygo.App.Path(mygo.PathResources); err == nil {
		if packaged, ok := packagedRuntime(resources); ok {
			paths = packaged
		}
	}
	if paths.server == "" {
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
		paths = runtimePaths{
			root:       root,
			server:     filepath.Join(root, "apps", "desktop", "bin", "neoread-server"),
			web:        filepath.Join(root, "apps", "web", "dist"),
			agent:      filepath.Join(root, "apps", "agent", "dist", "main.mjs"),
			processor:  filepath.Join(root, "apps", "processor", "dist", "main.mjs"),
			citePlugin: filepath.Join(root, "apps", "cite-plugins"),
			cli:        filepath.Join(root, "apps", "desktop", "bin", "neoread"),
			node:       node,
		}
	}
	for _, path := range []string{paths.server, paths.web, paths.agent, paths.processor, paths.node} {
		if _, err := os.Stat(path); err != nil {
			return runtimePaths{}, fmt.Errorf("缺少运行文件 %s", path)
		}
	}
	library, err := libraryDirectory(userData)
	if err != nil {
		paths.libraryWarn = err.Error()
		library = filepath.Join(userData, "library")
	} else if err := os.MkdirAll(library, 0o700); err != nil {
		return runtimePaths{}, err
	}
	if err := os.MkdirAll(logs, 0o700); err != nil {
		return runtimePaths{}, err
	}
	paths.library = library
	paths.logs = logs
	paths.userData = userData
	if developmentApp() {
		paths.packaged = false
	}
	return paths, nil
}

func developmentApp() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	return strings.Contains(exe, string(filepath.Separator)+".mygo"+string(filepath.Separator)+"dev"+string(filepath.Separator))
}

func originOf(raw string) string {
	return strings.TrimRight(raw, "/")
}
