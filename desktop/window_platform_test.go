package main

import (
	"reflect"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

func TestDefaultWindowOptionsPreserveCrossPlatformDefaults(t *testing.T) {
	opts := defaultWindowOptions("openSolid — 零件1")

	if opts.Title != "openSolid — 零件1" {
		t.Fatalf("Title = %q, want %q", opts.Title, "openSolid — 零件1")
	}
	if opts.Width != 1440 || opts.Height != 840 {
		t.Fatalf("size = %dx%d, want 1440x840", opts.Width, opts.Height)
	}
	if opts.MinWidth != 1020 || opts.MinHeight != 640 {
		t.Fatalf("min size = %dx%d, want 1020x640", opts.MinWidth, opts.MinHeight)
	}
	if opts.BackgroundColor != "#f4f5f7" {
		t.Fatalf("BackgroundColor = %q, want %q", opts.BackgroundColor, "#f4f5f7")
	}
	if opts.URL != "/" || opts.StateKey != "main" {
		t.Fatalf("URL=%q StateKey=%q, want / and main", opts.URL, opts.StateKey)
	}
	if opts.Hidden {
		t.Fatalf("Hidden = true, want false on non-darwin default options")
	}
	if opts.TitleBarStyle != "" {
		t.Fatalf("TitleBarStyle = %q, want empty default", opts.TitleBarStyle)
	}
	if opts.TrafficLightPosition != nil {
		t.Fatalf("TrafficLightPosition = %+v, want nil", opts.TrafficLightPosition)
	}
	if opts.Vibrancy != mygo.VibrancyNone {
		t.Fatalf("Vibrancy = %q, want VibrancyNone", opts.Vibrancy)
	}
	if opts.ConsumeActivationClick {
		t.Fatalf("ConsumeActivationClick = true, want false")
	}
}

func TestPlatformWindowOptionsMatchRuntimeOS(t *testing.T) {
	if runtime.GOOS == "darwin" {
		opts := platformWindowOptionsForPrefs("openSolid — 零件1", false)
		if !opts.Hidden {
			t.Fatalf("darwin Hidden = false, want true")
		}
		if opts.TitleBarStyle != mygo.TitleBarHiddenInset {
			t.Fatalf("darwin TitleBarStyle = %q, want %q", opts.TitleBarStyle, mygo.TitleBarHiddenInset)
		}
		if opts.TrafficLightPosition == nil || opts.TrafficLightPosition.X != 14 || opts.TrafficLightPosition.Y != 12 {
			t.Fatalf("darwin TrafficLightPosition = %+v, want {X:14 Y:12}", opts.TrafficLightPosition)
		}
		if !opts.Transparent {
			t.Fatalf("darwin Transparent = false, want true when ReduceTransparency is false")
		}
		if opts.BackgroundColor != "" {
			t.Fatalf("darwin BackgroundColor = %q, want empty string so WKWebView underPageBackgroundColor does not block vibrancy", opts.BackgroundColor)
		}
		if !opts.ConsumeActivationClick {
			t.Fatalf("darwin ConsumeActivationClick = false, want true")
		}
		if opts.Vibrancy != mygo.VibrancySidebar {
			t.Fatalf("darwin Vibrancy = %q, want %q", opts.Vibrancy, mygo.VibrancySidebar)
		}
		return
	}

	if runtime.GOOS == "windows" {
		opts := platformWindowOptionsForPrefs("openSolid — 零件1", false)
		if !opts.Hidden {
			t.Fatalf("windows Hidden = false, want true")
		}
		if opts.TitleBarStyle != mygo.TitleBarHidden {
			t.Fatalf("windows TitleBarStyle = %q, want %q", opts.TitleBarStyle, mygo.TitleBarHidden)
		}
		if opts.TitleBarHeight != 36 {
			t.Fatalf("windows TitleBarHeight = %d, want 36", opts.TitleBarHeight)
		}
		if !opts.ConsumeActivationClick {
			t.Fatalf("windows ConsumeActivationClick = false, want true")
		}
		if opts.BackgroundColor != "light-dark(#f3f3f3, #202020)" {
			t.Fatalf("windows BackgroundColor = %q, want light-dark(#f3f3f3, #202020)", opts.BackgroundColor)
		}
		return
	}

	opts := platformWindowOptions("openSolid — 零件1")
	want := defaultWindowOptions("openSolid — 零件1")
	if !reflect.DeepEqual(opts, want) {
		t.Fatalf("non-darwin/non-windows platformWindowOptions = %+v, want %+v", opts, want)
	}
}

func TestPlatformWindowOptionsForPrefs(t *testing.T) {
	normal := platformWindowOptionsForPrefs("t", false)
	reduced := platformWindowOptionsForPrefs("t", true)

	if runtime.GOOS == "darwin" {
		if normal.Vibrancy != mygo.VibrancySidebar {
			t.Fatalf("normal Vibrancy = %q, want %q", normal.Vibrancy, mygo.VibrancySidebar)
		}
		if !normal.Transparent || normal.BackgroundColor != "" {
			t.Fatalf("normal Transparent=%v BackgroundColor=%q, want true and empty", normal.Transparent, normal.BackgroundColor)
		}
		if reduced.Vibrancy != mygo.VibrancyNone {
			t.Fatalf("reduced Vibrancy = %q, want %q", reduced.Vibrancy, mygo.VibrancyNone)
		}
		if reduced.Transparent || reduced.BackgroundColor != "light-dark(#eceef2, #1c1e22)" {
			t.Fatalf("reduced Transparent=%v BackgroundColor=%q, want false and light-dark(#eceef2, #1c1e22)", reduced.Transparent, reduced.BackgroundColor)
		}
		return
	}

	if runtime.GOOS == "windows" {
		if reduced.Vibrancy != mygo.VibrancyNone || reduced.Transparent {
			t.Fatalf("windows reduced Vibrancy=%q Transparent=%v, want none and false", reduced.Vibrancy, reduced.Transparent)
		}
		if reduced.BackgroundColor != "light-dark(#f3f3f3, #202020)" {
			t.Fatalf("windows reduced BackgroundColor = %q, want light-dark(#f3f3f3, #202020)", reduced.BackgroundColor)
		}
		return
	}

	want := defaultWindowOptions("t")
	if !reflect.DeepEqual(normal, want) || !reflect.DeepEqual(reduced, want) {
		t.Fatalf("linux/other options must remain unchanged: normal=%+v reduced=%+v want=%+v", normal, reduced, want)
	}
}

func TestConfigurePlatformWindowNilSafe(t *testing.T) {
	configurePlatformWindow(nil)
}

func TestPlatformWindowLifecycle(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("darwin-only lifecycle behavior")
	}

	t.Run("OnReadyToShow reveals once and cancels fallback", func(t *testing.T) {
		var showCount atomic.Int32
		var readyFn func()
		var closedFn func()
		var offReadyCount, offThemeCount atomic.Int32

		attachPlatformWindowLifecycle(platformWindowLifecycle{
			isDestroyed: func() bool { return false },
			show:        func() { showCount.Add(1) },
			setVibrancy: func(mygo.Vibrancy) {},
			onReadyToShow: func(fn func()) func() {
				readyFn = fn
				return func() { offReadyCount.Add(1) }
			},
			onClosed: func(fn func()) func() {
				closedFn = fn
				return func() {}
			},
			onThemeUpdated: func(func()) func() {
				return func() { offThemeCount.Add(1) }
			},
			reduceTransparency: func() bool { return false },
			fallbackDelay:      30 * time.Millisecond,
		})

		readyFn()
		readyFn()
		time.Sleep(50 * time.Millisecond)

		if got := showCount.Load(); got != 1 {
			t.Fatalf("showCount = %d, want 1", got)
		}

		closedFn()
		if offReadyCount.Load() != 1 || offThemeCount.Load() != 1 {
			t.Fatalf("cleanup counts ready=%d theme=%d, want 1 and 1", offReadyCount.Load(), offThemeCount.Load())
		}
	})

	t.Run("fallback timer reveals once if OnReadyToShow is delayed", func(t *testing.T) {
		var showCount atomic.Int32
		var readyFn func()

		attachPlatformWindowLifecycle(platformWindowLifecycle{
			isDestroyed: func() bool { return false },
			show:        func() { showCount.Add(1) },
			setVibrancy: func(mygo.Vibrancy) {},
			onReadyToShow: func(fn func()) func() {
				readyFn = fn
				return func() {}
			},
			onClosed:           func(func()) func() { return func() {} },
			onThemeUpdated:     func(func()) func() { return func() {} },
			reduceTransparency: func() bool { return false },
			fallbackDelay:      20 * time.Millisecond,
		})

		time.Sleep(60 * time.Millisecond)
		readyFn()

		if got := showCount.Load(); got != 1 {
			t.Fatalf("showCount = %d, want 1", got)
		}
	})

	t.Run("closing before reveal suppresses fallback show", func(t *testing.T) {
		var showCount atomic.Int32
		var closedFn func()

		attachPlatformWindowLifecycle(platformWindowLifecycle{
			isDestroyed:        func() bool { return false },
			show:               func() { showCount.Add(1) },
			setVibrancy:        func(mygo.Vibrancy) {},
			onReadyToShow:      func(func()) func() { return func() {} },
			onClosed:           func(fn func()) func() { closedFn = fn; return func() {} },
			onThemeUpdated:     func(func()) func() { return func() {} },
			reduceTransparency: func() bool { return false },
			fallbackDelay:      25 * time.Millisecond,
		})

		closedFn()
		time.Sleep(50 * time.Millisecond)

		if got := showCount.Load(); got != 0 {
			t.Fatalf("showCount = %d, want 0", got)
		}
	})

	t.Run("dynamic ReduceTransparency toggles vibrancy cleanly", func(t *testing.T) {
		var (
			mu       sync.Mutex
			reduced  bool
			history  []mygo.Vibrancy
			themeFn  func()
			closedFn func()
		)

		attachPlatformWindowLifecycle(platformWindowLifecycle{
			isDestroyed: func() bool { return false },
			show:        func() {},
			setVibrancy: func(v mygo.Vibrancy) {
				mu.Lock()
				history = append(history, v)
				mu.Unlock()
			},
			onReadyToShow: func(func()) func() { return func() {} },
			onClosed:      func(fn func()) func() { closedFn = fn; return func() {} },
			onThemeUpdated: func(fn func()) func() {
				themeFn = fn
				return func() {}
			},
			reduceTransparency: func() bool {
				mu.Lock()
				defer mu.Unlock()
				return reduced
			},
			fallbackDelay: time.Hour,
		})

		// Unchanged preference should not trigger SetVibrancy.
		themeFn()

		mu.Lock()
		reduced = true
		mu.Unlock()
		themeFn()

		// Repeated notification with same state should not re-apply.
		themeFn()

		mu.Lock()
		reduced = false
		mu.Unlock()
		themeFn()

		closedFn()

		mu.Lock()
		defer mu.Unlock()
		if len(history) != 2 || history[0] != mygo.VibrancyNone || history[1] != mygo.VibrancySidebar {
			t.Fatalf("vibrancy history = %v, want [%q %q]", history, mygo.VibrancyNone, mygo.VibrancySidebar)
		}
	})
}
