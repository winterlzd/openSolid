package cad

import (
	"math"
	"slices"
	"testing"
)

func TestPeriodicBranchLift(t *testing.T) {
	n := SurfaceNet{DegreeU: 2, DegreeV: 1}
	for j := range 2 {
		var row [][]float64
		for i := range 9 {
			a := math.Pi * float64(i%8) / 4
			row = append(row, []float64{10 * math.Cos(a), 10 * math.Sin(a), 4*math.Cos(2*a) + float64(j), 1 + .1*float64(i%2)})
		}
		n.Points = append(n.Points, row)
	}
	p, err := n.patch()
	if err != nil {
		t.Fatal(err)
	}
	chart, ok := closedChart(p.supportKey())
	if !ok {
		t.Fatal("missing chart")
	}
	var points []Vec3
	var chains []chainedSegs
	for i, v := range []float64{.8, .2, .5} {
		var ids []int
		for k := range 64 {
			q, err := p.at(float64((k+7*i)%64)/64, v)
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, len(points))
			points = append(points, q.Point)
		}
		if i == 1 {
			slices.Reverse(ids)
		}
		chains = append(chains, chainedSegs{verts: append(ids, ids[0])})
	}
	if ids := chart.periodicBranches(points, chains, true); !slices.Equal(ids, []TopoID{".uLoop3of3", ".uLoop1of3", ".uLoop2of3"}) {
		t.Fatal(ids)
	}
	for i, c := range chains {
		if c.verts[0] != c.verts[64] || points[c.verts[0]].Y != 0 || points[c.verts[1]].Y <= 0 {
			t.Fatal(i, c)
		}
	}
	if chart.periodicBranches(points, append(chains, chains[0]), true) != nil {
		t.Fatal("duplicate band accepted")
	}
	points[chains[0].verts[4]].X += .001
	if chart.periodicBranches(points, chains, true) != nil {
		t.Fatal("off-surface witness accepted")
	}
	for _, cross := range []bool{false, true} {
		points = nil
		chains = nil
		for i, n := range []int{80, 73} {
			var ids []int
			for k := range n {
				phase := float64(k) / float64(n)
				wave := .25 * math.Sin(2*math.Pi*phase)
				if cross && i == 1 {
					wave = -wave
				}
				q, err := p.at(phase, .4+.2*float64(i)+wave)
				if err != nil {
					t.Fatal(err)
				}
				ids = append(ids, len(points))
				points = append(points, q.Point)
			}
			chains = append(chains, chainedSegs{verts: append(ids, ids[0])})
		}
		got := p.transposed().periodicBranches(points, chains, true)
		if cross && got != nil || !cross && !slices.Equal(got, []TopoID{".vLoop1of2", ".vLoop2of2"}) {
			t.Fatal(cross, got)
		}
	}
}

func TestPositiveTrimSpeed(t *testing.T) {
	if !positiveTrimSpeed([6]float64{0, .3, .6, .4, .7, 1}, 8) || positiveTrimSpeed([6]float64{0, .5, 1, 0, .5, 1}, 8) {
		t.Fatal("incorrect derivative certificate")
	}
}

func TestTrimStationMap(t *testing.T) {
	var paths [2][][]TrimJet
	for side, x := range []float64{.4998, .5002} {
		for _, bounds := range [][2]float64{{0, x}, {x, 1}} {
			row := make([]TrimJet, 257)
			for i := range row {
				row[i].P.X = bounds[0] + float64(i)/256*(bounds[1]-bounds[0])
			}
			row[0].Station, row[256].Station = bounds[0], bounds[1]
			paths[side] = append(paths[side], row)
		}
		paths[side][0][0].stationed = true
	}
	alignStations(paths)
	for side, path := range paths {
		at := func(t float64) float64 { return trimAt(path, t, t).P.X }
		if path[1][0].Station != .5 || at(.5) != []float64{.4998, .5002}[side] || at(0) != 0 || at(1) != 1 {
			t.Fatal(side, at(.5))
		}
		for i := range 1024 {
			if at(float64(i+1)/1024) <= at(float64(i)/1024) {
				t.Fatal("reversed station", i)
			}
		}
		for _, h := range []float64{-1e-4, 1e-4} {
			if math.Abs((at(.5+h)-at(.5))/h-1) > 1e-8 {
				t.Fatal("station speed", h)
			}
		}
	}
}

func TestArcStations(t *testing.T) {
	// A unit semicircle with a nonlinear traversal, split at its axial
	// maximum. Each arc has equal length despite unequal parameter speeds.
	path := make([][]TrimJet, 2)
	for i := range path {
		for j := range 257 {
			x := float64(j) / 256
			a := (float64(i) + x*(.6+.4*x)) * math.Pi / 2
			p := V3(math.Cos(a), math.Sin(a), 0)
			path[i] = append(path[i], TrimJet{P: p, Normal: V3(0, 0, 1), Across: p.Scale(-1)})
		}
	}
	if err := arcStations(path); err != nil {
		t.Fatal(err)
	}
	for i, row := range path {
		if math.Abs(row[0].Station-float64(i)/2) > 1e-10 {
			t.Fatal(row[0].Station)
		}
		for j, q := range row {
			a := float64(i*256+j) * math.Pi / 512
			if q.P.Dist(V3(math.Cos(a), math.Sin(a), 0)) > 1e-10 {
				t.Fatal(i, j, q.P)
			}
		}
	}
	path[0][1] = path[0][0]
	if arcStations(path) == nil {
		t.Fatal("accepted duplicate station")
	}
}
