package pdfslot

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/egoist/mygo/native"
	"neoread.local/server/cmd/neoread-macos/modules/pdfkit"
)

type fakeReaderView struct {
	native.View

	openPath       string
	openErr        error
	closed         bool
	closeCount     int
	pages          int
	loc            pdfkit.Location
	zoom           float64
	fitWidth       bool
	theme          pdfkit.ThemeConfig
	toc            []pdfkit.TOCItem
	searchHits     []pdfkit.SearchResult
	selection      pdfkit.Selection
	annotations    []pdfkit.Annotation
	blocks         []pdfkit.PDFBlock
	alwaysCards    bool
	cardOpacity    float64
	focusedBlock   string
	flashedQuote   string
	blockPNG       []byte
	exportResult   pdfkit.ExportResult
	exportPath     string
	exportAnns     []pdfkit.Annotation
	exportTOC      []pdfkit.TOCItem
	exportOutlines bool

	onLocation    func(pdfkit.Location, float64)
	onZoom        func(float64, bool, string)
	onSelection   func(pdfkit.Selection)
	onAnnClick    func(pdfkit.AnnotationTarget)
	onAnnHover    func(pdfkit.AnnotationTarget)
	onExternal    func(string)
	onCardChanged func(string, pdfkit.AnnotationCard)
	onBlockAction func(string, string)
	onBlockFocus  func(string)
	onInternal    func(pdfkit.Location)
}

