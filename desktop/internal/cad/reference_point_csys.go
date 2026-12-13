package cad

import (
	"fmt"
	"math"
	"strings"
)

func topoOwnerRolledBack(res *BuildResult, id TopoID) bool {
	if res == nil || len(res.RolledBack) == 0 || id == "" {
		return false
	}
	for _, face := range strings.Split(strings.TrimPrefix(string(id), "edge:"), "|") {
		owner, _, ok := strings.Cut(face, ":")
		if ok && res.RolledBack[owner] {
			return true
		}
	}
	return false
}

func refPointRolledBack(res *BuildResult, pt *RefPoint) bool {
	if res == nil || len(res.RolledBack) == 0 || pt == nil {
		return false
	}
	if topoOwnerRolledBack(res, pt.FaceID) ||
		topoOwnerRolledBack(res, pt.EdgeID) ||
		topoOwnerRolledBack(res, pt.SecondEdge) ||
		topoOwnerRolledBack(res, pt.VertexFace) ||
		topoOwnerRolledBack(res, pt.VertexEdge) {
		return true
	}
	return res.RolledBack[pt.AxisID] || res.RolledBack[pt.SecondAxis] ||
		res.RolledBack[pt.PlaneRef] || res.RolledBack[pt.PointRef]
}

func refCSYSRolledBack(res *BuildResult, cs *RefCSYS) bool {
	if res == nil || len(res.RolledBack) == 0 || cs == nil {
		return false
	}
	if res.RolledBack[cs.OriginRefID] ||
		topoOwnerRolledBack(res, cs.OriginFaceID) ||
		topoOwnerRolledBack(res, cs.OriginEdgeID) {
		return true
	}
	for _, ref := range []struct {
		kind string
		id   string
	}{
		{cs.XAxisKind, cs.XAxisRefID},
		{cs.YAxisKind, cs.YAxisRefID},
		{cs.ZAxisKind, cs.ZAxisRefID},
	} {
		if ref.id == "" {
			continue
		}
		if res.RolledBack[ref.id] || ((ref.kind == "edge" || ref.kind == "face_normal") && topoOwnerRolledBack(res, TopoID(ref.id))) {
			return true
		}
	}
	return false
}

// IsValid reports whether the coordinate system holds a valid orthonormal right-handed frame.
func (c *RefCSYS) IsValid() bool {
	if c == nil {
		return false
	}
	if c.XAxis.Len() < 0.5 || c.YAxis.Len() < 0.5 || c.ZAxis.Len() < 0.5 {
		return false
	}
	return c.XAxis.Cross(c.YAxis).Dot(c.ZAxis) > 0.5
}

// WorldToLocal converts a 3D point from world coordinates into this coordinate system.
func (c *RefCSYS) WorldToLocal(p Vec3) Vec3 {
	if c == nil || !c.IsValid() {
		return p
	}
	d := p.Sub(c.Origin)
	return V3(d.Dot(c.XAxis), d.Dot(c.YAxis), d.Dot(c.ZAxis))
}

// WorldDirToLocal converts a 3D direction vector from world coordinates into this coordinate system.
func (c *RefCSYS) WorldDirToLocal(v Vec3) Vec3 {
	if c == nil || !c.IsValid() {
		return v
	}
	return V3(v.Dot(c.XAxis), v.Dot(c.YAxis), v.Dot(c.ZAxis))
}

// LocalToWorld converts a 3D point from this coordinate system into world coordinates.
func (c *RefCSYS) LocalToWorld(p Vec3) Vec3 {
	if c == nil || !c.IsValid() {
		return p
	}
	return c.Origin.
		Add(c.XAxis.Scale(p.X)).
		Add(c.YAxis.Scale(p.Y)).
		Add(c.ZAxis.Scale(p.Z))
}

// LocalDirToWorld converts a 3D direction vector from this coordinate system into world coordinates.
func (c *RefCSYS) LocalDirToWorld(v Vec3) Vec3 {
	if c == nil || !c.IsValid() {
		return v
	}
	return c.XAxis.Scale(v.X).
		Add(c.YAxis.Scale(v.Y)).
		Add(c.ZAxis.Scale(v.Z))
}

// LocalToWorldMat4 returns the rigid transformation matrix from local CSYS space to world space.
func (c *RefCSYS) LocalToWorldMat4() Mat4 {
	if c == nil || !c.IsValid() {
		return Identity4()
	}
	return Mat4{M: [16]float64{
		c.XAxis.X, c.XAxis.Y, c.XAxis.Z, 0,
		c.YAxis.X, c.YAxis.Y, c.YAxis.Z, 0,
		c.ZAxis.X, c.ZAxis.Y, c.ZAxis.Z, 0,
		c.Origin.X, c.Origin.Y, c.Origin.Z, 1,
	}}
}

