package cad

import (
	"math"
	"testing"
	"unicode"
)

func assertChineseErr(t *testing.T, err error, context string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: expected error, got nil", context)
	}
	hasHan := false
	for _, r := range err.Error() {
		if unicode.Is(unicode.Han, r) {
			hasHan = true
			break
		}
	}
	if !hasHan {
		t.Fatalf("%s: expected Chinese error message, got %q", context, err.Error())
	}
}

func assertVec3Near(t *testing.T, got, want Vec3, tol float64, label string) {
	t.Helper()
	d := got.Dist(want)
	if !isFinite(d) || d > tol {
		t.Fatalf("%s: got %+v, want %+v (dist=%.3e > tol=%.3e)", label, got, want, d, tol)
	}
}

func assertOrthonormalRightHanded(t *testing.T, f Plane, label string) {
	t.Helper()
	if math.Abs(f.XDir.Len()-1) > 1e-12 {
		t.Fatalf("%s: XDir not unit: len=%.15f", label, f.XDir.Len())
	}
	if math.Abs(f.YDir.Len()-1) > 1e-12 {
		t.Fatalf("%s: YDir not unit: len=%.15f", label, f.YDir.Len())
	}
	if math.Abs(f.XDir.Dot(f.YDir)) > 1e-12 {
		t.Fatalf("%s: XDir and YDir not orthogonal: dot=%.3e", label, f.XDir.Dot(f.YDir))
	}
	z := f.XDir.Cross(f.YDir)
	if math.Abs(z.Len()-1) > 1e-12 {
		t.Fatalf("%s: ZDir not unit: len=%.15f", label, z.Len())
	}
	if det := f.XDir.Cross(f.YDir).Dot(z); math.Abs(det-1) > 1e-12 {
		t.Fatalf("%s: frame not right-handed: det=%.15f", label, det)
	}
}

func TestThreePlanePointBasicAndOblique(t *testing.T) {
	// Standard orthogonal planes shifted to (12.5, -34.25, 56.75).
	want := V3(12.5, -34.25, 56.75)
	pa := PlaneFromNormal(V3(want.X, 100, -200), V3(1, 0, 0))
	pb := PlaneFromNormal(V3(-50, want.Y, 300), V3(0, 1, 0))
	pc := PlaneFromNormal(V3(75, -80, want.Z), V3(0, 0, 1))

	got, err := ThreePlanePoint(pa, pb, pc)
	if err != nil {
		t.Fatalf("ThreePlanePoint orthogonal: %v", err)
	}
	assertVec3Near(t, got, want, 1e-11, "orthogonal planes")

	// Arbitrary oblique planes with non-unit, non-orthogonal in-plane axes.
	n1 := V3(1, 2, -1).Unit()
	n2 := V3(-2, 1, 3).Unit()
	n3 := V3(3, -1, 2).Unit()
	p1 := PlaneFromNormal(want.Add(V3(2, -1, 0).Scale(10)), n1) // point on plane: (2,-1,0)·(1,2,-1)=0
	p2 := PlaneFromNormal(want.Add(V3(1, 2, 0).Scale(15)), n2)  // (1,2,0)·(-2,1,3)=0
	p3 := PlaneFromNormal(want.Add(V3(1, 3, 0).Scale(20)), n3)  // (1,3,0)·(3,-1,2)=0
	// Scale and shear XDir/YDir of p1 while preserving its plane.
	p1.XDir = p1.XDir.Scale(500)
	p1.YDir = p1.YDir.Scale(0.01).Add(p1.XDir.Scale(0.2))

	got, err = ThreePlanePoint(p1, p2, p3)
	if err != nil {
		t.Fatalf("ThreePlanePoint oblique: %v", err)
	}
	assertVec3Near(t, got, want, 1e-11, "oblique planes")
}

