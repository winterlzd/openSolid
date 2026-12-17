package cad

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

// One section is a single chain, not an area. Keep line and circular arc
// parameters through section matching so that exact exports never depend on
// the render mesh. Non-analytic sketch inputs are explicitly display-only.
type surfaceSection struct {
	endRefs                        [2]string // original endpoints of an open pipe centerline
	rational                       []float64 // common breaks for exact circular parameterization
	plane                          Plane
	segs                           []exactSeg
	knots                          []float64
	closed, circle, approx, smooth bool
}

const (
	maxSurfaceSegments = 1024
	maxSurfaceProfiles = 16
	surfaceJoinTol     = 1e-6
)

func makeSurfaceSection(s *Sketch) (surfaceSection, error) {
	return makePatchSection(s, false)
}

func makePatchSection(s *Sketch, preserveSplines bool) (surfaceSection, error) {
	var sec surfaceSection
	if s == nil {
		return sec, fmt.Errorf("未找到曲面截面草图")
	}
	pl := s.Plane
	if !isFiniteVec3(pl.Origin) || !isFiniteVec3(pl.XDir) || !isFiniteVec3(pl.YDir) || math.Abs(pl.XDir.Len()-1) > 1e-7 || math.Abs(pl.YDir.Len()-1) > 1e-7 || math.Abs(pl.XDir.Dot(pl.YDir)) > 1e-7 {
		return sec, fmt.Errorf("曲面截面支撑坐标系无效")
	}
	sec.plane = pl
	count := 0
	var parts []exactSeg
	var fullEllipse bool
	for _, e := range s.Entities {
		if e == nil || e.Construction || e.Kind == EntityCenterline || e.Kind == EntityPoint {
			continue
		}
		count++
		first := len(parts)
		switch e.Kind {
		case EntityLine:
			if len(e.Pts) != 2 {
				return sec, fmt.Errorf("直线需有两个端点")
			}
			parts = append(parts, exactSeg{p0: e.Pts[0], p1: e.Pts[1]})
		case EntityCircle:
			if len(e.Pts) == 0 || !isFinite(e.Radius) || e.Radius <= surfaceJoinTol {
				return sec, fmt.Errorf("截面圆半径无效")
			}
			parts = append(parts, circleToExactLoop(e).segs...)
			sec.circle = true
		case EntityArc:
			a, err := arcEntityToExactSeg(e)
			if err != nil {
				return sec, err
			}
			if math.Abs(a.p0.Dist(a.center)-a.p1.Dist(a.center)) > surfaceJoinTol {
				return sec, fmt.Errorf("圆弧端点半径不一致")
			}
			parts = append(parts, a)
		case EntityEllipse, EntitySpline:
			if len(e.Pts) > maxSurfaceSegments {
				return sec, fmt.Errorf("截面控制点过多")
			}
			if e.Kind == EntityEllipse && e.IsClosed() && preserveSplines {
				if len(e.Pts) == 0 || !isFiniteVec2(e.Pts[0]) || !isFinite(e.Rx) || !isFinite(e.Ry) || !isFinite(e.Rotation) || min(e.Rx, e.Ry) <= surfaceJoinTol {
					return sec, fmt.Errorf("截面椭圆半轴或中心无效")
				}
				a := ellipseLoop(e).segs[0]
				a.p1, a.sweep = a.center.Sub(a.ctrl1), math.Pi
				b := a
				b.p0, b.p1 = a.p1, a.p0
				parts = append(parts, a, b)
				fullEllipse = true
				sec.smooth = true
				break
			}
			if e.Kind == EntitySpline && preserveSplines {
				spans, err := SplineBezierSpans(e.Pts, e.IsClosed())
				if err != nil {
					return sec, err
				}
				for _, span := range spans {
					seg := cubicBezierToExactSeg(span)
					if bezierSelfIntersects(seg) {
						return sec, fmt.Errorf("截面样条自交")
					}
					parts = append(parts, seg)
				}
				sec.smooth = true
				break
			}
			line := e.Polyline()
			if len(line) < 2 {
				return sec, fmt.Errorf("截面曲线无效")
			}
			if e.IsClosed() && line[0].Dist(line[len(line)-1]) > surfaceJoinTol {
				line = append(line, line[0])
			}
			for j := 1; j < len(line); j++ {
				parts = append(parts, exactSeg{p0: line[j-1], p1: line[j]})
			}
			sec.approx = true
		default:
			return sec, fmt.Errorf("曲面截面暂不支持 %s", e.Kind)
		}
		for i := first; i < len(parts); i++ {
			parts[i].sourceID = e.ID
		}
		if len(parts) > maxSurfaceSegments {
			return sec, fmt.Errorf("单个曲面截面最多 %d 段", maxSurfaceSegments)
		}
	}
	if fullEllipse {
		// Both halves share one complete support. They are known to meet
		// only at their endpoints, so do not intersect their whole conics.
		if count != 1 || len(parts) != 2 {
			return sec, fmt.Errorf("曲面截面不能混用完整椭圆与其他曲线")
		}
		area := exactLoopSignedArea(parts)
		if !isFinite(area) || area < exactAreaTol || !isFiniteVec2(parts[0].p0) || !isFiniteVec2(parts[0].p1) {
			return sec, fmt.Errorf("椭圆截面退化或超出范围")
		}
		sec.segs, sec.closed = parts, true
		sec.parameterize(false)
		return sec, nil
	}
	if sec.circle && count != 1 {
		return sec, fmt.Errorf("曲面需要单条连续轮廓，不能混用整圆与其他曲线")
	}
	sec.smooth = sec.circle || (sec.smooth || sec.approx) && count == 1
	ordered, closed, err := orderSurfaceChain(parts)
	if err != nil {
		return sec, err
	}
	sec.segs, sec.closed = ordered, closed
	if closed {
		area := exactLoopSignedArea(ordered)
		if !isFinite(area) || math.Abs(area) < exactAreaTol {
			return sec, fmt.Errorf("截面闭环退化")
		}
		if area < 0 {
			sec.segs = reverseExactLoop(ordered)
		}
	}
	sec.parameterize(false)
	return sec, nil
}

