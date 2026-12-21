// Package pdfslot defines the native PDF reader integration boundary for the
// macOS MyGo shell. The PDFKit Swift module developed on a parallel branch can
// plug into this slot by implementing Provider and Controller without modifying
// the library, tabs, outline, notes, or settings views.
package pdfslot

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Rect is a normalized rectangle in displayed-page coordinates [0, 1].
type Rect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Location mirrors NeoRead's PDFLocation (1-based page with optional normalized coordinates).
type Location struct {
	Page  int     `json:"page"`
	X     float64 `json:"x,omitempty"`
	Y     float64 `json:"y,omitempty"`
	HasXY bool    `json:"hasXY,omitempty"`
	Quote string  `json:"quote,omitempty"`
	Rects []Rect  `json:"rects,omitempty"`
}

// Selection represents an active text selection reported by the PDF reader.
type Selection struct {
	Active        bool     `json:"active"`
	Text          string   `json:"text"`
	ContextBefore string   `json:"contextBefore,omitempty"`
	ContextAfter  string   `json:"contextAfter,omitempty"`
	Location      Location `json:"location"`
	FromOCR       bool     `json:"fromOcr,omitempty"`
}

// TOCItem represents a flattened table-of-contents outline node.
type TOCItem struct {
	ID       string   `json:"id"`
	ParentID string   `json:"parentId,omitempty"`
	Depth    int      `json:"depth"`
	Label    string   `json:"label"`
	Location Location `json:"location"`
}

// SearchResult represents a text match inside the PDF.
type SearchResult struct {
	ID       string   `json:"id"`
	Excerpt  string   `json:"excerpt"`
	Location Location `json:"location"`
	BlockID  string   `json:"blockId,omitempty"`
	FromOCR  bool     `json:"fromOcr,omitempty"`
}

// Annotation is the subset of NeoRead annotation fields displayed by the PDF canvas.
type Annotation struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"` // highlight | underline | note | question | bookmark
	Location Location `json:"location"`
	Quote    string   `json:"quote"`
	Note     string   `json:"note"`
	Color    string   `json:"color"`
}

// ThemeConfig configures light/sepia/dark rendering for the PDF reader.
type ThemeConfig struct {
	Mode          string `json:"mode"`          // light | sepia | dark
	DarkContrast  string `json:"darkContrast"`  // soft | high
	DarkImageMode string `json:"darkImageMode"` // preserve | invert | adaptive
}

// ExportResult summarizes a PDF annotation/outline export.
type ExportResult struct {
	ExportedAnnotations int `json:"exportedAnnotations"`
	SkippedAnnotations  int `json:"skippedAnnotations"`
	ExportedOutlines    int `json:"exportedOutlines"`
	OutputBytes         int `json:"outputBytes"`
}

// MountOptions carries initial document context when the reading host mounts a PDF view.
type MountOptions struct {
	DocumentID  string
	Title       string
	FilePath    string
	InitialLoc  Location
	InitialZoom float64
	FitWidth    bool
	Theme       ThemeConfig
	Annotations []Annotation
	TOC         []TOCItem
}

// Controller drives an already-mounted native PDF reader instance and subscribes
// to its viewport, selection, and link events.
type Controller interface {
	io.Closer

	Open(path string) error
	PageCount() int
	Location() Location
	GoTo(loc Location) error
	JumpToAnnotation(loc Location) error
	Next() error
	Previous() error

	SetTheme(theme ThemeConfig)
	SetZoom(zoom float64, fitWidth bool)
	CurrentZoom() float64

	GetTOC() ([]TOCItem, error)
	Search(query string) ([]SearchResult, error)
	GetSelection() Selection
	ClearSelection()
	SetAnnotations(annotations []Annotation)
	FlashLocation(loc Location, quote string)

	ExportPDF(outputPath string, annotations []Annotation, toc []TOCItem, includeOutline bool) (ExportResult, error)

	OnLocation(fn func(loc Location, percentage float64)) io.Closer
	OnZoom(fn func(zoom float64, fitWidth bool)) io.Closer
	OnSelection(fn func(sel Selection)) io.Closer
	OnAnnotationClick(fn func(ids []string)) io.Closer
	OnExternalLink(fn func(rawURL string)) io.Closer
}

