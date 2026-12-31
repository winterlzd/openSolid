package main

import (
	"math"
	"reflect"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestCompoundShapeHistoryAndAnchors(t *testing.T) {
	s := newSolid()
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	point := cad.V2(21, 17)
	existing, err := s.AddEntity(EntityInput{Kind: "point", Pts: []cad.Vec2{point}})
	if err != nil {
		t.Fatal(err)
	}
	a := EntityInput{
		Kind: "rect", Pts: []cad.Vec2{{}, point}, DocID: existing.DocID, SketchID: existing.Sketch.ID,
		Anchors: []SketchAnchor{{Point: 0, Kind: "fixed"}, {Point: 1, Kind: "coincident", TargetEntity: existing.Created}},
	}
	after, err := s.AddEntityEx(a, nil)
	if err != nil || !after.Sketch.Solved || len(after.Sketch.Entities) != 5 || len(after.Sketch.Constraints) != 10 ||
		after.Created != after.Sketch.Entities[1].ID || len(after.Sketch.RedundantIDs) != 0 {
		t.Fatalf("%v %+v", err, after.Sketch)
	}
	if rel := after.Sketch.Constraints[9]; rel.Kind != cad.Coincident || rel.B.Entity != existing.Created || !rel.Inferred {
		t.Fatal("missing snap", rel)
	}
	if undo := s.Undo(); len(undo.Sketch.Entities) != 1 || len(undo.Sketch.Constraints) != 0 {
		t.Fatal("undo must remove whole rectangle")
	}
	if redo := s.Redo(); len(redo.Sketch.Constraints) != 10 {
		t.Fatal("redo lost contacts")
	}
	unchangedSketch(t, s, func() {
		for _, bad := range []EntityInput{
			{Kind: "rect", Pts: a.Pts, SketchID: "old"},
			{Kind: "rect", Pts: a.Pts, DocID: "old"},
			{Kind: "rect", Pts: a.Pts, Anchors: []SketchAnchor{{Point: 1, Kind: "coincident", TargetEntity: "removed"}}},
			{Kind: "rect", Mode: "threePt", Pts: []cad.Vec2{{}, point, point.Scale(2)}},
			{Kind: "slot", Mode: "arc", Width: 8, Pts: []cad.Vec2{{}, cad.V2(1, 0), cad.V2(0, 1)}},
			{Kind: "polygon", Radius: 10, Sides: 99, Pts: []cad.Vec2{{}}},
		} {
			if _, err := s.AddEntityEx(bad, nil); err == nil {
				t.Fatal("invalid input accepted", bad)
			}
		}
	})
}

func TestThreePointCenterRectangleSquare(t *testing.T) {
	s := newSolid()
	s.BeginSketch("Front")
	// Axis (3,4), normal (-4,3). Parallel travel of the third point has no effect.
	result, err := s.AddEntityEx(EntityInput{
		Kind: "rect", Mode: "threePtCenter", Square: true,
		Pts: []cad.Vec2{{}, cad.V2(3, 4), cad.V2(2, 11)}, Anchors: []SketchAnchor{{Point: 0, Kind: "fixed"}},
	}, nil)
	sk := result.Sketch
	if err != nil || len(sk.Entities) != 7 || !sk.Solved || sk.Dof != 2 || len(sk.RedundantIDs) != 0 {
		t.Fatalf("%v %+v", err, sk)
	}
	if sk.Entities[2].Pts[0].Dist(cad.V2(-1, 7)) > 1e-8 {
		t.Fatal(sk.Entities[2])
	}
	for _, e := range sk.Entities[:4] {
		if math.Abs(e.Pts[0].Dist(e.Pts[1])-10) > 1e-8 {
			t.Fatal(e)
		}
	}
	if sk.Constraints[len(sk.Constraints)-1].Kind != cad.Fixed {
		t.Fatal("center not attached")
	}
}

func TestCompoundSlotAndPolygonOrientation(t *testing.T) {
	for _, test := range []struct {
		input EntityInput
		n     int
	}{
		{EntityInput{Kind: "slot", Mode: "arc", Width: 4, CW: true, Pts: []cad.Vec2{{}, cad.V2(20, 0), cad.V2(0, -20)}}, 5},
		{EntityInput{Kind: "slot", Mode: "centerStraight", Width: 6, Pts: []cad.Vec2{{}, cad.V2(10, 4)}}, 6},
		{EntityInput{Kind: "polygon", Sides: 5, Radius: 10, Inscribed: true, Rotation: math.Pi / 2, Pts: []cad.Vec2{{}}}, 6},
	} {
		s := newSolid()
		s.BeginSketch("Front")
		test.input.anchorOrigin(0)
		result, err := s.AddEntityEx(test.input, nil)
		sk := result.Sketch
		if err != nil || !sk.Solved || len(sk.Entities) != test.n || len(sk.RedundantIDs) != 0 {
			t.Fatalf("%+v %v %+v", test.input, err, sk)
		}
		if sk.Constraints[len(sk.Constraints)-1].Kind != cad.Fixed {
			t.Fatal("lost anchor", test.input)
		}
		if test.input.Mode == "arc" && (!sk.Entities[0].CW || sk.Entities[2].CW || !sk.Entities[4].CW) {
			t.Fatal("lost clockwise sweep")
		}
		if test.input.Kind == "polygon" && sk.Entities[0].Pts[0].Dist(cad.V2(0, 10)) > 1e-8 {
			t.Fatal("lost rotation")
		}
		if len(s.Undo().Sketch.Entities) != 0 {
			t.Fatal("partial undo")
		}
	}
}

func TestDragDropContactKeepsTarget(t *testing.T) {
	for _, kind := range []string{"coincident", "midpoint", "fixed"} {
		t.Run(kind, func(t *testing.T) {
			s := newSolid()
			s.BeginSketch("Front")
			s.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(5, 30), cad.V2(16, 22)}})
			added, _ := s.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(30, 10), cad.V2(30, 50)}})
			a, b := added.Sketch.Entities[0], added.Sketch.Entities[1]
			rel := RelationInput{Kind: kind, A: cad.PointRef{Entity: a.ID, Point: 1}, RequireTouch: true, SnapTolerance: 0.2}
			var drop cad.Vec2
			switch kind {
			case "coincident":
				rel.B = cad.PointRef{Entity: b.ID, Point: 1}
				drop = b.Pts[1]
			case "midpoint":
				rel.Refs = []string{b.ID}
				drop = cad.V2(30, 30)
			}
			unchangedSketch(t, s, func() {
				if _, err := s.AddRelation(rel); err == nil {
					t.Fatal("distant contact accepted")
				}
			})
			s.BeginSketchDrag()
			if _, err := s.DragPoint(a.ID, 1, drop); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if _, err := s.AddRelation(rel); err != nil {
					t.Fatal(err)
				}
			}
			after := s.EndSketchDrag(true).Sketch
			if len(after.Constraints) != 1 || after.Entities[0].Pts[1].Dist(drop) > 1e-7 || !reflect.DeepEqual(after.Entities[1].Pts, b.Pts) {
				t.Fatalf("%+v", after)
			}
			undone := s.Undo().Sketch
			if len(undone.Constraints) != 0 || !reflect.DeepEqual(undone.Entities[0].Pts, a.Pts) {
				t.Fatal("drag and contact must undo together")
			}
		})
	}
}

