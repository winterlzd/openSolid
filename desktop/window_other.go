//go:build !darwin && !windows

package main

import (
	"time"

	"github.com/egoist/mygo"
)

func platformWindowOptionsForPrefs(title string, _ bool) mygo.WindowOptions {
	return defaultWindowOptions(title)
}

func platformWindowOptions(title string) mygo.WindowOptions {
	return defaultWindowOptions(title)
}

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

func attachPlatformWindowLifecycle(_ platformWindowLifecycle) {}

func configurePlatformWindow(_ *mygo.Window) {}

func supportsWindowBlur() bool          { return false }
func windowBackdrop(bool) mygo.Vibrancy { return mygo.VibrancyNone }
