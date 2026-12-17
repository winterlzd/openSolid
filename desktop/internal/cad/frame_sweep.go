package cad

import (
	"fmt"
	"math"
)

// A path is a sequence of rigid screw motions. Transport a section in
// its normal plane and vary its scale and extra spin by true arc length.
// Each section span stays a line, rational quadratic or cubic in OCCT.
const (
	frameSweepOp = 12
	frameDegree  = 11
)

type sectionSpan struct {
	poles  []Vec2
	weight float64 // middle pole on a quadratic
}

type sweepFrame struct{ origin, u, v Vec3 }

type frameMove struct {
	start               sweepFrame
	center, axis, shift Vec3
	turn, spin, length  float64
	scale, deltaScale   float64
	spans               int
}

type frameSweep struct {
	rings  [][]sectionSpan
	area   float64
	moment Vec2
	moves  []frameMove
	prefix string
}

func (d *Document) useFrameSweep(f *Feature) bool {
	if f.PathCurveID != "" || f.TwistDeg != 0 || f.EndScale != 0 && f.EndScale != 1 {
		return true
	}
	if profile := d.Sketch(f.SketchID); profile != nil {
		for _, e := range profile.Entities {
			if e != nil && !e.Construction && (e.Kind == EntitySpline || e.Kind == EntityEllipse) {
				return true
			}
		}
	}
	return false
}

// Split at most every quarter turn so all rational weights stay positive.
func conicSpans(center, x, y Vec2, start, angle float64) []sectionSpan {
	n := max(1, int(math.Ceil(math.Abs(angle)/(math.Pi/2))))
	step := angle / float64(n)
	w := math.Cos(step / 2)
	point := func(a, weight float64) Vec2 {
		s, c := math.Sincos(a)
		return center.Add(x.Scale(c / weight)).Add(y.Scale(s / weight))
	}
	out := make([]sectionSpan, n)
	for i := range out {
		a := start + step*float64(i)
		out[i] = sectionSpan{[]Vec2{point(a, 1), point(a+step/2, w), point(a+step, 1)}, w}
	}
	return out
}

func (s *frameSweep) section(sk *Sketch) (float64, error) {
	var rings [][]exactSeg
	if _, err := collectExactProfile(sk, nil, &rings); err != nil {
		return 0, err
	}
	if len(rings) == 0 {
		// The profile validator treats a standalone ellipse separately.
		for _, e := range sk.Entities {
			if e == nil || e.Construction || e.Kind != EntityEllipse {
				continue
			}
			s.area = math.Pi * e.Rx * e.Ry
			s.moment = e.Pts[0].Scale(s.area)
			x, y := V2(e.Rx, 0).Rotate(e.Rotation), V2(0, e.Ry).Rotate(e.Rotation)
			s.rings = [][]sectionSpan{conicSpans(e.Pts[0], x, y, 0, 2*math.Pi)}
			return e.Pts[0].Len() + math.Max(e.Rx, e.Ry), nil
		}
		return 0, fmt.Errorf("缺少扫描轮廓")
	}
	if len(rings) > 257 {
		return 0, fmt.Errorf("精确扫描最多支持 256 个内孔")
	}
	reach := profileReach(rings[0])
	for _, edges := range rings {
		area, moment := ringMoments(edges)
		s.area += area
		s.moment = s.moment.Add(moment)
		var ring []sectionSpan
		for _, e := range edges {
			switch e.kind {
			case 0:
				ring = append(ring, sectionSpan{[]Vec2{e.p0, e.p1}, 1})
			case 1:
				ring = append(ring, conicSpans(e.center, V2(e.radius, 0), V2(0, e.radius), e.startAngle(), e.sweep)...)
			case 2:
				reach = math.Max(reach, math.Max(e.ctrl1.Len(), e.ctrl2.Len()))
				ring = append(ring, sectionSpan{[]Vec2{e.p0, e.ctrl1, e.ctrl2, e.p1}, 1})
			}
		}
		s.rings = append(s.rings, ring)
	}
	return reach, nil
}

func (s *frameSweep) followSpine(path *profileSpine) {
	p := path.start
	for _, motion := range path.moves {
		m := frameMove{turn: motion.angle, axis: motion.axis}
		if m.turn == 0 {
			m.shift = motion.deltaOrCenter
			m.length = m.shift.Len()
			p = p.Add(m.shift)
		} else {
			m.center = motion.deltaOrCenter
			radial := p.Sub(m.center)
			m.length = math.Abs(m.turn) * m.axis.Cross(radial).Len()
			p = m.center.Add(rotateVec(radial, m.axis, m.turn))
		}
		s.moves = append(s.moves, m)
	}
}

