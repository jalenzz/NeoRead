package nativeui

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type settingsCategory struct {
	ID       string
	Label    string
	Keywords string
}

var allSettingsCategories = []settingsCategory{
	{ID: "general", Label: "通用与外观", Keywords: "general appearance theme language light dark sepia display font"},
	{ID: "reading", Label: "阅读与标注", Keywords: "reading selection highlight color formula card annotation"},
	{ID: "translation", Label: "翻译与提示词", Keywords: "translation language prompt auto translate title web search"},
	{ID: "ocr_gpu", Label: "OCR 与 GPU", Keywords: "ocr scan gpu acceleration hardware"},
	{ID: "library", Label: "书库与迁移", Keywords: "library path folder move migrate recovery refresh"},
	{ID: "papers_cite", Label: "论文与引用插件", Keywords: "paper journal rank crossref word wps cite plugin connector"},
	{ID: "connections", Label: "模型与连接", Keywords: "ai api pi provider key model test connection"},
	{ID: "network", Label: "网络代理", Keywords: "proxy network system manual direct"},
	{ID: "shortcuts", Label: "快捷键", Keywords: "shortcut keybinding keyboard hotkey"},
	{ID: "system", Label: "CLI、诊断与更新", Keywords: "cli command line diagnostics export usage update version"},
}

func renderSettingsDialog(app *AppStore) {
	ui.Dialog(app.SettingsOpen, func(panel ui.Element) {
		panel.Label("设置中心").Style(s.Width(860), s.Height(620), s.Padding(0))

		searchSig := ui.NewSignal("")
		visibleCats := ui.NewMemoFunc(func() []settingsCategory {
			q := strings.ToLower(strings.TrimSpace(searchSig.Get()))
			if q == "" {
				return allSettingsCategories
			}
			var out []settingsCategory
			for _, cat := range allSettingsCategories {
				if strings.Contains(strings.ToLower(cat.Label+" "+cat.Keywords), q) {
					out = append(out, cat)
				}
			}
			return out
		}, nil)

		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			// Header bar.
			ui.Row().Style(s.Width(s.Fill), s.Height(46), s.Padding(0, 14, 0, 14), s.Align(s.Center), s.Justify(s.SpaceBetween), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorBorderSubtle)).Children(func() {
				ui.Text(func() string { return tr(app.Lang.Get(), "设置", "Settings") }).Style(styleTitle)
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.SearchField(searchSig).Placeholder("搜索设置项…").Label("搜索设置项").Style(s.Width(220))
					ui.Button("关闭").OnClick(func() { app.SettingsOpen.Set(false) })
				})
			})

			// Body: Left category sidebar + right detail scroll view.
			ui.Row().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
				ui.Column().Style(s.Of(styleSidebarSurface, s.Width(200), s.Padding(10), s.Gap(2))).Children(func() {
					ui.For(visibleCats, func(c settingsCategory) string { return c.ID }, func(cat settingsCategory) {
						ui.Button(cat.Label).Style(s.Dynamic(func() s.Attr {
							base := s.Of(
								s.Width(s.Fill),
								s.Justify(s.Start),
								s.Padding(7, 10, 7, 10),
								s.Radius(7),
								s.FontSize(12),
								s.BorderWidth(0),
								s.Background(s.Transparent),
							)
							if app.SettingsSection.Get() == cat.ID {
								return s.Of(base, s.Background(colorBrandSoft), s.TextColor(colorBrand), s.FontWeight(s.Medium))
							}
							return base
						})).OnClick(func() {
							app.SettingsSection.Set(cat.ID)
						})
					})
				})

				ui.ScrollView().Style(s.Grow(1), s.Height(s.Fill), s.Background(colorBg)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Padding(20), s.Gap(16)).Children(func() {
						ui.DynamicOn(app.SettingsSection.Get, func(section string) {
							switch section {
							case "reading":
								renderSettingsReading(app)
							case "translation":
								renderSettingsTranslation(app)
							case "ocr_gpu":
								renderSettingsOCRGPU(app)
							case "library":
								renderSettingsLibrary(app)
							case "papers_cite":
								renderSettingsPapersCite(app)
							case "connections":
								renderSettingsConnections(app)
							case "network":
								renderSettingsNetwork(app)
							case "shortcuts":
								renderSettingsShortcuts(app)
							case "system":
								renderSettingsSystem(app)
							default:
								renderSettingsGeneral(app)
							}
						})
					})
				})
			})
		})
	})
}

func saveSettingsPatch(app *AppStore, patch map[string]any, toast string) {
	// Update in-memory map immediately so UI stays responsive.
	cur := map[string]any{}
	for k, v := range app.Settings.Peek() {
		cur[k] = v
	}
	for k, v := range patch {
		cur[k] = v
	}
	app.Settings.Set(cur)

	if app.Client == nil {
		if toast != "" {
			app.Notify(toast, false)
		}
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		updated, err := app.Client.PatchSettings(ctx, patch)
		if err != nil {
			app.LogDiagnostic("error", "native.settings.save_failed", "", nil)
			app.Notify(err.Error(), true)
			return
		}
		if updated != nil {
			app.PostUI(func() { app.Settings.Set(updated) })
		}
		app.LogDiagnostic("info", "native.settings.saved", "", map[string]any{"keys": len(patch)})
		if toast != "" {
			app.Notify(toast, false)
		}
	}()
}

func settingString(m map[string]any, key, def string) string {
	if v, ok := m[key].(string); ok && v != "" {
		return v
	}
	return def
}

func settingBool(m map[string]any, key string, def bool) bool {
	if v, ok := m[key].(bool); ok {
		return v
	}
	return def
}
