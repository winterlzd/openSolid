package exchange

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// A rotating radial lobe crosses the bore twice at every height. Each
// intersection runs from one end cap to the other on a distinct spiral.
func windingDocument() *cad.Document {
	return spiralDocument(5, false)
}

func spiralDocument(degree int, fold bool) *cad.Document {
	return spiralWall(degree, fold, 0)
}

func spiralWall(degree int, fold bool, harmonic float64) *cad.Document {
	return spiralProfile(degree, fold, harmonic, false)
}

func spiralProfile(degree int, fold bool, harmonic float64, early bool) *cad.Document {
	d := waveDocument()
	d.Title = "双圈斜切螺旋壁"
	wall := d.Feature("wall").Net
	wall.Points = nil
	wall.DegreeV = degree
	for j := range 15 {
		z := float64(j-7) * 1.8
		phase := float64(j-7)*math.Pi/3 + .37
		if fold && harmonic != 0 && !early {
			phase = []float64{-7, -6, -5, -4, -3, -2, -1, 0, 1, 2, 3, 4, 4.5, 4.15, 4.3500000000000005}[j]*math.Pi/3 + .37
		} else if fold {
			phase = []float64{-7, -6, -5, -4, -3, -2, -1.35, -1.7, -2.2, -1.8, -.9, .1, 1.1, 2.1, 3.1}[j]*math.Pi/3 + .37
		}
		pole := func(i int) cad.Vec3 {
			a := float64(i) * math.Pi / 6
			bump := harmonic * math.Cos(2*a+.8) * math.Exp(-float64((j-7)*(j-7))/4)
			if early {
				bump = harmonic * math.Cos(2*a+.8+2*math.Pi/3) * math.Exp(-float64((j-3)*(j-3))/2)
			}
			r := (19 + 2.5*math.Cos(a-phase) + bump) * 3 / (2 + math.Cos(math.Pi/6))
			return cad.V3(r*math.Cos(a), r*math.Sin(a), z)
		}
		a, b, c := pole(0), pole(1), pole(-1)
		start := c.Add(a.Scale(4)).Add(b).Scale(1. / 6)
		cols := []cad.Vec3{start, a.Scale(2).Add(b).Scale(1. / 3)}
		for i := 1; i < 12; i++ {
			cols = append(cols, pole(i))
		}
		cols = append(cols, c.Add(a.Scale(2)).Scale(1./3), start)
		var row [][]float64
		for _, p := range cols {
			row = append(row, []float64{p.X, p.Y, p.Z, 1 + .02*math.Cos(phase)})
		}
		wall.Points = append(wall.Points, row)
	}
	inside := d.Feature("inside").Net.Points
	for i, row := range inside {
		for _, p := range row {
			p[2] = wall.Points[14-14*i][0][2]
		}
	}
	d.Feature("cap").Net.Points = [][][]float64{wall.Points[14], inside[0]}
	d.Feature("base").Net.Points = [][][]float64{inside[1], wall.Points[0]}
	rotateTool(d, .35)
	transposeWave(d)
	return d
}

// A localized second harmonic produces a pair of axial extrema on only
// one rail. Its companion still advances from cap to cap monotonically.
func axialDocument() *cad.Document {
	d := spiralWall(5, false, 1.7)
	d.Title = "轴向回折斜切螺旋壁"
	return d
}

func TestUWindingReferences(t *testing.T) {
	checkWindingReferences(t, windingDocument(), true, [2]int{9729, 9729}, 0, 0)
}

func TestUAxialReferences(t *testing.T) {
	checkWindingReferences(t, axialDocument(), true, [2]int{10753, 9729}, 2, 0)
}

func alternatingDocument() *cad.Document {
	d := spiralWall(5, true, 1.7)
	d.Title = "轴向与周向交替回折"
	return d
}

