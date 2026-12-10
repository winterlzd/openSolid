package cad

import (
	"fmt"
	"math"
)

// BuildCornerRectangle returns 4 lines and 8 constraints (H/V/Coincident) for a corner rectangle.
func BuildCornerRectangle(newID func(string) string, a, b Vec2, construction bool) ([]*Entity, []*Constraint) {
	p1, p2, p3, p4 := a, V2(b.X, a.Y), b, V2(a.X, b.Y)
	return buildConstrainedQuad(newID, p1, p2, p3, p4, true, construction)
}

// BuildCenterRectangle returns 4 lines and 2 construction diagonals + H/V/Coincident constraints.
func BuildCenterRectangle(newID func(string) string, center, corner Vec2, construction bool) ([]*Entity, []*Constraint) {
	dx, dy := corner.X-center.X, corner.Y-center.Y
	p1 := V2(center.X-dx, center.Y-dy)
	p2 := V2(center.X+dx, center.Y-dy)
	p3 := V2(center.X+dx, center.Y+dy)
	p4 := V2(center.X-dx, center.Y+dy)
	ents, cons := buildConstrainedQuad(newID, p1, p2, p3, p4, true, construction)
	d1 := &Entity{ID: newID("e"), Kind: EntityCenterline, Pts: []Vec2{p1, p3}, Construction: true}
	d2 := &Entity{ID: newID("e"), Kind: EntityCenterline, Pts: []Vec2{p2, p4}, Construction: true}
	ents = append(ents, d1, d2)
	cons = append(cons,
		&Constraint{ID: newID("k"), Kind: Coincident, A: PointRef{d1.ID, 0}, B: PointRef{ents[0].ID, 0}, Driving: true},
		&Constraint{ID: newID("k"), Kind: Coincident, A: PointRef{d1.ID, 1}, B: PointRef{ents[2].ID, 0}, Driving: true},
		&Constraint{ID: newID("k"), Kind: Coincident, A: PointRef{d2.ID, 0}, B: PointRef{ents[1].ID, 0}, Driving: true},
		&Constraint{ID: newID("k"), Kind: Coincident, A: PointRef{d2.ID, 1}, B: PointRef{ents[3].ID, 0}, Driving: true},
	)
	return ents, cons
}

// Build3PtRectangle returns a rotated rectangle defined by base edge p1->p2 and height point p3.
func Build3PtRectangle(newID func(string) string, p1, p2, p3 Vec2, construction bool) ([]*Entity, []*Constraint) {
	u := p2.Sub(p1).Unit()
	n := u.Perp()
	h := p3.Sub(p2).Dot(n)
	off := n.Scale(h)
	q3 := p2.Add(off)
	q4 := p1.Add(off)
	return buildConstrainedQuad(newID, p1, p2, q3, q4, false, construction)
}

// BuildParallelogram returns a 4-sided parallelogram from p1, p2, p3 with parallel opposite edges.
func BuildParallelogram(newID func(string) string, p1, p2, p3 Vec2, construction bool) ([]*Entity, []*Constraint) {
	p4 := p1.Add(p3.Sub(p2))
	pts := []Vec2{p1, p2, p3, p4}
	ents := make([]*Entity, 4)
	for i := 0; i < 4; i++ {
		ents[i] = &Entity{ID: newID("e"), Kind: EntityLine, Pts: []Vec2{pts[i], pts[(i+1)%4]}, Construction: construction}
	}
	cons := []*Constraint{
		{ID: newID("k"), Kind: Parallel, Refs: []string{ents[0].ID, ents[2].ID}, Driving: true},
		{ID: newID("k"), Kind: Parallel, Refs: []string{ents[1].ID, ents[3].ID}, Driving: true},
	}
	for i := 0; i < 4; i++ {
		j := (i + 1) % 4
		cons = append(cons, &Constraint{
			ID: newID("k"), Kind: Coincident,
			A: PointRef{ents[i].ID, 1}, B: PointRef{ents[j].ID, 0}, Driving: true,
		})
	}
	return ents, cons
}

func buildConstrainedQuad(newID func(string) string, p1, p2, p3, p4 Vec2, axisAligned, construction bool) ([]*Entity, []*Constraint) {
	pts := []Vec2{p1, p2, p3, p4}
	ents := make([]*Entity, 4)
	for i := 0; i < 4; i++ {
		ents[i] = &Entity{ID: newID("e"), Kind: EntityLine, Pts: []Vec2{pts[i], pts[(i+1)%4]}, Construction: construction}
	}
	var cons []*Constraint
	if axisAligned {
		cons = append(cons,
			&Constraint{ID: newID("k"), Kind: Horizontal, Refs: []string{ents[0].ID}, Driving: true},
			&Constraint{ID: newID("k"), Kind: Vertical, Refs: []string{ents[1].ID}, Driving: true},
			&Constraint{ID: newID("k"), Kind: Horizontal, Refs: []string{ents[2].ID}, Driving: true},
			&Constraint{ID: newID("k"), Kind: Vertical, Refs: []string{ents[3].ID}, Driving: true},
		)
	} else {
		cons = append(cons,
			&Constraint{ID: newID("k"), Kind: Parallel, Refs: []string{ents[0].ID, ents[2].ID}, Driving: true},
			&Constraint{ID: newID("k"), Kind: Parallel, Refs: []string{ents[1].ID, ents[3].ID}, Driving: true},
			&Constraint{ID: newID("k"), Kind: Perpendicular, Refs: []string{ents[0].ID, ents[1].ID}, Driving: true},
		)
	}
	for i := 0; i < 4; i++ {
		j := (i + 1) % 4
		cons = append(cons, &Constraint{
			ID: newID("k"), Kind: Coincident,
			A: PointRef{ents[i].ID, 1}, B: PointRef{ents[j].ID, 0}, Driving: true,
		})
	}
	return ents, cons
}

