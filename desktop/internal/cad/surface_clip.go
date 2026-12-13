package cad

import (
	"errors"
	"fmt"
	"math"
)

const (
	surfaceMachEps   = 2.220446049250313e-16
	surfaceEdgeTol   = 1e-12
	surfaceAreaTol   = 1e-20
	surfaceSinTol    = 1e-12
	surfaceNormalTol = 1e-12
)

type surfaceEdgeKey struct {
	a, b int
}

func makeSurfaceEdgeKey(u, v int) surfaceEdgeKey {
	if u < v {
		return surfaceEdgeKey{a: u, b: v}
	}
	return surfaceEdgeKey{a: v, b: u}
}

type surfaceEdgeInfo struct {
	fwd    int
	bwd    int
	tri0   int
	tri1   int
	triCnt int
}

type surfaceTopo struct {
	loops              int
	length             float64
	hasClosedComponent bool
}

func analyzeSurfaceTopology(m *Mesh) (surfaceTopo, error) {
	if m == nil {
		return surfaceTopo{}, errors.New("片体网格不能为空")
	}
	if len(m.Verts) == 0 || len(m.Tris) == 0 {
		return surfaceTopo{}, errors.New("片体网格为空")
	}
	for i, v := range m.Verts {
		if !isFiniteVec3(v) {
			return surfaceTopo{}, fmt.Errorf("片体网格顶点 %d 包含非有限数值", i)
		}
	}

	numVerts := len(m.Verts)
	numTris := len(m.Tris)
	edges := make(map[surfaceEdgeKey]*surfaceEdgeInfo, numTris*2)
	vertTris := make([][]int, numVerts)

	for ti, t := range m.Tris {
		i0, i1, i2 := t[0], t[1], t[2]
		if i0 < 0 || i0 >= numVerts || i1 < 0 || i1 >= numVerts || i2 < 0 || i2 >= numVerts {
			return surfaceTopo{}, fmt.Errorf("片体网格三角面 %d 顶点索引越界", ti)
		}
		if i0 == i1 || i1 == i2 || i0 == i2 {
			return surfaceTopo{}, fmt.Errorf("片体网格三角面 %d 包含重复顶点索引", ti)
		}

		p0, p1, p2 := m.Verts[i0], m.Verts[i1], m.Verts[i2]
		e01 := p1.Sub(p0)
		e12 := p2.Sub(p1)
		e20 := p0.Sub(p2)
		l01, l12, l20 := e01.Len(), e12.Len(), e20.Len()
		if !isFinite(l01) || !isFinite(l12) || !isFinite(l20) ||
			l01 <= surfaceEdgeTol || l12 <= surfaceEdgeTol || l20 <= surfaceEdgeTol {
			return surfaceTopo{}, fmt.Errorf("片体网格三角面 %d 存在退化边", ti)
		}
		crossLen := e01.Cross(p2.Sub(p0)).Len()
		if !isFinite(crossLen) || crossLen <= surfaceAreaTol || crossLen/(l01*l20) <= surfaceSinTol {
			return surfaceTopo{}, fmt.Errorf("片体网格三角面 %d 退化（面积过小或三点共线）", ti)
		}

		vertTris[i0] = append(vertTris[i0], ti)
		vertTris[i1] = append(vertTris[i1], ti)
		vertTris[i2] = append(vertTris[i2], ti)

		for k := 0; k < 3; k++ {
			u, v := t[k], t[(k+1)%3]
			ek := makeSurfaceEdgeKey(u, v)
			info, ok := edges[ek]
			if !ok {
				info = &surfaceEdgeInfo{tri0: ti, tri1: -1, triCnt: 1}
				edges[ek] = info
			} else {
				if info.triCnt >= 2 {
					return surfaceTopo{}, errors.New("片体网格存在非流形边（共享边三角面数超过 2）")
				}
				info.tri1 = ti
				info.triCnt++
			}
			if u < v {
				info.fwd++
			} else {
				info.bwd++
			}
		}
	}

	// 检查流形边、方向一致性，并收集开放边界半边。
	outNext := make(map[int]int)
	outDeg := make(map[int]int)
	inDeg := make(map[int]int)
	triHasBoundary := make([]bool, numTris)
	var boundaryLen float64

	for ek, info := range edges {
		if info.triCnt == 2 {
			if info.fwd != 1 || info.bwd != 1 {
				return surfaceTopo{}, errors.New("片体网格相邻三角面方向不一致")
			}
			continue
		}
		// 开放边（仅被 1 个三角面使用）
		var u, v int
		if info.fwd == 1 {
			u, v = ek.a, ek.b
		} else {
			u, v = ek.b, ek.a
		}
		outDeg[u]++
		inDeg[v]++
		if outDeg[u] > 1 || inDeg[v] > 1 {
			return surfaceTopo{}, errors.New("片体网格存在非流形边界顶点（开放边分叉）")
		}
		outNext[u] = v
		triHasBoundary[info.tri0] = true
	}
	// Use vertex order for reproducible diagnostics instead of map order.
	for v := range m.Verts {
		if next, ok := outNext[v]; ok {
			boundaryLen += m.Verts[v].Dist(m.Verts[next])
		}
	}
	if !isFinite(boundaryLen) {
		return surfaceTopo{}, errors.New("片体边界长度无效")
	}

	// 检查开放边闭环完整性：每个边界顶点入度与出度必须均为 1。
	for v, deg := range outDeg {
		if deg != 1 || inDeg[v] != 1 {
			return surfaceTopo{}, errors.New("片体网格开放边未构成闭环")
		}
	}
	for v, deg := range inDeg {
		if deg != 1 || outDeg[v] != 1 {
			return surfaceTopo{}, errors.New("片体网格开放边未构成闭环")
		}
	}

	// 检查顶点流形性：每个被使用顶点的邻接三角面应通过共边连通为单个扇区。
	triVisitedMark := make([]int, numTris)
	markSeq := 0
	queue := make([]int, 0, 16)
	for v, tris := range vertTris {
		if len(tris) <= 1 {
			continue
		}
		markSeq++
		queue = queue[:0]
		queue = append(queue, tris[0])
		triVisitedMark[tris[0]] = markSeq
		visitedCnt := 1
		for head := 0; head < len(queue); head++ {
			ti := queue[head]
			t := m.Tris[ti]
			for k := 0; k < 3; k++ {
				w := t[k]
				if w == v {
					continue
				}
				info := edges[makeSurfaceEdgeKey(v, w)]
				if info == nil || info.triCnt < 2 {
					continue
				}
				nb := info.tri0
				if nb == ti {
					nb = info.tri1
				}
				if nb >= 0 && triVisitedMark[nb] != markSeq {
					triVisitedMark[nb] = markSeq
					queue = append(queue, nb)
					visitedCnt++
				}
			}
		}
		if visitedCnt != len(tris) {
			return surfaceTopo{}, fmt.Errorf("片体网格顶点 %d 处存在非流形连接", v)
		}
	}

	// 统计开放边闭环数量。
	visitedVert := make(map[int]bool, len(outNext))
	loops := 0
	for start := range outNext {
		if visitedVert[start] {
			continue
		}
		cur := start
		steps := 0
		for {
			visitedVert[cur] = true
			next, ok := outNext[cur]
			if !ok {
				return surfaceTopo{}, errors.New("片体网格开放边断裂，未构成闭环")
			}
			cur = next
			steps++
			if cur == start {
				break
			}
			if steps > len(outNext) {
				return surfaceTopo{}, errors.New("片体网格开放边闭环遍历异常")
			}
		}
		loops++
	}

	// 按共边划分连通片块，检查是否存在无开放边界的封闭片块。
	compVisited := make([]bool, numTris)
	hasClosedComp := false
	for ti := 0; ti < numTris; ti++ {
		if compVisited[ti] {
			continue
		}
		queue = queue[:0]
		queue = append(queue, ti)
		compVisited[ti] = true
		compHasBoundary := false
		for head := 0; head < len(queue); head++ {
			cur := queue[head]
			if triHasBoundary[cur] {
				compHasBoundary = true
			}
			t := m.Tris[cur]
			for k := 0; k < 3; k++ {
				info := edges[makeSurfaceEdgeKey(t[k], t[(k+1)%3])]
				if info == nil || info.triCnt < 2 {
					continue
				}
				nb := info.tri0
				if nb == cur {
					nb = info.tri1
				}
				if nb >= 0 && !compVisited[nb] {
					compVisited[nb] = true
					queue = append(queue, nb)
				}
			}
		}
		if !compHasBoundary {
			hasClosedComp = true
		}
	}

	return surfaceTopo{
		loops:              loops,
		length:             boundaryLen,
		hasClosedComponent: hasClosedComp,
	}, nil
}

