package exchange

import (
	"bytes"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"math"
	"testing"
)

// ruledSurfaceArea integrates ||dS/du x dS/dv|| over [u0,u1] x [v0,v1] for the
// ruled surface S(u,v) = (1-v)*p(u) + v*q(u) using 2D composite Simpson's rule.
func ruledSurfaceArea(u0, u1, v0, v1 float64, nu, nv int, p, dp, q, dq func(float64) cad.Vec3) float64 {
	if nu%2 != 0 {
		nu++
	}
	if nv%2 != 0 {
		nv++
	}
	du := (u1 - u0) / float64(nu)
	dv := (v1 - v0) / float64(nv)
	weight := func(i, n int) float64 {
		if i == 0 || i == n {
			return 1
		}
		if i%2 == 1 {
			return 4
		}
		return 2
	}
	var sum float64
	for iu := 0; iu <= nu; iu++ {
		u := u0 + float64(iu)*du
		pu, dpu := p(u), dp(u)
		qu, dqu := q(u), dq(u)
		dvVec := qu.Sub(pu)
		wu := weight(iu, nu)
		for iv := 0; iv <= nv; iv++ {
			v := v0 + float64(iv)*dv
			duVec := dpu.Scale(1 - v).Add(dqu.Scale(v))
			sum += wu * weight(iv, nv) * duVec.Cross(dvVec).Len()
		}
	}
	return sum * du * dv / 9.0
}

func makeSquareSketch(id string, z, halfSide float64) *cad.Sketch {
	pl := cad.PlaneXY()
	pl.Origin.Z = z
	pts := []cad.Vec2{
		cad.V2(-halfSide, -halfSide),
		cad.V2(halfSide, -halfSide),
		cad.V2(halfSide, halfSide),
		cad.V2(-halfSide, halfSide),
	}
	s := &cad.Sketch{ID: id, Name: id, Plane: pl}
	for i := range pts {
		s.Entities = append(s.Entities, &cad.Entity{
			ID:   id + string(rune('a'+i)),
			Kind: cad.EntityLine,
			Pts:  []cad.Vec2{pts[i], pts[(i+1)%len(pts)]},
		})
	}
	return s
}

func makeCircleSketch(id string, cx, cy, z, r float64) *cad.Sketch {
	pl := cad.PlaneXY()
	pl.Origin.Z = z
	return &cad.Sketch{
		ID:    id,
		Name:  id,
		Plane: pl,
		Entities: []*cad.Entity{
			{ID: id + "c", Kind: cad.EntityCircle, Pts: []cad.Vec2{cad.V2(cx, cy)}, Radius: r},
		},
	}
}

