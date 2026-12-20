package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"neoread.local/server/cmd/neoread-macos/nativeui"
	"neoread.local/server/internal/neoread"
)

// nativeHost implements nativeui.DesktopHost for the real macOS MyGo process,
// reusing Desktop's tested OS, library, proxy, CLI, plugin, and updater logic.
type nativeHost struct {
	state *appState
}

func newNativeHost(s *appState) *nativeHost {
	return &nativeHost{state: s}
}

func (h *nativeHost) window() *mygo.Window {
	h.state.mu.Lock()
	defer h.state.mu.Unlock()
	return h.state.window
}

func (h *nativeHost) OpenPDFDialog(multiple bool) ([]string, error) {
	return mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:   h.window(),
		Title:    "选择 PDF 文档",
		Multiple: multiple,
		Filters:  []mygo.FileFilter{{Name: "PDF", Extensions: []string{"pdf"}}},
	})
}

func (h *nativeHost) OpenFileDialog(title string, extensions []string) (string, error) {
	var filters []mygo.FileFilter
	if len(extensions) > 0 {
		filters = []mygo.FileFilter{{Name: title, Extensions: extensions}}
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:  h.window(),
		Title:   title,
		Filters: filters,
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func (h *nativeHost) OpenFolderDialog(title string) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:    h.window(),
		Title:     title,
		Directory: true,
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func (h *nativeHost) SaveFileDialog(defaultName, extension string) (string, error) {
	var filters []mygo.FileFilter
	if extension != "" {
		filters = []mygo.FileFilter{{Name: strings.ToUpper(extension), Extensions: []string{extension}}}
	}
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      h.window(),
		Title:       "保存文件",
		DefaultPath: defaultName,
		Filters:     filters,
	})
}

func (h *nativeHost) RevealInFinder(path string) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	mygo.Shell.ShowItemInFolder(path)
	return nil
}

func (h *nativeHost) OpenExternalURL(rawURL string) error {
	if strings.TrimSpace(rawURL) == "" {
		return nil
	}
	return mygo.Shell.OpenExternal(rawURL)
}

func (h *nativeHost) SetAppearance(appearance string) error {
	if !validAppearance(appearance) {
		appearance = "system"
	}
	return h.state.desktop.SetAppearance(appearance, appearancePalettes{})
}

func (h *nativeHost) LibraryInfo() nativeui.LibraryInfo {
	h.state.mu.Lock()
	paths := h.state.paths
	h.state.mu.Unlock()
	return nativeui.LibraryInfo{
		Current: paths.library,
		Default: filepath.Join(paths.userData, "library"),
		Warning: paths.libraryWarn,
	}
}

func (h *nativeHost) ChooseExistingLibrary() (bool, error) {
	return h.state.desktop.ImportLibrary()
}

func (h *nativeHost) MoveLibrary() (bool, error) {
	return h.state.desktop.MoveLibrary()
}

func (h *nativeHost) ResetLibraryToDefault() (bool, error) {
	return h.state.desktop.ResetLibrary()
}

func (h *nativeHost) GetProxy() nativeui.ProxyConfig {
	st, err := h.state.desktop.ProxySettings()
	if err != nil {
		return nativeui.ProxyConfig{Mode: "system"}
	}
	cfg := nativeui.ProxyConfig{Mode: st.Settings.Mode}
	if cfg.Mode == "" {
		cfg.Mode = "system"
	}
	if st.Settings.Host != "" {
		if st.Settings.Port > 0 {
			cfg.URL = fmt.Sprintf("http://%s:%d", st.Settings.Host, st.Settings.Port)
		} else {
			cfg.URL = "http://" + st.Settings.Host
		}
	}
	return cfg
}

func (h *nativeHost) SetProxy(cfg nativeui.ProxyConfig) error {
	ps := proxySettings{Mode: cfg.Mode}
	if cfg.Mode == "manual" && strings.TrimSpace(cfg.URL) != "" {
		raw := strings.TrimSpace(cfg.URL)
		if !strings.Contains(raw, "://") {
			raw = "http://" + raw
		}
		parsed, err := url.Parse(raw)
		if err != nil {
			return fmt.Errorf("代理地址格式无效：%w", err)
		}
		ps.Host = parsed.Hostname()
		if p := parsed.Port(); p != "" {
			if n, err := strconv.Atoi(p); err == nil {
				ps.Port = n
			}
		}
	}
	_, err := h.state.desktop.SaveProxySettings(ps)
	return err
}

func (h *nativeHost) GetCLIStatus() nativeui.CLIStatus {
	st, err := h.state.desktop.CommandLine()
	if err != nil {
		return nativeui.CLIStatus{Detail: err.Error()}
	}
	detail := ""
	if st.Conflict {
		detail = "目标路径已有其他程序占用"
	} else if !st.Supported {
		detail = "仅打包版支持自动安装命令行工具"
	}
	return nativeui.CLIStatus{
		Installed: st.Installed,
		Path:      st.Location,
		Detail:    detail,
	}
}

