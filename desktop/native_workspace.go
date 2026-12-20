package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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

type nativeWorkspace struct {
	gesture                                 gestureState
	web                                     *mygo.WebView
	ready                                   atomic.Bool
	emit                                    func(string)
	toolbar                                 []commandSpec
	catalog                                 commandCatalog
	icons                                   map[string]*ui.SVG
	state                                   workspaceState
	width                                   float32
	searchOpen                              bool
	query                                   string
	filter, task, coords, notice            string
	noticeSeq                               int
	settings                                []settingsPage
	fallback                                settingsFallback
	showSettings                            func([]settingsPage) map[string]string
	window                                  *mygo.Window
	blurDisabled                            bool
	settingsOpen, newOpen, dialogOpen, busy bool
	dialog                                  prompt
	edits                                   map[string]string
}

func newWorkspace() *nativeWorkspace {
	return &nativeWorkspace{width: 268, icons: map[string]*ui.SVG{}, edits: map[string]string{}}
}

func newWorkspaceWindow(opts mygo.WindowOptions) *mygo.Window {
	registerWorkspaceFonts()
	s := newWorkspace()

	opts.Content = ui.View(s.view)
	w := mygo.NewWindow(opts)
	s.window = w
	s.showSettings = s.settingsPresenter(w)
	web, err := w.NewWebView(mygo.WebViewOptions{URL: "/canvas.html", Page: opts.Page, Transparent: opts.Transparent, BackgroundColor: opts.BackgroundColor})
	if err != nil {
		log.Fatalf("openSolid: 无法创建绘图区: %v", err)
	}

	s.web = web
	s.emit = func(message string) { _ = WorkspaceInput.EmitPage(web.Page(), message) }
	workspaces.Store(w, s)
	w.OnClosed(func() { workspaces.Delete(w) })
	w.Invalidate()
	return w
}

func canvasPage(w *mygo.Window) *mygo.Page {
	if v, ok := workspaces.Load(w); ok {
		return v.(*nativeWorkspace).web.Page()
	}
	return w.Page()
}

