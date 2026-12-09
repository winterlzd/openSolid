package cad

import "math"

// textGlyphLoops returns closed 2D outline loops for text entities.
// Full pure-Go stroke/outline glyph generation is implemented in Wave K2.
func textGlyphLoops(text string, pts []Vec2, height, rot float64) [][]Vec2 {
	_ = text
	_ = pts
	_ = height
	_ = rot
	return nil
}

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

	// Outward CCW arcs: arcB goes from bR (-90 deg wrt u) through 0 deg (+u) to bL (+90 deg).
	// arcA goes from aL (+90 deg) through 180 deg (-u) to aR (-90 deg).
	l1 := &Entity{ID: newID("e"), Kind: EntityLine, Pts: []Vec2{aL, bL}, Construction: construction}
	arcB := &Entity{ID: newID("e"), Kind: EntityArc, Pts: []Vec2{b, bR, bL}, Construction: construction}
	l2 := &Entity{ID: newID("e"), Kind: EntityLine, Pts: []Vec2{bR, aR}, Construction: construction}
	arcA := &Entity{ID: newID("e"), Kind: EntityArc, Pts: []Vec2{a, aL, aR}, Construction: construction}
	cl := &Entity{ID: newID("e"), Kind: EntityCenterline, Pts: []Vec2{a, b}, Construction: true}

	ents := []*Entity{l1, arcB, l2, arcA, cl}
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
		{ID: newID("k"), Kind: EqualRadius, Refs: []string{arcA.ID, arcB.ID}, Driving: true},
	}
	return ents, cons
}

// BuildCenterSlot builds a straight slot centered on mid with half-axis endpoint b.
func BuildCenterSlot(newID func(string) string, center, end Vec2, width float64, construction bool) ([]*Entity, []*Constraint) {
	a := center.Scale(2).Sub(end)
	return BuildStraightSlot(newID, a, end, width, construction)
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
	circR := radius
	circ := &Entity{ID: newID("e"), Kind: EntityCircle, Pts: []Vec2{center}, Radius: circR, Construction: true}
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
