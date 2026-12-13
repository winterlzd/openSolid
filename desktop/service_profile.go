package main

import (
	"fmt"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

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
	copy := &cad.Sketch{ID: id, Entities: make([]*cad.Entity, 0, len(sk.Entities))}
	for _, e := range sk.Entities {
		if e != nil {
			copy.Entities = append(copy.Entities, e.Clone())
		}
	}
	s.mu.Unlock()
	report := copy.CheckProfile()
	exact := copy.ExactProfile()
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
