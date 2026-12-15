package main

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestExactStraightSweepTransactions(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	original, err := s.OpenPath(filepath.Join("testdata", "advanced", "sweep.osd"))
	if err != nil {
		t.Fatal(err)
	}
	if original.Kernel == nil || original.Kernel.Source != "mesh" {
		t.Fatalf("twisted fixture lost its mesh-only guard: %+v", original.Kernel)
	}
	if _, err := s.SetRequireExact(true, original.DocID, original.Revision); err == nil {
		t.Fatal("twisted model enabled exact mode")
	}
	id := original.Features[len(original.Features)-1].ID
	in, err := s.GetFeature(id)
	if err != nil {
		t.Fatal(err)
	}
	in.TwistDeg = 0
	in.Depth, in.Depth2 = 20, 10 // unused values from shared desktop drafts
	straight, err := s.UpdateFeature(id, in)
	if err != nil {
		t.Fatal(err)
	}
	strict, err := s.SetRequireExact(true, straight.DocID, straight.Revision)
	if err != nil {
		t.Fatal(err)
	}
	check := func(workspace *Solid, state Snapshot, v, y float64) {
		t.Helper()
		if state.Kernel == nil || !state.Kernel.Required || state.Kernel.Source != "occt" ||
			state.Kernel.Metrics == nil || state.Kernel.Metrics.Planes != 6 {
			t.Fatalf("a polygonal sweep must keep 6 native planes: %+v", state.Kernel)
		}
		checkExactVolume(t, *state.Kernel.Metrics, v)
		out, err := workspace.InspectExact()
		if err != nil || out.MassProperties == nil ||
			out.MassProperties.CenterOfMass.Dist(cad.V3(0, y, 0)) > 1e-6 {
			t.Fatalf("unexpected exact centroid: %+v %v", out, err)
		}
	}
	side := func(state Snapshot, normalRatio float64) FaceGroupView {
		t.Helper()
		view := findFaceGroup(t, state.Bodies, func(f FaceGroupView) bool {
			return f.FeatureID == id && f.Planar && f.Normal.X > 0.95
		})
		if math.Abs(view.Normal.Y/view.Normal.X-normalRatio) > 1e-6 {
			t.Fatalf("wrong supporting plane: %v", view.Normal)
		}
		return view
	}
	check(s, strict, 1120, 30*17./28.)
	baseSide := side(strict, -1./15.)
	attached, err := s.BeginSketchOnPlane(SketchSupportInput{Kind: "face", TopoID: baseSide.TopoID})
	if err != nil || attached.Sketch == nil {
		t.Fatalf("real taper face cannot support a sketch: %v", err)
	}
	supportSketch := attached.Sketch.ID
	if _, err := s.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(3, 1), cad.V2(4, 1)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	before := s.State().Revision
	bad := in
	bad.TwistDeg = 30
	if _, err := s.UpdateFeature(id, bad); err == nil || s.State().Revision != before {
		t.Fatal("strict history committed a twisted sweep")
	}
	in.EndScale = 3
	edited, err := s.UpdateFeature(id, in)
	if err != nil {
		t.Fatal(err)
	}
	check(s, edited, 2080, 255./13.)
	resizedFace := side(edited, -2./15.)
	if resizedFace.TopoID != baseSide.TopoID {
		t.Fatal("tapering changed the supporting face ID")
	}
	found := false
	for _, sk := range edited.Sketches {
		if sk.ID == supportSketch {
			found = true
			if sk.SupportError != "" || sk.Plane.Normal().Dist(resizedFace.Normal) > 1e-6 {
				t.Fatalf("downstream sketch did not follow its re-angled face: %+v", sk)
			}
		}
	}
	if !found {
		t.Fatal("downstream support sketch disappeared")
	}
	check(s, s.Undo(), 1120, 30*17./28.)
	check(s, s.Redo(), 2080, 255./13.)

	dir := t.TempDir()
	saved := filepath.Join(dir, "变截面.osd")
	if err := s.SavePath(saved); err != nil {
		t.Fatal(err)
	}
	reopened := newSolid()
	state, err := reopened.OpenPath(saved)
	if err != nil {
		t.Fatal(err)
	}
	check(reopened, state, 2080, 255./13.)
	for _, format := range []string{"step", "iges"} {
		t.Run(format, func(t *testing.T) {
			path := filepath.Join(dir, "直线扫描."+format)
			out, err := reopened.exportExact(format, path)
			if err != nil || out.Readback == nil {
				t.Fatalf("export/readback: %+v %v", out, err)
			}
			checkExactVolume(t, *out.Readback, 2080)
			readback, err := newSolid().OpenPath(path)
			if err != nil || readback.Imported == nil {
				t.Fatalf("application reimport: %v", err)
			}
			checkExactVolume(t, readback.Imported.Metrics, 2080)
			if readback.Imported.Metrics.Planes != 6 {
				t.Fatalf("import did not preserve six planes: %+v", readback.Imported.Metrics)
			}
		})
	}
}