func (f *fakeReaderView) Close() error {
	f.closed = true
	f.closeCount++
	return nil
}
func (f *fakeReaderView) Open(path string) error {
	if f.openErr != nil {
		return f.openErr
	}
	f.openPath = path
	if f.pages == 0 {
		f.pages = 8
	}
	return nil
}
func (f *fakeReaderView) CloseDocument()                       { f.openPath = "" }
func (f *fakeReaderView) PageCount() int                       { return f.pages }
func (f *fakeReaderView) Location() pdfkit.Location            { return f.loc }
func (f *fakeReaderView) GoTo(loc pdfkit.Location) error       { f.loc = loc; return nil }
func (f *fakeReaderView) JumpToAnnotation(loc pdfkit.Location) error {
	f.loc = loc
	return nil
}
func (f *fakeReaderView) Next() error {
	if f.loc.Page < f.pages {
		f.loc.Page++
	}
	return nil
}
func (f *fakeReaderView) Previous() error {
	if f.loc.Page > 1 {
		f.loc.Page--
	}
	return nil
}
func (f *fakeReaderView) GetTOC() ([]pdfkit.TOCItem, error) { return f.toc, nil }
func (f *fakeReaderView) Search(_ string) ([]pdfkit.SearchResult, error) {
	return f.searchHits, nil
}
func (f *fakeReaderView) SetTheme(theme pdfkit.ThemeConfig) { f.theme = theme }
func (f *fakeReaderView) SetZoom(zoom float64, fitWidth bool) {
	f.zoom = zoom
	f.fitWidth = fitWidth
}
func (f *fakeReaderView) CurrentZoom() float64                      { return f.zoom }
func (f *fakeReaderView) CaptureSourceZoom()                        {}
func (f *fakeReaderView) RestoreSourceZoom(string) bool             { return false }
func (f *fakeReaderView) DiscardSourceZoom()                        {}
func (f *fakeReaderView) GetSelection() pdfkit.Selection            { return f.selection }
func (f *fakeReaderView) ClearSelection()                           { f.selection = pdfkit.Selection{} }
func (f *fakeReaderView) SetBlocks(blocks []pdfkit.PDFBlock)        { f.blocks = blocks }
func (f *fakeReaderView) SetSearchBlocks([]string)                  {}
func (f *fakeReaderView) SetAnnotations(anns []pdfkit.Annotation)   { f.annotations = anns }
func (f *fakeReaderView) SetAlwaysShowCards(e bool, o float64)      { f.alwaysCards, f.cardOpacity = e, o }
func (f *fakeReaderView) HoverBlock(string)                         {}
func (f *fakeReaderView) FocusBlock(id string, _ string) error      { f.focusedBlock = id; return nil }
func (f *fakeReaderView) CancelBlockFocus()                         { f.focusedBlock = "" }
func (f *fakeReaderView) FocusReference(pdfkit.Location, string) bool { return false }
func (f *fakeReaderView) FollowBlock(pdfkit.ReadingAnchor) error    { return nil }
func (f *fakeReaderView) FocusSentences(string, []string, bool)     {}
func (f *fakeReaderView) MatchSentences(pdfkit.Location, string, []string) []int {
	return nil
}
func (f *fakeReaderView) ResolveCitation(string, string) (pdfkit.Location, error) {
	return pdfkit.Location{}, nil
}
func (f *fakeReaderView) PreviewLocation(pdfkit.Location, int) (pdfkit.LinkPreview, error) {
	return pdfkit.LinkPreview{}, nil
}
func (f *fakeReaderView) RenderBlockImage(_ string, _ int) ([]byte, error) {
	return f.blockPNG, nil
}
func (f *fakeReaderView) ExportPDF(outputPath string, annotations []pdfkit.Annotation, toc []pdfkit.TOCItem, includeOutline bool) (pdfkit.ExportResult, error) {
	f.exportPath = outputPath
	f.exportAnns = annotations
	f.exportTOC = toc
	f.exportOutlines = includeOutline
	return f.exportResult, nil
}
func (f *fakeReaderView) FlashLocation(loc pdfkit.Location, quote string) {
	f.loc = loc
	f.flashedQuote = quote
}
func (f *fakeReaderView) OnLocation(fn func(pdfkit.Location, float64)) io.Closer {
	f.onLocation = fn
	return noopCloser{}
}
func (f *fakeReaderView) OnZoom(fn func(float64, bool, string)) io.Closer {
	f.onZoom = fn
	return noopCloser{}
}
func (f *fakeReaderView) OnInternalLink(fn func(pdfkit.Location)) io.Closer {
	f.onInternal = fn
	return noopCloser{}
}
func (f *fakeReaderView) OnExternalLink(fn func(string)) io.Closer {
	f.onExternal = fn
	return noopCloser{}
}
func (f *fakeReaderView) OnSelection(fn func(pdfkit.Selection)) io.Closer {
	f.onSelection = fn
	return noopCloser{}
}
func (f *fakeReaderView) OnAnnotationClick(fn func(pdfkit.AnnotationTarget)) io.Closer {
	f.onAnnClick = fn
	return noopCloser{}
}
func (f *fakeReaderView) OnAnnotationHover(fn func(pdfkit.AnnotationTarget)) io.Closer {
	f.onAnnHover = fn
	return noopCloser{}
}
func (f *fakeReaderView) OnAnnotationCardChanged(fn func(string, pdfkit.AnnotationCard)) io.Closer {
	f.onCardChanged = fn
	return noopCloser{}
}
func (f *fakeReaderView) OnBlockHover(func(string)) io.Closer { return noopCloser{} }
func (f *fakeReaderView) OnBlockFocus(fn func(string)) io.Closer {
	f.onBlockFocus = fn
	return noopCloser{}
}
func (f *fakeReaderView) OnBlockAction(fn func(string, string)) io.Closer {
	f.onBlockAction = fn
	return noopCloser{}
}
func (f *fakeReaderView) OnReadingAnchor(func(pdfkit.ReadingAnchor)) io.Closer { return noopCloser{} }
func (f *fakeReaderView) OnLinkPreview(func(pdfkit.LinkPreview)) io.Closer     { return noopCloser{} }
func (f *fakeReaderView) OnPaperProbe(func(pdfkit.PaperProbeResult)) io.Closer { return noopCloser{} }

