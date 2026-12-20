package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type diagnosticLogs struct {
	mu        sync.Mutex
	directory string
	session   string
}

var diagnosticLogName = regexp.MustCompile(`^(desktop|server|renderer|server-stderr)-[A-Za-z0-9_.-]+\.(jsonl|log)$`)

func newDiagnosticLogs(directory string) *diagnosticLogs {
	return &diagnosticLogs{directory: directory, session: fmt.Sprintf("%d", time.Now().UnixNano())}
}

func (d *diagnosticLogs) record(event string, detail string) {
	d.recordEntry("desktop", "info", event, detail, nil)
}

func (d *diagnosticLogs) recordServerStderr(line string) {
	if len(line) > 16000 {
		line = line[:16000]
	}
	d.recordEntry("server-stderr", "error", "server.stderr", line, nil)
}

func (d *diagnosticLogs) recordEntry(stream, level, event, detail string, extra map[string]any) {
	if d == nil || event == "" {
		return
	}
	if stream == "" {
		stream = "desktop"
	}
	if level == "" {
		level = "info"
	}
	entry := map[string]any{
		"timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"source":    stream,
		"sessionId": d.session,
		"level":     level,
		"event":     event,
	}
	if detail != "" {
		entry["detail"] = redactDiagnostic(detail)
	}
	for k, v := range extra {
		if str, ok := v.(string); ok {
			entry[k] = redactDiagnostic(str)
		} else {
			entry[k] = v
		}
	}
	payload, err := json.Marshal(entry)
	if err != nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	_ = os.MkdirAll(d.directory, 0o700)
	path := filepath.Join(d.directory, stream+"-"+d.session+".jsonl")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = file.Write(append(payload, '\n'))
}

func (d *diagnosticLogs) exportZip(path, library string, extraDirs ...string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	zipWriter := zip.NewWriter(file)
	defer zipWriter.Close()

	files := []string{}
	missing := []string{}
	dirs := append([]string{d.directory}, extraDirs...)
	for _, directory := range dirs {
		entries, err := os.ReadDir(directory)
		if err != nil {
			missing = append(missing, directory)
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !diagnosticLogName.MatchString(entry.Name()) {
				continue
			}
			source := filepath.Join(directory, entry.Name())
			info, err := os.Lstat(source)
			if err != nil || !info.Mode().IsRegular() {
				missing = append(missing, entry.Name())
				continue
			}
			if err := addZipFile(zipWriter, entry.Name(), source); err != nil {
				missing = append(missing, entry.Name())
				continue
			}
			files = append(files, entry.Name())
		}
	}
	manifest, _ := json.MarshalIndent(map[string]any{
		"files":   files,
		"missing": missing,
		"library": library != "",
	}, "", "  ")
	if err := addZipBytes(zipWriter, "manifest.json", manifest); err != nil {
		return err
	}
	readme := "NeoRead 本地诊断包\n包含全部已保留日志，跨会话、不按级别筛选；时间采用 UTC。\n凭据、URL、用户路径和旧翻译日志的模型正文已脱敏。没有包含书库数据库、PDF/EPUB、聊天或批注。\nmanifest.json 列出缺失文件和保留规则。反馈时请附上发生时间、操作步骤、预期结果和实际结果。\n日志无法保证复现依赖特定文档的问题。此文件由用户手动导出，没有自动上传。\n"
	return addZipBytes(zipWriter, "README.txt", []byte(readme))
}

func addZipFile(zipWriter *zip.Writer, name, source string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := zipWriter.Create(name)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return err
}

func addZipBytes(zipWriter *zip.Writer, name string, data []byte) error {
	out, err := zipWriter.Create(name)
	if err != nil {
		return err
	}
	_, err = out.Write(data)
	return err
}

func redactDiagnostic(text string) string {
	text = regexp.MustCompile(`(?i)["']?userMessage["']?\s*[:=]\s*[^\r\n]*`).ReplaceAllString(text, "[USER MESSAGE REMOVED]")
	text = regexp.MustCompile(`(?im)^(?:panic:|http: panic serving)[^\n]*`).ReplaceAllString(text, "panic: [MESSAGE REMOVED]")
	text = regexp.MustCompile(`(?i)(?:authorization|cookie|set-cookie)\s*[:=]\s*[^\r\n]*`).ReplaceAllString(text, "[AUTH HEADER]")
	text = regexp.MustCompile(`(?i)\b(?:Bearer|Basic)\s+[^\s"',;]+`).ReplaceAllString(text, "[AUTH]")
	text = regexp.MustCompile(`(?i)(["']?(?:api[ _-]?key|key|access[_-]?token|refresh[_-]?token|token|password|secret|authorization|cookie)["']?\s*[:=]\s*)(?:"[^"\n]*"|'[^'\n]*'|[^\s,;}]+)`).ReplaceAllString(text, "${1}[REDACTED]")
	text = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]+`).ReplaceAllString(text, "[KEY]")
	text = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`).ReplaceAllString(text, "[TOKEN]")
	text = regexp.MustCompile(`(?i)(?:https?|file):\/\/[^\s"'<>]+`).ReplaceAllString(text, "[URL]")
	text = regexp.MustCompile(`\/(?:Users|home|private|tmp|var|Volumes|Applications)\/[^\r\n"'<>]+`).ReplaceAllString(text, "[PATH]")
	return strings.TrimSpace(text)
}