// WorldToLocalMat4 returns the rigid inverse transformation matrix from world space to local CSYS space.
func (c *RefCSYS) WorldToLocalMat4() Mat4 {
	if c == nil || !c.IsValid() {
		return Identity4()
	}
	tx := -c.Origin.Dot(c.XAxis)
	ty := -c.Origin.Dot(c.YAxis)
	tz := -c.Origin.Dot(c.ZAxis)
	return Mat4{M: [16]float64{
		c.XAxis.X, c.YAxis.X, c.ZAxis.X, 0,
		c.XAxis.Y, c.YAxis.Y, c.ZAxis.Y, 0,
		c.XAxis.Z, c.YAxis.Z, c.ZAxis.Z, 0,
		tx, ty, tz, 1,
	}}
}

// BindVertexToTopology locates the closest topological edge endpoint (or face vertex)
// matching hint within tol, returning parametric edge lineage when available.
func BindVertexToTopology(bodies []*Mesh, hint Vec3, tol float64) (edgeID TopoID, endIdx int, faceID TopoID, snapped Vec3, found bool) {
	if tol <= 0 {
		tol = 1e-3
	}
	set := sourceTopology(bodies)
	bestDist := tol
	for _, tess := range set {
		if tess == nil {
			continue
		}
		for _, eg := range tess.EdgeGroups {
			if d := eg.Start.Dist(hint); d <= bestDist {
				bestDist = d
				edgeID = eg.ID
				endIdx = 0
				snapped = eg.Start
				found = true
			}
			if d := eg.End.Dist(hint); d <= bestDist {
				bestDist = d
				edgeID = eg.ID
				endIdx = 1
				snapped = eg.End
				found = true
			}
		}
	}
	if found {
		return edgeID, endIdx, "", snapped, true
	}
	for _, tess := range set {
		if tess == nil {
			continue
		}
		for _, fg := range tess.FaceGroups {
			start := fg.TriStart * 9
			end := (fg.TriStart + fg.TriCount) * 9
			if end > len(tess.Positions) {
				continue
			}
			for i := start; i < end; i += 3 {
				v := V3(tess.Positions[i], tess.Positions[i+1], tess.Positions[i+2])
				if d := v.Dist(hint); d <= bestDist {
					bestDist = d
					faceID = fg.ID
					snapped = v
					found = true
				}
			}
		}
	}
	return "", 0, faceID, snapped, found
}

// BuildRefPoint evaluates and updates rp.Pos from its parametric definition.
func BuildRefPoint(d *Document, res *BuildResult, rp *RefPoint) error {
	var set topologySet
	if res != nil && len(res.Bodies) > 0 {
		set = sourceTopology(res.Bodies)
	}
	return buildRefPointWithTopo(d, res, set, rp)
}

