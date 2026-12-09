package cad

import (
	"math"
	"testing"
)

func TestK1CylinderAndConeWatertightNoDuplicateQuads(t *testing.T) {
	c := CylinderMesh(V3(0, 0, 0), V3(0, 0, 1), 10, 20, 24)
	if len(c.Tris) != 24*4 {
		t.Fatalf("cylinder tris = %d, want %d (no duplicate side quads)", len(c.Tris), 24*4)
	}
	d := c.Diagnose()
	if d.OpenEdges != 0 || d.Inverted {
		t.Fatalf("cylinder diagnose = %+v", d)
	}
	cone := ConeMesh(V3(0, 0, 0), V3(0, 0, 1), 10, 0, 20, 24)
	dc := cone.Diagnose()
	if dc.OpenEdges != 0 || dc.Inverted {
		t.Fatalf("pointed cone diagnose = %+v", dc)
	}
}

func TestK1RevolveNotInvertedAndWatertight(t *testing.T) {
	ents := []*Entity{
		{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(10, 0), V2(20, 0)}},
		{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(20, 0), V2(20, 5)}},
		{ID: "l3", Kind: EntityLine, Pts: []Vec2{V2(20, 5), V2(10, 5)}},
		{ID: "l4", Kind: EntityLine, Pts: []Vec2{V2(10, 5), V2(10, 0)}},
	}
	m, err := RevolveSketch(sketchOnXY(ents...), RevolveOptions{AngleDeg: 360, Axis: "y"})
	if err != nil {
		t.Fatal(err)
	}
	if d := m.Diagnose(); d.Inverted || d.OpenEdges != 0 {
		t.Fatalf("revolve diagnose = %+v (must be outward & watertight)", d)
	}

	// Partial revolve with custom centerline axis and pole on axis.
	ents2 := []*Entity{
		{ID: "cl", Kind: EntityCenterline, Pts: []Vec2{V2(5, 0), V2(5, 10)}, Construction: true},
		{ID: "a1", Kind: EntityLine, Pts: []Vec2{V2(5, 0), V2(15, 0)}},
		{ID: "a2", Kind: EntityLine, Pts: []Vec2{V2(15, 0), V2(5, 10)}},
		{ID: "a3", Kind: EntityLine, Pts: []Vec2{V2(5, 10), V2(5, 0)}},
	}
	m2, err := RevolveSketch(sketchOnXY(ents2...), RevolveOptions{AngleDeg: 180, Axis: "entity", AxisEntityID: "cl"})
	if err != nil {
		t.Fatal(err)
	}
	if d := m2.Diagnose(); d.Inverted || d.OpenEdges != 0 {
		t.Fatalf("partial pole revolve diagnose = %+v", d)
	}
	wantConeHalf := 0.5 * (math.Pi * 100 * 10 / 3.0)
	if math.Abs(m2.Volume()-wantConeHalf)/wantConeHalf > 0.03 {
		t.Fatalf("half cone volume = %.2f, want ~%.2f", m2.Volume(), wantConeHalf)
	}
}

func TestK1ExtrudeDraftConcaveAndThin(t *testing.T) {
	// L-shaped concave profile with draft (previously risked cap mismatch panic).
	pts := []Vec2{V2(0, 0), V2(30, 0), V2(30, 10), V2(10, 10), V2(10, 30), V2(0, 30)}
	var ents []*Entity
	for i := range pts {
		j := (i + 1) % len(pts)
		ents = append(ents, &Entity{ID: string(rune('a' + i)), Kind: EntityLine, Pts: []Vec2{pts[i], pts[j]}})
	}
	m, err := ExtrudeSketch(sketchOnXY(ents...), ExtrudeOptions{Depth: 12, Draft: -8})
	if err != nil {
		t.Fatal(err)
	}
	if d := m.Diagnose(); d.OpenEdges != 0 || d.Inverted {
		t.Fatalf("drafted L-shape diagnose = %+v", d)
	}

	// Open-chain thin extrude.
	open := sketchOnXY(&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(20, 0)}})
	thin, err := ExtrudeSketch(open, ExtrudeOptions{Depth: 10, Thin: true, Thickness: 4})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(thin.Volume()-20*4*10) > 1 {
		t.Fatalf("thin extrude volume = %.2f, want 800", thin.Volume())
	}
	if d := thin.Diagnose(); d.OpenEdges != 0 {
		t.Fatalf("thin extrude open edges = %d", d.OpenEdges)
	}
}

