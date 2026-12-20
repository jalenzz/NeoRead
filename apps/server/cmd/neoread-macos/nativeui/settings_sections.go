package nativeui

import (
	"context"
	"encoding/json"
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
	defaultModeSig := ui.NewSignal(settingString(cfg, "libraryMode", app.LibraryMode.Peek()))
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

		settingsRow("深色对比度", "深色模式下的文字与页面对比度", func() {
			ui.SelectNamed(darkContrastSig, []string{"soft", "high"}, func(v string) string {
				if v == "high" {
					return "高对比"
				}
				return "柔和"
			}).Label("深色对比度")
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
		settingsRow("常显笔记卡片", "在阅读视图旁持续显示批注卡片", func() {
			ui.Switch(alwaysCards, "常显批注卡片")
		})
		settingsRow("公式渲染与编号", "渲染 LaTeX 公式并保留公式编号标签", func() {
			ui.Row().Style(s.Gap(12)).Children(func() {
				ui.Checkbox(formulaLatex, "渲染公式")
				ui.Checkbox(formulaNumbers, "显示编号")
			})
		})

		ui.Divider()
		ui.Text("高亮预设颜色").Style(styleSectionHeader)
		ui.Row().Style(s.Gap(14), s.Wrap(true), s.Align(s.Center)).Children(func() {
			colorSwatchField("重点黄", hlYellow)
			colorSwatchField("笔记蓝", hlBlue)
			colorSwatchField("定义绿", hlGreen)
			colorSwatchField("疑问红", hlPink)
			ui.Button("恢复默认色").OnClick(func() {
				hlYellow.Set(s.Hex("#f6d365"))
				hlBlue.Set(s.Hex("#93c5fd"))
				hlGreen.Set(s.Hex("#86efac"))
				hlPink.Set(s.Hex("#fda4af"))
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

func colorSwatchField(label string, sig *ui.Signal[s.Color]) {
	ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(styleSmall)
		ui.ColorPicker(sig).Label(label)
	})
}

func colorToHex(c s.Color) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// 3. Translation & Custom Prompt
func renderSettingsTranslation(app *AppStore) {
	cfg := app.Settings.Peek()
	aiCfg := app.AIConfig.Peek()

	primaryLang := ui.NewSignal(settingString(cfg, "primaryLanguage", "zh-CN"))
	autoTranslate := ui.NewSignal(settingBool(cfg, "autoTranslatePapers", false))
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

		settingsRow("母语 / 目标翻译语言", "文档翻译和双语标题默认使用的目标语言", func() {
			ui.SelectNamed(primaryLang, []string{"zh-CN", "zh-TW", "en", "ja", "ko"}, func(v string) string {
				switch v {
				case "zh-TW":
					return "繁體中文"
				case "en":
					return "English"
				case "ja":
					return "日本語"
				case "ko":
					return "한국어"
				default:
					return "简体中文"
				}
			}).Label("目标翻译语言")
		})

		settingsRow("导入论文自动翻译", "导入新论文并完成版面解析后自动启动翻译", func() {
			ui.Switch(autoTranslate, "自动翻译新论文")
		})

		settingsRow("论文双语标题", "自动为外文论文生成并展示中文译题", func() {
			ui.Switch(bilingualTitle, "启用双语标题")
		})

		settingsRow("联网检索提供方", "选择用于论文检索增强的搜索引擎", func() {
			ui.SelectNamed(webSearchProvider, []string{"", "keenable", "deepseek", "tavily", "brave", "exa"}, func(v string) string {
				if v == "" {
					return "关闭"
				}
				return strings.ToUpper(v[:1]) + v[1:]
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
					"autoTranslatePapers":   autoTranslate.Peek(),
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

// 4. OCR & GPU
func renderSettingsOCRGPU(app *AppStore) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Text("OCR 与 GPU 加速").Style(styleTitle)

		ui.Column().Style(styleCard).Children(func() {
			ui.Text("扫描版 PDF OCR").Style(styleSubtitle)
			ui.Text(func() string {
				raw, _ := json.Marshal(app.OCRStatus.Get())
				if len(raw) <= 2 {
					return "状态：未获取"
				}
				return "当前状态：" + string(raw)
			}).Style(styleMuted)
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button("启用 / 检查 OCR").OnClick(func() { updateOCRAsync(app, "enable") })
				ui.Button("关闭 OCR").OnClick(func() { updateOCRAsync(app, "disable") })
			})
		})

		ui.Column().Style(styleCard).Children(func() {
			ui.Text("本地版面解析 GPU 加速").Style(styleSubtitle)
			ui.Text(func() string {
				raw, _ := json.Marshal(app.GPUStatus.Get())
				if len(raw) <= 2 {
					return "状态：未获取"
				}
				return "当前状态：" + string(raw)
			}).Style(styleMuted)
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button("启用 GPU 加速").OnClick(func() { updateGPUAsync(app, "enable") })
				ui.Button("仅使用 CPU").OnClick(func() { updateGPUAsync(app, "disable") })
			})
		})
	})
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
	refreshStatus := ui.NewSignal("")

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
			ui.Show(func() bool { return refreshStatus.Get() != "" }, func() {
				ui.Text(refreshStatus).Style(styleSmall)
			})
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button("开始批量刷新").OnClick(func() {
					if app.Client == nil {
						refreshStatus.Set("已触发刷新")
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
						b, _ := json.Marshal(res)
						app.PostUI(func() { refreshStatus.Set(string(b)) })
					}()
				})
			})
		})
	})
}

