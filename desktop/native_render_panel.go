package main

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Only controls on the selected page are mounted. Keep their values in the
// tab's draft so changing panels or resizing the window preserves edits.
func renderValue[T comparable](v *T) *ui.Signal[T] {
	x := ui.NewSignal(*v)
	ui.Watch(x.Get, func(now, _ T) { *v = now })
	return x
}

func renderField(name string, control func() ui.Element) {
	row().Style(style.Gap(8), style.MinHeight(28), style.NoShrink(true)).Children(func() {
		ui.Text(tr(name)).Style(style.Width(106), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
		control().Label(tr(name)).Style(style.Grow(1), style.MinWidth(0))
	})
}

func renderNumber(name string, v *float64, lo, hi, step float64) *ui.Signal[float64] {
	x := renderValue(v)
	renderField(name, func() ui.Element { return ui.NumberInput(x, lo, hi, step) })
	return x
}

func renderSelect(name string, x *ui.Signal[string], pairs ...string) ui.Element {
	var keys []string
	labels := map[string]string{}
	for i := 0; i < len(pairs); i += 2 {
		keys = append(keys, pairs[i])
		labels[pairs[i]] = pairs[i+1]
	}
	var control ui.Element
	renderField(name, func() ui.Element {
		control = ui.SelectNamed(x, keys, func(v string) string { return tr(labels[v]) })
		return control
	})
	return control
}

func renderColor(name string, v *string) {
	x := ui.NewSignal(style.Hex(*v))
	hex := func() string { c := x.Get().SRGB(); return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }
	ui.Watch(hex, func(now, _ string) { *v = now })
	row().Style(style.Height(30), style.Gap(8)).Children(func() {
		ui.Text(tr(name)).Style(style.Width(106), style.TextColor(style.Palette.TextMuted))
		ui.ColorWell(x).Label(tr(name)).Style(style.Width(47), style.Height(24))
		ui.Text(hex).Style(style.FontSize(11))
	})
}

func renderSection(title string) {
	ui.Text(tr(title)).Style(style.FontSize(12), style.FontWeight(600), style.Padding(6, 0, 2))
}

func renderHint(text string) {
	ui.Text(tr(text)).Style(style.TextColor(style.Palette.TextMuted), style.FontSize(11))
}

func (s *nativeWorkspace) renderPane(p *renderPanel) {
	ui.Box().Style(style.Width(1), style.Background(style.Palette.Border))
	ui.Column().Label(tr("渲染属性")).Style(style.Width(274), style.MinWidth(244), style.Background(style.Palette.Surface)).Children(func() {
		ui.DynamicOn(p.page.Get, func(key string) {
			row().Style(style.Height(36), style.Gap(9), style.Padding(0, 12), style.Background(style.Palette.Background)).Children(func() {
				for _, g := range s.catalog.Peek().Groups["render"] {
					for _, item := range g.Items {
						if item.ID == "render:"+key {
							s.icon(item.Icon, 19)
							ui.Text(tr(item.Label)).Style(style.FontWeight(600), style.FontSize(13))
						}
					}
				}
				ui.Spacer()
				ui.Text(tr("渲染")).Style(style.TextColor(style.Palette.TextMuted), style.FontSize(11))
			})
		})
		line()
		ui.DynamicOn(p.setup.Get, func(a *renderSetup) {
			ui.DynamicOn(p.page.Get, func(key string) {
				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
					ui.Column().Style(style.Padding(9, 14, 14, 12), style.Gap(7)).Children(func() { s.renderControls(p, a, key) })
				})
			})
			line()
			ui.Column().Style(style.NoShrink(true), style.Padding(10, 12), style.Gap(8), style.Background(style.Palette.Background)).Children(func() {
				flat(tr("修改输出设置")).Style(style.Height(22), style.Justify(style.Start)).Children(func() {
					row().Style(style.Gap(7)).Children(func() {
						s.icon("renderImage", 16)
						ui.Text(func() string {
							return fmt.Sprintf(tr("%.0f × %.0f   ·   %s   ·   %s 采样"), a.width.Get(), a.height.Get(), map[string]string{"png": "PNG", "jpg": "JPEG"}[a.format.Get()], a.samples.Get())
						}).Style(style.FontSize(11), style.NoWrap(true))
					})
				}).OnClick(func() { p.page.Set("output") })
				ui.Show(func() bool { return p.status.Get() != "" }, func() {
					ui.Text(p.status).Tooltip(p.status.Get).Style(style.FontSize(11), style.NoWrap(true), style.Overflow(style.Clip))
				})
				ui.Show(s.renderBusy.Get, func() {
					ui.Button(tr("取消渲染")).OnClick(func() {
						if s.renderCancel != nil {
							s.renderCancel()
						}
					})
				})
				ui.Show(func() bool { return !s.renderBusy.Get() }, func() {
					reason := func() string { return tr(s.state.Get().Disabled["render:start"]) }
					ui.Button(tr("开始渲染")).Disabled(func() bool { return reason() != "" }).Tooltip(reason).Style(style.Height(32), style.FontWeight(600), style.TextColor(style.RGB(255, 255, 255)), style.Background(style.Palette.Accent), style.Radius(6)).OnClick(func() { s.renderCommand("start") })
				})
			})
		})
	})
}

