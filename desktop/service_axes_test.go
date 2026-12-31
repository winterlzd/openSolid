package main

import (
	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"slices"
	"testing"
)

func TestRefAxisPreviewEditAndGuards(t *testing.T) {
	s := newSolid()
	a := datumCommit(t, s, cad.DatumInput{Kind: "xyz", Name: "基点", Pos: cad.V3(4, -3, 12)})
	b := datumCommit(t, s, cad.DatumInput{Kind: "xyz", Name: "高点", Pos: cad.V3(4, -3, 20)})
	start := s.State()
	in := RefAxisInput{Kind: "pointPair", Name: "立轴", PointIDs: []string{a.ID, b.ID}}
	unchangedSketch(t, s, func() {
		row, err := s.PreviewRefAxis(in, start.DocID, start.Revision)
		if err != nil || row.ID != "" || row.Input == nil || row.Origin != a.Pos || row.Dir != cad.V3(0, 0, 1) || !slices.Equal(row.Input.PointIDs, in.PointIDs) {
			t.Fatal(err, row)
		}
		row.Input.PointIDs[0] = "bad"
		if in.PointIDs[0] != a.ID {
			t.Fatal("shared input")
		}
		for _, bad := range []RefAxisInput{
			{Kind: "twoPoint", PointIDs: in.PointIDs}, {Kind: "pointPair", PointIDs: []string{a.ID, a.ID}},
			{Kind: "pointNormal", PointIDs: []string{a.ID}}, {PointIDs: []string{a.ID, "invalid"}},
			{Kind: "pointPair", PointIDs: in.PointIDs, Dir: cad.V3(1, 0, 0)}, {Kind: "pointPair", PointIDs: in.PointIDs, Plane1: "Top"},
			{Kind: "twoPlane", Plane1: "Front", Plane2: "Top", Flip: true}, {Kind: "unknown", Dir: cad.V3(1, 0, 0)},
			{Kind: "pointNormal", PointIDs: []string{"other"}, Plane1: "Top"}, {Kind: "dir"},
		} {
			if _, err := s.PreviewRefAxis(bad, start.DocID, start.Revision); err == nil {
				t.Fatal("preview accepted", bad)
			}
			if _, err := s.ApplyRefAxis(bad, start.DocID, start.Revision); err == nil {
				t.Fatal("accepted", bad)
			}
		}
	})
	created, err := s.ApplyRefAxis(in, start.DocID, start.Revision)
	if err != nil || len(created.RefAxes) != 1 || created.Created == "" {
		t.Fatal(err, created.RefAxes)
	}
	id := created.Created
	in.PointIDs[0] = "changed-source"
	created.RefAxes[0].Input.PointIDs[1] = "changed-view"
	if !slices.Equal(s.State().RefAxes[0].Input.PointIDs, []string{a.ID, b.ID}) {
		t.Fatal("mutable snapshot")
	}
	hit := datumCommit(t, s, cad.DatumInput{Kind: "axisPlane", Refs: []string{id, "Front"}})
	state := s.State()
	edit := RefAxisInput{ID: id, Kind: "pointNormal", PointIDs: []string{b.ID}, Plane1: "Front", Flip: true}
	unchangedSketch(t, s, func() {
		view, err := s.PreviewRefAxis(edit, state.DocID, state.Revision)
		if err != nil || view.ID != id || view.Name != "立轴" || view.Origin != b.Pos || view.Dir != cad.V3(0, 0, -1) {
			t.Fatal(err, view)
		}
		if _, err := s.AddRefAxis(edit); err == nil {
			t.Fatal("edit via add")
		}
		if _, err := s.ApplyRefAxis(edit, start.DocID, start.Revision); err == nil {
			t.Fatal("stale")
		}
		if _, err := s.PreviewRefAxis(edit, "other", state.Revision); err == nil {
			t.Fatal("wrong tab")
		}
		for _, bad := range []RefAxisInput{
			{ID: id, Kind: "pointNormal", PointIDs: []string{b.ID}, Plane1: "Top"},
			{ID: id, Kind: "pointNormal", PointIDs: []string{hit.ID}, Plane1: "Front"},
			{ID: "unknown", Kind: "pointNormal", PointIDs: []string{a.ID}, Plane1: "Front"},
		} {
			if _, err := s.PreviewRefAxis(bad, state.DocID, state.Revision); err == nil {
				t.Fatal("broken dependencies in preview", bad)
			}
			if _, err := s.ApplyRefAxis(bad, state.DocID, state.Revision); err == nil {
				t.Fatal("broken dependencies on edit", bad)
			}
		}
	})
	updated, err := s.ApplyRefAxis(edit, state.DocID, state.Revision)
	if err != nil || updated.RefAxes[0].Dir.Z != -1 || updated.RefAxes[0].Name != "立轴" || updated.Revision != state.Revision+1 || updated.Created != id {
		t.Fatal(err, updated.RefAxes)
	}
	if s.Undo().RefAxes[0].Input.Kind != "pointPair" || s.Redo().RefAxes[0].Input.Kind != "pointNormal" {
		t.Fatal("axis edit history")
	}
}
