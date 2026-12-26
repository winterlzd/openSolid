package main

import (
	"log"
	"slices"
	"strconv"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

// Standard DLGTEMPLATE in dialog units. The dialog manager handles the system
// font, focus, accelerator keys, tab order and modal ownership.
type optionsTemplate []uint16

func (t *optionsTemplate) text(s string) {
	*t = append(*t, utf16.Encode([]rune(s))...)
	*t = append(*t, 0)
}
func (t *optionsTemplate) add(class, id, x, y, w, h uint16, style uint32, label string) {
	if len(*t)%2 != 0 {
		*t = append(*t, 0)
	}
	(*t)[4]++
	style |= 0x40000000 // WS_CHILD
	*t = append(*t, uint16(style), uint16(style>>16), 0, 0, x, y, w, h, id, 0xffff, class)
	t.text(label)
	*t = append(*t, 0)
}

const (
	winTab     = 0x00010000
	winVisible = 0x10000000
	winSidebar = 10
	winHeader  = 11
	winNote    = 12
)

var (
	settingsMessage    = windowsUser32DLL.NewProc("SendMessageW")
	settingsChild      = windowsUser32DLL.NewProc("GetDlgItem")
	settingsEnd        = windowsUser32DLL.NewProc("EndDialog")
	settingsShow       = windowsUser32DLL.NewProc("ShowWindow")
	settingsEnable     = windowsUser32DLL.NewProc("EnableWindow")
	settingsGDI        = syscall.NewLazyDLL("gdi32.dll")
	settingsDeleteFont = settingsGDI.NewProc("DeleteObject")
	settingsProc       = syscall.NewCallback(settingsDialogProc)
	// Accessed only by the Win32 event loop, including nested modal calls.
	activeSettings *winSettings
)

type winSettings struct {
	pages   []settingsPage
	page    int
	dialog  uintptr
	fields  map[string]uint16
	fonts   map[uint16]uintptr
	result  map[string]string
	loading bool
}

func (d *winSettings) child(id uint16) uintptr {
	w, _, _ := settingsChild.Call(d.dialog, uintptr(id))
	return w
}
func (d *winSettings) message(id uint16, msg, arg uintptr, text string) uintptr {
	buf := append(utf16.Encode([]rune(text)), 0)
	value, _, _ := settingsMessage.Call(d.child(id), msg, arg, uintptr(unsafe.Pointer(&buf[0])))
	return value
}
func (d *winSettings) read(r settingRow) string {
	w := d.child(d.fields[r.Key])
	switch r.Kind {
	case "check":
		state, _, _ := settingsMessage.Call(w, 0xf0, 0, 0) // BM_GETCHECK
		return strconv.FormatBool(state == 1)
	case "select":
		index, _, _ := settingsMessage.Call(w, 0x147, 0, 0) // CB_GETCURSEL
		if index < uintptr(len(r.IDs)) {
			return r.IDs[index]
		}
		return r.Value
	default:
		var buf [512]uint16
		settingsMessage.Call(w, 0x0d, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
		return syscall.UTF16ToString(buf[:])
	}
}
func (d *winSettings) write(r settingRow, v string) {
	id := d.fields[r.Key]
	switch r.Kind {
	case "check":
		var state uintptr
		if v == "true" {
			state = 1
		}
		settingsMessage.Call(d.child(id), 0xf1, state, 0) // BM_SETCHECK
	case "select":
		settingsMessage.Call(d.child(id), 0x14e, uintptr(slices.Index(r.IDs, v)), 0) // CB_SETCURSEL
	default:
		d.message(id, 0x0c, 0, v)
	}
}
func (d *winSettings) refresh() {
	page := d.pages[d.page]
	values := map[string]string{}
	for _, r := range page.Rows {
		values[r.Key] = d.read(r)
	}
	for _, r := range page.Rows {
		id := d.fields[r.Key]
		var enabled uintptr = 1
		if r.Disabled || r.Requires != "" && values[r.Requires] != r.When {
			enabled = 0
		}
		settingsEnable.Call(d.child(id), enabled)
		if r.Kind != "text" {
			continue
		}
		family := map[string]string{"custom": values[r.Key], "fangsong": "Zhuque Fangsong", "heiti": "Microsoft YaHei", "songti": "SimSun", "mono": "Consolas", "kaiti": "KaiTi", "system": "Segoe UI"}[values[r.Requires]]
		if r.Requires == "drawingFont.preset" && values[r.Requires] == "fangsong" {
			family = "openSolid Drawing GB"
		}
		face := append(utf16.Encode([]rune(family)), 0)
		var rect = windowsRect{Bottom: 11}
		windowsUser32DLL.NewProc("MapDialogRect").Call(d.dialog, uintptr(unsafe.Pointer(&rect)))
		font, _, _ := settingsGDI.NewProc("CreateFontW").Call(uintptr(-rect.Bottom), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 0, 0, uintptr(unsafe.Pointer(&face[0])))
		settingsMessage.Call(d.child(id+2), 0x30, font, 1) // WM_SETFONT
		if old := d.fonts[id]; old != 0 {
			settingsDeleteFont.Call(old)
		}
		d.fonts[id] = font
	}
}
func (d *winSettings) selectPage(page int) {
	if page < 0 || page >= len(d.pages) {
		return
	}
	d.page = page
	d.message(winHeader, 0x0c, 0, d.pages[page].Title)
	d.message(winNote, 0x0c, 0, d.pages[page].Note)
	for i, p := range d.pages {
		var visible uintptr
		if i == page {
			visible = 5
		}
		for _, r := range p.Rows {
			id := d.fields[r.Key]
			settingsShow.Call(d.child(id), visible)
			if r.Kind != "check" {
				settingsShow.Call(d.child(id+1), visible)
			}
			if r.Kind == "text" {
				settingsShow.Call(d.child(id+2), visible)
			}
		}
	}
	d.refresh()
}

func settingsDialogProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	d := activeSettings
	if d == nil || d.loading {
		return 0
	}
	switch msg {
	case 0x110: // WM_INITDIALOG
		d.dialog = hwnd
		d.loading = true
		for _, p := range d.pages {
			d.message(winSidebar, 0x180, 0, p.Title) // LB_ADDSTRING
			for _, r := range p.Rows {
				for _, name := range r.Labels {
					d.message(d.fields[r.Key], 0x143, 0, name)
				}
				d.write(r, r.Value)
			}
		}
		settingsMessage.Call(d.child(winSidebar), 0x186, 0, 0)
		d.selectPage(0)
		d.loading = false
	case 0x111: // WM_COMMAND
		id, code := uint16(wParam), wParam>>16
		switch id {
		case 1, 2:
			if id == 1 {
				d.result = map[string]string{}
				for _, p := range d.pages {
					for _, r := range p.Rows {
						d.result[r.Key] = d.read(r)
					}
				}
			}
			settingsEnd.Call(hwnd, uintptr(id))
		case 3, 4:
			d.loading = true
			for i, p := range d.pages {
				if id == 4 || d.page == i {
					for _, r := range p.Rows {
						if !r.Disabled {
							d.write(r, r.Reset)
						}
					}
				}
			}
			d.refresh()
			d.loading = false
		case winSidebar:
			if code == 1 {
				index, _, _ := settingsMessage.Call(d.child(winSidebar), 0x188, 0, 0)
				d.selectPage(int(index))
			}
		default:
			if code == 0 || code == 1 || code == 0x300 {
				d.refresh()
			} // click, selection or text changed
		}
	case 0x10:
		settingsEnd.Call(hwnd, 2)
	default:
		return 0
	}
	return 1
}

func systemSettings(owner uintptr, pages []settingsPage) map[string]string {
	d := &winSettings{pages: pages, fields: map[string]uint16{}, fonts: map[uint16]uintptr{}}
	// WS_POPUP | WS_CAPTION | WS_SYSMENU | DS_MODALFRAME | DS_CENTER | DS_SETFONT
	t := optionsTemplate{0x0840 | 0x80, 0x80c8, 0, 0, 0, 0, 0, 446, 286, 0, 0}
	t.text(tr("openSolid 设置"))
	t = append(t, 9)
	t.text("Segoe UI")
	t.add(0x83, winSidebar, 9, 10, 102, 236, winVisible|winTab|0x00a00101, "")
	t.add(0x82, winHeader, 126, 13, 306, 14, winVisible, "")
	t.add(0x82, winNote, 126, 204, 302, 41, winVisible, "")
	id := uint16(100)
	for _, p := range pages {
		y := uint16(34)
		for _, r := range p.Rows {
			d.fields[r.Key] = id
			if r.Kind == "check" {
				t.add(0x80, id, 126, y, 302, 15, winTab|3, r.Label)
			} else {
				t.add(0x82, id+1, 126, y+2, 150, 14, 0, r.Label)
				if r.Kind == "select" {
					t.add(0x85, id, 276, y, 152, 130, winTab|0x200003, "")
				} else {
					t.add(0x81, id, 276, y, 152, 15, winTab|0x800080, "")
					t.add(0x82, id+2, 126, y+19, 302, 17, 0, tr("前视基准面  ·  Ø28.00 ±0.05  ·  剖面 A-A"))
					y += 20
				}
			}
			y += 23
			id += 3
		}
	}
	t.add(0x80, 3, 9, 257, 64, 18, winVisible|winTab, tr("重置本页"))
	t.add(0x80, 4, 78, 257, 64, 18, winVisible|winTab, tr("全部重置"))
	t.add(0x80, 1, 304, 257, 62, 18, winVisible|winTab|1, tr("确定"))
	t.add(0x80, 2, 373, 257, 62, 18, winVisible|winTab, tr("取消"))
	previous := activeSettings
	activeSettings = d
	defer func() { activeSettings = previous }()
	for _, data := range [][]byte{fangSong, drawingFont} {
		var count uint32
		font, _, _ := settingsGDI.NewProc("AddFontMemResourceEx").Call(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0, uintptr(unsafe.Pointer(&count)))
		if font != 0 {
			defer settingsGDI.NewProc("RemoveFontMemResourceEx").Call(font)
		}
	}
	status, _, err := windowsUser32DLL.NewProc("DialogBoxIndirectParamW").Call(0, uintptr(unsafe.Pointer(&t[0])), owner, settingsProc, 0)
	for _, f := range d.fonts {
		if f != 0 {
			settingsDeleteFont.Call(f)
		}
	}
	if int(status) == -1 {
		log.Printf("打开设置窗口失败: %v", err)
	}
	return d.result
}
