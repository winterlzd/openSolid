package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

// --- 1. workspace ---

type mcpWorkspaceArgs struct {
	Params     cad.DesignChange `json:"params,omitempty"`
	RecoveryID string           `json:"recoveryId,omitempty"`
	Action     string           `json:"action"`
	DocKind    string           `json:"docKind,omitempty"`
	DocID      string           `json:"docId,omitempty"`
	Path       string           `json:"path,omitempty"`
	Units      string           `json:"units,omitempty"`
	Replace    bool             `json:"replace,omitempty"`
}

func (a *mcpAdapter) handleWorkspace(_ context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	args, err := mcp.DecodeArgs[mcpWorkspaceArgs](raw)
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(strings.TrimSpace(args.Action)) {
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
		state, err := a.svc.Configure(args.Params, args.DocID, 0)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(map[string]any{"configurationId": state.Design.ActiveID, "revision": state.Revision, "volume": round4(state.Volume)}), nil
	case "status":
		return mcp.JSONResult(a.compactWorkspace()), nil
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
		if args.Replace && (kind == "" || kind == "part") {
			a.svc.New()
			return mcp.JSONResult(a.mutationSummary("")), nil
		}
		if _, err := a.svc.NewDoc(kind); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil
	case "open":
		if strings.TrimSpace(args.Path) == "" {
			return nil, mcp.InvalidParamsError("path is required for action=open")
		}
		if _, err := a.svc.OpenPath(args.Path); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil
	case "save":
		path := strings.TrimSpace(args.Path)
		if path == "" {
			a.svc.mu.Lock()
			path = a.svc.ws.activeTab().path
			a.svc.mu.Unlock()
		}
		if path == "" {
			return nil, mcp.InvalidParamsError("path is required for action=save on unsaved document")
		}
		if err := a.svc.SavePath(path); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		res := a.mutationSummary("")
		return mcp.JSONResult(map[string]any{"path": path, "summary": res}), nil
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
	case "undo":
		a.svc.Undo()
		return mcp.JSONResult(a.mutationSummary("")), nil
	case "redo":
		a.svc.Redo()
		return mcp.JSONResult(a.mutationSummary("")), nil
	case "rebuild", "force_rebuild":
		var state Snapshot
		if strings.EqualFold(strings.TrimSpace(args.Action), "force_rebuild") {
			state = a.svc.RebuildAll()
		} else {
			state = a.svc.RebuildChanged()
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
	Kind       string    `json:"kind"` // point|face|edge|refPoint
	RefPointID string    `json:"refPointId,omitempty"`
	Point      []float64 `json:"point,omitempty"`
	Normal     []float64 `json:"normal,omitempty"`
	FaceTopoID string    `json:"faceTopoId,omitempty"`
	EdgeTopoID string    `json:"edgeTopoId,omitempty"`
	A          []float64 `json:"a,omitempty"`
	B          []float64 `json:"b,omitempty"`
	Area       float64   `json:"area,omitempty"`
	Radius     float64   `json:"radius,omitempty"`
}

type mcpInspectArgs struct {
	Image      bool               `json:"image,omitempty"`
	FrameStats bool               `json:"frameStats,omitempty"`
	ID         string             `json:"id,omitempty"`
	SketchID   string             `json:"sketchId,omitempty"`
	What       string             `json:"what"`
	BodyIndex  *int               `json:"bodyIndex,omitempty"`
	PlanarOnly bool               `json:"planarOnly,omitempty"`
	Normal     []float64          `json:"normal,omitempty"`
	Origin     []float64          `json:"origin,omitempty"`
	FeatureID  string             `json:"featureId,omitempty"`
	Density    float64            `json:"density,omitempty"`
	CSYSID     string             `json:"csysId,omitempty"`
	Angle      float64            `json:"angle,omitempty"` // W2-B: draft_analysis required angle
	Refs       []mcpMeasureRefArg `json:"refs,omitempty"`
	Standard   string             `json:"standard,omitempty"`
	Size       string             `json:"size,omitempty"`
	Limit      int                `json:"limit,omitempty"`
}

func (a *mcpAdapter) handleInspect(ctx context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	args, err := mcp.DecodeArgs[mcpInspectArgs](flattenMCPParams(raw))
	if err != nil {
		return nil, err
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 50
	}
	bodyIdx := -1
	if args.BodyIndex != nil {
		bodyIdx = *args.BodyIndex
	}

	what := strings.ToLower(strings.TrimSpace(args.What))
	if args.Image && what != "state" {
		return nil, mcp.InvalidParamsError("image requires what=state")
	}
	switch what {
	case "state":
		return a.inspectState(ctx, args), nil
	case "", "summary":
		return mcp.JSONResult(a.compactActiveDoc()), nil
	case "runtime":
		return mcp.JSONResult(a.runtimeInfo(ctx, args.FrameStats)), nil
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
	case "dimxpert":
		a.svc.mu.Lock()
		t, err := a.svc.requirePartTab()
		if err != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(err.Error()), nil
		}
		if t.partBuild == nil {
			a.svc.rebuildTabLocked(t)
		}
		out := a.compactDimXpertLocked(t)
		a.svc.mu.Unlock()
		return mcp.JSONResult(out), nil
	case "design":
		a.svc.mu.Lock()
		t, err := a.svc.requirePartTab()
		if err != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(err.Error()), nil
		}
		state := t.partDoc.DesignState()
		a.svc.mu.Unlock()
		if args.FeatureID != "" || args.SketchID != "" {
			id := args.FeatureID
			if id == "" {
				id = args.SketchID
			}
			kept := state.Parameters[:0]
			for _, p := range state.Parameters {
				if strings.HasPrefix(p.Key, id+".") {
					kept = append(kept, p)
				}
			}
			state.Parameters = kept
		}
		limit = min(limit, 128)
		return mcp.JSONResult(map[string]any{
			"activeId": state.ActiveID, "configurations": state.Configurations, "parameters": state.Parameters[:min(limit, len(state.Parameters))], "variables": state.Variables[:min(limit, len(state.Variables))],
			"truncated": len(state.Parameters) > limit || len(state.Variables) > limit,
		}), nil
	case "profile":
		return a.inspectSketchProfile(args.SketchID, limit)
	case "exact":
		report, err := a.svc.InspectExact()
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(report), nil

	// Sheet Metal
	case "sheet_metal", "flat_pattern":
		return a.inspectSheetMetal()

	// W3-A: Weldments
	case "cut_list":
		cl, err := a.svc.GetWeldmentCutList()
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(cl), nil
	case "weldment_profiles":
		profiles := a.svc.GetWeldmentProfiles()
		return mcp.JSONResult(map[string]any{
			"standards": cad.WeldmentProfileStandards(),
			"count":     len(profiles),
			"profiles":  profiles,
		}), nil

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
			tess = append(tess, t.partBuild.BodyTess...)
			if bodyIdx < 0 {
				tess = append(tess, t.partBuild.SurfaceTess...)
			}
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
			tess = append(tess, t.partBuild.BodyTess...)
			if bodyIdx < 0 {
				tess = append(tess, t.partBuild.SurfaceTess...)
			}
		}
		edges := collectCompactEdges(tess, bodyIdx, strings.TrimSpace(args.FeatureID), limit)
		a.svc.mu.Unlock()
		return mcp.JSONResult(map[string]any{"count": len(edges), "edges": edges}), nil

	case "surfaces":
		a.svc.mu.Lock()
		t, rerr := a.svc.requirePartTab()
		if rerr != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(rerr.Error()), nil
		}
		surfs := []map[string]any{}
		if t.partBuild != nil {
			for i, sb := range t.partBuild.SurfaceBodies {
				if sb == nil || sb.Mesh == nil {
					continue
				}
				if args.FeatureID != "" && sb.FeatureID != args.FeatureID && sb.ID != args.FeatureID {
					continue
				}
				if len(surfs) >= limit {
					break
				}
				var faceCnt, edgeCnt, openEdgeCnt int
				if i < len(t.partBuild.SurfaceTess) && t.partBuild.SurfaceTess[i] != nil {
					faceCnt = len(t.partBuild.SurfaceTess[i].FaceGroups)
					edgeCnt = len(t.partBuild.SurfaceTess[i].EdgeGroups)
					openEdgeCnt = len(t.partBuild.SurfaceTess[i].OpenEdges) / 6
				}
				bMin, bMax := sb.Mesh.Bounds()
				surfs = append(surfs, map[string]any{
					"index":     i,
					"id":        sb.ID,
					"name":      sb.Name,
					"featureId": sb.FeatureID,
					"closed":    sb.Closed,
					"area":      round4(sb.Mesh.Area()),
					"triangles": len(sb.Mesh.Tris),
					"faces":     faceCnt,
					"edges":     edgeCnt,
					"openEdges": openEdgeCnt,
					"hidden":    t.hiddenIDs["surface:"+sb.ID],
					"bounds":    mcpBounds{Min: vec3Arr(bMin), Max: vec3Arr(bMax)},
				})
			}
		}
		a.svc.mu.Unlock()
		return mcp.JSONResult(map[string]any{"count": len(surfs), "surfaces": surfs}), nil

	case "features":
		a.svc.mu.Lock()
		t, rerr := a.svc.requirePartTab()
		if rerr != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(rerr.Error()), nil
		}
		out := make([]map[string]any, 0, min(limit, len(t.partDoc.Features)))
		for _, f := range t.partDoc.Features {
			if args.FeatureID != "" && f.ID != args.FeatureID {
				continue
			}
			if args.Limit > 0 && len(out) == limit {
				a.svc.mu.Unlock()
				return mcp.JSONResult(map[string]any{"count": limit, "features": out, "truncated": true}), nil
			}
			item := map[string]any{
				"id":         f.ID,
				"name":       f.Name,
				"kind":       string(f.Kind),
				"op":         f.Op,
				"sketchId":   f.SketchID,
				"suppressed": f.Suppressed,
			}
			if f.Depth != 0 {
				item["depth"] = round4(f.Depth)
			}
			if f.Angle != 0 {
				item["angle"] = round4(f.Angle)
			}
			if f.Radius != 0 {
				item["radius"] = round4(f.Radius)
			}
			if f.Distance != 0 {
				item["distance"] = round4(f.Distance)
			}
			if f.Thickness != 0 {
				item["thickness"] = round4(f.Thickness)
			}
			if f.HoleDiameter != 0 {
				item["diameter"] = round4(f.HoleDiameter)
			}
			if f.HoleStandard != "" {
				item["holeStandard"] = f.HoleStandard
				item["holeSize"] = f.HoleSize
				item["holeType"] = f.HoleType
			}
			if f.SourceFeature != "" {
				item["sourceFeature"] = f.SourceFeature
				item["count"] = f.Count
			}
			if f.SurfaceID != "" {
				item["surfaceId"] = f.SurfaceID
			}
			if len(f.SurfaceIDs) > 0 {
				item["surfaceIds"] = f.SurfaceIDs
			}
			if f.TrimMode != "" {
				item["trimMode"] = f.TrimMode
			}
			if f.TryFormSolid {
				item["tryFormSolid"] = true
			}
			if f.ThickenSide != "" {
				item["thickenSide"] = f.ThickenSide
			}
			if f.CapEnds {
				item["capEnds"] = true
			}
			if f.Error != "" {
				item["error"] = f.Error
			}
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
		out := make([]map[string]any, 0, min(limit, len(t.partDoc.Sketches)))
		for _, sk := range t.partDoc.Sketches {
			if args.SketchID != "" && sk.ID != args.SketchID {
				continue
			}
			if args.Limit > 0 && len(out) == limit {
				a.svc.mu.Unlock()
				return mcp.JSONResult(map[string]any{"count": limit, "sketches": out, "truncated": true}), nil
			}
			ents := make([]map[string]any, 0, len(sk.Entities))
			for _, e := range sk.Entities {
				item := map[string]any{"id": e.ID, "kind": string(e.Kind)}
				if ref := e.Projection; ref != nil {
					item["edgeTopoId"] = ref.EdgeID
					if ref.FaceID != "" {
						item["faceTopoId"] = ref.FaceID
					}
				}
				if e.Kind == cad.EntityEllipse {
					item["rx"], item["ry"], item["rotation"] = round4(e.Rx), round4(e.Ry), e.Rotation
				}
				if len(e.Pts) > 0 {
					pts := make([][2]float64, len(e.Pts))
					for i, p := range e.Pts {
						pts[i] = vec2Arr(p)
					}
					item["pts"] = pts
				}
				if e.Radius > 0 {
					item["radius"] = round4(e.Radius)
				}
				if e.Construction {
					item["construction"] = true
				}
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
			if sk.SupportRef != nil {
				info["supportRef"] = sk.SupportRef.Clone()
			}
			if t.partBuild != nil && t.partBuild.SupportErrors[sk.ID] != "" {
				info["supportError"] = t.partBuild.SupportErrors[sk.ID]
			}
			// W2-C: Expose dynamic mirror axis & block instances compactly
			if sk.DynamicMirrorAxisID != "" {
				info["dynamicMirrorAxisId"] = sk.DynamicMirrorAxisID
			}
			if len(sk.BlockInstances) > 0 {
				info["blockInstances"] = sk.BlockInstances
			}
			out = append(out, info)
		}
		// W2-C: Include compact summary of 3D sketches & sketch blocks if present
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

	case "sketches3d": // W2-C: Compact 3D sketches inspector (zero raw mesh arrays)
		a.svc.mu.Lock()
		t, rerr := a.svc.requirePartTab()
		if rerr != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(rerr.Error()), nil
		}
		out3d := make([]map[string]any, 0, len(t.partDoc.Sketches3D))
		for _, sk3 := range t.partDoc.Sketches3D {
			if sk3 == nil || (args.SketchID != "" && sk3.ID != args.SketchID) {
				continue
			}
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

	case "ref_geom":
		a.svc.mu.Lock()
		t, rerr := a.svc.requirePartTab()
		if rerr != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(rerr.Error()), nil
		}
		planes := make([]map[string]any, 0, len(t.partDoc.RefPlanes))
		for _, rp := range t.partDoc.RefPlanes {
			item := map[string]any{
				"id":     rp.ID,
				"name":   rp.Name,
				"kind":   rp.Kind,
				"origin": vec3Arr(rp.Plane.Origin),
				"normal": vec3Arr(rp.Plane.Normal()),
				"hidden": rp.Hidden,
			}
			if t.partBuild != nil && t.partBuild.PlaneErrors[rp.ID] != "" {
				item["error"] = t.partBuild.PlaneErrors[rp.ID]
			}
			planes = append(planes, item)
		}
		axes := make([]map[string]any, 0, len(t.partDoc.RefAxes))
		for _, ra := range t.partDoc.RefAxes {
			item := map[string]any{
				"id":     ra.ID,
				"name":   ra.Name,
				"kind":   ra.Kind,
				"origin": vec3Arr(ra.Origin),
				"dir":    vec3Arr(ra.Dir),
				"hidden": ra.Hidden,
			}
			if t.partBuild != nil && t.partBuild.AxisErrors[ra.ID] != "" {
				item["error"] = t.partBuild.AxisErrors[ra.ID]
			}
			axes = append(axes, item)
		}
		points := make([]map[string]any, 0, len(t.partDoc.RefPoints))
		for _, pt := range t.partDoc.RefPoints {
			item := map[string]any{
				"id":         pt.ID,
				"name":       pt.Name,
				"kind":       pt.Kind,
				"pos":        vec3Arr(pt.Pos),
				"hidden":     pt.Hidden,
				"suppressed": pt.Suppressed,
			}
			if t.partBuild != nil && t.partBuild.PointErrors[pt.ID] != "" {
				item["error"] = t.partBuild.PointErrors[pt.ID]
			}
			if t.partBuild != nil && t.partBuild.RolledBack[pt.ID] {
				item["rolledBack"] = true
			}
			points = append(points, item)
		}
		csyses := make([]map[string]any, 0, len(t.partDoc.RefCSYS))
		for _, cs := range t.partDoc.RefCSYS {
			item := map[string]any{
				"id":         cs.ID,
				"name":       cs.Name,
				"originKind": cs.OriginKind,
				"origin":     vec3Arr(cs.Origin),
				"xAxis":      vec3Arr(cs.XAxis),
				"yAxis":      vec3Arr(cs.YAxis),
				"zAxis":      vec3Arr(cs.ZAxis),
				"hidden":     cs.Hidden,
				"suppressed": cs.Suppressed,
			}
			if t.partBuild != nil && t.partBuild.CSYSErrors[cs.ID] != "" {
				item["error"] = t.partBuild.CSYSErrors[cs.ID]
			}
			if t.partBuild != nil && t.partBuild.RolledBack[cs.ID] {
				item["rolledBack"] = true
			}
			csyses = append(csyses, item)
		}
		a.svc.mu.Unlock()
		return mcp.JSONResult(map[string]any{
			"refPlanes": planes,
			"refAxes":   axes,
			"refPoints": points,
			"refCsys":   csyses,
		}), nil

	case "mass":
		// Use MassPropertiesInCSYS which also resolves assigned part/body material density when args.Density <= 0.
		mp := a.svc.MassPropertiesInCSYS(args.Density, args.CSYSID)
		if mp.Error != "" {
			return mcp.ErrorResult(mp.Error), nil
		}
		resMap := map[string]any{
			"volume":        round4(mp.Volume),
			"area":          round4(mp.Area),
			"mass":          round4(mp.Mass),
			"density":       round4(mp.Density),
			"centerOfMass":  vec3Arr(mp.CenterOfMass),
			"boundsMin":     vec3Arr(mp.BoundsMin),
			"boundsMax":     vec3Arr(mp.BoundsMax),
			"inertiaCom":    mp.InertiaCOM,
			"inertiaOrigin": mp.InertiaOrig,
		}
		if mp.CSYSID != "" {
			resMap["csysId"] = mp.CSYSID
			resMap["csysName"] = mp.CSYSName
		}
		a.svc.mu.Lock()
		if t := a.svc.ws.activeTab(); t != nil && t.kind == DocKindPart && t.partDoc != nil && t.partDoc.MaterialID != "" {
			if spec, ok := cad.LookupMaterial(t.partDoc.MaterialID); ok {
				resMap["materialId"] = spec.ID
				resMap["materialName"] = spec.Name
			}
		}
		a.svc.mu.Unlock()
		return mcp.JSONResult(resMap), nil

	// W2-B: compact inspection of 3D curves, standard materials, and draft analysis (ZERO raw mesh arrays)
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
		catalog := a.svc.ListMaterials()
		var activeID string
		var bodyMats map[string]string
		a.svc.mu.Lock()
		if t := a.svc.ws.activeTab(); t != nil && t.kind == DocKindPart && t.partDoc != nil {
			activeID = t.partDoc.MaterialID
			bodyMats = t.partDoc.BodyMaterials
		}
		a.svc.mu.Unlock()
		return mcp.JSONResult(map[string]any{
			"activeMaterialId": activeID,
			"bodyMaterials":    bodyMats,
			"materials":        catalog,
		}), nil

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
		if len(args.Refs) == 0 {
			return nil, mcp.InvalidParamsError("refs (1 or 2 targets) required for what=measure")
		}
		a.svc.mu.Lock()
		t := a.svc.ws.activeTab()
		var build *cad.BuildResult
		if t != nil && t.kind == DocKindPart {
			build = t.partBuild
		}
		mRefs := make([]MeasureRef, 0, len(args.Refs))
		for _, r := range args.Refs {
			mr := MeasureRef{
				Kind:   strings.ToLower(strings.TrimSpace(r.Kind)),
				Point:  parseVec3(r.Point),
				Normal: parseVec3(r.Normal),
				Area:   r.Area,
				Radius: r.Radius,
			}
			if r.RefPointID != "" {
				pt := a.svc.findRefPoint(r.RefPointID)
				if pt == nil {
					a.svc.mu.Unlock()
					return mcp.ErrorResult(fmt.Sprintf("refPointId %q not found", r.RefPointID)), nil
				}
				mr.Kind = "point"
				mr.Point = pt.Pos
			} else if r.FaceTopoID != "" {
				fg, ok := findFaceByTopoID(build, r.FaceTopoID, -1)
				if !ok {
					a.svc.mu.Unlock()
					return mcp.ErrorResult(fmt.Sprintf("faceTopoId %q not found", r.FaceTopoID)), nil
				}
				mr.Kind = "face"
				mr.Point = fg.Origin
				mr.Normal = fg.Normal
				mr.Area = fg.Area
				mr.Radius = fg.Radius
				mr.Face = cad.FaceRef{TopoID: fg.ID, Point: fg.Origin, Normal: fg.Normal}
			} else if r.EdgeTopoID != "" {
				edges, eerr := resolveEdgesLocked(build, []string{r.EdgeTopoID}, "", -1)
				if eerr != nil {
					a.svc.mu.Unlock()
					return mcp.ErrorResult(eerr.Error()), nil
				}
				mr.Kind = "edge"
				mr.Edge = edges[0]
			} else if len(r.A) == 3 && len(r.B) == 3 {
				mr.Kind = "edge"
				mr.Edge = cad.EdgeRef{A: parseVec3(r.A), B: parseVec3(r.B)}
			}
			if mr.Kind == "" {
				mr.Kind = "point"
			}
			mRefs = append(mRefs, mr)
		}
		a.svc.mu.Unlock()
		mRes, merr := a.svc.MeasureInCSYS(mRefs, args.CSYSID)
		if merr != nil {
			return mcp.ErrorResult(merr.Error()), nil
		}
		return mcp.JSONResult(map[string]any{
			"kind":     mRes.Kind,
			"distance": round4(mRes.Distance),
			"dx":       round4(mRes.Dx),
			"dy":       round4(mRes.Dy),
			"dz":       round4(mRes.Dz),
			"angle":    round4(mRes.Angle),
			"area":     round4(mRes.Area),
			"length":   round4(mRes.Length),
			"radius":   round4(mRes.Radius),
			"center":   vec3Arr(mRes.Center),
			"label":    mRes.Label,
		}), nil

	case "section":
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
	if t == nil || t.kind != DocKindPart || t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
		return map[string]any{
			"valid":      false,
			"watertight": false,
			"bodyCount":  0,
			"summary":    "没有实体可检查",
		}
	}
	var triCount, openEdges, inverted int
	var totalVol, minVol float64
	first := true
	for _, b := range t.partBuild.Bodies {
		if b == nil {
			continue
		}
		d := b.Diagnose()
		triCount += d.Triangles
		openEdges += d.OpenEdges
		if d.Inverted {
			inverted++
		}
		totalVol += d.Volume
		if first || d.Volume < minVol {
			minVol = d.Volume
			first = false
		}
	}
	bodyCount := len(t.partBuild.Bodies)
	watertight := bodyCount > 0 && openEdges == 0 && inverted == 0
	valid := watertight && minVol > 1e-6
	summary := fmt.Sprintf("检查通过：%d 个实体有效 · %d 个三角面 · 0 条开边 · 体积 %.2f mm³", bodyCount, triCount, totalVol)
	if !valid {
		summary = fmt.Sprintf("几何存在问题：%d 条开边 · %d 个反向实体 · 最小体积 %.2f mm³", openEdges, inverted, minVol)
	}
	return map[string]any{
		"valid":          valid,
		"watertight":     watertight,
		"bodyCount":      bodyCount,
		"triangleCount":  triCount,
		"openEdges":      openEdges,
		"invertedBodies": inverted,
		"minVolume":      round4(minVol),
		"totalVolume":    round4(totalVol),
		"summary":        summary,
	}
}

