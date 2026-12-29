package cad

import (
	"math"
	"strings"
)

// A general intersection of four walls is unstable. At a two-slope
// extrusion, however, the neutral section is the original sketch. It
// has two pairs of authored walls, one seam per pair and one junction
// on each side of the sketch. Require the entire incidence cycle.
type waistPair struct {
	upper, lower *FaceGroup
	seam         *EdgeGroup
}

func waistCorner(p Vec3, edges [4]*EdgeGroup, faces map[TopoID]*FaceGroup) TopoID {
	var pairs [2]waistPair
	var upper, lower *EdgeGroup
	var feature string
	seams := 0
	for _, edge := range edges {
		i, j, ok := cornerSupports(edge)
		a, b := faces[i], faces[j]
		if !ok || a == nil || b == nil || a.Disconnected || b.Disconnected ||
			a.profileCap || b.profileCap || a.FeatureID == "" || a.FeatureID != b.FeatureID ||
			feature != "" && a.FeatureID != feature {
			return ""
		}
		feature = a.FeatureID
		if strings.HasPrefix(b.profileSource, draftAbove) {
			a, b = b, a
		}
		x, up := strings.CutPrefix(a.profileSource, draftAbove)
		y, down := strings.CutPrefix(b.profileSource, draftBelow)
		switch {
		case up && down:
			if seams == 2 || edge.profileBranch || x == "" || x != y {
				return ""
			}
			pairs[seams] = waistPair{a, b, edge}
			seams++
		case up && strings.HasPrefix(b.profileSource, draftAbove) && upper == nil:
			upper = edge
		case down && strings.HasPrefix(a.profileSource, draftBelow) && lower == nil:
			lower = edge
		default:
			return ""
		}
	}
	if seams != 2 || upper == nil || lower == nil || pairs[0].upper.profileSource == pairs[1].upper.profileSource {
		return ""
	}
	a, b := pairs[0], pairs[1]
	if a.upper.ID > b.upper.ID {
		a, b = b, a
	}
	joins := func(e *EdgeGroup, f, g *FaceGroup) bool {
		return (e.CurveKind == "line" || e.CurveKind == "polyline") &&
			(e.FaceIDs == [2]TopoID{f.ID, g.ID} || e.FaceIDs == [2]TopoID{g.ID, f.ID})
	}
	if !joins(upper, a.upper, b.upper) || !joins(lower, a.lower, b.lower) {
		return ""
	}

	// Use a certified circular section when available. For a polygon the
	// two independent seam directions span the section. The two junctions
	// orient its normal, even when traversal or the primary draft reverses.
	axis := a.seam.End.Sub(a.seam.Start).Unit().Cross(b.seam.End.Sub(b.seam.Start).Unit())
	if a.seam.CurveKind == "arc" {
		axis = a.seam.Normal
	} else if b.seam.CurveKind == "arc" {
		axis = b.seam.Normal
	}
	if !(axis.Len() > 1e-7) {
		return ""
	}
	axis = axis.Unit()
	height := func(e *EdgeGroup) float64 {
		q := e.Start
		if vertexNear(q, p) {
			q = e.End
		}
		return q.Sub(p).Dot(axis)
	}
	if height(upper) < 0 {
		axis = axis.Scale(-1)
	}
	if !(height(upper) > vertexTol && height(lower) < -vertexTol) {
		return ""
	}
	na, ok := a.normal(p, axis)
	if !ok {
		return ""
	}
	nb, ok := b.normal(p, axis)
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
	return vertexName{faces: [4]TopoID{a.upper.ID, a.lower.ID, b.upper.ID, b.lower.ID}, rim: sign}.id()
}

// A fitted arc or an approximately straight chord alone is insufficient.
// Check both analytic supports and require the same in-plane normal.
func (w waistPair) normal(p, axis Vec3) (Vec3, bool) {
	a, b, e := w.upper, w.lower, w.seam
	switch e.CurveKind {
	case "line":
		if !a.Planar || !b.Planar || a.SurfaceKind != SurfacePlane || b.SurfaceKind != SurfacePlane ||
			!(a.Normal.Unit().Cross(b.Normal.Unit()).Len() > 1e-7) || math.Abs(e.End.Sub(e.Start).Unit().Dot(axis)) > 1e-7 {
			return Vec3{}, false
		}
		for _, q := range []Vec3{e.Start, e.End} {
			if !(math.Abs(q.Sub(a.Origin).Dot(a.Normal)) <= surfaceJoinTol && math.Abs(q.Sub(b.Origin).Dot(b.Normal)) <= surfaceJoinTol) {
				return Vec3{}, false
			}
		}
	case "arc":
		surface := func(f *FaceGroup) FaceSurface {
			return FaceSurface{FeatureID: f.FeatureID, profileSource: f.profileSource, Kind: f.SurfaceKind,
				Origin: f.Origin, Normal: f.Normal, Radius: f.Radius, HalfAngle: f.HalfAngle}
		}
		if kind, _, _, _, _, ok := splitDraftRim(e.Points, surface(a), surface(b)); !ok || kind != "arc" {
			return Vec3{}, false
		}
	default:
		return Vec3{}, false
	}
	u, ok := rimNormal(p, axis, a, e)
	if !ok {
		return Vec3{}, false
	}
	v, ok := rimNormal(p, axis, b, e)
	return u, ok && u.Dot(v) > 1-1e-9
}

// IsDraftSeam identifies a bounded edge of a two-slope neutral section.
// The two corner names must pair this exact upper and lower wall.
func (e *EdgeGroup) IsDraftSeam(start, end TopoID) bool {
	if start == "" || end == "" || start == end || !strings.Contains(string(start), "|waist") {
		return false
	}
	for _, id := range [2]TopoID{start, end} {
		v, ok := parseVertexName(id)
		if !ok || v.faces[3] == "" || (e.ID != makeEdgeID(v.faces[0], v.faces[1], 0) && e.ID != makeEdgeID(v.faces[2], v.faces[3], 0)) {
			return false
		}
	}
	return true
}