func buildRefPointWithTopo(d *Document, res *BuildResult, set topologySet, rp *RefPoint) error {
	if rp == nil {
		return fmt.Errorf("参考点为空")
	}
	if rp.Suppressed {
		return nil
	}
	switch rp.Kind {
	case "", "coords":
		if math.IsNaN(rp.Pos.X) || math.IsNaN(rp.Pos.Y) || math.IsNaN(rp.Pos.Z) ||
			math.IsInf(rp.Pos.X, 0) || math.IsInf(rp.Pos.Y, 0) || math.IsInf(rp.Pos.Z, 0) {
			return fmt.Errorf("参考点坐标无效")
		}
		return nil

	case "arc_center":
		if rp.EdgeID != "" {
			eg, _, err := set.edge(rp.EdgeID)
			if err != nil {
				return err
			}
			if eg.CurveKind == "circle" || eg.CurveKind == "arc" {
				rp.Pos = eg.Center
				return nil
			}
			if c, _, _, ok := fitCirclePoints(eg.Points); ok {
				rp.Pos = c
				return nil
			}
			return fmt.Errorf("边线 %s 不是圆或圆弧，无法求圆心", rp.EdgeID)
		}
		if rp.FaceID != "" {
			fg, _, err := set.face(rp.FaceID)
			if err != nil {
				return err
			}
			switch fg.SurfaceKind {
			case SurfaceCylinder, SurfaceCone, SurfaceSphere:
				rp.Pos = fg.Origin
				return nil
			default:
				return fmt.Errorf("面 %s 不是圆柱、圆锥或球面，无法求圆心", rp.FaceID)
			}
		}
		return fmt.Errorf("圆弧中心模式需要选择圆/圆弧边或圆柱面")

	case "face_center":
		if rp.FaceID == "" {
			return fmt.Errorf("面中心模式需要选择一个面")
		}
		fg, bodyIdx, err := set.face(rp.FaceID)
		if err != nil {
			return err
		}
		centroid, ok := faceAreaCentroid(set[bodyIdx], fg)
		if !ok {
			centroid = fg.Origin
		}
		rp.Pos = centroid
		return nil

	case "vertex":
		if rp.VertexEdge != "" {
			eg, _, err := set.edge(rp.VertexEdge)
			if err != nil {
				return err
			}
			if rp.VertexEnd == 1 {
				rp.Pos = eg.End
			} else {
				rp.Pos = eg.Start
			}
			return nil
		}
		if rp.VertexFace != "" && rp.VertexHint != nil {
			fg, bodyIdx, err := set.face(rp.VertexFace)
			if err != nil {
				return err
			}
			v, ok := closestVertexOnFace(set[bodyIdx], fg, *rp.VertexHint)
			if !ok {
				return fmt.Errorf("无法在面 %s 上解析顶点", rp.VertexFace)
			}
			rp.Pos = v
			return nil
		}
		if rp.VertexHint != nil {
			rp.Pos = *rp.VertexHint
			return nil
		}
		return fmt.Errorf("顶点模式需要选择模型顶点")

	case "along_curve":
		if rp.EdgeID == "" {
			return fmt.Errorf("沿曲线模式需要选择一条边线")
		}
		eg, _, err := set.edge(rp.EdgeID)
		if err != nil {
			return err
		}
		pts := eg.Points
		if len(pts) < 2 {
			pts = []Vec3{eg.Start, eg.End}
		}
		totalLen := polylineLength3D(pts)
		if totalLen < 1e-9 {
			return fmt.Errorf("边线 %s 长度为零", rp.EdgeID)
		}
		var targetDist float64
		if rp.UseDist {
			if rp.Distance < 0 || rp.Distance > totalLen+1e-6 {
				return fmt.Errorf("距离 %.3f mm 超出边线长度 %.3f mm", rp.Distance, totalLen)
			}
			targetDist = math.Max(0, math.Min(totalLen, rp.Distance))
			if rp.Flip {
				targetDist = totalLen - targetDist
			}
		} else {
			if rp.Ratio < 0 || rp.Ratio > 1 {
				return fmt.Errorf("百分比比例 %.4f 必须在 0 到 1 之间", rp.Ratio)
			}
			r := rp.Ratio
			if rp.Flip {
				r = 1 - r
			}
			targetDist = r * totalLen
		}
		rp.Pos = samplePolylineAtDist3D(pts, targetDist)
		return nil

	case "intersection":
		return resolveIntersectionPoint(d, res, set, rp)

	case "projection":
		return resolveProjectionPoint(d, res, set, rp)

	default:
		return fmt.Errorf("未知参考点类型: %s", rp.Kind)
	}
}

func resolveIntersectionPoint(d *Document, res *BuildResult, set topologySet, rp *RefPoint) error {
	// Collect up to two lines (from edges/axes) and up to one plane (from PlaneRef/FaceID).
	type line3 struct{ o, dir Vec3 }
	var lines []line3

	addEdgeLine := func(id TopoID) error {
		eg, _, err := set.edge(id)
		if err != nil {
			return err
		}
		o, dir, err := edgeAxis(eg, Vec3{})
		if err != nil {
			return err
		}
		lines = append(lines, line3{o: o, dir: dir})
		return nil
	}
	addRefAxisLine := func(id string) error {
		if d == nil {
			return fmt.Errorf("找不到基准轴 %s", id)
		}
		ax := d.RefAxisByID(id)
		if ax == nil {
			return fmt.Errorf("找不到基准轴 %s", id)
		}
		if res != nil && res.AxisErrors[id] != "" {
			return fmt.Errorf("基准轴 %s 无效：%s", ax.Name, res.AxisErrors[id])
		}
		if ax.Dir.Len() < 0.5 {
			return fmt.Errorf("基准轴 %s 方向无效", ax.Name)
		}
		lines = append(lines, line3{o: ax.Origin, dir: ax.Dir.Unit()})
		return nil
	}

	if rp.EdgeID != "" {
		if err := addEdgeLine(rp.EdgeID); err != nil {
			return err
		}
	}
	if rp.SecondEdge != "" {
		if err := addEdgeLine(rp.SecondEdge); err != nil {
			return err
		}
	}
	if rp.AxisID != "" {
		if err := addRefAxisLine(rp.AxisID); err != nil {
			return err
		}
	}
	if rp.SecondAxis != "" {
		if err := addRefAxisLine(rp.SecondAxis); err != nil {
			return err
		}
	}

	hasPlane := rp.PlaneRef != "" || rp.FaceID != ""
	if hasPlane {
		if len(lines) < 1 {
			return fmt.Errorf("直线与平面求交需要选择一条边线或基准轴")
		}
		pl, err := resolveDatumPlane(d, res, set, rp.PlaneRef, rp.FaceID)
		if err != nil {
			return err
		}
		n := pl.Normal()
		l := lines[0]
		denom := n.Dot(l.dir)
		if math.Abs(denom) < 1e-8 {
			return fmt.Errorf("直线与平面平行，无交点")
		}
		t := n.Dot(pl.Origin.Sub(l.o)) / denom
		rp.Pos = l.o.Add(l.dir.Scale(t))
		return nil
	}

	if len(lines) < 2 {
		return fmt.Errorf("交叉点模式需要选择两条边线/基准轴，或一条线与一个平面")
	}
	p, ok := intersectLines3D(lines[0].o, lines[0].dir, lines[1].o, lines[1].dir, 1e-2)
	if !ok {
		return fmt.Errorf("两条直线/基准轴平行或异面，无法求交点")
	}
	rp.Pos = p
	return nil
}

