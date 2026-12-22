package cad

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func TestProfileNamesSurviveTraversalAndReplacement(t *testing.T) {
	d := cacheFixture()
	d.Features = d.Features[:1]
	s := d.Sketches[0]
	before := d.RebuildFrom(nil)
	var side, edge TopoID
	for _, face := range before.BodyTess[0].FaceGroups {
		if face.Normal.X > 0.99 {
			side = face.ID
		}
	}
	for _, e := range before.BodyTess[0].EdgeGroups {
		if slices.Contains(e.FaceIDs[:], side) && slices.Contains(e.FaceIDs[:], "f1:cap_top") {
			edge = e.ID
		}
	}
	if side == "" || edge == "" || len(d.Features[0].ProfileNames) != 4 {
		t.Fatal(side, edge, d.Features[0].ProfileNames)
	}
	sketch := d.Sketches[1]
	sketch.Plane = AxisAlignedPlane(V3(48, 10, 6), V3(1, 0, 0))
	sketch.SupportRef.Face.TopoID = side
	d.RefAxes = []*RefAxis{{ID: "axis", Kind: "edge", EdgeID: edge}}
	// Move the right wall and rotate the traversal start.
	lines := rect(70, 32)
	s.Entities = append(lines[2:], lines[:2]...)
	after := d.RebuildFrom(before)
	verify := func(doc *Document, b *BuildResult) {
		t.Helper()
		face, err := ResolvePlanarFace(b.Bodies, side)
		if err != nil || math.Abs(face.Origin.X-70) > 1e-8 || face.Normal.X < .99 || math.Abs(doc.Sketch("pilot").Plane.Origin.X-70) > 1e-8 || len(b.Warnings) != 0 {
			t.Fatalf("wall %v, errors %v %v", face, err, b.Warnings)
		}
		upper, _, err := ResolveEdge(b.Bodies, edge)
		if err != nil || math.Abs(upper.Start.X-70) > 1e-8 || math.Abs(doc.RefAxes[0].Origin.X-70) > 1e-8 {
			t.Fatal("wrong edge", upper, err)
		}
	}
	verify(d, after)
	raw, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	cp, err := UnmarshalDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	verify(cp, cp.Rebuild())
	cp.Sketch("base").Entity("l2").ID = "replacement"
	lost := cp.Rebuild()
	if lost.SupportErrors["pilot"] == "" || lost.AxisErrors["axis"] == "" {
		t.Fatalf("rebound to replacement %v", lost.Warnings)
	}
	if _, err = ResolvePlanarFace(lost.Bodies, side); err == nil {
		t.Fatal("retired face ID reused")
	}
	if raw, err = cp.Marshal(); err != nil || !strings.Contains(string(raw), `"version": 18`) {
		t.Fatal(err)
	}
	reopened, err := UnmarshalDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	if back := reopened.Rebuild(); back.SupportErrors["pilot"] == "" {
		t.Fatal("reopen repaired missing reference silently")
	}
}

func TestProfileNamesCircleAndRevolve(t *testing.T) {
	for _, k := range []FeatureKind{FeatExtrude, FeatRevolve} {
		d := NewDocument()
		s := &Sketch{ID: "s", Plane: PlaneXY(), Entities: []*Entity{{ID: "one", Kind: EntityCircle, Pts: []Vec2{V2(10, 4)}, Radius: 2}, {ID: "two", Kind: EntityCircle, Pts: []Vec2{V2(25, 14)}, Radius: 1}}}
		f := &Feature{ID: "f", Kind: k, Depth: 7, Axis: "y", SketchID: s.ID}
		d.Sketches = []*Sketch{s}
		d.Features = []*Feature{f}
		before := d.RebuildFrom(nil)
		if len(f.ProfileNames) != 2 {
			t.Fatalf("%s missing source %v, %v", k, f.ProfileNames, before.Warnings)
		}
		names := f.ProfileNames
		slices.Reverse(s.Entities)
		s.Entity("two").Radius = 3
		after := d.RebuildFrom(before)
		if len(after.Warnings) > 0 {
			t.Fatal(after.Warnings)
		}
		for _, id := range names {
			a, b := before.Effects["f"].Faces[id], after.Effects["f"].Faces[id]
			if a.profileSource == "" || a.profileSource != b.profileSource {
				t.Fatal("surface identity shifted", k, a, b)
			}
		}
	}
}

