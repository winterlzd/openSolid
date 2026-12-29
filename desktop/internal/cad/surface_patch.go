package cad

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

// Build a common span partition before tessellating. A circular span
// never exceeds a quadrant, so every rational weight stays positive.
func patchBreaks(sections ...surfaceSection) []float64 {
	var ts []float64
	for _, s := range sections {
		for i, e := range s.segs {
			start, end := s.knots[i], s.knots[i+1]
			n := max(1, int(math.Ceil(math.Abs(e.sweep)*2/math.Pi-1e-12)))
			for j := range n {
				ts = append(ts, start+(end-start)*float64(j)/float64(n))
			}
		}
	}
	ts = append(ts, 1)
	slices.Sort(ts)
	return slices.CompactFunc(ts, func(a, b float64) bool { return math.Abs(a-b) < 1e-12 })
}

func spanSweep(s surfaceSection, lo, hi float64) float64 {
	i := s.segment((lo + hi) / 2)
	return math.Abs(s.segs[i].sweep) * (hi - lo) / (s.knots[i+1] - s.knots[i])
}

// Equal angle spans use the same rational change of parameter on both
// profiles. Uniform arc samples still lie exactly on that blend and can
// share vertices with an adjacent circular fill. For different sweeps the
// correspondence itself changes, so do not reinterpret legacy histories.
func equalSweeps(a, b surfaceSection, ts []float64) bool {
	for i := 1; i < len(ts); i++ {
		if math.Abs(spanSweep(a, ts[i-1], ts[i])-spanSweep(b, ts[i-1], ts[i])) > 1e-12 {
			return false
		}
	}
	return true
}

func (s *surfaceSection) arcParameter(i int, u float64) float64 {
	lo, hi := s.knots[i], s.knots[i+1]
	if len(s.rational) == 0 {
		return (u - lo) / (hi - lo)
	}
	j := min(len(s.rational)-1, sort.SearchFloat64s(s.rational, u))
	if j == 0 {
		return 0
	}
	a, b := s.rational[j-1], s.rational[j]
	k := (u - a) / (b - a)
	angle := s.segs[i].sweep
	half := angle * .5 * (b - a) / (hi - lo)
	return (a-lo)/(hi-lo) + 2*math.Atan2(k*math.Sin(half), 1-k+k*math.Cos(half))/angle
}

// Restrict one native curve to this span. No polyline, chord fit or
// render buffers participate in the exact representation.
func spanPoles(s surfaceSection, lo, hi float64) []surfacePole {
	i := s.segment((lo + hi) / 2)
	e := s.segs[i]
	start, length := s.knots[i], s.knots[i+1]-s.knots[i]
	t0, t1 := max(0., (lo-start)/length), min(1., (hi-start)/length)
	pole := func(v Vec2) surfacePole { return surfacePole{s.plane.ToWorld(v), 1} }
	switch e.kind {
	case exactEllipse:
		w := math.Cos(.5 * e.sweep * (t1 - t0))
		mid := e.ellipseLocal(e.p0).Angle() + e.sweep*(t0+t1)*.5
		q := e.ellipsePoint(mid, w)
		return []surfacePole{{s.point(lo), 1}, {s.plane.ToWorld(q), w}, {s.point(hi), 1}}
	case 1:
		w := math.Cos(.5 * e.sweep * (t1 - t0))
		mid := e.startAngle() + e.sweep*(t0+t1)*.5
		q := e.center.Add(V2(math.Cos(mid), math.Sin(mid)).Scale(e.radius / w))
		return []surfacePole{{s.point(lo), 1}, {s.plane.ToWorld(q), w}, {s.point(hi), 1}}
	case 2:
		q := e.cubicBezier()
		if t1 < 1 {
			q, _ = bezierSplit(q, t1)
		}
		if t0 > 0 {
			_, q = bezierSplit(q, t0/t1)
		}
		return []surfacePole{pole(q.P0), pole(q.P1), pole(q.P2), pole(q.P3)}
	default:
		return []surfacePole{{s.point(lo), 1}, {s.point(hi), 1}}
	}
}

type pairedPole struct {
	a, b Vec3
	w, t float64
}

func choose(n, k int) float64 {
	x := 1.
	for i := 1; i <= k; i++ {
		x *= float64(n+1-i) / float64(i)
	}
	return x
}

