package cad

import (
	"fmt"
	"math"
)

// v1 轮廓编码常量，与 Geometry/include/opensolid_geometry.h 中 OSGeometryProfile 一致。
const (
	osProfileCircle        = 1
	osProfileEllipse       = 7
	osProfileCompositeLoop = 8
	osProfileSplineLoop    = 9

	osBaseParamCount    = 33
	exactMaxProfileSegs = 2048
	// The composite line/arc wire has its own encoding. The spline
	// worker continues to enforce its separate 2048-segment budget.
	exactMaxCompositeSegs = 4096

	exactEndpointTol = 1e-4
	exactGeomTol     = 1e-5
	exactAreaTol     = 1e-7
)

type exactSeg struct {
	sourceID     string  // originating entity on ordered sketch sections
	kind         int     // 0=line, 1=arc, 2=cubic Bezier, 3=complete ellipse, 4=elliptic arc
	p0, p1       Vec2    // 起点与终点
	ctrl1, ctrl2 Vec2    // 三次贝塞尔内部控制点（kind=2）或椭圆半轴向量（kind=3）
	center       Vec2    // 圆弧圆心
	radius       float64 // 圆弧半径
	sweep        float64 // 圆弧扫掠角（弧度，>0 CCW，<0 CW）
}

func (s exactSeg) cubicBezier() CubicBezier2 {
	return CubicBezier2{
		P0: s.p0,
		P1: s.ctrl1,
		P2: s.ctrl2,
		P3: s.p1,
	}
}

func (s exactSeg) reversed() exactSeg {
	out := s
	out.p0, out.p1 = s.p1, s.p0
	switch out.kind {
	case 1, exactEllipse, profileEllipticArc:
		out.sweep = -out.sweep
	case 2:
		rev := s.cubicBezier().Reverse()
		out.p0, out.ctrl1, out.ctrl2, out.p1 = rev.P0, rev.P1, rev.P2, rev.P3
	}
	return out
}

func (s exactSeg) startAngle() float64 {
	return s.p0.Sub(s.center).Angle()
}

type exactLoop struct {
	segs []exactSeg
	area float64 // 有向面积（规范化为 CCW 后 > 0）
}

// exactProfileParams preserves the shared v1 ABI for lines, arcs and conics.
// Cubics and mixed ellipse loops use the desktop worker's splineBody operation.
// 返回长度至少为 33 的切片，仅填充索引 2..7 及按需扩展的 33+ 字段，索引 0、1、8..32 保持为 0。
func exactProfileParams(sk *Sketch) ([]float64, error) {
	return prepareExactProfile(sk, nil)
}

func prepareExactProfile(sk *Sketch, info *ExactProfileInfo) ([]float64, error) {
	return collectExactProfile(sk, info, nil)
}

// Consumers that need actual curve supports receive the same ordered,
// validated outer ring and oppositely oriented holes as the ABI encoder.
func collectExactProfile(sk *Sketch, info *ExactProfileInfo, rings *[][]exactSeg) ([]float64, error) {
	return collectExactRegions(sk, info, rings, nil)
}

// A material region is one CCW outer wire and its immediate CW holes.
// Single-section consumers (loft, sweep, etc.) must not discard extra islands.
type profileRegion [][]exactSeg

