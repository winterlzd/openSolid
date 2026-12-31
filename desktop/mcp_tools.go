package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
	"github.com/winterlzd/openSolid/desktop/internal/studio"
)

// --- 1. workspace ---

type mcpWorkspaceArgs struct {
	exchange.SolidWorksAssemblyOptions
	Offset          int    `json:"offset,omitempty"`
	Limit           int    `json:"limit,omitempty"`
	OnlyIssues      bool   `json:"onlyIssues,omitempty"`
	OnlyRenamed     bool   `json:"onlyRenamed,omitempty"`
	SketchMode      string `json:"sketchMode,omitempty"`
	RequireExact    *bool  `json:"requireExact,omitempty"`
	RelativeSources *bool  `json:"relativeSources,omitempty"`
	mcpRevisionGuard
	Params     cad.DesignChange `json:"params,omitempty"`
	RecoveryID string           `json:"recoveryId,omitempty"`
	Action     string           `json:"action"`
	DocKind    string           `json:"docKind,omitempty"`
	Title      string           `json:"title,omitempty"`
	Name       string           `json:"name,omitempty"`
	Path       string           `json:"path,omitempty"`
	Units      string           `json:"units,omitempty"`
	Replace    bool             `json:"replace,omitempty"`
}

func (a *mcpAdapter) handleWorkspace(ctx context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	raw = flattenMCPParams(raw)
	var route struct {
		Action string `json:"action"`
	}
	_ = json.Unmarshal(raw, &route)
	if strings.EqualFold(strings.TrimSpace(route.Action), "design_intent") {
		return a.handleDesignIntent(raw)
	}
	args, err := mcp.DecodeArgs[mcpWorkspaceArgs](raw)
	if err != nil {
		return nil, err
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if args.RelativeSources != nil && action != "save" {
		return nil, mcp.InvalidParamsError("relativeSources requires action=save")
	}
	if action == "references" {
		if args.Path != "" || args.DocKind != "" || args.Offset < 0 || args.Limit < 0 || args.Limit > 64 || args.OnlyIssues || args.OnlyRenamed ||
			args.SketchMode != "" || args.ReportOnly && (args.Offset != 0 || args.Limit != 0) || args.AllowPartial || args.UseCachedMeshes || args.SkipInference || args.RecoverMates || args.Configuration != "" || args.ConfigurationID != "" || len(args.SearchRoots) > 0 {
			return nil, mcp.InvalidParamsError("references accepts reportOnly or offset >= 0 and limit <= 64, plus active document guards")
		}
		return a.referencePage(args), nil
	}
	if action == "open" && strings.HasSuffix(strings.ToLower(args.Path), ".slddrw") {
		return a.openSolidWorksDrawing(args)
	}
	if action == "open" && strings.HasSuffix(strings.ToLower(args.Path), ".sldasm") {
		return a.openSolidWorksAssembly(ctx, args)
	}
	if args.AllowPartial || args.UseCachedMeshes || args.SkipInference || args.RecoverMates || args.Configuration != "" || len(args.SearchRoots) > 0 || args.Offset != 0 || args.Limit != 0 || args.OnlyIssues || args.OnlyRenamed {
		return nil, mcp.InvalidParamsError("assembly import options require action=open and a .sldasm path")
	}
	if args.ReportOnly && (action != "open" || exchangeFormat(args.Path) != "sldprt" || args.SketchMode != "" || args.ConfigurationID != "" || args.DocKind != "" && args.DocKind != "part") {
		return nil, mcp.InvalidParamsError("reportOnly needs action=open and a .sldprt path without import options")
	}
	if (args.SketchMode != "" || args.ConfigurationID != "") && (action != "open" || exchangeFormat(args.Path) != "sldprt") {
		return nil, mcp.InvalidParamsError("sketchMode or configurationId requires action=open and a .sldprt path")
	}
	switch action {
	case "recent":
		items, _ := a.svc.recentDocuments()
		return mcp.JSONResult(map[string]any{"entries": items, "limit": recentLimit}), nil
	case "configure":
		if args.Params.Action == "import_csv" && args.Path != "" {
			if args.Params.CSV != "" {
				return nil, mcp.InvalidParamsError("specify CSV content or path, not both")
			}
			data, err := readDesignFile(args.Path)
			if err != nil {
				return mcp.ErrorResult(err.Error()), nil
			}
			args.Params.CSV = data
		}
		if args.IfRevision != nil && *args.IfRevision <= 0 {
			return nil, mcp.InvalidParamsError("ifRevision must be positive")
		}
		a.svc.mu.Lock()
		tab, err := a.svc.requirePartTab()
		if err != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(err.Error()), nil
		}
		if conflict := args.conflictLocked(tab); conflict != nil {
			a.svc.mu.Unlock()
			return conflict, nil
		}
		if err := resolveDesignRefs(tab.partDoc, nil, args.Params.Parameters, args.Params.Suppressed, nil); err != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(err.Error()), nil
		}
		state, err := a.svc.configureAndUnlock(ctx, args.Params, tab.id, tab.rev, args.RequireExact != nil && *args.RequireExact)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(map[string]any{"docId": state.DocID, "configurationId": state.Design.ActiveID, "revision": state.Revision, "volume": round4(state.reportedVolume())}), nil
	case "thumbnail":
		if textToolProfile(ctx) {
			return mcp.ErrorResult("Image previews require a visual session. Use workspace status or inspect views."), nil
		}
		return a.tabThumbnail(args)
	case "status":
		return mcp.JSONResult(a.compactWorkspace()), nil
	case "settings":
		return mcp.JSONResult(a.workspaceSettings(currentLanguage())), nil
	case "list_recovery":
		entries, err := a.svc.ListRecovery()
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(map[string]any{"entries": entries}), nil
	case "recover":
		if _, err := a.svc.RecoverDocument(args.RecoveryID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil
	case "new":
		kind := strings.ToLower(strings.TrimSpace(args.DocKind))
		title := strings.TrimSpace(args.Title)
		if title == "" {
			title = strings.TrimSpace(args.Name)
		}
		if (kind == "" || kind == "part") && title == "*"+cad.DefaultPartTitle {
			return nil, mcp.InvalidParamsError("omit title for an unnamed part")
		}
		if args.Replace && (kind == "" || kind == "part") {
			a.svc.New()
		} else {
			if _, err := a.svc.NewDoc(kind); err != nil {
				return mcp.ErrorResult(err.Error()), nil
			}
		}
		if title != "" {
			a.setActiveTitle(title)
		}
		return mcp.JSONResult(a.mutationSummary("")), nil
	case "open":
		if strings.TrimSpace(args.Path) == "" {
			return nil, mcp.InvalidParamsError("path is required for action=open")
		}
		if format := exchangeFormat(args.Path); format != "" {
			switch strings.ToLower(strings.TrimSpace(args.DocKind)) {
			case "assembly":
				if format != "step" {
					return mcp.ErrorResult("Assembly import requires SLDASM or self-contained STEP. Use docKind=part for " + format), nil
				}
				opened, err := a.svc.openStepAssembly(ctx, args.Path)
				if err != nil {
					return mcp.ErrorResult(err.Error()), nil
				}
				return mcp.JSONResult(compactStepAssembly(opened)), nil
			case "", "part":
			default:
				return mcp.ErrorResult("CAD import supports docKind part or assembly (STEP only)"), nil
			}
		}
		if args.ReportOnly {
			report, err := exchange.InspectSolidWorksPart(args.Path)
			if err != nil {
				return mcp.ErrorResult(err.Error()), nil
			}
			return mcp.JSONResult(report), nil
		}
		var opened Snapshot
		if args.SketchMode != "" || args.ConfigurationID != "" {
			opened, err = a.svc.importModel(args.Path, "sldprt", args.SketchMode, args.ConfigurationID)
		} else {
			opened, err = a.svc.OpenPath(args.Path)
		}
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		if opened.Reconstruction != nil || (opened.Imported != nil && exchange.IsPartFormat(exchangeFormat(args.Path))) {
			return mcp.JSONResult(compactForeignPart(opened)), nil
		}
		if opened.Imported != nil {
			return mcp.JSONResult(a.exchangeOpenSummary(opened)), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil
	case "save":
		path := strings.TrimSpace(args.Path)
		a.svc.mu.Lock()
		t := a.svc.ws.activeTab()
		if conflict := args.conflictLocked(t); conflict != nil {
			a.svc.mu.Unlock()
			return conflict, nil
		}
		docID, rev := t.id, t.rev
		if path == "" {
			path = t.saveTarget()
		}
		a.svc.mu.Unlock()
		if path == "" {
			return nil, mcp.InvalidParamsError("path is required for action=save on unsaved document")
		}
		if err := a.svc.savePathGuarded(path, docID, &rev, args.RelativeSources); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		a.svc.mu.Lock()
		defer a.svc.mu.Unlock()
		out := map[string]any{"path": path, "docId": docID, "revision": rev + 1}
		if a.svc.ws.activeTab() == t && t.rev == rev+1 {
			out["summary"] = a.mutationSummaryLocked("")
			if t.solidWorksPath != "" {
				out["editablePath"] = t.path
				var solids, sheets bool
				if b := t.partBuild; b != nil {
					solids = len(b.Bodies) != 0
					for _, surface := range b.Surfaces {
						if surface.ConsumedBy == "" {
							sheets = true
							break
						}
					}
				}
				if t.asmDoc != nil && t.asmBuild != nil {
					readiness, _ := t.asmDoc.ExactReadiness(t.asmBuild)
					sheets = readiness.HasOpenSurface
				}
				describeSolidWorksExport(out, t.solidWorksPath, solids, sheets, t.explodeFactor, len(t.hiddenSolidOrdinals()))
			}
		}
		return mcp.JSONResult(out), nil
	case "switch":
		if strings.TrimSpace(args.DocID) == "" {
			return nil, mcp.InvalidParamsError("docId is required for action=switch")
		}
		if _, err := a.svc.SwitchTab(args.DocID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil
	case "close":
		id := strings.TrimSpace(args.DocID)
		if id == "" {
			a.svc.mu.Lock()
			id = a.svc.ws.activeTab().id
			a.svc.mu.Unlock()
		}
		if _, err := a.svc.CloseTab(id); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil
	case "set_units":
		if strings.TrimSpace(args.Units) == "" {
			return nil, mcp.InvalidParamsError("units is required for action=set_units")
		}
		if _, err := a.svc.SetUnits(args.Units); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil
	case "undo", "redo":
		redo := strings.EqualFold(strings.TrimSpace(args.Action), "redo")
		a.svc.mu.Lock()
		t := a.svc.ws.activeTab()
		if conflict := args.conflictLocked(t); conflict != nil {
			a.svc.mu.Unlock()
			return conflict, nil
		}
		if args.IfRevision != nil && (!redo && len(t.undo) == 0 || redo && len(t.redo) == 0) {
			a.svc.mu.Unlock()
			return mcp.ErrorResult("no undoable change for this revision"), nil
		}
		changed, err := a.svc.moveHistoryLocked(ctx, redo, nil)
		if err != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(err.Error()), nil
		}
		summary := a.mutationSummaryLocked("")
		if changed {
			summary.Revision = a.publishMutationLocked()
		} else {
			a.svc.mu.Unlock()
		}
		return mcp.JSONResult(summary), nil
	case "cancel_rebuild":
		if args.DocID == "" || args.IfRevision == nil || *args.IfRevision <= 0 {
			return nil, mcp.InvalidParamsError("cancel_rebuild requires docId and ifRevision")
		}
		return mcp.JSONResult(map[string]any{"cancelRequested": a.svc.CancelRebuild(args.DocID, *args.IfRevision)}), nil
	case "rebuild", "force_rebuild", "set_kernel":
		action := strings.ToLower(strings.TrimSpace(args.Action))
		if (action == "set_kernel") != (args.RequireExact != nil) {
			return nil, mcp.InvalidParamsError("set_kernel requires requireExact:true or false")
		}
		rev := 0
		if args.IfRevision != nil {
			rev = *args.IfRevision
			if rev <= 0 {
				return nil, mcp.InvalidParamsError("expected a positive revision")
			}
		}
		state, err := a.svc.checkedRebuildContext(ctx, action == "force_rebuild", args.RequireExact, args.DocID, rev)
		if err != nil {
			return mcp.JSONErrorResult("rebuild_failed", err.Error(), map[string]any{"docId": state.DocID, "revision": state.Revision, "issues": limitedIssues(state.RebuildIssues)}), nil
		}
		summary := a.mutationSummary("")
		summary.Rebuild = state.Rebuild
		return mcp.JSONResult(summary), nil
	default:
		return nil, mcp.InvalidParamsError("unknown workspace action %q", args.Action)
	}
}

// --- 2. inspect ---

type mcpMeasureRefArg struct {
	BodyIndex   *int      `json:"bodyIndex,omitempty"`
	ComponentID string    `json:"componentId,omitempty"`
	Mode        string    `json:"mode,omitempty"`
	ID          string    `json:"id,omitempty"`
	Kind        string    `json:"kind"` // point|face|edge
	Point       []float64 `json:"point,omitempty"`
	Normal      []float64 `json:"normal,omitempty"`
	FaceTopoID  string    `json:"faceTopoId,omitempty"`
	EdgeTopoID  string    `json:"edgeTopoId,omitempty"`
	A           []float64 `json:"a,omitempty"`
	B           []float64 `json:"b,omitempty"`
	Area        float64   `json:"area,omitempty"`
	Radius      float64   `json:"radius,omitempty"`
}

type mcpBoundaryProbe struct {
	Seam    float64  `json:"seam,omitempty"`
	Side    string   `json:"side"`
	T       *float64 `json:"t"`
	Reverse bool     `json:"reverse,omitempty"`
}

func (args mcpInspectArgs) hasSurfaceProbe() bool {
	return args.UV != nil || args.Patch != nil || args.Pole != nil || args.ThroughPoint != nil || args.Boundary != nil
}

type mcpInspectArgs struct {
	Change                         json.RawMessage           `json:"change,omitempty"`
	Stage                          json.RawMessage           `json:"stage,omitempty"`
	Minimum                        float64                   `json:"minimum,omitempty"`
	Maximum                        float64                   `json:"maximum,omitempty"`
	Samples                        int                       `json:"samples,omitempty"`
	WholeBody                      bool                      `json:"wholeBody,omitempty"`
	RequireExact                   bool                      `json:"requireExact,omitempty"`
	Stock                          *cad.WeldmentStockOptions `json:"stock,omitempty"`
	Boundary                       json.RawMessage           `json:"boundary,omitempty"`
	ThroughPoint                   []int                     `json:"throughPoint,omitempty"`
	ReferenceDocID                 string                    `json:"referenceDocId,omitempty"`
	ReferenceRevision              *int                      `json:"referenceRevision,omitempty"`
	UndoSteps                      int                       `json:"undoSteps,omitempty"`
	Checks                         *[]cad.DesignCheck        `json:"checks,omitempty"`
	MinHoleDiameter                *float64                  `json:"minHoleDiameter,omitempty"`
	MaxBlindHoleDepthDiameterRatio *float64                  `json:"maxBlindHoleDepthDiameterRatio,omitempty"`
	RequiredDraftAngleDeg          *float64                  `json:"requiredDraftAngleDeg,omitempty"`
	PullDirection                  []float64                 `json:"pullDirection,omitempty"`
	RequireThroughHoles            bool                      `json:"requireThroughHoles,omitempty"`
	AllowMultipleBodies            *bool                     `json:"allowMultipleBodies,omitempty"`
	Params                         json.RawMessage           `json:"params,omitempty"`
	UV                             []float64                 `json:"uv,omitempty"`
	Patch                          *int                      `json:"patch,omitempty"`
	Pole                           []int                     `json:"pole,omitempty"`
	FaceTopoID                     string                    `json:"faceTopoId,omitempty"`
	mcpRevisionGuard
	Direction   []float64          `json:"direction,omitempty"`
	Offset      *float64           `json:"offset,omitempty"`
	At          []float64          `json:"at,omitempty"`
	Probes      [][]float64        `json:"probes,omitempty"`
	Layers      *int               `json:"layers,omitempty"`
	Start       *int               `json:"start,omitempty"`
	MapWidth    *int               `json:"mapWidth,omitempty"`
	FrameID     string             `json:"frameId,omitempty"`
	ID          string             `json:"id,omitempty"`
	Kind        string             `json:"kind,omitempty"`
	SketchID    string             `json:"sketchId,omitempty"`
	What        string             `json:"what"`
	View        string             `json:"view,omitempty"`
	Width       int                `json:"width,omitempty"`
	Height      int                `json:"height,omitempty"`
	Format      string             `json:"format,omitempty"`
	Quality     int                `json:"quality,omitempty"`
	KeepCamera  bool               `json:"keepCamera,omitempty"`
	Source      string             `json:"source,omitempty"`
	IncludeMeta *bool              `json:"includeMeta,omitempty"`
	BodyIndex   *int               `json:"bodyIndex,omitempty"`
	BodyIndices mcpBodyIndices     `json:"bodyIndices,omitempty"`
	PlanarOnly  bool               `json:"planarOnly,omitempty"`
	Normal      []float64          `json:"normal,omitempty"`
	Origin      []float64          `json:"origin,omitempty"`
	FeatureID   string             `json:"featureId,omitempty"`
	Density     float64            `json:"density,omitempty"`
	Angle       float64            `json:"angle,omitempty"` // port-part-adv: draft_analysis required angle
	Refs        []mcpMeasureRefArg `json:"refs,omitempty"`
	Standard    string             `json:"standard,omitempty"`
	ProfileType string             `json:"profileType,omitempty"`
	Category    string             `json:"category,omitempty"`
	Size        string             `json:"size,omitempty"`
	Limit       int                `json:"limit,omitempty"`
}

func (a *mcpAdapter) setActiveTitle(title string) {
	a.svc.mu.Lock()
	t := a.svc.ws.activeTab()
	if t == nil {
		a.svc.mu.Unlock()
		return
	}
	switch t.kind {
	case DocKindPart:
		if t.partDoc != nil {
			t.partDoc.Title = title
		}
	case DocKindAssembly:
		if t.asmDoc != nil {
			t.asmDoc.Title = title
		}
	case DocKindDrawing:
		if t.drwDoc != nil {
			t.drwDoc.Title = title
		}
	}
	t.rev++
	a.svc.unlockAndNotify(true)
}

func (args mcpInspectArgs) hasComparisonReference() bool {
	return args.ReferenceDocID != "" || args.ReferenceRevision != nil
}

func (a *mcpAdapter) handleInspect(ctx context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	flat := flattenMCPParams(raw)
	args, err := mcp.DecodeArgs[mcpInspectArgs](flat)
	if err != nil {
		return nil, err
	}
	// Inspect reads the active document only. Treat docId/ifRevision as guards so a
	// stale ID never silently returns data from a different open tab.
	what := strings.ToLower(strings.TrimSpace(args.What))
	switch what {
	case "check_manufacturability":
		what = "manufacturability"
	case "compare_revision":
		what = "compare"
	}
	args.What = what
	if len(args.Change) > 0 && (what != "design" || !strings.EqualFold(strings.TrimSpace(args.Kind), "preview")) {
		return mcp.ErrorResult("change requires what=design and kind=preview"), nil
	}
	if len(args.Stage) > 0 && what != "flat" {
		return nil, mcp.InvalidParamsError("params.stage is only for inspect what=flat")
	}
	if args.DocID != "" || args.IfRevision != nil {
		a.svc.mu.Lock()
		active := a.svc.ws.activeTab()
		conflict := args.conflictLocked(active)
		a.svc.mu.Unlock()
		if conflict != nil {
			return conflict, nil
		}
	}
	if what == "validate_part" {
		if err := validatePartFields(flat); err != nil {
			return nil, err
		}
		out, failure := a.partValidationReport(ctx, args)
		if failure != nil {
			return failure, nil
		}
		return mcp.JSONResult(out), nil
	}
	if what == "manufacturability" {
		_, report, derr := mcp.DecodeArgsWithReport[mcpInspectArgs](flat, mcp.DecodeOptions{IgnoreKeys: []string{"params"}})
		if derr != nil {
			return nil, derr
		}
		if len(report.UnknownFields) > 0 {
			return nil, mcp.InvalidParamsError("unknown manufacturability field(s): %s; supported rules are minHoleDiameter, maxBlindHoleDepthDiameterRatio, requireThroughHoles, requiredDraftAngleDeg, pullDirection, allowMultipleBodies", strings.Join(report.UnknownFields, ", "))
		}
		return a.inspectManufacturability(args), nil
	}
	if args.UndoSteps < 0 {
		return mcp.ErrorResult("undoSteps must be between 1 and 100"), nil
	}
	if args.UndoSteps != 0 && what != "compare" {
		return mcp.ErrorResult("undoSteps is only for what=compare"), nil
	}
	if args.Stock != nil && !strings.EqualFold(strings.TrimSpace(args.What), "cut_list") {
		return nil, mcp.InvalidParamsError("stock requires what=cut_list")
	}
	if args.BodyIndices != nil && !strings.EqualFold(strings.TrimSpace(args.What), "exact") {
		return nil, mcp.InvalidParamsError("bodyIndices requires what=exact")
	}
	if strings.EqualFold(strings.TrimSpace(args.What), "select") {
		return a.inspectSelection(ctx, raw), nil
	}
	if args.hasSurfaceProbe() && !strings.EqualFold(strings.TrimSpace(args.What), "surfaces") {
		return mcp.ErrorResult("uv, patch, pole, throughPoint and boundary are for what=surfaces"), nil
	}
	if args.hasComparisonReference() && !strings.EqualFold(strings.TrimSpace(args.What), "compare") {
		return mcp.ErrorResult("referenceDocId and referenceRevision are for what=compare"), nil
	}
	if strings.EqualFold(strings.TrimSpace(args.What), "holes") {
		out, failure := a.inspectHoles(ctx, args, false)
		if failure != nil {
			return failure, nil
		}
		return mcp.JSONResult(out), nil
	}
	if strings.EqualFold(strings.TrimSpace(args.What), "ray") {
		switch strings.ToLower(strings.TrimSpace(args.Kind)) {
		case "visible":
			return a.visibilityRay(ctx, args, false), nil
		case "hidden":
			return a.visibilityRay(ctx, args, true), nil
		}
		return a.handleRay(ctx, args), nil
	}
	if args.Direction != nil {
		return mcp.ErrorResult("Use what=ray for direction. Use normal for a projection or section."), nil
	}
	if args.Layers != nil && !strings.EqualFold(strings.TrimSpace(args.What), "pick") {
		return mcp.ErrorResult("layers is only for what=pick. Specify view, probes:[[u,v]] and layers:2 for front and rear faces."), nil
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 50
	}
	bodyIdx := -1
	if args.BodyIndex != nil {
		bodyIdx = *args.BodyIndex
	}

	kind := strings.ToLower(strings.TrimSpace(args.Kind))
	if (what == "edges" || what == "faces") && (kind == "loop" || kind == "tangent") {
		return a.inspectConnected(args, what, kind), nil
	}
	if textToolProfile(ctx) || args.Start != nil || (strings.EqualFold(strings.TrimSpace(args.What), "sketches") && (args.Kind != "" || args.ID != "")) {
		switch what := strings.ToLower(strings.TrimSpace(args.What)); what {
		case "", "summary", "state", "features", "sketches", "faces", "edges":
			return a.inspectPage(args, what), nil
		}
	}
	switch strings.ToLower(strings.TrimSpace(args.What)) {
	case "", "summary", "state":
		return mcp.JSONResult(a.compactActiveDoc()), nil
	case "rebuild":
		a.svc.mu.Lock()
		defer a.svc.mu.Unlock()
		t, err := a.svc.requirePartTab()
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		if conflict := args.conflictLocked(t); conflict != nil {
			return conflict, nil
		}
		b := t.partBuild
		job, running := a.svc.rebuilds[t]
		if b == nil || t.editID != "" || t.edit3DID != "" || t.dragSession != nil {
			// A history job can start in a live sketch. Expose the cancel
			// guard without presenting the previous build as the current edit.
			if running && job.rev == t.rev {
				return mcp.JSONResult(map[string]any{"docId": t.id, "revision": t.rev, "runningRevision": job.rev}), nil
			}
			return mcp.ErrorResult("Finish the current edit before inspecting the committed rebuild."), nil
		}
		result := map[string]any{
			"docId": t.id, "revision": t.rev, "rollbackAfter": t.partDoc.RollbackAfter,
			"rebuild": b.Stats, "kernel": b.Kernel, "issueCount": len(b.Issues), "issues": limitedIssues(b.Issues),
			"brepVerified": b.Kernel.Source == "occt" && b.Kernel.Metrics != nil && !b.Retained && b.Error == "",
		}
		if running && job.rev == t.rev {
			result["runningRevision"] = job.rev
		}
		if b.Kernel.Source == "archive" {
			result["nextInspect"] = map[string]any{"what": "exact", "docId": t.id, "ifRevision": t.rev}
		}
		return mcp.JSONResult(result), nil
	case "views", "three_views", "projection", "projections", "pick":
		return a.handleProjection(ctx, args, false)
	case "section_view", "section_projection":
		return a.handleProjection(ctx, args, true)
	case "schema":
		k := strings.TrimSpace(args.Kind)
		if k == "" {
			k = strings.TrimSpace(args.ID)
		}
		if k == "" || strings.EqualFold(k, "index") || strings.EqualFold(k, "all") {
			return mcp.JSONResult(schemaIndexPayload()), nil
		}
		if s, ok := lookupKindSchema(k); ok {
			return mcp.JSONResult(s), nil
		}
		return mcp.ErrorResult(fmt.Sprintf("unknown schema kind %q (available: %s)", k, strings.Join(allSchemaKinds(), ", "))), nil
	case "snapshot", "screenshot", "image", "render":
		return a.handleInspectSnapshot(ctx, args)
	case "cut_list":
		a.svc.mu.Lock()
		defer a.svc.mu.Unlock()
		t, err := a.svc.requirePartTab()
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		if conflict := args.conflictLocked(t); conflict != nil {
			return conflict, nil
		}
		if err := t.usablePartGeometry(); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		if t.partBuild == nil {
			a.svc.rebuildTabLocked(t)
		}
		if args.Stock != nil {
			plan, err := t.partDoc.PlanWeldmentStock(t.partBuild, *args.Stock)
			if err != nil {
				return mcp.ErrorResult(err.Error()), nil
			}
			start := 0
			if args.Start != nil {
				start = min(len(plan.Bars), max(0, *args.Start))
			}
			plan.Bars = plan.Bars[start : start+min(limit, len(plan.Bars)-start)]
			return mcp.JSONResult(plan), nil
		}
		if t.partBuild == nil || t.partBuild.Weldment == nil {
			return mcp.JSONResult(cad.WeldmentCutList{Items: []cad.CutListItem{}}), nil
		}
		return mcp.JSONResult(t.partBuild.Weldment.CutList), nil
	case "weldment_profiles": // port-weldments
		if args.Size != "" {
			profile, ok := cad.LookupStructuralProfile(args.Standard, args.ProfileType, args.Size)
			if !ok {
				return mcp.ErrorResult("型材类别、规格或自定义尺寸无效"), nil
			}
			return mcp.JSONResult(profile), nil
		}
		allProfiles := a.svc.GetWeldmentProfiles()
		stdFilter := strings.ToUpper(strings.TrimSpace(args.Standard))
		typeFilter := strings.ToLower(strings.TrimSpace(args.ProfileType))
		filtered := make([]cad.StructuralProfileSpec, 0, len(allProfiles))
		for _, p := range allProfiles {
			if stdFilter != "" && strings.ToUpper(p.Standard) != stdFilter {
				continue
			}
			if typeFilter != "" && strings.ToLower(string(p.Type)) != typeFilter {
				continue
			}
			filtered = append(filtered, p)
		}
		matched, start := len(filtered), 0
		if args.Start != nil {
			start = min(matched, max(0, *args.Start))
		}
		if args.Limit < 1 {
			limit = 60
		}
		end := start + min(limit, matched-start)
		filtered = filtered[start:end]
		truncated := end < matched
		out := map[string]any{
			"standards": cad.WeldmentProfileStandards(),
			"matched":   matched, "start": start,
			"total":    len(allProfiles),
			"count":    len(filtered),
			"profiles": filtered,
		}
		if truncated {
			out["truncated"] = true
		}
		return mcp.JSONResult(out), nil
	case "runtime":
		kind := strings.ToLower(strings.TrimSpace(args.Kind))
		if kind == "geometry" {
			a.svc.mu.Lock()
			defer a.svc.mu.Unlock()
			t := a.svc.ws.activeTab()
			if conflict := args.conflictLocked(t); conflict != nil {
				return conflict, nil
			}
			var size displaySize
			switch {
			case t.kind == DocKindAssembly && t.asmBuild != nil:
				size = assemblySize(t.asmBuild.Components)
			case t.kind == DocKindPart && t.partBuild != nil:
				size.add(t.partBuild.BodyTess)
			default:
				return mcp.ErrorResult("请先打开零件或装配体"), nil
			}
			return mcp.JSONResult(map[string]any{"docId": t.id, "revision": t.rev, "bodyRev": t.bodyRev, "policy": a.svc.viewportPolicy(), "estimated": size, "paged": a.svc.pageGeometry(size, t.kind == DocKindAssembly)}), nil
		}
		if kind == "progress" {
			return mcp.JSONResult(a.progressStatus()), nil
		}
		if args.Kind == "navigation_probe" && os.Getenv("OPEN_SOLID_TEST_PACKAGED") == "1" {
			return mcp.JSONResult(map[string]any{"started": a.startNavigationProbe(ctx, args.Source)}), nil
		}
		info := compactRuntimeInfo(a.runtimeInfo(ctx))
		if kind == "workspace" {
			workspace := map[string]any{"viewport": info["viewport"], "workspaceUI": info["workspaceUI"], "canvasOnly": info["canvasOnly"]}
			for _, key := range []string{"homeUI", "homeVisible", "workspaceVisible"} {
				if value, ok := info[key]; ok {
					workspace[key] = value
				}
			}
			if profile := info["webglProfile"]; profile != nil {
				workspace["webglProfile"] = profile
			}
			return mcp.JSONResult(workspace), nil
		}
		if kind == "navigation" {
			return mcp.JSONResult(map[string]any{"viewport": info["viewport"], "navigation": info["navigation"]}), nil
		}
		return mcp.JSONResult(info), nil
	case "surfaces":
		a.svc.mu.Lock()
		defer a.svc.mu.Unlock()
		t, err := a.svc.requirePartTab()
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		if failure := args.conflictLocked(t); failure != nil {
			return failure, nil
		}
		report := compactSurfaces(t, args.ID, min(limit, 128))
		if err := surfaceQuery(t, report, args); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		report["docId"], report["revision"] = t.id, t.rev
		return mcp.JSONResult(report), nil
	case "pmi":
		a.svc.mu.Lock()
		defer a.svc.mu.Unlock()
		t, err := a.svc.requirePartTab()
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(compactModelDimensions(t, args.ID, args.BodyIndex, limit)), nil
	case "references":
		if kind == "repair" {
			limit = min(64, limit)
			list, err := a.svc.RepairOptions(args.ID, args.Source)
			if err != nil {
				return mcp.ErrorResult(err.Error()), nil
			}
			if args.DocID != "" && args.DocID != list.DocID || args.IfRevision != nil && *args.IfRevision != list.Revision {
				return mcp.ErrorResult("revision conflict: refresh references"), nil
			}
			start := 0
			if args.Start != nil {
				start = max(0, *args.Start)
			}
			n := max(len(list.Bindings), len(list.Targets))
			start = min(start, n)
			end := min(n, start+limit)
			result := map[string]any{"docId": list.DocID, "revision": list.Revision, "total": n, "start": start, "truncated": end < n}
			if args.Source != "" {
				result["targets"] = list.Targets[start:end]
			} else {
				result["bindings"] = list.Bindings[start:end]
			}
			return mcp.JSONResult(result), nil
		}
		a.svc.mu.Lock()
		defer a.svc.mu.Unlock()
		t, err := a.svc.requirePartTab()
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		if kind == "history" {
			if failure := args.conflictLocked(t); failure != nil {
				return failure, nil
			}
			start := 0
			if args.Start != nil {
				start = max(0, *args.Start)
			}
			return compactFaceHistory(t, args.ID, args.FeatureID, start, min(64, limit)), nil
		}
		data, err := compactDatums(t, args.ID, args.FrameID, limit)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(data), nil
	case "dependencies":
		id := args.ID
		if id == "" {
			id = args.FeatureID
		}
		if id == "" {
			id = args.SketchID
		}
		if id != "" {
			impact, err := a.svc.HistoryImpact(id)
			if err != nil {
				return mcp.ErrorResult(err.Error()), nil
			}
			truncated := len(impact.Dependents) > limit
			if truncated {
				impact.Dependents = impact.Dependents[:limit]
			}
			return mcp.JSONResult(map[string]any{"node": impact.Node, "parents": impact.Parents, "dependents": impact.Dependents, "truncated": truncated}), nil
		}
		a.svc.mu.Lock()
		t, err := a.svc.requirePartTab()
		if err != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(err.Error()), nil
		}
		nodes := t.partDoc.History(t.partBuild)
		a.svc.mu.Unlock()
		return mcp.JSONResult(map[string]any{"nodes": nodes[:min(len(nodes), limit)], "truncated": len(nodes) > limit}), nil
	case "design":
		return a.inspectDesign(ctx, args, limit)
	case "wall":
		report, err := a.svc.InspectPlasticWall(cad.WallOptions{FaceTopoID: cad.TopoID(args.FaceTopoID), WholeBody: args.WholeBody, Minimum: args.Minimum, Maximum: args.Maximum, Samples: args.Samples})
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		// Keep sampled point clouds local. MCP carries only statistics
		// and the two extrema, including their stable face references.
		report.Markers = nil
		return mcp.JSONResult(report), nil
	case "flat":
		start := 0
		if args.Start != nil {
			start = *args.Start
		}
		if start < 0 || args.Limit < 0 {
			return nil, mcp.InvalidParamsError("flat start and limit must be nonnegative")
		}
		if len(args.Stage) > 0 {
			return a.sheetStageReport(ctx, args, start)
		}
		flat, err := a.svc.SheetPattern()
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		n := len(flat.Bends)
		overrides := 0
		for _, b := range flat.Bends {
			if !b.Inherited {
				overrides++
			}
		}
		total := max(n, len(flat.Holes), len(flat.Cutouts), len(flat.Outline))
		out := map[string]any{
			"width": flat.Width, "length": flat.Length, "thickness": flat.Thickness,
			"blankArea": flat.BlankArea, "netArea": flat.NetArea, "cutLength": flat.CutLength, "contourCount": flat.ContourCount,
			"overrideCount": overrides, "bendCount": n, "bends": compactPage(flat.Bends, start, limit),
			"holeCount": len(flat.Holes), "holes": compactPage(flat.Holes, start, limit),
			"cutoutCount": len(flat.Cutouts), "cutouts": compactPage(flat.Cutouts, start, limit),
			"outlineCount": len(flat.Outline), "outline": compactPage(flat.Outline, start, limit),
			"truncated": total-start > limit,
		}
		compactPageInfo(out, start, limit, total)
		return mcp.JSONResult(out), nil
	case "profile":
		return a.inspectSketchProfile(args.SketchID, limit)
	case "compare":
		return a.inspectComparison(args), nil
	case "exact":
		indices, err := exactBodySelection(flattenMCPParams(raw), args.BodyIndex, args.BodyIndices)
		if err != nil {
			return nil, err
		}
		a.svc.mu.Lock()
		t := a.svc.ws.activeTab()
		if conflict := args.conflictLocked(t); conflict != nil {
			a.svc.mu.Unlock()
			return conflict, nil
		}
		target := exportTarget{frameID: args.FrameID, id: t.id, rev: t.rev, bodyIndices: indices}
		a.svc.mu.Unlock()
		report, err := a.svc.inspectExactTarget(args.Density, target)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(compactExact(report)), nil

	case "faces":
		a.svc.mu.Lock()
		t, rerr := a.svc.requirePartTab()
		if rerr != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(rerr.Error()), nil
		}
		var normFilter *cad.Vec3
		if len(args.Normal) == 3 {
			v := parseVec3(args.Normal).Unit()
			if v.Len() > 0.5 {
				normFilter = &v
			}
		}
		var tess []*cad.Tessellation
		if t.partBuild != nil {
			tess = t.partBuild.BodyTess
		}
		faces := collectCompactFaces(tess, bodyIdx, args.PlanarOnly, normFilter, strings.TrimSpace(args.FeatureID), limit)
		a.svc.mu.Unlock()
		return mcp.JSONResult(map[string]any{"count": len(faces), "faces": faces}), nil

	case "edges":
		a.svc.mu.Lock()
		t, rerr := a.svc.requirePartTab()
		if rerr != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(rerr.Error()), nil
		}
		var tess []*cad.Tessellation
		if t.partBuild != nil {
			tess = t.partBuild.BodyTess
		}
		edges := collectCompactEdges(tess, bodyIdx, strings.TrimSpace(args.FeatureID), limit)
		a.svc.mu.Unlock()
		return mcp.JSONResult(map[string]any{"count": len(edges), "edges": edges}), nil

	case "features":
		a.svc.mu.Lock()
		t, rerr := a.svc.requirePartTab()
		if rerr != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(rerr.Error()), nil
		}
		out := make([]map[string]any, 0, len(t.partDoc.Features))
		for _, f := range t.partDoc.Features {
			if args.FeatureID != "" && f.ID != args.FeatureID {
				continue
			}
			item := describeFeature(t, f)
			out = append(out, item)
		}
		a.svc.mu.Unlock()
		return mcp.JSONResult(map[string]any{"count": len(out), "features": out}), nil

	case "sketches":
		a.svc.mu.Lock()
		t, rerr := a.svc.requirePartTab()
		if rerr != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(rerr.Error()), nil
		}
		out := make([]map[string]any, 0, len(t.partDoc.Sketches))
		for _, sk := range t.partDoc.Sketches {
			if args.SketchID != "" && sk.ID != args.SketchID {
				continue
			}
			ents := make([]map[string]any, 0, len(sk.Entities))
			for _, e := range sk.Entities {
				item := describeEntity(e)
				ents = append(ents, item)
			}
			info := map[string]any{
				"id":              sk.ID,
				"name":            sk.Name,
				"support":         sk.Support,
				"planeOrigin":     vec3Arr(sk.Plane.Origin),
				"planeXDir":       vec3Arr(sk.Plane.XDir),
				"planeYDir":       vec3Arr(sk.Plane.YDir),
				"planeNormal":     vec3Arr(sk.Plane.Normal()),
				"entityCount":     len(sk.Entities),
				"constraintCount": len(sk.Constraints),
				"entities":        ents,
			}
			var cells []map[string]any
			for _, c := range sk.ProfileReferences() {
				cell := map[string]any{"id": c.ID, "depth": c.Depth, "area": round4(c.Area)}
				if c.ParentID != "" {
					cell["parentId"] = c.ParentID
				}
				if sources := c.TrimmedSources(); len(sources) > 0 {
					cell["sourceIds"] = sources
				}
				cells = append(cells, cell)
			}
			if len(cells) > 0 {
				info["contours"] = cells
			}
			var inferred []string
			for _, c := range sk.Constraints {
				if c.Inferred {
					inferred = append(inferred, c.ID)
				}
			}
			if len(inferred) > 0 {
				info["inferredIds"] = inferred
			}
			describeSketchSource(t.partDoc, sk, info, true)
			compactSketchConstraints(sk, info)
			if sk.SupportRef != nil {
				info["supportRef"] = sk.SupportRef.Clone()
			}
			if t.partBuild != nil && t.partBuild.SupportErrors[sk.ID] != "" {
				info["supportError"] = t.partBuild.SupportErrors[sk.ID]
			}
			// port-sketch3d: Expose dynamic mirror axis & block instances compactly
			if sk.DynamicMirrorAxisID != "" {
				info["dynamicMirrorAxisId"] = sk.DynamicMirrorAxisID
			}
			if len(sk.BlockInstances) > 0 {
				bis := make([]*cad.SketchBlockInstance, 0, len(sk.BlockInstances))
				for _, bi := range sk.BlockInstances {
					if bi != nil {
						bis = append(bis, bi.Clone())
					}
				}
				if len(bis) > 0 {
					info["blockInstances"] = bis
				}
			}
			out = append(out, info)
		}
		// port-sketch3d: Include compact summary of 3D sketches & sketch blocks if present
		resMap := map[string]any{"count": len(out), "sketches": out}
		if len(t.partDoc.Sketches3D) > 0 {
			resMap["sketches3dCount"] = len(t.partDoc.Sketches3D)
		}
		if len(t.partDoc.SketchBlocks) > 0 {
			blks := make([]map[string]any, 0, len(t.partDoc.SketchBlocks))
			for _, b := range t.partDoc.SketchBlocks {
				if b != nil {
					blks = append(blks, map[string]any{"id": b.ID, "name": b.Name, "entityCount": len(b.Entities)})
				}
			}
			resMap["sketchBlocks"] = blks
		}
		a.svc.mu.Unlock()
		return mcp.JSONResult(resMap), nil

	case "sketches3d": // port-sketch3d: Compact 3D sketches inspector (zero raw mesh arrays)
		a.svc.mu.Lock()
		t, rerr := a.svc.requirePartTab()
		if rerr != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(rerr.Error()), nil
		}
		out3d := make([]map[string]any, 0, len(t.partDoc.Sketches3D))
		for _, stored := range t.partDoc.Sketches3D {
			if stored == nil || (args.SketchID != "" && stored.ID != args.SketchID) {
				continue
			}
			sk3 := stored.Clone()
			solve := cad.Solve3D(sk3, cad.Solve3DOptions{})
			ents := make([]map[string]any, 0, len(sk3.Entities))
			for _, e := range sk3.Entities {
				if e == nil {
					continue
				}
				pts := make([][3]float64, len(e.Pts))
				for i, p := range e.Pts {
					pts[i] = vec3Arr(p)
				}
				item := map[string]any{"id": e.ID, "kind": string(e.Kind), "pts": pts}
				if e.Construction {
					item["construction"] = true
				}
				if e.Closed {
					item["closed"] = true
				}
				ents = append(ents, item)
			}
			cons := make([]map[string]any, 0, len(sk3.Constraints))
			for _, c := range sk3.Constraints {
				if c == nil {
					continue
				}
				item := map[string]any{"id": c.ID, "kind": string(c.Kind), "driving": c.Driving}
				if len(c.Refs) > 0 {
					item["refs"] = c.Refs
				}
				if c.Value != 0 {
					item["value"] = round4(c.Value)
				}
				cons = append(cons, item)
			}
			out3d = append(out3d, map[string]any{
				"id":              sk3.ID,
				"name":            sk3.Name,
				"entityCount":     len(sk3.Entities),
				"constraintCount": len(sk3.Constraints),
				"solved":          solve.Solved,
				"dof":             solve.DOF,
				"status":          solve.Status,
				"entities":        ents,
				"constraints":     cons,
			})
		}
		a.svc.mu.Unlock()
		return mcp.JSONResult(map[string]any{"count": len(out3d), "sketches3d": out3d}), nil

	case "mass":
		a.svc.mu.Lock()
		defer a.svc.mu.Unlock()
		t := a.svc.ws.activeTab()
		if conflict := args.conflictLocked(t); conflict != nil {
			return conflict, nil
		}
		mp := a.svc.massPropertiesLocked(args.Density, args.FrameID)
		if mp.Error != "" {
			return mcp.ErrorResult(mp.Error), nil
		}
		resMap := map[string]any{
			"docId": t.id, "revision": t.rev, "basis": mp.Basis, "boundsBasis": mp.BoundsBasis,
			"volume": mp.Volume, "area": mp.Area, "mass": mp.Mass, "density": mp.Density,
			"centerOfMass": [3]float64{sketchScalar(mp.CenterOfMass.X), sketchScalar(mp.CenterOfMass.Y), sketchScalar(mp.CenterOfMass.Z)},
			"boundsMin":    vec3Arr(mp.BoundsMin), "boundsMax": vec3Arr(mp.BoundsMax),
			"inertiaCom": mp.InertiaCOM, "inertiaOrigin": mp.InertiaOrig,
		}
		if args.FrameID != "" {
			resMap["frameId"] = args.FrameID
		}
		if t.kind == DocKindPart && t.partDoc != nil {
			body := ""
			if t.partBuild != nil && len(t.partBuild.Bodies) == 1 {
				body = "body1"
			}
			if args.Density > 0 {
				resMap["densityBasis"] = "override"
			} else if body == "" && len(t.partDoc.BodyMaterials) > 0 {
				resMap["densityBasis"] = "per-body"
			} else if spec, ok := t.partDoc.MaterialForBody(body); ok {
				resMap["materialId"] = spec.ID
				resMap["materialName"] = spec.Name
			}
			if args.Density == 0 && t.partDoc.SourceDensity > 0 && (len(t.partDoc.BodyMaterials) == 0 || body != "" && t.partDoc.BodyMaterials[body] == "") {
				resMap["densityBasis"] = "source_configuration"
			}
		}
		return mcp.JSONResult(resMap), nil

	// port-part-adv: compact inspection of 3D curves, standard materials, and draft analysis (ZERO raw mesh arrays)
	case "curves":
		a.svc.mu.Lock()
		t, rerr := a.svc.requirePartTab()
		if rerr != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(rerr.Error()), nil
		}
		curves := t.partDoc.SummarizeCurves3D()
		a.svc.mu.Unlock()
		if len(curves) > limit {
			curves = curves[:limit]
		}
		return mcp.JSONResult(map[string]any{"count": len(curves), "curves": curves}), nil

	case "materials":
		if args.Limit < 0 {
			return nil, mcp.InvalidParamsError("negative material limit")
		}
		a.svc.mu.Lock()
		defer a.svc.mu.Unlock()
		t := a.svc.ws.activeTab()
		if conflict := args.conflictLocked(t); conflict != nil {
			return conflict, nil
		}
		return mcp.JSONResult(materialReport(t, args, false)), nil

	case "draft_analysis":
		pull := parseVec3(args.Normal)
		if pull.Len() < 0.5 {
			pull = cad.V3(0, 1, 0)
		}
		reqAngle := args.Angle
		if reqAngle <= 0 {
			reqAngle = 1.0
		}
		da, derr := a.svc.AnalyzeDraft(pull, reqAngle)
		if derr != nil {
			return mcp.ErrorResult(derr.Error()), nil
		}
		faces := make([]map[string]any, 0, min(limit, len(da.Faces)))
		for _, f := range da.Faces {
			if len(faces) >= limit {
				break
			}
			faces = append(faces, map[string]any{
				"bodyId":   f.BodyID,
				"topoId":   f.TopoID,
				"angleDeg": f.AngleDeg,
				"status":   f.Status,
				"area":     round4(f.Area),
			})
		}
		return mcp.JSONResult(map[string]any{
			"pullDirection":      vec3Arr(da.PullDirection),
			"requiredAngleDeg":   da.RequiredAngleDeg,
			"positiveCount":      da.PositiveCount,
			"negativeCount":      da.NegativeCount,
			"requiresDraftCount": da.RequiresDraftCount,
			"positiveArea":       round4(da.PositiveArea),
			"negativeArea":       round4(da.NegativeArea),
			"requiresDraftArea":  round4(da.RequiresDraftArea),
			"summary":            da.Summary,
			"faces":              faces,
		}), nil

	case "check":
		a.svc.mu.Lock()
		t := a.svc.ws.activeTab()
		res := a.checkGeometryLocked(t)
		a.svc.mu.Unlock()
		return mcp.JSONResult(res), nil

	case "measure":
		if len(args.Refs) == 0 || len(args.Refs) > 2 {
			return nil, mcp.InvalidParamsError("refs (1 or 2 targets) required for what=measure")
		}
		mRefs := make([]MeasureRef, 0, len(args.Refs))
		for _, r := range args.Refs {
			ref, err := r.measureRef()
			if err != nil {
				return mcp.ErrorResult(err.Error()), nil
			}
			mRefs = append(mRefs, ref)
		}
		a.svc.mu.Lock()
		t := a.svc.ws.activeTab()
		if failure := args.conflictLocked(t); failure != nil {
			a.svc.mu.Unlock()
			return failure, nil
		}
		id, rev := t.id, t.rev
		var mRes MeasureResult
		var merr error
		if args.RequireExact || trimmedMode(mRefs) {
			a.svc.mu.Unlock()
			mRes, merr = a.svc.measureTrimmed(mRefs, args.FrameID, id, &rev)
		} else {
			mRes, merr = a.svc.measureInFrameLocked(mRefs, args.FrameID)
			a.svc.mu.Unlock()
		}
		if merr != nil {
			return mcp.ErrorResult(merr.Error()), nil
		}
		res := map[string]any{
			"kind":     mRes.Kind,
			"distance": round4(mRes.Distance),
			"dx":       round4(mRes.Dx),
			"dy":       round4(mRes.Dy),
			"dz":       round4(mRes.Dz),
			"label":    mRes.Label,
		}
		if mRes.Angle != 0 {
			res["angle"] = round4(mRes.Angle)
		}
		if mRes.Area != 0 {
			res["area"], res["areaBasis"] = round4(mRes.Area), mRes.AreaBasis
			if mRes.AreaBasis == "occt" {
				res["area"] = mRes.Area
			}
		}
		if mRes.HalfAngleDeg != 0 {
			res["halfAngleDeg"] = mRes.HalfAngleDeg
		}
		if mRes.MajorRadius > 0 {
			res["majorRadius"] = mRes.MajorRadius
		}
		if mRes.Length != 0 {
			res["length"] = round4(mRes.Length)
		}
		if mRes.Radius != 0 {
			res["radius"] = round4(mRes.Radius)
		}
		if mRes.Direction != nil {
			res["center"], res["direction"] = measurementXYZ(mRes.Center), measurementXYZ(*mRes.Direction)
		} else if (mRes.Basis == "analytic" || mRes.Basis == "topology") && len(mRefs) == 1 {
			res["center"] = measurementXYZ(mRes.Center)
		} else if mRes.Center != (cad.Vec3{}) || mRes.Kind == "point" || mRes.Kind == "face" {
			res["center"] = vec3Arr(mRes.Center)
		}
		precise := mRes.Basis == "occt" || mRes.Basis == "analytic" || mRes.Basis == "topology"
		if w := measureWitnesses(mRes.Closest, precise); len(w) > 0 {
			res["closest"] = w
		}
		if precise {
			res["docId"], res["revision"], res["basis"] = id, rev, mRes.Basis
			switch mRes.Kind {
			case "distance":
				res["distance"], res["dx"], res["dy"], res["dz"] = mRes.Distance, mRes.Dx, mRes.Dy, mRes.Dz
			case "edge":
				res["length"] = mRes.Length
			case "face":
				res["perimeter"] = mRes.Perimeter
			case "body":
				res["volume"] = mRes.Volume
			}
		}
		if args.FrameID != "" {
			res["frameId"] = args.FrameID
		}
		return mcp.JSONResult(res), nil

	case "section":
		// Keep the legacy cap summary unless a projection is requested.
		if args.View != "" || args.Offset != nil || args.At != nil || args.Probes != nil || args.MapWidth != nil || args.BodyIndex != nil {
			return a.handleProjection(ctx, args, true)
		}
		n := parseVec3(args.Normal)
		if n.Len() < 0.5 {
			n = cad.V3(0, 1, 0)
		}
		orig := parseVec3(args.Origin)
		sec := a.svc.SectionView(orig, n)
		return mcp.JSONResult(map[string]any{
			"capNormal":   vec3Arr(sec.CapNormal),
			"sectionArea": round4(sec.SectionArea),
			"bodyCount":   len(sec.Bodies),
		}), nil

	case "hole_standards":
		all := a.svc.HoleStandards()
		stdFilter := strings.ToUpper(strings.TrimSpace(args.Standard))
		sizeFilter := strings.ToUpper(strings.TrimSpace(args.Size))
		out := make([]cad.HoleStandardSpec, 0, len(all))
		for _, spec := range all {
			if stdFilter != "" && strings.ToUpper(spec.Standard) != stdFilter {
				continue
			}
			if sizeFilter != "" && strings.ToUpper(spec.Size) != sizeFilter {
				continue
			}
			out = append(out, spec)
		}
		return mcp.JSONResult(map[string]any{"count": len(out), "standards": out}), nil

	default:
		return nil, mcp.InvalidParamsError("unknown inspect target %q", args.What)
	}
}

