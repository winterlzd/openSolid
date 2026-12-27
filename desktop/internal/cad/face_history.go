package cad

import (
	"fmt"
	"maps"
	"slices"
)

// FaceStep describes live authoring names at a successful feature boundary.
// It is not a claim that the kernel identified every unchanged surface.
// Removed triangles do not count as a deletion while the same name survives.
type FaceStep struct {
	FeatureID string `json:"featureId"`
	TopoHistoryDelta
}

type faceRecorder struct {
	active faceSet
	count  int
}

// Single picks (sketch planes and mates) do not need a map of the entire
// history. Stop at the first break even when the same name appears later.
func (b *BuildResult) liveFace(id TopoID) (TopoID, error) {
	if b.HistoryLimited || b.Retained {
		return "", fmt.Errorf("无法验证面 %s 的重建历史", id)
	}
	source := id
	for _, step := range b.FaceHistory {
		if slices.Contains(step.Deleted, id) {
			return "", fmt.Errorf("面 %s 已删除，请重新选择参考", source)
		}
		if len(step.Modified) == 0 {
			continue
		}
		result := step.resolveExisting(id)
		switch result.Status {
		case TopoRefMerged:
			return "", fmt.Errorf("面 %s 已合并，请重新选择参考", source)
		case TopoRefSplit, TopoRefMissing:
			return "", fmt.Errorf("面 %s 已分裂，请重新选择参考", source)
		default:
			id = result.NewTopoID
		}
	}
	return id, nil
}

// A pick can originate at the feature that generated it.
func (step FaceStep) resolveExisting(id TopoID) TopoRefOutcome {
	step.Generated = nil
	return step.ResolveTopoID(id, nil)
}

// Resolve aliases in reverse history order, once per selection set. Only a
// one-to-one replacement can carry an older reference. A surviving fragment
// or a later reuse of a deleted name must not silently acquire the old role.
func faceAliases(history []FaceStep) map[TopoID]TopoID {
	var aliases map[TopoID]TopoID
	for i := len(history) - 1; i >= 0; i-- {
		step := history[i]
		if len(step.Modified)+len(step.Deleted) == 0 {
			continue
		}
		if aliases == nil {
			aliases = make(map[TopoID]TopoID)
		}
		// All replacements in a feature are simultaneous. Only follow
		// descendants from later features, never another sibling rename.
		nextStep := map[TopoID]TopoID{}
		parents := map[TopoID]TopoID{}
		for _, m := range step.Modified {
			for _, child := range m.NewTopoIDs {
				if old, ok := parents[child]; ok && old != m.OldTopoID {
					parents[child] = ""
				} else {
					parents[child] = m.OldTopoID
				}
			}
		}
		for _, m := range step.Modified {
			var target TopoID
			if !m.WasSplit && len(m.NewTopoIDs) == 1 && parents[m.NewTopoIDs[0]] == m.OldTopoID {
				target = m.NewTopoIDs[0]
				if successor, ok := aliases[target]; ok {
					target = successor
				}
			}
			if prev, ok := nextStep[m.OldTopoID]; ok && prev != target {
				target = ""
			}
			nextStep[m.OldTopoID] = target
		}
		maps.Copy(aliases, nextStep)
		for _, old := range step.Deleted {
			aliases[old] = ""
		}
	}
	return aliases
}

// Use actual triangle labels rather than the descriptor dictionary. The
// latter can retain stale entries used by the exact reconstruction path.
// Replaying cached checkpoints and full evaluation yields the same changes.
func (r *faceRecorder) capture(b *BuildResult, feature string) {
	if b.HistoryLimited {
		return
	}
	live := faceSet{}
	children := map[TopoID][]TopoID{}
	var replaced TopoID
	var step FaceStep
	step.FeatureID = feature
	for _, m := range b.Bodies {
		if m == nil {
			continue
		}
		for _, id := range m.FaceIDs {
			if id == "" || live[id] {
				continue
			}
			live[id] = true
			if r.active[id] {
				continue
			}
			sf := m.Faces[id]
			if sf.replaces != "" && sf.FeatureID == feature && r.active[sf.replaces] {
				replaced = sf.replaces
				children[replaced] = append(children[replaced], id)
			} else if sf.ParentID != "" && sf.SplitBy == feature && r.active[sf.ParentID] {
				children[sf.ParentID] = append(children[sf.ParentID], id)
			} else {
				step.Generated = append(step.Generated, id)
			}
		}
	}
	for id := range r.active {
		if !live[id] && children[id] == nil {
			step.Deleted = append(step.Deleted, id)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(children)) {
		ids := children[id]
		if live[id] {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		step.Modified = append(step.Modified, TopoModifiedEntry{OldTopoID: id, NewTopoIDs: ids, WasSplit: id != replaced || len(ids) > 1})
		r.count += len(ids)
	}
	r.active = live
	if step.IsEmpty() {
		return
	}
	r.count += len(step.Generated) + len(step.Deleted)
	if r.count > 65536 {
		b.HistoryLimited = true
		return
	}
	slices.Sort(step.Generated)
	slices.Sort(step.Deleted)
	b.FaceHistory = append(b.FaceHistory, step)
}

// Follow split lineage starting at the step at which the queried face
// existed. Preserve the split even when all but one of the branches vanish.
func (b *BuildResult) FaceDescendants(id TopoID) TopoRefOutcome {
	outcome := TopoRefOutcome{Kind: "face", OldTopoID: id, Status: TopoRefMissing}
	if id == "" || b == nil || b.Retained || b.HistoryLimited {
		return outcome
	}
	ids := faceSet{id: true}
	split, merged := false, false
	for _, step := range b.FaceHistory {
		if len(step.Deleted)+len(step.Modified) == 0 {
			continue
		}
		next := faceSet{}
		for old := range ids {
			result := step.resolveExisting(old)
			switch result.Status {
			case TopoRefSplit, TopoRefMerged:
				split = split || result.Status == TopoRefSplit
				merged = merged || result.Status == TopoRefMerged
				for _, child := range result.Candidates {
					next[child] = true
				}
			case TopoRefRemapped, TopoRefUnchanged:
				next[result.NewTopoID] = true
			}
		}
		ids = next
	}
	seen := faceSet{}
	for _, body := range b.BodyTess {
		if body == nil {
			continue
		}
		for _, f := range body.FaceGroups {
			if !ids[f.ID] {
				continue
			}
			if f.Disconnected || seen[f.ID] {
				split = true
				delete(ids, f.ID)
			}
			seen[f.ID] = true
		}
	}
	for name := range ids {
		if !seen[name] {
			delete(ids, name)
		}
	}
	if split && len(seen) > 0 {
		outcome.Status = TopoRefSplit
		outcome.Candidates = slices.Sorted(maps.Keys(ids))
	} else if merged && len(ids) > 0 {
		outcome.Status = TopoRefMerged
		outcome.Candidates = slices.Sorted(maps.Keys(ids))
	} else if ids[id] {
		outcome.Status, outcome.NewTopoID = TopoRefUnchanged, id
	} else if len(ids) == 1 {
		for name := range ids {
			outcome.Status, outcome.NewTopoID = TopoRefRemapped, name
		}
	}
	return outcome
}
