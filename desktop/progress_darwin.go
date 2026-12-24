//go:build darwin && cgo

package main

/*
#include <stdint.h>
#include <stdlib.h>
uintptr_t openSolidProgress(uintptr_t owner);
void openSolidProgressUpdate(uintptr_t panel, const char *title, const char *detail);
void openSolidProgressClose(uintptr_t panel);
*/
import "C"
import "unsafe"

type macProgress C.uintptr_t

func systemProgress(owner uintptr) progressPanel {
	if panel := C.openSolidProgress(C.uintptr_t(owner)); panel != 0 {
		return macProgress(panel)
	}
	return nil
}

func (p macProgress) update(title, detail string) {
	a, b := C.CString(title), C.CString(detail)
	defer C.free(unsafe.Pointer(a))
	defer C.free(unsafe.Pointer(b))
	C.openSolidProgressUpdate(C.uintptr_t(p), a, b)
}

func (p macProgress) close() { C.openSolidProgressClose(C.uintptr_t(p)) }
