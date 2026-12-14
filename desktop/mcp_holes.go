package main

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

type holeQuerySite struct {
	featureID                  string
	featureIndex, number       int
	section                    cad.HoleSection
	uv                         cad.Vec2
	entry, axis, sectionNormal cad.Vec3
	wall                       cad.TopoID
}

type holePage struct {
	docID                     string
	revision, total, inactive int
	sites                     []holeQuerySite
	walls                     map[cad.TopoID]bool
}

func holePaging(args mcpInspectArgs) (int, int, error) {
	start, limit := 0, args.Limit
	if args.Start != nil {
		start = *args.Start
	}
	if limit == 0 {
		limit = 8
	}
	if start < 0 || limit < 1 || limit > 24 {
		return 0, 0, fmt.Errorf("use zero-based start and limit:1..24 for hole sites")
	}
	if args.BodyIndex != nil || args.Probes != nil || args.At != nil || args.View != "" || args.Normal != nil || args.Origin != nil || args.Offset != nil || args.Layers != nil || args.Direction != nil {
		return 0, 0, fmt.Errorf("holes uses the full part and feature axes. Supply optional featureId, start, limit. For world coordinates use ray")
	}
	return start, limit, nil
}

// Capture feature intent first. The subsequent geometry read is guarded by
// this exact document revision and the expensive measurements run unlocked.
func (a *mcpAdapter) holePage(args mcpInspectArgs, start, limit int) (holePage, *mcp.ToolResult) {
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	t := a.svc.ws.activeTab()
	if conflict := args.conflictLocked(t); conflict != nil {
		return holePage{}, conflict
	}
	if t.kind != DocKindPart || t.partDoc == nil || t.partBuild == nil {
		return holePage{}, mcp.ErrorResult("Choose a source part for Hole Wizard sites. Use ray or section_view for an assembly.")
	}
	out := holePage{docID: t.id, revision: t.rev}
	found := args.FeatureID == ""
	for idx, f := range t.partDoc.Features {
		if f.Kind != cad.FeatHole || (args.FeatureID != "" && args.FeatureID != f.ID) {
			continue
		}
		found = true
		if f.Suppressed || f.Error != "" || t.partBuild.RolledBack[f.ID] {
			out.inactive++
			continue
		}
		section, err := f.HoleSection()
		if err != nil {
			return out, mcp.ErrorResult(err.Error())
		}
		sk := t.partDoc.Sketch(f.SketchID)
		sites, err := cad.HoleLocations(sk, section)
		if err != nil {
			return out, mcp.ErrorResult(err.Error())
		}
		for i, site := range sites {
			out.total++
			if out.total <= start || len(out.sites) == limit {
				continue
			}
			out.sites = append(out.sites, holeQuerySite{
				featureID: f.ID, featureIndex: idx, number: i + 1, section: section, uv: site.UV,
				entry: sk.Plane.ToWorld(site.UV), axis: sk.Plane.Normal().Scale(-1), sectionNormal: sk.Plane.XDir,
				wall: cad.TopoID(f.ID + ":hole:" + site.Key + ":wall"),
			})
		}
	}
	if !found {
		return out, mcp.ErrorResult("Unknown Hole Wizard featureId. Use inspect what=features or omit featureId.")
	}
	if len(out.sites) > 0 {
		out.walls = make(map[cad.TopoID]bool)
		for _, b := range t.partBuild.BodyTess {
			if b == nil {
				continue
			}
			for _, f := range b.FaceGroups {
				if f.Area > 0 && strings.HasSuffix(string(f.ID), ":wall") {
					out.walls[f.ID] = true
				}
			}
		}
	}
	return out, nil
}

