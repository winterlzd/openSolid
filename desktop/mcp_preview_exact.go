package main

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/exchange"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

// Compare covers the whole part. Exact may select bodies from the trial
// result. Both queries use world coordinates.
func validateExactPreviewKeys(raw json.RawMessage, what string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return mcp.InvalidParamsError("inspect requires an object")
	}
	if v, ok := fields["params"]; ok {
		var inner map[string]json.RawMessage
		if json.Unmarshal(v, &inner) != nil || inner == nil {
			return mcp.InvalidParamsError("inspect.params must be an object")
		}
		for k, v := range inner {
			if _, duplicate := fields[k]; duplicate {
				return mcp.InvalidParamsError("duplicate inspect field %s", k)
			}
			fields[k] = v
		}
		delete(fields, "params")
	}
	for k, v := range fields {
		switch {
		case k == "what":
		case what == "exact" && (k == "density" || k == "bodyIndex" || k == "bodyIndices"):
		case what == "compare" && (k == "referenceDocId" || k == "referenceRevision"):
			var id string
			if string(v) == "null" || k == "referenceDocId" && (json.Unmarshal(v, &id) != nil || strings.TrimSpace(id) == "") {
				return mcp.InvalidParamsError("omit the reference for a comparison against the current part")
			}
		default:
			return mcp.InvalidParamsError("inspect.%s is not supported for %s dryRun", k, what)
		}
	}
	return nil
}

// Both the active document and an optional reference are sampled under
// the same lock. No live document is installed in the trial workspace.
// Only immutable plan data is used during the potentially slow OCCT call.
type previewComparison struct {
	live      *Solid
	active    *docTab
	reference comparedPart
}

func (a *mcpAdapter) previewComparisonLocked(src *docTab, args mcpInspectArgs) (*previewComparison, *mcp.ToolResult) {
	ref := src
	if args.ReferenceDocID != "" {
		ref = a.svc.ws.findTab(strings.TrimSpace(args.ReferenceDocID))
	}
	if ref == nil {
		return nil, mcp.ErrorResult("referenceDocId must name an open part")
	}
	if args.ReferenceRevision != nil && ref.rev != *args.ReferenceRevision {
		return nil, referenceConflict(ref.id)
	}
	p, err := capturePart(ref)
	if err != nil {
		return nil, mcp.ErrorResult("Reference: " + err.Error())
	}
	return &previewComparison{live: a.svc, active: src, reference: p}, nil
}

func referenceConflict(id string) *mcp.ToolResult {
	return mcp.JSONErrorResult("revision_conflict", "Reference document changed, closed or is being edited. Check workspace status and repeat the trial.", map[string]any{"referenceDocId": id})
}

func (g mcpRevisionGuard) checkReferenceLocked(ws *WorkspaceManager) *mcp.ToolResult {
	r := ws.findTab(g.DocID)
	if r == nil || r.kind != DocKindPart || g.IfRevision == nil || r.rev != *g.IfRevision || r.editID != "" || r.edit3DID != "" || r.dragSession != nil {
		return referenceConflict(g.DocID)
	}
	return nil
}

func (p *previewComparison) publish(guard mcpRevisionGuard, diff exchange.PartDifference, reply map[string]any) *mcp.ToolResult {
	p.live.mu.Lock()
	defer p.live.mu.Unlock()
	ws := p.live.ws
	if failure := guard.conflictLocked(ws.activeTab()); failure != nil {
		return failure
	}
	if ws.activeTab() != p.active || ws.findTab(p.reference.tab.id) != p.reference.tab {
		return referenceConflict(p.reference.tab.id)
	}
	g := mcpRevisionGuard{DocID: p.reference.tab.id, IfRevision: &p.reference.revision}
	if failure := g.checkReferenceLocked(ws); failure != nil {
		return failure
	}
	if !diff.VolumeConsistent {
		delete(reply, "commitGuard")
		reply["next"] = "OCCT volume balance failed. Inspect both solids and differences before applying changes."
	} else if _, ok := reply["commitGuard"]; ok && p.reference.tab != p.active {
		reply["commitGuard"] = map[string]any{"docId": guard.DocID, "ifRevision": guard.IfRevision, "referenceGuard": g}
	}
	reply["inspection"] = map[string]any{"referenceDocId": g.DocID, "referenceRevision": p.reference.revision, "comparison": diff}
	return nil
}

// Only called on the isolated trial after its lock has been released.
func (a *mcpAdapter) inspectExactPreview(ctx context.Context, t *docTab, guard mcpRevisionGuard, v *previewInspection, reply map[string]any) *mcp.ToolResult {
	if err := ctx.Err(); err != nil {
		return mcp.ErrorResult(err.Error())
	}
	candidate, err := capturePart(t)
	if err != nil {
		return mcp.ErrorResult(err.Error())
	}
	if v.args.What == "exact" {
		if v.args.BodyIndices != nil {
			candidate.plan, err = t.partBuild.SelectExactBodies(candidate.plan, v.args.BodyIndices)
			if err != nil {
				return mcp.ErrorResult(err.Error())
			}
		}
		report, err := exchange.InspectPart(candidate.plan, v.args.Density)
		report.BodyIndices = v.args.BodyIndices
		if err != nil {
			return mcp.ErrorResult(err.Error())
		}
		if err := ctx.Err(); err != nil {
			return mcp.ErrorResult(err.Error())
		}
		reply["inspection"] = compactExact(report)
		return nil
	}
	diff, err := exchange.CompareParts(candidate.plan, v.comparison.reference.plan)
	if err != nil {
		return mcp.ErrorResult(err.Error())
	}
	if err := ctx.Err(); err != nil {
		return mcp.ErrorResult(err.Error())
	}
	return v.comparison.publish(guard, diff, reply)
}