// Walk from a degree-one vertex for an open profile. Starting anywhere else
// would accidentally join internal endpoints of a branched sketch.
func orderSurfaceChain(parts []exactSeg) ([]exactSeg, bool, error) {
	if len(parts) == 0 {
		return nil, false, fmt.Errorf("请选择一条开放或闭合的草图轮廓")
	}
	type incidence struct {
		index int
		end   bool
	}
	var points []Vec2
	var refs [][]incidence
	var nodes [][2]int
	for i, s := range parts {
		if !isFiniteVec2(s.p0) || !isFiniteVec2(s.p1) || s.p0.Dist(s.p1) <= surfaceJoinTol {
			return nil, false, fmt.Errorf("截面含无效或过短的边")
		}
		var node [2]int
		for j, p := range [2]Vec2{s.p0, s.p1} {
			id := -1
			for k, q := range points {
				if p.Dist(q) > surfaceJoinTol {
					continue
				}
				if id >= 0 {
					return nil, false, fmt.Errorf("截面端点存在歧义")
				}
				id = k
			}
			if id < 0 {
				id = len(points)
				points = append(points, p)
				refs = append(refs, nil)
			}
			refs[id] = append(refs[id], incidence{i, j == 1})
			if len(refs[id]) > 2 {
				return nil, false, fmt.Errorf("截面不能含有分支或相切多环")
			}
			node[j] = id
		}
		if node[0] == node[1] {
			return nil, false, fmt.Errorf("截面边退化")
		}
		nodes = append(nodes, node)
	}
	start, ends := 0, 0
	for i, r := range refs {
		if len(r) == 1 {
			if ends == 0 {
				start = i
			}
			ends++
		}
	}
	if ends != 0 && ends != 2 {
		return nil, false, fmt.Errorf("截面必须是单条连续曲线")
	}
	at := start
	used := make([]bool, len(parts))
	out := make([]exactSeg, 0, len(parts))
	for len(out) < len(parts) {
		next := refs[at][0]
		if used[next.index] && len(refs[at]) == 2 {
			next = refs[at][1]
		}
		if used[next.index] {
			return nil, false, fmt.Errorf("截面中含有多个独立轮廓")
		}
		s := parts[next.index]
		at = nodes[next.index][1]
		if next.end {
			s = s.reversed()
			at = nodes[next.index][0]
		}
		used[next.index] = true
		out = append(out, s)
	}
	for i, s := range out {
		for j := i + 1; j < len(out); j++ {
			var allowed []Vec2
			if j == i+1 {
				allowed = append(allowed, s.p1)
			}
			if ends == 0 && i == 0 && j == len(out)-1 {
				allowed = append(allowed, s.p0)
			}
			if segmentsIntersect(s, out[j], allowed) {
				return nil, false, fmt.Errorf("曲面截面不可自交、重叠或回折")
			}
		}
	}
	return out, ends == 0, nil
}

