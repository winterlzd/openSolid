package cad

import (
	"maps"
	"math"
	"slices"
	"testing"
)

func lensSketch(left, right float64, half bool) *Sketch {
	x := (left*left - right*right) / 24
	h := math.Sqrt(left*left - (x+6)*(x+6))
	a, b := V2(x, -h), V2(x, h)
	l := &Entity{ID: "left", Kind: EntityArc, Pts: []Vec2{{X: -6}, a, b}, Radius: left}
	r := &Entity{ID: "right", Kind: EntityArc, Pts: []Vec2{{X: 6}, b, a}, Radius: right}
	s := &Sketch{ID: "profile", Plane: PlaneXY(), Entities: []*Entity{l, r}}
	if half {
		l.Pts[1], r.Pts[2] = V2(left-6, 0), V2(6-right, 0)
		s.Entities = append(s.Entities, &Entity{ID: "flat", Kind: EntityLine, Pts: []Vec2{r.Pts[2], l.Pts[1]}})
	}
	return s
}

// Integrate horizontal slices using the width 2(sqrt(r²-y²)-6)
// of the equal-radius lens. In the clipped case the base line moves to
// y=-offset. This does not use any of the profile's arc moments.
func lensReference(half bool, slope, z0, z1 float64) (float64, Vec3) {
	const n = 1024
	v := 0.
	sum := Vec3{}
	for i := 0; i <= n; i++ {
		z := z0 + (z1-z0)*float64(i)/n
		t := slope * z
		r := 10 + t
		h := math.Sqrt(r*r - 36)
		area := 2 * (r*r*math.Acos(6/r) - 6*h)
		my := 0.
		if half {
			q := math.Sqrt(r*r - t*t)
			area = area/2 + t*q + r*r*math.Asin(t/r) - 12*t
			my = 2*q*q*q/3 - 6*q*q + 72
		}
		w := 2.
		if i == 0 || i == n {
			w = 1
		} else if i%2 == 1 {
			w = 4
		}
		w *= (z1 - z0) / (3 * n)
		v += area * w
		sum = sum.Add(V3(0, my, area*z).Scale(w))
	}
	return v, sum.Scale(1 / v)
}

func TestBuildLens(t *testing.T) {
	for _, radii := range [][2]float64{{10, 10}, {9, 16}, {16, 9}} {
		d := NewDocument()
		a, b := V2(-6, 1).Rotate(1.2), V2(6, 1).Rotate(1.2)
		entities, cs, err := BuildLens(d.NewID, a, b, radii[0], radii[1], false)
		if err != nil || len(entities) != 2 || len(cs) != 2 {
			t.Fatalf("radii %v %v", radii, err)
		}
		s := &Sketch{ID: "s", Plane: PlaneXY(), Entities: entities, Constraints: cs}
		if info := s.ExactProfile(); !info.Eligible || info.Regions != 1 || info.Loops != 1 {
			t.Fatalf("lens profile: %+v", info)
		}
		for i, e := range entities {
			if e.Pts[1] != entities[1-i].Pts[2] || math.Abs(e.Pts[0].Dist(e.Pts[1])-radii[i]) > 1e-10 || cs[i].Kind != Coincident {
				t.Fatal("lens endpoints", e)
			}
		}
	}
	for _, r := range []float64{0, -4, 2, 3, 18, 20, math.Inf(1), math.NaN()} {
		if _, _, err := BuildLens(NewDocument().NewID, Vec2{}, V2(8, 0), 5, r, false); err == nil {
			t.Fatalf("bad lens r=%g", r)
		}
	}
}

