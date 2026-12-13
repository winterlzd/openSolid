package cad

import (
	"math"
	"strings"
	"testing"
)

func referenceCtrlPoints(pts []Vec2, closed bool) ([]Vec2, int) {
	n := len(pts)
	if closed && n >= 3 {
		ctrl := make([]Vec2, 0, n+3)
		ctrl = append(ctrl, pts[n-1])
		ctrl = append(ctrl, pts...)
		ctrl = append(ctrl, pts[0], pts[1])
		return ctrl, n
	}
	pStart := pts[0].Scale(2).Sub(pts[1])
	pEnd := pts[n-1].Scale(2).Sub(pts[n-2])
	ctrl := make([]Vec2, 0, n+2)
	ctrl = append(ctrl, pStart)
	ctrl = append(ctrl, pts...)
	ctrl = append(ctrl, pEnd)
	return ctrl, n - 1
}

// gaussLegendre4SignedArea integrates 1/2 * cross(P(u) - origin, P'(u)) on [0, 1]
// using 4-point Gauss-Legendre quadrature (exact for polynomials up to degree 7;
// the cubic Bézier area integrand has degree 5).
func gaussLegendre4SignedArea(c CubicBezier2, origin Vec2) float64 {
	// Nodes and weights on [-1, 1].
	nodes := [4]float64{
		-0.8611363115940526,
		-0.3399810435848563,
		0.3399810435848563,
		0.8611363115940526,
	}
	weights := [4]float64{
		0.3478548451374538,
		0.6521451548625461,
		0.6521451548625461,
		0.3478548451374538,
	}
	sum := 0.0
	for i := 0; i < 4; i++ {
		u := 0.5 * (nodes[i] + 1.0)
		p := c.Eval(u).Sub(origin)
		dp := c.Derivative(u)
		sum += weights[i] * p.Cross(dp)
	}
	return 0.25 * sum // 1/2 (area) * 1/2 (Jacobian from [-1,1] to [0,1])
}

func reversePoints(pts []Vec2) []Vec2 {
	out := make([]Vec2, len(pts))
	for i := range pts {
		out[i] = pts[len(pts)-1-i]
	}
	return out
}

