package cad

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
)

const (
	ruledMaxVertices = maxSurfaceSamples
	ruledRelEps      = 1e-9
)

type ruledEdge struct {
	idx        int
	p0, p1     Vec2
	q0, q1     Vec2
	dp, dq     Vec2
	minX, maxX float64
	minY, maxY float64
}

func (e ruledEdge) eval(t float64) (Vec2, Vec2) {
	return Vec2{e.p0.X + t*e.dp.X, e.p0.Y + t*e.dp.Y},
		Vec2{e.q0.X + t*e.dq.X, e.q0.Y + t*e.dq.Y}
}

// validateRuledStrip 对两条具有共同拓扑的 2D 折线截面之间的直纹放样进行连续相交保护。
// 对任意 0 <= t <= 1 的插值折线 P_i(t) = a_i + t*(b_i - a_i)：
// 1. 拒绝任意时刻出现退化边；
// 2. 拒绝任意时刻邻接边发生回折重叠（允许正常共线同向）；
// 3. 拒绝任意时刻非邻接边发生相交或容差内接触。
func validateRuledStrip(a, b []Vec2, closed bool) error {
	n := len(a)
	if n != len(b) {
		return fmt.Errorf("直纹放样截面顶点数不一致：%d 与 %d", n, len(b))
	}
	if n > ruledMaxVertices {
		return fmt.Errorf("直纹放样截面顶点数超过上限：%d > %d", n, ruledMaxVertices)
	}
	if closed {
		if n < 3 {
			return fmt.Errorf("闭合直纹放样截面至少需要 3 个顶点，当前为 %d", n)
		}
	} else if n < 2 {
		return fmt.Errorf("开放直纹放样截面至少需要 2 个顶点，当前为 %d", n)
	}

	ca, err := ruledSectionCenter(a, "起始")
	if err != nil {
		return err
	}
	cb, err := ruledSectionCenter(b, "终止")
	if err != nil {
		return err
	}

	// 各截面分别减去自身中心不改变任意时刻 t 的相对几何关系，可消除大坐标平移与大截面位移带来的精度损失。
	scale := 0.0
	for i := 0; i < n; i++ {
		ax := math.Abs(a[i].X - ca.X)
		ay := math.Abs(a[i].Y - ca.Y)
		bx := math.Abs(b[i].X - cb.X)
		by := math.Abs(b[i].Y - cb.Y)
		if ax > scale {
			scale = ax
		}
		if ay > scale {
			scale = ay
		}
		if bx > scale {
			scale = bx
		}
		if by > scale {
			scale = by
		}
	}
	if !isFinite(scale) || scale == 0 {
		return errors.New("直纹放样截面退化为单点或尺寸无效")
	}

	m := n - 1
	if closed {
		m = n
	}
	edges := make([]ruledEdge, m)
	for i := 0; i < m; i++ {
		j := i + 1
		if j == n {
			j = 0
		}
		p0 := Vec2{(a[i].X - ca.X) / scale, (a[i].Y - ca.Y) / scale}
		p1 := Vec2{(b[i].X - cb.X) / scale, (b[i].Y - cb.Y) / scale}
		q0 := Vec2{(a[j].X - ca.X) / scale, (a[j].Y - ca.Y) / scale}
		q1 := Vec2{(b[j].X - cb.X) / scale, (b[j].Y - cb.Y) / scale}

		e := ruledEdge{
			idx:  i,
			p0:   p0,
			p1:   p1,
			q0:   q0,
			q1:   q1,
			dp:   p1.Sub(p0),
			dq:   q1.Sub(q0),
			minX: math.Min(math.Min(p0.X, p1.X), math.Min(q0.X, q1.X)),
			maxX: math.Max(math.Max(p0.X, p1.X), math.Max(q0.X, q1.X)),
			minY: math.Min(math.Min(p0.Y, p1.Y), math.Min(q0.Y, q1.Y)),
			maxY: math.Max(math.Max(p0.Y, p1.Y), math.Max(q0.Y, q1.Y)),
		}
		edges[i] = e

		if minLen, tMin := ruledEdgeMinLen(e); minLen <= ruledRelEps {
			return fmt.Errorf("直纹放样在 t=%.6f 处存在退化边（边 %d）", tMin, i)
		}
	}

	// 检查相邻边回折重叠（允许正常共线同向）。
	adjCount := m - 1
	if closed {
		adjCount = m
	}
	for i := 0; i < adjCount; i++ {
		j := i + 1
		if j == m {
			j = 0
		}
		if hit, tHit := ruledAdjacentFoldBack(edges[i], edges[j], ruledRelEps); hit {
			return fmt.Errorf("直纹放样在 t=%.6f 处存在邻接边回折重叠（边 %d 与边 %d）", tHit, i, j)
		}
	}

	// 边数不足以形成非邻接边对时可直接返回。
	if m <= 2 || (closed && m <= 3) {
		return nil
	}

	// 按扫掠包围盒 X 下界排序并做扫掠剪枝，避免无意义的非邻接对检测。
	slices.SortFunc(edges, func(x, y ruledEdge) int {
		if c := cmp.Compare(x.minX, y.minX); c != 0 {
			return c
		}
		return cmp.Compare(x.idx, y.idx)
	})

	for i := 0; i < m; i++ {
		ei := edges[i]
		limitX := ei.maxX + ruledRelEps
		for j := i + 1; j < m; j++ {
			ej := edges[j]
			if ej.minX > limitX {
				break
			}
			if ei.maxY+ruledRelEps < ej.minY || ej.maxY+ruledRelEps < ei.minY {
				continue
			}
			if ruledEdgesAdjacent(ei.idx, ej.idx, m, closed) {
				continue
			}
			if hit, tHit := ruledNonAdjacentIntersect(ei, ej, ruledRelEps); hit {
				aIdx, bIdx := ei.idx, ej.idx
				if aIdx > bIdx {
					aIdx, bIdx = bIdx, aIdx
				}
				return fmt.Errorf("直纹放样在 t=%.6f 处存在非邻接边相交或接触（边 %d 与边 %d）", tHit, aIdx, bIdx)
			}
		}
	}

	return nil
}

