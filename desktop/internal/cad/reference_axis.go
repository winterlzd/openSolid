package cad

import (
	"fmt"
)

// Find only a single live topological edge. Carry its owning body index for
// multi-body operations so coincident edges on other bodies cannot be used.
func ResolveEdge(bodies []*Mesh, id TopoID) (EdgeGroup, int, error) {
	return sourceTopology(bodies).edge(id)
}

// Compute the face and edge groups once per operation, before any cutter
// changes the selected edges or creates new faces in the owning body.
type topologySet []*Tessellation

func sourceTopology(bodies []*Mesh) topologySet {
	set := make(topologySet, len(bodies))
	for i, body := range bodies {
		if body != nil && len(body.Tris) > 0 {
			set[i] = body.BuildTessellation(fmt.Sprintf("body%d", i+1))
		}
	}
	return set
}

func (set topologySet) edge(id TopoID) (EdgeGroup, int, error) {
	var result EdgeGroup
	index := -1
	if id == "" {
		return result, -1, fmt.Errorf("缺少边线标识")
	}
	for i, tess := range set {
		if tess == nil {
			continue
		}
		for _, edge := range tess.EdgeGroups {
			if edge.ID != id {
				continue
			}
			if index != -1 {
				return EdgeGroup{}, -1, fmt.Errorf("边线 %s 有多个匹配", id)
			}
			if err := validateEdgeSource(tess, edge); err != nil {
				return EdgeGroup{}, -1, err
			}
			result, index = edge, i
		}
	}
	if index < 0 {
		return result, -1, fmt.Errorf("找不到边线 %s，请重新选择", id)
	}
	return result, index, nil
}

func (set topologySet) face(id TopoID) (FaceGroup, int, error) {
	var result FaceGroup
	index := -1
	for i, tess := range set {
		if tess == nil {
			continue
		}
		for _, face := range tess.FaceGroups {
			if face.ID != id || id == "" {
				continue
			}
			if index >= 0 || face.Disconnected {
				return FaceGroup{}, -1, fmt.Errorf("面 %s 已分裂或有多个匹配", id)
			}
			result, index = face, i
		}
	}
	if index < 0 {
		return result, -1, fmt.Errorf("找不到面 %s，请重新选择", id)
	}
	return result, index, nil
}

func validateEdgeSource(tess *Tessellation, edge EdgeGroup) error {
	for _, face := range tess.FaceGroups {
		if (face.ID == edge.FaceIDs[0] || face.ID == edge.FaceIDs[1]) && face.Disconnected {
			return fmt.Errorf("边线 %s 的相邻面已分裂", edge.ID)
		}
	}
	return nil
}

func edgeAxis(eg EdgeGroup, original Vec3) (Vec3, Vec3, error) {
	var origin, dir Vec3
	switch eg.CurveKind {
	case "line":
		origin, dir = eg.Start, eg.End.Sub(eg.Start).Unit()
	case "circle", "arc":
		origin, dir = eg.Center, eg.Normal.Unit()
	default:
		return Vec3{}, Vec3{}, fmt.Errorf("边线 %s 不能定义唯一轴线", eg.ID)
	}
	if dir.Len() < 0.5 {
		return Vec3{}, Vec3{}, fmt.Errorf("边线 %s 方向无效", eg.ID)
	}
	if original.Dot(dir) < 0 {
		dir = dir.Scale(-1)
	}
	return origin, dir, nil
}

