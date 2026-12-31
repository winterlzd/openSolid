package exchange

import (
	"bytes"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// At each axial station clip the disk and lens overlap at y=(h-z)/g.
// Integrate the two circular segment widths and their first moments
// directly. This does not use the planner's oblique conic sections.
func inclinedCrescentReference(k, h, g float64, bore bool) (float64, float64) {
	primitive := func(r, y float64) float64 {
		// At y=±r an FMA evaluating r*r-y*y can leave a negative
		// rounding residual. The factored radicand is exactly zero.
		return (y*math.Sqrt((r-y)*(r+y)) + r*r*math.Asin(y/r)) / 2
	}
	section := func(z float64) (float64, float64) {
		u := k * z
		r, s := 10+u, 10-u
		y := (h - z) / g
		disk := 2 * (primitive(r, max(-r, min(r, y))) - primitive(r, -r))
		half := 8 * math.Sqrt(1-u*u/36)
		top := max(-half, min(half, y))
		a := primitive(r, top) - primitive(r, -half)
		b := primitive(s, top) - primitive(s, -half)
		lens := a + b - 12*(top+half)
		moment := (r*r-s*s)*(top+half)/2 + 6*(b-a)
		return disk - lens, -6*disk - moment
	}
	const n = 16384
	limit := (h + 10*g) / (1 - k*g)
	var v, m float64
	for i := 0; i <= n; i++ {
		a, x := section(limit * float64(i) / n)
		w := float64(2 + 2*(i%2))
		if i == 0 || i == n {
			w = 1
		}
		w *= limit / (3 * n)
		v += a * w
		m += x * w
	}
	if bore {
		pilot := inclinedConeVolume(2, -k, h, g)
		v -= pilot
		m += 10 * pilot
	}
	return v, m / v
}

func TestNativeInclinedCrescentProtocol(t *testing.T) {
	requireOCCT(t)
	plan := func(q []float64) *cad.ExactPlan {
		return &cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 14, ID: [16]byte{1}, Values: q}}}
	}
	const g = .2
	n := math.Hypot(1, g)
	for _, k := range []float64{.2, -.2} {
		for _, sign := range []float64{1, -1} {
			for _, bore := range []bool{false, true} {
				vol, x := inclinedCrescentReference(k, 5, g, bore)
				if !(vol > 0 && vol < math.MaxFloat64 && math.Abs(x) < math.MaxFloat64) {
					t.Fatalf("invalid reference values: volume=%g x=%g", vol, x)
				}
				fraction, exponent := math.Frexp(vol)
				q := []float64{19, 2, fraction, 0, float64(exponent), 0, sign * 8, sign * k, 0, 0, 0, 0, 0, 1, 1, 0, 0, 0, 0, sign * 5, 0, g / n, sign / n, -6, 0, 1, 0, 10, 6, 0, 1, 0, 10}
				rims := 2
				if bore {
					q[5] = 1
					q = append(q, -10, 0, 1, 0, 2)
					rims++
				}
				var out bytes.Buffer
				r, err := Evaluate(plan(q), "step", &out)
				if err != nil || r.Readback == nil || r.MassProperties == nil || r.Readback.Solids != 1 || r.Readback.Planes != 2 || r.Readback.Cylinders != 0 || int(r.Readback.Faces) != 2+rims {
					t.Fatalf("inclined crescent sign=%g angle=%g pilot=%v: %v %+v", sign, k, bore, err, r.Readback)
				}
				checkSTEPConicEdges(t, out.Bytes(), rims, 2)
				assertRelNear(t, "tilted STEP", r.Readback.Volume, vol, 1e-7)
				assertRelNear(t, "tilted x", r.MassProperties.CenterOfMass.X, x, 1e-7)
				if sign < 0 || k < 0 || bore {
					continue
				}
				for i, bad := range map[int]float64{1: 3, 2: fraction * .9, 3: 3, 4: 103, 5: 1, 6: 2, 7: 0, 11: 1, 15: 1, 19: -5, 21: -2, 22: -1, 25: -1, 28: -6, 30: -1, 32: 0} {
					p := slices.Clone(q)
					p[i] = bad
					if _, err := Evaluate(plan(p), "", nil); err == nil {
						t.Fatalf("accepted malformed field %d", i)
					}
				}
				p := slices.Clone(q)
				p[6], p[7], p[19] = 14.88, .4, 6.9
				p[21], p[22] = .5/math.Hypot(1, .5), 1/math.Hypot(1, .5)
				if _, err := Evaluate(plan(p), "", nil); err == nil || !strings.Contains(err.Error(), "转角") {
					t.Fatalf("unproven corner: %v", err)
				}
			}
		}
	}
}

