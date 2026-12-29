package cad

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"testing"
)

func topLensArc(t *testing.T, b *BuildResult) EdgeGroup {
	t.Helper()
	if len(b.Issues) > 0 || len(b.BodyTess) != 1 {
		t.Fatalf("lens: %v", b.Issues)
	}
	for _, e := range b.BodyTess[0].EdgeGroups {
		if e.CurveKind == "arc" && e.Center.X < -5 && e.Center.Z > 1 {
			return e
		}
	}
	t.Fatal("missing left cap arc")
	return EdgeGroup{}
}

func turnLens(s *Sketch, radius, angle float64) {
	s.Entities = lensSketch(radius, radius, false).Entities
	for _, e := range s.Entities {
		for j, p := range e.Pts {
			e.Pts[j] = p.Rotate(angle)
		}
		e.Pts[1], e.Pts[2] = e.Pts[2], e.Pts[1]
		e.CW = !e.CW
	}
	slices.Reverse(s.Entities)
}

// Independent point on the cap of two congruent conical walls with
// centres (+/-6,0). The sense is fixed by the initially selected end.
func lensFraction(startY, fraction, radius, angle float64, f *Feature) Vec3 {
	r := radius + f.Depth*math.Tan(f.Draft*math.Pi/180)
	theta := math.Copysign(math.Acos(6/r), startY) * (1 - 2*fraction)
	p := V2(-6+r*math.Cos(theta), r*math.Sin(theta)).Rotate(angle)
	return V3(p.X, p.Y, f.Depth)
}

func TestRimDatumArcLength(t *testing.T) {
	d, s, f := rimFeature(true)
	b := d.Rebuild()
	arc := topLensArc(t, b)
	start, end := b.BodyTess[0].VertexID(arc.Start), b.BodyTess[0].VertexID(arc.End)
	if start == "" || end == "" || start == end {
		t.Fatal(start, end)
	}
	fractions := []float64{0, 1, .25, .875, .5}
	var ids []string
	for _, r := range fractions {
		id, after, err := d.StageDatum(DatumInput{Kind: "edge", EdgeID: arc.ID, Fraction: &r}, b)
		if err != nil {
			t.Fatal(r, err)
		}
		ids = append(ids, id)
		b = after
	}
	check := func(d *Document, b *BuildResult, radius, angle float64) {
		t.Helper()
		if len(b.Issues) > 0 || len(b.PointErrors) > 0 {
			t.Fatal(b.Issues, b.PointErrors)
		}
		for i, id := range ids {
			p := d.RefPointByID(id)
			want := lensFraction(arc.Start.Y, fractions[i], radius, angle, d.Features[0])
			if p == nil || p.Pos.Dist(want) > 1e-7 || p.EdgeKind != "arc" || p.EdgeID != arc.ID || p.Fraction != fractions[i] {
				t.Fatalf("%s: %+v want %v", id, p, want)
			}
			if i == 0 && p.VertexID != start || i == 1 && p.VertexID != end || i > 1 && p.StartVertexID != start || (p.VertexID == "") == (p.StartVertexID == "") {
				t.Fatal(p)
			}
		}
	}
	check(d, b, 10, 0)
	const radius, angle = 11.2, 2.9
	turnLens(s, radius, angle)
	f.Depth, f.Draft = 7, -6
	b = d.RebuildFrom(b)
	check(d, b, radius, angle)
	data, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	loaded, fresh, err := OpenDocument(data)
	if err != nil || loaded.Version != 54 {
		t.Fatal(err, string(data))
	}
	check(loaded, fresh, radius, angle)
	for i, r := range []float64{.125, .875, 1, 0, .25} {
		fractions[i] = r
		_, b, err = d.StageDatum(DatumInput{ID: ids[i], Kind: "edge", EdgeID: arc.ID, Fraction: &r}, b)
		if err != nil || d.RefPointByID(ids[i]).Pos.Dist(lensFraction(arc.Start.Y, r, radius, angle, f)) > 1e-7 {
			t.Fatalf("edit[%d]: %+v %v", i, d.RefPointByID(ids[i]), err)
		}
	}
	loaded.Version = 53
	low, err := json.Marshal(loaded)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = OpenDocument(low); err == nil {
		t.Fatal("signed corner in an old format")
	}
	loaded.Version = 54
	loaded.RefPointByID(ids[2]).StartVertexID = "vertex:bad|a|b|rim0"
	corrupt, err := json.Marshal(loaded)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = OpenDocument(corrupt); err == nil {
		t.Fatal("malformed arc origin")
	}
}

