package exchange

import (
	"bytes"
	"math"
	"slices"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Integrate an equal-radius lens along the outward height of one side.
// Zero draft on the primary side is a genuine cylindrical prism.
func lensBandVolume(slope, height float64) float64 {
	if slope == 0 {
		return 2 * (100*math.Acos(.6) - 48) * height
	}
	return lensVolume(10, 6, slope, height)
}

func TestNativeSplitDraftProtocol(t *testing.T) {
	requireOCCT(t)
	evaluate := func(values []float64) (Report, error) {
		plan := &cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 14, ID: [16]byte{1}, Values: values}}}
		var out bytes.Buffer
		return Evaluate(plan, "step", &out)
	}
	var valid []float64
	for _, lower := range []float64{0, .1, -.1} {
		want := lensBandVolume(.2, 5) + lensBandVolume(-lower, 3)
		fraction, exponent := math.Frexp(want)
		valid = []float64{16, 2, fraction, 0, float64(exponent), 0, 5, .2,
			0, 0, 0, 0, 0, 1, 1, 0, 0, // neutral plane, normal, X
			3, lower, // lower height and signed dr/dz
			-6, 0, -1, 0, 10, 6, 0, 1, 0, 10,
		}
		r, err := evaluate(valid)
		cylinders := uint32(0)
		if lower == 0 {
			cylinders = 2
		}
		b := r.Readback
		if err != nil || b == nil || b.Solids != 1 || b.Faces != 6 || b.Planes != 2 || b.Cylinders != cylinders {
			t.Fatalf("lower dr/dz=%g split lens STEP: %+v %v", lower, b, err)
		}
		assertRelNear(t, "split lens STEP", b.Volume, want, 1e-6)
	}
	for index, bad := range map[int]float64{
		1: 2.5, 2: valid[2] * .9, 3: 3, 4: 103, 5: -1, 6: 0, 7: 1, 11: .1, 15: 1,
		17: -3, 18: .2, 21: 0, 23: -1, 24: -6, 28: 0,
	} {
		p := slices.Clone(valid)
		p[index] = bad
		if _, err := evaluate(p); err == nil {
			t.Errorf("accepted invalid split draft parameter %d", index)
		}
	}
	for _, length := range []int{17, 18, len(valid) - 1} {
		if _, err := evaluate(valid[:length]); err == nil {
			t.Errorf("accepted truncated split draft of length %d", length)
		}
	}
}
