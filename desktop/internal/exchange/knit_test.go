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
			body := []float64{4, float64(len(tc.shapes)), 1, 0}
			for _, analytic := range tc.shapes {
				body = append(body, float64(len(analytic)))
				body = append(body, analytic...)
			}
			_, err := Evaluate(&cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 11, ID: [16]byte{1}, Values: body}}}, "", nil)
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
	point := func(x, y, z float64) cad.Vec3 { return cad.V3(x, y, z) }
	box := func(x float64) [][]float64 {
		a, b, c, d := point(x, 0, 0), point(x+2, 0, 0), point(x+2, 0, 2), point(x, 0, 2)
		e, f, g, h := point(x, 10, 0), point(x+2, 10, 0), point(x+2, 10, 2), point(x, 10, 2)
		return [][]float64{knitQuad(c, b, f, g), knitQuad(a, b, c, d),
			knitQuad(g, h, d, c), knitQuad(e, f, g, h), knitQuad(a, e, h, d), knitQuad(f, e, a, b)}
	}
	eval := func(inputs [][]float64) (Report, error) {
		values := []float64{5, float64(len(inputs)), 0, 0}
		for _, shape := range inputs {
			values = append(values, float64(len(shape)))
			values = append(values, shape...)
		}
		return Evaluate(&cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 24, ID: [16]byte{1}, Values: values}}}, "", nil)
	}
	m, err := eval(box(0))
	if err != nil || m.Model.Solids != 1 || m.Model.Faces != 6 || m.Model.SurfaceFaces != 0 || math.Abs(m.Model.Volume-40) > 1e-8 {
		t.Fatalf("native sewing did not build a six-face solid: %+v, %v", m, err)
	}
	for _, tc := range []struct {
		name, reason string
		shapes       [][]float64
	}{
		{"missing face", "开放边界", box(0)[:5]},
		{"disjoint shells", "单个连通壳", append(box(0), box(20)...)},
		{"coincident extra face", "", append(box(0), box(0)[0])},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if m, err := eval(tc.shapes); err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("invalid native shell accepted: %+v, want refusal %q, got %v", m, tc.reason, err)
			}
		})
	}
}
