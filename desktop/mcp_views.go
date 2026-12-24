package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

// Hold the workspace lock only long enough to take an isolated geometry copy.
// In particular, an answer must never mix a part's bounds and another tab's cut.
type projectionSource struct {
	docID, kind, side, method string
	revision                  int
	bodies                    []cad.ProjectionBody
	picks                     map[int]projectionFaces
}

type projectionFaces struct {
	component string
	pose      cad.Pose
	faces     []cad.FaceGroup
	problems  map[cad.TopoID]string
}

func (a *mcpAdapter) projectionSource(ctx context.Context, args mcpInspectArgs, section bool) (projectionSource, *mcp.ToolResult) {
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	wm := a.svc.ws
	t := wm.activeTab()
	if conflict := args.conflictLocked(t); conflict != nil {
		return projectionSource{}, conflict
	}
	src := projectionSource{docID: t.id, kind: string(t.kind), revision: t.rev, side: strings.ToLower(wm.sidePlane()), method: wm.projectionMethod()}
	if strings.EqualFold(strings.TrimSpace(args.What), "pick") || strings.EqualFold(strings.TrimSpace(args.What), "ray") {
		src.picks = make(map[int]projectionFaces)
	}
	index := 0
	add := func(meshes []*cad.Mesh, tess []*cad.Tessellation, component string, pose cad.Pose) {
		var problems map[cad.TopoID]string
		if src.picks != nil {
			problems = cad.TopologyProblems(tess)
		}
		for i, m := range meshes {
			if ctx.Err() != nil {
				return
			}
			idx := index
			index++
			if (args.BodyIndex != nil && *args.BodyIndex != idx) || m == nil || len(m.Tris) == 0 {
				continue
			}
			body := cad.ProjectionBody{
				Index: idx, ComponentID: component,
				Mesh: &cad.Mesh{Verts: slices.Clone(m.Verts), Tris: slices.Clone(m.Tris)},
			}
			if src.picks != nil {
				body.Mesh.FaceIDs = slices.Clone(m.FaceIDs)
				set := projectionFaces{component: component, pose: pose, problems: problems}
				if i < len(tess) && tess[i] != nil {
					set.faces = slices.Clone(tess[i].FaceGroups)
				}
				src.picks[idx] = set
			} else if !section && i < len(tess) && tess[i] != nil {
				for _, e := range tess[i].EdgeGroups {
					if e.CurveKind != "circle" || e.Radius <= 0 {
						continue
					}
					ring := cad.ProjectionRing{Center: e.Center, Axis: e.Normal, Radius: e.Radius}
					if component != "" {
						ring.Center = pose.TransformPoint(e.Center)
						ring.Axis = pose.TransformDir(e.Normal)
					}
					body.Rings = append(body.Rings, ring)
				}
			}
			src.bodies = append(src.bodies, body)
		}
	}
	switch t.kind {
	case DocKindPart:
		if b := t.partBuild; b != nil {
			add(b.Bodies, b.BodyTess, "", cad.Pose{})
		}
	case DocKindAssembly:
		if b := t.asmBuild; b != nil {
			for _, instance := range b.Components {
				if instance == nil || instance.Comp == nil || instance.Comp.Suppressed {
					continue
				}
				add(instance.WorldMeshes, instance.LocalTess, instance.Comp.ID, instance.Comp.Pose)
			}
		}
	default:
		return src, mcp.ErrorResult("Use drawing(action=inspect) for a sheet, or switch to the source part/assembly.")
	}
	if ctx.Err() != nil {
		return src, mcp.ErrorResult(ctx.Err().Error())
	}
	if len(src.bodies) == 0 {
		if args.BodyIndex != nil {
			return src, mcp.ErrorResult(fmt.Sprintf("bodyIndex %d unavailable (%d bodies, zero based). Omit bodyIndex for all.", *args.BodyIndex, index))
		}
		return src, mcp.ErrorResult("No solid bodies. Inspect the active document, finish the sketch and create a solid first.")
	}
	return src, nil
}

