//go:build (darwin && cgo) || windows || linux

package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (*nativeWorkspace) settingsPresenter(w *mygo.Window) func([]settingsPage) map[string]string {
	return func(pages []settingsPage) map[string]string { return systemSettings(w.NativeHandle(), pages) }
}

type settingsFallback struct{}

func (*settingsFallback) draw(*ui.Context, *nativeWorkspace) {}