func describeHoleSite(site holeQuerySite, ray cad.RayInspection, wall, preview bool) map[string]any {
	h := site.section
	row := map[string]any{"site": site.number, "uv": vec2Arr(site.uv), "entry": vec3Arr(site.entry), "axis": vec3Arr(site.axis),
		"design": h, "sourceWall": wall}
	if preview {
		row["featureIndex"] = site.featureIndex
	} else {
		row["featureId"] = site.featureID
	}
	if ray.Ambiguous {
		row["axisCheck"] = "ambiguous"
		return row
	}
	thickness := 0.0
	for _, span := range ray.Material {
		thickness += span[1] - span[0]
	}
	row["remainingThickness"] = round4(thickness)
	if len(ray.Material) == 0 {
		if h.Through {
			row["axisCheck"] = "clear"
		} else {
			row["axisCheck"] = "no_bottom"
		}
		return row
	}
	depth := ray.Material[0][0]
	row["firstMaterial"] = round4(depth)
	if h.Through {
		row["axisCheck"] = "material_ahead"
		return row
	}
	delta := depth - h.TotalDepth
	row["depthDelta"] = round4(delta)
	switch {
	case math.Abs(delta) <= 1e-4:
		row["axisCheck"] = "at_tip"
	case delta < 0:
		row["axisCheck"] = "before_tip"
	default:
		row["axisCheck"] = "past_tip"
	}
	return row
}

func (a *mcpAdapter) inspectHoles(ctx context.Context, args mcpInspectArgs, preview bool) (map[string]any, *mcp.ToolResult) {
	start, limit, err := holePaging(args)
	if err != nil {
		return nil, mcp.ErrorResult(err.Error())
	}
	args.FeatureID = strings.TrimSpace(args.FeatureID)
	page, failure := a.holePage(args, start, limit)
	if failure != nil {
		return nil, failure
	}
	sites := page.sites
	rows := make([]map[string]any, len(sites))
	out := map[string]any{"units": "mm", "start": start, "count": len(rows), "total": page.total, "holes": rows,
		"scope": "Active Hole Wizard sites. Final part axis measurements are tessellated estimates, not bore diameter checks."}
	if !preview {
		out["docId"], out["revision"] = page.docID, page.revision
	}
	if page.inactive > 0 {
		out["inactiveFeatures"] = page.inactive
	}
	if len(sites) == 0 {
		if page.total == 0 {
			out["next"] = "Use views + probes for other cuts, patterned copies or imported holes."
		}
		return out, nil
	}
	args.DocID, args.IfRevision = page.docID, &page.revision
	src, failure := a.projectionSource(ctx, args, true)
	if failure != nil {
		return nil, failure
	}
	groups := map[cad.Vec3][]int{}
	for i, site := range sites {
		groups[site.axis] = append(groups[site.axis], i)
	}
	for axis, indices := range groups {
		origins := make([]cad.Vec3, len(indices))
		for j, i := range indices {
			origins[j] = sites[i].entry
		}
		rays, err := cad.InspectParallelRays(ctx, src.bodies, origins, axis, 1)
		if err != nil {
			return nil, mcp.ErrorResult(err.Error())
		}
		for j, i := range indices {
			rows[i] = describeHoleSite(sites[i], rays[j], page.walls[sites[i].wall], preview)
		}
	}
	if start+len(rows) < page.total {
		out["truncated"] = true
	}
	var review []int
	for i, row := range rows {
		if row["sourceWall"] != true || row["axisCheck"] != "at_tip" && row["axisCheck"] != "clear" {
			review = append(review, start+i)
		}
	}
	if len(review) > 0 {
		out["reviewIndices"] = review
	}
	if preview {
		return out, nil
	}
	next := func(what string) map[string]any {
		return map[string]any{"what": what, "docId": page.docID, "ifRevision": page.revision}
	}
	var calls []map[string]any
	if out["truncated"] == true {
		call := next("holes")
		call["start"], call["limit"] = start+len(rows), limit
		if args.FeatureID != "" {
			call["featureId"] = args.FeatureID
		}
		calls = append(calls, call)
	}
	focus := 0
	if len(review) > 0 {
		focus = review[0] - start
	}
	site := sites[focus]
	vector := func(p cad.Vec3) [3]float64 { return [3]float64{p.X, p.Y, p.Z} }
	ray := next("ray")
	ray["origin"], ray["direction"], ray["layers"] = vector(site.entry), vector(site.axis), 2
	cut := next("section_view")
	cut["origin"], cut["normal"], cut["mapWidth"] = vector(site.entry), vector(site.sectionNormal), 0
	out["nextInspect"] = append(calls, ray, cut)
	return out, nil
}
