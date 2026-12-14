package cad

import (
	"fmt"
	"math"
)

// EndpointTangent points out of the curve at either end, in the sketch
// plane. An open centripetal spline uses reflected end controls, so its
// derivative at either end is parallel to the adjacent control segment.
func (e *Entity) EndpointTangent(point int) (Vec2, bool) {
	if e == nil || point < 0 || point >= len(e.Pts) || len(e.Pts) < 2 {
		return Vec2{}, false
	}
	var dir Vec2
	switch e.Kind {
	case EntityLine, EntityCenterline, EntitySpline:
		if e.Closed || (point != 0 && point != len(e.Pts)-1) {
			return Vec2{}, false
		}
		other := point - 1
		if point == 0 {
			other = 1
		}
		dir = e.Pts[point].Sub(e.Pts[other])
	case EntityArc:
		if point != 1 && point != 2 {
			return Vec2{}, false
		}
		dir = e.Pts[point].Sub(e.Pts[0]).Perp()
		if (point == 1) != e.CW {
			dir = dir.Scale(-1)
		}
	default:
		return Vec2{}, false
	}
	if dir.Len() < 1e-10 {
		return Vec2{}, false
	}
	return dir.Unit(), true
}

// ContinueArc constructs the unique circle through start and end tangent
// to the selected direction at start. Reversing the departure selects the
// other sweep on that circle. A normal defaults to the shorter sweep.
func ContinueArc(source *Entity, point int, end Vec2, normal, reverse bool) (center Vec2, cw bool, err error) {
	t, ok := source.EndpointTangent(point)
	if !ok {
		return Vec2{}, false, fmt.Errorf("请选择直线、圆弧或开放样条的端点")
	}
	start := source.Pts[point]
	d := end.Sub(start)
	if normal {
		t = t.Perp()
		if t.Dot(d) < 0 {
			t = t.Scale(-1)
		}
	}
	if reverse {
		t = t.Scale(-1)
	}
	n := t.Perp()
	length := d.Len()
	h := n.Dot(d)
	if length < 1e-6 || math.Abs(h) < 1e-9*length {
		return Vec2{}, false, fmt.Errorf("圆弧终点必须离开起点和起始切线")
	}
	center = start.Add(n.Scale(d.Dot(d) / (2 * h)))
	if math.IsInf(center.X, 0) || math.IsInf(center.Y, 0) || math.IsNaN(center.X) || math.IsNaN(center.Y) {
		return Vec2{}, false, fmt.Errorf("圆弧半径超出有效范围")
	}
	return center, h < 0, nil
}

// At a shared endpoint perpendicular means perpendicular tangents. A
// secant between the endpoints of an arc is not its local direction.
func (sol *solver) normalJoint(a, b *Entity) (float64, bool) {
	if a == nil || b == nil {
		return 0, false
	}
	if a.Kind == EntityArc && b.Kind != EntityArc {
		a, b = b, a
	}
	if b.Kind != EntityArc {
		return 0, false
	}
	var pair [2]int
	var ok bool
	if a.Kind == EntityArc {
		pair, ok = sol.arcArcJoint[[2]string{a.ID, b.ID}]
	} else {
		pair, ok = sol.lineArcJoint[a.ID+"|"+b.ID]
	}
	if !ok {
		return 0, false
	}
	first, ok1 := a.EndpointTangent(pair[0])
	second, ok2 := b.EndpointTangent(pair[1])
	return first.Dot(second), ok1 && ok2
}
