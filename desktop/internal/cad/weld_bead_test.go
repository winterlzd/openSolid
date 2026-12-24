package cad

import (
	"math"
	"testing"
)

func filletFrame(t *testing.T) (*Document, []FaceRef) {
	t.Helper()
	d := NewDocument()
	sk := &Sketch3D{ID: d.NewID("sk3d"), Name: "框架", Entities: []*Entity3D{
		{ID: "h", Kind: Entity3DLine, Pts: []Vec3{V3(0, 0, 0), V3(250, 0, 0)}},
		{ID: "v", Kind: Entity3DLine, Pts: []Vec3{V3(0, 0, 0), V3(0, 250, 0)}},
	}}
	d.Sketches3D = append(d.Sketches3D, sk)
	d.Features = append(d.Features, &Feature{ID: d.NewID("f"), Kind: FeatStructuralMember, SketchID: sk.ID, Op: "detail",
		Weldment: &WeldmentFeature{Standard: "ISO", ProfileType: "square_tube", ProfileSize: "50×50×4", CornerTreatment: "end_miter"}})
	b := d.Rebuild()
	if b.Error != "" || len(b.Bodies) != 2 {
		t.Fatal(b.Error)
	}
	var refs []FaceRef
	for i, n := range []Vec3{V3(0, 1, 0), V3(1, 0, 0)} {
		best := math.Inf(-1)
		var ref FaceRef
		for _, g := range b.BodyTess[i].FaceGroups {
			if g.Planar && g.Normal.Dot(n) > .9999 && g.Origin.Dot(n) > best {
				best = g.Origin.Dot(n)
				ref = FaceRef{TopoID: g.ID}
			}
		}
		if ref.TopoID == "" {
			t.Fatal("missing face")
		}
		refs = append(refs, ref)
	}
	return d, refs
}

func TestWeldBeadStitchesAndExactHistory(t *testing.T) {
	for _, reverse := range []bool{true, false} {
		d, refs := filletFrame(t)
		w := &WeldmentFeature{WeldLeg: 4, WeldLength: 10, WeldPitch: 18, WeldOffset: 3}
		f := &Feature{ID: d.NewID("f"), Kind: FeatWeldBead, Op: "detail", Faces: refs, Reverse: reverse, Weldment: w}
		d.Features = append(d.Features, f)
		b := d.Rebuild()
		if b.Error != "" || len(b.Bodies) != 5 {
			t.Fatalf("bead: %s %v, %d bodies", b.Error, b.Warnings, len(b.Bodies))
		}
		for _, m := range b.Bodies[2:] {
			if math.Abs(m.Volume()-80) > 1e-6 || m.Diagnose().OpenEdges != 0 {
				t.Fatalf("bad stitch %v", m.Volume())
			}
		}
		list := ComputeWeldmentCutList(d, b)
		last := list.Items[len(list.Items)-1]
		if last.Kind != "weld_bead" || last.Quantity != 3 || last.LengthMM != 10 || last.VolumeMM3 != 80 || list.WeldLengthMM != 30 {
			t.Fatal(last)
		}
		plan, err := d.ExactHistory(b)
		if err != nil || len(plan.Steps) != 5 {
			t.Fatalf("exact plan %+v %v", plan, err)
		}
		names := last.MemberIDs
		f.Weldment.WeldLeg = 5
		b = d.Rebuild()
		again := ComputeWeldmentCutList(d, b)
		last = again.Items[len(again.Items)-1]
		if last.MemberIDs[1] != names[1] || last.VolumeMM3 != 125 {
			t.Fatalf("editing redirected member: %+v", last)
		}
	}
}

func TestWeldBeadValidationAndRollback(t *testing.T) {
	for _, w := range []WeldmentFeature{
		{WeldLeg: 0}, {WeldLeg: 4, WeldLength: 12, WeldPitch: 10}, {WeldLeg: 5, WeldLength: 70}, {WeldLeg: 3, WeldPitch: 12},
		{WeldLeg: 5, WeldOffset: -1}, {WeldLeg: 3, WeldLength: .05, WeldPitch: .1}, {WeldLeg: 400},
	} {
		d, refs := filletFrame(t)
		f := &Feature{ID: d.NewID("f"), Kind: FeatWeldBead, Op: "detail", Faces: refs, Weldment: &w}
		d.Features = append(d.Features, f)
		b := d.Rebuild()
		if len(b.Bodies) != 2 || len(b.Weldment.Members) != 2 || len(f.MemberNames) > 0 || len(b.Warnings) == 0 {
			t.Fatalf("accepted invalid weld %+v, %v", w, b.Warnings)
		}
	}
}

func TestWeldFootprintRejectsUnbackedSpans(t *testing.T) {
	var support weldFootprint
	for _, y := range []float64{0, 20} {
		a, b, c, d := V2(-3, y), V2(5, y), V2(5, y+10), V2(-3, y+10)
		support.tris = append(support.tris, [3]Vec2{a, b, c}, [3]Vec2{a, c, d})
	}
	if support.covers(3, 0, 30) || !support.covers(3, 0, 10) || !support.covers(3, 20, 30) || support.covers(6, 0, 10) {
		t.Fatal("weld footprint failed")
	}
}
