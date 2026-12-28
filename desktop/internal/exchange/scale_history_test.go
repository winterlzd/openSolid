package exchange

import (
	"bytes"
	"context"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func drillScaledWall(t *testing.T, d *cad.Document, b *cad.BuildResult, point, normal cad.Vec3) {
	t.Helper()
	var wall cad.TopoID
	for _, face := range b.BodyTess[0].FaceGroups {
		if face.Planar && face.Normal.Dot(normal) > .999999 {
			if wall != "" || math.Abs(face.Origin.Sub(point).Dot(normal)) > 1e-8 {
				t.Fatalf("ambiguous or shifted support: %+v wanted %v", face, point)
			}
			wall = face.ID
		}
	}
	if wall == "" {
		t.Fatal("missing wall")
	}
	site := &cad.Sketch{ID: "site", Plane: cad.AxisAlignedPlane(point, normal),
		SupportRef: &cad.SupportRef{Kind: "face", Face: &cad.FaceRef{TopoID: wall}},
		Entities:   []*cad.Entity{{ID: "point", Kind: cad.EntityPoint, Pts: []cad.Vec2{{}}}}}
	d.Sketches = append(d.Sketches, site)
	flat := 0.
	d.Features = append(d.Features, &cad.Feature{ID: "hole", Kind: cad.FeatHole, Op: "cut", SketchID: site.ID, Depth: 2, HoleDiameter: 2, DrillPointAngle: &flat})
}

func coldScaleReport(t *testing.T, d *cad.Document) Report {
	t.Helper()
	data, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := cad.UnmarshalDocument(data)
	if err != nil {
		t.Fatal(err)
	}
	b := restored.Rebuild()
	if err := ResolveScaleCenters(context.Background(), restored, b); err != nil {
		t.Fatal(err)
	}
	plan, err := restored.ExactHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, err := Evaluate(plan, "step", &out)
	if err != nil || r.Readback == nil || r.MassProperties == nil || out.Len() == 0 {
		t.Fatal("cold STEP replay", err, r)
	}
	return r
}

func TestNativeScaleChordWall(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	s := addCircleSketch(d, "semi", cad.PlaneXY(), 0, 0, 10)
	s.Entities = append(s.Entities, &cad.Entity{ID: "axis", Kind: cad.EntityLine, Pts: []cad.Vec2{{X: -16}, {X: 16}}})
	ids, err := s.PickProfileCells([]cad.Vec2{{Y: 5}})
	if err != nil {
		t.Fatal(err)
	}
	d.Features = []*cad.Feature{{ID: "base", Kind: cad.FeatExtrude, SketchID: s.ID, Depth: 8, Op: "boss", ContourIDs: ids},
		{ID: "scale", Kind: cad.FeatScale, ScaleFactor: 2}}
	prev := d.RebuildFrom(nil)
	if err = ActivatePart(d, prev, nil); err != nil {
		t.Fatal(err)
	}
	drillScaledWall(t, d, prev, cad.V3(0, -40/(3*math.Pi), 4), cad.V3(0, -1, 0))
	for _, r := range []float64{10, 12, 8} {
		s.Entities[0].Radius = r
		b := d.RebuildFrom(prev)
		if err := ActivatePart(d, b, prev); err != nil {
			t.Fatal(err)
		}
		p := d.Sketch("site").Plane.Origin
		assertRelNear(t, "wall Y", p.Y, -4*r/(3*math.Pi), 1e-10)
		// A drill starting inside the wall leaves an enclosed void with
		// the same volume, two extra disks of area and one extra face.
		vol := math.Pi * (32*r*r - 2)
		area := 4*math.Pi*r*r + (2*math.Pi+4)*r*16 + 4*math.Pi
		rep := coldScaleReport(t, d)
		for _, m := range []cad.ExactMetrics{*b.Kernel.Metrics, rep.Model, *rep.Readback} {
			if m.Solids != 1 || m.Faces != 6 || m.Shells != 1 {
				t.Fatal("drill did not open onto chord wall", m)
			}
			assertRelNear(t, "area", m.Area, area, 1e-8)
			assertRelNear(t, "volume", m.Volume, vol, 1e-8)
		}
		prev = b
	}
}

func TestNativeScaleAfterBoolean(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	detailBlock(d, cad.PlaneXY())
	top := cad.PlaneXY()
	top.Origin.Z = 18
	cut := addCircleSketch(d, "cut", top, 15, 0, 5)
	d.Features = append(d.Features, &cad.Feature{ID: "cut", Kind: cad.FeatExtrude, Op: "cut", SketchID: cut.ID, Reverse: true, Depth: 18},
		&cad.Feature{ID: "scale", Kind: cad.FeatScale, ScaleFactor: 2})
	wall := func(r float64) float64 { return 60 + 15*math.Pi*r*r/(2400-math.Pi*r*r) }
	prev := d.RebuildFrom(nil)
	if err := ActivatePart(d, prev, nil); err != nil {
		t.Fatal(err)
	}
	drillScaledWall(t, d, prev, cad.V3(wall(5), 0, 9), cad.V3(1, 0, 0))
	for _, r := range []float64{5, 4, 6} {
		cut.Entities[0].Radius = r
		b := d.RebuildFrom(prev)
		if err := ActivatePart(d, b, prev); err != nil {
			t.Fatal(err)
		}
		assertRelNear(t, "wall X", d.Sketch("site").Plane.Origin.X, wall(r), 1e-10)
		rep := coldScaleReport(t, d)
		for _, m := range []cad.ExactMetrics{*b.Kernel.Metrics, rep.Model, *rep.Readback} {
			if m.Faces != 9 || m.Shells != 1 {
				t.Fatal("blind hole not open", m)
			}
			assertRelNear(t, "cut and scaled volume", m.Volume, (2400-math.Pi*r*r)*18*8-2*math.Pi, 1e-8)
			assertRelNear(t, "cut and scaled area", m.Area, (2*(2400-math.Pi*r*r)+(200+2*math.Pi*r)*18)*4+4*math.Pi, 1e-8)
		}
		prev = b
	}
}

// Inertia distinguishes scaling about the logical group centre from
// scaling each cylinder in place, even with equal masses and net centre.
func TestNativeGroupedScale(t *testing.T) {
	requireOCCT(t)
	for _, kind := range []string{"regions", "legacy pattern", "individual"} {
		t.Run(kind, func(t *testing.T) {
			d := cad.NewDocument()
			d.RequireExact = true
			s := addCircleSketch(d, "circles", cad.PlaneXY(), 0, 0, 3)
			d.Features = []*cad.Feature{{ID: "base", Kind: cad.FeatExtrude, SketchID: s.ID, Depth: 8, Op: "boss"}}
			count, groups := 2, 1
			if kind == "regions" {
				s.Entities = append(s.Entities, &cad.Entity{ID: "second", Kind: cad.EntityCircle, Pts: []cad.Vec2{{X: 20}}, Radius: 3})
			} else {
				count, groups = 3, 2
				if kind == "individual" {
					groups = 3
				}
				d.Features = append(d.Features, &cad.Feature{ID: "row", Kind: cad.FeatPattern, SourceFeature: "base", Spacing: cad.V3(20, 0, 0), Count: 3, IndividualBodies: groups == 3})
			}
			sc := &cad.Feature{ID: "scale", Kind: cad.FeatScale, ScaleFactor: 1.2}
			d.Features = append(d.Features, sc)
			var prev *cad.BuildResult
			for _, factor := range []float64{1.2, .8} {
				sc.ScaleFactor = factor
				b := d.RebuildFrom(prev)
				if err := ActivatePart(d, b, prev); err != nil || len(b.Bodies) != groups {
					t.Fatal("grouping", err, len(b.Bodies))
				}
				rep := coldScaleReport(t, d)
				cylinder := math.Pi * 9 * 8 * factor * factor * factor
				for j := 0; j < groups; j++ {
					v, _, ok := b.BodyMeasures(j)
					if !ok {
						t.Fatal("no native group measurement", j)
					}
					mult := 1
					if j == groups-1 {
						mult += count - groups
					}
					assertRelNear(t, "body volume", v, float64(mult)*cylinder, 1e-8)
				}
				for _, m := range []cad.ExactMetrics{*b.Kernel.Metrics, rep.Model, *rep.Readback} {
					if int(m.Solids) != count {
						t.Fatal("lost solid", m)
					}
					assertRelNear(t, "total volume", m.Volume, float64(count)*cylinder, 1e-8)
				}
				x := 10 * float64(count-1)
				variance := 100 * factor * factor
				if groups == 2 {
					variance = (600 + 2*variance) / 3
				}
				if groups == 3 {
					variance = 800. / 3
				}
				mass := rep.MassProperties
				assertRelNear(t, "group centre", mass.CenterOfMass.X, x, 1e-8)
				assertRelNear(t, "inertia about Y", mass.InertiaCOM.Iyy/mass.Mass, variance+factor*factor*(9./4+64./12), 1e-7)
				prev = b
			}
		})
	}
}
