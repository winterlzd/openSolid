package cad

import (
	"math"
	"testing"
)

func checkAdvancedBody(t *testing.T, d *Document, b *BuildResult, wantKind int32) {
	t.Helper()
	f := d.Features[len(d.Features)-1]
	if f.Error != "" || b.Error != "" || len(b.Bodies) != 1 || !CheckGeometry(b.Bodies).Valid {
		t.Fatalf("invalid %s %q %q %+v", f.Kind, f.Error, b.Error, CheckGeometry(b.Bodies))
	}
	summary, _ := d.ExactReadiness(b)
	plan, err := d.ExactHistory(b)
	if wantKind >= 0 {
		if err != nil || !summary.Ready || len(plan.Steps) != len(d.Features) || plan.Steps[len(plan.Steps)-1].Kind != wantKind {
			t.Fatalf("missing exact feature: %v %+v", err, summary)
		}
	} else if summary.Ready || summary.MeshOnlyCount != 1 || err == nil {
		t.Fatalf("advanced mesh was accepted by exact export: %+v", summary)
	}
	data, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	copyDoc, err := UnmarshalDocument(data)
	if err != nil {
		t.Fatal(err)
	}
	again := copyDoc.Rebuild()
	if copyDoc.Version != 19 || math.Abs(b.Volume-again.Volume) > 1e-6 || copyDoc.Feature(f.ID).Error != "" {
		t.Fatalf("roundtrip v%d volume %g vs %g %v", copyDoc.Version, b.Volume, again.Volume, again.Warnings)
	}
}

func advancedSolidBlock(t *testing.T) (*Document, *BuildResult) {
	t.Helper()
	d := NewDocument()
	s := makeAdvRectSketch(d, "Box", PlaneXY(), -20, -15, 20, 15)
	d.Features = append(d.Features, &Feature{ID: d.NewID("f"), Name: "Block", Kind: FeatExtrude, SketchID: s.ID, Op: "boss", Depth: 20})
	b := d.RebuildFrom(nil)
	if len(b.Bodies) != 1 || math.Abs(b.Volume-24000) > 1e-5 {
		t.Fatalf("block %v", b.Warnings)
	}
	return d, b
}

func TestShellRejectsConflictsAfterReplacement(t *testing.T) {
	d, b := advancedSolidBlock(t)
	var bottom, top TopoID
	for _, g := range b.BodyTess[0].FaceGroups {
		if g.Normal.Z < -.99 {
			bottom = g.ID
		}
		if g.Normal.Z > .99 {
			top = g.ID
		}
	}
	first := &Feature{ID: "moveEnd", Kind: FeatReplaceFace, TargetFaces: []FaceRef{{TopoID: bottom}}, MirrorPlane: "Front", Distance: 2}
	second := &Feature{ID: "moveAgain", Kind: FeatReplaceFace, TargetFaces: []FaceRef{{TopoID: bottom}}, MirrorPlane: "Front", Distance: 4}
	d.Features = append(d.Features, first, second)
	b = d.RebuildFrom(b)
	outcome := b.FaceDescendants(bottom)
	if len(b.Issues) != 0 || outcome.Status != TopoRefRemapped || second.TargetFaces[0].TopoID != bottom {
		t.Fatal(b.Issues, outcome)
	}
	live := outcome.NewTopoID
	for _, f := range []*Feature{
		{Kind: FeatShell, Thickness: 2, Faces: []FaceRef{{TopoID: bottom}, {TopoID: live}}},
		{Kind: FeatShell, Thickness: 2, Faces: []FaceRef{{TopoID: top}}, FaceThickness: map[string]float64{string(bottom): 3, string(live): 4}},
		{Kind: FeatShell, Thickness: 2, Faces: []FaceRef{{TopoID: live}}, FaceThickness: map[string]float64{string(bottom): 3}},
		{Kind: FeatReplaceFace, TargetFaces: []FaceRef{{TopoID: live}}, MirrorPlaneFace: &FaceRef{TopoID: bottom}, Distance: 1},
	} {
		f.ID = "conflict"
		d.Features = append(d.Features[:3], f)
		trial := d.RebuildFrom(b)
		if f.Error == "" || trial.Volume != b.Volume {
			t.Fatal(f, trial.Warnings)
		}
	}
}

