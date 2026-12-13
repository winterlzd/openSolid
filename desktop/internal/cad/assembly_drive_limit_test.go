package cad

import (
	"bytes"
	"math"
	"testing"
)

func gearLimitFixture(t *testing.T, ratio float64, gearFlip bool, minDeg, maxDeg float64, limFlip bool, initDegB float64) *AssemblyDoc {
	t.Helper()
	doc := transmissionFixture(t, MateGear, ratio, gearFlip)
	doc.Component("two").Pose.Rot = QuatFromAxisAngle(V3(0, 0, 1), initDegB*math.Pi/180)
	if err := doc.Mate("m").ResetTransmission(doc); err != nil {
		t.Fatal(err)
	}
	lim := &Mate{
		ID:   "mLim",
		Name: "角限位",
		Kind: MateLimitAngle,
		Min:  minDeg,
		Max:  maxDeg,
		Flip: limFlip,
		RefA: MateRef{ComponentID: "", RefKind: "plane", TopoID: "Right", LocalNormal: V3(1, 0, 0)},
		RefB: MateRef{ComponentID: "two", RefKind: "plane", LocalNormal: V3(1, 0, 0)},
	}
	doc.Mates = append(doc.Mates, lim)
	if sr := SolveAssembly(doc, AssemblySolveOptions{}); !sr.Converged || sr.MaxResid > 1e-5 {
		t.Fatalf("initial solve failed: %+v", sr)
	}
	return doc
}

func assertDriveRejectedAndRolledBack(t *testing.T, doc *AssemblyDoc, mateID, driver string, deg float64) {
	t.Helper()
	before, err := doc.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.DriveMate(mateID, driver, deg); err == nil {
		t.Fatalf("expected DriveMate(%q, %q, %g) to be rejected, but succeeded", mateID, driver, deg)
	}
	after, err := doc.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("failed DriveMate(%q, %q, %g) mutated assembly state (rollback incomplete)", mateID, driver, deg)
	}
}

func signedAngleZDeg(c *AssemblyComponent) float64 {
	x := c.Pose.TransformDir(V3(1, 0, 0))
	return math.Atan2(x.Y, x.X) * 180 / math.Pi
}

func TestDriveLimitAngleBlocksZeroCrossingAndRollsBack(t *testing.T) {
	// [15, 90] starting at +20 deg:
	doc := gearLimitFixture(t, 1, false, 15, 90, false, 20)

	// Single-step jump from +20 deg across 0 deg to -20 deg must fail & rollback.
	assertDriveRejectedAndRolledBack(t, doc, "m", "A", 40)
	if got := signedAngleZDeg(doc.Component("two")); math.Abs(got-20) > 1e-5 {
		t.Fatalf("expected rollback to +20 deg, got %.4f", got)
	}

	// Valid drive deeper into [15, 90]: +20 -> +80 deg.
	if err := doc.DriveMate("m", "A", -60); err != nil {
		t.Fatalf("valid in-range drive failed: %v", err)
	}
	if got := signedAngleZDeg(doc.Component("two")); math.Abs(got-80) > 1e-4 {
		t.Fatalf("expected +80 deg, got %.4f", got)
	}

	// Multi-step drive (+80 -> +20 -> -40) crosses 0 deg on step 2: must fail & rollback to +80!
	assertDriveRejectedAndRolledBack(t, doc, "m", "A", 120)
	if got := signedAngleZDeg(doc.Component("two")); math.Abs(got-80) > 1e-4 {
		t.Fatalf("expected full multi-step rollback to +80 deg, got %.4f", got)
	}

	// Valid drive back to exact lower bound +15 deg.
	if err := doc.DriveMate("m", "A", 65); err != nil {
		t.Fatalf("drive to lower bound +15 failed: %v", err)
	}
	// Jump from +15 deg across 0 deg to -15 deg must fail.
	assertDriveRejectedAndRolledBack(t, doc, "m", "A", 30)
}

