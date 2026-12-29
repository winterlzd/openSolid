package cad

import (
	"math"
	"testing"
)

func findFaceTopoID(t *testing.T, build *BuildResult, match func(FaceGroup) bool) TopoID {
	t.Helper()
	for _, tess := range build.BodyTess {
		if tess == nil {
			continue
		}
		for _, f := range tess.FaceGroups {
			if match(f) {
				return f.ID
			}
		}
	}
	t.Fatal("expected matching face TopoID in part build")
	return ""
}

func findEdgeTopoID(t *testing.T, build *BuildResult, match func(EdgeGroup) bool) TopoID {
	t.Helper()
	for _, tess := range build.BodyTess {
		if tess == nil {
			continue
		}
		for _, e := range tess.EdgeGroups {
			if match(e) {
				return e.ID
			}
		}
	}
	t.Fatal("expected matching edge TopoID in part build")
	return ""
}

func assertMeasureNear(t *testing.T, label string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Fatalf("%s = %.6f, want %.6f (tol %.6g)", label, got, want, tol)
	}
}

func assertMeasureVec3Near(t *testing.T, label string, got, want Vec3, tol float64) {
	t.Helper()
	if d := got.Dist(want); d > tol {
		t.Fatalf("%s = %v, want %v (dist=%.6g > %.6g)", label, got, want, d, tol)
	}
}

