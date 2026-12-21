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
	root            string
	web             string
	agent           string
	processor       string
	citePlugin      string
	cli             string
	node            string
	library         string
	libraryWarn     string
	logs            string
	userData        string
	appData         string
	installation    string
	packaged        bool
	enableConnector bool
	proxyEnv        map[string]string
}

type devIsolationConfig struct {
	userDataDirectory string
	registerProtocol  bool
	enableConnector   bool
}

func devIsolation(packaged bool, getenv func(string) string) devIsolationConfig {
	if getenv == nil {
		getenv = os.Getenv
	}
	if packaged {
		return devIsolationConfig{
			registerProtocol: true,
			enableConnector:  true,
		}
	}
	return devIsolationConfig{
		userDataDirectory: "NeoRead Dev",
		registerProtocol:  getenv("NEOREAD_DEV_PROTOCOL") == "1",
		enableConnector:   getenv("NEOREAD_DEV_CONNECTOR") == "1",
	}
}

func isolatedUserData(defaultUserData string, packaged bool, getenv func(string) string) (appData, userData string) {
	appData = filepath.Dir(defaultUserData)
	iso := devIsolation(packaged, getenv)
	if iso.userDataDirectory != "" {
		base := strings.TrimSpace(filepath.Base(defaultUserData))
		if base != "" && base != "." && base != string(filepath.Separator) {
			if strings.HasSuffix(base, " Dev") {
				return appData, filepath.Join(appData, base)
			}
			return appData, filepath.Join(appData, base+" Dev")
		}
		return appData, filepath.Join(appData, iso.userDataDirectory)
	}
	return appData, defaultUserData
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

// packagedRuntime describes an app built by `mygo build`: the renderer is
// embedded, and the helpers come from the platform resources.
func packagedRuntime(resources string) (runtimePaths, bool) {
	node := filepath.Join(resources, "bin", "node")
	if _, err := os.Stat(node); err != nil {
		return runtimePaths{}, false
	}
	if override := os.Getenv("NEOREAD_NODE"); override != "" {
		node = override
	}
	return runtimePaths{
		agent:        filepath.Join(resources, "agent", "dist", "main.mjs"),
		processor:    filepath.Join(resources, "processor", "main.mjs"),
		citePlugin:   filepath.Join(resources, "cite-plugins"),
		cli:          filepath.Join(resources, "bin", "neoread"),
		node:         node,
		installation: resources,
		packaged:     true,
	}, true
}

func resolveRuntime(defaultUserData, defaultLogs string) (runtimePaths, error) {
	var paths runtimePaths
	if resources, err := mygo.App.Path(mygo.PathResources); err == nil {
		if packaged, ok := packagedRuntime(resources); ok {
			paths = packaged
		}
	}
	if !paths.packaged {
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
			web:        filepath.Join(root, "apps", "web", "dist"),
			agent:      filepath.Join(root, "apps", "agent", "dist", "main.mjs"),
			processor:  filepath.Join(root, "apps", "processor", "dist", "main.mjs"),
			citePlugin: filepath.Join(root, "apps", "cite-plugins"),
			cli:        filepath.Join(root, "apps", "desktop", "bin", "neoread"),
			node:       node,
		}
	}
	if developmentApp() {
		paths.packaged = false
	}
	iso := devIsolation(paths.packaged, os.Getenv)
	paths.enableConnector = iso.enableConnector
	appData, userData := isolatedUserData(defaultUserData, paths.packaged, os.Getenv)
	paths.appData = appData
	paths.userData = userData
	logs := filepath.Join(userData, "logs")
	for _, path := range []string{paths.agent, paths.processor, paths.node} {
		if _, err := os.Stat(path); err != nil {
			return runtimePaths{}, fmt.Errorf("缺少运行文件 %s", path)
		}
	}
	if err := os.MkdirAll(userData, 0o700); err != nil {
		return runtimePaths{}, err
	}
	if err := os.MkdirAll(logs, 0o700); err != nil {
		return runtimePaths{}, err
	}
	paths.logs = logs
	return paths, nil
}

func resolveLibraryIntoPaths(paths *runtimePaths) error {
	library, err := libraryDirectory(paths.userData)
	if err != nil {
		paths.libraryWarn = err.Error()
		paths.library = filepath.Join(paths.userData, "library")
		return nil
	}
	if err := os.MkdirAll(library, 0o700); err != nil {
		return err
	}
	paths.library = library
	paths.libraryWarn = ""
	return nil
}

func developmentApp() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	return strings.Contains(exe, string(filepath.Separator)+".mygo"+string(filepath.Separator)+"dev"+string(filepath.Separator))
}
