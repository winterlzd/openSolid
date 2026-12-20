package cad

import (
	"fmt"
	"math"
	"slices"
)

// SurfaceNetwork specifies either a rectangular grid of interpolation
// points in world coordinates or an ordered network of planar sketches.
// In sketch mode ProfileSketchIDs starts with UCount U curves followed
// by the V curves. In point mode Points[v][u] is an interpolated point,
// not a control pole. Each cell is a separate rational Bézier patch.
type SurfaceNetwork struct {
	UCount int           `json:"uCount,omitempty"`
	Points [][][]float64 `json:"points,omitempty"`
}

func (n *SurfaceNetwork) Clone() *SurfaceNetwork {
	if n == nil {
		return nil
	}
	cp := *n
	cp.Points = slices.Clone(n.Points)
	for j, row := range n.Points {
		cp.Points[j] = slices.Clone(row)
		for i, p := range row {
			cp.Points[j][i] = slices.Clone(p)
		}
	}
	return &cp
}

const maxNetworkLines = 8

// Return grid width (number of V curves) and height (number of U curves).
func (n *SurfaceNetwork) Size(profiles int) (int, int, error) {
	if n == nil {
		return 0, 0, fmt.Errorf("需要曲线网参数")
	}
	u, v := profiles-n.UCount, n.UCount
	if n.Points != nil {
		if n.UCount != 0 || profiles != 0 || len(n.Points) == 0 {
			return 0, 0, fmt.Errorf("点阵与 U/V 草图网不能混用，点阵不能为空")
		}
		u, v = len(n.Points[0]), len(n.Points)
	}
	if u < 2 || u > maxNetworkLines || v < 2 || v > maxNetworkLines {
		return 0, 0, fmt.Errorf("U、V 两向均需要 2–%d 条曲线或插值点", maxNetworkLines)
	}
	for j, row := range n.Points {
		if len(row) != u {
			return 0, 0, fmt.Errorf("插值点阵第 %d 行应有 %d 点", j+1, u)
		}
		for i, p := range row {
			if len(p) != 3 || !isFiniteVec3(V3(p[0], p[1], p[2])) || math.Max(math.Abs(p[0]), math.Max(math.Abs(p[1]), math.Abs(p[2]))) > 1e6 {
				return 0, 0, fmt.Errorf("插值点 (%d,%d) 需要范围 ±1000000 mm 内的三个坐标", i, j)
			}
		}
	}
	return u, v, nil
}

// The four rows are the Bernstein coefficients of all cardinal natural
// cubic splines restricted to interval [span, span+1]. For unit spacing
// solve d[i-1]+4d[i]+d[i+1]=3*(p[i+1]-p[i-1]) for the first derivatives.
// The end equations enforce zero second derivatives. Using cardinal
// data here keeps the same linear operator for every Cartesian component.
func naturalBasis(n, span int) [][]float64 {
	data := make([][]float64, 4)
	for i := range data {
		data[i] = make([]float64, n)
	}
	for c := range n {
		var y, d, s [maxNetworkLines]float64
		y[c] = 1
		s[0] = .5
		d[0] = 1.5 * (y[1] - y[0])
		for i := 1; i < n; i++ {
			diag, rhs := 2., 3*(y[i]-y[i-1])
			if i+1 < n {
				diag, rhs = 4, 3*(y[i+1]-y[i-1])
			}
			s[i] = 1 / (diag - s[i-1])
			d[i] = (rhs - d[i-1]) * s[i]
		}
		for i := n - 2; i >= 0; i-- {
			d[i] -= s[i] * d[i+1]
		}
		data[0][c] = y[span]
		data[1][c] = y[span] + d[span]/3
		data[2][c] = y[span+1] - d[span+1]/3
		data[3][c] = y[span+1]
	}
	return data
}

type networkAxisPole struct {
	w      float64
	basis  []float64
	curves []Vec3
}

// Multiply two polynomials in Bernstein form. Multiplication by the
// constant one in degree d elevates the original degree by d.
func bernsteinProduct(a, b []float64) []float64 {
	m, n := len(a)-1, len(b)-1
	r := make([]float64, m+n+1)
	for i, x := range a {
		for j, y := range b {
			r[i+j] += x * y * choose(m, i) * choose(n, j) / choose(m+n, i+j)
		}
	}
	return r
}