func TestSplineBezierMatchesEvalCentripetalCatmullRom(t *testing.T) {
	cases := []struct {
		name   string
		pts    []Vec2
		closed bool
	}{
		{
			name: "open_3pts_unequal",
			pts: []Vec2{
				V2(0, 0),
				V2(1.2, 4.5),
				V2(25.0, -3.0),
			},
			closed: false,
		},
		{
			name: "open_6pts_extreme_unequal_knots",
			pts: []Vec2{
				V2(-12.5, 3.2),
				V2(-12.45, 3.28),
				V2(-2.0, 14.0),
				V2(4.5, -8.5),
				V2(40.0, 2.0),
				V2(40.2, 2.9),
			},
			closed: false,
		},
		{
			name: "open_collinear_unequal_knots",
			pts: []Vec2{
				V2(1, 2),
				V2(2, 4),
				V2(12, 24),
				V2(14, 28),
			},
			closed: false,
		},
		{
			name: "closed_3pts_triangle",
			pts: []Vec2{
				V2(0, 0),
				V2(15, 2),
				V2(4, 18),
			},
			closed: true,
		},
		{
			name: "closed_6pts_asymmetric_unequal",
			pts: []Vec2{
				V2(0, 0),
				V2(0.3, 0.1),
				V2(18, -2),
				V2(22, 11),
				V2(8, 9),
				V2(-4, 15),
			},
			closed: true,
		},
	}

	globalMaxErr := 0.0
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spans, err := SplineBezierSpans(tc.pts, tc.closed)
			if err != nil {
				t.Fatalf("SplineBezierSpans failed: %v", err)
			}
			ctrl, wantSpans := referenceCtrlPoints(tc.pts, tc.closed)
			if len(spans) != wantSpans {
				t.Fatalf("got %d spans, want %d", len(spans), wantSpans)
			}

			maxErr := 0.0
			const samples = 100
			for i, sp := range spans {
				p0, p1, p2, p3 := ctrl[i], ctrl[i+1], ctrl[i+2], ctrl[i+3]
				for s := 0; s <= samples; s++ {
					u := float64(s) / float64(samples)
					got := sp.Eval(u)
					want := evalCentripetalCatmullRom(p0, p1, p2, p3, u)
					d := got.Dist(want)
					if d > maxErr {
						maxErr = d
					}
				}
				// Also test non-dyadic interior parameters.
				for _, u := range []float64{1.0 / 7.0, 0.3719, 0.6180339887, 6.0 / 7.0} {
					got := sp.Eval(u)
					want := evalCentripetalCatmullRom(p0, p1, p2, p3, u)
					if d := got.Dist(want); d > maxErr {
						maxErr = d
					}
				}
			}

			// Verify exact agreement with sampleSpline's output points.
			sampled := sampleSpline(tc.pts, tc.closed)
			const stepsPerSpan = 12
			if len(sampled) != len(spans)*stepsPerSpan+1 {
				t.Fatalf("unexpected sampleSpline length %d", len(sampled))
			}
			maxSampleErr := 0.0
			for i, sp := range spans {
				for s := 0; s < stepsPerSpan; s++ {
					u := float64(s) / float64(stepsPerSpan)
					d := sp.Eval(u).Dist(sampled[i*stepsPerSpan+s])
					if d > maxSampleErr {
						maxSampleErr = d
					}
				}
			}
			endErr := spans[len(spans)-1].Eval(1).Dist(sampled[len(sampled)-1])
			if endErr > maxSampleErr {
				maxSampleErr = endErr
			}

			if maxErr > globalMaxErr {
				globalMaxErr = maxErr
			}
			t.Logf("%s: maxErr vs evalCentripetalCatmullRom = %.3e, vs sampleSpline = %.3e", tc.name, maxErr, maxSampleErr)
			if maxErr > 1e-12 {
				t.Fatalf("max error %.3e exceeds 1e-12", maxErr)
			}
			if maxSampleErr > 1e-12 {
				t.Fatalf("max sampleSpline error %.3e exceeds 1e-12", maxSampleErr)
			}
		})
	}
	t.Logf("overall max geometry error across open/closed cases: %.3e", globalMaxErr)
}

func TestSplineBezierOpenTwoPoints(t *testing.T) {
	pts := []Vec2{V2(-3.5, 2.25), V2(14.75, -9.5)}
	spans, err := SplineBezierSpans(pts, false)
	if err != nil {
		t.Fatalf("SplineBezierSpans(2pts, open) failed: %v", err)
	}
	if len(spans) != 1 {
		t.Fatalf("got %d spans, want 1", len(spans))
	}
	sp := spans[0]
	ctrl, _ := referenceCtrlPoints(pts, false)
	wantDir := pts[1].Sub(pts[0])

	maxLineErr := 0.0
	maxCRErr := 0.0
	maxDerivErr := 0.0
	for s := 0; s <= 50; s++ {
		u := float64(s) / 50.0
		got := sp.Eval(u)
		wantLine := pts[0].Add(wantDir.Scale(u))
		wantCR := evalCentripetalCatmullRom(ctrl[0], ctrl[1], ctrl[2], ctrl[3], u)
		if d := got.Dist(wantLine); d > maxLineErr {
			maxLineErr = d
		}
		if d := got.Dist(wantCR); d > maxCRErr {
			maxCRErr = d
		}
		if d := sp.Derivative(u).Dist(wantDir); d > maxDerivErr {
			maxDerivErr = d
		}
	}
	origin := V2(1.0, -2.0)
	wantArea := 0.5 * pts[0].Sub(origin).Cross(pts[1].Sub(origin))
	areaErr := math.Abs(sp.SignedArea(origin) - wantArea)

	minB, maxB := sp.Bounds()
	wantMin := V2(math.Min(pts[0].X, pts[1].X), math.Min(pts[0].Y, pts[1].Y))
	wantMax := V2(math.Max(pts[0].X, pts[1].X), math.Max(pts[0].Y, pts[1].Y))
	if minB.Dist(wantMin) > 1e-13 || maxB.Dist(wantMax) > 1e-13 {
		t.Fatalf("Bounds got (%v, %v), want (%v, %v)", minB, maxB, wantMin, wantMax)
	}

	t.Logf("2-point open: lineErr=%.3e crErr=%.3e derivErr=%.3e areaErr=%.3e", maxLineErr, maxCRErr, maxDerivErr, areaErr)
	if maxLineErr > 1e-13 || maxCRErr > 1e-13 || maxDerivErr > 1e-13 || areaErr > 1e-13 {
		t.Fatalf("2-point open exceeded tolerance")
	}
}

