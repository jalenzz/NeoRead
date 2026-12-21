package nativeui

import (
	"context"
	"net/http/httptest"
	"testing"

	"neoread.local/server/cmd/neoread-macos/nativeclient"
	"neoread.local/server/cmd/neoread-macos/pdfslot"
	"neoread.local/server/internal/neoread"
)

func TestAppStoreFiltersOutEPUBAndManagesTabs(t *testing.T) {
	store := NewAppStore(nil, nil, nil, false)
	docs := FilterPDFDocuments([]neoread.Document{
		{ID: "p1", Type: "pdf", Library: ModePapers, Title: "Transformers", Tags: []string{"nlp"}, Folders: []string{"AI/LLM"}},
		{ID: "e1", Type: "epub", Library: ModeBooks, Title: "Dropped EPUB"},
		{ID: "b1", Type: "pdf", Library: ModeBooks, Title: "Design Systems", Favorite: true},
	})
	if len(docs) != 2 {
		t.Fatalf("expected 2 pdf docs (epub dropped), got %d", len(docs))
	}
	store.Docs.Set(docs)

	if !store.MatchesDocumentFilter(docs[0], ModePapers, "folder:AI", "trans", "nlp", "") {
		t.Fatal("expected paper doc to match parent folder, query, and tag")
	}
	if store.MatchesDocumentFilter(docs[1], ModePapers, ViewAll, "", "", "") {
		t.Fatal("expected book doc not to match papers mode")
	}
	if !store.MatchesDocumentFilter(docs[1], ModeBooks, ViewFavorites, "", "", "") {
		t.Fatal("expected favorite book doc to match favorites")
	}

	store.OpenDocument(docs[0])
	if !store.ShowReader.Peek() || store.ActiveTab.Peek() != 0 || store.ReaderFocus.Peek() != "p1" {
		t.Fatalf("expected tab 0 open for p1, got show=%v tab=%d focus=%q", store.ShowReader.Peek(), store.ActiveTab.Peek(), store.ReaderFocus.Peek())
	}
	// Opening again reuses existing tab instead of duplicating.
	store.OpenDocument(docs[0])
	if len(store.OpenTabs.Peek()) != 1 {
		t.Fatalf("expected 1 tab, got %d", len(store.OpenTabs.Peek()))
	}
	store.OpenDocument(docs[1])
	if len(store.OpenTabs.Peek()) != 2 || store.ActiveTab.Peek() != 1 {
		t.Fatalf("expected 2 tabs active=1, got len=%d active=%d", len(store.OpenTabs.Peek()), store.ActiveTab.Peek())
	}
	store.CloseTab(1)
	if len(store.OpenTabs.Peek()) != 1 || store.ReaderFocus.Peek() != "p1" {
		t.Fatalf("expected fallback to p1, got len=%d focus=%q", len(store.OpenTabs.Peek()), store.ReaderFocus.Peek())
	}
	store.CloseTab(0)
	if store.ShowReader.Peek() || store.ActiveTab.Peek() != -1 {
		t.Fatal("expected closing last tab to return to library")
	}
}

func TestAppStoreFlushPendingWithRealServer(t *testing.T) {
	st, err := neoread.OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.DB.Close()

	// Seed a real PDF document row directly into SQLite.
	_, err = st.DB.Exec(
		`INSERT INTO documents(id,type,title,author,size,created_at,last_opened_at,favorite,progress,percentage,library)
		 VALUES('aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','pdf','Flush Test','Author',100,'2026-01-01T00:00:00Z','',0,'',0,'papers')`,
	)
	if err != nil {
		t.Fatalf("seed doc: %v", err)
	}

	srv := neoread.NewServer(st, "", "")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	client := nativeclient.New(ts.URL, srv.Token, ts.Client())
	app := NewAppStore(client, nil, nil, false)
	ctx := context.Background()

	if err := app.RefreshAll(ctx); err != nil {
		t.Fatalf("refresh all: %v", err)
	}
	if len(app.Docs.Peek()) != 1 {
		t.Fatalf("expected 1 doc loaded, got %d", len(app.Docs.Peek()))
	}

	docID := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	app.MarkNoteDirty(docID, "# Key Takeaways\n\nSaved on flush.")
	app.MarkProgressDirty(docID, pdfslot.Location{Page: 4}, 0.5)

	res := app.FlushPending(ctx)
	if res.Err != nil || res.NoteSaveDiscarded {
		t.Fatalf("flush pending failed: %+v", res)
	}

	note, err := client.GetNote(ctx, docID)
	if err != nil || note.Body != "# Key Takeaways\n\nSaved on flush." {
		t.Fatalf("expected persisted note, got %+v err=%v", note, err)
	}
	docs, err := client.ListDocuments(ctx)
	if err != nil || len(docs) != 1 || docs[0].Percentage != 0.5 {
		t.Fatalf("expected persisted percentage 0.5, got %+v err=%v", docs, err)
	}
}
