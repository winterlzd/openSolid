package cad

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func surfaceWire(id string, z float64, closed bool, points ...Vec2) *Sketch {
	s := &Sketch{ID: id, Name: id, Plane: PlaneXY()}
	s.Plane.Origin.Z = z
	if closed {
		points = append(slices.Clone(points), points[0])
	}
	for i := 1; i < len(points); i++ {
		s.Entities = append(s.Entities, &Entity{ID: id + string(rune('a'+i)), Kind: EntityLine, Pts: []Vec2{points[i-1], points[i]}})
	}
	return s
}

func roundWire(id string, z, r float64) *Sketch {
	s := surfaceWire(id, z, false)
	s.Entities = []*Entity{{ID: id + "r", Kind: EntityCircle, Pts: []Vec2{V2(1, 3)}, Radius: r}}
	return s
}

func requireSheet(t *testing.T, d *Document, b *BuildResult, loops int, area, tol float64) *SurfaceBody {
	t.Helper()
	if b.Error != "" || len(b.Warnings) > 0 || len(b.Surfaces) == 0 || b.Volume != 0 || len(b.Bodies) != 0 || len(b.BodyTess) != 0 {
		t.Fatalf("expected only surface geometry, got error %s warnings %v bodies %d surfaces %d volume %.4f", b.Error, b.Warnings, len(b.Bodies), len(b.Surfaces), b.Volume)
	}
	s := &b.Surfaces[len(b.Surfaces)-1]
	if s.BoundaryLoops != loops || s.BoundaryLength <= 0 || math.Abs(s.Area-area) > tol || s.ConsumedBy != "" {
		t.Fatalf("bad patch info %+v expected %d %.7g", *s, loops, area)
	}
	if d.CheckModel(b) == nil {
		t.Fatal("sheet considered solid")
	}
	for _, sm := range d.Summary(b) {
		if sm.Volume != 0 {
			t.Fatalf("surface %s has volume %g", sm.ID, sm.Volume)
		}
	}
	v := b.SurfaceDisplay(s.ID)
	if v.Volume != 0 || len(v.Positions) == 0 || len(v.Normals) != len(v.Positions) || len(v.Edges) == 0 || v.Area != s.Area {
		t.Fatal("missing open display edges or wrong volume", v.Volume, v.Area)
	}
	return s
}

