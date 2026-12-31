package main

import (
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func commands(pairs ...string) []commandSpec {
	items := []commandSpec{}
	for i := 0; i < len(pairs); i += 2 {
		items = append(items, commandSpec{ID: pairs[i], Label: pairs[i+1]})
	}
	return items
}

var orientations = commands("view:iso", "等轴测", "view:front", "前视", "view:back", "后视", "view:top", "上视", "view:bottom", "下视", "view:left", "左视", "view:right", "右视", "view:normalTo", "正视于")
var styles = commands("style:shadedEdges", "带边线上色", "style:shaded", "上色", "style:hlv", "消除隐藏线", "style:hidden", "隐藏线可见", "style:wire", "线架图")
var visibilityItems = commands("vis:planes", "基准面", "vis:origin", "原点", "vis:sketches", "草图", "vis:dimensions", "尺寸", "vis:relations", "几何关系")
var appearances = commands("evaluate:material", "材质与渲染…", "appearance:steel", "钢灰色", "appearance:aluminum", "铝白色", "appearance:brass", "黄铜色", "appearance:blue", "蓝色", "appearance:orange", "橙色")
var scenes = commands("scene:studio", "工作室", "scene:plain", "纯色", "scene:dark", "深色", "scene:blueprint", "蓝图")

func (s *nativeWorkspace) canvas() {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		canvas := ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Overflow(style.Clip))
		s.canvasBox = canvas
		canvas.Children(func() {
			// Keep one WebView mounted across document, layout and catalog changes.
			ui.DynamicOn(s.canvasView.Get, func(web *mygo.WebView) {
				if web != nil {
					ui.WebView(web).Style(style.Width(style.Fill), style.Height(style.Fill))
				}
			})
			s.managerToggle()
			ui.Dynamic(func() {
				st := s.state.Get()
				if len(st.Filters) > 0 {
					row().Style(style.Position(style.Absolute), style.Bottom(50), style.Left(10), style.MaxWidth(style.Percent(95)), style.Wrap(true), style.Padding(6), style.Radius(6), style.Background(style.Palette.Background)).Children(func() {
						for _, it := range st.Filters {
							ui.Checkbox(ui.NewSignal(it.Selected), tr(it.Label)).OnChange(func() { s.send("filter", it.ID, nil) })
						}
						ui.Button(tr("清除")).OnClick(func() {
							s.send("filter", "", nil)
						})
					})
				}
				if st.DocType != "drawing" && !s.toolsHidden.Get() {
					s.catalog.Get()
					s.headsUp(canvas)
				}
			})
			ui.Dynamic(func() {
				s.catalog.Get()
				if g := s.gesture.Get(); len(g.Sectors) == 4 {

					ui.Box().Style(style.Position(style.Absolute), style.Left(g.X-75), style.Top(g.Y-75), style.Width(150), style.Height(150), style.Radius(75), style.Background(style.Palette.Background.Alpha(.91)), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).PassThrough(true).Children(func() {
						for i, a := range g.Sectors {

							cell := ui.Column().Style(style.Position(style.Absolute), style.Left([]float32{48, 94, 48, 2}[i]), style.Top([]float32{7, 54, 101, 54}[i]), style.Width(54), style.Height(42), style.Align(style.Center), style.Justify(style.Center), style.Radius(8))
							if i == g.Active {

								cell.Style(style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText))
							}
							cell.Children(func() { s.icon(a.Icon, 19); ui.Text(tr(a.Label)).Style(style.NoWrap(true), style.FontSize(10)) })
						}
					})
				}
			})
			ui.Dynamic(func() {
				if toolbar := s.toolbar.Get(); len(toolbar) > 0 {
					row().Style(style.Position(style.Absolute), style.Bottom(12), style.Right(12), style.MaxWidth(style.Percent(95)), style.Wrap(true), style.Background(style.Palette.Background), style.Radius(7), style.Padding(4)).Children(func() {
						for _, a := range toolbar {
							ui.Button(tr(a.Label)).OnClick(func() {
								s.send("toolbar", a.ID, nil)
								s.toolbar.Set(nil)
							})
						}
						ui.Button("×").OnClick(func() {
							s.toolbar.Set(nil)
						})
					})
				}
			})
			ui.Dynamic(func() {
				if info := s.progress.fallback.Get(); info != nil {
					ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Bottom(0),
						style.Align(style.Center), style.Justify(style.Center), style.Background(style.RGBA(12, 20, 32, .14))).Children(func() {
						ui.Column().Style(style.Width(320), style.MaxWidth(style.Percent(90)), style.Radius(10), style.Background(style.Palette.Background), style.Padding(18, 20), style.Gap(10)).Children(func() {
							ui.Text(info.Operation)
							ui.ProgressBar(-1.0).Label(info.Operation).Style(style.Width(style.Fill))
							ui.Text(info.detail()).Style(style.TextColor(style.Palette.TextMuted), style.FontSize(12))
							if info.cancel != nil {
								ui.Button(tr("取消")).OnClick(info.cancel.request)
							}
						})
					})
					return
				}
				if msg := s.notice.Get(); msg != "" {
					ui.Text(msg).Style(style.Position(style.Absolute), style.Bottom(54), style.Left(16), style.MaxWidth(style.Percent(85)), style.Padding(10), style.Radius(7), style.Background(style.Palette.Background))
				}
			})
		})
		ui.Dynamic(func() {
			st := s.state.Get()
			if st.DocType == "drawing" {
				row().Style(style.Padding(4)).Children(func() {
					for _, sheet := range st.Sheets {
						b := ui.Button(sheet.Label)
						if sheet.Selected {
							b.Style(style.Background(style.Palette.SurfacePressed))
						}
						b.OnClick(func() {
							s.send("sheet", sheet.ID, nil)
						})
					}
					ui.Button("＋").OnClick(func() {
						s.send("sheet", "", nil)
					})
				})
			}
		})
	})
}
func floating() ui.Element {
	return row().Style(style.Position(style.Absolute), style.Gap(1), style.Padding(1, 3), style.Radius(3), style.Background(style.Palette.Background.Alpha(.95)), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
}

// D uses WebView client coordinates. They are already in the same logical
// units as the canvas, including on monitors with fractional display scales.
// Anchor the short side to the cursor so the bar grows into the available
// half of the canvas, without needing the text width before layout.
func placeCanvasBar(bar, canvas ui.Element, at *canvasPoint, right bool) {
	b := canvas.Bounds()
	if at == nil || b.W < 160 || b.H < 80 {
		if right {
			bar.Style(style.Right(8), style.Top(38))
		} else {
			bar.Style(style.Left(8), style.Top(38), style.MaxWidth(style.Percent(65)))
		}
		return
	}
	y := at.Y + 12
	if y+38 > b.H {
		y = at.Y - 44
	}
	bar.Style(style.Top(max(float32(38), min(b.H-36, y))))
	x := max(float32(0), min(b.W, at.X))
	if x > b.W/2 {
		bar.Style(style.Right(b.W-x+12), style.MaxWidth(x-18))
	} else {
		bar.Style(style.Left(x+12), style.MaxWidth(b.W-x-18))
	}
}

// Property managers can also expose preview, diagnose and calculate actions.
// A red cross must never run an adjacent action by its index.
func confirmationActions(actions []commandSpec) (commandSpec, commandSpec, bool) {
	find := func(ids ...string) commandSpec {
		for _, id := range ids {
			for _, a := range actions {
				if a.ID == id {
					return a
				}
			}
		}
		return commandSpec{}
	}
	accept := find("finish", "ok", "acceptEditor", "commitAndClose", "commit", "mirrorConfirm")
	cancel := find("cancel", "dismiss", "mirrorCancel")
	return accept, cancel, accept.ID != "" && cancel.ID != ""
}

func (s *nativeWorkspace) headsUp(canvas ui.Element) {
	st := s.state.Get()
	if len(st.Breadcrumbs) > 1 {
		bar := floating().Style(style.Height(28), style.Gap(2), style.Overflow(style.Clip))
		placeCanvasBar(bar, canvas, st.BreadcrumbAt, false)
		bar.Children(func() {
			for i, it := range st.Breadcrumbs {
				if i > 0 {
					ui.Text("›").Style(style.TextColor(style.Palette.TextMuted))
				}
				b := flat(it.Label).Style(style.Height(24), style.MinWidth(0), style.Padding(0, 4), style.Overflow(style.Clip))
				b.OnClick(func() { s.send("breadcrumb", it.ID, it.Kind) })
				b.Children(func() {
					row().Style(style.Gap(3), style.MinWidth(0)).Children(func() {
						s.icon(it.Icon, 14)
						label := ui.Text(it.Label).Style(style.NoWrap(true), style.MinWidth(0), style.FontSize(11), style.Overflow(style.Clip))
						if i == len(st.Breadcrumbs)-1 {
							label.Style(style.TextColor(style.Palette.Accent))
						}
					})
				})
			}
		})
	} else if st.Selection != "" {
		floating().Style(style.Left(8), style.Top(38), style.Height(26), style.MaxWidth(style.Percent(65)), style.Padding(0, 9), style.Gap(7), style.Overflow(style.Clip)).Children(func() {
			s.icon("logo", 15)
			ui.Text(st.Title).Style(style.NoWrap(true), style.FontSize(11))
			ui.Text("›").Style(style.TextColor(style.Palette.TextMuted))
			ui.Text(st.Selection).Style(style.NoWrap(true), style.FontSize(11), style.TextColor(style.Palette.Accent))
		})
	}
	// Position relative to the actual canvas (splitter, task pane and
	// render studio all affect its width). Keep the sides clickable.
	ui.Box().Style(style.Position(style.Absolute), style.Top(4), style.Left(0), style.Right(0), style.Align(style.Center), style.Justify(style.Center)).PassThrough(true).Children(func() {
		row().Style(style.Height(28), style.Gap(0), style.Padding(1, 3), style.Background(style.Palette.Background.Alpha(.93)), style.BorderColor(style.Palette.Border), style.BorderWidth(1), style.Radius(3)).Children(func() {
			for _, a := range []commandSpec{{ID: "view:fit", Label: "适合窗口", Icon: "viewFit"}, {ID: "view:zoomArea", Label: "区域放大", Icon: "zoomArea"}, {ID: "view:prev", Label: "上一视图", Icon: "prevView"}, {ID: "view:section", Label: "剖面视图", Icon: "section"}} {
				s.tool(a, "icon")
			}
			for i, group := range []struct {
				icon, label string
				items       []commandSpec
			}{{"viewOrient", "视图定向", nil}, {st.Style, "显示样式", styles}, {"hideShow", "隐藏或显示", visibilityItems}, {"appearance", "外观", appearances}, {"scene", "应用布景", scenes}} {
				if i == 0 || i == 3 {
					separator(16)
				}
				button := flat(tr(group.label)).Style(style.Width(32), style.Height(24))
				if i == 0 {
					button.OnClick(func() {
						anchor, area := button.Bounds(), canvas.Bounds()
						s.send("command", "view:orient", map[string]float32{
							"fromRight": area.X + area.W - anchor.X,
							"top":       anchor.Y + anchor.H - area.Y + 6,
						})
					})
				} else {
					button.PopoverMenuButton(s.menuItems(group.items))
				}
				button.Children(func() {
					row().Style(style.Gap(2)).Children(func() {
						s.icon(group.icon, 16)
						ui.Text("▾").Style(style.FontSize(8), style.TextColor(style.Palette.TextMuted))
					})
				})
			}
		})
	})
	if accept, cancel, ok := confirmationActions(st.Actions); ok {
		bar := floating()
		placeCanvasBar(bar, canvas, st.ConfirmAt, true)
		bar.Children(func() {
			button := func(a commandSpec, icon string) {
				flat(tr(a.Label)).Style(style.Width(28), style.Height(25)).Children(func() { s.icon(icon, 20) }).OnClick(func() {
					s.send("action", a.ID, nil)
				})
			}
			icon := "done"
			if accept.ID == "finish" {
				icon = "exitSketch"
			}
			button(accept, icon)
			button(cancel, "cancel")
		})
	}
	if st.View != "" {
		ui.Text("*"+tr(strings.TrimPrefix(st.View, "*"))).Style(style.Position(style.Absolute), style.Bottom(12), style.Left(92), style.FontSize(10.5), style.Padding(4, 7), style.Radius(5), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
	}
}
func (s *nativeWorkspace) status() {
	line()
	row().Style(style.Height(24), style.Padding(0, 10), style.Gap(9), style.FontSize(10.5)).Children(func() {
		ui.Text(func() string {
			return tr("正在编辑 ") + tr(map[string]string{"part": "零件", "assembly": "装配体", "drawing": "工程图"}[s.state.Get().DocType])
		}).Style(style.NoWrap(true))
		separator(22)
		ui.Text(func() string {
			if tool := s.state.Get().Tool; tool != "" {
				return tool
			}
			return tr("未编辑草图")
		}).Style(style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
		separator(22)
		flat(tr("重建")).Children(func() {
			row().Style(style.Gap(3)).Children(func() { s.icon("rebuild", 13); ui.Text(tr("重建")).Style(style.TextColor(style.Palette.Success)) })
		}).OnClick(func() {
			s.run("rebuild")
		})
		ui.Spacer()
		ui.Text(func() string { return tr(s.state.Get().Status) }).Style(style.NoWrap(true), style.MinWidth(0), style.MaxWidth(style.Percent(36)), style.Overflow(style.Clip), style.TextColor(style.Palette.TextMuted))
		ui.Text(s.coords).Style(style.NoWrap(true))
		separator(22)
		flat(tr("单位制")).Style(style.Height(22), style.Padding(0, 4)).PopoverMenuButton(func(m *ui.Menu) {
			for i, id := range []string{"MMGS", "CGS", "MKS", "IPS"} {
				m.Item(id + "  ·  " + tr([]string{"毫米、克、秒", "厘米、克、秒", "米、千克、秒", "英寸、磅、秒"}[i])).Checked(s.state.Peek().Units == id).OnClick(func() {
					s.send("units", id, nil)
				})
			}
		}).Children(func() {
			ui.Text(func() string { return s.state.Get().Units + " ▾" }).Style(style.TextColor(style.Palette.TextMuted))
		})
	})
}
func (s *nativeWorkspace) tasks(docType, sidePlane string) {
	task := s.task.Get()
	labels := []string{"设计库", "文件", "视图", "外观", "属性", "帮助"}
	icons := []string{"library", "explorer", "palette", "appearance", "properties", "help"}
	if task != "" {
		ui.Box().Style(style.Width(1), style.Background(style.Palette.Border))
		ui.Column().Style(style.Width(255), style.Background(style.Palette.Surface)).Children(func() {
			row().Style(style.Height(36), style.Background(style.Palette.Background), style.Padding(0, 9)).Children(func() {
				title := tr(task)
				if title == "设计库" {
					title += " (Design Library)"
				}
				ui.Text(title).Style(style.FontWeight(600))
				ui.Spacer()
				flat(tr("关闭")).Style(style.Width(24), style.Height(23)).Children(func() { ui.Text("×").Style(style.FontSize(14)) }).OnClick(func() {
					s.task.Set("")
				})
			})
			line()
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(9)).Children(func() {
				ui.Column().Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Padding(8), style.Radius(7), style.Gap(6)).Children(func() {
					var actions []commandSpec
					switch task {
					case "设计库":
						ui.Text(tr("快速建模起手式")).Style(style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
						side := "在右视基准面建草图"
						if sidePlane == "Left" {
							side = "在左视基准面建草图"
						}
						actions = commands("sketch:Front", "在前视基准面建草图", "sketch:Top", "在上视基准面建草图", "sketch:"+sidePlane, side)
						if docType == "assembly" {
							actions = commands("asm:insert", "插入零部件", "asm:toolbox", "标准件库")
						} else if docType == "drawing" {
							actions = commands("drw:modelView", "模型视图", "drw:standard3", "标准三视图")
						}
					case "文件":
						actions = commands("newDialog", "新建", "open", "打开", "openAssemblyWithReferences", "打开装配体并定位引用…", "openSolidWorksHistory", "重建 SOLIDWORKS 特征或配合…", "save", "保存", "saveAs", "另存为")
						if docType == "assembly" || docType == "drawing" {
							actions = append(actions, commands("findReferences", "查找参考…")...)
						}
						if docType == "assembly" {
							actions = append(actions, commands("inferFeatures", "从缓存网格推断特征…")...)
						}
					case "视图":
						actions = orientations
					case "外观":
						actions = append(slices.Clone(appearances), scenes...)
					case "属性":
						ui.Text(func() string { return s.state.Get().Title })
						ui.Text(func() string { return tr(s.state.Get().Status) })
					case "帮助":
						ui.Text(tr("拖动中键旋转，按住 Ctrl 平移，按住 Shift 缩放。按 F 适合窗口，按空格切换视图。"))
						ui.Text(tr("按 D 将选择路径或确认角移至指针旁，再按一次复位。"))
						ui.Text(tr("F9 切换设计树，F10 切换工具栏，F11 切换全屏。全屏时将指针移至顶部可打开菜单。"))
					}
					for _, a := range actions {
						b := ui.ButtonBase().Label(tr(a.Label)).Style(style.Height(30), style.Padding(0, 8), style.Justify(style.Start), style.Radius(5), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Background))
						b.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
						if a.ID == "openAssemblyWithReferences" || a.ID == "openSolidWorksHistory" || a.ID == "evaluate:material" || a.ID == "inferFeatures" {
							b.Disabled(func() bool { return s.state.Get().Disabled[a.ID] != "" })
						}
						b.Children(func() {
							row().Children(func() {
								s.icon(map[string]string{"设计库": "sketch", "视图": "viewOrient", "文件": "folder", "外观": "appearance"}[task], 15)
								ui.Text(tr(a.Label)).Style(style.NoWrap(true), style.FontSize(11))
							})
						})
						b.OnClick(func() {
							s.run(a.ID)
						})
					}
				})
			})
		})
	}
	ui.Box().Style(style.Width(1), style.Background(style.Palette.Border))
	ui.Column().Style(style.Width(30), style.Padding(5, 0)).Children(func() {
		for i, name := range labels {
			b := flat(tr(name)).Style(style.Width(30), style.Height(32), style.Radius(0))
			if task == name {
				b.Style(style.Background(style.Palette.Accent.Alpha(.16)))
			}
			b.Children(func() {
				s.icon(icons[i], 17)
				if task == name {
					ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Left(0), style.Width(2), style.Background(style.Palette.Accent))
				}
			})
			b.OnClick(func() {
				if s.task.Peek() == name {
					s.task.Set("")
				} else {
					s.task.Set(name)
				}
			})
		}
	})
}
func (s *nativeWorkspace) actionList(items []commandSpec) {
	for _, a := range items {
		ui.Button(tr(a.Label)).OnClick(func() {
			s.run(a.ID)
		})
	}
}

