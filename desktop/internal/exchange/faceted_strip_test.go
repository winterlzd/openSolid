package exchange

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The six rows elevate a linear extrusion to degree five, as on an
// uncurved G2 bridge. Every fold must remain a crease of the display
// mesh, without inserting physical faces or replacing the exact surface.
func TestNativeFacetedStripDisplay(t *testing.T) {
	requireOCCT(t)
	for _, name := range []string{"u", "v", "clipped", "bowed"} {
		t.Run(name, func(t *testing.T) {
			const spans = 4
			net := &cad.SurfaceNet{DegreeU: 1, DegreeV: 5}
			for j := range 6 {
				var row [][]float64
				for i := range spans + 1 {
					y := float64(i % 2)
					if name == "bowed" && j == 2 {
						y += 2
					}
					row = append(row, []float64{2 * float64(i), y, float64(j)})
				}
				net.Points = append(net.Points, row)
			}
			if name == "v" {
				p := net.Points
				net = &cad.SurfaceNet{DegreeU: 5, DegreeV: 1}
				for i := range spans + 1 {
					var row [][]float64
					for j := range 6 {
						row = append(row, p[j][i])
					}
					net.Points = append(net.Points, row)
				}
			}
			d := cad.NewDocument()
			d.Features = []*cad.Feature{{ID: "strip", Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: net}}
			if name == "clipped" {
				d.Features = append(d.Features, &cad.Feature{ID: "trim", Kind: cad.FeatSurfaceTrim, Op: "surface", SourceFeature: "strip", TrimPlane: "Front", TrimOffset: 2.5})
			}
			plan, err := d.ExactHistory(d.Rebuild())
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			report, err := Evaluate(plan, "step", &out)
			if err != nil || report.Readback == nil || report.Readback.SurfaceFaces != 1 {
				t.Fatal("STEP", report, err)
			}
			path := filepath.Join(t.TempDir(), name+".step")
			if err = os.WriteFile(path, out.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			cp := cad.NewDocument()
			cp.Imported, err = Import(path, "step")
			if err != nil {
				t.Fatal("import", err)
			}
			b := cp.Rebuild()
			if err = cp.CheckGeometryHistory(b); err != nil {
				t.Fatal(err)
			}
			mesh := b.SurfaceDisplay("import")
			if mesh == nil || len(mesh.FaceGroups) != 1 || len(b.Surfaces) != 1 || b.Surfaces[0].BoundaryLoops != 1 {
				t.Fatal("changed topology", b.Error)
			}
			t.Log("triangles", mesh.Triangles, "area", mesh.Area, "B-Rep", mesh.FaceGroups[0].BRepArea)
			assertRelNear(t, "preserved face area", mesh.FaceGroups[0].BRepArea, report.Readback.SurfaceArea, 1e-6)
			var minZ, maxZ, maxY = math.Inf(1), math.Inf(-1), math.Inf(-1)
			for i := 0; i < len(mesh.Positions); i += 3 {
				p := mesh.Positions[i : i+3]
				minZ, maxZ, maxY = min(minZ, p[2]), max(maxZ, p[2]), max(maxY, p[1])
			}
			switch name {
			case "bowed":
				if !(maxY > 1.25) {
					t.Fatal("flattened a curved surface", maxY)
				}
			case "clipped":
				if math.Abs(maxZ-minZ-2.5) > 1e-6 {
					t.Fatal("lost a trim", minZ, maxZ)
				}
			default:
				if mesh.Triangles != 2*spans {
					t.Fatal("expected one quad per fold", mesh.Triangles)
				}
				assertRelNear(t, "exact planar spans", mesh.Area, 5*spans*math.Sqrt(5), 1e-9)
				for i := 0; i < len(mesh.Positions); i += 9 {
					p := mesh.Positions[i : i+9]
					u := cad.V3(p[3]-p[0], p[4]-p[1], p[5]-p[2])
					v := cad.V3(p[6]-p[0], p[7]-p[1], p[8]-p[2])
					n := u.Cross(v).Unit()
					if math.Abs(math.Abs(n.Y)-2/math.Sqrt(5)) > 1e-9 || math.Abs(n.Z) > 1e-9 {
						t.Fatal("triangle straddles a crease", n, p)
					}
				}
			}
		})
	}
}
