package cad

import (
	"math"
	"testing"
)

func TestSketch3DEntitiesAndPolylines(t *testing.T) {
	line := &Entity3D{ID: "e1", Kind: Entity3DLine, Pts: []Vec3{V3(0, 0, 0), V3(30, 40, 0)}}
	if got := line.Length(); math.Abs(got-50) > 1e-6 {
		t.Fatalf("expected 3D line length 50, got %v", got)
	}

	// 3-point 3D arc on tilted plane (quarter circle radius 20 in XZ plane lifted in Y)
	arc := &Entity3D{
		ID:   "e2",
		Kind: Entity3DArc,
		Pts: []Vec3{
			V3(20, 10, 0),
			V3(20*math.Cos(math.Pi/4), 10, 20*math.Sin(math.Pi/4)),
			V3(0, 10, 20),
		},
	}
	c, n, r, ok := arc.Arc3DInfo()
	if !ok {
		t.Fatalf("Arc3DInfo failed")
	}
	if c.Dist(V3(0, 10, 0)) > 1e-5 || math.Abs(r-20) > 1e-5 || math.Abs(math.Abs(n.Y)-1) > 1e-5 {
		t.Fatalf("unexpected Arc3DInfo: center=%v normal=%v r=%v", c, n, r)
	}
	pl := arc.Polyline3D()
	if len(pl) < 10 {
		t.Fatalf("expected smooth 3D arc polyline, got %d pts", len(pl))
	}
	if pl[0].Dist(arc.Pts[0]) > 1e-6 || pl[len(pl)-1].Dist(arc.Pts[2]) > 1e-6 {
		t.Fatalf("arc polyline endpoints mismatch")
	}
	// Check every sampled point lies on radius 20 from center
	for _, p := range pl {
		if math.Abs(p.Dist(c)-20) > 1e-4 {
			t.Fatalf("arc point %v off radius 20 (dist=%v)", p, p.Dist(c))
		}
	}

	// 3D spline
	sp := &Entity3D{
		ID:   "e3",
		Kind: Entity3DSpline,
		Pts:  []Vec3{V3(0, 0, 0), V3(10, 15, 5), V3(25, 10, 20), V3(40, 0, 30)},
	}
	spl := sp.Polyline3D()
	if len(spl) < 30 {
		t.Fatalf("expected dense 3D spline polyline, got %d", len(spl))
	}
	if spl[0].Dist(sp.Pts[0]) > 1e-6 || spl[len(spl)-1].Dist(sp.Pts[3]) > 1e-6 {
		t.Fatalf("spline endpoints mismatch")
	}

	// 3D point & centerline
	pt := &Entity3D{ID: "e4", Kind: Entity3DPoint, Pts: []Vec3{V3(1, 2, 3)}}
	if len(pt.Polyline3D()) != 1 {
		t.Fatalf("expected 1 point for 3d_point")
	}
	cl := &Entity3D{ID: "e5", Kind: Entity3DCenterline, Pts: []Vec3{V3(0, 0, 0), V3(0, 0, 10)}, Construction: true}
	if math.Abs(cl.Length()-10) > 1e-6 {
		t.Fatalf("unexpected centerline length: %v", cl.Length())
	}
}