// The platform counts clicks on the same mounted element. Selection and
// label changes between presses must not change a row's identity.
type treeKey struct {
	doc, kind, id, parent string
	expandable            bool
}

// The same sketch can be used by several features. Each row needs a
// stable mounted identity, while selection and editing use the CAD ID.
func (it treeItem) key(doc string) treeKey {
	return treeKey{doc, it.Kind, it.ID, it.Parent, it.Expandable}
}

func (s *nativeWorkspace) featureTree() {
	rows := historyRows{}
	items := ui.NewMemoFunc(func() map[treeKey]treeItem {
		st := s.state.Get()
		byID := make(map[treeKey]treeItem, len(st.Tree))
		for _, item := range st.Tree {
			byID[item.key(st.DocID)] = item
		}
		return byID
	}, maps.Equal[map[treeKey]treeItem, map[treeKey]treeItem])
	// Folders are display-only. Their children keep the original CAD IDs
	// and event handlers, including when a filter reveals a collapsed row.
	folders := map[string]string{"body": "实体", "surface": "曲面实体", "mate": "配合"}
	opened := make(map[string]*ui.Signal[bool], len(folders))
	for kind := range folders {
		opened[kind] = ui.NewSignal(false)
	}
	expanded := ui.NewSignalFunc(map[string]bool{}, maps.Equal[map[string]bool, map[string]bool])
	ui.Watch(func() string { return s.state.Get().DocID }, func(_, _ string) {
		expanded.Set(map[string]bool{})
		for _, open := range opened {
			open.Set(false)
		}
	})
	ui.For(func() []treeKey {
		st := s.state.Get()
		filter := strings.ToLower(strings.TrimSpace(s.filter.Get()))
		keys := make([]treeKey, 0, len(st.Tree)+1)
		var folder string
		var matchingParents map[string]bool
		if filter != "" {
			matchingParents = map[string]bool{}
			for _, item := range st.Tree {
				if item.Parent != "" && strings.Contains(strings.ToLower(item.Label), filter) {
					matchingParents[item.Parent] = true
				}
			}
		}
		for _, item := range st.Tree {
			if filter != "" {
				if !(item.Expandable && matchingParents[item.ID]) && !strings.Contains(strings.ToLower(item.Label), filter) {
					continue
				}
			} else if item.Parent != "" && !expanded.Get()[item.Parent] {
				continue
			}
			if open := opened[item.Kind]; open != nil && filter == "" {
				if item.Kind != folder {
					folder = item.Kind
					keys = append(keys, treeKey{doc: st.DocID, kind: "folder", id: folder})
				}
				if !open.Get() {
					continue
				}
			}
			keys = append(keys, item.key(st.DocID))
		}
		if filter == "" && st.DocType == "part" {
			return withRollbackBar(keys, st.RollbackAfter)
		}
		return keys
	}, func(k treeKey) treeKey { return k }, func(k treeKey) {
		if k.kind == "rollback" {
			s.rollbackBar(rows)
			return
		}
		if k.kind == "folder" {
			open := opened[k.id]
			title := folders[k.id]
			label := func() string {
				count := 0
				for _, item := range s.state.Get().Tree {
					if item.Kind == k.id {
						count++
					}
				}
				return fmt.Sprintf("%s(%d)", tr(title), count)
			}
			ui.ButtonBase().Label(label).Style(style.Justify(style.Start), style.Height(21), style.Padding(0, 4),
				style.Hover(style.Background(style.Palette.SurfaceHover))).Children(func() {
				row().Style(style.Gap(4)).Children(func() {
					ui.Text(func() string {
						if open.Get() {
							return "▾"
						}
						return "▸"
					}).Style(style.Width(14), style.TextColor(style.Palette.TextMuted))
					s.icon("folder", 16)
					ui.Text(label).Style(style.FontSize(12), style.NoWrap(true))
				})
			}).OnClick(func() { open.Set(!open.Peek()) })
			return
		}
		indent := float32(22)
		if k.kind == "part" {
			indent = 5
		} else if opened[k.kind] != nil || k.parent != "" {
			indent = 39
		}
		label := func() string { return items.Get()[k].Label }
		render := func(indent float32) {
			b := ui.ButtonBase().Label(label).Tooltip(label).Selected(func() bool { return items.Get()[k].Selected }).
				Style(style.Justify(style.Start), style.Radius(0), style.Height(21), style.Padding(0, 4, 0, indent),
					style.Hover(style.Background(style.Palette.SurfaceHover)), style.Checked(style.Background(style.Palette.Accent.Alpha(.22))))
			if k.kind == "feature" || k.parent != "" {
				rows[k] = b
				ui.OnCleanup(func() { delete(rows, k) })
			}
			if k.expandable {
				b.Style(style.Grow(1), style.MinWidth(0))
			}
			b.Children(func() {
				row().Style(style.Gap(4)).Children(func() {
					ui.DynamicOn(func() string { return items.Get()[k].Icon }, func(icon string) {
						ui.DynamicOn(s.catalog.Get, func(_ *commandCatalog) { s.icon(icon, 16) })
					})
					ui.DynamicOn(func() bool { return items.Get()[k].Muted }, func(muted bool) {
						text := ui.Text(label).Style(style.FontSize(12), style.NoWrap(true), style.MinWidth(0), style.Overflow(style.Clip))
						if muted {
							text.Style(style.TextColor(style.Palette.TextMuted))
						}
					})
				})
			})
			var press ui.PointerEvent
			b.OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind != ui.PointerPress {
					return
				}
				if ev.Button == 0 {
					press = ev
				}
				if ev.Button == 1 {
					r := b.Bounds()
					s.send("context", k.id, map[string]any{"type": k.kind, "y": r.Y + r.H/2 - s.canvasBox.Bounds().Y})
				}
			}).OnClick(func() {
				switch {
				case press.Clicks == 2:
					s.send("activate", k.id, k.kind)
				case press.Mods&(ui.Ctrl|ui.Super|ui.Shift) != 0:
					s.send("add", k.id, k.kind)
				default:
					s.send("select", k.id, k.kind)
				}
				press = ui.PointerEvent{}
			})
		}
		if !k.expandable {
			render(indent)
			return
		}
		row().Style(style.Height(21), style.Width(style.Fill), style.Gap(0)).Children(func() {
			// Keep the disclosure separate from the feature's double-click
			// target. Filtered results expose their parent automatically.
			ui.Box().Style(style.Width(22), style.Height(21)).Children(func() {
				ui.Show(func() bool { return strings.TrimSpace(s.filter.Get()) == "" }, func() {
					disclosure := func() string {
						if expanded.Get()[k.id] {
							return tr("折叠") + " " + label()
						}
						return tr("展开") + " " + label()
					}
					flat("").Label(disclosure).Tooltip(disclosure).Style(style.Width(22), style.Height(21), style.Padding(0)).Children(func() {
						ui.Text(func() string {
							if expanded.Get()[k.id] {
								return "▾"
							}
							return "▸"
						}).Style(style.TextColor(style.Palette.TextMuted))
					}).OnClick(func() {
						next := maps.Clone(expanded.Peek())
						if next[k.id] {
							delete(next, k.id)
						} else {
							next[k.id] = true
						}
						expanded.Set(next)
					})
				})
			})
			render(0)
		})
	})
}

