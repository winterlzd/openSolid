package main

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeWorkspaceVisibility(t *testing.T) {
	s := newWorkspace()
	s.catalog.Set(&commandCatalog{Labels: map[string]string{"features": "特征", "view": "视图"}})
	st := workspaceState{DocID: "one", DocType: "part", Manager: "tree", Tab: "features", Tree: []treeItem{
		{ID: "front", Kind: "plane", Label: "前视基准面"},
	}}
	s.publish(st)
	s.emit = func(string) {}
	tt := ui.NewTester(s.view, 1280, 880)
	defer checkBindings(t, tt)
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err, tt.Texts())
		}
	}
	want := func(name string, present bool) {
		t.Helper()
		if _, ok := tt.Find(name); ok != present {
			t.Fatalf("%s visibility want %v, got %v", name, present, tt.Texts())
		}
	}
	orig := s.canvasBox.Bounds()
	tt.Key(0, ui.KeyF9)
	if s.canvasBox.Bounds().W <= orig.W || !s.managerHidden.Peek() {
		t.Fatal("F9 did not free the manager width")
	}
	click("显示设计树区域 (F9)")
	want("前视基准面", true)
	if s.canvasBox.Bounds() != orig {
		t.Fatalf("width not restored: %v, expected %v", s.canvasBox.Bounds(), orig)
	}
	click("收起命令管理器")
	want("展开命令管理器", true)
	compact := s.canvasBox.Bounds()
	if compact.H <= orig.H {
		t.Fatal("minimizing did not free the command strip height")
	}
	tt.Key(ui.Shift, ui.KeyF10)
	if s.toolsHidden.Peek() {
		t.Fatal("intercepted the keyboard context menu")
	}
	tt.Key(0, ui.KeyF10)
	if s.canvasBox.Bounds().H <= compact.H {
		t.Fatal("F10 did not free the tab strip height")
	}
	click("显示工具栏 (F10)")
	want("展开命令管理器", true)
	r, ok := tt.Find("特征")
	if !ok {
		t.Fatal("missing tab")
	}
	tt.ClickCount(r.Center(), 1)
	tt.ClickCount(r.Center(), 2)
	if s.minimized.Peek() || s.canvasBox.Bounds() != orig {
		t.Fatal("double-click failed to restore the command strip")
	}
	click("隐藏设计树区域 (F9)")
	st.Manager, st.Panel = "props", "拉伸"
	s.publish(st)
	tt.Frame()
	if s.managerHidden.Peek() {
		t.Fatal("new properties hidden")
	}
	tt.Key(0, ui.KeyF9)
	s.publish(st)
	tt.Frame()
	if !s.managerHidden.Peek() {
		t.Fatal("unrelated updates overrode F9")
	}
}

