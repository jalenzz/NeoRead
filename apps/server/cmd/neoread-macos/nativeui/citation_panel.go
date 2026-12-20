package nativeui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"neoread.local/server/cmd/neoread-macos/nativeclient"
	"neoread.local/server/internal/neoread"
)

const (
	citePrefixCitation     = "NEOREAD_CITATION"
	citePrefixBibliography = "NEOREAD_BIBLIOGRAPHY"
	cslCitationSchema      = "https://github.com/citation-style-language/schema/raw/master/csl-citation.json"
)

// CitationCommand carries the active Word/WPS plugin command for the floating panel.
type CitationCommand struct {
	Transaction string
	Command     string // addEditCitation | addEditBibliography | setDocPrefs | refresh | removeCodes
	DocumentID  string
	Client      string
}

// CitationItem represents one cited document inside a citation cluster (UI model).
type CitationItem struct {
	DocID          string         `json:"id"`
	Title          string         `json:"title"`
	Author         string         `json:"author"`
	Year           int            `json:"year,omitempty"`
	Venue          string         `json:"venue,omitempty"`
	DOI            string         `json:"doi,omitempty"`
	Locator        string         `json:"locator,omitempty"`
	Label          string         `json:"label,omitempty"`
	Prefix         string         `json:"prefix,omitempty"`
	Suffix         string         `json:"suffix,omitempty"`
	SuppressAuthor bool           `json:"suppressAuthor,omitempty"`
	RawItemData    map[string]any `json:"-"`
}

// Wire types matching apps/web/src/cite/codes.ts & protocol.ts byte-for-byte.

type wireCitationItem struct {
	ID             string         `json:"id"`
	URIs           []string       `json:"uris"`
	ItemData       map[string]any `json:"itemData"`
	Locator        string         `json:"locator,omitempty"`
	Label          string         `json:"label,omitempty"`
	Prefix         string         `json:"prefix,omitempty"`
	Suffix         string         `json:"suffix,omitempty"`
	SuppressAuthor bool           `json:"suppress-author,omitempty"`
}

type wireCitationProps struct {
	PlainCitation string `json:"plainCitation,omitempty"`
	NoteIndex     int    `json:"noteIndex"`
	DontUpdate    bool   `json:"dontUpdate,omitempty"`
	Unsorted      bool   `json:"unsorted,omitempty"`
}

type wireCitation struct {
	CitationID    string             `json:"citationID"`
	Properties    wireCitationProps  `json:"properties"`
	CitationItems []wireCitationItem `json:"citationItems"`
	Schema        string             `json:"schema,omitempty"`
}

type wireBibliographyData struct {
	Uncited []string `json:"uncited"`
	Omitted []string `json:"omitted"`
}

// CiteDocumentPrefs mirrors DocumentPrefs in apps/web/src/cite/codes.ts.
type CiteDocumentPrefs struct {
	StyleID          string `json:"styleId"`
	Locale           string `json:"locale"`
	NoteType         int    `json:"noteType"`
	AutomaticUpdates bool   `json:"automaticUpdates"`
}

// CiteDocumentData mirrors DocumentData in apps/web/src/cite/codes.ts.
type CiteDocumentData struct {
	DataVersion int               `json:"dataVersion"`
	SessionID   string            `json:"sessionID"`
	Prefs       CiteDocumentPrefs `json:"prefs"`
}

type wireDocumentField struct {
	Code      string `json:"code"`
	Text      string `json:"text"`
	NoteIndex int    `json:"noteIndex"`
}

type wireDocumentState struct {
	Fields       []wireDocumentField `json:"fields"`
	Cursor       *int                `json:"cursor"`
	FieldsBefore int                 `json:"fieldsBefore"`
	Data         string              `json:"data"`
	CanInsert    bool                `json:"canInsert"`
}

func randomCiteID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// EncodeDocumentData serializes DocumentData matching apps/web/src/cite/codes.ts.
func EncodeDocumentData(data CiteDocumentData) string {
	if data.DataVersion == 0 {
		data.DataVersion = 1
	}
	if data.SessionID == "" {
		data.SessionID = randomCiteID()
	}
	if data.Prefs.StyleID == "" {
		data.Prefs.StyleID = "apa"
	}
	if data.Prefs.Locale == "" {
		data.Prefs.Locale = "zh-CN"
	}
	b, _ := json.Marshal(data)
	return string(b)
}

