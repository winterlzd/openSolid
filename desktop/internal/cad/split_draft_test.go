package cad

import (
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
)

// Independent solid moments from the slice references used for continuous
// drafts, less one bore frustum per side. Keep the centroid in sketch axes.
func splitReference(lens, clipped bool, center Vec2, radius float64, z, slope [2]float64) (float64, Vec3) {
	var volume float64
	var moment Vec3
	for i, k := range slope {
		a, b := min(z[i], 0), max(z[i], 0)
		var v float64
		var c Vec3
		if lens {
			v, c = lensReference(clipped, k, a, b)
		} else {
			v, c = convexDraftReference(clipped, k, a, b)
		}
		r, s := radius-a*k, radius-b*k
		h := math.Pi * (b - a) * (r*r + r*s + s*s) / 3
		w := a + (b-a)*(r*r+2*r*s+3*s*s)/(4*(r*r+r*s+s*s))
		volume += v - h
		moment = moment.Add(c.Scale(v)).Sub(V3(center.X, center.Y, w).Scale(h))
	}
	return volume, moment.Scale(1 / volume)
}

func checkSplitWalls(t *testing.T, s *Sketch, m *Mesh, slope [2]float64) {
	t.Helper()
	if len(m.Faces) != 2*len(s.Entities)+2 {
		t.Fatalf("lost or duplicate walls %+v", m.Faces)
	}
	axis := s.Plane.Normal()
	for i, tr := range m.Tris {
		sf := m.Faces[m.FaceIDs[i]]
		if sf.profileCap {
			continue
		}
		k, sign := slope[0], -1.
		if strings.HasPrefix(sf.profileSource, draftAbove) {
			k, sign = slope[1], 1
		} else if !strings.HasPrefix(sf.profileSource, draftBelow) {
			t.Fatalf("missing draft side %s", sf.profileSource)
		}
		if strings.HasSuffix(sf.profileSource, ":circle:bore") {
			k = -k
		}
		for _, j := range tr {
			p := m.Verts[j]
			z := p.Sub(s.Plane.Origin).Dot(axis)
			if sign*z < -1e-8 {
				t.Fatalf("vertex %v on opposite half of %s", p, sf.ID)
			}
			q := p.Sub(sf.Origin)
			if sf.Planar {
				if math.Abs(sf.Normal.Dot(axis)+math.Sin(math.Atan(k))) > 1e-10 || math.Abs(q.Dot(sf.Normal)) > 1e-8 {
					t.Fatalf("vertex %v off plane %+v", p, sf)
				}
				continue
			}
			if (k == 0) != (sf.Kind == SurfaceCylinder) || (k != 0) != (sf.Kind == SurfaceCone) ||
				math.Abs(k+math.Tan(sf.HalfAngle)) > 1e-10 || math.Abs(q.Cross(axis).Len()-sf.Radius-z*k) > 1e-8 {
				t.Fatalf("vertex %v off analytic wall %+v", p, sf)
			}
		}
	}
}

func splitEdgeNames(t *testing.T, b *BuildResult, sk *Sketch, holes int) map[TopoID]bool {
	t.Helper()
	names := map[TopoID]bool{}
	rims := 0
	for _, e := range b.BodyTess[0].EdgeGroups {
		if e.Ambiguous || names[e.ID] {
			t.Fatalf("ambiguous or repeated edge %s", e.ID)
		}
		names[e.ID] = true
		if math.Abs(e.Start.Sub(sk.Plane.Origin).Dot(sk.Plane.Normal())) > 1e-8 || math.Abs(e.End.Sub(sk.Plane.Origin).Dot(sk.Plane.Normal())) > 1e-8 {
			continue
		}
		rims++
		a, c := b.Bodies[0].Faces[e.FaceIDs[0]], b.Bodies[0].Faces[e.FaceIDs[1]]
		if a.Planar && c.Planar {
			if e.CurveKind != "line" {
				t.Fatalf("lost straight waist %s", e.ID)
			}
			continue
		}
		kind, center, axis, radius, length, ok := splitDraftRim(e.Points, a, c)
		if !ok || kind != e.CurveKind || center.Dist(e.Center) > 1e-8 || axis.Dist(e.Normal) > 1e-8 ||
			math.Abs(radius-e.Radius) > 1e-8 || math.Abs(length-e.Length) > 1e-8 {
			t.Fatalf("unverified neutral curve %s kind=%s radius=%g length=%g", e.ID, e.CurveKind, e.Radius, e.Length)
		}
	}
	if rims != len(sk.Entities) || len(names) != 5*(len(sk.Entities)-holes)+3*holes {
		t.Fatalf("lost waist or vertical edge: %d rims, %v", rims, names)
	}
	return names
}

