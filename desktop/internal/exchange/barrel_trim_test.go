package exchange

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The slotted solid is a subset of its parent. At identical placements
// their exact common volume must equal the smaller volume, including
// coincident trims and the two pairs of split support faces.
func TestDenseSplitBarrels(t *testing.T) {
	t.Parallel()
	requireOCCT(t)
	raw, err := os.ReadFile("../../testdata/advanced/trim-barrel-split.osd")
	if err != nil {
		t.Fatal(err)
	}
	d, err := cad.UnmarshalDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	checkDenseNested(t, d, func(i int) { d.Features = d.Features[:3-i] })
}

// Both occurrences contain two disconnected solids. Increasing the bore
// leaves a strict subset on both lobes, with coincident rational supports.
func TestDenseMultiSpan(t *testing.T) {
	t.Parallel()
	denseBore(t, "trim-multi-weight")
}

func TestDenseWave(t *testing.T) {
	t.Parallel()
	denseBore(t, "trim-wave-edit")
}

func TestDenseOffsetWave(t *testing.T) {
	t.Parallel()
	denseBore(t, "trim-wave-offset-edit")
}

func TestDenseWinding(t *testing.T) {
	t.Parallel()
	requireOCCT(t)
	d := windingDocument()
	checkDenseNested(t, d, func(i int) { d.Sketch("tool").Entities[0].Radius = []float64{19.02, 19}[i] })
}

func TestDenseFoldPoses(t *testing.T) {
	t.Parallel()
	requireOCCT(t)
	checkDensePoses(t, spiralDocument(5, true), cad.V3(0, 0, 1))
}

func TestDenseAxialPoses(t *testing.T) {
	t.Parallel()
	requireOCCT(t)
	checkDensePoses(t, axialDocument(), cad.V3(.15, .08, 1).Unit())
}

func TestDenseAlternatingPoses(t *testing.T) {
	t.Parallel()
	requireOCCT(t)
	checkDensePoses(t, alternatingDocument(), cad.V3(.15, .08, 1).Unit())
}

func TestDenseMainCharts(t *testing.T) {
	t.Parallel()
	checkDenseCharts(t, false)
}

func TestDenseEditedMainCharts(t *testing.T) {
	t.Parallel()
	checkDenseCharts(t, true)
}

func checkDenseCharts(t *testing.T, edit bool) {
	requireOCCT(t)
	var reference float64
	for _, chart := range []string{"U+", "U-", "V-", "V+"} {
		t.Run(chart, func(t *testing.T) {
			u, reverse := chart[0] == 'U', chart[1] == '-'
			d := mainChart(u, reverse)
			if edit {
				editSpiral(d, u, reverse)
			}
			total := checkDensePoses(t, d, cad.V3(.15, .08, 1).Unit())
			if reference == 0 {
				reference = total
			}
			if math.Abs(total-reference) > 1e-7*reference {
				t.Fatal("chart-dependent volume", reference, total)
			}
		})
	}
}

// Exercise distinct definitions together. Each pose has 16 copies, so
// the six cross-definition intersections occur 256 times each.
func TestDenseMixedCharts(t *testing.T) {
	t.Parallel()
	requireOCCT(t)
	var plan cad.ExactAssemblyPlan
	var want float64
	for i, chart := range []string{"U+", "V-", "U-", "V+"} {
		u, rev := chart[0] == 'U', chart[1] == '-'
		d := mainChart(u, rev)
		if i%2 == 1 {
			editSpiral(d, u, rev)
		}
		part, volume := denseChartPart(t, d)
		plan.Parts = append(plan.Parts, part)
		want += 120 * volume
		x := float64(i)
		pose := cad.Pose{Rot: cad.QuatFromAxisAngle(cad.V3(.15, .08, 1).Unit(), .4*x), Pos: cad.V3(.25*x, 0, .5*x)}
		for j := range 16 {
			id := fmt.Sprintf("%s-%d", chart, j)
			plan.Instances = append(plan.Instances, cad.ExactInstance{ID: id, Name: id, Part: i, Pose: pose})
		}
	}
	control := plan
	control.Instances = nil
	for i := 3; i >= 0; i-- {
		control.Instances = append(control.Instances, plan.Instances[16*i])
	}
	pairs, err := CheckAssembly(&control, 0, false, 6)
	if err != nil || pairs.InterferenceCount != 6 || pairs.ReusedPairs != 0 {
		t.Fatal(err, pairs)
	}
	want += 256 * pairs.TotalVolume
	r, err := CheckAssembly(&plan, 0, false, 8)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("four charts, %d intersections, %d reused, %.9f vs %.9f mm³", r.InterferenceCount, r.ReusedPairs, r.TotalVolume, want)
	if r.InterferenceCount != 2016 || r.ReusedPairs != 2006 || !(math.Abs(r.TotalVolume-want) <= 1e-7*want) {
		t.Fatal("mixed chart intersections")
	}
}

