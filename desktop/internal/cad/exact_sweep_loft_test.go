package cad

import (
	"math"
	"slices"
	"testing"
)

func TestLegacyLoftCardinalsPreserveStations(t *testing.T) {
	pts := []Vec3{{3, 0, 0}, {4, 1, 8}, {-1, 5, 18}, {2, 4, 33}}
	for i, rows := range catmullRomCardinals([]float64{8, 10, 15}) {
		for _, u := range []float64{0, .125, .4, .75, 1} {
			v := 1 - u
			var p Vec3
			for j, k := range []float64{v * v * v, 3 * v * v * u, 3 * v * u * u, u * u * u} {
				p = p.Add(weightedLoftPoint(pts, rows[j]).Scale(k))
			}
			w := catmullRom3D(pts[max(0, i-1)], pts[i], pts[i+1], pts[min(len(pts)-1, i+2)], u)
			if p.Dist(w) > 1e-12 {
				t.Fatalf("span %d at %g: %v, want %v", i, u, p, w)
			}
		}
	}
}

func TestLegacyLoftPolygonCorrespondence(t *testing.T) {
	d := NewDocument()
	f := &Feature{Kind: FeatBoundary, Op: "cut"}
	for i := range 3 {
		p := PlaneXY()
		p.Origin.Z = float64(10 * i)
		r := float64(i + 2)
		s := makeAdvRectSketch(d, "profile", p, -r, -r, r, r)
		f.ProfileSketchIDs = append(f.ProfileSketchIDs, s.ID)
	}
	for _, k := range []FeatureKind{FeatLoft, FeatBoundary} {
		f.Kind = k
		step, err := d.exactLoft(f)
		if err != nil || step.Kind != exactRuledSolid || step.Values[3] != 2 {
			t.Fatalf("%s missing cut: %+v", k, err)
		}
		f.GuideSketchIDs = []string{"missing"}
		if _, err := d.exactLoft(f); err == nil {
			t.Fatal("accepted missing guide")
		}
		f.GuideSketchIDs = nil
	}
	s := makeAdvRectSketch(d, "off-grid corners", d.Sketches[2].Plane, -2, -1, 2, 1)
	f.ProfileSketchIDs[2] = s.ID
	if _, err := d.exactLoft(f); err == nil {
		t.Fatal("accepted legacy sampling which skips true corners")
	}
	f.ProfileSketchIDs[2] = d.Sketches[2].ID
	d.Sketches[2].Plane.Origin.Z = 10.1
	if _, err := d.exactLoft(f); err == nil {
		t.Fatal("accepted a cubic span reversing direction")
	}
}

func TestGuidedSweepLawAndGuards(t *testing.T) {
	d := NewDocument()
	sk := makeAdvCircleSketch(d, "profile", PlaneYZ(), 0, 0, 2)
	line := func(start, end Vec3) *Sketch3D {
		s := &Sketch3D{ID: d.NewID("sk"), Entities: []*Entity3D{{ID: d.NewID("e"), Kind: Entity3DLine, Pts: []Vec3{start, end}}}}
		d.Sketches3D = append(d.Sketches3D, s)
		return s
	}
	path := line(Vec3{}, V3(30, 0, 0))
	guide := line(V3(0, 3, 0), V3(30, 6, 0))
	f := Feature{Kind: FeatSweep, Op: "cut", SketchID: sk.ID, PathSketchID: path.ID, GuideSketchIDs: []string{guide.ID}, TwistDeg: 90}
	got, err := d.exactProfileSweep(&f)
	if err != nil {
		t.Fatal(err)
	}
	plain := f
	plain.EndScale, plain.GuideSketchIDs = 2, nil
	want, err := d.exactProfileSweep(&plain)
	if err != nil || !slices.Equal(got.Values, want.Values) || got.Kind != want.Kind || f.EndScale != 0 || len(f.GuideSketchIDs) != 1 {
		t.Fatalf("guide law: %v", err)
	}
	for _, mutate := range []func(*Feature){
		func(x *Feature) { x.GuideSketchIDs = []string{path.ID} },
		func(x *Feature) { x.GuideSketchIDs = []string{"absent"} },
		func(x *Feature) { x.GuideSketchIDs = []string{guide.ID, guide.ID} },
		func(x *Feature) { x.EndScale = 2 },
		func(x *Feature) { x.EndScale = math.NaN() },
		func(x *Feature) { x.BendRadius = 5 },
	} {
		bad := f
		mutate(&bad)
		if _, err := d.exactProfileSweep(&bad); err == nil {
			t.Fatalf("accepted incompatible guide parameters: %+v", bad)
		}
	}
	for _, p := range []Vec3{{30, 0, 0}, {30, -6, 0}, {30, 6, 1}} {
		guide.Entities[0].Pts[1] = p
		if _, err := d.exactProfileSweep(&f); err == nil {
			t.Fatalf("accepted non-affine or singular guide %v", p)
		}
	}
}