func TestMidpointLineAndArcSlotAfterDrag(t *testing.T) {
	t.Run("symmetric line", func(t *testing.T) {
		s := newSolid()
		s.BeginSketch("Front")
		start, err := s.AddEntityEx(EntityInput{Kind: "midpointline", Mode: "horizontal", Pts: []cad.Vec2{{}, cad.V2(34, 0)}, Anchors: []SketchAnchor{{Kind: "fixed"}}}, nil)
		if err != nil || !start.Sketch.Solved || start.Sketch.Dof != 1 {
			t.Fatalf("initial line %v %+v", err, start.Sketch)
		}
		after, err := s.CommitSketchMove(SketchMoveInput{DocID: start.DocID, SketchID: start.SketchID, Revision: start.Revision, Mode: "point", PointIndex: 1, EntityID: start.Created, Target: cad.V2(44, 0)})
		if err != nil {
			t.Fatal(err)
		}
		line := after.Sketch.Entities[0]
		if line.Pts[1].X < 43.9 || line.Pts[0].Add(line.Pts[1]).Len() > 1e-6 || math.Abs(line.Pts[0].Y) > 1e-6 {
			t.Fatalf("lost midpoint: %v", line)
		}
	})
	for _, cw := range []bool{true, false} {
		s := newSolid()
		s.BeginSketch("Front")
		start, err := s.AddEntityEx(EntityInput{Kind: "slot", Mode: "arc", CW: cw, Width: 8, Pts: []cad.Vec2{{}, cad.V2(30, 0), cad.V2(0, 30)}, Anchors: []SketchAnchor{{Kind: "fixed"}}}, nil)
		if err != nil || !start.Sketch.Solved || start.Sketch.Dof != 4 || len(start.Sketch.RedundantIDs) > 0 {
			t.Fatalf("initial slot cw=%v %v %+v", cw, err, start.Sketch)
		}
		target := cad.V2(-4, 32)
		drop, err := s.CommitSketchMove(SketchMoveInput{DocID: start.DocID, SketchID: start.SketchID, Revision: start.Revision, Mode: "point", PointIndex: 0, EntityID: start.Sketch.Entities[1].ID, Target: target})
		if err != nil {
			t.Fatal(err)
		}
		e := drop.Sketch.Entities
		if e[1].Pts[0].Dist(target) > 0.01 || e[1].Pts[0].Dist(e[4].Pts[2]) > 1e-5 || e[3].Pts[0].Dist(e[4].Pts[1]) > 1e-5 {
			t.Fatalf("spine detached cw=%v %v %v %v", cw, e[1].Pts, e[3].Pts, e[4].Pts)
		}
		for _, cap := range []*cad.Entity{e[1], e[3]} {
			if cap.Pts[1].Add(cap.Pts[2]).Scale(.5).Dist(cap.Pts[0]) > 1e-5 {
				t.Fatalf("lost tangency cw=%v %+v", cw, cap)
			}
		}
		profile := s.ws.activeTab().partDoc.Sketch(start.SketchID).CheckProfile()
		if !profile.Extrudable || profile.ClosedProfiles != 1 || profile.HoleCount != 0 {
			t.Fatalf("invalid arc slot cw=%v %+v", cw, profile)
		}
	}
}

