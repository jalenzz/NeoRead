package nativeui

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/egoist/mygo/ui"
	"neoread.local/server/cmd/neoread-macos/nativeclient"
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
