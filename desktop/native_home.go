package main

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const projectURL = "https://github.com/winterlzd/openSolid"

type homeHistory struct {
	documents []recentDocument
	folders   []string
}

type homeDialog struct {
	open, busy *ui.Signal[bool]
	history    *ui.Signal[*homeHistory]
	problem    *ui.Signal[string]
	request    int
}

func newHomeDialog() homeDialog {
	return homeDialog{open: ui.NewSignal(false), busy: ui.NewSignal(false), history: ui.NewSignal(&homeHistory{}), problem: ui.NewSignal("")}
}

func (s *nativeWorkspace) showHome() {
	h := &s.home
	h.problem.Set("")
	h.open.Set(true)
	h.request++
	request, w, svc := h.request, s.window, appReg.svc
	if w == nil || svc == nil {
		return
	}
	go func() {
		documents, folders := svc.recentDocuments()
		w.Update(func() {
			if h.request == request {
				h.history.Set(&homeHistory{documents, folders})
			}
		})
	}()
}

func (s *nativeWorkspace) homeOpenFile(dir string, item recentDocument) {
	h := &s.home
	w, svc := s.window, appReg.svc
	if h.busy.Peek() || w == nil || svc == nil {
		return
	}
	h.problem.Set("")
	h.busy.Set(true)
	go func() {
		var err error
		if item.Path == "" && item.RecoveryID == "" {
			item.Path, err = svc.pickDocumentIn(dir)
		}
		chosen := item.Path != "" || item.RecoveryID != ""
		if err == nil && chosen {
			finish := beginFileOpen(w)
			_, err = svc.openRecent(item)
			finish()
		}
		w.Update(func() {
			h.busy.Set(false)
			if err != nil {
				h.open.Set(true)
				h.problem.Set(tr("打开失败 · ") + err.Error())
			} else if chosen {
				h.open.Set(false)
			}
		})
	}()
}

func homeDocIcon(kind DocKind) string {
	switch kind {
	case DocKindAssembly:
		return "assemblyDoc"
	case DocKindDrawing:
		return "drawingDoc"
	}
	return "viewOrient"
}

func homeHeading(label string) {
	ui.Text(label).Style(style.FontSize(13), style.FontWeight(600), style.NoWrap(true))
}

func homeDate(at time.Time) string {
	local := at.Local()
	if local.Format("2006-01-02") == time.Now().Format("2006-01-02") {
		return local.Format(tr("今天 15:04"))
	}
	return local.Format("2006/01/02  15:04")
}

func (s *nativeWorkspace) homeDocumentRow(doc recentDocument) {
	path := filepath.Dir(doc.Path)
	if doc.RecoveryID != "" {
		path = tr("自动恢复副本")
		if doc.Backup {
			path = tr("上次保存的版本")
		}
	}
	flat(doc.Title).Tooltip(path).Disabled(s.home.busy.Get).Style(style.Height(46), style.NoShrink(true), style.Padding(0, 12), style.Radius(7)).Children(func() {
		row().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
			s.icon(homeDocIcon(doc.Kind), 24)
			ui.Column().Style(style.Width(0), style.Grow(1), style.Gap(2), style.Overflow(style.Clip)).Children(func() {
				ui.Text(doc.Title).Style(style.NoWrap(true), style.FontWeight(500), style.FontSize(13))
				ui.Text(path).Style(style.NoWrap(true), style.FontSize(10.5), style.TextColor(style.Palette.TextMuted))
			})
			if doc.RecoveryID != "" {
				badge := tr("恢复")
				if doc.Backup {
					badge = tr("恢复 · 备份")
				}
				ui.Text(badge).Style(style.Background(style.Hex("#ffe6ad")), style.TextColor(style.Hex("#774809")), style.FontWeight(600), style.FontSize(11), style.Padding(3, 8), style.Radius(5))
			}
			ui.Text(homeDate(doc.Time)).Style(style.TextColor(style.Palette.TextMuted), style.FontSize(11), style.NoWrap(true))
		})
	}).OnClick(func() { s.homeOpenFile("", doc) })
}

func (s *nativeWorkspace) homeActions() {
	row().Style(style.Gap(12), style.NoShrink(true)).Children(func() {
		for _, item := range []commandSpec{{ID: "part", Label: "零件", Icon: "viewOrient"}, {ID: "assembly", Label: "装配体", Icon: "assemblyDoc"}, {ID: "drawing", Label: "工程图", Icon: "drawingDoc"}, {ID: "open", Label: "打开…", Icon: "open"}} {
			open := item.ID == "open"
			label := tr("新建" + item.Label)
			if open {
				label = tr("打开文档")
			}
			b := flat(label).Disabled(s.home.busy.Get).Style(style.Width(0), style.Grow(1), style.Height(65), style.Radius(10), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Hover(style.Background(style.Palette.Accent.Alpha(.12)), style.BorderColor(style.Palette.Accent)))
			if open {
				b.Style(style.Background(style.Palette.Accent.Alpha(.1)), style.BorderColor(style.Palette.Accent.Alpha(.38)), style.TextColor(style.Palette.Accent))
			}
			b.Children(func() {
				row().Style(style.Gap(10)).Children(func() {
					s.icon(item.Icon, 31)
					ui.Text(tr(item.Label)).Style(style.FontSize(14), style.FontWeight(600))
				})
			}).OnClick(func() {
				if open {
					s.homeOpenFile("", recentDocument{})
					return
				}
				s.send("new", item.ID, nil)
			})
		}
	})
}

