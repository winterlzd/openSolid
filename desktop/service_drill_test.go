package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func drillFixture(t *testing.T) (*Solid, FeatureInput) {
	t.Helper()
	s := newSolid()
	buildPlateInActivePart(t, s, 20)
	top := findFaceGroup(t, s.State().Bodies, func(f FaceGroupView) bool { return f.Planar && f.Normal.Z > .99 })
	edit, err := s.BeginSketchOnPlane(SketchSupportInput{Kind: "face", TopoID: top.TopoID, Origin: cad.V3(0, 0, 20)})
	if err != nil {
		t.Fatal(err)
	}
	pl := s.ws.activeTab().partDoc.Sketch(edit.Sketch.ID).Plane
	for _, p := range []cad.Vec3{cad.V3(-28, 18, 20), cad.V3(28, 18, 20), cad.V3(-28, -18, 20), cad.V3(28, -18, 20)} {
		if _, err = s.AddEntity(EntityInput{Kind: "point", Pts: []cad.Vec2{pl.ToLocal(p)}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	angle := 135.
	return s, FeatureInput{Kind: "hole", SketchID: edit.Sketch.ID, Depth: 12, EndCondition: "blind", Diameter: 8, HoleType: "countersink", Countersink: 14, CountersinkAngle: 90, DrillPointAngle: &angle}
}

func drillFixtureVolume(depth, pointAngle float64) float64 {
	const r, R = 4., 7.
	tip := 0.
	if pointAngle != 0 {
		tip = r / math.Tan(pointAngle*math.Pi/360)
	}
	removed := math.Pi * (r*r*(depth-3) + R*R + R*r + r*r + r*r*tip/3)
	return (80*60-100*math.Pi)*20 - 4*removed
}

func TestDrillProfileHistoryAndTopology(t *testing.T) {
	s, in := drillFixture(t)
	before := s.State()
	prev, err := s.PreviewFeature(in)
	if err != nil || prev.Error != "" || prev.Hole == nil || prev.Hole.PointAngle != 135 || math.Abs(prev.Hole.TotalDepth-13.65685424949238) > 1e-8 || math.Abs(prev.Hole.HeadDepth-3) > 1e-8 || s.State().Revision != before.Revision {
		t.Fatal("preview", prev.Hole, prev.Error, err)
	}
	after, err := s.AddFeature(in)
	if err != nil {
		t.Fatal(err)
	}
	id := after.Created
	if g := s.CheckGeometry(); !g.Valid || g.OpenEdges != 0 {
		t.Fatal("drill mesh", g)
	}
	if math.Abs(after.Volume-drillFixtureVolume(12, 135)) > 130 {
		t.Fatal("drill mesh volume", after.Volume)
	}
	check := func(snap Snapshot, angle float64) map[string]cad.Vec3 {
		t.Helper()
		walls := map[string]cad.Vec3{}
		for _, f := range snap.Bodies[0].FaceGroups {
			if strings.HasPrefix(f.TopoID, id+":hole:") && strings.HasSuffix(f.TopoID, ":wall") {
				if math.Abs(f.Radius-4) > 1e-6 {
					t.Fatal("wall radius", f)
				}
				walls[f.TopoID] = f.Origin
			}
		}
		if len(walls) != 4 {
			t.Fatalf("found %d independent walls", len(walls))
		}
		if a := snap.FeatureDetails[1].Params.DrillPointAngle; a == nil || *a != angle {
			t.Fatal("point angle", a)
		}
		return walls
	}
	walls := check(after, 135)
	// Neither a retained input pointer nor a failed edit may change the live angle.
	*in.DrillPointAngle = 180
	fetched, err := s.GetFeature(id)
	if err != nil || *fetched.DrillPointAngle != 135 {
		t.Fatal("aliased input", err)
	}
	*fetched.DrillPointAngle = -1
	if _, err = s.UpdateFeature(id, fetched); err == nil || s.State().Revision != after.Revision {
		t.Fatal("accepted negative angle")
	}
	check(s.State(), 135)
	*in.DrillPointAngle = 0
	flat, err := s.UpdateFeature(id, in)
	if err != nil {
		t.Fatal(err)
	}
	if flat.Volume <= after.Volume {
		t.Fatal("flat bottom lost material")
	}
	for fid, origin := range check(flat, 0) {
		if origin.Dist(walls[fid]) > 1e-6 {
			t.Fatal("wall ID drift", fid)
		}
	}
	check(s.Undo(), 135)
	check(s.Redo(), 0)

	path := filepath.Join(t.TempDir(), "孔底.osd")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(data, []byte(`"version": 8`)) {
		t.Fatal("v8", err)
	}
	loaded, err := newSolid().OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	check(loaded, 0)
}

func TestDrillSampleExchange(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	snap, err := s.OpenPath("testdata/r2/countersunk-plate.osd")
	if err != nil || len(snap.Features) != 2 {
		t.Fatal(err)
	}
	check := s.CheckGeometry()
	if !check.Valid {
		t.Fatal(check)
	}
	for _, format := range []string{"step", "iges"} {
		r, err := s.exportExact(format, filepath.Join(t.TempDir(), "示例."+format))
		if err != nil {
			t.Fatal(format, err)
		}
		checkExactVolume(t, r.Model, drillFixtureVolume(12, 135))
		checkExactVolume(t, *r.Readback, drillFixtureVolume(12, 135))
		// The center through hole in the composite sketch consists of two half-circles.
		if r.Model.Faces != 20 || r.Model.Cylinders != 6 {
			t.Fatal("edge or face missing", r.Model)
		}
	}
}

func TestDrillRejectsOneUncutSiteAtomically(t *testing.T) {
	for name, p := range map[string]cad.Vec3{"center void": cad.V3(0, 0, 20), "off plate": cad.V3(99, 18, 20)} {
		t.Run(name, func(t *testing.T) {
			s, in := drillFixture(t)
			tab := s.ws.activeTab()
			sk := tab.partDoc.Sketch(in.SketchID)
			sk.Entities[1].Pts[0] = sk.Plane.ToLocal(p)
			before := s.RebuildAll()
			raw, _ := tab.partDoc.Marshal()
			undo, redo := len(tab.undo), len(tab.redo)
			pv, err := s.PreviewFeature(in)
			if err != nil || !strings.Contains(pv.Error, "第 2 个孔位") {
				t.Fatalf("preview %v / %s", err, pv.Error)
			}
			if _, err = s.AddFeature(in); err == nil || !strings.Contains(err.Error(), "第 2 个孔位") {
				t.Fatalf("add %v", err)
			}
			after, _ := tab.partDoc.Marshal()
			if !bytes.Equal(raw, after) || tab.rev != before.Revision || len(tab.undo) != undo || len(tab.redo) != redo || s.State().Volume != before.Volume {
				t.Fatal("incomplete drill changed history")
			}
		})
	}
}

func TestDrillDesignPointAngle(t *testing.T) {
	s, in := drillFixture(t)
	initial, err := s.AddFeature(in)
	if err != nil {
		t.Fatal(err)
	}
	key := initial.Created + ".drillPointAngle"
	flat := designEdit(t, s, cad.DesignChange{Action: "create", Name: "平底", Parameters: map[string]string{key: "0"}})
	if flat.Volume <= initial.Volume || *flat.FeatureDetails[1].Params.DrillPointAngle != 0 {
		t.Fatal("failed to switch to flat bottom")
	}
	assertDesignRejected(t, s, cad.DesignChange{Action: "set", Parameters: map[string]string{key: "180"}})
	restored := designEdit(t, s, cad.DesignChange{Action: "activate", ID: "default"})
	if math.Abs(restored.Volume-initial.Volume) > 1e-6 || *restored.FeatureDetails[1].Params.DrillPointAngle != 135 {
		t.Fatal("failed to restore drill point")
	}
}