func (a *mcpAdapter) checkGeometryLocked(t *docTab) map[string]any {
	return a.checkGeometryWithMetricsLocked(t, nil)
}

func (a *mcpAdapter) checkGeometryWithMetricsLocked(t *docTab, metrics *cad.CheckGeometryResult) map[string]any {
	// Open sheets have no solid volume or watertightness requirement. Report
	// only the boundary checks actually performed during surface evaluation.
	if t != nil && t.kind == DocKindPart && t.partBuild.OnlySurfaces() {
		count, area := surfaceTotals(t.partBuild)
		loops := 0
		for _, s := range t.partBuild.Surfaces {
			if s.ConsumedBy == "" {
				loops += s.BoundaryLoops
			}
		}
		summary := map[string]any{"scope": "surfaceBoundaries", "valid": count > 0 && area > 0 && loops >= count && t.partBuild.Error == "" && len(t.partBuild.Issues) == 0,
			"watertight": false, "bodyCount": 0, "surfaceCount": count, "boundaryLoops": loops, "surfaceArea": round4(area)}
		// A connected sheet can have several trimmed faces. Do not infer
		// their count from the display triangulation or evaluation spans.
		if m := t.partBuild.Kernel.Metrics; m != nil && m.SurfaceArea > 0 && !t.partBuild.Retained {
			summary["surfaceFaces"] = m.SurfaceFaces
			summary["areaBasis"] = "occt"
		}
		return summary
	}
	if t == nil || t.kind != DocKindPart || t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
		return map[string]any{
			"valid":      false,
			"watertight": false,
			"bodyCount":  0,
			"summary":    "没有实体可检查",
		}
	}
	c := t.partBuild.SolidCheck()
	if metrics != nil {
		*metrics = c
	}
	result := map[string]any{
		"valid":      c.Valid,
		"watertight": c.TriangleCount > 0 && c.OpenEdges == 0 && c.NonManifoldEdges == 0 && c.InvertedBodies == 0,
		"bodyCount":  c.BodyCount, "triangleCount": c.TriangleCount,
		"openEdges": c.OpenEdges, "nonManifoldEdges": c.NonManifoldEdges,
		"invertedBodies": c.InvertedBodies, "minVolume": round4(c.MinVolume),
		"totalVolume": round4(c.TotalVolume), "summary": c.Summary,
	}
	if c.Source != "" {
		result["source"] = c.Source
	}
	if c.NonManifoldEdges > 0 {
		result["nonManifoldNear"] = vec3Arr(c.FirstNonManifold)
	}
	return result
}

