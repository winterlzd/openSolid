package cad

import (
	"math"
	"testing"
)

var allControlGlyphKinds = []string{
	"straightness",
	"flatness",
	"circularity",
	"cylindricity",
	"lineProfile",
	"surfaceProfile",
	"angularity",
	"perpendicularity",
	"parallelism",
	"position",
	"concentricity",
	"symmetry",
	"runout",
	"totalRunout",
	"diameter",
	"M",
	"L",
}

func TestControlGlyphUnknown(t *testing.T) {
	unknowns := []string{"", "unknown", "Straightness", "m", "l", "radius", "flat"}
	for _, kind := range unknowns {
		if got := controlGlyph(kind); got != nil {
			t.Errorf("controlGlyph(%q) = %v, want nil", kind, got)
		}
	}
}

func TestControlGlyphBoundsAndNonDegeneracy(t *testing.T) {
	const (
		maxCoord  = 0.5
		maxMargin = 0.45
		minSegLen = 1e-4
		minTotLen = 0.5
	)

	for _, kind := range allControlGlyphKinds {
		t.Run(kind, func(t *testing.T) {
			polys := controlGlyph(kind)
			if len(polys) == 0 {
				t.Fatalf("controlGlyph(%q) returned empty polylines", kind)
			}

			totalLen := 0.0
			minX, minY := math.Inf(1), math.Inf(1)
			maxX, maxY := math.Inf(-1), math.Inf(-1)

			for pi, poly := range polys {
				if len(poly) < 2 {
					t.Fatalf("polyline %d has %d points, want >= 2", pi, len(poly))
				}
				for vi, p := range poly {
					if math.IsNaN(p.X) || math.IsInf(p.X, 0) || math.IsNaN(p.Y) || math.IsInf(p.Y, 0) {
						t.Fatalf("polyline %d vertex %d is non-finite: %+v", pi, vi, p)
					}
					if math.Abs(p.X) > maxCoord || math.Abs(p.Y) > maxCoord {
						t.Errorf("polyline %d vertex %d out of [-0.5, 0.5]: %+v", pi, vi, p)
					}
					if math.Abs(p.X) > maxMargin || math.Abs(p.Y) > maxMargin {
						t.Errorf("polyline %d vertex %d exceeds inner margin %.2f: %+v", pi, vi, maxMargin, p)
					}
					if p.X < minX {
						minX = p.X
					}
					if p.X > maxX {
						maxX = p.X
					}
					if p.Y < minY {
						minY = p.Y
					}
					if p.Y > maxY {
						maxY = p.Y
					}
					if vi > 0 {
						segLen := poly[vi-1].Dist(p)
						if segLen < minSegLen {
							t.Errorf("polyline %d segment %d->%d is degenerate (len=%g)", pi, vi-1, vi, segLen)
						}
						totalLen += segLen
					}
				}
			}

			if totalLen < minTotLen {
				t.Errorf("total stroke length = %g, want >= %g", totalLen, minTotLen)
			}
			cx := 0.5 * (minX + maxX)
			cy := 0.5 * (minY + maxY)
			if math.Abs(cx) > 0.08 || math.Abs(cy) > 0.08 {
				t.Errorf("glyph bounding box center (%g, %g) is off-center", cx, cy)
			}
		})
	}
}

func isClosedLoop(poly []Vec2) bool {
	return len(poly) >= 4 && poly[0] == poly[len(poly)-1]
}

func assertCirclePoly(t *testing.T, poly []Vec2, center Vec2, tol float64) float64 {
	t.Helper()
	if !isClosedLoop(poly) {
		t.Fatalf("expected closed circle loop repeating first point, got len=%d first=%+v last=%+v", len(poly), poly[0], poly[len(poly)-1])
	}
	if len(poly) < 17 {
		t.Fatalf("expected smooth circle polyline (>=17 pts), got %d", len(poly))
	}
	r := poly[0].Dist(center)
	if r <= 0 {
		t.Fatalf("expected positive radius, got %g", r)
	}
	for i, p := range poly {
		if d := math.Abs(p.Dist(center) - r); d > tol {
			t.Fatalf("vertex %d dist=%g differs from radius %g by %g", i, p.Dist(center), r, d)
		}
	}
	return r
}

