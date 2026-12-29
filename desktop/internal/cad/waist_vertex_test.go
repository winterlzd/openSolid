package cad

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func TestWaistCorner(t *testing.T) {
	_, chord, _ := rimFeature(false)
	for _, tc := range []struct {
		name string
		s    *Sketch
	}{
		{"lens", lensSketch(10, 10, false)},
		{"clipped", lensSketch(10, 10, true)},
		{"chord", chord},
		{"arch", convexDraftSketch(false)},
		{"sector", convexDraftSketch(true)},
		{"block", sketchOnXY(rect(12, 8)...)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, s := NewDocument(), tc.s
			s.Plane = AxisAlignedPlane(V3(8, -2, 31), V3(3, -2, 7))
			f := &Feature{ID: "draft", Kind: FeatExtrude, Op: "boss", SketchID: s.ID, EndCondition: "twoDir", Both: true, Depth: 4, Depth2: 3}
			d.Sketches, d.Features = []*Sketch{s}, []*Feature{f}
			var previous *BuildResult
			original := map[TopoID]Vec2{}
			angle := 0.
			for pass, angles := range [][2]float64{{8, 12}, {0, -8}, {-4, 12}, {9, 12}, {-7, -5}} {
				f.Draft, f.Draft2, f.Reverse = angles[0], angles[1], pass == 3
				turn := []float64{0, 2.95, -1.87, 2.24, -2.93}[pass]
				angle += turn
				slices.Reverse(s.Entities)
				for _, e := range s.Entities {
					for i, p := range e.Pts {
						e.Pts[i] = p.Rotate(turn)
					}
					n := len(e.Pts)
					e.Pts[n-1], e.Pts[n-2] = e.Pts[n-2], e.Pts[n-1]
					if e.Kind == EntityArc {
						e.CW = !e.CW
					}
				}
				b := d.RebuildFrom(previous)
				if err := d.CheckModel(b); err != nil || len(b.BodyTess) != 1 {
					t.Fatalf("pass %d: %v %v", pass, err, b.Issues)
				}
				body := b.BodyTess[0]
				var points []Vec3
				for _, edge := range body.EdgeGroups {
					for _, p := range []Vec3{edge.Start, edge.End} {
						if math.Abs(p.Sub(s.Plane.Origin).Dot(s.Plane.Normal())) < 1e-7 {
							points = append(points, p)
						}
					}
				}
				names := body.VertexIDs(points)
				seen := map[TopoID]int{}
				for _, p := range points {
					v := names[p]
					if len(v.SupportFaces()) != 4 || !strings.Contains(string(v), "|waist") || v != body.VertexID(p) {
						t.Fatalf("pass %d: unnamed neutral corner %v, got %q", pass, p, v)
					}
					q, live, err := b.resolveVertex(b.BodyTess, v)
					if err != nil || live != v || !vertexNear(p, q) {
						t.Fatal("could not replay", v, q, p, err)
					}
					loc := s.Plane.ToLocal(p).Rotate(-angle)
					if before, exists := original[v]; exists {
						if before.Dist(loc) > 1e-6 {
							t.Fatalf("changed branch %s: %v -> %v", v, before, loc)
						}
					} else if pass == 0 {
						original[v] = loc
					} else {
						t.Fatalf("pass %d: changed corner identity %s, original %v", pass, v, original)
					}
					seen[v]++
				}
				if len(seen) != len(s.Entities) {
					t.Fatalf("expected %d waist vertices, got %v", len(s.Entities), seen)
				}
				for key, count := range seen {
					if count != 4 {
						t.Fatalf("bad incidence %s: %d", key, count)
					}
				}
				previous = b
			}
		})
	}
}