// ParseDocumentData decodes stored Word/WPS document preferences JSON.
func ParseDocumentData(raw string) (CiteDocumentData, bool) {
	if strings.TrimSpace(raw) == "" {
		return CiteDocumentData{
			DataVersion: 1,
			SessionID:   randomCiteID(),
			Prefs:       CiteDocumentPrefs{StyleID: "apa", Locale: "zh-CN", NoteType: 0, AutomaticUpdates: true},
		}, false
	}
	var out CiteDocumentData
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out.DataVersion != 1 || out.Prefs.StyleID == "" {
		return CiteDocumentData{
			DataVersion: 1,
			SessionID:   randomCiteID(),
			Prefs:       CiteDocumentPrefs{StyleID: "apa", Locale: "zh-CN", NoteType: 0, AutomaticUpdates: true},
		}, false
	}
	if out.SessionID == "" {
		out.SessionID = randomCiteID()
	}
	if out.Prefs.Locale == "" {
		out.Prefs.Locale = "zh-CN"
	}
	return out, true
}

func buildCSLItemData(it CitationItem) map[string]any {
	if len(it.RawItemData) > 0 {
		return it.RawItemData
	}
	data := map[string]any{
		"id":    it.DocID,
		"type":  "article-journal",
		"title": it.Title,
	}
	if strings.TrimSpace(it.Author) != "" {
		data["author"] = []map[string]string{{"literal": strings.TrimSpace(it.Author)}}
	}
	if it.Year > 0 {
		data["issued"] = map[string]any{"date-parts": [][]int{{it.Year}}}
	}
	if strings.TrimSpace(it.Venue) != "" {
		data["container-title"] = strings.TrimSpace(it.Venue)
	}
	if strings.TrimSpace(it.DOI) != "" {
		data["DOI"] = strings.TrimSpace(it.DOI)
	}
	return data
}

func citationItemFromWire(w wireCitationItem) CitationItem {
	it := CitationItem{
		DocID:          w.ID,
		Locator:        w.Locator,
		Label:          w.Label,
		Prefix:         w.Prefix,
		Suffix:         w.Suffix,
		SuppressAuthor: w.SuppressAuthor,
		RawItemData:    w.ItemData,
	}
	if t, ok := w.ItemData["title"].(string); ok {
		it.Title = t
	}
	if v, ok := w.ItemData["container-title"].(string); ok {
		it.Venue = v
	}
	if d, ok := w.ItemData["DOI"].(string); ok {
		it.DOI = d
	}
	if authors, ok := w.ItemData["author"].([]any); ok && len(authors) > 0 {
		var names []string
		for _, raw := range authors {
			if m, ok := raw.(map[string]any); ok {
				if lit, ok := m["literal"].(string); ok && lit != "" {
					names = append(names, lit)
				} else if fam, ok := m["family"].(string); ok && fam != "" {
					if giv, ok := m["given"].(string); ok && giv != "" {
						names = append(names, fam+", "+giv)
					} else {
						names = append(names, fam)
					}
				}
			}
		}
		it.Author = strings.Join(names, "; ")
	}
	if issued, ok := w.ItemData["issued"].(map[string]any); ok {
		if dp, ok := issued["date-parts"].([]any); ok && len(dp) > 0 {
			if row, ok := dp[0].([]any); ok && len(row) > 0 {
				if yf, ok := row[0].(float64); ok {
					it.Year = int(yf)
				}
			}
		}
	}
	return it
}

// EncodeCitationCode encodes a citation cluster into the exact NEOREAD_CITATION
// field code format defined by apps/web/src/cite/codes.ts.
func EncodeCitationCode(citationID string, noteIndex int, plainCitation string, items []CitationItem) string {
	if citationID == "" {
		citationID = randomCiteID()
	}
	wireItems := make([]wireCitationItem, 0, len(items))
	for _, it := range items {
		wireItems = append(wireItems, wireCitationItem{
			ID:             it.DocID,
			URIs:           []string{"neoread://paper/" + it.DocID},
			ItemData:       buildCSLItemData(it),
			Locator:        it.Locator,
			Label:          it.Label,
			Prefix:         it.Prefix,
			Suffix:         it.Suffix,
			SuppressAuthor: it.SuppressAuthor,
		})
	}
	payload := wireCitation{
		CitationID: citationID,
		Properties: wireCitationProps{
			PlainCitation: plainCitation,
			NoteIndex:     noteIndex,
		},
		CitationItems: wireItems,
		Schema:        cslCitationSchema,
	}
	b, _ := json.Marshal(payload)
	return citePrefixCitation + " " + string(b)
}

