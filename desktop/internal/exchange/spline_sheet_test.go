package exchange

import (
	"bytes"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Test the worker wire contract directly, independent of the high-level
// generator. This rational quadratic has an analytic quarter-cylinder area.
func TestRationalPatchWireFormat(t *testing.T) {
	requireOCCT(t)
	p := []float64{6, 1, 1, 0,
		2, 1, 3, 2,
		0, 0, 0, 1, 1, 1,
		0, 0, 1, 1,
	}
	for _, z := range []float64{0, 12} {
		p = append(p, 8, 0, z, 1, 8, 8, z, math.Sqrt(.5), 0, 8, z, 1)
	}
	plan := &cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 11, Values: p}}}
	for _, f := range []string{"step", "iges"} {
		var buf bytes.Buffer
		r, err := Evaluate(plan, f, &buf)
		if err != nil || r.Readback == nil || buf.Len() == 0 || r.MassProperties != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for _, m := range []cad.ExactMetrics{r.Model, *r.Readback} {
			if m.SurfaceFaces != 1 || m.Solids != 0 {
				t.Fatal(m)
			}
			assertRelNear(t, "quarter cylinder", m.SurfaceArea, 48*math.Pi, 1e-6)
		}
	}
	for _, bad := range []struct {
		index int
		value float64
	}{{1, 2}, {2, 2}, {4, 3}, {5, 1.5}, {6, 65}, {10, .1}, {11, -1}, {14, .3}, {21, 0}, {25, -1}} {
		q := append([]float64(nil), p...)
		q[bad.index] = bad.value
		plan.Steps[0].Values = q
		if _, err := InspectPart(plan, 0); err == nil {
			t.Errorf("invalid value at %d accepted", bad.index)
		}
	}
	for _, q := range [][]float64{p[:4], p[:9], p[:len(p)-1], append(p, 7)} {
		plan.Steps[0].Values = q
		if _, err := InspectPart(plan, 0); err == nil {
			t.Error("wrong patch length accepted")
		}
	}
}

func TestSurfacePatchExchange(t *testing.T) {
	requireOCCT(t)
	verify := func(t *testing.T, d *cad.Document, area, volume float64) {
		t.Helper()
		b := d.Rebuild()
		if err := d.CheckGeometryHistory(b); err != nil {
			t.Fatalf("%v: %v %v", err, b.Error, b.Warnings)
		}
		plan, err := d.ExactHistory(b)
		if err != nil {
			t.Fatal(err)
		}
		for _, format := range []string{"step", "iges"} {
			var buf bytes.Buffer
			r, err := Evaluate(plan, format, &buf)
			if err != nil || r.Readback == nil || buf.Len() == 0 {
				t.Fatalf("%s: %v", format, err)
			}
			if (r.MassProperties != nil) != (volume > 0) {
				t.Fatal("invalid solid mass")
			}
			for _, m := range []cad.ExactMetrics{r.Model, *r.Readback} {
				if (m.Solids == 1) != (volume > 0) || (m.SurfaceFaces > 0) != (area > 0) {
					t.Fatal(m)
				}
				assertRelNear(t, format+" free sheet area", m.SurfaceArea, area, 1e-6)
				assertRelNear(t, format+" volume", m.Volume, volume, 1e-6)
			}
		}
	}
	t.Run("TrimmedQuarterCylinder", func(t *testing.T) {
		net := &cad.SurfaceNet{DegreeU: 2, DegreeV: 1}
		for _, z := range []float64{0, 12} {
			net.Points = append(net.Points, [][]float64{{8, 0, z}, {8, 8, z, math.Sqrt(.5)}, {0, 8, z}})
		}
		d := cad.NewDocument()
		d.Features = []*cad.Feature{
			{ID: "sheet", Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: net},
			{ID: "bottom", Kind: cad.FeatSurfaceTrim, Op: "surface", SourceFeature: "sheet", TrimPlane: "Front", TrimOffset: 2.5},
			{ID: "top", Kind: cad.FeatSurfaceTrim, Op: "surface", SourceFeature: "bottom", TrimPlane: "Front", TrimOffset: 8.5, Reverse: true},
		}
		verify(t, d, 24*math.Pi, 0)
	})
	t.Run("RepeatedInteriorKnots", func(t *testing.T) {
		net := &cad.SurfaceNet{DegreeU: 2, DegreeV: 1, KnotsU: []float64{0, 0, 0, .25, .25, 1, 1, 1}}
		for _, y := range []float64{0, 10} {
			net.Points = append(net.Points, [][]float64{{0, y, 0}, {2, y, 0}, {4, y, 0}, {7, y, 3}, {10, y, 6}})
		}
		d := cad.NewDocument()
		d.Features = []*cad.Feature{{ID: "fold", Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: net}}
		verify(t, d, 10*(4+6*math.Sqrt2), 0)
	})
	t.Run("RationalCoons", func(t *testing.T) {
		d := cad.NewDocument()
		for _, y := range []float64{0, 12} {
			name := "bottom"
			if y != 0 {
				name = "top"
			}
			pl := cad.PlaneXY()
			pl.Origin.Z = y
			d.Sketches = append(d.Sketches, &cad.Sketch{ID: name, Plane: pl, Entities: []*cad.Entity{
				{ID: name + "arc", Kind: cad.EntityArc, Pts: []cad.Vec2{{X: 0, Y: 0}, {X: 8, Y: 0}, {X: 0, Y: 8}}},
			}})
		}
		for _, name := range []string{"right", "left"} {
			pl := cad.Plane{XDir: cad.V3(0, 0, 1), YDir: cad.V3(1, 0, 0), Origin: cad.V3(0, 8, 0)}
			if name == "left" {
				pl.Origin = cad.V3(8, 0, 0)
			}
			d.Sketches = append(d.Sketches, &cad.Sketch{ID: name, Plane: pl, Entities: []*cad.Entity{
				{ID: name + "side", Kind: cad.EntityLine, Pts: []cad.Vec2{{X: 0}, {X: 12}}},
			}})
		}
		d.Features = []*cad.Feature{{ID: "wall", Kind: cad.FeatSurfaceBoundary, Op: "surface", RationalPatch: true, ProfileSketchIDs: []string{"bottom", "right", "top", "left"}}}
		verify(t, d, 48*math.Pi, 0)
	})
	t.Run("QuinticBlendAndCaps", func(t *testing.T) {
		d, _, _ := ruledFixture("loft")
		d.Sketches = d.Sketches[:2]
		d.RequireExact = true
		d.Features = []*cad.Feature{
			{ID: "blend", Kind: cad.FeatSurfaceBlend, Op: "surface", ProfileSketchIDs: []string{"a", "b"}, Continuity: "G2", RationalPatch: true},
			{ID: "bottom", Kind: cad.FeatSurfaceFill, SketchID: "a", Op: "surface"},
			{ID: "top", Kind: cad.FeatSurfaceFill, SketchID: "b", Op: "surface"},
			{ID: "closed", Kind: cad.FeatSurfaceKnit, SurfaceIDs: []string{"blend", "bottom", "top"}, Op: "boss"},
		}
		// Integral of (15-7s)^2 over [0,1], s=10t^3-15t^4+6t^5.
		// Integral(s)=1/2 and integral(s^2)=181/462.
		verify(t, d, 0, math.Pi*24*(15*8+49.*181/462))
	})
}