func TestAssemblyResolveMeasurementLinesFacesPointsAndPose(t *testing.T) {
	block := NewPresetPart("block") // 40x40x30: X[-20,20], Y[-20,20], Z[0,30]
	blockBuild := block.Rebuild()

	topFaceID := findFaceTopoID(t, blockBuild, func(f FaceGroup) bool {
		return f.Planar && f.Normal.Z > 0.9 && math.Abs(f.Origin.Z-30) < 1e-3
	})
	posXFaceID := findFaceTopoID(t, blockBuild, func(f FaceGroup) bool {
		return f.Planar && f.Normal.X > 0.9 && math.Abs(f.Origin.X-20) < 1e-3
	})
	topEdgeXID := findEdgeTopoID(t, blockBuild, func(e EdgeGroup) bool {
		if e.CurveKind != "line" {
			return false
		}
		return math.Abs(e.Start.Z-30) < 1e-3 && math.Abs(e.End.Z-30) < 1e-3 &&
			math.Abs(e.Start.Y-20) < 1e-3 && math.Abs(e.End.Y-20) < 1e-3 &&
			math.Abs(e.Start.Dist(e.End)-40) < 1e-3
	})

	// c1 is at identity; c2 is translated and rotated 90 deg around Z.
	// An active exploded view moves c2 by +200 in Z, which ResolveMeasurement must ignore.
	p1 := IdentityPose()
	p2 := Pose{Pos: V3(100, 50, 10), Rot: QuatFromAxisAngle(V3(0, 0, 1), math.Pi/2)}

	asm := NewAssemblyDoc("direct-measure")
	asm.Components = []*AssemblyComponent{
		{ID: "c1", Name: "方块<1>", PartName: "方块", InstanceNum: 1, EmbeddedPart: block, Pose: p1, Fixed: true},
		{ID: "c2", Name: "方块<2>", PartName: "方块", InstanceNum: 2, EmbeddedPart: block, Pose: p2, Fixed: true},
	}
	asm.ExplodedViews = []*ExplodedView{{
		ID:   "ev1",
		Name: "爆炸1",
		Steps: []ExplodeStep{{
			ID:           "s1",
			ComponentIDs: []string{"c2"},
			Direction:    V3(0, 0, 1),
			Distance:     200,
		}},
	}}
	asm.ActiveExplodeID = "ev1"

	res := asm.Rebuild(nil)

	vertex := V3(20, 20, 30)
	id := blockBuild.BodyTess[0].VertexID(vertex)
	for instance, pose := range map[string]Pose{"c1": p1, "c2": p2} {
		resolved, err := res.ResolveMeasurement(instance, MeasureTarget{Kind: "vertex", VertexID: id, Point: V3(-10, -20, -30)})
		if err != nil || id == "" {
			t.Fatal(instance, id, err)
		}
		assertMeasureVec3Near(t, instance, resolved.Point, pose.ToMat4().Transform(vertex), 1e-8)
	}

	// 1. Face-to-face parallel distance (top face of c1 at z=30 vs top face of c2 at z=40 -> 10 mm).
	// Intentionally supply bogus viewport coordinates to verify topology + Comp.Pose takes precedence.
	f1, err := res.ResolveMeasurement("c1", MeasureTarget{
		Kind: "face",
		Face: FaceRef{TopoID: topFaceID, Point: V3(999, 999, 999), Normal: V3(1, 0, 0)},
	})
	if err != nil {
		t.Fatalf("ResolveMeasurement c1 topFace: %v", err)
	}
	f2, err := res.ResolveMeasurement("c2", MeasureTarget{
		Kind: "face",
		Face: FaceRef{TopoID: topFaceID, Point: V3(-999, -999, -999), Normal: V3(0, 1, 0)},
	})
	if err != nil {
		t.Fatalf("ResolveMeasurement c2 topFace: %v", err)
	}
	outFF, err := MeasureItems(f1, &f2)
	if err != nil {
		t.Fatalf("MeasureItems face-face parallel: %v", err)
	}
	if outFF.Kind != "face-face" {
		t.Fatalf("outFF.Kind = %q, want face-face", outFF.Kind)
	}
	assertMeasureNear(t, "parallel top face dist", outFF.Distance, 10, 1e-6)
	assertMeasureNear(t, "parallel top face dz", outFF.Dz, 10, 1e-6)

	// Single face area: 40 x 40 = 1600 mm^2.
	outSingleFace, err := MeasureItems(f1, nil)
	if err != nil {
		t.Fatalf("MeasureItems single face: %v", err)
	}
	assertMeasureNear(t, "top face area", outSingleFace.Area, 1600, 1e-3)

	// 2. Rotated face-to-face angle: c1 +X face (normal +X) vs c2 +X face rotated +90 deg around Z (normal +Y).
	fx1, err := res.ResolveMeasurement("c1", MeasureTarget{Kind: "face", Face: FaceRef{TopoID: posXFaceID}})
	if err != nil {
		t.Fatalf("ResolveMeasurement c1 posXFace: %v", err)
	}
	fx2, err := res.ResolveMeasurement("c2", MeasureTarget{Kind: "face", Face: FaceRef{TopoID: posXFaceID}})
	if err != nil {
		t.Fatalf("ResolveMeasurement c2 posXFace: %v", err)
	}
	outAngle, err := MeasureItems(fx1, &fx2)
	if err != nil {
		t.Fatalf("MeasureItems face angle: %v", err)
	}
	if outAngle.Kind != "face-angle" {
		t.Fatalf("outAngle.Kind = %q, want face-angle", outAngle.Kind)
	}
	assertMeasureNear(t, "rotated face angle", outAngle.AngleDeg, 90, 1e-6)

	// 3. Straight edges across rotated/translated instances:
	// c1 edge: (-20,20,30) -> (20,20,30).
	// c2 edge rotated +90 deg around Z then + (100,50,10): (80,30,40) -> (80,70,40).
	// Closest points are (20,20,30) and (80,30,40), dist = sqrt(60^2 + 10^2 + 10^2) = sqrt(3800), angle = 90 deg.
	e1, err := res.ResolveMeasurement("c1", MeasureTarget{
		Kind: "edge",
		Edge: EdgeRef{TopoID: topEdgeXID, A: V3(123, 456, 789), B: V3(0, 0, 0)},
	})
	if err != nil {
		t.Fatalf("ResolveMeasurement c1 edge: %v", err)
	}
	e2, err := res.ResolveMeasurement("c2", MeasureTarget{
		Kind: "edge",
		Edge: EdgeRef{TopoID: topEdgeXID},
	})
	if err != nil {
		t.Fatalf("ResolveMeasurement c2 edge: %v", err)
	}
	outSingleEdge, err := MeasureItems(e1, nil)
	if err != nil {
		t.Fatalf("MeasureItems single edge: %v", err)
	}
	assertMeasureNear(t, "single edge length", outSingleEdge.Length, 40, 1e-6)

	outEE, err := MeasureItems(e1, &e2)
	if err != nil {
		t.Fatalf("MeasureItems edge-edge: %v", err)
	}
	assertMeasureNear(t, "edge-edge dist", outEE.Distance, math.Sqrt(3800), 1e-6)
	assertMeasureNear(t, "edge-edge angle", outEE.AngleDeg, 90, 1e-6)
	assertMeasureVec3Near(t, "edge-edge closest[0]", outEE.Closest[0], V3(20, 20, 30), 1e-6)
	assertMeasureVec3Near(t, "edge-edge closest[1]", outEE.Closest[1], V3(80, 30, 40), 1e-6)

	// 4. Datum plane in component local coordinates transformed by pose:
	// Local plane z=5 on c2 -> world plane z=15, normal (0,0,1). Distance to c1 top face (z=30) = 15.
	pl2, err := res.ResolveMeasurement("c2", MeasureTarget{
		Kind:   "plane",
		Point:  V3(0, 0, 5),
		Normal: V3(0, 0, 1),
	})
	if err != nil {
		t.Fatalf("ResolveMeasurement c2 plane: %v", err)
	}
	outPlaneFace, err := MeasureItems(f1, &pl2)
	if err != nil {
		t.Fatalf("MeasureItems face-plane: %v", err)
	}
	assertMeasureNear(t, "face-plane dist", outPlaneFace.Distance, 15, 1e-6)

	// 5. Local points & vertices transformed to world coordinates:
	// Local (10, 0, 5) on c2 rotated +90 deg around Z -> (0, 10, 5) + (100, 50, 10) = (100, 60, 15).
	pt1, err := res.ResolveMeasurement("c1", MeasureTarget{Kind: "point", Point: V3(10, 20, 30)})
	if err != nil {
		t.Fatalf("ResolveMeasurement c1 point: %v", err)
	}
	pt2, err := res.ResolveMeasurement("c2", MeasureTarget{Kind: "vertex", Point: V3(10, 0, 5)})
	if err != nil {
		t.Fatalf("ResolveMeasurement c2 vertex: %v", err)
	}
	outSinglePt, err := MeasureItems(pt2, nil)
	if err != nil {
		t.Fatalf("MeasureItems single point: %v", err)
	}
	assertMeasureVec3Near(t, "single point world", V3(outSinglePt.Dx, outSinglePt.Dy, outSinglePt.Dz), V3(100, 60, 15), 1e-6)

	outPP, err := MeasureItems(pt1, &pt2)
	if err != nil {
		t.Fatalf("MeasureItems point-point: %v", err)
	}
	assertMeasureNear(t, "point-point dist", outPP.Distance, V3(10, 20, 30).Dist(V3(100, 60, 15)), 1e-6)
}

