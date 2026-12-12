package main

import (
	"fmt"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

const projectionLocked = "转换图元由实体边线驱动，请先断开转换引用"

func (s *Solid) rejectProjectedDrag() (Snapshot, error) {
	snap := s.snapshot(true)
	s.mu.Unlock()
	return snap, fmt.Errorf("%s", projectionLocked)
}

// EditProjection detaches one or more converted entities, or rebinds one
// projected entity to a different edge without changing its ID.
func (s *Solid) EditProjection(action string, ids []string, edgeID string) (Snapshot, error) {
	return s.changeSketch("编辑转换引用", true, func(d *cad.Document, sk *cad.Sketch, bodies []*cad.Mesh) (string, error) {
		return editProjection(d, sk, bodies, action, ids, edgeID)
	})
}

func editProjection(d *cad.Document, sk *cad.Sketch, bodies []*cad.Mesh, action string, ids []string, edgeID string) (string, error) {
	if sk == nil {
		return "", fmt.Errorf("请先编辑草图")
	}
	switch action {
	case "detach":
		return "已断开转换引用，图元可独立编辑", sk.DetachProjection(ids)
	case "rebind":
		if len(ids) != 1 || edgeID == "" {
			return "", fmt.Errorf("请选择一个转换图元和一条新源边")
		}
		return "已重新关联源边", d.RebindProjection(sk, bodies, ids[0], cad.TopoID(edgeID))
	default:
		return "", fmt.Errorf("未知的转换引用操作")
	}
}

func stageFinishedSketch(t *docTab) error {
	if t.editID == "" || t.partDoc.Sketch(t.editID) == nil {
		return fmt.Errorf("没有正在编辑的草图")
	}
	trial := clonePartDoc(t.partDoc)
	if trial == nil {
		return fmt.Errorf("无法创建草图重建副本")
	}
	sk := trial.Sketch(t.editID)
	res := cad.Solve(sk, cad.SolveOptions{})
	if !res.Solved {
		return fmt.Errorf("草图约束无法满足，%s", res.Message)
	}
	build := trial.RebuildFrom(t.partBuild)
	if err := trial.CheckDatumChanges(t.partBuild, build); err != nil {
		return err
	}
	if msg := build.SupportErrors[sk.ID]; msg != "" {
		return fmt.Errorf("%s", msg)
	}
	for _, f := range trial.Features {
		if f.Error != "" && (t.partDoc.Feature(f.ID).Error == "" || f.SketchID == sk.ID) {
			return fmt.Errorf("草图修改导致 %s 重建失败，%s", f.Name, f.Error)
		}
	}
	if build.Error != "" && (t.partBuild == nil || t.partBuild.Error == "") {
		return fmt.Errorf("%s", build.Error)
	}
	t.partDoc, t.partBuild = trial, build
	t.solve = res
	t.editID, t.sketchSession, t.dragSession = "", nil, nil
	t.last = "草图已退出编辑，" + res.Message
	return nil
}
