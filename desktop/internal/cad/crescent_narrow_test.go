package cad

import (
	"math"
	"sort"
	"strings"
	"testing"
)

func narrowCrescent(distance, k float64) *Document {
	h := math.Sqrt(100 - distance*distance/4)
	a, b := V2(0, h), V2(0, -h)
	s := &Sketch{ID: "narrow", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "outer", Kind: EntityArc, Pts: []Vec2{V2(-distance/2, 0), a, b}, Radius: 10},
		{ID: "notch", Kind: EntityArc, Pts: []Vec2{V2(distance/2, 0), b, a}, Radius: 10, CW: true},
	}}
	f := &Feature{ID: "blade", Kind: FeatExtrude, Op: "boss", SketchID: s.ID, Depth: 1, Draft: math.Atan(k) * 180 / math.Pi}
	d := NewDocument()
	d.Sketches = []*Sketch{s}
	d.Features = []*Feature{f}
	return d
}

// Check the orientation of every facet, then intersect the two triangulated
// side strips, excluding shared seam endpoints. Sweep by minimum z to prune
// disjoint triangles before the bidirectional segment intersection tests.
func checkCrescentStrips(t *testing.T, m *Mesh) {
	t.Helper()
	type triangle struct {
		p        [3]Vec3
		min, max Vec3
		notch    bool
	}
	var strip []triangle
	for i, tr := range m.Tris {
		s := m.Faces[m.FaceIDs[i]]
		p, q, r := m.Verts[tr[0]], m.Verts[tr[1]], m.Verts[tr[2]]
		n := q.Sub(p).Cross(r.Sub(p))
		if s.profileCap {
			if !(n.Dot(s.Normal) > 0) {
				t.Fatalf("reversed cap triangle %d", i)
			}
			continue
		}
		if s.Kind != SurfaceCone || s.Origin.X == 0 {
			t.Fatal("missing tapered side")
		}
		notch := s.Origin.X > 0
		u := p.Sub(s.Origin)
		radial := u.Sub(s.Normal.Scale(u.Dot(s.Normal))).Unit()
		normal := radial.Add(s.Normal.Scale(math.Tan(s.HalfAngle)))
		if notch {
			normal = normal.Scale(-1)
		}
		if !(n.Dot(normal) > 0) {
			t.Fatalf("reversed side triangle %d", i)
		}
		strip = append(strip, triangle{
			p:     [3]Vec3{p, q, r},
			min:   V3(min(p.X, q.X, r.X), min(p.Y, q.Y, r.Y), min(p.Z, q.Z, r.Z)),
			max:   V3(max(p.X, q.X, r.X), max(p.Y, q.Y, r.Y), max(p.Z, q.Z, r.Z)),
			notch: notch,
		})
	}
	sort.Slice(strip, func(i, j int) bool { return strip[i].min.Z < strip[j].min.Z })
	cross := func(a, b [3]Vec3) bool {
		for i, p := range a {
			d := a[(i+1)%3].Sub(p)
			if u, ok := rayTriangleIntersect(p, d, b[0], b[1], b[2]); ok && u < 1-1e-6 {
				return true
			}
		}
		return false
	}
	for i := range strip {
		a := &strip[i]
		for j := i + 1; j < len(strip); j++ {
			b := &strip[j]
			if b.min.Z > a.max.Z {
				break
			}
			if a.notch == b.notch || a.min.X > b.max.X || b.min.X > a.max.X || a.min.Y > b.max.Y || b.min.Y > a.max.Y {
				continue
			}
			if cross(a.p, b.p) || cross(b.p, a.p) {
				t.Fatalf("crossing side triangles %v and %v", a.p, b.p)
			}
		}
	}
}

func TestCrescentNarrowPreview(t *testing.T) {
	for _, tc := range []struct {
		name              string
		dist, k           float64
		inclined, reverse bool
	}{
		{"thin", .011, -.0011, false, false},
		{"expand", .02, .002, false, false},
		{"reverse", .02, .002, false, true},
		{"inclined", .02, -.002, true, false},
		{"tiltedReverse", .02, .002, true, true},
		{"tiltedExpansion", .02, .002, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := narrowCrescent(tc.dist, tc.k)
			s, f := d.Sketches[0], d.Features[0]
			f.Reverse = tc.reverse
			if tc.inclined {
				sign := 1.
				if tc.reverse {
					sign = -1
				}
				f.Depth, f.EndCondition = 0, "upToSurface"
				f.TargetFaces = []FaceRef{{SurfaceKind: SurfacePlane, Point: V3(0, 0, sign), Normal: V3(0, .002, sign)}}
			}
			p, err := exactSweep(f, s)
			if err != nil {
				t.Fatal(err)
			}
			v := math.Ldexp(p.Values[2], int(p.Values[4]))
			m, err := d.featureMesh(f, &BuildResult{Bodies: []*Mesh{BoxMesh(V3(-20, -18, 11), V3(20, 18, 13))}})
			if err != nil {
				t.Fatal(err)
			}
			assertClosedWatertight(t, "narrow crescent", m)
			checkCrescentStrips(t, m)
			if rel := math.Abs(m.Volume()/v - 1); !(rel < .001) {
				t.Errorf("preview %.12g vs %.12g, rel %.4g", m.Volume(), v, rel)
			}
		})
	}
	d := narrowCrescent(.001, .0001)
	if _, err := exactSweep(d.Features[0], d.Sketches[0]); err == nil || !strings.Contains(err.Error(), "交角") {
		t.Fatalf("unresolved roots %v", err)
	}
}
