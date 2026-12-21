package nativeui

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"neoread.local/server/cmd/neoread-macos/nativeclient"
	"neoread.local/server/cmd/neoread-macos/pdfslot"
	"neoread.local/server/internal/neoread"
)

// Library modes supported by NeoRead (EPUB is intentionally dropped).
const (
	ModePapers = "papers"
	ModeBooks  = "books"
)

// Builtin sidebar views.
const (
	ViewAll          = "all"
	ViewRecent       = "recent"
	ViewFavorites    = "favorites"
	ViewUnclassified = "unclassified"
	ViewUnread       = "unread"
	ViewReading      = "reading"
	ViewDone         = "done"
	ViewGraph        = "graph"
	ViewTrash        = "trash"
)

// ProxyConfig mirrors NeoRead's desktop proxy configuration.
type ProxyConfig struct {
	Mode   string `json:"mode"` // system | manual | direct
	URL    string `json:"url,omitempty"`
	Bypass string `json:"bypass,omitempty"`
}

// LibraryInfo reports the active library directory and recovery warning.
type LibraryInfo struct {
	Current string
	Default string
	Warning string
}

// CLIStatus reports neoread CLI installation state.
type CLIStatus struct {
	Installed bool
	Path      string
	Detail    string
}

// CitePluginStatus reports Word / WPS citation plugin state.
type CitePluginStatus struct {
	WordInstalled bool
	WordDetail    string
	WPSInstalled  bool
	WPSDetail     string
}

// UpdateStatus reports mygo.Updater availability and progress.
type UpdateStatus struct {
	Supported bool
	Checking  bool
	Available bool
	Version   string
	Progress  float64
	Message   string
	Error     string
}

// DesktopHost abstracts OS/window operations so the native UI can run both in
// the real macOS MyGo app and headlessly in ui.NewTester tests.
type DesktopHost interface {
	OpenPDFDialog(multiple bool) ([]string, error)
	OpenFileDialog(title string, extensions []string) (string, error)
	OpenFolderDialog(title string) (string, error)
	SaveFileDialog(defaultName string, extension string) (string, error)
	RevealInFinder(path string) error
	OpenExternalURL(rawURL string) error
	SetAppearance(appearance string) error

	LibraryInfo() LibraryInfo
	ChooseExistingLibrary() (bool, error)
	MoveLibrary() (bool, error)
	ResetLibraryToDefault() (bool, error)

	GetProxy() ProxyConfig
	SetProxy(cfg ProxyConfig) error

	GetCLIStatus() CLIStatus
	InstallCLI() (CLIStatus, error)
	UninstallCLI() (CLIStatus, error)

	GetCitePlugins() CitePluginStatus
	InstallCitePlugin(target string) (CitePluginStatus, error)
	UninstallCitePlugin(target string) (CitePluginStatus, error)

	ExportDiagnosticsBundle() (string, error)
	CheckForUpdates() UpdateStatus
	InstallUpdate() error
	DocumentFilePath(doc neoread.Document) string
	DocumentCoverPath(doc neoread.Document) string
	RecordDiagnostic(level, event, detail string, extra map[string]any)
	Relaunch()
}

// SmartCategory defines a saved dynamic filter for the paper library.
type SmartCategory struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Query         string   `json:"query,omitempty"`
	Tags          []string `json:"tags,omitempty"`
	ReadingStatus string   `json:"readingStatus,omitempty"`
	FavoriteOnly  bool     `json:"favoriteOnly,omitempty"`
	Venue         string   `json:"venue,omitempty"`
	YearFrom      int      `json:"yearFrom,omitempty"`
	YearTo        int      `json:"yearTo,omitempty"`
}

// OpenTab represents an open PDF reading tab in the reading workspace.
type OpenTab struct {
	DocID string
	Title string
}

// FlushResult summarizes the pre-close save of dirty notes & reading progress.
type FlushResult struct {
	Err               error
	NoteSaveDiscarded bool
}

type deepLinkRequest struct {
	DocID        string
	Page         int
	AnnotationID string
}

// DefaultShortcuts returns the built-in shortcut accelerator map.
func DefaultShortcuts() map[string]string {
	return map[string]string{
		"quickFind":     (ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyK}).Accelerator(),
		"openSettings":  (ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyComma}).Accelerator(),
		"toggleSidebar": (ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyB}).Accelerator(),
		"closeTab":      (ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyW}).Accelerator(),
		"saveNote":      (ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyS}).Accelerator(),
	}
}

