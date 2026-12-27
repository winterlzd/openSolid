package cad

import (
	"math"
	"testing"
)

// A semicircular profile has two 90 degree miters. Offsetting the diameter
// changes both endpoints and turns the semicircle into a major or minor arc.
func TestOffsetLineArcMiters(t *testing.T) {
	r := 8.
	area := func(d float64) float64 {
		rho := r + d
		return rho*rho*(math.Pi/2+math.Asin(d/rho)) + d*math.Sqrt(rho*rho-d*d)
	}
	for _, closed := range []bool{false, true} {
		sec := surfaceSection{closed: closed, segs: []exactSeg{
			{sourceID: "base", p0: V2(0, 0), p1: V2(r, 0)},
			{sourceID: "rim", kind: 1, p0: V2(r, 0), p1: V2(0, r), radius: r, sweep: math.Pi / 2},
		}}
		factor, n := .5, 1
		if closed {
			sec.segs[0].p0, sec.segs[1].p1 = V2(-r, 0), V2(-r, 0)
			sec.segs[1].sweep, factor, n = math.Pi, 1, 2
		}
		for _, d := range []float64{-2, 1.25} {
			shifted, err := offsetExactChain(sec.segs, closed, d)
			if err != nil {
				t.Fatal(err)
			}
			line, arc := shifted[0], shifted[1]
			rho := r + d
			if line.sourceID != "base" || arc.sourceID != "rim" || line.p1 != arc.p0 || arc.radius != rho {
				t.Fatal("lost analytic junction", shifted)
			}
			assertNear(t, "line/arc join", arc.p0.Dist(V2(math.Sqrt(rho*rho-d*d), -d)), 0, 1e-10)
			assertNear(t, "trimmed sweep", arc.sweep, factor*(math.Pi+2*math.Asin(d/rho)), 1e-10)
		}
		for _, reverse := range []bool{false, true} {
			left, right := -2., 1.25
			if reverse {
				sec.segs = reverseExactLoop(sec.segs)
				left, right = -right, -left
			}
			loops, err := offsetWall(sec, left, right)
			if err != nil {
				t.Fatal(err)
			}
			verifyThickenedLoops(t, loops, n, factor*(area(1.25)-area(-2)), 1e-8)
		}
	}
}

func TestOffsetArcArcMiters(t *testing.T) {
	a, b := V2(20, 0), V2(32, 0)
	hi, lo := V2(26, 8), V2(26, -8)
	sweep := 2 * math.Acos(.6)
	lens := surfaceSection{closed: true, segs: []exactSeg{
		{kind: 1, center: a, p0: lo, p1: hi, radius: 10, sweep: sweep},
		{kind: 1, center: b, p0: hi, p1: lo, radius: 10, sweep: sweep},
	}}
	area := func(r float64) float64 {
		return 2 * (r*r*math.Acos(6/r) - 6*math.Sqrt(r*r-36))
	}
	loops, err := thickenedSection(lens, 2, false, true)
	if err != nil {
		t.Fatal(err)
	}
	verifyThickenedLoops(t, loops, 2, area(11)-area(9), 1e-8)
	for _, d := range []float64{4, 5} {
		if _, err = thickenedSection(lens, d, true, false); err == nil {
			t.Fatalf("lost intersections at inward offset %g were accepted", d)
		}
	}

	// A crescent uses opposite senses on the two supports. The outer
	// radius grows while the concave one shrinks by the same amount.
	crescent := surfaceSection{closed: true, segs: []exactSeg{
		{kind: 1, center: a, p0: hi, p1: lo, radius: 10, sweep: 2*math.Pi - sweep},
		{kind: 1, center: b, p0: lo, p1: hi, radius: 10, sweep: -sweep},
	}}
	for _, d := range []float64{-1.5, 1.5} {
		offset, err := offsetExactChain(crescent.segs, true, d)
		if err != nil {
			t.Fatal(err)
		}
		x := 6 + 20*d/12
		y := math.Sqrt((10+d)*(10+d) - x*x)
		assertNear(t, "arc/arc upper branch", offset[0].p0.Dist(a.Add(V2(x, y))), 0, 1e-10)
		assertNear(t, "arc/arc lower branch", offset[0].p1.Dist(a.Add(V2(x, -y))), 0, 1e-10)
		if offset[0].sweep <= math.Pi || offset[1].sweep >= 0 || offset[0].p0 != offset[1].p1 || offset[0].p1 != offset[1].p0 {
			t.Fatal("wrong arc sense or branch", offset)
		}
	}
	if _, err := thickenedSection(crescent, 3, false, true); err != nil {
		t.Fatal(err)
	}
}