func TestSketch3DSolverConstraints(t *testing.T) {
	// L-shaped 3D path: L1 along X (length 40), L2 along Y (length 30), L3 along Z (equal to L2 -> 30)
	sk := &Sketch3D{
		ID:   "s3d1",
		Name: "3D草图1",
		Entities: []*Entity3D{
			{ID: "l1", Kind: Entity3DLine, Pts: []Vec3{V3(1, 2, 3), V3(25, 5, 4)}},
			{ID: "l2", Kind: Entity3DLine, Pts: []Vec3{V3(26, 6, 4), V3(29, 22, 8)}},
			{ID: "l3", Kind: Entity3DLine, Pts: []Vec3{V3(29, 23, 8), V3(31, 25, 25)}},
		},
		Constraints: []*Constraint3D{
			{ID: "k1", Kind: Coincident3D, A: PointRef{"l1", 0}, B: PointRef{"__origin__", 0}, Driving: true},
			{ID: "k2", Kind: AlongX3D, Refs: []string{"l1"}, Driving: true},
			{ID: "k3", Kind: Distance3D, Refs: []string{"l1"}, Value: 40, Driving: true},
			{ID: "k4", Kind: Coincident3D, A: PointRef{"l1", 1}, B: PointRef{"l2", 0}, Driving: true},
			{ID: "k5", Kind: AlongY3D, Refs: []string{"l2"}, Driving: true},
			{ID: "k6", Kind: Distance3D, Refs: []string{"l2"}, Value: 30, Driving: true},
			{ID: "k7", Kind: Coincident3D, A: PointRef{"l2", 1}, B: PointRef{"l3", 0}, Driving: true},
			{ID: "k8", Kind: AlongZ3D, Refs: []string{"l3"}, Driving: true},
			{ID: "k9", Kind: Equal3D, Refs: []string{"l2", "l3"}, Driving: true},
		},
	}

	res := Solve3D(sk, Solve3DOptions{})
	if !res.Solved || res.DOF != 0 || res.Status != "fully" {
		t.Fatalf("expected fully solved 3D sketch (0 DOF), got solved=%v dof=%d status=%s residual=%v msg=%s",
			res.Solved, res.DOF, res.Status, res.Residual, res.Message)
	}
	l1, l2, l3 := sk.Entity("l1"), sk.Entity("l2"), sk.Entity("l3")
	if l1.Pts[0].Dist(V3(0, 0, 0)) > 1e-4 {
		t.Fatalf("l1 start should be at origin, got %v", l1.Pts[0])
	}
	if math.Abs(l1.Length()-40) > 1e-4 || math.Abs(l1.Pts[1].Y) > 1e-4 || math.Abs(l1.Pts[1].Z) > 1e-4 {
		t.Fatalf("l1 should be length 40 along X, got %v -> %v", l1.Pts[0], l1.Pts[1])
	}
	if l1.Pts[1].Dist(l2.Pts[0]) > 1e-4 || math.Abs(l2.Length()-30) > 1e-4 {
		t.Fatalf("l2 mismatch: %v -> %v (len=%v)", l2.Pts[0], l2.Pts[1], l2.Length())
	}
	if l2.Pts[1].Dist(l3.Pts[0]) > 1e-4 || math.Abs(l3.Length()-30) > 1e-4 {
		t.Fatalf("l3 mismatch: %v -> %v (len=%v)", l3.Pts[0], l3.Pts[1], l3.Length())
	}
}

func TestSketch3DSolverAnglePerpParallelRadius(t *testing.T) {
	sk := &Sketch3D{
		ID:   "s3d2",
		Name: "3D草图2",
		Entities: []*Entity3D{
			{ID: "a", Kind: Entity3DLine, Pts: []Vec3{V3(0, 0, 0), V3(20, 0, 0)}},
			{ID: "b", Kind: Entity3DLine, Pts: []Vec3{V3(0, 0, 0), V3(12, 12, 0)}},
			{ID: "c", Kind: Entity3DLine, Pts: []Vec3{V3(0, 10, 10), V3(15, 13, 14)}},
			{ID: "arc", Kind: Entity3DArc, Pts: []Vec3{V3(10, 0, 0), V3(7, 7, 0), V3(0, 10, 0)}},
		},
		Constraints: []*Constraint3D{
			{ID: "f1", Kind: Fixed3D, Refs: []string{"a"}, Driving: true},
			{ID: "c1", Kind: Coincident3D, A: PointRef{"b", 0}, B: PointRef{"a", 0}, Driving: true},
			{ID: "ang", Kind: Angle3D, Refs: []string{"a", "b"}, Value: 60, Driving: true},
			{ID: "par", Kind: Parallel3D, Refs: []string{"a", "c"}, Driving: true},
			{ID: "rad", Kind: Radius3D, Refs: []string{"arc"}, Value: 15, Driving: true},
		},
	}
	res := Solve3D(sk, Solve3DOptions{})
	if !res.Solved {
		t.Fatalf("expected solved, got residual=%v msg=%s", res.Residual, res.Message)
	}
	la, lb, lc := sk.Entity("a"), sk.Entity("b"), sk.Entity("c")
	ua := la.Pts[1].Sub(la.Pts[0]).Unit()
	ub := lb.Pts[1].Sub(lb.Pts[0]).Unit()
	uc := lc.Pts[1].Sub(lc.Pts[0]).Unit()
	angDeg := math.Acos(math.Max(-1, math.Min(1, ua.Dot(ub)))) * 180 / math.Pi
	if math.Abs(angDeg-60) > 1e-2 {
		t.Fatalf("expected angle 60 deg, got %v", angDeg)
	}
	if ua.Cross(uc).Len() > 1e-3 {
		t.Fatalf("expected a parallel to c, cross=%v", ua.Cross(uc))
	}
	_, _, r, ok := sk.Entity("arc").Arc3DInfo()
	if !ok || math.Abs(r-15) > 1e-2 {
		t.Fatalf("expected 3D arc radius 15, got ok=%v r=%v", ok, r)
	}
}

