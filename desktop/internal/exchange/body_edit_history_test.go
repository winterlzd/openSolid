package exchange

import (
	"bytes"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Exercise actual modelling history, not a hand-built worker packet. An
// independently replayed STEP and the incremental archive must agree.
func checkBodyHistory(t *testing.T, d *cad.Document, previous *cad.BuildResult, n int, vol, x float64) *cad.BuildResult {
	t.Helper()
	b := d.RebuildFrom(previous)
	if len(b.Issues) != 0 || len(b.Bodies) != n {
		t.Fatalf("body history: %v (%d)", b.Issues, len(b.Bodies))
	}
	if err := ActivatePart(d, b, previous); err != nil || b.Kernel.Source != "occt" || int(b.Kernel.Metrics.Solids) != n {
		t.Fatalf("native history: %v %+v", err, b.Kernel)
	}
	assertRelNear(t, "native volume", b.ReportedVolume(), vol, 1e-7)
	data, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	cold, err := cad.UnmarshalDocument(data)
	if err != nil {
		t.Fatal(err)
	}
	cb := cold.Rebuild()
	plan, err := cold.ExactHistory(cb)
	if err != nil {
		t.Fatal(err, cb.Issues)
	}
	var out bytes.Buffer
	r, err := Evaluate(plan, "step", &out)
	if err != nil || r.Readback == nil || int(r.Readback.Solids) != n || r.MassProperties == nil || out.Len() == 0 {
		t.Fatalf("readback: %v %+v", err, r)
	}
	assertRelNear(t, "cold STEP volume", r.Readback.Volume, vol, 1e-7)
	if math.Abs(r.MassProperties.CenterOfMass.X-x) > 1e-6 {
		t.Fatalf("wrong body: x = %v want %v", r.MassProperties.CenterOfMass.X, x)
	}
	return b
}

func TestBodyHistoryOrderedSubtraction(t *testing.T) {
	requireOCCT(t)
	d := cad.NewPresetPart("block")
	d.RequireExact = true
	copy := &cad.Feature{ID: "copy", Kind: cad.FeatMoveCopyBody, Copy: true, Count: 2, Delta: cad.V3(10, 0, 0)}
	d.Features = append(d.Features, copy)
	b := d.Rebuild()
	if err := ActivatePart(d, b, nil); err != nil {
		t.Fatal(err)
	}
	// Main body is the first copy. The second copy is not a tool.
	d.Features = append(d.Features, &cad.Feature{ID: "cut", Kind: cad.FeatCombine, CombineOp: "subtract", BodyIndices: []int{1, 0}})
	b = checkBodyHistory(t, d, b, 2, 60000, (25.*12000+20*48000)/60000)
	if b.Kernel.ReusedSteps != 2 || b.Kernel.Retried {
		t.Fatal(b.Kernel)
	}
	copy.Delta.X = 15
	b = checkBodyHistory(t, d, b, 2, 66000, (27.5*18000+30*48000)/66000)
	d.Features = append(d.Features, &cad.Feature{ID: "keep", Kind: cad.FeatDeleteKeepBody, BodyIndices: []int{0}, KeepBodies: true})
	checkBodyHistory(t, d, b, 1, 18000, 27.5)
}

func TestBodyHistorySplitAndEdit(t *testing.T) {
	requireOCCT(t)
	d := cad.NewPresetPart("block")
	d.RequireExact = true
	split := &cad.Feature{ID: "split", Kind: cad.FeatSplitBody, MirrorPlane: "Right"}
	d.Features = append(d.Features, split)
	b := checkBodyHistory(t, d, nil, 2, 48000, 0)
	d.Features = append(d.Features, &cad.Feature{ID: "move", Kind: cad.FeatMoveCopyBody, BodyIndices: []int{0}, Delta: cad.V3(40, 0, 0)})
	b = checkBodyHistory(t, d, b, 2, 48000, 20)
	d.Features = append(d.Features, &cad.Feature{ID: "keep", Kind: cad.FeatDeleteKeepBody, BodyIndices: []int{1}})
	b = checkBodyHistory(t, d, b, 1, 24000, 50)
	d.Features[0].Depth = 45
	checkBodyHistory(t, d, b, 1, 36000, 50)
	d.Features = d.Features[:2]
	split.ConsumeBodies = []int{0}
	checkBodyHistory(t, d, nil, 1, 36000, -10)
}

func TestBodyHistoryCoincidentScopeRefusesRebinding(t *testing.T) {
	requireOCCT(t)
	d := cad.NewPresetPart("block")
	d.RequireExact = true
	d.Features = append(d.Features, &cad.Feature{ID: "mirror", Kind: cad.FeatMirror, MirrorPlane: "Right"},
		&cad.Feature{ID: "delete", Kind: cad.FeatDeleteKeepBody, BodyIndices: []int{0}})
	b := d.Rebuild()
	if err := ActivatePart(d, b, nil); err == nil || b.Kernel.FeatureID != "delete" || b.Kernel.Metrics != nil {
		t.Fatal("ambiguous body accepted", err, b.Kernel)
	}
}