func TestOffsetMiterCannotWrapCollapsedArc(t *testing.T) {
	for _, d := range []float64{-1, 1} {
		sweep := .05
		if d > 0 {
			sweep = 2*math.Pi - sweep
		}
		r := V2(10, 0)
		sec := surfaceSection{segs: []exactSeg{
			{p0: V2(0, 0), p1: r},
			{kind: 1, p0: r, p1: r.Rotate(sweep), radius: 10, sweep: sweep},
		}}
		if _, err := validateSectionForThicken(sec); err != nil {
			t.Fatal(err)
		}
		if _, err := offsetExactChain(sec.segs, false, d); err == nil {
			t.Fatalf("accepted collapsed/overlapping arc d=%g", d)
		}
	}
}

func TestThinArcMiterPreview(t *testing.T) {
	center, right := V2(25, 0), V2(33, 0)
	line := &Entity{ID: "base", Kind: EntityLine, Pts: []Vec2{center, right}}
	arc := &Entity{ID: "rim", Kind: EntityArc, Pts: []Vec2{center, right, center.Add(V2(8, 0).Rotate(.4))}, Radius: 8}
	sk := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{line, arc}}
	d := NewDocument()
	f := &Feature{ID: "thin", Kind: FeatExtrude, Op: "boss", SketchID: sk.ID, Depth: 5, Thin: true, ThinType: "midplane", ThinThickness: 2}
	d.Sketches, d.Features = []*Sketch{sk}, []*Feature{f}
	var first map[string]TopoID
	var prior *BuildResult
	for _, angle := range []float64{.4, math.Pi / 2} {
		arc.Pts[2] = center.Add(V2(8, 0).Rotate(angle))
		b := d.RebuildFrom(prior)
		if f.Error != "" || len(b.Bodies) != 1 || len(f.ProfileNames) != 6 {
			t.Fatalf("lost walls at angle %g: %s %s %v", angle, b.Error, f.Error, f.ProfileNames)
		}
		if first == nil {
			first = f.ProfileNames
		}
		cylinders := 0
		for name, id := range first {
			sf, ok := b.Bodies[0].Faces[id]
			if !ok || sf.profileSource != name {
				t.Fatalf("lost thin wall %s %s", name, id)
			}
			if sf.Kind == SurfaceCylinder {
				cylinders++
				if sf.Origin.Dist(sk.Plane.ToWorld(center)) > 1e-8 || math.Abs(math.Abs(sf.Radius-8)-1) > 1e-8 {
					t.Fatal("inexact circular support", sf)
				}
			}
		}
		if cylinders != 2 {
			t.Fatalf("lost a cylinder at angle %g", angle)
		}
		sk.Entities[0], sk.Entities[1] = sk.Entities[1], sk.Entities[0]
		prior = b
	}
	// At this angle the inner support intersects past the end of the
	// arc. Separate strips for the two display entities would hide the failure.
	arc.Pts[2] = center.Add(V2(8, 0).Rotate(.05))
	if _, err := ExtrudeSketch(sk, ExtrudeOptions{Depth: 5, Thin: true, ThinType: "midplane", Thickness: 2}); err == nil {
		t.Fatal("collapsed extrusion fell back to separate display strips")
	}
	if _, err := RevolveSketchTagged(sk, RevolveOptions{Axis: "y", AngleDeg: 90, Thin: true, ThinType: "midplane", Thickness: 2}, "rev"); err == nil {
		t.Fatal("collapsed revolution fell back to separate display strips")
	}
}

func TestCircularSupportRoots(t *testing.T) {
	for _, unit := range []Vec2{V2(1, 0), V2(-1, 0)} {
		foot, h, ok := lineCircleRoots(V2(1e7, 3), unit, Vec2{}, 5)
		if !ok || foot != V2(0, 3) || h != 4 {
			t.Fatal(foot, h, ok)
		}
		if _, h, ok = lineCircleRoots(V2(1e7, 5), unit, Vec2{}, 5); !ok || h != 0 {
			t.Fatal("missing tangency", h, ok)
		}
		if _, _, ok = lineCircleRoots(V2(1e7, 5+1e-9), unit, Vec2{}, 5); ok {
			t.Fatal("near miss accepted")
		}
	}
	for _, d := range []float64{2, 8} {
		mid, h, ok := circleCircleRoots(Vec2{}, 5, V2(d, 0), 3)
		if !ok || h != 0 || mid.Dist(V2(5, 0)) > 1e-10 {
			t.Fatal("missing tangent", d, mid, h, ok)
		}
	}
	for _, d := range []float64{0, 2 - 1e-9, 8 + 1e-9} {
		if _, _, ok := circleCircleRoots(Vec2{}, 5, V2(d, 0), 3); ok {
			t.Fatal("disjoint circles", d)
		}
	}
	if _, _, ok := circleCircleRoots(Vec2{}, 5, Vec2{}, 5); ok {
		t.Fatal("coincident circles")
	}
}