func resolveProjectionPoint(d *Document, res *BuildResult, set topologySet, rp *RefPoint) error {
	// Resolve source point.
	var src Vec3
	hasSrc := false
	switch {
	case rp.PointRef != "":
		if d == nil {
			return fmt.Errorf("找不到源参考点 %s", rp.PointRef)
		}
		other := d.RefPointByID(rp.PointRef)
		if other == nil || other.ID == rp.ID {
			return fmt.Errorf("找不到源参考点 %s", rp.PointRef)
		}
		if other.Suppressed {
			return fmt.Errorf("源参考点 %s 已被压缩", other.Name)
		}
		if res != nil && res.PointErrors[other.ID] != "" {
			return fmt.Errorf("源参考点 %s 失效：%s", other.Name, res.PointErrors[other.ID])
		}
		src, hasSrc = other.Pos, true
	case rp.VertexEdge != "":
		eg, _, err := set.edge(rp.VertexEdge)
		if err != nil {
			return err
		}
		if rp.VertexEnd == 1 {
			src = eg.End
		} else {
			src = eg.Start
		}
		hasSrc = true
	case rp.VertexHint != nil:
		src, hasSrc = *rp.VertexHint, true
	default:
		src, hasSrc = rp.Pos, true
	}
	if !hasSrc {
		return fmt.Errorf("投影模式需要指定源点")
	}

	// Project onto PlaneRef or FaceID.
	if rp.PlaneRef != "" {
		pl, err := resolveDatumPlane(d, res, set, rp.PlaneRef, "")
		if err != nil {
			return err
		}
		n := pl.Normal()
		rp.Pos = src.Sub(n.Scale(src.Sub(pl.Origin).Dot(n)))
		return nil
	}
	if rp.FaceID != "" {
		fg, bodyIdx, err := set.face(rp.FaceID)
		if err != nil {
			return err
		}
		if fg.Planar && fg.Normal.Len() > 0.5 {
			n := fg.Normal.Unit()
			rp.Pos = src.Sub(n.Scale(src.Sub(fg.Origin).Dot(n)))
			return nil
		}
		if fg.SurfaceKind == SurfaceCylinder && fg.Radius > 1e-9 && fg.Normal.Len() > 0.5 {
			ax := fg.Normal.Unit()
			projOnAxis := fg.Origin.Add(ax.Scale(src.Sub(fg.Origin).Dot(ax)))
			radial := src.Sub(projOnAxis)
			if radial.Len() > 1e-9 {
				rp.Pos = projOnAxis.Add(radial.Unit().Scale(fg.Radius))
				return nil
			}
		}
		closest, ok := closestPointOnFaceTriangles(set[bodyIdx], fg, src)
		if !ok {
			return fmt.Errorf("无法将点投影到面 %s", rp.FaceID)
		}
		rp.Pos = closest
		return nil
	}
	return fmt.Errorf("投影模式需要选择目标平面或实体面")
}

// BuildRefCSYS evaluates and stores cs.(Origin, XAxis, YAxis, ZAxis) from its parametric definition.
func BuildRefCSYS(d *Document, res *BuildResult, cs *RefCSYS) error {
	var set topologySet
	if res != nil && len(res.Bodies) > 0 {
		set = sourceTopology(res.Bodies)
	}
	return buildRefCSYSWithTopo(d, res, set, cs)
}

