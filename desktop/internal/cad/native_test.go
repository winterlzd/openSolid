package cad

import (
	"bytes"
	"errors"
	"math"
	"testing"
)

func TestNativeCheckpointIdentityAndValidation(t *testing.T) {
	d := NewPresetPart("block")
	base := d.Rebuild()
	d.RequireExact = true
	input, err := d.ExactHistory(base)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte("test-only-native-box")
	box := makeSolidOSM1ImportedBody(t, "box", 40, 40, 30, raw)
	count := 0
	eval := func(req *ExactPlan) (*ImportedBody, *ExactMetrics, error) {
		count++
		if !exactPlansEqual(req, input) {
			t.Fatal("wrong request")
		}
		return box, nil, nil
	}
	if err = base.ActivateNative(d, nil, eval); err != nil {
		t.Fatal(err)
	}
	plan := base.ExportPlan(input)
	if count != 1 || base.Kernel.Source != "occt" || len(plan.Steps) > 0 || !bytes.Equal(plan.BRep, raw) {
		t.Fatal("checkpoint unavailable")
	}
	b := d.RebuildFrom(base)
	if err = b.ActivateNative(d, base, eval); err != nil || count != 1 || b.Kernel.ReusedSteps != 1 {
		t.Fatal("cache miss", err)
	}
	d.Features[0].Depth = 40
	updated := d.RebuildFrom(b)
	p, err := d.ExactHistory(updated)
	if err != nil || b.ExportPlan(p) != p {
		t.Fatal("reused stale shape", err)
	}
	failed := func(req *ExactPlan) (*ImportedBody, *ExactMetrics, error) {
		if len(req.BRep) != 0 || len(req.Steps) != 1 {
			t.Fatal("stale prefix")
		}
		return nil, nil, &KernelError{req.Steps[0].Owner, "failed"}
	}
	if err = updated.ActivateNative(d, b, failed); err == nil || updated.Kernel.FeatureID != d.Features[0].ID || updated.checkpoint != nil || !bytes.Equal(b.ExportPlan(input).BRep, raw) {
		t.Fatal("strict failure damaged checkpoint", err)
	}
	d.RequireExact = false
	if err = updated.ActivateNative(d, b, failed); err != nil || updated.Kernel.Source != "mesh" || updated.Kernel.Reason == "" {
		t.Fatal("silent fallback", err)
	}
	d.RequireExact = true
	if err = updated.ActivateNative(d, nil, func(*ExactPlan) (*ImportedBody, *ExactMetrics, error) { return nil, base.Kernel.Metrics, nil }); err == nil {
		t.Fatal("legacy inspection accepted as exact checkpoint")
	}
}

func TestNativeSuffixFailureRetriesFromCleanSource(t *testing.T) {
	d := NewPresetPart("block")
	d.RequireExact = true
	b := d.Rebuild()
	raw := []byte("stub")
	box := makeSolidOSM1ImportedBody(t, "box", 40, 40, 30, raw)
	if err := b.ActivateNative(d, nil, func(*ExactPlan) (*ImportedBody, *ExactMetrics, error) { return box, nil, nil }); err != nil {
		t.Fatal(err)
	}
	d.Features = append(d.Features, &Feature{ID: "array", Kind: FeatPattern, SourceFeature: d.Features[0].ID, Count: 2, Spacing: V3(60, 0, 0), Op: "boss"})
	after := d.RebuildFrom(b)
	calls := 0
	err := after.ActivateNative(d, b, func(p *ExactPlan) (*ImportedBody, *ExactMetrics, error) {
		calls++
		if calls == 1 {
			if !bytes.Equal(p.BRep, raw) || len(p.Steps) != 1 || p.Steps[0].Owner != "array" {
				t.Fatal("prefix was not reused")
			}
			return nil, nil, errors.New("invalid incremental input")
		}
		if len(p.BRep) > 0 || len(p.Steps) != 2 {
			t.Fatal("not a full replay")
		}
		return nil, nil, &KernelError{"array", "invalid array"}
	})
	if err == nil || calls != 2 || after.Kernel.ReusedSteps != 0 || after.Kernel.FeatureID != "array" {
		t.Fatal(calls, err, after.Kernel)
	}
}