func TestAssemblyResolveMeasurementCircularEdges(t *testing.T) {
	shaft := NewPresetPart("shaft") // R=10, Z in [0, 60]
	block := NewPresetPart("block") // 40x40x30
	shaftBuild := shaft.Rebuild()
	blockBuild := block.Rebuild()

	bottomCircleID := findEdgeTopoID(t, shaftBuild, func(e EdgeGroup) bool {
		return e.CurveKind == "circle" && math.Abs(e.Center.Z) < 1e-3 && math.Abs(e.Radius-10) < 1e-3
	})
	cylFaceID := findFaceTopoID(t, shaftBuild, func(f FaceGroup) bool {
		return !f.Planar && f.SurfaceKind == SurfaceCylinder
	})
	blockTopFaceID := findFaceTopoID(t, blockBuild, func(f FaceGroup) bool {
		return f.Planar && f.Normal.Z > 0.9 && math.Abs(f.Origin.Z-30) < 1e-3
	})
	blockTopEdgeID := findEdgeTopoID(t, blockBuild, func(e EdgeGroup) bool {
		return e.CurveKind == "line" &&
			math.Abs(e.Start.Z-30) < 1e-3 && math.Abs(e.End.Z-30) < 1e-3 &&
			math.Abs(e.Start.X-20) < 1e-3 && math.Abs(e.End.X-20) < 1e-3
	})

	// Rotate both shafts by 90 deg around X so their circle normals point along -Y (parallel).
	// s1 center at (0, 0, 30); s2 center at (50, 0, 30).
	// Circle radius = 10 each -> shortest distance between parallel coplanar circles = 50 - 10 - 10 = 30.
	rotX90 := QuatFromAxisAngle(V3(1, 0, 0), math.Pi/2)
	asm := NewAssemblyDoc("circle-measure")
	asm.Components = []*AssemblyComponent{
		{ID: "s1", Name: "销轴<1>", PartName: "销轴", InstanceNum: 1, EmbeddedPart: shaft, Pose: Pose{Pos: V3(0, 0, 30), Rot: rotX90}, Fixed: true},
		{ID: "s2", Name: "销轴<2>", PartName: "销轴", InstanceNum: 2, EmbeddedPart: shaft, Pose: Pose{Pos: V3(50, 0, 30), Rot: rotX90}, Fixed: true},
		{ID: "b1", Name: "方块<1>", PartName: "方块", InstanceNum: 1, EmbeddedPart: block, Pose: Pose{Pos: V3(0, 40, 0), Rot: IdentityQuat()}, Fixed: true},
	}
	res := asm.Rebuild(nil)

	c1, err := res.ResolveMeasurement("s1", MeasureTarget{Kind: "edge", Edge: EdgeRef{TopoID: bottomCircleID}})
	if err != nil {
		t.Fatalf("ResolveMeasurement s1 circle: %v", err)
	}
	c2, err := res.ResolveMeasurement("s2", MeasureTarget{Kind: "edge", Edge: EdgeRef{TopoID: bottomCircleID}})
	if err != nil {
		t.Fatalf("ResolveMeasurement s2 circle: %v", err)
	}

	// Single circular edge: exact analytic length 2*pi*R and radius 10.
	outSingle, err := MeasureItems(c1, nil)
	if err != nil {
		t.Fatalf("MeasureItems single circle: %v", err)
	}
	if outSingle.Kind != "arc" {
		t.Fatalf("outSingle.Kind = %q, want arc", outSingle.Kind)
	}
	assertMeasureNear(t, "circle radius", outSingle.Radius, 10, 1e-6)
	assertMeasureNear(t, "circle length", outSingle.Length, 2*math.Pi*10, 1e-6)

	// Circle-to-circle shortest distance across two instances sharing the same TopoID.
	outCC, err := MeasureItems(c1, &c2)
	if err != nil {
		t.Fatalf("MeasureItems circle-circle: %v", err)
	}
	assertMeasureNear(t, "circle-circle min dist", outCC.Distance, 30, 1e-6)
	assertMeasureVec3Near(t, "circle-circle closest[0]", outCC.Closest[0], V3(10, 0, 30), 1e-6)
	assertMeasureVec3Near(t, "circle-circle closest[1]", outCC.Closest[1], V3(40, 0, 30), 1e-6)

	// Circle-to-straight-edge shortest distance:
	// s1 circle lies in y=0 plane, center (0,0,30), R=10.
	// b1 edge runs from (20, 20, 30) to (20, 60, 30).
	// Closest points: (10, 0, 30) on circle and (20, 20, 30) on segment -> dist = sqrt(10^2 + 20^2) = sqrt(500).
	be, err := res.ResolveMeasurement("b1", MeasureTarget{Kind: "edge", Edge: EdgeRef{TopoID: blockTopEdgeID}})
	if err != nil {
		t.Fatalf("ResolveMeasurement b1 edge: %v", err)
	}
	outCE, err := MeasureItems(c1, &be)
	if err != nil {
		t.Fatalf("MeasureItems circle-edge: %v", err)
	}
	assertMeasureNear(t, "circle-edge min dist", outCE.Distance, math.Sqrt(500), 1e-6)
	assertMeasureVec3Near(t, "circle-edge closest[0]", outCE.Closest[0], V3(10, 0, 30), 1e-6)
	assertMeasureVec3Near(t, "circle-edge closest[1]", outCE.Closest[1], V3(20, 20, 30), 1e-6)

	// Circle-to-planar-face shortest distance:
	// s1 circle spans Z in [20, 40], b1 top face is plane z=30 -> circle intersects plane -> dist = 0.
	bf, err := res.ResolveMeasurement("b1", MeasureTarget{Kind: "face", Face: FaceRef{TopoID: blockTopFaceID}})
	if err != nil {
		t.Fatalf("ResolveMeasurement b1 face: %v", err)
	}
	outCF, err := MeasureItems(c1, &bf)
	if err != nil {
		t.Fatalf("MeasureItems circle-face: %v", err)
	}
	assertMeasureNear(t, "circle-face intersecting dist", outCF.Distance, 0, 1e-6)

	// Circle-to-local-point shortest distance:
	// b1 local point (0, -40, 50) -> world (0, 0, 50). Closest on s1 circle is (0, 0, 40) -> dist = 10.
	bp, err := res.ResolveMeasurement("b1", MeasureTarget{Kind: "point", Point: V3(0, -40, 50)})
	if err != nil {
		t.Fatalf("ResolveMeasurement b1 point: %v", err)
	}
	outCP, err := MeasureItems(c1, &bp)
	if err != nil {
		t.Fatalf("MeasureItems circle-point: %v", err)
	}
	assertMeasureNear(t, "circle-point min dist", outCP.Distance, 10, 1e-6)
	assertMeasureVec3Near(t, "circle-point closest[0]", outCP.Closest[0], V3(0, 0, 40), 1e-6)

	// Non-planar cylindrical face must preserve nonplanar=true so MeasureItems rejects face-face distance.
	cylFace, err := res.ResolveMeasurement("s1", MeasureTarget{Kind: "face", Face: FaceRef{TopoID: cylFaceID}})
	if err != nil {
		t.Fatalf("ResolveMeasurement cylindrical face: %v", err)
	}
	if _, err := MeasureItems(cylFace, &bf); err == nil {
		t.Fatal("expected error measuring distance to cylindrical face")
	}
}