func unitWeights(p []surfacePole) bool {
	for _, c := range p {
		if c.w != 1 {
			return false
		}
	}
	return true
}
func elevatePolynomial(p []surfacePole, count int) []surfacePole {
	for len(p) < count {
		a := make([]surfacePole, len(p)+1)
		a[0], a[len(p)] = p[0], p[len(p)-1]
		for i := 1; i < len(p); i++ {
			a[i] = surfacePole{surfaceBlend(p[i].p, p[i-1].p, float64(i)/float64(len(p))), 1}
		}
		p = a
	}
	return p
}

// Express both curves over one positive Bernstein denominator. If their
// weights differ, multiply the first numerator by the second denominator
// and vice versa. The product B_i^m B_j^n has just one term of degree m+n.
func commonPoles(a, b []surfacePole) []pairedPole {
	if unitWeights(a) && unitWeights(b) {
		n := max(len(a), len(b))
		a, b = elevatePolynomial(a, n), elevatePolynomial(b, n)
	}
	same := len(a) == len(b)
	if same {
		for i := range a {
			if a[i].w != b[i].w {
				same = false
				break
			}
		}
	}
	if same {
		p := make([]pairedPole, len(a))
		for i := range a {
			p[i] = pairedPole{a: a[i].p, b: b[i].p, w: a[i].w}
		}
		return p
	}
	m, n := len(a)-1, len(b)-1
	out := make([]pairedPole, m+n+1)
	for i, x := range a {
		for j, y := range b {
			w := x.w * y.w * choose(m, i) * choose(n, j) / choose(m+n, i+j)
			q := &out[i+j]
			q.a = q.a.Add(x.p.Scale(w))
			q.b = q.b.Add(y.p.Scale(w))
			q.w += w
		}
	}
	for i := range out {
		p := &out[i]
		p.a, p.b = p.a.Scale(1/p.w), p.b.Scale(1/p.w)
	}
	return out
}

// Coons interpolation needs the global linear parameter as well as the
// two curves. For a nonconstant denominator W, elevate by one to carry
// the polynomial t W exactly, instead of treating pole indices as t.
func coonsPoles(a, b surfaceSection, lo, hi float64) []pairedPole {
	pair := commonPoles(spanPoles(a, lo, hi), spanPoles(b, lo, hi))
	if !slices.ContainsFunc(pair, func(p pairedPole) bool { return p.w != 1 }) {
		for i := range pair {
			pair[i].t = lo + (hi-lo)*float64(i)/float64(len(pair)-1)
		}
		return pair
	}
	n := len(pair)
	out := make([]pairedPole, n+1)
	for i := range out {
		l, r := pair[max(0, i-1)], pair[min(n-1, i)]
		x := float64(i) / float64(n)
		w := x*l.w + (1-x)*r.w
		k := x * l.w / w
		out[i] = pairedPole{surfaceBlend(r.a, l.a, k), surfaceBlend(r.b, l.b, k), w, lo + (hi-lo)*k}
	}
	return out
}

func bezierPatch(nu, nv int) splinePatch {
	axis := func(n int) splineAxis { return splineAxis{n - 1, n, uniformKnots(n-1, n)} }
	return splinePatch{axis(nu), axis(nv), make([]surfacePole, 0, nu*nv)}
}

func (s *surfaceLoft) blendPatches(f *Feature) ([]splinePatch, error) {
	if s.approx || len(s.sections) != 2 {
		return nil, fmt.Errorf("精确混接需要两个可解析的截面")
	}
	a, b := s.sections[0], s.sections[1]
	ts := patchBreaks(a, b)
	if len(ts) > 257 || !f.RationalPatch && !f.controlledLoft() && !equalSweeps(a, b, ts) {
		return nil, fmt.Errorf("精确混接最多 256 片，旧版截面的圆弧参数必须一致")
	}
	n := a.plane.Normal()
	axis := n.Scale(b.plane.Origin.Sub(a.plane.Origin).Dot(n))
	law := f.blendLaw()
	degree := law.degree
	patches := make([]splinePatch, 0, len(ts)-1)
	for i := 1; i < len(ts); i++ {
		lo, hi := ts[i-1], ts[i]
		poles := commonPoles(spanPoles(a, lo, hi), spanPoles(b, lo, hi))
		p := bezierPatch(len(poles), degree+1)
		for j := 0; j <= degree; j++ {
			second, weight := law.row(j)
			v := float64(j) / float64(degree)
			for _, q := range poles {
				start, end := axis, axis
				if f.controlledLoft() {
					start, end = endDirections(q.a, q.b, n, b.plane.Normal())
				}
				x := q.a.Add(start.Scale(v))
				if second {
					x = q.b.Add(end.Scale(v - 1))
				}
				p.poles = append(p.poles, surfacePole{x, q.w * weight})
			}
		}
		patches = append(patches, p)
	}
	return patches, nil
}

