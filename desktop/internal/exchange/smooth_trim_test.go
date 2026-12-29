package exchange

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Convert each span of a periodic uniform cubic to a separate Bézier
// edge. OCCT extrudes the wires into two solids with independent trimmed
// side faces. Their shared vertices have equal first and second derivatives.
func TestSmoothSolidTrimSTEP(t *testing.T) {
	checkSmoothSolidTrim(t, 63, []string{"G1", "G2"}, [2]float64{})
}

func TestStreamedSmoothSolidTrimSTEP(t *testing.T) {
	checkSmoothSolidTrim(t, 903, []string{"G2"}, [2]float64{})
}

func TestDoubleCurvedTrimSTEP(t *testing.T) {
	checkSmoothSolidTrim(t, 63, []string{"G1", "G2", "G2"}, [2]float64{-.007, -.007})
}

func TestSaddleTrimSTEP(t *testing.T) {
	checkSmoothSolidTrim(t, 63, []string{"G1", "G2", "G2"}, [2]float64{-.007, .007})
}

func checkSmoothSolidTrim(t *testing.T, n int, modes []string, bow [2]float64) {
	t.Parallel()
	requireOCCT(t)
	dual := bow != [2]float64{}
	plan := &cad.ExactPlan{}
	vertices := [2][]cad.Vec3{make([]cad.Vec3, n), make([]cad.Vec3, n)}
	for side := range 2 {
		z := float64(side) * 14
		pole := func(i int) cad.Vec2 {
			s, c := math.Sincos(2 * math.Pi * float64((i+n)%n) / float64(n))
			return cad.V2((28+float64(side)*2)*c, (16+float64(side))*s)
		}
		knot := func(i int) cad.Vec2 { return pole(i - 1).Add(pole(i).Scale(4)).Add(pole(i + 1)).Scale(1. / 6) }
		p := make([]float64, 35)
		p[2] = 9
		p[4], p[5], p[6], p[7] = -31, -18, 31, 18
		p[8] = 4
		p[20], p[23], p[24], p[28], p[32] = 1, z, 1, 1, 1
		p[33], p[34] = 1, float64(n)
		if dual {
			p = []float64{6, float64(n), 2, 0}
		}
		for i := range n {
			a, b := knot(i), knot(i+1)
			u, v := pole(i), pole(i+1)
			c, d := u.Scale(2).Add(v).Scale(1./3), u.Add(v.Scale(2)).Scale(1./3)
			if dual {
				// Tilt the spine away from both ellipse axes, and bow each
				// generator quadratically. The cap is not a curvature line.
				p = append(p, 3, 2, 4, 3, 0, 0, 0, 0, 1, 1, 1, 1, 0, 0, 0, 1, 1, 1)
				for j := range 3 {
					dz := float64(2*j - 4 + 4*side)
					scale := 1.
					if math.Abs(dz) == 4 {
						scale += bow[side]
					}
					for _, q := range []cad.Vec2{a, c, d, b} {
						p = append(p, q.X*scale+.11*dz, q.Y*scale-.07*dz, z+float64(2*j), 1)
					}
				}
			} else {
				p = append(p, 2, a.X, a.Y, b.X, b.Y, c.X, c.Y, d.X, d.Y)
			}
			vertices[side][i] = cad.V3(a.X, a.Y, 4+float64(side)*10)
		}
		kind := int32(16)
		if dual {
			kind = 14
		}
		plan.Steps = append(plan.Steps, cad.ExactStep{Kind: kind, ID: [16]byte{byte(side + 1)}, Values: p})
	}
	base, err := RebuildPart(plan)
	if err != nil {
		t.Fatal(err)
	}
	doc := cad.NewDocument()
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
	var refs []cad.TrimEdge
	for _, body := range b.BodyTess {
		caps := map[cad.TopoID]bool{}
		for _, face := range body.FaceGroups {
			if face.Planar && math.Abs(face.Normal.Z) > .999 {
				caps[face.ID] = true
			}
		}
		for _, e := range body.EdgeGroups {
			if math.Abs(e.Start.Z-e.End.Z) > 1e-6 || min(math.Abs(e.Start.Z-4), math.Abs(e.Start.Z-14)) > 1e-6 {
				continue
			}
			a, b := e.FaceIDs[0], e.FaceIDs[1]
			if caps[a] {
				a, b = b, a
			}
			if !caps[b] || caps[a] {
				t.Fatal(e.ID, a, b)
			}
			refs = append(refs, cad.TrimEdge{EdgeTopoID: e.ID, FaceTopoID: a})
		}
	}
	if len(refs) != 2*n {
		t.Fatal(len(refs), len(b.BodyTess))
	}
	jets, err := sampleTrimEdges(b.MeasurementModel(b.ExportPlan(prefix)), refs)
	if err != nil {
		t.Fatal(err)
	}
	chains := make([]cad.TrimChain, 2)
	var mids [2][]cad.TrimJet
	for side := range 2 {
		ids := map[cad.TopoID]bool{}
		lo, hi := math.Inf(1), 0.
		minK, minMix, minDet := math.Inf(1), math.Inf(1), math.Inf(1)
		for i, start := range vertices[side] {
			end := vertices[side][(i+1)%n]
			for k, row := range jets {
				a, b := row[0].P, row[len(row)-1].P
				r := refs[k]
				if a.Dist(end) < 1e-6 {
					a, b = b, a
					r.Reverse = true
				}
				if a.Dist(start) > 1e-6 || b.Dist(end) > 1e-6 {
					continue
				}
				ids[r.FaceTopoID] = true
				chains[side].Edges = append(chains[side].Edges, r)
				curv := math.Abs(row[128].Along)
				if dual {
					q := row[128]
					mids[side] = append(mids[side], q)
					ds := row[129].P.Sub(row[127].P).Dot(q.Normal.Cross(q.Across))
					mixed := -row[129].Normal.Sub(row[127].Normal).Dot(q.Across) / ds
					minK = min(minK, math.Abs(q.K))
					minMix = min(minMix, math.Abs(q.Mixed))
					minDet = min(minDet, math.Abs(q.K*q.Along-q.Mixed*q.Mixed))
					if (q.K*q.Along-q.Mixed*q.Mixed)*bow[side] >= 0 {
						t.Fatal("unexpected Gaussian curvature sign", side, i, q)
					}
					if !(math.Abs(q.K) > 1e-3 && math.Abs(q.Mixed) > 1e-7 && math.Abs(q.K*q.Along-q.Mixed*q.Mixed) > 1e-5 && math.Abs(mixed-q.Mixed) < 1e-7) {
						t.Fatal(side, i, q, mixed)
					}
				}
				lo = min(lo, curv)
				hi = max(hi, curv)
				break
			}
		}
		if len(ids) != n || !(lo > 0 && hi > 4*lo) {
			t.Fatal(side, len(ids), lo, hi)
		}
		t.Logf("side %d: %d supports, along curvature %.8g..%.8g/mm", side, len(ids), lo, hi)
		if dual {
			t.Logf("minimum absolute transverse %.8g/mm, mixed %.8g/mm, Gaussian %.8g/mm²", minK, minMix, minDet)
		}
	}
	f := &cad.Feature{ID: "smooth", Name: "光滑闭环混接", Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: &cad.SurfaceNet{TrimChains: chains}}
	doc.Title = "变曲率光滑闭环"
	if dual {
		doc.Title = "双曲率实体闭环混接"
	}
	doc.Features = append(doc.Features, f)
	var previous float64
	for trial, mode := range modes {
		if dual && trial == 2 {
			raw, err := doc.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			doc, err = cad.UnmarshalDocument(raw)
			if err != nil {
				t.Fatal(err)
			}
			f = doc.Feature("smooth")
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
		if s == nil || s.BoundaryLoops != 2 || s.TrimBlocks != (n+cad.TrimBlockSpans-1)/cad.TrimBlockSpans || s.TrimCorners != 0 || s.InternalSeams == nil {
			t.Fatal(f.Error, b.Error, s)
		}
		spans := (len(f.Net.Points[0]) - 1) / 8
		if spans < n || (!dual && spans != n) || s.InternalSeams.Samples != 33*spans || s.PatchCount != (spans+6)/7 {
			t.Fatal(spans, s.PatchCount, s.InternalSeams)
		}
		for _, check := range s.Seams {
			if check.Samples != 65*spans || check.MaxNormalAngleDeg > 1e-4 || mode == "G2" && check.MaxCurvatureJump > 1e-6 {
				t.Fatal(check)
			}
		}
		boundary := func(i int) float64 { return f.Net.KnotsU[8+min(i*7, spans)*8] }
		for cut := range s.PatchCount {
			lo, hi := boundary(cut), boundary(cut+1)
			next := (cut + 1) % s.PatchCount
			if dual && mode == "G2" {
				for side := range 2 {
					for j, q := range mids[side] {
						u := (float64(j) + .5) / float64(n)
						if u < lo || u >= hi {
							continue
						}
						p, _, err := doc.EvaluateSurface(f.ID, cut, (u-lo)/(hi-lo), float64(side))
						if err != nil || p.Point.Dist(q.P) > 1e-6 || math.Abs(p.Gaussian-(q.K*q.Along-q.Mixed*q.Mixed)) > 1e-6 || math.Abs(p.Mean*p.Normal.Dot(q.Normal)-.5*(q.K+q.Along)) > 1e-6 {
							t.Fatal(side, cut, j, p, q, err)
						}
					}
				}
			}
			for j := range 33 {
				v := float64(j) / 32
				a, _, ea := doc.EvaluateSurface(f.ID, cut, 1, v)
				z, _, ez := doc.EvaluateSurface(f.ID, (cut+1)%s.PatchCount, 0, v)
				if ea != nil || ez != nil || a.Point.Dist(z.Point) > 1e-7 || a.Normal.Dist(z.Normal) > 1e-6 || a.DU.Scale(1/(hi-lo)).Dist(z.DU.Scale(1/(boundary(next+1)-boundary(next)))) > 1e-6 || math.Abs(a.Mean-z.Mean) > 1e-6 || math.Abs(a.Gaussian-z.Gaussian) > 1e-6 {
					t.Fatal(cut, j, a, z, ea, ez)
				}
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
		if dual && trial > 0 && math.Abs(previous-out.Readback.SurfaceArea) < 1e-4 {
			t.Fatal("unchanged area")
		}
		previous = out.Readback.SurfaceArea
		t.Logf("%s STEP %.9f, joins %+v, seams %+v", mode, out.Readback.SurfaceArea, s.InternalSeams, s.Seams)
	}
}

func stripPlan(n, degree int) *cad.ExactPlan {
	v := []float64{6, float64(n), 1, 0}
	d := float64(degree)
	for k := range n {
		v = append(v, d, d, d+1, d+1)
		for j := range 4 {
			for range degree + 1 {
				v = append(v, float64(j%2))
			}
		}
		for y := range degree + 1 {
			for x := range degree + 1 {
				v = append(v, float64(k)+float64(x)/d, float64(y)/d, 0, 1)
			}
		}
	}
	return &cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 11, Values: v}}}
}

