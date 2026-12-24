package main

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// SketchCornerInput uses ordered sides. D1 is along IDA; D2 is along IDB.
// DocID and Revision bind an interactive pick to its displayed sketch.
type SketchCornerInput struct {
	Kind     string  `json:"kind"`
	IDA      string  `json:"idA"`
	IDB      string  `json:"idB"`
	Radius   float64 `json:"radius,omitempty"`
	D1       float64 `json:"d1,omitempty"`
	D2       float64 `json:"d2,omitempty"`
	DocID    string  `json:"docId,omitempty"`
	Revision int     `json:"revision,omitempty"`
}

type SketchCornerPreview struct {
	Blend  *cad.Entity `json:"blend"`
	Vertex cad.Vec2    `json:"vertex"`
}

func (in SketchCornerInput) build(d *cad.Document, sk *cad.Sketch) (string, error) {
	if sk == nil {
		return "", fmt.Errorf("请先编辑草图")
	}
	switch in.Kind {
	case "fillet":
		return cad.SketchFillet(sk, in.IDA, in.IDB, in.Radius, d.NewID)
	case "chamfer":
		return cad.SketchChamfer(sk, in.IDA, in.IDB, in.D1, in.D2, d.NewID)
	default:
		return "", fmt.Errorf("请选择圆角或倒角")
	}
}

// Work off a private copy so failed picks never consume an ID, redo or revision.
func (s *Solid) cornerTrial(in SketchCornerInput, commit bool) (SketchCornerPreview, Snapshot, error) {
	s.mu.Lock()
	var preview SketchCornerPreview
	fail := func(err error) (SketchCornerPreview, Snapshot, error) {
		var snap Snapshot
		if commit {
			snap = s.snapshot(true)
		}
		s.mu.Unlock()
		return SketchCornerPreview{}, snap, err
	}
	t, err := s.requirePartTab()
	if err != nil {
		return fail(err)
	}
	if (in.DocID != "" && t.id != in.DocID) || (in.Revision != 0 && t.rev != in.Revision) || t.dragSession != nil {
		return fail(fmt.Errorf("草图已更改，请重新选择拐角"))
	}
	original := t.partDoc.Sketch(t.editID)
	if original == nil {
		return fail(fmt.Errorf("请先编辑草图"))
	}
	trial, seq, rev := original.Clone(), cad.Document{NextID: t.partDoc.NextID}, t.rev
	s.mu.Unlock()
	id, err := in.build(&seq, trial)
	var res cad.SolveResult
	if err == nil && commit {
		res = cad.Solve(trial, cad.SolveOptions{})
		if !res.Solved {
			err = fmt.Errorf("拐角无法求解，%s", res.Message)
		}
	}
	s.mu.Lock()
	if err != nil {
		return fail(err)
	}
	if s.ws.activeTab() != t || t.rev != rev || t.partDoc.Sketch(t.editID) != original || t.dragSession != nil {
		return fail(fmt.Errorf("草图已更改，请重新选择拐角"))
	}
	if !commit {
		vertex := trial.Corners[len(trial.Corners)-1].Vertex
		preview = SketchCornerPreview{Blend: trial.Entity(id), Vertex: trial.Entity(vertex).Pts[0]}
		s.mu.Unlock()
		return preview, Snapshot{}, nil
	}
	label := "草图圆角"
	msg := fmt.Sprintf("已创建草图圆角 R%g mm", in.Radius)
	if in.Kind == "chamfer" {
		label = "草图倒角"
		msg = fmt.Sprintf("已创建草图倒角 %g × %g mm", in.D1, in.D2)
	}
	t.pushUndo(label)
	*original = *trial
	t.partDoc.NextID = seq.NextID
	t.created, t.solve, t.last = id, res, msg
	t.syncDirty()
	t.rev++
	t.sketchRev++
	return preview, s.unlockAndNotify(true), nil
}

func (s *Solid) PreviewSketchCorner(in SketchCornerInput) (SketchCornerPreview, error) {
	p, _, err := s.cornerTrial(in, false)
	return p, err
}

func (s *Solid) ApplySketchCorner(in SketchCornerInput) (Snapshot, error) {
	_, snap, err := s.cornerTrial(in, true)
	return snap, err
}

