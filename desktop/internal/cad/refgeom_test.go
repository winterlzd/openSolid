package cad

import (
	"math"
	"slices"
	"testing"
)

func almostEq(a, b, tol float64) bool { return math.Abs(a-b) <= tol }
func vecAlmostEq(a, b Vec3, tol float64) bool {
	return almostEq(a.X, b.X, tol) && almostEq(a.Y, b.Y, tol) && almostEq(a.Z, b.Z, tol)
}

func rectEntities(x0, y0, x1, y1 float64) []*Entity {
	return []*Entity{
		{ID: "e1", Kind: EntityLine, Pts: []Vec2{V2(x0, y0), V2(x1, y0)}},
		{ID: "e2", Kind: EntityLine, Pts: []Vec2{V2(x1, y0), V2(x1, y1)}},
		{ID: "e3", Kind: EntityLine, Pts: []Vec2{V2(x1, y1), V2(x0, y1)}},
		{ID: "e4", Kind: EntityLine, Pts: []Vec2{V2(x0, y1), V2(x0, y0)}},
	}
}

func makeBoxWithCylinderDoc() *Document {
	d := NewDocument()
	// Base box: X in [0, 40], Y in [0, 20], Z in [0, 10]
	sk1 := &Sketch{
		ID: "sk1", Name: "草图1", Plane: PlaneXY(), Support: "前视基准面",
		Entities: rectEntities(0, 0, 40, 20),
	}
	f1 := &Feature{ID: "f1", Name: "拉伸1", Kind: FeatExtrude, SketchID: "sk1", Op: "boss", Depth: 10}
	// Cylinder boss on top face f1:cap_top, centered at (20, 10), radius 5, depth 15 (Z in [10, 25])
	sk2 := &Sketch{
		ID: "sk2", Name: "草图2",
		Plane:      Plane{Origin: V3(0, 0, 10), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)},
		Support:    "实体平面",
		SupportRef: &SupportRef{Kind: "face", ID: "f1:cap_top", Face: &FaceRef{TopoID: "f1:cap_top", Point: V3(20, 10, 10), Normal: V3(0, 0, 1)}},
		Entities:   []*Entity{{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(20, 10)}, Radius: 5}},
	}
	f2 := &Feature{ID: "f2", Name: "拉伸2", Kind: FeatExtrude, SketchID: "sk2", Op: "boss", Depth: 15, Merge: false}
	d.Sketches = []*Sketch{sk1, sk2}
	d.Features = []*Feature{f1, f2}
	return d
}

