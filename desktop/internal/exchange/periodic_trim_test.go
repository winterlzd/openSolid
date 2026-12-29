package exchange

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Each of the four arcs lies on its own cylinder. Alternating vertex
// heights force nonplanar rims, and the second loop is rotated about Z.
func TestPeriodicSpatialTrimSTEP(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	var starts []cad.Vec3
	for i := range 8 {
		side, k := i/4, i%4
		vertex := func(j int) cad.Vec3 {
			sn, cs := math.Sincos(float64(j%4)*math.Pi/2 + .36*float64(side))
			return cad.V3(16*cs, 16*sn, 14*float64(side)+float64(1-2*(j%2))*1.5)
		}
		a, b := vertex(k), vertex(k+1)
		starts = append(starts, a)
		x := b.Sub(a).Unit()
		y := cad.V3(0, 0, 1).Cross(x).Unit()
		pl := cad.Plane{Origin: a.Add(b).Scale(.5), XDir: x, YDir: y}
		sk := &cad.Sketch{ID: fmt.Sprintf("s%d", i), Name: fmt.Sprintf("圆弧%d", i+1), Plane: pl, Hidden: true}
		r := 24 + float64(k%2)*4
		w := a.Dist(b) / 2
		p, q := cad.V2(-w, 0), cad.V2(w, 0)
		sk.Entities = []*cad.Entity{
			{ID: fmt.Sprintf("arc%d", i), Kind: cad.EntityArc, Radius: r, Pts: []cad.Vec2{cad.V2(0, math.Sqrt(r*r-w*w)), p, q}},
			{ID: fmt.Sprintf("line%d", i), Kind: cad.EntityLine, Pts: []cad.Vec2{q, p}},
		}
		d.Sketches = append(d.Sketches, sk)
		d.Features = append(d.Features, &cad.Feature{ID: fmt.Sprintf("solid%d", i), Name: fmt.Sprintf("支撑%d", i+1), Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 2, Reverse: side == 0})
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
		for _, e := range body.EdgeGroups {
			if e.CurveKind != "arc" || min(e.Start.Dist(starts[i]), e.End.Dist(starts[i])) > 1e-6 {
				continue
			}
			for _, id := range e.FaceIDs {
				if strings.Contains(string(id), "side:") {
					refs = append(refs, cad.TrimEdge{EdgeTopoID: e.ID, FaceTopoID: id})
				}
			}
		}
	}
	if len(refs) != 8 {
		t.Fatal(len(b.BodyTess), refs)
	}
	jets, err := sampleTrimEdges(b.MeasurementModel(b.ExportPlan(plan)), refs)
	if err != nil {
		t.Fatal(err)
	}
	for i, row := range jets {
		refs[i].Reverse = row[0].P.Dist(starts[i]) > 1e-6
	}
	f := &cad.Feature{ID: "periodic", Name: "扭转闭环混接", Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: &cad.SurfaceNet{TrimChains: []cad.TrimChain{{Edges: refs[:4], Continuity: "G2", Gain: .6}, {Edges: refs[4:], Continuity: "G2", Gain: .6}}}}
	d.Title = "空间扭转闭环"
	d.Features = append(d.Features, f)
	var before float64
	for phase, radius := range []float64{24, 26, 26} {
		// Move the parameter cut to the next corner on both rims. This
		// must preserve the surface even though patch boundaries move.
		if phase == 2 {
			for _, chain := range f.Net.TrimChains {
				edges := chain.Edges
				first := edges[0]
				copy(edges, edges[1:])
				edges[len(edges)-1] = first
			}
		}
		arc := d.Sketches[0].Entities[0]
		arc.Radius = radius
		arc.Pts[0].Y = math.Sqrt(radius*radius - arc.Pts[1].X*arc.Pts[1].X)
		b = d.Rebuild()
		s := b.Surface(f.ID)
		if s == nil || s.MeshCheck != "periodicChartsBVH" || s.BoundaryLoops != 2 || s.TrimCorners != 4 {
			t.Fatal(f.Error, b.Error, s)
		}
		plan, err = d.ExactHistory(b)
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		out, err := Evaluate(plan, "step", &buf)
		if err != nil {
			t.Fatal(err)
		}
		if out.Readback == nil || out.Readback.Solids != 8 || int(out.Readback.SurfaceFaces) != s.PatchCount || !(math.Abs(out.Model.SurfaceArea-out.Readback.SurfaceArea) <= 1e-5) {
			t.Fatal(out)
		}
		delta := math.Abs(before - out.Readback.SurfaceArea)
		if phase == 1 && delta < .001 || phase == 2 && delta > 1e-5 {
			t.Fatalf("phase %d area change %.12g", phase, delta)
		}
		before = out.Readback.SurfaceArea
		t.Logf("radius %.1f, %d patches, %d loops, STEP %.9f, seams %+v", radius, s.PatchCount, s.BoundaryLoops, before, s.Seams)
		if radius == 24 {
			raw, err := d.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			d, b, err = cad.OpenDocument(raw)
			if err != nil {
				t.Fatal(err)
			}
			f = d.Feature("periodic")
			if f == nil || b.Surface(f.ID) == nil {
				t.Fatal(b.Error)
			}
		}
	}
}
