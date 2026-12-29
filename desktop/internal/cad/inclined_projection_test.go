package cad

import (
	"math"
	"slices"
	"testing"
)

func TestInclinedProjectionAnalytic(t *testing.T) {
	// The second and third projections mix both axes. Reversing the plane
	// normal must preserve the entire major arc, including its traversal.
	mixed := Plane{XDir: V3(.6, .8, 0), YDir: V3(-.8, .6, .52).Unit()}
	normal := PlaneXY()
	reversed := mixed
	reversed.YDir = reversed.YDir.Scale(-1)
	circular := Plane{XDir: V3(.5, 0, math.Sqrt(.75)), YDir: V3(0, 1, 0)}
	side := Plane{XDir: V3(1, 0, 0), YDir: V3(0, 0, 1)}
	rim := &profileEllipseRim{center: V3(-4, 8, 3), u: V3(4, 0, 0), v: V3(0, 2, 0), start: 2.74}
	edge := EdgeGroup{ID: "section", CurveKind: "ellipseArc", profileEllipse: rim}
	for _, pl := range []Plane{normal, mixed, reversed, circular} {
		for _, span := range []float64{.19, -.63, 4.9, -5.4} {
			rim.sweep = span
			got, err := projectCurve(pl, edge)
			if err != nil || got.IsClosed() || (got.Kind == EntityArc) != (pl == circular) {
				t.Fatal(pl, span, got, err)
			}
			points := got.Polyline()
			if len(points) < 2 {
				t.Fatal("missing projected arc")
			}
			for i, p := range points {
				want := pl.ToLocal(rim.point(rim.start + span*float64(i)/float64(len(points)-1)))
				if p.Dist(want) > 1e-9 {
					t.Fatalf("projected t=%d: got %v want %v", i, p, want)
				}
			}
		}
	}
	if _, err := projectCurve(side, edge); err == nil {
		t.Fatal("accepted a collapsed open arc")
	}
	edge.CurveKind, rim.closed = "ellipse", true
	for pl, kind := range map[Plane]EntityKind{side: EntityLine, mixed: EntityEllipse, circular: EntityCircle} {
		got, err := projectCurve(pl, edge)
		if err != nil || got.Kind != kind {
			t.Fatal(got, err)
		}
		if kind == EntityEllipse {
			for i := range 81 {
				p := pl.ToLocal(rim.point(float64(i) / 13)).Sub(got.Pts[0]).Rotate(-got.Rotation)
				if math.Abs(math.Hypot(p.X/got.Rx, p.Y/got.Ry)-1) > 1e-10 {
					t.Fatal("projected ellipse misses section", p)
				}
			}
		}
	}
	edge.profileEllipse = nil
	if _, err := projectCurve(normal, edge); err == nil {
		t.Fatal("invented an ellipse from display metadata")
	}
}

func tiltedLensReferences() (*Document, *Sketch, *Sketch) {
	d, s, f := rimFeature(true)
	s.Entities = append(s.Entities, circle(Vec2{}, 1.4))
	f.Draft = math.Atan(.1) * 180 / math.Pi
	f.EndCondition, f.Depth = "offsetFromSurface", .7
	f.TargetFaces = []FaceRef{{TopoID: "plate:cap_bot"}}
	plate := &Sketch{ID: "source", Entities: rect(60, 40)}
	for _, e := range plate.Entities {
		for i, p := range e.Pts {
			e.Pts[i] = p.Sub(V2(30, 20))
		}
	}
	plate.Plane = Plane{Origin: V3(0, 0, 6), XDir: V3(1, 0, 0), YDir: V3(0, 1, -.2).Unit()}
	d.Sketches = []*Sketch{plate, s}
	d.Features = []*Feature{{ID: "plate", Kind: FeatExtrude, SketchID: plate.ID, Depth: 3, Op: "boss"}, f}
	return d, plate, s
}

