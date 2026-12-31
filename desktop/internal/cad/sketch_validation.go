package cad

import (
	"fmt"
	"math"
)

// Saving just the mutable solver variables preserves entity and constraint
// identity for callers (and is considerably cheaper than cloning a document).
type sketchState struct {
	points  []Vec2
	scalars [][4]float64
	values  []float64
}

func saveSketchState(s *Sketch) sketchState {
	points := 0
	for _, e := range s.Entities {
		points += len(e.Pts)
	}
	x := sketchState{points: make([]Vec2, 0, points), scalars: make([][4]float64, len(s.Entities)), values: make([]float64, len(s.Constraints))}
	for i, e := range s.Entities {
		x.points = append(x.points, e.Pts...)
		x.scalars[i] = [4]float64{e.Radius, e.Rx, e.Ry, e.Rotation}
	}
	for i, c := range s.Constraints {
		x.values[i] = c.Value
	}
	return x
}
func (x sketchState) restore(s *Sketch) {
	pts := x.points
	for i, e := range s.Entities {
		copy(e.Pts, pts)
		pts = pts[len(e.Pts):]
		v := x.scalars[i]
		e.Radius, e.Rx, e.Ry, e.Rotation = v[0], v[1], v[2], v[3]
	}
	for i, c := range s.Constraints {
		c.Value = x.values[i]
	}
}