func buildRefCSYSWithTopo(d *Document, res *BuildResult, set topologySet, cs *RefCSYS) error {
	if cs == nil {
		return fmt.Errorf("参考坐标系为空")
	}
	if cs.Suppressed {
		return nil
	}

	// 1. Resolve Origin.
	origin, err := resolveCSYSOrigin(d, res, set, cs)
	if err != nil {
		return err
	}

	// 2. Resolve optional X, Y, Z directions.
	xDir, hasX, err := resolveCSYSDirection(d, res, set, cs.XAxisKind, cs.XAxisRefID, cs.XAxisVec, "X")
	if err != nil {
		return err
	}
	yDir, hasY, err := resolveCSYSDirection(d, res, set, cs.YAxisKind, cs.YAxisRefID, cs.YAxisVec, "Y")
	if err != nil {
		return err
	}
	zDir, hasZ, err := resolveCSYSDirection(d, res, set, cs.ZAxisKind, cs.ZAxisRefID, cs.ZAxisVec, "Z")
	if err != nil {
		return err
	}

	// 3. Build right-handed orthonormal basis via Gram-Schmidt.
	x, y, z, err := orthonormalizeCSYS(xDir, hasX, cs.FlipX, yDir, hasY, cs.FlipY, zDir, hasZ, cs.FlipZ)
	if err != nil {
		return err
	}

	cs.Origin = origin
	cs.XAxis = x
	cs.YAxis = y
	cs.ZAxis = z
	return nil
}

func resolveCSYSOrigin(d *Document, res *BuildResult, set topologySet, cs *RefCSYS) (Vec3, error) {
	switch cs.OriginKind {
	case "", "coords":
		return cs.OriginPoint, nil
	case "refPoint":
		if cs.OriginRefID == "" || d == nil {
			return Vec3{}, fmt.Errorf("坐标系原点缺少参考点标识")
		}
		pt := d.RefPointByID(cs.OriginRefID)
		if pt == nil {
			return Vec3{}, fmt.Errorf("找不到参考点 %s", cs.OriginRefID)
		}
		if pt.Suppressed {
			return Vec3{}, fmt.Errorf("原点参考点 %s 已被压缩", pt.Name)
		}
		if res != nil && res.PointErrors[pt.ID] != "" {
			return Vec3{}, fmt.Errorf("原点参考点 %s 失效：%s", pt.Name, res.PointErrors[pt.ID])
		}
		return pt.Pos, nil
	case "vertex":
		if cs.OriginEdgeID != "" {
			eg, _, err := set.edge(cs.OriginEdgeID)
			if err != nil {
				return Vec3{}, err
			}
			if cs.OriginEnd == 1 {
				return eg.End, nil
			}
			return eg.Start, nil
		}
		if cs.OriginFaceID != "" {
			fg, bodyIdx, err := set.face(cs.OriginFaceID)
			if err != nil {
				return Vec3{}, err
			}
			if v, ok := closestVertexOnFace(set[bodyIdx], fg, cs.OriginPoint); ok {
				return v, nil
			}
		}
		return cs.OriginPoint, nil
	case "face_center":
		if cs.OriginFaceID == "" {
			return Vec3{}, fmt.Errorf("面中心原点需要选择一个面")
		}
		fg, bodyIdx, err := set.face(cs.OriginFaceID)
		if err != nil {
			return Vec3{}, err
		}
		if c, ok := faceAreaCentroid(set[bodyIdx], fg); ok {
			return c, nil
		}
		return fg.Origin, nil
	case "arc_center":
		if cs.OriginEdgeID != "" {
			eg, _, err := set.edge(cs.OriginEdgeID)
			if err != nil {
				return Vec3{}, err
			}
			if eg.CurveKind == "circle" || eg.CurveKind == "arc" {
				return eg.Center, nil
			}
			if c, _, _, ok := fitCirclePoints(eg.Points); ok {
				return c, nil
			}
			return Vec3{}, fmt.Errorf("边线 %s 不是圆或圆弧", cs.OriginEdgeID)
		}
		if cs.OriginFaceID != "" {
			fg, _, err := set.face(cs.OriginFaceID)
			if err != nil {
				return Vec3{}, err
			}
			if fg.SurfaceKind == SurfaceCylinder || fg.SurfaceKind == SurfaceCone || fg.SurfaceKind == SurfaceSphere {
				return fg.Origin, nil
			}
			return Vec3{}, fmt.Errorf("面 %s 不是圆柱、圆锥或球面", cs.OriginFaceID)
		}
		return Vec3{}, fmt.Errorf("圆心原点需要选择圆弧边或圆柱面")
	default:
		return Vec3{}, fmt.Errorf("未知坐标系原点类型: %s", cs.OriginKind)
	}
}