func describeFeature(t *docTab, f *cad.Feature) map[string]any {
	item := map[string]any{
		"id":   f.ID,
		"name": f.Name,
		"kind": string(f.Kind),
		"op":   f.Op,
	}
	describeBodySelection(item, t.partBuild, f)
	if f.SketchID != "" {
		item["sketchId"] = f.SketchID
	}
	if t.partDoc != nil && t.partDoc.Reconstruction != nil {
		for _, src := range t.partDoc.Reconstruction.Steps {
			if src.ID == f.ID {
				item["reconstructedFrom"] = src
				break
			}
		}
	}
	if f.Suppressed {
		item["suppressed"] = true
	}
	switch f.Kind {
	case cad.FeatStructuralMember, cad.FeatEndCap, cad.FeatWeldmentTrim, cad.FeatGusset, cad.FeatWeldBead:
		if w := f.Weldment; w != nil {
			switch f.Kind {
			case cad.FeatStructuralMember:
				item["standard"], item["profileType"], item["profileSize"] = w.Standard, w.ProfileType, w.ProfileSize
				item["cornerTreatment"], item["weldGap"] = w.CornerTreatment, w.WeldGap
				if w.RotationDeg != 0 {
					item["rotationDeg"] = w.RotationDeg
				}
			case cad.FeatWeldmentTrim:
				item["trimType"], item["allowExtension"] = w.TrimType, w.AllowExtension
				item["targetBodyIds"] = w.TargetBodyIDs
				if len(w.ToolBodyIDs) > 0 {
					item["toolBodyIds"] = w.ToolBodyIDs
				}
				if w.ToolPlane != "" {
					item["toolPlane"] = w.ToolPlane
				}
			case cad.FeatEndCap:
				item["capDirection"], item["capEnd"], item["capThickness"] = w.CapDirection, w.CapEnd, w.CapThickness
				if f.CapMember != "" {
					item["memberId"], item["bodyIndex"] = f.CapMember, w.CapBodyIdx
				}
			case cad.FeatGusset:
				item["gussetProfile"], item["d1"], item["d2"], item["gussetThickness"] = w.GussetProfile, w.D1, w.D2, w.GussetThickness
			case cad.FeatWeldBead:
				item["weldLeg"], item["weldLength"], item["weldPitch"], item["weldOffset"], item["reverse"] = w.WeldLeg, w.WeldLength, w.WeldPitch, w.WeldOffset, f.Reverse
				if w.WeldLeg2 != 0 {
					item["weldLeg2"] = w.WeldLeg2
				}
				if w.WeldThroat != 0 {
					delete(item, "weldLeg")
					item["weldThroat"] = w.WeldThroat
				}
				if w.WeldEndOffset != 0 {
					item["weldEndOffset"] = w.WeldEndOffset
				}
			}
		}
	case cad.FeatThread:
		item["threadOp"], item["threadPitch"] = f.ThreadOp, f.ThreadPitch
		item["threadStartOffset"], item["threadLeftHand"], item["reverse"] = f.ThreadStartOffset, f.ThreadLeftHand, f.Reverse
		if f.ThreadSize != "" {
			item["threadSize"] = f.ThreadSize
		}
		if f.ThreadStandard != "" {
			item["threadStandard"] = f.ThreadStandard
		}
		if f.ThreadStarts > 0 {
			item["threadStarts"], item["threadPhase"] = f.ThreadStarts, f.ThreadPhase
			item["lead"] = f.ThreadPitch * float64(f.ThreadStarts)
		} else {
			item["legacyThread"] = true
		}
		if len(f.TargetFaces) == 1 {
			item["targetFaceTopoId"] = f.TargetFaces[0].TopoID
		}
	case cad.FeatSplitLine, cad.FeatWrap:
		item["faceCount"] = len(f.TargetFaces)
		if len(f.TargetFaces) == 1 {
			item["targetFaceTopoId"] = f.TargetFaces[0].TopoID
		}
		if f.Kind == cad.FeatWrap {
			item["wrapType"] = f.WrapType
		}
	case cad.FeatReplaceFace:
		if len(f.TargetFaces) == 1 {
			item["faceTopoId"] = f.TargetFaces[0].TopoID
		}
		item["distance"] = f.Distance
		if f.MirrorPlaneFace != nil {
			item["targetFaceTopoId"] = f.MirrorPlaneFace.TopoID
		} else if f.MirrorPlane != "" {
			item["plane"] = f.MirrorPlane
		} else {
			item["sourceFeature"] = f.SourceFeature
		}
	case cad.FeatMoveFace, cad.FeatDeleteFace:
		faces := make([]cad.TopoID, 0, len(f.TargetFaces))
		for _, r := range f.TargetFaces {
			faces = append(faces, r.TopoID)
		}
		item["faceTopoIds"] = faces
		if f.Kind == cad.FeatMoveFace {
			item["distance"], item["delta"] = f.Distance, vec3Arr(f.Delta)
		}
	case cad.FeatDome:
		item["reverse"], item["elliptical"], item["faceCount"] = f.Reverse, f.Elliptical, len(f.TargetFaces)
	case cad.FeatExtrude, cad.FeatRib:
		if f.Kind == cad.FeatExtrude {
			if f.TargetDatumID != "" {
				item["targetDatumId"], item["endCondition"] = f.TargetDatumID, f.EndCondition
			}
			describeStopDepth(t, f, item)
		}
		if f.Kind == cad.FeatExtrude && (f.Both || f.EndCondition == "twoDir") {
			item["both"], item["depth2"] = true, round4(f.Depth2)
		}
		if f.Kind == cad.FeatExtrude && f.Reverse {
			item["reverse"] = true
		}
		if f.Thin {
			item["thin"], item["thinThickness"], item["thinType"] = true, f.ThinThickness, f.ThinType
		}
		if f.Kind == cad.FeatRib {
			item["ribMode"], item["reverse"], item["merge"] = f.RibMode, f.Reverse, f.Merge
			if f.RibMode == "" {
				item["ribMode"] = "bounds"
			} else {
				item["endCondition"] = f.EndCondition
			}
		}
		if len(f.TargetFaces) == 1 && (f.EndCondition == "upToSurface" || f.EndCondition == "offsetFromSurface") {
			item["targetFaceTopoId"], item["endCondition"] = f.TargetFaces[0].TopoID, f.EndCondition
			if f.Kind == cad.FeatRib {
				item["targetPlane"] = map[string]any{"point": measurementXYZ(f.TargetFaces[0].Point), "normal": measurementXYZ(f.TargetFaces[0].Normal)}
			}
		}
		// The name persists through suppression. describeStopDepth adds
		// the point only when this rebuild resolved the termination.
		if len(f.TargetFaces) == 1 && f.EndCondition == "upToVertex" {
			item["endCondition"] = f.EndCondition
			if id := f.TargetFaces[0].TopoID; id != "" {
				item["targetVertexId"] = id
			}
		}
		if f.EndCondition == "upToNext" {
			item["endCondition"] = f.EndCondition
			if ref, ok := t.partBuild.NextLimit(f.ID); ok {
				item["nextPlane"] = map[string]any{"face": ref.TopoID, "point": ref.Point, "normal": ref.Normal}
			}
		}
		if f.Midplane {
			item["midplane"] = true
		}
		if f.Draft != 0 || f.Draft2 != 0 {
			item["draft"], item["draft2"], item["draftOutward"] = f.Draft, f.Draft2, f.DraftOutward
		}
	case cad.FeatDraft:
		item["draft"], item["faceCount"] = f.Draft, len(f.TargetFaces)
		if f.MirrorPlaneFace != nil {
			item["neutralFaceTopoId"] = f.MirrorPlaneFace.TopoID
		} else {
			item["neutralPlane"] = f.MirrorPlane
		}
	case cad.FeatScale:
		if f.ScaleFactor > 0 {
			item["scaleFactor"] = f.ScaleFactor
		}
		if axes, err := f.ScaleAxes(); err == nil && (f.ScaleX != 0 || f.ScaleY != 0 || f.ScaleZ != 0) {
			item["scaleX"], item["scaleY"], item["scaleZ"] = axes.X, axes.Y, axes.Z
		}
	case cad.FeatMirror:
		if f.MirrorPlaneFace != nil {
			item["faceTopoId"] = f.MirrorPlaneFace.TopoID
		} else {
			item["mirrorPlane"] = f.MirrorPlane
		}
		if f.SourceFeature != "" {
			item["sourceFeature"] = f.SourceFeature
		}
	case cad.FeatPattern, cad.FeatCircular:
		item["sourceFeature"], item["count"], item["individualBodies"] = f.SourceFeature, f.Count, f.IndividualBodies
		if f.Kind == cad.FeatCircular {
			if f.AxisRef != nil {
				item["axisOrigin"], item["axisDir"] = measurementXYZ(f.AxisRef.A), measurementXYZ(f.AxisRef.Dir())
			} else if f.Axis != "" {
				item["axis"] = f.Axis
			} else {
				item["axis"] = "z"
			}
			if f.Angle <= 0 || f.Angle > 360 {
				item["angle"] = 360
			} else {
				item["angle"] = f.Angle
			}
		}
	case cad.FeatSketchPattern, cad.FeatCurvePattern:
		item["individualBodies"] = f.IndividualBodies
		if f.PatternOrigin != nil {
			item["patternOrigin"] = f.PatternOrigin
		}
		if f.SourceFeature != "" {
			item["sourceFeature"] = f.SourceFeature
		}
		if f.Kind == cad.FeatCurvePattern {
			if f.PathCurveID != "" {
				item["pathCurveId"] = f.PathCurveID
			} else {
				item["pathSketchId"] = f.PathSketchID
			}
			item["count"], item["distance"], item["equalSpacing"], item["tangentAlign"] = f.Count, f.Distance, f.EqualSpacing, f.TangentAlign
		}
	}
	if f.Kind == cad.FeatPipe || f.Kind == cad.FeatSweep {
		if f.PathSketchID != "" {
			item["pathSketchId"] = f.PathSketchID
		}
		if info := t.partBuild.Pipe(f.ID); info != nil {
			item["pipe"] = info
		}
		if f.BendRadius != 0 {
			item["bendRadius"] = round4(f.BendRadius)
		}
	}
	if f.Kind == cad.FeatSweep {
		if path := t.partDoc.Sketch3D(f.PathSketchID); path != nil {
			item["pathKind"] = "sketch3d"
			lines := 0
			for _, e := range path.Entities {
				if e != nil && e.Kind == cad.Entity3DLine && !e.Construction {
					lines++
				}
			}
			item["pathLines"] = lines
		}
		if f.EndScale != 0 {
			item["endScale"] = f.EndScale
		}
		if f.TwistDeg != 0 {
			item["twistDeg"] = f.TwistDeg
		}
		if f.PathCurveID != "" {
			item["pathCurveId"] = f.PathCurveID
			if c := t.partDoc.Curve3DByID(f.PathCurveID); c != nil {
				item["pathKind"] = c.Kind
			}
		}
	}
	if f.Kind == cad.FeatLoft || f.Kind == cad.FeatBoundary {
		if len(f.GuideSketchIDs) > 0 {
			item["guideSketchIds"] = f.GuideSketchIDs
		}
		if f.LoftContinuity != "" {
			item["loftContinuity"] = f.LoftContinuity
		}
		if len(f.BlendEnds) > 0 {
			item["blendEnds"] = f.BlendEnds
		}
		item["ruled"] = f.Ruled
		ids := f.ProfileSketchIDs
		if len(ids) == 0 {
			ids = []string{f.SketchID, f.SecondSketchID}
		}
		item["profileSketchIds"] = append([]string{}, ids...)
		if keys := f.LoftContours[ids[0]]; len(keys) > 1 {
			item["portCount"] = len(keys) - 1
		}
	}
	if f.Kind.IsSurface() || f.Kind == cad.FeatThicken {
		describeSurface(item, f)
		if f.Kind.IsSurface() && t.partBuild != nil {
			if surface := t.partBuild.Surface(f.ID); surface != nil && surface.PatchCount > 0 {
				item["patchCount"] = surface.PatchCount
			}
		}
		if f.Kind == cad.FeatThicken {
			if _, report := normalWallInput(t, f.ID); report != nil {
				item["normalWall"] = report
			}
		}
	}
	if f.Op == "boss" && (f.Kind == cad.FeatThicken || f.Kind == cad.FeatExtrude || f.Kind == cad.FeatRevolve || f.Kind == cad.FeatLoft || f.Kind == cad.FeatSweep || f.Kind == cad.FeatPipe) {
		item["merge"] = f.Merge
	}
	if f.Depth != 0 {
		item["depth"] = round4(f.Depth)
	}
	if f.Angle != 0 {
		item["angle"] = round4(f.Angle)
	}
	if f.Kind == cad.FeatRevolve {
		item["axis"], item["midplane"], item["reverse"] = f.Axis, f.Midplane, f.Reverse
		if f.Both {
			item["both"], item["angle2"] = true, round4(f.Angle2)
		}
		if f.AxisEntityID != "" {
			item["axisEntityId"] = f.AxisEntityID
		}
	}
	if f.Radius != 0 {
		item["radius"] = round4(f.Radius)
	}
	if f.Distance != 0 {
		item["distance"] = round4(f.Distance)
	}
	if f.Kind == cad.FeatChamfer || f.Kind == cad.FeatFillet {
		item["selectedEdges"] = len(f.Edges)
		item["detailEdges"] = t.partBuild.DetailEdgeCount(f.ID)
		item["tangentProp"] = f.TangentProp
	}
	if f.Kind == cad.FeatChamfer {
		if f.Distance2 != 0 {
			item["distance2"] = round4(f.Distance2)
		}
		if f.ChamferAngle != 0 {
			item["chamferAngle"] = round4(f.ChamferAngle)
		}
		if f.Reverse {
			item["reverse"] = true
		}
	}
	if f.Kind == cad.FeatFillet && f.FilletType != "" {
		item["filletType"] = f.FilletType
		if f.FilletType == "full_round" {
			ids := make([]cad.TopoID, len(f.Faces))
			for i, ref := range f.Faces {
				ids[i] = ref.TopoID
			}
			item["faceTopoIds"] = ids
			item["computedRadius"] = t.partBuild.FullRoundRadius(f.ID)
			delete(item, "selectedEdges")
			delete(item, "detailEdges")
			delete(item, "tangentProp")
		}
		if len(f.RadiusStations) > 0 {
			item["radiusStations"] = f.RadiusStations
		} else if f.FilletType == "variable" {
			if f.RadiusStart > 0 {
				item["radiusStart"] = f.RadiusStart
			}
			if f.RadiusMid > 0 {
				item["radiusMid"] = f.RadiusMid
			}
			if f.RadiusEnd > 0 {
				item["radiusEnd"] = f.RadiusEnd
			}
		}
	}
	if f.Kind == cad.FeatPlastic && f.Plastic != nil {
		item["plastic"] = f.Plastic.Copy()
		if frame := t.partBuild.PlasticFrame(f.ID); frame != nil {
			item["plasticFrame"] = frame
		}
		if rules, err := f.Plastic.Rules(); err == nil {
			item["plasticRules"] = rules
			if f.Plastic.RibCount > 1 {
				item["ribSpacingDeg"] = 360 / float64(f.Plastic.RibCount)
			}
		}
	}
	if f.Kind == cad.FeatSheet && f.Sheet != nil {
		item["straightCount"] = len(f.Sheet.Lengths)
		item["bendCount"] = len(f.Sheet.Angles) + len(f.Sheet.SideFlanges)
		item["fixedPanel"] = max(1, f.Sheet.FixedPanel)
		item["holeCount"] = len(f.Sheet.Holes)
		item["cutoutCount"] = len(f.Sheet.Cutouts)
		item["endCutCount"] = len(f.Sheet.EndCuts)
	}
	if f.Kind == cad.FeatShell {
		if n := len(f.FaceThickness); n > 0 {
			item["overrideCount"] = n
			if n <= 8 {
				item["faceThickness"] = f.FaceThickness
			}
		}
		if len(f.BodyIndices) > 0 && len(f.BodyIndices) <= 16 {
			item["bodyIndices"] = f.BodyIndices
		}
		item["shellOutward"] = f.ShellOutward
		item["openingCount"] = len(f.Faces)
		if len(f.Faces) > 0 && len(f.Faces) <= 8 {
			ids := make([]cad.TopoID, len(f.Faces))
			for i, face := range f.Faces {
				ids[i] = face.TopoID
			}
			item["openingTopoIds"] = ids
		}
	}
	if f.Thickness != 0 {
		item["thickness"] = round4(f.Thickness)
	}
	if f.Kind == cad.FeatHole {
		if h, err := f.HoleSection(); err == nil {
			item["diameter"] = round4(h.Diameter)
			item["hole"] = h
		}
	}
	if f.Kind == cad.FeatSketchPattern {
		item["reservedSiteCount"] = len(f.PatternSites)
		if f.PatternOrigin != nil {
			item["patternOrigin"] = f.PatternOrigin
		}
	}
	if len(f.ContourIDs) > 0 {
		item["contourIds"] = f.ContourIDs
		item["profileSketchIds"] = f.ProfileSketchIDs
	}
	if f.HoleStandard != "" {
		item["holeStandard"] = f.HoleStandard
		item["holeSize"] = f.HoleSize
		item["holeType"] = f.HoleType
	}
	if f.SourceFeature != "" {
		item["sourceFeature"] = f.SourceFeature
		if f.Count > 0 {
			item["count"] = f.Count
		}
	}
	if f.Error != "" {
		item["error"] = f.Error
	}
	return item
}

func describeEntity(e *cad.Entity) map[string]any {
	item := describeEntitySource(e)
	if e.Kind == cad.EntityEllipse || e.Kind == cad.EntityPartialEllipse {
		item["rx"], item["ry"], item["rotation"] = sketchScalar(e.Rx), sketchScalar(e.Ry), e.Rotation
	}
	if e.Kind == cad.EntityPartialEllipse || e.Kind == cad.EntityEllipse && !e.IsClosed() {
		item["startAngleRad"], item["endAngleRad"], item["cw"] = e.StartAngle, e.EndAngle, e.CW
	}
	if e.Kind == cad.EntitySpline {
		item["closed"], item["pointCount"] = e.Closed, len(e.Pts)
	}
	if e.Kind == cad.EntityArc {
		item["cw"] = e.CW
	}
	if e.Kind == cad.EntityConic {
		item["rho"] = e.Rho
	}
	if e.Kind == cad.EntityCenterpointArcSlot {
		item["startAngleRad"], item["endAngleRad"], item["cw"] = e.StartAngle, e.EndAngle, e.CW
		item["width"] = sketchScalar(e.Width)
	}
	if len(e.Pts) > 0 {
		n := min(len(e.Pts), 64)
		if n < len(e.Pts) {
			item["pointsTruncated"] = true
		}
		pts := make([][2]float64, n)
		for i, p := range e.Pts[:n] {
			pts[i] = [2]float64{sketchScalar(p.X), sketchScalar(p.Y)}
		}
		item["pts"] = pts
	}
	if e.Radius > 0 {
		item["radius"] = sketchScalar(e.Radius)
	}
	if e.Construction {
		item["construction"] = true
	}
	return item
}

func collectCompactFaces(tess []*cad.Tessellation, bodyIdx int, planarOnly bool, normFilter *cad.Vec3, featureID string, limit int) []map[string]any {
	return compactFacesPage(tess, bodyIdx, planarOnly, normFilter, featureID, 0, limit)
}

func faceProperties(item map[string]any, g *cad.FaceGroup) {
	if g.Color != "" {
		item["color"] = g.Color
	}
	if g.ParentID != "" {
		item["parentTopoId"], item["splitBy"] = g.ParentID, g.SplitBy
	}
	if g.BRepArea > 0 {
		item["area"], item["areaBasis"] = g.BRepArea, "occt"
	} else {
		item["areaBasis"] = "mesh"
	}
	if g.MajorRadius > 0 {
		item["majorRadius"] = g.MajorRadius
	}
	if g.HalfAngle != 0 {
		item["halfAngleDeg"] = g.HalfAngle * 180 / math.Pi
	}
}

func compactFacesPage(tess []*cad.Tessellation, bodyIdx int, planarOnly bool, normFilter *cad.Vec3, featureID string, skip, limit int) []map[string]any {
	out := []map[string]any{}
	problems := cad.TopologyProblems(tess)
	for bi, ts := range tess {
		if ts == nil || (bodyIdx >= 0 && bi != bodyIdx) {
			continue
		}
		for fi, fg := range ts.FaceGroups {
			if planarOnly && !fg.Planar {
				continue
			}
			if featureID != "" && fg.FeatureID != featureID {
				continue
			}
			if normFilter != nil && fg.Normal.Unit().Dot(*normFilter) < 0.9 {
				continue
			}
			if skip > 0 {
				skip--
				continue
			}
			item := map[string]any{
				"bodyIndex": bi,
				"faceIndex": fi,
				"topoId":    string(fg.ID),
				"featureId": fg.FeatureID,
				"kind":      string(fg.SurfaceKind),
				"planar":    fg.Planar,
				"normal":    vec3Arr(fg.Normal),
				"origin":    vec3Arr(fg.Origin),
				"area":      round4(fg.Area),
			}
			faceProperties(item, &fg)
			if fg.PlanarRegion != "" {
				item["planarRegion"] = string(fg.PlanarRegion)
			}
			if reason := problems[fg.ID]; reason != "" {
				item["problem"] = reason
			}
			if fg.Radius > 0 {
				item["radius"] = round4(fg.Radius)
			}
			out = append(out, item)
			if limit > 0 && len(out) >= limit {
				return out
			}
		}
	}
	return out
}

