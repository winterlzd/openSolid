//go:build (darwin && !cgo) || (!windows && !linux && !darwin)

package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"slices"
	"strconv"
)

// Cross-compiled macOS debug binaries can omit the AppKit bridge.
func (s *nativeWorkspace) settingsPresenter(*mygo.Window) func([]settingsPage) map[string]string {
	return func(pages []settingsPage) map[string]string {
		s.fallback.open(pages)
		return nil
	}
}

type settingsFallback struct {
	visible *ui.Signal[bool]
	pages   []settingsPage
}

func (f *settingsFallback) open(pages []settingsPage) {

	f.pages = slices.Clone(pages)
	for i := range pages {
		f.pages[i].Rows = slices.Clone(pages[i].Rows)
	}
	f.visible.Set(true)
}
func (f *settingsFallback) draw(s *nativeWorkspace) {

	f.visible = ui.NewSignal(false)
	ui.Dialog(f.visible, func(panel ui.Element) {
		panel.Style(style.MaxWidth(760))
		index := ui.NewSignal(0)
		values := map[string]*ui.Signal[string]{}
		for _, p := range f.pages {
			for _, r := range p.Rows {
				values[r.Key] = ui.NewSignal(r.Value)
			}
		}
		ui.Column().Style(style.Width(700), style.Height(460), style.Padding(14)).Children(func() {
			ui.Row().Style(style.Grow(1), style.Gap(18)).Children(func() {
				ui.Column().Style(style.Width(150), style.Gap(4)).Children(func() {
					for i, p := range f.pages {
						ui.Button(p.Title).Disabled(func() bool { return index.Get() == i }).OnClick(func() {
							index.Set(i)
						})
					}
				})
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(14)).Children(func() {
					ui.DynamicOn(index.Get, func(i int) {
						p := f.pages[i]
						ui.Text(p.Title).Style(style.FontWeight(style.Bold), style.FontSize(17))
						for _, r := range p.Rows {
							v := values[r.Key]
							ui.Show(func() bool { dep := values[r.Requires]; return dep == nil || dep.Get() == r.When }, func() {
								switch r.Kind {
								case "check":
									on := ui.NewSignal(false)
									ui.Watch(v.Get, func(x, _ string) { on.Set(x == "true") })
									ui.Checkbox(on, r.Label).Disabled(r.Disabled).OnChange(func() { v.Set(strconv.FormatBool(on.Peek())) })
								case "select":
									row().Children(func() { ui.Text(r.Label).Style(style.Width(180)); choose(v.Get, r.IDs, r.Labels, v.Set) })
								case "text":
									ui.TextInput(v).Placeholder(r.Label)
								}
							})
						}
						ui.Text(p.Note).Style(style.TextColor(style.Palette.TextMuted))
					})
				})
			})
			reset := func(all bool) {
				for i, p := range f.pages {
					if all || i == index.Peek() {
						for _, r := range p.Rows {
							if !r.Disabled {
								values[r.Key].Set(r.Reset)
							}
						}
					}
				}
			}
			row().Children(func() {
				ui.Button(tr("重置本页")).OnClick(func() { reset(false) })
				ui.Button(tr("全部重置")).OnClick(func() { reset(true) })
				ui.Spacer()
				ui.Button(tr("取消")).OnClick(func() { f.visible.Set(false) })
				ui.PrimaryButton(tr("确定")).OnClick(func() {
					changes := map[string]string{}
					for _, p := range f.pages {
						for _, r := range p.Rows {
							if v := values[r.Key].Peek(); !r.Disabled && v != r.Value {
								changes[r.Key] = v
							}
						}
					}
					f.visible.Set(false)
					if len(changes) > 0 {
						s.send("settings", "", changes)
					}
				})
			})
		})
	})
}
