package main

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

// generateBOM returns the canonical BOM computed from the active assembly.
// It is read-only: drawing add_bom inserts the returned design into a sheet.
func (a *mcpAdapter) generateBOM(ctx context.Context, args mcpAssemblyArgs) (*mcp.ToolResult, error) {
	if args.Start < 0 || args.Limit < 0 || args.Limit > 64 {
		return nil, mcp.InvalidParamsError("generate_bom uses zero-based start and limit 1..64")
	}
	if args.Limit == 0 {
		args.Limit = 24
	}
	rev := args.Revision
	if args.IfRevision != nil {
		if rev > 0 && rev != *args.IfRevision {
			return nil, mcp.InvalidParamsError("revision and ifRevision disagree")
		}
		rev = *args.IfRevision
	}
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	t := a.svc.ws.activeTab()
	if t == nil || t.id == "" {
		return mcp.ErrorResult("No active document"), nil
	}
	if (args.DocID != "" && args.DocID != t.id) || (rev > 0 && rev != t.rev) {
		return mcp.JSONErrorResult("revision_conflict", "Active document or revision changed. Inspect the assembly before generating its BOM.", map[string]any{"docId": t.id, "actualRevision": t.rev}), nil
	}
	if t.kind != DocKindAssembly || t.asmDoc == nil || t.asmBuild == nil {
		return mcp.ErrorResult("generate_bom requires the active assembly; for a drawing sheet use drawing action=validate_drawing or add_bom"), nil
	}
	if err := t.asmBuild.CheckConfigurations(); err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	if t.asmDrag != nil {
		return mcp.ErrorResult("Finish the component drag before generating a BOM."), nil
	}
	rows := cad.ComputeBOMTable(t.asmDoc, t.asmBuild, nil)
	if args.RequireExact && len(rows) == 0 {
		return mcp.ErrorResult("No active BOM rows for exact mass."), nil
	}
	massBasis := "mesh"
	warnings := append([]string(nil), t.asmBuild.Warnings...)
	if (args.RequireExact || exchange.Available()) && len(rows) > 0 {
		plan, err := t.asmDoc.BOMPlan(t.asmBuild, rows)
		if err == nil {
			revision := t.rev
			a.svc.mu.Unlock()
			volumes, e := exchange.MeasureBOM(ctx, plan)
			a.svc.mu.Lock()
			if a.svc.ws.activeTab() != t || t.rev != revision || t.asmDrag != nil {
				return mcp.JSONErrorResult("revision_conflict", "Assembly changed during BOM measurement.", map[string]any{"docId": t.id, "actualRevision": t.rev}), nil
			}
			err = e
			if err == nil {
				err = volumes.Apply(plan, rows)
			}
		}
		if err != nil {
			if args.RequireExact || ctx.Err() != nil {
				return mcp.ErrorResult(err.Error()), nil
			}
			warnings = append([]string{"Using mesh mass: " + err.Error()}, warnings...)
		} else {
			massBasis = "occt"
		}
	}
	outRows := make([]map[string]any, 0, min(args.Limit, len(rows)))
	totalQty := 0
	totalMass := 0.0
	for i, row := range rows {
		totalQty += row.Quantity
		totalMass += row.MassKg * float64(row.Quantity)
		if i < args.Start || len(outRows) >= args.Limit {
			continue
		}
		item := map[string]any{
			"item": row.ItemNo, "partName": row.PartName, "quantity": row.Quantity,
			"kgEach": row.MassKg, "totalKg": row.MassKg * float64(row.Quantity),
			"componentIds": row.ComponentIDs[:min(32, len(row.ComponentIDs))],
		}
		if len(row.ComponentIDs) > 32 {
			item["truncatedComponentIds"] = true
		}
		addPropertyText(item, "material", row.Material, false)
		addPropertyText(item, "description", row.Description, false)
		if row.ConfigurationID != "" {
			item["configurationId"] = row.ConfigurationID
		}
		if row.ConfigurationName != "" {
			item["configurationName"] = row.ConfigurationName
		}
		outRows = append(outRows, item)
	}
	if len(warnings) > 8 {
		warnings = warnings[:8]
	}
	return mcp.JSONResult(map[string]any{
		"docId": t.id, "revision": t.rev, "title": t.asmDoc.Title, "basis": "assembly",
		"columns": []string{"item", "partName", "description", "quantity", "material", "kgEach", "totalKg"},
		"rows":    outRows, "rowCount": len(rows), "totalQuantity": totalQty, "totalMassKg": totalMass, "massBasis": massBasis,
		"start": args.Start, "count": len(outRows), "truncated": args.Start+len(outRows) < len(rows),
		"scope":    "Active unsuppressed instances, excluding components marked excludeFromBom; identical part/configuration/material/density/description entries are aggregated. Mass is from each component's resolved material density.",
		"warnings": warnings,
		"next":     "Use drawing action=add_bom or auto_balloon with params.requireExact:true for OCCT mass. Then validate_drawing.",
	}), nil
}

