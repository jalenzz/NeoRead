package nativeui

import (
	"context"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"neoread.local/server/cmd/neoread-macos/nativeclient"
	"neoread.local/server/internal/neoread"
)

// 1. General & Appearance
func renderSettingsGeneral(app *AppStore) {
	cfg := app.Settings.Peek()
	langSig := ui.NewSignal(settingString(cfg, "language", app.Lang.Peek()))
	appearanceSig := ui.NewSignal(settingString(cfg, "appearance", app.Appearance.Peek()))
	systemLightSig := ui.NewSignal(settingString(cfg, "systemLightMode", "light"))
	darkContrastSig := ui.NewSignal(settingString(cfg, "pdfDarkContrast", "soft"))
	darkImageModeSig := ui.NewSignal(settingString(cfg, "pdfDarkImageMode", "preserve"))
	defaultLibrary := settingString(cfg, "libraryMode", "")
	if defaultLibrary != ModePapers && defaultLibrary != ModeBooks {
		defaultLibrary = ModePapers
	}
	defaultModeSig := ui.NewSignal(defaultLibrary)
	fontScaleSig := ui.NewSignal(settingString(cfg, "displayScale", "100%"))

	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Text("通用与外观").Style(styleTitle)

		settingsRow("界面语言", "切换界面显示语言（中文 / English）", func() {
			ui.SelectNamed(langSig, []string{"zh", "en"}, func(v string) string {
				if v == "en" {
					return "English"
				}
				return "简体中文"
			}).Label("界面语言")
		})

		settingsRow("外观主题", "跟随系统、浅色、护眼或深色外观", func() {
			ui.SelectNamed(appearanceSig, []string{"system", "light", "sepia", "dark"}, func(v string) string {
				switch v {
				case "light":
					return "浅色"
				case "sepia":
					return "护眼"
				case "dark":
					return "深色"
				default:
					return "跟随系统"
				}
			}).Label("外观主题")
		})

		settingsRow("系统浅色底色", "跟随系统处于浅色时使用的页面风格", func() {
			ui.SelectNamed(systemLightSig, []string{"light", "sepia"}, func(v string) string {
				if v == "sepia" {
					return "护眼纸色"
				}
				return "标准浅色"
			}).Label("系统浅色底色")
		})

		settingsRow("深色对比度", "深色模式下的文字与页面对比度（柔和石墨 / 纯黑高对比）", func() {
			ui.SelectNamed(darkContrastSig, []string{"soft", "high"}, func(v string) string {
				if v == "high" {
					return "高对比（纯黑）"
				}
				return "柔和（石墨）"
			}).Label("深色对比度")
		})

		settingsRow("深色图片策略", "深色阅读时对嵌入图表与位图的处理方式", func() {
			ui.SelectNamed(darkImageModeSig, []string{"preserve", "adaptive", "invert"}, func(v string) string {
				switch v {
				case "adaptive":
					return "自适应调光"
				case "invert":
					return "随页面反色"
				default:
					return "保留原图色彩"
				}
			}).Label("深色图片策略")
		})

		settingsRow("默认书库视图", "启动时优先显示的书库模式", func() {
			ui.SelectNamed(defaultModeSig, []string{ModePapers, ModeBooks}, func(v string) string {
				if v == ModeBooks {
					return "书籍"
				}
				return "论文"
			}).Label("默认书库视图")
		})

		settingsRow("界面文字缩放", "调整阅读器与书库排版比例", func() {
			ui.Select(fontScaleSig, []string{"90%", "100%", "110%", "120%"}).Label("界面文字缩放")
		})

		ui.Row().Style(s.Justify(s.End)).Children(func() {
			ui.PrimaryButton("保存通用设置").OnClick(func() {
				lang := langSig.Peek()
				appearance := appearanceSig.Peek()
				app.Lang.Set(lang)
				app.Appearance.Set(appearance)
				if app.Host != nil {
					_ = app.Host.SetAppearance(appearance)
				}
				saveSettingsPatch(app, map[string]any{
					"language":           lang,
					"appearance":         appearance,
					"systemLightMode":    systemLightSig.Peek(),
					"pdfDarkContrast":    darkContrastSig.Peek(),
					"systemDarkContrast": darkContrastSig.Peek(),
					"pdfDarkImageMode":   darkImageModeSig.Peek(),
					"libraryMode":        defaultModeSig.Peek(),
					"displayScale":       fontScaleSig.Peek(),
				}, "通用与外观设置已保存")
			})
		})
	})
}

