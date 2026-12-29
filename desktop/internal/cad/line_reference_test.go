package cad

import (
	"math"
	"testing"
)

// Both the reference fraction and the sketch constraint index a directed
// edge. Nearest-end and dot-product guesses can both switch ends under a
// single large change, even on a rectangular pad.
func TestStraightEdgeNamedOrigin(t *testing.T) {
	d := NewDocument()
	s := &Sketch{ID: "square", Plane: PlaneXY(), Entities: rect(12, 6)}
	d.Sketches = []*Sketch{s}
	d.Features = []*Feature{{ID: "box", Kind: FeatExtrude, Op: "boss", Depth: 4, SketchID: s.ID}}
	b := d.Rebuild()
	var e EdgeGroup
	for _, edge := range b.BodyTess[0].EdgeGroups {
		if edge.Start.Z > 3.9 && edge.Start.Y > 5.9 && math.Abs(edge.Start.X-edge.End.X) > 11.9 {
			e = edge
			break
		}
	}
	a, z := namedEnds(b.BodyTess[0], nil, e)
	if e.ID == "" || a == "" || z == "" {
		t.Fatal(e.ID, a, z)
	}
	r := .25
	id, b, err := d.StageDatum(DatumInput{Kind: "edge", EdgeID: e.ID, Fraction: &r}, b)
	if err != nil {
		t.Fatal(err)
	}
	vertex, b, err := d.StageDatum(DatumInput{Kind: "vertex", Refs: []string{string(a)}}, b)
	if err != nil {
		t.Fatal(err)
	}
	target := &Sketch{ID: "flat", Plane: PlaneXY()}
	d.Sketches = append(d.Sketches, target)
	ids, err := d.ProjectEntities(target, b.Bodies, []EdgeRef{{TopoID: e.ID}, {TopoID: e.ID, Endpoint: "start"}}, nil)
	if err != nil || len(ids) != 2 {
		t.Fatal(ids, err)
	}
	target.Entities = append(target.Entities, &Entity{ID: "pin", Kind: EntityPoint, Pts: []Vec2{target.Entities[0].Pts[0]}})
	target.Constraints = []*Constraint{{ID: "c", Kind: Coincident, A: PointRef{Entity: "pin"}, B: PointRef{Entity: ids[0]}, Driving: true}}
	var start, end Vec3
	check := func() {
		t.Helper()
		if len(b.PointErrors)+len(b.SupportErrors)+len(b.Issues) != 0 {
			t.Fatal(b.PointErrors, b.SupportErrors, b.Issues)
		}
		p, q := d.RefPointByID(id), d.RefPointByID(vertex)
		if p.StartVertexID != a || p.VertexID != "" || q.VertexID != a || q.AfterID != "box" {
			t.Fatal(p, q)
		}
		assertMeasureVec3Near(t, "quarter", p.Pos, start.Add(end.Sub(start).Scale(r)), 1e-8)
		assertMeasureVec3Near(t, "vertex", q.Pos, start, 1e-8)
		projected := d.Sketch("flat")
		line := projected.Entity(ids[0])
		if line.Projection.StartVertexID != a || line.Pts[1].Dist(projected.Plane.ToLocal(end)) > 1e-8 {
			t.Fatal(line)
		}
		for _, ent := range projected.Entities {
			if ent.Pts[0].Dist(projected.Plane.ToLocal(start)) > 1e-7 {
				t.Fatal("swapped start", ent, start)
			}
		}
	}
	for i, angle := range []float64{0, math.Pi / 2, -math.Pi / 2, math.Pi, -.08} {
		sin, cos := math.Sincos(angle)
		s.Plane.XDir, s.Plane.YDir = V3(cos, sin, 0), V3(-sin, cos, 0)
		d.Features[0].Depth = 4 + float64(i)
		place := func(p Vec3) Vec3 { return RotateAxis4(V3(0, 0, 1), angle).Transform(p).Add(V3(0, 0, float64(i))) }
		start, end = place(e.Start), place(e.End)
		b = d.RebuildFrom(b)
		check()
	}
	raw, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	d, b, err = OpenDocument(raw)
	if err != nil || d.Version != 54 {
		t.Fatal(err, string(raw))
	}
	check()

	// Editing a previously named endpoint to a fraction uses the current
	// direction of the stored source edge, including its original sense.
	q := d.RefPointByID(vertex)
	source, _, err := topologySet(b.BodyTess).edge(q.EdgeID)
	if err != nil {
		t.Fatal(err)
	}
	next, origin := source.End, source.Start
	if q.Pos == next {
		origin, next = next, origin
	}
	fraction := r
	if q.Fraction == 1 {
		fraction = 1 - r
	}
	_, b, err = d.StageDatum(DatumInput{ID: vertex, Kind: "edge", EdgeID: q.EdgeID, Fraction: &fraction}, b)
	if err != nil {
		t.Fatal(err)
	}
	assertMeasureVec3Near(t, "updated vertex", d.RefPointByID(vertex).Pos, origin.Add(next.Sub(origin).Scale(r)), 1e-8)
}

