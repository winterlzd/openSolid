package cad

import (
	"fmt"
	"math"
	"slices"
)

func (f *Feature) validateAdvancedSurface() error {
	if f.Reverse || f.Sheet != nil || f.PathCurveID != "" {
		return fmt.Errorf("请按边界或截面的选取顺序指定曲面方向")
	}
	ids := f.ProfileSketchIDs
	switch f.Kind {
	case FeatSurfaceNurbs:
		if f.SketchID != "" || f.SecondSketchID != "" || len(ids) > 0 || f.Net == nil {
			return fmt.Errorf("NURBS 曲面只使用独立控制网")
		}
		_, err := f.Net.patch()
		return err
	case FeatSurfaceFill:
		if f.SketchID == "" || len(ids) != 0 || f.SecondSketchID != "" {
			return fmt.Errorf("填充曲面需要一个平面闭环草图")
		}
		return nil
	case FeatSurfaceKnit:
		ids = f.SurfaceIDs
		if len(ids) < 2 || len(ids) > maxSurfaceProfiles || f.SketchID != "" || f.SecondSketchID != "" || len(f.ProfileSketchIDs) > 0 {
			return fmt.Errorf("缝合需要 2 到 %d 个未消耗的相邻曲面", maxSurfaceProfiles)
		}
	case FeatSurfaceBlend, FeatSurfaceBoundary:
		if f.Network != nil {
			if _, _, err := f.Network.Size(len(ids)); err != nil {
				return err
			}
			if f.Network.Points != nil {
				if f.SketchID != "" || f.SecondSketchID != "" {
					return fmt.Errorf("点阵插值不接受草图引用")
				}
				return nil
			}
		} else if f.Kind == FeatSurfaceBoundary && len(ids) != 4 {
			return fmt.Errorf("边界曲面需要依次选取四条首尾相接的开放草图")
		}
		if f.Kind == FeatSurfaceBlend {
			if err := f.validateBlendEnds(); err != nil {
				return err
			}
			if f.surfaceBridge() {
				return nil
			}
			if len(ids) != 2 {
				return fmt.Errorf("混接曲面需要两个平行草图截面")
			}
			switch f.Continuity {
			case "", "G0", "G1", "G2":
			default:
				return fmt.Errorf("混接连续性需为 G0、G1 或 G2")
			}
		}
		if f.SketchID != "" && f.SketchID != ids[0] || f.SecondSketchID != "" && f.SecondSketchID != ids[1] {
			return fmt.Errorf("曲面截面顺序与草图引用不一致")
		}
	}
	for i, id := range ids {
		if id == "" || slices.Contains(ids[:i], id) {
			return fmt.Errorf("第 %d 个引用为空或重复", i+1)
		}
	}
	return nil
}

func (d *Document) advancedSurfaceMesh(f *Feature, info *SurfaceBody) (*Mesh, bool, error) {
	switch f.Kind {
	case FeatSurfaceNurbs:
		p, err := f.Net.patch()
		if err != nil {
			return nil, false, err
		}
		info.PatchCount = 1
		mesh, err := p.mesh(f.ID)
		return mesh, false, err
	case FeatSurfaceBoundary:
		if f.Network != nil {
			nu, nv, e := f.Network.Size(len(f.ProfileSketchIDs))
			if e == nil {
				info.PatchCount = (nu - 1) * (nv - 1)
			}
			mesh, err := d.networkMesh(f)
			return mesh, false, err
		}
		sides, err := d.coonsSides(f)
		if err != nil {
			return nil, false, err
		}
		mesh, err := coonsPatch(f, sides)
		if err != nil {
			return nil, false, err
		}
		ps, exactErr := coonsPatches(sides, f.RationalPatch)
		info.PatchCount = len(ps)
		return mesh, exactErr != nil, nil
	case FeatSurfaceBlend:
		loft, err := d.surfaceSections(f)
		if err != nil {
			return nil, false, err
		}
		mesh, err := loft.meshWithLaw(f.ID, f.blendLaw())
		if err != nil {
			return nil, false, err
		}
		ps, exactErr := loft.blendPatches(f)
		info.PatchCount = len(ps)
		return mesh, exactErr != nil, nil
	}
	return nil, false, fmt.Errorf("未知曲面类型 %s", f.Kind)
}

// Position, tangent or curvature matching to straight continuations along
// the common section normal. The default quintic has zero first and second
// derivative at each end, the cubic only zero first derivative.
func blendWeight(t float64, continuity string) float64 {
	switch continuity {
	case "G0":
		return t
	case "G1":
		return t * t * (3 - 2*t)
	default:
		return t * t * t * (10 + t*(-15+6*t))
	}
}

func fillSurface(id string, sec surfaceSection) (*Mesh, error) {
	if !sec.closed {
		return nil, fmt.Errorf("填充曲面需要闭合草图")
	}
	row := surfaceLoft{sections: []surfaceSection{sec}, breaks: sec.knots, closed: true}
	u, _, err := row.samples()
	if err != nil {
		return nil, err
	}
	m := NewMesh()
	points := make([]Vec2, len(u))
	for i, t := range u {
		p := sec.point(t)
		points[i] = sec.plane.ToLocal(p)
		m.Verts = append(m.Verts, p)
	}
	m.Tris = earClip(points)
	if len(m.Tris) != len(points)-2 || len(m.Tris) == 0 {
		return nil, fmt.Errorf("未能完整填充闭环，请检查小边或重叠段")
	}
	for _, tri := range m.Tris {
		a, b, c := points[tri[0]], points[tri[1]], points[tri[2]]
		if b.Sub(a).Cross(c.Sub(a)) <= 0 {
			return nil, fmt.Errorf("填充产生翻转三角面，请检查自交")
		}
	}
	fid := makeFaceID(id, "fill")
	m.Faces = map[TopoID]FaceSurface{fid: {ID: fid, FeatureID: id, Kind: SurfacePlane, Planar: true, Normal: sec.plane.Normal(), Origin: sec.plane.Origin}}
	m.FaceIDs = slices.Repeat([]TopoID{fid}, len(m.Tris))
	return m, nil
}

