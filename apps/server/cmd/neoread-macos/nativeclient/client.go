// Package nativeclient provides a typed in-process client for NeoRead's
// internal HTTP API, used by the native macOS UI without crossing any WebView.
package nativeclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"neoread.local/server/internal/neoread"
)

// APIError captures non-2xx responses returned by the in-process server.
type APIError struct {
	Status  int
	Message string
	Path    string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("HTTP %d (%s)", e.Status, e.Path)
}

// Client invokes NeoRead's HTTP API via an in-process http.Client.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// New constructs a Client targeting an in-process server.
func New(baseURL, token string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   token,
		HTTP:    httpClient,
	}
}

func sanitizeRouteForLog(rawPath string) string {
	if idx := strings.IndexByte(rawPath, '?'); idx >= 0 {
		return rawPath[:idx]
	}
	return rawPath
}

func (c *Client) logAPIFinish(method, path string, status int, reqID string, elapsed time.Duration, err error) {
	route := sanitizeRouteForLog(path)
	if err != nil {
		slog.Warn("native.api.failed",
			"method", method,
			"route", route,
			"durationMs", elapsed.Milliseconds(),
			"errorCode", "transport",
		)
		return
	}
	// Follow docs/diagnostics.md: only log mutations, errors (>=400), or slow reads (>=1s).
	if method == http.MethodGet && status < 400 && elapsed < time.Second {
		return
	}
	level := slog.LevelInfo
	if status >= 500 {
		level = slog.LevelError
	} else if status >= 400 {
		level = slog.LevelWarn
	}
	slog.Log(context.Background(), level, "native.api.finish",
		"method", method,
		"route", route,
		"status", status,
		"requestId", reqID,
		"durationMs", elapsed.Milliseconds(),
	)
}

func (c *Client) doJSON(ctx context.Context, method, path string, in, out any) error {
	started := time.Now()
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		c.logAPIFinish(method, path, 0, "", time.Since(started), err)
		return err
	}
	defer res.Body.Close()

	data, err := io.ReadAll(res.Body)
	c.logAPIFinish(method, path, res.StatusCode, res.Header.Get("X-NeoRead-Request-ID"), time.Since(started), err)
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var payload struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &payload)
		return &APIError{
			Status:  res.StatusCode,
			Message: strings.TrimSpace(payload.Error),
			Path:    path,
		}
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

func (c *Client) doRaw(ctx context.Context, method, path string, in any) ([]byte, http.Header, error) {
	started := time.Now()
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return nil, nil, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return nil, nil, err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		c.logAPIFinish(method, path, 0, "", time.Since(started), err)
		return nil, nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	c.logAPIFinish(method, path, res.StatusCode, res.Header.Get("X-NeoRead-Request-ID"), time.Since(started), err)
	if err != nil {
		return nil, nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var payload struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &payload)
		return nil, res.Header, &APIError{Status: res.StatusCode, Message: payload.Error, Path: path}
	}
	return data, res.Header, nil
}

// --- Documents & Trash ---

func (c *Client) ListDocuments(ctx context.Context) ([]neoread.Document, error) {
	var docs []neoread.Document
	if err := c.doJSON(ctx, http.MethodGet, "/api/documents", nil, &docs); err != nil {
		return nil, err
	}
	return docs, nil
}

// ListTrash lists trashed documents for the specified library ("papers" or "books").
func (c *Client) ListTrash(ctx context.Context, library string) ([]neoread.Document, error) {
	if library == "" {
		library = "papers"
	}
	var docs []neoread.Document
	if err := c.doJSON(ctx, http.MethodGet, "/api/trash?library="+url.QueryEscape(library), nil, &docs); err != nil {
		return nil, err
	}
	return docs, nil
}

// EmptyTrash purges all trashed documents for the specified library ("papers" or "books").
func (c *Client) EmptyTrash(ctx context.Context, library string) error {
	if library == "" {
		library = "papers"
	}
	return c.doJSON(ctx, http.MethodDelete, "/api/trash?library="+url.QueryEscape(library), nil, nil)
}

func (c *Client) UpdateDocument(ctx context.Context, id string, patch map[string]any) (neoread.Document, error) {
	var doc neoread.Document
	err := c.doJSON(ctx, http.MethodPatch, "/api/documents/"+url.PathEscape(id), patch, &doc)
	return doc, err
}

func (c *Client) TrashDocument(ctx context.Context, id string) error {
	return c.doJSON(ctx, http.MethodPost, "/api/documents/"+url.PathEscape(id)+"/trash", nil, nil)
}

func (c *Client) RestoreDocument(ctx context.Context, id string) (neoread.Document, error) {
	var doc neoread.Document
	err := c.doJSON(ctx, http.MethodPost, "/api/documents/"+url.PathEscape(id)+"/restore", nil, &doc)
	return doc, err
}

