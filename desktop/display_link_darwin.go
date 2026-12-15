//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework AppKit -framework QuartzCore -framework WebKit
#include <stdint.h>
void openSolidInstallDisplayLink(uintptr_t window);
*/
import "C"
import "github.com/egoist/mygo"

func installDisplayLink(w *mygo.Window) {
	w.OnReadyToShow(func() {
		mygo.RunOnMain(func() {
			if !w.IsDestroyed() {
				C.openSolidInstallDisplayLink(C.uintptr_t(w.NativeHandle()))
			}
		})
	})
}
