package exchange

import (
	"bytes"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Test the worker wire contract directly, independent of the high-level
// generator. This rational quadratic has an analytic quarter-cylinder area.
func TestRationalPatchWireFormat(t *testing.T) {
	requireOCCT(t)
	p := []float64{6, 1, 1, 0,
		2, 1, 3, 2,
		0, 0, 0, 1, 1, 1,
		0, 0, 1, 1,
	}
	for _, z := range []float64{0, 12} {
		p = append(p, 8, 0, z, 1, 8, 8, z, math.Sqrt(.5), 0, 8, z, 1)
	}
	plan := &cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 11, Values: p}}}
	for _, f := range []string{"step", "iges"} {
		var buf bytes.Buffer
		r, err := Evaluate(plan, f, &buf)
		if err != nil || r.Readback == nil || buf.Len() == 0 || r.MassProperties != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for _, m := range []cad.ExactMetrics{r.Model, *r.Readback} {
			if m.SurfaceFaces != 1 || m.Solids != 0 {
				t.Fatal(m)
			}
			assertRelNear(t, "quarter cylinder", m.SurfaceArea, 48*math.Pi, 1e-6)
		}
	}
	for _, bad := range []struct {
		index int
		value float64
	}{{1, 2}, {2, 2}, {4, 3}, {5, 1.5}, {6, 65}, {10, .1}, {11, -1}, {14, .3}, {21, 0}, {25, -1}} {
		q := append([]float64(nil), p...)
		q[bad.index] = bad.value
		plan.Steps[0].Values = q
		if _, err := InspectPart(plan, 0); err == nil {
			t.Errorf("invalid value at %d accepted", bad.index)
		}
	}
	for _, q := range [][]float64{p[:4], p[:9], p[:len(p)-1], append(p, 7)} {
		plan.Steps[0].Values = q
		if _, err := InspectPart(plan, 0); err == nil {
			t.Error("wrong patch length accepted")
		}
	}
}
