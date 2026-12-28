package cad

import (
	"strings"
	"testing"
)

func TestBodySelectorCoverage(t *testing.T) {
	cap := FaceSurface{Kind: SurfacePlane, Planar: true, Origin: V3(2, 4, 5), Normal: V3(0, 0, 1)}
	back := FaceSurface{Kind: SurfacePlane, Planar: true, Origin: V3(28, 6, 5), Normal: V3(0, 0, -1)}
	cyl := FaceSurface{Kind: SurfaceCylinder, Radius: 3, Normal: V3(0, 0, 1)}
	if sameSupport(cap, back) {
		t.Fatal("display orientation ignored")
	}
	for _, rows := range [][][]FaceSurface{
		{{cap}, {back}},
		{{cap, cap}, {back, cyl}},
		{{back, cyl}, {cap}},
	} {
		if err := checkBodySelectors(rows); err == nil {
			t.Fatal("indistinguishable selectors", rows)
		}
	}
	copy := cyl
	copy.Origin.X = 20
	if err := checkBodySelectors([][]FaceSurface{{cap, cyl}, {back, copy}}); err != nil {
		t.Fatal("distinct axes", err)
	}
	back.Origin.Z += .001
	if err := checkBodySelectors([][]FaceSurface{{cap}, {back}}); err != nil {
		t.Fatal("distinct planes", err)
	}
}

// A true elliptic stretch leaves no circular support. Although the bodies
// are disjoint and the cap origins differ, all cap supports coincide.
func TestBodySelectorAfterGroupedScale(t *testing.T) {
	d := scaleRetryPart()
	scale := d.Feature("scale")
	d.Features = []*Feature{d.Feature("base"), d.Feature("row"), scale}
	scale.ScaleX, scale.ScaleZ = 1.5, .8
	prefix := d.RebuildFrom(nil)
	if len(prefix.Issues) > 0 || len(prefix.Bodies) != 2 {
		t.Fatal(prefix.Issues)
	}
	if _, err := d.ExactHistory(prefix); err != nil {
		t.Fatal("scale itself has distinct seed cylinders", err)
	}
	tracker := &scaleInputs{probe: func(*ExactPlan, []float64) ([]Vec3, int, error) {
		t.Fatal("sent an ambiguous partition to the probe")
		return nil, 0, nil
	}}
	if err := tracker.measure(d, prefix, len(d.Features)); err == nil || !strings.Contains(err.Error(), "歧义") {
		t.Fatalf("probe accepted common planes: %v", err)
	}
	d.Features = append(d.Features, &Feature{ID: "move", Kind: FeatMoveCopyBody, BodyIndices: []int{1}, Delta: V3(0, 15, 0)})
	prev := prefix
	for _, ambiguous := range []bool{true, false, true} {
		scale.ScaleX, scale.ScaleZ = 0, 0
		if ambiguous {
			scale.ScaleX, scale.ScaleZ = 1.5, .8
		}
		b := d.RebuildFrom(prev)
		ready, _ := d.ExactReadiness(b)
		_, err := d.ExactHistory(b)
		if len(b.Issues) > 0 || ready.Ready == ambiguous || (err != nil) != ambiguous || err != nil && !strings.Contains(err.Error(), "歧义") {
			t.Fatalf("ambiguous=%v issues=%v ready=%v history=%v", ambiguous, b.Issues, ready, err)
		}
		if ambiguous {
			err = b.ActivateNative(d, prev, func(*ExactPlan) (*ImportedBody, *ExactMetrics, error) {
				t.Fatal("ambiguous plan reached worker")
				return nil, nil, nil
			})
			if err == nil || b.Kernel.FeatureID != "move" || b.Kernel.Metrics != nil {
				t.Fatal("failed to isolate rejected edit", err, b.Kernel)
			}
		}
		prev = b
	}
}
