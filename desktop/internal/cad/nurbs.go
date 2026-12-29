package cad

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

// SurfaceNet describes a non-periodic tensor-product NURBS sheet in model
// space. Points are V rows of [x,y,z] or [x,y,z,w], with U varying fastest.
// User coordinates are Euclidean, never pre-multiplied by the weight.
// Omitted knots select the open uniform vector for the requested degree.
type SurfaceNet struct {
	phaseTurns [2]int
	axialTurns [2]int
	nativeGaps [2]float64
	// Derived on rebuild. Never trust seam diagnostics from a saved file.
	trimChecks        *SurfaceSeamCheck
	trimCorners       int
	trimBlocks        int
	trimKnots         [2]int
	periodicFragments [2]int
	trimRemapped      bool
	TrimChains        []TrimChain   `json:"trimChains,omitempty"`
	DegreeU           int           `json:"degreeU"`
	DegreeV           int           `json:"degreeV"`
	KnotsU            []float64     `json:"knotsU,omitempty"`
	KnotsV            []float64     `json:"knotsV,omitempty"`
	Points            [][][]float64 `json:"points"`
}

// SupportKnotCounts reports the crossings found during the last fit.
func (n *SurfaceNet) SupportKnotCounts() [2]int { return n.trimKnots }

func (n *SurfaceNet) PeriodicFragmentCounts() [2]int { return n.periodicFragments }
func (n *SurfaceNet) PhaseTurnCounts() [2]int        { return n.phaseTurns }
func (n *SurfaceNet) AxialTurnCounts() [2]int        { return n.axialTurns }
func (n *SurfaceNet) NativeEdgeGaps() [2]float64     { return n.nativeGaps }

// Undo can restore a serialized feature alongside a reused build. The
// active build owns diagnostics, which never come from document JSON.
func (n *SurfaceNet) RestoreTrimCounts(s *SurfaceBody) {
	if n != nil && len(n.TrimChains) == 2 && s != nil {
		n.trimKnots, n.periodicFragments = s.TrimKnots, s.TrimFragments
		n.phaseTurns = s.TrimTurns
		n.axialTurns = s.TrimAxialTurns
		n.nativeGaps = s.TrimNativeGaps
	}
}

func (n *SurfaceNet) Clone() *SurfaceNet {
	if n == nil {
		return nil
	}
	cp := *n
	cp.TrimChains = slices.Clone(n.TrimChains)
	for i := range cp.TrimChains {
		cp.TrimChains[i].Edges = slices.Clone(n.TrimChains[i].Edges)
	}
	cp.KnotsU, cp.KnotsV = slices.Clone(n.KnotsU), slices.Clone(n.KnotsV)
	cp.Points = make([][][]float64, len(n.Points))
	for y, row := range n.Points {
		cp.Points[y] = make([][]float64, len(row))
		for x, p := range row {
			cp.Points[y][x] = slices.Clone(p)
		}
	}
	return &cp
}

type splineAxis struct {
	degree, count int
	knots         []float64
}
type surfacePole struct {
	p Vec3
	w float64
}
type splinePatch struct {
	u, v  splineAxis
	poles []surfacePole
}

func uniformKnots(degree, count int) []float64 {
	k := make([]float64, count+degree+1)
	for i := degree + 1; i < count; i++ {
		k[i] = float64(i-degree) / float64(count-degree)
	}
	for i := count; i < len(k); i++ {
		k[i] = 1
	}
	return k
}