func (c *Client) DeleteDocument(ctx context.Context, id string) error {
	return c.doJSON(ctx, http.MethodDelete, "/api/documents/"+url.PathEscape(id), nil, nil)
}

func (c *Client) MergeDocuments(ctx context.Context, targetID string, fromIDs []string) (neoread.Document, error) {
	var res struct {
		Document neoread.Document `json:"document"`
		Trashed  []string         `json:"trashed"`
	}
	err := c.doJSON(ctx, http.MethodPost, "/api/documents/"+url.PathEscape(targetID)+"/merge", map[string]any{"from": fromIDs}, &res)
	return res.Document, err
}

func (c *Client) RelateDocuments(ctx context.Context, id, otherID string) error {
	return c.doJSON(ctx, http.MethodPut, "/api/documents/"+url.PathEscape(id)+"/related/"+url.PathEscape(otherID), nil, nil)
}

func (c *Client) UnrelateDocuments(ctx context.Context, id, otherID string) error {
	return c.doJSON(ctx, http.MethodDelete, "/api/documents/"+url.PathEscape(id)+"/related/"+url.PathEscape(otherID), nil, nil)
}

func (c *Client) ReparseDocument(ctx context.Context, id string, force bool) error {
	return c.doJSON(ctx, http.MethodPost, "/api/documents/"+url.PathEscape(id)+"/reparse", map[string]any{"force": force}, nil)
}

func (c *Client) LookupMetadata(ctx context.Context, id string, ref string) (map[string]any, error) {
	var out map[string]any
	body := map[string]any{}
	if strings.TrimSpace(ref) != "" {
		body["ref"] = ref
	}
	err := c.doJSON(ctx, http.MethodPost, "/api/documents/"+url.PathEscape(id)+"/metadata/lookup", body, &out)
	return out, err
}

func (c *Client) ResolveDocument(ctx context.Context, ref, library, folder, smartCategory string, allowLarge bool) (map[string]any, error) {
	var out map[string]any
	body := map[string]any{
		"ref":           ref,
		"library":       library,
		"allowLarge":    allowLarge,
		"folder":        folder,
		"smartCategory": smartCategory,
	}
	err := c.doJSON(ctx, http.MethodPost, "/api/documents/resolve", body, &out)
	return out, err
}

