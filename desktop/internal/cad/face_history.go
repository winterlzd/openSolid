package cad

import (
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
	split := false
	for _, step := range b.FaceHistory {
		for _, change := range step.Modified {
			if !ids[change.OldTopoID] {
				continue
			}
			delete(ids, change.OldTopoID)
			for _, child := range change.NewTopoIDs {
				ids[child] = true
			}
			split = split || change.WasSplit
		}
		for _, old := range step.Deleted {
			delete(ids, old)
		}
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
	} else if ids[id] {
		outcome.Status, outcome.NewTopoID = TopoRefUnchanged, id
	} else if len(ids) == 1 {
		for name := range ids {
			outcome.Status, outcome.NewTopoID = TopoRefRemapped, name
		}
	}
	return outcome
}
