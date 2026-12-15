//go:build darwin && !cgo

package main

import "github.com/egoist/mygo"

// Without the native adapter, the viewport uses WebKit animation frames.
func installDisplayLink(*mygo.Window) {}
