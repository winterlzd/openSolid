package exchange

import (
	"bytes"
	"maps"
	"math"
	"slices"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func clippedConeDocument(t *testing.T, sector, bore bool) *cad.Document {
	t.Helper()
	d := cad.NewDocument()
	d.RequireExact = true
	s := &cad.Sketch{ID: "profile", Plane: cad.AxisAlignedPlane(cad.V3(5, 16, -8), cad.V3(-2, 1, 4))}
	f := &cad.Feature{ID: "convex", Kind: cad.FeatExtrude, Op: "boss", SketchID: s.ID, Depth: 4, Draft: 9}
	if sector {
		s.Entities = []*cad.Entity{
			{ID: "rim", Kind: cad.EntityCircle, Radius: 10, Pts: []cad.Vec2{{}}},
			{ID: "x", Kind: cad.EntityLine, Pts: []cad.Vec2{{X: -15}, {X: 15}}},
			{ID: "y", Kind: cad.EntityLine, Pts: []cad.Vec2{{Y: -15}, {Y: 15}}},
		}
	} else {
		s.Entities = []*cad.Entity{
			{ID: "rim", Kind: cad.EntityArc, Radius: 10, Pts: []cad.Vec2{{}, {X: 8, Y: 6}, {X: -8, Y: 6}}},
			{ID: "left", Kind: cad.EntityLine, Pts: []cad.Vec2{{X: -8, Y: 6}, {X: -8, Y: -3}}},
			{ID: "bottom", Kind: cad.EntityLine, Pts: []cad.Vec2{{X: -8, Y: -3}, {X: 8, Y: -3}}},
			{ID: "right", Kind: cad.EntityLine, Pts: []cad.Vec2{{X: 8, Y: -3}, {X: 8, Y: 6}}},
		}
	}
	if bore {
		s.Entities = append(s.Entities, &cad.Entity{ID: "pilot", Kind: cad.EntityCircle, Radius: 1.3, Pts: []cad.Vec2{cad.V2(4, 4)}})
	}
	if sector {
		ids, err := s.PickProfileCells([]cad.Vec2{{X: 2, Y: 2}})
		if err != nil {
			t.Fatal(err)
		}
		f.ContourIDs = ids
	}
	d.Sketches, d.Features = []*cad.Sketch{s}, []*cad.Feature{f}
	return d
}

// Independently exercise the actual two-plane geometry using the older
// member trim operation, which also checks the solid volume in OCCT.
func TestNativeArcDraftTwoPlanes(t *testing.T) {
	requireOCCT(t)
	for _, bore := range []bool{false, true} {
		d := clippedConeDocument(t, true, bore)
		for _, angle := range []float64{9, -7} {
			d.Features[0].Draft = angle
			b := d.Rebuild()
			plan, err := d.ExactHistory(b)
			if err != nil || len(plan.Steps) != 1 {
				t.Fatalf("plan %v, issues %v", err, b.Issues)
			}
			p := plan.Steps[0].Values
			if len(p) < 61 || p[0] != 14 || p[1] != 2 {
				t.Fatal("missing 2-plane cone", p)
			}
			want := math.Ldexp(p[2], int(p[4]))
			plan.Steps[0].Values = append([]float64{11, 2, want, 0}, p[5:]...)
			var data bytes.Buffer
			report, err := Evaluate(plan, "step", &data)
			if err != nil || report.Readback == nil || report.Readback.Solids != 1 || report.Readback.Planes != 4 || !bytes.Contains(data.Bytes(), []byte("CONICAL_SURFACE")) {
				t.Fatalf("sector bore=%t angle=%g: %v", bore, angle, err)
			}
			assertRelNear(t, "two plane volume", report.Readback.Volume, want, 1e-6)
		}
	}
}

func TestNativeClippedCone(t *testing.T) {
	requireOCCT(t)
	for _, sector := range []bool{true, false} {
		for _, bore := range []bool{false, true} {
			d := clippedConeDocument(t, sector, bore)
			f := d.Features[0]
			var prior *cad.BuildResult
			var names map[string]cad.TopoID
			var edges map[cad.TopoID]string
			for _, angle := range []float64{9, -7} {
				f.Draft = angle
				slices.Reverse(d.Sketches[0].Entities)
				b := d.RebuildFrom(prior)
				if err := ActivatePart(d, b, prior); err != nil || !b.HasNativeSolid() || !b.Kernel.NativeDisplay {
					t.Fatalf("sector=%t bore=%t angle=%g: native %+v: %v build=%v", sector, bore, angle, b.Kernel, err, b.Issues)
				}
				current := map[cad.TopoID]string{}
				for _, e := range b.BodyTess[0].EdgeGroups {
					if e.Ambiguous || current[e.ID] != "" {
						t.Fatalf("nonunique edge %s", e.ID)
					}
					current[e.ID] = e.CurveKind
				}
				if len(f.ProfileNames) != len(d.Sketches[0].Entities) || prior != nil && (!maps.Equal(names, f.ProfileNames) || !maps.Equal(edges, current)) {
					t.Fatalf("changed wall or edge names %v / %v", f.ProfileNames, current)
				}
				names, edges = maps.Clone(f.ProfileNames), current
				plan, err := d.ExactHistory(b)
				if err != nil {
					t.Fatal(err)
				}
				p := plan.Steps[0].Values
				want := math.Ldexp(p[2], int(p[4]))
				assertRelNear(t, "convex draft volume", b.ReportedVolume(), want, 1e-7)
				var out bytes.Buffer
				report, err := Evaluate(plan, "step", &out)
				if err != nil || report.Readback == nil || report.Readback.Solids != 1 || int(report.Readback.Planes) != int(p[1])+2 || !bytes.Contains(out.Bytes(), []byte("CONICAL_SURFACE")) {
					t.Fatalf("STEP invalid %v", err)
				}
				assertRelNear(t, "STEP convex draft", report.Readback.Volume, want, 1e-6)
				prior = b
			}
		}
	}
}

func TestNativeClippedConeRejectsMalformed(t *testing.T) {
	requireOCCT(t)
	d := clippedConeDocument(t, false, true)
	plan, err := d.ExactHistory(d.Rebuild())
	if err != nil {
		t.Fatal(err)
	}
	original := plan.Steps[0].Values
	for index, value := range map[int]float64{1: 33, 2: .999, 3: 3, 4: 120, 23: 14, 24: 300, 30: 1, 31: 0} {
		p := slices.Clone(original)
		p[index] = value
		plan.Steps[0].Values = p
		var out bytes.Buffer
		if _, err := Evaluate(plan, "step", &out); err == nil {
			t.Errorf("accepted invalid clipped cone parameter %d", index)
		}
	}
}

func TestNativeClippedConeDownstream(t *testing.T) {
	requireOCCT(t)
	for _, name := range []string{"pattern", "cut", "next"} {
		t.Run(name, func(t *testing.T) {
			base := clippedConeDocument(t, false, false)
			s, f := base.Sketches[0], base.Features[0]
			s.Plane = cad.PlaneXY()
			plan, err := base.ExactHistory(base.Rebuild())
			if err != nil {
				t.Fatal(err)
			}
			p := plan.Steps[0].Values
			vol := math.Ldexp(p[2], int(p[4]))
			if name == "pattern" {
				sites := &cad.Sketch{ID: "sites", Plane: cad.PlaneXY(), Entities: []*cad.Entity{{ID: "site", Kind: cad.EntityPoint, Pts: []cad.Vec2{{X: 40}}}}}
				base.Sketches = append(base.Sketches, sites)
				base.Features = append(base.Features, &cad.Feature{ID: "copies", Kind: cad.FeatSketchPattern, SourceFeature: f.ID, SketchID: sites.ID, IndividualBodies: true})
				checkBodyHistory(t, base, nil, 2, 2*vol, 20)
				return
			}
			d := cad.NewDocument()
			d.RequireExact = true
			pl := cad.PlaneXY()
			if name == "next" {
				pl.Origin.Z = f.Depth
				f.EndCondition, f.Merge = "upToNext", true
			} else {
				f.Op = "cut"
				vol = -vol
			}
			detailBlock(d, pl)
			d.Sketches = append(d.Sketches, s)
			d.Features = append(d.Features, f)
			checkBodyHistory(t, d, nil, 1, 60*40*18+vol, 0)
		})
	}
}
