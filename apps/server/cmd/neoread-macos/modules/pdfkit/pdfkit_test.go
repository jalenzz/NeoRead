package pdfkit_test

import (
	"bytes"
	"image/png"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"neoread.local/server/cmd/neoread-macos/modules/pdfkit"
)

func TestCoordinatesRotationsAndCropBox(t *testing.T) {
	tools, err := pdfkit.NewTools()
	if err != nil {
		t.Skipf("pdfkit native module unavailable on this platform: %v", err)
	}
	bundle, err := tools.GenerateTestPDFs(t.TempDir())
	if err != nil {
		t.Fatalf("GenerateTestPDFs failed: %v", err)
	}
	rect := pdfkit.Rect{X: 0.14, Y: 0.22, Width: 0.36, Height: 0.18}
	for page := 1; page <= 4; page++ {
		got, err := tools.RoundTripRect(bundle.RotatedPDFPath, page, rect)
		if err != nil {
			t.Fatalf("RoundTripRect page %d: %v", page, err)
		}
		const eps = 1e-4
		if math.Abs(got.X-rect.X) > eps || math.Abs(got.Y-rect.Y) > eps ||
			math.Abs(got.Width-rect.Width) > eps || math.Abs(got.Height-rect.Height) > eps {
			t.Fatalf("page %d roundtrip mismatch: in=%+v got=%+v", page, rect, got)
		}
	}
}

func TestRecursiveFormXObjectAndBlockFallbackDarkMode(t *testing.T) {
	tools, err := pdfkit.NewTools()
	if err != nil {
		t.Skipf("pdfkit native module unavailable on this platform: %v", err)
	}
	bundle, err := tools.GenerateTestPDFs(t.TempDir())
	if err != nil {
		t.Fatalf("GenerateTestPDFs failed: %v", err)
	}

	softDark := pdfkit.ThemeConfig{Mode: "dark", DarkContrast: "soft", DarkImageMode: "preserve"}

	// 1. Recursive Form XObject (/Fm0 -> /Im0 with Matrix offset) must be detected automatically.
	probeForm, err := tools.ProbeDarkMode(bundle.FormXObjectPDFPath, 1, softDark, nil)
	if err != nil {
		t.Fatalf("ProbeDarkMode form-xobject failed: %v", err)
	}
	if probeForm.DetectedImageRects < 1 {
		t.Fatalf("expected recursive CGPDFScanner to detect image inside Form XObject, got %+v", probeForm)
	}
	formPNG, err := tools.RenderThemedPagePNG(bundle.FormXObjectPDFPath, 1, softDark, nil, 612)
	if err != nil {
		t.Fatalf("RenderThemedPagePNG form-xobject failed: %v", err)
	}
	formImg, err := png.Decode(bytes.NewReader(formPNG))
	if err != nil {
		t.Fatalf("decode formPNG: %v", err)
	}
	// Margin (10,10) -> graphite ~(47,44,47)
	mr, mg, mb, _ := formImg.At(10, 10).RGBA()
	if (mr>>8) < 30 || (mr>>8) > 65 || (mg>>8) < 28 || (mg>>8) > 62 {
		t.Fatalf("form-xobject margin = (%d,%d,%d), want graphite ~(47,44,47)", mr>>8, mg>>8, mb>>8)
	}
	// Nested image is at PDF x=[220..380], y=[430..530] => top-left y=[262..362].
	fr, fg, fb, _ := formImg.At(260, 300).RGBA()
	if (fr>>8) < 200 || (fg>>8) < 210 || (fb>>8) < 220 {
		t.Fatalf("nested Form XObject image pixel = (%d,%d,%d), expected preserved bright color", fr>>8, fg>>8, fb>>8)
	}

	// 2. Scanned white-paper probe in preserve vs invert mode.
	probeScanPreserve, err := tools.ProbeDarkMode(bundle.ScannedPDFPath, 1, softDark, nil)
	if err != nil {
		t.Fatalf("ProbeDarkMode scanned preserve: %v", err)
	}
	if !probeScanPreserve.IsLightPaper || probeScanPreserve.RecommendedBlendMode != "multiply" {
		t.Fatalf("expected scanned preserve -> light paper + multiply, got %+v", probeScanPreserve)
	}
	probeScanInvert, err := tools.ProbeDarkMode(bundle.ScannedPDFPath, 1, pdfkit.ThemeConfig{
		Mode: "dark", DarkContrast: "soft", DarkImageMode: "invert",
	}, nil)
	if err != nil {
		t.Fatalf("ProbeDarkMode scanned invert: %v", err)
	}
	if probeScanInvert.IsLightPaper || probeScanInvert.RecommendedBlendMode != "screen" {
		t.Fatalf("expected scanned invert -> dark paper + screen, got %+v", probeScanInvert)
	}

	// 3. PDFBlock.isImage fallback adds preservation rects even for pure-vector diagrams.
	fallbackBlock := pdfkit.PDFBlock{
		ID: "vec-fig", Page: 1, Label: "figure", IsImage: true,
		Bounds: pdfkit.Rect{X: 0.1, Y: 0.1, Width: 0.2, Height: 0.15},
	}
	probeWithBlock, err := tools.ProbeDarkMode(bundle.FormXObjectPDFPath, 1, softDark, []pdfkit.PDFBlock{fallbackBlock})
	if err != nil {
		t.Fatalf("ProbeDarkMode with fallback block: %v", err)
	}
	if probeWithBlock.DetectedImageRects < 2 {
		t.Fatalf("expected scanned Form XObject image + PDFBlock fallback (>=2), got %+v", probeWithBlock)
	}
}

