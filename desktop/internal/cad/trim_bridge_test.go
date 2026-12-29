package cad

import (
	"math"
	"testing"
)

func TestTrimFullFormCompatibility(t *testing.T) {
	// Skew parameter directions du=(2,0) and dv=(1,3) in the tangent
	// plane. The same geometry must pass when a face normal is reversed.
	n := V3(0, 0, 1)
	q := SurfaceEvaluation{DU: V3(2, 0, 0), DV: V3(1, 3, 0), Normal: n}
	d := [3]Vec3{n.Scale(.08), n.Scale(.1), n.Scale(.44)}
	s := TrimJet{Normal: n, Across: V3(0, 1, 0), K: .04, Mixed: -.01, Along: .02, FullForm: true}
	if e := trimFormError(q, d, s); e > 1e-12 {
		t.Fatal(e)
	}
	q.Normal = n.Scale(-1)
	if e := trimFormError(q, d, s); e > 1e-12 {
		t.Fatal(e)
	}
	s.Mixed += .003
	if e := trimFormError(q, d, s); math.Abs(e-.003) > 1e-12 {
		t.Fatal(e)
	}
	s.Along += .008
	if e := trimFormError(q, d, s); math.Abs(e-.009) > 1e-12 {
		t.Fatal(e)
	}
}

func TestTrimOneSidedSpeedChange(t *testing.T) {
	// Both rails are straight and have equal total lengths. Only one
	// has an extra vertex, and its second edge has a rational parameter.
	var paths [2][][]TrimJet
	for side, count := range []int{2, 1} {
		for i := range count {
			row := make([]TrimJet, 257)
			for j := range row {
				u := float64(j) / 256
				if i == 1 {
					u = 1.5 * u / (1 + .5*u)
				}
				row[j] = TrimJet{P: V3(10*(float64(i)+u)/float64(count), float64(side)*3, 0), Normal: V3(0, 0, 1), Across: V3(0, 1, 0), FullForm: true}
			}
			paths[side] = append(paths[side], row)
		}
	}
	c := []TrimChain{{Continuity: "G2"}, {Continuity: "G2"}}
	net, _, err := adaptiveTrim(c, paths, []float64{0, .5, 1})
	if err != nil {
		t.Fatal(err)
	}
	if !net.trimRemapped || net.trimCorners != 0 || net.trimChecks == nil {
		t.Fatal(net.trimChecks)
	}
	left, right := paths[0][0], paths[0][1]
	a, da := trimSpeed(left, true)
	b, db := trimSpeed(right, false)
	if a.Dist(b) > 1e-5 || math.Abs(da-db) > .001 || left[256].P != right[0].P || left[256].P.X != 5 {
		t.Fatal(a, b, da, db)
	}
	for _, row := range paths[0] {
		for i := 1; i < len(row); i++ {
			if row[i].P.X <= row[i-1].P.X {
				t.Fatal(i)
			}
		}
	}
}

func TestTrimMixedConflict(t *testing.T) {
	// Flat positions and normals cannot satisfy a nonzero twist, even
	// when transverse and along-edge normal curvature both agree.
	var paths [2][][]TrimJet
	for side := range 2 {
		row := make([]TrimJet, 257)
		for i := range row {
			row[i] = TrimJet{P: V3(float64(i)/256, float64(side), 0), Normal: V3(0, 0, 1), Across: V3(0, 1, 0), FullForm: true, Mixed: .01}
		}
		paths[side] = [][]TrimJet{row}
	}
	for _, mode := range []string{"G1", "G2"} {
		_, _, err := adaptiveTrim([]TrimChain{{Continuity: mode}, {Continuity: mode}}, paths, []float64{0, 1})
		if (err != nil) != (mode == "G2") {
			t.Fatal(mode, err)
		}
	}
}

