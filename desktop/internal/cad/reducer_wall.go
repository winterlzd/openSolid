package cad

import (
	"fmt"
	"math"
)

const (
	reducerWallMinSections = 2
	reducerWallMaxSections = 16
	reducerWallRelEps      = 1e-9
	reducerWallCollinear   = 1e-9
	reducerWallMinTurn     = 1e-12
)

// reducerWall 计算同轴变径圆台/圆柱直纹曲面按法向偏置后的轴向截面轮廓（X=半径，Y=轴向距离 Z）。
// 默认按外法线向外偏置总厚度 thickness；reverse 为 true 时向内偏置；midplane 为 true 时两侧各偏置一半。
// 拐角通过相邻偏置直线精确求交以保持斜面真实法向厚度，开放端沿端段法向封口，返回简单 CCW 多边形供 revolve 使用。
func reducerWall(z, radius []float64, thickness float64, reverse, midplane bool) ([]Vec2, error) {
	n := len(z)
	if n != len(radius) {
		return nil, fmt.Errorf("截面轴向位置数量（%d）与半径数量（%d）不一致", n, len(radius))
	}
	if n < reducerWallMinSections || n > reducerWallMaxSections {
		return nil, fmt.Errorf("同轴变径管截面数量需在 %d 到 %d 之间，当前为 %d", reducerWallMinSections, reducerWallMaxSections, n)
	}
	if !isFinite(thickness) || thickness <= 0 {
		return nil, fmt.Errorf("壁厚必须为有限正数，当前为 %v", thickness)
	}
	for i := 0; i < n; i++ {
		if !isFinite(z[i]) || !isFinite(radius[i]) {
			return nil, fmt.Errorf("第 %d 个截面包含非法非有限数值（Z=%v，R=%v）", i+1, z[i], radius[i])
		}
		if radius[i] <= 0 {
			return nil, fmt.Errorf("第 %d 个截面半径必须大于 0，当前为 %v", i+1, radius[i])
		}
	}

	dz0 := z[1] - z[0]
	if dz0 == 0 {
		return nil, fmt.Errorf("第 1 与第 2 个截面轴向位置重合（Z=%v）", z[0])
	}
	desc := dz0 < 0
	for i := 1; i < n; i++ {
		dz := z[i] - z[i-1]
		if dz == 0 {
			return nil, fmt.Errorf("第 %d 与第 %d 个截面轴向位置重合（Z=%v）", i, i+1, z[i])
		}
		if (dz < 0) != desc {
			return nil, fmt.Errorf("截面轴向位置在第 %d 个截面处发生折返，必须严格单调递增或递减", i+1)
		}
	}

	pts := make([]Vec2, n)
	rMax := 0.0
	for i := 0; i < n; i++ {
		src := i
		if desc {
			src = n - 1 - i
		}
		pts[i] = V2(radius[src], z[src])
		if radius[src] > rMax {
			rMax = radius[src]
		}
	}

	zBase := pts[0].Y
	zSpan := pts[n-1].Y - zBase
	geomScale := math.Max(math.Max(zSpan, rMax), thickness)
	if !isFinite(geomScale) || geomScale <= 0 {
		return nil, fmt.Errorf("截面几何尺度无效")
	}
	minDim := reducerWallRelEps * geomScale
	if thickness <= minDim {
		return nil, fmt.Errorf("壁厚相对截面尺度过小（thickness=%g，尺度=%g）", thickness, geomScale)
	}
	for i := range pts {
		pts[i].Y -= zBase
		if pts[i].X <= minDim {
			return nil, fmt.Errorf("第 %d 个截面半径相对尺度过小，接近旋转轴（R=%g）", i+1, pts[i].X)
		}
		if i > 0 && pts[i].Y-pts[i-1].Y <= minDim {
			return nil, fmt.Errorf("相邻截面轴向间距相对尺度过小（ΔZ=%g）", pts[i].Y-pts[i-1].Y)
		}
	}

	meridian := simplifyReducerMeridian(pts, minDim)
	m := len(meridian)
	if m < 2 {
		return nil, fmt.Errorf("简化后的母线有效顶点数不足")
	}

	tangents := make([]Vec2, m-1)
	normals := make([]Vec2, m-1)
	segLens := make([]float64, m-1)
	for k := 0; k < m-1; k++ {
		d := meridian[k+1].Sub(meridian[k])
		l := d.Len()
		if !isFinite(l) || l <= minDim {
			return nil, fmt.Errorf("母线第 %d 段长度退化或过短（L=%g）", k+1, l)
		}
		t := d.Scale(1 / l)
		tangents[k] = t
		normals[k] = V2(t.Y, -t.X) // 沿 +Z 上升母线向右 90° 即指向外侧 (+R)
		segLens[k] = l
	}

	var dIn, dOut float64
	switch {
	case midplane:
		dIn = -0.5 * thickness
		dOut = 0.5 * thickness
	case reverse:
		dIn = -thickness
		dOut = 0
	default:
		dIn = 0
		dOut = thickness
	}

	inner, err := offsetReducerMeridian(meridian, tangents, normals, segLens, dIn, geomScale, "内侧")
	if err != nil {
		return nil, err
	}
	outer, err := offsetReducerMeridian(meridian, tangents, normals, segLens, dOut, geomScale, "外侧")
	if err != nil {
		return nil, err
	}

	poly := make([]Vec2, 0, 2*m)
	poly = append(poly, outer...)
	for i := m - 1; i >= 0; i-- {
		poly = append(poly, inner[i])
	}

	if err := validateReducerLoop(poly, geomScale, thickness); err != nil {
		return nil, err
	}

	for i := range poly {
		poly[i].Y += zBase
		if !isFiniteVec2(poly[i]) {
			return nil, fmt.Errorf("偏置轮廓还原轴向坐标后包含非有限数值")
		}
	}
	return poly, nil
}