func TestNamedVertexMeasurementAndRejection(t *testing.T) {
	d := NewPresetPart("block")
	b := d.Rebuild()
	e := b.BodyTess[0].EdgeGroups[0]
	name := b.BodyTess[0].VertexID(e.Start)
	if name == "" {
		t.Fatal("missing block vertex")
	}
	pick := MeasureTarget{Kind: "vertex", VertexID: name, Point: V3(91, 92, 93)}
	if _, err := MeasureItems(pick, nil); err == nil {
		t.Fatal("measured cached coordinate")
	}
	m := RotateAxis4(V3(0, 1, 0), 1.21)
	p, err := pick.Resolve(b, m)
	if err != nil || p.Kind != "point" {
		t.Fatal(p, err)
	}
	assertMeasureVec3Near(t, "transformed", p.Point, m.Transform(e.Start), 1e-9)
	for _, bad := range []*BuildResult{nil, {Retained: true, BodyTess: b.BodyTess}, {HistoryLimited: true, BodyTess: b.BodyTess}, {}} {
		if _, err := pick.Resolve(bad, m); err == nil {
			t.Fatal("trusted unavailable history")
		}
	}
	for _, input := range []DatumInput{
		{Kind: "vertex"}, {Kind: "vertex", Refs: []string{string(e.ID)}},
		{Kind: "vertex", Refs: []string{string(name), string(name)}},
		{Kind: "vertex", Refs: []string{string(name)}, EdgeID: e.ID},
		{Kind: "vertex", Refs: []string{string(name)}, Fraction: new(float64)},
	} {
		if _, _, err := d.StageDatum(input, b); err == nil || len(d.RefPoints) != 0 {
			t.Fatal(input)
		}
	}
}

func TestLegacyMidpointGetsAnchorOnlyWhenDirected(t *testing.T) {
	d, b := dimensionExample(t, "r3/fixture-frame")
	p := d.RefPointByID("pt17")
	if got := d.forStorage().Version; got != 11 || p == nil || p.StartVertexID != "" || p.Fraction != .5 || p.Forward == nil {
		t.Fatalf("unexpected midpoint migration, v%d %+v", got, p)
	}
	// At a quarter turn the old direction is uninformative. The midpoint
	// is still unique. Never guess which end a quarter should use.
	// The notch consumes this edge after the first pad. Resolve it at
	// the same feature as the historical datum, before that cut.
	pad, err := d.RebuildInput()
	if err != nil {
		t.Fatal(err)
	}
	pad.Features = pad.Features[:1]
	base := pad.Rebuild()
	set := topologySet(base.BodyTess)
	q := *p
	ortho := V3(0, 1, 0)
	q.Forward = &ortho
	if err := q.sample(set); err != nil || q.Pos.Dist(p.Pos) > 1e-8 || q.StartVertexID != "" {
		t.Fatal("legacy midpoint lost at right angle", err, q)
	}
	q.Fraction = .25
	if err := q.sample(set); err == nil {
		t.Fatal("guessed a start at right angles")
	}
	r := .25
	id, b, err := d.StageDatum(DatumInput{ID: p.ID, Kind: "edge", EdgeID: p.EdgeID, Fraction: &r}, b)
	if err != nil {
		t.Fatal(err)
	}
	p = d.RefPointByID(id)
	origin := p.StartVertexID
	if origin == "" || d.forStorage().Version != 54 {
		t.Fatal("missing start after fraction edit", p)
	}
	r = .5
	_, _, err = d.StageDatum(DatumInput{ID: id, Kind: "edge", EdgeID: p.EdgeID, Fraction: &r}, b)
	if err != nil || d.RefPointByID(id).StartVertexID != origin {
		t.Fatal("dropped named midpoint", err)
	}
	next, _, err := pad.StageDatum(DatumInput{Kind: "edge", EdgeID: p.EdgeID}, base)
	if err != nil || pad.RefPointByID(next).StartVertexID == "" {
		t.Fatal("new midpoint needs a named direction", err)
	}
}