func TestOCRWordBoundarySnappingAndSearch(t *testing.T) {
	tools, err := pdfkit.NewTools()
	if err != nil {
		t.Skipf("pdfkit native module unavailable on this platform: %v", err)
	}
	bundle, err := tools.GenerateTestPDFs(t.TempDir())
	if err != nil {
		t.Fatalf("GenerateTestPDFs failed: %v", err)
	}

	blocks := []pdfkit.PDFBlock{
		{
			ID:     "ocr-1",
			Page:   1,
			Label:  "paragraph",
			Bounds: pdfkit.Rect{X: 0.1, Y: 0.15, Width: 0.8, Height: 0.2},
			Text:   "Line 1: Optical character recognition enables selecting scanned text.\n第二行：中文扫描文档选字测试。",
			OCR:    true,
			OCRLines: []pdfkit.OCRLine{
				{
					Text:   "Line 1: Optical character recognition enables selecting scanned text.",
					Bounds: pdfkit.Rect{X: 0.1, Y: 0.20, Width: 0.72, Height: 0.025},
				},
				{
					Text:   "第二行：中文扫描文档选字测试。",
					Bounds: pdfkit.Rect{X: 0.1, Y: 0.25, Width: 0.50, Height: 0.025},
				},
			},
		},
	}

	sel := tools.SelectOCRRegion(1, 0.20, 0.21, 0.44, 0.21, blocks)
	if !sel.Active || !sel.FromOCR {
		t.Fatalf("expected active OCR selection, got %+v", sel)
	}
	if !strings.Contains(sel.Text, "Optical") {
		t.Fatalf("word-boundary snapping failed to keep full word Optical: got %q", sel.Text)
	}
	if strings.HasPrefix(sel.Text, "ptical") {
		t.Fatalf("unexpected mid-word truncation: %q", sel.Text)
	}

	hits, err := tools.SearchWithOCR(bundle.ScannedPDFPath, "中文扫描", blocks)
	if err != nil {
		t.Fatalf("SearchWithOCR failed: %v", err)
	}
	if len(hits) != 1 || !hits[0].FromOCR || hits[0].BlockID != "ocr-1" {
		t.Fatalf("unexpected OCR search hits: %+v", hits)
	}
}

