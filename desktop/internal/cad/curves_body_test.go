package cad

import (
	"math"
	"testing"
)

func makeAdvRectSketch(doc *Document, name string, pl Plane, x1, y1, x2, y2 float64) *Sketch {
	sk := &Sketch{ID: doc.NewID("sk"), Name: name, Support: "Front", Plane: pl}
	ents, cons := BuildCornerRectangle(doc.NewID, V2(x1, y1), V2(x2, y2), false)
	sk.Entities = ents
	sk.Constraints = cons
	doc.Sketches = append(doc.Sketches, sk)
	return sk
}

func makeAdvCircleSketch(doc *Document, name string, pl Plane, cx, cy, r float64) *Sketch {
	sk := &Sketch{ID: doc.NewID("sk"), Name: name, Support: "Top", Plane: pl}
	sk.Entities = []*Entity{{ID: doc.NewID("e"), Kind: EntityCircle, Pts: []Vec2{V2(cx, cy)}, Radius: r}}
	doc.Sketches = append(doc.Sketches, sk)
	return sk
}

func TestSweptCutAndLoftedCut(t *testing.T) {
	// 1. Base block 40x40x40 centered on Front (Z in [0, 40]).
	doc := NewDocument()
	baseSk := makeAdvRectSketch(doc, "Base", PlaneXY(), -20, -20, 20, 20)
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "Base", Kind: FeatExtrude, SketchID: baseSk.ID, Op: "boss", Depth: 40,
	})
	baseRes := doc.Rebuild()
	if baseRes.Error != "" || len(baseRes.Bodies) != 1 {
		t.Fatalf("base build failed: %v", baseRes.Error)
	}
	baseVol := baseRes.Volume

	// 2. Swept Cut through the block along a line path in Right plane (YZ).
	profSk := makeAdvCircleSketch(doc, "CutProf", PlaneXY(), 0, 0, 5)
	pathSk := &Sketch{ID: doc.NewID("sk"), Name: "CutPath", Plane: PlaneYZ()}
	pathSk.Entities = []*Entity{{ID: doc.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(5, 0), V2(-45, 0)}}}
	doc.Sketches = append(doc.Sketches, pathSk)
	swCut := &Feature{
		ID: doc.NewID("f"), Name: "SweepCut1", Kind: FeatSweep, SketchID: profSk.ID, PathSketchID: pathSk.ID, Op: "cut",
	}
	doc.Features = append(doc.Features, swCut)

	res := doc.Rebuild()
	if swCut.Error != "" {
		t.Fatalf("swept cut failed: %s", swCut.Error)
	}
	if res.Volume >= baseVol-1000 {
		t.Fatalf("expected swept cut to remove material: base=%.1f after=%.1f", baseVol, res.Volume)
	}
	// Verify persistent TopoIDs stamped with swCut.ID appear on the resulting solid.
	foundSweepFace := false
	for _, fg := range res.BodyTess[0].FaceGroups {
		if fg.FeatureID == swCut.ID {
			foundSweepFace = true
			break
		}
	}
	if !foundSweepFace {
		t.Fatalf("expected swept cut face provenance (%s) on resulting body", swCut.ID)
	}

	// 3. Lofted Cut tapering across Z from 10x10 to 6x6 on the side.
	l1 := makeAdvRectSketch(doc, "LoftCut1", Plane{Origin: V3(12, 0, -2), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}, -4, -4, 4, 4)
	l2 := makeAdvRectSketch(doc, "LoftCut2", Plane{Origin: V3(12, 0, 42), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}, -2, -2, 2, 2)
	loftCut := &Feature{
		ID: doc.NewID("f"), Name: "LoftCut1", Kind: FeatLoft,
		ProfileSketchIDs: []string{l1.ID, l2.ID}, Op: "cut",
	}
	doc.Features = append(doc.Features, loftCut)
	res2 := doc.Rebuild()
	if loftCut.Error != "" {
		t.Fatalf("lofted cut failed: %s", loftCut.Error)
	}
	if res2.Volume >= res.Volume-500 {
		t.Fatalf("expected lofted cut to remove volume: before=%.1f after=%.1f", res.Volume, res2.Volume)
	}
}