func collectCompactFaces(tess []*cad.Tessellation, bodyIdx int, planarOnly bool, normFilter *cad.Vec3, featureID string, limit int) []map[string]any {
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
	out := []map[string]any{}
	problems := cad.TopologyProblems(tess)
	for bi, ts := range tess {
		if ts == nil || (bodyIdx >= 0 && bi != bodyIdx) {
			continue
		}
		for ei, eg := range ts.EdgeGroups {
			if featureID != "" && eg.FeatureID != featureID && !strings.Contains(string(eg.ID), featureID+":") {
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
				"length":    round4(eg.Length),
				"convex":    eg.Convex,
			}
			if reason := problems[eg.ID]; reason != "" {
				item["problem"] = reason
			}
			if eg.Radius > 0 {
				item["radius"] = round4(eg.Radius)
				item["center"] = vec3Arr(eg.Center)
			}
			out = append(out, item)
			if limit > 0 && len(out) >= limit {
				return out
			}
		}
	}
	return out
}

// --- 6. manage_feature ---

type mcpManageFeatureArgs struct {
	IfRevision *int            `json:"ifRevision,omitempty"`
	Cascade    bool            `json:"cascade,omitempty"`
	Action     string          `json:"action"`
	FeatureID  string          `json:"featureId,omitempty"`
	BeforeID   string          `json:"beforeId,omitempty"`
	Name       string          `json:"name,omitempty"`
	Visible    *bool           `json:"visible,omitempty"`
	Kind       string          `json:"kind,omitempty"`
	Params     json.RawMessage `json:"params,omitempty"`
}