func (c *Client) ImportPDFFile(ctx context.Context, filePath, library, folder string, allowLarge bool) (neoread.Document, error) {
	started := time.Now()
	f, err := os.Open(filePath)
	if err != nil {
		return neoread.Document{}, err
	}
	defer f.Close()

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if library != "" {
		_ = mw.WriteField("library", library)
	}
	if folder != "" {
		_ = mw.WriteField("folder", folder)
	}
	if allowLarge {
		_ = mw.WriteField("allowLarge", "true")
	}
	fw, err := mw.CreateFormFile("file", filepath.Base(filePath))
	if err != nil {
		return neoread.Document{}, err
	}
	if _, err := io.Copy(fw, f); err != nil {
		return neoread.Document{}, err
	}
	if err := mw.Close(); err != nil {
		return neoread.Document{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/documents", &buf)
	if err != nil {
		return neoread.Document{}, err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := c.HTTP.Do(req)
	if err != nil {
		c.logAPIFinish(http.MethodPost, "/api/documents", 0, "", time.Since(started), err)
		return neoread.Document{}, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	c.logAPIFinish(http.MethodPost, "/api/documents", res.StatusCode, res.Header.Get("X-NeoRead-Request-ID"), time.Since(started), err)
	if err != nil {
		return neoread.Document{}, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var payload struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &payload)
		return neoread.Document{}, &APIError{Status: res.StatusCode, Message: payload.Error, Path: "/api/documents"}
	}
	var doc neoread.Document
	if err := json.Unmarshal(data, &doc); err != nil {
		return neoread.Document{}, err
	}
	return doc, nil
}

func (c *Client) BackfillPaperTitles(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodPost, "/api/libraries/papers/title-translations", map[string]any{}, &out)
	return out, err
}

// LibrarySearchHit represents a match from /api/search.
type LibrarySearchHit struct {
	DocumentID string `json:"documentId"`
	Title      string `json:"title"`
	Excerpt    string `json:"excerpt"`
	Page       int    `json:"page,omitempty"`
}

func (c *Client) LibrarySearch(ctx context.Context, query string) ([]LibrarySearchHit, error) {
	var out []LibrarySearchHit
	err := c.doJSON(ctx, http.MethodGet, "/api/search?q="+url.QueryEscape(query), nil, &out)
	return out, err
}

// --- Folders, Tags & Tag Boards ---

// ChangeLibraryTags renames or deletes a tag across a library.
// Pass to == "" to delete the tag; non-empty to renames/merges from -> to.
func (c *Client) ChangeLibraryTags(ctx context.Context, library, from, to string) (int, error) {
	body := map[string]any{"from": from}
	if strings.TrimSpace(to) != "" {
		body["to"] = strings.TrimSpace(to)
	}
	var out struct {
		Changed int `json:"changed"`
	}
	err := c.doJSON(ctx, http.MethodPost, "/api/libraries/"+url.PathEscape(library)+"/tags", body, &out)
	return out.Changed, err
}

// ChangeLibraryFolders renames or deletes a folder across a library.
// Pass to == "" to delete the folder; non-empty to renames/merges from -> to.
func (c *Client) ChangeLibraryFolders(ctx context.Context, library, from, to string) (int, error) {
	body := map[string]any{"from": from}
	if strings.TrimSpace(to) != "" {
		body["to"] = strings.TrimSpace(to)
	}
	var out struct {
		Changed int `json:"changed"`
	}
	err := c.doJSON(ctx, http.MethodPost, "/api/libraries/"+url.PathEscape(library)+"/folders", body, &out)
	return out.Changed, err
}

func (c *Client) ListTagBoards(ctx context.Context) ([]neoread.TagBoard, error) {
	var boards []neoread.TagBoard
	err := c.doJSON(ctx, http.MethodGet, "/api/tag-boards", nil, &boards)
	return boards, err
}

func (c *Client) SaveTagBoard(ctx context.Context, id, name string, tags []string, match string) (neoread.TagBoard, error) {
	var board neoread.TagBoard
	body := map[string]any{"name": name, "tags": tags, "match": match}
	if id == "" {
		err := c.doJSON(ctx, http.MethodPost, "/api/tag-boards", body, &board)
		return board, err
	}
	err := c.doJSON(ctx, http.MethodPut, "/api/tag-boards/"+url.PathEscape(id), body, &board)
	return board, err
}

func (c *Client) DeleteTagBoard(ctx context.Context, id string) error {
	return c.doJSON(ctx, http.MethodDelete, "/api/tag-boards/"+url.PathEscape(id), nil, nil)
}

// --- Attachments ---

func (c *Client) ListAttachments(ctx context.Context, docID string) ([]neoread.PaperAttachment, error) {
	var items []neoread.PaperAttachment
	err := c.doJSON(ctx, http.MethodGet, "/api/documents/"+url.PathEscape(docID)+"/attachments", nil, &items)
	return items, err
}

func (c *Client) AddAttachmentURL(ctx context.Context, docID, title, rawURL string) (neoread.PaperAttachment, error) {
	var item neoread.PaperAttachment
	err := c.doJSON(ctx, http.MethodPost, "/api/documents/"+url.PathEscape(docID)+"/attachments", map[string]any{
		"title": title,
		"url":   rawURL,
	}, &item)
	return item, err
}

func (c *Client) AddAttachmentFile(ctx context.Context, docID, filePath, title string) (neoread.PaperAttachment, error) {
	started := time.Now()
	f, err := os.Open(filePath)
	if err != nil {
		return neoread.PaperAttachment{}, err
	}
	defer f.Close()

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if title != "" {
		_ = mw.WriteField("title", title)
	}
	fw, err := mw.CreateFormFile("file", filepath.Base(filePath))
	if err != nil {
		return neoread.PaperAttachment{}, err
	}
	if _, err := io.Copy(fw, f); err != nil {
		return neoread.PaperAttachment{}, err
	}
	if err := mw.Close(); err != nil {
		return neoread.PaperAttachment{}, err
	}
	path := "/api/documents/" + url.PathEscape(docID) + "/attachments"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, &buf)
	if err != nil {
		return neoread.PaperAttachment{}, err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := c.HTTP.Do(req)
	if err != nil {
		c.logAPIFinish(http.MethodPost, path, 0, "", time.Since(started), err)
		return neoread.PaperAttachment{}, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	c.logAPIFinish(http.MethodPost, path, res.StatusCode, res.Header.Get("X-NeoRead-Request-ID"), time.Since(started), err)
	if err != nil {
		return neoread.PaperAttachment{}, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var payload struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &payload)
		return neoread.PaperAttachment{}, &APIError{Status: res.StatusCode, Message: payload.Error, Path: path}
	}
	var item neoread.PaperAttachment
	err = json.Unmarshal(data, &item)
	return item, err
}

func (c *Client) UpdateAttachment(ctx context.Context, docID, attachmentID string, patch map[string]any) (neoread.PaperAttachment, error) {
	var item neoread.PaperAttachment
	err := c.doJSON(ctx, http.MethodPatch, "/api/documents/"+url.PathEscape(docID)+"/attachments/"+url.PathEscape(attachmentID), patch, &item)
	return item, err
}

func (c *Client) DeleteAttachment(ctx context.Context, docID, attachmentID string) error {
	return c.doJSON(ctx, http.MethodDelete, "/api/documents/"+url.PathEscape(docID)+"/attachments/"+url.PathEscape(attachmentID), nil, nil)
}

// --- Annotations & Notes ---

func (c *Client) ListAnnotations(ctx context.Context, docID string) ([]neoread.Annotation, error) {
	var items []neoread.Annotation
	err := c.doJSON(ctx, http.MethodGet, "/api/documents/"+url.PathEscape(docID)+"/annotations", nil, &items)
	return items, err
}

func (c *Client) SaveAnnotation(ctx context.Context, docID string, ann neoread.Annotation) (neoread.Annotation, error) {
	var out neoread.Annotation
	err := c.doJSON(ctx, http.MethodPost, "/api/documents/"+url.PathEscape(docID)+"/annotations", ann, &out)
	return out, err
}

func (c *Client) UpdateAnnotation(ctx context.Context, docID, annID string, patch map[string]any) (neoread.Annotation, error) {
	var out neoread.Annotation
	err := c.doJSON(ctx, http.MethodPatch, "/api/documents/"+url.PathEscape(docID)+"/annotations/"+url.PathEscape(annID), patch, &out)
	return out, err
}

// UpdateAnnotationCard persists a pinned note card's position/size onto an annotation.
func (c *Client) UpdateAnnotationCard(ctx context.Context, docID, annID string, card map[string]any) (neoread.Annotation, error) {
	return c.UpdateAnnotation(ctx, docID, annID, map[string]any{"card": card})
}

// ListBlocks returns parsed PDF layout blocks (including figure bounds and OCR lines).
func (c *Client) ListBlocks(ctx context.Context, docID string) ([]neoread.PDFBlock, error) {
	var blocks []neoread.PDFBlock
	err := c.doJSON(ctx, http.MethodGet, "/api/documents/"+url.PathEscape(docID)+"/blocks", nil, &blocks)
	return blocks, err
}

func (c *Client) DeleteAnnotation(ctx context.Context, docID, annID string) error {
	return c.doJSON(ctx, http.MethodDelete, "/api/documents/"+url.PathEscape(docID)+"/annotations/"+url.PathEscape(annID), nil, nil)
}

func (c *Client) UndoAnnotation(ctx context.Context, docID string) error {
	return c.doJSON(ctx, http.MethodPost, "/api/documents/"+url.PathEscape(docID)+"/annotations/undo", nil, nil)
}

// DocumentNote mirrors the /api/documents/{id}/note payload.
type DocumentNote struct {
	Body      string `json:"body"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

func (c *Client) GetNote(ctx context.Context, docID string) (DocumentNote, error) {
	var note DocumentNote
	err := c.doJSON(ctx, http.MethodGet, "/api/documents/"+url.PathEscape(docID)+"/note", nil, &note)
	return note, err
}

func (c *Client) SaveNote(ctx context.Context, docID, body string) (DocumentNote, error) {
	var note DocumentNote
	err := c.doJSON(ctx, http.MethodPut, "/api/documents/"+url.PathEscape(docID)+"/note", map[string]any{"body": body}, &note)
	return note, err
}

// --- Processing, Overview, Assistance & Translations ---

// ProcessingItem captures a document's background processing state.
type ProcessingItem struct {
	DocumentID        string `json:"documentId"`
	Phase             string `json:"phase"`
	Status            string `json:"status"`
	Detail            string `json:"detail,omitempty"`
	PagesDone         int    `json:"pagesDone,omitempty"`
	PagesTotal        int    `json:"pagesTotal,omitempty"`
	TranslationsDone  int    `json:"translationsDone,omitempty"`
	TranslationsTotal int    `json:"translationsTotal,omitempty"`
	Enabled           bool   `json:"enabled"`
}

func (c *Client) ListProcessing(ctx context.Context) ([]ProcessingItem, error) {
	var items []ProcessingItem
	err := c.doJSON(ctx, http.MethodGet, "/api/processing", nil, &items)
	return items, err
}

func (c *Client) RetryProcessing(ctx context.Context, docID string) error {
	return c.doJSON(ctx, http.MethodPost, "/api/documents/"+url.PathEscape(docID)+"/processing", map[string]any{}, nil)
}

// OverviewPoint mirrors overviewPoint in internal/neoread/document_overview.go.
type OverviewPoint struct {
	Text     string   `json:"text"`
	BlockIDs []string `json:"blockIds,omitempty"`
}

// OverviewContent mirrors overviewContent in internal/neoread/document_overview.go.
type OverviewContent struct {
	Summary     string          `json:"summary"`
	Findings    []OverviewPoint `json:"findings,omitempty"`
	Limitations []OverviewPoint `json:"limitations,omitempty"`
	Terms       []string        `json:"terms,omitempty"`
}

// OverviewSection mirrors overviewSection in internal/neoread/document_overview.go.
type OverviewSection struct {
	Key          string          `json:"key"`
	Title        string          `json:"title"`
	PassageCount int             `json:"passageCount"`
	Content      OverviewContent `json:"content"`
}

// DocumentOverview mirrors documentOverview in internal/neoread/document_overview.go.
type DocumentOverview struct {
	DocumentID       string            `json:"documentId,omitempty"`
	Status           string            `json:"status"`
	Stale            bool              `json:"stale,omitempty"`
	Content          *OverviewContent  `json:"content,omitempty"`
	Sections         []OverviewSection `json:"sections,omitempty"`
	CompiledPassages int               `json:"compiledPassages,omitempty"`
	TotalPassages    int               `json:"totalPassages,omitempty"`
	UpdatedAt        string            `json:"updatedAt,omitempty"`
	Error            string            `json:"error,omitempty"`
}

// FormatMarkdown renders the structured overview payload into clean Markdown.
func (o DocumentOverview) FormatMarkdown() string {
	var b strings.Builder
	if o.Content != nil {
		if s := strings.TrimSpace(o.Content.Summary); s != "" {
			b.WriteString("## 核心概要\n\n")
			b.WriteString(s)
			b.WriteString("\n\n")
		}
		if len(o.Content.Findings) > 0 {
			b.WriteString("### 主要发现\n\n")
			for _, f := range o.Content.Findings {
				if t := strings.TrimSpace(f.Text); t != "" {
					fmt.Fprintf(&b, "- %s\n", t)
				}
			}
			b.WriteString("\n")
		}
		if len(o.Content.Limitations) > 0 {
			b.WriteString("### 局限性\n\n")
			for _, l := range o.Content.Limitations {
				if t := strings.TrimSpace(l.Text); t != "" {
					fmt.Fprintf(&b, "- %s\n", t)
				}
			}
			b.WriteString("\n")
		}
		if len(o.Content.Terms) > 0 {
			fmt.Fprintf(&b, "**关键术语：** %s\n\n", strings.Join(o.Content.Terms, " · "))
		}
	}
	for _, sec := range o.Sections {
		if strings.TrimSpace(sec.Title) == "" && strings.TrimSpace(sec.Content.Summary) == "" {
			continue
		}
		fmt.Fprintf(&b, "### %s\n\n", sec.Title)
		if s := strings.TrimSpace(sec.Content.Summary); s != "" {
			b.WriteString(s)
			b.WriteString("\n\n")
		}
		for _, f := range sec.Content.Findings {
			if t := strings.TrimSpace(f.Text); t != "" {
				fmt.Fprintf(&b, "- %s\n", t)
			}
		}
		if len(sec.Content.Findings) > 0 {
			b.WriteString("\n")
		}
	}
	return strings.TrimSpace(b.String())
}

func (c *Client) GetOverview(ctx context.Context, docID string) (DocumentOverview, error) {
	var ov DocumentOverview
	err := c.doJSON(ctx, http.MethodGet, "/api/documents/"+url.PathEscape(docID)+"/overview", nil, &ov)
	return ov, err
}

func (c *Client) RequestOverview(ctx context.Context, docID string, regenerate bool) (DocumentOverview, error) {
	var ov DocumentOverview
	err := c.doJSON(ctx, http.MethodPost, "/api/documents/"+url.PathEscape(docID)+"/overview", map[string]any{"regenerate": regenerate}, &ov)
	return ov, err
}

func (c *Client) CancelOverview(ctx context.Context, docID string) error {
	return c.doJSON(ctx, http.MethodDelete, "/api/documents/"+url.PathEscape(docID)+"/overview/job", nil, nil)
}

// AssistanceState mirrors the processing payload returned by /api/documents/{id}/assistance.
type AssistanceState struct {
	DocumentID        string `json:"documentId,omitempty"`
	Enabled           bool   `json:"enabled"`
	Phase             string `json:"phase,omitempty"`
	Status            string `json:"status,omitempty"`
	Detail            string `json:"detail,omitempty"`
	PagesDone         int    `json:"pagesDone,omitempty"`
	PagesTotal        int    `json:"pagesTotal,omitempty"`
	TranslationsDone  int    `json:"translationsDone,omitempty"`
	TranslationsTotal int    `json:"translationsTotal,omitempty"`
}

// IsActive reports whether translation/assistance is currently queued or running.
func (a AssistanceState) IsActive() bool {
	return a.Enabled && (a.Status == "running" || a.Status == "queued")
}

func (c *Client) GetAssistance(ctx context.Context, docID string) (AssistanceState, error) {
	var st AssistanceState
	err := c.doJSON(ctx, http.MethodGet, "/api/documents/"+url.PathEscape(docID)+"/assistance", nil, &st)
	return st, err
}

// SetAssistance invokes POST /api/documents/{id}/assistance with action:
// "start" | "pause" | "resume" | "retranslate".
func (c *Client) SetAssistance(ctx context.Context, docID, action string) (AssistanceState, error) {
	var st AssistanceState
	err := c.doJSON(ctx, http.MethodPost, "/api/documents/"+url.PathEscape(docID)+"/assistance", map[string]any{
		"action": action,
	}, &st)
	return st, err
}

// ExportTranslation exports translations using the exact backend contract:
// format must be "markdown" (GET) or "zip" (POST with optional notesMarkdown/sources).
func (c *Client) ExportTranslation(ctx context.Context, docID, format, notesMarkdown string, sources []string) ([]byte, http.Header, error) {
	if format == "" {
		format = "markdown"
	}
	path := "/api/documents/" + url.PathEscape(docID) + "/translations/export?format=" + url.QueryEscape(format)
	if format == "markdown" && strings.TrimSpace(notesMarkdown) == "" && len(sources) == 0 {
		return c.doRaw(ctx, http.MethodGet, path, nil)
	}
	body := map[string]any{}
	if strings.TrimSpace(notesMarkdown) != "" {
		body["notesMarkdown"] = notesMarkdown
	}
	if len(sources) > 0 {
		body["sources"] = sources
	}
	return c.doRaw(ctx, http.MethodPost, path, body)
}

func (c *Client) ProcessingUsage(ctx context.Context, docID string) (neoread.UsageReport, error) {
	var report neoread.UsageReport
	err := c.doJSON(ctx, http.MethodGet, "/api/documents/"+url.PathEscape(docID)+"/processing-usage", nil, &report)
	return report, err
}

// --- Settings, Preferences & System Services ---

func (c *Client) GetSettings(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodGet, "/api/settings", nil, &out)
	if out == nil {
		out = map[string]any{}
	}
	return out, err
}

func (c *Client) PutSettings(ctx context.Context, full map[string]any) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodPut, "/api/settings", full, &out)
	return out, err
}

// PatchSettings safely reads the current full settings document, merges patch
// keys onto it, and writes the merged full object back via PUT /api/settings
// so unrelated settings are never wiped out.
func (c *Client) PatchSettings(ctx context.Context, patch map[string]any) (map[string]any, error) {
	cur, err := c.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	merged := make(map[string]any, len(cur)+len(patch))
	for k, v := range cur {
		merged[k] = v
	}
	for k, v := range patch {
		merged[k] = v
	}
	return c.PutSettings(ctx, merged)
}

func (c *Client) GetPreferences(ctx context.Context, key string) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodGet, "/api/preferences/"+url.PathEscape(key), nil, &out)
	if out == nil {
		out = map[string]any{}
	}
	return out, err
}

func (c *Client) PutPreferences(ctx context.Context, key string, value any) error {
	return c.doJSON(ctx, http.MethodPut, "/api/preferences/"+url.PathEscape(key), value, nil)
}

// PatchPreferences reads preferences:<key>, merges mutator's edits without
// dropping existing keys, and writes the merged map back.
func (c *Client) PatchPreferences(ctx context.Context, key string, mutate func(m map[string]any)) (map[string]any, error) {
	cur, err := c.GetPreferences(ctx, key)
	if err != nil {
		return nil, err
	}
	mutate(cur)
	if err := c.PutPreferences(ctx, key, cur); err != nil {
		return nil, err
	}
	return cur, nil
}

// OCRStatus mirrors ocrStatus in internal/neoread/ocr.go.
type OCRStatus struct {
	SystemAvailable bool   `json:"systemAvailable"`
	Engine          string `json:"engine"`
	ModelState      string `json:"modelState"`
	DownloadedBytes int64  `json:"downloadedBytes"`
	TotalBytes      int64  `json:"totalBytes"`
}

func (c *Client) GetOCR(ctx context.Context) (OCRStatus, error) {
	var out OCRStatus
	err := c.doJSON(ctx, http.MethodGet, "/api/ocr", nil, &out)
	return out, err
}

// UpdateOCR accepts valid server actions: "download", "use-system", "use-paddle", "dismiss".
func (c *Client) UpdateOCR(ctx context.Context, action string) (OCRStatus, error) {
	var out OCRStatus
	err := c.doJSON(ctx, http.MethodPost, "/api/ocr", map[string]any{"action": action}, &out)
	return out, err
}

// GPUStatus mirrors gpuStatus in internal/neoread/gpu.go.
type GPUStatus struct {
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
	Enabled   bool   `json:"enabled"`
	Notice    bool   `json:"notice"`
}

func (c *Client) GetGPU(ctx context.Context) (GPUStatus, error) {
	var out GPUStatus
	err := c.doJSON(ctx, http.MethodGet, "/api/gpu", nil, &out)
	return out, err
}

func (c *Client) UpdateGPU(ctx context.Context, action string) (GPUStatus, error) {
	var out GPUStatus
	err := c.doJSON(ctx, http.MethodPost, "/api/gpu", map[string]any{"action": action}, &out)
	return out, err
}

// JournalRankConfig mirrors journal_ranks.go config payload.
type JournalRankConfig struct {
	Enabled    bool     `json:"enabled"`
	FilterMode string   `json:"filterMode"`
	Selected   []string `json:"selected"`
	HasKey     bool     `json:"hasKey,omitempty"`
	Key        *string  `json:"key,omitempty"`
}

func (c *Client) GetJournalRankConfig(ctx context.Context) (JournalRankConfig, error) {
	var out JournalRankConfig
	err := c.doJSON(ctx, http.MethodGet, "/api/journal-ranks/config", nil, &out)
	if out.Selected == nil {
		out.Selected = []string{}
	}
	if out.FilterMode == "" {
		out.FilterMode = "include"
	}
	return out, err
}

func (c *Client) PutJournalRankConfig(ctx context.Context, cfg JournalRankConfig) (JournalRankConfig, error) {
	if cfg.Selected == nil {
		cfg.Selected = []string{}
	}
	if cfg.FilterMode == "" {
		cfg.FilterMode = "include"
	}
	// Strip HasKey because backend decode() uses DisallowUnknownFields().
	reqBody := struct {
		Enabled    bool     `json:"enabled"`
		FilterMode string   `json:"filterMode"`
		Selected   []string `json:"selected"`
		Key        *string  `json:"key,omitempty"`
	}{
		Enabled:    cfg.Enabled,
		FilterMode: cfg.FilterMode,
		Selected:   cfg.Selected,
		Key:        cfg.Key,
	}
	var out JournalRankConfig
	err := c.doJSON(ctx, http.MethodPut, "/api/journal-ranks/config", reqBody, &out)
	return out, err
}

func (c *Client) GetAIConfig(ctx context.Context) (neoread.AIConfig, error) {
	var cfg neoread.AIConfig
	err := c.doJSON(ctx, http.MethodGet, "/api/ai/config", nil, &cfg)
	return cfg, err
}

func (c *Client) PutAIConfig(ctx context.Context, cfg neoread.AIConfig) (neoread.AIConfig, error) {
	var out neoread.AIConfig
	err := c.doJSON(ctx, http.MethodPut, "/api/ai/config", cfg, &out)
	return out, err
}

// ProviderStatus mirrors /api/providers entries.
type ProviderStatus struct {
	ID            string `json:"id"`
	AuthMethod    string `json:"authMethod"`
	Installed     bool   `json:"installed"`
	Authenticated bool   `json:"authenticated"`
	Status        string `json:"status"`
}

func (c *Client) ListProviders(ctx context.Context) ([]ProviderStatus, error) {
	var out []ProviderStatus
	err := c.doJSON(ctx, http.MethodGet, "/api/providers", nil, &out)
	return out, err
}

// TestConnection probes a configured provider capability via query params
// (?model=...&capability=...) matching internal/neoread/connections.go:472.
func (c *Client) TestConnection(ctx context.Context, provider, model, capability string) (neoread.Capability, error) {
	q := url.Values{}
	if strings.TrimSpace(model) != "" {
		q.Set("model", strings.TrimSpace(model))
	}
	if strings.TrimSpace(capability) != "" {
		q.Set("capability", strings.TrimSpace(capability))
	}
	path := "/api/ai/test/" + url.PathEscape(provider)
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out neoread.Capability
	err := c.doJSON(ctx, http.MethodPost, path, nil, &out)
	return out, err
}

func (c *Client) LoginPiProvider(ctx context.Context, provider string) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodPost, "/api/ai/auth/"+url.PathEscape(provider), map[string]any{}, &out)
	return out, err
}

func (c *Client) LogoutPiProvider(ctx context.Context, provider string) error {
	return c.doJSON(ctx, http.MethodDelete, "/api/ai/auth/"+url.PathEscape(provider), nil, nil)
}

// ConnectorStatus mirrors /api/connector/status.
type ConnectorStatus struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

func (c *Client) GetConnectorStatus(ctx context.Context) (ConnectorStatus, error) {
	var out ConnectorStatus
	err := c.doJSON(ctx, http.MethodGet, "/api/connector/status", nil, &out)
	return out, err
}

// PaperRefreshProgress mirrors paperRefreshProgress in paper_refresh.go.
type PaperRefreshProgress struct {
	Status    string `json:"status"`
	Total     int    `json:"total"`
	Processed int    `json:"processed"`
	Failed    int    `json:"failed"`
	Skipped   int    `json:"skipped"`
}

func (c *Client) GetPaperRefreshStatus(ctx context.Context) (PaperRefreshProgress, error) {
	var out PaperRefreshProgress
	err := c.doJSON(ctx, http.MethodGet, "/api/diagnostics/paper-refresh", nil, &out)
	return out, err
}

func (c *Client) StartPaperRefresh(ctx context.Context) (PaperRefreshProgress, error) {
	var out PaperRefreshProgress
	err := c.doJSON(ctx, http.MethodPost, "/api/diagnostics/paper-refresh", map[string]any{}, &out)
	return out, err
}

func (c *Client) ExportDiagnostics(ctx context.Context) ([]byte, error) {
	data, _, err := c.doRaw(ctx, http.MethodGet, "/api/diagnostics/export", nil)
	return data, err
}

// --- Zotero & EndNote Importers ---

// ImportScanEntry mirrors zoteroEntry / endnoteEntry fields returned by scan endpoints.
type ImportScanEntry struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Filename    string   `json:"filename"`
	Collections []string `json:"collections"`
	Tags        []string `json:"tags"`
	Notes       int      `json:"notes"`
	Annotations int      `json:"annotations"`
	Size        int64    `json:"size"`
	Issue       string   `json:"issue,omitempty"`
	Warnings    []string `json:"warnings,omitempty"`
}

// ImportScanResult mirrors zoteroScan / endnoteScan.
type ImportScanResult struct {
	ID        string            `json:"id"`
	Directory string            `json:"directory"`
	Entries   []ImportScanEntry `json:"entries"`
	Warnings  []string          `json:"warnings,omitempty"`
}

// ImportEntryResult mirrors zoteroImportResult / endnoteImportResult.
type ImportEntryResult struct {
	DocumentID  string   `json:"documentId"`
	Status      string   `json:"status"`
	Notes       int      `json:"notes"`
	Annotations int      `json:"annotations"`
	Warnings    []string `json:"warnings,omitempty"`
}

func (c *Client) ZoteroDefaults(ctx context.Context) (string, error) {
	var out struct {
		Directory string `json:"directory"`
	}
	err := c.doJSON(ctx, http.MethodGet, "/api/import/zotero", nil, &out)
	return out.Directory, err
}

func (c *Client) ScanZotero(ctx context.Context, directory, linkedBase string) (ImportScanResult, error) {
	var out ImportScanResult
	err := c.doJSON(ctx, http.MethodPost, "/api/import/zotero/scan", map[string]any{
		"directory":  directory,
		"linkedBase": linkedBase,
	}, &out)
	return out, err
}

func (c *Client) ImportZoteroEntry(ctx context.Context, scanID, entryID, library string, allowLarge, autoTranslate bool) (ImportEntryResult, error) {
	if library == "" {
		library = "papers"
	}
	var out ImportEntryResult
	err := c.doJSON(ctx, http.MethodPost, "/api/import/zotero", map[string]any{
		"scanId":        scanID,
		"entryId":       entryID,
		"library":       library,
		"allowLarge":    allowLarge,
		"autoTranslate": autoTranslate,
	}, &out)
	return out, err
}

func (c *Client) ScanEndNote(ctx context.Context, directory string) (ImportScanResult, error) {
	var out ImportScanResult
	err := c.doJSON(ctx, http.MethodPost, "/api/import/endnote/scan", map[string]any{
		"directory": directory,
	}, &out)
	return out, err
}

func (c *Client) ImportEndNoteEntry(ctx context.Context, scanID, entryID, library string, allowLarge, autoTranslate bool) (ImportEntryResult, error) {
	if library == "" {
		library = "papers"
	}
	var out ImportEntryResult
	err := c.doJSON(ctx, http.MethodPost, "/api/import/endnote", map[string]any{
		"scanId":        scanID,
		"entryId":       entryID,
		"library":       library,
		"allowLarge":    allowLarge,
		"autoTranslate": autoTranslate,
	}, &out)
	return out, err
}

// --- Word / WPS Citation Transactions ---

func (c *Client) CiteOp(ctx context.Context, transaction string, op any) (json.RawMessage, error) {
	var raw json.RawMessage
	err := c.doJSON(ctx, http.MethodPost, "/api/cite/transactions/"+url.PathEscape(transaction)+"/call", op, &raw)
	return raw, err
}

func (c *Client) CiteComplete(ctx context.Context, transaction, errText string) error {
	return c.doJSON(ctx, http.MethodPost, "/api/cite/transactions/"+url.PathEscape(transaction)+"/complete", map[string]any{
		"activate": true,
		"error":    errText,
	}, nil)
}
