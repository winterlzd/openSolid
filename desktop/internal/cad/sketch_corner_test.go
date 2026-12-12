package cad

import (
	"encoding/json"
	"math"
	"testing"
)

func drivenPlate(center bool) (*Document, *Sketch) {
	d := NewDocument()
	s := &Sketch{ID: d.NewID("sk"), Name: "可调板", Plane: PlaneXY(), Support: "Front"}
	if center {
		s.Entities, s.Constraints = BuildCenterRectangle(d.NewID, V2(40, 25), V2(80, 50), false)
	} else {
		s.Entities, s.Constraints = BuildCornerRectangle(d.NewID, V2(0, 0), V2(80, 50), false)
	}
	bottom, right := s.Entities[0].ID, s.Entities[1].ID
	s.Constraints = append(s.Constraints,
		&Constraint{ID: "origin", Kind: Fixed, A: PointRef{bottom, 0}, Driving: true},
		&Constraint{ID: "width", Kind: Distance, A: PointRef{bottom, 0}, B: PointRef{bottom, 1}, Value: 80, Driving: true},
		&Constraint{ID: "height", Kind: Distance, A: PointRef{right, 0}, B: PointRef{right, 1}, Value: 50, Driving: true},
	)
	d.Sketches = []*Sketch{s}
	return d, s
}

func cornerSolve(t *testing.T, s *Sketch) {
	t.Helper()
	r := Solve(s, SolveOptions{})
	if !r.Solved || r.Status != "fully" || r.DOF != 0 || r.Residual > 1e-6 {
		t.Fatalf("unexpected corner solve %+v", r)
	}
	if c, err := s.Contours(); err != nil || len(c) != 1 {
		t.Fatalf("closed profile lost: %d %v", len(c), err)
	}
}

func TestSketchCornerDrivesPlate(t *testing.T) {
	for _, round := range []bool{true, false} {
		for _, center := range []bool{true, false} {
			name := "rect"
			if center {
				name = "center"
			}
			if round {
				name += "/fillet"
			} else {
				name += "/chamfer"
			}
			t.Run(name, func(t *testing.T) {
				d, s := drivenPlate(center)
				cornerSolve(t, s)
				var blend string
				var err error
				a, b := s.Entities[0].ID, s.Entities[1].ID
				if round {
					blend, err = SketchFillet(s, a, b, 6, d.NewID)
				} else {
					blend, err = SketchChamfer(s, a, b, 7, 3, d.NewID)
				}
				if err != nil {
					t.Fatal(err)
				}
				cornerSolve(t, s)
				var dims []*Constraint
				for _, c := range s.Constraints {
					switch c.ID {
					case "width":
						c.Value = 110
					case "height":
						c.Value = 35
					default:
						if c.Kind == Radius || c.Kind == Distance {
							dims = append(dims, c)
						}
					}
				}
				if round && len(dims) != 1 || !round && len(dims) != 2 {
					t.Fatalf("expected editable corner dimensions, got %d", len(dims))
				}
				dims[0].Value = 9
				v := 9.
				if !round {
					dims[1].Value = 4
					v = 4
				}
				cornerSolve(t, s)
				if s.Entity(a).Pts[1].Dist(V2(101, 0)) > 1e-5 || s.Entity(b).Pts[0].Dist(V2(110, v)) > 1e-5 || s.Entity(b).Pts[1].Dist(V2(110, 35)) > 1e-5 {
					t.Fatalf("wrong driven plate %+v %+v", s.Entity(a), s.Entity(b))
				}
				if round && math.Abs(s.Entity(blend).RadiusAt()-9) > 1e-6 {
					t.Fatal("radius not updated")
				}
				raw, err := d.Marshal()
				if err != nil {
					t.Fatal(err)
				}
				restored, err := UnmarshalDocument(raw)
				if err != nil {
					t.Fatal(err)
				}
				r := restored.Sketch(s.ID)
				cornerSolve(t, r)
				if !r.RemoveEntity(blend) {
					t.Fatal("cannot remove corner")
				}
				cornerSolve(t, r)
				if r.Entity(a).Pts[1].Dist(V2(110, 0)) > 1e-5 || r.Entity(b).Pts[0].Dist(V2(110, 0)) > 1e-5 {
					t.Fatal("sharp corner not restored")
				}
			})
		}
	}
}

