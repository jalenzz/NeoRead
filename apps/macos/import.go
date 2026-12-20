package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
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

type importFailure struct {
	Error string `json:"error"`
	Code  string `json:"code"`
	Pages int    `json:"pages"`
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
	for _, path := range paths {
		if !acceptedImport(path, library) {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return result, addedLarge, err
		}
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		_ = writer.WriteField("library", library)
		if allowLarge {
			_ = writer.WriteField("allowLarge", "1")
		}
		if strings.HasPrefix(folder, "smart:") {
			_ = writer.WriteField("smartCategory", folder[6:])
		} else if folder != "" {
			value := folder
			if strings.HasPrefix(folder, "folder:") {
				value = folder[7:]
			}
			_ = writer.WriteField("folder", value)
		}
		part, err := writer.CreateFormFile("file", filepath.Base(path))
		if err != nil {
			return result, addedLarge, err
		}
		if _, err := part.Write(data); err != nil {
			return result, addedLarge, err
		}
		if err := writer.Close(); err != nil {
			return result, addedLarge, err
		}
		req, err := http.NewRequest(http.MethodPost, s.url+"/api/documents", &body)
		if err != nil {
			return result, addedLarge, err
		}
		req.Header.Set("Authorization", "Bearer "+s.token)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		client := &http.Client{Timeout: 2 * time.Minute}
		res, err := client.Do(req)
		if err != nil {
			return result, addedLarge, err
		}
		payload, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode == http.StatusOK {
			var document struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(payload, &document); err != nil {
				return result, addedLarge, err
			}
			result.Documents = append(result.Documents, document.ID)
			continue
		}
		var failure importFailure
		_ = json.Unmarshal(payload, &failure)
		if failure.Code != "large-paper" {
			if failure.Error == "" {
				failure.Error = "导入失败"
			}
			return result, addedLarge, fmt.Errorf("%s", failure.Error)
		}
		idBytes := make([]byte, 16)
		if _, err := rand.Read(idBytes); err != nil {
			return result, addedLarge, err
		}
		id := hex.EncodeToString(idBytes)
		addedLarge[id] = path
		result.Large = append(result.Large, largePaper{ID: id, Name: filepath.Base(path), Pages: failure.Pages})
	}
	return result, addedLarge, nil
}
