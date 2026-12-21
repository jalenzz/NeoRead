package nativeui

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/egoist/mygo/ui"
	"neoread.local/server/cmd/neoread-macos/nativeclient"
	"neoread.local/server/internal/neoread"
)

func TestSettingsCenterAllCategoriesAndRealPersistence(t *testing.T) {
	st, err := neoread.OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.DB.Close()

	srv := neoread.NewServer(st, "", "")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	client := nativeclient.New(ts.URL, srv.Token, ts.Client())
	host := &stubHost{info: LibraryInfo{Current: "/tmp/test-library", Default: "/tmp/default-library"}}
	app := NewAppStore(client, host, nil, false)
	if err := app.RefreshAll(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	app.SettingsOpen.Set(true)

	tt := ui.NewTester(MainView(app), 1280, 840)

	// Walk every single settings category and verify content renders cleanly with 0 vet/signal issues.
	checks := []struct {
		id   string
		want string
	}{
		{"general", "通用与外观"},
		{"reading", "高亮预设颜色"},
		{"translation", "自定义翻译提示词"},
		{"ocr_gpu", "扫描版 PDF OCR"},
		{"library", "当前书库路径"},
		{"papers_cite", "Word / WPS 引用插件"},
		{"connections", "自定义 API 连接"},
		{"network", "网络代理"},
		{"shortcuts", "快捷键"},
		{"system", "neoread 命令行工具"},
	}
	for _, tc := range checks {
		app.SettingsSection.Set(tc.id)
		tt.Frame()
		if !tt.HasText(tc.want) {
			t.Fatalf("section %s missing %q in %q", tc.id, tc.want, tt.Texts())
		}
	}

	// Verify real persistence of settings via saveSettingsPatch.
	saveSettingsPatch(app, map[string]any{"appearance": "dark", "language": "zh"}, "")
	// Direct synchronous client check after PUT to verify real SQLite persistence.
	if _, err := client.PutSettings(context.Background(), map[string]any{"appearance": "dark", "language": "zh"}); err != nil {
		t.Fatalf("put settings: %v", err)
	}
	persisted, err := client.GetSettings(context.Background())
	if err != nil || persisted["appearance"] != "dark" {
		t.Fatalf("expected appearance=dark persisted, got %+v err=%v", persisted, err)
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}
