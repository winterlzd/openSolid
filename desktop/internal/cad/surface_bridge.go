package cad

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

// A bridge uses the complete natural edge of each source. It has no
// dependency on the numbering of OCCT faces or on display tessellation.
type bridgeSide struct {
	SurfaceBlendEnd
	parts        []splinePatch
	fixedU, high bool
	section      *Plane // terminal section of a loft or extrusion, when available
	closed       bool
	circular     bool    // every station is a complete circle
	offset       float64 // only for querying a parallel surface
	samples      []float64
}

func (d *Document) bridgeSide(id string, end SurfaceBlendEnd) (bridgeSide, error) {
	return d.sheetSide(id, end, false)
}

func (d *Document) sheetSide(id string, end SurfaceBlendEnd, probe bool) (bridgeSide, error) {
	side := bridgeSide{SurfaceBlendEnd: end}
	f := d.Feature(id)
	if f == nil || f.Suppressed || f.Error != "" || len(end.Side) != 2 {
		return side, fmt.Errorf("请选择有效的未剪裁源曲面和端部")
	}
	side.fixedU, side.high = end.Side[0] == 'u', end.Side[1] == '1'
	var err error
	switch {
	case f.Kind == FeatSurfaceNurbs || f.Kind == FeatSurfaceBoundary:
		err = side.gridBoundary(d, f)
	case f.Kind.changesSheet():
		def, e := d.changedSheet(f.ID)
		if e != nil {
			return side, e
		}
		switch {
		case def.extruded != nil:
			err = side.fromLoft(def.extruded)
		case def.spline != nil && (def.offset == 0 || probe):
			side.parts = []splinePatch{*def.spline}
			side.samples = side.axis(*def.spline).samples()
			side.offset = def.offset
		default:
			return side, fmt.Errorf("选用拉伸曲面端部或未偏移的完整样条边界进行混接")
		}
	case sectionSource(f):
		err = side.loftBoundary(d, f)
	default:
		err = fmt.Errorf("请选择 NURBS、四边曲面或曲线网外边界或拉伸、放样曲面的端部")
	}
	if err != nil {
		return side, err
	}
	if err := side.orientSamples(); err != nil {
		return side, err
	}
	return side, nil
}

func (side *bridgeSide) gridBoundary(d *Document, f *Feature) error {
	var all []splinePatch
	var err error
	nu, nv := 1, 1
	if f.Kind == FeatSurfaceBoundary && f.Network == nil {
		sides, e := d.coonsSides(f)
		if e != nil {
			return e
		}
		if !f.RationalPatch && planarArcBoundary(sides) {
			return fmt.Errorf("旧版圆弧剪裁边界请先重建为有理四边曲面")
		}
		all, err = coonsPatches(sides, f.RationalPatch)
		if err != nil {
			return err
		}
		u, v := patchBreaks(sides[0], sides[2]), patchBreaks(sides[3], sides[1])
		nu, nv = len(u)-1, len(v)-1
		a, b, c, d := sides[0].point(0), sides[0].point(1), sides[2].point(1), sides[2].point(0)
		divisions := coonsDivisions(sides, a, c.Sub(a).Cross(d.Sub(b)).Unit())
		ts := u
		if side.fixedU {
			ts = v
			side.samples, err = patchKnots(sides[3], sides[1], divisions)
		} else {
			side.samples, err = patchKnots(sides[0], sides[2], divisions)
		}
		if err != nil {
			return err
		}
		// The preview samples use global Coons coordinates. Each exact
		// Bezier span occupies one equal interval in the bridge parameter.
		for k, x := range side.samples {
			j := min(len(ts)-2, max(0, sort.SearchFloat64s(ts, x)-1))
			local := max(0., min(1., (x-ts[j])/(ts[j+1]-ts[j])))
			side.samples[k] = (float64(j) + local) / float64(len(ts)-1)
		}
	} else {
		all, err = d.surfacePatches(f)
		if err != nil {
			return err
		}
	}
	if f.Net != nil && len(all) > 1 {
		nu = len(all)
		if !side.fixedU {
			side.samples = []float64{0}
			for i, p := range all {
				for _, x := range p.u.samples()[1:] {
					side.samples = append(side.samples, (float64(i)+x)/float64(nu))
				}
			}
		}
	}
	if f.Network != nil {
		nu, nv, err = f.Network.Size(len(f.ProfileSketchIDs))
		if err != nil {
			return err
		}
		nu--
		nv--
	}
	along, step, index := nu, 1, 0
	if side.high {
		index = (nv - 1) * nu
	}
	if side.fixedU {
		along, step, index = nv, nu, 0
		if side.high {
			index = nu - 1
		}
	}
	for i := range along {
		side.parts = append(side.parts, all[index+i*step])
	}
	if f.Network != nil {
		side.samples = networkSamples(along)
	} else if side.samples == nil {
		side.samples = side.axis(side.parts[0]).samples()
	}
	return nil
}

