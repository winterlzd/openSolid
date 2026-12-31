package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestNativeDrawingProperties(t *testing.T) {
	for _, tc := range []struct {
		panel  string
		fields map[string]any
		rows   string
	}{
		{"图纸属性", map[string]any{
			"titleBlock":       map[string]any{"drawnBy": "A", "title": "Part", "drawingNo": "001"},
			"projectionMethod": "firstAngle", "scale": 0.5, "name": "A3", "orientation": "portrait", "paperSize": "A3",
		}, "name paperSize orientation scale projectionMethod titleBlock titleBlock.title titleBlock.drawingNo titleBlock.drawnBy"},
		{"工程视图属性", map[string]any{
			"showLabel": false, "posY": 22., "displayStyle": "hlr", "orientation": "iso", "scale": 0., "posX": 18.,
		}, "orientation displayStyle showLabel scale posX posY"},
	} {
		st := &workspaceState{DocType: "drawing", Panel: tc.panel, Fields: tc.fields}
		var names []string
		for _, r := range propertyRows(st) {
			if fieldLabels[r.key] == "" || fieldValue(st, r.path) == nil {
				t.Errorf("missing label or value for %s in %s", r.path, tc.panel)
			}
			names = append(names, r.path)
		}
		if got := strings.Join(names, " "); got != tc.rows {
			t.Errorf("%s: got %q, want %q", tc.panel, got, tc.rows)
		}
	}
}

func TestCanvasContextMenu(t *testing.T) {
	for _, editable := range []bool{false, true} {
		e := &mygo.ContextMenuEvent{Editable: editable}
		canvasContextMenu(e)
		if e.DefaultPrevented() == editable {
			t.Errorf("editable=%t, prevented=%t", editable, e.DefaultPrevented())
		}
	}
}

func TestNativeViewOrientationButton(t *testing.T) {
	s := newWorkspace()
	s.publish(workspaceState{DocType: "part"})
	var sent string
	s.emit = func(data string) { sent = data }
	const width = 860
	tt := ui.NewTester(s.canvas, width, 540)
	defer checkBindings(t, tt)
	button, ok := tt.Find("视图定向")
	if !ok {
		t.Fatal("missing view orientation button")
	}
	if err := tt.Click("视图定向"); err != nil {
		t.Fatal(err)
	}
	var action struct {
		Kind, ID string
		Value    struct{ FromRight, Top float32 }
	}
	if err := json.Unmarshal([]byte(sent), &action); err != nil {
		t.Fatal(err)
	}
	if action.Kind != "command" || action.ID != "view:orient" ||
		action.Value.FromRight != width-button.X || action.Value.Top != button.Y+button.H+6 {
		t.Fatalf("wrong view orientation anchor: %s, button %+v", sent, button)
	}
}

func TestNativeDocumentOpening(t *testing.T) {
	s := newWorkspace()
	tt := ui.NewTester(s.canvas, 860, 540)
	defer checkBindings(t, tt)
	s.progress.fallback.Set(&progressInfo{Operation: "打开文档", Stage: "正在读取文件…"})
	tt.Frame()
	label, ok := tt.Find("正在读取文件…")
	if !ok || label.Y < 220 || label.Y > 330 || label.X < 260 || label.X > 440 {
		t.Fatalf("missing or misplaced loading indicator: %+v", label)
	}
	before := tt.Image()
	tt.Advance(180 * time.Millisecond)
	if bytes.Equal(before.Pix, tt.Image().Pix) {
		t.Fatal("loading indicator did not animate")
	}
	s.progress.fallback.Set(&progressInfo{Operation: "打开文档", Stage: "正在显示文档…"})
	tt.Frame()
	if _, ok := tt.Find("正在显示文档…"); !ok {
		t.Fatal("indicator disappeared before viewport preparation finished")
	}
	s.notice.Set("读取失败")
	s.progress.fallback.Set(nil)
	tt.Frame()
	if _, ok := tt.Find("正在显示文档…"); ok {
		t.Fatal("loading indicator remained visible")
	}
	if _, ok := tt.Find("读取失败"); !ok {
		t.Fatal("loading indicator hid the error")
	}
}

