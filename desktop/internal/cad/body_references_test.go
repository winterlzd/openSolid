package cad

import (
	"math"
	"slices"
	"testing"
)

func TestBodyReferenceAfterHistoryInsertion(t *testing.T) {
	d := NewPresetPart("block")
	origin := &Feature{ID: "source", Kind: FeatMoveCopyBody, Copy: true, Count: 1, BodyIndices: []int{0}, Delta: V3(75, 0, 0)}
	next := &Feature{ID: "next", Kind: FeatMoveCopyBody, Copy: true, Count: 1, BodyIndices: []int{1}, Delta: V3(10, 0, 0)}
	keep := &Feature{ID: "keep", Kind: FeatDeleteKeepBody, KeepBodies: true, BodyIndices: []int{2}}
	d.Features = append(d.Features, origin, next, keep)
	b := d.Rebuild()
	if len(b.Issues) != 0 || len(b.Bodies) != 1 || math.Abs(b.Bodies[0].Center().X-85) > 1e-7 || len(keep.BodyRefs) != 1 {
		t.Fatal(b.Issues, keep.BodyRefs)
	}
	initial := keep.BodyRefs[0]
	impact, err := d.Impact("source", b)
	if err != nil || len(impact.Dependents) < 2 {
		t.Fatal(impact, err)
	}
	// An unrelated earlier copy now occupies index 1. A stale integer
	// selection would move the wrong part and change the kept face names.
	extra := &Feature{ID: "other", Kind: FeatMoveCopyBody, Copy: true, Count: 1, BodyIndices: []int{0}, Delta: V3(-120, 0, 0)}
	d.Features = slices.Insert(d.Features, 1, extra)
	b = d.RebuildFrom(b)
	if len(b.Issues) != 0 || len(b.Bodies) != 1 || next.BodyIndices[0] != 2 || keep.BodyIndices[0] != 3 || keep.BodyRefs[0] != initial || math.Abs(b.Bodies[0].Center().X-85) > 1e-7 {
		t.Fatal(b.Issues, next.BodyIndices, keep.BodyIndices, keep.BodyRefs)
	}
	if b.InputBodyCount("keep") != 4 || b.InputBodyCount("next") != 3 {
		t.Fatal("wrong edit position")
	}
	repeat := d.RebuildFrom(b)
	if repeat.Stats.Evaluated != 0 || repeat.InputBodyCount("keep") != 4 || len(repeat.Issues) > 0 {
		t.Fatal(repeat.Stats, repeat.Issues)
	}
	data, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := UnmarshalDocument(data)
	if err != nil {
		t.Fatal(err)
	}
	if res := reopened.Rebuild(); len(res.Issues) != 0 || reopened.Feature("keep").BodyRefs[0] != initial || math.Abs(res.Bodies[0].Center().X-85) > 1e-7 {
		t.Fatal(res.Issues)
	}
	// Removing the true source must never transfer the edit to the extra.
	origin.Suppressed = true
	b = d.RebuildFrom(repeat)
	if len(b.Issues) == 0 || next.Error == "" || keep.Error == "" {
		t.Fatal("lost source silently rebound", b.Issues)
	}
	origin.Suppressed = false
	if res := d.RebuildFrom(b); len(res.Issues) != 0 || math.Abs(res.Bodies[0].Center().X-85) > 1e-7 {
		t.Fatal(res.Issues)
	}
}

func TestBodyReferenceSplitNamesAndConsumption(t *testing.T) {
	d := NewPresetPart("block")
	split := &Feature{ID: "divide", Kind: FeatSplitBody, MirrorPlane: "Right"}
	d.Features = append(d.Features, split)
	b := d.Rebuild()
	if len(b.Issues) != 0 || len(b.Bodies) != 2 {
		t.Fatal(b.Issues)
	}
	for _, face := range b.Bodies[0].FaceIDs {
		if face == "" || slices.Contains(b.Bodies[1].FaceIDs, face) || b.Bodies[0].Faces[face].ID != face {
			t.Fatalf("ambiguous face %q", face)
		}
	}
	var ids [2][]TopoID
	for i, m := range b.Bodies {
		ids[i] = slices.Compact(slices.Sorted(slices.Values(m.FaceIDs)))
	}
	d.Features[0].Depth = 45
	b = d.RebuildFrom(b)
	for i, m := range b.Bodies {
		if !slices.Equal(ids[i], slices.Compact(slices.Sorted(slices.Values(m.FaceIDs)))) {
			t.Fatalf("split names changed after depth edit")
		}
	}
	split.ConsumeBodies = []int{1}
	b = d.RebuildFrom(b)
	if len(b.Issues) != 0 || len(b.Bodies) != 1 || b.Bodies[0].Center().X < 9.99 || len(split.ConsumeRefs) != 1 {
		t.Fatal(b.Issues, split.ConsumeRefs)
	}
	if res := d.RebuildFrom(b); res.Stats.Evaluated != 0 || len(res.Issues) > 0 {
		t.Fatal(res.Stats, res.Issues)
	}
	saved := split.ConsumeRefs[0]
	extra := &Feature{ID: "unrelated", Kind: FeatMoveCopyBody, Copy: true, Count: 1, BodyIndices: []int{0}, Delta: V3(100, 0, 0)}
	d.Features = slices.Insert(d.Features, 1, extra)
	b = d.RebuildFrom(b)
	if len(b.Issues) != 0 || len(b.Bodies) != 2 || split.ConsumeRefs[0] != saved || b.Bodies[1].Center().X < 99.99 {
		t.Fatal("wrong piece consumed", b.Issues)
	}
}
