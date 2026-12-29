package exchange

import (
	"bytes"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Intersection of n equal disks with centres evenly distributed at
// distance offset. Each wedge consists of an isosceles triangle and
// one circular segment. Rationalize the corner radius near r=offset.
func regularDraftArea(n int, offset, r float64) float64 {
	s, c := math.Sincos(math.Pi / float64(n))
	d := offset * s
	p := (r - offset) * (r + offset) / (math.Sqrt((r-d)*(r+d)) + offset*c)
	b := math.Atan2(p*s, offset+p*c)
	return float64(n) * (p*p*s*c + r*r*(b-math.Sin(b)*math.Cos(b)))
}

func TestNativeConvexDraftMany(t *testing.T) {
	requireOCCT(t)
	plan := func(values []float64) *cad.ExactPlan {
		return &cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 14, ID: [16]byte{1}, Values: values}}}
	}
	for _, n := range []int{16, 17} {
		// The odd case leaves only .001 mm radial clearance at z=1.
		const count = 256
		offset := 5.
		if n == 17 {
			offset = 9.899
		}
		want := 0.
		for i := 0; i <= count; i++ {
			weight := float64(2 + 2*(i%2))
			if i == 0 || i == count {
				weight = 1
			}
			want += weight * regularDraftArea(n, offset, 10-.1*float64(i)/count)
		}
		want = want/(3*count) + 2*regularDraftArea(n, offset, 10)
		fraction, exponent := math.Frexp(want)
		p := []float64{16, float64(n), fraction, 0, float64(exponent), 0, 1, -.1,
			0, 0, 0, 0, 0, 1, 1, 0, 0, 2, 0}
		for i := 0; i < n; i++ {
			y, x := math.Sincos(.31 + 2*math.Pi*float64(i)/float64(n))
			p = append(p, offset*x, offset*y, x, y, 10)
		}
		var out bytes.Buffer
		r, err := Evaluate(plan(p), "step", &out)
		b := r.Readback
		if err != nil || b == nil || b.Solids != 1 || b.Faces != uint32(2+2*n) || b.Planes != 2 || b.Cylinders != uint32(n) {
			t.Fatalf("%d supports, STEP readback: %+v %v", n, b, err)
		}
		assertRelNear(t, "regular disk intersection", b.Volume, want, 1e-7)
		if n == 16 {
			// Translate both disks of the first pair. Every initial
			// intersection exists but the second layer is empty.
			bad := slices.Clone(p)
			bad[19] += 80
			bad[19+5*(n/2)] += 80
			if _, err := Evaluate(plan(bad), "", nil); err == nil || !strings.Contains(err.Error(), "支撑面交集无效") {
				t.Fatalf("missing empty-intersection diagnostic: %v", err)
			}
		}
	}
}