func TestRefPointAllCreationModesAndParametricRebuild(t *testing.T) {
	d := makeBoxWithCylinderDoc()
	res := d.Rebuild()
	if len(res.Bodies) != 2 {
		t.Fatalf("expected 2 bodies, got %d (warnings=%v)", len(res.Bodies), res.Warnings)
	}

	// Find key faces & edges from tessellation.
	var topBoxFace, cylWallFace TopoID
	var circleEdge, edgeX0, edgeY0 TopoID
	for _, tess := range res.BodyTess {
		for _, fg := range tess.FaceGroups {
			if fg.ID == "f1:cap_top" {
				topBoxFace = fg.ID
			}
			if fg.SurfaceKind == SurfaceCylinder && fg.FeatureID == "f2" {
				cylWallFace = fg.ID
			}
		}
		for _, eg := range tess.EdgeGroups {
			if (eg.CurveKind == "circle" || eg.CurveKind == "arc") && almostEq(eg.Center.Z, 25, 0.2) {
				circleEdge = eg.ID
			}
			// Top-face box edges at Z=10: one along X (Y=0), one along Y (X=0)
			if eg.CurveKind == "line" && almostEq(eg.Start.Z, 10, 1e-3) && almostEq(eg.End.Z, 10, 1e-3) {
				if almostEq(eg.Start.Y, 0, 1e-3) && almostEq(eg.End.Y, 0, 1e-3) {
					edgeX0 = eg.ID
				}
				if almostEq(eg.Start.X, 0, 1e-3) && almostEq(eg.End.X, 0, 1e-3) {
					edgeY0 = eg.ID
				}
			}
		}
	}
	if topBoxFace == "" || cylWallFace == "" || circleEdge == "" || edgeX0 == "" || edgeY0 == "" {
		t.Fatalf("missing test topo: top=%q cyl=%q circ=%q ex=%q ey=%q", topBoxFace, cylWallFace, circleEdge, edgeX0, edgeY0)
	}

	// Create a RefPlane offset Z=50 and a RefAxis along Z through (20, 10, 0).
	d.RefPlanes = []*RefPlane{{ID: "rp1", Name: "基准面1", Kind: "offset", BaseRef: "Front", Offset: 50}}
	d.RefAxes = []*RefAxis{{ID: "ra1", Name: "基准轴1", Kind: "twoPoint", Origin: V3(20, 10, 0), Dir: V3(0, 0, 1)}}

	// Bind vertex at (0, 0, 10) on box top corner.
	vEdge, vEnd, _, snapped, ok := BindVertexToTopology(res.Bodies, V3(0, 0, 10), 1e-2)
	if !ok || vEdge == "" || !vecAlmostEq(snapped, V3(0, 0, 10), 1e-3) {
		t.Fatalf("BindVertexToTopology failed: ok=%v edge=%q snap=%+v", ok, vEdge, snapped)
	}

	d.RefPoints = []*RefPoint{
		{ID: "pt_arc_edge", Name: "圆弧心边", Kind: "arc_center", EdgeID: circleEdge},
		{ID: "pt_arc_face", Name: "圆柱心面", Kind: "arc_center", FaceID: cylWallFace},
		{ID: "pt_face", Name: "面中心", Kind: "face_center", FaceID: topBoxFace},
		{ID: "pt_inter_ee", Name: "边交点", Kind: "intersection", EdgeID: edgeX0, SecondEdge: edgeY0},
		{ID: "pt_inter_ap", Name: "轴面交点", Kind: "intersection", AxisID: "ra1", PlaneRef: "rp1"},
		{ID: "pt_proj_pl", Name: "投影到面", Kind: "projection", PointRef: "pt_face", PlaneRef: "rp1"},
		{ID: "pt_proj_fc", Name: "投影到实体面", Kind: "projection", PointRef: "pt_inter_ap", FaceID: topBoxFace},
		{ID: "pt_vert", Name: "顶点", Kind: "vertex", VertexEdge: vEdge, VertexEnd: vEnd},
		{ID: "pt_mid", Name: "中点", Kind: "along_curve", EdgeID: edgeX0, Ratio: 0.5},
		{ID: "pt_dist", Name: "定距点", Kind: "along_curve", EdgeID: edgeX0, UseDist: true, Distance: 10},
		{ID: "pt_dist_flip", Name: "反向定距点", Kind: "along_curve", EdgeID: edgeX0, UseDist: true, Distance: 10, Flip: true},
		{ID: "pt_coords", Name: "手动点", Kind: "coords", Pos: V3(7, 8, 9)},
	}

	res = d.Rebuild()
	if len(res.PointErrors) != 0 {
		t.Fatalf("unexpected RefPoint errors: %+v", res.PointErrors)
	}

	expectPos := func(id string, want Vec3) {
		t.Helper()
		got := d.RefPointByID(id).Pos
		if !vecAlmostEq(got, want, 0.15) {
			t.Errorf("%s: got %+v, want %+v", id, got, want)
		}
	}
	expectPos("pt_arc_edge", V3(20, 10, 25))
	expectPos("pt_arc_face", V3(20, 10, 17.5))
	expectPos("pt_face", V3(20, 10, 10))
	expectPos("pt_inter_ee", V3(0, 0, 10))
	expectPos("pt_inter_ap", V3(20, 10, 50))
	expectPos("pt_proj_pl", V3(20, 10, 50))
	expectPos("pt_proj_fc", V3(20, 10, 10))
	expectPos("pt_vert", V3(0, 0, 10))
	expectPos("pt_mid", V3(20, 0, 10))
	expectPos("pt_coords", V3(7, 8, 9))
	// Distance 10 vs Flip distance 10 on length-40 edge should sum to 40 along X.
	if !almostEq(d.RefPointByID("pt_dist").Pos.X+d.RefPointByID("pt_dist_flip").Pos.X, 40, 1e-3) {
		t.Errorf("flip distance mismatch: dist=%+v flip=%+v", d.RefPointByID("pt_dist").Pos, d.RefPointByID("pt_dist_flip").Pos)
	}

	// Parametric rebuild: change f1 depth from 10 -> 30 and verify ALL dependent points update!
	d.Features[0].Depth = 30
	res = d.RebuildFrom(res)
	if len(res.PointErrors) != 0 {
		t.Fatalf("rebuild point errors after depth edit: %+v", res.PointErrors)
	}
	expectPos("pt_face", V3(20, 10, 30))
	expectPos("pt_arc_edge", V3(20, 10, 45))
	expectPos("pt_arc_face", V3(20, 10, 37.5))
	expectPos("pt_inter_ee", V3(0, 0, 30))
	expectPos("pt_proj_fc", V3(20, 10, 30))
	expectPos("pt_vert", V3(0, 0, 30))
	expectPos("pt_mid", V3(20, 0, 30))
	expectPos("pt_coords", V3(7, 8, 9)) // manual stays fixed

	// Error cases: parallel intersection, out-of-range along_curve.
	badInter := &RefPoint{ID: "bad1", Kind: "intersection", AxisID: "ra1", SecondAxis: "ra1"}
	if err := BuildRefPoint(d, res, badInter); err == nil {
		t.Errorf("expected error for parallel/coincident intersection")
	}
	badCurve := &RefPoint{ID: "bad2", Kind: "along_curve", EdgeID: edgeX0, Ratio: 1.5}
	if err := BuildRefPoint(d, res, badCurve); err == nil {
		t.Errorf("expected error for ratio > 1")
	}
}

