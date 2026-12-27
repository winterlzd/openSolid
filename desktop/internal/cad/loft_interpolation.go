package cad

import (
	"fmt"
	"math"
)

const naturalLoftContinuity = "natural"

func (f *Feature) naturalLoft() bool {
	return (f.Kind == FeatLoft || f.Kind == FeatBoundary || f.Kind == FeatSurfaceLoft) && f.LoftContinuity == naturalLoftContinuity
}

// A loft passes through the profiles at their actual (projected) stations.
// Every interval is cubic in V. Patches are indexed by profile interval
// and then by the common U spans of the analytic sections.
type loftInterpolation struct {
	linear    bool
	control   *blendLaw
	guided    bool
	direction float64
	spacing   []float64
	basis     [][4][]float64
	patches   []splinePatch
}

// Solve for the derivatives of the cardinal natural interpolants with
// respect to station distance, using a nonuniform tridiagonal system.
// Each Bézier row can then be evaluated as a linear combination of the
// section values. Both end second derivatives vanish.
func loftCardinals(h []float64) [][4][]float64 {
	n := len(h) + 1
	result := make([][4][]float64, n-1)
	for i := range result {
		for j := range result[i] {
			result[i][j] = make([]float64, n)
		}
	}
	for k := range n {
		var y, d, c [maxSurfaceProfiles]float64
		y[k] = 1
		d[0] = 1.5 * (y[1] - y[0]) / h[0]
		c[0] = .5
		for i := 1; i < n; i++ {
			prev := (y[i] - y[i-1]) / h[i-1]
			left, diag, right, rhs := 1., 2., 0., 3*prev
			if i+1 < n {
				left, right = h[i], h[i-1]
				diag = 2 * (left + right)
				rhs = 3 * (left*prev + right*(y[i+1]-y[i])/h[i])
			}
			scale := 1 / (diag - left*c[i-1])
			c[i] = right * scale
			d[i] = (rhs - left*d[i-1]) * scale
		}
		for i := n - 2; i >= 0; i-- {
			d[i] -= c[i] * d[i+1]
		}
		for i, step := range h {
			result[i][0][k] = y[i]
			result[i][1][k] = y[i] + d[i]*step/3
			result[i][2][k] = y[i+1] - d[i+1]*step/3
			result[i][3][k] = y[i+1]
		}
	}
	return result
}

func weightedLoftPoint(points []Vec3, coefficients []float64) Vec3 {
	// The basis is affine. Subtract a local origin before multiplying so
	// a large part translation cannot swamp a small curve displacement.
	origin := points[0]
	sum := Vec3{}
	for i := 1; i < len(points); i++ {
		sum = sum.Add(points[i].Sub(origin).Scale(coefficients[i]))
	}
	return origin.Add(sum)
}

// Station positions are measured along the first plane normal. For tilted
// profiles the mean of equally spaced boundary parameters avoids depending
// on the arbitrary position of the sketch's local origin.
func (s *surfaceLoft) interpolate() error {
	return s.interpolateWithBasis(loftCardinals)
}

func (s *surfaceLoft) interpolateWithBasis(basis func([]float64) [][4][]float64) error {
	n := len(s.sections)
	if s.approx || n < 2 || n > maxSurfaceProfiles {
		return fmt.Errorf("自然三次放样需要 2–16 个精确截面，支持直线、圆弧、圆、完整椭圆和三次样条")
	}
	data := new(loftInterpolation)
	base := s.sections[0].plane
	axis := base.Normal()
	var last float64
	for i := range s.sections {
		section := &s.sections[i]
		var z float64
		for k := range 32 {
			z += section.point(float64(k)/32).Sub(base.Origin).Dot(axis) / 32
		}
		if i > 0 {
			step := z - last
			if !isFinite(step) || math.Abs(step) <= 1e-6 || data.direction*step < 0 {
				return fmt.Errorf("第 %d 个截面沿首截面法向的投影位置重合或顺序折返", i+1)
			}
			data.spacing = append(data.spacing, math.Abs(step))
			data.direction = math.Copysign(1, step)
		}
		last = z
	}
	ts := patchBreaks(s.sections...)
	cols := len(ts) - 1
	if cols < 1 || cols*(n-1) > 256 {
		return fmt.Errorf("自然三次放样最多 256 个曲面片，请减少截面或轮廓段")
	}
	for i := range cols {
		if ts[i+1]-ts[i] < 1e-9 {
			return fmt.Errorf("第 %d 个分段的节点过近，请对齐截面角点", i+1)
		}
	}
	s.breaks = ts
	for _, section := range s.sections[1:] {
		if !equalSweeps(s.sections[0], section, ts) {
			for i := range s.sections {
				s.sections[i].rational = ts
			}
			break
		}
	}
	data.basis = basis(data.spacing)
	data.patches = make([]splinePatch, cols*(n-1))
	for col := range cols {
		curves := make([][]surfacePole, n)
		for j, section := range s.sections {
			curves[j] = spanPoles(section, ts[col], ts[col+1])
		}
		// Use a shared positive denominator over this span so that
		// interpolation is Euclidean, not dependent on an input weight.
		poles, err := commonProfilePoles(curves, nil)
		if err != nil {
			return fmt.Errorf("自然放样第 %d 段，%w", col+1, err)
		}
		for i, blend := range data.basis {
			patch := bezierPatch(len(poles), 4)
			for j := range blend {
				for k, h := range poles {
					pos := weightedLoftPoint(h.curves, blend[j])
					if !isFiniteVec3(pos) || pos.Len() > 1e7 {
						return fmt.Errorf("插值控制点超出范围，请检查截面间距")
					}
					if j > 0 {
						prev := patch.poles[(j-1)*len(poles)+k].p
						// Positive differences at every Bernstein pole are
						// sufficient for monotone progression over the full
						// span, because the V rows share the same weights.
						if pos.Sub(prev).Dot(axis)*data.direction <= 1e-9 {
							return fmt.Errorf("第 %d 到 %d 个截面间的放样可能折回，请减小倾角或增大间距", i+1, i+2)
						}
					}
					patch.poles = append(patch.poles, surfacePole{pos, h.w})
				}
			}
			if !regularLoftSpan(patch) {
				return fmt.Errorf("第 %d 到 %d 个截面间的第 %d 段可能塌缩或出现奇点，请调整截面、间距或角度", i+1, i+2, col+1)
			}
			data.patches[i*cols+col] = patch
		}
	}
	s.interpolation = data
	return nil
}

