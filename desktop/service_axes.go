package main

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Legacy coordinate pairs store only a placement, not their length. Use the
// same editable construction in inspect references and both property panels.
func axisDefinitionKind(axis *cad.RefAxis) string {
	switch {
	case axis.Kind == "pointPair" || axis.Kind == "pointNormal" || len(axis.PointIDs) > 0:
		return axis.Kind
	case axis.EdgeID != "":
		return "edge"
	case axis.Plane1 != "" || axis.Plane2 != "":
		return "twoPlane"
	default:
		return "dir"
	}
}

func axisView(axis *cad.RefAxis, b *cad.BuildResult) RefAxisView {
	view := RefAxisView{ID: axis.ID, Name: axis.Name, Origin: axis.Origin, Dir: axis.Dir, Hidden: axis.Hidden}
	if b != nil {
		view.Error = b.AxisErrors[axis.ID]
	}
	in := &RefAxisInput{ID: axis.ID, Name: axis.Name, Kind: axisDefinitionKind(axis), PointIDs: slices.Clone(axis.PointIDs), Flip: axis.Flip,
		Plane1: axis.Plane1, Plane2: axis.Plane2, EdgeID: string(axis.EdgeID)}
	if in.Kind == "dir" {
		in.Origin, in.Dir = axis.Origin, axis.Dir
	}
	view.Input = in
	return view
}

// Build a new definition without allocating IDs or touching document history.
// For edits only the complete trial can decide if all links resolve.
func newReferenceAxis(t *docTab, in RefAxisInput) (*cad.RefAxis, error) {
	if t.editID != "" || t.edit3DID != "" || t.dragSession != nil {
		return nil, fmt.Errorf("请先结束草图编辑和拖动")
	}
	if t.partDoc.RollbackAfter != "" {
		return nil, fmt.Errorf("请先将回退栏移至特征树末尾")
	}
	kind := in.Kind
	if kind == "" {
		switch {
		case len(in.PointIDs) == 1:
			kind = "pointNormal"
		case len(in.PointIDs) > 0:
			kind = "pointPair"
		case in.EdgeID != "":
			kind = "edge"
		case in.Plane1 != "" || in.Plane2 != "":
			kind = "twoPlane"
		case in.A.Dist(in.B) > 1e-6:
			kind = "twoPoint"
		default:
			kind = "dir"
		}
	}
	axis := &cad.RefAxis{Kind: kind, Name: strings.TrimSpace(in.Name)}
	if axis.Name == "" && in.ID == "" {
		axis.Name = fmt.Sprintf("基准轴%d", len(t.partDoc.RefAxes)+1)
	}
	for _, v := range []cad.Vec3{in.A, in.B, in.Origin, in.Dir} {
		if math.IsNaN(v.Len()) || math.IsInf(v.Len(), 0) {
			return nil, fmt.Errorf("基准轴坐标或方向无效")
		}
	}
	if (in.EdgeID != "" && kind != "edge") ||
		((in.VertexIDs != nil || in.VertexPicks != nil) && kind != "vertexPair") ||
		(in.Flip && kind != "pointPair" && kind != "pointNormal" && kind != "vertexPair") ||
		(len(in.PointIDs) > 0 && kind != "pointPair" && kind != "pointNormal") ||
		(in.Plane1 != "" && kind != "twoPlane" && kind != "pointNormal") || (in.Plane2 != "" && kind != "twoPlane") {
		return nil, fmt.Errorf("参考与基准轴定义方式不匹配")
	}
	switch kind {
	case "pointPair", "pointNormal", "vertexPair":
		if in.Origin != (cad.Vec3{}) || in.Dir != (cad.Vec3{}) || in.A != (cad.Vec3{}) || in.B != (cad.Vec3{}) {
			return nil, fmt.Errorf("关联参考点时不能同时指定坐标或方向")
		}
		axis.PointIDs, axis.Plane1, axis.Flip = slices.Clone(in.PointIDs), in.Plane1, in.Flip
		if kind == "vertexPair" {
			if !(len(in.VertexIDs) == 2 && in.VertexPicks == nil || len(in.VertexPicks) == 2 && in.VertexIDs == nil) {
				return nil, fmt.Errorf("请选择两个不同的实体顶点")
			}
			// StageVertexAxis creates the two supporting point IDs on the trial document.
			axis.Kind = "pointPair"
			return axis, nil
		}
	case "twoPlane":
		if in.Plane1 == "" || in.Plane2 == "" {
			return nil, fmt.Errorf("请选择两个基准面")
		}
		axis.Plane1, axis.Plane2 = in.Plane1, in.Plane2
	case "edge", "twoPoint", "dir":
		if in.EdgeID != "" {
			axis.EdgeID = cad.TopoID(in.EdgeID)
			axis.Dir = in.B.Sub(in.A).Unit()
			break
		}
		a, b := in.A, in.B
		if kind == "dir" {
			a, b = in.Origin, in.Dir
		}
		o, v, err := cad.BuildRefAxis(kind, cad.Plane{}, cad.Plane{}, a, b)
		if err != nil {
			return nil, err
		}
		axis.Origin, axis.Dir = o, v
	default:
		return nil, fmt.Errorf("未知基准轴定义 %q", kind)
	}
	if in.ID == "" {
		if err := t.partDoc.ResolveAxis(t.partBuild, axis); err != nil {
			return nil, err
		}
	}
	return axis, nil
}