// Provider mounts a native PDF reader view into the current MyGo UI container
// and returns a Controller for the reading host to drive it.
type Provider interface {
	Mount(opts MountOptions) (Controller, error)
}

// PlaceholderProvider mounts a pure-MyGo interactive placeholder widget so the
// reading host (tabs, toolbar, TOC, annotations, notes, export, flush) can run
// and be tested end-to-end before the PDFKit native module is wired in.
type PlaceholderProvider struct {
	DefaultPages int
}

// Mount builds the placeholder widget into the current MyGo parent element.
func (p PlaceholderProvider) Mount(opts MountOptions) (Controller, error) {
	pages := p.DefaultPages
	if pages <= 0 {
		pages = 12
	}
	initialPage := opts.InitialLoc.Page
	if initialPage < 1 {
		initialPage = 1
	}
	if initialPage > pages {
		initialPage = pages
	}
	initialZoom := opts.InitialZoom
	if initialZoom <= 0 {
		initialZoom = 1.0
	}

	ctrl := &PlaceholderController{
		docID:       opts.DocumentID,
		title:       opts.Title,
		filePath:    opts.FilePath,
		pages:       pages,
		loc:         Location{Page: initialPage, X: opts.InitialLoc.X, Y: opts.InitialLoc.Y, HasXY: opts.InitialLoc.HasXY},
		zoom:        initialZoom,
		fitWidth:    opts.FitWidth,
		theme:       opts.Theme,
		toc:         append([]TOCItem(nil), opts.TOC...),
		annotations: append([]Annotation(nil), opts.Annotations...),

		pageSig:        ui.NewSignal(initialPage),
		pagesSig:       ui.NewSignal(pages),
		zoomSig:        ui.NewSignal(initialZoom),
		fitWidthSig:    ui.NewSignal(opts.FitWidth),
		themeSig:       ui.NewSignal(opts.Theme.Mode),
		annotCountSig:  ui.NewSignal(len(opts.Annotations)),
		flashSig:       ui.NewSignal(""),
		pathSig:        ui.NewSignal(opts.FilePath),
		titleSig:       ui.NewSignal(opts.Title),
		selectionSig:   ui.NewSignal(""),
		locationSubs:   map[int]func(Location, float64){},
		zoomSubs:       map[int]func(float64, bool){},
		selectionSubs:  map[int]func(Selection){},
		annotationSubs: map[int]func([]string){},
		linkSubs:       map[int]func(string){},
	}

	c := ui.Current()
	ctrl.post = c.Post

	ctrl.render()
	return ctrl, nil
}

// PlaceholderController is an in-memory, signal-backed Controller implementation.
type PlaceholderController struct {
	mu          sync.Mutex
	docID       string
	title       string
	filePath    string
	pages       int
	loc         Location
	zoom        float64
	fitWidth    bool
	theme       ThemeConfig
	selection   Selection
	toc         []TOCItem
	annotations []Annotation
	closed      bool
	post        func(func())

	pageSig       *ui.Signal[int]
	pagesSig      *ui.Signal[int]
	zoomSig       *ui.Signal[float64]
	fitWidthSig   *ui.Signal[bool]
	themeSig      *ui.Signal[string]
	annotCountSig *ui.Signal[int]
	flashSig      *ui.Signal[string]
	pathSig       *ui.Signal[string]
	titleSig      *ui.Signal[string]
	selectionSig  *ui.Signal[string]

	nextSub        int
	locationSubs   map[int]func(Location, float64)
	zoomSubs       map[int]func(float64, bool)
	selectionSubs  map[int]func(Selection)
	annotationSubs map[int]func([]string)
	linkSubs       map[int]func(string)
}

