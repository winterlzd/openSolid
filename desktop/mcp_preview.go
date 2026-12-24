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
func (a *mcpAdapter) previewWorkspace(args mcpBuildPartArgs, view *previewInspection) (*mcpAdapter, mcpRevisionGuard, *mcp.ToolResult) {
	a.svc.mu.Lock()
	src := a.svc.ws.activeTab()
	if failure := args.conflictLocked(src); failure != nil {
		a.svc.mu.Unlock()
		return nil, mcpRevisionGuard{}, failure
	}
	revision := src.rev
	guard := mcpRevisionGuard{DocID: src.id, IfRevision: &revision}
	if view != nil && view.args.What == "compare" {
		comparison, failure := a.previewComparisonLocked(src, view.args)
		if failure != nil {
			a.svc.mu.Unlock()
			return nil, guard, failure
		}
		view.comparison = comparison
	}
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
	state, err := src.partDoc.Checkpoint()
	a.svc.mu.Unlock()
	if err != nil {
		return nil, guard, mcp.ErrorResult(err.Error())
	}
	doc, build, err := state.RestoreAndRebuild(context.Background(), nil, nil)
	if err != nil {
		return nil, guard, mcp.ErrorResult(err.Error())
	}
	tab := &docTab{id: "preview", kind: DocKindPart, rev: revision, partDoc: doc, editID: editID, edit3DID: edit3DID, hiddenIDs: map[string]bool{}}
	tab.partBuild = build
	// Use the original verified volume as the baseline, without sharing a geometry cache.
	tab.partBuild.Kernel = originalKernel
	if sk := doc.Sketch(editID); sk != nil {
		tab.solve = cad.Solve(sk, cad.SolveOptions{})
	}
	ws.tabs = []*docTab{tab}
	ws.activeID = tab.id
	return trial, guard, nil
}

type previewInspection struct {
	args       mcpInspectArgs
	query      cad.ProjectionQuery
	comparison *previewComparison
}

func decodePreviewInspection(raw json.RawMessage) (*previewInspection, error) {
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
	args.What = strings.ToLower(strings.TrimSpace(args.What))
	if args.What != "compare" && args.hasComparisonReference() {
		return nil, mcp.InvalidParamsError("referenceDocId and referenceRevision require inspect.what=compare")
	}
	if args.UndoSteps != 0 {
		return nil, mcp.InvalidParamsError("undoSteps compares a committed revision; run inspect.what=compare after build_part commits")
	}
	if args.Direction != nil {
		return nil, mcp.InvalidParamsError("use normal for a projection or section, direction is only for inspect what=ray")
	}
	if args.hasSurfaceProbe() && args.What != "surfaces" {
		return nil, mcp.InvalidParamsError("uv, patch, pole, throughPoint and boundary are for what=surfaces")
	}
	if args.What == "exact" {
		args.BodyIndices, err = exactBodySelection(flattenMCPParams(raw), args.BodyIndex, args.BodyIndices)
		if err != nil {
			return nil, err
		}
	} else if args.BodyIndices != nil {
		return nil, mcp.InvalidParamsError("bodyIndices requires inspect.what=exact")
	}
	section := false
	switch args.What {
	case "", "views", "three_views", "projection", "projections":
	case "validate_part":
		if err := validatePartFields(flattenMCPParams(raw)); err != nil {
			return nil, err
		}
		return &previewInspection{args: args}, nil
	case "materials":
		if args.Limit < 0 {
			return nil, mcp.InvalidParamsError("negative material limit")
		}
		return &previewInspection{args: args}, nil
	case "exact", "compare":
		if err := validateExactPreviewKeys(raw, args.What); err != nil {
			return nil, err
		}
		return &previewInspection{args: args}, nil
	case "surfaces":
		if args.ID != "" && !strings.HasPrefix(args.ID, "$op") || args.Limit < 0 {
			return nil, mcp.InvalidParamsError("dryRun surfaces accepts a nonnegative limit and optional id=$opN")
		}
		return &previewInspection{args: args}, nil
	case "holes":
		if _, _, err := holePaging(args); err != nil {
			return nil, mcp.InvalidParamsError("%s", err)
		}
		return &previewInspection{args: args}, nil
	case "section_view", "section_projection", "section":
		section = true
	default:
		return nil, mcp.InvalidParamsError("dryRun inspect.what must be views, section_view, holes, surfaces, materials, validate_part, exact or compare")
	}
	q, err := projectionQuery(args, section)
	if err != nil {
		return nil, mcp.InvalidParamsError("%s", err)
	}
	return &previewInspection{args: args, query: q}, nil
}

// Just like handleBuildPart, this function releases the adapter lock. It runs
// only in an isolated workspace. IDs from the trial are intentionally omitted.
func (a *mcpAdapter) finishDryRun(ctx context.Context, guard mcpRevisionGuard, view *previewInspection, executed int, warnings []string, failures []map[string]any, beforeVolume float64) *mcp.ToolResult {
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
	if view != nil && view.args.What == "materials" {
		reply["inspection"] = materialReport(t, view.args, true)
		view = nil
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
	if view != nil && (view.args.What == "exact" || view.args.What == "compare") {
		if len(failures) > 0 {
			reply["inspectionSkipped"] = true
		} else if failure := a.inspectExactPreview(ctx, t, guard, view, reply); failure != nil {
			return failure
		}
	} else if view != nil && view.args.What == "validate_part" {
		if len(failures) > 0 {
			reply["inspectionSkipped"] = true
		} else {
			result, failure := a.partValidationReport(ctx, view.args)
			if failure != nil {
				return failure
			}
			delete(result, "docId")
			delete(result, "revision")
			for _, row := range result["checks"].([]map[string]any) {
				delete(row, "featureId")
			}
			reply["inspection"] = result
			if result["ok"] != true {
				reply["ok"] = false
				delete(reply, "commitGuard")
				reply["next"] = "Review inspection.issues and correct the model or acceptance criteria before retrying dryRun."
			}
		}
	} else if view != nil && view.args.What == "holes" {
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
