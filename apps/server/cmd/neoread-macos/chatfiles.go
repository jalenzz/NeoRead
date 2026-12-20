package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

var chatAttachmentID = regexp.MustCompile(`^local-[0-9a-f-]{1,80}$`)

var chatOpenableTypes = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
	".pdf": true, ".txt": true, ".md": true, ".markdown": true, ".csv": true,
	".tsv": true, ".json": true, ".log": true,
}

type chatFileStore struct {
	mu    sync.Mutex
	path  string
	limit int
}

func newChatFileStore(path string) *chatFileStore {
	return &chatFileStore{path: path, limit: 1000}
}

func validChatAttachmentIDs(ids []string) bool {
	if len(ids) == 0 || len(ids) > 2 {
		return false
	}
	for _, id := range ids {
		if !chatAttachmentID.MatchString(id) {
			return false
		}
	}
	return true
}

// loadLocked returns entries oldest first, like the Electron store's Map, so
// the limit evicts the least recently remembered attachments.
func (s *chatFileStore) loadLocked() [][2]string {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return nil
	}
	var entries [][2]string
	if json.Unmarshal(data, &entries) != nil {
		return nil
	}
	out := make([][2]string, 0, len(entries))
	index := map[string]int{}
	for _, entry := range entries {
		if i, ok := index[entry[0]]; ok {
			out[i][1] = entry[1]
			continue
		}
		index[entry[0]] = len(out)
		out = append(out, entry)
	}
	return out
}

func (s *chatFileStore) lookupLocked(id string) string {
	for _, entry := range s.loadLocked() {
		if entry[0] == id {
			return entry[1]
		}
	}
	return ""
}

func (s *chatFileStore) saveLocked(entries [][2]string) error {
	payload, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	suffix := make([]byte, 8)
	_, _ = rand.Read(suffix)
	temporary := s.path + "." + hex.EncodeToString(suffix) + ".tmp"
	if err := os.WriteFile(temporary, payload, 0o600); err != nil {
		return err
	}
	if err := os.Rename(temporary, s.path); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	return nil
}

func (s *chatFileStore) rememberBytes(ids []string, name string, data []byte, cacheDir string) error {
	if len(data) == 0 || name == "" || name != filepath.Base(name) {
		return nil
	}
	if !chatOpenableTypes[strings.ToLower(filepath.Ext(name))] {
		return nil
	}
	if !validChatAttachmentIDs(ids) {
		return nil
	}
	dir := filepath.Join(cacheDir, ids[0])
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	return s.remember(ids, path)
}

func (s *chatFileStore) remember(ids []string, path string) error {
	if !validChatAttachmentIDs(ids) || !filepath.IsAbs(path) || !chatOpenableTypes[strings.ToLower(filepath.Ext(path))] {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	replaced := map[string]bool{}
	for _, id := range ids {
		replaced[id] = true
	}
	entries := s.loadLocked()
	kept := entries[:0]
	for _, entry := range entries {
		if !replaced[entry[0]] {
			kept = append(kept, entry)
		}
	}
	for _, id := range ids {
		if replaced[id] {
			kept = append(kept, [2]string{id, path})
			delete(replaced, id)
		}
	}
	if len(kept) > s.limit {
		kept = kept[len(kept)-s.limit:]
	}
	return s.saveLocked(kept)
}

func (s *chatFileStore) known(ids []string) []bool {
	if len(ids) > 64 {
		ids = ids[:64]
	}
	s.mu.Lock()
	paths := map[string]string{}
	for _, entry := range s.loadLocked() {
		paths[entry[0]] = entry[1]
	}
	s.mu.Unlock()
	out := make([]bool, len(ids))
	for i, id := range ids {
		out[i] = chatAttachmentID.MatchString(id) && paths[id] != ""
	}
	return out
}

func (s *chatFileStore) open(id string, openPath func(string) error) error {
	path := ""
	if chatAttachmentID.MatchString(id) {
		s.mu.Lock()
		path = s.lookupLocked(id)
		s.mu.Unlock()
	}
	if path == "" {
		return fmt.Errorf("这个附件没有记录本机文件位置，无法用系统软件打开。")
	}
	return openLocalFile(path, openPath, chatOpenableTypes)
}

func openLocalFile(path string, openPath func(string) error, types map[string]bool) error {
	name := filepath.Base(path)
	if !filepath.IsAbs(path) || !types[strings.ToLower(filepath.Ext(path))] {
		return fmt.Errorf("不支持用系统软件打开这类文件：%s", name)
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("找不到附件文件，可能已被删除或移动：%s", name)
	}
	if err := openPath(path); err != nil {
		return fmt.Errorf("无法打开附件：%s（%s）", name, err.Error())
	}
	return nil
}
