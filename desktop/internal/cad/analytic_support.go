package cad

import (
	"maps"
	"math"
	"slices"
)

// The tag and optional scalar are shared with OAF1 and the body selector in
// geometry/analytic_support.hpp. In particular the half angle is signed.
func (s FaceSurface) analyticSupport() (int, float64) {
	if s.splineWall || s.Normal.Len() < .99 {
		return 0, 0
	}
	switch s.Kind {
	case SurfacePlane:
		if s.Planar {
			return 1, 0
		}
	case SurfaceCylinder:
		if s.Radius > 0 {
			return 2, 0
		}
	case SurfaceSphere:
		if s.Radius > 0 {
			return 3, 0
		}
	case SurfaceCone:
		if s.HalfAngle != 0 && math.Abs(s.HalfAngle) < math.Pi/2 && s.Radius >= 0 {
			return 4, s.HalfAngle
		}
	case SurfaceTorus:
		if s.Radius > 0 && s.MajorRadius > 0 {
			return 5, s.MajorRadius
		}
	}
	return 0, 0
}

// Compare the infinite supports, allowing arbitrary parameter origins along
// an axis. A cone may be described at a different section with reversed Z.
func sameSupport(a, b FaceSurface) bool {
	if a.Kind != b.Kind {
		return false
	}
	ak, _ := a.analyticSupport()
	bk, _ := b.analyticSupport()
	if ak == 0 || ak != bk {
		return false
	}
	delta := b.Origin.Sub(a.Origin)
	sameRadius := math.Abs(a.Radius-b.Radius) <= 1e-6
	if a.Kind == SurfaceSphere {
		return sameRadius && delta.Len() <= 1e-6
	}
	n, m := a.Normal.Unit(), b.Normal.Unit()
	if n.Cross(m).Len() > 1e-7 {
		return false
	}
	switch a.Kind {
	case SurfacePlane:
		return n.Dot(m) > 0 && math.Abs(delta.Dot(n)) <= 1e-6
	case SurfaceCylinder:
		return sameRadius && delta.Cross(n).Len() <= 1e-6
	case SurfaceTorus:
		return sameRadius && delta.Len() <= 1e-6 && math.Abs(a.MajorRadius-b.MajorRadius) <= 1e-6
	case SurfaceCone:
		angle := b.HalfAngle
		if n.Dot(m) < 0 {
			angle = -angle
		}
		r := a.Radius - delta.Dot(n)*math.Tan(a.HalfAngle)
		return math.Abs(a.HalfAngle-angle) <= 1e-7 && delta.Cross(n).Len() <= 1e-6 && math.Abs(r-b.Radius) <= 1e-6
	}
	return false
}

// Keep the triangle sum (Area) for mesh algorithms. BRepArea is available
// only where a trimmed kernel face and its persistent reference correspond.
func (t *Tessellation) applyFaceAreas(values map[TopoID]float64) {
	if t == nil || len(values) == 0 {
		return
	}
	for i, f := range t.FaceGroups {
		if area, ok := values[f.ID]; ok {
			t.FaceGroups[i].BRepArea = area
			t.FaceGroups[i].kernelID = f.ID
		}
	}
}

