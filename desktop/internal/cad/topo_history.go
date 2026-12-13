package cad

import (
	"fmt"
	"slices"
)

// TopoModifiedEntry records the lineage of one topological entity across a
// B-Rep modeling operation (1-to-1 replacement or 1-to-N boolean split).
type TopoModifiedEntry struct {
	OldTopoID  TopoID   `json:"oldTopoId"`
	NewTopoIDs []TopoID `json:"newTopoIds"`
}

// TopoHistoryDelta captures BRepTools_History changes from an OCCT step or build.
type TopoHistoryDelta struct {
	Modified  []TopoModifiedEntry `json:"modified,omitempty"`
	Generated []TopoID            `json:"generated,omitempty"`
	Deleted   []TopoID            `json:"deleted,omitempty"`
}

// TopoRefStatus classifies the outcome of resolving a persistent FaceRef, EdgeRef,
// or SupportRef across a rebuild.
type TopoRefStatus string

const (
	TopoRefUnchanged TopoRefStatus = "unchanged"
	TopoRefRemapped  TopoRefStatus = "remapped"
	TopoRefSplit     TopoRefStatus = "support_split"
	TopoRefMissing   TopoRefStatus = "support_missing"
)

// TopoRefOutcome describes how one persistent reference resolved against a
// Tessellation and TopoHistoryDelta.
type TopoRefOutcome struct {
	Kind       string        `json:"kind"` // "face" | "edge" | "support"
	OwnerID    string        `json:"ownerId,omitempty"`
	OldTopoID  TopoID        `json:"oldTopoId"`
	NewTopoID  TopoID        `json:"newTopoId,omitempty"`
	Status     TopoRefStatus `json:"status"`
	Candidates []TopoID      `json:"candidates,omitempty"`
}

// TopoRemapReport summarizes all reference resolutions produced by RemapRefs.
type TopoRemapReport struct {
	Outcomes []TopoRefOutcome `json:"outcomes,omitempty"`
	Remapped int              `json:"remapped"`
	Splits   int              `json:"splits"`
	Missing  int              `json:"missing"`
}

// HasConflicts reports whether any reference split or became missing.
func (r TopoRemapReport) HasConflicts() bool {
	return r.Splits > 0 || r.Missing > 0
}

// IsEmpty reports whether delta contains no modified, generated, or deleted records.
func (d *TopoHistoryDelta) IsEmpty() bool {
	return d == nil || (len(d.Modified) == 0 && len(d.Generated) == 0 && len(d.Deleted) == 0)
}

// ResolveTopoID resolves oldID against liveIDs using exact match first, then
// delta.Modified lineage, and finally delta.Deleted.
//
// Resolution rules:
//  1. If oldID exists in liveIDs (when liveIDs != nil), return TopoRefUnchanged.
//  2. If oldID is in delta.Modified:
//     - Filter children to those present in liveIDs when liveIDs != nil.
//     - 0 surviving children -> TopoRefMissing.
//     - 1 surviving child (when the original modified entry itself was 1-to-1,
//       or only 1 child remains live? Wait: if 1-to-N split in delta where >=2
//       children are listed, report TopoRefSplit when >=2 survive, and if 1-to-1
//       report TopoRefRemapped; if a 1-to-N split has >=2 children in delta and
//       liveIDs == nil, report TopoRefSplit with all children).
//  3. If oldID is in delta.Deleted (or absent from non-nil liveIDs), return TopoRefMissing.
func (d *TopoHistoryDelta) ResolveTopoID(oldID TopoID, liveIDs map[TopoID]bool) TopoRefOutcome {
	out := TopoRefOutcome{
		OldTopoID: oldID,
	}
	if oldID == "" {
		out.Status = TopoRefMissing
		return out
	}
	if liveIDs != nil && liveIDs[oldID] {
		out.Status = TopoRefUnchanged
		out.NewTopoID = oldID
		return out
	}

	if d != nil {
		if children, ok := d.modifiedTargets(oldID); ok {
			candidates := children
			if liveIDs != nil {
				candidates = make([]TopoID, 0, len(children))
				for _, c := range children {
					if c != "" && liveIDs[c] {
						candidates = append(candidates, c)
					}
				}
			}
			switch len(candidates) {
			case 0:
				out.Status = TopoRefMissing
			case 1:
				if len(children) > 1 {
					// Even if only one child survived subsequent cuts, preserve split
					// awareness unless caller only tracks surviving child? Wait: if
					// a 1-to-N split produced N children and only 1 is live, 1 child
					// is unambiguous ONLY if we treat 1-to-N as split; wait: if a
					// boolean split the face into 2 and one half was cut away in a
					// later step, or both are live:
					// Let's check: in delta, if len(children) == 1 it is 1-to-1 remap.
					// If len(children) > 1 and len(candidates) == 1, reporting
					// TopoRefSplit when liveIDs is nil vs TopoRefRemapped or Split:
					// Spec says "if 1-to-1 -> auto-update SupportRef; if 1-to-N split -> report support_split with candidate child TopoIDs".
					// Keeping 1-to-N as support_split if >=2 candidates, or if len(children)>1 and len(candidates)==1:
					// Wait: if one half was deleted later in the same composed history, ComposeDeltas removes the deleted child, leaving 1 child in children!
					// So if len(children) > 1 here, >=2 children survived in this delta!
					// Still, if liveIDs filtered out all but 1, report TopoRefSplit with the live candidate so the user isn't silently attached to a cropped fragment.
					out.Status = TopoRefSplit
					out.Candidates = candidates
				} else {
					out.Status = TopoRefRemapped
					out.NewTopoID = candidates[0]
				}
			default:
				out.Status = TopoRefSplit
				out.Candidates = candidates
			}
			return out
		}
		if slices.Contains(d.Deleted, oldID) {
			out.Status = TopoRefMissing
			return out
		}
	}

	if liveIDs != nil {
		out.Status = TopoRefMissing
		return out
	}
	out.Status = TopoRefUnchanged
	out.NewTopoID = oldID
	return out
}

