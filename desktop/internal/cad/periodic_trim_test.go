package cad

import (
	"math"
	"strings"
	"testing"
)

// Twist a narrow ribbon once around a circle. At the middle station
// projection along the first ruling collapses the circle to a line.
func TestPeriodicTrimCharts(t *testing.T) {
	grid := func(n int) []float64 {
		s := make([]float64, n+1)
		for i := range s {
			s[i] = float64(i) / float64(n)
		}
		return s
	}
	u, v := grid(97), grid(16)
	for _, name := range []string{"twist", "shifted", "doubleCover", "normalFlip", "gap", "pinch"} {
		t.Run(name, func(t *testing.T) {
			eval := func(x, y float64) (SurfaceEvaluation, error) {
				if name == "shifted" {
					x += .31
				}
				if name == "doubleCover" {
					x *= 2
				}
				sn, cs := math.Sincos(2 * math.Pi * x)
				w := 3 * (y - .5)
				r := 12 + w*cs
				p := V3(r*cs, r*sn, w*sn)
				du := V3(-sn*(r+w*cs), cs*r-w*sn*sn, w*cs)
				dv := V3(cs*cs, cs*sn, sn)
				normal := du.Cross(dv).Unit()
				if x == 1 && name == "gap" {
					p.Z += .01
				}
				if x == 1 && name == "normalFlip" {
					normal = normal.Scale(-1)
				}
				if name == "pinch" && (x == 0 || x == 1) {
					p = V3(12, 0, 0)
				}
				return SurfaceEvaluation{Point: p, Normal: normal}, nil
			}
			var check string
			m, err := checkedSheetMesh("ring", "bridge", u, v, u, u, eval, true, &check)
			if name != "twist" && name != "shifted" {
				if err == nil || name == "doubleCover" && !strings.Contains(err.Error(), "自交") {
					t.Fatal(err)
				}
				t.Log(err)
				return
			}
			if err != nil || check != "periodicChartsBVH" || len(m.Verts) != 97*17 || len(m.Tris) != 97*16*2 {
				t.Fatal(err, check)
			}
			// The only free edges must be on the two end rings, never the cut.
			edges := map[[2]int]int{}
			for _, tri := range m.Tris {
				for k, a := range tri {
					b := tri[(k+1)%3]
					edges[[2]int{min(a, b), max(a, b)}]++
				}
			}
			free := 0
			for edge, n := range edges {
				if n == 2 {
					continue
				}
				if n != 1 || edge[0]/97 != edge[1]/97 || edge[0]/97 != 0 && edge[0]/97 != 16 {
					t.Fatal(edge, n)
				}
				free++
			}
			if free != 194 {
				t.Fatal(free)
			}
		})
	}
}
