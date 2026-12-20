package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"neoread.local/server/cmd/neoread-macos/nativeclient"
	"neoread.local/server/internal/neoread"
)

func TestBooksGridCoverProcessingTagBoardsOverviewAndTrash(t *testing.T) {
	app := NewAppStore(nil, &stubHost{}, nil, false)
	app.LibraryMode.Set(ModeBooks)
	app.Docs.Set([]neoread.Document{
		{
			ID: "b1", Type: "pdf", Library: ModeBooks,
			Title: "Designing Data-Intensive Applications", Author: "Martin Kleppmann",
			Category: "Systems", Tags: []string{"systems", "storage"}, Percentage: 0.65, Favorite: true, Size: 8 * 1024 * 1024,
		},
		{
			ID: "b2", Type: "pdf", Library: ModeBooks,
			Title: "Database Internals", Author: "Alex Petrov",
			Category: "Systems", Tags: []string{"storage"}, Percentage: 0.20, Size: 5 * 1024 * 1024,
		},
	})
	app.Processing.Set(map[string]nativeclient.ProcessingItem{
		"b1": {DocumentID: "b1", Phase: "learning", Status: "running", Detail: "解析版面", PagesDone: 3, PagesTotal: 10},
	})
	app.TagBoards.Set([]neoread.TagBoard{
		{ID: "tb1", Name: "数据库专题", Tags: []string{"storage"}, Match: "any"},
	})
	app.Trash.Set([]neoread.Document{
		{ID: "tr1", Type: "pdf", Library: ModeBooks, Title: "Deleted Book", Author: "Old Author", DeletedAt: "2026-12-01T10:00:00Z"},
	})

	tt := ui.NewTester(MainView(app), 1320, 840)

	// Book cards render with single-stage cover processing overlay and progress.
	if !tt.HasText("Designing Data-Intensive Applications") || !tt.HasText("解析版面 (3/10)") || !tt.HasText("2 本") {
		t.Fatalf("expected book grid cards & processing stage, got %q", tt.Texts())
	}

	// Clearing processing hides the stage cleanly.
	app.Processing.Set(map[string]nativeclient.ProcessingItem{
		"b1": {DocumentID: "b1", Phase: "learning", Status: "done", Detail: "解析版面"},
	})
	tt.Frame()
	if tt.HasText("解析版面 (3/10)") {
		t.Fatal("expected completed processing stage to hide from cover")
	}

	// Select a book and verify BookDetail inspector renders.
	app.SelectedDocID.Set("b1")
	tt.Frame()
	if !tt.HasText("保存信息") || !tt.HasText("8.0 MB") {
		t.Fatalf("expected book detail inspector, got %q", tt.Texts())
	}

	// Switch to TagBoard view.
	app.ActiveNav.Set("board:tb1")
	tt.Frame()
	if !tt.HasText("数据库专题") || !tt.HasText("编辑看板") {
		t.Fatalf("expected tag board banner, got %q", tt.Texts())
	}

	// Open TagBoard, Overview, and Usage dialogs.
	app.DialogBoardID.Set("tb1")
	app.ActiveDialog.Set("tag-board")
	tt.Frame()
	if !tt.HasText("编辑标签看板") {
		t.Fatalf("expected edit tag board dialog, got %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)

	app.DialogDocID.Set("b1")
	app.ActiveDialog.Set("overview")
	tt.Frame()
	if !tt.HasText("生成 / 更新") {
		t.Fatalf("expected overview dialog, got %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)

	app.ActiveDialog.Set("usage")
	tt.Frame()
	if !tt.HasText("文档处理与模型消耗统计") {
		t.Fatalf("expected usage dialog, got %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)

	// Switch to TrashView and restore a document.
	app.ActiveNav.Set(ViewTrash)
	tt.Frame()
	if !tt.HasText("Deleted Book") || !tt.HasText("回收站共 1 项") {
		t.Fatalf("expected trash item, got %q", tt.Texts())
	}
	if err := tt.Click("恢复"); err != nil {
		t.Fatal(err)
	}
	if len(app.Trash.Peek()) != 0 || len(app.Docs.Peek()) != 3 {
		t.Fatalf("expected restored document moved back to library, trash=%d docs=%d", len(app.Trash.Peek()), len(app.Docs.Peek()))
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}
