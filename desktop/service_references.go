package main

import (
	"fmt"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// ReattachSketchSupport retains the sketch and all its constraints. The new
// support must resolve before its first consuming feature, not just somewhere
// in the final body. A failed trial must not change undo history or linked tabs.
func (s *Solid) ReattachSketchSupport(id string, in SketchSupportInput) (Snapshot, error) {
	s.mu.Lock()
	fail := func(err error) (Snapshot, error) { snap := s.snapshot(false); s.mu.Unlock(); return snap, err }
	t, err := s.requirePartTab()
	if err != nil {
		return fail(err)
	}
	trial, build, err := trialSketchSupport(t, id, in)
	if err != nil {
		return fail(err)
	}
	t.pushUndo("重新选择草图平面")
	t.partDoc, t.partBuild = trial, build
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.bodyRev++
	t.last = "已重新关联" + trial.Sketch(id).Name
	s.propagatePartUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(false), nil
}

// RepairMate matches only geometrically unique references on the original
// components. UpdateMate is the manual alternative when no such match exists.
func (s *Solid) RepairMate(id string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	trial := cloneAssemblyDoc(t.asmDoc)
	if trial == nil || trial.Mate(id) == nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("配合不存在")
	}
	if t.asmBuild == nil {
		t.asmBuild = t.asmDoc.Rebuild(s.ws)
	}
	if err := trial.Mate(id).RepairReferences(t.asmBuild.ByID); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	return s.commitMateTrial(t, trial, id, "修复配合")
}

func (s *Solid) commitMateTrial(t *docTab, trial *cad.AssemblyDoc, id, label string) (Snapshot, error) {
	if t.asmDrag != nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("请先结束正在进行的拖动")
	}
	m := trial.Mate(id)
	if t.asmBuild == nil {
		t.asmBuild = t.asmDoc.Rebuild(s.ws)
	}
	if err := m.RefreshReferences(t.asmBuild.ByID); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	if m.Kind.IsLimit() {
		if err := trial.ValidateStructure(); err != nil {
			s.mu.Unlock()
			return Snapshot{}, err
		}
		if !m.Suppressed {
			if _, err := m.LimitReadout(trial); err != nil {
				s.mu.Unlock()
				return Snapshot{}, err
			}
		}
	}
	if err := m.ResetTransmission(trial); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	build := trial.Rebuild(s.ws)
	if build.TreeError != "" {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("%s", build.TreeError)
	}
	if m.Error != "" {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("%s", m.Error)
	}
	if m.Kind.IsLimit() && !m.Suppressed && (!build.Solve.Converged || build.Solve.MaxResid > 1e-5) {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("所设限位与已有配合冲突")
	}
	for _, other := range trial.Mates {
		if old := t.asmDoc.Mate(other.ID); other.Error != "" && (old == nil || old.Error == "") {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("%s：%s", other.Name, other.Error)
		}
	}
	t.pushUndo(label + " " + m.Name)
	if t.asmDoc.Mate(id) == nil {
		t.created = id
	}
	t.asmDoc, t.asmBuild = trial, build
	t.lastInterference = nil
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已" + label + " " + m.Name
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(false), nil
}

func updateMateFields(m *cad.Mate, in MateInput) {
	if in.Kind != "" {
		m.Kind = cad.MateKind(strings.TrimSpace(in.Kind))
	}
	if in.RefA != (cad.MateRef{}) {
		m.RefA = in.RefA
	}
	if in.RefB != (cad.MateRef{}) {
		m.RefB = in.RefB
	}
	if m.Kind != cad.MateWidth && m.Kind != cad.MateSymmetric && m.Kind != cad.MateHinge {
		m.RefC = nil
	} else if in.RefC != nil {
		m.RefC = cloneMateRefPtr(in.RefC)
	}
	if m.Kind != cad.MateWidth && m.Kind != cad.MateHinge {
		m.RefD = nil
	} else if in.RefD != nil {
		m.RefD = cloneMateRefPtr(in.RefD)
	}
	if strings.TrimSpace(in.Alignment) != "" {
		m.Alignment = in.Alignment
	}
	m.Value, m.Flip, m.LockRotation = in.Value, in.Flip, in.LockRotation
	m.LockRelPose = nil
	// port-assembly-ext
	applyExtMateInput(m, in)
}

