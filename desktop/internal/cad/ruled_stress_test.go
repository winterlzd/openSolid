package cad

import (
	"math"
	"testing"
)

// On oblique edges some interpolated subsegments have disjoint bounding
// boxes but orientation products of opposite signs due to roundoff.
func TestRuledDisjointCollinearSubdivision(t *testing.T) {
	polygon := func(id string, z float64, n int, r, deg, x, y float64) *Sketch {
		pts := make([]Vec2, n)
		phase := deg * math.Pi / 180
		for i := range pts {
			a := phase + 2*math.Pi*float64(i)/float64(n)
			pts[i] = V2(r*math.Cos(a)+x, r*math.Sin(a)+y)
		}
		return surfaceWire(id, z, true, pts...)
	}
	for name, sections := range map[string][]*Sketch{
		"eccentric-square-to-triangle": {polygon("a", 0, 4, 13, 45, 0, 0), polygon("b", 22, 3, 14, 15, 8, -5)},
		"five-station-reducer":         {circleSketch("c0", 0, 0, 0, 11), polygon("o1", 10, 8, 12, 22.5, 0, 0), squareSketch("s2", 20, 10), polygon("o3", 30, 8, 11, 22.5, 0, 0), circleSketch("c4", 40, 0, 0, 9)},
	} {
		t.Run(name, func(t *testing.T) {
			loft, m := buildRuledLoft(t, "f1", sections...)
			assertCappedRuledSolid(t, loft, m, "f1", V3(0, 0, -1), V3(0, 0, 1))
		})
	}
	// Keep a true, extremely shallow interior crossing detectable.
	if ruledSegSegDistSq(V2(0, 0), V2(1e-15, 1), V2(1e-15, 0), V2(0, 1)) != 0 {
		t.Fatal("missed shallow crossing")
	}
}
