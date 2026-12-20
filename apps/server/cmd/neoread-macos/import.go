package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"path/filepath"
	"regexp"
	"time"
)

var documentFile = regexp.MustCompile(`(?i)\.(epub|pdf)$`)
var pdfFile = regexp.MustCompile(`(?i)\.pdf$`)

type largePaper struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Pages int    `json:"pages"`
}

type openedFiles struct {
	Documents []string     `json:"documents"`
	Large     []largePaper `json:"large"`
}

func acceptedImport(path, library string) bool {
	if library == "papers" {
		return pdfFile.MatchString(path)
	}
	return documentFile.MatchString(path)
}

func libraryForOpen(path string) string {
	if pdfFile.MatchString(path) {
		return "papers"
	}
	return "books"
}

func (s *localServer) importPaths(paths []string, library string, allowLarge bool, folder string) (openedFiles, map[string]string, error) {
	result := openedFiles{Documents: []string{}, Large: []largePaper{}}
	addedLarge := map[string]string{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	for _, path := range paths {
		if !acceptedImport(path, library) {
			continue
		}
		imported, err := s.rt.Server.ImportPath(ctx, path, library, allowLarge, folder)
		if err != nil {
			return result, addedLarge, err
		}
		if imported.LargePaperPages == 0 {
			result.Documents = append(result.Documents, imported.Document.ID)
			continue
		}
		idBytes := make([]byte, 16)
		if _, err := rand.Read(idBytes); err != nil {
			return result, addedLarge, err
		}
		id := hex.EncodeToString(idBytes)
		addedLarge[id] = path
		result.Large = append(result.Large, largePaper{ID: id, Name: filepath.Base(path), Pages: imported.LargePaperPages})
	}
	return result, addedLarge, nil
}
