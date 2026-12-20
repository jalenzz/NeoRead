package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestStartupScreenShowsItsCaption(t *testing.T) {
	screen := &startupScreen{}
	tester := ui.NewTester(screen.view, 1440, 940)
	for _, text := range []string{"NeoRead", "正在启动…"} {
		if _, ok := tester.Find(text); !ok {
			t.Fatalf("startup screen does not show %q", text)
		}
	}
	screen.caption.Set("正在打开书库…")
	tester.Frame()
	if _, ok := tester.Find("正在打开书库…"); !ok {
		t.Fatal("caption did not follow its signal")
	}
	if _, ok := tester.Find("正在启动…"); ok {
		t.Fatal("the old caption is still shown")
	}
	if reads := tester.Untracked(); len(reads) > 0 {
		t.Fatalf("view reads signals outside bindings: %v", reads)
	}
}

func TestStartupCaptionWithoutAWindowIsIgnored(t *testing.T) {
	var w *startupWindow
	w.setCaption("正在打开书库…")
	(&startupWindow{}).setCaption("正在打开书库…")
}
