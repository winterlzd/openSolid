package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

// The worker can take seconds. Capture both immutable plans in one
// transaction, then check both revisions again before publishing a result.
type comparedPart struct {
	tab      *docTab
	revision int
	plan     *cad.ExactPlan
}

func capturePart(t *docTab) (comparedPart, error) {
	if t == nil || t.kind != DocKindPart || t.partDoc == nil || t.partBuild == nil {
		return comparedPart{}, fmt.Errorf("比较需要两个已打开的零件")
	}
	if t.editID != "" || t.edit3DID != "" || t.dragSession != nil {
		return comparedPart{}, fmt.Errorf("请先结束两个零件中的草图编辑和拖动")
	}
	if ready, _ := t.partDoc.ExactReadiness(t.partBuild); ready.MeshOnlyCount > 0 {
		return comparedPart{}, fmt.Errorf("%s", ready.Warning)
	}
	plan, err := t.partDoc.ExactHistory(t.partBuild)
	if err != nil {
		return comparedPart{}, err
	}
	return comparedPart{t, t.rev, t.partBuild.ExportPlan(plan)}, nil
}

func (a *mcpAdapter) comparePlans(args mcpInspectArgs) (pair [2]comparedPart, failure *mcp.ToolResult) {
	id := strings.TrimSpace(args.ReferenceDocID)
	if id == "" {
		return pair, mcp.ErrorResult("Supply params.referenceDocId from workspace status. The active part is the candidate.")
	}
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	current := a.svc.ws.activeTab()
	if conflict := args.conflictLocked(current); conflict != nil {
		return pair, conflict
	}
	other := a.svc.ws.findTab(id)
	if other == nil || other == current {
		return pair, mcp.ErrorResult("referenceDocId must be a different open part. Check workspace status.")
	}
	if args.ReferenceRevision != nil && other.rev != *args.ReferenceRevision {
		return pair, mcp.JSONErrorResult("revision_conflict", "Reference part changed. Check workspace status.", map[string]any{"docId": other.id, "actualRevision": other.rev})
	}
	for i, t := range []*docTab{current, other} {
		p, err := capturePart(t)
		if err != nil {
			return pair, mcp.ErrorResult(t.id + ": " + err.Error())
		}
		pair[i] = p
	}
	return pair, nil
}

func (a *mcpAdapter) comparisonResult(pair [2]comparedPart, report exchange.PartDifference) *mcp.ToolResult {
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	for i, p := range pair {
		if (i == 0 && a.svc.ws.activeTab() != p.tab) || a.svc.ws.findTab(p.tab.id) != p.tab || p.tab.rev != p.revision ||
			p.tab.editID != "" || p.tab.edit3DID != "" || p.tab.dragSession != nil {
			return mcp.JSONErrorResult("revision_conflict", "A compared part changed or closed. Read workspace status and compare again.", map[string]any{"docId": p.tab.id})
		}
	}
	return mcp.JSONResult(map[string]any{
		"docId": pair[0].tab.id, "revision": pair[0].revision,
		"referenceDocId": pair[1].tab.id, "referenceRevision": pair[1].revision, "comparison": report,
	})
}

func (a *mcpAdapter) inspectComparison(args mcpInspectArgs) *mcp.ToolResult {
	if args.UndoSteps > 0 {
		if args.hasComparisonReference() {
			return mcp.ErrorResult("use either params.undoSteps or params.referenceDocId, not both")
		}
		if args.UndoSteps > 100 {
			return mcp.ErrorResult("params.undoSteps must be between 1 and 100")
		}
		return a.inspectUndoComparison(args)
	}
	pair, failure := a.comparePlans(args)
	if failure != nil {
		return failure
	}
	report, err := exchange.CompareParts(pair[0].plan, pair[1].plan)
	if err != nil {
		return mcp.ErrorResult(err.Error())
	}
	return a.comparisonResult(pair, report)
}

// inspectUndoComparison compares the committed part with the exact state
// stored before a previous change. Historical undo frames are immutable
// checkpoints, so restoring one for measurement never edits the undo stack.
func (a *mcpAdapter) inspectUndoComparison(args mcpInspectArgs) *mcp.ToolResult {
	a.svc.mu.Lock()
	t := a.svc.ws.activeTab()
	if conflict := args.conflictLocked(t); conflict != nil {
		a.svc.mu.Unlock()
		return conflict
	}
	if t == nil || t.kind != DocKindPart || len(t.undo) < args.UndoSteps {
		n := 0
		if t != nil {
			n = len(t.undo)
		}
		a.svc.mu.Unlock()
		return mcp.ErrorResult(fmt.Sprintf("compare undoSteps=%d is unavailable: this part currently has %d prior change(s)", args.UndoSteps, n))
	}
	frame := t.undo[len(t.undo)-args.UndoSteps]
	label := frame.label
	if frame.part == nil {
		a.svc.mu.Unlock()
		return mcp.ErrorResult("the requested previous revision has no part checkpoint")
	}
	checkpoint := frame.part
	candidate, err := capturePart(t)
	if err != nil {
		a.svc.mu.Unlock()
		return mcp.ErrorResult(err.Error())
	}
	a.svc.mu.Unlock()
	doc, build, err := checkpoint.RestoreAndRebuild(context.Background(), nil, nil)
	if err != nil {
		return mcp.ErrorResult("previous revision: " + err.Error())
	}
	if err := exchange.ResolveScaleCenters(context.Background(), doc, build); err != nil {
		return mcp.ErrorResult("previous revision: " + err.Error())
	}
	if ready, _ := doc.ExactReadiness(build); ready.MeshOnlyCount > 0 {
		return mcp.ErrorResult("previous revision: " + ready.Warning)
	}
	plan, err := doc.ExactHistory(build)
	if err != nil {
		return mcp.ErrorResult("previous revision: " + err.Error())
	}
	reference := build.ExportPlan(plan)
	report, err := exchange.CompareParts(candidate.plan, reference)
	if err != nil {
		return mcp.ErrorResult(err.Error())
	}
	a.svc.mu.Lock()
	if a.svc.ws.activeTab() != candidate.tab || a.svc.ws.findTab(candidate.tab.id) != candidate.tab ||
		candidate.tab.rev != candidate.revision || candidate.tab.editID != "" || candidate.tab.edit3DID != "" || candidate.tab.dragSession != nil {
		a.svc.mu.Unlock()
		return mcp.JSONErrorResult("revision_conflict", "The part changed while its previous revision was compared. Read the summary and compare again.", map[string]any{"docId": candidate.tab.id})
	}
	a.svc.mu.Unlock()
	return mcp.JSONResult(map[string]any{
		"docId": candidate.tab.id, "revision": candidate.revision,
		"reference":     map[string]any{"undoSteps": args.UndoSteps, "label": label},
		"comparison":    report,
		"volumeDelta":   round4(report.Candidate.Volume - report.Reference.Volume),
		"missingVolume": round4(report.Missing.Volume),
		"extraVolume":   round4(report.Extra.Volume),
		"changed":       !report.Match,
	})
}
