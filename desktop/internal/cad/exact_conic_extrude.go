package cad

import (
	"fmt"
	"math"
)

// The general segment/loop validator handles line and circular-arc slots.
// A bounded conic plus its chord has a simpler proof of closure: a regular
// positive-weight quadratic stays on one side of its chord, and an ellipse
// meets that chord only at its endpoints. Do not route other mixes through
// this shortcut, or advertise support for draft or offset.
func extrusionProfile(sk *Sketch, info *ExactProfileInfo) ([]float64, error) {
	return extrusionRegions(sk, info, nil)
}

func extrusionRegions(sk *Sketch, info *ExactProfileInfo, regions *[]profileRegion) ([]float64, error) {
	profile, err := sk.chordSection()
	if err != nil {
		return nil, err
	}
	if profile != nil {
		return profile.encode(info), nil
	}
	if sk.hasProfileEntity(EntityCenterpointArcSlot) {
		sk, err = expandArcSlots(sk)
		if err != nil {
			return nil, err
		}
	}
	return collectExactRegions(sk, info, nil, regions)
}

// A single bounded conic and its closing line share one validated
// representation for extrusion, revolution and driven pattern placement.
type chordSection struct {
	spans     []quadraticSpan
	lo, hi    Vec2
	area, gap float64
}

func (sk *Sketch) chordSection() (*chordSection, error) {
	if sk == nil {
		return nil, fmt.Errorf("草图为空")
	}
	var conic, chord *Entity
	var count int
	for _, e := range sk.Entities {
		if e == nil || e.Construction || e.Kind == EntityCenterline || e.Kind == EntityPoint {
			continue
		}
		count++
		switch e.Kind {
		case EntityPartialEllipse, EntityParabola, EntityConic:
			conic = e
		case EntityLine:
			chord = e
		}
	}
	if conic == nil || conic.ellipticTrim && count > 2 {
		return nil, nil
	}
	if count != 2 || chord == nil || len(chord.Pts) != 2 {
		return nil, fmt.Errorf("二次曲线截面需要单条曲线与一条直线闭合")
	}
	return chordProfile(conic, chord)
}

func arcSlotSpan(e *Entity) (float64, error) {
	span := directedSketchSpan(e.StartAngle, e.EndAngle, e.CW)
	if len(e.Pts) == 0 || !isFiniteVec2(e.Pts[0]) || !isFinite(span) ||
		!isFinite(e.Radius) || !isFinite(e.Width) || e.Width <= 0 || e.Radius <= e.Width/2+1e-5 ||
		math.Abs(span) < 1e-5 || math.Abs(span) >= 2*math.Pi-1e-4 {
		return 0, fmt.Errorf("中心点圆弧槽半径、宽度或圆弧范围无效")
	}
	return span, nil
}

func expandArcSlots(sk *Sketch) (*Sketch, error) {
	expanded := &Sketch{ID: sk.ID, Plane: sk.Plane}
	count := 0
	for _, e := range sk.Entities {
		if e != nil && !e.Construction && e.Kind != EntityCenterline && e.Kind != EntityPoint {
			count++
			if e.Kind == EntityCenterpointArcSlot {
				count += 3
			}
			if count > exactMaxProfileSegs {
				return nil, fmt.Errorf("精确轮廓最多支持 %d 段", exactMaxProfileSegs)
			}
		}
		if e == nil || e.Construction || e.Kind != EntityCenterpointArcSlot {
			expanded.Entities = append(expanded.Entities, e)
			continue
		}
		if _, err := arcSlotSpan(e); err != nil {
			return nil, err
		}
		arcs, _ := BuildCenterpointArcSlot(func(string) string { return e.ID }, e.Pts[0],
			e.Radius, e.StartAngle, e.EndAngle, e.Width, e.CW, false)
		if len(arcs) != 5 {
			return nil, fmt.Errorf("中心点圆弧槽构造失败")
		}
		expanded.Entities = append(expanded.Entities, arcs...)
	}
	return expanded, nil
}

type quadraticSpan struct {
	start, control, end Vec2
	weight              float64
}

func (q quadraticSpan) signedArea() float64 {
	factor, _, _ := quadraticFactors(q.weight)
	return factor * q.control.Sub(q.start).Cross(q.end.Sub(q.start))
}

