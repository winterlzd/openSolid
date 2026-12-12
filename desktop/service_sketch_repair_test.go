package main

import (
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestSketchRepairUndoAndDownstreamPlate(t *testing.T) {
	s := newSolid()
	doc, err := s.OpenPath("testdata/r4/constraint-check.osd")
	if err != nil {
		t.Fatal(err)
	}
	start, err := s.EditSketch("sk2")
	if err != nil || start.Sketch.Status != "over" || start.Sketch.Dof != 0 || len(start.Sketch.RedundantIDs) != 2 {
		t.Fatalf("start %v %v", start.Sketch, err)
	}
	changes := []cad.ConstraintRepair{{ID: "d24", Action: "reference"}, {ID: "d25", Action: "remove"}}
	unchangedSketch(t, s, func() {
		preview, err := s.PreviewSketchRepair(changes, doc.DocID, start.SketchRev)
		if err != nil || !preview.Solved || preview.Status != "fully" || preview.DOF != 0 || len(preview.Redundant) != 0 {
			t.Fatalf("preview %v %v", preview, err)
		}
		for _, bad := range [][]cad.ConstraintRepair{nil, {changes[0], changes[0]}, {changes[0], {ID: "unknown", Action: "remove"}}, {{ID: "k22", Action: "reference"}}, {{ID: "d23", Action: "driving"}}, {{ID: "d25", Action: "drop"}}} {
			if _, err = s.ApplySketchRepair(bad, doc.DocID, start.SketchRev); err == nil {
				t.Fatalf("accepted %v", bad)
			}
		}
		if _, err = s.ApplySketchRepair(changes, "wrong", start.SketchRev); err == nil {
			t.Fatal("wrong document")
		}
		if _, err = s.ApplySketchRepair(changes, doc.DocID, start.SketchRev+1); err == nil {
			t.Fatal("wrong sketch revision")
		}
	})
	got, err := s.ApplySketchRepair(changes, doc.DocID, start.SketchRev)
	if err != nil || got.Sketch.Status != "fully" || len(got.Sketch.Constraints) != len(start.Sketch.Constraints)-1 {
		t.Fatalf("apply %v %v", err, got.Sketch)
	}
	if undo := s.Undo(); undo.Sketch.Status != "over" || len(undo.Sketch.Constraints) != len(start.Sketch.Constraints) {
		t.Fatal("grouped change did not undo")
	}
	if redo := s.Redo(); redo.Sketch.Status != "fully" {
		t.Fatal("repair did not redo")
	}
	updated, err := s.UpdateDimension("d23", 7)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"e18", "e20"} {
		if math.Abs(s.ws.activeTab().partDoc.Sketch(updated.SketchID).Entity(id).Radius-7) > 1e-8 {
			t.Fatalf("%s did not follow equality", id)
		}
	}
	verify := func(v SketchView) {
		t.Helper()
		for _, c := range v.Constraints {
			if c.ID == "d24" && !c.Driving && math.Abs(c.Value-14) < 1e-8 {
				return
			}
		}
		t.Fatal("reference diameter did not track both holes")
	}
	verify(*updated.Sketch)
	final, err := s.FinishSketch()
	// The interactive volume uses tessellated circles. Compare the removed
	// material within 0.5% and check the analytic B-Rep independently.
	wantRemoved := 98 * math.Pi * 8
	if err != nil || final.Volume >= doc.Volume || math.Abs(32000-final.Volume-wantRemoved) > wantRemoved*0.005 {
		t.Fatalf("downstream %.6f %v", final.Volume, err)
	}
	t.Run("exactSTEP", func(t *testing.T) {
		requireOCCT(t)
		r, err := s.exportExact("step", filepath.Join(t.TempDir(), "调整双孔板.step"))
		if err != nil {
			t.Fatal(err)
		}
		checkExactVolume(t, r.Model, 32000-wantRemoved)
		checkExactVolume(t, *r.Readback, 32000-wantRemoved)
	})
	path := filepath.Join(t.TempDir(), "诊断.osd")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	fresh := newSolid()
	full, err := fresh.OpenPath(path)
	if err != nil || math.Abs(full.Volume-final.Volume) > 1e-6 {
		t.Fatal("roundtrip", err)
	}
	verify(full.Sketches[0])
	again, err := fresh.EditSketch("sk2")
	if err != nil {
		t.Fatal(err)
	}
	part := fresh.ws.activeTab().partDoc.Sketch("sk2")
	for _, c := range part.Constraints {
		if c.ID == "d24" {
			c.Value = 77
		}
	}
	swap, err := fresh.ApplySketchRepair([]cad.ConstraintRepair{{ID: "d24", Action: "driving"}, {ID: "d23", Action: "reference"}}, again.DocID, again.SketchRev)
	if err != nil || swap.Sketch.Status != "fully" || math.Abs(part.Entity("e18").Radius-7) > 1e-8 {
		t.Fatal("used stale diameter", err)
	}
}

