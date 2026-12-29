package main

import (
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// A picked edge endpoint is a transient input. After acceptance the
// limit must work from the persistent corner alone, including on reopen.
func TestExtrudeToNamedVertex(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("build_part", exactRebuildExample(t, "lens-draft"))
	first := s.State()
	var pick cad.EdgeRef
	for _, e := range first.Bodies[0].EdgeGroups {
		if e.CurveKind == "arc" && e.A.Z > 1 {
			pick = cad.EdgeRef{TopoID: cad.TopoID(e.TopoID), Endpoint: "end", A: e.A, B: e.B}
			break
		}
	}
	if pick.TopoID == "" {
		t.Fatal("missing arc in service view")
	}
	sk, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddRectangle(cad.V2(20, 0), cad.V2(22, 3)); err != nil {
		t.Fatal(err)
	}
	before, err := s.FinishSketch()
	if err != nil {
		t.Fatal(err)
	}
	in := FeatureInput{Kind: "extrude", SketchID: sk.Sketch.ID, Op: "boss", EndCondition: "upToVertex", TargetVertex: &pick}
	bad := in
	bad.TargetVertex = nil
	bad.TargetFaces = []cad.FaceRef{{Point: pick.B}}
	if _, err = s.AddFeature(bad); err == nil {
		t.Fatal("new coordinate-only target")
	}
	bad = in
	stale := pick
	stale.B.Z += .2
	bad.TargetVertex = &stale
	if _, err = s.AddFeature(bad); err == nil {
		t.Fatal("stale endpoint")
	}
	bad = in
	bad.Both = true
	if _, err = s.AddFeature(bad); err == nil {
		t.Fatal("conflicting termination")
	}
	bad = in
	bad.TargetFaces = []cad.FaceRef{{Point: pick.A}}
	if _, err = s.AddFeature(bad); err == nil {
		t.Fatal("two selectors")
	}
	preview, err := s.PreviewFeature(in)
	if err != nil || preview.Error != "" || len(preview.Bodies) == 0 || s.State().Revision != before.Revision {
		t.Fatal(err, preview.Error, "bad preview")
	}
	added, err := s.AddFeature(in)
	if err != nil || math.Abs(added.Volume-first.Volume-30) > 1e-6 {
		t.Fatal(err, added.Volume, first.Volume)
	}
	check := func(s *Solid, z float64) cad.TopoID {
		t.Helper()
		feature, err := s.GetFeature(added.Created)
		if err != nil || feature.TargetVertex != nil || len(feature.TargetFaces) != 1 {
			t.Fatal(err, feature)
		}
		r := feature.TargetFaces[0]
		if !strings.Contains(string(r.TopoID), "|rim") || math.Abs(r.Point.Z-z) > 1e-7 {
			t.Fatal(r)
		}
		return r.TopoID
	}
	name := check(s, 5)
	base := first.Features[0].ID
	baseInput, err := s.GetFeature(base)
	if err != nil {
		t.Fatal(err)
	}
	baseInput.Depth, baseInput.Draft = 7, -3
	if _, err = s.UpdateFeature(base, baseInput); err != nil {
		t.Fatal(err)
	}
	if check(s, 7) != name {
		t.Fatal("changed target")
	}
	s.Undo()
	check(s, 5)
	s.Redo()
	check(s, 7)
	path := filepath.Join(t.TempDir(), "vertex-limit.osd")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	s2 := newSolid()
	if _, err = s2.OpenPath(path); err != nil {
		t.Fatal(err)
	}
	if check(s2, 7) != name {
		t.Fatal("lost after reopening")
	}
}
