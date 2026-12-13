package main

import (
	"bytes"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func cornerPlate(t *testing.T, center bool) (*Solid, []string, string, string) {
	t.Helper()
	s := newSolid()
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	var snap Snapshot
	var err error
	if center {
		snap, err = s.AddRectangleEx("center", []cad.Vec2{{}, cad.V2(40, 25)}, false)
	} else {
		snap, err = s.AddRectangle(cad.V2(0, 0), cad.V2(80, 50))
	}
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range snap.Sketch.Entities[:4] {
		ids = append(ids, e.ID)
	}
	width, err := s.AddDimension(DimensionInput{Kind: "distance", A: cad.PointRef{Entity: ids[0]}, B: cad.PointRef{Entity: ids[0], Point: 1}, Dir: "horizontal", Value: 80, Pos: cad.V2(40, -12)})
	if err != nil {
		t.Fatal(err)
	}
	height, err := s.AddDimension(DimensionInput{Kind: "distance", Refs: []string{ids[0], ids[2]}, A: cad.PointRef{Entity: ids[0]}, B: cad.PointRef{Entity: ids[2]}, Dir: "aligned", Value: 50, Pos: cad.V2(-12, 25)})
	if err != nil {
		t.Fatal(err)
	}
	if height.Sketch.Status != "fully" || height.Sketch.Dof != 0 || len(height.Sketch.RedundantIDs) != 0 {
		t.Fatalf("dimensions did not define rectangle, %s %d %v", height.Sketch.Status, height.Sketch.Dof, height.Sketch.RedundantIDs)
	}
	return s, ids, width.Created, height.Created
}

func unchangedSketch(t *testing.T, s *Solid, operation func()) {
	t.Helper()
	tab := s.ws.activeTab()
	before, _ := tab.partDoc.Marshal()
	rev, srev, undos, redos := tab.rev, tab.sketchRev, len(tab.undo), len(tab.redo)
	operation()
	after, _ := tab.partDoc.Marshal()
	if !bytes.Equal(before, after) || tab.rev != rev || tab.sketchRev != srev || len(tab.undo) != undos || len(tab.redo) != redos {
		t.Fatal("unexpected sketch, revision or history change")
	}
}

func TestLiveCornerTrialAndHistory(t *testing.T) {
	for _, center := range []bool{false, true} {
		s, ids, width, height := cornerPlate(t, center)
		snap := s.State()
		arg := SketchCornerInput{Kind: "fillet", IDA: ids[3], IDB: ids[0], Radius: 6, DocID: snap.DocID, Revision: snap.Revision}
		var preview SketchCornerPreview
		unchangedSketch(t, s, func() {
			var err error
			preview, err = s.PreviewSketchCorner(arg)
			if err != nil || preview.Blend.Kind != cad.EntityArc || math.Abs(preview.Blend.RadiusAt()-6) > 1e-8 {
				t.Fatal("bad preview", err)
			}
			if !center && preview.Vertex.Len() > 1e-6 {
				t.Fatal(preview)
			}
		})
		rounded, err := s.ApplySketchCorner(arg)
		if err != nil || rounded.Created != preview.Blend.ID || len(rounded.Sketch.Corners) != 1 {
			t.Fatal("commit did not match preview", err)
		}
		corner := rounded.Sketch.Corners[0]
		radius := corner.Dimensions[0]
		if _, err := s.UpdateDimension(radius, 10); err != nil {
			t.Fatal(err)
		}
		s.Undo()
		unchangedSketch(t, s, func() {
			if _, err := s.ApplySketchCorner(arg); err == nil || !strings.Contains(err.Error(), "更改") {
				t.Fatal("stale pick accepted")
			}
			if _, err := s.PreviewSketchCorner(arg); err == nil {
				t.Fatal("stale preview accepted")
			}
			for _, v := range []float64{100, math.NaN(), -1, 0, math.Inf(1)} {
				if _, err := s.UpdateDimension(radius, v); err == nil {
					t.Fatal("oversize/nonfinite radius accepted", v)
				}
			}
			if _, err := s.SketchChamfer(ids[0], ids[1], 76, 3); err == nil {
				t.Fatal("overlapping chamfer accepted")
			}
			if _, err := s.ToggleConstruction([]string{ids[0]}); err == nil {
				t.Fatal("flipped parent")
			}
			if _, err := s.ExtendEntity(ids[0], 0); err == nil {
				t.Fatal("extended parent")
			}
			if _, err := s.AddDimension(DimensionInput{Kind: "radius", Refs: []string{corner.Blend}, Value: 17}); err == nil {
				t.Fatal("conflicting dimension accepted")
			}
			if _, err := s.AddRelation(RelationInput{Kind: "coincident", A: corner.A, B: corner.B}); err == nil {
				t.Fatal("conflicting relation accepted")
			}
			for _, id := range append([]string{radius}, corner.Relations...) {
				if snap := s.DeleteConstraint(id); !strings.Contains(snap.Message, "拐角") {
					t.Fatal("unprotected built-in constraint", id)
				}
			}
		})
		redo := s.Redo()
		if redo.Sketch == nil || len(redo.Sketch.Corners) != 1 {
			t.Fatal("lost redo")
		}
		next, err := s.SketchChamfer(ids[0], ids[1], 6, 3)
		if err != nil {
			t.Fatal(err)
		}
		dims := next.Sketch.Corners[1].Dimensions
		for _, p := range []struct {
			id  string
			val float64
		}{{width, 100}, {height, 65}, {dims[0], 7}, {dims[1], 5}} {
			updated, err := s.UpdateDimension(p.id, p.val)
			if err != nil || updated.Sketch.Status != "fully" {
				t.Fatalf("failed to drive %v %v", p, err)
			}
		}
		sk := s.ws.activeTab().partDoc.Sketch(next.Sketch.ID)
		p := cad.V2(0, 0)
		if center {
			p = cad.V2(-50, -32.5)
		}
		if sk.Entity(corner.Vertex).Pts[0].Dist(p) > 1e-5 || sk.Entity(ids[0]).Pts[0].Dist(p.Add(cad.V2(10, 0))) > 1e-5 || sk.Entity(ids[0]).Pts[1].Dist(p.Add(cad.V2(93, 0))) > 1e-5 {
			t.Fatal("anchor moved or wrong radius", sk.Entity(ids[0]))
		}
		restored := s.DeleteEntities([]string{corner.Blend})
		if restored.Sketch.Status != "fully" || len(restored.Sketch.Corners) != 1 || restored.Sketch.Entities[0].Pts[0].Dist(p) > 1e-6 {
			t.Fatal("untrim failed")
		}
		if undo := s.Undo(); len(undo.Sketch.Corners) != 2 {
			t.Fatal("undo corner restore")
		}
		if _, err = s.FinishSketch(); err != nil {
			t.Fatal(err)
		}
		if _, err = s.AddFeature(FeatureInput{Kind: "extrude", SketchID: sk.ID, Depth: 12}); err != nil {
			t.Fatal(err)
		}
		if check := s.CheckGeometry(); !check.Valid || check.OpenEdges != 0 {
			t.Fatal(check)
		}
		tab := s.ws.activeTab()
		if len(tab.partDoc.Sketches[0].Corners) != 2 {
			t.Fatal("lost corners")
		}
		path := filepath.Join(t.TempDir(), "板.osd")
		if err = s.SavePath(path); err != nil {
			t.Fatal(err)
		}
		other := newSolid()
		if _, err = other.OpenPath(path); err != nil {
			t.Fatal(err)
		}
		open, err := other.EditSketch(sk.ID)
		if err != nil || open.Sketch.Status != "fully" || len(open.Sketch.Corners) != 2 {
			t.Fatal("lost constraints", err)
		}
		if _, err = other.UpdateDimension(radius, 8); err != nil {
			t.Fatal(err)
		}
		if _, err = other.FinishSketch(); err != nil {
			t.Fatal(err)
		}
		if other.State().Volume <= s.State().Volume {
			t.Fatal("earlier radius edit did not change volume")
		}
	}
}

func TestDimensionOriginNormalAndDriven(t *testing.T) {
	s := newSolid()
	if _, err := s.BeginSketch("Top"); err != nil {
		t.Fatal(err)
	}
	point, err := s.AddEntity(EntityInput{Kind: "point", Pts: []cad.Vec2{cad.V2(-20, 12)}})
	if err != nil {
		t.Fatal(err)
	}
	p := cad.PointRef{Entity: point.Created}
	x, err := s.AddDimension(DimensionInput{Kind: "distance", A: p, Dir: "horizontal", Value: 40})
	if err != nil {
		t.Fatal(err)
	}
	y, err := s.AddDimension(DimensionInput{Kind: "distance", B: p, Dir: "vertical", Value: 30})
	if err != nil || y.Sketch.Status != "fully" || y.Sketch.Entities[0].Pts[0].Dist(cad.V2(-40, 30)) > 1e-5 {
		t.Fatal("origin ignored", err)
	}
	diag, err := s.AddDimension(DimensionInput{Kind: "distance", A: p, Value: 1, Reference: true})
	if err != nil || math.Abs(diag.Sketch.Constraints[2].Value-50) > 1e-6 {
		t.Fatal("driven origin", err)
	}
	unchangedSketch(t, s, func() {
		if _, err := s.UpdateDimension(diag.Created, 17); err == nil {
			t.Fatal("edited reference")
		}
	})
	moved, err := s.UpdateDimension(x.Created, 16)
	if err != nil || math.Abs(moved.Sketch.Constraints[2].Value-34) > 1e-6 {
		t.Fatal("stale reference", err)
	}
	id1, err := s.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(0, 0), cad.V2(100, 0)}})
	if err != nil {
		t.Fatal(err)
	}
	id2, err := s.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(110, 10), cad.V2(15, 10)}})
	if err != nil {
		t.Fatal(err)
	}
	refs := []string{id1.Created, id2.Created}
	if _, err = s.AddDimension(DimensionInput{Kind: "distance", Refs: refs, Value: 15}); err != nil {
		t.Fatal(err)
	}
	ref, err := s.AddDimension(DimensionInput{Kind: "distance", Refs: refs, Value: 1, Reference: true})
	if err != nil {
		t.Fatal(err)
	}
	cs := ref.Sketch.Constraints
	if math.Abs(cs[len(cs)-1].Value-15) > 1e-6 {
		t.Fatal("line distance measured as diagonal")
	}
	s.BeginSketchDrag()
	drag, err := s.DragPoint(id1.Created, 0, cad.V2(0, 13))
	if err != nil {
		t.Fatal(err)
	}
	a, b := drag.Sketch.Entities[1].Pts, drag.Sketch.Entities[2].Pts
	if math.Abs(a[1].Sub(a[0]).Unit().Cross(b[1].Sub(b[0]).Unit())) > 1e-6 || math.Abs(math.Abs(a[1].Sub(a[0]).Unit().Cross(b[0].Sub(a[0])))-15) > 1e-5 {
		t.Fatal("parallel distance lost on drag", a, b)
	}
	s.EndSketchDrag(false)
}

