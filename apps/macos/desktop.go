package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

var documentID = regexp.MustCompile(`^[0-9a-f]{32}$`)

type Desktop struct {
	mu             sync.Mutex
	server         *localServer
	window         *mygo.Window
	citation       *citationService
	printer        *markdownPrint
	library        string
	libraryWarning string
	userData       string
	binary         string
	installation   string
	cli            string
	packaged       bool
	proxy          *proxyService
	diagnostics    *diagnosticLogs
	logs           string
	plugins        string
	chatFiles      *chatFileStore
	endnoteCancel  context.CancelFunc
	endnoteID      string
	tabActive      bool
	largePapers    map[string]string
	pending        []openedFiles
	pendingLinks   []neoReadLinkTarget
	claimed        bool
	linksClaimed   bool
	flushWait      chan flushResult
	choosing       bool
}

type flushResult struct {
	error             string
	noteSaveDiscarded bool
}

func newDesktop() *Desktop {
	return &Desktop{largePapers: map[string]string{}, printer: newMarkdownPrint()}
}

func (d *Desktop) attach(server *localServer, window *mygo.Window, library, userData string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.server = server
	d.window = window
	d.library = library
	d.userData = userData
}

func (d *Desktop) configure(paths runtimePaths, citation *citationService) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.library = paths.library
	d.libraryWarning = paths.libraryWarn
	d.userData = paths.userData
	d.binary = paths.server
	d.installation = paths.installation
	d.cli = paths.cli
	d.packaged = paths.packaged
	d.logs = paths.logs
	d.plugins = paths.citePlugin
	d.chatFiles = newChatFileStore(filepath.Join(paths.userData, "chat-file-paths.json"))
	d.citation = citation
}

func (d *Desktop) current() (*localServer, *mygo.Window, string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.server, d.window, d.library
}

func (d *Desktop) WriteClipboardText(text string) error {
	mygo.Clipboard.WriteText(text)
	return nil
}

func (d *Desktop) WriteClipboardImage(data []byte, text string) error {
	if len(data) == 0 {
		return fmt.Errorf("Invalid clipboard image")
	}
	item := transfer.NewItem(transfer.Bytes(transfer.PNG, data))
	if text != "" {
		item = transfer.NewItem(
			transfer.Bytes(transfer.PNG, data),
			transfer.Bytes(transfer.Text, []byte(text)),
		)
	}
	return mygo.Clipboard.Write(transfer.New(item))
}

func (d *Desktop) SetAppearance(appearance string, palettes appearancePalettes) error {
	if !validAppearance(appearance) {
		return fmt.Errorf("Invalid appearance")
	}
	_, window, _ := d.current()
	mygo.Theme.SetSource(themeSource(appearance))
	if window != nil {
		return window.SetBackgroundColor(windowBackground(appearance, palettes, mygo.Theme.IsDark()))
	}
	return nil
}

func (d *Desktop) ImportFiles(ctx context.Context, library, folder string) ([]largePaper, error) {
	if library != "books" && library != "papers" {
		return nil, fmt.Errorf("Invalid library")
	}
	if library != "papers" && folder != "" {
		return nil, fmt.Errorf("Invalid folder")
	}
	server, window, _ := d.current()
	filters := []mygo.FileFilter{{Name: "EPUB / PDF", Extensions: []string{"epub", "pdf"}}}
	if library == "papers" {
		filters = []mygo.FileFilter{{Name: "PDF", Extensions: []string{"pdf"}}}
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:   window,
		Multiple: true,
		Filters:  filters,
	})
	if err != nil || len(paths) == 0 {
		return []largePaper{}, err
	}
	d.mu.Lock()
	large := d.largePapers
	d.mu.Unlock()
	result, err := server.importPaths(paths, library, false, folder, large)
	if err != nil {
		return nil, err
	}
	d.notifyLibrary()
	return result.Large, nil
}