// 2. Reading, Highlight Colors & Formulas
func renderSettingsReading(app *AppStore) {
	cfg := app.Settings.Peek()
	selectionTools := ui.NewSignal(settingBool(cfg, "selectionToolsEnabled", true))
	autoCopy := ui.NewSignal(settingBool(cfg, "selectionAutoCopy", false))
	alwaysCards := ui.NewSignal(settingBool(cfg, "alwaysShowNoteCards", false))
	formulaNumbers := ui.NewSignal(settingBool(cfg, "formulaEquationNumbers", true))
	formulaLatex := ui.NewSignal(settingBool(cfg, "formulaRenderLatex", true))
	hlYellow := ui.NewSignal(s.Hex(settingString(cfg, "highlightColorYellow", "#f6d365")))
	hlBlue := ui.NewSignal(s.Hex(settingString(cfg, "highlightColorBlue", "#93c5fd")))
	hlGreen := ui.NewSignal(s.Hex(settingString(cfg, "highlightColorGreen", "#86efac")))
	hlPink := ui.NewSignal(s.Hex(settingString(cfg, "highlightColorPink", "#fda4af")))

	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Text("阅读与标注").Style(styleTitle)

		settingsRow("划词工具栏", "选中 PDF 文本后显示快速高亮与笔记栏", func() {
			ui.Switch(selectionTools, "启用划词工具栏")
		})
		settingsRow("划词自动复制", "选中文字后自动写入系统剪贴板", func() {
			ui.Switch(autoCopy, "自动复制选区")
		})
		settingsRow("常显笔记卡片", "在阅读视图旁持续显示批注卡片（原生 PDFKit 支持拖拽与缩放定位）", func() {
			ui.Switch(alwaysCards, "常显批注卡片")
		})
		ui.Text("当前 macOS 原生 PDFKit 引擎暂未对缺少 /ToUnicode 表的旧 TeX/Type1 数学字体做字形名重映射，遇此类公式划词异常可在其他平台或后续版本回退处理。").Style(styleSmall)
		settingsRow("公式渲染与编号", "渲染 LaTeX 公式并保留公式编号标签", func() {
			ui.Row().Style(s.Gap(12)).Children(func() {
				ui.Checkbox(formulaLatex, "渲染公式")
				ui.Checkbox(formulaNumbers, "显示编号")
			})
		})

		ui.Divider()
		ui.Text("高亮预设颜色").Style(styleSectionHeader)
		activeSwatch := ui.NewSignal("yellow")
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			highlightPresetChip("yellow", "重点黄", hlYellow, activeSwatch)
			highlightPresetChip("blue", "笔记蓝", hlBlue, activeSwatch)
			highlightPresetChip("green", "定义绿", hlGreen, activeSwatch)
			highlightPresetChip("pink", "疑问红", hlPink, activeSwatch)
			ui.Button("恢复默认色").OnClick(func() {
				hlYellow.Set(s.Hex("#f6d365"))
				hlBlue.Set(s.Hex("#93c5fd"))
				hlGreen.Set(s.Hex("#86efac"))
				hlPink.Set(s.Hex("#fda4af"))
			})
		})
		ui.Box().Style(s.Padding(6, 0, 0, 0)).Children(func() {
			ui.DynamicOn(activeSwatch.Get, func(key string) {
				switch key {
				case "blue":
					ui.ColorPicker(hlBlue).Label("笔记蓝")
				case "green":
					ui.ColorPicker(hlGreen).Label("定义绿")
				case "pink":
					ui.ColorPicker(hlPink).Label("疑问红")
				default:
					ui.ColorPicker(hlYellow).Label("重点黄")
				}
			})
		})

		ui.Row().Style(s.Justify(s.End)).Children(func() {
			ui.PrimaryButton("保存阅读设置").OnClick(func() {
				saveSettingsPatch(app, map[string]any{
					"selectionToolsEnabled":  selectionTools.Peek(),
					"selectionAutoCopy":      autoCopy.Peek(),
					"alwaysShowNoteCards":    alwaysCards.Peek(),
					"formulaRenderLatex":     formulaLatex.Peek(),
					"formulaEquationNumbers": formulaNumbers.Peek(),
					"highlightColorYellow":   colorToHex(hlYellow.Peek()),
					"highlightColorBlue":     colorToHex(hlBlue.Peek()),
					"highlightColorGreen":    colorToHex(hlGreen.Peek()),
					"highlightColorPink":     colorToHex(hlPink.Peek()),
				}, "阅读与标注设置已保存")
			})
		})
	})
}

func highlightPresetChip(key, label string, sig *ui.Signal[s.Color], active *ui.Signal[string]) {
	ui.Button(func() string {
		return fmt.Sprintf("%s %s", label, colorToHex(sig.Get()))
	}).Label(label).Style(s.Dynamic(func() s.Attr {
		base := s.Of(s.Padding(5, 10, 5, 10), s.Radius(6), s.FontSize(12), s.BorderWidth(1))
		if active.Get() == key {
			return s.Of(base, s.BorderColor(colorBrand), s.Background(colorBrandSoft))
		}
		return s.Of(base, s.BorderColor(colorBorder), s.Background(colorSurface))
	})).OnClick(func() {
		active.Set(key)
	})
}

