package cad

import "math"

// exactLoopWinding computes the exact signed winding number of a closed exactSeg
// loop around query point p using horizontal (+X) ray casting on Y-monotonic
// sub-segments, and reports whether p lies on the loop boundary.
// All segment coordinates are shifted relative to p before evaluation to avoid
// catastrophic cancellation at large world coordinates.
func exactLoopWinding(p Vec2, segs []exactSeg) (winding int, onBoundary bool) {
	n := len(segs)
	for i, seg := range segs {
		var w int
		var on bool
		switch seg.kind {
		case 1:
			w, on = exactArcWinding(p, seg)
		case 2:
			w, on = exactBezierWinding(p, seg)
		default:
			w, on = exactLineWinding(p, seg)
		}
		if on {
			return 0, true
		}
		winding += w

		if n > 0 {
			next := segs[(i+1)%n]
			if seg.p1 != next.p0 {
				cw, con := exactLineWinding(p, exactSeg{kind: 0, p0: seg.p1, p1: next.p0})
				if con {
					return 0, true
				}
				winding += cw
			}
		}
	}
	return winding, false
}

func exactLineWinding(p Vec2, seg exactSeg) (int, bool) {
	q0 := seg.p0.Sub(p)
	q1 := seg.p1.Sub(p)

	if (q0.Y > 0 && q1.Y > 0) || (q0.Y < 0 && q1.Y < 0) || (q0.X < 0 && q1.X < 0) {
		return 0, false
	}

	scale := math.Max(
		math.Max(math.Abs(q0.X), math.Abs(q0.Y)),
		math.Max(math.Abs(q1.X), math.Abs(q1.Y)),
	)
	if scale == 0 {
		return 0, true
	}
	tol := 1e-13 * scale
	if math.Hypot(q0.X, q0.Y) <= tol || math.Hypot(q1.X, q1.Y) <= tol {
		return 0, true
	}

	if q0.Y == 0 && q1.Y == 0 {
		if (q0.X <= tol && q1.X >= -tol) || (q1.X <= tol && q0.X >= -tol) {
			return 0, true
		}
		return 0, false
	}

	upward := q0.Y <= 0 && q1.Y > 0
	downward := q0.Y > 0 && q1.Y <= 0
	if !upward && !downward {
		return 0, false
	}

	cross := q0.Cross(q1)
	segLen := q0.Dist(q1)
	if math.Abs(cross) <= tol*segLen {
		return 0, true
	}
	if upward {
		if cross > 0 {
			return 1, false
		}
		return 0, false
	}
	if cross < 0 {
		return -1, false
	}
	return 0, false
}

func exactArcWinding(p Vec2, seg exactSeg) (int, bool) {
	if !isFinite(seg.radius) || seg.radius <= 0 || !isFinite(seg.sweep) || seg.sweep == 0 {
		return exactLineWinding(p, seg)
	}
	qc := seg.center.Sub(p)
	r := seg.radius
	eps := 1e-9 * r
	if qc.Y-r > eps || qc.Y+r < -eps || qc.X+r < -eps {
		return 0, false
	}

	q0 := seg.p0.Sub(p)
	q1 := seg.p1.Sub(p)
	scale := math.Max(r, math.Max(math.Abs(qc.X), math.Abs(qc.Y)))
	tol := 1e-13 * scale
	if math.Hypot(q0.X, q0.Y) <= tol || math.Hypot(q1.X, q1.Y) <= tol {
		return 0, true
	}

	start := q0.Sub(qc).Angle()
	end := start + seg.sweep

	// Split arc at interior Y-extrema where theta = pi/2 + k*pi.
	var angles [4]float64
	var pts [4]Vec2
	n := 0
	angles[n] = start
	pts[n] = q0
	n++

	if seg.sweep > 0 {
		kStart := int(math.Floor((start-math.Pi*0.5)/math.Pi)) + 1
		for k := kStart; n < 3; k++ {
			a := math.Pi*0.5 + float64(k)*math.Pi
			if a >= end {
				break
			}
			t := (a - start) / seg.sweep
			if t <= 1e-12 || t >= 1-1e-12 {
				continue
			}
			yExt := qc.Y + r
			if k&1 != 0 {
				yExt = qc.Y - r
			}
			angles[n] = a
			pts[n] = V2(qc.X, yExt)
			n++
		}
	} else {
		kStart := int(math.Ceil((start-math.Pi*0.5)/math.Pi)) - 1
		for k := kStart; n < 3; k-- {
			a := math.Pi*0.5 + float64(k)*math.Pi
			if a <= end {
				break
			}
			t := (a - start) / seg.sweep
			if t <= 1e-12 || t >= 1-1e-12 {
				continue
			}
			yExt := qc.Y + r
			if k&1 != 0 {
				yExt = qc.Y - r
			}
			angles[n] = a
			pts[n] = V2(qc.X, yExt)
			n++
		}
	}

	angles[n] = end
	pts[n] = q1
	n++

	winding := 0
	for i := 0; i < n-1; i++ {
		aPt, bPt := pts[i], pts[i+1]
		if math.Hypot(aPt.X, aPt.Y) <= tol || math.Hypot(bPt.X, bPt.Y) <= tol {
			return 0, true
		}

		upward := aPt.Y <= 0 && bPt.Y > 0
		downward := aPt.Y > 0 && bPt.Y <= 0
		if !upward && !downward {
			continue
		}

		var xCross float64
		if upward && aPt.Y == 0 {
			xCross = aPt.X
		} else if downward && bPt.Y == 0 {
			xCross = bPt.X
		} else {
			absY := math.Abs(qc.Y)
			dx2 := (r - absY) * (r + absY)
			if dx2 < 0 {
				dx2 = 0
			}
			dx := math.Sqrt(dx2)
			aMid := 0.5 * (angles[i] + angles[i+1])
			if math.Cos(aMid) >= 0 {
				xCross = qc.X + dx
			} else {
				xCross = qc.X - dx
			}
		}

		if math.Abs(xCross) <= tol {
			return 0, true
		}
		if xCross > 0 {
			if upward {
				winding++
			} else {
				winding--
			}
		}
	}
	return winding, false
}