func coonsPoint(a, b, c, d, bottom, top, left, right Vec3, x, y float64) Vec3 {
	return surfaceBlend(bottom, top, y).Add(surfaceBlend(left.Sub(surfaceBlend(a, d, y)), right.Sub(surfaceBlend(b, c, y)), x))
}

// A legacy Coons patch uses uniform angle along an arc. In general
// replacing that angle by a rational parameter changes the surface. One
// exception is a rectangle with one outward, minor circular side. Rulings
// join the opposite straight side to the arc. The projection of each side
// on the chord increases strictly, and every point on the arc is at least
// the rectangle width from the straight side. Thus the ruling Jacobian is
// positive at both ends and, being linear along each ruling, throughout.
// Both parameterizations cover exactly the same bounded planar region.
func planarArcBoundary(s [4]surfaceSection) bool {
	arc := -1
	for i, side := range s {
		if len(side.segs) != 1 || side.approx {
			return false
		}
		e := side.segs[0]
		switch e.kind {
		case 0:
		case 1:
			if arc >= 0 || !(math.Abs(e.sweep) > 1e-8 && math.Abs(e.sweep) < math.Pi-1e-7) {
				return false
			}
			arc = i
		default:
			return false
		}
	}
	if arc < 0 {
		return false
	}
	const eps = 1e-9 // millimetres
	// orientPatch puts opposite sides in the same direction. Require
	// joined corners without relying on the looser sewing tolerance.
	for i := range 2 {
		v := float64(i)
		row := s[i*2]
		if row.point(0).Dist(s[3].point(v)) > eps || row.point(1).Dist(s[1].point(v)) > eps {
			return false
		}
	}
	curve, line := s[arc], s[(arc+2)%4]
	a, b := curve.point(0), curve.point(1)
	e := curve.segs[0]
	// The arc is circular in sketch space. Reject distorted bases and
	// endpoints that would only meet within the display tolerance.
	x, y := curve.plane.XDir, curve.plane.YDir
	if !(e.radius > 0 && math.Abs(x.Len()-1)*e.radius <= eps && math.Abs(y.Len()-1)*e.radius <= eps &&
		math.Abs(x.Dot(y))*e.radius <= eps && math.Abs(e.p0.Dist(e.center)-e.radius) <= eps &&
		math.Abs(e.p1.Dist(e.center)-e.radius) <= eps) {
		return false
	}
	chord := b.Sub(a)
	out := a.Sub(line.point(0))
	if chord.Len() < 1e-5 || out.Len() < 1e-5 ||
		b.Sub(line.point(1)).Dist(out) > eps ||
		math.Abs(out.Dot(curve.plane.Normal())) > eps ||
		math.Abs(out.Dot(chord.Unit())) > eps {
		return false
	}
	return curve.point(.5).Sub(a.Add(b).Scale(.5)).Dot(out.Unit()) > eps
}

func coonsPatches(s [4]surfaceSection, rational bool) ([]splinePatch, error) {
	allowCurves := rational || planarArcBoundary(s)
	for _, side := range s {
		if side.approx || !allowCurves && slices.ContainsFunc(side.segs, func(e exactSeg) bool { return e.kind != 0 }) {
			return nil, fmt.Errorf("精确边界曲面需要可解析的边界，旧版支持直线链和单边向外凸出的平面圆弧矩形")
		}
	}
	u, v := patchBreaks(s[0], s[2]), patchBreaks(s[3], s[1])
	if (len(u)-1)*(len(v)-1) > 256 {
		return nil, fmt.Errorf("边界曲面超过 256 片，请拆分曲面")
	}
	a, b, c, d := s[0].point(0), s[0].point(1), s[2].point(1), s[2].point(0)
	var patches []splinePatch
	for j := 1; j < len(v); j++ {
		ys := coonsPoles(s[3], s[1], v[j-1], v[j])
		for i := 1; i < len(u); i++ {
			xs := coonsPoles(s[0], s[2], u[i-1], u[i])
			p := bezierPatch(len(xs), len(ys))
			for _, y := range ys {
				for _, x := range xs {
					point := coonsPoint(a, b, c, d, x.a, x.b, y.a, y.b, x.t, y.t)
					p.poles = append(p.poles, surfacePole{point, x.w * y.w})
				}
			}
			patches = append(patches, p)
		}
	}
	return patches, nil
}

