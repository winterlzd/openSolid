package cad

import (
	"math"
	"reflect"
	"slices"
	"testing"
)

func TestProjectionFollowsDepthConstraintsAndFirstConsumer(t *testing.T) {
	d := cacheFixture()
	d.Features, d.Sketches = d.Features[:1], d.Sketches[:1]
	base := d.RebuildFrom(nil)
	s := &Sketch{ID: "derived", Plane: PlaneXZ()}
	d.Sketches = append(d.Sketches, s)
	var side TopoID
	for _, fg := range base.BodyTess[0].FaceGroups {
		if fg.Normal.Y < -0.9 {
			side = fg.ID
		}
	}
	ids, err := d.ProjectEntities(s, base.Bodies, nil, []FaceRef{{TopoID: side}})
	if err != nil || len(ids) != 4 {
		t.Fatalf("projection: %v %v", ids, err)
	}
	var upper *Entity
	for _, e := range s.Entities {
		if math.Abs(e.Pts[0].Y) > 11 && math.Abs(e.Pts[1].Y) > 11 {
			upper = e
		}
	}
	if upper == nil || upper.Projection == nil {
		t.Fatal("expected upper boundary")
	}
	s.Entities = append(s.Entities, &Entity{ID: "pin", Kind: EntityPoint, Pts: []Vec2{upper.Pts[0]}})
	s.Constraints = []*Constraint{{ID: "c", Kind: Coincident, A: PointRef{Entity: "pin"}, B: PointRef{Entity: upper.ID}, Driving: true}}
	d.Features = append(d.Features, &Feature{ID: "lip", Kind: FeatExtrude, Op: "boss", Depth: 2, SketchID: s.ID})
	first := d.RebuildFrom(base)
	if len(first.Warnings) != 0 || !slices.Contains(first.ParentChild["f1"], s.ID) {
		t.Fatalf("%v, %v", first.Warnings, first.ParentChild)
	}
	d.Features[0].Depth = 28
	revised := d.RebuildFrom(first)
	if len(revised.Warnings) != 0 || math.Abs(revised.Volume-48*34*28) > 1e-6 {
		t.Fatalf("derived boss stale %.8f %v", revised.Volume, revised.Warnings)
	}
	for _, id := range []string{upper.ID, "pin"} {
		if v := math.Abs(s.Entity(id).Pts[0].Y); math.Abs(v-28) > 1e-6 {
			t.Fatalf("stale point %s: %g", id, v)
		}
	}
	// The final body's own new edges cannot form a backward reference.
	edge := revised.BodyTess[1].EdgeGroups[0]
	if _, err := d.ProjectEntities(s, revised.Bodies, []EdgeRef{{TopoID: edge.ID}}, nil); err == nil {
		t.Fatal("accepted a descendant as projection source")
	}
	if _, _, err := d.ApplyHistory(HistoryChange{Action: "reorder", ID: "lip", BeforeID: "f1"}, revised); err == nil {
		t.Fatal("reordered ahead of projection source")
	}
	raw, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	cp, err := UnmarshalDocument(raw)
	if err != nil || cp.Version != 54 || cp.Sketch(s.ID).Entity(upper.ID).Projection.StartVertexID == "" {
		t.Fatalf("reopen named projection: %v", err)
	}
	// A version 6 document contains positional projections only. Read it
	// independently and bind its saved orientation at the first rebuild.
	for _, e := range cp.Sketch(s.ID).Entities {
		if e.Projection != nil {
			e.Projection.StartVertexID = ""
		}
	}
	legacy, err := cp.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	cp, err = UnmarshalDocument(legacy)
	if err != nil || cp.Version != 6 {
		t.Fatalf("reopen legacy projection: %v", err)
	}
	if got := cp.Rebuild(); len(got.Warnings) != 0 || math.Abs(got.Volume-revised.Volume) > 1e-6 {
		t.Fatalf("reopened: %v", got.Warnings)
	}
	cp.Sketch(s.ID).Entity(upper.ID).Projection.EdgeID = "gone"
	previous := cp.Sketch(s.ID).Clone()
	if !reflect.DeepEqual(previous, cp.Sketch(s.ID)) {
		t.Fatal("clone should preserve the full constraint state")
	}
	cp.Features[0].Depth = 41
	broken := cp.Rebuild()
	if broken.SupportErrors[s.ID] == "" || cp.Feature("lip").Error == "" || broken.Effects["lip"] != nil {
		t.Fatal("missing edge did not block dependent")
	}
	if !reflect.DeepEqual(previous, cp.Sketch(s.ID)) {
		t.Fatal("published partial projection")
	}
}

