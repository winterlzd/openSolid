package cad

import (
	"math"
	"testing"
)

func TestProjectWorldOriginOntoPlane(t *testing.T) {
	cases := []struct {
		name   string
		point  Vec3
		normal Vec3
		want   Vec3
	}{
		{name: "+Z face", point: V3(40, 27.5, 50), normal: V3(0, 0, 1), want: V3(0, 0, 50)},
		{name: "-Z face", point: V3(40, 27.5, 50), normal: V3(0, 0, -1), want: V3(0, 0, 50)},
		{name: "+X face", point: V3(80, 45, 12), normal: V3(1, 0, 0), want: V3(80, 0, 0)},
		{name: "-X face", point: V3(30, 45, 12), normal: V3(-1, 0, 0), want: V3(30, 0, 0)},
		{name: "+Y face", point: V3(55, 60, 12), normal: V3(0, 1, 0), want: V3(0, 60, 0)},
		{name: "-Y face", point: V3(55, 20, 12), normal: V3(0, -1, 0), want: V3(0, 20, 0)},
		{name: "45deg angled plane", point: V3(10, 25, 10), normal: V3(1, 0, 1), want: V3(10, 0, 10)},
		{name: "tilted normal", point: V3(12, 34, 50), normal: V3(0.6, 0, 0.8), want: V3(28.32, 0, 37.76)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ProjectWorldOriginOntoPlane(tc.point, tc.normal)
			if got.Dist(tc.want) > 1e-6 {
				t.Fatalf("ProjectWorldOriginOntoPlane(%v, %v) = %v, want %v", tc.point, tc.normal, got, tc.want)
			}
			// Projected origin must lie on the plane and be orthogonal to any in-plane vector.
			n := tc.normal.Unit()
			if math.Abs(got.Sub(tc.point).Dot(n)) > 1e-6 {
				t.Fatalf("projected origin %v not on plane (%v, %v)", got, tc.point, n)
			}
			if got.Sub(n.Scale(got.Dot(n))).Len() > 1e-6 {
				t.Fatalf("projected origin %v not orthogonal to plane from (0,0,0)", got)
			}
		})
	}
}

func TestBuildRefPlaneOnOffsetFaceProjectsGlobalOrigin(t *testing.T) {
	doc := NewDocument()
	// Off-center box: X in [30, 80], Y in [20, 60], Z in [0, 25].
	sk := &Sketch{
		ID:    "sk1",
		Name:  "草图1",
		Plane: PlaneXY(),
		Entities: []*Entity{
			{ID: "e1", Kind: EntityLine, Pts: []Vec2{V2(30, 20), V2(80, 20)}},
			{ID: "e2", Kind: EntityLine, Pts: []Vec2{V2(80, 20), V2(80, 60)}},
			{ID: "e3", Kind: EntityLine, Pts: []Vec2{V2(80, 60), V2(30, 60)}},
			{ID: "e4", Kind: EntityLine, Pts: []Vec2{V2(30, 60), V2(30, 20)}},
		},
	}
	doc.Sketches = append(doc.Sketches, sk)
	f1 := &Feature{ID: "f1", Name: "拉伸1", Kind: FeatExtrude, SketchID: "sk1", Op: "boss", Depth: 25}
	doc.Features = append(doc.Features, f1)

	res := doc.Rebuild()
	if len(res.Bodies) != 1 {
		t.Fatalf("expected 1 body, got %d", len(res.Bodies))
	}

	// Offset plane from top face (+Z at Z=25), passing an arbitrary click point on the face.
	rpTop := &RefPlane{
		ID:       "rp_top",
		Name:     "顶面偏移",
		Kind:     "offset",
		BaseFace: &FaceRef{TopoID: "f1:cap_top", Point: V3(63, 47, 25), Normal: V3(0, 0, 1)},
		Offset:   10,
	}
	if err := BuildRefPlane(doc, res, rpTop); err != nil {
		t.Fatalf("BuildRefPlane top failed: %v", err)
	}
	if rpTop.Plane.Origin.Dist(V3(0, 0, 35)) > 1e-6 {
		t.Fatalf("rpTop.Plane.Origin = %v, want (0,0,35)", rpTop.Plane.Origin)
	}
	if rpTop.Plane.XDir.Dist(V3(1, 0, 0)) > 1e-6 || rpTop.Plane.YDir.Dist(V3(0, 1, 0)) > 1e-6 {
		t.Fatalf("rpTop axes = (%v, %v), want (+X, +Y)", rpTop.Plane.XDir, rpTop.Plane.YDir)
	}

	// Offset plane from right side face (+X at X=80).
	var rightFaceID TopoID
	for id, sf := range res.Bodies[0].Faces {
		if sf.Planar && sf.Normal.X > 0.99 {
			rightFaceID = id
			break
		}
	}
	if rightFaceID == "" {
		t.Fatal("could not find +X planar face")
	}
	rpRight := &RefPlane{
		ID:       "rp_right",
		Name:     "右面偏移",
		Kind:     "offset",
		BaseFace: &FaceRef{TopoID: rightFaceID, Point: V3(80, 42, 11), Normal: V3(1, 0, 0)},
		Offset:   5,
	}
	if err := BuildRefPlane(doc, res, rpRight); err != nil {
		t.Fatalf("BuildRefPlane right failed: %v", err)
	}
	if rpRight.Plane.Origin.Dist(V3(85, 0, 0)) > 1e-6 {
		t.Fatalf("rpRight.Plane.Origin = %v, want (85,0,0)", rpRight.Plane.Origin)
	}
	if rpRight.Plane.XDir.Dist(V3(0, 0, -1)) > 1e-6 || rpRight.Plane.YDir.Dist(V3(0, 1, 0)) > 1e-6 {
		t.Fatalf("rpRight axes = (%v, %v), want (-Z, +Y)", rpRight.Plane.XDir, rpRight.Plane.YDir)
	}

	// Changing parent extrude depth updates the face-referenced offset plane while keeping global-origin projection.
	doc.RefPlanes = append(doc.RefPlanes, rpTop)
	f1.Depth = 40
	res2 := doc.Rebuild()
	if len(res2.PlaneErrors) != 0 {
		t.Fatalf("unexpected plane errors after depth edit: %v", res2.PlaneErrors)
	}
	if rpTop.Plane.Origin.Dist(V3(0, 0, 50)) > 1e-6 {
		t.Fatalf("after depth edit, rpTop.Plane.Origin = %v, want (0,0,50)", rpTop.Plane.Origin)
	}
}

