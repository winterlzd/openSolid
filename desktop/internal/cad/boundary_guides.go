package cad

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

// A rail is a chain of polynomial Bézier spans in world coordinates. The
// first and last points are interpolated, including at profile stations.
type boundarySpan [4]Vec3
type boundaryRail struct {
	column int
	spans  []boundarySpan
	stops  []int
}

func straightRail(a, b Vec3) boundarySpan {
	return boundarySpan{a, surfaceBlend(a, b, 1./3), surfaceBlend(a, b, 2./3), b}
}

// Convert the interpolating, centripetal 3D sketch spline analytically.
// The same reflected endpoints are used in SampleSpline3D.
func splineRail(pts []Vec3) ([]boundarySpan, error) {
	if len(pts) < 2 || len(pts) > 257 {
		return nil, fmt.Errorf("空间引导样条需要 2 到 257 个拟合点")
	}
	for i, p := range pts {
		if !isFiniteVec3(p) || i > 0 && p.Dist(pts[i-1]) <= 1e-7 {
			return nil, fmt.Errorf("引导线包含无效或重合的点")
		}
	}
	out := make([]boundarySpan, len(pts)-1)
	for i := range out {
		p, q := pts[i], pts[i+1]
		before, after := p.Scale(2).Sub(q), q.Scale(2).Sub(p)
		if i > 0 {
			before = pts[i-1]
		}
		if i+2 < len(pts) {
			after = pts[i+2]
		}
		a, b, c := math.Sqrt(p.Dist(before)), math.Sqrt(p.Dist(q)), math.Sqrt(q.Dist(after))
		chord := q.Sub(p).Scale(1 / b)
		d0 := p.Sub(before).Scale(1 / a).Sub(q.Sub(before).Scale(1 / (a + b))).Add(chord)
		d1 := chord.Sub(after.Sub(p).Scale(1 / (b + c))).Add(after.Sub(q).Scale(1 / c))
		out[i] = boundarySpan{p, p.Add(d0.Scale(b / 3)), q.Sub(d1.Scale(b / 3)), q}
	}
	return out, nil
}

func (d *Document) boundarySpans(id string) ([]boundarySpan, error) {
	var spans []boundarySpan
	if sk := d.Sketch3D(id); sk != nil {
		var spline *Entity3D
		lines := 0
		for _, e := range sk.Entities {
			if e == nil || e.Construction || e.Kind == Entity3DPoint || e.Kind == Entity3DCenterline {
				continue
			}
			switch e.Kind {
			case Entity3DLine:
				lines++
			case Entity3DSpline:
				if e.Closed || spline != nil {
					return nil, fmt.Errorf("每条空间引导线只支持一条开放样条")
				}
				spline = e
			default:
				return nil, fmt.Errorf("空间引导线需要直线链或一条开放样条")
			}
		}
		if spline != nil {
			if lines != 0 {
				return nil, fmt.Errorf("请将空间直线和样条分开定义")
			}
			return splineRail(spline.Pts)
		}
		pts, err := sk.PathPolyline3D()
		if err != nil {
			return nil, err
		}
		for i := 1; i < len(pts); i++ {
			spans = append(spans, straightRail(pts[i-1], pts[i]))
		}
	} else {
		sec, err := makePatchSection(d.Sketch(id), true)
		if err != nil {
			return nil, err
		}
		if sec.closed || sec.approx {
			return nil, fmt.Errorf("引导线需要开放解析曲线")
		}
		world := sec.plane.ToWorld
		for _, e := range sec.segs {
			switch e.kind {
			case 0:
				spans = append(spans, straightRail(world(e.p0), world(e.p1)))
			case 2:
				spans = append(spans, boundarySpan{world(e.p0), world(e.ctrl1), world(e.ctrl2), world(e.p1)})
			default:
				return nil, fmt.Errorf("精确引导线支持直线和三次样条")
			}
		}
	}
	if len(spans) == 0 || len(spans) > 256 {
		return nil, fmt.Errorf("引导线需要 1 到 256 段")
	}
	return spans, nil
}

func (s *surfaceLoft) matchBoundaryRail(spans []boundarySpan) (boundaryRail, error) {
	axis := s.sections[0].plane.Normal().Scale(s.interpolation.direction)
	if spans[len(spans)-1][3].Sub(spans[0][0]).Dot(axis) < 0 {
		slices.Reverse(spans)
		for i, v := range spans {
			spans[i] = boundarySpan{v[3], v[2], v[1], v[0]}
		}
	}
	rail := boundaryRail{column: -1, spans: spans, stops: []int{0}}
	for i, t := range s.breaks[:len(s.breaks)-1] {
		if s.sections[0].point(t).Dist(spans[0][0]) <= surfaceJoinTol {
			if rail.column != -1 {
				return rail, fmt.Errorf("引导线起点与多个角点重合")
			}
			rail.column = i
		}
	}
	if rail.column < 0 {
		return rail, fmt.Errorf("引导线起点必须重合于首截面的分段点")
	}
	cursor := 0
	for j := 1; j < len(s.sections); j++ {
		p := s.sections[j].point(s.breaks[rail.column])
		for cursor < len(spans) && spans[cursor][3].Dist(p) > surfaceJoinTol {
			cursor++
		}
		if cursor == len(spans) {
			return rail, fmt.Errorf("引导线在第 %d 个截面缺少匹配的拟合点", j+1)
		}
		cursor++
		rail.stops = append(rail.stops, cursor)
	}
	if cursor != len(spans) {
		return rail, fmt.Errorf("引导线越过末截面")
	}
	return rail, nil
}