// A unique supporting surface identifies a face only if it is unique in
// both directions. Repeated supports (e.g. several coplanar counterbore
// floors) can still be named via previously proven neighbouring faces.
func nativeFaceNames(groups []FaceGroup, source *Mesh, old *Tessellation, native *Mesh, repair bool) map[TopoID]TopoID {
	nets := map[string][]TopoID{}
	known := make([]FaceSurface, 0, len(groups))
	for _, g := range groups {
		sf, ok := source.Faces[g.ID]
		if !ok || (!repair && g.Disconnected) || sf.splineWall {
			continue
		}
		if g.Planar {
			sf.Origin, sf.Normal = g.Origin, g.Normal
		}
		if sf.Kind == SurfaceGeneral && sf.supportNet != "" {
			nets[sf.supportNet] = append(nets[sf.supportNet], sf.ID)
		}
		if code, _ := sf.analyticSupport(); code != 0 {
			known = append(known, sf)
		}
	}
	idx := indexSupports(known)
	byID := make(map[TopoID]FaceSurface, len(known))
	for _, s := range known {
		byID[s.ID] = s
	}
	matches := map[TopoID]TopoID{}
	count := map[TopoID]int{}
	for id, sf := range native.Faces {
		if ids := nets[sf.supportNet]; len(ids) == 1 {
			matches[id] = ids[0]
			count[ids[0]]++
			continue
		}
		idx.matches(sf, func(i int) {
			k := known[i].ID
			if _, ok := matches[id]; ok {
				matches[id] = ""
			} else {
				matches[id] = k
			}
			count[k]++
		})
	}
	names, reverse := map[TopoID]TopoID{}, map[TopoID]TopoID{}
	for id, k := range matches {
		if k != "" && count[k] == 1 {
			names[id], reverse[k] = k, id
		}
	}
	if repair || len(names) == 0 || len(names) == len(native.Faces) || len(groups) != len(native.Faces) {
		return names
	}
	logical := neighbours(old)
	actual := neighbours(native.BuildTessellation(old.BodyID))
	// Compare the entire set of known neighbours, not just a shared edge.
	// Bounded passes allow names to propagate along a short series of cuts.
	for pass := 0; pass < 8; pass++ {
		unique := map[TopoID]TopoID{}
		uses := map[TopoID]int{}
		for id := range matches {
			if names[id] != "" {
				continue
			}
			var found TopoID
			n := 0
			// A valid candidate must touch every proven neighbour. Start
			// with the smallest such group instead of storing all pairs of
			// coincident supports.
			var list faceSet
			for adj := range actual[id] {
				if k := names[adj]; k != "" && (list == nil || len(logical[k]) < len(list)) {
					list = logical[k]
				}
			}
			for candidate := range list {
				if !sameSupport(byID[candidate], native.Faces[id]) {
					continue
				}
				if reverse[candidate] != "" || len(actual[id]) != len(logical[candidate]) {
					continue
				}
				if !sameNeighbours(actual[id], logical[candidate], names, reverse) {
					continue
				}
				found = candidate
				n++
				uses[candidate]++
			}
			if n == 1 {
				unique[id] = found
			}
		}
		before := len(names)
		for id, k := range unique {
			if uses[k] == 1 {
				names[id], reverse[k] = k, id
			}
		}
		if before == len(names) || len(names) == len(native.Faces) {
			break
		}
	}
	return names
}

type faceSet map[TopoID]bool

func neighbours(t *Tessellation) map[TopoID]faceSet {
	graph := make(map[TopoID]faceSet, len(t.FaceGroups))
	for _, e := range t.EdgeGroups {
		a, b := e.FaceIDs[0], e.FaceIDs[1]
		if a == b || a == "" || b == "" {
			continue
		}
		if graph[a] == nil {
			graph[a] = faceSet{}
		}
		if graph[b] == nil {
			graph[b] = faceSet{}
		}
		graph[a][b], graph[b][a] = true, true
	}
	return graph
}

func sameNeighbours(actual, logical faceSet, names, reverse map[TopoID]TopoID) bool {
	anchored := false
	for n := range actual {
		if f := names[n]; f != "" {
			if !logical[f] {
				return false
			}
			anchored = true
		}
	}
	if !anchored {
		return false
	}
	for f := range logical {
		if n := reverse[f]; n != "" && !actual[n] {
			return false
		}
	}
	return true
}

func (t *Tessellation) useNativeAreas(names map[TopoID]TopoID, areas map[TopoID]float64) {
	if len(areas) == 0 || len(names) == 0 {
		return
	}
	index := make(map[TopoID]int, len(t.FaceGroups))
	for i, f := range t.FaceGroups {
		index[f.ID] = i
	}
	first := map[TopoID]TopoID{}
	for id, name := range names {
		i, ok := index[name]
		area, valid := areas[id]
		if !ok || !valid || t.FaceGroups[i].Disconnected {
			continue
		}
		g := &t.FaceGroups[i]
		if first[name] == "" {
			first[name] = id
			g.kernelID, g.kernelMate, g.BRepArea = id, "", area
		} else {
			g.kernelMate = id
			if id < g.kernelID {
				g.kernelID, g.kernelMate = id, g.kernelID
			}
			g.BRepArea = areas[g.kernelID] + areas[g.kernelMate]
		}
	}
}