// 6. Paper Services & Word / WPS Cite Plugins
func renderSettingsPapersCite(app *AppStore) {
	jcfg := app.JournalCfg.Peek()
	cfg := app.Settings.Peek()
	crossrefEmail := ui.NewSignal(settingString(cfg, "crossrefEmail", ""))
	easyScholarKey := ui.NewSignal(settingString(jcfg, "apiKey", ""))

	initialPlugins := CitePluginStatus{}
	if app.Host != nil {
		initialPlugins = app.Host.GetCitePlugins()
	}
	pluginsSig := ui.NewSignal(initialPlugins)

	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Text("论文服务与引用插件").Style(styleTitle)

		ui.Column().Style(styleCard).Children(func() {
			ui.Text("元数据与期刊分区服务").Style(styleSubtitle)
			labeledField("CrossRef 联系邮箱（礼貌池提速）", crossrefEmail, "name@example.com")
			labeledField("EasyScholar 密钥（可选）", easyScholarKey, "用于查询中科院 / CCF / JCR 分区")
			ui.Row().Style(s.Justify(s.End)).Children(func() {
				ui.PrimaryButton("保存论文服务配置").OnClick(func() {
					saveSettingsPatch(app, map[string]any{"crossrefEmail": strings.TrimSpace(crossrefEmail.Peek())}, "")
					if app.Client != nil {
						key := strings.TrimSpace(easyScholarKey.Peek())
						go func() {
							ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
							defer cancel()
							if res, err := app.Client.PutJournalRankConfig(ctx, map[string]any{"apiKey": key}); err != nil {
								app.Notify(err.Error(), true)
							} else {
								app.PostUI(func() { app.JournalCfg.Set(res) })
								app.Notify("论文服务配置已保存", false)
							}
						}()
					} else {
						app.Notify("论文服务配置已保存", false)
					}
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
				ui.Select(primarySig, []string{"api", "anthropic", "openai-codex", "google-gemini-cli"}).Label("主模型通道")
			})
			settingsRow("接口协议", "兼容 OpenAI / Anthropic / Gemini 协议", func() {
				ui.Select(apiProtoSig, []string{"openai", "anthropic", "gemini"}).Label("API 协议")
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
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
						defer cancel()
						res, err := app.Client.TestConnection(ctx, "api", map[string]any{
							"protocol": apiProtoSig.Peek(),
							"url":      strings.TrimSpace(apiURLSig.Peek()),
							"key":      strings.TrimSpace(apiKeySig.Peek()),
							"model":    strings.TrimSpace(apiModelSig.Peek()),
						})
						app.PostUI(func() {
							if err != nil {
								testResult.Set("连接失败：" + err.Error())
								return
							}
							b, _ := json.Marshal(res)
							testResult.Set("连接成功：" + string(b))
						})
					}()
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

// 9. Keyboard Shortcuts (using native ui.ShortcutRecorder)
func renderSettingsShortcuts(app *AppStore) {
	quickFindKey := ui.NewSignal(ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyK})
	settingsKey := ui.NewSignal(ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyComma})
	sidebarKey := ui.NewSignal(ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyBackslash})
	closeTabKey := ui.NewSignal(ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyW})
	saveNoteKey := ui.NewSignal(ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyS})

	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Text("快捷键").Style(styleTitle)
		ui.Text("点击输入框按下组合键录制自定义快捷键，按 Backspace 清除。").Style(styleMuted)

		shortcutRow("快速查找文档", quickFindKey)
		shortcutRow("打开设置中心", settingsKey)
		shortcutRow("展开 / 收起侧边栏", sidebarKey)
		shortcutRow("关闭当前阅读标签", closeTabKey)
		shortcutRow("保存文档笔记", saveNoteKey)

		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("恢复默认").OnClick(func() {
				quickFindKey.Set(ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyK})
				settingsKey.Set(ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyComma})
				sidebarKey.Set(ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyBackslash})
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
				if app.Client != nil {
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
						defer cancel()
						if err := app.Client.PutPreferences(ctx, "shortcuts", payload); err != nil {
							app.Notify(err.Error(), true)
							return
						}
						app.Notify("快捷键已保存", false)
					}()
				} else {
					app.Notify("快捷键已保存", false)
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

		// CLI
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

		// Usage Summary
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

		// Diagnostics Export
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

		// Updates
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