func TestProfileRejectsDuplicateNames(t *testing.T) {
	d := cacheFixture()
	d.Rebuild()
	for k := range d.Features[0].ProfileNames {
		d.Features[0].ProfileNames[k] = "f1:side:0:0:0"
	}
	raw, _ := d.Marshal()
	if _, err := UnmarshalDocument(raw); err == nil {
		t.Fatal("duplicate profile names loaded")
	}
}

// A narrow annular sector joins short arc chords to longer ones. The length
// ratio used by the display heuristic must never create extra plane supports.
func TestExtrudedArcWallsFollowSketchAcrossChordCounts(t *testing.T) {
	d := NewDocument()
	s := &Sketch{ID: "rotor", Plane: PlaneXY()}
	f := &Feature{ID: "blade", Kind: FeatExtrude, Op: "boss", Depth: 4, SketchID: s.ID}
	d.Sketches, d.Features = []*Sketch{s}, []*Feature{f}
	setProfile := func(width float64) {
		a, b := V2(8, 0), V2(8+width, 0)
		c, e := V2(0, 8+width), V2(0, 8)
		s.Entities = []*Entity{
			{ID: "root", Kind: EntityArc, Pts: []Vec2{{}, e, a}, CW: true},
			{ID: "start", Kind: EntityArc, Pts: []Vec2{a.Add(b).Scale(.5), a, b}},
			{ID: "tip", Kind: EntityArc, Pts: []Vec2{{}, b, c}},
			{ID: "end", Kind: EntityArc, Pts: []Vec2{c.Add(e).Scale(.5), c, e}},
		}
	}
	var prior *BuildResult
	var ids map[string]TopoID
	for _, width := range []float64{1, 6, 1.1} {
		setProfile(width)
		if prior != nil {
			slices.Reverse(s.Entities)
		}
		b := d.RebuildFrom(prior)
		if len(b.Bodies) != 1 || len(b.Bodies[0].Faces) != 6 || len(f.ProfileNames) != 4 {
			t.Fatalf("width %v: %v, walls %v", width, b.Warnings, f.ProfileNames)
		}
		if ids == nil {
			ids = f.ProfileNames
		}
		for _, entity := range s.Entities {
			key := "5:rotor:arc:" + entity.ID
			wall := b.Bodies[0].Faces[ids[key]]
			if wall.Kind != SurfaceCylinder || wall.Planar || wall.profileSource != key || wall.Origin.Dist(s.Plane.ToWorld(entity.Pts[0])) > 1e-9 || math.Abs(wall.Radius-entity.RadiusAt()) > 1e-9 {
				t.Fatal(width, key, wall)
			}
		}
		prior = b
	}
}

func TestThinProfileKeepsBothWallIdentities(t *testing.T) {
	d := NewPresetPart("block")
	f := d.Features[0]
	b := d.Rebuild()
	f.Thin, f.ThinThickness = true, 2
	thin := d.RebuildFrom(b)
	if f.Error != "" || len(f.ProfileNames) != 12 {
		t.Fatal(f.Error, f.ProfileNames)
	}
	type wall struct{ p, n Vec3 }
	before := map[TopoID]wall{}
	for _, g := range thin.BodyTess[0].FaceGroups {
		if math.Abs(g.Normal.Z) < .01 {
			before[g.ID] = wall{g.Origin, g.Normal}
		}
	}
	if len(before) != 8 {
		t.Fatal("missing thin walls")
	}
	entities := d.Sketches[0].Entities
	d.Sketches[0].Entities = append(entities[2:], entities[:2]...)
	moved := d.RebuildFrom(thin)
	for id, w := range before {
		g, err := ResolvePlanarFace(moved.Bodies, id)
		if err != nil || g.Normal.Dot(w.n) < .99 || math.Abs(g.Origin.Sub(w.p).Dot(w.n)) > 1e-7 {
			t.Fatal("thin reference changed", id, err)
		}
	}
	f.Thin = false
	restored := d.RebuildFrom(moved)
	if f.Error != "" || math.Abs(restored.Volume-b.Volume) > 1e-6 {
		t.Fatal("failed to return to solid", f.Error)
	}
}