func (s *nativeWorkspace) manager() {
	keys := []string{"tree", "props", "config", "dimxpert", "display"}
	index := ui.NewSignal(0)
	ui.Watch(func() string { return s.state.Get().Manager }, func(key, _ string) { index.Set(max(0, slices.Index(keys, key))) })
	selectManager := func() { s.send("manager", keys[index.Peek()], nil) }
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		parts := ui.TabsBase(index)
		parts.List.Style(style.Height(26), style.Gap(0), style.Background(style.Palette.Surface)).OnChange(selectManager).Children(func() {
			for i, icon := range []string{"treeMgr", "propMgr", "config", "dimxpert", "displayMgr"} {
				name := []string{"特征设计树", "属性管理器", "配置", "尺寸", "显示管理器"}[i]

				parts.Tab().Label(tr(name)).Tooltip(tr(name)).Style(style.Width(34), style.Height(26), style.Align(style.Center), style.Justify(style.Center), style.Hover(style.Background(style.Palette.SurfaceHover)), style.Checked(style.Background(style.Palette.Background))).Children(func() {
					ui.DynamicOn(s.catalog.Get, func(_ *commandCatalog) { s.icon(icon, 19) })
					ui.Show(func() bool { return i == index.Get() }, func() {
						ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(2), style.Background(style.Palette.Accent))
					})
				})
				separator(26)
			}
			ui.Spacer()
			flat(tr("显示状态")).Style(style.Width(22), style.Height(26)).Children(func() { ui.Text("›").Style(style.TextColor(style.Palette.TextMuted), style.FontSize(15)) }).OnClick(func() {
				index.Set(4)
				selectManager()
			})
		})
		line()
		ui.Show(func() bool { return index.Get() == 0 }, func() {
			row().Style(style.Padding(3, 4), style.Gap(3)).Children(func() {
				s.icon("treeFilter", 17)
				ui.TextInput(s.filter).Placeholder(tr("过滤特征树…")).Style(style.Height(23), style.Grow(1), style.MinWidth(0), style.Radius(1))
				ui.Show(func() bool { return s.filter.Get() != "" }, func() {
					flat(tr("清除")).Style(style.Width(21), style.Height(21)).Children(func() { s.icon("cancel", 14) }).OnClick(func() { s.filter.Set("") })
				})
			})
			line()
		})
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.DynamicOn(index.Get, func(index int) {
				body := ui.Column().Style(style.Padding(9), style.Gap(9))
				if index == 0 {
					body.Style(style.Padding(0), style.Gap(0))
				}
				body.Children(func() {
					switch index {
					case 0:
						s.featureTree()
						ui.Show(func() bool {
							st := s.state.Get()
							return st.DocType == "part" && len(st.Tree) <= 7 && s.filter.Get() == ""
						}, func() {
							ui.Text(tr("双击或右键基准面创建草图，绘制闭合轮廓后使用拉伸或旋转生成实体。")).Style(style.Padding(8, 12), style.FontSize(11), style.LineHeight(1.45), style.TextColor(style.Palette.TextMuted))
						})
					case 2:
						ui.Dynamic(func() {
							st := s.state.Get()
							ui.Text(tr("配置")).Style(style.FontWeight(style.Bold))
							for _, cfg := range st.Configs {
								b := ui.Button(cfg.Label)
								if cfg.Selected {
									b.Style(style.Background(style.Palette.SurfacePressed))
								}
								b.Disabled(func() bool { return st.ConfigLocked || cfg.Selected })
								b.OnClick(func() { s.sendConfiguration(st, "config", cfg.ID) })
							}
							if len(st.Configs) == 0 {
								ui.Text(tr("当前文档没有可切换的配置"))
								return
							}
							if st.DocType != "part" {
								return
							}
							for _, item := range configCommands {
								if item.ID == "import_csv" {
									ui.Text(tr("设计表")).Style(style.FontWeight(style.Bold))
								}
								b := ui.Button(tr(item.Label))
								b.Disabled(func() bool { return st.ConfigLocked || item.ID == "delete" && len(st.Configs) < 2 })
								b.OnClick(func() { s.sendConfiguration(st, "design", item.ID) })
							}
						})
					case 3:
						ui.Dynamic(func() {
							st := s.state.Get()
							ui.Text(tr("模型与草图尺寸")).Style(style.FontWeight(style.Bold))
							for _, dim := range st.Dimensions {
								ui.Button(dim.Label).OnClick(func() {
									s.send("dimension", dim.ID, dim.Kind)
								})
							}
							if len(st.Dimensions) == 0 {
								ui.Text(tr("当前没有尺寸"))
							}
						})
					case 4:
						s.actionList(visibilityItems)
						s.actionList(styles)
					default:
						type panelKey struct{ Doc, Panel, Editor string }
						ui.DynamicOn(func() panelKey { st := s.state.Get(); return panelKey{st.DocID, st.Panel, st.EditorID} }, func(_ panelKey) { s.properties() })
					}
				})
			})
		})
	})
}