func TestBoundaryBossAndCutWithGuide(t *testing.T) {
	doc := NewDocument()
	p1 := makeAdvCircleSketch(doc, "P1", PlaneXZ(), 0, 0, 15)
	p2 := makeAdvCircleSketch(doc, "P2", Plane{Origin: V3(0, 30, 0), XDir: V3(1, 0, 0), YDir: V3(0, 0, -1)}, 0, 0, 10)
	// Direction 2 bowed guide curve in Front plane (XY) from (15,0) via (22,15) to (10,30).
	guide := &Sketch{ID: doc.NewID("sk"), Name: "Guide", Plane: PlaneXY()}
	guide.Entities = []*Entity{{
		ID:   doc.NewID("e"),
		Kind: EntitySpline,
		Pts:  []Vec2{V2(15, 0), V2(22, 15), V2(10, 30)},
	}}
	doc.Sketches = append(doc.Sketches, guide)

	boss := &Feature{
		ID: doc.NewID("f"), Name: "BoundaryBoss1", Kind: FeatBoundary,
		ProfileSketchIDs: []string{p1.ID, p2.ID}, GuideSketchIDs: []string{guide.ID}, Op: "boss",
	}
	doc.Features = append(doc.Features, boss)
	res := doc.Rebuild()
	if boss.Error != "" || len(res.Bodies) != 1 || res.Volume < 10000 {
		t.Fatalf("boundary boss failed: err=%q bodies=%d vol=%.1f", boss.Error, len(res.Bodies), res.Volume)
	}

	// Now Boundary Cut through the center.
	c1 := makeAdvCircleSketch(doc, "C1", Plane{Origin: V3(0, -2, 0), XDir: V3(1, 0, 0), YDir: V3(0, 0, -1)}, 0, 0, 5)
	c2 := makeAdvCircleSketch(doc, "C2", Plane{Origin: V3(0, 32, 0), XDir: V3(1, 0, 0), YDir: V3(0, 0, -1)}, 0, 0, 3)
	cut := &Feature{
		ID: doc.NewID("f"), Name: "BoundaryCut1", Kind: FeatBoundary,
		ProfileSketchIDs: []string{c1.ID, c2.ID}, Op: "cut",
	}
	doc.Features = append(doc.Features, cut)
	res2 := doc.Rebuild()
	if cut.Error != "" || res2.Volume >= res.Volume-500 {
		t.Fatalf("boundary cut failed: err=%q before=%.1f after=%.1f", cut.Error, res.Volume, res2.Volume)
	}
}