func colorToHex(c s.Color) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// 3. Translation & Custom Prompt
func renderSettingsTranslation(app *AppStore) {
	cfg := app.Settings.Peek()
	aiCfg := app.AIConfig.Peek()

	// Backend server.go strictly validates primaryLanguage ∈ {"zh", "en"}.
	initLang := settingString(cfg, "primaryLanguage", "zh")
	if initLang != "zh" && initLang != "en" {
		initLang = "zh"
	}
	primaryLang := ui.NewSignal(initLang)
	autoTranslate := ui.NewSignal(settingBool(cfg, "autoTranslatePDF", false))
	bilingualTitle := ui.NewSignal(settingBool(cfg, "paperTitleTranslation", true))
	initialPrompt := ""
	if aiCfg.TranslationPrompt != nil {
		initialPrompt = *aiCfg.TranslationPrompt
	}
	promptSig := ui.NewSignal(initialPrompt)
	initialWebProvider := ""
	if aiCfg.WebSearch != nil {
		initialWebProvider = aiCfg.WebSearch.Provider
	}
	webSearchProvider := ui.NewSignal(initialWebProvider)

	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Text("翻译与提示词").Style(styleTitle)

		settingsRow("首语言 / 目标翻译语言", "文档翻译与双语标题使用的目标语言（zh / en）", func() {
			ui.SelectNamed(primaryLang, []string{"zh", "en"}, func(v string) string {
				if v == "en" {
					return "English (en)"
				}
				return "中文 (zh)"
			}).Label("目标翻译语言")
		})

		settingsRow("导入 PDF 自动翻译", "导入新 PDF 并完成版面解析后自动启动翻译", func() {
			ui.Switch(autoTranslate, "自动翻译新 PDF")
		})

		settingsRow("论文双语标题", "自动为外文论文生成并展示中文译题", func() {
			ui.Switch(bilingualTitle, "启用双语标题")
		})

		settingsRow("联网检索提供方", "选择用于论文检索增强的搜索引擎", func() {
			ui.SelectNamed(webSearchProvider, []string{"", "keenable", "deepseek"}, func(v string) string {
				switch v {
				case "keenable":
					return "Keenable"
				case "deepseek":
					return "DeepSeek"
				default:
					return "关闭"
				}
			}).Label("联网检索提供方")
		})

		ui.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
			ui.Text("自定义翻译提示词（可选）").Style(styleSectionHeader)
			ui.TextArea(promptSig).Label("翻译提示词").Placeholder("留空使用默认学术翻译提示词，例如指定领域术语风格…").Style(s.Width(s.Fill), s.Height(110))
		})

		ui.Row().Style(s.Justify(s.End)).Children(func() {
			ui.PrimaryButton("保存翻译设置").OnClick(func() {
				saveSettingsPatch(app, map[string]any{
					"primaryLanguage":       primaryLang.Peek(),
					"autoTranslatePDF":      autoTranslate.Peek(),
					"paperTitleTranslation": bilingualTitle.Peek(),
				}, "")
				nextAI := app.AIConfig.Peek()
				p := strings.TrimSpace(promptSig.Peek())
				if p == "" {
					nextAI.TranslationPrompt = nil
				} else {
					nextAI.TranslationPrompt = &p
				}
				prov := webSearchProvider.Peek()
				if prov == "" {
					nextAI.WebSearch = nil
				} else {
					if nextAI.WebSearch == nil {
						nextAI.WebSearch = &neoread.WebSearchConfig{}
					}
					nextAI.WebSearch.Provider = prov
				}
				saveAIConfigAsync(app, nextAI, "翻译与提示词设置已保存")
			})
		})
	})
}

// 4. OCR & GPU (typed human-readable status, exact backend actions)
func renderSettingsOCRGPU(app *AppStore) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Text("OCR 与 GPU 加速").Style(styleTitle)

		ui.Column().Style(styleCard).Children(func() {
			ui.Text("扫描版 PDF OCR").Style(styleSubtitle)
			ui.Text(func() string {
				return formatOCRStatus(app.OCRStatus.Get())
			}).Style(styleMuted)
			ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
				ui.Button("使用 Apple 系统 OCR").Disabled(func() bool {
					return !app.OCRStatus.Get().SystemAvailable
				}).OnClick(func() { updateOCRAsync(app, "use-system") })
				ui.Button("下载离线 OCR 模型").OnClick(func() { updateOCRAsync(app, "download") })
				ui.Button("使用 Paddle 离线 OCR").Disabled(func() bool {
					return app.OCRStatus.Get().ModelState != "ready"
				}).OnClick(func() { updateOCRAsync(app, "use-paddle") })
			})
		})

		ui.Column().Style(styleCard).Children(func() {
			ui.Text("本地版面解析 GPU 加速").Style(styleSubtitle)
			ui.Text(func() string {
				return formatGPUStatus(app.GPUStatus.Get())
			}).Style(styleMuted)
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button("启用 GPU 加速").Disabled(func() bool {
					return !app.GPUStatus.Get().Supported
				}).OnClick(func() { updateGPUAsync(app, "enable") })
				ui.Button("仅使用 CPU").OnClick(func() { updateGPUAsync(app, "disable") })
			})
		})
	})
}

