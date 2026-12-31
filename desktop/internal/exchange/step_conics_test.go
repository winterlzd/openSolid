package exchange

import (
	"bytes"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// A solid can pass a normal STEP readback and still fail OCCT's Boolean
// checker (InvalidCurveOnSurface). Re-evaluate the actual STEP entities,
// independently of sewing, edge tolerances and native curve evaluation.
// These fixtures use millimetres, radians and non-rational pcurves.
func checkSTEPConics(t *testing.T, data []byte, want int) {
	t.Helper()
	checkSTEPConicEdges(t, data, want, 0)
}

// A plane/cone rim needs one conical pcurve. A crescent joint needs two,
// on distinct cones and with the same 3D ellipse. Check every incidence.
func checkSTEPConicEdges(t *testing.T, data []byte, wantRims, wantJoints int) {
	t.Helper()
	entities := map[string]string{}
	text := strings.Join(strings.Fields(string(data)), "")
	for _, m := range regexp.MustCompile(`(#\d+)=([^;]+);`).FindAllStringSubmatch(text, -1) {
		entities[m[1]] = m[2]
	}
	refs := regexp.MustCompile(`#\d+`)
	args := regexp.MustCompile(`\(([^()]+)\)`)
	links := func(id string, n int) []string {
		ids := refs.FindAllString(entities[id], -1)
		if len(ids) != n {
			t.Fatalf("STEP %s has %d references, expected %d: %s", id, len(ids), n, entities[id])
		}
		return ids
	}
	number := func(s string) float64 {
		v, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatal("STEP number", s, err)
		}
		return v
	}
	tuple := func(id string, n int) []float64 {
		m := args.FindStringSubmatch(entities[id])
		if m == nil {
			t.Fatal("missing STEP parameters", id)
		}
		vals := strings.Split(m[1], ",")
		if len(vals) < n {
			t.Fatal("invalid STEP parameters", id)
		}
		out := make([]float64, n)
		for i, s := range vals[len(vals)-n:] {
			out[i] = number(s)
		}
		return out
	}
	vector := func(id string) cad.Vec3 {
		a := tuple(id, 3)
		return cad.V3(a[0], a[1], a[2])
	}
	frame := func(id string) (cad.Vec3, cad.Vec3, cad.Vec3, cad.Vec3) {
		r := links(id, 3)
		o, z, x := vector(r[0]), vector(r[1]), vector(r[2])
		return o, x, z.Cross(x), z
	}

	type support struct{ id, ellipse, cone, plane, pc string }
	var checks []support
	rims, joints := 0, 0
	for id, e := range entities {
		if !strings.HasPrefix(e, "SURFACE_CURVE(") {
			continue
		}
		ids := refs.FindAllString(e, -1)
		if len(ids) == 0 || !strings.HasPrefix(entities[ids[0]], "ELLIPSE(") {
			continue
		}
		if len(ids) != 3 {
			t.Fatal("incomplete elliptic STEP edge", id)
		}
		n, plane := len(checks), ""
		for _, p := range ids[1:] {
			pair := links(p, 2)
			switch {
			case strings.HasPrefix(entities[pair[0]], "PLANE("):
				plane = pair[0]
			case strings.HasPrefix(entities[pair[0]], "CONICAL_SURFACE("):
				checks = append(checks, support{id: id, ellipse: ids[0], cone: pair[0], pc: links(pair[1], 2)[0]})
			}
		}
		switch {
		case plane != "" && len(checks) == n+1:
			rims++
			checks[n].plane = plane
		case plane == "" && len(checks) == n+2 && checks[n].cone != checks[n+1].cone:
			joints++
		default:
			t.Fatal("lost ellipse supports", id)
		}
	}
	if rims != wantRims || joints != wantJoints {
		t.Fatalf("found %d STEP rims and %d conic joints, expected %d and %d", rims, joints, wantRims, wantJoints)
	}
	for _, c := range checks {
		id, ellipse, cone, pc := c.id, c.ellipse, c.cone, c.pc
		if !strings.HasPrefix(entities[pc], "B_SPLINE_CURVE_WITH_KNOTS(") {
			t.Fatal("lost cone pcurve", id)
		}
		center, ex, ey, _ := frame(links(ellipse, 1)[0])
		radii := tuple(ellipse, 2)
		origin, x, y, z := frame(links(cone, 1)[0])
		var base, normal cad.Vec3
		if c.plane != "" {
			base, _, _, normal = frame(links(c.plane, 1)[0])
		}
		spec := tuple(cone, 2)

		groups := args.FindAllStringSubmatch(entities[pc], -1)
		if len(groups) != 3 {
			t.Fatal("unexpected STEP spline", pc)
		}
		degree, err := strconv.Atoi(strings.Split(entities[pc], ",")[1])
		if err != nil || degree < 1 {
			t.Fatal("spline degree", pc)
		}
		var poles []cad.Vec2
		for _, pole := range strings.Split(groups[0][1], ",") {
			p := tuple(pole, 2)
			poles = append(poles, cad.V2(p[0], p[1]))
		}
		mult, distinct := strings.Split(groups[1][1], ","), strings.Split(groups[2][1], ",")
		if len(mult) != len(distinct) || len(distinct) < 2 {
			t.Fatal("STEP knot sequence", pc)
		}
		var knots []float64
		for i, s := range distinct {
			m, err := strconv.Atoi(mult[i])
			if err != nil || m < 1 || m > degree+1 {
				t.Fatal("STEP knot multiplicity", pc)
			}
			for range m {
				knots = append(knots, number(s))
			}
		}
		if len(knots) != len(poles)+degree+1 || len(poles) <= degree || !(knots[degree] < knots[len(poles)]) {
			t.Fatal("inconsistent STEP spline", pc)
		}
		// de Boor in the edge's original parameter, including both endpoints.
		work := make([]cad.Vec2, degree+1)
		var gap, planeGap float64
		for span := degree; span < len(poles); span++ {
			a, b := knots[span], knots[span+1]
			if a == b {
				continue
			}
			if !(a < b) {
				t.Fatal("reversed STEP interval", pc)
			}
			for k := range 129 {
				u := a + (b-a)*float64(k)/128
				copy(work, poles[span-degree:span+1])
				for r := 1; r <= degree; r++ {
					for j := degree; j >= r; j-- {
						i := span - degree + j
						w := (u - knots[i]) / (knots[i+degree-r+1] - knots[i])
						work[j] = work[j-1].Add(work[j].Sub(work[j-1]).Scale(w))
					}
				}
				uv := work[degree]
				// ISO 10303-42 cone v is the axial coordinate. OCCT's in-memory
				// v measures distance along the generator instead.
				radius := spec[0] + uv.Y*math.Tan(spec[1])
				q := origin.Add(x.Scale(radius * math.Cos(uv.X))).Add(y.Scale(radius * math.Sin(uv.X))).Add(z.Scale(uv.Y))
				p := center.Add(ex.Scale(radii[0] * math.Cos(u))).Add(ey.Scale(radii[1] * math.Sin(u)))
				gap = math.Max(gap, p.Dist(q))
				planeGap = math.Max(planeGap, math.Abs(p.Sub(base).Dot(normal)))
			}
		}
		if !(gap <= 2e-9 && planeGap <= 1e-11) {
			t.Errorf("STEP %s: ellipse %s to cone pcurve %s %.9g mm, plane %.9g mm", id, ellipse, pc, gap, planeGap)
		}
	}
}