func TestCurves3DHelixProjectedCompositeAndSweep(t *testing.T) {
	doc := NewDocument()
	// 1. Helix from circular sketch in all 4 modes.
	cSk := makeAdvCircleSketch(doc, "BaseCirc", PlaneXZ(), 0, 0, 12)
	modes := []struct {
		mode   string
		pitch  float64
		height float64
		revs   float64
		taper  float64
	}{
		{"pitchRev", 5, 0, 3, 0},
		{"heightPitch", 4, 20, 0, 5},
		{"heightRev", 0, 24, 4, 0},
		{"spiral", 3, 0, 2.5, 0},
	}
	var helixID string
	for i, tc := range modes {
		c := &Curve3D{
			ID: doc.NewID("c3d"), Name: "Helix" + tc.mode, Kind: CurveHelix,
			SketchID: cSk.ID, HelixMode: tc.mode, Pitch: tc.pitch, Height: tc.height,
			Revolutions: tc.revs, TaperAngleDeg: tc.taper, CounterClockwise: true,
		}
		doc.Curves3D = append(doc.Curves3D, c)
		if i == 0 {
			helixID = c.ID
		}
	}
	res := doc.Rebuild()
	for _, c := range doc.Curves3D {
		if c.Error != "" || len(c.Points) < 16 {
			t.Fatalf("curve %s failed: err=%q pts=%d", c.Name, c.Error, len(c.Points))
		}
	}
	// Sweep a small circle profile directly along the 3D Helix curve!
	wireProf := makeAdvCircleSketch(doc, "Wire", PlaneXY(), 0, 0, 1.2)
	sw := &Feature{
		ID: doc.NewID("f"), Name: "Spring", Kind: FeatSweep,
		SketchID: wireProf.ID, PathCurveID: helixID, Op: "boss",
	}
	doc.Features = append(doc.Features, sw)
	res = doc.Rebuild()
	if sw.Error != "" || res.Volume < 50 {
		t.Fatalf("sweep along 3D helix failed: err=%q vol=%.2f", sw.Error, res.Volume)
	}

	// 2. Projected Curve (sketch-on-sketch): two orthogonal sketches (Front XY & Top XZ).
	doc2 := NewDocument()
	sk1 := &Sketch{ID: doc2.NewID("sk"), Name: "FrontCurve", Plane: PlaneXY()}
	sk1.Entities = []*Entity{{ID: doc2.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(40, 20)}}}
	sk2 := &Sketch{ID: doc2.NewID("sk"), Name: "TopCurve", Plane: PlaneXZ()}
	sk2.Entities = []*Entity{{ID: doc2.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(40, -15)}}}
	doc2.Sketches = append(doc2.Sketches, sk1, sk2)
	proj := &Curve3D{
		ID: doc2.NewID("c3d"), Name: "Proj1", Kind: CurveProjected,
		ProjMode: "sketchOnSketch", SketchID: sk1.ID, SecondSketchID: sk2.ID,
	}
	doc2.Curves3D = append(doc2.Curves3D, proj)
	doc2.Rebuild()
	if proj.Error != "" || len(proj.Points) < 2 {
		t.Fatalf("projected sketch-on-sketch failed: err=%q pts=%d", proj.Error, len(proj.Points))
	}
	// End point should be (40, 20, 15) since Top YDir is -Z, so local y=-15 -> z=+15.
	endPt := proj.Points[len(proj.Points)-1]
	if math.Abs(endPt.X-40) > 0.5 || math.Abs(endPt.Y-20) > 0.5 || math.Abs(endPt.Z-15) > 0.5 {
		t.Fatalf("unexpected projected curve end point: %+v", endPt)
	}

	// 3. Composite Curve joining two connected curves/sketches.
	sk3 := &Sketch{ID: doc2.NewID("sk"), Name: "ExtSeg", Plane: PlaneXY()}
	sk3.Entities = []*Entity{{ID: doc2.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(40, 20), V2(60, 20)}}}
	doc2.Sketches = append(doc2.Sketches, sk3)
	comp := &Curve3D{
		ID: doc2.NewID("c3d"), Name: "Comp1", Kind: CurveComposite,
		CurveIDs: []string{proj.ID, sk3.ID},
	}
	doc2.Curves3D = append(doc2.Curves3D, comp)
	doc2.Rebuild()
	if comp.Error != "" || CurveLength(comp.Points, false) <= CurveLength(proj.Points, false)+10 {
		t.Fatalf("composite curve failed: err=%q len=%.2f", comp.Error, CurveLength(comp.Points, false))
	}
}

