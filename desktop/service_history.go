package main

import (
	"fmt"
	"maps"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Expose direct parents and downstream references before a tree operation.
func (s *Solid) HistoryImpact(id string) (cad.HistoryImpact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return cad.HistoryImpact{}, err
	}
	return t.partDoc.Impact(id, t.partBuild)
}

func applyHistoryLocked(t *docTab, in cad.HistoryChange) error {
	if t.editID != "" || t.edit3DID != "" || t.dragSession != nil {
		return fmt.Errorf("请先完成草图编辑")
	}
	doc, build, err := t.partDoc.ApplyHistory(in, t.partBuild)
	if err != nil {
		return err
	}
	if in.Action == "delete" {
		// Copy rather than sharing the map with an outer batch's rollback.
		t.hiddenIDs = maps.Clone(t.hiddenIDs)
		kept := map[string]bool{}
		for _, node := range doc.History(build) {
			kept[node.ID] = true
		}
		for _, node := range t.partDoc.History(t.partBuild) {
			if !kept[node.ID] {
				delete(t.hiddenIDs, node.Kind+":"+node.ID)
			}
		}
	}
	t.partDoc, t.partBuild = doc, build
	return nil
}

// ChangeHistory checks that a confirmation was made for the same revision.
// Nothing is published to assemblies or drawings until trial rebuild succeeds.
func (s *Solid) ChangeHistory(in cad.HistoryChange, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	if docID != "" && docID != t.id || revision != 0 && revision != t.rev {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("历史已更改，请重新检查父子关系")
	}
	desc := map[string]string{"delete": "删除历史节点", "suppress": "压缩或解除压缩", "reorder": "调整特征顺序"}[in.Action]
	before := t.captureFrame(desc)
	trial := *t
	if err := applyHistoryLocked(&trial, in); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	if err := s.activateTrialLocked(t, trial.partDoc, trial.partBuild, false); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t.partDoc, t.partBuild, t.hiddenIDs = trial.partDoc, trial.partBuild, trial.hiddenIDs
	t.pushFrame(before)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.sketchRev++
	t.last = "已完成" + desc
	s.propagatePartUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(false), nil
}

func (s *Solid) historyCommand(in cad.HistoryChange) Snapshot {
	state, err := s.ChangeHistory(in, "", 0)
	if err != nil {
		state = s.State()
		state.Message = err.Error()
	}
	return state
}

func newReferenceAxis(t *docTab, in RefAxisInput) (*cad.RefAxis, error) {
	kind := in.Kind
	if kind == "" {
		switch {
		case in.EdgeID != "":
			kind = "edge"
		case in.Plane1 != "" || in.Plane2 != "":
			kind = "twoPlane"
		case in.A.Dist(in.B) > 1e-6:
			kind = "twoPoint"
		default:
			kind = "dir"
		}
	}
	axis := &cad.RefAxis{Kind: kind, Name: strings.TrimSpace(in.Name)}
	if axis.Name == "" {
		axis.Name = fmt.Sprintf("基准轴%d", len(t.partDoc.RefAxes)+1)
	}
	switch {
	case kind == "twoPlane":
		if in.Plane1 == "" || in.Plane2 == "" {
			return nil, fmt.Errorf("请选择两个基准面")
		}
		axis.Plane1, axis.Plane2 = in.Plane1, in.Plane2
	case kind == "edge" && in.EdgeID != "":
		axis.EdgeID = cad.TopoID(in.EdgeID)
		axis.Dir = in.B.Sub(in.A).Unit()
	default:
		a, b := in.A, in.B
		if kind == "dir" {
			a, b = in.Origin, in.Dir
		}
		o, v, err := cad.BuildRefAxis(kind, cad.Plane{}, cad.Plane{}, a, b)
		if err != nil {
			return nil, err
		}
		axis.Origin, axis.Dir = o, v
	}
	if err := t.partDoc.ResolveAxis(t.partBuild, axis); err != nil {
		return nil, err
	}
	return axis, nil
}
