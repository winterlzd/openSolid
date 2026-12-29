package cad

import (
	"math"
	"slices"
	"testing"
)

// Integrate horizontal slices of an equal-radius lens clipped by
// z+g*y=h. Independently subtract circular segments of a tapered bore.
func inclinedLensReference(k, h, g float64, c Vec2, radius float64) (float64, Vec3) {
	const n = 32768
	var volume float64
	var moment Vec3
	for i := 0; i <= n; i++ {
		z := 8 * float64(i) / n
		y := (h - z) / g
		r := 10 + k*z
		limit := math.Sqrt(r*r - 36)
		q := min(limit, max(-limit, y))
		f := func(p float64) Vec2 {
			s := math.Sqrt(max(0, r*r-p*p))
			return V2(p*s+r*r*math.Asin(p/r)-12*p, -2*s*s*s/3-6*p*p)
		}
		lens := f(q).Sub(f(-limit))
		r = radius - k*z
		q = min(r, max(-r, y-c.Y))
		s := math.Sqrt(max(0, r*r-q*q))
		bore := q*s + r*r*(math.Asin(q/r)+math.Pi/2)
		weight := float64(2 + 2*(i%2))
		if i == 0 || i == n {
			weight = 1
		}
		weight *= 8. / (3 * n)
		area := lens.X - bore
		volume += weight * area
		moment = moment.Add(V3(-c.X*bore, lens.Y-c.Y*bore+2*s*s*s/3, z*area).Scale(weight))
	}
	return volume, moment.Scale(1 / volume)
}

func TestInclinedDraftMoments(t *testing.T) {
	s := lensSketch(10, 10, false)
	s.Plane = AxisAlignedPlane(V3(-13, 5, 8), V3(1, -3, 2))
	c := V2(.3, -.25)
	s.Entities = append(s.Entities, circle(c, 1.7))
	axis := s.Plane.Normal()
	for _, sign := range []float64{1, -1} {
		for _, outward := range []bool{false, true} {
			for _, offset := range []float64{0, .7} {
				n := axis.Scale(sign).Add(s.Plane.YDir.Scale(.2)).Unit()
				p := s.Plane.Origin.Add(axis.Scale(5 * sign))
				f := &Feature{ID: "lens", Kind: FeatExtrude, Op: "boss", SketchID: s.ID, Depth: offset, Draft: -math.Atan(.1) * 180 / math.Pi,
					Reverse: sign < 0, DraftOutward: outward, EndCondition: "upToSurface",
					TargetFaces: []FaceRef{{SurfaceKind: SurfacePlane, Point: p.Add(n.Scale(offset)), Normal: n.Scale(-2)}}}
				if offset > 0 {
					f.EndCondition = "offsetFromSurface"
				}
				slices.Reverse(s.Entities)
				a, err := exactSweep(f, s)
				if err != nil {
					t.Fatal(err)
				}
				k := -.1
				if outward {
					k = .1
				}
				want, center := inclinedLensReference(k*sign, 5, .2, c, 1.7)
				values := a.Values
				if a.Kind != exactRuledSolid || len(values) != 38 || values[0] != ruledInclinedDraft || values[1] != 2 || values[5] != 1 ||
					values[6]*sign <= 5 || math.Abs(values[7]-k) > 1e-10 || V3(values[17], values[18], values[19]).Dist(p) > 1e-10 ||
					V3(values[20], values[21], values[22]).Dist(n) > 1e-10 {
					t.Fatalf("wrong clip or local frame: %v", values)
				}
				if v := math.Ldexp(values[2], int(values[4])); math.Abs(v-want) > 1e-7 {
					t.Fatalf("volume %.12g expected %.12g", v, want)
				}
				point := s.Plane.ToWorld(V2(center.X, center.Y)).Add(axis.Scale(sign * center.Z))
				if v, err := extrusionAnchor(f, s, s.Plane); err != nil || v.Dist(point) > 1e-8 {
					t.Fatalf("anchor %v expected %v: %v", v, point, err)
				}
			}
		}
	}
}