func TestPlanarCornerSweepRejectsLooseOrCollapsedLegs(t *testing.T) {
	d := NewDocument()
	s := makeAdvCircleSketch(d, "profile", PlaneYZ(), 0, 0, 2)
	a, b, c := Vec2{}, V2(20, 0), V2(20, 15)
	path := &Sketch{ID: d.NewID("s"), Plane: PlaneXY(), Entities: []*Entity{
		{ID: d.NewID("e"), Kind: EntityLine, Pts: []Vec2{a, b}},
		{ID: d.NewID("e"), Kind: EntityLine, Pts: []Vec2{c, b}},
	}}
	d.Sketches = append(d.Sketches, path)
	f := &Feature{Kind: FeatSweep, SketchID: s.ID, PathSketchID: path.ID}
	if _, err := d.exactProfileSweep(f); err != nil {
		t.Fatal(err)
	}
	for _, pts := range [][]Vec2{{c, b.Add(V2(0, 1e-5))}, {V2(20, 1), b}, {b, b}, {a, b}} {
		path.Entities[1].Pts = pts
		if _, err := d.exactProfileSweep(f); err == nil {
			t.Fatalf("accepted invalid leg %v", pts)
		}
	}
}

func TestSpatialArcSweepPreservesMajorArcAndRejectsBrokenChains(t *testing.T) {
	a, b, c := V3(10, 0, 0), V3(0, -10, 0), V3(0, 10, 0)
	arc := &Entity3D{Kind: Entity3DArc, Pts: []Vec3{a, b, c}}
	sk := &Sketch3D{Entities: []*Entity3D{arc}}
	spine := new(profileSpine)
	if err := spine.spatialPath(sk, 0, 1); err != nil || len(spine.moves) != 1 || math.Abs(spine.moves[0].angle-1.5*math.Pi) > 1e-12 || spine.moves[0].axis.Dist(V3(0, 0, -1)) > 1e-12 {
		t.Fatalf("major arc: %+v, %v", spine, err)
	}
	if err := new(profileSpine).spatialPath(sk, 0, 10); err == nil {
		t.Fatal("accepted profile reaching the axis")
	}
	for _, pts := range [][]Vec3{{a, b, a}, {a, V3(5, 5, 0), c}, {a, b}} {
		arc.Pts = pts
		if err := new(profileSpine).spatialPath(sk, 0, 1); err == nil {
			t.Fatalf("accepted degenerate arc %v", pts)
		}
	}
	arc.Pts = []Vec3{a, b, c}
	for _, pts := range [][]Vec3{{c, V3(0, 20, 0)}, {c.Add(V3(1e-4, 0, 0)), V3(10, 10, 0)}} {
		sk.Entities = []*Entity3D{arc, {Kind: Entity3DLine, Pts: pts}}
		if err := new(profileSpine).spatialPath(sk, 0, 1); err == nil {
			t.Fatalf("accepted non-tangent or loose junction %v", pts)
		}
	}
}
