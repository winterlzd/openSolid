package main

import (
	"context"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/exchange"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

func (a *mcpAdapter) openSolidWorksAssembly(ctx context.Context, args mcpWorkspaceArgs) (*mcp.ToolResult, error) {
	if args.SkipInference && (!args.UseCachedMeshes || args.ReportOnly) {
		return nil, mcp.InvalidParamsError("skipInference requires useCachedMeshes on import")
	}
	if args.RecoverMates && (args.AllowPartial || args.ReportOnly || args.UseCachedMeshes) {
		return nil, mcp.InvalidParamsError("recoverMates requires a full assembly import")
	}
	if args.DocKind != "" && !strings.EqualFold(args.DocKind, "assembly") || args.SketchMode != "" {
		return nil, mcp.InvalidParamsError("SLDASM opens as an assembly without sketchMode")
	}
	if args.Offset < 0 || args.Limit < 0 || args.Limit > 64 || !args.ReportOnly && (args.Offset != 0 || args.Limit != 0 || args.OnlyIssues) {
		return nil, mcp.InvalidParamsError("pagination needs reportOnly, offset >= 0 and limit <= 64")
	}
	if args.OnlyRenamed && (!args.ReportOnly || len(args.SearchRoots) == 0 || args.OnlyIssues) {
		return nil, mcp.InvalidParamsError("onlyRenamed requires reportOnly and searchRoots without onlyIssues")
	}
	state, report, err := a.svc.openSolidWorksAssembly(ctx, args.Path, args.SolidWorksAssemblyOptions)
	if err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	missingFiles := missingSWFileNames(report.Instances)
	items := swReportRows(report.Instances, args)
	report.Instances = nil
	if args.ReportOnly {
		limit := args.Limit
		if limit == 0 {
			limit = 24
		}
		start := min(args.Offset, len(items))
		end := min(start+limit, len(items))
		report.Instances = items[start:end]
		return mcp.JSONResult(struct {
			*exchange.SolidWorksAssemblyReport
			MissingFileNames int  `json:"missingFileNames,omitempty"`
			Offset           int  `json:"offset"`
			Matching         int  `json:"matching"`
			More             bool `json:"more"`
		}{report, missingFiles, start, len(items), end < len(items)}), nil
	}
	report.Instances = items[:min(12, len(items))]
	report.Configurations = nil
	recovered := len(report.RecoveredMates)
	report.RecoveredMates = report.RecoveredMates[:min(12, recovered)]
	return mcp.JSONResult(struct {
		mcpMutationSummary
		Recovered int                                `json:"recoveredMateCount,omitempty"`
		RootCount int                                `json:"rootCount"`
		Fixed     bool                               `json:"fixed"`
		Import    *exchange.SolidWorksAssemblyReport `json:"import"`
	}{mcpMutationSummary{DocID: state.DocID, DocType: state.DocType, Title: state.Title, Units: state.Units, Revision: state.Revision, BodyCount: report.Loaded + report.RecoveredInstances(), Volume: round4(state.Volume), Message: state.Message, ImportCacheHit: state.ImportCacheHit}, recovered, len(state.Assembly.Components), true, report}), nil
}

func (a *mcpAdapter) openSolidWorksDrawing(args mcpWorkspaceArgs) (*mcp.ToolResult, error) {
	if args.DocKind != "" && !strings.EqualFold(args.DocKind, "drawing") || args.ConfigurationID != "" || args.Configuration != "" || args.AllowPartial || args.UseCachedMeshes || args.SkipInference || args.RecoverMates || len(args.SearchRoots) > 0 || args.OnlyIssues || args.OnlyRenamed || args.SketchMode != "" {
		return nil, mcp.InvalidParamsError("SLDDRW opens as a drawing with static previews or vectors")
	}
	if args.Offset < 0 || args.Limit < 0 || args.Limit > 64 || !args.ReportOnly && (args.Offset != 0 || args.Limit != 0) {
		return nil, mcp.InvalidParamsError("pagination needs reportOnly, offset >= 0 and limit <= 64")
	}
	state, r, err := a.svc.openSolidWorksDrawing(args.Path, args.ReportOnly)
	if err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	if args.ReportOnly {
		count := len(r.Sheets)
		limit := args.Limit
		if limit == 0 {
			limit = 12
		}
		start := min(args.Offset, count)
		end := min(start+limit, count)
		r.Sheets = r.Sheets[start:end]
		// Source tables can have thousands of views. Bound tool output just
		// as for native drawing inspection, independently of PNG size.
		total := len(r.Models)
		r.Models = r.Models[:min(total, 64)]
		trimmed := 0
		for i := range r.Sheets {
			sh := &r.Sheets[i]
			if len(sh.Views) > 32 {
				trimmed += len(sh.Views) - 32
				sh.Views = sh.Views[:32]
			}
		}
		return mcp.JSONResult(struct {
			*exchange.SolidWorksDrawingReport
			SheetCount int  `json:"sheetCount"`
			ModelCount int  `json:"modelCount"`
			Omitted    int  `json:"omittedViews,omitempty"`
			Offset     int  `json:"offset"`
			More       bool `json:"more"`
		}{r, count, total, trimmed, start, end < count}), nil
	}
	return mcp.JSONResult(map[string]any{"docId": state.DocID, "docType": state.DocType, "revision": state.Revision, "title": state.Title, "format": r.Format, "cachedSheets": r.Available, "vectorSheets": r.VectorSheets, "formatSheets": r.FormatSheets, "sheetCount": len(r.Sheets), "modelCount": len(r.Models), "associative": false, "message": state.Message}), nil
}
