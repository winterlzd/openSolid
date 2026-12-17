package cad

import (
	"fmt"
	"math"
)

// The legacy smoothed loft remains the default for saved documents. The
// explicit ruled option shares its sections and seam matching with sheets.
func (f *Feature) validateRuled() error {
	if (f.Kind != FeatLoft && f.Kind != FeatBoundary) || f.Op != "" && f.Op != "boss" && f.Op != "cut" {
		return fmt.Errorf("封口放样仅适用于放样凸台或放样切除")
	}
	if f.PathSketchID != "" || f.PathCurveID != "" || len(f.GuideSketchIDs) > 0 && !(f.Kind == FeatBoundary && f.naturalLoft()) || f.TwistDeg != 0 || f.Through || f.Thin || f.Draft != 0 || f.Draft2 != 0 || f.TrimPlane != "" || f.TrimOffset != 0 {
		return fmt.Errorf("直纹实体放样不支持引导线、薄壁、扭转、拔模或剪裁")
	}
	if len(f.ProfileSketchIDs) == 0 && f.SketchID != "" && f.SecondSketchID != "" {
		return nil
	}
	if len(f.ProfileSketchIDs) < 2 || len(f.ProfileSketchIDs) > maxSurfaceProfiles {
		return fmt.Errorf("封口放样需要 2 到 %d 个有序截面", maxSurfaceProfiles)
	}
	if f.SketchID != "" && f.SketchID != f.ProfileSketchIDs[0] || f.SecondSketchID != "" && f.SecondSketchID != f.ProfileSketchIDs[1] {
		return fmt.Errorf("截面列表与首两个草图引用不一致")
	}
	return nil
}

func (d *Document) ruledSections(f *Feature) (*surfaceLoft, error) {
	if err := f.validateRuled(); err != nil {
		return nil, err
	}
	loft, err := d.surfaceSections(f)
	if err != nil {
		return nil, err
	}
	if !loft.closed || loft.approx {
		return nil, fmt.Errorf("直纹实体放样需要直线、圆、圆弧、完整椭圆或三次样条组成的闭合截面")
	}
	if (len(loft.sections)-1)*(len(loft.breaks)-1) > 4096 {
		return nil, fmt.Errorf("直纹放样最多支持 4096 个侧面片")
	}
	return loft, nil
}

const capCollinearSinTol = 1e-9

type loftRims struct {
	cols           int
	caps           [2]TopoID
	start2D, end2D []Vec2
	reverse        bool
}

// Keep the exact grid indices at each end. A hollow loft uses these
// rims to seal all of its walls with two shared multiply trimmed faces.
func (loft *surfaceLoft) wallMesh(id string, rims *loftRims) (*Mesh, error) {
	if loft == nil || len(loft.sections) < 2 {
		return nil, fmt.Errorf("直纹实体放样至少需要 2 个截面")
	}
	if !loft.closed {
		return nil, fmt.Errorf("直纹实体放样仅支持闭合截面")
	}
	if loft.approx {
		return nil, fmt.Errorf("直纹实体放样需要可精确解析的截面")
	}

	base := loft.sections[0].plane
	baseNormal := base.Normal()
	var direction float64
	for i, sec := range loft.sections {
		if !sec.closed {
			return nil, fmt.Errorf("第 %d 个截面未闭合", i+1)
		}
		if sec.approx {
			return nil, fmt.Errorf("第 %d 个截面包含近似曲线，暂不支持封口成体", i+1)
		}
		if i == 0 {
			continue
		}
		if loft.interpolation != nil {
			direction = loft.interpolation.direction
			continue
		}
		if baseNormal.Cross(sec.plane.Normal()).Len() > 1e-7 {
			return nil, fmt.Errorf("直纹实体放样截面需位于平行平面")
		}
		step := sec.plane.Origin.Sub(loft.sections[i-1].plane.Origin).Dot(baseNormal)
		if !isFinite(step) || math.Abs(step) < 1e-6 || step*direction < 0 {
			return nil, fmt.Errorf("第 %d 个截面与前一截面重合或顺序折返", i+1)
		}
		direction = step
	}

	u, _, err := loft.samples()
	if err != nil {
		return nil, err
	}
	cols := len(u)
	if cols < 3 {
		return nil, fmt.Errorf("截面采样退化")
	}

	m, err := loft.mesh(id)
	if err != nil {
		return nil, err
	}
	if len(m.Verts) < 2*cols || len(m.Verts)%cols != 0 {
		return nil, fmt.Errorf("直纹侧壁顶点布局异常")
	}
	if m.Faces == nil {
		m.Faces = map[TopoID]FaceSurface{}
	}

	topOff := len(m.Verts) - cols
	start2D := make([]Vec2, cols)
	end2D := make([]Vec2, cols)
	for i := range cols {
		start2D[i] = base.ToLocal(m.Verts[i])
		end2D[i] = base.ToLocal(m.Verts[topOff+i])
	}
	// When the final plane is tilted we can triangulate its orthogonal
	// projection onto the first plane. The monotonicity and end-plane
	// checks ensure a non-singular projection with consistent winding.
	startArea := SignedArea(start2D)
	endArea := SignedArea(end2D)
	if !isFinite(startArea) || math.Abs(startArea) < exactAreaTol || !isFinite(endArea) || math.Abs(endArea) < exactAreaTol {
		return nil, fmt.Errorf("封盖截面面积退化")
	}

	reverseOrder := direction < 0
	loftDir := baseNormal
	if reverseOrder {
		loftDir = baseNormal.Scale(-1)
	}

	// Side wall from loft.mesh(id) faces outward iff ring winding in base
	// opposes reverseOrder; otherwise flip side triangles and planar normals.
	sideInward := (startArea > 0) == reverseOrder
	if sideInward {
		for i := range m.Tris {
			m.Tris[i][1], m.Tris[i][2] = m.Tris[i][2], m.Tris[i][1]
		}
		for fid, sf := range m.Faces {
			if sf.Planar {
				sf.Normal = sf.Normal.Scale(-1)
				m.Faces[fid] = sf
			}
		}
	}

	tipNormal := loft.sections[len(loft.sections)-1].plane.Normal()
	if tipNormal.Dot(loftDir) < 0 {
		tipNormal = tipNormal.Scale(-1)
	}
	capBotID := makeFaceID(id, "cap_bot")
	capTopID := makeFaceID(id, "cap_top")
	if loft.interpolation != nil && loft.interpolation.control != nil {
		capBotID, capTopID = makeFaceID(id, "loft_cap0"), makeFaceID(id, "loft_cap1")
	}
	m.Faces[capBotID] = FaceSurface{
		ID:        capBotID,
		FeatureID: id,
		Kind:      SurfacePlane,
		Origin:    loft.sections[0].plane.Origin,
		Normal:    loftDir.Scale(-1),
		Planar:    true,
	}
	m.Faces[capTopID] = FaceSurface{
		ID:        capTopID,
		FeatureID: id,
		Kind:      SurfacePlane,
		Origin:    loft.sections[len(loft.sections)-1].plane.Origin,
		Normal:    tipNormal,
		Planar:    true,
	}

	*rims = loftRims{cols: cols, caps: [2]TopoID{capBotID, capTopID}, start2D: start2D, end2D: end2D, reverse: reverseOrder}
	return m, nil
}

