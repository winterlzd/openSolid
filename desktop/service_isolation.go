package main

import (
	"fmt"
	"slices"
	"strconv"
)

// Isolation changes only the current tab's viewport. The saved model,
// explicit visibility, mass, mates and export jobs keep their own state.
type ViewIsolation struct {
	Mode string   `json:"mode"`
	IDs  []string `json:"ids"`
}

type viewIsolation struct {
	ViewIsolation
	bodyRev int
}

func (t *docTab) activeIsolation() *ViewIsolation {
	if t.isolation == nil {
		return nil
	}
	// Body ordinals and instance IDs can be reused by a later build.
	if t.isolation.bodyRev != t.bodyRev || t.editID != "" || t.edit3DID != "" {
		t.isolation = nil
		return nil
	}
	return &t.isolation.ViewIsolation
}

func (t *docTab) isolationView() *ViewIsolation {
	v := t.activeIsolation()
	if v == nil {
		return nil
	}
	return &ViewIsolation{Mode: v.Mode, IDs: slices.Clone(v.IDs)}
}

// SetIsolation enters, switches or exits a temporary display mode. Change
// the mode with no IDs to keep the current set. Validate the entire request
// before publishing a single snapshot, even in a large assembly.
func (s *Solid) SetIsolation(ids []string, mode, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t := s.ws.activeTab()
	fail := func(msg string) (Snapshot, error) {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("%s", msg)
	}
	if t == nil || docID == "" || t.id != docID || revision != t.rev || t.editID != "" || t.edit3DID != "" || t.dragSession != nil || t.asmDrag != nil || s.dragPreview != nil {
		return fail("当前文档或编辑状态已变化，请重试")
	}
	current := t.activeIsolation()
	if mode == "exit" {
		if len(ids) != 0 || current == nil {
			return fail("没有可退出的孤立显示")
		}
		t.isolation = nil
		t.last = "已退出孤立"
	} else {
		if mode != "hidden" && mode != "transparent" && !(mode == "wire" && t.kind == DocKindAssembly) {
			return fail("此文档不支持指定的孤立显示方式")
		}
		if len(ids) == 0 && current != nil {
			ids = current.IDs
		}
		if len(ids) == 0 || len(ids) > 1024 {
			return fail("请选择 1 至 1024 个可见实体或顶层零部件")
		}
		available := map[string]bool{}
		switch {
		case t.kind == DocKindPart && t.partBuild != nil && !t.partBuild.Retained:
			for i := range t.partBuild.Bodies {
				id := "body" + strconv.Itoa(i+1)
				if !t.hiddenIDs["body:"+id] {
					available[id] = true
				}
			}
		case t.kind == DocKindAssembly && t.asmBuild != nil:
			for _, root := range t.asmBuild.Roots {
				if root == nil || root.Comp == nil || root.Comp.Hidden || root.Comp.Suppressed {
					continue
				}
				available[root.Comp.ID] = true
			}
		default:
			return fail("孤立显示需要多实体零件或装配体")
		}
		if len(ids) >= len(available) {
			return fail("至少需要保留一个未选中的可见实体或零部件")
		}
		for _, id := range ids {
			if !available[id] {
				return fail("仅可孤立当前可见且不重复的实体或顶层零部件")
			}
			delete(available, id)
		}
		ids = slices.Clone(ids)
		slices.Sort(ids)
		t.isolation = &viewIsolation{ViewIsolation: ViewIsolation{Mode: mode, IDs: ids}, bodyRev: t.bodyRev}
		t.last = fmt.Sprintf("已孤立 %d 项", len(ids))
	}
	t.rev++
	return s.unlockAndNotify(true), nil
}
