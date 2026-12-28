package cad

import (
	"fmt"
	"math"
)

// ExactProfileInfo describes the section accepted by the analytic encoder.
// It is independent of mesh extrudability and does not claim the rest of a
// part's feature history, boolean operations or file translation will succeed.
type ExactProfileInfo struct {
	Eligible   bool    `json:"eligible"`
	Error      string  `json:"error,omitempty"`
	Area       float64 `json:"area,omitempty"`    // net mm²
	Regions    int     `json:"regions,omitempty"` // material regions, excluding holes
	Loops      int     `json:"loops,omitempty"`
	Lines      int     `json:"lines,omitempty"`
	Arcs       int     `json:"arcs,omitempty"`
	Cubics     int     `json:"cubics,omitempty"`
	Quadratics int     `json:"quadratics,omitempty"`
	Ellipses   int     `json:"ellipses,omitempty"`
	MaxJoinGap float64 `json:"maxJoinGap,omitempty"` // mm, after matching, before joining
}

// ExactProfile checks the section for an ordinary, untapered extrusion.
func (s *Sketch) ExactProfile() ExactProfileInfo {
	var info ExactProfileInfo
	var regions []profileRegion
	sk, err := expandProfileText(s)
	if err == nil {
		_, err = extrusionRegions(sk, &info, &regions)
	}
	if err != nil {
		return ExactProfileInfo{Error: err.Error()}
	}
	if !isFinite(info.Area) || info.Area <= 0 {
		return ExactProfileInfo{Error: "精确截面面积无效"}
	}
	info.Regions = max(1, len(regions))
	info.Eligible = true
	return info
}

// The sketch endpoint tolerance is larger than OCCT's vertex tolerance.
// Join the temporary edge list before computing area, intersections or knots.
// Keep arcs on their original circles, prefer moving line ends, and carry the
// adjacent handle with a displaced spline end so its derivative is unchanged.
func joinSplineLoop(edges []exactSeg, info *ExactProfileInfo) error {
	for i := range edges {
		a, b := &edges[i], &edges[(i+1)%len(edges)]
		gap := a.p1.Dist(b.p0)
		if gap == 0 {
			continue
		}
		if gap > exactEndpointTol {
			return fmt.Errorf("样条轮廓存在 %.6g mm 的开环间隙", gap)
		}
		if info != nil && gap > 1e-9 {
			info.MaxJoinGap = math.Max(info.MaxJoinGap, gap)
		}
		switch {
		case a.kind == 1 && b.kind == 1:
			if gap > 1e-7 {
				return fmt.Errorf("样条轮廓中的相邻圆弧端点未重合")
			}
		case a.kind == 0:
			a.p1 = b.p0
		case b.kind == 0:
			b.p0 = a.p1
		case a.kind == 1:
			b.ctrl1 = b.ctrl1.Add(a.p1.Sub(b.p0))
			b.p0 = a.p1
		case b.kind == 1:
			a.ctrl2 = a.ctrl2.Add(b.p0.Sub(a.p1))
			a.p1 = b.p0
		default:
			mid := a.p1.Add(b.p0.Sub(a.p1).Scale(.5))
			a.ctrl2 = a.ctrl2.Add(mid.Sub(a.p1))
			b.ctrl1 = b.ctrl1.Add(mid.Sub(b.p0))
			a.p1, b.p0 = mid, mid
		}
	}
	for _, e := range edges {
		if e.p0.Dist(e.p1) <= 1e-7 {
			return fmt.Errorf("样条轮廓存在退化边")
		}
		if e.kind == 1 && (math.Abs(e.p0.Dist(e.center)-e.radius) > 1e-7 ||
			math.Abs(e.p1.Dist(e.center)-e.radius) > 1e-7 ||
			math.Abs(e.p0.Dist(e.p1)-2*e.radius*math.Sin(math.Abs(e.sweep)/2)) > 1e-7) {
			return fmt.Errorf("样条轮廓的圆弧端点与半径不相符")
		}
	}
	return nil
}