func TestCurveSourceHistoryAndRecovery(t *testing.T) {
	d := NewDocument()
	sk := makeAdvRectSketch(d, "base", PlaneXY(), -10, -10, 10, 10)
	f := &Feature{ID: "base", Kind: FeatExtrude, Op: "boss", Depth: 5, SketchID: sk.ID}
	d.Features = []*Feature{f}
	r := d.RebuildFrom(nil)
	var top TopoID
	for _, face := range r.BodyTess[0].FaceGroups {
		if face.Normal.Z > .99 {
			top = face.ID
		}
	}
	var edge TopoID
	for _, e := range r.BodyTess[0].EdgeGroups {
		if e.Start.Z == 5 && e.End.Z == 5 {
			edge = e.ID
			break
		}
	}
	if top == "" || edge == "" {
		t.Fatal(top, edge)
	}
	path := surfaceWire("path", 0, false, V2(-2, 0), V2(2, 0))
	d.Sketches = append(d.Sketches, path)
	a := &Curve3D{ID: "edgeCurve", Kind: CurveComposite, EdgeRefs: []EdgeRef{{TopoID: edge, A: V3(0, 0, 100), B: V3(1, 0, 100)}}}
	b := &Curve3D{ID: "projection", Kind: CurveProjected, SketchID: path.ID, TargetFaces: []FaceRef{{TopoID: top}}}
	c := &Curve3D{ID: "chained", Kind: CurveComposite, CurveIDs: []string{a.ID}}
	d.Curves3D = []*Curve3D{a, b, c}
	check := func(z float64) {
		t.Helper()
		for _, curve := range d.Curves3D {
			if curve.Error != "" || r.CurveErrors[curve.ID] != "" || len(curve.Points) < 2 || math.Abs(curve.Points[0].Z-z) > 1e-8 {
				t.Fatalf("%s at z=%g: %+v %v", curve.ID, z, curve, r.CurveErrors)
			}
		}
	}
	r = d.RebuildFrom(r)
	check(5)
	f.Depth = 12
	r = d.RebuildFrom(r)
	check(12)
	f.Suppressed = true
	r = d.RebuildFrom(r)
	if _, _, err := d.resolveFeatureGuides(&Feature{GuideSketchIDs: []string{c.ID}}); err == nil {
		t.Fatal("lost guide silently removed")
	}
	for _, curve := range d.Curves3D {
		if curve.Error == "" || len(curve.Points) != 0 {
			t.Fatal("stale geometry", curve)
		}
	}
	f.Suppressed = false
	r = d.RebuildFrom(r)
	check(12)
	x, y, ok := edgeSupports(edge)
	if !ok {
		t.Fatal(edge)
	}
	if x == top {
		x = y
	}
	a.EdgeRefs[0].TopoID = makeEdgeID("original", x, 0)
	b.TargetFaces[0].TopoID = "original"
	r.FaceHistory = []FaceStep{{TopoHistoryDelta: TopoHistoryDelta{Modified: []TopoModifiedEntry{{OldTopoID: "original", NewTopoIDs: []TopoID{top}}}}}}
	d.updateCurves3D(r)
	check(12)
	if b.TargetFaces[0].TopoID != "original" {
		t.Fatal("lost authoring reference")
	}
	r.FaceHistory[0].Modified[0].NewTopoIDs = append(r.FaceHistory[0].Modified[0].NewTopoIDs, "other")
	d.updateCurves3D(r)
	for _, curve := range d.Curves3D {
		if curve.Error == "" || len(curve.Points) != 0 {
			t.Fatal("split accepted", curve)
		}
	}
}

func TestSplitLineOnFace(t *testing.T) {
	doc := NewDocument()
	base := makeAdvRectSketch(doc, "Base", PlaneXZ(), -20, -20, 20, 20)
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "Box", Kind: FeatExtrude, SketchID: base.ID, Op: "boss", Depth: 20,
	})
	res0 := doc.Rebuild()
	origFaceCount := len(res0.BodyTess[0].FaceGroups)
	origVol := res0.Volume

	// Draw a split line across the top face (Y=20) from (-25, 0) to (25, 0).
	splitSk := &Sketch{
		ID: doc.NewID("sk"), Name: "SplitSk",
		Plane: Plane{Origin: V3(0, 20, 0), XDir: V3(1, 0, 0), YDir: V3(0, 0, -1)},
	}
	splitSk.Entities = []*Entity{{ID: doc.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(-25, 0), V2(25, 0)}}}
	doc.Sketches = append(doc.Sketches, splitSk)

	// Target the top face (+Y normal).
	var topRef FaceRef
	for _, fg := range res0.BodyTess[0].FaceGroups {
		if fg.Planar && fg.Normal.Y > 0.9 {
			topRef = FaceRef{TopoID: fg.ID, Point: fg.Origin, Normal: fg.Normal}
			break
		}
	}
	sl := &Feature{
		ID: doc.NewID("f"), Name: "SplitLine1", Kind: FeatSplitLine,
		SketchID: splitSk.ID, TargetFaces: []FaceRef{topRef},
	}
	doc.Features = append(doc.Features, sl)
	res := doc.Rebuild()
	if sl.Error != "" {
		t.Fatalf("split line failed: %s", sl.Error)
	}
	if len(res.BodyTess[0].FaceGroups) <= origFaceCount {
		t.Fatalf("expected split line to increase face group count: before=%d after=%d", origFaceCount, len(res.BodyTess[0].FaceGroups))
	}
	if math.Abs(res.Volume-origVol) > 1e-2 {
		t.Fatalf("split line must preserve solid volume: before=%.2f after=%.2f", origVol, res.Volume)
	}
}