func TestSurfaceHistoryAndTrim(t *testing.T) {
	a := surfaceWire("sk", 0, false, V2(-20, -10), V2(10, -10), V2(10, 20))
	a.Entities[0], a.Entities[1] = a.Entities[1], a.Entities[0]
	slices.Reverse(a.Entities[0].Pts)
	d := NewDocument()
	d.Sketches = []*Sketch{a}
	d.Features = []*Feature{{ID: "x", Op: "surface", Kind: FeatSurfaceExtrude, Depth: 24, SketchID: a.ID, Both: true, Depth2: 6}}
	r := d.RebuildFrom(nil)
	result := requireSheet(t, d, r, 1, 1800, 1e-7)
	if math.Abs(result.BoundaryLength-180) > 1e-6 {
		t.Fatal(result)
	}
	tr := &Feature{ID: "t", Op: "surface", Kind: FeatSurfaceTrim, SourceFeature: "x", TrimPlane: "Front", TrimOffset: 9}
	b, err := d.StageFeature(tr, false, r)
	if err != nil {
		t.Fatal(err)
	}
	requireSheet(t, d, b, 1, 900, 1e-7)
	if result.ConsumedBy != "" || b.Surface("x").ConsumedBy != "t" || b.Stats.Reused != 1 {
		t.Fatal("cache aliasing", result, b.Stats)
	}
	if len(d.Summary(b)[1].Parents) == 0 {
		t.Fatal("trim lost dependency")
	}
	b = d.RebuildFrom(b)
	requireSheet(t, d, b, 1, 900, 1e-7)
	if b.Surface("x").ConsumedBy != "t" || b.Stats.Reused != 2 {
		t.Fatal("reuse lost consumed state", b.Stats)
	}
	tr.TrimOffset = 6
	tr.Reverse = true
	b = d.RebuildFrom(b)
	requireSheet(t, d, b, 1, 720, 1e-7)
	if b.Stats.Reused != 1 {
		t.Fatal("unexpected reuse", b.Stats)
	}
	d.RollbackAfter = "x"
	b = d.RebuildFrom(b)
	requireSheet(t, d, b, 1, 1800, 1e-7)
	if len(b.Surfaces) != 1 || !b.RolledBack["t"] {
		t.Fatal("rollback")
	}
	d.RollbackAfter = ""
	data, err := d.Marshal()
	if err != nil || !strings.Contains(string(data), `"version": 13`) {
		t.Fatal("version", err)
	}
	cp, err := UnmarshalDocument(data)
	if err != nil {
		t.Fatal(err)
	}
	requireSheet(t, cp, cp.Rebuild(), 1, 720, 1e-7)
	nd, b, err := cp.ApplyDesign(DesignChange{Action: "set", Parameters: map[string]string{"x.depth": "32", "t.trimOffset": "-2mm"}})
	if err != nil {
		t.Fatal(err)
	}
	requireSheet(t, nd, b, 1, 240, 1e-7)
	trouble := []*Feature{
		{Kind: FeatSurfaceTrim, ID: "trim2", SourceFeature: "x", TrimPlane: "Front"},
		{Kind: FeatSurfaceTrim, ID: "trim2", SourceFeature: "t", TrimPlane: "Top", TrimOffset: 300},
		{Kind: FeatSurfaceTrim, ID: "trim2", SourceFeature: "t", TrimPlane: "unknown"},
		{Kind: FeatPattern, ID: "array", SourceFeature: "t", Count: 3, Spacing: V3(10, 0, 0)},
		{Kind: FeatSurfaceExtrude, SketchID: "sk", ID: "x", Depth: -2},
	}
	for _, f := range trouble {
		if _, err := cp.PreviewFeature(f); err == nil {
			t.Fatal("invalid surface accepted", *f)
		}
	}
}

func TestSurfaceClosedExtrusionClip(t *testing.T) {
	d := NewDocument()
	d.Sketches = []*Sketch{roundWire("c", 5, 20)}
	f := &Feature{ID: "cyl", Kind: FeatSurfaceExtrude, Depth: 40, Midplane: true, SketchID: "c"}
	d.Features = []*Feature{f}
	b := d.Rebuild()
	s := requireSheet(t, d, b, 2, 2*math.Pi*20*40, .51)
	if math.Abs(s.BoundaryLength-2*math.Pi*40) > .026 {
		t.Fatal(s)
	}
	if len(b.SurfaceDisplay(s.ID).FaceGroups) != 1 {
		t.Fatal("artificial cylinder seam")
	}
	f.Midplane = false
	f.Reverse = true
	b = d.Rebuild()
	v, w := b.Effects[f.ID].Bounds()
	if v.Z != -35 || w.Z != 5 {
		t.Fatal(v, w)
	}
	d.Features = append(d.Features, &Feature{ID: "cut", Kind: FeatSurfaceTrim, SourceFeature: f.ID, TrimPlane: "Right", TrimOffset: 1})
	b = d.Rebuild()
	requireSheet(t, d, b, 1, math.Pi*20*40, .26)
	min, _ := b.Effects["cut"].Bounds()
	if math.Abs(min.X-1) > 1e-7 {
		t.Fatal("wrong half-space", min)
	}
}