func TestRefCSYSOrthonormalizationTransformsAndParametricRebuild(t *testing.T) {
	d := makeBoxWithCylinderDoc()
	res := d.Rebuild()

	d.RefPoints = []*RefPoint{{ID: "pt1", Name: "点1", Kind: "face_center", FaceID: "f1:cap_top"}}
	d.RefCSYS = []*RefCSYS{
		{
			ID:          "cs1",
			Name:        "坐标系1",
			OriginKind:  "refPoint",
			OriginRefID: "pt1",
			XAxisKind:   "vector",
			XAxisVec:    V3(1, 1, 0), // 45° in XY
			YAxisKind:   "vector",
			YAxisVec:    V3(0, 1, 0), // non-orthogonal, must Gram-Schmidt to (-1,1,0)/sqrt2
		},
		{
			ID:         "cs2",
			Name:       "坐标系2",
			OriginKind: "coords",
			OriginPoint: V3(5, 6, 7),
			XAxisKind:  "vector",
			XAxisVec:   V3(0, 0, 1),
			FlipX:      true,
			ZAxisKind:  "vector",
			ZAxisVec:   V3(1, 0, 0),
		},
	}

	res = d.Rebuild()
	if len(res.CSYSErrors) != 0 {
		t.Fatalf("unexpected CSYS errors: %+v", res.CSYSErrors)
	}

	for _, cs := range d.RefCSYS {
		if !cs.IsValid() {
			t.Fatalf("%s invalid frame: %+v", cs.ID, cs)
		}
		if !almostEq(cs.XAxis.Len(), 1, 1e-6) || !almostEq(cs.YAxis.Len(), 1, 1e-6) || !almostEq(cs.ZAxis.Len(), 1, 1e-6) {
			t.Errorf("%s not unit length: %+v", cs.ID, cs)
		}
		if !almostEq(cs.XAxis.Dot(cs.YAxis), 0, 1e-6) || !almostEq(cs.YAxis.Dot(cs.ZAxis), 0, 1e-6) || !almostEq(cs.ZAxis.Dot(cs.XAxis), 0, 1e-6) {
			t.Errorf("%s not orthogonal: %+v", cs.ID, cs)
		}
		if !almostEq(cs.XAxis.Cross(cs.YAxis).Dot(cs.ZAxis), 1, 1e-6) {
			t.Errorf("%s not right-handed: %+v", cs.ID, cs)
		}
	}

	cs1 := d.RefCSYSByID("cs1")
	if !vecAlmostEq(cs1.Origin, V3(20, 10, 10), 1e-3) {
		t.Errorf("cs1 origin mismatch: %+v", cs1.Origin)
	}
	invSq2 := 1 / math.Sqrt2
	if !vecAlmostEq(cs1.XAxis, V3(invSq2, invSq2, 0), 1e-6) || !vecAlmostEq(cs1.YAxis, V3(-invSq2, invSq2, 0), 1e-6) || !vecAlmostEq(cs1.ZAxis, V3(0, 0, 1), 1e-6) {
		t.Errorf("cs1 Gram-Schmidt basis wrong: X=%+v Y=%+v Z=%+v", cs1.XAxis, cs1.YAxis, cs1.ZAxis)
	}

	// Verify WorldToLocal / LocalToWorld and Mat4 round-trip.
	sample := V3(31.5, -4.2, 18.7)
	loc := cs1.WorldToLocal(sample)
	back := cs1.LocalToWorld(loc)
	if !vecAlmostEq(back, sample, 1e-6) {
		t.Errorf("WorldToLocal/LocalToWorld round-trip failed: %+v != %+v", back, sample)
	}
	if !vecAlmostEq(cs1.WorldToLocalMat4().Transform(sample), loc, 1e-6) {
		t.Errorf("WorldToLocalMat4 mismatch")
	}
	if !vecAlmostEq(cs1.LocalToWorldMat4().Transform(loc), sample, 1e-6) {
		t.Errorf("LocalToWorldMat4 mismatch")
	}

	// Parametric update: change f1 depth 10 -> 28, cs1 follows pt1 automatically.
	d.Features[0].Depth = 28
	res = d.RebuildFrom(res)
	if !vecAlmostEq(cs1.Origin, V3(20, 10, 28), 1e-3) {
		t.Errorf("cs1 origin did not follow parametric rebuild: %+v", cs1.Origin)
	}

	// Collinear axes must return error.
	badCS := &RefCSYS{
		ID:        "bad",
		XAxisKind: "vector", XAxisVec: V3(1, 0, 0),
		YAxisKind: "vector", YAxisVec: V3(-2, 0, 0),
	}
	if err := BuildRefCSYS(d, res, badCS); err == nil {
		t.Errorf("expected error for collinear X and Y axes")
	}
}