func (s bridgeSide) axis(p splinePatch) splineAxis {
	if s.fixedU {
		return p.v
	}
	return p.u
}

func (s bridgeSide) breaks() []float64 {
	ts := []float64{0, 1}
	for i, p := range s.parts {
		a := s.axis(p)
		for _, k := range a.knots[a.degree : a.count+1] {
			u := (float64(i) + k) / float64(len(s.parts))
			t := s.patchParameter(u, true)
			if math.Abs(t-1) < 1e-14 {
				t = 1
			}
			ts = append(ts, t)
		}
	}
	return ts
}

func (s bridgeSide) position(u float64) (int, float64) {
	n := len(s.parts)
	// Round before subtracting the integer span. A fused multiply-subtract
	// can otherwise yield a negative local coordinate at (1/3)*3 - 1.
	x := float64(s.patchParameter(u, false) * float64(n))
	// At a corner choose the outgoing tangent, except at the final
	// parameter where the incoming tangent belongs to the last span.
	if s.closed && math.Abs(x-math.Round(x)) < 1e-13 {
		k := int(math.Round(x)) % n
		if s.Reverse != (u == 1) {
			return (k + n - 1) % n, 1
		}
		return k, 0
	}
	i := min(int(x), n-1)
	return i, x - float64(i)
}

func (s bridgeSide) at(u float64, second *[3]Vec3) (SurfaceEvaluation, error) {
	i, t := s.position(u)
	h := 0.
	if s.high {
		h = 1
	}
	if s.fixedU {
		t, h = h, t
	}
	if s.offset != 0 {
		def := sheetDefinition{spline: &s.parts[i], offset: s.offset}
		return def.differential(t, h, second)
	}
	return s.parts[i].differential(t, h, second)
}

// The (clamped) endpoint weights do not move under knot insertion.
// Choose a symmetric scale so reversing both seams only reverses the U
// parameter of the bridge, even when the endpoint weights differ.
func (s bridgeSide) weightScale() float64 {
	corner := func(p splinePatch, last bool) float64 {
		uHigh, vHigh := last, s.high
		if s.fixedU {
			uHigh, vHigh = vHigh, uHigh
		}
		k := 0
		if uHigh {
			k = p.u.count - 1
		}
		if vHigh {
			k += (p.v.count - 1) * p.u.count
		}
		return p.poles[k].w
	}
	return max(corner(s.parts[0], false), corner(s.parts[len(s.parts)-1], true))
}

// Four homogeneous coordinates relative to a nearby world point. The
// first and second derivatives here can have zero or negative weight.
type bridgeH struct {
	p Vec3
	w float64
}

func (h bridgeH) scale(t float64) bridgeH          { return bridgeH{h.p.Scale(t), h.w * t} }
func (h bridgeH) add(k bridgeH) bridgeH            { return bridgeH{h.p.Add(k.p), h.w + k.w} }
func (h bridgeH) mix(k bridgeH, t float64) bridgeH { return h.scale(1 - t).add(k.scale(t)) }

