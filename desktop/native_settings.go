package main

import (
	_ "embed"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"log"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
)

//go:embed src/assets/fonts/ZhuqueFangsong-Regular.ttf
var fangSong []byte
var registerWorkspaceFonts = sync.OnceFunc(func() {
	if err := ui.RegisterFont(fangSong, "openSolidFangSong"); err != nil {
		log.Print(err)
	}
})

var installedFonts = sync.OnceValue(func() map[string]string {
	m := map[string]string{}
	for _, f := range ui.FontFamilies() {
		m[strings.ToLower(f.Name)] = f.Name
	}
	return m
})

func choose(model func() string, ids, labels []string, change func(string)) {
	display := ui.NewSignal("")
	ui.Watch(model, func(v, _ string) {
		if i := slices.Index(ids, v); i >= 0 {
			v = labels[i]
		}
		display.Set(v)
	})
	ui.Select(display, labels).Style(style.Grow(1), style.MinWidth(0)).OnChange(func() {
		if i := slices.Index(labels, display.Peek()); i >= 0 {
			change(ids[i])
		}
	})
}

type settingsPage struct {
	Title, Icon, Note string
	Rows              []settingRow
}

type settingRow struct {
	Key, Label, Kind, Value, Reset, Requires, When string
	IDs, Labels                                    []string
	Disabled                                       bool
}

func (s *nativeWorkspace) openSettings() {
	if s.settingsOpen || len(s.settings) == 0 || s.showSettings == nil {
		return
	}
	s.settingsOpen = true
	show := func() {
		defer func() { s.settingsOpen = false }()
		if s.window != nil && s.window.IsDestroyed() {
			return
		}
		pages := s.settings
		result := s.showSettings(pages)
		// Only send edits, preserving unrelated changes from other windows.
		changes := make(map[string]string)
		for _, page := range pages {
			for _, row := range page.Rows {
				if value, ok := result[row.Key]; ok && !row.Disabled && value != row.Value {
					changes[row.Key] = value
				}
			}
		}
		if len(changes) > 0 && (s.window == nil || !s.window.IsDestroyed()) {
			s.send("settings", "", changes)
		}
	}
	// OS dialogs run a nested event loop. Leave the current UI frame first.
	if s.window != nil {
		s.window.Update(show)
	} else {
		show()
	}
}

func reduceWindowTransparency() bool {
	p := mygo.Theme.Preferences()
	return p.ReduceTransparency || p.HighContrast
}

func setWorkspaceBackdrop(w *mygo.Window, v mygo.Vibrancy) {
	if value, ok := workspaces.Load(w); ok && value.(*nativeWorkspace).blurDisabled.Peek() {
		v = mygo.VibrancyNone
	}
	w.SetVibrancy(v)
}

func (s *nativeWorkspace) applyPreferences(svc *Solid, pages []settingsPage) {
	values := map[string]string{}
	for i, page := range pages {
		for j := range page.Rows {
			r := &page.Rows[j]
			if len(r.IDs) != len(r.Labels) {
				return
			}
			values[r.Key] = r.Value
			if r.Key == "windowBlur" && !supportsWindowBlur() {
				r.Disabled = true
				r.Value = "false"
				pages[i].Note = "当前系统不支持窗口背景模糊，工作区使用不透明背景。"
			}
		}
		if runtime.GOOS != "darwin" {
			pages[i].Rows = slices.DeleteFunc(page.Rows, func(r settingRow) bool { return r.Key == "controls.motionBlur" })
		}
	}
	s.settings = pages
	appReg.mu.Lock()
	menu := appReg.menu
	appReg.mu.Unlock()
	if menu != nil {
		if item := menu.ItemByID("style." + values["displayStyle"]); item != nil && !item.IsChecked() {
			item.SetChecked(true)
		}
	}
	disabled := values["windowBlur"] == "false"
	if s.blurDisabled.Peek() != disabled {
		s.blurDisabled.Set(disabled)
		if s.window != nil {
			setWorkspaceBackdrop(s.window, windowBackdrop(reduceWindowTransparency()))
		}
	}
	minutes, _ := strconv.Atoi(values["recoveryMinutes"])
	svc.setRecoveryOptions(minutes, values["backup"] != "false")
}

