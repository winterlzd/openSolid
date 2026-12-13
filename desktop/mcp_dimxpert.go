package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

type mcpDimXpertArgs struct {
	Action              string                 `json:"action,omitempty"` // "auto"|"size"|"location"|"datum"|"gdt"|"delete"|"clear"|"display"
	DimXpertAction      string                 `json:"dimxpertAction,omitempty"`
	ID                  string                 `json:"id,omitempty"`
	ItemKind            string                 `json:"itemKind,omitempty"` // "datum"|"dimension"|"gdt"
	FaceTopoID          string                 `json:"faceTopoId,omitempty"`
	FaceTopoID2         string                 `json:"faceTopoId2,omitempty"`
	EdgeTopoID          string                 `json:"edgeTopoId,omitempty"`
	Label               string                 `json:"label,omitempty"`
	SubKind             string                 `json:"subKind,omitempty"`
	DatumRef            string                 `json:"datumRef,omitempty"`
	Tolerance           *cad.DimXpertTolerance `json:"tolerance,omitempty"`
	TolValue            float64                `json:"tolValue,omitempty"`
	Characteristic      string                 `json:"characteristic,omitempty"`
	DiameterZone        bool                   `json:"diameterZone,omitempty"`
	MaterialCondition   string                 `json:"materialCondition,omitempty"`
	Datum1              string                 `json:"datum1,omitempty"`
	Datum2              string                 `json:"datum2,omitempty"`
	Datum3              string                 `json:"datum3,omitempty"`
	PartType            string                 `json:"partType,omitempty"`
	ToleranceType       string                 `json:"toleranceType,omitempty"`
	DefaultLinearTol    float64                `json:"defaultLinearTol,omitempty"`
	DefaultAngularTol   float64                `json:"defaultAngularTol,omitempty"`
	DefaultGDTTol       float64                `json:"defaultGdtTol,omitempty"`
	ShowAnnotations     *bool                  `json:"showAnnotations,omitempty"`
	ShowToleranceStatus *bool                  `json:"showToleranceStatus,omitempty"`
	Count               int                    `json:"count,omitempty"`
}

