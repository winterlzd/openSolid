package main

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func planeView(p *cad.RefPlane, b *cad.BuildResult) RefPlaneView {
	view := RefPlaneView{ID: p.ID, Name: p.Name, Origin: p.Plane.Origin, XDir: p.Plane.XDir, YDir: p.Plane.YDir, Hidden: p.Hidden}
	if b != nil {
		view.Error = b.PlaneErrors[p.ID]
	}
	if p.Kind == "" && p.BaseRef == "" && p.BaseFace == nil {
		return view // a legacy fixed placement has no editable support
	}
	in := &RefPlaneInput{
		ID: p.ID, Name: p.Name, Kind: p.Kind, Base: p.BaseRef, SecondID: p.SecondID,
		Offset: p.Offset, Angle: p.AngleDeg, Flip: p.Flip, PointIDs: slices.Clone(p.PointIDs), Points: slices.Clone(p.Points),
	}
	if in.Kind == "" {
		in.Kind = "offset"
	}
	if p.BaseFace != nil {
		face := *p.BaseFace
		in.BaseFace = &face
	}
	if p.AxisRef != nil {
		axis := *p.AxisRef
		in.AxisRef = &axis
	}
	view.Input = in
	return view
}

// Resolve every proposed plane before allocating IDs or adding undo entries.
// The numbered offset planes all use the same base, never one another.
func planeDefinitions(d *cad.Document, b *cad.BuildResult, in RefPlaneInput) ([]*cad.RefPlane, error) {
	kind := in.Kind
	if kind == "" {
		switch {
		case len(in.Points) >= 3 || len(in.PointIDs) == 3:
			kind = "threePoint"
		case in.Angle != 0:
			kind = "angle"
		case in.Normal != (cad.Vec3{}):
			kind = "normal"
		default:
			kind = "offset"
		}
	}
	count := in.Count
	if count == 0 {
		count = 1
	}
	if count < 1 || count > 10 || count > 1 && (kind != "offset" || in.ID != "" || in.Offset == 0) {
		return nil, fmt.Errorf("可一次创建 1 至 10 个等距基准面，多平面间距不能为零")
	}
	if math.IsNaN(in.Offset) || math.IsInf(in.Offset, 0) || math.IsNaN(in.Angle) || math.IsInf(in.Angle, 0) {
		return nil, fmt.Errorf("基准面的偏移与角度必须是有限数")
	}
	pts := in.Points
	if in.BaseFace != nil && in.Base != "" || in.SecondID != "" && in.AxisRef != nil {
		return nil, fmt.Errorf("每个选择框只能指定一个参考")
	}
	if kind == "normal" && len(pts) == 0 {
		pts = []cad.Vec3{in.Origin, in.Normal}
	} else if in.Normal != (cad.Vec3{}) || in.Origin != (cad.Vec3{}) {
		return nil, fmt.Errorf("原点和法向量只适用于点法向基准面")
	}
	for _, pt := range pts {
		if math.IsNaN(pt.Len()) || math.IsInf(pt.Len(), 0) {
			return nil, fmt.Errorf("基准面参考坐标无效")
		}
	}
	if kind != "angle" && (in.Angle != 0 || in.AxisRef != nil) ||
		kind != "offset" && in.Offset != 0 ||
		kind != "midplane" && kind != "angle" && in.SecondID != "" ||
		(kind == "normal" || kind == "threePoint") && (in.BaseFace != nil || in.Base != "") ||
		(kind == "angle" || kind == "offset") && len(pts) > 0 ||
		kind == "threePoint" && len(pts)+len(in.PointIDs) != 3 ||
		kind == "normal" && len(pts) != 2 ||
		kind == "midplane" && !(in.SecondID != "" && len(pts) == 0 || in.SecondID == "" && len(pts) == 2 && pts[1].Len() > 1e-12) {
		return nil, fmt.Errorf("参考与基准面定义方式不匹配")
	}
	bisect := kind == "midplane"
	if prior := d.RefPlaneByID(in.ID); prior != nil && prior.Kind == "midplane" && !prior.Bisect {
		bisect = false
	}
	base := in.Base
	if in.BaseFace != nil {
		base = ""
	} else if base == "" && kind != "threePoint" && kind != "normal" {
		base = "Front"
	}
	if kind == "midplane" && in.SecondID != "" && in.SecondID == base {
		return nil, fmt.Errorf("中间面需要两个不同的支撑面")
	}
	plans := make([]*cad.RefPlane, count)
	for i := range plans {
		p := &cad.RefPlane{
			Kind: kind, Name: strings.TrimSpace(in.Name), BaseRef: base, Bisect: bisect,
			SecondID: in.SecondID, Offset: in.Offset * float64(i+1), AngleDeg: in.Angle,
			Flip: in.Flip, Points: slices.Clone(pts), PointIDs: slices.Clone(in.PointIDs),
		}
		if in.BaseFace != nil {
			face := *in.BaseFace
			p.BaseFace = &face
		}
		if in.AxisRef != nil {
			axis := *in.AxisRef
			p.AxisRef = &axis
		}
		if in.ID == "" {
			if p.Name == "" {
				p.Name = fmt.Sprintf("基准面%d", len(d.RefPlanes)+i+1)
			} else if count > 1 {
				p.Name = fmt.Sprintf("%s %d", p.Name, i+1)
			}
			if err := d.PrepareRefPlane(p, b); err != nil {
				return nil, err
			}
		}
		plans[i] = p
	}
	return plans, nil
}

