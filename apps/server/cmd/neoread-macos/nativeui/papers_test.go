package nativeui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"neoread.local/server/internal/neoread"
)

func TestPaperLibraryTableFilterInspectorGraphAndDialogs(t *testing.T) {
	app := NewAppStore(nil, &stubHost{}, nil, false)
	app.Docs.Set([]neoread.Document{
		{
			ID: "p1", Type: "pdf", Library: ModePapers,
			Title: "Attention Is All You Need", Author: "Vaswani et al.",
			ReadingStatus: "reading", Favorite: true, Percentage: 0.45,
			Tags: []string{"llm", "attention"}, Folders: []string{"AI/LLM"},
			Related: []string{"p2"},
			Metadata: neoread.PaperMetadata{
				Venue: "NeurIPS", Date: "2017-06-12", DOI: "10.48550/arXiv.1706.03762", Rating: 5,
			},
		},
		{
			ID: "p2", Type: "pdf", Library: ModePapers,
			Title: "Scaling Laws for Neural Language Models", Author: "Kaplan et al.",
			ReadingStatus: "done", Percentage: 1.0,
			Tags: []string{"llm", "scaling"}, Folders: []string{"AI/LLM"},
			Related:  []string{"p1"},
			Metadata: neoread.PaperMetadata{Venue: "arXiv", Date: "2020-01-23", Rating: 4},
		},
	})

	tt := ui.NewTester(MainView(app), 1360, 860)

	// Table displays papers and rank badges.
	if !tt.HasText("Attention Is All You Need") || !tt.HasText("CCF-A") || !tt.HasText("2 篇") {
		t.Fatalf("expected paper table rows and rank badge, got %q", tt.Texts())
	}

	// Status filter narrows rows.
	if err := tt.Click("已读"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("1 篇") || !tt.HasText("Scaling Laws") {
		t.Fatalf("expected 1 finished paper, got %q", tt.Texts())
	}
	if err := tt.Click("全部"); err != nil {
		t.Fatal(err)
	}

	// Select paper p1 and verify inspector renders its metadata & allows editing.
	app.SelectedDocID.Set("p1")
	app.SelectedIDs.Replace("p1", "p2")
	tt.Frame()
	if !tt.HasText("已选 2 篇") || !tt.HasText("合并重复") || !tt.HasText("保存元数据") {
		t.Fatalf("expected batch bar and inspector, got %q", tt.Texts())
	}

	// Open citation export dialog and verify BibTeX formatting + clipboard copy.
	if err := tt.Click("导出引用"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("@article{vaswani2017") {
		t.Fatalf("expected BibTeX preview, got %q", tt.Texts())
	}
	if err := tt.Click("复制到剪贴板"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tt.Clipboard(), "Attention Is All You Need") {
		t.Fatalf("expected citation copied to clipboard, got %q", tt.Clipboard())
	}
	tt.Key(0, ui.KeyEscape)

	// Exercise remaining paper management dialogs cleanly.
	for _, kind := range []string{"import-paper", "zotero", "endnote", "category", "smart-category", "merge", "tag-cleanup"} {
		app.ActiveDialog.Set(kind)
		tt.Frame()
		tt.Key(0, ui.KeyEscape)
	}

	// Switch to PaperGraph and verify nodes/edges render and canvas paints.
	app.ActiveNav.Set(ViewGraph)
	tt.Frame()
	if !tt.HasText("2 节点 · 1 连线") {
		t.Fatalf("expected 2 nodes and 1 edge in graph, got %q", tt.Texts())
	}
	if img := tt.Image(); img == nil {
		t.Fatal("expected non-nil rendered graph frame")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}

func TestFormatCitationsAllFormats(t *testing.T) {
	docs := []neoread.Document{{
		ID: "abcdef1234567890abcdef1234567890", Title: "Deep Residual Learning", Author: "He, Kaiming",
		Metadata: neoread.PaperMetadata{ItemType: "conference", Venue: "CVPR", Date: "2016", DOI: "10.1109/CVPR.2016.90"},
	}}
	for _, tc := range []struct {
		format string
		want   string
	}{
		{"bibtex", "@inproceedings{he2016"},
		{"ris", "TY  - JOUR"},
		{"apa", "He, Kaiming (2016). Deep Residual Learning."},
		{"gbt7714", "He, Kaiming. Deep Residual Learning[J]. CVPR, 2016."},
		{"mla", "He, Kaiming. \"Deep Residual Learning.\" CVPR, 2016."},
	} {
		out := FormatCitations(docs, tc.format)
		if !strings.Contains(out, tc.want) {
			t.Errorf("format %s: want %q in %q", tc.format, tc.want, out)
		}
	}
}