func TestThreadDomeAndWrap(t *testing.T) {
	// 1. Thread on a cylinder.
	doc := NewDocument()
	cylSk := makeAdvCircleSketch(doc, "Cyl", PlaneXZ(), 0, 0, 6)
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "Shaft", Kind: FeatExtrude, SketchID: cylSk.ID, Op: "boss", Depth: 20,
	})
	res0 := doc.Rebuild()
	shaftVol := res0.Volume

	th := &Feature{
		ID: doc.NewID("f"), Name: "Thread1", Kind: FeatThread,
		Op: "cut", ThreadOp: "cut", ThreadStandard: "ISO Metric", ThreadSize: "M12",
		ThreadPitch: 1.75, Depth: 10, ThreadStartOffset: 1,
	}
	doc.Features = append(doc.Features, th)
	res1 := doc.Rebuild()
	if th.Error != "" {
		t.Fatalf("thread cut failed: %s", th.Error)
	}
	if res1.Volume >= shaftVol-10 {
		t.Fatalf("expected thread cut to remove groove volume: before=%.1f after=%.1f", shaftVol, res1.Volume)
	}

	// 2. Dome on a box top face.
	docD := NewDocument()
	boxSk := makeAdvRectSketch(docD, "Box", PlaneXZ(), -15, -15, 15, 15)
	docD.Features = append(docD.Features, &Feature{
		ID: docD.NewID("f"), Name: "Box", Kind: FeatExtrude, SketchID: boxSk.ID, Op: "boss", Depth: 15,
	})
	resD0 := docD.Rebuild()
	var topRef FaceRef
	for _, fg := range resD0.BodyTess[0].FaceGroups {
		if fg.Planar && fg.Normal.Y > 0.9 {
			topRef = FaceRef{TopoID: fg.ID, Point: fg.Origin, Normal: fg.Normal}
			break
		}
	}
	dome := &Feature{
		ID: docD.NewID("f"), Name: "Dome1", Kind: FeatDome,
		TargetFaces: []FaceRef{topRef}, Depth: 6, Elliptical: true, ContinuousDome: true,
	}
	docD.Features = append(docD.Features, dome)
	resD1 := docD.Rebuild()
	if dome.Error != "" || resD1.Volume <= resD0.Volume+100 {
		t.Fatalf("dome failed: err=%q before=%.1f after=%.1f", dome.Error, resD0.Volume, resD1.Volume)
	}

	// 3. Wrap Emboss onto a cylindrical face.
	docW := NewDocument()
	cSk := makeAdvCircleSketch(docW, "Cyl", PlaneXZ(), 0, 0, 15)
	docW.Features = append(docW.Features, &Feature{
		ID: docW.NewID("f"), Name: "Drum", Kind: FeatExtrude, SketchID: cSk.ID, Op: "boss", Depth: 30,
	})
	resW0 := docW.Rebuild()
	var cylRef FaceRef
	for _, fg := range resW0.BodyTess[0].FaceGroups {
		if fg.SurfaceKind == SurfaceCylinder {
			cylRef = FaceRef{TopoID: fg.ID, Point: fg.Origin, Normal: fg.Normal, SurfaceKind: SurfaceCylinder}
			break
		}
	}
	wrapSk := makeAdvRectSketch(docW, "Badge", PlaneXY(), -6, -4, 6, 4)
	wrap := &Feature{
		ID: docW.NewID("f"), Name: "Wrap1", Kind: FeatWrap,
		SketchID: wrapSk.ID, TargetFaces: []FaceRef{cylRef}, WrapType: "emboss", Thickness: 2.5,
	}
	docW.Features = append(docW.Features, wrap)
	resW1 := docW.Rebuild()
	if wrap.Error != "" || resW1.Volume <= resW0.Volume+100 {
		t.Fatalf("wrap emboss failed: err=%q before=%.1f after=%.1f", wrap.Error, resW0.Volume, resW1.Volume)
	}
}

