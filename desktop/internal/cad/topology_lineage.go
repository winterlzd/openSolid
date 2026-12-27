package cad

import (
	"fmt"
	"math"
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
	if strings.HasPrefix(string(id), "vertex:") {
		if _, err := (*BuildResult)(nil).liveVertex(id); err == nil {
			faces := strings.Split(strings.TrimPrefix(string(id), "vertex:"), "|")
			return []TopoID{TopoID(faces[0]), TopoID(faces[1]), TopoID(faces[2])}
		}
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

// A corner is named by three independent incident planes, not by a floating
// point coordinate, an edge's traversal direction or a tessellation index.
// The endpoint must be present on all three trimmed intersections.
func (t *Tessellation) VertexID(p Vec3) TopoID {
	return t.VertexIDs([]Vec3{p})[p]
}

// Inspect only the requested endpoints. A page of edges scans the source
// twice (edges, then faces), and leaves no index on the shared tessellation.
func (t *Tessellation) VertexIDs(points []Vec3) map[Vec3]TopoID {
	if t == nil || len(points) == 0 {
		return nil
	}
	const tol = 1e-7
	type cell [3]int64
	key := func(p Vec3) cell {
		return cell{int64(math.Floor(p.X / tol)), int64(math.Floor(p.Y / tol)), int64(math.Floor(p.Z / tol))}
	}
	type corner struct {
		p     Vec3
		edges [3]*EdgeGroup
		n     int
	}
	wanted := make(map[Vec3]*corner, len(points))
	grid := map[cell][]*corner{}
	for _, p := range points {
		if wanted[p] != nil || !isFinite(p.X) || !isFinite(p.Y) || !isFinite(p.Z) {
			continue
		}
		v := &corner{p: p}
		wanted[p] = v
		if len(points) <= 2 {
			continue
		}
		// Index neighbouring cells as well, then verify the actual distance.
		k := key(p)
		for dx := int64(-1); dx <= 1; dx++ {
			for dy := int64(-1); dy <= 1; dy++ {
				for dz := int64(-1); dz <= 1; dz++ {
					c := cell{k[0] + dx, k[1] + dy, k[2] + dz}
					grid[c] = append(grid[c], v)
				}
			}
		}
	}
	faces := map[TopoID]*FaceGroup{}
	add := func(v *corner, e *EdgeGroup) {
		if v.n < 3 {
			v.edges[v.n] = e
			faces[e.FaceIDs[0]], faces[e.FaceIDs[1]] = nil, nil
		}
		v.n++
	}
	for i := range t.EdgeGroups {
		e := &t.EdgeGroups[i]
		if e.CurveKind == "circle" {
			continue
		}
		if len(points) <= 2 {
			for p, v := range wanted {
				if e.Start.Dist(p) <= tol || e.End.Dist(p) <= tol {
					add(v, e)
				}
			}
			continue
		}
		for _, p := range [2]Vec3{e.Start, e.End} {
			for _, v := range grid[key(p)] {
				if p.Dist(v.p) <= tol && (v.n == 0 || v.n <= 3 && v.edges[v.n-1] != e) {
					add(v, e)
				}
			}
		}
	}
	for i := range t.FaceGroups {
		f := &t.FaceGroups[i]
		if prior, ok := faces[f.ID]; ok {
			if prior != nil {
				delete(faces, f.ID)
			} else {
				faces[f.ID] = f
			}
		}
	}
	out := make(map[Vec3]TopoID, len(wanted))
	for p, v := range wanted {
		if v.n == 3 {
			out[p] = cornerName(p, v.edges, faces)
		}
	}
	return out
}

func cornerName(p Vec3, edges [3]*EdgeGroup, faces map[TopoID]*FaceGroup) TopoID {
	var names []string
	incidence := map[TopoID]int{}
	for _, e := range edges {
		a, b, ok := edgeSupports(e.ID)
		if !ok || e.Ambiguous || e.CurveKind != "line" || e.Start.Dist(e.End) <= 1e-7 ||
			(e.FaceIDs != [2]TopoID{a, b} && e.FaceIDs != [2]TopoID{b, a}) {
			return ""
		}
		for _, id := range e.FaceIDs {
			if id == "" || strings.Contains(string(id), "|") {
				return ""
			}
			if incidence[id] == 0 {
				names = append(names, string(id))
			}
			incidence[id]++
		}
	}
	if len(names) != 3 {
		return ""
	}
	var n []Vec3
	for id, count := range incidence {
		f := faces[id]
		if count != 2 || f == nil || !f.Planar || f.Disconnected || !(math.Abs(f.Normal.Dot(p.Sub(f.Origin))) <= 1e-5) {
			return ""
		}
		n = append(n, f.Normal.Unit())
	}
	if len(n) != 3 || !(math.Abs(n[0].Cross(n[1]).Dot(n[2])) >= 1e-7) {
		return ""
	}
	slices.Sort(names)
	return TopoID("vertex:" + strings.Join(names, "|"))
}

func (b *BuildResult) liveVertex(id TopoID) (TopoID, error) {
	key, ok := strings.CutPrefix(string(id), "vertex:")
	faces := strings.SplitN(key, "|", 4)
	if !ok || len(faces) != 3 || faces[0] >= faces[1] || faces[1] >= faces[2] {
		return "", fmt.Errorf("顶点标识 %s 无效", id)
	}
	for i, face := range faces {
		if face == "" {
			return "", fmt.Errorf("顶点缺少来源面")
		}
		if b != nil {
			name, err := b.liveFace(TopoID(face))
			if err != nil {
				return "", fmt.Errorf("顶点 %s 的相邻%w", id, err)
			}
			faces[i] = string(name)
		}
	}
	slices.Sort(faces)
	if faces[0] == faces[1] || faces[1] == faces[2] {
		return "", fmt.Errorf("顶点 %s 的来源面重复或已合并", id)
	}
	return TopoID("vertex:" + strings.Join(faces, "|")), nil
}

// A named extrusion limit has no owner edge. Two sorted incident planes
// supply a canonical edge, then the third plane must identify one endpoint.
func (b *BuildResult) resolveVertex(set topologySet, id TopoID) (Vec3, TopoID, error) {
	live, err := b.liveVertex(id)
	if err != nil {
		return Vec3{}, "", err
	}
	faces := live.SupportFaces()
	if len(faces) != 3 {
		return Vec3{}, "", fmt.Errorf("顶点 %s 的来源面无效", id)
	}
	e, i, err := set.edge(makeEdgeID(faces[0], faces[1], 0))
	if err != nil {
		return Vec3{}, "", err
	}
	point, err := (*BuildResult)(nil).vertexOn(set[i], e, live)
	return point, live, err
}

func (b *BuildResult) vertexOn(t *Tessellation, e EdgeGroup, id TopoID) (Vec3, error) {
	want, err := b.liveVertex(id)
	if err != nil {
		return Vec3{}, err
	}
	names := t.VertexIDs([]Vec3{e.Start, e.End})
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
	var groups [3]faceSet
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
			if names := id.SupportFaces(); len(names) == 3 {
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
