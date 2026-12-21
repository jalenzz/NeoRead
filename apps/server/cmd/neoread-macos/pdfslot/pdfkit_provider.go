package pdfslot

import (
	"fmt"
	"io"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"neoread.local/server/cmd/neoread-macos/modules/pdfkit"
)

// PDFKitProvider mounts the native Apple PDFKit ReaderView inside the current
// MyGo UI container via ui.NativeView and returns a PDFKitController.
type PDFKitProvider struct {
	// NewView overrides pdfkit.NewReaderView in tests.
	NewView func() (pdfkit.ReaderView, error)
	// SkipMountUI skips calling ui.NativeView in headless unit tests.
	SkipMountUI bool
}

// Mount instantiates and embeds the native PDFKit reader view into the active
// MyGo parent container.
func (p PDFKitProvider) Mount(opts MountOptions) (Controller, error) {
	factory := p.NewView
	if factory == nil {
		factory = pdfkit.NewReaderView
	}
	view, err := factory()
	if err != nil {
		return nil, fmt.Errorf("初始化原生 PDFKit 阅读器失败: %w", err)
	}

	if !p.SkipMountUI {
		ui.NativeView(view).Style(s.Width(s.Fill), s.Height(s.Fill))
	}

	ctrl := &PDFKitController{
		view: view,
	}

	// Apply initial rendering preferences before opening so the first painted
	// tile uses the right theme, figure fallback blocks, and pinned card setting.
	ctrl.SetTheme(opts.Theme)
	opacity := opts.CardOpacity
	if opacity <= 0 {
		opacity = 0.85
	}
	ctrl.SetAlwaysShowCards(opts.AlwaysShowCards, opacity)
	if len(opts.Blocks) > 0 {
		ctrl.SetBlocks(opts.Blocks)
	}
	if len(opts.Annotations) > 0 {
		ctrl.SetAnnotations(opts.Annotations)
	}

	if path := strings.TrimSpace(opts.FilePath); path != "" {
		if err := ctrl.Open(path); err != nil {
			_ = ctrl.Close()
			return nil, fmt.Errorf("打开 PDF 失败: %w", err)
		}
	}

	initialZoom := opts.InitialZoom
	if initialZoom <= 0 {
		initialZoom = 1.0
	}
	ctrl.SetZoom(initialZoom, opts.FitWidth)

	if opts.InitialLoc.Page > 1 || opts.InitialLoc.HasXY || len(opts.InitialLoc.Rects) > 0 {
		_ = ctrl.GoTo(opts.InitialLoc)
	}

	return ctrl, nil
}

// PDFKitController adapts pdfkit.ReaderView to pdfslot.Controller and RichController.
type PDFKitController struct {
	mu     sync.RWMutex
	view   pdfkit.ReaderView
	closed bool
}

var _ RichController = (*PDFKitController)(nil)

func (c *PDFKitController) activeView() pdfkit.ReaderView {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.closed {
		return nil
	}
	return c.view
}

func (c *PDFKitController) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	v := c.view
	c.view = nil
	c.mu.Unlock()
	if v != nil {
		return v.Close()
	}
	return nil
}

func (c *PDFKitController) Open(path string) error {
	v := c.activeView()
	if v == nil {
		return fmt.Errorf("pdfkit controller is closed")
	}
	return v.Open(path)
}

func (c *PDFKitController) PageCount() int {
	v := c.activeView()
	if v == nil {
		return 0
	}
	return v.PageCount()
}

func (c *PDFKitController) Location() Location {
	v := c.activeView()
	if v == nil {
		return Location{Page: 1}
	}
	return fromNativeLocation(v.Location())
}

func (c *PDFKitController) GoTo(loc Location) error {
	v := c.activeView()
	if v == nil {
		return nil
	}
	return v.GoTo(toNativeLocation(loc))
}

func (c *PDFKitController) JumpToAnnotation(loc Location) error {
	v := c.activeView()
	if v == nil {
		return nil
	}
	return v.JumpToAnnotation(toNativeLocation(loc))
}

func (c *PDFKitController) Next() error {
	v := c.activeView()
	if v == nil {
		return nil
	}
	return v.Next()
}