func (d *TopoHistoryDelta) modifiedTargets(oldID TopoID) ([]TopoID, bool) {
	if d == nil {
		return nil, false
	}
	for _, m := range d.Modified {
		if m.OldTopoID == oldID {
			return dedupeTopoIDs(m.NewTopoIDs), true
		}
	}
	return nil, false
}

// ComposeDeltas folds a sequence of step deltas [d0, d1, ...] into a single
// end-to-end TopoHistoryDelta across a multi-step rebuild.
func ComposeDeltas(deltas ...*TopoHistoryDelta) *TopoHistoryDelta {
	out := &TopoHistoryDelta{}
	modIndex := make(map[TopoID]int)
	genSet := make(map[TopoID]bool)
	delSet := make(map[TopoID]bool)

	addModified := func(oldID TopoID, targets []TopoID) {
		targets = dedupeTopoIDs(targets)
		if idx, ok := modIndex[oldID]; ok {
			out.Modified[idx].NewTopoIDs = targets
			return
		}
		modIndex[oldID] = len(out.Modified)
		out.Modified = append(out.Modified, TopoModifiedEntry{
			OldTopoID:  oldID,
			NewTopoIDs: targets,
		})
	}

	for _, step := range deltas {
		if step == nil {
			continue
		}
		stepMod := make(map[TopoID][]TopoID, len(step.Modified))
		for _, m := range step.Modified {
			stepMod[m.OldTopoID] = dedupeTopoIDs(m.NewTopoIDs)
		}
		stepDel := make(map[TopoID]bool, len(step.Deleted))
		for _, id := range step.Deleted {
			stepDel[id] = true
		}

		// Update existing modified entries through this step.
		consumedOld := make(map[TopoID]bool)
		for i := range out.Modified {
			oldID := out.Modified[i].OldTopoID
			var next []TopoID
			for _, cur := range out.Modified[i].NewTopoIDs {
				if mapped, ok := stepMod[cur]; ok {
					consumedOld[cur] = true
					next = append(next, mapped...)
				} else if !stepDel[cur] {
					next = append(next, cur)
				}
			}
			next = dedupeTopoIDs(next)
			out.Modified[i].NewTopoIDs = next
			if len(next) == 0 {
				delSet[oldID] = true
			}
		}

		// Update previously generated IDs through this step.
		var nextGen []TopoID
		for _, g := range out.Generated {
			if mapped, ok := stepMod[g]; ok {
				consumedOld[g] = true
				for _, m := range mapped {
					if !genSet[m] {
						genSet[m] = true
						nextGen = append(nextGen, m)
					}
				}
				delete(genSet, g)
			} else if stepDel[g] {
				delete(genSet, g)
			} else {
				nextGen = append(nextGen, g)
			}
		}
		out.Generated = nextGen

		// Record unconsumed modified entries from this step.
		for _, m := range step.Modified {
			if consumedOld[m.OldTopoID] || genSet[m.OldTopoID] {
				continue
			}
			addModified(m.OldTopoID, m.NewTopoIDs)
			delete(delSet, m.OldTopoID)
		}

		// Record newly generated IDs from this step.
		for _, g := range step.Generated {
			if g != "" && !genSet[g] {
				genSet[g] = true
				out.Generated = append(out.Generated, g)
			}
		}

		// Record deletions of original (pre-delta) IDs.
		for _, id := range step.Deleted {
			if id == "" {
				continue
			}
			if _, wasModified := modIndex[id]; wasModified {
				continue
			}
			if !consumedOld[id] {
				delSet[id] = true
			}
		}
	}

	// Prune modified entries whose targets all disappeared -> move to Deleted.
	var keptMod []TopoModifiedEntry
	for _, m := range out.Modified {
		if len(m.NewTopoIDs) == 0 {
			delSet[m.OldTopoID] = true
			continue
		}
		keptMod = append(keptMod, m)
	}
	out.Modified = keptMod

	for id := range delSet {
		if !slices.Contains(out.Deleted, id) {
			out.Deleted = append(out.Deleted, id)
		}
	}
	slices.Sort(out.Deleted)
	return out
}