func TestThreePlanePointRejectsInvalid(t *testing.T) {
	xy := PlaneXY()
	yz := PlaneYZ()
	xz := PlaneXZ()

	// Parallel pair.
	xyShifted := Plane{Origin: V3(0, 0, 10), XDir: xy.XDir, YDir: xy.YDir}
	_, err := ThreePlanePoint(xy, xyShifted, xz)
	assertChineseErr(t, err, "parallel pair")

	// Triangular prism: pairwise 120 deg, but normals are coplanar (det == 0).
	p1 := PlaneFromNormal(V3(10, 0, 0), V3(1, 0, 0))
	p2 := PlaneFromNormal(V3(0, 10, 0), V3(-0.5, math.Sqrt(3)/2, 0))
	p3 := PlaneFromNormal(V3(0, -10, 0), V3(-0.5, -math.Sqrt(3)/2, 0))
	_, err = ThreePlanePoint(p1, p2, p3)
	assertChineseErr(t, err, "coplanar normals prism")

	// Ill-conditioned near-parallel planes (angle 1e-7 rad).
	eps := 1e-7
	nearXY := PlaneFromNormal(V3(0, 0, 5), V3(math.Sin(eps), 0, math.Cos(eps)))
	_, err = ThreePlanePoint(xy, nearXY, xz)
	assertChineseErr(t, err, "ill-conditioned near-parallel")

	// Degenerate plane (zero XDir, collinear XDir/YDir).
	_, err = ThreePlanePoint(Plane{Origin: V3(0, 0, 0), XDir: V3(0, 0, 0), YDir: V3(0, 1, 0)}, yz, xz)
	assertChineseErr(t, err, "zero XDir plane")
	_, err = ThreePlanePoint(Plane{Origin: V3(0, 0, 0), XDir: V3(1, 0, 0), YDir: V3(2, 0, 0)}, yz, xz)
	assertChineseErr(t, err, "collinear XDir/YDir plane")

	// Non-finite inputs.
	badOrigin := xy
	badOrigin.Origin.X = math.NaN()
	_, err = ThreePlanePoint(badOrigin, yz, xz)
	assertChineseErr(t, err, "NaN origin")

	badDir := yz
	badDir.YDir.Z = math.Inf(1)
	_, err = ThreePlanePoint(xy, badDir, xz)
	assertChineseErr(t, err, "+Inf YDir")

	badDirNeg := xz
	badDirNeg.XDir.X = math.Inf(-1)
	_, err = ThreePlanePoint(xy, yz, badDirNeg)
	assertChineseErr(t, err, "-Inf XDir")

	// Overflowing intersection coordinate.
	huge := PlaneFromNormal(V3(1e308, 0, 0), V3(1, 0, 0))
	tilted := PlaneFromNormal(V3(0, 0, 0), V3(1, 1e-4, 0))
	_, err = ThreePlanePoint(huge, tilted, xy)
	assertChineseErr(t, err, "overflow intersection")
}

func TestThreePlanePointLargeCoordinates(t *testing.T) {
	scales := []float64{1e2, 1e6, 1e7, 1e8}
	for _, s := range scales {
		want := V3(1.234567*s, -2.345678*s, 3.456789*s)
		// Oblique planes including a 1-degree acute angle between planes 1 and 2.
		ang := 1.0 * math.Pi / 180.0
		n1 := V3(1, 0.3, -0.2).Unit()
		n2 := V3(math.Cos(ang), 0.3*math.Cos(ang)+math.Sin(ang), -0.2*math.Cos(ang)).Unit()
		n3 := V3(-0.2, 0.4, 1.0).Unit()

		p1 := PlaneFromNormal(want, n1)
		p2 := PlaneFromNormal(want, n2)
		p3 := PlaneFromNormal(want, n3)
		// Offset each plane's origin along the plane itself by ~50 mm.
		p1.Origin = p1.Origin.Add(p1.XDir.Scale(37)).Add(p1.YDir.Scale(-19))
		p2.Origin = p2.Origin.Add(p2.XDir.Scale(-41)).Add(p2.YDir.Scale(23))
		p3.Origin = p3.Origin.Add(p3.XDir.Scale(13)).Add(p3.YDir.Scale(53))

		got, err := ThreePlanePoint(p1, p2, p3)
		if err != nil {
			t.Fatalf("scale=%.0e: ThreePlanePoint failed: %v", s, err)
		}
		// Expect accuracy within ~1e-12 relative to scale (well below 1e-4 mm even at 1e8 mm).
		tol := math.Max(1e-9, 1e-12*s)
		assertVec3Near(t, got, want, tol, "ThreePlanePoint large coords")
	}
}

