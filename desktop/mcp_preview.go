package main

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

// A preview shares no histories, listeners, document IDs, rebuild caches or
// linked documents with the live workspace. Only serialization holds its lock.
func (a *mcpAdapter) previewWorkspace(args mcpBuildPartArgs) (*mcpAdapter, mcpRevisionGuard, *mcp.ToolResult) {
	a.svc.mu.Lock()
	src := a.svc.ws.activeTab()
	if failure := args.conflictLocked(src); failure != nil {
		a.svc.mu.Unlock()
		return nil, mcpRevisionGuard{}, failure
	}
	revision := src.rev
	guard := mcpRevisionGuard{DocID: src.id, IfRevision: &revision}
	ws := &WorkspaceManager{gbViews: a.svc.ws.gbViews}
	trial := &mcpAdapter{svc: &Solid{ws: ws}}
	if args.NewPart {
		a.svc.mu.Unlock()
		return trial, guard, nil
	}
	if src.kind != DocKindPart || src.partDoc == nil || src.dragSession != nil {
		a.svc.mu.Unlock()
		return nil, guard, mcp.ErrorResult("Choose a part with no active drag, or use newPart:true.")
	}
	editID, edit3DID := src.editID, src.edit3DID
	originalKernel := src.partBuild.Kernel
	data, err := src.partDoc.Marshal()
	a.svc.mu.Unlock()
	if err != nil {
		return nil, guard, mcp.ErrorResult(err.Error())
	}
	doc, err := cad.UnmarshalDocument(data)
	if err != nil {
		return nil, guard, mcp.ErrorResult(err.Error())
	}
	tab := &docTab{id: "preview", kind: DocKindPart, rev: revision, partDoc: doc, editID: editID, edit3DID: edit3DID, hiddenIDs: map[string]bool{}}
	tab.partBuild = doc.RebuildFrom(nil)
	// Use the original verified volume as the baseline, without sharing a geometry cache.
	tab.partBuild.Kernel = originalKernel
	if sk := doc.Sketch(editID); sk != nil {
		tab.solve = cad.Solve(sk, cad.SolveOptions{})
	}
	ws.tabs = []*docTab{tab}
	ws.activeID = tab.id
	return trial, guard, nil
}

type previewProjection struct {
	args  mcpInspectArgs
	query cad.ProjectionQuery
}

func decodePreviewProjection(raw json.RawMessage) (*previewProjection, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	args, err := mcp.DecodeArgs[mcpInspectArgs](flattenMCPParams(raw))
	if err != nil {
		return nil, err
	}
	if args.DocID != "" || args.IfRevision != nil {
		return nil, mcp.InvalidParamsError("supply docId and ifRevision on build_part, outside inspect")
	}
	if args.ReferenceDocID != "" || args.ReferenceRevision != nil {
		return nil, mcp.InvalidParamsError("compare requires two open documents")
	}
	if args.Direction != nil {
		return nil, mcp.InvalidParamsError("use normal for a projection or section, direction is only for inspect what=ray")
	}
	if (args.UV != nil || args.Patch != nil || args.Pole != nil || args.ThroughPoint != nil) && !strings.EqualFold(strings.TrimSpace(args.What), "surfaces") {
		return nil, mcp.InvalidParamsError("uv, patch, pole and throughPoint are for what=surfaces")
	}
	section := false
	switch strings.ToLower(strings.TrimSpace(args.What)) {
	case "", "views", "three_views", "projection", "projections":
	case "surfaces":
		if args.ID != "" && !strings.HasPrefix(args.ID, "$op") || args.Limit < 0 {
			return nil, mcp.InvalidParamsError("dryRun surfaces accepts a nonnegative limit and optional id=$opN")
		}
		args.What = "surfaces"
		return &previewProjection{args: args}, nil
	case "holes":
		if _, _, err := holePaging(args); err != nil {
			return nil, mcp.InvalidParamsError("%s", err)
		}
		args.What = "holes"
		return &previewProjection{args: args}, nil
	case "section_view", "section_projection", "section":
		section = true
	default:
		return nil, mcp.InvalidParamsError("dryRun inspect.what must be views, section_view, holes or surfaces")
	}
	q, err := projectionQuery(args, section)
	if err != nil {
		return nil, mcp.InvalidParamsError("%s", err)
	}
	return &previewProjection{args, q}, nil
}

// Just like handleBuildPart, this function releases the adapter lock. It runs
// only in an isolated workspace. IDs from the trial are intentionally omitted.
func (a *mcpAdapter) finishDryRun(ctx context.Context, guard mcpRevisionGuard, view *previewProjection, executed int, warnings []string, failures []map[string]any, beforeVolume float64) *mcp.ToolResult {
	t := a.svc.ws.activeTab()
	summary := a.mutationSummaryLocked("")
	if t.partBuild != nil {
		delta := round4(t.partBuild.ReportedVolume() - beforeVolume)
		summary.DeltaVolume = &delta
	}
	summary.Warnings = append(summary.Warnings, warnings...)
	summary.DocID, summary.Revision, summary.CreatedID, summary.Message = "preview", 0, "", ""
	check := a.checkGeometryLocked(t)
	reply := map[string]any{
		"dryRun": true, "committed": false, "ok": len(failures) == 0, "executed": executed,
		"summary": summary, "check": check,
	}
	switch {
	case len(failures) > 0:
		reply["errors"] = failures
		reply["next"] = "Fix failed ops and retry dryRun. These results describe only the successful steps."
	case t.partBuild != nil && len(t.partBuild.Bodies) > 0 && check["valid"] != true:
		reply["next"] = "Check the reported geometry problems, adjust the operations and retry dryRun."
	default:
		reply["commitGuard"] = guard
		reply["next"] = "To commit, repeat the same ops with commitGuard fields at top level and omit dryRun and inspect."
	}
	if sk := t.partDoc.Sketch(t.editID); sk != nil {
		report := sk.CheckProfile()
		reply["sketch"] = map[string]any{"entities": len(sk.Entities), "solved": t.solve.Solved, "dof": t.solve.DOF,
			"extrudable": report.Extrudable, "profiles": report.ClosedProfiles, "holes": report.HoleCount, "summary": report.Summary}
	}
	if view != nil && view.args.What == "surfaces" {
		limit := min(view.args.Limit, 128)
		if limit == 0 {
			limit = 16
		}
		report := surfaceReport(t, view.args.ID, limit, true)
		if err := surfaceQuery(t, report, view.args); err != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(err.Error())
		}
		reply["inspection"] = report
		view = nil
	}
	a.svc.mu.Unlock()
	if view != nil && view.args.What == "holes" {
		result, failure := a.inspectHoles(ctx, view.args, true)
		if failure != nil {
			if len(failures) == 0 {
				return failure
			}
			reply["inspectionSkipped"] = true
		} else {
			reply["inspection"] = result
		}
	} else if view != nil {
		src, failure := a.projectionSource(ctx, view.args, view.query.Section)
		if failure != nil {
			if len(failures) > 0 {
				reply["inspectionSkipped"] = true
				return mcp.JSONResult(reply)
			}
			return failure
		}
		result, err := projectionReply(ctx, src, view.args, view.query, true)
		if err != nil {
			return mcp.ErrorResult(err.Error())
		}
		reply["inspection"] = result
	}
	return mcp.JSONResult(reply)
}