// The same section transport must preserve analytic measurements in
// addition to the polygonal case: fixed cylinders, a tapered circular
// section with an offset center, and a genuine conical-volume cut.
func TestExactStraightSweepProfilesAndCut(t *testing.T) {
	requireOCCT(t)
	sweep := func(profile map[string]any, scale, pathX, fromY, toY float64) map[string]any {
		return map[string]any{"type": "feature", "kind": "sweep", "plane": "top",
			"profile": profile, "pathPlane": "front", "endScale": scale,
			"pathProfile": map[string]any{"kind": "line", "a": []float64{pathX, fromY}, "b": []float64{pathX, toY}}}
	}
	circle := func(x, y, r float64) map[string]any {
		return map[string]any{"kind": "circle", "center": []float64{x, y}, "radius": r}
	}
	cut := sweep(circle(0, 0, 1), 2, 0, -2, 22)
	cut["op"] = "cut"
	cut["sourceFeature"] = "$op1" // shared desktop drafts may include a prior solid
	for _, tc := range []struct {
		name        string
		ops         []any
		volume      float64
		cylindrical bool
		centroid    cad.Vec3
	}{
		{"fixed circle", []any{sweep(circle(0, 0, 3), 0, 0, 0, 12)}, 108 * math.Pi, true, cad.V3(0, 6, 0)},
		// Reversing the path changes the direction of frame Y and moves the
		// center's offset to positive Z. Y is measured from the start at 10.
		{"tapered offset circle, reversed", []any{sweep(circle(2, 3, 3), 2, 5, 10, -20)}, 630 * math.Pi, false,
			cad.V3(5+2*(1+17./28.), 10-30*17./28., 3*(1+17./28.))},
		{"tapered cut", []any{map[string]any{"type": "primitive", "kind": "box", "width": 10, "height": 10, "depth": 20}, cut},
			2000 - 20*math.Pi*(13.*13.+13.*23.+23.*23.)/(3*12*12), false, cad.V3(0, 0, 0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSolid()
			c := referenceClient(t, s)
			c.mustTool("build_part", map[string]any{"newPart": true, "strict": true, "requireExact": true, "ops": tc.ops})
			k := s.State().Kernel
			if k == nil || k.Source != "occt" || k.Metrics == nil {
				t.Fatalf("fallback: %+v", k)
			}
			checkExactVolume(t, *k.Metrics, tc.volume)
			out, err := s.InspectExact()
			if err != nil || out.MassProperties == nil {
				t.Fatalf("inspection: %+v %v", out, err)
			}
			if tc.cylindrical && out.Model.Cylinders == 0 {
				t.Fatal("fixed circular sweep lost analytic cylinders")
			}
			if tc.name == "tapered offset circle, reversed" {
				dst := filepath.Join(t.TempDir(), "偏心圆.step")
				roundTrip, err := s.exportExact("step", dst)
				if err != nil || roundTrip.Readback == nil {
					t.Fatalf("native ruled arcs could not survive STEP: %+v %v", roundTrip, err)
				}
				checkExactVolume(t, *roundTrip.Readback, tc.volume)
			}
			if tc.name != "tapered cut" && out.MassProperties.CenterOfMass.Dist(tc.centroid) > 1e-6 {
				t.Fatalf("unexpected sweep frame or centroid: %+v want %+v", out.MassProperties.CenterOfMass, tc.centroid)
			}
		})
	}
}
