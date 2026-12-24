package main

import (
	"context"
	"fmt"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// DesignIntentResult is compact metadata and state, never geometry arrays.
type DesignIntentResult struct {
	DocID             string            `json:"docId"`
	Revision          int               `json:"revision"`
	Changed           bool              `json:"changed"`
	ParametersChanged bool              `json:"parametersChanged"`
	Intent            *cad.DesignIntent `json:"intent"`
	Design            cad.DesignState   `json:"design"`
}

// UpdateDesignIntent atomically stores the brief and, when supplied, changes
// formula cells. Any invalid formula, rebuild failure or invalid check leaves
// the active document, its history and revision untouched.
func (s *Solid) UpdateDesignIntent(clear bool, patch cad.DesignIntentPatch, docID string, ifRevision int) (DesignIntentResult, error) {
	s.mu.Lock()
	fail := func(err error) (DesignIntentResult, error) { s.mu.Unlock(); return DesignIntentResult{}, err }
	t, err := s.requirePartTab()
	if err != nil {
		return fail(err)
	}
	if docID != "" && docID != t.id || ifRevision > 0 && ifRevision != t.rev {
		return fail(fmt.Errorf("文档已更改，请重新读取设计意图"))
	}
	if t.editID != "" || t.edit3DID != "" || t.dragSession != nil {
		return fail(fmt.Errorf("请先结束草图编辑和拖动"))
	}
	if clear {
		if patch.Goal != nil || patch.Requirements != nil || patch.Assumptions != nil || patch.OpenQuestions != nil ||
			patch.Acceptance != nil || len(patch.Variables) > 0 || len(patch.Parameters) > 0 {
			return fail(fmt.Errorf("action=clear 不能同时修改设计意图字段或参数"))
		}
	} else if len(patch.Variables) > 0 || len(patch.Parameters) > 0 {
		if t.partDoc.RollbackAfter != "" {
			return fail(fmt.Errorf("请先将回退栏移至特征树末尾"))
		}
	}
	var nextIntent *cad.DesignIntent
	changed := false
	if clear {
		changed = t.partDoc.DesignIntent != nil
	} else {
		nextIntent, changed, err = t.partDoc.DesignIntent.WithPatch(patch)
		if err != nil {
			return fail(err)
		}
	}
	hasFormula := len(patch.Variables) > 0 || len(patch.Parameters) > 0
	if !changed && !hasFormula {
		out := DesignIntentResult{DocID: t.id, Revision: t.rev, Intent: t.partDoc.DesignIntent.Clone(), Design: t.partDoc.DesignState()}
		s.mu.Unlock()
		return out, nil
	}
	cp, err := t.partDoc.Checkpoint()
	if err != nil {
		return fail(err)
	}
	before := t.frameWithPart(cp, "编辑设计意图")
	var doc *cad.Document
	var build *cad.BuildResult
	if hasFormula {
		previous := t.partBuild
		err = s.runPartJobLocked(context.Background(), t, nil, func(ctx context.Context, activate partActivator) error {
			var trialErr error
			doc, build, trialErr = cp.ApplyDesign(cad.DesignChange{Action: "set", Variables: patch.Variables, Parameters: patch.Parameters})
			if trialErr != nil {
				return trialErr
			}
			return activate(ctx, doc, build, previous)
		})
	} else {
		doc, err = cp.Restore()
	}
	if err != nil {
		return fail(err)
	}
	doc.DesignIntent = nextIntent
	t.pushFrame(before)
	t.partDoc = doc
	if hasFormula {
		t.partBuild = build
		t.bodyRev++
		t.sketchRev++
	}
	t.syncDirty()
	t.rev++
	if changed {
		t.last = "已保存设计意图"
	} else {
		t.last = "已更新参数关系"
	}
	out := DesignIntentResult{
		DocID: t.id, Changed: changed, ParametersChanged: hasFormula,
		Intent: doc.DesignIntent.Clone(), Design: doc.DesignState(),
	}
	if hasFormula {
		s.propagatePartUpdateLocked(t.id, t.path)
	}
	snap := s.unlockAndNotify(false)
	out.Revision = snap.Revision
	return out, nil
}

func designStateSummary(state cad.DesignState) map[string]any {
	return map[string]any{
		"activeId": state.ActiveID, "configurations": state.Configurations,
		"parameters": state.Parameters, "variables": state.Variables,
	}
}
