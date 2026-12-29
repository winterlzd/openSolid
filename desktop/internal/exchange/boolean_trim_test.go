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

func booleanRings(curved bool) *cad.Document {
	d := cad.NewDocument()
	d.RequireExact = true
	for side, n := range []int{8, 9} {
		id := fmt.Sprint(side)
		y := float64(side) * 24
		s := &cad.Sketch{ID: "s" + id, Name: "转环" + id, Plane: cad.PlaneXY(), Hidden: true, Entities: []*cad.Entity{{ID: "c" + id, Kind: cad.EntityCircle, Pts: []cad.Vec2{cad.V2(20, y)}, Radius: 7}}}
		d.Sketches = append(d.Sketches, s)
		d.Features = append(d.Features, &cad.Feature{ID: "ring" + id, Name: "转环" + id, Kind: cad.FeatRevolve, Angle: 360, Axis: "y", SketchID: s.ID, Op: "boss"})
		axis := cad.V3(.095, 1, .03).Unit()
		x := cad.V3(1, -.095, 0).Unit()
		sk := &cad.Sketch{ID: "tool" + id, Name: "斜切截面" + id, Plane: cad.Plane{Origin: cad.V3(0, y, 0).Sub(axis.Scale(11)), XDir: x, YDir: axis.Cross(x)}, Hidden: true}
		vertex := func(i int) cad.Vec2 {
			a := float64(i%n) * 2 * math.Pi / float64(n)
			return cad.V2(16.5*math.Cos(a), 16.5*math.Sin(a))
		}
		for i := range n {
			a, b := vertex(i), vertex(i+1)
			e := &cad.Entity{ID: fmt.Sprintf("seg%d_%d", side, i), Kind: cad.EntityLine, Pts: []cad.Vec2{a, b}}
			if curved {
				mid := a.Add(b).Scale(.5)
				e.Radius = 26
				e.Kind = cad.EntityArc
				center := mid.Sub(mid.Unit().Scale(math.Sqrt(e.Radius*e.Radius - a.Dist(b)*a.Dist(b)/4)))
				e.Pts = []cad.Vec2{center, a, b}
			}
			sk.Entities = append(sk.Entities, e)
		}
		d.Sketches = append(d.Sketches, sk)
		d.Features = append(d.Features, &cad.Feature{ID: "cut" + id, Name: "斜切" + id, Kind: cad.FeatExtrude, Depth: 22, SketchID: sk.ID, Op: "cut"})
	}
	return d
}

func TestBooleanTrimSTEP(t *testing.T) {
	checkBooleanTrim(t, false)
}

func TestCurvedBooleanTrimSTEP(t *testing.T) {
	checkBooleanTrim(t, true)
}

// Exercise the same non-isoparametric cuts in assembly common operations.
// Weight independent two-instance results by the physical layer counts.
func TestDenseBooleanRings(t *testing.T) {
	requireOCCT(t)
	d := booleanRings(true)
	d.Features, d.Sketches = d.Features[:2], d.Sketches[:2]
	part, err := d.ExactHistory(d.Rebuild())
	if err != nil {
		t.Fatal(err)
	}
	plan := cad.ExactAssemblyPlan{Parts: []*cad.ExactPlan{part}}
	const layers, copies = 4, 32
	for i := range layers * copies {
		id := fmt.Sprintf("ring%d", i)
		pose := cad.IdentityPose()
		pose.Pos = cad.V3(0, 2*float64(i/copies), 0)
		plan.Instances = append(plan.Instances, cad.ExactInstance{ID: id, Name: id, Pose: pose})
	}
	var want, last float64
	for k := range layers {
		pair := plan
		pair.Instances = []cad.ExactInstance{plan.Instances[0], plan.Instances[max(1, k*copies)]}
		r, err := CheckAssembly(&pair, 0, false, 1)
		if err != nil || r.InterferenceCount != 1 || r.ReusedPairs != 0 || !(r.TotalVolume > 0) || k > 0 && r.TotalVolume >= last {
			t.Fatal(k, err, r)
		}
		last = r.TotalVolume
		count := (layers - k) * copies * copies
		if k == 0 {
			count = layers * copies * (copies - 1) / 2
		}
		want += float64(count) * last
		t.Logf("offset %d mm, %d pairs, common %.9f mm³ each", 2*k, count, last)
	}
	r, err := CheckAssembly(&plan, 0, false, 8)
	if err != nil {
		t.Fatal(err)
	}
	n := len(plan.Instances) * (len(plan.Instances) - 1) / 2
	if r.InterferenceCount != n || r.ReusedPairs != n-layers || !r.Truncated || math.Abs(r.TotalVolume-want) > 1e-9*want {
		t.Fatal(r, want)
	}
	t.Logf("%d components, %d intersections, %d reused, %.6f mm³", len(plan.Instances), n, r.ReusedPairs, r.TotalVolume)
}