func ruledSectionCenter(pts []Vec2, label string) (Vec2, error) {
	minX, maxX := math.Inf(1), math.Inf(-1)
	minY, maxY := math.Inf(1), math.Inf(-1)
	for i, p := range pts {
		if !isFinite(p.X) || !isFinite(p.Y) {
			return Vec2{}, fmt.Errorf("直纹放样%s截面顶点 %d 包含无效数值", label, i)
		}
		if p.X < minX {
			minX = p.X
		}
		if p.X > maxX {
			maxX = p.X
		}
		if p.Y < minY {
			minY = p.Y
		}
		if p.Y > maxY {
			maxY = p.Y
		}
	}
	return Vec2{0.5*minX + 0.5*maxX, 0.5*minY + 0.5*maxY}, nil
}

func ruledEdgesAdjacent(i, j, m int, closed bool) bool {
	d := i - j
	if d < 0 {
		d = -d
	}
	if d == 1 {
		return true
	}
	return closed && d == m-1
}

// ruledEdgeMinLen 返回边向量 E(t) 在 t ∈ [0, 1] 上的最小模长及对应时刻。
func ruledEdgeMinLen(e ruledEdge) (float64, float64) {
	d0 := e.q0.Sub(e.p0)
	d1 := e.dq.Sub(e.dp)
	denom := d1.Dot(d1)
	t := 0.0
	if denom > 0 {
		t = -d0.Dot(d1) / denom
		if t < 0 {
			t = 0
		} else if t > 1 {
			t = 1
		}
	}
	var v Vec2
	switch t {
	case 0:
		v = d0
	case 1:
		v = e.q1.Sub(e.p1)
	default:
		v = Vec2{d0.X + t*d1.X, d0.Y + t*d1.Y}
	}
	return math.Hypot(v.X, v.Y), t
}

