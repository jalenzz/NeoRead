package pdfslot

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPlaceholderSlotNavigationAndEvents(t *testing.T) {
	var ctrl Controller
	var lastLoc Location
	var lastPct float64
	var lastSel Selection

	tt := ui.NewTester(func() {
		var err error
		ctrl, err = PlaceholderProvider{DefaultPages: 5}.Mount(MountOptions{
			DocumentID:  "doc-1",
			Title:       "Attention Is All You Need",
			FilePath:    "/tmp/attention.pdf",
			InitialLoc:  Location{Page: 2},
			InitialZoom: 1.25,
			Theme:       ThemeConfig{Mode: "light"},
			Annotations: []Annotation{
				{ID: "a1", Kind: "highlight", Location: Location{Page: 2}, Quote: "scaled dot-product"},
			},
			TOC: []TOCItem{
				{ID: "t1", Label: "Introduction", Location: Location{Page: 1}},
				{ID: "t2", Label: "Model Architecture", Location: Location{Page: 3}},
			},
		})
		if err != nil {
			t.Fatalf("mount placeholder: %v", err)
		}
		ctrl.OnLocation(func(loc Location, pct float64) {
			lastLoc = loc
			lastPct = pct
		})
		ctrl.OnSelection(func(sel Selection) {
			lastSel = sel
		})
	}, 720, 480)

	if !tt.HasText("Attention Is All You Need") || !tt.HasText("页码：2 / 5") {
		t.Fatalf("expected initial page and title, got %q", tt.Texts())
	}

	if err := tt.Click("下一页"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ctrl.Location().Page != 3 || lastLoc.Page != 3 || lastPct < 0.59 {
		t.Fatalf("expected page 3 after Next, got loc=%+v pct=%.2f", lastLoc, lastPct)
	}
	if !tt.HasText("页码：3 / 5") {
		t.Fatalf("expected rendered page 3, got %q", tt.Texts())
	}

	if err := tt.Click("模拟选区"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !lastSel.Active || lastSel.Location.Page != 3 {
		t.Fatalf("expected active selection on page 3, got %+v", lastSel)
	}

	results, err := ctrl.Search("Architecture")
	if err != nil || len(results) != 1 || results[0].Location.Page != 3 {
		t.Fatalf("unexpected search results: %+v, err=%v", results, err)
	}

	ctrl.SetZoom(1.5, false)
	ctrl.SetTheme(ThemeConfig{Mode: "dark"})
	tt.Frame()
	if !tt.HasText("缩放：150%") || !tt.HasText("主题：dark") {
		t.Fatalf("expected updated zoom & theme, got %q", tt.Texts())
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}