// simplifyReducerMeridian 合并严格共线的连续母线段，避免零转角或长直段多站导致的数值退化。
func simplifyReducerMeridian(pts []Vec2, distTol float64) []Vec2 {
	n := len(pts)
	if n <= 2 {
		return pts
	}
	out := make([]Vec2, 0, n)
	start := 0
	out = append(out, pts[0])
	for start < n-1 {
		end := start + 1
		for next := start + 2; next < n; next++ {
			if !reducerRunCollinear(pts[start:next+1], distTol) {
				break
			}
			end = next
		}
		out = append(out, pts[end])
		start = end
	}
	return out
}

func reducerRunCollinear(run []Vec2, distTol float64) bool {
	a := run[0]
	b := run[len(run)-1]
	ab := b.Sub(a)
	l := ab.Len()
	if l == 0 {
		return false
	}
	u := ab.Scale(1 / l)
	for i := 1; i < len(run)-1; i++ {
		if math.Abs(u.Cross(run[i].Sub(a))) > distTol {
			return false
		}
	}
	for i := 0; i < len(run)-1; i++ {
		seg := run[i+1].Sub(run[i])
		sl := seg.Len()
		if sl == 0 {
			return false
		}
		su := seg.Scale(1 / sl)
		if math.Abs(u.Cross(su)) > reducerWallCollinear || u.Dot(su) <= 0 {
			return false
		}
	}
	return true
}

func offsetReducerMeridian(meridian, tangents, normals []Vec2, segLens []float64, d, geomScale float64, side string) ([]Vec2, error) {
	m := len(meridian)
	out := make([]Vec2, m)
	rMinTol := reducerWallRelEps * geomScale

	if d == 0 {
		copy(out, meridian)
	} else {
		out[0] = meridian[0].Add(normals[0].Scale(d))
		for i := 1; i < m-1; i++ {
			tPrev := tangents[i-1]
			tNext := tangents[i]
			sinT := tPrev.Cross(tNext)
			cosT := tPrev.Dot(tNext)
			denom := 1 + cosT
			if !isFinite(denom) || denom <= reducerWallMinTurn {
				return nil, fmt.Errorf("第 %d 处相邻截面转角过于尖锐，无法求交%s偏置轮廓", i+1, side)
			}
			u := d * sinT / denom
			out[i] = meridian[i].Add(normals[i-1].Scale(d)).Add(tPrev.Scale(u))
		}
		out[m-1] = meridian[m-1].Add(normals[m-2].Scale(d))
	}

	for i, p := range out {
		if !isFiniteVec2(p) {
			return nil, fmt.Errorf("%s偏置轮廓第 %d 个顶点出现非有限数值", side, i+1)
		}
		if p.X <= rMinTol {
			return nil, fmt.Errorf("壁厚过大，%s偏置第 %d 个顶点接触或穿透旋转轴，请减小厚度", side, i+1)
		}
	}

	for k := 0; k < m-1; k++ {
		dv := out[k+1].Sub(out[k])
		proj := dv.Dot(tangents[k])
		minSegLen := math.Max(reducerWallRelEps*geomScale, 1e-7*segLens[k])
		if proj < -minSegLen {
			return nil, fmt.Errorf("壁厚过大导致%s偏置第 %d 段发生折返（投影长度=%.6g）", side, k+1, proj)
		}
		if proj <= minSegLen {
			return nil, fmt.Errorf("壁厚过大导致%s偏置第 %d 段发生短段塌陷（剩余长度=%.6g）", side, k+1, proj)
		}
	}

	return out, nil
}

func validateReducerLoop(poly []Vec2, geomScale, thickness float64) error {
	n := len(poly)
	if n < 4 {
		return fmt.Errorf("偏置轮廓顶点数不足：%d", n)
	}

	edgeTol := math.Min(1e-6*thickness, reducerWallRelEps*geomScale)
	areaTol := reducerWallRelEps * geomScale * thickness
	if area := SignedArea(poly); !isFinite(area) || area <= areaTol {
		return fmt.Errorf("偏置轮廓有向面积无效或非逆时针闭合（面积=%.6g）", area)
	}

	dirs := make([]Vec2, n)
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		d := poly[j].Sub(poly[i])
		l := d.Len()
		if !isFinite(l) || l <= edgeTol {
			return fmt.Errorf("偏置轮廓第 %d 条边退化或过短（长度=%.6g）", i+1, l)
		}
		dirs[i] = d.Scale(1 / l)
	}

	for i := 0; i < n; i++ {
		u := dirs[i]
		v := dirs[(i+1)%n]
		if u.Dot(v) < 0 && math.Abs(u.Cross(v)) <= 1e-6 {
			return fmt.Errorf("偏置轮廓在第 %d 个顶点处发生邻接边折返重叠", (i+1)%n+1)
		}
	}

	touchEpsSq := edgeTol * edgeTol
	for i := 0; i < n; i++ {
		a0, a1 := poly[i], poly[(i+1)%n]
		for j := i + 2; j < n; j++ {
			if i == 0 && j == n-1 {
				continue
			}
			b0, b1 := poly[j], poly[(j+1)%n]
			if ruledSegSegDistSq(a0, a1, b0, b1) <= touchEpsSq {
				return fmt.Errorf("偏置轮廓存在自交或非邻接边接触（边 %d 与边 %d）", i+1, j+1)
			}
		}
	}

	return nil
}
