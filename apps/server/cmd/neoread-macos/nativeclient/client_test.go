package nativeclient

import (
	"context"
	"net/http/httptest"
	"testing"

	"neoread.local/server/internal/neoread"
)

func TestClientAgainstRealInProcessServer(t *testing.T) {
	store, err := neoread.OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.DB.Close()

	srv := neoread.NewServer(store, "", "")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	client := New(ts.URL, srv.Token, ts.Client())
	ctx := context.Background()

	docs, err := client.ListDocuments(ctx)
	if err != nil {
		t.Fatalf("list documents: %v", err)
	}
	if len(docs) != 0 {
		t.Fatalf("expected empty library, got %d docs", len(docs))
	}

	board, err := client.SaveTagBoard(ctx, "", "ML Papers", []string{"llm", "systems"}, "any")
	if err != nil {
		t.Fatalf("save tag board: %v", err)
	}
	if board.ID == "" || board.Name != "ML Papers" {
		t.Fatalf("unexpected board: %+v", board)
	}
	boards, err := client.ListTagBoards(ctx)
	if err != nil || len(boards) != 1 {
		t.Fatalf("list tag boards: %v (%+v)", err, boards)
	}
	if err := client.DeleteTagBoard(ctx, board.ID); err != nil {
		t.Fatalf("delete tag board: %v", err)
	}

	if _, err := client.PutSettings(ctx, map[string]any{"appearance": "dark", "language": "zh"}); err != nil {
		t.Fatalf("put settings: %v", err)
	}
	settings, err := client.GetSettings(ctx)
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	if settings["appearance"] != "dark" {
		t.Fatalf("expected appearance=dark, got %v", settings["appearance"])
	}

	providers, err := client.ListProviders(ctx)
	if err != nil || len(providers) == 0 {
		t.Fatalf("list providers: %v (%+v)", err, providers)
	}

	if _, err := client.GetOCR(ctx); err != nil {
		t.Fatalf("get ocr: %v", err)
	}
	if _, err := client.GetGPU(ctx); err != nil {
		t.Fatalf("get gpu: %v", err)
	}
}