func TestDriveLimitAngleUpperBoundNear180AndOpenEndpoints(t *testing.T) {
	// [15, 179]: crossing 180 deg from +175 to -175 must fail & rollback.
	doc := gearLimitFixture(t, 1, false, 15, 179, false, 175)
	assertDriveRejectedAndRolledBack(t, doc, "m", "A", -10)
	// Moving away from 180 deg (+175 -> +145) succeeds.
	if err := doc.DriveMate("m", "A", 30); err != nil {
		t.Fatalf("drive away from 179 bound failed: %v", err)
	}

	// [15, 179.99]: tiny forbidden zone around 180 deg still blocks crossing.
	docNear := gearLimitFixture(t, 1, false, 15, 179.99, false, 179.9)
	assertDriveRejectedAndRolledBack(t, docNear, "m", "A", -0.2)

	// [15, 180]: 180 deg is NOT forbidden -> crossing 180 deg (+175 -> -175) must succeed.
	doc180 := gearLimitFixture(t, 1, false, 15, 180, false, 175)
	if err := doc180.DriveMate("m", "A", -10); err != nil {
		t.Fatalf("[15, 180] should allow crossing 180 deg: %v", err)
	}
	if got := signedAngleZDeg(doc180.Component("two")); math.Abs(got-(-175)) > 1e-4 {
		t.Fatalf("expected -175 deg after crossing 180, got %.4f", got)
	}

	// [0, 90]: 0 deg is NOT forbidden -> crossing 0 deg (+20 -> -20) must succeed.
	doc0 := gearLimitFixture(t, 1, false, 0, 90, false, 20)
	if err := doc0.DriveMate("m", "A", 40); err != nil {
		t.Fatalf("[0, 90] should allow crossing 0 deg: %v", err)
	}
	if got := signedAngleZDeg(doc0.Component("two")); math.Abs(got-(-20)) > 1e-4 {
		t.Fatalf("expected -20 deg after crossing 0, got %.4f", got)
	}
}

func TestDriveLimitAngleTinyEndpointsAndBoundedSteps(t *testing.T) {
	// Tiny non-zero lower and upper bounds: [0.001, 179.999].
	doc := gearLimitFixture(t, 1, false, 0.001, 179.999, false, 0.01)

	// Crossing 0 deg from +0.01 to -0.01 must fail & rollback.
	assertDriveRejectedAndRolledBack(t, doc, "m", "A", 0.02)
	// Larger jump across 0 deg (+0.01 -> -20) must also fail.
	assertDriveRejectedAndRolledBack(t, doc, "m", "A", 20.01)

	// Verify step bound does NOT subdivide by Min=0.001:
	st, err := doc.Mate("m").transmissionState()
	if err != nil {
		t.Fatal(err)
	}
	guards := prepareDriveAngleLimitGuards(doc, doc.Mate("m"), st)
	if len(guards) != 1 {
		t.Fatalf("expected 1 guard, got %d", len(guards))
	}
	if rel := guards.maxRelativeTurn(doc, "one", 170); rel > 170.001 {
		t.Fatalf("expected bounded relative turn ~170 deg, got %g", rel)
	}

	// Sweep +0.01 -> +179.95 in one DriveMate call (3 bounded steps of ~60 deg): must succeed.
	if err := doc.DriveMate("m", "A", -179.94); err != nil {
		t.Fatalf("valid sweep within [0.001, 179.999] failed: %v", err)
	}
	// Now at +179.95 deg: crossing 180 deg to -179.95 must fail & rollback.
	assertDriveRejectedAndRolledBack(t, doc, "m", "A", -0.1)
}