// AppStore holds the reactive state for the entire native macOS main window.
type AppStore struct {
	Client   *nativeclient.Client
	Host     DesktopHost
	PDFSlot  pdfslot.Provider
	Recovery bool

	// Core reactive state
	Lang        *ui.Signal[string]
	Appearance  *ui.Signal[string] // system | light | sepia | dark
	LibraryMode *ui.Signal[string] // papers | books
	ActiveNav   *ui.Signal[string] // ViewAll | ViewTrash | "folder:..." | "tag:..." | "board:..." | "smart:..."
	SearchQuery *ui.Signal[string]

	// Layout signals
	SidebarCollapsed *ui.Signal[bool]
	SidebarWidth     *ui.Signal[float32]
	InspectorOpen    *ui.Signal[bool]
	InspectorWidth   *ui.Signal[float32]

	// Domain collections (PDF-only; EPUB documents are filtered out)
	Docs          *ui.Signal[[]neoread.Document]
	Trash         *ui.Signal[[]neoread.Document]
	TagBoards     *ui.Signal[[]neoread.TagBoard]
	Processing    *ui.Signal[map[string]nativeclient.ProcessingItem]
	SmartCats     *ui.Signal[[]SmartCategory]
	CustomFolds   *ui.Signal[[]string]
	CrossrefEmail *ui.Signal[string]
	Shortcuts     *ui.Signal[map[string]string]
	Settings      *ui.Signal[map[string]any]
	AIConfig      *ui.Signal[neoread.AIConfig]
	Providers     *ui.Signal[[]nativeclient.ProviderStatus]
	OCRStatus     *ui.Signal[nativeclient.OCRStatus]
	GPUStatus     *ui.Signal[nativeclient.GPUStatus]
	JournalCfg    *ui.Signal[nativeclient.JournalRankConfig]
	Connector     *ui.Signal[nativeclient.ConnectorStatus]
	Loading       *ui.Signal[bool]
	LastError     *ui.Signal[string]

	// Selection & detail state
	SelectedDocID *ui.Signal[string]
	SelectedIDs   *ui.Set[string]
	ActiveTag     *ui.Signal[string]
	StatusFilter  *ui.Signal[string] // "" | unread | reading | done
	SortColumn    *ui.Signal[string]
	SortDesc      *ui.Signal[bool]

	// Reading workspace tabs
	OpenTabs          *ui.Signal[[]OpenTab]
	ActiveTab         *ui.Signal[int] // -1 = library view, >=0 = index in OpenTabs
	ShowReader        *ui.Signal[bool]
	ReaderFocus       *ui.Signal[string] // docID currently displayed in reader
	PendingPage       *ui.Signal[int]
	PendingAnnotation *ui.Signal[string]

	// Overlays & modals
	SettingsOpen    *ui.Signal[bool]
	SettingsSection *ui.Signal[string]
	QuickFindOpen   *ui.Signal[bool]
	ActiveDialog    *ui.Signal[string]
	DialogDocID     *ui.Signal[string]
	DialogBoardID   *ui.Signal[string]
	FigurePreview   *ui.Signal[FigurePreviewState]
	StatusBanner    *ui.Signal[string]

	// Post callback for safely marshalling background goroutine updates to the UI thread
	mu          sync.Mutex
	post        func(func())
	dirtyNotes  map[string]string
	dirtyLocs   map[string]pdfslot.Location
	dirtyPcts   map[string]float64
	controllers map[string]pdfslot.Controller
	toastFn     func(title string, isErr bool)
	loadedOnce  bool
	pendingLink *deepLinkRequest
}

// NewAppStore constructs an AppStore with sensible defaults and empty collections.
func NewAppStore(client *nativeclient.Client, host DesktopHost, slot pdfslot.Provider, recovery bool) *AppStore {
	if slot == nil {
		slot = pdfslot.PlaceholderProvider{DefaultPages: 12}
	}
	return &AppStore{
		Client:   client,
		Host:     host,
		PDFSlot:  slot,
		Recovery: recovery,

		Lang:        ui.NewSignal("zh"),
		Appearance:  ui.NewSignal("system"),
		LibraryMode: ui.NewSignal(ModePapers),
		ActiveNav:   ui.NewSignal(ViewAll),
		SearchQuery: ui.NewSignal(""),

		SidebarCollapsed: ui.NewSignal(false),
		SidebarWidth:     ui.NewSignal[float32](236),
		InspectorOpen:    ui.NewSignal(true),
		InspectorWidth:   ui.NewSignal[float32](340),

		Docs:          ui.NewSignalFunc([]neoread.Document{}, nil),
		Trash:         ui.NewSignalFunc([]neoread.Document{}, nil),
		TagBoards:     ui.NewSignalFunc([]neoread.TagBoard{}, nil),
		Processing:    ui.NewSignalFunc(map[string]nativeclient.ProcessingItem{}, nil),
		SmartCats:     ui.NewSignalFunc([]SmartCategory{}, nil),
		CustomFolds:   ui.NewSignalFunc([]string{}, nil),
		CrossrefEmail: ui.NewSignal(""),
		Shortcuts:     ui.NewSignalFunc(DefaultShortcuts(), nil),
		Settings:      ui.NewSignalFunc(map[string]any{}, nil),
		AIConfig:      ui.NewSignalFunc(neoread.AIConfig{}, nil),
		Providers:     ui.NewSignalFunc([]nativeclient.ProviderStatus{}, nil),
		OCRStatus:     ui.NewSignal(nativeclient.OCRStatus{}),
		GPUStatus:     ui.NewSignal(nativeclient.GPUStatus{}),
		JournalCfg:    ui.NewSignalFunc(nativeclient.JournalRankConfig{FilterMode: "include", Selected: []string{}}, nil),
		Connector:     ui.NewSignal(nativeclient.ConnectorStatus{}),
		Loading:       ui.NewSignal(false),
		LastError:     ui.NewSignal(""),

		SelectedDocID: ui.NewSignal(""),
		SelectedIDs:   ui.NewSet[string](),
		ActiveTag:     ui.NewSignal(""),
		StatusFilter:  ui.NewSignal(""),
		SortColumn:    ui.NewSignal("createdAt"),
		SortDesc:      ui.NewSignal(true),

		OpenTabs:          ui.NewSignalFunc([]OpenTab{}, nil),
		ActiveTab:         ui.NewSignal(-1),
		ShowReader:        ui.NewSignal(false),
		ReaderFocus:       ui.NewSignal(""),
		PendingPage:       ui.NewSignal(0),
		PendingAnnotation: ui.NewSignal(""),

		SettingsOpen:    ui.NewSignal(false),
		SettingsSection: ui.NewSignal("general"),
		QuickFindOpen:   ui.NewSignal(false),
		ActiveDialog:    ui.NewSignal(""),
		DialogDocID:     ui.NewSignal(""),
		DialogBoardID:   ui.NewSignal(""),
		FigurePreview:   ui.NewSignalFunc(FigurePreviewState{}, nil),
		StatusBanner:    ui.NewSignal(""),

		dirtyNotes:  map[string]string{},
		dirtyLocs:   map[string]pdfslot.Location{},
		dirtyPcts:   map[string]float64{},
		controllers: map[string]pdfslot.Controller{},
	}
}