func formatOCRStatus(st nativeclient.OCRStatus) string {
	engineLabel := "未启用"
	switch st.Engine {
	case "system":
		engineLabel = "Apple 系统 Vision OCR"
	case "paddle":
		engineLabel = "Paddle 离线模型"
	}
	modelLabel := "未下载"
	switch st.ModelState {
	case "ready":
		modelLabel = "已就绪"
	case "downloading":
		if st.TotalBytes > 0 {
			pct := float64(st.DownloadedBytes) * 100 / float64(st.TotalBytes)
			modelLabel = fmt.Sprintf("下载中 (%.0f%%)", pct)
		} else {
			modelLabel = "下载中…"
		}
	case "failed":
		modelLabel = "下载失败"
	}
	sys := "不可用"
	if st.SystemAvailable {
		sys = "可用"
	}
	return fmt.Sprintf("当前引擎：%s · 系统 OCR：%s · 离线模型：%s", engineLabel, sys, modelLabel)
}

func formatGPUStatus(st nativeclient.GPUStatus) string {
	if !st.Supported {
		if st.Reason == "no_discrete_gpu" {
			return "当前设备无独立显卡，版面解析将使用 CPU。"
		}
		return "当前系统环境不支持 GPU 加速，版面解析将使用 CPU。"
	}
	if st.Enabled {
		return "GPU 加速已开启（支持硬件加速版面解析）。"
	}
	return "GPU 加速已关闭（当前使用 CPU 解析）。"
}

func updateOCRAsync(app *AppStore, action string) {
	if app.Client == nil {
		app.Notify("OCR 操作已触发："+action, false)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		res, err := app.Client.UpdateOCR(ctx, action)
		if err != nil {
			app.Notify(err.Error(), true)
			return
		}
		app.PostUI(func() { app.OCRStatus.Set(res) })
		app.Notify("OCR 设置已更新", false)
	}()
}

func updateGPUAsync(app *AppStore, action string) {
	if app.Client == nil {
		app.Notify("GPU 操作已触发："+action, false)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		res, err := app.Client.UpdateGPU(ctx, action)
		if err != nil {
			app.Notify(err.Error(), true)
			return
		}
		app.PostUI(func() { app.GPUStatus.Set(res) })
		app.Notify("GPU 设置已更新", false)
	}()
}

// 5. Library Location, Migration & Paper Refresh
func renderSettingsLibrary(app *AppStore) {
	info := LibraryInfo{}
	if app.Host != nil {
		info = app.Host.LibraryInfo()
	}
	refreshProgress := ui.NewSignal(nativeclient.PaperRefreshProgress{Status: "idle"})

	if app.Client != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if st, err := app.Client.GetPaperRefreshStatus(ctx); err == nil {
				app.PostUI(func() { refreshProgress.Set(st) })
			}
		}()
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Text("书库位置与迁移").Style(styleTitle)

		ui.Column().Style(styleCard).Children(func() {
			ui.Text("当前书库路径").Style(styleSectionHeader)
			pathText := info.Current
			if pathText == "" {
				pathText = "默认本地书库"
			}
			ui.Text(pathText).Style(styleBody)
			if info.Warning != "" {
				ui.Text(info.Warning).Style(s.FontSize(12), s.TextColor(colorDanger))
			}

			ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
				ui.Button("在 Finder 中显示").OnClick(func() {
					if app.Host != nil && info.Current != "" {
						_ = app.Host.RevealInFinder(info.Current)
					}
				})
				ui.PrimaryButton("迁移书库到新位置…").OnClick(func() {
					if app.Host == nil {
						return
					}
					go func() {
						if _, err := app.Host.MoveLibrary(); err != nil {
							app.Notify(err.Error(), true)
						}
					}()
				})
				ui.Button("切换到已有书库…").OnClick(func() {
					if app.Host == nil {
						return
					}
					go func() {
						if _, err := app.Host.ChooseExistingLibrary(); err != nil {
							app.Notify(err.Error(), true)
						}
					}()
				})
			})
		})

		ui.Column().Style(styleCard).Children(func() {
			ui.Text("论文元数据批量刷新").Style(styleSubtitle)
			ui.Text("重新检查书库中缺少 DOI/期刊信息的论文元数据。").Style(styleMuted)
			ui.Text(func() string {
				return formatPaperRefreshProgress(refreshProgress.Get())
			}).Style(styleSmall)
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button("开始批量刷新").OnClick(func() {
					if app.Client == nil {
						refreshProgress.Set(nativeclient.PaperRefreshProgress{Status: "running"})
						return
					}
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
						defer cancel()
						res, err := app.Client.StartPaperRefresh(ctx)
						if err != nil {
							app.Notify(err.Error(), true)
							return
						}
						app.PostUI(func() { refreshProgress.Set(res) })
					}()
				})
			})
		})
	})
}

