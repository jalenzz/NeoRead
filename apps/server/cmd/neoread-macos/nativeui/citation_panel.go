package nativeui

import (
	"context"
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

// CitationCommand carries the active Word/WPS plugin command for the floating panel.
type CitationCommand struct {
	Transaction string
	Command     string // addEditCitation | addEditBibliography | setDocPrefs | refresh | removeCodes
	DocumentID  string
	Client      string
}

// CitationItem represents one cited document inside a citation cluster.
type CitationItem struct {
	DocID          string `json:"id"`
	Title          string `json:"title"`
	Author         string `json:"author"`
	Year           int    `json:"year,omitempty"`
	Venue          string `json:"venue,omitempty"`
	Locator        string `json:"locator,omitempty"`
	Prefix         string `json:"prefix,omitempty"`
	Suffix         string `json:"suffix,omitempty"`
	SuppressAuthor bool   `json:"suppressAuthor,omitempty"`
}

// CitationStylePrefs configures the document's citation style and locale.
type CitationStylePrefs struct {
	Style    string `json:"style"`    // apa | gbt7714 | ieee | mla | chicago
	Language string `json:"language"` // zh-CN | en-US
}

// CitationPanelState holds reactive state and callbacks for the pure-MyGo
// floating Word/WPS citation Panel window.
type CitationPanelState struct {
	Command    CitationCommand
	Client     *nativeclient.Client
	OnCall     func(ctx context.Context, op map[string]any) (json.RawMessage, error)
	OnComplete func(errText string)

	Docs          *ui.Signal[[]neoread.Document]
	Query         *ui.Signal[string]
	Items         *ui.Signal[[]CitationItem]
	ActiveItemIdx *ui.Signal[int]
	Style         *ui.Signal[string]
	Locale        *ui.Signal[string]
	PrefsMode     *ui.Signal[bool]
	Busy          *ui.Signal[bool]
	StatusText    *ui.Signal[string]
	ErrorText     *ui.Signal[string]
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

		Docs:          ui.NewSignalFunc([]neoread.Document{}, nil),
		Query:         ui.NewSignal(""),
		Items:         ui.NewSignalFunc([]CitationItem{}, nil),
		ActiveItemIdx: ui.NewSignal(-1),
		Style:         ui.NewSignal("apa"),
		Locale:        ui.NewSignal("zh-CN"),
		PrefsMode:     ui.NewSignal(cmd.Command == "setDocPrefs"),
		Busy:          ui.NewSignal(false),
		StatusText:    ui.NewSignal(""),
		ErrorText:     ui.NewSignal(""),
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

		// Load library documents for search.
		if st.Client != nil {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if docs, err := st.Client.ListDocuments(ctx); err == nil {
					pdfs := FilterPDFDocuments(docs)
					post(func() { st.Docs.Set(pdfs) })
				}
			}()
		}

		// Non-interactive commands execute cleanly and can be confirmed or cancelled.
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

		insertCitation := func() {
			items := st.Items.Peek()
			if len(items) == 0 {
				st.ErrorText.Set("请至少选择一篇文献")
				return
			}
			style := st.Style.Peek()
			inlineText := FormatInlineCitation(items, style)
			codeBytes, _ := json.Marshal(map[string]any{
				"items": items,
				"style": style,
			})
			fieldCode := "NEOREAD_CITATION " + string(codeBytes)

			st.Busy.Set(true)
			st.ErrorText.Set("")
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()

				var insertIdx int
				if rawState, err := callOp(ctx, map[string]any{"op": "Document.getState"}); err == nil && len(rawState) > 0 {
					var docState struct {
						Cursor *int `json:"cursor"`
					}
					if json.Unmarshal(rawState, &docState) == nil && docState.Cursor != nil {
						insertIdx = *docState.Cursor
					} else {
						rawIns, insErr := callOp(ctx, map[string]any{
							"op":       "Document.insertField",
							"kind":     "citation",
							"noteType": 0,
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
					}
				}

				_, err := callOp(ctx, map[string]any{
					"op": "Document.updateFields",
					"updates": []map[string]any{{
						"index": insertIdx,
						"code":  fieldCode,
						"text":  []map[string]any{{"text": inlineText}},
					}},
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
			prefsJSON, _ := json.Marshal(CitationStylePrefs{
				Style:    st.Style.Peek(),
				Language: st.Locale.Peek(),
			})
			st.Busy.Set(true)
			st.ErrorText.Set("")
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				_, err := callOp(ctx, map[string]any{
					"op":   "Document.setData",
					"data": string(prefsJSON),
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
			st.Busy.Set(true)
			st.ErrorText.Set("")
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				var err error
				switch action {
				case "addEditBibliography":
					_, err = callOp(ctx, map[string]any{"op": "Document.insertField", "kind": "bibliography", "noteType": 0})
				case "removeCodes":
					if raw, e := callOp(ctx, map[string]any{"op": "Document.getState"}); e == nil {
						var ds struct {
							Fields []any `json:"fields"`
						}
						_ = json.Unmarshal(raw, &ds)
						indexes := make([]int, len(ds.Fields))
						for i := range indexes {
							indexes[i] = i
						}
						_, err = callOp(ctx, map[string]any{"op": "Document.removeFields", "indexes": indexes, "keepText": true})
					} else {
						err = e
					}
				default: // refresh
					_, err = callOp(ctx, map[string]any{"op": "Document.getState"})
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
					ui.Spacer()
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
						ui.PrimaryButton("应用样式").Disabled(st.Busy).OnClick(savePrefs)
					})
				})
			}, func() {
				if st.Command.Command == "addEditBibliography" || st.Command.Command == "refresh" || st.Command.Command == "removeCodes" {
					ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
						ui.Text("文档引注操作：" + st.Command.Command).Style(styleSubtitle)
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