func TestControlGlyphRepresentativeGeometry(t *testing.T) {
	t.Run("straightness", func(t *testing.T) {
		polys := controlGlyph("straightness")
		if len(polys) != 1 || len(polys[0]) != 2 {
			t.Fatalf("want 1 segment, got %d polylines", len(polys))
		}
		if polys[0][0].Y != 0 || polys[0][1].Y != 0 {
			t.Errorf("straightness should lie on y=0, got %+v", polys[0])
		}
		if polys[0][0].X >= 0 || polys[0][1].X <= 0 {
			t.Errorf("straightness should span across x=0, got %+v", polys[0])
		}
	})

	t.Run("flatness", func(t *testing.T) {
		polys := controlGlyph("flatness")
		if len(polys) != 1 || len(polys[0]) != 5 || !isClosedLoop(polys[0]) {
			t.Fatalf("want 1 closed 4-sided loop (5 pts), got %v", polys)
		}
		p := polys[0]
		if math.Abs(p[0].Y-p[1].Y) > 1e-9 || math.Abs(p[2].Y-p[3].Y) > 1e-9 {
			t.Errorf("flatness top/bottom edges must be horizontal: %+v", p)
		}
		side1 := p[2].Sub(p[1])
		side2 := p[3].Sub(p[0])
		if side1.Dist(side2) > 1e-9 {
			t.Errorf("flatness opposite slanted edges must be parallel and equal: %+v vs %+v", side1, side2)
		}
	})

	t.Run("circularity", func(t *testing.T) {
		polys := controlGlyph("circularity")
		if len(polys) != 1 {
			t.Fatalf("want 1 polyline, got %d", len(polys))
		}
		assertCirclePoly(t, polys[0], V2(0, 0), 1e-9)
	})

	t.Run("cylindricity", func(t *testing.T) {
		polys := controlGlyph("cylindricity")
		if len(polys) != 3 {
			t.Fatalf("want 3 polylines (circle + 2 slanted lines), got %d", len(polys))
		}
		r := assertCirclePoly(t, polys[0], V2(0, 0), 1e-9)
		d1 := polys[1][1].Sub(polys[1][0]).Unit()
		d2 := polys[2][1].Sub(polys[2][0]).Unit()
		if d1.Dist(d2) > 1e-9 {
			t.Errorf("flanking lines should be parallel: %+v vs %+v", d1, d2)
		}
		// Both lines must sit outside the circle on opposite sides.
		n := d1.Perp()
		off1 := polys[1][0].Dot(n)
		off2 := polys[2][0].Dot(n)
		if off1*off2 >= 0 {
			t.Errorf("flanking lines should be on opposite sides of center: offsets %g, %g", off1, off2)
		}
		if math.Abs(off1) <= r || math.Abs(off2) <= r {
			t.Errorf("flanking lines should clear circle radius %g: offsets %g, %g", r, off1, off2)
		}
	})

	t.Run("lineProfile_vs_surfaceProfile", func(t *testing.T) {
		lp := controlGlyph("lineProfile")
		sp := controlGlyph("surfaceProfile")
		if len(lp) != 1 || len(sp) != 1 {
			t.Fatalf("want 1 polyline each, got %d and %d", len(lp), len(sp))
		}
		if isClosedLoop(lp[0]) {
			t.Errorf("lineProfile should be open")
		}
		if !isClosedLoop(sp[0]) {
			t.Errorf("surfaceProfile should be closed")
		}
		if len(sp[0]) != len(lp[0])+1 {
			t.Errorf("surfaceProfile should close lineProfile with one base segment: len %d vs %d", len(sp[0]), len(lp[0]))
		}
	})

	t.Run("angularity", func(t *testing.T) {
		polys := controlGlyph("angularity")
		if len(polys) != 1 || len(polys[0]) != 3 || isClosedLoop(polys[0]) {
			t.Fatalf("want 1 open 3-point polyline, got %v", polys)
		}
		top, apex, right := polys[0][0], polys[0][1], polys[0][2]
		if math.Abs(apex.Y-right.Y) > 1e-9 || right.X <= apex.X {
			t.Errorf("angularity base leg should be horizontal to the right: %+v -> %+v", apex, right)
		}
		if top.Y <= apex.Y || top.X <= apex.X {
			t.Errorf("angularity slanted leg should rise to upper-right: %+v -> %+v", apex, top)
		}
	})

	t.Run("perpendicularity", func(t *testing.T) {
		polys := controlGlyph("perpendicularity")
		if len(polys) != 2 {
			t.Fatalf("want 2 polylines (base + vertical stem), got %d", len(polys))
		}
		base, stem := polys[0], polys[1]
		if math.Abs(base[0].Y-base[1].Y) > 1e-9 {
			t.Errorf("perpendicularity base should be horizontal: %+v", base)
		}
		if math.Abs(stem[0].X) > 1e-9 || math.Abs(stem[1].X) > 1e-9 || stem[1].Y <= stem[0].Y {
			t.Errorf("perpendicularity stem should rise vertically at x=0: %+v", stem)
		}
		if math.Abs(stem[0].Y-base[0].Y) > 1e-9 {
			t.Errorf("perpendicularity stem foot %g should meet base %g", stem[0].Y, base[0].Y)
		}
	})

	t.Run("parallelism", func(t *testing.T) {
		polys := controlGlyph("parallelism")
		if len(polys) != 2 {
			t.Fatalf("want 2 parallel segments, got %d", len(polys))
		}
		d1 := polys[0][1].Sub(polys[0][0]).Unit()
		d2 := polys[1][1].Sub(polys[1][0]).Unit()
		if d1.Dist(d2) > 1e-9 {
			t.Errorf("parallelism segments should share direction: %+v vs %+v", d1, d2)
		}
		sep := math.Abs(polys[1][0].Sub(polys[0][0]).Dot(d1.Perp()))
		if sep < 0.15 {
			t.Errorf("parallelism perpendicular separation %g is too small", sep)
		}
	})

	t.Run("concentricity", func(t *testing.T) {
		polys := controlGlyph("concentricity")
		if len(polys) != 2 {
			t.Fatalf("want 2 concentric circles, got %d polylines", len(polys))
		}
		rOuter := assertCirclePoly(t, polys[0], V2(0, 0), 1e-9)
		rInner := assertCirclePoly(t, polys[1], V2(0, 0), 1e-9)
		if !(rOuter > rInner*1.4 && rInner > 0.08) {
			t.Errorf("expected well-separated concentric radii, got outer=%g inner=%g", rOuter, rInner)
		}
	})

	t.Run("position", func(t *testing.T) {
		polys := controlGlyph("position")
		if len(polys) != 3 {
			t.Fatalf("want circle + 2 crosshair lines, got %d", len(polys))
		}
		r := assertCirclePoly(t, polys[0], V2(0, 0), 1e-9)
		if polys[1][0].Y != 0 || polys[1][1].Y != 0 || polys[1][1].X <= r {
			t.Errorf("horizontal crosshair should extend beyond circle radius %g: %+v", r, polys[1])
		}
		if polys[2][0].X != 0 || polys[2][1].X != 0 || polys[2][1].Y <= r {
			t.Errorf("vertical crosshair should extend beyond circle radius %g: %+v", r, polys[2])
		}
	})

	t.Run("symmetry", func(t *testing.T) {
		polys := controlGlyph("symmetry")
		if len(polys) != 3 {
			t.Fatalf("want 3 horizontal lines, got %d", len(polys))
		}
		topLen := polys[0][0].Dist(polys[0][1])
		midLen := polys[1][0].Dist(polys[1][1])
		botLen := polys[2][0].Dist(polys[2][1])
		if !(midLen > topLen && math.Abs(topLen-botLen) < 1e-9) {
			t.Errorf("symmetry middle line (%g) should exceed equal top (%g) and bottom (%g) lines", midLen, topLen, botLen)
		}
	})

	t.Run("runout_and_totalRunout", func(t *testing.T) {
		r := controlGlyph("runout")
		tr := controlGlyph("totalRunout")
		if len(r) != 2 {
			t.Fatalf("runout want 2 polylines (shaft + arrowhead), got %d", len(r))
		}
		if r[0][1].Y <= r[0][0].Y || r[0][1].X <= r[0][0].X {
			t.Errorf("runout shaft should point upward-right: %+v", r[0])
		}
		if r[1][1] != r[0][1] {
			t.Errorf("runout arrowhead tip %+v should meet shaft tip %+v", r[1][1], r[0][1])
		}
		if len(tr) != 5 {
			t.Fatalf("totalRunout want 5 polylines (base + 2 shafts + 2 arrowheads), got %d", len(tr))
		}
		if tr[3][1] != tr[1][1] || tr[4][1] != tr[2][1] {
			t.Errorf("totalRunout arrowheads should meet shaft tips")
		}
	})

	t.Run("diameter", func(t *testing.T) {
		polys := controlGlyph("diameter")
		if len(polys) != 2 {
			t.Fatalf("want circle + slash, got %d", len(polys))
		}
		r := assertCirclePoly(t, polys[0], V2(0, 0), 1e-9)
		if polys[1][0].Len() <= r || polys[1][1].Len() <= r {
			t.Errorf("diameter slash endpoints should extend outside circle radius %g: %+v", r, polys[1])
		}
	})

	t.Run("M_and_L", func(t *testing.T) {
		for _, tc := range []struct {
			kind     string
			innerPts int
		}{
			{"M", 5},
			{"L", 3},
		} {
			polys := controlGlyph(tc.kind)
			if len(polys) != 2 {
				t.Fatalf("%s: want enclosing circle + letter polyline, got %d", tc.kind, len(polys))
			}
			r := assertCirclePoly(t, polys[0], V2(0, 0), 1e-9)
			inner := polys[1]
			if len(inner) != tc.innerPts {
				t.Errorf("%s: want %d inner points, got %d", tc.kind, tc.innerPts, len(inner))
			}
			if isClosedLoop(inner) {
				t.Errorf("%s: inner letter polyline should be open", tc.kind)
			}
			for i, p := range inner {
				if p.Len() >= r-0.05 {
					t.Errorf("%s: inner vertex %d (%+v) too close to enclosing circle radius %g", tc.kind, i, p, r)
				}
			}
		}
	})
}