func TestProjectionAnalyticCurves(t *testing.T) {
	circle := EdgeGroup{ID: "c", CurveKind: "circle", Center: V3(3, 5, 7), Radius: 9, Normal: V3(0, 0, 1)}
	e, err := projectCurve(PlaneXY(), circle)
	if err != nil || e.Kind != EntityCircle || e.Radius != 9 || e.Pts[0] != V2(3, 5) {
		t.Fatalf("circle: %v %v", e, err)
	}
	side, err := projectCurve(PlaneXZ(), circle)
	if err != nil || side.Kind != EntityLine || math.Abs(side.Pts[1].Dist(side.Pts[0])-18) > 1e-9 {
		t.Fatalf("side: %v %v", side, err)
	}
	tilted := circle
	tilted.Normal = V3(0, 3, 4).Unit()
	e, err = projectCurve(PlaneXY(), tilted)
	if err != nil || e.Kind != EntityEllipse || math.Abs(e.Rx-9) > 1e-9 || math.Abs(e.Ry-7.2) > 1e-9 {
		t.Fatalf("ellipse: %v %v", e, err)
	}
	arc := tilted
	arc.CurveKind = "arc"
	arc.Start, arc.End = arc.Center.Add(V3(9, 0, 0)), arc.Center.Add(V3(0, 7.2, -5.4))
	partial, err := projectCurve(PlaneXY(), arc)
	if err != nil || partial.IsClosed() || partial.Kind != EntityEllipse || math.Abs(partial.EndAngle-math.Pi/2) > 1e-9 {
		t.Fatalf("ellipse arc: %v %v", partial, err)
	}
	arc.Normal = V3(0, 0, -1)
	arc.End = arc.Center.Add(V3(0, -9, 0))
	e, err = projectCurve(PlaneXY(), arc)
	if err != nil || e.Kind != EntityArc || !e.CW || e.RadiusAt() != 9 {
		t.Fatalf("arc: %v %v", e, err)
	}
	for _, bad := range []EdgeGroup{{CurveKind: "polyline"}, {CurveKind: "line", End: V3(0, 0, 5)}} {
		if _, err := projectCurve(PlaneXY(), bad); err == nil {
			t.Fatal("accepted ambiguous projection")
		}
	}
}

func TestProjectionOfCornerBesideSplitPlanarFace(t *testing.T) {
	d := NewDocument()
	base := BoxMesh(V3(0, 0, 0), V3(40, 30, 10))
	cut := BoxMesh(V3(-2, 12, -2), V3(8, 18, 12))
	retagMeshFeature(cut, "slot", "")
	trimmed := Subtract(base, cut)
	set := sourceTopology([]*Mesh{trimmed})
	var corner EdgeGroup
	for _, e := range set[0].EdgeGroups {
		if e.CurveKind == "line" && e.Start.X == 0 && e.End.X == 0 && e.Start.Y == 30 && e.End.Y == 30 {
			corner = e
			break
		}
	}
	if corner.ID == "" {
		t.Fatal("missing surviving corner")
	}
	if !slices.ContainsFunc(set[0].FaceGroups, func(f FaceGroup) bool {
		return f.Disconnected && (f.ID == corner.FaceIDs[0] || f.ID == corner.FaceIDs[1])
	}) {
		t.Fatal("cut did not disconnect a support of the corner")
	}
	s := &Sketch{ID: "s", Plane: PlaneXZ()}
	ids, err := d.ProjectEntities(s, []*Mesh{trimmed}, []EdgeRef{{TopoID: corner.ID}}, nil)
	if err != nil || len(ids) != 1 {
		t.Fatalf("project surviving corner %s: %v, %v", corner.ID, ids, err)
	}
	line := s.Entity(ids[0])
	if line.Projection == nil || line.Pts[0].Dist(line.Pts[1]) != 10 {
		t.Fatalf("expected an associative 10 mm line: %+v", line)
	}
	if err := s.refreshProjectionsAt(set, &BuildResult{}); err != nil {
		t.Fatalf("rebuild lost the projected corner: %v", err)
	}
	deeper := Subtract(BoxMesh(V3(0, 0, 0), V3(40, 30, 11)), cut)
	if err := s.refreshProjectionsAt(sourceTopology([]*Mesh{deeper}), &BuildResult{}); err != nil {
		t.Fatalf("changed depth lost the projected corner: %v", err)
	}
	if p := s.Entity(ids[0]).Pts; p[0].Dist(p[1]) != 11 {
		t.Fatalf("corner projection did not follow changed depth: %v", p)
	}
	if err := s.refreshProjections(sourceTopology([]*Mesh{base})); err == nil {
		t.Fatal("the branch reference silently rebound to the uncut source")
	}
}

