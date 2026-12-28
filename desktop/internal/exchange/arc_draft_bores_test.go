package exchange

import (
	"bytes"
	"maps"
	"math"
	"slices"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestNativeArcDraftBores(t *testing.T) {
	requireOCCT(t)
	for _, selected := range []bool{false, true} {
		d := cad.NewDocument()
		d.RequireExact = true
		s := &cad.Sketch{ID: "sk", Support: "Front", Plane: cad.PlaneXY(), Entities: []*cad.Entity{
			{ID: "chord", Kind: cad.EntityLine, Pts: []cad.Vec2{{X: -10}, {X: 10}}},
			{ID: "rim", Kind: cad.EntityArc, Pts: []cad.Vec2{{}, {X: 10}, {X: -10}}, Radius: 10},
		}}
		a := &cad.Entity{ID: "left", Kind: cad.EntityCircle, Radius: 1.25, Pts: []cad.Vec2{cad.V2(-3, 4)}}
		b := &cad.Entity{ID: "right", Kind: cad.EntityCircle, Radius: 1.5, Pts: []cad.Vec2{cad.V2(3, 4)}}
		s.Entities = append(s.Entities, a, b)
		f := &cad.Feature{ID: "boss", Kind: cad.FeatExtrude, SketchID: s.ID, Depth: 4, Draft: 6, Op: "boss"}
		if selected {
			s.Entities[0].Pts = []cad.Vec2{{X: -13}, {X: 13}}
			s.Entities[1].Kind, s.Entities[1].Pts = cad.EntityCircle, []cad.Vec2{{}}
			ids, err := s.PickProfileCells([]cad.Vec2{{Y: 6}})
			if err != nil {
				t.Fatal(err)
			}
			f.ContourIDs = ids
		}
		d.Sketches, d.Features = []*cad.Sketch{s}, []*cad.Feature{f}
		var prior *cad.BuildResult
		var names map[string]cad.TopoID
		for _, reverse := range []bool{false, true} {
			f.Reverse = reverse
			slices.Reverse(s.Entities)
			z0, z1 := 0., f.Depth
			if reverse {
				z0, z1 = -z1, 0
				a.Radius = 1.4
			}
			m := math.Tan(f.Draft * math.Pi / 180)
			vol := arcDraftVolume(10, 0, m, z0, z1)
			for _, h := range []*cad.Entity{a, b} {
				r0, r1 := h.Radius-z0*m, h.Radius-z1*m
				vol -= math.Pi * (z1 - z0) * (r0*r0 + r0*r1 + r1*r1) / 3
			}
			build := d.RebuildFrom(prior)
			if err := ActivatePart(d, build, prior); err != nil || !build.HasNativeSolid() || !build.Kernel.NativeDisplay {
				t.Fatalf("selected=%t reverse=%t native %+v: %v build=%s feature=%s", selected, reverse, build.Kernel, err, build.Error, f.Error)
			}
			if len(f.ProfileNames) != 4 || prior != nil && !maps.Equal(names, f.ProfileNames) {
				t.Fatalf("unstable names %v / %v", names, f.ProfileNames)
			}
			names = maps.Clone(f.ProfileNames)
			assertRelNear(t, "OCCT bored arc draft", build.ReportedVolume(), vol, 1e-7)
			plan, err := d.ExactHistory(build)
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			report, err := Evaluate(plan, "step", &out)
			if err != nil || report.Readback == nil || report.Readback.Solids != 1 || report.Readback.Planes != 3 || bytes.Count(out.Bytes(), []byte("CONICAL_SURFACE")) < 3 {
				t.Fatalf("STEP %+v %v", report.Readback, err)
			}
			assertRelNear(t, "STEP bored arc draft", report.Readback.Volume, vol, 1e-6)
			prior = build
		}
	}
}
