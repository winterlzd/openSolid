package cad

import (
	"math"
	"testing"
)

func TestAdvanced2DEntitiesAndExtrusion(t *testing.T) {
	// 1. Parabola closed with a chord line -> extrudable solid!
	parab := &Entity{
		ID:   "p1",
		Kind: EntityParabola,
		Pts:  []Vec2{V2(0, 10), V2(0, 0), V2(-20, 10), V2(20, 10)},
	}
	pl := parab.Polyline()
	if len(pl) < 16 {
		t.Fatalf("expected smooth parabola polyline, got %d", len(pl))
	}
	// Verify parabola passes through apex (0,0) and obeys y = x^2/(4*p) where p=10
	for _, pt := range pl {
		expectedY := (pt.X * pt.X) / 40.0
		if math.Abs(pt.Y-expectedY) > 1e-4 {
			t.Fatalf("parabola point %v violates y=x^2/40 (expected %v)", pt, expectedY)
		}
	}
	skParab := &Sketch{
		ID: "sk_p", Name: "草图P", Plane: PlaneXY(),
		Entities: []*Entity{
			parab,
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{pl[len(pl)-1], pl[0]}},
		},
	}
	meshP, err := ExtrudeSketch(skParab, ExtrudeOptions{Depth: 10})
	if err != nil || meshP.Volume() <= 100 {
		t.Fatalf("parabola profile extrusion failed: err=%v vol=%v", err, meshP)
	}

	// 2. Conic (rational quadratic Bezier) with rho = 0.65
	conic := &Entity{
		ID:   "c1",
		Kind: EntityConic,
		Pts:  []Vec2{V2(0, 0), V2(40, 0), V2(20, 30)},
		Rho:  0.65,
	}
	cpl := conic.Polyline()
	if len(cpl) < 20 {
		t.Fatalf("expected smooth conic polyline, got %d", len(cpl))
	}
	// Midpoint at t=0.5 must be at (20, 0.65 * 30 = 19.5)
	mid := cpl[len(cpl)/2]
	if math.Abs(mid.X-20) > 1e-3 || math.Abs(mid.Y-19.5) > 0.25 {
		t.Fatalf("conic midpoint mismatch: got %v, want ~(20, 19.5)", mid)
	}
	skConic := &Sketch{
		ID: "sk_c", Name: "草图C", Plane: PlaneXY(),
		Entities: []*Entity{
			conic,
			{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(40, 0), V2(0, 0)}},
		},
	}
	meshC, err := ExtrudeSketch(skConic, ExtrudeOptions{Depth: 5})
	if err != nil || meshC.Volume() <= 100 {
		t.Fatalf("conic profile extrusion failed: err=%v", err)
	}

	// 3. Partial Ellipse closed with chord -> extrudable solid!
	pe := &Entity{
		ID:         "pe1",
		Kind:       EntityPartialEllipse,
		Pts:        []Vec2{V2(0, 0)},
		Rx:         30,
		Ry:         15,
		StartAngle: 0,
		EndAngle:   math.Pi,
	}
	pepl := pe.Polyline()
	if len(pepl) < 16 || pe.IsClosed() {
		t.Fatalf("partial ellipse should be open with >=16 pts, got %d closed=%v", len(pepl), pe.IsClosed())
	}
	skPE := &Sketch{
		ID: "sk_pe", Name: "草图PE", Plane: PlaneXY(),
		Entities: []*Entity{
			pe,
			{ID: "l3", Kind: EntityLine, Pts: []Vec2{pepl[len(pepl)-1], pepl[0]}},
		},
	}
	meshPE, err := ExtrudeSketch(skPE, ExtrudeOptions{Depth: 8})
	if err != nil || meshPE.Volume() <= 1000 {
		t.Fatalf("partial ellipse extrusion failed: err=%v", err)
	}

	// 4. Centerpoint Arc Slot (direct closed entity & constrained builder)
	cas := &Entity{
		ID:         "cas1",
		Kind:       EntityCenterpointArcSlot,
		Pts:        []Vec2{V2(0, 0)},
		Radius:     30,
		StartAngle: 0,
		EndAngle:   math.Pi / 2,
		Width:      10,
	}
	if !cas.IsClosed() {
		t.Fatalf("centerpoint_arc_slot should be closed")
	}
	skCAS := &Sketch{
		ID: "sk_cas", Name: "草图CAS", Plane: PlaneXY(),
		Entities: []*Entity{cas},
	}
	meshCAS, err := ExtrudeSketch(skCAS, ExtrudeOptions{Depth: 6})
	if err != nil || meshCAS.Volume() <= 1000 {
		t.Fatalf("centerpoint_arc_slot extrusion failed: err=%v", err)
	}

	// 5. Sketch Text with spacing, bold, italic, and curve-aligned options -> extrudable solid!
	doc := NewDocument()
	arcGuide := &Entity{ID: doc.NewID("e"), Kind: EntityArc, Pts: []Vec2{V2(0, -40), V2(-30, 0), V2(30, 0)}, CW: true, Construction: true}
	txt := &Entity{
		ID:          doc.NewID("e"),
		Kind:        EntityText,
		Pts:         []Vec2{V2(0, 0)},
		Text:        "CAD 3D",
		TextHeight:  12,
		TextSpacing: 1.15,
		TextBold:    true,
		TextItalic:  true,
		TextCurveID: arcGuide.ID,
	}
	skTxt := &Sketch{ID: "sk_txt", Name: "文本草图", Plane: PlaneXY(), Entities: []*Entity{arcGuide, txt}}
	meshTxt, err := ExtrudeSketch(skTxt, ExtrudeOptions{Depth: 3})
	if err != nil || meshTxt.Volume() <= 50 {
		t.Fatalf("curve-aligned bold italic sketch text extrusion failed: err=%v", err)
	}
}