func (a *mcpAdapter) handleManageFeature(ctx context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	args, err := mcp.DecodeArgs[mcpManageFeatureArgs](raw)
	if err != nil {
		return nil, err
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if args.IfRevision != nil && action != "update" {
		return nil, mcp.InvalidParamsError("ifRevision requires action=update")
	}
	switch action {
	case "get":
		if args.FeatureID == "" {
			return nil, mcp.InvalidParamsError("featureId is required for action=get")
		}
		in, err := a.svc.GetFeature(args.FeatureID)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(map[string]any{"featureId": args.FeatureID, "params": in}), nil

	case "update":
		if args.FeatureID == "" {
			return nil, mcp.InvalidParamsError("featureId is required for action=update")
		}
		return a.singleStep(ctx, "manage_feature", raw, "修改特征 "+args.FeatureID, args.IfRevision), nil

	case "delete":
		if args.FeatureID == "" {
			return nil, mcp.InvalidParamsError("featureId is required for action=delete")
		}
		kind := strings.TrimSpace(args.Kind)
		if kind == "" {
			kind = "feature"
		}
		if _, err := a.svc.ChangeHistory(cad.HistoryChange{Action: "delete", ID: args.FeatureID, Kind: kind, Cascade: args.Cascade}, "", 0); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "suppress":
		if args.FeatureID == "" {
			return nil, mcp.InvalidParamsError("featureId is required for action=suppress")
		}
		kind := strings.TrimSpace(args.Kind)
		if kind == "" {
			kind = "feature"
		}
		if _, err := a.svc.ChangeHistory(cad.HistoryChange{Action: "suppress", ID: args.FeatureID, Kind: kind, Cascade: args.Cascade}, "", 0); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.FeatureID)), nil

	case "reorder":
		if args.FeatureID == "" {
			return nil, mcp.InvalidParamsError("featureId is required for action=reorder")
		}
		if _, err := a.svc.ReorderFeature(args.FeatureID, args.BeforeID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.FeatureID)), nil

	case "rollback":
		a.svc.RollbackTo(args.FeatureID)
		return mcp.JSONResult(a.mutationSummary(args.FeatureID)), nil

	case "rename":
		kind := strings.TrimSpace(args.Kind)
		if kind == "" {
			kind = "feature"
		}
		if _, err := a.svc.RenameItem(kind, args.FeatureID, args.Name); err != nil {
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
		a.svc.SetVisible(kind, args.FeatureID, vis)
		return mcp.JSONResult(a.mutationSummary(args.FeatureID)), nil

	// Sheet Metal
	case "set_flatten":
		flat := true
		if args.Visible != nil {
			flat = *args.Visible
		} else if len(args.Params) > 0 {
			var p struct {
				Flattened *bool `json:"flattened"`
			}
			if err := json.Unmarshal(args.Params, &p); err == nil && p.Flattened != nil {
				flat = *p.Flattened
			}
		}
		if _, err := a.svc.SetFlatten(flat); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "toggle_flatten":
		if _, err := a.svc.ToggleFlatten(); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	default:
		return nil, mcp.InvalidParamsError("unknown manage_feature action %q", args.Action)
	}
}