func TestNativeRollbackBar(t *testing.T) {
	s := newWorkspace()
	st := workspaceState{DocID: "one", Revision: 7, DocType: "part", Manager: "tree", Tab: "features", Tree: []treeItem{
		{ID: "Front", Kind: "plane", Label: "前视基准面"},
		{ID: "f1", Kind: "feature", Label: "拉伸1", Expandable: true},
		{ID: "s1", Parent: "f1", Kind: "sketch", Label: "草图1"},
		{ID: "f2", Kind: "feature", Label: "切除2", Expandable: true},
		{ID: "s1", Parent: "f2", Kind: "sketch", Label: "草图1"},
		{ID: "f3", Kind: "feature", Label: "圆角3"},
	}}
	s.publish(st)
	var sent []string
	s.emit = func(data string) { sent = append(sent, data) }
	tt := ui.NewTester(s.view, 1260, 880)
	defer checkBindings(t, tt)
	pos := func(name string) ui.Point {
		t.Helper()
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("missing %s: %v", name, tt.Texts())
		}
		return r.Center()
	}
	roll := func(after string) {
		t.Helper()
		if len(sent) != 1 {
			t.Fatalf("wanted one rollback request %s, got %v", after, sent)
		}
		var msg struct {
			Kind, ID string
			Value    struct {
				DocID    string
				Revision int
			}
		}
		if err := json.Unmarshal([]byte(sent[0]), &msg); err != nil || msg.Kind != "rollback" || msg.ID != after || msg.Value.DocID != st.DocID || msg.Value.Revision != st.Revision {
			t.Fatalf("rollback %s: %s", after, sent[0])
		}
		sent = nil
		st.RollbackAfter = after
		st.Revision++
		s.publish(st)
		tt.Frame()
	}
	const bar = "退回控制棒"
	if err := tt.Click("展开 拉伸1"); err != nil {
		t.Fatal(err)
	}
	tt.Drag(pos(bar), pos("草图1"))
	roll("f1")
	if pos(bar).Y <= pos("草图1").Y || pos(bar).Y >= pos("切除2").Y {
		t.Fatal("rollback splits a branch")
	}
	tt.Drag(pos(bar), pos("前视基准面"))
	roll("__start__")
	p := pos(bar)
	tt.ClickCount(p, 1)
	tt.ClickCount(p, 2)
	roll("")
	p = pos(bar)
	tt.PressButton(p, 0, 1)
	st.Revision++
	s.publish(st)
	tt.Frame()
	tt.ReleaseButton(pos("草图1"), 0)
	if len(sent) > 0 {
		t.Fatalf("accepted stale drag: %v", sent)
	}
	s.filter.Set("拉伸")
	tt.Frame()
	if _, ok := tt.Find(bar); ok {
		t.Fatal("showed rollback on filtered history")
	}
}

func TestNativeSelectionPathAndConfirmation(t *testing.T) {
	s := newWorkspace()
	st := workspaceState{DocID: "one", DocType: "part", Manager: "tree", Tab: "features"}
	s.publish(st)
	var sent struct {
		Kind, ID string
		Value    any
	}
	s.emit = func(data string) {
		if err := json.Unmarshal([]byte(data), &sent); err != nil {
			t.Fatal(err)
		}
	}
	tt := ui.NewTester(s.view, 1120, 710)
	defer checkBindings(t, tt)
	canvas := s.canvasBox.Bounds()
	verify := func(label, kind, id string) ui.Point {
		t.Helper()
		b, ok := tt.Find(label)
		if !ok || b.X < canvas.X || b.X+b.W > canvas.X+canvas.W || b.Y < canvas.Y || b.Y+b.H > canvas.Y+canvas.H {
			t.Fatalf("%s outside viewport %v in %v, found %v", label, b, canvas, ok)
		}
		sent.ID = ""
		tt.ClickCount(b.Center(), 1)
		if sent.Kind != kind || sent.ID != id {
			t.Fatalf("%s sent %+v, want %s %s", label, sent, kind, id)
		}
		return b.Center()
	}
	st.Breadcrumbs = []treeItem{
		{ID: "part", Kind: "part", Label: "支承板"},
		{ID: "boss3", Kind: "body", Label: "左侧实体"},
		{ID: "f2", Kind: "feature", Label: "沉头孔2"},
		{ID: "f2/1", Kind: "face", Label: "面"},
	}
	st.BreadcrumbAt = &canvasPoint{canvas.W - 1, canvas.H - 1}
	s.publish(st)
	tt.Frame()
	p := verify("左侧实体", "breadcrumb", "boss3")
	if sent.Value != "body" || p.X < canvas.X+canvas.W/2 || p.Y < canvas.Y+canvas.H/2 {
		t.Fatalf("selection path did not follow the cursor at bottom right: %v, %+v", p, sent)
	}
	verify("沉头孔2", "breadcrumb", "f2")
	st.BreadcrumbAt, st.Breadcrumbs = nil, nil
	st.Actions = commands("finish", "保存此草图", "diagnose", "检查", "cancel", "放弃此草图")
	st.ConfirmAt = &canvasPoint{2, 2}
	s.publish(st)
	tt.Frame()
	p = verify("放弃此草图", "action", "cancel")
	if p.X > canvas.X+130 || p.Y > canvas.Y+80 {
		t.Fatalf("did not move to top left: %v", p)
	}
	st.ConfirmAt = nil
	s.publish(st)
	tt.Frame()
	if p = verify("保存此草图", "action", "finish"); p.X < canvas.X+canvas.W-95 {
		t.Fatal("did not restore confirmation corner")
	}
	st.Actions = commands("finish", "保存此草图", "diagnose", "检查")
	s.publish(st)
	tt.Frame()
	if _, ok := tt.Find("保存此草图"); ok {
		t.Fatal("offered an unrelated secondary action as cancel")
	}
}

