package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"log"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The page keeps the two canvases and the existing command controllers.
// Everything above it belongs to this window's native MyGo surface.
var workspaces sync.Map // *mygo.Window -> *nativeWorkspace
var WorkspaceInput = mygo.NewEvent[string]("workspace:input")

type gestureState struct {
	X, Y    float32
	Active  int
	Sectors []commandSpec
}

// Model snapshots are immutable after publication. The atomic flag is only for
// MCP callers off the UI thread. All signal writes run on the window thread.
type nativeWorkspace struct {
	studios                               map[string]*renderPanel
	renderBusy                            *ui.Signal[bool]
	renderCancel                          context.CancelFunc
	home                                  homeDialog
	web                                   *mygo.WebView
	canvasView                            *ui.Signal[*mygo.WebView]
	ready                                 atomic.Bool
	homeVisible                           atomic.Bool
	emit                                  func(string)
	state                                 *ui.Signal[*workspaceState]
	catalog                               *ui.Signal[*commandCatalog]
	icons                                 map[string]*ui.SVG
	menuIcons                             map[string]*mygo.MenuIcon
	gesture                               *ui.Signal[*gestureState]
	toolbar                               *ui.Signal[[]commandSpec]
	canvasBox                             ui.Element
	width                                 *ui.Signal[float32]
	managerHidden, toolsHidden, minimized *ui.Signal[bool]
	fullScreen, revealMenu                *ui.Signal[bool]
	otherLayout                           workspaceLayout
	searchOpen, newOpen, blurDisabled     *ui.Signal[bool]
	progress                              windowProgress
	query, filter, task, coords, notice   *ui.Signal[string]
	noticeSeq                             int
	settings                              []settingsPage
	fallback                              settingsFallback
	showSettings                          func([]settingsPage) map[string]string
	window                                *mygo.Window
	settingsOpen                          bool
	language                              int32
	dialog                                *ui.Signal[*prompt]
}

func newWorkspace() *nativeWorkspace {
	return &nativeWorkspace{
		studios: map[string]*renderPanel{}, renderBusy: ui.NewSignal(false),
		home:  newHomeDialog(),
		state: ui.NewSignal(&workspaceState{}), catalog: ui.NewSignal(&commandCatalog{}),
		icons: map[string]*ui.SVG{}, canvasView: ui.NewSignal[*mygo.WebView](nil),
		menuIcons:     map[string]*mygo.MenuIcon{},
		managerHidden: ui.NewSignal(false), toolsHidden: ui.NewSignal(false), minimized: ui.NewSignal(false),
		fullScreen: ui.NewSignal(false), revealMenu: ui.NewSignal(false),
		otherLayout: workspaceLayout{managerHidden: true, toolsHidden: true},
		width:       ui.NewSignal(float32(245)), gesture: ui.NewSignal(&gestureState{}),
		toolbar: ui.NewSignalFunc[[]commandSpec](nil, nil), dialog: ui.NewSignal[*prompt](nil),
		searchOpen: ui.NewSignal(false), newOpen: ui.NewSignal(false), blurDisabled: ui.NewSignal(false),
		progress: windowProgress{fallback: ui.NewSignal[*progressInfo](nil)},
		query:    ui.NewSignal(""), filter: ui.NewSignal(""), task: ui.NewSignal(""), coords: ui.NewSignal(""), notice: ui.NewSignal(""),
	}
}

func (s *nativeWorkspace) publish(next workspaceState) {
	previous := s.state.Peek()
	if p := s.dialog.Peek(); p != nil && p.References != nil && p.References.DocID != next.DocID {
		s.dialog.Set(nil)
	}
	if previous.DocID != next.DocID || len(previous.Tabs) != len(next.Tabs) {
		for id := range s.studios {
			if id != next.DocID && !slices.ContainsFunc(next.Tabs, func(d treeItem) bool { return d.ID == id }) {
				delete(s.studios, id)
			}
		}
	}
	if next.Tab == "render" && next.DocID != "" {
		s.renderSettings(next.DocID)
	}
	// Bring a newly requested PropertyManager into view. Repeated snapshots
	// from the same tool should respect a subsequent F9.
	if next.Manager == "props" && (previous.Manager != next.Manager || previous.Panel != next.Panel || previous.DocID != next.DocID) {
		s.managerHidden.Set(false)
	}
	s.state.Set(&next)
	if next.DocType == "home" && previous.DocType != "home" {
		s.newOpen.Set(false)
		s.searchOpen.Set(false)
		s.task.Set("")
		s.showHome()
	} else if next.DocID != "" && previous.DocID != next.DocID {
		s.dismissHome()
		if s.home.panel != nil && previous.DocID == "" {
			s.window.Show()
		}
	}
	s.progress.presented(next.DocID, next.Revision)
	s.ready.Store(true)
}

