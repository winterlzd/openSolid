package cad

import (
	"maps"
	"math"
	"slices"
	"testing"
)

func arcDraftSketch(k float64) *Sketch {
	h := math.Sqrt(100 - k*k)
	a, b := V2(-h, -k), V2(h, -k)
	return &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "chord", Kind: EntityLine, Pts: []Vec2{b, a}},
		{ID: "rim", Kind: EntityArc, Pts: []Vec2{{}, a, b}, Radius: 10, CW: true},
	}}
}

func TestArcDraftPreviewAndPlane(t *testing.T) {
	for _, k := range []float64{-5, 0, 7} {
		s := arcDraftSketch(k)
		s.Plane = AxisAlignedPlane(V3(12, -5, 36), V3(-.4, 1, .3))
		for _, reverse := range []bool{false, true} {
			f := &Feature{ID: "ex", Kind: FeatExtrude, Depth: 5, Draft: 20, Reverse: reverse, Op: "cut"}
			step, err := exactSweep(f, s)
			if err != nil {
				t.Fatalf("k=%g reverse=%t: %v", k, reverse, err)
			}
			p := step.Values
			if step.Kind != exactRuledSolid || len(p) != 54 || p[0] != ruledToPlane || p[3] != 2 || p[10] != 3 || p[11] != 2 || p[12] != 2 {
				t.Fatalf("not a clipped two-arc cone: %+v", step)
			}
			point, normal := V3(p[4], p[5], p[6]), V3(p[7], p[8], p[9])
			axis := s.Plane.Normal()
			slope := math.Tan(f.Draft * math.Pi / 180)
			wantNormal := s.Plane.YDir.Add(axis.Scale(slope)).Unit().Scale(-1)
			if normal.Dist(wantNormal) > 1e-10 || math.Abs(point.Sub(s.Plane.ToWorld(V2(0, -k))).Dot(normal)) > 1e-10 {
				t.Fatalf("wrong half-space %v %v", point, normal)
			}
			for _, i := range []int{15, 21, 35, 41} {
				seam := V3(p[i], p[i+1], p[i+2])
				if seam.Sub(point).Dot(normal) <= 0 {
					t.Fatal("cone seam retained", seam)
				}
			}
			m, err := ExtrudeSketchTagged(s, ExtrudeOptions{Depth: f.Depth, Draft: f.Draft, Reverse: reverse}, f.ID)
			if err != nil {
				t.Fatal(err)
			}
			assertClosedWatertight(t, "arc draft", m)
			if len(m.Faces) != 4 {
				t.Fatalf("fragmented faces: %v", m.Faces)
			}
			var cone, flat TopoID
			for id, face := range m.Faces {
				if face.Kind == SurfaceCone && face.profileSource == "2:sk:arc:rim" {
					cone = id
					if math.Abs(math.Tan(face.HalfAngle)+slope) > 1e-10 {
						t.Fatal("wrong cone angle", face)
					}
				}
				if face.Planar && face.profileSource == "2:sk:line:chord" && face.Normal.Dist(normal) < 1e-10 {
					flat = id
				}
			}
			if cone == "" || flat == "" {
				t.Fatalf("missing source IDs: %+v", m.Faces)
			}
			interior := false
			for i, tr := range m.Tris {
				id := m.FaceIDs[i]
				if id != flat && id != cone {
					continue
				}
				for _, j := range tr {
					x := m.Verts[j]
					z := x.Sub(s.Plane.Origin).Dot(axis)
					planeError := x.Sub(point).Dot(normal)
					coneError := s.Plane.ToLocal(x).Len() - (10 + slope*z)
					if planeError > 1e-8 || coneError > 1e-8 || id == flat && math.Abs(planeError) > 1e-8 || id == cone && math.Abs(coneError) > 1e-8 {
						t.Fatalf("point %v not on retained wall: plane=%g cone=%g", x, planeError, coneError)
					}
					if id == flat && math.Abs(z) > 1e-6 && math.Abs(z) < f.Depth-1e-6 {
						interior = true
						if math.Abs(coneError) > 1e-8 {
							t.Fatal("linearly interpolated seam", x)
						}
					}
				}
			}
			if !interior {
				t.Fatalf("no interior arc/plane intersections for k=%g", k)
			}
		}
	}
}

func TestArcDraftRefusesUnsupported(t *testing.T) {
	for _, kind := range []string{"tangent", "disjoint", "dualCollapse", "inclinedCrossing", "hole", "chordHole", "gap", "through"} {
		t.Run(kind, func(t *testing.T) {
			s := arcDraftSketch(-4)
			f := &Feature{ID: "ex", Kind: FeatExtrude, SketchID: s.ID, Depth: 6, Draft: 12}
			switch kind {
			case "tangent":
				f.Draft = -math.Atan(.5) * 180 / math.Pi
			case "disjoint":
				f.Draft = -35
			case "dualCollapse":
				f.Both, f.Depth2, f.Draft2 = true, 8, -35
			case "inclinedCrossing":
				f.EndCondition = "upToSurface"
				f.TargetFaces = []FaceRef{{Normal: V3(.1, 0, 1), Point: V3(0, 0, .4)}}
			case "gap":
				s.Entities[0].Pts[0].X += 3e-5
			case "through":
				f.EndCondition = "through"
			case "chordHole":
				s.Entities = append(s.Entities, &Entity{ID: "outer", Kind: EntityCircle, Radius: 20, Pts: []Vec2{{}}})
			case "hole":
				s.Entities = append(s.Entities, &Entity{ID: "hole", Kind: EntityCircle, Radius: 1, Pts: []Vec2{V2(0, 7)}})
			}
			if _, err := exactSweep(f, s); err == nil {
				t.Error("unsafe exact rebuild")
			}
			d := NewDocument()
			d.Sketches = []*Sketch{s}
			if _, err := d.featureMesh(f, &BuildResult{Bodies: []*Mesh{BoxMesh(V3(-5, -5, 9), V3(5, 5, 10))}}); err == nil {
				t.Error("unsafe preview")
			}
		})
	}
}