func appendDrawingIssue(issues *[]map[string]any, count *int, code, severity, message string, fields map[string]any) {
	*count++
	row := map[string]any{"code": code, "severity": severity, "message": message}
	for k, v := range fields {
		if v != nil && v != "" {
			row[k] = v
		}
	}
	*issues = append(*issues, row)
}

func sameBOMRows(actual, fresh []cad.BOMRow) []map[string]any {
	drift := []map[string]any{}
	if len(actual) != len(fresh) {
		drift = append(drift, map[string]any{"field": "rowCount", "sheet": len(actual), "source": len(fresh)})
	}
	for i := 0; i < min(len(actual), len(fresh)); i++ {
		a, b := actual[i], fresh[i]
		if a.ItemNo != b.ItemNo {
			drift = append(drift, map[string]any{"row": i + 1, "field": "itemNo", "sheet": a.ItemNo, "source": b.ItemNo})
		}
		if a.Quantity != b.Quantity {
			drift = append(drift, map[string]any{"row": i + 1, "field": "quantity", "sheet": a.Quantity, "source": b.Quantity})
		}
		if a.PartName != b.PartName {
			drift = append(drift, map[string]any{"row": i + 1, "field": "partName", "sheet": a.PartName, "source": b.PartName})
		}
		if a.ConfigurationID != b.ConfigurationID {
			drift = append(drift, map[string]any{"row": i + 1, "field": "configurationId", "sheet": a.ConfigurationID, "source": b.ConfigurationID})
		}
		if a.Material != b.Material {
			drift = append(drift, map[string]any{"row": i + 1, "field": "material", "sheet": a.Material, "source": b.Material})
		}
		if a.Description != b.Description {
			drift = append(drift, map[string]any{"row": i + 1, "field": "description"})
		}
		if !slices.Equal(a.ComponentIDs, b.ComponentIDs) {
			drift = append(drift, map[string]any{"row": i + 1, "field": "componentIds"})
		}
		if math.Abs(a.MassKg-b.MassKg) > math.Max(1e-12, math.Max(math.Abs(a.MassKg), math.Abs(b.MassKg))*1e-9) {
			drift = append(drift, map[string]any{"row": i + 1, "field": "kgEach", "sheet": a.MassKg, "source": b.MassKg})
		}
	}
	return drift
}

