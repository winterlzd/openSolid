package cad

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

const vertexTol = 1e-7

// Keep the original ordered triple for three planes. At an extrusion
// rim the cap comes first. At a split draft waist the faces are paired
// by profile entity, with the positive sketch side first in each pair.
// In both cases the first two faces define an unbranched lookup edge.
type vertexName struct {
	faces [4]TopoID
	rim   int8
}

func (v *vertexName) supports() []TopoID {
	if v.faces[3] != "" {
		return v.faces[:]
	}
	return v.faces[:3]
}

func parseVertexName(id TopoID) (vertexName, bool) {
	s, ok := strings.CutPrefix(string(id), "vertex:")
	if !ok {
		return vertexName{}, false
	}
	a, s, _ := strings.Cut(s, "|")
	b, s, _ := strings.Cut(s, "|")
	c, side, marked := strings.Cut(s, "|")
	if a == "" || b == "" || c == "" || a == b || a == c || b == c {
		return vertexName{}, false
	}
	v := vertexName{faces: [4]TopoID{TopoID(a), TopoID(b), TopoID(c)}}
	if !marked {
		return v, a < b && b < c
	}
	prefix := "rim"
	if d, tag, fourth := strings.Cut(side, "|"); fourth {
		if a >= c || d == "" || d == a || d == b || d == c {
			return vertexName{}, false
		}
		v.faces[3] = TopoID(d)
		prefix, side = "waist", tag
	} else if b >= c {
		return vertexName{}, false
	}
	switch side {
	case prefix + "+":
		v.rim = 1
	case prefix + "-":
		v.rim = -1
	default:
		return vertexName{}, false
	}
	return v, true
}

func (v vertexName) id() TopoID {
	base := "vertex:" + v.faces[0] + "|" + v.faces[1] + "|" + v.faces[2]
	if v.rim == 0 {
		return base
	}
	sign := TopoID("+")
	if v.rim < 0 {
		sign = "-"
	}
	if v.faces[3] != "" {
		return base + "|" + v.faces[3] + "|waist" + sign
	}
	return base + "|rim" + sign
}

func (id TopoID) vertexVersion() int {
	if id == "" {
		return 0
	}
	if v, ok := parseVertexName(id); ok && v.rim != 0 {
		return 54
	}
	return 46
}

func (b *BuildResult) liveVertex(id TopoID) (TopoID, error) {
	v, ok := parseVertexName(id)
	if !ok {
		return "", fmt.Errorf("顶点标识 %s 无效", id)
	}
	if b == nil {
		return id, nil
	}
	before := v.faces
	for i, f := range v.supports() {
		next, err := b.liveFace(f)
		if err != nil {
			return "", fmt.Errorf("顶点 %s 的相邻%w", id, err)
		}
		if next == "" || strings.Contains(string(next), "|") {
			return "", fmt.Errorf("顶点 %s 的来源面无效", id)
		}
		v.faces[i] = next
	}
	if before == v.faces {
		return id, nil
	}
	f := v.supports()
	for i, face := range f {
		if slices.Contains(f[:i], face) {
			return "", fmt.Errorf("顶点 %s 的来源面重复或已合并", id)
		}
	}
	if v.rim == 0 {
		slices.Sort(f)
	} else if len(f) == 4 {
		if f[0] > f[2] {
			f[0], f[1], f[2], f[3] = f[2], f[3], f[0], f[1]
			v.rim = -v.rim
		}
	} else if f[1] > f[2] {
		// Renaming can swap the order of the side supports. Their
		// cross product changes sign, but the physical corner does not.
		f[1], f[2] = f[2], f[1]
		v.rim = -v.rim
	}
	return v.id(), nil
}

// VertexID identifies a verified intersection of trimmed supports. The
// coordinates choose which incident edges to inspect and never enter the ID.
func (t *Tessellation) VertexID(p Vec3) TopoID {
	return t.VertexIDs([]Vec3{p})[p]
}

type vertexHit struct {
	p     Vec3
	edges [4]*EdgeGroup
	n     int
}

func (v *vertexHit) add(e *EdgeGroup) {
	if v.n > len(v.edges) || v.n > 0 && v.edges[v.n-1] == e {
		return
	}
	if v.n < len(v.edges) {
		v.edges[v.n] = e
	}
	v.n++
}

func vertexNear(p, q Vec3) bool {
	d := p.Sub(q)
	return d.Dot(d) <= vertexTol*vertexTol
}

// Power-of-two scaling is exact. A query is inserted only into the
// cells intersecting its small tolerance box (usually just one), and an
// edge endpoint probes a single cell. Always verify Euclidean distance.
type vertexCell [3]int64

func cellAt(p Vec3) vertexCell {
	const scale = 1 << 14
	return vertexCell{int64(math.Round(p.X * scale)), int64(math.Round(p.Y * scale)), int64(math.Round(p.Z * scale))}
}

type vertexEntry struct {
	hit  int
	next int
}