func denseChartPart(t *testing.T, d *cad.Document) (*cad.ExactPlan, float64) {
	t.Helper()
	p, err := d.ExactHistory(d.Rebuild())
	if err != nil {
		t.Fatal(err)
	}
	body, err := RebuildPart(p)
	if err != nil {
		t.Fatal(err)
	}
	m, brep, err := body.ExchangeData()
	if err != nil {
		t.Fatal(err)
	}
	return &cad.ExactPlan{BRep: brep}, m.Volume
}

func checkDensePoses(t *testing.T, d *cad.Document, axis cad.Vec3) float64 {
	t.Helper()
	part, volume := denseChartPart(t, d)
	plan := cad.ExactAssemblyPlan{Parts: []*cad.ExactPlan{part}}
	poses := []cad.Pose{cad.IdentityPose(), {Rot: cad.QuatFromAxisAngle(axis, .4), Pos: cad.V3(.25, 0, .5)}}
	for i := range 64 {
		id := fmt.Sprint("fold", i)
		plan.Instances = append(plan.Instances, cad.ExactInstance{ID: id, Name: id, Pose: poses[i/32]})
	}
	one := plan
	one.Instances = []cad.ExactInstance{plan.Instances[63], plan.Instances[0]}
	pair, err := CheckAssembly(&one, 0, false, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !(pair.TotalVolume > 0 && pair.TotalVolume < volume) {
		t.Fatal(pair)
	}
	r, err := CheckAssembly(&plan, 0, false, 8)
	if err != nil {
		t.Fatal(err)
	}
	want := 992*volume + 1024*pair.TotalVolume
	t.Logf("single %.9f mixed %.9f, %d intersections, %d reused, %.9f vs %.9f mm³", volume, pair.TotalVolume, r.InterferenceCount, r.ReusedPairs, r.TotalVolume, want)
	if r.InterferenceCount != 2016 || r.ReusedPairs < 2013 || math.Abs(r.TotalVolume-want) > 1e-7*want {
		t.Fatal("mixed pose volume")
	}
	return r.TotalVolume
}

func denseBore(t *testing.T, fixture string) {
	requireOCCT(t)
	raw, err := os.ReadFile("../../testdata/advanced/" + fixture + ".osd")
	if err != nil {
		t.Fatal(err)
	}
	d, err := cad.UnmarshalDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	d.Features = d.Features[:len(d.Features)-1]
	checkDenseNested(t, d, func(i int) {
		if fixture == "trim-wave-offset-edit" && i == 1 {
			rotateTool(d, -.713)
		}
		d.Sketch("tool").Entities[0].Radius = []float64{19.12, 19}[i]
	})
}

func checkDenseNested(t *testing.T, d *cad.Document, configure func(int)) {
	t.Helper()
	var plan cad.ExactAssemblyPlan
	var volumes [2]float64
	const copies = 32
	for i := range 2 {
		configure(i)
		p, err := d.ExactHistory(d.Rebuild())
		if err != nil {
			t.Fatal(err)
		}
		body, err := RebuildPart(p)
		if err != nil {
			t.Fatal(err)
		}
		metrics, brep, err := body.ExchangeData()
		if err != nil {
			t.Fatal(err)
		}
		volumes[i] = metrics.Volume
		plan.Parts = append(plan.Parts, &cad.ExactPlan{BRep: brep})
		for j := range copies {
			id := fmt.Sprintf("barrel%d-%d", i, j)
			plan.Instances = append(plan.Instances, cad.ExactInstance{ID: id, Name: id, Part: i, Pose: cad.IdentityPose()})
		}
	}
	r, err := CheckAssembly(&plan, 0, false, 8)
	if err != nil {
		t.Fatal(err)
	}
	const same = copies * (copies - 1) / 2
	const pairs = 2*same + copies*copies
	want := same*volumes[1] + (same+copies*copies)*volumes[0]
	t.Logf("split %.9f parent %.9f, %d intersections, %d reused, %.9f vs %.9f mm³", volumes[0], volumes[1], r.InterferenceCount, r.ReusedPairs, r.TotalVolume, want)
	if volumes[0] >= volumes[1] || r.InterferenceCount != pairs || r.ReusedPairs != pairs-3 || math.Abs(r.TotalVolume-want) > 1e-7*want {
		t.Fatal("split support common volume")
	}
}

func TestBarrelTrimSTEP(t *testing.T) {
	t.Parallel()
	requireOCCT(t)
	d := cad.NewDocument()
	d.Title = "多曲面斜切闭环"
	d.RequireExact = true
	plan := &cad.ExactPlan{}
	for side, n := range []int{12, 13} {
		step, _, _ := splineRing(side, n, false, true)
		plan.Steps = append(plan.Steps, step)
		id := fmt.Sprint(side)
		axis := cad.V3(.028, 0, 1).Unit()
		y := cad.V3(0, 1, 0)
		sk := &cad.Sketch{ID: "tool" + id, Name: "斜孔" + id, Plane: cad.Plane{Origin: cad.V3(0, 0, 16*float64(side)).Sub(axis.Scale(7)), XDir: y.Cross(axis), YDir: y}, Hidden: true, Entities: []*cad.Entity{{ID: "c" + id, Kind: cad.EntityCircle, Pts: []cad.Vec2{{}}, Radius: 19}}}
		d.Sketches = append(d.Sketches, sk)
		d.Features = append(d.Features, &cad.Feature{ID: "cut" + id, Name: "斜切" + id, SketchID: sk.ID, Kind: cad.FeatExtrude, Op: "cut", Depth: 14})
	}
	base, err := RebuildPart(plan)
	if err != nil {
		t.Fatal(err)
	}
	d.Imported = base
	b := d.Rebuild()
	if err := ActivatePart(d, b, nil); err != nil {
		t.Fatal(err, d.Features[0].Error, d.Features[1].Error)
	}
	if b.Kernel.Metrics.Faces != 27 {
		t.Fatal(b.Kernel.Metrics)
	}
	p, err := d.ExactHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	m := b.MeasurementModel(b.ExportPlan(p))
	chains := make([]cad.TrimChain, 2)
	for side, body := range b.BodyTess {
		var refs []cad.TrimEdge
		for _, e := range body.EdgeGroups {
			if strings.Contains(string(e.ID), ".axial") {
				refs = append(refs, cad.TrimEdge{EdgeTopoID: e.ID, FaceTopoID: e.FaceIDs[1]})
			}
		}
		n := 12 + side
		if len(refs) != 2*n {
			t.Fatal(side, len(refs), body.EdgeGroups[0].ID)
		}
		rows, err := sampleTrimEdges(m, refs)
		if err != nil {
			t.Fatal(err)
		}
		chains[side] = cad.TrimChain{Continuity: "G1", Gain: .5, Edges: make([]cad.TrimEdge, n)}
		minV, minOffset := math.Inf(1), math.Inf(1)
		supports := map[cad.TopoID]int{}
		for i, row := range rows {
			supports[refs[i].FaceTopoID]++
			// V is linear in Z. U is strictly increasing in azimuth on
			// each directed cubic section, independent of V.
			a := row[0].P
			normal := row[85].P.Sub(a).Cross(row[170].P.Sub(a)).Unit()
			minOffset = min(minOffset, math.Abs(row[256].P.Sub(a).Dot(normal)))
			lo, hi := a.Z, a.Z
			var mixed float64
			for _, p := range row {
				mixed = max(mixed, math.Abs(p.Mixed))
				lo = min(lo, p.P.Z)
				hi = max(hi, p.P.Z)
			}
			minV = min(minV, (hi-lo)/10)
			jet := row[128]
			if math.Abs(a.Cross(row[256].P).Z) < 10 || mixed < 1e-6 || math.Abs(jet.K*jet.Along-jet.Mixed*jet.Mixed) < 1e-5 {
				t.Fatal(i, jet)
			}
			q := row[128].P
			if (q.Z > 16*float64(side)) != (side == 0) {
				continue
			}
			k := (int(math.Floor(math.Atan2(q.Y, q.X)*float64(n)/(2*math.Pi))) + n) % n
			ref := refs[i]
			ref.Reverse = row[0].P.Cross(row[256].P).Z < 0
			chains[side].Edges[k] = ref
		}
		t.Logf("%d supports %d branches min V range %.8g min plane offset %.8g mm", len(supports), len(rows), minV, minOffset)
		if len(supports) != n || minV < 1e-5 || minOffset < 1e-7 {
			t.Fatal("degenerate trim")
		}
		for _, count := range supports {
			if count != 2 {
				t.Fatal(supports)
			}
		}
	}
	f := &cad.Feature{ID: "barrel", Name: "跨面斜切混接", Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: &cad.SurfaceNet{TrimChains: chains}}
	d.Features = append(d.Features, f)
	saved := [2][]cad.TrimEdge{slices.Clone(chains[0].Edges), slices.Clone(chains[1].Edges)}
	var previous float64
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
			f = d.Feature("barrel")
			d.Sketch("tool0").Entities[0].Radius = 19.12
		}
		if trial == 3 {
			d.Features = d.Features[:2]
			sk := addRectSketch(d, "slot", planeZ(-.8), 15, -14, 25, 14)
			d.Features = append(d.Features, &cad.Feature{ID: "slot", Name: "横槽", Kind: cad.FeatExtrude, Op: "cut", SketchID: sk.ID, Depth: 1.6})
			b = d.Rebuild()
			if err := ActivatePart(d, b, nil); err != nil {
				t.Fatal(err)
			}
			var split int
			for _, g := range b.BodyTess[0].FaceGroups {
				if g.Disconnected && g.SurfaceKind == cad.SurfaceGeneral {
					split++
				}
			}
			if split != 2 || b.Kernel.Metrics.Faces != 33 {
				t.Fatal(split, b.Kernel.Metrics)
			}
			t.Log("split supports", split, "solid faces", b.Kernel.Metrics.Faces)
			d.Features = append(d.Features, f)
		}
		for i := range chains {
			f.Net.TrimChains[i].Continuity = mode
		}
		b = d.Rebuild()
		s := b.Surface(f.ID)
		if s == nil {
			t.Fatal(f.Error, b.Error)
		}
		spans := len(slices.Compact(slices.Clone(f.Net.KnotsU))) - 1
		if s.TrimCorners != 0 || s.MeshCheck != "periodicChartsBVH" || s.BoundaryLoops != 2 || len(s.Seams) != 2 || s.InternalSeams == nil || s.InternalSeams.Samples != 33*spans {
			t.Fatal(s.TrimCorners, s.InternalSeams)
		}
		for i, m := range s.Seams {
			if !slices.Equal(saved[i], f.Net.TrimChains[i].Edges) || m.Samples != 65*spans || !(m.MaxGap <= 1e-6 && m.MaxNormalAngleDeg <= 1e-4 && (mode == "G1" || m.MaxCurvatureJump <= 1e-6)) {
				t.Fatal(i, m)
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
		rb := out.Readback
		if rb == nil || rb.Solids != 2 || int(rb.SurfaceFaces) != s.PatchCount || math.Abs(rb.SurfaceArea-out.Model.SurfaceArea) > 1e-5 {
			t.Fatal(out)
		}
		t.Log(mode, s.PatchCount, s.TrimCorners, s.Seams, s.InternalSeams, rb.SurfaceArea)
		if trial == 3 && math.Abs(previous-rb.SurfaceArea) > 1e-6 || trial < 3 && math.Abs(previous-rb.SurfaceArea) < .01 {
			t.Fatal(previous, rb)
		}
		previous = rb.SurfaceArea
		checkTrimSTEP(t, buf.Bytes(), s.PatchCount, spans, 0, func(nets []stepStrip, text string, points map[string]cad.Vec3) {
			checkBarrelSupports(t, nets, text, points, mode, trial == 3)
		})
	}
	d.Feature("slot").Depth = 5
	b = d.Rebuild()
	if b.Surface(f.ID) != nil || f.Error == "" {
		t.Fatal("severed branch reused")
	}
	t.Log("severed branch", f.Error)
}