func TestInputSizesDriveGeometryAfterReopen(t *testing.T) {
	for _, tc := range []struct {
		input EntityInput
		want  []float64
	}{
		{EntityInput{Kind: "line", Pts: []cad.Vec2{{}, cad.V2(3, 4)}, Dimensions: []string{"length"}}, []float64{5}},
		{EntityInput{Kind: "midpointline", Mode: "vertical", Pts: []cad.Vec2{{}, cad.V2(0, -16)}, Dimensions: []string{"length"}}, []float64{32}},
		{EntityInput{Kind: "circle", Pts: []cad.Vec2{{}}, Radius: 6, Dimensions: []string{"diameter"}}, []float64{12}},
		{EntityInput{Kind: "arc", Pts: []cad.Vec2{{}, cad.V2(10, 0), cad.V2(0, 10)}, Dimensions: []string{"radius"}}, []float64{10}},
		{EntityInput{Kind: "rect", Mode: "corner", Pts: []cad.Vec2{{}, cad.V2(-40, 20)}, Dimensions: []string{"width", "height"}}, []float64{40, 20}},
		{EntityInput{Kind: "rect", Mode: "center", Pts: []cad.Vec2{{}, cad.V2(-15, -10)}, Dimensions: []string{"width", "height"}, Anchors: []SketchAnchor{{Point: 0, Kind: "fixed"}}}, []float64{30, 20}},
		{EntityInput{Kind: "rect", Mode: "corner", Pts: []cad.Vec2{{}, cad.V2(30, 30)}, Square: true, Dimensions: []string{"width", "height"}}, []float64{30}},
	} {
		s := newSolid()
		if _, err := s.BeginSketch("Front"); err != nil {
			t.Fatal(err)
		}
		v, err := s.AddEntity(tc.input)
		if err != nil || !v.Sketch.Solved || len(v.Sketch.RedundantIDs) != 0 {
			t.Fatal(tc, err, v.Sketch)
		}
		if u := s.Undo(); len(u.Sketch.Entities) != 0 || len(u.Sketch.Constraints) != 0 {
			t.Fatal("left geometry or dimensions", u.Sketch)
		}
		v = s.Redo()
		var got []float64
		var first string
		for _, c := range v.Sketch.Constraints {
			if !c.IsDimension() {
				continue
			}
			if first == "" {
				first = c.ID
			}
			if c.Inferred || !c.Driving {
				t.Fatal("expected driving dimension", c)
			}
			got = append(got, c.Value)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatal(tc, got)
		}
		value := got[0] + 4
		if _, err := s.UpdateDimension(first, value); err != nil {
			t.Fatal(tc, err)
		}
		raw, err := s.ws.activeTab().partDoc.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		doc, err := cad.UnmarshalDocument(raw)
		if err != nil {
			t.Fatal(err)
		}
		sk := doc.Sketch(v.Sketch.ID)
		if res := cad.Solve(sk, cad.SolveOptions{}); !res.Solved {
			t.Fatal(tc, res)
		}
		e := sk.Entities[0]
		var actual float64
		switch tc.input.Kind {
		case "circle":
			actual = 2 * e.Radius
		case "arc":
			actual = e.RadiusAt()
		default:
			actual = e.Pts[0].Dist(e.Pts[1])
		}
		if math.Abs(actual-value) > 1e-5 {
			t.Fatal(tc, "dimension did not resize geometry", actual, value)
		}
		unchangedSketch(t, s, func() {
			bad := tc.input
			bad.Dimensions = []string{"invalid"}
			if _, err := s.AddEntity(bad); err == nil {
				t.Fatal("invalid size accepted")
			}
		})
	}
}