// The interactive preview, guarded commit and MCP batch resolve the same
// names. Edit only the isolated document, even for a failing second pick.
func stageReferenceAxis(doc *cad.Document, previous *cad.BuildResult, in RefAxisInput, axis *cad.RefAxis) (*cad.RefAxis, *cad.BuildResult, error) {
	if in.Kind == "vertexPair" {
		ids := in.VertexIDs
		for _, pick := range in.VertexPicks {
			v, err := previous.VertexReference(pick)
			if err != nil {
				return nil, nil, err
			}
			ids = append(ids, v.TopoID)
		}
		return doc.StageVertexAxis(in.ID, *axis, ids, previous)
	}
	b, err := doc.StageAxisEdit(in.ID, *axis, previous)
	if err != nil {
		return nil, nil, err
	}
	return doc.RefAxisByID(in.ID), b, nil
}

type axisTrial struct {
	axis   *cad.RefAxis
	before *cad.PartCheckpoint
	doc    *cad.Document
	build  *cad.BuildResult
}

func (s *Solid) axisTrialLocked(t *docTab, in RefAxisInput, commit bool) (*axisTrial, error) {
	axis, err := newReferenceAxis(t, in)
	if err != nil {
		return nil, err
	}
	if in.ID == "" && (!commit || in.Kind != "vertexPair") {
		if in.Kind == "vertexPair" {
			axis.Origin, axis.Dir, err = t.partBuild.PreviewVertexAxis(in.VertexIDs, in.VertexPicks, in.Flip)
			if err != nil {
				return nil, err
			}
		}
		return &axisTrial{axis: axis}, nil
	}
	cp, err := t.partDoc.Checkpoint()
	if err != nil {
		return nil, err
	}
	trial := &axisTrial{before: cp}
	previous := t.partBuild
	err = s.runPartJobLocked(context.Background(), t, nil, func(ctx context.Context, activate partActivator) error {
		doc, err := cp.Restore()
		if err != nil {
			return err
		}
		staged, b, err := stageReferenceAxis(doc, previous, in, axis)
		if err != nil {
			return err
		}
		trial.doc, trial.build, trial.axis = doc, b, staged
		if commit {
			return activate(ctx, doc, b, previous)
		}
		return nil
	})
	return trial, err
}

// PreviewRefAxis resolves a new axis or checks the dependent history of an edit.
func (s *Solid) PreviewRefAxis(in RefAxisInput, docID string, revision int) (RefAxisView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.referenceTab(docID, revision)
	if err != nil {
		return RefAxisView{}, err
	}
	trial, err := s.axisTrialLocked(t, in, false)
	if err != nil {
		return RefAxisView{}, err
	}
	row := axisView(trial.axis, trial.build)
	if in.Kind == "vertexPair" {
		// IDs allocated by a trial are not references in the live part.
		in.VertexIDs = slices.Clone(in.VertexIDs)
		in.VertexPicks = slices.Clone(in.VertexPicks)
		row.ID, row.Input = in.ID, &in
	}
	return row, nil
}

// AddRefAxis keeps the creation-only API for older clients.
func (s *Solid) AddRefAxis(in RefAxisInput) (Snapshot, error) {
	if in.ID != "" {
		return Snapshot{}, fmt.Errorf("编辑基准轴请使用 ApplyRefAxis")
	}
	return s.ApplyRefAxis(in, "", 0)
}

func (s *Solid) ApplyRefAxis(in RefAxisInput, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.referenceTab(docID, revision)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	trial, err := s.axisTrialLocked(t, in, true)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	axis := trial.axis
	if trial.doc == nil {
		t.pushUndo("新建参考基准轴")
		axis.ID = t.partDoc.NewID("ra")
		t.partDoc.RefAxes = append(t.partDoc.RefAxes, axis)
		t.last = "已创建" + axis.Name
	} else {
		label, status := "修改参考基准轴", "已修改"
		if in.ID == "" {
			label, status = "新建参考基准轴", "已创建"
		}
		t.pushFrame(t.frameWithPart(trial.before, label))
		t.last = status + axis.Name
		t.partDoc, t.partBuild = trial.doc, trial.build
		t.bodyRev++
		t.sketchRev++
	}
	t.created = axis.ID
	t.syncDirty()
	t.rev++
	if trial.doc != nil {
		s.propagatePartUpdateLocked(t.id, t.path)
	}
	return s.unlockAndNotify(trial.doc == nil), nil
}
