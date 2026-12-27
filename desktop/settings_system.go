//go:build (darwin && cgo) || windows || linux

package main

import (
	"github.com/egoist/mygo"
)

func (s *nativeWorkspace) settingsPresenter(_ *mygo.Window) func([]settingsPage) map[string]string {
	return func(pages []settingsPage) map[string]string { return systemSettings(s.dialogOwner(), pages) }
}

type settingsFallback struct{}

func (*settingsFallback) draw(*nativeWorkspace) {}