// LogDiagnostic emits a safe structured diagnostic event via both DesktopHost and slog.
func (a *AppStore) LogDiagnostic(level, event, detail string, extra map[string]any) {
	if a.Host != nil {
		a.Host.RecordDiagnostic(level, event, detail, extra)
	}
	attrs := make([]any, 0, len(extra)*2+2)
	if detail != "" {
		attrs = append(attrs, "detail", detail)
	}
	for k, v := range extra {
		attrs = append(attrs, k, v)
	}
	switch level {
	case "error":
		slog.Error(event, attrs...)
	case "warn":
		slog.Warn(event, attrs...)
	default:
		slog.Info(event, attrs...)
	}
}

// BindUI attaches the active window's UI thread dispatcher and toast sink.
// Must be called from inside the view function.
func (a *AppStore) BindUI(c *ui.Context) {
	a.mu.Lock()
	a.post = c.Post
	a.toastFn = func(title string, isErr bool) {
		t := ui.Toast{Title: title}
		if isErr {
			t.Type = "error"
		}
		c.AddToast(t)
	}
	a.mu.Unlock()
}

// PostUI runs fn on the UI thread if bound, or synchronously in headless unit tests.
func (a *AppStore) PostUI(fn func()) {
	a.mu.Lock()
	post := a.post
	a.mu.Unlock()
	if post != nil {
		post(fn)
		return
	}
	fn()
}

// Notify shows a non-blocking toast notification on the UI thread.
func (a *AppStore) Notify(msg string, isErr bool) {
	a.PostUI(func() {
		a.mu.Lock()
		fn := a.toastFn
		a.mu.Unlock()
		if fn != nil {
			fn(msg, isErr)
		}
	})
}

// FilterPDFDocuments drops non-PDF documents (EPUB is intentionally abandoned).
func FilterPDFDocuments(docs []neoread.Document) []neoread.Document {
	out := make([]neoread.Document, 0, len(docs))
	for _, d := range docs {
		if strings.EqualFold(d.Type, "pdf") {
			out = append(out, d)
		}
	}
	return out
}

func (a *AppStore) loadAllTrash(ctx context.Context) []neoread.Document {
	var all []neoread.Document
	for _, lib := range []string{ModePapers, ModeBooks} {
		items, err := a.Client.ListTrash(ctx, lib)
		if err != nil {
			a.LogDiagnostic("warn", "native.trash.list_failed", "", map[string]any{"library": lib})
			continue
		}
		all = append(all, FilterPDFDocuments(items)...)
	}
	return all
}