func TestAssemblyResolveMeasurementSameTopoIDInstancesNoMutation(t *testing.T) {
	plate := NewPresetPart("plate") // 80x60x12 with central R=10 through-hole
	plateBuild := plate.Rebuild()

	holeCircleID := findEdgeTopoID(t, plateBuild, func(e EdgeGroup) bool {
		return e.CurveKind == "circle" && math.Abs(e.Center.Z-12) < 1e-3 && math.Abs(e.Radius-10) < 1e-3
	})
	topFaceID := findFaceTopoID(t, plateBuild, func(f FaceGroup) bool {
		return f.Planar && f.Normal.Z > 0.9 && math.Abs(f.Origin.Z-12) < 1e-3
	})

	asm := NewAssemblyDoc("shared-part")
	asm.Components = []*AssemblyComponent{
		{ID: "p1", Name: "安装板<1>", PartName: "安装板", InstanceNum: 1, EmbeddedPart: plate, Pose: Pose{Pos: V3(0, 0, 0), Rot: IdentityQuat()}, Fixed: true},
		{ID: "p2", Name: "安装板<2>", PartName: "安装板", InstanceNum: 2, EmbeddedPart: plate, Pose: Pose{Pos: V3(100, 0, 25), Rot: QuatFromAxisAngle(V3(0, 0, 1), math.Pi/3)}, Fixed: true},
	}
	res := asm.Rebuild(nil)

	// Resolve same circular TopoID on p1, then p2, then p1 again to verify shared PartBuild is never mutated.
	c1a, err := res.ResolveMeasurement("p1", MeasureTarget{Kind: "edge", Edge: EdgeRef{TopoID: holeCircleID}})
	if err != nil {
		t.Fatalf("ResolveMeasurement p1 hole circle: %v", err)
	}
	c2, err := res.ResolveMeasurement("p2", MeasureTarget{Kind: "edge", Edge: EdgeRef{TopoID: holeCircleID}})
	if err != nil {
		t.Fatalf("ResolveMeasurement p2 hole circle: %v", err)
	}
	c1b, err := res.ResolveMeasurement("p1", MeasureTarget{Kind: "edge", Edge: EdgeRef{TopoID: holeCircleID}})
	if err != nil {
		t.Fatalf("ResolveMeasurement p1 hole circle second call: %v", err)
	}
	assertMeasureVec3Near(t, "p1 circle center stable", c1a.Center(), c1b.Center(), 1e-9)
	assertMeasureVec3Near(t, "p1 circle center", c1a.Center(), V3(0, 0, 12), 1e-6)
	assertMeasureVec3Near(t, "p2 circle center", c2.Center(), V3(100, 0, 37), 1e-6)

	// Parallel circles in z=12 and z=37, centers 100 mm apart in X, each R=10:
	// horizontal gap = 100 - 20 = 80, vertical gap = 25 -> dist = sqrt(80^2 + 25^2) = sqrt(7025).
	outCC, err := MeasureItems(c1a, &c2)
	if err != nil {
		t.Fatalf("MeasureItems shared hole circles: %v", err)
	}
	assertMeasureNear(t, "shared hole circle dist", outCC.Distance, math.Sqrt(80*80+25*25), 1e-6)

	// Same planar face TopoID on p1 (z=12) and p2 (z=37) -> distance 25 mm.
	f1, err := res.ResolveMeasurement("p1", MeasureTarget{Kind: "face", Face: FaceRef{TopoID: topFaceID}})
	if err != nil {
		t.Fatalf("ResolveMeasurement p1 top face: %v", err)
	}
	f2, err := res.ResolveMeasurement("p2", MeasureTarget{Kind: "face", Face: FaceRef{TopoID: topFaceID}})
	if err != nil {
		t.Fatalf("ResolveMeasurement p2 top face: %v", err)
	}
	outFF, err := MeasureItems(f1, &f2)
	if err != nil {
		t.Fatalf("MeasureItems shared top faces: %v", err)
	}
	assertMeasureNear(t, "shared top face dist", outFF.Distance, 25, 1e-6)
}