func resolveCSYSDirection(d *Document, res *BuildResult, set topologySet, kind, refID string, vec Vec3, axisLabel string) (Vec3, bool, error) {
	switch kind {
	case "", "default":
		return Vec3{}, false, nil
	case "vector":
		u := vec.Unit()
		if u.Len() < 0.5 {
			return Vec3{}, false, fmt.Errorf("%s 轴方向向量为零", axisLabel)
		}
		return u, true, nil
	case "edge":
		if refID == "" {
			return Vec3{}, false, fmt.Errorf("%s 轴缺少边线标识", axisLabel)
		}
		eg, _, err := set.edge(TopoID(refID))
		if err != nil {
			return Vec3{}, false, err
		}
		_, dir, err := edgeAxis(eg, Vec3{})
		if err != nil {
			return Vec3{}, false, err
		}
		return dir, true, nil
	case "refAxis":
		if refID == "" || d == nil {
			return Vec3{}, false, fmt.Errorf("%s 轴缺少基准轴标识", axisLabel)
		}
		ax := d.RefAxisByID(refID)
		if ax == nil {
			return Vec3{}, false, fmt.Errorf("找不到基准轴 %s", refID)
		}
		if res != nil && res.AxisErrors[refID] != "" {
			return Vec3{}, false, fmt.Errorf("基准轴 %s 失效：%s", ax.Name, res.AxisErrors[refID])
		}
		u := ax.Dir.Unit()
		if u.Len() < 0.5 {
			return Vec3{}, false, fmt.Errorf("基准轴 %s 方向无效", ax.Name)
		}
		return u, true, nil
	case "face_normal":
		if refID == "" {
			return Vec3{}, false, fmt.Errorf("%s 轴缺少面标识", axisLabel)
		}
		fg, _, err := set.face(TopoID(refID))
		if err != nil {
			return Vec3{}, false, err
		}
		u := fg.Normal.Unit()
		if u.Len() < 0.5 {
			return Vec3{}, false, fmt.Errorf("面 %s 法向无效", refID)
		}
		return u, true, nil
	case "plane_normal":
		pl, err := resolveDatumPlane(d, res, set, refID, "")
		if err != nil {
			return Vec3{}, false, err
		}
		u := pl.Normal()
		if u.Len() < 0.5 {
			return Vec3{}, false, fmt.Errorf("平面 %s 法向无效", refID)
		}
		return u, true, nil
	default:
		return Vec3{}, false, fmt.Errorf("未知 %s 轴方向类型: %s", axisLabel, kind)
	}
}

func orthonormalizeCSYS(
	xDir Vec3, hasX, flipX bool,
	yDir Vec3, hasY, flipY bool,
	zDir Vec3, hasZ, flipZ bool,
) (Vec3, Vec3, Vec3, error) {
	if hasX && flipX {
		xDir = xDir.Scale(-1)
	}
	if hasY && flipY {
		yDir = yDir.Scale(-1)
	}
	if hasZ && flipZ {
		zDir = zDir.Scale(-1)
	}

	pickFallbackPerp := func(primary, preferred, alt Vec3) Vec3 {
		cand := preferred.Sub(primary.Scale(preferred.Dot(primary)))
		if cand.Len() < 1e-4 {
			cand = alt.Sub(primary.Scale(alt.Dot(primary)))
		}
		return cand.Unit()
	}

	var x, y, z Vec3
	switch {
	case hasX && hasY:
		x = xDir.Unit()
		if x.Cross(yDir).Len() < 1e-6 {
			return Vec3{}, Vec3{}, Vec3{}, fmt.Errorf("X 轴与 Y 轴共线，无法构造坐标系")
		}
		y = yDir.Sub(x.Scale(yDir.Dot(x))).Unit()
		z = x.Cross(y).Unit()
		if flipZ {
			z = z.Scale(-1)
			y = z.Cross(x).Unit()
		}
	case hasX && hasZ:
		x = xDir.Unit()
		if x.Cross(zDir).Len() < 1e-6 {
			return Vec3{}, Vec3{}, Vec3{}, fmt.Errorf("X 轴与 Z 轴共线，无法构造坐标系")
		}
		z = zDir.Sub(x.Scale(zDir.Dot(x))).Unit()
		y = z.Cross(x).Unit()
		if flipY {
			y = y.Scale(-1)
			z = x.Cross(y).Unit()
		}
	case hasY && hasZ:
		y = yDir.Unit()
		if y.Cross(zDir).Len() < 1e-6 {
			return Vec3{}, Vec3{}, Vec3{}, fmt.Errorf("Y 轴与 Z 轴共线，无法构造坐标系")
		}
		z = zDir.Sub(y.Scale(zDir.Dot(y))).Unit()
		x = y.Cross(z).Unit()
		if flipX {
			x = x.Scale(-1)
			z = x.Cross(y).Unit()
		}
	case hasX:
		x = xDir.Unit()
		y = pickFallbackPerp(x, V3(0, 1, 0), V3(0, 0, 1))
		if flipY {
			y = y.Scale(-1)
		}
		z = x.Cross(y).Unit()
		if flipZ {
			z = z.Scale(-1)
			y = z.Cross(x).Unit()
		}
	case hasY:
		y = yDir.Unit()
		x = pickFallbackPerp(y, V3(1, 0, 0), V3(0, 0, 1))
		if flipX {
			x = x.Scale(-1)
		}
		z = x.Cross(y).Unit()
		if flipZ {
			z = z.Scale(-1)
			x = y.Cross(z).Unit()
		}
	case hasZ:
		z = zDir.Unit()
		x = pickFallbackPerp(z, V3(1, 0, 0), V3(0, 1, 0))
		if flipX {
			x = x.Scale(-1)
		}
		y = z.Cross(x).Unit()
		if flipY {
			y = y.Scale(-1)
			x = y.Cross(z).Unit()
		}
	default:
		x = V3(1, 0, 0)
		y = V3(0, 1, 0)
		if flipX {
			x = x.Scale(-1)
		}
		if flipY {
			y = y.Scale(-1)
		}
		z = x.Cross(y).Unit()
		if flipZ {
			z = z.Scale(-1)
			y = z.Cross(x).Unit()
		}
	}
	if x.Cross(y).Dot(z) < 0.99 {
		return Vec3{}, Vec3{}, Vec3{}, fmt.Errorf("无法构造右手正交坐标系")
	}
	return x, y, z, nil
}