// RefreshAll loads documents, trash, tag boards, processing status, settings, preferences, and system status.
func (a *AppStore) RefreshAll(ctx context.Context) error {
	if a.Client == nil || a.Recovery {
		return nil
	}
	started := time.Now()
	a.PostUI(func() { a.Loading.Set(true) })
	defer a.PostUI(func() { a.Loading.Set(false) })

	docs, err := a.Client.ListDocuments(ctx)
	if err != nil {
		a.LogDiagnostic("error", "native.library.refresh_failed", "", map[string]any{"durationMs": time.Since(started).Milliseconds()})
		a.PostUI(func() { a.LastError.Set(err.Error()) })
		return err
	}
	pdfDocs := FilterPDFDocuments(docs)
	pdfTrash := a.loadAllTrash(ctx)

	boards, _ := a.Client.ListTagBoards(ctx)
	procList, _ := a.Client.ListProcessing(ctx)
	procMap := make(map[string]nativeclient.ProcessingItem, len(procList))
	for _, item := range procList {
		procMap[item.DocumentID] = item
	}

	settings, _ := a.Client.GetSettings(ctx)
	aiCfg, _ := a.Client.GetAIConfig(ctx)
	providers, _ := a.Client.ListProviders(ctx)
	ocr, _ := a.Client.GetOCR(ctx)
	gpu, _ := a.Client.GetGPU(ctx)
	jrank, _ := a.Client.GetJournalRankConfig(ctx)
	conn, _ := a.Client.GetConnectorStatus(ctx)

	var smartCats []SmartCategory
	var customFolds []string
	var crossrefEmail string
	if prefs, err := a.Client.GetPreferences(ctx, "library"); err == nil && prefs != nil {
		if email, ok := prefs["crossrefEmail"].(string); ok {
			crossrefEmail = email
		}
		// Match internal/neoread/libraries.go: papers.smartCategories & papers.folders.
		if papersObj, ok := prefs["papers"].(map[string]any); ok {
			if raw, ok := papersObj["smartCategories"]; ok {
				if b, err := json.Marshal(raw); err == nil {
					_ = json.Unmarshal(b, &smartCats)
				}
			}
			if raw, ok := papersObj["folders"]; ok {
				if b, err := json.Marshal(raw); err == nil {
					_ = json.Unmarshal(b, &customFolds)
				}
			}
		}
		// Fallback for legacy flat keys if nested keys absent.
		if len(smartCats) == 0 {
			if raw, ok := prefs["smartCategories"]; ok {
				if b, err := json.Marshal(raw); err == nil {
					_ = json.Unmarshal(b, &smartCats)
				}
			}
		}
		if len(customFolds) == 0 {
			if raw, ok := prefs["paperFolders"]; ok {
				if b, err := json.Marshal(raw); err == nil {
					_ = json.Unmarshal(b, &customFolds)
				}
			}
		}
	}

	shortcuts := DefaultShortcuts()
	if scPrefs, err := a.Client.GetPreferences(ctx, "shortcuts"); err == nil && scPrefs != nil {
		for k, v := range scPrefs {
			if str, ok := v.(string); ok {
				shortcuts[k] = str
			}
		}
	}

	a.PostUI(func() {
		a.Docs.Set(pdfDocs)
		a.Trash.Set(pdfTrash)
		a.TagBoards.Set(boards)
		a.Processing.Set(procMap)
		if smartCats != nil {
			a.SmartCats.Set(smartCats)
		}
		if customFolds != nil {
			a.CustomFolds.Set(customFolds)
		}
		a.CrossrefEmail.Set(crossrefEmail)
		a.Shortcuts.Set(shortcuts)
		if settings != nil {
			a.Settings.Set(settings)
			if lang, ok := settings["language"].(string); ok && (lang == "zh" || lang == "en") {
				a.Lang.Set(lang)
			}
			if app, ok := settings["appearance"].(string); ok && app != "" {
				a.Appearance.Set(app)
			}
			if mode, ok := settings["libraryMode"].(string); ok && (mode == ModePapers || mode == ModeBooks) {
				a.LibraryMode.Set(mode)
			}
		}
		a.AIConfig.Set(aiCfg)
		a.Providers.Set(providers)
		a.OCRStatus.Set(ocr)
		a.GPUStatus.Set(gpu)
		a.JournalCfg.Set(jrank)
		a.Connector.Set(conn)
		a.LastError.Set("")

		a.mu.Lock()
		a.loadedOnce = true
		deferred := a.pendingLink
		a.pendingLink = nil
		a.mu.Unlock()
		if deferred != nil {
			a.applyDeepLinkOnUI(*deferred)
		}
	})
	a.LogDiagnostic("info", "native.library.refresh_finish", "", map[string]any{
		"documents":  len(pdfDocs),
		"trash":      len(pdfTrash),
		"durationMs": time.Since(started).Milliseconds(),
	})
	return nil
}

// RefreshLibrary reloads documents, trash, boards, and processing status.
func (a *AppStore) RefreshLibrary(ctx context.Context) error {
	if a.Client == nil || a.Recovery {
		return nil
	}
	docs, err := a.Client.ListDocuments(ctx)
	if err != nil {
		return err
	}
	trash := a.loadAllTrash(ctx)
	boards, _ := a.Client.ListTagBoards(ctx)
	procList, _ := a.Client.ListProcessing(ctx)
	procMap := make(map[string]nativeclient.ProcessingItem, len(procList))
	for _, item := range procList {
		procMap[item.DocumentID] = item
	}
	a.PostUI(func() {
		a.Docs.Set(FilterPDFDocuments(docs))
		a.Trash.Set(trash)
		a.TagBoards.Set(boards)
		a.Processing.Set(procMap)
	})
	return nil
}

