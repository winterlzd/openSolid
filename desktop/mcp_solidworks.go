package main

import (
	"context"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/exchange"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

func (a *mcpAdapter) openSolidWorksAssembly(ctx context.Context, args mcpWorkspaceArgs) (*mcp.ToolResult, error) {
	if args.DocKind != "" && !strings.EqualFold(args.DocKind, "assembly") || args.SketchMode != "" {
		return nil, mcp.InvalidParamsError("SLDASM opens as an assembly without sketchMode")
	}
	if args.Offset < 0 || args.Limit < 0 || args.Limit > 64 || !args.ReportOnly && (args.Offset != 0 || args.Limit != 0 || args.OnlyIssues) {
		return nil, mcp.InvalidParamsError("pagination needs reportOnly, offset >= 0 and limit <= 64")
	}
	state, report, err := a.svc.openSolidWorksAssembly(ctx, args.Path, args.SolidWorksAssemblyOptions)
	if err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	items := report.Instances
	report.Instances = nil
	if !args.ReportOnly || args.OnlyIssues {
		issues := make([]*exchange.SolidWorksOccurrence, 0)
		for _, row := range items {
			if row.Issue != "" {
				issues = append(issues, row)
			}
		}
		items = issues
	}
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
			Offset   int  `json:"offset"`
			Matching int  `json:"matching"`
			More     bool `json:"more"`
		}{report, start, len(items), end < len(items)}), nil
	}
	report.Instances = items[:min(12, len(items))]
	report.Configurations = nil
	return mcp.JSONResult(struct {
		mcpMutationSummary
		RootCount int                                `json:"rootCount"`
		Fixed     bool                               `json:"fixed"`
		Import    *exchange.SolidWorksAssemblyReport `json:"import"`
	}{mcpMutationSummary{DocID: state.DocID, DocType: state.DocType, Title: state.Title, Units: state.Units, Revision: state.Revision, BodyCount: report.Loaded, Volume: round4(state.Volume), Message: state.Message}, len(state.Assembly.Components), true, report}), nil
}