func TestK1WatertightBooleansAndMerge(t *testing.T) {
	box := BoxMesh(V3(0, 0, 0), V3(40, 20, 10))
	cyl := CylinderMesh(V3(20, 10, -5), V3(0, 0, 1), 4, 20, 24)
	sub := Subtract(box, cyl)
	want := 40.0*20*10 - math.Pi*16*10
	if math.Abs(sub.Volume()-want)/want > 0.02 {
		t.Fatalf("subtract volume = %.2f, want ~%.2f", sub.Volume(), want)
	}
	if d := sub.Diagnose(); d.OpenEdges != 0 || d.Inverted {
		t.Fatalf("watertight boolean subtract failed: %+v", d)
	}

	// Face-touching union removes internal wall cleanly.
	b1 := BoxMesh(V3(0, 0, 0), V3(10, 10, 10))
	b2 := BoxMesh(V3(10, 0, 0), V3(20, 10, 10))
	u := Union(b1, b2)
	if math.Abs(u.Volume()-2000) > 1e-3 {
		t.Fatalf("touching union volume = %.3f, want 2000", u.Volume())
	}
	if d := u.Diagnose(); d.OpenEdges != 0 || d.Inverted {
		t.Fatalf("touching union diagnose = %+v", d)
	}
}

func TestK1SlotArcsSplineAndDCELContours(t *testing.T) {
	// Straight slot must bulge outward (area = rect + pi*r^2).
	id := 0
	gen := func(p string) string {
		id++
		return p + string(rune('a'+id))
	}
	ents, cons := BuildStraightSlot(gen, V2(0, 0), V2(20, 0), 10, false)
	sk := &Sketch{ID: "s1", Plane: PlaneXY(), Entities: ents, Constraints: cons}
	res := Solve(sk, SolveOptions{})
	if !res.Solved {
		t.Fatalf("slot solve failed: %s", res.Message)
	}
	regs, err := sk.Contours()
	if err != nil || len(regs) != 1 {
		t.Fatalf("slot contours = %d, err = %v", len(regs), err)
	}
	wantArea := 20.0*10 + math.Pi*25
	if math.Abs(regs[0].Area-wantArea)/wantArea > 0.02 {
		t.Fatalf("slot area = %.2f, want ~%.2f (outward arcs)", regs[0].Area, wantArea)
	}

	// 3-point spline must produce smooth multi-segment curve, not 1 point.
	sp := &Entity{ID: "sp", Kind: EntitySpline, Pts: []Vec2{V2(0, 0), V2(10, 15), V2(20, 0)}}
	pl := sp.Polyline()
	if len(pl) < 15 {
		t.Fatalf("3-pt spline points = %d, want >= 15", len(pl))
	}

	// DCEL subdivided rectangle (rectangle + middle divider) -> 2 contours.
	subEnts := append(rect(40, 20), &Entity{ID: "mid", Kind: EntityLine, Pts: []Vec2{V2(20, 0), V2(20, 20)}})
	subSk := sketchOnXY(subEnts...)
	subRegs, err := subSk.Contours()
	if err != nil || len(subRegs) != 2 {
		t.Fatalf("subdivided rectangle contours = %d, err = %v (want 2)", len(subRegs), err)
	}
}