func (s *nativeWorkspace) homeFooter() {
	line()
	ui.Row().Style(style.Gap(22), style.Height(90), style.NoShrink(true)).Children(func() {
		ui.Column().Style(style.Width(0), style.Grow(1), style.Gap(6)).Children(func() {
			homeHeading(tr("最近文件夹"))
			ui.DynamicOn(s.home.history.Get, func(data *homeHistory) {
				if len(data.folders) == 0 {
					ui.Text(tr("暂无最近文件夹")).Style(style.TextColor(style.Palette.TextMuted), style.Padding(6, 0))
					return
				}
				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
					for _, path := range data.folders {
						flat(path).Disabled(s.home.busy.Get).Style(style.Justify(style.Start), style.Height(27), style.NoShrink(true), style.Padding(0, 5)).Children(func() {
							row().Style(style.Gap(7), style.Width(style.Fill), style.Overflow(style.Clip)).Children(func() {
								s.icon("folder", 17)
								ui.Text(filepath.Base(path)).Style(style.FontWeight(500), style.NoWrap(true))
								ui.Text(filepath.Dir(path)).Style(style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
							})
						}).OnClick(func() { s.homeOpenFile(path, recentDocument{}) })
					}
				})
			})
		})
		separator(80)
		ui.Column().Style(style.Width(220), style.Gap(6)).Children(func() {
			homeHeading(tr("资源"))
			flat(tr("GitHub 项目")).Tooltip(projectURL).Style(style.Height(29), style.Justify(style.Start), style.TextColor(style.Palette.Accent)).Children(func() {
				ui.Text("openSolid  ·  GitHub  ↗").Style(style.FontSize(12.5), style.FontWeight(500))
			}).OnClick(func() {
				if err := mygo.Shell.OpenExternal(projectURL); err != nil {
					s.home.problem.Set(err.Error())
				}
			})
		})
	})
}

func (s *nativeWorkspace) homeView() {
	c, h := ui.Current(), &s.home
	ui.DialogBase(h.open, func(back, panel ui.Element) {
		back.Style(style.Background(style.RGBA(12, 22, 38, .31)))
		panel.Label(tr("openSolid 主页")).Style(style.Width(func() style.Length { return style.Px(min(854, c.Size().Get().Width-56)) }), style.Height(func() style.Length { return style.Px(min(624, c.Size().Get().Height-70)) }), style.Background(style.Palette.Background), style.Radius(16), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Padding(20, 26), style.Gap(12))
		recent := ui.NewSignal(false)
		query := ui.NewSignal("")
		row().Style(style.Height(35), style.NoShrink(true), style.Gap(10)).Children(func() {
			s.icon("logo", 30)
			ui.Text("openSolid").Style(style.FontWeight(700), style.FontSize(20), style.Padding(0, 12, 0, 0))
			separator(19)
			for i, title := range []string{"主页", "最近"} {
				flat(tr(title)).Checked(func() bool { return recent.Get() == (i == 1) }).Style(style.Height(29), style.Padding(0, 14), style.Radius(7), style.TextColor(style.Palette.TextMuted), style.Checked(style.Background(style.Palette.Accent.Alpha(.13)), style.TextColor(style.Palette.Accent))).Children(func() { ui.Text(tr(title)).Style(style.FontSize(13), style.FontWeight(600)) }).OnClick(func() { recent.Set(i == 1) })
			}
			ui.Spacer()
			flat(tr("设置")).Style(style.Width(29), style.Height(29)).Children(func() { s.icon("settings", 17) }).OnClick(s.openSettings)
			flat(tr("关闭主页")).Style(style.Width(29), style.Height(29)).Children(func() { ui.Text("×").Style(style.FontSize(19), style.TextColor(style.Palette.TextMuted)) }).OnClick(func() { h.open.Set(false) })
		})
		line()
		ui.Show(func() bool { return !recent.Get() }, func() { homeHeading(tr("新建")); s.homeActions() })
		row().Style(style.Height(27), style.NoShrink(true)).Children(func() {
			homeHeading(tr("最近文档"))
			ui.Spacer()
			ui.Show(recent.Get, func() { ui.TextInput(query).Placeholder(tr("搜索名称或路径")).Style(style.Width(230)) })
			ui.Show(func() bool { return !recent.Get() }, func() {
				flat(tr("全部查看")).Style(style.Height(25), style.Padding(0, 7), style.TextColor(style.Palette.Accent)).Children(func() { ui.Text(tr("全部查看 ›")) }).OnClick(func() { recent.Set(true) })
			})
		})
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Radius(9), style.BorderColor(style.Palette.Border), style.BorderWidth(1), style.Background(style.Palette.Surface.Alpha(.45)), style.Padding(5)).Children(func() {
			ui.Dynamic(func() {
				docs := h.history.Get().documents
				if recent.Get() && strings.TrimSpace(query.Get()) != "" {
					search := strings.ToLower(strings.TrimSpace(query.Get()))
					var matches []recentDocument
					for _, doc := range docs {
						if strings.Contains(strings.ToLower(doc.Title+" "+doc.Path), search) {
							matches = append(matches, doc)
						}
					}
					docs = matches
				}
				if len(docs) == 0 {
					ui.Column().Style(style.Grow(1), style.Gap(10), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						s.icon("historyEmpty", 58)
						msg := "暂无最近文档"
						if len(h.history.Peek().documents) > 0 {
							msg = "没有匹配的文档"
						}
						ui.Text(tr(msg)).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
					})
					return
				}
				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
					for _, doc := range docs {
						s.homeDocumentRow(doc)
					}
				})
			})
		})
		ui.Show(func() bool { return !recent.Get() }, s.homeFooter)
		ui.Show(func() bool { return h.problem.Get() != "" }, func() {
			ui.Text(h.problem).Style(style.TextColor(style.Hex("#da6548")), style.NoWrap(true), style.Overflow(style.Clip)).Tooltip(h.problem.Get)
		})
	})
}