func TestTrimSkewCorner(t *testing.T) {
	var paths [2][][]TrimJet
	for side := range 2 {
		for edge, dir := range []Vec3{V3(10, 0, 2), V3(0, 10, 2)} {
			row := make([]TrimJet, 257)
			n := dir.Cross(V3(0, 0, 1)).Unit()
			for j := range row {
				p := V3(10, 0, float64(side*5)).Add(dir.Scale(float64(j)/256 + float64(edge-1)))
				row[j] = TrimJet{P: p, Across: n.Cross(dir.Unit()), Normal: n}
			}
			paths[side] = append(paths[side], row)
		}
	}
	c := []TrimChain{{Continuity: "G2"}, {Continuity: "G2"}}
	if _, _, err := fitTrimSpans(c, paths, []float64{0, .5, 1}, 1, 1); err == nil {
		t.Fatal("expected distinct conormals")
	}
	net, checks, err := adaptiveTrim(c, paths, []float64{0, .5, 1})
	if err != nil {
		t.Fatal(err)
	}
	if net.trimCorners != 1 || net.trimChecks != nil {
		t.Fatal("lost crease", net.trimCorners)
	}
	parts, err := net.patches()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = trimMesh("skew", parts, nil); err != nil {
		t.Fatal(err)
	}
	t.Log(checks)
}

func TestTrimConflictingCurvature(t *testing.T) {
	// A single smooth boundary cannot have two different prescribed normal
	// curvatures in the same direction. Keep the G2 request strict.
	var paths [2][][]TrimJet
	for side := range 2 {
		for edge := range 2 {
			row := make([]TrimJet, 257)
			for i := range row {
				row[i] = TrimJet{P: V3(float64(edge)+float64(i)/256, float64(side)*3, 0), Normal: V3(0, 0, 1), Across: V3(0, 1, 0), K: float64(edge) / 4}
			}
			paths[side] = append(paths[side], row)
		}
	}
	for _, level := range []string{"G2", "G1"} {
		_, _, err := adaptiveTrim([]TrimChain{{Continuity: level}, {Continuity: level}}, paths, []float64{0, .5, 1})
		if (err != nil) != (level == "G2") {
			t.Fatal(level, err)
		}
	}
}

func TestTrimUnequalSpeedJoin(t *testing.T) {
	var paths [2][][]TrimJet
	for side := range 2 {
		for span := range 2 {
			row := make([]TrimJet, 257)
			for i := range row {
				x := float64(span) + float64(i*(1+2*span))/256
				row[i] = TrimJet{P: V3(x, x*x, 4*float64(side)), Across: V3(0, 0, 1), Normal: V3(-2*x, 1, 0).Unit()}
			}
			paths[side] = append(paths[side], row)
		}
	}
	net, _, err := adaptiveTrim([]TrimChain{{Continuity: "G2"}, {Continuity: "G2"}}, paths, []float64{0, .5, 1})
	if err != nil {
		t.Fatal(err)
	}
	if net.trimChecks == nil || net.trimChecks.Samples != 33 || net.trimChecks.MaxCurvatureJump > 1e-8 {
		t.Fatal(net.trimChecks)
	}
	t.Logf("1:3 speed join %+v", net.trimChecks)
}

func TestTrimBlockPeriodicContinuity(t *testing.T) {
	checkSmoothTrimRing(t, 1800, 60, 257)
}

func TestIndexedScaleSmoothTrimRing(t *testing.T) {
	checkSmoothTrimRing(t, 2050, 2050, 17)
}