func TestSplitSketchEntity(t *testing.T) {
	doc := NewDocument()
	sk := &Sketch{
		ID: "s1", Plane: PlaneXY(),
		Entities: []*Entity{
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(100, 0)}},
			{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 40)}, Radius: 20},
			{ID: "a1", Kind: EntityArc, Pts: []Vec2{V2(60, 40), V2(80, 40), V2(60, 60)}},
			{ID: "sp1", Kind: EntitySpline, Pts: []Vec2{V2(0, -20), V2(20, -10), V2(40, -20), V2(60, -10)}},
		},
	}

	// Split line at (40, 0)
	ids, err := SplitSketchEntity(sk, "l1", V2(40, 0), doc.NewID)
	if err != nil || len(ids) != 2 {
		t.Fatalf("split line failed: ids=%v err=%v", ids, err)
	}
	if sk.Entity(ids[0]).Pts[1].Dist(V2(40, 0)) > 1e-4 || sk.Entity(ids[1]).Pts[0].Dist(V2(40, 0)) > 1e-4 {
		t.Fatalf("split line endpoint mismatch")
	}

	// Split circle at (20, 40) -> two connected arcs
	cids, err := SplitSketchEntity(sk, "c1", V2(20, 40), doc.NewID)
	if err != nil || len(cids) != 2 {
		t.Fatalf("split circle failed: ids=%v err=%v", cids, err)
	}
	if sk.Entity(cids[0]).Kind != EntityArc || sk.Entity(cids[1]).Kind != EntityArc {
		t.Fatalf("split circle should produce two arcs")
	}

	// Split arc at 45 deg
	aids, err := SplitSketchEntity(sk, "a1", V2(60+14.14, 40+14.14), doc.NewID)
	if err != nil || len(aids) != 2 {
		t.Fatalf("split arc failed: ids=%v err=%v", aids, err)
	}

	// Split spline
	sids, err := SplitSketchEntity(sk, "sp1", V2(30, -15), doc.NewID)
	if err != nil || len(sids) != 2 {
		t.Fatalf("split spline failed: ids=%v err=%v", sids, err)
	}

	res := Solve(sk, SolveOptions{})
	if !res.Solved {
		t.Fatalf("sketch after splits failed to solve: %+v", res)
	}
}