func TestSketchCornerSanity(t *testing.T) {
	for _, name := range []string{"construction", "duplicate", "nonLine", "short", "nan", "offSegment", "fixedLine", "projection", "thirdSide"} {
		t.Run(name, func(t *testing.T) {
			d, s := drivenPlate(false)
			a, b := s.Entities[0], s.Entities[1]
			radius := 4.
			switch name {
			case "construction":
				a.Construction = true
			case "duplicate":
				b = a
			case "nonLine":
				b.Kind = EntitySpline
			case "short":
				radius = 50
			case "nan":
				radius = math.NaN()
			case "offSegment":
				a.Pts[1].X = 40
			case "fixedLine":
				s.Constraints = append(s.Constraints, &Constraint{ID: "locked", Kind: Fixed, Refs: []string{b.ID}})
			case "projection":
				a.Projection = &ProjectionRef{EdgeID: "edge", CurveKind: "line"}
			case "thirdSide":
				s.Entities = append(s.Entities, &Entity{ID: "other", Kind: EntityLine, Pts: []Vec2{V2(80, 0), V2(83, -9)}})
			}
			before, _ := json.Marshal(s)
			if _, err := SketchFillet(s, a.ID, b.ID, radius, d.NewID); err == nil {
				t.Fatal("unsafe corner accepted")
			}
			after, _ := json.Marshal(s)
			if string(after) != string(before) {
				t.Fatal("failed operation changed sketch")
			}
		})
	}
}

func TestSketchCornerChainAndOverrun(t *testing.T) {
	for _, center := range []bool{true, false} {
		d, s := drivenPlate(center)
		var blends []string
		for i := 0; i < 4; i++ {
			id, err := SketchFillet(s, s.Entities[i].ID, s.Entities[(i+1)%4].ID, 6, d.NewID)
			if err != nil {
				t.Fatalf("corner %d: %v", i, err)
			}
			blends = append(blends, id)
			cornerSolve(t, s)
		}
		for _, params := range [][3]float64{{120, 70, 12}, {50, 40, 18}, {80, 50, 6}} {
			for _, c := range s.Constraints {
				if c.ID == "width" {
					c.Value = params[0]
				}
				if c.ID == "height" {
					c.Value = params[1]
				}
				if c.Kind == Radius {
					c.Value = params[2]
				}
			}
			cornerSolve(t, s)
			for i, corner := range s.Corners {
				want := []Vec2{V2(params[0], 0), V2(params[0], params[1]), V2(0, params[1]), V2(0, 0)}[i]
				if p := s.Entity(corner.Vertex).Pts[0]; p.Dist(want) > 1e-5 {
					t.Fatalf("vertex %d moved %v vs %v", i, p, want)
				}
				arc := s.Entity(corner.Blend)
				if math.Abs(arc.RadiusAt()-params[2]) > 1e-5 {
					t.Fatal("wrong effective radius")
				}
				for j, ref := range []PointRef{corner.A, corner.B} {
					line := s.Entity(ref.Entity)
					if math.Abs(line.Pts[0].Sub(line.Pts[1]).Unit().Dot(arc.Pts[j+1].Sub(arc.Pts[0]).Unit())) > 1e-6 {
						t.Fatalf("lost tangent on %s", line.ID)
					}
				}
			}
		}
		for _, r := range []float64{25, 26, 40} {
			trial := s.Clone()
			for _, c := range trial.Constraints {
				if c.Kind == Radius {
					c.Value = r
				}
			}
			if res := Solve(trial, SolveOptions{SkipDiagnostics: true}); res.Solved {
				t.Fatalf("overlapping radius %g accepted", r)
			}
		}
		for _, i := range []int{2, 1, 3, 0} {
			if !s.RemoveEntity(blends[i]) {
				t.Fatal("lost neighbor")
			}
			cornerSolve(t, s)
		}
		if len(s.Corners) != 0 || s.Entity(s.Entities[0].ID).Pts[0].Len() > 1e-6 {
			t.Fatal("origin drifted")
		}
	}
}

