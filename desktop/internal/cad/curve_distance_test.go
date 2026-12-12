package cad

import (
	"math"
	"math/rand"
	"testing"
	"unicode"
)

func makeTestArc(center, normal Vec3, radius, startAng, sweep float64, nPts int, flipNormal bool) EdgeGroup {
	pl := PlaneFromNormal(center, normal)
	pts := make([]Vec3, nPts)
	for i := 0; i < nPts; i++ {
		t := startAng + sweep*float64(i)/float64(nPts-1)
		pts[i] = center.Add(pl.XDir.Scale(radius * math.Cos(t))).Add(pl.YDir.Scale(radius * math.Sin(t)))
	}
	n := pl.Normal()
	if flipNormal {
		n = n.Scale(-1)
	}
	return EdgeGroup{
		CurveKind: "arc",
		Center:    center,
		Normal:    n,
		Radius:    radius,
		Start:     pts[0],
		End:       pts[len(pts)-1],
		Points:    pts,
	}
}

func makeTestCircle(center, normal Vec3, radius float64) EdgeGroup {
	return EdgeGroup{
		CurveKind: "circle",
		Center:    center,
		Normal:    normal,
		Radius:    radius,
	}
}

func assertOnCurve(t *testing.T, e EdgeGroup, p Vec3) {
	t.Helper()
	c, err := parseCircle(e)
	if err != nil {
		t.Fatalf("parseCircle failed: %v", err)
	}
	rel := p.Sub(c.center)
	if math.Abs(rel.Dot(c.normal)) > 1e-7*math.Max(1, c.radius) {
		t.Fatalf("point %v not in circle plane (err=%g)", p, rel.Dot(c.normal))
	}
	if math.Abs(rel.Len()-c.radius) > 1e-7*math.Max(1, c.radius) {
		t.Fatalf("point %v radius mismatch: got %g want %g", p, rel.Len(), c.radius)
	}
	if !c.full {
		ang := c.angleOf(p)
		if ang > c.sweep+1e-7 && 2*math.Pi-ang > 1e-7 {
			t.Fatalf("point %v angle %g outside arc [0, %g]", p, ang, c.sweep)
		}
	}
}

func assertOnSegment(t *testing.T, p, a, b Vec3) {
	t.Helper()
	ab := b.Sub(a)
	l := ab.Len()
	u := ab.Scale(1 / l)
	proj := p.Sub(a).Dot(u)
	if proj < -1e-7*math.Max(1, l) || proj > l+1e-7*math.Max(1, l) {
		t.Fatalf("point %v projection %g outside [0, %g]", p, proj, l)
	}
	perp := p.Sub(a.Add(u.Scale(proj))).Len()
	if perp > 1e-7*math.Max(1, l) {
		t.Fatalf("point %v off segment by %g", p, perp)
	}
}

func sampleCurve(e EdgeGroup, n int) []Vec3 {
	c, err := parseCircle(e)
	if err != nil {
		panic(err)
	}
	pts := make([]Vec3, n+1)
	for i := 0; i <= n; i++ {
		theta := c.sweep * float64(i) / float64(n)
		pts[i] = c.point(theta)
	}
	return pts
}

