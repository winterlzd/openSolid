package cad

import (
	"math"
	"strings"
)

// Face provenance is relative to sketch Z, independent of feature
// traversal, the order of the edges, and which side is the primary draft.
// An undivided wall never inherits either half of a retired pair.
const (
	draftBelow = "draft-:"
	draftAbove = "draft+:"
)

func splitDraftPrefix(band int) string {
	return [2]string{draftBelow, draftAbove}[band]
}

// Two distinct coaxial tapers meet in an exact transverse circle. OCCT
// can independently relocate either reference section. Solve the two
// radius equations in one axial frame and prove that the entire chain
// traces their common rim, including major arcs and closed bore rims.
func splitDraftRim(pts []Vec3, a, b FaceSurface) (kind string, center, axis Vec3, radius, length float64, ok bool) {
	if len(pts) < 3 || a.FeatureID == "" || a.FeatureID != b.FeatureID ||
		a.Kind != SurfaceCone && a.Kind != SurfaceCylinder || b.Kind != SurfaceCone && b.Kind != SurfaceCylinder {
		return
	}
	if strings.HasPrefix(b.profileSource, draftAbove) {
		a, b = b, a
	}
	upper, plus := strings.CutPrefix(a.profileSource, draftAbove)
	lower, minus := strings.CutPrefix(b.profileSource, draftBelow)
	if !plus || !minus || upper == "" || upper != lower {
		return
	}
	axis = a.Normal.Unit()
	delta := b.Origin.Sub(a.Origin)
	if axis.Len() < .99 || axis.Dist(b.Normal.Unit()) > 1e-8 || delta.Cross(axis).Len() > surfaceJoinTol ||
		math.Abs(a.HalfAngle-b.HalfAngle) <= 1e-7 {
		return
	}
	ka, kb := -math.Tan(a.HalfAngle), -math.Tan(b.HalfAngle)
	z := (b.Radius - a.Radius - kb*delta.Dot(axis)) / (ka - kb)
	center, radius = a.Origin.Add(axis.Scale(z)), a.Radius+ka*z
	if !isFiniteVec3(center) || !isFinite(radius) || radius <= surfaceJoinTol {
		return
	}
	var last Vec3
	var sweep float64
	tol := max(surfaceJoinTol, radius*1e-7)
	for i, p := range pts {
		v := p.Sub(center)
		if !isFiniteVec3(p) || math.Abs(v.Dot(axis)) > surfaceJoinTol || math.Abs(v.Len()-radius) > tol {
			return
		}
		if i > 0 {
			turn := math.Atan2(axis.Dot(last.Cross(v)), last.Dot(v))
			if math.Abs(turn) > math.Pi/2 || turn*sweep < -1e-7 {
				return
			}
			sweep += turn
		}
		last = v
	}
	sweep = math.Abs(sweep)
	if pts[0].Dist(pts[len(pts)-1]) <= surfaceJoinTol {
		return "circle", center, axis, radius, 2 * math.Pi * radius, math.Abs(sweep-2*math.Pi) < 1e-6
	}
	return "arc", center, axis, radius, sweep * radius, sweep > 0 && sweep < 2*math.Pi
}
