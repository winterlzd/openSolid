package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func (s *Solid) assemblySource(in InsertComponentInput) bool {
	if in.SourceDocID != "" {
		t := s.ws.findTab(in.SourceDocID)
		return t != nil && t.kind == DocKindAssembly
	}
	return strings.EqualFold(filepath.Ext(in.SourcePath), ".osa")
}

func containsAssembly(src *cad.AssemblyDoc, target *docTab) bool {
	if src == target.asmDoc || !src.Created.IsZero() && src.Created.Equal(target.asmDoc.Created) {
		return true
	}
	for _, c := range src.Components {
		if c.EmbeddedAssembly != nil && (c.SourceDocID == target.id || sameFilePath(c.SourcePath, target.path) || containsAssembly(c.EmbeddedAssembly, target)) {
			return true
		}
	}
	return false
}

// Materialize all direct part references at the instant of insertion. Copy
// the source rather than a pinned configuration so its original row remains
// available offline. Nested components are already self-contained.
func (s *Solid) rigidSnapshot(target *docTab, id, path string) (*cad.AssemblyDoc, string, string, error) {
	if id == target.id || sameFilePath(path, target.path) {
		return nil, "", "", fmt.Errorf("不能将装配体插入自身")
	}
	source := s.ws.findTab(id)
	if source == nil && path != "" {
		source = s.ws.findTabByPath(path)
	}
	if source != nil {
		if source.kind != DocKindAssembly || source.asmDrag != nil || source == target {
			return nil, "", "", fmt.Errorf("请先结束源装配中的拖动，并选择另一个装配体")
		}
		id, path = source.id, source.path
	} else if path != "" {
		// An explicit refresh reads the file even if its timestamp has not changed.
		delete(s.ws.diskAsmCache, filepath.Clean(path))
		id = ""
	}
	src, b, err := s.ws.ResolveAssembly(id, path)
	if err != nil {
		return nil, "", "", fmt.Errorf("无法读取源装配，请确认已打开原文档或源文件仍可访问：%w", err)
	}
	if err = src.CheckModel(b); err != nil {
		return nil, "", "", fmt.Errorf("源装配不可用：%w", err)
	}
	if containsAssembly(src, target) {
		return nil, "", "", fmt.Errorf("插入会造成装配体循环引用")
	}
	cp := cloneAssemblyDoc(src)
	if cp == nil {
		return nil, "", "", fmt.Errorf("无法复制装配体")
	}
	for _, c := range cp.Components {
		if c.EmbeddedAssembly != nil || c.Suppressed {
			continue
		}
		r := b.ByID[c.ID]
		if r == nil || r.SourcePart == nil {
			return nil, "", "", fmt.Errorf("无法嵌入零件 %s", c.Name)
		}
		pt := s.ws.findTab(c.SourceDocID)
		if pt == nil {
			pt = s.ws.findTabByPath(c.SourcePath)
		}
		if pt != nil && pt.editID != "" {
			return nil, "", "", fmt.Errorf("请先结束 %s 的草图编辑", pt.title())
		}
		c.EmbeddedPart = clonePartDoc(r.SourcePart)
		if c.EmbeddedPart == nil {
			return nil, "", "", fmt.Errorf("零件 %s 无法保存为快照", c.Name)
		}
	}
	if err := cp.CheckModel(cp.Rebuild(nil)); err != nil {
		return nil, "", "", fmt.Errorf("装配体快照无法独立重建：%w", err)
	}
	return cp, id, path, nil
}

