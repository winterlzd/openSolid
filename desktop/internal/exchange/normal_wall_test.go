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
