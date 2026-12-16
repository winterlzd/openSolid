package cad

import (
	"bytes"
	"math"
	"slices"
	"testing"
)

func newSplineLoft(sheets bool, sk ...*Sketch) (*Document, *Feature) {
	d := NewDocument()
	d.Sketches = sk
	f := &Feature{ID: "natural", Kind: FeatLoft, Op: "boss", LoftContinuity: "natural"}
	if sheets {
		f.Kind = FeatSurfaceLoft
		f.Op = "surface"
	}
	for _, s := range sk {
		f.ProfileSketchIDs = append(f.ProfileSketchIDs, s.ID)
	}
	d.Features = []*Feature{f}
	return d, f
}

func TestNaturalLoftNonuniform(t *testing.T) {
	a := circleSketch("a", -5, 0, 0, 6)
	b := circleSketch("b", 2, 3, 1, 10)
	c := circleSketch("c", 23, -1, -2, 7)
	d, f := newSplineLoft(false, a, b, c)
	r := d.Rebuild()
	if r.Error != "" || len(r.Bodies) != 1 {
		t.Fatal(r.Error, r.Warnings)
	}
	plan, err := d.ExactHistory(r)
	if err != nil || len(plan.Steps) != 1 || plan.Steps[0].Kind != 14 || plan.Steps[0].Values[0] != 6 {
		t.Fatal(err)
	}
	loft, err := d.surfaceSections(f)
	if err != nil {
		t.Fatal(err)
	}
	patches := loft.interpolation.patches
	if len(patches) != 8 {
		t.Fatal(len(patches))
	}
	// Independent solution for three non-uniform stations. M is the
	// second derivative at the middle section, endpoints have M=0.
	spline := func(a, b, c, t float64, right bool) float64 {
		m := 3 * ((c-b)/21 - (b-a)/7) / 28
		if right {
			return b*(1-t) + c*t + m*21*21*(math.Pow(1-t, 3)-(1-t))/6
		}
		return a*(1-t) + b*t + m*7*7*(t*t*t-t)/6
	}
	for i := 0; i < 4; i++ {
		p, q := patches[i], patches[i+4]
		for _, u := range []float64{0, .2, .5, .79, 1} {
			var d0, d1 [3]Vec3
			x, _ := p.differential(u, 1, &d0)
			y, _ := q.differential(u, 0, &d1)
			if x.Point.Dist(y.Point) > 1e-10 || x.DV.Scale(3).Dist(y.DV) > 1e-9 || d0[2].Scale(9).Dist(d1[2]) > 1e-9 || x.Normal.Dist(y.Normal) > 1e-10 || math.Abs(x.Mean-y.Mean) > 1e-10 {
				t.Fatal(x, y, d0, d1)
			}
			for _, v := range []float64{0, .05, .22, .3, .6, .91, 1} {
				for k, s := range []splinePatch{p, q} {
					z := -5 + 7*v
					if k == 1 {
						z = 2 + 21*v
					}
					center := V3(spline(0, 3, -1, v, k == 1), spline(0, 1, -2, v, k == 1), z)
					radius := spline(6, 10, 7, v, k == 1)
					val, err := s.at(u, v)
					if err != nil || math.Abs(val.Point.Z-z) > 1e-10 || math.Abs(val.Point.Dist(center)-radius) > 1e-9 {
						t.Fatal(i, k, u, v, val, err)
					}
				}
			}
		}
	}
	raw, err := d.Marshal()
	if err != nil || !bytes.Contains(raw, []byte(`"version": 24`)) {
		t.Fatal(err)
	}
	if _, err := UnmarshalDocument(bytes.Replace(raw, []byte(`"version": 24`), []byte(`"version": 23`), 1)); err == nil {
		t.Fatal("v23 allowed natural loft")
	}
	cp, err := UnmarshalDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	other := cp.Rebuild()
	if other.Error != "" || math.Abs(other.Volume-r.Volume) > 1e-8 {
		t.Fatal(other.Error, other.Volume)
	}
	slices.Reverse(f.ProfileSketchIDs)
	rev := d.RebuildFrom(r)
	if rev.Error != "" || math.Abs(rev.Volume-r.Volume) > 1e-7 {
		t.Fatal(rev.Error, r.Volume, rev.Volume)
	}
}

func TestNaturalLoftTiltAndMixedProfiles(t *testing.T) {
	for _, startSquare := range []bool{false, true} {
		a, b, c := circleSketch("a", 0, 0, 0, 8), circleSketch("b", 12, 1, 1, 10), circleSketch("c", 30, 0, 0, 7)
		if startSquare {
			a = squareSketch("a", 0, 8)
		}
		b.Plane = PlaneFromNormal(V3(2, 0, 12), V3(-.15, 0, 1))
		c.Plane = PlaneFromNormal(V3(5, 1, 30), V3(.2, .1, 1))
		d, f := newSplineLoft(false, a, b, c)
		r := d.Rebuild()
		if r.Error != "" || len(r.Bodies) != 1 || r.Volume < 1000 {
			t.Fatal(startSquare, r.Error, r.Warnings)
		}
		top := r.Effects[f.ID].Faces[makeFaceID(f.ID, "cap_top")]
		if !top.Planar || top.Normal.Dist(c.Plane.Normal()) > 1e-10 {
			t.Fatal(top)
		}
		if _, err := d.ExactHistory(r); err != nil {
			t.Fatal(err)
		}
		b.Plane = PlaneFromNormal(V3(0, 0, 1), V3(1, 0, 1))
		if d.Rebuild().Error == "" && f.Error == "" {
			t.Fatal("accepted crossing")
		}
	}
}