// LiveFaceIDs returns the set of FaceGroup TopoIDs present on t.
func (t *Tessellation) LiveFaceIDs() map[TopoID]bool {
	if t == nil {
		return nil
	}
	out := make(map[TopoID]bool, len(t.FaceGroups))
	for _, fg := range t.FaceGroups {
		if fg.ID != "" {
			out[fg.ID] = true
		}
	}
	return out
}

// LiveEdgeIDs returns the set of EdgeGroup TopoIDs present on t.
func (t *Tessellation) LiveEdgeIDs() map[TopoID]bool {
	if t == nil {
		return nil
	}
	out := make(map[TopoID]bool, len(t.EdgeGroups))
	for _, eg := range t.EdgeGroups {
		if eg.ID != "" {
			out[eg.ID] = true
		}
	}
	return out
}

// RemapRefs resolves persistent FaceRefs and EdgeRefs against t and delta.
//
// Exact TopoID matches are preserved and refreshed with current geometry.
// 1-to-1 Modified entries auto-update the ref's TopoID and geometry.
// 1-to-N Modified splits report TopoRefSplit with candidate child TopoIDs without
// mutating the ref. Deleted or absent IDs report TopoRefMissing.
func (t *Tessellation) RemapRefs(delta *TopoHistoryDelta, faceRefs []*FaceRef, edgeRefs []*EdgeRef) TopoRemapReport {
	var report TopoRemapReport
	var faceByID map[TopoID]FaceGroup
	var liveFaces map[TopoID]bool
	var edgeByID map[TopoID]EdgeGroup
	var liveEdges map[TopoID]bool

	if t != nil {
		faceByID = make(map[TopoID]FaceGroup, len(t.FaceGroups))
		liveFaces = make(map[TopoID]bool, len(t.FaceGroups))
		for _, fg := range t.FaceGroups {
			if fg.ID != "" {
				faceByID[fg.ID] = fg
				liveFaces[fg.ID] = true
			}
		}
		edgeByID = make(map[TopoID]EdgeGroup, len(t.EdgeGroups))
		liveEdges = make(map[TopoID]bool, len(t.EdgeGroups))
		for _, eg := range t.EdgeGroups {
			if eg.ID != "" {
				edgeByID[eg.ID] = eg
				liveEdges[eg.ID] = true
			}
		}
	}

	for _, ref := range faceRefs {
		if ref == nil || ref.TopoID == "" {
			continue
		}
		res := delta.ResolveTopoID(ref.TopoID, liveFaces)
		res.Kind = "face"
		switch res.Status {
		case TopoRefUnchanged:
			if fg, ok := faceByID[ref.TopoID]; ok {
				refreshFaceRef(ref, fg)
			}
		case TopoRefRemapped:
			ref.TopoID = res.NewTopoID
			if fg, ok := faceByID[res.NewTopoID]; ok {
				refreshFaceRef(ref, fg)
			}
			report.Remapped++
		case TopoRefSplit:
			report.Splits++
		case TopoRefMissing:
			report.Missing++
		}
		report.Outcomes = append(report.Outcomes, res)
	}

	for _, ref := range edgeRefs {
		if ref == nil || ref.TopoID == "" {
			continue
		}
		res := delta.ResolveTopoID(ref.TopoID, liveEdges)
		res.Kind = "edge"
		switch res.Status {
		case TopoRefUnchanged:
			if eg, ok := edgeByID[ref.TopoID]; ok {
				refreshEdgeRef(ref, eg)
			}
		case TopoRefRemapped:
			ref.TopoID = res.NewTopoID
			if eg, ok := edgeByID[res.NewTopoID]; ok {
				refreshEdgeRef(ref, eg)
			}
			report.Remapped++
		case TopoRefSplit:
			report.Splits++
		case TopoRefMissing:
			report.Missing++
		}
		report.Outcomes = append(report.Outcomes, res)
	}

	return report
}

