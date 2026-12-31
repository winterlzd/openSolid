package cad

import "math"

// The two intersections of a drafted chord and its cone have identical
// adjacent faces and end supports. Their signed position along axis ×
// plane normal distinguishes the two branches, invariant under edge
// traversal, changes to sampling density and shifts of the cone origin.
// A tangent fillet meets its plane on a generator and has zero offset.
func arcDraftBranches(flat, cone FaceSurface, verts []Vec3, chains []chainedSegs) []TopoID {
	if flat.Kind == SurfaceCone {
		flat, cone = cone, flat
	}
	if cone.Kind != SurfaceCone || !flat.Planar || cone.FeatureID != flat.FeatureID ||
		flat.profileSource == "" || cone.profileSource == "" || cone.HalfAngle == 0 {
		return nil
	}
	axis, n := cone.Normal.Unit(), flat.Normal.Unit()
	if math.Abs(math.Abs(axis.Dot(n))-math.Abs(math.Sin(cone.HalfAngle))) > 1e-8 {
		return nil
	}
	side, taper := axis.Cross(n).Unit(), math.Tan(cone.HalfAngle)
	branches := make([]TopoID, len(chains))
	for i, ch := range chains {
		sign := 1.
		branches[i] = "@p+"
		if verts[ch.verts[0]].Sub(cone.Origin).Dot(side) < 0 {
			sign = -1
			branches[i] = "@p-"
		}
		for _, j := range ch.verts {
			p := verts[j]
			v := p.Sub(cone.Origin)
			r := cone.Radius - v.Dot(axis)*taper
			tol := math.Max(surfaceJoinTol, r*1e-7)
			if sign*v.Dot(side) <= tol || math.Abs(p.Sub(flat.Origin).Dot(n)) > tol || math.Abs(v.Cross(axis).Len()-r) > tol {
				return nil
			}
		}
	}
	return branches
}

// A plane normal to a cone cuts the same rim as a cylinder of the
// local radius. Recover that support even for a shallow arc whose sampled
// vertices look collinear. Only the traversal distinguishes a major arc.
func arcDraftRim(pts []Vec3, cap, cone FaceSurface) (Vec3, Vec3, float64, float64, bool) {
	if cap.Kind == SurfaceCone {
		cap, cone = cone, cap
	}
	if !cap.profileCap || cone.Kind != SurfaceCone || cone.profileSource == "" || cone.FeatureID != cap.FeatureID ||
		cap.Normal.Cross(cone.Normal).Len() > 1e-10 {
		return Vec3{}, Vec3{}, 0, 0, false
	}
	cone.Radius -= cap.Origin.Sub(cone.Origin).Dot(cone.Normal.Unit()) * math.Tan(cone.HalfAngle)
	cone.Kind = SurfaceCylinder
	kind, c, axis, r, ok := cylinderRim(pts, cap, cone)
	if !ok || kind != "arc" {
		return Vec3{}, Vec3{}, 0, 0, false
	}
	var sweep float64
	for i := 1; i < len(pts); i++ {
		a, b := pts[i-1].Sub(c), pts[i].Sub(c)
		turn := math.Atan2(axis.Dot(a.Cross(b)), a.Dot(b))
		if math.Abs(turn) > math.Pi/2 || turn*sweep < -1e-7 {
			return Vec3{}, Vec3{}, 0, 0, false
		}
		sweep += turn
	}
	return c, axis, r, r * math.Abs(sweep), math.Abs(sweep) < 2*math.Pi
}

// The section consists of the circular segment and the polygon between
// its chord and the retained straight sides. Integrate the latter about
// the arc endpoint so translated sketches keep their first moments.
func (d arcDraft) sectionMoments(s arcDraftSection, ref Vec2) (float64, Vec2) {
	angle := s.sweep / 2
	area := s.radius * s.radius * (angle - math.Sin(s.sweep)/2)
	if angle < .01 {
		x := angle * angle
		area = s.radius * s.radius * angle * x * (2./3 - x*(2./15-4*x/315))
	}
	chord := s.start.Sub(s.end)
	moment := d.center.Sub(ref).Scale(area).Add(chord.Perp().Scale(chord.Dot(chord) / 12))
	prev := s.end
	for i := 0; i <= len(d.corners); i++ {
		next := s.start
		if i < len(d.corners) {
			c := d.corners[i]
			next = c.point.Add(c.velocity.Scale(s.distance))
		}
		a := prev.Sub(s.end).Cross(next.Sub(s.end)) / 2
		area += a
		moment = moment.Add(s.end.Sub(ref).Add(prev.Sub(ref)).Add(next.Sub(ref)).Scale(a / 3))
		prev = next
	}
	return area, moment
}

