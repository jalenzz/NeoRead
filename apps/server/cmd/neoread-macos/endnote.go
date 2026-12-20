package main

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type endnoteCandidate struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

type endnoteSearchResult struct {
	Candidates []endnoteCandidate `json:"candidates"`
	TimedOut   bool               `json:"timedOut"`
}

func discoverEndNote(ctx context.Context, roots []string) endnoteSearchResult {
	deadline, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	found := map[string]endnoteCandidate{}
	visited := 0
	skipped := map[string]bool{
		"node_modules": true, "Library": true, "AppData": true, "Windows": true,
		"Program Files": true, "$RECYCLE.BIN": true,
	}
	var walk func(string, int)
	walk = func(directory string, depth int) {
		if deadline.Err() != nil || depth > 6 || visited >= 15000 || len(found) >= 100 {
			return
		}
		visited++
		entries, err := os.ReadDir(directory)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if deadline.Err() != nil {
				return
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || skipped[name] {
				continue
			}
			path := filepath.Join(directory, name)
			info, err := os.Lstat(path)
			if err != nil || info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			ext := strings.ToLower(filepath.Ext(name))
			if info.Mode().IsRegular() && ext == ".enl" {
				found[path] = endnoteCandidate{Path: path, Name: name}
			} else if info.IsDir() && ext == ".enlp" {
				found[path] = endnoteCandidate{Path: path, Name: name}
			} else if info.IsDir() && ext != ".data" && ext != ".app" {
				walk(path, depth+1)
			}
		}
	}
	seen := map[string]bool{}
	for _, root := range roots {
		if root == "" || seen[root] {
			continue
		}
		seen[root] = true
		walk(root, 0)
	}
	candidates := make([]endnoteCandidate, 0, len(found))
	for _, item := range found {
		candidates = append(candidates, item)
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].Path < candidates[j].Path })
	return endnoteSearchResult{Candidates: candidates, TimedOut: deadline.Err() == context.DeadlineExceeded}
}