func formatPaperRefreshProgress(p nativeclient.PaperRefreshProgress) string {
	switch p.Status {
	case "running":
		return fmt.Sprintf("刷新中：已处理 %d / %d（跳过 %d，失败 %d）", p.Processed, p.Total, p.Skipped, p.Failed)
	case "completed", "done":
		return fmt.Sprintf("上次刷新完成：共 %d 篇，已处理 %d，跳过 %d，失败 %d", p.Total, p.Processed, p.Skipped, p.Failed)
	default:
		return "状态：空闲"
	}
}

// 6. Paper Services & Word / WPS Cite Plugins
func renderSettingsPapersCite(app *AppStore) {
	jcfg := app.JournalCfg.Peek()
	crossrefEmail := ui.NewSignal(app.CrossrefEmail.Peek())
	rankEnabled := ui.NewSignal(jcfg.Enabled)
	easyScholarKey := ui.NewSignal("")

	initialPlugins := CitePluginStatus{}
	if app.Host != nil {
		initialPlugins = app.Host.GetCitePlugins()
	}
	pluginsSig := ui.NewSignal(initialPlugins)

	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Text("论文服务与引用插件").Style(styleTitle)

		ui.Column().Style(styleCard).Children(func() {
			ui.Text("元数据与期刊分区服务").Style(styleSubtitle)
			labeledField("CrossRef 联系邮箱（礼貌池提速，保存于书库偏好）", crossrefEmail, "name@example.com")
			settingsRow("启用 EasyScholar 期刊分区显示", "在论文库显示中科院 / CCF / JCR 等级徽章", func() {
				ui.Switch(rankEnabled, "启用期刊分区")
			})
			labeledField("EasyScholar SecretKey（留空保持已保存密钥）", easyScholarKey, "输入 EasyScholar 密钥")
			ui.Row().Style(s.Justify(s.End)).Children(func() {
				ui.PrimaryButton("保存论文服务配置").OnClick(func() {
					email := strings.TrimSpace(crossrefEmail.Peek())
					key := strings.TrimSpace(easyScholarKey.Peek())
					curRank := app.JournalCfg.Peek()
					nextRank := nativeclient.JournalRankConfig{
						Enabled:    rankEnabled.Peek(),
						FilterMode: curRank.FilterMode,
						Selected:   curRank.Selected,
					}
					if nextRank.FilterMode == "" {
						nextRank.FilterMode = "include"
					}
					if nextRank.Selected == nil {
						nextRank.Selected = []string{}
					}
					if key != "" {
						nextRank.Key = &key
					}
					if app.Client == nil {
						app.CrossrefEmail.Set(email)
						app.JournalCfg.Set(nextRank)
						app.Notify("论文服务配置已保存", false)
						return
					}
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
						defer cancel()
						if err := app.SaveCrossrefEmail(ctx, email); err != nil {
							app.Notify(err.Error(), true)
							return
						}
						res, err := app.Client.PutJournalRankConfig(ctx, nextRank)
						if err != nil {
							app.Notify(err.Error(), true)
							return
						}
						app.PostUI(func() {
							app.JournalCfg.Set(res)
							easyScholarKey.Set("")
						})
						app.Notify("论文服务配置已保存", false)
					}()
				})
			})
		})

		ui.Column().Style(styleCard).Children(func() {
			ui.Text("浏览器 Connector 服务").Style(styleSubtitle)
			ui.Text(func() string {
				st := app.Connector.Get()
				if st.Available {
					return "本地 Connector 已就绪（支持 Zotero Connector / Word 插件连接）"
				}
				if st.Reason != "" {
					return "不可用：" + st.Reason
				}
				return "未启动"
			}).Style(styleMuted)
		})

		ui.Column().Style(styleCard).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				ui.Text("Word / WPS 引用插件").Style(styleSubtitle)
				ui.Button("重新检测").OnClick(func() {
					if app.Host != nil {
						pluginsSig.Set(app.Host.GetCitePlugins())
					}
				})
			})

			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text("Microsoft Word 插件").Style(styleBody)
					ui.Text(func() string { return pluginsSig.Get().WordDetail }).Style(styleMuted)
				})
				ui.Row().Style(s.Gap(6)).Children(func() {
					ui.Button("安装 Word 插件").OnClick(func() {
						if app.Host == nil {
							return
						}
						go func() {
							st, err := app.Host.InstallCitePlugin("word")
							app.PostUI(func() {
								pluginsSig.Set(st)
								if err != nil {
									app.Notify(err.Error(), true)
								} else {
									app.Notify("Word 引用插件已安装", false)
								}
							})
						}()
					})
					ui.Button("卸载").OnClick(func() {
						if app.Host == nil {
							return
						}
						go func() {
							st, err := app.Host.UninstallCitePlugin("word")
							app.PostUI(func() {
								pluginsSig.Set(st)
								if err != nil {
									app.Notify(err.Error(), true)
								} else {
									app.Notify("Word 引用插件已卸载", false)
								}
							})
						}()
					})
				})
			})

			ui.Divider()

			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text("WPS Office 插件").Style(styleBody)
					ui.Text(func() string {
						d := pluginsSig.Get().WPSDetail
						if d == "" {
							return "macOS 暂不支持 WPS 插件"
						}
						return d
					}).Style(styleMuted)
				})
			})
		})
	})
}