func (d *Desktop) ImportLargePapers(ids []string, library, folder string) ([]string, error) {
	if library != "books" && library != "papers" {
		return nil, fmt.Errorf("Invalid import")
	}
	if library != "papers" && folder != "" {
		return nil, fmt.Errorf("Invalid import")
	}
	server, _, _ := d.current()
	d.mu.Lock()
	paths := make([]string, 0, len(ids))
	for _, id := range ids {
		if path, ok := d.largePapers[id]; ok {
			delete(d.largePapers, id)
			paths = append(paths, path)
		}
	}
	large := d.largePapers
	d.mu.Unlock()
	result, err := server.importPaths(paths, library, true, folder, large)
	if err != nil {
		return nil, err
	}
	d.notifyLibrary()
	return result.Documents, nil
}

func (d *Desktop) ShowDocumentFile(id, kind string) error {
	path, err := d.documentPath(id, kind)
	if err != nil {
		return err
	}
	mygo.Shell.ShowItemInFolder(path)
	return nil
}

func (d *Desktop) OpenDocumentFile(id, kind string) error {
	path, err := d.documentPath(id, kind)
	if err != nil {
		return err
	}
	return mygo.Shell.OpenPath(path)
}

func (d *Desktop) documentPath(id, kind string) (string, error) {
	if !documentID.MatchString(id) || (kind != "pdf" && kind != "epub") {
		return "", fmt.Errorf("Invalid document")
	}
	_, _, library := d.current()
	dir := "books"
	if kind == "pdf" {
		dir = "papers"
	}
	return filepath.Join(library, dir, id+"."+kind), nil
}

func (d *Desktop) OpenExternal(raw string) error {
	if !strings.HasPrefix(strings.ToLower(raw), "http://") && !strings.HasPrefix(strings.ToLower(raw), "https://") {
		return fmt.Errorf("Invalid link")
	}
	return mygo.Shell.OpenExternal(raw)
}

func (d *Desktop) TakeOpenedFiles() []openedFiles {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.claimed = true
	batches := d.pending
	d.pending = nil
	if batches == nil {
		return []openedFiles{}
	}
	return batches
}

func (d *Desktop) Flushed(errorText string, noteSaveDiscarded bool) {
	d.mu.Lock()
	wait := d.flushWait
	d.mu.Unlock()
	if wait == nil {
		return
	}
	select {
	case wait <- flushResult{error: errorText, noteSaveDiscarded: noteSaveDiscarded}:
	default:
	}
}

func (d *Desktop) beginFlush() chan flushResult {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.flushWait = make(chan flushResult, 1)
	return d.flushWait
}

func (d *Desktop) endFlush() {
	d.mu.Lock()
	d.flushWait = nil
	d.mu.Unlock()
}

func (d *Desktop) queueOpened(opened openedFiles) {
	d.mu.Lock()
	window := d.window
	claimed := d.claimed
	if !claimed || window == nil {
		d.pending = append(d.pending, opened)
		d.mu.Unlock()
		return
	}
	d.mu.Unlock()
	_ = openFilesEvent.Emit(window, opened)
	window.Show()
	window.Focus()
}

func (d *Desktop) notifyLibrary() {
	_, window, _ := d.current()
	if window != nil {
		_ = libraryChangedEvent.Emit(window, struct{}{})
	}
}

func (d *Desktop) SaveExportFile(name string, data []byte) (bool, error) {
	_, window, _ := d.current()
	return saveExportFile(window, name, data)
}

func (d *Desktop) MarkdownPDF(id, html string) ([]byte, error) {
	return d.printer.render(id, html)
}

func (d *Desktop) CancelMarkdownPDF(id string) {
	d.printer.cancel(id)
}

func (d *Desktop) LibraryLocation() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.library
}

func (d *Desktop) LibraryWarning() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.libraryWarning
}

