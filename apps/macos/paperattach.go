package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var paperAttachmentID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

var paperOpenableTypes = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
	".pdf": true, ".txt": true, ".md": true, ".markdown": true, ".csv": true,
	".tsv": true, ".json": true, ".log": true, ".bmp": true, ".tif": true,
	".tiff": true, ".heic": true, ".doc": true, ".docx": true, ".odt": true,
	".rtf": true, ".xls": true, ".xlsx": true, ".ods": true, ".ppt": true,
	".pptx": true, ".odp": true, ".pages": true, ".numbers": true, ".key": true,
	".epub": true, ".tex": true, ".bib": true, ".ris": true, ".mp3": true,
	".wav": true, ".m4a": true, ".mp4": true, ".mov": true, ".webm": true,
	".zip": true,
}

type paperAttachment struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Filename string `json:"filename"`
}

func cacheAttachmentName(filename string) string {
	ext := strings.ToLower(filepath.Ext(filename))
	stem := strings.TrimSuffix(filename, filepath.Ext(filename))
	stem = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`).ReplaceAllString(stem, "_")
	stem = strings.TrimRight(stem, ". ")
	if len(stem) > 120 {
		stem = stem[:120]
	}
	if stem == "" {
		stem = "_attachment"
	}
	return stem + ext
}

func openPaperAttachment(server *localServer, cacheDir, documentID, attachmentID string, openPath func(string) error) (string, error) {
	if server == nil || !paperAttachmentID.MatchString(documentID) || !paperAttachmentID.MatchString(attachmentID) {
		return "", fmt.Errorf("附件不存在")
	}
	base := "/api/documents/" + documentID + "/attachments"
	var items []paperAttachment
	if err := server.getJSON(base, &items); err != nil {
		return "", fmt.Errorf("无法读取附件")
	}
	var item *paperAttachment
	for i := range items {
		if items[i].ID == attachmentID && items[i].Kind == "file" && items[i].Filename != "" {
			item = &items[i]
			break
		}
	}
	if item == nil {
		return "", fmt.Errorf("附件不存在")
	}
	name := cacheAttachmentName(item.Filename)
	if !paperOpenableTypes[strings.ToLower(filepath.Ext(name))] {
		return "unsupported", nil
	}
	dir := filepath.Join(cacheDir, documentID, attachmentID)
	path := filepath.Join(dir, name)
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		if err := downloadAttachment(server, base+"/"+attachmentID+"/file", path); err != nil {
			return "", err
		}
	}
	if err := openLocalFile(path, openPath, paperOpenableTypes); err != nil {
		return "", err
	}
	now := time.Now()
	_ = os.Chtimes(dir, now, now)
	return "opened", nil
}

func downloadAttachment(server *localServer, path, destination string) error {
	req, err := http.NewRequest(http.MethodGet, server.url+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+server.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return fmt.Errorf("找不到附件文件，可能已被删除或移动")
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("无法打开附件")
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return err
	}
	part := destination + ".part"
	out, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, res.Body)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(part)
		return fmt.Errorf("无法打开附件")
	}
	return os.Rename(part, destination)
}