func hasChinese(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func TestPolyRootsUnitMultipleRoots(t *testing.T) {
	cases := []struct {
		name  string
		poly  []float64
		wants []float64
	}{
		{
			name:  "quadruple_root_0.3",
			poly:  []float64{0.0081, -0.108, 0.54, -1.2, 1}, // (x - 0.3)^4
			wants: []float64{0.3},
		},
		{
			name:  "triple_and_simple",
			poly:  []float64{-0.0135, 0.108, -0.18, -0.4, 1}, // (x - 0.3)^3 * (x + 0.5)
			wants: []float64{-0.5, 0.3},
		},
		{
			name:  "double_root_with_complex",
			poly:  []float64{0.09, -0.6, 1.09, -0.6, 1}, // (x - 0.3)^2 * (x^2 + 1)
			wants: []float64{0.3},
		},
		{
			name:  "nearby_simple_roots",
			poly:  []float64{-1e-12, 0, 1},
			wants: []float64{-1e-6, 1e-6},
		},
		{
			name:  "boundary_roots",
			poly:  []float64{-1, 0, 1}, // x^2 - 1
			wants: []float64{-1, 1},
		},
	}
	for _, tc := range cases {
		got := polyRootsUnit(tc.poly)
		if len(got) != len(tc.wants) {
			t.Fatalf("%s: got %v, want %v", tc.name, got, tc.wants)
		}
		for i, w := range tc.wants {
			if math.Abs(got[i]-w) > 1e-7 {
				t.Fatalf("%s[%d]: got %g, want %g", tc.name, i, got[i], w)
			}
		}
	}
}

func TestCircularLengthAnalyticAndOrientation(t *testing.T) {
	// Full circle (no Points): exact 2*pi*R.
	c := makeTestCircle(V3(1, -2, 3), V3(1, 2, 3), 7.5)
	got, err := CircularLength(c)
	if err != nil || math.Abs(got-2*math.Pi*7.5) > 1e-12 {
		t.Fatalf("full circle length = %g, err = %v", got, err)
	}

	// Major arc (300 deg) with only 3 points: chord length is much smaller than arc length.
	majorSweep := 5 * math.Pi / 3
	major := makeTestArc(V3(0, 0, 0), V3(0, 0, 1), 10, 0.2, majorSweep, 3, false)
	got, err = CircularLength(major)
	if err != nil || math.Abs(got-10*majorSweep) > 1e-12 {
		t.Fatalf("major arc length = %g, want %g, err = %v", got, 10*majorSweep, err)
	}

	// Same major arc with flipped Normal (as cylinderRim can produce): Points order still gives 300 deg.
	majorFlipped := makeTestArc(V3(0, 0, 0), V3(0, 0, 1), 10, 0.2, majorSweep, 5, true)
	got, err = CircularLength(majorFlipped)
	if err != nil || math.Abs(got-10*majorSweep) > 1e-12 {
		t.Fatalf("flipped major arc length = %g, want %g, err = %v", got, 10*majorSweep, err)
	}

	// Arc without Points (projection.go convention: Start -> End CCW around Normal).
	noPts := EdgeGroup{
		CurveKind: "arc",
		Center:    V3(2, 3, 4),
		Normal:    V3(0, 0, 1),
		Radius:    5,
		Start:     V3(7, 3, 4),
		End:       V3(2, -2, 4), // 270 deg CCW
	}
	got, err = CircularLength(noPts)
	if err != nil || math.Abs(got-5*1.5*math.Pi) > 1e-12 {
		t.Fatalf("no-points 270 deg arc length = %g, want %g, err = %v", got, 5*1.5*math.Pi, err)
	}

	// Real tessellated cylinder rim from topo.go: analytic length beats polyline chord sum.
	mesh := CylinderMesh(V3(0, 0, 0), V3(0, 0, 1), 12, 20, 24)
	tess := mesh.BuildTessellation("cyl")
	foundCircle := false
	for _, eg := range tess.EdgeGroups {
		if eg.CurveKind == "circle" {
			foundCircle = true
			l, err := CircularLength(eg)
			if err != nil {
				t.Fatalf("tessellated circle length err: %v", err)
			}
			want := 2 * math.Pi * eg.Radius
			if math.Abs(l-want) > 1e-10 {
				t.Fatalf("tessellated circle length = %g, want %g (polyline was %g)", l, want, eg.Length)
			}
			if math.Abs(l-eg.Length) < 1e-3 {
				t.Fatalf("expected analytic length %g to differ from 24-gon chord length %g", l, eg.Length)
			}
		}
	}
	if !foundCircle {
		t.Fatal("expected at least one circular EdgeGroup from CylinderMesh")
	}
}

func TestClosestOnCircleKnown(t *testing.T) {
	// Full circle in XY plane, radius 5.
	c := makeTestCircle(V3(0, 0, 0), V3(0, 0, 1), 5)

	// Point on axis: any point on circle has distance sqrt(5^2 + 12^2) = 13.
	q, err := ClosestOnCircle(c, V3(0, 0, 12))
	if err != nil || math.Abs(q.Dist(V3(0, 0, 12))-13) > 1e-12 {
		t.Fatalf("axis point: q=%v dist=%g err=%v", q, q.Dist(V3(0, 0, 12)), err)
	}
	assertOnCurve(t, c, q)

	// Major arc from 0 to 270 deg in XY plane.
	arc := makeTestArc(V3(0, 0, 0), V3(0, 0, 1), 5, 0, 1.5*math.Pi, 4, false)
	// Point in Q4 at -30 deg -> outside arc, closer to start (0 deg) than end (270 deg).
	pQ4 := V3(10*math.Cos(-math.Pi/6), 10*math.Sin(-math.Pi/6), 4)
	q, err = ClosestOnCircle(arc, pQ4)
	if err != nil || q.Dist(V3(5, 0, 0)) > 1e-12 {
		t.Fatalf("major arc endpoint clamp: got %v want (5,0,0) err=%v", q, err)
	}
	// Point in Q3 at 210 deg -> inside major arc.
	pQ3 := V3(10*math.Cos(7*math.Pi/6), 10*math.Sin(7*math.Pi/6), -3)
	q, err = ClosestOnCircle(arc, pQ3)
	want := V3(5*math.Cos(7*math.Pi/6), 5*math.Sin(7*math.Pi/6), 0)
	if err != nil || q.Dist(want) > 1e-12 {
		t.Fatalf("major arc interior: got %v want %v err=%v", q, want, err)
	}
}

func TestClosestCirclePlaneKnown(t *testing.T) {
	c := makeTestCircle(V3(0, 0, 10), V3(0, 0, 1), 4)

	// Parallel plane z = 3 -> distance 7.
	qc, qp, err := ClosestCirclePlane(c, V3(5, -2, 3), V3(0, 0, 2))
	if err != nil || math.Abs(qc.Dist(qp)-7) > 1e-12 {
		t.Fatalf("parallel plane: dist=%g err=%v", qc.Dist(qp), err)
	}
	assertOnCurve(t, c, qc)

	// Tilted plane through origin with normal (0, 3, 4)/5:
	// h0 = (0,0,10)·(0,0.6,0.8) = 8, M = 4*0.6 = 2.4 -> min dist = 8 - 2.4 = 5.6 at (0, -4, 10).
	qc, qp, err = ClosestCirclePlane(c, V3(0, 0, 0), V3(0, 3, 4))
	if err != nil || math.Abs(qc.Dist(qp)-5.6) > 1e-12 || qc.Dist(V3(0, -4, 10)) > 1e-11 {
		t.Fatalf("tilted disjoint plane: qc=%v qp=%v dist=%g err=%v", qc, qp, qc.Dist(qp), err)
	}

	// Intersecting plane: x = 2 intersects circle z=10, R=4 at (2, ±sqrt(12), 10).
	qc, qp, err = ClosestCirclePlane(c, V3(2, 0, 0), V3(1, 0, 0))
	if err != nil || qc.Dist(qp) > 1e-12 || math.Abs(qc.X-2) > 1e-12 {
		t.Fatalf("intersecting plane: qc=%v qp=%v dist=%g err=%v", qc, qp, qc.Dist(qp), err)
	}
	assertOnCurve(t, c, qc)

	// Arc excluding the intersection (angle pi/2..3*pi/2, x <= 0) against plane x = 2 -> min dist = 2 at x = 0.
	arc := makeTestArc(V3(0, 0, 10), V3(0, 0, 1), 4, math.Pi/2, math.Pi, 5, false)
	qc, qp, err = ClosestCirclePlane(arc, V3(2, 0, 0), V3(1, 0, 0))
	if err != nil || math.Abs(qc.Dist(qp)-2) > 1e-12 {
		t.Fatalf("arc vs plane: qc=%v qp=%v dist=%g err=%v", qc, qp, qc.Dist(qp), err)
	}
	assertOnCurve(t, arc, qc)
}

func TestClosestCircleSegmentKnown(t *testing.T) {
	c := makeTestCircle(V3(0, 0, 0), V3(0, 0, 1), 5)

	// 1. Coaxial segment along Z axis: distance = sqrt(5^2 + 3^2) = sqrt(34).
	qc, qs, err := ClosestCircleSegment(c, V3(0, 0, 3), V3(0, 0, 10))
	if err != nil || math.Abs(qc.Dist(qs)-math.Sqrt(34)) > 1e-12 {
		t.Fatalf("coaxial segment: dist=%g want=%g err=%v", qc.Dist(qs), math.Sqrt(34), err)
	}
	assertOnCurve(t, c, qc)
	assertOnSegment(t, qs, V3(0, 0, 3), V3(0, 0, 10))

	// 2. Segment intersecting circle at theta = pi: (-5, 0, 0).
	qc, qs, err = ClosestCircleSegment(c, V3(-5, -3, -4), V3(-5, 3, 4))
	if err != nil || qc.Dist(qs) > 1e-12 || qc.Dist(V3(-5, 0, 0)) > 1e-11 {
		t.Fatalf("theta=pi intersection: qc=%v qs=%v dist=%g err=%v", qc, qs, qc.Dist(qs), err)
	}

	// 3. In-plane tangent segment at (5, 0, 0).
	qc, qs, err = ClosestCircleSegment(c, V3(5, -4, 0), V3(5, 4, 0))
	if err != nil || qc.Dist(qs) > 1e-12 || qc.Dist(V3(5, 0, 0)) > 1e-11 {
		t.Fatalf("in-plane tangent: qc=%v qs=%v dist=%g err=%v", qc, qs, qc.Dist(qs), err)
	}

	// 4. Skew segment parallel to Y at x = 8, z = 4 -> closest at (5,0,0) and (8,0,4), dist = 5.
	qc, qs, err = ClosestCircleSegment(c, V3(8, -10, 4), V3(8, 10, 4))
	if err != nil || math.Abs(qc.Dist(qs)-5) > 1e-12 || qc.Dist(V3(5, 0, 0)) > 1e-11 || qs.Dist(V3(8, 0, 4)) > 1e-11 {
		t.Fatalf("skew segment: qc=%v qs=%v dist=%g err=%v", qc, qs, qc.Dist(qs), err)
	}

	// 5. Tilted 3D segment through the circle center.
	// Line through (0,0,0) with direction (0, 1, 1)/sqrt(2): closest point on circle is at (0, ±5, 0),
	// distance to line = 5 / sqrt(2).
	a, b := V3(0, -10, -10), V3(0, 10, 10)
	qc, qs, err = ClosestCircleSegment(c, a, b)
	wantDist := 5 / math.Sqrt2
	if err != nil || math.Abs(qc.Dist(qs)-wantDist) > 1e-12 {
		t.Fatalf("tilted line through center: dist=%g want=%g err=%v", qc.Dist(qs), wantDist, err)
	}
	assertOnCurve(t, c, qc)
	assertOnSegment(t, qs, a, b)
}

func TestClosestParallelCirclesKnown(t *testing.T) {
	c1 := makeTestCircle(V3(0, 0, 0), V3(0, 0, 1), 5)

	// 1. Externally disjoint, axially offset dz = 4, d = 12, R1=5, R2=3 -> 2D gap = 4, 3D dist = sqrt(32).
	c2 := makeTestCircle(V3(12, 0, 4), V3(0, 0, -1), 3) // flipped normal too
	p1, p2, err := ClosestParallelCircles(c1, c2)
	if err != nil || math.Abs(p1.Dist(p2)-math.Sqrt(32)) > 1e-12 {
		t.Fatalf("disjoint parallel: dist=%g want=%g err=%v", p1.Dist(p2), math.Sqrt(32), err)
	}
	assertOnCurve(t, c1, p1)
	assertOnCurve(t, c2, p2)

	// 2. Externally tangent (d = 8 = 5+3, dz = 3) -> dist = 3.
	cTanExt := makeTestCircle(V3(8, 0, 3), V3(0, 0, 1), 3)
	p1, p2, err = ClosestParallelCircles(c1, cTanExt)
	if err != nil || math.Abs(p1.Dist(p2)-3) > 1e-12 {
		t.Fatalf("external tangent: dist=%g want=3 err=%v", p1.Dist(p2), err)
	}

	// 3. Intersecting in projection (d = 6, R1=5, R2=3, dz = 2) -> dist = 2.
	cInter := makeTestCircle(V3(6, 0, 2), V3(0, 0, 1), 3)
	p1, p2, err = ClosestParallelCircles(c1, cInter)
	if err != nil || math.Abs(p1.Dist(p2)-2) > 1e-12 {
		t.Fatalf("intersecting parallel: dist=%g want=2 err=%v", p1.Dist(p2), err)
	}
	assertOnCurve(t, c1, p1)
	assertOnCurve(t, cInter, p2)

	// 4. Internally tangent (d = 2 = 5-3, dz = 0) -> dist = 0 at (5,0,0).
	cTanInt := makeTestCircle(V3(2, 0, 0), V3(0, 0, 1), 3)
	p1, p2, err = ClosestParallelCircles(c1, cTanInt)
	if err != nil || p1.Dist(p2) > 1e-12 || p1.Dist(V3(5, 0, 0)) > 1e-11 {
		t.Fatalf("internal tangent: p1=%v p2=%v dist=%g err=%v", p1, p2, p1.Dist(p2), err)
	}

	// 5. Nested non-concentric (d = 1, R1=5, R2=2, dz = 0) -> dist = 5 - 2 - 1 = 2.
	cNested := makeTestCircle(V3(1, 0, 0), V3(0, 0, 1), 2)
	p1, p2, err = ClosestParallelCircles(c1, cNested)
	if err != nil || math.Abs(p1.Dist(p2)-2) > 1e-12 {
		t.Fatalf("nested parallel: dist=%g want=2 err=%v", p1.Dist(p2), err)
	}

	// 6. Concentric coplanar & offset (d = 0, R1=5, R2=2, dz = 4) -> dist = sqrt(3^2 + 4^2) = 5.
	cConc := makeTestCircle(V3(0, 0, 4), V3(0, 0, 1), 2)
	p1, p2, err = ClosestParallelCircles(c1, cConc)
	if err != nil || math.Abs(p1.Dist(p2)-5) > 1e-12 {
		t.Fatalf("concentric parallel: dist=%g want=5 err=%v", p1.Dist(p2), err)
	}

	// 7. Concentric disjoint arcs: [0, pi/4] (R=5) and [pi/2, 3*pi/4] (R=2) -> closest at (5*cos(pi/4),5*sin(pi/4),0) and (0,2,0).
	a1 := makeTestArc(V3(0, 0, 0), V3(0, 0, 1), 5, 0, math.Pi/4, 4, false)
	a2 := makeTestArc(V3(0, 0, 0), V3(0, 0, 1), 2, math.Pi/2, math.Pi/4, 4, false)
	p1, p2, err = ClosestParallelCircles(a1, a2)
	want := V3(5*math.Cos(math.Pi/4), 5*math.Sin(math.Pi/4), 0).Dist(V3(0, 2, 0))
	if err != nil || math.Abs(p1.Dist(p2)-want) > 1e-12 {
		t.Fatalf("concentric disjoint arcs: dist=%g want=%g err=%v", p1.Dist(p2), want, err)
	}
}

func TestRandomizedDenseSamplingVerification(t *testing.T) {
	rng := rand.New(rand.NewSource(20261212))
	randVec := func(scale float64) Vec3 {
		return V3((rng.Float64()*2-1)*scale, (rng.Float64()*2-1)*scale, (rng.Float64()*2-1)*scale)
	}
	randUnit := func() Vec3 {
		for {
			v := randVec(1)
			if v.Len() > 0.2 {
				return v.Unit()
			}
		}
	}
	randCurve := func(normal Vec3) EdgeGroup {
		center := randVec(15)
		radius := 1.0 + rng.Float64()*12.0
		if rng.Intn(4) == 0 {
			return makeTestCircle(center, normal, radius)
		}
		start := rng.Float64() * 2 * math.Pi
		// Bias heavily toward major arcs (> pi) as well as minor arcs.
		sweep := 0.2 + rng.Float64()*(2*math.Pi-0.4)
		if rng.Intn(2) == 0 {
			sweep = math.Pi + 0.1 + rng.Float64()*(math.Pi-0.2)
		}
		nPts := 3 + rng.Intn(5) // coarse points so polyline would have huge error
		return makeTestArc(center, normal, radius, start, sweep, nPts, rng.Intn(2) == 0)
	}

	// 1. Random arcs/circles vs tilted 3D segments.
	for i := 0; i < 120; i++ {
		e := randCurve(randUnit())
		a, b := randVec(20), randVec(20)
		if a.Dist(b) < 0.5 {
			b = a.Add(V3(3, 4, 5))
		}
		qc, qs, err := ClosestCircleSegment(e, a, b)
		if err != nil {
			t.Fatalf("iter %d ClosestCircleSegment err: %v", i, err)
		}
		assertOnCurve(t, e, qc)
		assertOnSegment(t, qs, a, b)
		gotDist := qc.Dist(qs)

		// Independent dense sampling on the curve.
		const samples = 4000
		pts := sampleCurve(e, samples)
		denseMin := math.Inf(1)
		for _, p := range pts {
			if d := p.Dist(closestPointOnSegment(a, b, p)); d < denseMin {
				denseMin = d
			}
		}
		// Analytic must be <= denseMin (up to tiny float rounding) and within sampling step bound.
		stepBound := (2*math.Pi*e.Radius)/float64(samples) + 1e-6
		if gotDist > denseMin+1e-7 {
			t.Fatalf("iter %d segment: analytic dist %g > dense sample min %g", i, gotDist, denseMin)
		}
		if denseMin-gotDist > stepBound {
			t.Fatalf("iter %d segment: denseMin %g - gotDist %g exceeds stepBound %g", i, denseMin, gotDist, stepBound)
		}
	}

	// 2. Random arcs/circles vs tilted 3D planes.
	for i := 0; i < 120; i++ {
		e := randCurve(randUnit())
		p0 := randVec(15)
		pn := randUnit()
		qc, qp, err := ClosestCirclePlane(e, p0, pn)
		if err != nil {
			t.Fatalf("iter %d ClosestCirclePlane err: %v", i, err)
		}
		assertOnCurve(t, e, qc)
		if math.Abs(qp.Sub(p0).Dot(pn)) > 1e-7 {
			t.Fatalf("iter %d qp not on plane: %g", i, qp.Sub(p0).Dot(pn))
		}
		gotDist := qc.Dist(qp)

		const samples = 4000
		pts := sampleCurve(e, samples)
		denseMin := math.Inf(1)
		for _, p := range pts {
			if d := math.Abs(p.Sub(p0).Dot(pn)); d < denseMin {
				denseMin = d
			}
		}
		stepBound := (2*math.Pi*e.Radius)/float64(samples) + 1e-6
		if gotDist > denseMin+1e-7 || denseMin-gotDist > stepBound {
			t.Fatalf("iter %d plane: gotDist=%g denseMin=%g bound=%g", i, gotDist, denseMin, stepBound)
		}
	}

	// 3. Random parallel circles/arcs (disjoint, intersecting, tangent, opposite normals).
	for i := 0; i < 120; i++ {
		n := randUnit()
		e := randCurve(n)
		n2 := n
		if rng.Intn(2) == 0 {
			n2 = n.Scale(-1)
		}
		f := randCurve(n2)
		// Occasionally force intersecting or tangent center distances.
		if i%3 == 0 {
			pl := PlaneFromNormal(e.Center, n)
			ang := rng.Float64() * 2 * math.Pi
			d := math.Abs(e.Radius-f.Radius) + rng.Float64()*(e.Radius+f.Radius-math.Abs(e.Radius-f.Radius))
			if i%6 == 0 {
				d = e.Radius + f.Radius // tangent
			}
			dz := (rng.Float64()*2 - 1) * 5
			shift := pl.XDir.Scale(d * math.Cos(ang)).Add(pl.YDir.Scale(d * math.Sin(ang))).Add(n.Scale(dz))
			delta := e.Center.Add(shift).Sub(f.Center)
			f.Center = f.Center.Add(delta)
			f.Start = f.Start.Add(delta)
			f.End = f.End.Add(delta)
			for j := range f.Points {
				f.Points[j] = f.Points[j].Add(delta)
			}
		}

		p1, p2, err := ClosestParallelCircles(e, f)
		if err != nil {
			t.Fatalf("iter %d ClosestParallelCircles err: %v", i, err)
		}
		assertOnCurve(t, e, p1)
		assertOnCurve(t, f, p2)
		gotDist := p1.Dist(p2)

		const samples = 2000
		pts := sampleCurve(e, samples)
		denseMin := math.Inf(1)
		for _, p := range pts {
			q, err := ClosestOnCircle(f, p)
			if err != nil {
				t.Fatalf("iter %d ClosestOnCircle err: %v", i, err)
			}
			if d := p.Dist(q); d < denseMin {
				denseMin = d
			}
		}
		stepBound := (2*math.Pi*e.Radius)/float64(samples) + 1e-6
		if gotDist > denseMin+1e-7 || denseMin-gotDist > stepBound {
			t.Fatalf("iter %d parallel: gotDist=%g denseMin=%g bound=%g", i, gotDist, denseMin, stepBound)
		}
	}
}

func TestDegenerateAndInvalidErrors(t *testing.T) {
	validCircle := makeTestCircle(V3(0, 0, 0), V3(0, 0, 1), 5)
	tiltedCircle := makeTestCircle(V3(0, 0, 0), V3(0, 1, 1).Unit(), 5)
	nan := math.NaN()
	inf := math.Inf(1)

	badEdges := []struct {
		name string
		edge EdgeGroup
	}{
		{"line", EdgeGroup{CurveKind: "line", Start: V3(0, 0, 0), End: V3(1, 0, 0)}},
		{"polyline", EdgeGroup{CurveKind: "polyline"}},
		{"empty_kind", EdgeGroup{}},
		{"zero_radius", EdgeGroup{CurveKind: "circle", Normal: V3(0, 0, 1), Radius: 0}},
		{"neg_radius", EdgeGroup{CurveKind: "circle", Normal: V3(0, 0, 1), Radius: -2}},
		{"nan_radius", EdgeGroup{CurveKind: "circle", Normal: V3(0, 0, 1), Radius: nan}},
		{"inf_center", EdgeGroup{CurveKind: "circle", Center: V3(inf, 0, 0), Normal: V3(0, 0, 1), Radius: 5}},
		{"zero_normal", EdgeGroup{CurveKind: "circle", Normal: V3(0, 0, 0), Radius: 5}},
		{"coincident_arc_ends", EdgeGroup{CurveKind: "arc", Normal: V3(0, 0, 1), Radius: 5, Start: V3(5, 0, 0), End: V3(5, 0, 0)}},
		{"out_of_plane_arc", EdgeGroup{CurveKind: "arc", Normal: V3(0, 0, 1), Radius: 5, Start: V3(5, 0, 2), End: V3(0, 5, 0)}},
		{"wrong_radius_arc", EdgeGroup{CurveKind: "arc", Normal: V3(0, 0, 1), Radius: 5, Start: V3(2, 0, 0), End: V3(0, 5, 0)}},
		{"non_monotonic_arc", EdgeGroup{
			CurveKind: "arc", Normal: V3(0, 0, 1), Radius: 5,
			Start: V3(5, 0, 0), End: V3(0, 5, 0),
			Points: []Vec3{V3(5, 0, 0), V3(-5, 0, 0), V3(0, -5, 0), V3(5*math.Cos(0.2), 5*math.Sin(0.2), 0), V3(0, 5, 0)},
		}},
	}
	for _, tc := range badEdges {
		if _, err := CircularLength(tc.edge); err == nil || !hasChinese(err.Error()) {
			t.Errorf("%s: CircularLength expected Chinese error, got %v", tc.name, err)
		}
		if _, err := ClosestOnCircle(tc.edge, V3(1, 2, 3)); err == nil || !hasChinese(err.Error()) {
			t.Errorf("%s: ClosestOnCircle expected Chinese error, got %v", tc.name, err)
		}
		if _, _, err := ClosestCircleSegment(tc.edge, V3(0, 0, 0), V3(1, 0, 0)); err == nil || !hasChinese(err.Error()) {
			t.Errorf("%s: ClosestCircleSegment expected Chinese error, got %v", tc.name, err)
		}
		if _, _, err := ClosestCirclePlane(tc.edge, V3(0, 0, 0), V3(0, 0, 1)); err == nil || !hasChinese(err.Error()) {
			t.Errorf("%s: ClosestCirclePlane expected Chinese error, got %v", tc.name, err)
		}
		if _, _, err := ClosestParallelCircles(tc.edge, validCircle); err == nil || !hasChinese(err.Error()) {
			t.Errorf("%s: ClosestParallelCircles expected Chinese error, got %v", tc.name, err)
		}
	}

	// Extra degenerate target parameters.
	if _, err := ClosestOnCircle(validCircle, V3(nan, 0, 0)); err == nil || !hasChinese(err.Error()) {
		t.Errorf("ClosestOnCircle NaN point: expected Chinese error, got %v", err)
	}
	if _, _, err := ClosestCircleSegment(validCircle, V3(1, 2, 3), V3(1, 2, 3)); err == nil || !hasChinese(err.Error()) {
		t.Errorf("ClosestCircleSegment degenerate segment: expected Chinese error, got %v", err)
	}
	if _, _, err := ClosestCircleSegment(validCircle, V3(nan, 0, 0), V3(1, 0, 0)); err == nil || !hasChinese(err.Error()) {
		t.Errorf("ClosestCircleSegment NaN endpoint: expected Chinese error, got %v", err)
	}
	if _, _, err := ClosestCirclePlane(validCircle, V3(0, 0, 0), V3(0, 0, 0)); err == nil || !hasChinese(err.Error()) {
		t.Errorf("ClosestCirclePlane zero normal: expected Chinese error, got %v", err)
	}
	if _, _, err := ClosestCirclePlane(validCircle, V3(inf, 0, 0), V3(0, 0, 1)); err == nil || !hasChinese(err.Error()) {
		t.Errorf("ClosestCirclePlane Inf origin: expected Chinese error, got %v", err)
	}
	if _, _, err := ClosestParallelCircles(validCircle, tiltedCircle); err == nil || !hasChinese(err.Error()) {
		t.Errorf("ClosestParallelCircles non-parallel: expected Chinese error, got %v", err)
	}
}
