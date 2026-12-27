package main

import (
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A consumed sketch belongs to its feature. A rollback position is always
// between complete branches, even when the same sketch appears twice.
func withRollbackBar(keys []treeKey, after string) []treeKey {
	pos := -1
	for i, k := range keys {
		if k.kind != "feature" {
			continue
		}
		if after == "__start__" {
			pos = i
			break
		}
		if after == "" || k.id == after {
			pos = i + 1
			for pos < len(keys) && keys[pos].parent == k.id {
				pos++
			}
			if after != "" {
				break
			}
		}
	}
	if pos < 0 {
		return keys
	}
	return slices.Insert(keys, pos, treeKey{doc: keys[0].doc, kind: "rollback", id: after})
}

type historyRows map[treeKey]ui.Element

// Use mounted row bounds in window coordinates so scrolling, high DPI
// and nested sketches do not change the drop target.
func (rows historyRows) target(st *workspaceState, y float32) (after string, edge float32) {
	after = "__start__"
	for _, it := range st.Tree {
		if it.Kind != "feature" && it.Parent == "" {
			continue
		}
		el, ok := rows[it.key(st.DocID)]
		if !ok {
			continue
		}
		r := el.Bounds()
		if it.Kind == "feature" {
			if y < r.Center().Y {
				return after, r.Y
			}
			after = it.ID
		}
		edge = r.Y + r.H
	}
	// The position after the last feature always follows the live end.
	return "", edge
}

func (s *nativeWorkspace) rollbackBar(rows historyRows) {
	bar := ui.Box().Label(tr("退回控制棒")).Tooltip(tr("拖动到特征之间，双击退回到结尾")).
		Style(style.Width(style.Fill), style.Height(9), style.NoShrink(true), style.Cursor(style.CursorResizeNS), style.Justify(style.Center))
	shift := ui.NewSignal(float32(0))
	bar.Children(func() {
		ui.Box().Style(style.Height(3), style.Radius(1), style.Background(style.Palette.Accent))
		ui.DynamicOn(shift.Get, func(y float32) {
			if y != 0 {
				ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(y-1),
					style.Height(2), style.Background(style.Hex("#f98a22")))
			}
		})
	})

	var start *workspaceState
	var startY float32
	var double bool
	bar.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button == 0 {
				start, startY, double = s.state.Peek(), ev.Window.Y, ev.Clicks == 2
			}
		case ui.PointerCancel:
			start = nil
			shift.Set(0)
		case ui.PointerMove, ui.PointerRelease:
			if start == nil || ev.Button != 0 {
				return
			}
			prev := start
			if ev.Kind == ui.PointerRelease {
				start = nil
				shift.Set(0)
			}
			st := s.state.Peek()
			if st.DocID != prev.DocID || st.Revision != prev.Revision || st.Tool != "" ||
				st.EditorID != "" || s.managerHidden.Peek() || strings.TrimSpace(s.filter.Peek()) != "" {
				return
			}
			moved := math.Abs(float64(ev.Window.Y-startY)) >= 3
			target, edge := rows.target(st, ev.Window.Y)
			if ev.Kind == ui.PointerMove {
				if moved && target != prev.RollbackAfter {
					shift.Set(edge - bar.Bounds().Y)
				} else {
					shift.Set(0)
				}
				return
			}
			if !moved {
				if !double {
					return
				}
				target = ""
			}
			if target != st.RollbackAfter {
				s.send("rollback", target, map[string]any{"docID": st.DocID, "revision": st.Revision})
			}
		}
	})
}