func TestSplineBezierReverse(t *testing.T) {
	// Single-span CubicBezier2.Reverse invariants.
	c := CubicBezier2{
		P0: V2(1, 2),
		P1: V2(4, 9),
		P2: V2(11, -3),
		P3: V2(15, 5),
	}
	rev := c.Reverse()
	maxEvalErr := 0.0
	maxDerivErr := 0.0
	for s := 0; s <= 40; s++ {
		u := float64(s) / 40.0
		if d := rev.Eval(u).Dist(c.Eval(1 - u)); d > maxEvalErr {
			maxEvalErr = d
		}
		if d := rev.Derivative(u).Add(c.Derivative(1 - u)).Len(); d > maxDerivErr {
			maxDerivErr = d
		}
	}
	origin := V2(-5, 3)
	areaErr := math.Abs(c.SignedArea(origin) + rev.SignedArea(origin))
	minA, maxA := c.Bounds()
	minB, maxB := rev.Bounds()
	if minA.Dist(minB) > 1e-13 || maxA.Dist(maxB) > 1e-13 {
		t.Fatalf("Reverse changed Bounds: (%v,%v) vs (%v,%v)", minA, maxA, minB, maxB)
	}
	if maxEvalErr > 1e-13 || maxDerivErr > 1e-13 || areaErr > 1e-13 {
		t.Fatalf("CubicBezier2.Reverse failed: eval=%.3e deriv=%.3e area=%.3e", maxEvalErr, maxDerivErr, areaErr)
	}

	// Open spline point reversal.
	openPts := []Vec2{V2(0, 0), V2(2, 7), V2(14, 3), V2(18, -6), V2(30, 4)}
	fwdOpen, err := SplineBezierSpans(openPts, false)
	if err != nil {
		t.Fatalf("fwd open failed: %v", err)
	}
	revOpen, err := SplineBezierSpans(reversePoints(openPts), false)
	if err != nil {
		t.Fatalf("rev open failed: %v", err)
	}
	maxOpenRevErr := 0.0
	for i := range fwdOpen {
		want := fwdOpen[len(fwdOpen)-1-i].Reverse()
		got := revOpen[i]
		for _, d := range []float64{
			got.P0.Dist(want.P0),
			got.P1.Dist(want.P1),
			got.P2.Dist(want.P2),
			got.P3.Dist(want.P3),
		} {
			if d > maxOpenRevErr {
				maxOpenRevErr = d
			}
		}
	}

	// Closed spline point reversal.
	closedPts := []Vec2{V2(0, 0), V2(12, -2), V2(19, 9), V2(6, 17), V2(-5, 8)}
	fwdClosed, err := SplineBezierSpans(closedPts, true)
	if err != nil {
		t.Fatalf("fwd closed failed: %v", err)
	}
	revClosed, err := SplineBezierSpans(reversePoints(closedPts), true)
	if err != nil {
		t.Fatalf("rev closed failed: %v", err)
	}
	// reversePoints maps [p0, p1, ..., p_{n-1}] -> [p_{n-1}, ..., p1, p0].
	// Reversed span k connects p_{n-1-k} -> p_{n-2-k} (mod n), which is the reverse
	// of forward span (n-2-k) mod n.
	n := len(closedPts)
	maxClosedRevErr := 0.0
	for k := 0; k < n; k++ {
		fwdIdx := (n - 2 - k + n) % n
		want := fwdClosed[fwdIdx].Reverse()
		got := revClosed[k]
		for _, d := range []float64{
			got.P0.Dist(want.P0),
			got.P1.Dist(want.P1),
			got.P2.Dist(want.P2),
			got.P3.Dist(want.P3),
		} {
			if d > maxClosedRevErr {
				maxClosedRevErr = d
			}
		}
	}

	var fwdArea, revArea float64
	for _, sp := range fwdClosed {
		fwdArea += sp.SignedArea(closedPts[0])
	}
	for _, sp := range revClosed {
		revArea += sp.SignedArea(closedPts[0])
	}
	closedAreaErr := math.Abs(fwdArea + revArea)

	t.Logf("reverse errors: openCtrl=%.3e closedCtrl=%.3e closedArea=%.3e", maxOpenRevErr, maxClosedRevErr, closedAreaErr)
	if maxOpenRevErr > 1e-13 || maxClosedRevErr > 1e-13 || closedAreaErr > 1e-12 {
		t.Fatalf("spline reversal exceeded tolerance")
	}
}