func projectionQuery(args mcpInspectArgs, section bool) (cad.ProjectionQuery, error) {
	q := cad.ProjectionQuery{View: strings.ToLower(strings.TrimSpace(args.View)), Section: section, Offset: args.Offset, At: args.At, MapWidth: 20}
	q.Pick = strings.EqualFold(strings.TrimSpace(args.What), "pick")
	if args.Layers != nil {
		if !q.Pick || *args.Layers < 1 || *args.Layers > 8 || *args.Layers*len(args.Probes) > 32 {
			return q, fmt.Errorf("layers is for pick only, 1..8 nearest faces, up to 32 total (layers × probes). Try fewer probes")
		}
		q.Layers = *args.Layers
	}
	if q.Pick {
		if len(args.Probes) == 0 {
			return q, fmt.Errorf("pick needs probes:[[u,v],...] in projected mm, e.g. view:top probes:[[0,0]]")
		}
		q.MapWidth = 0
	}
	if q.View == "multi" || q.View == "three" || q.View == "three_views" {
		if section || q.Pick || len(args.Normal) > 0 {
			return q, fmt.Errorf("multi requires orthographic views. For pick or a section use one view or normal")
		}
		q.View = ""
	}
	if args.MapWidth != nil {
		q.MapWidth = *args.MapWidth
	}
	if q.MapWidth < 0 || q.MapWidth > 64 || len(q.At) > 16 || len(args.Probes) > 16 {
		return q, fmt.Errorf("mapWidth must be 0..64 (0 omits the map), at and probes allow up to 16 items each")
	}
	for _, p := range args.Probes {
		if len(p) != 2 {
			return q, fmt.Errorf("probes expects [[u,v],...], for example [[0,0],[10,0]]")
		}
		q.Probes = append(q.Probes, cad.V2(p[0], p[1]))
	}
	if len(args.Normal) > 0 {
		if q.View != "" && q.View != "custom" {
			return q, fmt.Errorf("supply view or normal, not both")
		}
		if len(args.Normal) != 3 || parseVec3(args.Normal).Unit().Len() < .5 {
			return q, fmt.Errorf("normal must be a nonzero [x,y,z]")
		}
		q.View = "custom"
		q.Direction = parseVec3(args.Normal)
	}
	if !section && (args.Offset != nil || len(args.Origin) > 0) {
		return q, fmt.Errorf("offset and origin select a section. Use what=section_view")
	}
	if len(args.Origin) > 0 {
		if len(args.Origin) != 3 || args.Offset != nil {
			return q, fmt.Errorf("choose origin:[x,y,z] or offset in mm")
		}
		v := parseVec3(args.Origin)
		q.Through = &v
	}
	if (section || q.Pick) && q.View == "" {
		q.View = "front"
	}
	if q.View == "" && (len(q.At) > 0 || len(q.Probes) > 0) {
		return q, fmt.Errorf("at/probes need a single view, for example {\"what\":\"views\",\"view\":\"top\",\"probes\":[[0,0]]}")
	}
	switch q.View {
	case "", "front", "back", "top", "bottom", "right", "left", "side":
	case "custom":
		if q.Direction.Len() == 0 {
			return q, fmt.Errorf("custom view requires a normal")
		}
	default:
		return q, fmt.Errorf("use front, top, side, right, left, bottom, back or normal:[x,y,z]")
	}
	return q, nil
}

func (a *mcpAdapter) handleProjection(ctx context.Context, args mcpInspectArgs, section bool) (*mcp.ToolResult, error) {
	q, err := projectionQuery(args, section)
	if err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	src, failure := a.projectionSource(ctx, args, section)
	if failure != nil {
		return failure, nil
	}
	reply, err := projectionReply(ctx, src, args, q, false)
	if err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	return mcp.JSONResult(reply), nil
}

func projectionReply(ctx context.Context, src projectionSource, args mcpInspectArgs, q cad.ProjectionQuery, preview bool) (map[string]any, error) {
	section := q.Section
	if q.View == "side" {
		q.View = src.side
	}
	names := []string{q.View}
	if q.View == "" {
		names = []string{"front", "top", src.side}
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 8
	}
	limit = min(limit, 24)
	reply := map[string]any{
		"docId": src.docID, "docType": src.kind, "revision": src.revision, "units": "mm", "bodyCount": len(src.bodies),
		"projectionMethod": src.method, "sideView": src.side, "basis": "[u right,v up,depth toward viewer], world origin",
		"precision": "tessellated approximation, rounded to four decimal places",
	}
	if args.BodyIndex != nil {
		reply["bodyIndex"] = *args.BodyIndex
	}
	if q.MapWidth > 0 {
		reply["legend"] = "sampled # material . empty, +v at top. Measure with rows or probes."
	}
	if src.kind == string(DocKindAssembly) {
		ids := make(map[int]string)
		for _, body := range src.bodies[:min(len(src.bodies), limit)] {
			ids[body.Index] = body.ComponentID
		}
		reply["componentByBody"] = ids
		if len(ids) < len(src.bodies) {
			reply["componentsTruncated"] = true
		}
	}
	var views []map[string]any
	var followUps []map[string]any
	bestCount := -1
	suggest := !preview && textToolProfile(ctx) && !section && len(q.Probes) == 0
	for _, name := range names {
		q.View = name
		result, err := cad.InspectProjection(ctx, src.bodies, q)
		if err != nil {
			return nil, err
		}
		views = append(views, projectionSummary(src, q, result, limit))
		if suggest && len(result.Circles) > bestCount {
			bestCount = len(result.Circles)
			followUps = nextProjectionCalls(src, q, result, args.BodyIndex)
		}
	}
	reply["views"] = views
	if section && len(src.bodies) > 1 {
		reply["areaRule"] = "sum per body, overlaps counted per body"
	}
	if preview {
		delete(reply, "docId")
		delete(reply, "revision")
	} else if len(followUps) > 0 {
		reply["nextInspect"] = followUps
	} else if q.Pick && src.kind == string(DocKindPart) {
		reply["next"] = "For a planar hit, merge primitiveParams into create_primitive, add kind and sizes. Re-pick after edits."
	} else if !section && !textToolProfile(ctx) {
		reply["next"] = "inspect what=section_view view=front (mid-depth by default), or what=schema kind=views for probes"
	}
	return reply, nil
}

