package cad

import (
	"math"
	"slices"
	"testing"
)

func TestNestedPatternStepIDsSurviveRowChanges(t *testing.T) {
	d := NewPresetPart("block")
	source := d.Features[0]
	array := &Feature{ID: "array", Kind: FeatPattern, SourceFeature: source.ID, Count: 2, Count2: 1, Spacing: V3(120, 0, 0), Spacing2: V3(0, 120, 0)}
	next := &Feature{ID: "next", Kind: FeatPattern, SourceFeature: array.ID, Count: 2, Spacing: V3(0, 0, 80)}
	d.Features = append(d.Features, array, next)
	first := d.RebuildFrom(nil)
	p, err := d.ExactHistory(first)
	if err != nil || len(p.Steps) != 3 {
		t.Fatal(err, first.Warnings)
	}
	array.Count2 = 3
	second := d.RebuildFrom(first)
	q, err := d.ExactHistory(second)
	if err != nil || len(q.Steps) != 11 {
		t.Fatal(err, second.Warnings)
	}
	for _, before := range p.Steps {
		found := false
		for _, after := range q.Steps {
			if before.ID != after.ID {
				continue
			}
			if found || after.Owner != before.Owner || after.Kind != before.Kind || !slices.Equal(after.Values, before.Values) {
				t.Fatalf("instance identity changed or was reused: %+v %+v", before, after)
			}
			found = true
		}
		if !found {
			t.Fatalf("lost existing row %x", before.ID)
		}
	}
}

func TestInstanceToolRejectsCurvedAndUntaggedPlanes(t *testing.T) {
	e := StructuralEdge{Ref: EdgeRef{A: V3(0, 0, 0), B: V3(0, 0, 10)}, first: "a", second: "b", N1: V3(1, 0, 0), N2: V3(0, 1, 0), Convex: true}
	faces := map[TopoID]FaceSurface{
		"a":      {Planar: true, Kind: SurfacePlane, Normal: e.N1},
		"bottom": {Planar: true, Kind: SurfacePlane, Normal: V3(0, 0, -1)},
		"top":    {Planar: true, Kind: SurfacePlane, Normal: V3(0, 0, 1), Origin: V3(0, 0, 10)},
	}
	ends := detailEnds{e.Ref.A: {"bottom": true}, e.Ref.B: {"top": true}}
	e.Ref.TopoID = "current"
	prove := func() *detailPlanes { return detailSupportPlanes(faces, ends, e, "original") }
	for _, b := range []FaceSurface{{}, {Planar: true, Kind: SurfaceCylinder, Normal: e.N2}, {Planar: true, Kind: SurfacePlane, Normal: e.N2, Origin: V3(0, 1, 0)}, {Planar: true, Kind: SurfacePlane, Normal: e.N2, splineWall: true}} {
		faces["b"] = b
		if prove() != nil {
			t.Fatal("accepted a sampled, missing or displaced side support")
		}
	}
	faces["b"] = FaceSurface{Planar: true, Kind: SurfacePlane, Normal: e.N2}
	if planes := prove(); planes == nil || planes.id != "original" || planes.a != e.Ref.A || planes.b != e.Ref.B {
		t.Fatal("lost historical identity or verified straight line")
	}
	for _, cap := range []FaceSurface{{}, {Planar: true, Kind: SurfaceCylinder, Normal: V3(0, 0, 1)}, {Planar: true, Kind: SurfacePlane, Normal: e.N1}, {Planar: true, Kind: SurfacePlane, Normal: V3(0, 0, 1), Origin: V3(0, 0, 11)}} {
		faces["top"] = cap
		if prove() != nil {
			t.Fatal("accepted absent, curved, parallel or displaced end support")
		}
	}
}

func TestInstanceFramesAreInverseRigidMotions(t *testing.T) {
	m := Translate4(V3(12, -4, 8)).Mul(RotateAxis4(V3(1, 3, 2), math.Pi/3))
	p := V3(-2, 8, 3)
	apply := func(v Vec3, inverse bool) Vec3 {
		s := instanceFrame("owner", "placement", m, inverse)
		if s.Kind != exactMoveCopyAll || len(s.Values) != 13 || s.Values[0] != 0 {
			t.Fatal(s)
		}
		component := func(i int) float64 {
			r := s.Values[1+4*i:]
			return r[0]*v.X + r[1]*v.Y + r[2]*v.Z + r[3]
		}
		return V3(component(0), component(1), component(2))
	}
	if apply(p, false).Dist(m.Transform(p)) > 1e-10 || apply(apply(p, true), false).Dist(p) > 1e-10 {
		t.Fatal("placement moved previously constructed material")
	}
}

func TestInstanceExpansionLimits(t *testing.T) {
	d := NewDocument()
	f := &Feature{ID: "array", Kind: FeatPattern, Count: 1025, Spacing: V3(1, 0, 0)}
	src := []ExactStep{{Kind: exactNewExtrude, Values: make([]float64, 33)}, {Kind: exactNewExtrude, Values: make([]float64, 33)}}
	if _, err := d.exactPattern(f, src, false, nil); err == nil {
		t.Fatal("accepted more than 2047 expanded operations")
	}
	src[0].Values = make([]float64, 1025)
	if _, err := d.exactPattern(f, src[:1], false, nil); err == nil {
		t.Fatal("accepted too many parameters")
	}
	if err := placeInstanceTool(exactMirrorAll, []float64{1, 0, 0, 0, 1, 0, 0}, Identity4()); err == nil {
		t.Fatal("copied unrelated bodies through a nested whole-body mirror")
	}
}