func (a *mcpAdapter) execManageFeatureLocked(t *docTab, args mcpManageFeatureArgs) (string, error) {
	action := strings.ToLower(strings.TrimSpace(args.Action))
	switch action {
	case "update":
		existing := t.partDoc.Feature(args.FeatureID)
		if existing == nil {
			return "", fmt.Errorf("feature %q not found", args.FeatureID)
		}
		cur := featureToInput(existing)
		if len(args.Params) > 0 {
			if err := json.Unmarshal(args.Params, &cur); err != nil {
				return "", err
			}
		}
		updated, err := a.svc.featureFromInput(t, existing.ID, cur)
		if err != nil {
			return "", err
		}
		if err := stageFeature(t, updated, true); err != nil {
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

type mcpRefGeomArgs struct {
	EdgeTopoID       string      `json:"edgeTopoId,omitempty"`
	Cascade          bool        `json:"cascade,omitempty"`
	Action           string      `json:"action"`
	ID               string      `json:"id,omitempty"`
	Name             string      `json:"name,omitempty"`
	Kind             string      `json:"kind,omitempty"`
	Base             string      `json:"base,omitempty"`
	FaceTopoID       string      `json:"faceTopoId,omitempty"`
	SecondID         string      `json:"secondId,omitempty"`
	SecondEdgeTopoID string      `json:"secondEdgeTopoId,omitempty"`
	AxisID           string      `json:"axisId,omitempty"`
	SecondAxisID     string      `json:"secondAxisId,omitempty"`
	PlaneRef         string      `json:"planeRef,omitempty"`
	PointRef         string      `json:"pointRef,omitempty"`
	Pos              []float64   `json:"pos,omitempty"`
	VertexHint       []float64   `json:"vertexHint,omitempty"`
	VertexEdgeTopoID string      `json:"vertexEdgeTopoId,omitempty"`
	VertexEnd        int         `json:"vertexEnd,omitempty"`
	Ratio            float64     `json:"ratio,omitempty"`
	Distance         float64     `json:"distance,omitempty"`
	UseDist          bool        `json:"useDist,omitempty"`
	Offset           float64     `json:"offset,omitempty"`
	Angle            float64     `json:"angle,omitempty"`
	Flip             bool        `json:"flip,omitempty"`
	Points           [][]float64 `json:"points,omitempty"`
	Origin           []float64   `json:"origin,omitempty"`
	Normal           []float64   `json:"normal,omitempty"`
	Dir              []float64   `json:"dir,omitempty"`
	Plane1           string      `json:"plane1,omitempty"`
	Plane2           string      `json:"plane2,omitempty"`
	A                []float64   `json:"a,omitempty"`
	B                []float64   `json:"b,omitempty"`
	OriginKind       string      `json:"originKind,omitempty"`
	OriginRefID      string      `json:"originRefId,omitempty"`
	OriginFaceTopoID string      `json:"originFaceTopoId,omitempty"`
	OriginEdgeTopoID string      `json:"originEdgeTopoId,omitempty"`
	OriginEnd        int         `json:"originEnd,omitempty"`
	XAxisKind        string      `json:"xAxisKind,omitempty"`
	XAxisRefID       string      `json:"xAxisRefId,omitempty"`
	XAxisVec         []float64   `json:"xAxisVec,omitempty"`
	FlipX            bool        `json:"flipX,omitempty"`
	YAxisKind        string      `json:"yAxisKind,omitempty"`
	YAxisRefID       string      `json:"yAxisRefId,omitempty"`
	YAxisVec         []float64   `json:"yAxisVec,omitempty"`
	FlipY            bool        `json:"flipY,omitempty"`
	ZAxisKind        string      `json:"zAxisKind,omitempty"`
	ZAxisRefID       string      `json:"zAxisRefId,omitempty"`
	ZAxisVec         []float64   `json:"zAxisVec,omitempty"`
	FlipZ            bool        `json:"flipZ,omitempty"`
	// W2-B: 3D curve & material parameters
	SketchID         string          `json:"sketchId,omitempty"`
	SecondSketchID   string          `json:"secondSketchId,omitempty"`
	Radius           float64         `json:"radius,omitempty"`
	Axis             []float64       `json:"axis,omitempty"`
	HelixMode        string          `json:"helixMode,omitempty"`
	Pitch            float64         `json:"pitch,omitempty"`
	Height           float64         `json:"height,omitempty"`
	Revolutions      float64         `json:"revolutions,omitempty"`
	StartAngleDeg    float64         `json:"startAngleDeg,omitempty"`
	CounterClockwise bool            `json:"ccw,omitempty"`
	Reverse          bool            `json:"reverse,omitempty"`
	TaperAngleDeg    float64         `json:"taperAngleDeg,omitempty"`
	TaperOutward     bool            `json:"taperOutward,omitempty"`
	ProjMode         string          `json:"projMode,omitempty"`
	FaceTopoIDs      []string        `json:"faceTopoIds,omitempty"`
	EdgeTopoIDs      []string        `json:"edgeTopoIds,omitempty"`
	CurveIDs         []string        `json:"curveIds,omitempty"`
	MaterialID       string          `json:"materialId,omitempty"`
	BodyID           string          `json:"bodyId,omitempty"`
	Params           json.RawMessage `json:"params,omitempty"`
}

func mergeMCPRefGeomParams(args mcpRefGeomArgs) (mcpRefGeomArgs, error) {
	if len(args.Params) == 0 {
		return args, nil
	}
	merged := args
	merged.Params = nil
	if err := json.Unmarshal(args.Params, &merged); err != nil {
		return args, fmt.Errorf("invalid ref_geom params: %w", err)
	}
	if merged.Action == "" {
		merged.Action = args.Action
	}
	if merged.ID == "" {
		merged.ID = args.ID
	}
	if merged.Name == "" {
		merged.Name = args.Name
	}
	return merged, nil
}

func buildMCPRefPointInput(args mcpRefGeomArgs) RefPointInput {
	in := RefPointInput{
		Name:       args.Name,
		Kind:       args.Kind,
		Pos:        parseVec3(args.Pos),
		FaceID:     args.FaceTopoID,
		EdgeID:     args.EdgeTopoID,
		SecondEdge: args.SecondEdgeTopoID,
		AxisID:     args.AxisID,
		SecondAxis: args.SecondAxisID,
		PlaneRef:   normalizePlaneArg(args.PlaneRef),
		PointRef:   args.PointRef,
		VertexEdge: args.VertexEdgeTopoID,
		VertexEnd:  args.VertexEnd,
		Ratio:      args.Ratio,
		Distance:   args.Distance,
		UseDist:    args.UseDist,
		Flip:       args.Flip,
	}
	if len(args.Pos) == 0 && len(args.Origin) > 0 {
		in.Pos = parseVec3(args.Origin)
	}
	if len(args.VertexHint) > 0 {
		v := parseVec3(args.VertexHint)
		in.VertexHint = &v
	}
	if in.PlaneRef == "" && args.Base != "" {
		in.PlaneRef = normalizePlaneArg(args.Base)
	}
	return in
}

func buildMCPRefCSYSInput(args mcpRefGeomArgs) RefCSYSInput {
	normAxisRef := func(kind, ref string) string {
		if kind == "plane_normal" {
			return normalizePlaneArg(ref)
		}
		return ref
	}
	in := RefCSYSInput{
		Name:         args.Name,
		OriginKind:   args.OriginKind,
		OriginPoint:  parseVec3(args.Origin),
		OriginRefID:  args.OriginRefID,
		OriginFaceID: args.OriginFaceTopoID,
		OriginEdgeID: args.OriginEdgeTopoID,
		OriginEnd:    args.OriginEnd,
		XAxisKind:    args.XAxisKind,
		XAxisRefID:   normAxisRef(args.XAxisKind, args.XAxisRefID),
		XAxisVec:     parseVec3(args.XAxisVec),
		FlipX:        args.FlipX,
		YAxisKind:    args.YAxisKind,
		YAxisRefID:   normAxisRef(args.YAxisKind, args.YAxisRefID),
		YAxisVec:     parseVec3(args.YAxisVec),
		FlipY:        args.FlipY,
		ZAxisKind:    args.ZAxisKind,
		ZAxisRefID:   normAxisRef(args.ZAxisKind, args.ZAxisRefID),
		ZAxisVec:     parseVec3(args.ZAxisVec),
		FlipZ:        args.FlipZ,
	}
	if len(args.Origin) == 0 && len(args.Pos) > 0 {
		in.OriginPoint = parseVec3(args.Pos)
	}
	if in.OriginFaceID == "" && args.FaceTopoID != "" && (in.OriginKind == "face_center" || in.OriginKind == "arc_center") {
		in.OriginFaceID = args.FaceTopoID
	}
	if in.OriginEdgeID == "" && args.EdgeTopoID != "" && (in.OriginKind == "vertex" || in.OriginKind == "arc_center") {
		in.OriginEdgeID = args.EdgeTopoID
	}
	return in
}

func (a *mcpAdapter) handleRefGeom(_ context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	args, err := mcp.DecodeArgs[mcpRefGeomArgs](flattenMCPParams(raw))
	if err != nil {
		return nil, err
	}
	args, err = mergeMCPRefGeomParams(args)
	if err != nil {
		return nil, mcp.InvalidParamsError("%s", err.Error())
	}
	switch strings.ToLower(strings.TrimSpace(args.Action)) {
	case "add_plane":
		in, ierr := a.buildRefPlaneInput(args)
		if ierr != nil {
			return mcp.ErrorResult(ierr.Error()), nil
		}
		snap, err := a.svc.AddRefPlane(in)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "add_axis":
		in := RefAxisInput{
			EdgeID: args.EdgeTopoID,
			Name:   args.Name,
			Kind:   args.Kind,
			Plane1: normalizePlaneArg(args.Plane1),
			Plane2: normalizePlaneArg(args.Plane2),
			Origin: parseVec3(args.Origin),
			Dir:    parseVec3(args.Dir),
			A:      parseVec3(args.A),
			B:      parseVec3(args.B),
		}
		snap, err := a.svc.AddRefAxis(in)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "delete_plane":
		if args.ID == "" {
			return nil, mcp.InvalidParamsError("id is required for action=delete_plane")
		}
		if _, err := a.svc.ChangeHistory(cad.HistoryChange{Action: "delete", ID: args.ID, Kind: "refPlane", Cascade: args.Cascade}, "", 0); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "delete_axis":
		if args.ID == "" {
			return nil, mcp.InvalidParamsError("id is required for action=delete_axis")
		}
		if _, err := a.svc.ChangeHistory(cad.HistoryChange{Action: "delete", ID: args.ID, Kind: "refAxis", Cascade: args.Cascade}, "", 0); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "add_point":
		snap, err := a.svc.AddRefPoint(buildMCPRefPointInput(args))
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "update_point":
		if args.ID == "" {
			return nil, mcp.InvalidParamsError("id is required for action=update_point")
		}
		if _, err := a.svc.UpdateRefPoint(args.ID, buildMCPRefPointInput(args)); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.ID)), nil

	case "delete_point":
		if args.ID == "" {
			return nil, mcp.InvalidParamsError("id is required for action=delete_point")
		}
		if _, err := a.svc.ChangeHistory(cad.HistoryChange{Action: "delete", ID: args.ID, Kind: "refPoint", Cascade: args.Cascade}, "", 0); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "add_csys":
		snap, err := a.svc.AddRefCSYS(buildMCPRefCSYSInput(args))
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "update_csys":
		if args.ID == "" {
			return nil, mcp.InvalidParamsError("id is required for action=update_csys")
		}
		if _, err := a.svc.UpdateRefCSYS(args.ID, buildMCPRefCSYSInput(args)); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.ID)), nil

	case "delete_csys":
		if args.ID == "" {
			return nil, mcp.InvalidParamsError("id is required for action=delete_csys")
		}
		if _, err := a.svc.ChangeHistory(cad.HistoryChange{Action: "delete", ID: args.ID, Kind: "refCsys", Cascade: args.Cascade}, "", 0); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	// W2-B: 3D curves & material library actions on ref_geom
	case "add_curve":
		in, cerr := a.buildCurve3DInput(args)
		if cerr != nil {
			return mcp.ErrorResult(cerr.Error()), nil
		}
		snap, err := a.svc.AddCurve3D(in)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "delete_curve":
		if args.ID == "" {
			return nil, mcp.InvalidParamsError("id is required for action=delete_curve")
		}
		if _, err := a.svc.DeleteCurve3D(args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "set_material":
		if strings.TrimSpace(args.MaterialID) == "" {
			return nil, mcp.InvalidParamsError("materialId is required for action=set_material")
		}
		if _, err := a.svc.SetMaterial(args.MaterialID, args.BodyID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "clear_material":
		if _, err := a.svc.ClearMaterial(args.BodyID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	default:
		return nil, mcp.InvalidParamsError("unknown ref_geom action %q", args.Action)
	}
}

func (a *mcpAdapter) buildRefPlaneInput(args mcpRefGeomArgs) (RefPlaneInput, error) {
	pts := make([]cad.Vec3, len(args.Points))
	for i, p := range args.Points {
		pts[i] = parseVec3(p)
	}
	in := RefPlaneInput{
		Name:     args.Name,
		Kind:     args.Kind,
		Base:     normalizePlaneArg(args.Base),
		SecondID: normalizePlaneArg(args.SecondID),
		Offset:   args.Offset,
		Angle:    args.Angle,
		Flip:     args.Flip,
		Points:   pts,
		Origin:   parseVec3(args.Origin),
		Normal:   parseVec3(args.Normal),
	}
	if args.FaceTopoID != "" {
		a.svc.mu.Lock()
		t := a.svc.ws.activeTab()
		var build *cad.BuildResult
		if t != nil {
			build = t.partBuild
		}
		fg, ok := findFaceByTopoID(build, args.FaceTopoID, -1)
		a.svc.mu.Unlock()
		if !ok || !fg.Planar {
			return RefPlaneInput{}, fmt.Errorf("faceTopoId %q not found or non-planar", args.FaceTopoID)
		}
		in.BaseFace = &cad.FaceRef{TopoID: fg.ID, Point: fg.Origin, Normal: fg.Normal}
	}
	return in, nil
}

func (a *mcpAdapter) execRefGeomLocked(t *docTab, args mcpRefGeomArgs) (string, error) {
	var merr error
	args, merr = mergeMCPRefGeomParams(args)
	if merr != nil {
		return "", merr
	}
	switch strings.ToLower(strings.TrimSpace(args.Action)) {
	case "add_plane":
		pts := make([]cad.Vec3, len(args.Points))
		for i, p := range args.Points {
			pts[i] = parseVec3(p)
		}
		kind := args.Kind
		if kind == "" {
			if len(pts) >= 3 {
				kind = "threePoint"
			} else if args.Angle != 0 {
				kind = "angle"
			} else if parseVec3(args.Normal).Len() > 0.5 {
				kind = "normal"
			} else {
				kind = "offset"
			}
		}
		if kind == "normal" && len(pts) < 2 && parseVec3(args.Normal).Len() > 0.5 {
			pts = []cad.Vec3{parseVec3(args.Origin), parseVec3(args.Normal)}
		}
		var baseFace *cad.FaceRef
		if args.FaceTopoID != "" {
			fg, ok := findFaceByTopoID(t.partBuild, args.FaceTopoID, -1)
			if !ok || !fg.Planar {
				return "", fmt.Errorf("faceTopoId %q not found or non-planar", args.FaceTopoID)
			}
			baseFace = &cad.FaceRef{TopoID: fg.ID, Point: fg.Origin, Normal: fg.Normal}
		}
		base := normalizePlaneArg(args.Base)
		if base == "" && kind != "threePoint" && kind != "normal" && baseFace == nil {
			base = "Front"
		}
		rp := &cad.RefPlane{
			ID:       t.partDoc.NewID("rp"),
			Name:     strings.TrimSpace(args.Name),
			Kind:     kind,
			BaseRef:  base,
			BaseFace: baseFace,
			SecondID: normalizePlaneArg(args.SecondID),
			Offset:   args.Offset,
			AngleDeg: args.Angle,
			Flip:     args.Flip,
			Points:   pts,
		}
		if rp.Name == "" {
			rp.Name = fmt.Sprintf("基准面%d", len(t.partDoc.RefPlanes)+1)
		}
		if err := cad.BuildRefPlane(t.partDoc, t.partBuild, rp); err != nil {
			return "", err
		}
		t.partDoc.RefPlanes = append(t.partDoc.RefPlanes, rp)
		return rp.ID, nil

	case "add_axis":
		ra, err := newReferenceAxis(t, RefAxisInput{Name: args.Name, Kind: args.Kind, Plane1: normalizePlaneArg(args.Plane1), Plane2: normalizePlaneArg(args.Plane2), EdgeID: args.EdgeTopoID, Origin: parseVec3(args.Origin), Dir: parseVec3(args.Dir), A: parseVec3(args.A), B: parseVec3(args.B)})
		if err != nil {
			return "", err
		}
		ra.ID = t.partDoc.NewID("ra")
		t.partDoc.RefAxes = append(t.partDoc.RefAxes, ra)
		return ra.ID, nil

	case "add_point":
		rp, err := buildRefPointFromInput(t, t.partDoc.NewID("rpt"), buildMCPRefPointInput(args))
		if err != nil {
			return "", err
		}
		t.partDoc.RefPoints = append(t.partDoc.RefPoints, rp)
		return rp.ID, nil

	case "add_csys":
		cs, err := buildRefCSYSFromInput(t, t.partDoc.NewID("rcsys"), buildMCPRefCSYSInput(args))
		if err != nil {
			return "", err
		}
		t.partDoc.RefCSYS = append(t.partDoc.RefCSYS, cs)
		return cs.ID, nil

	// W2-B: batch 3D curve & material actions in build_part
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
		if strings.TrimSpace(args.BodyID) == "" {
			t.partDoc.MaterialID = spec.ID
		} else {
			if t.partDoc.BodyMaterials == nil {
				t.partDoc.BodyMaterials = map[string]string{}
			}
			t.partDoc.BodyMaterials[args.BodyID] = spec.ID
		}
		return spec.ID, nil

	case "clear_material":
		if strings.TrimSpace(args.BodyID) == "" {
			t.partDoc.MaterialID = ""
		} else if t.partDoc.BodyMaterials != nil {
			delete(t.partDoc.BodyMaterials, args.BodyID)
		}
		return "", nil

	default:
		return "", fmt.Errorf("unsupported batch ref_geom action %q", args.Action)
	}
}

// W2-B: resolve MCP ref_geom add_curve arguments into Curve3DInput.
func (a *mcpAdapter) buildCurve3DInput(args mcpRefGeomArgs) (Curve3DInput, error) {
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	t, err := a.svc.requirePartTab()
	if err != nil {
		return Curve3DInput{}, err
	}
	return a.buildCurve3DInputLocked(t, args)
}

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
	EdgeTopoID    string            `json:"edgeTopoId,omitempty"`
	Cascade       bool              `json:"cascade,omitempty"`
	Action        string            `json:"action"`
	SketchID      string            `json:"sketchId,omitempty"`
	Plane         string            `json:"plane,omitempty"`
	FaceTopoID    string            `json:"faceTopoId,omitempty"`
	Offset        float64           `json:"offset,omitempty"`
	Entities      []json.RawMessage `json:"entities,omitempty"`
	EntityIDs     []string          `json:"entityIds,omitempty"`
	Relation      *RelationInput    `json:"relation,omitempty"`
	Dimension     *DimensionInput   `json:"dimension,omitempty"`
	DimensionID   string            `json:"dimensionId,omitempty"`
	Value         float64           `json:"value,omitempty"`
	IDA           string            `json:"idA,omitempty"`
	IDB           string            `json:"idB,omitempty"`
	Radius        float64           `json:"radius,omitempty"`
	D1            float64           `json:"d1,omitempty"`
	D2            float64           `json:"d2,omitempty"`
	Distance      float64           `json:"distance,omitempty"`
	Bidirectional bool              `json:"bidirectional,omitempty"`
	AxisID        string            `json:"axisId,omitempty"`
	Copy          *bool             `json:"copy,omitempty"`
	Trail         [][]float64       `json:"trail,omitempty"`
	Dir1          []float64         `json:"dir1,omitempty"`
	Count1        int               `json:"count1,omitempty"`
	Spacing1      float64           `json:"spacing1,omitempty"`
	Dir2          []float64         `json:"dir2,omitempty"`
	Count2        int               `json:"count2,omitempty"`
	Spacing2      float64           `json:"spacing2,omitempty"`
	Center        []float64         `json:"center,omitempty"`
	Count         int               `json:"count,omitempty"`
	AngleDeg      float64           `json:"angleDeg,omitempty"`
	// W2-C: 3D sketch & 2D power tool args (accepted top-level or nested under params)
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
	args, err := mcp.DecodeArgs[mcpSketchArgs](flattenMCPParams(raw))
	if err != nil {
		return nil, err
	}
	// W2-C: Allow callers to pass W2-C fields either top-level or inside params:{...}
	if len(args.Params) > 0 {
		act := args.Action
		_ = json.Unmarshal(args.Params, &args)
		args.Action = act
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "sketch3d" && args.Op != "" {
		action = strings.ToLower(strings.TrimSpace(args.Op))
		if !strings.HasSuffix(action, "_3d") {
			action += "_3d"
		}
	}
	switch action {
	case "check_profile":
		return a.inspectSketchProfile(args.SketchID, 16)
	case "convert":
		edges, faces := projectionSelection(args)
		var created []string
		_, err := a.svc.mutateActiveSketch("转换实体引用", func(doc *cad.Document, sk *cad.Sketch, bodies []*cad.Mesh) (string, error) {
			var err error
			created, err = doc.ProjectEntities(sk, bodies, edges, faces)
			return "", err
		})
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(map[string]any{"createdIds": created, "summary": a.mutationSummary("")}), nil
	case "detach", "rebind":
		if _, err := a.svc.EditProjection(strings.ToLower(strings.TrimSpace(args.Action)), args.EntityIDs, args.EdgeTopoID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil
	case "toggle_construction":
		if _, err := a.svc.ToggleConstruction(args.EntityIDs); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil
	case "reattach":
		if _, err := a.svc.ReattachSketchSupport(args.SketchID, supportInput(args)); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.SketchID)), nil
	case "begin":
		var sup SketchSupportInput
		if args.FaceTopoID != "" {
			a.svc.mu.Lock()
			t := a.svc.ws.activeTab()
			var build *cad.BuildResult
			if t != nil {
				build = t.partBuild
			}
			fg, ok := findFaceByTopoID(build, args.FaceTopoID, -1)
			a.svc.mu.Unlock()
			if !ok || !fg.Planar {
				return mcp.ErrorResult(fmt.Sprintf("faceTopoId %q not found or non-planar", args.FaceTopoID)), nil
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
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.SketchID)), nil

	case "edit":
		if args.SketchID == "" {
			return nil, mcp.InvalidParamsError("sketchId is required for action=edit")
		}
		snap, err := a.svc.EditSketch(args.SketchID)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.SketchID)), nil

	case "finish":
		if _, err := a.svc.FinishSketch(); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "cancel":
		a.svc.CancelSketch()
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "delete":
		if args.SketchID == "" {
			return nil, mcp.InvalidParamsError("sketchId is required for action=delete")
		}
		if _, err := a.svc.ChangeHistory(cad.HistoryChange{Action: "delete", ID: args.SketchID, Kind: "sketch", Cascade: args.Cascade}, "", 0); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "add_entities":
		if len(args.Entities) == 0 {
			return nil, mcp.InvalidParamsError("entities array is required")
		}
		var created []string
		_, err := a.svc.mutateActiveSketch("添加草图实体", func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
			var err error
			created, err = addMCPEntities(doc, sk, args.Entities)
			return "", err
		})
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(map[string]any{"createdIds": created, "summary": a.mutationSummary("")}), nil
	case "add_relation":
		if args.Relation == nil {
			return nil, mcp.InvalidParamsError("relation is required")
		}
		snap, err := a.svc.AddRelation(*args.Relation)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "add_dimension":
		if args.Dimension == nil {
			return nil, mcp.InvalidParamsError("dimension is required")
		}
		snap, err := a.svc.AddDimension(*args.Dimension)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "update_dimension":
		if args.DimensionID == "" {
			return nil, mcp.InvalidParamsError("dimensionId is required")
		}
		if _, err := a.svc.UpdateDimension(args.DimensionID, args.Value); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.DimensionID)), nil

	case "fillet":
		if _, err := a.svc.SketchFillet(args.IDA, args.IDB, args.Radius); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "chamfer":
		d2 := args.D2
		if d2 <= 0 {
			d2 = args.D1
		}
		if _, err := a.svc.SketchChamfer(args.IDA, args.IDB, args.D1, d2); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "offset":
		if _, err := a.svc.OffsetSketch(args.EntityIDs, args.Distance, args.Bidirectional, false, false); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "mirror":
		cp := true
		if args.Copy != nil {
			cp = *args.Copy
		}
		if _, err := a.svc.MirrorSketch(args.EntityIDs, args.AxisID, cp); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "trim":
		trail := make([]cad.Vec2, len(args.Trail))
		for i, p := range args.Trail {
			trail[i] = parseVec2(p)
		}
		if _, err := a.svc.PowerTrim(trail); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "pattern":
		if args.Count > 1 && args.AngleDeg != 0 {
			if _, err := a.svc.CircularSketchPattern(args.EntityIDs, parseVec2(args.Center), args.Count, args.AngleDeg); err != nil {
				return mcp.ErrorResult(err.Error()), nil
			}
		} else {
			if _, err := a.svc.LinearSketchPattern(args.EntityIDs, parseVec2(args.Dir1), args.Count1, args.Spacing1, parseVec2(args.Dir2), args.Count2, args.Spacing2); err != nil {
				return mcp.ErrorResult(err.Error()), nil
			}
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "delete_entities":
		a.svc.DeleteEntities(args.EntityIDs)
		return mcp.JSONResult(a.mutationSummary("")), nil

	// W2-C: 2D Sketch power tools
	case "add_text":
		if args.Text == nil {
			return nil, mcp.InvalidParamsError("text object is required for action=add_text")
		}
		if _, err := a.svc.AddOrUpdateSketchText(*args.Text); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "split":
		if args.EntityID == "" {
			return nil, mcp.InvalidParamsError("entityId is required for action=split")
		}
		if _, err := a.svc.SplitSketchEntity(args.EntityID, parseVec2(args.Point)); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "dynamic_mirror":
		if _, err := a.svc.SetDynamicMirror(args.AxisID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "transform":
		if args.Transform == nil {
			return nil, mcp.InvalidParamsError("transform object is required for action=transform")
		}
		if _, err := a.svc.TransformSketchEntities(*args.Transform); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "block":
		if args.Block == nil {
			return nil, mcp.InvalidParamsError("block object is required for action=block")
		}
		if _, err := a.svc.SketchBlockOp(*args.Block); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "fully_define":
		var opts cad.FullyDefineOptions
		if args.FullyDefine != nil {
			opts = *args.FullyDefine
		}
		if _, err := a.svc.FullyDefineSketch(opts); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	// W2-C: 3D Sketch actions
	case "begin_3d":
		snap, err := a.svc.BeginSketch3D()
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Sketch3DID)), nil

	case "edit_3d":
		if args.SketchID == "" {
			return nil, mcp.InvalidParamsError("sketchId is required for action=edit_3d")
		}
		snap, err := a.svc.EditSketch3D(args.SketchID)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Sketch3DID)), nil

	case "finish_3d":
		if _, err := a.svc.FinishSketch3D(); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "cancel_3d":
		a.svc.CancelSketch3D()
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "delete_3d":
		if args.SketchID == "" {
			return nil, mcp.InvalidParamsError("sketchId is required for action=delete_3d")
		}
		a.svc.DeleteSketch3D(args.SketchID)
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "add_entities_3d":
		if len(args.Entities3D) == 0 {
			return nil, mcp.InvalidParamsError("entities3d array is required for action=add_entities_3d")
		}
		created := make([]string, 0, len(args.Entities3D))
		for _, ent := range args.Entities3D {
			snap, err := a.svc.AddEntity3D(ent, nil)
			if err != nil {
				return mcp.ErrorResult(err.Error()), nil
			}
			created = append(created, snap.Created)
		}
		return mcp.JSONResult(map[string]any{"createdIds": created, "summary": a.mutationSummary("")}), nil

	case "add_constraint_3d":
		if args.Constraint3D == nil {
			return nil, mcp.InvalidParamsError("constraint3d is required for action=add_constraint_3d")
		}
		snap, err := a.svc.AddConstraint3D(*args.Constraint3D)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "update_dimension_3d":
		if args.DimensionID == "" {
			return nil, mcp.InvalidParamsError("dimensionId is required for action=update_dimension_3d")
		}
		if _, err := a.svc.UpdateDimension3D(args.DimensionID, args.Value); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.DimensionID)), nil

	case "delete_entities_3d":
		a.svc.DeleteEntities3D(args.EntityIDs)
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "delete_constraint_3d":
		if args.ConstraintID == "" {
			return nil, mcp.InvalidParamsError("constraintId is required for action=delete_constraint_3d")
		}
		a.svc.DeleteConstraint3D(args.ConstraintID)
		return mcp.JSONResult(a.mutationSummary("")), nil

	default:
		return nil, mcp.InvalidParamsError("unknown sketch action %q", args.Action)
	}
}

