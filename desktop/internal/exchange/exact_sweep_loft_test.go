package exchange

import (
	"bytes"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func verifySweepLoftSTEP(t *testing.T, d *cad.Document, volume float64) {
	t.Helper()
	b := d.Rebuild()
	if len(b.Bodies) != 1 || b.Error != "" || len(b.Warnings) != 0 {
		t.Fatalf("rebuild: %s %v", b.Error, b.Warnings)
	}
	plan, err := d.ExactHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, err := Evaluate(plan, "step", &out)
	if err != nil {
		t.Fatal(err)
	}
	if r.Readback == nil || r.Readback.Solids != 1 || r.Model.Solids != 1 || out.Len() == 0 {
		t.Fatalf("missing native solid: %+v", r)
	}
	assertRelNear(t, "model volume", r.Model.Volume, volume, 1e-6)
	assertRelNear(t, "STEP volume", r.Readback.Volume, volume, 1e-6)
}

func TestLegacyCatmullRomSTEP(t *testing.T) {
	requireOCCT(t)
	for _, kind := range []cad.FeatureKind{cad.FeatLoft, cad.FeatBoundary} {
		t.Run(string(kind), func(t *testing.T) {
			d := cad.NewDocument()
			f := &cad.Feature{ID: d.NewID("f"), Kind: kind, Op: "boss"}
			for i, z := range []float64{0, 9, 23} {
				p := cad.PlaneXY()
				p.Origin.Z = z
				r := []float64{2, 4, 3}[i]
				s := &cad.Sketch{ID: d.NewID("s"), Plane: p, Entities: []*cad.Entity{
					{ID: d.NewID("e"), Kind: cad.EntityCircle, Pts: []cad.Vec2{{}}, Radius: r},
				}}
				d.Sketches = append(d.Sketches, s)
				f.ProfileSketchIDs = append(f.ProfileSketchIDs, s.ID)
			}
			d.Features = append(d.Features, f)
			// Integral of pi*r(t)^2*z'(t) for the two uniform cubic spans,
			// with the first and last control points repeated.
			verifySweepLoftSTEP(t, d, math.Pi*313601/1120)
		})
	}
}

func TestGuidedAndCornerSweepSTEP(t *testing.T) {
	requireOCCT(t)
	for _, name := range []string{"guided", "hollow corner", "tapered corner"} {
		t.Run(name, func(t *testing.T) {
			d := cad.NewDocument()
			line := func(x, y, ex, ey float64) *cad.Entity {
				return &cad.Entity{ID: d.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(x, y), cad.V2(ex, ey)}}
			}
			profile := &cad.Sketch{ID: d.NewID("s"), Plane: cad.PlaneYZ(), Entities: []*cad.Entity{
				{ID: d.NewID("e"), Kind: cad.EntityCircle, Pts: []cad.Vec2{{}}, Radius: 3},
				{ID: d.NewID("e"), Kind: cad.EntityCircle, Pts: []cad.Vec2{{}}, Radius: 1},
			}}
			path := &cad.Sketch{ID: d.NewID("s"), Plane: cad.PlaneXY(), Entities: []*cad.Entity{line(0, 0, 20, 0)}}
			d.Sketches = append(d.Sketches, profile, path)
			f := &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatSweep, Op: "boss", SketchID: profile.ID, PathSketchID: path.ID}
			d.Features = append(d.Features, f)
			if name == "guided" {
				guide := &cad.Sketch{ID: d.NewID("s"), Plane: cad.PlaneXY(), Entities: []*cad.Entity{line(0, 4, 20, 8)}}
				d.Sketches = append(d.Sketches, guide)
				f.GuideSketchIDs = []string{guide.ID}
				verifySweepLoftSTEP(t, d, 8*math.Pi*20*7/3)
				return
			}
			path.Entities = append(path.Entities, line(20, 15, 20, 0))
			end := 1.
			if name == "tapered corner" {
				end = 1.5
				f.EndScale = end
			}
			// The axis normal to the bend plane scales linearly. The
			// other axis interpolates the two scaled and rotated vectors.
			// Integrate s(t)*lerp(s0*n0,s1*n1,t) by Simpson's rule.
			// The first moments vanish for this centered annulus.
			leg := func(length, s0, s1, n0, n1 float64) float64 {
				return length / 6 * (s0*s0*n0 + (s0+s1)*(s0*n0+s1*n1) + s1*s1*n1)
			}
			mid := 1 + (end-1)*20/35
			c := math.Sqrt(.5)
			verifySweepLoftSTEP(t, d, 8*math.Pi*(leg(20, 1, mid, 1, c)+leg(15, mid, end, c, 1)))
		})
	}
}

func TestSpatialArcSweepSTEP(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	profile := &cad.Sketch{ID: d.NewID("s"), Plane: cad.PlaneYZ(), Entities: []*cad.Entity{
		{ID: d.NewID("e"), Kind: cad.EntityCircle, Pts: []cad.Vec2{{}}, Radius: 2},
	}}
	d.Sketches = append(d.Sketches, profile)
	// Two quarter circles in mutually perpendicular planes. The second
	// is entered in reverse, with a straight lead before the first.
	h := 20 * math.Sqrt(.5)
	a, b, c := cad.V3(0, 0, 0), cad.V3(20, 20, 0), cad.V3(20, 40, 20)
	path := &cad.Sketch3D{ID: d.NewID("s"), Entities: []*cad.Entity3D{
		{ID: d.NewID("e"), Kind: cad.Entity3DArc, Pts: []cad.Vec3{a, cad.V3(h, 20-h, 0), b}},
		{ID: d.NewID("e"), Kind: cad.Entity3DArc, Pts: []cad.Vec3{c, cad.V3(20, 20+h, 20-h), b}},
		{ID: d.NewID("e"), Kind: cad.Entity3DLine, Pts: []cad.Vec3{cad.V3(-10, 0, 0), a}},
	}}
	d.Sketches3D = append(d.Sketches3D, path)
	d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatSweep, Op: "boss", SketchID: profile.ID, PathSketchID: path.ID})
	verifySweepLoftSTEP(t, d, 4*math.Pi*(10+20*math.Pi))
}