func (d *Document) frameSweep(f *Feature) (*frameSweep, error) {
	profile, err := d.sweepSection(f)
	if err != nil {
		return nil, err
	}
	end := f.EndScale
	if end == 0 {
		end = 1
	}
	if !isFinite(end) || end < .01 || end > 100 || !isFinite(f.TwistDeg) || math.Abs(f.TwistDeg) > 3600 {
		return nil, fmt.Errorf("精确扫描末端比例需在 0.01 至 100 内，扭转角限 ±3600°")
	}
	s := &frameSweep{prefix: "sw"}
	reach, err := s.section(profile)
	if err != nil {
		return nil, err
	}
	reach *= math.Max(1, end)
	var start, tangent Vec3
	pathID := f.PathCurveID
	if pathID == "" {
		pathID = f.PathSketchID
	}
	if c := d.Curve3DByID(pathID); c != nil {
		if c.Kind != CurveHelix || f.BendRadius != 0 {
			return nil, fmt.Errorf("精确参考曲线扫描仅支持圆柱螺旋线，无需弯曲半径")
		}
		h, err := d.referenceHelix(c)
		if err != nil {
			return nil, err
		}
		if h.deltaRadius != 0 || h.height == 0 || h.radius <= reach+pipeClearanceTol(reach) {
			return nil, fmt.Errorf("精确螺旋扫描需要圆柱路径，半径必须大于截面包络 %.6g mm", reach)
		}
		// Any two centres closer than the tube diameter must be
		// within 2 asin(reach/radius) of an integer revolution. Rule
		// out the first and every subsequent nonlocal approach.
		fraction := 1 - math.Asin(reach/h.radius)/math.Pi
		if h.revolutions >= fraction && math.Abs(h.height)*fraction/h.revolutions <= 2*reach+pipeClearanceTol(reach) {
			return nil, fmt.Errorf("螺距不足，净距校验需要大于 %.6g mm", 2*reach/fraction)
		}
		start, tangent = h.at(0)
		s.moves = []frameMove{{center: h.origin, axis: h.axis, turn: h.sweep, shift: h.axis.Scale(h.height), length: h.length(1)}}
		s.prefix = "sw3d"
	} else {
		path, err := d.traceSweep(f, reach)
		if err != nil {
			return nil, err
		}
		if path.closed {
			return nil, fmt.Errorf("扭转、变截面、椭圆或样条精确扫描需要开放路径")
		}
		start, tangent = path.start, path.tangent
		s.followSpine(path)
	}
	frame, err := sweepStartFrame(profile.Plane, tangent)
	if err != nil {
		return nil, err
	}
	current := sweepFrame{start, frame[0], frame[1]}
	total := 0.
	for _, m := range s.moves {
		total += m.length
	}
	if total < 1e-6 || !isFinite(total) {
		return nil, fmt.Errorf("扫描路径长度无效")
	}
	nEdges, nSpans := 0, 0
	for _, r := range s.rings {
		nEdges += len(r)
	}
	scale := 1.
	for i := range s.moves {
		m := &s.moves[i]
		m.start = current
		frac := m.length / total
		m.scale, m.deltaScale = scale, (end-1)*frac
		scale += m.deltaScale
		// Remove the screw's own spin about the tangent (Bishop frame).
		m.spin = f.TwistDeg*(math.Pi/180)*frac - m.turn*m.axis.Dot(current.u.Cross(current.v))
		m.spans = max(1, int(math.Ceil((math.Abs(m.turn)+math.Abs(m.spin))/(math.Pi/3))))
		nSpans += m.spans
		current = m.at(1)
	}
	if nEdges == 0 || nEdges*len(s.moves) > 4096 || nSpans > 2048 || nSpans*nEdges > 16384 {
		return nil, fmt.Errorf("扫描超过 4096 个侧面或 16384 个曲面片，请简化路径或截面")
	}
	return s, nil
}

func (m *frameMove) at(t float64) sweepFrame {
	s, c := math.Sincos(t * m.spin)
	turn := func(v Vec3) Vec3 { return rotateVec(v, m.axis, t*m.turn) }
	return sweepFrame{
		m.center.Add(turn(m.start.origin.Sub(m.center))).Add(m.shift.Scale(t)),
		turn(m.start.u.Scale(c).Add(m.start.v.Scale(s))),
		turn(m.start.v.Scale(c).Sub(m.start.u.Scale(s))),
	}
}

