package exchange

import (
	"bytes"
	"fmt"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestAnalyticHollowBlock(t *testing.T) {
	requireOCCT(t)
	for _, outward := range []bool{false, true} {
		for n := 0; n <= 2; n++ {
			t.Run(fmt.Sprintf("Outward%v_Opening%d", outward, n), func(t *testing.T) {
				d := cad.NewDocument()
				plane := cad.PlaneXY()
				if n == 2 {
					plane = cad.AxisAlignedPlane(cad.V3(3, 5, -7), cad.V3(1, 1, -2))
				}
				detailBlock(d, plane)
				base := d.Rebuild()
				f := &cad.Feature{ID: d.NewID("f"), Name: "抽壳", Kind: cad.FeatShell, Thickness: 2, ShellOutward: outward}
				for _, g := range base.BodyTess[0].FaceGroups {
					dir := g.Normal.Dot(plane.Normal())
					if (n >= 1 && dir > .999) || (n == 2 && dir < -.999) {
						f.Faces = append(f.Faces, cad.FaceRef{TopoID: g.ID})
					}
				}
				if len(f.Faces) != n {
					t.Fatal("missing plane")
				}
				d.Features = append(d.Features, f)
				b := d.Rebuild()
				plan, err := d.ExactHistory(b)
				if err != nil {
					t.Fatal(err)
				}
				// Outer and inner end caps coincide only at openings. Each
				// opening adds the annular rim to the side wall area once.
				x, y, z := 60., 40., 18.
				k := float64(2 - n)
				if outward {
					x += 4
					y += 4
					z += k * 2
				}
				u, v, w := x-4, y-4, z-k*2
				vol := x*y*z - u*v*w
				area := 2*((x+y)*z+(u+v)*w) + k*(x*y+u*v) + float64(n)*(x*y-u*v)
				assertRelNear(t, "display volume", b.Volume, vol, 1e-6)
				if g := b.Bodies[0].Diagnose(); g.OpenEdges != 0 || g.Inverted {
					t.Fatal("bad mesh", g)
				}
				var data bytes.Buffer
				rep, err := Evaluate(plan, "step", &data)
				if err != nil {
					t.Fatal(err)
				}
				for _, m := range []cad.ExactMetrics{rep.Model, *rep.Readback} {
					assertRelNear(t, "volume", m.Volume, vol, 1e-7)
					assertRelNear(t, "area", m.Area, area, 1e-7)
					if m.Solids != 1 || m.Shells != 1 && n > 0 || m.Shells != 2 && n == 0 || m.Planes != uint32(12-n) || m.Planes != m.Faces {
						t.Fatal("shell topology", m)
					}
				}
				for i := range f.Faces {
					if math.Abs(f.Faces[i].Normal.Dot(plane.Normal())) < .99 {
						t.Fatal("lost input supports")
					}
				}
			})
		}
	}
}