func (c *PDFKitController) Previous() error {
	v := c.activeView()
	if v == nil {
		return nil
	}
	return v.Previous()
}

func (c *PDFKitController) SetTheme(theme ThemeConfig) {
	v := c.activeView()
	if v == nil {
		return
	}
	v.SetTheme(toNativeTheme(theme))
}

func (c *PDFKitController) SetZoom(zoom float64, fitWidth bool) {
	v := c.activeView()
	if v == nil {
		return
	}
	v.SetZoom(zoom, fitWidth)
}

func (c *PDFKitController) CurrentZoom() float64 {
	v := c.activeView()
	if v == nil {
		return 1.0
	}
	return v.CurrentZoom()
}

func (c *PDFKitController) GetTOC() ([]TOCItem, error) {
	v := c.activeView()
	if v == nil {
		return nil, nil
	}
	items, err := v.GetTOC()
	if err != nil {
		return nil, err
	}
	return fromNativeTOC(items), nil
}

func (c *PDFKitController) Search(query string) ([]SearchResult, error) {
	v := c.activeView()
	if v == nil {
		return nil, nil
	}
	hits, err := v.Search(query)
	if err != nil {
		return nil, err
	}
	return fromNativeSearch(hits), nil
}

func (c *PDFKitController) GetSelection() Selection {
	v := c.activeView()
	if v == nil {
		return Selection{}
	}
	return fromNativeSelection(v.GetSelection())
}

func (c *PDFKitController) ClearSelection() {
	v := c.activeView()
	if v == nil {
		return
	}
	v.ClearSelection()
}

func (c *PDFKitController) SetAnnotations(annotations []Annotation) {
	v := c.activeView()
	if v == nil {
		return
	}
	v.SetAnnotations(toNativeAnnotations(annotations))
}

func (c *PDFKitController) FlashLocation(loc Location, quote string) {
	v := c.activeView()
	if v == nil {
		return
	}
	v.FlashLocation(toNativeLocation(loc), quote)
}

func (c *PDFKitController) ExportPDF(outputPath string, annotations []Annotation, toc []TOCItem, includeOutline bool) (ExportResult, error) {
	v := c.activeView()
	if v == nil {
		return ExportResult{}, fmt.Errorf("pdfkit controller is closed")
	}
	res, err := v.ExportPDF(outputPath, toNativeAnnotations(annotations), toNativeTOC(toc), includeOutline)
	if err != nil {
		return ExportResult{}, err
	}
	return ExportResult{
		ExportedAnnotations: res.ExportedAnnotations,
		SkippedAnnotations:  res.SkippedAnnotations,
		ExportedOutlines:    res.ExportedOutlines,
		OutputBytes:         res.OutputBytes,
	}, nil
}

func (c *PDFKitController) SetBlocks(blocks []Block) {
	v := c.activeView()
	if v == nil {
		return
	}
	v.SetBlocks(toNativeBlocks(blocks))
}

func (c *PDFKitController) SetAlwaysShowCards(enabled bool, opacity float64) {
	v := c.activeView()
	if v == nil {
		return
	}
	v.SetAlwaysShowCards(enabled, opacity)
}

func (c *PDFKitController) FocusBlock(blockID string, layout string) error {
	v := c.activeView()
	if v == nil {
		return nil
	}
	return v.FocusBlock(blockID, layout)
}

func (c *PDFKitController) RenderBlockImage(blockID string, width int) ([]byte, error) {
	v := c.activeView()
	if v == nil {
		return nil, fmt.Errorf("pdfkit controller is closed")
	}
	return v.RenderBlockImage(blockID, width)
}

func (c *PDFKitController) OnLocation(fn func(loc Location, percentage float64)) io.Closer {
	v := c.activeView()
	if v == nil || fn == nil {
		return noopCloser{}
	}
	return v.OnLocation(func(loc pdfkit.Location, pct float64) {
		fn(fromNativeLocation(loc), pct)
	})
}

func (c *PDFKitController) OnZoom(fn func(zoom float64, fitWidth bool)) io.Closer {
	v := c.activeView()
	if v == nil || fn == nil {
		return noopCloser{}
	}
	return v.OnZoom(func(zoom float64, fitWidth bool, _ string) {
		fn(zoom, fitWidth)
	})
}

