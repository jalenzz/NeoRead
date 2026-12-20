package nativeclient

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"neoread.local/server/internal/neoread"
)

func TestClientAgainstRealInProcessServer(t *testing.T) {
	store, err := neoread.OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.DB.Close()

	// Seed a real paper document with a tag and folder so label/trash/overview/assistance endpoints exercise real rows.
	docID := "11111111111111111111111111111111"
	_, err = store.DB.Exec(
		`INSERT INTO documents(id,type,title,author,size,created_at,last_opened_at,favorite,progress,percentage,library,tags,folders)
		 VALUES(?,'pdf','Real Contract Paper','Author',1024,'2026-01-01T00:00:00Z','',0,'',0,'papers','["ml"]','["AI/LLM"]')`,
		docID,
	)
	if err != nil {
		t.Fatalf("seed doc: %v", err)
	}

	srv := neoread.NewServer(store, "", "")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	client := New(ts.URL, srv.Token, ts.Client())
	ctx := context.Background()

	// 1. PatchSettings must preserve unrelated settings keys across updates.
	if _, err := client.PatchSettings(ctx, map[string]any{
		"appearance":       "dark",
		"primaryLanguage":  "zh",
		"autoTranslatePDF": true,
	}); err != nil {
		t.Fatalf("patch settings 1: %v", err)
	}
	if _, err := client.PatchSettings(ctx, map[string]any{"libraryMode": "books"}); err != nil {
		t.Fatalf("patch settings 2: %v", err)
	}
	settings, err := client.GetSettings(ctx)
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	if settings["appearance"] != "dark" || settings["primaryLanguage"] != "zh" || settings["autoTranslatePDF"] != true || settings["libraryMode"] != "books" {
		t.Fatalf("PatchSettings lost existing keys: %+v", settings)
	}

	// 2. PatchPreferences preserves crossrefEmail and nested papers config.
	if _, err := client.PatchPreferences(ctx, "library", func(m map[string]any) {
		m["crossrefEmail"] = "reader@example.com"
	}); err != nil {
		t.Fatalf("patch preferences 1: %v", err)
	}
	if _, err := client.PatchPreferences(ctx, "library", func(m map[string]any) {
		m["papers"] = map[string]any{"folders": []string{"AI/LLM"}}
	}); err != nil {
		t.Fatalf("patch preferences 2: %v", err)
	}
	prefs, err := client.GetPreferences(ctx, "library")
	if err != nil || prefs["crossrefEmail"] != "reader@example.com" {
		t.Fatalf("PatchPreferences lost crossrefEmail: %+v err=%v", prefs, err)
	}

	// 3. Journal rank config accepts {enabled, filterMode, selected, key}.
	key := "test-key"
	jcfg, err := client.PutJournalRankConfig(ctx, JournalRankConfig{
		Enabled:    true,
		FilterMode: "include",
		Selected:   []string{"ccf"},
		Key:        &key,
	})
	if err != nil || !jcfg.Enabled || !jcfg.HasKey {
		t.Fatalf("put journal rank config: %+v err=%v", jcfg, err)
	}

	// 4. Tag & folder rename and delete use real {from, to?} schema.
	if changed, err := client.ChangeLibraryTags(ctx, "papers", "ml", "machine-learning"); err != nil || changed != 1 {
		t.Fatalf("rename tag: changed=%d err=%v", changed, err)
	}
	if changed, err := client.ChangeLibraryTags(ctx, "papers", "machine-learning", ""); err != nil || changed != 1 {
		t.Fatalf("delete tag: changed=%d err=%v", changed, err)
	}
	if changed, err := client.ChangeLibraryFolders(ctx, "papers", "AI/LLM", "AI/Foundation"); err != nil || changed != 1 {
		t.Fatalf("rename folder: changed=%d err=%v", changed, err)
	}
	if changed, err := client.ChangeLibraryFolders(ctx, "papers", "AI/Foundation", ""); err != nil || changed != 1 {
		t.Fatalf("delete folder: changed=%d err=%v", changed, err)
	}

	// 5. Trash endpoints require ?library=papers|books and work end-to-end.
	if err := client.TrashDocument(ctx, docID); err != nil {
		t.Fatalf("trash doc: %v", err)
	}
	trashed, err := client.ListTrash(ctx, "papers")
	if err != nil || len(trashed) != 1 || trashed[0].ID != docID {
		t.Fatalf("list trash: %+v err=%v", trashed, err)
	}
	if _, err := client.RestoreDocument(ctx, docID); err != nil {
		t.Fatalf("restore doc: %v", err)
	}
	if err := client.EmptyTrash(ctx, "papers"); err != nil {
		t.Fatalf("empty trash: %v", err)
	}

	// 6. Overview, assistance, usage, Zotero defaults, OCR, GPU, paper refresh, providers.
	if ov, err := client.GetOverview(ctx, docID); err != nil || ov.Status == "" {
		t.Fatalf("get overview: %+v err=%v", ov, err)
	}
	if _, err := client.GetAssistance(ctx, docID); err != nil {
		t.Fatalf("get assistance: %v", err)
	}
	if _, err := client.SetAssistance(ctx, docID, "start"); err != nil {
		t.Fatalf("set assistance start: %v", err)
	}
	if _, err := client.ProcessingUsage(ctx, docID); err != nil {
		t.Fatalf("processing usage: %v", err)
	}
	if dir, err := client.ZoteroDefaults(ctx); err != nil || !strings.HasSuffix(dir, "Zotero") {
		t.Fatalf("zotero defaults: %q err=%v", dir, err)
	}
	if _, err := client.GetOCR(ctx); err != nil {
		t.Fatalf("get ocr: %v", err)
	}
	if _, err := client.GetGPU(ctx); err != nil {
		t.Fatalf("get gpu: %v", err)
	}
	if pr, err := client.GetPaperRefreshStatus(ctx); err != nil || pr.Status == "" {
		t.Fatalf("paper refresh status: %+v err=%v", pr, err)
	}
	if providers, err := client.ListProviders(ctx); err != nil || len(providers) == 0 {
		t.Fatalf("list providers: %+v err=%v", providers, err)
	}

	// 7. TagBoard CRUD.
	board, err := client.SaveTagBoard(ctx, "", "ML Papers", []string{"llm", "systems"}, "any")
	if err != nil || board.ID == "" {
		t.Fatalf("save tag board: %+v err=%v", board, err)
	}
	if err := client.DeleteTagBoard(ctx, board.ID); err != nil {
		t.Fatalf("delete tag board: %v", err)
	}

	// 8. Translation export contract check (409 unparsed corpus, NOT 400 unknown field!).
	_, _, expErr := client.ExportTranslation(ctx, docID, "markdown", "", nil)
	if apiErr, ok := expErr.(*APIError); !ok || apiErr.Status == 400 {
		t.Fatalf("expected non-400 response for unparsed doc translation export, got %v", expErr)
	}

	// 9. FormatMarkdown renders structured nested overview content.
	md := (DocumentOverview{
		Status: "complete",
		Content: &OverviewContent{
			Summary:     "Main summary paragraph.",
			Findings:    []OverviewPoint{{Text: "Finding one"}},
			Limitations: []OverviewPoint{{Text: "Limitation one"}},
			Terms:       []string{"Attention", "Transformer"},
		},
		Sections: []OverviewSection{
			{Title: "Introduction", Content: OverviewContent{Summary: "Intro summary."}},
		},
	}).FormatMarkdown()
	if !strings.Contains(md, "Main summary paragraph.") || !strings.Contains(md, "Finding one") || !strings.Contains(md, "### Introduction") {
		t.Fatalf("unexpected overview markdown: %q", md)
	}
}