// Periodic surfaces can be split at an OCCT parameter seam. A circular
// sketch with two arcs likewise produces a pair of semicylinders. Collapse
// at most two uniquely supported patches for the neighbour comparison only.
// The caller still checks connectedness and the complete external edge graph
// before exposing either occurrence for measurement.
func matchPairedPatches(groups []FaceGroup, source *Mesh, old *Tessellation, native *Mesh, singles map[TopoID]TopoID) map[TopoID]TopoID {
	if singles == nil {
		return nil
	}
	pairs := map[TopoID][]TopoID{}
	known := make([]FaceSurface, len(groups))
	for i, g := range groups {
		known[i] = source.Faces[g.ID]
	}
	idx := indexSupports(known)
	for id, n := range native.Faces {
		if n.Kind == SurfacePlane || n.Kind == SurfaceGeneral || singles[id] != "" {
			continue
		}
		var found TopoID
		ambiguous := false
		idx.matches(n, func(i int) {
			g := groups[i]
			if g.SurfaceKind != n.Kind {
				return
			}
			if g.Disconnected || found != "" {
				ambiguous = true
			}
			found = g.ID
		})
		if found != "" && !ambiguous {
			pairs[found] = append(pairs[found], id)
		}
	}
	remap := map[TopoID]TopoID{}
	for _, pair := range pairs {
		if len(pair) == 2 {
			remap[max(pair[0], pair[1])] = min(pair[0], pair[1])
		}
	}
	if len(remap) == 0 || len(native.Faces)-len(remap) != len(groups) {
		return nil
	}
	folded := *native
	folded.Faces = maps.Clone(native.Faces)
	folded.FaceIDs = slices.Clone(native.FaceIDs)
	for id := range remap {
		delete(folded.Faces, id)
	}
	for i, id := range folded.FaceIDs {
		if alt := remap[id]; alt != "" {
			folded.FaceIDs[i] = alt
		}
	}
	names := nativeFaceNames(groups, source, old, &folded, false)
	matchReplacement(groups, source, &folded, names)
	if len(names) != len(folded.Faces) {
		return nil
	}
	for id, alt := range remap {
		names[id] = names[alt]
	}
	return names
}

// A plane cuts a sphere in a circle. For cones and tori this is also
// true for a section normal to the axis. A torus gives TWO circles; use
// samples only to prove which branch covers the entire chain. The radius
// and centre come from the intersecting supports, never a three-point fit.
func sectionRing(pts []Vec3, plane, wall FaceSurface) (Vec3, Vec3, float64, bool) {
	if !plane.Planar {
		plane, wall = wall, plane
	}
	if !plane.Planar || wall.splineWall || len(pts) < 4 || pts[0].Dist(pts[len(pts)-1]) > 1e-6 {
		return Vec3{}, Vec3{}, 0, false
	}
	switch wall.Kind {
	case SurfaceSphere, SurfaceTorus, SurfaceCone:
	default:
		return Vec3{}, Vec3{}, 0, false
	}
	n := plane.Normal.Unit()
	if n.Len() < .99 || (wall.Kind != SurfaceSphere && math.Abs(n.Dot(wall.Normal.Unit())) < 1-1e-12) {
		return Vec3{}, Vec3{}, 0, false
	}
	z := plane.Origin.Sub(wall.Origin).Dot(n)
	center := wall.Origin.Add(n.Scale(z))
	r := wall.Radius
	limit := math.Inf(1)
	if wall.Kind == SurfaceCone {
		r -= center.Sub(wall.Origin).Dot(wall.Normal.Unit()) * math.Tan(wall.HalfAngle)
	} else {
		if r <= math.Abs(z)+1e-7 {
			return Vec3{}, Vec3{}, 0, false
		}
		r = math.Sqrt((r - z) * (r + z))
		if wall.Kind == SurfaceTorus {
			if wall.MajorRadius <= wall.Radius {
				return Vec3{}, Vec3{}, 0, false
			}
			limit = r * .25
			if pts[0].Dist(center) < wall.MajorRadius {
				r = wall.MajorRadius - r
			} else {
				r = wall.MajorRadius + r
			}
		}
	}
	if !(r > 1e-6) || math.IsInf(r, 0) {
		return Vec3{}, Vec3{}, 0, false
	}
	tol := min(limit, max(1e-6, r*.02))
	var turn float64
	var last Vec3
	for i, p := range pts {
		v := p.Sub(center)
		if math.Abs(v.Dot(n)) > 1e-5 || math.Abs(v.Len()-r) > tol {
			return Vec3{}, Vec3{}, 0, false
		}
		if i > 0 {
			angle := math.Atan2(last.Cross(v).Dot(n), last.Dot(v))
			if math.Abs(angle) > math.Pi/2 || turn*angle < -1e-7 {
				return Vec3{}, Vec3{}, 0, false
			}
			turn += angle
		}
		last = v
	}
	return center, n, r, math.Abs(math.Abs(turn)-2*math.Pi) < 1e-5
}

// A freeform replacement lacks an analytic support. Admit its name only
// by elimination, after an exact bijection on every other surface. The
// caller still verifies every external edge before publishing the match.
func matchReplacement(groups []FaceGroup, source, native *Mesh, names map[TopoID]TopoID) {
	if names == nil || len(names)+1 != len(native.Faces) || len(groups) != len(native.Faces) {
		return
	}
	var target TopoID
	for _, g := range groups {
		if g.SurfaceKind == SurfaceGeneral {
			if g.Disconnected || target != "" || source.Faces[g.ID].replaces == "" {
				return
			}
			target = g.ID
		}
	}
	if target == "" {
		return
	}
	for id, f := range native.Faces {
		if f.Kind == SurfaceGeneral && names[id] == "" {
			names[id] = target
			return
		}
	}
}