var (
	slotSurface = s.Of(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Align(s.Center), s.Justify(s.Center),
		s.Padding(16),
		s.Background(s.LightDark(s.Hex("#f6f5f1"), s.Hex("#1b1a1c"))),
	)
	slotCard = s.Of(
		s.Width(s.Fill),
		s.MaxWidth(480),
		s.Padding(20),
		s.Gap(10),
		s.Radius(12),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Background(s.Palette.Background),
	)
	slotTitle = s.Of(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
	slotMuted = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	slotMono  = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true), s.MaxLines(1), s.Ellipsis("…"), s.Width(s.Fill))
)

func (c *PlaceholderController) render() {
	ui.Column().Label("PDF 阅读器槽位").Style(slotSurface).Children(func() {
		ui.Column().Style(slotCard).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
				ui.Text("PDF 阅读器槽位").Style(slotTitle)
				ui.Badge("PDFKit Slot")
			})
			ui.Text(func() string {
				if t := strings.TrimSpace(c.titleSig.Get()); t != "" {
					return t
				}
				return "未命名 PDF"
			}).Style(s.FontSize(13), s.FontWeight(s.Medium))
			ui.Text(func() string {
				p := strings.TrimSpace(c.pathSig.Get())
				if p == "" {
					return "等待挂载原生 PDFKit 模块"
				}
				return filepath.Base(p)
			}).Style(slotMono)

			ui.Divider()

			ui.Row().Style(s.Gap(16), s.Wrap(true)).Children(func() {
				ui.Textf("页码：%d / %d", c.pageSig, c.pagesSig).Style(slotMuted)
				ui.Text(func() string {
					if c.fitWidthSig.Get() {
						return fmt.Sprintf("缩放：适应宽度 (%.0f%%)", c.zoomSig.Get()*100)
					}
					return fmt.Sprintf("缩放：%.0f%%", c.zoomSig.Get()*100)
				}).Style(slotMuted)
				ui.Textf("批注：%d", c.annotCountSig).Style(slotMuted)
				ui.Text(func() string {
					mode := c.themeSig.Get()
					if mode == "" {
						mode = "light"
					}
					return "主题：" + mode
				}).Style(slotMuted)
			})

			ui.Show(func() bool { return c.flashSig.Get() != "" }, func() {
				ui.Text(func() string { return "定位高亮：" + c.flashSig.Get() }).
					Style(s.FontSize(12), s.TextColor(s.Palette.Accent))
			})
			ui.Show(func() bool { return c.selectionSig.Get() != "" }, func() {
				ui.Text(func() string { return "当前选区：" + c.selectionSig.Get() }).
					Style(s.FontSize(12), s.TextColor(s.Palette.Text))
			})

			ui.Row().Style(s.Gap(8), s.Padding(4, 0, 0, 0)).Children(func() {
				ui.Button("上一页").OnClick(func() { _ = c.Previous() })
				ui.Button("下一页").OnClick(func() { _ = c.Next() })
				ui.Button("模拟选区").OnClick(func() {
					page := c.pageSig.Peek()
					c.SimulateSelection(Selection{
						Active: true,
						Text:   fmt.Sprintf("第 %d 页示例引用片段", page),
						Location: Location{
							Page:  page,
							Quote: fmt.Sprintf("第 %d 页示例引用片段", page),
						},
					})
				})
			})
		})
	})
}

func (c *PlaceholderController) syncUI(fn func()) {
	if c.post != nil {
		c.post(fn)
		return
	}
	fn()
}

func (c *PlaceholderController) Close() error {
	c.mu.Lock()
	c.closed = true
	c.locationSubs = nil
	c.zoomSubs = nil
	c.selectionSubs = nil
	c.annotationSubs = nil
	c.linkSubs = nil
	c.mu.Unlock()
	return nil
}

func (c *PlaceholderController) Open(path string) error {
	c.mu.Lock()
	c.filePath = path
	if c.pages <= 0 {
		c.pages = 12
	}
	c.loc = Location{Page: 1}
	c.mu.Unlock()
	c.syncUI(func() {
		c.pathSig.Set(path)
		c.pageSig.Set(1)
	})
	c.emitLocation()
	return nil
}