// Keep the document and revision that were visible when these controls were
// built. A delayed click must never operate on a newly selected part.
func (s *nativeWorkspace) sendConfiguration(st *workspaceState, kind, id string) {
	if st == nil || st.ConfigLocked || st.DocType != "part" || len(st.Configs) == 0 {
		return
	}
	if current := s.state.Peek(); current.ConfigLocked || current.DocID != st.DocID || current.Revision != st.Revision {
		return
	}
	switch kind {
	case "config":
		if !slices.ContainsFunc(st.Configs, func(row treeItem) bool { return row.ID == id && !row.Selected }) {
			return
		}
	case "design":
		if id == "delete" && len(st.Configs) < 2 || !slices.ContainsFunc(configCommands, func(c commandSpec) bool { return c.ID == id }) {
			return
		}
	default:
		return
	}
	s.send(kind, id, map[string]any{"docID": st.DocID, "revision": st.Revision})
}

var configCommands = commands("set", "编辑配置与方程…", "create", "添加配置…", "delete", "删除活动配置…", "import_csv", "编辑或导入…", "export_csv", "导出 CSV…")

var fieldLabels = map[string]string{
	"planeMethod":        "定义方式",
	"planeBase":          "第一参考",
	"planeSecond":        "第二参考",
	"planeAxis":          "旋转轴",
	"planePoint1":        "参考点 1",
	"planePoint2":        "参考点 2",
	"planePoint3":        "参考点 3",
	"planeAngle":         "角度 (°)",
	"planeOffset":        "偏移距离",
	"planeCount":         "创建平面数",
	"planeAx":            "第一点 X",
	"planeAy":            "第一点 Y",
	"planeAz":            "第一点 Z",
	"planeBx":            "第二点 X",
	"planeBy":            "第二点 Y",
	"planeBz":            "第二点 Z",
	"planeCx":            "第三点 X",
	"planeCy":            "第三点 Y",
	"planeCz":            "第三点 Z",
	"planeNx":            "法向量 X",
	"planeNy":            "法向量 Y",
	"planeNz":            "法向量 Z",
	"axisMethod":         "定义方式",
	"axisVertex":         "拾取顶点",
	"axisPoint1":         "原点",
	"axisPoint2":         "方向点",
	"axisPlane1":         "基准面",
	"axisPlane2":         "第二参考",
	"axisEdge":           "实体边线",
	"axisOx":             "原点 X",
	"axisOy":             "原点 Y",
	"axisOz":             "原点 Z",
	"axisDx":             "方向 X",
	"axisDy":             "方向 Y",
	"axisDz":             "方向 Z",
	"backgroundMode":     "参考底图",
	"sheet":              "钣金参数",
	"plastic":            "塑料件尺寸 (mm)",
	"plasticSupport":     "支撑面",
	"pointPlacement":     "点选定位",
	"nominalWall":        "名义壁厚",
	"width":              "宽度",
	"bore":               "底孔直径",
	"bossRibs":           "径向支撑筋",
	"ribCount":           "支撑筋数",
	"ribLength":          "筋伸出长度",
	"ribThickness":       "支撑筋厚",
	"hookHeight":         "钩端高度",
	"hookDepth":          "扣合量",
	"leadAngle":          "导入角 (°)",
	"cornerRadius":       "外圆角",
	"clearance":          "单侧间隙",
	"x":                  "局部 X",
	"y":                  "局部 Y",
	"rotation":           "旋转角 (°)",
	"wall":               "壁厚规则 (mm)",
	"minimum":            "厚度下限",
	"maximum":            "厚度上限",
	"samples":            "采样点数",
	"wholeBody":          "检查整个实体",
	"weldLeg":            "焊脚 (mm)",
	"weldMode":           "尺寸方式",
	"weldLeg2":           "第二焊脚 (mm)",
	"weldThroat":         "喉厚 (mm)",
	"weldEndOffset":      "末端偏移 (mm)",
	"weldLength":         "焊段长度 (mm)",
	"weldPitch":          "节距 (mm)",
	"weldOffset":         "起始偏移 (mm)",
	"support1":           "支撑面 1",
	"support2":           "支撑面 2",
	"gussetProfile":      "角撑板轮廓",
	"gussetThickness":    "角撑板厚度",
	"thicknessSide":      "厚度方向",
	"location":           "放置点",
	"locationOffset":     "位置偏移",
	"profileType":        "型材类型",
	"profileSize":        "型材规格",
	"cornerTreatment":    "边角处理",
	"weldGap":            "焊缝间隙",
	"locateOffsetX":      "偏移 X",
	"locateOffsetY":      "偏移 Y",
	"mirrorAxis":         "镜像轴",
	"mirrorProfile":      "镜像轮廓",
	"rotationDeg":        "旋转角 (°)",
	"toolKind":           "边界类型",
	"toolPlane":          "剪裁基准面",
	"trimType":           "剪裁方式",
	"targetBodyIds":      "目标构件",
	"toolBodyIds":        "边界构件",
	"allowExtension":     "允许延伸",
	"capBodyIdx":         "管端构件",
	"capEnd":             "封盖端",
	"capThickness":       "端盖厚度",
	"capDirection":       "厚度方向",
	"useThicknessRatio":  "按厚度比例",
	"thicknessRatio":     "厚度比例",
	"insetOffset":        "向内偏置",
	"cornerTreatmentCap": "边角处理",
	"cornerSize":         "边角尺寸",
	"sheetForm":          "成形参数",
	"sheetAdditional":    "同时折弯",
	"near":               "近边", "far": "远边", "start": "起边", "end": "末边",
	"sideFlanges":         "横向法兰",
	"panelKey":            "直段标识",
	"lengths":             "直段长度",
	"angles":              "折弯角",
	"insideRadius":        "内半径",
	"fixedPanel":          "固定直段",
	"kFactor":             "K 因子",
	"miterAngle":          "斜接角",
	"edge":                "自由边",
	"segment":             "直段编号",
	"length":              "长度",
	"at":                  "中心位置",
	"gap":                 "间隙",
	"side":                "裁剪侧",
	"endCuts":             "边线裁剪",
	"bendDetails":         "折弯明细",
	"bendRules":           "补偿方式",
	"taperAngleDeg":       "锥度角 (°)",
	"taperOutward":        "向外倾斜",
	"helixMode":           "定义方式",
	"pitch":               "螺距",
	"height":              "高度",
	"revolutions":         "圈数",
	"startAngleDeg":       "起始角 (°)",
	"projMode":            "投影方式",
	"flip":                "反向",
	"base":                "参考基准面",
	"construction":        "构造几何线",
	"slotWidth":           "槽宽",
	"slotFixedWidth":      "固定槽宽",
	"polygonSides":        "多边形边数",
	"polygonInscribed":    "内切圆",
	"offsetDistance":      "偏移距离",
	"offsetBidirectional": "双向偏移",
	"filletRadius":        "圆角半径",
	"chamferDistance":     "倒角距离",
	"chamferEqual":        "等距倒角",
	"chamferSecond":       "第二距离",
	"sourceDocId":         "源文档",
	"includeIso":          "包含等轴测",
	"viewId":              "视图",
	"filter":              "筛选",
	"kind":                "类型",
	"refs":                "参考对象",
	"materialId":          "材质",
	"materialBody":        "应用范围",
	"direction":           "方向",
	"limits":              "公差",
	"shaftA":              "输入轴 A",
	"shaftB":              "从动件 B",
	"diameterA":           "节径 A",
	"diameterB":           "节径 B",
	"teethA":              "齿数 A",
	"teethB":              "齿数 B",
	"lobes":               "每转周期数",
	"riseDeg":             "推程角",
	"dwellDeg":            "远休止角",
	"returnDeg":           "回程角",
	"phaseDeg":            "初始相位",
	"lift":                "升程",
	"transmission":        "传动参数",
	"camLaw":              "凸轮规律",
	"motorMate":           "驱动配合",
	"motorSide":           "输入端",
	"motorProfile":        "速度曲线",
	"motorRPM":            "峰值 r/min",
	"motorReverse":        "反向旋转",
	"motorDuration":       "时长 (s)",
	"motorFPS":            "采样率 (帧/s)",
	"motorApply":          "应用当前帧的位置",
	"upper":               "上偏差",
	"lower":               "下偏差",
	"precision":           "小数位数",
	"locations":           "标注孔位置",
	"displayStyle":        "显示样式",
	"exploded":            "以爆炸状态显示",
	"showLabel":           "显示视图标签与比例",
	"posX":                "位置 X (mm)",
	"posY":                "位置 Y (mm)",
	"targetViewId":        "目标视图",
	"sectionLabel":        "剖面标签",
	"sectionFlip":         "反转剖视方向",
	"detailLabel":         "局部标签",
	"detailScale":         "放大比例",
	"noteText":            "注释内容",
	"noteFontSize":        "字高 (mm)",
	"title":               "标题",
	"drawingNo":           "图号",
	"partNo":              "零件号",
	"material":            "材料",
	"drawnBy":             "设计",
	"checkedBy":           "审核",
	"date":                "日期",
	"company":             "单位/公司",
	"revision":            "版本",
	"paperSize":           "图幅",
	"orientation":         "方向",
	"scale":               "比例",
	"projectionMethod":    "投影方式",
	"standard":            "标准",
	"titleBlock":          "标题栏",
	"pos":                 "位置",
	"originId":            "原点",
	"xRef":                "X 方向",
	"yRef":                "Y 方向",
	"label":               "标签",
	"spec":                "形位公差",
	"finish":              "表面粗糙度",
	"datums":              "基准",
	"modifier":            "修饰符",
	"removal":             "加工方式",
	"parameter":           "参数",
	"lineInfinite":        "无限长",
	"lineMidpoint":        "中点线",
	"depth":               "深度",
	"depth2":              "第二方向深度",
	"angle":               "角度",
	"angle2":              "第二方向角度",
	"axis":                "旋转轴",
	"reverse":             "反向",
	"midplane":            "中面",
	"both":                "双向",
	"through":             "贯穿",
	"merge":               "合并结果",
	"draft":               "锥度角 (°)",
	"previewVisible":      "显示预览",
	"radius":              "半径",
	"diameter":            "直径",
	"distance":            "距离",
	"distance2":           "第二距离",
	"thickness":           "厚度",
	"count":               "数量",
	"spacing":             "间距",
	"sketchId":            "轮廓草图",
	"pathSketchId":        "路径草图",
	"secondSketchId":      "第二草图",
	"sourceFeature":       "源特征",
	"op":                  "操作",
	"endCondition":        "终止条件",
	"tangentPropagation":  "切线延伸",
	"shellOutward":        "向外抽壳",
	"scaleFactor":         "缩放比例",
	"mirrorPlane":         "镜像基准面",
	"counterbore":         "沉孔直径",
	"counterboreDepth":    "沉孔深度",
	"countersink":         "锥孔直径",
	"countersinkAngle":    "锥孔角度",
	"chamferAngle":        "倒角角度",
	"offset":              "偏移",
	"ccw":                 "逆时针 (CCW)",
	"holeType":            "孔类型",
	"name":                "名称",
	"enabled":             "启用",
	"plane":               "基准面",
	"value":               "数值",
	"activeSlot":          "拾取目标",
}

