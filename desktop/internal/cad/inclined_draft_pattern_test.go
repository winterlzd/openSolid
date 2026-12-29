package cad

import (
	"math"
	"testing"
)

func TestSketchPatternLiveLimit(t *testing.T) {
	d := NewDocument()
	s := sketchOnXY(rect(10, 8)...)
	points := &Sketch{ID: "sites", Plane: PlaneXY(), Entities: []*Entity{{ID: "target", Kind: EntityPoint, Pts: []Vec2{{X: 35}}}}}
	seed := &Feature{ID: "source", Kind: FeatExtrude, SketchID: s.ID, Op: "boss", EndCondition: "upToNext", Depth: 90}
	pattern := &Feature{ID: "copy", Kind: FeatSketchPattern, SketchID: points.ID, SourceFeature: seed.ID}
	d.Sketches, d.Features = []*Sketch{s, points}, []*Feature{seed, pattern}
	display := BoxMesh(V3(1, 1, 1), V3(2, 2, 2))
	if _, _, err := d.sketchPlacements(pattern, display, nil); err == nil {
		t.Fatal("missing live target accepted as blind depth or display centre")
	}
	if d.limitVersion(pattern) != 54 {
		t.Fatal("stale-depth reader permitted")
	}
	for _, g := range []float64{0., .2, -.4} {
		const h = 6.
		build := &BuildResult{nextLimits: map[string]*FaceRef{seed.ID: {SurfaceKind: SurfacePlane, Point: V3(0, 0, h), Normal: V3(0, g, 1).Unit()}}}
		// Column height over the rectangle is H = h-g*y.
		y := 4 - g*(64./12)/(h-4*g)
		want := V3(5, y, (h-g*y)/2)
		center, err := d.sketchAnchorAt(pattern, points.Plane, build)
		if err != nil || center.Dist(want) > 1e-9 {
			t.Fatalf("g=%g wrong centroid %v expected %v: %v", g, center, want, err)
		}
		items, err := d.patternPlacementsAt(pattern, build)
		if err != nil || len(items) != 1 || items[0].mat.Transform(center).Dist(V3(35, 0, want.Z)) > 1e-9 {
			t.Fatal("placement lost the solved plane", err)
		}
		if seed.EndCondition != "upToNext" || len(seed.TargetFaces) != 0 || seed.Depth != 90 {
			t.Fatal("computed next plane persisted as an edit")
		}
	}
	pattern.PatternOrigin = &Vec3{X: 2, Y: 6}
	items, err := d.patternPlacements(pattern)
	if err != nil || len(items) != 1 || math.Abs(items[0].mat.M[12]-33) > 1e-9 || d.limitVersion(pattern) != 0 {
		t.Fatal("explicit origin depends on live target", err)
	}
}

// Horizontal layers of the rectangular stock. A tangentially rounded end
// is one central strip, two side strips, and two pairs of quarter disks.
// Integrate the area and first moments up to y=(5-z)/.2 independently of
// any projected ellipse or moving-corner computation.
func generatorReference(k float64, rounded bool) (float64, Vec3) {
	const n = 65536
	var volume float64
	var sum Vec3
	for i := 0; i <= n; i++ {
		z := 6 * float64(i) / n
		d, y := k*z, (5-z)/.2
		bar := func(width, lo, hi float64) Vec2 {
			end := max(lo, min(hi, y))
			a := width * (end - lo)
			return V2(a, a*(lo+end)/2)
		}
		disk := func(center, radius, lo, hi float64) Vec2 {
			value := func(q float64) Vec2 {
				s := math.Sqrt(max(0, radius*radius-q*q))
				a := q*s + radius*radius*math.Asin(q/radius)
				return V2(a, center*a-2*s*s*s/3)
			}
			return value(max(lo, min(hi, y-center))).Sub(value(lo))
		}
		outer := bar(10+2*d, -d, 8+d)
		if rounded {
			r := 2 + d
			outer = bar(6, -d, 8+d).Add(bar(2*r, 2, 6)).Add(disk(2, r, -r, 0)).Add(disk(6, r, 0, r))
		}
		bore := disk(3, 1.2-d, -(1.2 - d), 1.2-d)
		w := float64(2 + 2*(i%2))
		if i == 0 || i == n {
			w = 1
		}
		w *= 6. / (3 * n)
		a := outer.X - bore.X
		volume += w * a
		sum = sum.Add(V3(5*outer.X-3*bore.X, outer.Y-bore.Y, z*a).Scale(w))
	}
	return volume, sum.Scale(1 / volume)
}

func TestInclinedGeneratorMoments(t *testing.T) {
	for _, rounded := range []bool{false, true} {
		for _, sign := range []float64{1, -1} {
			s := sketchOnXY(rect(10, 8)...)
			if rounded {
				s = roundedRectSketch("rounded", 10, 8, 2)
			}
			s.Entities = append(s.Entities, circle(V2(3, 3), 1.2))
			s.Plane = AxisAlignedPlane(V3(40, -5, 12), V3(1, 3, -2))
			axis := s.Plane.Normal().Scale(sign)
			n := axis.Add(s.Plane.YDir.Scale(.2)).Unit()
			seed := &Feature{ID: "source", Kind: FeatExtrude, Op: "boss", SketchID: s.ID, EndCondition: "offsetFromSurface",
				Draft: math.Atan(.1) * 180 / math.Pi, Reverse: sign < 0, Depth: .75,
				TargetFaces: []FaceRef{{Normal: n.Scale(-1), Point: s.Plane.Origin.Add(axis.Scale(5)).Add(n.Scale(.75))}}}
			vol, center := generatorReference(.1*sign, rounded)
			check := func(v float64, c Vec3) {
				t.Helper()
				got, err := extrusionAnchor(seed, s, s.Plane)
				want := s.Plane.ToWorld(V2(c.X, c.Y)).Add(axis.Scale(c.Z))
				if err != nil || got.Dist(want) > 1e-8 {
					t.Fatalf("rounded=%v sign=%g V=%.12g: centre %v expected %v: %v", rounded, sign, v, got, want, err)
				}
			}
			check(vol, center)
			// Add a detached sharp lens. The reference must be weighted
			// by actual trimmed volume, not by sketch area or face count.
			lens := lensSketch(10, 10, false)
			hole := circle(V2(.3, -.25), 1.7)
			hole.ID = "lensHole"
			for _, e := range append(lens.Entities, hole) {
				for i := range e.Pts {
					e.Pts[i].X += 25
				}
				s.Entities = append(s.Entities, e)
			}
			v, p := inclinedLensReference(.1*sign, 5, .2, V2(.3, -.25), 1.7)
			p.X += 25
			check(vol+v, center.Scale(vol).Add(p.Scale(v)).Scale(1/(vol+v)))
			seed.TargetFaces[0].Point = s.Plane.Origin.Add(axis.Scale(1))
			if _, err := extrusionAnchor(seed, s, s.Plane); err == nil {
				t.Fatal("accepted tilted plane crossing a generator")
			}
		}
	}
}