func TestAdvancedSolidShell(t *testing.T) {
	d, b := advancedSolidBlock(t)
	var top, bottom, left string
	for _, fg := range b.BodyTess[0].FaceGroups {
		switch {
		case fg.Normal.Z > 0.9:
			top = string(fg.ID)
		case fg.Normal.Z < -0.9:
			bottom = string(fg.ID)
		case fg.Normal.X < -0.9:
			left = string(fg.ID)
		}
	}
	f := &Feature{ID: d.NewID("f"), Name: "Shell", Kind: FeatShell, Thickness: 2, Faces: []FaceRef{{TopoID: TopoID(top)}}, FaceThickness: map[string]float64{bottom: 4}}
	d.Features = append(d.Features, f)
	r := d.RebuildFrom(b)
	checkAdvancedBody(t, d, r, exactMultiShell)
	if math.Abs(r.Volume-(24000-36*26*16)) > 1e-4 {
		t.Fatalf("custom bottom: got %f", r.Volume)
	}
	repaired, trial, err := d.TrialReferenceRepair(f.ID, map[string]string{bottom: left}, r)
	if err != nil || repaired.Feature(f.ID).FaceThickness[left] != 4 || f.FaceThickness[bottom] != 4 || math.Abs(trial.Volume-(24000-34*26*18)) > 1e-4 {
		t.Fatalf("failed to reassign wall thickness: %v", err)
	}
	f.FaceThickness[left] = 3
	r = d.RebuildFrom(r)
	if f.Error != "" || r.Stats.Reused != 1 || math.Abs(r.Volume-(24000-35*26*16)) > 1e-4 {
		t.Fatalf("two overrides: got %f %v %v", r.Volume, r.Stats, r.Warnings)
	}
	cached := d.RebuildFrom(r)
	a, errA := d.ExactHistory(r)
	b2, errB := d.ExactHistory(cached)
	if errA != nil || errB != nil || cached.Stats.Reused != 2 || hashExactPlan(a) != hashExactPlan(b2) {
		t.Fatalf("cached selectors changed: %v, %v, %+v", errA, errB, cached.Stats)
	}
	f.ShellOutward = true
	r = d.RebuildFrom(r)
	checkAdvancedBody(t, d, r, exactMultiShell)
	if math.Abs(r.Volume-(45*34*24-24000)) > 1e-4 {
		t.Fatalf("outward: got %f", r.Volume)
	}
	for _, bad := range []map[string]float64{{top: 1}, {"missing": 1}, {bottom: 0}, {bottom: -1}, {bottom: 20}} {
		f.ShellOutward = false
		f.FaceThickness = bad
		r = d.RebuildFrom(r)
		if f.Error == "" || math.Abs(r.Volume-b.Volume) > 1e-6 {
			t.Fatalf("invalid shell accepted: %v %v", bad, r.Warnings)
		}
	}
}

func TestMultiShellRecordsIdentifiableBodyScope(t *testing.T) {
	d, _ := advancedSolidBlock(t)
	sk := makeAdvRectSketch(d, "Other", PlaneXY(), 50, 0, 80, 30)
	d.Features = append(d.Features, &Feature{ID: d.NewID("f"), Kind: FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 20})
	base := d.Features[0].ID
	f := &Feature{ID: d.NewID("f"), Kind: FeatShell, Thickness: 2, Faces: []FaceRef{{TopoID: TopoID(base + ":cap_top")}}, FaceThickness: map[string]float64{base + ":cap_bot": 4}}
	d.Features = append(d.Features, f)
	b := d.Rebuild()
	if f.Error != "" || len(b.Bodies) != 2 || !CheckGeometry(b.Bodies).Valid || math.Abs(b.Volume-(9024+30*30*20)) > 1e-4 {
		t.Fatalf("multi-body preview failed: %s %v %v", f.Error, b.Warnings, b.Volume)
	}
	if summary, _ := d.ExactReadiness(b); !summary.Ready || summary.MeshOnlyCount != 0 {
		t.Fatalf("multi-body shell missing: %+v", summary)
	}
	plan, err := d.ExactHistory(b)
	if err != nil || len(plan.Steps) != 3 || plan.Steps[2].Kind != exactScopedBodies || plan.Steps[2].Values[2] != float64(exactMultiShell) {
		t.Fatal("missing selection for multi-body shell", err)
	}
}

