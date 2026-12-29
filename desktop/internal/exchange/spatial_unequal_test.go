package exchange

import (
	"bytes"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Four periodic sheets enclose each annular solid. All four rails follow
// the same height wave. The outer wall bows and shears across the rim.
func spatialRing(side, n int, rational bool) (cad.ExactStep, []cad.Vec3, []cad.Vec3) {
	return splineRing(side, n, rational, false)
}

func splineRing(side, n int, rational, barrel bool) (cad.ExactStep, []cad.Vec3, []cad.Vec3) {
	steps := []float64{5, 4, 0, 0}
	rim, back := make([]cad.Vec3, n), make([]cad.Vec3, n)
	pole := func(i int) cad.Vec3 {
		t := 2*math.Pi*float64((i+n)%n)/float64(n) + .12*float64(side)
		if barrel {
			t = 2 * math.Pi * float64((i+n)%n) / float64(n)
			r := 3 / (2 + math.Cos(2*math.Pi/float64(n)))
			return cad.V3(r*math.Cos(t), r*math.Sin(t), 0)
		}
		return cad.V3((26+float64(side))*math.Cos(t), (19+float64(side))*math.Sin(t), 12*float64(side)+1.6*math.Cos(2*t+.3*float64(side)))
	}
	knot := func(i int) cad.Vec3 { return pole(i - 1).Add(pole(i).Scale(4)).Add(pole(i + 1)).Scale(1. / 6) }
	for _, rows := range [][]int{{0, 1, 2}, {2, 3}, {3, 4}, {4, 0}} {
		p := []float64{6, float64(n), 2, 0}
		for i := range n {
			a, b := pole(i), pole(i+1)
			points := [4]cad.Vec3{knot(i), a.Scale(2).Add(b).Scale(1. / 3), a.Add(b.Scale(2)).Scale(1. / 3), knot(i + 1)}
			p = append(p, 3, float64(len(rows)-1), 4, float64(len(rows)), 0, 0, 0, 0, 1, 1, 1, 1)
			for k := range 2 {
				for range rows {
					p = append(p, float64(k))
				}
			}
			for _, row := range rows {
				dz := float64(2*side-1) * []float64{0, 2, 4, 4, 0}[row]
				scale := []float64{1, 1, .993 + .014*float64(side), .72, .72}[row]
				for j, q := range points {
					v := cad.V3(q.X*scale+.11*dz, q.Y*scale-.07*dz, q.Z+dz)
					if barrel {
						r := []float64{18, 22, 18, 14, 14}[row]
						v = cad.V3(q.X*r, q.Y*r, 16*float64(side)+[]float64{-5, 0, 5, 5, -5}[row])
					}
					if j == 0 && row == 0 {
						rim[i] = v
					}
					if j == 0 && row == 2 {
						back[i] = v
					}
					weight := 1.
					// A projective parameter change preserves the entire face
					// and both endpoints, but changes the endpoint speeds.
					if rational && side == 0 && (i == 0 || i == 27) {
						weight = math.Pow(1.5, float64(j))
					}
					p = append(p, v.X, v.Y, v.Z, weight)
				}
			}
		}
		steps = append(steps, float64(len(p)))
		steps = append(steps, p...)
	}
	return cad.ExactStep{Kind: 24, ID: [16]byte{byte(side + 1)}, Values: steps}, rim, back
}

func TestSpatialUnequalTrimSTEP(t *testing.T) {
	checkSpatialUnequal(t, false)
}

func TestSpatialRationalTrimSTEP(t *testing.T) {
	checkSpatialUnequal(t, true)
}

func checkSpatialUnequal(t *testing.T, rational bool) {
	requireOCCT(t)
	counts := [2]int{61, 67}
	var rim, back [2][]cad.Vec3
	plan := &cad.ExactPlan{Steps: make([]cad.ExactStep, 2)}
	for side, n := range counts {
		plan.Steps[side], rim[side], back[side] = spatialRing(side, n, rational)
	}
	base, err := RebuildPart(plan)
	if err != nil {
		t.Fatal(err)
	}
	doc := cad.NewDocument()
	doc.Title = "异分段空间双曲率闭环"
	doc.Imported = base
	doc.RequireExact = true
	b := doc.Rebuild()
	if err := ActivatePart(doc, b, nil); err != nil {
		t.Fatal(err)
	}
	prefix, err := doc.ExactHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	// Identify the wall by the two opposite edges of the same face.
	find := func(a, bp cad.Vec3) cad.EdgeGroup {
		var hit cad.EdgeGroup
		for _, body := range b.BodyTess {
			for _, e := range body.EdgeGroups {
				if min(e.Start.Dist(a)+e.End.Dist(bp), e.Start.Dist(bp)+e.End.Dist(a)) < 1e-6 {
					if hit.ID != "" {
						t.Fatal("duplicate edge")
					}
					hit = e
				}
			}
		}
		if hit.ID == "" {
			t.Fatal("missing edge", a, bp)
		}
		return hit
	}
	chains := make([]cad.TrimChain, 2)
	for side, n := range counts {
		v := rim[side]
		normal := v[n/4].Sub(v[0]).Cross(v[n/2].Sub(v[0])).Unit()
		offset := math.Abs(v[3*n/4].Sub(v[0]).Dot(normal))
		if offset < 3 {
			t.Fatal("coplanar rim", side, offset)
		}
		t.Logf("rail %d: %d edges, fourth point %.6f mm off plane", side, n, offset)
		for i := range n {
			j := (i + 1) % n
			e, f := find(rim[side][i], rim[side][j]), find(back[side][i], back[side][j])
			for _, id := range e.FaceIDs {
				if id == f.FaceIDs[0] || id == f.FaceIDs[1] {
					chains[side].Edges = append(chains[side].Edges, cad.TrimEdge{EdgeTopoID: e.ID, FaceTopoID: id})
				}
			}
		}
		if len(chains[side].Edges) != n {
			t.Fatal(side, len(chains[side].Edges))
		}
		jets, err := sampleTrimEdges(b.MeasurementModel(b.ExportPlan(prefix)), chains[side].Edges)
		if err != nil {
			t.Fatal(err)
		}
		for i, row := range jets {
			chains[side].Edges[i].Reverse = row[0].P.Dist(rim[side][i]) > 1e-6
			q := row[128]
			if !(math.Abs(q.Mixed) > 1e-8 && math.Abs(q.K) > 1e-4 && math.Abs(q.Along) > 1e-4 && math.Abs(q.K*q.Along-q.Mixed*q.Mixed) > 1e-6) {
				t.Fatal(side, i, q)
			}
		}
	}
	f := &cad.Feature{ID: "space", Name: "空间闭环混接", Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: &cad.SurfaceNet{TrimChains: chains}}
	doc.Features = append(doc.Features, f)
	var previous float64
	for trial, mode := range []string{"G1", "G2", "G2"} {
		if trial == 2 {
			raw, err := doc.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			doc, err = cad.UnmarshalDocument(raw)
			if err != nil {
				t.Fatal(err)
			}
			f = doc.Feature("space")
		}
		for i := range 2 {
			f.Net.TrimChains[i].Continuity = mode
			f.Net.TrimChains[i].Gain = .8
			if trial == 2 {
				f.Net.TrimChains[i].Gain = 1.05
			}
		}
		b = doc.Rebuild()
		s := b.Surface(f.ID)
		if s == nil || s.TrimCorners != 0 || s.InternalSeams == nil || s.TrimBlocks != 3 || s.BoundaryLoops != 2 {
			t.Fatal(f.Error, b.Error, s)
		}
		if s.TrimRemapped != rational {
			t.Fatal("unexpected reparameterization", trial, s.TrimRemapped)
		}
		if s.MeshCheck != "periodicChartsBVH" || s.InternalSeams.MaxGap > 1e-7 || s.InternalSeams.MaxNormalAngleDeg > 1e-4 || s.InternalSeams.MaxCurvatureJump > 1e-6 {
			t.Fatal(s.InternalSeams)
		}
		knots := map[float64]bool{}
		for _, x := range f.Net.KnotsU {
			knots[x] = true
		}
		// Coprime counts give 126 unilateral source knots. This also
		// covers both block boundaries, plus the periodic join in Samples.
		for _, n := range counts {
			for i := 1; i < n; i++ {
				if !knots[float64(i)/float64(n)] {
					t.Fatal("missing knot", i, n)
				}
			}
		}
		spans := len(knots) - 1
		if s.InternalSeams.Samples != 33*spans || len(s.Seams) != 2 {
			t.Fatal(spans, s.InternalSeams)
		}
		for _, m := range s.Seams {
			if m.Samples != 65*spans || m.MaxGap > 1e-6 || m.MaxNormalAngleDeg > 1e-4 || mode == "G2" && m.MaxCurvatureJump > 1e-6 {
				t.Fatal(m)
			}
		}
		exact, err := doc.ExactHistory(b)
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		out, err := Evaluate(exact, "step", &buf)
		if err != nil {
			t.Fatal(err)
		}
		if out.Readback == nil || out.Readback.Solids != 2 || int(out.Readback.SurfaceFaces) != s.PatchCount || math.Abs(out.Model.SurfaceArea-out.Readback.SurfaceArea) > 1e-5 {
			t.Fatal(out)
		}
		if math.Abs(out.Readback.SurfaceArea-previous) < .01 {
			t.Fatal("unchanged area")
		}
		checkSpatialSTEP(t, buf.Bytes(), s.PatchCount, spans)
		previous = out.Readback.SurfaceArea
		t.Logf("%s %d patches STEP %.9f joins %+v supports %+v", mode, s.PatchCount, out.Readback.SurfaceArea, s.InternalSeams, s.Seams)
	}
}