func TestDriveLimitAngleNegativeBranchFlipAndDriverBWithRatio(t *testing.T) {
	// 1. Negative branch [-90, -15] with [15, 90]:
	docNeg := gearLimitFixture(t, 1, false, 15, 90, false, -25)
	// Moving deeper into negative branch (-25 -> -70) succeeds.
	if err := docNeg.DriveMate("m", "A", 45); err != nil {
		t.Fatalf("negative branch in-range drive failed: %v", err)
	}
	if got := signedAngleZDeg(docNeg.Component("two")); math.Abs(got-(-70)) > 1e-4 {
		t.Fatalf("expected -70 deg, got %.4f", got)
	}
	// Returning to -25 succeeds.
	if err := docNeg.DriveMate("m", "A", -45); err != nil {
		t.Fatalf("negative branch return failed: %v", err)
	}
	// Crossing 0 deg from -25 to +25 must fail & rollback.
	assertDriveRejectedAndRolledBack(t, docNeg, "m", "A", -50)

	// 2. Limit Flip=true: measures angle between +X and -B_X.
	// When B is at +160 deg, -B_X is at -20 deg (unsigned 20 deg inside [15, 90]).
	docFlip := gearLimitFixture(t, 1, false, 15, 90, true, 160)
	// Driving B by +40 deg (A by -40) moves -B_X from -20 across 0 to +20 -> must fail!
	assertDriveRejectedAndRolledBack(t, docFlip, "m", "A", -40)
	// Driving B by -30 deg (A by +30) moves -B_X from -20 to -50 (unsigned 50) -> succeeds!
	if err := docFlip.DriveMate("m", "A", 30); err != nil {
		t.Fatalf("Flip=true valid drive failed: %v", err)
	}

	// 3. Driving from side B with non-unit ratio (2.5) and gear Flip=true,
	// limit placed on gear A ("one") so B drives A through ratio 1/2.5 = 0.4!
	docB := transmissionFixture(t, MateGear, 2.5, true)
	docB.Component("one").Pose.Rot = QuatFromAxisAngle(V3(0, 0, 1), 20*math.Pi/180)
	if err := docB.Mate("m").ResetTransmission(docB); err != nil {
		t.Fatal(err)
	}
	docB.Mates = append(docB.Mates, &Mate{
		ID:   "mLimA",
		Name: "A端角限位",
		Kind: MateLimitAngle,
		Min:  15,
		Max:  90,
		RefA: MateRef{ComponentID: "", RefKind: "plane", TopoID: "Right", LocalNormal: V3(1, 0, 0)},
		RefB: MateRef{ComponentID: "one", RefKind: "plane", LocalNormal: V3(1, 0, 0)},
	})
	if sr := SolveAssembly(docB, AssemblySolveOptions{}); !sr.Converged || sr.MaxResid > 1e-5 {
		t.Fatalf("driver B initial solve failed: %+v", sr)
	}
	// With gear Flip=true and AxisA=+Z, AxisB=-Z:
	// spinAround(B, -Z, +degB) drives A by +0.4*degB around +Z.
	// Driving B by +100 deg moves A from +20 to +60 deg -> succeeds!
	if err := docB.DriveMate("m", "B", 100); err != nil {
		t.Fatalf("driver B valid drive failed: %v", err)
	}
	if got := signedAngleZDeg(docB.Component("one")); math.Abs(got-60) > 1e-4 {
		t.Fatalf("expected gear A at +60 deg, got %.4f", got)
	}
	// Driving B by -250 deg tries to move A from +60 across 0 to -40 deg -> must fail & rollback!
	assertDriveRejectedAndRolledBack(t, docB, "m", "B", -250)
	if got := signedAngleZDeg(docB.Component("one")); math.Abs(got-60) > 1e-4 {
		t.Fatalf("expected gear A rolled back to +60 deg, got %.4f", got)
	}
}