func checkInclinedDraft(t *testing.T, s *Sketch, f *Feature, m *Mesh, limit extrusionLimit) {
	t.Helper()
	assertClosedWatertight(t, "inclined draft", m)
	axis := s.Plane.Normal()
	if f.Reverse {
		axis = axis.Scale(-1)
	}
	capID := makeFaceID(f.ID, "cap_top")
	if f.Reverse {
		capID = makeFaceID(f.ID, "cap_bot")
	}
	if len(m.Faces) != len(s.Entities)+2 || m.Faces[capID].Normal.Dist(limit.normal) > 1e-9 {
		t.Fatalf("lost face or wrong cap %s %v", capID, m.Faces)
	}
	walls := map[TopoID]bool{}
	for i, tr := range m.Tris {
		id := m.FaceIDs[i]
		sf := m.Faces[id]
		if !sf.profileCap && sf.profileSource == "" {
			t.Fatalf("untraced side %s", id)
		}
		for _, index := range tr {
			p := m.Verts[index]
			if p.Sub(s.Plane.Origin).Dot(axis) < -1e-8 || p.Sub(limit.point).Dot(limit.normal) > 1e-8 {
				t.Fatalf("outside trimmed slab %v", p)
			}
			q := p.Sub(sf.Origin)
			switch sf.Kind {
			case SurfacePlane:
				if math.Abs(q.Dot(sf.Normal)) > 1e-8 {
					t.Fatalf("point %v off %v", p, sf)
				}
			case SurfaceCone:
				r := sf.Radius - q.Dot(sf.Normal)*math.Tan(sf.HalfAngle)
				if r <= 0 || math.Abs(q.Cross(sf.Normal).Len()-r) > 1e-8 {
					t.Fatalf("point %v off %v", p, sf)
				}
			default:
				t.Fatalf("uncertain face %v", sf)
			}
			walls[id] = true
		}
	}
	if len(walls) != len(m.Faces) {
		t.Fatalf("unused supports %v", m.Faces)
	}
}

func TestInclinedDraftPreview(t *testing.T) {
	for _, tc := range []struct {
		s           *Sketch
		draft, g, h float64
	}{
		// These three ordinary inclinations used to reject all arc tapers.
		{arcDraftSketch(-4), 12, .1, 10},
		{convexDraftSketch(false), 8, .15, 10},
		{lensSketch(10, 10, false), -12, .2, 6},
		{lensSketch(10, 10, true), 11, .25, 7},
		{arcDraftSketch(7), 7, .32, 8},
		{convexDraftSketch(true), 5, .18, 8},
		{lensSketch(16, 9, false), -8, .12, 7},
	} {
		s := tc.s
		f := &Feature{ID: "boss", Kind: FeatExtrude, SketchID: s.ID, Op: "boss", Draft: tc.draft, EndCondition: "upToSurface"}
		for _, sign := range []float64{1, -1} {
			f.Reverse = sign < 0
			f.TargetFaces = []FaceRef{{Normal: V3(tc.g, 0, sign), Point: V3(0, 0, tc.h*sign)}}
			limit, err := f.extrusionLimit(V3(0, 0, sign))
			if err != nil {
				t.Fatal(err)
			}
			step, err := exactSweep(f, s)
			if err != nil {
				t.Fatalf("draft %.3g slope %.3g reverse %v: %v", tc.draft, tc.g, f.Reverse, err)
			}
			pl := step.Values
			if pl[0] != ruledInclinedDraft || pl[3] != 0 || int(pl[1]) != len(s.Entities) {
				t.Fatalf("wrong recipe %v", pl)
			}
			d := NewDocument()
			d.Sketches = []*Sketch{s}
			if v := d.limitVersion(f); v != 54 {
				t.Fatalf("incompatible version %d", v)
			}
			m, err := d.featureMesh(f, &BuildResult{Bodies: []*Mesh{BoxMesh(V3(-12, -12, 9), V3(12, 12, 10))}})
			if err != nil {
				t.Fatal(err)
			}
			checkInclinedDraft(t, s, f, m, limit)
			if rel := m.Volume()/math.Ldexp(pl[2], int(pl[4])) - 1; math.Abs(rel) > .002 {
				t.Fatalf("draft %.3g slope %.3g reverse %v preview differs by %g", tc.draft, tc.g, f.Reverse, rel)
			}
			slices.Reverse(s.Entities)
		}
	}
}

