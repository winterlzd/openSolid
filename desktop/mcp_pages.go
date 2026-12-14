package main

import (
	"fmt"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

// The text profile always uses bounded lists. Other clients can opt in with
// start:0, leaving existing integrations' full sketch and feature calls intact.
// Every continuation is usable as the next inspect call, not an opaque cursor.
func (a *mcpAdapter) inspectPage(args mcpInspectArgs, what string) *mcp.ToolResult {
	start, limit := 0, args.Limit
	if args.Start != nil {
		start = *args.Start
	}
	if limit == 0 {
		limit = 8
	}
	if start < 0 || limit < 1 || limit > 24 {
		return mcp.ErrorResult("Use a zero-based start and limit 1..24 (default 8).")
	}
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	t := a.svc.ws.activeTab()
	if conflict := args.conflictLocked(t); conflict != nil {
		return conflict
	}
	out := map[string]any{"docId": t.id, "revision": t.rev, "docType": t.kind}
	call := func(kind string) map[string]any {
		return map[string]any{"what": kind, "docId": t.id, "ifRevision": t.rev}
	}
	var calls []map[string]any
	suggest := func(kind string) map[string]any {
		next := call(kind)
		calls = append(calls, next)
		return next
	}
	finish := func() *mcp.ToolResult {
		if len(calls) > 0 {
			out["nextInspect"] = calls
		}
		return mcp.JSONResult(out)
	}
	if what == "" || what == "summary" || what == "state" {
		s := a.mutationSummaryLocked("")
		out["title"], out["units"], out["dirty"] = s.Title, s.Units, t.dirty
		out["canUndo"], out["canRedo"] = len(t.undo) > 0, len(t.redo) > 0
		out["sideView"], out["newSheetProjection"] = strings.ToLower(a.svc.ws.sidePlane()), a.svc.ws.projectionMethod()
		if len(s.Warnings) > 0 {
			out["warningCount"], out["warnings"] = len(s.Warnings), s.Warnings[:min(4, len(s.Warnings))]
		}
		switch t.kind {
		case DocKindPart:
			out["bodyCount"], out["volume"], out["size"], out["bounds"] = s.BodyCount, s.Volume, s.Size, s.Bounds
			out["featureCount"], out["sketchCount"] = s.FeatureCount, len(t.partDoc.Sketches)
			if s.SurfaceCount > 0 {
				out["surfaceCount"] = s.SurfaceCount
			}
			if t.editID != "" {
				out["editingSketchId"], out["dof"], out["solved"] = t.editID, t.solve.DOF, t.solve.Solved
				suggest("sketches")["sketchId"] = t.editID
			}
			if s.BodyCount > 0 {
				suggest("views")
			}
			if s.FeatureCount > 0 {
				suggest("features")
			}
			if len(t.partDoc.Sketches) > 0 && t.editID == "" {
				suggest("sketches")
			}
			if len(calls) == 0 {
				suggest("schema")["kind"] = "box"
			}
		case DocKindAssembly:
			out["componentCount"], out["volume"] = s.BodyCount, s.Volume
			if s.BodyCount > 0 {
				suggest("views")
			}
		case DocKindDrawing:
			out["sheetCount"] = len(t.drwDoc.Sheets)
			out["next"] = "For sheets, connect to the full or drawing profile. For numeric projections switch to the source model."
		}
		return finish()
	}
	if t.kind != DocKindPart || t.partDoc == nil {
		return mcp.ErrorResult("Switch to a part first. Assembly geometry supports views, section_view and pick.")
	}
	out["start"], out["limit"] = start, limit
	// Look one item ahead for filtered lists. No large offset arithmetic
	// and no need to resolve or serialize items on later pages.
	more := false
	switch what {
	case "faces", "edges":
		var tess []*cad.Tessellation
		if t.partBuild != nil {
			tess = t.partBuild.BodyTess
		}
		index := -1
		if args.BodyIndex != nil {
			index = *args.BodyIndex
			if index < 0 || index >= len(tess) {
				return mcp.ErrorResult(fmt.Sprintf("bodyIndex %d unavailable (zero based, %d bodies)", index, len(tess)))
			}
		}
		var rows []map[string]any
		if what == "faces" {
			var normal *cad.Vec3
			if len(args.Normal) > 0 {
				if len(args.Normal) != 3 || parseVec3(args.Normal).Unit().Len() < .5 {
					return mcp.ErrorResult("normal requires a nonzero [x,y,z]")
				}
				v := parseVec3(args.Normal).Unit()
				normal = &v
			}
			rows = compactFacesPage(tess, index, args.PlanarOnly, normal, strings.TrimSpace(args.FeatureID), start, limit+1)
		} else {
			rows = compactEdgesPage(tess, index, strings.TrimSpace(args.FeatureID), start, limit+1)
		}
		more = len(rows) > limit
		out[what], out["count"] = rows[:min(len(rows), limit)], min(len(rows), limit)
	case "features":
		rows := make([]map[string]any, 0, limit)
		skip := start
		for _, f := range t.partDoc.Features {
			if args.FeatureID != "" && args.FeatureID != f.ID {
				continue
			}
			if skip > 0 {
				skip--
				continue
			}
			if len(rows) == limit {
				more = true
				break
			}
			rows = append(rows, describeFeature(t, f))
		}
		out[what], out["count"] = rows, len(rows)
	case "sketches":
		if args.SketchID == "" {
			sketches := t.partDoc.Sketches
			n := min(start, len(sketches))
			last := min(n+limit, len(sketches))
			rows := make([]map[string]any, 0, last-n)
			for _, sk := range sketches[n:last] {
				rows = append(rows, map[string]any{"id": sk.ID, "support": sk.Support, "name": sk.Name,
					"entityCount": len(sk.Entities), "constraintCount": len(sk.Constraints)})
			}
			more = last < len(sketches)
			out[what], out["count"], out["total"] = rows, len(rows), len(sketches)
			out["next"] = "Supply sketchId for entities and constraints, or use nextInspect for more sketches."
		} else {
			sk := t.partDoc.Sketch(args.SketchID)
			if sk == nil {
				return mcp.ErrorResult("Unknown sketchId. Call inspect what=sketches without sketchId.")
			}
			var detail map[string]any
			detail, more = sketchPage(sk, start, limit)
			if sk.ID == t.editID {
				detail["solved"], detail["dof"], detail["status"] = t.solve.Solved, t.solve.DOF, t.solve.Status
			}
			out[what], out["count"] = []map[string]any{detail}, 1
		}
	}
	if more {
		next := suggest(what)
		next["start"], next["limit"] = start+limit, limit
		if args.SketchID != "" {
			next["sketchId"] = args.SketchID
		}
		if args.FeatureID != "" {
			next["featureId"] = args.FeatureID
		}
		if args.BodyIndex != nil {
			next["bodyIndex"] = *args.BodyIndex
		}
		if args.PlanarOnly {
			next["planarOnly"] = true
		}
		if len(args.Normal) > 0 {
			next["normal"] = args.Normal
		}
		out["truncated"] = true
	}
	return finish()
}

// Entity and constraint lists use the same window. IDs are permanent
// references, so a relation can refer to an entity from another page.
func sketchPage(sk *cad.Sketch, start, limit int) (map[string]any, bool) {
	n, m := min(start, len(sk.Entities)), min(start, len(sk.Constraints))
	endE, endC := min(n+limit, len(sk.Entities)), min(m+limit, len(sk.Constraints))
	ents := make([]map[string]any, 0, endE-n)
	for _, e := range sk.Entities[n:endE] {
		ents = append(ents, describeEntity(e))
	}
	rels := make([]map[string]any, 0, endC-m)
	for _, c := range sk.Constraints[m:endC] {
		r := map[string]any{"id": c.ID, "kind": c.Kind}
		if c.A.Entity != "" {
			r["a"] = c.A
		}
		if c.B.Entity != "" {
			r["b"] = c.B
		}
		if len(c.Refs) > 0 {
			r["refs"] = c.Refs
		}
		if c.Inferred {
			r["inferred"] = true
		}
		if c.Dir != "" {
			r["dir"] = c.Dir
		}
		switch c.Kind {
		case cad.Distance, cad.Radius, cad.Diameter, cad.ArcLength, cad.AngleRel:
			r["value"], r["driving"] = sketchScalar(c.Value), c.Driving
		}
		rels = append(rels, r)
	}
	detail := map[string]any{
		"id": sk.ID, "support": sk.Support, "name": sk.Name, "planeOrigin": vec3Arr(sk.Plane.Origin),
		"planeXDir": vec3Arr(sk.Plane.XDir), "planeYDir": vec3Arr(sk.Plane.YDir),
		"entityCount": len(sk.Entities), "constraintCount": len(sk.Constraints), "entities": ents, "constraints": rels,
	}
	return detail, endE < len(sk.Entities) || endC < len(sk.Constraints)
}
