package main

import (
	"fmt"
	"slices"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

type wallScanCache struct {
	rev, bodyRev int
	scope        cad.WallOptions
	scan         *cad.WallScan
}

// InspectPlasticWall samples a private mesh copy. The BVH and ray queries
// run without the document lock, never recording a modelling operation.
func (s *Solid) InspectPlasticWall(o cad.WallOptions) (*cad.WallReport, error) {
	if err := o.Check(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if err = t.usablePartGeometry(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if t.editID != "" || t.partBuild == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("请先退出草图并选择一个实体面")
	}
	// Recolouring an unchanged scan is independent of part complexity.
	// Keep one scope per tab and never pin the previous mesh in the cache.
	cache := wallScanCache{rev: t.rev, bodyRev: t.bodyRev, scope: o}
	cache.scope.Minimum, cache.scope.Maximum = 0, 0
	if c := t.wallScan; c != nil && c.rev == cache.rev && c.bodyRev == cache.bodyRev && c.scope == cache.scope {
		s.mu.Unlock()
		return c.scan.Report(o.Minimum, o.Maximum), nil
	}
	m, err := t.wallBodyLocked(o.FaceTopoID)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	cache.scan, err = m.ScanWall(o)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.ws.activeTab() != t || t.rev != cache.rev || t.bodyRev != cache.bodyRev || t.editID != "" {
		s.mu.Unlock()
		return nil, fmt.Errorf("测量过程中零件已更改，请重新取样")
	}
	t.wallScan = &cache
	s.mu.Unlock()
	return cache.scan.Report(o.Minimum, o.Maximum), nil
}

func (t *docTab) wallBodyLocked(id cad.TopoID) (*cad.Mesh, error) {
	var found *cad.Mesh
	for _, m := range t.partBuild.Bodies {
		if m == nil || id != "" && !slices.Contains(m.FaceIDs, id) {
			continue
		}
		if found != nil {
			if id == "" {
				return nil, fmt.Errorf("有多个实体，请点选待测实体上的任意面")
			}
			return nil, fmt.Errorf("支撑面对应多个实体，请重新选择")
		}
		found = m
	}
	if found == nil {
		return nil, fmt.Errorf("所选面不属于当前实体，请重新选择")
	}
	if len(found.Tris) > 500000 {
		return nil, fmt.Errorf("壁厚取样支持最多 50 万面片的单个实体")
	}
	return &cad.Mesh{Verts: slices.Clone(found.Verts), Tris: slices.Clone(found.Tris), FaceIDs: slices.Clone(found.FaceIDs)}, nil
}

// PlasticPoint locates a click in the frame used by plastic features.
func (s *Solid) PlasticPoint(ref cad.FaceRef) (cad.Vec2, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return cad.Vec2{}, err
	}
	if err = t.usablePartGeometry(); err != nil {
		return cad.Vec2{}, err
	}
	return t.partBuild.PlasticPoint(ref)
}