// ParseCitationField parses a NEOREAD_CITATION or legacy READER_CITATION field code.
func ParseCitationField(code string) (citationID string, noteIndex int, dontUpdate bool, items []CitationItem, ok bool) {
	trimmed := strings.TrimSpace(code)
	if strings.HasPrefix(trimmed, "READER_") {
		trimmed = "NEOREAD_" + strings.TrimPrefix(trimmed, "READER_")
	}
	if !strings.HasPrefix(trimmed, citePrefixCitation) {
		return "", 0, false, nil, false
	}
	start := strings.IndexByte(trimmed, '{')
	end := strings.LastIndexByte(trimmed, '}')
	if start < 0 || end < start {
		return "", 0, false, nil, false
	}
	var wc wireCitation
	if err := json.Unmarshal([]byte(trimmed[start:end+1]), &wc); err != nil || len(wc.CitationItems) == 0 {
		return "", 0, false, nil, false
	}
	out := make([]CitationItem, 0, len(wc.CitationItems))
	for _, wi := range wc.CitationItems {
		out = append(out, citationItemFromWire(wi))
	}
	id := wc.CitationID
	if id == "" {
		id = randomCiteID()
	}
	return id, wc.Properties.NoteIndex, wc.Properties.DontUpdate, out, true
}

// IsBibliographyField reports whether a Word field code is a NeoRead bibliography.
func IsBibliographyField(code string) bool {
	trimmed := strings.TrimSpace(code)
	if strings.HasPrefix(trimmed, "READER_") {
		trimmed = "NEOREAD_" + strings.TrimPrefix(trimmed, "READER_")
	}
	return strings.HasPrefix(trimmed, citePrefixBibliography)
}

// EncodeBibliographyCode encodes a NEOREAD_BIBLIOGRAPHY field code.
func EncodeBibliographyCode(uncited, omitted []string) string {
	if uncited == nil {
		uncited = []string{}
	}
	if omitted == nil {
		omitted = []string{}
	}
	b, _ := json.Marshal(wireBibliographyData{Uncited: uncited, Omitted: omitted})
	return citePrefixBibliography + " " + string(b)
}

// FormatBibliographyEntries builds formatted bibliography entries from cited items.
func FormatBibliographyEntries(items []CitationItem, style string) [][]map[string]any {
	seen := map[string]bool{}
	var unique []CitationItem
	for _, it := range items {
		if seen[it.DocID] {
			continue
		}
		seen[it.DocID] = true
		unique = append(unique, it)
	}
	entries := make([][]map[string]any, 0, len(unique))
	for i, it := range unique {
		author := strings.TrimSpace(it.Author)
		if author == "" {
			author = "Unknown"
		}
		yearStr := "n.d."
		if it.Year > 0 {
			yearStr = fmt.Sprint(it.Year)
		}
		var line string
		switch style {
		case "gbt7714":
			line = fmt.Sprintf("[%d]\t%s. %s[J]. %s, %s.", i+1, author, it.Title, it.Venue, yearStr)
		case "ieee":
			line = fmt.Sprintf("[%d]\t%s, \"%s,\" %s, %s.", i+1, author, it.Title, it.Venue, yearStr)
		case "mla":
			line = fmt.Sprintf("%s. \"%s.\" %s, %s.", author, it.Title, it.Venue, yearStr)
		default: // apa, chicago
			line = fmt.Sprintf("%s (%s). %s.", author, yearStr, it.Title)
			if it.Venue != "" {
				line += " " + it.Venue + "."
			}
			if it.DOI != "" {
				line += " https://doi.org/" + it.DOI
			}
		}
		entries = append(entries, []map[string]any{{"text": line}})
	}
	return entries
}

func defaultBibFormat(style string) map[string]any {
	numeric := style == "gbt7714" || style == "ieee"
	align := any(false)
	if numeric {
		align = "flush"
	}
	return map[string]any{
		"hangingIndent":    !numeric,
		"secondFieldAlign": align,
		"maxOffset":        4,
		"lineSpacing":      1,
		"entrySpacing":     1,
	}
}

// CitationPanelState holds reactive state and callbacks for the pure-MyGo
// floating Word/WPS citation Panel window.
type CitationPanelState struct {
	Command    CitationCommand
	Client     *nativeclient.Client
	OnCall     func(ctx context.Context, op map[string]any) (json.RawMessage, error)
	OnComplete func(errText string)

	Docs              *ui.Signal[[]neoread.Document]
	Query             *ui.Signal[string]
	Items             *ui.Signal[[]CitationItem]
	ActiveItemIdx     *ui.Signal[int]
	Style             *ui.Signal[string]
	Locale            *ui.Signal[string]
	NoteType          *ui.Signal[int]
	AutoUpdates       *ui.Signal[bool]
	SessionID         *ui.Signal[string]
	EditingCitationID *ui.Signal[string]
	EditingNoteIndex  *ui.Signal[int]
	PrefsMode         *ui.Signal[bool]
	Busy              *ui.Signal[bool]
	StatusText        *ui.Signal[string]
	ErrorText         *ui.Signal[string]
}

