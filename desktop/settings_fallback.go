//go:build (darwin && !cgo) || (!windows && !linux && !darwin)

package main

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Cross-compiled macOS debug binaries can omit the AppKit bridge.
func (s *nativeWorkspace) settingsPresenter(*mygo.Window) func([]settingsPage) map[string]string {
	return func(pages []settingsPage) map[string]string {
		s.fallback.open(pages)
		return nil
	}
}

type settingsFallback struct {
	visible bool
	pages   []settingsPage
	index   int
}

func (f *settingsFallback) open(pages []settingsPage) {
	f.visible = true
	f.pages = slices.Clone(pages)
	for i := range pages {
		f.pages[i].Rows = slices.Clone(pages[i].Rows)
	}
}
func (f *settingsFallback) draw(c *ui.Context, s *nativeWorkspace) {
	ui.Modal(c, &f.visible, func() {
		ui.Column(c).Size(700, 460).Padding(14).Children(func() {
			ui.Row(c).Grow(1).Gap(18).Children(func() {
				ui.Column(c).Width(150).Gap(4).Children(func() {
					for i, p := range f.pages {
						if ui.Button(c, p.Title).Disabled(f.index == i).Clicked() {
							f.index = i
						}
					}
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(14).Children(func() {
					p := f.pages[f.index]
					ui.Text(c, p.Title).Bold().FontSize(17)
					for j := range p.Rows {
						r := &p.Rows[j]
						if slices.ContainsFunc(p.Rows, func(other settingRow) bool { return other.Key == r.Requires && other.Value != r.When }) {
							continue
						}
						switch r.Kind {
						case "check":
							v := r.Value == "true"
							if ui.Checkbox(c, &v, r.Label).Disabled(r.Disabled).Changed() {
								r.Value = strconv.FormatBool(v)
							}
						case "select":
							row(c).Children(func() { ui.Text(c, r.Label).Width(180); choose(c, &r.Value, r.IDs, r.Labels) })
						case "text":
							ui.TextInput(c, &r.Value).Placeholder(r.Label)
						}
					}
					ui.Text(c, p.Note).TextColor(c.Theme().TextMuted)
				})
			})
			row(c).Children(func() {
				page, all := ui.Button(c, "重置本页").Clicked(), ui.Button(c, "全部重置").Clicked()
				ui.Spacer(c)
				if ui.Button(c, "取消").Clicked() {
					f.visible = false
				}
				ok := ui.PrimaryButton(c, "确定").Clicked()
				values := map[string]string{}
				for i, p := range f.pages {
					for j := range p.Rows {
						r := &p.Rows[j]
						if all || page && i == f.index {
							r.Value = r.Reset
						}
						values[r.Key] = r.Value
					}
				}
				if ok {
					f.visible = false
					s.send("settings", "", values)
				}
			})
		})
	})
}