func TestReferenceRepairUsesHistoryNotFinalBody(t *testing.T) {
	d := NewPresetPart("block")
	b := d.Rebuild()
	e := b.BodyTess[0].EdgeGroups[0]
	d.Features = append(d.Features, &Feature{ID: "bevel", Kind: FeatChamfer, Distance: 1, Edges: []EdgeRef{{TopoID: "edge:missing", CurveKind: e.CurveKind}}})
	failed := d.RebuildFrom(b)
	if len(failed.Issues) == 0 {
		t.Fatal("missing diagnostics")
	}
	fixed, after, err := d.TrialReferenceRepair("bevel", map[string]string{"edge:missing": string(e.ID)}, failed)
	if err != nil || len(after.Issues) != 0 || math.Abs(after.Volume-b.Volume) < 1e-6 {
		t.Fatal("repair", err)
	}
	available, err := fixed.ReferenceTargets("bevel", e.ID, after)
	if err != nil || len(available) != 11 {
		t.Fatal(err, len(available))
	}
	for _, a := range available {
		if _, _, err := ResolveEdge(b.Bodies, a.ID); err != nil {
			t.Fatal("offered future reference", a.ID)
		}
	}
	if d.Features[1].Edges[0].TopoID != "edge:missing" {
		t.Fatal("trial leaked into document")
	}
	if _, _, err = fixed.TrialReferenceRepair("bevel", map[string]string{string(e.ID): string(b.BodyTess[0].FaceGroups[0].ID)}, after); err == nil {
		t.Fatal("accepted face as edge")
	}
}

func TestExactBodyScopeAndMirroredSelection(t *testing.T) {
	d := NewPresetPart("block")
	f := d.Features[0]
	mirror := &Feature{ID: "m", Kind: FeatMirror, SourceFeature: f.ID, MirrorPlane: "Front"}
	d.Features = append(d.Features, mirror)
	b := d.RebuildFrom(nil)
	p, err := d.ExactHistory(b)
	if err != nil || len(p.Steps) != 2 || p.Steps[1].Kind != exactMirrorAll || len(b.Bodies) != 2 {
		t.Fatal(err, b.Warnings)
	}
	for _, body := range b.BodyTess {
		for _, face := range body.FaceGroups {
			if _, _, err := topologySet(b.BodyTess).face(face.ID); err != nil {
				t.Fatalf("ambiguous mirrored face %s: %v", face.ID, err)
			}
		}
	}
	for _, reject := range []*Feature{
		{ID: "x", Kind: FeatScale, ScaleX: 2, ScaleY: 1, ScaleZ: 1},
		{ID: "move", Kind: FeatMoveCopyBody, BodyIndices: []int{1}, Delta: V3(1, 0, 0)},
		{ID: "mirror", Kind: FeatMirror, SourceFeature: f.ID, MirrorPlane: "Right"},
	} {
		d.Features = append(d.Features[:2], reject)
		next := d.RebuildFrom(b)
		_, err := d.ExactHistory(next)
		var k *KernelError
		if !errors.As(err, &k) || k.FeatureID != reject.ID {
			t.Fatalf("unsafe whole-body operation %s err %v", reject.ID, err)
		}
	}
}