// NewCitationPanelState creates a CitationPanelState for a citation transaction.
func NewCitationPanelState(
	cmd CitationCommand,
	client *nativeclient.Client,
	onCall func(ctx context.Context, op map[string]any) (json.RawMessage, error),
	onComplete func(errText string),
) *CitationPanelState {
	return &CitationPanelState{
		Command:    cmd,
		Client:     client,
		OnCall:     onCall,
		OnComplete: onComplete,

		Docs:              ui.NewSignalFunc([]neoread.Document{}, nil),
		Query:             ui.NewSignal(""),
		Items:             ui.NewSignalFunc([]CitationItem{}, nil),
		ActiveItemIdx:     ui.NewSignal(-1),
		Style:             ui.NewSignal("apa"),
		Locale:            ui.NewSignal("zh-CN"),
		NoteType:          ui.NewSignal(0),
		AutoUpdates:       ui.NewSignal(true),
		SessionID:         ui.NewSignal(randomCiteID()),
		EditingCitationID: ui.NewSignal(""),
		EditingNoteIndex:  ui.NewSignal(0),
		PrefsMode:         ui.NewSignal(cmd.Command == "setDocPrefs"),
		Busy:              ui.NewSignal(false),
		StatusText:        ui.NewSignal(""),
		ErrorText:         ui.NewSignal(""),
	}
}

