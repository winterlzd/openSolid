package cad

import (
	"math"
	"math/rand/v2"
	"testing"
)

func ellipticTarget(e *profileEllipseRim) MeasureTarget {
	kind := "ellipseArc"
	if e.closed {
		kind = "ellipse"
	}
	return MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: kind}, curve: &EdgeGroup{
		CurveKind: kind, Center: e.center, Normal: e.u.Cross(e.v).Unit(), profileEllipse: e,
	}}
}

func TestEllipticMeasurement(t *testing.T) {
	e := &profileEllipseRim{u: V3(5, 0, 0), v: V3(0, 2, 0), sweep: 2 * math.Pi, closed: true}
	full := ellipticTarget(e)
	sectionAxis, err := full.AsReference("axis")
	if err != nil {
		t.Fatal(err)
	}
	center, err := full.AsReference("center")
	if err != nil {
		t.Fatal(err)
	}
	segment := func(a, b Vec3) MeasureTarget {
		return MeasureTarget{Kind: "edge", Edge: EdgeRef{A: a, B: b, CurveKind: "line"}}
	}
	check := func(a, b MeasureTarget, want float64) {
		t.Helper()
		for range 2 {
			out, err := MeasureItems(a, &b)
			if err != nil || out.Kind != "distance" || len(out.Closest) != 2 || math.Abs(out.Distance-want) > 1e-9 || math.Abs(out.Closest[0].Dist(out.Closest[1])-want) > 1e-9 {
				t.Fatalf("want %g, got %+v %v", want, out, err)
			}
			a, b = b, a
		}
	}
	check(full, sectionAxis, 2)
	check(full, center, 2)
	check(full, MeasureTarget{Kind: "plane", Normal: V3(0, 0, 1), Point: V3(0, 0, 4)}, 4)
	check(full, MeasureTarget{Kind: "plane", Normal: V3(0, 1, 0), Point: V3(0, -7, 4)}, 5)
	check(full, MeasureTarget{Kind: "plane", Normal: V3(1, -1, 0), Point: V3(1, 1, 0)}, 0)
	check(full, segment(V3(5, -3, 0), V3(5, 4, 0)), 0)
	check(full, segment(V3(-2, 7, 4), V3(2, 7, 4)), math.Sqrt(41))
	check(full, segment(V3(8, 0, 4), V3(12, 0, 4)), 5)
	check(full, MeasureTarget{Kind: "axis", Normal: V3(1, 0, 0), Point: V3(8, 0, 4)}, 4)

	// The opposite half of an elliptic arc must never become a candidate.
	for _, sign := range []float64{-1, 1} {
		arc := ellipticTarget(&profileEllipseRim{u: e.u, v: e.v, start: sign * math.Pi / 4, sweep: -sign * math.Pi / 2})
		check(arc, MeasureTarget{Kind: "plane", Normal: V3(1, 0, 0)}, 5/math.Sqrt2)
		check(arc, MeasureTarget{Kind: "point", Point: V3(-5, 0, 0)}, math.Hypot(5+5/math.Sqrt2, math.Sqrt2))
		check(arc, segment(V3(-4, 0, -20), V3(-4, 0, 20)), math.Hypot(4+5/math.Sqrt2, math.Sqrt2))
		if _, err := MeasureItems(full, &arc); err == nil {
			t.Fatal("two ellipses need native boundaries")
		}
	}
	// A stationary point just outside a large trim must not round inwards.
	large := &profileEllipseRim{u: V3(9e5, 0, 0), v: V3(0, 2e5, 0), start: -1, sweep: 1}
	p := large.point(5e-10)
	check(ellipticTarget(large), MeasureTarget{Kind: "vertex", Point: p}, large.point(0).Dist(p))
}

