package exchange

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Independent STEP verifier for the bicubic rational sectors. Compute
// homogeneous derivatives before applying the quotient rule.
type rationalSector [7][7]stepPole
type stepPole struct {
	p cad.Vec3
	w float64
}

var sectorKnots = []float64{0, 0, 0, 0, .25, .5, .75, 1, 1, 1, 1}

func stepWeights(t float64, knots []float64, degree int) [22][3]float64 {
	var b [22][3]float64
	span := degree
	for span < len(knots)-degree-2 && t >= knots[span+1] {
		span++
	}
	b[span][0] = 1
	for d := 1; d <= degree; d++ {
		for i := range len(knots) - 1 - d {
			var q [3]float64
			for k := range 2 {
				a, z := knots[i+k], knots[i+k+d]
				if a == z {
					continue
				}
				x, y := (t-a)/(z-a), 1/(z-a)
				if k == 1 {
					x, y = 1-x, -y
				}
				f := b[i+k]
				q[0] += x * f[0]
				q[1] += x*f[1] + y*f[0]
				q[2] += x*f[2] + 2*y*f[1]
			}
			b[i] = q
		}
	}
	return b
}

func (s *rationalSector) eval(u, v float64) stepJet {
	return stepRational(s[:], sectorKnots, sectorKnots, u, v)
}

func stepRational[T [7]stepPole | [15]stepPole](s []T, ku, kv []float64, u, v float64) stepJet {
	a, b := stepWeights(u, ku, len(ku)-len(s)-1), stepWeights(v, kv, len(kv)-len(s[0])-1)
	var h [6]cad.Vec3
	var w [6]float64
	for i := range s {
		for j := range len(s[i]) {
			p := s[i][j]
			x, y := a[i], b[j]
			for k, c := range [...]float64{x[0] * y[0], x[1] * y[0], x[0] * y[1], x[2] * y[0], x[1] * y[1], x[0] * y[2]} {
				w[k] += p.w * c
				h[k] = h[k].Add(p.p.Scale(p.w * c))
			}
		}
	}
	p := h[0].Scale(1 / w[0])
	du := h[1].Sub(p.Scale(w[1])).Scale(1 / w[0])
	dv := h[2].Sub(p.Scale(w[2])).Scale(1 / w[0])
	return stepJet{p, du, dv, h[3].Sub(p.Scale(w[3])).Sub(du.Scale(2 * w[1])).Scale(1 / w[0]), h[4].Sub(p.Scale(w[4])).Sub(du.Scale(w[2])).Sub(dv.Scale(w[1])).Scale(1 / w[0]), h[5].Sub(p.Scale(w[5])).Sub(dv.Scale(2 * w[2])).Scale(1 / w[0])}
}

func checkMultiSTEP(t *testing.T, nets []stepStrip, text string, points map[string]cad.Vec3, mode string) {
	t.Helper()
	rows := regexp.MustCompile(`B_SPLINE_SURFACE\(3,3,\(([#0-9,()]+)\),\.UNSPECIFIED\.,\.F\.,\.F\.,\.F\.\)B_SPLINE_SURFACE_WITH_KNOTS\(\(4,1,1,1,4\),\(4,1,1,1,4\),\(([^)]+)\),\(([^)]+)\),[^;]*?RATIONAL_B_SPLINE_SURFACE\(\(([^;]+?)\)\)REPRESENTATION_ITEM`).FindAllStringSubmatch(text, -1)
	refs := regexp.MustCompile(`#\d+`)
	walls := map[rationalSector]int{}
	number := func(s string) float64 {
		x, err := strconv.ParseFloat(s, 64)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	for _, m := range rows {
		for _, axis := range m[2:4] {
			ks := strings.Split(axis, ",")
			if len(ks) != 5 {
				t.Fatal(axis)
			}
			for i, k := range ks {
				if number(k) != float64(i)/4 {
					t.Fatal(axis)
				}
			}
		}
		ids := refs.FindAllString(m[1], -1)
		weights := strings.Split(strings.NewReplacer("(", "", ")", "").Replace(m[4]), ",")
		if len(ids) != 49 || len(weights) != 49 {
			t.Fatal(len(ids), len(weights))
		}
		var wall rationalSector
		for i, id := range ids {
			p, ok := points[id]
			w := number(weights[i])
			if !ok || !(w > 0) {
				t.Fatal(id, w)
			}
			wall[i/7][i%7].p = p
			wall[i/7][i%7].w = w
		}
		walls[wall]++
	}
	if len(walls) != sectors {
		t.Fatal("STEP supports", len(rows), len(walls))
	}
	var gap, angle, jump float64
	var crossed [2]int
	seen := make([][2]bool, len(nets))
	for wall, count := range walls {
		if count != 2 {
			t.Fatal("split occurrences", count)
		}
		for side := range 2 {
			var hits [5]bool
			for index, net := range nets {
				mid := stepEval(&net, 9, 6, .5, float64(side)).p
				if wall[0][0].p.Cross(mid).Z <= 0 || mid.Cross(wall[6][0].p).Z <= 0 {
					continue
				}
				if seen[index][side] {
					t.Fatal("ambiguous STEP sector", index, side)
				}
				seen[index][side] = true
				for k := range 65 {
					q := stepEval(&net, 9, 6, float64(k)/64, float64(side))
					u, v := .5, .32+.36*float64(side)
					for range 12 {
						p := wall.eval(u, v)
						a, b := p.coords(q.p.Sub(p.p))
						u += a
						v += b
						if math.Hypot(a, b) < 1e-13 {
							break
						}
					}
					if u < -1e-6 || u > 1+1e-6 || v < 0 || v > 1 || math.Abs(q.p.Z) > 6 || (q.p.Z > 0) != (side == 1) {
						t.Fatal("wrong sector or branch", u, v, q.p)
					}
					if k == 0 || k == 64 {
						l := math.Round(u * 4)
						if math.Abs(u*4-l) < 1e-6 {
							hits[int(l)] = true
						}
					}
					p := wall.eval(u, v)
					n := p.u.Cross(p.v).Unit()
					m := q.u.Cross(q.v).Unit()
					if n.Dot(m) < 0 {
						m = m.Scale(-1)
					}
					gap = max(gap, p.p.Dist(q.p))
					angle = max(angle, math.Atan2(m.Cross(n).Len(), n.Dot(m))*180/math.Pi)
					if mode == "G2" {
						x := p.u.Unit()
						y := n.Cross(x)
						diff := func(a, b cad.Vec3) float64 { return p.form(n, a, b) - q.form(m, a, b) }
						e, f, g := diff(x, x), diff(x, y), diff(y, y)
						jump = max(jump, math.Abs(e+g)/2+math.Hypot((e-g)/2, f))
					}
				}
			}
			for _, ok := range hits {
				if !ok {
					t.Fatal("missing STEP knot", side, hits)
				}
			}
			crossed[side] += 3
		}
	}
	for i, pair := range seen {
		if !pair[0] || !pair[1] {
			t.Fatal("unverified STEP strip", i, pair)
		}
	}
	t.Logf("STEP %s: %d rational faces, %d samples, knots %v, gap %.8g mm angle %.8g deg", mode, len(rows), len(nets)*130, crossed, gap, angle)
	if mode == "G2" {
		t.Logf("STEP support second form %.9g/mm", jump)
	}
	if !(gap <= 1e-6 && angle <= 1e-4 && jump <= 1e-6) {
		t.Fatal("rational support mismatch")
	}
}