func TestDynamicMirrorTransformBlocksAndFullyDefine(t *testing.T) {
	doc := NewDocument()
	sk := &Sketch{ID: "s1", Name: "草图1", Plane: PlaneXY()}
	cl := &Entity{ID: doc.NewID("e"), Kind: EntityCenterline, Pts: []Vec2{V2(0, -50), V2(0, 50)}, Construction: true}
	l := &Entity{ID: doc.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(10, 0), V2(30, 20)}}
	sk.Entities = append(sk.Entities, cl, l)
	sk.DynamicMirrorAxisID = cl.ID

	mirrored := ApplyDynamicMirror(sk, []string{l.ID}, doc.NewID)
	if len(mirrored) != 1 {
		t.Fatalf("expected 1 mirrored entity, got %v", mirrored)
	}
	ml := sk.Entity(mirrored[0])
	if ml.Pts[0].Dist(V2(-10, 0)) > 1e-4 || ml.Pts[1].Dist(V2(-30, 20)) > 1e-4 {
		t.Fatalf("dynamic mirror coordinates wrong: %+v", ml.Pts)
	}

	// Transform: Move, Copy, Rotate, Scale
	moved, err := TransformSketchEntities(sk, SketchTransformInput{
		Mode: "copy", EntityIDs: []string{l.ID}, DX: 0, DY: 30, Copies: 2,
	}, doc.NewID)
	if err != nil || len(moved) != 2 {
		t.Fatalf("copy transform failed: %v %v", moved, err)
	}
	if sk.Entity(moved[1]).Pts[0].Dist(V2(10, 60)) > 1e-4 {
		t.Fatalf("second copy expected at (10,60), got %v", sk.Entity(moved[1]).Pts[0])
	}
	if _, err := TransformSketchEntities(sk, SketchTransformInput{
		Mode: "rotate", EntityIDs: []string{moved[0]}, Center: V2(0, 0), AngleDeg: 90,
	}, doc.NewID); err != nil {
		t.Fatalf("rotate transform failed: %v", err)
	}
	if _, err := TransformSketchEntities(sk, SketchTransformInput{
		Mode: "scale", EntityIDs: []string{moved[0]}, Center: V2(0, 0), ScaleFactor: 2.0,
	}, doc.NewID); err != nil {
		t.Fatalf("scale transform failed: %v", err)
	}

	// Sketch Blocks: Make, Insert, Edit, Explode
	doc.Sketches = append(doc.Sketches, sk)
	def, inst1, err := MakeSketchBlock(doc, sk, "支架块", []string{l.ID}, V2(10, 0))
	if err != nil || def == nil || inst1 == nil {
		t.Fatalf("MakeSketchBlock failed: %v", err)
	}
	inst2, err := InsertSketchBlock(doc, sk, def.ID, V2(50, 10), 90, 2.0)
	if err != nil || len(inst2.EntityIDs) != 1 {
		t.Fatalf("InsertSketchBlock failed: %v", err)
	}
	eInst2 := sk.Entity(inst2.EntityIDs[0])
	// Local (0,0) -> (50,10); Local (20,20) scaled 2x -> (40,40), rot 90 -> (-40,40) + (50,10) = (10,50)
	if eInst2.Pts[0].Dist(V2(50, 10)) > 1e-4 || eInst2.Pts[1].Dist(V2(10, 50)) > 1e-4 {
		t.Fatalf("inserted block entity mismatch: %+v", eInst2.Pts)
	}
	newPos := V2(60, 20)
	newScale := 1.0
	newRot := 0.0
	if err := EditSketchBlock(doc, sk, def.ID, inst2.ID, "支架块B", &newPos, &newRot, &newScale); err != nil {
		t.Fatalf("EditSketchBlock failed: %v", err)
	}
	if sk.Entity(inst2.EntityIDs[0]).Pts[0].Dist(V2(60, 20)) > 1e-4 {
		t.Fatalf("edited block instance did not move: %+v", sk.Entity(inst2.EntityIDs[0]).Pts)
	}
	freed, err := ExplodeSketchBlock(sk, inst2.ID)
	if err != nil || len(freed) != 1 || sk.Entity(freed[0]).BlockInstanceID != "" {
		t.Fatalf("ExplodeSketchBlock failed: freed=%v err=%v", freed, err)
	}

	// FullyDefineSketch: under-defined rectangle + hole reaches exact 0 DOF!
	docFD := NewDocument()
	skFD := &Sketch{ID: docFD.NewID("sk"), Name: "完全定义测试", Plane: PlaneXY()}
	// 4 disconnected lines forming an almost-aligned rectangle (0 constraints initially)
	skFD.Entities = []*Entity{
		{ID: docFD.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(10, 10), V2(60, 10)}},
		{ID: docFD.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(60, 10), V2(60, 40)}},
		{ID: docFD.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(60, 40), V2(10, 40)}},
		{ID: docFD.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(10, 40), V2(10, 10)}},
		{ID: docFD.NewID("e"), Kind: EntityCircle, Pts: []Vec2{V2(35, 25)}, Radius: 8},
	}
	docFD.Sketches = append(docFD.Sketches, skFD)

	fdRes, err := FullyDefineSketch(docFD, skFD, FullyDefineOptions{Scheme: "baseline"})
	if err != nil {
		t.Fatalf("FullyDefineSketch failed: %v", err)
	}
	if !fdRes.Solve.Solved || fdRes.Solve.DOF != 0 || fdRes.Solve.Status != "fully" {
		t.Fatalf("expected FullyDefineSketch to reach 0 DOF, got %+v", fdRes)
	}
	if fdRes.AddedRelations == 0 || fdRes.AddedDimensions == 0 {
		t.Fatalf("expected both relations and dimensions added, got %+v", fdRes)
	}
}