func newWorkspaceWindow(opts mygo.WindowOptions, initial Snapshot) *mygo.Window {
	registerWorkspaceFonts()
	if runtime.GOOS == "darwin" && os.Getenv("OPEN_SOLID_TEST_PACKAGED") == "1" {
		// WKWebView's default data store is shared with the installed app.
		// Exercise factory preferences without reading or changing user settings.
		opts.Page.Session = mygo.NewEphemeralSession()
		opts.StateKey = ""
	}
	s := newWorkspace()
	// The first native frame can precede the canvas handshake. Never let an
	// uninitialized document kind select the default part ribbon.
	if initial.DocType == "home" {
		s.state.Set(&workspaceState{DocType: "home", Platform: initial.Platform, Revision: initial.Revision})
	}
	s.home.panel = newSystemHome(s)
	opts.Content = ui.View(s.view)
	w := mygo.NewWindow(opts)
	s.window = w
	// Native controls and the window manager can also change modes.
	w.OnEnterFullScreen(func() { w.Update(func() { s.applyFullScreen(true) }) })
	w.OnLeaveFullScreen(func() { w.Update(func() { s.applyFullScreen(false) }) })
	s.attachProgress(w)
	w.OnClosed(func() {
		if s.home.panel != nil {
			s.home.panel.destroy()
		}
		if s.renderCancel != nil {
			s.renderCancel()
		}
	})
	s.showSettings = s.settingsPresenter(w)
	web, err := w.NewWebView(mygo.WebViewOptions{URL: workspaceCanvasURL(), Page: opts.Page, Transparent: opts.Transparent, BackgroundColor: opts.BackgroundColor})
	if err != nil {
		log.Fatalf("openSolid: 无法创建绘图区: %v", err)
	}
	s.web = web
	web.Page().OnContextMenu(canvasContextMenu)
	s.emit = func(message string) { _ = WorkspaceInput.EmitPage(web.Page(), message) }
	workspaces.Store(w, s)
	if runtime.GOOS == "windows" {
		// A WebView2 profile can prefer light while Windows apps are dark.
		// Use the same appearance as the native tree and command manager.
		w.OnClosed(mygo.Theme.OnUpdated(s.sendWorkspaceTheme))
	}
	w.OnClosed(func() { workspaces.Delete(w) })
	w.Update(func() {
		s.canvasView.Set(web)
		s.applyFullScreen(w.IsFullScreen())
		if s.state.Peek().DocType == "home" {
			s.showHome()
		}
	})
	return w
}

// The canvas opens its own CAD menu on pointer release. WebView2 can
// request its default menu after capture has moved to an overlay or popup.
// Keep the platform's cut/copy/paste menu for inline editors.
func canvasContextMenu(e *mygo.ContextMenuEvent) {
	if !e.Editable {
		e.PreventDefault()
	}
}

func workspaceCanvasURL() string {
	if windowsSoftwareRendering {
		return "/canvas.html?graphics=software"
	}
	return "/canvas.html"
}

func canvasPage(w *mygo.Window) *mygo.Page {
	if v, ok := workspaces.Load(w); ok {
		return v.(*nativeWorkspace).web.Page()
	}
	return w.Page()
}

// Guard canvas input on system file opens. Presentation is owned by Go,
// including startup opens before this page has installed event listeners.
func beginFileOpen(w *mygo.Window) func() {
	page := canvasPage(w)
	_ = Opening.EmitPage(page, true)
	return func() {
		_ = Opening.EmitPage(page, false)
	}
}

type commandSpec struct {
	ID, Label, Icon, Hint, Keywords string
	Stack, Flyout                   []commandSpec
}
type commandGroup struct {
	Label string
	Items []commandSpec
}
type commandCatalog struct {
	Groups        map[string][]commandGroup
	Labels, Icons map[string]string
}
type treeItem struct {
	ID, Label, Kind, Icon, Parent string
	Selected, Expandable, Muted   bool
}
type canvasPoint struct{ X, Y float32 }

type workspaceState struct {
	ConfigLocked                                                                                                     bool
	Breadcrumbs                                                                                                      []treeItem
	BreadcrumbAt, ConfirmAt                                                                                          *canvasPoint
	Choices                                                                                                          map[string][]treeItem
	Revision                                                                                                         int
	RollbackAfter                                                                                                    string
	EditorID                                                                                                         string
	DocID, DocType, Title, Tab, Manager, Units, View, Panel, Status, Tool, Selection, Preview, Style, Side, Platform string
	Configs, Dimensions, Filters, Materials                                                                          []treeItem
	Tabs, Tree, Sheets                                                                                               []treeItem
	RenderItems                                                                                                      []treeItem
	Disabled                                                                                                         map[string]string
	Active                                                                                                           map[string]bool
	Fields                                                                                                           map[string]any
	Actions                                                                                                          []commandSpec
	CanUndo, CanRedo, Dirty                                                                                          bool
}
type prompt struct {
	References         *ReferenceList `json:"-"`
	ID                 int
	Title, Text, Value string
	Input              bool
	Choices            []commandSpec
}

