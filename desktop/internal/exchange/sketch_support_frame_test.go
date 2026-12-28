package exchange

import (
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// A blind hole can slide along a planar wall without changing volume,
// area or topology. Its removed first moment gives an independent position.
func TestNativeSketchSupportFrameDrill(t *testing.T) {
	requireOCCT(t)
	for _, kind := range []string{"scale", "draft"} {
		t.Run(kind, func(t *testing.T) {
			d := cad.NewDocument()
			d.RequireExact = true
			var point, normal cad.Vec3
			var edit func(*cad.Document, int)
			switch kind {
			case "scale":
				n := cad.V3(.36, .48, .8)
				base := cad.AxisAlignedPlane(cad.Vec3{}, n)
				detailBlock(d, base)
				sc := &cad.Feature{ID: "scale", Kind: cad.FeatScale, ScaleX: 1.5, ScaleY: .8, ScaleZ: 1.25}
				d.Features = append(d.Features, sc)
				center := n.Scale(9)
				q := center.Add(base.XDir.Scale(5)).Add(base.YDir.Scale(3))
				point = center.Add(cad.V3(q.X*sc.ScaleX, q.Y*sc.ScaleY, q.Z*sc.ScaleZ))
				normal = cad.V3(n.X/sc.ScaleX, n.Y/sc.ScaleY, n.Z/sc.ScaleZ).Unit()
				edit = func(d *cad.Document, i int) { d.Feature("scale").ScaleY = []float64{.8, 1.8, 1.1, .8}[i] }
			case "draft":
				u := cad.V2(.8, .6)
				s := addCircleSketch(d, "profile", cad.PlaneXY(), 0, 0, 10)
				s.Entities = append(s.Entities, &cad.Entity{ID: "line", Kind: cad.EntityLine, Pts: []cad.Vec2{u.Scale(-15), u.Scale(15)}})
				ids, err := s.PickProfileCells([]cad.Vec2{u.Perp().Scale(5)})
				if err != nil {
					t.Fatal(err)
				}
				f := &cad.Feature{ID: "segment", Kind: cad.FeatExtrude, SketchID: s.ID, Draft: 7, Depth: 8, Op: "boss", ContourIDs: ids}
				d.Features = []*cad.Feature{f}
				normal = cad.V3(u.Y, -u.X, -math.Tan(f.Draft*math.Pi/180)).Unit()
				q := cad.V3(2.4, 1.8, 4)
				point = q.Sub(normal.Scale(q.Dot(normal)))
				edit = func(d *cad.Document, i int) { d.Feature("segment").Draft = []float64{7, -12, 4, 7}[i] }
			}
			plain := coldScaleReport(t, d)
			prev := d.RebuildFrom(nil)
			drillScaledWall(t, d, prev, point, normal)
			site := d.Sketch("site")
			site.Plane = site.Plane.WithProjectedWorldOrigin()
			site.Entities[0].Pts[0] = site.Plane.ToLocal(point)
			wall := site.SupportRef.Face.TopoID
			for i := 0; i < 4; i++ {
				edit(d, i)
				b := d.RebuildFrom(prev)
				if err := ActivatePart(d, b, prev); err != nil {
					t.Fatalf("edit %d: %v, %v", i, err, b.Issues)
				}
				site = d.Sketch("site")
				if site.SupportRef.Face.TopoID != wall {
					t.Fatalf("changed wall: %+v", site.SupportRef)
				}
				prev = b
				if i == 1 {
					raw, err := d.Marshal()
					if err != nil {
						t.Fatal(err)
					}
					d, prev, err = cad.OpenDocument(raw)
					if err != nil {
						t.Fatal(err)
					}
				}
				if i != 0 && i != 3 {
					continue
				}
				p := site.Plane.ToWorld(site.Entities[0].Pts[0])
				if p.Dist(point) > 1e-8 {
					t.Fatalf("edit %d: hole moved from %v to %v", i, point, p)
				}
				report := coldScaleReport(t, d)
				const cut = 2 * math.Pi
				vol := plain.Model.Volume - cut
				want := plain.MassProperties.CenterOfMass.Scale(plain.Model.Volume).Sub(point.Sub(normal).Scale(cut)).Scale(1 / vol)
				if got := report.MassProperties.CenterOfMass; got.Dist(want) > 1e-7 {
					t.Fatalf("wrong hole position: COM %v want %v", got, want)
				}
				for _, m := range []cad.ExactMetrics{*b.Kernel.Metrics, report.Model, *report.Readback} {
					if m.Solids != 1 || m.Shells != 1 || m.Faces != plain.Model.Faces+2 {
						t.Fatal("hole did not open onto wall", m)
					}
					assertRelNear(t, "volume", m.Volume, vol, 1e-7)
					assertRelNear(t, "area", m.Area, plain.Model.Area+4*math.Pi, 1e-7)
				}
			}
		})
	}
}
