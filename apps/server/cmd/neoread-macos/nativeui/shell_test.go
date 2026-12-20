package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"neoread.local/server/internal/neoread"
)

type stubHost struct {
	info      LibraryInfo
	opened    []string
	applied   string
	coverPath string
	events    []string
}

func (h *stubHost) OpenPDFDialog(bool) ([]string, error)               { return nil, nil }
func (h *stubHost) OpenFileDialog(string, []string) (string, error)    { return "", nil }
func (h *stubHost) OpenFolderDialog(string) (string, error)            { return "", nil }
func (h *stubHost) SaveFileDialog(string, string) (string, error)      { return "", nil }
func (h *stubHost) RevealInFinder(string) error                        { return nil }
func (h *stubHost) OpenExternalURL(string) error                       { return nil }
func (h *stubHost) SetAppearance(a string) error                       { h.applied = a; return nil }
func (h *stubHost) LibraryInfo() LibraryInfo                           { return h.info }
func (h *stubHost) ChooseExistingLibrary() (bool, error)               { return false, nil }
func (h *stubHost) MoveLibrary() (bool, error)                         { return false, nil }
func (h *stubHost) ResetLibraryToDefault() (bool, error)               { return false, nil }
func (h *stubHost) GetProxy() ProxyConfig                              { return ProxyConfig{Mode: "system"} }
func (h *stubHost) SetProxy(ProxyConfig) error                         { return nil }
func (h *stubHost) GetCLIStatus() CLIStatus                            { return CLIStatus{} }
func (h *stubHost) InstallCLI() (CLIStatus, error)                     { return CLIStatus{Installed: true}, nil }
func (h *stubHost) UninstallCLI() (CLIStatus, error)                   { return CLIStatus{}, nil }
func (h *stubHost) GetCitePlugins() CitePluginStatus                   { return CitePluginStatus{} }
func (h *stubHost) InstallCitePlugin(string) (CitePluginStatus, error) { return CitePluginStatus{}, nil }
func (h *stubHost) UninstallCitePlugin(string) (CitePluginStatus, error) {
	return CitePluginStatus{}, nil
}
func (h *stubHost) ExportDiagnosticsBundle() (string, error) { return "/tmp/diag.zip", nil }
func (h *stubHost) CheckForUpdates() UpdateStatus            { return UpdateStatus{Supported: false} }
func (h *stubHost) InstallUpdate() error                     { return nil }
func (h *stubHost) DocumentFilePath(d neoread.Document) string {
	return "/tmp/" + d.ID + ".pdf"
}
func (h *stubHost) DocumentCoverPath(d neoread.Document) string {
	return h.coverPath
}
func (h *stubHost) RecordDiagnostic(level, event, detail string, extra map[string]any) {
	h.events = append(h.events, event)
}
func (h *stubHost) Relaunch() {}

func TestShellSidebarCollapseModeSwitchQuickFindAndDrop(t *testing.T) {
	host := &stubHost{}
	app := NewAppStore(nil, host, nil, false)
	app.Docs.Set([]neoread.Document{
		{ID: "p1", Type: "pdf", Library: ModePapers, Title: "Attention Is All You Need", Author: "Vaswani", Tags: []string{"llm"}, Folders: []string{"AI/Transformers"}},
		{ID: "b1", Type: "pdf", Library: ModeBooks, Title: "Designing Data-Intensive Applications", Author: "Kleppmann"},
	})
	app.Trash.Set([]neoread.Document{
		{ID: "t1", Type: "pdf", Library: ModePapers, Title: "Old Draft"},
	})

	tt := ui.NewTester(MainView(app), 1280, 820)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76, Bottom: 28})

	if !tt.HasText("全部论文") || !tt.HasText("Transformers") || !tt.HasText("#llm") {
		t.Fatalf("expected paper sidebar items, got %q", tt.Texts())
	}

	// Collapse and re-expand sidebar.
	if err := tt.Click("收起侧边栏"); err != nil {
		t.Fatal(err)
	}
	if !app.SidebarCollapsed.Peek() || !tt.HasText("展开侧边栏") {
		t.Fatalf("expected collapsed sidebar with expand button, got %q", tt.Texts())
	}
	if err := tt.Click("展开侧边栏"); err != nil {
		t.Fatal(err)
	}
	if app.SidebarCollapsed.Peek() {
		t.Fatal("expected sidebar expanded again")
	}

	// Switch to Books mode.
	if err := tt.Click("书籍"); err != nil {
		t.Fatal(err)
	}
	if app.LibraryMode.Peek() != ModeBooks || !tt.HasText("全部书籍") {
		t.Fatalf("expected books mode, got mode=%q texts=%q", app.LibraryMode.Peek(), tt.Texts())
	}

	// Open Quick Find with Cmd+K and open a document.
	tt.Key(ui.Cmd, ui.KeyK)
	if !app.QuickFindOpen.Peek() {
		t.Fatal("expected Quick Find palette to open on Cmd+K")
	}
	tt.Type("Attention")
	tt.Key(0, ui.KeyEnter)
	if !app.ShowReader.Peek() || app.ReaderFocus.Peek() != "p1" {
		t.Fatalf("expected reader opened on p1, got show=%v focus=%q", app.ShowReader.Peek(), app.ReaderFocus.Peek())
	}

	// Return to library.
	if err := tt.Click("返回书库"); err != nil {
		t.Fatal(err)
	}
	if app.ShowReader.Peek() {
		t.Fatal("expected return to library")
	}

	// Dropping a non-PDF file triggers an error toast without crashing.
	if !tt.DropFiles(ui.Point{X: 600, Y: 400}, "/tmp/book.epub") {
		t.Fatal("expected root to accept file drop")
	}
	if !tt.HasText("请拖入 PDF 文件") {
		t.Fatalf("expected EPUB rejection toast, got %q", tt.Texts())
	}

	// Open Settings with Cmd+,
	tt.Key(ui.Cmd, ui.KeyComma)
	if !app.SettingsOpen.Peek() {
		t.Fatal("expected settings dialog open on Cmd+,")
	}
	tt.Key(0, ui.KeyEscape)
	if app.SettingsOpen.Peek() {
		t.Fatal("expected settings dialog closed on Escape")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}

func TestShellRecoveryView(t *testing.T) {
	host := &stubHost{
		info: LibraryInfo{
			Current: "/Volumes/Missing/NeoRead Library",
			Warning: "外部磁盘未连接",
		},
	}
	app := NewAppStore(nil, host, nil, true)
	tt := ui.NewTester(MainView(app), 1000, 700)
	if !tt.HasText("无法打开当前书库") || !tt.HasText("外部磁盘未连接") || !tt.HasText("选择已有书库…") {
		t.Fatalf("expected recovery view content, got %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads: %v", u)
	}
}
