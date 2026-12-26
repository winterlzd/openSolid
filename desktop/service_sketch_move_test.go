package main

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func moveFixture(t testing.TB) (*Solid, SketchMoveInput, SketchView) {
	t.Helper()
	s := newSolid()
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(4, 9), cad.V2(20, 16)}}); err != nil {
		t.Fatal(err)
	}
	last, err := s.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(40, 8), cad.V2(40, 44)}})
	if err != nil {
		t.Fatal(err)
	}
	return s, SketchMoveInput{DocID: last.DocID, SketchID: last.SketchID, Revision: last.Revision, Mode: "point", EntityID: last.Sketch.Entities[0].ID, PointIndex: 1, Target: cad.V2(40, 26)}, *last.Sketch
}

func TestMovePreviewAndAtomicContact(t *testing.T) {
	s, in, base := moveFixture(t)
	seen := 0
	s.setChangeObserver(func(Snapshot) { seen++ })
	unchangedSketch(t, s, func() {
		view, err := s.PreviewSketchMove(in)
		if err != nil || view.Entities[0].Pts[1].Dist(in.Target) > 1e-6 {
			t.Fatalf("preview %v, %v", view.Entities, err)
		}
		view.Entities[1].Pts[0] = cad.Vec2{}
		if seen != 0 || s.ws.activeTab().dragSession != nil {
			t.Fatal("preview touched workspace")
		}
	})
	in.Contacts = []RelationInput{{Kind: "midpoint", A: cad.PointRef{Entity: in.EntityID, Point: 1}, Refs: []string{base.Entities[1].ID}, RequireTouch: true, SnapTolerance: 0.25}}
	after, err := s.CommitSketchMove(in)
	if err != nil || seen != 1 || !after.BodiesOmitted || len(after.Sketch.Constraints) != 1 || after.Sketch.Entities[0].Pts[1].Dist(in.Target) > 1e-7 || !reflect.DeepEqual(base.Entities[1], after.Sketch.Entities[1]) {
		t.Fatalf("drop %v %v", after.Sketch, err)
	}
	unchangedSketch(t, s, func() {
		if _, err := s.PreviewSketchMove(in); err == nil {
			t.Fatal("preview accepted stale revision")
		}
		if _, err := s.CommitSketchMove(in); err == nil {
			t.Fatal("commit accepted stale revision")
		}
	})
	if undo := s.Undo(); !reflect.DeepEqual(undo.Sketch.Entities, base.Entities) || len(undo.Sketch.Constraints) != 0 {
		t.Fatal("move and relation did not undo together")
	}
	if redo := s.Redo(); !reflect.DeepEqual(redo.Sketch.Entities, after.Sketch.Entities) || len(redo.Sketch.Constraints) != 1 {
		t.Fatal("redo lost result")
	}
}

func TestDragAxisInferencePreviewCommitUndo(t *testing.T) {
	s, in, base := moveFixture(t)
	in.Target = cad.V2(30, 9)
	in.Contacts = []RelationInput{{Kind: "horizontal", A: cad.PointRef{Entity: in.EntityID, Point: 1}, RequireTouch: true, SnapTolerance: .01}}
	view, err := s.PreviewSketchMove(in)
	if err != nil || view.Dof != base.Dof-1 || len(view.Constraints) != 1 || !view.Constraints[0].Inferred || s.State().Revision != in.Revision {
		t.Fatal(view, err)
	}
	committed, err := s.CommitSketchMove(in)
	if err != nil || committed.Sketch.Dof != view.Dof || !reflect.DeepEqual(view.Entities, committed.Sketch.Entities) || !reflect.DeepEqual(view.Constraints, committed.Sketch.Constraints) {
		t.Fatal(committed.Sketch, err)
	}
	if undo := s.Undo(); !reflect.DeepEqual(undo.Sketch.Entities, base.Entities) || len(undo.Sketch.Constraints) != 0 {
		t.Fatal(undo.Sketch)
	}
}