func (a *mcpAdapter) execSketchLocked(t *docTab, args mcpSketchArgs) (string, error) {
	switch strings.ToLower(strings.TrimSpace(args.Action)) {
	case "convert", "detach", "rebind":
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
			edges, faces := projectionSelection(args)
			_, err := t.partDoc.ProjectEntities(sk, bodies, edges, faces)
			return sk.ID, err
		}
		_, err := editProjection(t.partDoc, sk, bodies, action, args.EntityIDs, args.EdgeTopoID)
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
	case "begin":
		if t.editID != "" {
			return "", fmt.Errorf("请先结束当前草图")
		}
		pl, sup, supRef, err := a.resolvePlaneLocked(t, mcpPlaneSpec{Plane: args.Plane, FaceTopoID: args.FaceTopoID, Offset: args.Offset})
		if err != nil {
			return "", err
		}
		sk := createHiddenSketch(t.partDoc, "", sup, supRef, pl)
		sk.Hidden = false
		t.editID = sk.ID
		t.sketchSession = &sketchSession{id: sk.ID, isNew: true, beforeUndoLen: len(t.undo)}
		return sk.ID, nil
	case "add_entities":
		sk := t.partDoc.Sketch(t.editID)
		if sk == nil {
			return "", fmt.Errorf("no active sketch")
		}
		if _, err := addMCPEntities(t.partDoc, sk, args.Entities); err != nil {
			return "", err
		}
		t.solve = cad.Solve(sk, cad.SolveOptions{})
		return sk.ID, nil
	case "finish":
		if t.editID == "" {
			return "", fmt.Errorf("没有正在编辑的草图")
		}
		return "", stageFinishedSketch(t)
	default:
		return "", fmt.Errorf("unsupported batch sketch action %q", args.Action)
	}
}

