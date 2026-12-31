package cad

import (
	"fmt"
	"strings"
)

func (p *RefPlane) validatePointLinks() error {
	if len(p.Points) != 0 || p.AxisRef != nil || p.SecondID != "" || p.AngleDeg != 0 {
		return fmt.Errorf("关联参考点不能与固定点、旋转轴或第二参考面混用")
	}
	switch p.Kind {
	case "offset":
		if len(p.PointIDs) != 1 || (p.BaseFace == nil) == (p.BaseRef == "") {
			return fmt.Errorf("过点平行基准面需要一个参考点和一个支撑平面")
		}
	case "threePoint":
		if len(p.PointIDs) != 3 || p.BaseFace != nil || p.BaseRef != "" || p.Offset != 0 {
			return fmt.Errorf("三点基准面需要三个独立参考点")
		}
	default:
		return fmt.Errorf("仅过点平行或三点基准面可关联参考点")
	}
	return distinctDatumPoints(p.PointIDs)
}

func distinctDatumPoints(ids []string) error {
	for i, id := range ids {
		if strings.TrimSpace(id) == "" {
			return fmt.Errorf("请选择第 %d 个参考点", i+1)
		}
		for _, prior := range ids[:i] {
			if id == prior {
				return fmt.Errorf("不能重复使用参考点 %s", id)
			}
		}
	}
	return nil
}

// A point along an edge is sampled at its own history stage. Its source
// can already have been consumed by the time a linked plane or axis needs it.
func (d *Document) linkedPointPositions(ids []string, b *BuildResult) ([3]Vec3, error) {
	var q [3]Vec3
	if b == nil || b.PointErrors == nil || len(ids) > len(q) {
		return q, fmt.Errorf("请先重建参考点")
	}
	for i, id := range ids {
		pt := d.RefPointByID(id)
		if pt == nil || !isFiniteVec3(pt.Pos) {
			return q, fmt.Errorf("找不到有效的参考点 %q", id)
		}
		if msg := b.PointErrors[id]; msg != "" {
			return q, fmt.Errorf("参考点 %s 失效，%s", pt.Name, msg)
		}
		q[i] = pt.Pos
	}
	return q, nil
}

func (d *Document) pointLinkedPlane(p *RefPlane, b *BuildResult) error {
	if err := p.validatePointLinks(); err != nil {
		return err
	}
	q, err := d.linkedPointPositions(p.PointIDs, b)
	if err != nil {
		return err
	}
	if p.Kind == "threePoint" {
		pl, err := DatumFrame(q[0], q[1].Sub(q[0]), q[2].Sub(q[0]), false, p.Flip)
		if err != nil {
			return fmt.Errorf("三个参考点不能确定唯一平面，%w", err)
		}
		p.Plane = pl
		return nil
	}
	// Project onto the base normal. Motion within the plane must not
	// translate sketches, arrays or offsets attached to this datum.
	base := *p
	base.PointIDs, base.Offset, base.Flip, base.Plane = nil, 0, false, Plane{}
	if err := BuildRefPlane(d, b, &base); err != nil {
		return err
	}
	pl := base.Plane
	normal := pl.Normal()
	offset := p.Offset
	if p.Flip {
		offset = -offset
	}
	pl.Origin = pl.Origin.Add(normal.Scale(q[0].Sub(pl.Origin).Dot(normal) + offset))
	if !isFiniteVec3(pl.Origin) || !(normal.Len() > .99) {
		return fmt.Errorf("平行基准面的位置或法向无效")
	}
	p.Plane = pl
	return nil
}

// PrepareRefPlane resolves a new plane using only live geometry. No updates
// to the existing shape or axis-orientation cache are needed for preview.
func (d *Document) PrepareRefPlane(p *RefPlane, b *BuildResult) error {
	if b == nil {
		return fmt.Errorf("请先重建零件")
	}
	if p.BaseRef != "" && b.PlaneErrors[p.BaseRef] != "" {
		return fmt.Errorf("支撑基准面 %s 失效", p.BaseRef)
	}
	if p.SecondID != "" && (b.PlaneErrors[p.SecondID] != "" || b.AxisErrors[p.SecondID] != "") {
		return fmt.Errorf("第二参考 %s 失效", p.SecondID)
	}
	if p.AxisRef != nil && p.AxisRef.TopoID != "" {
		if err := b.updateDatumAxis(p.AxisRef, "", nil); err != nil {
			return err
		}
	}
	return BuildRefPlane(d, b, p)
}

// StagePlaneEdit replaces a complete plane definition on an isolated
// document, retaining its identity, visibility and dependent selections.
func (d *Document) StagePlaneEdit(id string, next RefPlane, previous *BuildResult) (*BuildResult, error) {
	old := d.RefPlaneByID(id)
	if id == "" || old == nil {
		return nil, fmt.Errorf("基准面 %q 不存在", id)
	}
	if d.RollbackAfter != "" {
		return nil, fmt.Errorf("请先将回退栏移至特征树末尾")
	}
	next.ID, next.Hidden = id, old.Hidden
	if next.Name == "" {
		next.Name = old.Name
	}
	if next.AxisRef != nil && old.AxisRef != nil && next.AxisRef.TopoID == old.AxisRef.TopoID {
		next.Orientation = old.Orientation
	}
	if d.Design != nil {
		before := Document{RefPlanes: []*RefPlane{old}}
		after := Document{RefPlanes: []*RefPlane{&next}}
		if err := d.checkBindingEdit(before.designBindings(), after.designBindings()); err != nil {
			return nil, err
		}
	}
	*old = next
	if err := d.validateHistoryOrder(); err != nil {
		return nil, err
	}
	b := d.RebuildFrom(previous)
	if msg := b.PlaneErrors[id]; msg != "" {
		return nil, fmt.Errorf("%s 失效，%s", old.Name, msg)
	}
	if err := b.CheckRebuildChanges(previous); err != nil {
		return nil, err
	}
	return b, nil
}