func TestNativeInclinedCrescentOperations(t *testing.T) {
	requireOCCT(t)
	for _, mode := range []string{"offset", "reverse", "merge", "next", "cut", "array", "mirror", "sketch"} {
		t.Run(mode, func(t *testing.T) {
			d, count, _, _ := makeInclinedDraft(t, mode, 5, .2)
			s, f := d.Sketch("s"), d.Features[1]
			s.Entity("pilot").Pts[0], s.Entity("pilot").Radius = cad.Vec2{X: -10}, 2
			ids, err := s.PickProfileCells([]cad.Vec2{{X: -13}})
			if err != nil || len(ids) != 1 {
				t.Fatal(ids, err)
			}
			f.ContourIDs, f.Draft = ids, math.Atan(.2)*180/math.Pi
			if count == 3 {
				s.Plane.Origin.X = 23
			}
			k := .2
			if f.Reverse {
				k = -k
			}
			const plate = 80. * 50 * 20
			v, x := inclinedCrescentReference(k, 5, .2, true)
			x += s.Plane.Origin.X
			switch mode {
			case "cut":
				v = -v
			case "array":
				v, x = 2*v, x-15
			case "mirror":
				v, x = 2*v, 0
			case "sketch":
				v, x = 2*v, (x-12)/2
			}
			b := checkBodyHistory(t, d, nil, count, plate+v, v*x/(plate+v))
			p, err := d.ExactHistory(b)
			if err != nil || len(p.Steps) < 2 {
				t.Fatal(err)
			}
			q := p.Steps[1].Values
			if mode == "next" {
				if q[0] != 10 {
					t.Fatal("missing whole-cap validation")
				}
				q = q[10:]
			}
			if q[0] != 19 || math.Abs(math.Abs(q[19])+.2*q[18]-5) > 1e-8 {
				t.Fatal("wrong target", q)
			}
			if count > 1 {
				if !b.Kernel.NativeDisplay || len(b.BodyTess) != count {
					t.Fatal("missing native display", b.Kernel)
				}
				seen := map[cad.TopoID]bool{}
				for _, body := range b.BodyTess[1:] {
					caps, bores, joints := 0, 0, 0
					for _, e := range body.EdgeGroups {
						if e.CurveKind != "ellipse" && e.CurveKind != "ellipseArc" {
							continue
						}
						if e.Ambiguous || seen[e.ID] || e.Radius != 0 || !(e.Length > e.Start.Dist(e.End)) {
							t.Fatal("invalid ellipse", e.ID)
						}
						seen[e.ID] = true
						if e.CurveKind == "ellipse" {
							bores++
						} else if strings.HasSuffix(string(e.ID), "@j+") || strings.HasSuffix(string(e.ID), "@j-") {
							joints++
						} else {
							caps++
						}
					}
					if caps != 2 || bores != 1 || joints != 2 {
						t.Fatalf("expected 2 inclined arcs, 1 pilot and 2 joints; got %d %d %d", caps, bores, joints)
					}
				}
			}
		})
	}
}

func TestNativeInclinedCrescentBranches(t *testing.T) {
	requireOCCT(t)
	d, _, _, _ := makeInclinedDraft(t, "offset", 5, .2)
	s, f := d.Sketch("s"), d.Features[1]
	s.Entity("pilot").Pts[0], s.Entity("pilot").Radius = cad.Vec2{X: -10}, 2
	ids, err := s.PickProfileCells([]cad.Vec2{{X: -13}})
	if err != nil || len(ids) != 1 {
		t.Fatal(ids, err)
	}
	f.ContourIDs = ids
	var prior *cad.BuildResult
	var names map[cad.TopoID]bool
	for i, k := range []float64{.2, -.2, .2} {
		slices.Reverse(s.Entities)
		f.Draft = math.Atan(k) * 180 / math.Pi
		h := 5.
		if i == 1 {
			h = 4
			f.Depth += 1 / math.Hypot(1, .2)
		} else {
			f.Depth = .7
		}
		const plate = 80. * 50 * 20
		v, x := inclinedCrescentReference(k, h, .2, true)
		b := checkBodyHistory(t, d, prior, 2, plate+v, v*x/(plate+v))
		live := map[cad.TopoID]bool{}
		for _, e := range b.BodyTess[1].EdgeGroups {
			if !strings.HasSuffix(string(e.ID), "@j+") && !strings.HasSuffix(string(e.ID), "@j-") {
				continue
			}
			if e.CurveKind != "ellipseArc" || e.Start.Y*e.End.Y <= 0 || e.Ambiguous {
				t.Fatal("lost branch", e.ID)
			}
			live[e.ID] = e.Start.Y > 0
			for _, pt := range []cad.Vec3{e.Start, e.End} {
				id := b.BodyTess[1].VertexID(pt)
				if id == "" {
					t.Fatal("lost corner", pt)
				}
				live[id] = pt.Y > 0
			}
		}
		if len(live) != 6 || names != nil && !maps.Equal(names, live) {
			t.Fatalf("joint changed %v -> %v", names, live)
		}
		prior, names = b, live
	}
}
