package main

import (
	"html"
	"log"
	"slices"
	"strconv"
	"sync"

	"github.com/ebitengine/purego"
)

// MyGo owns the GTK 3 event loop. Reuse its loaded library, including on
// machines without GTK development headers or a C compiler.
var settingsGTK = sync.OnceValue(func() uintptr {
	lib, err := purego.Dlopen("libgtk-3.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		log.Print(err)
	}
	return lib
})

func gtkFunc[T any](name string) T {
	var f T
	purego.RegisterLibFunc(&f, settingsGTK(), "gtk_"+name)
	return f
}

// Keep a single callback trampoline for the lifetime of the app. Signal
// handlers run only on the GTK thread and die with their controls.
var gtkUpdates = map[uintptr]func(){}
var gtkChanged = sync.OnceValue(func() uintptr {
	return purego.NewCallback(func(control, data uintptr) uintptr {
		if update := gtkUpdates[control]; update != nil {
			update()
		}
		return 0
	})
})

func systemSettings(owner uintptr, pages []settingsPage) map[string]string {
	if settingsGTK() == 0 {
		return nil
	}
	dialog := gtkFunc[func() uintptr]("dialog_new")()
	defer gtkFunc[func(uintptr)]("widget_destroy")(dialog)
	gtkFunc[func(uintptr, string)]("window_set_title")(dialog, "openSolid 设置")
	gtkFunc[func(uintptr, uintptr)]("window_set_transient_for")(dialog, owner)
	gtkFunc[func(uintptr, int32, int32)]("window_set_default_size")(dialog, 760, 510)
	content := gtkFunc[func(uintptr) uintptr]("dialog_get_content_area")(dialog)
	box := gtkFunc[func(int32, int32) uintptr]("box_new")
	pack := gtkFunc[func(uintptr, uintptr, bool, bool, uint32)]("box_pack_start")
	width := gtkFunc[func(uintptr, int32, int32)]("widget_set_size_request")
	label := gtkFunc[func(string) uintptr]("label_new")
	align := gtkFunc[func(uintptr, float32)]("label_set_xalign")
	markup := gtkFunc[func(uintptr, string)]("label_set_markup")
	setCheck := gtkFunc[func(uintptr, bool)]("toggle_button_set_active")
	getCheck := gtkFunc[func(uintptr) bool]("toggle_button_get_active")
	setIndex := gtkFunc[func(uintptr, int32)]("combo_box_set_active")
	getIndex := gtkFunc[func(uintptr) int32]("combo_box_get_active")
	setText := gtkFunc[func(uintptr, string)]("entry_set_text")
	getText := gtkFunc[func(uintptr) string]("entry_get_text")
	sensitive := gtkFunc[func(uintptr, bool)]("widget_set_sensitive")
	var connect func(uintptr, string, uintptr, uintptr, uintptr, uint32) uintptr
	purego.RegisterLibFunc(&connect, settingsGTK(), "g_signal_connect_data")
	layout := box(0, 0)
	pack(content, layout, true, true, 0)
	stack := gtkFunc[func() uintptr]("stack_new")()
	sidebar := gtkFunc[func() uintptr]("stack_sidebar_new")()
	gtkFunc[func(uintptr, uintptr)]("stack_sidebar_set_stack")(sidebar, stack)
	width(sidebar, 170, -1)
	pack(layout, sidebar, false, true, 0)
	pack(layout, stack, true, true, 0)
	controls := map[string]uintptr{}
	previews := map[string]uintptr{}
	read := func(r settingRow) string {
		widget := controls[r.Key]
		switch r.Kind {
		case "check":
			return strconv.FormatBool(getCheck(widget))
		case "select":
			if i := getIndex(widget); i >= 0 && int(i) < len(r.IDs) {
				return r.IDs[i]
			}
			return r.Value
		default:
			return getText(widget)
		}
	}
	write := func(r settingRow, v string) {
		widget := controls[r.Key]
		switch r.Kind {
		case "check":
			setCheck(widget, v == "true")
		case "select":
			setIndex(widget, int32(slices.Index(r.IDs, v)))
		default:
			setText(widget, v)
		}
	}
	for i, p := range pages {
		pane := box(1, 12)
		gtkFunc[func(uintptr, uint32)]("container_set_border_width")(pane, 22)
		gtkFunc[func(uintptr, uintptr, string, string)]("stack_add_titled")(stack, pane, strconv.Itoa(i), p.Title)
		heading := label("")
		align(heading, 0)
		markup(heading, "<big><b>"+html.EscapeString(p.Title)+"</b></big>")
		pack(pane, heading, false, true, 5)
		for _, r := range p.Rows {
			line := box(0, 12)
			pack(pane, line, false, true, 0)
			var widget uintptr
			if r.Kind == "check" {
				widget = gtkFunc[func(string) uintptr]("check_button_new_with_label")(r.Label)
			} else {
				caption := label(r.Label)
				align(caption, 0)
				pack(line, caption, true, true, 0)
				if r.Kind == "select" {
					widget = gtkFunc[func() uintptr]("combo_box_text_new")()
					appendText := gtkFunc[func(uintptr, string)]("combo_box_text_append_text")
					for _, name := range r.Labels {
						appendText(widget, name)
					}
				} else {
					widget = gtkFunc[func() uintptr]("entry_new")()
				}
				width(widget, 210, -1)
				gtkFunc[func(uintptr, uintptr)]("label_set_mnemonic_widget")(caption, widget)
			}
			pack(line, widget, false, true, 0)
			controls[r.Key] = widget
			write(r, r.Value)
			if r.Kind == "text" {
				preview := label("")
				align(preview, 0)
				previews[r.Requires] = preview
				pack(pane, preview, false, true, 3)
			}
		}
		note := label(p.Note)
		align(note, 0)
		gtkFunc[func(uintptr, bool)]("label_set_line_wrap")(note, true)
		gtkFunc[func(uintptr, int32)]("label_set_max_width_chars")(note, 40)
		pack(pane, note, false, true, 6)
		refresh := func() {
			values := map[string]string{}
			for _, r := range p.Rows {
				values[r.Key] = read(r)
			}
			for _, r := range p.Rows {
				sensitive(controls[r.Key], !r.Disabled && (r.Requires == "" || values[r.Requires] == r.When))
				if preview := previews[r.Requires]; preview != 0 && r.Kind == "text" {
					family := map[string]string{"custom": values[r.Key], "heiti": "Sans", "mono": "Monospace", "songti": "Serif", "kaiti": "KaiTi", "fangsong": "FangSong, Serif", "system": "Sans"}[values[r.Requires]]
					markup(preview, `<span font_family="`+html.EscapeString(family)+`" size="large">前视基准面  ·  Ø28.00 ±0.05  ·  剖面 A-A</span>`)
				}
			}
		}
		refresh()
		for _, r := range p.Rows {
			widget := controls[r.Key]
			gtkUpdates[widget] = refresh
			defer delete(gtkUpdates, widget)
			signal := "changed"
			if r.Kind == "check" {
				signal = "toggled"
			}
			connect(widget, signal, gtkChanged(), 0, 0, 0)
		}
	}
	for i, name := range []string{"重置本页", "全部重置", "取消", "确定"} {
		gtkFunc[func(uintptr, string, int32) uintptr]("dialog_add_button")(dialog, name, int32(i+1))
	}
	gtkFunc[func(uintptr, int32)]("dialog_set_default_response")(dialog, 4)
	gtkFunc[func(uintptr)]("widget_show_all")(dialog)
	for {
		switch response := gtkFunc[func(uintptr) int32]("dialog_run")(dialog); response {
		case 1, 2:
			name := gtkFunc[func(uintptr) string]("stack_get_visible_child_name")(stack)
			for i, p := range pages {
				if response == 2 || strconv.Itoa(i) == name {
					for _, r := range p.Rows {
						if !r.Disabled {
							write(r, r.Reset)
						}
					}
				}
			}
		case 4:
			result := map[string]string{}
			for _, p := range pages {
				for _, r := range p.Rows {
					result[r.Key] = read(r)
				}
			}
			return result
		default:
			return nil
		}
	}
}
