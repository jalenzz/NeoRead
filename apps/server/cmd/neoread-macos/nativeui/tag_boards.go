package nativeui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"neoread.local/server/cmd/neoread-macos/nativeclient"
	"neoread.local/server/internal/neoread"
)

func renderTagBoardDialog(app *AppStore, panel ui.Element) {
	boardID := app.DialogBoardID.Peek()
	initialName := ""
	initialTags := ""
	initialMatch := "any"
	if boardID != "" {
		for _, b := range app.TagBoards.Peek() {
			if b.ID == boardID {
				initialName = b.Name
				initialTags = strings.Join(b.Tags, ", ")
				initialMatch = b.Match
				break
			}
		}
	}

	panel.Label("标签看板").Style(s.Width(460))
	nameSig := ui.NewSignal(initialName)
	tagsSig := ui.NewSignal(initialTags)
	matchSig := ui.NewSignal(initialMatch)
	errMsg := ui.NewSignal("")
	busy := ui.NewSignal(false)

	title := "新建标签看板"
	if boardID != "" {
		title = "编辑标签看板"
	}

	ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Text(title).Style(styleTitle)
		labeledField("看板名称", nameSig, "例如 系统架构书单")
		labeledField("标签（逗号分隔）", tagsSig, "systems, distributed, storage")

		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text("匹配规则").Style(styleSmall)
			ui.SelectNamed(matchSig, []string{"any", "all"}, func(v string) string {
				if v == "all" {
					return "同时包含全部标签"
				}
				return "包含任一标签"
			}).Label("标签匹配方式")
		})

		ui.Show(func() bool { return errMsg.Get() != "" }, func() {
			ui.Text(errMsg).Style(s.FontSize(12), s.TextColor(colorDanger))
		})

		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("取消").OnClick(func() { app.ActiveDialog.Set("") })
			ui.PrimaryButton("保存看板").Disabled(busy).OnClick(func() {
				name := strings.TrimSpace(nameSig.Peek())
				var tags []string
				for _, raw := range strings.Split(tagsSig.Peek(), ",") {
					if t := strings.TrimSpace(raw); t != "" {
						tags = append(tags, t)
					}
				}
				if name == "" || len(tags) == 0 {
					errMsg.Set("请填写看板名称和至少一个标签")
					return
				}
				match := matchSig.Peek()
				if app.Client == nil {
					boards := slices.Clone(app.TagBoards.Peek())
					if boardID == "" {
						nb := neoread.TagBoard{ID: fmt.Sprintf("board-%d", time.Now().UnixNano()), Name: name, Tags: tags, Match: match}
						boards = append(boards, nb)
						app.ActiveNav.Set("board:" + nb.ID)
					} else {
						for i := range boards {
							if boards[i].ID == boardID {
								boards[i].Name = name
								boards[i].Tags = tags
								boards[i].Match = match
							}
						}
					}
					app.TagBoards.Set(boards)
					app.ActiveDialog.Set("")
					app.Notify("标签看板已保存", false)
					return
				}
				busy.Set(true)
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					saved, err := app.Client.SaveTagBoard(ctx, boardID, name, tags, match)
					if err == nil {
						_ = app.RefreshLibrary(ctx)
					}
					app.PostUI(func() {
						busy.Set(false)
						if err != nil {
							errMsg.Set(err.Error())
							return
						}
						app.ActiveNav.Set("board:" + saved.ID)
						app.ActiveDialog.Set("")
						app.Notify("标签看板已保存", false)
					})
				}()
			})
		})
	})
}

