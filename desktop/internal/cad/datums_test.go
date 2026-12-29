package cad

import (
	"math"
	"strings"
	"testing"
)

func TestLegacyRefPointsAndUnresolvedFrames(t *testing.T) {
	d, err := UnmarshalDocument([]byte(`{"version":3,"refPoints":[{"id":"pt1","name":"固定点","pos":{"x":5,"y":-7,"z":49}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	res := d.RebuildFrom(nil)
	id, res, err := d.StageDatum(DatumInput{Kind: "frame", OriginID: "pt1"}, res)
	if err != nil {
		t.Fatal(err)
	}
	f, err := d.ResolveFrame(res, id)
	if err != nil || f.Origin != V3(5, -7, 49) || f.XDir != V3(1, 0, 0) {
		t.Fatal(f, err)
	}
	sk := &Sketch{ID: "s", Name: "on fixture", Plane: f, SupportRef: &SupportRef{Kind: "refFrame", ID: id}}
	d.Sketches = []*Sketch{sk}
	d.RefPoints = nil
	bad := d.RebuildFrom(res)
	if bad.SupportErrors["s"] == "" || bad.FrameErrors[id] == "" || sk.Plane != f {
		t.Fatal(bad.Warnings, sk.Plane)
	}
	if _, err := d.ResolveFrame(bad, id); err == nil {
		t.Fatal("stale frame used")
	}
	d.RefPoints = []*RefPoint{{ID: id}}
	raw, _ := d.Marshal()
	if _, err := UnmarshalDocument(raw); err == nil || !strings.Contains(err.Error(), "唯一") {
		t.Fatal("accepted duplicate", err)
	}
}

func TestDatumEdgeChangeAndOrder(t *testing.T) {
	d := cacheFixture()
	d.Features = d.Features[:1]
	d.Sketches = d.Sketches[:1]
	b := d.RebuildFrom(nil)
	var edge EdgeGroup
	for _, e := range b.BodyTess[0].EdgeGroups {
		if e.CurveKind == "line" && math.Abs(e.Start.Z-12) < 1e-6 && math.Abs(e.End.Z-12) < 1e-6 {
			edge = e
			break
		}
	}
	r := .25
	id, b, err := d.StageDatum(DatumInput{Kind: "edge", EdgeID: edge.ID, Fraction: &r}, b)
	if err != nil {
		t.Fatal(err)
	}
	p := d.RefPointByID(id)
	want := edge.Start.Add(edge.End.Sub(edge.Start).Scale(r))
	if p.Pos.Dist(want) > 1e-8 {
		t.Fatal(p)
	}
	e := edge
	e.Start, e.End = e.End, e.Start
	// Reversing the authoring edge retains its two neighboring supports.
	set := topologySet(copyDisplay(b.BodyTess))
	for i := range set[0].EdgeGroups {
		if set[0].EdgeGroups[i].ID == edge.ID {
			set[0].EdgeGroups[i] = e
		}
	}
	if p.StartVertexID == "" {
		t.Fatal("no stable starting corner")
	}
	if err = p.sample(set); err != nil || p.Pos.Dist(want) > 1e-8 {
		t.Fatal("reversed edge changed end", err, p)
	}
	if err = p.sample(topologySet{{EdgeGroups: []EdgeGroup{e}}}); err == nil {
		t.Fatal("silently dropped a named endpoint")
	}
	e.CurveKind = "arc"
	set[0].EdgeGroups = []EdgeGroup{e}
	if err = p.sample(set); err == nil {
		t.Fatal("accepted changed curve")
	}
	e = edge
	e.ID += "split"
	set[0].EdgeGroups = []EdgeGroup{edge, e}
	if err = p.sample(set); err == nil {
		t.Fatal("split edge attached")
	}
	d.Features[0].Suppressed = true
	b = d.RebuildFrom(b)
	if b.PointErrors[p.ID] == "" {
		t.Fatal("suppressed edge used")
	}
	d.Features[0].Suppressed = false
	d.Features[0].Depth = 17
	b = d.RebuildFrom(b)
	if len(b.PointErrors) != 0 || math.Abs(p.Pos.Z-17) > 1e-8 {
		t.Fatal("reattach", p, b.Warnings)
	}
}

func TestSkewFrameOutputUsesRigidTransform(t *testing.T) {
	frame, err := DatumFrame(V3(10, 25, -2), V3(3, 4, 1), V3(-4, 1, 7), true, false)
	if err != nil {
		t.Fatal(err)
	}
	m := WorldToFrame(frame)
	for _, p := range []Vec3{{}, frame.Origin, {4, 5, 6}, {13, 83, -44}} {
		if m.Transform(p).Dist(PointInFrame(frame, p)) > 1e-9 {
			t.Fatal("inconsistent transforms")
		}
	}
	d := cacheFixture()
	b := d.Rebuild()
	local := BodiesInFrame(b.Bodies, frame)
	if math.Abs(local[0].Volume()-b.Bodies[0].Volume()) > 1e-7 {
		t.Fatal("changed model volume")
	}
}