func (c *PDFKitController) OnSelection(fn func(sel Selection)) io.Closer {
	v := c.activeView()
	if v == nil || fn == nil {
		return noopCloser{}
	}
	return v.OnSelection(func(sel pdfkit.Selection) {
		fn(fromNativeSelection(sel))
	})
}

func (c *PDFKitController) OnAnnotationClick(fn func(ids []string)) io.Closer {
	v := c.activeView()
	if v == nil || fn == nil {
		return noopCloser{}
	}
	return v.OnAnnotationClick(func(target pdfkit.AnnotationTarget) {
		if target.Active && len(target.IDs) > 0 {
			fn(append([]string(nil), target.IDs...))
		}
	})
}

func (c *PDFKitController) OnExternalLink(fn func(rawURL string)) io.Closer {
	v := c.activeView()
	if v == nil || fn == nil {
		return noopCloser{}
	}
	return v.OnExternalLink(fn)
}

func (c *PDFKitController) OnAnnotationHover(fn func(ids []string)) io.Closer {
	v := c.activeView()
	if v == nil || fn == nil {
		return noopCloser{}
	}
	return v.OnAnnotationHover(func(target pdfkit.AnnotationTarget) {
		if target.Active && len(target.IDs) > 0 {
			fn(append([]string(nil), target.IDs...))
			return
		}
		fn(nil)
	})
}

func (c *PDFKitController) OnAnnotationCardChanged(fn func(id string, card AnnotationCard)) io.Closer {
	v := c.activeView()
	if v == nil || fn == nil {
		return noopCloser{}
	}
	return v.OnAnnotationCardChanged(func(id string, card pdfkit.AnnotationCard) {
		fn(id, fromNativeCard(card))
	})
}

func (c *PDFKitController) OnBlockAction(fn func(blockID string, action string)) io.Closer {
	v := c.activeView()
	if v == nil || fn == nil {
		return noopCloser{}
	}
	return v.OnBlockAction(fn)
}

func (c *PDFKitController) OnBlockFocus(fn func(blockID string)) io.Closer {
	v := c.activeView()
	if v == nil || fn == nil {
		return noopCloser{}
	}
	return v.OnBlockFocus(fn)
}

func (c *PDFKitController) OnInternalLink(fn func(origin Location)) io.Closer {
	v := c.activeView()
	if v == nil || fn == nil {
		return noopCloser{}
	}
	return v.OnInternalLink(func(origin pdfkit.Location) {
		fn(fromNativeLocation(origin))
	})
}

type noopCloser struct{}

func (noopCloser) Close() error { return nil }

// --- Type conversion helpers ---

func toNativeRects(in []Rect) []pdfkit.Rect {
	if len(in) == 0 {
		return nil
	}
	out := make([]pdfkit.Rect, len(in))
	for i, r := range in {
		out[i] = pdfkit.Rect{X: r.X, Y: r.Y, Width: r.Width, Height: r.Height}
	}
	return out
}

func fromNativeRects(in []pdfkit.Rect) []Rect {
	if len(in) == 0 {
		return nil
	}
	out := make([]Rect, len(in))
	for i, r := range in {
		out[i] = Rect{X: r.X, Y: r.Y, Width: r.Width, Height: r.Height}
	}
	return out
}

func toNativeLocation(loc Location) pdfkit.Location {
	page := loc.Page
	if page < 1 {
		page = 1
	}
	return pdfkit.Location{
		Page:  page,
		X:     loc.X,
		Y:     loc.Y,
		HasXY: loc.HasXY,
		Quote: loc.Quote,
		Rects: toNativeRects(loc.Rects),
	}
}

func fromNativeLocation(loc pdfkit.Location) Location {
	page := loc.Page
	if page < 1 {
		page = 1
	}
	return Location{
		Page:  page,
		X:     loc.X,
		Y:     loc.Y,
		HasXY: loc.HasXY,
		Quote: loc.Quote,
		Rects: fromNativeRects(loc.Rects),
	}
}

