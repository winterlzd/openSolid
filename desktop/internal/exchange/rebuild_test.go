package exchange

import (
	"bytes"
	"errors"
	"math"
	"os"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestExactCheckpointRebuildAndAppend(t *testing.T) {
	requireOCCT(t)
	d := cad.NewPresetPart("block")
	b := d.Rebuild()
	d.RequireExact = true
	err := ActivatePart(d, b, nil)
	if errors.Is(err, ErrLegacyWorker) && os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("pre-checkpoint local helper")
	}
	if err != nil || b.Kernel.Source != "occt" || !b.Kernel.NativeDisplay || b.Kernel.Steps != 1 || b.Kernel.Metrics.Faces != 6 {
		t.Fatalf("native block: %+v %v", b.Kernel, err)
	}
	assertRelNear(t, "block", b.ReportedVolume(), 48000, 1e-9)
	d.Features = append(d.Features, &cad.Feature{ID: "array", Kind: cad.FeatPattern, SourceFeature: d.Features[0].ID, Count: 3, Spacing: cad.V3(90, 0, 0), Op: "boss"})
	next := d.RebuildFrom(b)
	if err = ActivatePart(d, next, b); err != nil || next.Kernel.ReusedSteps != 1 || next.Kernel.Metrics.Solids != 3 {
		t.Fatalf("native array: %+v %v", next.Kernel, err)
	}
	p, err := d.ExactHistory(next)
	if err != nil {
		t.Fatal(err)
	}
	native := next.ExportPlan(p)
	if len(native.Steps) != 0 || len(native.BRep) == 0 {
		t.Fatal("export rebuilt accepted plan")
	}
	var buf bytes.Buffer
	out, err := Evaluate(native, "step", &buf)
	if err != nil || out.Readback == nil || out.Readback.Solids != 3 || buf.Len() == 0 {
		t.Fatal(err, out)
	}
	assertRelNear(t, "array", out.Readback.Volume, 144000, 1e-8)
	p.Steps = append(p.Steps, cad.ExactStep{Kind: 7, Owner: "broken-fillet", Values: []float64{0}})
	_, err = RebuildPart(p)
	var k *cad.KernelError
	if !errors.As(err, &k) || k.FeatureID != "broken-fillet" {
		t.Fatalf("missing failure owner: %v", err)
	}
}

func TestAnalyticThinAndIndependentBossArray(t *testing.T) {
	requireOCCT(t)
	for _, base := range []string{"shaft", "block"} {
		d := cad.NewPresetPart(base)
		f := d.Features[0]
		f.Thin = true
		f.ThinThickness = 2
		d.Features = append(d.Features, &cad.Feature{ID: "copies", Kind: cad.FeatPattern, SourceFeature: f.ID, Count: 3, Spacing: cad.V3(100, 0, 0), Op: "boss"})
		b := d.Rebuild()
		plan, err := d.ExactHistory(b)
		if err != nil {
			t.Fatal(base, err)
		}
		result, err := InspectPart(plan, 0)
		if err != nil || result.Model.Solids != 3 {
			t.Fatal(base, result.Model, err)
		}
		want := float64(44*44-40*40) * f.Depth
		if base == "shaft" {
			r := d.Sketches[0].Entities[0].Radius
			want = math.Pi * ((r+2)*(r+2) - r*r) * f.Depth
		}
		assertRelNear(t, base, result.Model.Volume, 3*want, 1e-8)
	}
}

func TestExactWholeBodyOperators(t *testing.T) {
	requireOCCT(t)
	d := cad.NewPresetPart("block")
	d.RequireExact = true
	b := d.Rebuild()
	err := ActivatePart(d, b, nil)
	if errors.Is(err, ErrLegacyWorker) && os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("pre-checkpoint worker")
	}
	if err != nil {
		t.Fatal(err)
	}
	add := func(f *cad.Feature, vol float64, n uint32) {
		t.Helper()
		d.Features = append(d.Features, f)
		next := d.RebuildFrom(b)
		if err := ActivatePart(d, next, b); err != nil || next.Kernel.Metrics.Solids != n {
			t.Fatalf("%s native: %v %+v", f.ID, err, next.Kernel)
		}
		assertRelNear(t, f.ID, next.ReportedVolume(), vol, 1e-7)
		assertRelNear(t, f.ID+" preview", next.Volume, vol, 1e-6)
		b = next
	}
	add(&cad.Feature{ID: "scale", Kind: cad.FeatScale, ScaleFactor: .5}, 6000, 1)
	add(&cad.Feature{ID: "copy", Kind: cad.FeatMoveCopyBody, Copy: true, Delta: cad.V3(10, 0, 0), Count: 1}, 12000, 2)
	add(&cad.Feature{ID: "intersect", Kind: cad.FeatCombine, CombineOp: "common"}, 3000, 1)
	add(&cad.Feature{ID: "shift", Kind: cad.FeatMoveCopyBody, Delta: cad.V3(12, 0, 0), RotZ: 90}, 3000, 1)
	add(&cad.Feature{ID: "mirror", Kind: cad.FeatMirror, MirrorPlane: "Right"}, 6000, 2)
	p, err := d.ExactHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	clean, err := InspectPart(p, 0)
	if err != nil {
		t.Fatal(err)
	}
	assertRelNear(t, "replayed", clean.Model.Volume, b.ReportedVolume(), 1e-7)
}

func TestExactDisplayPreservesDirectedCylinderAxis(t *testing.T) {
	requireOCCT(t)
	for _, reverse := range []bool{false, true} {
		d := cad.NewPresetPart("shaft")
		d.RequireExact = true
		d.Features[0].Reverse = reverse
		b := d.Rebuild()
		original := b.BodyTess[0]
		err := ActivatePart(d, b, nil)
		if errors.Is(err, ErrLegacyWorker) && os.Getenv("GITHUB_ACTIONS") != "true" {
			t.Skip("pre-checkpoint worker")
		}
		if err != nil || !b.Kernel.NativeDisplay {
			t.Fatalf("native shaft: %v %+v", err, b.Kernel)
		}
		var matches int
		for _, f := range original.FaceGroups {
			if f.SurfaceKind != cad.SurfaceCylinder {
				continue
			}
			for _, g := range b.BodyTess[0].FaceGroups {
				if f.ID != g.ID {
					continue
				}
				matches++
				if f.Normal.Dot(g.Normal) < 1-1e-10 || f.Origin.Sub(g.Origin).Cross(g.Normal).Len() > 1e-7 {
					t.Fatalf("axis changed: %+v -> %+v", f, g)
				}
			}
		}
		if matches != 1 {
			t.Fatalf("matched %d directed axes", matches)
		}
	}
}