func (d *Desktop) ImportLibrary() (bool, error) {
	d.mu.Lock()
	if d.choosing {
		d.mu.Unlock()
		return false, nil
	}
	d.choosing = true
	window := d.window
	userData := d.userData
	binary := d.binary
	installation := d.installation
	current := d.library
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		d.choosing = false
		d.mu.Unlock()
	}()
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:    window,
		Title:     "选择已有的 NeoRead 书库文件夹",
		Directory: true,
	})
	if err != nil || len(paths) == 0 {
		return false, err
	}
	destination, err := filepath.EvalSymlinks(paths[0])
	if err != nil {
		return false, err
	}
	if err := assertSafeLibraryPath(destination, installation); err != nil {
		return false, err
	}
	if current != "" {
		if resolved, err := filepath.EvalSymlinks(current); err == nil && resolved == destination {
			return false, nil
		}
	}
	if err := validateLibraryDirectory(destination, binary); err != nil {
		return false, err
	}
	answer, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:  window,
		Type:    mygo.MessageQuestion,
		Message: "导入已有书库并重启 NeoRead？",
		Detail:  "书库位置：" + destination + "\n将直接切换到这个书库，原来的书库会保留，不会合并数据。",
		Buttons: []string{"打开并重启", "取消"},
	})
	if err != nil || answer.Button != 0 {
		return false, err
	}
	if err := saveLibraryDirectory(userData, destination); err != nil {
		return false, err
	}
	mygo.App.Relaunch()
	return true, nil
}

func (d *Desktop) ResetLibrary() (bool, error) {
	d.mu.Lock()
	warning := d.libraryWarning
	userData := d.userData
	window := d.window
	installation := d.installation
	d.mu.Unlock()
	if warning == "" {
		return false, nil
	}
	destination := filepath.Join(userData, "library")
	if err := assertSafeLibraryPath(destination, installation); err != nil {
		return false, err
	}
	existing := hasLibraryDatabase(destination)
	message := "新建空书库并重启？"
	button := "新建并重启"
	detail := "将在默认位置新建空书库：" + destination
	if existing {
		message = "改用默认位置的书库并重启？"
		button = "打开并重启"
		detail = "将打开默认位置已有的书库：" + destination
	}
	answer, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:  window,
		Type:    mygo.MessageQuestion,
		Message: message,
		Detail:  detail + "\n原书库位置不再自动连接。原书库恢复后，可通过“导入书库”重新打开。",
		Buttons: []string{button, "取消"},
	})
	if err != nil || answer.Button != 0 {
		return false, err
	}
	if err := resetLibraryDirectory(userData); err != nil && !os.IsNotExist(err) {
		return false, err
	}
	mygo.App.Relaunch()
	return true, nil
}

func (d *Desktop) MoveLibrary() (bool, error) {
	d.mu.Lock()
	if d.libraryWarning != "" || d.choosing {
		d.mu.Unlock()
		return false, nil
	}
	d.choosing = true
	window := d.window
	userData := d.userData
	binary := d.binary
	installation := d.installation
	source := d.library
	server := d.server
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		d.choosing = false
		d.mu.Unlock()
	}()
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:            window,
		Title:             "选择书库保存位置（将在其中新建 NeoRead Library）",
		Directory:         true,
		CreateDirectories: true,
	})
	if err != nil || len(paths) == 0 {
		return false, err
	}
	parent, err := filepath.EvalSymlinks(paths[0])
	if err != nil {
		return false, err
	}
	destination := filepath.Join(parent, "NeoRead Library")
	if err := assertSafeLibraryPath(destination, installation); err != nil {
		return false, err
	}
	if strings.Contains(destination, "?") {
		return false, fmt.Errorf("书库路径不能包含 ?，请选择其他位置。")
	}
	if _, err := os.Lstat(destination); err == nil {
		return false, fmt.Errorf("所选位置已有 NeoRead Library 文件夹，请选择其他位置。")
	}
	answer, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:  window,
		Type:    mygo.MessageQuestion,
		Message: "迁移书库并重启 NeoRead？",
		Detail:  "新位置：" + destination + "\nPDF、笔记、批注和阅读记录将一起复制。原书库保留。",
		Buttons: []string{"迁移并重启", "取消"},
	})
	if err != nil || answer.Button != 0 {
		return false, err
	}
	if server != nil {
		if err := server.stop(); err != nil {
			_ = server.stop()
		}
	}
	if err := migrateLibrary(source, destination, binary); err != nil {
		return false, err
	}
	if err := saveLibraryDirectory(userData, destination); err != nil {
		return false, err
	}
	mygo.App.Relaunch()
	return true, nil
}