// The four chains are given in loop order. Their individual drawing
// directions need not agree. Orient opposite sides in the same parameter
// direction after checking all four corners.
func orientPatch(s *[4]surfaceSection) error {
	flip := func(i int) {
		s[i].segs = reverseExactLoop(s[i].segs)
		s[i].parameterize(false)
	}
	if s[0].point(1).Dist(s[1].point(0)) > surfaceJoinTol && s[0].point(1).Dist(s[1].point(1)) > surfaceJoinTol {
		flip(0)
	}
	for i := 1; i < 4; i++ {
		if s[i-1].point(1).Dist(s[i].point(0)) > surfaceJoinTol {
			flip(i)
		}
	}
	for i := range s {
		if s[i].point(1).Dist(s[(i+1)%4].point(0)) > surfaceJoinTol {
			return fmt.Errorf("第 %d 条边界与下一条不相接", i+1)
		}
	}
	flip(2)
	flip(3)
	return nil
}

func patchKnots(a, b surfaceSection, divisions int) ([]float64, error) {
	var u []float64
	for i := 1; i < divisions; i++ {
		u = append(u, float64(i)/float64(divisions))
	}
	for _, s := range []surfaceSection{a, b} {
		row := surfaceLoft{sections: []surfaceSection{s}, breaks: s.knots}
		x, _, err := row.samples()
		if err != nil {
			return nil, err
		}
		u = append(u, x...)
		u = append(u, s.rational...)
	}
	slices.Sort(u)
	return slices.CompactFunc(u, func(a, b float64) bool { return math.Abs(a-b) < 1e-12 }), nil
}

func (d *Document) coonsSides(f *Feature) ([4]surfaceSection, error) {
	var s [4]surfaceSection
	for i, id := range f.ProfileSketchIDs {
		sec, err := makePatchSection(d.Sketch(id), f.RationalPatch)
		if err != nil {
			return s, fmt.Errorf("第 %d 条边界，%w", i+1, err)
		}
		if sec.closed {
			return s, fmt.Errorf("第 %d 条边界需为开放曲线", i+1)
		}
		s[i] = sec
	}
	if err := orientPatch(&s); err != nil {
		return s, err
	}
	if f.RationalPatch {
		for _, pair := range [][2]int{{0, 2}, {3, 1}} {
			i, j := pair[0], pair[1]
			ts := patchBreaks(s[i], s[j])
			s[i].rational, s[j].rational = ts, ts
		}
	}
	return s, nil
}

func coonsPatch(f *Feature, s [4]surfaceSection) (*Mesh, error) {
	a, b, c, e := s[0].point(0), s[0].point(1), s[2].point(1), s[2].point(0)
	normal := c.Sub(a).Cross(e.Sub(b)).Unit()
	if normal.Len() < .9 {
		return nil, fmt.Errorf("四角退化或边界交叉")
	}
	// Nonplanar patches need intermediate rows even with four straight
	// sides. Preserve simple planar straight sides without extra seams.
	divisions := 1
	for _, side := range s {
		for i, t := range side.knots[:len(side.segs)] {
			mid := (t + side.knots[i+1]) / 2
			if math.Abs(side.point(t).Sub(a).Dot(normal)) > surfaceJoinTol ||
				math.Abs(side.point(mid).Sub(a).Dot(normal)) > surfaceJoinTol {
				divisions = 16
				break
			}
		}
	}
	u, err := patchKnots(s[0], s[2], divisions)
	if err != nil {
		return nil, err
	}
	v, err := patchKnots(s[3], s[1], divisions)
	if err != nil {
		return nil, err
	}
	if 2*(len(u)-1)*(len(v)-1) > 120000 {
		return nil, fmt.Errorf("边界曲面细分过多，请简化曲线")
	}
	m := NewMesh()
	for j, y := range v {
		left, right := s[3].point(y), s[1].point(y)
		for i, x := range u {
			bottom, top := s[0].point(x), s[2].point(x)
			// Sum two transfinite interpolants, subtract their common
			// bilinear corner patch. Work with local offsets for stability.
			p := coonsPoint(a, b, c, e, bottom, top, left, right, x, y)
			m.Verts = append(m.Verts, p)
			if i == 0 || j == 0 {
				continue
			}
			n := len(m.Verts) - 1
			k := n - len(u)
			for _, t := range [2]Tri{{k - 1, k, n}, {k - 1, n, n - 1}} {
				o := m.Verts[t[0]]
				cross := m.Verts[t[1]].Sub(o).Cross(m.Verts[t[2]].Sub(o))
				if cross.Dot(normal) <= surfaceAreaTol {
					return nil, fmt.Errorf("边界曲面折叠或退化，请调整边界及顺序")
				}
				m.Tris = append(m.Tris, t)
			}
		}
	}
	fid := makeFaceID(f.ID, "boundary")
	m.Faces = map[TopoID]FaceSurface{fid: {ID: fid, FeatureID: f.ID, Kind: SurfaceGeneral, Origin: a}}
	m.FaceIDs = slices.Repeat([]TopoID{fid}, len(m.Tris))
	return m, nil
}
