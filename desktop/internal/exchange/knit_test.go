package exchange

import (
	"math"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Test worker-side validation independently of the Go preview. Synthetic
// inputs are native planar rings, not triangulations or imported B-Rep IDs.
func TestExactKnitRejectsInvalidOpenShells(t *testing.T) {
	requireOCCT(t)
	vertical := func(x1, z1, x2, z2 float64) []float64 {
		return knitQuad(cad.V3(x1, 0, z1), cad.V3(x2, 0, z2), cad.V3(x2, 10, z2), cad.V3(x1, 10, z1))
	}
	for _, tc := range []struct {
		name, reason string
		shapes       [][]float64
	}{
		{"disconnected", "单个连通壳", [][]float64{vertical(0, 0, 2, 0), vertical(3, 0, 5, 0)}},
		{"closed box", "闭合壳", [][]float64{
			vertical(0, 0, 2, 0), vertical(2, 0, 2, 2), vertical(2, 2, 0, 2), vertical(0, 2, 0, 0),
			knitQuad(cad.V3(0, 0, 0), cad.V3(2, 0, 0), cad.V3(2, 0, 2), cad.V3(0, 0, 2)),
			knitQuad(cad.V3(0, 10, 0), cad.V3(0, 10, 2), cad.V3(2, 10, 2), cad.V3(2, 10, 0)),
		}},
		{"crossing folded chain", "自相交", [][]float64{
			vertical(-2, -2, 2, 2), vertical(2, 2, -2, 2), vertical(-2, 2, 2, -2),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := evaluateKnit(11, knitParameters(4, 1, tc.shapes...))
			if err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("expected native refusal %q, got %v", tc.reason, err)
			}
		})
	}
}

func knitQuad(a, b, c, d cad.Vec3) []float64 {
	q := []cad.Vec3{a, b, c, d}
	out := []float64{3, 1, 4, 0}
	for i, from := range q {
		to := q[(i+1)%4]
		out = append(out, 0)
		for _, p := range []cad.Vec3{from, from.Add(to).Scale(.5), to} {
			out = append(out, p.X, p.Y, p.Z)
		}
	}
	return out
}

// Go preview normally prevents this data from reaching the native helper.
// Exercise both its own acceptance path and its independent refusal.
func TestExactKnitSolidNativeTopology(t *testing.T) {
	requireOCCT(t)
	eval := func(inputs [][]float64) (Report, error) {
		return evaluateKnit(24, knitParameters(5, 0, inputs...))
	}
	m, err := eval(knitBox(0))
	if err != nil || m.Model.Solids != 1 || m.Model.Faces != 6 || m.Model.SurfaceFaces != 0 || math.Abs(m.Model.Volume-40) > 1e-8 {
		t.Fatalf("native sewing did not build a six-face solid: %+v, %v", m, err)
	}
	for _, tc := range []struct {
		name, reason string
		shapes       [][]float64
	}{
		{"missing face", "开放边界", knitBox(0)[:5]},
		{"disjoint shells", "单个连通壳", append(knitBox(0), knitBox(20)...)},
		{"coincident extra face", "", append(knitBox(0), knitBox(0)[0])},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if m, err := eval(tc.shapes); err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("invalid native shell accepted: %+v, want refusal %q, got %v", m, tc.reason, err)
			}
		})
	}
}

func knitBox(x float64) [][]float64 {
	a, b, c, d := cad.V3(x, 0, 0), cad.V3(x+2, 0, 0), cad.V3(x+2, 0, 2), cad.V3(x, 0, 2)
	e, f, g, h := cad.V3(x, 10, 0), cad.V3(x+2, 10, 0), cad.V3(x+2, 10, 2), cad.V3(x, 10, 2)
	return [][]float64{knitQuad(c, b, f, g), knitQuad(a, b, c, d),
		knitQuad(g, h, d, c), knitQuad(e, f, g, h), knitQuad(a, e, h, d), knitQuad(f, e, a, b)}
}