func TestNaturalOpenLoftMixedSections(t *testing.T) {
	a := surfaceWire("a", 0, false, V2(0, 0), V2(8, 0))
	b := surfaceWire("b", 13, false)
	b.Entities = []*Entity{{ID: "arc", Kind: EntityArc, Pts: []Vec2{{4, -5}, {8, 0}, {0, 0}}}}
	c := surfaceWire("c", 20, false)
	c.Entities = []*Entity{{ID: "cubic", Kind: EntitySpline, Pts: []Vec2{{0, 0}, {2, 2}, {5, 1}, {8, 0}}}}
	d, f := newSplineLoft(true, a, b, c)
	r := d.Rebuild()
	requireExactPatch(t, d, r)
	loft, err := d.surfaceSections(f)
	if err != nil || loft.approx {
		t.Fatal(err)
	}
	count := len(loft.breaks) - 1
	u, _, err := loft.samples()
	if err != nil {
		t.Fatal(err)
	}
	mesh := r.Effects[f.ID]
	slicesPerSpan := (len(mesh.Verts)/len(u) - 1) / 2
	// Mesh points must be evaluations of the actual rational patches,
	// including the intermediate arc and the unequal station distances.
	for k, x := range u {
		idx := 0
		for idx+1 < count && x > loft.breaks[idx+1] {
			idx++
		}
		tLocal := (x - loft.breaks[idx]) / (loft.breaks[idx+1] - loft.breaks[idx])
		for span := range 2 {
			for j := 0; j <= slicesPerSpan; j++ {
				q, err := loft.interpolation.patches[span*count+idx].at(tLocal, float64(j)/float64(slicesPerSpan))
				want := mesh.Verts[(span*slicesPerSpan+j)*len(u)+k]
				if err != nil || q.Point.Dist(want) > 1e-9 {
					t.Fatal(k, span, j, q.Point, want, err)
				}
				if span == 0 && j == slicesPerSpan && math.Abs(q.Point.Dist(V3(4, -5, 13))-math.Sqrt(41)) > 1e-9 {
					t.Fatal("lost arc", q)
				}
			}
		}
	}
	for _, bad := range []func(*Feature){
		func(q *Feature) { q.Kind = FeatLoft; q.Op = "boss" },
		func(q *Feature) { q.GuideSketchIDs = []string{"a"} },
		func(q *Feature) { q.Ruled = true },
		func(q *Feature) { q.LoftContinuity = "normal" },
		func(q *Feature) { q.ProfileSketchIDs = []string{"a", "c", "b"} },
		func(q *Feature) { q.ProfileSketchIDs = []string{"a", "b", "b"} },
	} {
		trial := *f
		bad(&trial)
		if _, err := d.PreviewFeature(&trial); err == nil {
			t.Fatalf("accepted %+v", trial)
		}
	}
}

func TestNaturalLoftNarrowNeck(t *testing.T) {
	// Set the minimum between two preview rings. The smaller case has
	// two true singular circles but all 25 sampled radii are positive.
	const u = .23
	const h = 16.
	const slope = -h * (1.5*u - .75*u*u)
	for _, delta := range []float64{-.00001, 0, .0001} {
		b := -slope*u - h*(.75*u*u-.25*u*u*u) + delta
		for j := range 25 {
			x := float64(j) / 24
			if r := b + slope*x + h*(.75*x*x-.25*x*x*x); r <= 0 {
				t.Fatal(j, r)
			}
		}
		d, f := newSplineLoft(false,
			circleSketch("a", 0, 0, 0, b+h/2-slope),
			circleSketch("b", 10, 0, 0, b),
			circleSketch("c", 20, 0, 0, b+h/2+slope))
		_, err := d.surfaceSections(f)
		if (err == nil) != (delta > 0) {
			t.Fatal(delta, err)
		}
	}
}

func TestNaturalLoftStationLimit(t *testing.T) {
	var profiles []*Sketch
	for i := range 17 {
		z := float64(i*i + i)
		profiles = append(profiles, circleSketch(string(rune('a'+i)), z, 1e5+z/4, 0, 6+.01*z))
	}
	d, f := newSplineLoft(false, profiles[:16]...)
	r := d.Rebuild()
	if r.Error != "" || len(r.Bodies) != 1 {
		t.Fatal(r.Error, r.Warnings)
	}
	q, n, err := d.EvaluateSurface(f.ID, 59, 1, 1)
	if err != nil || n != 60 || math.Abs(q.Point.Z-240) > 1e-9 {
		t.Fatal(q, n, err)
	}
	d, f = newSplineLoft(false, profiles...)
	if _, err := d.surfaceSections(f); err == nil {
		t.Fatal("accepted 17 profiles")
	}
}

func TestSmallTiltPreservesSupportAndReference(t *testing.T) {
	origin := V3(21, -15, 8)
	for _, axis := range []Vec3{V3(1, 0, 0), V3(0, 1, 0), V3(0, 0, 1), V3(-1, 0, 0), V3(0, -1, 0), V3(0, 0, -1)} {
		old := AxisAlignedPlane(ProjectWorldOriginOntoPlane(origin, axis), axis)
		for _, angle := range []float64{1e-7, .002, .012} {
			n := axis.Add(old.XDir.Scale(angle)).Unit()
			for _, p := range []Plane{AxisAlignedPlane(origin, n), projectSketchPlaneOnto(old, origin, n)} {
				if p.Normal().Dist(n) > 1e-13 || p.XDir.Dot(old.XDir) < .9999 || math.Abs(p.ToWorld(V2(1000, -2000)).Sub(origin).Dot(n)) > 1e-10 {
					t.Fatal(n, p)
				}
			}
		}
	}
}
