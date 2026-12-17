package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func openDetailExample(t *testing.T, name string) *Solid {
	t.Helper()
	s := newSolid()
	snap, err := s.OpenPath(filepath.Join("testdata", "r2", name+".osd"))
	if err != nil {
		t.Fatal(err)
	}
	if check := s.CheckGeometry(); !check.Valid || check.OpenEdges != 0 {
		t.Fatal(check)
	}
	for _, f := range snap.Features {
		if f.Error != "" {
			t.Fatal(f.Error)
		}
	}
	return s
}

func roundedArea(w, h, r float64) float64 { return w*h - (4-math.Pi)*r*r }

func TestDetailExchangeSamples(t *testing.T) {
	requireOCCT(t)
	const r = 6.
	area := roundedArea(80, 60, r)
	perim := 2*(80+60-4*r) + 2*math.Pi*r
	// Offset area at inward distance u is A-P*u+π*u². Integrating
	// P*u-π*u² from 0..2 gives the volume removed by a 45° rim.
	for _, tc := range []struct {
		name                     string
		vol                      float64
		planes, cylinders, faces uint32
	}{
		{"rim-plate", area*30 - 2*perim + 8*math.Pi/3, 10, 4, 18},
		{"rounded-enclosure", area*30 - roundedArea(76, 56, 4)*28, 11, 8, 19},
		{"inclined-bevel", 144000 - 80.*5*5*math.Tan(math.Pi/6)/2, 7, 0, 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := openDetailExample(t, tc.name)
			for _, format := range []string{"step", "iges"} {
				dst := filepath.Join(t.TempDir(), "样件."+format)
				r, err := s.exportExact(format, dst)
				if err != nil {
					t.Fatal(format, err)
				}
				checkExactVolume(t, r.Model, tc.vol)
				checkExactVolume(t, *r.Readback, tc.vol)
				if r.Model.Faces != tc.faces || r.Model.Planes != tc.planes || r.Model.Cylinders != tc.cylinders {
					t.Fatal("unexpected analytic topology", r.Model)
				}
			}
		})
	}
}

func TestFilletAndChamferSelectionContinuity(t *testing.T) {
	s := openDetailExample(t, "rim-plate")
	tab := s.ws.activeTab()
	if tab.partBuild.DetailEdgeCount("f17") != 8 {
		t.Fatal("partial selection")
	}
	rim, err := s.GetFeature("f17")
	if err != nil || len(rim.Edges) != 1 || !rim.TangentProp {
		t.Fatal("seed", err)
	}
	rim.EditID = "f17"
	rim.TangentProp = false
	rejected := func(f FeatureInput, reason string) {
		t.Helper()
		prev := s.State()
		doc, _ := tab.partDoc.Marshal()
		before, after := len(tab.undo), len(tab.redo)
		pv, err := s.PreviewFeature(f)
		if err != nil || !strings.Contains(pv.Error, reason) {
			t.Fatal("preview should explain", reason, pv.Error, err)
		}
		if _, err = s.UpdateFeature(f.EditID, f); err == nil || !strings.Contains(err.Error(), reason) {
			t.Fatal("accepted invalid edit", err)
		}
		raw, _ := tab.partDoc.Marshal()
		if !bytes.Equal(doc, raw) || s.State().Revision != prev.Revision || len(tab.undo) != before || len(tab.redo) != after {
			t.Fatal("trial escaped")
		}
	}
	rejected(rim, "完整边线")
	rim.TangentProp = true
	rim.Distance = 6
	rejected(rim, "半径")
	base, _ := s.GetFeature("f16")
	base.EditID = "f16"
	base.Radius = 30
	rejected(base, "相交")
	base.Radius = 1.9
	rejected(base, "半径")
	base.Radius = 9
	if _, err = s.UpdateFeature("f16", base); err != nil {
		t.Fatal(err)
	}
	rim.Distance = 3
	pv, err := s.PreviewFeature(rim)
	if err != nil || pv.Error != "" || pv.DetailEdges != 8 {
		t.Fatal(err, pv.Error, pv.DetailEdges)
	}
	if _, err = s.UpdateFeature("f17", rim); err != nil {
		t.Fatal(err)
	}
	b, err := s.GetFeature("f15")
	if err != nil {
		t.Fatal(err)
	}
	b.Depth = 45
	grown, err := s.UpdateFeature("f15", b)
	if err != nil || !s.CheckGeometry().Valid || tab.partBuild.DetailEdgeCount("f17") != 8 {
		t.Fatal("resize", err)
	}
	if edge := grown.FeatureDetails[2].Params.Edges[0]; math.Abs(edge.A.Y-45) > 1e-6 {
		t.Fatal("stale edge", edge)
	}
	if undo := s.Undo(); undo.Volume >= grown.Volume {
		t.Fatal("undo")
	}
	if redo := s.Redo(); math.Abs(redo.Volume-grown.Volume) > 1e-6 {
		t.Fatal("redo")
	}
	p := filepath.Join(t.TempDir(), "整圈.osd")
	if err = s.SavePath(p); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	if !bytes.Contains(raw, []byte(`"version": 9`)) {
		t.Fatal("missing v9")
	}
	other := newSolid()
	loaded, err := other.OpenPath(p)
	if err != nil || math.Abs(loaded.Volume-grown.Volume) > 1e-6 || other.ws.activeTab().partBuild.DetailEdgeCount("f17") != 8 {
		t.Fatal("reopen", err)
	}
}