// BuildStraightSlot builds a properly oriented stadium slot (two parallel lines
// and two outward-bulging CCW semicircular arcs with tangent/coincident/equal relations).
func BuildStraightSlot(newID func(string) string, a, b Vec2, width float64, construction bool) ([]*Entity, []*Constraint) {
	dir := b.Sub(a)
	if dir.Len() < 1e-9 || width <= 0 {
		return nil, nil
	}
	u := dir.Unit()
	nrm := u.Perp().Scale(width / 2)
	aL, aR := a.Add(nrm), a.Sub(nrm)
	bL, bR := b.Add(nrm), b.Sub(nrm)

	l1 := &Entity{ID: newID("e"), Kind: EntityLine, Pts: []Vec2{aL, bL}, Construction: construction}
	arcB := &Entity{ID: newID("e"), Kind: EntityArc, Pts: []Vec2{b, bR, bL}, Construction: construction}
	l2 := &Entity{ID: newID("e"), Kind: EntityLine, Pts: []Vec2{bR, aR}, Construction: construction}
	arcA := &Entity{ID: newID("e"), Kind: EntityArc, Pts: []Vec2{a, aL, aR}, Construction: construction}
	cl := &Entity{ID: newID("e"), Kind: EntityCenterline, Pts: []Vec2{a, b}, Construction: true}

	ents := []*Entity{l1, arcB, l2, arcA, cl}
	// Note: EqualRadius(arcA, arcB) is omitted because Parallel(l1, l2) + all 4 tangents
	// already force both semicircular arcs to share the same radius (19 eqs on 24 vars = 5 DOF).
	cons := []*Constraint{
		{ID: newID("k"), Kind: Coincident, A: PointRef{l1.ID, 1}, B: PointRef{arcB.ID, 2}, Driving: true},
		{ID: newID("k"), Kind: Coincident, A: PointRef{arcB.ID, 1}, B: PointRef{l2.ID, 0}, Driving: true},
		{ID: newID("k"), Kind: Coincident, A: PointRef{l2.ID, 1}, B: PointRef{arcA.ID, 2}, Driving: true},
		{ID: newID("k"), Kind: Coincident, A: PointRef{arcA.ID, 1}, B: PointRef{l1.ID, 0}, Driving: true},
		{ID: newID("k"), Kind: Coincident, A: PointRef{cl.ID, 0}, B: PointRef{arcA.ID, 0}, Driving: true},
		{ID: newID("k"), Kind: Coincident, A: PointRef{cl.ID, 1}, B: PointRef{arcB.ID, 0}, Driving: true},
		{ID: newID("k"), Kind: Tangent, Refs: []string{l1.ID, arcB.ID}, Driving: true},
		{ID: newID("k"), Kind: Tangent, Refs: []string{l2.ID, arcB.ID}, Driving: true},
		{ID: newID("k"), Kind: Tangent, Refs: []string{l1.ID, arcA.ID}, Driving: true},
		{ID: newID("k"), Kind: Tangent, Refs: []string{l2.ID, arcA.ID}, Driving: true},
		{ID: newID("k"), Kind: Parallel, Refs: []string{l1.ID, l2.ID}, Driving: true},
	}
	return ents, cons
}

// BuildCenterSlot builds a straight slot centered on mid with half-axis endpoint b.
func BuildCenterSlot(newID func(string) string, center, end Vec2, width float64, construction bool) ([]*Entity, []*Constraint) {
	a := center.Scale(2).Sub(end)
	return BuildStraightSlot(newID, a, end, width, construction)
}

// BuildArcSlot builds a curved slot centered at center with start/end spine points and slot width.
func BuildArcSlot(newID func(string) string, center, startPt, endPt Vec2, width float64, cw, construction bool) ([]*Entity, []*Constraint) {
	r := startPt.Dist(center)
	if r <= width/2+1e-6 || width <= 0 {
		return nil, nil
	}
	hw := width / 2
	uStart := startPt.Sub(center).Unit()
	uEnd := endPt.Sub(center).Unit()
	endOnArc := center.Add(uEnd.Scale(r))

	outStart := center.Add(uStart.Scale(r + hw))
	outEnd := center.Add(uEnd.Scale(r + hw))
	inStart := center.Add(uStart.Scale(r - hw))
	inEnd := center.Add(uEnd.Scale(r - hw))

	outerArc := &Entity{ID: newID("e"), Kind: EntityArc, Pts: []Vec2{center, outStart, outEnd}, CW: cw, Construction: construction}
	innerArc := &Entity{ID: newID("e"), Kind: EntityArc, Pts: []Vec2{center, inEnd, inStart}, CW: !cw, Construction: construction}
	capEnd := &Entity{ID: newID("e"), Kind: EntityArc, Pts: []Vec2{endOnArc, outEnd, inEnd}, CW: cw, Construction: construction}
	capStart := &Entity{ID: newID("e"), Kind: EntityArc, Pts: []Vec2{startPt, inStart, outStart}, CW: cw, Construction: construction}
	spine := &Entity{ID: newID("e"), Kind: EntityArc, Pts: []Vec2{center, startPt, endOnArc}, CW: cw, Construction: true}

	ents := []*Entity{outerArc, capEnd, innerArc, capStart, spine}
	// 4 corner coincidences + concentricity already fix each cap's radius to (R_out - R_in)/2 to first order.
	cons := []*Constraint{
		{ID: newID("k"), Kind: Concentric, Refs: []string{outerArc.ID, innerArc.ID}, Driving: true},
		{ID: newID("k"), Kind: Concentric, Refs: []string{outerArc.ID, spine.ID}, Driving: true},
		{ID: newID("k"), Kind: Coincident, A: PointRef{outerArc.ID, 1}, B: PointRef{capStart.ID, 2}, Driving: true},
		{ID: newID("k"), Kind: Coincident, A: PointRef{capStart.ID, 1}, B: PointRef{innerArc.ID, 2}, Driving: true},
		{ID: newID("k"), Kind: Coincident, A: PointRef{innerArc.ID, 1}, B: PointRef{capEnd.ID, 2}, Driving: true},
		{ID: newID("k"), Kind: Coincident, A: PointRef{capEnd.ID, 1}, B: PointRef{outerArc.ID, 2}, Driving: true},
	}
	return ents, cons
}