// --- 9. export ---

type mcpExportArgs struct {
	Format   string `json:"format"`
	Path     string `json:"path"`
	SketchID string `json:"sketchId,omitempty"`
}

func (a *mcpAdapter) handleExport(_ context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	args, err := mcp.DecodeArgs[mcpExportArgs](raw)
	if err != nil {
		return nil, err
	}
	format := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(args.Format), "."))
	path := strings.TrimSpace(args.Path)
	if format == "" || path == "" {
		return nil, mcp.InvalidParamsError("format and path are required")
	}

	a.svc.mu.Lock()
	kind := a.svc.ws.activeTab().kind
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
	if format == "step-exact" || format == "iges" {
		report, err := a.svc.exportExact(format, path)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		metrics = report
	} else if format == "flat-dxf" { // Sheet Metal
		if err := a.svc.ExportFlatPatternDXFPath(path); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		if info, err := a.svc.GetFlatPatternInfo(); err == nil {
			metrics = map[string]any{
				"width":          round4(info.Width),
				"height":         round4(info.Height),
				"area":           round4(info.Area),
				"bendCount":      info.BendCount,
				"outerLoopCount": info.OuterLoopCount,
				"innerLoopCount": info.InnerLoopCount,
			}
		}
	} else if format == "dxf" && kind == DocKindPart {
		if sketchID == "" {
			return mcp.ErrorResult("no sketch available to export as DXF"), nil
		}
		if err := a.svc.ExportSketchDXFPath(sketchID, path); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
	} else {
		if err := a.svc.ExportPath(format, path); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
	}

	fi, statErr := os.Stat(path)
	var size int64
	if statErr == nil {
		size = fi.Size()
	}
	response := map[string]any{"path": path, "format": format, "bytes": size}
	if metrics != nil {
		response["exact"] = metrics
	}
	return mcp.JSONResult(response), nil
}

