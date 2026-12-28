package exchange

import (
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// A diagonal affine map preserves the straight edges and planes of this box.
// Exercise the same selectors after upstream edits and an independent reload.
// A change of corner or side would preserve the area and volume.
func TestNativeScaleAffineDetails(t *testing.T) {
	requireOCCT(t)
	for _, kind := range []cad.FeatureKind{cad.FeatChamfer, cad.FeatFillet, cad.FeatShell, cad.FeatMoveFace, cad.FeatHole} {
		t.Run(string(kind), func(t *testing.T) {
			d := cad.NewDocument()
			d.RequireExact = true
			detailBlock(d, cad.PlaneXY())
			scale := &cad.Feature{ID: "scale", Kind: cad.FeatScale, ScaleX: 1.5, ScaleY: .8, ScaleZ: 1.25}
			d.Features = append(d.Features, scale)
			prev := d.RebuildFrom(nil)
			switch kind {
			case cad.FeatChamfer, cad.FeatFillet:
				f := &cad.Feature{Kind: kind, Distance: 2}
				if kind == cad.FeatFillet {
					f.Radius = 2
				}
				addDetail(t, d, f, 1, func(e cad.EdgeGroup) bool {
					return math.Abs(e.Start.Z-e.End.Z) > 20 && e.Start.X > 0 && e.Start.Y > 0
				})
			case cad.FeatShell, cad.FeatMoveFace:
				var top []cad.FaceRef
				for _, g := range prev.BodyTess[0].FaceGroups {
					if g.Planar && g.Normal.Z > .999 {
						top = append(top, cad.FaceRef{TopoID: g.ID})
					}
				}
				if len(top) != 1 {
					t.Fatalf("missing unique top face: %v", top)
				}
				f := &cad.Feature{ID: "detail", Kind: kind}
				if kind == cad.FeatShell {
					f.Thickness, f.Faces = 1, top
				} else {
					f.Distance, f.TargetFaces = 1, top
				}
				d.Features = append(d.Features, f)
			case cad.FeatHole:
				drillScaledWall(t, d, prev, cad.V3(45, 0, 9), cad.V3(1, 0, 0))
			}
			for _, k := range []float64{1.5, 1.2} {
				scale.ScaleX = k
				b := d.RebuildFrom(prev)
				if err := ActivatePart(d, b, prev); err != nil || b.Kernel.Metrics == nil {
					t.Fatalf("scale X=%g: %v, %v", k, err, b.Issues)
				}
				rep := coldScaleReport(t, d)
				x, y, z := 60*k, 32., 22.5
				vol, area := x*y*z, 2*(x*y+(x+y)*z)
				faces, edges := uint32(6), uint32(12)
				center := rep.MassProperties.CenterOfMass
				switch kind {
				case cad.FeatChamfer, cad.FeatFillet:
					lost, shortened := 2., 4-2*math.Sqrt2
					if kind == cad.FeatFillet {
						lost, shortened = 4-math.Pi, 4-math.Pi
					}
					vol -= lost * z
					area -= 2*lost + shortened*z
					faces, edges = 7, 15
					if center.X >= 0 || center.Y >= 0 {
						t.Fatalf("wrong corner: %v", center)
					}
				case cad.FeatShell:
					vol -= (x - 2) * (y - 2) * (z - 1)
					area += 2 * (x + y - 4) * (z - 1)
					faces, edges = 11, 24
					if center.Z >= 9 {
						t.Fatalf("wrong opening: %v", center)
					}
				case cad.FeatMoveFace:
					vol += x * y
					area += 2 * (x + y)
					assertRelNear(t, "moved top", center.Z, 9.5, 1e-8)
				case cad.FeatHole:
					vol -= 2 * math.Pi
					area += 4 * math.Pi
					faces, edges = 8, 15
					assertRelNear(t, "drilled wall", center.X, -2*math.Pi*(x/2-1)/vol, 1e-8)
				}
				for _, m := range []cad.ExactMetrics{*b.Kernel.Metrics, rep.Model, *rep.Readback} {
					if m.Solids != 1 || m.Shells != 1 || m.Faces != faces || m.Edges != edges {
						t.Fatalf("scale X=%g, unexpected topology: %+v", k, m)
					}
					assertRelNear(t, "volume", m.Volume, vol, 1e-7)
					assertRelNear(t, "area", m.Area, area, 1e-7)
				}
				prev = b
			}
		})
	}
}