func (s *nativeWorkspace) properties() {
	ui.Dynamic(func() {
		s.catalog.Get()
		st := s.state.Get()
		if st.Panel == "" {
			ui.Text(tr("选择对象或启动命令以编辑属性。"))
			return
		}
		ui.Text(tr(st.Panel)).Style(style.FontWeight(style.Bold))
		if strings.Contains(st.Panel, "基准面") && len(st.Fields) == 0 {
			for _, a := range st.Tree {
				if a.Kind == "plane" || a.Kind == "refPlane" {
					ui.Button(tr(a.Label)).OnClick(func() {
						s.send("activate", a.ID, a.Kind)
					})
				}
			}
		}
		if len(st.Actions) > 0 {
			// Keep longer actions (edit keyframes, confirm deletion) reachable
			// even in a narrow Linux property manager.
			regular, relations := st.Actions, []commandSpec(nil)
			if i := slices.IndexFunc(st.Actions, func(a commandSpec) bool { return strings.HasPrefix(a.ID, "relation:") }); i >= 0 {
				regular, relations = st.Actions[:i], st.Actions[i:]
			}
			if len(regular) > 0 {
				row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
					for _, a := range regular {
						if a.Label == "确定" || a.Label == "完成" || a.Label == "取消" {
							color := style.Palette.Success
							symbol := "done"
							if a.Label == "取消" {
								color = style.Palette.Danger
								symbol = "cancel"
							}

							b := flat(tr(a.Label)).Style(style.Height(24), style.MinWidth(24), style.Background(color.Alpha(.13)), style.BorderWidth(1), style.BorderColor(color.Alpha(.6)))
							b.Style(style.Hover(style.Background(color.Alpha(.28))))
							b.Children(func() { s.glyph(symbol, tr(a.Label), 17) }).OnClick(func() {
								s.send("action", a.ID, nil)
							})
						} else {
							ui.Button(tr(a.Label)).OnClick(func() { s.send("action", a.ID, nil) })
						}
					}
				})
			}
			if len(relations) > 0 {
				line()
				ui.Text(tr("添加几何关系")).Style(style.FontWeight(style.Bold))
				for group := range slices.Chunk(relations, 2) {
					row().Style(style.Gap(6)).Children(func() {
						for _, a := range group {
							flat(tr(a.Label)).Style(style.Height(24), style.Padding(0, 5)).Children(func() {
								row().Children(func() {
									s.icon(a.Icon, 13)
									ui.Text(tr(a.Label)).Style(style.NoWrap(true))
								})
							}).OnClick(func() { s.send("action", a.ID, nil) })
						}
					})
				}
			}
			line()
		}
	})
	ui.Show(func() bool { return s.state.Get().Preview != "" }, func() { ui.Text(func() string { return tr(s.state.Get().Preview) }) })
	// Key by path and widget type, never the current value. Preview and
	// selection updates must not destroy the active text editor.
	ui.For(func() []propertyRow { return propertyRows(s.state.Get()) }, func(r propertyRow) propertyRow { return r }, s.field)
}