func TestSplineBezierC1Continuity(t *testing.T) {
	cases := []struct {
		name   string
		pts    []Vec2
		closed bool
	}{
		{
			name:   "open_unequal",
			pts:    []Vec2{V2(0, 0), V2(0.5, 2.0), V2(9.0, 4.5), V2(11.0, -3.0), V2(35.0, 1.0)},
			closed: false,
		},
		{
			name:   "closed_unequal",
			pts:    []Vec2{V2(0, 0), V2(1.0, 0.2), V2(14.0, 1.5), V2(16.0, 13.0), V2(3.0, 11.0)},
			closed: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spans, err := SplineBezierSpans(tc.pts, tc.closed)
			if err != nil {
				t.Fatalf("SplineBezierSpans failed: %v", err)
			}

			joinCount := len(spans) - 1
			if tc.closed {
				joinCount = len(spans)
			}

			maxC0Err := 0.0
			maxC1Err := 0.0
			for i := 0; i < joinCount; i++ {
				next := (i + 1) % len(spans)
				a, b := spans[i], spans[next]
				if d := a.P3.Dist(b.P0); d > maxC0Err {
					maxC0Err = d
				}
				dtA := math.Sqrt(a.P3.Dist(a.P0))
				dtB := math.Sqrt(b.P3.Dist(b.P0))
				tanOut := a.Derivative(1).Scale(1.0 / dtA)
				tanIn := b.Derivative(0).Scale(1.0 / dtB)
				if d := tanOut.Dist(tanIn); d > maxC1Err {
					maxC1Err = d
				}
			}

			// Verify Derivative(u) against central finite differences.
			const h = 1e-6
			maxFDErr := 0.0
			for _, sp := range spans {
				for _, u := range []float64{0.15, 0.5, 0.85} {
					fd := sp.Eval(u + h).Sub(sp.Eval(u - h)).Scale(1.0 / (2 * h))
					if d := sp.Derivative(u).Dist(fd); d > maxFDErr {
						maxFDErr = d
					}
				}
			}

			t.Logf("%s: maxC0=%.3e maxC1(dP/dt)=%.3e maxFD=%.3e", tc.name, maxC0Err, maxC1Err, maxFDErr)
			if maxC0Err > 0 || maxC1Err > 1e-12 || maxFDErr > 1e-7 {
				t.Fatalf("continuity/derivative check failed")
			}
		})
	}
}

