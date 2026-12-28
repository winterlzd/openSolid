package cad

import (
	"fmt"
	"math"
)

// FaceRef names a planar or curved model face by persistent TopoID + point + normal.
type FaceRef struct {
	SurfaceKind SurfaceKind `json:"surfaceKind,omitempty"`
	TopoID      TopoID      `json:"topoId,omitempty"`
	Point       Vec3        `json:"point"`
	Normal      Vec3        `json:"normal"`
}

// PlanarFace is one planar face of a mesh: its plane and how much surface it covers.
type PlanarFace struct {
	TopoID TopoID
	Normal Vec3
	W      float64
	Area   float64
	Center Vec3
}

// PlanarFaces groups coplanar triangles into faces.
func (m *Mesh) PlanarFaces() []PlanarFace {
	if len(m.Tris) == 0 {
		return nil
	}
	diag := m.diagonal()
	cosTol := math.Cos(1.5 * math.Pi / 180)
	distTol := 1e-3 * math.Max(diag, 1)

	type group struct {
		fid  TopoID
		n    Vec3
		w    float64
		area float64
		sum  Vec3
	}
	var groups []group
	for ti, t := range m.Tris {
		p, q, r := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
		cr := q.Sub(p).Cross(r.Sub(p))
		area := cr.Len() / 2
		if area < 1e-12 {
			continue
		}
		n := cr.Unit()
		w := n.Dot(p)
		centroid := p.Add(q).Add(r).Scale(1.0 / 3.0)
		var fid TopoID
		if ti < len(m.FaceIDs) {
			fid = m.FaceIDs[ti]
		}
		merged := false
		for i := range groups {
			g := &groups[i]
			if g.n.Dot(n) > cosTol && math.Abs(w-g.w) <= distTol && (fid == "" || g.fid == "" || fid == g.fid) {
				g.area += area
				g.sum = g.sum.Add(centroid.Scale(area))
				merged = true
				break
			}
		}
		if merged {
			continue
		}
		groups = append(groups, group{fid: fid, n: n, w: w, area: area, sum: centroid.Scale(area)})
	}
	out := make([]PlanarFace, 0, len(groups))
	for _, g := range groups {
		if g.area <= 0 {
			continue
		}
		out = append(out, PlanarFace{TopoID: g.fid, Normal: g.n, W: g.w, Area: g.area, Center: g.sum.Scale(1 / g.area)})
	}
	return out
}

func (m *Mesh) diagonal() float64 {
	if len(m.Verts) == 0 {
		return 0
	}
	min, max := m.Bounds()
	return max.Sub(min).Len()
}

// ShellOptions configures inward/outward and multi-thickness shelling.
type ShellOptions struct {
	FeatureID     string             `json:"featureId,omitempty"`
	Thickness     float64            `json:"thickness"`
	Outward       bool               `json:"outward,omitempty"`
	RemovedFaces  []FaceRef          `json:"removedFaces,omitempty"`
	FaceThickness map[TopoID]float64 `json:"faceThickness,omitempty"`
}

// ShellMesh hollows a body (convex OR concave!) to a uniform wall thickness,
// removing the picked faces as SolidWorks' Shell does.
func ShellMesh(body *Mesh, thickness float64, removed []FaceRef) (*Mesh, *Mesh, error) {
	return ShellMeshEx(body, ShellOptions{
		Thickness:    thickness,
		RemovedFaces: removed,
	})
}

type planeEq struct {
	n Vec3
	d float64
}

func appendUniquePlane(list []planeEq, eq planeEq) []planeEq {
	for _, ex := range list {
		if ex.n.Dot(eq.n) > 0.998 && math.Abs(ex.d-eq.d) < 1e-4 {
			return list
		}
	}
	return append(list, eq)
}