// ruledAdjacentFoldBack 检测相邻两条边在 t ∈ [0, 1] 上是否存在 180° 回折重叠。
func ruledAdjacentFoldBack(e1, e2 ruledEdge, epsAngle float64) (bool, float64) {
	u0 := e1.q0.Sub(e1.p0)
	u1 := e1.dq.Sub(e1.dp)
	v0 := e2.q0.Sub(e2.p0)
	v1 := e2.dq.Sub(e2.dp)

	check := func(t float64) bool {
		var d1, d2 Vec2
		switch t {
		case 0:
			d1, d2 = u0, v0
		case 1:
			d1, d2 = e1.q1.Sub(e1.p1), e2.q1.Sub(e2.p1)
		default:
			d1 = Vec2{u0.X + t*u1.X, u0.Y + t*u1.Y}
			d2 = Vec2{v0.X + t*v1.X, v0.Y + t*v1.Y}
		}
		if d1.Dot(d2) >= 0 {
			return false
		}
		l1 := math.Hypot(d1.X, d1.Y)
		l2 := math.Hypot(d2.X, d2.Y)
		return math.Abs(d1.Cross(d2)) <= epsAngle*l1*l2
	}

	if check(0) {
		return true, 0
	}
	if check(1) {
		return true, 1
	}

	// C(t) = d1(t) × d2(t) 为 t 的二次多项式，回折临界点必位于其根或极值点处。
	roots, count := ruledQuadCriticals(
		u1.Cross(v1),
		u0.Cross(v1)+u1.Cross(v0),
		u0.Cross(v0),
	)
	for i := 0; i < count; i++ {
		if check(roots[i]) {
			return true, roots[i]
		}
	}
	return false, 0
}

// ruledNonAdjacentIntersect 检测非邻接边对在 t ∈ [0, 1] 上是否相交或在容差 eps 内接触。
func ruledNonAdjacentIntersect(ei, ej ruledEdge, eps float64) (bool, float64) {
	epsSq := eps * eps

	if ruledSegSegDistSq(ei.p0, ei.q0, ej.p0, ej.q0) <= epsSq {
		return true, 0
	}
	if ruledSegSegDistSq(ei.p1, ei.q1, ej.p1, ej.q1) <= epsSq {
		return true, 1
	}

	// 4 个端点-边方向叉积二次多项式的根与极值点，覆盖穿越、擦碰及瞬时交叉事件。
	eu0, eu1 := ei.q0.Sub(ei.p0), ei.dq.Sub(ei.dp)
	ev0, ev1 := ej.q0.Sub(ej.p0), ej.dq.Sub(ej.dp)

	if hit, t := checkOrientCritical(ei, ej, epsSq, eu0, eu1, ej.p0.Sub(ei.p0), ej.dp.Sub(ei.dp)); hit {
		return true, t
	}
	if hit, t := checkOrientCritical(ei, ej, epsSq, eu0, eu1, ej.q0.Sub(ei.p0), ej.dq.Sub(ei.dp)); hit {
		return true, t
	}
	if hit, t := checkOrientCritical(ei, ej, epsSq, ev0, ev1, ei.p0.Sub(ej.p0), ei.dp.Sub(ej.dp)); hit {
		return true, t
	}
	if hit, t := checkOrientCritical(ei, ej, epsSq, ev0, ev1, ei.q0.Sub(ej.p0), ei.dq.Sub(ej.dp)); hit {
		return true, t
	}

	// 4 对端点的最近接近时刻，覆盖共线滑过、端对端接触及容差内擦过。
	if hit, t := checkEndpointApproach(ei, ej, epsSq, ei.p0, ei.dp, ej.p0, ej.dp); hit {
		return true, t
	}
	if hit, t := checkEndpointApproach(ei, ej, epsSq, ei.p0, ei.dp, ej.q0, ej.dq); hit {
		return true, t
	}
	if hit, t := checkEndpointApproach(ei, ej, epsSq, ei.q0, ei.dq, ej.p0, ej.dp); hit {
		return true, t
	}
	if hit, t := checkEndpointApproach(ei, ej, epsSq, ei.q0, ei.dq, ej.q0, ej.dq); hit {
		return true, t
	}

	return false, 0
}

func ruledEdgesHitAt(ei, ej ruledEdge, t, epsSq float64) bool {
	p, q := ei.eval(t)
	r, s := ej.eval(t)
	return ruledSegSegDistSq(p, q, r, s) <= epsSq
}

func checkOrientCritical(ei, ej ruledEdge, epsSq float64, u0, u1, w0, w1 Vec2) (bool, float64) {
	roots, count := ruledQuadCriticals(
		u1.Cross(w1),
		u0.Cross(w1)+u1.Cross(w0),
		u0.Cross(w0),
	)
	for i := 0; i < count; i++ {
		if ruledEdgesHitAt(ei, ej, roots[i], epsSq) {
			return true, roots[i]
		}
	}
	return false, 0
}