func TestAxisPlanePointBasicAndEdgeCases(t *testing.T) {
	// Axis intersecting oblique plane with positive and negative t.
	want := V3(15.5, -22.25, 8.75)
	pl := PlaneFromNormal(want.Add(V3(10, -20, 10)), V3(1, 1, 1)) // (10,-20,10)·(1,1,1)=0
	dir := V3(2, -1, 3)

	// Origin behind intersection (positive t).
	got, err := AxisPlanePoint(want.Sub(dir.Scale(4.5)), dir, pl)
	if err != nil {
		t.Fatalf("AxisPlanePoint positive t: %v", err)
	}
	assertVec3Near(t, got, want, 1e-11, "AxisPlanePoint positive t")

	// Origin ahead of intersection (negative t).
	got, err = AxisPlanePoint(want.Add(dir.Scale(7.25)), dir, pl)
	if err != nil {
		t.Fatalf("AxisPlanePoint negative t: %v", err)
	}
	assertVec3Near(t, got, want, 1e-11, "AxisPlanePoint negative t")

	// Origin already on plane (t == 0).
	got, err = AxisPlanePoint(want, dir, pl)
	if err != nil {
		t.Fatalf("AxisPlanePoint on plane: %v", err)
	}
	assertVec3Near(t, got, want, 1e-12, "AxisPlanePoint on plane")

	// Extreme direction magnitudes (1e-9 and 1e200) should normalize safely.
	got, err = AxisPlanePoint(want.Sub(dir.Unit().Scale(5)), dir.Unit().Scale(1e-9), pl)
	if err != nil {
		t.Fatalf("AxisPlanePoint tiny dir: %v", err)
	}
	assertVec3Near(t, got, want, 1e-11, "AxisPlanePoint tiny dir")

	got, err = AxisPlanePoint(want.Sub(dir.Unit().Scale(5)), dir.Unit().Scale(1e200), pl)
	if err != nil {
		t.Fatalf("AxisPlanePoint huge dir: %v", err)
	}
	assertVec3Near(t, got, want, 1e-11, "AxisPlanePoint huge dir")
}

func TestAxisPlanePointRejectsInvalid(t *testing.T) {
	xy := PlaneXY()

	// Parallel off-plane and lying in-plane.
	_, err := AxisPlanePoint(V3(0, 0, 5), V3(1, 2, 0), xy)
	assertChineseErr(t, err, "parallel off-plane")
	_, err = AxisPlanePoint(V3(1, 2, 0), V3(1, -1, 0), xy)
	assertChineseErr(t, err, "axis in plane")

	// Nearly parallel (1e-7 rad).
	_, err = AxisPlanePoint(V3(0, 0, 5), V3(1, 0, 1e-7), xy)
	assertChineseErr(t, err, "nearly parallel")

	// Zero / tiny axis direction.
	_, err = AxisPlanePoint(V3(0, 0, 5), V3(0, 0, 0), xy)
	assertChineseErr(t, err, "zero dir")
	_, err = AxisPlanePoint(V3(0, 0, 5), V3(0, 0, 1e-13), xy)
	assertChineseErr(t, err, "tiny dir")

	// Degenerate plane.
	_, err = AxisPlanePoint(V3(0, 0, 5), V3(0, 0, 1), Plane{})
	assertChineseErr(t, err, "degenerate plane")

	// Non-finite inputs.
	_, err = AxisPlanePoint(V3(math.NaN(), 0, 5), V3(0, 0, 1), xy)
	assertChineseErr(t, err, "NaN origin")
	_, err = AxisPlanePoint(V3(0, 0, 5), V3(0, math.Inf(1), 1), xy)
	assertChineseErr(t, err, "Inf dir")
	badPl := xy
	badPl.Origin.Z = math.Inf(-1)
	_, err = AxisPlanePoint(V3(0, 0, 5), V3(0, 0, 1), badPl)
	assertChineseErr(t, err, "-Inf plane origin")
}

func TestAxisPlanePointLargeCoordinates(t *testing.T) {
	scales := []float64{1e2, 1e6, 1e7, 1e8}
	for _, s := range scales {
		want := V3(-3.14159*s, 2.71828*s, 1.61803*s)
		pl := PlaneFromNormal(want, V3(0.3, -0.5, 0.8))
		pl.Origin = pl.Origin.Add(pl.XDir.Scale(120)).Add(pl.YDir.Scale(-85))
		// Shallow 0.5-degree angle to the plane.
		ang := 0.5 * math.Pi / 180.0
		dir := pl.XDir.Scale(math.Cos(ang)).Add(pl.Normal().Scale(math.Sin(ang)))
		origin := want.Sub(dir.Scale(250))

		got, err := AxisPlanePoint(origin, dir, pl)
		if err != nil {
			t.Fatalf("scale=%.0e: AxisPlanePoint failed: %v", s, err)
		}
		tol := math.Max(1e-9, 1e-12*s)
		assertVec3Near(t, got, want, tol, "AxisPlanePoint large coords")
	}
}