func TestThinMiterMatchedSamples(t *testing.T) {
	// Without matched angular steps the two arcs use 40 and 41 chords.
	r := 48 / math.Pi
	lo, hi := V2(-r, 0), V2(r, 0)
	sk := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "base", Kind: EntityLine, Pts: []Vec2{lo, hi}},
		{ID: "rim", Kind: EntityArc, Pts: []Vec2{{}, hi, lo}, Radius: r},
	}}
	profile, err := analyticThin(sk, .005, 0, "midplane")
	if err != nil {
		t.Fatal(err)
	}
	var count []int
	for _, e := range profile.Entities {
		if e.Kind == EntityArc {
			count = append(count, len(profile.profilePolyline(e)))
		}
	}
	if len(count) != 2 || count[0] != count[1] {
		t.Fatal("mismatched stations", count)
	}
	sets, err := profile.Region()
	if err != nil || len(sets) != 1 || len(sets[0].Holes) != 1 {
		t.Fatalf("invalid preview for thin annular segment (%d regions): %v", len(sets), err)
	}
	mesh, err := ExtrudeSketch(sk, ExtrudeOptions{Depth: 3, Thin: true, ThinType: "midplane", Thickness: .005})
	if err != nil || !CheckGeometry([]*Mesh{mesh}).Valid {
		t.Fatalf("invalid thin wall preview: %v", err)
	}
}

func TestThinMultipleOpenWiresAndHoles(t *testing.T) {
	line := func(id string, a, b Vec2) *Entity { return &Entity{ID: id, Kind: EntityLine, Pts: []Vec2{a, b}} }
	outer := &Entity{ID: "outer", Kind: EntityCircle, Pts: []Vec2{{X: 50}}, Radius: 9}
	bore := &Entity{ID: "bore", Kind: EntityCircle, Pts: []Vec2{{X: 50}}, Radius: 5}
	far := line("far", V2(20, 10), V2(0, 10))
	sk := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{
		line("toward", V2(20, 5), V2(20, 0)), bore, far, outer, line("base", V2(0, 0), V2(20, 0)),
		line("bottom", V2(70, 0), V2(84, 0)), line("right", V2(84, 0), V2(84, 10)), line("top", V2(84, 10), V2(70, 10)), line("left", V2(70, 10), V2(70, 0)),
	}}
	for i := 0; i < 2; i++ {
		profile, err := analyticThin(sk, 2, 0, "midplane")
		if err != nil {
			t.Fatal(err)
		}
		info := profile.ExactProfile()
		if !info.Eligible || info.Regions != 5 || info.Loops != 8 {
			t.Fatalf("missing wires %+v", info)
		}
		assertNear(t, "combined wall area", info.Area, 2*(25+20+48)+56*math.Pi, 1e-8)
		for name, want := range map[string]float64{"left:base": 1, "right:base": -1, "left:far": 9, "right:far": 11} {
			e := profile.Entity(name)
			if e == nil || math.Abs(e.Pts[0].Y-want) > 1e-8 || math.Abs(e.Pts[1].Y-want) > 1e-8 {
				t.Fatalf("direction lost on %s: %v", name, e)
			}
		}
		for l, r := 0, len(sk.Entities)-1; l < r; l, r = l+1, r-1 {
			sk.Entities[l], sk.Entities[r] = sk.Entities[r], sk.Entities[l]
		}
	}

	expectFailure := func() {
		t.Helper()
		if _, err := analyticThin(sk, 2, 0, "midplane"); err == nil {
			t.Fatal("accepted overlapping walls")
		}
		if _, err := ExtrudeSketch(sk, ExtrudeOptions{Depth: 4, Thin: true, ThinType: "midplane", Thickness: 2}); err == nil {
			t.Fatal("fell back to overlapping ribbons")
		}
	}
	bore.Radius = 8
	expectFailure()
	bore.Radius = 5
	far.Pts = []Vec2{V2(16, 1.5), V2(4, 1.5)}
	expectFailure()
	far.Pts = []Vec2{V2(20, 0), V2(20, -10)}
	expectFailure()
	sk.Entities = []*Entity{line("a", V2(0, 0), V2(10, 10)), line("b", V2(10, 10), V2(0, 10)), line("c", V2(0, 10), V2(10, 0))}
	expectFailure()
}