func TestRefPointAndCSYSDependenciesDeleteSuppressRollbackAndJSON(t *testing.T) {
	d := makeBoxWithCylinderDoc()
	d.RefPoints = []*RefPoint{
		{ID: "pt1", Name: "顶面中心", Kind: "face_center", FaceID: "f1:cap_top"},
		{ID: "pt2", Name: "柱顶中心", Kind: "face_center", FaceID: "f2:cap_top"},
	}
	d.RefCSYS = []*RefCSYS{
		{ID: "cs1", Name: "坐标系1", OriginKind: "refPoint", OriginRefID: "pt1"},
		{ID: "cs2", Name: "坐标系2", OriginKind: "refPoint", OriginRefID: "pt2"},
	}
	res := d.Rebuild()

	// Check parent-child links: f1 -> pt1 -> cs1, f2 -> pt2 -> cs2
	if !slices.Contains(res.ParentChild["f1"], "pt1") || !slices.Contains(res.ParentChild["pt1"], "cs1") {
		t.Fatalf("missing parent-child links: %+v", res.ParentChild)
	}
	imp, err := d.Impact("pt1", res)
	if err != nil || len(imp.Parents) != 1 || imp.Parents[0].ID != "f1" || len(imp.Dependents) != 1 || imp.Dependents[0].ID != "cs1" {
		t.Fatalf("unexpected pt1 impact: %+v err=%v", imp, err)
	}

	// Delete protection: deleting pt1 without cascade fails; with cascade removes pt1 and cs1.
	if _, _, err := d.ApplyHistory(HistoryChange{Action: "delete", ID: "pt1", Kind: "refPoint"}, res); err == nil {
		t.Fatalf("expected non-cascade delete of pt1 to be blocked")
	}
	afterDel, _, err := d.ApplyHistory(HistoryChange{Action: "delete", ID: "pt1", Kind: "refPoint", Cascade: true}, res)
	if err != nil || afterDel.RefPointByID("pt1") != nil || afterDel.RefCSYSByID("cs1") != nil || afterDel.RefPointByID("pt2") == nil {
		t.Fatalf("cascade delete failed: err=%v pts=%d csys=%d", err, len(afterDel.RefPoints), len(afterDel.RefCSYS))
	}

	// Suppress protection: suppressing pt1 without cascade fails; with cascade suppresses pt1 & cs1.
	if _, _, err := d.ApplyHistory(HistoryChange{Action: "suppress", ID: "pt1", Kind: "refPoint"}, res); err == nil {
		t.Fatalf("expected non-cascade suppress of pt1 to be blocked")
	}
	afterSup, supBuild, err := d.ApplyHistory(HistoryChange{Action: "suppress", ID: "pt1", Kind: "refPoint", Cascade: true}, res)
	if err != nil || !afterSup.RefPointByID("pt1").Suppressed || !afterSup.RefCSYSByID("cs1").Suppressed || len(supBuild.CSYSErrors) != 0 {
		t.Fatalf("cascade suppress failed: err=%v errs=%+v", err, supBuild.CSYSErrors)
	}

	// Rollback bar support: rolling back to f1 rolls back f2, pt2, cs2 cleanly with zero errors!
	d.RollbackAfter = "f1"
	rb := d.Rebuild()
	if !rb.RolledBack["f2"] || !rb.RolledBack["pt2"] || !rb.RolledBack["cs2"] {
		t.Fatalf("expected f2/pt2/cs2 rolled back: %+v", rb.RolledBack)
	}
	if rb.RolledBack["pt1"] || rb.RolledBack["cs1"] || len(rb.PointErrors) != 0 || len(rb.CSYSErrors) != 0 {
		t.Fatalf("unexpected errors or wrong rollback: rb=%+v ptErr=%+v csErr=%+v", rb.RolledBack, rb.PointErrors, rb.CSYSErrors)
	}
	d.RollbackAfter = ""

	// JSON persistence round-trip + backward compatibility with legacy RefPoint JSON.
	raw, err := d.Marshal()
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	reopened, err := UnmarshalDocument(raw)
	if err != nil {
		t.Fatalf("UnmarshalDocument failed: %v", err)
	}
	if len(reopened.RefPoints) != 2 || len(reopened.RefCSYS) != 2 || reopened.RefCSYSByID("cs1").OriginRefID != "pt1" {
		t.Fatalf("round-trip lost refgeom: pts=%+v csys=%+v", reopened.RefPoints, reopened.RefCSYS)
	}

	legacyJSON := `{"version":3,"title":"legacy","units":"mm","sketches":[],"features":[],"refPoints":[{"id":"p1","name":"旧点","pos":{"x":1,"y":2,"z":3}}],"nextId":2}`
	leg, err := UnmarshalDocument([]byte(legacyJSON))
	if err != nil || len(leg.RefPoints) != 1 || !vecAlmostEq(leg.RefPoints[0].Pos, V3(1, 2, 3), 1e-6) {
		t.Fatalf("legacy RefPoint JSON failed: err=%v doc=%+v", err, leg)
	}
}

