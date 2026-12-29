package exchange

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func waveDocument() *cad.Document {
	d := cad.NewDocument()
	d.RequireExact = true
	d.Title = "原生周期波形双环"
	const n = 12
	pole := func(i int) cad.Vec3 {
		a := 2 * math.Pi / n
		r := 3 / (2 + math.Cos(a))
		t := a * float64((i+n)%n)
		return cad.V3(r*math.Cos(t), r*math.Sin(t), 5*math.Cos(2*t))
	}
	a, b, c := pole(0), pole(1), pole(-1)
	start := c.Add(a.Scale(4)).Add(b).Scale(1. / 6)
	cols := []cad.Vec3{start, a.Scale(2).Add(b).Scale(1. / 3)}
	for i := 1; i < n; i++ {
		cols = append(cols, pole(i))
	}
	cols = append(cols, c.Add(a.Scale(2)).Scale(1./3), start)
	for i, id := range []string{"wall", "cap", "inside", "base"} {
		net := &cad.SurfaceNet{DegreeU: 3, DegreeV: 1}
		if i == 0 {
			net.DegreeV = 3
		}
		for _, j := range [][]int{{0, 1, 2, 3, 4, 5, 6}, {6, 7}, {7, 8}, {8, 0}}[i] {
			r := []float64{18, 21, 21, 16, 21, 21, 18, 14, 14}[j]
			z := []float64{-10, -8, -5, 0, 5, 8, 10, 10, -10}[j]
			w := []float64{1, 1.03, 1.04, 1.02, 1.04, 1.03, 1, 1, 1}[j]
			var row [][]float64
			for _, q := range cols {
				row = append(row, []float64{q.X * r, q.Y * r, z + q.Z, w})
			}
			net.Points = append(net.Points, row)
		}
		d.Features = append(d.Features, &cad.Feature{ID: id, Name: id, Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: net})
	}
	axis := cad.V3(.012, 0, 1).Unit()
	y := cad.V3(0, 1, 0)
	d.Sketches = []*cad.Sketch{{ID: "tool", Name: "斜孔", Plane: cad.Plane{Origin: axis.Scale(-16), XDir: y.Cross(axis), YDir: y}, Hidden: true, Entities: []*cad.Entity{{ID: "bore", Kind: cad.EntityCircle, Pts: []cad.Vec2{{}}, Radius: 19}}}}
	d.Features = append(d.Features, &cad.Feature{ID: "rings", Name: "缝合实体", Kind: cad.FeatSurfaceKnit, Op: "boss", SurfaceIDs: []string{"wall", "cap", "inside", "base"}}, &cad.Feature{ID: "cut", Name: "斜切", Kind: cad.FeatExtrude, Op: "cut", SketchID: "tool", Depth: 32})
	return d
}

func TestWaveTrimSTEP(t *testing.T) {
	checkWaveTrim(t, 0, "U")
}

func TestOffsetWaveTrimSTEP(t *testing.T) {
	checkWaveTrim(t, .713, "U")
}

func TestVWaveTrimSTEP(t *testing.T) {
	checkWaveTrim(t, -1.174, "V")
}

func TestVWaveShallowSection(t *testing.T) {
	checkWaveTrim(t, .713, "V")
}

func transposeWave(d *cad.Document) {
	for _, f := range d.Features[:4] {
		n := f.Net
		rows := n.Points
		n.Points = nil
		for i := range rows[0] {
			var col [][]float64
			for _, row := range rows {
				col = append(col, row[i])
			}
			n.Points = append(n.Points, col)
		}
		n.DegreeU, n.DegreeV = n.DegreeV, n.DegreeU
		n.KnotsU, n.KnotsV = n.KnotsV, n.KnotsU
	}
}

func rotateTool(d *cad.Document, angle float64) {
	p := &d.Sketch("tool").Plane
	x, y := p.XDir, p.YDir
	p.XDir = x.Scale(math.Cos(angle)).Add(y.Scale(math.Sin(angle)))
	p.YDir = y.Scale(math.Cos(angle)).Sub(x.Scale(math.Sin(angle)))
}

