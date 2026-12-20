package nativeui

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"neoread.local/server/internal/neoread"
)

func TestCitationPanelSearchMultiEditInsertAndPrefs(t *testing.T) {
	var mu sync.Mutex
	var ops []map[string]any
	completed := false
	completedErr := ""
	postedCh := make(chan struct{}, 1)

	st := NewCitationPanelState(
		CitationCommand{Transaction: "tx-42", Command: "addEditCitation", DocumentID: "doc-1", Client: "word-mac"},
		nil,
		func(ctx context.Context, op map[string]any) (json.RawMessage, error) {
			mu.Lock()
			ops = append(ops, op)
			mu.Unlock()
			switch op["op"] {
			case "Document.getState":
				return json.RawMessage(`{"fields":[],"cursor":null,"fieldsBefore":0,"data":"","canInsert":true}`), nil
			case "Document.insertField":
				return json.RawMessage(`{"index":0}`), nil
			case "Document.updateFields":
				defer func() {
					select {
					case postedCh <- struct{}{}:
					default:
					}
				}()
				return json.RawMessage(`{}`), nil
			default:
				return json.RawMessage(`{}`), nil
			}
		},
		func(errText string) {
			mu.Lock()
			completed = true
			completedErr = errText
			mu.Unlock()
		},
	)
	st.Docs.Set([]neoread.Document{
		{ID: "p1", Type: "pdf", Library: ModePapers, Title: "Attention Is All You Need", Author: "Ashish Vaswani", Metadata: neoread.PaperMetadata{Date: "2017", Venue: "NeurIPS"}},
		{ID: "p2", Type: "pdf", Library: ModePapers, Title: "BERT Pre-training", Author: "Jacob Devlin", Metadata: neoread.PaperMetadata{Date: "2019", Venue: "NAACL"}},
	})

	tt := ui.NewTester(CitationPanelView(st), 720, 660)

	// Search & add first citation.
	if err := tt.Click("添加引用 Attention Is All You Need"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("添加引用 BERT Pre-training"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("预览：(Vaswani, 2017; Devlin, 2019)") {
		t.Fatalf("expected combined inline citation preview, got %q", tt.Texts())
	}

	// Switch to style prefs mode and back.
	if err := tt.Click("样式设置"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("文档引注样式设置") {
		t.Fatalf("expected style prefs view, got %q", tt.Texts())
	}
	if err := tt.Click("返回引用"); err != nil {
		t.Fatal(err)
	}

	// Verify FormatInlineCitation for GB/T 7714 & suppress-author.
	items := []CitationItem{{DocID: "p1", Author: "Vaswani", Year: 2017, Locator: "p. 4", SuppressAuthor: true}}
	if got := FormatInlineCitation(items, "apa"); got != "(2017, p. 4)" {
		t.Fatalf("expected suppressed author APA, got %q", got)
	}
	if got := FormatInlineCitation(items, "gbt7714"); !strings.HasPrefix(got, "[1") {
		t.Fatalf("expected numeric GB/T 7714 citation, got %q", got)
	}

	// Insert citation and verify protocol sequence.
	if err := tt.Click("插入引用"); err != nil {
		t.Fatal(err)
	}
	<-postedCh
	for i := 0; i < 50; i++ {
		tt.Frame()
		mu.Lock()
		done := completed
		mu.Unlock()
		if done {
			break
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if !completed || completedErr != "" {
		t.Fatalf("expected clean completion, completed=%v err=%q", completed, completedErr)
	}
	if len(ops) != 3 || ops[0]["op"] != "Document.getState" || ops[1]["op"] != "Document.insertField" || ops[2]["op"] != "Document.updateFields" {
		t.Fatalf("unexpected operation sequence: %+v", ops)
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}