func TestConvexDraftVolumes(t *testing.T) {
	for _, half := range []bool{false, true} {
		s := lensSketch(10, 10, half)
		s.Plane = AxisAlignedPlane(V3(18, -24, 43), V3(1, 2, -4))
		f := &Feature{ID: "lens", Kind: FeatExtrude, Op: "boss", SketchID: s.ID, Depth: 5}
		doc := NewDocument()
		doc.Sketches = []*Sketch{s}
		doc.Features = []*Feature{f}
		var prior *BuildResult
		var names map[string]TopoID
		for i, angle := range []float64{12, -7, 18, -16, 4} {
			f.Draft, f.Reverse, f.Midplane, f.Both, f.Depth2 = angle, i == 2, i == 3, i == 4, 3
			z0, z1 := 0., 5.
			if f.Reverse {
				z0, z1 = -5, 0
			}
			if f.Midplane {
				z0, z1 = -2.5, 2.5
			}
			if f.Both {
				z0 = -3
			}
			slices.Reverse(s.Entities)
			for _, e := range s.Entities {
				if e.Kind == EntityArc {
					e.Pts[1], e.Pts[2], e.CW = e.Pts[2], e.Pts[1], !e.CW
				} else {
					slices.Reverse(e.Pts)
				}
			}
			b := doc.RebuildFrom(prior)
			if err := doc.CheckModel(b); err != nil || len(b.Bodies) != 1 {
				t.Fatalf("half=%v angle=%g %v %v %s", half, angle, err, b.Issues, f.Error)
			}
			assertClosedWatertight(t, "lens", b.Bodies[0])
			if len(f.ProfileNames) != len(s.Entities) || i != 0 && !maps.Equal(f.ProfileNames, names) {
				t.Fatalf("walls %v -> %v", names, f.ProfileNames)
			}
			names = maps.Clone(f.ProfileNames)
			plan, err := doc.ExactHistory(b)
			if err != nil || len(plan.Steps) != 1 {
				t.Fatalf("half=%v angle=%g plan %v", half, angle, err)
			}
			p := plan.Steps[0].Values
			if p[0] != ruledConvexDraft || p[1] != float64(len(s.Entities)) || len(p) != 17+5*len(s.Entities) {
				t.Fatal(p)
			}
			want, c := lensReference(half, math.Tan(angle*math.Pi/180), z0, z1)
			if v := math.Ldexp(p[2], int(p[4])); math.Abs(v-want) > want*1e-10 || math.Abs(b.Bodies[0].Volume()-want) > want*.002 {
				t.Fatalf("volume %.12g preview %.12g expected %.12g", v, b.Bodies[0].Volume(), want)
			}
			center := s.Plane.ToWorld(V2(c.X, c.Y)).Add(s.Plane.Normal().Scale(c.Z))
			anchor, err := extrusionAnchor(f, s, s.Plane)
			if err != nil || anchor.Dist(center) > 1e-8 {
				t.Fatalf("centre %v want %v err %v", anchor, center, err)
			}
			prior = b
		}
		data, err := doc.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		got, restored, err := OpenDocument(data)
		if err != nil || got.Version != 54 || len(restored.Issues) > 0 || !maps.Equal(got.Features[0].ProfileNames, names) {
			t.Fatalf("lost saved draft %v", err)
		}
	}
}

func TestConvexDraftTrimmedSelection(t *testing.T) {
	s := &Sketch{ID: "s", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "l", Kind: EntityCircle, Pts: []Vec2{{X: -6}}, Radius: 10},
		{ID: "r", Kind: EntityCircle, Pts: []Vec2{{X: 6}}, Radius: 10},
	}}
	ids, err := s.PickProfileCells([]Vec2{{}})
	if err != nil || len(ids) != 1 {
		t.Fatalf("lens selection %v: %v", ids, err)
	}
	f := &Feature{ID: "lens", SketchID: s.ID, Op: "boss", Kind: FeatExtrude, ContourIDs: ids, Depth: 5, Draft: 10}
	d := NewDocument()
	d.Sketches = []*Sketch{s}
	d.Features = []*Feature{f}
	var prior *BuildResult
	var names map[string]TopoID
	for i, left := range []float64{10, 9, 11, 10} {
		s.Entity("l").Radius = left
		slices.Reverse(s.Entities)
		b := d.RebuildFrom(prior)
		if err := d.CheckModel(b); err != nil || len(b.Bodies) != 1 {
			t.Fatalf("r=%g err %v issues %v", left, err, b.Issues)
		}
		assertClosedWatertight(t, "selected lens", b.Bodies[0])
		plan, err := d.ExactHistory(b)
		if err != nil || plan.Steps[0].Values[0] != ruledConvexDraft {
			t.Fatalf("r=%g plan %v", left, err)
		}
		if len(f.ProfileNames) != 2 || i != 0 && !maps.Equal(f.ProfileNames, names) {
			t.Fatalf("r=%g changed names %v -> %v", left, names, f.ProfileNames)
		}
		names = maps.Clone(f.ProfileNames)
		prior = b
	}
	s.Entity("l").Radius = 1
	b := d.RebuildFrom(prior)
	if _, err := d.ExactHistory(b); err == nil {
		t.Fatal("lost lens accepted as a complete disk")
	}
}

