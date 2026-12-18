package main

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"slices"
	"sort"
	"strconv"
	"strings"
)

func commands(pairs ...string) []commandSpec {
	items := []commandSpec{}
	for i := 0; i < len(pairs); i += 2 {
		items = append(items, commandSpec{ID: pairs[i], Label: pairs[i+1]})
	}
	return items
}

var orientations = commands("view:iso", "等轴测", "view:front", "前视", "view:back", "后视", "view:top", "上视", "view:bottom", "下视", "view:left", "左视", "view:right", "右视", "view:normalTo", "正视于")
var styles = commands("style:shadedEdges", "带边线上色", "style:shaded", "上色", "style:hidden", "消除隐藏线", "style:hlv", "隐藏线可见", "style:wire", "线架图")
var visibilityItems = commands("vis:planes", "基准面", "vis:origin", "原点", "vis:sketches", "草图", "vis:dimensions", "尺寸", "vis:relations", "几何关系")
var appearances = commands("appearance:steel", "钢", "appearance:aluminum", "铝", "appearance:brass", "黄铜", "appearance:blue", "蓝色", "appearance:orange", "橙色")
var scenes = commands("scene:studio", "工作室", "scene:plain", "纯色", "scene:dark", "深色", "scene:blueprint", "蓝图")

func (s *nativeWorkspace) canvas(c *ui.Context) {
	st := &s.state
	ui.Column(c).Fill().Children(func() {
		ui.Box(c).Grow(1).MinHeight(0).Clip().Children(func() {
			if s.web != nil {
				ui.WebView(c, s.web).Fill()
			}
			if !s.ready.Load() {
				return
			}
			if len(st.Filters) > 0 {
				row(c).Absolute().Bottom(50).Left(10).Padding(6).Radius(6).Background(c.Theme().Background).Children(func() {
					for _, it := range st.Filters {
						checked := it.Selected
						if ui.Checkbox(c, &checked, it.Label).Changed() {
							s.send("filter", it.ID, nil)
						}
					}
					if ui.Button(c, "清除").Clicked() {
						s.send("filter", "", nil)
					}
				})
			}
			if st.DocType != "drawing" {
				s.headsUp(c)
			}
			if g := s.gesture; len(g.Sectors) == 4 {
				ui.Box(c).Absolute().Left(g.X-75).Top(g.Y-75).Size(150, 150).Radius(75).Background(c.Theme().Background.Alpha(.91)).Border(1, c.Theme().Border).PassThrough().Children(func() {
					for i, a := range g.Sectors {
						cell := ui.Column(c).Absolute().Left([]float32{48, 94, 48, 2}[i]).Top([]float32{7, 54, 101, 54}[i]).Size(54, 42).Center().Radius(8)
						if i == g.Active {
							cell.Background(c.Theme().Accent).TextColor(c.Theme().AccentText)
						}
						cell.Children(func() { s.icon(c, a.Icon, 19); ui.Text(c, a.Label).NoWrap().FontSize(10) })
					}
				})
			}
			if len(s.toolbar) > 0 {
				row(c).Absolute().Bottom(12).Right(12).Background(c.Theme().Background).Radius(7).Padding(4).Children(func() {
					for _, a := range s.toolbar {
						if ui.Button(c, a.Label).Clicked() {
							s.send("toolbar", a.ID, nil)
							s.toolbar = nil
						}
					}
					if ui.Button(c, "×").Clicked() {
						s.toolbar = nil
					}
				})
			}
			if s.notice != "" || s.busy {
				msg := s.notice
				if s.busy {
					msg = "正在打开文档…"
				}
				ui.Text(c, msg).Absolute().Bottom(54).Left(16).MaxWidthPercent(85).Padding(10).Radius(7).Background(c.Theme().Background)
			}
		})
		if st.DocType == "drawing" {
			row(c).Padding(4).Children(func() {
				for _, sheet := range st.Sheets {
					b := ui.Button(c, sheet.Label)
					if sheet.Selected {
						b.Background(c.Theme().SurfacePressed)
					}
					if b.Clicked() {
						s.send("sheet", sheet.ID, nil)
					}
				}
				if ui.Button(c, "＋").Clicked() {
					s.send("sheet", "", nil)
				}
			})
		}
	})
}
func floating(c *ui.Context) ui.Element {
	return row(c).Absolute().Gap(1).Padding(2, 4).Radius(8).Background(c.Theme().Background).Border(1, c.Theme().Border).Shadow(0, 4, 12, 0, ui.RGBA(0, 0, 0, .17))
}
func (s *nativeWorkspace) headsUp(c *ui.Context) {
	t := c.Theme()
	st := &s.state
	w, _ := c.Size()
	available := w - s.width - 32
	if s.task != "" {
		available -= 256
	}
	if st.Selection != "" {
		y := float32(7)
		if available < 585 {
			y = 42
		}
		floating(c).Left(11).Top(y).Height(28).MaxWidthPercent(65).Padding(0, 11).Gap(7).Clip().Children(func() {
			s.icon(c, "logo", 14)
			ui.Text(c, st.Title).NoWrap().FontSize(11)
			ui.Text(c, "›").TextColor(t.TextMuted)
			ui.Text(c, st.Selection).NoWrap().FontSize(11).TextColor(t.Accent)
		})
	}
	floating(c).Top(7).Right(11).Children(func() {
		for _, a := range []commandSpec{{ID: "view:fit", Label: "适合窗口", Icon: "viewFit"}, {ID: "view:zoomArea", Label: "区域放大", Icon: "zoomArea"}, {ID: "view:prev", Label: "上一视图", Icon: "prevView"}, {ID: "view:section", Label: "剖面视图", Icon: "section"}} {
			s.tool(c, a, "icon")
		}
		for i, group := range []struct {
			icon, label string
			items       []commandSpec
		}{{"viewOrient", "视图定向", orientations}, {st.Style, "显示样式", styles}, {"hideShow", "隐藏或显示", visibilityItems}, {"appearance", "外观", appearances}, {"scene", "应用布景", scenes}} {
			if i == 0 || i == 3 {
				separator(c, 16)
			}
			flat(c, group.label).Size(32, 24).PopoverMenuButton(s.menuItems(group.items)).Children(func() {
				row(c).Gap(2).Children(func() { s.icon(c, group.icon, 16); ui.Text(c, "▾").FontSize(8).TextColor(t.TextMuted) })
			})
		}
	})
	if len(st.Actions) >= 2 && (st.Actions[0].ID == "ok" || st.Actions[0].ID == "finish" || st.Actions[0].ID == "acceptEditor") {
		floating(c).Right(11).Top(44).Children(func() {
			for i, a := range st.Actions[:2] {
				if flat(c, a.Label).Size(28, 25).Children(func() { s.icon(c, []string{"done", "cancel"}[i], 20) }).Clicked() {
					s.send("action", a.ID, nil)
				}
			}
		})
	}
	if st.View != "" {
		ui.Text(c, "*"+strings.TrimPrefix(st.View, "*")).Absolute().Bottom(12).Left(92).FontSize(10.5).Padding(4, 7).Radius(5).Background(t.Background).Border(1, t.Border)
	}
}
func (s *nativeWorkspace) status(c *ui.Context) {
	st := &s.state
	t := c.Theme()
	line(c)
	row(c).Height(24).Padding(0, 10).Gap(9).FontSize(10.5).Children(func() {
		doc := map[string]string{"part": "零件", "assembly": "装配体", "drawing": "工程图"}[st.DocType]
		ui.Text(c, "正在编辑 "+doc).NoWrap()
		separator(c, 22)
		tool := st.Tool
		if tool == "" {
			tool = "未编辑草图"
		}
		ui.Text(c, tool).TextColor(t.TextMuted).NoWrap()
		separator(c, 22)
		if flat(c, "重建").Children(func() {
			row(c).Gap(3).Children(func() { s.icon(c, "rebuild", 13); ui.Text(c, "重建").TextColor(t.Success) })
		}).Clicked() {
			s.run("rebuild")
		}
		ui.Spacer(c)
		ui.Text(c, st.Status).NoWrap().MinWidth(0).MaxWidthPercent(36).Clip().TextColor(t.TextMuted)
		ui.Text(c, s.coords).NoWrap()
		separator(c, 22)
		flat(c, "单位制").Height(22).Padding(0, 4).PopoverMenuButton(func(m *ui.Menu) {
			for i, id := range []string{"MMGS", "CGS", "MKS", "IPS"} {
				if m.Item(id + "  ·  " + []string{"毫米、克、秒", "厘米、克、秒", "米、千克、秒", "英寸、磅、秒"}[i]).Chosen() {
					s.send("units", id, nil)
				}
			}
		}).Children(func() { ui.Text(c, st.Units+" ▾").TextColor(t.TextMuted) })
		ui.Text(c, st.Platform).TextColor(t.TextMuted)
	})
}
func (s *nativeWorkspace) tasks(c *ui.Context) {
	t := c.Theme()
	labels := []string{"设计库", "文件", "视图", "外观", "属性", "帮助"}
	icons := []string{"library", "explorer", "palette", "appearance", "properties", "help"}
	if s.task != "" {
		ui.Box(c).Width(1).Background(t.Border)
		ui.Column(c).Width(255).Background(t.Surface).Children(func() {
			row(c).Height(36).Background(t.Background).Padding(0, 9).Children(func() {
				title := s.task
				if title == "设计库" {
					title += " (Design Library)"
				}
				ui.Text(c, title).FontWeight(600)
				ui.Spacer(c)
				if flat(c, "关闭").Size(24, 23).Children(func() { ui.Text(c, "×").FontSize(14) }).Clicked() {
					s.task = ""
				}
			})
			line(c)
			ui.Scroll(c).Grow(1).MinHeight(0).Padding(9).Children(func() {
				ui.Column(c).Border(1, t.Border).Padding(8).Radius(7).Gap(6).Children(func() {
					var actions []commandSpec
					switch s.task {
					case "设计库":
						ui.Text(c, "快速建模起手式").FontWeight(600).TextColor(t.TextMuted)
						side := "在右视基准面建草图"
						if s.state.Side == "Left" {
							side = "在左视基准面建草图"
						}
						actions = commands("sketch:Front", "在前视基准面建草图", "sketch:Top", "在上视基准面建草图", "sketch:"+s.state.Side, side)
						if s.state.DocType == "assembly" {
							actions = commands("asm:insert", "插入零部件", "asm:toolbox", "标准件库")
						} else if s.state.DocType == "drawing" {
							actions = commands("drw:modelView", "模型视图", "drw:standard3", "标准三视图")
						}
					case "文件":
						actions = commands("newDialog", "新建", "open", "打开", "save", "保存", "saveAs", "另存为")
					case "视图":
						actions = orientations
					case "外观":
						actions = append(slices.Clone(appearances), scenes...)
					case "属性":
						ui.Text(c, s.state.Title)
						ui.Text(c, s.state.Status)
					case "帮助":
						ui.Text(c, "中键拖动旋转，Shift 加中键平移，滚轮缩放。按 F 适合窗口，按空格切换视图。")
					}
					for _, a := range actions {
						b := ui.ButtonBase(c).Label(a.Label).Height(30).Padding(0, 8).Justify(ui.Start).Radius(5).Border(1, t.Border).Background(t.Background)
						if b.Hovered() {
							b.Background(t.SurfaceHover)
						}
						b.Children(func() {
							row(c).Children(func() {
								s.icon(c, map[string]string{"设计库": "sketch", "视图": "viewOrient", "文件": "folder", "外观": "appearance"}[s.task], 15)
								ui.Text(c, a.Label).NoWrap().FontSize(11)
							})
						})
						if b.Clicked() {
							s.run(a.ID)
						}
					}
				})
			})
		})
	}
	ui.Box(c).Width(1).Background(t.Border)
	ui.Column(c).Width(30).Padding(5, 0).Children(func() {
		for i, name := range labels {
			b := flat(c, name).Size(30, 32).Radius(0)
			if s.task == name {
				b.Background(t.Accent.Alpha(.16))
			}
			b.Children(func() {
				s.icon(c, icons[i], 17)
				if s.task == name {
					ui.Box(c).Absolute().Top(0).Bottom(0).Left(0).Width(2).Background(t.Accent)
				}
			})
			if b.Clicked() {
				if s.task == name {
					s.task = ""
				} else {
					s.task = name
				}
			}
		}
	})
}
func (s *nativeWorkspace) actionList(c *ui.Context, items []commandSpec) {
	for _, a := range items {
		if ui.Button(c, a.Label).Clicked() {
			s.run(a.ID)
		}
	}
}
func (s *nativeWorkspace) manager(c *ui.Context) {
	st := &s.state
	keys := []string{"tree", "props", "config", "dimxpert", "display"}
	index := max(0, slices.Index(keys, st.Manager))
	t := c.Theme()
	ui.Column(c).Fill().Children(func() {
		parts := ui.TabsBase(c, &index, len(keys))
		parts.List.Height(29).Background(t.Surface).Children(func() {
			for i, icon := range []string{"treeMgr", "propMgr", "config", "dimxpert", "displayMgr"} {
				name := []string{"特征设计树", "属性管理器", "配置", "尺寸", "显示管理器"}[i]
				tab := parts.Tab(i).Label(name).Tooltip(name).Grow(1).Width(0).Height(29).Center()
				if i == index {
					tab.Background(t.Background)
				} else if tab.Hovered() {
					tab.Background(t.SurfaceHover)
				}
				tab.Children(func() {
					s.icon(c, icon, 16)
					if i == index {
						ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(2).Background(t.Accent)
					}
				})
				separator(c, 28)
			}
			if flat(c, "显示状态").Size(22, 28).Children(func() { ui.Text(c, "›").TextColor(t.TextMuted).FontSize(15) }).Clicked() {
				index = 4
				st.Manager = keys[index]
				s.send("manager", st.Manager, nil)
			}
		})
		if parts.List.Changed() {
			st.Manager = keys[index]
			s.send("manager", st.Manager, nil)
		}
		line(c)
		if index == 0 {
			ui.Column(c).Padding(6).Children(func() { ui.TextInput(c, &s.filter).Height(24).Placeholder("过滤特征树…") })
			line(c)
		}
		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			body := ui.Column(c).Padding(9).Gap(9)
			if index == 0 {
				body.Padding(5).Gap(0)
			}
			body.Children(func() {
				switch index {
				case 0:
					for _, item := range st.Tree {
						if !strings.Contains(strings.ToLower(item.Label), strings.ToLower(s.filter)) {
							continue
						}
						c.Key(item.Kind + ":" + item.ID)
						indent := float32(36)
						if item.Kind == "part" {
							indent = 22
						}
						b := ui.ButtonBase(c).Label(item.Label).Justify(ui.Start).Radius(5).Height(23).Padding(0, 6, 0, indent).Tooltip(item.Label)
						if item.Selected {
							b.Background(c.Theme().Accent).TextColor(c.Theme().AccentText)
						} else if b.Hovered() {
							b.Background(c.Theme().SurfaceHover)
						}
						b.Children(func() {
							row(c).Gap(6).Children(func() { s.icon(c, item.Icon, 16); ui.Text(c, item.Label).FontSize(11.5).NoWrap().MinWidth(0).Clip() })
						})
						if b.RightClicked() {
							r := b.Bounds()
							s.send("context", item.ID, map[string]any{"type": item.Kind, "y": r.Y - 136 - max(c.TitleBar().Height, c.TitleBar().Bottom, 38) + r.H/2})
						} else if b.DoubleClicked() {
							s.send("activate", item.ID, item.Kind)
						} else if b.Clicked() {
							if b.ClickModifiers()&(ui.Ctrl|ui.Super|ui.Shift) != 0 {
								s.send("add", item.ID, item.Kind)
							} else {
								s.send("select", item.ID, item.Kind)
							}
						}
					}
					if st.DocType == "part" && len(st.Tree) <= 7 && s.filter == "" {
						ui.Text(c, "双击或右键基准面创建草图，绘制闭合轮廓后使用拉伸或旋转生成实体。").Padding(8, 12).FontSize(11).LineHeight(1.45).TextColor(t.TextMuted)
					}
				case 2:
					ui.Text(c, "配置").Bold()
					for _, cfg := range st.Configs {
						b := ui.Button(c, cfg.Label)
						if cfg.Selected {
							b.Background(c.Theme().SurfacePressed)
						}
						if b.Clicked() {
							s.send("config", cfg.ID, nil)
						}
					}
					if len(st.Configs) == 0 {
						ui.Text(c, "当前文档没有可切换的配置")
					}
				case 3:
					ui.Text(c, "模型与草图尺寸").Bold()
					for _, dim := range st.Dimensions {
						if ui.Button(c, dim.Label).Clicked() {
							s.send("dimension", dim.ID, dim.Kind)
						}
					}
					if len(st.Dimensions) == 0 {
						ui.Text(c, "当前没有尺寸")
					}
				case 4:
					s.actionList(c, visibilityItems)
					s.actionList(c, styles)
				default:
					s.properties(c)
				}
			})
		})
	})
}

