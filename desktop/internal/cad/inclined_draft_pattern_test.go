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
