package cad

import (
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
)

func rimFeature(lens bool) (*Document, *Sketch, *Feature) {
	d := NewDocument()
	s := lensSketch(10, 10, false)
	if !lens {
		s.Entities = []*Entity{
			{ID: "chord", Kind: EntityLine, Pts: []Vec2{{X: -10}, {X: 10}}},
			{ID: "arc", Kind: EntityArc, Radius: 10, Pts: []Vec2{{}, {X: 10}, {X: -10}}},
		}
	}
	f := &Feature{ID: "base", Kind: FeatExtrude, Op: "boss", SketchID: s.ID, Depth: 5}
	d.Sketches, d.Features = []*Sketch{s}, []*Feature{f}
	return d, s, f
}

func TestRimCornerIdentity(t *testing.T) {
	for _, lens := range []bool{false, true} {
		d, s, f := rimFeature(lens)
		var prior *BuildResult
		var first map[TopoID]int
		angle := 0.
		for i, draft := range []float64{0, 10, -13, 0, 8} {
			turn := []float64{0, 2.9, -1.81, 1.6, -2.7}[i]
			angle += turn
			for _, e := range s.Entities {
				for j, p := range e.Pts {
					e.Pts[j] = p.Rotate(turn)
				}
				last := len(e.Pts) - 1
				e.Pts[last], e.Pts[last-1] = e.Pts[last-1], e.Pts[last]
				if e.Kind == EntityArc {
					e.CW = !e.CW
				}
			}
			slices.Reverse(s.Entities)
			f.Draft = draft
			f.Depth = 5 + float64(i)/2
			b := d.RebuildFrom(prior)
			if len(b.Issues) > 0 || len(b.BodyTess) != 1 {
				t.Fatalf("draft=%g %v", draft, b.Issues)
			}
			ts := b.BodyTess[0]
			seen := map[TopoID]int{}
			for _, e := range ts.EdgeGroups {
				for _, p := range []Vec3{e.Start, e.End} {
					v := ts.VertexID(p)
					if len(v.SupportFaces()) != 3 || !strings.Contains(string(v), "|rim") {
						t.Errorf("lens=%v draft=%g unnamed rim %v on %s %s", lens, draft, p, e.CurveKind, e.ID)
						continue
					}
					got, live, err := b.resolveVertex(b.BodyTess, v)
					if err != nil || p.Dist(got) > vertexTol || live != v {
						t.Fatalf("lookup %v -> %v %v", v, got, err)
					}
					loc := s.Plane.ToLocal(p).Rotate(-angle)
					sign := loc.X
					if lens {
						sign = loc.Y
					}
					key := 0
					if sign > 0 {
						key++
					}
					if p.Z > 1 {
						key += 2
					}
					if prev, ok := seen[v]; ok && prev != key {
						t.Fatalf("alias %s: %d %d", v, prev, key)
					}
					seen[v] = key
				}
			}
			if len(seen) != 4 || first != nil && !maps.Equal(seen, first) {
				for _, g := range ts.FaceGroups {
					t.Log("face", g.ID, g.SurfaceKind, g.profileCap, g.profileSource, g.Radius)
				}
				t.Fatalf("lens=%v draft=%g swapped names %v -> %v", lens, draft, first, seen)
			}
			first, prior = seen, b
		}
	}
}

func TestRimVertexLineage(t *testing.T) {
	const old TopoID = "vertex:top|a|b|rim+"
	b := &BuildResult{FaceHistory: []FaceStep{{TopoHistoryDelta: TopoHistoryDelta{
		Modified: []TopoModifiedEntry{{OldTopoID: "a", NewTopoIDs: []TopoID{"z"}}},
	}}}}
	if v, err := b.liveVertex(old); err != nil || v != "vertex:top|b|z|rim-" {
		t.Fatal(v, err)
	}
	for _, bad := range []TopoID{"vertex:x|x|y|rim+", "vertex:t|z|b|rim-", "vertex:t|a|b|rim", "vertex:t|a|b|rim+|", "vertex:t|a|b|rim0", "vertex:|a|b|rim+", "vertex:t||b|rim+"} {
		if _, err := b.liveVertex(bad); err == nil || len(bad.SupportFaces()) != 0 {
			t.Fatal("malformed ID", bad)
		}
	}
	b.FaceHistory[0].Modified[0].NewTopoIDs = []TopoID{"b"}
	if _, err := b.liveVertex(old); err == nil {
		t.Fatal("collapsed walls remapped")
	}
	b.FaceHistory[0].Modified[0].NewTopoIDs = []TopoID{"wall0", "wall1"}
	b.FaceHistory[0].Modified[0].WasSplit = true
	if _, err := b.liveVertex(old); err == nil {
		t.Fatal("split walls remapped")
	}
	b.FaceHistory[0].Modified = nil
	b.FaceHistory[0].Deleted = []TopoID{"top"}
	if _, err := b.liveVertex(old); err == nil {
		t.Fatal("deleted cap rebound")
	}
}