func TestDriveLimitAngleBetweenTwoMovingGearsAndThirdGear(t *testing.T) {
	// 1. Limit directly between Gear A and Gear B (both moving in opposite directions).
	doc := transmissionFixture(t, MateGear, 1, false)
	doc.Component("two").Pose.Rot = QuatFromAxisAngle(V3(0, 0, 1), 40*math.Pi/180)
	if err := doc.Mate("m").ResetTransmission(doc); err != nil {
		t.Fatal(err)
	}
	doc.Mates = append(doc.Mates, &Mate{
		ID:   "mLimAB",
		Name: "双齿轮相对角限位",
		Kind: MateLimitAngle,
		Min:  15,
		Max:  150,
		RefA: MateRef{ComponentID: "one", RefKind: "plane", LocalNormal: V3(1, 0, 0)},
		RefB: MateRef{ComponentID: "two", RefKind: "plane", LocalNormal: V3(1, 0, 0)},
	})
	if sr := SolveAssembly(doc, AssemblySolveOptions{}); !sr.Converged || sr.MaxResid > 1e-5 {
		t.Fatalf("two-gear limit initial solve failed: %+v", sr)
	}
	// Driving A by +40 deg rotates A by +40 and B by -40 => relative angle goes +40 -> -40 (crosses 0): must fail!
	assertDriveRejectedAndRolledBack(t, doc, "m", "A", 40)
	// Driving A by -30 deg rotates A by -30 and B by +30 => relative angle goes +40 -> +100: succeeds!
	if err := doc.DriveMate("m", "A", -30); err != nil {
		t.Fatalf("two-gear valid relative drive failed: %v", err)
	}
	// Driving A by -60 deg tries relative angle +100 -> +220 (equiv -140, crosses 180): must fail!
	assertDriveRejectedAndRolledBack(t, doc, "m", "A", -60)

	// 2. Third-stage gear train (one -> two [ratio 1] -> out [ratio 4]):
	// Limit on "out" [15, 90] starting at +20 deg; driving "one" by 10 deg rotates "out" by 40 deg across 0!
	doc3 := transmissionFixture(t, MateGear, 1, false)
	out := &AssemblyComponent{ID: "out", Name: "三级齿轮", Pose: Pose{Pos: V3(64, 0, 0), Rot: QuatFromAxisAngle(V3(0, 0, 1), 20*math.Pi/180)}}
	doc3.Components = append(doc3.Components, out)
	m2 := &Mate{
		ID:    "m2",
		Name:  "第二级",
		Kind:  MateGear,
		Value: 4,
		RefA:  MateRef{ComponentID: "two", RefKind: "axis", LocalAxis: V3(0, 0, 1)},
		RefB:  MateRef{ComponentID: "out", RefKind: "axis", LocalAxis: V3(0, 0, 1)},
	}
	doc3.Mates = append(doc3.Mates, m2)
	if err := m2.ResetTransmission(doc3); err != nil {
		t.Fatal(err)
	}
	doc3.Mates = append(doc3.Mates, &Mate{
		ID:   "mLimOut",
		Name: "三级角限位",
		Kind: MateLimitAngle,
		Min:  15,
		Max:  90,
		RefA: MateRef{ComponentID: "", RefKind: "plane", TopoID: "Right", LocalNormal: V3(1, 0, 0)},
		RefB: MateRef{ComponentID: "out", RefKind: "plane", LocalNormal: V3(1, 0, 0)},
	})
	if sr := SolveAssembly(doc3, AssemblySolveOptions{}); !sr.Converged || sr.MaxResid > 1e-5 {
		t.Fatalf("3-gear initial solve failed: %+v", sr)
	}
	// Drive "one" by -10 deg => "two" rotates +10 deg => "out" rotates -40 deg (+20 -> -20, crossing 0): must fail!
	assertDriveRejectedAndRolledBack(t, doc3, "m", "A", -10)
	// Drive "one" by +10 deg => "out" rotates +40 deg (+20 -> +60): succeeds!
	if err := doc3.DriveMate("m", "A", 10); err != nil {
		t.Fatalf("3-gear valid drive failed: %v", err)
	}
}

