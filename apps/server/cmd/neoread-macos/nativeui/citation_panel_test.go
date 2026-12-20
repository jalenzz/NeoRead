package nativeui

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"neoread.local/server/internal/neoread"
)

func TestCitationProtocolCodesAndDocumentDataParity(t *testing.T) {
	items := []CitationItem{{
		DocID: "p1", Title: "Attention Is All You Need", Author: "Ashish Vaswani",
		Year: 2017, Venue: "NeurIPS", DOI: "10.48550/arXiv.1706.03762",
		Locator: "p. 4", Prefix: "see", SuppressAuthor: true,
	}}
	code := EncodeCitationCode("cite-123", 0, "(see 2017, p. 4)", items)
	if !strings.HasPrefix(code, "NEOREAD_CITATION ") || !strings.Contains(code, `"citationID":"cite-123"`) ||
		!strings.Contains(code, `"citationItems"`) || !strings.Contains(code, `"suppress-author":true`) ||
		!strings.Contains(code, cslCitationSchema) {
		t.Fatalf("citation code does not match codes.ts schema: %s", code)
	}

	cid, noteIdx, dontUpdate, parsed, ok := ParseCitationField(code)
	if !ok || cid != "cite-123" || noteIdx != 0 || dontUpdate || len(parsed) != 1 {
		t.Fatalf("failed to parse citation code: ok=%v cid=%q items=%+v", ok, cid, parsed)
	}
	if parsed[0].DocID != "p1" || parsed[0].Year != 2017 || parsed[0].Locator != "p. 4" || !parsed[0].SuppressAuthor {
		t.Fatalf("round-trip citation item mismatch: %+v", parsed[0])
	}

	rawData := EncodeDocumentData(CiteDocumentData{
		DataVersion: 1,
		SessionID:   "sess-1",
		Prefs:       CiteDocumentPrefs{StyleID: "gbt7714", Locale: "zh-CN", NoteType: 0, AutomaticUpdates: true},
	})
	if !strings.Contains(rawData, `"dataVersion":1`) || !strings.Contains(rawData, `"styleId":"gbt7714"`) {
		t.Fatalf("document data does not match codes.ts schema: %s", rawData)
	}
	parsedData, ok := ParseDocumentData(rawData)
	if !ok || parsedData.Prefs.StyleID != "gbt7714" || parsedData.SessionID != "sess-1" {
		t.Fatalf("round-trip document data mismatch: %+v ok=%v", parsedData, ok)
	}
}