func TestRimVertexRejectsUnsupportedJunction(t *testing.T) {
	d, _, f := rimFeature(true)
	f.Draft = 10
	body := d.Rebuild().BodyTess[0]
	var joint *EdgeGroup
	for i, e := range body.EdgeGroups {
		if e.profileBranch {
			joint = &body.EdgeGroups[i]
			break
		}
	}
	if joint == nil || body.VertexID(joint.Start) == "" {
		t.Fatal("missing signed junction")
	}
	p := joint.Start
	joint.Ambiguous = true
	if body.VertexID(p) != "" {
		t.Fatal("ambiguous joint")
	}
	joint.Ambiguous = false
	joint.profileBranch = false
	if body.VertexID(p) != "" {
		t.Fatal("uncertified branch suffix")
	}
	joint.profileBranch = true
	valid := joint.ID
	for _, suffix := range []TopoID{"@unexpected", "@j0", "@w+", "@p", "@j+@"} {
		joint.ID = valid[:len(valid)-3] + suffix
		if body.VertexID(p) != "" {
			t.Fatal("unexpected joint accepted", joint.ID)
		}
	}
	joint.ID = valid
	for i, g := range body.FaceGroups {
		if g.SurfaceKind != SurfaceCone {
			continue
		}
		q := &body.FaceGroups[i]
		q.Radius++
		if body.VertexID(p) != "" {
			t.Fatal("off-support corner")
		}
		*q = g
		q.profileSource = ""
		if body.VertexID(p) != "" {
			t.Fatal("anonymous wall")
		}
		*q = g
		q.Disconnected = true
		if body.VertexID(p) != "" {
			t.Fatal("disconnected support")
		}
		*q = g
		body.FaceGroups = append(body.FaceGroups, g)
		if body.VertexID(p) != "" {
			t.Fatal("duplicate supporting face")
		}
		break
	}
}

func TestVertexGridBoundary(t *testing.T) {
	delta := V3(.5/(1<<14), -.5/(1<<14), 0)
	ts := BoxMesh(delta, delta.Add(V3(10, 12, 3))).BuildTessellation("block")
	points := []Vec3{delta, {}, V3(math.NaN(), 0, 0), V3(1e24, 1e31, 1e19)}
	for i := -6; i <= 6; i++ {
		points = append(points, delta.Add(V3(float64(i), -float64(i), float64(i)).Scale(vertexTol/6)))
	}
	ids := ts.VertexIDs(points)
	if ids[delta] == "" {
		t.Fatal("missing base vertex")
	}
	for _, p := range points {
		id := ids[p]
		if id != ts.VertexID(p) || (id != "") != (p.Dist(delta) <= vertexTol) {
			t.Fatalf("cell boundary %v: %v", p, id)
		}
	}
}

func TestRimNamedPick(t *testing.T) {
	d, _, f := rimFeature(true)
	f.Draft = 8
	b := d.Rebuild()
	ts := b.BodyTess[0]
	for _, e := range ts.EdgeGroups {
		pick := EdgeRef{TopoID: e.ID, A: e.Start, B: e.End, Endpoint: "start"}
		got, err := b.VertexReference(pick)
		if err != nil || got.TopoID != ts.VertexID(e.Start) || got.Point.Dist(e.Start) > 1e-7 {
			t.Fatal(e.ID, got, err)
		}
		pick.Endpoint = "end"
		got, err = b.VertexReference(pick)
		if err != nil || got.TopoID != ts.VertexID(e.End) || got.Point.Dist(e.End) > 1e-7 {
			t.Fatal(e.ID, got, err)
		}
		for _, bad := range []EdgeRef{
			{TopoID: e.ID, A: e.End, B: e.Start, Endpoint: "start"},
			{TopoID: e.ID, A: e.Start, B: e.End, Endpoint: "mid"},
			{TopoID: e.ID, A: e.Start, B: e.End.Add(V3(0, .01, 0)), Endpoint: "end"},
			{A: e.Start, B: e.End, Endpoint: "start"},
		} {
			if _, err = b.VertexReference(bad); err == nil {
				t.Fatal("accepted stale or invalid selection", bad)
			}
		}
		retained := *b
		retained.Retained = true
		if _, err = retained.VertexReference(pick); err == nil {
			t.Fatal("retained view authorized a new reference")
		}
	}
}
