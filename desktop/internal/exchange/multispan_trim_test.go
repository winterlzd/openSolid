package exchange

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

const sectors = 4

// Each sector carries four cubic spans in azimuth. The rational meridian
// has four spans and two lobes separated by a waist below the cutter.
func doubleLobe() []*cad.Feature {
	var features []*cad.Feature
	knit := &cad.Feature{ID: "rings", Name: "缝合实体", Kind: cad.FeatSurfaceKnit, Op: "boss"}
	pole := func(i int) cad.Vec3 {
		a := math.Pi / float64(2*sectors)
		r := 3 / (2 + math.Cos(a))
		t := a * float64((i+4*sectors)%(4*sectors))
		return cad.V3(r*math.Cos(t), r*math.Sin(t), 0)
	}
	knot := func(i int) cad.Vec3 { return pole(i - 1).Add(pole(i).Scale(4)).Add(pole(i + 1)).Scale(1. / 6) }
	for _, rows := range [][]int{{0, 1, 2, 3, 4, 5, 6}, {6, 7}, {7, 8}, {8, 0}} {
		for i := range sectors {
			a, b, c, d, e := pole(4*i), pole(4*i+1), pole(4*i+2), pole(4*i+3), pole(4*i+4)
			cols := []cad.Vec3{knot(4 * i), a.Scale(2).Add(b).Scale(1. / 3), b, c, d, d.Add(e.Scale(2)).Scale(1. / 3), knot(4*i + 4)}
			degree := 1
			if len(rows) == 7 {
				degree = 3
			}
			net := &cad.SurfaceNet{DegreeU: 3, DegreeV: degree}
			for _, j := range rows {
				r := []float64{18, 21, 21, 16, 21, 21, 18, 14, 14}[j]
				z := []float64{-10, -8, -5, 0, 5, 8, 10, 10, -10}[j]
				w := []float64{1, 1.03, 1.04, 1.02, 1.04, 1.03, 1, 1, 1}[j]
				var row [][]float64
				for _, q := range cols {
					row = append(row, []float64{q.X * r, q.Y * r, z, w})
				}
				net.Points = append(net.Points, row)
			}
			id := fmt.Sprintf("wall%d_%d", rows[0], i)
			knit.SurfaceIDs = append(knit.SurfaceIDs, id)
			features = append(features, &cad.Feature{ID: id, Name: fmt.Sprintf("有理片%d-%d", rows[0], i), Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: net})
		}
	}
	return append(features, knit)
}

