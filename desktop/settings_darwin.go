//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework CoreText
#include <stdlib.h>
#include <stdint.h>
char *openSolidSettings(uintptr_t owner, const char *json, const void *font, size_t size, const void *drawingFont, size_t drawingSize);
*/
import "C"
import (
	"encoding/json"
	"unsafe"
)

func systemSettings(owner uintptr, pages []settingsPage) map[string]string {
	data, err := json.Marshal(map[string]any{
		"pages": pages, "text": map[string]any{
			"title": tr("openSolid 设置"), "actions": []string{tr("重置本页"), tr("全部重置"), tr("取消"), tr("确定")},
			"font": tr("输入已安装的字体名称"), "fallback": tr("未找到所选字体，将使用备用字体"),
			"viewport": tr("3D 视图    前视基准面  ·  Ø28.00 ±0.05  ·  R10"), "drawing": tr("工程图    法兰座  ·  剖面 A-A  ·  4×Ø9 沉头孔"),
		},
	})
	if err != nil {
		return nil
	}
	text := C.CString(string(data))
	defer C.free(unsafe.Pointer(text))
	reply := C.openSolidSettings(C.uintptr_t(owner), text, unsafe.Pointer(&fangSong[0]), C.size_t(len(fangSong)), unsafe.Pointer(&drawingFont[0]), C.size_t(len(drawingFont)))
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