func TestEllipticMeasurementRejectsUnresolved(t *testing.T) {
	for _, kind := range []string{"ellipse", "ellipseArc"} {
		a := MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: kind, A: V3(1, 0, 0), B: V3(0, 2, 0)}}
		b := MeasureTarget{Kind: "point", Point: V3(3, 4, 5)}
		if _, err := a.Resolve(nil, Identity4()); err == nil {
			t.Fatal("resolved a bare conic label")
		}
		if _, err := MeasureItems(a, nil); err == nil {
			t.Fatal("accepted a chord as length")
		}
		if _, err := MeasureItems(b, &a); err == nil {
			t.Fatal("accepted a chord for distance")
		}
		for _, mode := range []string{"axis", "center"} {
			if _, err := a.AsReference(mode); err == nil {
				t.Fatal("unconfirmed reference", mode)
			}
		}
	}
}

// Compare every reported minimum to an independent uniform angular scan.
// Also check the witness itself, so an untrimmed extension cannot win by
// returning a smaller value than every sample on the legal interval.
func TestEllipticDistanceAgainstSamples(t *testing.T) {
	random := rand.New(rand.NewPCG(416, 731))
	f := func() float64 { return random.Float64()*2 - 1 }
	vec := func() Vec3 { return V3(12*f(), 12*f(), 12*f()) }
	const steps = 4096
	for i := range 160 {
		a, b := .05+14*random.Float64(), .02+6*random.Float64()
		m := RotateAxis4(vec().Unit(), 3*f())
		e := &profileEllipseRim{center: vec(), u: m.TransformDir(V3(a, 0, 0)), v: m.TransformDir(V3(0, b, 0)), start: 3 * f(), sweep: (.02 + 6.24*random.Float64()) * math.Copysign(1, f())}
		if i%5 == 0 {
			e.closed = true
			e.sweep = 2 * math.Pi
		}
		o, n := vec(), vec().Unit()
		target := MeasureTarget{Kind: "point", Point: o}
		project := func(p Vec3) Vec3 { return o }
		switch i % 4 {
		case 1:
			target = MeasureTarget{Kind: "face", Face: FaceRef{Point: o, Normal: n}}
			project = func(p Vec3) Vec3 { return p.Add(n.Scale(o.Sub(p).Dot(n))) }
		case 2:
			target = MeasureTarget{Kind: "axis", Point: o, Normal: n}
			project = func(p Vec3) Vec3 { return o.Add(n.Scale(p.Sub(o).Dot(n))) }
		case 3:
			size := .01 + 25*random.Float64()
			target = MeasureTarget{Kind: "edge", Edge: EdgeRef{A: o, B: o.Add(n.Scale(size))}}
			project = func(p Vec3) Vec3 { return o.Add(n.Scale(max(0, min(size, p.Sub(o).Dot(n))))) }
		}
		got, err := MeasureItems(ellipticTarget(e), &target)
		if err != nil || len(got.Closest) != 2 || !isFinite(got.Distance) {
			t.Fatal(i, got, err)
		}
		p := got.Closest[0]
		s := p.Sub(e.center)
		theta := math.Atan2(s.Dot(e.v)/(b*b), s.Dot(e.u)/(a*a))
		delta := math.Mod(math.Copysign(1, e.sweep)*(theta-e.start)+4*math.Pi, 2*math.Pi)
		if p.Dist(e.point(theta)) > 1e-9 || got.Closest[1].Dist(project(p)) > 1e-9 ||
			!e.closed && delta > math.Abs(e.sweep)+1e-9 && delta < 2*math.Pi-1e-9 {
			t.Fatal("invalid witnesses", i, got)
		}
		minimum := math.Inf(1)
		for j := range steps + 1 {
			x := e.point(e.start + e.sweep*float64(j)/steps)
			minimum = min(minimum, x.Dist(project(x)))
		}
		if got.Distance > minimum+1e-9 || minimum-got.Distance > max(a, b)*math.Abs(e.sweep)/(2*steps)+1e-9 {
			t.Fatal("distance outside independent bounds", i, target.Kind, got.Distance, minimum)
		}
	}
}