// Extract the Bézier net of a knot-free interval by evaluating its
// blossom at (lo,...,lo,hi,...,hi). This is the polar form of de Boor's
// algorithm. It performs no fitting or collocation, including at repeated
// knots, and works unchanged for a reversed interval.
func bridgeSpan(a splineAxis, poles []bridgeH, lo, hi float64) []bridgeH {
	deg := a.degree
	span := sort.Search(a.count, func(i int) bool { return a.knots[i] > (lo+hi)/2 }) - 1
	out := make([]bridgeH, deg+1)
	for i := range out {
		var row [9]bridgeH
		copy(row[:], poles[span-deg:span+1])
		for r := 1; r <= deg; r++ {
			x := lo
			if r > deg-i {
				x = hi
			}
			for j := deg; j >= r; j-- {
				left := span - deg + j
				alpha := (x - a.knots[left]) / (a.knots[left+deg-r+1] - a.knots[left])
				row[j] = row[j-1].mix(row[j], alpha)
			}
		}
		out[i] = row[deg]
	}
	return out
}

func elevateBridgeRow(q []bridgeH, n int) []bridgeH {
	for len(q) < n {
		r := make([]bridgeH, len(q)+1)
		r[0], r[len(q)] = q[0], q[len(q)-1]
		for i := 1; i < len(q); i++ {
			r[i] = q[i].mix(q[i-1], float64(i)/float64(len(q)))
		}
		q = r
	}
	return q
}

// Convert the outward homogeneous two-jet on each source boundary to
// Bézier control rows. The second end is built facing into the gap and its
// row order is reversed during assembly. A common gain^i scales the end
// derivative without altering the G2 normal curvature.
func (s bridgeSide) rows(lo, hi float64, degree int, origin Vec3, scale float64) [][]bridgeH {
	mid := (lo + hi) / 2
	index, center := s.position(mid)
	p := s.parts[index]
	axis := s.axis(p)
	cross := p.v
	alongStride, crossStride := 1, p.u.count
	if s.fixedU {
		cross = p.u
		alongStride, crossStride = p.u.count, 1
	}
	h := 0.
	if s.high {
		h = 1
	} else {
		scale = -scale
	}
	start, jet := cross.basis(h)
	local := func(t float64) float64 {
		if s.Seam != 0 {
			d := (t - mid) * float64(len(s.parts))
			if s.Reverse {
				d = -d
			}
			return max(0, min(1, center+d))
		}
		if s.Reverse {
			t = 1 - t
		}
		return max(0, min(1, t*float64(len(s.parts))-float64(index)))
	}
	result := make([][]bridgeH, s.order()+1)
	for i := range result {
		result[i] = make([]bridgeH, axis.count)
	}
	for i := range axis.count {
		var x, dx, ddx bridgeH
		for j := 0; j <= cross.degree; j++ {
			q := p.poles[i*alongStride+(start+j)*crossStride]
			w := bridgeH{q.p.Sub(origin).Scale(q.w), q.w}
			x = x.add(w.scale(jet[j].value))
			dx = dx.add(w.scale(jet[j].first))
			ddx = ddx.add(w.scale(jet[j].second))
		}
		result[0][i] = x
		n := float64(degree)
		if s.order() >= 1 {
			result[1][i] = x.add(dx.scale(scale / n))
		}
		if s.order() >= 2 {
			result[2][i] = x.add(dx.scale(2 * scale / n)).add(ddx.scale(scale * scale / (n * (n - 1))))
		}
	}
	for i, row := range result {
		result[i] = bridgeSpan(axis, row, local(lo), local(hi))
	}
	return result
}

type surfaceBridge struct {
	sides   [2]bridgeSide
	knots   []float64
	patches []splinePatch
}