func (t *Tessellation) collectCorners(hits []vertexHit) {
	if len(hits) <= 4 {
		for i := range t.EdgeGroups {
			e := &t.EdgeGroups[i]
			if e.CurveKind == "circle" {
				continue
			}
			for j := range hits {
				p := hits[j].p
				if vertexNear(p, e.Start) || vertexNear(p, e.End) {
					hits[j].add(e)
				}
			}
		}
		return
	}
	grid := make(map[vertexCell]int, len(hits))
	entries := make([]vertexEntry, 0, len(hits))
	padding := V3(vertexTol, vertexTol, vertexTol)
	for i := range hits {
		p := hits[i].p
		lo, hi := cellAt(p.Sub(padding)), cellAt(p.Add(padding))
		// Step to the actual high cell instead of incrementing a
		// coordinate, including at the extremes of the numeric range.
		for x := lo[0]; ; x = hi[0] {
			for y := lo[1]; ; y = hi[1] {
				for z := lo[2]; ; z = hi[2] {
					k := vertexCell{x, y, z}
					entries = append(entries, vertexEntry{i, grid[k]})
					grid[k] = len(entries)
					if z == hi[2] {
						break
					}
				}
				if y == hi[1] {
					break
				}
			}
			if x == hi[0] {
				break
			}
		}
	}
	for i := range t.EdgeGroups {
		e := &t.EdgeGroups[i]
		if e.CurveKind == "circle" {
			continue
		}
		for _, p := range [2]Vec3{e.Start, e.End} {
			for j := grid[cellAt(p)]; j != 0; j = entries[j-1].next {
				v := &hits[entries[j-1].hit]
				if vertexNear(p, v.p) {
					v.add(e)
				}
			}
		}
	}
}

// VertexIDs scans each edge and face at most once for a batch. No mutable
// index is kept on a shared tessellation or carried into a later rebuild.
func (t *Tessellation) VertexIDs(points []Vec3) map[Vec3]TopoID {
	if t == nil || len(points) == 0 {
		return nil
	}
	// A complete edge page lists each simple corner three times.
	capacity := len(points)
	if capacity >= len(t.EdgeGroups) {
		capacity = capacity/3 + 1
	}
	batch := newVertexBatch(capacity)
	for _, p := range points {
		batch.add(p)
	}
	return t.nameVertices(batch)
}

// Deduplicate as edges are matched. Keep the first-seen order so that
// checking incident edges touches neighboring corners together.
type vertexBatch struct {
	names map[Vec3]TopoID
	hits  []vertexHit
}

func newVertexBatch(hint int) vertexBatch {
	return vertexBatch{make(map[Vec3]TopoID, hint), make([]vertexHit, 0, hint)}
}

func (b *vertexBatch) add(p Vec3) {
	if _, seen := b.names[p]; seen || !isFiniteVec3(p) {
		return
	}
	b.names[p] = ""
	b.hits = append(b.hits, vertexHit{p: p})
}

func (t *Tessellation) nameVertices(batch vertexBatch) map[Vec3]TopoID {
	out, hits := batch.names, batch.hits
	if len(hits) == 0 {
		return out
	}
	t.collectCorners(hits)
	faces := make(map[TopoID]*FaceGroup, min(len(t.FaceGroups), len(hits)*3))
	for i := range hits {
		v := &hits[i]
		if v.n != 3 && v.n != 4 {
			delete(out, v.p)
			continue
		}
		for _, e := range v.edges[:v.n] {
			faces[e.FaceIDs[0]], faces[e.FaceIDs[1]] = nil, nil
		}
	}
	if len(faces) == 0 {
		return out
	}
	for i := range t.FaceGroups {
		f := &t.FaceGroups[i]
		if prior, want := faces[f.ID]; want {
			if prior != nil {
				delete(faces, f.ID)
			} else {
				faces[f.ID] = f
			}
		}
	}
	for i := range hits {
		v := &hits[i]
		if v.n == 3 {
			out[v.p] = cornerName(v.p, [3]*EdgeGroup(v.edges[:3]), faces)
		} else if v.n == 4 {
			out[v.p] = waistCorner(v.p, v.edges, faces)
		}
	}
	return out
}

// Reject arbitrary branch hashes. Only the tessellator can certify
// the two signed intersections of the same pair of authored sides.
func cornerSupports(e *EdgeGroup) (TopoID, TopoID, bool) {
	if e.Ambiguous || vertexNear(e.Start, e.End) {
		return "", "", false
	}
	key := e.ID
	if e.profileBranch {
		const n = 1 + 24 + 3 // @ + endpoint digest + signed branch
		if len(key) <= n || key[len(key)-n] != '@' {
			return "", "", false
		}
		switch key[len(key)-3:] {
		case "@p+", "@p-", "@j+", "@j-":
		default:
			return "", "", false
		}
		for _, c := range key[len(key)-n+1 : len(key)-3] {
			if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
				return "", "", false
			}
		}
		key = key[:len(key)-n]
	}
	a, b, ok := edgeSupports(key)
	if !ok || e.FaceIDs != [2]TopoID{a, b} && e.FaceIDs != [2]TopoID{b, a} {
		return "", "", false
	}
	return a, b, true
}

