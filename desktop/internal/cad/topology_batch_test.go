package cad

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
)

// Include two IDs for one live edge, a second edge sharing its supports
// in reverse order, a split parent, a disconnected face, duplicates across
// bodies and a removed source. A batch must fail on the same picks as a
// series of independent queries, even when selection order changes.
func TestBatchedEdgeQueriesMatchScalar(t *testing.T) {
	edge := func(a, b TopoID) EdgeGroup {
		return EdgeGroup{ID: makeEdgeID(a, b, 0), FaceIDs: [2]TopoID{a, b}, CurveKind: "line"}
	}
	first := &Tessellation{
		FaceGroups: []FaceGroup{{ID: "a"}, {ID: "b"}, {ID: "c", Disconnected: true}, {ID: "d", ParentID: "parent"}, {ID: "repeat"}, {ID: "empty"}},
		EdgeGroups: []EdgeGroup{edge("a", "b"), edge("a", "c"), edge("b", "d"), edge("d", "repeat"), edge("a", "d"),
			{ID: "other", FaceIDs: [2]TopoID{"b", "a"}}, {ID: "unsafe", Ambiguous: true, FaceIDs: [2]TopoID{"b", "d"}},
			{ID: "closed", FaceIDs: [2]TopoID{"a", "a"}}},
	}
	second := &Tessellation{
		FaceGroups: []FaceGroup{{ID: "repeat"}, {ID: "x"}, {ID: "y"}, {ID: "parent"}},
		EdgeGroups: []EdgeGroup{edge("x", "y"), edge("d", "repeat")},
	}
	existing := topologyFixture(1).BuildTessellation("test")
	set := topologySet{nil, first, second, nil, existing}
	build := &BuildResult{FaceHistory: []FaceStep{{TopoHistoryDelta: TopoHistoryDelta{
		Modified: []TopoModifiedEntry{{OldTopoID: "old", NewTopoIDs: []TopoID{"a"}}, {OldTopoID: "fork", NewTopoIDs: []TopoID{"b", "y"}}}, Deleted: []TopoID{"gone"},
	}}}}
	for _, b := range []*BuildResult{nil, build, {Retained: true}, {HistoryLimited: true}} {
		faceIDs := []TopoID{"", "old", "a", "fork", "c", "d", "empty", "parent", "missing", "repeat", "gone", "x", "b", "a"}
		got := set.boundaries(b, faceIDs)
		for _, source := range faceIDs {
			id := source
			var err error
			if b != nil {
				id, err = b.liveFace(source)
			}
			var ids []TopoID
			var key string
			if err == nil {
				ids, key, err = set.boundary(id)
			}
			m := got[source]
			if m == nil || fmt.Sprint(m.err) != fmt.Sprint(err) || err == nil && (!slices.Equal(ids, m.ids) || key != m.signature) {
				t.Fatalf("face %q: %+v, want %v %q %v", source, m, ids, key, err)
			}
		}
		queries := []edgeQuery{{"missing", false}, {"", true}, {edge("old", "b").ID, true}, {edge("fork", "x").ID, false}, {edge("gone", "d").ID, false}}
		for _, body := range set {
			if body == nil {
				continue
			}
			for _, e := range body.EdgeGroups {
				queries = append(queries, edgeQuery{e.ID, false}, edgeQuery{e.ID, true})
			}
		}
		for range 2 {
			ix := set.lookup(b, queries, true)
			for _, q := range queries {
				e, idx, err := b.resolveEdge(set, q.id)
				got, j, gotErr := ix.edge(q.id)
				if fmt.Sprint(gotErr) != fmt.Sprint(err) || j != idx || !reflect.DeepEqual(e, got) {
					t.Fatalf("edge %q: %s %d %v, want %s %d %v", q.id, got.ID, j, gotErr, e.ID, idx, err)
				}
				if err != nil {
					continue
				}
				if ix.hasSibling(q.id, j, got) != (topologyLookup{set: set}).hasSibling(q.id, idx, e) {
					t.Fatalf("sibling mismatch %q", q.id)
				}
				for _, p := range []Vec3{e.Start, e.End} {
					if ix.vertices(j)[p] != set[j].VertexID(p) {
						t.Fatalf("lost endpoint of %s", q.id)
					}
				}
			}
			slices.Reverse(queries)
		}
	}
}

func TestBatchedFaceProjection(t *testing.T) {
	m := topologyFixture(6)
	body := m.BuildTessellation("body1")
	set := topologySet{nil, body}
	var refs []FaceRef
	for _, f := range body.FaceGroups {
		if f.Normal.Z > .99 && f.Planar {
			refs = append(refs, FaceRef{TopoID: f.ID})
		}
	}
	if len(refs) != 6 {
		t.Fatal("expected one top face per box", len(refs))
	}
	d, other := NewDocument(), NewDocument()
	s := &Sketch{ID: "sk", Plane: PlaneXY()}
	single := s.Clone()
	for _, ref := range refs {
		if _, err := convertSelection(single, set, nil, []FaceRef{ref}, other.NewID); err != nil {
			t.Fatal(err)
		}
	}
	refs = append(refs, refs[0])
	if ids, err := convertSelection(s, set, nil, refs, d.NewID); err != nil || len(ids) != 24 || !reflect.DeepEqual(s.Entities, single.Entities) {
		t.Fatal(len(ids), err)
	}
	if err := s.refreshProjections(set); err != nil {
		t.Fatal(err)
	}
	before := s.Clone()
	body.EdgeGroups = append(body.EdgeGroups, EdgeGroup{ID: "new-hole", FaceIDs: [2]TopoID{refs[3].TopoID, "inside"}})
	if err := s.refreshProjections(set); err == nil || !reflect.DeepEqual(s.Entities, before.Entities) {
		t.Fatal("changed loop accepted or sketch modified", err)
	}
	body.EdgeGroups = body.EdgeGroups[:len(body.EdgeGroups)-1]
	for i := range body.FaceGroups {
		if body.FaceGroups[i].ID == refs[3].TopoID {
			body.FaceGroups[i].Disconnected = true
		}
	}
	fresh := &Sketch{ID: "new", Plane: PlaneXY()}
	if _, err := convertSelection(fresh, set, nil, refs, func(string) string { t.Fatal("allocated before validation"); return "" }); err == nil || len(fresh.Entities) > 0 {
		t.Fatal("disconnected source accepted")
	}
}
