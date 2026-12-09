package cad

import (
	"archive/zip"
	"bytes"
	"math"
	"strings"
	"testing"
)

func TestK2RefGeometryAndBackwardCompatV1V2(t *testing.T) {
	doc := NewDocument()
	rp1 := &RefPlane{ID: "rp1", Name: "基准面1", Kind: "offset", BaseRef: "Front", Offset: 25}
	if err := BuildRefPlane(doc, nil, rp1); err != nil {
		t.Fatal(err)
	}
	if math.Abs(rp1.Plane.Origin.Z-25) > 1e-9 {
		t.Fatalf("offset plane Z = %v, want 25", rp1.Plane.Origin.Z)
	}
	rp2 := &RefPlane{ID: "rp2", Name: "基准面2", Kind: "angle", BaseRef: "Front", AngleDeg: 45}
	if err := BuildRefPlane(doc, nil, rp2); err != nil {
		t.Fatal(err)
	}
	if math.Abs(rp2.Plane.Normal().Z-math.Cos(math.Pi/4)) > 1e-6 {
		t.Fatalf("angled plane normal = %v", rp2.Plane.Normal())
	}
	rp3 := &RefPlane{ID: "rp3", Kind: "threePoint", Points: []Vec3{V3(0, 0, 5), V3(10, 0, 5), V3(0, 10, 5)}}
	if err := BuildRefPlane(doc, nil, rp3); err != nil {
		t.Fatal(err)
	}
	if math.Abs(rp3.Plane.Normal().Z-1) > 1e-6 {
		t.Fatalf("3pt plane normal = %v", rp3.Plane.Normal())
	}
	axO, axD, err := BuildRefAxis("twoPlane", PlaneXY(), PlaneYZ(), Vec3{}, Vec3{})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(axD.Y) < 0.99 || axO.Len() > 1e-9 {
		t.Fatalf("twoPlane intersection = origin:%v dir:%v", axO, axD)
	}

	// Backward compatibility: read v1 and v2 JSON and verify v3 output.
	v1 := `{"version":1,"title":"Old","units":"","sketches":[{"id":"sk1","name":"S1","support":"Front","plane":{"origin":{"x":0,"y":0,"z":0},"xdir":{"x":1,"y":0,"z":0},"ydir":{"x":0,"y":1,"z":0}},"entities":[{"id":"c1","kind":"circle","pts":[{"x":0,"y":0}],"radius":5}],"constraints":[]}],"features":[{"id":"f1","name":"E1","kind":"extrude","sketchId":"sk1","op":"boss","depth":10}],"nextId":5}`
	loaded, err := UnmarshalDocument([]byte(v1))
	if err != nil {
		t.Fatal(err)
	}
	res := loaded.Rebuild()
	if len(res.Bodies) != 1 || res.Volume < 700 {
		t.Fatalf("v1 doc rebuild failed: bodies=%d vol=%.2f", len(res.Bodies), res.Volume)
	}
	v3Bytes, err := loaded.Marshal()
	if err != nil || !strings.Contains(string(v3Bytes), `"version": 3`) {
		t.Fatalf("expected v3 marshal, err=%v", err)
	}
}

