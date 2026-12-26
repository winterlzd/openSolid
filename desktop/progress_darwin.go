//go:build darwin && cgo

package main

/*
#include <stdint.h>
#include <stdlib.h>
uintptr_t openSolidProgress(uintptr_t owner, const char *cancel);
void openSolidProgressUpdate(uintptr_t panel, const char *title, const char *detail);
void openSolidProgressCancelable(uintptr_t panel, int enabled);
void openSolidProgressClose(uintptr_t panel);
*/
import "C"
import "unsafe"

type macProgress uintptr

func systemProgress(owner uintptr) progressPanel {
	cancel := C.CString(tr("取消"))
	defer C.free(unsafe.Pointer(cancel))
	if panel := C.openSolidProgress(C.uintptr_t(owner), cancel); panel != 0 {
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

//export openSolidProgressCancel
func openSolidProgressCancel(handle C.uintptr_t) { requestProgressCancel(uintptr(handle)) }

func (p macProgress) setCancel(action *progressCancel) {
	setProgressCancel(uintptr(p), action)
	var enabled C.int
	if action != nil {
		enabled = 1
	}
	C.openSolidProgressCancelable(C.uintptr_t(p), enabled)
}

func (p macProgress) close() {
	setProgressCancel(uintptr(p), nil)
	C.openSolidProgressClose(C.uintptr_t(p))
}