// Preserve the exact sample locations on each source profile so the
// preview can also be sewn to existing analytic fills. The four Bézier
// rows here are a direct evaluation of the same cardinal basis used by
// the B-Rep patches. Uniform-angle samples are allowed when all sections
// share one and the same rational change of parameter.
func (s *surfaceLoft) interpolatedMesh(id string) (*Mesh, error) {
	u, strips, err := s.samples()
	if err != nil {
		return nil, err
	}
	cols := len(u)
	if cols < 2 || s.closed && cols < 3 {
		return nil, fmt.Errorf("放样截面采样退化")
	}
	spans := len(s.interpolation.patches) / (len(s.breaks) - 1)
	divisions := min(24, 60000/(len(strips)*spans))
	if divisions < 8 {
		return nil, fmt.Errorf("自然放样细分过多，请减少截面或轮廓段")
	}
	profiles := make([][]Vec3, cols)
	smooth := true
	for _, sec := range s.sections {
		smooth = smooth && sec.smooth
		for k, t := range u {
			profiles[k] = append(profiles[k], sec.point(t))
		}
	}
	m := NewMesh()
	m.Faces = map[TopoID]FaceSurface{}
	var prev []Vec2
	base := s.sections[0].plane
	for i := range spans {
		face := make([]TopoID, len(strips))
		for k, strip := range strips {
			if smooth {
				strip = 0
			}
			name := TopoID(fmt.Sprintf("%s:skin:%d:%d", id, i, strip))
			face[k] = name
			if _, ok := m.Faces[name]; !ok {
				m.Faces[name] = FaceSurface{ID: name, FeatureID: id, Kind: SurfaceGeneral, Origin: profiles[k][i]}
			}
		}
		var rows [4][]Vec3
		for j := range rows {
			rows[j] = make([]Vec3, cols)
		}
		if s.interpolation.guided {
			for k, strip := range strips {
				lo, hi := s.breaks[strip], s.breaks[strip+1]
				patch := s.interpolation.patches[i*(len(s.breaks)-1)+strip]
				rail := patch.railAt((u[k] - lo) / (hi - lo))
				for j := range rows {
					rows[j][k] = rail[j]
				}
			}
		} else {
			for j, blend := range s.interpolation.basis[i] {
				for k, ps := range profiles {
					rows[j][k] = weightedLoftPoint(ps, blend)
				}
			}
		}
		for j := 0; j <= divisions; j++ {
			if j == 0 && i > 0 {
				continue
			}
			t := float64(j) / float64(divisions)
			r := 1 - t
			coef := [4]float64{r * r * r, 3 * r * r * t, 3 * r * t * t, t * t * t}
			off := len(m.Verts) - cols
			row := make([]Vec2, cols)
			for k := range cols {
				origin := rows[0][k]
				p := origin
				for b := 1; b < 4; b++ {
					p = p.Add(rows[b][k].Sub(origin).Scale(coef[b]))
				}
				if !isFiniteVec3(p) {
					return nil, fmt.Errorf("自然放样截面非有限")
				}
				row[k] = base.ToLocal(p)
				m.Verts = append(m.Verts, p)
			}
			if prev != nil {
				if err := validateRuledStrip(prev, row, s.closed); err != nil {
					return nil, fmt.Errorf("截面 %d 到 %d 的自然放样投影无效，%w", i+1, i+2, err)
				}
				for k, fid := range face {
					a, b := off+k, off+(k+1)%cols
					m.Tris = append(m.Tris, Tri{a, b, b + cols}, Tri{a, b + cols, a + cols})
					m.FaceIDs = append(m.FaceIDs, fid, fid)
				}
			}
			prev = row
		}
	}
	return m, nil
}

func (s *surfaceLoft) checkEndPlanes() error {
	if !s.closed {
		return fmt.Errorf("自然放样实体需要闭合单环截面")
	}
	base := s.sections[0].plane
	last := s.sections[len(s.sections)-1].plane
	dir := base.Normal().Scale(s.interpolation.direction)
	tip := last.Normal()
	if tip.Dot(dir) < 0 {
		tip = tip.Scale(-1)
	}
	cols := len(s.breaks) - 1
	// Keep all interior control points strictly between the two end
	// planes. This also protects slanted caps from clipping the skin.
	for i, p := range s.interpolation.patches {
		for k, q := range p.poles {
			if (i >= cols || k >= p.u.count) && q.p.Sub(base.Origin).Dot(dir) <= 1e-9 ||
				(i < len(s.interpolation.patches)-cols || k < (p.v.count-1)*p.u.count) && last.Origin.Sub(q.p).Dot(tip) <= 1e-9 {
				return fmt.Errorf("放样侧壁可能穿过端面，请减小倾角或调整截面")
			}
		}
	}
	return nil
}