// Return ready-to-use arguments rather than asking a small model to convert
// a screen coordinate or infer which plane intersects an off-centre rim.
// A circle may be a boss or a hole. Only a probe can establish material depth.
func nextProjectionCalls(src projectionSource, q cad.ProjectionQuery, p cad.Projection, body *int) []map[string]any {
	probe := map[string]any{"what": "views", "view": q.View, "mapWidth": 0}
	cut := map[string]any{"what": "section_view", "normal": vec3Arr(p.V), "mapWidth": 0}
	switch {
	case p.V.Y == 1:
		cut["view"] = "top"
		delete(cut, "normal")
	case p.V.Z == 1 || p.V.Z == -1:
		cut["view"] = "front"
		delete(cut, "normal")
	}
	if q.View == "custom" {
		delete(probe, "view")
		probe["normal"] = []float64{q.Direction.X, q.Direction.Y, q.Direction.Z}
		cut["normal"] = []float64{p.V.X, p.V.Y, p.V.Z}
		delete(cut, "view")
	}
	points := make([][2]float64, 0, 4)
	for _, rim := range p.Circles {
		uv := vec2Arr(rim.UV)
		if !slices.Contains(points, uv) {
			points = append(points, uv)
			if len(points) == 4 {
				break
			}
		}
	}
	if len(points) == 0 {
		points = append(points, vec2Arr(cad.V2((p.Min.X+p.Max.X)/2, (p.Min.Y+p.Max.Y)/2)))
	}
	probe["probes"] = points
	offset := points[0][1]
	if cut["view"] == "front" {
		offset *= p.V.Z
	}
	cut["offset"] = offset
	calls := []map[string]any{probe, cut}
	for _, call := range calls {
		call["docId"], call["ifRevision"] = src.docID, src.revision
		if body != nil {
			call["bodyIndex"] = *body
		}
	}
	return calls
}

func roundedIntervals(spans []cad.Interval, limit int) [][2]float64 {
	out := make([][2]float64, 0, min(limit, len(spans)))
	for _, r := range spans[:min(len(spans), limit)] {
		out = append(out, [2]float64{round4(r[0]), round4(r[1])})
	}
	return out
}