// Scale the transverse parameter by one constant per source. Reversal,
// model translation, units, knot insertion and a uniform change of all
// source weights must not change the resulting geometry.
func (b *surfaceBridge) scales() ([2]float64, error) {
	if b.sides[0].closed {
		return b.ringScales()
	}
	var sum [2]float64
	var gap float64
	for i := 0; i <= 16; i++ {
		var points [2]Vec3
		for j, s := range b.sides {
			q, err := s.at(float64(i)/16, nil)
			if err != nil {
				return sum, err
			}
			d := q.DV
			if s.fixedU {
				d = q.DU
			}
			sum[j] += d.Len()
			points[j] = q.Point
		}
		d := points[0].Dist(points[1])
		if d < 1e-6 {
			return sum, fmt.Errorf("混接边界重合或相交，请检查边界和反向设置")
		}
		gap += d
	}
	for j := range sum {
		if sum[j] < 1e-10 || !isFinite(gap/sum[j]) {
			return sum, fmt.Errorf("混接端部导数退化")
		}
		sum[j] = gap / sum[j]
	}
	return sum, nil
}

func (d *Document) buildBridge(f *Feature) (*surfaceBridge, error) {
	if !f.surfaceBridge() {
		return nil, fmt.Errorf("请选择曲面边界混接")
	}
	if err := f.validateBlendEnds(); err != nil {
		return nil, err
	}
	b := new(surfaceBridge)
	var breaks []float64
	for i := range b.sides {
		s, err := d.bridgeSide(f.SurfaceIDs[i], f.BlendEnds[i])
		if err != nil {
			return nil, fmt.Errorf("混接第 %d 端，%w", i+1, err)
		}
		b.sides[i] = s
		breaks = append(breaks, s.breaks()...)
	}
	if b.sides[0].closed != b.sides[1].closed {
		return nil, fmt.Errorf("混接两端必须同时闭合或同时开放")
	}
	slices.Sort(breaks)
	for _, t := range breaks {
		if n := len(b.knots); n > 0 {
			delta := t - b.knots[n-1]
			if delta < 1e-14 {
				continue
			}
			if delta < 1e-9 {
				return nil, fmt.Errorf("两侧节点过近，请对齐分段位置")
			}
		}
		b.knots = append(b.knots, t)
	}
	if len(b.knots) > 257 {
		return nil, fmt.Errorf("混接最多支持 256 个曲面片，请减少节点")
	}
	scale, err := b.scales()
	if err != nil {
		return nil, err
	}
	origin := b.sides[0].parts[0].poles[0].p
	law := f.blendLaw()
	weights := [2]float64{b.sides[0].weightScale(), b.sides[1].weightScale()}
	for k := 1; k < len(b.knots); k++ {
		lo, hi := b.knots[k-1], b.knots[k]
		var rows [2][][]bridgeH
		for i, s := range b.sides {
			rows[i] = s.rows(lo, hi, law.degree, origin, scale[i])
		}
		if b.sectionBridge() {
			if err := alignSectionWeights(&rows); err != nil {
				return nil, fmt.Errorf("混接第 %d 段，%w", k, err)
			}
		}
		width := max(len(rows[0][0]), len(rows[1][0]))
		p := bezierPatch(width, law.degree+1)
		for j := 0; j <= law.degree; j++ {
			right, gain := law.row(j)
			end, row := 0, j
			if right {
				end, row = 1, law.degree-j
			}
			for _, h := range elevateBridgeRow(rows[end][row], width) {
				w := gain * h.w / weights[end]
				if !(w >= 1e-6 && w <= 1e6) {
					return nil, fmt.Errorf("第 %d 端有理外推权重越界，请调整源控制网或降低连续性", end+1)
				}
				pos := origin.Add(h.p.Scale(1 / h.w))
				if !isFiniteVec3(pos) || pos.Len() > 1e7 {
					return nil, fmt.Errorf("混接控制点超出建模范围")
				}
				p.poles = append(p.poles, surfacePole{pos, w})
			}
		}
		if k > 1 {
			prev := b.patches[k-2]
			for j := range p.v.count {
				a, z := prev.poles[(j+1)*prev.u.count-1], p.poles[j*p.u.count]
				if a.p.Dist(z.p) > 1e-7 || math.Abs(a.w-z.w) > 1e-10*math.Max(a.w, z.w) {
					return nil, fmt.Errorf("混接分段在第 %d 个节点不连续", k)
				}
			}
		}
		b.patches = append(b.patches, p)
	}
	if b.sectionBridge() {
		if err := b.validateSections(); err != nil {
			return nil, err
		}
	}
	return b, nil
}