// Use this occurrence's pose as the starting point when the source changes.
// Fresh constraints (including new limits) are always solved against the
// refreshed geometry. Reused local IDs do not establish document identity.
func retainFlexiblePoses(old, fresh *cad.AssemblyDoc) {
	if old.Created.IsZero() || !old.Created.Equal(fresh.Created) {
		return
	}
	preserved := make(map[string]bool)
	for _, next := range fresh.Components {
		prev := old.Component(next.ID)
		if prev == nil || prev.Suppressed || next.Suppressed {
			continue
		}
		if x, y := prev.EmbeddedAssembly, next.EmbeddedAssembly; x != nil && y != nil {
			if x.Created.IsZero() || !x.Created.Equal(y.Created) {
				continue
			}
			if prev.Flexible && next.Flexible {
				retainFlexiblePoses(x, y)
			}
		} else if x, y := prev.EmbeddedPart, next.EmbeddedPart; x == nil || y == nil || x.Created.IsZero() || !x.Created.Equal(y.Created) {
			continue
		}
		if !next.Fixed && !prev.Fixed {
			next.Pose = prev.Pose
			preserved[next.ID] = true
		}
	}
	// Rotation quaternions cannot tell apart 0 and 720 degrees. Keep full
	// turns only when both shafts, direction, ratio and zeroes still match.
	for _, m := range fresh.Mates {
		if m.Motion == nil || m.Suppressed || !preserved[m.RefA.ComponentID] || !preserved[m.RefB.ComponentID] {
			continue
		}
		prev := old.Mate(m.ID)
		if prev == nil || prev.Suppressed || prev.Motion == nil || prev.Kind != m.Kind || prev.Value != m.Value || prev.Flip != m.Flip {
			continue
		}
		same := func(a, b cad.MateRef) bool {
			return a.ComponentID == b.ComponentID && a.SubPath == b.SubPath && a.TopoID == b.TopoID && a.RefKind == b.RefKind
		}
		if m.Kind.PowerTransmission() && (prev.Transmission == nil || m.Transmission == nil || *prev.Transmission != *m.Transmission) {
			continue
		}
		if same(prev.RefA, m.RefA) && same(prev.RefB, m.RefB) && prev.Motion.ZeroA == m.Motion.ZeroA && prev.Motion.ZeroB == m.Motion.ZeroB {
			m.Motion.AngleA, m.Motion.AngleB = prev.Motion.AngleA, prev.Motion.AngleB
		}
	}
}

// RefreshSubassembly is an explicit revision-checked transaction. A failed
// external reference, broken child or lost parent mate leaves the old snapshot.
func (s *Solid) RefreshSubassembly(compID, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	fail := func(err error) (Snapshot, error) { s.mu.Unlock(); return Snapshot{}, err }
	t, err := s.requireAssemblyTab()
	if err != nil {
		return fail(err)
	}
	if t.asmDrag != nil || docID != "" && docID != t.id || revision > 0 && revision != t.rev {
		return fail(fmt.Errorf("装配体已改变，请重新选择子装配"))
	}
	c := t.asmDoc.Component(compID)
	if c == nil || c.EmbeddedAssembly == nil || c.Suppressed {
		return fail(fmt.Errorf("请选择未压缩的子装配"))
	}
	cp, id, path, err := s.rigidSnapshot(t, c.SourceDocID, c.SourcePath)
	if err != nil {
		return fail(err)
	}
	// Do not bind a saved path to a different assembly with reused local IDs.
	if original := c.EmbeddedAssembly.Created; !original.IsZero() && !original.Equal(cp.Created) {
		return fail(fmt.Errorf("源文件已更换，不能自动重用原配合路径"))
	}
	trial := cloneAssemblyDoc(t.asmDoc)
	if trial == nil {
		return fail(fmt.Errorf("无法试算子装配更新"))
	}
	changed := trial.Component(compID)
	if changed.Flexible {
		retainFlexiblePoses(changed.EmbeddedAssembly, cp)
	}
	changed.EmbeddedAssembly, changed.SourceDocID, changed.SourcePath = cp, id, path
	build := trial.Rebuild(s.ws)
	if err = trial.CheckModel(build); err != nil {
		return fail(fmt.Errorf("更新会导致装配失效：%w", err))
	}
	// Part-local topology IDs can be reused by a replacement part. Never
	// reconnect a parent mate to an unrelated document at the same path.
	if t.asmBuild != nil {
		for _, m := range t.asmDoc.Mates {
			for _, ref := range []*cad.MateRef{&m.RefA, &m.RefB, m.RefC, m.RefD} {
				if ref == nil || ref.ComponentID != c.ID || ref.SubPath == "" {
					continue
				}
				key := c.ID + "/" + ref.SubPath
				a, b := t.asmBuild.ByID[key], build.ByID[key]
				if a == nil || a.SourcePart == nil || a.SourcePart.Created.IsZero() {
					continue
				}
				if b == nil || b.SourcePart == nil || !a.SourcePart.Created.Equal(b.SourcePart.Created) {
					return fail(fmt.Errorf("%s 引用的零件 %s 已被替换或移除，无法重用原配合", m.Name, ref.SubPath))
				}
			}
		}
	}
	t.pushUndo("更新子装配 " + c.Name)
	t.asmDoc, t.asmBuild = trial, build
	t.lastInterference = nil
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已更新子装配 " + c.Name
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(false), nil
}

