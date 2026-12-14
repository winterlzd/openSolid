package main

import (
	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"testing"
)

func TestSnapManualMidpointReplacesAutomaticSupport(t *testing.T) {
	s := newSolid()
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	edge, err := s.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(40, -20), cad.V2(40, 60)}})
	if err != nil {
		t.Fatal(err)
	}
	added, err := s.AddEntityEx(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(10, 20), cad.V2(40, 20)}}, []RelationInput{
		{Kind: "horizontal", Refs: []string{"__new__"}},
		{Kind: "pointOnLine", Refs: []string{edge.Created}, A: cad.PointRef{Entity: "__new__", Point: 1}},
	})
	if err != nil || len(added.Sketch.Constraints) != 2 {
		t.Fatal(err, added.Sketch)
	}
	pt := cad.PointRef{Entity: added.Created, Point: 1}
	edited, err := s.AddRelation(RelationInput{Kind: "midpoint", Refs: []string{edge.Created}, A: pt})
	if err != nil || !edited.Sketch.Solved || len(edited.Sketch.RedundantIDs) > 0 || len(edited.Sketch.Constraints) != 2 || edited.Sketch.Dof != added.Sketch.Dof-1 {
		t.Fatal(err, edited.Sketch)
	}
	if edited.Sketch.Constraints[0].Kind != cad.Horizontal || edited.Sketch.Constraints[1].Kind != cad.Midpoint {
		t.Fatal("wrong relation replaced")
	}
	unchangedSketch(t, s, func() {
		if _, err := s.AddRelation(RelationInput{Kind: "pointOnLine", Refs: []string{edge.Created}, A: pt}); err != nil {
			t.Fatal(err)
		}
	})
	if back := s.Undo(); back.Sketch == nil || back.Sketch.Constraints[0].Kind != cad.PointOnLine {
		t.Fatal("undo lost automatic support")
	}
	if next := s.Redo(); next.Sketch == nil || next.Sketch.Constraints[1].Kind != cad.Midpoint {
		t.Fatal("redo lost midpoint")
	}
}

func TestSnapRedundancyAndReverseCoincidence(t *testing.T) {
	s := newSolid()
	s.BeginSketch("Front")
	p, err := s.AddEntity(EntityInput{Kind: "point", Pts: []cad.Vec2{cad.V2(0, 30)}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddRelation(RelationInput{Kind: "fixed", Refs: []string{p.Created}}); err != nil {
		t.Fatal(err)
	}
	end := cad.PointRef{Entity: p.Created}
	added, err := s.AddEntityEx(EntityInput{Kind: "line", Pts: []cad.Vec2{{}, cad.V2(0, 30)}}, []RelationInput{
		{Kind: "vertical", Refs: []string{"__new__"}},
		{Kind: "fixed", A: cad.PointRef{Entity: "__new__"}},
		{Kind: "coincident", A: cad.PointRef{Entity: "__new__", Point: 1}, B: end},
	})
	if err != nil || added.Sketch.Status != "fully" || len(added.Sketch.Constraints) != 3 {
		t.Fatal(err, added.Sketch)
	}
	unchangedSketch(t, s, func() {
		for _, rel := range []RelationInput{
			{Kind: "coincident", A: end, B: cad.PointRef{Entity: added.Created, Point: 1}},
			{Kind: "vertical", Refs: []string{added.Created}},
		} {
			if _, err := s.AddRelation(rel); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.AddRelation(RelationInput{Kind: "horizontal", Refs: []string{added.Created}}); err == nil {
			t.Fatal("fixed endpoints allowed conflicting horizontal")
		}
	})
}