func TestConvexDraftRejectsUnsafe(t *testing.T) {
	for _, test := range []string{"vanish", "gap", "bore", "dualCollapse", "thin", "inclinedCrossing", "concave"} {
		t.Run(test, func(t *testing.T) {
			s := lensSketch(10, 10, false)
			f := &Feature{ID: "lens", Kind: FeatExtrude, SketchID: s.ID, Depth: 6, Draft: -12}
			switch test {
			case "vanish":
				f.Draft = -40
			case "gap":
				s.Entities[0].Pts[1].Y += .00002
			case "bore":
				s.Entities = append(s.Entities, &Entity{ID: "hole", Kind: EntityCircle, Radius: 1.5, Pts: []Vec2{{X: .5}}})
			case "dualCollapse":
				f.Both, f.Depth2, f.Draft2 = true, 8, -35
			case "thin":
				f.Thin = true
			case "inclinedCrossing":
				f.EndCondition = "upToSurface"
				f.TargetFaces = []FaceRef{{Normal: V3(.2, 0, 1), Point: V3(0, 0, .4)}}
			case "concave":
				// An additional chord prevents this mixed-sign profile
				// from being represented as one disk minus another.
				s = lensSketch(10, 10, true)
				s.Entities[0].CW = true
			}
			if _, err := exactSweep(f, s); err == nil {
				t.Error("accepted unsafe exact draft")
			}
			if _, err := extrusionAnchor(f, s, s.Plane); err == nil {
				t.Error("accepted unsafe array origin")
			}
			if test != "thin" {
				d := NewDocument()
				d.Sketches = []*Sketch{s}
				if _, err := d.featureMesh(f, &BuildResult{Bodies: []*Mesh{BoxMesh(V3(-14, -14, 5), V3(14, 14, 6))}}); err == nil {
					t.Error("accepted unsafe draft preview")
				}
			}
		})
	}
}

func TestConvexDraftMajorAndThreeArcs(t *testing.T) {
	for _, radii := range [][2]float64{{9, 16}, {16, 9}, {10, 10}} {
		s := lensSketch(radii[0], radii[1], false)
		d := NewDocument()
		f := &Feature{ID: "lens", Kind: FeatExtrude, Op: "boss", SketchID: s.ID, Depth: 5, Draft: -17}
		if radii[0] == radii[1] {
			s.Entities = []*Entity{
				{ID: "a", Kind: EntityCircle, Pts: []Vec2{{}}, Radius: 10},
				{ID: "b", Kind: EntityCircle, Pts: []Vec2{{X: 10}}, Radius: 10},
				{ID: "c", Kind: EntityCircle, Pts: []Vec2{{X: 5, Y: 5 * math.Sqrt(3)}}, Radius: 10},
			}
			ids, err := s.PickProfileCells([]Vec2{V2(5, 3)})
			if err != nil || len(ids) != 1 {
				t.Fatalf("pick %v: %v", ids, err)
			}
			f.ContourIDs = ids
		}
		d.Sketches, d.Features = []*Sketch{s}, []*Feature{f}
		b := d.Rebuild()
		if err := d.CheckModel(b); err != nil || len(b.Bodies) != 1 {
			t.Fatalf("radii=%v %v %v", radii, err, b.Issues)
		}
		assertClosedWatertight(t, "multi-arc", b.Bodies[0])
		plan, err := d.ExactHistory(b)
		if err != nil || len(plan.Steps) != 1 || plan.Steps[0].Values[0] != ruledConvexDraft || int(plan.Steps[0].Values[1]) != len(s.Entities) {
			t.Fatalf("radii=%v incorrect plan %v", radii, err)
		}
		major, arcs := 0, 0
		for _, e := range b.BodyTess[0].EdgeGroups {
			if e.CurveKind == "arc" {
				arcs++
				if e.Length > e.Radius*math.Pi {
					major++
				}
			}
			if e.Ambiguous {
				t.Fatal(e.ID)
			}
		}
		if arcs != 2*len(s.Entities) || len(s.Entities) == 2 && major != 2 {
			t.Fatalf("radii=%v major=%d arcs=%d", radii, major, arcs)
		}
	}
}