func TestDriveLimitAngleNonHingeAndFreeSwingingNoFalsePositive(t *testing.T) {
	// 1. Conical constant-angle reference: RefA = World Z (parallel to rotation axis),
	// RefB = tilted 45 deg from Z on Gear B. Rotating Gear B by 180 deg keeps theta == 45 deg constantly.
	docCone := transmissionFixture(t, MateGear, 1, false)
	s45 := math.Sqrt(0.5)
	docCone.Mates = append(docCone.Mates, &Mate{
		ID:   "mCone",
		Name: "圆锥角限位",
		Kind: MateLimitAngle,
		Min:  30,
		Max:  90,
		RefA: MateRef{ComponentID: "", RefKind: "plane", TopoID: "Front", LocalNormal: V3(0, 0, 1)},
		RefB: MateRef{ComponentID: "two", RefKind: "plane", LocalNormal: V3(s45, 0, s45)},
	})
	if sr := SolveAssembly(docCone, AssemblySolveOptions{}); !sr.Converged || sr.MaxResid > 1e-5 {
		t.Fatalf("cone initial solve failed: %+v", sr)
	}
	if err := docCone.DriveMate("m", "A", 180); err != nil {
		t.Fatalf("constant-angle cone drive should not false-positive: %v", err)
	}

	// 2. Tilted coaxial vectors (both 45 deg from Z): theta(phi) sweeps [0 deg, 90 deg].
	// With [15, 90], crossing phi=180 deg (theta=90 deg) must SUCCEED,
	// while crossing phi=0 deg (theta=0 deg) must FAIL.
	docTilt := transmissionFixture(t, MateGear, 1, false)
	docTilt.Component("two").Pose.Rot = QuatFromAxisAngle(V3(0, 0, 1), 160*math.Pi/180)
	if err := docTilt.Mate("m").ResetTransmission(docTilt); err != nil {
		t.Fatal(err)
	}
	docTilt.Mates = append(docTilt.Mates, &Mate{
		ID:   "mTilt",
		Name: "斜轴限位",
		Kind: MateLimitAngle,
		Min:  15,
		Max:  90,
		RefA: MateRef{ComponentID: "", RefKind: "plane", LocalNormal: V3(s45, 0, s45)},
		RefB: MateRef{ComponentID: "two", RefKind: "plane", LocalNormal: V3(s45, 0, s45)},
	})
	if sr := SolveAssembly(docTilt, AssemblySolveOptions{}); !sr.Converged || sr.MaxResid > 1e-5 {
		t.Fatalf("tilted initial solve failed: %+v", sr)
	}
	// Cross phi=180 (+160 -> -160): theta peaks at 90 deg <= 90 deg -> must SUCCEED!
	if err := docTilt.DriveMate("m", "A", -40); err != nil {
		t.Fatalf("tilted coaxial crossing phi=180 with theta(pi)=90 <= 90 should succeed: %v", err)
	}

	// Same tilted coaxial setup near phi=0 (+30 deg -> theta ~21 deg): crossing phi=0 (theta=0 < 15) must FAIL!
	docTiltZero := transmissionFixture(t, MateGear, 1, false)
	docTiltZero.Component("two").Pose.Rot = QuatFromAxisAngle(V3(0, 0, 1), 30*math.Pi/180)
	if err := docTiltZero.Mate("m").ResetTransmission(docTiltZero); err != nil {
		t.Fatal(err)
	}
	docTiltZero.Mates = append(docTiltZero.Mates, &Mate{
		ID:   "mTilt0",
		Name: "斜轴零点限位",
		Kind: MateLimitAngle,
		Min:  15,
		Max:  90,
		RefA: MateRef{ComponentID: "", RefKind: "plane", LocalNormal: V3(s45, 0, s45)},
		RefB: MateRef{ComponentID: "two", RefKind: "plane", LocalNormal: V3(s45, 0, s45)},
	})
	if sr := SolveAssembly(docTiltZero, AssemblySolveOptions{}); !sr.Converged || sr.MaxResid > 1e-5 {
		t.Fatalf("tilted zero initial solve failed: %+v", sr)
	}
	assertDriveRejectedAndRolledBack(t, docTiltZero, "m", "A", 60)

	// 3. Free-swinging 3rd component with no hinge axis: must not falsely block gear drive.
	docFree := transmissionFixture(t, MateGear, 1, false)
	freeComp := &AssemblyComponent{
		ID:   "free",
		Name: "自由摆件",
		Pose: Pose{Pos: V3(0, 50, 0), Rot: QuatFromAxisAngle(V3(0, 0, 1), 45*math.Pi/180)},
	}
	docFree.Components = append(docFree.Components, freeComp)
	docFree.Mates = append(docFree.Mates, &Mate{
		ID:   "mFreeLim",
		Name: "自由角限位",
		Kind: MateLimitAngle,
		Min:  15,
		Max:  90,
		RefA: MateRef{ComponentID: "two", RefKind: "plane", LocalNormal: V3(1, 0, 0)},
		RefB: MateRef{ComponentID: "free", RefKind: "plane", LocalNormal: V3(1, 0, 0)},
	})
	if sr := SolveAssembly(docFree, AssemblySolveOptions{}); !sr.Converged || sr.MaxResid > 1e-5 {
		t.Fatalf("free-swinging initial solve failed: %+v", sr)
	}
	if err := docFree.DriveMate("m", "A", 60); err != nil {
		t.Fatalf("free-swinging assembly should not false-positive: %v", err)
	}
}

func TestDriveUnlimitedFastPath(t *testing.T) {
	doc := transmissionFixture(t, MateGear, 1.5, false)
	st, err := doc.Mate("m").transmissionState()
	if err != nil {
		t.Fatal(err)
	}
	if guards := prepareDriveAngleLimitGuards(doc, doc.Mate("m"), st); len(guards) != 0 {
		t.Fatalf("expected zero guards for un-limited assembly, got %d", len(guards))
	}

	// [0, 180] has no forbidden zone -> also zero guards.
	doc.Mates = append(doc.Mates, &Mate{
		ID:   "mFull",
		Name: "全角",
		Kind: MateLimitAngle,
		Min:  0,
		Max:  180,
		RefA: MateRef{ComponentID: "", RefKind: "plane", TopoID: "Right", LocalNormal: V3(1, 0, 0)},
		RefB: MateRef{ComponentID: "two", RefKind: "plane", LocalNormal: V3(1, 0, 0)},
	})
	if guards := prepareDriveAngleLimitGuards(doc, doc.Mate("m"), st); len(guards) != 0 {
		t.Fatalf("expected zero guards for [0, 180] full-range limit, got %d", len(guards))
	}
}