func TestAssemblyResolveMeasurementPatternsAndNested(t *testing.T) {
	block := NewPresetPart("block") // 40x40x30
	blockBuild := block.Rebuild()
	posXFaceID := findFaceTopoID(t, blockBuild, func(f FaceGroup) bool {
		return f.Planar && f.Normal.X > 0.9 && math.Abs(f.Origin.X-20) < 1e-3
	})
	topFaceID := findFaceTopoID(t, blockBuild, func(f FaceGroup) bool {
		return f.Planar && f.Normal.Z > 0.9 && math.Abs(f.Origin.Z-30) < 1e-3
	})

	// 1. Direct linear + circular patterns on top-level parts.
	directAsm := NewAssemblyDoc("direct-patterns")
	directAsm.Components = []*AssemblyComponent{
		nestedBlock("c1", "合金钢", 7850, Pose{Pos: V3(50, 0, 0), Rot: IdentityQuat()}, block),
	}
	directAsm.Patterns = []*ComponentPattern{
		{ID: "pLin", Name: "线性", Kind: "linear", SourceIDs: []string{"c1"}, Dir1: V3(1, 0, 0), Spacing1: 60, Count1: 2, Count2: 1},
		{ID: "pCirc", Name: "圆周", Kind: "circular", SourceIDs: []string{"c1"}, AxisOrigin: V3(0, 0, 0), AxisDir: V3(0, 0, 1), AngleDeg: 360, Count1: 4, EqualSpacing: true},
	}
	directRes := directAsm.Rebuild(nil)

	// Source c1 (+X face at x=70) vs linear copy pLin:c1:1:0 (+X face at x=130) -> distance 60.
	fSrc, err := directRes.ResolveMeasurement("c1", MeasureTarget{Kind: "face", Face: FaceRef{TopoID: posXFaceID}})
	if err != nil {
		t.Fatalf("ResolveMeasurement c1: %v", err)
	}
	fLin, err := directRes.ResolveMeasurement("pLin:c1:1:0", MeasureTarget{Kind: "face", Face: FaceRef{TopoID: posXFaceID}})
	if err != nil {
		t.Fatalf("ResolveMeasurement pLin:c1:1:0: %v", err)
	}
	outLin, err := MeasureItems(fSrc, &fLin)
	if err != nil {
		t.Fatalf("MeasureItems linear pattern: %v", err)
	}
	assertMeasureNear(t, "direct linear pattern face dist", outLin.Distance, 60, 1e-6)

	// Source c1 (+X face normal +X) vs circular copy pCirc:c1:1 rotated 90 deg (+X face normal +Y) -> angle 90 deg.
	fCirc, err := directRes.ResolveMeasurement("pCirc:c1:1", MeasureTarget{Kind: "face", Face: FaceRef{TopoID: posXFaceID}})
	if err != nil {
		t.Fatalf("ResolveMeasurement pCirc:c1:1: %v", err)
	}
	outCirc, err := MeasureItems(fSrc, &fCirc)
	if err != nil {
		t.Fatalf("MeasureItems circular pattern: %v", err)
	}
	assertMeasureNear(t, "direct circular pattern face angle", outCirc.AngleDeg, 90, 1e-6)

	// 2. Nested sub-assembly with inner linear pattern + outer circular pattern.
	// sub has b1 at (40,0,0) and inner linear copy pLin:b1:1:0 at (90,0,0).
	// root places sub at (10,0,0) and circularly patterns sub 3 times around Z (0, 120, 240 deg).
	subAsm := NewAssemblyDoc("inner-lin")
	subAsm.Components = []*AssemblyComponent{
		nestedBlock("b1", "合金钢", 7850, Pose{Pos: V3(40, 0, 0), Rot: IdentityQuat()}, block),
	}
	subAsm.Patterns = []*ComponentPattern{
		{ID: "pLin", Name: "内线性", Kind: "linear", SourceIDs: []string{"b1"}, Dir1: V3(1, 0, 0), Spacing1: 50, Count1: 2, Count2: 1},
	}

	rootAsm := NewAssemblyDoc("outer-circ")
	rootAsm.Components = []*AssemblyComponent{
		nestedSub("sub", subAsm, Pose{Pos: V3(10, 0, 0), Rot: IdentityQuat()}),
	}
	rootAsm.Patterns = []*ComponentPattern{
		{ID: "pCirc", Name: "外圆周", Kind: "circular", SourceIDs: []string{"sub"}, AxisOrigin: V3(0, 0, 0), AxisDir: V3(0, 0, 1), AngleDeg: 360, Count1: 3, EqualSpacing: true},
	}
	nestedRes := rootAsm.Rebuild(nil)

	// Inner linear leaves inside sub: sub/b1 (+X face x=70) vs sub/pLin:b1:1:0 (+X face x=120) -> 50 mm.
	n1, err := nestedRes.ResolveMeasurement("sub/b1", MeasureTarget{Kind: "face", Face: FaceRef{TopoID: posXFaceID}})
	if err != nil {
		t.Fatalf("ResolveMeasurement sub/b1: %v", err)
	}
	n2, err := nestedRes.ResolveMeasurement("sub/pLin:b1:1:0", MeasureTarget{Kind: "face", Face: FaceRef{TopoID: posXFaceID}})
	if err != nil {
		t.Fatalf("ResolveMeasurement sub/pLin:b1:1:0: %v", err)
	}
	outInner, err := MeasureItems(n1, &n2)
	if err != nil {
		t.Fatalf("MeasureItems inner linear pattern: %v", err)
	}
	assertMeasureNear(t, "inner linear pattern dist", outInner.Distance, 50, 1e-6)

	// Outer circular copy of inner linear copy: pCirc:sub:1/pLin:b1:1:0.
	// Local origin (0,0,0) of sub/pLin:b1:1:0 is at (100,0,0).
	// Rotated +120 deg around Z -> (-50, 50*sqrt(3), 0).
	// Distance between those two local origins = 100 * sqrt(3).
	ptOrig, err := nestedRes.ResolveMeasurement("sub/pLin:b1:1:0", MeasureTarget{Kind: "point", Point: V3(0, 0, 0)})
	if err != nil {
		t.Fatalf("ResolveMeasurement sub/pLin:b1:1:0 point: %v", err)
	}
	ptOuter, err := nestedRes.ResolveMeasurement("pCirc:sub:1/pLin:b1:1:0", MeasureTarget{Kind: "point", Point: V3(0, 0, 0)})
	if err != nil {
		t.Fatalf("ResolveMeasurement pCirc:sub:1/pLin:b1:1:0 point: %v", err)
	}
	outOuter, err := MeasureItems(ptOrig, &ptOuter)
	if err != nil {
		t.Fatalf("MeasureItems outer circular pattern: %v", err)
	}
	assertMeasureNear(t, "outer circular pattern point dist", outOuter.Distance, 100*math.Sqrt(3), 1e-6)

	// 3. Two-level nested sub-assembly full leaf path (top/mid/c1).
	pTop := Pose{Pos: V3(100, 20, 10), Rot: QuatFromAxisAngle(V3(0, 0, 1), math.Pi/2)}
	pMid := Pose{Pos: V3(30, -10, 5), Rot: QuatFromAxisAngle(V3(1, 0, 0), math.Pi/2)}
	pLeaf := Pose{Pos: V3(0, 0, 20), Rot: IdentityQuat()}

	leafAsm, midAsm, topAsm := NewAssemblyDoc("leaf"), NewAssemblyDoc("mid"), NewAssemblyDoc("top")
	leafAsm.Components = []*AssemblyComponent{nestedBlock("c1", "铝合金", 2700, pLeaf, block)}
	midAsm.Components = []*AssemblyComponent{nestedSub("mid", leafAsm, pMid)}
	topAsm.Components = []*AssemblyComponent{nestedSub("top", midAsm, pTop)}
	twoLevelRes := topAsm.Rebuild(nil)

	composed := pTop.Mul(pMid).Mul(pLeaf)
	resolvedFace, err := twoLevelRes.ResolveMeasurement("top/mid/c1", MeasureTarget{Kind: "face", Face: FaceRef{TopoID: topFaceID}})
	if err != nil {
		t.Fatalf("ResolveMeasurement top/mid/c1 face: %v", err)
	}
	wantNormal := composed.TransformDir(V3(0, 0, 1)).Unit()
	wantPoint := composed.TransformPoint(V3(0, 0, 30))
	assertMeasureVec3Near(t, "two-level face normal", resolvedFace.Face.Normal, wantNormal, 1e-6)
	assertMeasureNear(t, "two-level face plane offset", resolvedFace.Face.Point.Sub(wantPoint).Dot(wantNormal), 0, 1e-6)
}

