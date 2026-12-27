package cad

import (
	"math"
	"testing"
)

func TestConicPatternMoments(t *testing.T) {
	// Verify the closed forms independently by vertical strips. The change
	// y = h(1-t²) removes the square-root endpoint in the reference integral.
	for _, w := range []float64{.0102, .25, math.Sqrt(.5), .894, .999999999, 1, 1.00001, 1.155, 2.3, 98.5} {
		h, lambda := w/(1+w), (w-1)/(w+1)
		f, g, k := quadraticFactors(w)
		for n, got := range []float64{f, g, k} {
			const count = 4096
			var want float64
			for i := 0; i <= count; i++ {
				t := float64(i) / count
				v := 2 * h * t * t * math.Sqrt(1-lambda*(1-t*t))
				for range n {
					v *= h * (1 - t*t)
				}
				if i != 0 && i != count {
					v *= float64(2 + 2*(i%2))
				}
				want += v / (3 * count)
			}
			if math.Abs(got-want) > 1e-12 {
				t.Fatalf("w %.9g moment %d: %.14g want %.14g", w, n, got, want)
			}
		}
	}
}

func TestConicPatternAnchors(t *testing.T) {
	const rx, ry = 12., 8.
	const x0, y0 = 40., 15.
	a, b := V2(x0-rx, y0), V2(x0+rx, y0)
	c := V2(x0, y0)
	q1, q2 := V2(x0+rx, y0), V2(x0, y0+rx)
	const focal = rx * rx / (4 * ry)
	w := math.Sqrt(.5)
	quarterArea := (math.Pi/4 - .5) * rx * rx
	// A quadrant minus its right triangle, before the common translation.
	qmean := rx * rx * rx / (6 * quarterArea)
	qsecond := math.Pow(rx, 4) * (math.Pi/16 - 1./12) / quarterArea
	qcross := math.Pow(rx, 4) / (12 * quarterArea)
	for _, tc := range []struct {
		name             string
		s                *Sketch
		x, y, xx, yy, xy float64 // expectations in coordinates relative to (x0,y0)
	}{
		{"parabola", meridianSketch(&Entity{Kind: EntityParabola, Pts: []Vec2{V2(x0, y0-ry+focal), V2(x0, y0-ry), a, b}}, a, b), 0, -2 * ry / 5, rx * rx / 5, 8 * ry * ry / 35, 0},
		{"ellipse", meridianSketch(&Entity{Kind: EntityPartialEllipse, Pts: []Vec2{c}, Rx: rx, Ry: ry, EndAngle: math.Pi}, b, a), 0, 4 * ry / (3 * math.Pi), rx * rx / 4, ry * ry / 4, 0},
		{"quarter", meridianSketch(&Entity{Kind: EntityConic, Pts: []Vec2{q1, q2, V2(x0+rx, y0+rx)}, Rho: w / (1 + w)}, q1, q2), qmean, qmean, qsecond, qsecond, qcross},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x, y := tc.x+x0, tc.y+y0
			xx, yy := tc.xx+2*x0*tc.x+x0*x0, tc.yy+2*y0*tc.y+y0*y0
			xy := tc.xy + x0*tc.y + y0*tc.x + x0*y0
			f := &Feature{Kind: FeatExtrude, Depth: 13, Both: true, Depth2: 3}
			got, err := extrusionAnchor(f, tc.s, PlaneXY())
			if want := V3(x, y, 5); err != nil || got.Sub(want).Len() > 1e-9 {
				t.Fatalf("extruded %v, want %v: %v", got, want, err)
			}
			f = &Feature{Kind: FeatRevolve, Angle: 180, Axis: "x"}
			got, err = revolutionAnchor(f, tc.s)
			if want := V3(xy/y, 0, 2*yy/(math.Pi*y)); err != nil || got.Sub(want).Len() > 1e-9 {
				t.Fatalf("revolved X %v, want %v: %v", got, want, err)
			}
			f.Axis = "y"
			f.Reverse = true
			got, err = revolutionAnchor(f, tc.s)
			if want := V3(0, xy/x, 2*xx/(math.Pi*x)); err != nil || got.Sub(want).Len() > 1e-9 {
				t.Fatalf("revolved Y %v, want %v: %v", got, want, err)
			}
		})
	}
}
