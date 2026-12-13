package main

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

func TestReturnTubeEditAndPersistence(t *testing.T) {
	s := newSolid()
	initial, err := s.OpenPath(filepath.FromSlash("testdata/r2/return-tube.osd"))
	if err != nil || len(initial.Features) != 1 || len(initial.Bodies) != 1 || len(initial.Warnings) != 0 {
		t.Fatal(err, initial.Warnings)
	}
	const id = "f10"
	in, err := s.GetFeature(id)
	if err != nil || in.PathSketchID != "sk2" || in.BendRadius != 15 || in.Radius != 5 || in.Thickness != 1.25 {
		t.Fatal(err, in)
	}
	in.EditID = id
	build := s.ws.activeTab().partBuild
	base := build.Pipe(id)
	if base == nil || base.Closed || base.Bends != 6 || math.Abs(base.Length-(390+45*math.Pi)) > 1e-7 || math.Abs(base.Volume-18258.552079) > 1e-5 {
		t.Fatal(base)
	}
	unchangedSketch(t, s, func() {
		for _, change := range []func(*FeatureInput){
			func(f *FeatureInput) { f.BendRadius = 0 },
			func(f *FeatureInput) { f.BendRadius = 16 },
			func(f *FeatureInput) { f.BendRadius = f.Radius },
			func(f *FeatureInput) { f.Thickness = f.Radius },
			func(f *FeatureInput) { f.Thickness = -1 },
			func(f *FeatureInput) { f.PathSketchID = "missing" },
			func(f *FeatureInput) { f.SketchID = f.PathSketchID },
			func(f *FeatureInput) { f.Op = "cut" },
		} {
			bad := in
			change(&bad)
			if p, e := s.PreviewFeature(bad); e != nil || p.Error == "" || p.Pipe != nil || len(p.Bodies) != 0 {
				t.Fatal("invalid preview", p.Error, e)
			}
			if _, e := s.UpdateFeature(id, bad); e == nil {
				t.Fatal("invalid edit", bad)
			}
		}
	})
	in.BendRadius = 13
	in.Thickness = 1.5
	p, err := s.PreviewFeature(in)
	if err != nil || p.Error != "" || p.Pipe == nil || p.Pipe.InnerRadius != 3.5 || len(p.Bodies) != 1 || s.State().Volume != initial.Volume {
		t.Fatal(err, p.Error, p.Pipe)
	}
	st, err := s.UpdateFeature(id, in)
	if err != nil || st.Volume <= initial.Volume || math.Abs(st.Volume-p.Pipe.Volume) > p.Pipe.Volume*.003 {
		t.Fatal(err, st.Volume)
	}
	for _, next := range []Snapshot{s.RebuildChanged(), s.RebuildAll()} {
		if info := s.ws.activeTab().partBuild.Pipe(id); info == nil || *info != *p.Pipe || next.Volume != st.Volume {
			t.Fatal("stale pipe info", info)
		}
	}
	path := filepath.Join(t.TempDir(), "回弯管.osd")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	s2 := newSolid()
	reopened, err := s2.OpenPath(path)
	if err != nil || reopened.Volume != st.Volume || reopened.FeatureDetails[0].Params.BendRadius != 13 {
		t.Fatal(err, reopened.Volume)
	}
	if exchange.Available() {
		rep, err := s2.InspectExact()
		if err != nil || rep.Model.Solids != 1 || rep.Model.Faces != 28 || math.Abs(rep.Model.Volume-p.Pipe.Volume) > 1e-5 || math.Abs(rep.Model.Area-p.Pipe.Area) > 1e-5 {
			t.Fatal(err, rep.Model, p.Pipe)
		}
	}
	if s.Undo().Volume != initial.Volume || s.Redo().Volume != st.Volume {
		t.Fatal("undo/redo changed geometry")
	}
}
