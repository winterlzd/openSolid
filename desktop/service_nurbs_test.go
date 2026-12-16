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
		{"surface-bridge", "surface-bridge", 0, 409.5896755138193, 3},
		// Integrate pi*r(t)^2 over the two spans, where the radii
		// are 6+(37t-5t³)/8 and 10+(66t-135t²+45t³)/8.
		{"natural-loft", "natural-loft", 123211 * math.Pi / 48, 0, 10},
		{"natural-skin", "natural-skin", 0, 170.1722765402456, 6},
		// S=10t³-15t⁴+6t⁵. The bridge has radius 8+4S and
		// z=8+sqrt(272)*t+(16-sqrt(272))*S. Integrate pi*r² dz.
		{"blend-ring", "blend-ring", math.Pi * (8*208 + 16.*304/3 + math.Sqrt(272)*72/77), 0, 10},
		// The angular difference stays at 45 degrees, C=cos(pi/4).
		// Integrate pi*[64(1-S)²+144S²+192CS(1-S)] dz, where
		// z=8+D*t+(16-D)*S and D²=464-192C.
		{"shifted-ring", "shifted-ring", math.Pi * (8*208 + 16*(208+48*math.Sqrt2)/3 + (208-96*math.Sqrt2)*math.Sqrt(464-96*math.Sqrt2)*9/154), 0, 10},
		// Independent integral of pi*r² dz. Natural inlet 29363/28,
		// outlet 12*13². Bridge endpoint tangent scales sqrt(290/105.1875)
		// and sqrt(290)/12, with weights [1,1.2,1.44,.64,.8,1].
		{"flared-nozzle", "flared-nozzle", math.Pi * (29363./28 + 2064.007709322126 + 12*169), 0, 16},
		// Crosswise quadratic integral = 1/3. Along the length the
		// two lids have height coefficients [0,4,4] and [4,4,0].
		// C2 gives [4,4,3.6,3.6,4,4] between the two stationary ends.
		{"bridge-solid", "bridge-solid", 4800 + 160./3*(16./3+23.2/6), 0, 8},
	} {
		t.Run(tc.doc, func(t *testing.T) {
			check := func(m cad.ExactMetrics) {
				t.Helper()
				if math.Abs(m.Volume-tc.volume) > 1e-5 || math.Abs(m.SurfaceArea-tc.area) > 1e-5 || m.Shells != 1 {
					t.Fatal(m)
				}
				planes := uint32(5)
				if tc.doc == "natural-loft" || tc.doc == "blend-ring" || tc.doc == "flared-nozzle" || tc.doc == "shifted-ring" {
					planes = 2
				}
				if m.Faces != tc.faces || tc.volume != 0 && (m.Solids != 1 || m.Planes != planes) || tc.area != 0 && (m.Solids != 0 || m.SurfaceFaces != tc.faces) {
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
			if tc.doc == "natural-loft" {
				id := snap.Features[0].ID
				p, err := saved.GetFeature(id)
				if err != nil || p.LoftContinuity != "natural" || len(p.ProfileSketchIDs) != 3 {
					t.Fatal(p, err)
				}
				p.LoftContinuity, p.Ruled = "", true
				updated, err := saved.UpdateFeature(id, p)
				want := math.Pi * (7.*(36+60+100) + 21.*(100+70+49)) / 3
				if err != nil || updated.Kernel.Metrics == nil || math.Abs(updated.Kernel.Metrics.Volume-want) > 1e-5 {
					t.Fatal(err, updated.Kernel)
				}
				check(*saved.Undo().Kernel.Metrics)
				return
			}
			if tc.doc == "blend-ring" || tc.doc == "flared-nozzle" || tc.doc == "shifted-ring" {
				id := snap.Features[2].ID
				p, err := saved.GetFeature(id)
				if err != nil || len(p.BlendEnds) != 2 || p.BlendEnds[0].Side != "v1" || p.BlendEnds[1].Side != "v0" {
					t.Fatal(p, err)
				}
				if tc.doc == "shifted-ring" {
					if p.BlendEnds[1].Seam != .125 || !snap.FeatureDetails[0].ClosedSection || !snap.FeatureDetails[1].ClosedSection {
						t.Fatal(p.BlendEnds)
					}
					// Move the common cut across the parameter wrap, then reverse
					// both ends. The 45-degree relative rotation is unchanged.
					p.BlendEnds[0].Seam, p.BlendEnds[1].Seam = .875, 0
					p.BlendEnds[0].Reverse, p.BlendEnds[1].Reverse = true, true
					moved, err := saved.UpdateFeature(id, p)
					if err != nil || moved.Kernel.Metrics == nil || moved.Kernel.Metrics.Faces != 10 || math.Abs(moved.Kernel.Metrics.Volume-tc.volume) > 1e-5 {
						t.Fatal(err, moved.Kernel)
					}
					check(*saved.Undo().Kernel.Metrics)
				}
				if tc.doc == "blend-ring" {
					// G0 at both ends is a plain conical frustum.
					for i := range p.BlendEnds {
						p.BlendEnds[i].Continuity = "G0"
					}
					changed, err := saved.UpdateFeature(id, p)
					want := math.Pi * (8*208 + 16.*304/3)
					if err != nil || changed.Kernel == nil || changed.Kernel.Metrics == nil || math.Abs(changed.Kernel.Metrics.Volume-want) > 1e-5 {
						t.Fatal(err, changed.Kernel)
					}
					check(*saved.Undo().Kernel.Metrics)
				}
				return
			}
			if tc.doc == "bridge-solid" {
				id := snap.Features[4].ID
				p, err := saved.GetFeature(id)
				if err != nil || len(p.BlendEnds) != 2 {
					t.Fatal(p, err)
				}
				p.BlendEnds[0].Continuity = "G1"
				p.BlendEnds[1].Continuity = "G1"
				updated, err := saved.UpdateFeature(id, p)
				// The G1 bridge has four equal coefficients of 4.
				want := 4800 + 160./3*(16./3+4)
				if err != nil || updated.Kernel.Metrics == nil || math.Abs(updated.Kernel.Metrics.Volume-want) > 1e-5 {
					t.Fatal(err, updated.Kernel)
				}
				referenceClient(t, saved).mustTool("workspace", map[string]any{"action": "undo"})
				check(*saved.State().Kernel.Metrics)
				return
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