// BuildPolygon builds a constrained regular polygon (3..40 sides) with construction circle.
func BuildPolygon(newID func(string) string, center Vec2, radius float64, sides int, inscribed, construction bool) ([]*Entity, []*Constraint) {
	if sides < 3 || sides > 40 || radius <= 0 {
		return nil, nil
	}
	r := radius
	if !inscribed {
		r = radius / math.Cos(math.Pi/float64(sides))
	}
	ents := make([]*Entity, 0, sides+1)
	var lines []*Entity
	for i := 0; i < sides; i++ {
		a0 := 2 * math.Pi * float64(i) / float64(sides)
		a1 := 2 * math.Pi * float64((i+1)%sides) / float64(sides)
		p0 := center.Add(V2(r*math.Cos(a0), r*math.Sin(a0)))
		p1 := center.Add(V2(r*math.Cos(a1), r*math.Sin(a1)))
		l := &Entity{ID: newID("e"), Kind: EntityLine, Pts: []Vec2{p0, p1}, Construction: construction}
		ents = append(ents, l)
		lines = append(lines, l)
	}
	circ := &Entity{ID: newID("e"), Kind: EntityCircle, Pts: []Vec2{center}, Radius: radius, Construction: true}
	ents = append(ents, circ)

	var cons []*Constraint
	for i := 0; i < sides; i++ {
		j := (i + 1) % sides
		cons = append(cons, &Constraint{
			ID: newID("k"), Kind: Coincident,
			A: PointRef{lines[i].ID, 1}, B: PointRef{lines[j].ID, 0}, Driving: true,
		})
		if i > 0 {
			cons = append(cons, &Constraint{
				ID: newID("k"), Kind: Equal, Refs: []string{lines[0].ID, lines[i].ID}, Driving: true,
			})
		}
		if inscribed {
			cons = append(cons, &Constraint{
				ID: newID("k"), Kind: PointOnCircle, A: PointRef{lines[i].ID, 0}, Refs: []string{circ.ID}, Driving: true,
			})
		} else {
			cons = append(cons, &Constraint{
				ID: newID("k"), Kind: Tangent, Refs: []string{lines[i].ID, circ.ID}, Driving: true,
			})
		}
	}
	return ents, cons
}

