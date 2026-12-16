package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestNurbsStrictKnitExamples(t *testing.T) {
	requireOCCT(t)
	for _, tc := range []struct {
		recipe, doc  string
		volume, area float64
	}{{"nurbs-solid", "nurbs-solid", 3520, 0}, {"knit", "coons-blend", 0, 764.4873778045651}} {
		t.Run(tc.doc, func(t *testing.T) {
			check := func(m cad.ExactMetrics) {
				t.Helper()
				if math.Abs(m.Volume-tc.volume) > 1e-5 || math.Abs(m.SurfaceArea-tc.area) > 1e-5 || m.Shells != 1 {
					t.Fatal(m)
				}
				if tc.volume != 0 && (m.Solids != 1 || m.Faces != 6 || m.Planes != 5) || tc.area != 0 && (m.Solids != 0 || m.SurfaceFaces != 4) {
					t.Fatal(m)
				}
			}
			s := newSolid()
			raw, err := os.ReadFile(filepath.Join("testdata", "advanced", tc.recipe+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var args map[string]any
			if err = json.Unmarshal(raw, &args); err != nil {
				t.Fatal(err)
			}
			args["requireExact"] = true
			referenceClient(t, s).mustTool("build_part", args)
			built := s.State()
			if built.Kernel == nil || !built.Kernel.Required || built.Kernel.Source != "occt" || built.Kernel.Metrics == nil {
				t.Fatal(built.Kernel)
			}
			check(*built.Kernel.Metrics)
			saved := newSolid()
			snap, err := saved.OpenPath(filepath.Join("testdata", "advanced", tc.doc+".osd"))
			if err != nil || snap.Kernel == nil || snap.Kernel.Source != "occt" || snap.Kernel.Metrics == nil {
				t.Fatal(snap.Kernel, err)
			}
			check(*snap.Kernel.Metrics)
			dir := t.TempDir()
			for _, format := range []string{"step", "iges"} {
				r, err := saved.exportExact(format, filepath.Join(dir, "曲面."+format))
				if err != nil || r.Readback == nil {
					t.Fatal(format, err)
				}
				check(r.Model)
				check(*r.Readback)
			}
			if tc.volume == 0 {
				return
			}
			// The mean value of B^2_1(u)B^2_1(v) over the unit square is 1/9.
			// Raising the central pole 9 mm changes the volume by exactly 320 mm³.
			id := snap.Features[2].ID
			p, err := saved.GetFeature(id)
			if err != nil || p.Net == nil {
				t.Fatal(err)
			}
			p.Net.Points[1][1][2] += 9
			original, err := saved.GetFeature(id)
			if err != nil || original.Net.Points[1][1][2] != 19 {
				t.Fatal("edit alias", err)
			}
			changed, err := saved.UpdateFeature(id, p)
			if err != nil || changed.Kernel.Metrics == nil || math.Abs(changed.Kernel.Metrics.Volume-3840) > 1e-5 {
				t.Fatal("failed to rebuild lid", err, changed.Kernel)
			}
			p.Net.Points[0][1][2] += .002
			if _, err = saved.UpdateFeature(id, p); err == nil || saved.State().Revision != changed.Revision {
				t.Fatal("gap accepted or prior state changed")
			}
			c := referenceClient(t, saved)
			c.mustTool("workspace", map[string]any{"action": "undo"})
			check(*saved.State().Kernel.Metrics)
			c.mustTool("workspace", map[string]any{"action": "redo"})
			if math.Abs(saved.State().Kernel.Metrics.Volume-3840) > 1e-5 {
				t.Fatal("redo lost net edit")
			}
		})
	}
}