func TestAdvancedSolidStationFillet(t *testing.T) {
	d, b := advancedSolidBlock(t)
	f := &Feature{ID: d.NewID("f"), Name: "Variable", Kind: FeatFillet, FilletType: "variable", RadiusStations: []float64{1, 2, 1, 3}}
	d.Features = append(d.Features, f)
	for _, edge := range b.BodyTess[0].EdgeGroups {
		f.Edges = []EdgeRef{{TopoID: edge.ID}}
		r := d.RebuildFrom(b)
		if f.Error != "" {
			t.Errorf("edge %s: %s", edge.ID, f.Error)
			continue
		}
		if r.Volume > b.Volume-5 || r.Volume < b.Volume-150 {
			t.Errorf("unexpected volume: %v tool %v edge %v", r.Volume, r.Effects[f.ID].Volume(), edge.ID)
		}
	}
	checkAdvancedBody(t, d, d.RebuildFrom(b), exactStationFillet)
	for _, bad := range [][]float64{{1}, {1, 0, 2}, {1, -1}, {1, 50}, make([]float64, 17)} {
		f.RadiusStations = bad
		r := d.RebuildFrom(b)
		if f.Error == "" || math.Abs(r.Volume-b.Volume) > 1e-6 {
			t.Fatalf("invalid radius law accepted: %v %v", bad, r.Warnings)
		}
	}
}

func TestStationFilletExactScope(t *testing.T) {
	t.Run("non-perpendicular planar faces", func(t *testing.T) {
		d := NewDocument()
		s := &Sketch{ID: d.NewID("sk"), Plane: PlaneXY()}
		pts := []Vec2{V2(0, 0), V2(30, 0), V2(18, 20)}
		for i, a := range pts {
			s.Entities = append(s.Entities, &Entity{
				ID: d.NewID("e"), Kind: EntityLine, Pts: []Vec2{a, pts[(i+1)%len(pts)]},
			})
		}
		d.Sketches = []*Sketch{s}
		d.Features = []*Feature{{ID: d.NewID("f"), Kind: FeatExtrude, SketchID: s.ID, Op: "boss", Depth: 20}}
		b := d.Rebuild()
		for _, e := range b.BodyTess[0].EdgeGroups {
			if math.Abs(e.End.Z-e.Start.Z) < 19.9 {
				continue
			}
			d.Features = append(d.Features, &Feature{ID: d.NewID("f"), Kind: FeatFillet, FilletType: "variable",
				RadiusStations: []float64{1, 1.5, 2}, Edges: []EdgeRef{{TopoID: e.ID}}})
			checkAdvancedBody(t, d, d.RebuildFrom(b), exactStationFillet)
			return
		}
		t.Fatal("fixture has no vertical edge")
	})
	t.Run("legacy fillet parameters", func(t *testing.T) {
		d, b := advancedSolidBlock(t)
		e := b.BodyTess[0].EdgeGroups[0]
		f := &Feature{ID: d.NewID("f"), Kind: FeatFillet, FilletType: "variable",
			RadiusStart: 1, RadiusMid: 2, RadiusEnd: 3, Edges: []EdgeRef{{TopoID: e.ID}}}
		d.Features = append(d.Features, f)
		b = d.RebuildFrom(b)
		if summary, _ := d.ExactReadiness(b); f.Error != "" || !summary.Ready {
			t.Fatalf("legacy quadratic was not rebuilt: %q %+v", f.Error, summary)
		}
	})
}