func TestNativeSTEPConicSlot(t *testing.T) {
	requireOCCT(t)
	for _, mode := range []string{"next", "reverse"} {
		t.Run(mode, func(t *testing.T) {
			d, vol := inclinedSlot(t, mode)
			p, err := d.ExactHistory(d.Rebuild())
			if err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			part, err := Evaluate(p, "step", &buf)
			if err != nil || part.Readback == nil || part.Readback.Solids != 2 || part.Readback.Faces != 12 {
				t.Fatalf("STEP slot: %+v %v", part, err)
			}
			assertRelNear(t, "STEP slot volume", part.Readback.Volume, 80000+vol, 1e-7)
			checkSTEPConics(t, buf.Bytes(), 2)
			// Exercise both STEP translators. Reuse one XDE product twice,
			// including a rotated, non-axial placement of the same definition.
			asm := &cad.ExactAssemblyPlan{Parts: []*cad.ExactPlan{p}, Instances: []cad.ExactInstance{
				{ID: "a", Name: "Slot A", Pose: cad.IdentityPose()},
				{ID: "b", Name: "Slot B", Pose: cad.Pose{Pos: cad.V3(100, 50, -30), Rot: cad.QuatFromAxisAngle(cad.V3(1, 2, -1), .7)}},
			}}
			buf.Reset()
			rep, err := EvaluateAssembly(asm, "step", &buf)
			if err != nil || rep.Readback == nil || rep.Readback.Solids != 4 || rep.Readback.Faces != 24 || rep.Parts != 1 || rep.Instances != 2 {
				t.Fatalf("XDE slots: %+v %v", rep, err)
			}
			assertRelNear(t, "XDE slot volume", rep.Readback.Volume, 2*(80000+vol), 1e-7)
			checkSTEPConics(t, buf.Bytes(), 2)
		})
	}
}
