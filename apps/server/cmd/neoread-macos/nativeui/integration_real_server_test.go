package nativeui

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"neoread.local/server/cmd/neoread-macos/nativeclient"
	"neoread.local/server/internal/neoread"
)

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(msg)
}

func TestRealServerSettingsAndPreferencesNeverOverwriteUnrelatedKeys(t *testing.T) {
	st, err := neoread.OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.DB.Close()

	srv := neoread.NewServer(st, "", "")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	client := nativeclient.New(ts.URL, srv.Token, ts.Client())
	host := &stubHost{}
	app := NewAppStore(client, host, nil, false)
	ctx := context.Background()

	// Persist initial settings through saveSettingsPatch.
	saveSettingsPatch(app, map[string]any{
		"appearance":       "dark",
		"primaryLanguage":  "zh",
		"autoTranslatePDF": true,
	}, "")
	waitUntil(t, 3*time.Second, func() bool {
		m, err := client.GetSettings(ctx)
		return err == nil && m["appearance"] == "dark" && m["autoTranslatePDF"] == true
	}, "initial settings patch not persisted")

	// Switching library mode must NOT wipe appearance/primaryLanguage/autoTranslatePDF.
	switchLibraryMode(app, ModeBooks)
	waitUntil(t, 3*time.Second, func() bool {
		m, err := client.GetSettings(ctx)
		return err == nil && m["libraryMode"] == ModeBooks
	}, "libraryMode not persisted")

	gotSettings, err := client.GetSettings(ctx)
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	if gotSettings["appearance"] != "dark" || gotSettings["primaryLanguage"] != "zh" || gotSettings["autoTranslatePDF"] != true {
		t.Fatalf("switchLibraryMode wiped unrelated settings: %+v", gotSettings)
	}

	// Saving Crossref email and then saving paper folders/smart categories must preserve both
	// and store smartCategories under papers.smartCategories for internal/neoread/libraries.go.
	if err := app.SaveCrossrefEmail(ctx, "author@university.edu"); err != nil {
		t.Fatalf("save crossref email: %v", err)
	}
	app.CustomFolds.Set([]string{"AI/Agents"})
	app.SmartCats.Set([]SmartCategory{{ID: "sc1", Name: "LLM", Tags: []string{"llm"}}})
	if err := app.SaveLibraryPreferences(ctx); err != nil {
		t.Fatalf("save library preferences: %v", err)
	}

	prefs, err := client.GetPreferences(ctx, "library")
	if err != nil {
		t.Fatalf("get library preferences: %v", err)
	}
	if prefs["crossrefEmail"] != "author@university.edu" {
		t.Fatalf("SaveLibraryPreferences overwrote crossrefEmail: %+v", prefs)
	}
	papersObj, ok := prefs["papers"].(map[string]any)
	if !ok || papersObj["smartCategories"] == nil || papersObj["folders"] == nil {
		t.Fatalf("expected nested papers.smartCategories and papers.folders, got %+v", prefs)
	}

	// Fresh AppStore hydrating from the same server must restore crossrefEmail, folders, and smartCategories.
	reloaded := NewAppStore(client, &stubHost{}, nil, false)
	if err := reloaded.RefreshAll(ctx); err != nil {
		t.Fatalf("reloaded RefreshAll: %v", err)
	}
	if reloaded.CrossrefEmail.Peek() != "author@university.edu" ||
		!slices.Contains(reloaded.CustomFolds.Peek(), "AI/Agents") ||
		len(reloaded.SmartCats.Peek()) != 1 {
		t.Fatalf("reloaded prefs mismatch: email=%q folds=%v smarts=%+v",
			reloaded.CrossrefEmail.Peek(), reloaded.CustomFolds.Peek(), reloaded.SmartCats.Peek())
	}
}

