package main

import (
	"html"
	"log"
	"slices"
	"strconv"
	"sync"

	"github.com/ebitengine/purego"
)

// MyGo owns the GTK 4 event loop. Reuse its loaded library, including on
// machines without GTK development headers or a C compiler.
var settingsGTK = sync.OnceValue(func() uintptr {
	lib, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_LOCAL)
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

// GTK 4 reports responses asynchronously. Keep native events flowing while
// the settings presenter waits for a response, including the window close.
var gtkResponses = map[uintptr]int32{}
var gtkResponse = sync.OnceValue(func() uintptr {
	return purego.NewCallback(func(dialog uintptr, response int32, data uintptr) uintptr {
		gtkResponses[dialog] = response
		return 0
	})
})

func systemSettings(owner uintptr, pages []settingsPage) map[string]string {
	if settingsGTK() == 0 {
		return nil
	}
	dialog := gtkFunc[func() uintptr]("dialog_new")()
	defer delete(gtkResponses, dialog)
	defer gtkFunc[func(uintptr)]("window_destroy")(dialog)
	gtkFunc[func(uintptr, bool)]("window_set_modal")(dialog, true)
	gtkFunc[func(uintptr, bool)]("window_set_hide_on_close")(dialog, true)
	gtkFunc[func(uintptr, string)]("window_set_title")(dialog, tr("openSolid 设置"))
	gtkFunc[func(uintptr, uintptr)]("window_set_transient_for")(dialog, owner)
	gtkFunc[func(uintptr, int32, int32)]("window_set_default_size")(dialog, 760, 510)
	content := gtkFunc[func(uintptr) uintptr]("dialog_get_content_area")(dialog)
	box := gtkFunc[func(int32, int32) uintptr]("box_new")
	appendChild := gtkFunc[func(uintptr, uintptr)]("box_append")
	expandX := gtkFunc[func(uintptr, bool)]("widget_set_hexpand")
	expandY := gtkFunc[func(uintptr, bool)]("widget_set_vexpand")
	margin := func(widget uintptr, size int32) {
		for _, side := range []string{"top", "bottom", "start", "end"} {
			gtkFunc[func(uintptr, int32)]("widget_set_margin_"+side)(widget, size)
		}
	}
	width := gtkFunc[func(uintptr, int32, int32)]("widget_set_size_request")
	label := gtkFunc[func(string) uintptr]("label_new")
	align := gtkFunc[func(uintptr, float32)]("label_set_xalign")
	markup := gtkFunc[func(uintptr, string)]("label_set_markup")
	setCheck := gtkFunc[func(uintptr, bool)]("check_button_set_active")
	getCheck := gtkFunc[func(uintptr) bool]("check_button_get_active")
	setIndex := gtkFunc[func(uintptr, int32)]("combo_box_set_active")
	getIndex := gtkFunc[func(uintptr) int32]("combo_box_get_active")
	setText := gtkFunc[func(uintptr, string)]("editable_set_text")
	getText := gtkFunc[func(uintptr) string]("editable_get_text")
	sensitive := gtkFunc[func(uintptr, bool)]("widget_set_sensitive")
	var connect func(uintptr, string, uintptr, uintptr, uintptr, uint32) uintptr
	purego.RegisterLibFunc(&connect, settingsGTK(), "g_signal_connect_data")
	layout := box(0, 0)
	expandY(layout, true)
	appendChild(content, layout)
	stack := gtkFunc[func() uintptr]("stack_new")()
	sidebar := gtkFunc[func() uintptr]("stack_sidebar_new")()
	gtkFunc[func(uintptr, uintptr)]("stack_sidebar_set_stack")(sidebar, stack)
	width(sidebar, 170, -1)
	appendChild(layout, sidebar)
	expandX(stack, true)
	appendChild(layout, stack)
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
		margin(pane, 22)
		gtkFunc[func(uintptr, uintptr, string, string) uintptr]("stack_add_titled")(stack, pane, strconv.Itoa(i), p.Title)
		heading := label("")
		align(heading, 0)
		markup(heading, "<big><b>"+html.EscapeString(p.Title)+"</b></big>")
		appendChild(pane, heading)
		for _, r := range p.Rows {
			line := box(0, 12)
			appendChild(pane, line)
			var widget uintptr
			if r.Kind == "check" {
				widget = gtkFunc[func(string) uintptr]("check_button_new_with_label")(r.Label)
			} else {
				caption := label(r.Label)
				align(caption, 0)
				expandX(caption, true)
				appendChild(line, caption)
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
			appendChild(line, widget)
			controls[r.Key] = widget
			write(r, r.Value)
			if r.Kind == "text" {
				preview := label("")
				align(preview, 0)
				previews[r.Requires] = preview
				appendChild(pane, preview)
			}
		}
		note := label(p.Note)
		align(note, 0)
		gtkFunc[func(uintptr, bool)]("label_set_wrap")(note, true)
		gtkFunc[func(uintptr, int32)]("label_set_max_width_chars")(note, 40)
		appendChild(pane, note)
		refresh := func() {
			values := map[string]string{}
			for _, r := range p.Rows {
				values[r.Key] = read(r)
			}
			for _, r := range p.Rows {
				sensitive(controls[r.Key], !r.Disabled && (r.Requires == "" || values[r.Requires] == r.When))
				if preview := previews[r.Requires]; preview != 0 && r.Kind == "text" {
					family := map[string]string{"custom": values[r.Key], "heiti": "Sans", "mono": "Monospace", "songti": "Serif", "kaiti": "KaiTi", "fangsong": "FangSong, Serif", "system": "Sans"}[values[r.Requires]]
					if r.Requires == "drawingFont.preset" && values[r.Requires] == "fangsong" {
						family = "openSolid Drawing GB, FangSong, Serif"
					}
					markup(preview, `<span font_family="`+html.EscapeString(family)+`" size="large">`+html.EscapeString(tr("前视基准面  ·  Ø28.00 ±0.05  ·  剖面 A-A"))+`</span>`)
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
	for i, name := range []string{tr("重置本页"), tr("全部重置"), tr("取消"), tr("确定")} {
		gtkFunc[func(uintptr, string, int32) uintptr]("dialog_add_button")(dialog, name, int32(i+1))
	}
	gtkFunc[func(uintptr, int32)]("dialog_set_default_response")(dialog, 4)
	var iterate func(uintptr, bool) bool
	purego.RegisterLibFunc(&iterate, settingsGTK(), "g_main_context_iteration")
	connect(dialog, "response", gtkResponse(), 0, 0, 0)
	visible := gtkFunc[func(uintptr) bool]("widget_get_visible")
	gtkFunc[func(uintptr)]("window_present")(dialog)
	for {
		for gtkResponses[dialog] == 0 && visible(dialog) {
			iterate(0, true)
		}
		response := gtkResponses[dialog]
		delete(gtkResponses, dialog)
		switch response {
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
