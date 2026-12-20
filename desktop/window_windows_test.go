//go:build windows

package main

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

func TestWindowsSupportsBackdrop(t *testing.T) {
	if windowsSupportsBackdrop(0) {
		t.Fatal("build 0 should not support system backdrop")
	}
	if windowsSupportsBackdrop(19045) {
		t.Fatal("Windows 10 22H2 (19045) should not support system backdrop")
	}
	if windowsSupportsBackdrop(22000) {
		t.Fatal("Windows 11 21H2 (22000) should not support DWMWA_SYSTEMBACKDROP_TYPE")
	}
	if !windowsSupportsBackdrop(22621) {
		t.Fatal("Windows 11 22H2 (22621) must support system backdrop")
	}
	if !windowsSupportsBackdrop(26100) {
		t.Fatal("Windows 11 24H2 (26100) must support system backdrop")
	}
}

func TestPlatformWindowOptionsForWindowsVersions(t *testing.T) {
	win11 := platformWindowOptionsForWindows("openSolid", true, false)
	if !win11.Hidden || win11.TitleBarStyle != mygo.TitleBarHidden || win11.TitleBarHeight != 36 {
		t.Fatalf("win11 chrome = %+v", win11)
	}
	if !win11.Transparent || win11.Vibrancy != mygo.VibrancyAcrylic {
		t.Fatalf("win11 backdrop = Transparent:%v Vibrancy:%q, want true and acrylic", win11.Transparent, win11.Vibrancy)
	}
	if win11.BackgroundColor != windowsBackgroundColor {
		t.Fatalf("win11 BackgroundColor = %q, want %q", win11.BackgroundColor, windowsBackgroundColor)
	}

	win11Reduced := platformWindowOptionsForWindows("openSolid", true, true)
	if win11Reduced.Transparent || win11Reduced.Vibrancy != mygo.VibrancyNone {
		t.Fatalf("win11 reduced = Transparent:%v Vibrancy:%q, want false and none", win11Reduced.Transparent, win11Reduced.Vibrancy)
	}

	win10 := platformWindowOptionsForWindows("openSolid", false, false)
	if !win10.Hidden || win10.TitleBarStyle != mygo.TitleBarHidden || win10.TitleBarHeight != 36 {
		t.Fatalf("win10 chrome = %+v", win10)
	}
	if win10.Transparent || win10.Vibrancy != mygo.VibrancyNone {
		t.Fatalf("win10 should stay opaque without vibrancy: Transparent:%v Vibrancy:%q", win10.Transparent, win10.Vibrancy)
	}
	if win10.BackgroundColor != windowsBackgroundColor {
		t.Fatalf("win10 BackgroundColor = %q, want %q", win10.BackgroundColor, windowsBackgroundColor)
	}
}

func TestWindowsWindowLifecycle(t *testing.T) {
	t.Run("OnReadyToShow reveals once and cancels fallback", func(t *testing.T) {
		var showCount atomic.Int32
		var readyFn, closedFn func()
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
			supportsBackdrop:   true,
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

	t.Run("Win11 ReduceTransparency toggles Acrylic cleanly", func(t *testing.T) {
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
			supportsBackdrop: true,
			fallbackDelay:    time.Hour,
		})

		themeFn()
		mu.Lock()
		reduced = true
		mu.Unlock()
		themeFn()
		themeFn()
		mu.Lock()
		reduced = false
		mu.Unlock()
		themeFn()
		closedFn()

		mu.Lock()
		defer mu.Unlock()
		if len(history) != 2 || history[0] != mygo.VibrancyNone || history[1] != mygo.VibrancyAcrylic {
			t.Fatalf("vibrancy history = %v, want [%q %q]", history, mygo.VibrancyNone, mygo.VibrancyAcrylic)
		}
	})

	t.Run("Win10 does not subscribe vibrancy toggles", func(t *testing.T) {
		var themeSubscribed atomic.Bool
		var showCount atomic.Int32
		var readyFn, closedFn func()

		attachPlatformWindowLifecycle(platformWindowLifecycle{
			isDestroyed: func() bool { return false },
			show:        func() { showCount.Add(1) },
			setVibrancy: func(mygo.Vibrancy) { t.Error("unexpected SetVibrancy on Win10") },
			onReadyToShow: func(fn func()) func() {
				readyFn = fn
				return func() {}
			},
			onClosed: func(fn func()) func() {
				closedFn = fn
				return func() {}
			},
			onThemeUpdated: func(func()) func() {
				themeSubscribed.Store(true)
				return func() {}
			},
			reduceTransparency: func() bool { return false },
			supportsBackdrop:   false,
			fallbackDelay:      30 * time.Millisecond,
		})

		readyFn()
		closedFn()
		if themeSubscribed.Load() {
			t.Fatal("Win10 without backdrop should not subscribe vibrancy toggles")
		}
		if showCount.Load() != 1 {
			t.Fatalf("showCount = %d, want 1", showCount.Load())
		}
	})
}