// Restrict a cubic to [a,b] using the endpoint derivatives. This is exact
// polynomial subdivision and never samples the guide into straight chords.
func (p boundarySpan) portion(a, b float64) boundarySpan {
	if a == 0 && b == 1 {
		return p
	}
	end := func(t float64) (Vec3, Vec3) {
		l, m, r := surfaceBlend(p[0], p[1], t), surfaceBlend(p[1], p[2], t), surfaceBlend(p[2], p[3], t)
		left, right := surfaceBlend(l, m, t), surfaceBlend(m, r, t)
		return surfaceBlend(left, right, t), right.Sub(left).Scale(b - a)
	}
	x, u := end(a)
	y, v := end(b)
	return boundarySpan{x, x.Add(u), y.Sub(v), y}
}

func (r boundaryRail) interval(i int, a, b float64) boundarySpan {
	n := r.stops[i+1] - r.stops[i]
	k := int((a + b) * .5 * float64(n))
	return r.spans[r.stops[i]+k].portion(math.Max(0, a*float64(n)-float64(k)), math.Min(1, b*float64(n)-float64(k)))
}

func poleCurve(p splinePatch, k int) boundarySpan {
	var v boundarySpan
	for j := range v {
		v[j] = p.poles[j*p.u.count+k].p
	}
	return v
}

// Split the natural interpolant at all rail knots. For each shared column
// the displacement between the rail and the natural skin vanishes at each
// profile. Blend displacements across the remaining U poles. Coincident
// patch boundaries share end poles, so adjacent strips have no seam gap.
func (d *Document) guideBoundary(s *surfaceLoft, ids []string) error {
	if !s.closed || len(ids) > 32 {
		return fmt.Errorf("精确边界实体需要闭合截面和至多 32 条引导线")
	}
	data := s.interpolation
	cols := len(s.breaks) - 1
	rails := make([]boundaryRail, len(ids))
	used := make(map[int]bool)
	for i, id := range ids {
		spans, err := d.boundarySpans(id)
		if err != nil {
			return fmt.Errorf("引导线 %d：%w", i+1, err)
		}
		r, err := s.matchBoundaryRail(spans)
		if err != nil {
			return fmt.Errorf("引导线 %d：%w", i+1, err)
		}
		if used[r.column] {
			return fmt.Errorf("引导线 %d 重复控制同一截面分段点", i+1)
		}
		rails[i], used[r.column] = r, true
	}
	axis := s.sections[0].plane.Normal().Scale(data.direction)
	var patches []splinePatch
	for i := 0; i+1 < len(s.sections); i++ {
		divisions := []float64{0, 1}
		for _, r := range rails {
			n := r.stops[i+1] - r.stops[i]
			for k := 1; k < n; k++ {
				divisions = append(divisions, float64(k)/float64(n))
			}
		}
		sort.Float64s(divisions)
		divisions = slices.Compact(divisions)
		if len(patches)+(len(divisions)-1)*cols > 256 {
			return fmt.Errorf("引导线细分后超过 256 个曲面片")
		}
		for k := 1; k < len(divisions); k++ {
			a, b := divisions[k-1], divisions[k]
			delta := make([]boundarySpan, cols)
			for _, r := range rails {
				guide := r.interval(i, a, b)
				ref := poleCurve(data.patches[i*cols+r.column], 0).portion(a, b)
				for j, p := range guide {
					if (j == 0 && a == 0) || (j == 3 && b == 1) {
						continue
					} // preserve original profile poles exactly
					delta[r.column][j] = p.Sub(ref[j])
				}
			}
			for col := range cols {
				original := data.patches[i*cols+col]
				nu := original.u.count
				p := bezierPatch(nu, 4)
				p.poles = slices.Clone(original.poles)
				for u := range nu {
					base := poleCurve(original, u).portion(a, b)
					for j, x := range base {
						q := x.Add(surfaceBlend(delta[col][j], delta[(col+1)%cols][j], float64(u)/float64(nu-1)))
						if !isFiniteVec3(q) || q.Len() > 1e7 || j > 0 && q.Sub(p.poles[(j-1)*nu+u].p).Dot(axis) <= 1e-9 {
							return fmt.Errorf("第 %d 个区间的引导线使侧壁折返或退化", i+1)
						}
						p.poles[j*nu+u].p = q
					}
				}
				if !regularLoftSpan(p) {
					return fmt.Errorf("引导线使第 %d 个区间的边界曲面出现奇点", i+1)
				}
				patches = append(patches, p)
			}
		}
	}
	for i := range s.sections {
		s.sections[i].rational = s.breaks
	}
	data.patches = patches
	data.guided = true
	return nil
}

// U weights are shared across all four V control rows.
func (p splinePatch) railAt(u float64) boundarySpan {
	_, basis := p.u.basis(u)
	var result boundarySpan
	weight := 0.
	for i := range p.u.count {
		w := basis[i].value * p.poles[i].w
		weight += w
		for j := range result {
			result[j] = result[j].Add(p.poles[j*p.u.count+i].p.Scale(w))
		}
	}
	for j := range result {
		result[j] = result[j].Scale(1 / weight)
	}
	return result
}