func newSplineAxis(name string, degree, count int, knots []float64) (splineAxis, error) {
	if degree < 1 || degree > 8 || count <= degree || count > 64 {
		return splineAxis{}, fmt.Errorf("%s 向次数须为 1–8，控制点数须大于次数且最多 64", name)
	}
	if len(knots) == 0 {
		knots = uniformKnots(degree, count)
	}
	if len(knots) != count+degree+1 {
		return splineAxis{}, fmt.Errorf("%s 向节点向量长度应为 %d（控制点数 + 次数 + 1）", name, count+degree+1)
	}
	run := 0
	for i, t := range knots {
		if !isFinite(t) || i <= degree && t != 0 || i >= count && t != 1 || i > degree && i < count && (t <= 0 || t >= 1) {
			return splineAxis{}, fmt.Errorf("%s 向节点向量须夹持于 0 和 1，端点重复次数为 %d", name, degree+1)
		}
		if i == 0 || knots[i-1] != t {
			if i > 0 && t-knots[i-1] < 1e-10 {
				return splineAxis{}, fmt.Errorf("%s 向节点须非降序且非零区间不得过小", name)
			}
			run = 1
		} else {
			run++
			if run > degree && i > degree && i < count {
				return splineAxis{}, fmt.Errorf("%s 向内部节点重复度超过次数", name)
			}
		}
	}
	return splineAxis{degree, count, knots}, nil
}

func (n *SurfaceNet) patch() (splinePatch, error) {
	var p splinePatch
	if n == nil || len(n.Points) < 2 || len(n.Points) > 64 {
		return p, fmt.Errorf("NURBS 曲面需要 2–64 行控制点")
	}
	nv, nu := len(n.Points), len(n.Points[0])
	if nu > 64 || nu*nv > 1024 {
		return p, fmt.Errorf("NURBS 曲面最多 64 列、1024 个控制点")
	}
	var err error
	if p.u, err = newSplineAxis("U", n.DegreeU, nu, n.KnotsU); err != nil {
		return p, err
	}
	if p.v, err = newSplineAxis("V", n.DegreeV, nv, n.KnotsV); err != nil {
		return p, err
	}
	p.poles = make([]surfacePole, 0, nu*nv)
	for y, row := range n.Points {
		if len(row) != nu {
			return p, fmt.Errorf("控制网第 %d 行应有 %d 个点", y+1, nu)
		}
		for x, a := range row {
			if len(a) != 3 && len(a) != 4 {
				return p, fmt.Errorf("第 %d 行第 %d 列应为 [x,y,z] 或 [x,y,z,w]", y+1, x+1)
			}
			w := 1.
			if len(a) == 4 {
				w = a[3]
			}
			q := V3(a[0], a[1], a[2])
			if !isFiniteVec3(q) || q.Len() > 1e7 || !isFinite(w) || w < 1e-6 || w > 1e6 {
				return p, fmt.Errorf("第 %d 行第 %d 列坐标无效或权重不在 10⁻⁶ 至 10⁶ 内", y+1, x+1)
			}
			p.poles = append(p.poles, surfacePole{q, w})
		}
	}
	return p, nil
}

// Cox–de Boor recurrence with the first two derivatives propagated
// through the same affine factors. At internal knots take the right
// derivative, and at the final endpoint take the left derivative.
type basisJet struct{ value, first, second float64 }

func (a splineAxis) basis(t float64) (int, [9]basisJet) {
	span := min(a.count-1, sort.Search(a.count, func(i int) bool { return a.knots[i] > t })-1)
	var result [9]basisJet
	result[0].value = 1
	for j := 1; j <= a.degree; j++ {
		var carry basisJet
		for k := 0; k < j; k++ {
			lo, hi := a.knots[span+1-j+k], a.knots[span+1+k]
			s := 1 / (hi - lo)
			x := (t - lo) * s
			q := result[k]
			b := basisJet{q.value * x, q.first*x + q.value*s, q.second*x + 2*q.first*s}
			result[k] = basisJet{carry.value + q.value - b.value, carry.first + q.first - b.first, carry.second + q.second - b.second}
			carry = b
		}
		result[j] = carry
	}
	return span - a.degree, result
}

// SurfaceEvaluation uses model millimetres. The normal follows U cross V.
// Gaussian curvature is in mm^-2, signed mean curvature in mm^-1.
type SurfaceEvaluation struct {
	Point    Vec3    `json:"point"`
	Normal   Vec3    `json:"normal"`
	DU       Vec3    `json:"du"`
	DV       Vec3    `json:"dv"`
	Gaussian float64 `json:"gaussianCurvature"`
	Mean     float64 `json:"meanCurvature"`
}