// Even when every display chord is clear of the axis, a curve can
// pass through it. Check the extrema of each span in axis-local coordinates.
// A sketch can contain independent regions on opposite sides of the axis.
func checkRevolveCurves(s *Sketch, origin, axis Vec2) error {
	// A single conic closed by its chord may meet the axis only where
	// that chord forms both poles. Mixed preview wires are checked below.
	if section, err := s.chordSection(); err == nil && section != nil {
		return checkQuadraticAxis(section.spans, origin, axis.Perp(), true)
	}
	for _, e := range s.Entities {
		if e == nil || e.Construction || !e.ellipticTrim {
			continue
		}
		regions, err := s.profileRegions()
		if err != nil {
			return err
		}
		for _, r := range regions {
			if r.invalidEllipticAxis(origin, axis.Perp()) {
				return fmt.Errorf("椭圆分区不能穿过旋转轴或与其孤立相切")
			}
		}
		return nil
	}
	for _, e := range s.Entities {
		if e == nil || e.Construction {
			continue
		}
		switch e.Kind {
		case EntityCenterpointArcSlot:
			if err := checkArcSlotAxis(e, origin, axis.Perp()); err != nil {
				return err
			}
		case EntityPartialEllipse, EntityConic, EntityParabola:
			spans, err := sketchQuadratics(e)
			if err != nil {
				return err
			}
			if err := checkQuadraticAxis(spans, origin, axis.Perp(), false); err != nil {
				return err
			}
		}
		if e.Kind == EntityCircle && len(e.Pts) > 0 && math.Abs(e.Pts[0].Sub(origin).Dot(axis.Perp())) < e.Radius-1e-7 {
			return fmt.Errorf("圆形轮廓不能穿过旋转轴")
		}
		if e.Kind == EntityArc {
			seg, err := arcEntityToExactSeg(e)
			if err != nil {
				return err
			}
			n := axis.Perp()
			lo, hi := seg.p0.Sub(origin).Dot(n), seg.p1.Sub(origin).Dot(n)
			if lo > hi {
				lo, hi = hi, lo
			}
			if angleOnArc(n.Angle(), seg.startAngle(), seg.sweep, 1e-12) {
				hi = seg.center.Sub(origin).Dot(n) + seg.radius
			}
			if angleOnArc(n.Angle()+math.Pi, seg.startAngle(), seg.sweep, 1e-12) {
				lo = seg.center.Sub(origin).Dot(n) - seg.radius
			}
			if lo < -1e-7 && hi > 1e-7 {
				return fmt.Errorf("圆弧轮廓不能穿过旋转轴")
			}
		}
		if e.Kind == EntityEllipse && e.IsClosed() && len(e.Pts) > 0 {
			normal := axis.Perp().Rotate(-e.Rotation)
			reach := math.Hypot(normal.X*e.Rx, normal.Y*e.Ry)
			if math.Abs(e.Pts[0].Sub(origin).Dot(axis.Perp())) < reach-1e-7 {
				return fmt.Errorf("椭圆轮廓不能穿过旋转轴")
			}
		}
		if e.Kind != EntitySpline {
			continue
		}
		spans, err := SplineBezierSpans(e.Pts, e.Closed)
		if err != nil {
			return err
		}
		local := func(p Vec2) Vec2 {
			v := p.Sub(origin)
			return V2(v.Dot(axis), v.Dot(axis.Perp()))
		}
		lo, hi := math.Inf(1), math.Inf(-1)
		for _, c := range spans {
			b := CubicBezier2{local(c.P0), local(c.P1), local(c.P2), local(c.P3)}
			p, q := b.Bounds()
			lo, hi = math.Min(lo, p.Y), math.Max(hi, q.Y)
		}
		if lo < -1e-7 && hi > 1e-7 {
			return fmt.Errorf("样条轮廓不能穿过旋转轴")
		}
	}
	return nil
}
