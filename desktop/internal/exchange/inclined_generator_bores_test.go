package exchange

import (
	"bytes"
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

// The shallow cut is valid although a 1 mm construction ring would
// already be beyond the apex. Read the little cone back in isolation
// so a tolerance relative to the much larger plate cannot mask its loss.
func TestNativeInclinedGeneratorShallow(t *testing.T) {
	requireOCCT(t)
	const r, h, g = .14, .45, .1
	want := inclinedConeVolume(r, -.2, h, g)
	for _, mode := range []string{"offset", "reverse"} {
		t.Run(mode, func(t *testing.T) {
			d, _, _, _ := makeInclinedDraft(t, mode, h, g)
			s, f := d.Sketches[1], d.Features[1]
			s.Entities = []*cad.Entity{{ID: "rim", Kind: cad.EntityCircle, Radius: r, Pts: []cad.Vec2{{}}}}
			f.ContourIDs = nil
			f.Draft = -math.Atan(.2) * 180 / math.Pi
			if f.Reverse {
				f.Draft = -f.Draft
			}
			b := checkBodyHistory(t, d, nil, 2, 80000+want, 0)
			if !b.Kernel.NativeDisplay || len(b.BodyTess) != 2 {
				t.Fatalf("missing native shallow cone: %+v", b.Kernel)
			}
			// Full circles enter the section encoder as two semicircles,
			// so STEP has two exact conical faces separated by generators.
			// The display must expose only the two complete end rims.
			rims := map[string]int{}
			for _, edge := range b.BodyTess[1].EdgeGroups {
				if edge.Ambiguous {
					t.Fatalf("ambiguous shallow rim %s", edge.ID)
				}
				rims[edge.CurveKind]++
			}
			if len(rims) != 2 || rims["circle"] != 1 || rims["ellipse"] != 1 {
				t.Fatalf("shallow rims: %v", rims)
			}
			plan, err := d.ExactHistory(b)
			if err != nil || len(plan.Steps) != 2 || plan.Steps[1].Values[0] != 8 {
				t.Fatalf("missing exact cone: %v", err)
			}
			var out bytes.Buffer
			result, err := Evaluate(&cad.ExactPlan{Steps: plan.Steps[1:]}, "step", &out)
			q := result.Readback
			if err != nil || q == nil || q.Solids != 1 || q.Faces != 4 || q.Planes != 2 || q.Cylinders != 0 || q.Edges != 6 || q.Vertices != 4 ||
				!bytes.Contains(out.Bytes(), []byte("CONICAL_SURFACE")) || !bytes.Contains(out.Bytes(), []byte("ELLIPSE")) {
				t.Fatalf("isolated shallow cone: %+v %v", q, err)
			}
			assertRelNear(t, "shallow cone volume ratio", q.Volume/want, 1, 1e-6)
		})
	}
}
