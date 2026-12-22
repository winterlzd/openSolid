package main

import (
	"context"
	"fmt"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

// Take an immutable product/placement snapshot under the workspace lock.
// OCCT can take seconds on large assemblies. Do not block editing, and never
// publish the answer against a different tab, configuration or drag pose.
func (s *Solid) assemblySelection(ids []string, docID string, revision int) (exactJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.assemblySelectionLocked(ids, docID, revision)
}

func (s *Solid) assemblySelectionLocked(ids []string, docID string, revision int) (exactJob, error) {
	t, err := s.requireAssemblyTab()
	if err != nil {
		return exactJob{}, err
	}
	if docID != "" && docID != t.id || revision != 0 && revision != t.rev {
		return exactJob{}, fmt.Errorf("装配文档或版本已改变，请重新读取装配")
	}
	if t.asmDrag != nil {
		return exactJob{}, fmt.Errorf("请先结束组件拖动")
	}
	if t.asmBuild == nil {
		s.rebuildTabLocked(t)
	}
	plan, err := t.asmDoc.ExactSelection(t.asmBuild, ids)
	if err != nil {
		return exactJob{}, err
	}
	return exactJob{tab: t, rev: t.rev, assembly: plan}, nil
}

// ScanLinearTravel is a read-only study. It deliberately does not unfix an
// imported assembly, drive any mates or create intermediate undo entries.
func (s *Solid) ScanLinearTravel(ctx context.Context, opts exchange.LinearTravelOptions, docID string, revision int) (exchange.LinearTravelResult, error) {
	if err := ctx.Err(); err != nil {
		return exchange.LinearTravelResult{}, err
	}
	s.mu.Lock()
	j, err := s.assemblySelectionLocked([]string{opts.ComponentID, opts.AgainstID}, docID, revision)
	if err != nil {
		s.mu.Unlock()
		return exchange.LinearTravelResult{}, err
	}
	hints := j.tab.asmBuild.TravelPlaneOffsets(opts.ComponentID, opts.AgainstID, opts.Direction)
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	guard := func() error { return s.checkAssemblyRevision(j) }
	result, err := exchange.LinearTravel(ctx, j.assembly, opts, hints, guard)
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = guard()
	}
	if err != nil {
		return exchange.LinearTravelResult{}, err
	}
	result.DocID, result.Revision = j.tab.id, j.rev
	return result, nil
}

func (s *Solid) checkAssemblyRevision(j exactJob) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ws.activeTab() != j.tab || j.tab.rev != j.rev || j.tab.asmDrag != nil {
		return fmt.Errorf("装配已改变，请重新检查")
	}
	return nil
}

// CheckAssemblyExact measures the true minimum even if no pair is within the
// requested clearance. A zero threshold selects interference/contact only.
func (s *Solid) CheckAssemblyExact(opts cad.ClearanceOptions, limit int, docID string, revision int) (exchange.AssemblyCheck, error) {
	j, err := s.assemblySelection(opts.ComponentIDs, docID, revision)
	if err != nil {
		return exchange.AssemblyCheck{}, err
	}
	if limit == 0 {
		limit = 64
	}
	result, err := exchange.CheckAssembly(j.assembly, opts.MinClearance, opts.IgnoreTouching, limit)
	if err == nil {
		err = s.checkAssemblyRevision(j)
	}
	if err != nil {
		return exchange.AssemblyCheck{}, err
	}
	result.DocID, result.Revision = j.tab.id, j.rev
	return result, nil
}

// InspectAssemblyExact uses each selected product's own density and includes
// configured and mirrored instances as well as the effects of assembly cuts.
func (s *Solid) InspectAssemblyExact(ids []string, docID string, revision int) (exchange.Report, error) {
	j, err := s.assemblySelection(ids, docID, revision)
	if err != nil {
		return exchange.Report{}, err
	}
	result, err := exchange.EvaluateAssembly(j.assembly, "", nil)
	if err == nil && result.MassProperties == nil {
		err = fmt.Errorf("当前 OCCT 组件未返回装配质量属性")
	}
	if err == nil {
		err = s.checkAssemblyRevision(j)
	}
	if err != nil {
		return exchange.Report{}, err
	}
	return result, nil
}
