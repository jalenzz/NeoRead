package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const macCommandLink = "/usr/local/bin/neoread"
const neoreadBundleID = "io.github.cynicalight.neoread"

type commandLineStatus struct {
	Supported bool   `json:"supported"`
	Installed bool   `json:"installed"`
	Location  string `json:"location"`
	Conflict  bool   `json:"conflict,omitempty"`
}

func commandLineTarget(paths runtimePaths) string {
	if paths.packaged {
		return filepath.Join(paths.installation, "bin", "neoread")
	}
	if paths.root != "" {
		return filepath.Join(paths.root, "apps", "desktop", "bin", "neoread")
	}
	return ""
}

func readCommandLineStatus(packaged bool, link, target string) (commandLineStatus, error) {
	if !packaged {
		return commandLineStatus{Supported: false, Installed: false, Location: target}, nil
	}
	status := commandLineStatus{Supported: true, Location: link}
	info, err := os.Lstat(link)
	if err != nil {
		if os.IsNotExist(err) {
			return status, nil
		}
		return status, err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		status.Conflict = true
		return status, nil
	}
	current, err := os.Readlink(link)
	if err != nil {
		return status, err
	}
	if current == target {
		status.Installed = true
		return status, nil
	}
	if isNeoReadLink(current) {
		return status, nil
	}
	status.Conflict = true
	return status, nil
}

func isNeoReadLink(target string) bool {
	match := regexp.MustCompile(`^(.*\.app)/Contents/Resources/bin/neoread$`).FindStringSubmatch(target)
	if match == nil {
		return false
	}
	plist, err := os.ReadFile(filepath.Join(match[1], "Contents", "Info.plist"))
	if err != nil {
		if !os.IsNotExist(err) {
			return false
		}
		if _, err := os.Lstat(match[1]); err == nil {
			return false
		}
		return regexp.MustCompile(`^NeoRead(?: \d+)?\.app$`).MatchString(filepath.Base(match[1]))
	}
	id := regexp.MustCompile(`<key>CFBundleIdentifier</key>\s*<string>([^<]*)</string>`).FindSubmatch(plist)
	return len(id) == 2 && string(id[1]) == neoreadBundleID
}

func setCommandLineInstalled(packaged bool, link, target string, installed bool) (commandLineStatus, error) {
	status, err := readCommandLineStatus(packaged, link, target)
	if err != nil {
		return status, err
	}
	if !status.Supported {
		return status, fmt.Errorf("开发版不安装命令行工具")
	}
	if status.Conflict {
		return status, fmt.Errorf("%s 已被其他程序占用，NeoRead 没有改动它", link)
	}
	if installed {
		if status.Installed {
			return status, nil
		}
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			return status, err
		}
		_ = os.Remove(link)
		if err := os.Symlink(target, link); err != nil {
			if link == macCommandLink && (os.IsPermission(err) || strings.Contains(err.Error(), "permission")) {
				if err := installCommandAsAdmin(target, link); err != nil {
					return status, err
				}
			} else {
				return status, err
			}
		}
		return readCommandLineStatus(packaged, link, target)
	}
	if err := os.Remove(link); err != nil && !os.IsNotExist(err) {
		if link == macCommandLink && os.IsPermission(err) {
			if err := uninstallCommandAsAdmin(link); err != nil {
				return status, err
			}
		} else {
			return status, err
		}
	}
	return readCommandLineStatus(packaged, link, target)
}

func installCommandAsAdmin(target, link string) error {
	return runAdminShell(`mkdir -p /usr/local/bin && ln -sfn "$1" "$2"`, target, link)
}

func uninstallCommandAsAdmin(link string) error {
	return runAdminShell(`rm -f "$1"`, link)
}

func runAdminShell(command string, args ...string) error {
	script := []string{"-e", "on run argv", "-e", `do shell script "` + command + `" with administrator privileges`, "-e", "end run"}
	cmd := exec.Command("/usr/bin/osascript", append(script, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if strings.Contains(string(out), "-128") || strings.Contains(strings.ToLower(string(out)), "user canceled") {
			return fmt.Errorf("已取消")
		}
		return err
	}
	return nil
}