func TestSplineBezierSignedArea(t *testing.T) {
	// 1. Exact parabola x(u)=u, y(u)=u^2 (degree-elevated to cubic): area = 1/6.
	parabola := CubicBezier2{
		P0: V2(0, 0),
		P1: V2(1.0/3.0, 0),
		P2: V2(2.0/3.0, 1.0/3.0),
		P3: V2(1, 1),
	}
	if err := math.Abs(parabola.SignedArea(V2(0, 0)) - 1.0/6.0); err > 1e-15 {
		t.Fatalf("parabola SignedArea error %.3e", err)
	}

	// Moving the origin along the chord does not change the sector at
	// all. The small bulge must survive even when pole coordinates would
	// round off completely if expressed relative to that origin.
	for _, offset := range []float64{1e7, -1e10, 1e18} {
		if err := math.Abs(parabola.SignedArea(V2(offset, offset)) - 1.0/6); err > 1e-15 {
			t.Fatalf("lost parabolic area at %g: %.3e", offset, err)
		}
	}

	// 2. Closed CCW spline: verify analytic area vs 4-point Gauss-Legendre,
	// origin independence, and convergence of dense polygon shoelace area.
	ccwPts := []Vec2{
		V2(0, 0),
		V2(12, -1),
		V2(18, 7),
		V2(9, 15),
		V2(-3, 10),
	}
	spans, err := SplineBezierSpans(ccwPts, true)
	if err != nil {
		t.Fatalf("SplineBezierSpans failed: %v", err)
	}

	areaAt := func(origin Vec2) float64 {
		sum := 0.0
		for _, sp := range spans {
			sum += sp.SignedArea(origin)
		}
		return sum
	}

	areaLocal := areaAt(ccwPts[0])
	areaZero := areaAt(V2(0, 0))
	areaShifted := areaAt(V2(321.5, -456.75))

	quadArea := 0.0
	for _, sp := range spans {
		quadArea += gaussLegendre4SignedArea(sp, ccwPts[0])
	}

	// Dense polygon approximation for independent geometric confirmation.
	const sub = 256
	poly := make([]Vec2, 0, len(spans)*sub)
	for _, sp := range spans {
		for s := 0; s < sub; s++ {
			poly = append(poly, sp.Eval(float64(s)/float64(sub)))
		}
	}
	polyArea := SignedArea(poly)

	quadErr := math.Abs(areaLocal - quadArea)
	originErr := math.Max(math.Abs(areaLocal-areaZero), math.Abs(areaLocal-areaShifted))
	polyRelErr := math.Abs(areaLocal-polyArea) / math.Abs(areaLocal)

	t.Logf("closed CCW area=%.12f quadErr=%.3e originErr=%.3e densePolyRelErr=%.3e",
		areaLocal, quadErr, originErr, polyRelErr)
	if areaLocal <= 0 {
		t.Fatalf("expected positive CCW area, got %v", areaLocal)
	}
	if quadErr > 1e-12 || originErr > 1e-11 || polyRelErr > 1e-5 {
		t.Fatalf("area validation failed")
	}
}

func TestSplineBezierFarCoordinates(t *testing.T) {
	basePts := []Vec2{
		V2(0, 0),
		V2(10, -2),
		V2(16, 9),
		V2(4, 14),
		V2(-4, 6),
	}
	baseSpans, err := SplineBezierSpans(basePts, true)
	if err != nil {
		t.Fatalf("base SplineBezierSpans failed: %v", err)
	}
	baseArea := 0.0
	for _, sp := range baseSpans {
		baseArea += sp.SignedArea(basePts[0])
	}

	offsets := []Vec2{V2(1e6, -2e6), V2(1e8, 1e8)}
	for _, off := range offsets {
		farPts := make([]Vec2, len(basePts))
		for i, p := range basePts {
			farPts[i] = p.Add(off)
		}
		farSpans, err := SplineBezierSpans(farPts, true)
		if err != nil {
			t.Fatalf("far SplineBezierSpans(offset=%v) failed: %v", off, err)
		}

		maxEvalErr := 0.0
		maxDerivErr := 0.0
		maxBoundsErr := 0.0
		farAreaLocal := 0.0
		for i, sp := range farSpans {
			base := baseSpans[i]
			farAreaLocal += sp.SignedArea(farPts[0])
			for s := 0; s <= 20; s++ {
				u := float64(s) / 20.0
				if d := sp.Eval(u).Sub(off).Dist(base.Eval(u)); d > maxEvalErr {
					maxEvalErr = d
				}
				if d := sp.Derivative(u).Dist(base.Derivative(u)); d > maxDerivErr {
					maxDerivErr = d
				}
			}
			bMin, bMax := base.Bounds()
			fMin, fMax := sp.Bounds()
			if d := fMin.Sub(off).Dist(bMin); d > maxBoundsErr {
				maxBoundsErr = d
			}
			if d := fMax.Sub(off).Dist(bMax); d > maxBoundsErr {
				maxBoundsErr = d
			}
		}

		areaRelErr := math.Abs(farAreaLocal-baseArea) / math.Abs(baseArea)
		// Expected coordinate quantization at magnitude |off| is ~ |off| * 2^-52.
		ulp := math.Nextafter(math.Max(math.Abs(off.X), math.Abs(off.Y)), math.Inf(1)) - math.Max(math.Abs(off.X), math.Abs(off.Y))
		t.Logf("offset=%v: maxEvalErr=%.3e (ulp=%.3e) maxDerivErr=%.3e maxBoundsErr=%.3e localAreaRelErr=%.3e",
			off, maxEvalErr, ulp, maxDerivErr, maxBoundsErr, areaRelErr)
		if maxEvalErr > 16*ulp {
			t.Fatalf("far Eval error %.3e exceeds 16*ulp (%.3e)", maxEvalErr, 16*ulp)
		}
		if maxDerivErr > 64*ulp {
			t.Fatalf("far Derivative error %.3e exceeds 64*ulp (%.3e)", maxDerivErr, 64*ulp)
		}
		if maxBoundsErr > 16*ulp {
			t.Fatalf("far Bounds error %.3e exceeds 16*ulp (%.3e)", maxBoundsErr, 16*ulp)
		}
		if areaRelErr > 1e-6 {
			t.Fatalf("far SignedArea(localOrigin) relative error %.3e exceeds 1e-6", areaRelErr)
		}
	}
}

