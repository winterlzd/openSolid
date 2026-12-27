package exchange

import (
	"bytes"
	"math"
	"os"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// A cubic radius law times four exact rational quarter circles. The
// radius at z=12*t is 6+9*t*(1-t), so the integrated volume is 680.4π.
func TestClosedSplineShellWireFormat(t *testing.T) {
	requireOCCT(t)
	p := []float64{6, 4, 2, 0}
	for _, d := range [][2]float64{{1, 0}, {0, 1}, {-1, 0}, {0, -1}} {
		p = append(p, 2, 3, 3, 4, 0, 0, 0, 1, 1, 1, 0, 0, 0, 0, 1, 1, 1, 1)
		for i, r := range []float64{6, 9, 9, 6} {
			x, y, z := r*d[0], r*d[1], 4*float64(i)
			p = append(p, x, y, z, 1, x-y, x+y, z, math.Sqrt(.5), -y, x, z, 1)
		}
	}
	plan := &cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 14, Values: p}}}
	for _, format := range []string{"step", "iges"} {
		var buf bytes.Buffer
		r, err := Evaluate(plan, format, &buf)
		if err != nil || r.Readback == nil || buf.Len() == 0 || r.MassProperties == nil {
			t.Fatalf("%s: %v", format, err)
		}
		for _, s := range []cad.ExactMetrics{r.Model, *r.Readback} {
			if s.Solids != 1 || s.Shells != 1 || s.Faces != 6 || s.Planes != 2 || s.SurfaceFaces != 0 {
				t.Fatal(s)
			}
			assertRelNear(t, "cubic loft", s.Volume, 680.4*math.Pi, 1e-6)
		}
	}
	for _, bad := range []struct {
		index int
		value float64
	}{
		{1, 4.2}, {1, 3}, {2, 1}, {3, -1}, {3, 2}, {25, -1},
		{28, .02}, // nonplanar first end, corners still joined
	} {
		q := append([]float64(nil), p...)
		q[bad.index] = bad.value
		plan.Steps[0].Values = q
		if _, err := InspectPart(plan, 0); err == nil {
			t.Errorf("invalid input at %d accepted", bad.index)
		}
	}
}

// The four walls of a translated cylinder are ruled rational patches.
// Each quarter has 6 arcs with deliberately different parameter speeds.
// Scaling all of the top weights changes the axial parameterization but
// none of the physical dimensions. Exercise both affine and non-affine
// rulings, and verify the terms of the integral independent of STEP.
func TestRuledRationalPatchMoments(t *testing.T) {
	requireOCCT(t)
	const radius, height, n = 8., 12., 6
	for _, scale := range []float64{1, 1.7} {
		p := []float64{6, 4, 2, 0}
		for q := 0; q < 4; q++ {
			p = append(p, 2, 1, 2*n+1, 2, 0, 0, 0)
			for i := 1; i < n; i++ {
				k := float64(i*i) / (n * n)
				p = append(p, k, k)
			}
			p = append(p, 1, 1, 1, 0, 0, 1, 1)
			for j, w := range []float64{1, scale} {
				for i := 0; i <= 2*n; i++ {
					angle := float64(q)*math.Pi/2 + float64(i)*math.Pi/(4*n)
					weight := 1.
					if i%2 != 0 {
						weight = math.Cos(math.Pi / (4 * n))
					}
					p = append(p, 142+radius*math.Cos(angle)/weight, -37+radius*math.Sin(angle)/weight,
						5+height*float64(j), w*weight)
				}
			}
		}
		plan := &cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 14, Values: p}}}
		r, err := InspectPart(plan, 7850)
		if err != nil || r.Model.Solids != 1 || r.Model.Faces != 6 || r.MassProperties == nil {
			t.Fatalf("weight scale %g: %+v, %v", scale, r, err)
		}
		m := r.MassProperties
		assertRelNear(t, "volume", r.Model.Volume, math.Pi*radius*radius*height, 1e-7)
		assertRelNear(t, "area", r.Model.Area, 2*math.Pi*radius*(radius+height), 1e-7)
		if m.CenterOfMass.Dist(cad.V3(142, -37, 11)) > 1e-6 {
			t.Fatal(m.CenterOfMass)
		}
		assertRelNear(t, "Ixx", m.InertiaCOM.Ixx, m.Mass*(radius*radius/4+height*height/12), 1e-7)
		assertRelNear(t, "Iyy", m.InertiaCOM.Iyy, m.InertiaCOM.Ixx, 1e-7)
		assertRelNear(t, "Izz", m.InertiaCOM.Izz, m.Mass*radius*radius/2, 1e-7)
		if math.Abs(m.InertiaCOM.Ixy)+math.Abs(m.InertiaCOM.Ixz)+math.Abs(m.InertiaCOM.Iyz) > 1e-7 {
			t.Fatal(m.InertiaCOM)
		}
	}
}