func (a *mcpAdapter) execDimXpertLocked(t *docTab, payload json.RawMessage) (string, error) {
	if t == nil || t.partDoc == nil {
		return "", fmt.Errorf("当前活动文档不是零件")
	}
	var wrapper struct {
		DimXpert json.RawMessage `json:"dimxpert,omitempty"`
	}
	_ = json.Unmarshal(payload, &wrapper)
	var args mcpDimXpertArgs
	if len(wrapper.DimXpert) > 0 && string(wrapper.DimXpert) != "null" {
		if err := json.Unmarshal(wrapper.DimXpert, &args); err != nil {
			return "", err
		}
	} else {
		if err := json.Unmarshal(payload, &args); err != nil {
			return "", err
		}
	}
	act := strings.ToLower(strings.TrimSpace(args.DimXpertAction))
	if act == "" {
		act = strings.ToLower(strings.TrimSpace(args.Action))
	}
	if act == "" {
		act = "auto"
	}
	if t.partBuild == nil {
		a.svc.rebuildTabLocked(t)
	}
	switch act {
	case "auto", "auto_scheme":
		dx, err := cad.AutoDimXpertScheme(t.partDoc, t.partBuild, cad.DimXpertSchemeSettings{
			PartType:          args.PartType,
			ToleranceType:     args.ToleranceType,
			DefaultLinearTol:  args.DefaultLinearTol,
			DefaultAngularTol: args.DefaultAngularTol,
			DefaultGDTTol:     args.DefaultGDTTol,
		})
		if err != nil {
			return "", err
		}
		t.last = fmt.Sprintf("DimXpert 自动尺寸方案：%d 基准 · %d 尺寸 · %d 几何公差", len(dx.Datums), len(dx.Dimensions), len(dx.GDTs))
		return "dimxpert:auto", nil

	case "datum":
		dt, err := cad.CreateDimXpertDatum(t.partDoc, t.partBuild, cad.TopoID(strings.TrimSpace(args.FaceTopoID)), args.Label)
		if err != nil {
			return "", err
		}
		t.partDoc.DimXpert.ShowAnnotations = true
		t.last = "已添加 DimXpert 基准 " + dt.Label
		return dt.ID, nil

	case "size":
		var tol cad.DimXpertTolerance
		if args.Tolerance != nil {
			tol = *args.Tolerance
		} else if args.TolValue > 0 {
			tol = cad.DimXpertTolerance{Kind: "symmetric", Plus: args.TolValue}
		}
		dim, err := cad.CreateDimXpertSize(
			t.partDoc, t.partBuild,
			cad.TopoID(strings.TrimSpace(args.FaceTopoID)),
			cad.TopoID(strings.TrimSpace(args.FaceTopoID2)),
			cad.TopoID(strings.TrimSpace(args.EdgeTopoID)),
			args.SubKind, tol,
		)
		if err != nil {
			return "", err
		}
		if args.Count > 1 {
			dim.Count = args.Count
		}
		t.partDoc.DimXpert.ShowAnnotations = true
		t.last = "已添加 DimXpert 大小尺寸 " + cad.FormatDimXpertDimension(dim)
		return dim.ID, nil

	case "location":
		var tol cad.DimXpertTolerance
		if args.Tolerance != nil {
			tol = *args.Tolerance
		} else if args.TolValue > 0 {
			tol = cad.DimXpertTolerance{Kind: "symmetric", Plus: args.TolValue}
		}
		dim, err := cad.CreateDimXpertLocation(
			t.partDoc, t.partBuild,
			cad.TopoID(strings.TrimSpace(args.FaceTopoID)),
			cad.TopoID(strings.TrimSpace(args.FaceTopoID2)),
			args.DatumRef, args.SubKind, tol,
		)
		if err != nil {
			return "", err
		}
		t.partDoc.DimXpert.ShowAnnotations = true
		t.last = "已添加 DimXpert 位置尺寸 " + cad.FormatDimXpertDimension(dim)
		return dim.ID, nil

	case "gdt":
		g, err := cad.CreateDimXpertGDT(
			t.partDoc, t.partBuild,
			cad.TopoID(strings.TrimSpace(args.FaceTopoID)),
			args.Characteristic, args.TolValue, args.DiameterZone, args.MaterialCondition,
			args.Datum1, "", args.Datum2, "", args.Datum3, "",
		)
		if err != nil {
			return "", err
		}
		t.partDoc.DimXpert.ShowAnnotations = true
		t.last = "已添加 DimXpert 几何公差 " + cad.FormatDimXpertGDT(g)
		return g.ID, nil

	case "delete":
		dx := t.partDoc.DimXpert
		if dx == nil || args.ID == "" {
			return "", fmt.Errorf("未找到要删除的 DimXpert 项：%s", args.ID)
		}
		removed := false
		outD := dx.Datums[:0]
		for _, dt := range dx.Datums {
			if dt != nil && dt.ID == args.ID {
				removed = true
				continue
			}
			outD = append(outD, dt)
		}
		dx.Datums = outD
		outDim := dx.Dimensions[:0]
		for _, dm := range dx.Dimensions {
			if dm != nil && dm.ID == args.ID {
				removed = true
				continue
			}
			outDim = append(outDim, dm)
		}
		dx.Dimensions = outDim
		outG := dx.GDTs[:0]
		for _, g := range dx.GDTs {
			if g != nil && g.ID == args.ID {
				removed = true
				continue
			}
			outG = append(outG, g)
		}
		dx.GDTs = outG
		if !removed {
			return "", fmt.Errorf("未找到 DimXpert 项：%s", args.ID)
		}
		t.last = "已删除 DimXpert 项 " + args.ID
		return args.ID, nil

	case "clear":
		t.partDoc.DimXpert = nil
		t.last = "已清空 DimXpert 标注"
		return "", nil

	case "display":
		dx := t.partDoc.EnsureDimXpert()
		if args.ShowAnnotations != nil {
			dx.ShowAnnotations = *args.ShowAnnotations
		}
		if args.ShowToleranceStatus != nil {
			dx.ShowToleranceStatus = *args.ShowToleranceStatus
		}
		t.last = "已更新 DimXpert 显示设置"
		return "", nil

	default:
		return "", fmt.Errorf("未知 DimXpert 操作：%s", act)
	}
}