// ShellMeshEx hollows an arbitrary (convex or concave) closed body with support
// for inward/outward direction and per-face multi-thickness overrides.
func ShellMeshEx(body *Mesh, opts ShellOptions) (*Mesh, *Mesh, error) {
	thickness := opts.Thickness
	if !isFinite(thickness) || thickness <= 0 {
		return nil, nil, fmt.Errorf("壁厚必须大于 0")
	}
	for fid, custom := range opts.FaceThickness {
		if !isFinite(custom) || custom <= 0 {
			return nil, nil, fmt.Errorf("面 %s 的自定义壁厚必须大于 0", fid)
		}
	}
	if body == nil || len(body.Tris) == 0 {
		return nil, nil, fmt.Errorf("抽壳需要已有实体")
	}
	diag := body.diagonal()
	if diag < 1e-6 {
		return nil, nil, fmt.Errorf("实体尺寸过小，无法抽壳")
	}

	src := body.Weld(1e-6)
	src.Orient()
	src.EnsureTopology("shell")
	tess := src.BuildTessellation("shell")
	if len(tess.FaceGroups) == 0 {
		return nil, nil, fmt.Errorf("实体没有可识别的表面")
	}

	tol := 2e-3 * diag
	removedMap := make(map[TopoID]bool)
	for _, ref := range opts.RemovedFaces {
		n := ref.Normal.Unit()
		if n.Len() < 0.5 && ref.TopoID == "" {
			return nil, nil, fmt.Errorf("要移除的面没有有效法向")
		}
		matched := false
		if ref.TopoID != "" {
			for _, fg := range tess.FaceGroups {
				if fg.ID == ref.TopoID {
					if matched || fg.Disconnected || ref.SurfaceKind != "" && ref.SurfaceKind != fg.SurfaceKind {
						return nil, nil, fmt.Errorf("抽壳面 %s 已分裂、类型改变或有多个匹配", ref.TopoID)
					}
					removedMap[fg.ID] = true
					matched = true
				}
			}
		}
		if ref.TopoID == "" {
			bestDist := math.Inf(1)
			var bestID TopoID
			for _, fg := range tess.FaceGroups {
				if removedMap[fg.ID] {
					continue
				}
				if fg.Normal.Dot(n) > 0.985 {
					dist := math.Abs(n.Dot(fg.Origin.Sub(ref.Point)))
					if dist <= tol && dist < bestDist {
						bestDist = dist
						bestID = fg.ID
					}
				}
			}
			if bestID != "" {
				removedMap[bestID] = true
				matched = true
			}
		}
		if !matched {
			return nil, nil, fmt.Errorf("找不到要移除的面，模型可能已改变")
		}
	}
	if len(removedMap) >= len(tess.FaceGroups) {
		return nil, nil, fmt.Errorf("不能移除实体的所有表面")
	}

	// Build offset mesh directly by shifting each vertex via least-squares intersection
	// of its incident face planes (kept faces move by ±thickness, removed faces move +margin
	// outward on the cutter so boolean Subtraction cuts open ports cleanly!).
	dirSign := -1.0
	if opts.Outward {
		dirSign = 1.0
	}
	maxTh := thickness
	for fid, custom := range opts.FaceThickness {
		if removedMap[fid] {
			return nil, nil, fmt.Errorf("已移除的面 %s 不能指定壁厚", fid)
		}
		if _, ok := src.Faces[fid]; !ok {
			return nil, nil, fmt.Errorf("找不到自定义壁厚的面 %s", fid)
		}
		if custom > maxTh {
			maxTh = custom
		}
	}
	margin := math.Max(0.05*maxTh, 0.05)

	vertPlanes := make([][]planeEq, len(src.Verts))
	var trueVertPlanes [][]planeEq
	if !opts.Outward {
		trueVertPlanes = make([][]planeEq, len(src.Verts))
	}
	var cutterPlanes [][]planeEq
	if opts.Outward && len(removedMap) > 0 {
		cutterPlanes = make([][]planeEq, len(src.Verts))
	}
	fNorms := src.faceNormals()
	radialSigns := computeSurfaceRadialSigns(src, fNorms)
	faceShifts := make(map[TopoID]float64, len(src.Faces))
	trueFaceShifts := make(map[TopoID]float64, len(src.Faces))

	for ti, t := range src.Tris {
		fid := src.FaceIDs[ti]
		fn := fNorms[ti]
		if fn.Len() < 0.5 {
			continue
		}
		var shift float64
		var trueShift float64
		var cutShift float64
		if removedMap[fid] {
			if opts.Outward {
				shift = 0
				trueShift = 0
				cutShift = margin
			} else {
				shift = margin
				trueShift = 0
			}
		} else {
			th := thickness
			if custom, ok := opts.FaceThickness[fid]; ok && custom > 0 {
				th = custom
			}
			shift = dirSign * th
			trueShift = shift
		}
		faceShifts[fid] = shift
		trueFaceShifts[fid] = trueShift

		eq := planeEq{n: fn, d: shift}
		teq := planeEq{n: fn, d: trueShift}
		ceq := planeEq{n: fn, d: cutShift}
		for k := 0; k < 3; k++ {
			v := t[k]
			vertPlanes[v] = appendUniquePlane(vertPlanes[v], eq)
			if trueVertPlanes != nil {
				trueVertPlanes[v] = appendUniquePlane(trueVertPlanes[v], teq)
			}
			if cutterPlanes != nil {
				cutterPlanes[v] = appendUniquePlane(cutterPlanes[v], ceq)
			}
		}
	}

	offsetMesh := src.Clone()
	var trueVerts []Vec3
	if !opts.Outward {
		trueVerts = make([]Vec3, len(src.Verts))
		copy(trueVerts, src.Verts)
	}
	var innerSrc *Mesh
	if opts.Outward {
		innerSrc = src.Clone()
	}

	maxStep := math.Max(maxTh, margin) * 3.5
	clampDelta := func(delta Vec3) Vec3 {
		if delta.Len() > maxStep {
			return delta.Unit().Scale(maxStep)
		}
		return delta
	}

	for vi, p := range src.Verts {
		eqs := vertPlanes[vi]
		if len(eqs) == 0 {
			continue
		}
		offsetMesh.Verts[vi] = p.Add(clampDelta(solveVertexOffset(eqs)))
		if trueVertPlanes != nil && len(trueVertPlanes[vi]) > 0 {
			trueVerts[vi] = p.Add(clampDelta(solveVertexOffset(trueVertPlanes[vi])))
		}
		if cutterPlanes != nil && len(cutterPlanes[vi]) > 0 {
			innerSrc.Verts[vi] = p.Add(clampDelta(solveVertexOffset(cutterPlanes[vi])))
		}
	}

	checkVerts := offsetMesh.Verts
	if !opts.Outward {
		checkVerts = trueVerts
	}
	if err := validateShellOffset(src, fNorms, checkVerts, trueFaceShifts, radialSigns, removedMap, opts.Outward, thickness); err != nil {
		return nil, nil, err
	}

	updateOffsetFaceSurfaces(offsetMesh, faceShifts, radialSigns)
	offsetMesh = offsetMesh.Weld(1e-7)
	if opts.Outward && len(removedMap) > 0 {
		innerSrc = innerSrc.Weld(1e-7)
	}

	if offsetMesh.SignedVolume() <= 1e-6 || offsetMesh.Diagnose().Inverted {
		return nil, nil, fmt.Errorf("壁厚 %.2f mm 过大，无法生成有效抽壳", thickness)
	}

	var shell, removedMat *Mesh
	if opts.Outward {
		retagShellInnerFaces(innerSrc, opts.FeatureID)
		shell = Subtract(offsetMesh, innerSrc)
		if shell == nil || shell.SignedVolume() <= 1e-6 || shell.Diagnose().Inverted {
			return nil, nil, fmt.Errorf("向外抽壳无法生成有效实体")
		}
		reconcileShellFaces(shell)
		return shell, &Mesh{}, nil
	}

	retagShellInnerFaces(offsetMesh, opts.FeatureID)
	shell = Subtract(src, offsetMesh)
	if shell == nil || shell.SignedVolume() <= 1e-6 || shell.Diagnose().Inverted {
		return nil, nil, fmt.Errorf("壁厚 %.2f mm 过大，抽壳后没有剩余实体", thickness)
	}
	if shell.Volume() >= src.Volume()-1e-6 {
		return nil, nil, fmt.Errorf("壁厚 %.2f mm 过大，无法生成有效抽壳", thickness)
	}
	reconcileShellFaces(shell)
	removedMat = Subtract(src, shell)
	if removedMat == nil {
		removedMat = &Mesh{}
	}
	return shell, removedMat, nil
}