func exactBezierWinding(p Vec2, seg exactSeg) (int, bool) {
	c := CubicBezier2{
		P0: seg.p0.Sub(p),
		P1: seg.ctrl1.Sub(p),
		P2: seg.ctrl2.Sub(p),
		P3: seg.p1.Sub(p),
	}

	minY := math.Min(math.Min(c.P0.Y, c.P1.Y), math.Min(c.P2.Y, c.P3.Y))
	maxY := math.Max(math.Max(c.P0.Y, c.P1.Y), math.Max(c.P2.Y, c.P3.Y))
	maxX := math.Max(math.Max(c.P0.X, c.P1.X), math.Max(c.P2.X, c.P3.X))
	if minY > 0 || maxY < 0 || maxX < 0 {
		return 0, false
	}

	scale := math.Max(
		math.Max(math.Max(math.Abs(c.P0.X), math.Abs(c.P0.Y)), math.Max(math.Abs(c.P1.X), math.Abs(c.P1.Y))),
		math.Max(math.Max(math.Abs(c.P2.X), math.Abs(c.P2.Y)), math.Max(math.Abs(c.P3.X), math.Abs(c.P3.Y))),
	)
	if scale == 0 {
		return 0, true
	}
	tol := 1e-13 * scale
	if math.Hypot(c.P0.X, c.P0.Y) <= tol || math.Hypot(c.P3.X, c.P3.Y) <= tol {
		return 0, true
	}

	yRoots, yn := cubicBezier1DExtrema(c.P0.Y, c.P1.Y, c.P2.Y, c.P3.Y)
	if yn == 2 && yRoots[0] > yRoots[1] {
		yRoots[0], yRoots[1] = yRoots[1], yRoots[0]
	}

	var us [4]float64
	var pts [4]Vec2
	n := 0
	us[n] = 0
	pts[n] = c.P0
	n++
	for i := 0; i < yn; i++ {
		u := yRoots[i]
		if u <= us[n-1]+1e-12 || u >= 1-1e-12 {
			continue
		}
		us[n] = u
		pts[n] = c.Eval(u)
		n++
	}
	us[n] = 1
	pts[n] = c.P3
	n++

	winding := 0
	for i := 0; i < n-1; i++ {
		uA, uB := us[i], us[i+1]
		aPt, bPt := pts[i], pts[i+1]
		if math.Hypot(aPt.X, aPt.Y) <= tol || math.Hypot(bPt.X, bPt.Y) <= tol {
			return 0, true
		}

		if aPt.Y == 0 && bPt.Y == 0 {
			if bezierHorizontalSpanContainsZero(c, uA, uB, aPt.X, bPt.X, tol) {
				return 0, true
			}
			continue
		}

		upward := aPt.Y <= 0 && bPt.Y > 0
		downward := aPt.Y > 0 && bPt.Y <= 0
		if !upward && !downward {
			continue
		}

		var xCross float64
		if upward && aPt.Y == 0 {
			xCross = aPt.X
		} else if downward && bPt.Y == 0 {
			xCross = bPt.X
		} else {
			uStar := solveBezierMonotonicYRoot(c, uA, uB, aPt.Y, bPt.Y)
			xCross = c.Eval(uStar).X
		}

		if math.Abs(xCross) <= tol {
			return 0, true
		}
		if xCross > 0 {
			if upward {
				winding++
			} else {
				winding--
			}
		}
	}
	return winding, false
}

func bezierHorizontalSpanContainsZero(c CubicBezier2, uA, uB, xA, xB, tol float64) bool {
	minX := math.Min(xA, xB)
	maxX := math.Max(xA, xB)
	xRoots, xn := cubicBezier1DExtrema(c.P0.X, c.P1.X, c.P2.X, c.P3.X)
	for i := 0; i < xn; i++ {
		u := xRoots[i]
		if u > uA && u < uB {
			x := c.Eval(u).X
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
		}
	}
	return minX <= tol && maxX >= -tol
}

func solveBezierMonotonicYRoot(c CubicBezier2, uA, uB, yA, yB float64) float64 {
	lo, hi := uA, uB
	fLo, fHi := yA, yB

	u := lo + (hi-lo)*(-fLo/(fHi-fLo))
	if !(u > lo && u < hi) {
		u = 0.5 * (lo + hi)
	}

	for iter := 0; iter < 64; iter++ {
		fu := c.Eval(u).Y
		if fu == 0 {
			return u
		}
		if (fu < 0) == (fLo < 0) {
			lo = u
			fLo = fu
		} else {
			hi = u
			fHi = fu
		}
		if hi-lo <= 1e-15*math.Max(1.0, hi) {
			return 0.5 * (lo + hi)
		}

		var next float64
		if iter%4 == 3 {
			next = 0.5 * (lo + hi)
		} else {
			df := c.Derivative(u).Y
			if df != 0 {
				next = u - fu/df
			}
			if !(next > lo && next < hi) {
				next = 0.5 * (lo + hi)
			}
		}
		u = next
	}
	return 0.5 * (lo + hi)
}