// Each of the three pairs must occur exactly once. A branch can be
// considered only for the joint of two profile walls, and only if the
// tessellator verified its analytic branch on the entire chain.
func cornerName(p Vec3, edges [3]*EdgeGroup, faces map[TopoID]*FaceGroup) TopoID {
	type pair struct {
		a, b TopoID
		edge *EdgeGroup
	}
	var pairs [3]pair
	for i, e := range edges {
		a, b, ok := cornerSupports(e)
		if !ok {
			return ""
		}
		pairs[i] = pair{a, b, e}
		for j := i; j > 0; j-- {
			x, y := pairs[j-1], pairs[j]
			if x.a < y.a || x.a == y.a && x.b < y.b {
				break
			}
			pairs[j-1], pairs[j] = y, x
		}
	}
	a, b, c := pairs[0].a, pairs[0].b, pairs[1].b
	if b >= c || pairs[1].a != a || pairs[2].a != b || pairs[2].b != c {
		return ""
	}
	fs := [3]*FaceGroup{faces[a], faces[b], faces[c]}
	planes := true
	for _, f := range fs {
		if f == nil || f.Disconnected {
			return ""
		}
		if f.Planar {
			if !(math.Abs(f.Normal.Dot(p.Sub(f.Origin))) <= 1e-5) {
				return ""
			}
		} else {
			planes = false
		}
	}
	if !planes {
		return rimCorner(p, fs, [3]*EdgeGroup{pairs[2].edge, pairs[1].edge, pairs[0].edge})
	}
	for _, e := range edges {
		if e.CurveKind != "line" || e.profileBranch {
			return ""
		}
	}
	if !(math.Abs(fs[0].Normal.Unit().Cross(fs[1].Normal.Unit()).Dot(fs[2].Normal.Unit())) >= 1e-7) {
		return ""
	}
	return vertexName{faces: [4]TopoID{a, b, c}}.id()
}

// opposite[i] joins the other two faces. Require an authored cap, both
// finite cap edges and a transverse joint on two distinct source walls.
func rimCorner(p Vec3, faces [3]*FaceGroup, opposite [3]*EdgeGroup) TopoID {
	capIndex := -1
	for i, f := range faces {
		if f.profileCap && f.Planar && f.SurfaceKind == SurfacePlane {
			if capIndex != -1 {
				return ""
			}
			capIndex = i
		}
	}
	if capIndex < 0 {
		return ""
	}
	cap := faces[capIndex]
	joint := opposite[capIndex]
	if cap.FeatureID == "" || joint.CurveKind != "line" && joint.CurveKind != "polyline" {
		return ""
	}
	i, j := (capIndex+1)%3, (capIndex+2)%3
	if i > j {
		i, j = j, i
	}
	a, b := faces[i], faces[j]
	if a.profileSource == "" || b.profileSource == "" || a.profileSource == b.profileSource || cap.FeatureID != a.FeatureID || cap.FeatureID != b.FeatureID {
		return ""
	}
	axis := cap.Normal.Unit()
	na, ok := rimNormal(p, axis, a, opposite[j])
	if !ok {
		return ""
	}
	nb, ok := rimNormal(p, axis, b, opposite[i])
	if !ok {
		return ""
	}
	turn := axis.Dot(na.Cross(nb))
	if !(math.Abs(turn) > 1e-7) {
		return ""
	}
	sign := int8(1)
	if turn < 0 {
		sign = -1
	}
	return vertexName{faces: [4]TopoID{cap.ID, a.ID, b.ID}, rim: sign}.id()
}

func rimNormal(p, axis Vec3, wall *FaceGroup, rim *EdgeGroup) (Vec3, bool) {
	if rim.profileBranch || rim.rimEnds != nil {
		return Vec3{}, false
	}
	n := wall.Normal.Unit()
	switch wall.SurfaceKind {
	case SurfacePlane:
		v := n.Sub(axis.Scale(n.Dot(axis)))
		return v.Unit(), wall.Planar && rim.CurveKind == "line" && v.Len() > .5
	case SurfaceCylinder, SurfaceCone:
		if !wall.Planar && rim.CurveKind == "ellipseArc" {
			return rim.profileEllipse.normal(p, axis)
		}
		if wall.Planar || rim.CurveKind != "arc" || !(math.Abs(n.Dot(axis)) >= 1-1e-10) {
			return Vec3{}, false
		}
		z := p.Sub(wall.Origin).Dot(n)
		center := wall.Origin.Add(n.Scale(z))
		r := wall.Radius - z*math.Tan(wall.HalfAngle)
		v := p.Sub(center)
		tol := max(surfaceJoinTol, r*1e-7)
		ok := r > surfaceJoinTol && math.Abs(v.Len()-r) <= tol && math.Abs(rim.Radius-r) <= tol &&
			rim.Center.Dist(center) <= tol && math.Abs(rim.Normal.Unit().Dot(axis)) >= 1-1e-10
		return v.Unit(), ok
	}
	return Vec3{}, false
}