func TestRealServerTrashDeferredDeepLinkCustomShortcutsAndBookCover(t *testing.T) {
	st, err := neoread.OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.DB.Close()

	paperID := "22222222222222222222222222222222"
	bookID := "33333333333333333333333333333333"
	for _, row := range []struct {
		id, title, lib string
	}{
		{paperID, "Deep Link Paper", ModePapers},
		{bookID, "Real Cover Book", ModeBooks},
	} {
		_, err = st.DB.Exec(
			`INSERT INTO documents(id,type,title,author,size,created_at,last_opened_at,favorite,progress,percentage,library)
			 VALUES(?,'pdf',?,'Author',2048,'2026-01-01T00:00:00Z','',0,'',0,?)`,
			row.id, row.title, row.lib,
		)
		if err != nil {
			t.Fatalf("seed doc %s: %v", row.id, err)
		}
	}

	// Create a real PNG cover file on disk for the book.
	coverPath := filepath.Join(t.TempDir(), "cover.png")
	img := image.NewRGBA(image.Rect(0, 0, 16, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: 180, G: 90, B: 60, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	if err := os.WriteFile(coverPath, pngBuf.Bytes(), 0o644); err != nil {
		t.Fatalf("write cover png: %v", err)
	}

	srv := neoread.NewServer(st, "", "")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	client := nativeclient.New(ts.URL, srv.Token, ts.Client())
	ctx := context.Background()

	// Persist a custom shortcut for Quick Find (Cmd+Shift+F) before startup.
	customQuickFind := (ui.KeyShortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyF}).Accelerator()
	if err := client.PutPreferences(ctx, "shortcuts", map[string]string{
		"quickFind": customQuickFind,
	}); err != nil {
		t.Fatalf("save custom shortcut: %v", err)
	}

	// Move book to trash and verify RefreshAll loads it via ?library=books, then restore it.
	if err := client.TrashDocument(ctx, bookID); err != nil {
		t.Fatalf("trash book: %v", err)
	}

	host := &stubHost{coverPath: coverPath}
	app := NewAppStore(client, host, nil, false)

	// Trigger cold-start deep link BEFORE RefreshAll finishes — must defer cleanly, not fail!
	app.HandleDeepLink(paperID, 5, "ann-target-1")
	if app.ShowReader.Peek() {
		t.Fatal("expected deep link before RefreshAll to be deferred")
	}
	if !slices.Contains(host.events, "native.deeplink.deferred") {
		t.Fatalf("expected native.deeplink.deferred diagnostic event, got %v", host.events)
	}

	// Now hydrate from real server: trash must include bookID AND deferred deep link must open paperID at page 5!
	if err := app.RefreshAll(ctx); err != nil {
		t.Fatalf("RefreshAll: %v", err)
	}
	if len(app.Trash.Peek()) != 1 || app.Trash.Peek()[0].ID != bookID {
		t.Fatalf("expected trashed book loaded via ?library=books, got %+v", app.Trash.Peek())
	}
	if !app.ShowReader.Peek() || app.ReaderFocus.Peek() != paperID || app.PendingPage.Peek() != 5 || app.PendingAnnotation.Peek() != "ann-target-1" {
		t.Fatalf("deferred deep link not applied after RefreshAll: show=%v focus=%q page=%d ann=%q",
			app.ShowReader.Peek(), app.ReaderFocus.Peek(), app.PendingPage.Peek(), app.PendingAnnotation.Peek())
	}
	if !slices.Contains(host.events, "native.deeplink.handled") {
		t.Fatalf("expected native.deeplink.handled diagnostic event, got %v", host.events)
	}

	// Restore book so we can verify real cover rendering in Books mode.
	if _, err := client.RestoreDocument(ctx, bookID); err != nil {
		t.Fatalf("restore book: %v", err)
	}
	if err := app.RefreshLibrary(ctx); err != nil {
		t.Fatalf("refresh library: %v", err)
	}

	tt := ui.NewTester(MainView(app), 1320, 860)
	tt.Frame()

	// Verify PDF controller mounted at deep-linked page 5.
	ctrl := app.ActiveController(paperID)
	if ctrl == nil || ctrl.Location().Page != 5 {
		t.Fatalf("expected PDF slot mounted at page 5, ctrl=%v", ctrl)
	}

	// Verify custom shortcut Cmd+Shift+F loaded from preferences:shortcuts opens Quick Find.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	if !app.QuickFindOpen.Peek() {
		t.Fatal("expected custom Cmd+Shift+F shortcut from preferences to open Quick Find")
	}
	tt.Key(0, ui.KeyEscape)

	// Return to Books mode and render the real PNG cover.
	app.ReturnToLibrary()
	app.LibraryMode.Set(ModeBooks)
	tt.Frame()
	if !tt.HasText("Real Cover Book") {
		t.Fatalf("expected restored book in grid, got %q", tt.Texts())
	}
	if rendered := tt.Image(); rendered == nil {
		t.Fatal("expected non-nil rendered frame with book cover")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}

func TestHumanReadableStatusFormattersContainNoRawJSON(t *testing.T) {
	ocrText := formatOCRStatus(nativeclient.OCRStatus{SystemAvailable: true, Engine: "system", ModelState: "missing"})
	gpuText := formatGPUStatus(nativeclient.GPUStatus{Supported: true, Enabled: true})
	refreshText := formatPaperRefreshProgress(nativeclient.PaperRefreshProgress{Status: "running", Total: 10, Processed: 4, Skipped: 1})
	usageText := formatUsageReport(neoread.UsageReport{
		Total:     neoread.TokenCounts{InputTokens: 1200, OutputTokens: 300, TotalTokens: 1500},
		Calls:     make([]neoread.UsageCall, 2),
		ElapsedMs: 2500,
		Stages:    []neoread.StageUsage{{Stage: "translate", DurationMs: 2500}},
	})

	for name, out := range map[string]string{
		"ocr":     ocrText,
		"gpu":     gpuText,
		"refresh": refreshText,
		"usage":   usageText,
	} {
		if strings.ContainsAny(out, "{}") {
			t.Errorf("%s formatter leaked raw JSON braces: %q", name, out)
		}
		if strings.TrimSpace(out) == "" {
			t.Errorf("%s formatter returned empty string", name)
		}
	}
}

func TestRealServerPaperMetadataBookCategoryAndSaveNoteShortcut(t *testing.T) {
	st, err := neoread.OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.DB.Close()

	paperID := "55555555555555555555555555555555"
	bookID := "66666666666666666666666666666666"
	// Paper already has internal metadata.sources & lookup populated (must NOT cause 400 on manual save!).
	_, err = st.DB.Exec(
		`INSERT INTO documents(id,type,title,author,size,created_at,last_opened_at,favorite,progress,percentage,library,metadata)
		 VALUES(?,'pdf','Paper With Sources','Vaswani',1024,'2026-01-01T00:00:00Z','',0,'',0,'papers','{"venue":"NeurIPS","date":"2017","sources":{"venue":"crossref"},"lookup":"done"}'),
		        (?,'pdf','Uncategorized Book','Author',2048,'2026-01-01T00:00:00Z','',0,'',0,'books','{}')`,
		paperID, bookID,
	)
	if err != nil {
		t.Fatalf("seed docs: %v", err)
	}

	srv := neoread.NewServer(st, "", "")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	client := nativeclient.New(ts.URL, srv.Token, ts.Client())
	ctx := context.Background()

	// Configure custom saveNote shortcut Cmd+Shift+S before starting.
	customSave := (ui.KeyShortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyS}).Accelerator()
	if err := client.PutPreferences(ctx, "shortcuts", map[string]string{"saveNote": customSave}); err != nil {
		t.Fatalf("save custom shortcut: %v", err)
	}

	app := NewAppStore(client, &stubHost{}, nil, false)
	if err := app.RefreshAll(ctx); err != nil {
		t.Fatalf("RefreshAll: %v", err)
	}

	tt := ui.NewTester(MainView(app), 1360, 860)

	// 1. Select paper with internal metadata.sources and click "保存元数据" -> must succeed (200) and persist!
	app.SelectedDocID.Set(paperID)
	tt.Frame()
	if err := tt.Click("保存元数据"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 3*time.Second, func() bool {
		tt.Frame()
		return tt.HasText("元数据已保存")
	}, "saving paper metadata with existing internal sources failed")

	// 2. Switch to Books mode, select book with empty category, click "保存信息" -> must succeed (200), not 400!
	app.LibraryMode.Set(ModeBooks)
	app.SelectedDocID.Set(bookID)
	tt.Frame()
	if err := tt.Click("保存信息"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 3*time.Second, func() bool {
		tt.Frame()
		return tt.HasText("书籍信息已保存")
	}, "saving book info with empty category failed")

	// 3. Open paper in reader, edit note via snippet button, trigger custom Cmd+Shift+S shortcut -> persists to SQLite!
	paper, _ := app.DocumentByID(paperID)
	app.OpenDocument(paper)
	tt.Frame()
	if err := tt.Click("H2"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyS)
	waitUntil(t, 3*time.Second, func() bool {
		tt.Frame()
		n, err := client.GetNote(ctx, paperID)
		return err == nil && strings.Contains(n.Body, "## 小节标题")
	}, "custom saveNote shortcut Cmd+Shift+S did not save note to SQLite")

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}