// Move the two folds away from the cap to exercise both periodic axes
// and opposite windings on the same geometry.
func TestAlternatingReferences(t *testing.T) {
	for _, u := range []bool{true, false} {
		checkWindingReferences(t, spiralProfile(5, true, 1.4, true), u, [2]int{9217, 8705}, 2, 2)
	}
}

func checkWindingReferences(t *testing.T, d *cad.Document, u bool, samples [2]int, wantTurns, phase int) {
	requireOCCT(t)
	axis := ".vWind"
	if u {
		transposeWave(d)
		axis = ".uWind"
	}
	var forward [][]cad.TrimJet
	for _, reverse := range []bool{false, true} {
		if reverse {
			for _, f := range d.Features[:4] {
				if !u {
					slices.Reverse(f.Net.Points)
					continue
				}
				for _, row := range f.Net.Points {
					slices.Reverse(row)
				}
			}
		}
		b := d.Rebuild()
		if err := ActivatePart(d, b, nil); err != nil {
			t.Fatal(err)
		}
		var refs []cad.TrimEdge
		for _, body := range b.BodyTess {
			for _, e := range body.EdgeGroups {
				if strings.Contains(string(e.ID), axis) {
					t.Log(e.ID)
					sign := ".+"
					if reverse {
						sign = ".-"
					}
					wind := "2"
					if phase > 0 && len(refs) == 0 {
						wind = "1"
					}
					if !strings.HasSuffix(string(e.ID), sign+wind) {
						t.Fatal(e.ID)
					}
					refs = append(refs, cad.TrimEdge{EdgeTopoID: e.ID, FaceTopoID: e.FaceIDs[1]})
				}
			}
		}
		if len(refs) != 2 {
			t.Fatal(refs)
		}
		plan, err := d.ExactHistory(b)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := sampleTrimEdges(b.MeasurementModel(b.ExportPlan(plan)), refs)
		if err != nil {
			t.Fatal(err)
		}
		if !reverse {
			forward = rows
		}
		for i, r := range rows {
			if len(r) != samples[i] || r[0].PhaseTurns != phase || r[0].AxialTurns != [2]int{wantTurns, 0}[i] || r[0].PeriodicFragments != 5 {
				t.Fatal(len(r), r[0])
			}
			if reverse && phase > 0 {
				for _, k := range []int{0, len(r) - 1} {
					if r[k].P.Dist(forward[i][k].P) > 1e-6 {
						t.Fatal("winding changed endpoint", i, k)
					}
				}
				t.Log(axis, i, len(r), r[0].AxialTurns, r[0].PhaseTurns)
			}
		}
	}
}

