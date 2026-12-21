package nativeui

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"neoread.local/server/cmd/neoread-macos/nativeclient"
	"neoread.local/server/cmd/neoread-macos/pdfslot"
	"neoread.local/server/internal/neoread"
)

func TestReaderHostTabsTOCAnnotationsNotesExportAndFlush(t *testing.T) {
	st, err := neoread.OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.DB.Close()

	docID := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	_, err = st.DB.Exec(
		`INSERT INTO documents(id,type,title,author,size,created_at,last_opened_at,favorite,progress,percentage,library)
		 VALUES(?,'pdf','Attention Is All You Need','Vaswani',4096,'2026-01-01T00:00:00Z','',0,'',0,'papers')`,
		docID,
	)
	if err != nil {
		t.Fatalf("seed doc: %v", err)
	}

	srv := neoread.NewServer(st, "", "")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	client := nativeclient.New(ts.URL, srv.Token, ts.Client())
	app := NewAppStore(client, &stubHost{}, nil, false)
	if err := app.RefreshAll(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	doc, ok := app.DocumentByID(docID)
	if !ok {
		t.Fatal("expected seeded doc in store")
	}
	app.OpenDocument(doc)

	tt := ui.NewTester(MainView(app), 1440, 900)
	tt.Frame()

	// Verify PDF slot mounted and TOC populated.
	if !tt.HasText("PDF 阅读器槽位") || !tt.HasText("1. 摘要 / 引言") {
		t.Fatalf("expected mounted PDF slot and TOC, got %q", tt.Texts())
	}
	ctrl := app.ActiveController(docID)
	if ctrl == nil {
		t.Fatal("expected active PDF controller registered")
	}

	// Clicking a TOC item jumps the PDF controller to page 3.
	if err := tt.Click("2. 方法与架构"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ctrl.Location().Page != 3 {
		t.Fatalf("expected controller at page 3 after TOC click, got %d", ctrl.Location().Page)
	}

	// Simulate selection in PDF slot and quote it into the native note editor.
	if err := tt.Click("模拟选区"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("引用到笔记") {
		t.Fatalf("expected selection bar with quote button, got %q", tt.Texts())
	}
	if err := tt.Click("引用到笔记"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("未保存") {
		t.Fatalf("expected dirty indicator after quoting into note, got %q", tt.Texts())
	}

	// Flush pending saves both the note and the reading progress to SQLite.
	res := app.FlushPending(context.Background())
	if res.Err != nil || res.NoteSaveDiscarded {
		t.Fatalf("flush pending failed: %+v", res)
	}
	savedNote, err := client.GetNote(context.Background(), docID)
	if err != nil || savedNote.Body == "" {
		t.Fatalf("expected persisted note body after flush, got %+v err=%v", savedNote, err)
	}

	// Open export dialog and verify modes render.
	if err := tt.Click("导出…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("带批注 PDF") || !tt.HasText("双语 / 译文导出") {
		t.Fatalf("expected export options, got %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)

	// Closing the tab returns to library and unregisters controller.
	app.CloseTab(0)
	tt.Frame()
	if app.ShowReader.Peek() {
		t.Fatal("expected returning to library after closing last tab")
	}
	if app.ActiveController(docID) != nil {
		t.Fatal("expected PDF controller unregistered on cleanup")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}

func TestReaderHostRichCapabilitiesCardPersistenceBlocksAndBackNav(t *testing.T) {
	dir := t.TempDir()
	st, err := neoread.OpenStore(dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.DB.Close()

	docID := "cccccccccccccccccccccccccccccccc"
	_, err = st.DB.Exec(
		`INSERT INTO documents(id,type,title,author,size,created_at,last_opened_at,favorite,progress,percentage,library)
		 VALUES(?,'pdf','Native PDFKit Integration','NeoRead',4096,'2026-01-01T00:00:00Z','',0,'',0,'papers')`,
		docID,
	)
	if err != nil {
		t.Fatalf("seed doc: %v", err)
	}

	// Seed a parsed layout manifest so GET /api/documents/{id}/blocks returns real blocks.
	manifestDir := filepath.Join(dir, "cache", docID, "analysis")
	if err := os.MkdirAll(manifestDir, 0755); err != nil {
		t.Fatalf("mkdir manifest dir: %v", err)
	}
	manifestJSON := `{"pages":4,"blocks":[{"id":"p2-b1","page":2,"label":"paragraph","bounds":{"x":0.1,"y":0.2,"width":0.8,"height":0.12},"text":"Key empirical finding on PDFKit rendering."},{"id":"p2-b2","page":2,"label":"figure","bounds":{"x":0.1,"y":0.4,"width":0.6,"height":0.25},"image":"assets/p2-b2.png","caption":"Figure 1: Architecture"}]}`
	if err := os.WriteFile(filepath.Join(manifestDir, "manifest.json"), []byte(manifestJSON), 0644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	srv := neoread.NewServer(st, "", "")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	client := nativeclient.New(ts.URL, srv.Token, ts.Client())

	// Seed a note annotation so we can verify card drag/resize persistence via UpdateAnnotationCard.
	savedAnn, err := client.SaveAnnotation(context.Background(), docID, neoread.Annotation{
		ID:         "ann-card-1",
		DocumentID: docID,
		Kind:       "note",
		Location:   EncodePDFLocation(pdfslot.Location{Page: 2}),
		Quote:      "Key empirical finding",
		Note:       "Initial note",
		Color:      "#93c5fd",
		CreatedAt:  "2026-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("save seed annotation: %v", err)
	}

	// Verify ListBlocks returns the seeded layout blocks.
	blocks, err := client.ListBlocks(context.Background(), docID)
	if err != nil || len(blocks) != 2 {
		t.Fatalf("ListBlocks = %d, err=%v; want 2", len(blocks), err)
	}

	app := NewAppStore(client, &stubHost{}, nil, false)
	if err := app.RefreshAll(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	doc, ok := app.DocumentByID(docID)
	if !ok {
		t.Fatal("expected seeded doc")
	}
	app.OpenDocument(doc)

	tt := ui.NewTester(MainView(app), 1440, 900)
	tt.Frame()

	// Wait briefly for async hydration (annotations + blocks) to finish.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		time.Sleep(15 * time.Millisecond)
	}

	ctrl := app.ActiveController(docID)
	ph, ok := ctrl.(*pdfslot.PlaceholderController)
	if !ok {
		t.Fatalf("expected PlaceholderController in test, got %T", ctrl)
	}

	// 1. Emit native pinned note card drag/resize -> must persist to SQLite via PATCH /annotations/{id}.
	ph.EmitCardChanged(savedAnn.ID, pdfslot.AnnotationCard{
		HasPageOffset: true,
		PageX:         24.5,
		PageY:         -12.25,
		Width:         260,
		Height:        150,
	})
	deadline = time.Now().Add(2 * time.Second)
	var persistedCard pdfslot.AnnotationCard
	for time.Now().Before(deadline) {
		anns, err := client.ListAnnotations(context.Background(), docID)
		if err == nil && len(anns) == 1 && len(anns[0].Card) > 0 {
			persistedCard = DecodeAnnotationCard(anns[0].Card)
			if persistedCard.HasPageOffset && persistedCard.Width == 260 {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !persistedCard.HasPageOffset || persistedCard.PageX != 24.5 || persistedCard.PageY != -12.25 || persistedCard.Width != 260 || persistedCard.Height != 150 {
		t.Fatalf("expected persisted card geometry, got %+v", persistedCard)
	}

	// 2. Emit native block floating action "note" -> quotes hydrated block text into note editor.
	ph.EmitBlockAction("p2-b1", "note")
	tt.Frame()
	if !tt.HasText("未保存") {
		t.Fatalf("expected dirty note state after block action 'note', got %q", tt.Texts())
	}

	// 3. Emit internal link jump from page 2 -> toolbar shows back button and jumps back.
	_ = ctrl.GoTo(pdfslot.Location{Page: 5})
	ph.EmitInternalLink(pdfslot.Location{Page: 2, HasXY: true, X: 0.1, Y: 0.2})
	tt.Frame()
	if !tt.HasText("← 返回 p.2") {
		t.Fatalf("expected back button for p.2, got %q", tt.Texts())
	}
	if err := tt.Click("返回上一跳转位置"); err != nil {
		t.Fatalf("click back button: %v", err)
	}
	tt.Frame()
	if ctrl.Location().Page != 2 {
		t.Fatalf("expected controller back on page 2, got %d", ctrl.Location().Page)
	}

	// 4. Emit annotation hover -> shows non-intrusive hover preview bar without stealing sidebar tab, and clears on leave.
	ph.EmitAnnotationHover([]string{savedAnn.ID})
	tt.Frame()
	if !tt.HasText("批注悬停") || !tt.HasText("Initial note") {
		t.Fatalf("expected annotation hover preview bar, got %q", tt.Texts())
	}
	ph.EmitAnnotationHover(nil)
	tt.Frame()
	if tt.HasText("批注悬停") {
		t.Fatalf("expected annotation hover preview bar to clear on leave, got %q", tt.Texts())
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}
