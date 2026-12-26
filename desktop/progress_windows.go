package main

import (
	"syscall"
	"unsafe"
)

// Modeless Win32 dialog with a disabled owner. The application message
// loop continues dispatching worker updates and native marquee animation.
type winProgress struct {
	owner, dialog, bar uintptr
	restore            bool
}

var progressDialogProc = syscall.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
	if msg == 0x111 && uint16(wp) == 2 || msg == 0x100 && wp == 0x1b {
		requestProgressCancel(hwnd)
		return 1
	}
	switch msg {
	case 0x110, 0x10, 0x111: // WM_INITDIALOG, WM_CLOSE, WM_COMMAND (Esc)
		return 1
	}
	return 0
})

func systemProgress(owner uintptr) progressPanel {
	if owner == 0 {
		return nil
	}
	init := [2]uint32{8, 0x20} // ICC_PROGRESS_CLASS
	ok, _, _ := syscall.NewLazyDLL("comctl32.dll").NewProc("InitCommonControlsEx").Call(uintptr(unsafe.Pointer(&init)))
	if ok == 0 {
		return nil
	}
	t := optionsTemplate{0x08c0, 0x80c0, 0, 0, 0, 0, 0, 236, 70, 0, 0}
	t.text("openSolid")
	t = append(t, 9)
	t.text("Segoe UI")
	t.add(0x82, 10, 14, 10, 146, 12, winVisible, "")
	t.add(0x80, 2, 162, 5, 60, 18, winTab, tr("取消"))
	t.add(0x82, 11, 14, 46, 208, 13, winVisible, "")
	// DLGTEMPLATE uses a UTF-16 class name for non-standard controls.
	if len(t)%2 != 0 {
		t = append(t, 0)
	}
	t[4]++
	t = append(t, 8, 0x5000, 0, 0, 14, 27, 208, 11, 12) // WS_CHILD | WS_VISIBLE | PBS_MARQUEE
	t.text("msctls_progress32")
	t = append(t, 0, 0)
	dialog, _, _ := windowsUser32DLL.NewProc("CreateDialogIndirectParamW").Call(0, uintptr(unsafe.Pointer(&t[0])), owner, progressDialogProc, 0)
	if dialog == 0 {
		return nil
	}
	bar, _, _ := settingsChild.Call(dialog, 12)
	if bar == 0 {
		windowsUser32DLL.NewProc("DestroyWindow").Call(dialog)
		return nil
	}
	wasDisabled, _, _ := settingsEnable.Call(owner, 0)
	settingsMessage.Call(bar, 0x40a, 1, 30) // PBM_SETMARQUEE
	settingsShow.Call(dialog, 5)
	return &winProgress{owner, dialog, bar, wasDisabled == 0}
}

func (p *winProgress) update(title, detail string) {
	set := windowsUser32DLL.NewProc("SetDlgItemTextW")
	for i, text := range []string{title, detail} {
		buf, _ := syscall.UTF16FromString(text)
		set.Call(p.dialog, uintptr(10+i), uintptr(unsafe.Pointer(&buf[0])))
	}
}

func (p *winProgress) setCancel(action *progressCancel) {
	setProgressCancel(p.dialog, action)
	button, _, _ := settingsChild.Call(p.dialog, 2)
	var show uintptr
	if action != nil {
		show = 5
	}
	settingsShow.Call(button, show)
}

func (p *winProgress) close() {
	setProgressCancel(p.dialog, nil)
	settingsMessage.Call(p.bar, 0x40a, 0, 0)
	if p.restore {
		settingsEnable.Call(p.owner, 1)
	}
	windowsUser32DLL.NewProc("DestroyWindow").Call(p.dialog)
}
