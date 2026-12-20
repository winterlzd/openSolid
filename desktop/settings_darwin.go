//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework CoreText
#include <stdlib.h>
#include <stdint.h>
char *openSolidSettings(uintptr_t owner, const char *json, const void *font, size_t size);
*/
import "C"
import (
	"encoding/json"
	"unsafe"
)

func systemSettings(owner uintptr, pages []settingsPage) map[string]string {
	data, err := json.Marshal(pages)
	if err != nil {
		return nil
	}
	text := C.CString(string(data))
	defer C.free(unsafe.Pointer(text))
	reply := C.openSolidSettings(C.uintptr_t(owner), text, unsafe.Pointer(&fangSong[0]), C.size_t(len(fangSong)))
	if reply == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(reply))
	var values map[string]string
	if json.Unmarshal([]byte(C.GoString(reply)), &values) != nil {
		return nil
	}
	return values
}
