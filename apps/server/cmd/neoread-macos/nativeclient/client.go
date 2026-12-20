// Package nativeclient provides a typed in-process client for NeoRead's
// internal HTTP API, used by the native macOS UI without crossing any WebView.
package nativeclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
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

func (c *Client) doJSON(ctx context.Context, method, path string, in, out any) error {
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
		return err
	}
	defer res.Body.Close()

	data, err := io.ReadAll(res.Body)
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

func (c *Client) doRaw(ctx context.Context, method, path string) ([]byte, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, nil)
	if err != nil {
		return nil, nil, err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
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

func (c *Client) ListTrash(ctx context.Context) ([]neoread.Document, error) {
	var docs []neoread.Document
	if err := c.doJSON(ctx, http.MethodGet, "/api/trash", nil, &docs); err != nil {
		return nil, err
	}
	return docs, nil
}

func (c *Client) EmptyTrash(ctx context.Context) error {
	return c.doJSON(ctx, http.MethodDelete, "/api/trash", nil, nil)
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
	var doc neoread.Document
	err := c.doJSON(ctx, http.MethodPost, "/api/documents/"+url.PathEscape(targetID)+"/merge", map[string]any{"from": fromIDs}, &doc)
	return doc, err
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
		return neoread.Document{}, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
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

func (c *Client) ChangeLibraryTags(ctx context.Context, library string, body map[string]any) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodPost, "/api/libraries/"+url.PathEscape(library)+"/tags", body, &out)
	return out, err
}

func (c *Client) ChangeLibraryFolders(ctx context.Context, library string, body map[string]any) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodPost, "/api/libraries/"+url.PathEscape(library)+"/folders", body, &out)
	return out, err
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
		"kind":  "link",
		"title": title,
		"url":   rawURL,
	}, &item)
	return item, err
}

func (c *Client) AddAttachmentFile(ctx context.Context, docID, filePath, title string) (neoread.PaperAttachment, error) {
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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/documents/"+url.PathEscape(docID)+"/attachments", &buf)
	if err != nil {
		return neoread.PaperAttachment{}, err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := c.HTTP.Do(req)
	if err != nil {
		return neoread.PaperAttachment{}, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return neoread.PaperAttachment{}, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var payload struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &payload)
		return neoread.PaperAttachment{}, &APIError{Status: res.StatusCode, Message: payload.Error, Path: "/api/documents/" + docID + "/attachments"}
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

// --- Annotations, Notes & Navigation ---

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
	DocumentID string `json:"documentId"`
	Phase      string `json:"phase"`
	Status     string `json:"status"`
	Stage      string `json:"stage,omitempty"`
	Label      string `json:"label,omitempty"`
	Done       int    `json:"done,omitempty"`
	Total      int    `json:"total,omitempty"`
	Error      string `json:"error,omitempty"`
}

func (c *Client) ListProcessing(ctx context.Context) ([]ProcessingItem, error) {
	var items []ProcessingItem
	err := c.doJSON(ctx, http.MethodGet, "/api/processing", nil, &items)
	return items, err
}

func (c *Client) RetryProcessing(ctx context.Context, docID string) error {
	return c.doJSON(ctx, http.MethodPost, "/api/documents/"+url.PathEscape(docID)+"/processing", map[string]any{}, nil)
}

// DocumentOverview holds /api/documents/{id}/overview data.
type DocumentOverview struct {
	DocumentID string `json:"documentId,omitempty"`
	Status     string `json:"status"`
	Markdown   string `json:"markdown,omitempty"`
	Summary    string `json:"summary,omitempty"`
	Error      string `json:"error,omitempty"`
	UpdatedAt  string `json:"updatedAt,omitempty"`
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

// AssistanceState mirrors /api/documents/{id}/assistance.
type AssistanceState struct {
	Enabled   bool   `json:"enabled"`
	Translate bool   `json:"translate"`
	Status    string `json:"status,omitempty"`
	Done      int    `json:"done,omitempty"`
	Total     int    `json:"total,omitempty"`
	Error     string `json:"error,omitempty"`
}

func (c *Client) GetAssistance(ctx context.Context, docID string) (AssistanceState, error) {
	var st AssistanceState
	err := c.doJSON(ctx, http.MethodGet, "/api/documents/"+url.PathEscape(docID)+"/assistance", nil, &st)
	return st, err
}

func (c *Client) SetAssistance(ctx context.Context, docID string, body map[string]any) (AssistanceState, error) {
	var st AssistanceState
	err := c.doJSON(ctx, http.MethodPost, "/api/documents/"+url.PathEscape(docID)+"/assistance", body, &st)
	return st, err
}

func (c *Client) ExportTranslation(ctx context.Context, docID string, body map[string]any) ([]byte, http.Header, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/documents/"+url.PathEscape(docID)+"/translations/export", bytes.NewReader(raw))
	if err != nil {
		return nil, nil, err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var payload struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &payload)
		return nil, res.Header, &APIError{Status: res.StatusCode, Message: payload.Error, Path: "/api/documents/" + docID + "/translations/export"}
	}
	return data, res.Header, nil
}

func (c *Client) ProcessingUsage(ctx context.Context, docID string) (map[string]any, error) {
	var report map[string]any
	err := c.doJSON(ctx, http.MethodGet, "/api/documents/"+url.PathEscape(docID)+"/processing-usage", nil, &report)
	return report, err
}

// --- Settings, Preferences & System Services ---

func (c *Client) GetSettings(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodGet, "/api/settings", nil, &out)
	return out, err
}

