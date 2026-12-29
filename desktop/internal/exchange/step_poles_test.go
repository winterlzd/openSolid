package exchange

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Do not depend on the STEP reader's sewing tolerance. At short spans even a
// sub-picometre displacement can change the sign of a curvature check. Parse
// the actual polynomial control points in the output file independently.
func TestNativeSTEPPoles(t *testing.T) {
	requireOCCT(t)
	net := &cad.SurfaceNet{DegreeU: 8, DegreeV: 1}
	for _, y := range []float64{-math.Sqrt2, math.Pi} {
		var row [][]float64
		for i := range 9 {
			x := -11.463996333000438 + float64(i)*math.Sqrt2
			z := math.Cos(float64(i)) / 10
			if i == 2 {
				z = math.Nextafter(-1e-4, -1)
			}
			if i == 4 {
				z = math.Nextafter(-1e-5, -1)
			}
			row = append(row, []float64{x, y, z})
		}
		net.Points = append(net.Points, row)
	}
	d := cad.NewDocument()
	d.Features = []*cad.Feature{{ID: "strip", Op: "surface", Kind: cad.FeatSurfaceNurbs, Net: net}}
	plan, err := d.ExactHistory(d.Rebuild())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	rep, err := Evaluate(plan, "step", &buf)
	if err != nil || rep.Readback == nil || rep.Readback.SurfaceFaces != 1 {
		t.Fatalf("STEP sheet readback: %v, %v", rep, err)
	}
	seen := make(map[cad.Vec3]bool)
	for _, p := range stepCartesianPoints(t, strings.Join(strings.Fields(buf.String()), "")) {
		seen[p] = true
	}
	for j, row := range net.Points {
		for i, c := range row {
			if !seen[cad.V3(c[0], c[1], c[2])] {
				t.Fatalf("STEP changed coordinates of pole [%d][%d] %v", j, i, c)
			}
		}
	}
}