func (loft *surfaceLoft) cappedMesh(id string) (*Mesh, error) {
	var rims loftRims
	m, err := loft.wallMesh(id, &rims)
	if err != nil {
		return nil, err
	}
	topOff := len(m.Verts) - rims.cols
	startCapTris, err := triangulateCapRing(rims.start2D, 0, rims.reverse)
	if err != nil {
		return nil, fmt.Errorf("起始封盖三角剖分失败：%w", err)
	}
	endCapTris, err := triangulateCapRing(rims.end2D, topOff, !rims.reverse)
	if err != nil {
		return nil, fmt.Errorf("终止封盖三角剖分失败：%w", err)
	}

	m.Tris = append(m.Tris, startCapTris...)
	for range startCapTris {
		m.FaceIDs = append(m.FaceIDs, rims.caps[0])
	}
	m.Tris = append(m.Tris, endCapTris...)
	for range endCapTris {
		m.FaceIDs = append(m.FaceIDs, rims.caps[1])
	}

	return checkLoftMesh(m)
}

func checkLoftMesh(m *Mesh) (*Mesh, error) {
	if len(m.FaceIDs) != len(m.Tris) {
		return nil, fmt.Errorf("封口网格面标识数量不匹配")
	}
	topo, err := analyzeSurfaceTopology(m)
	if err != nil {
		return nil, fmt.Errorf("封口网格拓扑检查失败：%w", err)
	}
	if topo.loops != 0 || !topo.hasClosedComponent {
		return nil, fmt.Errorf("封口网格未闭合（存在 %d 个开放边界环）", topo.loops)
	}
	vol := m.SignedVolume()
	if !isFinite(vol) || vol <= 1e-9 {
		return nil, fmt.Errorf("封口网格体积无效（%.6g）", vol)
	}
	return m, nil
}

