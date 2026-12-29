package exchange

import (
	"bytes"
	"math"
	"slices"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Exercise the worker protocol independently of sketch recognition. A
// symmetric lens is exactly two circular segments at every height.
func TestNativeConvexDraftProtocol(t *testing.T) {
	requireOCCT(t)
	const h, slope = 5., .2
	want := 2 * arcDraftVolume(10, -6, slope, 0, h)
	fraction, exponent := math.Frexp(want)
	valid := []float64{15, 2, fraction, 0, float64(exponent), 0, h, slope,
		0, 0, 0, 0, 0, 1, 1, 0, 0, // bottom, normal, X
		-6, 0, -1, 0, 10, 6, 0, 1, 0, 10,
	}
	evaluate := func(values []float64) (Report, error) {
		plan := &cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 14, ID: [16]byte{1}, Values: values}}}
		var out bytes.Buffer
		return Evaluate(plan, "step", &out)
	}
	report, err := evaluate(valid)
	if err != nil || report.Readback == nil || report.Readback.Solids != 1 || report.Readback.Faces != 4 || report.Readback.Planes != 2 {
		t.Fatalf("lens STEP: %+v %v", report.Readback, err)
	}
	assertRelNear(t, "lens volume", report.Readback.Volume, want, 1e-6)
	for index, bad := range map[int]float64{1: 3, 2: fraction * .75, 3: 3, 4: 120, 5: -1, 6: 0, 7: 0, 11: 1, 15: 1, 19: 0, 21: -1, 22: -6, 26: 0} {
		p := slices.Clone(valid)
		p[index] = bad
		if _, err := evaluate(p); err == nil {
			t.Errorf("accepted invalid multi-arc draft parameter %d", index)
		}
	}
}