func projectionSummary(src projectionSource, q cad.ProjectionQuery, p cad.Projection, limit int) map[string]any {
	trunc := false
	v := map[string]any{
		"view": q.View, "axes": [3][3]float64{vec3Arr(p.U), vec3Arr(p.V), vec3Arr(p.N)},
		"modelMin": vec3Arr(p.Min), "modelMax": vec3Arr(p.Max), "size": vec3Arr(p.Max.Sub(p.Min)),
	}
	rows := make([]map[string]any, len(p.At))
	for i, y := range p.At {
		rows[i] = map[string]any{"v": round4(y), "materialU": roundedIntervals(p.Spans[i], limit)}
		if len(p.Spans[i]) > limit {
			rows[i]["truncated"] = true
			trunc = true
		}
	}
	v["rows"] = rows
	if len(p.Map) > 0 {
		v["map"] = p.Map
	}
	if len(q.Probes) > 0 {
		probes := make([]map[string]any, len(q.Probes))
		for i, uv := range q.Probes {
			probe := map[string]any{"uv": vec2Arr(uv)}
			if p.Ambiguous[i] {
				probe["warning"] = "unpaired depth crossings, move the probe off a boundary"
			} else {
				probe["materialDepth"] = roundedIntervals(p.Depths[i], limit)
				solid := 0.0
				for _, span := range p.Depths[i] {
					solid += span[1] - span[0]
				}
				probe["totalThickness"] = round4(solid)
				if len(p.Depths[i]) > limit {
					probe["truncated"] = true
					trunc = true
				}
			}
			if q.Pick {
				picks := p.Hits[i]
				probe["hit"] = nil
				if len(picks.Faces) != 0 {
					probe["hit"] = src.pickSummary(p, uv, i, picks.Faces[0], q.Layers > 1)
				}
				if q.Layers > 1 {
					behind := make([]map[string]any, 0, len(picks.Faces))
					for j := 1; j < len(picks.Faces); j++ {
						behind = append(behind, src.pickSummary(p, uv, i, picks.Faces[j], true))
					}
					probe["behind"] = behind
					if picks.More {
						probe["moreHits"] = true
					}
				}
			}
			probes[i] = probe
		}
		v["probes"] = probes
	}
	if count := len(p.Circles); count > 0 {
		var circles []map[string]any
		for _, r := range p.Circles[:min(count, limit)] {
			circles = append(circles, map[string]any{"bodyIndex": r.Body, "uv": vec2Arr(r.UV), "diameter": round4(r.Diameter), "rimDepth": [2]float64{round4(r.Depth[0]), round4(r.Depth[1])}})
		}
		v["circleCount"], v["circles"] = count, circles
		trunc = trunc || count > limit
	}
	if q.Section {
		count := len(p.Loops)
		v["offset"], v["loopCount"] = round4(p.Cut), count
		if p.Touches > 0 {
			v["touchOnlyBodies"] = p.Touches
		}
		if p.OpenContours > 0 {
			v["openContours"] = p.OpenContours
			v["warning"] = "open or branching contour, area unavailable. Move the cut or check geometry."
			delete(v, "map")
			delete(v, "rows")
		} else {
			v["sectionArea"] = round4(p.SectionArea)
			if count == 0 {
				v["empty"] = true
			}
		}
		loops := make([]map[string]any, 0, min(count, limit))
		for _, c := range p.Loops[:min(count, limit)] {
			loops = append(loops, map[string]any{"bodyIndex": c.Body, "hole": c.Hole, "min": vec2Arr(c.Min), "max": vec2Arr(c.Max),
				"centroid": vec2Arr(c.Centroid), "area": round4(c.Area), "perimeter": round4(c.Perimeter)})
		}
		v["loops"] = loops
		trunc = trunc || count > limit
	}
	if trunc {
		v["truncated"] = true
	}
	return v
}

// A part's planar attachment is defined in the support's own coordinates.
// These can differ from screen UV (e.g. back and inclined views). Return
// the exact same projected origin and basis as resolvePlaneLocked uses.
func (src projectionSource) pickSummary(p cad.Projection, uv cad.Vec2, i int, h cad.ProjectionHit, layered bool) map[string]any {
	point := p.U.Scale(uv.X).Add(p.V.Scale(uv.Y)).Add(p.N.Scale(h.Depth))
	hit := src.describeHit(point, h, p.Ambiguous[i])
	if layered {
		hit["depth"] = round4(h.Depth)
	}
	return hit
}

func (src projectionSource) describeHit(point cad.Vec3, h cad.ProjectionHit, ambiguous bool) map[string]any {
	hit := map[string]any{}
	if h.Boundary || ambiguous {
		hit["warning"] = "ambiguous boundary. Move the probe into a face or select one bodyIndex."
		return hit
	}
	set := src.picks[h.Body]
	hit["bodyIndex"], hit["point"] = h.Body, vec3Arr(point)
	if set.component != "" {
		hit["componentId"] = set.component
	}
	if h.Face == "" || set.problems[h.Face] != "" {
		hit["warning"] = "missing or ambiguous topology. Inspect faces before attaching."
		return hit
	}
	for _, fg := range set.faces {
		if fg.ID != h.Face {
			continue
		}
		hit["faceTopoId"] = string(h.Face)
		if fg.PlanarRegion != "" {
			hit["planarRegion"] = string(fg.PlanarRegion)
		}
		hit["planar"], hit["kind"] = fg.Planar, string(fg.SurfaceKind)
		if fg.FeatureID != "" {
			hit["featureId"] = fg.FeatureID
		}
		if fg.Planar {
			n := fg.Normal.Unit()
			if set.component != "" {
				hit["normal"] = vec3Arr(set.pose.TransformDir(n))
			} else {
				hit["normal"] = vec3Arr(n)
				pl := cad.AxisAlignedPlane(cad.ProjectWorldOriginOntoPlane(fg.Origin, n), n)
				hit["primitiveParams"] = map[string]any{
					"faceTopoId": string(h.Face), "bodyIndex": h.Body,
					"center": vec2Arr(pl.ToLocal(point)), "docId": src.docID, "ifRevision": src.revision,
				}
			}
		}
		return hit
	}
	hit["warning"] = "face no longer in topology"
	return hit
}