type commandSpec struct {
	ID, Label, Icon, Hint string
	Stack, Flyout         []commandSpec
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
	ID, Label, Kind, Icon string
	Selected              bool
}
type workspaceState struct {
	DocID, DocType, Title, Tab, Manager, Units, View, Panel, Status, Tool, Selection, Preview, Style, Side, Platform string
	Configs, Dimensions, Filters, Materials                                                                          []treeItem
	Tabs, Tree, Sheets                                                                                               []treeItem
	Disabled                                                                                                         map[string]string
	Active                                                                                                           map[string]bool
	Fields                                                                                                           map[string]any
	Actions                                                                                                          []commandSpec
	CanUndo, CanRedo, Dirty                                                                                          bool
}
type prompt struct {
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
	case "catalog":
		target = &cat
		update = func() { s.catalog = cat; clear(s.icons) }
	case "settings":
		target = &prefs
		update = func() { s.applyPreferences(svc, prefs) }
	case "state":
		target = &next
		update = func() {
			if s.state.DocID != next.DocID || s.state.Panel != next.Panel {
				clear(s.edits)
			}
			s.state = next
			s.ready.Store(true)
		}
	case "gesture":
		target = &gesture
		update = func() { s.gesture = gesture }
	case "task":
		update = func() {
			s.task = map[string]string{"library": "设计库", "explorer": "文件", "views": "视图", "appearances": "外观", "properties": "属性", "help": "帮助"}[data]
		}
	case "toolbar":
		target = &toolbar
		update = func() { s.toolbar = toolbar }
	case "dialog":
		target = &p
		update = func() { s.dialog = p; s.dialogOpen = true }
	case "openSettings":
		update = s.openSettings
	case "search":
		update = func() { s.searchOpen = true }
	case "new":
		update = func() { s.newOpen = true }
	case "busy":
		update = func() { s.busy = data == "true" }
	case "coords":
		update = func() { s.coords = data }
	case "notice":
		update = func() {
			s.notice = data
			s.noticeSeq++
			seq := s.noticeSeq
			time.AfterFunc(4*time.Second, func() {
				if _, ok := workspaces.Load(w); ok {
					w.Update(func() {
						if seq == s.noticeSeq {
							s.notice = ""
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
func (s *nativeWorkspace) send(kind, id string, value any) {
	b, err := json.Marshal(map[string]any{"kind": kind, "id": id, "value": value})
	if err == nil {
		if s.web != nil && (kind == "command" || kind == "action" || kind == "switch" || kind == "activate" || kind == "select") {
			s.web.Focus()
		}
		s.emit(string(b))
	}
}
func (s *nativeWorkspace) run(id string) {
	switch id {
	case "help:shortcuts":
		s.task = "帮助"
	case "search":
		s.searchOpen = true
	case "app:settings":
		s.openSettings()
	case "newDialog":
		s.newOpen = true
	default:
		s.send("command", id, nil)
	}
}
func row(c *ui.Context) ui.Element { return ui.Row(c).AlignItems(ui.Center).Gap(5) }
func (s *nativeWorkspace) icon(c *ui.Context, name string, size float32) {
	raw := s.catalog.Icons[name]
	if raw == "" {
		return
	}
	img, ok := s.icons[name]
	if !ok {
		img, _ = ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` + raw + `</svg>`))
		s.icons[name] = img
	}
	if img != nil {
		ui.Image(c, img).Size(size, size)
	}
}
func workspaceTheme(c *ui.Context) {
	t := *c.Theme()
	if name := installedFonts()["pingfang sc"]; name != "" {
		t.Font = name
	}
	t.FontSize = 11.5
	t.Spacing = 3.25
	t.Radius = 5
	if t.Dark {
		t.Background = ui.Hex("#242529")
		t.Surface = ui.Hex("#2b2d32")
		t.SurfaceHover = ui.Hex("#373b43")
		t.SurfacePressed = ui.Hex("#414550")
		t.Border = ui.Hex("#414348")
		t.Text = ui.Hex("#f1f2f4")
		t.TextMuted = ui.Hex("#afb2ba")
		t.Accent = ui.Hex("#0a84ff")
	} else {
		t.Background = ui.Hex("#f4f6f8")
		t.Surface = ui.Hex("#eceff3")
		t.SurfaceHover = ui.Hex("#e0e6ee")
		t.SurfacePressed = ui.Hex("#d4deeb")
		t.Border = ui.Hex("#d4d9e0")
		t.Text = ui.Hex("#252d38")
		t.TextMuted = ui.Hex("#596474")
		t.Accent = ui.Hex("#0875d7")
	}
	c.SetTheme(&t)
}
func line(c *ui.Context) { ui.Box(c).Height(1).Shrink(0).Background(c.Theme().Border) }
func separator(c *ui.Context, h float32) {
	ui.Box(c).Width(1).Height(h).Shrink(0).Background(c.Theme().Border)
}
func flat(c *ui.Context, label string) ui.Element {
	b := ui.ButtonBase(c).Center().Label(label).Tooltip(label).Radius(4)
	if b.Hovered() {
		b.Background(c.Theme().SurfaceHover)
	}
	return b
}
func (s *nativeWorkspace) glyph(c *ui.Context, name, label string, size float32) {
	if s.catalog.Icons[name] == "" {
		ui.Text(c, label).NoWrap()
		return
	}
	s.icon(c, name, size)
}
func (s *nativeWorkspace) menuItems(items []commandSpec) func(*ui.Menu) {
	return func(m *ui.Menu) {
		for _, a := range items {
			reason := s.state.Disabled[a.ID]
			if m.Item(a.Label).Disabled(reason != "").Tooltip(reason).Chosen() {
				s.run(a.ID)
			}
		}
	}
}
func (s *nativeWorkspace) tool(c *ui.Context, a commandSpec, mode string) {
	t := c.Theme()
	reason := s.state.Disabled[a.ID]
	b := flat(c, a.Label).Disabled(reason != "").Tooltip(strings.TrimSpace(a.Label + " " + a.Hint + " " + reason))
	if s.state.Active[a.ID] {
		b.Background(t.Accent.Alpha(.17)).Border(1, t.Accent.Alpha(.7)).TextColor(t.Accent)
	}
	switch mode {
	case "icon":
		b.Size(25, 24).Children(func() { s.glyph(c, a.Icon, a.Label, 16) })
	case "small":
		b.Height(26).Padding(0, 6).Children(func() {
			row(c).Gap(5).Children(func() { s.icon(c, a.Icon, 15); ui.Text(c, a.Label).FontSize(11).NoWrap() })
		})
	default:
		b.Height(57).MinWidth(54).Padding(0, 6).Children(func() {
			ui.Column(c).Gap(4).AlignItems(ui.Center).Children(func() { s.icon(c, a.Icon, 24); ui.Text(c, a.Label).FontSize(11).NoWrap() })
		})
	}
	if b.Clicked() {
		s.run(a.ID)
	}
	if len(a.Flyout) > 0 {
		h := float32(52)
		if mode == "small" {
			h = 24
		}
		flat(c, a.Label+"选项").Size(13, h).PopoverMenuButton(s.menuItems(a.Flyout)).Children(func() { ui.Text(c, "▾").FontSize(9).TextColor(t.TextMuted) })
	}
}

// The window draws the traffic lights / caption buttons over this row.
// Keep the draggable region clear of the system insets, including on resize
// and when the window enters or leaves full screen.
func (s *nativeWorkspace) titleBar(c *ui.Context) {
	bar := c.TitleBar()
	t := c.Theme()
	width, _ := c.Size()
	height := max(float32(38), bar.Height, bar.Bottom)
	left, right := max(bar.Left+6, float32(10)), max(bar.Right+6, float32(10))
	if s.state.Platform == "darwin" && bar.Left > 0 {
		left = max(left, 80)
	}
	narrow := width-left-right < 820
	button := func(id, label, icon string, disabled bool) {
		if flat(c, label).Size(25, 25).Disabled(disabled).Children(func() { s.glyph(c, icon, label, 17) }).Clicked() {
			s.run(id)
		}
	}
	barColor := t.Surface
	if c.Vibrancy() && !s.blurDisabled {
		barColor = barColor.Alpha(.58)
	}
	row(c).Height(height).Shrink(0).Padding(0, right, 0, left).Gap(4).Background(barColor).DragWindow().Children(func() {
		s.icon(c, "logo", 19)
		if !narrow {
			ui.Text(c, "openSolid").FontSize(12.5).FontWeight(600).NoWrap().Padding(0, 7, 0, 0)
		}
		separator(c, 16)
		button("newDialog", "新建", "new", false)
		button("open", "打开", "open", false)
		button("save", "保存", "save", false)
		separator(c, 16)
		button("undo", "撤销", "undo", !s.state.CanUndo)
		button("redo", "重做", "redo", !s.state.CanRedo)
		separator(c, 16)
		button("rebuild", "重建模型", "rebuild", false)
		button("exportStl", "导出模型", "export", false)
		ui.Spacer(c)
		if !narrow {
			if flat(c, "搜索命令 (W)").Width(162).Height(25).Padding(0, 8).Justify(ui.Start).Background(t.Background).Border(1, t.Border).Radius(6).Children(func() {
				row(c).Children(func() {
					s.icon(c, "zoomArea", 14)
					ui.Text(c, "搜索命令 (W)…").TextColor(t.TextMuted).FontSize(11)
				})
			}).Clicked() {
				s.searchOpen = true
			}
		} else {
			button("search", "搜索命令 (W)", "zoomArea", false)
		}
		button("app:settings", "设置", "settings", false)
		button("help:shortcuts", "快捷键与帮助", "help", false)
		// Center the title on the window rather than between unequal tool groups.
		limit := max(float32(100), width-2*max(left+358, right+244))
		if narrow {
			limit = max(100, width-left-right-402)
		}
		center := max(width/2, left+float32(358)+limit/2)
		if narrow {
			center = left + 276 + limit/2
		}
		row(c).Absolute().Left(center - limit/2).Width(limit).Top(0).Height(height).Justify(ui.Center).Gap(8).Clip().PassThrough().Children(func() {
			kind := map[string]string{"assembly": "装配体", "drawing": "工程图", "part": "零件"}[s.state.DocType]
			if s.state.Tool != "" {
				kind = "草图"
			}
			if kind != "" {
				ui.Text(c, kind).NoWrap().FontSize(10.5).TextColor(t.Accent).Padding(3, 7).Background(t.Accent.Alpha(.13)).Radius(5)
			}
			title := s.state.Title
			if title == "" {
				title = "openSolid"
			}
			if s.state.Dirty && !strings.HasPrefix(title, "*") {
				title = "*" + title
			}
			ui.Text(c, title).NoWrap().FontSize(12.5).FontWeight(500).MinWidth(0).Clip()
		})
	})
	line(c)
}
func (s *nativeWorkspace) documents(c *ui.Context) {
	t := c.Theme()
	row(c).Height(29).Gap(3).Padding(0, 7).Background(t.Background.Mix(t.SurfacePressed, .09)).Children(func() {
		ui.ScrollHorizontal(c).Grow(1).MinWidth(0).Height(29).Children(func() {
			row(c).Gap(3).AlignItems(ui.End).Children(func() {
				for _, d := range s.state.Tabs {
					c.Key(d.ID)
					tab := row(c).Height(25).Gap(2).Radius(6, 6, 0, 0)
					if d.Selected {
						tab.Background(t.Background).Border(1, t.Border)
					}
					tab.Children(func() {
						if d.Selected {
							ui.Box(c).Absolute().Top(0).Left(1).Right(1).Height(2).Radius(2).Background(ui.Hex("#60b7fa"))
						}
						if flat(c, d.Label).Height(23).Padding(0, 7).Children(func() {
							row(c).Children(func() { s.icon(c, d.Icon, 14); ui.Text(c, d.Label).NoWrap().FontSize(11.5) })
						}).Clicked() {
							s.send("switch", d.ID, nil)
						}
						if flat(c, "关闭文档").Size(23, 21).Children(func() { ui.Text(c, "×").FontSize(14).TextColor(t.TextMuted) }).Clicked() {
							s.send("close", d.ID, nil)
						}
					})
				}
				if flat(c, "新建文档").Size(26, 25).Children(func() { ui.Text(c, "＋").FontSize(15) }).Clicked() {
					s.newOpen = true
				}
			})
		})

	})
	line(c)
}
func (s *nativeWorkspace) ribbon(c *ui.Context) {
	st := &s.state
	t := c.Theme()
	s.documents(c)
	tabs := []string{"features", "sketch", "sheetMetal", "weldments", "evaluate", "dimxpert", "surfaces", "view"}
	switch st.DocType {
	case "assembly":
		tabs = []string{"assembly", "evaluate", "view"}
	case "drawing":
		tabs = []string{"drawingLayout", "annotation", "sheetFormat"}
	}
	index := max(0, slices.Index(tabs, st.Tab))
	parts := ui.TabsBase(c, &index, len(tabs))
	parts.List.Height(26).AlignItems(ui.End).Padding(0, 7).Gap(2).Children(func() {
		for i, key := range tabs {
			label := s.catalog.Labels[key]
			tab := parts.Tab(i).Height(23).Padding(0, 12).Center().Label(label).Radius(6, 6, 0, 0).TextColor(t.TextMuted)
			if i == index {
				tab.Border(1, t.Border).Background(t.Surface).TextColor(t.Accent).FontWeight(600)
			} else if tab.Hovered() {
				tab.Background(t.SurfaceHover)
			}
			tab.Children(func() { ui.Text(c, label).NoWrap().FontSize(11.5) })
		}
	})
	if parts.List.Changed() {
		st.Tab = tabs[index]
		s.send("tab", st.Tab, nil)
	}
	ui.ScrollHorizontal(c).Height(79).Children(func() {
		row(c).Gap(5).Padding(2, 7).Children(func() {
			for i, g := range s.catalog.Groups[tabs[index]] {
				if i > 0 {
					separator(c, 69)
				}
				c.Key(g.Label)
				ui.Column(c).AlignItems(ui.Center).Gap(1).Children(func() {
					row(c).Height(58).Gap(2).Children(func() {
						for _, item := range g.Items {
							if len(item.Stack) > 0 {
								for stack := range slices.Chunk(item.Stack, 2) {
									ui.Column(c).Gap(2).Children(func() {
										for _, a := range stack {
											row(c).Gap(0).Children(func() { s.tool(c, a, "small") })
										}
									})
								}
							} else {
								row(c).Gap(0).Children(func() { s.tool(c, item, "large") })
							}
						}
					})
					ui.Text(c, g.Label).NoWrap().FontSize(10).TextColor(t.TextMuted)
				})
			}
		})
	})
	line(c)
}
func (s *nativeWorkspace) view(c *ui.Context) {
	workspaceTheme(c)
	root := ui.Column(c).Fill()
	if !c.Vibrancy() || s.blurDisabled {
		root.Background(c.Theme().Background)
	}
	root.Children(func() {
		s.titleBar(c)
		if s.ready.Load() {
			s.ribbon(c)
		}
		ui.Row(c).AlignItems(ui.Stretch).Grow(1).MinHeight(0).Children(func() {
			if s.ready.Load() {
				ui.Split(c, &s.width, func() { s.manager(c) }, func() { s.canvas(c) }).SplitLimits(ui.SplitLimits{FirstMin: 245, FirstMax: 520, SecondMin: 280}).Grow(1).MinWidth(0)
				s.tasks(c)
			} else {
				s.canvas(c)
			}
		})
		if s.ready.Load() {
			s.status(c)
		}
	})
	s.modals(c)
}