func TestHollowInnerSupportTracksDirectionAndThickness(t *testing.T) {
	s := openDetailExample(t, "rounded-enclosure")
	inner := findFaceGroup(t, s.State().Bodies, func(f FaceGroupView) bool {
		return f.FeatureID == "f17" && f.Planar && f.Normal.Y > .999
	})
	if math.Abs(inner.Origin.Y-2) > 1e-6 || !strings.HasPrefix(inner.TopoID, "f17:inner:") {
		t.Fatal("floor", inner)
	}
	st, err := s.BeginSketchOnPlane(SketchSupportInput{Kind: "face", TopoID: inner.TopoID, Origin: cad.V3(0, 2, 0)})
	if err != nil {
		t.Fatal(err)
	}
	sk := st.Sketch.ID
	if _, err = s.AddEntity(EntityInput{Kind: "circle", Radius: 4, Pts: []cad.Vec2{cad.V2(0, 0)}}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddFeature(FeatureInput{Kind: "extrude", Op: "boss", Depth: 6, Merge: true, SketchID: sk}); err != nil {
		t.Fatal(err)
	}
	verify := func(s *Solid, height float64) {
		t.Helper()
		tab := s.ws.activeTab()
		sketch := tab.partDoc.Sketch(sk)
		if err := tab.partDoc.CheckModel(tab.partBuild); err != nil {
			t.Fatal(err)
		}
		if math.Abs(sketch.Plane.Origin.Y-height) > 1e-6 || sketch.Plane.Normal().Y < .99 || string(sketch.SupportRef.Face.TopoID) != inner.TopoID || !s.CheckGeometry().Valid {
			t.Fatal("support", height, sketch.SupportRef, sketch.Plane, s.CheckGeometry())
		}
	}
	verify(s, 2)
	f, _ := s.GetFeature("f17")
	f.Thickness = 3
	if _, err = s.UpdateFeature("f17", f); err != nil {
		t.Fatal(err)
	}
	verify(s, 3)
	f.ShellOutward = true
	if _, err = s.UpdateFeature("f17", f); err != nil {
		t.Fatal(err)
	}
	verify(s, 0)
	s.Undo()
	verify(s, 3)
	s.Redo()
	verify(s, 0)
	path := filepath.Join(t.TempDir(), "外壳.osd")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	other := newSolid()
	if _, err = other.OpenPath(path); err != nil {
		t.Fatal(err)
	}
	verify(other, 0)
	requireOCCT(t)
	r, err := other.InspectExact()
	if err != nil {
		t.Fatal(err)
	}
	checkExactVolume(t, r.Model, roundedArea(86, 66, 9)*33-roundedArea(80, 60, 6)*30+math.Pi*16*6)
}

func TestChamferFaceDirectionsAndDesign(t *testing.T) {
	s := openDetailExample(t, "inclined-bevel")
	check := func(snap Snapshot, deg float64, flip bool) {
		t.Helper()
		theta := deg * math.Pi / 180
		n := cad.V3(0, math.Cos(theta), math.Sin(theta))
		if flip {
			n.Y, n.Z = n.Z, n.Y
		}
		found := false
		for _, g := range snap.Bodies[0].FaceGroups {
			if g.Planar && g.Normal.Dot(n) > 1-1e-7 {
				// A point on the beveled edge at the specified first setback.
				q := cad.V3(0, 30, 25)
				if flip {
					q.Y, q.Z = q.Z, q.Y
				}
				if math.Abs(g.Origin.Sub(q).Dot(n)) > 1e-5 {
					t.Fatal("wrong first setback", g, n)
				}
				found = true
			}
		}
		if !found {
			t.Fatal("no bevel face", n)
		}
	}
	check(s.State(), 30, false)
	f, err := s.GetFeature("f16")
	if err != nil {
		t.Fatal(err)
	}
	f.Reverse = true
	if _, err = s.UpdateFeature("f16", f); err != nil {
		t.Fatal(err)
	}
	check(s.State(), 30, true)
	key := "f16.chamferAngle"
	next := designEdit(t, s, cad.DesignChange{Action: "create", Name: "斜面", Parameters: map[string]string{key: "35+5"}})
	check(next, 40, true)
	assertDesignRejected(t, s, cad.DesignChange{Action: "set", Parameters: map[string]string{key: "90"}})
	check(designEdit(t, s, cad.DesignChange{Action: "activate", ID: "default"}), 30, true)
	requireOCCT(t)
	dst := filepath.Join(t.TempDir(), "方向.step")
	if err := s.ExportPath("step-exact", dst); err != nil {
		t.Fatal(err)
	}
	snap, err := newSolid().OpenPath(dst)
	if err != nil {
		t.Fatal(err)
	}
	check(snap, 30, true)
}

func TestRoundedRimFillet(t *testing.T) {
	s := openDetailExample(t, "rim-plate")
	if _, err := s.ChangeHistory(cad.HistoryChange{Action: "delete", Kind: "feature", ID: "f17"}, "", 0); err != nil {
		t.Fatal(err)
	}
	edges, err := resolveEdgesLocked(s.ws.activeTab().partBuild, nil, "top", -1)
	if err != nil || len(edges) != 8 {
		t.Fatal("rim", len(edges), err)
	}
	const r = 2.
	snap, err := s.AddFeature(FeatureInput{Kind: "fillet", Edges: edges, Radius: r})
	if err != nil || !s.CheckGeometry().Valid {
		t.Fatal("open rim", err, s.CheckGeometry())
	}
	if n := s.ws.activeTab().partBuild.DetailEdgeCount(snap.Created); n != 8 {
		t.Fatal(n)
	}
	area := roundedArea(80, 60, 6)
	perim := 2*(80+60-4*6) + 2*math.Pi*6
	cut := perim*r*r*(1-math.Pi/4) - math.Pi*r*r*r*(5./3-math.Pi/2)
	want := area*30 - cut
	if math.Abs(snap.Volume-want) > 5 {
		t.Fatal(snap.Volume, want)
	}
	requireOCCT(t)
	rep, err := s.exportExact("step", filepath.Join(t.TempDir(), "整圈圆角.step"))
	if err != nil {
		t.Fatal(err)
	}
	checkExactVolume(t, rep.Model, want)
	checkExactVolume(t, *rep.Readback, want)
	wantArea := area + roundedArea(80-2*r, 60-2*r, 6-r) + perim*(30-r) + r*((perim-2*math.Pi*r)*math.Pi/2+2*math.Pi*r)
	if math.Abs(rep.Model.Area-wantArea) > .001 {
		t.Fatal("area", rep.Model.Area, wantArea)
	}
}

func TestOlderDetailFlagsDoNotExpandStoredEdges(t *testing.T) {
	old := []byte(`{"version":8,"features":[{"kind":"fillet","id":"f1","tangentProp":true},{"kind":"chamfer","id":"f2","reverse":true,"tangentProp":true}]}`)
	d, err := cad.UnmarshalDocument(old)
	if err != nil || len(d.Features) != 2 {
		t.Fatal(err)
	}
	if d.Features[0].TangentProp || d.Features[1].TangentProp || d.Features[1].Reverse {
		t.Fatal("inactive legacy flags applied")
	}
}

func TestBevelRoundRimActualSetbacks(t *testing.T) {
	requireOCCT(t)
	s := openDetailExample(t, "rim-plate")
	f, err := s.GetFeature("f17")
	if err != nil {
		t.Fatal(err)
	}
	for _, flip := range []bool{false, true} {
		f.ChamferAngle = 30
		f.Distance = 4
		f.Reverse = flip
		sn, err := s.UpdateFeature("f17", f)
		if err != nil || !s.CheckGeometry().Valid {
			t.Fatal(flip, err)
		}
		inset, drop := 4., 4*math.Tan(math.Pi/6)
		if flip {
			inset, drop = drop, inset
		}
		base := roundedArea(80, 60, 6)
		perim := 2*(80+60-4*6) + 2*math.Pi*6
		want := base*30 - drop*(inset*perim/2-math.Pi*inset*inset/3)
		if math.Abs(sn.Volume-want) > 5 {
			t.Fatal("display", sn.Volume, want)
		}
		result, err := s.InspectExact()
		if err != nil {
			t.Fatal(err)
		}
		checkExactVolume(t, result.Model, want)
	}
}

func TestMultiShellStrictEditAndExchange(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	initial, err := s.OpenPath(filepath.Join("testdata", "advanced", "shell.osd"))
	if err != nil {
		t.Fatal(err)
	}
	exact := func(snap Snapshot, want float64) {
		t.Helper()
		if snap.Kernel == nil || !snap.Kernel.Required || snap.Kernel.Source != "occt" || snap.Kernel.Metrics == nil {
			t.Fatalf("lost strict OCCT history: %+v", snap.Kernel)
		}
		checkExactVolume(t, *snap.Kernel.Metrics, want)
		if snap.Kernel.Metrics.Planes != 11 || snap.Kernel.Metrics.Faces != 11 || math.Abs(snap.Volume-want) > 1e-5 {
			t.Fatalf("unexpected shell: %+v, volume %g", *snap.Kernel.Metrics, snap.Volume)
		}
	}
	strict, err := s.SetRequireExact(true, initial.DocID, initial.Revision)
	if err != nil {
		t.Fatal(err)
	}
	exact(strict, 9024)
	in, err := s.GetFeature("f16")
	if err != nil {
		t.Fatal(err)
	}
	in.FaceThickness = map[string]float64{"f15:cap_top": 5}
	if _, err := s.UpdateFeature("f16", in); err == nil || s.State().Revision != strict.Revision {
		t.Fatal("committed an override on the removed face")
	}
	in.FaceThickness = map[string]float64{"f15:cap_bot": 5}
	changed, err := s.UpdateFeature("f16", in)
	if err != nil {
		t.Fatal(err)
	}
	exact(changed, 24000-36*26*15)
	exact(s.Undo(), 9024)
	exact(s.Redo(), 24000-36*26*15)
	block, err := s.GetFeature("f15")
	if err != nil {
		t.Fatal(err)
	}
	block.Depth = 26
	resized, err := s.UpdateFeature("f15", block)
	if err != nil {
		t.Fatal(err)
	}
	const want = 40*30*26 - 36*26*21
	exact(resized, want)
	dir := t.TempDir()
	path := filepath.Join(dir, "多壁厚.osd")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	other := newSolid()
	reopened, err := other.OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	exact(reopened, want)
	for _, format := range []string{"step", "iges"} {
		dst := filepath.Join(dir, "外壳."+format)
		r, err := other.exportExact(format, dst)
		if err != nil {
			t.Fatal(format, err)
		}
		checkExactVolume(t, r.Model, want)
		checkExactVolume(t, *r.Readback, want)
		imported, err := newSolid().OpenPath(dst)
		if err != nil || imported.Imported == nil {
			t.Fatal(format, err)
		}
		checkExactVolume(t, imported.Imported.Metrics, want)
		floor := findFaceGroup(t, imported.Bodies, func(f FaceGroupView) bool {
			return f.Planar && f.Normal.Y > .999 && math.Abs(f.Origin.Y-5) < 1e-6
		})
		if math.Abs(floor.Area-36*26) > 1e-5 {
			t.Fatalf("wrong retained floor: %+v", floor)
		}
	}
}

// The fixture has three edges running low-to-high and one running
// high-to-low. Volume cannot detect a radius law applied backwards, so
// also check its independently integrated centroid and both end profiles.
func TestAnalyticStationFillet(t *testing.T) {
	requireOCCT(t)
	const volume = 20 * (1200 - (4-math.Pi)*919./315.)
	const center = 9.998533142227208
	s := newSolid()
	initial, err := s.OpenPath(filepath.Join("testdata", "advanced", "fillet.osd"))
	if err != nil {
		t.Fatal(err)
	}
	strict, err := s.SetRequireExact(true, initial.DocID, initial.Revision)
	if err != nil {
		t.Fatal(err)
	}
	exact := func(workspace *Solid, snap Snapshot, wantVolume, wantCenter float64) {
		t.Helper()
		if snap.Kernel == nil || !snap.Kernel.Required || snap.Kernel.Source != "occt" || snap.Kernel.Metrics == nil {
			t.Fatalf("exact station fillet not active: %+v", snap.Kernel)
		}
		checkExactVolume(t, *snap.Kernel.Metrics, wantVolume)
		m, err := workspace.InspectExact()
		if err != nil || m.MassProperties == nil {
			t.Fatalf("mass report: %+v, %v", m, err)
		}
		if m.Model.Faces != 10 || m.Model.Planes != 6 ||
			m.MassProperties.CenterOfMass.Dist(cad.V3(0, wantCenter, 0)) > 1e-6 {
			t.Fatalf("station fillet reference direction or topology changed: %+v", m)
		}
	}
	exact(s, strict, volume, center)
	in, err := s.GetFeature("f16")
	if err != nil {
		t.Fatal(err)
	}
	duplicate := in
	duplicate.Edges = append(append([]cad.EdgeRef(nil), in.Edges...), in.Edges[0])
	if _, err := s.UpdateFeature("f16", duplicate); err == nil || s.State().Revision != strict.Revision {
		t.Fatal("committed a duplicate edge")
	}
	in.RadiusStations = []float64{3, 1, 2, 1}
	reversed, err := s.UpdateFeature("f16", in)
	if err != nil {
		t.Fatal(err)
	}
	exact(s, reversed, volume, 20-center)
	exact(s, s.Undo(), volume, center)
	exact(s, s.Redo(), volume, 20-center)
	block, err := s.GetFeature("f15")
	if err != nil {
		t.Fatal(err)
	}
	block.Depth = 28
	resized, err := s.UpdateFeature("f15", block)
	if err != nil {
		t.Fatal(err)
	}
	const wantVol, wantCenter = volume * 1.4, (20 - center) * 1.4
	exact(s, resized, wantVol, wantCenter)

	dir := t.TempDir()
	file := filepath.Join(dir, "半径控制点.osd")
	if err := s.SavePath(file); err != nil {
		t.Fatal(err)
	}
	reopened := newSolid()
	snap, err := reopened.OpenPath(file)
	if err != nil {
		t.Fatal(err)
	}
	exact(reopened, snap, wantVol, wantCenter)
	for _, format := range []string{"step", "iges"} {
		t.Run(format, func(t *testing.T) {
			path := filepath.Join(dir, "圆角."+format)
			roundTrip, err := reopened.exportExact(format, path)
			if err != nil || roundTrip.Readback == nil {
				t.Fatalf("export/readback: %+v %v", roundTrip, err)
			}
			checkExactVolume(t, roundTrip.Model, wantVol)
			checkExactVolume(t, *roundTrip.Readback, wantVol)
			reader := newSolid()
			loaded, err := reader.OpenPath(path)
			if err != nil || loaded.Imported == nil {
				t.Fatalf("application reimport: %v", err)
			}
			checkExactVolume(t, loaded.Imported.Metrics, wantVol)
			for _, cap := range []struct {
				h, removedSquared float64
			}{{0, 28}, {28, 12}} {
				face := findFaceGroup(t, loaded.Bodies, func(f FaceGroupView) bool {
					return f.Planar && math.Abs(f.Normal.Y) > .999 && math.Abs(f.Origin.Y-cap.h) < 1e-6
				})
				want := 1200 - cap.removedSquared*(1-math.Pi/4)
				// Cap surface areas here are from the import visualization;
				// the independently integrated native volume above is tighter.
				if math.Abs(face.Area-want) > .10 {
					t.Errorf("wrong radius at Y=%g: area %g, want %g", cap.h, face.Area, want)
				}
			}
		})
	}
}

func TestStrictAdvancedMCPExamples(t *testing.T) {
	requireOCCT(t)
	for _, tc := range []struct {
		name   string
		volume float64
	}{
		{"shell", 9024}, {"loft", 25 * math.Pi * (50 + 25*181./462)},
		{"fillet", 20 * (1200 - (4-math.Pi)*919./315.)}, {"sweep-linear", 1120},
		{"spatial-sweep", 64 * (100 + 15*math.Pi)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("testdata", "advanced", tc.name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var args map[string]any
			if err = json.Unmarshal(raw, &args); err != nil {
				t.Fatal(err)
			}
			args["requireExact"] = true
			s := newSolid()
			c := referenceClient(t, s)
			c.mustTool("build_part", args)
			k := s.State().Kernel
			if k == nil || !k.Required || k.Source != "occt" || k.Metrics == nil {
				t.Fatalf("MCP accepted a fallback: %+v", k)
			}
			checkExactVolume(t, *k.Metrics, tc.volume)
		})
	}
}
