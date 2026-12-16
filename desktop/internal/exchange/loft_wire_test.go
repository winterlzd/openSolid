package exchange

import (
	"bytes"
	"math"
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