func TestStreamedSheetSTEP(t *testing.T) {
	t.Parallel()
	requireOCCT(t)
	const n = 4097
	plan := stripPlan(n, 7)
	size, err := exactPlanWireSize(plan)
	if err != nil || size < 8<<20 {
		t.Fatal(size, err)
	}
	var buf bytes.Buffer
	r, err := Evaluate(plan, "step", &buf)
	if err != nil {
		t.Fatal(err)
	}
	if r.Readback == nil || r.Readback.SurfaceFaces != n || math.Abs(r.Readback.SurfaceArea-n) > 1e-5 {
		t.Fatal(r)
	}
	t.Logf("%d values, %d bytes STEP, %d faces, area %.9f", len(plan.Steps[0].Values), buf.Len(), r.Readback.SurfaceFaces, r.Readback.SurfaceArea)
}

func TestStreamedSheetValidation(t *testing.T) {
	requireOCCT(t)
	for _, tc := range []string{"cut", "disconnect", "truncated", "extra", "wrongLoops", "badWeight", "oversized"} {
		t.Run(tc, func(t *testing.T) {
			p := stripPlan(129, 1)
			v := p.Steps[0].Values
			switch tc {
			case "cut":
				v[3] = 1
				v = append(v, 64.5, 0, 0, 1, 0, 0)
			case "disconnect":
				for i := len(v) - 16; i < len(v); i += 4 {
					v[i]++
				}
			case "truncated":
				v = v[:len(v)-1]
			case "extra":
				v = append(v, 0)
			case "wrongLoops":
				v[2] = 2
			case "badWeight":
				v[len(v)-1] = 0
			case "oversized":
				v[1] = cad.SheetPatchLimit + 1
			}
			p.Steps[0].Values = v
			out, err := RebuildPart(p)
			if tc != "cut" {
				if err == nil {
					t.Fatal("accepted malformed sheet")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			metrics, _, err := out.ExchangeData()
			if err != nil || math.Abs(metrics.SurfaceArea-64.5) > 1e-6 {
				t.Fatal(metrics, err)
			}
		})
	}
}

// The last three patches turn back above the first batch. Only the final
// face intersects the first batch, away from any shared edge. Checking
// independent batches alone would accept the crossing variant.
func TestStreamedSheetInterference(t *testing.T) {
	requireOCCT(t)
	for _, z := range []float64{.5, -.5} {
		const run, n = 256, 256 + 3
		plan := stripPlan(n, 1)
		v := plan.Steps[0].Values
		path := [][2]float64{{run, 0}, {run, 1}, {run/2 + .5, 1}, {run/2 + .5, z}}
		for k := range 3 {
			for y := range 2 {
				for x := range 2 {
					i := 4 + (run+k)*28 + 12 + 4*(2*y+x)
					v[i], v[i+2] = path[k+x][0], path[k+x][1]
				}
			}
		}
		out, err := RebuildPart(plan)
		if z < 0 {
			if err == nil || !strings.Contains(err.Error(), "自相交") {
				t.Fatalf("expected a self-intersection across batches, got %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		m, _, err := out.ExchangeData()
		if err != nil || m.SurfaceFaces != n || math.Abs(m.SurfaceArea-(run+run/2+1)) > 1e-7 {
			t.Fatal(m, err)
		}
	}
}
