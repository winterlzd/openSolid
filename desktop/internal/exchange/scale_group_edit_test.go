package exchange

import (
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// A legacy pattern produces a seed at X=0 and one logical body containing
// the cylinders at X=20 and X=40. The latter scales about X=30.
func groupedScalePart() *cad.Document {
	d := cad.NewDocument()
	d.RequireExact = true
	sk := addCircleSketch(d, "Seed", cad.PlaneXY(), 0, 0, 3)
	d.Features = []*cad.Feature{
		{ID: "base", Kind: cad.FeatExtrude, SketchID: sk.ID, Depth: 8, Op: "boss"},
		{ID: "row", Kind: cad.FeatPattern, SourceFeature: "base", Count: 3, Spacing: cad.V3(20, 0, 0)},
		{ID: "scale", Kind: cad.FeatScale, ScaleFactor: 1.2},
	}
	return d
}

func TestNativeGroupedScaleEdits(t *testing.T) {
	requireOCCT(t)
	for _, tc := range []struct {
		name  string
		edit  cad.Feature
		sizes []int
		x, y  float64
	}{
		{"move", cad.Feature{Kind: cad.FeatMoveCopyBody, Delta: cad.V3(0, 15, 0)}, []int{1, 2}, 20, 10},
		{"copy", cad.Feature{Kind: cad.FeatMoveCopyBody, Copy: true, Count: 1, Delta: cad.V3(0, 15, 0)}, []int{1, 2, 2}, 24, 6},
		{"keep", cad.Feature{Kind: cad.FeatDeleteKeepBody, KeepBodies: true}, []int{2}, 30, 0},
		{"delete", cad.Feature{Kind: cad.FeatDeleteKeepBody}, []int{1}, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := groupedScalePart()
			edit := tc.edit
			edit.ID, edit.BodyIndices = "edit", []int{1}
			d.Features = append(d.Features, &edit)
			var prev *cad.BuildResult
			for _, k := range []float64{1.2, .8} {
				d.Feature("scale").ScaleFactor = k
				b := d.RebuildFrom(prev)
				if err := ActivatePart(d, b, prev); err != nil || !b.HasNativeSolid() || len(b.Bodies) != len(tc.sizes) {
					t.Fatalf("group edit k=%g: %v, bodies=%d, issues=%v", k, err, len(b.Bodies), b.Issues)
				}
				rep := coldScaleReport(t, d)
				vol, area := 72*math.Pi*k*k*k, 66*math.Pi*k*k
				n := 0
				var dispersion float64
				for j, size := range tc.sizes {
					n += size
					gotV, gotA, ok := b.BodyMeasures(j)
					if !ok {
						t.Fatalf("lost native group %d", j)
					}
					assertRelNear(t, "group volume", gotV, vol*float64(size), 1e-8)
					assertRelNear(t, "group area", gotA, area*float64(size), 1e-8)
					if size == 1 {
						dispersion += tc.x * tc.x
					} else {
						// The two members are 10*k to each side of X=30.
						dispersion += 2 * ((30-tc.x)*(30-tc.x) + 100*k*k)
					}
				}
				for _, m := range []cad.ExactMetrics{*b.Kernel.Metrics, rep.Model, *rep.Readback} {
					if int(m.Solids) != n {
						t.Fatalf("members changed: got %d, want %d", m.Solids, n)
					}
					assertRelNear(t, "volume", m.Volume, float64(n)*vol, 1e-8)
					assertRelNear(t, "area", m.Area, float64(n)*area, 1e-8)
				}
				mass := rep.MassProperties
				assertRelNear(t, "centre X", mass.CenterOfMass.X, tc.x, 1e-8)
				assertRelNear(t, "centre Y", mass.CenterOfMass.Y, tc.y, 1e-8)
				assertRelNear(t, "centre Z", mass.CenterOfMass.Z, 4, 1e-8)
				assertRelNear(t, "Iyy per unit mass", mass.InertiaCOM.Iyy/mass.Mass, dispersion/float64(n)+k*k*(9./4+64./12), 1e-7)
				prev = b
			}
		})
	}
}

func TestNativeGroupedScaleAfterCut(t *testing.T) {
	requireOCCT(t)
	d := groupedScalePart()
	// Bore through one member of the pair. The group centre now depends
	// on both the mass removed from that member and the untouched member.
	bore := addCircleSketch(d, "Bore", planeZ(8), 21, 0, 1)
	scale := d.Feature("scale")
	d.Features = append(d.Features[:2], &cad.Feature{ID: "cut", Kind: cad.FeatExtrude, Op: "cut", SketchID: bore.ID, Reverse: true, Depth: 8}, scale)
	var prev *cad.BuildResult
	for _, v := range [][2]float64{{1, 1.2}, {1.4, 1.2}, {1.4, .8}, {1, 1.2}} {
		r, k := v[0], v[1]
		bore.Entities[0].Radius, scale.ScaleFactor = r, k
		b := d.RebuildFrom(prev)
		if err := ActivatePart(d, b, prev); err != nil || !b.HasNativeSolid() || len(b.Bodies) != 2 {
			t.Fatalf("group cut r=%g k=%g: %v, %v", r, k, err, b.Issues)
		}
		rep := coldScaleReport(t, d)
		pairWeight := 18 - r*r
		total := 9 + pairWeight
		pairX := (9*(20+40) - 21*r*r) / pairWeight
		centerX := pairWeight * pairX / total
		unit := 8 * math.Pi * k * k * k
		for j, w := range []float64{9, pairWeight} {
			got, _, ok := b.BodyMeasures(j)
			if !ok {
				t.Fatalf("lost body %d", j)
			}
			assertRelNear(t, "group volume", got, unit*w, 1e-8)
		}
		for _, m := range []cad.ExactMetrics{*b.Kernel.Metrics, rep.Model, *rep.Readback} {
			if m.Solids != 3 {
				t.Fatalf("lost group member: %+v", m)
			}
			assertRelNear(t, "volume after cut", m.Volume, total*unit, 1e-8)
			assertRelNear(t, "area after cut", m.Area, (198+16*r-2*r*r)*math.Pi*k*k, 1e-8)
		}
		// Integrate the parallel-axis terms separately. Total mass alone
		// cannot distinguish a shared centre from per-solid scaling.
		moment := func(x, radius, pivot float64) float64 {
			dx := pivot + (x-pivot)*k - centerX
			return radius * radius * (dx*dx + k*k*(radius*radius/4+64./12))
		}
		iyy := moment(0, 3, 0) + moment(20, 3, pairX) + moment(40, 3, pairX) - moment(21, r, pairX)
		mass := rep.MassProperties
		assertRelNear(t, "centre X", mass.CenterOfMass.X, centerX, 1e-8)
		assertRelNear(t, "Iyy per unit mass", mass.InertiaCOM.Iyy/mass.Mass, iyy/total, 1e-7)
		prev = b
	}
}
