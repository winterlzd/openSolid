package main

import (
	"fmt"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func (s *Solid) controlTrial(in cad.ControlEdit, docID string, revision int) (*docTab, *cad.DrawingSheet, []cad.DrawingControl, cad.ControlView, error) {
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		return nil, nil, nil, cad.ControlView{}, err
	}
	if docID != "" && t.id != docID || revision > 0 && t.rev != revision {
		return nil, nil, nil, cad.ControlView{}, fmt.Errorf("工程图已更改，请重新选择标注")
	}
	if t.drwBuild == nil {
		s.rebuildTabLocked(t)
	}
	d := *t.drwDoc
	next, preview, err := sh.TrialControl(t.drwBuild, in, d.NewID("gdt"))
	return t, sh, next, preview, err
}

func (s *Solid) PreviewDrawingControl(in cad.ControlEdit, docID string, revision int) (cad.ControlView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if in.Action == "probe" {
		t, sh, err := s.requireDrawingTab()
		if err != nil {
			return cad.ControlView{}, err
		}
		if docID != "" && t.id != docID || revision > 0 && t.rev != revision {
			return cad.ControlView{}, fmt.Errorf("工程图已更改，请重新选择引线")
		}
		v := sh.View(in.ViewID)
		if in.Anchor == nil || v == nil || v.Kind == "section" || v.Kind == "detail" || t.drwBuild == nil {
			return cad.ControlView{}, fmt.Errorf("请在普通投影视图选择一条直线或整圆")
		}
		_, pt, err := t.drwBuild.Views[in.ViewID].BindControlTarget(*in.Anchor, 1.5)
		if err != nil {
			return cad.ControlView{}, err
		}
		return cad.ControlView{Item: cad.DrawingControl{ViewID: in.ViewID, Anchor: pt}}, nil
	}
	_, _, _, v, err := s.controlTrial(in, docID, revision)
	return v, err
}

func (s *Solid) ApplyDrawingControl(in cad.ControlEdit, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, sh, next, v, err := s.controlTrial(in, docID, revision)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	action := "编辑"
	if in.ID == "" {
		action = "新建"
	} else if in.Action == "delete" {
		action = "删除"
	} else if in.Action == "move" {
		action = "移动"
	} else if in.Action == "reattach" {
		action = "重新关联"
	}
	name := "工程图标注"
	if v.Item.Finish != nil {
		name = "表面粗糙度"
	} else if in.Action == "delete" {
		for _, c := range sh.Controls {
			if c.ID == in.ID && c.Finish != nil {
				name = "表面粗糙度"
				break
			}
		}
	}
	t.pushUndo(action + name)
	if in.ID == "" {
		t.drwDoc.NewID("gdt")
	}
	t.created = v.Item.ID
	sh.Controls = next
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.last = "已" + action + name
	return s.unlockAndNotify(false), nil
}