func sketchQuadratics(e *Entity) ([]quadraticSpan, error) {
	for _, pt := range e.Pts {
		if !isFiniteVec2(pt) {
			return nil, fmt.Errorf("二次曲线控制点坐标无效")
		}
	}
	switch e.Kind {
	case EntityConic:
		rho := e.Rho
		if rho == 0 {
			rho = .5
		}
		if len(e.Pts) != 3 || !isFinite(rho) || rho <= .01 || rho >= .99 {
			return nil, fmt.Errorf("二次曲线需要起点、终点、切线交点和有效的 rho")
		}
		return []quadraticSpan{{e.Pts[0], e.Pts[2], e.Pts[1], rho / (1 - rho)}}, nil
	case EntityParabola:
		if len(e.Pts) != 4 {
			return nil, fmt.Errorf("抛物线需要焦点、顶点及两个端点")
		}
		focus, apex := e.Pts[0], e.Pts[1]
		p := focus.Dist(apex)
		if !isFinite(p) || p < 1e-6 {
			return nil, fmt.Errorf("抛物线焦距无效")
		}
		u := focus.Sub(apex).Unit()
		v := u.Perp()
		a, b := e.Pts[2].Sub(apex).Dot(v), e.Pts[3].Sub(apex).Dot(v)
		if math.Abs(b-a) < 1e-6 {
			return nil, fmt.Errorf("抛物线端点退化")
		}
		// Polar form of the same y²/(4p) used by the sketch evaluator.
		pole := func(x, y float64) Vec2 {
			return apex.Add(u.Scale(x * y / (4 * p))).Add(v.Scale((x + y) * .5))
		}
		return []quadraticSpan{{pole(a, a), pole(a, b), pole(b, b), 1}}, nil
	case EntityPartialEllipse:
		if len(e.Pts) < 1 || !isFinite(e.Rx) || !isFinite(e.Ry) || !isFinite(e.Rotation) ||
			e.Rx <= 1e-7 || e.Ry <= 1e-7 {
			return nil, fmt.Errorf("椭圆弧半轴或旋转角无效")
		}
		start, span := partialEllipseRange(e)
		if !isFinite(span) || math.Abs(span) < 1e-6 || math.Abs(span) >= 2*math.Pi-1e-8 {
			return nil, fmt.Errorf("椭圆弧需要两个不同端点")
		}
		x, y := V2(e.Rx, 0).Rotate(e.Rotation), V2(0, e.Ry).Rotate(e.Rotation)
		spans := conicSpans(e.Pts[0], x, y, start, span)
		curves := make([]quadraticSpan, len(spans))
		for i, seg := range spans {
			curves[i] = quadraticSpan{seg.poles[0], seg.poles[1], seg.poles[2], seg.weight}
			if i > 0 {
				curves[i].start = curves[i-1].end
			}
		}
		return curves, nil
	}
	return nil, fmt.Errorf("不支持的二次曲线")
}

func chordProfile(e, line *Entity) (*chordSection, error) {
	segments, err := sketchQuadratics(e)
	if err != nil {
		return nil, err
	}
	a, b := segments[0].start, segments[len(segments)-1].end
	if !isFiniteVec2(line.Pts[0]) || !isFiniteVec2(line.Pts[1]) || a.Dist(b) <= exactEndpointTol {
		return nil, fmt.Errorf("二次曲线或闭合直线端点无效")
	}
	gap := math.Min(math.Max(a.Dist(line.Pts[0]), b.Dist(line.Pts[1])), math.Max(a.Dist(line.Pts[1]), b.Dist(line.Pts[0])))
	if gap > exactEndpointTol || line.Pts[0].Dist(line.Pts[1]) <= exactGeomTol {
		return nil, fmt.Errorf("二次曲线与闭合直线端点不重合")
	}

	// A strictly positive denominator bounds the curve by its control hull.
	// Check the axis on the curve itself. Keep coordinates local to the chord
	// when accumulating area, including between successive ellipse spans.
	lo, hi := a, a
	var area float64
	for _, q := range segments {
		for _, v := range []Vec2{q.start, q.control, q.end} {
			if !isFiniteVec2(v) {
				return nil, fmt.Errorf("二次曲线坐标无效")
			}
			lo.X, lo.Y = math.Min(lo.X, v.X), math.Min(lo.Y, v.Y)
			hi.X, hi.Y = math.Max(hi.X, v.X), math.Max(hi.Y, v.Y)
		}
		area += q.signedArea() + q.start.Sub(a).Cross(q.end.Sub(a))*.5
	}
	if !isFinite(area) || math.Abs(area) <= exactAreaTol || math.Abs(area)/a.Dist(b) <= 1e-7 {
		return nil, fmt.Errorf("二次曲线截面面积无效")
	}
	return &chordSection{spans: segments, lo: lo, hi: hi, area: area, gap: gap}, nil
}

func (section *chordSection) encode(info *ExactProfileInfo) []float64 {
	segments, lo, hi, area, gap := section.spans, section.lo, section.hi, section.area, section.gap
	a, b := segments[0].start, segments[len(segments)-1].end
	p := make([]float64, osBaseParamCount, osBaseParamCount+2+9*(len(segments)+1))
	p[2] = osProfileSplineLoop
	p[4], p[5], p[6], p[7] = lo.X, lo.Y, hi.X, hi.Y
	p = append(p, 1, float64(len(segments)+1))
	for i := range segments {
		q := segments[i]
		if area < 0 {
			q = segments[len(segments)-1-i]
			q.start, q.end = q.end, q.start
		}
		// Loop record 4 stores one rational quadratic, with endpoint
		// weights one. The worker shares vertices with the closing line.
		p = append(p, 4, q.start.X, q.start.Y, q.end.X, q.end.Y, q.control.X, q.control.Y, q.weight, 0)
	}
	if area < 0 {
		a, b = b, a
	}
	p = append(p, 0, b.X, b.Y, a.X, a.Y, 0, 0, 0, 0)
	if info != nil {
		info.Loops, info.Lines, info.Quadratics = 1, 1, len(segments)
		info.Area = math.Abs(area)
		if gap > 1e-9 {
			info.MaxJoinGap = gap
		}
	}
	return p
}