func TestPDFKitProviderMountAndFullDelegation(t *testing.T) {
	fake := &fakeReaderView{
		pages: 10,
		toc: []pdfkit.TOCItem{
			{ID: "t1", Depth: 0, Label: "Intro", Location: pdfkit.Location{Page: 1}},
		},
		searchHits: []pdfkit.SearchResult{
			{ID: "h1", Excerpt: "Optical OCR", Location: pdfkit.Location{Page: 4}, BlockID: "b1", FromOCR: true},
		},
		blockPNG: []byte("\x89PNG\r\n\x1a\nfake"),
		exportResult: pdfkit.ExportResult{
			ExportedAnnotations: 1,
			ExportedOutlines:    1,
			OutputBytes:         2048,
		},
	}

	provider := PDFKitProvider{
		NewView:     func() (pdfkit.ReaderView, error) { return fake, nil },
		SkipMountUI: true,
	}

	ctrl, err := provider.Mount(MountOptions{
		DocumentID:  "doc-1",
		FilePath:    "/tmp/paper.pdf",
		InitialLoc:  Location{Page: 3, X: 0.1, Y: 0.2, HasXY: true},
		InitialZoom: 1.25,
		FitWidth:    false,
		Theme:       ThemeConfig{Mode: "dark", DarkContrast: "high", DarkImageMode: "preserve"},
		AlwaysShowCards: true,
		CardOpacity:     0.9,
		Blocks: []Block{{
			ID: "b1", Page: 4, Label: "figure", IsImage: true, OCR: true,
			Bounds:   Rect{X: 0.1, Y: 0.2, Width: 0.5, Height: 0.3},
			OCRLines: []OCRLine{{Text: "Optical OCR", Bounds: Rect{X: 0.1, Y: 0.2, Width: 0.4, Height: 0.03}}},
		}},
		Annotations: []Annotation{{
			ID: "a1", Kind: "note", Quote: "q", Note: "n", Color: "#93c5fd",
			Location: Location{Page: 3, Rects: []Rect{{X: 0.1, Y: 0.2, Width: 0.2, Height: 0.02}}},
			Card:     AnnotationCard{HasPageOffset: true, PageX: 12, PageY: -8, Width: 220, Height: 140},
		}},
	})
	if err != nil {
		t.Fatalf("Mount failed: %v", err)
	}

	rich, ok := ctrl.(RichController)
	if !ok {
		t.Fatalf("PDFKitController must implement RichController")
	}
	if fake.openPath != "/tmp/paper.pdf" || fake.loc.Page != 3 {
		t.Fatalf("unexpected open/loc state: path=%q loc=%+v", fake.openPath, fake.loc)
	}
	if fake.theme.Mode != "dark" || fake.theme.DarkContrast != "high" || !fake.alwaysCards || fake.cardOpacity != 0.9 {
		t.Fatalf("unexpected theme/card state: theme=%+v always=%v op=%v", fake.theme, fake.alwaysCards, fake.cardOpacity)
	}
	if len(fake.blocks) != 1 || !fake.blocks[0].IsImage || len(fake.blocks[0].OCRLines) != 1 {
		t.Fatalf("unexpected native blocks: %+v", fake.blocks)
	}
	if len(fake.annotations) != 1 || !fake.annotations[0].Card.HasPageOffset || fake.annotations[0].Card.Width != 220 {
		t.Fatalf("unexpected native annotations: %+v", fake.annotations)
	}

	toc, err := ctrl.GetTOC()
	if err != nil || len(toc) != 1 || toc[0].Label != "Intro" {
		t.Fatalf("GetTOC = %+v, err=%v", toc, err)
	}
	hits, err := ctrl.Search("Optical")
	if err != nil || len(hits) != 1 || !hits[0].FromOCR || hits[0].BlockID != "b1" {
		t.Fatalf("Search = %+v, err=%v", hits, err)
	}

	png, err := rich.RenderBlockImage("b1", 1000)
	if err != nil || !bytes.Equal(png, fake.blockPNG) {
		t.Fatalf("RenderBlockImage mismatch: err=%v len=%d", err, len(png))
	}

	res, err := ctrl.ExportPDF("/tmp/out.pdf", []Annotation{{ID: "a1", Kind: "highlight"}}, toc, true)
	if err != nil || res.ExportedAnnotations != 1 || res.ExportedOutlines != 1 || !fake.exportOutlines {
		t.Fatalf("ExportPDF mismatch: res=%+v err=%v", res, err)
	}

	// Event forwarding checks
	var gotCardID string
	var gotCard AnnotationCard
	rich.OnAnnotationCardChanged(func(id string, card AnnotationCard) {
		gotCardID = id
		gotCard = card
	})
	fake.onCardChanged("a1", pdfkit.AnnotationCard{HasPageOffset: true, PageX: 30, PageY: 14, Width: 260, Height: 180})
	if gotCardID != "a1" || gotCard.PageX != 30 || gotCard.Width != 260 {
		t.Fatalf("OnAnnotationCardChanged mismatch: id=%q card=%+v", gotCardID, gotCard)
	}

	var gotActionBlock, gotAction string
	rich.OnBlockAction(func(blockID, action string) {
		gotActionBlock, gotAction = blockID, action
	})
	fake.onBlockAction("b1", "preview")
	if gotActionBlock != "b1" || gotAction != "preview" {
		t.Fatalf("OnBlockAction mismatch: %q %q", gotActionBlock, gotAction)
	}

	var gotClicked []string
	ctrl.OnAnnotationClick(func(ids []string) { gotClicked = ids })
	fake.onAnnClick(pdfkit.AnnotationTarget{Active: true, IDs: []string{"a1"}})
	if len(gotClicked) != 1 || gotClicked[0] != "a1" {
		t.Fatalf("OnAnnotationClick mismatch: %+v", gotClicked)
	}

	var gotHovered []string
	rich.OnAnnotationHover(func(ids []string) { gotHovered = ids })
	fake.onAnnHover(pdfkit.AnnotationTarget{Active: true, IDs: []string{"a1"}})
	if len(gotHovered) != 1 || gotHovered[0] != "a1" {
		t.Fatalf("OnAnnotationHover active mismatch: %+v", gotHovered)
	}
	fake.onAnnHover(pdfkit.AnnotationTarget{Active: false})
	if len(gotHovered) != 0 {
		t.Fatalf("OnAnnotationHover clear mismatch: %+v", gotHovered)
	}

	var gotOrigin Location
	rich.OnInternalLink(func(origin Location) { gotOrigin = origin })
	fake.onInternal(pdfkit.Location{Page: 3, HasXY: true, X: 0.2, Y: 0.4})
	if gotOrigin.Page != 3 || !gotOrigin.HasXY {
		t.Fatalf("OnInternalLink mismatch: %+v", gotOrigin)
	}

	// Idempotent Close and post-close safety.
	if err := ctrl.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := ctrl.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if fake.closeCount != 1 {
		t.Fatalf("expected exactly 1 Close on native view, got %d", fake.closeCount)
	}
	if ctrl.PageCount() != 0 {
		t.Fatalf("expected PageCount()==0 after Close")
	}
}

func TestPDFKitProviderMountClosesViewOnOpenFailure(t *testing.T) {
	fake := &fakeReaderView{openErr: errors.New("corrupt pdf")}
	provider := PDFKitProvider{
		NewView:     func() (pdfkit.ReaderView, error) { return fake, nil },
		SkipMountUI: true,
	}
	_, err := provider.Mount(MountOptions{FilePath: "/tmp/bad.pdf"})
	if err == nil {
		t.Fatal("expected error when Open fails")
	}
	if !fake.closed {
		t.Fatal("expected native view to be closed when Open fails")
	}
}
