//go:build darwin

package main

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
)

const (
	macOSBackgroundColor     = "light-dark(#eceef2, #1c1e22)"
	macOSRevealFallbackDelay = 1200 * time.Millisecond
)

func macOSTrafficLightPosition() *mygo.Point {
	return &mygo.Point{X: 14, Y: 12}
}

func macOSVibrancy(reduceTransparency bool) mygo.Vibrancy {
	if reduceTransparency {
		return mygo.VibrancyNone
	}
	return mygo.VibrancySidebar
}

func platformWindowOptionsForPrefs(title string, reduceTransparency bool) mygo.WindowOptions {
	opts := defaultWindowOptions(title)
	opts.Hidden = true
	opts.TitleBarStyle = mygo.TitleBarHiddenInset
	opts.TrafficLightPosition = macOSTrafficLightPosition()
	opts.Vibrancy = macOSVibrancy(reduceTransparency)
	if reduceTransparency {
		opts.Transparent = false
		opts.BackgroundColor = macOSBackgroundColor
	} else {
		// Transparent + empty BackgroundColor is required on macOS so mygo
		// does not call WKWebView.setUnderPageBackgroundColor: with an opaque
		// color, which would paint over the NSVisualEffectView behind it.
		opts.Transparent = true
		opts.BackgroundColor = ""
	}
	opts.ConsumeActivationClick = true
	return opts
}

func platformWindowOptions(title string) mygo.WindowOptions {
	return platformWindowOptionsForPrefs(title, reduceWindowTransparency())
}

func supportsWindowBlur() bool                 { return true }
func windowBackdrop(reduce bool) mygo.Vibrancy { return macOSVibrancy(reduce) }

type platformWindowLifecycle struct {
	isDestroyed        func() bool
	show               func()
	setVibrancy        func(mygo.Vibrancy)
	onReadyToShow      func(func()) func()
	onClosed           func(func()) func()
	onThemeUpdated     func(func()) func()
	reduceTransparency func() bool
	fallbackDelay      time.Duration
}

func attachPlatformWindowLifecycle(lc platformWindowLifecycle) {
	var (
		showOnce      sync.Once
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
		showOnce.Do(func() {
			revealed.Store(true)
			stopFallback()
			if !lc.isDestroyed() {
				lc.show()
			}
		})
	}

	var offReady func()
	if lc.show != nil {
		offReady = lc.onReadyToShow(reveal)
		delay := lc.fallbackDelay
		if delay <= 0 {
			delay = macOSRevealFallbackDelay
		}
		timerMu.Lock()
		if !revealed.Load() {
			fallbackTimer = time.AfterFunc(delay, reveal)
		}
		timerMu.Unlock()
	}

	lastVibrancy := macOSVibrancy(lc.reduceTransparency())
	var vibMu sync.Mutex
	offTheme := lc.onThemeUpdated(func() {
		if lc.isDestroyed() {
			return
		}
		next := macOSVibrancy(lc.reduceTransparency())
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

	lc.onClosed(func() {
		cleanupOnce.Do(func() {
			showOnce.Do(func() {
				revealed.Store(true)
			})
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
	installDisplayLink(w)
	// AppKit Home owns startup. Only a published document can reveal its
	// workspace, even when the ready callback or fallback timer fires first.
	show := w.Show
	if value, ok := workspaces.Load(w); ok && value.(*nativeWorkspace).home.panel != nil {
		show = nil
	}
	attachPlatformWindowLifecycle(platformWindowLifecycle{
		isDestroyed:        w.IsDestroyed,
		show:               show,
		setVibrancy:        func(v mygo.Vibrancy) { setWorkspaceBackdrop(w, v) },
		onReadyToShow:      w.OnReadyToShow,
		onClosed:           w.OnClosed,
		onThemeUpdated:     mygo.Theme.OnUpdated,
		reduceTransparency: reduceWindowTransparency,
		fallbackDelay:      macOSRevealFallbackDelay,
	})
}