func trialSketchSupport(t *docTab, id string, in SketchSupportInput) (*cad.Document, *cad.BuildResult, error) {
	fail := func(err error) (*cad.Document, *cad.BuildResult, error) { return nil, nil, err }
	if t.editID != "" {
		return fail(fmt.Errorf("请先结束当前草图编辑"))
	}
	trial := clonePartDoc(t.partDoc)
	if trial == nil {
		return fail(fmt.Errorf("无法创建支撑面预览"))
	}
	sk := trial.Sketch(id)
	if sk == nil {
		return fail(fmt.Errorf("未找到草图 %s", id))
	}
	if in.Kind == "refPlane" && trial.RefFrameByID(in.ID) != nil {
		in.Kind = "refFrame"
	}
	switch in.Kind {
	case "face":
		if in.TopoID == "" {
			return fail(fmt.Errorf("请选取带拓扑标识的实体平面"))
		}
		sk.Support = "实体平面"
		// Reset plane so RebuildFrom resolves the face at its historical state
		// with canonical AxisAlignedPlane axes and the projected world origin.
		sk.Plane = cad.Plane{}
		sk.SupportRef = &cad.SupportRef{Kind: "face", ID: in.TopoID, Face: &cad.FaceRef{TopoID: cad.TopoID(in.TopoID)}}
	case "refFrame":
		if _, err := t.partDoc.ResolveFrame(t.partBuild, in.ID); err != nil {
			return fail(err)
		}
		sk.SupportRef = &cad.SupportRef{Kind: "refFrame", ID: in.ID}
	case "refPlane":
		rp := trial.RefPlaneByID(in.ID)
		if rp == nil {
			return fail(fmt.Errorf("基准面不存在"))
		}
		sk.Support, sk.Plane = rp.Name, rp.Plane.WithProjectedWorldOrigin()
		sk.SupportRef = &cad.SupportRef{Kind: "refPlane", ID: rp.ID}
	case "standard":
		switch in.ID {
		case "Front":
			sk.Plane, sk.Support = cad.PlaneXY(), "前视基准面"
		case "Top":
			sk.Plane, sk.Support = cad.PlaneXZ(), "上视基准面"
		case "Right":
			sk.Plane, sk.Support = cad.PlaneYZ(), "右视基准面"
		default:
			return fail(fmt.Errorf("未知标准基准面 %q", in.ID))
		}
		sk.SupportRef = &cad.SupportRef{Kind: "standard", ID: in.ID}
	default:
		return fail(fmt.Errorf("请指定实体平面或基准面"))
	}
	build := trial.RebuildFrom(t.partBuild)
	if msg := build.SupportErrors[id]; msg != "" {
		return fail(fmt.Errorf("%s", msg))
	}
	for _, f := range trial.Features {
		if f.Error != "" && (t.partDoc.Feature(f.ID).Error == "" || f.SketchID == id) {
			return fail(fmt.Errorf("重新关联失败，%s：%s", f.Name, f.Error))
		}
	}
	return trial, build, nil
}

// Numeric bounds are a pair. In particular, two explicit zeros mean a
// locked joint and must remain distinguishable from a missing input.
func (in MateInput) applyMateBounds(t *docTab, m *cad.Mate) error {
	if t.asmDrag != nil {
		return fmt.Errorf("请先结束正在进行的拖动")
	}
	if in.DocID != "" && (t.id != in.DocID || t.rev != in.Revision) {
		return fmt.Errorf("装配体已更改，请重新选择配合参考")
	}
	m.Min, m.Max = 0, 0
	if !m.Kind.IsLimit() {
		if in.Min != nil || in.Max != nil {
			return fmt.Errorf("普通配合不能设置行程上下限")
		}
		return nil
	}
	if in.Min == nil || in.Max == nil {
		return fmt.Errorf("请同时输入限位下限和上限")
	}
	if in.Value != 0 || in.RefC != nil || in.RefD != nil || in.LockRotation {
		return fmt.Errorf("限位仅使用两个参考与上下限，不接受固定值或锁定旋转")
	}
	m.Min, m.Max = *in.Min, *in.Max
	return nil
}