// --- 10. assembly ---

type mcpAssemblyArgs struct {
	ConfigurationID    *string               `json:"configurationId,omitempty"`
	Action             string                `json:"action"`
	PartDocIDs         []string              `json:"partDocIds,omitempty"`
	SourceDocID        string                `json:"sourceDocId,omitempty"`
	SourcePath         string                `json:"sourcePath,omitempty"`
	PresetKind         string                `json:"presetKind,omitempty"`
	Name               string                `json:"name,omitempty"`
	ComponentID        string                `json:"componentId,omitempty"`
	Pos                []float64             `json:"pos,omitempty"`
	RotEulerDeg        []float64             `json:"rotEulerDeg,omitempty"`
	Delta              []float64             `json:"delta,omitempty"`
	Fixed              bool                  `json:"fixed,omitempty"`
	MateID             string                `json:"mateId,omitempty"`
	MateKind           string                `json:"mateKind,omitempty"`
	RefA               *cad.MateRef          `json:"refA,omitempty"`
	RefB               *cad.MateRef          `json:"refB,omitempty"`
	RefC               *cad.MateRef          `json:"refC,omitempty"`
	RefD               *cad.MateRef          `json:"refD,omitempty"`
	Alignment          string                `json:"alignment,omitempty"`
	Value              float64               `json:"value,omitempty"`
	Flip               bool                  `json:"flip,omitempty"`
	LockRotation       bool                       `json:"lockRotation,omitempty"`
	MinValue           float64                    `json:"minValue,omitempty"`
	MaxValue           float64                    `json:"maxValue,omitempty"`
	Ratio              float64                    `json:"ratio,omitempty"`
	RatioA             float64                    `json:"ratioA,omitempty"`
	RatioB             float64                    `json:"ratioB,omitempty"`
	Pitch              float64                    `json:"pitch,omitempty"`
	PitchDiameter      float64                    `json:"pitchDiameter,omitempty"`
	PitchMode          string                     `json:"pitchMode,omitempty"`
	Reverse            bool                       `json:"reverse,omitempty"`
	SlotLength         float64                    `json:"slotLength,omitempty"`
	SlotMode           string                     `json:"slotMode,omitempty"`
	UseAngleLimits     bool                       `json:"useAngleLimits,omitempty"`
	Pattern            *cad.ComponentPattern      `json:"pattern,omitempty"`
	ExplodeName        string                     `json:"explodeName,omitempty"`
	ExplodeViewID      string                     `json:"explodeViewId,omitempty"`
	ExplodeFactor      *float64                   `json:"explodeFactor,omitempty"`
	ExplodeStep        *cad.ExplodeStep           `json:"explodeStep,omitempty"`
	IncludeCoincidence bool                       `json:"includeCoincidence,omitempty"`
	Mirror             *cad.MirrorComponentOptions `json:"mirror,omitempty"`
	ReattachMates      bool                       `json:"reattachMates,omitempty"`
	CopyWithMates      *cad.CopyWithMatesOptions  `json:"copyWithMates,omitempty"`
	AssemblyFeature    *AssemblyFeatureInput      `json:"assemblyFeature,omitempty"`
	FeatureID          string                     `json:"featureId,omitempty"`
	MinClearance       float64                    `json:"minClearance,omitempty"`
	IgnoreTouching     bool                       `json:"ignoreTouching,omitempty"`
	MaxDeviation       float64                    `json:"maxDeviation,omitempty"`
	AlignedTol         float64                    `json:"alignedTol,omitempty"`
	AngleTolDeg        float64                    `json:"angleTolDeg,omitempty"`
	MateParams         *MateInput                 `json:"mateParams,omitempty"`
	CheckOpts          *mcpAssemblyCheckOpts      `json:"checkOpts,omitempty"`
	BOMMode            string                     `json:"bomMode,omitempty"`
	Toolbox            *cad.ToolboxSpec           `json:"toolbox,omitempty"`
}

type mcpAssemblyCheckOpts struct {
	MinClearance   float64 `json:"minClearance,omitempty"`
	IgnoreTouching bool    `json:"ignoreTouching,omitempty"`
	MaxDeviation   float64 `json:"maxDeviation,omitempty"`
	AlignedTol     float64 `json:"alignedTol,omitempty"`
	AngleTolDeg    float64 `json:"angleTolDeg,omitempty"`
}

func (a *mcpAdapter) handleAssembly(_ context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	args, err := mcp.DecodeArgs[mcpAssemblyArgs](flattenMCPParams(raw))
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(strings.TrimSpace(args.Action)) {
	case "create_from_parts":
		snap, err := a.svc.CreateAssemblyFromOpenParts(args.PartDocIDs)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.DocID)), nil

	case "insert":
		in := InsertComponentInput{
			SourceDocID: args.SourceDocID,
			SourcePath:  args.SourcePath,
			PresetKind:  args.PresetKind,
			Name:        args.Name,
			Pos:         parseVec3(args.Pos),
			HasPos:      len(args.Pos) == 3,
			Fixed:       args.Fixed,
		}
		if args.ConfigurationID != nil {
			in.ConfigurationID = *args.ConfigurationID
		}
		snap, err := a.svc.InsertComponent(in)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "set_configuration":
		if args.ConfigurationID == nil {
			return nil, mcp.InvalidParamsError("provide configurationId, or empty string to follow source")
		}
		if _, err := a.svc.SetComponentConfiguration(args.ComponentID, *args.ConfigurationID, "", 0); err != nil {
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

	case "repair_mate":
		if _, err := a.svc.RepairMate(args.MateID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.MateID)), nil
	case "mate", "update_mate":
		if args.RefA == nil || args.RefB == nil {
			return nil, mcp.InvalidParamsError("refA and refB are required")
		}
		in := MateInput{
			Kind:           args.MateKind,
			RefA:           *args.RefA,
			RefB:           *args.RefB,
			RefC:           args.RefC,
			RefD:           args.RefD,
			Alignment:      args.Alignment,
			Value:          args.Value,
			Flip:           args.Flip,
			LockRotation:   args.LockRotation,
			MinValue:       args.MinValue,
			MaxValue:       args.MaxValue,
			Ratio:          args.Ratio,
			RatioA:         args.RatioA,
			RatioB:         args.RatioB,
			Pitch:          args.Pitch,
			PitchDiameter:  args.PitchDiameter,
			PitchMode:      args.PitchMode,
			Reverse:        args.Reverse,
			SlotLength:     args.SlotLength,
			SlotMode:       args.SlotMode,
			UseAngleLimits: args.UseAngleLimits,
		}
		if mp := args.MateParams; mp != nil {
			if mp.Alignment != "" {
				in.Alignment = mp.Alignment
			}
			if mp.Value != 0 {
				in.Value = mp.Value
			}
			if mp.Flip {
				in.Flip = true
			}
			if mp.LockRotation {
				in.LockRotation = true
			}
			if mp.MinValue != 0 {
				in.MinValue = mp.MinValue
			}
			if mp.MaxValue != 0 {
				in.MaxValue = mp.MaxValue
			}
			if mp.Ratio != 0 {
				in.Ratio = mp.Ratio
			}
			if mp.RatioA != 0 {
				in.RatioA = mp.RatioA
			}
			if mp.RatioB != 0 {
				in.RatioB = mp.RatioB
			}
			if mp.Pitch != 0 {
				in.Pitch = mp.Pitch
			}
			if mp.PitchDiameter != 0 {
				in.PitchDiameter = mp.PitchDiameter
			}
			if mp.PitchMode != "" {
				in.PitchMode = mp.PitchMode
			}
			if mp.Reverse {
				in.Reverse = true
			}
			if mp.SlotLength != 0 {
				in.SlotLength = mp.SlotLength
			}
			if mp.SlotMode != "" {
				in.SlotMode = mp.SlotMode
			}
			if mp.UseAngleLimits {
				in.UseAngleLimits = true
			}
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
		snap, err := a.svc.AddComponentPattern(*args.Pattern)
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
			"totalVolume":     round4(iv.TotalVolume),
			"pairs":           pairs,
			"summary":         iv.Summary,
		}), nil

	case "mass":
		mp, err := a.svc.AssemblyMassProperties()
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(map[string]any{
			"volume":       round4(mp.Volume),
			"area":         round4(mp.Area),
			"mass":         round4(mp.Mass),
			"centerOfMass": vec3Arr(mp.CenterOfMass),
			"boundsMin":    vec3Arr(mp.BoundsMin),
			"boundsMax":    vec3Arr(mp.BoundsMax),
		}), nil

	case "insert_subassembly":
		snap, err := a.svc.InsertSubAssembly(InsertSubAssemblyInput{
			SourceDocID: args.SourceDocID,
			SourcePath:  args.SourcePath,
			Name:        args.Name,
			Pos:         parseVec3(args.Pos),
			HasPos:      len(args.Pos) == 3,
			Fixed:       args.Fixed,
		})
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "mirror":
		if args.Mirror == nil {
			return nil, mcp.InvalidParamsError("mirror options are required")
		}
		snap, err := a.svc.MirrorComponent(*args.Mirror)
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
		if args.CopyWithMates == nil {
			return nil, mcp.InvalidParamsError("copyWithMates options are required")
		}
		snap, err := a.svc.CopyWithMates(*args.CopyWithMates)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "assembly_cut", "assembly_hole_series":
		if args.AssemblyFeature == nil {
			return nil, mcp.InvalidParamsError("assemblyFeature is required")
		}
		in := *args.AssemblyFeature
		if strings.TrimSpace(in.Kind) == "" {
			if strings.EqualFold(strings.TrimSpace(args.Action), "assembly_hole_series") {
				in.Kind = string(cad.AsmFeatHoleSeries)
			} else {
				in.Kind = string(cad.AsmFeatExtrudeCut)
			}
		}
		snap, err := a.svc.AddAssemblyFeature(in)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "delete_assembly_feature":
		if _, err := a.svc.DeleteAssemblyFeature(args.FeatureID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "suppress_assembly_feature":
		if _, err := a.svc.ToggleAssemblyFeatureSuppress(args.FeatureID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(args.FeatureID)), nil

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

	case "bom":
		rows, err := a.svc.AssemblyBOM(args.BOMMode)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(map[string]any{
			"mode": args.BOMMode,
			"rows": rows,
		}), nil

	case "toolbox_catalog":
		return mcp.JSONResult(map[string]any{
			"catalog": a.svc.ToolboxCatalog(),
		}), nil

	case "insert_toolbox":
		if args.Toolbox == nil {
			return nil, mcp.InvalidParamsError("toolbox spec is required")
		}
		snap, err := a.svc.InsertToolboxComponent(InsertToolboxInput{
			Spec:   *args.Toolbox,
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
		a.svc.mu.Lock()
		t, rerr := a.svc.requireAssemblyTab()
		if rerr != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(rerr.Error()), nil
		}
		out := a.compactAssemblyLocked(t)
		a.svc.mu.Unlock()
		return mcp.JSONResult(out), nil

	default:
		return nil, mcp.InvalidParamsError("unknown assembly action %q", args.Action)
	}
}