func knitParameters(op, loops float64, inputs ...[]float64) []float64 {
	values := []float64{op, float64(len(inputs)), loops, 0}
	for _, shape := range inputs {
		values = append(values, float64(len(shape)))
		values = append(values, shape...)
	}
	return values
}

func evaluateKnit(kind int32, values []float64) (Report, error) {
	return Evaluate(&cad.ExactPlan{Steps: []cad.ExactStep{{Kind: kind, ID: [16]byte{1}, Values: values}}}, "", nil)
}

func TestExactKnitSolidNativeOpenGroup(t *testing.T) {
	requireOCCT(t)
	box := knitBox(0)
	joined := knitParameters(4, 1, box[0], box[1])
	final := func(group []float64) []float64 {
		return knitParameters(5, 0, append([][]float64{group}, box[2:]...)...)
	}
	m, err := evaluateKnit(24, final(joined))
	if err != nil || m.Model.Solids != 1 || m.Model.Faces != 6 || m.Model.SurfaceFaces != 0 || math.Abs(m.Model.Volume-40) > 1e-8 {
		t.Fatalf("native sewing could not close a previously sewn analytic group: %+v, %v", m, err)
	}
	// The final collection of raw faces would be a valid solid, but the
	// intermediate group claims two boundary loops. Do not flatten it and
	// silently skip the intermediate shell's topology check.
	invalid := knitParameters(4, 2, box[0], box[1])
	if _, err := evaluateKnit(24, final(invalid)); err == nil || !strings.Contains(err.Error(), "自由边界与模型不一致") {
		t.Fatalf("an incorrectly described intermediate shell got through: %v", err)
	}
	t.Run("already nested open group", func(t *testing.T) {
		inner := knitParameters(4, 1, joined, box[2])
		outer := knitParameters(5, 0, append([][]float64{inner}, box[3:]...)...)
		if _, err := evaluateKnit(24, outer); err == nil || !strings.Contains(err.Error(), "一级") {
			t.Fatalf("native worker allowed two open-knit levels: %v", err)
		}
	})
}

// A circular edge on the cylinder and a rational quadratic on the
// transition have identical geometry and different parameter speeds.
// The pcurve has to be recomputed within the 1e-6 mm sewing budget.
func TestExactKnitCircularParameterization(t *testing.T) {
	requireOCCT(t)
	cylinder := func(radius, z float64) []float64 {
		q := []float64{1, 2, 2, 0}
		for _, h := range []float64{z, z + 8} {
			for _, r := range []float64{radius, -radius} {
				q = append(q, 1, r, 0, h, 0, r, h, -r, 0, h)
			}
		}
		return q
	}
	transition := []float64{6, 4, 2, 0}
	span := math.Hypot(16, 4)
	for _, axis := range [][2]float64{{1, 0}, {0, 1}, {-1, 0}, {0, -1}} {
		transition = append(transition, 2, 5, 3, 6, 0, 0, 0, 1, 1, 1, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 1, 1)
		for j := range 6 {
			r, z := 8., 8.+float64(j)*span/5
			if j > 2 {
				r, z = 12., 24.-float64(5-j)*span/5
			}
			x, y := axis[0]*r, axis[1]*r
			transition = append(transition, x, y, z, 1, x-y, x+y, z, math.Sqrt(.5), -y, x, z, 1)
		}
	}
	for _, tc := range []struct {
		offset float64
		valid  bool
	}{{24, true}, {24.00001, false}} {
		p := knitParameters(4, 2, cylinder(8, 0), transition, cylinder(12, tc.offset))
		r, err := evaluateKnit(11, p)
		if !tc.valid {
			if err == nil {
				t.Fatal("bridged a real gap above the sewing tolerance")
			}
			continue
		}
		if err != nil || r.Model.Shells != 1 || r.Model.SurfaceFaces != 8 || r.Model.Cylinders != 4 || r.Model.Solids != 0 {
			t.Fatalf("circular transition: %+v, %v", r.Model, err)
		}
	}
}