// --- Geometry helpers for RefPoint & RefCSYS ---

func resolveDatumPlane(d *Document, res *BuildResult, set topologySet, planeRef string, faceID TopoID) (Plane, error) {
	if faceID != "" {
		fg, _, err := set.face(faceID)
		if err != nil {
			return Plane{}, err
		}
		if !fg.Planar {
			return Plane{}, fmt.Errorf("面 %s 不是平面", faceID)
		}
		return PlaneFromNormal(fg.Origin, fg.Normal), nil
	}
	switch planeRef {
	case "Front", "前视基准面":
		return PlaneXY(), nil
	case "Top", "上视基准面":
		return PlaneXZ(), nil
	case "Right", "右视基准面":
		return PlaneYZ(), nil
	}
	if planeRef != "" && d != nil {
		rp := d.RefPlaneByID(planeRef)
		if rp == nil {
			return Plane{}, fmt.Errorf("找不到基准面 %s", planeRef)
		}
		if res != nil && res.PlaneErrors[planeRef] != "" {
			return Plane{}, fmt.Errorf("基准面 %s 失效：%s", rp.Name, res.PlaneErrors[planeRef])
		}
		return rp.Plane, nil
	}
	return Plane{}, fmt.Errorf("找不到参考平面")
}

func faceAreaCentroid(tess *Tessellation, fg FaceGroup) (Vec3, bool) {
	if tess == nil || fg.TriCount <= 0 {
		return Vec3{}, false
	}
	start := fg.TriStart * 9
	end := (fg.TriStart + fg.TriCount) * 9
	if start < 0 || end > len(tess.Positions) {
		return Vec3{}, false
	}
	var areaSum float64
	var weighted Vec3
	for i := start; i < end; i += 9 {
		a := V3(tess.Positions[i], tess.Positions[i+1], tess.Positions[i+2])
		b := V3(tess.Positions[i+3], tess.Positions[i+4], tess.Positions[i+5])
		c := V3(tess.Positions[i+6], tess.Positions[i+7], tess.Positions[i+8])
		area := b.Sub(a).Cross(c.Sub(a)).Len() * 0.5
		if area > 1e-12 {
			areaSum += area
			weighted = weighted.Add(a.Add(b).Add(c).Scale(area / 3.0))
		}
	}
	if areaSum <= 1e-12 {
		return Vec3{}, false
	}
	return weighted.Scale(1.0 / areaSum), true
}

func closestVertexOnFace(tess *Tessellation, fg FaceGroup, hint Vec3) (Vec3, bool) {
	if tess == nil || fg.TriCount <= 0 {
		return Vec3{}, false
	}
	start := fg.TriStart * 9
	end := (fg.TriStart + fg.TriCount) * 9
	if start < 0 || end > len(tess.Positions) {
		return Vec3{}, false
	}
	bestDist := math.Inf(1)
	var best Vec3
	found := false
	for i := start; i < end; i += 3 {
		v := V3(tess.Positions[i], tess.Positions[i+1], tess.Positions[i+2])
		if d := v.Dist(hint); d < bestDist {
			bestDist = d
			best = v
			found = true
		}
	}
	return best, found
}