func TestWaistCornerLineage(t *testing.T) {
	const name TopoID = "vertex:a|l|b|m|waist+"
	b := &BuildResult{FaceHistory: []FaceStep{{TopoHistoryDelta: TopoHistoryDelta{
		Modified: []TopoModifiedEntry{{OldTopoID: "a", NewTopoIDs: []TopoID{"z"}}, {OldTopoID: "l", NewTopoIDs: []TopoID{"n"}}},
	}}}}
	live, err := b.liveVertex(name)
	if err != nil || live != "vertex:b|m|z|n|waist-" {
		t.Fatal("failed to reorder both bands", live, err)
	}
	for _, bad := range []TopoID{"vertex:a|l|b|l|waist+", "vertex:a|l|b||waist-", "vertex:a|l|b|m|waist+|", "vertex:b|l|a|m|waist-", "vertex:a|l|b|m|rim+", "vertex:a|l|b|waist+", "vertex:a|l|b|m|waist0"} {
		if _, err := b.liveVertex(bad); err == nil || len(bad.SupportFaces()) != 0 {
			t.Fatal("invalid tuple", bad)
		}
	}
	b.FaceHistory[0].Modified[1].NewTopoIDs = []TopoID{"m"}
	if _, err := b.liveVertex(name); err == nil {
		t.Fatal("merged walls")
	}
	b.FaceHistory[0].Modified[1].NewTopoIDs = []TopoID{"n", "o"}
	b.FaceHistory[0].Modified[1].WasSplit = true
	if _, err := b.liveVertex(name); err == nil {
		t.Fatal("split wall")
	}
}

func neutralLens(t *testing.T) (*Document, *BuildResult, EdgeGroup) {
	t.Helper()
	d, _, f := rimFeature(true)
	f.Both, f.EndCondition, f.Depth2, f.Draft, f.Draft2 = true, "twoDir", 3, 8, 12
	b := d.Rebuild()
	if err := d.CheckModel(b); err != nil {
		t.Fatal(err)
	}
	body := b.BodyTess[0]
	for _, e := range body.EdgeGroups {
		if e.CurveKind == "arc" && e.Center.X < -5 && math.Abs(e.Center.Z) < vertexTol {
			if !e.IsDraftSeam(body.VertexID(e.Start), body.VertexID(e.End)) {
				t.Fatal("unmarked neutral edge", e.ID)
			}
			return d, b, e
		}
	}
	t.Fatal("missing left neutral arc")
	return nil, nil, EdgeGroup{}
}

func TestWaistCornerRejectsUnprovenWalls(t *testing.T) {
	_, b, arc := neutralLens(t)
	body := b.BodyTess[0]
	p := arc.Start
	vertex := body.VertexID(p)
	other := body.VertexID(arc.End)
	if vertex == "" || vertex == other || arc.IsDraftSeam(vertex, vertex) || arc.IsDraftSeam(other, "vertex:a|b|c") {
		t.Fatal(vertex, other)
	}
	if len(vertex.SupportFaces()) != 4 {
		t.Fatal(vertex)
	}
	for _, id := range vertex.SupportFaces() {
		for i, wall := range body.FaceGroups {
			if wall.ID != id {
				continue
			}
			q := &body.FaceGroups[i]
			for _, corrupt := range []func(*FaceGroup){
				func(g *FaceGroup) { g.profileSource = "" },
				func(g *FaceGroup) { g.profileSource += ":other" },
				func(g *FaceGroup) { g.FeatureID = "other" },
				func(g *FaceGroup) { g.Radius += .01 },
				func(g *FaceGroup) { g.Disconnected = true },
				func(g *FaceGroup) { g.profileCap = true },
			} {
				corrupt(q)
				if got := body.VertexID(p); got != "" {
					t.Fatalf("unproven wall %s accepted as %s", id, got)
				}
				*q = wall
			}
		}
	}
	for i, e := range body.EdgeGroups {
		if !vertexNear(e.Start, p) && !vertexNear(e.End, p) {
			continue
		}
		body.EdgeGroups[i].Ambiguous = true
		if got := body.VertexID(p); got != "" {
			t.Fatal("ambiguous edge", e.ID, got)
		}
		body.EdgeGroups[i] = e
	}
	body.EdgeGroups = append(body.EdgeGroups, arc)
	if got := body.VertexID(p); got != "" {
		t.Fatal("unexpected fifth incident edge", got)
	}
	body.EdgeGroups = body.EdgeGroups[:len(body.EdgeGroups)-1]
	if got := body.VertexID(p); got != vertex {
		t.Fatal("failed to recover", got)
	}
	// Retire the seam if the tapers are equal or a wall is no longer
	// traceable. There is no substitute corner on either cap.
	old := vertex.SupportFaces()
	newID := TopoID("missing")
	for _, i := range []int{0, 1, 2, 3} {
		b.FaceHistory = []FaceStep{{TopoHistoryDelta: TopoHistoryDelta{Modified: []TopoModifiedEntry{{OldTopoID: old[i], NewTopoIDs: []TopoID{newID}}}}}}
		if _, _, err := b.resolveVertex(b.BodyTess, vertex); err == nil {
			t.Fatal("accepted vanished support", i)
		}
	}
}

