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
			if id != "" && face.ParentID == id {
				return FaceGroup{}, -1, fmt.Errorf("面 %s 已分裂，请选择子面", id)
			}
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
	if edge.Ambiguous {
		return fmt.Errorf("边线 %s 的分支无法唯一追踪，请重新选择其他参考", edge.ID)
	}
	for _, face := range tess.FaceGroups {
		if face.Disconnected && edge.dependsOnWholeFace(face.ID) {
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
	if axis.pointLinked() {
		return d.pointLinkedAxis(axis, res)
	}
	if axis.EdgeID == "" {
		axis.Orientation = nil
	}
	switch {
	case axis.EdgeID != "":
		origin, dir, kind, err := res.datumEdgeAxis(axis.ID, axis.EdgeID, axis.EdgeKind, axis.Dir, &axis.Orientation)
		if err != nil {
			return err
		}
		axis.Origin, axis.Dir, axis.EdgeKind = origin, dir, kind
	case axis.Plane1 != "" || axis.Plane2 != "":
		p1, err := d.datumPlane(res, axis.Plane1)
		if err != nil {
			return err
		}
		p2, err := d.datumPlane(res, axis.Plane2)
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

// Resolve planes, axes and intersection points in dependency order. An
// offset plane through a point can itself be used to define another point.
// Edge points are sampled once at their original cut in feature history.
func (d *Document) updateRefPlanes(res *BuildResult) {
	res.PlaneErrors = map[string]string{}
	res.AxisErrors = map[string]string{}
	if len(d.RefPlanes)+len(d.RefAxes) == 0 {
		d.updateDatums(res)
		return
	}
	planes := map[string]*RefPlane{}
	axes := map[string]*RefAxis{}
	var points map[string]*RefPoint
	for _, p := range d.RefPlanes {
		planes[p.ID] = p
		if len(p.PointIDs) > 0 && points == nil {
			points = make(map[string]*RefPoint)
		}
	}
	for _, a := range d.RefAxes {
		axes[a.ID] = a
		if len(a.PointIDs) > 0 && points == nil {
			points = make(map[string]*RefPoint)
		}
	}
	if points == nil {
		defer d.updateDatums(res)
	} else {
		if res.PointErrors == nil {
			res.PointErrors = map[string]string{}
		}
		for _, p := range d.RefPoints {
			if p.Kind != "edge" && p.Kind != "center" {
				points[p.ID] = p
			}
		}
		defer d.updateDatumFrames(res)
	}
	state := map[string]int{}
	var visit func(string) error
	visit = func(id string) error {
		rp, ra, pt := planes[id], axes[id], points[id]
		if rp == nil && ra == nil && pt == nil {
			return nil
		}
		problems := res.PlaneErrors
		if ra != nil {
			problems = res.AxisErrors
		} else if pt != nil {
			problems = res.PointErrors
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
		if pt != nil {
			for _, ref := range pt.Refs {
				if err = visit(ref); err != nil {
					break
				}
			}
			if err == nil {
				var pos Vec3
				pos, err = d.resolvePoint(res, pt)
				if err == nil {
					pt.Pos = pos
				}
			}
		} else if ra != nil {
			if err = visit(ra.Plane1); err == nil {
				err = visit(ra.Plane2)
			}
			for _, ref := range ra.PointIDs {
				if err != nil {
					break
				}
				err = visit(ref)
			}
			if err == nil {
				err = d.ResolveAxis(res, ra)
			}
		} else {
			if err = visit(rp.BaseRef); err == nil {
				err = visit(rp.SecondID)
			}
			for _, ref := range rp.PointIDs {
				if err != nil {
					break
				}
				err = visit(ref)
			}
			if err == nil && rp.Kind == "angle" && rp.SecondID != "" && rp.AxisRef == nil && axes[rp.SecondID] == nil {
				err = fmt.Errorf("找不到旋转基准轴 %s", rp.SecondID)
			}
			if rp.AxisRef == nil || rp.AxisRef.TopoID == "" {
				rp.Orientation = nil
			} else if err == nil {
				err = res.updateDatumAxis(rp.AxisRef, rp.ID, &rp.Orientation)
			}
			if err == nil {
				err = BuildRefPlane(d, res, rp)
			}
		}
		state[id] = 2
		if err != nil {
			problems[id] = err.Error()
		} else {
			delete(problems, id)
		}
		return err
	}
	for _, p := range d.RefPlanes {
		_ = visit(p.ID)
	}
	for _, a := range d.RefAxes {
		_ = visit(a.ID)
	}
	if points != nil {
		for _, p := range d.RefPoints {
			_ = visit(p.ID)
		}
	}
}

func updateEdgeAxis(res *BuildResult, axis *EdgeRef) error {
	return res.updateDatumAxis(axis, "", nil)
}

func (b *BuildResult) updateDatumAxis(axis *EdgeRef, owner string, saved **DatumAxisOrientation) error {
	o, v, kind, err := b.datumEdgeAxis(owner, axis.TopoID, axis.CurveKind, axis.Dir(), saved)
	if err != nil {
		return err
	}
	axis.A, axis.B, axis.CurveKind = o, o.Add(v), kind
	return nil
}

func (d *Document) refreshFeatureReferences(f *Feature, res *BuildResult) error {
	if f.TargetDatumID != "" {
		if err := d.refreshDatumStop(f, res); err != nil {
			return err
		}
	}
	if err := d.refreshWeldmentReferences(f, res); err != nil {
		return err
	}
	if (f.Op == "cut" || f.Kind == FeatHole) && len(res.Bodies) == 0 {
		return fmt.Errorf("切除前没有可用实体")
	}
	if f.Kind == FeatMoveCopyBody && f.AxisRef != nil && f.AxisRef.TopoID != "" && f.Angle != 0 {
		return updateEdgeAxis(res, f.AxisRef)
	}
	if f.Kind == FeatCircular {
		if f.AxisRef != nil && f.AxisRef.TopoID != "" {
			return updateEdgeAxis(res, f.AxisRef)
		}
		if msg := res.AxisErrors[f.Axis]; msg != "" {
			return fmt.Errorf("阵列基准轴失效，%s", msg)
		}
	}
	// Check before the prefix cache can restore a cut. A failed datum
	// retains its last frame for repair, which is not a valid live support.
	if f.Kind == FeatSurfaceTrim {
		if _, err := d.datumPlane(res, f.TrimPlane); err != nil {
			return err
		}
	}
	if f.Kind == FeatSplitBody && f.SketchID == "" && f.MirrorPlaneFace == nil {
		// Splits also accept legacy standard names (XY, YZ, XZ).
		if msg := res.PlaneErrors[f.MirrorPlane]; msg != "" {
			return fmt.Errorf("基准面 %s 失效", f.MirrorPlane)
		}
	}
	if f.Kind == FeatMirror || f.Kind == FeatDraft || f.Kind == FeatReplaceFace || (f.Kind == FeatSplitBody && f.SketchID == "" && f.MirrorPlaneFace != nil) {
		if face := f.MirrorPlaneFace; face != nil {
			if face.TopoID != "" {
				id, err := res.liveFace(face.TopoID)
				if err != nil {
					return err
				}
				sf, err := ResolvePlanarFace(res.Bodies, id)
				if err != nil {
					return err
				}
				face.Point, face.Normal = sf.Origin, sf.Normal
			}
		} else {
			switch f.MirrorPlane {
			case "", "Front", "Top", "Right", "Left":
			default:
				if d.RefPlaneByID(f.MirrorPlane) == nil || res.PlaneErrors[f.MirrorPlane] != "" {
					return fmt.Errorf("基准面 %s 失效", f.MirrorPlane)
				}
			}
		}
	}
	for _, skID := range f.sketchIDs() {
		if skID != "" && d.Sketch(skID) == nil && d.Sketch3D(skID) == nil { // port-sketch3d
			return fmt.Errorf("找不到依赖草图 %s", skID)
		}
	}
	return nil
}
