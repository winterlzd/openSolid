package main

import (
	"sync"

	"github.com/ebitengine/purego"
)

type gtkProgress struct {
	window, heading, stage uintptr
	button                 uintptr
	timer                  uint32
}

var progressButton = sync.OnceValue(func() uintptr {
	return purego.NewCallback(func(_ uintptr, window uintptr) { requestProgressCancel(window) })
})

var progressKey = sync.OnceValue(func() uintptr {
	return purego.NewCallback(func(_ uintptr, key, _, _ uint32, window uintptr) int32 {
		if key != 0xff1b {
			return 0
		} // GDK_KEY_Escape
		requestProgressCancel(window)
		return 1
	})
})

// One GLib callback for all windows, invoked only on GTK's main loop.
var progressPulse = sync.OnceValue(func() uintptr {
	pulse := gtkFunc[func(uintptr)]("progress_bar_pulse")
	return purego.NewCallback(func(bar uintptr) int32 {
		pulse(bar)
		return 1 // G_SOURCE_CONTINUE
	})
})

func systemProgress(owner uintptr) progressPanel {
	if owner == 0 || settingsGTK() == 0 {
		return nil
	}
	w := gtkFunc[func() uintptr]("window_new")()
	gtkFunc[func(uintptr, uintptr)]("window_set_transient_for")(w, owner)
	gtkFunc[func(uintptr, bool)]("window_set_modal")(w, true)
	gtkFunc[func(uintptr, bool)]("window_set_deletable")(w, false)
	gtkFunc[func(uintptr, bool)]("window_set_resizable")(w, false)
	gtkFunc[func(uintptr, string)]("window_set_title")(w, "openSolid")
	box := gtkFunc[func(int32, int32) uintptr]("box_new")(1, 12)
	for _, side := range []string{"top", "bottom", "start", "end"} {
		gtkFunc[func(uintptr, int32)]("widget_set_margin_"+side)(box, 22)
	}
	gtkFunc[func(uintptr, uintptr)]("window_set_child")(w, box)
	appendChild := gtkFunc[func(uintptr, uintptr)]("box_append")
	label := func(class string) uintptr {
		l := gtkFunc[func(string) uintptr]("label_new")("")
		gtkFunc[func(uintptr, float32)]("label_set_xalign")(l, 0)
		gtkFunc[func(uintptr, string)]("widget_add_css_class")(l, class)
		appendChild(box, l)
		return l
	}
	p := &gtkProgress{window: w, heading: label("heading")}
	bar := gtkFunc[func() uintptr]("progress_bar_new")()
	gtkFunc[func(uintptr, int32, int32)]("widget_set_size_request")(bar, 320, -1)
	appendChild(box, bar)
	p.stage = label("dim-label")
	p.button = gtkFunc[func(string) uintptr]("button_new_with_label")(tr("取消"))
	gtkFunc[func(uintptr, bool)]("widget_set_visible")(p.button, false)
	appendChild(box, p.button)
	var connect func(uintptr, string, uintptr, uintptr, uintptr, uint32) uintptr
	purego.RegisterLibFunc(&connect, settingsGTK(), "g_signal_connect_data")
	connect(p.button, "clicked", progressButton(), w, 0, 0)
	keys := gtkFunc[func() uintptr]("event_controller_key_new")()
	connect(keys, "key-pressed", progressKey(), w, 0, 0)
	gtkFunc[func(uintptr, uintptr)]("widget_add_controller")(w, keys)
	var timeout func(uint32, uintptr, uintptr) uint32
	purego.RegisterLibFunc(&timeout, settingsGTK(), "g_timeout_add")
	p.timer = timeout(80, progressPulse(), bar)
	gtkFunc[func(uintptr)]("window_present")(w)
	return p
}

func (p *gtkProgress) update(title, detail string) {
	set := gtkFunc[func(uintptr, string)]("label_set_text")
	set(p.heading, title)
	set(p.stage, detail)
}

func (p *gtkProgress) setCancel(action *progressCancel) {
	setProgressCancel(p.window, action)
	gtkFunc[func(uintptr, bool)]("widget_set_visible")(p.button, action != nil)
}

func (p *gtkProgress) close() {
	setProgressCancel(p.window, nil)
	var remove func(uint32) bool
	purego.RegisterLibFunc(&remove, settingsGTK(), "g_source_remove")
	remove(p.timer)
	gtkFunc[func(uintptr)]("window_destroy")(p.window)
}