func TestWindingTrim(t *testing.T) {
	if os.Getenv("WAVE_OUTPUT") == "" {
		t.Parallel()
	}
	requireOCCT(t)
	d := windingDocument()
	b := d.Rebuild()
	if err := ActivatePart(d, b, nil); err != nil {
		for _, f := range d.Features {
			t.Log(f.ID, f.Error)
		}
		t.Fatal(err)
	}
	t.Log(b.Kernel.Metrics)
	var refs []cad.TrimEdge
	for _, body := range b.BodyTess {
		for _, e := range body.EdgeGroups {
			if strings.Contains(string(e.ID), "cut:") && strings.Contains(string(e.ID), "wall:") {
				t.Log(e.ID, len(e.Points), e.Start, e.End)
				refs = append(refs, cad.TrimEdge{EdgeTopoID: e.ID, FaceTopoID: e.FaceIDs[1]})
			}
		}
	}
	if len(refs) != 2 || b.Kernel.Metrics.Solids != 1 {
		t.Fatal(refs)
	}
	plan, err := d.ExactHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	m := b.MeasurementModel(b.ExportPlan(plan))
	rows, err := sampleTrimEdges(m, refs)
	if err != nil {
		t.Fatal(err)
	}
	f := &cad.Feature{ID: "spiral", Name: "螺旋混接", Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: &cad.SurfaceNet{}}
	for i, row := range rows {
		var angle float64
		for k := 1; k < len(row); k++ {
			a, b := row[k-1].P, row[k].P
			angle += math.Atan2(a.X*b.Y-a.Y*b.X, a.X*b.X+a.Y*b.Y)
		}
		t.Log("turns", angle/(2*math.Pi), "fragments", row[0].PeriodicFragments, "samples", len(row))
		if angle < 4*math.Pi || row[0].PeriodicFragments != 5 || !strings.Contains(string(refs[i].EdgeTopoID), ".vWind") {
			t.Fatal(refs[i])
		}
	}
	native, err := m.TrimReferences(refs)
	if err != nil {
		t.Fatal(err)
	}
	native[0].Witness[2] = native[1].Witness[2]
	if err := sampleTrimBatch(m, native, make([][]cad.TrimJet, 2)); err == nil || !strings.Contains(err.Error(), "见证") {
		t.Fatal(err)
	}
	for _, r := range refs {
		f.Net.TrimChains = append(f.Net.TrimChains, cad.TrimChain{Edges: []cad.TrimEdge{r}, Continuity: "G2", Gain: .15})
	}
	d.Features = append(d.Features, f)
	for trial, name := range []string{"trim-wind-g1", "trim-wind", "trim-wind-edit"} {
		if trial == 2 {
			raw, err := d.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			d, err = cad.UnmarshalDocument(raw)
			if err != nil {
				t.Fatal(err)
			}
			f = d.Feature("spiral")
			d.Sketch("tool").Entities[0].Radius = 19.02
			d.Feature("wall").Net.Points[6][7][3] += 0.01
		}
		mode := "G2"
		if trial == 0 {
			mode = "G1"
		}
		for i := range refs {
			f.Net.TrimChains[i].Continuity = mode
		}
		b = d.Rebuild()
		s := b.Surface(f.ID)
		if s == nil {
			t.Fatal(f.Error, b.Error)
		}
		t.Log(s.Seams, s.InternalSeams, s.TrimKnots)
		for i, r := range refs {
			if f.Net.TrimChains[i].Edges[0] != r {
				t.Fatal("changed branch")
			}
		}
		spans := len(slices.Compact(slices.Clone(f.Net.KnotsU))) - 1
		if s.TrimCorners != 0 || s.InternalSeams == nil || s.InternalSeams.Samples != 33*(spans-1) || s.TrimKnots != [2]int{37, 37} || f.Net.PeriodicFragmentCounts() != [2]int{5, 5} {
			t.Fatal(s.TrimCorners, spans, s.TrimKnots, f.Net.PeriodicFragmentCounts())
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
		if rb == nil || rb.Solids != 1 || int(rb.SurfaceFaces) != s.PatchCount || math.Abs(rb.SurfaceArea-out.Model.SurfaceArea) > 1e-5 {
			t.Fatal(out)
		}
		t.Log(name, rb.SurfaceArea, s.PatchCount, spans)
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
		checkStripSTEP(t, buf.Bytes(), s.PatchCount, spans, 0, false, func(n []stepStrip, text string, pts map[string]cad.Vec3) {
			checkPeriodicSTEP[[15]stepPole](t, n, text, pts, mode, false, true, true)
		})
	}
}

func TestAxialTrim(t *testing.T)       { checkSpiralFit(t, 5, false, true, 19, "G2") }
func TestAlternatingTrim(t *testing.T) { checkSpiralFit(t, 5, true, true, 19, "G2") }
func TestAlternatingG1(t *testing.T)   { checkSpiralFit(t, 5, true, true, 19, "G1") }
func TestAxialG1(t *testing.T)         { checkSpiralFit(t, 5, false, true, 19, "G1") }
func TestFoldTrim(t *testing.T)        { checkSpiralFit(t, 5, true, false, 19, "G2") }
func TestFoldG1(t *testing.T)          { checkSpiralFit(t, 5, true, false, 19, "G1") }
func TestCubicTrim(t *testing.T)       { checkSpiralFit(t, 3, false, false, 19, "G2") }
func TestSmallTrim(t *testing.T)       { checkSpiralFit(t, 5, false, false, 18, "G2") }

func checkSpiralFit(t *testing.T, degree int, fold, axial bool, radius float64, mode string) {
	checkSpiralChart(t, degree, fold, axial, radius, mode, false, false)
}

func mainChart(u, reverse bool) *cad.Document {
	d := alternatingDocument()
	if u {
		transposeWave(d)
	}
	if reverse {
		for _, f := range d.Features[:4] {
			if u {
				for _, r := range f.Net.Points {
					slices.Reverse(r)
				}
			} else {
				slices.Reverse(f.Net.Points)
			}
		}
	}
	return d
}

func editSpiral(d *cad.Document, u, reverse bool) {
	d.Sketch("tool").Entities[0].Radius += .01
	row, col := 6, 7
	if reverse {
		p := d.Feature("wall").Net.Points
		n := len(p)
		if u {
			n = len(p[0])
		}
		row = n - 1 - row
	}
	if u {
		row, col = col, row
	}
	d.Feature("wall").Net.Points[row][col][3] += .002
}

func TestMainCharts(t *testing.T) {
	checkMainCharts(t, "G2")
}

func TestMainChartsG1(t *testing.T) { checkMainCharts(t, "G1") }

func checkMainCharts(t *testing.T, mode string) {
	for _, chart := range []string{"U+", "U-", "V-", "V+"} {
		t.Run(chart, func(t *testing.T) { checkSpiralChart(t, 5, true, true, 19, mode, chart[0] == 'U', chart[1] == '-') })
	}
}

func checkSpiralChart(t *testing.T, degree int, fold, axial bool, radius float64, mode string, u, reverse bool) {
	if os.Getenv("WAVE_OUTPUT") == "" {
		t.Parallel()
	}
	requireOCCT(t)
	var d *cad.Document
	if axial && fold {
		d = mainChart(u, reverse)
	} else if axial {
		d = axialDocument()
	} else {
		d = spiralDocument(degree, fold)
	}
	d.Sketch("tool").Entities[0].Radius = radius
	b := d.Rebuild()
	if err := ActivatePart(d, b, nil); err != nil {
		t.Fatal(err)
	}
	t.Log(b.Kernel.Metrics)
	var refs []cad.TrimEdge
	for _, body := range b.BodyTess {
		for _, e := range body.EdgeGroups {
			if strings.Contains(string(e.ID), "cut:") && strings.Contains(string(e.ID), "wall:") {
				t.Log(e.ID)
				refs = append(refs, cad.TrimEdge{EdgeTopoID: e.ID, FaceTopoID: e.FaceIDs[1]})
			}
		}
	}
	if len(refs) != 2 {
		t.Fatal(refs)
	}
	if axial && fold {
		axis, wind := ".vWind", ".+2"
		if u {
			axis = ".uWind"
		}
		if reverse {
			wind = ".-2"
		}
		for _, r := range refs {
			if !strings.Contains(string(r.EdgeTopoID), axis) || !strings.HasSuffix(string(r.EdgeTopoID), wind) {
				t.Fatal(r)
			}
		}
	}
	plan, err := d.ExactHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := sampleTrimEdges(b.MeasurementModel(b.ExportPlan(plan)), refs)
	if err != nil {
		t.Fatal(err)
	}
	f := &cad.Feature{ID: "spiral", Name: "螺旋混接", Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: &cad.SurfaceNet{}}
	gain, name, turns := .15, "trim-small", 0
	if axial {
		gain, name = .025, "trim-axial"
		if mode == "G1" {
			name += "-g1"
		}
	}
	if fold {
		turns = 2
		gain, name = .025, "trim-fold"
		if axial {
			name = "trim-alternating"
			if u {
				name += "-u"
			}
			if reverse {
				name += "-reverse"
			}
		}
		if mode == "G1" {
			name += "-g1"
		}
	} else if degree == 3 {
		name = "trim-cubic"
	}
	for i, r := range rows {
		if fold && r[0].PhaseTurns != 2 {
			t.Fatal(r[0])
		}
		t.Log("turns", r[0].PhaseTurns, "axial", r[0].AxialTurns, "fragments", r[0].PeriodicFragments)
		f.Net.TrimChains = append(f.Net.TrimChains, cad.TrimChain{Edges: []cad.TrimEdge{refs[i]}, Continuity: mode, Gain: gain})
	}
	d.Features = append(d.Features, f)
	for trial := 0; trial < 2; trial++ {
		if trial == 1 {
			if !fold && !axial {
				return
			}
			raw, e := d.Marshal()
			if e != nil {
				t.Fatal(e)
			}
			d, e = cad.UnmarshalDocument(raw)
			if e != nil {
				t.Fatal(e)
			}
			f = d.Feature("spiral")
			editSpiral(d, u, reverse)
			name += "-edit"
		}
		b = d.Rebuild()
		s := b.Surface(f.ID)
		if s == nil {
			t.Fatal(f.Error, b.Error)
		}
		t.Log(s.Seams, s.InternalSeams, s.TrimKnots)
		if axial && fold && (s.TrimAxialTurns != [2]int{2, 0} || s.TrimTurns != [2]int{2, 2} || s.TrimFragments != [2]int{4, 5} || s.TrimKnots != [2]int{38, 34}) {
			t.Fatal(s.TrimAxialTurns, s.TrimTurns, s.TrimFragments, s.TrimKnots)
		}
		if axial && fold {
			for _, g := range s.TrimNativeGaps {
				if !(g > 0 && g <= 1e-6) {
					t.Fatal("invalid native gap", g)
				}
			}
			t.Logf("%s native gap %.8f %.8f nm", name, s.TrimNativeGaps[0]*1e6, s.TrimNativeGaps[1]*1e6)
		}
		if axial && !fold && (s.TrimAxialTurns != [2]int{2, 0} || s.TrimFragments != [2]int{5, 5} || s.TrimKnots != [2]int{41, 37}) {
			t.Fatal(s.TrimAxialTurns, s.TrimFragments, s.TrimKnots)
		}
		if fold && !axial && (s.TrimTurns != [2]int{2, 2} || s.TrimFragments != [2]int{5, 5}) {
			t.Fatal(s.TrimTurns, s.TrimFragments)
		}
		for i, r := range refs {
			if f.Net.TrimChains[i].Edges[0] != r {
				t.Fatal("changed branch")
			}
		}
		spans := len(slices.Compact(slices.Clone(f.Net.KnotsU))) - 1
		if s.TrimCorners != 0 || s.InternalSeams == nil || s.InternalSeams.Samples != 33*(spans-1) {
			t.Fatal(s.TrimCorners, spans)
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
		if rb == nil || rb.Solids != 1 || int(rb.SurfaceFaces) != s.PatchCount || math.Abs(rb.SurfaceArea-out.Model.SurfaceArea) > 1e-5 {
			t.Fatal(out)
		}
		t.Log(name, rb.SurfaceArea, s.PatchCount, spans)
		if dir := os.Getenv("WAVE_OUTPUT"); dir != "" {
			raw, e := d.Marshal()
			if e != nil {
				t.Fatal(e)
			}
			for ext, data := range map[string][]byte{".step": buf.Bytes(), ".osd": raw} {
				if e = os.WriteFile(filepath.Join(dir, name+ext), data, 0644); e != nil {
					t.Fatal(e)
				}
			}
		}
		checkStripSTEP(t, buf.Bytes(), s.PatchCount, spans, 0, false, func(n []stepStrip, text string, pts map[string]cad.Vec3) {
			checkPeriodicSTEP[[15]stepPole](t, n, text, pts, mode, false, !u, true, spiralCheck{degree: degree, turns: turns, axial: s.TrimAxialTurns, reverse: reverse, joints: [2]int{s.TrimFragments[0] - 1, s.TrimFragments[1] - 1}})
		})
	}
}

type savedSpiral struct {
	name, mode   string
	faces, spans int
}

func TestSavedAlternatingSTEP(t *testing.T) {
	checkSavedSpirals(t, "ALTERNATING_STEP_DIR", spiralCheck{degree: 5, turns: 2, axial: [2]int{2, 0}, joints: [2]int{3, 4}}, []savedSpiral{{"trim-alternating", "G2", 0, 0}, {"trim-alternating-edit", "G2", 0, 0}, {"trim-alternating-g1", "G1", 0, 0}, {"trim-alternating-g1-edit", "G1", 0, 0}})
}

func TestSavedMainCharts(t *testing.T) {
	for _, suffix := range []string{"", "-u", "-reverse", "-u-reverse"} {
		var files []savedSpiral
		for _, mode := range []string{"G1", "G2"} {
			base := "trim-alternating" + suffix
			if mode == "G1" {
				base += "-g1"
			}
			files = append(files, savedSpiral{base, mode, 0, 0}, savedSpiral{base + "-edit", mode, 0, 0})
		}
		checkSavedSpirals(t, "CHART_STEP_DIR", spiralCheck{degree: 5, turns: 2, axial: [2]int{2, 0}, joints: [2]int{3, 4}, reverse: strings.Contains(suffix, "reverse")}, files)
	}
}

func TestSavedAxialSTEP(t *testing.T) {
	checkSavedSpirals(t, "AXIAL_STEP_DIR", spiralCheck{degree: 5, axial: [2]int{2, 0}}, []savedSpiral{{"trim-axial", "G2", 32, 220}, {"trim-axial-edit", "G2", 31, 214}, {"trim-axial-g1", "G1", 16, 108}, {"trim-axial-g1-edit", "G1", 15, 104}})
}

func checkSavedSpirals(t *testing.T, env string, want spiralCheck, files []savedSpiral) {
	dir := os.Getenv(env)
	if dir == "" {
		t.Skip("set " + env + " to the WAVE_OUTPUT directory")
	}
	var original []cad.TrimChain
	for _, tc := range files {
		t.Run(tc.name, func(t *testing.T) {
			u := strings.Contains(tc.name, "-u")
			if tc.spans == 0 {
				raw, err := os.ReadFile(filepath.Join(dir, tc.name+".osd"))
				if err != nil {
					t.Fatal(err)
				}
				d, err := cad.UnmarshalDocument(raw)
				if err != nil {
					t.Fatal(err)
				}
				if u {
					transposeWave(d)
				}
				if want.reverse {
					for _, f := range d.Features[:4] {
						slices.Reverse(f.Net.Points)
					}
				}
				base := alternatingDocument()
				radius := 19.
				if strings.HasSuffix(tc.name, "-edit") {
					base.Feature("wall").Net.Points[6][7][3] += .002
					radius += .01
				}
				if d.Sketch("tool").Entities[0].Radius != radius {
					t.Fatal("wrong radius")
				}
				for _, f := range base.Features[:4] {
					if !reflect.DeepEqual(f.Net.Points, d.Feature(f.ID).Net.Points) {
						t.Fatal("changed source poles", f.ID)
					}
				}
				n := d.Feature("spiral").Net
				if original == nil {
					original = n.TrimChains
				}
				if len(n.TrimChains) != 2 {
					t.Fatal("missing chains")
				}
				for i, c := range n.TrimChains {
					if c.Continuity != tc.mode || !slices.Equal(c.Edges, original[i].Edges) {
						t.Fatal("changed selection", i)
					}
				}
				tc.spans = len(slices.Compact(slices.Clone(n.KnotsU))) - 1
				tc.faces = (tc.spans + 6) / 7
			}
			data, err := os.ReadFile(filepath.Join(dir, tc.name+".step"))
			if err != nil {
				t.Fatal(err)
			}
			checkStripSTEP(t, data, tc.faces, tc.spans, 0, false, func(n []stepStrip, text string, pts map[string]cad.Vec3) {
				checkPeriodicSTEP[[15]stepPole](t, n, text, pts, tc.mode, false, !u, true, want)
			})
		})
	}
}

// Recheck files from a separate export without rebuilding any source part.
func TestSavedFoldSTEP(t *testing.T) {
	dir := os.Getenv("FOLD_STEP_DIR")
	if dir == "" {
		t.Skip("set FOLD_STEP_DIR to the WAVE_OUTPUT directory")
	}
	for _, tc := range []struct {
		name                 string
		faces, spans, degree int
	}{{"trim-fold-g1", 15, 100, 5}, {"trim-fold-g1-edit", 15, 99, 5}, {"trim-fold", 28, 192, 5}, {"trim-fold-edit", 28, 195, 5}, {"trim-cubic", 36, 251, 3}, {"trim-small", 23, 156, 5}} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(dir, tc.name+".step"))
			if err != nil {
				t.Fatal(err)
			}
			checkStripSTEP(t, data, tc.faces, tc.spans, 0, false, func(n []stepStrip, text string, pts map[string]cad.Vec3) {
				mode := "G2"
				if strings.Contains(tc.name, "-g1") {
					mode = "G1"
				}
				turns := 0
				if strings.HasPrefix(tc.name, "trim-fold") {
					turns = 2
				}
				checkPeriodicSTEP[[15]stepPole](t, n, text, pts, mode, false, true, true, spiralCheck{degree: tc.degree, turns: turns})
			})
		})
	}
}

