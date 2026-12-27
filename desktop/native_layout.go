package main

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The menu and the two panes belong to a window. Neither switching a tab
// nor operating a layout control should change a document or its undo stack.
func (s *nativeWorkspace) applicationMenu() {
	anchor := flat(tr("主菜单")).Style(style.Width(15), style.Height(25), style.NoShrink(true))
	anchor.Children(func() {
		ui.Text("▸").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
	}).OnClick(func() {
		appReg.mu.Lock()
		menu := appReg.menu
		appReg.mu.Unlock()
		if menu != nil && s.window != nil {
			r := anchor.Bounds()
			menu.PopupAt(s.window, int(r.X), int(r.Y+r.H))
		}
	})
}

func (s *nativeWorkspace) toggleWorkspace(key string) {
	if s.state.Peek().DocType == "home" || s.dialog.Peek() != nil || s.home.open.Peek() ||
		s.settingsOpen || s.searchOpen.Peek() || s.newOpen.Peek() {
		return
	}
	switch key {
	case "F9":
		s.managerHidden.Set(!s.managerHidden.Peek())
	case "F10":
		s.toolsHidden.Set(!s.toolsHidden.Peek())
	}
}

func (s *nativeWorkspace) managerToggle() {
	ui.DynamicOn(s.managerHidden.Get, func(hidden bool) {
		label, chevron := "隐藏设计树区域 (F9)", "◂"
		if hidden {
			label, chevron = "显示设计树区域 (F9)", "▸"
		}
		flat(tr(label)).Style(style.Position(style.Absolute), style.Left(0), style.Top(style.Percent(48)),
			style.Width(11), style.Height(36), style.Radius(1),
			style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
			style.Hover(style.Background(style.Palette.SurfaceHover))).Children(func() {
			ui.Text(chevron).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
		}).OnClick(func() { s.toggleWorkspace("F9") })
	})
}

func (s *nativeWorkspace) ribbonToggle() {
	ui.DynamicOn(s.minimized.Get, func(compact bool) {
		label, chevron := "收起命令管理器", "⌃"
		if compact {
			label, chevron = "展开命令管理器", "⌄"
		}
		flat(tr(label)).Style(style.Width(25), style.Height(24), style.NoShrink(true)).Children(func() {
			ui.Text(chevron).Style(style.FontSize(15), style.TextColor(style.Palette.TextMuted))
		}).OnClick(func() { s.minimized.Set(!compact) })
	})
}
