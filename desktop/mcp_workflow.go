package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

func validatePartFields(raw json.RawMessage) error {
	keys := []string{"what", "params", "docId", "ifRevision", "checks", "requireExact", "density"}
	normalized, report := mcp.NormalizeAndCheckObject(raw, keys, mcp.DecodeOptions{})
	if len(report.UnknownFields) > 0 {
		return mcp.InvalidParamsError("unknown validate_part field(s): %s. Use checks, requireExact, density, docId or ifRevision", strings.Join(report.UnknownFields, ", "))
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(normalized, &fields); err != nil {
		return mcp.InvalidParamsError("invalid validation arguments: %v", err)
	}
	if bytes.Equal(bytes.TrimSpace(fields["checks"]), []byte("null")) {
		return mcp.InvalidParamsError("checks must be an array. Omit it to use saved acceptance or send [] to skip")
	}
	return nil
}

type mcpDesignIntentArgs struct {
	Action        string             `json:"action,omitempty"`
	DocID         string             `json:"docId,omitempty"`
	IfRevision    *int               `json:"ifRevision,omitempty"`
	Goal          *string            `json:"goal,omitempty"`
	Requirements  *[]string          `json:"requirements,omitempty"`
	Assumptions   *[]string          `json:"assumptions,omitempty"`
	OpenQuestions *[]string          `json:"openQuestions,omitempty"`
	Acceptance    *[]cad.DesignCheck `json:"acceptance,omitempty"`
	Variables     map[string]string  `json:"variables,omitempty"`
	Parameters    map[string]string  `json:"parameters,omitempty"`
	Params        json.RawMessage    `json:"params,omitempty"`
}

func (a *mcpAdapter) handleDesignIntent(raw json.RawMessage) (*mcp.ToolResult, error) {
	args, report, err := mcp.DecodeArgsWithReport[mcpDesignIntentArgs](raw, mcp.DecodeOptions{IgnoreKeys: []string{"params"}})
	if err != nil {
		return nil, err
	}
	if len(report.UnknownFields) > 0 {
		return nil, mcp.InvalidParamsError("unknown design_intent field(s): %s; use action=set with goal, requirements, assumptions, openQuestions, acceptance, variables, parameters", strings.Join(report.UnknownFields, ", "))
	}
	// workspace(action=design_intent) keeps the outer action at top level.
	// Allow the natural nested params.action=get|set|clear to select the intent operation.
	args.Action = ""
	if len(args.Params) > 0 {
		var nested struct {
			Action string `json:"action"`
		}
		if err := json.Unmarshal(args.Params, &nested); err != nil {
			return nil, mcp.InvalidParamsError("design_intent params must be an object with optional action=get|set|clear")
		}
		args.Action = nested.Action
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "get"
		if args.Goal != nil || args.Requirements != nil || args.Assumptions != nil || args.OpenQuestions != nil || args.Acceptance != nil || len(args.Variables) > 0 || len(args.Parameters) > 0 {
			action = "set"
		}
	}
	rev := 0
	if args.IfRevision != nil {
		rev = *args.IfRevision
	}
	patch := cad.DesignIntentPatch{
		Goal: args.Goal, Requirements: args.Requirements, Assumptions: args.Assumptions,
		OpenQuestions: args.OpenQuestions, Acceptance: args.Acceptance,
		Variables: args.Variables, Parameters: args.Parameters,
	}
	switch action {
	case "get":
		if patch.Goal != nil || patch.Requirements != nil || patch.Assumptions != nil || patch.OpenQuestions != nil || patch.Acceptance != nil || len(patch.Variables)+len(patch.Parameters) > 0 {
			return nil, mcp.InvalidParamsError("action=get is read-only; use action=set to change intent or parameters")
		}
		a.svc.mu.Lock()
		t, err := a.svc.requirePartTab()
		if err != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(err.Error()), nil
		}
		if args.DocID != "" && args.DocID != t.id || args.IfRevision != nil && *args.IfRevision != t.rev {
			rev := t.rev
			id := t.id
			a.svc.mu.Unlock()
			return mcp.JSONErrorResult("revision_conflict", "Active part or revision changed. Read the current design intent.", map[string]any{"docId": id, "actualRevision": rev}), nil
		}
		out := map[string]any{
			"docId": t.id, "revision": t.rev, "intent": t.partDoc.DesignIntent.Clone(),
			"design": designStateSummary(t.partDoc.DesignState()),
		}
		a.svc.mu.Unlock()
		return mcp.JSONResult(out), nil
	case "set", "clear":
		if args.IfRevision != nil && *args.IfRevision <= 0 {
			return nil, mcp.InvalidParamsError("ifRevision must be positive")
		}
		out, err := a.svc.UpdateDesignIntent(action == "clear", patch, args.DocID, rev)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(out), nil
	default:
		return nil, mcp.InvalidParamsError("unknown design_intent action %q (use get|set|clear)", args.Action)
	}
}

