package exchange

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The open chain follows a circular rim into a generator on the same
// cylinder. Their conormals are perpendicular, and the common oblique
// crossing has nonzero normal curvature on both sides of the corner.
func TestSpatialCylinderCornerSTEP(t *testing.T) { checkCylinderBridge(t, false) }
func TestWrappedOpenTrimSTEP(t *testing.T)       { checkCylinderBridge(t, true) }

func checkCylinderBridge(t *testing.T, wrapped bool) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	for i := range 2 {
		pl := planeZ(5 * float64(i))
		pl.Origin.X = -5 * float64(i)
		if wrapped {
			pl.Origin.X = 0
		}
		sk := &cad.Sketch{ID: fmt.Sprintf("s%d", i), Plane: pl}
		a, b := cad.V2(20, 0), cad.V2(0, 20)
		if wrapped {
			b = cad.V2(0, -20)
		}
		sk.Entities = []*cad.Entity{
			{ID: fmt.Sprintf("a%d", i), Kind: cad.EntityArc, Radius: 20, Pts: []cad.Vec2{{}, a, b}},
			{ID: fmt.Sprintf("b%d", i), Kind: cad.EntityLine, Pts: []cad.Vec2{b, {}}},
			{ID: fmt.Sprintf("c%d", i), Kind: cad.EntityLine, Pts: []cad.Vec2{{}, a}},
		}
		if !wrapped {
			sk.Entities[2] = &cad.Entity{ID: fmt.Sprintf("c%d", i), Kind: cad.EntityArc, Radius: math.Sqrt(200), Pts: []cad.Vec2{cad.V2(10, 10), {}, a}}
		}
		d.Sketches = append(d.Sketches, sk)
		d.Features = append(d.Features, &cad.Feature{ID: fmt.Sprintf("solid%d", i), SketchID: sk.ID, Depth: 3, Op: "boss", Kind: cad.FeatExtrude})
	}
	b := d.Rebuild()
	if err := ActivatePart(d, b, nil); err != nil {
		t.Fatal(err)
	}
	plan, err := d.ExactHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	var refs []cad.TrimEdge
	for i, body := range b.BodyTess {
		var arc, line, lead cad.EdgeGroup
		for _, e := range body.EdgeGroups {
			if e.CurveKind == "arc" && math.Abs(e.Start.Z-float64(3+5*i)) < 1e-6 {
				if e.Center.Y > 5 {
					lead = e
				} else {
					arc = e
				}
			}
			if math.Abs(math.Abs(e.Start.Y)-20) < 1e-6 && math.Abs(math.Abs(e.End.Y)-20) < 1e-6 && e.Start.Z != e.End.Z {
				line = e
			}
		}
		if arc.ID == "" || line.ID == "" {
			t.Fatal("missing cylinder edges", arc.ID, line.ID)
		}
		if !wrapped {
			for _, id := range lead.FaceIDs {
				if !strings.Contains(string(id), "cap") {
					refs = append(refs, cad.TrimEdge{EdgeTopoID: lead.ID, FaceTopoID: id})
				}
			}
		}
		for _, id := range arc.FaceIDs {
			if id == line.FaceIDs[0] || id == line.FaceIDs[1] {
				refs = append(refs, cad.TrimEdge{EdgeTopoID: arc.ID, FaceTopoID: id}, cad.TrimEdge{EdgeTopoID: line.ID, FaceTopoID: id})
			}
		}
	}
	count := 3
	if wrapped {
		count = 2
	}
	if len(refs) != 2*count {
		t.Fatal(refs)
	}
	jets, err := sampleTrimEdges(b.MeasurementModel(b.ExportPlan(plan)), refs)
	if err != nil {
		t.Fatal(err)
	}
	chains := make([]cad.TrimChain, 2)
	for i := range 2 {
		k := (i+1)*count - 2
		if !wrapped {
			refs[k-1].Reverse = jets[k-1][0].P.X > 10
		}
		refs[k].Reverse = jets[k][0].P.Y > 19
		refs[k+1].Reverse = jets[k+1][0].P.Z < float64(5*i+1)
		if math.Abs(math.Abs(jets[k][128].Along)-.05) > 1e-9 || math.Abs(jets[k][128].K) > 1e-9 || math.Abs(math.Abs(jets[k+1][128].K)-.05) > 1e-9 {
			t.Fatal(jets[k][128], jets[k+1][128])
		}
		chains[i] = cad.TrimChain{Continuity: "G2", Gain: .65, Edges: refs[count*i : count*(i+1)]}
		if wrapped {
			chains[i].Edges = chains[i].Edges[:1]
			chains[i].Edges[0].Reverse = false
			if jets[2*i][128].P.X >= 0 {
				t.Fatal("expected major arc")
			}
		}
	}
	f := &cad.Feature{ID: "spatial", Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: &cad.SurfaceNet{TrimChains: chains}}
	d.Features = append(d.Features, f)
	for _, depth := range []float64{3, 2.5} {
		d.Features[0].Depth = depth
		b = d.Rebuild()
		s := b.Surface(f.ID)
		if s == nil || s.MeshCheck != "localChartsBVH" || (!wrapped && s.TrimCorners != 2) || (wrapped && (s.TrimCorners != 0 || s.BoundaryLoops != 1)) {
			t.Fatal(f.Error, b.Error, s)
		}
		if !wrapped {
			// Independently recover the crossing at the rim/generator vertex
			// from its quintic Bézier poles. At 45° Euler's formula gives
			// half the circumferential curvature, directed toward the axis.
			found := false
			for j, p := range f.Net.Points[0] {
				if cad.V3(p[0], p[1], p[2]).Dist(cad.V3(0, 20, depth)) > 1e-8 {
					continue
				}
				pole := func(i int) cad.Vec3 { q := f.Net.Points[i][j]; return cad.V3(q[0], q[1], q[2]) }
				v := pole(1).Sub(pole(0)).Scale(5)
				acc := pole(2).Sub(pole(1).Scale(2)).Add(pole(0)).Scale(20)
				if v.Unit().Dist(cad.V3(-1, 0, 1).Unit()) > 1e-8 || math.Abs(acc.Y/v.Dot(v)+.025) > 1e-8 {
					t.Fatal(v, acc)
				}
				t.Logf("oblique cylinder curvature %.10f/mm", acc.Y/v.Dot(v))
				found = true
			}
			if !found {
				t.Fatal("missing rim/generator vertex")
			}
		}
		plan, err := d.ExactHistory(b)
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		out, err := Evaluate(plan, "step", &buf)
		if err != nil {
			t.Fatal(err)
		}
		if out.Readback == nil || out.Readback.Solids != 2 || int(out.Readback.SurfaceFaces) != s.PatchCount || math.Abs(out.Readback.SurfaceArea-out.Model.SurfaceArea) > 1e-5 {
			t.Fatal(out)
		}
		t.Logf("depth %g, %d patches, STEP %.9f, seams %+v", depth, s.PatchCount, out.Readback.SurfaceArea, s.Seams)
		if wrapped && math.Abs(out.Readback.SurfaceArea-30*math.Pi*(8-depth)) > 1e-4 {
			t.Fatal(out.Readback.SurfaceArea)
		}
		if depth == 3 {
			raw, err := d.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			d, b, err = cad.OpenDocument(raw)
			if err != nil {
				t.Fatal(err)
			}
			f = d.Feature("spatial")
			if f == nil || b.Surface(f.ID) == nil {
				t.Fatal("failed to reopen", b.Error)
			}
		}
	}
}
