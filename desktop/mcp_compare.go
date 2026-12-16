package main

import (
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