func checkWaveTrim(t *testing.T, angle float64, axis string) {
	if os.Getenv("WAVE_OUTPUT") == "" {
		t.Parallel()
	}
	requireOCCT(t)
	d := waveDocument()
	if angle != 0 {
		d.Title = "错缝周期波形双环"
		rotateTool(d, angle)
	}
	marker := "." + strings.ToLower(axis) + "Loop"
	if axis == "V" {
		transposeWave(d)
		d.Title = "V 周期错缝双环"
	}
	b := d.Rebuild()
	if err := ActivatePart(d, b, nil); err != nil {
		for _, f := range d.Features {
			t.Log(f.ID, f.Error)
		}
		t.Fatal(err)
	}
	if b.Kernel.Metrics.Solids != 2 || b.Kernel.Metrics.Faces != 4 {
		t.Fatal(b.Kernel.Metrics)
	}
	t.Log("kernel", b.Kernel.Metrics)
	pieces := 1
	if angle != 0 {
		pieces = 2
	}
	if b.Kernel.Metrics.Edges != uint32(4+4*pieces) || b.Kernel.Metrics.Vertices != uint32(4*pieces) {
		t.Fatal(b.Kernel.Metrics)
	}
	var refs []cad.TrimEdge
	for _, body := range b.BodyTess {
		for _, e := range body.EdgeGroups {
			if e.Ambiguous || e.Start != e.End || !strings.Contains(string(e.ID), marker) {
				t.Fatal(e.ID)
			}
			refs = append(refs, cad.TrimEdge{EdgeTopoID: e.ID, FaceTopoID: e.FaceIDs[1]})
		}
	}
	plan, err := d.ExactHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	model := b.MeasurementModel(b.ExportPlan(plan))
	rows, err := sampleTrimEdges(model, refs)
	if err != nil {
		t.Fatal(err)
	}
	// Keep both seam endpoints valid, but substitute an interior point
	// from another closed branch. Endpoint-only matching would accept it.
	native, err := model.TrimReferences(refs)
	if err != nil || len(native) != 4 || len(native[0].Witness) < 3 || len(native[1].Witness) < 3 {
		t.Fatal("missing loop witnesses", err)
	}
	native[0].Witness[2] = native[1].Witness[2]
	if err := sampleTrimBatch(model, native, make([][]cad.TrimJet, len(native))); err == nil || !strings.Contains(err.Error(), "见证") {
		t.Fatal("cross-branch witness", err)
	} else {
		t.Log("cross-branch witness rejected", err)
	}
	chains := make([]cad.TrimChain, 2)
	var bands [4][2]float64
	for i, row := range rows {
		if row[0].PeriodicFragments != pieces {
			t.Fatal("fragment count", row[0].PeriodicFragments)
		}
		var rank int
		_, err := fmt.Sscanf(strings.Split(string(refs[i].EdgeTopoID), marker)[1], "%dof4", &rank)
		if err != nil || rank < 1 || rank > 4 || len(row) != 3073 || row[0].P.Dist(row[len(row)-1].P) > 1e-7 {
			t.Fatal(rank, err, len(row))
		}
		lo, hi := math.Inf(1), math.Inf(-1)
		for _, q := range row {
			lo = min(lo, q.P.Z)
			hi = max(hi, q.P.Z)
		}
		bands[rank-1] = [2]float64{lo, hi}
		if angle != 0 && rank == 2 {
			ref, err := model.Reference("edge", refs[i].EdgeTopoID, 0, cad.Identity4())
			if err != nil {
				t.Fatal(err)
			}
			length, err := MeasureTrimmed([]cad.TrimmedReference{ref})
			if err != nil {
				t.Fatal(err)
			}
			var chord float64
			for j := 1; j < len(row); j++ {
				chord += row[j-1].P.Dist(row[j].P)
			}
			t.Log("joined OCCT length", length.Primary, "sampled chord sum", chord)
			if math.Abs(length.Primary-chord) > .001 {
				t.Fatal("incomplete loop length")
			}
		}
		if rank == 2 || rank == 3 {
			side := rank - 2
			chains[side] = cad.TrimChain{Edges: []cad.TrimEdge{refs[i]}, Continuity: "G2", Gain: .45}
		}
	}
	t.Log("axial ranges", bands)
	for i := range 3 {
		if bands[i][1] <= bands[i+1][0] {
			t.Fatal("missing overlap")
		}
	}
	if len(rows) != 4 || len(chains[0].Edges) != 1 || len(chains[1].Edges) != 1 {
		t.Fatal("expected four loops")
	}
	saved := [2]cad.TrimEdge{chains[0].Edges[0], chains[1].Edges[0]}
	var editedArea float64
	f := &cad.Feature{ID: "wave", Name: "周期混接", Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: &cad.SurfaceNet{TrimChains: chains}}
	d.Features = append(d.Features, f)
	for trial, name := range []string{"trim-wave-g1", "trim-wave", "trim-wave-edit", "trim-wave-knot"} {
		if angle != 0 {
			name = strings.Replace(name, "wave", "wave-offset", 1)
		}
		if axis == "V" {
			name = strings.Replace(name, "wave-offset", "wave-v", 1)
			if angle == .713 {
				name = strings.Replace(name, "wave-v", "wave-v-shallow", 1)
			}
		}
		mode := "G2"
		if trial == 0 {
			mode = "G1"
		}
		if trial == 2 {
			raw, err := d.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			d, err = cad.UnmarshalDocument(raw)
			if err != nil {
				t.Fatal(err)
			}
			f = d.Feature("wave")
			d.Sketch("tool").Entities[0].Radius = 19.08
			i, j := 2, 6
			if axis == "V" {
				i, j = j, i
			}
			d.Feature("wall").Net.Points[i][j][3] = 1.08
		}
		count := 11
		if trial == 3 {
			count++
			for _, src := range d.Features[:4] {
				src.Net, err = src.Net.InsertKnot(axis, .375)
				if err != nil {
					t.Fatal(err)
				}
			}
		}
		for i := range chains {
			f.Net.TrimChains[i].Continuity = mode
		}
		b = d.Rebuild()
		s := b.Surface(f.ID)
		if s == nil {
			t.Fatal(f.Error, b.Error)
		}
		t.Log(s.Seams, s.InternalSeams)
		if got := f.Net.PeriodicFragmentCounts(); got != [2]int{pieces, pieces} {
			t.Fatal(got)
		}
		spans := len(slices.Compact(slices.Clone(f.Net.KnotsU))) - 1
		if s.TrimCorners != 0 || s.TrimKnots != [2]int{count, count} || s.MeshCheck != "periodicChartsBVH" || s.BoundaryLoops != 2 || s.InternalSeams == nil || s.InternalSeams.Samples != 33*spans {
			t.Fatal(s.TrimCorners, s.TrimKnots, s.MeshCheck)
		}
		for i, r := range saved {
			if f.Net.TrimChains[i].Edges[0] != r {
				t.Fatal("reference changed")
			}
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
		rb := out.Readback
		if rb == nil || rb.Solids != 2 || int(rb.SurfaceFaces) != s.PatchCount || math.Abs(rb.SurfaceArea-out.Model.SurfaceArea) > 1e-5 {
			t.Fatal(out)
		}
		t.Log(name, rb.SurfaceArea, s.PatchCount, spans)
		if trial == 2 {
			editedArea = rb.SurfaceArea
		}
		if trial == 3 && math.Abs(rb.SurfaceArea-editedArea) > 1e-6 {
			t.Fatal("knot insertion changed area")
		}
		checkTrimSTEP(t, buf.Bytes(), s.PatchCount, spans, 0, func(n []stepStrip, text string, pts map[string]cad.Vec3) {
			checkWaveSTEP(t, n, text, pts, mode, angle != 0, axis == "V")
		})
		if dir := os.Getenv("WAVE_OUTPUT"); dir != "" {
			raw, err := d.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			for ext, data := range map[string][]byte{".step": buf.Bytes(), ".osd": raw} {
				if err := os.WriteFile(filepath.Join(dir, name+ext), data, 0644); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if angle != 0 {
		other := -1.174
		if axis == "V" {
			other = .39
		}
		for i, delta := range []float64{-angle, other} {
			rotateTool(d, delta)
			b = d.Rebuild()
			if b.Surface(f.ID) == nil || f.Net.PeriodicFragmentCounts() != [2]int{i + 1, i + 1} {
				t.Fatal(f.Error, f.Net.PeriodicFragmentCounts())
			}
			for k, e := range saved {
				if f.Net.TrimChains[k].Edges[0] != e {
					t.Fatal("changed edge at seam transition")
				}
			}
			plan, err = d.ExactHistory(b)
			if err != nil {
				t.Fatal(err)
			}
			out, err := Evaluate(plan, "step", &bytes.Buffer{})
			if err != nil || out.Readback == nil || math.Abs(out.Readback.SurfaceArea-editedArea) > 1e-6 {
				t.Fatal("seam rotation changed area", err, out)
			}
			t.Log("rephased", f.Net.PeriodicFragmentCounts(), out.Readback.SurfaceArea)
		}
	}
	d.Sketch("tool").Entities[0].Radius = 17
	b = d.Rebuild()
	if b.Surface(f.ID) != nil || !strings.Contains(f.Error, marker) || d.Feature("cut").Error != "" {
		t.Fatal(f.Error, b.Error)
	}
	t.Log("lost loop rejected", f.Error)
}
