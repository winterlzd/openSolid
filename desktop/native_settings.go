package main

import (
	_ "embed"
	"log"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed src/assets/fonts/ZhuqueFangsong-Regular.ttf
var fangSong []byte
var registerWorkspaceFonts = sync.OnceFunc(func() {
	if err := ui.RegisterFont(fangSong, "openSolidFangSong"); err != nil {
		log.Print(err)
	}
})

type fontChoice struct {
	Preset string `json:"preset"`
	Family string `json:"customFamily"`
}
type preferences struct {
	Adaptive bool `json:"adaptiveNavigation"`
	GB       bool `json:"gbViews"`
	Controls struct {
		Blur        bool `json:"motionBlur"`
		Perspective bool `json:"perspective"`
		Reverse     bool `json:"reverseWheel"`
		Center      bool `json:"zoomAboutCenter"`
		Angle       int  `json:"arrowDegrees"`
	} `json:"controls"`
	Sketch struct {
		Snap      bool `json:"snapping"`
		Relations bool `json:"relations"`
		Grid      bool `json:"gridSnap"`
		Numeric   bool `json:"numericInput"`
	} `json:"sketch"`
	Viewport fontChoice `json:"viewportFont"`
	Drawing  fontChoice `json:"drawingFont"`
}

var installedFonts = sync.OnceValue(func() map[string]string {
	m := map[string]string{}
	for _, f := range ui.FontFamilies() {
		m[strings.ToLower(f.Name)] = f.Name
	}
	return m
})

func (f fontChoice) family() string {
	if f.Preset == "fangsong" {
		return "openSolidFangSong"
	}
	choices := map[string][]string{
		"songti": {"Songti SC", "宋体-简", "SimSun", "宋体", "Noto Serif CJK SC", "STSong"},
		"heiti":  {"PingFang SC", "Microsoft YaHei", "Noto Sans CJK SC"},
		"kaiti":  {"Kaiti SC", "楷体-简", "STKaiti", "KaiTi"},
		"mono":   {"Menlo", "Consolas", "Liberation Mono"},
		"custom": strings.Split(f.Family, ","),
	}
	for _, name := range choices[f.Preset] {
		if found := installedFonts()[strings.ToLower(strings.Trim(name, " \"'"))]; found != "" {
			return found
		}
	}
	return ""
}
func choose(c *ui.Context, value *string, ids, labels []string) bool {
	display := *value
	if i := slices.Index(ids, *value); i >= 0 {
		display = labels[i]
	}
	if ui.Select(c, &display, labels).Grow(1).MinWidth(0).Changed() {
		if i := slices.Index(labels, display); i >= 0 {
			*value = ids[i]
			return true
		}
	}
	return false
}
func fontPreview(c *ui.Context, f *fontChoice, label, sample string) {
	row(c).Children(func() {
		ui.Text(c, label).Width(94)
		choose(c, &f.Preset, []string{"fangsong", "system", "songti", "heiti", "kaiti", "mono", "custom"}, []string{"仿宋（内置，默认）", "系统字体", "宋体", "黑体", "楷体", "等宽字体", "自定义字体"})
	})
	if f.Preset == "custom" {
		ui.TextInput(c, &f.Family).Placeholder("输入已安装的字体名称")
	}
	family := f.family()
	if family == "" && f.Preset != "system" {
		ui.Text(c, "未找到所选字体，预览使用系统字体").TextColor(c.Theme().Danger)
	}
	t := ui.Text(c, sample).FontSize(13).Padding(8, 10).Radius(6).Background(c.Theme().Background).Border(1, c.Theme().Border)
	if family != "" {
		t.Font(family)
	}
}
func (s *nativeWorkspace) modals(c *ui.Context) {
	width, height := c.Size()
	ui.Modal(c, &s.searchOpen, func() {
		ui.Column(c).Width(430).Height(min(height-100, 480)).Gap(10).Children(func() {
			ui.TextInput(c, &s.query).Placeholder("搜索命令…").AutoFocus()
			ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
				seen := map[string]bool{}
				for _, tab := range []string{"features", "sketch", "sheetMetal", "weldments", "evaluate", "dimxpert", "surfaces", "assembly", "drawingLayout", "annotation", "sheetFormat", "view"} {
					for _, group := range s.catalog.Groups[tab] {
						for _, item := range group.Items {
							list := item.Stack
							if len(list) == 0 {
								list = []commandSpec{item}
							}
							for _, a := range list {
								if seen[a.ID] || !strings.Contains(strings.ToLower(a.Label+" "+a.ID), strings.ToLower(s.query)) {
									continue
								}
								seen[a.ID] = true
								reason := s.state.Disabled[a.ID]
								if ui.Button(c, s.catalog.Labels[tab]+"  ·  "+a.Label).Disabled(reason != "").Tooltip(reason).Clicked() {
									s.searchOpen = false
									s.run(a.ID)
								}
							}
						}
					}
				}
			})
		})
	})
	ui.DialogBase(c, &s.settingsOpen, func(back, panel ui.Element) {
		t := c.Theme()
		p := &s.settings
		before := *p
		back.Background(ui.RGBA(0, 0, 0, .54))
		panel.Width(min(width-42, 492)).Height(min(height-32, 842)).Radius(11).Border(1, t.Border).Background(t.Surface).Clip().Shadow(0, 12, 35, 0, ui.RGBA(0, 0, 0, .28))
		row(c).Height(41).Padding(0, 14).Background(t.Background).Children(func() {
			ui.Text(c, "设置").FontSize(13).FontWeight(600)
			ui.Spacer(c)
			if flat(c, "关闭设置").Size(23, 23).Children(func() { ui.Text(c, "×").FontSize(15).TextColor(t.TextMuted) }).Clicked() {
				s.settingsOpen = false
			}
		})
		line(c)
		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).Gap(8).Padding(14, 16).Children(func() {
				note := func(text string) {
					ui.Text(c, text).FontSize(11).LineHeight(1.45).TextColor(t.TextMuted).Padding(7, 9).Radius(6).Border(1, t.Border).Background(t.Background)
				}
				heading := func(text string) { ui.Text(c, text).FontWeight(600).FontSize(12.5) }
				heading("视图与投影")
				ui.Checkbox(c, &p.GB, "国标习惯（左视图 · 第一角法）")
				if p.GB {
					note("主视图下方放俯视图，右侧放左视图。适用于新图纸、标准侧视命令、基准面和 MCP 多视图。已有图纸和草图保持原方向。")
				} else {
					note("按第三角法布置新图纸，俯视图在主视图上方，右视图在右侧。已有图纸和草图保持原方向。")
				}
				ui.Checkbox(c, &p.Controls.Perspective, "透视图（默认使用正交投影）")
				row(c).Gap(18).Children(func() {
					ui.Checkbox(c, &p.Controls.Reverse, "反转滚轮缩放方向")
					ui.Checkbox(c, &p.Controls.Center, "以屏幕中心缩放")
				})
				row(c).Children(func() {
					ui.Text(c, "方向键旋转角度").Width(94)
					angle := strconv.Itoa(p.Controls.Angle) + "°"
					if ui.Select(c, &angle, []string{"1°", "5°", "10°", "15°", "30°", "45°", "90°"}).Grow(1).Changed() {
						p.Controls.Angle, _ = strconv.Atoi(strings.TrimSuffix(angle, "°"))
					}
				})
				ui.Checkbox(c, &p.Controls.Blur, "旋转和平移时启用动态模糊")
				ui.Checkbox(c, &p.Adaptive, "高分屏导航加速")
				note("连续旋转、平移或缩放时暂时降低三维视口分辨率。停止操作后恢复，捕捉精度和截图不受影响。")
				heading("草图")
				row(c).Gap(18).Children(func() {
					ui.Checkbox(c, &p.Sketch.Snap, "草图捕捉")
					ui.Checkbox(c, &p.Sketch.Relations, "自动几何关系")
					ui.Checkbox(c, &p.Sketch.Grid, "捕捉到网格")
				})
				ui.Checkbox(c, &p.Sketch.Numeric, "绘制时在屏幕上输入尺寸")
				note("放置起点后输入线长与角度、圆直径、圆弧半径或矩形宽高。Tab 切换，Enter 确认。只为输入的数值添加驱动尺寸。")
				note("绘制时按住 Ctrl（Mac 上也可用 ⌘）临时关闭捕捉。按住 Shift 可画正方形或按增量捕捉线长。")
				heading("字体设置")
				note("3D 视图与工程图默认使用内置「朱雀仿宋」。界面控件使用系统字体。")
				fontPreview(c, &p.Viewport, "3D 视图字体", "3D 视图预览：前视基准面 · Ø28.00 ±0.05 · R10 · 等轴测")
				line(c)
				fontPreview(c, &p.Drawing, "工程图字体", "工程图预览：法兰座 比例 1:2 · 剖面 A-A · 4×Ø9 沉头孔")
			})
		})
		line(c)
		row(c).Height(51).Padding(0, 16).Background(t.Background).Children(func() {
			if ui.Button(c, "恢复默认设置").Height(28).Clicked() {
				*p = s.defaults
			}
			ui.Spacer(c)
			if ui.PrimaryButton(c, "完成").Height(28).MinWidth(50).Clicked() {
				s.settingsOpen = false
			}
		})
		if before != *p {
			s.send("settings", "", p)
		}
	})
	ui.Modal(c, &s.newOpen, func() {
		ui.Column(c).Width(340).Padding(16).Gap(10).Children(func() {
			ui.Text(c, "新建文档").Bold()
			for i, name := range []string{"零件", "装配体", "工程图"} {
				if ui.Button(c, name).Clicked() {
					s.newOpen = false
					s.send("new", []string{"part", "assembly", "drawing"}[i], nil)
				}
			}
			if s.state.DocType == "part" && ui.Button(c, "从当前零件生成装配体").Clicked() {
				s.newOpen = false
				s.run("doc:makeAssembly")
			}
			if s.state.DocType != "drawing" && ui.Button(c, "从当前文档生成工程图").Clicked() {
				s.newOpen = false
				s.run("doc:makeDrawing")
			}
			if ui.Button(c, "取消").Clicked() {
				s.newOpen = false
			}
		})
	})
	p := &s.dialog
	reply := func(id string) { s.dialogOpen = false; s.send("reply", id, p) }
	if ui.Modal(c, &s.dialogOpen, func() {
		ui.Scroll(c).Width(420).MaxHeight(height - 100).Gap(12).Padding(16).Children(func() {
			ui.Text(c, p.Title).Bold()
			if p.Text != "" {
				ui.Text(c, p.Text)
			}
			if p.Input && ui.TextInput(c, &p.Value).AutoFocus().Submitted() {
				reply("ok")
			}
			for _, a := range p.Choices {
				if ui.Button(c, a.Label).Clicked() {
					reply(a.ID)
				}
			}
			if ui.Button(c, "取消").Clicked() {
				reply("")
			}
		})
	}).Dismissed() {
		reply("")
	}
}