func renderDocumentOverviewDialog(app *AppStore, panel ui.Element) {
	docID := app.DialogDocID.Peek()
	docTitle := "文档概览"
	if d, ok := app.DocumentByID(docID); ok {
		docTitle = docDisplayTitle(d)
	}
	panel.Label("文档概览").Style(s.Width(640), s.Height(520))

	overview := ui.NewSignalFunc(nativeclient.DocumentOverview{Status: "idle"}, nil)
	loading := ui.NewSignal(false)
	errMsg := ui.NewSignal("")
	var mdOpts markdown.Options

	loadOverview := func() {
		if app.Client == nil || docID == "" {
			return
		}
		loading.Set(true)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			ov, err := app.Client.GetOverview(ctx, docID)
			app.PostUI(func() {
				loading.Set(false)
				if err != nil {
					errMsg.Set(err.Error())
					return
				}
				overview.Set(ov)
				errMsg.Set("")
			})
		}()
	}
	loadOverview()

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(12)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
				ui.Text("文档概览").Style(styleTitle)
				ui.Text(docTitle).Style(styleMuted)
			})
			ui.Row().Style(s.Gap(6)).Children(func() {
				ui.Button("刷新").Disabled(loading).OnClick(loadOverview)
				ui.PrimaryButton("生成 / 更新").Disabled(loading).OnClick(func() {
					if app.Client == nil || docID == "" {
						return
					}
					loading.Set(true)
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
						defer cancel()
						ov, err := app.Client.RequestOverview(ctx, docID, true)
						app.PostUI(func() {
							loading.Set(false)
							if err != nil {
								errMsg.Set(err.Error())
								return
							}
							overview.Set(ov)
						})
					}()
				})
				ui.Show(func() bool { return overview.Get().Status == "running" }, func() {
					ui.Button("取消生成").OnClick(func() {
						if app.Client == nil || docID == "" {
							return
						}
						go func() {
							ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
							defer cancel()
							_ = app.Client.CancelOverview(ctx, docID)
							loadOverview()
						}()
					})
				})
			})
		})

		ui.Show(func() bool { return errMsg.Get() != "" }, func() {
			ui.Text(errMsg).Style(s.FontSize(12), s.TextColor(colorDanger))
		})

		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Padding(12), s.Radius(8), s.BorderWidth(1), s.BorderColor(colorBorder), s.Background(colorSurface)).Children(func() {
			markdown.View(func() string {
				ov := overview.Get()
				if content := ov.FormatMarkdown(); content != "" {
					return content
				}
				switch ov.Status {
				case "running", "queued":
					if ov.TotalPassages > 0 {
						return fmt.Sprintf("正在后台生成文档概览（%d / %d 段），请稍候点击刷新…", ov.CompiledPassages, ov.TotalPassages)
					}
					return "正在后台生成文档概览，请稍候点击刷新…"
				case "failed":
					return "生成失败：" + ov.Error
				default:
					return "暂无概览内容，点击右上角“生成 / 更新”即可开始。"
				}
			}, &mdOpts)
		})

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			ui.Button("关闭").OnClick(func() { app.ActiveDialog.Set("") })
		})
	})
}

func renderProcessingUsageDialog(app *AppStore, panel ui.Element) {
	docID := app.DialogDocID.Peek()
	panel.Label("处理统计").Style(s.Width(520), s.Height(420))
	initialReport := "暂无处理消耗记录"
	if app.Client != nil && docID != "" {
		initialReport = "正在加载处理统计…"
	}
	reportText := ui.NewSignal(initialReport)

	if app.Client != nil && docID != "" {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			rep, err := app.Client.ProcessingUsage(ctx, docID)
			app.PostUI(func() {
				if err != nil {
					reportText.Set("无法读取统计：" + err.Error())
					return
				}
				reportText.Set(formatUsageReport(rep))
			})
		}()
	}

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(12)).Children(func() {
		ui.Text("文档处理与模型消耗统计").Style(styleTitle)
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Padding(12), s.Radius(8), s.BorderWidth(1), s.BorderColor(colorBorder), s.Background(colorSurface)).Children(func() {
			ui.Text(reportText).Style(s.FontSize(12))
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			ui.Button("关闭").OnClick(func() { app.ActiveDialog.Set("") })
		})
	})
}

func formatUsageReport(rep neoread.UsageReport) string {
	if len(rep.Calls) == 0 && rep.Total.TotalTokens == 0 {
		return "暂无模型调用记录。"
	}
	cached := int64(0)
	if rep.Total.CachedInputTokens != nil {
		cached = *rep.Total.CachedInputTokens
	}
	var b strings.Builder
	fmt.Fprintf(&b, "总 Token：%d（输入 %d · 输出 %d · 缓存读取 %d）\n", rep.Total.TotalTokens, rep.Total.InputTokens, rep.Total.OutputTokens, cached)
	fmt.Fprintf(&b, "调用次数：%d（失败 %d · 部分 %d · 未知 %d）\n", len(rep.Calls), rep.FailedCalls, rep.PartialCalls, rep.UnknownCalls)
	if rep.ElapsedMs > 0 {
		fmt.Fprintf(&b, "累计耗时：%.1f 秒\n", float64(rep.ElapsedMs)/1000.0)
	}
	if len(rep.Stages) > 0 {
		b.WriteString("\n按阶段耗时：\n")
		for _, st := range rep.Stages {
			fmt.Fprintf(&b, "- %s：%.1f 秒\n", st.Stage, float64(st.DurationMs)/1000.0)
		}
	}
	return strings.TrimSpace(b.String())
}
