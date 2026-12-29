package exchange

import (
	"bytes"
	"math"
	"slices"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// At axial height z the lens width is 2*(sqrt(r²-y²)-6). Integrate
// only below the transverse chord y=(h-z)/g. This oracle is independent
// of the oblique sections in the planner.
func inclinedLensVolume(k, h, g float64) float64 {
	area := func(z float64) float64 {
		r := 10 + k*z
		y := math.Sqrt(r*r - 36)
		primitive := func(t float64) float64 {
			return t*math.Sqrt(r*r-t*t) + r*r*math.Asin(t/r) - 12*t
		}
		return primitive(min(y, max(-y, (h-z)/g))) - primitive(-y)
	}
	const count = 16384
	depth := h + 2*g*(10+math.Abs(k)*h)
	sum := area(0) + area(depth)
	for i := 1; i < count; i++ {
		sum += float64(2+2*(i%2)) * area(depth*float64(i)/count)
	}
	return sum * depth / (3 * count)
}

// Subtract two cones sharing an apex. The axial projection of the
// inclined end has semiaxes R/w and R/w² where w² = 1-(g*k)².
func inclinedConeVolume(r, k, h, g float64) float64 {
	w := math.Sqrt(1 - g*g*k*k)
	return math.Pi * (math.Pow((r+k*h)/w, 3) - r*r*r) / (3 * k)
}

func TestNativeInclinedDraftProtocol(t *testing.T) {
	requireOCCT(t)
	evaluate := func(values []float64) (Report, error) {
		plan := &cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 14, ID: [16]byte{1}, Values: values}}}
		var out bytes.Buffer
		return Evaluate(plan, "step", &out)
	}
	var valid []float64
	for _, sign := range []float64{1, -1} {
		k := sign * .1
		want := inclinedLensVolume(k, 5, .2) - inclinedConeVolume(1.4, -k, 5, .2)
		fraction, exponent := math.Frexp(want)
		n := 1 / math.Hypot(.2, 1)
		valid = []float64{17, 2, fraction, 0, float64(exponent), 1, 8 * sign, .1,
			0, 0, 0, 0, 0, 1, 1, 0, 0, // sketch plane, normal, X
			0, 0, 5 * sign, 0, .2 * n, sign * n,
			-6, 0, -1, 0, 10, 6, 0, 1, 0, 10,
			0, 0, 1, 0, 1.4,
		}
		r, err := evaluate(valid)
		b := r.Readback
		if err != nil || b == nil || b.Solids != 1 || b.Faces != 5 || b.Planes != 2 || b.Cylinders != 0 {
			t.Fatalf("inclined lens STEP sign %g: %+v %v", sign, b, err)
		}
		assertRelNear(t, "inclined lens STEP", b.Volume, want, 1e-6)
	}
	for index, bad := range map[int]float64{
		1: 2.5, 2: valid[2] * .9, 3: 3, 4: 103, 5: -1, 6: 8, 7: 1, 11: .1, 15: 1,
		19: -10, 21: 0, 22: -valid[22], 25: 0, 27: -1, 28: -6, 37: 0,
	} {
		p := slices.Clone(valid)
		p[index] = bad
		if _, err := evaluate(p); err == nil {
			t.Errorf("accepted invalid inclined draft parameter %d", index)
		}
	}
	for _, length := range []int{17, 22, len(valid) - 1} {
		if _, err := evaluate(valid[:length]); err == nil {
			t.Errorf("accepted truncated inclined draft of length %d", length)
		}
	}
}
