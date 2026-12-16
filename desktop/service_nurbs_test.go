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
		faces        uint32
	}{
		{"nurbs-solid", "nurbs-solid", 3520, 0, 6},
		{"knit", "coons-blend", 0, 764.4873778045651, 4},
		{"network-solid", "network-solid", 4200, 0, 9},
		{"curve-network", "curve-network", 0, 372.4964249013191, 4},
	} {
		t.Run(tc.doc, func(t *testing.T) {
			check := func(m cad.ExactMetrics) {
				t.Helper()
				if math.Abs(m.Volume-tc.volume) > 1e-5 || math.Abs(m.SurfaceArea-tc.area) > 1e-5 || m.Shells != 1 {
					t.Fatal(m)
				}
				if m.Faces != tc.faces || tc.volume != 0 && (m.Solids != 1 || m.Planes != 5) || tc.area != 0 && (m.Solids != 0 || m.SurfaceFaces != tc.faces) {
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
			id := snap.Features[2].ID
			points := func(in FeatureInput) [][][]float64 {
				t.Helper()
				if tc.doc == "network-solid" && in.Network != nil {
					return in.Network.Points
				}
				if tc.doc == "nurbs-solid" && in.Net != nil {
					return in.Net.Points
				}
				t.Fatalf("missing grid on feature %s", id)
				return nil
			}
			// The mean of B^2_1(u)B^2_1(v) is 1/9. Raising the central
			// pole 9 mm adds exactly 320 mm³ to the NURBS solid.
			z, dz, want := 19., 9., 3840.
			if tc.doc == "network-solid" {
				// The symmetric central natural cubic has (3t-t³)/2 on
				// the first half and mean 5/8. Tensor product mean 25/64.
				z, dz, want = 18, 4, 4700
			}
			p, err := saved.GetFeature(id)
			if err != nil {
				t.Fatal(err)
			}
			points(p)[1][1][2] += dz
			original, err := saved.GetFeature(id)
			if err != nil || points(original)[1][1][2] != z {
				t.Fatal("edit alias", err)
			}
			changed, err := saved.UpdateFeature(id, p)
			if err != nil || changed.Kernel.Metrics == nil || math.Abs(changed.Kernel.Metrics.Volume-want) > 1e-5 {
				t.Fatal("failed to rebuild lid", err, changed.Kernel)
			}
			points(p)[0][1][2] += .002
			if _, err = saved.UpdateFeature(id, p); err == nil || saved.State().Revision != changed.Revision {
				t.Fatal("gap accepted or prior state changed")
			}
			c := referenceClient(t, saved)
			c.mustTool("workspace", map[string]any{"action": "undo"})
			check(*saved.State().Kernel.Metrics)
			c.mustTool("workspace", map[string]any{"action": "redo"})
			if math.Abs(saved.State().Kernel.Metrics.Volume-want) > 1e-5 {
				t.Fatal("redo lost net edit")
			}
		})
	}
}
