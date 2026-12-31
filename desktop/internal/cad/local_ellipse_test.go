package cad

import (
	"math"
	"math/rand"
	"testing"
)

// The projected centre of a shallow junction can be many kilometres from
// this millimetre-scale interval. Its finite endpoints and its closest
// point to a probe must stay on the actual part, even in an assembly pose.
func TestCrescentShallowMeasurements(t *testing.T) {
	pose := Translate4(V3(11, -500, 72)).Mul(RotateAxis4(V3(3, -2, 1), .627))
	d := crescentDocument(t, false, false)
	const k = 2e-9
	d.Features[0].Depth = 100
	d.Features[0].Draft = math.Atan(k) * 180 / math.Pi
	build := d.Rebuild()
	if err := d.CheckModel(build); err != nil || len(build.BodyTess) != 1 {
		t.Fatal("shallow crescent", err)
	}
	count := 0
	for _, local := range build.BodyTess[0].EdgeGroups {
		if !local.profileBranch {
			continue
		}
		count++
		target, err := (MeasureTarget{Kind: "edge", Edge: EdgeRef{TopoID: local.ID}}).Resolve(build, pose)
		if err != nil || target.curve == nil || target.curve.profileEllipse == nil {
			t.Fatalf("unresolved joint: %v", err)
		}
		e := target.curve
		axis := pose.TransformDir(V3(0, 0, 1))
		for _, dir := range []Vec3{axis, pose.TransformDir(V3(.1, -.3, -.8))} {
			x, y := dir.Dot(e.Start), dir.Dot(e.End)
			lo, hi, ok := e.ConicExtent(dir)
			if !ok || math.Abs(lo-min(x, y)) > 1e-9 || math.Abs(hi-max(x, y)) > 1e-9 {
				t.Errorf("trim extent %.12f..%.12f, want %.12f..%.12f", lo, hi, min(x, y), max(x, y))
			}
		}
		for _, z := range []float64{0, 31.51, 67.8, 100} {
			y := math.Copysign(8*math.Sqrt(1-math.Pow(k*z/6, 2)), local.Start.Y)
			p := pose.Transform(V3(5*k*z/3, y, z))
			probe := p.Add(e.Normal.Scale(2))
			for _, query := range []MeasureTarget{
				{Kind: "point", Point: probe},
				{Kind: "axis", Point: probe, Normal: e.Normal},
				{Kind: "edge", Edge: EdgeRef{A: probe, B: p.Sub(e.Normal), CurveKind: "line"}},
				{Kind: "face", Face: FaceRef{Point: p, Normal: axis, SurfaceKind: SurfacePlane}},
			} {
				x, q, err := e.profileEllipse.closest(query)
				want := p
				if query.Kind == "point" {
					want = probe
				}
				if err != nil || !(x.Dist(p) < 1e-9 && q.Dist(want) < 1e-9) {
					t.Fatalf("%s at z=%g: joint miss %.9g, target miss %.9g, %v", query.Kind, z, x.Dist(p), q.Dist(want), err)
				}
			}
		}
	}
	if count != 2 {
		t.Fatalf("found %d joints", count)
	}
}

// Compare the bounded rational calculation with the independent periodic
// equation on wider, well-conditioned arcs in both senses.
func TestLocalEllipseArc(t *testing.T) {
	r := rand.New(rand.NewSource(9412))
	f := func() float64 { return r.Float64()*2 - 1 }
	v := func() Vec3 { return V3(f(), f(), f()) }
	for i := range 96 {
		tr := RotateAxis4(v(), 3*f())
		l := .1 + 3*r.Float64()
		start := math.Copysign((math.Pi-l)*r.Float64(), f())
		width := math.Copysign(l, start)
		if i&1 != 0 {
			start, width = start+width, -width
		}
		e := &profileEllipseRim{center: v().Scale(20), u: tr.TransformDir(V3(12, 0, 0)), v: tr.TransformDir(V3(0, 2, 0)), start: start, sweep: width}
		local := *e
		local.anchor, local.anchored = e.point(start), true
		d := v().Unit()
		for _, query := range []MeasureTarget{
			{Kind: "point", Point: v().Scale(20)},
			{Kind: "axis", Point: v().Scale(20), Normal: v().Unit()},
			{Kind: "edge", Edge: EdgeRef{A: v().Scale(20), B: v().Scale(20), CurveKind: "line"}},
			{Kind: "face", Face: FaceRef{Point: v().Scale(20), Normal: d, SurfaceKind: SurfacePlane}},
		} {
			a, b, err := e.closest(query)
			p, q, err2 := local.closest(query)
			if err != nil || err2 != nil || !(math.Abs(a.Dist(b)-p.Dist(q)) < 1e-9) {
				t.Fatalf("%d %s: %g vs %g, %v %v", i, query.Kind, a.Dist(b), p.Dist(q), err, err2)
			}
		}
		edge := EdgeGroup{CurveKind: "ellipseArc", Center: e.center, profileEllipse: e}
		x, y, ok := edge.ConicExtent(d)
		edge.profileEllipse = &local
		a, b, good := edge.ConicExtent(d)
		if !ok || !good || math.Abs(a-x) > 1e-9 || math.Abs(b-y) > 1e-9 {
			t.Fatalf("extent %d %.12f..%.12f vs %.12f..%.12f", i, x, y, a, b)
		}
	}
}