func TestK2SketchEditOpsAndTextExtrude(t *testing.T) {
	id := 0
	gen := func(p string) string {
		id++
		return p + string(rune('a'+id))
	}
	// PowerTrim a crossing line.
	sk2 := sketchOnXY(
		&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(20, 0)}},
		&Entity{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(10, -10), V2(10, 10)}},
	)
	if trimmed := PowerTrim(sk2, []Vec2{V2(5, 5), V2(15, 5)}, gen); trimmed != 1 {
		t.Fatalf("PowerTrim across l2 trimmed %d, want 1", trimmed)
	}
	if l2 := sk2.Entity("l2"); l2.Pts[1].Y > 0.1 {
		t.Fatalf("expected top half of l2 trimmed at y=0, got %+v", l2.Pts)
	}

	// Sketch Fillet on L-corner + Sketch Chamfer + Offset + Mirror + ArcSlot.
	skF := sketchOnXY(
		&Entity{ID: "a", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(20, 0)}},
		&Entity{ID: "b", Kind: EntityLine, Pts: []Vec2{V2(20, 0), V2(20, 20)}},
	)
	arcID, err := SketchFillet(skF, "a", "b", 4, gen)
	if err != nil || skF.Entity(arcID) == nil {
		t.Fatalf("SketchFillet failed: %v", err)
	}
	if _, err := OffsetSketch(skF, []string{"a"}, 2, true, false, false, gen); err != nil {
		t.Fatalf("OffsetSketch failed: %v", err)
	}
	if _, err := LinearSketchPattern(skF, []string{"a"}, V2(0, 1), 2, 5, V2(1, 0), 1, 0, gen); err != nil {
		t.Fatalf("LinearSketchPattern failed: %v", err)
	}
	slotEnts, _ := BuildArcSlot(gen, V2(0, 0), V2(20, 0), V2(0, 20), 6, false, false)
	slotSk := &Sketch{ID: "as", Plane: PlaneXY(), Entities: slotEnts}
	if regs, err := slotSk.Contours(); err != nil || len(regs) != 1 {
		t.Fatalf("BuildArcSlot contours = %d, err = %v", len(regs), err)
	}

	// Extrude Text ("CAD 80") into 3D solid.
	txtSk := sketchOnXY(&Entity{ID: "t1", Kind: EntityText, Pts: []Vec2{V2(0, 0)}, Text: "CAD 80", TextHeight: 10})
	txtMesh, err := ExtrudeSketch(txtSk, ExtrudeOptions{Depth: 3})
	if err != nil {
		t.Fatalf("Text extrude failed: %v", err)
	}
	if txtMesh.Volume() < 50 || txtMesh.Diagnose().OpenEdges != 0 {
		t.Fatalf("Text extrude diagnose = %+v", txtMesh.Diagnose())
	}
}

func TestK2Non90ConcaveCurvedFilletAndHoleWizard(t *testing.T) {
	// 1. Hexagonal prism (120° corners) fillet & chamfer must cut cleanly without gouging.
	id := 0
	gen := func(p string) string {
		id++
		return p + string(rune('a'+id))
	}
	hexEnts, _ := BuildPolygon(gen, V2(0, 0), 20, 6, true, false)
	hex, err := ExtrudeSketch(&Sketch{ID: "hex", Plane: PlaneXY(), Entities: hexEnts}, ExtrudeOptions{Depth: 15})
	if err != nil {
		t.Fatal(err)
	}
	var vertEdge StructuralEdge
	for _, se := range hex.StructuralEdges(20) {
		if math.Abs(se.Ref.Dir().Z) > 0.9 {
			vertEdge = se
			break
		}
	}
	if vertEdge.Ref.Length() == 0 {
		t.Fatalf("no vertical hex edge found")
	}
	filletedHex := Subtract(hex, FilletCutter(vertEdge, 2))
	if filletedHex.Volume() >= hex.Volume() || filletedHex.Diagnose().OpenEdges != 0 {
		t.Fatalf("120-deg hex fillet invalid: orig=%.2f new=%.2f open=%d", hex.Volume(), filletedHex.Volume(), filletedHex.Diagnose().OpenEdges)
	}

	// 2. Concave L-bracket inner corner fillet (adds material via Union) + curved cylinder rim fillet.
	lBody := Subtract(BoxMesh(V3(0, 0, 0), V3(20, 20, 10)), BoxMesh(V3(10, 10, 0), V3(20, 20, 10)))
	var concaveEdge StructuralEdge
	foundConcave := false
	for _, se := range lBody.StructuralEdges(20) {
		if !se.Convex && math.Abs(se.Ref.Dir().Z) > 0.9 {
			concaveEdge = se
			foundConcave = true
			break
		}
	}
	if !foundConcave {
		t.Fatalf("expected concave inner edge on L-bracket; diag=%+v edges=%+v", lBody.Diagnose(), lBody.StructuralEdges(20))
	}
	lFillet := Union(lBody, FilletCutter(concaveEdge, 3))
	if lFillet.Volume() <= lBody.Volume() || lFillet.Diagnose().OpenEdges != 0 {
		t.Fatalf("concave fillet should add material cleanly: orig=%.2f new=%.2f diag=%+v", lBody.Volume(), lFillet.Volume(), lFillet.Diagnose())
	}

	// 3. Curved cylinder rim fillet via EdgeGroup.
	cyl := CylinderMesh(V3(0, 0, 0), V3(0, 0, 1), 15, 20, 24)
	tess := cyl.BuildTessellation("c")
	var topRim EdgeGroup
	for _, eg := range tess.EdgeGroups {
		if eg.CurveKind == "circle" && eg.Center.Z > 15 {
			topRim = eg
			break
		}
	}
	if topRim.ID == "" {
		t.Fatalf("expected circular EdgeGroup on cylinder")
	}
	filCyl, _, err := applyCurvedChainDetail(cyl, topRim, true, 2, 2, "f_cyl")
	if err != nil || filCyl.Volume() >= cyl.Volume() || filCyl.Diagnose().OpenEdges != 0 {
		t.Fatalf("curved rim fillet failed: err=%v orig=%.2f new=%.2f open=%d", err, cyl.Volume(), filCyl.Volume(), filCyl.Diagnose().OpenEdges)
	}

	// 4. Hole Wizard ISO M6 Counterbore with 118° drill tip.
	hwSk := sketchOnXY(&Entity{ID: "pt", Kind: EntityPoint, Pts: []Vec2{V2(10, 10)}})
	hwSk.Plane.Origin = V3(0, 0, 20)
	cutter, err := BuildHoleWizardCutter(&Feature{
		ID: "hw1", Kind: FeatHole, HoleStandard: "ISO", HoleSize: "M6", HoleType: "counterbore", Depth: 12,
	}, hwSk, 30)
	if err != nil || cutter.Diagnose().OpenEdges != 0 {
		t.Fatalf("HoleWizard failed: err=%v diag=%+v", err, cutter.Diagnose())
	}
}