// The closest tangency is the one with the smaller signed chord offset.
// Use that half-width h as the integration parameter. Its square is
// affine in height, removing the endpoint square-root singularity.
func (d arcDraft) moments(ref Vec2) (volume float64, moment Vec3) {
	first, last := d.first, d.last
	if first.distance > last.distance {
		first, last = last, first
	}
	index, k := 0, d.cuts[0].offset
	if v := d.cuts[len(d.cuts)-1].offset; v < k {
		index, k = 1, v
	}
	h0, h1 := first.half[index], last.half[index]
	for a := 0.; a < 1; {
		b := 1.
		if h1 > h0 {
			b = math.Min(1, 2*a+(h0+(d.radius-k))/(h1-h0))
		}
		for _, pair := range gauss16Positive {
			for _, node := range [2]float64{-pair[0], pair[0]} {
				u := a + (b-a)*(1+node)/2
				h := h0 + (h1-h0)*u
				z := first.z + (last.z-first.z)*u*(h0+h)/(h0+h1)
				area, xy := d.sectionMoments(d.section(z), ref)
				weight := pair[1] * (b - a) * math.Abs(last.z-first.z) * h / (h0 + h1)
				volume += area * weight
				moment = moment.Add(V3(xy.X, xy.Y, z*area).Scale(weight))
			}
		}
		a = b
	}
	return volume, moment
}

// The two sides of a lens have the same end caps and incident faces.
// Signed distance from the plane through the two axes distinguishes
// them, even if OCCT flips its edge traversal or translates the reference
// circles. A cylinder cut by a straight sketch chord has the same issue.
// Only name a branch after checking every point on BOTH supports.
func profileJunctions(a, b FaceSurface, verts []Vec3, chains []chainedSegs) []TopoID {
	if len(chains) == 0 || len(chains) > 2 || a.FeatureID == "" || a.FeatureID != b.FeatureID ||
		a.profileSource == "" || b.profileSource == "" || a.profileSource == b.profileSource || a.splineWall || b.splineWall {
		return nil
	}
	if a.Planar {
		a, b = b, a
	}
	axis := a.Normal.Unit()
	if axis.Len() < .99 {
		return nil
	}
	var side Vec3
	switch {
	case a.Kind == SurfaceCylinder && b.Planar && b.Kind == SurfacePlane:
		if len(chains) != 2 || math.Abs(axis.Dot(b.Normal.Unit())) > 1e-8 {
			return nil
		}
		side = axis.Cross(b.Normal).Unit()
	case (a.Kind == SurfaceCylinder || a.Kind == SurfaceCone) && a.Kind == b.Kind:
		// Opposing, equal tapers occur on a crescent. Both disjoint
		// intersection branches must be present and verified below.
		if a.Kind == SurfaceCylinder && len(chains) != 2 || axis.Dot(b.Normal.Unit()) < 1-1e-12 {
			return nil
		}
		if a.HalfAngle*b.HalfAngle < 0 {
			if a.Kind != SurfaceCone || len(chains) != 2 || math.Abs(a.HalfAngle+b.HalfAngle) > 1e-8 {
				return nil
			}
		} else if math.Abs(a.HalfAngle-b.HalfAngle) > 1e-8 {
			return nil
		}
		side = axis.Cross(b.Origin.Sub(a.Origin)).Unit()
	default:
		return nil
	}
	if side.Len() < .99 {
		return nil
	}
	on := func(f FaceSurface, p Vec3) bool {
		v := p.Sub(f.Origin)
		if f.Planar {
			return math.Abs(v.Dot(f.Normal.Unit())) <= surfaceJoinTol
		}
		z := f.Normal.Unit()
		r := f.Radius - v.Dot(z)*math.Tan(f.HalfAngle)
		return r > surfaceJoinTol && math.Abs(v.Cross(z).Len()-r) <= max(surfaceJoinTol, r*1e-7)
	}
	plus, minus := TopoID("@j+"), TopoID("@j-")
	if b.Planar {
		// A chord retains its plane/cone branch when the draft reaches
		// zero. Only the analytic support changes to a cylinder.
		plus, minus = "@p+", "@p-"
	}
	keys := make([]TopoID, len(chains))
	for i, ch := range chains {
		sign := 1.
		keys[i] = plus
		if verts[ch.verts[0]].Sub(a.Origin).Dot(side) < 0 {
			sign = -1
			keys[i] = minus
		}
		for _, index := range ch.verts {
			p := verts[index]
			if !(sign*p.Sub(a.Origin).Dot(side) > surfaceJoinTol) || !on(a, p) || !on(b, p) {
				return nil
			}
		}
	}
	if len(keys) == 2 && keys[0] == keys[1] {
		return nil
	}
	return keys
}
