package main

import (
	"os"
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

func TestWindowsProgress(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("requires Windows desktop")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := syscall.UTF16FromString("STATIC")
	owner, _, err := windowsUser32DLL.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(&class[0])), 0, 0x80000000, 0, 0, 480, 320, 0, 0, 0, 0)
	if owner == 0 {
		t.Fatal(err)
	}
	defer windowsUser32DLL.NewProc("DestroyWindow").Call(owner)
	p, ok := systemProgress(owner).(*winProgress)
	if !ok {
		t.Fatal("missing native progress dialog")
	}
	p.update("打开文档", "正在读取文件…")
	enabled := windowsUser32DLL.NewProc("IsWindowEnabled")
	before, _, _ := enabled.Call(owner)
	var name [64]uint16
	windowsUser32DLL.NewProc("GetClassNameW").Call(p.bar, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	p.close()
	after, _, _ := enabled.Call(owner)
	if before != 0 || after == 0 || syscall.UTF16ToString(name[:]) != "msctls_progress32" {
		t.Fatal("wrong progress control or owner state")
	}
}
