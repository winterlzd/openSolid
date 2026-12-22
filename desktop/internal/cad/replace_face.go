package cad

import (
	"fmt"
	"math"
	"slices"
)

// A replacement is local to one trimmed planar end, including through bores.
// Its side supports stay fixed while the end follows an offset plane or
// a single-valued surface. OCCT reconstructs and checks this volume independently.
func (d *Document) replaceFace(f *Feature, b *BuildResult) (*Mesh, error) {
	if f.Delta != (Vec3{}) || f.SketchID != "" || len(f.Edges) > 0 {
		return nil, fmt.Errorf("替换面不能指定移动向量、草图或边")
	}
	if len(f.TargetFaces) != 1 || f.TargetFaces[0].TopoID == "" || !isFinite(f.Distance) || math.Abs(f.Distance) > 1e7 {
		return nil, fmt.Errorf("替换面需要一个完整平面和有效偏移量")
	}
	targetID, err := b.liveFace(f.TargetFaces[0].TopoID)
	if err != nil {
		return nil, err
	}
	set := sourceTopology(b.Bodies)
	old, index, err := set.face(targetID)
	if err != nil {
		return nil, err
	}
	if !old.Planar || old.Normal.Len() < .99 {
		return nil, fmt.Errorf("请选择平面端面作为被替换面")
	}
	n := old.Normal.Unit()
	source := b.Bodies[index]
	if len(source.FaceIDs) != len(source.Tris) {
		return nil, fmt.Errorf("实体缺少参考拓扑")
	}
	id := makeFaceID(f.ID, "replace")
	dest := FaceSurface{ID: id, FeatureID: f.ID, Kind: SurfacePlane, Planar: true, replaces: old.ID}
	step := ExactStep{Kind: exactDirectFaces, Values: []float64{3, old.Origin.X, old.Origin.Y, old.Origin.Z, n.X, n.Y, n.Z, 0, 0}}
	lo, hi := math.Inf(1), math.Inf(-1)
	var height func(Vec3) (float64, error)
	switch {
	case f.SourceFeature != "":
		if !d.RequireExact {
			return nil, fmt.Errorf("曲面替换需要启用严格 B-Rep")
		}
		if f.MirrorPlane != "" || f.MirrorPlaneFace != nil {
			return nil, fmt.Errorf("只允许指定一个替换面来源")
		}
		info := b.Surface(f.SourceFeature)
		if info == nil || info.ApproxInput || info.ConsumedBy != "" {
			return nil, fmt.Errorf("请选择尚未消耗的解析曲面")
		}
		def, err := d.changedSheet(f.SourceFeature)
		if err != nil || def.spline == nil || def.offset != 0 {
			return nil, fmt.Errorf("替换面需要未剪裁的单片 NURBS 控制网")
		}
		s := *def.spline
		s.poles = slices.Clone(s.poles)
		for i := range s.poles {
			pt := s.poles[i].p.Add(n.Scale(f.Distance))
			s.poles[i].p = pt
			distance := pt.Sub(old.Origin).Dot(n)
			lo, hi = min(lo, distance), max(hi, distance)
		}
		height, err = s.replacementGraph(old.Origin, n)
		if err != nil {
			return nil, err
		}
		sheet, err := encodeSplineSheet([]splinePatch{s}, 1, 0)
		if err != nil {
			return nil, err
		}
		step.Values[0] = 4
		step.Values = append(step.Values, sheet...)
		dest.Kind, dest.Planar, dest.splineWall = SurfaceGeneral, false, true
	default:
		if (f.MirrorPlane == "") == (f.MirrorPlaneFace == nil) {
			return nil, fmt.Errorf("请指定基准面或替换平面")
		}
		if f.MirrorPlaneFace != nil {
			id, err := b.liveFace(f.MirrorPlaneFace.TopoID)
			if err != nil {
				return nil, err
			}
			if id == "" || id == old.ID {
				return nil, fmt.Errorf("替换平面应与目标不同")
			}
		}
		plane := d.resolveMirrorPlane(f)
		target := plane.Normal().Unit()
		if target.Dot(n) < 0 {
			target = target.Scale(-1)
		}
		if target.Dot(n) < .05 {
			return nil, fmt.Errorf("替换平面与端面法向近似平行，无法延伸侧壁")
		}
		origin := plane.Origin.Add(target.Scale(f.Distance))
		dest.Normal, dest.Origin = target, origin
		height = func(pt Vec3) (float64, error) { return origin.Sub(pt).Dot(target) / n.Dot(target), nil }
		// A tilted plane reaches its extrema between sampled points of
		// a circular rim. Bound the analytic section before sizing the
		// temporary cutting block used by the native operation.
		for _, rim := range set[index].EdgeGroups {
			if (rim.FaceIDs[0] != old.ID && rim.FaceIDs[1] != old.ID) || (rim.CurveKind != "circle" && rim.CurveKind != "arc") {
				continue
			}
			h, _ := height(rim.Center)
			rangeZ := rim.Radius * n.Cross(target).Len() / n.Dot(target)
			lo, hi = min(lo, h-rangeZ), max(hi, h+rangeZ)
		}
		step.Values = append(step.Values, origin.X, origin.Y, origin.Z, target.X, target.Y, target.Z)
	}
	mesh := source.Clone()
	if err = checkEndWalls(mesh, old); err != nil {
		return nil, err
	}
	// Subdivide in the original parameter plane before lifting points.
	// Shared rim vertices are split on the side walls at the same time.
	if !dest.Planar {
		for level, count := 0, old.TriCount; level < 5 && count < 2048; level, count = level+1, count*4 {
			if err := refineReplacement(mesh, old.ID); err != nil {
				return nil, err
			}
		}
	}
	moved := make([]bool, len(mesh.Verts))
	movedCount := 0
	for i, tri := range mesh.Tris {
		if mesh.FaceIDs[i] != old.ID {
			continue
		}
		mesh.FaceIDs[i] = id
		for _, v := range tri {
			if moved[v] {
				continue
			}
			pt := mesh.Verts[v]
			dz, err := height(pt)
			if err != nil {
				return nil, err
			}
			if !isFinite(dz) || math.Abs(dz) > 1e7 {
				return nil, fmt.Errorf("替换面超出建模范围")
			}
			mesh.Verts[v] = pt.Add(n.Scale(dz))
			lo, hi = min(lo, dz), max(hi, dz)
			if math.Abs(dz) > 1e-6 {
				movedCount++
			}
			moved[v] = true
		}
	}
	if movedCount == 0 {
		return nil, fmt.Errorf("替换面与原面重合")
	}
	delete(mesh.Faces, old.ID)
	mesh.Faces[id] = dest
	minB, maxB := source.Bounds()
	margin := max(1.e-4, maxB.Dist(minB)*1.e-5)
	step.Values[7], step.Values[8] = min(lo, 0)-margin, max(hi, 0)+margin
	if err := checkReplacedWalls(mesh, moved, n, id, step.Values[7], old.Origin); err != nil {
		return nil, err
	}
	b.captureDetails(f.ID, b.Bodies, func(i int) (ExactStep, error) {
		if i == index {
			return step, nil
		}
		return ExactStep{}, nil
	})
	refreshFaceRef(&f.TargetFaces[0], old)
	b.Bodies[index] = mesh
	if f.SourceFeature != "" {
		b.Surface(f.SourceFeature).ConsumedBy = f.ID
	}
	return mesh, nil
}