func sampleGlyphPoints(polys [][]Vec2, step float64) []Vec2 {
	var out []Vec2
	for _, poly := range polys {
		for i := 0; i < len(poly)-1; i++ {
			a, b := poly[i], poly[i+1]
			segLen := a.Dist(b)
			n := int(math.Ceil(segLen / step))
			if n < 1 {
				n = 1
			}
			for k := 0; k <= n; k++ {
				t := float64(k) / float64(n)
				out = append(out, V2(a.X+(b.X-a.X)*t, a.Y+(b.Y-a.Y)*t))
			}
		}
	}
	return out
}

func hausdorffDist(a, b []Vec2) float64 {
	directed := func(u, v []Vec2) float64 {
		worst := 0.0
		for _, p := range u {
			best := math.Inf(1)
			for _, q := range v {
				if d := p.Dist(q); d < best {
					best = d
				}
			}
			if best > worst {
				worst = best
			}
		}
		return worst
	}
	return math.Max(directed(a, b), directed(b, a))
}

func TestControlGlyphMutualDistinguishability(t *testing.T) {
	samples := make([][]Vec2, len(allControlGlyphKinds))
	for i, kind := range allControlGlyphKinds {
		samples[i] = sampleGlyphPoints(controlGlyph(kind), 0.04)
	}
	const minHausdorff = 0.08
	for i := 0; i < len(allControlGlyphKinds); i++ {
		for j := i + 1; j < len(allControlGlyphKinds); j++ {
			d := hausdorffDist(samples[i], samples[j])
			if d < minHausdorff {
				t.Errorf("glyphs %q and %q are too similar (Hausdorff distance = %g < %g)",
					allControlGlyphKinds[i], allControlGlyphKinds[j], d, minHausdorff)
			}
		}
	}
}

func TestControlGlyphImmutability(t *testing.T) {
	for _, kind := range allControlGlyphKinds {
		orig := controlGlyph(kind)
		snapshot := make([][]Vec2, len(orig))
		for i, poly := range orig {
			snapshot[i] = append([]Vec2(nil), poly...)
		}

		// Mutate vertices, inner slices, and outer slice aggressively.
		for i := range orig {
			for j := range orig[i] {
				orig[i][j] = V2(999, -999)
			}
			orig[i] = nil
		}
		orig = nil

		again := controlGlyph(kind)
		if len(again) != len(snapshot) {
			t.Fatalf("%s: polyline count changed after mutation: got %d, want %d", kind, len(again), len(snapshot))
		}
		for i := range snapshot {
			if len(again[i]) != len(snapshot[i]) {
				t.Fatalf("%s: polyline %d length changed after mutation", kind, i)
			}
			for j := range snapshot[i] {
				if again[i][j] != snapshot[i][j] {
					t.Fatalf("%s: polyline %d vertex %d changed after mutation: got %+v, want %+v",
						kind, i, j, again[i][j], snapshot[i][j])
				}
			}
		}
	}
}