func TestSurfaceLoftSectionMatching(t *testing.T) {
	d := NewDocument()
	a, b, c := roundWire("a", 0, 20), roundWire("b", 30, 10), roundWire("c", 60, 20)
	b.Plane.YDir = V3(0, -1, 0)
	b.Entities[0].Pts[0] = V2(1, -3)
	d.Sketches = []*Sketch{a, b, c}
	f := &Feature{ID: "loft", Kind: FeatSurfaceLoft, ProfileSketchIDs: []string{"a", "b", "c"}}
	d.Features = []*Feature{f}
	res := d.Rebuild()
	requireSheet(t, d, res, 2, 2*math.Pi*30*math.Sqrt(1000), 1)
	p, q := V2(-10, -5), V2(10, 5)
	a = surfaceWire("a", 0, true, p, V2(10, -5), q, V2(-10, 5))
	b = surfaceWire("b", 30, true, q, V2(10, -5), p, V2(-10, 5))
	d.Sketches = []*Sketch{a, b}
	f.ProfileSketchIDs = []string{"a", "b"}
	res = d.Rebuild()
	requireSheet(t, d, res, 2, 1800, 1e-7)
	if len(res.SurfaceDisplay(f.ID).FaceGroups) != 4 {
		t.Fatal("missed sharp corners")
	}
	// Unequal counts. A circular seam must align with an actual corner.
	d.Sketches = []*Sketch{roundWire("a", 0, 9), b}
	res = d.Rebuild()
	if len(res.Surfaces) != 1 || res.Surfaces[0].BoundaryLoops != 2 || res.Surfaces[0].Area < 1700 {
		t.Fatal("round to rectangle", res.Warnings, res.Surfaces)
	}
	d.Sketches = []*Sketch{surfaceWire("a", 0, false, V2(0, 0), V2(20, 0)), surfaceWire("b", 10, false, V2(25, 0), V2(5, 0))}
	requireSheet(t, d, d.Rebuild(), 1, 200, 1e-7)
}

func TestSurfaceWireDiagnostics(t *testing.T) {
	p, q := V2(0, 0), V2(10, 0)
	arc := &Entity{Kind: EntityArc, Pts: []Vec2{p, q, V2(0, 10)}}
	arcWire := surfaceWire("a", 0, false, q, V2(10, -5))
	arcWire.Entities = append(arcWire.Entities, arc)
	d := NewDocument()
	d.Sketches = []*Sketch{arcWire}
	d.Features = []*Feature{{ID: "a1", Kind: FeatSurfaceExtrude, SketchID: "a", Depth: 30}}
	requireSheet(t, d, d.Rebuild(), 1, 30*(5+math.Pi*5), .06)
	cases := []*Sketch{
		surfaceWire("a", 0, false, p, q, p),
		surfaceWire("a", 0, false, p, q, V2(5, -10), V2(6, 10)),
		surfaceWire("a", 0, false, p, q, q),
		{ID: "a", Plane: PlaneXY(), Entities: []*Entity{{Kind: EntityPoint, Pts: []Vec2{p}}}},
		{ID: "a", Plane: PlaneXY(), Entities: []*Entity{arc, {Kind: EntityLine, Pts: []Vec2{V2(30, 0), V2(31, 0)}}}},
	}
	for i, s := range cases {
		d.Sketches = []*Sketch{s}
		res := d.Rebuild()
		if len(res.Surfaces) > 0 || d.Features[0].Error == "" {
			t.Fatal("invalid profile", i)
		}
	}
}

func TestSurfaceCoexistsWithSolid(t *testing.T) {
	d := NewDocument()
	d.Sketches = []*Sketch{roundWire("a", 0, 10)}
	d.Features = []*Feature{{ID: "s", Kind: FeatExtrude, SketchID: "a", Op: "boss", Depth: 10}}
	st := d.RebuildFrom(nil)
	v := st.Volume
	if v < 3000 {
		t.Fatal(v)
	}
	b, err := d.StageFeature(&Feature{ID: "x", Kind: FeatSurfaceExtrude, SketchID: "a", Depth: 70}, false, st)
	if err != nil || len(b.Surfaces) != 1 || len(b.Bodies) != 1 || b.Volume != v || st.Volume != v || len(st.Surfaces) != 0 {
		t.Fatal(err, st.Volume, b.Volume)
	}
}