func (c *Client) PutSettings(ctx context.Context, patch map[string]any) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodPut, "/api/settings", patch, &out)
	return out, err
}

func (c *Client) GetPreferences(ctx context.Context, key string) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodGet, "/api/preferences/"+url.PathEscape(key), nil, &out)
	return out, err
}

func (c *Client) PutPreferences(ctx context.Context, key string, value any) error {
	return c.doJSON(ctx, http.MethodPut, "/api/preferences/"+url.PathEscape(key), value, nil)
}

func (c *Client) GetOCR(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodGet, "/api/ocr", nil, &out)
	return out, err
}

func (c *Client) UpdateOCR(ctx context.Context, action string) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodPost, "/api/ocr", map[string]any{"action": action}, &out)
	return out, err
}

func (c *Client) GetGPU(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodGet, "/api/gpu", nil, &out)
	return out, err
}

func (c *Client) UpdateGPU(ctx context.Context, action string) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodPost, "/api/gpu", map[string]any{"action": action}, &out)
	return out, err
}

func (c *Client) GetJournalRankConfig(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodGet, "/api/journal-ranks/config", nil, &out)
	return out, err
}

func (c *Client) PutJournalRankConfig(ctx context.Context, cfg map[string]any) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodPut, "/api/journal-ranks/config", cfg, &out)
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

func (c *Client) TestConnection(ctx context.Context, provider string, body map[string]any) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodPost, "/api/ai/test/"+url.PathEscape(provider), body, &out)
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

func (c *Client) GetPaperRefreshStatus(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodGet, "/api/diagnostics/paper-refresh", nil, &out)
	return out, err
}

func (c *Client) StartPaperRefresh(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodPost, "/api/diagnostics/paper-refresh", map[string]any{}, &out)
	return out, err
}

func (c *Client) ExportDiagnostics(ctx context.Context) ([]byte, error) {
	data, _, err := c.doRaw(ctx, http.MethodGet, "/api/diagnostics/export")
	return data, err
}

// --- Zotero & EndNote Importers ---

func (c *Client) ZoteroDefaults(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodGet, "/api/import/zotero", nil, &out)
	return out, err
}

func (c *Client) ScanZotero(ctx context.Context, dataDir string) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodPost, "/api/import/zotero/scan", map[string]any{"dataDir": dataDir}, &out)
	return out, err
}

func (c *Client) ImportZotero(ctx context.Context, body map[string]any) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodPost, "/api/import/zotero", body, &out)
	return out, err
}

func (c *Client) ScanEndNote(ctx context.Context, body map[string]any) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodPost, "/api/import/endnote/scan", body, &out)
	return out, err
}

func (c *Client) ImportEndNote(ctx context.Context, body map[string]any) (map[string]any, error) {
	var out map[string]any
	err := c.doJSON(ctx, http.MethodPost, "/api/import/endnote", body, &out)
	return out, err
}

// --- Word / WPS Citation Transactions ---

func (c *Client) CiteCall(ctx context.Context, transaction, method string, args any) (json.RawMessage, error) {
	var raw json.RawMessage
	err := c.doJSON(ctx, http.MethodPost, "/api/cite/transactions/"+url.PathEscape(transaction)+"/call", map[string]any{
		"method": method,
		"args":   args,
	}, &raw)
	return raw, err
}

func (c *Client) CiteComplete(ctx context.Context, transaction, errText string) error {
	return c.doJSON(ctx, http.MethodPost, "/api/cite/transactions/"+url.PathEscape(transaction)+"/complete", map[string]any{
		"error": errText,
	}, nil)
}