func TestSplineBezierSmallGeometry(t *testing.T) {
	basePts := []Vec2{
		V2(0, 0),
		V2(2.0, 0.5),
		V2(3.5, 2.5),
		V2(1.0, 3.2),
		V2(-0.5, 1.5),
	}
	baseSpans, err := SplineBezierSpans(basePts, true)
	if err != nil {
		t.Fatalf("base failed: %v", err)
	}
	baseArea := 0.0
	for _, sp := range baseSpans {
		baseArea += sp.SignedArea(basePts[0])
	}

	for _, scale := range []float64{1e-5, 1e-7} {
		smallPts := make([]Vec2, len(basePts))
		for i, p := range basePts {
			smallPts[i] = p.Scale(scale)
		}
		spans, err := SplineBezierSpans(smallPts, true)
		if err != nil {
			t.Fatalf("small scale=%g failed: %v", scale, err)
		}

		ctrl, _ := referenceCtrlPoints(smallPts, true)
		maxCRErr := 0.0
		smallArea := 0.0
		for i, sp := range spans {
			smallArea += sp.SignedArea(smallPts[0])
			for s := 0; s <= 20; s++ {
				u := float64(s) / 20.0
				want := evalCentripetalCatmullRom(ctrl[i], ctrl[i+1], ctrl[i+2], ctrl[i+3], u)
				if d := sp.Eval(u).Dist(want); d > maxCRErr {
					maxCRErr = d
				}
			}
		}

		relCRErr := maxCRErr / scale
		wantArea := baseArea * scale * scale
		areaRelErr := math.Abs(smallArea-wantArea) / math.Abs(wantArea)
		t.Logf("scale=%.0e: maxCRErr=%.3e (rel=%.3e) areaRelErr=%.3e", scale, maxCRErr, relCRErr, areaRelErr)
		if relCRErr > 1e-12 || areaRelErr > 1e-12 {
			t.Fatalf("small geometry scale=%g exceeded tolerance", scale)
		}
	}
}

func TestSplineBezierBounds(t *testing.T) {
	// Curve with interior extrema in both X and Y beyond endpoints.
	c := CubicBezier2{
		P0: V2(0, 0),
		P1: V2(-8, 15),
		P2: V2(18, -12),
		P3: V2(10, 4),
	}
	minB, maxB := c.Bounds()

	const samples = 20000
	sampMin := c.P0
	sampMax := c.P0
	for s := 0; s <= samples; s++ {
		p := c.Eval(float64(s) / float64(samples))
		if p.X < minB.X-1e-13 || p.X > maxB.X+1e-13 || p.Y < minB.Y-1e-13 || p.Y > maxB.Y+1e-13 {
			t.Fatalf("sample %v outside Bounds (%v, %v)", p, minB, maxB)
		}
		sampMin.X = math.Min(sampMin.X, p.X)
		sampMin.Y = math.Min(sampMin.Y, p.Y)
		sampMax.X = math.Max(sampMax.X, p.X)
		sampMax.Y = math.Max(sampMax.Y, p.Y)
	}
	// Analytical bounds should be tighter than or equal to dense sampling (within O(1/N^2)).
	if minB.X > sampMin.X+1e-12 || minB.Y > sampMin.Y+1e-12 || maxB.X < sampMax.X-1e-12 || maxB.Y < sampMax.Y-1e-12 {
		t.Fatalf("Bounds (%v, %v) failed to enclose dense samples (%v, %v)", minB, maxB, sampMin, sampMax)
	}
	if sampMin.Dist(minB) > 1e-5 || sampMax.Dist(maxB) > 1e-5 {
		t.Fatalf("Bounds (%v, %v) not tight against dense samples (%v, %v)", minB, maxB, sampMin, sampMax)
	}

	// Quadratic-equivalent cubic (a == 0): P0=(0,0), P1=(2/3, 4/3), P2=(4/3, 4/3), P3=(2,0) => max Y = 1 at u=0.5.
	quad := CubicBezier2{
		P0: V2(0, 0),
		P1: V2(2.0/3.0, 4.0/3.0),
		P2: V2(4.0/3.0, 4.0/3.0),
		P3: V2(2, 0),
	}
	qMin, qMax := quad.Bounds()
	if qMin.Dist(V2(0, 0)) > 1e-13 || qMax.Dist(V2(2, 1)) > 1e-13 {
		t.Fatalf("quadratic-equivalent Bounds got (%v, %v), want ((0,0), (2,1))", qMin, qMax)
	}
}

