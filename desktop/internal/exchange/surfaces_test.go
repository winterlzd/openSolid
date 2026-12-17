package exchange

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func ruledFixture(kind string) (*cad.Document, float64, float64) {
	d := cad.NewDocument()
	ring := func(id string, r, z float64) *cad.Sketch {
		pl := cad.PlaneXY()
		pl.Origin.Z = z
		return &cad.Sketch{ID: id, Plane: pl, Entities: []*cad.Entity{{ID: id + "e", Kind: cad.EntityCircle, Pts: []cad.Vec2{cad.V2(0, 0)}, Radius: r}}}
	}
	a := ring("a", 15, 0)
	d.Sketches = []*cad.Sketch{a}
	f := &cad.Feature{ID: "x", Name: "片体", Kind: cad.FeatSurfaceExtrude, Op: "surface", SketchID: a.ID, Depth: 30}
	d.Features = []*cad.Feature{f}
	trim := func(pl string, offset float64) {
		d.Features = append(d.Features, &cad.Feature{ID: "trim", Kind: cad.FeatSurfaceTrim, Op: "surface", SourceFeature: "x", TrimPlane: pl, TrimOffset: offset})
	}
	switch kind {
	case "angle":
		a.Entities = []*cad.Entity{
			{ID: "ab", Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(0, 0), cad.V2(24, 0)}},
			{ID: "bc", Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(24, 0), cad.V2(24, 10)}},
		}
		trim("Front", 12)
		return d, 0, 34 * 18
	case "cylinder":
		return d, 0, 30 * math.Pi * 30
	case "half":
		trim("Right", 0)
		return d, 0, 15 * math.Pi * 30
	case "loft":
		d.Sketches = append(d.Sketches, ring("b", 8, 24), ring("c", 15, 48))
		f.Depth = 0
		f.Kind = cad.FeatSurfaceLoft
		f.ProfileSketchIDs = []string{"a", "b", "c"}
		return d, 0, 2 * math.Pi * 23 * 25
	case "mixed":
		c := ring("solid", 5, 4)
		c.Entities[0].Pts[0].X = 42
		d.Sketches = append(d.Sketches, c)
		d.Features = append(d.Features, &cad.Feature{ID: "body", Name: "柱", Kind: cad.FeatExtrude, Op: "boss", SketchID: c.ID, Depth: 6})
		return d, math.Pi * 25 * 6, math.Pi * 30 * 30
	}
	return transitionFixture(kind)
}

func TestSurfaceExchange(t *testing.T) {
	requireOCCT(t)
	for _, kind := range []string{
		"angle", "cylinder", "half", "loft", "mixed", "squareRound", "roundSquare", "halfSquareRound",
		"eccentric", "eccentricHalf", "doubleCone", "openHook", "doubleMiter", "twoSheets",
	} {
		for _, format := range []string{"step", "iges"} {
			t.Run(kind+"_"+format, func(t *testing.T) {
				doc, volume, area := ruledFixture(kind)
				orig := doc.Rebuild()
				if err := doc.CheckGeometryHistory(orig); err != nil {
					t.Fatal(err)
				}
				plan, err := doc.ExactHistory(orig)
				if err != nil {
					t.Fatal(err)
				}
				if kind == "loft" || kind == "angle" || kind == "twoSheets" {
					plan.OutputInFrame(cad.PlaneYZ())
				}
				var buf bytes.Buffer
				rep, err := Evaluate(plan, format, &buf)
				if err != nil {
					t.Fatal(err)
				}
				if len(buf.Bytes()) == 0 || rep.Readback == nil {
					t.Fatal("no output")
				}
				if (rep.MassProperties != nil) != (volume > 0) {
					t.Fatalf("standalone surface counted as a solid: %+v", rep.MassProperties)
				}
				if volume > 0 {
					assertRelNear(t, "solid mass without free faces", rep.MassProperties.Mass, volume*7850e-9, 1e-8)
					want := cad.V3(42, 0, 7)
					if kind == "twoSheets" {
						want = cad.V3(-7, 0, 42)
					} // YZ local output frame above
					if c := rep.MassProperties.CenterOfMass; c.Dist(want) > 1e-8 {
						t.Fatalf("solid center excluding sheets: %v, want %v", c, want)
					}
				}
				t.Log(rep.Model, *rep.Readback)
				for _, m := range []cad.ExactMetrics{rep.Model, *rep.Readback} {
					if m.SurfaceFaces < 1 || m.SurfaceFaces > m.Faces || (m.Solids > 0) != (volume > 0) {
						t.Fatal("shape type lost", m)
					}
					assertRelNear(t, "sheet area", m.SurfaceArea, area, 1e-5)
					assertRelNear(t, "solid volume", m.Volume, volume, 1e-6)
					total := area
					if volume > 0 {
						total += 2 * math.Pi * 5 * (5 + 6)
					}
					assertRelNear(t, "combined area", m.Area, total, 1e-5)
				}
				path := filepath.Join(t.TempDir(), "开放曲面."+format)
				if err = os.WriteFile(path, buf.Bytes(), 0644); err != nil {
					t.Fatal(err)
				}
				cp := cad.NewDocument()
				cp.Imported, err = Import(path, format)
				if err != nil {
					t.Fatal(err)
				}
				b := cp.Rebuild()
				if err = cp.CheckGeometryHistory(b); err != nil {
					t.Fatal("reopen", err)
				}
				loops := 0
				for _, sheet := range orig.Surfaces {
					if sheet.ConsumedBy == "" {
						loops += sheet.BoundaryLoops
					}
				}
				if len(b.Surfaces) != 1 || b.Surfaces[0].BoundaryLoops != loops || len(b.Bodies) != len(orig.Bodies) {
					t.Fatalf("lost boundary or mass %v %v %v", b.Surfaces, len(b.Bodies), orig.Surfaces)
				}
				data, err := cp.Marshal()
				if err != nil {
					t.Fatal(err)
				}
				cp, err = cad.UnmarshalDocument(data)
				if err != nil || cp.Version != 13 && cp.Version != 41 {
					t.Fatal("reopen osd", err)
				}
				if cp.Version == 41 && cp.Rebuild().SurfaceDisplay("import").FaceGroups[0].BRepArea <= 0 {
					t.Fatal("lost B-Rep face area on reopen")
				}
				if kind == "mixed" || kind == "cylinder" || kind == "doubleMiter" {
					cut := &cad.Feature{ID: "again", Kind: cad.FeatSurfaceTrim, TrimPlane: "Front", TrimOffset: 10, SourceFeature: "import"}
					wantArea := area * 2 / 3
					if kind == "doubleMiter" {
						// x ≥ 0 leaves a positive mean offset on the lower oblique end.
						cut.TrimPlane, cut.TrimOffset = "Right", 0
						wantArea = area/2 + 2*20*20*math.Tan(math.Pi/6)
					}
					b, err = cp.StageFeature(cut, false, cp.Rebuild())
					if err != nil {
						t.Fatal(err)
					}
					plan, err = cp.ExactHistory(b)
					if err != nil {
						t.Fatal(err)
					}
					rep, err = Evaluate(plan, "", nil)
					if err != nil {
						t.Fatal("retrim", err)
					}
					assertRelNear(t, "imported trim", rep.Model.SurfaceArea, wantArea, 1e-6)
					assertRelNear(t, "imported body", rep.Model.Volume, volume, 1e-6)
				}
			})
		}
	}
}