// Interpolate values and the first five derivatives at both ends. The
// fastest angular frequency advances by at most pi/3 per interval. The
// degree-11 Hermite remainder for a unit sinusoid is then below 1e-12.
// Derivatives include translation, section spin and the linear taper.
func (m *frameMove) halfSpan(t, h float64) [6]sweepFrame {
	f := m.at(t)
	s, ds := m.scale+t*m.deltaScale, h*m.deltaScale
	r, b := m.axis.Scale(h*m.turn), h*m.spin
	dc, du, dv := f.origin.Sub(m.center).Sub(m.shift.Scale(t)), f.u, f.v
	var derivatives, controls [6]sweepFrame
	derivatives[0] = sweepFrame{f.origin, f.u.Scale(s), f.v.Scale(s)}
	for j := 1; j < len(derivatives); j++ {
		dc = r.Cross(dc)
		nextU, nextV := r.Cross(du).Add(dv.Scale(b)), r.Cross(dv).Sub(du.Scale(b))
		a := ds * float64(j)
		derivatives[j] = sweepFrame{dc, nextU.Scale(s).Add(du.Scale(a)), nextV.Scale(s).Add(dv.Scale(a))}
		if j == 1 {
			derivatives[j].origin = dc.Add(m.shift.Scale(h))
		}
		du, dv = nextU, nextV
	}
	for i := range controls {
		q, coef := derivatives[0], 1.
		for j := 1; j <= i; j++ {
			coef *= float64(i-j+1) / float64(j*(frameDegree-j+1))
			d := derivatives[j]
			q.origin = q.origin.Add(d.origin.Scale(coef))
			q.u = q.u.Add(d.u.Scale(coef))
			q.v = q.v.Add(d.v.Scale(coef))
		}
		controls[i] = q
	}
	return controls
}

// Independent integral of the swept volume. A curved spine stretches
// the outside of the section. Its first area moment captures the full
// correction, including holes and profiles offset from the path.
func (m *frameMove) volume(t, h, area float64, moment Vec2) float64 {
	v := 0.
	for _, pair := range gauss8Positive {
		for _, x := range [2]float64{t + h*(1-pair[0])/2, t + h*(1+pair[0])/2} {
			f := m.at(x)
			s := m.scale + x*m.deltaScale
			offset := f.u.Scale(moment.X).Add(f.v.Scale(moment.Y))
			bend := m.turn * f.u.Cross(f.v).Dot(m.axis.Cross(offset))
			v += pair[1] * s * s * (m.length*area + s*bend)
		}
	}
	return v * h / 2
}

func (s *frameSweep) exact(mode float64) (ExactStep, error) {
	p := []float64{frameSweepOp, float64(len(s.moves)), float64(len(s.rings)), mode, 0}
	put := func(f sweepFrame) {
		for _, v := range [3]Vec3{f.origin, f.u, f.v} {
			p = append(p, v.X, v.Y, v.Z)
		}
	}
	for _, m := range s.moves {
		p = append(p, float64(m.spans))
		h := 1 / float64(m.spans)
		for i := range m.spans {
			t := float64(i) * h
			p[4] += m.volume(t, h, s.area, s.moment)
			left, right := m.halfSpan(t, h), m.halfSpan(float64(i+1)*h, -h)
			for k, f := range left {
				if i == 0 || k > 0 {
					put(f)
				}
			}
			for j := len(right) - 1; j >= 0; j-- {
				put(right[j])
			}
		}
	}
	if !isFinite(p[4]) || p[4] <= 1e-9 {
		return ExactStep{}, fmt.Errorf("扭转扫描体积无效")
	}
	for _, ring := range s.rings {
		p = append(p, float64(len(ring)))
		for _, edge := range ring {
			p = append(p, float64(len(edge.poles)-1), edge.weight)
			for _, pt := range edge.poles {
				p = append(p, pt.X, pt.Y)
			}
		}
	}
	return ExactStep{Kind: exactRuledSolid, Values: p}, nil
}

func (s *frameSweep) display(profile *Sketch, opts SweepOptions) (*Mesh, error) {
	var points []Vec3
	for _, m := range s.moves {
		n := max(1, int(math.Ceil((math.Abs(m.turn)+math.Abs(m.spin))*60/math.Pi)))
		group := make([]int, n)
		for j := 0; j <= n; j++ {
			if j == 0 && len(points) != 0 {
				continue
			}
			t := float64(j) / float64(n)
			f := m.at(t)
			if j > 0 {
				group[j-1] = len(points) - 1
			}
			points = append(points, f.origin)
			opts.spineTangents = append(opts.spineTangents, f.u.Cross(f.v))
			opts.spineFrames = append(opts.spineFrames, [2]Vec3{f.u, f.v})
			opts.spineScales = append(opts.spineScales, m.scale+t*m.deltaScale)
		}
		opts.spineGroups = append(opts.spineGroups, group)
	}
	return sweepProfileAlongPath(profile, points, false, opts, s.prefix)
}