func TestMultiSpanTrimSTEP(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	d.Title = "四分支有理曲面混接"
	d.Features = doubleLobe()
	axis := cad.V3(.018, 0, 1).Unit()
	y := cad.V3(0, 1, 0)
	d.Sketches = []*cad.Sketch{{ID: "tool", Name: "斜孔", Plane: cad.Plane{Origin: axis.Scale(-12), XDir: y.Cross(axis), YDir: y}, Hidden: true, Entities: []*cad.Entity{{ID: "bore", Kind: cad.EntityCircle, Pts: []cad.Vec2{{}}, Radius: 19}}}}
	d.Features = append(d.Features, &cad.Feature{ID: "cut", Name: "斜切", Kind: cad.FeatExtrude, Op: "cut", SketchID: "tool", Depth: 24})
	b := d.Rebuild()
	if err := ActivatePart(d, b, nil); err != nil {
		t.Fatal(err, b.Error, d.Feature("rings").Error, d.Feature("cut").Error)
	}
	if b.Kernel.Metrics.Solids != 2 || b.Kernel.Metrics.Faces != 10 {
		t.Fatal(b.Kernel.Metrics)
	}
	var refs []cad.TrimEdge
	for _, body := range b.BodyTess {
		for _, e := range body.EdgeGroups {
			if strings.Contains(string(e.ID), "of4.") {
				refs = append(refs, cad.TrimEdge{EdgeTopoID: e.ID, FaceTopoID: e.FaceIDs[1]})
			}
		}
	}
	if len(refs) != 4*sectors {
		t.Fatal(len(refs), b.BodyTess[0].EdgeGroups[0].ID)
	}
	p, err := d.ExactHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	m := b.MeasurementModel(b.ExportPlan(p))
	rows, err := sampleTrimEdges(m, refs)
	if err != nil {
		t.Fatal(err)
	}
	chains := make([]cad.TrimChain, 2)
	for i := range chains {
		chains[i] = cad.TrimChain{Continuity: "G2", Gain: .45, Edges: make([]cad.TrimEdge, sectors)}
	}
	var ranks [4]int
	for i, row := range rows {
		a := row[len(row)/2].P
		rank := 0
		for _, z := range []float64{-6, 0, 6} {
			if a.Z > z {
				rank++
			}
		}
		if !strings.Contains(string(refs[i].EdgeTopoID), fmt.Sprintf(".axial%dof4.", rank+1)) || len(row) != 1025 {
			t.Fatal(i, len(row), refs[i])
		}
		ranks[rank]++
		for k, q := range row {
			if q.SupportKnot != (k > 0 && k < 1024 && k%256 == 0) {
				t.Fatal(i, k)
			}
		}
		if math.Abs(a.Z) > 6 {
			continue
		}
		side := 0
		if a.Z > 0 {
			side = 1
		}
		k := (int(math.Floor(math.Atan2(a.Y, a.X)*sectors/(2*math.Pi))) + sectors) % sectors
		r := refs[i]
		r.Reverse = row[0].P.Cross(row[len(row)-1].P).Z < 0
		chains[side].Edges[k] = r
	}
	if ranks != [4]int{4, 4, 4, 4} {
		t.Fatal(ranks)
	}
	t.Log("four ordered branches per support", ranks)
	saved := [2][]cad.TrimEdge{slices.Clone(chains[0].Edges), slices.Clone(chains[1].Edges)}
	var previous float64
	f := &cad.Feature{ID: "multi", Name: "多跨有理混接", Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: &cad.SurfaceNet{TrimChains: chains}}
	d.Features = append(d.Features, f)
	for trial, mode := range []string{"G1", "G2", "G2", "G2"} {
		if trial == 2 {
			raw, err := d.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			d, err = cad.UnmarshalDocument(raw)
			if err != nil {
				t.Fatal(err)
			}
			f = d.Feature("multi")
			d.Feature("wall0_0").Net.Points[2][3][0] += .12
		}
		if trial == 3 {
			d.Feature("wall0_0").Net.Points[2][3][3] = 1.09
		}
		for i := range chains {
			f.Net.TrimChains[i].Continuity = mode
		}
		b = d.Rebuild()
		s := b.Surface(f.ID)
		if s == nil {
			t.Fatal(f.Error, b.Error)
		}
		t.Log(mode, s.PatchCount, s.TrimCorners, s.Seams, s.InternalSeams)
		knots := slices.Compact(slices.Clone(f.Net.KnotsU))
		spans := len(knots) - 1
		for k := range 17 {
			if !slices.Contains(knots, float64(k)/16) {
				t.Fatal("missing support knot", k)
			}
		}
		if s.TrimCorners != 0 || s.MeshCheck != "periodicChartsBVH" || s.BoundaryLoops != 2 || s.InternalSeams == nil || s.InternalSeams.Samples != 33*spans || len(s.Seams) != 2 {
			t.Fatal(s.InternalSeams)
		}
		for i, seam := range s.Seams {
			if !slices.Equal(saved[i], f.Net.TrimChains[i].Edges) || seam.Samples != 65*spans || !(seam.MaxGap <= 1e-6 && seam.MaxNormalAngleDeg <= 1e-4 && (mode == "G1" || seam.MaxCurvatureJump <= 1e-6)) {
				t.Fatal(i, seam)
			}
		}
		p, err := d.ExactHistory(b)
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		out, err := Evaluate(p, "step", &buf)
		if err != nil {
			t.Fatal(err)
		}
		rb := out.Readback
		if rb == nil || rb.Solids != 2 || int(rb.SurfaceFaces) != s.PatchCount || math.Abs(out.Model.SurfaceArea-rb.SurfaceArea) > 1e-5 || math.Abs(previous-rb.SurfaceArea) < .01 {
			t.Fatal(out)
		}
		previous = rb.SurfaceArea
		t.Logf("trial %d STEP area %.9f", trial, previous)
		checkTrimSTEP(t, buf.Bytes(), s.PatchCount, spans, 0, func(nets []stepStrip, text string, pts map[string]cad.Vec3) { checkMultiSTEP(t, nets, text, pts, mode) })
	}
	d.Sketch("tool").Entities[0].Radius = 17
	b = d.Rebuild()
	if b.Surface(f.ID) != nil || f.Error == "" || d.Feature("cut").Error != "" {
		t.Fatal("lost branch", f.Error, b.Error)
	}
	t.Log("branch loss rejected", f.Error)
}