// The area reference is independent of OCCT, and does not use tessellation.
func transitionFixture(kind string) (*cad.Document, float64, float64) {
	d := cad.NewDocument()
	loft := &cad.Feature{ID: "loft", Name: "变径接头", Kind: cad.FeatSurfaceLoft, Op: "surface", ProfileSketchIDs: []string{"a", "b"}}
	d.Features = []*cad.Feature{loft}
	switch kind {
	case "squareRound", "roundSquare", "halfSquareRound":
		const halfSide = 20.0
		const radius = 12.0
		const height = 36.0

		// Exact ruled area for one of the 4 symmetric quarters:
		// Square edge from (-a,-a,0) to (a,-a,0) matched with quarter-circle from -3*pi/4 to -pi/4 at z=H.
		quarterArea := ruledSurfaceArea(0, 1, 0, 1, 256, 64,
			func(u float64) cad.Vec3 { return cad.V3(-halfSide+2*halfSide*u, -halfSide, 0) },
			func(float64) cad.Vec3 { return cad.V3(2*halfSide, 0, 0) },
			func(u float64) cad.Vec3 {
				ang := -0.75*math.Pi + 0.5*math.Pi*u
				return cad.V3(radius*math.Cos(ang), radius*math.Sin(ang), height)
			},
			func(u float64) cad.Vec3 {
				ang := -0.75*math.Pi + 0.5*math.Pi*u
				return cad.V3(-0.5*math.Pi*radius*math.Sin(ang), 0.5*math.Pi*radius*math.Cos(ang), 0)
			},
		)
		fullArea := 4 * quarterArea
		d.Sketches = []*cad.Sketch{makeSquareSketch("a", 0, halfSide), makeCircleSketch("b", 0, 0, height, radius)}
		if kind == "roundSquare" {
			loft.ProfileSketchIDs = []string{"b", "a"}
		}
		if kind == "halfSquareRound" {
			d.Features = append(d.Features, &cad.Feature{ID: "half", Kind: cad.FeatSurfaceTrim, SourceFeature: "loft", TrimPlane: "Right"})
			fullArea *= .5
		}
		return d, 0, fullArea
	case "eccentric", "eccentricHalf", "doubleCone":
		const (
			r1 = 24.0
			r2 = 10.0
			dx = 14.0
			dy = 6.0
			h  = 36.0
		)

		eccentricIntegral := func(v0, v1 float64) float64 {
			return ruledSurfaceArea(0, 2*math.Pi, v0, v1, 512, 64,
				func(th float64) cad.Vec3 { return cad.V3(r1*math.Cos(th), r1*math.Sin(th), 0) },
				func(th float64) cad.Vec3 { return cad.V3(-r1*math.Sin(th), r1*math.Cos(th), 0) },
				func(th float64) cad.Vec3 { return cad.V3(dx+r2*math.Cos(th), dy+r2*math.Sin(th), h) },
				func(th float64) cad.Vec3 { return cad.V3(-r2*math.Sin(th), r2*math.Cos(th), 0) },
			)
		}
		d.Sketches = []*cad.Sketch{makeCircleSketch("a", 0, 0, 0, r1), makeCircleSketch("b", dx, dy, h, r2)}
		if kind == "eccentricHalf" {
			d.Features = append(d.Features, &cad.Feature{ID: "cut", Kind: cad.FeatSurfaceTrim, SourceFeature: "loft", TrimPlane: "Front", TrimOffset: h / 2})
			return d, 0, eccentricIntegral(.5, 1)
		}
		if kind == "doubleCone" {
			d.Sketches = append(d.Sketches, makeCircleSketch("c", 0, 0, 2*h, r1))
			loft.ProfileSketchIDs = append(loft.ProfileSketchIDs, "c")
			return d, 0, 2 * eccentricIntegral(0, 1)
		}
		return d, 0, eccentricIntegral(0, 1)
	case "doubleMiter":
		const r, h = 20., 80.
		const z1, z2 = 22., 62.
		const ang1, ang2 = math.Pi / 6, -25 * math.Pi / 180.
		// The two sinusoidal offsets integrate to zero over one revolution.
		d.Sketches = []*cad.Sketch{makeCircleSketch("tube", 0, 0, 0, r)}
		d.RefPlanes = []*cad.RefPlane{
			{ID: "p1", Name: "下斜切面", Kind: "normal", Points: []cad.Vec3{cad.V3(0, 0, z1), cad.V3(math.Sin(ang1), 0, math.Cos(ang1))}},
			{ID: "p2", Name: "上斜切面", Kind: "normal", Points: []cad.Vec3{cad.V3(0, 0, z2), cad.V3(0, math.Sin(ang2), math.Cos(ang2))}},
		}
		d.Features = []*cad.Feature{
			{ID: "cyl", Name: "圆管", Kind: cad.FeatSurfaceExtrude, Op: "surface", SketchID: "tube", Depth: h},
			{ID: "cut1", Name: "下斜切", Kind: cad.FeatSurfaceTrim, Op: "surface", SourceFeature: "cyl", TrimPlane: "p1"},
			{ID: "cut2", Name: "上斜切", Kind: cad.FeatSurfaceTrim, Op: "surface", SourceFeature: "cut1", TrimPlane: "p2", Reverse: true},
		}
		return d, 0, 2 * math.Pi * r * (z2 - z1)
	case "openHook":
		// Open profile with arcs at both endpoints:
		// 1. 180° CW semicircle: center (0,0), r=8, from (-8,0) to (8,0) via (0,8).
		// 2. Straight line: from (8,0) to (28,0), length=20.
		// 3. 225° CCW arc (>180°): center (28,-10), r=10, from (28,0) (90°) CCW to (-45° => 315°).
		const (
			r1    = 8.0
			lineL = 20.0
			r2    = 10.0
			d1    = 18.0
			d2    = 12.0
		)
		endAng := -math.Pi / 4
		arc2End := cad.V2(28+r2*math.Cos(endAng), -10+r2*math.Sin(endAng))

		sk := &cad.Sketch{
			ID:    "hook",
			Name:  "端点弧形",
			Plane: cad.PlaneXY(),
			Entities: []*cad.Entity{
				{ID: "a1", Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(0, 0), cad.V2(-r1, 0), cad.V2(r1, 0)}, CW: true},
				{ID: "l1", Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(r1, 0), cad.V2(r1+lineL, 0)}},
				{ID: "a2", Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(r1+lineL, -r2), cad.V2(r1+lineL, 0), arc2End}},
			},
		}

		d.Sketches = []*cad.Sketch{sk}
		d.Features = []*cad.Feature{
			{ID: "ext", Name: "双向拉伸", Kind: cad.FeatSurfaceExtrude, Op: "surface", SketchID: "hook", Depth: d1, Both: true, Depth2: d2},
		}
		wantArea := (d1 + d2) * (r1*math.Pi + lineL + r2*(5*math.Pi/4))
		return d, 0, wantArea
	case "twoSheets":
		mixed, volume, area := ruledFixture("mixed")
		l, _, _ := ruledFixture("angle")
		s := l.Sketches[0]
		s.ID = "corner"
		s.Plane = cad.PlaneXZ()
		s.Plane.Origin.X = -50
		mixed.Sketches = append(mixed.Sketches, s)
		mixed.Features = append(mixed.Features, &cad.Feature{ID: "angle", Kind: cad.FeatSurfaceExtrude, SketchID: s.ID, Depth: 20})
		return mixed, volume, area + 34*20
	}
	panic(kind)
}

