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
	checkSTEPSections(t, data, "ELLIPSE", "CONICAL_SURFACE", wantRims, wantJoints)
}

func checkSTEPSections(t *testing.T, data []byte, curveType, wallType string, wantRims, wantJoints int) {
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

	type support struct{ id, conic, wall, plane, pc string }
	var checks []support
	rims, joints := 0, 0
	for id, e := range entities {
		if !strings.HasPrefix(e, "SURFACE_CURVE(") {
			continue
		}
		ids := refs.FindAllString(e, -1)
		if len(ids) == 0 || !strings.HasPrefix(entities[ids[0]], curveType+"(") {
			continue
		}
		if len(ids) != 3 {
			t.Fatal("incomplete STEP conic edge", id)
		}
		n, plane := len(checks), ""
		for _, p := range ids[1:] {
			pair := links(p, 2)
			switch {
			case strings.HasPrefix(entities[pair[0]], "PLANE("):
				plane = pair[0]
			case strings.HasPrefix(entities[pair[0]], wallType+"("):
				checks = append(checks, support{id: id, conic: ids[0], wall: pair[0], pc: links(pair[1], 2)[0]})
			}
		}
		switch {
		case plane != "" && len(checks) == n+1:
			rims++
			checks[n].plane = plane
		case plane == "" && len(checks) == n+2 && checks[n].wall != checks[n+1].wall:
			joints++
		default:
			t.Fatal("lost conic supports", id)
		}
	}
	if rims != wantRims || joints != wantJoints {
		t.Fatalf("found %d STEP rims and %d conic joints, expected %d and %d", rims, joints, wantRims, wantJoints)
	}
	for _, c := range checks {
		id, conic, wall, pc := c.id, c.conic, c.wall, c.pc
		if !strings.HasPrefix(entities[pc], "B_SPLINE_CURVE_WITH_KNOTS(") {
			t.Fatal("lost conic pcurve", id)
		}
		center, ex, ey, _ := frame(links(conic, 1)[0])
		var conicPoint func(float64) cad.Vec3
		if curveType == "PARABOLA" {
			f := tuple(conic, 1)[0]
			conicPoint = func(u float64) cad.Vec3 {
				return center.Add(ex.Scale(u * u / (4 * f))).Add(ey.Scale(u))
			}
		} else {
			radii := tuple(conic, 2)
			conicPoint = func(u float64) cad.Vec3 {
				sine, cosine := math.Sincos(u)
				if curveType == "HYPERBOLA" {
					sine, cosine = math.Sinh(u), math.Cosh(u)
				}
				return center.Add(ex.Scale(radii[0] * cosine)).Add(ey.Scale(radii[1] * sine))
			}
		}
		origin, x, y, z := frame(links(wall, 1)[0])
		var base, normal cad.Vec3
		if c.plane != "" {
			base, _, _, normal = frame(links(c.plane, 1)[0])
		}
		var radius, slope float64
		if wallType == "CYLINDRICAL_SURFACE" {
			radius = tuple(wall, 1)[0]
		} else {
			spec := tuple(wall, 2)
			radius, slope = spec[0], math.Tan(spec[1])
		}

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
				r := radius + uv.Y*slope
				q := origin.Add(x.Scale(r * math.Cos(uv.X))).Add(y.Scale(r * math.Sin(uv.X))).Add(z.Scale(uv.Y))
				p := conicPoint(u)
				gap = math.Max(gap, p.Dist(q))
				planeGap = math.Max(planeGap, math.Abs(p.Sub(base).Dot(normal)))
			}
		}
		if !(gap <= 2e-9 && planeGap <= 1e-11) {
			t.Errorf("STEP %s: %s %s to %s pcurve %s %.9g mm, plane %.9g mm", id, curveType, conic, wallType, pc, gap, planeGap)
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

// These drafts produce exact hyperbolic joints but previously reached
// 2.2e-7 mm discrepancy on both cones after a STEP exchange.
func TestNativeSTEPHyperbolicLens(t *testing.T) {
	requireOCCT(t)
	for _, k := range []float64{-.605, .65} {
		d := nativeLens(t, false)
		d.Sketches[0].Plane = cad.PlaneXY()
		d.Features[0].Draft = math.Atan(k) * 180 / math.Pi
		p, err := d.ExactHistory(d.Rebuild())
		if err != nil || len(p.Steps) != 1 || p.Steps[0].Values[0] != 15 {
			t.Fatalf("lens plan: %v", err)
		}
		var out bytes.Buffer
		report, err := Evaluate(p, "step", &out)
		if err != nil || report.Readback == nil || report.Readback.Solids != 1 || report.Readback.Planes != 2 || report.Readback.Faces != 4 {
			t.Fatalf("lens STEP: %v %+v", err, report.Readback)
		}
		assertRelNear(t, "lens STEP", report.Readback.Volume, lensVolume(10, 6, k, 5), 1e-7)
		checkSTEPSections(t, out.Bytes(), "HYPERBOLA", "CONICAL_SURFACE", 0, 2)
	}
}

// No draft is involved. A tilted cap cuts two cylindrical half-walls.
// Rotate the plane about Z in the second fixture to move the trim seam.
func TestNativeSTEPCylindricalRims(t *testing.T) {
	requireOCCT(t)
	for _, tc := range []struct{ r, g, angle float64 }{{1, 2, 0}, {5.8, 1, .6}} {
		h := 1.3 * tc.r * (1 + tc.g)
		d, _, _, _ := makeInclinedDraft(t, "offset", h, tc.g)
		sin, cos := math.Sincos(tc.angle)
		pl := &d.Sketches[0].Plane
		pl.XDir, pl.YDir = cad.V3(cos, -sin, 0), cad.V3(sin, cos, -tc.g).Unit()
		s, f := d.Sketches[1], d.Features[1]
		f.ContourIDs, f.Draft = nil, 0
		s.Entities = []*cad.Entity{{ID: "outer", Kind: cad.EntityCircle, Radius: tc.r, Pts: []cad.Vec2{{}}}}
		p, err := d.ExactHistory(d.Rebuild())
		if err != nil || len(p.Steps) != 2 || p.Steps[1].Values[0] != 8 {
			t.Fatalf("cylinder plan: %v", err)
		}
		var out bytes.Buffer
		report, err := Evaluate(p, "step", &out)
		if err != nil || report.Readback == nil || report.Readback.Solids != 2 || report.Readback.Cylinders != 2 || report.Readback.Faces != 10 {
			t.Fatalf("cylinder STEP: %v %+v", err, report.Readback)
		}
		assertRelNear(t, "cylinder STEP", report.Readback.Volume, 80000+math.Pi*tc.r*tc.r*h, 1e-7)
		checkSTEPSections(t, out.Bytes(), "ELLIPSE", "CYLINDRICAL_SURFACE", 2, 0)
	}
}

// The moving chord y=-k*z of a half-lens meets its tapered disks on
// two parabolas. The remaining two-cone junction is one hyperbolic arc.
// Reference volumes integrate 2*(sqrt((10+k*z)²-y²)-6) between that
// chord and the junction y=sqrt((10+k*z)²-36), from z=0 to z=5.
func TestNativeSTEPParabolicRims(t *testing.T) {
	requireOCCT(t)
	for _, tc := range []struct{ k, volume float64 }{{-.5, 97.25697497206231}, {.8, 584.3423294125819}} {
		d := nativeLens(t, false)
		s, f := d.Sketches[0], d.Features[0]
		s.Plane = cad.PlaneXY()
		a, b, c := cad.V2(4, 0), cad.V2(0, 8), cad.V2(-4, 0)
		s.Entities = []*cad.Entity{
			{ID: "left", Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(-6, 0), a, b}, Radius: 10},
			{ID: "right", Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(6, 0), b, c}, Radius: 10},
			{ID: "chord", Kind: cad.EntityLine, Pts: []cad.Vec2{c, a}},
		}
		f.ContourIDs, f.Draft = nil, math.Atan(tc.k)*180/math.Pi
		p, err := d.ExactHistory(d.Rebuild())
		if err != nil || len(p.Steps) != 1 || p.Steps[0].Values[0] != 15 {
			t.Fatalf("half-lens plan: %v", err)
		}
		var out bytes.Buffer
		report, err := Evaluate(p, "step", &out)
		if err != nil || report.Readback == nil || report.Readback.Solids != 1 || report.Readback.Faces != 5 || report.Readback.Planes != 3 {
			t.Fatalf("half-lens STEP: %v %+v", err, report.Readback)
		}
		assertRelNear(t, "half-lens STEP", report.Readback.Volume, tc.volume, 1e-7)
		checkSTEPSections(t, out.Bytes(), "PARABOLA", "CONICAL_SURFACE", 2, 0)
		checkSTEPSections(t, out.Bytes(), "HYPERBOLA", "CONICAL_SURFACE", 0, 1)
	}
}