func TestSketchCornerProfilesAndOblique(t *testing.T) {
	d, s := drivenPlate(false)
	s.Entities = append(s.Entities, &Entity{ID: "bore", Kind: EntityCircle, Pts: []Vec2{V2(77, 3)}, Radius: 2})
	if _, err := SketchChamfer(s, s.Entities[0].ID, s.Entities[1].ID, 6, 6, d.NewID); err == nil {
		t.Fatal("chamfer across hole accepted")
	}
	for _, deg := range []float64{25, 60, 90, 142, 165} {
		for _, flip := range []float64{1, -1} {
			a := deg * math.Pi / 180
			d := NewDocument()
			p := V2(30, 9)
			u, v := V2(1, 0), V2(math.Cos(a), math.Sin(a)*flip)
			s := &Sketch{Entities: []*Entity{{ID: "a", Kind: EntityLine, Pts: []Vec2{p, p.Add(u.Scale(50))}}, {ID: "b", Kind: EntityLine, Pts: []Vec2{p.Add(v.Scale(45)), p}}}}
			blend, err := SketchFillet(s, "b", "a", 4, d.NewID)
			if err != nil {
				t.Fatalf("angle %g: %v", deg, err)
			}
			arc := s.Entity(blend)
			setback := 4 / math.Tan(a/2)
			if math.Abs(arc.Pts[0].Dist(p)-4/math.Sin(a/2)) > 1e-7 || arc.Pts[1].Dist(p.Add(v.Scale(setback))) > 1e-7 || arc.Pts[2].Dist(p.Add(u.Scale(setback))) > 1e-7 {
				t.Fatalf("angle %g: %v", deg, arc)
			}
			if !s.RemoveEntity("a") || s.Entity("b").Pts[1].Dist(p) > 1e-5 || len(s.Entities) != 1 || len(s.Constraints) != 0 || len(s.Corners) != 0 {
				t.Fatal("deleting parent left broken corner")
			}
		}
	}
}

func TestSketchCornerRejectIncompleteFile(t *testing.T) {
	d, s := drivenPlate(false)
	if _, err := SketchChamfer(s, s.Entities[0].ID, s.Entities[1].ID, 6, 4, d.NewID); err != nil {
		t.Fatal(err)
	}
	raw, _ := d.Marshal()
	loaded, err := UnmarshalDocument(raw)
	if err != nil || loaded.Version != 10 {
		t.Fatalf("version %v, %v", loaded, err)
	}
	for _, damage := range []func(*Sketch){
		func(s *Sketch) { s.Corners[0].A.Point = 2 },
		func(s *Sketch) { s.Corners[0].Vertex = "dangling" },
		func(s *Sketch) { s.Corners[0].Relations[0] = "dangling" },
		func(s *Sketch) { s.Corners[0].Dimensions[1] = "dangling" },
		func(s *Sketch) { s.Entity(s.Corners[0].Blend).Pts = nil },
		func(s *Sketch) { s.Entity(s.Corners[0].Vertex).Pts[0].Y += .5 },
	} {
		damaged := s.Clone()
		damage(damaged)
		d.Sketches[0] = damaged
		raw, _ := d.Marshal()
		if _, err := UnmarshalDocument(raw); err == nil {
			t.Fatal("damaged corner accepted")
		}
	}
	if s.ValidateCorners() != nil {
		t.Fatal("shared mutable corner state")
	}
}

func TestCornerSideIdentityAtShortWeb(t *testing.T) {
	d, s := drivenPlate(false)
	for i := 0; i < 4; i++ {
		if _, err := SketchFillet(s, s.Entities[i].ID, s.Entities[(i+1)%4].ID, 7, d.NewID); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range []float64{7, 15, 24.9, 21} {
		for _, c := range s.Constraints {
			if c.Kind == Radius {
				c.Value = r
			}
		}
		cornerSolve(t, s)
		mesh, err := ExtrudeSketchTagged(s, ExtrudeOptions{Depth: 10}, "f")
		if err != nil {
			t.Fatal(err)
		}
		if len(mesh.Faces) != 10 {
			t.Fatalf("R%g faces %v", r, mesh.Faces)
		}
		for i := 0; i < 4; i++ {
			if face := mesh.Faces[makeFaceID("f", "side:entity:"+s.Entities[i].ID)]; face.Kind != SurfacePlane || !face.Planar {
				t.Fatalf("R%g lost planar face %d, %v", r, i, face)
			}
			if face := mesh.Faces[makeFaceID("f", "side:entity:"+s.Corners[i].Blend)]; face.Kind != SurfaceCylinder || math.Abs(face.Radius-r) > 1e-6 {
				t.Fatalf("R%g lost cylinder %d, %v", r, i, face)
			}
		}
		if rel := math.Abs(mesh.Volume()/(10*(80*50-(4-math.Pi)*r*r)) - 1); rel > 0.00025 {
			t.Fatalf("R%g preview volume error %g", r, rel)
		}
	}
}
