package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func datumCommit(t *testing.T, s *Solid, in cad.DatumInput) DatumView {
	t.Helper()
	state := s.State()
	var preview DatumView
	unchangedSketch(t, s, func() {
		var err error
		preview, err = s.PreviewDatum(in, state.DocID, state.Revision)
		if err != nil {
			t.Fatal(err)
		}
	})
	snap, err := s.ApplyDatum(in, state.DocID, state.Revision)
	if err != nil || snap.Created == "" || snap.Created != preview.ID {
		t.Fatal("datum creation", snap.Created, preview.ID, err)
	}
	for _, v := range snap.Datums {
		if v.ID == snap.Created && v.Error == "" && v.Pos == preview.Pos && v.XDir == preview.XDir {
			return v
		}
	}
	t.Fatal("preview differs from committed result")
	return DatumView{}
}

func fixtureDatums(t *testing.T, s *Solid) (string, string) {
	t.Helper()
	var line, center cad.TopoID
	for _, e := range s.ws.activeTab().partBuild.BodyTess[0].EdgeGroups {
		if e.CurveKind == "line" && math.Abs(e.Start.Z-12) < 1e-6 && math.Abs(e.End.Z-12) < 1e-6 && math.Abs(e.Start.Y+30) < 1e-6 && math.Abs(e.End.Y+30) < 1e-6 {
			line = e.ID
		}
		if e.CurveKind == "circle" && math.Abs(e.Center.Z-12) < 1e-6 {
			center = e.ID
		}
	}
	if line == "" || center == "" {
		t.Fatal("missing upper edges", line, center)
	}
	mid := datumCommit(t, s, cad.DatumInput{Kind: "edge", EdgeID: line, Name: "装夹边中点"})
	pilot := datumCommit(t, s, cad.DatumInput{Kind: "center", EdgeID: center, Name: "定位孔中心"})
	if mid.Pos.Dist(cad.V3(0, -30, 12)) > 1e-6 || pilot.Pos.Dist(cad.V3(0, 0, 12)) > 1e-6 {
		t.Fatal(mid, pilot)
	}
	local := datumCommit(t, s, cad.DatumInput{Kind: "frame", OriginID: mid.ID, XRef: pilot.ID, YRef: "X", FlipY: true, Name: "装夹坐标系"})
	if local.Pos != mid.Pos || local.XDir.Dist(cad.V3(0, 1, 0)) > 1e-8 || local.YDir.Dist(cad.V3(-1, 0, 0)) > 1e-8 {
		t.Fatal(local)
	}
	return mid.ID, local.ID
}

func fixtureNotch(t *testing.T, s *Solid, id string) string {
	t.Helper()
	sk, err := s.BeginSketch(id)
	if err != nil || sk.Sketch.SupportRef.Kind != "refFrame" || sk.Sketch.Plane.Origin.Dist(cad.V3(0, -30, 12)) > 1e-6 {
		t.Fatal(err)
	}
	if _, err = s.AddRectangle(cad.V2(-3, -8), cad.V2(6, 4)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	f, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: sk.Sketch.ID, Op: "cut", Reverse: true, Depth: 4})
	if err != nil {
		t.Fatal(err)
	}
	return f.Created
}

