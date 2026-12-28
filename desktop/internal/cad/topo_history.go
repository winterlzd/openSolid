package cad

import (
	"fmt"
	"slices"
)

// TopoModifiedEntry records the lineage of one topological entity across a
// B-Rep modeling operation (1-to-1 replacement or 1-to-N boolean split).
type TopoModifiedEntry struct {
	OldTopoID  TopoID   `json:"oldTopoId"`
	WasSplit   bool     `json:"wasSplit,omitempty"`
	WasMerged  bool     `json:"wasMerged,omitempty"`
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
	TopoRefMerged    TopoRefStatus = "merged"
	TopoRefMissing   TopoRefStatus = "support_missing"
)

// TopoRefOutcome describes how one persistent reference resolved against a
// Tessellation and TopoHistoryDelta.
type TopoRefOutcome struct {
	Kind       string        `json:"kind"` // "face" | "edge" | "vertex" | "support"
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
	Merges   int              `json:"merges"`
	Splits   int              `json:"splits"`
	Missing  int              `json:"missing"`
}

// HasConflicts reports whether any reference split or became missing.
func (r TopoRemapReport) HasConflicts() bool {
	return r.Merges > 0 || r.Splits > 0 || r.Missing > 0
}

// IsEmpty reports whether delta contains no modified, generated, or deleted records.
func (d *TopoHistoryDelta) IsEmpty() bool {
	return d == nil || (len(d.Modified) == 0 && len(d.Generated) == 0 && len(d.Deleted) == 0)
}

// A surviving identifier may be a fragment or a newly generated entity.
// Consult explicit history first, even if the old spelling is still live.
func (d *TopoHistoryDelta) ResolveTopoID(oldID TopoID, liveIDs map[TopoID]bool) TopoRefOutcome {
	out := TopoRefOutcome{OldTopoID: oldID, Status: TopoRefMissing}
	if oldID == "" {
		return out
	}
	var ids []TopoID
	split, merged, modified := false, false, false
	if d != nil {
		if slices.Contains(d.Deleted, oldID) {
			return out
		}
		for _, m := range d.Modified {
			if m.OldTopoID == oldID {
				ids = append(ids, m.NewTopoIDs...)
				split = split || m.WasSplit
				merged = merged || m.WasMerged
				modified = true
			}
		}
		if !modified && slices.Contains(d.Generated, oldID) {
			return out
		}
	}
	if !modified {
		ids = []TopoID{oldID}
	}
	ids = dedupeTopoIDs(ids)
	split = split || len(ids) > 1
	if liveIDs != nil {
		ids = slices.DeleteFunc(ids, func(id TopoID) bool { return !liveIDs[id] })
	}
	switch {
	case len(ids) == 0:
	case split:
		out.Status, out.Candidates = TopoRefSplit, ids
	case merged || modified && d.hasOtherParent(oldID, ids[0]):
		out.Status, out.Candidates = TopoRefMerged, ids
	case ids[0] == oldID:
		out.Status, out.NewTopoID = TopoRefUnchanged, oldID
	default:
		out.Status, out.NewTopoID = TopoRefRemapped, ids[0]
	}
	return out
}

// A many-to-one mapping can silently move a downstream feature across
// a former boundary. Require an explicit rebind, even if one ID survives.
func (d *TopoHistoryDelta) hasOtherParent(old, child TopoID) bool {
	if d != nil {
		for _, m := range d.Modified {
			if m.OldTopoID != "" && m.OldTopoID != old && slices.Contains(m.NewTopoIDs, child) && !slices.Contains(d.Deleted, m.OldTopoID) {
				return true
			}
		}
	}
	return false
}

// changes folds all reports for a source in a single operation. A deletion
// takes precedence over stale modification records. Preserve ambiguous ancestry
// even when the other parent was generated part way through a longer history.
func (d *TopoHistoryDelta) changes() map[TopoID]TopoModifiedEntry {
	changes := make(map[TopoID]TopoModifiedEntry, len(d.Modified)+len(d.Deleted))
	for _, m := range d.Modified {
		if m.OldTopoID == "" {
			continue
		}
		entry := changes[m.OldTopoID]
		entry.OldTopoID = m.OldTopoID
		entry.NewTopoIDs = append(entry.NewTopoIDs, m.NewTopoIDs...)
		entry.WasSplit = entry.WasSplit || m.WasSplit
		entry.WasMerged = entry.WasMerged || m.WasMerged
		changes[m.OldTopoID] = entry
	}
	for _, id := range d.Deleted {
		if id != "" {
			changes[id] = TopoModifiedEntry{OldTopoID: id}
		}
	}
	parents := make(map[TopoID]TopoID, len(d.Modified))
	for id, m := range changes {
		m.NewTopoIDs = dedupeTopoIDs(m.NewTopoIDs)
		m.WasSplit = m.WasSplit || len(m.NewTopoIDs) > 1
		for _, child := range m.NewTopoIDs {
			if parent, ok := parents[child]; ok {
				prior := changes[parent]
				prior.WasMerged = true
				changes[parent] = prior
				m.WasMerged = true
			} else {
				parents[child] = id
			}
		}
		changes[id] = m
	}
	return changes
}

func (m TopoModifiedEntry) uniqueTarget() TopoID {
	if m.WasSplit || m.WasMerged || len(m.NewTopoIDs) != 1 {
		return ""
	}
	return m.NewTopoIDs[0]
}