func checkSmoothTrimRing(t *testing.T, spans, edges, stations int) {
	// More than 256 output patches, with smooth joins both inside and
	// between blocks and a short final block adjoining the first one.
	var paths [2][][]TrimJet
	for side := range 2 {
		for i := range edges {
			row := make([]TrimJet, stations)
			for j := range row {
				s, c := math.Sincos(2 * math.Pi * (float64(i) + float64(j)/float64(stations-1)) / float64(edges))
				row[j] = TrimJet{P: V3(25*c, 25*s, 5*float64(side)), Across: V3(0, 0, 1), Normal: V3(c, s, 0), Along: -.04}
			}
			paths[side] = append(paths[side], row)
		}
	}
	knots := make([]float64, spans+1)
	for i := range knots {
		knots[i] = float64(i) / float64(spans)
	}
	net, seams, err := adaptiveTrim([]TrimChain{{Continuity: "G2"}, {Continuity: "G2"}}, paths, knots)
	if err != nil {
		t.Fatal(err)
	}
	parts, err := net.patches()
	if err != nil {
		t.Fatal(err)
	}
	if len(net.Points[0]) != 8*spans+1 || len(parts) != (spans+6)/7 || net.trimCorners != 0 || net.trimChecks == nil || net.trimChecks.Samples != 33*spans || seams[0].Samples != 65*spans {
		t.Fatal(len(net.Points[0]), len(parts), net.trimChecks, seams)
	}
	encoded, err := encodeSplineSheet(parts, 2, 0)
	if err != nil || len(encoded) <= 1<<18 {
		t.Fatal(len(encoded), err)
	}
	for i, p := range parts {
		for j := range 5 {
			v := float64(j) / 4
			var da, db [3]Vec3
			a, ea := p.differential(1, v, &da)
			b, eb := parts[(i+1)%len(parts)].differential(0, v, &db)
			_, ka := crossSection(a, da, true)
			_, kb := crossSection(b, db, true)
			if ea != nil || eb != nil || a.Point.Dist(b.Point) > 1e-7 || a.Normal.Dist(b.Normal) > 1e-6 || math.Abs(ka-kb) > 1e-6 {
				t.Fatal(i, j, ea, eb, ka, kb)
			}
		}
	}
	t.Logf("%d columns, %d patches, %d values, smooth joins %+v", len(net.Points[0]), len(parts), len(encoded), net.trimChecks)
}

func TestTrimAdaptiveSpatialJoins(t *testing.T) {
	var paths [2][][]TrimJet
	for side := range 2 {
		row := make([]TrimJet, 257)
		for i := range row {
			t := float64(i) / 256
			s, co := math.Sincos(14 * t * t)
			tangent := V3(40, 28*t*co, 2*t).Unit()
			normal := tangent.Cross(V3(0, 0, 1)).Unit()
			row[i] = TrimJet{P: V3(40*t, s, t*t+4*float64(side)), Normal: normal, Across: normal.Cross(tangent), K: []float64{.2, -.125}[side]}
		}
		paths[side] = [][]TrimJet{row}
	}
	net, seams, err := adaptiveTrim([]TrimChain{{Continuity: "G2"}, {Continuity: "G2"}}, paths, []float64{0, 1})
	if err != nil {
		t.Fatal(err)
	}
	parts, err := net.patches()
	if err != nil || len(parts) < 2 {
		t.Fatal(err, len(parts))
	}
	if _, err = trimMesh("spatial", parts, nil); err != nil {
		t.Fatal(err)
	}
	width := func(i int) float64 { return net.KnotsU[min(56*(i+1)+8, len(net.KnotsU)-1)] - net.KnotsU[i*56+8] }
	if net.KnotsU[16] == 1/float64((len(net.Points[0])-1)/8) {
		t.Fatal("expected local subdivision")
	}
	for i, p := range parts[1:] {
		for j := range 33 {
			v := float64(j) / 32
			var da, db [3]Vec3
			a, ea := parts[i].differential(1, v, &da)
			b, eb := p.differential(0, v, &db)
			l, r := 1/width(i), 1/width(i+1)
			if ea != nil || eb != nil || a.DU.Scale(l).Dist(b.DU.Scale(r)) > 1e-8 || da[0].Scale(l*l).Dist(db[0].Scale(r*r)) > 1e-6 || da[1].Scale(l).Dist(db[1].Scale(r)) > 1e-7 {
				t.Fatal(i, j, ea, eb, a, b, da, db)
			}
		}
	}
	if net.trimCorners != 0 || net.trimChecks == nil || net.trimChecks.Samples != 33*(seams[0].Samples/65-1) {
		t.Fatal(net.trimChecks)
	}
	t.Logf("spatial spans %d, patches %d, joins %+v, supports %+v", seams[0].Samples/65, len(parts), net.trimChecks, seams)
	// Only the second block starts with a span long enough to need retries.
	breaks := make([]float64, TrimBlockSpans+2)
	for i := range TrimBlockSpans + 1 {
		breaks[i] = float64(i) / (2 * TrimBlockSpans)
	}
	breaks[len(breaks)-1] = 1
	refined, supports, err := adaptiveTrim([]TrimChain{{Continuity: "G2"}, {Continuity: "G2"}}, paths, breaks)
	if err != nil {
		t.Fatal(err)
	}
	spans := (len(refined.Points[0]) - 1) / 8
	if refined.trimBlocks != 2 || spans <= TrimBlockSpans+1 || refined.KnotsU[8*(TrimBlockSpans+1)] != .5 || refined.trimChecks.Samples != 33*(spans-1) || supports[0].Samples != 65*spans {
		t.Fatal(spans, refined.trimBlocks, refined.trimChecks, supports)
	}
	t.Logf("local retries: %d + %d spans, joins %+v", TrimBlockSpans, spans-TrimBlockSpans, refined.trimChecks)
}