func defaultCheckTolerance(c cad.DesignCheck, expected float64) float64 {
	if c.Tolerance != nil {
		return *c.Tolerance
	}
	switch c.Kind {
	case "size", "boundsMin", "boundsMax", "holeDiameter", "holePitch", "boltCircleDiameter":
		return 1e-3
	case "volume":
		return math.Max(0.01, math.Abs(expected)*1e-6)
	default:
		return 0
	}
}

type partHoleMetric struct {
	Pattern            bool `json:"-"`
	FeatureID          string
	Name               string
	Diameter           float64
	Through            bool
	Depth              float64
	Sites              int
	Pitch              float64 `json:"pitch,omitempty"`
	BoltCircleDiameter float64 `json:"boltCircleDiameter,omitempty"`
}

func holeMetric(doc *cad.Document, f *cad.Feature) (partHoleMetric, error) {
	section, err := f.HoleSection()
	if err != nil {
		return partHoleMetric{}, err
	}
	s := doc.Sketch(f.SketchID)
	sites, err := cad.HoleLocations(s, section)
	if err != nil {
		return partHoleMetric{}, err
	}
	h := partHoleMetric{FeatureID: f.ID, Name: f.Name, Diameter: section.Diameter, Through: section.Through, Depth: section.TotalDepth, Sites: len(sites)}
	if len(sites) == 2 {
		h.Pitch = sites[0].UV.Dist(sites[1].UV)
	} else if _, d, ok := cad.HoleBoltCircle(s); ok {
		h.BoltCircleDiameter = d
	}
	return h, nil
}

type partValidationIssue struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	FeatureID string `json:"featureId,omitempty"`
	Name      string `json:"name,omitempty"`
	Detail    any    `json:"detail,omitempty"`
}