func TestInclinedDraftMixedPreview(t *testing.T) {
	s := lensSketch(10, 10, false)
	s.Entities = append(s.Entities, circle(V2(.15, 1), 1.5))
	rects := rect(4, 3)
	for _, e := range rects {
		for i := range e.Pts {
			e.Pts[i].X += 15
		}
	}
	s.Entities = append(s.Entities, rects...)
	f := &Feature{ID: "dual", Kind: FeatExtrude, SketchID: s.ID, Op: "boss", Draft: 6, EndCondition: "offsetFromSurface", Depth: .7}
	for _, sign := range []float64{1, -1} {
		f.Reverse = sign < 0
		f.TargetFaces = []FaceRef{{Normal: V3(.1, -.2, sign), Point: V3(0, 0, 6*sign)}}
		limit, err := f.extrusionLimit(V3(0, 0, sign))
		if err != nil {
			t.Fatal(err)
		}
		steps, err := solidProfileSteps(f, s, false)
		if err != nil || len(steps) != 2 || steps[0].Values[0]+steps[1].Values[0] != ruledInclinedDraft+ruledToPlane {
			t.Fatal("missing mixed operation", steps, err)
		}
		m, err := ResolveExtrudeToSurface(s, f, []*Mesh{BoxMesh(V3(-12, -12, 9), V3(12, 12, 10))})
		if err != nil {
			t.Fatal(err)
		}
		checkInclinedDraft(t, s, f, m, limit)
		slices.Reverse(s.Entities)
	}
}

func TestInclinedDraftRejectsUnsafe(t *testing.T) {
	for _, name := range []string{"hiddenExtremum", "parallel", "hyperbola", "ambiguousCorner", "bore", "collapse", "backward", "thin", "second", "sameDirection"} {
		t.Run(name, func(t *testing.T) {
			s := lensSketch(10, 10, false)
			f := &Feature{ID: "ex", Kind: FeatExtrude, SketchID: s.ID, Op: "boss", Draft: 12, EndCondition: "upToSurface", TargetFaces: []FaceRef{{Normal: V3(.2, 0, 1), Point: V3(0, 0, 5)}}}
			switch name {
			case "hiddenExtremum":
				// Both intersections are at x=0. The arc between them
				// reaches the target at x=4, strictly before the cap.
				f.TargetFaces[0].Point.Z = .8 - 1e-7
			case "parallel":
				f.TargetFaces[0].Normal.Z = 0
			case "hyperbola":
				f.TargetFaces[0].Normal.X = 5
				f.TargetFaces[0].Point.Z = 27
			case "ambiguousCorner":
				f.TargetFaces[0].Normal.X = 4
				f.TargetFaces[0].Point.Z = 20
			case "bore":
				s.Entities = append(s.Entities, circle(V2(0, 0), 1))
			case "collapse":
				f.Draft = -36
				f.TargetFaces[0].Point.Z = 9
			case "backward":
				f.Reverse = true
			case "thin":
				f.Thin = true
			case "second":
				f.Draft2 = 8
			case "sameDirection":
				f.Both = true
			}
			if _, err := exactSweep(f, s); err == nil {
				t.Fatal("unsafe inclined draft accepted")
			}
			if _, err := ResolveExtrudeToSurface(s, f, []*Mesh{BoxMesh(V3(-12, -12, 9), V3(12, 12, 10))}); err == nil {
				t.Fatal("unsafe preview accepted")
			}
		})
	}
}
