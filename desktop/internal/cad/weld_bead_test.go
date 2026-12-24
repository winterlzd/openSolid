package cad

import (
	"bytes"
	"math"
	"testing"
)

func filletFrame(t *testing.T) (*Document, []FaceRef) {
	t.Helper()
	return angledFilletFrame(t, V3(0, 1, 0))
}

func angledFilletFrame(t *testing.T, dir Vec3) (*Document, []FaceRef) {
	t.Helper()
	d := NewDocument()
	sk := &Sketch3D{ID: d.NewID("sk3d"), Name: "框架", Entities: []*Entity3D{
		{ID: "h", Kind: Entity3DLine, Pts: []Vec3{V3(0, 0, 0), V3(250, 0, 0)}},
		{ID: "v", Kind: Entity3DLine, Pts: []Vec3{V3(0, 0, 0), dir.Scale(250)}},
	}}
	d.Sketches3D = append(d.Sketches3D, sk)
	d.Features = append(d.Features, &Feature{ID: d.NewID("f"), Kind: FeatStructuralMember, SketchID: sk.ID, Op: "detail",
		Weldment: &WeldmentFeature{Standard: "ISO", ProfileType: "square_tube", ProfileSize: "50×50×4", CornerTreatment: "end_miter"}})
	b := d.Rebuild()
	if b.Error != "" || len(b.Bodies) != 2 {
		t.Fatal(b.Error)
	}
	var refs []FaceRef
	for i, n := range []Vec3{V3(0, 1, 0), V3(dir.Y, -dir.X, 0)} {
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
		{WeldLeg: 5, WeldLeg2: -1}, {WeldLeg: 4, WeldLeg2: 450}, {WeldLeg: 4, WeldLeg2: 1e-5},
		{WeldThroat: 2, WeldLeg: 4}, {WeldThroat: 2, WeldLeg2: 4}, {WeldThroat: -1}, {WeldThroat: .005},
		{WeldLeg: 3, WeldEndOffset: -1}, {WeldLeg: 4, WeldEndOffset: 48, WeldOffset: 2}, {WeldLeg: 4, WeldLength: 40, WeldEndOffset: 10, WeldOffset: 1},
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

func TestWeldThroatAtActualSupportAngle(t *testing.T) {
	for _, degrees := range []float64{60, 90, 120} {
		a := degrees * math.Pi / 180
		w := WeldmentFeature{WeldThroat: 3}
		u, v := V3(1, 0, 0), V3(math.Cos(a), math.Sin(a), 0)
		sec, err := w.weldSection(u, v)
		leg := 3 / math.Cos(a/2)
		if err != nil || math.Abs(sec.Throat-3) > 1e-9 || math.Abs(sec.AngleDeg-degrees) > 1e-9 || math.Abs(sec.Leg1-leg) > 1e-9 ||
			sec.Leg2 != sec.Leg1 || math.Abs(sec.AreaMM2-leg*leg*math.Sin(a)/2) > 1e-9 {
			t.Fatalf("%g degrees: %+v, %v", degrees, sec, err)
		}
		equal := WeldmentFeature{WeldLeg: leg}
		sec, err = equal.weldSection(u, v)
		if err != nil || math.Abs(sec.Throat-3) > 1e-9 {
			t.Fatal(sec, err)
		}
		// Verify the physical joint, not just the two-dimensional formula:
		// trim two square tubes, recover the planar supports, build a bead
		// and compare solid volume with the analytic area times length.
		d, refs := angledFilletFrame(t, v)
		w.WeldOffset, w.WeldEndOffset = 3, 7
		d.Features = append(d.Features, &Feature{ID: d.NewID("f"), Kind: FeatWeldBead, Op: "detail", Faces: refs, Weldment: &w})
		r := d.Rebuild()
		if r.Error != "" || len(r.Bodies) != 3 || math.Abs(r.Bodies[2].Volume()-40*sec.AreaMM2) > 1e-5 || r.Bodies[2].Diagnose().OpenEdges != 0 {
			t.Fatalf("%g degree joint: %s %v (%d bodies)", degrees, r.Error, r.Warnings, len(r.Bodies))
		}
	}
	unequal := WeldmentFeature{WeldLeg: 2, WeldLeg2: 8}
	sec, err := unequal.weldSection(V3(1, 0, 0), V3(math.Sqrt(3)/2, .5, 0))
	if err != nil || math.Abs(sec.Throat-2) > 1e-9 {
		t.Fatal("acute toe clamp", sec, err)
	}
	for _, x := range []float64{math.NaN(), math.Inf(1)} {
		for _, w := range []WeldmentFeature{{WeldThroat: x}, {WeldLeg2: x, WeldLeg: 2}, {WeldLeg: x}} {
			if _, err = w.weldSection(V3(1, 0, 0), V3(0, 1, 0)); err == nil {
				t.Fatal("accepted non-finite section")
			}
		}
	}
}

func TestWeldUnequalLegsAndEndClearance(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		d, refs := filletFrame(t)
		w := &WeldmentFeature{WeldLeg: 3, WeldLeg2: 4, WeldOffset: 3, WeldEndOffset: 7}
		f := &Feature{ID: d.NewID("f"), Kind: FeatWeldBead, Op: "detail", Faces: refs, Weldment: w, Reverse: reverse}
		d.Features = append(d.Features, f)
		r := d.Rebuild()
		if r.Error != "" || len(r.Bodies) != 3 {
			t.Fatal(r.Error, len(r.Bodies))
		}
		m := r.Weldment.Members[2]
		sec := m.WeldSection
		if sec.Leg1 != 3 || sec.Leg2 != 4 || math.Abs(sec.Throat-2.4) > 1e-9 || math.Abs(sec.AreaMM2-6) > 1e-8 ||
			math.Abs(m.CutLength-40) > 1e-7 || math.Abs(m.VolumeMM3-240) > 1e-6 || math.Abs(m.EndPt.Sub(m.StartPt).Len()-40) > 1e-6 {
			t.Fatal(m)
		}
		maxX, maxY, midZ := 0., 0., (m.StartPt.Z+m.EndPt.Z)/2
		for _, p := range r.Bodies[2].Verts {
			maxX = max(maxX, p.X)
			maxY = max(maxY, p.Y)
		}
		if math.Abs(maxX-28) > 1e-6 || math.Abs(maxY-29) > 1e-6 || math.Abs(math.Abs(midZ)-2) > 1e-6 ||
			(midZ < 0) != reverse {
			t.Fatal("support order or reverse", maxX, maxY, midZ, reverse)
		}
		list := ComputeWeldmentCutList(d, r)
		if list.Items[len(list.Items)-1].WeldSection != sec || list.WeldLengthMM != 40 {
			t.Fatal("missing section in cut list")
		}
		data, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		opened, err := UnmarshalDocument(data)
		if err != nil || opened.Version != 49 || opened.Feature(f.ID).Weldment.WeldLeg2 != 4 {
			t.Fatal("part version", err)
		}
		if _, err = UnmarshalDocument(bytes.Replace(data, []byte(`"version": 49`), []byte(`"version": 48`), 1)); err == nil {
			t.Fatal("accepted advanced weld in old format")
		}
		f.Weldment.WeldLength, f.Weldment.WeldPitch = 10, 18
		r = d.Rebuild()
		if r.Error != "" || len(r.Bodies) != 4 || r.Weldment.CutList.WeldLengthMM != 20 {
			t.Fatal("terminal incomplete stitch", r.Error, len(r.Bodies))
		}
		f.Weldment.WeldLeg2, f.Weldment.WeldEndOffset = 0, 0
		data, err = d.Marshal()
		if err != nil || !bytes.Contains(data, []byte(`"version": 48`)) {
			t.Fatal("plain equal legs should still use v48", err)
		}
	}
}
