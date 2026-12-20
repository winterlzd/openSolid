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
	ntdllDLL             = syscall.NewLazyDLL("ntdll.dll")
	procRtlGetVersion    = ntdllDLL.NewProc("RtlGetVersion")
	windowsUser32DLL     = syscall.NewLazyDLL("user32.dll")
	windowsShcoreDLL     = syscall.NewLazyDLL("shcore.dll")
	procMonitorFromPt    = windowsUser32DLL.NewProc("MonitorFromPoint")
	procGetMonitorInfoW  = windowsUser32DLL.NewProc("GetMonitorInfoW")
	procGetDpiForSystem  = windowsUser32DLL.NewProc("GetDpiForSystem")
	procGetDpiForMonitor = windowsShcoreDLL.NewProc("GetDpiForMonitor")
)

type windowsRect struct {
	Left, Top, Right, Bottom int32
}

type windowsMonitorInfo struct {
	Size    uint32
	Monitor windowsRect
	Work    windowsRect
	Flags   uint32
}

const monitorDefaultToPrimary = 1

// windowsPrimaryWorkAreaDIPs returns the primary monitor's work area in
// DIPs, matching the coordinates MyGo uses for centered windows. It returns
// zeros when the work area cannot be queried, leaving the requested window
// size untouched.
func windowsPrimaryWorkAreaDIPs() (int, int) {
	mon, _, _ := procMonitorFromPt.Call(0, monitorDefaultToPrimary)
	if mon == 0 {
		return 0, 0
	}
	var info windowsMonitorInfo
	info.Size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return 0, 0
	}
	workWidth := int(info.Work.Right - info.Work.Left)
	workHeight := int(info.Work.Bottom - info.Work.Top)
	if workWidth <= 0 || workHeight <= 0 {
		return 0, 0
	}
	dpi := 0
	if err := procGetDpiForMonitor.Find(); err == nil {
		var dx, dy uint32
		if hr, _, _ := procGetDpiForMonitor.Call(mon, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); hr == 0 && dx != 0 {
			dpi = int(dx)
		}
	}
	if dpi <= 0 {
		if err := procGetDpiForSystem.Find(); err == nil {
			if d, _, _ := procGetDpiForSystem.Call(); d != 0 {
				dpi = int(d)
			}
		}
	}
	if dpi <= 0 {
		dpi = 96
	}
	return pixelsToDIPs(workWidth, dpi), pixelsToDIPs(workHeight, dpi)
}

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
// DWMWA_SYSTEMBACKDROP_TYPE (Acrylic), available on Windows 11 22H2+ (build 22621+).
func windowsSupportsBackdrop(build uint32) bool {
	return build >= windows11BackdropBuild
}

func windowsVibrancy(supportsBackdrop, reduceTransparency bool) mygo.Vibrancy {
	if !supportsBackdrop || reduceTransparency {
		return mygo.VibrancyNone
	}
	return mygo.VibrancyAcrylic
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
	// so Acrylic shows through, while retaining this brush if vibrancy is toggled off at runtime.
	opts.BackgroundColor = windowsBackgroundColor
	if supportsBackdrop && !reduceTransparency {
		opts.Transparent = true
		opts.Vibrancy = mygo.VibrancyAcrylic
	} else {
		opts.Transparent = false
		opts.Vibrancy = mygo.VibrancyNone
	}
	workWidth, workHeight := windowsPrimaryWorkAreaDIPs()
	return fitWindowOptionsToWorkArea(opts, workWidth, workHeight)
}

func platformWindowOptionsForPrefs(title string, reduceTransparency bool) mygo.WindowOptions {
	return platformWindowOptionsForWindows(title, windowsSupportsBackdrop(windowsBuildNumber()), reduceTransparency)
}

func platformWindowOptions(title string) mygo.WindowOptions {
	return platformWindowOptionsForPrefs(title, reduceWindowTransparency())
}

func supportsWindowBlur() bool                 { return windowsSupportsBackdrop(windowsBuildNumber()) }
func windowBackdrop(reduce bool) mygo.Vibrancy { return windowsVibrancy(supportsWindowBlur(), reduce) }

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

// fitPlatformWindowBounds corrects a window restored from saved state that
// lies partly outside its display, such as a high-DPI window saved with a
// negative top before the initial size was fitted to the work area.
func fitPlatformWindowBounds(w *mygo.Window) {
	if w == nil || w.IsDestroyed() || !mygo.App.IsReady() || w.IsMaximized() || w.IsFullScreen() {
		return
	}
	bounds := w.Bounds()
	if bounds.Width <= 0 || bounds.Height <= 0 {
		return
	}
	work := workAreaForBounds(bounds, mygo.Screen.Displays())
	if fitted := fitWindowBoundsToWorkArea(bounds, work); fitted != bounds {
		w.SetBounds(fitted)
	}
}

func configurePlatformWindow(w *mygo.Window) {
	if w == nil {
		return
	}
	fitPlatformWindowBounds(w)
	attachPlatformWindowLifecycle(platformWindowLifecycle{
		isDestroyed:        w.IsDestroyed,
		show:               w.Show,
		setVibrancy:        func(v mygo.Vibrancy) { setWorkspaceBackdrop(w, v) },
		onReadyToShow:      w.OnReadyToShow,
		onClosed:           w.OnClosed,
		onThemeUpdated:     mygo.Theme.OnUpdated,
		reduceTransparency: reduceWindowTransparency,
		supportsBackdrop:   windowsSupportsBackdrop(windowsBuildNumber()),
		fallbackDelay:      windowsRevealFallbackDelay,
	})
}