func TestMassPropertiesAndMeasureInCustomCSYS(t *testing.T) {
	// Box [0..40] x [0..20] x [0..10], COM = (20, 10, 5)
	d := NewDocument()
	sk := &Sketch{
		ID: "sk1", Plane: PlaneXY(),
		Entities: rectEntities(0, 0, 40, 20),
	}
	d.Sketches = []*Sketch{sk}
	d.Features = []*Feature{{ID: "f1", Kind: FeatExtrude, SketchID: "sk1", Op: "boss", Depth: 10}}
	res := d.Rebuild()

	worldMP := ComputeMassProperties(res.Bodies, 1000)

	// Custom CSYS placed at box COM (20, 10, 5) rotated +90° around Z:
	// local X = world +Y, local Y = world -X, local Z = world +Z
	cs := &RefCSYS{
		ID: "cs_com", Name: "质心坐标系",
		OriginKind: "coords", OriginPoint: V3(20, 10, 5),
		XAxisKind: "vector", XAxisVec: V3(0, 1, 0),
		YAxisKind: "vector", YAxisVec: V3(-1, 0, 0),
	}
	if err := BuildRefCSYS(d, res, cs); err != nil {
		t.Fatalf("BuildRefCSYS failed: %v", err)
	}

	localMP := ComputeMassPropertiesInCSYS(res.Bodies, 1000, cs)
	if !almostEq(localMP.Volume, worldMP.Volume, 1e-3) || !almostEq(localMP.Mass, worldMP.Mass, 1e-6) {
		t.Fatalf("invariant mass/volume changed: world=%+v local=%+v", worldMP, localMP)
	}
	if !vecAlmostEq(localMP.CenterOfMass, V3(0, 0, 0), 1e-3) {
		t.Errorf("COM in COM-centered CSYS should be (0,0,0), got %+v", localMP.CenterOfMass)
	}
	if !vecAlmostEq(localMP.BoundsMin, V3(-10, -20, -5), 1e-3) || !vecAlmostEq(localMP.BoundsMax, V3(10, 20, 5), 1e-3) {
		t.Errorf("local bounds mismatch: min=%+v max=%+v", localMP.BoundsMin, localMP.BoundsMax)
	}
	// Under 90° Z rotation, Ixx and Iyy swap, Izz is unchanged, and InertiaOrig == InertiaCOM at COM!
	if !almostEq(localMP.InertiaCOM.Ixx, worldMP.InertiaCOM.Iyy, 1e-4) ||
		!almostEq(localMP.InertiaCOM.Iyy, worldMP.InertiaCOM.Ixx, 1e-4) ||
		!almostEq(localMP.InertiaCOM.Izz, worldMP.InertiaCOM.Izz, 1e-4) ||
		!almostEq(localMP.InertiaOrig.Ixx, localMP.InertiaCOM.Ixx, 1e-4) {
		t.Errorf("inertia rotation mismatch: worldCOM=%+v localCOM=%+v localOrig=%+v", worldMP.InertiaCOM, localMP.InertiaCOM, localMP.InertiaOrig)
	}

	// Measure single point (20, 15, 5) in cs -> local coords should be (5, 0, 0)
	m1, err := MeasureItemsInCSYS(MeasureTarget{Kind: "point", Point: V3(20, 15, 5)}, nil, cs)
	if err != nil || !almostEq(m1.Dx, 5, 1e-6) || !almostEq(m1.Dy, 0, 1e-6) || !almostEq(m1.Dz, 0, 1e-6) {
		t.Errorf("MeasureItemsInCSYS single point wrong: %+v err=%v", m1, err)
	}
	// Measure delta from (20, 10, 5) to (20, 18, 8) -> local ΔX=8, ΔY=0, ΔZ=3
	m2, err := MeasureItemsInCSYS(
		MeasureTarget{Kind: "point", Point: V3(20, 10, 5)},
		&MeasureTarget{Kind: "point", Point: V3(20, 18, 8)},
		cs,
	)
	if err != nil || !almostEq(m2.Dx, 8, 1e-6) || !almostEq(m2.Dy, 0, 1e-6) || !almostEq(m2.Dz, 3, 1e-6) {
		t.Errorf("MeasureItemsInCSYS two-point delta wrong: %+v err=%v", m2, err)
	}
}