func (d *Desktop) FocusWindow() {
	_, window, _ := d.current()
	if window == nil {
		go state.openMainWindow()
		return
	}
	window.Show()
	window.Focus()
}

func (d *Desktop) SetCitationVisible(ctx context.Context, visible bool) error {
	d.mu.Lock()
	citation := d.citation
	d.mu.Unlock()
	if citation == nil {
		return fmt.Errorf("Invalid sender")
	}
	return citation.setVisible(mygo.CallerWindow(ctx), visible)
}

func (d *Desktop) SetCitationSize(ctx context.Context, width, height float64) error {
	d.mu.Lock()
	citation := d.citation
	d.mu.Unlock()
	if citation == nil {
		return fmt.Errorf("Invalid sender")
	}
	return citation.setSize(mygo.CallerWindow(ctx), width, height)
}

func (d *Desktop) CitationReady(ctx context.Context) {
	d.mu.Lock()
	citation := d.citation
	d.mu.Unlock()
	if citation != nil {
		citation.ready(mygo.CallerWindow(ctx))
	}
}

func (d *Desktop) CompleteCitation(ctx context.Context, transaction, errorText string) error {
	d.mu.Lock()
	citation := d.citation
	d.mu.Unlock()
	if citation == nil {
		return fmt.Errorf("Invalid sender")
	}
	return citation.complete(mygo.CallerWindow(ctx), transaction, errorText)
}

func (d *Desktop) ProxySettings() (proxySettingsState, error) {
	d.mu.Lock()
	proxy := d.proxy
	d.mu.Unlock()
	if proxy == nil {
		return proxySettingsState{}, fmt.Errorf("代理设置不可用")
	}
	return proxy.state(), nil
}

func (d *Desktop) SaveProxySettings(settings proxySettings) (proxySettingsState, error) {
	d.mu.Lock()
	proxy := d.proxy
	d.mu.Unlock()
	if proxy == nil {
		return proxySettingsState{}, fmt.Errorf("代理设置不可用")
	}
	return proxy.save(settings)
}

func (d *Desktop) CheckProxy(settings proxySettings) (proxyCheckResult, error) {
	d.mu.Lock()
	proxy := d.proxy
	binary := d.binary
	d.mu.Unlock()
	if proxy == nil {
		return proxyCheckResult{}, fmt.Errorf("代理设置不可用")
	}
	return proxy.check(settings, binary), nil
}

func (d *Desktop) Restart() {
	mygo.App.Relaunch()
}

func (d *Desktop) CommandLine() (commandLineStatus, error) {
	d.mu.Lock()
	packaged := d.packaged
	cli := d.cli
	d.mu.Unlock()
	return readCommandLineStatus(packaged, macCommandLink, cli)
}

func (d *Desktop) SetCommandLine(installed bool) (commandLineStatus, error) {
	d.mu.Lock()
	packaged := d.packaged
	cli := d.cli
	d.mu.Unlock()
	return setCommandLineInstalled(packaged, macCommandLink, cli, installed)
}

func (d *Desktop) TakeLinks() []neoReadLinkTarget {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.linksClaimed = true
	links := d.pendingLinks
	d.pendingLinks = nil
	if links == nil {
		return []neoReadLinkTarget{}
	}
	return links
}

func (d *Desktop) queueLink(target neoReadLinkTarget) {
	d.mu.Lock()
	window := d.window
	claimed := d.linksClaimed
	if !claimed || window == nil {
		d.pendingLinks = append(d.pendingLinks, target)
		d.mu.Unlock()
		return
	}
	d.mu.Unlock()
	_ = openLinkEvent.Emit(window, target)
	window.Show()
	window.Focus()
}