var fieldLabels = map[string]string{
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
	"direction":           "方向",
	"limits":              "公差",
	"upper":               "上偏差",
	"lower":               "下偏差",
	"precision":           "小数位数",
	"locations":           "标注孔位置",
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

	"depth":              "深度",
	"depth2":             "第二方向深度",
	"angle":              "角度",
	"angle2":             "第二方向角度",
	"axis":               "旋转轴",
	"reverse":            "反向",
	"midplane":           "中面",
	"both":               "双向",
	"through":            "贯穿",
	"merge":              "合并结果",
	"draft":              "锥度角 (°)",
	"previewVisible":     "显示预览",
	"radius":             "半径",
	"diameter":           "直径",
	"distance":           "距离",
	"distance2":          "第二距离",
	"thickness":          "厚度",
	"count":              "数量",
	"spacing":            "间距",
	"sketchId":           "轮廓草图",
	"pathSketchId":       "路径草图",
	"secondSketchId":     "第二草图",
	"sourceFeature":      "源特征",
	"op":                 "操作",
	"endCondition":       "终止条件",
	"tangentPropagation": "切线延伸",
	"shellOutward":       "向外抽壳",
	"scaleFactor":        "缩放比例",
	"mirrorPlane":        "镜像基准面",
	"counterbore":        "沉孔直径",
	"counterboreDepth":   "沉孔深度",
	"countersink":        "锥孔直径",
	"countersinkAngle":   "锥孔角度",
	"chamferAngle":       "倒角角度",
	"offset":             "偏移",
	"ccw":                "逆时针 (CCW)",
	"holeType":           "孔类型",
	"name":               "名称",
	"enabled":            "启用",
	"plane":              "基准面",
	"value":              "数值",
	"activeSlot":         "拾取目标",
}

