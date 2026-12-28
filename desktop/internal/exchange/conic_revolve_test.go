package exchange

import (
	"math"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func conicMeridianPart(e *cad.Entity, a, b cad.Vec2) (*cad.Document, *cad.Feature) {
	d := cad.NewDocument()
	d.RequireExact = true
	e.ID = "meridian"
	s := &cad.Sketch{ID: "section", Plane: cad.PlaneXY(), Support: "Front", Entities: []*cad.Entity{
		e, {ID: "chord", Kind: cad.EntityLine, Pts: []cad.Vec2{b, a}},
	}}
	f := &cad.Feature{ID: "source", Kind: cad.FeatRevolve, Name: "source", Op: "boss", SketchID: s.ID, Angle: 360, Axis: "x"}
	d.Sketches = []*cad.Sketch{s}
	d.Features = []*cad.Feature{f}
	return d, f
}

// Every check includes a strict native activation and an independent
// cold replay through the STEP writer and reader after a document save.
func TestNativeConicRevolution(t *testing.T) {
	requireOCCT(t)
	t.Run("poles after angle and weight edits", func(t *testing.T) {
		a, b := cad.V2(-6, 0), cad.V2(14, 0)
		e := &cad.Entity{Kind: cad.EntityConic, Pts: []cad.Vec2{a, b, {X: 4, Y: 5}}, Rho: .5}
		d, f := conicMeridianPart(e, a, b)
		// Revolve the polynomial then the hyperbolic segment with the
		// same poles. The integrals are pi * integral(y^2 dx).
		prev := checkBodyHistory(t, d, nil, 1, 200*math.Pi/3, 4)
		// A slender profile exposes a reversed periodic seam on STEP
		// import if a face reaches the pole over the whole turn.
		e.Pts[2].Y = 1
		prev = checkBodyHistory(t, d, prev, 1, 8*math.Pi/3, 4)
		e.Pts[2].Y = 5
		e.Rho = 2. / 3
		v := 4000 * math.Pi * (1 - math.Acosh(2)/math.Sqrt(3)) / 9
		prev = checkBodyHistory(t, d, prev, 1, v, 4)
		f.Angle = 150
		checkBodyHistory(t, d, prev, 1, v*150/360, 4)
	})
	t.Run("circular segment on chord", func(t *testing.T) {
		const r = 6.
		a, b := cad.V2(-r, 0), cad.V2(r, 0)
		w := math.Sqrt(.5)
		d, f := conicMeridianPart(&cad.Entity{Kind: cad.EntityConic, Pts: []cad.Vec2{a, b, {Y: -r}}, Rho: w / (1 + w)}, a, b)
		f.Axis, f.AxisEntityID = "entity", "chord"
		// y = r - sqrt(2*r^2 - x^2), -r <= x <= r.
		checkBodyHistory(t, d, nil, 1, math.Pi*r*r*r*(10./3-math.Pi), 0)
	})
	t.Run("parabolic two-direction", func(t *testing.T) {
		a, b := cad.V2(-4, 12), cad.V2(12, 12)
		d, f := conicMeridianPart(&cad.Entity{Kind: cad.EntityParabola, Pts: []cad.Vec2{{X: 4, Y: 12}, {X: 4, Y: 8}, a, b}}, a, b)
		f.Angle, f.Angle2, f.Both, f.Reverse = 116, 32, true, true
		// The parabolic segment has area 4*a*h/3 and centroid 2*h/5 from its chord.
		v := (4 * 8 * 4. / 3) * (12 - 2*4./5) * 148 * math.Pi / 180
		checkBodyHistory(t, d, nil, 1, v, 4)
	})
	t.Run("weighted meridian across control hull", func(t *testing.T) {
		a, b := cad.V2(-12.25, 9), cad.V2(8.25, 9)
		d, f := conicMeridianPart(&cad.Entity{Kind: cad.EntityConic, Pts: []cad.Vec2{a, b, {X: -2, Y: -3}}, Rho: 2. / 3}, a, b)
		f.Angle, f.Midplane = 150, true
		// For weight 2 this symmetric segment lies between radii 1 and
		// 9. Its tangent intersection is on the opposite side of the axis.
		areaFactor := (2 - math.Acosh(2)/math.Sqrt(3)) / 3
		yMoment := 20.5 * 12 * (9*areaFactor - 16*(areaFactor-1./3))
		checkBodyHistory(t, d, nil, 1, yMoment*150*math.Pi/180, -2)
	})
	t.Run("rotated ellipse custom axis", func(t *testing.T) {
		o, u := cad.V2(3, -9), cad.V2(.6, .8)
		center := o.Add(u.Scale(2)).Add(u.Perp().Scale(19))
		curve := &cad.Entity{Kind: cad.EntityPartialEllipse, Pts: []cad.Vec2{center}, Rx: 13, Ry: 6, Rotation: u.Angle(), EndAngle: math.Pi}
		d, f := conicMeridianPart(curve, center.Add(u.Scale(13)), center.Sub(u.Scale(13)))
		d.Sketches[0].Entities = append(d.Sketches[0].Entities, &cad.Entity{ID: "axis", Kind: cad.EntityCenterline, Construction: true, Pts: []cad.Vec2{o, o.Add(u.Scale(5))}})
		f.Axis, f.AxisEntityID = "entity", "axis"
		var prev *cad.BuildResult
		for _, ry := range []float64{6, 8} {
			curve.Ry = ry
			area := math.Pi * 13 * ry / 2
			v := area * 2 * math.Pi * (19 + 4*ry/(3*math.Pi))
			prev = checkBodyHistory(t, d, prev, 1, v, 4.2)
			if prev.Kernel.ReusedSteps != 0 {
				t.Fatal("stale meridian after radius edit")
			}
		}
	})
	t.Run("ellipsoid poles", func(t *testing.T) {
		center := cad.V2(5, 0)
		d, f := conicMeridianPart(&cad.Entity{Kind: cad.EntityPartialEllipse, Pts: []cad.Vec2{center}, Rx: 11, Ry: 7, EndAngle: math.Pi}, cad.V2(16, 0), cad.V2(-6, 0))
		f.Axis, f.AxisEntityID = "entity", "chord"
		checkBodyHistory(t, d, nil, 1, 4*math.Pi*11*7*7/3, 5)
	})
	t.Run("parabolic cut", func(t *testing.T) {
		a, b := cad.V2(-4, 6), cad.V2(4, 6)
		d, f := conicMeridianPart(&cad.Entity{Kind: cad.EntityParabola, Pts: []cad.Vec2{{Y: 3}, {Y: 2}, a, b}}, a, b)
		d.Sketches[0].Plane.Origin.Z = 9
		f.Op = "cut"
		d.Features = nil
		detailBlock(d, cad.PlaneXY())
		d.Features = append(d.Features, f)
		cut := 4 * 4 * 4. / 3 * (6 - 2*4./5) * 2 * math.Pi
		checkBodyHistory(t, d, nil, 1, 60*40*18-cut, 0)
	})
}

func TestNativeConicRevolutionAxisGuard(t *testing.T) {
	requireOCCT(t)
	a, b := cad.V2(-10.25, 9), cad.V2(10.25, 9)
	d, f := conicMeridianPart(&cad.Entity{Kind: cad.EntityConic, Pts: []cad.Vec2{a, b, {Y: -3}}, Rho: 2. / 3}, a, b)
	f.Angle = 145
	p, err := d.ExactHistory(d.Rebuild())
	if err != nil || len(p.Steps) != 1 || p.Steps[0].Values[35] != 4 {
		t.Fatal("missing rational quadratic", err)
	}
	if _, err = Evaluate(p, "", nil); err != nil {
		t.Fatal("valid control hull rejected", err)
	}
	// Bypass the Go-side guard on purpose. Translate the complete encoded
	// meridian to tangency and then through the axis between display samples.
	v := p.Steps[0].Values
	for _, delta := range []float64{1, .001} {
		v[5] -= delta
		v[7] -= delta
		for i := 35; i < len(v); i += 9 {
			v[i+2] -= delta
			v[i+4] -= delta
			if v[i] == 4 {
				v[i+6] -= delta
			}
		}
		if _, err = Evaluate(p, "", nil); err == nil || !strings.Contains(err.Error(), "旋转轴") {
			t.Fatalf("worker missed invalid meridian after shift %.6g: %v", delta, err)
		}
	}
}

func TestNativeArcSlotRevolution(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	// The slot is symmetric about the horizontal direction of its local
	// frame, so its mean radius about the axis x=3 is exactly 25 mm.
	slot := &cad.Entity{ID: "slot", Kind: cad.EntityCenterpointArcSlot, Pts: []cad.Vec2{{X: -22, Y: -7}}, Radius: 8, Width: 4, StartAngle: math.Pi/2 - .85, EndAngle: math.Pi/2 + .85}
	s := &cad.Sketch{ID: "profile", Support: "Front", Plane: cad.PlaneXY(), Entities: []*cad.Entity{slot,
		{ID: "axis", Kind: cad.EntityCenterline, Pts: []cad.Vec2{{X: 3, Y: -9}, {X: 3, Y: -4}}},
	}}
	d.Sketches = []*cad.Sketch{s}
	d.Features = []*cad.Feature{{ID: "revolve", Kind: cad.FeatRevolve, Name: "slot", Op: "boss", Axis: "entity", AxisEntityID: "axis", Angle: 360, SketchID: s.ID}}
	var prev *cad.BuildResult
	for _, cw := range []bool{false, true} {
		slot.CW = cw
		span := 1.7
		if cw {
			span = 2*math.Pi - span
		}
		area := 8*4*span + 4*math.Pi
		prev = checkBodyHistory(t, d, prev, 1, area*25*2*math.Pi, 3)
	}
}

func checkNativeConicPattern(t *testing.T, kind cad.FeatureKind) {
	t.Helper()
	requireOCCT(t)
	curve := &cad.Entity{Kind: cad.EntityPartialEllipse, Pts: []cad.Vec2{{X: 20}}, Rx: 8, Ry: 5, StartAngle: -math.Pi / 2, EndAngle: math.Pi / 2}
	d, f := conicMeridianPart(curve, cad.V2(20, -5), cad.V2(20, 5))
	f.Kind, f.Axis, f.Angle, f.Depth = kind, "y", 90, 5
	sites := &cad.Sketch{ID: "sites", Plane: cad.PlaneXY(), Support: "Front", Entities: []*cad.Entity{{ID: "copy", Kind: cad.EntityPoint, Pts: []cad.Vec2{{X: 125}}}}}
	d.Sketches = append(d.Sketches, sites)
	d.Features = append(d.Features, &cad.Feature{ID: "pattern", Kind: cad.FeatSketchPattern, SketchID: sites.ID, SourceFeature: f.ID, IndividualBodies: true})
	var prev *cad.BuildResult
	for _, r := range []float64{8, 10} {
		curve.Rx = r
		area := math.Pi * r * 5 / 2
		// First and second moments of a half ellipse. The copied tool must
		// stay centred on x=125 while the seed shape changes.
		mean := 4 * r / (3 * math.Pi)
		x, v := 20+mean, area*5
		if kind == cad.FeatRevolve {
			v = area * x * math.Pi / 2
			x = 2 * (400 + 40*mean + r*r/4) / (math.Pi * x)
		}
		prev = checkBodyHistory(t, d, prev, 2, 2*v, (125+x)/2)
	}
}
func TestNativeConicRevolutionPattern(t *testing.T) { checkNativeConicPattern(t, cad.FeatRevolve) }
func TestNativeConicExtrusionPattern(t *testing.T)  { checkNativeConicPattern(t, cad.FeatExtrude) }