func networkInterval(count, span int, sections []surfaceSection) ([]networkAxisPole, error) {
	basis := naturalBasis(count, span)
	// Convert the curves and cubic blending functions to a common positive
	// denominator. Each distinct circular weight contributes degree two.
	// The OCCT exchange contract allows up to degree eight per direction.
	poles := make([][]surfacePole, len(sections))
	for i, s := range sections {
		e := s.segs[span]
		if e.kind == 1 && math.Abs(e.sweep) > math.Pi/2+1e-12 {
			return nil, fmt.Errorf("第 %d 条曲线第 %d 段的圆弧超过 90°，请在交点分段", i+1, span+1)
		}
		p := spanPoles(s, s.knots[span], s.knots[span+1])
		poles[i] = p
	}
	result, err := commonProfilePoles(poles, basis)
	if err != nil {
		return nil, fmt.Errorf("曲线网第 %d 跨，%w", span+1, err)
	}
	return result, nil
}

// Unify rational circular arcs and polynomial line or cubic sections
// without re-fitting. Gordon interpolation additionally requires the
// cubic cardinal functions over the common denominator. Natural lofts
// need only the section curves, leaving more degree for circular arcs.
func commonProfilePoles(poles [][]surfacePole, basis [][]float64) ([]networkAxisPole, error) {
	count := 0
	if len(basis) > 0 {
		count = len(basis[0])
	}
	polynomial := max(0, len(basis)-1)
	var weights []float64
	for _, p := range poles {
		if unitWeights(p) {
			polynomial = max(polynomial, len(p)-1)
		} else if len(p) != 3 || p[0].w != 1 || p[2].w != 1 {
			return nil, fmt.Errorf("截面含不支持的有理曲线")
		} else if !slices.Contains(weights, p[1].w) {
			weights = append(weights, p[1].w)
		}
	}
	if 2*len(weights)+polynomial > 8 {
		return nil, fmt.Errorf("不同圆弧权重使公共次数超过 8，请拆分曲线或使用相同弧角")
	}
	denom := func(skip float64) []float64 {
		w := []float64{1}
		for _, x := range weights {
			if x != skip {
				w = bernsteinProduct(w, []float64{1, x, 1})
			}
		}
		return w
	}
	common := denom(1)
	w := bernsteinProduct(common, slices.Repeat([]float64{1}, polynomial+1))
	out := make([]networkAxisPole, len(w))
	for k, h := range w {
		out[k] = networkAxisPole{h, make([]float64, count), make([]Vec3, len(poles))}
	}
	for i := range count {
		c := bernsteinProduct(common, []float64{basis[0][i], basis[1][i], basis[2][i], basis[3][i]})
		for k, x := range c {
			out[k].basis[i] = x / w[k]
		}
	}
	for i, p := range poles {
		q := common
		if !unitWeights(p) {
			q = denom(p[1].w)
		}
		degree := len(q) + len(p) - 2
		for degree < len(w)-1 {
			q = bernsteinProduct(q, []float64{1, 1})
			degree++
		}
		// Keep positions relative to a nearby point until division by W.
		origin := p[0].p
		for j, a := range p {
			for h, z := range q {
				k := j + h
				f := a.w * z * choose(len(p)-1, j) * choose(len(q)-1, h) / (w[k] * choose(degree, k))
				out[k].curves[i] = out[k].curves[i].Add(a.p.Sub(origin).Scale(f))
			}
		}
		for k := range out {
			out[k].curves[i] = origin.Add(out[k].curves[i])
		}
	}
	return out, nil
}

func reverseNetworkSection(s *surfaceSection) {
	s.segs = reverseExactLoop(s.segs)
	s.parameterize(true)
}

func orientNetwork(us, vs []surfaceSection) ([][]Vec3, error) {
	// The order of profiles provides both families' indexing. Only their
	// individual directions may be flipped. Never project a crossing.
	const tol = 1e-8
	a, b := &us[0], &vs[0]
	corner := -1
	for i := range 4 {
		if a.point(float64(i&1)).Dist(b.point(float64(i>>1))) <= tol {
			if corner >= 0 {
				return nil, fmt.Errorf("U1、V1 的起始交点不唯一")
			}
			corner = i
		}
	}
	if corner < 0 {
		return nil, fmt.Errorf("U1、V1 必须共用一个端点")
	}
	if corner&1 != 0 {
		reverseNetworkSection(a)
	}
	if corner&2 != 0 {
		reverseNetworkSection(b)
	}
	align := func(family []surfaceSection, guide *surfaceSection) {
		for i := 1; i < len(family); i++ {
			p := guide.point(guide.knots[i])
			if p.Dist(family[i].point(0)) > tol && p.Dist(family[i].point(1)) <= tol {
				reverseNetworkSection(&family[i])
			}
		}
	}
	align(us, b)
	align(vs, a)
	grid := make([][]Vec3, len(us))
	for j, u := range us {
		grid[j] = make([]Vec3, len(vs))
		for i, v := range vs {
			p, q := u.point(u.knots[i]), v.point(v.knots[j])
			if gap := p.Dist(q); !isFinite(gap) || gap > tol {
				return nil, fmt.Errorf("U%d 与 V%d 在对应分段点相差 %.6g mm，请校正交点或曲线顺序", j+1, i+1, gap)
			}
			grid[j][i] = p.Add(q).Scale(.5)
		}
	}
	return grid, nil
}