func TestFrameDrivenCutRebuildAndHistory(t *testing.T) {
	s := newSolid()
	sk, base := buildPlateInActivePart(t, s, 12)
	origin, frame := fixtureDatums(t, s)
	vol := s.State().Volume
	cut := fixtureNotch(t, s, frame)
	state := s.RebuildChanged()
	if cut == "" || state.Rebuild.Reused != 2 || len(state.Warnings) > 0 || math.Abs(state.Volume-(vol-6*12*4)) > 1e-3 {
		t.Fatal(cut, state.Rebuild, state.Volume, vol, state.Warnings)
	}
	h, err := s.HistoryImpact(origin)
	if err != nil || len(h.Dependents) != 3 || h.Dependents[0].ID != frame {
		t.Fatal(h, err)
	}
	unchangedSketch(t, s, func() {
		for _, c := range []cad.HistoryChange{{Action: "delete", ID: origin}, {Action: "reorder", ID: cut, BeforeID: base}} {
			if _, err := s.ChangeHistory(c, state.DocID, state.Revision); err == nil {
				t.Fatal(c)
			}
		}
		f := state.Datums[2].Input
		f.YRef = f.XRef
		if _, err := s.ApplyDatum(f, state.DocID, state.Revision); err == nil {
			t.Fatal("collinear directions")
		}
		if _, err := s.ApplyDatum(state.Datums[0].Input, state.DocID, state.Revision-1); err == nil {
			t.Fatal("stale edit")
		}
		bad := 1.1
		p := state.Datums[0].Input
		p.Fraction = &bad
		if _, err := s.PreviewDatum(p, state.DocID, state.Revision); err == nil {
			t.Fatal("invalid fraction")
		}
	})
	edited, err := s.UpdateFeature(base, FeatureInput{Kind: "extrude", SketchID: sk, Op: "boss", Depth: 19})
	if err != nil || edited.Datums[2].Pos.Z != 19 || edited.Sketches[1].Plane.Origin.Z != 19 || len(edited.Warnings) > 0 {
		t.Fatal("stale datum", err, edited.Warnings)
	}
	if math.Abs(edited.Volume-(vol*19/12-288)) > 1e-3 {
		t.Fatal(edited.Volume)
	}
	if s.Undo().Datums[2].Pos.Z != 12 || s.Redo().Datums[2].Pos.Z != 19 {
		t.Fatal("depth undo")
	}
	if !s.SetVisible("refPoint", origin, false).Datums[0].Hidden || s.Undo().Datums[0].Hidden || !s.Redo().Datums[0].Hidden {
		t.Fatal("visibility")
	}
	file := filepath.Join(t.TempDir(), "fixture.osd")
	if err := s.SavePath(file); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := cad.UnmarshalDocument(data)
	if err != nil || stored.Version != 54 || stored.RefPointByID(origin).StartVertexID == "" {
		t.Fatal("expected a named origin", err)
	}
	// Files written before named origins save this fixture as v11.
	// The midpoint already has a direction. Opening and saving it must not
	// add a dependency on an endpoint or change the frame or file version.
	savedPoint := stored.RefPointByID(origin)
	if savedPoint.Forward == nil || savedPoint.StartVertexID != edited.Datums[0].StartVertexID {
		t.Fatal("missing saved edge direction", savedPoint)
	}
	savedPoint.StartVertexID = ""
	legacy, err := stored.Marshal()
	if err != nil || !bytes.Contains(legacy, []byte("\"version\": 11")) {
		t.Fatal("legacy file version", err)
	}
	reopened, rebuilt, err := cad.OpenDocument(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if len(rebuilt.Warnings) != 0 || math.Abs(rebuilt.Volume-edited.Volume) > 1e-5 {
		t.Fatal("legacy notch", rebuilt.Warnings, rebuilt.Volume, edited.Volume)
	}
	mid := reopened.RefPointByID(origin)
	if mid == nil || mid.StartVertexID != "" || mid.Fraction != .5 || mid.Pos.Dist(savedPoint.Pos) > 1e-8 ||
		mid.Forward == nil || mid.Forward.Dist(*savedPoint.Forward) > 1e-8 || !mid.Hidden {
		t.Fatal("legacy midpoint", mid, savedPoint)
	}
	local := reopened.RefFrameByID(frame)
	if local == nil || local.OriginID != origin || local.Plane.Origin.Dist(mid.Pos) > 1e-8 ||
		local.Plane.XDir.Dist(edited.Datums[2].XDir) > 1e-8 || local.Plane.YDir.Dist(edited.Datums[2].YDir) > 1e-8 {
		t.Fatal("legacy frame", local)
	}
	resaved, err := reopened.Marshal()
	if err != nil || !bytes.Contains(resaved, []byte(`"version": 11`)) {
		t.Fatal("legacy save changed the file version", err)
	}
	s = newSolid()
	z, err := s.OpenPath(file)
	if err != nil || len(z.Datums) != 3 || !z.Datums[0].Hidden || z.Datums[2].ID != frame ||
		z.Datums[0].StartVertexID != edited.Datums[0].StartVertexID || math.Abs(z.Volume-edited.Volume) > 1e-5 || len(z.Warnings) > 0 {
		t.Fatal("reopen", err, z.Warnings, z.Datums)
	}
	z, err = s.ChangeHistory(cad.HistoryChange{Action: "delete", ID: origin, Cascade: true}, z.DocID, z.Revision)
	if err != nil || len(z.Datums) != 1 || len(z.Features) != 1 || len(z.Sketches) != 1 || len(s.Undo().Datums) != 3 {
		t.Fatal(err)
	}
}

func TestDatumIntersectionsAndStaleReferences(t *testing.T) {
	s := newSolid()
	plane, err := s.AddRefPlane(RefPlaneInput{Base: "Front", Kind: "offset", Offset: 14})
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.AddRefAxis(RefAxisInput{Kind: "twoPoint", A: cad.V3(3, 5, 4), B: cad.V3(3, 5, 9)})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.AddRefAxis(RefAxisInput{Kind: "twoPoint", A: cad.V3(0, 5, 14), B: cad.V3(20, 5, 14)})
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []cad.DatumInput{
		{Kind: "xyz", Pos: cad.V3(3, 5, 14)},
		{Kind: "axisPlane", Refs: []string{a.Created, plane.Created}},
		{Kind: "axes", Refs: []string{a.Created, b.Created}},
		{Kind: "planes", Refs: []string{"Right", "Top", plane.Created}},
	} {
		got := datumCommit(t, s, in)
		want := cad.V3(3, 5, 14)
		if in.Kind == "planes" {
			want = cad.V3(0, 0, 14)
		}
		if got.Pos.Dist(want) > 1e-8 {
			t.Fatalf("got %+v", got)
		}
	}
	csys := datumCommit(t, s, cad.DatumInput{Kind: "frame", OriginID: s.State().Datums[1].ID, XRef: b.Created, YRef: a.Created})
	if csys.YDir != cad.V3(0, 0, 1) {
		t.Fatal(csys)
	}
	unchangedSketch(t, s, func() {
		for _, in := range []cad.DatumInput{{Kind: "axes", Refs: []string{a.Created, "X"}}, {Kind: "planes", Refs: []string{"Front", "Top", plane.Created}}, {Kind: "frame", OriginID: "bad"}, {Kind: "axisPlane", Refs: []string{"X", "Front"}}} {
			if _, err := s.ApplyDatum(in, "", 0); err == nil {
				t.Fatalf("accepted %+v", in)
			}
		}
	})
	tab := s.ws.activeTab()
	tab.partDoc.RefAxes = tab.partDoc.RefAxes[1:]
	res := s.RebuildAll()
	if res.Datums[1].Error == "" || res.Datums[4].Error == "" {
		t.Fatal("missing parent not reported")
	}
	if _, err := s.BeginSketch(csys.ID); err == nil {
		t.Fatal("sketch used stale frame")
	}
	if _, err := s.MeasureInFrame([]MeasureRef{{Kind: "point"}}, csys.ID); err == nil {
		t.Fatal("stale measure")
	}
	if _, err := s.Measure([]MeasureRef{{Kind: "refPoint", ID: csys.Input.OriginID}}); err == nil {
		t.Fatal("stale reference point")
	}
}

func TestFrameMeasurementAndExport(t *testing.T) {
	s := newSolid()
	buildPlateInActivePart(t, s, 12)
	_, id := fixtureDatums(t, s)
	r, err := s.MeasureInFrame([]MeasureRef{{Kind: "refPoint", ID: s.State().Datums[1].ID}}, id)
	if err != nil || r.Center.Dist(cad.V3(30, 0, 0)) > 1e-6 {
		t.Fatal(r, err)
	}
	m := s.MassPropertiesInFrame(7800, id)
	world := s.MassProperties(7800)
	if m.CenterOfMass.Dist(cad.V3(30, 0, -6)) > 1e-5 || math.Abs(m.Volume-world.Volume) > 1e-6 || math.Abs(m.InertiaCOM.Ixx-world.InertiaCOM.Iyy) > 1e-6 {
		t.Fatal(m, world)
	}
	if m.BoundsMin.Dist(cad.V3(0, -40, -12)) > 1e-6 || m.BoundsMax.Dist(cad.V3(60, 40, 0)) > 1e-6 {
		t.Fatal(m)
	}
	dst := filepath.Join(t.TempDir(), "test.obj")
	if err := s.exportPathTo("obj", dst, exportTarget{frameID: id}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(dst)
	if len(data) == 0 {
		t.Fatal("mesh output missing")
	}
	for _, target := range []exportTarget{{frameID: "bad"}, {frameID: id, id: "other-tab"}} {
		if err := s.exportPathTo("obj", dst, target); err == nil {
			t.Fatal("missing frame or changed document silently ignored")
		}
		if next, _ := os.ReadFile(dst); !slices.Equal(next, data) {
			t.Fatal("overwrote good export")
		}
	}
	fixtureNotch(t, s, id)
	m = s.MassPropertiesInFrame(7800, id)
	requireOCCT(t)
	for _, format := range []string{"step-exact", "iges"} {
		dst := filepath.Join(t.TempDir(), "装夹."+strings.TrimSuffix(format, "-exact"))
		report, err := s.exportExactTo(format, dst, exportTarget{frameID: id})
		if err != nil {
			t.Fatal(err)
		}
		want := (80*60-100*math.Pi)*12 - 288
		checkExactVolume(t, *report.Readback, want)
		other := newSolid()
		snap, err := other.OpenPath(dst)
		if err != nil {
			t.Fatal(err)
		}
		checkExactVolume(t, snap.Imported.Metrics, want)
		q := other.MassProperties(7800)
		if q.BoundsMin.Dist(m.BoundsMin) > 1e-3 || q.BoundsMax.Dist(m.BoundsMax) > 1e-3 || q.CenterOfMass.Dist(m.CenterOfMass) > 0.01 {
			t.Fatalf("%s output location mismatch %+v / %+v", format, m, q)
		}
	}
	if s.MassProperties(7800).BoundsMax.Dist(world.BoundsMax) > 1e-8 {
		t.Fatal("export changed source")
	}
}

func TestTopologicalMeasurementHandlesCirclesNotChords(t *testing.T) {
	s := newSolid()
	buildPlateInActivePart(t, s, 12)
	mid, frame := fixtureDatums(t, s)
	circle := s.State().Datums[1].Input.EdgeID
	rim := MeasureRef{Kind: "edge", Edge: cad.EdgeRef{TopoID: circle}}
	edge, err := s.MeasureInFrame([]MeasureRef{rim}, frame)
	if err != nil || edge.Kind != "arc" || edge.Center.Dist(cad.V3(30, 0, 0)) > 1e-6 || math.Abs(edge.Radius-10) > 1e-6 || math.Abs(edge.Length-20*math.Pi) > 1e-5 {
		t.Fatal(edge, err)
	}
	p := MeasureRef{Kind: "refPoint", ID: mid}
	for _, pair := range [][]MeasureRef{{p, rim}, {rim, p}} {
		out, err := s.MeasureInFrame(pair, frame)
		if err != nil || math.Abs(out.Distance-20) > 1e-6 || math.Abs(out.Dx-20) > 1e-6 || len(out.Closest) != 2 || math.Abs(out.Closest[0].Dist(out.Closest[1])-20) > 1e-6 {
			t.Fatal(out, err)
		}
		i := 0
		if pair[0].Kind == "edge" {
			i = 1
		}
		if out.Closest[i].Len() > 1e-6 || out.Closest[1-i].Dist(cad.V3(20, 0, 0)) > 1e-6 {
			t.Fatal("witness order", out.Closest)
		}
	}
	top := MeasureRef{Kind: "plane", Point: cad.V3(0, 0, 33), Normal: cad.V3(0, 0, 1)}
	bottom := MeasureRef{Kind: "plane", Normal: cad.V3(0, 0, 1)}
	line := MeasureRef{Kind: "edge", Edge: cad.EdgeRef{A: cad.V3(2, 3, -5), B: cad.V3(2, 3, 10)}}
	for _, tc := range []struct {
		a, b MeasureRef
		want float64
	}{
		{top, bottom, 33}, {line, top, 23}, {bottom, line, 0}, {rim, bottom, 12}, {line, rim, math.Hypot(2, 10-math.Sqrt(13))},
	} {
		got, err := s.Measure([]MeasureRef{tc.a, tc.b})
		if err != nil || math.Abs(got.Distance-tc.want) > 1e-6 || len(got.Closest) != 2 || math.Abs(got.Closest[0].Dist(got.Closest[1])-tc.want) > 1e-6 {
			t.Fatal(tc, got, err)
		}
	}
	oblique := MeasureRef{Kind: "plane", Point: cad.V3(0, 0, 1), Normal: cad.V3(0, 0.01, 1)}
	if got, err := s.Measure([]MeasureRef{top, oblique}); err != nil || got.Kind != "face-angle" || got.Angle < 0.5 || len(got.Closest) != 0 {
		t.Fatal(got, err)
	}
	if _, err := s.Measure([]MeasureRef{{Kind: "edge", Edge: cad.EdgeRef{TopoID: "removed", B: cad.V3(1, 2, 3)}}}); err == nil {
		t.Fatal("missing edge silently measured old endpoints")
	}
	for _, fg := range s.ws.activeTab().partBuild.BodyTess[0].FaceGroups {
		if fg.Planar {
			continue
		}
		face := MeasureRef{Kind: "face", Face: cad.FaceRef{TopoID: fg.ID}}
		want, basis := fg.Area, "mesh"
		if fg.BRepArea > 0 {
			want, basis = 2*math.Pi*10*12, "occt"
		}
		if got, err := s.Measure([]MeasureRef{face}); err != nil || got.AreaBasis != basis || math.Abs(got.Area-want) > 1e-6 || got.Area == 0 {
			t.Fatal("area", err, got)
		}
		if _, err := s.Measure([]MeasureRef{face, p}); err == nil {
			t.Fatal("used cylinder as supporting plane")
		}
	}
}

func TestNamedVertexPickPreviewAndEdit(t *testing.T) {
	s := newSolid()
	sk, base := buildPlateInActivePart(t, s, 12)
	ts := s.ws.activeTab().partBuild.BodyTess[0]
	var pick cad.EdgeRef
	for _, e := range ts.EdgeGroups {
		if e.CurveKind == "line" && math.Abs(e.Start.Z-12) < 1e-7 && math.Abs(e.End.Z-12) < 1e-7 {
			pick = cad.EdgeRef{TopoID: e.ID, A: e.Start, B: e.End, Endpoint: "end"}
			break
		}
	}
	id := ts.VertexID(pick.B)
	if id == "" {
		t.Fatal("missing plate corner")
	}
	in := cad.DatumInput{Kind: "vertex", TargetVertex: &pick}
	point := datumCommit(t, s, in)
	if point.VertexID != id || point.Input.Kind != "edge" || point.Input.TargetVertex != nil || point.Pos.Dist(pick.B) > 1e-8 {
		t.Fatalf("raw pick or incorrect binding %+v", point)
	}
	state, err := s.UpdateFeature(base, FeatureInput{Kind: "extrude", SketchID: sk, Op: "boss", Depth: 19})
	if err != nil || state.Datums[0].VertexID != id || math.Abs(state.Datums[0].Pos.Z-19) > 1e-8 {
		t.Fatal("lost named corner", err, state.Datums)
	}
	measured, err := s.Measure([]MeasureRef{{Kind: "vertex", ID: string(id)}})
	if err != nil || measured.Basis != "topology" || measured.Center.Dist(state.Datums[0].Pos) > 1e-9 {
		t.Fatal(measured, err)
	}
	// Reuse the live doc revision with the old pick. The two endpoints
	// themselves must still match, even with the same authoring edge ID.
	unchangedSketch(t, s, func() {
		for _, bad := range []cad.DatumInput{in, {Kind: "xyz", TargetVertex: &pick}, {Kind: "vertex", Refs: []string{string(id)}, TargetVertex: &pick}} {
			if _, err := s.PreviewDatum(bad, state.DocID, state.Revision); err == nil {
				t.Fatal("accepted stale datum preview", bad)
			}
			if _, err := s.ApplyDatum(bad, state.DocID, state.Revision); err == nil {
				t.Fatal("accepted stale datum", bad)
			}
		}
	})
	if s.Undo().Datums[0].Pos.Dist(pick.B) > 1e-8 || s.Redo().Datums[0].VertexID != id {
		t.Fatal("lost link on undo/redo")
	}
}