func (p splinePatch) at(u, v float64) (SurfaceEvaluation, error) {
	return p.differential(u, v, nil)
}

func (p splinePatch) differential(u, v float64, second *[3]Vec3) (SurfaceEvaluation, error) {
	if !(u >= 0 && u <= 1 && v >= 0 && v <= 1) {
		return SurfaceEvaluation{}, fmt.Errorf("曲面参数 U 和 V 必须位于 [0,1]")
	}
	x0, a := p.u.basis(u)
	y0, b := p.v.basis(v)
	// Working relative to the first active pole avoids cancellation
	// in derivatives on parts translated far from the model origin.
	o := p.poles[y0*p.u.count+x0].p
	var h [6]Vec3
	var w [6]float64
	for j := 0; j <= p.v.degree; j++ {
		for i := 0; i <= p.u.degree; i++ {
			q := p.poles[(y0+j)*p.u.count+x0+i]
			s, t := a[i], b[j]
			for k, f := range [6]float64{s.value * t.value, s.first * t.value, s.value * t.first, s.second * t.value, s.first * t.first, s.value * t.second} {
				d := f * q.w
				w[k] += d
				h[k] = h[k].Add(q.p.Sub(o).Scale(d))
			}
		}
	}
	inv := 1 / w[0]
	// At a Bezier end take second differences within each row before
	// blending across the strip. Large transverse offsets otherwise
	// contaminate the curvature of very short longitudinal intervals.
	if second != nil && (u == 0 || u == 1) && p.u.count == p.u.degree+1 && p.u.degree >= 2 {
		var uu Vec3
		unit := true
		for j := 0; j <= p.v.degree; j++ {
			i := (y0 + j) * p.u.count
			if u == 1 {
				i += p.u.degree - 2
			}
			l, m, r := p.poles[i], p.poles[i+1], p.poles[i+2]
			unit = unit && l.w == 1 && m.w == 1 && r.w == 1
			uu = uu.Add(l.p.Sub(m.p).Add(r.p.Sub(m.p)).Scale(b[j].value))
		}
		if unit {
			h[3] = uu.Scale(float64(p.u.degree * (p.u.degree - 1)))
			w[3] = 0
		}
	}
	x := h[0].Scale(inv)
	du := h[1].Sub(x.Scale(w[1])).Scale(inv)
	dv := h[2].Sub(x.Scale(w[2])).Scale(inv)
	n := du.Cross(dv)
	jac := n.Len()
	if !isFinite(jac) || jac <= 1e-12 || jac <= du.Len()*dv.Len()*1e-10 {
		return SurfaceEvaluation{}, fmt.Errorf("曲面在 U=%.6g V=%.6g 处退化", u, v)
	}
	n = n.Scale(1 / jac)
	duu := h[3].Sub(x.Scale(w[3])).Sub(du.Scale(2 * w[1])).Scale(inv)
	duv := h[4].Sub(x.Scale(w[4])).Sub(du.Scale(w[2])).Sub(dv.Scale(w[1])).Scale(inv)
	dvv := h[5].Sub(x.Scale(w[5])).Sub(dv.Scale(2 * w[2])).Scale(inv)
	if second != nil {
		*second = [3]Vec3{duu, duv, dvv}
	}
	l, m, r := duu.Dot(n), duv.Dot(n), dvv.Dot(n)
	g := (l*r - m*m) / (jac * jac)
	mean := (l*dv.Dot(dv) + r*du.Dot(du) - 2*m*du.Dot(dv)) / (2 * jac * jac)
	if !isFiniteVec3(x) || !isFinite(g) || !isFinite(mean) {
		return SurfaceEvaluation{}, fmt.Errorf("曲面微分量超出有效范围")
	}
	return SurfaceEvaluation{x.Add(o), n, du, dv, g, mean}, nil
}

