package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

type citePluginStatus struct {
	Kind      string `json:"kind"`
	Supported bool   `json:"supported"`
	Detected  bool   `json:"detected"`
	Available bool   `json:"available"`
	Installed bool   `json:"installed"`
}

func wordPluginPaths(home string) (office, template, script string) {
	office = filepath.Join(home, "Library/Group Containers/UBF8T346G9.Office")
	template = filepath.Join(office, "User Content.localized/Startup.localized/Word/NeoRead.dotm")
	script = filepath.Join(home, "Library/Application Scripts/com.microsoft.Word/NeoReadCite.scpt")
	return office, template, script
}

func readCitePluginStatus(home, plugins string) []citePluginStatus {
	office, template, _ := wordPluginPaths(home)
	_, officeErr := os.Stat(office)
	_, installedErr := os.Stat(template)
	_, availableErr := os.Stat(filepath.Join(plugins, "word", "NeoRead.dotm"))
	return []citePluginStatus{
		{
			Kind:      "word",
			Supported: true,
			Detected:  officeErr == nil,
			Available: availableErr == nil,
			Installed: installedErr == nil,
		},
		{
			Kind:      "wps",
			Supported: false,
			Detected:  false,
			Available: fileExists(filepath.Join(plugins, "wps", "index.html")),
			Installed: false,
		},
	}
}

func installWordCitePlugin(home, plugins string) error {
	office, template, script := wordPluginPaths(home)
	if _, err := os.Stat(office); err != nil {
		return fmt.Errorf("未检测到 Microsoft Word，请先安装并打开一次 Word")
	}
	source := filepath.Join(plugins, "word", "NeoRead.dotm")
	if _, err := os.Stat(source); err != nil {
		return fmt.Errorf("这个 NeoRead 版本没有附带 Word 模板")
	}
	apple := filepath.Join(plugins, "word", "NeoReadCite.applescript")
	temporary, err := os.MkdirTemp("", "neoread-word-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temporary)
	compiled := filepath.Join(temporary, "NeoReadCite.scpt")
	cmd := exec.Command("osacompile", "-o", compiled, apple)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("无法编译 Word 插件脚本：%s", string(out))
	}
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		return err
	}
	if err := copyRegularFile(compiled, script); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(filepath.Dir(script), "ReaderCite.scpt"))
	if err := os.MkdirAll(filepath.Dir(template), 0o755); err != nil {
		return err
	}
	if err := copyRegularFile(source, template); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(filepath.Dir(template), "Reader.dotm"))
	return nil
}

func uninstallWordCitePlugin(home string) error {
	_, template, script := wordPluginPaths(home)
	_ = os.Remove(template)
	_ = os.Remove(script)
	return nil
}

func copyRegularFile(source, target string) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	return os.WriteFile(target, data, 0o644)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
