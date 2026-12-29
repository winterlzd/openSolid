package cad

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"testing"
)

func convexDraftSketch(sector bool) *Sketch {
	vertices := []Vec2{V2(-8, 6), V2(-8, -3), V2(8, -3), V2(8, 6)}
	if sector {
		vertices = []Vec2{V2(0, 10), {}, V2(10, 0)}
	}
	s := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "rim", Kind: EntityArc, Pts: []Vec2{{}, vertices[len(vertices)-1], vertices[0]}, Radius: 10},
	}}
	for i := 1; i < len(vertices); i++ {
		s.Entities = append(s.Entities, &Entity{ID: fmt.Sprintf("side%d", i), Kind: EntityLine, Pts: []Vec2{vertices[i-1], vertices[i]}})
	}
	return s
}

// Reference integrals from vertical slices. These do not use the offset
// polygon, perimeter moments or angular parameterization of the tool.
func convexDraftReference(sector bool, slope, z0, z1 float64) (float64, Vec3) {
	var vol float64
	var sum Vec3
	const count = 1024
	for i := 0; i <= count; i++ {
		z := z0 + (z1-z0)*float64(i)/count
		d, r := slope*z, 10+slope*z
		a := 8 + d
		area := a*math.Sqrt(r*r-a*a) + r*r*math.Asin(a/r) + 2*a*(3+d)
		x, y := 0., a*(r*r-(3+d)*(3+d))-a*a*a/3
		if sector {
			h := math.Sqrt(r*r - d*d)
			area = math.Pi*r*r/4 + d*h + r*r*math.Asin(d/r) + d*d
			x = h*h*h/3 + d*r*r/2 - 2*d*d*d/3
			y = x
		}
		w := 2.
		if i == 0 || i == count {
			w = 1
		} else if i%2 != 0 {
			w = 4
		}
		w *= (z1 - z0) / (3 * count)
		vol += area * w
		sum = sum.Add(V3(x, y, z*area).Scale(w))
	}
	return vol, sum.Scale(1 / vol)
}

func TestArcDraftConvexHistory(t *testing.T) {
	for _, sector := range []bool{true, false} {
		s := convexDraftSketch(sector)
		s.Plane = AxisAlignedPlane(V3(17, 32, -19), V3(1, -2, 3))
		f := &Feature{ID: "ex", Kind: FeatExtrude, SketchID: s.ID, Op: "boss", Depth: 4}
		d := NewDocument()
		d.Sketches, d.Features = []*Sketch{s}, []*Feature{f}
		var old *BuildResult
		var names map[string]TopoID
		var edges map[TopoID]string
		for i, angle := range []float64{12, -14, 8} {
			f.Draft = angle
			f.Reverse = i == 2
			z0, z1 := 0., f.Depth
			if f.Reverse {
				z0, z1 = -f.Depth, 0
			}
			slices.Reverse(s.Entities)
			for _, e := range s.Entities {
				if e.Kind == EntityLine {
					slices.Reverse(e.Pts)
				}
			}
			b := d.RebuildFrom(old)
			if len(b.Bodies) != 1 || len(b.Issues) > 0 {
				t.Fatalf("sector=%t angle=%g error %v %s", sector, angle, b.Issues, f.Error)
			}
			assertClosedWatertight(t, "convex arc draft", b.Bodies[0])
			if len(f.ProfileNames) != len(s.Entities) || i != 0 && !maps.Equal(names, f.ProfileNames) {
				t.Fatalf("wall references %v -> %v", names, f.ProfileNames)
			}
			names = maps.Clone(f.ProfileNames)
			current := map[TopoID]string{}
			for _, e := range b.BodyTess[0].EdgeGroups {
				if e.Ambiguous {
					t.Fatalf("ambiguous %s", e.ID)
				}
				current[e.ID] = e.CurveKind
			}
			if len(current) != 3*len(s.Entities) || i != 0 && !maps.Equal(edges, current) {
				t.Fatalf("lost edges %v -> %v", edges, current)
			}
			edges = current
			step, err := exactSweep(f, s)
			if err != nil {
				t.Fatal(err)
			}
			p := step.Values
			n := len(s.Entities) - 1
			if step.Kind != exactRuledSolid || len(p) != 5+6*n+44 || p[0] != ruledClippedCone || p[1] != float64(n) {
				t.Fatalf("invalid recipe %+v", step)
			}
			volume, center := convexDraftReference(sector, math.Tan(angle*math.Pi/180), z0, z1)
			got := math.Ldexp(p[2], int(p[4]))
			if math.Abs(got-volume) > volume*1e-10 {
				t.Fatalf("volume %.12g want %.12g", got, volume)
			}
			want := s.Plane.ToWorld(V2(center.X, center.Y)).Add(s.Plane.Normal().Scale(center.Z))
			anchor, err := extrusionAnchor(f, s, s.Plane)
			if err != nil || anchor.Dist(want) > 1e-8 {
				t.Fatalf("anchor %v want %v, err %v", anchor, want, err)
			}
			old = b
		}
	}
}