// Emit exact control geometry. A tensor-product Bézier patch is a single
// clamped span. The worker rechecks knot multiplicities, bounds, topology
// and sewing, and builds the B-Rep before applying ordered trims.
func encodeSplineSheet(patches []splinePatch, loops, cuts int) ([]float64, error) {
	if len(patches) < 1 || len(patches) > SheetPatchLimit || loops < 1 || loops > 2 {
		return nil, fmt.Errorf("精确曲面需要 1–16384 个曲面片和 1–2 个边界环")
	}
	v := []float64{6, float64(len(patches)), float64(loops), float64(cuts)}
	for _, p := range patches {
		v = append(v, float64(p.u.degree), float64(p.v.degree), float64(p.u.count), float64(p.v.count))
		v = append(v, p.u.knots...)
		v = append(v, p.v.knots...)
		for _, q := range p.poles {
			v = append(v, q.p.X, q.p.Y, q.p.Z, q.w)
		}
		if len(v) > SheetParameterLimit {
			return nil, fmt.Errorf("精确曲面控制网超出容量")
		}
	}
	return v, nil
}

// Include every distinct knot in the display. Each span gets interior
// samples even when it occupies a very small portion of the parameter range.
func (a splineAxis) samples() []float64 {
	ts := []float64{0}
	for i := a.degree; i < a.count; i++ {
		lo, hi := a.knots[i], a.knots[i+1]
		if lo == hi {
			continue
		}
		n := max(3, int(math.Ceil(48*(hi-lo))))
		for j := 1; j < n; j++ {
			ts = append(ts, lo+(hi-lo)*float64(j)/float64(n))
		}
		ts = append(ts, hi)
	}
	return ts
}

// Seek a direction having positive dot product with every sampled unit
// normal. A steep height field can be regular even when opposite corners
// face away from the center normal. Start with the normal at the center.
// When it fails, take the point nearest the origin on the segment between
// the current convex combination and its worst supporting normal (the
// Frank-Wolfe step for minimum norm in the convex hull). This search is
// invariant under rigid transforms. Only accept a verified separator.
func projectionDirection(start Vec3, normals []Vec3) (Vec3, bool) {
	q := start
	for range 64 {
		length := q.Len()
		if length < 1e-10 {
			return Vec3{}, false
		}
		least, worst := math.Inf(1), Vec3{}
		for _, n := range normals {
			if dot := q.Dot(n); dot < least {
				least, worst = dot, n
			}
		}
		if least > 1e-8*length {
			return q.Scale(1 / length), true
		}
		delta := worst.Sub(q)
		d2 := delta.Dot(delta)
		if d2 < 1e-20 {
			return Vec3{}, false
		}
		q = q.Add(delta.Scale(min(1., max(0., -q.Dot(delta)/d2))))
	}
	return Vec3{}, false
}

// A simple global projection is a fast sufficient test. Wrapped sheets
// instead need overlapping local charts and a global intersection test.
func (p splinePatch) mesh(id string) (*Mesh, error) {
	if p.closedV() && !p.closedU() {
		return p.transposed().mesh(id)
	}
	if p.closedU() {
		u := p.u.samples()
		return checkedSheetMesh(id, "nurbs", u, p.v.samples(), u, u, p.at, true, nil)
	}
	return regularSheetMesh(id, "nurbs", p.u.samples(), p.v.samples(), p.at)
}

func (p splinePatch) closedV() bool {
	return p.v.count > p.v.degree+1 && slices.Equal(p.poles[:p.u.count], p.poles[len(p.poles)-p.u.count:])
}

func (p splinePatch) transposed() splinePatch {
	q := splinePatch{p.v, p.u, make([]surfacePole, len(p.poles))}
	for j := range p.v.count {
		for i := range p.u.count {
			q.poles[i*p.v.count+j] = p.poles[j*p.u.count+i]
		}
	}
	return q
}

func (p splinePatch) closedU() bool {
	if p.u.count <= p.u.degree+1 {
		return false
	}
	for j := range p.v.count {
		if p.poles[j*p.u.count] != p.poles[(j+1)*p.u.count-1] {
			return false
		}
	}
	return true
}

func regularSheetMesh(id, kind string, u, v []float64, at func(float64, float64) (SurfaceEvaluation, error)) (*Mesh, error) {
	return variableSheetMesh(id, kind, u, v, u, u, at)
}