// DocumentByID returns a document by ID from the current store snapshot.
func (a *AppStore) DocumentByID(id string) (neoread.Document, bool) {
	for _, d := range a.Docs.Peek() {
		if d.ID == id {
			return d, true
		}
	}
	return neoread.Document{}, false
}

// OpenDocument opens a PDF document in a tab (reusing existing tab if already open)
// and switches the main view into the reading workspace.
func (a *AppStore) OpenDocument(doc neoread.Document) {
	if !strings.EqualFold(doc.Type, "pdf") {
		a.Notify(tr(a.Lang.Peek(), "原生端仅支持 PDF 文档", "Only PDF documents are supported"), true)
		return
	}
	tabs := slices.Clone(a.OpenTabs.Peek())
	for i, tab := range tabs {
		if tab.DocID == doc.ID {
			a.ActiveTab.Set(i)
			a.ReaderFocus.Set(doc.ID)
			a.ShowReader.Set(true)
			return
		}
	}
	title := strings.TrimSpace(doc.Title)
	if title == "" {
		title = tr(a.Lang.Peek(), "未命名 PDF", "Untitled PDF")
	}
	tabs = append(tabs, OpenTab{DocID: doc.ID, Title: title})
	a.OpenTabs.Set(tabs)
	a.ActiveTab.Set(len(tabs) - 1)
	a.ReaderFocus.Set(doc.ID)
	a.ShowReader.Set(true)
}

// CloseTab closes the reading tab at index idx, flushing any pending note/progress first.
func (a *AppStore) CloseTab(idx int) {
	tabs := slices.Clone(a.OpenTabs.Peek())
	if idx < 0 || idx >= len(tabs) {
		return
	}
	docID := tabs[idx].DocID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = a.FlushDocument(ctx, docID)
	}()

	tabs = slices.Delete(tabs, idx, idx+1)
	a.OpenTabs.Set(tabs)
	if len(tabs) == 0 {
		a.ActiveTab.Set(-1)
		a.ReaderFocus.Set("")
		a.ShowReader.Set(false)
		return
	}
	next := idx
	if next >= len(tabs) {
		next = len(tabs) - 1
	}
	a.ActiveTab.Set(next)
	a.ReaderFocus.Set(tabs[next].DocID)
}

// ReturnToLibrary switches back from the reading workspace to the library view
// while keeping open tabs alive.
func (a *AppStore) ReturnToLibrary() {
	a.ShowReader.Set(false)
}

// MarkNoteDirty records unsaved note text for docID so close-flush persists it.
func (a *AppStore) MarkNoteDirty(docID, body string) {
	a.mu.Lock()
	a.dirtyNotes[docID] = body
	a.mu.Unlock()
}

// ClearNoteDirty marks docID's note as cleanly saved.
func (a *AppStore) ClearNoteDirty(docID string) {
	a.mu.Lock()
	delete(a.dirtyNotes, docID)
	a.mu.Unlock()
}

// MarkProgressDirty records reading location & percentage for close-flush.
func (a *AppStore) MarkProgressDirty(docID string, loc pdfslot.Location, pct float64) {
	a.mu.Lock()
	a.dirtyLocs[docID] = loc
	a.dirtyPcts[docID] = pct
	a.mu.Unlock()
}

// RegisterController remembers an active PDF controller for docID.
func (a *AppStore) RegisterController(docID string, ctrl pdfslot.Controller) {
	a.mu.Lock()
	a.controllers[docID] = ctrl
	a.mu.Unlock()
}

// UnregisterController removes a closed PDF controller.
func (a *AppStore) UnregisterController(docID string, ctrl pdfslot.Controller) {
	a.mu.Lock()
	if a.controllers[docID] == ctrl {
		delete(a.controllers, docID)
	}
	a.mu.Unlock()
}

// ActiveController returns the mounted PDF controller for docID, if any.
func (a *AppStore) ActiveController(docID string) pdfslot.Controller {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.controllers[docID]
}

// EncodePDFLocation encodes a pdfslot.Location into NeoRead's persisted PDF Location JSON.
func EncodePDFLocation(loc pdfslot.Location) json.RawMessage {
	page := loc.Page
	if page < 1 {
		page = 1
	}
	payload := map[string]any{
		"type": "pdf",
		"page": page,
	}
	if loc.HasXY {
		payload["x"] = loc.X
		payload["y"] = loc.Y
	}
	if loc.Quote != "" {
		payload["quote"] = loc.Quote
	}
	if len(loc.Rects) > 0 {
		payload["rects"] = loc.Rects
	}
	b, _ := json.Marshal(payload)
	return json.RawMessage(b)
}

// DecodePDFLocation decodes NeoRead's persisted PDF Location JSON into pdfslot.Location.
// FigurePreviewState carries a vector-rendered figure crop for the native preview dialog.
type FigurePreviewState struct {
	Title      string
	Caption    string
	Page       int
	ImageBytes []byte
}