func (s *Solid) openAssemblySourceLocked(t *docTab, c *cad.AssemblyComponent) (Snapshot, error) {
	src := s.ws.findTab(c.SourceDocID)
	if src == nil && c.SourcePath != "" {
		src = s.ws.findTabByPath(c.SourcePath)
	}
	if src != nil && src != t && src.kind == DocKindAssembly {
		s.ws.activeID = src.id
		src.modified = false
		src.rev++
		return s.unlockAndNotify(false), nil
	}
	if path := c.SourcePath; path != "" && !sameFilePath(path, t.path) {
		s.mu.Unlock()
		return s.OpenPath(path)
	}
	s.mu.Unlock()
	return Snapshot{}, fmt.Errorf("源装配未打开且没有文件路径，当前使用内嵌快照")
}

// SetComponentFlexible toggles only this occurrence. Freeze the latest
// solved child poses on return to rigid mode; do not reload the source.
func (s *Solid) SetComponentFlexible(compID string, flexible bool, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	fail := func(err error) (Snapshot, error) { s.mu.Unlock(); return Snapshot{}, err }
	t, err := s.requireAssemblyTab()
	if err != nil {
		return fail(err)
	}
	if t.asmDrag != nil || docID != "" && docID != t.id || revision > 0 && revision != t.rev {
		return fail(fmt.Errorf("装配体已改变，请重新选择子装配"))
	}
	c := t.asmDoc.Component(compID)
	if c == nil || c.EmbeddedAssembly == nil || c.Suppressed {
		return fail(fmt.Errorf("请选择未压缩的直接子装配实例"))
	}
	if flexible == c.Flexible {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, nil
	}
	trial := cloneAssemblyDoc(t.asmDoc)
	if trial == nil {
		return fail(fmt.Errorf("无法试算子装配运动"))
	}
	trial.Component(compID).Flexible = flexible
	build := trial.Rebuild(s.ws)
	if err := trial.CheckModel(build); err != nil {
		return fail(fmt.Errorf("切换会使装配失效，%w", err))
	}
	label := "设为刚性 "
	if flexible {
		label = "设为柔性 "
	}
	t.pushUndo(label + c.Name)
	t.asmDoc, t.asmBuild = trial, build
	t.lastInterference = nil
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已" + label + c.Name
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(false), nil
}

// A flexible member and another leaf of the same occurrence can move
// independently. The solver also checks the final (possibly fixed) frames.
func distinctMateComponents(a *cad.AssemblyDoc, x, y cad.MateRef) bool {
	if x.ComponentID != y.ComponentID {
		return true
	}
	c := a.Component(x.ComponentID)
	return c != nil && c.Flexible && x.SubPath != y.SubPath
}

// JointView lists only the inputs that can be driven. Child mate definitions
// remain part of their own snapshot and cannot be deleted from the parent.
type JointView struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Kind    cad.MateKind      `json:"kind"`
	Members []string          `json:"members,omitempty"`
	Limit   *cad.LimitReading `json:"limit,omitempty"`
	Drive   *cad.DriveReadout `json:"drive,omitempty"`
}

func flexibleJoints(a *cad.AssemblyDoc, rootID string, limit int) []JointView {
	if !a.HasFlexible() {
		return nil
	}
	var joints []JointView
	var visit func(*cad.AssemblyDoc, string)
	visit = func(d *cad.AssemblyDoc, path string) {
		if path != "" {
			for _, m := range d.Mates {
				if limit > 0 && len(joints) >= limit {
					return
				}
				if m.Suppressed || m.Error != "" || !m.Kind.IsLimit() && !m.Kind.Mechanical() {
					continue
				}
				j := JointView{ID: path + "/" + m.ID, Name: m.Name, Kind: m.Kind}
				for _, ref := range []cad.MateRef{m.RefA, m.RefB} {
					if ref.ComponentID != "" {
						member := path + "/" + ref.ComponentID
						if ref.SubPath != "" {
							member += "/" + ref.SubPath
						}
						j.Members = append(j.Members, member)
					}
				}
				if m.Kind.IsLimit() {
					v, err := m.LimitReadout(d)
					if err != nil {
						continue
					}
					j.Limit = &v
				} else {
					j.Drive = m.DriveReadout(d)
					if j.Drive == nil {
						continue
					}
				}
				joints = append(joints, j)
			}
		}
		for _, c := range d.Components {
			if !c.Flexible || c.Suppressed || c.EmbeddedAssembly == nil || path == "" && rootID != "" && c.ID != rootID {
				continue
			}
			if limit > 0 && len(joints) >= limit {
				return
			}
			id := c.ID
			if path != "" {
				id = path + "/" + id
			}
			visit(c.EmbeddedAssembly, id)
		}
	}
	visit(a, "")
	return joints
}