func TestCitationPanelSearchMultiEditInsertAndPrefs(t *testing.T) {
	var mu sync.Mutex
	var ops []map[string]any
	completed := false
	completedErr := ""
	updatedCh := make(chan struct{}, 2)

	existingCode := EncodeCitationCode("existing-cite-1", 0, "(Vaswani, 2017)", []CitationItem{{
		DocID: "p1", Title: "Attention Is All You Need", Author: "Ashish Vaswani", Year: 2017, Venue: "NeurIPS",
	}})
	existingDocData := EncodeDocumentData(CiteDocumentData{
		DataVersion: 1, SessionID: "sess-abc",
		Prefs: CiteDocumentPrefs{StyleID: "apa", Locale: "en-US", NoteType: 0, AutomaticUpdates: true},
	})

	st := NewCitationPanelState(
		CitationCommand{Transaction: "tx-42", Command: "addEditCitation", DocumentID: "doc-1", Client: "word-mac"},
		nil,
		func(ctx context.Context, op map[string]any) (json.RawMessage, error) {
			mu.Lock()
			ops = append(ops, op)
			mu.Unlock()
			switch op["op"] {
			case "Document.getState":
				b, _ := json.Marshal(wireDocumentState{
					Fields:    []wireDocumentField{{Code: existingCode, Text: "(Vaswani, 2017)"}},
					Cursor:    new(int), // points at index 0!
					Data:      existingDocData,
					CanInsert: true,
				})
				return b, nil
			case "Document.updateFields":
				defer func() {
					select {
					case updatedCh <- struct{}{}:
					default:
					}
				}()
				return json.RawMessage(`{}`), nil
			default:
				return json.RawMessage(`{}`), nil
			}
		},
		func(errText string) {
			mu.Lock()
			completed = true
			completedErr = errText
			mu.Unlock()
		},
	)
	st.Docs.Set([]neoread.Document{
		{ID: "p1", Type: "pdf", Library: ModePapers, Title: "Attention Is All You Need", Author: "Ashish Vaswani", Metadata: neoread.PaperMetadata{Date: "2017", Venue: "NeurIPS"}},
		{ID: "p2", Type: "pdf", Library: ModePapers, Title: "BERT Pre-training", Author: "Jacob Devlin", Metadata: neoread.PaperMetadata{Date: "2019", Venue: "NAACL"}},
	})

	tt := ui.NewTester(CitationPanelView(st), 720, 660)
	// Wait for mount-time Document.getState to prefill cursor citation!
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if len(st.Items.Peek()) == 1 && st.EditingCitationID.Peek() == "existing-cite-1" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(st.Items.Peek()) != 1 || st.EditingCitationID.Peek() != "existing-cite-1" {
		t.Fatalf("expected existing cursor citation prefilled, items=%+v id=%q", st.Items.Peek(), st.EditingCitationID.Peek())
	}

	// Add second citation alongside the prefilled existing one.
	if err := tt.Click("添加引用 BERT Pre-training"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("预览：(Vaswani, 2017; Devlin, 2019)") {
		t.Fatalf("expected combined inline citation preview, got %q", tt.Texts())
	}

	// Insert updated citation: must update existing index 0 with codes.ts schema (no insertField needed).
	if err := tt.Click("插入引用"); err != nil {
		t.Fatal(err)
	}
	<-updatedCh
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		mu.Lock()
		done := completed
		mu.Unlock()
		if done {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if !completed || completedErr != "" {
		t.Fatalf("expected clean completion, completed=%v err=%q", completed, completedErr)
	}
	lastOp := ops[len(ops)-1]
	if lastOp["op"] != "Document.updateFields" {
		t.Fatalf("expected Document.updateFields, got %+v", lastOp)
	}
	rawUpd, _ := json.Marshal(lastOp)
	if !strings.Contains(string(rawUpd), "existing-cite-1") || !strings.Contains(string(rawUpd), "citationItems") {
		t.Fatalf("expected preserved citationID and codes.ts citationItems in updateFields: %s", string(rawUpd))
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}

func TestCitationPanelBibliographyAndRefreshCommands(t *testing.T) {
	citeCode := EncodeCitationCode("c1", 0, "(Vaswani, 2017)", []CitationItem{{
		DocID: "p1", Title: "Attention Is All You Need", Author: "Ashish Vaswani", Year: 2017, Venue: "NeurIPS",
	}})
	bibCode := EncodeBibliographyCode(nil, nil)

	for _, cmd := range []string{"addEditBibliography", "refresh"} {
		t.Run(cmd, func(t *testing.T) {
			var mu sync.Mutex
			var lastUpdate map[string]any
			doneCh := make(chan struct{}, 1)

			st := NewCitationPanelState(
				CitationCommand{Transaction: "tx-" + cmd, Command: cmd, Client: "word-mac"},
				nil,
				func(ctx context.Context, op map[string]any) (json.RawMessage, error) {
					switch op["op"] {
					case "Document.getState":
						fields := []wireDocumentField{{Code: citeCode, Text: "(Vaswani, 2017)"}}
						if cmd == "refresh" {
							fields = append(fields, wireDocumentField{Code: bibCode, Text: ""})
						}
						b, _ := json.Marshal(wireDocumentState{
							Fields: fields,
							Data: EncodeDocumentData(CiteDocumentData{
								DataVersion: 1, SessionID: "s1",
								Prefs: CiteDocumentPrefs{StyleID: "gbt7714", Locale: "zh-CN", AutomaticUpdates: true},
							}),
							CanInsert: true,
						})
						return b, nil
					case "Document.insertField":
						return json.RawMessage(`{"index":1}`), nil
					case "Document.updateFields":
						mu.Lock()
						lastUpdate = op
						mu.Unlock()
						return json.RawMessage(`{}`), nil
					default:
						return json.RawMessage(`{}`), nil
					}
				},
				func(errText string) {
					if errText != "" {
						t.Errorf("unexpected completion error: %s", errText)
					}
					select {
					case doneCh <- struct{}{}:
					default:
					}
				},
			)

			tt := ui.NewTester(CitationPanelView(st), 640, 480)
			if err := tt.Click("立即执行"); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(2 * time.Second)
			completed := false
			for time.Now().Before(deadline) && !completed {
				tt.Frame()
				select {
				case <-doneCh:
					completed = true
				default:
					time.Sleep(5 * time.Millisecond)
				}
			}
			if !completed {
				t.Fatalf("%s did not complete", cmd)
			}
			mu.Lock()
			raw, _ := json.Marshal(lastUpdate)
			mu.Unlock()
			if !strings.Contains(string(raw), "NEOREAD_BIBLIOGRAPHY") || !strings.Contains(string(raw), "Attention Is All You Need") {
				t.Fatalf("%s did not populate bibliography updateFields: %s", cmd, string(raw))
			}
		})
	}
}
