package main

import (
	"maps"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/ebitengine/purego"
)

// Run in a dedicated process on a virtual display. GTK must stay on one thread.
func TestGTKSettings(t *testing.T) {
	if os.Getenv("OPEN_SOLID_TEST_GTK") != "1" {
		t.Skip("requires a GTK display")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if settingsGTK() == 0 || !gtkFunc[func() bool]("init_check")() {
		t.Fatal("cannot initialize GTK 4")
	}
	owner := gtkFunc[func() uintptr]("window_new")()
	defer gtkFunc[func(uintptr)]("window_destroy")(owner)
	gtkFunc[func(uintptr)]("window_present")(owner)
	// Reuse the GTK thread and virtual display for the native activity bar.
	progress, ok := systemProgress(owner).(*gtkProgress)
	if !ok {
		t.Fatal("GTK progress window unavailable")
	}
	progress.update("生成工程图", "正在投影视图 2 / 4")
	if progress.timer == 0 || gtkFunc[func(uintptr) string]("label_get_text")(progress.stage) != "正在投影视图 2 / 4" {
		t.Fatal("missing GTK pulse or status")
	}
	var iterate func(uintptr, bool) bool
	purego.RegisterLibFunc(&iterate, settingsGTK(), "g_main_context_iteration")
	for end := time.Now().Add(180 * time.Millisecond); time.Now().Before(end); {
		iterate(0, true)
	}
	progress.close()
	pages := []settingsPage{{Title: "显示", Rows: []settingRow{
		{Key: "grid", Label: "网格", Kind: "check", Value: "true", Reset: "false"},
		{Key: "font", Label: "字体", Kind: "select", IDs: []string{"mono", "custom"}, Labels: []string{"等宽", "自定义"}, Value: "mono", Reset: "custom"},
		{Key: "family", Label: "名称", Kind: "text", Requires: "font", When: "custom", Value: "Sans", Reset: "Serif"},
	}}}
	var idle func(uintptr, uintptr) uint32
	var count func(uintptr) uint32
	var item func(uintptr, uint32) uintptr
	var unref func(uintptr)
	purego.RegisterLibFunc(&idle, settingsGTK(), "g_idle_add")
	purego.RegisterLibFunc(&count, settingsGTK(), "g_list_model_get_n_items")
	purego.RegisterLibFunc(&item, settingsGTK(), "g_list_model_get_item")
	purego.RegisterLibFunc(&unref, settingsGTK(), "g_object_unref")
	var responses []int32
	drive := purego.NewCallback(func(_ uintptr) uintptr {
		windows := gtkFunc[func() uintptr]("window_get_toplevels")()
		for i := range count(windows) {
			w := item(windows, i)
			defer unref(w)
			if gtkFunc[func(uintptr) uintptr]("window_get_transient_for")(w) != owner {
				continue
			}
			response := responses[0]
			responses = responses[1:]
			if response == 0 {
				gtkFunc[func(uintptr)]("window_close")(w)
			} else {
				gtkFunc[func(uintptr, int32)]("dialog_response")(w, response)
			}
			if len(responses) == 0 {
				return 0
			}
			break
		}
		return 1
	})
	for _, tc := range []struct {
		steps []int32
		want  map[string]string
	}{
		{[]int32{4}, map[string]string{"grid": "true", "font": "mono", "family": "Sans"}},
		{[]int32{1, 4}, map[string]string{"grid": "false", "font": "custom", "family": "Serif"}},
		{[]int32{2, 3}, nil},
		{[]int32{0}, nil},
	} {
		responses = tc.steps
		idle(drive, 0)
		got := systemSettings(owner, pages)
		if !maps.Equal(got, tc.want) || (got == nil) != (tc.want == nil) || len(responses) != 0 || len(gtkUpdates)+len(gtkResponses) != 0 {
			t.Fatalf("settings responses %v returned %v, expected %v", tc.steps, got, tc.want)
		}
	}
}
