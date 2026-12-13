package cad

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

func dimensionExample(t *testing.T, name string) (*Document, *BuildResult) {
	t.Helper()
	data, err := os.ReadFile("../../testdata/" + name + ".osd")
	if err != nil {
		t.Fatal(err)
	}
	d, err := UnmarshalDocument(data)
	if err != nil {
		t.Fatal(err)
	}
	b := d.Rebuild()
	if err = d.CheckModel(b); err != nil {
		t.Fatal(err)
	}
	return d, b
}

func TestModelScheme(t *testing.T) {
	for _, tc := range []struct {
		name string
		dims []float64
	}{
		{"r3/plate-family", []float64{80, 60, 12, 20, 40, 30}},
		{"r2/countersunk-plate", []float64{80, 60, 20, 20, 40, 30, 8, 12, 48, 8, 68, 48, 8, 12, 12, 8, 68, 12}},
		{"r3/fixture-frame", []float64{80, 60, 12, 20, 40, 30}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, b := dimensionExample(t, tc.name)
			in := ModelDimensionEdit{Action: "auto", Locations: true}
			next, rows, err := d.StageModelDimensions(b, in)
			if err != nil {
				t.Fatal(err)
			}
			got := []float64{}
			for _, r := range rows {
				if r.Error != "" || !r.Spec.Auto || r.Label == "" {
					t.Fatal(r)
				}
				got = append(got, math.Round(r.Value*1e6)/1e6)
			}
			if !slices.Equal(got, tc.dims) {
				t.Fatalf("got %v, want %v", got, tc.dims)
			}
			if len(d.ModelDimensions) > 0 || d.NextID+len(rows) != next.NextID {
				t.Fatal("preview changed original")
			}
			if _, _, err := next.StageModelDimensions(b, in); err == nil {
				t.Fatal("duplicate auto sizes accepted")
			}
			data, err := next.Marshal()
			if err != nil || !bytes.Contains(data, []byte(`"version": 12`)) {
				t.Fatal("wrong version", err)
			}
			loaded, err := UnmarshalDocument(data)
			if err != nil {
				t.Fatal(err)
			}
			before, _ := json.Marshal(rows)
			after, _ := json.Marshal(loaded.Measurements(loaded.Rebuild()))
			if !bytes.Equal(before, after) {
				t.Fatal("measurements drifted after reload")
			}
		})
	}
}

