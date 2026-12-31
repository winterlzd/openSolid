package exchange

import (
	"bytes"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// At z+.4*y=5 the first pilot ends before z=4.55. Extending it through
// the entire stock would either close the cone or intersect the other
// walls. Both full ellipses must survive the actual inclined cut.
func TestNativeInclinedDraftBores(t *testing.T) {
	requireOCCT(t)
	plan := func(values []float64) *cad.ExactPlan {
		return &cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 14, ID: [16]byte{1}, Values: values}}}
	}
	for _, sign := range []float64{1, -1} {
		k := sign * .2
		want := inclinedLensVolume(k, 5, .4) - inclinedConeVolume(.95, -k, 3.8, .4) - inclinedConeVolume(1.2, -k, 5.48, .4)
		fraction, exponent := math.Frexp(want)
		n := 1 / math.Hypot(1, .4)
		p := []float64{17, 2, fraction, 0, float64(exponent), 2, 11 * sign, .2,
			0, 0, 0, 0, 0, 1, 1, 0, 0,
			0, 0, 5 * sign, 0, .4 * n, sign * n,
			-6, 0, -1, 0, 10, 6, 0, 1, 0, 10,
			0, 3, 1, 0, .95, 0, -1.2, 1, 0, 1.2}
		var out bytes.Buffer
		r, err := Evaluate(plan(p), "step", &out)
		b := r.Readback
		if err != nil || b == nil || b.Solids != 1 || b.Faces != 6 || b.Cylinders != 0 || b.Planes != 2 ||
			!bytes.Contains(out.Bytes(), []byte("ELLIPSE")) {
			t.Fatalf("sign %g, clipped pilots: %+v %v", sign, b, err)
		}
		assertRelNear(t, "tilted lens with two pilots", b.Volume, want, 1e-7)
		checkSTEPConics(t, out.Bytes(), 4)
		reject := func(reason string, holes ...float64) {
			t.Helper()
			q := append(slices.Clone(p[:33]), holes...)
			q[5] = float64(len(holes) / 5)
			if _, err := Evaluate(plan(q), "", nil); err == nil || !strings.Contains(err.Error(), reason) {
				t.Fatalf("missing %q for %v: %v", reason, holes, err)
			}
		}
		if k > 0 {
			reject("半径无效", 0, 3, 1, 0, .76) // apex on the target plane
		} else {
			// At forward depth five, y=0 is on the tilted cap. The
			// outward-moving holes touch one another or the outer wall.
			reject("圆孔重叠或相切", -1.3, 0, 1, 0, .3, 1.3, 0, 1, 0, .3)
			reject("圆孔与外壁相交或相切", 1.5, 0, 1, 0, .5)
		}
	}
}