func (d *Desktop) RecordDiagnostic(event map[string]any) {
	d.mu.Lock()
	logs := d.diagnostics
	d.mu.Unlock()
	if logs == nil {
		return
	}
	name, _ := event["event"].(string)
	detail, _ := event["detail"].(string)
	if name == "" {
		return
	}
	logs.record(name, detail)
}

func (d *Desktop) DiagnosticSettings(settings map[string]any) {
	d.RecordDiagnostic(map[string]any{"event": "diagnostics.settings", "detail": fmt.Sprint(settings["enabled"])})
}

func (d *Desktop) ExportDiagnostics() (bool, error) {
	d.mu.Lock()
	logs := d.diagnostics
	window := d.window
	library := d.library
	serverLogs := d.logs
	d.mu.Unlock()
	if logs == nil {
		return false, fmt.Errorf("无法导出诊断包")
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      window,
		Title:       "导出诊断包",
		DefaultPath: "NeoRead-diagnostics.zip",
		Filters:     []mygo.FileFilter{{Name: "诊断包", Extensions: []string{"zip"}}},
	})
	if err != nil || path == "" {
		return false, err
	}
	logs.record("diagnostics.export_start", "")
	if err := logs.exportZip(path, library, serverLogs); err != nil {
		logs.record("diagnostics.export_failed", err.Error())
		return false, fmt.Errorf("无法导出诊断包")
	}
	logs.record("diagnostics.export_finish", "")
	mygo.Shell.ShowItemInFolder(path)
	return true, nil
}

func (d *Desktop) SetDocumentTabActive(active bool) {
	d.mu.Lock()
	d.tabActive = active
	d.mu.Unlock()
	applyDocumentTabMenu(active)
}

func (d *Desktop) DocumentTabActive() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.tabActive
}

func (d *Desktop) CloseMenuAccelerator() string {
	if accel := currentCloseMenuAccelerator(); accel != "" || d.DocumentTabActive() {
		return accel
	}
	return closeMenuAccelerator(false)
}

