package main

import (
	"math"
	"path/filepath"
	"slices"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func pickedPlateDiagonal(t *testing.T, s *Solid) ([]cad.EdgeRef, []cad.TopoID) {
	t.Helper()
	ts := s.ws.activeTab().partBuild.BodyTess[0]
	var picks []cad.EdgeRef
	var ids []cad.TopoID
	for _, z := range []float64{12, 0} {
		for _, e := range ts.EdgeGroups {
			if e.CurveKind != "line" || math.Abs(e.Start.Z-z) > 1e-7 || math.Abs(e.End.Z-z) > 1e-7 {
				continue
			}
			if len(picks) > 0 && e.Start.Sub(picks[0].A).Len() < 12.1 {
				continue
			}
			pick := cad.EdgeRef{TopoID: e.ID, A: e.Start, B: e.End, Endpoint: "start"}
			picks = append(picks, pick)
			ids = append(ids, ts.VertexID(e.Start))
			break
		}
	}
	if len(ids) != 2 || ids[0] == "" || ids[1] == "" || ids[0] == ids[1] {
		t.Fatalf("expected distinct named corners, got %v", ids)
	}
	return picks, ids
}

func TestRefAxisFromPickedVertices(t *testing.T) {
	s := newSolid()
	sk, base := buildPlateInActivePart(t, s, 12)
	initial := s.State()
	picks, ids := pickedPlateDiagonal(t, s)
	in := RefAxisInput{Kind: "vertexPair", Name: "对角轴", VertexPicks: picks, Flip: true}
	unchangedSketch(t, s, func() {
		row, err := s.PreviewRefAxis(in, initial.DocID, initial.Revision)
		if err != nil || row.ID != "" || row.Input == nil || row.Input.Kind != "vertexPair" || len(row.Input.PointIDs) != 0 || len(row.Input.VertexPicks) != 2 ||
			row.Origin.Dist(picks[0].A) > 1e-7 || row.Dir.Dist(picks[0].A.Sub(picks[1].A).Unit()) > 1e-8 {
			t.Fatal(err, row)
		}
		row.Input.VertexPicks[0].Endpoint = "changed"
		if picks[0].Endpoint != "start" {
			t.Fatal("preview leaked its picks")
		}
		for _, bad := range []RefAxisInput{
			{Kind: "vertexPair", VertexIDs: ids, VertexPicks: picks},
			{Kind: "vertexPair", VertexPicks: picks[:1]},
			{Kind: "vertexPair", VertexPicks: []cad.EdgeRef{picks[0], picks[0]}},
			{Kind: "vertexPair", VertexIDs: []cad.TopoID{ids[0], "vertex:bad"}},
			{Kind: "vertexPair", VertexIDs: ids, Dir: cad.V3(0, 0, 1)},
			{Kind: "pointPair", VertexIDs: ids, PointIDs: []string{"p1", "p2"}},
			{Kind: "vertexPair", VertexIDs: ids, PointIDs: []string{"p1", "p2"}},
		} {
			if _, err := s.PreviewRefAxis(bad, initial.DocID, initial.Revision); err == nil {
				t.Fatal("accepted preview", bad)
			}
			if _, err := s.ApplyRefAxis(bad, initial.DocID, initial.Revision); err == nil {
				t.Fatal("accepted commit", bad)
			}
		}
	})
	created, err := s.ApplyRefAxis(in, initial.DocID, initial.Revision)
	if err != nil || len(created.RefAxes) != 1 || len(created.Datums) != 2 || created.Revision != initial.Revision+1 || created.Created != created.RefAxes[0].ID || created.RefAxes[0].Input == nil {
		t.Fatal(err, created.RefAxes, created.Datums)
	}
	axis := created.RefAxes[0]
	verify := func(st Snapshot, height float64) {
		t.Helper()
		if len(st.Datums) != 2 || len(st.RefAxes) != 1 || st.RefAxes[0].ID != axis.ID || st.RefAxes[0].Error != "" {
			t.Fatal("axis lost", st.RefAxes)
		}
		a := st.RefAxes[0]
		if a.Input == nil || a.Input.Kind != "pointPair" || !a.Input.Flip || len(a.Input.VertexPicks) > 0 || !slices.Equal(a.Input.PointIDs, axis.Input.PointIDs) {
			t.Fatal("bad axis sources", a.Input)
		}
		for i, d := range st.Datums {
			if !d.Hidden || d.Error != "" || d.VertexID != ids[i] || d.ID != a.Input.PointIDs[i] || d.AfterID != base {
				t.Fatalf("point %d: %+v", i, d)
			}
		}
		top := picks[0].A
		top.Z = height
		if a.Origin.Dist(top) > 1e-7 || a.Dir.Dist(top.Sub(picks[1].A).Unit()) > 1e-8 {
			t.Fatalf("axis did not follow plate height %g: %+v", height, a)
		}
	}
	verify(created, 12)
	if st := s.Undo(); len(st.Datums) != 0 || len(st.RefAxes) != 0 {
		t.Fatal("partial undo", st.Datums, st.RefAxes)
	}
	verify(s.Redo(), 12)
	path := filepath.Join(t.TempDir(), "vertices.osd")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	s = newSolid()
	reopened, err := s.OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	verify(reopened, 12)
	after, err := s.UpdateFeature(base, FeatureInput{Kind: "extrude", SketchID: sk, Op: "boss", Depth: 27})
	if err != nil {
		t.Fatal(err)
	}
	verify(after, 27)
	unchangedSketch(t, s, func() {
		if _, err := s.PreviewRefAxis(in, after.DocID, after.Revision); err == nil {
			t.Fatal("accepted obsolete preview endpoints")
		}
		if _, err := s.ApplyRefAxis(in, after.DocID, after.Revision); err == nil {
			t.Fatal("accepted endpoints from the old plate")
		}
		in.VertexIDs, in.VertexPicks = ids, nil
		if _, err := s.PreviewRefAxis(in, after.DocID, after.Revision-1); err == nil {
			t.Fatal("accepted obsolete preview revision")
		}
		row, err := s.PreviewRefAxis(in, after.DocID, after.Revision)
		a := after.RefAxes[0]
		if err != nil || row.Input == nil || !slices.Equal(row.Input.VertexIDs, ids) ||
			row.Origin.Dist(a.Origin) > 1e-7 || row.Dir.Dist(a.Dir) > 1e-8 {
			t.Fatal("preview on rebuilt vertices", row, err)
		}
		row.Input.VertexIDs[0] = "modified"
		if ids[0] != after.Datums[0].VertexID {
			t.Fatal("preview leaked named references")
		}
		if _, err := s.ApplyRefAxis(in, after.DocID, after.Revision-1); err == nil {
			t.Fatal("accepted obsolete revision")
		}
	})
}