func TestRimDatumRepair(t *testing.T) {
	d, _, _ := rimFeature(true)
	b := d.Rebuild()
	e := topLensArc(t, b)
	body := b.BodyTess[0]
	start, end := body.VertexID(e.Start), body.VertexID(e.End)
	r := .3
	id, b, err := d.StageDatum(DatumInput{Kind: "edge", EdgeID: e.ID, Fraction: &r}, b)
	if err != nil || d.RefPointByID(id).StartVertexID != start {
		t.Fatal(err)
	}
	const missing TopoID = "vertex:gone|left|right|rim+"
	p := d.RefPointByID(id)
	p.StartVertexID = missing
	b = d.RebuildFrom(b)
	if b.PointErrors[id] == "" {
		t.Fatal("silently reversed the arc")
	}
	targets, err := d.ReferenceTargets(id, missing, b)
	if err != nil || len(targets) != 2 {
		t.Fatal(targets, err)
	}
	for _, v := range targets {
		if v.Geometry != "vertex" || v.DisplayBodyID != body.BodyID || (v.ID != start && v.ID != end) {
			t.Fatal(v)
		}
	}
	fixed, ok, err := d.TrialReferenceRepair(id, map[string]string{string(missing): string(end)}, b)
	if err != nil || len(ok.PointErrors) > 0 || p.StartVertexID != missing {
		t.Fatal(err)
	}
	q := fixed.RefPointByID(id)
	if q.Fraction != r || q.VertexID != "" || q.StartVertexID != end || q.Pos.Dist(lensFraction(e.End.Y, r, 10, 0, d.Features[0])) > 1e-7 {
		t.Fatal(q)
	}
}

func TestRimProjectionRotation(t *testing.T) {
	for _, pl := range []Plane{PlaneXY(), {XDir: V3(1, 0, 0), YDir: V3(0, .8, .6)}} {
		d, s, f := rimFeature(true)
		b := d.Rebuild()
		arc := topLensArc(t, b)
		start, end := b.BodyTess[0].VertexID(arc.Start), b.BodyTess[0].VertexID(arc.End)
		target := &Sketch{ID: "links", Name: "投影", Plane: pl}
		d.Sketches = append(d.Sketches, target)
		picks := []EdgeRef{{TopoID: arc.ID}, {TopoID: arc.ID, Endpoint: "start"}, {TopoID: arc.ID, Endpoint: "end"}}
		ids, err := d.ProjectEntities(target, b.Bodies, picks, nil)
		if err != nil || len(ids) != 3 {
			t.Fatal(ids, err)
		}
		check := func(target *Sketch, radius, angle float64) {
			t.Helper()
			es := target.Entities
			if es[0].Projection.StartVertexID != start || es[1].Projection.VertexID != start || es[2].Projection.VertexID != end {
				t.Fatal(es[0].Projection, es[1].Projection, es[2].Projection)
			}
			pts := es[0].Polyline()
			for i, p := range []Vec2{pts[0], pts[len(pts)-1]} {
				want := pl.ToLocal(lensFraction(arc.Start.Y, float64(i), radius, angle, f))
				if p.Dist(want) > 1e-6 || es[i+1].Pts[0].Dist(want) > 1e-7 {
					t.Fatalf("projected endpoint %d: %v (%v), expected %v", i, p, es[i+1].Pts[0], want)
				}
			}
			center := pl.ToLocal(lensFraction(arc.Start.Y, .5, radius, angle, f))
			if pts[len(pts)/2].Dist(center) > .8 {
				t.Fatal("wrong arc sweep", pts[len(pts)/2], center)
			}
		}
		check(target, 10, 0)
		turnLens(s, 11, 2.96)
		f.Depth, f.Draft = 6, 7
		b = d.RebuildFrom(b)
		if len(b.Issues) > 0 || len(b.SupportErrors) > 0 {
			t.Fatal(b.Issues, b.SupportErrors)
		}
		check(target, 11, 2.96)
		raw, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		reopened, fresh, err := OpenDocument(raw)
		if err != nil || reopened.Version != 54 || len(fresh.Issues) > 0 {
			t.Fatal(err, string(raw))
		}
		check(reopened.Sketch(target.ID), 11, 2.96)
		// A late failure must not publish partially refreshed entities.
		target.Entities[2].Projection.VertexID = "vertex:lost|x|y|rim-"
		before := target.Clone()
		s.Entities = lensSketch(12, 12, false).Entities
		fresh = d.Rebuild()
		if err := target.refreshProjections(fresh.BodyTess); err == nil || !reflect.DeepEqual(before.Entities, target.Entities) {
			t.Fatal("non-atomic projection", err)
		}
	}
}

func TestRimMajorArc(t *testing.T) {
	e := EdgeGroup{CurveKind: "arc", Radius: 2, Start: V3(2, 0, 0), End: V3(0, -2, 0), Normal: V3(0, 0, 1)}
	e.Points = []Vec3{e.Start, V3(0, 2, 0), V3(-2, 0, 0), e.End}
	for range 2 {
		pt, err := pointOnRim(e, .5)
		if err != nil || pt.Dist(V3(-math.Sqrt2, math.Sqrt2, 0)) > 1e-8 {
			t.Fatal(pt, err)
		}
		e.Start, e.End = e.End, e.Start
		slices.Reverse(e.Points)
	}
	e.Points[2] = V3(0, 2, 1)
	if _, err := pointOnRim(e, .5); err == nil {
		t.Fatal("nonplanar samples")
	}
}
