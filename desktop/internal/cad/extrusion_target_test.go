package cad

import (
	"math"
	"testing"
)

func TestExtrusionTracksLiveTarget(t *testing.T) {
	for _, end := range []string{"upToSurface", "offsetFromSurface"} {
		t.Run(end, func(t *testing.T) {
			d := NewDocument()
			d.Sketches = []*Sketch{{ID: "base", Plane: PlaneXY(), Entities: rect(20, 20)}, {ID: "tab", Plane: PlaneXY(), Entities: rect(3, 3)}}
			f := &Feature{ID: "boss", Kind: FeatExtrude, SketchID: "tab", Op: "boss", EndCondition: end, Depth: 2, TargetFaces: []FaceRef{{TopoID: "block:cap_top", Point: V3(1, 1, 10), Normal: V3(0, 0, 1)}}}
			d.Features = []*Feature{{ID: "block", Kind: FeatExtrude, SketchID: "base", Op: "boss", Depth: 10}, f}
			before := d.Rebuild()
			if len(before.Warnings) != 0 {
				t.Fatal(before.Warnings)
			}
			d.Features[0].Depth = 18
			want := 18.
			if end == "offsetFromSurface" {
				want -= 2
			}
			for _, r := range []*BuildResult{d.RebuildFrom(before), d.Rebuild()} {
				m := r.Effects[f.ID]
				if m == nil {
					t.Fatal(r.Warnings)
				}
				_, hi := m.Bounds()
				if math.Abs(hi.Z-want) > 1e-8 || math.Abs(m.Volume()-9*want) > 1e-8 || m.Diagnose().OpenEdges != 0 {
					t.Fatalf("stale target: z=%g volume=%g, want z=%g", hi.Z, m.Volume(), want)
				}
				if _, err := ResolvePlanarFace([]*Mesh{m}, "boss:cap_top"); err != nil {
					t.Fatal(err)
				}
			}
			f.TargetFaces[0].TopoID = "missing"
			if r := d.Rebuild(); f.Error == "" || r.Effects[f.ID] != nil {
				t.Fatal("lost target reused stored coordinates")
			}
		})
	}
}

func TestExtrusionRejectsUnreachableTargets(t *testing.T) {
	s := sketchOnXY(rect(2, 2)...)
	b := BoxMesh(V3(5, 5, 10), V3(10, 10, 12))
	for _, f := range []*Feature{
		{EndCondition: "upToNext"},
		{EndCondition: "upToVertex"},
		{EndCondition: "upToVertex", TargetFaces: []FaceRef{{Point: V3(0, 0, -2)}}},
		{EndCondition: "upToSurface", TargetFaces: []FaceRef{{Point: V3(1, 0, 0), Normal: V3(1, 0, 0)}}},
		{EndCondition: "upToSurface", TargetFaces: []FaceRef{{Point: V3(0, 0, 2), Normal: V3(0, 0, 1), SurfaceKind: SurfaceCylinder}}},
	} {
		if m, err := ResolveExtrudeToSurface(s, f, []*Mesh{b}); err == nil || m != nil {
			t.Errorf("accepted unreachable %s: %v", f.EndCondition, f.TargetFaces)
		}
	}
}

func TestExtrusionFarReverseTarget(t *testing.T) {
	s := sketchOnXY(rect(2, 2)...)
	b := BoxMesh(V3(0, 0, -101), V3(2, 2, -100))
	f := &Feature{EndCondition: "offsetFromSurface", Reverse: true, Depth: 3, TargetFaces: []FaceRef{{Point: V3(0, 0, -100), Normal: V3(0, 0, 1)}}}
	m, err := ResolveExtrudeToSurface(s, f, []*Mesh{b})
	if err != nil {
		t.Fatal(err)
	}
	lo, _ := m.Bounds()
	if math.Abs(lo.Z+97) > 1e-8 {
		t.Fatalf("z=%g, want -97", lo.Z)
	}
}

func TestExtrusionInclinedCap(t *testing.T) {
	s := sketchOnXY(rect(10, 10)...)
	b := BoxMesh(V3(0, 0, 0), V3(2, 2, 1))
	for _, sign := range []float64{1, -1} {
		for _, draft := range []float64{0, 2} {
			ref := FaceRef{Point: V3(0, 0, sign*20), Normal: V3(.3, 0, sign).Unit()}
			f := &Feature{ID: "f", EndCondition: "upToSurface", Reverse: sign < 0, Draft: draft, TargetFaces: []FaceRef{ref}}
			m, err := ResolveExtrudeToSurface(s, f, []*Mesh{b})
			if err != nil {
				t.Fatal(err)
			}
			id := TopoID("f:cap_top")
			if sign < 0 {
				id = "f:cap_bot"
			}
			cap, err := ResolvePlanarFace([]*Mesh{m}, id)
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(cap.Origin.Sub(ref.Point).Dot(ref.Normal)) > 1e-8 || cap.Normal.Dot(ref.Normal) < .999999 || m.Diagnose().OpenEdges != 0 {
				t.Fatalf("bad cap: %+v", cap)
			}
			if draft == 0 && math.Abs(m.Volume()-1850) > 1e-7 {
				t.Fatalf("volume=%g", m.Volume())
			}
		}
	}
}
func TestExtrusionNextThinGap(t *testing.T) {
	s := sketchOnXY(rect(2, 2)...)
	b := BoxMesh(V3(0, 0, .0005), V3(2, 2, 10))
	m, err := ResolveExtrudeToSurface(s, &Feature{EndCondition: "upToNext"}, []*Mesh{b})
	if err != nil {
		t.Fatal(err)
	}
	_, hi := m.Bounds()
	if math.Abs(hi.Z-.0005) > 1e-8 {
		t.Fatalf("skipped first surface: %g", hi.Z)
	}
}
