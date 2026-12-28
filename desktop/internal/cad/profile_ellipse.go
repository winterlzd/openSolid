package cad

import (
	"fmt"
	"math"
)

// A trimmed ellipse uses rational quadratic records in the solid boundary.
// Never send it as the complete ellipse ABI.
const profileEllipticArc = 4

func (c ProfileCell) ellipticCap() bool {
	return len(c.intervals) == 2 && c.intervals[0].kind == profileEllipticArc
}

func (e profileInterval) partialEllipse() *Entity {
	start := e.ellipseLocal(e.p0).Angle()
	return &Entity{ID: e.name(), Kind: EntityPartialEllipse, Pts: []Vec2{e.center},
		Rx: e.ctrl1.Len(), Ry: e.ctrl2.Len(), Rotation: e.ctrl1.Angle(),
		StartAngle: start, EndAngle: start + e.sweep, ellipticTrim: true}
}

// A line cutting a full ellipse is a secant in the ellipse's unit disk.
// Use the line's original orientation for the two roots, even if the ellipse
// passes its angular seam or its minor and major radii exchange order.
func (s *Sketch) ellipticCaps(ellipse exactSeg, line profileSupport) ([]ProfileCell, bool) {
	a, b := ellipse.ellipseLocal(line.p0), ellipse.ellipseLocal(line.p1)
	d := b.Sub(a).Unit()
	mid, h, ok := lineCircleRoots(a, d, Vec2{}, 1)
	if !ok || h <= 1e-12 {
		return nil, false
	}
	t0, t1 := mid.Sub(d.Scale(h)).Angle(), mid.Add(d.Scale(h)).Angle()
	p, q := ellipse.ellipsePoint(t0, 1), ellipse.ellipsePoint(t1, 1)
	u, okP := line.parameter(p)
	v, okQ := line.parameter(q)
	if !okP || !okQ || u >= v || p.Dist(q) <= exactEndpointTol {
		return nil, false
	}
	key := func(id string, branch int) string {
		return fmt.Sprintf("%q:ellipse:%s:%d", id, line.axis, branch)
	}
	chord := profileInterval{exactSeg: line.exactSeg}
	chord.p0, chord.p1 = p, q
	// Extending the line beyond either intersection must not rename the
	// selected chord or the wall it generates.
	chord.begin, chord.end = key(ellipse.sourceID, -1), key(ellipse.sourceID, 1)
	arc := profileInterval{exactSeg: ellipse, begin: key(line.sourceID, -1), end: key(line.sourceID, 1)}
	arc.kind, arc.p0, arc.p1 = profileEllipticArc, p, q
	arc.sweep = directedSketchSpan(t0, t1, false)
	cells := make([]ProfileCell, 2)
	for i := range cells {
		if arc.sweep <= 1e-6 || arc.sweep >= 2*math.Pi-1e-6 {
			return nil, false
		}
		area := .5 * ellipse.ctrl1.Cross(ellipse.ctrl2) * (arc.sweep - math.Sin(arc.sweep))
		if !isFinite(area) || area <= exactAreaTol {
			return nil, false
		}
		cells[i] = s.ellipticCap(arc, chord, area)
		arc.begin, arc.end = arc.end, arc.begin
		arc.p0, arc.p1 = arc.p1, arc.p0
		arc.sweep = 2*math.Pi - arc.sweep
	}
	return cells, true
}

// Keep the original arc-first identity even when another secant splits
// only the opposite side of this same chord.
func (s *Sketch) ellipticCap(arc, chord profileInterval, area float64) ProfileCell {
	id := fmt.Sprintf("%s/trim/%x", s.ID, stepID(fmt.Sprintf("%q", []string{arc.name(), chord.name()})))
	return ProfileCell{ID: id, Area: area, parent: -1, intervals: []profileInterval{arc, chord}}
}

// The positive side of the closing chord intersected with the original
// ellipse is exactly the selected cap, including the major-arc case.
func containsEllipticCap(arc exactSeg, p Vec2) (inside, boundary bool) {
	q := arc.ellipseLocal(p)
	r := q.Dot(q) - 1
	side := arc.p0.Sub(arc.p1).Unit().Cross(p.Sub(arc.p1))
	if r > 1e-12 || side < -1e-10 {
		return false, false
	}
	if r >= -1e-12 || side <= 1e-10 {
		return false, true
	}
	return true, false
}

func (c ProfileCell) containsProfilePoint(p Vec2) (inside, boundary bool) {
	if c.section != nil {
		return c.section.contains(p)
	}
	if c.ellipticCap() {
		return containsEllipticCap(c.intervals[0].exactSeg, p)
	}
	for _, e := range c.loop {
		if e.kind == profileEllipticArc {
			return c.inEllipticPartition(e, p)
		}
	}
	if len(c.loop) == 0 {
		return false, false
	}
	w, on := cellWinding(p, c.loop)
	return w > 0, on
}
