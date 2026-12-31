package cad

import (
	"math"
	"slices"
	"testing"
)

func crescentProjectionFixture(t *testing.T, r, h, rise float64) (*Document, *BuildResult) {
	t.Helper()
	d := crescentDocument(t, false, false)
	d.Sketches[0].Entity("right").Radius = r
	f := d.Features[0]
	f.Depth, f.Draft = h, math.Atan(rise/h)*180/math.Pi
	b := d.Rebuild()
	if len(b.BodyTess) != 1 || len(b.Issues) != 0 {
		t.Fatal(b.Issues)
	}
	return d, b
}

func TestCrescentProjectionAccuracy(t *testing.T) {
	oblique := AxisAlignedPlane(Vec3{}, V3(1, 1, 1))
	reverse := oblique
	reverse.YDir = reverse.YDir.Scale(-1)
	side := AxisAlignedPlane(Vec3{}, V3(1, 0, 0))
	for _, h := range []float64{1, 1000} {
		for _, r := range []float64{7, 10, 17} {
			for _, rise := range []float64{6.001e-6, -6.001e-6, 1e-4} {
				_, b := crescentProjectionFixture(t, r, h, rise)
				roots := 0
				for _, edge := range b.BodyTess[0].EdgeGroups {
					if !edge.profileBranch {
						continue
					}
					roots++
					arc := edge.profileEllipse
					if arc == nil || !arc.anchored {
						t.Fatal("missing signed joint", edge.ID)
					}
					for _, pl := range []Plane{PlaneXY(), side, oblique, reverse} {
						checkCrescentProjection(t, edge, pl, h, r, rise)
					}
				}
				if roots != 2 {
					t.Fatal("missing both projected joints", roots)
				}
			}
		}
	}
}

func checkCrescentProjection(t *testing.T, edge EdgeGroup, pl Plane, h, r, rise float64) {
	t.Helper()
	arc := edge.profileEllipse
	e, err := projectCurve(pl, edge)
	if err != nil || e == nil || e.Kind != EntityEllipse || e.IsClosed() {
		t.Fatal(h, r, rise, pl, edge.ID, e, err)
	}
	uv := func(p Vec3) Vec2 { return V2(p.Dot(pl.XDir), p.Dot(pl.YDir)) }
	u, v := uv(arc.u), uv(arc.v)
	if e.CW != (u.Cross(v)*arc.sweep < 0) {
		t.Fatal("wrong projected winding", edge.ID)
	}
	points := e.Polyline()
	if len(points) < 2 || !(points[0].Dist(pl.ToLocal(edge.Start)) < surfaceJoinTol) || !(points[len(points)-1].Dist(pl.ToLocal(edge.End)) < surfaceJoinTol) {
		t.Fatal("trim endpoints moved", edge.ID, pl, h, r, rise)
	}
	n := float64(len(points) - 1)
	mismatch := 0.
	for i, p := range points {
		q := pl.ToLocal(arc.pointFromStart(arc.sweep * float64(i) / n))
		mismatch = max(mismatch, p.Dist(q))
	}
	// Bound the entire finite arcs between consecutive samples.
	// Chord interpolation deviates by at most max |f''|/(8*n^2)
	// on [0,1]. The two projected conics use their own signed turns.
	turn := e.EndAngle - e.StartAngle
	if e.CW && turn > 0 {
		turn -= 2 * math.Pi
	} else if !e.CW && turn < 0 {
		turn += 2 * math.Pi
	}
	accelBound := (u.Len()+v.Len())*arc.sweep*arc.sweep + e.Rx*turn*turn
	if bound := mismatch + accelBound/(8*n*n); !(bound < surfaceJoinTol) {
		t.Fatal("finite arc error", bound, mismatch, h, r, rise, pl, edge.ID)
	}
}

func TestCrescentProjectionHistory(t *testing.T) {
	d, b := crescentProjectionFixture(t, 17, 1000, 6.001e-6)
	target := &Sketch{ID: "links", Plane: AxisAlignedPlane(Vec3{}, V3(1, 1, 1))}
	d.Sketches = append(d.Sketches, target)
	var picks []EdgeRef
	for _, edge := range b.BodyTess[0].EdgeGroups {
		if edge.profileBranch {
			picks = append(picks, EdgeRef{TopoID: edge.ID})
		}
	}
	ids, err := d.ProjectEntities(target, b.Bodies, picks, nil)
	if err != nil || len(ids) != 2 {
		t.Fatal("project signed joints", ids, err)
	}
	if err = d.RebindProjectionTo(target, b.Bodies, ids[0], EdgeRef{TopoID: picks[0].TopoID, Endpoint: "end"}); err != nil {
		t.Fatal(err)
	}
	starts := []TopoID{target.Entity(ids[0]).Projection.StartVertexID, target.Entity(ids[1]).Projection.StartVertexID}
	check := func(doc *Document, build *BuildResult) {
		t.Helper()
		if len(build.SupportErrors)+len(build.Issues) != 0 || len(build.BodyTess) != 1 {
			t.Fatal(build.SupportErrors, build.Issues)
		}
		s := doc.Sketch(target.ID)
		for i, id := range ids {
			e := s.Entity(id)
			arc, index, err := build.resolveEdge(build.BodyTess, picks[i].TopoID)
			if err != nil || e == nil || e.Projection == nil || e.Projection.EdgeID != arc.ID || starts[i] == "" || e.Projection.StartVertexID != starts[i] || e.Kind != EntityEllipse || e.IsClosed() {
				t.Fatal("lost projected joint", id, err)
			}
			mesh := build.BodyTess[index]
			a, z := arc.Start, arc.End
			if mesh.VertexID(a) != starts[i] {
				a, z = z, a
			}
			pts := e.Polyline()
			if len(pts) < 2 || mesh.VertexID(a) != starts[i] || !(pts[0].Dist(s.Plane.ToLocal(a)) < surfaceJoinTol) || !(pts[len(pts)-1].Dist(s.Plane.ToLocal(z)) < surfaceJoinTol) {
				t.Fatal("changed finite trim", e.Projection)
			}
		}
	}
	check(d, b)
	for _, r := range []float64{16.5, 7, 17} {
		slices.Reverse(d.Sketches[0].Entities)
		d.Sketches[0].Entity("right").Radius = r
		target.Plane.YDir = target.Plane.YDir.Scale(-1)
		b = d.RebuildFrom(b)
		check(d, b)
	}
	data, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	loaded, fresh, err := OpenDocument(data)
	if err != nil {
		t.Fatal(err)
	}
	check(loaded, fresh)
}

func TestCrescentProjectionRejectsUnresolvedTrims(t *testing.T) {
	plane := AxisAlignedPlane(Vec3{}, V3(1, 1, 1))
	for _, rise := range []float64{6.001e-6, 2e-7} {
		_, b := crescentProjectionFixture(t, 17, 1000, rise)
		count := 0
		for _, e := range b.BodyTess[0].EdgeGroups {
			if !e.profileBranch {
				continue
			}
			count++
			if _, err := projectCurve(AxisAlignedPlane(Vec3{}, V3(0, 1, 0)), e); err == nil {
				t.Fatal("side view collapses to line")
			}
			if rise == 2e-7 {
				if _, err := projectCurve(plane, e); err == nil {
					t.Fatal("span below the sketch arc limit")
				}
				continue
			}
			bad := *e.profileEllipse
			bad.center.X += .01
			e.profileEllipse = &bad
			if _, err := projectCurve(plane, e); err == nil {
				t.Fatal("support does not meet the anchored trim")
			}
		}
		if count != 2 {
			t.Fatal("missing rejection cases")
		}
	}
}