func (a *mcpAdapter) compactDimXpertLocked(t *docTab) map[string]any {
	if t == nil || t.partDoc == nil {
		return map[string]any{}
	}
	view := buildDimXpertView(t.partDoc, t.partBuild)
	datums := make([]map[string]any, 0, len(view.Datums))
	for _, dt := range view.Datums {
		item := map[string]any{
			"id":       dt.ID,
			"label":    dt.Label,
			"faceId":   string(dt.FaceID),
			"faceKind": string(dt.FaceKind),
		}
		if dt.Error != "" {
			item["error"] = dt.Error
		}
		datums = append(datums, item)
	}
	dims := make([]map[string]any, 0, len(view.Dimensions))
	for _, dm := range view.Dimensions {
		dcp := dm
		item := map[string]any{
			"id":      dm.ID,
			"kind":    dm.Kind,
			"subKind": dm.SubKind,
			"faceId":  string(dm.FaceID),
			"nominal": round4(dm.Nominal),
			"text":    cad.FormatDimXpertDimension(&dcp),
		}
		if dm.FaceID2 != "" {
			item["faceId2"] = string(dm.FaceID2)
		}
		if dm.DatumRef != "" {
			item["datumRef"] = dm.DatumRef
		}
		if dm.Error != "" {
			item["error"] = dm.Error
		}
		dims = append(dims, item)
	}
	gdts := make([]map[string]any, 0, len(view.GDTs))
	for _, g := range view.GDTs {
		gcp := g
		item := map[string]any{
			"id":             g.ID,
			"characteristic": g.Characteristic,
			"faceId":         string(g.FaceID),
			"tolerance":      round4(g.Tolerance),
			"text":           cad.FormatDimXpertGDT(&gcp),
		}
		if g.Error != "" {
			item["error"] = g.Error
		}
		gdts = append(gdts, item)
	}
	return map[string]any{
		"showAnnotations":     view.ShowAnnotations,
		"showToleranceStatus": view.ShowToleranceStatus,
		"scheme":              view.Scheme,
		"datums":              datums,
		"dimensions":          dims,
		"gdts":                gdts,
		"toleranceStatus": map[string]any{
			"fully":      view.FullyCount,
			"under":      view.UnderCount,
			"over":       view.OverCount,
			"totalFaces": view.TotalFaces,
		},
		"warnings": view.Warnings,
	}
}

