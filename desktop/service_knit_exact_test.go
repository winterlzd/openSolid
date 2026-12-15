package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func checkOpenKnitMetrics(t *testing.T, m cad.ExactMetrics, area float64, faces uint32) {
	t.Helper()
	if m.Solids != 0 || m.Volume != 0 || m.SurfaceFaces != faces || math.Abs(m.SurfaceArea-area) > 1e-5 {
		t.Fatalf("expected %d open faces of area %.10f, no solid; got %+v", faces, area, m)
	}
}

func TestExactOpenKnitFold(t *testing.T) {
	requireOCCT(t)
	raw, err := os.ReadFile(filepath.Join("testdata", "advanced", "knit-analytic.json"))
	if err != nil {
		t.Fatal(err)
	}
	var in map[string]any
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("build_part", in)
	state := s.State()
	assertOpen := func(st Snapshot, wantArea, boundaryLength float64) {
		t.Helper()
		if st.Kernel == nil || !st.Kernel.Required || st.Kernel.Source != "occt" || st.Kernel.Metrics == nil {
			t.Fatalf("not a strict exact model: %+v", st.Kernel)
		}
		checkOpenKnitMetrics(t, *st.Kernel.Metrics, wantArea, 2)
		if len(st.Bodies) != 0 || len(st.Surfaces) != 1 || st.Kernel.Metrics.Shells != 1 ||
			st.Kernel.Metrics.Planes != 2 || st.Surfaces[0].Surface == nil || st.Surfaces[0].Surface.BoundaryLoops != 1 ||
			math.Abs(st.Surfaces[0].Surface.BoundaryLength-boundaryLength) > 1e-6 {
			t.Fatalf("fold lost its connected open seam: %+v, metrics=%+v", st.Surfaces, st.Kernel.Metrics)
		}
	}
	assertOpen(state, 500, 90)
	part, err := s.InspectExact()
	if err != nil || part.MassProperties != nil {
		t.Fatalf("open exact sheet incorrectly has mass: %+v %v", part, err)
	}
	source := state.Features[1].ID
	params, err := s.GetFeature(source)
	if err != nil {
		t.Fatal(err)
	}
	params.Depth = 18
	edit, err := s.UpdateFeature(source, params)
	if err != nil {
		t.Fatal(err)
	}
	assertOpen(edit, 560, 96)
	assertOpen(s.Undo(), 500, 90)
	assertOpen(s.Redo(), 560, 96)

	dir := t.TempDir()
	saved := filepath.Join(dir, "折角缝合.osd")
	if err := s.SavePath(saved); err != nil {
		t.Fatal(err)
	}
	q := newSolid()
	reopened, err := q.OpenPath(saved)
	if err != nil {
		t.Fatal(err)
	}
	assertOpen(reopened, 560, 96)
	for _, format := range []string{"step", "iges"} {
		t.Run(format, func(t *testing.T) {
			dst := filepath.Join(dir, "缝合."+format)
			r, err := q.exportExact(format, dst)
			if err != nil || r.Readback == nil {
				t.Fatalf("export/readback: %+v %v", r, err)
			}
			checkOpenKnitMetrics(t, *r.Readback, 560, 2)
			if r.Readback.Shells != 1 || r.Readback.Edges != 7 {
				t.Fatalf("readback lost the stitched seam: %+v", r.Readback)
			}
			st, err := newSolid().OpenPath(dst)
			if err != nil || st.Imported == nil || len(st.Bodies) != 0 || len(st.Surfaces) != 1 {
				t.Fatalf("application reimport: %v imported=%+v", err, st.Imported)
			}
			checkOpenKnitMetrics(t, st.Imported.Metrics, 560, 2)
			t.Logf("read back %s: %d shells, %d edges, %d faces", format, r.Readback.Shells, r.Readback.Edges, r.Readback.Faces)
		})
	}
	trim, err := q.AddFeature(FeatureInput{Kind: "surfaceTrim", SourceFeature: reopened.Surfaces[0].FeatureID,
		TrimPlane: "Right", TrimOffset: 10})
	if err != nil {
		t.Fatal(err)
	}
	assertOpen(trim, 280, 76)
}

func TestExactOpenKnitCircleAndClosedRefusal(t *testing.T) {
	requireOCCT(t)
	circle := map[string]any{"kind": "circle", "radius": 8}
	floor := map[string]any{"type": "feature", "kind": "surfaceFill", "plane": "front", "profile": circle}
	wall := map[string]any{"type": "feature", "kind": "surfaceExtrude", "plane": "front", "profile": circle, "depth": 10}
	lid := map[string]any{"type": "feature", "kind": "surfaceFill", "plane": "front", "offset": 10, "profile": circle}
	knit := func(ids ...string) map[string]any {
		return map[string]any{"type": "feature", "kind": "surfaceKnit", "surfaceIds": ids}
	}
	workspace := newSolid()
	c := referenceClient(t, workspace)
	c.mustTool("build_part", map[string]any{"newPart": true, "strict": true, "requireExact": true,
		"ops": []any{floor, wall, knit("$op1", "$op2")}})
	s := workspace.State()
	if len(s.Bodies) != 0 || len(s.Surfaces) != 1 || s.Surfaces[0].Surface == nil || s.Surfaces[0].Surface.BoundaryLoops != 1 ||
		s.Kernel == nil || !s.Kernel.Required || s.Kernel.Source != "occt" || s.Kernel.Metrics == nil ||
		s.Kernel.Metrics.Cylinders < 1 || s.Kernel.Metrics.Planes != 1 ||
		math.Abs(s.Kernel.Metrics.SurfaceArea-224*math.Pi) > 1e-5 {
		t.Fatalf("circular seam did not remain analytic and open: %+v", s.Kernel)
	}
	// Reassess the same geometry with a free lid. A closed shell is not a
	// permitted result of knit, even when every source is exact.
	if _, failed, _ := c.callTool("build_part", map[string]any{"newPart": true, "strict": true, "requireExact": true,
		"ops": []any{floor, wall, lid, knit("$op1", "$op2", "$op3")}}); !failed {
		t.Fatal("closed knit result was accepted")
	}
	if after := workspace.State(); after.DocID != s.DocID || after.Revision != s.Revision || len(after.Bodies) != 0 {
		t.Fatal("rejected closure changed the exact open workspace")
	}

	approx := newSolid()
	original, err := approx.OpenPath(filepath.Join("testdata", "advanced", "knit.osd"))
	if err != nil || original.Kernel == nil || original.Kernel.Source != "mesh" {
		t.Fatalf("the G2 patch example was promoted despite approximate input: %+v %v", original.Kernel, err)
	}
	if _, err := approx.SetRequireExact(true, original.DocID, original.Revision); err == nil {
		t.Fatal("strict mode accepted an approximate blend")
	}
}