// triangulateCapRing triangulates a simple closed 2D ring without dropping any
// collinear boundary vertices. It ear-clips the essential corner polygon and
// then fan-splits every boundary edge that spans intermediate collinear points.
func triangulateCapRing(pts []Vec2, ringOffset int, wantCCW bool) ([]Tri, error) {
	n := len(pts)
	if n < 3 {
		return nil, fmt.Errorf("封盖环顶点数不足")
	}
	area := SignedArea(pts)
	if !isFinite(area) || math.Abs(area) < exactAreaTol {
		return nil, fmt.Errorf("封盖环退化")
	}

	order := make([]int, n)
	if area > 0 {
		for i := range n {
			order[i] = i
		}
	} else {
		for i := range n {
			order[i] = n - 1 - i
		}
	}

	cornerPos := make([]int, 0, n)
	for i := range n {
		prev := pts[order[(i+n-1)%n]]
		cur := pts[order[i]]
		next := pts[order[(i+1)%n]]
		v1 := cur.Sub(prev)
		v2 := next.Sub(cur)
		l1, l2 := v1.Len(), v2.Len()
		if !isFinite(l1) || !isFinite(l2) || l1 <= surfaceEdgeTol || l2 <= surfaceEdgeTol {
			return nil, fmt.Errorf("封盖环存在退化边")
		}
		if math.Abs(v1.Cross(v2)) <= capCollinearSinTol*l1*l2 && v1.Dot(v2) > 0 {
			continue
		}
		cornerPos = append(cornerPos, i)
	}
	m := len(cornerPos)
	if m < 3 {
		return nil, fmt.Errorf("封盖环有效角点不足")
	}

	corners := make([]Vec2, m)
	minX, maxX := math.Inf(1), math.Inf(-1)
	minY, maxY := math.Inf(1), math.Inf(-1)
	for k, pos := range cornerPos {
		p := pts[order[pos]]
		corners[k] = p
		minX, maxX = math.Min(minX, p.X), math.Max(maxX, p.X)
		minY, maxY = math.Min(minY, p.Y), math.Max(maxY, p.Y)
	}
	scale := math.Max(maxX-minX, maxY-minY)
	if !isFinite(scale) || scale <= surfaceEdgeTol {
		return nil, fmt.Errorf("封盖环尺寸退化")
	}
	cx, cy := 0.5*(minX+maxX), 0.5*(minY+maxY)
	normCorners := make([]Vec2, m)
	for k, p := range corners {
		normCorners[k] = V2((p.X-cx)/scale, (p.Y-cy)/scale)
	}

	raw := earClip(normCorners)
	if len(raw) != m-2 {
		return nil, fmt.Errorf("封盖三角剖分数量异常（期望 %d，实际 %d）", m-2, len(raw))
	}

	tris := make([]Tri, len(raw))
	for i, t := range raw {
		a, b, c := normCorners[t[0]], normCorners[t[1]], normCorners[t[2]]
		if b.Sub(a).Cross(c.Sub(a)) <= 1e-12 {
			return nil, fmt.Errorf("封盖三角剖分产生退化或反向三角面")
		}
		tris[i] = Tri{order[cornerPos[t[0]]], order[cornerPos[t[1]]], order[cornerPos[t[2]]]}
	}

	// Re-insert all collinear intermediate vertices by fan-splitting the unique
	// triangle incident to each subdivided boundary edge.
	for k := range m {
		startPos := cornerPos[k]
		endPos := cornerPos[(k+1)%m]
		steps := (endPos - startPos + n) % n
		if steps <= 1 {
			continue
		}
		u := order[startPos]
		v := order[endPos]
		ti, opp := findDirectedEdgeTri(tris, u, v)
		if ti < 0 {
			return nil, fmt.Errorf("封盖边界边 (%d -> %d) 未匹配三角面", u, v)
		}
		for s := range steps {
			p0 := order[(startPos+s)%n]
			p1 := order[(startPos+s+1)%n]
			tri := Tri{p0, p1, opp}
			if s == 0 {
				tris[ti] = tri
			} else {
				tris = append(tris, tri)
			}
		}
	}

	if len(tris) != n-2 {
		return nil, fmt.Errorf("封盖补齐后三角面数量异常（期望 %d，实际 %d）", n-2, len(tris))
	}

	out := make([]Tri, len(tris))
	for i, t := range tris {
		if wantCCW {
			out[i] = Tri{ringOffset + t[0], ringOffset + t[1], ringOffset + t[2]}
		} else {
			out[i] = Tri{ringOffset + t[0], ringOffset + t[2], ringOffset + t[1]}
		}
	}
	return out, nil
}

func findDirectedEdgeTri(tris []Tri, u, v int) (int, int) {
	for i, t := range tris {
		switch {
		case t[0] == u && t[1] == v:
			return i, t[2]
		case t[1] == u && t[2] == v:
			return i, t[0]
		case t[2] == u && t[0] == v:
			return i, t[1]
		}
	}
	return -1, -1
}

// Keep this a trial operation. A missed cut or an entirely removed body
// must leave the previous bodies and their reference IDs intact.
func checkedProfileCut(bodies []*Mesh, tool *Mesh) ([]*Mesh, error) {
	if len(bodies) == 0 {
		return nil, fmt.Errorf("切除前需要已有实体")
	}
	result := make([]*Mesh, len(bodies))
	low, high := tool.Bounds()
	changed := false
	for i, body := range bodies {
		result[i] = body
		a, b := body.Bounds()
		if !aabbOverlap(a, b, low, high, 0) {
			continue
		}
		after := Subtract(body, tool)
		if after == nil || len(after.Tris) == 0 || after.Volume() < 1e-8 {
			return nil, fmt.Errorf("切除会移除整个实体，请调整截面")
		}
		volume := body.Volume()
		if !isFinite(after.Volume()) || after.Volume() > volume+max(1e-7, volume*1e-9) {
			return nil, fmt.Errorf("切除后体积异常，请检查截面")
		}
		if volume-after.Volume() > max(1e-8, volume*1e-11) {
			changed = true
			result[i] = after
		}
	}
	if !changed {
		return nil, fmt.Errorf("切除轮廓未去除实体材料，请检查截面和位置")
	}
	return result, nil
}