func TestPermanentReferenceRepairRequiresAllTargets(t *testing.T) {
	d := NewPresetPart("block")
	b := d.Rebuild()
	edges := b.BodyTess[0].EdgeGroups
	var other EdgeGroup
	for _, e := range edges[1:] {
		if e.Start.Dist(edges[0].Start) > 1e-6 && e.End.Dist(edges[0].Start) > 1e-6 && e.Start.Dist(edges[0].End) > 1e-6 && e.End.Dist(edges[0].End) > 1e-6 {
			other = e
			break
		}
	}
	f := &Feature{ID: "bevel", Kind: FeatChamfer, Distance: 1, Edges: []EdgeRef{{TopoID: "bad1", CurveKind: "line"}, {TopoID: "bad2", CurveKind: "line"}}}
	d.Features = append(d.Features, f)
	failed := d.RebuildFrom(b)
	pairs := map[string]string{"bad1": string(edges[0].ID)}
	if _, _, err := d.TrialReferenceRepair(f.ID, pairs, failed); err == nil {
		t.Fatal("incomplete repair committed")
	}
	pairs["bad2"] = string(other.ID)
	fixed, out, err := d.TrialReferenceRepair(f.ID, pairs, failed)
	if err != nil || len(out.Issues) > 0 || fixed.Features[1].Edges[1].TopoID != other.ID {
		t.Fatalf("bulk repair: %v", err)
	}
}

func TestWholeBodyHistoryBeforeNativeReplay(t *testing.T) {
	d := NewPresetPart("block")
	b := d.Rebuild()
	for _, edit := range []struct {
		f    *Feature
		want float64
		kind int32
	}{
		{&Feature{ID: "scale", Kind: FeatScale, ScaleFactor: .5}, 6000, exactScaleAll},
		{&Feature{ID: "copy", Kind: FeatMoveCopyBody, Copy: true, Delta: V3(10, 0, 0), Count: 1}, 12000, exactMoveCopyAll},
		{&Feature{ID: "intersect", Kind: FeatCombine, CombineOp: "common"}, 3000, exactCombineAll},
		{&Feature{ID: "shift", Kind: FeatMoveCopyBody, Delta: V3(12, 0, 0), RotZ: 90}, 3000, exactMoveCopyAll},
		{&Feature{ID: "mirror", Kind: FeatMirror, MirrorPlane: "Right"}, 6000, exactMirrorAll},
	} {
		d.Features = append(d.Features, edit.f)
		b = d.RebuildFrom(b)
		p, err := d.ExactHistory(b)
		if err != nil || len(p.Steps) != len(d.Features) || p.Steps[len(p.Steps)-1].Kind != edit.kind || math.Abs(b.Volume-edit.want) > 1e-5 {
			t.Fatalf("%s: %.8f expected %.8f, %v, %+v", edit.f.ID, b.Volume, edit.want, err, b.Issues)
		}
	}
}

func TestRepairIndexRejectsAmbiguityAndSplitNeighbors(t *testing.T) {
	groups := topologySet{
		&Tessellation{FaceGroups: []FaceGroup{{ID: "split", Disconnected: true}, {ID: "repeated"}, {ID: "unique"}}, EdgeGroups: []EdgeGroup{
			{ID: "bad", FaceIDs: [2]TopoID{"split", "unique"}}, {ID: "ambiguous", Ambiguous: true}, {ID: "same"}, {ID: "loop", CurveKind: "circle", Normal: V3(0, 0, 1), Center: V3(2, 4, 5)}}},
		&Tessellation{FaceGroups: []FaceGroup{{ID: "repeated"}}, EdgeGroups: []EdgeGroup{{ID: "same"}, {ID: "same"}}},
	}
	ix := indexRepairs(groups)
	if ix.faces["unique"] == nil || ix.faces["split"] != nil || ix.faces["repeated"] != nil || ix.edges["bad"] != nil || ix.edges["ambiguous"] != nil || ix.edges["same"] != nil {
		t.Fatal("invalid candidate set")
	}
	ref := repairSlot{ReferenceBinding: ReferenceBinding{Kind: "edge", From: "old"}}
	c, err := ref.resolve(ix, "loop", false)
	if err != nil || c.Direction != V3(0, 0, 1) || c.Point != V3(2, 4, 5) {
		t.Fatal("lost circle axis", err, c)
	}
}