// DecodeAnnotationCard decodes NeoRead's annotation card JSON ({w, h, page: {x, y}})
// into pdfslot.AnnotationCard.
func DecodeAnnotationCard(raw json.RawMessage) pdfslot.AnnotationCard {
	if len(raw) == 0 {
		return pdfslot.AnnotationCard{}
	}
	var parsed struct {
		W    *float64 `json:"w"`
		H    *float64 `json:"h"`
		Page *struct {
			X *float64 `json:"x"`
			Y *float64 `json:"y"`
		} `json:"page"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		return pdfslot.AnnotationCard{}
	}
	var out pdfslot.AnnotationCard
	if parsed.Page != nil && parsed.Page.X != nil && parsed.Page.Y != nil {
		out.HasPageOffset = true
		out.PageX = *parsed.Page.X
		out.PageY = *parsed.Page.Y
	}
	if parsed.W != nil && parsed.H != nil && *parsed.W > 0 && *parsed.H > 0 {
		out.Width = *parsed.W
		out.Height = *parsed.H
	}
	return out
}

// EncodeAnnotationCard converts pdfslot.AnnotationCard into the strict schema
// expected by PATCH /api/documents/{id}/annotations/{annId} (parseAnnotationCard).
func EncodeAnnotationCard(card pdfslot.AnnotationCard) map[string]any {
	out := map[string]any{}
	if card.HasPageOffset {
		out["page"] = map[string]any{
			"x": card.PageX,
			"y": card.PageY,
		}
	}
	if card.Width > 0 && card.Height > 0 {
		out["w"] = card.Width
		out["h"] = card.Height
	}
	return out
}

func DecodePDFLocation(raw json.RawMessage) pdfslot.Location {
	var parsed struct {
		Page  int            `json:"page"`
		X     *float64       `json:"x"`
		Y     *float64       `json:"y"`
		Quote string         `json:"quote"`
		Rects []pdfslot.Rect `json:"rects"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &parsed) != nil || parsed.Page < 1 {
		return pdfslot.Location{Page: 1}
	}
	loc := pdfslot.Location{
		Page:  parsed.Page,
		Quote: parsed.Quote,
		Rects: parsed.Rects,
	}
	if parsed.X != nil && parsed.Y != nil {
		loc.HasXY = true
		loc.X = *parsed.X
		loc.Y = *parsed.Y
	}
	return loc
}

// FlushDocument saves any unsaved note or reading progress for a single document.
func (a *AppStore) FlushDocument(ctx context.Context, docID string) FlushResult {
	if a.Client == nil {
		return FlushResult{}
	}
	started := time.Now()
	a.mu.Lock()
	noteBody, hasNote := a.dirtyNotes[docID]
	loc, hasLoc := a.dirtyLocs[docID]
	pct := a.dirtyPcts[docID]
	a.mu.Unlock()

	var result FlushResult
	if hasNote {
		if _, err := a.Client.SaveNote(ctx, docID, noteBody); err != nil {
			result.Err = err
			result.NoteSaveDiscarded = true
			a.LogDiagnostic("error", "native.flush.note_failed", "", map[string]any{"documentId": docID, "durationMs": time.Since(started).Milliseconds()})
		} else {
			a.mu.Lock()
			if a.dirtyNotes[docID] == noteBody {
				delete(a.dirtyNotes, docID)
			}
			a.mu.Unlock()
		}
	}
	if hasLoc {
		patch := map[string]any{
			"progress":   EncodePDFLocation(loc),
			"percentage": pct,
		}
		if _, err := a.Client.UpdateDocument(ctx, docID, patch); err != nil {
			if result.Err == nil {
				result.Err = err
			}
			a.LogDiagnostic("error", "native.flush.progress_failed", "", map[string]any{"documentId": docID, "durationMs": time.Since(started).Milliseconds()})
		} else {
			a.mu.Lock()
			delete(a.dirtyLocs, docID)
			delete(a.dirtyPcts, docID)
			a.mu.Unlock()
		}
	}
	if (hasNote || hasLoc) && result.Err == nil {
		a.LogDiagnostic("info", "native.flush.finish", "", map[string]any{"documentId": docID, "durationMs": time.Since(started).Milliseconds()})
	}
	return result
}

// FlushPending flushes every dirty note and reading progress before window close or quit.
func (a *AppStore) FlushPending(ctx context.Context) FlushResult {
	a.mu.Lock()
	ids := map[string]struct{}{}
	for id := range a.dirtyNotes {
		ids[id] = struct{}{}
	}
	for id := range a.dirtyLocs {
		ids[id] = struct{}{}
	}
	a.mu.Unlock()

	var merged FlushResult
	for id := range ids {
		res := a.FlushDocument(ctx, id)
		if res.Err != nil && merged.Err == nil {
			merged.Err = res.Err
		}
		if res.NoteSaveDiscarded {
			merged.NoteSaveDiscarded = true
		}
	}
	return merged
}

