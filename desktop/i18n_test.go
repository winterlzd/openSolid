package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestWorkspaceLanguage(t *testing.T) {
	s := newWorkspace()
	defer s.setLanguage("zh-CN")
	cat := &commandCatalog{Labels: map[string]string{"features": "特征", "sketch": "草图", "sheetMetal": "钣金", "weldments": "焊件", "plastics": "塑料件", "evaluate": "评估", "dimxpert": "MBD 尺寸", "surfaces": "曲面", "view": "视图", "render": "渲染"},
		Groups: map[string][]commandGroup{"features": {{Label: "基体特征", Items: commands("feature:extrude", "拉伸凸台/基体", "feature:revolve", "旋转凸台/基体")}}}}
	s.catalog.Set(cat)
	s.publish(workspaceState{DocType: "part", Tab: "features", Manager: "props", Panel: "旋转", Fields: map[string]any{"reverse": false, "depth": 10.0}, Actions: commands("ok", "确定", "cancel", "取消", "repair", "修复草图轮廓…", "move", "直线行程检查…")})
	var sent string
	s.emit = func(data string) { sent = data }
	tt := ui.NewTester(s.view, 1020, 640)
	defer checkBindings(t, tt)
	for _, tc := range []struct{ code, settings, label, reverse string }{
		{"en", "Settings", "Extruded Boss/Base", "Reverse"},
		{"ja", "設定", "押し出しボス/ベース", "反転"},
		{"zh-CN", "设置", "拉伸凸台/基体", "反向"},
	} {
		s.setLanguage(tc.code)
		tt.Frame()
		if _, ok := tt.Find(tc.settings); !ok {
			t.Fatal(tt.Texts())
		}
		if err := tt.Click(tc.reverse); err != nil || !strings.Contains(sent, "reverse") {
			t.Fatalf("%v: %s", err, sent)
		}
		if err := tt.Click(tc.label); err != nil || !strings.Contains(sent, "feature:extrude") {
			t.Fatalf("%v: %s", err, sent)
		}
		results := nativeSearch(cat, "part", tc.label)
		if len(results) != 1 || results[0].id != "feature:extrude" {
			t.Fatal(results)
		}
		for _, width := range []float32{1020, 1920} {
			tt.Resize(width, 720)
			a, ok := tt.Find(tr("修复草图轮廓…"))
			b, found := tt.Find(tr("直线行程检查…"))
			if !ok || !found || a.X+a.W > s.width.Peek() || b.X+b.W > s.width.Peek() || a.X+a.W > b.X && a.Y+a.H > b.Y {
				t.Fatalf("%s actions overlap or overflow: %v %v", tc.code, a, b)
			}
		}
	}
	if tr("untitled.osd") != "untitled.osd" || languageIndex("unknown") != 0 {
		t.Fatal("invalid fallback")
	}
}

func TestNativeTranslationCoverage(t *testing.T) {
	check := func(source string) {
		t.Helper()
		if pair := messages[source]; pair[0] == "" || pair[1] == "" {
			t.Errorf("missing menu or field translation for %q", source)
		}
	}
	for _, source := range fieldLabels {
		check(source)
	}
	for _, label := range menuSources(buildAppMenu(newSolid()).Items()) {
		check(label.source)
	}
}

func TestHomeLanguage(t *testing.T) {
	s := newWorkspace()
	defer s.setLanguage("zh-CN")
	s.publish(workspaceState{DocType: "home"})
	tt := ui.NewTester(s.view, 1020, 640)
	defer checkBindings(t, tt)
	for _, language := range []string{"en", "ja", "zh-CN"} {
		s.setLanguage(language)
		tt.Frame()
		for _, label := range []string{"零件", "装配体", "工程图", "打开…", "最近文档", "最近文件夹", "资源"} {
			rect, found := tt.Find(tr(label))
			if !found || rect.X < 0 || rect.Y < 0 || rect.X+rect.W > 1020 || rect.Y+rect.H > 640 {
				t.Fatalf("%s misplaced on Home: %v", tr(label), rect)
			}
		}
	}
}