// For each patch S = L_v(C) + L_u(D) - L_u L_v(P). Subtracting the
// tensor interpolant of the intersections P avoids double counting the
// grid. Restriction to any grid line reproduces its entire input curve.
// Without sketch curves the result is the natural cubic tensor interpolant.
func networkPatch(xs, ys []networkAxisPole, grid [][]Vec3) (splinePatch, error) {
	p := bezierPatch(len(xs), len(ys))
	o := grid[0][0]
	for _, y := range ys {
		for _, x := range xs {
			var value Vec3
			for j, row := range grid {
				for i, q := range row {
					value = value.Add(q.Sub(o).Scale(x.basis[i] * y.basis[j]))
				}
			}
			if len(x.curves) > 0 {
				value = value.Scale(-1)
				for j, q := range x.curves {
					value = value.Add(q.Sub(o).Scale(y.basis[j]))
				}
				for i, q := range y.curves {
					value = value.Add(q.Sub(o).Scale(x.basis[i]))
				}
			}
			p.poles = append(p.poles, surfacePole{o.Add(value), x.w * y.w})
		}
	}
	// Include the corners of every constituent patch, even on the side of
	// a crease which is not used for drawing the shared mesh vertex.
	for _, u := range []float64{0, 1} {
		for _, v := range []float64{0, 1} {
			if _, err := p.at(u, v); err != nil {
				return splinePatch{}, err
			}
		}
	}
	return p, nil
}

func (d *Document) networkPatches(f *Feature) ([]splinePatch, error) {
	nu, nv, err := f.Network.Size(len(f.ProfileSketchIDs))
	if err != nil {
		return nil, err
	}
	var grid [][]Vec3
	var us, vs []surfaceSection
	if f.Network.Points != nil {
		grid = make([][]Vec3, nv)
		for j, row := range f.Network.Points {
			for _, q := range row {
				grid[j] = append(grid[j], V3(q[0], q[1], q[2]))
			}
		}
	} else {
		for i, id := range f.ProfileSketchIDs {
			s, err := makePatchSection(d.Sketch(id), true)
			if err != nil {
				return nil, fmt.Errorf("第 %d 条网格曲线：%w", i+1, err)
			}
			need := nu - 1
			if i >= nv {
				need = nv - 1
			}
			if s.closed || s.approx || len(s.segs) != need {
				return nil, fmt.Errorf("第 %d 条曲线需要 %d 段开放的直线、圆弧或三次样条，以相交位置分段", i+1, need)
			}
			s.parameterize(true)
			if i < nv {
				us = append(us, s)
			} else {
				vs = append(vs, s)
			}
		}
		grid, err = orientNetwork(us, vs)
		if err != nil {
			return nil, err
		}
	}
	xs := make([][]networkAxisPole, nu-1)
	for i := range xs {
		xs[i], err = networkInterval(nu, i, us)
		if err != nil {
			return nil, fmt.Errorf("U 向：%w", err)
		}
	}
	patches := make([]splinePatch, 0, (nu-1)*(nv-1))
	for j := range nv - 1 {
		y, err := networkInterval(nv, j, vs)
		if err != nil {
			return nil, fmt.Errorf("V 向：%w", err)
		}
		for i, x := range xs {
			p, err := networkPatch(x, y, grid)
			if err != nil {
				return nil, fmt.Errorf("曲线网第 (%d,%d) 片：%w", i+1, j+1, err)
			}
			patches = append(patches, p)
		}
	}
	return patches, nil
}

func networkSamples(n int) []float64 {
	total := n * max(12, (48+n-1)/n)
	vals := make([]float64, total+1)
	for i := range vals {
		vals[i] = float64(i) / float64(total)
	}
	return vals
}

func (d *Document) networkMesh(f *Feature) (*Mesh, error) {
	patches, err := d.networkPatches(f)
	if err != nil {
		return nil, err
	}
	nu, nv, _ := f.Network.Size(len(f.ProfileSketchIDs))
	nu--
	nv--
	at := func(u, v float64) (SurfaceEvaluation, error) {
		// Round once before both indexing and subtracting the patch origin.
		// A fused multiply-subtract can otherwise yield a negative local
		// coordinate at a seam even though (1/3)*3 rounds to exactly 1.
		a, b := float64(u*float64(nu)), float64(v*float64(nv))
		i, j := min(int(a), nu-1), min(int(b), nv-1)
		return patches[j*nu+i].at(a-float64(i), b-float64(j))
	}
	return regularSheetMesh(f.ID, "network", networkSamples(nu), networkSamples(nv), at)
}