func TestAdvancedSolidSweep(t *testing.T) {
	d := NewDocument()
	s := makeAdvRectSketch(d, "Square", PlaneXY(), -2, -2, 2, 2)
	path := &Sketch{ID: d.NewID("sk"), Name: "Path", Plane: PlaneYZ(), Entities: []*Entity{{ID: d.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(-30, 0)}}}}
	d.Sketches = append(d.Sketches, path)
	f := &Feature{ID: d.NewID("f"), Name: "Sweep", Kind: FeatSweep, Op: "boss", SketchID: s.ID, PathSketchID: path.ID, EndScale: 2}
	d.Features = append(d.Features, f)
	r := d.RebuildFrom(nil)
	checkAdvancedBody(t, d, r, exactRuledSolid)
	const expected = 16 * 30 * 7 / 3
	if math.Abs(r.Volume-expected) > 1e-5 {
		t.Fatalf("frustum got %f", r.Volume)
	}
	f.TwistDeg = 180
	r = d.RebuildFrom(r)
	checkAdvancedBody(t, d, r, exactRuledSolid)
	t.Logf("twisted square mesh volume %.6f, analytic %.6f", r.Volume, float64(expected))
	if math.Abs(r.Volume-expected) > 0.0005*expected || len(r.Bodies[0].Verts) < 4*61 {
		t.Fatalf("twist volume %f vertices %d", r.Volume, len(r.Bodies[0].Verts))
	}
	m, err := SweepAlongPoints3D(s, []Vec3{V3(0, 0, 0), V3(0, 0, 30)}, false, SweepOptions{EndScale: 2, TwistDeg: 180})
	if err != nil || math.Abs(m.Volume()-r.Volume) > 1e-6 {
		t.Fatalf("3D sweep failed %v", err)
	}
	f.TwistDeg = -180
	if flipped := d.Rebuild(); f.Error != "" || math.Abs(flipped.Volume-r.Volume) > 1e-6 {
		t.Fatalf("opposite twists differ: %g / %g", flipped.Volume, r.Volume)
	}
	for _, bad := range []float64{-1, 0.001, 101} {
		f.EndScale = bad
		r = d.RebuildFrom(r)
		if f.Error == "" || len(r.Bodies) != 0 {
			t.Fatalf("invalid scale %g accepted", bad)
		}
	}
}

func TestExactStraightSweepLimits(t *testing.T) {
	d := NewDocument()
	profile := makeAdvRectSketch(d, "Square", PlaneXY(), -2, -2, 2, 2)
	path := &Sketch{ID: d.NewID("sk"), Name: "Path", Plane: PlaneYZ(),
		Entities: []*Entity{{ID: d.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(-30, 0)}}}}
	d.Sketches = append(d.Sketches, path)
	f := &Feature{ID: d.NewID("f"), Kind: FeatSweep, Op: "boss", EndScale: 2,
		SketchID: profile.ID, PathSketchID: path.ID}
	d.Features = []*Feature{f}
	if _, err := d.exactStraightSweep(f); err != nil {
		t.Fatal(err)
	}
	// These remain usable by the mesh preview but cannot be promoted
	// merely because sampled endpoints happen to lie on a straight line.
	path.Entities[0].Pts[1] = V2(-30, 4)
	if _, err := d.exactStraightSweep(f); err == nil {
		t.Fatal("accepted a path oblique to the input plane")
	}
	path.Entities[0].Pts[1] = V2(-10, 0)
	path.Entities = append(path.Entities, &Entity{ID: d.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(-10, 0), V2(-30, 0)}})
	if _, err := d.exactStraightSweep(f); err == nil {
		t.Fatal("accepted a multi-segment path as a single line")
	}
	path.Entities = path.Entities[:1]
	profile.Entities = append(profile.Entities, &Entity{ID: d.NewID("e"), Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: .5})
	if _, err := d.exactStraightSweep(f); err == nil {
		t.Fatal("accepted a section with a hole as a single loop")
	}
}

