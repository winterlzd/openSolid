package cad

import "fmt"

func (d *Document) RefAxisByID(id string) *RefAxis {
	for _, a := range d.RefAxes {
		if a.ID == id {
			return a
		}
	}
	return nil
}

func (a *RefAxis) pointLinked() bool {
	return a.Kind == "pointPair" || a.Kind == "pointNormal" || len(a.PointIDs) > 0 || a.Flip
}

func (a *RefAxis) validatePointLinks() error {
	if a.EdgeID != "" || a.EdgeKind != "" || a.Orientation != nil || a.Plane2 != "" {
		return fmt.Errorf("参考点定义的基准轴不能同时引用边线或第二平面")
	}
	switch a.Kind {
	case "pointPair":
		if len(a.PointIDs) != 2 || a.Plane1 != "" {
			return fmt.Errorf("两点基准轴需要两个参考点")
		}
	case "pointNormal":
		if len(a.PointIDs) != 1 || a.Plane1 == "" {
			return fmt.Errorf("过点法轴需要一个参考点和一个基准面")
		}
	default:
		return fmt.Errorf("只有两点基准轴和过点法轴可以关联参考点或反向")
	}
	return distinctDatumPoints(a.PointIDs)
}

// Keep the signed sense of the ordered pair (or plane normal). Never align
// it to a previous direction after a point passes through the opposite side.
func (d *Document) pointLinkedAxis(a *RefAxis, b *BuildResult) error {
	if err := a.validatePointLinks(); err != nil {
		return err
	}
	q, err := d.linkedPointPositions(a.PointIDs, b)
	if err != nil {
		return err
	}
	dir := q[1].Sub(q[0])
	if a.Kind == "pointNormal" {
		pl, err := d.datumPlane(b, a.Plane1)
		if err != nil {
			return err
		}
		dir = pl.Normal()
	}
	if !isFiniteVec3(dir) || !isFinite(dir.Len()) || dir.Len() < 1e-9 {
		return fmt.Errorf("参考点重合或平面法向无效，无法构造基准轴")
	}
	if a.Flip {
		dir = dir.Scale(-1)
	}
	a.Origin, a.Dir = q[0], dir.Unit()
	return nil
}

// PreviewVertexAxis is only for new axes. No feature can yet depend on the
// pair, so resolve both names against the current build without allocating
// points or replaying the part. Edits still need the full dependency check.
func (b *BuildResult) PreviewVertexAxis(ids []TopoID, picks []EdgeRef, flip bool) (Vec3, Vec3, error) {
	if b == nil || !(len(ids) == 2 && picks == nil || len(picks) == 2 && ids == nil) {
		return Vec3{}, Vec3{}, fmt.Errorf("请选择两个不同的实体顶点")
	}
	var pts [2]Vec3
	for i := range pts {
		if picks != nil {
			ref, err := b.VertexReference(picks[i])
			if err != nil {
				return Vec3{}, Vec3{}, err
			}
			pts[i] = ref.Point
		} else {
			pos, _, err := b.resolveVertex(b.BodyTess, ids[i])
			if err != nil {
				return Vec3{}, Vec3{}, err
			}
			pts[i] = pos
		}
	}
	origin, dir, err := BuildRefAxis("twoPoint", Plane{}, Plane{}, pts[0], pts[1])
	if err != nil {
		return Vec3{}, Vec3{}, err
	}
	if !isFiniteVec3(origin) || !isFiniteVec3(dir) || dir.Len() < .99 {
		return Vec3{}, Vec3{}, fmt.Errorf("基准轴坐标或方向无效")
	}
	if flip {
		dir = dir.Scale(-1)
	}
	return origin, dir, nil
}

// StageVertexAxis runs on an isolated document. Materialize both verified
// vertices at the same history position as ordinary editable reference points.
// They and their axis become visible to the caller as a single undo step.
func (d *Document) StageVertexAxis(id string, next RefAxis, vertices []TopoID, previous *BuildResult) (*RefAxis, *BuildResult, error) {
	if previous == nil || len(vertices) != 2 || vertices[0] == "" || vertices[1] == "" || vertices[0] == vertices[1] {
		return nil, nil, fmt.Errorf("请选择两个不同的实体顶点")
	}
	if next.Kind != "pointPair" || len(next.PointIDs) > 0 || next.Plane1 != "" || next.Plane2 != "" || next.EdgeID != "" {
		return nil, nil, fmt.Errorf("顶点拾取不能与其他参考定义混用")
	}
	if d.RollbackAfter != "" {
		return nil, nil, fmt.Errorf("请先将回退栏移至特征树末尾")
	}
	for _, v := range vertices {
		pt, err := d.stagePoint(DatumInput{Kind: "vertex", Refs: []string{string(v)}}, previous)
		if err != nil {
			return nil, nil, err
		}
		d.RefPointByID(pt).Hidden = true
		next.PointIDs = append(next.PointIDs, pt)
	}
	if err := d.validateDatumIDs(); err != nil {
		return nil, nil, err
	}
	if id != "" {
		b, err := d.StageAxisEdit(id, next, previous)
		if err != nil {
			return nil, nil, err
		}
		return d.RefAxisByID(id), b, nil
	}
	next.ID = d.NewID("ra")
	d.RefAxes = append(d.RefAxes, &next)
	b, err := d.rebuildStagedAxis(&next, previous)
	if err != nil {
		return nil, nil, err
	}
	return &next, b, nil
}

// StageAxisEdit runs on a private checkpoint. Replacing an axis can change
// planes, datum frames, circular patterns and their downstream features.
func (d *Document) StageAxisEdit(id string, next RefAxis, previous *BuildResult) (*BuildResult, error) {
	old := d.RefAxisByID(id)
	if id == "" || old == nil {
		return nil, fmt.Errorf("基准轴 %q 不存在", id)
	}
	if d.RollbackAfter != "" {
		return nil, fmt.Errorf("请先将回退栏移至特征树末尾")
	}
	next.ID, next.Hidden = id, old.Hidden
	if next.Name == "" {
		next.Name = old.Name
	}
	if next.EdgeID != "" && next.EdgeID == old.EdgeID {
		next.Orientation, next.EdgeKind = old.Orientation, old.EdgeKind
		if next.Dir.Len() < 0.5 {
			next.Dir = old.Dir
		}
	}
	var before []parameterBinding
	if d.Design != nil {
		before = d.designBindings()
	}
	*old = next
	b, err := d.rebuildStagedAxis(old, previous)
	if err != nil {
		return nil, err
	}
	if d.Design != nil {
		if err := d.checkBindingEdit(before, d.designBindings()); err != nil {
			return nil, err
		}
	}
	return b, nil
}

func (d *Document) rebuildStagedAxis(axis *RefAxis, previous *BuildResult) (*BuildResult, error) {
	if err := d.validateHistoryOrder(); err != nil {
		return nil, err
	}
	b := d.RebuildFrom(previous)
	if msg := b.AxisErrors[axis.ID]; msg != "" {
		return nil, fmt.Errorf("%s 失效，%s", axis.Name, msg)
	}
	if err := d.CheckDatumChanges(previous, b); err != nil {
		return nil, err
	}
	if err := b.CheckRebuildChanges(previous); err != nil {
		return nil, err
	}
	return b, nil
}