func (b *surfaceBridge) at(u, v float64) (SurfaceEvaluation, error) {
	i := min(len(b.patches)-1, sort.Search(len(b.patches), func(i int) bool { return b.knots[i+1] > u }))
	return b.patches[i].at((u-b.knots[i])/(b.knots[i+1]-b.knots[i]), v)
}

func (b *surfaceBridge) mesh(id string) (*Mesh, error) {
	var u []float64
	u = append(u, 0)
	for k, hi := range b.knots[1:] {
		lo := b.knots[k]
		n := max(3, int(math.Ceil(48*(hi-lo))))
		for i := 1; i < n; i++ {
			u = append(u, lo+(hi-lo)*float64(i)/float64(n))
		}
		u = append(u, hi)
	}
	v := b.patches[0].v.samples()
	if b.sectionBridge() {
		return b.sectionMesh(id, u, v)
	}
	return variableSheetMesh(id, "bridge", u, v, b.sides[0].samples, b.sides[1].samples, b.at)
}

// SurfaceSeamCheck reports sampled discrepancies at one source/bridge
// junction. Curvature is signed with the source normal, in inverse mm.
// Samples complement the exact construction; they are not global bounds.
type SurfaceSeamCheck struct {
	Samples           int     `json:"samples"`
	MaxGap            float64 `json:"maxGap"`
	MaxNormalAngleDeg float64 `json:"maxNormalAngleDeg"`
	MaxCurvatureJump  float64 `json:"maxCurvatureJump"`
}

// Compare the normal curvature in the tangent-plane direction perpendicular
// to the seam. Differentiating in raw parameter directions would give a
// false discrepancy for a skew parameterization.
func crossSection(q SurfaceEvaluation, d [3]Vec3, fixedU bool) (Vec3, float64) {
	along, cross := q.DU, q.DV
	if fixedU {
		along, cross = cross, along
		d[0], d[2] = d[2], d[0]
	}
	a := along.Dot(cross) / along.Dot(along)
	w := cross.Sub(along.Scale(a))
	k := d[2].Sub(d[1].Scale(2*a)).Add(d[0].Scale(a*a)).Dot(q.Normal) / w.Dot(w)
	return w, k
}

func (b *surfaceBridge) checkSeams() ([]SurfaceSeamCheck, error) {
	result := make([]SurfaceSeamCheck, 2)
	for end, s := range b.sides {
		metrics := &result[end]
		for i, p := range b.patches {
			// Interior samples on both sides of every knot. At a C0
			// corner the source evaluator picks only one of two tangents.
			for j := 0; j <= 10; j++ {
				if j == 0 && i > 0 || j == 10 && i < len(b.patches)-1 {
					continue
				}
				t := float64(j) / 10
				u := b.knots[i]*(1-t) + b.knots[i+1]*t
				var da, dc [3]Vec3
				a, err := s.at(u, &da)
				if err != nil {
					return nil, err
				}
				c, err := p.differential(t, float64(end), &dc)
				if err != nil {
					return nil, err
				}
				dot := a.Normal.Dot(c.Normal)
				angle := math.Atan2(a.Normal.Cross(c.Normal).Len(), math.Abs(dot)) * 180 / math.Pi
				dirA, ka := crossSection(a, da, s.fixedU)
				dirC, kc := crossSection(c, dc, false)
				if dot < 0 {
					kc = -kc
				}
				if !s.high {
					dirA = dirA.Scale(-1)
				}
				if end == 1 {
					dirC = dirC.Scale(-1)
				}
				gap, jump := a.Point.Dist(c.Point), math.Abs(ka-kc)
				if !isFinite(gap) || !isFinite(angle) || !isFinite(jump) {
					return nil, fmt.Errorf("混接第 %d 端接缝微分退化", end+1)
				}
				if angle < 1e-6 && dirA.Dot(dirC) <= 0 {
					return nil, fmt.Errorf("混接第 %d 端折回源曲面，请改选边界", end+1)
				}
				if gap > 1e-7 || s.order() >= 1 && angle > 1e-5 || s.order() >= 2 && jump > 1e-7*max(1, math.Abs(ka), math.Abs(kc)) {
					return nil, fmt.Errorf("混接第 %d 端未通过 %s 接缝校验（间隙 %.3g mm，法向夹角 %.3g°，法曲率差 %.3g/mm）", end+1, s.Continuity, gap, angle, jump)
				}
				metrics.record(gap, angle, jump)
			}
		}
	}
	return result, nil
}