func (c *PlaceholderController) PageCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pages
}

func (c *PlaceholderController) Location() Location {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loc
}

func (c *PlaceholderController) GoTo(loc Location) error {
	c.mu.Lock()
	page := loc.Page
	if page < 1 {
		page = 1
	}
	if page > c.pages {
		page = c.pages
	}
	loc.Page = page
	c.loc = loc
	c.mu.Unlock()
	c.syncUI(func() {
		c.pageSig.Set(page)
	})
	c.emitLocation()
	return nil
}

func (c *PlaceholderController) JumpToAnnotation(loc Location) error {
	if err := c.GoTo(loc); err != nil {
		return err
	}
	if loc.Quote != "" {
		c.FlashLocation(loc, loc.Quote)
	}
	return nil
}

func (c *PlaceholderController) Next() error {
	loc := c.Location()
	if loc.Page >= c.PageCount() {
		return nil
	}
	loc.Page++
	return c.GoTo(loc)
}

func (c *PlaceholderController) Previous() error {
	loc := c.Location()
	if loc.Page <= 1 {
		return nil
	}
	loc.Page--
	return c.GoTo(loc)
}

func (c *PlaceholderController) SetTheme(theme ThemeConfig) {
	c.mu.Lock()
	c.theme = theme
	c.mu.Unlock()
	c.syncUI(func() {
		c.themeSig.Set(theme.Mode)
	})
}

func (c *PlaceholderController) SetZoom(zoom float64, fitWidth bool) {
	if zoom <= 0 {
		zoom = 1.0
	}
	c.mu.Lock()
	c.zoom = zoom
	c.fitWidth = fitWidth
	subs := make([]func(float64, bool), 0, len(c.zoomSubs))
	for _, fn := range c.zoomSubs {
		subs = append(subs, fn)
	}
	c.mu.Unlock()
	c.syncUI(func() {
		c.zoomSig.Set(zoom)
		c.fitWidthSig.Set(fitWidth)
	})
	for _, fn := range subs {
		fn(zoom, fitWidth)
	}
}

func (c *PlaceholderController) CurrentZoom() float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.zoom
}

func (c *PlaceholderController) GetTOC() ([]TOCItem, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.toc) > 0 {
		return append([]TOCItem(nil), c.toc...), nil
	}
	return []TOCItem{
		{ID: "p1", Depth: 0, Label: "第 1 页", Location: Location{Page: 1}},
	}, nil
}

func (c *PlaceholderController) Search(query string) ([]SearchResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}
	c.mu.Lock()
	annotations := append([]Annotation(nil), c.annotations...)
	toc := append([]TOCItem(nil), c.toc...)
	c.mu.Unlock()

	lq := strings.ToLower(q)
	var out []SearchResult
	for i, item := range toc {
		if strings.Contains(strings.ToLower(item.Label), lq) {
			out = append(out, SearchResult{
				ID:       fmt.Sprintf("toc-%d", i),
				Excerpt:  item.Label,
				Location: item.Location,
			})
		}
	}
	for _, a := range annotations {
		if strings.Contains(strings.ToLower(a.Quote), lq) || strings.Contains(strings.ToLower(a.Note), lq) {
			excerpt := a.Quote
			if excerpt == "" {
				excerpt = a.Note
			}
			out = append(out, SearchResult{
				ID:       "ann-" + a.ID,
				Excerpt:  excerpt,
				Location: a.Location,
			})
		}
	}
	return out, nil
}

func (c *PlaceholderController) GetSelection() Selection {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.selection
}

func (c *PlaceholderController) ClearSelection() {
	c.SimulateSelection(Selection{})
}

// SimulateSelection updates the active selection and notifies listeners (used
// by tests and the placeholder UI).
func (c *PlaceholderController) SimulateSelection(sel Selection) {
	c.mu.Lock()
	c.selection = sel
	subs := make([]func(Selection), 0, len(c.selectionSubs))
	for _, fn := range c.selectionSubs {
		subs = append(subs, fn)
	}
	c.mu.Unlock()
	c.syncUI(func() {
		if sel.Active {
			c.selectionSig.Set(sel.Text)
		} else {
			c.selectionSig.Set("")
		}
	})
	for _, fn := range subs {
		fn(sel)
	}
}

