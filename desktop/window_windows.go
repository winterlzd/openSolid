//go:build windows

package main

import (
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
)

const (
	windowsBackgroundColor     = "light-dark(#f3f3f3, #202020)"
	windowsTitleBarHeight      = 36
	windowsRevealFallbackDelay = 1200 * time.Millisecond
	windows11BackdropBuild     = 22621
)

type rtlOSVersionInfoExW struct {
	OSVersionInfoSize uint32
	MajorVersion      uint32
	MinorVersion      uint32
	BuildNumber       uint32
	PlatformID        uint32
	CSDVersion        [128]uint16
	ServicePackMajor  uint16
	ServicePackMinor  uint16
	SuiteMask         uint16
	ProductType       byte
	Reserved          byte
}

var (
	ntdllDLL          = syscall.NewLazyDLL("ntdll.dll")
	procRtlGetVersion = ntdllDLL.NewProc("RtlGetVersion")
)

// windowsBuildNumber queries the real Windows build number via RtlGetVersion
// (unaffected by compatibility manifests), matching mygo's internal check.
var windowsBuildNumber = sync.OnceValue(func() uint32 {
	if err := procRtlGetVersion.Find(); err != nil {
		return 0
	}
	var v rtlOSVersionInfoExW
	v.OSVersionInfoSize = uint32(unsafe.Sizeof(v))
	procRtlGetVersion.Call(uintptr(unsafe.Pointer(&v)))
	switch {
	case v.MajorVersion > 10:
		return ^uint32(0)
	case v.MajorVersion < 10:
		return 0
	default:
		return v.BuildNumber
	}
})

// windowsSupportsBackdrop reports whether this Windows version supports
// DWMWA_SYSTEMBACKDROP_TYPE (Mica / Acrylic), available on Windows 11 22H2+ (build 22621+).
func windowsSupportsBackdrop(build uint32) bool {
	return build >= windows11BackdropBuild
}

func windowsVibrancy(supportsBackdrop, reduceTransparency bool) mygo.Vibrancy {
	if !supportsBackdrop || reduceTransparency {
		return mygo.VibrancyNone
	}
	return mygo.VibrancyMica
}

func platformWindowOptionsForWindows(title string, supportsBackdrop, reduceTransparency bool) mygo.WindowOptions {
	opts := defaultWindowOptions(title)
	opts.Hidden = true
	opts.TitleBarStyle = mygo.TitleBarHidden
	opts.TitleBarHeight = windowsTitleBarHeight
	opts.ConsumeActivationClick = true
	// light-dark Fluent surface prevents startup white flash in both Light and Dark Mode
	// on Windows 10 and whenever ReduceTransparency is enabled. On Windows 11 22H2+ with
	// Vibrancy active, mygo skips painting the background brush and uses transparent WebView2
	// so Mica shows through, while retaining this brush if vibrancy is toggled off at runtime.
	opts.BackgroundColor = windowsBackgroundColor
	if supportsBackdrop && !reduceTransparency {
		opts.Transparent = true
		opts.Vibrancy = mygo.VibrancyMica
	} else {
		opts.Transparent = false
		opts.Vibrancy = mygo.VibrancyNone
	}
	return opts
}

func platformWindowOptionsForPrefs(title string, reduceTransparency bool) mygo.WindowOptions {
	return platformWindowOptionsForWindows(title, windowsSupportsBackdrop(windowsBuildNumber()), reduceTransparency)
}

func platformWindowOptions(title string) mygo.WindowOptions {
	return platformWindowOptionsForPrefs(title, mygo.Theme.Preferences().ReduceTransparency)
}

type platformWindowLifecycle struct {
	isDestroyed        func() bool
	show               func()
	setVibrancy        func(mygo.Vibrancy)
	onReadyToShow      func(func()) func()
	onClosed           func(func()) func()
	onThemeUpdated     func(func()) func()
	reduceTransparency func() bool
	supportsBackdrop   bool
	fallbackDelay      time.Duration
}

func attachPlatformWindowLifecycle(lc platformWindowLifecycle) {
	var (
		cleanupOnce   sync.Once
		revealed      atomic.Bool
		timerMu       sync.Mutex
		fallbackTimer *time.Timer
	)

	stopFallback := func() {
		timerMu.Lock()
		if fallbackTimer != nil {
			fallbackTimer.Stop()
			fallbackTimer = nil
		}
		timerMu.Unlock()
	}

	reveal := func() {
		// Show synchronously marshals the timer goroutine to the GUI
		// thread. Its ready/close callbacks must never wait for Show.
		if !revealed.CompareAndSwap(false, true) {
			return
		}
		stopFallback()
		if !lc.isDestroyed() {
			lc.show()
		}
	}

	offReady := lc.onReadyToShow(reveal)

	delay := lc.fallbackDelay
	if delay <= 0 {
		delay = windowsRevealFallbackDelay
	}
	if !revealed.Load() {
		timerMu.Lock()
		if !revealed.Load() {
			fallbackTimer = time.AfterFunc(delay, reveal)
		}
		timerMu.Unlock()
	}

	lastVibrancy := windowsVibrancy(lc.supportsBackdrop, lc.reduceTransparency())
	var vibMu sync.Mutex
	var offTheme func()
	if lc.supportsBackdrop && lc.onThemeUpdated != nil {
		offTheme = lc.onThemeUpdated(func() {
			if lc.isDestroyed() {
				return
			}
			next := windowsVibrancy(lc.supportsBackdrop, lc.reduceTransparency())
			vibMu.Lock()
			changed := next != lastVibrancy
			if changed {
				lastVibrancy = next
			}
			vibMu.Unlock()
			if changed {
				lc.setVibrancy(next)
			}
		})
	}

	lc.onClosed(func() {
		cleanupOnce.Do(func() {
			revealed.Store(true)
			stopFallback()
			if offReady != nil {
				offReady()
			}
			if offTheme != nil {
				offTheme()
			}
		})
	})
}

func configurePlatformWindow(w *mygo.Window) {
	if w == nil {
		return
	}
	attachPlatformWindowLifecycle(platformWindowLifecycle{
		isDestroyed:        w.IsDestroyed,
		show:               w.Show,
		setVibrancy:        w.SetVibrancy,
		onReadyToShow:      w.OnReadyToShow,
		onClosed:           w.OnClosed,
		onThemeUpdated:     mygo.Theme.OnUpdated,
		reduceTransparency: func() bool { return mygo.Theme.Preferences().ReduceTransparency },
		supportsBackdrop:   windowsSupportsBackdrop(windowsBuildNumber()),
		fallbackDelay:      windowsRevealFallbackDelay,
	})
}