func TestArcDraftPersistedWalls(t *testing.T) {
	s := arcDraftSketch(0)
	f := &Feature{ID: "ex", Kind: FeatExtrude, SketchID: s.ID, Depth: 6, Op: "boss"}
	d := NewDocument()
	d.Sketches, d.Features = []*Sketch{s}, []*Feature{f}
	before := d.RebuildFrom(nil)
	if len(f.ProfileNames) != 2 {
		t.Fatal("missing original walls", f.ProfileNames)
	}
	names := maps.Clone(f.ProfileNames)
	var side, edge TopoID
	for id, face := range before.Bodies[0].Faces {
		if face.Planar && face.Normal.Y < -.99 {
			side = id
		}
	}
	for _, e := range before.BodyTess[0].EdgeGroups {
		if slices.Contains(e.FaceIDs[:], side) && slices.Contains(e.FaceIDs[:], "ex:cap_top") {
			edge = e.ID
		}
	}
	if side == "" || edge == "" {
		t.Fatal("missing source wall and edge", side, edge)
	}
	f.Draft = 14
	s.Entities = arcDraftSketch(3).Entities
	slices.Reverse(s.Entities)
	verify := func(doc *Document, b *BuildResult) {
		t.Helper()
		if !maps.Equal(names, doc.Features[0].ProfileNames) {
			t.Fatal("wall names changed", doc.Features[0].ProfileNames)
		}
		face, err := ResolvePlanarFace(b.Bodies, side)
		if err != nil || math.Abs(face.Normal.Z+math.Sin(14*math.Pi/180)) > 1e-9 {
			t.Fatal("lost support", face, err)
		}
		cap, _, err := ResolveEdge(b.Bodies, edge)
		if err != nil || math.Abs(cap.Start.Y+3+6*math.Tan(14*math.Pi/180)) > 1e-9 {
			t.Fatal("lost edge", cap, err)
		}
	}
	verify(d, d.RebuildFrom(before))
	raw, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	cp, err := UnmarshalDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	verify(cp, cp.Rebuild())
}

// Closed-form first moments provide a separate check on the non-polynomial
// sections used to locate a sketch-driven array.
func TestArcDraftAnchors(t *testing.T) {
	for _, k := range []float64{-6, 0, 7} {
		s := arcDraftSketch(k)
		for _, slope := range []float64{-.35, .4} {
			f := &Feature{Kind: FeatExtrude, Depth: 5, Draft: math.Atan(slope) * 180 / math.Pi}
			center, err := extrusionAnchor(f, s, PlaneXY())
			if err != nil {
				t.Fatal(err)
			}
			constant := 10 - k
			primitive := func(z float64) Vec3 {
				r, q := 10+z*slope, k+z*slope
				h := math.Sqrt(r*r - q*q)
				area := r*r*math.Acos(-q/r) + q*h
				v := r*area/3 - 2*math.Pow(h, 3)/9
				y := 2 * math.Pow(h, 5) / (15 * constant)
				axial := r*r*area/4 - math.Pow(h, 5)/(20*constant) - constant*math.Pow(h, 3)/12
				return V3(v, y, (axial-10*v)/slope)
			}
			m := primitive(f.Depth).Sub(primitive(0))
			want := V3(0, m.Y/m.X, m.Z/m.X)
			if center.Dist(want) > 1e-9 {
				t.Fatalf("k=%g slope=%g got %v want %v", k, slope, center, want)
			}
		}
	}
}

func TestArcDraftStraightSplineChord(t *testing.T) {
	s := arcDraftSketch(-2)
	s.Entities[0].Kind = EntitySpline
	f := &Feature{ID: "ex", Kind: FeatExtrude, Depth: 4, Draft: 15}
	if _, err := exactSweep(f, s); err != nil {
		t.Fatal(err)
	}
	m, err := ExtrudeSketchTagged(s, ExtrudeOptions{Depth: f.Depth, Draft: f.Draft}, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if m.Faces["ex:side:entity:rim"].Kind != SurfaceCone || !m.Faces["ex:side:entity:chord"].Planar {
		t.Fatal("lost analytic wall", m.Faces)
	}
	tess := m.BuildTessellation("body")
	arcs := 0
	for _, e := range tess.EdgeGroups {
		if e.CurveKind != "arc" {
			continue
		}
		arcs++
		dr := e.Start.Z * math.Tan(f.Draft*math.Pi/180)
		r := 10 + dr
		length := 2 * r * math.Acos((2-dr)/r)
		if math.Abs(e.Length-length) > 1e-9 || math.Abs(e.Radius-r) > 1e-9 {
			t.Fatalf("fitted cap rim r=%g length=%g want %g %g", e.Radius, e.Length, r, length)
		}
	}
	if arcs != 2 {
		t.Fatal("missing cap arcs", arcs)
	}
}
