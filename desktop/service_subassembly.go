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
		return fail(fmt.Errorf("请选择未压缩的刚性子装配"))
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
	t.last = "已更新刚性子装配 " + c.Name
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