func (s *nativeWorkspace) modals() {
	c := ui.Current()
	height := func() style.Length { return style.Px(min(c.Size().Get().Height-100, 480)) }
	s.fallback.draw(s)

	ui.Dialog(s.searchOpen, func(panel ui.Element) {
		ui.Column().Style(style.Width(430), style.Height(height), style.Gap(10)).Children(func() {
			ui.TextInput(s.query).Placeholder("搜索命令…").AutoFocus()
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
				ui.Dynamic(func() {
					catalog := s.catalog.Get()
					query := strings.ToLower(s.query.Get())
					seen := map[string]bool{}
					for _, tab := range []string{"features", "sketch", "sheetMetal", "weldments", "evaluate", "dimxpert", "surfaces", "assembly", "drawingLayout", "annotation", "sheetFormat", "view"} {
						for _, group := range catalog.Groups[tab] {
							for _, item := range group.Items {
								list := item.Stack
								if len(list) == 0 {
									list = []commandSpec{item}
								}
								for _, a := range list {
									if seen[a.ID] || !strings.Contains(strings.ToLower(a.Label+" "+a.ID), query) {
										continue
									}
									seen[a.ID] = true
									reason := s.state.Get().Disabled[a.ID]
									ui.Button(catalog.Labels[tab] + "  ·  " + a.Label).Disabled(reason != "").Tooltip(reason).OnClick(func() {
										s.searchOpen.Set(false)
										s.run(a.ID)
									})
								}
							}
						}
					}
				})
			})
		})
	})
	ui.Dialog(s.newOpen, func(panel ui.Element) {
		ui.Column().Style(style.Width(340), style.Padding(16), style.Gap(10)).Children(func() {
			ui.Text("新建文档").Style(style.FontWeight(style.Bold))
			for i, name := range []string{"零件", "装配体", "工程图"} {
				ui.Button(name).OnClick(func() {
					s.newOpen.Set(false)
					s.send("new", []string{"part", "assembly", "drawing"}[i], nil)
				})
			}

			ui.Show(func() bool { return s.state.Get().DocType == "part" }, func() {
				ui.Button("从当前零件生成装配体").OnClick(func() { s.newOpen.Set(false); s.run("doc:makeAssembly") })
			})
			ui.Show(func() bool { return s.state.Get().DocType != "drawing" }, func() {
				ui.Button("从当前文档生成工程图").OnClick(func() { s.newOpen.Set(false); s.run("doc:makeDrawing") })
			})
			ui.Button("取消").OnClick(func() {
				s.newOpen.Set(false)
			})
		})
	})
	// DialogFor also clears the signal on Escape or a backdrop click.
	// Reply once for every closed prompt, including those dismissals.
	var choice string
	ui.Watch(s.dialog.Get, func(next, prev *prompt) {
		if prev != nil {
			s.send("reply", choice, prev)
		}
		choice = ""
	})
	ui.DialogFor(s.dialog, func(p *prompt, panel ui.Element) {
		value := ui.NewSignal(p.Value)
		reply := func(id string) { choice = id; p.Value = value.Peek(); s.dialog.Set(nil) }
		ui.ScrollView().Style(style.Width(420), style.MaxHeight(height), style.Gap(12), style.Padding(16)).Children(func() {
			ui.Text(p.Title).Style(style.FontWeight(style.Bold))
			if p.Text != "" {
				ui.Text(p.Text)
			}
			if p.Input {
				ui.TextInput(value).OnSubmit(func() { reply("ok") }).AutoFocus()
			}
			for _, a := range p.Choices {
				ui.Button(a.Label).OnClick(func() { reply(a.ID) })
			}
			ui.Button("取消").OnClick(func() { reply("") })
		})
	})
}