// ImportPaths imports local PDF files into the active library mode and refreshes.
func (a *AppStore) ImportPaths(ctx context.Context, paths []string, folder string) (int, error) {
	if a.Client == nil {
		return 0, fmt.Errorf("本地服务未就绪")
	}
	started := time.Now()
	mode := a.LibraryMode.Peek()
	imported := 0
	var firstErr error
	for _, p := range paths {
		if !strings.EqualFold(filepath.Ext(p), ".pdf") {
			continue
		}
		if _, err := a.Client.ImportPDFFile(ctx, p, mode, folder, false); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		imported++
	}
	if imported > 0 {
		_ = a.RefreshLibrary(ctx)
	}
	a.LogDiagnostic("info", "native.import.finish", "", map[string]any{
		"library":    mode,
		"imported":   imported,
		"failed":     firstErr != nil,
		"durationMs": time.Since(started).Milliseconds(),
	})
	return imported, firstErr
}

// OpenFilesFromOS imports PDFs handed to the app via Finder / Dock / drag-drop.
func (a *AppStore) OpenFilesFromOS(ctx context.Context, paths []string) {
	if len(paths) == 0 || a.Client == nil {
		return
	}
	mode := a.LibraryMode.Peek()
	var opened *neoread.Document
	for _, p := range paths {
		if !strings.EqualFold(filepath.Ext(p), ".pdf") {
			continue
		}
		doc, err := a.Client.ImportPDFFile(ctx, p, mode, "", false)
		if err == nil {
			d := doc
			opened = &d
		}
	}
	_ = a.RefreshLibrary(ctx)
	if opened != nil {
		doc := *opened
		a.PostUI(func() {
			a.OpenDocument(doc)
		})
	}
}

// HandleDeepLink handles neoread:// links (open document / page / annotation).
// If the library has not completed initial hydration yet, the link is deferred
// and automatically applied as soon as RefreshAll finishes.
func (a *AppStore) HandleDeepLink(docID string, page int, annotationID string) {
	req := deepLinkRequest{DocID: docID, Page: page, AnnotationID: annotationID}
	a.PostUI(func() {
		a.mu.Lock()
		loaded := a.loadedOnce
		if !loaded && a.Client != nil {
			a.pendingLink = &req
			a.mu.Unlock()
			a.LogDiagnostic("info", "native.deeplink.deferred", "", map[string]any{"documentId": docID, "page": page, "hasAnnotation": annotationID != ""})
			return
		}
		a.mu.Unlock()
		a.applyDeepLinkOnUI(req)
	})
}

func (a *AppStore) applyDeepLinkOnUI(req deepLinkRequest) {
	doc, ok := a.DocumentByID(req.DocID)
	if !ok {
		a.LogDiagnostic("warn", "native.deeplink.not_found", "", map[string]any{"documentId": req.DocID})
		a.Notify(tr(a.Lang.Peek(), "未找到目标文档", "Target document not found"), true)
		return
	}
	a.PendingPage.Set(req.Page)
	a.PendingAnnotation.Set(req.AnnotationID)
	a.OpenDocument(doc)
	if ctrl := a.ActiveController(req.DocID); ctrl != nil {
		if req.Page > 0 {
			_ = ctrl.GoTo(pdfslot.Location{Page: req.Page})
		}
	}
	a.LogDiagnostic("info", "native.deeplink.handled", "", map[string]any{"documentId": req.DocID, "page": req.Page, "hasAnnotation": req.AnnotationID != ""})
}

// SaveLibraryPreferences safely merges custom paper folders and smart categories
// into preferences:library under papers.{folders,smartCategories} without
// overwriting unrelated keys such as crossrefEmail.
func (a *AppStore) SaveLibraryPreferences(ctx context.Context) error {
	if a.Client == nil {
		return nil
	}
	folders := slices.Clone(a.CustomFolds.Peek())
	smarts := slices.Clone(a.SmartCats.Peek())
	_, err := a.Client.PatchPreferences(ctx, "library", func(m map[string]any) {
		papersObj, ok := m["papers"].(map[string]any)
		if !ok || papersObj == nil {
			papersObj = map[string]any{}
		}
		papersObj["folders"] = folders
		papersObj["smartCategories"] = smarts
		m["papers"] = papersObj
	})
	if err != nil {
		a.LogDiagnostic("error", "native.preferences.save_failed", "", map[string]any{"key": "library"})
	}
	return err
}

// SaveCrossrefEmail safely merges crossrefEmail into preferences:library.
func (a *AppStore) SaveCrossrefEmail(ctx context.Context, email string) error {
	email = strings.TrimSpace(email)
	if a.Client == nil {
		a.PostUI(func() { a.CrossrefEmail.Set(email) })
		return nil
	}
	_, err := a.Client.PatchPreferences(ctx, "library", func(m map[string]any) {
		m["crossrefEmail"] = email
	})
	if err == nil {
		a.PostUI(func() { a.CrossrefEmail.Set(email) })
	}
	return err
}

