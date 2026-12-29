package cad

import (
	"fmt"
	"slices"
	"strings"
)

// Only an unbranched intersection can be reconstructed from the two face
// names alone. In particular, never discard a branch hash to obtain a hit.
func edgeSupports(id TopoID) (a, b TopoID, ok bool) {
	s, ok := strings.CutPrefix(string(id), "edge:")
	if !ok {
		return "", "", false
	}
	s, ok = strings.CutSuffix(s, "#0")
	x, y, sep := strings.Cut(s, "|")
	return TopoID(x), TopoID(y), ok && sep && x != "" && x < y && !strings.Contains(y, "|")
}

// SupportFaces returns the authoring names whose history explains an edge
// or vertex resolution. A branch ID alone cannot prove an intersection.
func (id TopoID) SupportFaces() []TopoID {
	if a, b, ok := edgeSupports(id); ok {
		return []TopoID{a, b}
	}
	if vertex, ok := parseVertexName(id); ok {
		return vertex.supports()
	}
	return nil
}

func (b *BuildResult) liveEdge(id TopoID) (TopoID, error) {
	if b != nil && (b.Retained || b.HistoryLimited) {
		return "", fmt.Errorf("无法验证边线 %s 的重建历史", id)
	}
	a, c, ok := edgeSupports(id)
	if b == nil || !ok {
		return id, nil
	}
	x, err := b.liveFace(a)
	if err != nil {
		return "", fmt.Errorf("边线 %s 的相邻%w", id, err)
	}
	y, err := b.liveFace(c)
	if err != nil {
		return "", fmt.Errorf("边线 %s 的相邻%w", id, err)
	}
	if x == y {
		return "", fmt.Errorf("边线 %s 的两侧已合并，请重新选择", id)
	}
	if x == a && y == c {
		return id, nil
	}
	return makeEdgeID(x, y, 0), nil
}

func (b *BuildResult) resolveEdge(set topologySet, id TopoID) (EdgeGroup, int, error) {
	name, err := b.liveEdge(id)
	if err != nil {
		return EdgeGroup{}, -1, err
	}
	return set.edge(name)
}

// VertexReference turns a viewport pick on the current, visible boundary
// into an authoring name. Both endpoints must match the same oriented
// edge. Never use a world-space point to choose the nearest replacement.
func (b *BuildResult) VertexReference(pick EdgeRef) (FaceRef, error) {
	if b == nil || b.Retained || b.HistoryLimited {
		return FaceRef{}, fmt.Errorf("无法确认当前顶点，请先重建模型")
	}
	if pick.Endpoint != "start" && pick.Endpoint != "end" {
		return FaceRef{}, fmt.Errorf("请选择一条实体边的端点")
	}
	set := topologySet(b.BodyTess)
	e, i, err := set.edge(pick.TopoID)
	if err != nil {
		return FaceRef{}, err
	}
	if !vertexNear(pick.A, e.Start) || !vertexNear(pick.B, e.End) || vertexNear(e.Start, e.End) {
		return FaceRef{}, fmt.Errorf("模型边线已改变，请重新选择顶点")
	}
	point := e.Start
	if pick.Endpoint == "end" {
		point = e.End
	}
	id := set[i].VertexID(point)
	if id == "" {
		return FaceRef{}, fmt.Errorf("该顶点没有唯一的拓扑标识，请选择其他顶点")
	}
	// Confirm that replay can also find this corner without the picked
	// edge, which may itself be one of two non-linear wall junctions.
	live, _, err := (*BuildResult)(nil).resolveVertex(set, id)
	if err != nil || !vertexNear(live, point) {
		return FaceRef{}, fmt.Errorf("无法验证该顶点的相邻面，请重新选择")
	}
	return FaceRef{TopoID: id, Point: live}, nil
}

func (b *BuildResult) resolveVertex(set topologySet, id TopoID) (Vec3, TopoID, error) {
	point, live, _, err := b.vertexSource(set, id)
	return point, live, err
}