func TestInputSizesDirectionAngle(t *testing.T) {
	s := newSolid()
	if _, err := s.BeginSketch("Top"); err != nil {
		t.Fatal(err)
	}
	start, err := s.AddEntityEx(EntityInput{Kind: "line", Pts: []cad.Vec2{{}, cad.V2(12, -12)}, Dimensions: []string{"length", "angle"}},
		[]RelationInput{{Kind: "fixed", A: cad.PointRef{Entity: "__new__"}}, {Kind: "horizontal", Refs: []string{"__new__"}}})
	if err != nil || !start.Sketch.Solved || start.Sketch.Dof != 0 || len(start.Sketch.RedundantIDs) > 0 {
		t.Fatal(err, start.Sketch)
	}
	var id string
	for _, c := range start.Sketch.Constraints {
		if c.AxisAngle() && c.Value == 315 {
			id = c.ID
		}
	}
	if id == "" {
		t.Fatal("missing angle", start.Sketch.Constraints)
	}
	for _, angle := range []float64{0, 45, 90, -45, 175, 355, 0} {
		next, err := s.UpdateDimension(id, angle)
		if err != nil {
			t.Fatal(angle, err)
		}
		e := next.Sketch.Entities[0]
		if !next.Sketch.Solved || e.Pts[0].Len() > 1e-6 || e.Pts[1].Dist(cad.V2(12*math.Sqrt2, 0).Rotate(angle*math.Pi/180)) > 1e-5 {
			t.Fatal("line did not rotate around fixed start", angle, e.Pts, next.Sketch)
		}
	}
	if _, err := s.UpdateDimension(id, 370); err == nil {
		t.Fatal("bad angle accepted")
	}
}

