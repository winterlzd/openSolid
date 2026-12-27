package main

import (
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func (s *Solid) RepairProfile(docID string, revision int, sketchID string, tolerance float64, preview bool) (cad.ProfileRepair, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return cad.ProfileRepair{}, err
	}
	valid := func() bool {
		return s.ws.activeTab() == t && t.id == docID && t.rev == revision && t.editID != "" && t.editID == sketchID && t.dragSession == nil
	}
	if !valid() {
		s.mu.Unlock()
		return cad.ProfileRepair{}, fmt.Errorf("请重新检查正在编辑的草图")
	}
	sk, next := t.partDoc.Sketch(t.editID).Clone(), t.partDoc.NextID
	s.mu.Unlock()
	trial, next, solved, report, err := sk.CloseProfileGaps(next, tolerance)
	if err != nil {
		return report, err
	}
	s.mu.Lock()
	if !valid() {
		s.mu.Unlock()
		return cad.ProfileRepair{}, fmt.Errorf("草图已改变，请重新检查")
	}
	if preview {
		report.Revision = t.rev
		s.mu.Unlock()
		return report, nil
	}
	t.pushUndo("修复草图轮廓")
	*t.partDoc.Sketch(t.editID), t.partDoc.NextID, t.solve = *trial, next, solved
	t.rev++
	t.sketchRev++
	t.syncDirty()
	t.last = fmt.Sprintf("已闭合 %d 处间隙，%d 个重复图元转为构造线，识别 %d 个轮廓、%d 个内孔", report.Joins, report.Duplicates, report.Profiles, report.Holes)
	report.Revision = s.unlockAndNotify(true).Revision
	return report, nil
}

func profileGeometry(sk *cad.Sketch) *cad.Sketch {
	copy := &cad.Sketch{ID: sk.ID, Plane: sk.Plane, ProfileDirections: maps.Clone(sk.ProfileDirections),
		Corners: slices.Clone(sk.Corners), Entities: make([]*cad.Entity, 0, len(sk.Entities))}
	for _, e := range sk.Entities {
		if e != nil {
			copy.Entities = append(copy.Entities, e.Clone())
		}
	}
	return copy
}

// PickProfileAt follows the frontend's priority order of visible coplanar
// sketches. The input is a world-space point on their shared plane.
func (s *Solid) PickProfileAt(docID string, revision int, sketchIDs []string, point cad.Vec3) (string, error) {
	if n := point.Len(); math.IsInf(n, 0) || math.IsNaN(n) {
		return "", fmt.Errorf("无效的轮廓选择坐标")
	}
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return "", err
	}
	if t.id != docID || t.rev != revision || len(sketchIDs) > len(t.partDoc.Sketches) {
		s.mu.Unlock()
		return "", fmt.Errorf("零件已切换或更改，请重新选择")
	}
	ordered := make([]*cad.Sketch, 0, len(sketchIDs))
	for _, id := range sketchIDs {
		sk := t.partDoc.Sketch(id)
		if sk == nil || math.Abs(point.Sub(sk.Plane.Origin).Dot(sk.Plane.Normal())) > 1e-5 {
			continue
		}
		ordered = append(ordered, profileGeometry(sk))
	}
	s.mu.Unlock()
	for _, sk := range ordered {
		if id := sk.ProfileCellAt(sk.Plane.ToLocal(point)); id != "" {
			return id, nil
		}
	}
	return "", nil
}

// Take a private, geometry-only copy so a large check cannot hold up edits,
// and never expose the mutable document to the caller.
func (s *Solid) CheckSketchProfile(id string) (cad.ProfileReport, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return cad.ProfileReport{}, err
	}
	if id == "" {
		id = t.editID
	}
	sk := t.partDoc.Sketch(id)
	if sk == nil {
		s.mu.Unlock()
		return cad.ProfileReport{}, fmt.Errorf("请选择要检查的草图")
	}
	copy := profileGeometry(sk)
	s.mu.Unlock()
	report := copy.CheckProfile()
	exact := copy.DefaultExactProfile()
	report.Exact = &exact
	return report, nil
}

func constructionSelection(sk *cad.Sketch, ids []string) ([]*cad.Entity, error) {
	if sk == nil || len(ids) == 0 {
		return nil, fmt.Errorf("请选择草图实体")
	}
	seen := make(map[string]bool, len(ids))
	var result []*cad.Entity
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if sk.CornerMember(id) {
			return nil, fmt.Errorf("请先删除关联的圆角或倒角，再切换构造几何体")
		}
		e := sk.Entity(id)
		if e == nil {
			return nil, fmt.Errorf("找不到草图实体 %q", id)
		}
		result = append(result, e)
	}
	return result, nil
}

func toggleConstruction(entities []*cad.Entity) {
	for _, e := range entities {
		if e.Kind == cad.EntityCenterline {
			e.Kind = cad.EntityLine
			e.Construction = false
		} else {
			e.Construction = !e.Construction
		}
	}
}

// SketchChain resolves a segment selection in the already active sketch.
// Selecting connected geometry must not create an undo step or trigger a solve.
func (s *Solid) SketchChain(docID string, revision int, sketchID, entityID string) (cad.SketchChain, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return cad.SketchChain{}, err
	}
	if t.id != docID || t.rev != revision || t.editID == "" || t.editID != sketchID {
		return cad.SketchChain{}, fmt.Errorf("草图已切换或更改，请重新选择")
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		return cad.SketchChain{}, fmt.Errorf("请先编辑草图")
	}
	return sk.SelectChain(entityID)
}

// SelectConnected resolves the same logical part boundaries for the viewport,
// Convert Entities and text clients. Selection never changes history.
func (s *Solid) SelectConnected(docID string, revision int, kind, id, faceID string) (cad.ModelSelection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return cad.ModelSelection{}, err
	}
	if t.id != docID || t.rev != revision || t.partBuild == nil {
		return cad.ModelSelection{}, fmt.Errorf("零件已切换或更改，请重新选择")
	}
	return cad.SelectConnected(t.partBuild.BodyTess, kind, cad.TopoID(id), cad.TopoID(faceID))
}