// Keep both boundary polylines identical to the source sheets even if
// they use different knot vectors, degrees, or a different number of
// network cells. This only affects preview. The exchange worker always
// receives the rational patches, never sampled boundary points.
func variableSheetMesh(id, kind string, u, v, first, last []float64, at func(float64, float64) (SurfaceEvaluation, error)) (*Mesh, error) {
	return checkedSheetMesh(id, kind, u, v, first, last, at, false, nil)
}

func checkedSheetMesh(id, kind string, u, v, first, last []float64, at func(float64, float64) (SurfaceEvaluation, error), periodic bool, check *string) (*Mesh, error) {
	center, err := at(.5, .5)
	if err != nil {
		return nil, err
	}
	m := NewMesh()
	normals := make([]Vec3, 0, 3*len(u)*len(v))
	start := make([]int, len(v)+1)
	var prev []float64
	var seamNormals []Vec3
	for j, t := range v {
		row := u
		if j == 0 {
			row = first
		} else if j == len(v)-1 {
			row = last
		}
		start[j] = len(m.Verts)
		for k, s := range row {
			q, err := at(s, t)
			if err != nil {
				return nil, err
			}
			// Keep the terminal parameter for stitching, but alias its vertex
			// to the start. Both one-sided normals constrain this vertex star.
			if periodic && k == len(row)-1 {
				if k < 3 || q.Point.Dist(m.Verts[start[j]]) > 1e-7 {
					return nil, fmt.Errorf("周期混接接缝未闭合")
				}
				seamNormals = append(seamNormals, q.Normal)
				continue
			}
			normals = append(normals, q.Normal)
			m.Verts = append(m.Verts, q.Point)
		}
		if j > 0 {
			stitchSheetRows(m, start[j-1], start[j], prev, row, periodic)
		}
		prev = row
	}
	start[len(v)] = len(m.Verts)
	for _, tri := range m.Tris {
		o := m.Verts[tri[0]]
		area := m.Verts[tri[1]].Sub(o).Cross(m.Verts[tri[2]].Sub(o))
		length := area.Len()
		if length <= surfaceAreaTol || !isFinite(length) {
			return nil, fmt.Errorf("NURBS 曲面折叠或控制点退化")
		}
		normals = append(normals, area.Scale(1/length))
	}
	if periodic || !simpleSheetProjection(m, center, normals, start, first, v) {
		// Interpolation grids require a single-valued projected chart.
		// Offset validation also relies on that stronger invariant. A locally
		// embedded surface alone does not establish either condition.
		if kind != "nurbs" && kind != "bridge" {
			return nil, fmt.Errorf("曲面网格折回或投影边界交叉")
		}
		if err := validateSheetCharts(m, normals, start, seamNormals); err != nil {
			return nil, err
		}
		if check != nil {
			*check = "localChartsBVH"
			if periodic {
				*check = "periodicChartsBVH"
			}
		}
	} else if check != nil {
		*check = "simpleProjection"
	}
	fid := makeFaceID(id, kind)
	m.Faces = map[TopoID]FaceSurface{fid: {ID: fid, FeatureID: id, Kind: SurfaceGeneral, Origin: m.Verts[0]}}
	m.FaceIDs = slices.Repeat([]TopoID{fid}, len(m.Tris))
	return m, nil
}

func simpleSheetProjection(m *Mesh, center SurfaceEvaluation, normals []Vec3, start []int, first, v []float64) bool {
	dir, ok := projectionDirection(center.Normal, normals)
	if !ok {
		return false
	}
	frame := PlaneFromNormal(center.Point, dir)
	var rim []Vec2
	add := func(i int) {
		rim = append(rim, frame.ToLocal(m.Verts[i]))
	}
	for i := 0; i < len(first)-1; i++ {
		add(i)
	}
	for j := 1; j < len(v); j++ {
		add(start[j] - 1)
	}
	for i := len(m.Verts) - 1; i > start[len(v)-1]; i-- {
		add(i)
	}
	for j := len(v) - 1; j > 0; j-- {
		add(start[j])
	}
	return validateRuledStrip(rim, rim, true) == nil
}

