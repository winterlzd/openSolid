package cad

import (
	"math"
	"testing"
)

// An independent composite Simpson reference for the smooth test curves.
func referenceTextLength(end float64, speed func(float64) float64) float64 {
	const n = 8192
	h := end / n
	sum := speed(0) + speed(end)
	for i := 1; i < n; i++ {
		sum += float64(2+2*(i%2)) * speed(float64(i)*h)
	}
	return h * sum / 3
}

func checkTextFrame(t *testing.T, guide *Entity, distance float64, wantPos, wantTan Vec2) {
	t.Helper()
	guide.ID, guide.Construction = "guide", true
	label := &Entity{ID: "text", Kind: EntityText, Pts: []Vec2{{}}, Text: "I", TextHeight: 5, TextCurveID: guide.ID}
	s := &Sketch{ID: "s", Plane: PlaneXY(), Entities: []*Entity{guide, label}}
	frame, err := textBaseline(s, guide.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	pos, tan, err := frame(distance)
	if err != nil || pos.Dist(wantPos) > 5e-9 || tan.Dist(wantTan) > 5e-9 {
		t.Fatalf("%s at %.9g mm: origin %v tangent %v, want %v %v, %v", guide.Kind, distance, pos, tan, wantPos, wantTan, err)
	}
	info := s.ExactProfile()
	if !info.Eligible || info.Lines != 4 || math.Abs(info.Area-4) > 1e-8 {
		t.Fatalf("glyph profile %+v", info)
	}
}

func TestTextBaselineStraightGuide(t *testing.T) {
	for _, kind := range []EntityKind{EntityLine, EntityCenterline, EntitySpline} {
		guide := &Entity{Kind: kind, Pts: []Vec2{{3, 4}, {6, 8}}}
		checkTextFrame(t, guide, 7, V2(7.2, 9.6), V2(.6, .8))
	}
}

func TestTextBaselineEllipseArcLength(t *testing.T) {
	const rx, ry, tilt = 62., 7., .39
	center := V2(3, -8)
	point := func(a float64) Vec2 {
		return center.Add(V2(rx*math.Cos(a), ry*math.Sin(a)).Rotate(tilt))
	}
	for _, tc := range []struct {
		kind              EntityKind
		start, end, angle float64
		cw                bool
	}{
		{EntityEllipse, 0, 0, 5.91, false},
		{EntityEllipse, -.27, 1.43, .85, false},
		{EntityPartialEllipse, .4, 1., -3.19, true},
	} {
		guide := &Entity{Kind: tc.kind, Pts: []Vec2{center}, Rx: rx, Ry: ry, Rotation: tilt, CW: tc.cw, StartAngle: tc.start, EndAngle: tc.end}
		sign := math.Copysign(1, tc.angle-tc.start)
		dist := referenceTextLength(math.Abs(tc.angle-tc.start), func(u float64) float64 {
			a := tc.start + sign*u
			return math.Hypot(rx*math.Sin(a), ry*math.Cos(a))
		})
		tangent := V2(-rx*math.Sin(tc.angle), ry*math.Cos(tc.angle)).Rotate(tilt).Scale(sign).Unit()
		checkTextFrame(t, guide, dist, point(tc.angle), tangent)
		if tc.kind == EntityPartialEllipse {
			guide.StartAngle, guide.EndAngle = 0, 0
			guide.Pts = []Vec2{center, point(tc.start), point(tc.end)}
			checkTextFrame(t, guide, dist, point(tc.angle), tangent)
		}
	}
}

func TestTextBaselineSplineArcLength(t *testing.T) {
	// Uniform-length chords give simple polynomial spans. The first starts
	// with the end slope from the phantom point, the second with a level tangent.
	const u = .37
	guide := &Entity{Kind: EntitySpline, Pts: []Vec2{{}, {20, 20}, {40, 0}, {60, 20}}}
	head := referenceTextLength(1, func(t float64) float64 { return math.Hypot(1, 1+2*t-3*t*t) })
	next := referenceTextLength(u, func(t float64) float64 { return math.Hypot(1, 6*t*(t-1)) })
	checkTextFrame(t, guide, 20*head, V2(20, 20), V2(1, 0))
	checkTextFrame(t, guide, 20*(head+next), V2(20*(1+u), 20*(1-3*u*u+2*u*u*u)), V2(1, 6*u*(u-1)).Unit())

	// A closed uniform square spline has four rotated copies of one span.
	guide.Closed = true
	guide.Pts = []Vec2{{}, {20, 0}, {20, 20}, {0, 20}}
	quarter := 20 * referenceTextLength(1, func(t float64) float64 { return math.Hypot(.5+3*t*(1-t), t-.5) })
	checkTextFrame(t, guide, 2.5*quarter, V2(10, 22.5), V2(-1, 0))
	endTan := V2(1, -1).Unit()
	checkTextFrame(t, guide, 4*quarter+7, endTan.Scale(7), endTan)
}

func TestTextBaselineRejectsHiddenStationaryPoint(t *testing.T) {
	// x'(t) = (t-r)^2, y'(t) = 0 vanishes away from the usual quadrature nodes.
	const r = .4137
	if regularTextDerivative(V2(r*r, 0), V2(r*r-r, 0), V2((1-r)*(1-r), 0), 1e-12, 36) {
		t.Fatal("stationary cubic treated as regular")
	}
	budget := textLengthBudget(0)
	if _, err := budget.length(textSpan{}, 0, 1, textLengthTol, 0); err == nil {
		t.Fatal("empty quadrature budget accepted")
	}
}

func TestTextBaselineNarrowReversal(t *testing.T) {
	// The reversal sits before the first Gauss node. Both unguarded
	// quadrature rules integrate nearly the same signed derivative here.
	const root, epsilon = .0042, 1e-8
	path := textSpan{derivative: func(t float64) Vec2 {
		return V2(t-root, epsilon)
	}}
	primitive := func(x float64) float64 {
		return .5 * (x*math.Hypot(x, epsilon) + epsilon*epsilon*math.Asinh(x/epsilon))
	}
	budget := textLengthBudget(textMaxQuadratures)
	got, err := budget.length(path, 0, 1, textLengthTol, 0)
	want := primitive(1-root) - primitive(-root)
	if err != nil || math.Abs(got-want) > textLengthTol {
		t.Fatalf("length %.12g, want %.12g: %v", got, want, err)
	}
}

func TestTextBaselineRejectsUnstableTangent(t *testing.T) {
	guide := &Entity{Kind: EntityPartialEllipse, Pts: []Vec2{{}}, Rx: 10, Ry: 1e-5, StartAngle: -.001, EndAngle: .1}
	frame, err := ellipseTextFrame(guide)
	if err != nil {
		t.Fatal(err)
	}
	length := referenceTextLength(.001, func(t float64) float64 { return math.Hypot(10*math.Sin(t), 1e-5*math.Cos(t)) })
	if _, _, err = frame(length); err == nil {
		t.Fatal("uncertain tangent accepted at a near-degenerate ellipse tip")
	}
}