// 7. AI / API / Pi Connections
func renderSettingsConnections(app *AppStore) {
	aiCfg := app.AIConfig.Peek()
	primarySig := ui.NewSignal(aiCfg.Primary)
	initialProto := aiCfg.API.Protocol
	if initialProto == "" {
		initialProto = "openai"
	}
	apiProtoSig := ui.NewSignal(initialProto)
	apiURLSig := ui.NewSignal(aiCfg.API.URL)
	apiKeySig := ui.NewSignal("")
	apiModelSig := ui.NewSignal(aiCfg.API.Model)
	testResult := ui.NewSignal("")

	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Text("模型与连接").Style(styleTitle)

		ui.Column().Style(styleCard).Children(func() {
			ui.Text("订阅连接（Pi SDK OAuth）").Style(styleSubtitle)
			ui.For(app.Providers, func(p nativeclient.ProviderStatus) string { return p.ID }, func(p nativeclient.ProviderStatus) {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Padding(4, 0, 4, 0)).Children(func() {
					ui.Column().Style(s.Gap(2)).Children(func() {
						ui.Text(strings.ToUpper(p.ID)).Style(styleBody)
						ui.Text(p.Status).Style(styleMuted)
					})
					if p.AuthMethod == "oauth" {
						if p.Authenticated {
							ui.Button("断开连接").OnClick(func() {
								if app.Client == nil {
									return
								}
								go func(id string) {
									ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
									defer cancel()
									if err := app.Client.LogoutPiProvider(ctx, id); err != nil {
										app.Notify(err.Error(), true)
										return
									}
									if list, err := app.Client.ListProviders(ctx); err == nil {
										app.PostUI(func() { app.Providers.Set(list) })
									}
									app.Notify("已断开 "+id, false)
								}(p.ID)
							})
						} else {
							ui.Button("登录连接").OnClick(func() {
								if app.Client == nil {
									return
								}
								go func(id string) {
									ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
									defer cancel()
									if _, err := app.Client.LoginPiProvider(ctx, id); err != nil {
										app.Notify(err.Error(), true)
										return
									}
									if list, err := app.Client.ListProviders(ctx); err == nil {
										app.PostUI(func() { app.Providers.Set(list) })
									}
									app.Notify("已发起登录："+id, false)
								}(p.ID)
							})
						}
					}
				})
			})
		})

		ui.Column().Style(styleCard).Children(func() {
			ui.Text("自定义 API 连接").Style(styleSubtitle)
			settingsRow("默认主通道", "用于文档翻译、概览与分类的模型提供方", func() {
				ui.SelectNamed(primarySig, []string{"api", "codex", "claude", "kimi"}, func(v string) string {
					switch v {
					case "codex":
						return "OpenAI Codex (Pi)"
					case "claude":
						return "Claude (Pi)"
					case "kimi":
						return "Kimi (Pi)"
					default:
						return "自定义 API (api)"
					}
				}).Label("主模型通道")
			})
			settingsRow("接口协议", "兼容 OpenAI Chat / OpenAI Responses / Anthropic / Gemini 协议", func() {
				ui.SelectNamed(apiProtoSig, []string{"openai", "responses", "anthropic", "gemini"}, func(v string) string {
					switch v {
					case "responses":
						return "OpenAI Responses"
					case "anthropic":
						return "Anthropic Messages"
					case "gemini":
						return "Google Gemini"
					default:
						return "OpenAI Chat"
					}
				}).Label("API 协议")
			})
			labeledField("API Base URL", apiURLSig, "https://api.openai.com/v1")
			labeledField("API Key（留空保持已保存密钥）", apiKeySig, "sk-...")
			labeledField("默认模型 ID", apiModelSig, "例如 gpt-4.1-mini / claude-sonnet-4-5")

			ui.Show(func() bool { return testResult.Get() != "" }, func() {
				ui.Text(testResult).Style(styleSmall)
			})

			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("测试连接").OnClick(func() {
					if app.Client == nil {
						testResult.Set("离线测试模式")
						return
					}
					model := strings.TrimSpace(apiModelSig.Peek())
					if model == "" {
						testResult.Set("请先填写并保存默认模型 ID 再测试连接")
						return
					}
					testResult.Set("正在检测模型连接…")
					go func(m string) {
						ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
						defer cancel()
						capRes, err := app.Client.TestConnection(ctx, "api", m, "text")
						app.PostUI(func() {
							if err != nil {
								testResult.Set("连接失败：" + err.Error())
								return
							}
							if capRes.Error != "" {
								testResult.Set("检测未通过：" + capRes.Error)
								return
							}
							if capRes.Text {
								testResult.Set("文本能力检测通过")
							} else {
								testResult.Set("连接已响应，但文本能力不可用")
							}
						})
					}(model)
				})
				ui.PrimaryButton("保存模型配置").OnClick(func() {
					next := app.AIConfig.Peek()
					next.Primary = primarySig.Peek()
					next.API.Protocol = apiProtoSig.Peek()
					next.API.URL = strings.TrimSpace(apiURLSig.Peek())
					next.API.Model = strings.TrimSpace(apiModelSig.Peek())
					if k := strings.TrimSpace(apiKeySig.Peek()); k != "" {
						next.API.Key = k
					}
					saveAIConfigAsync(app, next, "模型连接配置已保存")
				})
			})
		})
	})
}