func (s *Solid) SketchFillet(idA, idB string, radius float64) (Snapshot, error) {
	return s.ApplySketchCorner(SketchCornerInput{Kind: "fillet", IDA: idA, IDB: idB, Radius: radius})
}

func (s *Solid) SketchChamfer(idA, idB string, d1, d2 float64) (Snapshot, error) {
	return s.ApplySketchCorner(SketchCornerInput{Kind: "chamfer", IDA: idA, IDB: idB, D1: d1, D2: d2})
}

// Trial a dimension change before touching the undo stack. In particular
// a rejected corner setback must leave the previous valid profile available.
func trialSketchDimension(doc *cad.Document, sk *cad.Sketch, id string, value float64) (*cad.Sketch, cad.SolveResult, cad.ConstraintKind, error) {
	var empty cad.SolveResult
	if sk == nil {
		return nil, empty, "", fmt.Errorf("请先开始或编辑草图")
	}
	trial := sk.Clone()
	for _, c := range trial.Constraints {
		if c.ID != id {
			continue
		}
		switch c.Kind {
		case cad.Distance, cad.Radius, cad.Diameter, cad.AngleRel, cad.ArcLength:
		default:
			return nil, empty, "", fmt.Errorf("所选关系不是尺寸")
		}
		if c.AxisAngle() {
			if math.IsNaN(value) || math.Abs(value) > 360 {
				return nil, empty, "", fmt.Errorf("请输入 -360° 到 360° 的方向角")
			}
			value = math.Mod(value+360, 360)
		} else if value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
			return nil, empty, "", fmt.Errorf("尺寸值必须为大于 0 的有限数")
		}
		if !c.Driving {
			return nil, empty, "", fmt.Errorf("参考尺寸由几何体决定，不能直接修改")
		}
		if err := doc.CheckParameterEdit(sk.ID+"."+id, c.Value, value); err != nil {
			return nil, empty, "", err
		}
		previous := c.Value
		c.Value = value
		res := cad.Solve(trial, cad.SolveOptions{})
		if !res.Solved {
			return nil, res, c.Kind, fmt.Errorf("尺寸修改失败，%s（%g → %g），%s", id, previous, value, sketchConflictReason(trial, res, id))
		}
		if err := sk.CheckCornerProfile(trial); err != nil {
			return nil, empty, "", err
		}
		return trial, res, c.Kind, nil
	}
	return nil, empty, "", fmt.Errorf("尺寸不存在")
}

func sketchConflictReason(sk *cad.Sketch, res cad.SolveResult, id string) string {
	ids, label := res.Conflicting, "请检查"
	for _, group := range res.ConflictGroups {
		if slices.Contains(group, id) {
			ids, label = group, "冲突组"
			break
		}
	}
	names := map[cad.ConstraintKind]string{cad.Fixed: "固定", cad.Horizontal: "水平", cad.Vertical: "竖直", cad.Coincident: "重合", cad.Equal: "等长", cad.EqualRadius: "等半径", cad.Distance: "距离", cad.Radius: "半径", cad.AngleRel: "角度", cad.ArcLength: "弧长", cad.Diameter: "直径", cad.Tangent: "相切", cad.Parallel: "平行", cad.Perpendicular: "垂直", cad.PointOnLine: "点在线上", cad.PointOnCircle: "点在圆上", cad.Midpoint: "中点", cad.Concentric: "同心", cad.Symmetric: "对称"}
	var reasons []string
	for _, c := range sk.Constraints {
		if !slices.Contains(ids, c.ID) {
			continue
		}
		name := names[c.Kind]
		if name == "" {
			name = string(c.Kind)
		}
		refs := slices.Clone(c.Refs)
		for _, p := range []cad.PointRef{c.A, c.B} {
			if p.Entity != "" {
				refs = append(refs, fmt.Sprintf("%s 点%d", p.Entity, p.Point+1))
			}
		}
		if c.IsDimension() {
			name += fmt.Sprintf(" %g", c.Value)
		}
		reasons = append(reasons, fmt.Sprintf("%s %s（%s）", c.ID, name, strings.Join(refs, "、")))
		if len(reasons) == 5 {
			break
		}
	}
	if len(reasons) == 0 {
		return res.Message
	}
	return res.Message + "。" + label + " " + strings.Join(reasons, "、")
}