func TestInclinedReferenceHistory(t *testing.T) {
	d, plate, profile := tiltedLensReferences()
	b := d.Rebuild()
	if len(b.Issues) != 0 || len(b.BodyTess) != 2 {
		t.Fatal(b.Issues, len(b.BodyTess))
	}
	var arc, loop EdgeGroup
	for _, e := range b.BodyTess[1].EdgeGroups {
		if e.CurveKind == "ellipseArc" && e.Center.X < 0 {
			arc = e
		}
		if e.CurveKind == "ellipse" {
			loop = e
		}
	}
	a, z := b.BodyTess[1].VertexID(arc.Start), b.BodyTess[1].VertexID(arc.End)
	if a == "" || z == "" || a == z || loop.ID == "" {
		t.Fatalf("missing inclined rims %q %q %q %q", arc.ID, loop.ID, a, z)
	}
	fraction := .37
	id, cur, err := d.StageDatum(DatumInput{Kind: "edge", EdgeID: arc.ID, Fraction: &fraction}, b)
	if err != nil {
		t.Fatal(err)
	}
	center, cur, err := d.StageDatum(DatumInput{Kind: "center", EdgeID: loop.ID}, cur)
	if err != nil {
		t.Fatal(err)
	}
	sk := &Sketch{ID: "links", Plane: Plane{XDir: V3(.6, .8, 0), YDir: V3(-.8, .6, .52).Unit()}}
	d.Sketches = append(d.Sketches, sk)
	picks := []EdgeRef{{TopoID: arc.ID, CurveKind: "line"}, {TopoID: arc.ID, Endpoint: "start"}, {TopoID: arc.ID, Endpoint: "end"}, {TopoID: loop.ID}}
	ids, err := d.ProjectEntities(sk, cur.Bodies, picks, nil)
	if err != nil || len(ids) != 4 {
		t.Fatal(err, ids)
	}
	check := func(d *Document, build *BuildResult) {
		t.Helper()
		if len(build.Issues)+len(build.SupportErrors)+len(build.PointErrors) != 0 || len(build.BodyTess) != 2 {
			t.Fatal(build.Issues, build.SupportErrors, build.PointErrors)
		}
		current, _, err := build.resolveEdge(build.BodyTess, arc.ID)
		if err != nil || current.profileEllipse == nil {
			t.Fatal("missing section", err)
		}
		bore, _, err := build.resolveEdge(build.BodyTess, loop.ID)
		if err != nil || bore.Center.Dist(d.RefPointByID(center).Pos) > 1e-7 {
			t.Fatal("lost bore centre", err)
		}
		ref := d.RefPointByID(id)
		if ref == nil || ref.EdgeKind != "ellipseArc" || ref.StartVertexID != a {
			t.Fatal("lost moving origin", ref)
		}
		r := current.profileEllipse
		from, to := current.Start, current.End
		if build.BodyTess[1].VertexID(from) != a {
			from, to = to, from
		}
		if build.BodyTess[1].VertexID(from) != a || build.BodyTess[1].VertexID(to) != z {
			t.Fatal("lost branch")
		}
		// Compare an interior point with an independent chord sum on the
		// exact conic. The parameter fraction would miss on oblique cuts.
		sum, prior, nearest, dist, at := 0., r.point(r.start), math.Inf(1), 0., 0.
		const steps = 16000
		for i := 1; i <= steps; i++ {
			p := r.point(r.start + r.sweep*float64(i)/steps)
			sum += p.Dist(prior)
			if dist = p.Dist(ref.Pos); dist < nearest {
				nearest, at = dist, sum
			}
			prior = p
		}
		if from == current.End {
			at = sum - at
		}
		if nearest > sum/steps || math.Abs(at/sum-fraction) > 1e-4 {
			t.Fatal("fraction", nearest, at/sum, fraction)
		}
		target := d.Sketch(sk.ID)
		entities := target.Entities
		if entities[0].Kind != EntityEllipse || entities[0].IsClosed() || entities[0].Projection.StartVertexID != a ||
			entities[1].Projection.VertexID != a || entities[2].Projection.VertexID != z || entities[3].Kind != EntityEllipse || !entities[3].IsClosed() {
			t.Fatal("lost projections", entities[0].Projection)
		}
		pts := entities[0].Polyline()
		for i, p := range []Vec3{from, to} {
			want := target.Plane.ToLocal(p)
			if pts[i*(len(pts)-1)].Dist(want) > 1e-6 || entities[i+1].Pts[0].Dist(want) > 1e-6 {
				t.Fatal("wrong projected origin", i, want)
			}
		}
	}
	check(d, cur)
	for _, g := range []float64{-.31, .48, .005} {
		plate.Plane.YDir = V3(0, 1, -g).Unit()
		slices.Reverse(profile.Entities)
		cur = d.RebuildFrom(cur)
		check(d, cur)
	}
	data, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	loaded, fresh, err := OpenDocument(data)
	if err != nil || loaded.Version != 54 {
		t.Fatal("reopen", err)
	}
	check(loaded, fresh)
	// StageDatum edits a private trial document, just like the service.
	if _, _, err := loaded.StageDatum(DatumInput{Kind: "edge", EdgeID: loop.ID, Fraction: &fraction}, fresh); err == nil {
		t.Fatal("invented a seam for a full ellipse")
	}
}