type propertyRow struct{ path, key, kind string }

func propertyRows(st *workspaceState) []propertyRow {
	if st.Panel == "" {
		return nil
	}
	fields := make([]string, 0, len(st.Fields))
	for k := range st.Fields {
		fields = append(fields, k)
	}
	order := strings.Fields("motorMate motorSide motorProfile motorRPM motorReverse motorDuration motorFPS motorApply name op sketchId pathSketchId secondSketchId depth depth2 axis angle helixMode pitch revolutions height startAngleDeg taperAngleDeg ccw reverse taperOutward")
	if st.DocType == "drawing" {
		order = strings.Fields("name sourceDocId includeIso paperSize orientation displayStyle exploded showLabel scale posX posY standard projectionMethod backgroundMode titleBlock")
	}
	if _, plane := st.Fields["planeMethod"]; plane {
		order = strings.Fields("name planeMethod planeBase planeSecond planePoint1 planePoint2 planePoint3 planeAxis planeOffset planeCount planeAngle axisOx axisOy axisOz planeNx planeNy planeNz planeAx planeAy planeAz planeBx planeBy planeBz planeCx planeCy planeCz flip")
	}
	if _, axis := st.Fields["axisMethod"]; axis {
		order = strings.Fields("name axisMethod axisPoint1 axisPoint2 axisVertex axisPlane1 axisPlane2 axisEdge axisOx axisOy axisOz axisDx axisDy axisDz flip")
	}
	if _, weld := st.Fields["weldMode"]; weld {
		order = strings.Fields("previewVisible support1 support2 weldMode weldLeg weldLeg2 weldThroat weldLength weldPitch weldOffset weldEndOffset reverse")
	}
	rank := func(k string) int {
		if i := slices.Index(order, k); i >= 0 {
			return i
		}
		return len(order)
	}
	sort.Slice(fields, func(i, j int) bool {
		a, b := fields[i], fields[j]
		if rank(a) == rank(b) {
			return a < b
		}
		return rank(a) < rank(b)
	})
	var rows []propertyRow
	var add func(string, string, any)
	add = func(path, key string, value any) {
		rows = append(rows, propertyRow{path, key, fmt.Sprintf("%T", value)})
		switch val := value.(type) {
		case map[string]any:
			keys := slices.Sorted(maps.Keys(val))
			if path == "titleBlock" {
				keys = strings.Fields("title drawingNo partNo material drawnBy checkedBy date company revision")
				keys = slices.DeleteFunc(keys, func(k string) bool { _, ok := val[k]; return !ok })
			}
			for _, a := range keys {
				add(path+"."+a, a, val[a])
			}
		case []any:
			for i, a := range val {
				add(path+"."+strconv.Itoa(i), strconv.Itoa(i+1), a)
			}
		}
	}
	for _, k := range fields {
		add(k, k, st.Fields[k])
	}
	return rows
}