func TestSketch3DPersistenceAndSweepLoftIntegration(t *testing.T) {
	doc := NewDocument()
	// Circular profile on Front (XY) plane centered at origin, radius 4
	prof := &Sketch{
		ID:      doc.NewID("sk"),
		Name:    "草图1",
		Support: "Front",
		Plane:   PlaneXY(),
		Entities: []*Entity{
			{ID: doc.NewID("e"), Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 4},
		},
	}
	doc.Sketches = append(doc.Sketches, prof)

	// 3D Sketch path bending across Z then X then Y!
	sk3 := &Sketch3D{
		ID:   doc.NewID("sk3d"),
		Name: "3D草图1",
		Entities: []*Entity3D{
			{ID: doc.NewID("e3"), Kind: Entity3DSpline, Pts: []Vec3{
				V3(0, 0, 0),
				V3(0, 0, 20),
				V3(20, 10, 40),
				V3(35, 25, 50),
			}},
		},
	}
	doc.Sketches3D = append(doc.Sketches3D, sk3)

	// Sweep using 3D Sketch directly as PathSketchID!
	doc.Features = append(doc.Features, &Feature{
		ID:           doc.NewID("f"),
		Name:         "扫描1",
		Kind:         FeatSweep,
		Op:           "boss",
		SketchID:     prof.ID,
		PathSketchID: sk3.ID,
	})

	// Round-trip JSON persistence
	raw, err := doc.Marshal()
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	reloaded, err := UnmarshalDocument(raw)
	if err != nil {
		t.Fatalf("UnmarshalDocument failed: %v", err)
	}
	if len(reloaded.Sketches3D) != 1 || reloaded.Sketches3D[0].Name != "3D草图1" {
		t.Fatalf("3D sketch lost on JSON round-trip: %+v", reloaded.Sketches3D)
	}

	res := reloaded.Rebuild()
	if res.Error != "" || len(res.Bodies) != 1 || res.Volume <= 1000 {
		t.Fatalf("3D sweep rebuild failed: err=%q warnings=%v bodies=%d vol=%v",
			res.Error, res.Warnings, len(res.Bodies), res.Volume)
	}

	// Verify Loft with 3D Sketch guide curve!
	doc2 := NewDocument()
	p1 := &Sketch{
		ID: "sk1", Name: "草图1", Support: "Front", Plane: PlaneXY(),
		Entities: []*Entity{{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10}},
	}
	p2 := &Sketch{
		ID: "sk2", Name: "草图2", Support: "Offset", Plane: Plane{Origin: V3(0, 0, 20), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)},
		Entities: []*Entity{{ID: "c2", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10}},
	}
	p3 := &Sketch{
		ID: "sk3", Name: "草图3", Support: "Offset2", Plane: Plane{Origin: V3(0, 0, 40), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)},
		Entities: []*Entity{{ID: "c3", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10}},
	}
	guide3D := &Sketch3D{
		ID: "sk3d_g", Name: "3D草图1",
		Entities: []*Entity3D{
			{ID: "g1", Kind: Entity3DSpline, Pts: []Vec3{V3(10, 0, 0), V3(18, 0, 20), V3(10, 0, 40)}},
		},
	}
	doc2.Sketches = []*Sketch{p1, p2, p3}
	doc2.Sketches3D = []*Sketch3D{guide3D}
	doc2.Features = []*Feature{{
		ID:               "f_loft",
		Name:             "放样1",
		Kind:             FeatLoft,
		Op:               "boss",
		ProfileSketchIDs: []string{p1.ID, p2.ID, p3.ID},
		GuideSketchIDs:   []string{guide3D.ID},
	}}
	res2 := doc2.Rebuild()
	if res2.Error != "" || len(res2.Bodies) != 1 || res2.Volume <= 12000 {
		t.Fatalf("Loft with 3D guide curve failed: err=%q vol=%v", res2.Error, res2.Volume)
	}
}