func closestPointOnFaceTriangles(tess *Tessellation, fg FaceGroup, p Vec3) (Vec3, bool) {
	if tess == nil || fg.TriCount <= 0 {
		return Vec3{}, false
	}
	start := fg.TriStart * 9
	end := (fg.TriStart + fg.TriCount) * 9
	if start < 0 || end > len(tess.Positions) {
		return Vec3{}, false
	}
	bestDist := math.Inf(1)
	var best Vec3
	found := false
	for i := start; i < end; i += 9 {
		a := V3(tess.Positions[i], tess.Positions[i+1], tess.Positions[i+2])
		b := V3(tess.Positions[i+3], tess.Positions[i+4], tess.Positions[i+5])
		c := V3(tess.Positions[i+6], tess.Positions[i+7], tess.Positions[i+8])
		q := closestPointOnTriangle(a, b, c, p)
		if d := q.Dist(p); d < bestDist {
			bestDist = d
			best = q
			found = true
		}
	}
	return best, found
}

func closestPointOnTriangle(a, b, c, p Vec3) Vec3 {
	ab := b.Sub(a)
	ac := c.Sub(a)
	ap := p.Sub(a)
	d1 := ab.Dot(ap)
	d2 := ac.Dot(ap)
	if d1 <= 0 && d2 <= 0 {
		return a
	}
	bp := p.Sub(b)
	d3 := ab.Dot(bp)
	d4 := ac.Dot(bp)
	if d3 >= 0 && d4 <= d3 {
		return b
	}
	vc := d1*d4 - d3*d2
	if vc <= 0 && d1 >= 0 && d3 <= 0 {
		v := d1 / (d1 - d3)
		return a.Add(ab.Scale(v))
	}
	cp := p.Sub(c)
	d5 := ab.Dot(cp)
	d6 := ac.Dot(cp)
	if d6 >= 0 && d5 <= d6 {
		return c
	}
	vb := d5*d2 - d1*d6
	if vb <= 0 && d2 >= 0 && d6 <= 0 {
		w := d2 / (d2 - d6)
		return a.Add(ac.Scale(w))
	}
	va := d3*d6 - d5*d4
	if va <= 0 && (d4-d3) >= 0 && (d5-d6) >= 0 {
		w := (d4 - d3) / ((d4 - d3) + (d5 - d6))
		return b.Add(c.Sub(b).Scale(w))
	}
	denom := 1.0 / (va + vb + vc)
	v := vb * denom
	w := vc * denom
	return a.Add(ab.Scale(v)).Add(ac.Scale(w))
}

func polylineLength3D(pts []Vec3) float64 {
	var total float64
	for i := 1; i < len(pts); i++ {
		total += pts[i].Dist(pts[i-1])
	}
	return total
}

func samplePolylineAtDist3D(pts []Vec3, dist float64) Vec3 {
	if len(pts) == 0 {
		return Vec3{}
	}
	if dist <= 0 || len(pts) == 1 {
		return pts[0]
	}
	var accum float64
	for i := 1; i < len(pts); i++ {
		seg := pts[i].Dist(pts[i-1])
		if accum+seg >= dist && seg > 1e-12 {
			t := (dist - accum) / seg
			return pts[i-1].Add(pts[i].Sub(pts[i-1]).Scale(t))
		}
		accum += seg
	}
	return pts[len(pts)-1]
}

func intersectLines3D(p1, d1, p2, d2 Vec3, skewTol float64) (Vec3, bool) {
	u := d1.Unit()
	v := d2.Unit()
	if u.Len() < 0.5 || v.Len() < 0.5 {
		return Vec3{}, false
	}
	w0 := p1.Sub(p2)
	b := u.Dot(v)
	denom := 1 - b*b
	if denom < 1e-10 {
		return Vec3{}, false // parallel
	}
	d := u.Dot(w0)
	e := v.Dot(w0)
	sc := (b*e - d) / denom
	tc := (e - b*d) / denom
	q1 := p1.Add(u.Scale(sc))
	q2 := p2.Add(v.Scale(tc))
	if q1.Dist(q2) > skewTol {
		return Vec3{}, false
	}
	return q1.Add(q2).Scale(0.5), true
}

func fitCirclePoints(pts []Vec3) (center, normal Vec3, radius float64, ok bool) {
	if len(pts) < 4 {
		return Vec3{}, Vec3{}, 0, false
	}
	a := pts[0]
	b := pts[len(pts)/3]
	c := pts[(2*len(pts))/3]
	center, normal, radius, ok = circleFrom3Points(a, b, c)
	if !ok || radius < 1e-6 {
		return Vec3{}, Vec3{}, 0, false
	}
	tol := math.Max(1e-2, radius*1.5e-2)
	for _, p := range pts {
		if math.Abs(p.Sub(center).Dot(normal)) > tol {
			return Vec3{}, Vec3{}, 0, false
		}
		if math.Abs(p.Dist(center)-radius) > tol {
			return Vec3{}, Vec3{}, 0, false
		}
	}
	return center, normal, radius, true
}