func checkEndWalls(m *Mesh, cap FaceGroup) error {
	if cap.TriCount <= 0 || cap.TriCount > 100000 {
		return fmt.Errorf("端面过大或缺少三角面")
	}
	vertices := make([]bool, len(m.Verts))
	for i, t := range m.Tris {
		if m.FaceIDs[i] == cap.ID {
			for _, v := range t {
				vertices[v] = true
			}
		}
	}
	n := cap.Normal.Unit()
	for i, t := range m.Tris {
		if m.FaceIDs[i] == cap.ID || !vertices[t[0]] && !vertices[t[1]] && !vertices[t[2]] {
			continue
		}
		wall := m.Faces[m.FaceIDs[i]]
		dot := math.Abs(wall.Normal.Unit().Dot(n))
		if wall.Planar && dot < 1e-8 || wall.Kind == SurfaceCylinder && dot > 1-1e-10 {
			continue
		}
		return fmt.Errorf("相邻面 %s 不是沿端面法向延伸的平面或圆柱面", wall.ID)
	}
	return nil
}

func checkReplacedWalls(m *Mesh, moved []bool, n Vec3, cap TopoID, lo float64, origin Vec3) error {
	for i, t := range m.Tris {
		if m.FaceIDs[i] != cap && !moved[t[0]] && !moved[t[1]] && !moved[t[2]] {
			continue
		}
		a, b, c := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
		v := b.Sub(a).Cross(c.Sub(a))
		if v.Len() < 1e-12 {
			return fmt.Errorf("替换面导致侧壁或端面退化")
		}
		if m.FaceIDs[i] == cap {
			if v.Dot(n) <= 0 {
				return fmt.Errorf("替换面发生折返")
			}
			continue
		}
		for _, j := range t {
			if !moved[j] && m.Verts[j].Sub(origin).Dot(n) >= lo-1e-6 {
				return fmt.Errorf("替换面的高度范围越过了侧壁边界，请检查孔深或缩小替换范围")
			}
		}
	}
	if diag := m.Diagnose(); diag.OpenEdges > 0 || diag.NonManifoldEdges > 0 || diag.Inverted || diag.Volume < 1e-9 || !isFinite(diag.Volume) {
		return fmt.Errorf("替换面后无法保持闭合实体")
	}
	return nil
}

