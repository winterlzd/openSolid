package cad

import (
	"fmt"
	"math"
	"slices"
)

const (
	pipeBendCollinearTol = 1e-8 // 连续共线中继点合并的角度容差（弧度）
	pipeBendReversalTol  = 1e-6 // 180° 回折拒绝的角度容差（弧度）
)

type pipeBendCorner struct {
	tIn    Vec2
	tOut   Vec2
	center Vec2
	trim   float64
	cw     bool
}

// roundedPipePath 将由纯直线组成的开放折线或闭合多边形路径草图自动弯管：
// 所有拐点以统一中心线半径 bendRadius 的解析相切圆弧替代，合并连续共线中继点，
// 允许恰好抵消的直段省略，拒绝重叠、180° 回折与非纯直线输入。
// 函数不修改原草图或全局 ID 计数器，返回保持原支撑平面信息的临时草图供 validatedPipePath 调用。
func roundedPipePath(sk *Sketch, bendRadius float64) (*Sketch, error) {
	if sk == nil {
		return nil, fmt.Errorf("未找到管路扫描路径草图")
	}
	if !isFinite(bendRadius) || bendRadius <= surfaceJoinTol {
		return nil, fmt.Errorf("自动弯管半径必须为有限正数")
	}
	for _, e := range sk.Entities {
		if e == nil || e.Construction || e.Kind == EntityCenterline || e.Kind == EntityPoint {
			continue
		}
		if e.Kind != EntityLine {
			return nil, fmt.Errorf("自动弯曲仅支持直线组成的路径")
		}
	}
	sec, err := makeSurfaceSection(sk)
	if err != nil {
		return nil, err
	}
	rawPts := extractOrderedPolylineVertices(sec.segs, sec.closed)
	pts, err := simplifyPipeBendVertices(rawPts, sec.closed)
	if err != nil {
		return nil, err
	}
	// Build names from the two source lines that meet at each corner.
	// An intermediate straight can shrink to zero without renumbering any
	// downstream face. Reversing traversal must preserve the same identity.
	index := make(map[Vec2]int, len(rawPts))
	for i, p := range rawPts {
		index[p] = i
	}
	pair := func(a, b int) string {
		m := len(sec.segs)
		left, right := sec.segs[(a+m)%m].sourceID, sec.segs[b%m].sourceID
		if left == right {
			return left
		}
		return min(left, right) + "-" + max(left, right)
	}
	n := len(pts)
	corners := make([]pipeBendCorner, n)
	for i, pt := range pts {
		if !sec.closed && (i == 0 || i == n-1) {
			corners[i] = pipeBendCorner{tIn: pt, tOut: pt}
			continue
		}
		c, err := computePipeBendCorner(pts[(i+n-1)%n], pt, pts[(i+1)%n], bendRadius)
		if err != nil {
			return nil, fmt.Errorf("第 %d 个拐点无法弯曲，%w", i+1, err)
		}
		corners[i] = c
	}
	entities := make([]*Entity, 0, 2*n)
	for i, c := range corners {
		src := index[pts[i]]
		if c.trim > 0 {
			entities = append(entities, &Entity{ID: "bend-" + pair(src-1, src), Kind: EntityArc, Pts: []Vec2{c.center, c.tIn, c.tOut}, CW: c.cw})
		}
		if !sec.closed && i == n-1 {
			break
		}
		next := (i + 1) % n
		length := pts[i].Dist(pts[next])
		used := c.trim + corners[next].trim
		remaining := length - used
		tol := math.Min(1e-7, 1e-10*math.Max(1, math.Max(length, bendRadius)))
		if !isFinite(remaining) || remaining < -tol {
			return nil, fmt.Errorf("第 %d 条直段长度 %.6g 不足以容纳相邻弯头占长 %.6g", i+1, length, used)
		}
		if remaining > surfaceJoinTol {
			ref := pair(src, (index[pts[next]]+len(sec.segs)-1)%len(sec.segs))
			entities = append(entities, &Entity{ID: ref, Kind: EntityLine, Pts: []Vec2{c.tOut, corners[next].tIn}})
		}
	}
	return clonePipeBendSketch(sk, entities), nil
}

func extractOrderedPolylineVertices(segs []exactSeg, closed bool) []Vec2 {
	m := len(segs)
	if closed {
		pts := make([]Vec2, m)
		for i := 0; i < m; i++ {
			prev := (i - 1 + m) % m
			pts[i] = joinBendVertex(segs[prev].p1, segs[i].p0)
		}
		return pts
	}
	pts := make([]Vec2, m+1)
	pts[0] = segs[0].p0
	for i := 1; i < m; i++ {
		pts[i] = joinBendVertex(segs[i-1].p1, segs[i].p0)
	}
	pts[m] = segs[m-1].p1
	return pts
}

func joinBendVertex(a, b Vec2) Vec2 {
	if a == b {
		return a
	}
	return a.Add(b).Scale(0.5)
}