func TestProjectionChangedFaceAndCopies(t *testing.T) {
	d := NewDocument()
	s := &Sketch{ID: "s", Plane: PlaneXY()}
	body := BoxMesh(V3(0, 0, 0), V3(8, 6, 3))
	if _, err := d.ProjectEntities(s, []*Mesh{body}, nil, []FaceRef{{TopoID: "box:top"}}); err != nil {
		t.Fatal(err)
	}
	set := sourceTopology([]*Mesh{body})
	set[0].EdgeGroups = append(set[0].EdgeGroups, EdgeGroup{ID: "hole", FaceIDs: [2]TopoID{"box:top", "inner"}})
	if err := s.refreshProjections(set); err == nil {
		t.Fatal("new boundary was ignored")
	}
	seed := s.Entities[0]
	ids, err := LinearSketchPattern(s, []string{seed.ID}, V2(1, 0), 2, 25, V2(0, 1), 1, 0, d.NewID)
	if err != nil || len(ids) != 1 || s.Entity(ids[0]).Projection != nil || seed.Projection == nil {
		t.Fatalf("derived copy: %v %v", ids, err)
	}
	if err := s.DetachProjection([]string{seed.ID, "gone"}); err == nil || seed.Projection == nil {
		t.Fatal("partial detach")
	}
}

func TestProjectionProvenancePersistence(t *testing.T) {
	d := NewDocument()
	s := &Sketch{ID: "sw", Plane: PlaneXY(), SolidWorks: &SolidWorksSketch{ID: 44, ReferenceIDs: []string{"former"}}}
	d.Sketches = []*Sketch{s}
	copy := s.Clone()
	copy.SolidWorks.ReferenceIDs[0] = "new"
	if s.SolidWorks.ReferenceIDs[0] != "former" {
		t.Fatal("cross-document provenance mutation")
	}
	buf, _ := d.Marshal()
	ret, err := UnmarshalDocument(buf)
	if err != nil || !slices.Equal(ret.Sketches[0].SolidWorks.ReferenceIDs, []string{"former"}) {
		t.Fatal("could not preserve historical references", err)
	}
	for _, bad := range [][]string{{"x", "x"}, {""}, {string(make([]byte, 129))}, make([]string, 65)} {
		s.SolidWorks.ReferenceIDs = bad
		raw, _ := d.Marshal()
		if _, err := UnmarshalDocument(raw); err == nil {
			t.Fatal("invalid imported ID list accepted")
		}
	}
}