func TestModelDimensionRevision(t *testing.T) {
	d, b := dimensionExample(t, "r3/fixture-frame")
	refs := []TopoID{"f16:cap_bot", "f16:cap_top"}
	digits := 2
	in := ModelDimensionEdit{Action: "set", Refs: refs, Limits: &DimensionTolerance{Kind: ToleranceKindDeviation, Upper: .15, Lower: -.05, Precision: &digits}}
	next, rows, err := d.StageModelDimensions(b, in)
	if err != nil || rows[0].Label != "12.00 +0.15/-0.05" {
		t.Fatal(rows, err)
	}
	id := rows[0].Spec.ID
	digits = 4
	rows[0].Spec.Refs[0] = "other"
	if next.Measurements(b)[0].Label != "12.00 +0.15/-0.05" {
		t.Fatal("changed by caller")
	}
	next.Features[0].Depth = 22
	b = next.Rebuild()
	if x := next.Measurements(b)[0]; x.Label != "22.00 +0.15/-0.05" {
		t.Fatal(x)
	}
	broken := *b
	broken.BodyTess = append(slices.Clone(b.BodyTess), b.BodyTess[0])
	x := next.Measurements(&broken)[0]
	if x.Label != "" || !strings.Contains(x.Error, "分裂") {
		t.Fatal("ambiguous source measured", x)
	}
	before, _ := next.Marshal()
	for _, bad := range []ModelDimensionEdit{
		{Action: "set", Refs: []TopoID{refs[1], refs[0]}},
		{Action: "set", ID: id, Refs: []TopoID{refs[1], "f16:side:0:1:0"}},
		{Action: "set", ID: id, Limits: &DimensionTolerance{Kind: "symmetric", Upper: 23}},
		{Action: "set", ID: id, Refs: []TopoID{refs[0], "unknown"}},
		{Action: "set", ID: id, Kind: "diameter"},
		{Action: "auto", ID: id}, {Action: "move", ID: id, Offset: &Vec2{X: math.Inf(1)}},
	} {
		if _, _, err := next.StageModelDimensions(b, bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	after, _ := next.Marshal()
	if !bytes.Equal(before, after) {
		t.Fatal("failed trial mutated part")
	}
	next, rows, err = next.StageModelDimensions(b, ModelDimensionEdit{Action: "set", ID: id, Refs: []TopoID{"f16:side:0:0:1", "f16:side:0:0:3"}})
	if err != nil || rows[0].Spec.ID != id || rows[0].Label != "80" {
		t.Fatal(rows, err)
	}
	m := next.Measurements(b)[0]
	if m.Value != 80 {
		t.Fatal(m)
	}
}

func TestModelSizeProjection(t *testing.T) {
	for _, tc := range []struct {
		name  string
		count int
		loc   bool
	}{
		{"r3/plate-family", 6, true},
		{"r2/countersunk-plate", 8, false},
		{"r2/countersunk-plate", 18, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			part, b := dimensionExample(t, tc.name)
			part, _, err := part.StageModelDimensions(b, ModelDimensionEdit{Action: "auto", Locations: tc.loc, Limits: &DimensionTolerance{Kind: "symmetric", Upper: .1}})
			if err != nil {
				t.Fatal(err)
			}
			drawing := NewDrawingDoc("样图", "A3", "landscape")
			sh := drawing.ActiveSheet()
			views := CreateStandard3Views(drawing, sh, "part", "fixture", "", part, nil, true)
			build := drawing.Rebuild(sh.ID, nil)
			if _, err := sh.StageModelItems(build, views[3].ID, ""); err == nil {
				t.Fatal("foreshortened iso dimension")
			}
			list, err := sh.StageModelItems(build, "", "")
			if err != nil || len(list) != tc.count {
				t.Fatalf("want %d dims, got %d: %v", tc.count, len(list), err)
			}
			for _, dim := range list {
				dim.ID = drawing.NewID("ddim")
				if dim.Status != "linked" || dim.Link.ModelID == "" || !strings.HasSuffix(dim.DimensionLabel(), "±0.1") {
					t.Fatal(dim)
				}
				sh.Dimensions = append(sh.Dimensions, dim)
			}
			if _, err := sh.StageModelItems(build, "", ""); err == nil {
				t.Fatal("duplicate import")
			}
			testVerifyCleanSheet(t, sh, build)
			old := list[0]
			ref := old.Link.ModelID
			for i := range part.ModelDimensions {
				if part.ModelDimensions[i].ID == ref {
					part.ModelDimensions[i].Limits.Upper = .2
				}
			}
			drawing.Rebuild(sh.ID, nil)
			if !strings.HasSuffix(old.DimensionLabel(), "±0.2") {
				t.Fatal("no live link")
			}
			copy := *part
			copy.Created = copy.Created.Add(1)
			views[0].EmbeddedPart = &copy
			drawing.Rebuild(sh.ID, nil)
			if old.Status != "dangling" || sh.CheckDimensionLinks() == nil {
				t.Fatal("retargeted to another part", old)
			}
		})
	}
}

func TestModelEdgeAndHoleSizes(t *testing.T) {
	d, b := dimensionExample(t, "r2/countersunk-plate")
	a := TopoID("f22:hole:e18:wall")
	right := TopoID("f22:hole:e19:wall")
	for _, v := range []struct {
		refs        []TopoID
		kind, label string
	}{
		{[]TopoID{a, right}, "center", "56"},
		{[]TopoID{a, "f16:side:0:0:3"}, "location", "12"},
		{[]TopoID{a}, "radius", "R4"},
	} {
		var rows []ModelMeasurement
		var err error
		d, rows, err = d.StageModelDimensions(b, ModelDimensionEdit{Action: "set", Refs: v.refs, Kind: v.kind})
		if err != nil || len(rows) != 1 || rows[0].Label != v.label {
			t.Fatal(rows, err)
		}
	}
	for _, e := range b.BodyTess[0].EdgeGroups {
		if e.CurveKind != "line" || e.Length < 10 {
			continue
		}
		_, rows, err := d.StageModelDimensions(b, ModelDimensionEdit{Action: "set", Refs: []TopoID{e.ID}})
		if err != nil || rows[0].Spec.Kind != "length" || math.Abs(rows[0].Value-e.Start.Dist(e.End)) > 1e-6 {
			t.Fatal(rows, err)
		}
		return
	}
	t.Fatal("no line found")
}