func refineReplacement(m *Mesh, cap TopoID) error {
	mids := map[edgeKey]int{}
	split := func(a, b int) int {
		k := makeEdgeKey(a, b)
		if v, ok := mids[k]; ok {
			return v
		}
		v := len(m.Verts)
		mids[k] = v
		m.Verts = append(m.Verts, m.Verts[a].Add(m.Verts[b]).Scale(.5))
		return v
	}
	tris := make([]Tri, 0, len(m.Tris))
	ids := make([]TopoID, 0, len(m.Tris))
	add := func(id TopoID, a, b, c int) { tris = append(tris, Tri{a, b, c}); ids = append(ids, id) }
	for i, t := range m.Tris {
		if m.FaceIDs[i] != cap {
			continue
		}
		a, b, c := t[0], t[1], t[2]
		x, y, z := split(a, b), split(b, c), split(c, a)
		add(cap, a, x, z)
		add(cap, b, y, x)
		add(cap, c, z, y)
		add(cap, x, y, z)
	}
	for i, t := range m.Tris {
		id := m.FaceIDs[i]
		if id == cap {
			continue
		}
		found := false
		for j, a := range t {
			b, c := t[(j+1)%3], t[(j+2)%3]
			if mid, ok := mids[makeEdgeKey(a, b)]; ok {
				if found {
					return fmt.Errorf("替换端面有共面的交叉边")
				}
				add(id, a, mid, c)
				add(id, mid, b, c)
				found = true
			}
		}
		if !found {
			add(id, t[0], t[1], t[2])
		}
	}
	m.Tris, m.FaceIDs = tris, ids
	return nil
}

// The projection of the net onto the stock end is a (possibly skew)
// product grid with separable positive weights. Strictly increasing
// one-dimensional rational splines make both projected coordinates
// invertible on the whole sheet. Heights are unconstrained.
func (p splinePatch) replacementGraph(origin, n Vec3) (func(Vec3) (float64, error), error) {
	nu, nv := p.u.count, p.v.count
	a := p.poles[0].p
	ux := p.poles[nu-1].p.Sub(a)
	uy := p.poles[nu*(nv-1)].p.Sub(a)
	dualX, dualY := uy.Cross(n), n.Cross(ux)
	det := dualX.Dot(ux)
	if math.Abs(det) < 1e-9 || math.Abs(det) < 1e-7*ux.Len()*uy.Len() {
		return nil, fmt.Errorf("替换曲面在端面上的投影退化")
	}
	dualX, dualY = dualX.Scale(1/det), dualY.Scale(1/det)
	x, y := make([]float64, nu), make([]float64, nv)
	for i := range x {
		x[i] = p.poles[i].p.Sub(a).Dot(dualX)
	}
	for j := range y {
		y[j] = p.poles[j*nu].p.Sub(a).Dot(dualY)
	}
	for k, q := range p.poles {
		i, j := k%nu, k/nu
		v := q.p.Sub(a)
		product := p.poles[i].w * p.poles[j*nu].w / p.poles[0].w
		if math.Abs(product-q.w) > 1e-10*q.w ||
			math.Abs(v.Dot(dualX)-x[i]) > 1e-10 || math.Abs(v.Dot(dualY)-y[j]) > 1e-10 ||
			i > 0 && x[i]-x[i-1] < 1e-9 || j > 0 && y[j]-y[j-1] < 1e-9 {
			return nil, fmt.Errorf("替换面需要沿端面法向投影后为单调平行网格且权重可分离的控制网")
		}
	}
	solve := func(q float64, axis splineAxis, coords []float64, stride int) (float64, error) {
		if q < -1.e-10 || q > 1+1.e-10 {
			return 0, fmt.Errorf("替换曲面投影未覆盖完整端面")
		}
		lo, hi := 0., 1.
		for k := 0; k < 48; k++ {
			mid := (lo + hi) / 2
			j, b := axis.basis(mid)
			num, den := 0., 0.
			for i := 0; i <= axis.degree; i++ {
				w := p.poles[(j+i)*stride].w * b[i].value
				num += coords[j+i] * w
				den += w
			}
			value := num / den
			if math.Abs(value-q) < 1e-13 {
				return mid, nil
			}
			if value < q {
				lo = mid
			} else {
				hi = mid
			}
		}
		return (lo + hi) * .5, nil
	}
	return func(pt Vec3) (float64, error) {
		delta := pt.Sub(a)
		u, err := solve(delta.Dot(dualX), p.u, x, 1)
		if err != nil {
			return 0, err
		}
		v, err := solve(delta.Dot(dualY), p.v, y, nu)
		if err != nil {
			return 0, err
		}
		eval, err := p.at(u, v)
		if err != nil {
			return 0, err
		}
		if eval.Point.Sub(pt).Cross(n).Len() > 1e-6 || math.Abs(eval.Normal.Dot(n)) < 1e-4 {
			return 0, fmt.Errorf("曲面交点不唯一或接近相切")
		}
		return eval.Point.Sub(origin).Dot(n), nil
	}, nil
}