func checkEndpointApproach(ei, ej ruledEdge, epsSq float64, a0, va, b0, vb Vec2) (bool, float64) {
	d0 := a0.Sub(b0)
	dv := va.Sub(vb)
	denom := dv.Dot(dv)
	if denom <= 0 {
		return false, 0
	}
	t := -d0.Dot(dv) / denom
	if t > 0 && t < 1 && ruledEdgesHitAt(ei, ej, t, epsSq) {
		return true, t
	}
	return false, 0
}

// ruledQuadCriticals 返回二次多项式 a*t^2 + b*t + c 在开区间 (0, 1) 内的极值点与实根。
func ruledQuadCriticals(a, b, c float64) ([3]float64, int) {
	var out [3]float64
	n := 0

	scale := math.Max(math.Abs(a), math.Max(math.Abs(b), math.Abs(c)))
	if scale == 0 || !isFinite(scale) {
		return out, 0
	}
	a /= scale
	b /= scale
	c /= scale

	if a == 0 {
		if b != 0 {
			t := -c / b
			if t > 0 && t < 1 {
				out[n] = t
				n++
			}
		}
		return out, n
	}

	tv := -b / (2 * a)
	if tv > 0 && tv < 1 {
		out[n] = tv
		n++
	}

	disc := b*b - 4*a*c
	if disc < 0 {
		return out, n
	}
	sqrtD := math.Sqrt(disc)
	var q float64
	if b >= 0 {
		q = -0.5 * (b + sqrtD)
	} else {
		q = -0.5 * (b - sqrtD)
	}
	t1 := q / a
	if t1 > 0 && t1 < 1 {
		out[n] = t1
		n++
	}
	if q != 0 {
		t2 := c / q
		if t2 > 0 && t2 < 1 {
			out[n] = t2
			n++
		}
	}
	return out, n
}

// ruledSegSegDistSq 计算二维线段 pq 与 rs 之间的欧氏距离平方；若严格相交则返回 0。
func ruledSegSegDistSq(p, q, r, s Vec2) float64 {
	// Disjoint ranges rule out a strict crossing. Subdivision of slanted
	// edges can give separated collinear subsegments tiny orientation values
	// of opposite signs. Do not introduce an angular threshold here: an
	// actual shallow crossing still counts. Distance checks also handle
	// close but disjoint edges and overlapping collinear segments.
	if max(min(p.X, q.X), min(r.X, s.X)) <= min(max(p.X, q.X), max(r.X, s.X)) &&
		max(min(p.Y, q.Y), min(r.Y, s.Y)) <= min(max(p.Y, q.Y), max(r.Y, s.Y)) {
		pq, rs := q.Sub(p), s.Sub(r)
		o1, o2 := pq.Cross(r.Sub(p)), pq.Cross(s.Sub(p))
		o3, o4 := rs.Cross(p.Sub(r)), rs.Cross(q.Sub(r))
		if ((o1 > 0 && o2 < 0) || (o1 < 0 && o2 > 0)) &&
			((o3 > 0 && o4 < 0) || (o3 < 0 && o4 > 0)) {
			return 0
		}
	}
	d := ruledPointSegDistSq(p, r, s)
	if v := ruledPointSegDistSq(q, r, s); v < d {
		d = v
	}
	if v := ruledPointSegDistSq(r, p, q); v < d {
		d = v
	}
	if v := ruledPointSegDistSq(s, p, q); v < d {
		d = v
	}
	return d
}

func ruledPointSegDistSq(pt, a, b Vec2) float64 {
	ab := b.Sub(a)
	ap := pt.Sub(a)
	denom := ab.Dot(ab)
	if denom == 0 {
		return ap.Dot(ap)
	}
	u := ap.Dot(ab) / denom
	if u <= 0 {
		return ap.Dot(ap)
	}
	if u >= 1 {
		bp := pt.Sub(b)
		return bp.Dot(bp)
	}
	dx := ap.X - u*ab.X
	dy := ap.Y - u*ab.Y
	return dx*dx + dy*dy
}