func collectCompactEdges(tess []*cad.Tessellation, bodyIdx int, featureID string, limit int) []map[string]any {
	return compactEdgesPage(tess, bodyIdx, featureID, 0, limit)
}

func compactEdgesPage(tess []*cad.Tessellation, bodyIdx int, featureID string, skip, limit int) []map[string]any {
	out := []map[string]any{}
	problems := cad.TopologyProblems(tess)
	for bi, ts := range tess {
		if ts == nil || (bodyIdx >= 0 && bi != bodyIdx) {
			continue
		}
		first := len(out)
		var points []cad.Vec3
		type endpointRow struct{ row, edge int }
		var endpoints []endpointRow
		for ei, eg := range ts.EdgeGroups {
			if featureID != "" && eg.FeatureID != featureID && !strings.Contains(string(eg.ID), featureID+":") {
				continue
			}
			if skip > 0 {
				skip--
				continue
			}
			item := map[string]any{
				"bodyIndex": bi,
				"edgeIndex": ei,
				"topoId":    string(eg.ID),
				"featureId": eg.FeatureID,
				"kind":      eg.CurveKind,
				"start":     vec3Arr(eg.Start),
				"end":       vec3Arr(eg.End),
				"length":    round4(eg.DisplayLength()),
				"convex":    eg.Convex,
			}
			if eg.FaceIDs[0] != "" && eg.FaceIDs[1] != "" && eg.FaceIDs[0] != eg.FaceIDs[1] {
				item["supportFaces"] = eg.FaceIDs
			}
			if reason := problems[eg.ID]; reason != "" {
				item["problem"] = reason
			} else if eg.CylinderRoot {
				item["cylinderRoot"] = true
			} else if eg.CurveKind == "line" || eg.CurveKind == "arc" || eg.CurveKind == "ellipseArc" || eg.CurveKind == "polyline" {
				endpoints = append(endpoints, endpointRow{len(out) - first, ei})
				points = append(points, eg.Start, eg.End)
			}
			if eg.Radius > 0 {
				item["radius"] = round4(eg.Radius)
				item["center"] = vec3Arr(eg.Center)
			} else if major, minor, ok := eg.EllipseAxes(); ok {
				item["majorRadius"], item["minorRadius"] = major.Len(), minor.Len()
				item["center"] = vec3Arr(eg.Center)
				item["normal"] = vec3Arr(eg.Normal)
			}
			out = append(out, item)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
		vertices := ts.VertexIDs(points)
		for i, pick := range endpoints {
			item := out[first+pick.row]
			if id := vertices[points[i*2]]; id != "" {
				item["startVertexId"] = id
			}
			if id := vertices[points[i*2+1]]; id != "" {
				item["endVertexId"] = id
				if ts.EdgeGroups[pick.edge].IsDraftSeam(vertices[points[i*2]], id) {
					item["neutralSection"] = true
				}
			}
		}
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// --- 6. manage_feature ---

type mcpManageFeatureArgs struct {
	mcpRevisionGuard
	Cascade   bool            `json:"cascade,omitempty"`
	Action    string          `json:"action"`
	FeatureID string          `json:"featureId,omitempty"`
	BeforeID  string          `json:"beforeId,omitempty"`
	Name      string          `json:"name,omitempty"`
	Visible   *bool           `json:"visible,omitempty"`
	Kind      string          `json:"kind,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
}

func (a *mcpAdapter) handleManageFeature(ctx context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	var route struct {
		Action string `json:"action"`
	}
	_ = json.Unmarshal(raw, &route)
	if strings.EqualFold(strings.TrimSpace(route.Action), "repair_references") {
		return a.handleRepairReferences(flattenMCPParams(raw))
	}
	args, err := mcp.DecodeArgs[mcpManageFeatureArgs](raw)
	if err != nil {
		return nil, err
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if (action == "get" || action == "update") && args.FeatureID == "" {
		return nil, mcp.InvalidParamsError("featureId is required for action=%s", action)
	}
	// Read the patch base under the same lock as its guards. The three
	// immediate commands release that lock themselves. Longer operations
	// recheck this exact document and revision when taking the service lock.
	a.svc.mu.Lock()
	t := a.svc.ws.activeTab()
	if failure := args.conflictLocked(t); failure != nil {
		a.svc.mu.Unlock()
		return failure, nil
	}
	docID, revision := t.id, t.rev
	if action == "rename" || action == "set_visible" {
		args.Kind, args.FeatureID, err = resolveManagedReference(t, strings.TrimSpace(args.Kind), args.FeatureID)
		if err != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(err.Error()), nil
		}
	}
	var in FeatureInput
	switch action {
	case "get", "update":
		in, err = a.svc.getFeatureLocked(args.FeatureID)
		if err == nil && action == "update" && len(args.Params) > 0 {
			if patchErr := patchFeatureParams(args.Params, &in, t.partDoc, nil); patchErr != nil {
				a.svc.mu.Unlock()
				return nil, mcp.InvalidParamsError("invalid params patch: %v", patchErr)
			}
		}
	case "rollback":
		if _, err := a.svc.checkedRollbackLocked(args.FeatureID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.FeatureID)), nil

	case "rename":
		kind := strings.TrimSpace(args.Kind)
		if kind == "" {
			kind = "feature"
		}
		if _, err := a.svc.renameItemLocked(kind, args.FeatureID, args.Name); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.FeatureID)), nil

	case "set_visible":
		kind := strings.TrimSpace(args.Kind)
		if kind == "" {
			kind = "feature"
		}
		vis := true
		if args.Visible != nil {
			vis = *args.Visible
		}
		a.svc.setVisibleLocked(kind, args.FeatureID, vis)
		return mcp.JSONResult(a.mutationSummary(args.FeatureID)), nil

	}
	a.svc.mu.Unlock()
	if err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	switch action {
	case "repair":
		var in RepairRequest
		if err := json.Unmarshal(args.Params, &in); err != nil {
			return nil, mcp.InvalidParamsError("repair requires params: %v", err)
		}
		if in.Owner == "" {
			in.Owner = args.FeatureID
		}
		if in.Owner != args.FeatureID && args.FeatureID != "" {
			return nil, mcp.InvalidParamsError("repair owner must match featureId")
		}
		if in.DocID != docID || in.Revision != revision {
			return mcp.ErrorResult("文档已更改，请重新获取引用"), nil
		}
		out, err := a.svc.RepairReference(in)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(out), nil
	case "pmi":
		var edit cad.ModelDimensionEdit
		if err := json.Unmarshal(args.Params, &edit); err != nil {
			return nil, mcp.InvalidParamsError("pmi requires params: %v", err)
		}
		snap, err := a.svc.ApplyModelDimensions(edit, docID, revision)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil
	case "get":
		if in.LoftContinuity != "" || (in.Kind == string(cad.FeatLoft) || in.Kind == string(cad.FeatBoundary)) && len(in.BlendEnds) > 0 {
			return mcp.JSONResult(map[string]any{"featureId": args.FeatureID, "params": in,
				"nextInspect": map[string]any{"what": "surfaces", "id": args.FeatureID, "params": map[string]any{"uv": []float64{.5, .5}}}}), nil
		}
		if in.Kind == string(cad.FeatSurfaceBlend) && len(in.SurfaceIDs) > 0 {
			return mcp.JSONResult(map[string]any{"featureId": args.FeatureID, "params": in, "nextInspect": map[string]any{"what": "surfaces", "id": args.FeatureID}}), nil
		}
		switch cad.FeatureKind(in.Kind) {
		case cad.FeatSurfaceExtend, cad.FeatSurfaceOffset, cad.FeatSurfaceUntrim:
			params := map[string]any{"kind": in.Kind, "sourceFeature": in.SourceFeature}
			if in.Kind == string(cad.FeatSurfaceUntrim) {
				params["count"] = in.Count
			} else {
				params["distance"] = in.Distance
			}
			if in.ExtendSide != "" {
				params["extendSide"] = in.ExtendSide
			}
			return mcp.JSONResult(map[string]any{"featureId": args.FeatureID, "params": params}), nil
		}
		if in.Network != nil {
			summary := map[string]any{"kind": in.Kind, "op": in.Op}
			describeNetwork(summary, in.Network, len(in.ProfileSketchIDs))
			detail := map[string]any{"featureId": args.FeatureID, "params": summary}
			if in.Network.Points != nil {
				detail["nextInspect"] = map[string]any{"what": "surfaces", "id": args.FeatureID, "params": map[string]any{"throughPoint": []int{0, 0}}}
			} else {
				summary["profileSketchIds"] = in.ProfileSketchIDs
			}
			return mcp.JSONResult(detail), nil
		}
		if in.Net != nil {
			summary := map[string]any{"kind": in.Kind, "op": in.Op}
			describeNet(summary, in.Net)
			if len(in.Net.TrimChains) == 2 {
				summary["fit"] = "adaptive"
				summary["initialSpansPerBlock"] = cad.TrimBlockSpans
				summary["maxRefinements"] = cad.TrimMaxRefinements
				summary["sheetBatchSize"] = cad.SheetBatchSize
				summary["sheetPatchLimit"] = cad.SheetPatchLimit
				summary["streamParameterLimit"] = cad.SheetParameterLimit
				summary["supportMatching"] = "indexedAnalytic"
				summary["splineSupportMatching"] = "singleSpanControlNet"
				if knots := in.Net.SupportKnotCounts(); knots != [2]int{} {
					summary["splineSupportMatching"] = "multiSpanControlNet"
					summary["supportKnotCounts"] = knots
				}
				if summary["periodicBranchCounts"] != nil {
					if summary["nativeEdgeGapsMM"] != nil {
						summary["nativeEdgeGapLimitMM"] = 1e-6
					}
					summary["splineSupportMatching"] = "periodicUChart"
					summary["fragmentOrder"] = "unwrappedU"
					if v := summary["periodicVBranchCounts"]; v != nil {
						if v == summary["periodicBranchCounts"] {
							summary["splineSupportMatching"] = "periodicVChart"
							summary["fragmentOrder"] = "unwrappedV"
						} else {
							summary["splineSupportMatching"] = "periodicUVCharts"
							summary["fragmentOrder"] = "perSupport"
						}
					}
				}
				summary["curvatureBasis"] = "secondFundamentalForm"
				summary["supportCurvatureCheck"] = "secondFormSpectralRadius"
				summary["internalCurvatureCheck"] = "secondFormSpectralRadius"
				summary["closure"] = "auto"
				return mcp.JSONResult(map[string]any{"featureId": args.FeatureID, "params": summary, "nextInspect": map[string]any{"what": "surfaces", "id": args.FeatureID}}), nil
			}
			return mcp.JSONResult(map[string]any{"featureId": args.FeatureID, "params": summary, "nextInspect": map[string]any{"what": "surfaces", "id": args.FeatureID, "params": map[string]any{"pole": []int{0, 0}}}}), nil
		}
		return mcp.JSONResult(map[string]any{"featureId": args.FeatureID, "params": in}), nil

	case "update":
		if _, err := a.svc.applyFeature(ctx, args.FeatureID, in, true, docID, revision); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.FeatureID)), nil

	case "delete", "suppress", "reorder":
		if args.FeatureID == "" {
			return nil, mcp.InvalidParamsError("featureId is required for action=%s", action)
		}
		change := cad.HistoryChange{Action: action, ID: args.FeatureID, Kind: "feature"}
		if action == "reorder" {
			change.BeforeID = args.BeforeID
		} else {
			change.Cascade = args.Cascade
		}
		if _, err := a.svc.ChangeHistory(change, docID, revision); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		if action == "delete" {
			return mcp.JSONResult(a.mutationSummary("")), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.FeatureID)), nil
	case "isolate":
		var req struct {
			Mode       string
			IDs        []string
			DocID      string
			IfRevision int
		}
		if err := json.Unmarshal(args.Params, &req); err != nil || req.Mode == "" || req.DocID == "" || req.IfRevision < 1 {
			return nil, mcp.InvalidParamsError("isolate requires params.docId, ifRevision, mode and optionally ids")
		}
		if req.DocID != docID || req.IfRevision != revision {
			return mcp.ErrorResult("文档已更改，请重新获取隔离对象"), nil
		}
		updated, err := a.svc.SetIsolation(req.IDs, req.Mode, req.DocID, req.IfRevision)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(map[string]any{"docId": updated.DocID, "revision": updated.Revision, "isolation": compactIsolation(updated.Isolation)}), nil

	default:
		return nil, mcp.InvalidParamsError("unknown manage_feature action %q", args.Action)
	}
}

func (a *mcpAdapter) execManageFeatureLocked(ctx context.Context, t *docTab, args mcpManageFeatureArgs, previous []string) (string, error) {
	action := strings.ToLower(strings.TrimSpace(args.Action))
	switch action {
	case "repair":
		var in RepairRequest
		if err := json.Unmarshal(args.Params, &in); err != nil {
			return "", err
		}
		if in.Owner == "" {
			in.Owner = args.FeatureID
		}
		if in.Owner != args.FeatureID && args.FeatureID != "" || in.Preview || in.DocID != "" || in.Revision != 0 {
			return "", fmt.Errorf("use build_part docId, ifRevision and dryRun for batch repair")
		}
		d, b, err := t.partDoc.TrialReferenceRepair(in.Owner, in.Replacements, t.partBuild)
		if err != nil {
			return "", err
		}
		t.partDoc, t.partBuild = d, b
		return in.Owner, nil
	case "pmi":
		var edit cad.ModelDimensionEdit
		if err := json.Unmarshal(args.Params, &edit); err != nil {
			return "", err
		}
		next, rows, err := trialModelDimensions(t, edit, "", 0)
		if err != nil {
			return "", err
		}
		t.partDoc = next
		if len(rows) > 0 {
			return rows[0].Spec.ID, nil
		}
		return "", nil
	case "update":
		existing := t.partDoc.Feature(args.FeatureID)
		if existing == nil {
			return "", fmt.Errorf("feature %q not found", args.FeatureID)
		}
		cur := featureToInput(existing)
		if len(args.Params) > 0 {
			if err := patchFeatureParams(args.Params, &cur, t.partDoc, previous); err != nil {
				return "", err
			}
		}
		updated, err := a.svc.featureFromInput(t, existing.ID, cur)
		if err != nil {
			return "", err
		}
		if err := stageFeatureContext(ctx, t, updated, true, nil); err != nil {
			return "", err
		}
		return existing.ID, nil
	case "delete", "suppress", "reorder":
		err := applyHistoryLocked(t, cad.HistoryChange{Action: action, Kind: "feature", ID: args.FeatureID, BeforeID: args.BeforeID, Cascade: args.Cascade})
		return "", err
	case "rename":
		f := t.partDoc.Feature(args.FeatureID)
		if f == nil {
			return "", fmt.Errorf("feature %q not found", args.FeatureID)
		}
		f.Name = strings.TrimSpace(args.Name)
		return f.ID, nil
	default:
		return "", fmt.Errorf("unsupported batch manage_feature action %q", args.Action)
	}
}

// --- 7. ref_geom ---

type mcpDatumSpec struct {
	Distance *float64 `json:"distance,omitempty"`
	FromEnd  bool     `json:"fromEnd,omitempty"`
	Refs     []string `json:"refs,omitempty"`
	Fraction *float64 `json:"fraction,omitempty"`
	OriginID string   `json:"originId,omitempty"`
	XRef     string   `json:"xRef,omitempty"`
	YRef     string   `json:"yRef,omitempty"`
	FlipX    bool     `json:"flipX,omitempty"`
	FlipY    bool     `json:"flipY,omitempty"`
}
type mcpRefGeomArgs struct {
	VertexIDs []cad.TopoID `json:"vertexIds,omitempty"`
	mcpRevisionGuard
	Datum      mcpDatumSpec `json:"datum,omitempty"`
	EdgeTopoID string       `json:"edgeTopoId,omitempty"`
	Cascade    bool         `json:"cascade,omitempty"`
	Action     string       `json:"action"`
	ID         string       `json:"id,omitempty"`
	Name       string       `json:"name,omitempty"`
	Kind       string       `json:"kind,omitempty"`
	Base       string       `json:"base,omitempty"`
	FaceTopoID string       `json:"faceTopoId,omitempty"`
	SecondID   string       `json:"secondId,omitempty"`
	Offset     float64      `json:"offset,omitempty"`
	Angle      float64      `json:"angle,omitempty"`
	Flip       bool         `json:"flip,omitempty"`
	Points     [][]float64  `json:"points,omitempty"`
	PointIDs   []string     `json:"pointIds,omitempty"`
	Count      *int         `json:"count,omitempty"`
	Origin     []float64    `json:"origin,omitempty"`
	Normal     []float64    `json:"normal,omitempty"`
	Dir        []float64    `json:"dir,omitempty"`
	Plane1     string       `json:"plane1,omitempty"`
	Plane2     string       `json:"plane2,omitempty"`
	A          []float64    `json:"a,omitempty"`
	B          []float64    `json:"b,omitempty"`
	// port-part-adv: 3D curve & material parameters
	SketchID         string    `json:"sketchId,omitempty"`
	SecondSketchID   string    `json:"secondSketchId,omitempty"`
	Radius           float64   `json:"radius,omitempty"`
	Axis             []float64 `json:"axis,omitempty"`
	HelixMode        string    `json:"helixMode,omitempty"`
	Pitch            float64   `json:"pitch,omitempty"`
	Height           float64   `json:"height,omitempty"`
	Revolutions      float64   `json:"revolutions,omitempty"`
	StartAngleDeg    float64   `json:"startAngleDeg,omitempty"`
	CounterClockwise bool      `json:"ccw,omitempty"`
	Reverse          bool      `json:"reverse,omitempty"`
	TaperAngleDeg    float64   `json:"taperAngleDeg,omitempty"`
	TaperOutward     bool      `json:"taperOutward,omitempty"`
	ProjMode         string    `json:"projMode,omitempty"`
	FaceTopoIDs      []string  `json:"faceTopoIds,omitempty"`
	EdgeTopoIDs      []string  `json:"edgeTopoIds,omitempty"`
	CurveIDs         []string  `json:"curveIds,omitempty"`
	MaterialID       string    `json:"materialId,omitempty"`
	BodyID           string    `json:"bodyId,omitempty"`
}

// A misplaced or null dimension must never fall back to the default
// midpoint. Validate the same flattened request in direct and batch calls.
func (r mcpRefGeomArgs) checkPointFields(raw json.RawMessage) error {
	if r.VertexIDs != nil || r.Kind == "vertexPair" {
		action := strings.ToLower(strings.TrimSpace(r.Action))
		if (action != "add_axis" && action != "edit_axis") || r.Kind != "vertexPair" || len(r.VertexIDs) != 2 {
			return fmt.Errorf("use vertexPair with two vertexIds on add_axis or edit_axis")
		}
		var keys map[string]json.RawMessage
		if err := json.Unmarshal(raw, &keys); err != nil {
			return err
		}
		for _, key := range []string{"pointIds", "datum", "edgeTopoId", "a", "b", "origin", "dir", "points", "plane1", "plane2", "base", "normal", "faceTopoId"} {
			if _, exists := keys[key]; exists {
				return fmt.Errorf("vertexPair cannot be combined with %s", key)
			}
		}
	}
	if !strings.EqualFold(strings.TrimSpace(r.Action), "point") && !strings.EqualFold(strings.TrimSpace(r.Action), "frame") {
		return nil
	}
	var top, datum map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return err
	}
	if payload, ok := top["datum"]; ok {
		if err := json.Unmarshal(payload, &datum); err != nil || datum == nil {
			return fmt.Errorf("datum requires an object")
		}
	}
	for _, key := range []string{"fraction", "distance", "fromEnd"} {
		if _, exists := top[key]; exists {
			return fmt.Errorf("use datum.%s", key)
		}
		if value, exists := datum[key]; exists && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fmt.Errorf("datum.%s cannot be null", key)
		}
	}
	if _, ok := datum["fromEnd"]; ok && r.Datum.Distance == nil {
		return fmt.Errorf("datum.fromEnd requires datum.distance")
	}
	return nil
}

func (a *mcpAdapter) handleRefGeom(_ context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	raw = flattenMCPParams(raw)
	args, err := mcp.DecodeArgs[mcpRefGeomArgs](raw)
	if err != nil {
		return nil, err
	}
	if err := args.checkPointFields(raw); err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	// Resolve aliases and selections under the guard. Service calls recheck
	// this document and revision before publishing an undoable operation.
	action := strings.ToLower(strings.TrimSpace(args.Action))
	a.svc.mu.Lock()
	t, err := a.svc.requirePartTab()
	if err != nil {
		a.svc.mu.Unlock()
		return mcp.ErrorResult(err.Error()), nil
	}
	if conflict := args.conflictLocked(t); conflict != nil {
		a.svc.mu.Unlock()
		return conflict, nil
	}
	docID, revision := t.id, t.rev
	var apply func() (Snapshot, error)
	switch action {
	case "point", "frame":
		var in cad.DatumInput
		in, err = datumArgs(t.partDoc, args)
		apply = func() (Snapshot, error) { return a.svc.ApplyDatum(in, docID, revision) }
	case "add_plane", "edit_plane":
		var in RefPlaneInput
		in, err = refPlaneArgs(t, args)
		apply = func() (Snapshot, error) { return a.svc.ApplyRefPlane(in, docID, revision) }
	case "add_axis", "edit_axis":
		var in RefAxisInput
		in, err = refAxisArgs(t.partDoc, args)
		apply = func() (Snapshot, error) { return a.svc.ApplyRefAxis(in, docID, revision) }
	case "add_curve":
		var in Curve3DInput
		in, err = a.buildCurve3DInputLocked(t, args)
		apply = func() (Snapshot, error) { return a.svc.addCurve3D(in, docID, revision) }
	case "delete_datum", "delete_plane", "delete_axis", "delete_curve":
		id := datumAlias(t.partDoc, args.ID)
		kind := map[string]string{"delete_plane": "refPlane", "delete_axis": "refAxis", "delete_curve": "curve3d"}[action]
		if action == "delete_datum" {
			switch {
			case t.partDoc.RefPointByID(id) != nil:
				kind = "refPoint"
			case t.partDoc.RefFrameByID(id) != nil:
				kind = "refFrame"
			default:
				err = fmt.Errorf("select a point or frame")
			}
		}
		if id == "" {
			err = fmt.Errorf("id is required for %s", action)
		}
		change := cad.HistoryChange{Action: "delete", ID: id, Kind: kind, Cascade: args.Cascade && action != "delete_curve"}
		apply = func() (Snapshot, error) { return a.svc.ChangeHistory(change, docID, revision) }
	case "set_material", "clear_material":
		if action == "clear_material" {
			args.MaterialID = ""
		} else if strings.TrimSpace(args.MaterialID) == "" {
			a.svc.mu.Unlock()
			return nil, mcp.InvalidParamsError("materialId is required for action=set_material")
		}
		if err := a.svc.changeMaterialLocked(t, args.MaterialID, args.BodyID); err != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(err.Error()), nil
		}
		summary := a.mutationSummaryLocked("")
		summary.Revision = a.publishChangeLocked(true)
		return mcp.JSONResult(summary), nil
	default:
		a.svc.mu.Unlock()
		return nil, mcp.InvalidParamsError("unknown ref_geom action %q", args.Action)
	}
	a.svc.mu.Unlock()
	if err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	snap, err := apply()
	if err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	if strings.HasPrefix(action, "delete_") {
		snap.Created = ""
	}
	return mcp.JSONResult(a.mutationSummary(snap.Created)), nil
}

func refPlaneArgs(t *docTab, args mcpRefGeomArgs) (RefPlaneInput, error) {
	editing := strings.EqualFold(strings.TrimSpace(args.Action), "edit_plane")
	if editing != (args.ID != "") {
		return RefPlaneInput{}, fmt.Errorf("use add_plane without an ID or edit_plane with an existing ID")
	}
	pts := make([]cad.Vec3, len(args.Points))
	for i, p := range args.Points {
		if len(p) != 3 {
			return RefPlaneInput{}, fmt.Errorf("points[%d] requires [x,y,z]", i)
		}
		pts[i] = parseVec3(p)
	}
	if len(args.Normal) > 0 && len(args.Normal) != 3 || len(args.Origin) > 0 && len(args.Origin) != 3 {
		return RefPlaneInput{}, fmt.Errorf("normal and origin require [x,y,z]")
	}
	d := t.partDoc
	in := RefPlaneInput{
		ID: datumAlias(d, args.ID), Name: args.Name, Kind: args.Kind,
		Base: datumAlias(d, normalizePlaneArg(args.Base)), SecondID: datumAlias(d, normalizePlaneArg(args.SecondID)),
		Offset: args.Offset, Angle: args.Angle, Flip: args.Flip,
		Points: pts, Origin: parseVec3(args.Origin), Normal: parseVec3(args.Normal),
	}
	if args.Count != nil {
		if *args.Count < 1 {
			return RefPlaneInput{}, fmt.Errorf("count must be between 1 and 10")
		}
		in.Count = *args.Count
	}
	for _, id := range args.PointIDs {
		in.PointIDs = append(in.PointIDs, datumAlias(d, id))
	}
	if args.EdgeTopoID != "" {
		in.AxisRef = &cad.EdgeRef{TopoID: cad.TopoID(args.EdgeTopoID)}
	}
	if args.FaceTopoID != "" {
		fg, ok := findFaceOnBodiesOrSurfaces(t.partBuild, args.FaceTopoID, -1)
		if !ok || !fg.Planar {
			return RefPlaneInput{}, fmt.Errorf("faceTopoId %q not found or non-planar", args.FaceTopoID)
		}
		in.BaseFace = &cad.FaceRef{TopoID: fg.ID, Point: fg.Origin, Normal: fg.Normal}
	}
	return in, nil
}

func refAxisArgs(d *cad.Document, args mcpRefGeomArgs) (RefAxisInput, error) {
	editing := strings.EqualFold(strings.TrimSpace(args.Action), "edit_axis")
	if editing != (args.ID != "") {
		return RefAxisInput{}, fmt.Errorf("use add_axis without an ID or edit_axis with an existing ID")
	}
	if args.Base != "" || args.SecondID != "" || len(args.Points) > 0 || args.FaceTopoID != "" || len(args.Normal) > 0 {
		return RefAxisInput{}, fmt.Errorf("use pointIds, plane1 and plane2 for linked axes")
	}
	for _, v := range [][]float64{args.Origin, args.Dir, args.A, args.B} {
		if v != nil && len(v) != 3 {
			return RefAxisInput{}, fmt.Errorf("axis coordinates require [x,y,z]")
		}
		if len(v) > 0 && len(args.PointIDs) > 0 {
			return RefAxisInput{}, fmt.Errorf("do not mix pointIds with fixed coordinates")
		}
	}
	if (args.A == nil) != (args.B == nil) {
		return RefAxisInput{}, fmt.Errorf("provide both a and b for a fixed point pair")
	}
	if (args.Origin != nil || args.Dir != nil) && (args.A != nil || args.Plane1 != "" || args.Plane2 != "") ||
		args.A != nil && (args.Plane1 != "" || args.Plane2 != "") {
		return RefAxisInput{}, fmt.Errorf("choose one axis definition")
	}
	if args.Kind == "twoPoint" && args.A == nil || args.Kind == "dir" && args.Dir == nil {
		return RefAxisInput{}, fmt.Errorf("twoPoint needs a and b, dir needs a direction")
	}
	in := RefAxisInput{
		ID: datumAlias(d, args.ID), EdgeID: args.EdgeTopoID, Name: args.Name, Kind: args.Kind, Flip: args.Flip, VertexIDs: args.VertexIDs,
		Plane1: datumAlias(d, normalizePlaneArg(args.Plane1)), Plane2: datumAlias(d, normalizePlaneArg(args.Plane2)),
		Origin: parseVec3(args.Origin), Dir: parseVec3(args.Dir), A: parseVec3(args.A), B: parseVec3(args.B),
	}
	for _, id := range args.PointIDs {
		in.PointIDs = append(in.PointIDs, datumAlias(d, id))
	}
	return in, nil
}

func (a *mcpAdapter) execRefGeomLocked(t *docTab, args mcpRefGeomArgs) (string, error) {
	switch strings.ToLower(strings.TrimSpace(args.Action)) {
	case "point", "frame":
		if t.editID != "" {
			return "", fmt.Errorf("请先退出草图编辑")
		}
		in, err := datumArgs(t.partDoc, args)
		if err != nil {
			return "", err
		}
		id, b, err := t.partDoc.StageDatum(in, t.partBuild)
		if err != nil {
			return "", err
		}
		t.partBuild = b
		return id, nil
	case "add_plane", "edit_plane":
		in, err := refPlaneArgs(t, args)
		if err != nil {
			return "", err
		}
		planes, err := planeDefinitions(t.partDoc, t.partBuild, in)
		if err != nil {
			return "", err
		}
		if in.ID == "" {
			return appendPlanes(t.partDoc, planes), nil
		}
		b, err := t.partDoc.StagePlaneEdit(in.ID, *planes[0], t.partBuild)
		if err != nil {
			return "", err
		}
		t.partBuild = b
		return in.ID, nil
	case "add_axis", "edit_axis":
		in, err := refAxisArgs(t.partDoc, args)
		if err != nil {
			return "", err
		}
		ra, err := newReferenceAxis(t, in)
		if err != nil {
			return "", err
		}
		if in.ID != "" || in.Kind == "vertexPair" {
			staged, b, err := stageReferenceAxis(t.partDoc, t.partBuild, in, ra)
			if err != nil {
				return "", err
			}
			t.partBuild = b
			return staged.ID, nil
		}
		ra.ID = t.partDoc.NewID("ra")
		t.partDoc.RefAxes = append(t.partDoc.RefAxes, ra)
		return ra.ID, nil

	// port-part-adv: batch 3D curve & material actions in build_part
	case "add_curve":
		in, err := a.buildCurve3DInputLocked(t, args)
		if err != nil {
			return "", err
		}
		kind := cad.Curve3DKind(strings.ToLower(strings.TrimSpace(in.Kind)))
		c := &cad.Curve3D{
			ID:               t.partDoc.NewID("c3d"),
			Name:             strings.TrimSpace(in.Name),
			Kind:             kind,
			SketchID:         in.SketchID,
			Origin:           in.Origin,
			Axis:             in.Axis,
			Radius:           in.Radius,
			HelixMode:        in.HelixMode,
			Pitch:            in.Pitch,
			Height:           in.Height,
			Revolutions:      in.Revolutions,
			StartAngleDeg:    in.StartAngleDeg,
			CounterClockwise: in.CounterClockwise,
			Reverse:          in.Reverse,
			TaperAngleDeg:    in.TaperAngleDeg,
			TaperOutward:     in.TaperOutward,
			ProjMode:         in.ProjMode,
			SecondSketchID:   in.SecondSketchID,
			TargetFaces:      append([]cad.FaceRef{}, in.TargetFaces...),
			EdgeRefs:         append([]cad.EdgeRef{}, in.EdgeRefs...),
			CurveIDs:         append([]string{}, in.CurveIDs...),
		}
		if c.Name == "" {
			c.Name = fmt.Sprintf("曲线%d", len(t.partDoc.Curves3D)+1)
		}
		t.partDoc.Curves3D = append(t.partDoc.Curves3D, c)
		t.partBuild = t.partDoc.RebuildFrom(t.partBuild)
		if c.Error != "" {
			return "", fmt.Errorf("%s", c.Error)
		}
		return c.ID, nil

	case "set_material":
		spec, ok := cad.LookupMaterial(args.MaterialID)
		if !ok {
			return "", fmt.Errorf("未找到材质 %q", args.MaterialID)
		}
		return spec.ID, t.partDoc.AssignMaterial(t.partBuild, args.BodyID, spec.ID)

	case "clear_material":
		return "", t.partDoc.AssignMaterial(t.partBuild, args.BodyID, "")

	default:
		return "", fmt.Errorf("unsupported batch ref_geom action %q", args.Action)
	}
}

// port-part-adv: resolve MCP ref_geom add_curve arguments into Curve3DInput.
func (a *mcpAdapter) buildCurve3DInputLocked(t *docTab, args mcpRefGeomArgs) (Curve3DInput, error) {
	in := Curve3DInput{
		Name:             args.Name,
		Kind:             args.Kind,
		SketchID:         args.SketchID,
		Origin:           parseVec3(args.Origin),
		Axis:             parseVec3(args.Axis),
		Radius:           args.Radius,
		HelixMode:        args.HelixMode,
		Pitch:            args.Pitch,
		Height:           args.Height,
		Revolutions:      args.Revolutions,
		StartAngleDeg:    args.StartAngleDeg,
		CounterClockwise: args.CounterClockwise,
		Reverse:          args.Reverse,
		TaperAngleDeg:    args.TaperAngleDeg,
		TaperOutward:     args.TaperOutward,
		ProjMode:         args.ProjMode,
		SecondSketchID:   args.SecondSketchID,
		CurveIDs:         append([]string{}, args.CurveIDs...),
	}
	if in.Axis.Len() < 0.5 && len(args.Dir) == 3 {
		in.Axis = parseVec3(args.Dir)
	}
	if len(args.FaceTopoIDs) > 0 || args.FaceTopoID != "" {
		ids := append([]string{}, args.FaceTopoIDs...)
		if args.FaceTopoID != "" {
			ids = append(ids, args.FaceTopoID)
		}
		faces, err := resolveFacesLocked(t.partBuild, ids, "", -1)
		if err != nil {
			return Curve3DInput{}, err
		}
		in.TargetFaces = faces
	}
	if len(args.EdgeTopoIDs) > 0 || args.EdgeTopoID != "" {
		ids := append([]string{}, args.EdgeTopoIDs...)
		if args.EdgeTopoID != "" {
			ids = append(ids, args.EdgeTopoID)
		}
		edges, err := resolveEdgesLocked(t.partBuild, ids, "", -1)
		if err != nil {
			return Curve3DInput{}, err
		}
		in.EdgeRefs = edges
	}
	return in, nil
}

// --- 8. sketch ---

type mcpSketchArgs struct {
	GapTolerance    float64                `json:"gapTolerance,omitempty"`
	Selection       string                 `json:"selection,omitempty"`
	Start           int                    `json:"start,omitempty"`
	Limit           int                    `json:"limit,omitempty"`
	Contacts        []SketchAnchor         `json:"contacts,omitempty"` // a coincident contact with no targetEntity references the sketch origin
	PointIndex      int                    `json:"pointIndex,omitempty"`
	Delta           []float64              `json:"delta,omitempty"`
	Preview         bool                   `json:"preview,omitempty"`
	EdgeEndpoint    string                 `json:"edgeEndpoint,omitempty"`
	Repairs         []cad.ConstraintRepair `json:"repairs,omitempty"`
	EdgeTopoID      string                 `json:"edgeTopoId,omitempty"`
	Cascade         bool                   `json:"cascade,omitempty"`
	Action          string                 `json:"action"`
	SketchID        string                 `json:"sketchId,omitempty"`
	Plane           string                 `json:"plane,omitempty"`
	Attach          *mcpAttachSpec         `json:"attach,omitempty"`
	FaceTopoID      string                 `json:"faceTopoId,omitempty"`
	Offset          float64                `json:"offset,omitempty"`
	Entities        []json.RawMessage      `json:"entities,omitempty"`
	EntityIDs       []string               `json:"entityIds,omitempty"`
	Relation        *RelationInput         `json:"relation,omitempty"`
	Dimension       *DimensionInput        `json:"dimension,omitempty"`
	DimensionID     string                 `json:"dimensionId,omitempty"`
	SourceDimension string                 `json:"sourceDimension,omitempty"`
	LabelPos        []*float64             `json:"labelPos,omitempty"`
	RestoreLabel    bool                   `json:"restoreLabel,omitempty"`
	Value           float64                `json:"value,omitempty"`
	IDA             string                 `json:"idA,omitempty"`
	IDB             string                 `json:"idB,omitempty"`
	Radius          float64                `json:"radius,omitempty"`
	D1              float64                `json:"d1,omitempty"`
	D2              *float64               `json:"d2,omitempty"`
	Distance        float64                `json:"distance,omitempty"`
	Bidirectional   bool                   `json:"bidirectional,omitempty"`
	AxisID          string                 `json:"axisId,omitempty"`
	Copy            *bool                  `json:"copy,omitempty"`
	Trail           [][]float64            `json:"trail,omitempty"`
	Dir1            []float64              `json:"dir1,omitempty"`
	Count1          int                    `json:"count1,omitempty"`
	Spacing1        float64                `json:"spacing1,omitempty"`
	Dir2            []float64              `json:"dir2,omitempty"`
	Count2          int                    `json:"count2,omitempty"`
	Spacing2        float64                `json:"spacing2,omitempty"`
	Center          []float64              `json:"center,omitempty"`
	Count           int                    `json:"count,omitempty"`
	AngleDeg        float64                `json:"angleDeg,omitempty"`
	// port-sketch3d: 3D sketch & 2D power tool args (accepted top-level or nested under params)
	Params       json.RawMessage           `json:"params,omitempty"`
	Op           string                    `json:"op,omitempty"`
	EntityID     string                    `json:"entityId,omitempty"`
	ConstraintID string                    `json:"constraintId,omitempty"`
	Point        []float64                 `json:"point,omitempty"`
	Text         *SketchTextInput          `json:"text,omitempty"`
	Transform    *cad.SketchTransformInput `json:"transform,omitempty"`
	Block        *SketchBlockInput         `json:"block,omitempty"`
	FullyDefine  *cad.FullyDefineOptions   `json:"fullyDefine,omitempty"`
	Entities3D   []Entity3DInput           `json:"entities3d,omitempty"`
	Constraint3D *Constraint3DInput        `json:"constraint3d,omitempty"`
}

func (a *mcpAdapter) inspectSketchProfile(id string, limit int) (*mcp.ToolResult, error) {
	r, err := a.svc.CheckSketchProfile(id)
	if err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	if len(r.Issues) > limit {
		r.Truncated = true
		r.TruncatedCount += len(r.Issues) - limit
		r.Issues = r.Issues[:limit]
	}
	return mcp.JSONResult(r), nil
}

func (a *mcpAdapter) handleSketch(_ context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	args, decodeRep, err := decodeSketchArgs(raw)
	if err != nil {
		return nil, err
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "sketch3d" && args.Op != "" {
		action = strings.ToLower(strings.TrimSpace(args.Op))
		if !strings.HasSuffix(action, "_3d") {
			action += "_3d"
		}
	}
	appendSketchWarns := func(res mcpMutationSummary) mcpMutationSummary {
		if len(decodeRep.Warnings) > 0 {
			res.Warnings = append(res.Warnings, decodeRep.Warnings...)
		}
		return res
	}
	sketchErr := func(err error) *mcp.ToolResult {
		a.svc.mu.Lock()
		t := a.svc.ws.activeTab()
		msg := appendDecodeWarningsToError(formatGuidanceErrorLocked(t, "sketch", action, err), decodeRep.Warnings)
		a.svc.mu.Unlock()
		return mcp.ErrorResult(msg)
	}
	sketchInvalidParams := func(format string, a ...any) error {
		msg := fmt.Sprintf(format, a...)
		msg = appendDecodeWarningsToError(msg, decodeRep.Warnings)
		if !strings.Contains(msg, "Example:") {
			msg += "\nExample: " + sketchActionExample(action)
		}
		return mcp.InvalidParamsError("%s", msg)
	}
	switch action {
	case "select_chain":
		var guard mcpRevisionGuard
		if err := json.Unmarshal(flattenMCPParams(raw), &guard); err != nil {
			return nil, sketchInvalidParams("bad docId or ifRevision")
		}
		a.svc.mu.Lock()
		t := a.svc.ws.activeTab()
		if conflict := guard.conflictLocked(t); conflict != nil {
			a.svc.mu.Unlock()
			return conflict, nil
		}
		report, err := args.chainReport(t)
		a.svc.mu.Unlock()
		if err != nil {
			return sketchErr(err), nil
		}
		if len(decodeRep.Warnings) > 0 {
			report["warnings"] = decodeRep.Warnings
		}
		return mcp.JSONResult(report), nil
	case "move":
		var guard mcpRevisionGuard
		if err := json.Unmarshal(flattenMCPParams(raw), &guard); err != nil {
			return nil, sketchInvalidParams("bad docId or ifRevision")
		}
		a.svc.mu.Lock()
		t := a.svc.ws.activeTab()
		if conflict := guard.conflictLocked(t); conflict != nil {
			a.svc.mu.Unlock()
			return conflict, nil
		}
		input, err := args.moveInput(t)
		if err != nil {
			a.svc.mu.Unlock()
			return sketchErr(err), nil
		}
		report := func(ent *cad.Entity, dof int) *mcp.ToolResult {
			return mcp.JSONResult(sketchMoveReport(input, ent, dof, args.Preview, decodeRep.Warnings))
		}
		if args.Preview {
			move, err := trialSketchMove(t, input, false)
			a.svc.mu.Unlock()
			if err != nil {
				return sketchErr(err), nil
			}
			return report(move.sketch.Entity(input.EntityID), move.solve.DOF), nil
		}
		a.svc.mu.Unlock()
		after, err := a.svc.CommitSketchMove(input)
		if err != nil {
			return sketchErr(err), nil
		}
		input.Revision = after.Revision
		for _, ent := range after.Sketch.Entities {
			if ent.ID == input.EntityID {
				return report(ent, after.Sketch.Dof), nil
			}
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil
	case "diagnose":
		a.svc.mu.Lock()
		t, err := a.svc.requirePartTab()
		var report map[string]any
		if err == nil {
			report, err = sketchDiagnostics(t, args)
		}
		a.svc.mu.Unlock()
		if err != nil {
			return sketchErr(err), nil
		}
		if len(decodeRep.Warnings) > 0 && report != nil {
			report["warnings"] = decodeRep.Warnings
		}
		return mcp.JSONResult(report), nil
	case "repair":
		a.svc.mu.Lock()
		t, err := a.svc.requirePartTab()
		var docID string
		var rev int
		if err == nil {
			docID, rev = t.id, t.sketchRev
			if args.SketchID != "" && args.SketchID != t.editID {
				err = fmt.Errorf("请先编辑指定的草图")
			}
		}
		a.svc.mu.Unlock()
		if err == nil {
			_, err = a.svc.ApplySketchRepair(args.Repairs, docID, rev)
		}
		if err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil
	case "repair_profile":
		var guard mcpRevisionGuard
		if err := json.Unmarshal(flattenMCPParams(raw), &guard); err != nil {
			return nil, sketchInvalidParams("bad docId or ifRevision")
		}
		a.svc.mu.Lock()
		t := a.svc.ws.activeTab()
		if conflict := guard.conflictLocked(t); conflict != nil {
			a.svc.mu.Unlock()
			return conflict, nil
		}
		id, rev, sk := t.id, t.rev, t.editID
		a.svc.mu.Unlock()
		if args.SketchID != "" {
			sk = args.SketchID
		}
		report, err := a.svc.RepairProfile(id, rev, sk, args.GapTolerance, args.Preview)
		if err != nil {
			return sketchErr(err), nil
		}
		report.Constraints = report.Constraints[:min(16, len(report.Constraints))]
		report.Construction = report.Construction[:min(16, len(report.Construction))]
		return mcp.JSONResult(map[string]any{"docId": id, "revision": report.Revision, "preview": args.Preview, "repair": report, "truncated": report.Joins > len(report.Constraints) || report.Duplicates > len(report.Construction), "warnings": decodeRep.Warnings}), nil
	case "check_profile":
		r, err := a.svc.CheckSketchProfile(args.SketchID)
		if err != nil {
			return sketchErr(err), nil
		}
		if len(r.Issues) > 16 {
			r.Truncated = true
			r.TruncatedCount += len(r.Issues) - 16
			r.Issues = r.Issues[:16]
		}
		if len(decodeRep.Warnings) > 0 {
			if rawBytes, mErr := json.Marshal(r); mErr == nil {
				var out map[string]any
				if uErr := json.Unmarshal(rawBytes, &out); uErr == nil && out != nil {
					out["warnings"] = decodeRep.Warnings
					return mcp.JSONResult(out), nil
				}
			}
		}
		return mcp.JSONResult(r), nil
	case "convert", "rebind", "detach":
		// Check the sketch, tab and revision under the same lock as the edit.
		var guard mcpRevisionGuard
		if err := json.Unmarshal(flattenMCPParams(raw), &guard); err != nil {
			return nil, sketchInvalidParams("bad docId or ifRevision")
		}
		a.svc.mu.Lock()
		t := a.svc.ws.activeTab()
		if conflict := guard.conflictLocked(t); conflict != nil {
			a.svc.mu.Unlock()
			return conflict, nil
		}
		if args.SketchID != "" && t.editID != args.SketchID {
			a.svc.mu.Unlock()
			return mcp.ErrorResult("Active sketch changed. Inspect sketches before converting."), nil
		}
		if action != "convert" {
			_, err := a.svc.changeSketchLocked("编辑转换引用", true, func(doc *cad.Document, sk *cad.Sketch, bodies []*cad.Mesh) (string, error) {
				return args.editProjection(doc, sk, bodies, action)
			})
			if err != nil {
				return sketchErr(err), nil
			}
			return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil
		}
		var created []string
		_, err := a.svc.changeSketchLocked("转换实体引用", false, func(doc *cad.Document, sk *cad.Sketch, bodies []*cad.Mesh) (string, error) {
			var err error
			created, err = args.projectSelection(doc, sk, bodies)
			return "", err
		})
		if err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(map[string]any{"createdIds": created, "summary": appendSketchWarns(a.mutationSummary(""))}), nil
	case "toggle_construction":
		if _, err := a.svc.ToggleConstruction(args.EntityIDs); err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil
	case "reattach":
		if _, err := a.svc.ReattachSketchSupport(args.SketchID, supportInput(args)); err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(args.SketchID))), nil
	case "begin":
		var sup SketchSupportInput
		if !args.Attach.IsEmpty() {
			a.svc.mu.Lock()
			t := a.svc.ws.activeTab()
			var doc *cad.Document
			var build *cad.BuildResult
			if t != nil {
				doc, build = t.partDoc, t.partBuild
			}
			fg, aerr := resolveAttachFaceLocked(doc, build, args.Attach, -1)
			a.svc.mu.Unlock()
			if aerr != nil {
				return sketchErr(aerr), nil
			}
			sup = SketchSupportInput{Kind: "face", ID: string(fg.ID), TopoID: string(fg.ID), Origin: fg.Origin, Normal: fg.Normal}
		} else if args.FaceTopoID != "" {
			a.svc.mu.Lock()
			t := a.svc.ws.activeTab()
			var build *cad.BuildResult
			if t != nil {
				build = t.partBuild
			}
			fg, ok := findFaceOnBodiesOrSurfaces(build, args.FaceTopoID, -1)
			a.svc.mu.Unlock()
			if !ok || !fg.Planar {
				return sketchErr(fmt.Errorf("faceTopoId %q not found or non-planar", args.FaceTopoID)), nil
			}
			sup = SketchSupportInput{Kind: "face", ID: string(fg.ID), TopoID: string(fg.ID), Origin: fg.Origin, Normal: fg.Normal}
		} else {
			p := normalizePlaneArg(args.Plane)
			if p == "" {
				p = "Front"
			}
			sup = SketchSupportInput{Kind: "standard", ID: p}
		}
		snap, err := a.svc.BeginSketchOnPlane(sup)
		if err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(snap.SketchID))), nil

	case "edit":
		if args.SketchID == "" {
			return nil, sketchInvalidParams("sketchId is required for action=edit")
		}
		snap, err := a.svc.EditSketch(args.SketchID)
		if err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(snap.SketchID))), nil

	case "finish":
		if _, err := a.svc.FinishSketch(); err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	case "cancel":
		a.svc.CancelSketch()
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	case "delete":
		if args.SketchID == "" {
			return nil, sketchInvalidParams("sketchId is required for action=delete")
		}
		if _, err := a.svc.ChangeHistory(cad.HistoryChange{Action: "delete", ID: args.SketchID, Kind: "sketch", Cascade: args.Cascade}, "", 0); err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	case "add_entities":
		if len(args.Entities) == 0 {
			return nil, sketchInvalidParams("entities array is required. Use inspect what=schema kind=sketch for pts, tangentArc and point or rectangle edge anchors.")
		}
		var guard mcpRevisionGuard
		if err := json.Unmarshal(flattenMCPParams(raw), &guard); err != nil {
			return nil, sketchInvalidParams("bad docId or ifRevision")
		}
		a.svc.mu.Lock()
		t := a.svc.ws.activeTab()
		if conflict := guard.conflictLocked(t); conflict != nil {
			a.svc.mu.Unlock()
			return conflict, nil
		}
		trial, created, err := trialMCPEntities(t, args)
		if err != nil {
			a.svc.mu.Unlock()
			return sketchErr(err), nil
		}
		t.pushUndo("添加草图实体")
		trial.apply(t)
		t.rev++
		t.sketchRev++
		t.syncDirty()
		t.last = "添加草图实体"
		summary := appendSketchWarns(a.mutationSummaryLocked(""))
		after := a.svc.unlockAndNotify(true)
		summary.Revision = after.Revision
		return mcp.JSONResult(map[string]any{"createdIds": created, "summary": summary, "dof": trial.solve.DOF, "solved": trial.solve.Solved}), nil
	case "add_relation", "add_dimension":
		if action == "add_relation" && args.Relation == nil {
			return nil, sketchInvalidParams("relation is required; use pointOnLine or pointOnCircle with requireTouch and an optional snapTolerance")
		}
		if action == "add_dimension" && args.Dimension == nil {
			return nil, sketchInvalidParams("dimension is required; arc dimensions use radius, diameter or arcLength with one arc ID in refs")
		}
		var guard mcpRevisionGuard
		if err := json.Unmarshal(flattenMCPParams(raw), &guard); err != nil {
			return nil, sketchInvalidParams("bad docId or ifRevision")
		}
		a.svc.mu.Lock()
		t, err := a.svc.requirePartTab()
		if err != nil {
			a.svc.mu.Unlock()
			return sketchErr(err), nil
		}
		if conflict := guard.conflictLocked(t); conflict != nil {
			a.svc.mu.Unlock()
			return conflict, nil
		}
		var id string
		var changed bool
		if args.SketchID != "" && args.SketchID != t.editID {
			err = fmt.Errorf("请先编辑指定的草图")
		} else if err = resolveSketchArgs(t.partDoc.Sketch(t.editID), &args); err == nil {
			if action == "add_relation" {
				id, changed, err = t.addRelation(*args.Relation)
			} else {
				id, changed, err = t.addDimension(*args.Dimension)
			}
		}
		if err != nil {
			a.svc.mu.Unlock()
			return sketchErr(err), nil
		}
		summary := appendSketchWarns(a.mutationSummaryLocked(id))
		if changed {
			summary.Revision = a.svc.unlockAndNotify(true).Revision
		} else {
			a.svc.mu.Unlock()
		}
		return mcp.JSONResult(summary), nil

	case "update_dimension":
		var guard mcpRevisionGuard
		if err := json.Unmarshal(flattenMCPParams(raw), &guard); err != nil {
			return nil, sketchInvalidParams("bad docId or ifRevision")
		}
		return a.updateDimension(args, guard, decodeRep.Warnings), nil

	case "fillet", "chamfer":
		a.svc.mu.Lock()
		t, err := a.svc.requirePartTab()
		var input SketchCornerInput
		if err == nil {
			err = resolveSketchArgs(t.partDoc.Sketch(t.editID), &args)
			input = args.cornerInput()
			input.DocID, input.Revision = t.id, t.rev
		}
		a.svc.mu.Unlock()
		if err != nil {
			return sketchErr(err), nil
		}
		snap, err := a.svc.ApplySketchCorner(input)
		if err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(snap.Created))), nil

	case "offset":
		if _, err := a.svc.OffsetSketch(args.EntityIDs, args.Distance, args.Bidirectional, false, false); err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	case "mirror":
		if len(args.EntityIDs) == 0 || args.AxisID == "" {
			return nil, sketchInvalidParams("mirror requires entityIds and axisId (line or centerline)")
		}
		a.svc.mu.Lock()
		t, err := a.svc.requirePartTab()
		if err != nil {
			a.svc.mu.Unlock()
			return sketchErr(err), nil
		}
		sk := t.partDoc.Sketch(t.editID)
		if sk == nil {
			a.svc.mu.Unlock()
			return sketchErr(fmt.Errorf("请先开始或编辑草图")), nil
		}
		ids, axisID, err := args.resolveMirrorRefs(sk)
		if err != nil {
			a.svc.mu.Unlock()
			return sketchErr(err), nil
		}
		if _, err := a.svc.mirrorSketchLocked(ids, axisID, args.Copy == nil || *args.Copy); err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	case "trim":
		trail, point, err := args.trimPoints()
		if err != nil {
			return nil, sketchInvalidParams("%s", err)
		}
		if args.EntityID != "" {
			_, err = a.svc.TrimEntityAt(args.EntityID, point)
		} else {
			_, err = a.svc.PowerTrim(trail)
		}
		if err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	case "pattern":
		if args.Count > 1 && args.AngleDeg != 0 {
			if _, err := a.svc.CircularSketchPattern(args.EntityIDs, parseVec2(args.Center), args.Count, args.AngleDeg); err != nil {
				return sketchErr(err), nil
			}
		} else {
			if _, err := a.svc.LinearSketchPattern(args.EntityIDs, parseVec2(args.Dir1), args.Count1, args.Spacing1, parseVec2(args.Dir2), args.Count2, args.Spacing2); err != nil {
				return sketchErr(err), nil
			}
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	case "delete_entities":
		a.svc.DeleteEntities(args.EntityIDs)
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	// port-sketch3d: 2D Sketch power tools
	case "add_text":
		if args.Text == nil {
			return nil, sketchInvalidParams("text object is required for action=add_text")
		}
		if _, err := a.svc.AddOrUpdateSketchText(*args.Text); err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	case "split":
		if args.EntityID == "" {
			return nil, sketchInvalidParams("entityId is required for action=split")
		}
		if _, err := a.svc.SplitSketchEntity(args.EntityID, parseVec2(args.Point)); err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	case "dynamic_mirror":
		if _, err := a.svc.SetDynamicMirror(args.AxisID); err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	case "transform":
		if args.Transform == nil {
			return nil, sketchInvalidParams("transform object is required for action=transform")
		}
		if _, err := a.svc.TransformSketchEntities(*args.Transform); err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	case "block":
		if args.Block == nil {
			return nil, sketchInvalidParams("block object is required for action=block")
		}
		if _, err := a.svc.SketchBlockOp(*args.Block); err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	case "fully_define":
		var opts cad.FullyDefineOptions
		if args.FullyDefine != nil {
			opts = *args.FullyDefine
		}
		if _, err := a.svc.FullyDefineSketch(opts); err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	// port-sketch3d: 3D Sketch actions
	case "begin_3d":
		snap, err := a.svc.BeginSketch3D()
		if err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(snap.Sketch3DID))), nil

	case "edit_3d":
		if args.SketchID == "" {
			return nil, sketchInvalidParams("sketchId is required for action=edit_3d")
		}
		snap, err := a.svc.EditSketch3D(args.SketchID)
		if err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(snap.Sketch3DID))), nil

	case "finish_3d":
		if _, err := a.svc.FinishSketch3D(); err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	case "cancel_3d":
		a.svc.CancelSketch3D()
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	case "delete_3d":
		if args.SketchID == "" {
			return nil, sketchInvalidParams("sketchId is required for action=delete_3d")
		}
		a.svc.DeleteSketch3D(args.SketchID)
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	case "add_entities_3d":
		if len(args.Entities3D) == 0 {
			return nil, sketchInvalidParams("entities3d array is required for action=add_entities_3d")
		}
		created := make([]string, 0, len(args.Entities3D))
		for _, ent := range args.Entities3D {
			snap, err := a.svc.AddEntity3D(ent, nil)
			if err != nil {
				return sketchErr(err), nil
			}
			created = append(created, snap.Created)
		}
		return mcp.JSONResult(map[string]any{"createdIds": created, "summary": appendSketchWarns(a.mutationSummary(""))}), nil

	case "add_constraint_3d":
		if args.Constraint3D == nil {
			return nil, sketchInvalidParams("constraint3d is required for action=add_constraint_3d")
		}
		snap, err := a.svc.AddConstraint3D(*args.Constraint3D)
		if err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(snap.Created))), nil

	case "update_dimension_3d":
		if args.DimensionID == "" {
			return nil, sketchInvalidParams("dimensionId is required for action=update_dimension_3d")
		}
		if _, err := a.svc.UpdateDimension3D(args.DimensionID, args.Value); err != nil {
			return sketchErr(err), nil
		}
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(args.DimensionID))), nil

	case "delete_entities_3d":
		a.svc.DeleteEntities3D(args.EntityIDs)
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	case "delete_constraint_3d":
		if args.ConstraintID == "" {
			return nil, sketchInvalidParams("constraintId is required for action=delete_constraint_3d")
		}
		a.svc.DeleteConstraint3D(args.ConstraintID)
		return mcp.JSONResult(appendSketchWarns(a.mutationSummary(""))), nil

	default:
		return nil, sketchInvalidParams("unknown sketch action %q", args.Action)
	}
}

func (a *mcpAdapter) execSketchLocked(t *docTab, args mcpSketchArgs) (string, error) {
	switch strings.ToLower(strings.TrimSpace(args.Action)) {
	case "move":
		if args.Preview {
			return "", fmt.Errorf("preview moves with sketch(action=move) outside build_part")
		}
		input, err := args.moveInput(t)
		if err != nil {
			return "", err
		}
		move, err := trialSketchMove(t, input, false)
		if err != nil {
			return "", err
		}
		move.apply(t)
		return input.EntityID, nil
	case "update_dimension":
		return applySketchDimension(t, args)
	case "fillet", "chamfer", "add_dimension", "add_relation", "repair", "repair_profile", "trim":
		return applySketchBatchEdit(t, args)
	case "convert", "detach", "rebind":
		if args.SketchID != "" && args.SketchID != t.editID {
			return "", fmt.Errorf("正在编辑的草图与 sketchId 不一致")
		}
		var bodies []*cad.Mesh
		if t.partBuild != nil {
			bodies = t.partBuild.Bodies
		}
		sk := t.partDoc.Sketch(t.editID)
		if sk == nil {
			return "", fmt.Errorf("请先编辑草图")
		}
		action := strings.ToLower(strings.TrimSpace(args.Action))
		if action == "convert" {
			_, err := args.projectSelection(t.partDoc, sk, bodies)
			return sk.ID, err
		}
		_, err := args.editProjection(t.partDoc, sk, bodies, action)
		return sk.ID, err
	case "toggle_construction":
		entities, err := constructionSelection(t.partDoc.Sketch(t.editID), args.EntityIDs)
		if err != nil {
			return "", err
		}
		toggleConstruction(entities)
		return "", nil
	case "reattach":
		trial, build, err := trialSketchSupport(t, args.SketchID, supportInput(args))
		if err != nil {
			return "", err
		}
		t.partDoc, t.partBuild = trial, build
		return args.SketchID, nil
	case "edit":
		if t.editID != "" || t.edit3DID != "" || t.dragSession != nil {
			return "", fmt.Errorf("请先结束当前草图或拖动操作")
		}
		return args.SketchID, stageExistingSketch(t, args.SketchID)
	case "begin":
		if t.editID != "" {
			return "", fmt.Errorf("请先结束当前草图")
		}
		pl, sup, supRef, err := a.resolvePlaneLocked(t, mcpPlaneSpec{Plane: args.Plane, Attach: args.Attach, FaceTopoID: args.FaceTopoID, Offset: args.Offset})
		if err != nil {
			return "", err
		}
		sk := createHiddenSketch(t.partDoc, "", sup, supRef, pl)
		sk.Hidden = false
		t.editID = sk.ID
		t.sketchSession = &sketchSession{id: sk.ID, isNew: true, beforeUndoLen: len(t.undo)}
		return sk.ID, nil
	case "add_entities":
		trial, _, err := trialMCPEntities(t, args)
		if err != nil {
			return "", err
		}
		trial.apply(t)
		return trial.sketch.ID, nil
	case "finish":
		if t.editID == "" {
			return "", fmt.Errorf("没有正在编辑的草图")
		}
		if args.SketchID != "" && args.SketchID != t.editID {
			return "", fmt.Errorf("正在编辑的草图与 sketchId 不一致")
		}
		return "", stageFinishedSketch(t)
	default:
		return "", fmt.Errorf("unsupported batch sketch action %q", args.Action)
	}
}

// --- 9. export ---

type mcpExportArgs struct {
	Drives       map[string]exchange.JointDrive `json:"drives,omitempty"`
	SkipReadback bool                           `json:"skipReadback,omitempty"`
	Render       json.RawMessage                `json:"render,omitempty"`
	Stock        *cad.WeldmentStockOptions      `json:"stock,omitempty"`
	mcpRevisionGuard
	BodyIndex   *int           `json:"bodyIndex,omitempty"`
	BodyIndices mcpBodyIndices `json:"bodyIndices,omitempty"`
	FrameID     string         `json:"frameId,omitempty"`
	Format      string         `json:"format"`
	Path        string         `json:"path"`
	SketchID    string         `json:"sketchId,omitempty"`
}

func (a *mcpAdapter) handleExport(ctx context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	raw = flattenMCPParams(raw)
	args, err := mcp.DecodeArgs[mcpExportArgs](raw)
	if err != nil {
		return nil, err
	}
	format := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(args.Format), "."))
	path := strings.TrimSpace(args.Path)
	if format == "" || path == "" {
		return nil, mcp.InvalidParamsError("format and path are required")
	}
	if len(args.Drives) > 0 && format != "mjcf" && format != "sdf" {
		return nil, mcp.InvalidParamsError("params.drives requires mjcf or sdf")
	}
	if args.SkipReadback && !allowsQuickExport(format) {
		return nil, mcp.InvalidParamsError("params.skipReadback requires step-exact or iges")
	}
	if format == "render" {
		if args.FrameID != "" || args.SketchID != "" || args.Stock != nil || args.BodyIndex != nil || args.BodyIndices != nil {
			return nil, mcp.InvalidParamsError("use params.render.only for render selection")
		}
		o := studio.DefaultOptions()
		if len(args.Render) > 0 {
			var settings struct {
				*studio.Options
				Presets map[string]string `json:"appearances"`
			}
			settings.Options = &o
			dec := json.NewDecoder(bytes.NewReader(args.Render))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&settings); err != nil {
				return nil, mcp.InvalidParamsError("params.render: %v", err)
			}
			o.Appearances = make(map[string]cad.MaterialSpec, len(settings.Presets))
			for id, preset := range settings.Presets {
				m, ok := cad.ExactMaterial(preset)
				if !ok {
					return nil, mcp.InvalidParamsError("unknown appearance %q", preset)
				}
				o.Appearances[id] = m
			}
		}
		a.svc.mu.Lock()
		t := a.svc.ws.activeTab()
		if conflict := args.conflictLocked(t); conflict != nil {
			a.svc.mu.Unlock()
			return conflict, nil
		}
		req := renderRequest{DocID: t.id, Revision: t.rev, Options: o}
		a.svc.mu.Unlock()
		if err := a.svc.renderImage(ctx, path, req); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(map[string]any{"docId": req.DocID, "revision": req.Revision, "path": path, "width": o.Width, "height": o.Height, "samples": o.Samples, "renderer": "cpu-raytrace"}), nil
	}
	if len(args.Render) > 0 {
		return nil, mcp.InvalidParamsError("params.render requires format=render")
	}

	indices, err := exactBodySelection(raw, args.BodyIndex, args.BodyIndices)
	if err != nil {
		return nil, err
	}
	a.svc.mu.Lock()
	active := a.svc.ws.activeTab()
	if conflict := args.conflictLocked(active); conflict != nil {
		a.svc.mu.Unlock()
		return conflict, nil
	}
	target := exportTarget{drives: args.Drives, frameID: args.FrameID, id: active.id, rev: active.rev, bodyIndices: indices, stock: args.Stock, skipReadback: args.SkipReadback}
	if err := target.checkFormat(format); err != nil {
		a.svc.mu.Unlock()
		return mcp.ErrorResult(err.Error()), nil
	}
	kind := active.kind
	explodeFactor := active.explodeFactor
	if target.frameID != "" && (kind != DocKindPart || format == "dxf") {
		a.svc.mu.Unlock()
		return mcp.ErrorResult("frameId requires a 3D part export"), nil
	}
	sketchID := strings.TrimSpace(args.SketchID)
	if format == "dxf" && kind == DocKindPart && sketchID == "" {
		t := a.svc.ws.activeTab()
		if t.editID != "" {
			sketchID = t.editID
		} else if t.partDoc != nil && len(t.partDoc.Sketches) > 0 {
			sketchID = t.partDoc.Sketches[len(t.partDoc.Sketches)-1].ID
		}
	}
	a.svc.mu.Unlock()

	var metrics any
	var verified, solids, sheets bool
	var revalidated, hiddenSolids int
	if err := validatePartExtension(format, path); err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	if isExactFormat(format) {
		report, err := a.svc.exportExactContext(ctx, format, path, target)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		metrics = compactExact(report)
		verified = report.Readback != nil
		revalidated = report.RevalidatedDefinitions
		hiddenSolids = report.HiddenSolidCount
		solids, sheets = report.Model.Solids > 0, report.Model.SurfaceFaces > 0
	} else if format == "cam-csv" {
		in, err := decodeCamInput(raw, true)
		if err != nil {
			return nil, err
		}
		d, err := a.svc.PreviewCamDiagram(*in.Transmission, in.Flip, in.RPM)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		if err := a.svc.exportCam(ctx, path, d, target); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
	} else if format == "dxf" && kind == DocKindPart {
		if sketchID == "" {
			return mcp.ErrorResult("no sketch available to export as DXF"), nil
		}
		if err := a.svc.ExportSketchDXFPath(sketchID, path); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
	} else {
		if err := a.svc.exportPathTo(format, path, target); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
	}

	fi, statErr := os.Stat(path)
	var size int64
	if statErr == nil {
		size = fi.Size()
	}
	response := map[string]any{"docId": target.id, "revision": target.rev, "docKind": kind, "path": path, "format": format, "bytes": size}
	if exchange.SimulationFormat(format) {
		describeSimulation(response, format)
	}
	if allowsQuickExport(format) {
		response["readbackVerified"] = verified
	}
	if exchange.IsSolidWorksFormat(format) {
		describeSolidWorksExport(response, path, solids, sheets, explodeFactor, hiddenSolids)
		if revalidated > 0 {
			response["revalidatedDefinitions"] = revalidated
		}
	}
	if args.FrameID != "" {
		response["frameId"] = args.FrameID
	}
	if metrics != nil {
		response["exact"] = metrics
	}
	return mcp.JSONResult(response), nil
}

// --- 10. assembly ---

type mcpAssemblyArgs struct {
	InferredOnly       bool                  `json:"inferredOnly,omitempty"`
	Transmission       json.RawMessage       `json:"transmission,omitempty"`
	Start              int                   `json:"start,omitempty"`
	Flexible           *bool                 `json:"flexible,omitempty"`
	Fastener           json.RawMessage       `json:"fastener,omitempty"`
	RequireExact       bool                  `json:"requireExact,omitempty"`
	ComponentIDs       []string              `json:"componentIds,omitempty"`
	Params             json.RawMessage       `json:"params,omitempty"`
	DocID              string                `json:"docId,omitempty"`
	Revision           int                   `json:"revision,omitempty"`
	IfRevision         *int                  `json:"ifRevision,omitempty"`
	Limit              int                   `json:"limit,omitempty"`
	ConfigurationID    *string               `json:"configurationId,omitempty"`
	Action             string                `json:"action"`
	PartDocIDs         []string              `json:"partDocIds,omitempty"`
	SourceDocID        string                `json:"sourceDocId,omitempty"`
	SourcePath         string                `json:"sourcePath,omitempty"`
	PresetKind         string                `json:"presetKind,omitempty"`
	Name               string                `json:"name,omitempty"`
	ComponentID        string                `json:"componentId,omitempty"`
	Pos                []float64             `json:"pos,omitempty"`
	Position           []float64             `json:"position,omitempty"`
	RotEulerDeg        []float64             `json:"rotEulerDeg,omitempty"`
	Delta              []float64             `json:"delta,omitempty"`
	Fixed              bool                  `json:"fixed,omitempty"`
	MateID             string                `json:"mateId,omitempty"`
	Driver             string                `json:"driver,omitempty"`
	MateKind           string                `json:"mateKind,omitempty"`
	RefA               *cad.MateRef          `json:"refA,omitempty"`
	RefB               *cad.MateRef          `json:"refB,omitempty"`
	RefC               *cad.MateRef          `json:"refC,omitempty"`
	RefD               *cad.MateRef          `json:"refD,omitempty"`
	Alignment          string                `json:"alignment,omitempty"`
	Value              *float64              `json:"value,omitempty"`
	Flip               bool                  `json:"flip,omitempty"`
	LockRotation       bool                  `json:"lockRotation,omitempty"`
	Pattern            *cad.ComponentPattern `json:"pattern,omitempty"`
	ExplodeName        string                `json:"explodeName,omitempty"`
	ExplodeViewID      string                `json:"explodeViewId,omitempty"`
	ExplodeFactor      *float64              `json:"explodeFactor,omitempty"`
	ExplodeStep        *cad.ExplodeStep      `json:"explodeStep,omitempty"`
	IncludeCoincidence bool                  `json:"includeCoincidence,omitempty"`
	// port-assembly-ext
	MinValue        float64                     `json:"minValue,omitempty"`
	MaxValue        float64                     `json:"maxValue,omitempty"`
	Ratio           float64                     `json:"ratio,omitempty"`
	RatioA          float64                     `json:"ratioA,omitempty"`
	RatioB          float64                     `json:"ratioB,omitempty"`
	Reverse         bool                        `json:"reverse,omitempty"`
	SlotLength      float64                     `json:"slotLength,omitempty"`
	SlotMode        string                      `json:"slotMode,omitempty"`
	UseAngleLimits  bool                        `json:"useAngleLimits,omitempty"`
	MateParams      *MateInput                  `json:"mateParams,omitempty"`
	Mirror          *cad.MirrorComponentOptions `json:"mirror,omitempty"`
	ReattachMates   bool                        `json:"reattachMates,omitempty"`
	CopyWithMates   *cad.CopyWithMatesOptions   `json:"copyWithMates,omitempty"`
	AssemblyFeature json.RawMessage             `json:"assemblyFeature,omitempty"`
	FeatureID       string                      `json:"featureId,omitempty"`
	MinClearance    float64                     `json:"minClearance,omitempty"`
	IgnoreTouching  bool                        `json:"ignoreTouching,omitempty"`
	MaxDeviation    float64                     `json:"maxDeviation,omitempty"`
	AlignedTol      float64                     `json:"alignedTol,omitempty"`
	AngleTolDeg     float64                     `json:"angleTolDeg,omitempty"`
	CheckOpts       *mcpAssemblyCheckOpts       `json:"checkOpts,omitempty"`
	Toolbox         *cad.ToolboxSpec            `json:"toolbox,omitempty"`
}

// port-assembly-ext
type mcpAssemblyCheckOpts struct {
	MinClearance   float64 `json:"minClearance,omitempty"`
	IgnoreTouching bool    `json:"ignoreTouching,omitempty"`
	MaxDeviation   float64 `json:"maxDeviation,omitempty"`
	AlignedTol     float64 `json:"alignedTol,omitempty"`
	AngleTolDeg    float64 `json:"angleTolDeg,omitempty"`
}

func (a *mcpAdapter) handleAssembly(ctx context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	flat, err := normalizeNestedVectors(flattenMCPParams(raw), 3, map[string][]string{
		"pattern": {"axisOrigin", "axisDir", "dir1", "dir2"},
		"refA":    {"localPoint", "localNormal", "localAxis"}, "refB": {"localPoint", "localNormal", "localAxis"},
		"refC": {"localPoint", "localNormal", "localAxis"}, "refD": {"localPoint", "localNormal", "localAxis"},
		"explodeStep": {"direction"},
	})
	if err != nil {
		return nil, err
	}
	args, err := mcp.DecodeArgs[mcpAssemblyArgs](flat)
	if err != nil {
		return nil, err
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if args.IfRevision != nil {
		if *args.IfRevision <= 0 {
			return nil, mcp.InvalidParamsError("ifRevision must be positive")
		}
		if args.Revision > 0 && args.Revision != *args.IfRevision {
			return nil, mcp.InvalidParamsError("revision and ifRevision disagree")
		}
		args.Revision = *args.IfRevision
	}
	if args.Revision < 0 {
		return nil, mcp.InvalidParamsError("revision must be positive")
	}
	if (args.DocID != "" || args.Revision > 0) && action != "create_from_parts" {
		a.svc.mu.Lock()
		active := a.svc.ws.activeTab()
		actualID, actualRev := "", 0
		if active != nil {
			actualID, actualRev = active.id, active.rev
		}
		a.svc.mu.Unlock()
		if args.DocID != "" && actualID != args.DocID || args.Revision > 0 && actualRev != args.Revision {
			return mcp.JSONErrorResult("revision_conflict", "Use the current assembly docId and revision. Switch documents with workspace action=switch.", map[string]any{"docId": args.DocID, "activeDocId": actualID, "actualRevision": actualRev}), nil
		}
	}
	if action == "insert" {
		_, report, _ := mcp.DecodeArgsWithReport[mcpAssemblyArgs](flat, mcp.DecodeOptions{IgnoreKeys: []string{"params"}})
		if len(report.UnknownFields) > 0 {
			return nil, mcp.InvalidParamsError("unknown assembly insert field(s): %s. Use pos or position:[x,y,z] for the absolute insertion position; use action=move with delta for a translation", strings.Join(report.UnknownFields, ", "))
		}
	}
	if action == "open_part" {
		if args.DocID == "" || args.Revision <= 0 || args.ComponentID == "" {
			return nil, mcp.InvalidParamsError("open_part requires docId, revision and componentId")
		}
		state, err := a.svc.openComponentPart(args.ComponentID, args.DocID, args.Revision)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		part := map[string]any{"docId": state.DocID, "revision": state.Revision, "docType": state.DocType, "title": state.Title, "features": len(state.Features), "sketches": len(state.Sketches), "exactReady": state.ExactReadiness != nil && state.ExactReadiness.Ready}
		if state.Imported != nil && state.Imported.Metrics.SurfaceFaces > 0 {
			part["importedSurfaceFaces"] = state.Imported.Metrics.SurfaceFaces
		}
		return mcp.JSONResult(part), nil
	}
	if action == "infer_features" {
		state, err := a.svc.inferAssemblyFeatures(ctx, args.DocID, args.Revision, args.InferredOnly)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		out := inferredAssemblySummary(state)
		if out["pairedTurnInstances"] == 0 {
			delete(out, "pairedTurnInstances")
		}
		if out["fittedBearingInstances"] != 0 {
			out["bearingGeometry"] = "singleSolid"
		}
		if args.InferredOnly {
			out["inferredOnly"] = true
		}
		return mcp.JSONResult(out), nil
	}
	if action == "motion_study" {
		return a.motionStudy(ctx, flat, args)
	}
	if action == "cam_curve" {
		return a.camCurve(flat)
	}
	if action == "linear_travel" {
		opts, err := args.travelOptions(flat)
		if err != nil {
			return nil, err
		}
		r, err := a.svc.ScanLinearTravel(ctx, opts, args.DocID, args.Revision)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(r), nil
	}
	if len(args.Fastener) > 0 && (action == "toolbox_catalog" || action == "insert_toolbox") {
		return a.smartFastenerTool(args, action == "insert_toolbox")
	}
	if action == "generate_bom" {
		return a.generateBOM(ctx, args)
	}
	if args.RequireExact && (action == "mass" || action == "clearance" || action == "interference") {
		if action == "mass" {
			r, err := a.svc.InspectAssemblyExact(args.ComponentIDs, args.DocID, args.Revision)
			if err != nil {
				return mcp.ErrorResult(err.Error()), nil
			}
			mp := r.MassProperties
			out := assemblyMassFields("occt", r.Instances, r.Model.Volume, r.Model.Area, mp.Mass, mp.CenterOfMass)
			out["kernel"] = r.Kernel
			out["inertiaCom"], out["inertiaOrigin"] = mp.InertiaCOM, mp.InertiaOrig
			return mcp.JSONResult(out), nil
		}
		opts := cad.ClearanceOptions{ComponentIDs: args.ComponentIDs, MinClearance: args.MinClearance, IgnoreTouching: args.IgnoreTouching}
		if args.CheckOpts != nil {
			if args.CheckOpts.MinClearance != 0 {
				opts.MinClearance = args.CheckOpts.MinClearance
			}
			opts.IgnoreTouching = opts.IgnoreTouching || args.CheckOpts.IgnoreTouching
		}
		if action == "interference" {
			opts.MinClearance = 0
			opts.IgnoreTouching = opts.IgnoreTouching || !args.IncludeCoincidence
		} else if opts.MinClearance == 0 {
			opts.MinClearance = 2
		}
		r, err := a.svc.CheckAssemblyExact(opts, min(args.Limit, 64), args.DocID, args.Revision)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(r), nil
	}
	switch action {
	case "create_from_parts":
		snap, err := a.svc.CreateAssemblyFromOpenParts(args.PartDocIDs)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.DocID)), nil

	case "insert":
		if len(args.Pos) > 0 && len(args.Position) > 0 {
			return nil, mcp.InvalidParamsError("supply pos or position, not both")
		}
		insertPos := args.Pos
		if len(args.Position) > 0 {
			insertPos = args.Position
		}
		if len(insertPos) != 0 && len(insertPos) != 3 {
			return nil, mcp.InvalidParamsError("insert pos/position requires [x,y,z] in mm")
		}
		in := InsertComponentInput{
			SourceDocID: args.SourceDocID,
			SourcePath:  args.SourcePath,
			PresetKind:  args.PresetKind,
			Name:        args.Name,
			Pos:         parseVec3(insertPos),
			HasPos:      len(insertPos) == 3,
			Fixed:       args.Fixed,
		}
		if args.ConfigurationID != nil {
			in.ConfigurationID = *args.ConfigurationID
		}
		if args.Flexible != nil {
			in.Flexible = *args.Flexible
		}
		snap, err := a.svc.insertComponentGuarded(in, args.DocID, args.Revision)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "flexible":
		if args.DocID == "" || args.Revision <= 0 || args.ComponentID == "" || args.Flexible == nil {
			return nil, mcp.InvalidParamsError("flexible requires componentId, params.flexible, docId and revision from assembly.inspect")
		}
		if _, err := a.svc.SetComponentFlexible(args.ComponentID, *args.Flexible, args.DocID, args.Revision); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.ComponentID)), nil
	case "refresh":
		if args.DocID == "" || args.Revision <= 0 {
			return nil, mcp.InvalidParamsError("refresh requires docId and revision from assembly.inspect")
		}
		if _, err := a.svc.RefreshSubassembly(args.ComponentID, args.DocID, args.Revision); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.ComponentID)), nil

	case "properties":
		var patch cad.ComponentPropertyPatch
		decoder := json.NewDecoder(bytes.NewReader(args.Params))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&patch); err != nil || patch.IsEmpty() {
			return nil, mcp.InvalidParamsError("params requires material, density, description, color, transparent or excludeFromBom")
		}
		snap, err := a.svc.SetComponentProperties(args.ComponentID, patch, args.DocID, args.Revision)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		result := map[string]any{"docId": snap.DocID, "componentId": args.ComponentID, "revision": snap.Revision, "changed": snap.Revision != args.Revision}
		if patch.ExcludeFromBOM != nil {
			result["excludeFromBom"] = *patch.ExcludeFromBOM
		}
		return mcp.JSONResult(result), nil

	case "set_configuration":
		if args.ConfigurationID == nil {
			return nil, mcp.InvalidParamsError("provide configurationId, or empty string to follow source")
		}
		if _, err := a.svc.SetComponentConfiguration(args.ComponentID, *args.ConfigurationID, args.DocID, args.Revision); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.ComponentID)), nil

	case "remove":
		if _, err := a.svc.RemoveComponent(args.ComponentID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "transform":
		q := cad.IdentityQuat()
		if len(args.RotEulerDeg) == 3 {
			qx := cad.QuatFromAxisAngle(cad.V3(1, 0, 0), args.RotEulerDeg[0]*math.Pi/180)
			qy := cad.QuatFromAxisAngle(cad.V3(0, 1, 0), args.RotEulerDeg[1]*math.Pi/180)
			qz := cad.QuatFromAxisAngle(cad.V3(0, 0, 1), args.RotEulerDeg[2]*math.Pi/180)
			q = qz.Mul(qy).Mul(qx).Normalize()
		}
		if _, err := a.svc.SetComponentTransform(args.ComponentID, parseVec3(args.Pos), q); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.ComponentID)), nil

	case "move":
		d := parseVec3(args.Delta)
		if len(args.Delta) == 0 && len(args.Pos) == 3 {
			d = parseVec3(args.Pos)
		}
		if _, err := a.svc.MoveComponentDelta(args.ComponentID, d.X, d.Y, d.Z); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.ComponentID)), nil

	case "rotate":
		r := parseVec3(args.RotEulerDeg)
		if len(args.RotEulerDeg) == 0 && len(args.Delta) == 3 {
			r = parseVec3(args.Delta)
		}
		if _, err := a.svc.RotateComponentDelta(args.ComponentID, r.X, r.Y, r.Z); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.ComponentID)), nil

	case "fix":
		if _, err := a.svc.ToggleComponentFixed(args.ComponentID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.ComponentID)), nil

	case "suppress":
		if _, err := a.svc.ToggleComponentSuppress(args.ComponentID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.ComponentID)), nil

	case "drive_mate":
		if args.Value == nil {
			return nil, mcp.InvalidParamsError("drive_mate requires value")
		}
		snap, err := a.svc.DriveMate(args.MateID, args.Driver, *args.Value, args.DocID, args.Revision)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(compactDriveResult(snap, args.MateID)), nil

	case "repair_mate":
		if _, err := a.svc.RepairMate(args.MateID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.MateID)), nil
	case "mate", "update_mate":
		in, err := args.mateInput()
		if err != nil {
			return nil, err
		}
		createdID := args.MateID
		if strings.EqualFold(strings.TrimSpace(args.Action), "mate") {
			var snap Snapshot
			snap, err = a.svc.AddMate(in)
			createdID = snap.Created
		} else {
			_, err = a.svc.UpdateMate(args.MateID, in)
		}
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(createdID)), nil

	case "delete_mate":
		if _, err := a.svc.DeleteMate(args.MateID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "pattern":
		if args.Pattern == nil {
			return nil, mcp.InvalidParamsError("pattern is required")
		}
		if args.Pattern.Kind != "" && args.Pattern.Kind != "linear" && args.Pattern.Kind != "circular" && args.Pattern.Kind != "pattern_driven" {
			return nil, mcp.InvalidParamsError("use pattern.kind=linear, circular or pattern_driven")
		}
		snap, err := a.svc.addComponentPatternGuarded(*args.Pattern, args.DocID, args.Revision)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "explode":
		if args.ExplodeStep != nil && args.ExplodeViewID != "" {
			if _, err := a.svc.AddExplodeStep(args.ExplodeViewID, *args.ExplodeStep); err != nil {
				return mcp.ErrorResult(err.Error()), nil
			}
			return mcp.JSONResult(a.mutationSummary(args.ExplodeViewID)), nil
		}
		if args.ExplodeFactor != nil {
			if args.ExplodeViewID != "" {
				if _, err := a.svc.SetActiveExplodedView(args.ExplodeViewID, *args.ExplodeFactor); err != nil {
					return mcp.ErrorResult(err.Error()), nil
				}
			} else {
				if _, err := a.svc.SetExplodeFactor(*args.ExplodeFactor); err != nil {
					return mcp.ErrorResult(err.Error()), nil
				}
			}
			return mcp.JSONResult(a.mutationSummary(args.ExplodeViewID)), nil
		}
		snap, err := a.svc.AddExplodedView(args.ExplodeName)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "interference":
		iv, err := a.svc.DetectInterference(args.IncludeCoincidence)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		pairs := make([]map[string]any, 0, len(iv.Pairs))
		for _, p := range iv.Pairs {
			pairs = append(pairs, map[string]any{
				"compA":    p.CompA,
				"compB":    p.CompB,
				"nameA":    p.NameA,
				"nameB":    p.NameB,
				"severity": p.Severity,
				"volume":   round4(p.Volume),
				"centroid": vec3Arr(p.Centroid),
			})
		}
		return mcp.JSONResult(map[string]any{
			"hasInterference": iv.HasInterference,
			"kernel":          "mesh",
			"totalVolume":     round4(iv.TotalVolume),
			"pairs":           pairs,
			"summary":         iv.Summary,
		}), nil

	case "mass":
		mp, err := a.svc.AssemblyMassProperties()
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		out := assemblyMassFields("mesh", mp.ComponentCount, mp.Volume, mp.Area, mp.Mass, mp.CenterOfMass)
		out["boundsMin"], out["boundsMax"] = measurementXYZ(mp.BoundsMin), measurementXYZ(mp.BoundsMax)
		return mcp.JSONResult(out), nil

	// port-assembly-ext
	case "mirror":
		opts := args.Mirror
		if opts == nil && len(args.Params) > 0 {
			var pOpts cad.MirrorComponentOptions
			if err := json.Unmarshal(args.Params, &pOpts); err == nil && len(pOpts.SourceCompIDs) > 0 {
				opts = &pOpts
			}
		}
		if opts == nil {
			return nil, mcp.InvalidParamsError("mirror options are required")
		}
		snap, err := a.svc.MirrorComponent(*opts)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "replace":
		in := ReplaceComponentInput{
			CompID:        args.ComponentID,
			SourceDocID:   args.SourceDocID,
			SourcePath:    args.SourcePath,
			PresetKind:    args.PresetKind,
			ToolboxSpec:   args.Toolbox,
			Name:          args.Name,
			ReattachMates: args.ReattachMates,
		}
		if args.ConfigurationID != nil {
			in.ConfigurationID = *args.ConfigurationID
		}
		if len(args.Params) > 0 {
			var pIn ReplaceComponentInput
			if err := json.Unmarshal(args.Params, &pIn); err == nil {
				if in.CompID == "" {
					in.CompID = pIn.CompID
				}
				if in.SourceDocID == "" {
					in.SourceDocID = pIn.SourceDocID
				}
				if in.SourcePath == "" {
					in.SourcePath = pIn.SourcePath
				}
				if in.PresetKind == "" {
					in.PresetKind = pIn.PresetKind
				}
				if in.ToolboxSpec == nil {
					in.ToolboxSpec = pIn.ToolboxSpec
				}
				if in.Name == "" {
					in.Name = pIn.Name
				}
				if in.ConfigurationID == "" {
					in.ConfigurationID = pIn.ConfigurationID
				}
				if !in.ReattachMates {
					in.ReattachMates = pIn.ReattachMates
				}
			}
		}
		res, err := a.svc.ReplaceComponent(in)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(map[string]any{
			"componentId":      res.CompID,
			"preservedMateIds": res.PreservedMateIDs,
			"repairedMateIds":  res.RepairedMateIDs,
			"brokenMateIds":    res.BrokenMateIDs,
		}), nil

	case "copy_with_mates":
		opts := args.CopyWithMates
		if opts == nil && len(args.Params) > 0 {
			var pOpts cad.CopyWithMatesOptions
			if err := json.Unmarshal(args.Params, &pOpts); err == nil && pOpts.SourceCompID != "" {
				opts = &pOpts
			}
		}
		if opts == nil {
			return nil, mcp.InvalidParamsError("copyWithMates options are required")
		}
		snap, err := a.svc.CopyWithMates(*opts)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "assembly_cut", "assembly_hole_series":
		in, docID, rev, fail := a.assemblyFeatureEdit(args, raw)
		if fail != nil {
			return fail, nil
		}
		snap, err := a.svc.applyAssemblyFeature(args.FeatureID, in, docID, rev)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "delete_assembly_feature":
		fid := args.FeatureID
		if fid == "" && len(args.Params) > 0 {
			var p struct {
				FeatureID string `json:"featureId"`
			}
			if err := json.Unmarshal(args.Params, &p); err == nil {
				fid = p.FeatureID
			}
		}
		if _, err := a.svc.DeleteAssemblyFeature(fid); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "suppress_assembly_feature":
		fid := args.FeatureID
		if fid == "" && len(args.Params) > 0 {
			var p struct {
				FeatureID string `json:"featureId"`
			}
			if err := json.Unmarshal(args.Params, &p); err == nil {
				fid = p.FeatureID
			}
		}
		if _, err := a.svc.ToggleAssemblyFeatureSuppress(fid); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(fid)), nil

	case "clearance":
		cOpts := cad.ClearanceOptions{
			MinClearance:   args.MinClearance,
			IgnoreTouching: args.IgnoreTouching,
		}
		if args.CheckOpts != nil {
			if args.CheckOpts.MinClearance > 0 {
				cOpts.MinClearance = args.CheckOpts.MinClearance
			}
			if args.CheckOpts.IgnoreTouching {
				cOpts.IgnoreTouching = true
			}
		}
		if len(args.Params) > 0 {
			var pOpts cad.ClearanceOptions
			if err := json.Unmarshal(args.Params, &pOpts); err == nil {
				if pOpts.MinClearance > 0 {
					cOpts.MinClearance = pOpts.MinClearance
				}
				if pOpts.IgnoreTouching {
					cOpts.IgnoreTouching = true
				}
				if len(pOpts.ComponentIDs) > 0 {
					cOpts.ComponentIDs = pOpts.ComponentIDs
				}
			}
		}
		res, err := a.svc.CheckAssemblyClearance(cOpts)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		pairs := make([]map[string]any, 0, len(res.Pairs))
		for _, p := range res.Pairs {
			pairs = append(pairs, map[string]any{
				"compA":    p.CompA,
				"compB":    p.CompB,
				"nameA":    p.NameA,
				"nameB":    p.NameB,
				"distance": round4(p.Distance),
				"pointA":   vec3Arr(p.PointA),
				"pointB":   vec3Arr(p.PointB),
				"status":   p.Status,
			})
		}
		return mcp.JSONResult(map[string]any{
			"threshold":      round4(res.Threshold),
			"minDistance":    round4(res.MinDistance),
			"violationCount": res.ViolationCount,
			"pairs":          pairs,
			"summary":        res.Summary,
		}), nil

	case "hole_alignment":
		hOpts := cad.HoleAlignmentOptions{
			MaxDeviation: args.MaxDeviation,
			AlignedTol:   args.AlignedTol,
			AngleTolDeg:  args.AngleTolDeg,
		}
		if args.CheckOpts != nil {
			if args.CheckOpts.MaxDeviation > 0 {
				hOpts.MaxDeviation = args.CheckOpts.MaxDeviation
			}
			if args.CheckOpts.AlignedTol > 0 {
				hOpts.AlignedTol = args.CheckOpts.AlignedTol
			}
			if args.CheckOpts.AngleTolDeg > 0 {
				hOpts.AngleTolDeg = args.CheckOpts.AngleTolDeg
			}
		}
		if len(args.Params) > 0 {
			var pOpts cad.HoleAlignmentOptions
			if err := json.Unmarshal(args.Params, &pOpts); err == nil {
				if pOpts.MaxDeviation > 0 {
					hOpts.MaxDeviation = pOpts.MaxDeviation
				}
				if pOpts.AlignedTol > 0 {
					hOpts.AlignedTol = pOpts.AlignedTol
				}
				if pOpts.AngleTolDeg > 0 {
					hOpts.AngleTolDeg = pOpts.AngleTolDeg
				}
			}
		}
		res, err := a.svc.CheckHoleAlignment(hOpts)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		pairs := make([]map[string]any, 0, len(res.Pairs))
		for _, p := range res.Pairs {
			pairs = append(pairs, map[string]any{
				"compA":        p.CompA,
				"compB":        p.CompB,
				"nameA":        p.NameA,
				"nameB":        p.NameB,
				"diameterA":    round4(p.DiameterA),
				"diameterB":    round4(p.DiameterB),
				"misalignment": round4(p.Misalignment),
				"angleDiffDeg": round4(p.AngleDiffDeg),
				"pointA":       vec3Arr(p.PointA),
				"pointB":       vec3Arr(p.PointB),
				"status":       p.Status,
			})
		}
		return mcp.JSONResult(map[string]any{
			"maxDeviation":    round4(res.MaxDeviation),
			"alignedCount":    res.AlignedCount,
			"misalignedCount": res.MisalignedCount,
			"pairs":           pairs,
			"summary":         res.Summary,
		}), nil

	case "toolbox_catalog":
		return mcp.JSONResult(map[string]any{
			"catalog": a.svc.ToolboxCatalog(),
		}), nil

	case "insert_toolbox":
		tb := args.Toolbox
		if tb == nil && len(args.Params) > 0 {
			var pSpec cad.ToolboxSpec
			if err := json.Unmarshal(args.Params, &pSpec); err == nil && pSpec.Kind != "" {
				tb = &pSpec
			}
		}
		if tb == nil {
			return nil, mcp.InvalidParamsError("toolbox spec is required")
		}
		snap, err := a.svc.InsertToolboxComponent(InsertToolboxInput{
			Spec:   *tb,
			Pos:    parseVec3(args.Pos),
			HasPos: len(args.Pos) == 3,
			Fixed:  args.Fixed,
			Name:   args.Name,
		})
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "inspect":
		if args.Start < 0 || args.Limit < 0 {
			return nil, mcp.InvalidParamsError("assembly inspect requires nonnegative start and limit")
		}
		a.svc.mu.Lock()
		t, rerr := a.svc.requireAssemblyTab()
		if rerr != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(rerr.Error()), nil
		}
		if args.DocID != "" && args.DocID != t.id || args.Revision != 0 && args.Revision != t.rev {
			a.svc.mu.Unlock()
			return mcp.ErrorResult("revision conflict: inspect assembly again"), nil
		}
		if args.FeatureID != "" {
			f := t.asmDoc.AssemblyFeatureByID(args.FeatureID)
			if f == nil {
				a.svc.mu.Unlock()
				return mcp.ErrorResult("unknown assembly feature"), nil
			}
			out := compactAssemblyFeature(t, f, true)
			a.svc.mu.Unlock()
			return mcp.JSONResult(out), nil
		}
		if args.ComponentID != "" {
			out, err := compactAssemblyTarget(t, args.ComponentID, args.Start, args.Limit)
			a.svc.mu.Unlock()
			if err != nil {
				return mcp.ErrorResult(err.Error()), nil
			}
			return mcp.JSONResult(out), nil
		}
		out := a.compactAssemblyLocked(t, args.Start, args.Limit)
		a.svc.mu.Unlock()
		return mcp.JSONResult(out), nil

	default:
		return nil, mcp.InvalidParamsError("unknown assembly action %q", args.Action)
	}
}

// A shared offset pages ordered collections independently. Clamp
// before adding the page length so a very large client offset cannot overflow.
func compactPage[T any](items []T, start, limit int) []T {
	start = min(start, len(items))
	return items[start : start+min(limit, len(items)-start)]
}

func compactPageInfo(out map[string]any, start, limit, total int) {
	out["start"] = start
	if total-start > limit {
		out["nextStart"] = start + limit
	}
}

func (a *mcpAdapter) compactAssemblyLocked(t *docTab, start, limit int) map[string]any {
	if t == nil || t.asmDoc == nil {
		return map[string]any{}
	}
	if limit <= 0 || limit > 64 {
		limit = 64
	}
	counts := map[string]int{}
	var instances []string
	if t.asmBuild != nil {
		for _, l := range t.asmBuild.Components {
			if l.OwnerID != "" {
				counts[l.OwnerID]++
			}
		}
		for _, root := range t.asmBuild.Roots {
			if root.IsPattern && len(instances) < 32 {
				instances = append(instances, root.Comp.ID)
			}
		}
	}
	components := compactPage(t.asmDoc.Components, start, limit)
	comps := make([]map[string]any, 0, len(components))
	for _, c := range components {
		item := map[string]any{
			"id":         c.ID,
			"name":       c.Name,
			"partName":   c.PartName,
			"pos":        vec3Arr(c.Pose.Pos),
			"fixed":      c.Fixed,
			"suppressed": c.Suppressed,
		}
		addAssemblyStyle(item, c, false)
		if t.explodeFactor > 0 && t.asmDoc.ActiveExplodeID != "" && !c.Suppressed {
			display := t.asmDoc.ExplodedPose(c.ID, t.explodeFactor)
			item["displayPos"] = vec3Arr(display.Pos)
		}
		if c.EmbeddedAssembly != nil {
			item["rigid"], item["leafCount"] = !c.Flexible, counts[c.ID]
			if c.Flexible {
				item["flexible"] = true
			}
		}
		// port-assembly-ext
		if c.Mirrored {
			item["mirrored"] = true
		}
		if c.ToolboxSpec != nil {
			tbCopy := *c.ToolboxSpec
			item["toolbox"] = tbCopy
		}
		if t.asmBuild != nil {
			if bc, ok := t.asmBuild.ByID[c.ID]; ok && bc != nil {
				item["volume"] = round4(bc.Volume)
				addConfigurationSummary(item, bc)
			}
			if dof, ok := t.asmBuild.Solve.CompDOF[c.ID]; ok {
				item["dofStatus"] = dof.Status
				item["remainingDof"] = dof.RemainingDOF
				if _, _, ok := t.dragAxis(c.ID); ok {
					item["rotation"] = c.Pose.Rot
				}
			}
		}
		comps = append(comps, item)
	}
	pageMates := compactPage(t.asmDoc.Mates, start, limit)
	mates := make([]map[string]any, 0, len(pageMates))
	for _, m := range pageMates {
		item := map[string]any{
			"id":         m.ID,
			"name":       m.Name,
			"kind":       string(m.Kind),
			"compA":      m.RefA.ComponentID,
			"compB":      m.RefB.ComponentID,
			"value":      round4(m.Value),
			"suppressed": m.Suppressed,
		}
		if m.RefA.SubPath != "" {
			item["subPathA"] = m.RefA.SubPath
		}
		if m.RefB.SubPath != "" {
			item["subPathB"] = m.RefB.SubPath
		}
		if m.Kind == cad.MateWidth && m.RefC != nil && m.RefD != nil &&
			m.RefC.ComponentID == m.RefA.ComponentID && m.RefC.SubPath == m.RefA.SubPath &&
			m.RefD.ComponentID == m.RefB.ComponentID && m.RefD.SubPath == m.RefB.SubPath &&
			m.RefA.TopoID != "" && m.RefB.TopoID != "" && m.RefC.TopoID != "" && m.RefD.TopoID != "" {
			item["widthFaces"] = [2][2]cad.TopoID{{m.RefA.TopoID, m.RefC.TopoID}, {m.RefB.TopoID, m.RefD.TopoID}}
		}
		if t.asmBuild != nil {
			item["status"] = t.asmBuild.Solve.MateStates[m.ID].Status
		}
		if m.Error != "" {
			item["error"] = m.Error
		}
		if m.Kind.IsLimit() {
			addMateTravel(item, t.asmDoc, m)
		}
		if m.Kind.Mechanical() {
			item["flip"] = m.Flip
			item["value"] = m.Value
			if m.Transmission != nil {
				item["transmission"] = m.Transmission
			}
			if readout := m.DriveReadout(t.asmDoc); readout != nil {
				item["drive"] = readout
			}
		}
		if len(m.BrokenRefs) > 0 {
			item["brokenRefs"] = append([]string(nil), m.BrokenRefs...)
			item["refA"], item["refB"] = m.RefA, m.RefB
			if m.RefC != nil {
				item["refC"] = *m.RefC
			}
			if m.RefD != nil {
				item["refD"] = *m.RefD
			}
		}
		mates = append(mates, item)
	}
	// port-assembly-ext
	pageFeatures := compactPage(t.asmDoc.Features, start, limit)
	features := make([]map[string]any, 0, len(pageFeatures))
	for _, f := range pageFeatures {
		if f == nil {
			continue
		}
		fItem := compactAssemblyFeature(t, f, false)
		features = append(features, fItem)
	}
	out := map[string]any{
		"docId":      t.id,
		"title":      t.asmDoc.Title,
		"components": comps,
		"mates":      mates,
		"features":   features,
	}
	if t.asmDoc.Study != nil {
		out["study"] = t.asmDoc.Study.Clone()
	}
	if ev := t.asmDoc.ExplodedViewByID(t.asmDoc.ActiveExplodeID); ev != nil {
		out["explodeViewId"] = ev.ID
		out["explodeName"] = ev.Name
		out["explodeFactor"] = t.explodeFactor
		out["explodeStepCount"] = len(ev.Steps)
	}
	out["componentCount"] = len(t.asmDoc.Components)
	out["mateCount"] = len(t.asmDoc.Mates)
	out["featureCount"] = len(t.asmDoc.Features)
	compactPageInfo(out, start, limit, max(len(t.asmDoc.Components), len(t.asmDoc.Mates), len(t.asmDoc.Features)))
	out["revision"] = t.rev
	if len(instances) > 0 {
		out["patternInstances"] = instances
	}
	if t.asmBuild != nil {
		geometry := assemblySize(t.asmBuild.Components)
		out["activeInstances"] = assemblyActiveCount(t.asmBuild)
		out["geometrySources"], out["sourceTriangles"] = geometry.Sources, geometry.Triangles
		out["solverStatus"] = t.asmBuild.Solve.Status
		out["totalDof"] = t.asmBuild.Solve.TotalDOF
		if err := t.asmBuild.CheckConfigurations(); err != nil {
			out["configurationError"] = err.Error()
		} else {
			out["totalVolume"] = round4(assemblyTotalVolume(t.asmBuild))
		}
	}
	return out
}

func assemblyActiveCount(b *cad.AssemblyBuildResult) int {
	count := 0
	for _, c := range b.Components {
		if c != nil && c.Comp != nil && !c.Comp.Suppressed && c.PartDoc != nil {
			count++
		}
	}
	return count
}

func assemblyTotalVolume(b *cad.AssemblyBuildResult) float64 {
	if b.CheckConfigurations() != nil {
		return 0
	}
	var total float64
	for _, c := range b.Components {
		if c != nil {
			total += c.Volume
		}
	}
	return total
}

// --- 11. drawing ---

type mcpDrawingDimension struct {
	cad.DrawingDimension
	BoltCircleFeatureID string   `json:"boltCircleFeatureId,omitempty"`
	ComponentID         string   `json:"componentId,omitempty"`
	ModelRadius         *float64 `json:"modelRadius,omitempty"`
	ModelDiameter       *float64 `json:"modelDiameter,omitempty"`
}

type mcpDrawingArgs struct {
	ExpectedDimensions      map[string]float64 `json:"expectedDimensions,omitempty"`
	RequireExact            bool               `json:"requireExact,omitempty"`
	RequireInsideFrame      bool               `json:"requireInsideFrame,omitempty"`
	IncludeAnnotations      bool               `json:"includeAnnotations,omitempty"`
	AllowLocalRadius        bool               `json:"allowLocalRadius,omitempty"`
	Start                   int                `json:"start,omitempty"`
	Limit                   int                `json:"limit,omitempty"`
	TitleBlock              map[string]*string `json:"titleBlock,omitempty"`
	DocID                   string             `json:"docId,omitempty"`
	Revision                int                `json:"revision,omitempty"`
	IfRevision              *int               `json:"ifRevision,omitempty"`
	RequireBom              bool               `json:"requireBom,omitempty"`
	RequireLinkedDimensions bool               `json:"requireLinkedDimensions,omitempty"`
	BOM                     *struct {
		ID          string  `json:"id"`
		Item        int     `json:"item"`
		Description *string `json:"description"`
		DocID       string  `json:"docId"`
		Revision    int     `json:"revision"`
	} `json:"bom,omitempty"`
	Control *struct {
		cad.ControlEdit
		Preview  bool   `json:"preview,omitempty"`
		DocID    string `json:"docId,omitempty"`
		Revision int    `json:"revision,omitempty"`
	} `json:"control,omitempty"`
	DimensionID      string                  `json:"dimensionId,omitempty"`
	Action           string                  `json:"action"`
	SourceDocID      string                  `json:"sourceDocId,omitempty"`
	SourcePath       string                  `json:"sourcePath,omitempty"`
	SourceKind       string                  `json:"sourceKind,omitempty"`
	IncludeIso       *bool                   `json:"includeIso,omitempty"`
	SheetID          string                  `json:"sheetId,omitempty"`
	Name             string                  `json:"name,omitempty"`
	PaperSize        string                  `json:"paperSize,omitempty"`
	Orientation      string                  `json:"orientation,omitempty"`
	Scale            float64                 `json:"scale,omitempty"`
	Standard         string                  `json:"standard,omitempty"`
	ProjectionMethod string                  `json:"projectionMethod,omitempty"`
	BackgroundMode   string                  `json:"backgroundMode,omitempty"`
	ViewID           string                  `json:"viewId,omitempty"`
	ViewKind         string                  `json:"viewKind,omitempty"`
	DisplayStyle     string                  `json:"displayStyle,omitempty"`
	ParentViewID     string                  `json:"parentViewId,omitempty"`
	ProjectedDir     string                  `json:"projectedDir,omitempty"`
	Pos              []float64               `json:"pos,omitempty"`
	Dimension        *mcpDrawingDimension    `json:"dimension,omitempty"`
	Limits           *cad.DimensionTolerance `json:"limits,omitempty"`
	Note             *cad.DrawingNote        `json:"note,omitempty"`
	// port-drawing-ext: extended view, detailing, weld, hole callout, centerline & table args
	ID           string                  `json:"id,omitempty"`
	Origin       []float64               `json:"origin,omitempty"`
	TagPrefix    string                  `json:"tagPrefix,omitempty"`
	Weld         *cad.DrawingWeld        `json:"weld,omitempty"`
	HoleCallout  *cad.DrawingHoleCallout `json:"holeCallout,omitempty"`
	Centerline   *cad.DrawingCenterline  `json:"centerline,omitempty"`
	RevisionRow  *cad.RevisionTableRow   `json:"revisionRow,omitempty"`
	Annotation   json.RawMessage         `json:"annotation,omitempty"`
	SectionLine  *cad.SectionLineSpec    `json:"sectionLine,omitempty"`
	DetailCircle *cad.DetailCircleSpec   `json:"detailCircle,omitempty"`
	Auxiliary    *cad.AuxiliarySpec      `json:"auxiliary,omitempty"`
	TangentEdges string                  `json:"tangentEdges,omitempty"`
}

func (a *mcpAdapter) handleDrawing(ctx context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	flat, err := normalizeNestedVectors(flattenMCPParams(raw), 2, map[string][]string{
		"dimension": {"p1", "p2", "center", "textPos"}, "note": {"pos", "leaderTarget"},
		"sectionLine": {"start", "end"}, "detailCircle": {"center"},
	})
	if err != nil {
		return nil, err
	}
	args, err := mcp.DecodeArgs[mcpDrawingArgs](flat)
	if err != nil {
		return nil, err
	}
	if args.BackgroundMode != "" && !strings.EqualFold(strings.TrimSpace(args.Action), "update_sheet") {
		return nil, mcp.InvalidParamsError("backgroundMode requires update_sheet")
	}
	if args.IfRevision != nil {
		if *args.IfRevision <= 0 {
			return nil, mcp.InvalidParamsError("ifRevision must be positive")
		}
		if args.Revision > 0 && args.Revision != *args.IfRevision {
			return nil, mcp.InvalidParamsError("revision and ifRevision disagree")
		}
		args.Revision = *args.IfRevision
	}
	if args.Revision < 0 {
		return nil, mcp.InvalidParamsError("revision must be positive")
	}
	if args.DocID != "" || args.Revision > 0 {
		a.svc.mu.Lock()
		active := a.svc.ws.activeTab()
		actualID, actualRev := "", 0
		if active != nil {
			actualID, actualRev = active.id, active.rev
		}
		a.svc.mu.Unlock()
		if args.DocID != "" && args.DocID != actualID || args.Revision > 0 && args.Revision != actualRev {
			return mcp.JSONErrorResult("revision_conflict", "drawing operates on the active document; docId/revision are guards, not selectors. Use workspace action=switch before calling another document.", map[string]any{"docId": args.DocID, "activeDocId": actualID, "actualRevision": actualRev}), nil
		}
	}
	switch strings.ToLower(strings.TrimSpace(args.Action)) {
	case "validate_drawing":
		return a.validateDrawing(ctx, args)
	case "create_from_doc":
		paper := args.PaperSize
		if paper == "" {
			paper = "A3"
		}
		incIso := true
		if args.IncludeIso != nil {
			incIso = *args.IncludeIso
		}
		projMethod := normalizeProjectionMethodArg(args.ProjectionMethod)
		needCustomSetup := !incIso || args.Scale > 0 || strings.TrimSpace(args.Orientation) != "" || projMethod != ""
		snap, err := a.svc.CreateDrawingFromDoc(args.SourceDocID, paper, !needCustomSetup)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		if needCustomSetup {
			if args.Scale > 0 || strings.TrimSpace(args.Orientation) != "" || projMethod != "" {
				if _, err := a.svc.UpdateDrawingSheet(DrawingSheetInput{
					Orientation:      args.Orientation,
					Scale:            args.Scale,
					ProjectionMethod: projMethod,
				}); err != nil {
					return mcp.ErrorResult(err.Error()), nil
				}
			}
			if _, err := a.svc.CreateStandard3Views(args.SourceDocID, incIso); err != nil {
				return mcp.ErrorResult(err.Error()), nil
			}
		}
		return mcp.JSONResult(a.mutationSummary(snap.DocID)), nil

	case "add_sheet":
		snap, err := a.svc.AddDrawingSheet(args.Name, args.PaperSize, args.Orientation, args.Scale)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "switch_sheet":
		if _, err := a.svc.SwitchDrawingSheet(args.SheetID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.SheetID)), nil

	case "update_sheet":
		if _, err := a.svc.updateDrawingSheet(DrawingSheetInput{
			DocID: args.DocID, Revision: args.Revision,
			BackgroundMode:   args.BackgroundMode,
			SheetID:          args.SheetID,
			Name:             args.Name,
			PaperSize:        args.PaperSize,
			Orientation:      args.Orientation,
			Scale:            args.Scale,
			Standard:         args.Standard,
			ProjectionMethod: normalizeProjectionMethodArg(args.ProjectionMethod),
		}, args.TitleBlock); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "standard_3views":
		incIso := true
		if args.IncludeIso != nil {
			incIso = *args.IncludeIso
		}
		srcID := strings.TrimSpace(args.SourceDocID)
		// Infer sourceDocId from active drawing views (or workspace) if omitted, and
		// avoid stacking duplicate standard views when the active sheet already has them.
		a.svc.mu.Lock()
		if dt := a.svc.ws.activeTab(); dt != nil && dt.kind == DocKindDrawing && dt.drwDoc != nil {
			if sh := dt.drwDoc.Sheet(dt.activeSheetID); sh != nil {
				if srcID == "" {
					for _, v := range sh.Views {
						if v.SourceDocID != "" {
							srcID = v.SourceDocID
							break
						}
					}
				}
				if len(sh.Views) >= 3 {
					sameSrc := true
					for _, v := range sh.Views {
						if srcID != "" && v.SourceDocID != "" && v.SourceDocID != srcID {
							sameSrc = false
							break
						}
					}
					if sameSrc {
						summary := a.mutationSummaryLocked("")
						a.svc.mu.Unlock()
						return mcp.JSONResult(summary), nil
					}
				}
			}
		}
		a.svc.mu.Unlock()
		snap, err := a.svc.CreateStandard3Views(srcID, incIso)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "add_view":
		snap, err := a.svc.AddDrawingView(DrawingViewInput{
			Name:         args.Name,
			Kind:         args.ViewKind,
			SourceKind:   args.SourceKind,
			SourceDocID:  args.SourceDocID,
			SourcePath:   args.SourcePath,
			Orientation:  args.Orientation,
			Scale:        args.Scale,
			DisplayStyle: args.DisplayStyle,
			Pos:          parseVec2(args.Pos),
			ParentViewID: args.ParentViewID,
			ProjectedDir: args.ProjectedDir,
			SectionLine:  args.SectionLine,  // port-drawing-ext
			DetailCircle: args.DetailCircle, // port-drawing-ext
			Auxiliary:    args.Auxiliary,    // port-drawing-ext
			TangentEdges: args.TangentEdges, // port-drawing-ext
		})
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "move_view":
		if _, err := a.svc.MoveDrawingView(args.ViewID, parseVec2(args.Pos)); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.ViewID)), nil

	case "delete_view":
		if _, err := a.svc.DeleteDrawingView(args.ViewID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "control":
		if args.Control == nil {
			return nil, mcp.InvalidParamsError("drawing.control requires control")
		}
		in := args.Control
		if in.Action == "probe" || in.Preview {
			v, err := a.svc.PreviewDrawingControl(in.ControlEdit, in.DocID, in.Revision)
			if err != nil {
				return mcp.ErrorResult(err.Error()), nil
			}
			if in.Action == "probe" {
				return mcp.JSONResult(map[string]any{"anchor": vec2Arr(v.Item.Anchor), "viewId": v.Item.ViewID}), nil
			}
			result := map[string]any{"preview": true}
			if in.Action != "delete" {
				item := compactControl(v)
				if in.ID == "" {
					delete(item, "id")
				}
				item["min"], item["max"] = vec2Arr(v.Layout.Min), vec2Arr(v.Layout.Max)
				result["control"] = item
			}
			return mcp.JSONResult(result), nil
		}
		snap, err := a.svc.ApplyDrawingControl(in.ControlEdit, in.DocID, in.Revision)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil
	case "import_pmi":
		snap, err := a.svc.ImportModelItems(args.ViewID, args.DimensionID, "", 0)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil
	case "move_dimension":
		if args.DimensionID == "" || len(args.Pos) != 2 {
			return nil, mcp.InvalidParamsError("dimensionId and pos [x,y] are required")
		}
		if _, err := a.svc.MoveDrawingDimension(args.DimensionID, parseVec2(args.Pos), "", 0); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil
	case "set_tolerance":
		if args.DimensionID == "" || args.Limits == nil || args.Limits.Kind == "" {
			return nil, mcp.InvalidParamsError("dimensionId and limits.kind are required")
		}
		if _, err := a.svc.SetDrawingTolerance(args.DimensionID, *args.Limits, "", 0); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "delete_dimension":
		if args.DimensionID == "" {
			return nil, mcp.InvalidParamsError("dimensionId is required")
		}
		if _, err := a.svc.DeleteDrawingDimension(args.DimensionID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil
	case "add_dimension", "reattach_dimension":
		if args.Limits != nil {
			return nil, mcp.InvalidParamsError("use dimension.limits when adding or set_tolerance to edit")
		}
		if args.Dimension == nil {
			return nil, mcp.InvalidParamsError("dimension is required")
		}
		if args.Dimension.ViewID == "" {
			args.Dimension.ViewID = args.ViewID
		} else if args.ViewID != "" && args.Dimension.ViewID != args.ViewID {
			return nil, mcp.InvalidParamsError("viewId and dimension.viewId disagree")
		}
		if args.Dimension.Kind == "distance" {
			args.Dimension.Kind = "linear"
		}
		id := ""
		if strings.EqualFold(strings.TrimSpace(args.Action), "reattach_dimension") {
			id = args.DimensionID
			if id == "" {
				return nil, mcp.InvalidParamsError("dimensionId is required to reattach a dimension")
			}
		}
		d := args.Dimension
		radial := d.Kind == "radius" || d.Kind == "diameter"
		opts := dimensionOptions{docID: args.DocID, revision: args.Revision, componentID: d.ComponentID, requireLink: args.RequireLinkedDimensions || id != "" || d.ComponentID != "" || radial && !args.AllowLocalRadius}
		if d.BoltCircleFeatureID != "" {
			if d.Kind != "linear" && d.Kind != "" || d.P1 != (cad.Vec2{}) || d.P2 != (cad.Vec2{}) || d.Center != (cad.Vec2{}) || d.Radius != 0 || d.Value != 0 {
				return nil, mcp.InvalidParamsError("boltCircleFeatureId uses a linear dimension with no explicit points or value")
			}
			opts.boltCircleFeatureID = d.BoltCircleFeatureID
		}
		if d.ModelRadius != nil || d.ModelDiameter != nil {
			if !radial || d.Radius != 0 || d.ModelRadius != nil && d.ModelDiameter != nil {
				return nil, mcp.InvalidParamsError("diameter/radius dimensions use exactly one of modelDiameter, modelRadius (model mm), radius (sheet mm)")
			}
			if d.ModelDiameter != nil {
				opts.modelRadius = *d.ModelDiameter / 2
			} else {
				opts.modelRadius = *d.ModelRadius
			}
			if opts.modelRadius <= 0 {
				return nil, mcp.InvalidParamsError("modelDiameter/modelRadius must be positive")
			}
			opts.requireLink = true
		}
		snap, err := a.svc.putDrawingDimension(id, d.DrawingDimension, opts)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "update_note":
		if args.Note == nil || args.ID == "" || args.DocID == "" || args.Revision <= 0 || strings.TrimSpace(args.Note.Text) == "" && args.Note.Pos == (cad.Vec2{}) {
			return nil, mcp.InvalidParamsError("update_note requires id, docId, revision and note.text or note.pos")
		}
		snap, err := a.svc.updateDrawingNote(args.ID, args.Note.Text, args.Note.Pos, args.DocID, args.Revision)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(map[string]any{"docId": snap.DocID, "revision": snap.Revision, "id": args.ID}), nil
	case "add_note":
		if args.Note == nil {
			return nil, mcp.InvalidParamsError("note is required")
		}
		snap, err := a.svc.AddDrawingNote(*args.Note)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "refresh_bom":
		if args.ID == "" || args.DocID == "" || args.Revision <= 0 {
			return nil, mcp.InvalidParamsError("refresh_bom requires id, docId and revision from drawing inspect")
		}
		snap, err := a.svc.refreshBOMMass(ctx, args.ID, args.DocID, args.Revision)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(map[string]any{"docId": snap.DocID, "revision": snap.Revision, "id": args.ID, "massBasis": "occt"}), nil
	case "edit_bom":
		edit := args.BOM
		if edit == nil || edit.Description == nil || edit.ID == "" || edit.Item < 1 || edit.DocID == "" || edit.Revision <= 0 {
			return nil, mcp.InvalidParamsError("edit_bom requires bom {id,item,description,docId,revision}")
		}
		snap, err := a.svc.UpdateBOMItem(edit.ID, edit.Item, *edit.Description, edit.DocID, edit.Revision)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(map[string]any{"docId": snap.DocID, "revision": snap.Revision, "changed": snap.Revision != edit.Revision}), nil
	case "add_bom":
		snap, err := a.svc.addBOMTable(ctx, args.ViewID, parseVec2(args.Pos), args.RequireExact, args.DocID, args.Revision)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "cut_list_table", "add_cut_list_table": // port-weldments
		snap, err := a.svc.AddDrawingCutListTable(args.ViewID, parseVec2(args.Pos))
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "auto_balloon":
		snap, err := a.svc.autoBalloon(ctx, args.ViewID, args.RequireExact, args.DocID, args.Revision)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "auto_centermarks":
		snap, err := a.svc.AutoCentermarks(args.ViewID)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "inspect":
		if args.Start < 0 || args.Limit < 0 || args.Limit > 64 {
			return nil, mcp.InvalidParamsError("use start >= 0 and limit 1..64 for drawing picks and annotations")
		}
		a.svc.mu.Lock()
		t, _, rerr := a.svc.requireDrawingTab()
		if rerr != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(rerr.Error()), nil
		}
		out := a.compactDrawingLocked(t)
		if sh := t.drwDoc.Sheet(t.activeSheetID); sh != nil {
			out["dimensions"] = compactDimensions(sh, t.drwBuild, args.ViewID, args.DimensionID)
			out["controls"] = compactControls(t.drwBuild, args.ViewID)
			if args.IncludeAnnotations {
				out["annotations"] = compactAnnotations(sh, args.Start, args.Limit)
				if page := compactStaticItems(sh.Background, args.Start, args.Limit); page != nil {
					out["staticItems"] = page
				}
			}
			if args.ViewID != "" && t.drwBuild != nil && args.DimensionID == "" {
				if p := t.drwBuild.Views[args.ViewID]; p != nil {
					out["circlePicks"] = projectedCirclePicks(p, args.Start, args.Limit)
					limit := args.Limit
					if limit == 0 {
						limit = 16
					}
					if picks := p.BoltCirclePicks(); len(picks) > 0 {
						start := min(args.Start, len(picks))
						end := min(start+limit, len(picks))
						out["boltCirclePicks"] = map[string]any{"patterns": picks[start:end], "start": start, "total": len(picks), "truncated": end < len(picks)}
					}
					if picks := p.RimPicks(); len(picks) > 0 {
						start := min(args.Start, len(picks))
						end := min(start+limit, len(picks))
						out["rimPicks"] = map[string]any{"points": picks[start:end], "start": start, "total": len(picks), "truncated": end < len(picks)}
					}
				}
			}
		}
		a.svc.mu.Unlock()
		return mcp.JSONResult(out), nil

	default:
		if res, handled, herr := a.handleDrawingExtAction(args); handled { // port-drawing-ext
			return res, herr
		}
		return nil, mcp.InvalidParamsError("unknown drawing action %q", args.Action)
	}
}

// Circle picks are in paper millimetres and can be copied directly into a
// drawing dimension. Keep concentric components and different radii distinct.
func projectedCirclePicks(p *cad.ProjectedViewResult, start, limit int) map[string]any {
	if limit == 0 {
		limit = 16
	}
	type key struct {
		component string
		x, y, r   float64
	}
	seen := map[key]bool{}
	rows := make([]map[string]any, 0, limit)
	for _, circle := range p.Circles {
		k := key{circle.CompID, round4(circle.Center.X), round4(circle.Center.Y), round4(circle.Radius)}
		if seen[k] || k.r <= 0 {
			continue
		}
		seen[k] = true
		if len(seen) <= start || len(rows) >= limit {
			continue
		}
		row := map[string]any{"center": cad.V2(k.x, k.y), "radius": k.r, "modelDiameter": round4(2 * circle.ModelR)}
		if k.component != "" {
			row["componentId"] = k.component
		}
		rows = append(rows, row)
	}
	return map[string]any{"viewId": p.ViewID, "start": start, "total": len(seen), "circles": rows, "truncated": start+len(rows) < len(seen)}
}

func (a *mcpAdapter) compactDrawingLocked(t *docTab) map[string]any {
	if t == nil || t.drwDoc == nil {
		return map[string]any{}
	}
	sheets := make([]map[string]any, 0, len(t.drwDoc.Sheets))
	for _, sh := range t.drwDoc.Sheets {
		sheets = append(sheets, map[string]any{
			"id":          sh.ID,
			"name":        sh.Name,
			"paperSize":   sh.PaperSize,
			"orientation": sh.Orientation,
			"viewCount":   len(sh.Views),
			"active":      sh.ID == t.activeSheetID,
		})
	}
	out := map[string]any{
		"docId":         t.id,
		"title":         t.drwDoc.Title,
		"revision":      t.rev,
		"activeSheetId": t.activeSheetID,
		"sheets":        sheets,
	}
	if sh := t.drwDoc.Sheet(t.activeSheetID); sh != nil {
		if sh.Background != nil {
			out["background"] = compactDrawingBackground(sh)
		}
		views := make([]map[string]any, 0, len(sh.Views))
		for _, v := range sh.Views {
			var bounds []float64
			scale := v.Scale
			if t.drwBuild != nil {
				if pr := t.drwBuild.Views[v.ID]; pr != nil && pr.Error == "" {
					bounds = []float64{round4(pr.BoundsMin.X), round4(pr.BoundsMin.Y), round4(pr.BoundsMax.X), round4(pr.BoundsMax.Y)}
					scale = pr.Scale
				}
			}
			entry := map[string]any{
				"bounds":       bounds,
				"id":           v.ID,
				"name":         v.Name,
				"kind":         v.Kind,
				"orientation":  v.Orientation,
				"scale":        round4(scale),
				"displayStyle": v.DisplayStyle,
				"pos":          vec2Arr(v.Pos),
			}
			if v.Ext != nil { // port-drawing-ext
				if v.Ext.TangentEdges != "" {
					entry["tangentEdges"] = v.Ext.TangentEdges
				}
				if v.Ext.Break != nil && len(v.Ext.Break.Cuts) > 0 {
					entry["broken"] = true
				}
				if v.Ext.Crop != nil {
					entry["cropped"] = true
				}
				if len(v.Ext.BrokenOut) > 0 {
					entry["brokenOutCount"] = len(v.Ext.BrokenOut)
				}
				if len(v.Ext.AltPositions) > 0 {
					entry["altPositionCount"] = len(v.Ext.AltPositions)
				}
			}
			views = append(views, entry)
			if t.drwBuild != nil {
				pr := t.drwBuild.Views[v.ID]
				if pr != nil && v.Kind == "section" {
					entry["hatchLineCount"] = len(pr.HatchLines)
				}
				if pr != nil && len(pr.ShadedTris) > 0 {
					mode := "clipped"
					if pr.ShadingApprox {
						mode = "average-depth"
					}
					views[len(views)-1]["shading"] = mode
					if pr.ShadedPNG != "" {
						entry["shadingPreview"] = "raster"
					}
				}
			}
		}
		out["views"] = views
		out["titleBlock"] = sh.TitleBlock
		out["controlCount"] = len(sh.Controls)
		finishes := 0
		for _, c := range sh.Controls {
			if c.Finish != nil {
				finishes++
			}
		}
		out["finishCount"] = finishes
		out["dimensionCount"] = len(sh.Dimensions)
		if err := sh.CheckDimensionLinks(); err != nil {
			out["dimensionError"] = err.Error()
		}
		out["noteCount"] = len(sh.Notes)
		out["bomCount"] = len(sh.BOMTables)
		if len(sh.BOMTables) > 0 {
			out["bom"] = compactBOM(sh)
		}
		out["balloonCount"] = len(sh.Balloons)
		out["centermarkCount"] = len(sh.Centermarks)
		appendDrawingExtInspect(out, sh) // port-drawing-ext
		if len(sh.CutListTables) > 0 {   // port-weldments: deep-copy rows under lock
			out["cutListTableCount"] = len(sh.CutListTables)
			clts := make([]map[string]any, 0, len(sh.CutListTables))
			for _, ct := range sh.CutListTables {
				if ct != nil {
					rows := append([]cad.DrawingCutListRow(nil), ct.Rows...)
					clts = append(clts, map[string]any{
						"id":     ct.ID,
						"viewId": ct.ViewID,
						"pos":    vec2Arr(ct.Pos),
						"rows":   rows,
					})
				}
			}
			out["cutListTables"] = clts
		}
	}
	return out
}

func normalizeProjectionMethodArg(m string) string {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "":
		return ""
	case "first", "firstangle", "first_angle", "gb", "iso":
		return "firstAngle"
	case "third", "thirdangle", "third_angle", "ansi":
		return "thirdAngle"
	default:
		return strings.TrimSpace(m)
	}
}
