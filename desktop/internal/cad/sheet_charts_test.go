package cad

import (
	"math"
	"strings"
	"testing"
)

func TestOpenSheetCharts(t *testing.T) {
	grid := func(n int) []float64 {
		a := make([]float64, n+1)
		for i := range a {
			a[i] = float64(i) / float64(n)
		}
		return a
	}
	for _, tc := range []struct {
		name        string
		turn, pitch float64
		reject      bool
	}{
		{"open270", .75, 0, false}, {"helix", 1.5, 3, false}, {"overlap", 1.5, 0, true}, {"touch", 1, 0, true}, {"pierce", 1.5, .2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at := func(u, v float64) (SurfaceEvaluation, error) {
				a := 2 * math.Pi * tc.turn * u
				s, c := math.Sincos(a)
				r, slope := 10., 0.
				if tc.name == "pierce" {
					r += math.Cos(2 * math.Pi * u)
					slope = -math.Sin(2*math.Pi*u) / tc.turn
				}
				return SurfaceEvaluation{Point: V3(r*c, r*s, v+u*tc.pitch), Normal: V3(r*c+slope*s, r*s-slope*c, 0).Unit()}, nil
			}
			m, err := regularSheetMesh("strip", "nurbs", grid(79), grid(9), at)
			if tc.reject {
				if err == nil || !strings.Contains(err.Error(), "全局自交") {
					t.Fatal(err)
				}
				t.Log(err)
			} else if err != nil || len(m.Tris) != 79*9*2 {
				t.Fatal(err)
			}
		})
	}
}

func TestCurvedCornerSecondForms(t *testing.T) {
	// The corner tangent is +Z. In each support frame it is oblique.
	a := TrimJet{Normal: V3(1, 0, 0), Across: V3(0, 1, 1).Unit(), K: .3, Mixed: .08, Along: .1}
	b := TrimJet{Normal: V3(0, 1, 0), Across: V3(1, 0, 1).Unit(), K: -.2, Mixed: .03, Along: -.4}
	acc, err := cornerAcceleration(a, b, V3(0, 0, 1))
	if err != nil || acc.Dist(V3(.28, -.33, 0)) > 1e-12 {
		t.Fatal(acc, err)
	}
	var paths [2][][]TrimJet
	for i := range 2 {
		a.P = V3(0, 0, float64(i)*4)
		b.P = a.P
		paths[i] = [][]TrimJet{{a, a}, {b, b}}
	}
	c := []TrimChain{{Continuity: "G2"}, {Continuity: "G2"}}
	if err = alignTrimCorners(c, paths); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		col, err := trimColumn(c, paths[0][i][1-i], paths[1][i][1-i])
		if err != nil {
			t.Fatal(err)
		}
		if col[1].Scale(5).Dist(V3(0, 0, 4)) > 1e-10 || col[2].Sub(col[1].Scale(2)).Scale(20./16).Dist(acc) > 1e-10 {
			t.Fatal(col)
		}
	}
}
