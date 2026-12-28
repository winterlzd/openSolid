package cad

import (
	"fmt"
	"math"
)

// Only temporary intervals from one ellipse and their joining lines enter
// this path. Validate the entire union in the same affine disk as the face
// walk. This catches branching, touching loops and bad nesting after shared
// intervals have been cancelled, without an ellipse chord approximation.
func (s *Sketch) ellipticMaterial(first *Entity, info *ExactProfileInfo, rings *[][]exactSeg, regions *[]profileRegion) ([]float64, error) {
	if len(first.Pts) != 1 || !isFiniteVec2(first.Pts[0]) || !isFinite(first.Rx) || !isFinite(first.Ry) ||
		!isFinite(first.Rotation) || min(first.Rx, first.Ry) <= exactEndpointTol {
		return nil, fmt.Errorf("分区的椭圆支撑无效")
	}
	d := diskOf(ellipseLoop(first).segs[0])
	disk := &Sketch{ID: s.ID, Plane: s.Plane}
	for _, e := range s.Entities {
		if e == nil || e.Construction || e.Kind == EntityCenterline || e.Kind == EntityPoint {
			continue
		}
		v := &Entity{ID: e.ID}
		switch {
		case e.Kind == EntityLine && len(e.Pts) == 2:
			v.Kind = EntityLine
			v.Pts = []Vec2{d.local(e.Pts[0]), d.local(e.Pts[1])}
		case e.ellipticTrim && e.Kind == EntityPartialEllipse && len(e.Pts) == 1 && e.Pts[0] == first.Pts[0] &&
			e.Rx == first.Rx && e.Ry == first.Ry && e.Rotation == first.Rotation:
			start, span := partialEllipseRange(e)
			if !isFinite(span) || span <= 1e-6 || span >= 2*math.Pi-1e-6 {
				return nil, fmt.Errorf("分区的椭圆弧范围无效")
			}
			v.Kind, v.Radius = EntityArc, d.r
			v.Pts = []Vec2{{}, V2(d.r, 0).Rotate(start), V2(d.r, 0).Rotate(start + span)}
		default:
			return nil, fmt.Errorf("该选区需要同一椭圆的弧与直线边界")
		}
		disk.Entities = append(disk.Entities, v)
	}
	var single [][]exactSeg
	var groups []profileRegion
	if _, err := collectExactRegions(disk, nil, &single, &groups); err != nil {
		return nil, err
	}
	if len(groups) == 0 {
		groups = []profileRegion{single}
	} else if regions == nil {
		return nil, fmt.Errorf("当前精确轮廓仅支持单个外环，不支持多个外环")
	}
	var lines, quad int
	for _, group := range groups {
		var area float64
		for _, ring := range group {
			for i, e := range ring {
				ring[i] = d.restore(e)
				if e.kind == 1 {
					quad += len(ring[i].ellipticSpans())
				} else {
					lines++
				}
			}
			// Reject discrepancies from ill-conditioned transforms. Align
			// line endpoints to the exact ellipse and keep all conic poles.
			for i := range ring {
				a, b := &ring[i], &ring[(i+1)%len(ring)]
				if a.p1.Dist(b.p0) > 1e-7 || a.p1.Dist(a.p0) <= 1e-7 {
					return nil, fmt.Errorf("椭圆分区边界断开或退化")
				}
				if b.kind == 0 {
					b.p0 = a.p1
				} else if a.kind == 0 {
					a.p1 = b.p0
				}
			}
			area += exactLoopSignedArea(ring)
		}
		if !isFinite(area) || area <= exactAreaTol || lines+quad > exactMaxProfileSegs {
			return nil, fmt.Errorf("椭圆分区的面积无效或边界过多")
		}
		if info != nil {
			info.Area += area
			info.Loops += len(group)
			info.Lines, info.Quadratics = lines, quad
		}
	}
	if len(groups) > 1 {
		*regions = groups
		return nil, nil
	}
	if rings != nil {
		*rings = groups[0]
	}
	return groups[0].encode(), nil
}

func (e exactSeg) ellipticStart() float64 {
	return e.ellipseLocal(e.p0).Angle()
}

// An isolated cap among several material regions must use the same pole
// splitting rule as a solitary cap. Do not expose two poles to one
// quadratic revolution face or change the neighbouring prismatic tools.
func (r profileRegion) sweepParams(f *Feature, s *Sketch) ([]float64, error) {
	if f.Kind == FeatRevolve && len(r) == 1 && len(r[0]) == 2 {
		a, b := r[0][0], r[0][1]
		if b.kind == profileEllipticArc {
			a, b = b, a
		}
		if a.kind == profileEllipticArc && b.kind == 0 {
			arc, line := s.Entity(a.sourceID), s.Entity(b.sourceID)
			if arc == nil || line == nil || len(line.Pts) != 2 {
				return nil, fmt.Errorf("椭圆弧旋转缺少对应支撑")
			}
			section, err := chordProfile(arc, line)
			if err != nil {
				return nil, err
			}
			return section.revolutionParams(f.meridianNormal())
		}
	}
	return r.encode(), nil
}

// At most one quadrant per positive-weight span. Internal poles stay
// private to the encoder so walls follow the original trimmed interval.
func (e exactSeg) ellipticSpans() []sectionSpan {
	spans := conicSpans(e.center, e.ctrl1, e.ctrl2, e.ellipticStart(), e.sweep)
	spans[0].poles[0] = e.p0
	spans[len(spans)-1].poles[2] = e.p1
	for i := 1; i < len(spans); i++ {
		spans[i].poles[0] = spans[i-1].poles[2]
	}
	return spans
}

// Extrema of g·(u cos(t)+v sin(t)) lying on this interval. Callers
// already include the two vertices independently of interior extrema.
func (e exactSeg) ellipticExtrema(g Vec2, include func(Vec2)) {
	t := math.Atan2(e.ctrl2.Dot(g), e.ctrl1.Dot(g))
	start := e.ellipticStart()
	for _, a := range []float64{t, t + math.Pi} {
		if angleOnArc(a, start, e.sweep, 1e-12) {
			include(e.ellipsePoint(a, 1))
		}
	}
}

// A meridian may close along the axis. A vertex touching the axis in
// isolation, or an interior extremum on it, instead creates a pinch.
func (r profileRegion) invalidEllipticAxis(origin, normal Vec2) bool {
	present := false
	for _, edge := range r[0] {
		if edge.kind == profileEllipticArc {
			present = true
			break
		}
	}
	if !present {
		return false
	}
	const tol = meridianAxisTol
	project := func(v Vec2) float64 { return v.Sub(origin).Dot(normal) }
	on := func(e exactSeg) bool {
		return e.kind == 0 && math.Abs(project(e.p0)) <= tol && math.Abs(project(e.p1)) <= tol
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for k, ring := range r {
		for i, e := range ring {
			a := project(e.p0)
			lo, hi = min(lo, a), max(hi, a)
			if math.Abs(a) <= tol && (k != 0 || !on(e) && !on(ring[(i+len(ring)-1)%len(ring)])) {
				return true
			}
			if e.kind == profileEllipticArc {
				var pinch bool
				e.ellipticExtrema(normal, func(v Vec2) {
					a := project(v)
					lo, hi = min(lo, a), max(hi, a)
					if math.Abs(a) <= tol && v.Dist(e.p0) > tol && v.Dist(e.p1) > tol {
						pinch = true
					}
				})
				if pinch {
					return true
				}
			}
		}
	}
	return lo < -tol && hi > tol || lo >= -tol && hi <= tol
}