func (a *mcpAdapter) compactAssemblyLocked(t *docTab) map[string]any {
	if t == nil || t.asmDoc == nil {
		return map[string]any{}
	}
	comps := make([]map[string]any, 0, len(t.asmDoc.Components))
	for _, c := range t.asmDoc.Components {
		item := map[string]any{
			"id":         c.ID,
			"name":       c.Name,
			"partName":   c.PartName,
			"pos":        vec3Arr(c.Pose.Pos),
			"fixed":      c.Fixed,
			"suppressed": c.Suppressed,
		}
		if c.IsSubAssembly {
			item["isSubAssembly"] = true
		}
		if c.Mirrored {
			item["mirrored"] = true
		}
		if c.ToolboxSpec != nil {
			item["toolbox"] = c.ToolboxSpec
		}
		if t.asmBuild != nil {
			if bc, ok := t.asmBuild.ByID[c.ID]; ok && bc != nil {
				item["volume"] = round4(bc.Volume)
				addConfigurationSummary(item, bc)
			}
			if dof, ok := t.asmBuild.Solve.CompDOF[c.ID]; ok {
				item["dofStatus"] = dof.Status
			}
		}
		comps = append(comps, item)
	}
	mates := make([]map[string]any, 0, len(t.asmDoc.Mates))
	for _, m := range t.asmDoc.Mates {
		item := map[string]any{
			"id":         m.ID,
			"name":       m.Name,
			"kind":       string(m.Kind),
			"compA":      m.RefA.ComponentID,
			"compB":      m.RefB.ComponentID,
			"value":      round4(m.Value),
			"suppressed": m.Suppressed,
		}
		if t.asmBuild != nil {
			item["status"] = t.asmBuild.Solve.MateStates[m.ID].Status
		}
		if m.Error != "" {
			item["error"] = m.Error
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
	features := make([]map[string]any, 0, len(t.asmDoc.Features))
	for _, f := range t.asmDoc.Features {
		if f == nil {
			continue
		}
		fItem := map[string]any{
			"id":         f.ID,
			"name":       f.Name,
			"kind":       string(f.Kind),
			"suppressed": f.Suppressed,
		}
		if f.Error != "" {
			fItem["error"] = f.Error
		}
		features = append(features, fItem)
	}
	out := map[string]any{
		"docId":      t.id,
		"title":      t.asmDoc.Title,
		"components": comps,
		"mates":      mates,
		"features":   features,
	}
	if t.asmBuild != nil {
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

func assemblyTotalVolume(b *cad.AssemblyBuildResult) float64 {
	if b.CheckConfigurations() != nil {
		return 0
	}
	var total float64
	for _, c := range b.Components {
		if c != nil && !c.IsSubAssembly {
			total += c.Volume
		}
	}
	return total
}

// --- 11. drawing ---

type mcpDrawingArgs struct {
	ID               string                    `json:"id,omitempty"`
	DimensionID      string                    `json:"dimensionId,omitempty"`
	Action           string                    `json:"action"`
	SourceDocID      string                    `json:"sourceDocId,omitempty"`
	SourcePath       string                    `json:"sourcePath,omitempty"`
	SourceKind       string                    `json:"sourceKind,omitempty"`
	IncludeIso       *bool                     `json:"includeIso,omitempty"`
	SheetID          string                    `json:"sheetId,omitempty"`
	Name             string                    `json:"name,omitempty"`
	PaperSize        string                    `json:"paperSize,omitempty"`
	Orientation      string                    `json:"orientation,omitempty"`
	Scale            float64                   `json:"scale,omitempty"`
	Standard         string                    `json:"standard,omitempty"`
	ProjectionMethod string                    `json:"projectionMethod,omitempty"`
	ViewID           string                    `json:"viewId,omitempty"`
	ViewKind         string                    `json:"viewKind,omitempty"`
	DisplayStyle     string                    `json:"displayStyle,omitempty"`
	ParentViewID     string                    `json:"parentViewId,omitempty"`
	ProjectedDir     string                    `json:"projectedDir,omitempty"`
	Pos              []float64                 `json:"pos,omitempty"`
	Origin           []float64                 `json:"origin,omitempty"`
	TagPrefix        string                    `json:"tagPrefix,omitempty"`
	Dimension        *cad.DrawingDimension     `json:"dimension,omitempty"`
	Note             *cad.DrawingNote          `json:"note,omitempty"`
	GDT              *cad.DrawingGDT           `json:"gdt,omitempty"`
	Datum            *cad.DrawingDatum         `json:"datum,omitempty"`
	SurfaceFinish    *cad.DrawingSurfaceFinish `json:"surfaceFinish,omitempty"`
	Weld             *cad.DrawingWeld          `json:"weld,omitempty"`
	HoleCallout      *cad.DrawingHoleCallout   `json:"holeCallout,omitempty"`
	Centerline       *cad.DrawingCenterline    `json:"centerline,omitempty"`
	RevisionRow      *cad.RevisionTableRow     `json:"revisionRow,omitempty"`
	Annotation       json.RawMessage           `json:"annotation,omitempty"`
	// W2-E: extended section / detail / auxiliary / tangent edge inputs for add_view
	SectionLine  *cad.SectionLineSpec  `json:"sectionLine,omitempty"`
	DetailCircle *cad.DetailCircleSpec `json:"detailCircle,omitempty"`
	Auxiliary    *cad.AuxiliarySpec    `json:"auxiliary,omitempty"`
	TangentEdges string                `json:"tangentEdges,omitempty"`
}

func (a *mcpAdapter) handleDrawing(_ context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	args, err := mcp.DecodeArgs[mcpDrawingArgs](flattenMCPParams(raw))
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(strings.TrimSpace(args.Action)) {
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
		if _, err := a.svc.UpdateDrawingSheet(DrawingSheetInput{
			SheetID:          args.SheetID,
			Name:             args.Name,
			PaperSize:        args.PaperSize,
			Orientation:      args.Orientation,
			Scale:            args.Scale,
			Standard:         args.Standard,
			ProjectionMethod: normalizeProjectionMethodArg(args.ProjectionMethod),
		}); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil

	case "standard_3views":
		incIso := true
		if args.IncludeIso != nil {
			incIso = *args.IncludeIso
		}
		snap, err := a.svc.CreateStandard3Views(args.SourceDocID, incIso)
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
			SectionLine:  args.SectionLine,  // W2-E
			DetailCircle: args.DetailCircle, // W2-E
			Auxiliary:    args.Auxiliary,    // W2-E
			TangentEdges: args.TangentEdges, // W2-E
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

	case "delete_dimension":
		if args.DimensionID == "" {
			return nil, mcp.InvalidParamsError("dimensionId is required")
		}
		if _, err := a.svc.DeleteDrawingDimension(args.DimensionID); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary("")), nil
	case "add_dimension", "reattach_dimension":
		if args.Dimension == nil {
			return nil, mcp.InvalidParamsError("dimension is required")
		}
		var snap Snapshot
		if strings.EqualFold(strings.TrimSpace(args.Action), "reattach_dimension") {
			snap, err = a.svc.ReattachDrawingDimension(args.DimensionID, *args.Dimension)
		} else {
			snap, err = a.svc.AddDrawingDimension(*args.Dimension)
		}
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "add_note":
		if args.Note == nil {
			return nil, mcp.InvalidParamsError("note is required")
		}
		snap, err := a.svc.AddDrawingNote(*args.Note)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "add_bom":
		snap, err := a.svc.AddBOMTable(args.ViewID, parseVec2(args.Pos))
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "cut_list_table", "add_cut_list_table": // W3-A: Weldments
		snap, err := a.svc.AddDrawingCutListTable(args.ViewID, parseVec2(args.Pos))
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), nil

	case "auto_balloon":
		snap, err := a.svc.AutoBalloon(args.ViewID)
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
		a.svc.mu.Lock()
		t, _, rerr := a.svc.requireDrawingTab()
		if rerr != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(rerr.Error()), nil
		}
		out := a.compactDrawingLocked(t)
		if sh := t.drwDoc.Sheet(t.activeSheetID); sh != nil {
			out["dimensions"] = compactDimensions(sh, args.ViewID, args.DimensionID)
		}
		a.svc.mu.Unlock()
		return mcp.JSONResult(out), nil

	default:
		if res, handled, herr := a.handleDrawingExtAction(args); handled { // W2-E
			return res, herr
		}
		if res, handled, herr := a.handleDrawingAnnotationAction(args); handled {
			return res, herr
		}
		return nil, mcp.InvalidParamsError("unknown drawing action %q", args.Action)
	}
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
		"activeSheetId": t.activeSheetID,
		"sheets":        sheets,
	}
	if sh := t.drwDoc.Sheet(t.activeSheetID); sh != nil {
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
			if v.Ext != nil { // W2-E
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
		}
		out["views"] = views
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
		appendDrawingAnnotationsInspect(out, sh)
		appendDrawingExtInspect(out, sh) // W2-E
		if len(sh.CutListTables) > 0 {   // W3-A: Weldments
			out["cutListTableCount"] = len(sh.CutListTables)
			clts := make([]map[string]any, 0, len(sh.CutListTables))
			for _, ct := range sh.CutListTables {
				if ct != nil {
					clts = append(clts, map[string]any{
						"id":     ct.ID,
						"viewId": ct.ViewID,
						"pos":    vec2Arr(ct.Pos),
						"rows":   ct.Rows,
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