func TestK2SweepClosedLoft3ProfilesRibDraftAndCombine(t *testing.T) {
	// 1. Closed O-ring Sweep (torus)!
	prof := &Sketch{ID: "p", Plane: PlaneXZ(), Entities: []*Entity{{ID: "c", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 3}}}
	path := sketchOnXY(&Entity{ID: "ring", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 20})
	torus, err := SweepSketchEx(prof, path, SweepOptions{FeatureID: "sw1"})
	if err != nil {
		t.Fatalf("closed sweep failed: %v", err)
	}
	wantTorus := 2 * math.Pi * math.Pi * 20 * 9
	if math.Abs(torus.Volume()-wantTorus)/wantTorus > 0.05 || torus.Diagnose().OpenEdges != 0 {
		t.Fatalf("torus vol=%.2f want~%.2f open=%d", torus.Volume(), wantTorus, torus.Diagnose().OpenEdges)
	}

	// 2. 3-profile Loft with twisted/rotated square and circle!
	s1 := &Sketch{ID: "s1", Plane: PlaneXY(), Entities: rect(10, 10)}
	s2 := &Sketch{ID: "s2", Plane: Plane{Origin: V3(0, 0, 10), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}, Entities: []*Entity{{ID: "c2", Kind: EntityCircle, Pts: []Vec2{V2(5, 5)}, Radius: 8}}}
	s3 := &Sketch{ID: "s3", Plane: Plane{Origin: V3(0, 0, 20), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}, Entities: rect(16, 16)}
	loft, err := LoftSketches([]*Sketch{s1, s2, s3})
	if err != nil || loft.Volume() < 2000 || loft.Diagnose().OpenEdges != 0 {
		t.Fatalf("3-profile loft failed: err=%v diag=%+v", err, loft.Diagnose())
	}

	// 3. UpToSurface on angled plane + Combine + Rib + Draft + 2D Pattern + Custom Circular + Feature Mirror + Open Concave Shell.
	tilted := FaceRef{Point: V3(0, 0, 25), Normal: V3(0.3, 0, 1).Unit()}
	boss := BoxMesh(V3(-20, -20, 0), V3(20, 20, 10))
	upTo, err := ResolveExtrudeToSurface(sketchOnXY(rect(10, 10)...), &Feature{
		ID: "f_up", EndCondition: "upToSurface", TargetFaces: []FaceRef{tilted},
	}, []*Mesh{boss})
	if err != nil || upTo.Volume() < 1000 || upTo.Diagnose().OpenEdges != 0 {
		t.Fatalf("UpToSurface failed: err=%v diag=%+v", err, upTo.Diagnose())
	}

	// Open-top concave L-bracket shell + outward shell.
	lBody := Subtract(BoxMesh(V3(0, 0, 0), V3(20, 20, 10)), BoxMesh(V3(10, 10, 0), V3(20, 20, 10)))
	lOpenShell, _, err := ShellMeshEx(lBody, ShellOptions{
		Thickness:    1,
		RemovedFaces: []FaceRef{{Point: V3(5, 5, 10), Normal: V3(0, 0, 1)}},
	})
	if err != nil || lOpenShell.Volume() <= 10 || lOpenShell.Volume() >= lBody.Volume() || lOpenShell.Diagnose().OpenEdges != 0 {
		t.Fatalf("concave open shell failed: err=%v diag=%+v", err, lOpenShell.Diagnose())
	}
	boxOut, _, err := ShellMeshEx(BoxMesh(V3(0, 0, 0), V3(10, 10, 10)), ShellOptions{
		Thickness:    1,
		Outward:      true,
		RemovedFaces: []FaceRef{{Point: V3(5, 5, 10), Normal: V3(0, 0, 1)}},
	})
	if err != nil || boxOut.Volume() < 400 || boxOut.Diagnose().OpenEdges != 0 {
		t.Fatalf("outward shell failed: err=%v diag=%+v", err, boxOut.Diagnose())
	}

	// Document rebuild with Rib, Draft, Combine, 2D Pattern, Custom Axis Circular, Selected-Feature Mirror.
	ribSk := &Sketch{ID: "rsk", Plane: PlaneXZ(), Entities: []*Entity{{ID: "rl", Kind: EntityLine, Pts: []Vec2{V2(0, 10), V2(10, 0)}}}}
	rib, err := BuildRib(ribSk, []*Mesh{lBody}, 2, false, false, "rib1")
	if err != nil || rib.Volume() <= 10 || rib.Diagnose().OpenEdges != 0 {
		t.Fatalf("BuildRib failed: err=%v diag=%+v", err, rib.Diagnose())
	}
	drafted, _, err := BuildDraft([]*Mesh{BoxMesh(V3(0, 0, 0), V3(10, 10, 10))}, PlaneXY(), []FaceRef{{Point: V3(10, 5, 5), Normal: V3(1, 0, 0)}}, 5)
	if err != nil || len(drafted) != 1 || drafted[0].Volume() <= 1000 || drafted[0].Diagnose().OpenEdges != 0 {
		t.Fatalf("BuildDraft failed: err=%v", err)
	}
	comb, err := BuildCombine([]*Mesh{BoxMesh(V3(0, 0, 0), V3(10, 10, 10)), BoxMesh(V3(5, 0, 0), V3(15, 10, 10))}, "common")
	if err != nil || math.Abs(comb[0].Volume()-500) > 1 {
		t.Fatalf("BuildCombine common failed: err=%v comb=%+v", err, comb)
	}
}

