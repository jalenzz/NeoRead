package main

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

var documentID = regexp.MustCompile(`^[0-9a-f]{32}$`)

type Desktop struct {
	mu          sync.Mutex
	server      *localServer
	window      *mygo.Window
	library     string
	userData    string
	largePapers map[string]string
	pending     []openedFiles
	claimed     bool
	flushWait   chan flushResult
}

type flushResult struct {
	error             string
	noteSaveDiscarded bool
}

func newDesktop() *Desktop {
	return &Desktop{largePapers: map[string]string{}}
}

func (d *Desktop) attach(server *localServer, window *mygo.Window, library, userData string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.server = server
	d.window = window
	d.library = library
	d.userData = userData
}

func (d *Desktop) current() (*localServer, *mygo.Window, string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.server, d.window, d.library
}

func (d *Desktop) WriteClipboardText(text string) error {
	mygo.Clipboard.WriteText(text)
	return nil
}

func (d *Desktop) WriteClipboardImage(data []byte, text string) error {
	if len(data) == 0 {
		return fmt.Errorf("Invalid clipboard image")
	}
	item := transfer.NewItem(transfer.Bytes(transfer.PNG, data))
	if text != "" {
		item = transfer.NewItem(
			transfer.Bytes(transfer.PNG, data),
			transfer.Bytes(transfer.Text, []byte(text)),
		)
	}
	return mygo.Clipboard.Write(transfer.New(item))
}

func (d *Desktop) SetAppearance(appearance string, palettes appearancePalettes) error {
	if !validAppearance(appearance) {
		return fmt.Errorf("Invalid appearance")
	}
	_, window, _ := d.current()
	mygo.Theme.SetSource(themeSource(appearance))
	if window != nil {
		return window.SetBackgroundColor(windowBackground(appearance, palettes, mygo.Theme.IsDark()))
	}
	return nil
}

func (d *Desktop) ImportFiles(ctx context.Context, library, folder string) ([]largePaper, error) {
	if library != "books" && library != "papers" {
		return nil, fmt.Errorf("Invalid library")
	}
	if library != "papers" && folder != "" {
		return nil, fmt.Errorf("Invalid folder")
	}
	server, window, _ := d.current()
	filters := []mygo.FileFilter{{Name: "EPUB / PDF", Extensions: []string{"epub", "pdf"}}}
	if library == "papers" {
		filters = []mygo.FileFilter{{Name: "PDF", Extensions: []string{"pdf"}}}
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:   window,
		Multiple: true,
		Filters:  filters,
	})
	if err != nil || len(paths) == 0 {
		return []largePaper{}, err
	}
	d.mu.Lock()
	large := d.largePapers
	d.mu.Unlock()
	result, err := server.importPaths(paths, library, false, folder, large)
	if err != nil {
		return nil, err
	}
	d.notifyLibrary()
	return result.Large, nil
}

func (d *Desktop) ImportLargePapers(ids []string, library, folder string) ([]string, error) {
	if library != "books" && library != "papers" {
		return nil, fmt.Errorf("Invalid import")
	}
	if library != "papers" && folder != "" {
		return nil, fmt.Errorf("Invalid import")
	}
	server, _, _ := d.current()
	d.mu.Lock()
	paths := make([]string, 0, len(ids))
	for _, id := range ids {
		if path, ok := d.largePapers[id]; ok {
			delete(d.largePapers, id)
			paths = append(paths, path)
		}
	}
	large := d.largePapers
	d.mu.Unlock()
	result, err := server.importPaths(paths, library, true, folder, large)
	if err != nil {
		return nil, err
	}
	d.notifyLibrary()
	return result.Documents, nil
}

func (d *Desktop) ShowDocumentFile(id, kind string) error {
	path, err := d.documentPath(id, kind)
	if err != nil {
		return err
	}
	mygo.Shell.ShowItemInFolder(path)
	return nil
}

func (d *Desktop) OpenDocumentFile(id, kind string) error {
	path, err := d.documentPath(id, kind)
	if err != nil {
		return err
	}
	return mygo.Shell.OpenPath(path)
}

func (d *Desktop) documentPath(id, kind string) (string, error) {
	if !documentID.MatchString(id) || (kind != "pdf" && kind != "epub") {
		return "", fmt.Errorf("Invalid document")
	}
	_, _, library := d.current()
	dir := "books"
	if kind == "pdf" {
		dir = "papers"
	}
	return filepath.Join(library, dir, id+"."+kind), nil
}

func (d *Desktop) OpenExternal(raw string) error {
	if !strings.HasPrefix(strings.ToLower(raw), "http://") && !strings.HasPrefix(strings.ToLower(raw), "https://") {
		return fmt.Errorf("Invalid link")
	}
	return mygo.Shell.OpenExternal(raw)
}

func (d *Desktop) TakeOpenedFiles() []openedFiles {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.claimed = true
	batches := d.pending
	d.pending = nil
	if batches == nil {
		return []openedFiles{}
	}
	return batches
}

func (d *Desktop) Flushed(errorText string, noteSaveDiscarded bool) {
	d.mu.Lock()
	wait := d.flushWait
	d.mu.Unlock()
	if wait == nil {
		return
	}
	select {
	case wait <- flushResult{error: errorText, noteSaveDiscarded: noteSaveDiscarded}:
	default:
	}
}

func (d *Desktop) beginFlush() chan flushResult {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.flushWait = make(chan flushResult, 1)
	return d.flushWait
}

func (d *Desktop) endFlush() {
	d.mu.Lock()
	d.flushWait = nil
	d.mu.Unlock()
}

func (d *Desktop) queueOpened(opened openedFiles) {
	d.mu.Lock()
	window := d.window
	claimed := d.claimed
	if !claimed || window == nil {
		d.pending = append(d.pending, opened)
		d.mu.Unlock()
		return
	}
	d.mu.Unlock()
	_ = openFilesEvent.Emit(window, opened)
	window.Show()
	window.Focus()
}

func (d *Desktop) notifyLibrary() {
	_, window, _ := d.current()
	if window != nil {
		_ = libraryChangedEvent.Emit(window, struct{}{})
	}
}

func (d *Desktop) importOpened(paths []string) {
	server, _, _ := d.current()
	if server == nil || len(paths) == 0 {
		return
	}
	opened := openedFiles{Documents: []string{}, Large: []largePaper{}}
	d.mu.Lock()
	large := d.largePapers
	d.mu.Unlock()
	for _, path := range paths {
		result, err := server.importPaths([]string{path}, libraryForOpen(path), false, "", large)
		if err != nil {
			_, _ = mygo.Dialog.Message(mygo.MessageOptions{
				Type:    mygo.MessageError,
				Message: "导入失败",
				Detail:  err.Error(),
			})
			continue
		}
		opened.Documents = append(opened.Documents, result.Documents...)
		opened.Large = append(opened.Large, result.Large...)
	}
	if len(opened.Documents) == 0 && len(opened.Large) == 0 {
		return
	}
	d.queueOpened(opened)
	d.notifyLibrary()
}
