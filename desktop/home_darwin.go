//go:build darwin && cgo

package main

/*
#include <stdint.h>
#include <stdlib.h>
uintptr_t openSolidHomeCreate(uintptr_t token);
void openSolidHomeUpdate(uintptr_t window, const char *json);
void openSolidHomeShow(uintptr_t window);
void openSolidHomeHide(uintptr_t window);
void openSolidHomeDestroy(uintptr_t window);
*/
import "C"

import (
	"encoding/json"
	"runtime/cgo"
	"unsafe"

	"github.com/egoist/mygo"
)

type macHome struct {
	token  cgo.Handle
	window C.uintptr_t
}

func newSystemHome(s *nativeWorkspace) systemHome {
	token := cgo.NewHandle(s)
	var window C.uintptr_t
	mygo.RunOnMain(func() { window = C.openSolidHomeCreate(C.uintptr_t(token)) })
	if window == 0 {
		token.Delete()
		return nil
	}
	return &macHome{token, window}
}

func (p *macHome) owner() uintptr { return uintptr(p.window) }
func (p *macHome) show()          { C.openSolidHomeShow(p.window) }
func (p *macHome) hide()          { C.openSolidHomeHide(p.window) }
func (p *macHome) destroy() {
	C.openSolidHomeDestroy(p.window)
	p.token.Delete()
}

func (p *macHome) update(h *homeDialog) {
	history := h.history.Peek()
	rows := make([]map[string]any, 0, len(history.documents))
	for i, doc := range history.documents {
		badge := ""
		if doc.RecoveryID != "" {
			badge = tr("恢复")
			if doc.Backup {
				badge = tr("恢复 · 备份")
			}
		}
		rows = append(rows, map[string]any{"index": i, "title": doc.Title, "kind": doc.Kind,
			"path": homeDocumentPath(doc), "date": homeDate(doc.Time), "badge": badge})
	}
	data, err := json.Marshal(map[string]any{
		"rows": rows, "folders": append([]string{}, history.folders...), "busy": h.busy.Peek(),
		"error": h.problem.Peek(), "recovery": h.recovery, "title": tr("openSolid 主页"),
		"actions": []string{tr("零件"), tr("装配体"), tr("工程图"), tr("打开…")},
		"home":    tr("主页"), "recent": tr("最近"), "new": tr("新建"), "close": tr("关闭主页"),
		"all": tr("全部查看 ›"), "resources": tr("资源"), "noFolders": tr("暂无最近文件夹"),
		"folder": tr("最近文件夹"), "settings": tr("设置"), "github": tr("GitHub 项目"),
		"documents": tr("最近文档"), "recover": tr("恢复文档"),
		"search": tr("搜索名称或路径"), "empty": tr("暂无最近文档"), "noMatch": tr("没有匹配的文档"),
		"noRecovery": tr("没有可恢复的文档"),
	})
	if err != nil {
		return
	}
	text := C.CString(string(data))
	defer C.free(unsafe.Pointer(text))
	C.openSolidHomeUpdate(p.window, text)
}

// AppKit actions originate on the main thread. Capture the selected entry
// before posting, since an asynchronous history refresh can reorder rows.
//
//export openSolidHomeAction
func openSolidHomeAction(token C.uintptr_t, action *C.char, index C.long) {
	s := cgo.Handle(token).Value().(*nativeWorkspace)
	history := s.home.history.Peek()
	command, i := C.GoString(action), int(index)
	w := s.window
	w.Update(func() {
		if w.IsDestroyed() {
			return
		}
		switch command {
		case "close":
			s.dismissHome()
		case "part", "assembly", "drawing":
			s.homeNew(command)
		case "open":
			s.homeOpenFile("", recentDocument{})
		case "folder":
			if i >= 0 && i < len(history.folders) {
				s.homeOpenFile(history.folders[i], recentDocument{})
			}
		case "document":
			if i >= 0 && i < len(history.documents) {
				s.homeOpenFile("", history.documents[i])
			}
		case "home":
			s.showHome()
		case "settings":
			s.openSettings()
		case "github":
			if err := mygo.Shell.OpenExternal(projectURL); err != nil {
				s.home.problem.Set(err.Error())
				s.refreshHome()
			}
		}
	})
}
