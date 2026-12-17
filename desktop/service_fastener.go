package main

import (
	"fmt"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

type FastenerRequest struct {
	DocID        string              `json:"docId,omitempty"`
	Revision     int                 `json:"revision,omitempty"`
	Fastener     cad.FastenerOptions `json:"fastener"`
	RequireExact bool                `json:"requireExact,omitempty"`
}
type FastenerResult struct {
	DocID     string           `json:"docId"`
	Revision  int              `json:"revision"`
	Plan      cad.FastenerPlan `json:"plan"`
	Kernel    string           `json:"kernel,omitempty"`
	CreatedID string           `json:"createdId,omitempty"`
}

// PlanFasteners does not modify the assembly. With requireExact, also run
// the full trial solve and B-Rep collision check used for insertion.
func (s *Solid) PlanFasteners(req FastenerRequest) (FastenerResult, error) {
	return s.smartFasteners(req, false)
}

// InsertSmartFasteners regenerates the selection from the current revision,
// never trusting geometry or IDs from a serialized plan.
func (s *Solid) InsertSmartFasteners(req FastenerRequest) (FastenerResult, error) {
	if req.DocID == "" || req.Revision <= 0 {
		return FastenerResult{}, fmt.Errorf("请先获取装配文档和修订号")
	}
	return s.smartFasteners(req, true)
}

func (s *Solid) smartFasteners(req FastenerRequest, commit bool) (FastenerResult, error) {
	var out FastenerResult
	s.mu.Lock()
	notify := false
	defer func() {
		if !notify {
			s.mu.Unlock()
		}
	}()
	t, err := s.requireAssemblyTab()
	if err != nil {
		return out, err
	}
	if req.DocID != "" && req.DocID != t.id || req.Revision != 0 && req.Revision != t.rev || t.asmDrag != nil {
		return out, fmt.Errorf("装配已改变或正在拖动，请重新选型")
	}
	if t.asmBuild == nil {
		s.rebuildTabLocked(t)
	}
	if err = t.asmDoc.CheckModel(t.asmBuild); err != nil {
		return out, err
	}
	out.DocID, out.Revision = t.id, t.rev
	out.Plan, err = t.asmBuild.PlanFasteners(req.Fastener)
	if err != nil || !commit && (!req.RequireExact || len(out.Plan.Sets) == 0) {
		return out, err
	}
	trial := cloneAssemblyDoc(t.asmDoc)
	if trial == nil {
		return out, fmt.Errorf("无法创建扣件试算")
	}
	if err = trial.ApplyFasteners(&out.Plan); err != nil {
		return out, err
	}
	build := trial.Rebuild(s.ws)
	if err = trial.CheckModel(build); err != nil {
		return out, err
	}
	if !build.Solve.Converged {
		return out, fmt.Errorf("扣件配合无法收敛，%s", build.Solve.Message)
	}
	created := map[string]bool{}
	for _, set := range out.Plan.Sets {
		for i, part := range set.Parts {
			created[part.ID] = true
			if !commit {
				set.Parts[i].ID = ""
			}
		}
	}
	for fid, targets := range build.FeatureTargets {
		for _, id := range targets {
			if created[id] {
				return out, fmt.Errorf("装配加工 %s 会切除新扣件，请先限定该特征的零件范围", fid)
			}
		}
	}
	if req.RequireExact {
		job, e := trial.ExactAssembly(build)
		if e != nil {
			return out, e
		}
		s.mu.Unlock()
		check, e := exchange.CheckAssembly(job, 0, true, 256)
		s.mu.Lock()
		if e != nil {
			return out, e
		}
		if s.ws.activeTab() != t || t.rev != out.Revision || t.asmDrag != nil {
			return out, fmt.Errorf("装配在精确校验期间已改变，请重新选型")
		}
		for _, pair := range check.Pairs {
			if created[pair.CompA] || created[pair.CompB] {
				return out, fmt.Errorf("扣件干涉：%s 与 %s，重叠 %.6g mm³", pair.NameA, pair.NameB, pair.Volume)
			}
		}
		if check.Truncated {
			return out, fmt.Errorf("装配干涉对过多，无法确认扣件是否安全")
		}
		out.Kernel = check.Kernel
	}
	if !commit {
		return out, nil
	}
	t.pushUndo("插入智能扣件")
	t.asmDoc, t.asmBuild = trial, build
	t.lastInterference = nil
	out.CreatedID = out.Plan.Sets[0].Parts[0].ID
	t.created = out.CreatedID
	t.syncDirty()
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	t.rev++
	t.bodyRev++
	t.last = fmt.Sprintf("已插入 %d 组智能扣件，共 %d 个零件", len(out.Plan.Sets), out.Plan.PartCount)
	notify = true
	out.Revision = s.unlockAndNotify(false).Revision
	return out, nil
}