func TestTrimBridgeCurvedPatchJoin(t *testing.T) {
	// Eight eighth-degree spans need 65 columns. The final span starts a
	// new sheet with its own normalized parameter and shared boundary poles.
	var paths [2][][]TrimJet
	for side := range 2 {
		row := make([]TrimJet, 257)
		for i := range row {
			x := float64(i) / 256
			row[i] = TrimJet{P: V3(x, x*x, float64(side)*4), Normal: V3(-2*x, 1, 0).Unit(), Across: V3(0, 0, 1)}
		}
		paths[side] = [][]TrimJet{row}
	}
	net, _, err := fitTrimSpans([]TrimChain{{Continuity: "G2"}, {Continuity: "G2"}}, paths, []float64{0, 1}, 8, 8)
	if err != nil {
		t.Fatal(err)
	}
	parts, err := net.patches()
	if err != nil || len(parts) != 2 {
		t.Fatal(err, len(parts))
	}
	for i, p := range parts {
		for j := range 101 {
			u := float64(j) / 100
			x := u * 7 / 8
			if i == 1 {
				x = (7 + u) / 8
			}
			q, err := p.at(u, .4)
			if err != nil || q.Point.Dist(V3(x, x*x, 1.6)) > 1e-10 {
				t.Fatal(i, u, q, err)
			}
		}
	}
	a, _ := parts[0].at(1, .5)
	b, _ := parts[1].at(0, .5)
	if a.Point.Dist(b.Point) > 1e-12 || a.Normal.Dist(b.Normal) > 1e-9 || math.Abs(a.Mean-b.Mean) > 1e-8 {
		t.Fatal(a, b)
	}
}

func TestTrimBridgeTransverseCurvature(t *testing.T) {
	// Two generators of curved supports, one split halfway along its length.
	var paths [2][][]TrimJet
	for end := range 2 {
		for edge := range end + 1 {
			row := make([]TrimJet, 257)
			for i := range row {
				y := 20 * (float64(edge) + float64(i)/256) / float64(end+1)
				row[i] = TrimJet{P: V3(float64(end)*10, y, 0), Normal: V3(0, 0, 1), Across: V3(1, 0, 0), K: float64(1-2*end) / 5}
			}
			paths[end] = append(paths[end], row)
		}
	}
	for _, order := range []string{"G0", "G1", "G2"} {
		c := []TrimChain{{Continuity: order, Gain: .6}, {Continuity: order, Gain: 1.2}}
		net, seams, err := fitTrimSpans(c, paths, []float64{0, .5, 1}, 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		p, err := net.patch()
		if err != nil {
			t.Fatal(err)
		}
		for side, s := range seams {
			want := .2
			if order == "G2" {
				want = 0
			}
			if s.Samples != 130 || math.Abs(s.MaxCurvatureJump-want) > 1e-10 {
				t.Fatal(order, side, s)
			}
			var d [3]Vec3
			q, err := p.differential(.317, float64(side), &d)
			if err != nil {
				t.Fatal(err)
			}
			if order == "G2" && math.Abs(d[2].Z/q.DV.Dot(q.DV)-float64(1-2*side)/5) > 1e-12 {
				t.Fatal(d, q)
			}
		}
	}
}