// ToggleConstruction flips the Construction flag on the given entity IDs.
func ToggleConstruction(s *Sketch, ids []string) int {
	if s == nil {
		return 0
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	n := 0
	for _, e := range s.Entities {
		if set[e.ID] {
			e.Construction = !e.Construction
			n++
		}
	}
	return n
}

// PowerTrim trims segments crossed by a pointer trail back to their nearest
// intersections with other entities in s (deleting uncut entities if solitary).
func PowerTrim(s *Sketch, trail []Vec2, newID func(string) string) int {
	if s == nil || len(trail) < 2 {
		return 0
	}
	trimmed := 0
	for ti := 0; ti+1 < len(trail); ti++ {
		a, b := trail[ti], trail[ti+1]
		if a.Dist(b) < 1e-6 {
			continue
		}
		// Find closest entity intersected by segment (a, b).
		hitIdx := -1
		var hitPt Vec2
		bestU := math.Inf(1)
		for i, e := range s.Entities {
			if e.Kind == EntityPoint {
				continue
			}
			pts, ok := entitySegmentIntersections(e, a, b)
			if !ok {
				continue
			}
			for _, p := range pts {
				u := p.Sub(a).Dot(b.Sub(a)) / math.Max(b.Sub(a).Dot(b.Sub(a)), 1e-12)
				if u >= -1e-4 && u <= 1+1e-4 && u < bestU {
					bestU = u
					hitIdx = i
					hitPt = p
				}
			}
		}
		if hitIdx >= 0 {
			if trimEntityAtPoint(s, s.Entities[hitIdx], hitPt, newID) {
				trimmed++
			}
		}
	}
	return trimmed
}

// TrimEntityAt trims the portion of entityID near clickPt back to intersections.
func TrimEntityAt(s *Sketch, entityID string, clickPt Vec2, newID func(string) string) bool {
	if s == nil {
		return false
	}
	e := s.Entity(entityID)
	if e == nil {
		return false
	}
	return trimEntityAtPoint(s, e, clickPt, newID)
}

func trimEntityAtPoint(s *Sketch, e *Entity, hitPt Vec2, newID func(string) string) bool {
	switch e.Kind {
	case EntityLine, EntityCenterline:
		if len(e.Pts) < 2 {
			return false
		}
		p0, p1 := e.Pts[0], e.Pts[1]
		d := p1.Sub(p0)
		l2 := d.Dot(d)
		if l2 < 1e-12 {
			return false
		}
		tHit := hitPt.Sub(p0).Dot(d) / l2
		ts := []float64{0, 1}
		for _, other := range s.Entities {
			if other.ID == e.ID || other.Kind == EntityPoint {
				continue
			}
			ixs, ok := entitySegmentIntersections(other, p0, p1)
			if !ok {
				continue
			}
			for _, ix := range ixs {
				t := ix.Sub(p0).Dot(d) / l2
				if t > 1e-4 && t < 1-1e-4 {
					ts = append(ts, t)
				}
			}
		}
		ts = sortFloatsUnique(ts, 1e-4)
		if len(ts) <= 2 {
			s.RemoveEntity(e.ID)
			return true
		}
		// Find interval [ts[k], ts[k+1]] containing tHit.
		k := 0
		for i := 0; i+1 < len(ts); i++ {
			if tHit >= ts[i]-1e-4 && tHit <= ts[i+1]+1e-4 {
				k = i
				break
			}
		}
		tL, tR := ts[k], ts[k+1]
		if k == 0 {
			// Trim from start up to tR.
			e.Pts[0] = p0.Add(d.Scale(tR))
			return true
		}
		if k == len(ts)-2 {
			// Trim from tL to end.
			e.Pts[1] = p0.Add(d.Scale(tL))
			return true
		}
		// Middle cut: shorten e to [0..tL] and spawn new line [tR..1].
		e.Pts[1] = p0.Add(d.Scale(tL))
		rem := &Entity{
			ID:           newID("e"),
			Kind:         e.Kind,
			Pts:          []Vec2{p0.Add(d.Scale(tR)), p1},
			Construction: e.Construction,
		}
		s.Entities = append(s.Entities, rem)
		return true

	case EntityCircle:
		if len(e.Pts) < 1 || e.Radius <= 0 {
			return false
		}
		c, r := e.Pts[0], e.Radius
		var angs []float64
		for _, other := range s.Entities {
			if other.ID == e.ID || other.Kind == EntityPoint {
				continue
			}
			for _, ix := range entityCircleIntersections(other, c, r) {
				a := ix.Sub(c).Angle()
				if a < 0 {
					a += 2 * math.Pi
				}
				angs = append(angs, a)
			}
		}
		angs = sortFloatsUnique(angs, 1e-4)
		if len(angs) < 2 {
			s.RemoveEntity(e.ID)
			return true
		}
		aHit := hitPt.Sub(c).Angle()
		if aHit < 0 {
			aHit += 2 * math.Pi
		}
		// Find sector wrapping aHit.
		n := len(angs)
		hitSeg := n - 1
		for i := 0; i < n-1; i++ {
			if aHit >= angs[i] && aHit <= angs[i+1] {
				hitSeg = i
				break
			}
		}
		aStart := angs[(hitSeg+1)%n]
		aEnd := angs[hitSeg]
		// Convert circle into remaining CCW arc from aStart to aEnd.
		e.Kind = EntityArc
		e.Pts = []Vec2{
			c,
			c.Add(V2(math.Cos(aStart), math.Sin(aStart)).Scale(r)),
			c.Add(V2(math.Cos(aEnd), math.Sin(aEnd)).Scale(r)),
		}
		e.Radius = 0
		e.CW = false
		return true

	case EntityArc:
		if len(e.Pts) < 3 {
			return false
		}
		c, r := e.Pts[0], e.RadiusAt()
		sAng, eAng := e.ArcAngles()
		if e.CW {
			sAng, eAng = eAng, sAng
		}
		// Normalize angles relative to sAng in [0, span].
		span := eAng - sAng
		for span <= 0 {
			span += 2 * math.Pi
		}
		relAngle := func(a float64) float64 {
			d := math.Mod(a-sAng, 2*math.Pi)
			if d < 0 {
				d += 2 * math.Pi
			}
			return d
		}
		ts := []float64{0, span}
		for _, other := range s.Entities {
			if other.ID == e.ID || other.Kind == EntityPoint {
				continue
			}
			for _, ix := range entityCircleIntersections(other, c, r) {
				ra := relAngle(ix.Sub(c).Angle())
				if ra > 1e-4 && ra < span-1e-4 {
					ts = append(ts, ra)
				}
			}
		}
		ts = sortFloatsUnique(ts, 1e-4)
		if len(ts) <= 2 {
			s.RemoveEntity(e.ID)
			return true
		}
		tHit := relAngle(hitPt.Sub(c).Angle())
		k := 0
		for i := 0; i+1 < len(ts); i++ {
			if tHit >= ts[i]-1e-4 && tHit <= ts[i+1]+1e-4 {
				k = i
				break
			}
		}
		aNewStart := sAng + ts[k+1]
		aNewEnd := sAng + ts[k]
		if k == 0 {
			p := c.Add(V2(math.Cos(aNewStart), math.Sin(aNewStart)).Scale(r))
			if e.CW {
				e.Pts[2] = p
			} else {
				e.Pts[1] = p
			}
			return true
		}
		if k == len(ts)-2 {
			p := c.Add(V2(math.Cos(aNewEnd), math.Sin(aNewEnd)).Scale(r))
			if e.CW {
				e.Pts[1] = p
			} else {
				e.Pts[2] = p
			}
			return true
		}
		// Split arc into two arcs.
		pL := c.Add(V2(math.Cos(sAng+ts[k]), math.Sin(sAng+ts[k])).Scale(r))
		pR := c.Add(V2(math.Cos(sAng+ts[k+1]), math.Sin(sAng+ts[k+1])).Scale(r))
		origEnd := e.Pts[2]
		if e.CW {
			origEnd = e.Pts[1]
			e.Pts[1] = pL
			s.Entities = append(s.Entities, &Entity{
				ID: newID("e"), Kind: EntityArc, Pts: []Vec2{c, origEnd, pR}, CW: true, Construction: e.Construction,
			})
		} else {
			e.Pts[2] = pL
			s.Entities = append(s.Entities, &Entity{
				ID: newID("e"), Kind: EntityArc, Pts: []Vec2{c, pR, origEnd}, CW: false, Construction: e.Construction,
			})
		}
		return true
	}
	return false
}

// TrimCorner trims or extends two intersecting lines to meet at their intersection corner.
func TrimCorner(s *Sketch, idA string, keepA Vec2, idB string, keepB Vec2) error {
	ea, eb := s.Entity(idA), s.Entity(idB)
	if ea == nil || eb == nil || len(ea.Pts) < 2 || len(eb.Pts) < 2 {
		return fmt.Errorf("拐角裁剪需要两条有效直线")
	}
	ix, ok := lineLineIntersectionUnbounded(ea.Pts[0], ea.Pts[1], eb.Pts[0], eb.Pts[1])
	if !ok {
		return fmt.Errorf("两条直线平行，无交点")
	}
	trimEndToward := func(e *Entity, keep Vec2) {
		if e.Pts[0].Dist(keep) < e.Pts[1].Dist(keep) {
			e.Pts[1] = ix
		} else {
			e.Pts[0] = ix
		}
	}
	trimEndToward(ea, keepA)
	trimEndToward(eb, keepB)
	return nil
}

// ExtendEntity extends a line from endIdx (0 or 1) to the nearest entity intersection.
func ExtendEntity(s *Sketch, id string, endIdx int) error {
	e := s.Entity(id)
	if e == nil || (e.Kind != EntityLine && e.Kind != EntityCenterline) || len(e.Pts) < 2 {
		return fmt.Errorf("延伸只支持直线实体")
	}
	if endIdx != 0 {
		endIdx = 1
	}
	otherIdx := 1 - endIdx
	origin := e.Pts[endIdx]
	dir := origin.Sub(e.Pts[otherIdx]).Unit()
	if dir.Len() < 0.5 {
		return fmt.Errorf("直线长度为 0")
	}
	far := origin.Add(dir.Scale(1e4))
	bestD := math.Inf(1)
	var bestPt Vec2
	found := false
	for _, other := range s.Entities {
		if other.ID == e.ID || other.Kind == EntityPoint {
			continue
		}
		ixs, ok := entitySegmentIntersections(other, origin, far)
		if !ok {
			continue
		}
		for _, p := range ixs {
			d := p.Dist(origin)
			if d > 1e-4 && d < bestD {
				bestD = d
				bestPt = p
				found = true
			}
		}
	}
	if !found {
		return fmt.Errorf("延伸方向上找不到相交实体")
	}
	e.Pts[endIdx] = bestPt
	return nil
}

// OffsetSketch creates offset copies of the given entities by distance (supports
// bidirectional, capEnds, and construction options).
func OffsetSketch(s *Sketch, entityIDs []string, dist float64, bidirectional, capEnds, makeConstruction bool, newID func(string) string) ([]string, error) {
	if s == nil || dist == 0 {
		return nil, fmt.Errorf("等距距离不能为 0")
	}
	var created []string
	offsetOnce := func(d float64) {
		for _, id := range entityIDs {
			e := s.Entity(id)
			if e == nil {
				continue
			}
			switch e.Kind {
			case EntityCircle:
				nr := e.Radius + d
				if nr <= 1e-4 {
					continue
				}
				ne := &Entity{ID: newID("e"), Kind: EntityCircle, Pts: []Vec2{e.Pts[0]}, Radius: nr, Construction: makeConstruction}
				s.Entities = append(s.Entities, ne)
				s.Constraints = append(s.Constraints, &Constraint{ID: newID("k"), Kind: Concentric, Refs: []string{e.ID, ne.ID}, Driving: true})
				created = append(created, ne.ID)
			case EntityArc:
				r := e.RadiusAt()
				nr := r + d
				if nr <= 1e-4 {
					continue
				}
				scale := nr / r
				p1 := e.Pts[0].Add(e.Pts[1].Sub(e.Pts[0]).Scale(scale))
				p2 := e.Pts[0].Add(e.Pts[2].Sub(e.Pts[0]).Scale(scale))
				ne := &Entity{ID: newID("e"), Kind: EntityArc, Pts: []Vec2{e.Pts[0], p1, p2}, CW: e.CW, Construction: makeConstruction}
				s.Entities = append(s.Entities, ne)
				s.Constraints = append(s.Constraints, &Constraint{ID: newID("k"), Kind: Concentric, Refs: []string{e.ID, ne.ID}, Driving: true})
				created = append(created, ne.ID)
			case EntityLine, EntityCenterline:
				if len(e.Pts) < 2 {
					continue
				}
				n := e.Pts[1].Sub(e.Pts[0]).Unit().Perp().Scale(d)
				ne := &Entity{ID: newID("e"), Kind: EntityLine, Pts: []Vec2{e.Pts[0].Add(n), e.Pts[1].Add(n)}, Construction: makeConstruction}
				s.Entities = append(s.Entities, ne)
				s.Constraints = append(s.Constraints, &Constraint{ID: newID("k"), Kind: Parallel, Refs: []string{e.ID, ne.ID}, Driving: true})
				created = append(created, ne.ID)
				if capEnds && !bidirectional {
					c1 := &Entity{ID: newID("e"), Kind: EntityLine, Pts: []Vec2{e.Pts[0], ne.Pts[0]}, Construction: makeConstruction}
					c2 := &Entity{ID: newID("e"), Kind: EntityLine, Pts: []Vec2{e.Pts[1], ne.Pts[1]}, Construction: makeConstruction}
					s.Entities = append(s.Entities, c1, c2)
					created = append(created, c1.ID, c2.ID)
				}
			}
		}
	}
	offsetOnce(dist)
	if bidirectional {
		offsetOnce(-dist)
	}
	if len(created) == 0 {
		return nil, fmt.Errorf("没有可等距的草图实体")
	}
	return created, nil
}

// ConvertEntities projects 3D body edges (or boundary edges of faces) onto s.Plane.
func ConvertEntities(s *Sketch, body *Mesh, edges []EdgeRef, faces []FaceRef, newID func(string) string) ([]string, error) {
	if s == nil {
		return nil, fmt.Errorf("缺少目标草图")
	}
	var created []string
	addLine := func(a3, b3 Vec3) {
		a2, b2 := s.Plane.ToLocal(a3), s.Plane.ToLocal(b3)
		if a2.Dist(b2) < 1e-4 {
			return
		}
		ne := &Entity{ID: newID("e"), Kind: EntityLine, Pts: []Vec2{a2, b2}}
		s.Entities = append(s.Entities, ne)
		s.Constraints = append(s.Constraints, &Constraint{ID: newID("k"), Kind: Fixed, Refs: []string{ne.ID}, Driving: true})
		created = append(created, ne.ID)
	}

	if body != nil {
		tess := body.BuildTessellation("conv")
		// Match EdgeGroups if edges provided, or EdgeGroups bounding selected faces.
		for _, er := range edges {
			if er.TopoID != "" {
				matched := false
				for _, eg := range tess.EdgeGroups {
					if eg.ID == er.TopoID {
						matched = true
						if eg.CurveKind == "circle" {
							c2 := s.Plane.ToLocal(eg.Center)
							if math.Abs(eg.Normal.Dot(s.Plane.Normal())) > 0.99 {
								ne := &Entity{ID: newID("e"), Kind: EntityCircle, Pts: []Vec2{c2}, Radius: eg.Radius}
								s.Entities = append(s.Entities, ne)
								created = append(created, ne.ID)
								break
							}
						}
						for i := 0; i+1 < len(eg.Points); i++ {
							addLine(eg.Points[i], eg.Points[i+1])
						}
						break
					}
				}
				if matched {
					continue
				}
			}
			addLine(er.A, er.B)
		}
		for _, fr := range faces {
			for _, eg := range tess.EdgeGroups {
				if eg.FaceIDs[0] == fr.TopoID || eg.FaceIDs[1] == fr.TopoID {
					for i := 0; i+1 < len(eg.Points); i++ {
						addLine(eg.Points[i], eg.Points[i+1])
					}
				}
			}
		}
	} else {
		for _, er := range edges {
			addLine(er.A, er.B)
		}
	}
	if len(created) == 0 {
		return nil, fmt.Errorf("未找到可转换投影的边线或面")
	}
	return created, nil
}

// MirrorSketchEntities mirrors entities across axisID (adding Symmetric constraints when copy is true).
func MirrorSketchEntities(s *Sketch, entityIDs []string, axisID string, copy bool, newID func(string) string) ([]string, error) {
	ax := s.Entity(axisID)
	if ax == nil || len(ax.Pts) < 2 {
		return nil, fmt.Errorf("镜像需要选择一条中心线或直线作为对称轴")
	}
	p0 := ax.Pts[0]
	u := ax.Pts[1].Sub(p0).Unit()
	if u.Len() < 0.5 {
		return nil, fmt.Errorf("对称轴长度为 0")
	}
	reflect := func(p Vec2) Vec2 {
		d := p.Sub(p0)
		proj := p0.Add(u.Scale(d.Dot(u)))
		return proj.Scale(2).Sub(p)
	}

	var created []string
	for _, id := range entityIDs {
		if id == axisID {
			continue
		}
		e := s.Entity(id)
		if e == nil {
			continue
		}
		var target *Entity
		if copy {
			target = e.Clone()
			target.ID = newID("e")
		} else {
			target = e
		}
		for i, p := range target.Pts {
			target.Pts[i] = reflect(p)
		}
		if target.Kind == EntityArc {
			target.CW = !target.CW
		}
		if target.Kind == EntityEllipse {
			angAx := u.Angle()
			target.Rotation = 2*angAx - target.Rotation
		}
		if copy {
			s.Entities = append(s.Entities, target)
			if target.Kind == EntityLine || target.Kind == EntityCircle || target.Kind == EntityArc || target.Kind == EntityPoint {
				s.Constraints = append(s.Constraints, &Constraint{
					ID: newID("k"), Kind: Symmetric, Refs: []string{e.ID, target.ID, axisID}, Driving: true,
				})
			}
		}
		created = append(created, target.ID)
	}
	if len(created) == 0 {
		return nil, fmt.Errorf("没有可镜像的草图实体")
	}
	return created, nil
}

// LinearSketchPattern duplicates entityIDs along 1 or 2 directions in the sketch plane.
func LinearSketchPattern(s *Sketch, entityIDs []string, dir1 Vec2, count1 int, spacing1 float64, dir2 Vec2, count2 int, spacing2 float64, newID func(string) string) ([]string, error) {
	if count1 < 1 {
		count1 = 1
	}
	if count2 < 1 {
		count2 = 1
	}
	if count1*count2 < 2 {
		return nil, fmt.Errorf("阵列总实例数至少为 2")
	}
	u1 := dir1.Unit()
	if u1.Len() < 0.5 {
		u1 = V2(1, 0)
	}
	u2 := dir2.Unit()
	if u2.Len() < 0.5 {
		u2 = V2(0, 1)
	}
	var created []string
	for i := 0; i < count1; i++ {
		for j := 0; j < count2; j++ {
			if i == 0 && j == 0 {
				continue
			}
			delta := u1.Scale(float64(i) * spacing1).Add(u2.Scale(float64(j) * spacing2))
			for _, id := range entityIDs {
				e := s.Entity(id)
				if e == nil {
					continue
				}
				ne := e.Clone()
				ne.ID = newID("e")
				for k := range ne.Pts {
					ne.Pts[k] = ne.Pts[k].Add(delta)
				}
				s.Entities = append(s.Entities, ne)
				created = append(created, ne.ID)
			}
		}
	}
	return created, nil
}

// CircularSketchPattern duplicates entityIDs around center by angleDeg.
func CircularSketchPattern(s *Sketch, entityIDs []string, center Vec2, count int, angleDeg float64, newID func(string) string) ([]string, error) {
	if count < 2 {
		return nil, fmt.Errorf("圆周阵列数量至少为 2")
	}
	if angleDeg <= 0 || angleDeg > 360 {
		angleDeg = 360
	}
	step := angleDeg * math.Pi / 180 / float64(count)
	if angleDeg < 359.99 {
		step = angleDeg * math.Pi / 180 / float64(count-1)
	}
	var created []string
	for i := 1; i < count; i++ {
		ang := step * float64(i)
		for _, id := range entityIDs {
			e := s.Entity(id)
			if e == nil {
				continue
			}
			ne := e.Clone()
			ne.ID = newID("e")
			for k := range ne.Pts {
				ne.Pts[k] = center.Add(ne.Pts[k].Sub(center).Rotate(ang))
			}
			if ne.Kind == EntityEllipse {
				ne.Rotation += ang
			}
			s.Entities = append(s.Entities, ne)
			created = append(created, ne.ID)
		}
	}
	return created, nil
}

// SketchFillet rounds the corner between two intersecting lines idA and idB with radius r.
func SketchFillet(s *Sketch, idA, idB string, r float64, newID func(string) string) (string, error) {
	if r <= 0 {
		return "", fmt.Errorf("草图圆角半径必须大于 0")
	}
	ea, eb := s.Entity(idA), s.Entity(idB)
	if ea == nil || eb == nil || len(ea.Pts) < 2 || len(eb.Pts) < 2 {
		return "", fmt.Errorf("草图圆角需要两条直线")
	}
	corner, ok := lineLineIntersectionUnbounded(ea.Pts[0], ea.Pts[1], eb.Pts[0], eb.Pts[1])
	if !ok {
		return "", fmt.Errorf("两条直线平行，无法倒圆角")
	}
	farPoint := func(e *Entity) (far Vec2, endAtCorner int) {
		if e.Pts[0].Dist(corner) < e.Pts[1].Dist(corner) {
			return e.Pts[1], 0
		}
		return e.Pts[0], 1
	}
	farA, idxA := farPoint(ea)
	farB, idxB := farPoint(eb)
	uA := farA.Sub(corner).Unit()
	uB := farB.Sub(corner).Unit()
	dot := math.Max(-0.999999, math.Min(0.999999, uA.Dot(uB)))
	alpha := math.Acos(dot) / 2
	if alpha < 1e-4 || alpha > math.Pi/2-1e-4 {
		return "", fmt.Errorf("两直线夹角过大或过小，无法创建圆角")
	}
	dist := r / math.Tan(alpha)
	if dist >= farA.Dist(corner)-1e-4 || dist >= farB.Dist(corner)-1e-4 {
		return "", fmt.Errorf("圆角半径过大，超出直线长度")
	}
	tA := corner.Add(uA.Scale(dist))
	tB := corner.Add(uB.Scale(dist))
	bis := uA.Add(uB).Unit()
	arcCenter := corner.Add(bis.Scale(r / math.Sin(alpha)))

	// Trim lines back to tA and tB.
	ea.Pts[idxA] = tA
	eb.Pts[idxB] = tB

	// Determine shortest-arc orientation from tA to tB around arcCenter.
	cw := tA.Sub(arcCenter).Cross(tB.Sub(arcCenter)) < 0
	arc := &Entity{
		ID: newID("e"), Kind: EntityArc,
		Pts: []Vec2{arcCenter, tA, tB}, CW: cw,
	}
	s.Entities = append(s.Entities, arc)
	s.Constraints = append(s.Constraints,
		&Constraint{ID: newID("k"), Kind: Coincident, A: PointRef{ea.ID, idxA}, B: PointRef{arc.ID, 1}, Driving: true},
		&Constraint{ID: newID("k"), Kind: Coincident, A: PointRef{eb.ID, idxB}, B: PointRef{arc.ID, 2}, Driving: true},
		&Constraint{ID: newID("k"), Kind: Tangent, Refs: []string{ea.ID, arc.ID}, Driving: true},
		&Constraint{ID: newID("k"), Kind: Tangent, Refs: []string{eb.ID, arc.ID}, Driving: true},
		&Constraint{ID: newID("d"), Kind: Radius, Refs: []string{arc.ID}, Value: r, Driving: true},
	)
	return arc.ID, nil
}

// SketchChamfer chamfers the corner between two lines idA and idB by distances d1, d2.
func SketchChamfer(s *Sketch, idA, idB string, d1, d2 float64, newID func(string) string) (string, error) {
	if d1 <= 0 || d2 <= 0 {
		return "", fmt.Errorf("草图倒角距离必须大于 0")
	}
	ea, eb := s.Entity(idA), s.Entity(idB)
	if ea == nil || eb == nil || len(ea.Pts) < 2 || len(eb.Pts) < 2 {
		return "", fmt.Errorf("草图倒角需要两条直线")
	}
	corner, ok := lineLineIntersectionUnbounded(ea.Pts[0], ea.Pts[1], eb.Pts[0], eb.Pts[1])
	if !ok {
		return "", fmt.Errorf("两条直线平行，无法倒角")
	}
	farPoint := func(e *Entity) (far Vec2, endAtCorner int) {
		if e.Pts[0].Dist(corner) < e.Pts[1].Dist(corner) {
			return e.Pts[1], 0
		}
		return e.Pts[0], 1
	}
	farA, idxA := farPoint(ea)
	farB, idxB := farPoint(eb)
	if d1 >= farA.Dist(corner)-1e-4 || d2 >= farB.Dist(corner)-1e-4 {
		return "", fmt.Errorf("倒角距离超出直线长度")
	}
	tA := corner.Add(farA.Sub(corner).Unit().Scale(d1))
	tB := corner.Add(farB.Sub(corner).Unit().Scale(d2))
	ea.Pts[idxA] = tA
	eb.Pts[idxB] = tB
	cham := &Entity{ID: newID("e"), Kind: EntityLine, Pts: []Vec2{tA, tB}}
	s.Entities = append(s.Entities, cham)
	s.Constraints = append(s.Constraints,
		&Constraint{ID: newID("k"), Kind: Coincident, A: PointRef{ea.ID, idxA}, B: PointRef{cham.ID, 0}, Driving: true},
		&Constraint{ID: newID("k"), Kind: Coincident, A: PointRef{eb.ID, idxB}, B: PointRef{cham.ID, 1}, Driving: true},
	)
	return cham.ID, nil
}

// --- 2D intersection helpers for Trim / Extend / Fillet ---

func lineLineIntersectionUnbounded(a, b, c, d Vec2) (Vec2, bool) {
	r := b.Sub(a)
	s := d.Sub(c)
	denom := r.Cross(s)
	if math.Abs(denom) < 1e-10 {
		return Vec2{}, false
	}
	t := c.Sub(a).Cross(s) / denom
	return a.Add(r.Scale(t)), true
}

func entitySegmentIntersections(e *Entity, a, b Vec2) ([]Vec2, bool) {
	pl := e.Polyline()
	if len(pl) < 2 {
		return nil, false
	}
	if e.Kind == EntityCircle || e.Kind == EntityEllipse {
		pl = append(append([]Vec2{}, pl...), pl[0])
	}
	var out []Vec2
	ab := b.Sub(a)
	for i := 0; i+1 < len(pl); i++ {
		c, d := pl[i], pl[i+1]
		cd := d.Sub(c)
		denom := ab.Cross(cd)
		if math.Abs(denom) < 1e-12 {
			continue
		}
		ca := c.Sub(a)
		t := ca.Cross(cd) / denom
		u := ca.Cross(ab) / denom
		if t >= -1e-4 && t <= 1+1e-4 && u >= -1e-4 && u <= 1+1e-4 {
			out = append(out, a.Add(ab.Scale(t)))
		}
	}
	return out, len(out) > 0
}

func entityCircleIntersections(e *Entity, center Vec2, radius float64) []Vec2 {
	switch e.Kind {
	case EntityLine, EntityCenterline:
		if len(e.Pts) < 2 {
			return nil
		}
		return segmentCircleIntersections(e.Pts[0], e.Pts[1], center, radius)
	case EntityCircle:
		return circleCircleIntersections(center, radius, e.Pts[0], e.Radius)
	case EntityArc:
		cands := circleCircleIntersections(center, radius, e.Pts[0], e.RadiusAt())
		var out []Vec2
		for _, p := range cands {
			if pointOnArc(p, e) {
				out = append(out, p)
			}
		}
		return out
	default:
		pl := e.Polyline()
		var out []Vec2
		for i := 0; i+1 < len(pl); i++ {
			out = append(out, segmentCircleIntersections(pl[i], pl[i+1], center, radius)...)
		}
		return out
	}
}

func segmentCircleIntersections(a, b, c Vec2, r float64) []Vec2 {
	d := b.Sub(a)
	f := a.Sub(c)
	A := d.Dot(d)
	if A < 1e-12 {
		return nil
	}
	B := 2 * f.Dot(d)
	C := f.Dot(f) - r*r
	disc := B*B - 4*A*C
	if disc < -1e-9 {
		return nil
	}
	if disc < 0 {
		disc = 0
	}
	sq := math.Sqrt(disc)
	var out []Vec2
	for _, t := range []float64{(-B - sq) / (2 * A), (-B + sq) / (2 * A)} {
		if t >= -1e-4 && t <= 1+1e-4 {
			out = append(out, a.Add(d.Scale(t)))
		}
	}
	return out
}

func circleCircleIntersections(c0 Vec2, r0 float64, c1 Vec2, r1 float64) []Vec2 {
	d := c0.Dist(c1)
	if d < 1e-9 || d > r0+r1+1e-5 || d < math.Abs(r0-r1)-1e-5 {
		return nil
	}
	a := (r0*r0 - r1*r1 + d*d) / (2 * d)
	h2 := r0*r0 - a*a
	if h2 < 0 {
		h2 = 0
	}
	h := math.Sqrt(h2)
	u := c1.Sub(c0).Scale(1 / d)
	p := c0.Add(u.Scale(a))
	perp := u.Perp().Scale(h)
	if h < 1e-6 {
		return []Vec2{p}
	}
	return []Vec2{p.Add(perp), p.Sub(perp)}
}

func pointOnArc(p Vec2, e *Entity) bool {
	sAng, eAng := e.ArcAngles()
	a := p.Sub(e.Pts[0]).Angle()
	if e.CW {
		for a > sAng+1e-4 {
			a -= 2 * math.Pi
		}
		return a >= eAng-1e-4 && a <= sAng+1e-4
	}
	for a < sAng-1e-4 {
		a += 2 * math.Pi
	}
	return a >= sAng-1e-4 && a <= eAng+1e-4
}

func sortFloatsUnique(vals []float64, tol float64) []float64 {
	if len(vals) <= 1 {
		return vals
	}
	for i := 1; i < len(vals); i++ {
		v := vals[i]
		j := i - 1
		for j >= 0 && vals[j] > v {
			vals[j+1] = vals[j]
			j--
		}
		vals[j+1] = v
	}
	w := 0
	for i, v := range vals {
		if i == 0 || v-vals[w-1] > tol {
			vals[w] = v
			w++
		}
	}
	return vals[:w]
}
