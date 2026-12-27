package cad

import (
	"fmt"
	"math"
	"slices"
)

// A glyph is rigid in the frame at the centre of its advance. The distance
// is measured in sketch millimetres, starting at the first point of the guide.
type textFrame func(distance float64) (origin, tangent Vec2, err error)

func textBaseline(s *Sketch, id string, exact bool) (textFrame, error) {
	if id == "" {
		return nil, nil
	}
	var guide *Entity
	if s != nil {
		for _, candidate := range s.Entities {
			if candidate != nil && candidate.ID == id {
				if guide != nil {
					return nil, fmt.Errorf("文字基线标识 %q 重复", id)
				}
				guide = candidate
			}
		}
	}
	if guide == nil {
		return nil, fmt.Errorf("找不到文字基线 %q", id)
	}
	switch guide.Kind {
	case EntityLine, EntityCenterline:
		if len(guide.Pts) < 2 {
			return nil, fmt.Errorf("文字直线基线缺少端点")
		}
		origin := guide.Pts[0]
		d := guide.Pts[1].Sub(origin)
		if length := d.Len(); !isFinite(length) || length <= 1e-8 {
			return nil, fmt.Errorf("文字直线基线退化或无效")
		}
		t := d.Unit()
		return func(distance float64) (Vec2, Vec2, error) {
			return origin.Add(t.Scale(distance)), t, nil
		}, nil
	case EntityArc:
		a, err := arcEntityToExactSeg(guide)
		if err != nil {
			return nil, fmt.Errorf("文字圆弧基线无效：%w", err)
		}
		if math.Abs(a.p0.Dist(a.center)-a.radius) > exactGeomTol {
			return nil, fmt.Errorf("文字圆弧基线端点半径不一致")
		}
		return circularTextFrame(a.center, a.radius, a.startAngle(), a.sweep)
	case EntityCircle:
		if len(guide.Pts) == 0 {
			return nil, fmt.Errorf("文字圆基线缺少圆心")
		}
		// Sketch circles have their seam on local +X and run CCW.
		return circularTextFrame(guide.Pts[0], guide.Radius, 0, 2*math.Pi)
	case EntityEllipse, EntityPartialEllipse:
		return ellipseTextFrame(guide)
	case EntitySpline:
		return splineTextFrame(guide)
	default:
		if exact {
			return nil, fmt.Errorf("精确文字基线仅支持直线、中心线、圆、圆弧、椭圆、椭圆弧或样条曲线")
		}
		return sampledTextFrame(guide)
	}
}

func circularTextFrame(center Vec2, radius, start, sweep float64) (textFrame, error) {
	length := math.Abs(sweep) * radius
	if !isFiniteVec2(center) || !isFinite(length) || radius <= 1e-8 {
		return nil, fmt.Errorf("文字圆弧或圆基线半径或圆心无效")
	}
	sign := math.Copysign(1, sweep)
	return func(distance float64) (Vec2, Vec2, error) {
		// Keep the existing end-tangent extension for overlong labels.
		along := min(max(distance, 0), length)
		sn, cs := math.Sincos(start + sign*along/radius)
		radial := V2(cs, sn)
		t := radial.Perp().Scale(sign)
		return center.Add(radial.Scale(radius)).Add(t.Scale(distance - along)), t, nil
	}, nil
}

// Display-only guides retain the legacy chordal layout. Never use this
// path to recover a missing or malformed analytic entity.
func sampledTextFrame(guide *Entity) (textFrame, error) {
	points := guide.Polyline()
	if len(points) < 2 {
		return nil, fmt.Errorf("文字基线无效")
	}
	if guide.IsClosed() && points[0] != points[len(points)-1] {
		points = append(points, points[0])
	}
	arc := make([]float64, len(points))
	for i := 1; i < len(points); i++ {
		arc[i] = arc[i-1] + points[i].Dist(points[i-1])
		if !isFinite(arc[i]) || arc[i] <= arc[i-1] {
			return nil, fmt.Errorf("文字基线退化或无效")
		}
	}
	return func(distance float64) (Vec2, Vec2, error) {
		i, _ := slices.BinarySearch(arc, distance)
		i = min(max(i, 1), len(points)-1)
		t := points[i].Sub(points[i-1]).Unit()
		return points[i-1].Add(t.Scale(distance - arc[i-1])), t, nil
	}, nil
}
