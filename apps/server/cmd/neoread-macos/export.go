package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/egoist/mygo"
)

type markdownPrint struct {
	mu      sync.Mutex
	windows map[string]*mygo.Window
}

func newMarkdownPrint() *markdownPrint {
	return &markdownPrint{windows: map[string]*mygo.Window{}}
}

func sanitizePrintHTML(html string) string {
	html = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script>`).ReplaceAllString(html, "")
	html = regexp.MustCompile(`(?is)<script\b[^>]*/>`).ReplaceAllString(html, "")
	return regexp.MustCompile(`(?i)\son[a-z]+\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`).ReplaceAllString(html, "")
}

func validExportName(name string) bool {
	if name == "" || name != filepath.Base(name) {
		return false
	}
	for _, r := range name {
		if r == '/' || r == '\\' || r == 0 || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func saveExportFile(window *mygo.Window, name string, data []byte) (bool, error) {
	if !validExportName(name) || data == nil {
		return false, fmt.Errorf("Invalid export file")
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      window,
		DefaultPath: name,
	})
	if err != nil || path == "" {
		return false, err
	}
	if err := commitExportFile(path, data); err != nil {
		return false, err
	}
	return true, nil
}

func commitExportFile(path string, data []byte) error {
	suffix := make([]byte, 8)
	_, _ = rand.Read(suffix)
	temporary := filepath.Join(filepath.Dir(path), fmt.Sprintf(".neoread-export-%s.tmp", hex.EncodeToString(suffix)))
	if err := os.WriteFile(temporary, data, 0o644); err != nil {
		return fmt.Errorf("文件保存失败，请重试")
	}
	if err := os.Rename(temporary, path); err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("文件保存失败，请重试")
	}
	return nil
}

func (p *markdownPrint) cancel(id string) {
	p.mu.Lock()
	window := p.windows[id]
	delete(p.windows, id)
	p.mu.Unlock()
	if window != nil {
		window.Destroy()
	}
}

func (p *markdownPrint) render(id, html string) ([]byte, error) {
	if id == "" || len(id) > 100 || html == "" || len(html) > 20_000_000 {
		return nil, fmt.Errorf("Invalid print document")
	}
	p.mu.Lock()
	if _, exists := p.windows[id]; exists {
		p.mu.Unlock()
		return nil, fmt.Errorf("Duplicate print request")
	}
	p.mu.Unlock()

	ready := make(chan struct{})
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:  "Markdown PDF",
		Hidden: true,
		Width:  800,
		Height: 1100,
		Page: mygo.PageOptions{
			Untrusted: true,
		},
	})
	win.Page().OnDOMReady(func() { close(ready) })
	win.Page().SetPermissionHandler(func(mygo.PermissionRequest) bool { return false })
	win.Page().SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
	win.Page().OnWillNavigate(func(e *mygo.NavigateEvent) { e.PreventDefault() })
	p.mu.Lock()
	p.windows[id] = win
	p.mu.Unlock()
	defer p.cancel(id)

	timer := time.AfterFunc(60*time.Second, func() { p.cancel(id) })
	defer timer.Stop()

	win.Page().LoadHTML(sanitizePrintHTML(html), "")
	select {
	case <-ready:
	case <-time.After(30 * time.Second):
		return nil, fmt.Errorf("Print request cancelled")
	}
	pdf, err := win.Page().PrintToPDF(mygo.PDFOptions{
		PageSize:   mygo.PageA4,
		Background: true,
		Margins:    &mygo.Margins{},
	})
	if err != nil {
		return nil, err
	}
	if len(pdf) == 0 || !strings.HasPrefix(string(pdf[:min(5, len(pdf))]), "%PDF") {
		return nil, fmt.Errorf("Markdown PDF 导出失败")
	}
	return pdf, nil
}
