package main

import (
	_ "embed"
	"log"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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
	if value, ok := workspaces.Load(w); ok && value.(*nativeWorkspace).blurDisabled {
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
	if s.blurDisabled != disabled {
		s.blurDisabled = disabled
		if s.window != nil {
			setWorkspaceBackdrop(s.window, windowBackdrop(reduceWindowTransparency()))
		}
	}
	minutes, _ := strconv.Atoi(values["recoveryMinutes"])
	svc.setRecoveryOptions(minutes, values["backup"] != "false")
}

func (s *nativeWorkspace) modals(c *ui.Context) {
	_, height := c.Size()
	s.fallback.draw(c, s)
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
