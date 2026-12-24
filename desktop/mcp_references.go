package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

type mcpRepairReferencesArgs struct {
	Action       string            `json:"action,omitempty"`
	Owner        string            `json:"owner,omitempty"`
	FeatureID    string            `json:"featureId,omitempty"`
	Source       string            `json:"source,omitempty"`
	Replacements map[string]string `json:"replacements,omitempty"`
	Preview      *bool             `json:"preview,omitempty"`
	DocID        string            `json:"docId,omitempty"`
	IfRevision   *int              `json:"ifRevision,omitempty"`
	Revision     int               `json:"revision,omitempty"`
	Limit        int               `json:"limit,omitempty"`
	Params       json.RawMessage   `json:"params,omitempty"`
}

// handleRepairReferences is the guarded AI-facing repair workflow. Without
// replacements it lists failed bindings (or compatible historical targets).
// Supplying replacements previews by default; nothing changes until preview:false.
func (a *mcpAdapter) handleRepairReferences(raw json.RawMessage) (*mcp.ToolResult, error) {
	args, report, err := mcp.DecodeArgsWithReport[mcpRepairReferencesArgs](raw, mcp.DecodeOptions{IgnoreKeys: []string{"params"}})
	if err != nil {
		return nil, err
	}
	if len(report.UnknownFields) > 0 {
		return nil, mcp.InvalidParamsError("unknown repair_references field(s): %s", strings.Join(report.UnknownFields, ", "))
	}
	owner := strings.TrimSpace(args.Owner)
	if owner == "" {
		owner = strings.TrimSpace(args.FeatureID)
	}
	if strings.TrimSpace(args.Owner) != "" && strings.TrimSpace(args.FeatureID) != "" && strings.TrimSpace(args.Owner) != strings.TrimSpace(args.FeatureID) {
		return nil, mcp.InvalidParamsError("owner and featureId refer to different nodes; supply only one")
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 16
	}
	if limit > 64 {
		limit = 64
	}
	if len(args.Replacements) == 0 {
		if args.Preview != nil && !*args.Preview {
			return nil, mcp.InvalidParamsError("replacements are required to preview or commit a repair")
		}
		list, err := a.svc.RepairOptions(owner, strings.TrimSpace(args.Source))
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		if args.DocID != "" && args.DocID != list.DocID || args.IfRevision != nil && *args.IfRevision != list.Revision {
			return mcp.JSONErrorResult("revision_conflict", "Active part or revision changed. Re-read failed references.", map[string]any{"docId": list.DocID, "actualRevision": list.Revision}), nil
		}
		if args.Source != "" {
			if owner == "" {
				return nil, mcp.InvalidParamsError("owner is required when querying compatible targets with source")
			}
			total := len(list.Targets)
			end := min(total, limit)
			return mcp.JSONResult(map[string]any{
				"docId": list.DocID, "revision": list.Revision, "owner": owner, "source": args.Source,
				"total": total, "truncated": end < total, "targets": list.Targets[:end],
				"next": "Choose an explicit compatible target. Use action=repair_references with params:{docId,ifRevision,replacements,preview:true} first; set preview:false to commit.",
			}), nil
		}
		pending := make([]any, 0)
		totalPending := 0
		for _, binding := range list.Bindings {
			if binding.Problem == "" {
				continue
			}
			totalPending++
			if len(pending) < limit {
				pending = append(pending, binding)
			}
		}
		out := map[string]any{
			"docId": list.DocID, "revision": list.Revision, "owner": owner,
			"bindingCount": len(list.Bindings), "pendingCount": totalPending,
			"truncated": totalPending > len(pending), "bindings": pending,
		}
		if totalPending > 0 {
			out["next"] = "For each failed binding read params.source=<from> to list compatible targets. Preview explicit replacements with docId and ifRevision before committing; do not guess split or merged targets."
		} else {
			out["next"] = "No failed topology bindings were found."
		}
		return mcp.JSONResult(out), nil
	}

	if owner == "" {
		return nil, mcp.InvalidParamsError("owner or featureId is required with replacements")
	}
	if strings.TrimSpace(args.Source) != "" {
		return nil, mcp.InvalidParamsError("source is only for listing compatible targets")
	}
	if args.DocID == "" {
		return nil, mcp.InvalidParamsError("docId from the reference inspection is required with replacements")
	}
	rev := 0
	if args.IfRevision != nil {
		rev = *args.IfRevision
		if args.Revision > 0 && args.Revision != rev {
			return nil, mcp.InvalidParamsError("ifRevision and revision disagree")
		}
	} else {
		rev = args.Revision
	}
	if rev <= 0 {
		return nil, mcp.InvalidParamsError("ifRevision (or revision) from the reference inspection is required with replacements")
	}
	for from, to := range args.Replacements {
		if strings.TrimSpace(from) == "" || strings.TrimSpace(to) == "" || strings.TrimSpace(from) != from || strings.TrimSpace(to) != to {
			return nil, mcp.InvalidParamsError("replacements must map non-empty topology IDs without surrounding whitespace")
		}
	}
	preview := true
	if args.Preview != nil {
		preview = *args.Preview
	}
	reportOut, err := a.svc.RepairReference(RepairRequest{
		DocID: args.DocID, Revision: rev, Owner: owner,
		Replacements: args.Replacements, Preview: preview,
	})
	if err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	out := map[string]any{
		"docId": reportOut.DocID, "revision": reportOut.Revision, "owner": owner,
		"preview": reportOut.Preview, "committed": !reportOut.Preview,
		"volume": round4(reportOut.Volume), "kernel": reportOut.Kernel,
		"dependents": reportOut.Dependents, "remaining": reportOut.Remaining,
	}
	if preview {
		out["next"] = fmt.Sprintf("Review this preview. Repeat with preview:false, docId %q and ifRevision:%d to commit the same replacements.", reportOut.DocID, reportOut.Revision)
	} else {
		out["next"] = "Re-read action=repair_references with the new revision to confirm no failed bindings remain."
	}
	return mcp.JSONResult(out), nil
}
