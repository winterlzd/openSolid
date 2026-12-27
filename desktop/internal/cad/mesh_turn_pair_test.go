package cad

import (
	"math"
	"testing"
)

func TestFacetedThinAnnulus(t *testing.T) {
	var m Mesh
	ids := map[int]bool{}
	ring := func(n int, r float64) float64 {
		angle := 2 * math.Pi / float64(n)
		for i := range n {
			a := angle * float64(i)
			ids[len(m.Verts)] = true
			m.Verts = append(m.Verts, V3(r*math.Cos(a), r*math.Sin(a), 3))
		}
		return .5 * float64(n) * r * r * math.Sin(angle)
	}
	inner := ring(24, 3)
	area := ring(38, 3.25) - inner
	e, ok := meridianFace(&m, ids, 2)
	if !ok || math.Abs(area/(math.Pi*(3.25*3.25-9))-1) <= .025 || !facetedAnnulus(&m, ids, 2, e, area) {
		t.Fatal("ring polygons not recognized")
	}
	if facetedAnnulus(&m, ids, 2, e, area-.001) {
		t.Fatal("area mismatch accepted")
	}
	m.Verts[1] = m.Verts[1].Scale(.999)
	if facetedAnnulus(&m, ids, 2, e, area) {
		t.Fatal("non-circular vertex accepted")
	}
}

func TestPairedContactArcs(t *testing.T) {
	polar := func(a float64) Vec2 { return V2(math.Cos(a), math.Sin(a)) }
	arc := func(c Vec2, start, stop float64, cw bool) *Entity {
		return &Entity{Kind: EntityArc, CW: cw, Pts: []Vec2{c, c.Add(polar(start)), c.Add(polar(stop))}}
	}
	a := arc(V2(0, 0), 3, -2, false)
	shift := V2(.00001, 0)
	b := arc(shift, -2.5, -3, true)
	edge := &Entity{Kind: EntityLine, Pts: []Vec2{b.Pts[2], V2(5, 0)}}
	first := &Sketch{Entities: []*Entity{a}}
	other := &Sketch{Entities: []*Entity{b, edge}}
	if !alignTurnArcs(first, other) || a.Pts[0] != b.Pts[0] || b.Pts[2] != edge.Pts[0] || math.Abs(b.Pts[2].Len()-1) > 1e-12 {
		t.Fatal("contact is discontinuous")
	}
	for _, e := range []*Entity{arc(shift, 0, 1, false), arc(shift, 3, 2.9, true), arc(V2(.0001, 0), -2.5, -3, true)} {
		c := e.Pts[0]
		if !alignTurnArcs(first, &Sketch{Entities: []*Entity{e}}) || e.Pts[0] != c || a.Pts[0] != (Vec2{}) {
			t.Fatal("changed disjoint profiles")
		}
	}
	if alignTurnArcs(first, &Sketch{Entities: []*Entity{arc(shift, -2.5, -3, true), arc(shift, -2.5, -2.25, false)}}) {
		t.Fatal("ambiguous arc match")
	}
}
