package cad

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

func sectionSource(f *Feature) bool {
	return f != nil && (f.Kind == FeatSurfaceExtrude || f.Kind == FeatSurfaceLoft)
}

func (b *surfaceBridge) sectionBridge() bool {
	return b.sides[0].section != nil && b.sides[1].section != nil
}

// For a loft the transverse jets come from the last (or first) span,
// including all the upstream stations in the natural cubic interpolation.
// A ruled sheet is exactly linear in V only when both terminal curves
// share the same angular change of parameter on every interval.
func (s *bridgeSide) loftBoundary(d *Document, f *Feature) error {
	if s.fixedU {
		return fmt.Errorf("拉伸和放样曲面请选择首截面 v0 或末截面 v1")
	}
	loft, err := d.surfaceSections(f)
	if err != nil {
		return err
	}
	if loft.approx || len(loft.sections) < 2 {
		return fmt.Errorf("混接端部需要精确截面")
	}
	n := len(loft.sections)
	i, edge := 0, 0
	if s.high {
		i, edge = n-2, n-1
	}
	profile := loft.sections[edge]
	s.section, s.closed = &profile.plane, loft.closed
	s.circular = loft.closed && !slices.ContainsFunc(loft.sections, func(sec surfaceSection) bool { return !sec.circle })
	ts := loft.breaks
	if loft.interpolation != nil {
		cols := len(ts) - 1
		s.parts = loft.interpolation.patches[i*cols : (i+1)*cols]
	} else {
		a, b := loft.sections[i], loft.sections[i+1]
		ts = patchBreaks(a, b)
		if len(ts) > 257 || !equalSweeps(a, b, ts) {
			return fmt.Errorf("直纹端部最多支持 256 段且对应圆弧角度需要相同，可改用自然三次放样")
		}
		for j, hi := range ts[1:] {
			lo := ts[j]
			if hi-lo < 1e-9 {
				return fmt.Errorf("直纹端部节点过近")
			}
			poles, err := commonProfilePoles([][]surfacePole{spanPoles(a, lo, hi), spanPoles(b, lo, hi)}, nil)
			if err != nil {
				return err
			}
			p := bezierPatch(len(poles), 2)
			for r := range 2 {
				for _, h := range poles {
					p.poles = append(p.poles, surfacePole{h.curves[r], h.w})
				}
			}
			s.parts = append(s.parts, p)
		}
	}
	s.samples, _, err = loft.samples()
	if err != nil {
		return err
	}
	// Preview meshes must share *the actual source vertices*. The bridge
	// uses equal-width Bézier cells. Invert the rational quadratic angle
	// map if the source displays samples uniformly spaced in angle.
	for k, u := range s.samples {
		j := max(0, sort.SearchFloat64s(ts, u)-1)
		t := (u - ts[j]) / (ts[j+1] - ts[j])
		if len(profile.rational) == 0 {
			half := spanSweep(profile, ts[j], ts[j+1]) * .5
			if half > 0 {
				a := math.Sin(half * t)
				t = a / (a + math.Sin(half*(1-t)))
			}
		}
		s.samples[k] = (float64(j) + t) / float64(len(s.parts))
	}
	if s.closed {
		s.samples = append(s.samples, 1)
	}
	return nil
}

// Put two sets of transverse jets over the same positive denominator
// in U. This lets us use the convex hull in V, including for rational
// sections and unequal end gains. Multiplying ALL homogeneous rows at
// one end by the opposite denominator preserves the full Euclidean jet.
func alignSectionWeights(rows *[2][][]bridgeH) error {
	a, b := rows[0][0], rows[1][0]
	width := max(len(a), len(b))
	x, y := elevateBridgeRow(a, width), elevateBridgeRow(b, width)
	shared := true
	for i := range x {
		if math.Abs(x[i].w-y[i].w) > 1e-13*max(x[i].w, y[i].w) {
			shared = false
			break
		}
	}
	if !shared && len(a)+len(b)-2 > 8 {
		return fmt.Errorf("端部公共有理次数超过 8，请统一圆弧角度或分段")
	}
	for j, end := range rows {
		other := b
		if j == 1 {
			other = a
		}
		for r, row := range end {
			if shared {
				end[r] = elevateBridgeRow(row, width)
				continue
			}
			deg := len(row) + len(other) - 2
			product := make([]bridgeH, deg+1)
			for k, v := range row {
				for l, z := range other {
					t := z.w * choose(len(row)-1, k) * choose(len(other)-1, l) / choose(deg, k+l)
					product[k+l] = product[k+l].add(v.scale(t))
				}
			}
			end[r] = product
		}
	}
	// Cancel roundoff from the derivative basis and Bernstein products
	// explicitly so each column has identical pre-gain weights.
	for _, end := range rows {
		for _, row := range end {
			for i, h := range row {
				w := rows[0][0][i].w
				if !(w > 0) || math.Abs(h.w-w) > 1e-11*w {
					return fmt.Errorf("端部齐次导数不兼容")
				}
				row[i] = bridgeH{h.p.Scale(w / h.w), w}
			}
		}
	}
	return nil
}