func (d *Document) ResolveAxis(res *BuildResult, axis *RefAxis) error {
	switch {
	case axis.EdgeID != "":
		edge, _, err := ResolveEdge(res.Bodies, axis.EdgeID)
		if err != nil {
			return err
		}
		if axis.EdgeKind != "" && axis.EdgeKind != edge.CurveKind {
			return fmt.Errorf("边线 %s 的几何类型已改变", axis.EdgeID)
		}
		origin, dir, err := edgeAxis(edge, axis.Dir)
		if err != nil {
			return err
		}
		axis.Origin, axis.Dir, axis.EdgeKind = origin, dir, edge.CurveKind
	case axis.Plane1 != "" || axis.Plane2 != "":
		plane := func(id string) (Plane, error) {
			switch id {
			case "Front", "前视基准面":
				return PlaneXY(), nil
			case "Top", "上视基准面":
				return PlaneXZ(), nil
			case "Right", "右视基准面":
				return PlaneYZ(), nil
			}
			ref := d.RefPlaneByID(id)
			if ref == nil || res.PlaneErrors[id] != "" {
				return Plane{}, fmt.Errorf("无法解析基准面 %q", id)
			}
			return ref.Plane, nil
		}
		p1, err := plane(axis.Plane1)
		if err != nil {
			return err
		}
		p2, err := plane(axis.Plane2)
		if err != nil {
			return err
		}
		o, v, err := BuildRefAxis("twoPlane", p1, p2, Vec3{}, Vec3{})
		if err != nil {
			return err
		}
		axis.Origin, axis.Dir = o, v
	default:
		if axis.Dir.Len() < 0.5 {
			return fmt.Errorf("基准轴方向无效")
		}
	}
	return nil
}

// Resolve datum planes, axes, points, and coordinate systems together in
// dependency order, detecting cycles cleanly.
func (d *Document) updateRefPlanes(res *BuildResult) {
	res.PlaneErrors = map[string]string{}
	res.AxisErrors = map[string]string{}
	res.PointErrors = map[string]string{}
	res.CSYSErrors = map[string]string{}
	if len(d.RefPlanes)+len(d.RefAxes)+len(d.RefPoints)+len(d.RefCSYS) == 0 {
		return
	}
	planes := map[string]*RefPlane{}
	axes := map[string]*RefAxis{}
	points := map[string]*RefPoint{}
	csyses := map[string]*RefCSYS{}
	for _, p := range d.RefPlanes {
		planes[p.ID] = p
	}
	for _, a := range d.RefAxes {
		axes[a.ID] = a
	}
	for _, pt := range d.RefPoints {
		points[pt.ID] = pt
	}
	for _, cs := range d.RefCSYS {
		csyses[cs.ID] = cs
	}

	var topo topologySet
	topoReady := false
	getTopo := func() topologySet {
		if !topoReady {
			topoReady = true
			if len(res.Bodies) > 0 {
				topo = sourceTopology(res.Bodies)
			}
		}
		return topo
	}

	state := map[string]int{}
	var visit func(string) error
	visit = func(id string) error {
		if id == "" {
			return nil
		}
		rp, ra, pt, cs := planes[id], axes[id], points[id], csyses[id]
		if rp == nil && ra == nil && pt == nil && cs == nil {
			return nil
		}
		problems := res.PlaneErrors
		switch {
		case ra != nil:
			problems = res.AxisErrors
		case pt != nil:
			problems = res.PointErrors
		case cs != nil:
			problems = res.CSYSErrors
		}
		switch state[id] {
		case 1:
			return fmt.Errorf("参考几何存在循环依赖 %s", id)
		case 2:
			if msg := problems[id]; msg != "" {
				return fmt.Errorf("%s", msg)
			}
			return nil
		}
		state[id] = 1
		var err error
		switch {
		case ra != nil:
			if err = visit(ra.Plane1); err == nil {
				err = visit(ra.Plane2)
			}
			if err == nil {
				err = d.ResolveAxis(res, ra)
			}
		case rp != nil:
			if err = visit(rp.BaseRef); err == nil {
				err = visit(rp.SecondID)
			}
			if err == nil && rp.Kind == "angle" && rp.SecondID != "" && rp.AxisRef == nil && axes[rp.SecondID] == nil {
				err = fmt.Errorf("找不到旋转基准轴 %s", rp.SecondID)
			}
			if err == nil && rp.AxisRef != nil && rp.AxisRef.TopoID != "" {
				err = updateEdgeAxis(res, rp.AxisRef)
			}
			if err == nil {
				err = BuildRefPlane(d, res, rp)
			}
		case pt != nil:
			if !pt.Suppressed {
				if err = visit(pt.AxisID); err == nil {
					err = visit(pt.SecondAxis)
				}
				if err == nil {
					err = visit(pt.PlaneRef)
				}
				if err == nil {
					err = visit(pt.PointRef)
				}
				if refPointRolledBack(res, pt) {
					res.RolledBack[pt.ID] = true
					err = nil
				} else if err == nil {
					var set topologySet
					if pt.Kind != "" && pt.Kind != "coords" {
						set = getTopo()
					}
					err = buildRefPointWithTopo(d, res, set, pt)
				}
			}
		case cs != nil:
			if !cs.Suppressed {
				if err = visit(cs.OriginRefID); err == nil {
					err = visit(cs.XAxisRefID)
				}
				if err == nil {
					err = visit(cs.YAxisRefID)
				}
				if err == nil {
					err = visit(cs.ZAxisRefID)
				}
				if refCSYSRolledBack(res, cs) {
					res.RolledBack[cs.ID] = true
					err = nil
				} else if err == nil {
					err = buildRefCSYSWithTopo(d, res, getTopo(), cs)
				}
			}
		}
		state[id] = 2
		if err != nil {
			problems[id] = err.Error()
		}
		return err
	}
	for _, p := range d.RefPlanes {
		_ = visit(p.ID)
	}
	for _, a := range d.RefAxes {
		_ = visit(a.ID)
	}
	for _, pt := range d.RefPoints {
		_ = visit(pt.ID)
	}
	for _, cs := range d.RefCSYS {
		_ = visit(cs.ID)
	}
}

