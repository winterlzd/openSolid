package main

import (
	"fmt"
	"slices"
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
	if t.kind == "home" && (what == "" || what == "summary" || what == "state") && args.DocID == "" && args.IfRevision == nil {
		return mcp.JSONResult(a.compactActiveDocLocked())
	}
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
			if r := t.partDoc.Reconstruction; r != nil {
				out["reconstruction"] = compactReconstruction(r)
			}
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
				for _, f := range t.partDoc.Features {
					if f.Kind == cad.FeatHole && !f.Suppressed && f.Error == "" {
						suggest("holes")
						break
					}
				}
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
		filtered := args.Kind != "" || args.ID != ""
		if filtered && args.SketchID == "" {
			args.SketchID = t.editID
			if args.SketchID == "" {
				return mcp.ErrorResult("Specify sketchId from inspect what=sketches or edit a sketch first.")
			}
		}
		if args.SketchID == "" {
			sketches := t.partDoc.Sketches
			n := min(start, len(sketches))
			last := min(n+limit, len(sketches))
			rows := make([]map[string]any, 0, last-n)
			for _, sk := range sketches[n:last] {
				row := map[string]any{"id": sk.ID, "support": sk.Support, "name": sk.Name,
					"entityCount": len(sk.Entities), "constraintCount": len(sk.Constraints)}
				describeSketchSource(t.partDoc, sk, row, false)
				rows = append(rows, row)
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
			if filtered {
				var err error
				detail, more, err = filteredSketchPage(sk, args.Kind, args.ID, start, limit)
				if err != nil {
					return mcp.ErrorResult(err.Error())
				}
			} else {
				detail, more = sketchPage(sk, start, limit)
			}
			describeSketchSource(t.partDoc, sk, detail, false)
			if t.partBuild != nil && t.partBuild.SupportErrors[sk.ID] != "" {
				detail["supportError"] = t.partBuild.SupportErrors[sk.ID]
			}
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
			if what == "sketches" {
				if args.Kind != "" {
					next["kind"] = args.Kind
				}
				if args.ID != "" {
					next["id"] = args.ID
				}
			}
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
		rels = append(rels, describeConstraint(sk, c))
	}
	detail := map[string]any{
		"id": sk.ID, "support": sk.Support, "name": sk.Name, "planeOrigin": vec3Arr(sk.Plane.Origin),
		"planeXDir": vec3Arr(sk.Plane.XDir), "planeYDir": vec3Arr(sk.Plane.YDir),
		"entityCount": len(sk.Entities), "constraintCount": len(sk.Constraints), "entities": ents, "constraints": rels,
	}
	return detail, endE < len(sk.Entities) || endC < len(sk.Constraints)
}

// Original labels are historical data. Paged summaries expose counts
// only. Current constraints carry their own live values and object IDs.
func describeSketchSource(doc *cad.Document, sk *cad.Sketch, out map[string]any, full bool) {
	if src := sk.SolidWorks; src != nil {
		out["source"] = "sldprt"
		out["sourceId"] = src.ID
		out["detached"] = true
		for _, f := range doc.Features {
			if f.SketchID == sk.ID {
				out["detached"] = false
				out["featureId"] = f.ID
				break
			}
		}
		out["hidden"] = sk.Hidden
		out["sourceDimensionCount"] = len(src.Dimensions)
		if n := len(src.LabelPositions); n > 0 {
			out["sourcePositionCount"] = n
		}
		if n := len(src.ReferenceIDs); n != 0 {
			linked, fixed, removed := 0, 0, 0
			for _, id := range src.ReferenceIDs {
				e := sk.Entity(id)
				switch {
				case e == nil:
					removed++
				case e.Projection != nil:
					linked++
				case slices.ContainsFunc(sk.Constraints, func(c *cad.Constraint) bool {
					return c.Kind == cad.Fixed && len(c.Refs) == 1 && c.Refs[0] == id
				}):
					fixed++
				}
			}
			out["referenceCount"], out["linkedCount"], out["fixedCount"] = n, linked, fixed
			if removed > 0 {
				out["removedCount"] = removed
			}
		}
		if full && len(src.Dimensions) > 0 {
			out["originalLabels"] = src.Dimensions
		}
	}
}

func addLabelPositions(sk *cad.Sketch, c *cad.Constraint, r map[string]any) {
	if c.LabelPlaced || c.Pos != (cad.Vec2{}) {
		r["pos"] = [2]float64{sketchScalar(c.Pos.X), sketchScalar(c.Pos.Y)}
	}
	if src := sk.SolidWorks; src != nil {
		if p, ok := src.LabelPositions[c.SourceDimension]; ok {
			r["sourcePos"] = [2]float64{sketchScalar(p.X), sketchScalar(p.Y)}
		}
	}
}

func describeConstraint(sk *cad.Sketch, c *cad.Constraint) map[string]any {
	r := map[string]any{"id": c.ID, "kind": c.Kind}
	if c.SourceDimension != "" {
		r["sourceDimension"] = c.SourceDimension
	}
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
		addLabelPositions(sk, c, r)
	}
	return r
}