// For a closed strip the last parameter aliases the first vertex.
// Keep the extra parameter in each row for comparing interval lengths.
func stitchSheetRows(m *Mesh, base, next int, prev, row []float64, closed bool) {
	for a, b := 0, 0; a+1 < len(prev) || b+1 < len(row); {
		// Take the shorter diagonal in parameter space. Equal
		// intervals retain the original regular-grid winding.
		i, k := base+a, next+b
		ia, kb := i+1, k+1
		if closed {
			if a == len(prev)-1 {
				i = base
			}
			if b == len(row)-1 {
				k = next
			}
			if a+1 == len(prev)-1 {
				ia = base
			}
			if b+1 == len(row)-1 {
				kb = next
			}
		}
		if a+1 < len(prev) && b+1 < len(row) && math.Abs(prev[a]-row[b]) < 1e-14 && math.Abs(prev[a+1]-row[b+1]) < 1e-14 {
			m.Tris = append(m.Tris, Tri{i, ia, kb}, Tri{i, kb, k})
			a++
			b++
		} else if b+1 == len(row) || a+1 < len(prev) && prev[a+1]+prev[a] < row[b+1]+row[b] {
			m.Tris = append(m.Tris, Tri{i, ia, k})
			a++
		} else {
			m.Tris = append(m.Tris, Tri{i, kb, k})
			b++
		}
	}
}

// InsertKnot refines the control net without moving any point on the sheet.
// Boehm's algorithm is applied to every row/column in homogeneous space.
// Only the Euclidean coordinates and weights are stored in the document.
func (n *SurfaceNet) InsertKnot(axis string, t float64) (*SurfaceNet, error) {
	p, err := n.patch()
	if err != nil {
		return nil, err
	}
	vertical := axis == "V" || axis == "v"
	if !vertical && axis != "U" && axis != "u" {
		return nil, fmt.Errorf("细分方向应为 U 或 V")
	}
	a := p.u
	nu, nv := p.u.count, p.v.count
	if vertical {
		a = p.v
		nv++
	} else {
		nu++
	}
	if !(t > 0 && t < 1) {
		return nil, fmt.Errorf("只能插入 (0,1) 内的节点")
	}
	if nu*nv > 1024 || a.count >= 64 {
		return nil, fmt.Errorf("节点插入将超出控制网容量")
	}
	k := sort.Search(len(a.knots), func(i int) bool { return a.knots[i] > t }) - 1
	m := 0
	for a.knots[k-m] == t {
		m++
	}
	if m >= a.degree {
		return nil, fmt.Errorf("该节点的重复度已达到次数")
	}
	knots := slices.Insert(slices.Clone(a.knots), k+1, t)
	if _, err := newSplineAxis(axis, a.degree, a.count+1, knots); err != nil {
		return nil, err
	}
	out := &SurfaceNet{DegreeU: n.DegreeU, DegreeV: n.DegreeV, Points: make([][][]float64, nv)}
	if vertical {
		out.KnotsU = slices.Clone(n.KnotsU)
		out.KnotsV = knots
	} else {
		out.KnotsV = slices.Clone(n.KnotsV)
		out.KnotsU = knots
	}
	for v := range nv {
		out.Points[v] = make([][]float64, nu)
		for u := range nu {
			i, start, stride := u, v*p.u.count, 1
			if vertical {
				i, start, stride = v, u, p.u.count
			}
			var q surfacePole
			switch {
			case i <= k-a.degree:
				q = p.poles[start+i*stride]
			case i > k-m:
				q = p.poles[start+(i-1)*stride]
			default:
				x, y := p.poles[start+(i-1)*stride], p.poles[start+i*stride]
				alpha := (t - a.knots[i]) / (a.knots[i+a.degree] - a.knots[i])
				q.w = x.w + alpha*(y.w-x.w)
				q.p = surfaceBlend(x.p, y.p, y.w*alpha/q.w)
			}
			pole := []float64{q.p.X, q.p.Y, q.p.Z}
			if q.w != 1 {
				pole = append(pole, q.w)
			}
			out.Points[v][u] = pole
		}
	}
	return out, nil
}