// MatchesDocumentFilter returns whether doc belongs to the active library mode,
// sidebar navigation target, search query, active tag, and status filter.
func (a *AppStore) MatchesDocumentFilter(doc neoread.Document, mode, nav, query, activeTag, statusFilter string) bool {
	if !strings.EqualFold(doc.Type, "pdf") {
		return false
	}
	docLib := doc.Library
	if docLib == "" {
		docLib = ModeBooks
	}
	if mode != "" && docLib != mode {
		return false
	}

	switch {
	case nav == "" || nav == ViewAll || nav == ViewGraph:
	case nav == ViewRecent:
		if doc.LastOpenedAt == "" {
			return false
		}
	case nav == ViewFavorites:
		if !doc.Favorite {
			return false
		}
	case nav == ViewUnclassified:
		if mode == ModePapers {
			if len(doc.Folders) > 0 {
				return false
			}
		} else if strings.TrimSpace(doc.Category) != "" {
			return false
		}
	case nav == ViewUnread:
		if doc.ReadingStatus != "" && doc.ReadingStatus != "unread" {
			return false
		}
	case nav == ViewReading:
		if doc.ReadingStatus != "reading" {
			return false
		}
	case nav == ViewDone:
		if doc.ReadingStatus != "done" {
			return false
		}
	case strings.HasPrefix(nav, "folder:"):
		target := strings.TrimPrefix(nav, "folder:")
		if !hasFolderOrDescendant(doc.Folders, target) {
			return false
		}
	case strings.HasPrefix(nav, "tag:"):
		target := strings.TrimPrefix(nav, "tag:")
		if !containsFold(doc.Tags, target) {
			return false
		}
	case strings.HasPrefix(nav, "board:"):
		boardID := strings.TrimPrefix(nav, "board:")
		if !a.matchesBoard(doc, boardID) {
			return false
		}
	case strings.HasPrefix(nav, "smart:"):
		smartID := strings.TrimPrefix(nav, "smart:")
		if !a.matchesSmartCategory(doc, smartID) {
			return false
		}
	}

	if activeTag != "" && !containsFold(doc.Tags, activeTag) {
		return false
	}
	if statusFilter != "" {
		rs := doc.ReadingStatus
		if rs == "" {
			rs = "unread"
		}
		if rs != statusFilter {
			return false
		}
	}
	if q := strings.ToLower(strings.TrimSpace(query)); q != "" {
		haystack := strings.ToLower(strings.Join([]string{
			doc.Title,
			doc.Author,
			doc.Metadata.Venue,
			doc.Metadata.DOI,
			doc.Metadata.Abstract,
			strings.Join(doc.Tags, " "),
			strings.Join(doc.Folders, " "),
		}, " "))
		if !strings.Contains(haystack, q) {
			return false
		}
	}
	return true
}

func (a *AppStore) matchesBoard(doc neoread.Document, boardID string) bool {
	for _, b := range a.TagBoards.Peek() {
		if b.ID != boardID {
			continue
		}
		if len(b.Tags) == 0 {
			return true
		}
		if b.Match == "all" {
			for _, t := range b.Tags {
				if !containsFold(doc.Tags, t) {
					return false
				}
			}
			return true
		}
		for _, t := range b.Tags {
			if containsFold(doc.Tags, t) {
				return true
			}
		}
		return false
	}
	return false
}

func (a *AppStore) matchesSmartCategory(doc neoread.Document, smartID string) bool {
	for _, sc := range a.SmartCats.Peek() {
		if sc.ID != smartID {
			continue
		}
		if sc.FavoriteOnly && !doc.Favorite {
			return false
		}
		if sc.ReadingStatus != "" {
			rs := doc.ReadingStatus
			if rs == "" {
				rs = "unread"
			}
			if rs != sc.ReadingStatus {
				return false
			}
		}
		if sc.Venue != "" && !strings.Contains(strings.ToLower(doc.Metadata.Venue), strings.ToLower(sc.Venue)) {
			return false
		}
		year := DocumentYear(doc)
		if sc.YearFrom > 0 && year < sc.YearFrom {
			return false
		}
		if sc.YearTo > 0 && (year == 0 || year > sc.YearTo) {
			return false
		}
		for _, t := range sc.Tags {
			if !containsFold(doc.Tags, t) {
				return false
			}
		}
		if q := strings.ToLower(strings.TrimSpace(sc.Query)); q != "" {
			hay := strings.ToLower(doc.Title + " " + doc.Author + " " + doc.Metadata.Abstract)
			if !strings.Contains(hay, q) {
				return false
			}
		}
		return true
	}
	return false
}

func hasFolderOrDescendant(folders []string, target string) bool {
	prefix := target + "/"
	for _, f := range folders {
		if f == target || strings.HasPrefix(f, prefix) {
			return true
		}
	}
	return false
}

// DocumentYear extracts the 4-digit publication year from PaperMetadata.Date.
func DocumentYear(doc neoread.Document) int {
	d := strings.TrimSpace(doc.Metadata.Date)
	if len(d) < 4 {
		return 0
	}
	y, err := strconv.Atoi(d[:4])
	if err != nil {
		return 0
	}
	return y
}

func containsFold(items []string, target string) bool {
	for _, item := range items {
		if strings.EqualFold(item, target) {
			return true
		}
	}
	return false
}