func TestDragFixedLengthAcrossPivotWithAxisSnap(t *testing.T) {
	for _, tc := range []struct {
		axis string
		end  cad.Vec2
	}{{"horizontal", cad.V2(80, 0)}, {"vertical", cad.V2(0, 80)}} {
		t.Run(tc.axis, func(t *testing.T) {
			s := newSolid()
			if _, err := s.BeginSketch("Front"); err != nil {
				t.Fatal(err)
			}
			before, err := s.AddEntityEx(EntityInput{
				Kind: "line", Pts: []cad.Vec2{{}, tc.end}, Dimensions: []string{"length"},
				Anchors: []SketchAnchor{{Kind: "coincident", Point: 0}},
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			id := before.Sketch.Entities[0].ID
			in := SketchMoveInput{
				DocID: before.DocID, SketchID: before.SketchID, Revision: before.Revision, EntityID: id,
				Mode: "point", PointIndex: 1, Target: tc.end.Scale(-.7),
				Contacts: []RelationInput{{Kind: tc.axis, A: cad.PointRef{Entity: id, Point: 1}, RequireTouch: true, SnapTolerance: .5}},
			}
			view, err := s.PreviewSketchMove(in)
			if err != nil || !view.Solved || view.Dof != 0 || view.Entities[0].Pts[1].Dist(tc.end.Scale(-1)) > 1e-7 {
				t.Fatalf("axis preview %v: %+v", err, view)
			}
			after, err := s.CommitSketchMove(in)
			if err != nil || !reflect.DeepEqual(view.Entities, after.Sketch.Entities) || !reflect.DeepEqual(view.Constraints, after.Sketch.Constraints) {
				t.Fatalf("drop diverged from preview: %v", err)
			}
			if undo := s.Undo(); undo.Sketch.Dof != 1 || !reflect.DeepEqual(undo.Sketch.Entities, before.Sketch.Entities) {
				t.Fatal("undo did not restore original direction and mobility")
			}
		})
	}
}

func TestDimensionConflictGivesWitnesses(t *testing.T) {
	sk := &cad.Sketch{ID: "s", Plane: cad.PlaneXY(), Entities: []*cad.Entity{{ID: "circle", Kind: cad.EntityCircle, Radius: 3, Pts: []cad.Vec2{{}}}}, Constraints: []*cad.Constraint{
		{ID: "lock", Kind: cad.Fixed, Refs: []string{"circle"}}, {ID: "r1", Kind: cad.Radius, Driving: true, Value: 3, Refs: []string{"circle"}},
	}}
	_, res, _, err := trialSketchDimension(cad.NewDocument(), sk, "r1", 5)
	if err == nil || res.Solved || sk.Constraints[1].Value != 3 {
		t.Fatal(err, res)
	}
	for _, token := range []string{"lock", "固定", "circle", "r1", "3 → 5"} {
		if !strings.Contains(err.Error(), token) {
			t.Fatal(err)
		}
	}
}

func TestSketchMoveInvalidInputCannotChangeDocument(t *testing.T) {
	s, in, base := moveFixture(t)
	for _, bad := range []func(*SketchMoveInput){
		func(x *SketchMoveInput) { x.DocID += "x" }, func(x *SketchMoveInput) { x.SketchID += "x" }, func(x *SketchMoveInput) { x.EntityID = "" },
		func(x *SketchMoveInput) { x.PointIndex = 2 }, func(x *SketchMoveInput) { x.Mode = "unknown" }, func(x *SketchMoveInput) { x.Target.X = math.Inf(1) },
		func(x *SketchMoveInput) { x.Mode = "circleRadius"; x.Radius = 5 },
		func(x *SketchMoveInput) {
			x.Target = cad.V2(23, 16)
			x.Contacts = []RelationInput{{Kind: "coincident", A: cad.PointRef{Entity: in.EntityID, Point: 1}, B: cad.PointRef{Entity: base.Entities[1].ID}, RequireTouch: true, SnapTolerance: 0.5}}
		},
	} {
		unchangedSketch(t, s, func() {
			x := in
			bad(&x)
			if _, err := s.CommitSketchMove(x); err == nil {
				t.Fatalf("accepted %+v", x)
			}
		})
	}
	unchangedSketch(t, s, func() {
		in.Mode = "entity"
		if _, err := s.CommitSketchMove(in); err != nil {
			t.Fatal(err)
		}
	})
}

func BenchmarkSketchMove(b *testing.B) {
	for _, legacy := range []bool{true, false} {
		name := "preview"
		if legacy {
			name = "fullSnapshot"
		}
		b.Run(name, func(b *testing.B) {
			s := newSolid()
			for i := 0; i < 10; i++ {
				if _, err := s.BeginSketch("Top"); err != nil {
					b.Fatal(err)
				}
				if _, err := s.AddRectangle(cad.V2(1, 1), cad.V2(30, 20)); err != nil {
					b.Fatal(err)
				}
				if _, err := s.FinishSketch(); err != nil {
					b.Fatal(err)
				}
			}
			s.BeginSketch("Front")
			snap, err := s.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(1, 1), cad.V2(30, 20)}})
			if err != nil {
				b.Fatal(err)
			}
			in := SketchMoveInput{DocID: snap.DocID, SketchID: snap.SketchID, Revision: snap.Revision, EntityID: snap.Sketch.Entities[0].ID, Mode: "point", PointIndex: 1}
			if legacy {
				s.BeginSketchDrag()
			}
			b.ReportAllocs()
			var out []byte
			for i := 0; b.Loop(); i++ {
				in.Target = cad.V2(40+float64(i%10), 25)
				var r any
				if legacy {
					r, err = s.DragPoint(in.EntityID, 1, in.Target)
				} else {
					r, err = s.PreviewSketchMove(in)
				}
				if err != nil {
					b.Fatal(err)
				}
				out, err = json.Marshal(r)
				if err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(len(out)), "JSON-B/op")
		})
	}
}