func TestNativeWorkspace(t *testing.T) {
	s := newWorkspace()
	s.catalog.Set(&commandCatalog{Labels: map[string]string{"features": "特征", "view": "视图", "sketch": "草图"}})
	s.publish(workspaceState{Manager: "props", Panel: "旋转", Fields: map[string]any{"ccw": true, "reverse": false, "draft": 2.0}, Actions: commands("ok", "确定", "cancel", "取消")})
	var sent string
	s.emit = func(data string) { sent = data }
	tt := ui.NewTester(s.view, 1240, 850)
	defer checkBindings(t, tt)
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
		if label == "视图" && (!strings.Contains(sent, `"id":"view"`) || !strings.Contains(sent, "tab")) {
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

func TestNativeSketchFlyoutIcon(t *testing.T) {
	s := newWorkspace()
	s.catalog.Set(&commandCatalog{Icons: map[string]string{
		"rectCenter": `<rect x="4" y="6" width="16" height="12" fill="#5cb2f7"/>`,
	}})
	s.publish(workspaceState{DocType: "part", Tab: "sketch"})
	var sent string
	s.emit = func(data string) { sent = data }
	tt := ui.NewTester(func() {
		s.tool(commandSpec{ID: "sketch:rect", Label: "矩形", Flyout: []commandSpec{
			{ID: "sketch:rectCenter", Label: "中心矩形", Icon: "rectCenter"},
		}}, "large")
	}, 480, 360)
	defer checkBindings(t, tt)
	label := tr("矩形") + tr("选项")
	button, ok := tt.Find(label)
	if !ok {
		t.Fatal("missing rectangle flyout button")
	}
	if err := tt.Hover(label); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tip, ok := tt.AccessByRole(ui.RoleTooltip, label)
	if !ok || tip.Bounds.Y < button.Y+button.H {
		t.Fatalf("flyout tooltip should open below the button: button=%v tooltip=%v", button, tip.Bounds)
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	item, ok := tt.Find(tr("中心矩形"))
	if !ok {
		t.Fatal("missing center rectangle menu item")
	}
	pixels := tt.Image()
	blue := false
	for x := int(item.X); x < int(item.X)+25; x++ {
		for y := int(item.Y); y < int(item.Y+item.H); y++ {
			c := pixels.RGBAAt(x, y)
			blue = blue || (c.R == 0x5c && c.G == 0xb2 && c.B == 0xf7)
		}
	}
	if !blue {
		t.Fatal("center rectangle menu item did not draw its colored icon")
	}
	if err := tt.Click(tr("中心矩形")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sent, `"id":"sketch:rectCenter"`) {
		t.Fatalf("wrong sketch command: %s", sent)
	}
}

func TestNativeTreeAndModal(t *testing.T) {
	s := newWorkspace()
	s.publish(workspaceState{Tab: "features", DocType: "part", Manager: "tree", Tree: []treeItem{{ID: "Front", Kind: "plane", Label: "前视基准面"}, {ID: "Top", Kind: "plane", Label: "上视基准面"}}})
	s.catalog.Set(&commandCatalog{Labels: map[string]string{"features": "特征"}})
	var sent string
	s.emit = func(data string) { sent = data }
	tt := ui.NewTester(s.view, 980, 640)
	defer checkBindings(t, tt)
	for _, width := range []int{980, 1920} {
		tt.Resize(float32(width), 720)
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
	if err := tt.Click("设计库"); err != nil || s.task.Peek() != "设计库" {
		t.Fatalf("task button %v", err)
	}
}

func TestNativeTreeGroupsAndContext(t *testing.T) {
	s := newWorkspace()
	st := workspaceState{Title: "底板", DocID: "doc", DocType: "part", Manager: "tree", Tab: "features",
		Tabs: []treeItem{{ID: "doc", Label: "底板标签", Selected: true}},
		Tree: []treeItem{{ID: "b1", Kind: "body", Label: "轴承"}, {ID: "b2", Kind: "body", Label: "支架"}, {ID: "Front", Kind: "plane", Label: "前视基准面"}}}
	s.publish(st)
	var sent string
	s.emit = func(raw string) { sent = raw }
	tt := ui.NewTester(s.view, 1020, 640)
	defer checkBindings(t, tt)
	visible := func(name string, want bool) {
		t.Helper()
		if _, ok := tt.Find(name); ok != want {
			t.Fatalf("visibility of %s should be %v: %v", name, want, tt.Texts())
		}
	}
	visible("底板标签", false)
	if err := tt.Click("关闭文档"); err != nil || !strings.Contains(sent, `"kind":"close"`) || !strings.Contains(sent, `"id":"doc"`) {
		t.Fatalf("single document close: %v %s", err, sent)
	}
	visible("实体(2)", true)
	visible("轴承", false)
	s.filter.Set("轴")
	tt.Frame()
	visible("轴承", true)
	visible("支架", false)
	if err := tt.Click("清除"); err != nil {
		t.Fatal(err)
	}
	visible("轴承", false)
	if err := tt.Click("实体(2)"); err != nil {
		t.Fatal(err)
	}
	visible("支架", true)
	if err := tt.Click("轴承"); err != nil || !strings.Contains(sent, `"id":"b1"`) {
		t.Fatalf("lost body selection: %v %s", err, sent)
	}
	for n := 1; n <= 2; n++ {
		if n == 2 {
			st.Tabs = append(st.Tabs, treeItem{ID: "other", Label: "图纸标签"})
			s.publish(st)
			tt.Frame()
		}
		visible("底板标签", n == 2)
		r, _ := tt.Find("前视基准面")
		tt.RightClickAt(r.Center())
		var action struct {
			Kind, ID string
			Value    struct{ Y float32 }
		}
		if err := json.Unmarshal([]byte(sent), &action); err != nil || action.Kind != "context" || action.ID != "Front" || action.Value.Y != r.Center().Y-s.canvasBox.Bounds().Y {
			t.Fatalf("%d tabs, bad menu anchor: %v %s", n, err, sent)
		}
	}
}

func TestWorkspaceTitleBar(t *testing.T) {
	s := newWorkspace()
	s.publish(workspaceState{Title: "测试零件", DocType: "part", Platform: "darwin", Tab: "features", Tabs: []treeItem{{ID: "doc", Label: "零件标签", Selected: true}, {ID: "doc2", Label: "图纸标签"}}})
	s.catalog.Set(&commandCatalog{Labels: map[string]string{"features": "特征"}})
	var sent string
	s.emit = func(v string) { sent = v }
	tt := ui.NewTester(s.view, 1020, 640)
	defer checkBindings(t, tt)
	tt.SetTitleBar(ui.TitleBar{Left: 80, Bottom: 30, Height: 38})
	for _, width := range []int{1020, 1920} {
		tt.Resize(float32(width), 740)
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
	if s.task.Peek() != "帮助" {
		t.Error("help not opened")
	}
}

func TestWindowsTitleBarBeforeCatalog(t *testing.T) {
	s := newWorkspace()
	s.publish(workspaceState{Title: strings.Repeat("很长的零件名称", 15), DocType: "part", Platform: "windows"})
	tt := ui.NewTester(s.view, 1020, 640)
	defer checkBindings(t, tt)
	tt.SetTitleBar(ui.TitleBar{Right: 138, Height: 38})
	for _, width := range []float32{800, 1020, 1440} {
		tt.Resize(width, 640)
		title, ok := tt.Find(s.state.Peek().Title)
		left, hasLeft := tt.AccessNamed("导出模型")
		right, hasRight := tt.AccessNamed("搜索命令 (W)")
		help, hasHelp := tt.AccessNamed("快捷键与帮助")
		if !ok || !hasLeft || !hasRight || !hasHelp ||
			title.X < left.Bounds.X+left.Bounds.W || title.X+title.W > right.Bounds.X || help.Bounds.X+help.Bounds.W > width-138 {
			t.Fatalf("title or caption overlap at %.0f pt: title=%+v export=%+v search=%+v help=%+v", width, title, left.Bounds, right.Bounds, help.Bounds)
		}
	}
}

func checkBindings(t *testing.T, tt *ui.Tester) {
	t.Helper()
	defer tt.Close()
	if u, w, e := tt.Untracked(), tt.OwnedWrites(), tt.StaticEffects(); len(u)+len(w)+len(e) != 0 {
		t.Errorf("untracked=%v writes=%v static=%v", u, w, e)
	}
}

func TestNativeSnapshotUpdates(t *testing.T) {
	s := newWorkspace()
	var sent []string
	s.emit = func(raw string) { sent = append(sent, raw) }
	tt := ui.NewTester(s.view, 1440, 900)
	defer checkBindings(t, tt)
	s.catalog.Set(&commandCatalog{Labels: map[string]string{"features": "特征"}, Groups: map[string][]commandGroup{"features": {{Label: "建模", Items: commands("extrude", "拉伸测试")}}}})
	st := workspaceState{DocID: "part1", DocType: "part", Tab: "features", Manager: "tree", Tree: []treeItem{{ID: "a", Label: "旧草图"}}, Disabled: map[string]string{"extrude": "选择草图"}}
	show := func() { s.publish(st); tt.Frame() }
	visible := func(name string, want bool) {
		t.Helper()
		if _, ok := tt.Find(name); ok != want {
			t.Fatalf("%s visibility want %v, got %v", name, want, tt.Texts())
		}
	}
	disabled := func(name string, want bool) {
		t.Helper()
		if a, ok := tt.AccessNamed(name); !ok || a.Disabled != want {
			t.Fatalf("%s disabled want %v, got %+v", name, want, a)
		}
	}
	show()
	visible("旧草图", true)
	disabled("撤销", true)
	disabled("拉伸测试", true)
	st.Tree = []treeItem{{ID: "a", Label: "新草图", Selected: true}, {ID: "b", Label: "拉伸1"}}
	st.Disabled = nil
	st.Active = map[string]bool{"extrude": true}
	st.CanUndo = true
	st.Dirty = true
	st.Title = "零件1"
	show()
	visible("旧草图", false)
	visible("新草图", true)
	visible("拉伸1", true)
	visible("*零件1", true)
	disabled("撤销", false)
	disabled("拉伸测试", false)
	if !tt.Checked("拉伸测试") {
		t.Fatal("command did not become active")
	}
	s.filter.Set("草图")
	tt.Frame()
	visible("拉伸1", false)
	st.Manager = "props"
	st.Panel = "编辑拉伸"
	st.Fields = map[string]any{"depth": 10.0, "reverse": false}
	depth := func(want string) ui.Rect {
		t.Helper()
		a, ok := tt.AccessByRole(ui.RoleTextField, "深度")
		if !ok || a.Value != want {
			t.Fatalf("depth want %s, got %+v", want, a)
		}
		return a.Bounds
	}
	show()
	visible("编辑拉伸", true)
	depth("10")
	st.Fields = map[string]any{"depth": 22.0, "reverse": true}
	st.Preview = "预览完成"
	show()
	r := depth("22")
	visible("预览完成", true)
	if !tt.Checked("反向") || len(sent) != 0 {
		t.Fatalf("snapshot must refresh without echoing edits: %v", sent)
	}
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Type("3")
	st.Preview = "预览更新"
	show()
	tt.Type("4")
	if len(sent) < 2 || !strings.Contains(sent[len(sent)-1], `"id":"depth"`) {
		t.Fatalf("editor lost focus: %v", sent)
	}
	st.DocID = "part2"
	st.Active = nil
	st.Fields = map[string]any{"depth": 55.0}
	st.CanUndo = false
	st.CanRedo = true
	show()
	depth("55")
	visible("反向", false)
	disabled("重做", false)
	disabled("撤销", true)
	if tt.Checked("拉伸测试") {
		t.Fatal("command remained active in another document")
	}
}

func TestNativeFeatureSketchBranches(t *testing.T) {
	s := newWorkspace()
	st := workspaceState{DocID: "p1", DocType: "part", Manager: "tree", Tree: []treeItem{
		{Kind: "surface", ID: "surf1", Label: "放样曲面1"},
		{Kind: "feature", ID: "f1", Label: "拉伸1", Expandable: true},
		{Kind: "sketch", ID: "s1", Parent: "f1", Label: "轮廓草图"},
		{Kind: "feature", ID: "f2", Label: "扫描1", Expandable: true},
		{Kind: "sketch", ID: "s1", Parent: "f2", Label: "轮廓草图"},
		{Kind: "sketch3d", ID: "s2", Parent: "f2", Label: "引导线草图"},
	}}
	var sent []string
	s.emit = func(message string) { sent = append(sent, message) }
	s.publish(st)
	tt := ui.NewTester(s.view, 1320, 820)
	defer checkBindings(t, tt)
	find := func(label string, want bool) {
		t.Helper()
		if _, ok := tt.Find(label); ok != want {
			t.Fatalf("%s visible=%v, tree %v", label, ok, tt.Texts())
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	find("轮廓草图", false)
	find("放样曲面1", false)
	click("曲面实体(1)")
	find("放样曲面1", true)
	click("展开 拉伸1")
	find("轮廓草图", true)
	find("引导线草图", false)
	click("展开 扫描1")
	click("折叠 拉伸1")
	find("轮廓草图", true)
	find("引导线草图", true)
	if len(sent) != 0 {
		t.Fatalf("expansion changed selection %v", sent)
	}
	r, _ := tt.Find("轮廓草图")
	tt.ClickCount(r.Center(), 1)
	st.Tree[2].Selected, st.Tree[4].Selected = true, true
	s.publish(st)
	tt.Frame()
	tt.ClickCount(r.Center(), 2)
	tt.RightClickAt(r.Center())
	if len(sent) != 3 || !strings.Contains(sent[0], "\"select\"") || !strings.Contains(sent[1], "\"activate\"") || !strings.Contains(sent[2], "\"context\"") {
		t.Fatalf("lost sketch actions %v", sent)
	}
	for _, msg := range sent {
		if !strings.Contains(msg, "\"id\":\"s1\"") || !strings.Contains(msg, "\"sketch\"") {
			t.Fatal(msg)
		}
	}
	click("折叠 扫描1")
	s.filter.Set("引导线")
	tt.Frame()
	find("扫描1", true)
	find("引导线草图", true)
	find("轮廓草图", false)
	click("清除")
	find("引导线草图", false)
	click("展开 扫描1")
	st.DocID = "p2"
	s.publish(st)
	tt.Frame()
	find("引导线草图", false)
}

func TestNativeTreeSelectionBetweenClicks(t *testing.T) {
	s := newWorkspace()
	item := treeItem{Kind: "feature", ID: "f1", Label: "拉伸1"}
	var sent []string
	s.emit = func(message string) { sent = append(sent, message) }
	s.publish(workspaceState{DocType: "part", Manager: "tree", Tree: []treeItem{item}})
	tt := ui.NewTester(s.view, 1320, 820)
	defer checkBindings(t, tt)
	r, ok := tt.Find(item.Label)
	if !ok {
		t.Fatal("missing tree item")
	}
	tt.ClickCount(r.Center(), 1)
	item.Selected = true
	s.publish(workspaceState{DocType: "part", Manager: "tree", Tree: []treeItem{item}, Selection: item.Label})
	tt.Frame()
	if !tt.Checked(item.Label) {
		t.Fatal("selected row was not highlighted")
	}
	tt.ClickCount(r.Center(), 2)
	tt.RightClickAt(r.Center())
	if len(sent) != 3 || !strings.Contains(sent[0], `"select"`) || !strings.Contains(sent[1], `"activate"`) || !strings.Contains(sent[2], `"context"`) {
		t.Fatalf("tree actions: %v", sent)
	}
}

func TestNativeDialogsAndSearch(t *testing.T) {
	s := newWorkspace()
	var sent []string
	s.emit = func(message string) { sent = append(sent, message) }
	tt := ui.NewTester(s.view, 1320, 820)
	defer checkBindings(t, tt)
	s.catalog.Set(&commandCatalog{Labels: map[string]string{"features": "特征"}, Groups: map[string][]commandGroup{"features": {{Items: commands("a1", "圆角", "a2", "倒角")}}}})
	s.searchOpen.Set(true)
	tt.Frame()
	tt.Type("a2")
	if _, ok := tt.Find("特征  ·  圆角"); ok {
		t.Fatal("search did not filter")
	}
	if err := tt.Click("特征  ·  倒角"); err != nil {
		t.Fatal(err)
	}
	s.dialog.Set(&prompt{ID: 23, Title: "重命名", Input: true})
	tt.Frame()
	tt.Type("Bracket")
	tt.Key(0, ui.KeyEnter)
	s.dialog.Set(&prompt{ID: 24, Title: "确认"})
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if len(sent) != 3 || !strings.Contains(sent[0], `"id":"a2"`) || !strings.Contains(sent[1], `"Value":"Bracket"`) || !strings.Contains(sent[1], `"id":"ok"`) || !strings.Contains(sent[2], `"ID":24`) || !strings.Contains(sent[2], `"id":""`) {
		t.Fatalf("replies: %v", sent)
	}
}

func TestNativeMechanicalSearch(t *testing.T) {
	cat := &commandCatalog{
		Labels: map[string]string{"sheetMetal": "钣金", "plastics": "塑料件", "transmission": "传动与运动"},
		Groups: map[string][]commandGroup{
			"sheetMetal": {{Items: []commandSpec{
				{ID: "feature:sheet", Label: "钣金基体", Keywords: "边线法兰 折弯"},
				{Stack: commands("sheet:form:flange", "边线法兰")},
			}}},
			"plastics":     {{Items: commands("plastic:boss", "螺丝柱")}},
			"transmission": {{Items: []commandSpec{{ID: "asm:motion", Label: "运动研究", Keywords: "马达 结果导出 motor"}}}},
		},
	}
	for _, tc := range []struct {
		doc, query, first string
		count             int
	}{
		{"part", "边线法兰", "sheet:form:flange", 2},
		{"part", "螺丝柱", "plastic:boss", 1},
		{"assembly", " Motor ", "asm:motion", 1},
		{"drawing", "螺丝柱", "", 0},
		{"part", "马达", "", 0},
		{"assembly", "钣金基体", "", 0},
	} {
		items := nativeSearch(cat, tc.doc, tc.query)
		if len(items) != tc.count || tc.count > 0 && items[0].id != tc.first {
			t.Fatalf("search %q in %s: %v", tc.query, tc.doc, items)
		}
	}
	s := newWorkspace()
	var sent []string
	s.emit = func(message string) { sent = append(sent, message) }
	tt := ui.NewTester(s.view, 1320, 820)
	defer checkBindings(t, tt)
	s.catalog.Set(cat)
	s.state.Set(&workspaceState{DocType: "part", Disabled: map[string]string{"sheet:form:flange": "请先创建钣金基体"}})
	s.searchOpen.Set(true)
	tt.Frame()
	tt.Type("边线法兰")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if _, ok := tt.Find("请先创建钣金基体"); !ok || !s.searchOpen.Peek() || len(sent) != 0 {
		t.Fatalf("disabled exact match executed a fallback: %v", sent)
	}
	s.state.Set(&workspaceState{DocType: "part"})
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if s.searchOpen.Peek() || s.query.Peek() != "" || len(sent) != 1 || !strings.Contains(sent[0], `"id":"sheet:form:flange"`) {
		t.Fatalf("expected one dispatch and a clean search: %v", sent)
	}
}

func TestWorkspaceQuickActions(t *testing.T) {
	s := newWorkspace()
	s.publish(workspaceState{Title: "Bracket", DocType: "part", Platform: "windows"})
	var sent string
	s.emit = func(data string) { sent = data }
	tt := ui.NewTester(s.view, 1020, 640)
	defer checkBindings(t, tt)
	tt.SetTitleBar(ui.TitleBar{Right: 138, Height: 38})
	click := func(label string) {
		t.Helper()
		if err := tt.Click(tr(label)); err != nil {
			t.Fatal(label, err)
		}
	}
	check := func(id string) {
		t.Helper()
		if !strings.Contains(sent, `"id":"`+id+`"`) {
			t.Fatalf("wanted %q, got %s", id, sent)
		}
		sent = ""
	}
	click("保存")
	check("save")
	click("保存选项")
	click("另存为…")
	check("saveAs")
	click("保存选项")
	click("导出 SOLIDWORKS 文件（实验性）…")
	check("export:solidworks")
	click("重建选项")
	click("强制重建")
	check("forceRebuild")
	s.publish(workspaceState{Title: "Sheet", DocType: "drawing", Platform: "windows", Tab: "drawingLayout"})
	tt.Frame()
	click("导出 PDF")
	check("drw:exportPdf")
	click("保存选项")
	if _, ok := tt.Find(tr("导出精确 STEP…")); ok {
		t.Fatal("3D exchange shown in drawing save menu")
	}
	click("全部图纸 PDF")
	check("drw:exportBook")
}

func TestNativeAxisChoices(t *testing.T) {
	state := &workspaceState{DocType: "part", Panel: "编辑基准轴", Fields: map[string]any{
		"flip": true, "axisPlane1": "rp5", "axisPoint1": "pt4", "name": "A", "axisMethod": "pointNormal",
	}, Choices: map[string][]treeItem{
		"axisPoint1": {{ID: "pt4", Label: "中心点"}},
		"axisPlane1": {{ID: "Front", Label: "前视基准面"}, {ID: "rp5", Label: "顶面"}},
	}}
	var names []string
	for _, row := range propertyRows(state) {
		if fieldLabels[row.key] == "" || fieldValue(state, row.path) == nil {
			t.Fatalf("missing axis field %s", row.path)
		}
		names = append(names, row.path)
	}
	if got := strings.Join(names, " "); got != "name axisMethod axisPoint1 axisPlane1 flip" {
		t.Errorf("axis property order: %s", got)
	}
	opts := optionsFor(state, "axisPlane1", "axisPlane1")
	if strings.Join(opts.ids, " ") != "Front rp5" || strings.Join(opts.names, " ") != "前视基准面 顶面" {
		t.Fatalf("lost stable plane ID or label: %#v", opts)
	}
	state = &workspaceState{DocType: "part", Panel: "基准轴", Fields: map[string]any{
		"axisMethod": "vertexPair", "name": "棱角轴", "axisVertex": "1", "flip": false,
	}, Choices: map[string][]treeItem{"axisVertex": {{ID: "0", Label: "起始顶点（已选）"}, {ID: "1", Label: "方向顶点（待选）"}}}}
	names = nil
	for _, row := range propertyRows(state) {
		names = append(names, row.path)
	}
	if got := strings.Join(names, " "); got != "name axisMethod axisVertex flip" {
		t.Errorf("vertex property order: %s", got)
	}
	if opts := optionsFor(state, "axisVertex", "axisVertex"); strings.Join(opts.ids, " ") != "0 1" || fieldLabels["axisVertex"] == "" {
		t.Errorf("vertex pick slots: %#v", opts)
	}
	state = &workspaceState{DocType: "part", Panel: "圆周阵列", Fields: map[string]any{"axis": "ra2"},
		Choices: map[string][]treeItem{"axis": {{ID: "x", Label: "X"}, {ID: "ra2", Label: "倾斜轴"}}}}
	if opts := optionsFor(state, "axis", "axis"); strings.Join(opts.ids, " ") != "x ra2" {
		t.Errorf("global axes replaced part choices: %#v", opts)
	}
}

func TestNativeConfigurationGuards(t *testing.T) {
	s := newWorkspace()
	var sent []string
	s.emit = func(data string) { sent = append(sent, data) }
	st := workspaceState{DocType: "part", DocID: "a", Revision: 8, Configs: []treeItem{{ID: "c1", Selected: true}, {ID: "c2"}}}
	s.publish(st)
	controls := s.state.Peek()
	for _, item := range configCommands {
		s.sendConfiguration(controls, "design", item.ID)
	}
	s.sendConfiguration(controls, "config", "c2")
	if len(sent) != 6 {
		t.Fatal(sent)
	}
	for _, raw := range sent {
		var event struct {
			Kind, ID string
			Value    struct {
				DocID    string
				Revision int
			}
		}
		if err := json.Unmarshal([]byte(raw), &event); err != nil || event.ID == "" || event.Value.DocID != "a" || event.Value.Revision != 8 {
			t.Fatal(raw, err)
		}
	}
	sent = nil
	s.sendConfiguration(controls, "config", "c1")
	s.sendConfiguration(controls, "config", "bad")
	s.sendConfiguration(controls, "design", "bad")
	st.ConfigLocked = true
	s.publish(st)
	s.sendConfiguration(controls, "config", "c2")
	s.sendConfiguration(s.state.Peek(), "design", "set")
	st.ConfigLocked = false
	st.Revision++
	s.publish(st)
	s.sendConfiguration(controls, "design", "import_csv")
	stale := s.state.Peek()
	st.DocID = "b"
	st.Configs = st.Configs[:1]
	s.publish(st)
	s.sendConfiguration(stale, "design", "create")
	s.sendConfiguration(s.state.Peek(), "design", "delete")
	if len(sent) > 0 {
		t.Fatalf("stale or invalid config action accepted: %v", sent)
	}
}