func (s *nativeWorkspace) renderObjectSelect(name string, selection *ui.Signal[string]) {
	objects := ui.NewMemoFunc(func() []treeItem { return s.state.Get().RenderItems }, slices.Equal)
	ui.Dynamic(func() {
		items := objects.Get()
		pairs := []string{"", "全部可见对象"}
		for _, item := range items {
			pairs = append(pairs, item.ID, item.Label)
		}
		renderSelect(name, selection, pairs...)
	})
}

func (s *nativeWorkspace) renderAppearance(a *renderSetup) {
	renderSection("渲染外观")
	s.renderObjectSelect("应用到", a.target)
	ui.DynamicOn(a.target.Get, func(id string) {
		preset := ""
		if m := a.finishes[id]; m != nil {
			preset = m.ID
		}
		selected := ui.NewSignal(preset)
		pairs := []string{"", "沿用模型外观"}
		for _, m := range cad.StandardMaterials() {
			pairs = append(pairs, m.ID, m.NameZH)
		}
		renderSelect("外观库", selected, pairs...).OnChange(func() {
			m, ok := cad.ExactMaterial(selected.Peek())
			if !ok {
				delete(a.finishes, id)
				return
			}
			if m.IOR == 0 {
				m.IOR = 1.5
			}
			m.Opacity = 1
			a.finishes[id] = &m
		})
		ui.DynamicOn(selected.Get, func(_ string) {
			if m := a.finishes[id]; m != nil {
				renderColor("基础颜色", &m.Color)
				renderNumber("金属度", &m.Metalness, 0, 1, .01)
				renderNumber("粗糙度", &m.Roughness, 0, 1, .01)
				renderNumber("透明涂层", &m.Clearcoat, 0, 1, .01)
				renderNumber("透射率", &m.Transmission, 0, 1, .01)
				renderNumber("折射率", &m.IOR, 1, 3, .01)
			}
		})
	})
	renderHint("单个对象的外观优先于整体外观。这里的调整仅用于渲染图片。")
}

func (s *nativeWorkspace) renderMap(p *renderPanel, v *string, hdr bool) {
	file := renderValue(v)
	ui.Button(tr("选择图片…")).OnClick(func() { s.chooseStudioImage(p, file, hdr) })
	ui.Text(func() string {
		if file.Get() == "" {
			if hdr {
				return tr("HDR、JPEG 或 PNG 全景图")
			}
			return tr("JPEG 或 PNG 图片")
		}
		return filepath.Base(file.Get())
	}).Tooltip(file.Get).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.NoWrap(true), style.Overflow(style.Clip))
}