func (a *mcpAdapter) handleRay(ctx context.Context, args mcpInspectArgs) *mcp.ToolResult {
	if args.RequireExact {
		return mcp.ErrorResult("ray samples the display mesh. For exact clearance use inspect what=measure with two faceTopoId refs, componentId for assembly faces and params.requireExact:true.")
	}
	if len(args.Direction) != 3 || len(args.Origin) != 3 {
		return mcp.ErrorResult(`ray needs origin:[x,y,z] in mm and direction:[dx,dy,dz], e.g. {"what":"ray","origin":[10,20,0],"direction":[0,-1,0]}`)
	}
	if args.View != "" || args.Normal != nil || args.At != nil || args.Probes != nil || args.MapWidth != nil || args.Offset != nil {
		return mcp.ErrorResult("ray takes world origin and direction only. Use pick for view + probes.")
	}
	layers := 1
	if args.Layers != nil {
		layers = *args.Layers
	}
	if layers < 1 || layers > 8 {
		return mcp.ErrorResult("ray uses layers:1..8")
	}
	limit := args.Limit
	if limit == 0 {
		limit = 8
	}
	if limit < 1 || limit > 24 {
		return mcp.ErrorResult("ray uses limit:1..24 for intervals")
	}
	origin, direction := parseVec3(args.Origin), parseVec3(args.Direction)
	if direction == (cad.Vec3{}) {
		return mcp.ErrorResult("ray needs a nonzero direction")
	}
	src, failure := a.projectionSource(ctx, args, false)
	if failure != nil {
		return failure
	}
	ray, err := cad.InspectRay(ctx, src.bodies, origin, direction, layers)
	if err != nil {
		return mcp.ErrorResult(err.Error())
	}
	reply := map[string]any{
		"docId": src.docID, "docType": src.kind, "revision": src.revision, "units": "mm",
		"precision": "tessellated approximation, distance from origin in mm",
		"basis":     "mesh",
		"origin":    args.Origin, "direction": args.Direction, "hit": nil,
	}
	if src.kind == string(DocKindAssembly) {
		reply["clearanceHint"] = "For fits use inspect measure on the two cylindrical faces with componentId, faceTopoId and requireExact:true. End faces can touch."
	}
	if ray.Ambiguous {
		reply["warning"] = "unpaired depth crossings. Move the origin off a boundary or choose bodyIndex."
	} else {
		reply["materialDistance"] = roundedIntervals(ray.Material, limit)
		var total float64
		for _, span := range ray.Material {
			total += span[1] - span[0]
		}
		reply["totalThickness"] = round4(total)
		if len(ray.Material) > limit {
			reply["truncated"] = true
			reply["intervalCount"] = len(ray.Material)
		}
	}
	behind := make([]map[string]any, 0, len(ray.Hits.Faces))
	for i, h := range ray.Hits.Faces {
		distance := max(0, -h.Depth)
		point := origin.Add(ray.Direction.Scale(distance))
		hit := src.describeHit(point, h, ray.Ambiguous)
		hit["distance"] = round4(distance)
		if i == 0 {
			reply["hit"] = hit
		} else {
			behind = append(behind, hit)
		}
	}
	if layers > 1 {
		reply["behind"] = behind
	}
	if ray.Hits.More {
		reply["moreHits"] = true
	}
	if textToolProfile(ctx) && ((ray.Hits.More && layers < 8) || (len(ray.Material) > limit && limit < 24)) {
		next := map[string]any{"what": "ray", "origin": args.Origin, "direction": args.Direction, "docId": src.docID, "ifRevision": src.revision}
		if ray.Hits.More {
			layers = min(8, layers*2)
		}
		if len(ray.Material) > limit {
			limit = min(24, len(ray.Material))
		}
		if args.BodyIndex != nil {
			next["bodyIndex"] = *args.BodyIndex
		}
		next["layers"], next["limit"] = layers, limit
		reply["nextInspect"] = []map[string]any{next}
	}
	return mcp.JSONResult(reply)
}
