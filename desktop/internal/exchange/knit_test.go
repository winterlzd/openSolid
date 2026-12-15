package exchange

import (
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Test worker-side validation independently of the Go preview. Synthetic
// inputs are native planar rings, not triangulations or imported B-Rep IDs.
func TestExactKnitRejectsInvalidOpenShells(t *testing.T) {
	requireOCCT(t)
	quad := func(a, b, c, d cad.Vec3) []float64 {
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
	vertical := func(x1, z1, x2, z2 float64) []float64 {
		return quad(cad.V3(x1, 0, z1), cad.V3(x2, 0, z2), cad.V3(x2, 10, z2), cad.V3(x1, 10, z1))
	}
	for _, tc := range []struct {
		name, reason string
		shapes       [][]float64
	}{
		{"disconnected", "单个开放片体", [][]float64{vertical(0, 0, 2, 0), vertical(3, 0, 5, 0)}},
		{"closed box", "闭合壳", [][]float64{
			vertical(0, 0, 2, 0), vertical(2, 0, 2, 2), vertical(2, 2, 0, 2), vertical(0, 2, 0, 0),
			quad(cad.V3(0, 0, 0), cad.V3(2, 0, 0), cad.V3(2, 0, 2), cad.V3(0, 0, 2)),
			quad(cad.V3(0, 10, 0), cad.V3(0, 10, 2), cad.V3(2, 10, 2), cad.V3(2, 10, 0)),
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