func TestSplitDraftSections(t *testing.T) {
	for _, profile := range []struct {
		name          string
		lens, clipped bool
		hole          Vec2
	}{
		{"lens", true, false, V2(.3, 1)},
		{"halfLens", true, true, V2(.15, 3.1)},
		{"arch", false, false, V2(1, 2.1)},
		{"sector", false, true, V2(3.2, 3.2)},
	} {
		t.Run(profile.name, func(t *testing.T) {
			s := lensSketch(10, 10, profile.clipped)
			if !profile.lens {
				s = convexDraftSketch(profile.clipped)
			}
			const radius = 1.05
			s.Entities = append(s.Entities, &Entity{ID: "bore", Kind: EntityCircle, Radius: radius, Pts: []Vec2{profile.hole}})
			s.Plane = AxisAlignedPlane(V3(13, -7, 31), V3(3, -2, 7))
			f := &Feature{ID: "draft", Kind: FeatExtrude, Op: "boss", SketchID: s.ID, EndCondition: "both", Both: true, Depth: 4, Depth2: 3}
			d := NewDocument()
			d.Sketches, d.Features = []*Sketch{s}, []*Feature{f}
			var prior *BuildResult
			var names map[string]TopoID
			var edges map[TopoID]bool
			for i, angles := range [][2]float64{{8, 12}, {-7, -5}, {-4, 12}, {10, 13}, {-10, -7}, {0, 8}, {0, -8}, {-8, -5}} {
				f.Draft, f.Draft2, f.Reverse, f.DraftOutward = angles[0], angles[1], i == 3 || i == 4 || i == 6, i == 7
				k, l := math.Tan(f.Draft*math.Pi/180), math.Tan(f.Draft2*math.Pi/180)
				if f.DraftOutward {
					k = math.Abs(k)
				}
				z, slopes := [2]float64{-3, 4}, [2]float64{-l, k}
				if f.Reverse {
					z, slopes = [2]float64{-4, 3}, [2]float64{k, l}
				}
				slices.Reverse(s.Entities)
				for _, e := range s.Entities {
					if e.Kind == EntityLine {
						slices.Reverse(e.Pts)
					}
					if e.Kind == EntityArc {
						e.Pts[1], e.Pts[2], e.CW = e.Pts[2], e.Pts[1], !e.CW
					}
				}
				b := d.RebuildFrom(prior)
				if err := d.CheckModel(b); err != nil || len(b.Bodies) != 1 {
					t.Fatalf("angles %v: %v issues %v", angles, err, b.Issues)
				}
				assertClosedWatertight(t, "split draft", b.Bodies[0])
				checkSplitWalls(t, s, b.Bodies[0], slopes)
				now := splitEdgeNames(t, b, s, 1)
				if len(f.ProfileNames) != 2*len(s.Entities) || prior != nil && (!maps.Equal(names, f.ProfileNames) || !maps.Equal(now, edges)) {
					t.Fatalf("angles %v changed wall/edge identities %v -> %v, %v -> %v", angles, names, f.ProfileNames, edges, now)
				}
				names, edges = maps.Clone(f.ProfileNames), now
				plan, err := d.ExactHistory(b)
				if err != nil || len(plan.Steps) != 1 {
					t.Fatal("missing split operation", err)
				}
				p := plan.Steps[0].Values
				if len(p) != 19+5*len(s.Entities) || p[0] != ruledSplitDraft || p[1] != float64(len(s.Entities)-1) || p[5] != 1 ||
					p[6] != z[1] || p[17] != -z[0] || math.Abs(p[7]-slopes[1]) > 1e-12 || math.Abs(p[18]-slopes[0]) > 1e-12 ||
					V3(p[8], p[9], p[10]) != s.Plane.Origin {
					t.Fatalf("angles %v: invalid split plan %v", angles, p)
				}
				v, c := splitReference(profile.lens, profile.clipped, profile.hole, radius, z, slopes)
				if got := math.Ldexp(p[2], int(p[4])); math.Abs(got-v) > 1e-10*v || math.Abs(b.Bodies[0].Volume()-v) > .003*v {
					t.Fatalf("angles %v: volume %g preview %g want %g", angles, got, b.Bodies[0].Volume(), v)
				}
				center := s.Plane.ToWorld(V2(c.X, c.Y)).Add(s.Plane.Normal().Scale(c.Z))
				anchor, err := extrusionAnchor(f, s, s.Plane)
				if err != nil || anchor.Dist(center) > 1e-8 {
					t.Fatalf("angles %v: anchor %v want %v err %v", angles, anchor, center, err)
				}
				prior = b
			}
			raw, err := d.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			loaded, b, err := OpenDocument(raw)
			if err != nil || loaded.Version != 54 || len(b.Issues) > 0 || !maps.Equal(names, loaded.Features[0].ProfileNames) ||
				!maps.Equal(edges, splitEdgeNames(t, b, loaded.Sketches[0], 1)) {
				t.Fatalf("lost saved split draft %v", err)
			}
		})
	}
}