// solveVertexOffset solves (N^T N + eps*I) delta = N^T d via 3x3 normal equations
// so 1, 2, or 3+ incident planes produce the exact intersection or minimum-norm offset.
func solveVertexOffset(eqs []planeEq) Vec3 {
	if len(eqs) == 1 {
		return eqs[0].n.Scale(eqs[0].d)
	}
	var a [3][3]float64
	var b [3]float64
	for _, eq := range eqs {
		nv := [3]float64{eq.n.X, eq.n.Y, eq.n.Z}
		for r := 0; r < 3; r++ {
			b[r] += nv[r] * eq.d
			for c := 0; c < 3; c++ {
				a[r][c] += nv[r] * nv[c]
			}
		}
	}
	// Only add small Tikhonov regularization when the normal matrix is rank-deficient
	// (rank-1 or rank-2 edges) so full-rank corners solve with zero bias.
	det := a[0][0]*(a[1][1]*a[2][2]-a[1][2]*a[2][1]) -
		a[0][1]*(a[1][0]*a[2][2]-a[1][2]*a[2][0]) +
		a[0][2]*(a[1][0]*a[2][1]-a[1][1]*a[2][0])
	if math.Abs(det) <= 1e-6 {
		const reg = 1e-8
		a[0][0] += reg
		a[1][1] += reg
		a[2][2] += reg
	}

	mat := [][]float64{
		{a[0][0], a[0][1], a[0][2]},
		{a[1][0], a[1][1], a[1][2]},
		{a[2][0], a[2][1], a[2][2]},
	}
	sol, ok := solveDense(mat, []float64{b[0], b[1], b[2]})
	if !ok {
		return eqs[0].n.Scale(eqs[0].d)
	}
	return V3(sol[0], sol[1], sol[2])
}