func (a *mcpAdapter) handleDrawingAnnotationAction(args mcpDrawingArgs) (*mcp.ToolResult, bool, error) {
	act := strings.ToLower(strings.TrimSpace(args.Action))
	switch act {
	case "add_gdt":
		var g cad.DrawingGDT
		if args.GDT != nil {
			g = *args.GDT
		} else if len(args.Annotation) > 0 {
			if err := json.Unmarshal(args.Annotation, &g); err != nil {
				return nil, true, mcp.InvalidParamsError("invalid gdt: %v", err)
			}
		} else {
			return nil, true, mcp.InvalidParamsError("gdt or annotation is required")
		}
		snap, err := a.svc.AddDrawingGDT(g)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "delete_gdt":
		if _, err := a.svc.DeleteDrawingGDT(args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil

	case "add_datum":
		var dt cad.DrawingDatum
		if args.Datum != nil {
			dt = *args.Datum
		} else if len(args.Annotation) > 0 {
			if err := json.Unmarshal(args.Annotation, &dt); err != nil {
				return nil, true, mcp.InvalidParamsError("invalid datum: %v", err)
			}
		} else {
			return nil, true, mcp.InvalidParamsError("datum or annotation is required")
		}
		snap, err := a.svc.AddDrawingDatum(dt)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "delete_datum":
		if _, err := a.svc.DeleteDrawingDatum(args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil

	case "add_surface_finish":
		var sf cad.DrawingSurfaceFinish
		if args.SurfaceFinish != nil {
			sf = *args.SurfaceFinish
		} else if len(args.Annotation) > 0 {
			if err := json.Unmarshal(args.Annotation, &sf); err != nil {
				return nil, true, mcp.InvalidParamsError("invalid surfaceFinish: %v", err)
			}
		} else {
			return nil, true, mcp.InvalidParamsError("surfaceFinish or annotation is required")
		}
		snap, err := a.svc.AddDrawingSurfaceFinish(sf)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "delete_surface_finish":
		if _, err := a.svc.DeleteDrawingSurfaceFinish(args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil

	case "add_weld":
		var w cad.DrawingWeld
		if args.Weld != nil {
			w = *args.Weld
		} else if len(args.Annotation) > 0 {
			if err := json.Unmarshal(args.Annotation, &w); err != nil {
				return nil, true, mcp.InvalidParamsError("invalid weld: %v", err)
			}
		} else {
			return nil, true, mcp.InvalidParamsError("weld or annotation is required")
		}
		snap, err := a.svc.AddDrawingWeld(w)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "delete_weld":
		if _, err := a.svc.DeleteDrawingWeld(args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil

	case "add_hole_callout":
		var hc cad.DrawingHoleCallout
		if args.HoleCallout != nil {
			hc = *args.HoleCallout
		} else if len(args.Annotation) > 0 {
			_ = json.Unmarshal(args.Annotation, &hc)
		}
		if hc.ViewID == "" {
			hc.ViewID = args.ViewID
		}
		if hc.TextPos.Len() < 1e-6 && len(args.Pos) >= 2 {
			hc.TextPos = parseVec2(args.Pos)
		}
		snap, err := a.svc.AddDrawingHoleCallout(hc)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "delete_hole_callout":
		if _, err := a.svc.DeleteDrawingHoleCallout(args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil

	case "add_centerline":
		var cl cad.DrawingCenterline
		if args.Centerline != nil {
			cl = *args.Centerline
		} else if len(args.Annotation) > 0 {
			if err := json.Unmarshal(args.Annotation, &cl); err != nil {
				return nil, true, mcp.InvalidParamsError("invalid centerline: %v", err)
			}
		} else {
			return nil, true, mcp.InvalidParamsError("centerline or annotation is required")
		}
		snap, err := a.svc.AddDrawingCenterline(cl)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "auto_centerlines":
		snap, err := a.svc.AutoDrawingCenterlines(args.ViewID)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "delete_centerline":
		if _, err := a.svc.DeleteDrawingCenterline(args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil

	case "add_hole_table":
		snap, err := a.svc.AddDrawingHoleTable(args.ViewID, parseVec2(args.Origin), parseVec2(args.Pos), args.TagPrefix)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "delete_hole_table":
		if _, err := a.svc.DeleteDrawingHoleTable(args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil

	case "add_revision_table":
		snap, err := a.svc.AddDrawingRevisionTable(parseVec2(args.Pos))
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "add_revision_row":
		var row cad.RevisionTableRow
		if args.RevisionRow != nil {
			row = *args.RevisionRow
		} else if len(args.Annotation) > 0 {
			_ = json.Unmarshal(args.Annotation, &row)
		}
		snap, err := a.svc.AddDrawingRevisionRow(args.ID, row)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "delete_revision_table":
		if _, err := a.svc.DeleteDrawingRevisionTable(args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil

	case "delete_annotation":
		id := strings.TrimSpace(args.ID)
		var derr error
		switch {
		case strings.HasPrefix(id, "gdt"):
			_, derr = a.svc.DeleteDrawingGDT(id)
		case strings.HasPrefix(id, "dtm"):
			_, derr = a.svc.DeleteDrawingDatum(id)
		case strings.HasPrefix(id, "sf"):
			_, derr = a.svc.DeleteDrawingSurfaceFinish(id)
		case strings.HasPrefix(id, "wld"):
			_, derr = a.svc.DeleteDrawingWeld(id)
		case strings.HasPrefix(id, "hc"):
			_, derr = a.svc.DeleteDrawingHoleCallout(id)
		case strings.HasPrefix(id, "cl"):
			_, derr = a.svc.DeleteDrawingCenterline(id)
		case strings.HasPrefix(id, "htbl"):
			_, derr = a.svc.DeleteDrawingHoleTable(id)
		case strings.HasPrefix(id, "revtbl"):
			_, derr = a.svc.DeleteDrawingRevisionTable(id)
		default:
			derr = fmt.Errorf("未识别的工程图标注 ID：%s", id)
		}
		if derr != nil {
			return mcp.ErrorResult(derr.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil
	}
	return nil, false, nil
}

func appendDrawingAnnotationsInspect(out map[string]any, sh *cad.DrawingSheet) {
	if sh == nil {
		return
	}
	out["gdtCount"] = len(sh.GDTs)
	out["datumCount"] = len(sh.Datums)
	out["surfaceFinishCount"] = len(sh.SurfaceFinishes)
	out["weldCount"] = len(sh.Welds)
	out["holeCalloutCount"] = len(sh.HoleCallouts)
	out["centerlineCount"] = len(sh.Centerlines)
	out["holeTableCount"] = len(sh.HoleTables)
	out["revisionTableCount"] = len(sh.RevisionTables)
	if len(sh.GDTs) > 0 {
		items := make([]map[string]any, 0, len(sh.GDTs))
		for _, g := range sh.GDTs {
			items = append(items, map[string]any{"id": g.ID, "characteristic": g.Characteristic, "tolerance": g.Tolerance, "datum1": g.Datum1})
		}
		out["gdts"] = items
	}
	if len(sh.Datums) > 0 {
		items := make([]map[string]any, 0, len(sh.Datums))
		for _, d := range sh.Datums {
			items = append(items, map[string]any{"id": d.ID, "label": d.Label})
		}
		out["datums"] = items
	}
	if len(sh.HoleCallouts) > 0 {
		items := make([]map[string]any, 0, len(sh.HoleCallouts))
		for _, hc := range sh.HoleCallouts {
			items = append(items, map[string]any{"id": hc.ID, "text": cad.FormatHoleCalloutText(hc)})
		}
		out["holeCallouts"] = items
	}
	if len(sh.HoleTables) > 0 {
		items := make([]map[string]any, 0, len(sh.HoleTables))
		for _, ht := range sh.HoleTables {
			items = append(items, map[string]any{"id": ht.ID, "viewId": ht.ViewID, "rowCount": len(ht.Rows), "rows": ht.Rows})
		}
		out["holeTables"] = items
	}
	if len(sh.RevisionTables) > 0 {
		items := make([]map[string]any, 0, len(sh.RevisionTables))
		for _, rt := range sh.RevisionTables {
			items = append(items, map[string]any{"id": rt.ID, "rowCount": len(rt.Rows), "rows": rt.Rows})
		}
		out["revisionTables"] = items
	}
}
