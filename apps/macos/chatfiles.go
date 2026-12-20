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

func (s *chatFileStore) loadLocked() map[string]string {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return map[string]string{}
	}
	var entries [][2]string
	if json.Unmarshal(data, &entries) != nil {
		return map[string]string{}
	}
	out := map[string]string{}
	for _, entry := range entries {
		out[entry[0]] = entry[1]
	}
	return out
}

func (s *chatFileStore) saveLocked(paths map[string]string) error {
	entries := make([][2]string, 0, len(paths))
	for id, path := range paths {
		entries = append(entries, [2]string{id, path})
	}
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
	paths := s.loadLocked()
	for _, id := range ids {
		delete(paths, id)
		paths[id] = path
	}
	for id := range paths {
		if len(paths) <= s.limit {
			break
		}
		delete(paths, id)
	}
	return s.saveLocked(paths)
}

func (s *chatFileStore) known(ids []string) []bool {
	if len(ids) > 64 {
		ids = ids[:64]
	}
	s.mu.Lock()
	paths := s.loadLocked()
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
		path = s.loadLocked()[id]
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