func TestWorkspaceFullScreen(t *testing.T) {
	s := newWorkspace()
	s.catalog.Set(&commandCatalog{Labels: map[string]string{"features": "特征"}})
	st := workspaceState{DocID: "one", Revision: 11, DocType: "part", Manager: "tree", Tab: "features"}
	s.publish(st)
	s.emit = func(message string) { t.Fatal("unexpected model command", message) }
	tt := ui.NewTester(s.view, 1280, 880)
	defer checkBindings(t, tt)
	normal := s.canvasBox.Bounds()
	tt.Key(ui.Shift, ui.KeyF11)
	if s.fullScreen.Peek() {
		t.Fatal("intercepted a modified key")
	}
	tt.Key(0, ui.KeyF11)
	full := s.canvasBox.Bounds()
	if !s.fullScreen.Peek() || full.W <= normal.W || full.H <= normal.H || !s.managerHidden.Peek() || !s.toolsHidden.Peek() {
		t.Fatal(normal, full)
	}
	if _, ok := tt.Find("主菜单"); ok {
		t.Fatal("did not hide menu")
	}
	tt.MoveTo(ui.Point{X: 80, Y: 2})
	tt.Frame()
	if !s.revealMenu.Peek() || s.canvasBox.Bounds() != full {
		t.Fatal("menu did not overlay canvas", s.revealMenu.Peek(), s.canvasBox.Bounds())
	}
	if err := tt.Hover("主菜单"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if !s.revealMenu.Peek() {
		t.Fatal("moving onto menu closed it")
	}
	tt.MoveTo(full.Center())
	tt.Frame()
	if s.revealMenu.Peek() {
		t.Fatal("menu remained visible")
	}
	tt.Key(0, ui.KeyF9)
	tt.Key(0, ui.KeyF10)
	if err := tt.Click("收起命令管理器"); err != nil {
		t.Fatal(err)
	}
	compact := s.canvasBox.Bounds()
	s.applyFullScreen(true)
	tt.Frame()
	if s.canvasBox.Bounds() != compact {
		t.Fatal("duplicate event reset layout")
	}
	tt.Key(0, ui.KeyF11)
	if s.fullScreen.Peek() || s.canvasBox.Bounds() != normal || s.minimized.Peek() {
		t.Fatal("did not restore normal layout", normal, s.canvasBox.Bounds())
	}
	tt.Key(0, ui.KeyF9)
	s.run("view:fullscreen")
	tt.Frame()
	if s.canvasBox.Bounds() != compact || !s.minimized.Peek() || s.managerHidden.Peek() {
		t.Fatal("lost full screen choices")
	}
	tt.MoveTo(ui.Point{X: 85, Y: 1})
	tt.Frame()
	if err := tt.Click("退出全屏视图 (F11)"); err != nil {
		t.Fatal(err)
	}
	if s.fullScreen.Peek() || !s.managerHidden.Peek() || s.state.Peek().Revision != 11 {
		t.Fatal("lost normal choices or mutated document")
	}
}