func updateEdgeAxis(res *BuildResult, axis *EdgeRef) error {
	edge, _, err := ResolveEdge(res.Bodies, axis.TopoID)
	if err != nil {
		return err
	}
	if axis.CurveKind != "" && axis.CurveKind != edge.CurveKind {
		return fmt.Errorf("边线 %s 的几何类型已改变", edge.ID)
	}
	axis.CurveKind = edge.CurveKind
	o, v, err := edgeAxis(edge, axis.Dir())
	if err != nil {
		return err
	}
	axis.A, axis.B = o, o.Add(v)
	return nil
}

func (d *Document) refreshFeatureReferences(f *Feature, res *BuildResult) error {
	if (f.Op == "cut" || f.Kind == FeatHole) && len(res.Bodies) == 0 {
		return fmt.Errorf("切除前没有可用实体")
	}
	if f.Kind == FeatCircular {
		if f.AxisRef != nil && f.AxisRef.TopoID != "" {
			return updateEdgeAxis(res, f.AxisRef)
		}
		if msg := res.AxisErrors[f.Axis]; msg != "" {
			return fmt.Errorf("阵列基准轴失效，%s", msg)
		}
	}
	if f.Kind == FeatMirror || f.Kind == FeatDraft {
		if face := f.MirrorPlaneFace; face != nil {
			if face.TopoID != "" {
				sf, err := ResolvePlanarFace(res.Bodies, face.TopoID)
				if err != nil {
					return err
				}
				face.Point, face.Normal = sf.Origin, sf.Normal
			}
		} else {
			switch f.MirrorPlane {
			case "", "Front", "Top", "Right":
			default:
				if d.RefPlaneByID(f.MirrorPlane) == nil || res.PlaneErrors[f.MirrorPlane] != "" {
					return fmt.Errorf("基准面 %s 失效", f.MirrorPlane)
				}
			}
		}
	}
	for _, skID := range f.sketchIDs() {
		if skID != "" && d.Sketch(skID) == nil && d.Sketch3D(skID) == nil { // W2-C
			return fmt.Errorf("找不到依赖草图 %s", skID)
		}
	}
	return nil
}