func checkBooleanTrim(t *testing.T, curved bool) {
	requireOCCT(t)
	d := booleanRings(curved)
	b := d.Rebuild()
	if err := ActivatePart(d, b, nil); err != nil {
		t.Fatal(err)
	}
	p, err := d.ExactHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	chains := make([]cad.TrimChain, 2)
	m := b.MeasurementModel(b.ExportPlan(p))
	for side, body := range b.BodyTess {
		var refs []cad.TrimEdge
		for _, e := range body.EdgeGroups {
			if strings.Contains(string(e.ID), ".axial") {
				refs = append(refs, cad.TrimEdge{EdgeTopoID: e.ID, FaceTopoID: e.FaceIDs[1]})
			}
		}
		if len(refs) != 2*(8+side) {
			t.Fatal(side, len(refs))
		}
		jets, err := sampleTrimEdges(m, refs)
		if err != nil {
			t.Fatal(err)
		}
		// On the torus, U is azimuth and V is the meridian angle.
		// Recover both from independent world coordinates on every branch.
		minOffset := math.Inf(1)
		for i, row := range jets {
			a := row[0].P
			normal := row[85].P.Sub(a).Cross(row[170].P.Sub(a)).Unit()
			minOffset = min(minOffset, math.Abs(row[256].P.Sub(a).Dot(normal)))
			var u0, u1, v0, v1 = math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
			for _, q := range row {
				u := math.Atan2(q.P.Z, q.P.X)
				h := q.P.Y - float64(side)*24
				r := math.Hypot(q.P.X, q.P.Z) - 20
				v := math.Atan2(h, r)
				if math.Abs(math.Hypot(h, r)-7) > 1e-7 || strings.HasSuffix(string(refs[i].EdgeTopoID), ".axial+") != (h > 0) {
					t.Fatal(i, q)
				}
				u0 = min(u0, u)
				u1 = max(u1, u)
				v0 = min(v0, v)
				v1 = max(v1, v)
			}
			q := row[128]
			if u1-u0 < .1 || v1-v0 < .01 || math.Abs(q.Mixed) < 1e-6 || math.Abs(q.K*q.Along-q.Mixed*q.Mixed) < 1e-5 {
				t.Fatal(i, q, u1-u0, v1-v0)
			}
		}
		t.Logf("%d verified non-isoparametric branches, min offset %.8g mm", len(jets), minOffset)
		if curved && minOffset < 1e-5 {
			t.Fatal(minOffset)
		}
		for k := range 8 + side {
			for i, row := range jets {
				p := row[128].P
				sector := int(math.Floor(math.Atan2(-p.Z, p.X) * float64(8+side) / (2 * math.Pi)))
				if (sector+8+side)%(8+side) != k || (p.Y > float64(side)*24) != (side == 0) {
					continue
				}
				q := refs[i]
				q.Reverse = row[0].P.Cross(row[len(row)-1].P).Y < 0
				chains[side].Edges = append(chains[side].Edges, q)
			}
		}
		if len(chains[side].Edges) != 8+side {
			t.Fatal(chains[side])
		}
	}
	f := &cad.Feature{ID: "bool", Name: "斜切混接", Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: &cad.SurfaceNet{TrimChains: chains}}
	d.Features = append(d.Features, f)
	var saved [2][]cad.TrimEdge
	var previous float64
	var faces int
	for i := range chains {
		saved[i] = slices.Clone(chains[i].Edges)
	}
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
			f = d.Feature("bool")
			d.Sketch("s0").Entities[0].Radius = 7.25
		}
		if trial == 3 {
			sk := &cad.Sketch{ID: "drill", Name: "钻孔", Plane: cad.Plane{Origin: cad.V3(0, -10, 0), XDir: cad.V3(1, 0, 0), YDir: cad.V3(0, 0, -1)}, Hidden: true, Entities: []*cad.Entity{{ID: "hole", Kind: cad.EntityCircle, Pts: []cad.Vec2{cad.V2(0, 22)}, Radius: .75}}}
			d.Sketches = append(d.Sketches, sk)
			d.Features = slices.Insert(d.Features, len(d.Features)-1, &cad.Feature{ID: "bore", Name: "钻孔", Kind: cad.FeatExtrude, SketchID: sk.ID, Depth: 20, Op: "cut"})
		}
		for i := range 2 {
			f.Net.TrimChains[i].Continuity = mode
			f.Net.TrimChains[i].Gain = .45
		}
		b = d.Rebuild()
		s := b.Surface(f.ID)
		if s == nil {
			t.Fatal(f.Error, b.Error)
		}
		for i := range saved {
			if !slices.Equal(f.Net.TrimChains[i].Edges, saved[i]) {
				t.Fatal("reference changed")
			}
		}
		spans := len(slices.Compact(slices.Clone(f.Net.KnotsU))) - 1
		if s.TrimCorners != 16 || s.MeshCheck != "periodicChartsBVH" || s.BoundaryLoops != 2 || len(s.Seams) != 2 || s.InternalSeams == nil || s.InternalSeams.Samples != 33*(spans-16) {
			t.Fatal(spans, s.TrimCorners, s.MeshCheck, s.InternalSeams)
		}
		for _, m := range s.Seams {
			if m.Samples != 65*spans || !(m.MaxGap <= 1e-6 && m.MaxNormalAngleDeg <= 1e-4 && (mode == "G1" || m.MaxCurvatureJump <= 1e-6)) {
				t.Fatal(m)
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
		if trial == 3 {
			if int(rb.Faces) != faces+1 || math.Abs(previous-rb.SurfaceArea) > 1e-6 {
				t.Fatal("drill", rb)
			}
		} else if math.Abs(previous-rb.SurfaceArea) < .01 {
			t.Fatal("unchanged area")
		}
		previous, faces = rb.SurfaceArea, int(rb.Faces)
		checkTrimSTEP(t, buf.Bytes(), s.PatchCount, spans, 16, func(nets []stepStrip, _ string, _ map[string]cad.Vec3) {
			checkTorusSTEP(t, nets, d.Sketch("s0").Entities[0].Radius, mode)
		})
		t.Log(mode, s.PatchCount, s.TrimCorners, s.Seams, out.Readback)
	}
	// Move the last bore across the selected rim. A split branch must
	// invalidate the old reference instead of attaching to the other rim.
	d.Sketch("drill").Entities[0].Pts[0] = cad.V2(0, 16.5)
	b = d.Rebuild()
	if b.Surface(f.ID) != nil || f.Error == "" {
		t.Fatal("split branch reused", b.Error)
	}
	t.Log("split branch rejected", f.Error)
}