// An annulus has no single injective planar projection. Require strict
// progress along both end normals over each entire patch and also prove
// local regularity using the control polygon cones. The final sewn shell
// still goes through the independent kernel intersection checks.
func (b *surfaceBridge) validateSections() error {
	first := b.patches[0]
	step := first.poles[len(first.poles)-first.u.count].p.Sub(first.poles[0].p)
	axes := [2]Vec3{b.sides[0].section.Normal(), b.sides[1].section.Normal()}
	for i, n := range axes {
		if n.Dot(step) < 0 {
			axes[i] = n.Scale(-1)
		}
	}
	for k, p := range b.patches {
		for j := p.u.count; j < len(p.poles); j++ {
			delta := p.poles[j].p.Sub(p.poles[j-p.u.count].p)
			if delta.Dot(axes[0]) <= 1e-9 || delta.Dot(axes[1]) <= 1e-9 {
				return fmt.Errorf("第 %d 段混接可能折回，请检查首末截面、间距和连续性", k+1)
			}
		}
		if !regularSeparableSpan(p) {
			return fmt.Errorf("第 %d 段混接可能发生塌缩或奇点，请检查截面方向", k+1)
		}
	}
	if b.sides[0].closed {
		last := b.patches[len(b.patches)-1]
		for j := range first.v.count {
			a, z := first.poles[j*first.u.count], last.poles[(j+1)*last.u.count-1]
			if a.p.Dist(z.p) > 1e-7 || math.Abs(a.w-z.w) > 1e-10*max(a.w, z.w) {
				return fmt.Errorf("闭合混接的起止接缝不连续")
			}
		}
	}
	return nil
}

// Readers predating v25 have no interpretation for a blend at a
// terminal loft section. Keep older control-net bridges at v23.
func (d *Document) sectionBlend(f *Feature) bool {
	if !f.surfaceBridge() || len(f.SurfaceIDs) != 2 {
		return false
	}
	for _, g := range d.Features {
		if sectionSource(g) && (f.SurfaceIDs[0] == g.ID || f.SurfaceIDs[1] == g.ID) {
			return true
		}
	}
	return false
}

func (b *surfaceBridge) sectionMesh(id string, u, v []float64) (*Mesh, error) {
	m := NewMesh()
	closed := b.sides[0].closed
	frame := b.sides[0].section
	var prev []float64
	var outline []Vec2
	var base int
	for j, t := range v {
		row := u
		if j == 0 {
			row = b.sides[0].samples
		}
		if j == len(v)-1 {
			row = b.sides[1].samples
		}
		start := len(m.Verts)
		n := len(row)
		if closed {
			n--
		}
		for _, s := range row[:n] {
			if closed && s < 0 {
				s++
			}
			q, err := b.at(s, t)
			if err != nil {
				return nil, err
			}
			m.Verts = append(m.Verts, q.Point)
		}
		// The two terminal meshes may use different samplings. Check
		// corresponding points on an independent common grid.
		width := len(u)
		if closed {
			width--
		}
		projection := make([]Vec2, width)
		for k, s := range u[:width] {
			if j == 0 || j == len(v)-1 {
				q, err := b.at(s, t)
				if err != nil {
					return nil, err
				}
				projection[k] = frame.ToLocal(q.Point)
			} else {
				projection[k] = frame.ToLocal(m.Verts[start+k])
			}
		}
		if j > 0 {
			if err := validateRuledStrip(outline, projection, closed); err != nil {
				return nil, fmt.Errorf("混接截面相交或退化，%w", err)
			}
			stitchSheetRows(m, base, start, prev, row, closed)
		}
		prev, base, outline = row, start, projection
	}
	for _, tri := range m.Tris {
		o := m.Verts[tri[0]]
		if !(m.Verts[tri[1]].Sub(o).Cross(m.Verts[tri[2]].Sub(o)).Len() > surfaceAreaTol) {
			return nil, fmt.Errorf("混接截面网格退化")
		}
	}
	fid := makeFaceID(id, "bridge")
	m.Faces = map[TopoID]FaceSurface{fid: {ID: fid, FeatureID: id, Kind: SurfaceGeneral, Origin: m.Verts[0]}}
	m.FaceIDs = slices.Repeat([]TopoID{fid}, len(m.Tris))
	return m, nil
}

// A closed seam has no distinguished start. Match RMS transverse speed
// to RMS separation using the combined arc-length measure of both
// profiles. Integrate each aligned span separately (16-point Gauss-
// Legendre). The parameter speeds at u=0 and u=1 never get counted twice.
// The two scalar handle lengths affect design shape, not seam precision:
// the jets and patch assembly remain homogeneous and exact for any scale.
func (b *surfaceBridge) ringScales() ([2]float64, error) {
	var speed [2]float64
	var gap float64
	for k, hi := range b.knots[1:] {
		lo := b.knots[k]
		for _, quad := range [...][2]float64{
			{.09501250983763744, .1894506104550685},
			{.2816035507792589, .1826034150449236},
			{.4580167776572274, .16915651939500254},
			{.6178762444026438, .14959598881657673},
			{.755404408355003, .12462897125553387},
			{.8656312023878318, .09515851168249278},
			{.9445750230732326, .06225352393864789},
			{.9894009349916499, .027152459411754095},
		} {
			for _, x := range [2]float64{-quad[0], quad[0]} {
				u := (lo + hi + x*(hi-lo)) * .5
				var q [2]SurfaceEvaluation
				ds := 0.
				for j, side := range b.sides {
					v, err := side.at(u, nil)
					if err != nil {
						return speed, err
					}
					q[j] = v
					ds += v.DU.Len() * float64(len(side.parts))
				}
				w := quad[1] * (hi - lo) * .5 * ds
				d := q[1].Point.Sub(q[0].Point)
				gap += w * d.Dot(d)
				for j, e := range q {
					speed[j] += w * e.DV.Dot(e.DV)
				}
			}
		}
	}
	for j, q := range speed {
		if !(gap > 0 && q > 0) || !isFinite(gap/q) {
			return speed, fmt.Errorf("闭合混接间距或端部导数退化")
		}
		speed[j] = math.Sqrt(gap / q)
	}
	return speed, nil
}