func fieldValue(st *workspaceState, path string) any {
	var v any = st.Fields
	for part := range strings.SplitSeq(path, ".") {
		switch x := v.(type) {
		case map[string]any:
			v = x[part]
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(x) {
				return nil
			}
			v = x[i]
		default:
			return nil
		}
	}
	return v
}

type fieldOptions struct{ ids, names []string }

func optionsFor(st *workspaceState, path, k string) fieldOptions {
	var ids, names []string
	if choices := st.Choices[path]; len(choices) > 0 {
		for _, choice := range choices {
			ids = append(ids, choice.ID)
			names = append(names, choice.Label)
		}
		return fieldOptions{ids, names}
	}
	if path == "sheetForm.edge" && (st.Panel == "边线法兰" || st.Panel == "斜接法兰") {
		return fieldOptions{[]string{"start", "end", "near", "far"}, []string{"起边", "末边", "近边", "远边"}}
	}
	if strings.HasPrefix(path, "sheet.sideFlanges.") && k == "edge" {
		return fieldOptions{[]string{"near", "far"}, []string{"近边", "远边"}}
	}
	if strings.HasPrefix(path, "sheet.sideFlanges.") && k == "side" {
		return fieldOptions{[]string{"both", "near", "far"}, []string{"两侧", "直段起点", "直段终点"}}
	}
	if path == "sheetForm.edge" || strings.HasPrefix(path, "sheet.endCuts.") && k == "edge" {
		return fieldOptions{[]string{"start", "end"}, []string{"起边", "末边"}}
	}
	if path == "sheetForm.side" || strings.HasPrefix(path, "sheet.endCuts.") && k == "side" {
		return fieldOptions{[]string{"both", "near", "far"}, []string{"两侧", "近侧", "远侧"}}
	}
	switch k {
	case "materialBody":
		ids, names = []string{""}, []string{"整个零件"}
		for _, item := range st.Tree {
			if item.Kind == "body" {
				ids = append(ids, item.ID)
				names = append(names, item.Label)
			}
		}
	case "mode":
		if st.Panel == "插入零部件" {
			ids = []string{"openDoc", "preset"}
			names = []string{"打开的文档", "预设零件"}
		}
	case "materialId", "sourceDocId", "viewId":
		list := st.Materials
		if k == "sourceDocId" {
			list = st.Tabs
		}
		if k == "viewId" {
			list = st.Tree
		}
		for _, it := range list {
			if k == "viewId" && it.Kind != "view" || k == "sourceDocId" && it.Selected {
				continue
			}
			ids = append(ids, it.ID)
			names = append(names, it.Label)
		}
	case "helixMode":
		ids = []string{"pitchRev", "heightPitch", "heightRev", "spiral"}
		names = []string{"螺距和圈数", "高度和螺距", "高度和圈数", "涡状线"}
	case "projMode":
		ids = []string{"sketchOnSketch", "sketchOnFaces"}
		names = []string{"草图到草图", "草图到面"}
	case "plane", "base":
		ids = []string{"Front", "Top", "Left", "Right"}
		names = []string{"前视", "上视", "左视", "右视"}
	case "kind":
		if path == "limits.kind" {
			ids = []string{"none", "precision", "symmetric", "deviation", "limits"}
			names = []string{"无", "仅精度", "对称", "上下偏差", "极限尺寸"}
		}
		if st.Panel == "参考几何" && fieldValue(st, path) != "frame" {
			ids = []string{"xyz", "edge", "center", "axes", "planes", "axisPlane"}
			names = []string{"坐标", "边线上", "圆心", "两轴", "三平面", "轴与平面"}
		}
		if st.Panel == "三维尺寸" && path == "kind" {
			ids = []string{"", "diameter", "radius"}
			names = []string{"自动", "直径", "半径"}
		}
	case "axis":
		ids = []string{"x", "y", "z"}
	case "op":
		ids = []string{"boss", "cut"}
		names = []string{"凸台", "切除"}
	case "endCondition":
		ids = []string{"blind", "through", "midplane"}
		names = []string{"给定深度", "贯穿", "中面"}
	case "mirrorPlane":
		ids = []string{"Front", "Top", "Right"}
		names = []string{"前视", "上视", "右视"}
	case "sketchId", "pathSketchId", "secondSketchId", "sourceFeature":
		for _, a := range st.Tree {
			if (k == "sourceFeature" && a.Kind == "feature") || (k != "sourceFeature" && a.Kind == "sketch") {
				ids = append(ids, a.ID)
				names = append(names, a.Label)
			}
		}
	}
	if len(names) == 0 {
		names = ids
	}
	return fieldOptions{ids, names}
}