// A missing entity cannot mean the sketch origin. Keep the explicit empty
// PointRef for the origin and the special fixed-circle radius selector.
func validateSolve(s *Sketch, opts SolveOptions) (string, error) {
	if s == nil {
		return "", fmt.Errorf("缺少草图")
	}
	if !isFiniteVec2(opts.Target) || !isFiniteVec2(opts.Delta) || !isFinite(opts.Radius) || !isFinite(opts.Tolerance) {
		return "", fmt.Errorf("求解参数必须是有限数值")
	}
	entities := make(map[string]*Entity, len(s.Entities))
	for _, e := range s.Entities {
		if e == nil || e.ID == "" || entities[e.ID] != nil {
			return "", fmt.Errorf("草图图元缺失或标识重复")
		}
		entities[e.ID] = e
		for _, p := range e.Pts {
			if !isFiniteVec2(p) {
				return "", fmt.Errorf("图元 %s 坐标无效", e.ID)
			}
		}
		if !isFinite(e.Radius) || !isFinite(e.Rx) || !isFinite(e.Ry) || !isFinite(e.Rotation) {
			return "", fmt.Errorf("图元 %s 的形状参数无效", e.ID)
		}
		if (e.Kind == EntityCircle || e.Kind == EntityEllipse || e.Kind == EntityPoint) && len(e.Pts) < 1 || e.Kind == EntityArc && len(e.Pts) < 3 || (e.Kind == EntityLine || e.Kind == EntityCenterline) && len(e.Pts) < 2 {
			return "", fmt.Errorf("图元 %s 控制点不完整", e.ID)
		}
	}
	validPoint := func(p PointRef, radius bool) bool {
		if p.Entity == "" || p.Entity == "__origin__" {
			return p.Point == 0
		}
		e := entities[p.Entity]
		return e != nil && (p.Point >= 0 && p.Point < len(e.Pts) || radius && p.Point == -1 && e.Kind == EntityCircle)
	}
	if opts.Drag != nil && (!validPoint(*opts.Drag, false) || opts.Drag.Entity == "" || opts.Drag.Entity == "__origin__") || opts.TranslateEntity != "" && entities[opts.TranslateEntity] == nil || opts.ResizeCircle != "" && (entities[opts.ResizeCircle] == nil || entities[opts.ResizeCircle].Kind != EntityCircle || opts.Radius <= 0) {
		return "", fmt.Errorf("拖动对象或目标尺寸无效")
	}
	seen := make(map[string]bool, len(s.Constraints))
	for _, c := range s.Constraints {
		if c == nil {
			return "", fmt.Errorf("草图包含空约束")
		}
		if c.ID != "" && seen[c.ID] {
			return c.ID, fmt.Errorf("约束 %s 标识重复", c.ID)
		}
		seen[c.ID] = true
		if !validPoint(c.A, c.Kind == Fixed || c.Kind == Pierce) || !validPoint(c.B, false) || !isFinite(c.Value) {
			return c.ID, fmt.Errorf("约束 %s 的引用点或数值无效", c.ID)
		}
		for _, id := range c.Refs {
			if entities[id] == nil {
				return c.ID, fmt.Errorf("约束 %s 引用的图元 %s 已丢失", c.ID, id)
			}
		}
		n := len(c.Refs)
		var a, b *Entity
		if n > 0 {
			a = entities[c.Refs[0]]
		}
		if n > 1 {
			b = entities[c.Refs[1]]
		}
		hasDirection := func(e *Entity) bool { return e != nil && len(e.Pts) >= 2 }
		round := func(e *Entity) bool { return isCurveCircle(e) || e != nil && e.Kind == EntityEllipse }
		ok := true
		switch c.Kind {
		case Fixed, Pierce, Horizontal, Vertical, Coincident:
			ok = n > 0 || c.A.Entity != "" || c.B.Entity != ""
			if c.Kind == Coincident {
				ok = c.A.Entity != "" || c.B.Entity != ""
			}
		case Parallel, Colinear:
			ok = hasDirection(a) && hasDirection(b)
		case Perpendicular:
			ok = hasDirection(a) && hasDirection(b) || isCurveCircle(a) && hasDirection(b) || hasDirection(a) && isCurveCircle(b)
		case Tangent:
			ok = isCurveCircle(a) && (isCurveCircle(b) || hasDirection(b)) || isCurveCircle(b) && hasDirection(a)
		case Concentric:
			ok = n >= 2 && len(a.Pts) > 0 && len(b.Pts) > 0
		case Coradial, EqualRadius:
			ok = isCurveCircle(a) && isCurveCircle(b)
		case Equal:
			ok = isCurveCircle(a) && isCurveCircle(b) || hasDirection(a) && hasDirection(b) && !isCurveCircle(a) && !isCurveCircle(b)
		case Midpoint, PointOnLine:
			ok = hasDirection(a)
		case PointOnCircle:
			ok = isCurveCircle(a)
		case Symmetric:
			ok = n == 1 && hasDirection(a) || n == 3 && hasDirection(entities[c.Refs[2]]) && len(a.Pts) == len(b.Pts)
		case Radius, Diameter:
			ok = round(a)
		case ArcLength:
			ok = a != nil && a.Kind == EntityArc
		case Distance:
			ok = c.pointDistance() || n == 1 && hasDirection(a) || n == 2 && hasDirection(a) && hasDirection(b)
		case AngleRel:
			ok = c.AxisAngle() && hasDirection(a) || n == 2 && hasDirection(a) && hasDirection(b)
		default:
			ok = false
		}
		if !ok {
			return c.ID, fmt.Errorf("约束 %s（%s）类型未知或缺少引用", c.ID, c.Kind)
		}
	}
	return "", nil
}

// An unsigned length has no derivative at a collapsed point pair. Start
// along a permissible axis instead of treating a zero Jacobian as a lock.
func (sol *solver) seedLengths() {
	for _, c := range sol.s.Constraints {
		if c.Kind != Distance || !c.Driving || !c.pointDistance() || c.Dir == "horizontal" || c.Dir == "vertical" || c.Value <= 1e-8 || c.A == c.B {
			continue
		}
		if sol.point(c.A).Dist(sol.point(c.B)) > 1e-12 {
			continue
		}
		step := V2(math.Min(1, c.Value), 0)
		for _, v := range sol.s.Constraints {
			if v.Kind == Vertical && (v.A == c.A && v.B == c.B || v.A == c.B && v.B == c.A || c.A.Entity == c.B.Entity && first(v.Refs) == c.A.Entity) {
				step = V2(0, step.X)
				break
			}
		}
		for _, p := range []PointRef{c.B, c.A} {
			if sol.entity(p.Entity) != nil && !sol.frozen[varKey{p.Entity, p.Point}] {
				sol.entity(p.Entity).Pts[p.Point] = sol.point(p).Add(step)
				break
			}
		}
	}
}