// A vertex selected by name does not own a particular incident edge. Find
// the canonical edge, then verify every support at one of its ends.
// For a curved rim the cap is always first, avoiding the branched joint.
func (b *BuildResult) vertexSource(set topologySet, id TopoID) (Vec3, TopoID, EdgeGroup, error) {
	if b != nil && (b.Retained || b.HistoryLimited) {
		return Vec3{}, "", EdgeGroup{}, fmt.Errorf("无法验证顶点 %s 的重建历史", id)
	}
	live, err := b.liveVertex(id)
	if err != nil {
		return Vec3{}, "", EdgeGroup{}, err
	}
	faces := live.SupportFaces()
	if len(faces) < 3 {
		return Vec3{}, "", EdgeGroup{}, fmt.Errorf("顶点 %s 的来源面无效", id)
	}
	e, i, err := set.edge(makeEdgeID(faces[0], faces[1], 0))
	if err != nil {
		return Vec3{}, "", EdgeGroup{}, err
	}
	point, err := (*BuildResult)(nil).vertexOn(set[i], e, live)
	return point, live, e, err
}

func (b *BuildResult) vertexOn(t *Tessellation, e EdgeGroup, id TopoID) (Vec3, error) {
	return b.vertexFrom(t, e, id, nil)
}

func (b *BuildResult) vertexFrom(t *Tessellation, e EdgeGroup, id TopoID, names map[Vec3]TopoID) (Vec3, error) {
	want, err := b.liveVertex(id)
	if err != nil {
		return Vec3{}, err
	}
	if names == nil {
		names = t.VertexIDs([]Vec3{e.Start, e.End})
	}
	a, z := names[e.Start] == want, names[e.End] == want
	if a == z {
		return Vec3{}, fmt.Errorf("顶点 %s 在源边上已消失或不唯一，请重新选择", id)
	}
	if a {
		return e.Start, nil
	}
	return e.End, nil
}

// A merge between revisions is evidence for manual repair only. Neither a
// disappearing sibling nor an unrelated coplanar patch proves a merge.
type FaceMerge struct {
	FeatureID string   `json:"featureId"`
	Children  []TopoID `json:"children"`
	Parent    TopoID   `json:"parent"`
}