func saveAIConfigAsync(app *AppStore, cfg neoread.AIConfig, toast string) {
	app.AIConfig.Set(cfg)
	if app.Client == nil {
		if toast != "" {
			app.Notify(toast, false)
		}
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		saved, err := app.Client.PutAIConfig(ctx, cfg)
		if err != nil {
			app.Notify(err.Error(), true)
			return
		}
		app.PostUI(func() { app.AIConfig.Set(saved) })
		if toast != "" {
			app.Notify(toast, false)
		}
	}()
}

// 8. Network Proxy
func renderSettingsNetwork(app *AppStore) {
	initial := ProxyConfig{Mode: "system"}
	if app.Host != nil {
		initial = app.Host.GetProxy()
	}
	modeSig := ui.NewSignal(initial.Mode)
	urlSig := ui.NewSignal(initial.URL)

	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Text("网络代理").Style(styleTitle)

		settingsRow("代理模式", "跟随 macOS 系统代理（支持 PAC）、手动指定或直连", func() {
			ui.SelectNamed(modeSig, []string{"system", "manual", "direct"}, func(v string) string {
				switch v {
				case "manual":
					return "手动代理"
				case "direct":
					return "直接连接"
				default:
					return "跟随系统"
				}
			}).Label("代理模式")
		})

		ui.Show(func() bool { return modeSig.Get() == "manual" }, func() {
			labeledField("HTTP 代理地址", urlSig, "http://127.0.0.1:7890")
		})

		ui.Row().Style(s.Justify(s.End)).Children(func() {
			ui.PrimaryButton("保存代理设置").OnClick(func() {
				cfg := ProxyConfig{Mode: modeSig.Peek(), URL: strings.TrimSpace(urlSig.Peek())}
				if app.Host != nil {
					if err := app.Host.SetProxy(cfg); err != nil {
						app.Notify(err.Error(), true)
						return
					}
				}
				app.Notify("代理设置已保存", false)
			})
		})
	})
}

// 9. Keyboard Shortcuts (hydrated from & persisted to app.Shortcuts / preferences:shortcuts)
func parseShortcutOrDefault(m map[string]string, name string, def ui.KeyShortcut) ui.KeyShortcut {
	if raw := strings.TrimSpace(m[name]); raw != "" {
		if ks, err := ui.ParseKeyShortcut(raw); err == nil && ks.Key != 0 {
			return ks
		}
	}
	return def
}

func renderSettingsShortcuts(app *AppStore) {
	saved := app.Shortcuts.Peek()
	quickFindKey := ui.NewSignal(parseShortcutOrDefault(saved, "quickFind", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyK}))
	settingsKey := ui.NewSignal(parseShortcutOrDefault(saved, "openSettings", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyComma}))
	sidebarKey := ui.NewSignal(parseShortcutOrDefault(saved, "toggleSidebar", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyB}))
	closeTabKey := ui.NewSignal(parseShortcutOrDefault(saved, "closeTab", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyW}))
	saveNoteKey := ui.NewSignal(parseShortcutOrDefault(saved, "saveNote", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyS}))

	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Text("快捷键").Style(styleTitle)
		ui.Text("点击输入框按下组合键录制自定义快捷键，保存后立即在主窗口生效。").Style(styleMuted)

		shortcutRow("快速查找文档", quickFindKey)
		shortcutRow("打开设置中心", settingsKey)
		shortcutRow("展开 / 收起侧边栏", sidebarKey)
		shortcutRow("关闭当前阅读标签", closeTabKey)
		shortcutRow("保存文档笔记", saveNoteKey)

		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("恢复默认").OnClick(func() {
				quickFindKey.Set(ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyK})
				settingsKey.Set(ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyComma})
				sidebarKey.Set(ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyB})
				closeTabKey.Set(ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyW})
				saveNoteKey.Set(ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyS})
			})
			ui.PrimaryButton("保存快捷键").OnClick(func() {
				payload := map[string]string{
					"quickFind":     quickFindKey.Peek().Accelerator(),
					"openSettings":  settingsKey.Peek().Accelerator(),
					"toggleSidebar": sidebarKey.Peek().Accelerator(),
					"closeTab":      closeTabKey.Peek().Accelerator(),
					"saveNote":      saveNoteKey.Peek().Accelerator(),
				}
				app.Shortcuts.Set(payload)
				if app.Client != nil {
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
						defer cancel()
						if err := app.Client.PutPreferences(ctx, "shortcuts", payload); err != nil {
							app.Notify(err.Error(), true)
							return
						}
						app.LogDiagnostic("info", "native.shortcuts.saved", "", nil)
						app.Notify("快捷键已保存并生效", false)
					}()
				} else {
					app.Notify("快捷键已保存并生效", false)
				}
			})
		})
	})
}

