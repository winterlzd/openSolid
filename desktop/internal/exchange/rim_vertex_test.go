package exchange

import (
	"math"
	"slices"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Compare the actual picked endpoints of the OCCT display with those of
// the authored profile, including a tilted sketch and a change of taper.
func TestNativeRimVertex(t *testing.T) {
	requireOCCT(t)
	for _, split := range []bool{false, true} {
		d := nativeLens(t, true)
		s, f := d.Sketches[0], d.Features[0]
		if split {
			f.Both, f.Depth2, f.Draft2 = true, 3, 11
		}
		var previous *cad.BuildResult
		var names [4]cad.TopoID
		for pass, draft := range []float64{8, 0, -4, 7} {
			f.Draft, f.Depth = draft, 5+float64(pass)/2
			slices.Reverse(s.Entities)
			b := d.RebuildFrom(previous)
			if len(b.Issues) > 0 || len(b.BodyTess) != 1 {
				t.Fatal(b.Issues)
			}
			goTess := b.BodyTess[0]
			if err := ActivatePart(d, b, previous); err != nil || !b.HasNativeSolid() || !b.Kernel.NativeDisplay {
				t.Fatal(err, b.Issues)
			}
			display := b.BodyTess[0]
			if display == goTess {
				t.Fatal("not using the native display")
			}
			seen := map[cad.TopoID]bool{}
			for _, e := range display.EdgeGroups {
				if e.CurveKind != "arc" {
					continue
				}
				for _, p := range []cad.Vec3{e.Start, e.End} {
					z := p.Sub(s.Plane.Origin).Dot(s.Plane.Normal())
					if split && math.Abs(z) < 1e-7 { // Four walls meet at the neutral section.
						if got := display.VertexID(p); got != "" {
							t.Fatalf("ambiguous waist %s", got)
						}
						continue
					}
					id := display.VertexID(p)
					if id == "" || id != goTess.VertexID(p) || len(id.SupportFaces()) != 3 {
						t.Fatalf("split=%v draft=%g %s %v: native=%q authoring=%q", split, draft, e.ID, p, id, goTess.VertexID(p))
					}
					slot := 0
					if s.Plane.ToLocal(p).Y > 0 {
						slot++
					}
					if z > 1 {
						slot += 2
					}
					if pass > 0 && names[slot] != id {
						t.Fatalf("changed vertex %s -> %s", names[slot], id)
					}
					names[slot] = id
					seen[id] = true
				}
			}
			if len(seen) != 4 {
				t.Fatal("missing cap corners", seen)
			}
			previous = b
		}
	}
}