// surfaceBoundary 检查片体网格的流形性、方向一致性与开放边界闭环性，
// 返回边界闭环数量与边界总长度。允许包含多个独立有效片块。
func surfaceBoundary(m *Mesh) (loops int, length float64, err error) {
	topo, err := analyzeSurfaceTopology(m)
	if err != nil {
		return 0, 0, err
	}
	return topo.loops, topo.length, nil
}

// clipSurfaceMesh 用单个平面对开放片体执行半空间裁剪。
// 仅保留开放片体的一侧（不封口、不反向），保持三角面 winding、FaceIDs 和有效 Faces，
// 沿共享边插值交点并复用顶点索引（无 T 节点），同时移除被丢弃的孤立顶点。
func clipSurfaceMesh(src *Mesh, origin, normal Vec3, keepPositive bool) (*Mesh, error) {
	if src == nil {
		return nil, errors.New("输入片体网格不能为空")
	}
	if len(src.Verts) == 0 || len(src.Tris) == 0 {
		return nil, errors.New("输入片体网格为空")
	}
	if len(src.FaceIDs) != 0 && len(src.FaceIDs) != len(src.Tris) {
		return nil, errors.New("片体网格 FaceIDs 数量与三角面数量不一致")
	}
	if !isFiniteVec3(origin) || !isFiniteVec3(normal) {
		return nil, errors.New("裁剪平面参数包含非有限数值")
	}
	nLen := normal.Len()
	if !isFinite(nLen) || nLen <= surfaceNormalTol {
		return nil, errors.New("裁剪平面法向为零或退化")
	}
	unitN := normal.Scale(1.0 / nLen)
	if !isFiniteVec3(unitN) {
		return nil, errors.New("裁剪平面单位法向无效")
	}

	srcTopo, err := analyzeSurfaceTopology(src)
	if err != nil {
		return nil, err
	}
	if srcTopo.loops == 0 || srcTopo.hasClosedComponent {
		return nil, errors.New("仅支持裁剪开放片体，输入网格包含封闭曲面")
	}

	// 仅基于被引用的顶点与平面原点计算尺寸尺度与严谨容差，避免孤立点干扰。
	usedVert := make([]bool, len(src.Verts))
	var minV, maxV Vec3
	hasBounds := false
	coordScale := math.Max(math.Abs(origin.X), math.Max(math.Abs(origin.Y), math.Abs(origin.Z)))
	for _, t := range src.Tris {
		for _, vi := range t {
			if usedVert[vi] {
				continue
			}
			usedVert[vi] = true
			v := src.Verts[vi]
			if !hasBounds {
				minV, maxV = v, v
				hasBounds = true
			} else {
				minV.X = math.Min(minV.X, v.X)
				minV.Y = math.Min(minV.Y, v.Y)
				minV.Z = math.Min(minV.Z, v.Z)
				maxV.X = math.Max(maxV.X, v.X)
				maxV.Y = math.Max(maxV.Y, v.Y)
				maxV.Z = math.Max(maxV.Z, v.Z)
			}
			coordScale = math.Max(coordScale, math.Max(math.Abs(v.X), math.Max(math.Abs(v.Y), math.Abs(v.Z))))
		}
	}
	diag := maxV.Sub(minV).Len()
	if !isFinite(diag) || !isFinite(coordScale) {
		return nil, errors.New("片体网格坐标范围超出有限数值")
	}
	planeTol := math.Max(1e-9, math.Max(1e-9*diag, 64*surfaceMachEps*coordScale))
	if !isFinite(planeTol) {
		return nil, errors.New("裁剪平面容差计算无效")
	}

	// 计算每个被引用顶点到平面的有符号距离与保留侧分类。
	dists := make([]float64, len(src.Verts))
	keepSide := make([]int8, len(src.Verts))
	for i, used := range usedVert {
		if !used {
			continue
		}
		d := src.Verts[i].Sub(origin).Dot(unitN)
		if !isFinite(d) {
			return nil, errors.New("裁剪平面有符号距离出现非有限数值")
		}
		dists[i] = d
		var raw int8
		if d > planeTol {
			raw = 1
		} else if d < -planeTol {
			raw = -1
		}
		if keepPositive {
			keepSide[i] = raw
		} else {
			keepSide[i] = -raw
		}
	}

	// 预检查共面歧义与是否存在实际分割。
	hasKept := false
	hasDiscarded := false
	for _, t := range src.Tris {
		c0, c1, c2 := keepSide[t[0]], keepSide[t[1]], keepSide[t[2]]
		if c0 == 0 && c1 == 0 && c2 == 0 {
			return nil, errors.New("裁剪平面与片体三角面共面，存在共面歧义")
		}
		if c0 > 0 || c1 > 0 || c2 > 0 {
			hasKept = true
		}
		if c0 < 0 || c1 < 0 || c2 < 0 {
			hasDiscarded = true
		}
	}
	if !hasKept {
		return nil, errors.New("裁剪平面未实际分割片体（保留侧无有效三角面）")
	}
	if !hasDiscarded {
		return nil, errors.New("裁剪平面未实际分割片体（所有面均位于保留侧）")
	}

	hasFaceIDs := len(src.FaceIDs) == len(src.Tris)
	out := &Mesh{
		Verts: make([]Vec3, 0, len(src.Verts)),
		Tris:  make([]Tri, 0, len(src.Tris)),
	}
	if hasFaceIDs {
		out.FaceIDs = make([]TopoID, 0, len(src.Tris))
	}

	origMap := make([]int, len(src.Verts))
	for i := range origMap {
		origMap[i] = -1
	}
	edgeVerts := make(map[surfaceEdgeKey]int)
	usedFaceIDs := make(map[TopoID]bool)

	mapOrig := func(vi int) int {
		if idx := origMap[vi]; idx >= 0 {
			return idx
		}
		idx := len(out.Verts)
		out.Verts = append(out.Verts, src.Verts[vi])
		origMap[vi] = idx
		return idx
	}

	getSplitVert := func(u, v int) (int, error) {
		ek := makeSurfaceEdgeKey(u, v)
		if idx, ok := edgeVerts[ek]; ok {
			return idx, nil
		}
		du, dv := dists[ek.a], dists[ek.b]
		denom := du - dv
		if !isFinite(denom) || math.Abs(denom) <= surfaceAreaTol {
			return -1, errors.New("共享边交点插值退化")
		}
		t := du / denom
		if !isFinite(t) || t <= 0 || t >= 1 {
			return -1, errors.New("共享边交点插值参数越界")
		}
		pa, pb := src.Verts[ek.a], src.Verts[ek.b]
		p := pa.Add(pb.Sub(pa).Scale(t))
		if !isFiniteVec3(p) {
			return -1, errors.New("共享边交点坐标非有限数值")
		}
		idx := len(out.Verts)
		out.Verts = append(out.Verts, p)
		edgeVerts[ek] = idx
		return idx, nil
	}

	emitTri := func(a, b, c, srcTriIdx int) {
		out.Tris = append(out.Tris, Tri{a, b, c})
		if hasFaceIDs {
			fid := src.FaceIDs[srcTriIdx]
			out.FaceIDs = append(out.FaceIDs, fid)
			if fid != "" {
				usedFaceIDs[fid] = true
			}
		}
	}

	// Clip in winding order. A plane yields at most four vertices per
	// triangle. Do not duplicate an on-plane endpoint as an intersection.
	for ti, t := range src.Tris {
		var poly [4]int
		if keepSide[t[0]] <= 0 && keepSide[t[1]] <= 0 && keepSide[t[2]] <= 0 {
			continue
		}
		count := 0
		for k, a := range t {
			b := t[(k+1)%3]
			if keepSide[a] >= 0 {
				poly[count] = mapOrig(a)
				count++
			}
			if keepSide[a]*keepSide[b] < 0 {
				split, err := getSplitVert(a, b)
				if err != nil {
					return nil, err
				}
				poly[count] = split
				count++
			}
		}
		a, b, c, d := poly[0], poly[1], poly[2], poly[3]
		if count == 3 {
			emitTri(a, b, c, ti)
		} else if out.Verts[a].Dist(out.Verts[c]) <= out.Verts[b].Dist(out.Verts[d]) {
			emitTri(a, b, c, ti)
			emitTri(a, c, d, ti)
		} else {
			emitTri(a, b, d, ti)
			emitTri(b, c, d, ti)
		}
	}

	if len(src.Faces) > 0 && len(usedFaceIDs) > 0 {
		faces := make(map[TopoID]FaceSurface, len(usedFaceIDs))
		for fid := range usedFaceIDs {
			if sf, ok := src.Faces[fid]; ok {
				faces[fid] = sf
			}
		}
		if len(faces) > 0 {
			out.Faces = faces
		}
	}

	outTopo, err := analyzeSurfaceTopology(out)
	if err != nil {
		return nil, fmt.Errorf("裁剪结果拓扑无效：%w", err)
	}
	if outTopo.loops == 0 || outTopo.hasClosedComponent {
		return nil, errors.New("裁剪结果非有效开放片体")
	}

	return out, nil
}
