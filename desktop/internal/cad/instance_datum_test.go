package cad

import (
	"math"
	"testing"
)

// A full or partial cache hit must still use the frame at the input of
// each instance, even though the referenced supports finish elsewhere.
func TestInstanceDatumCacheAndSupportEdits(t *testing.T) {
	d := NewDocument()
	base := &Sketch{ID: "base", Plane: PlaneXY(), Entities: rect(4, 4)}
	d.Sketches = []*Sketch{base}
	d.Features = []*Feature{{ID: "box", Kind: FeatExtrude, SketchID: base.ID, Op: "boss", Depth: 4}}
	pre := d.Rebuild()
	var face, edge TopoID
	for _, group := range pre.BodyTess[0].FaceGroups {
		if group.Planar && group.Normal.X > .999 {
			face = group.ID
		}
	}
	for _, group := range pre.BodyTess[0].EdgeGroups {
		if group.Start.X > 3.9 && group.Start.Y > 3.9 && math.Abs(group.Start.Z-group.End.Z) > 3.9 {
			edge = group.ID
		}
	}
	if face == "" || edge == "" {
		t.Fatal("missing datum support")
	}
	plane := &RefPlane{ID: "offset", Kind: "offset", BaseFace: &FaceRef{TopoID: face}, Offset: 6}
	axis := &RefAxis{ID: "spin", Kind: "edge", EdgeID: edge, EdgeKind: "line"}
	d.RefPlanes = []*RefPlane{plane}
	d.RefAxes = []*RefAxis{axis}
	shift := &Feature{ID: "shift", Kind: FeatMoveCopyBody, Delta: V3(30, 0, 0)}
	d.Features = append(d.Features,
		&Feature{ID: "mirror", Kind: FeatMirror, SourceFeature: "box", MirrorPlane: plane.ID},
		&Feature{ID: "pattern", Kind: FeatCircular, SourceFeature: "box", Axis: axis.ID, Count: 2, Angle: 360},
		shift,
	)
	var b *BuildResult
	check := func(width float64) {
		t.Helper()
		b = d.RebuildFrom(b)
		p, err := d.ExactHistory(b)
		if err != nil || len(p.Steps) != 4 {
			t.Fatal(err, b.Issues)
		}
		if s := p.Steps[1]; s.Kind != exactMirrorAll || math.Abs(s.Values[1]-(width+6)) > 1e-8 {
			t.Fatalf("mirror used wrong plane: %+v", s)
		}
		// A half-turn around (width,4) maps the origin to (2*width,8).
		if s := p.Steps[2]; s.Owner != "pattern" || math.Abs(s.Values[21]-2*width) > 1e-8 || math.Abs(s.Values[22]-8) > 1e-8 {
			t.Fatalf("pattern used wrong axis: %+v", s)
		}
		if math.Abs(plane.Plane.Origin.X-width-6-shift.Delta.X) > 1e-8 || math.Abs(axis.Origin.X-width-shift.Delta.X) > 1e-8 {
			t.Fatal("final reference geometry was frozen")
		}
	}
	check(4)
	check(4) // prime the cache with the final display datums
	check(4)
	if b.Stats.Reused != 4 {
		t.Fatalf("did not exercise cache: %+v", b.Stats)
	}
	shift.Delta.X = -20
	check(4)
	if b.Stats.Reused != 3 {
		t.Fatalf("lost prefix: %+v", b.Stats)
	}
	base.Entities = rect(7, 4)
	check(7)
	axis.EdgeID = "missing"
	b = d.RebuildFrom(b)
	if _, err := d.ExactHistory(b); err == nil || d.Feature("pattern").Error == "" {
		t.Fatal("used stale datum despite missing edge")
	}
	axis.EdgeID = edge
	check(7)
	plane.BaseFace.TopoID = "missing"
	b = d.RebuildFrom(b)
	if _, err := d.ExactHistory(b); err == nil || d.Feature("mirror").Error == "" {
		t.Fatal("used stale datum despite missing face")
	}
	plane.BaseFace.TopoID = face
	check(7)
}
