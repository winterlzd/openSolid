package exchange

import (
	"bytes"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestNativeCurvedTextRebuild(t *testing.T) {
	requireOCCT(t)
	for _, name := range []string{"arc extrusion", "circle revolve", "ellipse arc revolve", "spline revolve"} {
		t.Run(name, func(t *testing.T) {
			d := cad.NewDocument()
			d.RequireExact = true
			center := cad.V2(40, 7)
			guide := &cad.Entity{ID: "baseline", Construction: true, Kind: cad.EntityCircle, Pts: []cad.Vec2{center}}
			label := &cad.Entity{ID: "label", Kind: cad.EntityText, TextCurveID: guide.ID, Text: "I", TextHeight: 10, Pts: []cad.Vec2{{}}}
			s := &cad.Sketch{ID: "section", Plane: cad.PlaneXY(), Support: "Front", Entities: []*cad.Entity{label, guide}}
			f := &cad.Feature{ID: "boss", Name: "boss", SketchID: s.ID, Kind: cad.FeatRevolve, Op: "boss", Axis: "y", Angle: 180}
			d.Sketches = []*cad.Sketch{s}
			d.Features = []*cad.Feature{f}

			solids := uint32(1)
			var wantVolume float64
			switch name {
			case "arc extrusion":
				guide.Kind, guide.CW = cad.EntityArc, true
				label.Text, label.TextBold, label.TextItalic, label.TextSpacing = "AB", true, true, 145
				f.Kind, f.Depth = cad.FeatExtrude, 4
				solids = 2
				// Rigid glyph placement preserves the area of both letters and their counters.
				flat := label.Clone()
				flat.TextCurveID = ""
				check := (&cad.Sketch{Plane: cad.PlaneXY(), Entities: []*cad.Entity{flat}}).ExactProfile()
				if !check.Eligible || check.Loops != 5 {
					t.Fatalf("flat control section %+v", check)
				}
				wantVolume = check.Area * f.Depth
			case "ellipse arc revolve":
				guide.Kind, guide.CW = cad.EntityPartialEllipse, true
				guide.StartAngle, guide.EndAngle, guide.Rotation = .27, -1., -.25
			case "spline revolve":
				guide.Kind = cad.EntitySpline
			}
			var previous *cad.BuildResult
			for _, r := range []float64{32, 43} {
				switch guide.Kind {
				case cad.EntityCircle:
					guide.Radius = r
					// Pappus: the 1.6 × 10 mm rectangle's centroid is 0.6 mm
					// before the 2.2 mm advance centre and 5 mm inward.
					a := 2.2 / r
					x := center.X + (r-5)*math.Cos(a) + .6*math.Sin(a)
					wantVolume = math.Pi * x * 16
				case cad.EntityArc:
					guide.Pts = []cad.Vec2{center, center.Add(cad.V2(0, r)), center.Add(cad.V2(r, 0))}
				case cad.EntityPartialEllipse:
					guide.Rx, guide.Ry = r, r/2
				case cad.EntitySpline:
					guide.Pts = []cad.Vec2{{X: r, Y: 7}, {X: 61, Y: 16}, {X: 80, Y: 5}}
				}
				if guide.Kind == cad.EntityPartialEllipse || guide.Kind == cad.EntitySpline {
					// Verify the displayed rectangle's centroid against the actual solid.
					loops := cad.TextLoopsInSketch(s, label)
					if len(loops) != 1 || len(loops[0]) != 4 {
						t.Fatalf("invalid text preview %v", loops)
					}
					wantVolume = math.Pi * 16 * .5 * (loops[0][0].X + loops[0][2].X)
				}
				b := d.RebuildFrom(previous)
				if err := ActivatePart(d, b, previous); err != nil || b.Kernel.Source != "occt" || b.Kernel.Metrics == nil {
					t.Fatalf("activation r=%g: %v %+v, build=%s", r, err, b.Kernel, b.Error)
				}
				if b.Kernel.Metrics.Solids != solids || b.Kernel.ReusedSteps != 0 {
					t.Fatalf("incorrect or stale native result: %+v", b.Kernel)
				}
				assertRelNear(t, "OCCT volume", b.Kernel.Metrics.Volume, wantVolume, 1e-7)
				previous = b
			}
			p, err := d.ExactHistory(previous)
			if err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			report, err := Evaluate(p, "step", &buf)
			if err != nil || report.Readback == nil || report.Readback.Solids != solids {
				t.Fatalf("STEP readback %+v: %v", report.Readback, err)
			}
			assertRelNear(t, "STEP volume", report.Readback.Volume, wantVolume, 2e-6)
			again := d.RebuildFrom(previous)
			if err := ActivatePart(d, again, previous); err != nil || again.Kernel.ReusedSteps != len(p.Steps) {
				t.Fatalf("unchanged checkpoint %+v: %v", again.Kernel, err)
			}
			label.TextCurveID = "deleted"
			broken := d.RebuildFrom(again)
			if err := ActivatePart(d, broken, again); err == nil || broken.HasNativeSolid() || broken.Kernel.ReusedSteps != 0 {
				t.Fatalf("broken baseline reused geometry %+v: %v", broken.Kernel, err)
			}
			label.TextCurveID = guide.ID
			restored := d.RebuildFrom(again)
			if err := ActivatePart(d, restored, again); err != nil || restored.Kernel.ReusedSteps != len(p.Steps) {
				t.Fatalf("broken edit mutated verified checkpoint %+v: %v", restored.Kernel, err)
			}
		})
	}
}