func TestIntersectAxesBasicAndSmallAngle(t *testing.T) {
	want := V3(25.5, -14.25, 42.75)

	// Orthogonal axes.
	got, err := IntersectAxes(
		want.Add(V3(-10, 0, 0)), V3(2, 0, 0),
		want.Add(V3(0, 30, 0)), V3(0, -5, 0),
	)
	if err != nil {
		t.Fatalf("IntersectAxes orthogonal: %v", err)
	}
	assertVec3Near(t, got, want, 1e-12, "orthogonal axes")

	// Small angle (0.01 deg ≈ 1.745e-4 rad) — exercises cross.Dot(cross) stability.
	ang := 0.01 * math.Pi / 180.0
	d1 := V3(1, 0.5, -0.25).Unit()
	perp := V3(0, 1, 2).Unit()
	perp = perp.Sub(d1.Scale(perp.Dot(d1))).Unit()
	d2 := d1.Scale(math.Cos(ang)).Add(perp.Scale(math.Sin(ang)))

	got, err = IntersectAxes(want.Sub(d1.Scale(50)), d1, want.Add(d2.Scale(80)), d2)
	if err != nil {
		t.Fatalf("IntersectAxes small angle: %v", err)
	}
	assertVec3Near(t, got, want, 1e-8, "small angle 0.01 deg")

	// Extreme direction vector magnitude (1e200).
	got, err = IntersectAxes(want.Sub(V3(1, 0, 0).Scale(5)), V3(1e200, 0, 0), want.Add(V3(0, 1, 0).Scale(3)), V3(0, 1e200, 0))
	if err != nil {
		t.Fatalf("IntersectAxes huge dir: %v", err)
	}
	assertVec3Near(t, got, want, 1e-12, "huge dir axes")
}

func TestIntersectAxesRejectsInvalid(t *testing.T) {
	// Parallel distinct lines.
	_, err := IntersectAxes(V3(0, 0, 0), V3(1, 0, 0), V3(0, 5, 0), V3(1, 0, 0))
	assertChineseErr(t, err, "parallel axes")

	// Coincident lines (same and opposite direction).
	_, err = IntersectAxes(V3(0, 0, 0), V3(1, 0, 0), V3(5, 0, 0), V3(-1, 0, 0))
	assertChineseErr(t, err, "coincident axes")

	// Nearly parallel (1e-7 rad).
	_, err = IntersectAxes(V3(0, 0, 0), V3(1, 0, 0), V3(0, 1, 0), V3(1, 1e-7, 0))
	assertChineseErr(t, err, "nearly parallel axes")

	// Skew lines at normal mm scale (10 mm down to 1e-5 mm).
	for _, gap := range []float64{10, 0.1, 1e-3, 1e-5} {
		_, err = IntersectAxes(V3(0, 0, 0), V3(1, 0, 0), V3(5, 5, gap), V3(0, 1, 0))
		assertChineseErr(t, err, "skew axes normal mm")
	}

	// Skew lines at large coordinates (1e7 mm, gap 1e-3 mm > tol 1e-4 mm).
	base := V3(1e7, -2e7, 3e7)
	_, err = IntersectAxes(base, V3(1, 0, 0), base.Add(V3(5, 5, 1e-3)), V3(0, 1, 0))
	assertChineseErr(t, err, "skew axes large coords")

	// Degenerate zero / tiny directions.
	_, err = IntersectAxes(V3(0, 0, 0), V3(0, 0, 0), V3(0, 0, 0), V3(0, 1, 0))
	assertChineseErr(t, err, "zero d1")
	_, err = IntersectAxes(V3(0, 0, 0), V3(1, 0, 0), V3(0, 0, 0), V3(0, 1e-13, 0))
	assertChineseErr(t, err, "tiny d2")

	// Non-finite inputs.
	_, err = IntersectAxes(V3(math.NaN(), 0, 0), V3(1, 0, 0), V3(0, 0, 0), V3(0, 1, 0))
	assertChineseErr(t, err, "NaN o1")
	_, err = IntersectAxes(V3(0, 0, 0), V3(1, 0, 0), V3(0, 0, 0), V3(0, math.Inf(1), 0))
	assertChineseErr(t, err, "+Inf d2")
}