func simplifyPipeBendVertices(raw []Vec2, closed bool) ([]Vec2, error) {
	if closed {
		pts := slices.Clone(raw)
		for {
			if len(pts) < 3 {
				return nil, fmt.Errorf("闭合折线退化，无法自动弯管")
			}
			changed := false
			for i := 0; i < len(pts); i++ {
				prev := pts[(i-1+len(pts))%len(pts)]
				curr := pts[i]
				next := pts[(i+1)%len(pts)]
				_, _, turn, err := pipeBendTurnAngle(prev, curr, next)
				if err != nil {
					return nil, err
				}
				if math.Abs(turn) <= pipeBendCollinearTol {
					pts = append(pts[:i], pts[i+1:]...)
					changed = true
					break
				}
			}
			if !changed {
				return pts, nil
			}
		}
	}

	if len(raw) < 2 {
		return nil, fmt.Errorf("开放折线顶点数不足")
	}
	out := make([]Vec2, 0, len(raw))
	out = append(out, raw[0])
	for i := 1; i < len(raw)-1; i++ {
		_, _, turn, err := pipeBendTurnAngle(out[len(out)-1], raw[i], raw[i+1])
		if err != nil {
			return nil, err
		}
		if math.Abs(turn) <= pipeBendCollinearTol {
			continue
		}
		out = append(out, raw[i])
	}
	out = append(out, raw[len(raw)-1])
	if len(out) == 2 && out[0].Dist(out[1]) <= surfaceJoinTol {
		return nil, fmt.Errorf("管路路径退化")
	}
	return out, nil
}

func pipeBendTurnAngle(prev, curr, next Vec2) (uIn, uOut Vec2, turn float64, err error) {
	dIn := curr.Sub(prev)
	dOut := next.Sub(curr)
	lIn, lOut := dIn.Len(), dOut.Len()
	if !isFinite(lIn) || !isFinite(lOut) || lIn <= surfaceJoinTol || lOut <= surfaceJoinTol {
		return Vec2{}, Vec2{}, 0, fmt.Errorf("弯管路径包含过短或无效直段")
	}
	uIn = dIn.Scale(1 / lIn)
	uOut = dOut.Scale(1 / lOut)
	turn = math.Atan2(uIn.Cross(uOut), uIn.Dot(uOut))
	if !isFinite(turn) {
		return Vec2{}, Vec2{}, 0, fmt.Errorf("弯管路径拐角计算无效")
	}
	if math.Pi-math.Abs(turn) <= pipeBendReversalTol {
		return Vec2{}, Vec2{}, 0, fmt.Errorf("弯管路径存在 180° 回折，无法自动弯管")
	}
	return uIn, uOut, turn, nil
}

func computePipeBendCorner(prev, curr, next Vec2, bendRadius float64) (pipeBendCorner, error) {
	uIn, uOut, turn, err := pipeBendTurnAngle(prev, curr, next)
	if err != nil {
		return pipeBendCorner{}, err
	}
	absTurn := math.Abs(turn)
	if absTurn <= pipeBendCollinearTol {
		return pipeBendCorner{}, fmt.Errorf("弯管拐角退化")
	}
	trim := bendRadius * math.Tan(0.5*absTurn)
	if !isFinite(trim) || trim <= 0 {
		return pipeBendCorner{}, fmt.Errorf("弯管切点占长无效")
	}
	tIn := curr.Sub(uIn.Scale(trim))
	tOut := curr.Add(uOut.Scale(trim))
	if !isFiniteVec2(tIn) || !isFiniteVec2(tOut) || tIn.Dist(tOut) <= surfaceJoinTol {
		return pipeBendCorner{}, fmt.Errorf("弯管圆弧过短或退化")
	}
	cw := turn < 0
	var nIn, nOut Vec2
	if cw {
		nIn = uIn.Perp().Scale(-1)
		nOut = uOut.Perp().Scale(-1)
	} else {
		nIn = uIn.Perp()
		nOut = uOut.Perp()
	}
	c1 := tIn.Add(nIn.Scale(bendRadius))
	c2 := tOut.Add(nOut.Scale(bendRadius))
	center := c1.Add(c2).Scale(0.5)
	if !isFiniteVec2(center) {
		return pipeBendCorner{}, fmt.Errorf("弯管圆弧圆心无效")
	}
	return pipeBendCorner{
		tIn:    tIn,
		tOut:   tOut,
		center: center,
		trim:   trim,
		cw:     cw,
	}, nil
}

func clonePipeBendSketch(sk *Sketch, entities []*Entity) *Sketch {
	return &Sketch{
		ID:         sk.ID,
		Name:       sk.Name,
		Support:    sk.Support,
		SupportRef: sk.SupportRef.Clone(),
		Plane:      sk.Plane,
		Entities:   entities,
	}
}