func TestSplitMoveCopyDeleteKeepBody(t *testing.T) {
	doc := NewDocument()
	sk := makeAdvRectSketch(doc, "Box", PlaneXY(), -20, -10, 20, 10)
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "Box", Kind: FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 20, Midplane: true,
	})
	res0 := doc.Rebuild()
	origVol := res0.Volume // 40 * 20 * 20 = 16000

	// Split Body along Right plane (X=0) -> 2 bodies of 8000 mm³ each!
	split := &Feature{
		ID: doc.NewID("f"), Name: "Split1", Kind: FeatSplitBody, MirrorPlane: "Right",
	}
	doc.Features = append(doc.Features, split)
	res1 := doc.Rebuild()
	if split.Error != "" || len(res1.Bodies) != 2 {
		t.Fatalf("split body failed: err=%q bodies=%d", split.Error, len(res1.Bodies))
	}
	if math.Abs(res1.Volume-origVol) > 5 {
		t.Fatalf("split volume mismatch: orig=%.1f sum=%.1f", origVol, res1.Volume)
	}

	// Move/Copy Body: copy body 0 twice shifted by +30 in X.
	mc := &Feature{
		ID: doc.NewID("f"), Name: "Copy1", Kind: FeatMoveCopyBody,
		BodyIndices: []int{0}, Copy: true, Count: 2, Delta: V3(30, 0, 0),
	}
	doc.Features = append(doc.Features, mc)
	res2 := doc.Rebuild()
	if mc.Error != "" || len(res2.Bodies) != 4 {
		t.Fatalf("move/copy body failed: err=%q bodies=%d", mc.Error, len(res2.Bodies))
	}

	// Delete/Keep Body: keep only bodies [0, 2].
	dk := &Feature{
		ID: doc.NewID("f"), Name: "Keep1", Kind: FeatDeleteKeepBody,
		BodyIndices: []int{0, 2}, KeepBodies: true,
	}
	doc.Features = append(doc.Features, dk)
	res3 := doc.Rebuild()
	if dk.Error != "" || len(res3.Bodies) != 2 {
		t.Fatalf("delete/keep body failed: err=%q bodies=%d", dk.Error, len(res3.Bodies))
	}
}

func TestVariableFilletFullRoundFilletAndXYZScale(t *testing.T) {
	// 1. Variable-Radius Fillet + Non-Uniform XYZ Scale.
	doc := NewDocument()
	sk := makeAdvRectSketch(doc, "Box", PlaneXZ(), -20, -10, 20, 10)
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "Box", Kind: FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 20,
	})
	res0 := doc.Rebuild()
	var topEdge EdgeRef
	for _, eg := range res0.BodyTess[0].EdgeGroups {
		if eg.CurveKind == "line" && eg.Start.Y > 19 && eg.End.Y > 19 && eg.Length > 30 {
			topEdge = EdgeRef{TopoID: eg.ID, CurveKind: eg.CurveKind, A: eg.Start, B: eg.End}
			break
		}
	}
	vf := &Feature{
		ID: doc.NewID("f"), Name: "VarFillet1", Kind: FeatFillet,
		FilletType: "variable", Edges: []EdgeRef{topEdge},
		RadiusStart: 1.5, RadiusMid: 4.5, RadiusEnd: 2.0,
	}
	doc.Features = append(doc.Features, vf)
	res1 := doc.Rebuild()
	if vf.Error != "" || res1.Volume >= res0.Volume-10 {
		t.Fatalf("variable fillet failed: err=%q before=%.1f after=%.1f", vf.Error, res0.Volume, res1.Volume)
	}

	// Non-uniform XYZ scale: 2x in X, 1x in Y, 1.5x in Z -> volume scales by 3.0x!
	sc := &Feature{
		ID: doc.NewID("f"), Name: "ScaleXYZ", Kind: FeatScale,
		ScaleX: 2.0, ScaleY: 1.0, ScaleZ: 1.5,
	}
	doc.Features = append(doc.Features, sc)
	res2 := doc.Rebuild()
	if sc.Error != "" || math.Abs(res2.Volume-res1.Volume*3.0) > 50 {
		t.Fatalf("non-uniform XYZ scale failed: err=%q expected=%.1f got=%.1f", sc.Error, res1.Volume*3.0, res2.Volume)
	}

	// 2. Full-Round Fillet across 3 adjacent faces (Left, Top, Right) of a 20x20x40 bar.
	doc2 := NewDocument()
	sk2 := makeAdvRectSketch(doc2, "Bar", PlaneXZ(), -10, -20, 10, 20)
	doc2.Features = append(doc2.Features, &Feature{
		ID: doc2.NewID("f"), Name: "Bar", Kind: FeatExtrude, SketchID: sk2.ID, Op: "boss", Depth: 20,
	})
	r0 := doc2.Rebuild()
	var leftF, topF, rightF FaceRef
	for _, fg := range r0.BodyTess[0].FaceGroups {
		if fg.Planar && fg.Normal.X < -0.9 {
			leftF = FaceRef{TopoID: fg.ID, Point: fg.Origin, Normal: fg.Normal}
		} else if fg.Planar && fg.Normal.Y > 0.9 {
			topF = FaceRef{TopoID: fg.ID, Point: fg.Origin, Normal: fg.Normal}
		} else if fg.Planar && fg.Normal.X > 0.9 {
			rightF = FaceRef{TopoID: fg.ID, Point: fg.Origin, Normal: fg.Normal}
		}
	}
	fr := &Feature{
		ID: doc2.NewID("f"), Name: "FullRound1", Kind: FeatFillet,
		FilletType: "full_round", Faces: []FaceRef{leftF, topF, rightF},
	}
	doc2.Features = append(doc2.Features, fr)
	r1 := doc2.Rebuild()
	if fr.Error != "" || r1.Volume >= r0.Volume-1000 || math.Abs(r1.FullRoundRadius(fr.ID)-10) > 1e-8 {
		t.Fatalf("full-round fillet failed: err=%q before=%.1f after=%.1f", fr.Error, r0.Volume, r1.Volume)
	}
}