func TestProjectSketchPlaneOntoKeepsGlobalOriginProjectionOnTiltAndPreservesLegacy(t *testing.T) {
	// 1. Modern SolidWorks-style sketch on Z=50 whose origin is projected from (0,0,0).
	modern := AxisAlignedPlane(V3(0, 0, 50), V3(0, 0, 1))

	// Parallel move (depth 50 -> 80) with off-center face centroid (40, 27.5, 80).
	moved := projectSketchPlaneOnto(modern, V3(40, 27.5, 80), V3(0, 0, 1))
	if moved.Origin.Dist(V3(0, 0, 80)) > 1e-6 {
		t.Fatalf("parallel move origin = %v, want (0,0,80)", moved.Origin)
	}

	// Tilted face normal n=(0.6, 0, 0.8) passing through (0, 0, 50):
	// projection of (0,0,0) onto the tilted plane is (0.6,0,0.8) * 40 = (24, 0, 32).
	tilted := projectSketchPlaneOnto(modern, V3(0, 0, 50), V3(0.6, 0, 0.8))
	if tilted.Origin.Dist(V3(24, 0, 32)) > 1e-6 {
		t.Fatalf("tilted face origin = %v, want (24,0,32)", tilted.Origin)
	}
	if tilted.Normal().Dist(V3(0.6, 0, 0.8)) > 1e-6 {
		t.Fatalf("tilted face normal = %v, want (0.6,0,0.8)", tilted.Normal())
	}

	// 2. Zero/uninitialized plane (used during face reattachment) yields canonical AxisAlignedPlane with projected origin.
	reattached := projectSketchPlaneOnto(Plane{}, V3(80, 45, 12), V3(1, 0, 0))
	if reattached.Origin.Dist(V3(80, 0, 0)) > 1e-6 {
		t.Fatalf("reattached origin = %v, want (80,0,0)", reattached.Origin)
	}
	if reattached.XDir.Dist(V3(0, 0, -1)) > 1e-6 || reattached.YDir.Dist(V3(0, 1, 0)) > 1e-6 {
		t.Fatalf("reattached axes = (%v, %v), want (-Z, +Y)", reattached.XDir, reattached.YDir)
	}

	// 3. Legacy saved sketch with explicit non-zero in-plane offset retains its offset on parallel rebuild.
	legacy := AxisAlignedPlane(V3(40, 27.5, 50), V3(0, 0, 1))
	legacyMoved := projectSketchPlaneOnto(legacy, V3(12, 9, 80), V3(0, 0, 1))
	if legacyMoved.Origin.Dist(V3(40, 27.5, 80)) > 1e-6 {
		t.Fatalf("legacy sketch moved origin = %v, want (40,27.5,80)", legacyMoved.Origin)
	}
}