func (d *Document) surfacePatches(f *Feature) ([]splinePatch, error) {
	switch f.Kind {
	case FeatSurfaceExtend, FeatSurfaceUntrim, FeatSurfaceOffset:
		def, e := d.changedSheet(f.ID)
		if e != nil {
			return nil, e
		}
		if def.spline == nil || def.offset != 0 {
			return nil, fmt.Errorf("该曲面没有可用的精确 B 样条控制网")
		}
		return []splinePatch{*def.spline}, nil
	case FeatSurfaceExtrude, FeatSurfaceLoft, FeatLoft, FeatBoundary:
		if !f.naturalLoft() && !f.controlledLoft() && !f.Ruled && !f.IsOpenSurface() {
			return nil, fmt.Errorf("请选择解析放样或拉伸曲面")
		}
		if len(f.LoftContours) > 0 {
			lofts, err := d.hollowLofts(f)
			if err != nil {
				return nil, err
			}
			var patches []splinePatch
			for _, l := range lofts {
				ps, err := l.queryPatches()
				if err != nil {
					return nil, err
				}
				patches = append(patches, ps...)
			}
			return patches, nil
		}
		loft, err := d.surfaceSections(f)
		if err != nil {
			return nil, err
		}
		return loft.queryPatches()
	case FeatSurfaceNurbs:
		return f.Net.patches()
	case FeatSurfaceBoundary:
		if f.Network != nil {
			return d.networkPatches(f)
		}
		sides, err := d.coonsSides(f)
		if err != nil {
			return nil, err
		}
		return coonsPatches(sides, f.RationalPatch)
	case FeatSurfaceBlend:
		if f.surfaceBridge() {
			b, err := d.buildBridge(f)
			if err != nil {
				return nil, err
			}
			return b.patches, nil
		}
		s, err := d.surfaceSections(f)
		if err != nil {
			return nil, err
		}
		return s.blendPatches(f)
	}
	return nil, fmt.Errorf("请选择 NURBS、混接、边界曲面或自然三次放样")
}

// EvaluateSurface returns derivatives in the local normalized coordinates
// of the requested zero-based patch, with U varying fastest inside a strip.
func (d *Document) EvaluateSurface(id string, index int, u, v float64) (SurfaceEvaluation, int, error) {
	f := d.Feature(id)
	if f == nil || f.Suppressed || f.Error != "" {
		return SurfaceEvaluation{}, 0, fmt.Errorf("曲面不存在或未成功重建")
	}
	if n := f.Net; f.Kind == FeatSurfaceNurbs && n != nil && n.TrimChains != nil && len(n.Points) > 0 && len(n.Points[0]) > 64 {
		count, err := n.trimPatchCount()
		if err != nil {
			return SurfaceEvaluation{}, 0, err
		}
		if index < 0 || index >= count {
			return SurfaceEvaluation{}, count, fmt.Errorf("曲面片编号须为 0 到 %d", count-1)
		}
		p, err := n.trimPatch(index)
		if err != nil {
			return SurfaceEvaluation{}, count, err
		}
		q, err := p.at(u, v)
		return q, count, err
	}
	if f.Kind.changesSheet() {
		def, err := d.changedSheet(f.ID)
		if err != nil {
			return SurfaceEvaluation{}, 0, err
		}
		if def.extruded != nil {
			ps, err := def.extruded.queryPatches()
			if err != nil {
				return SurfaceEvaluation{}, 0, err
			}
			if index < 0 || index >= len(ps) {
				return SurfaceEvaluation{}, len(ps), fmt.Errorf("曲面片编号须为 0 到 %d", len(ps)-1)
			}
			q, err := ps[index].at(u, v)
			return q, len(ps), err
		}
		if index != 0 {
			return SurfaceEvaluation{}, 1, fmt.Errorf("单片曲面编号为 0")
		}
		q, e := def.at(u, v)
		return q, 1, e
	}
	patches, err := d.surfacePatches(f)
	if err != nil {
		return SurfaceEvaluation{}, 0, err
	}
	if index < 0 || index >= len(patches) {
		return SurfaceEvaluation{}, len(patches), fmt.Errorf("曲面片编号须为 0 到 %d", len(patches)-1)
	}
	q, err := patches[index].at(u, v)
	return q, len(patches), err
}