func TestCurveAndSketchDrivenPatterns(t *testing.T) {
	doc := NewDocument()
	// Base plate 100x60x10.
	plateSk := makeAdvRectSketch(doc, "Plate", PlaneXZ(), 0, -30, 100, 30)
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "Plate", Kind: FeatExtrude, SketchID: plateSk.ID, Op: "boss", Depth: 10,
	})
	// Small boss peg at (10, 0).
	pegSk := makeAdvCircleSketch(doc, "Peg", Plane{Origin: V3(0, 10, 0), XDir: V3(1, 0, 0), YDir: V3(0, 0, -1)}, 10, 0, 3)
	peg := &Feature{
		ID: doc.NewID("f"), Name: "Peg1", Kind: FeatExtrude, SketchID: pegSk.ID, Op: "boss", Depth: 8, Merge: true,
	}
	doc.Features = append(doc.Features, peg)
	res0 := doc.Rebuild()

	// Curve-Driven Pattern along a curved path sketch from (10, 0) to (80, 15).
	pathSk := &Sketch{ID: doc.NewID("sk"), Name: "PatPath", Plane: Plane{Origin: V3(0, 10, 0), XDir: V3(1, 0, 0), YDir: V3(0, 0, -1)}}
	pathSk.Entities = []*Entity{{ID: doc.NewID("e"), Kind: EntitySpline, Pts: []Vec2{V2(10, 0), V2(45, 12), V2(80, 0)}}}
	doc.Sketches = append(doc.Sketches, pathSk)
	cpat := &Feature{
		ID: doc.NewID("f"), Name: "CurvePat1", Kind: FeatCurvePattern,
		SourceFeature: peg.ID, PathSketchID: pathSk.ID, Count: 4, EqualSpacing: true, TangentAlign: true, Merge: true,
	}
	doc.Features = append(doc.Features, cpat)
	res1 := doc.Rebuild()
	if cpat.Error != "" || res1.Volume <= res0.Volume+400 {
		t.Fatalf("curve-driven pattern failed: err=%q before=%.1f after=%.1f", cpat.Error, res0.Volume, res1.Volume)
	}

	// Sketch-Driven Pattern at 2 explicit point entities.
	ptSk := &Sketch{ID: doc.NewID("sk"), Name: "Pts", Plane: Plane{Origin: V3(0, 10, 0), XDir: V3(1, 0, 0), YDir: V3(0, 0, -1)}}
	ptSk.Entities = []*Entity{
		{ID: doc.NewID("e"), Kind: EntityPoint, Pts: []Vec2{V2(25, -18)}},
		{ID: doc.NewID("e"), Kind: EntityPoint, Pts: []Vec2{V2(65, -18)}},
	}
	doc.Sketches = append(doc.Sketches, ptSk)
	spat := &Feature{
		ID: doc.NewID("f"), Name: "SketchPat1", Kind: FeatSketchPattern,
		SourceFeature: peg.ID, SketchID: ptSk.ID, Merge: true,
	}
	doc.Features = append(doc.Features, spat)
	res2 := doc.Rebuild()
	if spat.Error != "" || res2.Volume <= res1.Volume+250 {
		t.Fatalf("sketch-driven pattern failed: err=%q before=%.1f after=%.1f", spat.Error, res1.Volume, res2.Volume)
	}
}

