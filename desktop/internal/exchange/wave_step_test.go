package exchange

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The STEP writer expands the seam into an unclamped chart with exterior
// knots. Read those knots literally, including both one-sided seam limits.
func checkWaveSTEP(t *testing.T, nets []stepStrip, text string, points map[string]cad.Vec3, mode string, offset, alongV bool) {
	t.Helper()
	checkPeriodicSTEP[[7]stepPole](t, nets, text, points, mode, offset, alongV, false)
}

type spiralCheck struct {
	degree, turns int
	axial         [2]int
	joints        [2]int
	reverse       bool
}

func checkPeriodicSTEP[T [7]stepPole | [15]stepPole](t *testing.T, nets []stepStrip, text string, points map[string]cad.Vec3, mode string, offset, alongV, spiral bool, expected ...spiralCheck) {
	flags := `.T.,.F.`
	if alongV {
		flags = `.F.,.T.`
	}
	degrees, children, degree := "3,3", 2, 3
	if spiral {
		degrees, children, degree = "5,3", 4, 5
		if len(expected) == 1 {
			degree = expected[0].degree
			degrees = strconv.Itoa(degree) + ",3"
			if !alongV {
				degrees = "3," + strconv.Itoa(degree)
			}
		}
	}
	rows := regexp.MustCompile(`B_SPLINE_SURFACE\(`+degrees+`,\(([#0-9,()]+)\),\.UNSPECIFIED\.,`+regexp.QuoteMeta(flags)+`,\.F\.\)B_SPLINE_SURFACE_WITH_KNOTS\(\(([^)]+)\),\(([^)]+)\),\(([^)]+)\),\(([^)]+)\),[^;]*?RATIONAL_B_SPLINE_SURFACE\(\(([^;]+?)\)\)REPRESENTATION_ITEM`).FindAllStringSubmatch(text, -1)
	if len(rows) != children {
		t.Fatal("periodic child faces", len(rows))
	}
	number := func(s string) float64 {
		x, err := strconv.ParseFloat(s, 64)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	expand := func(mult, values string) []float64 {
		var out []float64
		ms, xs := strings.Split(mult, ","), strings.Split(values, ",")
		if len(ms) != len(xs) {
			t.Fatal(mult)
		}
		for i, x := range xs {
			n, err := strconv.Atoi(ms[i])
			if err != nil || n < 1 || n > degree+1 {
				t.Fatal(mult)
			}
			for range n {
				out = append(out, number(x))
			}
		}
		return out
	}
	var ku, kv []float64
	var wall []T
	var row T
	for _, r := range rows {
		u, v := expand(r[2], r[4]), expand(r[3], r[5])
		if alongV {
			u, v = v, u
		}
		ids := regexp.MustCompile(`#\d+`).FindAllString(r[1], -1)
		ws := strings.Split(strings.NewReplacer("(", "", ")", "").Replace(r[6]), ",")
		if len(u) < 19 || len(u) > 20 || len(v) != len(row)+degree+1 || len(ids) != len(row)*(len(u)-4) || len(ws) != len(ids) || !(u[0] < 0 && u[3] == 0 && u[len(u)-4] == 1 && u[len(u)-1] > 1) {
			t.Fatal(u, v, len(ids))
		}
		poles := make([]T, len(u)-4)
		for i, id := range ids {
			p, ok := points[id]
			w := number(ws[i])
			if !ok || !(w > 0) {
				t.Fatal(id)
			}
			if alongV {
				poles[i%len(poles)][i/len(poles)] = stepPole{p, w}
			} else {
				poles[i/len(row)][i%len(row)] = stepPole{p, w}
			}
		}
		if wall != nil && (!slices.Equal(wall, poles) || !slices.Equal(ku, u) || !slices.Equal(kv, v)) {
			t.Fatal("different child support")
		}
		ku, kv, wall = u, v, poles
	}
	if len(expected) > 0 && expected[0].reverse {
		slices.Reverse(wall)
		slices.Reverse(ku)
		for i := range ku {
			ku[i] = 1 - ku[i]
		}
	}
	eval := func(u, v float64) stepJet { return stepRational(wall, ku, kv, u, v) }
	var gap, angle, jump float64
	compare := func(p, q stepJet, g2 bool) {
		n, m := p.u.Cross(p.v).Unit(), q.u.Cross(q.v).Unit()
		if n.Dot(m) < 0 {
			m = m.Scale(-1)
		}
		gap = max(gap, p.p.Dist(q.p))
		angle = max(angle, math.Atan2(n.Cross(m).Len(), n.Dot(m))*180/math.Pi)
		if g2 {
			x := p.u.Unit()
			y := n.Cross(x)
			diff := func(a, b cad.Vec3) float64 { return p.form(n, a, b) - q.form(m, a, b) }
			e, f, g := diff(x, x), diff(x, y), diff(y, y)
			jump = max(jump, math.Abs(e+g)/2+math.Hypot((e-g)/2, f))
		}
	}
	for j := range 65 {
		v := float64(j) / 64
		compare(eval(0, v), eval(1, v), true)
	}
	if offset || spiral {
		joints := [2]int{4, 4}
		if len(expected) > 0 && expected[0].joints != [2]int{} {
			joints = expected[0].joints
		}
		checkToolSeams(t, text, points, nets, eval, func(p, q stepJet) { compare(p, q, mode == "G2") }, spiral, joints, len(expected) > 0 && expected[0].turns == 2 && expected[0].axial[0] == 2)
	}
	divisions := 64
	if spiral {
		divisions = 256
		if len(expected) > 0 {
			divisions = 512
		}
	}
	for side := range 2 {
		hits := map[float64]bool{}
		var reversed []float64
		var prior, priorAxial float64
		var axial []float64
		var order string
		for i := range nets {
			for j := range divisions + 1 {
				q := stepEval(&nets[i], 9, 6, float64(j)/float64(divisions), float64(side))
				u := math.Atan2(q.p.Y, q.p.X) / (2 * math.Pi)
				if u < 0 {
					u++
				}
				if math.Abs(q.p.Y) < 1e-7 && q.p.X > 0 {
					if j == divisions {
						u = 1
					} else {
						u = 0
					}
				}
				v := .32 + .36*float64(side)
				if spiral {
					v = (q.p.Z + 12.6) / 25.2
				}
				for range 12 {
					p := eval(u, v)
					a, b := p.coords(q.p.Sub(p.p))
					u += a
					v += b
					if spiral {
						u -= math.Floor(u)
						v = max(0, min(1, v))
					}
					if math.Hypot(a, b) < 1e-13 {
						break
					}
				}
				if !spiral && !(u >= -1e-7 && u <= 1+1e-7 && v > .15 && v < .85 && (v > .5) == (side == 1)) {
					t.Fatal("wrong loop", u, v)
				}
				if j == 0 || j == divisions {
					for _, k := range ku[3 : len(ku)-3] {
						if math.Abs(u-k) < 1e-7 {
							hits[k] = true
						}
					}
				}
				p := eval(u, v)
				if len(expected) > 0 {
					// Resolve the exported rail tangent in the independently
					// recovered chart. Ignore roundoff at the stationary point.
					du, dv := p.coords(q.u)
					if math.Abs(dv) > 1e-6*math.Abs(du) {
						if dv*priorAxial < 0 {
							axial = append(axial, v)
							order += "A"
						}
						priorAxial = dv
					}
					if math.Abs(du) > 1e-6*math.Abs(dv) {
						if du*prior < 0 {
							reversed = append(reversed, v)
							order += "P"
						}
						prior = du
					}
				}
				compare(p, q, mode == "G2")
			}
		}
		if len(expected) > 0 {
			if len(axial) != expected[0].axial[side] || priorAxial <= 0 {
				t.Fatal("unexpected axial reversal", side, axial)
			}
			if len(axial) > 0 {
				t.Log("axial reversal parameters", side, axial)
				if expected[0].turns == 2 && order != "AAPP" {
					t.Fatal("unexpected stationary point order", order)
				}
			}
			t.Log("phase reversals at axial parameters", side, reversed)
			if len(reversed) != expected[0].turns {
				t.Fatal("wrong phase reversal count", reversed)
			}
		}
		if len(hits) != len(wall)-2 && !(spiral && len(hits) == len(wall)-3) {
			t.Fatal("missed periodic knot", hits)
		}
	}
	t.Logf("STEP %s: %d periodic children, %d support samples + 65 seam samples, gap %.8g mm normal %.8g deg second form %.9g/mm", mode, children, 2*(divisions+1)*len(nets), gap, angle, jump)
	if !(gap <= 1e-6 && angle <= 1e-4 && jump <= 1e-6) {
		t.Fatal("STEP periodic mismatch")
	}
}

type sectionCylinder struct {
	origin, axis cad.Vec3
	radius       float64
}

// Evaluate the actual 3D section splines against both exported supports,
// independently of the fitted sheet and the worker's parameter curves.
func checkSectionCurves(t *testing.T, curves []string, pts map[string]cad.Vec3, eval func(float64, float64) stepJet, cylinder sectionCylinder) {
	t.Helper()
	re := regexp.MustCompile(`^B_SPLINE_CURVE_WITH_KNOTS\('',(\d+),\(([^)]+)\),\.UNSPECIFIED\.,\.F\.,\.F\.,\(([^)]+)\),\(([^)]+)\),`)
	var wall, tool float64
	count := 0
	for _, curve := range curves {
		m := re.FindStringSubmatch(curve)
		if m == nil {
			t.Fatal("unsupported STEP section", curve[:min(120, len(curve))])
		}
		d, _ := strconv.Atoi(m[1])
		if d < 1 || d > 16 {
			t.Fatal(d)
		}
		var poles []cad.Vec3
		for _, id := range strings.Split(m[2], ",") {
			p, ok := pts[id]
			if !ok {
				t.Fatal(id)
			}
			poles = append(poles, p)
		}
		var knots []float64
		mult, values := strings.Split(m[3], ","), strings.Split(m[4], ",")
		if len(mult) != len(values) {
			t.Fatal("section knots")
		}
		for i, val := range values {
			x, err := strconv.ParseFloat(val, 64)
			n, _ := strconv.Atoi(mult[i])
			if err != nil || n < 1 || n > d+1 {
				t.Fatal(val, n)
			}
			for range n {
				knots = append(knots, x)
			}
		}
		if len(knots) != len(poles)+d+1 {
			t.Fatal("section pole count")
		}
		for span := d; span < len(poles); span++ {
			if knots[span] == knots[span+1] {
				continue
			}
			for j := range 33 {
				x := knots[span] + (knots[span+1]-knots[span])*float64(j)/32
				var q [17]cad.Vec3
				copy(q[:], poles[span-d:span+1])
				for r := 1; r <= d; r++ {
					for i := d; i >= r; i-- {
						k := span - d + i
						w := (x - knots[k]) / (knots[k+d-r+1] - knots[k])
						q[i] = q[i-1].Add(q[i].Sub(q[i-1]).Scale(w))
					}
				}
				p := q[d]
				u, v := math.Atan2(p.Y, p.X)/(2*math.Pi), (p.Z+12.6)/25.2
				for range 12 {
					u -= math.Floor(u)
					s := eval(u, v)
					a, b := s.coords(p.Sub(s.p))
					u += a
					v = min(1, max(0, v+b))
					if math.Hypot(a, b) < 1e-13 {
						break
					}
				}
				rad := p.Sub(cylinder.origin).Cross(cylinder.axis).Len()
				wall = max(wall, p.Dist(eval(u-math.Floor(u), v).p))
				tool = max(tool, math.Abs(rad-cylinder.radius))
				count++
			}
		}
	}
	t.Logf("STEP 3D sections %d points, wall %.8f nm, tool %.8f nm", count, wall*1e6, tool*1e6)
	if len(curves) != 9 || count == 0 || !(wall <= 1e-6 && tool <= 1e-6) {
		t.Fatal("section residual", wall, tool)
	}
}

// Intersect the exported face-bound edge sets. Each pair of fragments
// must share the same two vertices, one at each distinct chart seam.
func checkToolSeams(t *testing.T, text string, pts map[string]cad.Vec3, nets []stepStrip, eval func(float64, float64) stepJet, compare func(stepJet, stepJet), spiral bool, joints [2]int, verifyCurves bool) {
	t.Helper()
	entities := map[string]string{}
	for _, m := range regexp.MustCompile(`(#\d+)=([^;]+);`).FindAllStringSubmatch(text, -1) {
		entities[m[1]] = m[2]
	}
	ref := regexp.MustCompile(`#\d+`)
	refs := func(id, kind string) []string {
		if !strings.HasPrefix(entities[id], kind+"(") {
			t.Fatal(id, kind)
		}
		return ref.FindAllString(entities[id], -1)
	}
	owners := map[string]int{}
	var cylinder sectionCylinder
	for id, s := range entities {
		if !strings.HasPrefix(s, "ADVANCED_FACE(") {
			continue
		}
		f := refs(id, "ADVANCED_FACE")
		surface := entities[f[len(f)-1]]
		bit := 0
		if strings.Contains(surface, "B_SPLINE_SURFACE(3,3,") || spiral && (strings.Contains(surface, "B_SPLINE_SURFACE(5,3,") || strings.Contains(surface, "B_SPLINE_SURFACE(3,5,")) {
			bit = 1
		} else if strings.HasPrefix(surface, "CYLINDRICAL_SURFACE(") {
			bit = 2
			if verifyCurves {
				placement := refs(refs(f[len(f)-1], "CYLINDRICAL_SURFACE")[0], "AXIS2_PLACEMENT_3D")
				origin, ok := pts[placement[0]]
				direction := entities[placement[1]]
				var x, y, z float64
				_, err := fmt.Sscanf(direction, "DIRECTION('',(%f,%f,%f))", &x, &y, &z)
				radius, e := strconv.ParseFloat(surface[strings.LastIndexByte(surface, ',')+1:len(surface)-1], 64)
				if !ok || err != nil || e != nil || (radius != 19 && radius != 19.01) {
					t.Fatal(surface, direction, err, e)
				}
				c := sectionCylinder{origin, cad.V3(x, y, z).Unit(), radius}
				if cylinder.radius != 0 && c != cylinder {
					t.Fatal("inconsistent cylinder supports", c, cylinder)
				}
				cylinder = c
			}
		} else {
			continue
		}
		for _, bound := range f[:len(f)-1] {
			loop := refs(bound, "FACE_BOUND")[0]
			for _, oriented := range refs(loop, "EDGE_LOOP") {
				edge := refs(oriented, "ORIENTED_EDGE")[0]
				owners[edge] |= bit
			}
		}
	}
	pairs := map[[2]string]int{}
	var curves []string
	for id, mask := range owners {
		if mask != 3 {
			continue
		}
		e := refs(id, "EDGE_CURVE")
		if verifyCurves {
			curves = append(curves, entities[refs(e[2], "SURFACE_CURVE")[0]])
		}
		pairs[[2]string{min(e[0], e[1]), max(e[0], e[1])}]++
	}
	if verifyCurves {
		checkSectionCurves(t, curves, pts, eval, cylinder)
	}
	project := func(net *stepStrip, joint cad.Vec3, side int) stepJet {
		x := .5
		for range 10 {
			q := stepEval(net, 9, 6, x, float64(side))
			dx := joint.Sub(q.p).Dot(q.u) / q.u.Dot(q.u)
			x = max(0, min(1, x+dx))
			if math.Abs(dx) < 1e-13 {
				break
			}
		}
		return stepEval(net, 9, 6, x, float64(side))
	}
	if spiral {
		adj := map[string][]string{}
		for pair, n := range pairs {
			if n != 1 {
				t.Fatal("duplicate spiral fragment")
			}
			a, b := pair[0], pair[1]
			adj[a] = append(adj[a], b)
			adj[b] = append(adj[b], a)
		}
		point := func(id string) cad.Vec3 {
			p, ok := pts[refs(id, "VERTEX_POINT")[0]]
			if !ok {
				t.Fatal(id)
			}
			return p
		}
		var found [2]int
		var maxGap float64
		for start, neighbors := range adj {
			if len(neighbors) != 1 || point(start).Z > 0 {
				continue
			}
			prev, at := start, neighbors[0]
			rail := -1
			for k := 0; len(adj[at]) != 1 && k < len(pairs); k++ {
				if len(adj[at]) != 2 {
					t.Fatal("invalid spiral degree", at)
				}
				joint := point(at)
				best := math.Inf(1)
				side := -1
				var hit stepJet
				for j := range 2 {
					for i := range nets {
						q := project(&nets[i], joint, j)
						if gap := joint.Dist(q.p); gap < best {
							best, side, hit = gap, j, q
						}
					}
				}
				if !(best <= 1e-6) || k > 0 && side != rail {
					t.Fatal("lost STEP spiral joint", at, best)
				}
				rail = side
				found[side]++
				maxGap = max(maxGap, best)
				u, v := math.Atan2(joint.Y, joint.X)/(2*math.Pi), (joint.Z+12.6)/25.2
				for range 12 {
					u -= math.Floor(u)
					p := eval(u, v)
					a, b := p.coords(hit.p.Sub(p.p))
					u += a
					v += b
				}
				compare(eval(u-math.Floor(u), v), hit)
				next := adj[at][0]
				if next == prev {
					next = adj[at][1]
				}
				prev, at = at, next
			}
			if len(adj[at]) != 1 || point(at).Z <= 0 {
				t.Fatal("wrong STEP spiral end")
			}
		}
		if len(pairs) != 2+joints[0]+joints[1] || found != joints {
			t.Fatal(len(pairs), found)
		}
		t.Logf("STEP 2 spirals / %d fragments, joints %v, vertex gap %.8g mm", len(pairs), found, maxGap)
		return
	}
	if len(pairs) != 4 {
		t.Fatal("STEP intersection loops", pairs)
	}
	var found [2]int
	var maxGap float64
	for pair, n := range pairs {
		if n != 2 {
			t.Fatal("fragment count", pair, n)
		}
		var joint cad.Vec3
		off := 0
		for _, vertex := range pair {
			p, ok := pts[refs(vertex, "VERTEX_POINT")[0]]
			if !ok {
				t.Fatal(vertex)
			}
			if math.Abs(p.Y) > 1e-6 {
				joint = p
				off++
			}
		}
		if off != 1 {
			t.Fatal("non-distinct seams", pair)
		}
		for side := range 2 {
			for i := range nets {
				// Locate an actual exported tool vertex on the bridge boundary,
				// independently of the sample grid or source pcurve parameter.
				q := project(&nets[i], joint, side)
				gap := joint.Dist(q.p)
				if gap > 1e-6 {
					continue
				}
				found[side]++
				maxGap = max(maxGap, gap)
				u, v := math.Atan2(joint.Y, joint.X)/(2*math.Pi), .32+.36*float64(side)
				if u < 0 {
					u++
				}
				for range 10 {
					p := eval(u, v)
					a, b := p.coords(joint.Sub(p.p))
					u += a
					v += b
				}
				if !(u > 0 && u < 1 && v > .15 && v < .85) {
					t.Fatal("tool seam parameters", u, v)
				}
				compare(eval(u, v), q)
			}
		}
	}
	if found != [2]int{1, 1} {
		t.Fatal("tool joint coverage", found)
	}
	t.Logf("STEP 4 loops / 8 fragments, tool joints %v, vertex gap %.8g mm", found, maxGap)
}