func TestSplineBezierDegenerateAndInvalidErrors(t *testing.T) {
	nan := math.NaN()
	inf := math.Inf(1)

	cases := []struct {
		name      string
		pts       []Vec2
		closed    bool
		wantSubst string
	}{
		{
			name:      "empty_open",
			pts:       nil,
			closed:    false,
			wantSubst: "至少需要 2 个控制点",
		},
		{
			name:      "single_open",
			pts:       []Vec2{V2(1, 2)},
			closed:    false,
			wantSubst: "至少需要 2 个控制点",
		},
		{
			name:      "two_points_closed",
			pts:       []Vec2{V2(0, 0), V2(10, 0)},
			closed:    true,
			wantSubst: "至少需要 3 个控制点",
		},
		{
			name:      "nan_coord",
			pts:       []Vec2{V2(0, 0), V2(nan, 1), V2(5, 2)},
			closed:    false,
			wantSubst: "非法坐标",
		},
		{
			name:      "inf_coord",
			pts:       []Vec2{V2(0, 0), V2(5, inf), V2(10, 0)},
			closed:    false,
			wantSubst: "非法坐标",
		},
		{
			name:      "duplicate_consecutive_open",
			pts:       []Vec2{V2(0, 0), V2(5, 5), V2(5, 5), V2(10, 0)},
			closed:    false,
			wantSubst: "重合",
		},
		{
			name:      "near_duplicate_below_tol",
			pts:       []Vec2{V2(0, 0), V2(5e-10, 0), V2(10, 5)},
			closed:    false,
			wantSubst: "重合",
		},
		{
			name:      "duplicate_wrap_closed",
			pts:       []Vec2{V2(0, 0), V2(10, 0), V2(5, 8), V2(0, 0)},
			closed:    true,
			wantSubst: "重合",
		},
		{
			name:      "foldback_180_open_unequal",
			pts:       []Vec2{V2(0, 0), V2(10, 0), V2(5, 0)},
			closed:    false,
			wantSubst: "倒走",
		},
		{
			name:      "foldback_180_open_return_to_start",
			pts:       []Vec2{V2(0, 0), V2(10, 0), V2(0, 0)},
			closed:    false,
			wantSubst: "倒走",
		},
		{
			name:      "foldback_180_open_rotated",
			pts:       []Vec2{V2(0, 0), V2(3, 4), V2(0.6, 0.8)},
			closed:    false,
			wantSubst: "倒走",
		},
		{
			name:      "foldback_closed_collinear",
			pts:       []Vec2{V2(0, 0), V2(4, 0), V2(10, 0)},
			closed:    true,
			wantSubst: "倒走",
		},
		{
			name:      "foldback_closed_hairpin",
			pts:       []Vec2{V2(0, 0), V2(10, 0), V2(4, 0), V2(4, 6)},
			closed:    true,
			wantSubst: "倒走",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spans, err := SplineBezierSpans(tc.pts, tc.closed)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil (spans=%d)", tc.wantSubst, len(spans))
			}
			if !strings.Contains(err.Error(), tc.wantSubst) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.wantSubst)
			}
		})
	}
}