func (h *nativeHost) InstallCLI() (nativeui.CLIStatus, error) {
	st, err := h.state.desktop.SetCommandLine(true)
	if err != nil {
		return h.GetCLIStatus(), err
	}
	return nativeui.CLIStatus{Installed: st.Installed, Path: st.Location}, nil
}

func (h *nativeHost) UninstallCLI() (nativeui.CLIStatus, error) {
	st, err := h.state.desktop.SetCommandLine(false)
	if err != nil {
		return h.GetCLIStatus(), err
	}
	return nativeui.CLIStatus{Installed: st.Installed, Path: st.Location}, nil
}

func convertCitePlugins(list []citePluginStatus) nativeui.CitePluginStatus {
	var out nativeui.CitePluginStatus
	for _, item := range list {
		switch item.Kind {
		case "word":
			out.WordInstalled = item.Installed
			switch {
			case item.Installed:
				out.WordDetail = "已安装"
			case !item.Detected:
				out.WordDetail = "未检测到 Microsoft Word"
			case !item.Available:
				out.WordDetail = "未找到插件资源"
			default:
				out.WordDetail = "未安装"
			}
		case "wps":
			out.WPSInstalled = item.Installed
			if !item.Supported {
				out.WPSDetail = "当前 macOS 暂不支持 WPS 插件"
			} else if item.Installed {
				out.WPSDetail = "已安装"
			} else {
				out.WPSDetail = "未安装"
			}
		}
	}
	return out
}

func (h *nativeHost) GetCitePlugins() nativeui.CitePluginStatus {
	list, err := h.state.desktop.CitePlugins()
	if err != nil {
		return nativeui.CitePluginStatus{WordDetail: err.Error()}
	}
	return convertCitePlugins(list)
}

func (h *nativeHost) InstallCitePlugin(target string) (nativeui.CitePluginStatus, error) {
	list, err := h.state.desktop.InstallCitePlugin(target)
	if err != nil {
		return h.GetCitePlugins(), err
	}
	return convertCitePlugins(list), nil
}

func (h *nativeHost) UninstallCitePlugin(target string) (nativeui.CitePluginStatus, error) {
	list, err := h.state.desktop.UninstallCitePlugin(target)
	if err != nil {
		return h.GetCitePlugins(), err
	}
	return convertCitePlugins(list), nil
}

func (h *nativeHost) ExportDiagnosticsBundle() (string, error) {
	ok, err := h.state.desktop.ExportDiagnostics()
	if err != nil {
		return "", err
	}
	if !ok {
		return "", nil
	}
	return "NeoRead-diagnostics.zip", nil
}

func (h *nativeHost) CheckForUpdates() nativeui.UpdateStatus {
	if !mygo.Updater.Enabled() {
		return nativeui.UpdateStatus{
			Supported: false,
			Message:   "当前开发构建未配置更新通道",
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	update, err := mygo.Updater.Check(ctx)
	if err != nil {
		return nativeui.UpdateStatus{
			Supported: true,
			Error:     "检查更新失败：" + err.Error(),
		}
	}
	if update == nil {
		return nativeui.UpdateStatus{
			Supported: true,
			Available: false,
			Message:   "NeoRead 已是最新版本",
		}
	}
	return nativeui.UpdateStatus{
		Supported: true,
		Available: true,
		Version:   update.Version,
		Message:   "发现新版本 " + update.Version,
	}
}

func (h *nativeHost) InstallUpdate() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	return h.state.desktop.CheckForUpdates(ctx)
}

func (h *nativeHost) DocumentFilePath(doc neoread.Document) string {
	h.state.mu.Lock()
	lib := h.state.paths.library
	h.state.mu.Unlock()
	if lib == "" || doc.ID == "" {
		return ""
	}
	ext := doc.Type
	if ext == "" {
		ext = "pdf"
	}
	// Match internal/neoread/store.go (Store.File): all PDFs live in <root>/papers/<id>.pdf.
	dir := "books"
	if ext == "pdf" {
		dir = "papers"
	}
	return filepath.Join(lib, dir, doc.ID+"."+ext)
}

func (h *nativeHost) DocumentCoverPath(doc neoread.Document) string {
	h.state.mu.Lock()
	lib := h.state.paths.library
	h.state.mu.Unlock()
	if lib == "" || doc.ID == "" {
		return ""
	}
	// Match internal/neoread/book_info.go (pdfCoverPath): <root>/cache/<id>/cover/first-page.jpg.
	candidate := filepath.Join(lib, "cache", doc.ID, "cover", "first-page.jpg")
	if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
		return candidate
	}
	return ""
}

func (h *nativeHost) RecordDiagnostic(level, event, detail string, extra map[string]any) {
	h.state.mu.Lock()
	logs := h.state.diagnostics
	h.state.mu.Unlock()
	if logs != nil {
		logs.recordEntry("desktop", level, event, detail, extra)
	}
}

func (h *nativeHost) Relaunch() {
	h.state.requestRestart(nil)
}