// halfSpaceBox builds a closed box covering the half-space (f.Normal·x <= w).
func halfSpaceBox(f PlanarFace, w, extent float64) *Mesh {
	n := f.Normal.Unit()
	if n.Len() < 0.5 {
		n = V3(0, 0, 1)
	}
	pl := PlaneFromNormal(n.Scale(w), n)
	u, v := pl.XDir, pl.YDir
	centre := f.Center.Add(n.Scale(w - n.Dot(f.Center))).Sub(n.Scale(extent / 2))
	pt := func(su, sv, sn float64) Vec3 {
		return centre.
			Add(u.Scale(su * extent / 2)).
			Add(v.Scale(sv * extent / 2)).
			Add(n.Scale(sn * extent / 2))
	}
	corners := []Vec3{
		pt(-1, -1, -1), pt(1, -1, -1), pt(1, 1, -1), pt(-1, 1, -1),
		pt(-1, -1, 1), pt(1, -1, 1), pt(1, 1, 1), pt(-1, 1, 1),
	}
	m := &Mesh{Verts: corners}
	add := func(a, b, c int) { m.Tris = append(m.Tris, Tri{a, b, c}) }
	add(0, 2, 1)
	add(0, 3, 2)
	add(4, 5, 6)
	add(4, 6, 7)
	add(0, 1, 5)
	add(0, 5, 4)
	add(1, 2, 6)
	add(1, 6, 5)
	add(2, 3, 7)
	add(2, 7, 6)
	add(3, 0, 4)
	add(3, 4, 7)
	m.Orient()
	return m
}

// MirrorMesh reflects a body in a sketch support plane.
func MirrorMesh(m *Mesh, plane Plane) *Mesh {
	n := plane.Normal()
	w := n.Dot(plane.Origin)
	out := &Mesh{
		Verts:   make([]Vec3, len(m.Verts)),
		Tris:    make([]Tri, len(m.Tris)),
		FaceIDs: append([]TopoID{}, m.FaceIDs...),
	}
	for i, p := range m.Verts {
		d := p.Dot(n) - w
		out.Verts[i] = p.Sub(n.Scale(2 * d))
	}
	for i, t := range m.Tris {
		out.Tris[i] = Tri{t[0], t[2], t[1]}
	}
	if len(m.Faces) > 0 {
		out.Faces = make(map[TopoID]FaceSurface, len(m.Faces))
		for k, sf := range m.Faces {
			d := sf.Origin.Dot(n) - w
			sf.Origin = sf.Origin.Sub(n.Scale(2 * d))
			sf.Normal = sf.Normal.Sub(n.Scale(2 * sf.Normal.Dot(n))).Unit()
			out.Faces[k] = sf
		}
	}
	out.Orient()
	return out
}

// ScaleMesh returns a copy scaled uniformly about a point.
func ScaleMesh(m *Mesh, factor float64, about Vec3) *Mesh {
	out := &Mesh{
		Verts:   make([]Vec3, len(m.Verts)),
		Tris:    make([]Tri, len(m.Tris)),
		FaceIDs: append([]TopoID{}, m.FaceIDs...),
	}
	for i, p := range m.Verts {
		out.Verts[i] = about.Add(p.Sub(about).Scale(factor))
	}
	copy(out.Tris, m.Tris)
	if len(m.Faces) > 0 {
		out.Faces = make(map[TopoID]FaceSurface, len(m.Faces))
		for k, sf := range m.Faces {
			sf.Origin = about.Add(sf.Origin.Sub(about).Scale(factor))
			sf.Radius *= math.Abs(factor)
			sf.MajorRadius *= math.Abs(factor)
			out.Faces[k] = sf
		}
	}
	if factor < 0 {
		out.Orient()
	}
	return out
}