func (a *mcpAdapter) validateDrawing(ctx context.Context, args mcpDrawingArgs) (*mcp.ToolResult, error) {
	if len(args.ExpectedDimensions) > 64 {
		return nil, mcp.InvalidParamsError("expectedDimensions accepts up to 64 active-sheet dimensions")
	}
	for id, value := range args.ExpectedDimensions {
		if strings.TrimSpace(id) == "" || len(id) > 128 || value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
			return nil, mcp.InvalidParamsError("expectedDimensions requires dimension IDs and positive nominal values")
		}
	}
	rev := args.Revision
	if args.IfRevision != nil {
		if rev > 0 && rev != *args.IfRevision {
			return nil, mcp.InvalidParamsError("revision and ifRevision disagree")
		}
		rev = *args.IfRevision
	}
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	t := a.svc.ws.activeTab()
	if t == nil {
		return mcp.ErrorResult("No active document"), nil
	}
	if (args.DocID != "" && args.DocID != t.id) || (rev > 0 && rev != t.rev) {
		return mcp.JSONErrorResult("revision_conflict", "Active document or revision changed. Re-inspect the drawing before validation.", map[string]any{"docId": t.id, "actualRevision": t.rev}), nil
	}
	if t.kind != DocKindDrawing || t.drwDoc == nil {
		return mcp.ErrorResult("validate_drawing requires the active drawing"), nil
	}
	issues := []map[string]any{}
	issueCount := 0
	warnings := []string{}
	sheets := make([]map[string]any, 0, len(t.drwDoc.Sheets))
	var activeExportErr error
	for _, sh := range t.drwDoc.Sheets {
		if sh == nil {
			appendDrawingIssue(&issues, &issueCount, "sheet_malformed", "error", "Drawing contains a nil sheet.", nil)
			continue
		}
		built := sh.ID == t.activeSheetID
		var build *cad.DrawingBuildResult
		if built {
			build = t.drwBuild
		}
		paperW, paperH := cad.PaperDimensions(sh.PaperSize, sh.Orientation)
		sheetIssues := []map[string]any{}
		sheetCount := 0
		minFrame, maxFrame := sh.InnerFrame()
		checkFrame := func(kind, id string, lo, hi cad.Vec2) {
			if lo.X >= minFrame.X && lo.Y >= minFrame.Y && hi.X <= maxFrame.X && hi.Y <= maxFrame.Y {
				return
			}
			code, severity := kind+"_outside_frame", "warning"
			if args.RequireInsideFrame {
				severity = "error"
			}
			if lo.X < 0 || lo.Y < 0 || hi.X > paperW || hi.Y > paperH {
				code, severity = kind+"_outside_sheet", "error"
			}
			appendDrawingIssue(&sheetIssues, &sheetCount, code, severity, "Check placement against the inner frame in paper mm. Text extents are estimated.", map[string]any{"sheetId": sh.ID, "id": id, "bounds": []cad.Vec2{lo, hi}, "frame": []cad.Vec2{minFrame, maxFrame}})
		}
		sheetWarnings := []string{}
		dimStats := map[string]int{"total": 0, "linked": 0, "local": 0, "dangling": 0, "invalid": 0}
		dimIDs := map[string]bool{}
		linkedIDs := []string{}
		localIDs := []string{}
		danglingIDs := []string{}
		viewIDs := map[string]bool{}
		bomIDs := map[string]bool{}
		seenSource := map[string]bool{}
		assemblyViews := 0
		for _, view := range sh.Views {
			if view == nil {
				appendDrawingIssue(&sheetIssues, &sheetCount, "view_malformed", "error", "Sheet contains a nil view.", map[string]any{"sheetId": sh.ID})
				continue
			}
			if viewIDs[view.ID] {
				appendDrawingIssue(&sheetIssues, &sheetCount, "view_duplicate_id", "error", "Duplicate view ID "+view.ID, map[string]any{"sheetId": sh.ID, "viewId": view.ID})
			}
			viewIDs[view.ID] = true
			if view.SourceKind == "assembly" {
				assemblyViews++
			}
			if built {
				if build == nil {
					appendDrawingIssue(&sheetIssues, &sheetCount, "drawing_not_built", "error", "Active sheet has no evaluated projection.", map[string]any{"sheetId": sh.ID, "viewId": view.ID})
				} else if view.SourceKind == "part" || view.SourceKind == "assembly" {
					if projection := build.Views[view.ID]; projection == nil {
						appendDrawingIssue(&sheetIssues, &sheetCount, "view_not_projected", "error", "View was not evaluated: "+view.Name, map[string]any{"sheetId": sh.ID, "viewId": view.ID})
					} else if projection.Error != "" {
						appendDrawingIssue(&sheetIssues, &sheetCount, "view_error", "error", projection.Error, map[string]any{"sheetId": sh.ID, "viewId": view.ID})
					} else {
						checkFrame("view", view.ID, projection.BoundsMin, projection.BoundsMax)
					}
				}
			}
			if view.EmbeddedPart != nil || view.EmbeddedAssembly != nil || view.SourceKind == "" {
				continue
			}
			if view.SourceDocID == "" && view.SourcePath == "" {
				appendDrawingIssue(&sheetIssues, &sheetCount, "source_missing", "error", "View has no source document or path: "+view.Name, map[string]any{"sheetId": sh.ID, "viewId": view.ID})
				continue
			}
			key := view.SourceKind + "\x00" + view.SourceDocID + "\x00" + view.SourcePath
			if seenSource[key] {
				continue
			}
			seenSource[key] = true
			switch view.SourceKind {
			case "part":
				if _, _, err := a.svc.ws.ResolvePart(view.SourceDocID, view.SourcePath); err != nil {
					appendDrawingIssue(&sheetIssues, &sheetCount, "source_missing", "error", "Source part is unavailable: "+err.Error(), map[string]any{"sheetId": sh.ID, "viewId": view.ID, "sourceDocId": view.SourceDocID})
				}
			case "assembly":
				if _, _, err := a.svc.ws.ResolveAssembly(view.SourceDocID, view.SourcePath); err != nil {
					appendDrawingIssue(&sheetIssues, &sheetCount, "source_missing", "error", "Source assembly is unavailable: "+err.Error(), map[string]any{"sheetId": sh.ID, "viewId": view.ID, "sourceDocId": view.SourceDocID})
				}
			}
		}
		for _, d := range sh.Dimensions {
			dimStats["total"]++
			if d == nil {
				dimStats["invalid"]++
				appendDrawingIssue(&sheetIssues, &sheetCount, "dimension_malformed", "error", "Sheet contains a nil dimension.", map[string]any{"sheetId": sh.ID})
				continue
			}
			if dimIDs[d.ID] || strings.TrimSpace(d.ID) == "" {
				dimStats["invalid"]++
				appendDrawingIssue(&sheetIssues, &sheetCount, "dimension_duplicate_id", "error", "Duplicate or empty dimension ID "+d.ID, map[string]any{"sheetId": sh.ID, "dimensionId": d.ID})
			}
			dimIDs[d.ID] = true
			if expected, ok := args.ExpectedDimensions[d.ID]; built && ok {
				if d.Status != "linked" || math.Abs(d.Value-expected) > .001 {
					appendDrawingIssue(&sheetIssues, &sheetCount, "dimension_mismatch", "error", "Check the model value and selected references against the requested nominal dimension.", map[string]any{"sheetId": sh.ID, "dimensionId": d.ID, "status": d.Status, "expected": expected, "actual": d.Value, "tolerance": .001})
				}
				if d.OverrideText != "" {
					appendDrawingIssue(&sheetIssues, &sheetCount, "dimension_text_override", "error", "Free text replaces the measured dimension on the sheet. Review the displayed label.", map[string]any{"sheetId": sh.ID, "dimensionId": d.ID})
				}
			}
			invalid := false
			if d.Status == "dangling" {
				dimStats["dangling"]++
				invalid = true
				danglingIDs = append(danglingIDs, d.ID)
				appendDrawingIssue(&sheetIssues, &sheetCount, "dimension_dangling", "error", "Dimension reference is unresolved; reattach it.", map[string]any{"sheetId": sh.ID, "dimensionId": d.ID, "viewId": d.ViewID})
			} else if d.Status == "local" {
				dimStats["local"]++
				localIDs = append(localIDs, d.ID)
				severity := "warning"
				if args.RequireLinkedDimensions {
					severity = "error"
				}
				appendDrawingIssue(&sheetIssues, &sheetCount, "dimension_local", severity, "Dimension stores sheet-local geometry rather than a model reference.", map[string]any{"sheetId": sh.ID, "dimensionId": d.ID, "viewId": d.ViewID})
			} else if d.Status == "linked" {
				dimStats["linked"]++
				linkedIDs = append(linkedIDs, d.ID)
			} else {
				dimStats["invalid"]++
				invalid = true
				appendDrawingIssue(&sheetIssues, &sheetCount, "dimension_status_invalid", "error", fmt.Sprintf("Unknown dimension status %q.", d.Status), map[string]any{"sheetId": sh.ID, "dimensionId": d.ID})
			}
			if err := d.ValidateTolerance(); err != nil {
				dimStats["invalid"]++
				invalid = true
				appendDrawingIssue(&sheetIssues, &sheetCount, "dimension_tolerance_invalid", "error", err.Error(), map[string]any{"sheetId": sh.ID, "dimensionId": d.ID})
			}
			if math.IsNaN(d.Value) || math.IsInf(d.Value, 0) || d.Value < 0 {
				dimStats["invalid"]++
				invalid = true
				appendDrawingIssue(&sheetIssues, &sheetCount, "dimension_value_invalid", "error", "Dimension value is not a finite non-negative number.", map[string]any{"sheetId": sh.ID, "dimensionId": d.ID})
			}
			if d.Status != "dangling" && !invalid {
				if args.RequireInsideFrame {
					lo, hi := sh.LayoutDimension(d, build).LabelBounds(d.DimensionLabel())
					checkFrame("dimension_label", d.ID, lo, hi)
				}
				points := []cad.Vec2{d.P1, d.P2, d.TextPos}
				if d.Kind == "radius" || d.Kind == "diameter" {
					points = append(points, d.Center)
				}
				for _, p := range points {
					if math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) || p.X < -1e-6 || p.Y < -1e-6 || p.X > paperW+1e-6 || p.Y > paperH+1e-6 {
						appendDrawingIssue(&sheetIssues, &sheetCount, "dimension_outside_sheet", "error", "Dimension geometry lies outside the sheet.", map[string]any{"sheetId": sh.ID, "dimensionId": d.ID, "viewId": d.ViewID})
						break
					}
				}
			}
		}
		if built {
			var missing []string
			for id := range args.ExpectedDimensions {
				if !dimIDs[id] {
					missing = append(missing, id)
				}
			}
			slices.Sort(missing)
			for _, id := range missing {
				appendDrawingIssue(&sheetIssues, &sheetCount, "dimension_missing", "error", "Expected dimension was not found on the active sheet.", map[string]any{"sheetId": sh.ID, "dimensionId": id, "expected": args.ExpectedDimensions[id]})
			}
		}
		for _, n := range sh.Notes {
			if n == nil {
				appendDrawingIssue(&sheetIssues, &sheetCount, "note_malformed", "error", "Missing note.", map[string]any{"sheetId": sh.ID})
				continue
			}
			lo, hi := n.PaperBounds()
			checkFrame("note", n.ID, lo, hi)
		}
		for _, b := range sh.Balloons {
			if b != nil {
				lo, hi := b.PaperBounds()
				checkFrame("balloon", b.ID, lo, hi)
			}
			if b == nil || b.Error != "" || b.ItemNo <= 0 {
				message := "Balloon is malformed or no longer matches a BOM item."
				if b != nil && b.Error != "" {
					message = b.Error
				}
				id, viewID := "", ""
				if b != nil {
					id, viewID = b.ID, b.ViewID
				}
				appendDrawingIssue(&sheetIssues, &sheetCount, "balloon_invalid", "error", message, map[string]any{"sheetId": sh.ID, "id": id, "viewId": viewID})
			}
		}
		for _, table := range sh.BOMTables {
			if table == nil {
				appendDrawingIssue(&sheetIssues, &sheetCount, "bom_malformed", "error", "Sheet contains a nil BOM table.", map[string]any{"sheetId": sh.ID})
				continue
			}
			if bomIDs[table.ID] {
				appendDrawingIssue(&sheetIssues, &sheetCount, "bom_duplicate_id", "error", "Duplicate BOM ID "+table.ID, map[string]any{"sheetId": sh.ID, "bomId": table.ID})
			}
			bomIDs[table.ID] = true
			layout := table.Layout()
			if table.OutsideFrame(sh, layout) {
				appendDrawingIssue(&sheetIssues, &sheetCount, "bom_outside_frame", "error", "BOM table extends outside the drawing frame.", map[string]any{"sheetId": sh.ID, "bomId": table.ID})
			}
			if len(table.Rows) == 0 {
				severity := "warning"
				if args.RequireBom {
					severity = "error"
				}
				appendDrawingIssue(&sheetIssues, &sheetCount, "bom_empty", severity, "BOM table has no rows.", map[string]any{"sheetId": sh.ID, "bomId": table.ID})
			}
			view := sh.View(table.ViewID)
			if view == nil {
				appendDrawingIssue(&sheetIssues, &sheetCount, "bom_view_missing", "error", "BOM refers to a missing source view.", map[string]any{"sheetId": sh.ID, "bomId": table.ID, "viewId": table.ViewID})
				continue
			}
			if view.SourceKind != "assembly" {
				appendDrawingIssue(&sheetIssues, &sheetCount, "bom_invalid_source", "error", "BOM source view is not an assembly.", map[string]any{"sheetId": sh.ID, "bomId": table.ID})
				continue
			}
			asmDoc, asmBuild := view.BOMSource(a.svc.ws)
			if asmBuild == nil || asmBuild.CheckConfigurations() != nil {
				message := "Cannot verify BOM because the source assembly configuration is invalid."
				if asmBuild != nil {
					if err := asmBuild.CheckConfigurations(); err != nil {
						message = err.Error()
					}
				}
				appendDrawingIssue(&sheetIssues, &sheetCount, "bom_source_unavailable", "error", message, map[string]any{"sheetId": sh.ID, "bomId": table.ID})
				continue
			}
			fresh, err := table.ComputeRows(asmDoc, asmBuild)
			if err == nil && args.RequireExact {
				if len(table.MeasuredVolumes) == 0 {
					appendDrawingIssue(&sheetIssues, &sheetCount, "bom_mass_approximate", "error", "Use drawing refresh_bom with id, docId and revision to calculate OCCT mass.", map[string]any{"sheetId": sh.ID, "bomId": table.ID})
					continue
				}
				var plan *cad.ExactAssemblyPlan
				plan, err = asmDoc.BOMPlan(asmBuild, fresh)
				if err == nil {
					revision := t.rev
					a.svc.mu.Unlock()
					volumes, e := exchange.MeasureBOM(ctx, plan)
					a.svc.mu.Lock()
					if a.svc.ws.activeTab() != t || t.rev != revision {
						return mcp.JSONErrorResult("revision_conflict", "Drawing changed during BOM verification.", map[string]any{"docId": t.id, "actualRevision": t.rev}), nil
					}
					err = e
					if err == nil {
						err = volumes.Apply(plan, fresh)
					}
				}
			}
			if err != nil {
				appendDrawingIssue(&sheetIssues, &sheetCount, "bom_mass_unavailable", "error", err.Error(), map[string]any{"sheetId": sh.ID, "bomId": table.ID, "next": "drawing action=refresh_bom with id, docId and revision"})
				continue
			}
			if drift := sameBOMRows(table.Rows, fresh); len(drift) > 0 {
				appendDrawingIssue(&sheetIssues, &sheetCount, "bom_stale", "error", "BOM rows differ from the current source assembly.", map[string]any{"sheetId": sh.ID, "bomId": table.ID, "drift": drift[:min(len(drift), 8)], "driftCount": len(drift)})
			}
		}
		if assemblyViews > 0 && len(sh.BOMTables) == 0 {
			severity := "warning"
			if args.RequireBom {
				severity = "error"
			}
			appendDrawingIssue(&sheetIssues, &sheetCount, "bom_missing", severity, "Assembly view exists without a BOM table.", map[string]any{"sheetId": sh.ID})
		} else if args.RequireBom && len(sh.BOMTables) == 0 && len(sh.Background.StaticItemNames()) > 0 {
			appendDrawingIssue(&sheetIssues, &sheetCount, "bom_missing", "error", "The saved item list is read-only. BOM verification requires a table linked to an assembly view.", map[string]any{"sheetId": sh.ID})
		}
		var exportReady any = nil
		if built && build != nil {
			activeExportErr = sh.CheckExport(build)
			exportReady = activeExportErr == nil
			if activeExportErr != nil {
				appendDrawingIssue(&sheetIssues, &sheetCount, "export_blocked", "error", activeExportErr.Error(), map[string]any{"sheetId": sh.ID})
			}
			for _, warning := range build.Warnings {
				if len(sheetWarnings) < 16 {
					sheetWarnings = append(sheetWarnings, warning)
				}
			}
		}
		issues = append(issues, sheetIssues...)
		issueCount += sheetCount
		warnings = append(warnings, sheetWarnings...)
		sheetErrors := 0
		for _, issue := range sheetIssues {
			if issue["severity"] == "error" {
				sheetErrors++
			}
		}
		info := map[string]any{
			"id": sh.ID, "name": sh.Name, "paperSize": sh.PaperSize, "orientation": sh.Orientation,
			"built": built, "exportReady": exportReady, "ok": sheetErrors == 0,
			"viewCount": len(sh.Views), "bomCount": len(sh.BOMTables), "dimensions": dimStats,
			"errorCount": sheetErrors, "warningCount": len(sheetIssues) - sheetErrors,
		}
		if built {
			info["sheetWidth"], info["sheetHeight"] = paperW, paperH
		}
		if len(linkedIDs) > 0 {
			info["linkedDimensionIds"] = linkedIDs[:min(32, len(linkedIDs))]
		}
		if len(localIDs) > 0 {
			info["localDimensionIds"] = localIDs[:min(32, len(localIDs))]
		}
		if len(danglingIDs) > 0 {
			info["danglingDimensionIds"] = danglingIDs[:min(32, len(danglingIDs))]
		}
		if max(len(linkedIDs), len(localIDs), len(danglingIDs)) > 32 {
			info["truncatedDimensionIds"] = true
		}
		sheets = append(sheets, info)
	}
	errors := 0
	for _, issue := range issues {
		if issue["severity"] == "error" {
			errors++
		}
	}
	warningCount := len(issues) - errors
	truncated := false
	if len(issues) > 64 {
		issues = issues[:64]
		truncated = true
	}
	out := map[string]any{
		"ok": errors == 0, "docId": t.id, "revision": t.rev, "title": t.drwDoc.Title,
		"basis": "drawing", "exportReady": t.drwBuild != nil && activeExportErr == nil,
		"sheets": sheets, "issueCount": issueCount, "errorCount": errors,
		"warningCount": warningCount, "issues": issues, "warnings": warnings[:min(16, len(warnings))],
		"scope": "Active view projections, source links, dimensions, tolerances, estimated note and balloon bounds, BOM freshness and export readiness. Other sheets receive structural, source, annotation and BOM checks. Overlaps require visual review.",
	}
	if truncated {
		out["truncatedIssues"] = true
	}
	return mcp.JSONResult(out), nil
}