func (a *mcpAdapter) partValidationReport(ctx context.Context, args mcpInspectArgs) (map[string]any, *mcp.ToolResult) {
	if args.BodyIndex != nil || args.BodyIndices != nil {
		return nil, mcp.ErrorResult("validate_part checks the whole part; omit bodyIndex/bodyIndices")
	}
	explicitChecks := args.Checks != nil
	var checks []cad.DesignCheck
	if explicitChecks {
		checks = append(checks, (*args.Checks)...)
	}
	a.svc.mu.Lock()
	t := a.svc.ws.activeTab()
	if conflict := args.conflictLocked(t); conflict != nil {
		a.svc.mu.Unlock()
		return nil, conflict
	}
	if t.kind != DocKindPart || t.partDoc == nil || t.partBuild == nil {
		a.svc.mu.Unlock()
		return nil, mcp.ErrorResult("validate_part requires the active part")
	}
	if t.editID != "" || t.edit3DID != "" || t.dragSession != nil {
		a.svc.mu.Unlock()
		return nil, mcp.ErrorResult("Finish the active sketch or drag before validating the part")
	}
	doc, build := t.partDoc, t.partBuild
	intent := doc.DesignIntent.Clone()
	if !explicitChecks && intent != nil {
		checks = intent.Acceptance
	}
	if err := cad.ValidateDesignChecks(checks); err != nil {
		a.svc.mu.Unlock()
		return nil, mcp.ErrorResult(err.Error())
	}
	docID, rev, title := t.id, t.rev, doc.Title
	var solid cad.CheckGeometryResult
	geometry := a.checkGeometryWithMetricsLocked(t, &solid)
	issues := []partValidationIssue{}
	warnings := []string{}
	if build.Error != "" {
		issues = append(issues, partValidationIssue{Code: "build_error", Message: build.Error})
	}
	for _, issue := range build.Issues {
		issues = append(issues, partValidationIssue{Code: "rebuild_issue", Message: issue.Message, FeatureID: issue.ID, Name: issue.Name, Detail: map[string]any{"kind": issue.Kind, "blockedBy": issue.BlockedBy}})
	}
	if len(build.Bodies) == 0 {
		issues = append(issues, partValidationIssue{Code: "empty_part", Message: "The part has no solid body."})
	}
	if valid, _ := geometry["valid"].(bool); !valid {
		issues = append(issues, partValidationIssue{Code: "geometry_invalid", Message: fmt.Sprint(geometry["summary"]), Detail: map[string]any{"watertight": geometry["watertight"], "openEdges": geometry["openEdges"], "nonManifoldEdges": geometry["nonManifoldEdges"]}})
	}
	bounds := computeBodiesBounds(build.OutputBodies())
	bodyCount := len(build.Bodies)
	watertight, _ := geometry["watertight"].(bool)
	totalVolume := solid.TotalVolume
	boundsBasis := "mesh"
	holeByID := map[string]partHoleMetric{}
	holeCount := 0
	for _, f := range doc.Features {
		if f.Kind != cad.FeatHole || f.Suppressed || build.RolledBack[f.ID] || f.Error != "" {
			continue
		}
		h, err := holeMetric(doc, f)
		if err != nil {
			issues = append(issues, partValidationIssue{Code: "hole_invalid", Message: err.Error(), FeatureID: f.ID, Name: f.Name})
			continue
		}
		holeByID[f.ID] = h
		holeCount += h.Sites
	}
	// Keep unfiltered holeCount compatible with Hole Wizard site counts.
	// A check targeting the pattern explicitly includes the seed and copies.
	for _, f := range doc.Features {
		if f.Kind != cad.FeatCircular || f.Suppressed || build.RolledBack[f.ID] || f.Error != "" {
			continue
		}
		h, ok := holeByID[f.SourceFeature]
		if !ok || h.Sites != 1 {
			continue
		}
		if sk, _, diameter := doc.PatternBoltCircle(f); sk != nil {
			h.FeatureID, h.Name, h.BoltCircleDiameter, h.Sites, h.Pattern = f.ID, f.Name, diameter, f.Count, true
			holeByID[f.ID] = h
		}
	}
	readiness, _ := doc.ExactReadiness(build)
	intentSummary := map[string]any{"present": intent != nil}
	if intent != nil {
		intentSummary["goal"] = intent.Goal
		intentSummary["openQuestions"] = intent.OpenQuestions[:min(4, len(intent.OpenQuestions))]
		intentSummary["openQuestionCount"] = len(intent.OpenQuestions)
	}
	buildWarnings := append([]string(nil), build.Warnings...)
	a.svc.mu.Unlock()

	exactOut := map[string]any{"requested": args.RequireExact, "checked": false}
	volumeBasis := "mesh"
	if solid.Source == "occt" {
		volumeBasis = "occt"
	}
	if err := ctx.Err(); err != nil {
		return nil, mcp.ErrorResult(err.Error())
	}
	if args.RequireExact {
		target := exportTarget{id: docID, rev: rev}
		report, err := a.svc.inspectExactTarget(args.Density, target)
		if err != nil {
			exactOut["error"] = err.Error()
			issues = append(issues, partValidationIssue{Code: "exact_failed", Message: err.Error()})
		} else {
			exactOut["checked"] = true
			exactOut["kernel"] = report.Kernel
			exactOut["model"] = report.Model
			if report.Model.Solids == 0 || report.Model.Volume <= 0 {
				issues = append(issues, partValidationIssue{Code: "exact_invalid_solid", Message: "OCCT did not validate a positive closed solid."})
			} else {
				totalVolume = report.Model.Volume
				volumeBasis = "occt"
			}
			if report.MassProperties != nil {
				exactOut["mass"] = report.MassProperties.Mass
				exactOut["massSource"] = report.MassSource
			}
		}
		for _, check := range checks {
			if check.Kind != "size" && check.Kind != "boundsMin" && check.Kind != "boundsMax" {
				continue
			}
			boundsBasis = "unavailable"
			if err != nil || bounds == nil || report.Model.Solids == 0 {
				bounds = nil
				break
			}
			job, e := a.svc.exactPlan(target)
			if e == nil && report.Model.SurfaceFaces != 0 {
				e = fmt.Errorf("exact solid extents require a part without independent sheet bodies")
			}
			if e == nil {
				bounds.Min, bounds.Max, e = exchange.PartBounds(ctx, job.part, bounds.Min, bounds.Max)
			}
			if e != nil {
				issues = append(issues, partValidationIssue{Code: "exact_bounds_failed", Message: e.Error()})
				bounds = nil
			} else {
				boundsBasis = "occt"
				exactOut["bounds"] = bounds
			}
			break
		}
		a.svc.mu.Lock()
		stale := a.svc.ws.activeTab() != t || t.rev != rev || t.editID != "" || t.edit3DID != "" || t.dragSession != nil
		a.svc.mu.Unlock()
		if stale {
			return nil, mcp.JSONErrorResult("revision_conflict", "Part changed during validation. Inspect again.", map[string]any{"docId": docID, "revision": rev})
		}
	}
	actuals := map[string]any{
		"volume":    totalVolume,
		"bodyCount": float64(bodyCount), "watertight": watertight,
		"holeCount": float64(holeCount),
	}
	if bounds != nil {
		actuals["size"] = []float64{bounds.Max[0] - bounds.Min[0], bounds.Max[1] - bounds.Min[1], bounds.Max[2] - bounds.Min[2]}
		actuals["boundsMin"] = []float64{bounds.Min[0], bounds.Min[1], bounds.Min[2]}
		actuals["boundsMax"] = []float64{bounds.Max[0], bounds.Max[1], bounds.Max[2]}
	}
	results := make([]map[string]any, 0, len(checks))
	for _, check := range checks {
		result, actual, tol, detail := evaluateDesignCheck(check, actuals, holeByID)
		row := map[string]any{
			"name": check.Name, "kind": check.Kind, "expected": check.Expected,
			"actual": actual, "tolerance": tol, "passed": result, "basis": "mesh",
		}
		switch check.Kind {
		case "size", "boundsMin", "boundsMax":
			row["basis"] = boundsBasis
		case "volume":
			row["basis"] = volumeBasis
		case "holeCount", "holeDiameter", "holePitch", "holeThrough", "boltCircleDiameter":
			row["basis"] = "holeWizard"
			if holeByID[check.FeatureID].Pattern {
				row["basis"] = "circularPattern"
			}
		}
		if check.FeatureID != "" {
			row["featureId"] = check.FeatureID
		}
		if detail != "" {
			row["detail"] = detail
		}
		results = append(results, row)
		if !result {
			issues = append(issues, partValidationIssue{Code: "acceptance_failed", Message: fmt.Sprintf("Acceptance check %q failed: %s", check.Name, detail), Name: check.Name})
		}
	}
	if len(buildWarnings) > 8 {
		buildWarnings = buildWarnings[:8]
	}
	warnings = append(warnings, buildWarnings...)
	if intent != nil && len(intent.OpenQuestions) > 0 {
		warnings = append(warnings, fmt.Sprintf("Design intent has %d unresolved question(s).", len(intent.OpenQuestions)))
	}
	return map[string]any{
		"ok": len(issues) == 0, "docId": docID, "revision": rev, "title": title,
		"basis": "mesh", "volumeBasis": volumeBasis, "boundsBasis": boundsBasis, "geometry": geometry, "checks": results, "issues": issues[:min(32, len(issues))], "issueCount": len(issues), "warnings": warnings,
		"exactReadiness": map[string]any{"ready": readiness.Ready, "exactCount": readiness.ExactCount, "meshOnlyCount": readiness.MeshOnlyCount, "summary": readiness.Summary, "warning": readiness.Warning},
		"exact":          exactOut, "intent": intentSummary,
	}, nil
}

