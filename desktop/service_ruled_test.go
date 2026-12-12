package main

import (
	"math"
	"path/filepath"
	"slices"
	"testing"
)

func TestRuledTransitionEditAndRestore(t *testing.T) {
	s := newSolid()
	initial, err := s.OpenPath(filepath.FromSlash("testdata/r2/transition.osd"))
	if err != nil || len(initial.Features) != 2 || len(initial.Bodies) != 1 || len(initial.Surfaces) != 0 || len(initial.Warnings) != 0 || math.Abs(initial.Volume-36607.753088) > 0.1 {
		t.Fatalf("invalid fixture: %v, warnings %v, volume %g", err, initial.Warnings, initial.Volume)
	}
	cut, err := s.GetFeature("f63")
	if err != nil || !cut.Ruled || cut.Op != "cut" || cut.Merge || !slices.Equal(cut.ProfileSketchIDs, []string{"sk33", "sk46", "sk59", "sk61"}) {
		t.Fatal(err, cut)
	}
	cut.EditID = "f63"
	unchangedSketch(t, s, func() {
		bad := cut
		bad.ProfileSketchIDs = []string{"sk33", "sk59", "sk46", "sk61"}
		if p, e := s.PreviewFeature(bad); e != nil || p.Error == "" || len(p.Bodies) != 0 {
			t.Fatal("folded preview", e, p.Error)
		}
		if _, e := s.UpdateFeature("f63", bad); e == nil {
			t.Fatal("folded order accepted")
		}
		bad.ProfileSketchIDs = []string{"sk2", "sk15", "sk28", "sk30"}
		if _, e := s.UpdateFeature("f63", bad); e == nil {
			t.Fatal("cut away entire model")
		}
	})
	cut.ProfileSketchIDs = []string{"sk33", "sk59", "sk61"}
	preview, err := s.PreviewFeature(cut)
	if err != nil || preview.Error != "" || preview.Op != "cut" || len(preview.Bodies) != 1 || s.State().Volume != initial.Volume {
		t.Fatal(err, preview.Error)
	}
	next, err := s.UpdateFeature("f63", cut)
	if err != nil || next.Volume <= initial.Volume || next.FeatureDetails[1].Params.SecondSketchID != "sk59" {
		t.Fatal(err, next.Volume)
	}
	path := filepath.Join(t.TempDir(), "接头.osd")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	cp := newSolid()
	opened, err := cp.OpenPath(path)
	if err != nil || math.Abs(opened.Volume-next.Volume) > .001 || !opened.FeatureDetails[1].Params.Ruled {
		t.Fatal(err, opened.Volume)
	}
	for _, snap := range []Snapshot{cp.RebuildChanged(), cp.RebuildAll()} {
		if math.Abs(snap.Volume-next.Volume) > 1e-5 {
			t.Fatal("rebuild drift", snap.Volume)
		}
	}
	if s.RollbackTo("f32").Volume <= next.Volume || math.Abs(s.RollbackTo("").Volume-next.Volume) > .001 {
		t.Fatal("rollback changed volume")
	}
	if s.Undo().Volume != initial.Volume {
		t.Fatal("undo failed")
	}
}
