package exchange

import (
	"maps"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestNativeInclinedDraftBoreHistory(t *testing.T) {
	requireOCCT(t)
	for _, mode := range []string{"offset", "reverse"} {
		t.Run(mode, func(t *testing.T) {
			d, _, _, _ := makeInclinedDraft(t, mode, 5, .4)
			s, f := d.Sketches[1], d.Features[1]
			f.Draft = math.Atan(.2) * 180 / math.Pi
			pilot := s.Entity("pilot")
			pilot.Pts[0].Y, pilot.Radius = 3, .95
			s.Entities = append(s.Entities, &cad.Entity{ID: "long", Kind: cad.EntityCircle, Pts: []cad.Vec2{{Y: -1.2}}, Radius: 1.2})
			ids, err := s.PickProfileCells([]cad.Vec2{{Y: -4}})
			if err != nil || len(ids) != 1 {
				t.Fatal("missing lens", ids, err)
			}
			f.ContourIDs = ids
			sign := 1.
			if f.Reverse {
				sign = -1
			}
			k := .2 * sign
			var previous *cad.BuildResult
			var names map[cad.TopoID]string
			for _, h := range []float64{5, 4.93, 5.04, 5} {
				d.Sketches[0].Plane.Origin.Z = sign * (h + f.Depth*math.Hypot(1, .4))
				want := inclinedLensVolume(k, h, .4) - inclinedConeVolume(.95, -k, h-1.2, .4) - inclinedConeVolume(1.2, -k, h+.48, .4)
				b := checkBodyHistory(t, d, previous, 2, 80*50*20+want, 0)
				if !b.Kernel.NativeDisplay || len(b.BodyTess[1].FaceGroups) != 6 {
					t.Fatalf("lost pilot walls: %+v", b.Kernel)
				}
				current := make(map[cad.TopoID]string)
				var closed int
				for _, edge := range b.BodyTess[1].EdgeGroups {
					if edge.CurveKind != "ellipse" && edge.CurveKind != "ellipseArc" {
						continue
					}
					if edge.Ambiguous || current[edge.ID] != "" {
						t.Fatalf("ambiguous inclined rim %s", edge.ID)
					}
					current[edge.ID] = edge.CurveKind
					if edge.CurveKind == "ellipse" {
						closed++
					}
				}
				if closed != 2 || len(current) != 4 || names != nil && !maps.Equal(names, current) {
					t.Fatalf("h=%g: pilot edit changed oblique rims %v -> %v", h, names, current)
				}
				names, previous = current, b
			}
		})
	}
}
