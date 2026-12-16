package exchange

import (
	"bytes"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Exercise the worker independently of the authoring-side curvature
// bounds. The source here is an exact 90-degree cylindrical NURBS.
func TestNormalWallWire(t *testing.T) {
	requireOCCT(t)
	p := []float64{0, 1, 0, 51 * math.Pi, 2, 1, 3, 2, 0, 0, 0, 1, 1, 1, 0, 0, 1, 1}
	for _, z := range []float64{0, 12} {
		p = append(p, 8, 0, z, 1, 8, 8, z, math.Sqrt(.5), 0, 8, z, 1)
	}
	plan := &cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 25, Values: p}}}
	for _, test := range []struct{ distance, mid, volume float64 }{{1, 0, 51 * math.Pi}, {-1, 0, 45 * math.Pi}, {1, 1, 48 * math.Pi}} {
		p[1], p[2], p[3] = test.distance, test.mid, test.volume
		for _, format := range []string{"step", "iges"} {
			var out bytes.Buffer
			result, err := Evaluate(plan, format, &out)
			if err != nil || result.Readback == nil || out.Len() == 0 {
				t.Fatalf("%v / %s: %v", test, format, err)
			}
			for _, m := range []cad.ExactMetrics{result.Model, *result.Readback} {
				if m.Solids != 1 || m.Shells != 1 || m.Faces != 6 || math.Abs(m.Volume-test.volume) > 2e-5 {
					t.Fatal(test, m)
				}
			}
		}
	}
	p[1], p[2], p[3] = 1, 0, 51*math.Pi
	for _, bad := range []struct {
		i int
		v float64
	}{{0, 2}, {1, 0}, {1, -8}, {1, -9}, {2, 2}, {3, 1}, {4, 3}, {20, -1}} {
		in := append([]float64(nil), p...)
		in[bad.i] = bad.v
		plan.Steps[0].Values = in
		if _, err := InspectPart(plan, 0); err == nil {
			t.Fatal("invalid normal wall accepted", bad)
		}
	}
	for _, bad := range [][]float64{p[:3], p[:len(p)-1], append(p, 42)} {
		plan.Steps[0].Values = bad
		if _, err := InspectPart(plan, 0); err == nil {
			t.Fatal("invalid normal wall data length", len(bad))
		}
	}
}

// The projected parameter rectangle has area 320, but the biquadratic
// crown z=10+36 u(1-u)v(1-v) has a different area. A vertical plane
// through the centre bisects this sheet even at an oblique angle.
func TestSplineAreaObliqueTrim(t *testing.T) {
	requireOCCT(t)
	p := []float64{6, 1, 1, 0, 2, 2, 3, 3, 0, 0, 0, 1, 1, 1, 0, 0, 0, 1, 1, 1}
	for _, y := range []float64{-8, 0, 8} {
		for _, x := range []float64{-10, 0, 10} {
			z := 10.
			if x == 0 && y == 0 {
				z = 19
			}
			p = append(p, x, y, z, 1)
		}
	}
	const area = 334.3079622709189
	for _, cut := range []int{0, 1, -1} {
		in := append([]float64(nil), p...)
		want, tol := area, 1e-8
		if cut != 0 {
			in[3] = 1
			in = append(in, 0, 0, 0, .8*float64(cut), .6*float64(cut), 0)
			want, tol = area/2, 2e-5
		}
		r, err := InspectPart(&cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 11, Values: in}}}, 0)
		if err != nil || r.Model.SurfaceFaces != 1 || math.Abs(r.Model.SurfaceArea-want) > tol {
			t.Fatal(cut, err, r.Model, want)
		}
	}
}

// The surface and its offsets have internal knots at different U and
// V parameters. A single global area rule previously lost 4.76 mm².
// Reference areas use 32x32 Gauss-Legendre samples on *each* knot cell.
func TestOffsetAreaInternalKnots(t *testing.T) {
	requireOCCT(t)
	p := []float64{0, 1.2, 1, 2880.7203215796535, 3, 3, 5, 5,
		0, 0, 0, 0, .42, 1, 1, 1, 1, 0, 0, 0, 0, .58, 1, 1, 1, 1}
	z := [5][5]float64{{-5, 0, 5, 9, 6}, {3, 9, 14, 11, 0}, {9, 12, 0, -9, -7}, {10, 0, -4, -10, 1}, {7, -5, -9, 0, 10}}
	for j, row := range z {
		for i, h := range row {
			p = append(p, float64(13*(i-2)+2*(j-2)), float64(10*(j-2)), h, float64(100+6*((i*2+j*3)%5-2))/100)
		}
	}
	r, err := InspectPart(&cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 25, Values: p}}}, 1000)
	if err != nil || r.Model.Faces != 6 || math.Abs(r.Model.Area-5049.864867753664) > 1e-5 || math.Abs(r.Model.Volume-p[3]) > 1e-5 {
		t.Fatal(err, r.Model)
	}

	// Independent integration through the thickness of the source
	// normal bundle. The OCCT side uses boundary flux instead.
	m := r.MassProperties
	if m == nil || m.CenterOfMass.Dist(cad.V3(.07396167675736831, .16058128332676808, 2.248222691050139)) > 1e-5 ||
		math.Abs(m.Mass-p[3]*1e-6) > 1e-9 {
		t.Fatal(m)
	}
	a := m.InertiaCOM
	want := [...]float64{443470.99527651205, 734848.3082044369, 1069317.1664461605, -86155.42477013824, 74704.9429221197, 69359.45182917551}
	for k, v := range [...]float64{a.Ixx, a.Iyy, a.Izz, a.Ixy, a.Ixz, a.Iyz} {
		if math.Abs(v-want[k]*1e-6) > 1e-6 {
			t.Fatalf("inertia component %d = %.12g, want %.12g", k, v, want[k]*1e-6)
		}
	}
}
