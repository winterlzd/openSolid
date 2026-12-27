package exchange

import (
	"bytes"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Exercise the actual native checkpoint, not only successful plan encoding.
// The STEP translator must recover the same disconnected solids and bores.
func TestNativeProfileRegions(t *testing.T) {
	requireOCCT(t)
	circle := func(id string, x, r float64) *cad.Entity {
		return &cad.Entity{ID: id, Kind: cad.EntityCircle, Pts: []cad.Vec2{{X: x}}, Radius: r}
	}
	for _, name := range []string{"nested", "selected", "thinArc", "thinChain", "font", "revolve", "draft", "pattern"} {
		t.Run(name, func(t *testing.T) {
			d := cad.NewDocument()
			d.RequireExact = true
			sk := &cad.Sketch{ID: "sk", Support: "Front", Plane: cad.PlaneXY()}
			f := &cad.Feature{ID: "boss", Name: "boss", Kind: cad.FeatExtrude, Op: "boss", SketchID: sk.ID, Depth: 5}
			d.Sketches = []*cad.Sketch{sk}
			d.Features = []*cad.Feature{f}
			solids := uint32(2)
			var volume float64
			switch name {
			case "nested":
				sk.Entities = []*cad.Entity{circle("core", 0, 2), circle("outer", 0, 10), circle("hole", 0, 5), circle("side", 18, 3)}
				volume, solids = math.Pi*(4+100-25+9)*5, 3
			case "selected":
				sk.Entities = []*cad.Entity{circle("a", 0, 4), circle("omit", 16, 3)}
				side := &cad.Sketch{ID: "side", Plane: cad.PlaneXY(), Entities: []*cad.Entity{circle("b", 3, 2)}}
				side.Plane.Origin.X = 30
				side.Plane.XDir, side.Plane.YDir = cad.V3(0, 1, 0), cad.V3(1, 0, 0)
				d.Sketches = append(d.Sketches, side)
				f.ProfileSketchIDs = []string{side.ID}
				f.ContourIDs = []string{sk.ProfileCells()[0].ID, side.ProfileCells()[0].ID}
				volume = math.Pi * 20 * 5
			case "thinArc", "thinChain":
				sk.Entities = []*cad.Entity{{ID: "arc", Kind: cad.EntityArc, Pts: []cad.Vec2{{}, {X: 10}, {Y: 10}}}}
				f.Thin, f.ThinThickness, f.ThinType = true, 2, "midplane"
				volume, solids = math.Pi*(121-81)/4*5, 1
				if name == "thinChain" {
					sk.Entities = append(sk.Entities, &cad.Entity{ID: "end", Kind: cad.EntityLine, Pts: []cad.Vec2{{Y: 10}, {X: -12, Y: 10}}})
					volume += 12 * 2 * 5
				}
			case "font":
				sk.Entities = []*cad.Entity{{ID: "text", Kind: cad.EntityText, Text: "AB", TextHeight: 9, Pts: []cad.Vec2{{}}, Rotation: .3, TextItalic: true}}
				info := sk.ExactProfile()
				if !info.Eligible || info.Loops != 5 {
					t.Fatalf("glyph outline: %+v", info)
				}
				volume = info.Area * 5
			case "revolve":
				f.Kind, f.Axis, f.Angle = cad.FeatRevolve, "y", 180
				sk.Entities = []*cad.Entity{circle("a", 10, 2), circle("b", 20, 3)}
				volume = math.Pi * math.Pi * (10*4 + 20*9)
			case "draft":
				f.Draft = 4
				f.DraftOutward = true
				sk.Entities = []*cad.Entity{circle("a", 0, 2), circle("b", 14, 3)}
				for _, r := range []float64{2, 3} {
					end := r + 5*math.Tan(math.Pi/45)
					volume += math.Pi * 5 * (r*r + r*end + end*end) / 3
				}
			case "pattern":
				sk.Entities = []*cad.Entity{circle("a", 0, 2), circle("b", 14, 3)}
				d.Features = append(d.Features, &cad.Feature{ID: "pattern", Kind: cad.FeatPattern, SourceFeature: f.ID, Count: 2, Spacing: cad.V3(35, 0, 0)})
				volume, solids = math.Pi*13*5*2, 4
			}
			b := d.Rebuild()
			if err := ActivatePart(d, b, nil); err != nil {
				t.Fatalf("activation %v, build %s, feature %s", err, b.Error, f.Error)
			}
			if summary, _ := d.ExactReadiness(b); !summary.Ready || b.Kernel.Source != "occt" || b.Kernel.Metrics == nil {
				t.Fatalf("unexpected fallback: %+v %+v", b.Kernel, summary)
			}
			if b.Kernel.Metrics.Solids != solids {
				t.Fatalf("solid count %+v, want %d", b.Kernel.Metrics, solids)
			}
			if len(b.Bodies) == 1 && (name == "nested" || name == "selected") {
				mass, _, ok := b.BodyMeasures(0)
				if !ok || !b.HasNativeSolid() || len(b.OutputBodies()) != 1 {
					t.Fatalf("missing compound measurements: %+v", b.Kernel)
				}
				assertRelNear(t, "compound volume", mass, volume, 1e-7)
			}
			assertRelNear(t, "analytic volume", b.Kernel.Metrics.Volume, volume, 1e-7)
			plan, err := d.ExactHistory(b)
			if err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			report, err := Evaluate(plan, "step", &buf)
			if err != nil || report.Readback == nil || report.Readback.Solids != solids {
				t.Fatalf("STEP readback %+v: %v", report.Readback, err)
			}
			assertRelNear(t, "STEP volume", report.Readback.Volume, volume, 2e-6)
			again := d.RebuildFrom(b)
			if err := ActivatePart(d, again, b); err != nil || again.Kernel.ReusedSteps != len(plan.Steps) {
				t.Fatalf("checkpoint %+v %v", again.Kernel, err)
			}
		})
	}
}