func (b *BuildResult) recordMerges(before *BuildResult) {
	if before == nil || before.Retained || before.HistoryLimited || b.Retained || b.HistoryLimited || b.Error != "" {
		return
	}
	// Prove complete sibling sets from the leaves up. A missing child is
	// acceptable only if another, independently verified split replaced it.
	var old map[TopoID]*FaceGroup
	collapsed := faceSet{}
	var joins []FaceMerge
	for i := len(before.FaceHistory) - 1; i >= 0; i-- {
		step := before.FaceHistory[i]
		for _, change := range step.Modified {
			if !change.WasSplit || change.WasMerged || len(change.NewTopoIDs) < 2 {
				continue
			}
			if old == nil {
				old = indexRepairs(before.BodyTess).faces
			}
			id := change.OldTopoID
			if _, present := old[id]; present {
				continue
			}
			valid := true
			for _, child := range change.NewTopoIDs {
				f := old[child]
				if !collapsed[child] && (f == nil || f.ParentID != id || f.SplitBy != step.FeatureID) {
					valid = false
					break
				}
			}
			if valid {
				collapsed[id] = true
				joins = append(joins, FaceMerge{step.FeatureID, change.NewTopoIDs, id})
			}
		}
	}
	if len(joins)+len(before.FaceMerges) == 0 {
		return
	}
	// Validate parents before children. Keep a prior proof across cached
	// rebuilds, but discard it if a branch returns or the support is lost.
	slices.Reverse(joins)
	now := indexRepairs(b.BodyTess).faces
	aliases := faceAliases(b.FaceHistory)
	verified := faceSet{}
	count := 0
	for _, merge := range append(joins, before.FaceMerges...) {
		parent := merge.Parent
		if live, ok := aliases[parent]; ok {
			parent = live
		}
		if !verified[merge.Parent] && (parent == "" || now[parent] == nil || !now[parent].Planar) {
			continue
		}
		valid := true
		for _, child := range merge.Children {
			_, present := now[child]
			_, changed := aliases[child]
			if present || changed || verified[child] {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		count += len(merge.Children)
		if count > 65536 {
			break
		}
		for _, child := range merge.Children {
			verified[child] = true
		}
		merge.Children = slices.Clone(merge.Children)
		b.FaceMerges = append(b.FaceMerges, merge)
	}
}

func (b *BuildResult) faceLineage(id TopoID) TopoRefOutcome {
	out := b.FaceDescendants(id)
	if out.Status == TopoRefMissing && b != nil && !b.Retained && !b.HistoryLimited {
		// Verified joins are stored parent-first. Walk back to the sole
		// surviving ancestor, including subsequent one-to-one replacements.
		parent := id
		for i := len(b.FaceMerges) - 1; i >= 0; i-- {
			m := b.FaceMerges[i]
			if slices.Contains(m.Children, parent) {
				parent = m.Parent
			}
		}
		if parent != id {
			if live, err := b.liveFace(parent); err == nil {
				out.Status, out.Candidates = TopoRefMerged, []TopoID{live}
			}
		}
	}
	return out
}

// Intersect actual trimmed boundaries, never the Cartesian product of split
// faces. Even if there is only one surviving endpoint it is a manual choice.
func (b *BuildResult) boundaryCandidates(out TopoRefOutcome, names ...TopoID) TopoRefOutcome {
	var groups [4]faceSet
	status := TopoRefSplit
	for i, name := range names {
		v := b.faceLineage(name)
		groups[i] = faceSet{}
		if v.Status == TopoRefMerged {
			status = TopoRefMerged
		}
		if v.NewTopoID != "" {
			groups[i][v.NewTopoID] = true
		}
		for _, child := range v.Candidates {
			groups[i][child] = true
		}
		if len(groups[i]) == 0 {
			return out
		}
	}
	ix := indexRepairs(b.BodyTess)
	for _, t := range b.BodyTess {
		if t == nil {
			continue
		}
		var ends []Vec3
		for i := range t.EdgeGroups {
			e := &t.EdgeGroups[i]
			p, q := e.FaceIDs[0], e.FaceIDs[1]
			if ix.edges[e.ID] != e || !(groups[0][p] && groups[1][q] || groups[0][q] && groups[1][p]) {
				continue
			}
			if len(names) == 2 {
				out.Candidates = append(out.Candidates, e.ID)
			} else {
				ends = append(ends, e.Start, e.End)
			}
		}
		for _, vertex := range t.VertexIDs(ends) {
			if vertex == "" {
				continue
			}
			// Each supporting face must explain a different incident plane.
			// Two old supports may have merged into the same survivor.
			faces := vertex.SupportFaces()
			if len(faces) != len(names) {
				continue
			}
			if len(faces) == 4 {
				// Keep upper/lower pairs together, preserving the signed
				// branch under a swap of both pairs.
				old, _ := parseVertexName(out.OldTopoID)
				next, _ := parseVertexName(vertex)
				offset := 0
				if old.rim != next.rim {
					offset = 2
				}
				if groups[0][faces[offset]] && groups[1][faces[offset+1]] &&
					groups[2][faces[2-offset]] && groups[3][faces[3-offset]] {
					out.Candidates = append(out.Candidates, vertex)
				}
				continue
			}
			for i, f := range faces {
				p, q := faces[(i+1)%3], faces[(i+2)%3]
				if groups[2][f] && (groups[0][p] && groups[1][q] || groups[0][q] && groups[1][p]) {
					out.Candidates = append(out.Candidates, vertex)
					break
				}
			}
		}
	}
	if len(out.Candidates) > 0 {
		slices.Sort(out.Candidates)
		out.Candidates = slices.Compact(out.Candidates)
		out.Status = status
	}
	return out
}

// Resolution for diagnostics is deliberately separate from liveEdge. A
// surviving child of a split may be offered but is never chosen implicitly.
func (b *BuildResult) Descendants(id TopoID) TopoRefOutcome {
	if strings.HasPrefix(string(id), "vertex:") {
		out := TopoRefOutcome{Kind: "vertex", OldTopoID: id, Status: TopoRefMissing}
		if b == nil || b.Retained || b.HistoryLimited {
			return out
		}
		_, live, err := b.resolveVertex(b.BodyTess, id)
		if err != nil {
			if names := id.SupportFaces(); len(names) >= 3 {
				return b.boundaryCandidates(out, names...)
			}
			return out
		}
		out.Status, out.NewTopoID = TopoRefUnchanged, live
		if live != id {
			out.Status = TopoRefRemapped
		}
		return out
	}
	if !strings.HasPrefix(string(id), "edge:") {
		return b.faceLineage(id)
	}
	out := TopoRefOutcome{Kind: "edge", OldTopoID: id, Status: TopoRefMissing}
	if b == nil || b.Retained || b.HistoryLimited {
		return out
	}
	if e, _, err := b.resolveEdge(b.BodyTess, id); err == nil {
		out.Status, out.NewTopoID = TopoRefUnchanged, e.ID
		if e.ID != id {
			out.Status = TopoRefRemapped
		}
		return out
	}
	a, c, ok := edgeSupports(id)
	if !ok {
		return out
	}
	return b.boundaryCandidates(out, a, c)
}