func (s *nativeWorkspace) field(r propertyRow) {
	label := fieldLabels[r.key]
	if r.path == "transmission.pitch" {
		label = "链节距 (mm)"
	}
	if label == "" {
		label = r.key
	}
	label = tr(label)
	send := func(val any) { s.send("field", r.path, val) }
	value := func() any { return fieldValue(s.state.Get(), r.path) }
	switch r.kind {
	case "bool":
		checked := ui.NewSignal(false)
		ui.Watch(func() bool { return value() == true }, func(v, _ bool) { checked.Set(v) })
		ui.Checkbox(checked, label).OnChange(func() { send(checked.Peek()) })
	case "float64", "string":
		row().Children(func() {
			ui.Text(label).Style(style.Width(100), style.NoShrink(true))
			options := ui.NewMemoFunc(func() fieldOptions { return optionsFor(s.state.Get(), r.path, r.key) }, func(a, b fieldOptions) bool { return reflect.DeepEqual(a, b) })
			ui.Dynamic(func() {
				opts := options.Get()
				model := func() string { return fmt.Sprint(value()) }
				if len(opts.ids) > 0 {
					names := slices.Clone(opts.names)
					switch r.key {
					case "sourceDocId", "viewId", "sketchId", "pathSketchId", "secondSketchId", "sourceFeature", "axisPoint1", "axisPoint2", "axisEdge", "planePoint1", "planePoint2", "planePoint3":
					case "materialBody":
						names[0] = tr(names[0])
					default:
						for i, name := range names {
							names[i] = tr(name)
						}
					}
					choose(model, opts.ids, names, func(v string) { send(v) })
					return
				}
				text := ui.NewSignal("")
				editing := false
				ui.Watch(model, func(v, _ string) {
					if !editing {
						text.Set(v)
					}
				})
				finish := func() { editing = false; text.Set(fmt.Sprint(fieldValue(s.state.Peek(), r.path))) }
				ui.TextInput(text).OnSubmit(finish).OnChange(func() {
					editing = true
					if r.kind == "float64" {
						n, err := strconv.ParseFloat(text.Peek(), 64)
						if err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
							send(n)
						}
					} else {
						send(text.Peek())
					}
				}).Label(label).OnFocusLeave(finish).Style(style.Grow(1), style.MinWidth(0))
			})
		})
	default:
		ui.Text(label).Style(style.FontWeight(style.Bold))
	}
}