func (c *PlaceholderController) SetAnnotations(annotations []Annotation) {
	c.mu.Lock()
	c.annotations = append([]Annotation(nil), annotations...)
	count := len(annotations)
	c.mu.Unlock()
	c.syncUI(func() {
		c.annotCountSig.Set(count)
	})
}

func (c *PlaceholderController) FlashLocation(loc Location, quote string) {
	label := quote
	if label == "" {
		label = fmt.Sprintf("第 %d 页", loc.Page)
	}
	c.syncUI(func() {
		c.flashSig.Set(label)
	})
}

func (c *PlaceholderController) ExportPDF(outputPath string, annotations []Annotation, toc []TOCItem, includeOutline bool) (ExportResult, error) {
	if strings.TrimSpace(outputPath) == "" {
		return ExportResult{}, fmt.Errorf("导出路径不能为空")
	}
	outlines := 0
	if includeOutline {
		outlines = len(toc)
	}
	return ExportResult{
		ExportedAnnotations: len(annotations),
		ExportedOutlines:    outlines,
	}, nil
}

func (c *PlaceholderController) emitLocation() {
	c.mu.Lock()
	loc := c.loc
	pages := c.pages
	subs := make([]func(Location, float64), 0, len(c.locationSubs))
	for _, fn := range c.locationSubs {
		subs = append(subs, fn)
	}
	c.mu.Unlock()
	pct := 0.0
	if pages > 0 {
		pct = float64(loc.Page) / float64(pages)
	}
	for _, fn := range subs {
		fn(loc, pct)
	}
}

type subCloser func()

func (f subCloser) Close() error {
	f()
	return nil
}

func (c *PlaceholderController) OnLocation(fn func(loc Location, percentage float64)) io.Closer {
	c.mu.Lock()
	id := c.nextSub
	c.nextSub++
	if c.locationSubs != nil {
		c.locationSubs[id] = fn
	}
	c.mu.Unlock()
	return subCloser(func() {
		c.mu.Lock()
		delete(c.locationSubs, id)
		c.mu.Unlock()
	})
}

func (c *PlaceholderController) OnZoom(fn func(zoom float64, fitWidth bool)) io.Closer {
	c.mu.Lock()
	id := c.nextSub
	c.nextSub++
	if c.zoomSubs != nil {
		c.zoomSubs[id] = fn
	}
	c.mu.Unlock()
	return subCloser(func() {
		c.mu.Lock()
		delete(c.zoomSubs, id)
		c.mu.Unlock()
	})
}

func (c *PlaceholderController) OnSelection(fn func(sel Selection)) io.Closer {
	c.mu.Lock()
	id := c.nextSub
	c.nextSub++
	if c.selectionSubs != nil {
		c.selectionSubs[id] = fn
	}
	c.mu.Unlock()
	return subCloser(func() {
		c.mu.Lock()
		delete(c.selectionSubs, id)
		c.mu.Unlock()
	})
}

func (c *PlaceholderController) OnAnnotationClick(fn func(ids []string)) io.Closer {
	c.mu.Lock()
	id := c.nextSub
	c.nextSub++
	if c.annotationSubs != nil {
		c.annotationSubs[id] = fn
	}
	c.mu.Unlock()
	return subCloser(func() {
		c.mu.Lock()
		delete(c.annotationSubs, id)
		c.mu.Unlock()
	})
}

func (c *PlaceholderController) OnExternalLink(fn func(rawURL string)) io.Closer {
	c.mu.Lock()
	id := c.nextSub
	c.nextSub++
	if c.linkSubs != nil {
		c.linkSubs[id] = fn
	}
	c.mu.Unlock()
	return subCloser(func() {
		c.mu.Lock()
		delete(c.linkSubs, id)
		c.mu.Unlock()
	})
}