func evaluateDesignCheck(check cad.DesignCheck, actuals map[string]any, holes map[string]partHoleMetric) (bool, any, float64, string) {
	within := func(actual, expected, tol float64) bool {
		return !math.IsNaN(actual) && math.IsInf(actual, 0) == false && math.Abs(actual-expected) <= tol+1e-12
	}
	switch check.Kind {
	case "size", "boundsMin", "boundsMax":
		var expected [3]float64
		_ = json.Unmarshal(check.Expected, &expected)
		var actual []float64
		switch v := actuals[check.Kind].(type) {
		case []float64:
			actual = v
		}
		if len(actual) != 3 {
			return false, nil, defaultCheckTolerance(check, 0), "no solid bounds are available"
		}
		maxTol := 0.0
		for _, expectedAxis := range expected {
			maxTol = math.Max(maxTol, defaultCheckTolerance(check, expectedAxis))
		}
		for i := range actual {
			if !within(actual[i], expected[i], maxTol) {
				return false, actual, maxTol, fmt.Sprintf("axis %d: expected %.6g, got %.6g (tolerance %.6g)", i, expected[i], actual[i], maxTol)
			}
		}
		return true, actual, maxTol, ""
	case "watertight":
		var expected bool
		_ = json.Unmarshal(check.Expected, &expected)
		actual, ok := actuals["watertight"].(bool)
		if !ok || actual != expected {
			return false, actuals["watertight"], 0, fmt.Sprintf("expected watertight=%v, got %v", expected, actuals["watertight"])
		}
		return true, actual, 0, ""
	case "bodyCount":
		var expected float64
		_ = json.Unmarshal(check.Expected, &expected)
		actual, _ := actuals["bodyCount"].(float64)
		if !within(actual, expected, 0) {
			return false, actual, 0, fmt.Sprintf("expected %.0f bodies, got %.0f", expected, actual)
		}
		return true, actual, 0, ""
	case "volume":
		var expected float64
		_ = json.Unmarshal(check.Expected, &expected)
		actual, _ := actuals["volume"].(float64)
		tol := defaultCheckTolerance(check, expected)
		if !within(actual, expected, tol) {
			return false, actual, tol, fmt.Sprintf("expected %.6g mm³, got %.6g mm³ (tolerance %.6g)", expected, actual, tol)
		}
		return true, actual, tol, ""
	case "holeCount":
		var expected float64
		_ = json.Unmarshal(check.Expected, &expected)
		if check.FeatureID != "" {
			h, ok := holes[check.FeatureID]
			if !ok {
				return false, nil, 0, "no active Hole Wizard feature " + check.FeatureID
			}
			if !within(float64(h.Sites), expected, 0) {
				return false, h.Sites, 0, fmt.Sprintf("expected %.0f site(s), got %d", expected, h.Sites)
			}
			return true, h.Sites, 0, ""
		}
		actual, _ := actuals["holeCount"].(float64)
		if !within(actual, expected, 0) {
			return false, actual, 0, fmt.Sprintf("expected %.0f active Hole Wizard site(s), got %.0f", expected, actual)
		}
		return true, actual, 0, ""
	case "holeDiameter", "holePitch", "holeThrough", "boltCircleDiameter":
		h, ok := holes[check.FeatureID]
		if !ok {
			return false, nil, defaultCheckTolerance(check, 0), "no active Hole Wizard feature " + check.FeatureID
		}
		value := h.Diameter
		switch check.Kind {
		case "holeThrough":
			var expected bool
			_ = json.Unmarshal(check.Expected, &expected)
			if h.Through != expected {
				return false, h.Through, 0, fmt.Sprintf("expected through=%v, got %v", expected, h.Through)
			}
			return true, h.Through, 0, ""
		case "holePitch":
			if h.Sites != 2 {
				return false, nil, 0, "holePitch needs exactly two hole sites"
			}
			value = h.Pitch
		case "boltCircleDiameter":
			if h.BoltCircleDiameter == 0 {
				return false, nil, 0, "expected at least three evenly spaced sites on one full bolt circle"
			}
			value = h.BoltCircleDiameter
		}
		var expected float64
		_ = json.Unmarshal(check.Expected, &expected)
		tol := defaultCheckTolerance(check, expected)
		if !within(value, expected, tol) {
			return false, value, tol, fmt.Sprintf("expected %.6g mm, got %.6g mm (tolerance %.6g)", expected, value, tol)
		}
		return true, value, tol, ""
	}
	return false, nil, 0, "unsupported acceptance check"
}

