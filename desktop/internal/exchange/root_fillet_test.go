package exchange

import (
	"bytes"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The plate end turns after the end of the boss. For a sufficiently wide
// roll the tangent line on the plate is longer than the selected edge.
func rootFixture(t *testing.T, plane cad.Plane, r, slope float64) (*cad.Document, float64) {
	t.Helper()
	const R, d, L, W = 12., 5., 17., 31.
	doc := cad.NewDocument()
	pts := []cad.Vec2{cad.V2(0, 0), cad.V2(0, -L), cad.V2(R, -L), cad.V2(W, -L-slope*(W-R)), cad.V2(W, 0)}
	if slope == 0 {
		pts = append(pts[:2], pts[3:]...)
	}
	sk := &cad.Sketch{ID: doc.NewID("sk"), Name: "plate", Plane: plane}
	for i, a := range pts {
		sk.Entities = append(sk.Entities, &cad.Entity{ID: doc.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{a, pts[(i+1)%len(pts)]}})
	}
	doc.Sketches = append(doc.Sketches, sk)
	circle := addCircleSketch(doc, "boss", cad.Plane{Origin: plane.Origin, XDir: plane.XDir, YDir: plane.Normal().Scale(-1)}, 0, 0, R)
	doc.Features = []*cad.Feature{
		{ID: doc.NewID("f"), Name: "plate", Kind: cad.FeatExtrude, Op: "boss", SketchID: sk.ID, Depth: 2 * d, Midplane: true, EndCondition: "midplane"},
		{ID: doc.NewID("f"), Name: "boss", Kind: cad.FeatExtrude, Op: "boss", SketchID: circle.ID, Depth: L, Reverse: true, Merge: true},
	}
	f := &cad.Feature{Kind: cad.FeatFillet, Radius: r}
	addDetail(t, doc, f, 2, func(e cad.EdgeGroup) bool {
		return e.CurveKind == "line" && !e.Convex && math.Abs(e.Length-L) < 1.e-6 && math.Abs(e.End.Sub(e.Start).Unit().Dot(plane.YDir)) > .99999
	})
	h := math.Sqrt(R*R - d*d)
	want := 2*d*(W*L+.5*slope*(W-R)*(W-R)) + L*(math.Pi*R*R-d*h-R*R*math.Asin(d/R))
	// Independent volume integral over both shoulders, with a changing
	// plate span where the top of the fillet reaches beyond the boss.
	cx := math.Sqrt((R+r)*(R+r) - (d+r)*(d+r))
	x0 := cx * R / (R + r)
	const n = 20000
	dx := (cx - x0) / n
	for i := 0; i < n; i++ {
		x := x0 + (float64(i)+.5)*dx
		z := d + r - math.Sqrt(r*r-(cx-x)*(cx-x))
		base := math.Max(d, math.Sqrt(math.Max(0, R*R-x*x)))
		want += 2 * dx * (z - base) * (L + slope*math.Max(0, x-R))
	}
	return doc, want
}

func TestCylinderPlateFillet(t *testing.T) {
	for _, tc := range []struct {
		name     string
		pl       cad.Plane
		r, slope float64
	}{
		{"flat", cad.PlaneXY(), 3, 0},
		{"obliqueEnds", cad.PlaneXY(), 6, .375},
		{"rotated", cad.AxisAlignedPlane(cad.V3(-6, 13, 2), cad.V3(1, 3, 4)), 6, .375},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, want := rootFixture(t, tc.pl, tc.r, tc.slope)
			b := d.RebuildFrom(nil)
			if err := d.CheckModel(b); err != nil {
				t.Fatal(err)
			}
			if len(b.Bodies) != 1 || b.Bodies[0].Diagnose().OpenEdges != 0 {
				t.Fatal("open preview")
			}
			assertRelNear(t, "preview", b.Volume, want, .003)
			saved, err := d.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			d, err = cad.UnmarshalDocument(saved)
			if err != nil {
				t.Fatal(err)
			}
			b = d.RebuildFrom(nil)
			plan, err := d.ExactHistory(d.RebuildFrom(b))
			if err != nil || len(plan.Steps) != 3 {
				t.Fatal("lost round", err)
			}
			step := plan.Steps[2]
			if step.Kind != 7 || len(step.Values) != 44 || step.Values[0] != 3 || step.Values[22] != 3 {
				t.Fatalf("wrong picks %+v", step)
			}
			for _, offset := range []int{4, 7, 26, 29} {
				v := step.Values[offset:]
				p := cad.V3(v[0], v[1], v[2]).Sub(tc.pl.Origin)
				assertRelNear(t, "analytic offset", p.Dot(tc.pl.XDir), math.Sqrt(119), 1.e-10)
			}
			t.Run("OCCT", func(t *testing.T) {
				requireOCCT(t)
				for _, format := range []string{"step", "iges"} {
					var data bytes.Buffer
					report, err := Evaluate(plan, format, &data)
					if err != nil {
						t.Fatal(format, err)
					}
					if report.Model.Solids != 1 || report.Readback == nil || report.Readback.Solids != 1 || report.Readback.Shells != 1 {
						t.Fatalf("bad round trip %+v", report)
					}
					assertRelNear(t, format+" solid", report.Model.Volume, want, 1e-7)
					assertRelNear(t, format+" readback", report.Readback.Volume, want, 1e-7)
				}
				// A matching position alone must not override the wrong support.
				step.Values[3] += .1
				if _, err := InspectPart(plan, 0); err == nil {
					t.Fatal("changed support accepted")
				}
			})
		})
	}
}