// FormatInlineCitation renders the inline citation cluster preview & Word run text.
func FormatInlineCitation(items []CitationItem, style string) string {
	if len(items) == 0 {
		return ""
	}
	parts := make([]string, 0, len(items))
	for i, it := range items {
		var seg string
		switch style {
		case "ieee", "gbt7714":
			seg = fmt.Sprintf("%d", i+1)
			if it.Locator != "" {
				seg += ", " + it.Locator
			}
		default: // apa, mla, chicago
			author := shortAuthor(it.Author)
			year := "n.d."
			if it.Year > 0 {
				year = fmt.Sprint(it.Year)
			}
			if it.SuppressAuthor {
				seg = year
			} else if style == "mla" {
				seg = author
			} else {
				seg = author + ", " + year
			}
			if it.Locator != "" {
				seg += ", " + it.Locator
			}
		}
		if it.Prefix != "" {
			seg = strings.TrimSpace(it.Prefix) + " " + seg
		}
		if it.Suffix != "" {
			seg = seg + " " + strings.TrimSpace(it.Suffix)
		}
		parts = append(parts, seg)
	}
	if style == "ieee" || style == "gbt7714" {
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return "(" + strings.Join(parts, "; ") + ")"
}

func shortAuthor(author string) string {
	a := strings.TrimSpace(author)
	if a == "" {
		return "Unknown"
	}
	if idx := strings.IndexAny(a, ",;&"); idx > 0 {
		a = strings.TrimSpace(a[:idx])
	}
	fields := strings.Fields(a)
	if len(fields) > 0 {
		return fields[len(fields)-1]
	}
	return a
}

// CitationPanelView builds the pure-MyGo floating citation Panel view.
func CitationPanelView(st *CitationPanelState) func() {
	return func() {
		c := ui.Current()
		post := c.Post

		complete := func(errText string) {
			if st.OnComplete != nil {
				st.OnComplete(errText)
			}
		}

		callOp := func(ctx context.Context, op map[string]any) (json.RawMessage, error) {
			if st.OnCall != nil {
				return st.OnCall(ctx, op)
			}
			if st.Client != nil && st.Command.Transaction != "" {
				return st.Client.CiteOp(ctx, st.Command.Transaction, op)
			}
			return nil, nil
		}

		// Hydrate library documents + current Word/WPS document state (prefs & existing citation at cursor).
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if st.Client != nil {
				if docs, err := st.Client.ListDocuments(ctx); err == nil {
					pdfs := FilterPDFDocuments(docs)
					post(func() { st.Docs.Set(pdfs) })
				}
			}
			if st.OnCall != nil || (st.Client != nil && st.Command.Transaction != "") {
				if raw, err := callOp(ctx, map[string]any{"op": "Document.getState"}); err == nil && len(raw) > 0 {
					var ds wireDocumentState
					if json.Unmarshal(raw, &ds) == nil {
						docData, hasPrefs := ParseDocumentData(ds.Data)
						var existingID string
						var existingNoteIdx int
						var existingItems []CitationItem
						if st.Command.Command == "addEditCitation" && ds.Cursor != nil && *ds.Cursor >= 0 && *ds.Cursor < len(ds.Fields) {
							if cid, nIdx, _, items, ok := ParseCitationField(ds.Fields[*ds.Cursor].Code); ok {
								existingID = cid
								existingNoteIdx = nIdx
								existingItems = items
							}
						}
						post(func() {
							if hasPrefs {
								st.Style.Set(docData.Prefs.StyleID)
								st.Locale.Set(docData.Prefs.Locale)
								st.NoteType.Set(docData.Prefs.NoteType)
								st.AutoUpdates.Set(docData.Prefs.AutomaticUpdates)
								st.SessionID.Set(docData.SessionID)
							}
							if len(existingItems) > 0 && len(st.Items.Peek()) == 0 {
								st.EditingCitationID.Set(existingID)
								st.EditingNoteIndex.Set(existingNoteIdx)
								st.Items.Set(existingItems)
								st.ActiveItemIdx.Set(0)
							}
						})
					}
				}
			}
		}()

		buildAllUpdates := func(ds wireDocumentState, style string, overrideIdx int, overrideCode, overrideText string, forceBibIdx int) []map[string]any {
			var allCited []CitationItem
			var updates []map[string]any
			for i, field := range ds.Fields {
				if i == overrideIdx {
					if _, _, _, parsed, ok := ParseCitationField(overrideCode); ok {
						allCited = append(allCited, parsed...)
					}
					updates = append(updates, map[string]any{
						"index": i,
						"code":  overrideCode,
						"text":  []map[string]any{{"text": overrideText}},
					})
					continue
				}
				if cid, nIdx, dontUpdate, parsed, ok := ParseCitationField(field.Code); ok {
					allCited = append(allCited, parsed...)
					if !dontUpdate && overrideIdx < 0 {
						rendered := FormatInlineCitation(parsed, style)
						updates = append(updates, map[string]any{
							"index": i,
							"code":  EncodeCitationCode(cid, nIdx, rendered, parsed),
							"text":  []map[string]any{{"text": rendered}},
						})
					}
				}
			}
			// Update existing bibliography fields or newly inserted bibliography field.
			bibUpdated := false
			for i, field := range ds.Fields {
				if IsBibliographyField(field.Code) || i == forceBibIdx {
					entries := FormatBibliographyEntries(allCited, style)
					updates = append(updates, map[string]any{
						"index": i,
						"code":  EncodeBibliographyCode(nil, nil),
						"bibliography": map[string]any{
							"entries": entries,
							"format":  defaultBibFormat(style),
						},
					})
					bibUpdated = true
				}
			}
			if forceBibIdx >= 0 && !bibUpdated {
				entries := FormatBibliographyEntries(allCited, style)
				updates = append(updates, map[string]any{
					"index": forceBibIdx,
					"code":  EncodeBibliographyCode(nil, nil),
					"bibliography": map[string]any{
						"entries": entries,
						"format":  defaultBibFormat(style),
					},
				})
			}
			return updates
		}

		insertCitation := func() {
			items := st.Items.Peek()
			if len(items) == 0 {
				st.ErrorText.Set("请至少选择一篇文献")
				return
			}
			style := st.Style.Peek()
			inlineText := FormatInlineCitation(items, style)
			fieldCode := EncodeCitationCode(st.EditingCitationID.Peek(), st.EditingNoteIndex.Peek(), inlineText, items)
			noteType := st.NoteType.Peek()

			st.Busy.Set(true)
			st.ErrorText.Set("")
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()

				var ds wireDocumentState
				if rawState, err := callOp(ctx, map[string]any{"op": "Document.getState"}); err == nil && len(rawState) > 0 {
					_ = json.Unmarshal(rawState, &ds)
				}

				insertIdx := 0
				if ds.Cursor != nil && *ds.Cursor >= 0 && *ds.Cursor < len(ds.Fields) {
					insertIdx = *ds.Cursor
				} else {
					rawIns, insErr := callOp(ctx, map[string]any{
						"op":       "Document.insertField",
						"kind":     "citation",
						"noteType": noteType,
					})
					if insErr != nil {
						post(func() {
							st.Busy.Set(false)
							st.ErrorText.Set(insErr.Error())
						})
						return
					}
					var insRes struct {
						Index int `json:"index"`
					}
					_ = json.Unmarshal(rawIns, &insRes)
					insertIdx = insRes.Index
					// Insert placeholder slot in ds.Fields so bibliography refresh includes the new citation.
					newField := wireDocumentField{Code: fieldCode, Text: inlineText, NoteIndex: noteType}
					if insertIdx >= 0 && insertIdx <= len(ds.Fields) {
						ds.Fields = slices.Insert(ds.Fields, insertIdx, newField)
					} else {
						ds.Fields = append(ds.Fields, newField)
						insertIdx = len(ds.Fields) - 1
					}
				}

				updates := buildAllUpdates(ds, style, insertIdx, fieldCode, inlineText, -1)
				_, err := callOp(ctx, map[string]any{
					"op":      "Document.updateFields",
					"updates": updates,
				})
				if err != nil {
					post(func() {
						st.Busy.Set(false)
						st.ErrorText.Set(err.Error())
					})
					return
				}
				post(func() {
					st.Busy.Set(false)
					complete("")
				})
			}()
		}

		savePrefs := func() {
			dataJSON := EncodeDocumentData(CiteDocumentData{
				DataVersion: 1,
				SessionID:   st.SessionID.Peek(),
				Prefs: CiteDocumentPrefs{
					StyleID:          st.Style.Peek(),
					Locale:           st.Locale.Peek(),
					NoteType:         st.NoteType.Peek(),
					AutomaticUpdates: st.AutoUpdates.Peek(),
				},
			})
			st.Busy.Set(true)
			st.ErrorText.Set("")
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				_, err := callOp(ctx, map[string]any{
					"op":   "Document.setData",
					"data": dataJSON,
				})
				if err != nil {
					post(func() {
						st.Busy.Set(false)
						st.ErrorText.Set(err.Error())
					})
					return
				}
				post(func() {
					st.Busy.Set(false)
					if st.Command.Command == "setDocPrefs" {
						complete("")
					} else {
						st.PrefsMode.Set(false)
						st.StatusText.Set("已保存文档引用样式")
					}
				})
			}()
		}

		runDocAction := func(action string) {
			style := st.Style.Peek()
			st.Busy.Set(true)
			st.ErrorText.Set("")
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				var err error
				rawState, stateErr := callOp(ctx, map[string]any{"op": "Document.getState"})
				if stateErr != nil {
					post(func() {
						st.Busy.Set(false)
						st.ErrorText.Set(stateErr.Error())
					})
					return
				}
				var ds wireDocumentState
				_ = json.Unmarshal(rawState, &ds)
				if docData, ok := ParseDocumentData(ds.Data); ok {
					style = docData.Prefs.StyleID
				}

				switch action {
				case "addEditBibliography":
					bibIdx := -1
					for i, f := range ds.Fields {
						if IsBibliographyField(f.Code) {
							bibIdx = i
							break
						}
					}
					if bibIdx < 0 {
						rawIns, insErr := callOp(ctx, map[string]any{"op": "Document.insertField", "kind": "bibliography", "noteType": 0})
						if insErr != nil {
							err = insErr
							break
						}
						var insRes struct {
							Index int `json:"index"`
						}
						_ = json.Unmarshal(rawIns, &insRes)
						bibIdx = insRes.Index
					}
					updates := buildAllUpdates(ds, style, -1, "", "", bibIdx)
					if len(updates) > 0 {
						_, err = callOp(ctx, map[string]any{"op": "Document.updateFields", "updates": updates})
					}
				case "removeCodes":
					indexes := make([]int, len(ds.Fields))
					for i := range indexes {
						indexes[i] = i
					}
					if len(indexes) > 0 {
						_, err = callOp(ctx, map[string]any{"op": "Document.removeFields", "indexes": indexes, "keepText": true})
					}
				default: // refresh
					updates := buildAllUpdates(ds, style, -1, "", "", -1)
					if len(updates) > 0 {
						_, err = callOp(ctx, map[string]any{"op": "Document.updateFields", "updates": updates})
					}
				}
				post(func() {
					st.Busy.Set(false)
					if err != nil {
						st.ErrorText.Set(err.Error())
						return
					}
					complete("")
				})
			}()
		}

		// Filtered library search results.
		matches := ui.NewMemoFunc(func() []neoread.Document {
			q := strings.ToLower(strings.TrimSpace(st.Query.Get()))
			docs := st.Docs.Get()
			var out []neoread.Document
			for _, d := range docs {
				if q == "" || strings.Contains(strings.ToLower(docDisplayTitle(d)+" "+d.Author+" "+d.Metadata.Venue+" "+d.Metadata.DOI), q) {
					out = append(out, d)
					if len(out) >= 30 {
						break
					}
				}
			}
			return out
		}, nil)

		locatorSig := ui.NewSignal("")
		prefixSig := ui.NewSignal("")
		suffixSig := ui.NewSignal("")
		suppressSig := ui.NewSignal(false)

		loadActiveItem := func(idx int) {
			list := st.Items.Peek()
			if idx < 0 || idx >= len(list) {
				return
			}
			it := list[idx]
			locatorSig.Set(it.Locator)
			prefixSig.Set(it.Prefix)
			suffixSig.Set(it.Suffix)
			suppressSig.Set(it.SuppressAuthor)
		}

		applyActiveItemEdits := func() {
			idx := st.ActiveItemIdx.Peek()
			list := slices.Clone(st.Items.Peek())
			if idx < 0 || idx >= len(list) {
				return
			}
			list[idx].Locator = strings.TrimSpace(locatorSig.Peek())
			list[idx].Prefix = strings.TrimSpace(prefixSig.Peek())
			list[idx].Suffix = strings.TrimSpace(suffixSig.Peek())
			list[idx].SuppressAuthor = suppressSig.Peek()
			st.Items.Set(list)
		}

		addDocToCitation := func(d neoread.Document) {
			list := slices.Clone(st.Items.Peek())
			for i, it := range list {
				if it.DocID == d.ID {
					st.ActiveItemIdx.Set(i)
					loadActiveItem(i)
					return
				}
			}
			list = append(list, CitationItem{
				DocID:  d.ID,
				Title:  docDisplayTitle(d),
				Author: d.Author,
				Year:   DocumentYear(d),
				Venue:  d.Metadata.Venue,
				DOI:    d.Metadata.DOI,
			})
			st.Items.Set(list)
			st.ActiveItemIdx.Set(len(list) - 1)
			loadActiveItem(len(list) - 1)
			st.Query.Set("")
		}

		ui.Shortcut(0, ui.KeyEscape, func() {
			complete("")
		})

		ui.Column().Style(s.Of(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Padding(14),
			s.Gap(10),
			s.Radius(14),
			s.BorderWidth(1),
			s.BorderColor(colorBorder),
			s.Background(colorBg),
			s.TextColor(colorInk),
		)).Children(func() {
			// Frameless draggable header bar.
			ui.Row().DragWindow().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text("NeoRead 引注").Style(styleTitle)
					if st.Command.Client != "" {
						ui.Text(st.Command.Client).Style(stylePill)
					}
				})
				ui.Row().Style(s.Gap(6)).Children(func() {
					ui.Button(func() string {
						if st.PrefsMode.Get() {
							return "返回引用"
						}
						return "样式设置"
					}).OnClick(func() {
						st.PrefsMode.Update(func(v bool) bool { return !v })
					})
					ui.Button("取消").OnClick(func() { complete("") })
				})
			})

			ui.Divider()

			ui.Show(func() bool { return st.ErrorText.Get() != "" }, func() {
				ui.Text(st.ErrorText).Style(s.FontSize(12), s.TextColor(colorDanger))
			})
			ui.Show(func() bool { return st.StatusText.Get() != "" }, func() {
				ui.Text(st.StatusText).Style(s.FontSize(12), s.TextColor(colorSuccess))
			})

			ui.Show(st.PrefsMode, func() {
				// Document Citation Preferences mode.
				ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Gap(12)).Children(func() {
					ui.Text("文档引注样式设置").Style(styleSubtitle)
					settingsRow("引用样式 (CSL)", "应用于当前 Word / WPS 文档的引注与参考文献格式", func() {
						ui.SelectNamed(st.Style, []string{"apa", "gbt7714", "ieee", "mla", "chicago"}, func(v string) string {
							switch v {
							case "gbt7714":
								return "GB/T 7714-2015"
							case "ieee":
								return "IEEE"
							case "mla":
								return "MLA 9th"
							case "chicago":
								return "Chicago"
							default:
								return "APA 7th"
							}
						}).Label("文档引用样式")
					})
					settingsRow("引注语言", "控制 et al. / 等、页码与标点格式", func() {
						ui.SelectNamed(st.Locale, []string{"zh-CN", "en-US"}, func(v string) string {
							if v == "en-US" {
								return "English (US)"
							}
							return "简体中文"
						}).Label("引注语言")
					})
					settingsRow("自动更新引注", "插入引用时自动同步刷新文档参考文献表", func() {
						ui.Switch(st.AutoUpdates, "自动更新引注")
					})
					ui.Spacer()
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
						ui.PrimaryButton("应用样式").Disabled(st.Busy).OnClick(savePrefs)
					})
				})
			}, func() {
				if st.Command.Command == "addEditBibliography" || st.Command.Command == "refresh" || st.Command.Command == "removeCodes" {
					actionTitle := "刷新全部引注与参考文献"
					if st.Command.Command == "addEditBibliography" {
						actionTitle = "插入 / 更新参考文献列表"
					} else if st.Command.Command == "removeCodes" {
						actionTitle = "移除引注域代码（保留纯文本）"
					}
					ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
						ui.Text(actionTitle).Style(styleSubtitle)
						ui.PrimaryButton("立即执行").Disabled(st.Busy).OnClick(func() {
							runDocAction(st.Command.Command)
						})
					})
					return
				}

				// Citation Picker & Multi-item Editor.
				ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Gap(10)).Children(func() {
					// Selected citation pills.
					ui.Show(func() bool { return len(st.Items.Get()) > 0 }, func() {
						ui.Column().Style(s.Of(styleCard, s.Width(s.Fill), s.Gap(8))).Children(func() {
							ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
								ui.For(st.Items, func(it CitationItem) string { return it.DocID }, func(it CitationItem) {
									ui.Row().Style(s.Of(styleBrandPill, s.Gap(4), s.Align(s.Center))).Children(func() {
										ui.Button(fmt.Sprintf("%s (%d)", shortAuthor(it.Author), it.Year)).
											Style(s.FontSize(11), s.Padding(1, 4, 1, 4)).
											OnClick(func() {
												for i, cur := range st.Items.Peek() {
													if cur.DocID == it.DocID {
														st.ActiveItemIdx.Set(i)
														loadActiveItem(i)
														return
													}
												}
											})
										ui.Button("×").Label("移除引用 " + it.Title).Style(s.FontSize(11), s.Padding(0, 3, 0, 3)).OnClick(func() {
											next := slices.DeleteFunc(slices.Clone(st.Items.Peek()), func(cur CitationItem) bool { return cur.DocID == it.DocID })
											st.Items.Set(next)
											st.ActiveItemIdx.Set(-1)
										})
									})
								})
							})

							ui.Text(func() string {
								return "预览：" + FormatInlineCitation(st.Items.Get(), st.Style.Get())
							}).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(colorInk))
						})
					})

					// Active citation item options (locator, prefix, suffix, suppress author).
					ui.Show(func() bool {
						idx := st.ActiveItemIdx.Get()
						return idx >= 0 && idx < len(st.Items.Get())
					}, func() {
						ui.Column().Style(s.Of(styleCard, s.Width(s.Fill), s.Gap(8))).Children(func() {
							ui.Text("条目选项").Style(styleSectionHeader)
							ui.Row().Style(s.Gap(8)).Children(func() {
								ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
									ui.Text("页码 / 定位").Style(styleSmall)
									ui.TextInput(locatorSig).Placeholder("p. 12").Label("引用页码").OnChange(applyActiveItemEdits)
								})
								ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
									ui.Text("前缀").Style(styleSmall)
									ui.TextInput(prefixSig).Placeholder("see").Label("引用前缀").OnChange(applyActiveItemEdits)
								})
								ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
									ui.Text("后缀").Style(styleSmall)
									ui.TextInput(suffixSig).Placeholder("for details").Label("引用后缀").OnChange(applyActiveItemEdits)
								})
							})
							ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Checkbox(suppressSig, "省略作者名")
								ui.Button("应用条目修改").OnClick(applyActiveItemEdits)
							})
						})
					})

					// Search input.
					ui.SearchField(st.Query).
						Placeholder("搜索书库中的论文或书籍标题、作者、DOI…").
						OnSubmit(func() {
							list := matches.Peek()
							if len(list) > 0 {
								addDocToCitation(list[0])
							}
						}).
						Label("引用文献搜索").
						Style(s.Width(s.Fill)).
						Focus()

					// Search results list.
					ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							ui.Show(func() bool { return len(matches.Get()) == 0 }, func() {
								ui.Text("未找到匹配文献").Style(styleMuted)
							}, func() {
								ui.For(matches, func(d neoread.Document) string { return d.ID }, func(d neoread.Document) {
									ui.Row().
										Style(s.Of(
											styleCard,
											s.Width(s.Fill),
											s.Justify(s.SpaceBetween),
											s.Align(s.Center),
											s.Hover(s.Background(colorSurfaceHover)),
										)).
										OnClick(func() { addDocToCitation(d) }).
										Children(func() {
											ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
												ui.Text(docDisplayTitle(d)).Style(s.FontSize(13), s.FontWeight(s.Medium), s.NoWrap(true))
												meta := d.Author
												if y := DocumentYear(d); y > 0 {
													meta += fmt.Sprintf(" · %d", y)
												}
												if d.Metadata.Venue != "" {
													meta += " · " + d.Metadata.Venue
												}
												ui.Text(meta).Style(styleSmall)
											})
											ui.Button("添加").Label("添加引用 " + docDisplayTitle(d)).OnClick(func() {
												addDocToCitation(d)
											})
										})
								})
							})
						})
					})

					// Bottom action bar.
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Padding(4, 0, 0, 0)).Children(func() {
						ui.Text(func() string {
							return fmt.Sprintf("已选 %d 篇文献 · Enter 插入", len(st.Items.Get()))
						}).Style(styleMuted)
						ui.Row().Style(s.Gap(8)).Children(func() {
							ui.Button("清空").Disabled(func() bool { return len(st.Items.Get()) == 0 }).OnClick(func() {
								st.Items.Set([]CitationItem{})
								st.ActiveItemIdx.Set(-1)
							})
							ui.PrimaryButton("插入引用").Disabled(func() bool { return st.Busy.Get() || len(st.Items.Get()) == 0 }).OnClick(insertCitation)
						})
					})
				})
			})
		})
	}
}
