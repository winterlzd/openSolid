package cad

import (
	"context"
	"errors"
	"math"
	"testing"
)

func TestScaleCentersPrivateReplay(t *testing.T) {
	d := cacheFixture()
	d.Features = append(d.Features, &Feature{ID: "again", Kind: FeatScale, ScaleFactor: 1.1})
	b := d.RebuildFrom(nil)
	if !b.NeedsScaleCenters() || len(b.Issues) != 0 {
		t.Fatalf("expected provisional build, got %q %v", b.pendingScale, b.Issues)
	}
	if _, err := d.ExactHistory(b); err == nil {
		t.Fatal("dependent operation got a provisional support plane")
	}
	n := 0
	probe := func(plan *ExactPlan, table []float64) ([]Vec3, int, error) {
		n++
		if len(plan.Steps) < 3 || len(table) > 0 {
			t.Fatalf("incomplete prefix or unexpected group selector: %d, %v", len(plan.Steps), table)
		}
		for _, s := range plan.Steps {
			if s.Kind == exactScaleAll {
				t.Fatal("scale should not be part of its own prefix")
			}
		}
		return []Vec3{V3(1, 2, 3)}, 1, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := b.ResolveScaleCenters(ctx, d, nil, probe); !errors.Is(err, context.Canceled) || n != 0 || !b.NeedsScaleCenters() {
		t.Fatalf("cancelled preflight changed build: %v, %d, %q", err, n, b.pendingScale)
	}
	if err := b.ResolveScaleCenters(context.Background(), d, nil, probe); err != nil {
		t.Fatal(err)
	}
	if n != 1 || b.NeedsScaleCenters() || b.Stats.Reused != 3 || len(b.Issues) > 0 {
		t.Fatalf("missing replay or wrong prefix: %d, %q, %+v %v", n, b.pendingScale, b.Stats, b.Issues)
	}
	if _, err := d.ExactHistory(b); err != nil {
		t.Fatal(err)
	}
	for _, m := range b.Bodies {
		top, ok := m.Faces["f1:cap_top"]
		if !ok || math.Abs(top.Origin.Z-(3+9*1.2*1.1)) > 1e-8 {
			t.Fatalf("scale used a provisional centre: %+v", top)
		}
	}
	reused := d.RebuildFrom(b)
	if reused.NeedsScaleCenters() || reused.Stats.Reused != 5 {
		t.Fatalf("failed to reuse measured scale: %+v", reused.Stats)
	}
	d.Feature("cut").Depth++
	dirty := d.RebuildFrom(reused)
	if !dirty.NeedsScaleCenters() || dirty.Stats.Reused != 1 {
		t.Fatalf("stale centre reused after edit: %+v", dirty.Stats)
	}
}

func TestScaleAxesValidation(t *testing.T) {
	for _, f := range []*Feature{
		{}, {ScaleX: 2}, {ScaleX: -1, ScaleFactor: 2}, {ScaleFactor: -1, ScaleX: 2, ScaleY: 1, ScaleZ: 1},
		{ScaleFactor: math.Inf(1)}, {ScaleFactor: 1, ScaleZ: math.NaN()}, {ScaleFactor: 1e200}, {ScaleFactor: 1e-200},
	} {
		if _, err := f.ScaleAxes(); err == nil {
			t.Fatalf("accepted invalid scale %g (%g,%g,%g)", f.ScaleFactor, f.ScaleX, f.ScaleY, f.ScaleZ)
		}
	}
	if axes, err := (&Feature{ScaleFactor: 2, ScaleY: 1}).ScaleAxes(); err != nil || axes != V3(2, 1, 2) {
		t.Fatal(axes, err)
	}
}

func TestScaleNativePartitionRequiresUniqueCover(t *testing.T) {
	first := BoxMesh(V3(0, 0, 0), V3(1, 1, 1))
	left := BoxMesh(V3(2, 0, 0), V3(3, 1, 1))
	right := BoxMesh(V3(4, 0, 0), V3(5, 1, 1))
	left.renamePatternFaces("row", "1")
	right.renamePatternFaces("row", "2")
	row := left.Clone()
	row.Append(right)
	makePart := func(m *Mesh) displayPart {
		return displayPart{mesh: m, metrics: ExactMetrics{Solids: 1, Shells: 1, Volume: 1, Area: 6, Faces: 6, Planes: 6, Edges: 12, Vertices: 8}}
	}
	parts := []displayPart{makePart(right), makePart(first), makePart(left)}
	groups := []*Mesh{first, row}
	got := partitionNativeParts(groups, parts)
	if len(got) != 2 || got[0].metrics != parts[1].metrics || got[1].metrics != (ExactMetrics{Solids: 2, Shells: 2, Volume: 2, Area: 12, Faces: 12, Planes: 12, Edges: 24, Vertices: 16}) || len(got[1].mesh.Tris) != 24 {
		t.Fatalf("incorrect analytic grouping: %+v", got)
	}
	for _, bad := range [][]displayPart{
		{parts[1], parts[2], parts[2]}, // Missing the rightmost box support.
		{parts[1], parts[0], makePart(BoxMesh(V3(7, 0, 0), V3(8, 1, 1)))},
		{parts[1], parts[0], {}},
	} {
		if partitionNativeParts(groups, bad) != nil {
			t.Fatal("accepted incomplete or foreign group")
		}
	}
	ambiguous := first.Clone()
	ambiguous.Append(left)
	if partitionNativeParts([]*Mesh{ambiguous, row}, parts) != nil {
		t.Fatal("shared member matched two groups")
	}
}

func TestScaleAndLimitVersions(t *testing.T) {
	d := NewDocument()
	s := arcDraftSketch(0)
	d.Sketches = []*Sketch{s}
	f := &Feature{Kind: FeatExtrude, ID: "cap", SketchID: s.ID, Depth: 5, Draft: 10, Op: "boss"}
	d.Features = []*Feature{f}
	check := func(newVersion bool) {
		t.Helper()
		ver := d.forStorage().Version
		if (ver == 53) != newVersion {
			t.Fatalf("version %d, requires v53=%t", ver, newVersion)
		}
	}
	check(true)
	f.Draft = 0
	check(false)
	s.Entities = []*Entity{{ID: "ellipse", Kind: EntityEllipse, Pts: []Vec2{{}}, Rx: 8, Ry: 4}}
	f = inclinedProfileFeature(10, V2(.25, 0))
	f.SketchID = s.ID
	d.Features[0] = f
	check(true)
	f.TargetFaces[0].Normal = V3(0, 0, 1)
	check(false)
	d.Features = append(d.Features, &Feature{ID: "size", Kind: FeatScale, ScaleFactor: 2}, &Feature{ID: "copy", Kind: FeatMoveCopyBody})
	check(true)
}
