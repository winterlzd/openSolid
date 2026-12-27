package cad

import (
	"cmp"
	"slices"
)

// A sketch can contain an unrelated, unsupported family or a singular
// contact. A separating slab proves the two groups cannot share a vertex,
// cross or enclose one another. Never isolate by just testing endpoints or
// by looking at the distance to the current pick.
type boundedProfileEntity struct {
	entity *Entity
	index  int
	lo, hi [2]float64
}

func (s *Sketch) separatedProfileCells(allowDisplay bool) ([]ProfileCell, bool) {
	var boxes []boundedProfileEntity
	for i, e := range s.Entities {
		if e == nil || e.Construction || e.Kind == EntityPoint || e.Kind == EntityCenterline {
			continue
		}
		if len(boxes) >= exactMaxProfileSegs {
			return nil, false
		}
		var ring []exactSeg
		switch e.Kind {
		case EntityEllipse, EntityPartialEllipse:
			if len(e.Pts) == 0 || !(e.Rx > 0 && e.Ry > 0) {
				return nil, false
			}
			ring = ellipseLoop(e).segs // also bounds a partial ellipse
		case EntityParabola, EntityConic:
			spans, err := sketchQuadratics(e)
			if err != nil {
				return nil, false
			}
			// Positive weights guarantee a convex-hull enclosure.
			for _, q := range spans {
				ring = append(ring, exactSeg{p0: q.start, p1: q.control}, exactSeg{p0: q.control, p1: q.end})
			}
		case EntityCenterpointArcSlot:
			if _, err := arcSlotSpan(e); err != nil {
				return nil, false
			}
			d := e.Radius + e.Width/2
			ring = []exactSeg{{p0: e.Pts[0].Sub(V2(d, d)), p1: e.Pts[0].Add(V2(d, d))}}
		case EntitySpline:
			if len(e.Pts) > exactMaxProfileSegs {
				return nil, false
			}
			spans, err := SplineBezierSpans(e.Pts, e.Closed)
			if err != nil {
				return nil, false
			}
			for _, span := range spans {
				ring = append(ring, cubicBezierToExactSeg(span))
			}
		default:
			support, ok := s.newProfileSupport(e)
			if !ok {
				return nil, false
			}
			ring = []exactSeg{support.exactSeg}
		}
		x, y, u, v := exactLoopBounds(ring)
		if !isFinite(x) || !isFinite(y) || !isFinite(u) || !isFinite(v) {
			return nil, false
		}
		boxes = append(boxes, boundedProfileEntity{e, i, [2]float64{x, y}, [2]float64{u, v}})
	}
	if len(boxes) < 2 {
		return nil, false
	}
	groups := [][]boundedProfileEntity{boxes}
	for axis := range 2 {
		var next [][]boundedProfileEntity
		for _, group := range groups {
			slices.SortFunc(group, func(a, b boundedProfileEntity) int { return cmp.Compare(a.lo[axis], b.lo[axis]) })
			start, right := 0, group[0].hi[axis]
			for i, item := range group {
				if item.lo[axis] > right+profileVertexTol {
					next = append(next, group[start:i])
					start = i
				}
				right = max(right, item.hi[axis])
			}
			next = append(next, group[start:])
		}
		groups = next
	}
	if len(groups) < 2 {
		return nil, false
	}
	for _, g := range groups {
		slices.SortFunc(g, func(a, b boundedProfileEntity) int { return a.index - b.index })
	}
	slices.SortFunc(groups, func(a, b []boundedProfileEntity) int { return a[0].index - b[0].index })
	var cells []ProfileCell
	for _, group := range groups {
		part := *s
		part.Entities = make([]*Entity, len(group))
		for i, item := range group {
			part.Entities[i] = item.entity
		}
		c, ok := part.analyticProfileCells()
		if !ok {
			if !allowDisplay {
				return nil, false
			}
			c = part.legacyProfileCells()
		}
		for i := range c {
			if c[i].parent >= 0 {
				c[i].parent += len(cells)
			}
		}
		cells = append(cells, c...)
	}
	return cells, true
}