func collectExactRegions(sk *Sketch, info *ExactProfileInfo, rings *[][]exactSeg, regions *[]profileRegion) ([]float64, error) {
	if sk == nil {
		return nil, fmt.Errorf("草图为空")
	}

	var circles []*Entity
	var ellipses []*Entity
	var closedSplineLoops []exactLoop
	var openSegs []exactSeg
	totalSegs := 0
	hasCubic := false
	limit := exactMaxCompositeSegs
	for _, e := range sk.Entities {
		if e != nil && !e.Construction && (e.Kind == EntitySpline || e.Kind == EntityEllipse || e.Kind == EntityPartialEllipse) {
			limit = exactMaxProfileSegs
			break
		}
	}

	for _, e := range sk.Entities {
		if e == nil || e.Construction || e.Kind == EntityCenterline || e.Kind == EntityPoint {
			continue
		}
		switch e.Kind {
		case EntityPartialEllipse:
			if e.ellipticTrim {
				return sk.ellipticMaterial(e, info, rings, regions)
			}
			return nil, fmt.Errorf("该椭圆弧需要一条直线闭合")
		case EntitySpline:
			// Check the budget before allocating the spans or traversing points.
			n := len(e.Pts)
			if !e.Closed {
				n--
			}
			if n > exactMaxProfileSegs-totalSegs {
				return nil, fmt.Errorf("精确轮廓最多支持 %d 段", exactMaxProfileSegs)
			}
			spans, err := SplineBezierSpans(e.Pts, e.Closed)
			if err != nil {
				return nil, err
			}
			totalSegs += len(spans)
			// With mirrored ends the two-point polynomial is exactly P + t·D.
			// Preserve an analytic line, including for machining this edge later.
			if len(spans) == 1 && !e.Closed {
				openSegs = append(openSegs, exactSeg{sourceID: e.ID, p0: spans[0].P0, p1: spans[0].P3})
				continue
			}
			hasCubic = true
			segs := make([]exactSeg, len(spans))
			for i, sp := range spans {
				segs[i] = cubicBezierToExactSeg(sp)
				segs[i].sourceID = e.ID
			}
			if e.Closed {
				closedSplineLoops = append(closedSplineLoops, exactLoop{segs: segs})
			} else {
				openSegs = append(openSegs, segs...)
			}
		case EntityText:
			return nil, fmt.Errorf("当前精确轮廓不支持文字轮廓")
		case EntityCircle:
			if len(e.Pts) < 1 || !isFiniteVec2(e.Pts[0]) || !isFinite(e.Radius) || e.Radius <= 1e-8 {
				return nil, fmt.Errorf("圆形轮廓参数无效")
			}
			if totalSegs+2 > limit {
				return nil, fmt.Errorf("精确轮廓最多支持 %d 段", limit)
			}
			totalSegs += 2
			circles = append(circles, e)
		case EntityEllipse:
			if len(e.Pts) < 1 || !isFiniteVec2(e.Pts[0]) ||
				!isFinite(e.Rx) || !isFinite(e.Ry) || !isFinite(e.Rotation) ||
				!isFinite(e.StartAngle) || !isFinite(e.EndAngle) ||
				e.Rx <= 1e-8 || e.Ry <= 1e-8 {
				return nil, fmt.Errorf("椭圆轮廓参数无效")
			}
			if !e.IsClosed() {
				return nil, fmt.Errorf("当前精确轮廓不支持椭圆弧")
			}
			if totalSegs >= exactMaxProfileSegs {
				return nil, fmt.Errorf("精确轮廓最多支持 %d 段", exactMaxProfileSegs)
			}
			totalSegs++
			ellipses = append(ellipses, e)
		case EntityLine:
			if len(e.Pts) < 2 || !isFiniteVec2(e.Pts[0]) || !isFiniteVec2(e.Pts[1]) {
				return nil, fmt.Errorf("直线图元参数无效")
			}
			if e.Pts[0].Dist(e.Pts[1]) <= 1e-8 {
				return nil, fmt.Errorf("草图包含零长度退化直线")
			}
			if totalSegs+1 > limit {
				return nil, fmt.Errorf("精确轮廓最多支持 %d 段", limit)
			}
			totalSegs++
			openSegs = append(openSegs, exactSeg{
				sourceID: e.ID, kind: 0,
				p0: e.Pts[0],
				p1: e.Pts[1],
			})
		case EntityArc:
			seg, err := arcEntityToExactSeg(e)
			if err != nil {
				return nil, err
			}
			if totalSegs+1 > limit {
				return nil, fmt.Errorf("精确轮廓最多支持 %d 段", limit)
			}
			totalSegs++
			seg.sourceID = e.ID
			openSegs = append(openSegs, seg)
		default:
			return nil, fmt.Errorf("当前精确轮廓不支持图元类型 %q", e.Kind)
		}
	}

	totalEntities := len(circles) + len(ellipses) + len(openSegs) + len(closedSplineLoops)
	if totalEntities == 0 {
		return nil, fmt.Errorf("草图中没有闭合轮廓")
	}

	// Retain the compact standalone ellipse ABI for legacy documents.
	if len(ellipses) == 1 && totalEntities == 1 {
		if info != nil {
			info.Loops, info.Ellipses = 1, 1
			info.Area = math.Pi * ellipses[0].Rx * ellipses[0].Ry
		}
		if rings != nil {
			*rings = [][]exactSeg{ellipseLoop(ellipses[0]).segs}
		}
		return encodeStandaloneEllipse(ellipses[0]), nil
	}

	// 单独精确圆：无内孔时直接输出 OS_GEOMETRY_CIRCLE。
	if len(circles) == 1 && totalEntities == 1 {
		if info != nil {
			info.Loops, info.Arcs = 1, 1
			info.Area = math.Pi * circles[0].Radius * circles[0].Radius
		}
		if rings != nil {
			*rings = [][]exactSeg{circleToExactLoop(circles[0]).segs}
		}
		return encodeStandaloneCircle(circles[0]), nil
	}

	// 其余情形均组装为精确闭环（含圆形内孔/带孔圆形外环拆分为两段半圆，以及精确样条三次段）。
	var loops []exactLoop
	for _, c := range circles {
		loops = append(loops, circleToExactLoop(c))
	}
	for _, ellipse := range ellipses {
		loops = append(loops, ellipseLoop(ellipse))
	}
	loops = append(loops, closedSplineLoops...)
	if len(openSegs) > 0 {
		chained, err := chainExactLoops(openSegs)
		if err != nil {
			return nil, err
		}
		loops = append(loops, chained...)
	}

	if len(loops) == 0 {
		return nil, fmt.Errorf("草图中没有闭合轮廓")
	}

	// 校验每个环面积非退化并先统一为 CCW，方便后续几何校验与包含判定。
	for i := range loops {
		if (hasCubic || len(ellipses) > 0) && loops[i].segs[0].kind != exactEllipse {
			if err := joinSplineLoop(loops[i].segs, info); err != nil {
				return nil, err
			}
		}
		area := exactLoopSignedArea(loops[i].segs)
		if !isFinite(area) || math.Abs(area) <= exactAreaTol {
			return nil, fmt.Errorf("草图包含零面积或退化闭环")
		}
		if area < 0 {
			loops[i].segs = reverseExactLoop(loops[i].segs)
			area = -area
		}
		loops[i].area = area
	}

	// Reject by analytic bounds before testing pairs of wires. Perforated
	// plates usually have hundreds of mutually disjoint circular holes.
	boxes := make([]profileBox, len(loops))
	for i, loop := range loops {
		boxes[i] = boundsOfRing(loop.segs)
	}
	for i := range loops {
		if err := validateLoopNoSelfIntersection(loops[i].segs); err != nil {
			return nil, err
		}
		for j := i + 1; j < len(loops); j++ {
			if !boxes[i].separate(boxes[j]) && loopsIntersectOrTouch(loops[i].segs, loops[j].segs) {
				return nil, fmt.Errorf("草图轮廓存在相交或相切，不支持重叠轮廓")
			}
		}
	}

	// Group holes by the smallest enclosing wire, independent of entity order.
	depths := make([]int, len(loops))
	parents := make([]int, len(loops))
	for i := range loops {
		parents[i] = -1
		probe := loops[i].segs[0].p0
		for j := range loops {
			if i == j || loops[j].area <= loops[i].area+exactAreaTol {
				continue
			}
			if boxes[j].encloses(boxes[i]) && pointInExactLoopCCW(probe, loops[j].segs) {
				depths[i]++
				if parents[i] < 0 || loops[j].area < loops[parents[i]].area {
					parents[i] = j
				}
			}
		}
	}

	var groups []profileRegion
	for i, depth := range depths {
		if depth%2 != 0 {
			continue
		}
		if regions == nil && depth > 0 {
			return nil, fmt.Errorf("当前精确轮廓不支持多层嵌套轮廓")
		}
		if regions == nil && len(groups) > 0 {
			return nil, fmt.Errorf("当前精确轮廓仅支持单个外环，不支持多个外环")
		}
		ordered := profileRegion{loops[i].segs}
		area := loops[i].area
		for j, parent := range parents {
			if parent == i {
				area -= loops[j].area
				ordered = append(ordered, reverseExactLoop(loops[j].segs))
			}
		}
		if area <= exactAreaTol {
			return nil, fmt.Errorf("草图轮廓有效面积无效")
		}
		groups = append(groups, ordered)
		if info != nil {
			info.Loops += len(ordered)
			info.Area += area
			for _, loop := range ordered {
				for _, edge := range loop {
					switch edge.kind {
					case 0:
						info.Lines++
					case 1:
						info.Arcs++
					case 2:
						info.Cubics++
					case exactEllipse:
						info.Ellipses++
					}
				}
			}
		}
	}
	if len(groups) == 0 {
		return nil, fmt.Errorf("草图中没有有效外轮廓")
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

func (r profileRegion) encode() []float64 {
	for _, ring := range r {
		for _, edge := range ring {
			if edge.kind > 1 {
				return encodeSplineLoops(r)
			}
		}
	}
	return encodeCompositeLoops(r)
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFiniteVec2(v Vec2) bool {
	return isFinite(v.X) && isFinite(v.Y)
}

func arcEntityToExactSeg(e *Entity) (exactSeg, error) {
	if len(e.Pts) < 3 || !isFiniteVec2(e.Pts[0]) || !isFiniteVec2(e.Pts[1]) || !isFiniteVec2(e.Pts[2]) {
		return exactSeg{}, fmt.Errorf("圆弧图元参数无效")
	}
	c, p1, p2 := e.Pts[0], e.Pts[1], e.Pts[2]
	r1 := p1.Dist(c)
	r2 := p2.Dist(c)
	r := 0.5 * (r1 + r2)
	if !isFinite(r) || r <= 1e-8 {
		return exactSeg{}, fmt.Errorf("圆弧半径必须大于零")
	}
	if math.Abs(r1-r2) > exactEndpointTol*math.Max(1.0, r) {
		return exactSeg{}, fmt.Errorf("圆弧两端点到圆心距离不一致")
	}
	if p1.Dist(p2) <= 1e-8 {
		return exactSeg{}, fmt.Errorf("草图包含退化或首尾重合的圆弧")
	}
	start, end := e.ArcAngles()
	sweep := end - start
	if !isFinite(sweep) || math.Abs(sweep) <= 1e-8 || math.Abs(sweep) >= 2*math.Pi-1e-8 {
		return exactSeg{}, fmt.Errorf("圆弧扫掠角无效")
	}
	return exactSeg{
		kind:   1,
		p0:     p1,
		p1:     p2,
		center: c,
		radius: r,
		sweep:  sweep,
	}, nil
}

func polygonSegments(points []Vec2) []exactSeg {
	ring := make([]exactSeg, len(points))
	for i, a := range points {
		ring[i] = exactSeg{p0: a, p1: points[(i+1)%len(points)]}
	}
	return ring
}

func circleSegments(center Vec2, r float64) []exactSeg {
	return circleToExactLoop(&Entity{Pts: []Vec2{center}, Radius: r}).segs
}

func circleToExactLoop(e *Entity) exactLoop {
	c := e.Pts[0]
	r := e.Radius
	pR := V2(c.X+r, c.Y)
	pL := V2(c.X-r, c.Y)
	return exactLoop{
		segs: []exactSeg{
			{sourceID: e.ID, kind: 1, p0: pR, p1: pL, center: c, radius: r, sweep: math.Pi},
			{sourceID: e.ID, kind: 1, p0: pL, p1: pR, center: c, radius: r, sweep: math.Pi},
		},
	}
}

func encodeStandaloneCircle(e *Entity) []float64 {
	p := make([]float64, osBaseParamCount)
	c := e.Pts[0]
	p[2] = osProfileCircle
	p[4] = c.X
	p[5] = c.Y
	p[6] = c.X + e.Radius
	p[7] = c.Y
	return p
}

func encodeStandaloneEllipse(e *Entity) []float64 {
	p := make([]float64, osBaseParamCount+4)
	c := e.Pts[0]
	cosR, sinR := math.Cos(e.Rotation), math.Sin(e.Rotation)
	p[2] = osProfileEllipse
	p[4] = c.X
	p[5] = c.Y
	p[6] = c.X + e.Rx*cosR
	p[7] = c.Y + e.Rx*sinR
	p[33] = c.X - e.Ry*sinR
	p[34] = c.Y + e.Ry*cosR
	p[35] = e.Rx
	p[36] = e.Ry
	return p
}

func encodeCompositeLoops(loops [][]exactSeg) []float64 {
	totalSegs := 0
	for _, lp := range loops {
		totalSegs += len(lp)
	}
	p := make([]float64, osBaseParamCount, osBaseParamCount+1+len(loops)+totalSegs*7)
	p[2] = osProfileCompositeLoop

	minX, minY, maxX, maxY := exactLoopBounds(loops[0])
	p[4] = minX
	p[5] = minY
	p[6] = maxX
	p[7] = maxY

	p = append(p, float64(len(loops)))
	for _, lp := range loops {
		p = append(p, float64(len(lp)))
		for _, seg := range lp {
			if seg.kind == 1 {
				p = append(p, 1, seg.p0.X, seg.p0.Y, seg.p1.X, seg.p1.Y, seg.radius, seg.sweep)
			} else {
				p = append(p, 0, seg.p0.X, seg.p0.Y, seg.p1.X, seg.p1.Y, 0, 0)
			}
		}
	}
	return p
}

func encodeSplineLoops(loops [][]exactSeg) []float64 {
	totalSegs := 0
	for _, lp := range loops {
		totalSegs += len(lp)
	}
	p := make([]float64, osBaseParamCount, osBaseParamCount+1+len(loops)+totalSegs*9)
	p[2] = osProfileSplineLoop

	minX, minY, maxX, maxY := exactLoopBounds(loops[0])
	p[4] = minX
	p[5] = minY
	p[6] = maxX
	p[7] = maxY

	p = append(p, float64(len(loops)))
	for _, lp := range loops {
		count := len(p)
		p = append(p, float64(len(lp)))
		for _, seg := range lp {
			switch seg.kind {
			case profileEllipticArc:
				spans := seg.ellipticSpans()
				p[count] += float64(len(spans) - 1)
				for _, span := range spans {
					a, b, c := span.poles[0], span.poles[1], span.poles[2]
					p = append(p, 4, a.X, a.Y, c.X, c.Y, b.X, b.Y, span.weight, 0)
				}
			case exactEllipse:
				p = append(p, exactEllipse, seg.center.X, seg.center.Y, seg.ctrl1.X, seg.ctrl1.Y, seg.ctrl2.X, seg.ctrl2.Y, math.Copysign(1, seg.sweep), 0)
			case 2:
				p = append(p, 2, seg.p0.X, seg.p0.Y, seg.p1.X, seg.p1.Y, seg.ctrl1.X, seg.ctrl1.Y, seg.ctrl2.X, seg.ctrl2.Y)
			case 1:
				p = append(p, 1, seg.p0.X, seg.p0.Y, seg.p1.X, seg.p1.Y, seg.radius, seg.sweep, 0, 0)
			default:
				p = append(p, 0, seg.p0.X, seg.p0.Y, seg.p1.X, seg.p1.Y, 0, 0, 0, 0)
			}
		}
	}
	return p
}

// These conservative predicates can only rule a pair out. Containment
// and intersection still require the actual line, conic or cubic tests.
type profileBox struct{ x0, y0, x1, y1 float64 }

func boundsOfRing(ring []exactSeg) profileBox {
	a, b, c, d := exactLoopBounds(ring)
	return profileBox{a, b, c, d}
}

func (a profileBox) separate(b profileBox) bool {
	return a.x1+exactEndpointTol < b.x0 || b.x1+exactEndpointTol < a.x0 || a.y1+exactEndpointTol < b.y0 || b.y1+exactEndpointTol < a.y0
}

func (a profileBox) encloses(b profileBox) bool {
	return b.x0 >= a.x0-exactEndpointTol && b.y0 >= a.y0-exactEndpointTol && b.x1 <= a.x1+exactEndpointTol && b.y1 <= a.y1+exactEndpointTol
}

func exactLoopBounds(segs []exactSeg) (minX, minY, maxX, maxY float64) {
	minX, minY = math.Inf(1), math.Inf(1)
	maxX, maxY = math.Inf(-1), math.Inf(-1)
	include := func(pt Vec2) {
		if pt.X < minX {
			minX = pt.X
		}
		if pt.Y < minY {
			minY = pt.Y
		}
		if pt.X > maxX {
			maxX = pt.X
		}
		if pt.Y > maxY {
			maxY = pt.Y
		}
	}
	cardinals := [4]float64{0, math.Pi * 0.5, math.Pi, -math.Pi * 0.5}
	for _, seg := range segs {
		include(seg.p0)
		include(seg.p1)
		switch seg.kind {
		case 1:
			start := seg.startAngle()
			for _, a := range cardinals {
				if angleOnArc(a, start, seg.sweep, 1e-9) {
					include(V2(seg.center.X+seg.radius*math.Cos(a), seg.center.Y+seg.radius*math.Sin(a)))
				}
			}
		case exactEllipse:
			r := seg.ellipseExtents()
			include(seg.center.Sub(r))
			include(seg.center.Add(r))
		case profileEllipticArc:
			seg.ellipticExtrema(V2(1, 0), include)
			seg.ellipticExtrema(V2(0, 1), include)
		case 2:
			bMin, bMax := seg.cubicBezier().Bounds()
			include(bMin)
			include(bMax)
		}
	}
	return minX, minY, maxX, maxY
}

// chainExactLoops 将无序、可反向的直线与圆弧边按端点串联为简单闭环；
// 任意顶点度数 != 2 时明确拒绝（开环或分叉）。
func chainExactLoops(segs []exactSeg) ([]exactLoop, error) {
	var verts []Vec2
	intern := func(pt Vec2) int {
		best := -1
		bestD2 := exactEndpointTol * exactEndpointTol
		for i, v := range verts {
			d := v.Sub(pt)
			if d2 := d.Dot(d); d2 <= bestD2 {
				bestD2 = d2
				best = i
			}
		}
		if best >= 0 {
			return best
		}
		verts = append(verts, pt)
		return len(verts) - 1
	}

	type edgeVerts struct{ u, v int }
	ev := make([]edgeVerts, len(segs))
	adj := make([][]int, 0, len(segs)*2)
	ensureAdj := func(id int) {
		for len(adj) <= id {
			adj = append(adj, nil)
		}
	}

	for i, seg := range segs {
		u := intern(seg.p0)
		v := intern(seg.p1)
		if u == v {
			return nil, fmt.Errorf("草图包含首尾重合的退化边")
		}
		ev[i] = edgeVerts{u: u, v: v}
		ensureAdj(u)
		ensureAdj(v)
		adj[u] = append(adj[u], i)
		adj[v] = append(adj[v], i)
	}

	for _, inc := range adj {
		if len(inc) == 1 {
			return nil, fmt.Errorf("草图存在未闭合的开环边")
		}
		if len(inc) > 2 {
			return nil, fmt.Errorf("草图存在分叉或共享顶点，不支持非简单闭环")
		}
	}

	visited := make([]bool, len(segs))
	var loops []exactLoop
	for startIdx := range segs {
		if visited[startIdx] {
			continue
		}
		visited[startIdx] = true
		startV := ev[startIdx].u
		curV := ev[startIdx].v
		prevSeg := startIdx
		chain := []exactSeg{segs[startIdx]}

		for curV != startV {
			inc := adj[curV]
			nextSeg := inc[0]
			if nextSeg == prevSeg {
				nextSeg = inc[1]
			}
			if visited[nextSeg] {
				return nil, fmt.Errorf("草图闭环拓扑异常")
			}
			visited[nextSeg] = true
			if ev[nextSeg].u == curV {
				chain = append(chain, segs[nextSeg])
				curV = ev[nextSeg].v
			} else {
				chain = append(chain, segs[nextSeg].reversed())
				curV = ev[nextSeg].u
			}
			prevSeg = nextSeg
		}

		if len(chain) < 2 {
			return nil, fmt.Errorf("闭合轮廓至少需要两段边界")
		}
		loops = append(loops, exactLoop{segs: chain})
	}
	return loops, nil
}

func exactLoopSignedArea(segs []exactSeg) float64 {
	if len(segs) == 0 {
		return 0
	}
	origin := segs[0].p0
	area := 0.0
	for _, seg := range segs {
		switch seg.kind {
		case exactEllipse:
			area += .5 * seg.sweep * seg.ctrl1.Cross(seg.ctrl2)
		case 2:
			area += seg.cubicBezier().SignedArea(origin)
		default:
			q0 := seg.p0.Sub(origin)
			q1 := seg.p1.Sub(origin)
			area += 0.5 * q0.Cross(q1)
			if seg.kind == 1 {
				area += 0.5 * seg.radius * seg.radius * (seg.sweep - math.Sin(seg.sweep))
			} else if seg.kind == profileEllipticArc {
				area += .5 * seg.ctrl1.Cross(seg.ctrl2) * (seg.sweep - math.Sin(seg.sweep))
			}
		}
	}
	return area
}

func reverseExactLoop(segs []exactSeg) []exactSeg {
	n := len(segs)
	out := make([]exactSeg, n)
	for i := 0; i < n; i++ {
		out[i] = segs[n-1-i].reversed()
	}
	return out
}

// pointInExactLoopCCW 利用精确绕数判定点 p 是否严格位于 CCW 闭环内部（要求 p 不在边界上）。
func pointInExactLoopCCW(p Vec2, segs []exactSeg) bool {
	if len(segs) == 0 {
		return false
	}
	if len(segs) == 1 && segs[0].kind == exactEllipse {
		v := segs[0].ellipseLocal(p)
		return v.Dot(v) < 1
	}
	winding, onBoundary := exactLoopWinding(p, segs)
	return !onBoundary && winding > 0
}

func validateLoopNoSelfIntersection(segs []exactSeg) error {
	n := len(segs)
	for i := 0; i < n; i++ {
		if segs[i].kind == 2 && bezierSelfIntersects(segs[i]) {
			return fmt.Errorf("草图闭环包含自交或退化样条段")
		}
		for j := i + 1; j < n; j++ {
			var allowed []Vec2
			if (i+1)%n == j {
				allowed = append(allowed, segs[i].p1)
			}
			if (j+1)%n == i {
				allowed = append(allowed, segs[j].p1)
			}
			if segmentsIntersect(segs[i], segs[j], allowed) {
				return fmt.Errorf("草图闭环存在自交或重叠边")
			}
		}
	}
	return nil
}

func loopsIntersectOrTouch(a, b []exactSeg) bool {
	for _, sa := range a {
		for _, sb := range b {
			if segmentsIntersect(sa, sb, nil) {
				return true
			}
		}
	}
	return false
}

func isAllowedPoint(pt Vec2, allowed []Vec2) bool {
	for _, ap := range allowed {
		if pt.Dist(ap) <= exactEndpointTol {
			return true
		}
	}
	return false
}

func segmentsIntersect(a, b exactSeg, allowed []Vec2) bool {
	if a.kind == exactEllipse {
		return ellipseTouches(a, b)
	}
	if b.kind == exactEllipse {
		return ellipseTouches(b, a)
	}
	switch {
	case a.kind == 0 && b.kind == 0:
		return lineLineIntersect(a, b, allowed)
	case a.kind == 0 && b.kind == 1:
		return lineArcIntersect(a, b, allowed)
	case a.kind == 1 && b.kind == 0:
		return lineArcIntersect(b, a, allowed)
	case a.kind == 1 && b.kind == 1:
		return arcArcIntersect(a, b, allowed)
	case a.kind == 2 && b.kind == 0:
		return bezierLineIntersect(a, b, allowed)
	case a.kind == 0 && b.kind == 2:
		return bezierLineIntersect(b, a, allowed)
	case a.kind == 2 && b.kind == 1:
		return bezierArcIntersect(a, b, allowed)
	case a.kind == 1 && b.kind == 2:
		return bezierArcIntersect(b, a, allowed)
	case a.kind == 2 && b.kind == 2:
		return bezierBezierIntersect(a, b, allowed)
	default:
		return true
	}
}

func lineLineIntersect(a, b exactSeg, allowed []Vec2) bool {
	u := a.p1.Sub(a.p0)
	v := b.p1.Sub(b.p0)
	w := b.p0.Sub(a.p0)
	uLen := u.Len()
	vLen := v.Len()
	if uLen <= 1e-12 || vLen <= 1e-12 {
		return true
	}
	denom := u.Cross(v)
	if math.Abs(denom) > 1e-10*uLen*vLen {
		t := w.Cross(v) / denom
		s := w.Cross(u) / denom
		tTol := exactGeomTol / uLen
		sTol := exactGeomTol / vLen
		if t >= -tTol && t <= 1+tTol && s >= -sTol && s <= 1+sTol {
			pt := a.p0.Add(u.Scale(t))
			return !isAllowedPoint(pt, allowed)
		}
		return false
	}

	// 平行线：检查是否共线并重叠/接触。
	if math.Abs(w.Cross(u))/uLen > exactGeomTol {
		return false
	}
	u2 := u.Dot(u)
	t0 := b.p0.Sub(a.p0).Dot(u) / u2
	t1 := b.p1.Sub(a.p0).Dot(u) / u2
	lo, hi := t0, t1
	if lo > hi {
		lo, hi = hi, lo
	}
	ovLo := math.Max(0, lo)
	ovHi := math.Min(1, hi)
	overlapLen := (ovHi - ovLo) * uLen
	if overlapLen > exactEndpointTol {
		return true
	}
	if overlapLen >= -exactGeomTol {
		pt := a.p0.Add(u.Scale(0.5 * (ovLo + ovHi)))
		return !isAllowedPoint(pt, allowed)
	}
	return false
}

func lineArcIntersect(line, arc exactSeg, allowed []Vec2) bool {
	d := line.p1.Sub(line.p0)
	segLen := d.Len()
	if segLen <= 1e-12 {
		return true
	}
	len2 := d.Dot(d)
	f := line.p0.Sub(arc.center)
	tClosest := -f.Dot(d) / len2
	closest := line.p0.Add(d.Scale(tClosest))
	dist := closest.Dist(arc.center)
	if dist > arc.radius+exactGeomTol {
		return false
	}

	start := arc.startAngle()
	angTol := math.Max(1e-12, exactGeomTol/arc.radius)
	tTol := exactGeomTol / segLen

	checkT := func(t float64) bool {
		if t < -tTol || t > 1+tTol {
			return false
		}
		tc := math.Max(0, math.Min(1, t))
		pt := line.p0.Add(d.Scale(tc))
		if math.Abs(pt.Dist(arc.center)-arc.radius) > exactEndpointTol {
			return false
		}
		if !angleOnArc(pt.Sub(arc.center).Angle(), start, arc.sweep, angTol) {
			return false
		}
		return !isAllowedPoint(pt, allowed)
	}

	if dist >= arc.radius-exactGeomTol {
		return checkT(tClosest)
	}
	halfChord := math.Sqrt(math.Max(0, arc.radius*arc.radius-dist*dist))
	dt := halfChord / segLen
	return checkT(tClosest-dt) || checkT(tClosest+dt)
}

func arcArcIntersect(a, b exactSeg, allowed []Vec2) bool {
	dVec := b.center.Sub(a.center)
	d := dVec.Len()
	if d <= exactGeomTol {
		// 同心圆弧：半径不同则永不相交，半径相同则检查角度区间重叠。
		if math.Abs(a.radius-b.radius) > exactGeomTol {
			return false
		}
		sA, lenA := normalizeArcCCW(a)
		sB, lenB := normalizeArcCCW(b)
		angTol := math.Max(1e-12, exactEndpointTol/math.Max(a.radius, b.radius))
		for k := -1; k <= 1; k++ {
			shift := float64(k) * 2 * math.Pi
			lo := math.Max(sA, sB+shift)
			hi := math.Min(sA+lenA, sB+lenB+shift)
			if hi-lo > angTol {
				return true
			}
			if hi-lo >= -angTol {
				midA := 0.5 * (lo + hi)
				pt := V2(a.center.X+a.radius*math.Cos(midA), a.center.Y+a.radius*math.Sin(midA))
				if !isAllowedPoint(pt, allowed) {
					return true
				}
			}
		}
		return false
	}

	if d > a.radius+b.radius+exactGeomTol || d < math.Abs(a.radius-b.radius)-exactGeomTol {
		return false
	}

	u := dVec.Scale(1.0 / d)
	perp := u.Perp()
	proj := (a.radius*a.radius - b.radius*b.radius + d*d) / (2 * d)
	h2 := a.radius*a.radius - proj*proj
	if h2 < 0 {
		h2 = 0
	}
	h := math.Sqrt(h2)
	mid := a.center.Add(u.Scale(proj))

	sA := a.startAngle()
	sB := b.startAngle()
	tolA := math.Max(1e-12, exactGeomTol/a.radius)
	tolB := math.Max(1e-12, exactGeomTol/b.radius)

	checkPt := func(pt Vec2) bool {
		if !angleOnArc(pt.Sub(a.center).Angle(), sA, a.sweep, tolA) {
			return false
		}
		if !angleOnArc(pt.Sub(b.center).Angle(), sB, b.sweep, tolB) {
			return false
		}
		return !isAllowedPoint(pt, allowed)
	}

	if h <= 1e-12 {
		return checkPt(mid)
	}
	return checkPt(mid.Add(perp.Scale(h))) || checkPt(mid.Sub(perp.Scale(h)))
}

func normalizeArcCCW(arc exactSeg) (start, span float64) {
	start = arc.startAngle()
	span = arc.sweep
	if span < 0 {
		start += span
		span = -span
	}
	for start < 0 {
		start += 2 * math.Pi
	}
	for start >= 2*math.Pi {
		start -= 2 * math.Pi
	}
	return start, span
}

func angleOnArc(theta, start, sweep, angTol float64) bool {
	var rel, span float64
	if sweep > 0 {
		rel = theta - start
		span = sweep
	} else {
		rel = start - theta
		span = -sweep
	}
	for rel < -angTol {
		rel += 2 * math.Pi
	}
	for rel >= 2*math.Pi-angTol {
		rel -= 2 * math.Pi
	}
	return rel >= -angTol && rel <= span+angTol
}