// RemapSupportRefs updates face-backed sketch SupportRefs against t and delta.
// When a support face remaps 1-to-1 onto a planar FaceGroup, the sketch's Plane
// is projected onto the updated face plane; splits and deletions leave the
// existing SupportRef intact and record support_split / support_missing outcomes.
func (t *Tessellation) RemapSupportRefs(delta *TopoHistoryDelta, sketches []*Sketch) (TopoRemapReport, map[string]error) {
	var report TopoRemapReport
	var errs map[string]error

	faceByID := make(map[TopoID]FaceGroup)
	var liveFaces map[TopoID]bool
	if t != nil {
		liveFaces = make(map[TopoID]bool, len(t.FaceGroups))
		for _, fg := range t.FaceGroups {
			if fg.ID != "" {
				faceByID[fg.ID] = fg
				liveFaces[fg.ID] = true
			}
		}
	}

	recordErr := func(sketchID string, err error) {
		if errs == nil {
			errs = make(map[string]error)
		}
		errs[sketchID] = err
	}

	for _, sk := range sketches {
		if sk == nil || sk.SupportRef == nil || sk.SupportRef.Kind != "face" || sk.SupportRef.Face == nil {
			continue
		}
		faceRef := sk.SupportRef.Face
		if faceRef.TopoID == "" {
			continue
		}
		res := delta.ResolveTopoID(faceRef.TopoID, liveFaces)
		res.Kind = "support"
		res.OwnerID = sk.ID
		switch res.Status {
		case TopoRefUnchanged:
			if fg, ok := faceByID[faceRef.TopoID]; ok {
				applySupportFace(sk, faceRef, fg)
			}
		case TopoRefRemapped:
			faceRef.TopoID = res.NewTopoID
			if fg, ok := faceByID[res.NewTopoID]; ok {
				applySupportFace(sk, faceRef, fg)
			}
			report.Remapped++
		case TopoRefSplit:
			report.Splits++
			recordErr(sk.ID, fmt.Errorf("支撑面 %s 已分裂为多个子面 %v（support_split）", res.OldTopoID, res.Candidates))
		case TopoRefMissing:
			report.Missing++
			recordErr(sk.ID, fmt.Errorf("支撑面 %s 已被删除或不存在（support_missing）", res.OldTopoID))
		}
		report.Outcomes = append(report.Outcomes, res)
	}

	return report, errs
}

func refreshFaceRef(ref *FaceRef, fg FaceGroup) {
	ref.Point = fg.Origin
	ref.Normal = fg.Normal
	if fg.SurfaceKind != "" {
		ref.SurfaceKind = fg.SurfaceKind
	}
}

func refreshEdgeRef(ref *EdgeRef, eg EdgeGroup) {
	ref.A = eg.Start
	ref.B = eg.End
	if eg.CurveKind != "" {
		ref.CurveKind = eg.CurveKind
	}
}

func applySupportFace(sk *Sketch, ref *FaceRef, fg FaceGroup) {
	refreshFaceRef(ref, fg)
	if fg.Planar && fg.Normal.Len() > 1e-9 {
		sk.Plane = projectSketchPlaneOnto(sk.Plane, fg.Origin, fg.Normal)
		ref.Point = sk.Plane.Origin
		ref.Normal = sk.Plane.Normal()
	}
}

func dedupeTopoIDs(ids []TopoID) []TopoID {
	if len(ids) <= 1 {
		if len(ids) == 1 && ids[0] == "" {
			return nil
		}
		return slices.Clone(ids)
	}
	seen := make(map[TopoID]bool, len(ids))
	out := make([]TopoID, 0, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}