func TestIntersectAxesLargeCoordinates(t *testing.T) {
	scales := []float64{1e2, 1e6, 1e7, 1e8}
	for _, s := range scales {
		want := V3(1.5*s, -2.5*s, 3.5*s)
		ang := 0.5 * math.Pi / 180.0
		d1 := V3(1, 2, -1).Unit()
		perp := V3(-2, 1, 0).Unit()
		d2 := d1.Scale(math.Cos(ang)).Add(perp.Scale(math.Sin(ang)))

		o1 := want.Sub(d1.Scale(120))
		o2 := want.Add(d2.Scale(230))
		got, err := IntersectAxes(o1, d1, o2, d2)
		if err != nil {
			t.Fatalf("scale=%.0e: IntersectAxes failed: %v", s, err)
		}
		tol := math.Max(1e-8, 1e-11*s)
		assertVec3Near(t, got, want, tol, "IntersectAxes large coords")
	}
}

func TestDatumFramePriorityAndFlips(t *testing.T) {
	origin := V3(10, 20, 30)
	x := V3(3, 4, 0) // unit is (0.6, 0.8, 0)
	y := V3(1, 2, 1) // non-orthogonal to x

	cases := []struct {
		name  string
		flipX bool
		flipY bool
	}{
		{"default", false, false},
		{"flipX", true, false},
		{"flipY", false, true},
		{"flipBoth", true, true},
	}

	for _, tc := range cases {
		f, err := DatumFrame(origin, x, y, tc.flipX, tc.flipY)
		if err != nil {
			t.Fatalf("%s: DatumFrame failed: %v", tc.name, err)
		}
		assertVec3Near(t, f.Origin, origin, 1e-15, tc.name+" origin")
		assertOrthonormalRightHanded(t, f, tc.name)

		wantX := x.Unit()
		if tc.flipX {
			wantX = wantX.Scale(-1)
		}
		assertVec3Near(t, f.XDir, wantX, 1e-12, tc.name+" X priority")

		wantYSign := y.Unit()
		if tc.flipY {
			wantYSign = wantYSign.Scale(-1)
		}
		if f.YDir.Dot(wantYSign) <= 0 {
			t.Fatalf("%s: orthogonalized YDir flipped half-plane: dot=%.6f", tc.name, f.YDir.Dot(wantYSign))
		}
	}

	// Small angle between X and Y (0.01 deg) must still yield strict orthogonality.
	ang := 0.01 * math.Pi / 180.0
	xSmall := V3(1, 0, 0)
	ySmall := V3(math.Cos(ang), math.Sin(ang), 0)
	f, err := DatumFrame(origin, xSmall, ySmall, false, false)
	if err != nil {
		t.Fatalf("DatumFrame small angle: %v", err)
	}
	assertOrthonormalRightHanded(t, f, "small angle frame")
	assertVec3Near(t, f.XDir, V3(1, 0, 0), 1e-15, "small angle X")
	assertVec3Near(t, f.YDir, V3(0, 1, 0), 1e-11, "small angle Y")

	// Extreme magnitudes (1e-9, 1e200).
	f, err = DatumFrame(origin, V3(1e-9, 0, 0), V3(1e200, 1e200, 0), false, false)
	if err != nil {
		t.Fatalf("DatumFrame extreme magnitudes: %v", err)
	}
	assertOrthonormalRightHanded(t, f, "extreme magnitudes frame")
	assertVec3Near(t, f.XDir, V3(1, 0, 0), 1e-15, "extreme X")
	assertVec3Near(t, f.YDir, V3(0, 1, 0), 1e-15, "extreme Y")
}

