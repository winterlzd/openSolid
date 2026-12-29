package exchange

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Independent readback for the OCCT writer's polynomial 8x5 bridge only.
// Degree-eight interior knots have multiplicity eight, so each span is a
// Bezier net. No source poles, original patch order or CAD evaluator used.
func checkSpatialSTEP(t *testing.T, data []byte, faces, spans int) {
	t.Helper()
	checkTrimSTEP(t, data, faces, spans, 0, nil)
}

type stepStrip [9][6]cad.Vec3

func checkTrimSTEP(t *testing.T, data []byte, faces, spans, corners int, support func([]stepStrip, string, map[string]cad.Vec3)) {
	checkStripSTEP(t, data, faces, spans, corners, true, support)
}

func stepCartesianPoints(t *testing.T, s string) map[string]cad.Vec3 {
	t.Helper()
	points := map[string]cad.Vec3{}
	for _, m := range regexp.MustCompile(`(#\d+)=CARTESIAN_POINT\('',\(([^,)]+),([^,)]+),([^,)]+)\)\);`).FindAllStringSubmatch(s, -1) {
		var xyz [3]float64
		for i := range xyz {
			v, err := strconv.ParseFloat(m[i+2], 64)
			if err != nil {
				t.Fatal(err)
			}
			xyz[i] = v
		}
		points[m[1]] = cad.V3(xyz[0], xyz[1], xyz[2])
	}
	return points
}

func checkStripSTEP(t *testing.T, data []byte, faces, spans, corners int, closed bool, support func([]stepStrip, string, map[string]cad.Vec3)) {
	t.Helper()
	s := strings.Join(strings.Fields(string(data)), "")
	points := stepCartesianPoints(t, s)
	var nets []stepStrip
	rows := regexp.MustCompile(`B_SPLINE_SURFACE_WITH_KNOTS\('',8,5,\(([#0-9,()]+)\),\.UNSPECIFIED\.,\.F\.,\.F\.,\.F\.,\((9(?:,8)*,9)\),\(6,6\),`).FindAllStringSubmatch(s, -1)
	if len(rows) != faces {
		t.Fatal("STEP bridge faces", len(rows), faces)
	}
	ref := regexp.MustCompile(`#\d+`)
	for _, m := range rows {
		ids := ref.FindAllString(m[1], -1)
		n := strings.Count(m[2], ",")
		if len(ids) != (8*n+1)*6 {
			t.Fatal("STEP pole count", len(ids), n)
		}
		for i := range n {
			var p stepStrip
			for j := range p {
				for k := range p[j] {
					id := ids[(8*i+j)*6+k]
					v, ok := points[id]
					if !ok {
						t.Fatal(id)
					}
					p[j][k] = v
				}
			}
			nets = append(nets, p)
		}
	}
	if len(nets) != spans {
		t.Fatal("STEP spans", len(nets), spans)
	}
	if support != nil {
		support(nets, s, points)
	}
	// Local derivatives need no knot scaling after normalizing the frame.
	frame := func(p *stepStrip, end bool, v float64) (cad.Vec3, cad.Vec3, [3]float64) {
		i, d := 0, 1
		if end {
			i, d = 8, -1
		}
		var a, b, c [3]cad.Vec3
		for k := range 3 {
			r := p[i+k*d]
			for l := 5; l >= 1; l-- {
				if l == 2 {
					c[k] = r[2].Sub(r[1]).Sub(r[1].Sub(r[0])).Scale(20)
				}
				if l == 1 {
					b[k] = r[1].Sub(r[0]).Scale(5)
				}
				for j := range l {
					r[j] = r[j].Add(r[j+1].Sub(r[j]).Scale(v))
				}
			}
			a[k] = r[0]
		}
		u, w := a[1].Sub(a[0]).Scale(float64(8*d)), b[0]
		n := u.Cross(w).Unit()
		h := u.Dot(w) / w.Dot(w)
		length := u.Sub(w.Scale(h)).Len()
		// Differentiate the short direction first. Subtracting three
		// independently rounded world positions loses the second difference.
		var dd [6]cad.Vec3
		for j := range dd {
			dd[j] = p[i+2*d][j].Sub(p[i+d][j]).Sub(p[i+d][j].Sub(p[i][j]))
		}
		for l := 5; l > 0; l-- {
			for j := range l {
				dd[j] = dd[j].Add(dd[j+1].Sub(dd[j]).Scale(v))
			}
		}
		e := dd[0].Dot(n) * 56
		f, g := b[1].Sub(b[0]).Dot(n)*float64(8*d), c[0].Dot(n)
		return a[0], n, [3]float64{(e - 2*h*f + h*h*g) / (length * length), (f - h*g) / (length * w.Len()), g / w.Dot(w)}
	}
	seen := make([]bool, spans)
	i := 0
	joins := spans
	if !closed {
		joins--
		i = -1
		for k, n := range nets {
			start := true
			for _, prev := range nets {
				if n[0][0].Dist(prev[8][0]) < 1e-7 {
					start = false
					break
				}
			}
			if start {
				if i >= 0 {
					t.Fatal("multiple strip starts")
				}
				i = k
			}
		}
		if i < 0 {
			t.Fatal("missing strip start")
		}
	}
	var gap, angle, jump float64
	creases := 0
	for range joins {
		if seen[i] {
			t.Fatal("short STEP cycle", i)
		}
		seen[i] = true
		next := -1
		for j := range nets {
			if nets[i][8][0].Dist(nets[j][0][0]) < 1e-7 {
				if next >= 0 {
					t.Fatal("ambiguous STEP cut")
				}
				next = j
			}
		}
		if next < 0 {
			t.Fatal("open STEP cut", i)
		}
		// Identify physical corners from the two rail tangents. Still check
		// position over the full join, and enforce the expected count.
		crease := false
		for _, j := range []int{0, 5} {
			left := nets[i][8][j].Sub(nets[i][7][j]).Unit()
			right := nets[next][1][j].Sub(nets[next][0][j]).Unit()
			if left.Dot(right) < 1-1e-8 {
				crease = true
			}
		}
		if crease {
			creases++
		}
		divisions := 32
		if !closed {
			divisions = 128
		}
		for k := range divisions + 1 {
			v := float64(k) / float64(divisions)
			p, n, a := frame(&nets[i], true, v)
			q, m, b := frame(&nets[next], false, v)
			gap = max(gap, p.Dist(q))
			if crease {
				continue
			}
			angle = max(angle, math.Atan2(n.Cross(m).Len(), n.Dot(m))*180/math.Pi)
			x, y, z := a[0]-b[0], a[1]-b[1], a[2]-b[2]
			jump = max(jump, math.Abs(x+z)/2+math.Hypot((x-z)/2, y))
		}
		i = next
	}
	t.Logf("STEP poles: %d joins, gap %.6g mm, normal %.6g deg, curvature %.6g/mm", joins, gap, angle, jump)
	if creases != corners {
		t.Fatal("STEP creases", creases, corners)
	}
	if closed && i != 0 || !closed && seen[i] || !(gap <= 1e-7 && angle <= 1e-4 && jump <= 1e-6) {
		t.Fatal("STEP continuity", i, gap, angle, jump)
	}
}