// WorkspaceSync accepts command metadata and model state, never browser layout.
func (svc *Solid) WorkspaceSync(ctx context.Context, channel, data string) error {
	w := mygo.CallerWindow(ctx)
	v, ok := workspaces.Load(w)
	if !ok || mygo.CallerPage(ctx) != v.(*nativeWorkspace).web.Page() {
		return fmt.Errorf("无效的工作区窗口")
	}
	s := v.(*nativeWorkspace)
	var next workspaceState
	var cat commandCatalog
	var prefs []settingsPage
	var p prompt
	var toolbar []commandSpec
	var gesture gestureState
	var target any
	var update func()
	switch channel {
	case "workspaceVisibility":
		update = func() { s.toggleWorkspace(data) }
	case "renderCommand":
		update = func() { s.renderCommand(data) }
	case "renderCamera":
		var shot renderCameraMessage
		target = &shot
		update = func() { s.handleCamera(svc, shot) }
	case "restartSoftwareRendering":
		if runtime.GOOS != "windows" || windowsSoftwareRendering {
			return fmt.Errorf("当前无法切换到软件渲染")
		}
		if os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS") != "" {
			return fmt.Errorf("已设置自定义 WebView2 启动参数，请清除后重试")
		}
		svc.mu.Lock()
		dirty := false
		for _, tab := range svc.ws.tabs {
			dirty = dirty || tab.dirty
		}
		svc.mu.Unlock()
		if dirty {
			return fmt.Errorf("请保存所有已修改的文档后重试")
		}
		mygo.App.Relaunch(append(slices.Clone(os.Args[1:]), windowsSoftwareRenderingFlag)...)
		return nil
	case "catalog":
		target = &cat
		update = func() {
			clear(s.icons)
			clear(s.menuIcons)
			s.catalog.Set(&cat)
			if runtime.GOOS == "windows" {
				s.sendWorkspaceTheme()
			}
		}
	case "settings":
		target = &prefs
		update = func() { s.applyPreferences(svc, prefs) }
	case "state":
		target = &next
		update = func() { s.publish(next) }
	case "gesture":
		target = &gesture
		update = func() { s.gesture.Set(&gesture) }
	case "task":
		update = func() {
			s.task.Set(map[string]string{"library": "设计库", "explorer": "文件", "views": "视图", "appearances": "外观", "properties": "属性", "help": "帮助"}[data])
		}
	case "toolbar":
		target = &toolbar
		update = func() { s.toolbar.Set(toolbar) }
	case "references":
		list := svc.DocumentReferences()
		update = func() {
			if list.DocID != "" && s.state.Peek().DocID == list.DocID {
				s.dialog.Set(&prompt{References: &list})
			}
		}
	case "dialog":
		target = &p
		update = func() { s.dialog.Set(&p) }
	case "openSettings":
		update = s.openSettings
	case "search":
		update = func() { s.searchOpen.Set(true) }
	case "home":
		update = s.showHome
	case "new":
		update = func() { s.newOpen.Set(true) }
	case "coords":
		update = func() { s.coords.Set(data) }
	case "notice":
		update = func() {
			s.notice.Set(tr(data))
			s.noticeSeq++
			seq := s.noticeSeq
			time.AfterFunc(4*time.Second, func() {
				if _, ok := workspaces.Load(w); ok {
					w.Update(func() {
						if seq == s.noticeSeq {
							s.notice.Set("")
						}
					})
				}
			})
		}
	default:
		return fmt.Errorf("未知工作区消息 %q", channel)
	}
	if target != nil {
		if err := json.Unmarshal([]byte(data), target); err != nil {
			return err
		}
	}
	w.Update(update)
	return nil
}
func (s *nativeWorkspace) sendWorkspaceTheme() {
	s.send("workspaceTheme", "", mygo.Theme.IsDark())
}