func TestArcDraftConvexReject(t *testing.T) {
	for _, name := range []string{"corner", "emptyArc", "concave", "splitSide", "outside", "inclinedCrossing"} {
		t.Run(name, func(t *testing.T) {
			s := convexDraftSketch(name == "emptyArc")
			f := &Feature{ID: "ex", Kind: FeatExtrude, SketchID: s.ID, Depth: 10, Draft: 8}
			switch name {
			case "corner":
				f.Draft = 32
			case "emptyArc":
				f.Draft = -25
			case "concave", "splitSide":
				p := V2(0, -3)
				if name == "concave" {
					p.Y = -2
				}
				s.Entities = append(s.Entities, &Entity{ID: "split", Kind: EntityLine, Pts: []Vec2{p, s.Entities[2].Pts[1]}})
				s.Entities[2].Pts[1] = p
			case "outside":
				s.Entities[1].Pts[1] = V2(-8, -8)
				s.Entities[2].Pts[0] = V2(-8, -8)
			case "inclinedCrossing":
				f.EndCondition = "upToSurface"
				f.TargetFaces = []FaceRef{{Normal: V3(.15, 0, 1), Point: V3(0, 0, .4)}}
			}
			if _, err := exactSweep(f, s); err == nil {
				t.Fatal("unsafe analytic profile accepted")
			}
			d := NewDocument()
			d.Sketches = []*Sketch{s}
			if _, err := d.featureMesh(f, &BuildResult{Bodies: []*Mesh{BoxMesh(V3(-12, -12, 9), V3(12, 12, 10))}}); err == nil {
				t.Fatal("unsafe preview accepted")
			}
		})
	}
}

func TestArcDraftManyPlanesAndInstances(t *testing.T) {
	for _, pts := range [][]Vec2{
		{V2(-6, -8), V2(2, -9), V2(6, -8)}, // asymmetric major arc
		{V2(-8, 6), V2(-8, -2), V2(-6, -4), V2(6, -4), V2(8, -2), V2(8, 6)},
	} {
		s := &Sketch{ID: "s", Plane: PlaneXY(), Entities: []*Entity{
			{ID: "arc", Kind: EntityArc, Radius: 10, Pts: []Vec2{{}, pts[len(pts)-1], pts[0]}},
			{ID: "bore", Kind: EntityCircle, Radius: 2, Pts: []Vec2{{Y: 1}}},
		}}
		for i := 1; i < len(pts); i++ {
			s.Entities = append(s.Entities, &Entity{ID: fmt.Sprintf("l%d", i), Kind: EntityLine, Pts: []Vec2{pts[i-1], pts[i]}})
		}
		f := &Feature{ID: "ex", Kind: FeatExtrude, SketchID: s.ID, Depth: 3, Draft: 7, Op: "boss"}
		step, err := exactSweep(f, s)
		if err != nil {
			t.Fatal(err)
		}
		m, err := ExtrudeSketchTagged(s, ExtrudeOptions{Depth: 3, Draft: 7}, f.ID)
		if err != nil {
			t.Fatal(err)
		}
		assertClosedWatertight(t, "convex with bore", m)
		n := len(pts) - 1
		p := step.Values
		if p[0] != ruledClippedCone || p[1] != float64(n) || p[5+6*n] != ruledContours {
			t.Fatal("missing cut or bore")
		}
		old := slices.Clone(p)
		rotation := RotateAxis4(V3(1, 2, 3), .87)
		if err := placeInstanceTool(step.Kind, p, rotation); err != nil {
			t.Fatal(err)
		}
		point := func(row []float64, i int) Vec3 { return V3(row[i], row[i+1], row[i+2]) }
		for i := 5; i < 5+6*n; i += 3 {
			if point(p, i).Dist(rotation.Transform(point(old, i))) > 1e-9 {
				t.Fatal("lost clip transform")
			}
		}
		for i := 5 + 6*n + 4; i < len(p); i += 44 {
			for j := i + 4; j < i+44; j += 10 {
				for k := j + 1; k < j+10; k += 3 {
					if point(p, k).Dist(rotation.Transform(point(old, k))) > 1e-9 {
						t.Fatal("lost cone transform")
					}
				}
			}
		}
	}
}

func TestArcDraftMixedAndTangent(t *testing.T) {
	s := convexDraftSketch(true)
	s.Entities = append(s.Entities, &Entity{ID: "other", Kind: EntityCircle, Radius: 3, Pts: []Vec2{{X: 30}}})
	f := &Feature{ID: "ex", Kind: FeatExtrude, SketchID: s.ID, Depth: 4, Draft: 8}
	steps, err := solidProfileSteps(f, s, false)
	if err != nil || len(steps) != 2 {
		t.Fatalf("mixed profile %v steps %d", err, len(steps))
	}
	m, err := ExtrudeSketchTagged(s, ExtrudeOptions{Depth: f.Depth, Draft: f.Draft}, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertClosedWatertight(t, "arc and separate circle", m)
	// An initially tangent extension has genuine straight generators and
	// its corners lie outside the circle. Keep that valid ruled contour.
	s = convexDraftSketch(false)
	s.Entities[0].Pts = []Vec2{{}, {X: 10}, {X: -10}}
	s.Entities[1].Pts = []Vec2{{X: -10}, {X: -10, Y: -3}}
	s.Entities[2].Pts = []Vec2{{X: -10, Y: -3}, {X: 10, Y: -3}}
	s.Entities[3].Pts = []Vec2{{X: 10, Y: -3}, {X: 10}}
	step, err := exactSweep(f, s)
	if err != nil || step.Values[0] != 3 {
		t.Fatalf("lost tangent profile %v", err)
	}
}
