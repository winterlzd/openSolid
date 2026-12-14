package cad

import (
	"slices"
	"testing"
)

func TestModelSelectionBoundary(t *testing.T) {
	base := BoxMesh(V3(-15, -12, 0), V3(15, 12, 8))
	opening := BoxMesh(V3(-4, -3, -1), V3(4, 3, 9))
	// The normal feature builder namespaces the two tools separately.
	retagMeshFeature(base, "base", "")
	retagMeshFeature(opening, "pocket", "")
	solid := Subtract(base, opening)
	solid.EnsureTopology("plate")
	ts := solid.BuildTessellation("solid")
	set := []*Tessellation{ts}
	var top TopoID
	for _, f := range ts.FaceGroups {
		if f.Normal.Z > .99 {
			top = f.ID
			break
		}
	}
	if top == "" {
		t.Fatal("top")
	}
	var loops, inside int
	for _, e := range ts.EdgeGroups {
		if !slices.Contains(e.FaceIDs[:], top) {
			continue
		}
		first, err := SelectConnected(set, "loop", e.ID, top)
		if err != nil || !first.Closed || len(first.TopoIDs) != 4 || first.FaceID != top || first.TopoIDs[0] != e.ID || first.OtherFaceID == "" {
			t.Fatal(first, err, e.ID)
		}
		isInner := func(p Vec3) bool { return p.Len() < 11 }
		for _, id := range first.TopoIDs {
			neighbor, _, err := topologySet(set).edge(id)
			if err != nil || isInner(e.Start) != isInner(neighbor.Start) || neighbor.End.Z != 8 {
				t.Fatal("mixed boundary", first)
			}
		}
		second, err := SelectConnected(set, "loop", e.ID, first.OtherFaceID)
		if err != nil || !second.Closed || len(second.TopoIDs) != 4 || second.OtherFaceID != first.FaceID || slices.Equal(first.TopoIDs, second.TopoIDs) {
			t.Fatal(first, second, err)
		}
		loops++
		if isInner(e.Start) {
			inside++
		}
	}
	if loops != 8 || inside != 4 {
		t.Fatal(loops, inside)
	}
}

func TestModelSelectionAnalyticTangency(t *testing.T) {
	o, p, q, r := V3(0, 0, 0), V3(2, 0, 0), V3(3, 1, 0), V3(3, 5, 0)
	ts := &Tessellation{
		FaceGroups: []FaceGroup{
			{ID: "base", Planar: true, Normal: V3(0, 0, 1)},
			{ID: "a", Planar: true, Normal: V3(0, -1, 0)},
			{ID: "b", Normal: V3(0, 0, 1), Radius: 1, Origin: V3(2, 1, 0), SurfaceKind: SurfaceCylinder},
			{ID: "c", Planar: true, Normal: V3(1, 0, 0)},
		},
		EdgeGroups: []EdgeGroup{
			{ID: "left", CurveKind: "line", Start: o, End: p, FaceIDs: [2]TopoID{"base", "a"}},
			{ID: "fillet", CurveKind: "arc", Start: q, End: p, Normal: V3(0, 0, 1), Center: V3(2, 1, 0), Points: []Vec3{q, V3(2.6, .2, 0), p}, FaceIDs: [2]TopoID{"base", "b"}},
			{ID: "right", CurveKind: "line", Start: r, End: q, FaceIDs: [2]TopoID{"base", "c"}},
			{ID: "end", CurveKind: "line", Start: r, End: o, FaceIDs: [2]TopoID{"base", "a"}},
			{ID: "vertical1", CurveKind: "line", Start: p, End: p.Add(V3(0, 0, 5)), FaceIDs: [2]TopoID{"a", "b"}},
			{ID: "vertical2", CurveKind: "line", Start: q, End: q.Add(V3(0, 0, 5)), FaceIDs: [2]TopoID{"b", "c"}},
			{ID: "hole", CurveKind: "circle", Start: V3(1, 1, 0), End: V3(1, 1, 0), FaceIDs: [2]TopoID{"base", ""}},
		},
	}
	set := []*Tessellation{nil, ts}
	for _, c := range []struct {
		kind       string
		seed, face TopoID
		ids        []TopoID
		closed     bool
	}{
		{"loop", "left", "base", []TopoID{"left", "fillet", "right", "end"}, true},
		{"loop", "hole", "", []TopoID{"hole"}, true},
		{"tangent_edges", "left", "", []TopoID{"left", "fillet", "right"}, false},
		{"tangent_edges", "right", "", []TopoID{"right", "fillet", "left"}, false},
		{"tangent_faces", "a", "", []TopoID{"a", "b", "c"}, false},
		{"tangent_faces", "base", "", []TopoID{"base"}, false},
	} {
		actual, err := SelectConnected(set, c.kind, c.seed, c.face)
		if err != nil || !slices.Equal(actual.TopoIDs, c.ids) || actual.Closed != c.closed || actual.BodyIndex != 1 {
			t.Fatal(c, actual, err)
		}
	}
	for _, face := range []TopoID{"a", "c", "missing"} {
		if _, err := SelectConnected(set, "loop", "left", face); err == nil {
			t.Fatal("open or unrelated face", face)
		}
	}
	ts.EdgeGroups = append(ts.EdgeGroups, EdgeGroup{ID: "branch", CurveKind: "line", Start: p, End: q, FaceIDs: [2]TopoID{"base", "c"}})
	if _, err := SelectConnected(set, "loop", "left", "base"); err == nil {
		t.Fatal("branch")
	}
	if _, err := SelectConnected([]*Tessellation{ts, ts}, "tangent_edges", "left", ""); err == nil {
		t.Fatal("ambiguous selection")
	}
}