func toNativeTheme(theme ThemeConfig) pdfkit.ThemeConfig {
	mode := strings.TrimSpace(theme.Mode)
	if mode == "" {
		mode = "light"
	}
	contrast := strings.TrimSpace(theme.DarkContrast)
	if contrast == "" {
		contrast = "soft"
	}
	imgMode := strings.TrimSpace(theme.DarkImageMode)
	if imgMode == "" {
		imgMode = "preserve"
	}
	return pdfkit.ThemeConfig{
		Mode:          mode,
		DarkContrast:  contrast,
		DarkImageMode: imgMode,
		Zoom:          1.0,
	}
}

func toNativeAnnotations(in []Annotation) []pdfkit.Annotation {
	out := make([]pdfkit.Annotation, len(in))
	for i, a := range in {
		out[i] = pdfkit.Annotation{
			ID:            a.ID,
			Kind:          a.Kind,
			Location:      toNativeLocation(a.Location),
			Quote:         a.Quote,
			Note:          a.Note,
			Color:         a.Color,
			FigureBlockID: a.FigureBlockID,
			Card: pdfkit.AnnotationCard{
				HasPageOffset: a.Card.HasPageOffset,
				PageX:         a.Card.PageX,
				PageY:         a.Card.PageY,
				Width:         a.Card.Width,
				Height:        a.Card.Height,
			},
		}
	}
	return out
}

func toNativeBlocks(in []Block) []pdfkit.PDFBlock {
	out := make([]pdfkit.PDFBlock, len(in))
	for i, b := range in {
		var lines []pdfkit.OCRLine
		if len(b.OCRLines) > 0 {
			lines = make([]pdfkit.OCRLine, len(b.OCRLines))
			for j, l := range b.OCRLines {
				lines[j] = pdfkit.OCRLine{
					Text: l.Text,
					Bounds: pdfkit.Rect{
						X: l.Bounds.X, Y: l.Bounds.Y, Width: l.Bounds.Width, Height: l.Bounds.Height,
					},
				}
			}
		}
		out[i] = pdfkit.PDFBlock{
			ID:       b.ID,
			Page:     b.Page,
			Label:    b.Label,
			Bounds:   pdfkit.Rect{X: b.Bounds.X, Y: b.Bounds.Y, Width: b.Bounds.Width, Height: b.Bounds.Height},
			Text:     b.Text,
			OCR:      b.OCR,
			OCRLines: lines,
			IsImage:  b.IsImage,
			Caption:  b.Caption,
		}
	}
	return out
}

func toNativeTOC(in []TOCItem) []pdfkit.TOCItem {
	out := make([]pdfkit.TOCItem, len(in))
	for i, item := range in {
		out[i] = pdfkit.TOCItem{
			ID:       item.ID,
			ParentID: item.ParentID,
			Depth:    item.Depth,
			Label:    item.Label,
			Location: toNativeLocation(item.Location),
		}
	}
	return out
}

func fromNativeTOC(in []pdfkit.TOCItem) []TOCItem {
	out := make([]TOCItem, len(in))
	for i, item := range in {
		out[i] = TOCItem{
			ID:       item.ID,
			ParentID: item.ParentID,
			Depth:    item.Depth,
			Label:    item.Label,
			Location: fromNativeLocation(item.Location),
		}
	}
	return out
}

func fromNativeSearch(in []pdfkit.SearchResult) []SearchResult {
	out := make([]SearchResult, len(in))
	for i, hit := range in {
		out[i] = SearchResult{
			ID:       hit.ID,
			Excerpt:  hit.Excerpt,
			Location: fromNativeLocation(hit.Location),
			BlockID:  hit.BlockID,
			FromOCR:  hit.FromOCR,
		}
	}
	return out
}

func fromNativeSelection(sel pdfkit.Selection) Selection {
	return Selection{
		Active:        sel.Active,
		Text:          sel.Text,
		ContextBefore: sel.ContextBefore,
		ContextAfter:  sel.ContextAfter,
		Location:      fromNativeLocation(sel.Location),
		FromOCR:       sel.FromOCR,
	}
}

func fromNativeCard(card pdfkit.AnnotationCard) AnnotationCard {
	return AnnotationCard{
		HasPageOffset: card.HasPageOffset,
		PageX:         card.PageX,
		PageY:         card.PageY,
		Width:         card.Width,
		Height:        card.Height,
	}
}