func (s *surfaceSection) parameterize(matchCorners bool) {
	s.knots = make([]float64, len(s.segs)+1)
	for i, e := range s.segs {
		length := e.p0.Dist(e.p1)
		if e.kind == 1 {
			length = e.radius * math.Abs(e.sweep)
		}
		if e.kind == 2 {
			// Centripetal Catmull–Rom parameter intervals are proportional
			// to the square root of each chord length.
			length = math.Sqrt(length)
		}
		if matchCorners {
			length = 1
		}
		s.knots[i+1] = s.knots[i] + length
	}
	total := s.knots[len(s.segs)]
	for i := 1; i < len(s.knots); i++ {
		s.knots[i] /= total
	}
}

func (s *surfaceSection) segment(u float64) int {
	return min(len(s.segs)-1, sort.Search(len(s.segs), func(i int) bool { return u < s.knots[i+1] }))
}
func (s *surfaceSection) point(u float64) Vec3 {
	i := s.segment(u)
	e := s.segs[i]
	if u <= s.knots[i] {
		return s.plane.ToWorld(e.p0)
	}
	if u >= s.knots[i+1] {
		return s.plane.ToWorld(e.p1)
	}
	t := (u - s.knots[i]) / (s.knots[i+1] - s.knots[i])
	p := e.p0.Add(e.p1.Sub(e.p0).Scale(t))
	if e.kind == 1 {
		angle := e.startAngle() + e.sweep*s.arcParameter(i, u)
		p = e.center.Add(V2(math.Cos(angle), math.Sin(angle)).Scale(e.radius))
	}
	if e.kind == exactEllipse {
		p = e.ellipsePoint(e.ellipseLocal(e.p0).Angle()+e.sweep*s.arcParameter(i, u), 1)
	}
	if e.kind == 2 {
		p = e.cubicBezier().Eval(t)
	}
	return s.plane.ToWorld(p)
}

// Align a section seam in the common sketch plane. A circle can start at
// any angle. A polyline starts at one of its actual corners. Reversing an
// open path chooses the endpoint pairing with the shorter two connectors.
func (s *surfaceSection) align(prev *surfaceSection) {
	if !s.closed {
		a, b := prev.point(0), prev.point(1)
		if b.Sub(a).Dot(s.point(1).Sub(s.point(0))) < 0 {
			s.segs = reverseExactLoop(s.segs)
		}
		return
	}
	var center Vec3
	const samples = 16
	var ref [samples]Vec3
	for i := range samples {
		ref[i] = prev.point(float64(i) / samples)
		center = center.Add(ref[i].Scale(1.0 / samples))
	}
	dir := ref[0].Sub(center)
	if s.circle {
		q := V2(dir.Dot(s.plane.XDir), dir.Dot(s.plane.YDir)).Unit()
		if q.Len() < .9 {
			return
		}
		p := s.segs[0].center
		v := q.Scale(s.segs[0].radius)
		s.segs[0].p0, s.segs[0].p1 = p.Add(v), p.Sub(v)
		s.segs[1].p0, s.segs[1].p1 = s.segs[0].p1, s.segs[0].p0
		return
	}
	// Comparing centred samples makes the seam independent of translation.
	best, idx := math.Inf(1), 0
	for j, u := range s.knots[:len(s.segs)] {
		var score float64
		var mean Vec3
		var diff [samples]Vec3
		for i := range samples {
			t := u + float64(i)/samples
			if t >= 1 {
				t--
			}
			diff[i] = s.point(t).Sub(ref[i])
			mean = mean.Add(diff[i].Scale(1.0 / samples))
		}
		for _, p := range diff {
			d := p.Sub(mean)
			score += d.Dot(d)
		}
		if score < best {
			best, idx = score, j
		}
	}
	if idx > 0 {
		s.segs = append(slices.Clone(s.segs[idx:]), s.segs[:idx]...)
	}
}
