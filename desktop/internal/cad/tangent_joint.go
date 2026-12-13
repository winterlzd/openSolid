package cad

import "math"

// cacheLineCircleJoints pre-caches line-circle/arc pairs whose tangency point is
// structurally locked to a specific line endpoint (0 or 1), after fixedVars has
// populated sol.frozen.
//
// At an endpoint tangency, the signed-distance residual sgn*(dir × (C - P)) - R
// has a vanishing derivative along the tangent angle (first-order rank drop).
// Replacing it with the unit radial/tangent dot product dir · (C - P)/|C - P|
// preserves full rank, but is ONLY valid when the endpoint cannot slide off the
// circle:
//  1. An explicit PointOnCircle constraint binds a line endpoint to the circle/arc.
//  2. Both the line endpoint and all circle/arc parameters (center + radius / arc
//     endpoints) are frozen, and the fixed endpoint already lies on the circle
//     within tight geometric tolerance.
//
// Existing Coincident(line, arc.1|2) pairs remain owned by sol.lineArcJoint.
func (sol *solver) cacheLineCircleJoints() {
	sol.lineCircleJoint = make(map[string]int)
	if sol.s == nil {
		return
	}

	// 1. Explicit PointOnCircle on a line endpoint.
	for _, c := range sol.s.Constraints {
		if c.Kind != PointOnCircle || c.A.Entity == "" {
			continue
		}
		if c.A.Point != 0 && c.A.Point != 1 {
			continue
		}
		cid := first(c.Refs)
		if cid == "" {
			continue
		}
		lineE := sol.entity(c.A.Entity)
		circE := sol.entity(cid)
		if lineE == nil || circE == nil || isCurveCircle(lineE) || !isCurveCircle(circE) {
			continue
		}
		if len(lineE.Pts) < 2 || len(circE.Pts) < 1 {
			continue
		}
		if circE.Kind == EntityArc && len(circE.Pts) < 2 {
			continue
		}
		key := lineE.ID + "|" + circE.ID
		if _, exists := sol.lineArcJoint[key]; exists {
			continue
		}
		if _, exists := sol.lineCircleJoint[key]; !exists {
			sol.lineCircleJoint[key] = c.A.Point
		}
	}

	// 2. Fully-fixed circle/arc with a fixed line endpoint lying on the circle.
	for _, c := range sol.s.Constraints {
		if c.Kind != Tangent || len(c.Refs) < 2 {
			continue
		}
		e0, e1 := sol.entity(c.Refs[0]), sol.entity(c.Refs[1])
		if e0 == nil || e1 == nil || isCurveCircle(e0) == isCurveCircle(e1) {
			continue
		}
		lineE, circE := e0, e1
		if isCurveCircle(e0) && !isCurveCircle(e1) {
			lineE, circE = e1, e0
		}
		if len(lineE.Pts) < 2 || len(circE.Pts) < 1 {
			continue
		}
		key := lineE.ID + "|" + circE.ID
		if _, exists := sol.lineArcJoint[key]; exists {
			continue
		}
		if _, exists := sol.lineCircleJoint[key]; exists {
			continue
		}
		if !sol.isCircleFrozen(circE) {
			continue
		}
		r, ok := fixedCircleRadius(circE)
		if !ok {
			continue
		}
		tol := fixedEndpointOnCircleTol(r)
		center := circE.Pts[0]
		for ep := 0; ep < 2; ep++ {
			if !sol.frozen[varKey{lineE.ID, ep}] {
				continue
			}
			if math.Abs(lineE.Pts[ep].Dist(center)-r) <= tol {
				sol.lineCircleJoint[key] = ep
				break
			}
		}
	}
}

func (sol *solver) isCircleFrozen(e *Entity) bool {
	if e == nil || len(e.Pts) < 1 {
		return false
	}
	if !sol.frozen[varKey{e.ID, 0}] {
		return false
	}
	switch e.Kind {
	case EntityCircle:
		return sol.frozen[varKey{e.ID, -1}]
	case EntityArc:
		if len(e.Pts) < 2 || !sol.frozen[varKey{e.ID, 1}] {
			return false
		}
		if len(e.Pts) >= 3 && !sol.frozen[varKey{e.ID, 2}] {
			return false
		}
		return true
	default:
		return false
	}
}

func fixedEndpointOnCircleTol(r float64) float64 {
	return math.Max(1e-9, 1e-12*r)
}

func fixedCircleRadius(e *Entity) (float64, bool) {
	if e == nil || len(e.Pts) < 1 {
		return 0, false
	}
	switch e.Kind {
	case EntityCircle:
		if e.Radius <= 1e-9 {
			return 0, false
		}
		return e.Radius, true
	case EntityArc:
		if len(e.Pts) < 2 {
			return 0, false
		}
		r1 := e.Pts[1].Dist(e.Pts[0])
		if len(e.Pts) >= 3 {
			r2 := e.Pts[2].Dist(e.Pts[0])
			r := 0.5 * (r1 + r2)
			if r <= 1e-9 || math.Abs(r1-r2) > fixedEndpointOnCircleTol(r) {
				return 0, false
			}
			return r, true
		}
		if r1 <= 1e-9 {
			return 0, false
		}
		return r1, true
	default:
		return 0, false
	}
}

func (sol *solver) lineCircleJointResidual(lineE, circE *Entity, dir Vec2) (float64, bool) {
	if lineE == nil || circE == nil || len(lineE.Pts) < 2 || len(circE.Pts) < 1 {
		return 0, false
	}
	ep, ok := sol.lineCircleJoint[lineE.ID+"|"+circE.ID]
	if !ok || ep < 0 || ep >= len(lineE.Pts) {
		return 0, false
	}
	if lineE.Pts[1].Sub(lineE.Pts[0]).Len() < 1e-12 {
		return 0, false
	}
	radVec := circE.Pts[0].Sub(lineE.Pts[ep])
	if radVec.Len() < 1e-12 {
		return 0, false
	}
	return dir.Dot(radVec.Unit()), true
}