func TestSentenceExpansionFigureLinksCitationsAndVectorCrop(t *testing.T) {
	tools, err := pdfkit.NewTools()
	if err != nil {
		t.Skipf("pdfkit native module unavailable on this platform: %v", err)
	}
	bundle, err := tools.GenerateTestPDFs(t.TempDir())
	if err != nil {
		t.Fatalf("GenerateTestPDFs failed: %v", err)
	}

	sel, err := tools.ExpandSentenceOnPage(bundle.PaperPDFPath, 1, "latency")
	if err != nil || !sel.Active || !strings.Contains(sel.Text, "Fig. 1") {
		t.Fatalf("ExpandSentenceOnPage failed: sel=%+v err=%v", sel, err)
	}

	norm := func(x, y, w, h float64) pdfkit.Rect {
		return pdfkit.Rect{X: x / 612.0, Y: 1.0 - (y+h)/792.0, Width: w / 612.0, Height: h / 792.0}
	}
	blocks := []pdfkit.PDFBlock{
		{ID: "p1-intro", Page: 1, Label: "paragraph", Bounds: norm(54, 510, 240, 170), Text: "See Fig. 1 and citations [1]."},
		{ID: "p1-fig1", Page: 1, Label: "figure", Bounds: norm(318, 520, 240, 130), IsImage: true, Caption: "Fig. 1: Rendering latency chart."},
		{ID: "p2-ref1", Page: 2, Label: "paragraph", Bounds: norm(54, 680, 504, 50), Text: "[1] Apple Developer Documentation."},
	}

	figs, err := tools.FindFigureLinksInFile(bundle.PaperPDFPath, 1, blocks)
	if err != nil || len(figs) == 0 || figs[0].TargetBlockID != "p1-fig1" {
		t.Fatalf("FindFigureLinksInFile failed: figs=%+v err=%v", figs, err)
	}

	citLoc, err := tools.ResolveCitationInFile(bundle.PaperPDFPath, blocks, "p1-intro", "1")
	if err != nil || citLoc.Page != 2 {
		t.Fatalf("ResolveCitationInFile failed: loc=%+v err=%v", citLoc, err)
	}

	pngBytes, err := tools.RenderBlockImageFromFile(bundle.PaperPDFPath, blocks[1], 720, pdfkit.ThemeConfig{Mode: "light"})
	if err != nil {
		t.Fatalf("RenderBlockImageFromFile failed: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(pngBytes)); err != nil {
		t.Fatalf("invalid PNG from RenderBlockImageFromFile: %v", err)
	}

	sentences := []string{
		"Local-first academic readers require precise text selection, responsive zooming, and stable normalized annotation geometry.",
		"In this prototype we evaluate Apple PDFKit against PDF.js across layout blocks, citations [1], and bilingual reading workflows.",
	}
	sRects, err := tools.LocateSentenceRectsInFile(bundle.PaperPDFPath, blocks[0], sentences[1])
	if err != nil || len(sRects) == 0 {
		t.Fatalf("LocateSentenceRectsInFile failed: rects=%d err=%v", len(sRects), err)
	}
	matched, err := tools.MatchSentencesInFile(bundle.PaperPDFPath, pdfkit.Location{Page: 1, Rects: sRects[:1]}, blocks[0], sentences)
	if err != nil || len(matched) != 1 || matched[0] != 1 {
		t.Fatalf("MatchSentencesInFile = %v, err=%v; want [1]", matched, err)
	}
}

func TestExportAnnotatedPDFAndOutlineRoundTrip(t *testing.T) {
	tools, err := pdfkit.NewTools()
	if err != nil {
		t.Skipf("pdfkit native module unavailable on this platform: %v", err)
	}
	dir := t.TempDir()
	bundle, err := tools.GenerateTestPDFs(dir)
	if err != nil {
		t.Fatalf("GenerateTestPDFs failed: %v", err)
	}

	outPath := filepath.Join(dir, "exported.pdf")
	anns := []pdfkit.Annotation{
		{
			ID:    "a1",
			Kind:  "highlight",
			Quote: "prototype",
			Note:  "核心结论",
			Color: "#f6d365",
			Location: pdfkit.Location{
				Page:  1,
				Rects: []pdfkit.Rect{{X: 0.10, Y: 0.20, Width: 0.30, Height: 0.03}},
			},
		},
		{
			ID:    "a2",
			Kind:  "underline",
			Quote: "latency",
			Color: "#93c5fd",
			Location: pdfkit.Location{
				Page:  1,
				Rects: []pdfkit.Rect{{X: 0.10, Y: 0.28, Width: 0.25, Height: 0.03}},
			},
		},
	}
	toc := []pdfkit.TOCItem{
		{ID: "toc-1", Depth: 0, Label: "1. Introduction", Location: pdfkit.Location{Page: 1, HasXY: true, X: 0.08, Y: 0.1}},
		{ID: "toc-1-1", ParentID: "toc-1", Depth: 1, Label: "1.1 Overview", Location: pdfkit.Location{Page: 1, HasXY: true, X: 0.08, Y: 0.3}},
		{ID: "toc-2", Depth: 0, Label: "2. References", Location: pdfkit.Location{Page: 2, HasXY: true, X: 0.08, Y: 0.1}},
	}

	res, err := tools.ExportAnnotatedPDF(bundle.PaperPDFPath, outPath, anns, toc, true)
	if err != nil {
		t.Fatalf("ExportAnnotatedPDF failed: %v", err)
	}
	if res.ExportedAnnotations != 2 || res.ExportedOutlines != 3 || res.OutputBytes <= 0 {
		t.Fatalf("unexpected export result: %+v", res)
	}

	verify, err := tools.VerifyExportedPDF(outPath)
	if err != nil {
		t.Fatalf("VerifyExportedPDF failed: %v", err)
	}
	if verify.AnnotationCount != 2 {
		t.Fatalf("expected 2 exported annotations, got %+v", verify)
	}
	if verify.OutlineCount != 3 {
		t.Fatalf("expected 3 exported outlines, got %+v", verify)
	}
	if len(verify.AnnotationComments) != 1 || verify.AnnotationComments[0] != "核心结论" {
		t.Fatalf("unexpected exported comments: %+v", verify.AnnotationComments)
	}
}