func TestDatumFrameRejectsInvalid(t *testing.T) {
	origin := V3(1, 2, 3)

	// Collinear same & opposite.
	_, err := DatumFrame(origin, V3(1, 2, 3), V3(2, 4, 6), false, false)
	assertChineseErr(t, err, "collinear same")
	_, err = DatumFrame(origin, V3(1, 2, 3), V3(-3, -6, -9), false, false)
	assertChineseErr(t, err, "collinear opposite")

	// Nearly collinear (1e-7 rad).
	_, err = DatumFrame(origin, V3(1, 0, 0), V3(1, 1e-7, 0), false, false)
	assertChineseErr(t, err, "nearly collinear")

	// Zero / tiny X or Y.
	_, err = DatumFrame(origin, V3(0, 0, 0), V3(0, 1, 0), false, false)
	assertChineseErr(t, err, "zero X")
	_, err = DatumFrame(origin, V3(1, 0, 0), V3(0, 1e-13, 0), false, false)
	assertChineseErr(t, err, "tiny Y")

	// Non-finite inputs.
	_, err = DatumFrame(V3(math.NaN(), 0, 0), V3(1, 0, 0), V3(0, 1, 0), false, false)
	assertChineseErr(t, err, "NaN origin")
	_, err = DatumFrame(origin, V3(math.Inf(1), 0, 0), V3(0, 1, 0), false, false)
	assertChineseErr(t, err, "+Inf X")
	_, err = DatumFrame(origin, V3(1, 0, 0), V3(0, math.Inf(-1), 0), false, false)
	assertChineseErr(t, err, "-Inf Y")
}

func TestPointInAndFromFrameRoundTripAndStability(t *testing.T) {
	// Standard planes check.
	world := V3(3, 4, 5)
	assertVec3Near(t, PointInFrame(PlaneXY(), world), V3(3, 4, 5), 1e-15, "PlaneXY in")
	assertVec3Near(t, PointFromFrame(PlaneXY(), V3(3, 4, 5)), world, 1e-15, "PlaneXY from")
	// Top (PlaneXZ): X=+X, Y=-Z, Z=+Y.
	assertVec3Near(t, PointInFrame(PlaneXZ(), world), V3(3, -5, 4), 1e-15, "PlaneXZ in")
	assertVec3Near(t, PointFromFrame(PlaneXZ(), V3(3, -5, 4)), world, 1e-15, "PlaneXZ from")

	// Rotated, translated frame + round-trip + distance preservation.
	f, err := DatumFrame(V3(120.5, -45.25, 88.75), V3(2, -1, 3), V3(1, 4, -2), false, true)
	if err != nil {
		t.Fatalf("DatumFrame: %v", err)
	}
	w1 := V3(200.1, 15.2, -33.3)
	w2 := V3(-50.4, 99.8, 12.6)
	l1 := PointInFrame(f, w1)
	l2 := PointInFrame(f, w2)
	assertVec3Near(t, PointFromFrame(f, l1), w1, 1e-12, "round-trip w1")
	assertVec3Near(t, PointFromFrame(f, l2), w2, 1e-12, "round-trip w2")
	if math.Abs(l1.Dist(l2)-w1.Dist(w2)) > 1e-12 {
		t.Fatalf("distance not preserved: local=%.15f world=%.15f", l1.Dist(l2), w1.Dist(w2))
	}

	// Slightly non-orthonormal Plane passed directly still round-trips accurately.
	drifted := Plane{
		Origin: f.Origin,
		XDir:   f.XDir.Scale(1.0001),
		YDir:   f.YDir.Scale(0.9999).Add(f.XDir.Scale(1e-3)),
	}
	ld := PointInFrame(drifted, w1)
	assertVec3Near(t, PointFromFrame(drifted, ld), w1, 1e-12, "drifted frame round-trip")

	// Large-coordinate stability: frame at 1e7 mm with local mm-scale offsets.
	for _, s := range []float64{1e6, 1e7, 1e8} {
		bigOrigin := V3(1.25*s, -2.5*s, 3.75*s)
		bf, err := DatumFrame(bigOrigin, V3(1, 2, -1), V3(-1, 3, 2), true, false)
		if err != nil {
			t.Fatalf("scale=%.0e: DatumFrame: %v", s, err)
		}
		localWant := V3(12.345, -6.789, 0.25)
		w := PointFromFrame(bf, localWant)
		localGot := PointInFrame(bf, w)
		tol := math.Max(1e-9, 1e-14*s)
		assertVec3Near(t, localGot, localWant, tol, "large coord local round-trip")
		assertVec3Near(t, PointFromFrame(bf, localGot), w, tol, "large coord world round-trip")
	}
}