func TestWaistCornerReferences(t *testing.T) {
	d, b, arc := neutralLens(t)
	name := b.BodyTess[0].VertexID(arc.Start)
	mark, b, err := d.StageDatum(DatumInput{Kind: "vertex", Refs: []string{string(name)}}, b)
	if err != nil {
		t.Fatal(err)
	}
	r := .25
	quarter, b, err := d.StageDatum(DatumInput{Kind: "edge", EdgeID: arc.ID, Fraction: &r}, b)
	if err != nil {
		t.Fatal(err)
	}
	target := &Sketch{ID: "neutral", Name: "neutral", Plane: PlaneXY()}
	d.Sketches = append(d.Sketches, target)
	ids, err := d.ProjectEntities(target, b.Bodies, []EdgeRef{{TopoID: arc.ID}, {TopoID: arc.ID, Endpoint: "start"}}, nil)
	if err != nil || len(ids) != 2 {
		t.Fatal(ids, err)
	}
	check := func(radius, angle float64) {
		t.Helper()
		if err := d.CheckModel(b); err != nil || len(b.PointErrors) > 0 || len(b.SupportErrors) > 0 {
			t.Fatal(err, b.Issues, b.PointErrors, b.SupportErrors)
		}
		a := d.RefPointByID(mark)
		q := d.RefPointByID(quarter)
		// At the neutral section the radius is independent of both angles.
		v := lensFraction(arc.Start.Y, 0, radius, angle, &Feature{})
		u := lensFraction(arc.Start.Y, r, radius, angle, &Feature{})
		if a.VertexID != name || q.StartVertexID != name || a.Pos.Dist(v) > 1e-7 || q.Pos.Dist(u) > 1e-7 {
			t.Fatal(a, q, v, u)
		}
		links := d.Sketch("neutral")
		line, point := links.Entity(ids[0]), links.Entity(ids[1])
		xy := links.Plane.ToLocal(v)
		if line.Projection.StartVertexID != name || point.Projection.VertexID != name ||
			line.Polyline()[0].Dist(xy) > 1e-7 || point.Pts[0].Dist(xy) > 1e-7 {
			t.Fatal("projection drift", line, point, xy)
		}
	}
	check(10, 0)
	turnLens(d.Sketches[0], 11.2, 2.93)
	d.Features[0].Draft = -4
	b = d.RebuildFrom(b)
	check(11.2, 2.93)
	raw, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	d, b, err = OpenDocument(raw)
	if err != nil || d.Version != 54 {
		t.Fatal(err)
	}
	check(11.2, 2.93)
	d.Features[0].Draft2 = 0
	b = d.RebuildFrom(b)
	if b.PointErrors[mark] == "" || b.PointErrors[quarter] == "" || b.SupportErrors["neutral"] == "" {
		t.Fatal("retired seam remapped", b.PointErrors, b.SupportErrors)
	}
	d.Features[0].Draft2 = 12
	b = d.RebuildFrom(b)
	check(11.2, 2.93)
}