func (s *nativeWorkspace) send(kind, id string, value any) {
	b, err := json.Marshal(map[string]any{"kind": kind, "id": id, "value": value})
	if err == nil {
		if s.web != nil && (kind == "command" || kind == "action" || kind == "design" || kind == "switch" || kind == "activate" || kind == "select" || kind == "breadcrumb") {
			s.web.Focus()
		}
		s.emit(string(b))
	}
}
func (s *nativeWorkspace) run(id string) {
	if s.home.panel != nil && (s.home.open.Peek() || s.state.Peek().DocType == "home") {
		switch id {
		case "new:part", "new:assembly", "new:drawing":
			s.homeNew(strings.TrimPrefix(id, "new:"))
			return
		case "recover", "new", "newDialog":
			s.presentHome(id == "recover")
			return
		}
	}
	if strings.HasPrefix(id, "render:") {
		s.renderCommand(strings.TrimPrefix(id, "render:"))
		return
	}
	if strings.HasPrefix(id, "new:") {
		s.send("new", strings.TrimPrefix(id, "new:"), nil)
		return
	}
	switch id {
	case "view:tree":
		s.toggleWorkspace("F9")
	case "view:toolbars":
		s.toggleWorkspace("F10")
	case "view:fullscreen":
		s.toggleWorkspace("F11")
	case "home":
		s.showHome()
	case "open":
		if s.home.open.Peek() || s.state.Peek().DocType == "home" {
			s.homeOpenFile("", recentDocument{})
		} else {
			s.send("command", id, nil)
		}
	case "help:shortcuts":
		s.task.Set("帮助")
	case "search":
		s.searchOpen.Set(true)
	case "app:settings":
		s.openSettings()
	case "newDialog", "new":
		if s.state.Peek().DocType == "home" {
			s.showHome()
		} else {
			s.newOpen.Set(true)
		}
	default:
		s.send("command", id, nil)
	}
}
func row() ui.Element { return ui.Row().Style(style.Align(style.Center), style.Gap(5)) }
func (s *nativeWorkspace) iconSVG(name string) *ui.SVG {
	raw := s.catalog.Peek().Icons[name]
	if raw == "" {
		return nil
	}
	img, ok := s.icons[name]
	if !ok {
		img, _ = ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` + raw + `</svg>`))
		s.icons[name] = img
	}
	return img
}
func (s *nativeWorkspace) icon(name string, size float32) {
	if img := s.iconSVG(name); img != nil {
		ui.Image(img).Style(style.Width(size), style.Height(size))
	}
}
func workspaceTheme(t *ui.Theme) *ui.Theme {
	if name := installedFonts()["pingfang sc"]; name != "" {
		t.Font = name
	}
	t.FontSize = 11.5
	t.Spacing = 3.25
	t.Radius = 5
	if t.Dark {
		t.Background = style.Hex("#242529")
		t.Surface = style.Hex("#2b2d32")
		t.SurfaceHover = style.Hex("#373b43")
		t.SurfacePressed = style.Hex("#414550")
		t.Border = style.Hex("#414348")
		t.Text = style.Hex("#f1f2f4")
		t.TextMuted = style.Hex("#afb2ba")
		t.Accent = style.Hex("#0a84ff")
	} else {
		t.Background = style.Hex("#f4f6f8")
		t.Surface = style.Hex("#eceff3")
		t.SurfaceHover = style.Hex("#e0e6ee")
		t.SurfacePressed = style.Hex("#d4deeb")
		t.Border = style.Hex("#d4d9e0")
		t.Text = style.Hex("#252d38")
		t.TextMuted = style.Hex("#596474")
		t.Accent = style.Hex("#0875d7")
	}
	return t
}
func line() {
	ui.Box().Style(style.Height(1), style.NoShrink(true), style.Background(style.Palette.Border))
}
func separator(h float32) {
	ui.Box().Style(style.Width(1), style.Height(h), style.NoShrink(true), style.Background(style.Palette.Border))
}
func flat(label string) ui.Element {
	b := ui.ButtonBase().Style(style.Align(style.Center), style.Justify(style.Center), style.Radius(2)).Label(label).Tooltip(label)
	return b.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
}

// AppKit draws the window controls above the workspace overlay. Keep
// toolbar tips below their anchors so they clear the native title bar.
var toolbarTooltip = ui.Placement{Side: ui.SideBottom, Align: style.Center, Offset: 6}

func (s *nativeWorkspace) glyph(name, label string, size float32) {
	if s.catalog.Peek().Icons[name] == "" {
		ui.Text(label).Style(style.NoWrap(true))
		return
	}
	s.icon(name, size)
}
func (s *nativeWorkspace) menuItems(items []commandSpec) func(*ui.Menu) {
	return func(m *ui.Menu) {
		for _, a := range items {
			reason := s.state.Peek().Disabled[a.ID]
			item := m.Item(tr(a.Label)).Disabled(reason != "").Tooltip(tr(reason)).OnClick(func() {
				s.run(a.ID)
			})
			if strings.HasPrefix(a.ID, "sketch:") {
				icon, cached := s.menuIcons[a.Icon]
				if !cached {
					if svg := s.iconSVG(a.Icon); svg != nil {
						icon, _ = mygo.NewMenuIconSVG(svg, false)
					}
					s.menuIcons[a.Icon] = icon
				}
				if icon != nil {
					item.Icon(icon)
				}
			}
		}
	}
}
func (s *nativeWorkspace) tool(a commandSpec, mode string) {
	a.Label, a.Hint = tr(a.Label), tr(a.Hint)
	reason := func() string {
		if a.ID == "render:start" && s.renderBusy.Get() {
			return tr("正在渲染")
		}
		return tr(s.state.Get().Disabled[a.ID])
	}
	b := flat(a.Label).Disabled(func() bool { return reason() != "" }).Tooltip(func() string { return strings.TrimSpace(a.Label + " " + a.Hint + " " + reason()) }).TooltipPlacement(toolbarTooltip).
		Checked(func() bool {
			st := s.state.Get()
			if p := s.studios[st.DocID]; p != nil && st.Tab == "render" && strings.HasPrefix(a.ID, "render:") {
				return a.ID == "render:"+p.page.Get()
			}
			return st.Active[a.ID]
		}).
		Style(style.Checked(style.Background(style.Palette.Accent.Alpha(.17)), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(.7)), style.TextColor(style.Palette.Accent)))
	switch mode {
	case "icon":
		b.Style(style.Width(25), style.Height(24)).Children(func() { s.icon(a.Icon, 16) })
	case "small":

		b.Style(style.Height(22), style.Padding(0, 4)).Children(func() {
			row().Style(style.Gap(4)).Children(func() { s.icon(a.Icon, 17); ui.Text(a.Label).Style(style.FontSize(11), style.NoWrap(true)) })
		})
	default:

		b.Style(style.Height(54), style.MinWidth(49), style.Padding(0, 5)).Children(func() {
			ui.Column().Style(style.Gap(4), style.Align(style.Center)).Children(func() { s.icon(a.Icon, 25); ui.Text(a.Label).Style(style.FontSize(11), style.NoWrap(true)) })
		})
	}
	b.OnClick(func() {
		s.run(a.ID)
	})
	if len(a.Flyout) > 0 {
		h := float32(52)
		if mode == "small" {
			h = 22
		}
		flat(a.Label+tr("选项")).TooltipPlacement(toolbarTooltip).Style(style.Width(12), style.Height(h)).PopoverMenuButton(s.menuItems(a.Flyout)).Children(func() { ui.Text("▾").Style(style.FontSize(9), style.TextColor(style.Palette.TextMuted)) })
	}
}

// Keep the primary action a one-click save. The split button reuses the
// document commands, including their normal dialogs and export checks.
func (s *nativeWorkspace) saveMenu(m *ui.Menu) {
	st := s.state.Peek()
	action := func(id, label string) {
		reason := st.Disabled[id]
		m.Item(tr(label)).Disabled(reason != "").Tooltip(tr(reason)).OnClick(func() { s.run(id) })
	}
	action("save", "保存")
	action("saveAs", "另存为…")
	m.Separator()
	action("export:solidworks", "导出 SOLIDWORKS 文件（实验性）…")
	switch st.DocType {
	case "part", "assembly":
		action("export:step-exact", "导出精确 STEP…")
		if st.DocType == "part" {
			action("export:brep", "导出 OCCT B-Rep (.brep)…")
		} else {
			action("export:mjcf", "导出 MuJoCo (.xml)…")
			action("export:sdf", "导出 Gazebo (.sdf)…")
			action("export:usda", "导出 OpenUSD 物理代理 (.usda)…")
		}
	case "drawing":
		action("drw:exportBook", "全部图纸 PDF")
	}
}

func (s *nativeWorkspace) arrow(label string, build func(*ui.Menu)) {
	flat(tr(label)).TooltipPlacement(toolbarTooltip).Style(style.Width(14), style.Height(25)).PopoverMenuButton(build).Children(func() {
		ui.Text("▾").Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
	})
}

// The window draws the traffic lights / caption buttons over this row.
// Keep the draggable region clear of the system insets, including on resize
// and when the window enters or leaves full screen.
func (s *nativeWorkspace) titleBar(platform string, empty bool) {
	c := ui.Current()
	bar := c.TitleBar().Get()
	width := c.Size().Get().Width
	height := max(float32(38), bar.Height, bar.Bottom)
	left, right := max(bar.Left+6, float32(10)), max(bar.Right+6, float32(10))
	if platform == "darwin" && bar.Left > 0 {
		left = max(left, 80)
	}
	narrow := width-left-right < 820
	button := func(id, label, icon string) ui.Element {
		return flat(tr(label)).TooltipPlacement(toolbarTooltip).Style(style.Width(25), style.Height(25), style.NoShrink(true)).Children(func() { s.icon(icon, 17) }).OnClick(func() {
			s.run(id)
		})
	}
	barColor := style.Palette.Surface
	if c.Vibrancy().Get() && !s.blurDisabled.Get() {
		barColor = barColor.Alpha(.58)
	}

	row().Style(style.Height(height), style.NoShrink(true), style.Padding(0, right, 0, left), style.Gap(4), style.Background(barColor)).DragWindow().Children(func() {
		s.icon("logo", 19)
		if !narrow {
			ui.Text("openSolid").Style(style.FontSize(12.5), style.FontWeight(600), style.NoWrap(true), style.Padding(0, 7, 0, 0))
		}
		// The frameless window has no visible menu bar on Windows. Use the
		// actual application menu so enabled states, translations and the
		// active document's export actions remain identical.
		if platform != "darwin" && !empty {
			s.applicationMenu()
		}
		ui.Show(s.fullScreen.Get, func() {
			flat(tr("退出全屏视图 (F11)")).TooltipPlacement(toolbarTooltip).Style(style.Height(25), style.Padding(0, 7), style.NoShrink(true)).Children(func() {
				ui.Text(tr("退出全屏")).Style(style.FontSize(12), style.NoWrap(true))
			}).OnClick(func() { s.toggleWorkspace("F11") })
		})
		separator(16)
		button("home", "主页", "home")
		button("newDialog", "新建", "new")
		button("open", "打开", "open")
		if empty {
			ui.Spacer()
			button("app:settings", "设置", "settings")
			return
		}
		row().Style(style.Gap(0)).Children(func() {
			button("save", "保存", "save")
			s.arrow("保存选项", s.saveMenu)
		})
		separator(16)
		button("undo", "撤销", "undo").Disabled(func() bool { return !s.state.Get().CanUndo })
		button("redo", "重做", "redo").Disabled(func() bool { return !s.state.Get().CanRedo })
		separator(16)
		row().Style(style.Gap(0)).Children(func() {
			button("rebuild", "重建模型", "rebuild")
			s.arrow("重建选项", s.menuItems([]commandSpec{{ID: "rebuild", Label: "重建模型"}, {ID: "forceRebuild", Label: "强制重建"}}))
		})
		ui.DynamicOn(func() bool { return s.state.Get().DocType == "drawing" }, func(drawing bool) {
			if drawing {
				button("drw:exportPdf", "导出 PDF", "export")
			} else {
				button("exportStl", "导出模型", "export")
			}
		})
		row().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip), style.Justify(style.Center), style.Gap(8)).Children(func() {
			kind := ui.NewMemo(func() string {
				st := s.state.Get()
				if st.Tool != "" {
					return tr("草图")
				}
				return tr(map[string]string{"assembly": "装配体", "drawing": "工程图", "part": "零件"}[st.DocType])
			})
			ui.Show(func() bool { return kind.Get() != "" }, func() {
				ui.Text(kind).Style(style.NoWrap(true), style.NoShrink(true), style.FontSize(10.5), style.TextColor(style.Palette.Accent), style.Padding(3, 7), style.Background(style.Palette.Accent.Alpha(.13)), style.Radius(2))
			})
			ui.Text(func() string {
				st := s.state.Get()
				title := st.Title
				if title == "" {
					title = "openSolid"
				}
				if st.Dirty && !strings.HasPrefix(title, "*") {
					return "*" + title
				}
				return title
			}).Style(style.NoWrap(true), style.FontSize(12.5), style.FontWeight(500), style.MinWidth(0), style.Overflow(style.Clip))
			ui.Show(func() bool { return len(s.state.Get().Tabs) == 1 }, func() {
				flat(tr("关闭文档")).Style(style.Width(21), style.Height(21), style.NoShrink(true)).Children(func() {
					ui.Text("×").Style(style.FontSize(15), style.TextColor(style.Palette.TextMuted))
				}).OnClick(func() {
					if tabs := s.state.Peek().Tabs; len(tabs) == 1 {
						s.send("close", tabs[0].ID, nil)
					}
				})
			})
		})
		if !narrow {
			flat(tr("搜索命令 (W)")).TooltipPlacement(toolbarTooltip).Style(style.Width(186), style.Height(25), style.Padding(0, 8), style.Justify(style.Start), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(2)).Children(func() {
				row().Children(func() {
					s.icon("zoomArea", 14)
					ui.Text(tr("搜索命令 (W)…")).Style(style.TextColor(style.Palette.TextMuted), style.FontSize(11))
				})
			}).OnClick(func() {
				s.searchOpen.Set(true)
			})
		} else {
			button("search", "搜索命令 (W)", "zoomArea")
		}
		button("app:settings", "设置", "settings")
		button("help:shortcuts", "快捷键与帮助", "help")
		ui.Show(s.toolsHidden.Get, func() {
			flat(tr("显示工具栏 (F10)")).TooltipPlacement(toolbarTooltip).Style(style.Width(24), style.Height(24)).Children(func() {
				ui.Text("⌄").Style(style.FontSize(15))
			}).OnClick(func() { s.toggleWorkspace("F10") })
		})
	})
	line()
}
func (s *nativeWorkspace) documents() {
	c := ui.Current()
	t := c.Theme()
	row().Style(style.Height(29), style.Gap(3), style.Padding(0, 7), style.Background(t.Background.Mix(t.SurfacePressed, .09))).Children(func() {
		ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1), style.MinWidth(0), style.Height(29)).Children(func() {
			row().Style(style.Gap(3), style.Align(style.End)).Children(func() {
				ui.For(func() []treeItem { return s.state.Get().Tabs }, func(d treeItem) treeItem { return d }, func(d treeItem) {
					tab := row().Style(style.Height(25), style.Gap(2), style.Radius(6, 6, 0, 0))
					if d.Selected {

						tab.Style(style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
					}
					tab.Children(func() {
						if d.Selected {
							ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(1), style.Right(1), style.Height(2), style.Radius(2), style.Background(style.Hex("#60b7fa")))
						}
						flat(d.Label).Style(style.Height(23), style.Padding(0, 7)).Children(func() {
							row().Children(func() { s.icon(d.Icon, 14); ui.Text(d.Label).Style(style.NoWrap(true), style.FontSize(11.5)) })
						}).OnClick(func() {
							s.send("switch", d.ID, nil)
						})
						flat(tr("关闭文档")).Style(style.Width(23), style.Height(21)).Children(func() { ui.Text("×").Style(style.FontSize(14), style.TextColor(style.Palette.TextMuted)) }).OnClick(func() {
							s.send("close", d.ID, nil)
						})
					})
				})
				flat(tr("新建文档")).Style(style.Width(26), style.Height(25)).Children(func() { ui.Text("＋").Style(style.FontSize(15)) }).OnClick(func() {
					s.newOpen.Set(true)
				})
			})
		})
	})
	line()
}
func nativeCommandTabs(docType string) []string {
	switch docType {
	case "assembly":
		return []string{"assembly", "transmission", "evaluate", "view", "render"}
	case "drawing":
		return []string{"drawingLayout", "annotation", "sheetFormat"}
	}
	return []string{"features", "sketch", "sheetMetal", "weldments", "plastics", "evaluate", "dimxpert", "surfaces", "view", "render"}
}

func (s *nativeWorkspace) ribbon(docType string, catalog *commandCatalog) {
	tabs := nativeCommandTabs(docType)
	selected := ui.NewSignal(max(0, slices.Index(tabs, s.state.Peek().Tab)))
	ui.Watch(func() string { return s.state.Get().Tab }, func(key, _ string) { selected.Set(max(0, slices.Index(tabs, key))) })
	ui.DynamicOn(selected.Get, func(index int) {
		ui.ScrollView().Hidden(s.minimized).Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Height(75), style.NoShrink(true)).Children(func() {
			row().Style(style.Gap(4), style.Padding(2, 5)).Children(func() {
				for i, g := range catalog.Groups[tabs[index]] {
					if i > 0 {
						separator(66)
					}

					ui.Column().Style(style.Align(style.Center), style.Gap(1)).Children(func() {
						row().Style(style.Height(54), style.Gap(1)).Children(func() {
							for _, item := range g.Items {
								if len(item.Stack) > 0 {
									for stack := range slices.Chunk(item.Stack, 2) {
										ui.Column().Style(style.Gap(1)).Children(func() {
											for _, a := range stack {
												row().Style(style.Gap(0)).Children(func() { s.tool(a, "small") })
											}
										})
									}
								} else {
									row().Style(style.Gap(0)).Children(func() { s.tool(item, "large") })
								}
							}
						})
						ui.Text(tr(g.Label)).Style(style.NoWrap(true), style.FontSize(10), style.TextColor(style.Palette.TextMuted))
					})
				}
			})
		})
	})
	line()
	// Keep navigation immediately above the workspace, even when the
	// command strip scrolls horizontally in a small window.
	row().Style(style.Gap(0), style.Height(25), style.NoShrink(true), style.Background(style.Palette.Surface)).Children(func() {
		ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1), style.MinWidth(0), style.Height(25)).Children(func() {
			parts := ui.TabsBase(selected)
			parts.List.Style(style.NoShrink(true), style.Height(25), style.Gap(0)).OnChange(func() { s.send("tab", tabs[selected.Peek()], nil) }).Children(func() {
				for i, key := range tabs {
					label := tr(catalog.Labels[key])
					parts.Tab().Label(label).OnPointer(func(e ui.PointerEvent) {
						if e.Kind == ui.PointerPress && e.Button == 0 && e.Clicks == 2 {
							s.minimized.Set(!s.minimized.Peek())
						}
					}).Style(style.NoShrink(true), style.Height(25), style.Padding(0, 10), style.Align(style.Center), style.Justify(style.Center),
						style.Hover(style.Background(style.Palette.SurfaceHover)), style.Checked(style.Background(style.Palette.Background), style.FontWeight(600))).Children(func() {
						ui.Text(label).Style(style.NoWrap(true), style.FontSize(12))
						ui.Show(func() bool { return i == selected.Get() }, func() {
							ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(2), style.Background(style.Palette.Accent))
						})
					})
					separator(25)
				}
			})
		})
		s.ribbonToggle()
	})
	line()
}

func (s *nativeWorkspace) view() {
	c := ui.Current()
	// The canvas has its own WebView focus and forwards these keys via
	// workspaceVisibility. Other controls use this window's shortcuts.
	for key, name := range map[ui.Key]string{ui.KeyF9: "F9", ui.KeyF10: "F10", ui.KeyF11: "F11"} {
		ui.Shortcut(0, key, func() {
			if !c.ShortcutRepeated() {
				s.toggleWorkspace(name)
			}
		})
	}
	c.SetThemes(workspaceTheme(ui.LightTheme()), workspaceTheme(ui.DarkTheme()))
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.When(func() bool { return !c.Vibrancy().Get() || s.blurDisabled.Get() }, style.Background(style.Palette.Background))).Children(func() {
		platform := ui.NewMemo(func() string { return s.state.Get().Platform })
		empty := ui.NewMemo(func() bool { return s.state.Get().DocType == "home" })
		title := func() { ui.Dynamic(func() { s.catalog.Get(); s.titleBar(platform.Get(), empty.Get()) }) }
		ui.Show(func() bool { return !s.fullScreen.Get() || empty.Get() }, title)
		ui.Show(empty.Get, func() {
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(12)).Children(func() {
				s.icon("logo", 56)
				ui.DynamicOn(s.catalog.Get, func(_ *commandCatalog) { ui.Button(tr("打开主页")).OnClick(s.showHome) })
			})
		})
		ui.Show(func() bool { return !empty.Get() }, func() {
			ui.Show(func() bool { return len(s.state.Get().Tabs) > 1 }, func() {
				ui.Dynamic(func() { s.catalog.Get(); s.documents() })
			})
			ui.Show(func() bool { return !s.toolsHidden.Get() }, func() {
				ui.DynamicOn(func() string { return s.state.Get().DocType }, func(kind string) {
					ui.DynamicOn(s.catalog.Get, func(cat *commandCatalog) { s.ribbon(kind, cat) })
				})
			})
		})
		ui.Row().Style(style.Align(style.Stretch), style.Grow(1), style.MinHeight(0), style.When(empty.Get, style.Height(0), style.Grow(0), style.Overflow(style.Clip))).Children(func() {
			ui.Split(s.width, func() { ui.DynamicOn(s.catalog.Get, func(_ *commandCatalog) { s.manager() }) }, s.canvas).Collapsed(s.managerHidden).Reset(245).Limits(ui.SplitLimits{FirstMin: 245, FirstMax: 520, SecondMin: 280}).Style(style.Grow(1), style.MinWidth(0))
			type taskContext struct{ docType, side, studioID string }
			context := ui.NewMemo(func() taskContext {
				st := s.state.Get()
				ctx := taskContext{docType: st.DocType, side: st.Side}
				if st.Tab == "render" {
					ctx.studioID = st.DocID
				}
				return ctx
			})
			ui.Dynamic(func() {
				s.catalog.Get()
				ctx := context.Get()
				if ctx.studioID != "" {
					s.renderPane(s.studios[ctx.studioID])
				} else {
					s.tasks(ctx.docType, ctx.side)
				}
			})
		})
		ui.Show(func() bool { return !empty.Get() && !s.fullScreen.Get() }, func() { ui.Dynamic(func() { s.catalog.Get(); s.status() }) })
		ui.Show(func() bool { return s.fullScreen.Get() && !empty.Get() }, func() {
			// Keep the canvas at its full size when the pointer reveals
			// the menu. Moving on to a menu button stays in the same row.
			ui.Column().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.MinHeight(4),
				style.Background(style.Palette.Surface)).OnHover(func(in bool) { s.revealMenu.Set(in) }).Children(func() {
				ui.Show(s.revealMenu.Get, title)
			})
		})
	})
	if s.home.panel == nil {
		ui.Watch(s.home.open.Get, func(open, _ bool) { s.homeVisible.Store(open) })
		ui.DynamicOn(s.catalog.Get, func(_ *commandCatalog) { s.homeView() })
	}
	s.modals()
}