// Compare exported poles with the implicit torus independently of OCCT's
// sampled pcurves. The Hessian of signed distance has principal values
// 1/r in the meridian direction and cos(v)/rho around the axis.
func checkTorusSTEP(t *testing.T, nets []stepStrip, radius float64, mode string) {
	t.Helper()
	var gap, angle, jump float64
	for side, r := range []float64{radius, 7} {
		j, d := 5*side, 1-2*side
		for _, net := range nets {
			for k := range 65 {
				a := float64(k) / 64
				var p, u, uu [3]cad.Vec3
				for l := range 3 {
					var row [9]cad.Vec3
					for i := range row {
						row[i] = net[i][j+l*d]
					}
					for n := 8; n > 0; n-- {
						if n == 2 {
							uu[l] = row[2].Sub(row[1]).Sub(row[1].Sub(row[0])).Scale(56)
						}
						if n == 1 {
							u[l] = row[1].Sub(row[0]).Scale(8)
						}
						for i := range n {
							row[i] = row[i].Add(row[i+1].Sub(row[i]).Scale(a))
						}
					}
					p[l] = row[0]
				}
				v := p[1].Sub(p[0]).Scale(5)
				n := u[0].Cross(v).Unit()
				radial := cad.V3(p[0].X, 0, p[0].Z)
				center := radial.Unit().Scale(20).Add(cad.V3(0, 24*float64(side), 0))
				off := p[0].Sub(center)
				normal := off.Unit()
				if off.Y*float64(d) <= 0 || n.Len() < .99 {
					t.Fatal("wrong branch or singular STEP rail")
				}
				if n.Dot(normal) < 0 {
					n = n.Scale(-1)
				}
				gap = max(gap, math.Abs(off.Len()-r))
				angle = max(angle, math.Atan2(n.Cross(normal).Len(), n.Dot(normal))*180/math.Pi)
				if mode != "G2" {
					continue
				}
				az := cad.V3(-radial.Z, 0, radial.X).Unit()
				mer := normal.Cross(az)
				diff := func(x, y, z cad.Vec3) float64 {
					return n.Dot(z) + x.Dot(mer)*y.Dot(mer)/r + x.Dot(az)*y.Dot(az)*normal.Dot(radial.Unit())/radial.Len()
				}
				e := diff(u[0], u[0], uu[0])
				f := diff(u[0], v, u[1].Sub(u[0]).Scale(5))
				g := diff(v, v, p[2].Sub(p[1]).Sub(p[1].Sub(p[0])).Scale(20))
				h := v.Dot(u[0]) / u[0].Dot(u[0])
				w := v.Sub(u[0].Scale(h)).Len()
				x, y, z := e/u[0].Dot(u[0]), (f-h*e)/(u[0].Len()*w), (g-2*h*f+h*h*e)/(w*w)
				jump = max(jump, math.Abs(x+z)/2+math.Hypot((x-z)/2, y))
			}
		}
	}
	t.Logf("STEP torus %s: %d samples, gap %.7g mm, angle %.7g deg", mode, len(nets)*130, gap, angle)
	if mode == "G2" {
		t.Logf("STEP torus second form error %.7g/mm", jump)
	}
	if !(gap <= 1e-6 && angle <= 1e-4 && jump <= 1e-6) {
		t.Fatal("STEP support mismatch")
	}
}