func TestSketchRepairProtectsExpressionsAndOtherConfigurations(t *testing.T) {
	for _, expr := range []string{"40*2", "92"} {
		s, _, width, _ := cornerPlate(t, false)
		sk := s.State().SketchID
		if _, err := s.FinishSketch(); err != nil {
			t.Fatal(err)
		}
		designEdit(t, s, cad.DesignChange{Action: "create", Name: "其他配置", Parameters: map[string]string{sk + "." + width: expr}})
		designEdit(t, s, cad.DesignChange{Action: "activate", ID: "default"})
		state, err := s.EditSketch(sk)
		if err != nil {
			t.Fatal(err)
		}
		unchangedSketch(t, s, func() {
			for _, action := range []string{"remove", "reference"} {
				if _, err := s.ApplySketchRepair([]cad.ConstraintRepair{{ID: width, Action: action}}, state.DocID, state.SketchRev); err == nil || !strings.Contains(err.Error(), "其他配置") {
					t.Fatalf("unguarded %s %s %v", expr, action, err)
				}
			}
			if !strings.Contains(s.DeleteConstraint(width).Message, "其他配置") {
				t.Fatal("shortcut bypassed guard")
			}
		})
	}
}

func TestSketchRepairConflictRecovery(t *testing.T) {
	s := newSolid()
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	c, err := s.AddEntity(EntityInput{Kind: "circle", Radius: 5, Pts: []cad.Vec2{{}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.AddRelation(RelationInput{Kind: "fixed", Refs: []string{c.Created}})
	if err != nil {
		t.Fatal(err)
	}
	sk := s.ws.activeTab().partDoc.Sketch(c.SketchID)
	sk.Constraints = append(sk.Constraints,
		&cad.Constraint{ID: "bad", Kind: cad.Radius, Driving: true, Value: 6, Refs: []string{c.Created}},
		&cad.Constraint{ID: "other", Kind: cad.Diameter, Driving: true, Value: 10, Refs: []string{c.Created}})
	before := s.State()
	unchangedSketch(t, s, func() {
		change := []cad.ConstraintRepair{{ID: "other", Action: "remove"}}
		preview, err := s.PreviewSketchRepair(change, before.DocID, before.SketchRev)
		if err != nil || preview.Solved || preview.Status != "conflict" || len(preview.Conflicting) == 0 {
			t.Fatal("lost fixed conflict", preview, err)
		}
		if _, err = s.ApplySketchRepair(change, before.DocID, before.SketchRev); err == nil {
			t.Fatal("committed unsolved trial")
		}
	})
	got, err := s.ApplySketchRepair([]cad.ConstraintRepair{{ID: "bad", Action: "reference"}, {ID: "other", Action: "remove"}}, before.DocID, before.SketchRev)
	if err != nil || got.Sketch.Status != "fully" || sk.Constraints[1].Value != 5 {
		t.Fatal("failed to release conflict", err)
	}
}

func TestSketchGestureRespectsGeometryLocks(t *testing.T) {
	s := newSolid()
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	c, err := s.AddEntity(EntityInput{Kind: "circle", Pts: []cad.Vec2{cad.V2(10, 20)}, Radius: 5})
	if err != nil {
		t.Fatal(err)
	}
	id := c.Created
	fixed, err := s.AddRelation(RelationInput{Kind: "fixed", A: cad.PointRef{Entity: id}})
	if err != nil || fixed.Sketch.Dof != 1 {
		t.Fatalf("fixed center %v %v", fixed.Sketch, err)
	}
	unchangedSketch(t, s, func() {
		s.BeginSketchDrag()
		if _, err := s.DragEntity(id, cad.V2(2, 3)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DragPoint(id, 0, cad.V2(99, 1)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ApplySketchRepair([]cad.ConstraintRepair{{ID: fixed.Created, Action: "remove"}}, c.DocID, fixed.SketchRev); err == nil {
			t.Fatal("edited during drag")
		}
		s.EndSketchDrag(true)
		s.SetEntityPoints(id, []cad.Vec2{cad.V2(-10, 0)}, 5)
		if _, err := s.DragCircleRadius(id, math.NaN()); err == nil {
			t.Fatal("accepted NaN")
		}
		if _, err := s.DragPoint(id, 83, cad.Vec2{}); err == nil {
			t.Fatal("bad index")
		}
	})
	before := len(s.ws.activeTab().undo)
	s.BeginSketchDrag()
	for _, r := range []float64{3.75, .02, .000095} {
		got, err := s.DragCircleRadius(id, r)
		if err != nil || got.Sketch.Entities[0].Radius != r || got.Sketch.Dof != 1 || got.Sketch.Entities[0].Pts[0] != cad.V2(10, 20) {
			t.Fatal("radius pull changed center or status", err, got.Sketch)
		}
	}
	s.EndSketchDrag(true)
	if len(s.ws.activeTab().undo) != before+1 || s.Undo().Sketch.Entities[0].Radius != 5 {
		t.Fatal("multiple ticks were not one undo")
	}
	s.BeginSketchDrag()
	if _, err := s.DragCircleRadius(id, 7); err != nil {
		t.Fatal(err)
	}
	if got := s.EndSketchDrag(false); got.Sketch.Entities[0].Radius != 5 || len(s.ws.activeTab().undo) != before {
		t.Fatal("cancel did not restore geometry and history")
	}
	dim, err := s.AddDimension(DimensionInput{Kind: "radius", Refs: []string{id}, Value: 5})
	if err != nil || dim.Sketch.Status != "fully" {
		t.Fatal(err)
	}
	unchangedSketch(t, s, func() {
		s.BeginSketchDrag()
		if got, err := s.DragCircleRadius(id, 11); err != nil || got.Sketch.Entities[0].Radius != 5 {
			t.Fatal("resized driven circle", err)
		}
		s.EndSketchDrag(true)
		st := s.State()
		st.Sketch.Entities[0].Pts[0] = cad.V2(42, 42)
		st.Sketch.EntityStates[id] = "under"
		if next := s.State(); next.Sketch.EntityStates[id] != "fully" || next.Sketch.Entities[0].Pts[0] != cad.V2(10, 20) {
			t.Fatal("snapshot exposed mutable state")
		}
	})
	if _, err = s.ApplySketchRepair([]cad.ConstraintRepair{{ID: fixed.Created, Action: "remove"}}, dim.DocID, dim.SketchRev); err != nil {
		t.Fatal(err)
	}
	translated, err := s.DragEntity(id, cad.V2(8, 2))
	if err != nil || translated.Sketch.Entities[0].Pts[0] != cad.V2(18, 22) {
		t.Fatal(err)
	}
	unchangedSketch(t, s, func() {
		if _, err := s.DragCircleRadius(id, 22); err != nil {
			t.Fatal(err)
		}
	})
}

func TestSketchGesturePartlyFixedLine(t *testing.T) {
	s := newSolid()
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	l, err := s.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{{}, cad.V2(20, 0)}})
	if err != nil {
		t.Fatal(err)
	}
	id := l.Created
	_, err = s.AddRelation(RelationInput{Kind: "fixed", A: cad.PointRef{Entity: id}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.AddRelation(RelationInput{Kind: "horizontal", Refs: []string{id}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.DragEntity(id, cad.V2(3, 6))
	if err != nil || p.Sketch.Entities[0].Pts[0] != cad.V2(0, 0) || p.Sketch.Entities[0].Pts[1].Dist(cad.V2(23, 0)) > 1e-6 {
		t.Fatal("whole-entity drag ignored fixed endpoint or horizontal relation", err, p.Sketch.Entities[0])
	}
	_, err = s.AddDimension(DimensionInput{Kind: "distance", A: cad.PointRef{Entity: id}, B: cad.PointRef{Entity: id, Point: 1}, Value: 23})
	if err != nil {
		t.Fatal(err)
	}
	unchangedSketch(t, s, func() {
		if _, err := s.DragPoint(id, 1, cad.V2(-23, 0)); err != nil {
			t.Fatal(err)
		}
	})
}
