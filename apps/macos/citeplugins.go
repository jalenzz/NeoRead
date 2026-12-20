package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

type citePluginStatus struct {
	Kind      string `json:"kind"`
	Supported bool   `json:"supported"`
	Detected  bool   `json:"detected"`
	Available bool   `json:"available"`
	Installed bool   `json:"installed"`
}

type citePluginOptions struct {
	home                string
	plugins             string
	compileAppleScript  func(source, target string) error
	requestFolderAccess func(folder string) (string, error)
}

func wordPluginPaths(home string) (office, template, script string) {
	office = filepath.Join(home, "Library/Group Containers/UBF8T346G9.Office")
	template = filepath.Join(office, "User Content.localized/Startup.localized/Word/NeoRead.dotm")
	script = filepath.Join(home, "Library/Application Scripts/com.microsoft.Word/NeoReadCite.scpt")
	return office, template, script
}

func pathExistsStrict(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return false, nil
	}
	return false, err
}

func citePermissionDenied(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM)
}

func wordAccessFolder(err error, home string) string {
	if !citePermissionDenied(err) {
		return ""
	}
	var pathErr *os.PathError
	if !errors.As(err, &pathErr) || pathErr.Path == "" {
		return ""
	}
	office, _, _ := wordPluginPaths(home)
	rel, relErr := filepath.Rel(office, pathErr.Path)
	if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return ""
	}
	if pathErr.Path == office {
		return pathErr.Path
	}
	return filepath.Dir(pathErr.Path)
}

func authorizeWordPluginAccess(folder string, requestFolderAccess func(string) (string, error)) error {
	if folder == "" {
		return fmt.Errorf("请先重新检测 Word 插件状态。")
	}
	if requestFolderAccess == nil {
		return fmt.Errorf("当前系统不支持文件夹授权")
	}
	selected, err := requestFolderAccess(folder)
	if err != nil {
		return err
	}
	if selected == "" {
		return fmt.Errorf("已取消 Word 插件文件夹授权")
	}
	wantReal, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return err
	}
	gotReal, err := filepath.EvalSymlinks(selected)
	if err != nil {
		return err
	}
	if gotReal != wantReal {
		return fmt.Errorf("请选择指定的 Word 插件文件夹后重试")
	}
	return nil
}

func readCitePluginStatus(home, plugins string) ([]citePluginStatus, error) {
	office, template, _ := wordPluginPaths(home)
	detected, err := pathExistsStrict(office)
	if err != nil {
		return nil, err
	}
	available, err := pathExistsStrict(filepath.Join(plugins, "word", "NeoRead.dotm"))
	if err != nil {
		return nil, err
	}
	installed, err := pathExistsStrict(template)
	if err != nil {
		return nil, err
	}
	wpsAvailable, err := pathExistsStrict(filepath.Join(plugins, "wps", "index.html"))
	if err != nil {
		return nil, err
	}
	return []citePluginStatus{
		{
			Kind:      "word",
			Supported: true,
			Detected:  detected,
			Available: available,
			Installed: installed,
		},
		{
			Kind:      "wps",
			Supported: false,
			Detected:  false,
			Available: wpsAvailable,
			Installed: false,
		},
	}, nil
}

func wordFileOperation(target string, requestFolderAccess func(string) (string, error), operation func() error) error {
	err := operation()
	if err == nil {
		return nil
	}
	if !citePermissionDenied(err) {
		if errors.Is(err, syscall.EBUSY) {
			return fmt.Errorf("Word 正在使用插件，请先退出 Word 再重试: %w", err)
		}
		return err
	}
	if requestFolderAccess == nil {
		return fmt.Errorf("无法写入 Word 插件目录，请检查目录权限，并退出 Word 后重试: %w", err)
	}
	folder := filepath.Dir(target)
	for {
		parent := filepath.Dir(folder)
		if parent == folder {
			break
		}
		_, statErr := os.Stat(folder)
		if statErr == nil || !errors.Is(statErr, os.ErrNotExist) {
			break
		}
		folder = parent
	}
	if authErr := authorizeWordPluginAccess(folder, requestFolderAccess); authErr != nil {
		return authErr
	}
	if retryErr := operation(); retryErr != nil {
		if citePermissionDenied(retryErr) {
			return fmt.Errorf("仍无法写入 Word 插件目录，请确认已允许文件夹访问并检查目录权限: %w", retryErr)
		}
		return retryErr
	}
	return nil
}

func defaultCompileAppleScript(source, target string) error {
	cmd := exec.Command("osacompile", "-o", target, source)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("无法编译 Word 插件脚本：%s", strings.TrimSpace(string(out)))
	}
	return nil
}

func installWordCitePlugin(opts citePluginOptions) error {
	office, template, script := wordPluginPaths(opts.home)
	detected, err := pathExistsStrict(office)
	if err != nil {
		return err
	}
	if !detected {
		return fmt.Errorf("未检测到 Microsoft Word，请先安装并打开一次 Word")
	}
	source := filepath.Join(opts.plugins, "word", "NeoRead.dotm")
	available, err := pathExistsStrict(source)
	if err != nil {
		return err
	}
	if !available {
		return fmt.Errorf("这个 NeoRead 版本没有附带 Word 模板")
	}
	apple := filepath.Join(opts.plugins, "word", "NeoReadCite.applescript")
	temporary, err := os.MkdirTemp("", "neoread-word-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temporary)
	compiled := filepath.Join(temporary, "NeoReadCite.scpt")
	compile := opts.compileAppleScript
	if compile == nil {
		compile = defaultCompileAppleScript
	}
	if err := compile(apple, compiled); err != nil {
		return err
	}
	if err := wordFileOperation(script, opts.requestFolderAccess, func() error {
		if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
			return err
		}
		if err := copyRegularFile(compiled, script); err != nil {
			return err
		}
		_ = os.Remove(filepath.Join(filepath.Dir(script), "ReaderCite.scpt"))
		return nil
	}); err != nil {
		return err
	}
	if err := wordFileOperation(template, opts.requestFolderAccess, func() error {
		if err := os.MkdirAll(filepath.Dir(template), 0o755); err != nil {
			return err
		}
		if err := copyRegularFile(source, template); err != nil {
			return err
		}
		_ = os.Remove(filepath.Join(filepath.Dir(template), "Reader.dotm"))
		return nil
	}); err != nil {
		return err
	}
	return nil
}

func uninstallWordCitePlugin(opts citePluginOptions) error {
	_, template, script := wordPluginPaths(opts.home)
	if err := wordFileOperation(template, opts.requestFolderAccess, func() error {
		err := os.Remove(template)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}); err != nil {
		return err
	}
	return wordFileOperation(script, opts.requestFolderAccess, func() error {
		err := os.Remove(script)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	})
}

func copyRegularFile(source, target string) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	return os.WriteFile(target, data, 0o644)
}