func shortcutRow(label string, sig *ui.Signal[ui.KeyShortcut]) {
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Padding(6, 0, 6, 0)).Children(func() {
		ui.Text(label).Style(styleBody)
		ui.ShortcutRecorder(sig).Label(label).Style(s.Width(180))
	})
}

// 10. CLI, Diagnostics, Usage Summary & App Updates
func renderSettingsSystem(app *AppStore) {
	initialCLI := CLIStatus{}
	if app.Host != nil {
		initialCLI = app.Host.GetCLIStatus()
	}
	cliSig := ui.NewSignal(initialCLI)
	updateSig := ui.NewSignal(UpdateStatus{Message: "点击检查新版本"})

	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Text("命令行、诊断与更新").Style(styleTitle)

		ui.Column().Style(styleCard).Children(func() {
			ui.Text("neoread 命令行工具").Style(styleSubtitle)
			ui.Text(func() string {
				st := cliSig.Get()
				if st.Installed {
					return "已安装：" + st.Path
				}
				if st.Detail != "" {
					return st.Detail
				}
				return "未安装"
			}).Style(styleMuted)
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button("安装命令行工具").OnClick(func() {
					if app.Host == nil {
						return
					}
					go func() {
						st, err := app.Host.InstallCLI()
						app.PostUI(func() {
							cliSig.Set(st)
							if err != nil {
								app.Notify(err.Error(), true)
							} else {
								app.Notify("命令行工具已安装", false)
							}
						})
					}()
				})
				ui.Button("卸载命令行工具").OnClick(func() {
					if app.Host == nil {
						return
					}
					go func() {
						st, err := app.Host.UninstallCLI()
						app.PostUI(func() {
							cliSig.Set(st)
							if err != nil {
								app.Notify(err.Error(), true)
							} else {
								app.Notify("命令行工具已卸载", false)
							}
						})
					}()
				})
			})
		})

		ui.Column().Style(styleCard).Children(func() {
			ui.Text("书库统计").Style(styleSubtitle)
			ui.Text(func() string {
				docs := app.Docs.Get()
				papers, books, notes, highlights := 0, 0, 0, 0
				for _, d := range docs {
					if docLibrary(d) == ModePapers {
						papers++
					} else {
						books++
					}
					notes += d.NoteCount
					highlights += d.HighlightCount
				}
				return fmt.Sprintf("论文 %d 篇 · 书籍 %d 本 · 笔记 %d 条 · 高亮 %d 处 · 回收站 %d 项", papers, books, notes, highlights, len(app.Trash.Get()))
			}).Style(styleBody)
		})

		ui.Column().Style(styleCard).Children(func() {
			ui.Text("诊断日志导出").Style(styleSubtitle)
			ui.Text("导出应用与本地服务的脱敏诊断压缩包，便于排查问题。").Style(styleMuted)
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button("导出诊断包…").OnClick(func() {
					if app.Host == nil {
						return
					}
					go func() {
						p, err := app.Host.ExportDiagnosticsBundle()
						if err != nil {
							app.Notify(err.Error(), true)
							return
						}
						if p != "" {
							app.Notify("诊断包已导出："+p, false)
						}
					}()
				})
			})
		})

		ui.Column().Style(styleCard).Children(func() {
			ui.Text("软件更新").Style(styleSubtitle)
			ui.Text(func() string {
				u := updateSig.Get()
				if u.Error != "" {
					return u.Error
				}
				return u.Message
			}).Style(styleMuted)
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button("检查更新").OnClick(func() {
					if app.Host == nil {
						return
					}
					updateSig.Set(UpdateStatus{Checking: true, Message: "正在检查更新…"})
					go func() {
						st := app.Host.CheckForUpdates()
						app.PostUI(func() { updateSig.Set(st) })
					}()
				})
				ui.Show(func() bool { return updateSig.Get().Available }, func() {
					ui.PrimaryButton("下载并安装更新").OnClick(func() {
						if app.Host == nil {
							return
						}
						go func() {
							if err := app.Host.InstallUpdate(); err != nil {
								app.Notify(err.Error(), true)
							}
						}()
					})
				})
			})
		})
	})
}

func settingsRow(title, desc string, control func()) {
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(16), s.Padding(4, 0, 4, 0)).Children(func() {
		ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
			ui.Text(title).Style(styleBody)
			if desc != "" {
				ui.Text(desc).Style(styleMuted)
			}
		})
		control()
	})
}
