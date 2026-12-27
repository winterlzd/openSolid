package exchange

import (
	"bytes"
	"maps"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The reference area is the circular segment above the shifted diameter.
// Both endpoints move, so reusing a half-circle or offsetting its display
// chords cannot yield this volume.
func TestNativeCircularMiters(t *testing.T) {
	requireOCCT(t)
	segment := func(r, d float64) float64 {
		rho := r + d
		return rho*rho*(math.Pi/2+math.Asin(d/rho)) + d*math.Sqrt(rho*rho-d*d)
	}
	lens := func(r float64) float64 {
		return 2 * (r*r*math.Acos(6/r) - 6*math.Sqrt(r*r-36))
	}
	for _, kind := range []string{"thinExtrude", "thinRevolve", "openSheet", "arcLens", "mixedWires"} {
		t.Run(kind, func(t *testing.T) {
			d := cad.NewDocument()
			d.RequireExact = true
			sk := &cad.Sketch{ID: "sk", Support: "Front", Plane: cad.PlaneXY()}
			f := &cad.Feature{ID: "wall", Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 5, Thin: true, ThinType: "midplane", ThinThickness: 2}
			d.Sketches, d.Features = []*cad.Sketch{sk}, []*cad.Feature{f}
			solids := uint32(1)
			check := func(prior *cad.BuildResult, volume float64) *cad.BuildResult {
				t.Helper()
				b := d.RebuildFrom(prior)
				if err := ActivatePart(d, b, prior); err != nil || b.Kernel.Source != "occt" || b.Kernel.Metrics == nil || b.Kernel.Metrics.Solids != solids {
					t.Fatalf("source %+v: %v, build %q, feature %q", b.Kernel, err, b.Error, f.Error)
				}
				if status, _ := d.ExactReadiness(b); !status.Ready || !b.HasNativeSolid() {
					t.Fatalf("missing native result despite successful activation: %+v", status)
				}
				if kind != "thinRevolve" && b.Kernel.Metrics.Cylinders < 2 {
					t.Fatalf("missing circular supports: %+v", b.Kernel.Metrics)
				}
				assertRelNear(t, "OCCT miter volume", b.Kernel.Metrics.Volume, volume, 1e-7)
				plan, err := d.ExactHistory(b)
				if err != nil {
					t.Fatal(err)
				}
				var buf bytes.Buffer
				report, err := Evaluate(plan, "step", &buf)
				if err != nil || report.Readback == nil || report.Readback.Solids != solids {
					t.Fatalf("STEP readback %+v: %v", report.Readback, err)
				}
				if kind != "thinRevolve" && report.Readback.Cylinders < 2 {
					t.Fatalf("STEP lost analytic walls: %+v", report.Readback)
				}
				assertRelNear(t, "STEP miter volume", report.Readback.Volume, volume, 2e-6)
				return b
			}
			r := 8.
			center := cad.V2(25, 0)
			left, right := cad.V2(25-r, 0), cad.V2(25+r, 0)
			line := &cad.Entity{ID: "base", Kind: cad.EntityLine, Pts: []cad.Vec2{left, right}}
			arc := &cad.Entity{ID: "rim", Kind: cad.EntityArc, Pts: []cad.Vec2{center, right, left}, Radius: r}
			sk.Entities = []*cad.Entity{line, arc}
			area := segment(r, 1) - segment(r, -1)
			switch kind {
			case "thinRevolve":
				f.Kind, f.Axis, f.Angle = cad.FeatRevolve, "y", 120
				check(nil, area*center.X*f.Angle*math.Pi/180)
			case "openSheet":
				line.Pts[0], arc.Pts[2] = center, cad.V2(center.X, r)
				surface := &cad.Feature{ID: "sheet", Kind: cad.FeatSurfaceExtrude, SketchID: sk.ID, Op: "surface", Depth: 5}
				f = &cad.Feature{ID: "wall", Kind: cad.FeatThicken, SourceFeature: surface.ID, Op: "boss", Thickness: 2, Midplane: true}
				d.Features = []*cad.Feature{surface, f}
				base := check(nil, .5*area*surface.Depth)
				// Rebuild through a signed offset and then a change in span.
				// The diameter and circular wire must still meet on both sides.
				offset := &cad.Feature{ID: "offset", Kind: cad.FeatSurfaceOffset, SourceFeature: surface.ID, Op: "surface", Distance: 1}
				extend := &cad.Feature{ID: "extend", Kind: cad.FeatSurfaceExtend, SourceFeature: offset.ID, Op: "surface", Distance: 2, ExtendSide: "v1"}
				f.SourceFeature = extend.ID
				d.Features = []*cad.Feature{surface, offset, extend, f}
				for _, shift := range []float64{1, -.5} {
					offset.Distance = shift
					base = check(base, .5*(segment(r, shift+1)-segment(r, shift-1))*(surface.Depth+extend.Distance))
				}
			case "arcLens":
				hi, lo := cad.V2(26, 8), cad.V2(26, -8)
				sk.Entities = []*cad.Entity{
					{ID: "a", Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(20, 0), lo, hi}, Radius: 10},
					{ID: "b", Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(32, 0), hi, lo}, Radius: 10},
				}
				check(nil, (lens(11)-lens(9))*f.Depth)
			case "mixedWires":
				line.Pts[0], arc.Pts[2] = center, cad.V2(center.X, r)
				sk.Entities = append(sk.Entities,
					&cad.Entity{ID: "tail", Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(50, 0), cad.V2(60, 0)}},
					&cad.Entity{ID: "outer", Kind: cad.EntityCircle, Pts: []cad.Vec2{{X: 100}}, Radius: 9},
					&cad.Entity{ID: "inner", Kind: cad.EntityCircle, Pts: []cad.Vec2{{X: 100}}, Radius: 5})
				solids = 4
				area = .5*area + 20 + 56*math.Pi
				first := check(nil, area*f.Depth)
				names := maps.Clone(f.ProfileNames)
				sk.Entities[0], sk.Entities[2] = sk.Entities[2], sk.Entities[0]
				f.Depth = 7
				check(first, area*f.Depth)
				data, err := d.Marshal()
				if err != nil {
					t.Fatal(err)
				}
				d, err = cad.UnmarshalDocument(data)
				if err != nil {
					t.Fatal(err)
				}
				f = d.Features[0]
				check(nil, area*f.Depth)
				if len(names) < 10 || !maps.Equal(names, f.ProfileNames) {
					t.Fatalf("wall references changed after reordering: %v -> %v", names, f.ProfileNames)
				}
			default:
				first := check(nil, area*f.Depth)
				names := maps.Clone(f.ProfileNames)
				f.ThinThickness = 3
				sk.Entities[0], sk.Entities[1] = arc, line
				changed := check(first, (segment(r, 1.5)-segment(r, -1.5))*f.Depth)
				if len(names) != 4 || !maps.Equal(names, f.ProfileNames) || changed.Kernel.ReusedSteps != 0 {
					t.Fatalf("lost wall identity or stale checkpoint: %v -> %v, %+v", names, f.ProfileNames, changed.Kernel)
				}
				f.ThinThickness, f.ThinType = r/2, "reverse"
				broken := d.RebuildFrom(changed)
				if err := ActivatePart(d, broken, changed); err == nil || broken.HasNativeSolid() || !changed.HasNativeSolid() {
					t.Fatal("accepted a collapsed inner wire or retained a stale solid")
				}
			}
		})
	}
}