func (s *nativeWorkspace) renderControls(p *renderPanel, a *renderSetup, key string) {
	o := &a.options
	switch key {
	case "model":
		renderSection("渲染范围")
		only := renderValue(&o.Only)
		s.renderObjectSelect("模型", only)
		renderHint("从当前文档读取可见实体、曲面和零部件。辅助线、标注和选中高亮不参与出图。")
		line()
		renderSection("可见对象")
		ui.For(func() []treeItem { return s.state.Get().RenderItems }, func(v treeItem) treeItem { return v }, func(it treeItem) {
			flat(it.Label).Style(style.Height(28), style.Justify(style.Start), style.Padding(0, 7), style.Checked(style.Background(style.Palette.Accent.Alpha(.13)))).Checked(func() bool { return only.Get() == it.ID }).Children(func() {
				row().Children(func() {
					s.icon("viewOrient", 16)
					ui.Text(it.Label).Style(style.NoWrap(true), style.Overflow(style.Clip))
				})
			}).OnClick(func() {
				if only.Peek() == it.ID {
					only.Set("")
				} else {
					only.Set(it.ID)
				}
			})
		})
	case "material":
		s.renderAppearance(a)
	case "environment":
		renderSection("环境照明")
		env := renderValue(&o.Environment)
		renderSelect("环境", env, "studio", "柔光摄影棚", "daylight", "晴朗日光", "sunset", "日落暖光", "night", "夜景", "panorama", "全景环境图")
		ui.Show(func() bool { return env.Get() == "panorama" }, func() { s.renderMap(p, &o.Panorama, true) })
		renderNumber("亮度", &o.Brightness, 0, 20, .05)
		renderNumber("旋转角度 °", &o.Rotation, -360, 360, 1)
		line()
		renderSection("背景")
		bg := renderValue(&o.Background)
		renderSelect("背景类型", bg, "gradient", "渐变", "environment", "显示环境", "solid", "纯色", "backplate", "背板图片", "transparent", "透明背景").OnChange(func() {
			if bg.Peek() == "transparent" {
				a.format.Set("png")
			}
		})
		ui.Show(func() bool { return bg.Get() == "solid" }, func() { renderColor("背景颜色", &o.Color) })
		ui.Show(func() bool { return bg.Get() == "backplate" }, func() { s.renderMap(p, &o.Backplate, false) })
		ui.Show(func() bool { return bg.Get() == "transparent" }, func() { renderHint("透明背景使用 PNG 输出，并隐藏地面。") })
		ui.Button(tr("打开场景库")).OnClick(func() { p.page.Set("library") })
	case "library":
		renderSection("场景预设")
		for _, preset := range []struct {
			name, env, color         string
			angle, light, reflection float64
		}{
			{"柔光摄影棚", "studio", "#abbfd1", -38, 2.5, .13}, {"晴朗日光", "daylight", "#6aa8dc", -60, 3.7, .05}, {"日落暖光", "sunset", "#dc8e54", -102, 2.2, .26}, {"夜景轮廓", "night", "#36466e", 42, 1.2, .43},
		} {
			flat(tr(preset.name)).Style(style.Height(43), style.Padding(0, 10), style.Justify(style.Start), style.Background(style.Palette.Background), style.Radius(7)).Children(func() {
				row().Style(style.Gap(10)).Children(func() {
					ui.Box().Style(style.Width(26), style.Height(26), style.Radius(13), style.Background(style.Hex(preset.color)))
					ui.Text(tr(preset.name))
				})
			}).OnClick(func() {
				o.Environment, o.Azimuth, o.Key, o.Reflection = preset.env, preset.angle, preset.light, preset.reflection
				o.Rotation, o.Brightness, o.Ground, o.Background = 0, 1, true, "gradient"
				p.status.Set(tr("已应用 · ") + tr(preset.name))
				p.page.Set("environment")
			})
		}
		line()
		ui.Button(tr("浏览外观库")).OnClick(func() { p.page.Set("material") })
	case "light":
		renderSection("主光源")
		renderColor("光源颜色", &o.LightColor)
		renderNumber("强度", &o.Key, 0, 20, .05)
		renderNumber("方位角 °", &o.Azimuth, -360, 360, 1)
		renderNumber("仰角 °", &o.Elevation, -90, 90, 1)
		renderNumber("柔和度", &o.Softness, 0, 1, .01)
		line()
		renderSection("辅助光源")
		renderNumber("补光强度", &o.Fill, 0, 20, .05)
		renderNumber("轮廓光强度", &o.Rim, 0, 20, .05)
	case "floor":
		renderSection("接地与反射")
		ui.Checkbox(renderValue(&o.Ground), tr("启用地面"))
		renderNumber("地面反射", &o.Reflection, 0, 1, .01)
		line()
		renderSection("明暗关系")
		ui.Checkbox(renderValue(&o.Shadows), tr("主光源阴影"))
		renderNumber("环境光遮蔽", &o.Occlusion, 0, 1, .01)
	case "camera":
		renderSection("取景")
		views := []string{"current", "当前视口", "iso", "等轴测", "front", "前视", "back", "后视", "left", "左视", "right", "右视", "top", "上视", "bottom", "下视"}
		if o.Camera != nil {
			views = append(views, "saved", "已保存视角")
		}
		renderSelect("视角", renderValue(&o.View), views...)
		ui.Button(tr("保存当前视角")).OnClick(func() { s.renderCommand("capture") })
		line()
		renderSection("镜头")
		renderSelect("投影", renderValue(&o.Projection), "auto", "跟随视图", "perspective", "透视", "orthographic", "正交")
		fov := renderNumber("垂直视角 °", &o.FOV, 5, 120, .1)
		focal := ui.NewSignal(12 / math.Tan(o.FOV*math.Pi/360))
		renderField("焦距 mm", func() ui.Element { return ui.NumberInput(focal, 7, 274.8, .1) })
		ui.Watch(fov.Get, func(now, prev float64) {
			if v := 12 / math.Tan(now*math.Pi/360); prev != 0 && math.Abs(v-focal.Peek()) > 1e-6 {
				focal.Set(v)
			}
		})
		ui.Watch(focal.Get, func(now, prev float64) {
			if v := max(5, min(120, 360*math.Atan(12/now)/math.Pi)); prev != 0 && math.Abs(v-fov.Peek()) > 1e-6 {
				fov.Set(v)
			}
		})
		renderNumber("缩放", &o.Zoom, .1, 10, .05)
		renderNumber("相机滚转 °", &o.Roll, -180, 180, 1)
		renderHint("焦距按 24 mm 画幅高度换算。标准视角会自动适合画面。")
	case "lens":
		renderSection("景深")
		renderNumber("光圈直径 mm", &o.Aperture, 0, 500, .1)
		renderNumber("对焦距离 mm", &o.Focus, 0, 1000000, .1)
		renderHint("光圈直径为 0 时关闭景深。对焦距离为 0 时对准视图中心。")
		line()
		renderSection("双目立体图")
		renderNumber("眼距 mm", &o.Stereo, 0, 200, .1)
		renderHint("眼距大于 0 时左右并排输出。景深与立体图使用透视投影。")
	case "filter":
		renderSection("图像调整")
		renderSelect("滤镜", renderValue(&o.Filter), "natural", "自然", "warm", "暖色", "cool", "冷色", "mono", "黑白", "film", "胶片")
		renderNumber("曝光 EV", &o.Exposure, -10, 10, .1)
		renderNumber("饱和度", &o.Saturation, 0, 3, .05)
		renderNumber("暗角", &o.Vignette, 0, 1, .01)
	case "output":
		renderSection("分辨率")
		row().Children(func() {
			for _, size := range []struct {
				name string
				w, h float64
			}{{"720p", 1280, 720}, {"1080p", 1920, 1080}, {"4K", 3840, 2160}, {"方形", 2048, 2048}} {
				ui.Button(tr(size.name)).Style(style.Grow(1), style.Padding(5, 6)).OnClick(func() { a.width.Set(size.w); a.height.Set(size.h) })
			}
		})
		renderField("宽度 px", func() ui.Element { return ui.NumberInput(a.width, 64, 8192, 1) })
		renderField("高度 px", func() ui.Element { return ui.NumberInput(a.height, 64, 8192, 1) })
		ui.Button(tr("交换宽高")).OnClick(func() { w := a.width.Peek(); a.width.Set(a.height.Peek()); a.height.Set(w) })
		line()
		renderSection("图片质量")
		renderSelect("每像素采样", a.samples, "1", "1 · 草稿", "4", "4 · 标准", "9", "9 · 精细", "16", "16 · 高质量", "36", "36 · 超精细", "64", "64 · 最高")
		renderSelect("文件格式", a.format, "png", "PNG", "jpg", "JPEG")
		ui.Show(func() bool { return a.format.Get() == "jpg" }, func() {
			quality := ui.NewSignal(float64(o.Quality))
			ui.Watch(quality.Get, func(v, _ float64) { o.Quality = int(v) })
			renderField("JPEG 质量", func() ui.Element { return ui.NumberInput(quality, 1, 100, 1) })
		})
	}
}