func appendPlanes(d *cad.Document, planes []*cad.RefPlane) string {
	for _, p := range planes {
		p.ID = d.NewID("rp")
		d.RefPlanes = append(d.RefPlanes, p)
	}
	return planes[len(planes)-1].ID
}

// Plane edits are trialled against the whole downstream model. Adding new
// datums has no dependents and does not need to rebuild existing bodies.
func trialPlanes(t *docTab, in RefPlaneInput) ([]*cad.RefPlane, *cad.Document, *cad.BuildResult, error) {
	if t.partDoc.RollbackAfter != "" {
		return nil, nil, nil, fmt.Errorf("请先将回退栏移至特征树末尾")
	}
	if t.editID != "" || t.edit3DID != "" || t.dragSession != nil {
		return nil, nil, nil, fmt.Errorf("请先结束草图编辑")
	}
	planes, err := planeDefinitions(t.partDoc, t.partBuild, in)
	if err != nil || in.ID == "" {
		return planes, nil, nil, err
	}
	d := clonePartDoc(t.partDoc)
	if d == nil {
		return nil, nil, nil, fmt.Errorf("无法创建基准面编辑副本")
	}
	b, err := d.StagePlaneEdit(in.ID, *planes[0], t.partBuild)
	if err != nil {
		return nil, nil, nil, err
	}
	planes[0] = d.RefPlaneByID(in.ID)
	return planes, d, b, nil
}

func (s *Solid) referenceTab(docID string, revision int) (*docTab, error) {
	t, err := s.requirePartTab()
	if err != nil {
		return nil, err
	}
	if docID != "" && docID != t.id || revision != 0 && revision != t.rev {
		return nil, fmt.Errorf("文档已更改，请重新选择参考几何体")
	}
	return t, nil
}

// PreviewRefPlane returns only the planes, with neither a mesh nor an undo record.
func (s *Solid) PreviewRefPlane(in RefPlaneInput, docID string, revision int) ([]RefPlaneView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.referenceTab(docID, revision)
	if err != nil {
		return nil, err
	}
	planes, _, b, err := trialPlanes(t, in)
	if err != nil {
		return nil, err
	}
	rows := make([]RefPlaneView, len(planes))
	for i, p := range planes {
		rows[i] = planeView(p, b)
	}
	return rows, nil
}

// AddRefPlane keeps the original creation-only binding for existing clients.
func (s *Solid) AddRefPlane(in RefPlaneInput) (Snapshot, error) {
	if in.ID != "" {
		return Snapshot{}, fmt.Errorf("编辑基准面请使用 ApplyRefPlane")
	}
	return s.ApplyRefPlane(in, "", 0)
}

func (s *Solid) ApplyRefPlane(in RefPlaneInput, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.referenceTab(docID, revision)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	planes, d, b, err := trialPlanes(t, in)
	if err == nil && d != nil {
		err = s.activateTrialLocked(t, d, b, false)
	}
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	if in.ID == "" {
		t.pushUndo("新建参考基准面")
		t.created = appendPlanes(t.partDoc, planes)
		t.last = "已创建" + planes[len(planes)-1].Name
	} else {
		t.pushUndo("修改参考基准面")
		t.partDoc, t.partBuild, t.created = d, b, in.ID
		t.last = "已修改" + planes[0].Name
		t.sketchRev++
		t.bodyRev++
	}
	t.syncDirty()
	t.rev++
	if in.ID != "" {
		s.propagatePartUpdateLocked(t.id, t.path)
	}
	return s.unlockAndNotify(in.ID == ""), nil
}
