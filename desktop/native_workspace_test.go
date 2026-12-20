package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeWorkspace(t *testing.T) {
	s := newWorkspace()
	s.ready.Store(true)
	s.catalog.Labels = map[string]string{"features": "特征", "view": "视图", "sketch": "草图"}
	s.state = workspaceState{Manager: "props", Panel: "旋转", Fields: map[string]any{"ccw": true, "reverse": false, "draft": 2.0}, Actions: commands("ok", "确定", "cancel", "取消")}
	var sent string
	s.emit = func(data string) { sent = data }
	tt := ui.NewTester(s.view, 1240, 850)
	s.settings = []settingsPage{{Title: "视图", Rows: []settingRow{{Key: "controls.perspective", Value: "false"}}}}
	s.showSettings = func(pages []settingsPage) map[string]string {
		if !s.settingsOpen || pages[0].Title != "视图" {
			t.Fatal("wrong preferences")
		}
		return map[string]string{"controls.perspective": "true"}
	}
	for _, label := range []string{"逆时针 (CCW)", "反向", "确定", "视图", "设置"} {
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v %v", err, tt.Texts())
		}
		if label == "视图" && (s.state.Tab != "view" || !strings.Contains(sent, "tab")) {
			t.Fatalf("tab click lost: %s", sent)
		}
		if label == "反向" && !strings.Contains(sent, "reverse") {
			t.Error(sent)
		}
		if label == "设置" && (!strings.Contains(sent, `"controls.perspective":"true"`) || !strings.Contains(sent, "settings")) {
			t.Error(sent)
		}
	}
	if s.settingsOpen {
		t.Error("settings remained open")
	}
}

func TestNativeTreeAndModal(t *testing.T) {
	s := newWorkspace()
	s.ready.Store(true)
	s.state = workspaceState{Tab: "features", DocType: "part", Manager: "tree", Tree: []treeItem{{ID: "Front", Kind: "plane", Label: "前视基准面"}, {ID: "Top", Kind: "plane", Label: "上视基准面"}}}
	s.catalog.Labels = map[string]string{"features": "特征"}
	var sent string
	s.emit = func(data string) { sent = data }
	tt := ui.NewTester(s.view, 980, 640)
	for _, width := range []int{980, 1920} {
		tt.SetSize(width, 720)
		a, ok := tt.Find("前视基准面")
		b, found := tt.Find("上视基准面")
		if !ok || !found || a.X != b.X || a.Y+a.H > b.Y {
			t.Fatalf("tree alignment %v %v", a, b)
		}
	}
	if err := tt.Click("前视基准面"); err != nil || !strings.Contains(sent, "Front") {
		t.Fatalf("tree: %v %s", err, sent)
	}
	s.settings = []settingsPage{{Title: "外观", Rows: []settingRow{{Key: "windowBlur", Value: "true"}}}}
	called := false
	s.showSettings = func([]settingsPage) map[string]string { called = true; return nil }
	sent = ""
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if !called || s.settingsOpen || sent != "" {
		t.Error("cancel changed settings")
	}
	if err := tt.Click("设计库"); err != nil || s.task != "设计库" {
		t.Fatalf("task button %v", err)
	}
}

func TestWorkspaceTitleBar(t *testing.T) {
	s := newWorkspace()
	s.ready.Store(true)
	s.state = workspaceState{Title: "测试零件", DocType: "part", Platform: "darwin", Tab: "features", Tabs: []treeItem{{ID: "doc", Label: "零件标签", Selected: true}}}
	s.catalog.Labels = map[string]string{"features": "特征"}
	var sent string
	s.emit = func(v string) { sent = v }
	tt := ui.NewTester(s.view, 1020, 640)
	tt.SetTitleBar(ui.TitleBar{Left: 80, Bottom: 30, Height: 38})
	for _, width := range []int{1020, 1920} {
		tt.SetSize(width, 740)
		brand, ok := tt.Find("openSolid")
		title, hasTitle := tt.Find("测试零件")
		doc, hasDoc := tt.Find("零件标签")
		if !ok || !hasTitle || !hasDoc || brand.X < 80 || title.Y+title.H > doc.Y || doc.Y < 38 {
			t.Fatalf("window controls overlap content at %d: %v %v %v", width, brand, title, doc)
		}
	}
	for _, label := range []string{"重建模型", "导出模型", "快捷键与帮助"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if label == "导出模型" && !strings.Contains(sent, "exportStl") {
			t.Error(sent)
		}
	}
	if s.task != "帮助" {
		t.Error("help not opened")
	}
}