// A segment filter never guesses at screen-space hits. Addresses stay
// valid in the original sketch, independent of the filter or page offset.
func filteredSketchPage(sk *cad.Sketch, kind, id string, start, limit int) (map[string]any, bool, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		kind = "entities"
	}
	switch kind {
	case "entities", "segments", "points", "projections", "relations", "dimensions":
	default:
		return nil, false, fmt.Errorf("sketches kind must be entities, segments, points, projections, dimensions or relations")
	}
	constraints := kind == "dimensions" || kind == "relations"
	if id != "" {
		if err := resolveEntityRef(sk, &id, ""); err != nil {
			if !constraints || !slices.ContainsFunc(sk.Constraints, func(c *cad.Constraint) bool { return c != nil && c.ID == id }) {
				return nil, false, err
			}
		}
	}
	rows := make([]map[string]any, 0, limit)
	skip := start
	more := false
	take := func() bool {
		if skip > 0 {
			skip--
			return false
		}
		if len(rows) >= limit {
			more = true
			return false
		}
		return true
	}
	if constraints {
		for _, c := range sk.Constraints {
			if c == nil || c.IsDimension() != (kind == "dimensions") {
				continue
			}
			if id != "" && c.ID != id && c.A.Entity != id && c.B.Entity != id && !slices.Contains(c.Refs, id) {
				continue
			}
			if !take() {
				if more {
					break
				}
				continue
			}
			item := describeConstraint(sk, c)
			if c.IsDimension() {
				unit := "mm"
				if c.Kind == cad.AngleRel {
					unit = "deg"
				}
				item["unit"] = unit
			}
			rows = append(rows, item)
		}
	} else {
		for _, e := range sk.Entities {
			if e == nil || id != "" && e.ID != id {
				continue
			}
			if kind == "segments" && (e.Kind == cad.EntityPoint || e.Kind == cad.EntityText) {
				continue
			}
			if kind == "projections" && e.Projection == nil {
				continue
			}
			if kind == "points" {
				if skip >= len(e.Pts) {
					skip -= len(e.Pts)
					continue
				}
				for i, pt := range e.Pts {
					if !take() {
						if more {
							break
						}
						continue
					}
					row := map[string]any{"entityId": e.ID, "pointIndex": i, "point": [2]float64{sketchScalar(pt.X), sketchScalar(pt.Y)}, "kind": e.Kind}
					if e.Construction {
						row["construction"] = true
					}
					if e.Projection != nil {
						row["projected"] = true
					}
					rows = append(rows, row)
				}
				if more {
					break
				}
			} else if take() {
				if kind == "projections" {
					item := describeEntitySource(e)
					item["sourceKind"] = e.Projection.CurveKind
					rows = append(rows, item)
					continue
				}
				item := describeEntity(e)
				if sk.SolidWorks != nil && slices.Contains(sk.SolidWorks.ReferenceIDs, e.ID) {
					item["sourceReference"] = true
				}
				rows = append(rows, item)
			} else if more {
				break
			}
		}
	}
	return map[string]any{"id": sk.ID, "support": sk.Support, "count": len(rows), kind: rows}, more, nil
}

// Return a bounded group of persistent IDs. A compact conversion recipe
// always refers to the whole group, even when its ID list spans pages.
func (a *mcpAdapter) inspectConnected(args mcpInspectArgs, what, kind string) *mcp.ToolResult {
	start, limit := 0, args.Limit
	if args.Start != nil {
		start = *args.Start
	}
	if limit == 0 {
		limit = 8
	}
	id, face := strings.TrimSpace(args.ID), strings.TrimSpace(args.FaceTopoID)
	if id == "" || start < 0 || limit < 1 || limit > 24 {
		return mcp.ErrorResult("Use id=<topoId> from inspect edges or faces. start is zero-based, limit 1..24.")
	}
	mode := kind
	if kind == "tangent" {
		mode += "_" + what
	} else if what != "edges" {
		return mcp.ErrorResult("Select one loop using what=edges, kind=loop, id=<edge topoId> and optional params.faceTopoId")
	}
	if args.Normal != nil || args.PlanarOnly || args.FeatureID != "" {
		return mcp.ErrorResult("Connected selections require the whole boundary. Omit normal, planarOnly and featureId.")
	}
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	t := a.svc.ws.activeTab()
	if conflict := args.conflictLocked(t); conflict != nil {
		return conflict
	}
	if t.kind != DocKindPart || t.partBuild == nil {
		return mcp.ErrorResult("Switch to a part with a solid first.")
	}
	group, err := cad.SelectConnected(t.partBuild.BodyTess, mode, cad.TopoID(id), cad.TopoID(face))
	if err != nil {
		return mcp.ErrorResult(err.Error())
	}
	if args.BodyIndex != nil && group.BodyIndex != *args.BodyIndex {
		return mcp.ErrorResult("The selected topology is on another body. Inspect edges or faces first.")
	}
	total := len(group.TopoIDs)
	start = min(start, total)
	end := min(start+limit, total)
	reply := map[string]any{"docId": t.id, "revision": t.rev, "bodyIndex": group.BodyIndex, "kind": kind, "total": total, "start": start, "count": end - start, "topoIds": group.TopoIDs[start:end]}
	call := func(start int, face cad.TopoID) map[string]any {
		args := map[string]any{"what": what, "kind": kind, "id": id, "bodyIndex": group.BodyIndex, "start": start, "limit": limit, "docId": t.id, "ifRevision": t.rev}
		if face != "" {
			args["params"] = map[string]any{"faceTopoId": face}
		}
		return args
	}
	if end < total {
		reply["truncated"] = true
		reply["nextInspect"] = []map[string]any{call(end, group.FaceID)}
	}
	if what == "edges" {
		reply["closed"] = group.Closed
		if group.FaceID != "" {
			reply["faceTopoId"] = group.FaceID
		}
		if group.OtherFaceID != "" {
			reply["otherLoop"] = call(0, group.OtherFaceID)
		}
		if t.editID != "" && total <= 2048 {
			params := map[string]any{"edgeTopoId": id, "selection": kind, "sketchId": t.editID}
			if group.FaceID != "" {
				params["faceTopoId"] = group.FaceID
			}
			reply["convertParams"] = map[string]any{"action": "convert", "docId": t.id, "ifRevision": t.rev, "params": params}
		}
	}
	return mcp.JSONResult(reply)
}
