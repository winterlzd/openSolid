package exchange

import (
	"math"
	"regexp"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Independent polynomial evaluation for the two STEP surface degrees in
// this fixture. Derivatives come only from exported control differences.
type stepJet struct{ p, u, v, uu, uv, vv cad.Vec3 }

func stepCurve(row []cad.Vec3, t float64) (cad.Vec3, cad.Vec3, cad.Vec3) {
	var a [9]cad.Vec3
	copy(a[:], row)
	n := len(row) - 1
	var d, dd cad.Vec3
	for l := n; l > 0; l-- {
		if l == 2 {
			dd = a[2].Sub(a[1]).Sub(a[1].Sub(a[0])).Scale(float64(n * (n - 1)))
		}
		if l == 1 {
			d = a[1].Sub(a[0]).Scale(float64(n))
		}
		for i := range l {
			a[i] = a[i].Add(a[i+1].Sub(a[i]).Scale(t))
		}
	}
	return a[0], d, dd
}

func stepEval(net *stepStrip, nu, nv int, u, v float64) stepJet {
	var p, d, dd [9]cad.Vec3
	for i := range nu {
		p[i], d[i], dd[i] = stepCurve(net[i][:nv], v)
	}
	var q stepJet
	q.p, q.u, q.uu = stepCurve(p[:nu], u)
	q.v, q.uv, _ = stepCurve(d[:nu], u)
	q.vv, _, _ = stepCurve(dd[:nu], u)
	return q
}

// Least-squares coordinates in the two (generally oblique) partials.
func (q stepJet) coords(w cad.Vec3) (float64, float64) {
	n := q.u.Cross(q.v)
	return w.Cross(q.v).Dot(n) / n.Dot(n), q.u.Cross(w).Dot(n) / n.Dot(n)
}

func (q stepJet) form(n, x, y cad.Vec3) float64 {
	a, b := q.coords(x)
	c, d := q.coords(y)
	return n.Dot(q.uu)*a*c + n.Dot(q.uv)*(a*d+b*c) + n.Dot(q.vv)*b*d
}

func checkBarrelSupports(t *testing.T, nets []stepStrip, text string, points map[string]cad.Vec3, mode string, split bool) {
	t.Helper()
	rows := regexp.MustCompile(`B_SPLINE_SURFACE_WITH_KNOTS\('',3,2,\(([#0-9,()]+)\),\.UNSPECIFIED\.,\.F\.,\.F\.,\.F\.,\(4,4\),\(3,3\),`).FindAllStringSubmatch(text, -1)
	if len(rows) != 25 && !split || split && len(rows) != 27 {
		t.Fatal("support occurrences", len(rows))
	}
	refs := regexp.MustCompile(`#\d+`)
	walls := map[[4][3]cad.Vec3]stepStrip{}
	for _, m := range rows {
		var key [4][3]cad.Vec3
		var net stepStrip
		ids := refs.FindAllString(m[1], -1)
		if len(ids) != 12 {
			t.Fatal(ids)
		}
		for i, id := range ids {
			p, ok := points[id]
			if !ok {
				t.Fatal(id)
			}
			key[i/3][i%3] = p
			net[i/3][i%3] = p
		}
		walls[key] = net
	}
	if len(walls) != 25 {
		t.Fatal("distinct support nets", len(walls))
	}
	var gap, angle, jump float64
	used := map[[4][3]cad.Vec3]bool{}
	for _, net := range nets {
		for side := range 2 {
			// An interval never crosses an original face boundary. Identify the
			// wall by its angular sector and height, without relying on STEP order.
			mid := stepEval(&net, 9, 6, .5, float64(side)).p
			var wall stepStrip
			hits := 0
			for key, w := range walls {
				if math.Abs(mid.Z-w[0][1].Z) < 5 && w[0][0].Cross(mid).Z > 0 && mid.Cross(w[3][0]).Z > 0 {
					wall = w
					used[key] = true
					hits++
				}
			}
			if hits != 1 || (mid.Z > 16*float64(side)) != (side == 0) {
				t.Fatal("support sector", hits, mid)
			}
			for k := range 65 {
				q := stepEval(&net, 9, 6, float64(k)/64, float64(side))
				u, v := .5, .5
				for range 9 {
					p := stepEval(&wall, 4, 3, u, v)
					a, b := p.coords(q.p.Sub(p.p))
					u += a
					v += b
					if math.Hypot(a, b) < 1e-13 {
						break
					}
				}
				if u < -1e-6 || u > 1+1e-6 || v < 0 || v > 1 {
					t.Fatal("outside support", u, v)
				}
				p := stepEval(&wall, 4, 3, u, v)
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
	}
	t.Logf("STEP %s: %d occurrences, %d nets, %d samples, gap %.8g mm, angle %.8g deg", mode, len(rows), len(used), len(nets)*130, gap, angle)
	if mode == "G2" {
		t.Logf("STEP support second form error %.9g/mm", jump)
	}
	if len(used) != 25 || !(gap <= 1e-6 && angle <= 1e-4 && jump <= 1e-6) {
		t.Fatal("STEP wall mismatch")
	}
}