func TestAssemblyResolveMeasurementInvalidReferences(t *testing.T) {
	block := NewPresetPart("block")
	blockBuild := block.Rebuild()
	validFaceID := findFaceTopoID(t, blockBuild, func(f FaceGroup) bool { return f.Planar })
	validEdgeID := findEdgeTopoID(t, blockBuild, func(e EdgeGroup) bool { return e.CurveKind == "line" })

	subVisible := NewAssemblyDoc("subVis")
	subVisible.Components = []*AssemblyComponent{nestedBlock("b1", "合金钢", 7850, IdentityPose(), block)}

	subHidden := NewAssemblyDoc("subHid")
	subHidden.Components = []*AssemblyComponent{nestedBlock("b1", "合金钢", 7850, IdentityPose(), block)}

	subSuppressed := NewAssemblyDoc("subSup")
	subSuppressed.Components = []*AssemblyComponent{nestedBlock("b1", "合金钢", 7850, IdentityPose(), block)}

	hiddenComp := nestedBlock("cHid", "合金钢", 7850, IdentityPose(), block)
	hiddenComp.Hidden = true

	suppressedComp := nestedBlock("cSup", "合金钢", 7850, IdentityPose(), block)
	suppressedComp.Suppressed = true

	badCfgComp := nestedBlock("cBadCfg", "合金钢", 7850, IdentityPose(), block)
	badCfgComp.ConfigurationID = "missing-row"

	unresolvedComp := &AssemblyComponent{
		ID: "cMissingPart", Name: "缺失零件<1>", PartName: "缺失", InstanceNum: 1, Pose: IdentityPose(), Fixed: true,
	}

	hidSubComp := nestedSub("subHid", subHidden, IdentityPose())
	hidSubComp.Hidden = true

	supSubComp := nestedSub("subSup", subSuppressed, IdentityPose())
	supSubComp.Suppressed = true

	asm := NewAssemblyDoc("invalid-cases")
	asm.Components = []*AssemblyComponent{
		nestedBlock("cOk", "合金钢", 7850, IdentityPose(), block),
		hiddenComp,
		suppressedComp,
		badCfgComp,
		unresolvedComp,
		nestedSub("subVis", subVisible, IdentityPose()),
		hidSubComp,
		supSubComp,
	}
	res := asm.Rebuild(nil)

	// Also build a component with a failed PartBuild.Error.
	failedBuildRes := &AssemblyBuildResult{
		ByID: map[string]*ResolvedComponent{
			"cErr": {
				Comp:      &AssemblyComponent{ID: "cErr", Name: "失败零件<1>", Pose: IdentityPose()},
				PartBuild: &BuildResult{Error: "重建后没有实体"},
			},
		},
	}
	treeErrRes := &AssemblyBuildResult{
		TreeError: "装配体存在循环引用",
		ByID:      res.ByID,
	}

	validPt := MeasureTarget{Kind: "point", Point: V3(1, 2, 3)}
	validFace := MeasureTarget{Kind: "face", Face: FaceRef{TopoID: validFaceID}}
	validEdge := MeasureTarget{Kind: "edge", Edge: EdgeRef{TopoID: validEdgeID}}

	cases := []struct {
		name   string
		build  *AssemblyBuildResult
		compID string
		target MeasureTarget
	}{
		{"nil_build", nil, "cOk", validPt},
		{"tree_error", treeErrRes, "cOk", validPt},
		{"empty_component_id", res, "", validPt},
		{"whitespace_component_id", res, "   ", validPt},
		{"unknown_component_id", res, "noSuchComp", validPt},
		{"unknown_nested_leaf", res, "subVis/missing", validPt},
		{"extra_segment_on_part", res, "cOk/b1", validPt},
		{"subassembly_root_node", res, "subVis", validFace},
		{"subassembly_root_node_point", res, "subVis", validPt},
		{"suppressed_direct_part", res, "cSup", validFace},
		{"suppressed_subassembly_root", res, "subSup", validPt},
		{"suppressed_subassembly_leaf", res, "subSup/b1", validPt},
		{"hidden_direct_part", res, "cHid", validFace},
		{"hidden_subassembly_leaf", res, "subHid/b1", validFace},
		{"configuration_error_part", res, "cBadCfg", validFace},
		{"unresolved_missing_part_build", res, "cMissingPart", validPt},
		{"failed_part_build_error", failedBuildRes, "cErr", validPt},
		{"face_missing_topoid", res, "cOk", MeasureTarget{Kind: "face", Face: FaceRef{Point: V3(0, 0, 30), Normal: V3(0, 0, 1)}}},
		{"edge_missing_topoid", res, "cOk", MeasureTarget{Kind: "edge", Edge: EdgeRef{A: V3(0, 0, 0), B: V3(10, 0, 0)}}},
		{"face_unknown_topoid", res, "cOk", MeasureTarget{Kind: "face", Face: FaceRef{TopoID: "nonexistent-face"}}},
		{"edge_unknown_topoid", res, "cOk", MeasureTarget{Kind: "edge", Edge: EdgeRef{TopoID: "nonexistent-edge"}}},
		{"invalid_target_kind", res, "cOk", MeasureTarget{Kind: "solid"}},
		{"plane_missing_normal", res, "cOk", MeasureTarget{Kind: "plane", Point: V3(0, 0, 0)}},
		{"nested_leaf_face_missing_topoid", res, "subVis/b1", MeasureTarget{Kind: "face"}},
		{"nested_leaf_edge_missing_topoid", res, "subVis/b1", MeasureTarget{Kind: "edge"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.build.ResolveMeasurement(tc.compID, tc.target); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			} else if !hasChinese(err.Error()) {
				t.Fatalf("expected Chinese error for %s, got %q", tc.name, err.Error())
			}
		})
	}

	// Sanity check: valid direct part and valid nested leaf succeed with the same targets.
	if _, err := res.ResolveMeasurement("cOk", validFace); err != nil {
		t.Fatalf("expected cOk validFace to succeed, got %v", err)
	}
	if _, err := res.ResolveMeasurement("subVis/b1", validEdge); err != nil {
		t.Fatalf("expected subVis/b1 validEdge to succeed, got %v", err)
	}
}