// The side of this 8 × 12 mm (radius × height) cylinder has a piecewise
// linear pcurve on the top rim. Its final angle stops 0.001 rad short of
// the common seam vertex, within that vertex's 0.00801 mm tolerance.
// Both the 3D rim and supporting surface are complete and exact.
func TestRuledTolerantCylinderSeam(t *testing.T) {
	requireOCCT(t)
	brep, err := os.ReadFile("testdata/tolerant-rim.brep")
	if err != nil {
		t.Fatal(err)
	}
	r, err := InspectPart(&cad.ExactPlan{BRep: brep}, 7850)
	if err != nil || r.Model.Solids != 1 || r.Model.Faces != 3 || r.MassProperties == nil {
		t.Fatalf("cylinder with a tolerant rim: %+v, %v", r, err)
	}
	m := r.MassProperties
	const radius, height = 8., 12.
	assertRelNear(t, "volume", r.Model.Volume, math.Pi*radius*radius*height, 1e-7)
	assertRelNear(t, "area", r.Model.Area, 2*math.Pi*radius*(radius+height), 1e-7)
	if m.CenterOfMass.Dist(cad.V3(0, 0, height/2)) > 1e-6 {
		t.Fatal(m.CenterOfMass)
	}
	assertRelNear(t, "Ixx", m.InertiaCOM.Ixx, m.Mass*(radius*radius/4+height*height/12), 1e-7)
	assertRelNear(t, "Iyy", m.InertiaCOM.Iyy, m.InertiaCOM.Ixx, 1e-7)
	assertRelNear(t, "Izz", m.InertiaCOM.Izz, m.Mass*radius*radius/2, 1e-7)
}

// A spherical band from -45 to 45 degrees, closed by two disks.
// Both directions are rational quadratics. Reverse the knot order
// between U and V to check both signs of the boundary integral.
func TestTrimmedBandMoments(t *testing.T) {
	requireOCCT(t)
	const radius, n = 10., 5
	a := radius / math.Sqrt2
	want := 2 * math.Pi * a * (radius*radius - a*a/3)
	for _, transpose := range []bool{false, true} {
		p := []float64{6, 4, 2, 0}
		long := []float64{0, 0, 0}
		for i := 1; i < n; i++ {
			k := float64(i*i) / (n * n)
			long = append(long, k, k)
		}
		long = append(long, 1, 1, 1)
		short := []float64{0, 0, 0, 1, 1, 1}
		for q := 0; q < 4; q++ {
			u, v := long, short
			if transpose {
				u, v = v, u
			}
			p = append(p, 2, 2, float64(len(u)-3), float64(len(v)-3))
			p = append(p, u...)
			p = append(p, v...)
			for j := 0; j < len(v)-3; j++ {
				for i := 0; i < len(u)-3; i++ {
					row, col := j, i
					if transpose {
						row, col = i, j
					}
					z := a * float64(row-1)
					r, w := a, 1.
					if row == 1 {
						r, w = 2*a, math.Sqrt(.5)
					}
					angle := float64(q)*math.Pi/2 + float64(col)*math.Pi/(4*n)
					if col%2 != 0 {
						k := math.Cos(math.Pi / (4 * n))
						w *= k
						r /= k
					}
					p = append(p, 143+r*math.Cos(angle), -53+r*math.Sin(angle), 17+z, w)
				}
			}
		}
		plan := &cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 14, Values: p}}}
		result, err := InspectPart(plan, 7850)
		if err != nil || result.Model.Solids != 1 || result.Model.Faces != 6 || result.MassProperties == nil {
			t.Fatalf("transpose %v: %v", transpose, err)
		}
		assertRelNear(t, "band volume", result.Model.Volume, want, 1e-7)
		assertRelNear(t, "band area", result.Model.Area, 4*math.Pi*radius*a+2*math.Pi*a*a, 1e-7)
		m := result.MassProperties
		if m.CenterOfMass.Dist(cad.V3(143, -53, 17)) > 1e-6 {
			t.Fatal(m.CenterOfMass)
		}
		r2, a2 := radius*radius, a*a
		izz := m.Mass * math.Pi * a * (r2*r2 - 2*r2*a2/3 + a2*a2/5) / want
		ixx := izz/2 + m.Mass*2*math.Pi*a*a2*(r2/3-a2/5)/want
		assertRelNear(t, "band Ixx", m.InertiaCOM.Ixx, ixx, 1e-7)
		assertRelNear(t, "band Iyy", m.InertiaCOM.Iyy, ixx, 1e-7)
		assertRelNear(t, "band Izz", m.InertiaCOM.Izz, izz, 1e-7)
		if math.Abs(m.InertiaCOM.Ixy)+math.Abs(m.InertiaCOM.Ixz)+math.Abs(m.InertiaCOM.Iyz) > 1e-7 {
			t.Fatal(m.InertiaCOM)
		}
	}
}