func (d *Desktop) FindEndNoteLibraries(id string) (endnoteSearchResult, error) {
	if id == "" || len(id) > 100 {
		return endnoteSearchResult{}, fmt.Errorf("Invalid search")
	}
	d.mu.Lock()
	if d.endnoteCancel != nil {
		d.endnoteCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.endnoteCancel = cancel
	d.endnoteID = id
	d.mu.Unlock()
	home, _ := os.UserHomeDir()
	roots := []string{
		filepath.Join(home, "Documents"),
		filepath.Join(home, "Desktop"),
		filepath.Join(home, "Downloads"),
		filepath.Join(home, "Developer"),
	}
	result := discoverEndNote(ctx, roots)
	d.mu.Lock()
	if d.endnoteID == id {
		d.endnoteCancel = nil
		d.endnoteID = ""
	}
	d.mu.Unlock()
	return result, nil
}

func (d *Desktop) CancelEndNoteSearch(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.endnoteID == id && d.endnoteCancel != nil {
		d.endnoteCancel()
	}
}

func (d *Desktop) ChooseEndNoteLibrary(directory bool) (string, error) {
	_, window, _ := d.current()
	options := mygo.OpenDialogOptions{Parent: window, Title: "选择 EndNote 文献库"}
	if directory {
		options.Title = "选择 EndNote 文献库所在目录"
		options.Directory = true
	} else {
		options.Filters = []mygo.FileFilter{{Name: "EndNote 文献库", Extensions: []string{"enl", "enlp"}}}
	}
	paths, err := mygo.Dialog.Open(options)
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func (d *Desktop) ChooseChatWorkDirectory() (string, error) {
	_, window, _ := d.current()
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:            window,
		Title:             "选择工作目录",
		Directory:         true,
		CreateDirectories: true,
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func (d *Desktop) ChooseZoteroDirectory() (string, error) {
	_, window, _ := d.current()
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:    window,
		Title:     "选择 Zotero 目录",
		Directory: true,
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func (d *Desktop) CitePlugins() []citePluginStatus {
	d.mu.Lock()
	plugins := d.plugins
	d.mu.Unlock()
	home, _ := os.UserHomeDir()
	return readCitePluginStatus(home, plugins)
}

func (d *Desktop) AuthorizeWordPluginAccess() error {
	return fmt.Errorf("请先重新检测 Word 插件状态。")
}

func (d *Desktop) InstallCitePlugin(kind string) ([]citePluginStatus, error) {
	if kind != "word" && kind != "wps" {
		return nil, fmt.Errorf("Invalid plugin")
	}
	if kind == "wps" {
		return nil, fmt.Errorf("当前系统暂不支持 WPS 插件")
	}
	d.mu.Lock()
	plugins := d.plugins
	d.mu.Unlock()
	home, _ := os.UserHomeDir()
	if err := installWordCitePlugin(home, plugins); err != nil {
		return nil, err
	}
	return readCitePluginStatus(home, plugins), nil
}

func (d *Desktop) UninstallCitePlugin(kind string) ([]citePluginStatus, error) {
	if kind != "word" && kind != "wps" {
		return nil, fmt.Errorf("Invalid plugin")
	}
	d.mu.Lock()
	plugins := d.plugins
	d.mu.Unlock()
	home, _ := os.UserHomeDir()
	if kind == "word" {
		_ = uninstallWordCitePlugin(home)
	}
	return readCitePluginStatus(home, plugins), nil
}

func (d *Desktop) RememberChatFile(ids []string, path string) error {
	d.mu.Lock()
	store := d.chatFiles
	d.mu.Unlock()
	if store == nil {
		return nil
	}
	return store.remember(ids, path)
}

func (d *Desktop) RememberChatFileBytes(ids []string, name string, data []byte) error {
	d.mu.Lock()
	store := d.chatFiles
	userData := d.userData
	d.mu.Unlock()
	if store == nil {
		return nil
	}
	return store.rememberBytes(ids, name, data, filepath.Join(userData, "chat-files"))
}

func (d *Desktop) ChatFilesKnown(ids []string) []bool {
	d.mu.Lock()
	store := d.chatFiles
	d.mu.Unlock()
	if store == nil {
		return make([]bool, len(ids))
	}
	return store.known(ids)
}

func (d *Desktop) OpenChatFile(id string) error {
	d.mu.Lock()
	store := d.chatFiles
	d.mu.Unlock()
	if store == nil {
		return fmt.Errorf("这个附件没有记录本机文件位置，无法用系统软件打开。")
	}
	return store.open(id, mygo.Shell.OpenPath)
}

func (d *Desktop) OpenPaperAttachment(documentID, attachmentID string) (string, error) {
	server, _, _ := d.current()
	d.mu.Lock()
	userData := d.userData
	d.mu.Unlock()
	return openPaperAttachment(server, filepath.Join(userData, "paper-attachments"), documentID, attachmentID, mygo.Shell.OpenPath)
}

func (d *Desktop) CheckForUpdates() error {
	return fmt.Errorf("当前构建未配置更新通道")
}

func (d *Desktop) importOpened(paths []string) {
	server, _, _ := d.current()
	if server == nil || len(paths) == 0 {
		return
	}
	opened := openedFiles{Documents: []string{}, Large: []largePaper{}}
	d.mu.Lock()
	large := d.largePapers
	d.mu.Unlock()
	for _, path := range paths {
		result, err := server.importPaths([]string{path}, libraryForOpen(path), false, "", large)
		if err != nil {
			_, _ = mygo.Dialog.Message(mygo.MessageOptions{
				Type:    mygo.MessageError,
				Message: "导入失败",
				Detail:  err.Error(),
			})
			continue
		}
		opened.Documents = append(opened.Documents, result.Documents...)
		opened.Large = append(opened.Large, result.Large...)
	}
	if len(opened.Documents) == 0 && len(opened.Large) == 0 {
		return
	}
	d.queueOpened(opened)
	d.notifyLibrary()
}