func TestAdvancedSolidLoft(t *testing.T) {
	d := NewDocument()
	p := PlaneXY()
	s := makeAdvCircleSketch(d, "Start", p, 0, 0, 10)
	p.Origin.Z = 25
	end := makeAdvCircleSketch(d, "End", p, 0, 0, 5)
	f := &Feature{ID: d.NewID("f"), Name: "Loft", Kind: FeatLoft, Op: "boss", ProfileSketchIDs: []string{s.ID, end.ID}}
	d.Features = append(d.Features, f)
	for mode, want := range map[string]float64{"normal": 10 - 5*0.15625, "curvature": 10 - 5*0.103515625} {
		f.LoftContinuity = mode
		r := d.RebuildFrom(nil)
		checkAdvancedBody(t, d, r, exactCircularLoft)
		found := false
		for _, v := range r.Bodies[0].Verts {
			if math.Abs(v.Z-6.25) < 1e-5 {
				found = true
				if math.Abs(math.Hypot(v.X, v.Y)-want) > 1e-5 {
					t.Fatalf("unexpected %s section: %v", mode, v)
				}
			}
		}
		if !found {
			t.Fatal("missing intermediate section")
		}
	}
	before := d.Rebuild().Volume
	end.Plane.YDir = end.Plane.YDir.Scale(-1)
	if after := d.Rebuild(); f.Error != "" || math.Abs(after.Volume-before) > 1e-6 {
		t.Fatalf("reversing a circular plane changed the volume %g -> %g %v", before, after.Volume, after.Warnings)
	}
	for _, bad := range []Plane{PlaneXY(), PlaneYZ()} {
		end.Plane = bad
		if r := d.Rebuild(); f.Error == "" || len(r.Bodies) != 0 {
			t.Fatalf("invalid profiles accepted %v", bad)
		}
	}
}

func TestControlledLoftExactScope(t *testing.T) {
	d := NewDocument()
	a := makeAdvCircleSketch(d, "A", PlaneXY(), 0, 0, 10)
	p := PlaneXY()
	p.Origin.Z = 25
	b := makeAdvCircleSketch(d, "B", p, 0, 0, 5)
	f := &Feature{ID: d.NewID("f"), Kind: FeatLoft, Op: "boss", LoftContinuity: "curvature", ProfileSketchIDs: []string{a.ID, b.ID}}
	d.Features = append(d.Features, f)
	base := d.RebuildFrom(nil)
	// The local axes of a circular sketch are arbitrary. A second sketch
	// rotated by a fraction of one tessellation segment cannot twist the loft.
	b.Plane.XDir, b.Plane.YDir = V3(.8, .6, 0), V3(-.6, .8, 0)
	rotated := d.RebuildFrom(base)
	checkAdvancedBody(t, d, rotated, exactCircularLoft)
	if math.Abs(base.Volume-rotated.Volume) > 1e-7 {
		t.Fatalf("rotating circle axes changed the preview: %v vs %v", base.Volume, rotated.Volume)
	}
	b.Plane.Origin.X = 1
	moved := d.RebuildFrom(rotated)
	checkAdvancedBody(t, d, moved, exactRuledSolid)
	b.Plane.Origin.X = 0
	f.LoftContinuity = ""
	if cap := ClassifyFeature(d, nil, f, false, false); cap.Tier != ExactSupportMeshOnly {
		t.Fatal("legacy circular seams must not be silently realigned")
	}
	b.Plane = p
	if cap := ClassifyFeature(d, nil, f, false, false); cap.Tier != ExactSupportExact {
		t.Fatalf("aligned legacy loft missing: %+v", cap)
	}
	f.LoftContinuity = "normal"
	f.GuideSketchIDs = []string{"guide"}
	if _, err := d.exactLoft(f); err == nil {
		t.Fatal("ignored guide")
	}
	f.GuideSketchIDs = nil
	b.Entities = append(b.Entities, &Entity{ID: d.NewID("e"), Kind: EntityCircle, Radius: 1, Pts: []Vec2{V2(0, 0)}})
	if _, err := d.exactLoft(f); err == nil {
		t.Fatal("ignored inner loop")
	}
}
