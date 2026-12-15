package cad

import (
	"math"
	"testing"
)

func checkAdvancedBody(t *testing.T, d *Document, b *BuildResult) {
	t.Helper()
	f := d.Features[len(d.Features)-1]
	if f.Error != "" || b.Error != "" || len(b.Bodies) != 1 || !CheckGeometry(b.Bodies).Valid {
		t.Fatalf("invalid %s %q %q %+v", f.Kind, f.Error, b.Error, CheckGeometry(b.Bodies))
	}
	if summary, _ := d.ExactReadiness(b); summary.Ready || summary.MeshOnlyCount != 1 {
		t.Fatalf("unexpected exact capability %+v", summary)
	}
	if _, err := d.ExactHistory(b); err == nil {
		t.Fatal("advanced mesh was accepted by exact export")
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
	checkAdvancedBody(t, d, r)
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
	f.ShellOutward = true
	r = d.RebuildFrom(r)
	checkAdvancedBody(t, d, r)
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
	checkAdvancedBody(t, d, d.RebuildFrom(b))
	for _, bad := range [][]float64{{1}, {1, 0, 2}, {1, -1}, {1, 50}, make([]float64, 17)} {
		f.RadiusStations = bad
		r := d.RebuildFrom(b)
		if f.Error == "" || math.Abs(r.Volume-b.Volume) > 1e-6 {
			t.Fatalf("invalid radius law accepted: %v %v", bad, r.Warnings)
		}
	}
}

func TestAdvancedSolidSweep(t *testing.T) {
	d := NewDocument()
	s := makeAdvRectSketch(d, "Square", PlaneXY(), -2, -2, 2, 2)
	path := &Sketch{ID: d.NewID("sk"), Name: "Path", Plane: PlaneYZ(), Entities: []*Entity{{ID: d.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(-30, 0)}}}}
	d.Sketches = append(d.Sketches, path)
	f := &Feature{ID: d.NewID("f"), Name: "Sweep", Kind: FeatSweep, Op: "boss", SketchID: s.ID, PathSketchID: path.ID, EndScale: 2}
	d.Features = append(d.Features, f)
	r := d.RebuildFrom(nil)
	checkAdvancedBody(t, d, r)
	const expected = 16 * 30 * 7 / 3
	if math.Abs(r.Volume-expected) > 1e-5 {
		t.Fatalf("frustum got %f", r.Volume)
	}
	f.TwistDeg = 180
	r = d.RebuildFrom(r)
	checkAdvancedBody(t, d, r)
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
		checkAdvancedBody(t, d, r)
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