func TestMaterialLibraryAndDraftAnalysis(t *testing.T) {
	// 1. Verify all 12 standard materials exist with positive physical properties.
	mats := StandardMaterials()
	if len(mats) < 12 {
		t.Fatalf("expected >= 12 standard materials, got %d", len(mats))
	}
	for _, m := range mats {
		if m.Density <= 0 || m.ElasticModulusGPa <= 0 || m.Color == "" {
			t.Fatalf("incomplete material spec: %+v", m)
		}
	}

	// 2. Material assignment automatically drives ComputeDocumentMassProperties!
	doc := NewDocument()
	sk := makeAdvRectSketch(doc, "Cube", PlaneXZ(), -50, -50, 50, 50) // 100x100x100 = 1e6 mm³ = 0.001 m³
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "Cube", Kind: FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 100,
	})
	res := doc.Rebuild()

	doc.MaterialID = "aluminum_6061_t6"
	mpAl := ComputeDocumentMassProperties(doc, res.Bodies, 0)
	if math.Abs(mpAl.Density-2700) > 1e-3 || math.Abs(mpAl.Mass-2.7) > 0.01 {
		t.Fatalf("expected 6061-T6 aluminum mass 2.7 kg, got mass=%.4f density=%.1f", mpAl.Mass, mpAl.Density)
	}

	doc.MaterialID = "titanium_ti6al4v"
	mpTi := ComputeDocumentMassProperties(doc, res.Bodies, 0)
	if math.Abs(mpTi.Density-4429) > 1e-3 || math.Abs(mpTi.Mass-4.429) > 0.02 {
		t.Fatalf("expected Ti-6Al-4V mass 4.429 kg, got mass=%.4f density=%.1f", mpTi.Mass, mpTi.Density)
	}

	// 3. Draft Analysis on a plain cube (4 vertical walls -> requires_draft, 1 top -> positive, 1 bottom -> negative).
	da := AnalyzeDraft(res.Bodies, V3(0, 1, 0), 2.0)
	if da.PositiveCount != 1 || da.NegativeCount != 1 || da.RequiresDraftCount != 4 {
		t.Fatalf("unexpected draft analysis on cube: pos=%d neg=%d req=%d", da.PositiveCount, da.NegativeCount, da.RequiresDraftCount)
	}

	// Drafted extrusion with 5° taper should classify walls as positive/negative instead of requires_draft!
	doc2 := NewDocument()
	sk2 := makeAdvRectSketch(doc2, "Drafted", PlaneXZ(), -20, -20, 20, 20)
	doc2.Features = append(doc2.Features, &Feature{
		ID: doc2.NewID("f"), Name: "DraftedBox", Kind: FeatExtrude, SketchID: sk2.ID, Op: "boss", Depth: 30, Draft: -5,
	})
	res2 := doc2.Rebuild()
	da2 := AnalyzeDraft(res2.Bodies, V3(0, 1, 0), 2.0)
	if da2.RequiresDraftCount != 0 {
		t.Fatalf("expected 5° drafted box to have 0 requires_draft faces at 2° threshold, got %d (pos=%d neg=%d)",
			da2.RequiresDraftCount, da2.PositiveCount, da2.NegativeCount)
	}
}