func TestProjectionOrientedRebind(t *testing.T) {
	d := NewPresetPart("block")
	b := d.Rebuild()
	body := b.BodyTess[0]
	var edge EdgeGroup
	for _, e := range body.EdgeGroups {
		if e.Start.Z > 29 && e.End.Z > 29 {
			edge = e
			break
		}
	}
	a, z := namedEnds(body, nil, edge)
	if a == "" {
		t.Fatal("missing end names")
	}
	s := &Sketch{ID: "pin", Plane: PlaneXY()}
	d.Sketches = append(d.Sketches, s)
	ids, err := d.ProjectEntities(s, b.Bodies, []EdgeRef{{TopoID: edge.ID}, {TopoID: edge.ID, Endpoint: "start"}}, nil)
	if err != nil || len(ids) != 2 {
		t.Fatal(ids, err)
	}
	for _, id := range ids {
		err := d.RebindProjectionTo(s, b.Bodies, id, EdgeRef{TopoID: edge.ID, Endpoint: "end"})
		if err != nil || s.Entity(id).Pts[0].Dist(s.Plane.ToLocal(edge.End)) > 1e-8 {
			t.Fatal(id, err, s.Entity(id))
		}
	}
	if s.Entity(ids[0]).Projection.StartVertexID != z || s.Entity(ids[1]).Projection.VertexID != z {
		t.Fatal("missing new origin")
	}
	set := topologySet(copyDisplay(b.BodyTess))
	for i := range set[0].EdgeGroups {
		e := &set[0].EdgeGroups[i]
		if e.ID == edge.ID {
			e.Start, e.End = e.End, e.Start
		}
	}
	if err := s.refreshProjections(set); err != nil {
		t.Fatal(err)
	}
	p := s.Entity(ids[1]).Projection
	// A legacy reference without a vertex can acquire one after the
	// source reverses, including when a different edge is rebound.
	legacy := *p
	legacy.VertexID = ""
	before, err := reproject(s, nil, edge, legacy, body, nil, nil)
	if err != nil || before.Projection.VertexID != z || before.Projection.Endpoint != "end" {
		t.Fatal("migration exposed a stale traversal", err, before)
	}
	if p.Endpoint != "start" || p.VertexID != z || s.Entity(ids[0]).Projection.StartVertexID != z {
		t.Fatal("exposed a stale endpoint after traversal reversal", p)
	}
	added, err := convertSelection(s, set, []EdgeRef{{TopoID: edge.ID, Endpoint: "end"}}, nil, d.NewID)
	if err != nil || len(added) != 1 || s.Entity(added[0]).Projection.VertexID != a {
		t.Fatal("new end should be free", added, err)
	}
	if _, err := convertSelection(s, set, []EdgeRef{{TopoID: edge.ID, Endpoint: "start"}}, nil, d.NewID); err == nil {
		t.Fatal("duplicated the same projected point")
	}
	if err := s.refreshProjections(b.BodyTess); err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{"end", "bogus"} {
		before := s.Clone()
		if err := d.RebindProjectionTo(s, b.Bodies, added[0], EdgeRef{TopoID: edge.ID, Endpoint: endpoint}); err == nil || !reflect.DeepEqual(before, s) {
			t.Fatal("accepted duplicate or invalid endpoint", endpoint)
		}
	}
}

func TestProjectionRebindArcStartAndEndpoint(t *testing.T) {
	d, sk, f := rimFeature(true)
	b := d.Rebuild()
	arc := topLensArc(t, b)
	last := b.BodyTess[0].VertexID(arc.End)
	s := &Sketch{ID: "links", Plane: Plane{XDir: V3(1, 0, 0), YDir: V3(0, .8, .6)}}
	d.Sketches = append(d.Sketches, s)
	ids, err := d.ProjectEntities(s, b.Bodies, []EdgeRef{{TopoID: arc.ID}, {TopoID: arc.ID, Endpoint: "start"}}, nil)
	if err != nil || len(ids) != 2 {
		t.Fatal(ids, err)
	}
	for _, id := range ids {
		if err := d.RebindProjectionTo(s, b.Bodies, id, EdgeRef{TopoID: arc.ID, Endpoint: "end"}); err != nil {
			t.Fatal(err)
		}
	}
	turnLens(sk, 11, 2.96)
	f.Depth, f.Draft = 6, 7
	b = d.RebuildFrom(b)
	if len(b.Issues)+len(b.SupportErrors) > 0 || s.Entity(ids[0]).Projection.StartVertexID != last || s.Entity(ids[1]).Projection.VertexID != last {
		t.Fatal("lost signed corner", b.Issues, b.SupportErrors)
	}
	want := s.Plane.ToLocal(lensFraction(arc.Start.Y, 1, 11, 2.96, f))
	if s.Entity(ids[0]).Polyline()[0].Dist(want) > 1e-7 || s.Entity(ids[1]).Pts[0].Dist(want) > 1e-7 {
		t.Fatal("elliptic arc and point moved to different ends")
	}
}