// BlendBoundaryPaths returns oriented polylines only for the transient
// editor overlay. Keep the selected sides visible even when a crossed
// pairing prevents a valid bridge. No sampled data enters the document.
func (d *Document) BlendBoundaryPaths(f *Feature) [][]Vec3 {
	if f == nil || !f.surfaceBridge() || f.validateBlendEnds() != nil {
		return nil
	}
	paths := make([][]Vec3, 2)
	for i, id := range f.SurfaceIDs {
		s, err := d.bridgeSide(id, f.BlendEnds[i])
		if err != nil {
			return nil
		}
		for _, u := range s.pathSamples() {
			q, err := s.at(u, nil)
			if err != nil {
				return nil
			}
			paths[i] = append(paths[i], q.Point)
		}
	}
	return paths
}

// SurfaceBoundaryEvaluation describes the local frame that a prospective
// bridge would inherit. Reversing traversal negates only the edge tangent
// (at the corresponding point). The sheet normal stays DU cross DV.
// The outward vector lies in the tangent plane perpendicular to the edge.
type SurfaceBoundaryEvaluation struct {
	Side            string  `json:"side"`
	Seam            float64 `json:"seam,omitempty"`
	Circular        bool    `json:"circular,omitempty"`
	SourceT         float64 `json:"sourceT"`
	T               float64 `json:"t"`
	Reverse         bool    `json:"reverse"`
	Closed          bool    `json:"closed"`
	Point           Vec3    `json:"point"`
	Normal          Vec3    `json:"normal"`
	Tangent         Vec3    `json:"tangent"`
	Outward         Vec3    `json:"outward"`
	NormalCurvature float64 `json:"normalCurvature"`
}

func (d *Document) EvaluateBoundary(id, side string, t float64, reverse bool) (SurfaceBoundaryEvaluation, error) {
	return d.EvaluateBoundaryAt(id, side, t, reverse, 0)
}

func (d *Document) EvaluateBoundaryAt(id, side string, t float64, reverse bool, seam float64) (SurfaceBoundaryEvaluation, error) {
	var out SurfaceBoundaryEvaluation
	if !(t >= 0 && t <= 1) || side != "u0" && side != "u1" && side != "v0" && side != "v1" {
		return out, fmt.Errorf("请选择边界 u0、u1、v0 或 v1 和 [0,1] 内的参数")
	}
	s, err := d.sheetSide(id, SurfaceBlendEnd{Side: side, Reverse: reverse, Seam: seam}, true)
	if err != nil {
		return out, err
	}
	var second [3]Vec3
	q, err := s.at(t, &second)
	if err != nil {
		return out, err
	}
	along := q.DU
	if s.fixedU {
		along = q.DV
	}
	if reverse {
		along = along.Scale(-1)
	}
	away, curvature := crossSection(q, second, s.fixedU)
	if !s.high {
		away = away.Scale(-1)
	}
	if !isFinite(curvature) || !isFiniteVec3(away) || away.Len() < 1e-12 || along.Len() < 1e-12 {
		return out, fmt.Errorf("边界微分退化")
	}
	return SurfaceBoundaryEvaluation{Side: side, T: t, SourceT: s.sourceParameter(t), Seam: seam, Circular: s.circular, Reverse: reverse, Closed: s.closed, Point: q.Point,
		Normal: q.Normal, Tangent: along.Unit(), Outward: away.Unit(), NormalCurvature: curvature}, nil
}