func (a *mcpAdapter) inspectManufacturability(args mcpInspectArgs) *mcp.ToolResult {
	if args.BodyIndex != nil || args.BodyIndices != nil {
		return mcp.ErrorResult("manufacturability checks the full part; omit bodyIndex/bodyIndices")
	}
	if args.Direction != nil || args.Normal != nil || args.Origin != nil || args.Offset != nil {
		return mcp.ErrorResult("manufacturability uses pullDirection and requiredDraftAngleDeg; omit direction/normal/origin/offset")
	}
	if args.MinHoleDiameter != nil && (math.IsNaN(*args.MinHoleDiameter) || math.IsInf(*args.MinHoleDiameter, 0) || *args.MinHoleDiameter <= 0) {
		return mcp.ErrorResult("minHoleDiameter must be a positive finite number in mm")
	}
	if args.MaxBlindHoleDepthDiameterRatio != nil && (math.IsNaN(*args.MaxBlindHoleDepthDiameterRatio) || math.IsInf(*args.MaxBlindHoleDepthDiameterRatio, 0) || *args.MaxBlindHoleDepthDiameterRatio <= 0) {
		return mcp.ErrorResult("maxBlindHoleDepthDiameterRatio must be a positive finite number")
	}
	if args.RequiredDraftAngleDeg != nil && (math.IsNaN(*args.RequiredDraftAngleDeg) || math.IsInf(*args.RequiredDraftAngleDeg, 0) || *args.RequiredDraftAngleDeg <= 0 || *args.RequiredDraftAngleDeg > 90) {
		return mcp.ErrorResult("requiredDraftAngleDeg must be greater than 0 and at most 90 degrees")
	}
	pull := cad.V3(0, 1, 0)
	if args.PullDirection != nil {
		if len(args.PullDirection) != 3 {
			return mcp.ErrorResult("pullDirection requires [x,y,z]")
		}
		pull = parseVec3(args.PullDirection)
		if pull.Len() < 1e-9 || math.IsNaN(pull.X) || math.IsNaN(pull.Y) || math.IsNaN(pull.Z) || math.IsInf(pull.X, 0) || math.IsInf(pull.Y, 0) || math.IsInf(pull.Z, 0) {
			return mcp.ErrorResult("pullDirection must be a nonzero finite vector")
		}
	}

	a.svc.mu.Lock()
	t := a.svc.ws.activeTab()
	if conflict := args.conflictLocked(t); conflict != nil {
		a.svc.mu.Unlock()
		return conflict
	}
	if t.kind != DocKindPart || t.partDoc == nil || t.partBuild == nil {
		a.svc.mu.Unlock()
		return mcp.ErrorResult("manufacturability requires the active part")
	}
	if t.editID != "" || t.edit3DID != "" || t.dragSession != nil {
		a.svc.mu.Unlock()
		return mcp.ErrorResult("Finish the active sketch or drag before checking manufacturability")
	}
	docID, rev := t.id, t.rev
	geometry := a.checkGeometryLocked(t)
	bodyCount := len(t.partBuild.Bodies)
	holes := []partHoleMetric{}
	for _, f := range t.partDoc.Features {
		if f.Kind != cad.FeatHole || f.Suppressed || t.partBuild.RolledBack[f.ID] || f.Error != "" {
			continue
		}
		h, err := holeMetric(t.partDoc, f)
		if err != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(f.Name + ": " + err.Error())
		}
		holes = append(holes, h)
	}
	var draft *cad.DraftAnalysisResult
	if args.RequiredDraftAngleDeg != nil {
		value := cad.AnalyzeDraft(t.partBuild.Bodies, pull, *args.RequiredDraftAngleDeg)
		draft = &value
	}
	a.svc.mu.Unlock()

	issues := []partValidationIssue{}
	checks := []map[string]any{}
	addCheck := func(rule string, passed bool, actual, limit any, message string) {
		row := map[string]any{"rule": rule, "passed": passed, "actual": actual, "limit": limit}
		if !passed {
			row["message"] = message
			issues = append(issues, partValidationIssue{Code: rule, Message: message})
		}
		checks = append(checks, row)
	}
	valid, _ := geometry["valid"].(bool)
	watertight, _ := geometry["watertight"].(bool)
	addCheck("solid_geometry", valid && watertight && bodyCount > 0, map[string]any{"valid": valid, "watertight": watertight, "bodyCount": bodyCount}, map[string]any{"valid": true, "watertight": true, "minBodies": 1}, "Part geometry is not a valid watertight solid.")
	if args.AllowMultipleBodies != nil && !*args.AllowMultipleBodies {
		addCheck("single_body", bodyCount == 1, bodyCount, 1, fmt.Sprintf("Expected one solid body, got %d.", bodyCount))
	}
	if args.MinHoleDiameter != nil {
		minimum := math.Inf(1)
		var offending []string
		for _, h := range holes {
			if h.Diameter < minimum {
				minimum = h.Diameter
			}
			if h.Diameter < *args.MinHoleDiameter-1e-9 {
				offending = append(offending, fmt.Sprintf("%s (D=%.4g mm, %d site(s))", h.FeatureID, h.Diameter, h.Sites))
			}
		}
		actual := any(nil)
		if len(holes) > 0 {
			actual = round4(minimum)
		}
		message := fmt.Sprintf("Hole diameter %.4g mm is below minHoleDiameter %.4g mm: %s.", minimum, *args.MinHoleDiameter, strings.Join(offending, ", "))
		addCheck("minHoleDiameter", len(offending) == 0, actual, *args.MinHoleDiameter, message)
	}
	if args.RequireThroughHoles {
		var offending []string
		for _, h := range holes {
			if !h.Through {
				offending = append(offending, fmt.Sprintf("%s (%d blind site(s))", h.FeatureID, h.Sites))
			}
		}
		message := "Blind Hole Wizard features are present: " + strings.Join(offending, ", ") + "."
		addCheck("through_holes", len(offending) == 0, offending, "all through", message)
	}
	if args.MaxBlindHoleDepthDiameterRatio != nil {
		maxRatio := 0.0
		var offending []string
		for _, h := range holes {
			if h.Through || h.Diameter <= 0 {
				continue
			}
			ratio := h.Depth / h.Diameter
			if ratio > maxRatio {
				maxRatio = ratio
			}
			if ratio > *args.MaxBlindHoleDepthDiameterRatio+1e-9 {
				offending = append(offending, fmt.Sprintf("%s (%.3g, %d site(s))", h.FeatureID, ratio, h.Sites))
			}
		}
		message := fmt.Sprintf("Blind hole depth/diameter ratio %.3g exceeds %.3g: %s.", maxRatio, *args.MaxBlindHoleDepthDiameterRatio, strings.Join(offending, ", "))
		addCheck("maxBlindHoleDepthDiameterRatio", len(offending) == 0, round4(maxRatio), *args.MaxBlindHoleDepthDiameterRatio, message)
	}
	if args.RequiredDraftAngleDeg != nil && draft != nil {
		actual := map[string]any{"requiresDraftFaces": draft.RequiresDraftCount, "requiresDraftArea": round4(draft.RequiresDraftArea), "positiveFaces": draft.PositiveCount, "negativeFaces": draft.NegativeCount}
		message := fmt.Sprintf("%d face(s), area %.4g mm², are below the required %.4g° draft against [%.3g,%.3g,%.3g].", draft.RequiresDraftCount, draft.RequiresDraftArea, draft.RequiredAngleDeg, draft.PullDirection.X, draft.PullDirection.Y, draft.PullDirection.Z)
		addCheck("requiredDraftAngleDeg", draft.RequiresDraftCount == 0, actual, *args.RequiredDraftAngleDeg, message)
	}
	var draftSummary any
	if draft != nil {
		draftSummary = map[string]any{
			"pullDirection": vec3Arr(draft.PullDirection), "requiredAngleDeg": draft.RequiredAngleDeg,
			"positiveCount": draft.PositiveCount, "negativeCount": draft.NegativeCount,
			"requiresDraftCount": draft.RequiresDraftCount, "positiveArea": round4(draft.PositiveArea),
			"negativeArea": round4(draft.NegativeArea), "requiresDraftArea": round4(draft.RequiresDraftArea),
			"summary": draft.Summary,
		}
	}
	out := map[string]any{
		"ok": len(issues) == 0, "docId": docID, "revision": rev, "basis": "mesh", "geometry": geometry,
		"checks": checks, "issues": issues, "holeFeatures": holes[:min(32, len(holes))], "holeFeatureCount": len(holes), "draft": draftSummary,
		"notChecked": []string{"minimum wall thickness", "tool accessibility and undercuts", "sharp internal corner stress", "surface finish", "tolerances and fits", "process-specific cost and material limits"},
		"scope":      "Geometry validity plus only the explicitly supplied DFM rules. Hole rules inspect active Hole Wizard features; patterned copies and arbitrary cuts are not measured. Draft uses tessellated face normals. This is not a manufacturing certification.",
	}
	return mcp.JSONResult(out)
}