func TestRejectNonModifyingSheetCuts(t *testing.T) {
	requireOCCT(t)
	for _, tc := range []struct {
		name, fixture, plane string
		offset               float64
		normal               cad.Vec3
	}{
		{"missKeep", "cylinder", "Front", -5, cad.V3(0, 0, 1)},
		{"missDrop", "cylinder", "Front", 35, cad.V3(0, 0, 1)},
		{"atBase", "cylinder", "Front", 0, cad.V3(0, 0, 1)},
		{"atEnd", "cylinder", "Front", 30, cad.V3(0, 0, 1)},
		{"touchKeep", "cylinder", "Right", -15, cad.V3(1, 0, 0)},
		{"touchDrop", "cylinder", "Right", 15, cad.V3(1, 0, 0)},
		{"coplanar", "angle", "Top", 0, cad.V3(0, 1, 0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, _, _ := ruledFixture(tc.fixture)
			// Generate a good plan first. Replace just the last cut to exercise
			// both the Go geometry guard and the worker's independent validation.
			cut := &cad.Feature{ID: "cut", Kind: cad.FeatSurfaceTrim, SourceFeature: "x", TrimPlane: "Front", TrimOffset: 10}
			doc.Features = []*cad.Feature{doc.Features[0], cut}
			plan, err := doc.ExactHistory(doc.Rebuild())
			if err != nil {
				t.Fatal(err)
			}
			cut.TrimPlane, cut.TrimOffset = tc.plane, tc.offset
			b := doc.Rebuild()
			if cut.Error == "" || doc.CheckGeometryHistory(b) == nil {
				t.Fatal("accepted ineffective trim", tc.name)
			}
			if _, err = doc.ExactHistory(b); err == nil {
				t.Fatal("emitted invalid history")
			}
			v := plan.Steps[0].Values
			pt, n := tc.normal.Scale(tc.offset), tc.normal
			copy(v[len(v)-6:], []float64{pt.X, pt.Y, pt.Z, n.X, n.Y, n.Z})
			var buf bytes.Buffer
			if _, err = Evaluate(plan, "step", &buf); err == nil || buf.Len() != 0 {
				t.Fatal("worker accepted ineffective trim", tc.name, err)
			}
		})
	}
}

func TestApproximateSheetNotExact(t *testing.T) {
	doc, _, _ := ruledFixture("cylinder")
	doc.Sketches[0].Entities[0] = &cad.Entity{ID: "ellipse", Kind: cad.EntityEllipse, Pts: []cad.Vec2{cad.V2(0, 0)}, Rx: 18, Ry: 10, EndAngle: math.Pi}
	b := doc.Rebuild()
	if err := doc.CheckGeometryHistory(b); err != nil || !b.Surfaces[0].ApproxInput {
		t.Fatal(err)
	}
	if _, err := doc.ExactHistory(b); err == nil {
		t.Fatal("faceted partial ellipse emitted as exact")
	}
}
