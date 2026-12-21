// Package pdfkit wraps Apple's PDFKit framework as a MyGo native module for
// the pure-native macOS NeoRead shell. It exposes:
//   - ReaderView: an embeddable native.View (NSView) mounted directly via
//     ui.NativeView inside the MyGo reading workspace.
//   - Tools: headless PDFKit operations usable both in app code and go test.
package pdfkit

import (
	"io"

	"github.com/egoist/mygo/native"
)

// Rect is a normalized rectangle in displayed-page coordinates:
// origin at top-left, x/y/width/height in [0, 1], accounting for /Rotate and CropBox.
type Rect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Location mirrors NeoRead's PDFLocation (1-based page, normalized top-left x/y and rects).
type Location struct {
	Page  int     `json:"page"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	HasXY bool    `json:"hasXY"`
	Quote string  `json:"quote,omitempty"`
	Rects []Rect  `json:"rects,omitempty"`
}

// SelectionAnchor is a transient viewport-space anchor (top-left origin in reader view points).
type SelectionAnchor struct {
	X      float64 `json:"x"`
	Top    float64 `json:"top"`
	Bottom float64 `json:"bottom"`
	First  float64 `json:"first"`
}

// Selection mirrors NeoRead's ReaderSelection.
type Selection struct {
	Active        bool            `json:"active"`
	Text          string          `json:"text"`
	ContextBefore string          `json:"contextBefore,omitempty"`
	ContextAfter  string          `json:"contextAfter,omitempty"`
	Location      Location        `json:"location"`
	Anchor        SelectionAnchor `json:"anchor"`
	FromOCR       bool            `json:"fromOcr,omitempty"`
}

// OCRLine is a recognized line on a scanned page in normalized displayed-page coordinates.
type OCRLine struct {
	Text   string `json:"text"`
	Bounds Rect   `json:"bounds"`
}

// PDFBlock mirrors NeoRead's PDFBlock layout unit.
type PDFBlock struct {
	ID       string    `json:"id"`
	Page     int       `json:"page"`
	Label    string    `json:"label"`
	Bounds   Rect      `json:"bounds"`
	Text     string    `json:"text"`
	OCR      bool      `json:"ocr,omitempty"`
	OCRLines []OCRLine `json:"ocrLines,omitempty"`
	IsImage  bool      `json:"isImage,omitempty"`
	Caption  string    `json:"caption,omitempty"`
}

// AnnotationCard stores per-annotation pinned note card geometry relative to the annotation anchor.
type AnnotationCard struct {
	HasPageOffset bool    `json:"hasPageOffset,omitempty"`
	PageX         float64 `json:"pageX,omitempty"`
	PageY         float64 `json:"pageY,omitempty"`
	Width         float64 `json:"w,omitempty"`
	Height        float64 `json:"h,omitempty"`
}

// Annotation mirrors NeoRead's Annotation for PDF rendering, pinned note cards, and export.
type Annotation struct {
	ID            string         `json:"id"`
	Kind          string         `json:"kind"` // highlight | underline | note | question | bookmark
	Location      Location       `json:"location"`
	Quote         string         `json:"quote"`
	Note          string         `json:"note"`
	Color         string         `json:"color"`
	FigureBlockID string         `json:"figureBlockId,omitempty"`
	Card          AnnotationCard `json:"card,omitempty"`
}

// AnnotationTarget identifies clicked/hovered annotations with an anchor.
type AnnotationTarget struct {
	Active bool            `json:"active"`
	IDs    []string        `json:"ids"`
	Anchor SelectionAnchor `json:"anchor"`
}

// TOCItem represents a flattened outline node.
type TOCItem struct {
	ID       string   `json:"id"`
	ParentID string   `json:"parentId,omitempty"`
	Depth    int      `json:"depth"`
	Label    string   `json:"label"`
	Location Location `json:"location"`
}

// SearchResult represents a text/OCR match inside the PDF.
type SearchResult struct {
	ID       string   `json:"id"`
	Excerpt  string   `json:"excerpt"`
	Location Location `json:"location"`
	BlockID  string   `json:"blockId,omitempty"`
	FromOCR  bool     `json:"fromOcr,omitempty"`
}

// ThemeConfig configures light/sepia/dark rendering for the PDF reader.
type ThemeConfig struct {
	Mode          string  `json:"mode"`          // light | sepia | dark
	DarkContrast  string  `json:"darkContrast"`  // soft | high
	DarkImageMode string  `json:"darkImageMode"` // preserve | invert | adaptive
	Zoom          float64 `json:"zoom,omitempty"`
}

// ReadingAnchor identifies the reading center inside a PDFBlock for bilingual sync.
type ReadingAnchor struct {
	BlockID  string  `json:"blockId"`
	Fraction float64 `json:"fraction"`
}

// LinkPreview contains a cropped PNG preview of a linked/cited destination.
type LinkPreview struct {
	Active   bool            `json:"active"`
	Page     int             `json:"page"`
	Label    string          `json:"label"`
	Location Location        `json:"location"`
	Anchor   SelectionAnchor `json:"anchor"`
	ImagePNG []byte          `json:"imagePng,omitempty"`
	Ratio    float64         `json:"ratio"`
}

// FigureLinkHit describes an interactive figure/table reference span on a page.
type FigureLinkHit struct {
	Label         string `json:"label"`
	TargetBlockID string `json:"targetBlockId"`
	TargetPage    int    `json:"targetPage"`
	Page          int    `json:"page"`
	Rect          Rect   `json:"rect"`
}

// PaperProbeResult reports the 16x16 white-paper luminance probe and image preservation stats.
type PaperProbeResult struct {
	Page                 int     `json:"page"`
	IsLightPaper         bool    `json:"isLightPaper"`
	MeanLuminance        float64 `json:"meanLuminance"`
	DetectedImageRects   int     `json:"detectedImageRects"`
	RecommendedBlendMode string  `json:"recommendedBlendMode"` // multiply | screen
}

// ExportResult summarizes a PDF annotation/outline export.
type ExportResult struct {
	ExportedAnnotations int `json:"exportedAnnotations"`
	SkippedAnnotations  int `json:"skippedAnnotations"`
	ExportedOutlines    int `json:"exportedOutlines"`
	OutputBytes         int `json:"outputBytes"`
}

// ExportVerification reports annotations and outlines read back from an exported PDF.
type ExportVerification struct {
	AnnotationCount    int      `json:"annotationCount"`
	AnnotationSubtypes []string `json:"annotationSubtypes"`
	AnnotationComments []string `json:"annotationComments"`
	OutlineCount       int      `json:"outlineCount"`
	OutlineLabels      []string `json:"outlineLabels"`
}

// TestPDFBundle holds paths to synthetic PDFs generated for automated Go tests.
type TestPDFBundle struct {
	PaperPDFPath       string `json:"paperPdfPath"`
	ScannedPDFPath     string `json:"scannedPdfPath"`
	RotatedPDFPath     string `json:"rotatedPdfPath"`
	FormXObjectPDFPath string `json:"formXObjectPdfPath"`
}

// ReaderView is an embeddable AppKit PDFKit view hosted directly inside MyGo's
// native UI via ui.NativeView.
//
//mygo:native
type ReaderView interface {
	native.View
	io.Closer

	// Document lifecycle
	Open(path string) error
	CloseDocument()
	PageCount() int

	// Navigation
	Location() Location
	GoTo(loc Location) error
	JumpToAnnotation(loc Location) error
	Next() error
	Previous() error
	GetTOC() ([]TOCItem, error)
	Search(query string) ([]SearchResult, error)

	// Theme & zoom/viewport anchor preservation
	SetTheme(theme ThemeConfig)
	SetZoom(zoom float64, fitWidth bool)
	CurrentZoom() float64
	CaptureSourceZoom()
	RestoreSourceZoom(centerMode string) bool
	DiscardSourceZoom()

	// Selection, OCR blocks, annotations & native pinned note cards
	GetSelection() Selection
	ClearSelection()
	SetBlocks(blocks []PDFBlock)
	SetSearchBlocks(blockIDs []string)
	SetAnnotations(annotations []Annotation)
	SetAlwaysShowCards(enabled bool, opacity float64)

	// Block interaction, focus, bilingual sync & sentence alignment
	HoverBlock(blockID string)
	FocusBlock(blockID string, layout string) error
	CancelBlockFocus()
	FocusReference(loc Location, text string) bool
	FollowBlock(anchor ReadingAnchor) error
	FocusSentences(blockID string, sentences []string, scroll bool)
	MatchSentences(loc Location, blockID string, sentences []string) []int

	// Citations, link preview & vector block rendering
	ResolveCitation(blockID string, label string) (Location, error)
	PreviewLocation(loc Location, width int) (LinkPreview, error)
	RenderBlockImage(blockID string, width int) ([]byte, error)

	// Export annotated PDF with optional outline
	ExportPDF(outputPath string, annotations []Annotation, toc []TOCItem, includeOutline bool) (ExportResult, error)

	// Transient navigation feedback
	FlashLocation(loc Location, quote string)

	// Events
	OnLocation(f func(loc Location, percentage float64)) io.Closer
	OnZoom(f func(zoom float64, fitWidth bool, origin string)) io.Closer
	OnInternalLink(f func(origin Location)) io.Closer
	OnExternalLink(f func(url string)) io.Closer
	OnSelection(f func(sel Selection)) io.Closer
	OnAnnotationClick(f func(target AnnotationTarget)) io.Closer
	OnAnnotationHover(f func(target AnnotationTarget)) io.Closer
	OnAnnotationCardChanged(f func(id string, card AnnotationCard)) io.Closer
	OnBlockHover(f func(blockID string)) io.Closer
	OnBlockFocus(f func(blockID string)) io.Closer
	OnBlockAction(f func(blockID string, action string)) io.Closer
	OnReadingAnchor(f func(anchor ReadingAnchor)) io.Closer
	OnLinkPreview(f func(preview LinkPreview)) io.Closer
	OnPaperProbe(f func(probe PaperProbeResult)) io.Closer
}

// Tools exposes headless PDFKit operations usable both in app code and go test.
//
//mygo:native
type Tools interface {
	GenerateTestPDFs(dir string) (TestPDFBundle, error)
	RoundTripRect(path string, page int, rect Rect) (Rect, error)
	ReadTOC(path string) ([]TOCItem, error)
	SearchWithOCR(path string, query string, blocks []PDFBlock) ([]SearchResult, error)
	ExpandSentenceOnPage(path string, page int, word string) (Selection, error)
	SelectOCRRegion(page int, startX float64, startY float64, endX float64, endY float64, blocks []PDFBlock) Selection
	ProbeDarkMode(path string, page int, theme ThemeConfig, blocks []PDFBlock) (PaperProbeResult, error)
	RenderThemedPagePNG(path string, page int, theme ThemeConfig, blocks []PDFBlock, width int) ([]byte, error)
	RenderBlockImageFromFile(path string, block PDFBlock, width int, theme ThemeConfig) ([]byte, error)
	ResolveCitationInFile(path string, blocks []PDFBlock, blockID string, label string) (Location, error)
	FindFigureLinksInFile(path string, page int, blocks []PDFBlock) ([]FigureLinkHit, error)
	LocateSentenceRectsInFile(path string, block PDFBlock, sentence string) ([]Rect, error)
	MatchSentencesInFile(path string, loc Location, block PDFBlock, sentences []string) ([]int, error)
	ExportAnnotatedPDF(srcPath string, outputPath string, annotations []Annotation, toc []TOCItem, includeOutline bool) (ExportResult, error)
	VerifyExportedPDF(path string) (ExportVerification, error)
}
