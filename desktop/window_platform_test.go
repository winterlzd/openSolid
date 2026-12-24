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

func TestFitWindowOptionsToWorkArea(t *testing.T) {
	base := defaultWindowOptions("openSolid")

	// 1920×1080 at 150% scaling: 1280×693 DIPs of work area. The default
	// 1440×840 window would be centered above the screen without clamping.
	got := fitWindowOptionsToWorkArea(base, 1280, 693)
	if got.Width != 1280 || got.Height != 693 {
		t.Fatalf("clamped size = %dx%d, want 1280x693", got.Width, got.Height)
	}
	if got.MinWidth != 1020 || got.MinHeight != 640 {
		t.Fatalf("clamped min size = %dx%d, want 1020x640", got.MinWidth, got.MinHeight)
	}

	// A small scaled display can be narrower or shorter than the default
	// minimum too; otherwise Windows would still enforce the oversized size.
	small := fitWindowOptionsToWorkArea(base, 900, 500)
	if small.Width != 900 || small.Height != 500 || small.MinWidth != 900 || small.MinHeight != 500 {
		t.Fatalf("small work area fit = %+v", small)
	}

	// Larger work areas keep the requested size and minimums.
	large := fitWindowOptionsToWorkArea(base, 2560, 1400)
	if !reflect.DeepEqual(large, base) {
		t.Fatalf("large work area changed options: %+v", large)
	}

	// Unknown work area leaves the request untouched.
	if unknown := fitWindowOptionsToWorkArea(base, 0, 0); !reflect.DeepEqual(unknown, base) {
		t.Fatalf("unknown work area changed options: %+v", unknown)
	}
}

func TestFitWindowBoundsToWorkArea(t *testing.T) {
	work := mygo.Rectangle{X: 0, Y: 0, Width: 1280, Height: 693}

	// Restored bad state from a 1440×840 window centered on a 1280×693
	// work area: bring the title bar and whole window back on screen.
	got := fitWindowBoundsToWorkArea(mygo.Rectangle{X: -80, Y: -74, Width: 1440, Height: 840}, work)
	want := mygo.Rectangle{X: 0, Y: 0, Width: 1280, Height: 693}
	if got != want {
		t.Fatalf("fitted bounds = %+v, want %+v", got, want)
	}

	// A window partly off the bottom/right edge moves back without resizing.
	bounds := mygo.Rectangle{X: 900, Y: 500, Width: 600, Height: 500}
	got = fitWindowBoundsToWorkArea(bounds, work)
	want = mygo.Rectangle{X: 680, Y: 193, Width: 600, Height: 500}
	if got != want {
		t.Fatalf("edge-fitted bounds = %+v, want %+v", got, want)
	}

	// A fully visible window is untouched.
	inside := mygo.Rectangle{X: 100, Y: 80, Width: 800, Height: 500}
	if got := fitWindowBoundsToWorkArea(inside, work); got != inside {
		t.Fatalf("inside bounds changed to %+v", got)
	}
}

func TestWorkAreaForBoundsSelectsMostOverlappingDisplay(t *testing.T) {
	primary := mygo.Display{Bounds: mygo.Rectangle{Width: 1280, Height: 720}, WorkArea: mygo.Rectangle{Width: 1280, Height: 680}, Primary: true}
	secondary := mygo.Display{Bounds: mygo.Rectangle{X: 1280, Width: 1920, Height: 1080}, WorkArea: mygo.Rectangle{X: 1280, Width: 1920, Height: 1032}}
	displays := []mygo.Display{primary, secondary}

	if got := workAreaForBounds(mygo.Rectangle{X: 100, Y: 100, Width: 800, Height: 500}, displays); got != primary.WorkArea {
		t.Fatalf("primary work area = %+v, want %+v", got, primary.WorkArea)
	}
	if got := workAreaForBounds(mygo.Rectangle{X: 1400, Y: 100, Width: 800, Height: 500}, displays); got != secondary.WorkArea {
		t.Fatalf("secondary work area = %+v, want %+v", got, secondary.WorkArea)
	}
	if got := workAreaForBounds(mygo.Rectangle{}, nil); got != (mygo.Rectangle{}) {
		t.Fatalf("empty displays returned %+v", got)
	}
}

func TestPixelsToDIPs(t *testing.T) {
	for _, tc := range []struct {
		px, dpi, want int
	}{
		{1920, 96, 1920},
		{1920, 144, 1280},
		{1040, 144, 693},
		{1039, 144, 692},
		{1366, 120, 1092},
		{0, 144, 0},
		{100, 0, 0},
	} {
		if got := pixelsToDIPs(tc.px, tc.dpi); got != tc.want {
			t.Errorf("pixelsToDIPs(%d, %d) = %d, want %d", tc.px, tc.dpi, got, tc.want)
		}
	}
}

func TestWindowsBrowserArgumentsDefaultToHardware(t *testing.T) {
	env := map[string]string{}
	getenv := func(key string) string { return env[key] }
	if got := windowsBrowserArguments(getenv, false); got != "" {
		t.Fatalf("default browser arguments = %q, want empty for GPU/ANGLE default", got)
	}
	env["OPEN_SOLID_GPU"] = "1"
	if got := windowsBrowserArguments(getenv, false); got != "" {
		t.Fatalf("hardware path arguments = %q, want empty", got)
	}
	if got := windowsBrowserArguments(getenv, true); got != windowsSoftwareWebGLArguments {
		t.Fatalf("software restart arguments = %q, want %q", got, windowsSoftwareWebGLArguments)
	}
	env["OPEN_SOLID_SOFTWARE"] = "1"
	if got := windowsBrowserArguments(getenv, false); got != windowsSoftwareWebGLArguments {
		t.Fatalf("software path arguments = %q, want %q", got, windowsSoftwareWebGLArguments)
	}
	env["WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"] = "--user-arg"
	if got := windowsBrowserArguments(getenv, true); got != "" {
		t.Fatalf("custom WebView2 arguments were overridden with %q", got)
	}
}