func TestK1SolverArcDOFSoftDragOverAndConflict(t *testing.T) {
	// 1. Arc must have 5 DOF (intrinsic radius equality removes 6th DOF).
	arcSk := sketchOnXY(&Entity{ID: "a1", Kind: EntityArc, Pts: []Vec2{V2(0, 0), V2(10, 0), V2(0, 10)}})
	resArc := Solve(arcSk, SolveOptions{})
	if resArc.DOF != 5 {
		t.Fatalf("free arc DOF = %d, want 5", resArc.DOF)
	}

	// 2. Soft drag along horizontal constraint should slide cleanly instead of failing.
	dragSk := sketchOnXY(&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(20, 0)}})
	dragSk.Constraints = []*Constraint{
		{ID: "fx", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
		{ID: "hz", Kind: Horizontal, Refs: []string{"l1"}, Driving: true},
	}
	resDrag := Solve(dragSk, SolveOptions{Drag: &PointRef{"l1", 1}, Target: V2(45, 18)})
	if !resDrag.Solved {
		t.Fatalf("soft drag on constrained line failed: %s", resDrag.Message)
	}
	end := dragSk.Entity("l1").Pts[1]
	if math.Abs(end.Y) > 1e-4 || end.X < 35 {
		t.Fatalf("soft drag endpoint = %v, expected X~45, Y=0", end)
	}

	// 3. Redundant ("over") vs minimal Conflict detection + EntityStates.
	overSk := sketchOnXY(rect(40, 20)...)
	overSk.Constraints = append(dimsForRectangle(),
		&Constraint{ID: "dup", Kind: Distance, A: PointRef{"l3", 0}, B: PointRef{"l3", 1}, Dir: "horizontal", Value: 50, Driving: true},
	)
	resOver := Solve(overSk, SolveOptions{})
	if !resOver.Solved || resOver.Status != "over" || len(resOver.Redundant) == 0 {
		t.Fatalf("expected over-defined status with redundant IDs, got %+v", resOver)
	}

	confSk := sketchOnXY(rect(40, 20)...)
	confSk.Constraints = append(dimsForRectangle(),
		&Constraint{ID: "bad", Kind: Distance, A: PointRef{"l3", 0}, B: PointRef{"l3", 1}, Dir: "horizontal", Value: 99, Driving: true},
	)
	resConf := Solve(confSk, SolveOptions{})
	if resConf.Solved || resConf.Status != "conflict" {
		t.Fatalf("expected conflict status, got %+v", resConf)
	}
	if len(resConf.Conflicting) >= len(confSk.Constraints) {
		t.Fatalf("conflicting list should be minimal subset, got all %d constraints", len(resConf.Conflicting))
	}
}

func TestK1AngledPlaneTessellationRollbackAndPreview(t *testing.T) {
	pl := PlaneFromNormal(V3(0, 0, 0), V3(1, 1, 1))
	if math.Abs(pl.Normal().Dist(V3(1, 1, 1).Unit())) > 1e-9 {
		t.Fatalf("angled plane normal = %v", pl.Normal())
	}

	doc := NewDocument()
	sk1 := &Sketch{ID: "sk1", Plane: PlaneXY(), Entities: rect(20, 20)}
	sk2 := &Sketch{ID: "sk2", Plane: Plane{Origin: V3(0, 0, 10), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}, Entities: rect(10, 10)}
	doc.Sketches = append(doc.Sketches, sk1, sk2)
	doc.Features = append(doc.Features,
		&Feature{ID: "f1", Name: "拉伸1", Kind: FeatExtrude, SketchID: "sk1", Op: "boss", Depth: 10},
		&Feature{ID: "f2", Name: "拉伸2", Kind: FeatExtrude, SketchID: "sk2", Op: "boss", Depth: 10, Merge: true},
	)
	res := doc.Rebuild()
	if len(res.Bodies) != 1 || math.Abs(res.Volume-5000) > 2 {
		t.Fatalf("merged boss rebuild bodies=%d vol=%.2f (want 1 body, vol 5000)", len(res.Bodies), res.Volume)
	}
	if len(res.BodyTess) != 1 || len(res.BodyTess[0].FaceGroups) < 6 || len(res.BodyTess[0].EdgeGroups) == 0 {
		t.Fatalf("expected BodyTess FaceGroups/EdgeGroups, got %+v", res.BodyTess)
	}

	// Non-mutating PreviewFeature.
	prevRes, err := doc.PreviewFeature(&Feature{
		ID: "prev", Name: "切除预览", Kind: FeatExtrude, SketchID: "sk2", Op: "cut", Depth: 5, Reverse: true,
	})
	if err != nil {
		t.Fatalf("preview error: %v", err)
	}
	if len(doc.Features) != 2 || prevRes.Volume >= 5000 {
		t.Fatalf("preview should not mutate doc and should cut volume (vol=%.2f)", prevRes.Volume)
	}

	// RollbackAfter = f1 should evaluate only f1 (4000 mm^3).
	doc.RollbackAfter = "f1"
	rb := doc.Rebuild()
	if math.Abs(rb.Volume-4000) > 1 || !rb.RolledBack["f2"] {
		t.Fatalf("rollback after f1 failed: vol=%.2f rolled=%v", rb.Volume, rb.RolledBack)
	}
	doc.RollbackAfter = "__start__"
	rb0 := doc.Rebuild()
	if len(rb0.Bodies) != 0 || !rb0.RolledBack["f1"] {
		t.Fatalf("rollback __start__ should yield 0 bodies, got %d", len(rb0.Bodies))
	}
}