func (s *nativeWorkspace) properties(c *ui.Context) {
	st := &s.state
	if st.Panel == "" {
		ui.Text(c, "选择对象或启动命令以编辑属性。")
		return
	}
	ui.Text(c, st.Panel).Bold()
	if strings.Contains(st.Panel, "基准面") && len(st.Fields) == 0 {
		for _, a := range st.Tree {
			if a.Kind == "plane" || a.Kind == "refPlane" {
				if ui.Button(c, a.Label).Clicked() {
					s.send("activate", a.ID, a.Kind)
				}
			}
		}
	}
	if len(st.Actions) > 0 {
		row(c).Gap(6).Children(func() {
			for _, a := range st.Actions {
				if a.Label == "确定" || a.Label == "完成" || a.Label == "取消" {
					color := c.Theme().Success
					symbol := "done"
					if a.Label == "取消" {
						color = c.Theme().Danger
						symbol = "cancel"
					}
					b := flat(c, a.Label).Height(24).MinWidth(24).Background(color.Alpha(.13)).Border(1, color.Alpha(.6))
					if b.Hovered() {
						b.Background(color.Alpha(.28))
					}
					if b.Children(func() { s.glyph(c, symbol, a.Label, 17) }).Clicked() {
						s.send("action", a.ID, nil)
					}
				} else if ui.Button(c, a.Label).Clicked() {
					s.send("action", a.ID, nil)
				}
			}
		})
		line(c)
	}
	if st.Preview != "" {
		ui.Text(c, st.Preview)
	}
	fields := make([]string, 0, len(st.Fields))
	for k := range st.Fields {
		fields = append(fields, k)
	}
	order := strings.Fields("name op sketchId pathSketchId secondSketchId depth depth2 axis angle helixMode pitch revolutions height startAngleDeg taperAngleDeg ccw reverse taperOutward")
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
	for _, k := range fields {
		s.field(c, k, k, st.Fields[k])
	}
}
func (s *nativeWorkspace) field(c *ui.Context, path, k string, v any) {
	label := fieldLabels[k]
	if label == "" {
		label = k
	}
	send := func(val any) { s.send("field", path, val) }
	c.Key(path)
	switch val := v.(type) {
	case bool:
		if ui.Checkbox(c, &val, label).Changed() {
			send(val)
		}
	case map[string]any:
		ui.Text(c, label).Bold()
		keys := []string{}
		for a := range val {
			keys = append(keys, a)
		}
		sort.Strings(keys)
		for _, a := range keys {
			s.field(c, path+"."+a, a, val[a])
		}
	case []any:
		ui.Text(c, label).Bold()
		for i, a := range val {
			s.field(c, path+"."+strconv.Itoa(i), strconv.Itoa(i+1), a)
		}
	case float64, string:
		row(c).Children(func() {
			ui.Text(c, label).Width(100)
			var ids, names []string
			switch k {
			case "mode":
				if s.state.Panel == "插入零部件" {
					ids = []string{"openDoc", "preset"}
					names = []string{"打开的文档", "预设零件"}
				}
			case "materialId", "sourceDocId", "viewId":
				list := s.state.Materials
				if k == "sourceDocId" {
					list = s.state.Tabs
				}
				if k == "viewId" {
					list = s.state.Tree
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
				if s.state.Panel == "参考几何" && val != "frame" {
					ids = []string{"xyz", "edge", "center", "axes", "planes", "axisPlane"}
					names = []string{"坐标", "边线上", "圆心", "两轴", "三平面", "轴与平面"}
				}
				if s.state.Panel == "三维尺寸" && path == "kind" {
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
			case "sketchId", "pathSketchId", "secondSketchId", "sourceFeature":
				for _, a := range s.state.Tree {
					if (k == "sourceFeature" && a.Kind == "feature") || (k != "sourceFeature" && a.Kind == "sketch") {
						ids = append(ids, a.ID)
						names = append(names, a.Label)
					}
				}
			}
			if len(ids) > 0 {
				if len(names) == 0 {
					names = ids
				}
				value := fmt.Sprint(v)
				if choose(c, &value, ids, names) {
					send(value)
				}
				return
			}
			text, ok := s.edits[path]
			if !ok {
				text = fmt.Sprint(v)
			}
			input := ui.TextInput(c, &text).Grow(1).MinWidth(0)
			if input.Changed() {
				s.edits[path] = text
				if _, num := v.(float64); num {
					if n, err := strconv.ParseFloat(text, 64); err == nil {
						send(n)
					}
				} else {
					send(text)
				}
			}
			if input.FocusLeft() || input.Submitted() {
				delete(s.edits, path)
			}
		})
	default:
		ui.Text(c, label)
	}
}