func TestContinueArcUsesEndpointTangentsAndSurvivesDrag(t *testing.T) {
	for _, src := range []EntityInput{
		{Kind: "line", Pts: []cad.Vec2{cad.V2(-35, 0), {}}},
		{Kind: "arc", Pts: []cad.Vec2{cad.V2(0, 15), cad.V2(-15, 15), {}}},
		{Kind: "arc", CW: true, Pts: []cad.Vec2{cad.V2(0, -15), cad.V2(-15, -15), {}}},
		{Kind: "spline", Pts: []cad.Vec2{cad.V2(-30, -20), cad.V2(-15, 0), {}}},
	} {
		for _, kind := range []string{"tangentArc", "normalArc"} {
			for _, reverse := range []bool{false, true} {
				s := newSolid()
				if _, err := s.BeginSketch("Front"); err != nil {
					t.Fatal(err)
				}
				start, err := s.AddEntity(src)
				if err != nil {
					t.Fatal(err)
				}
				before := start.Sketch.Dof
				result, err := s.AddEntity(EntityInput{Kind: kind, Pts: []cad.Vec2{cad.V2(20, 20)}, Reverse: reverse})
				if err != nil {
					t.Fatal(src.Kind, kind, reverse, err)
				}
				check := func(sk *SketchView) {
					t.Helper()
					if !sk.Solved || len(sk.Entities) != 2 || sk.Dof != before+2 || len(sk.RedundantIDs) > 0 {
						t.Fatalf("%s, %s reverse=%v, before=%d after=%+v", src.Kind, kind, reverse, before, sk)
					}
					a, b := sk.Entities[0], sk.Entities[1]
					i := len(a.Pts) - 1
					t1, ok1 := a.EndpointTangent(i)
					t2, ok2 := b.EndpointTangent(1)
					if !ok1 || !ok2 || a.Pts[i].Dist(b.Pts[1]) > 1e-6 {
						t.Fatalf("detached %v %v", a, b)
					}
					errorAngle := t1.Cross(t2)
					if kind == "normalArc" {
						errorAngle = t1.Dot(t2)
					}
					if math.Abs(errorAngle) > 1e-6 {
						t.Fatalf("wrong endpoint tangent %s/%s %v %v", src.Kind, kind, t1, t2)
					}
				}
				check(result.Sketch)
				if result.Sketch.Entities[1].CW != (reverse != (kind == "normalArc")) {
					t.Fatal("wrong sweep", src.Kind, kind, reverse)
				}
				moved, err := s.CommitSketchMove(SketchMoveInput{DocID: result.DocID, SketchID: result.Sketch.ID, Revision: result.Revision,
					Mode: "point", EntityID: result.Sketch.Entities[1].ID, PointIndex: 2, Target: cad.V2(22, 25)})
				if err != nil {
					t.Fatal(err)
				}
				check(moved.Sketch)
				check(s.Undo().Sketch)
				if n := len(s.Undo().Sketch.Entities); n != 1 {
					t.Fatal("more than one undo step", n)
				}
				check(s.Redo().Sketch)
			}
		}
	}
}

func TestDiskPairSketch(t *testing.T) {
	for _, kind := range []string{"lens", "crescent"} {
		t.Run(kind, func(t *testing.T) {
			s := newSolid()
			if _, err := s.BeginSketch("Front"); err != nil {
				t.Fatal(err)
			}
			points := []cad.Vec2{{}, {X: 12}, {X: 6, Y: 8}}
			var original Snapshot
			for _, bad := range []EntityInput{
				{Kind: kind, Pts: points[:2]},
				{Kind: kind, Pts: []cad.Vec2{{}, {X: 12}, {X: 7}}},
				{Kind: kind, Pts: []cad.Vec2{{}, {}, {X: 4, Y: 5}}},
				{Kind: kind, Pts: points, Dimensions: []string{"radius", "radius"}},
				{Kind: kind, Pts: points, Radius: 2},
			} {
				original = s.State()
				if _, err := s.AddEntity(bad); err == nil || s.State().Revision != original.Revision {
					t.Fatal("invalid compound edit", bad, err)
				}
			}
			spec := EntityInput{Kind: kind, Pts: points, Dimensions: []string{"radius", "radius2"}, Anchors: []SketchAnchor{{Point: 0, Kind: "fixed"}, {Point: 1, Kind: "fixed"}}}
			snap, err := s.AddEntity(spec)
			if err != nil || !snap.Sketch.Solved || len(snap.Sketch.Entities) != 2 || len(snap.Sketch.Constraints) != 6 {
				t.Fatal(err, snap.Sketch)
			}
			entities := snap.Sketch.Entities
			if entities[0].CW || entities[1].CW != (kind == "crescent") || entities[0].Pts[1] != entities[1].Pts[2] || entities[0].Pts[2] != entities[1].Pts[1] {
				t.Fatal(entities)
			}
			check := func(want float64) {
				t.Helper()
				sk := s.ws.activeTab().partDoc.Sketch(snap.Sketch.ID)
				info := sk.ExactProfile()
				if !info.Eligible || info.Loops != 1 || math.Abs(info.Area-want) > 1e-7 {
					t.Fatal(info, want)
				}
			}
			overlap := 200*math.Acos(.6) - 96
			want := overlap
			if kind == "crescent" {
				want = math.Pi*100 - overlap
			}
			check(want)
			if got := s.Undo(); len(got.Sketch.Entities) != 0 || len(got.Sketch.Constraints) != 0 {
				t.Fatal("did not undo whole shape")
			}
			s.Redo()
			check(want)
		})
	}
}