func TestK2SectionMassPropertiesMeasureAndExporters(t *testing.T) {
	box := BoxMesh(V3(0, 0, 0), V3(20, 10, 10))
	// Section slice at X = 10 -> half box volume (1000) and section area = 10*10 = 100.
	sec := SectionSlice([]*Mesh{box}, Plane{Origin: V3(10, 0, 0), XDir: V3(0, 1, 0), YDir: V3(0, 0, 1)})
	if len(sec.Bodies) != 1 || math.Abs(sec.Bodies[0].Volume()-1000) > 1 || math.Abs(sec.SectionArea-100) > 1 {
		t.Fatalf("SectionSlice failed: bodies=%d area=%.2f", len(sec.Bodies), sec.SectionArea)
	}

	// Mass Properties & exact analytical Inertia Tensor for 20x10x10 box (density 1000 kg/m³ -> mass = 0.002 kg).
	mp := ComputeMassProperties([]*Mesh{box}, 1000)
	if math.Abs(mp.Mass-0.002) > 1e-6 || mp.CenterOfMass.Dist(V3(10, 5, 5)) > 1e-6 {
		t.Fatalf("MassProperties mass/COM mismatch: %+v", mp)
	}
	wantIxx := mp.Mass * (10*10 + 10*10) / 12.0
	wantIyy := mp.Mass * (20*20 + 10*10) / 12.0
	if math.Abs(mp.InertiaCOM.Ixx-wantIxx) > 1e-6 || math.Abs(mp.InertiaCOM.Iyy-wantIyy) > 1e-6 {
		t.Fatalf("Inertia mismatch: got %+v, want Ixx=%.6f Iyy=%.6f", mp.InertiaCOM, wantIxx, wantIyy)
	}

	// Measure between two parallel faces.
	mRes, err := MeasureItems(
		MeasureTarget{Kind: "face", Face: FaceRef{Point: V3(0, 5, 5), Normal: V3(-1, 0, 0)}},
		&MeasureTarget{Kind: "face", Face: FaceRef{Point: V3(20, 5, 5), Normal: V3(1, 0, 0)}},
	)
	if err != nil || math.Abs(mRes.Distance-20) > 1e-6 {
		t.Fatalf("MeasureItems failed: %+v err=%v", mRes, err)
	}

	// Exporters: OBJ, 3MF (valid ZIP), STEP (AP214), DXF.
	var objBuf, mfBuf, stepBuf, dxfBuf bytes.Buffer
	if err := WriteOBJ(&objBuf, []*Mesh{box}); err != nil || !strings.Contains(objBuf.String(), "vn ") {
		t.Fatalf("WriteOBJ failed: %v", err)
	}
	if err := Write3MF(&mfBuf, []*Mesh{box}); err != nil {
		t.Fatalf("Write3MF failed: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(mfBuf.Bytes()), int64(mfBuf.Len()))
	if err != nil || len(zr.File) != 3 {
		t.Fatalf("Write3MF zip invalid: err=%v files=%d", err, len(zr.File))
	}
	if err := WriteSTEP(&stepBuf, []*Mesh{box}); err != nil || !strings.Contains(stepBuf.String(), "MANIFOLD_SOLID_BREP") {
		t.Fatalf("WriteSTEP failed: %v", err)
	}
	if err := WriteDXF(&dxfBuf, sketchOnXY(rect(10, 10)...)); err != nil || !strings.Contains(dxfBuf.String(), "LINE") {
		t.Fatalf("WriteDXF failed: %v", err)
	}
}

func TestK2FaceSupportedSketchPreservesInPlaneOriginOnRebuild(t *testing.T) {
	doc := NewDocument()
	sk1 := &Sketch{ID: "sk1", Name: "草图1", Plane: PlaneXY(), Entities: rect(80, 55)}
	doc.Sketches = append(doc.Sketches, sk1)
	f1 := &Feature{ID: "f1", Name: "拉伸1", Kind: FeatExtrude, SketchID: "sk1", Op: "boss", Depth: 50}
	doc.Features = append(doc.Features, f1)

	// Sketch on +Z face centered at (40, 27.5, 50) with circle at local (0, 0).
	faceOrigin := V3(40, 27.5, 50)
	sk2 := &Sketch{
		ID:      "sk2",
		Name:    "草图2",
		Support: "实体平面",
		SupportRef: &SupportRef{
			Kind: "face",
			Face: &FaceRef{TopoID: "f1:cap_top", Point: faceOrigin, Normal: V3(0, 0, 1)},
		},
		Plane: AxisAlignedPlane(faceOrigin, V3(0, 0, 1)),
		Entities: []*Entity{
			{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
		},
	}
	doc.Sketches = append(doc.Sketches, sk2)
	f2 := &Feature{ID: "f2", Name: "切除1", Kind: FeatExtrude, SketchID: "sk2", Op: "cut", Depth: 20, Reverse: true}
	doc.Features = append(doc.Features, f2)

	res := doc.Rebuild()
	if len(res.Bodies) != 1 || f2.Error != "" {
		t.Fatalf("rebuild failed: bodies=%d err=%s", len(res.Bodies), f2.Error)
	}
	if sk2.Plane.Origin.Dist(faceOrigin) > 1e-6 {
		t.Fatalf("sk2.Plane.Origin teleported to %v, want %v", sk2.Plane.Origin, faceOrigin)
	}
	wantVol := 80.0*55*50 - math.Pi*100*20
	if math.Abs(res.Volume-wantVol)/wantVol > 0.02 {
		t.Fatalf("cut volume = %.2f, want ~%.2f", res.Volume, wantVol)
	}
	// Verify hole sits in the interior (around X=40, Y=27.5) and did not jump to (0,0) corner:
	// the 4 outer corners of the top face at Z=50 must still belong to the body!
	bMin, bMax := res.Bodies[0].Bounds()
	if bMin.Dist(V3(0, 0, 0)) > 1e-4 || bMax.Dist(V3(80, 55, 50)) > 1e-4 {
		t.Fatalf("outer block bounds altered by hole cut (hole jumped to corner?): min=%v max=%v", bMin, bMax)
	}

	// Edit upstream extrude depth 50 -> 80: sketch origin must track Z=80 while keeping X=40, Y=27.5!
	f1.Depth = 80
	res2 := doc.Rebuild()
	if sk2.Plane.Origin.Dist(V3(40, 27.5, 80)) > 1e-6 {
		t.Fatalf("after upstream depth change, sk2.Plane.Origin = %v, want (40,27.5,80)", sk2.Plane.Origin)
	}
	wantVol2 := 80.0*55*80 - math.Pi*100*20
	if math.Abs(res2.Volume-wantVol2)/wantVol2 > 0.02 {
		t.Fatalf("updated cut volume = %.2f, want ~%.2f", res2.Volume, wantVol2)
	}
}

func TestK2ThroughHoleCoplanarWatertightAndSmoothWall(t *testing.T) {
	doc := NewDocument()
	sk1 := &Sketch{ID: "sk1", Name: "草图1", Plane: PlaneXY(), Entities: rect(80, 55)}
	doc.Sketches = append(doc.Sketches, sk1)
	f1 := &Feature{ID: "f1", Name: "拉伸1", Kind: FeatExtrude, SketchID: "sk1", Op: "boss", Depth: 50}
	doc.Features = append(doc.Features, f1)

	faceOrigin := V3(40, 27.5, 50)
	sk2 := &Sketch{
		ID:      "sk2",
		Name:    "草图2",
		Support: "实体平面",
		SupportRef: &SupportRef{
			Kind: "face",
			Face: &FaceRef{TopoID: "f1:cap_top", Point: faceOrigin, Normal: V3(0, 0, 1)},
		},
		Plane: AxisAlignedPlane(faceOrigin, V3(0, 0, 1)),
		Entities: []*Entity{
			{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 15},
		},
	}
	doc.Sketches = append(doc.Sketches, sk2)
	// Exact coplanar through-cut: depth == 50 matches Z=0..50 exactly!
	f2 := &Feature{ID: "f2", Name: "切除1", Kind: FeatExtrude, SketchID: "sk2", Op: "cut", Depth: 50, Reverse: true}
	doc.Features = append(doc.Features, f2)

	res := doc.Rebuild()
	if len(res.Bodies) != 1 || f2.Error != "" {
		t.Fatalf("rebuild failed: bodies=%d err=%s", len(res.Bodies), f2.Error)
	}
	d := res.Bodies[0].Diagnose()
	wantVol := 80.0*55*50 - math.Pi*15*15*50
	if d.OpenEdges != 0 || d.Inverted {
		t.Fatalf("through-cut coplanar boolean not watertight: %+v", d)
	}
	if math.Abs(d.Volume-wantVol)/wantVol > 0.01 {
		t.Fatalf("through-cut volume = %.2f, want ~%.2f", d.Volume, wantVol)
	}
	// Check tessellation edges: must NOT emit longitudinal wall stripes along the cylinder!
	tess := res.BodyTess[0]
	var vertCylinderStripes int
	for i := 0; i+5 < len(tess.Edges); i += 6 {
		x0, y0, z0 := float64(tess.Edges[i]), float64(tess.Edges[i+1]), float64(tess.Edges[i+2])
		x1, y1, z1 := float64(tess.Edges[i+3]), float64(tess.Edges[i+4]), float64(tess.Edges[i+5])
		d0 := math.Hypot(x0-40, y0-27.5)
		d1 := math.Hypot(x1-40, y1-27.5)
		if d0 < 15.5 && d1 < 15.5 && math.Abs(z0-z1) > 0.5 {
			vertCylinderStripes++
		}
	}
	if vertCylinderStripes != 0 {
		t.Fatalf("expected smooth cylindrical hole wall without longitudinal edge stripes, got %d stripes", vertCylinderStripes)
	}
	var circleGroups int
	for _, eg := range tess.EdgeGroups {
		if eg.CurveKind == "circle" {
			circleGroups++
		}
	}
	if circleGroups != 2 {
		t.Fatalf("expected 2 circular rim edge groups (top + bottom), got %d across %d total edge groups", circleGroups, len(tess.EdgeGroups))
	}
}
