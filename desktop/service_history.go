package main

import (
	"fmt"
	"maps"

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
