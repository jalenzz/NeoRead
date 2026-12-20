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
		err := os.MkdirAll(filepath.Dir(link), 0o755)
		if err == nil {
			_ = os.Remove(link)
			err = os.Symlink(target, link)
		}
		if err != nil {
			if link == macCommandLink && isPermissionDenied(err) {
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
		if link == macCommandLink && isPermissionDenied(err) {
			if err := uninstallCommandAsAdmin(link); err != nil {
				return status, err
			}
		} else {
			return status, err
		}
	}
	return readCommandLineStatus(packaged, link, target)
}

func isPermissionDenied(err error) bool {
	if err == nil {
		return false
	}
	return os.IsPermission(err) || strings.Contains(strings.ToLower(err.Error()), "permission")
}

func installCommandAsAdmin(target, link string) error {
	return runAdminShell("mkdir -p /usr/local/bin && ln -sfn", target, link)
}

func uninstallCommandAsAdmin(link string) error {
	return runAdminShell("rm -f", link)
}

func adminShellScriptArgs(command string, args ...string) []string {
	quoted := make([]string, len(args))
	for i := range args {
		quoted[i] = fmt.Sprintf(`" & quoted form of (item %d of argv) & "`, i+1)
	}
	line := fmt.Sprintf(`do shell script "%s %s" with administrator privileges`, command, strings.Join(quoted, " "))
	if len(args) == 0 {
		line = fmt.Sprintf(`do shell script "%s" with administrator privileges`, command)
	}
	script := []string{"-e", "on run argv", "-e", line, "-e", "end run"}
	return append(script, args...)
}

func runAdminShell(command string, args ...string) error {
	cmd := exec.Command("/usr/bin/osascript", adminShellScriptArgs(command, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if strings.Contains(string(out), "-128") || strings.Contains(strings.ToLower(string(out)), "user canceled") {
			return fmt.Errorf("已取消")
		}
		return err
	}
	return nil
}