func TestAlternatingReverseSelection(t *testing.T) {
	requireOCCT(t)
	raw, err := os.ReadFile("../../testdata/advanced/trim-alternating-edit.osd")
	if err != nil {
		t.Fatal(err)
	}
	d, err := cad.UnmarshalDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	f := d.Feature("spiral")
	old := f.Net.Points
	for _, c := range f.Net.TrimChains {
		c.Edges[0].Reverse = true
	}
	b := d.Rebuild()
	s := b.Surface(f.ID)
	if s == nil {
		t.Fatal(f.Error, b.Error)
	}
	if s.TrimAxialTurns != [2]int{2, 0} || s.TrimTurns != [2]int{2, 2} {
		t.Fatal(s.TrimAxialTurns, s.TrimTurns)
	}
	for _, i := range []int{0, len(old) - 1} {
		row := f.Net.Points[i]
		for j := range 2 {
			a, b := old[i][j*(len(old[i])-1)], row[(1-j)*(len(row)-1)]
			if gap := cad.V3(a[0], a[1], a[2]).Dist(cad.V3(b[0], b[1], b[2])); !(gap <= 1e-6) {
				t.Fatal(i, j, gap)
			}
		}
	}
	t.Log(s.Seams, s.InternalSeams)
}

func TestWindingBranchLoss(t *testing.T) {
	checkWindingLoss(t, "trim-wind")
}

func TestAlternatingBranchLoss(t *testing.T) {
	checkWindingLoss(t, "trim-alternating-edit")
}

func checkWindingLoss(t *testing.T, name string) {
	t.Helper()
	requireOCCT(t)
	raw, err := os.ReadFile("../../testdata/advanced/" + name + ".osd")
	if err != nil {
		t.Fatal(err)
	}
	d, err := cad.UnmarshalDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	d.Sketch("tool").Entities[0].Radius = 16.7
	b := d.Rebuild()
	t.Log("after changing bore", d.Feature("spiral").Error)
	if b.Surface("spiral") != nil || d.Feature("cut").Error != "" || !strings.Contains(d.Feature("spiral").Error, "vWind") {
		t.Fatal(d.Feature("cut").Error, d.Feature("spiral").Error)
	}
}
