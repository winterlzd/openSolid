package exchange

import (
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestNativeInclinedGeneratorLocalBore(t *testing.T) {
	requireOCCT(t)
	for _, mode := range []string{"offset", "reverse", "sketch", "nextSketch"} {
		t.Run(mode, func(t *testing.T) {
			d, _, _, _ := makeInclinedDraft(t, mode, 5, .4)
			s, f := d.Sketches[1], d.Features[1]
			f.Draft = math.Atan(.2) * 180 / math.Pi
			f.ContourIDs = nil
			s.Entities = []*cad.Entity{
				{ID: "outer", Kind: cad.EntityCircle, Pts: []cad.Vec2{{}}, Radius: 5.8},
				{ID: "pilot", Kind: cad.EntityCircle, Pts: []cad.Vec2{{X: .4, Y: 2.8}}, Radius: .9},
			}
			k := .2
			if f.Reverse {
				k = -k
			}
			bore := inclinedConeVolume(.9, -k, 3.88, .4)
			net := inclinedConeVolume(5.8, k, 5, .4) - bore
			x := s.Plane.Origin.X - .4*bore/net
			count, volume, first := 2, 80*50*20+net, x*net
			if mode == "sketch" || mode == "nextSketch" {
				count, volume, first = 3, volume+net, (x-12)*net
			}
			b := checkBodyHistory(t, d, nil, count, volume, first/volume)
			if !b.Kernel.NativeDisplay || len(b.BodyTess) != count {
				t.Fatalf("lost inclined native display: %+v", b.Kernel)
			}
			for _, body := range b.BodyTess[1:] {
				closed := 0
				for _, e := range body.EdgeGroups {
					if e.CurveKind == "ellipse" && !e.Ambiguous {
						closed++
					}
				}
				if closed != 2 || len(body.EdgeGroups) != 4 {
					t.Fatalf("missing complete inclined rims on %s", body.BodyID)
				}
			}
			plan, err := d.ExactHistory(b)
			if err != nil || len(plan.Steps) != count {
				t.Fatal(err)
			}
			q := plan.Steps[1].Values
			if mode == "nextSketch" {
				q = q[10:]
			}
			if q[0] != 8 || q[10] != 7 || q[11] != 2 {
				t.Fatal("missing independently clipped circles")
			}
		})
	}
}