// ComposeDeltas tracks the original roots separately from generated entities.
// Remember an intermediate split even when a later cut removes all but one
// fragment. Neither a deletion nor a reused ID can resurrect a retired root.
func ComposeDeltas(deltas ...*TopoHistoryDelta) *TopoHistoryDelta {
	out := &TopoHistoryDelta{}
	roots := map[TopoID]*TopoModifiedEntry{}
	var order []TopoID
	for _, step := range deltas {
		if step.IsEmpty() {
			continue
		}
		mods := step.changes()
		touched := make([]TopoID, 0, len(step.Modified)+len(step.Deleted))
		for _, m := range step.Modified {
			touched = append(touched, m.OldTopoID)
		}
		touched = append(touched, step.Deleted...)
		known := map[TopoID]bool{}
		advance := func(ids []TopoID, root *TopoModifiedEntry) []TopoID {
			var next []TopoID
			for _, id := range ids {
				known[id] = true
				if change, ok := mods[id]; ok {
					next = append(next, change.NewTopoIDs...)
					if root != nil {
						root.WasSplit = root.WasSplit || change.WasSplit
						root.WasMerged = root.WasMerged || change.WasMerged
					}
				} else {
					next = append(next, id)
				}
			}
			return dedupeTopoIDs(next)
		}
		for _, root := range roots {
			root.NewTopoIDs = advance(root.NewTopoIDs, root)
		}
		out.Generated = dedupeTopoIDs(append(advance(out.Generated, nil), step.Generated...))
		for _, id := range touched {
			if known[id] || id == "" || roots[id] != nil {
				continue
			}
			m := mods[id]
			roots[id] = &m
			order = append(order, id)
		}
	}
	for _, id := range order {
		m := roots[id]
		if len(m.NewTopoIDs) == 0 {
			out.Deleted = append(out.Deleted, id)
		} else {
			out.Modified = append(out.Modified, *m)
		}
	}
	slices.Sort(out.Deleted)
	return out
}

func (r *TopoRefOutcome) reject(split bool) {
	if split {
		r.Status = TopoRefSplit
		r.Candidates = []TopoID{r.NewTopoID}
	} else {
		r.Status = TopoRefMissing
	}
	r.NewTopoID = ""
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
	liveFaces := make(map[TopoID]bool)
	ambiguousFaces := make(map[TopoID]bool)
	var edgeByID map[TopoID]EdgeGroup
	liveEdges := make(map[TopoID]bool)
	ambiguousEdges := make(map[TopoID]bool)

	if t != nil {
		faceByID = make(map[TopoID]FaceGroup, len(t.FaceGroups))
		liveFaces = make(map[TopoID]bool, len(t.FaceGroups))
		for _, fg := range t.FaceGroups {
			if fg.ID != "" {
				ambiguousFaces[fg.ID] = liveFaces[fg.ID] || fg.Disconnected
				faceByID[fg.ID] = fg
				liveFaces[fg.ID] = true
			}
		}
		edgeByID = make(map[TopoID]EdgeGroup, len(t.EdgeGroups))
		liveEdges = make(map[TopoID]bool, len(t.EdgeGroups))
		for _, eg := range t.EdgeGroups {
			if eg.ID != "" {
				ambiguousEdges[eg.ID] = liveEdges[eg.ID] || eg.Ambiguous || eg.hasSplitSupport(ambiguousFaces)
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
		if fg, ok := faceByID[res.NewTopoID]; ok {
			if ambiguousFaces[fg.ID] {
				res.reject(true)
			} else if ref.SurfaceKind != "" && ref.SurfaceKind != fg.SurfaceKind {
				res.reject(false)
			}
		}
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
		case TopoRefMerged:
			report.Merges++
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
		if eg, ok := edgeByID[res.NewTopoID]; ok {
			if ambiguousEdges[eg.ID] {
				res.reject(true)
			} else if ref.CurveKind != "" && ref.CurveKind != eg.CurveKind {
				res.reject(false)
			}
		}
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
		case TopoRefMerged:
			report.Merges++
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
	liveFaces := make(map[TopoID]bool)
	ambiguousFaces := make(map[TopoID]bool)
	if t != nil {
		liveFaces = make(map[TopoID]bool, len(t.FaceGroups))
		for _, fg := range t.FaceGroups {
			if fg.ID != "" {
				ambiguousFaces[fg.ID] = liveFaces[fg.ID] || fg.Disconnected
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
		res := delta.ResolveTopoID(faceRef.TopoID, liveFaces)
		res.Kind = "support"
		res.OwnerID = sk.ID
		if fg, ok := faceByID[res.NewTopoID]; ok {
			if ambiguousFaces[fg.ID] {
				res.reject(true)
			} else if !fg.Planar || !(fg.Normal.Len() > 1e-9) {
				res.reject(false)
			}
		}
		switch res.Status {
		case TopoRefUnchanged, TopoRefRemapped:
			if fg, ok := faceByID[res.NewTopoID]; ok {
				if err := sk.projectSupportPlane(fg.Origin, fg.Normal); err != nil {
					recordErr(sk.ID, err)
					break
				}
				refreshFaceRef(faceRef, fg)
				faceRef.Point, faceRef.Normal = sk.Plane.Origin, sk.Plane.Normal()
			}
			if res.Status == TopoRefRemapped {
				// A verified rename keeps the same underlying support.
				if sk.SupportRef.ID == string(faceRef.TopoID) {
					sk.SupportRef.ID = string(res.NewTopoID)
				}
				faceRef.TopoID = res.NewTopoID
				if frame := sk.SupportRef.Frame; frame != nil {
					frame.ID = string(res.NewTopoID)
				}
				report.Remapped++
			}
		case TopoRefMerged:
			report.Merges++
			recordErr(sk.ID, fmt.Errorf("支撑面 %s 已合并至 %v，请重新绑定（support_merged）", res.OldTopoID, res.Candidates))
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