func openCornerSample(t *testing.T) *Solid {
	t.Helper()
	s := newSolid()
	if _, err := s.OpenPath(filepath.Join("testdata", "r4", "dimensioned-corners.osd")); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCornerSampleConfigurations(t *testing.T) {
	s := openCornerSample(t)
	dims := func(sk *cad.Sketch, id string) *cad.Constraint {
		for _, c := range sk.Constraints {
			if c.ID == id {
				return c
			}
		}
		t.Fatalf("missing dimension %s", id)
		return nil
	}
	doc := s.ws.activeTab().partDoc
	sk := doc.Sketches[0]
	r := sk.Corners[0]
	offset := dims(sk, r.Dimensions[0]).Pos.Sub(sk.Entity(r.Vertex).Pts[0])
	key := sk.ID + "." + r.Dimensions[0]
	if doc.Version != 10 || len(doc.Design.Rows) != 2 || len(sk.Corners) != 2 {
		t.Fatal("sample schema")
	}
	assertDesignRejected(t, s, cad.DesignChange{Action: "set", Parameters: map[string]string{key: "44"}})
	for _, row := range []int{1, 0, 1, 0} {
		next := designEdit(t, s, cad.DesignChange{Action: "activate", ID: doc.Design.Rows[row].ID})
		active := s.ws.activeTab().partDoc.Sketch(sk.ID)
		if delta := dims(active, r.Dimensions[0]).Pos.Sub(active.Entity(r.Vertex).Pts[0]); offset.Dist(delta) > 1e-5 {
			t.Fatal("label drift", delta, offset)
		}
		if next.Volume <= 0 || !s.CheckGeometry().Valid {
			t.Fatal("rebuild")
		}
		if solve := cad.Solve(active.Clone(), cad.SolveOptions{}); !solve.Solved || solve.Status != "fully" {
			t.Fatal(solve)
		}
		report := active.CheckProfile()
		if !report.Extrudable || len(report.Issues) > 0 || report.HoleCount != 1 {
			t.Fatal(report)
		}
	}
}

func TestCornerSampleExactExchange(t *testing.T) {
	requireOCCT(t)
	s := openCornerSample(t)
	for i, tc := range []struct{ w, h, r, d1, d2, diameter float64 }{{80, 50, 9, 7, 4, 10}, {112, 64, 12, 10, 5, 16}} {
		if i > 0 {
			designEdit(t, s, cad.DesignChange{Action: "activate", ID: s.ws.activeTab().partDoc.Design.Rows[i].ID})
		}
		want := (tc.w*tc.h - (1-math.Pi/4)*tc.r*tc.r - tc.d1*tc.d2/2 - math.Pi*tc.diameter*tc.diameter/4) * 10
		for _, format := range []string{"step", "iges"} {
			dst := filepath.Join(t.TempDir(), "圆角板."+format)
			r, err := s.exportExact(format, dst)
			if err != nil {
				t.Fatal(format, err)
			}
			checkExactVolume(t, r.Model, want)
			checkExactVolume(t, *r.Readback, want)
			if r.Model.Faces != 10 || r.Model.Planes != 7 || r.Model.Cylinders != 3 {
				t.Fatal(r.Model)
			}
		}
	}
}
