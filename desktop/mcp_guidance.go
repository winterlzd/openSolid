package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"sort"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

// Envelope keys that callers (e.g. MCPBridgeClient or batch ops) may attach
// without triggering unknown-field warnings.
var mcpEnvelopeIgnoreKeys = []string{
	"params", "ifRevision", "docId", "type", "opType",
}

// High-frequency synonym aliases normalized transparently before decoding.
var mcpPrimitiveAliases = map[string]string{
	"pos":            "center",
	"position":       "center",
	"dia":            "diameter",
	"diam":           "diameter",
	"r":              "radius",
	"r1":             "radius1",
	"r2":             "radius2",
	"d1":             "diameter1",
	"d2":             "diameter2",
	"outerr":         "outerRadius",
	"outer_r":        "outerRadius",
	"innerr":         "innerRadius",
	"inner_r":        "innerRadius",
	"od":             "outerDiameter",
	"id":             "innerDiameter",
	"wallthickness":  "wall",
	"wall_thickness": "wall",
	"length":         "depth",
	"len":            "depth",
	"filletradius":   "cornerRadius",
	"cornerr":        "cornerRadius",
	"world_center":   "worldCenter",
	"worldcenter":    "worldCenter",
	"start":          "from",
	"end":            "to",
	"p1":             "from",
	"p2":             "to",
	"attachface":     "attach",
	"attach_face":    "attach",
	"face":           "attach",
}

var mcpFeatureAliases = map[string]string{
	"pos":               "center",
	"position":          "center",
	"dia":               "diameter",
	"diam":              "diameter",
	"r":                 "radius",
	"filletradius":      "radius",
	"fillet_radius":     "radius",
	"chamferdistance":   "distance",
	"chamfer_distance":  "distance",
	"chamfersize":       "distance",
	"chamfer_size":      "distance",
	"dist":              "distance",
	"hole_type":         "holeType",
	"holetype":          "holeType",
	"hole_size":         "size",
	"holesize":          "size",
	"hole_standard":     "standard",
	"holestandard":      "standard",
	"throughall":        "through",
	"through_all":       "through",
	"wallthickness":     "thickness",
	"wall_thickness":    "thickness",
	"shellthickness":    "thickness",
	"shell_thickness":   "thickness",
	"edge_filter":       "edgeFilter",
	"face_filter":       "faceFilter",
	"edge_topo_ids":     "edgeTopoIds",
	"face_topo_ids":     "faceTopoIds",
	"face_topo_id":      "faceTopoId",
	"sketch_id":         "sketchId",
	"source_feature":    "sourceFeature",
	"sourcefeatureid":   "sourceFeature",
	"source_feature_id": "sourceFeature",
	"end_condition":     "endCondition",
	"mirror_plane":      "mirrorPlane",
	"neutral_plane":     "neutralPlane",
	"bolt_circle":       "boltCircle",
	"rect_grid":         "rectGrid",
	"attachface":        "attach",
	"attach_face":       "attach",
	"length":            "depth",
	"len":               "depth",
}

var mcpProfileAliases = map[string]string{
	"pos":          "center",
	"position":     "center",
	"dia":          "diameter",
	"diam":         "diameter",
	"r":            "radius",
	"cornerr":      "cornerRadius",
	"filletradius": "cornerRadius",
	"angle":        "angleDeg",
	"w":            "width",
	"h":            "height",
	"pts":          "points",
}

var mcpSketchAliases = map[string]string{
	"sketch_id":        "sketchId",
	"face_topo_id":     "faceTopoId",
	"edge_topo_id":     "edgeTopoId",
	"entity_ids":       "entityIds",
	"entity_id":        "entityId",
	"dimension_id":     "dimensionId",
	"source_dimension": "sourceDimension",
	"label_pos":        "labelPos",
	"restore_label":    "restoreLabel",
	"constraint_id":    "constraintId",
	"axis_id":          "axisId",
	"entities_3d":      "entities3d",
	"constraint_3d":    "constraint3d",
	"fillet_radius":    "radius",
	"filletradius":     "radius",
	"r":                "radius",
	"dist":             "distance",
	"attachface":       "attach",
	"attach_face":      "attach",
}

var mcpProfileValidFields = []string{
	"kind", "center", "width", "height", "length", "cornerRadius",
	"x1", "y1", "x2", "y2", "a", "b", "radius", "diameter",
	"rx", "ry", "rotation", "angleDeg", "sides", "inscribed",
	"points", "start", "end", "cw", "closed", "holes", "segments", "rho", "startAngleDeg", "endAngleDeg",
}

var mcpBoltCircleValidFields = []string{"center", "diameter", "radius", "count", "startAngleDeg"}
var mcpBoltCircleAliases = map[string]string{
	"pos":         "center",
	"position":    "center",
	"dia":         "diameter",
	"diam":        "diameter",
	"pcd":         "diameter",
	"bcd":         "diameter",
	"r":           "radius",
	"n":           "count",
	"num":         "count",
	"holes":       "count",
	"angle":       "startAngleDeg",
	"startangle":  "startAngleDeg",
	"start_angle": "startAngleDeg",
}

var mcpRectGridValidFields = []string{"center", "dx", "dy", "nx", "ny"}
var mcpRectGridAliases = map[string]string{
	"pos":      "center",
	"position": "center",
	"spacingx": "dx",
	"pitchx":   "dx",
	"stepx":    "dx",
	"spacingy": "dy",
	"pitchy":   "dy",
	"stepy":    "dy",
	"countx":   "nx",
	"cols":     "nx",
	"columns":  "nx",
	"county":   "ny",
	"rows":     "ny",
}

var mcpAttachValidFields = []string{"face", "side", "direction", "featureId", "bodyIndex"}
var mcpAttachAliases = map[string]string{
	"target":     "face",
	"feature_id": "featureId",
	"body_index": "bodyIndex",
}

var mcpLoftSectionValidFields = []string{"plane", "attach", "faceTopoId", "faceIndex", "offset", "origin", "normal", "profile"}
var mcpLoftSectionAliases = map[string]string{
	"attachface":   "attach",
	"attach_face":  "attach",
	"face_topo_id": "faceTopoId",
	"face_index":   "faceIndex",
}

// Normalize only fields present on this tool. Parent keys are already canonical,
// so bolt_circle.pcd and boltCircle.diameter follow the same path.
type nestedDecoder func(json.RawMessage) (json.RawMessage, mcp.DecodeReport)

func objectDecoder(fields []string, aliases map[string]string, children func(map[string]json.RawMessage) ([]string, bool)) nestedDecoder {
	return func(raw json.RawMessage) (json.RawMessage, mcp.DecodeReport) {
		return mcp.NormalizeAndCheckObject(raw, fields, mcp.DecodeOptions{Aliases: aliases, NormalizeNested: children})
	}
}

func arrayDecoder(item nestedDecoder) nestedDecoder {
	return func(raw json.RawMessage) (json.RawMessage, mcp.DecodeReport) {
		var items []json.RawMessage
		var report mcp.DecodeReport
		if json.Unmarshal(raw, &items) != nil {
			return raw, report
		}
		changed := false
		for i, v := range items {
			next, rep := item(v)
			for _, w := range rep.Warnings {
				report.Warnings = append(report.Warnings, fmt.Sprintf("[%d].%s", i, w))
			}
			if !bytes.Equal(next, v) {
				items[i] = next
				changed = true
			}
		}
		if changed {
			if out, err := json.Marshal(items); err == nil {
				return out, report
			}
		}
		return raw, report
	}
}

type nestedField struct {
	key    string
	decode nestedDecoder
}

func nestedFields(fields ...nestedField) func(map[string]json.RawMessage) ([]string, bool) {
	return func(obj map[string]json.RawMessage) ([]string, bool) {
		var warnings []string
		changed := false
		for _, f := range fields {
			v, ok := obj[f.key]
			if !ok {
				continue
			}
			next, rep := f.decode(v)
			for _, w := range rep.Warnings {
				sep := "."
				if strings.HasPrefix(w, "[") {
					sep = ""
				}
				warnings = append(warnings, f.key+sep+w)
			}
			if !bytes.Equal(next, v) {
				obj[f.key] = next
				changed = true
			}
		}
		return warnings, changed
	}
}

func profileChildren(obj map[string]json.RawMessage) ([]string, bool) {
	profiles := arrayDecoder(objectDecoder(mcpProfileValidFields, mcpProfileAliases, profileChildren))
	return nestedFields(nestedField{"holes", profiles}, nestedField{"segments", profiles})(obj)
}

var attachField = nestedField{"attach", objectDecoder(mcpAttachValidFields, mcpAttachAliases, nil)}
var profileDecoder = objectDecoder(mcpProfileValidFields, mcpProfileAliases, profileChildren)
var profileField = nestedField{"profile", profileDecoder}
var featureChildren = nestedFields(attachField, profileField,
	nestedField{"pathProfile", profileDecoder},
	nestedField{"holes", arrayDecoder(profileDecoder)},
	nestedField{"profiles", arrayDecoder(objectDecoder(mcpLoftSectionValidFields, mcpLoftSectionAliases, nestedFields(attachField, profileField)))},
	nestedField{"boltCircle", objectDecoder(mcpBoltCircleValidFields, mcpBoltCircleAliases, nil)},
	nestedField{"rectGrid", objectDecoder(mcpRectGridValidFields, mcpRectGridAliases, nil)},
)

// Native EntityInput uses pts:[{x,y}], while inline profiles use points:[[u,v]].
// Never rewrite native pts into profile points.
func decodeSketchEntity(raw json.RawMessage) (json.RawMessage, mcp.DecodeReport) {
	var probe struct {
		Pts json.RawMessage `json:"pts"`
	}
	if json.Unmarshal(raw, &probe) == nil && len(probe.Pts) > 0 {
		return mcp.NormalizeArgs[EntityInput](raw, mcp.DecodeOptions{Aliases: mcpProfileAliases, IgnoreKeys: []string{"inferred"}})
	}
	return mcp.NormalizeAndCheckObject(raw, mcpProfileValidFields, mcp.DecodeOptions{Aliases: mcpProfileAliases, IgnoreKeys: []string{"construction"}, NormalizeNested: profileChildren})
}

var sketchChildren = nestedFields(attachField, nestedField{"entities", arrayDecoder(decodeSketchEntity)})

func enrichDecodeError(tool, kind string, err error) error {
	if err == nil {
		return nil
	}
	hint := ""
	if s, ok := lookupKindSchema(kind); ok {
		hint = "Example: " + s.Example
	} else if tool == "create_primitive" {
		hint = `Example: {"kind":"box","plane":"top","width":80,"height":50,"depth":10}`
	} else if tool == "sketch" {
		hint = `Example: {"action":"begin","plane":"top"}`
	}
	if hint == "" {
		return err
	}
	if rpcErr, ok := err.(*mcp.RPCError); ok {
		return mcp.NewRPCError(rpcErr.Code, rpcErr.Message+"\n"+hint)
	}
	return mcp.InvalidParamsError("%v\n%s", err, hint)
}

func decodePrimitiveArgs(raw json.RawMessage) (mcpPrimitiveArgs, mcp.DecodeReport, error) {
	flat := flattenMCPParams(raw)
	kind := strings.ToLower(extractKindFromRaw(flat))
	aliases := make(map[string]string, len(mcpPrimitiveAliases)+1)
	for k, v := range mcpPrimitiveAliases {
		aliases[k] = v
	}
	if kind == "tube" {
		aliases["thickness"] = "wall"
	} else {
		aliases["thickness"] = "depth"
	}
	args, rep, err := mcp.DecodeArgsWithReport[mcpPrimitiveArgs](flat, mcp.DecodeOptions{
		NormalizeNested: nestedFields(attachField),
		Aliases:         aliases,
		IgnoreKeys:      mcpEnvelopeIgnoreKeys,
	})
	if err != nil {
		return args, rep, enrichDecodeError("create_primitive", kind, err)
	}
	return args, rep, nil
}

func decodeFeatureArgs(raw json.RawMessage) (mcpFeatureArgs, mcp.DecodeReport, error) {
	flat := flattenMCPParams(raw)
	kind := extractKindFromRaw(flat)
	args, rep, err := mcp.DecodeArgsWithReport[mcpFeatureArgs](flat, mcp.DecodeOptions{
		NormalizeNested: featureChildren,
		Aliases:         mcpFeatureAliases,
		IgnoreKeys:      mcpEnvelopeIgnoreKeys,
	})
	if err != nil {
		return args, rep, enrichDecodeError("create_feature", kind, err)
	}
	// A null/blank datum may never turn the command into a blind extrusion.
	if args.TargetDatumID != "" || bytes.Contains(flat, []byte(`"targetDatumId"`)) {
		var extra map[string]json.RawMessage
		if json.Unmarshal(flat, &extra) == nil {
			if extra["targetDatumId"] != nil && strings.TrimSpace(args.TargetDatumID) == "" {
				return args, rep, fmt.Errorf("请指定有效的 targetDatumId")
			}
			if extra["targetFaces"] != nil || extra["targetVertex"] != nil {
				return args, rep, fmt.Errorf("targetDatumId 不能与其他拉伸终止选择混用")
			}
		}
	}
	return args, rep, nil
}

func decodeSketchArgs(raw json.RawMessage) (mcpSketchArgs, mcp.DecodeReport, error) {
	flat := flattenMCPParams(raw)
	args, rep, err := mcp.DecodeArgsWithReport[mcpSketchArgs](flat, mcp.DecodeOptions{
		NormalizeNested: sketchChildren,
		Aliases:         mcpSketchAliases,
		IgnoreKeys:      mcpEnvelopeIgnoreKeys,
	})
	if err != nil {
		return args, rep, enrichDecodeError("sketch", "sketch", err)
	}
	if strings.EqualFold(strings.TrimSpace(args.Action), "update_dimension") {
		var v struct {
			Value json.RawMessage `json:"value"`
		}
		if json.Unmarshal(flat, &v) != nil || (v.Value != nil) == args.editsLabel() || bytes.Equal(v.Value, []byte("null")) || args.RestoreLabel && args.LabelPos != nil ||
			(args.DimensionID == "") == (args.SourceDimension == "") || args.SourceDimension != "" && (len(args.SourceDimension) > 192 || args.SketchID == "") {
			msg := appendDecodeWarningsToError("update_dimension requires exactly one of value, labelPos [x,y] or restoreLabel:true and either dimensionId or sketchId + sourceDimension", rep.Warnings)
			return args, rep, mcp.InvalidParamsError("%s\nExample: %s", msg, sketchActionExample("update_dimension"))
		}
		if p := args.LabelPos; p != nil && (len(p) != 2 || p[0] == nil || p[1] == nil || !cad.ValidLabelPosition(cad.V2(*p[0], *p[1]))) {
			return args, rep, mcp.InvalidParamsError("labelPos must be two finite sketch coordinates [x,y] in mm within 10^7 mm of the origin")
		}
	} else if args.SourceDimension != "" || args.editsLabel() {
		return args, rep, mcp.InvalidParamsError("sourceDimension, labelPos and restoreLabel require action=update_dimension")
	}
	if len(args.Contacts) > 0 && !strings.EqualFold(strings.TrimSpace(args.Action), "move") {
		return args, rep, mcp.InvalidParamsError("contacts require action=move")
	}
	if args.Selection != "" && !strings.EqualFold(strings.TrimSpace(args.Action), "convert") {
		return args, rep, mcp.InvalidParamsError("selection requires sketch action=convert")
	}
	if args.Preview && !strings.EqualFold(strings.TrimSpace(args.Action), "move") && !strings.EqualFold(strings.TrimSpace(args.Action), "repair_profile") {
		return args, rep, mcp.InvalidParamsError("sketch preview:true requires action=move or repair_profile. For atomic modeling trials use build_part with dryRun:true.")
	}
	return args, rep, nil
}

// --- On-demand Schema & Just-in-Time Minimal Example Registry ---

type mcpKindSchema struct {
	Tool     string         `json:"tool"`
	Kind     string         `json:"kind"`
	Summary  string         `json:"summary"`
	Required []string       `json:"required"`
	Optional map[string]any `json:"optional,omitempty"`
	Notes    string         `json:"notes,omitempty"`
	Example  string         `json:"example"`
}

var mcpSchemaRegistry = map[string]mcpKindSchema{
	"set_kernel": {
		Tool: "workspace", Kind: "set_kernel", Summary: "Require a checked OCCT solid or sheet for part edits.",
		Required: []string{"action=set_kernel", "requireExact:boolean"},
		Optional: map[string]any{"docId": "current part ID", "ifRevision": "positive revision"},
		Notes:    "Read inspect(what=rebuild) for the last committed rebuild, exact steps, reusedSteps, firstEvaluated feature, retried flag and issues. False restores automatic mode. New primitives, features and batches also accept requireExact:true. A retained display cannot be exported.",
		Example:  `{"action":"set_kernel","requireExact":true}`,
	},
	"reference_axis": {
		Tool: "ref_geom", Kind: "reference_axis", Summary: "Create an axis or replace its definition without changing the ID.",
		Required: []string{"action=add_axis|edit_axis", "id for edit_axis, omit for add_axis"},
		Optional: map[string]any{
			"kind":          "pointPair, vertexPair, pointNormal, twoPlane, edge, twoPoint or dir",
			"vertexIds":     "vertexPair uses two ordered startVertexId/endVertexId values from inspect edges. Creates two hidden editable points plus their pointPair axis in one undo step. Optional flip keeps the origin.",
			"pointIds":      "pointPair uses two ordered point IDs. pointNormal uses one point and plane1. Use flip to reverse either axis",
			"plane1|plane2": "twoPlane intersects these planes, swap for the opposite direction",
			"edgeTopoId":    "named line, arc or circle", "a|b": "twoPoint uses fixed [x,y,z] coordinates in mm", "origin|dir": "fixed placement for dir",
			"docId|ifRevision": "active part guards",
		},
		Example: `{"action":"add_axis","kind":"pointPair","params":{"pointIds":["$pt1","$pt2"]}}`,
		Notes:   "Read inspect references for source IDs. Use $ra or $raN with circularPattern, angle planes and frames. Use pointPair to reuse existing points. Replacing with vertexPair creates two new points and leaves existing ones intact. No closest-point fallback.",
	},
	"reference_plane": {
		Tool: "ref_geom", Kind: "reference_plane", Summary: "Create a plane or replace its definition, preserving dependent sketches and features.",
		Required: []string{"action=add_plane|edit_plane", "id for edit_plane, omit for add_plane"},
		Optional: map[string]any{
			"kind": "offset (default), threePoint, angle, midplane or normal", "base": "standard plane or reference plane ID", "faceTopoId": "alternative planar support",
			"pointIds": "one point for a parallel plane through that point, three for threePoint. Accepts IDs, $pt1 or earlier $opN in build_part",
			"offset":   "signed mm from base or through-point plane", "flip": "reverse offset or normal", "count": "1..10 on add_plane for equal intervals, returns the last ID",
			"angle": "degrees", "edgeTopoId": "linear edge or circular axis for angle, instead of secondId", "secondId": "axis for angle, second plane for midplane", "points": "fixed triples instead of pointIds", "docId": "string", "ifRevision": "int",
		},
		Example: `{"action":"add_plane","kind":"offset","base":"Front","pointIds":["$pt"],"offset":2}`,
		Notes:   "Read inspect references for IDs. For manage_feature rename or set_visible use kind=plane|axis|point|frame and featureId=id or $rpN|$raN|$ptN|$csN. edit_plane takes a complete replacement. Failed rebuilds leave existing dependents intact.",
	},
	"edge_point": {
		Tool: "ref_geom", Kind: "edge_point", Summary: "Constrain a datum point to an edge or a named endpoint.",
		Required: []string{"action=point", "kind=edge or center with edgeTopoId, or kind=vertex with datum.refs:[vertexId]"},
		Optional: map[string]any{"datum.fraction": "0..1 by length on a line, arc or ellipseArc, default 0.5", "datum.distance": "fixed mm along the trim, strictly between zero and edge length, omit fraction", "datum.fromEnd": "true to measure from the opposite named end", "id": "point to update"},
		Notes:    "Use startVertexId or endVertexId from inspect edges for a single vertex. Two named corners keep the same length origin through rotation. Legacy line midpoints may omit startVertexId. An arc requires both. Use kind=center for circle, arc, ellipse or ellipseArc. Fractions 0 and 1 refer to endpoints. A distance locks the measured vertex as startVertexId and fails if the edge becomes too short. A verified signed joint with two named ends accepts line or ellipseArc positions. Unresolved polylines allow named endpoints only. Inspect references for vertexId or startVertexId and use repair to change an anchor.",
		Example:  `{"action":"point","kind":"edge","edgeTopoId":"<edge from inspect>","datum":{"fraction":0.25}}`,
	},
	"history": {
		Tool: "inspect", Kind: "history", Summary: "Follow face, edge and supported corner names across successful feature boundaries.",
		Required: []string{"what=references", "kind=history"},
		Optional: map[string]any{"id": "face or edge topoId, startVertexId or endVertexId from inspect edges", "featureId": "filter events by modifying feature", "start|limit": "page events, max 64"},
		Notes:    "Events describe supporting faces. A split remains ambiguous even if only one child survives. Merged candidates from consecutive builds also need explicit repair. Use inspect what=select kind=face params.parentTopoId. historyLimited or retained suppresses resolution.",
		Example:  `{"what":"references","kind":"history","id":"f4:cap_top"}`,
	},
	"isolate": {
		Tool: "manage_feature", Kind: "isolate", Summary: "Temporarily focus on visible solid bodies or top-level assembly components.",
		Required: []string{"action=isolate", "params:{docId,ifRevision,mode}"},
		Optional: map[string]any{"params.ids": "Visible body or root component IDs. Omit to keep the current selection when switching modes."},
		Notes:    "Modes hidden, transparent, wire (assembly only), exit. No document, export or undo changes. Read active document isolation for up to 32 IDs. Use the latest revision and omit ids on exit.",
		Example:  `{"action":"isolate","params":{"docId":"p1","ifRevision":5,"mode":"hidden","ids":["body2"]}}`,
	},
	"repair": {
		Tool: "manage_feature", Kind: "repair", Summary: "Preview or commit simultaneous topology replacements on one owner.",
		Required: []string{"action=repair", "featureId", "params:{docId,revision,replacements}"},
		Optional: map[string]any{"params.preview": "boolean"},
		Notes:    "List inspect(what=references,kind=repair) bindings. Add id=owner and source=from for targets. Choose a vertex on the reference point's source edge in a separate repair. A lineage hint never authorizes automatic selection. Use live IDs and revision. For build_part use the outer docId, ifRevision and dryRun, and only replacements inside params.",
		Example:  `{"action":"repair","featureId":"sk2","params":{"docId":"p1","revision":5,"replacements":{"old":"new"},"preview":true}}`,
	},
	"workspace": {
		Tool: "workspace", Kind: "workspace", Summary: "Open, switch and save native tabs. On home use recent, new, open or recover. Recent lists up to ten files and recovery copies. thumbnail uses a tab docId and ifRevision from status for a small preview without switching. available=false keeps the file icon. references lists saved assembly occurrences and drawing views with source files and configuration. Check status, original, folder, count, more and truncated. Imported references are descriptive, not live links.",
		Required: []string{"action"}, Optional: map[string]any{"docKind": "part|assembly|drawing", "path": "absolute .osd, .osa or .osdrw path. Experimental .sldprt, .sldasm or .slddrw saves also return editablePath", "docId": "target for switch, active tab guard on save", "ifRevision": "current revision on save", "params.reportOnly": "references totals, without rows or paging. archiveBytes counts shared embedded geometry once, referencedBytes once per listed use.", "params.offset": "references, zero based", "params.limit": "references, 1..64 rows", "params.relativeSources": "save .osa and .osdrw with ./filename links to sibling .osd and .osa files. Other directories stay absolute"},
		Notes:   "Save increments revision. Read docId and revision from the response before the next guarded operation. For a movable folder save parts first, then assembly and drawing with relativeSources:true. For formulas see configure and design_intent.",
		Example: `{"action":"save","path":"/path/to/shaft.osd","docId":"p1","ifRevision":5}`,
	},
	"design": {
		Tool: "inspect", Kind: "design", Summary: "Read the active part's configuration, variables, parameter keys, evaluated values and intent.",
		Required: []string{"what=design"}, Optional: map[string]any{"id": "filter parameters by node ID, $last, $ptN or $rpN", "featureId|sketchId": "filter by a feature or sketch", "kind=preview": "send params.change as a configure object, with string expressions. Read volume and deltaVolume in mm3, bodyCount and evaluated dimensions. No commit. Use requireExact for OCCT on all imported rows.", "docId|ifRevision": "active part guards", "start|limit": "page parameters and variables in parallel, limit 50 by default and 128 at most. Use nextStart with docId and ifRevision"}, Notes: "Only edit keys returned in parameters. Simple profiles can expose width/height, radius/diameter or outerDiameter/innerDiameter. A lens or crescent can expose radiusA, radiusB and centerDistance. The first centre and the line direction stay fixed. Hole sites can expose pitch or boltCircleDiameter. For a circular pattern of one hole use the pattern's count and boltCircleDiameter. Fixed points expose x/y/z. Interior edge points expose distance in mm or fraction strictly between 0 and 1. Linked planes expose signed offset or angle. Use endOffset for offsetFromSurface (positive stops short), draft/draft2 where present. Changing an equation-driven value requires configure. For a trial after a linear extrusion: {\"what\":\"design\",\"kind\":\"preview\",\"params\":{\"change\":{\"action\":\"set\",\"parameters\":{\"$last.depth\":\"10mm\"}}}}", Example: `{"what":"design"}`,
	},
	"configure": {
		Tool: "workspace", Kind: "configure", Summary: "Change a design table or activate a configuration.", Required: []string{"action=configure", "params.action=set|create|activate|rename|delete|import_csv"},
		Optional: map[string]any{"docId|ifRevision": "active part guards", "requireExact": "require OCCT for this change and every imported CSV row", "params.id|name": "configuration ID or name", "params.variables": "name -> expression string", "params.parameters": "key from inspect design -> expression string", "params.suppressed": "feature ID -> bool", "path": "CSV file for import_csv"},
		Notes:    "Send only changed cells. For a disk pair send all edits in the same call to keep two crossings. A circle accepts either radius or diameter in one edit. The other value tracks the driving expression. In build_part, use $opN.parameter for a previous operation, e.g. $op1.z, $pt1.distance, $rp.offset, $last.endOffset. Outside a batch use persistent IDs, $last, $ptN or $rpN. Preview with inspect what=design kind=preview params.change. Pass its docId and revision as docId and ifRevision when committing.", Example: `{"action":"configure","params":{"action":"set","variables":{"D":"26mm"},"parameters":{"f7.diameter":"D"}}}`,
	},
	"assembly": {
		Tool: "assembly", Kind: "assembly", Summary: "Insert, mate, pattern, inspect or generate_bom. For imported SLDASM use open_part with docId, revision and componentId (full leaves[].id from inspect for nested parts). Edits update that occurrence. infer_features creates a copy. params.inferredOnly=true retains existing and new inferred parts, including edits. Verify inferred dimensions.", Required: []string{"action"},
		Optional: map[string]any{"docId|revision": "active assembly from inspect", "properties": "docId, revision, componentId, params.excludeFromBom (boolean). Direct parts and subassemblies. Visibility and physical mass stay unchanged.", "insert": "sourceDocId or sourcePath, pos or position [x,y,z]", "mate": "mateKind, refA and refB {componentId,refKind,topoId}", "pattern": "params.pattern {kind:circular,sourceIds,count1,axisOrigin,axisDir,angleDeg,equalSpacing} or {kind:pattern_driven,hostCompId,hostFeatureId,sourceIds}", "params.requireExact": "mass, generate_bom, interference, clearance"},
		Notes:    "Nested axisOrigin, axisDir, dir1 and dir2 accept [x,y,z] or {x,y,z}. count1 includes the seed. For a belt use params.transmission {diameterA,diameterB} in mm and flip for crossing. Chain uses {teethA,teethB,pitch}. Cam uses {lift,camLaw,phaseDeg,lobes,riseDeg,dwellDeg,returnDeg}. Trial with cam_curve. Drive with drive_mate, driver A and value in degrees. Use inspect measure with two cylindrical faceTopoId and componentId refs and requireExact:true for radial clearance.",
		Example:  `{"action":"pattern","docId":"a1","revision":5,"params":{"pattern":{"kind":"circular","sourceIds":["c9"],"count1":6,"axisOrigin":[0,0,0],"axisDir":[0,1,0],"angleDeg":360,"equalSpacing":true}}}`,
	},
	"drawing": {
		Tool: "drawing", Kind: "drawing", Summary: "Create views, inspect dimension picks, annotate, check and export.", Required: []string{"action"},
		Optional: map[string]any{"create_from_doc": "sourceDocId, paperSize, orientation, includeIso, projectionMethod, scale", "docId|revision": "active drawing guards", "inspect": "viewId returns circlePicks, rimPicks and boltCirclePicks when available. includeAnnotations:true lists note and balloon bounds. start from 0, limit 1..64", "add_dimension": "dimension {kind,viewId,componentId?,p1,p2,textPos} or {kind:diameter|radius,center,modelDiameter|modelRadius,textPos}", "dimension.boltCircleFeatureId": "linear, componentId and featureId from boltCirclePicks.patterns. Omit p1,p2. Tracks the opposite hole of an even full pattern after count edits", "update_note": "id,docId,revision and note {text?,pos?} from inspect includeAnnotations:true", "requireLinkedDimensions": "reject local linear picks", "auto_balloon|add_bom": "requireExact:true integrates and stores product volumes", "validate_drawing": "requireLinkedDimensions, requireBom, requireInsideFrame, requireExact, expectedDimensions"},
		Notes:    "Paper mm from bottom left, [x,y] or {x,y}. Use modelDiameter:26 or modelRadius:13 at any scale. Legacy radius is paper mm (6.5 at 1:2). Local radius needs allowLocalRadius:true. Inspect by dimensionId for labelBounds. Confirm componentIds and status. For add_view use viewKind:section, parentViewId, pos and sectionLine:{start,end,label,flipDir}. Verify hatchLineCount. For static sheets inspect background, then update_sheet with params.backgroundMode=vector or preview.",
		Example:  `{"action":"add_dimension","docId":"d1","revision":5,"viewId":"dv3","params":{"dimension":{"kind":"diameter","center":[117.4,214.9635],"modelDiameter":26,"componentId":"c6","textPos":[62,190]}}}`,
	},
	"render": {
		Tool: "export", Kind: "render", Summary: "Ray trace the visible part or assembly to a PNG or JPEG file.", Required: []string{"format=render", "path"},
		Optional: map[string]any{"params.render": "width, height (64..8192, <=34MP), samples (1/4/9/16/36/64), quality, only (body or component ID), view (iso/front/back/top/bottom/left/right), projection (auto/orthographic/perspective), fov, zoom, roll, aperture, focus, stereo, environment (studio/daylight/sunset/night/panorama), panorama (HDR/JPG/PNG path), brightness, rotation, background (gradient/solid/transparent/environment/backplate), color, backplate (path), ground, reflection, shadows, occlusion, key, fill, rim, lightColor, azimuth, elevation, softness, exposure, saturation, vignette, filter (natural/warm/cool/mono/film)"},
		Notes:    "params.render.appearances maps body/component IDs to material IDs (empty key for all). Only affects the image. Use PNG for transparency. Guard with params.docId and params.ifRevision.",
		Example:  `{"format":"render","path":"/path/to/part.png","params":{"render":{"width":1280,"height":720,"samples":4,"environment":"daylight"}}}`,
	},
	"export": {
		Tool: "export", Kind: "export", Summary: "Export the active document and check the returned path, size and exact readback when available.", Required: []string{"format", "path"},
		Optional: map[string]any{"params.docId|ifRevision": "active tab guards", "frameId": "part output frame", "params.bodyIndex|bodyIndices": "zero-based part body selection for exact export", "params.skipReadback": "step-exact or iges only. Default false. true skips mass and readback, returns readbackVerified:false and no model/readback metrics"},
		Notes:    "Use brep for native OCCT parts, mjcf/sdf/usda for assembly simulation and step-exact for part or assembly STEP, iges for a part, pdf or pdf-all for drawings. PDF/SVG embed GB text. DXF uses OpenSolidDrawingGB.ttf. Cancelling an exact export before publication preserves the destination. The experimental openSolid-offline writer requires matching extensions. sldprt stores final solid and/or sheet bodies (check exact.model.surfaceFaces and surfaceArea), sldasm embeds fixed components including separate sheets alongside solids, slddrw stores independent sheets with sketch geometry, notes and images. readbackVerified checks openSolid only. No SOLIDWORKS installation is used. workspace save with these extensions also writes an editable companion. Validate drawings before export. An existing path can be replaced.", Example: `{"format":"step-exact","path":"/path/to/hub.step","params":{"docId":"p1","ifRevision":6}}`,
	},
	"design_intent": {
		Tool: "workspace", Kind: "design_intent", Summary: "Persist the engineering brief, assumptions, unresolved questions, parameter formulas and acceptance checks with the part.",
		Required: []string{"action=design_intent", "params.action=get|set|clear"},
		Optional: map[string]any{"goal": "non-empty brief", "requirements|assumptions|openQuestions": "string arrays (max 64)", "acceptance": "array of {name,kind,expected,tolerance?,featureId?}", "variables": "name -> formula string", "parameters": "feature.parameter -> formula string", "docId": "active part guard", "ifRevision": "revision guard"},
		Notes:    "set retains omitted intent fields and applies formula edits atomically. clear removes intent only. Checks support size|boundsMin|boundsMax [x,y,z] mm, volume mm3, bodyCount, watertight bool, holeCount, holeDiameter, holeThrough bool, holePitch and boltCircleDiameter. Use featureId for hole metrics and optionally for holeCount. Use inspect design for parameter keys. build_part type=design_intent accepts $opN in keys and check featureId.",
		Example:  `{"action":"design_intent","params":{"action":"set","goal":"Mounting plate with two locating pins","assumptions":["Steel, no surface treatment"],"openQuestions":["Tolerance class?"],"variables":{"t":"8mm","pitch":"50mm"},"parameters":{"f1.depth":"t","f2.pitch":"pitch"},"acceptance":[{"name":"plate length","kind":"size","expected":[80,8,50],"tolerance":0.001}]}}`,
	},
	"validate_part": {
		Tool: "inspect", Kind: "validate_part", Summary: "Composite geometry and acceptance validation of the active part.",
		Required: []string{"what=validate_part"},
		Optional: map[string]any{"checks": "omit to use design_intent.acceptance, [] to skip", "requireExact": "OCCT volume and requested bounds checks", "density": "kg/m3 for exact mass", "docId": "active part guard", "ifRevision": "revision guard"},
		Notes:    "Read ok, issues and checks[].basis. With requireExact:true size and bounds checks use six OCCT extrema. Hole counts default to active Hole Wizard sites. For a full pattern of one hole (3+ sites), target the pattern featureId to include copies. Hole checks use feature definitions. Verify final cut faces independently with measure.",
		Example:  `{"what":"validate_part","params":{"requireExact":true,"checks":[{"name":"overall size","kind":"size","expected":[80,8,50],"tolerance":0.001},{"name":"two holes","kind":"holeCount","expected":2}]}}`,
	},
	"manufacturability": {
		Tool: "inspect", Kind: "manufacturability", Summary: "Explicit DFM rule checks for the active part, without pretending to certify production.",
		Required: []string{"what=manufacturability"},
		Optional: map[string]any{"minHoleDiameter": "mm", "maxBlindHoleDepthDiameterRatio": "depth / diameter", "requireThroughHoles": "bool", "requiredDraftAngleDeg": "degrees in (0,90]", "pullDirection": "[x,y,z], default +Y", "allowMultipleBodies": "false rejects multiple solids", "docId": "guard", "ifRevision": "guard"},
		Notes:    "Always checks watertight valid solid geometry. Hole rules inspect active Hole Wizard features, not array copies or arbitrary cuts. Draft is a tessellated face-normal analysis. Other factors are listed in notChecked. Unknown rule names are rejected. Read-only.",
		Example:  `{"what":"manufacturability","params":{"minHoleDiameter":3,"allowMultipleBodies":false,"requiredDraftAngleDeg":1,"pullDirection":[0,1,0]}}`,
	},
	"repair_references": {
		Tool: "manage_feature", Kind: "repair_references", Summary: "List failed persistent references and preview/commit explicit replacements.",
		Required: []string{"action=repair_references"},
		Optional: map[string]any{"owner|featureId": "historical node", "source": "failed from topoId to list compatible targets", "replacements": "map from failed topoId to chosen compatible target", "preview": "defaults true when replacements are supplied; false commits", "docId": "active part guard", "ifRevision|revision": "required with replacements", "limit": "max 64"},
		Notes:    "Without replacements returns failed bindings (or compatible targets when source is set). With replacements runs the existing historical prefix repair: preview by default, then repeat preview:false with the same docId/ifRevision to commit. Never guesses split or merged references. The older action=repair remains available.",
		Example:  `{"action":"repair_references","featureId":"sk2","params":{"docId":"p1","ifRevision":5,"replacements":{"old":"new"},"preview":true}}`,
	},
	"generate_bom": {
		Tool: "assembly", Kind: "generate_bom", Summary: "Compute the canonical material list from the active assembly.",
		Required: []string{"action=generate_bom"},
		Optional: map[string]any{"docId": "active assembly guard", "revision|ifRevision": "revision guard", "requireExact": "fail if OCCT cannot integrate each product", "start|limit": "zero-based row offset, 1..64 rows"},
		Notes:    "Excludes suppressed and excludeFromBom instances. Rows include item, partName, quantity, kgEach, totalKg, material, description and up to 32 componentIds. Totals include all pages. Check massBasis (occt or mesh). Use drawing auto_balloon or add_bom with requireExact:true for matching mass.",
		Example:  `{"action":"generate_bom","params":{"requireExact":true}}`,
	},
	"refresh_bom": {
		Tool: "drawing", Kind: "refresh_bom", Summary: "Recalculate exact masses for an existing assembly table without regenerating balloons.",
		Required: []string{"action=refresh_bom", "id", "docId", "revision"},
		Notes:    "Read id from drawing inspect bom[].id on the active sheet. Keeps placement, description overrides and existing balloons. Run validate_drawing after a model change.",
		Example:  `{"action":"refresh_bom","id":"bom6","docId":"d1","revision":7}`,
	},
	"validate_drawing": {
		Tool: "drawing", Kind: "validate_drawing", Summary: "Check drawing views, source links, dimensions, BOM freshness, balloons and layout.",
		Required: []string{"action=validate_drawing"},
		Optional: map[string]any{"docId": "active drawing guard", "revision|ifRevision": "revision guard", "requireBom": "missing/empty assembly BOM becomes an error", "requireLinkedDimensions": "local dimensions become errors", "expectedDimensions": "active sheet map of up to 64 dimension IDs to positive model values, e.g. {ddim20:96}. Requires linked values within 0.001 mm and no text override", "requireInsideFrame": "check views, note, balloon and rotated dimension label extents against the inner frame", "requireExact": "independently integrate and verify OCCT BOM masses"},
		Notes:    "Read-only. Reports ok, exportReady, per-sheet counts and structured issues/warnings. Dangling and out-of-sheet dimensions, invalid tolerances, missing sources, failed views, stale BOM rows versus current source assemblies, duplicate IDs and invalid balloons are errors. Local dimensions and a missing BOM are warnings unless required. Active sheet projections are evaluated; other sheets get structural, source, annotation and BOM checks.",
		Example:  `{"action":"validate_drawing","params":{"requireBom":true,"requireLinkedDimensions":true,"requireInsideFrame":true,"requireExact":true}}`,
	},
	"slddrw": {
		Tool: "workspace", Kind: "slddrw", Summary: "View cached SOLIDWORKS drawing sheets without loading models.",
		Required: []string{"action=open", "path"},
		Optional: map[string]any{"params.reportOnly": "true lists sheets, saved view references, preview source, pixelWidth, pixelHeight, vectorScope, vectorCount, textCount and staticItemCount", "params.offset": "report sheet from zero", "params.limit": "report sheets up to 64"},
		Notes:    "Static review only. No measurement, machining DXF or model links. The active page can use a higher-resolution matching bitmap. drawing inspect reports background.pixelWidth and pixelHeight when a preview is available. reviewLayout=true means the static layer already reserves the legend margin at this paper size. vectorSheets covers sheet and linework (omits raster). formatSheets covers frames and tables. For staticItemCount use drawing inspect params.includeAnnotations=true to read staticItems (printed numbers and names only). Use update_sheet with params.backgroundMode=preview or vector. Save .osdrw or export pdf, pdf-all or svg using the selected layer.",
		Example:  `{"action":"open","path":"/path/to/layout.SLDDRW","params":{"reportOnly":true}}`,
	},
	"sldasm": {
		Tool: "workspace", Kind: "sldasm", Summary: "Read saved SOLIDWORKS assembly occurrences offline or import fixed parts. reportOnly gives cachedInstances, cacheSource (displayLists or faceTessellations) and missingFileNames (distinct missing basenames).",
		Required: []string{"action=open", "path"},
		Optional: map[string]any{"params.configurationId": "source numeric ID as a string", "params.configuration": "configuration name", "params.searchRoots": "up to 8 absolute directories. For missing part names only, also check their immediate files for unique creation, revision, original name and configuration matches. renamedInstances counts these occurrences. source.resolvedFile is the actual basename", "params.reportOnly": "list saved world poses, reference status and indexed mateRecords without geometry", "params.useCachedMeshes": "recover missing references by occurrence. partitionInstances are matched solids, inferredInstances have OCCT-verified geometry (pairedTurnInstances have two separate coaxial revolutions with solidWorks.turnedBodies=2, fittedBearingInstances are static fused solids with solidWorks.bearingBalls, cylinderOverlays counts repeated cylindrical display faces removed), meshInstances block exact export. loadedInstances counts source references including machinedInstances. unverifiedCuts retain the source part. cachedDefinitions counts reused source translations", "params.skipInference": "with useCachedMeshes on import, keep display meshes without fitting new features. Still recover matched embedded solids", "params.allowPartial": "keep failed references suppressed", "params.recoverMates": "full import only, verify concentric, planar coincident, distance, parallel, perpendicular and centered width (layout 16000, four faces) mates", "params.offset": "report index from zero", "params.limit": "report size 1..64", "params.onlyIssues": "report unresolved references only", "params.onlyRenamed": "reportOnly with searchRoots. Page through matched renamed parts, exclusive with onlyIssues"},
		Notes:    "Default imports fixed poses without mates. flexiblePlacements counts parts positioned from complete, anchored flexible subassembly records. mixedInstances counts loaded parts with separate sheets. Assembly display uses solids. See importedSurfaceFaces via assembly inspect or open_part. SLDASM keeps separate sheets with their solids. Components without solids are not supported. Exact STEP assembly export still requires closed solids. indexedMateKinds counts source classes before verification. recoverMates checks top-level single-solid pairs in layouts 14000, 15000, 16000 and 19000. Layout 16000 may use current face labels to distinguish analytic supports. Layout 17000 accepts concentric only. Duplicate constraints are skipped. Placements stay fixed. No verified mates means failure. Compare recoveredMateCount with import.mateRecords and check import.recoveredMates (up to 12 source IDs). Verified assembly cuts retain final geometry only. Active exploded views with verified translations report explodedView and explodedComponents. Use assembly explode with explodeFactor 0 to collapse before sldasm export. The file preserves the displayed placement as fixed. No flexible motion or lock state recovery. Save to a new .osa path.",
		Example:  `{"action":"open","path":"/path/to/machine.SLDASM","params":{"reportOnly":true}}`,
	},
	"sldprt": {
		Tool: "workspace", Kind: "sldprt", Summary: "Open SOLIDWORKS solids and sheets offline. See imported.metrics.solids and surfaceFaces. importCacheHit reuses verified geometry for the same content and configuration. Sketch and feature recovery run independently on each open.",
		Required: []string{"action=open", "path"},
		Optional: map[string]any{"params.sketchMode": "auto (default), skip, require, rebuild", "params.reportOnly": "true lists configurations and saved partitions without opening", "params.configurationId": "saved numeric ID as a string, e.g. 0. Fails if missing"},
		Notes:    "reportOnly returns verified materialDensity (kg/m³). auto keeps the solid and detached sketches, skip omits sketches, require needs original sketches. rebuild requires verified contours and empty OCCT differences both ways. At most one twoDir or partialRevolve step can use direction trials (directionVerifiedSteps). thinRing checks axial depth and radial thinThickness against a circle. Defeatured parts may yield a turned profile with tangent spherical ends or a cross-hole (derivedFromGeometry=true). OLE 4700 supports planar lines and a final single-opening inward shell. Parameters may be inferred. On failure retry auto. Inspect sketches kind=dimensions for referenceCount, linkedCount and sourcePos. Use sketch action=update_dimension with sketchId and params={sourceDimension:D1,value:8}, labelPos:[x,y] in local mm or restoreLabel:true.",
		Example:  `{"action":"open","path":"/path/to/part.SLDPRT","params":{"sketchMode":"auto"}}`,
	},
	"diagnose": {
		Tool: "sketch", Kind: "diagnose", Summary: "Inspect sketch freedom and locate conflicting groups.",
		Required: []string{"action=diagnose"}, Optional: map[string]any{"sketchId": "active by default"},
		Notes:   "Read dof, mobility, partial and conflictGroups. Coordinates may be coupled. Check diagnosticsLimited and mobilityTruncated. Use sketch repair for constraint edits.",
		Example: `{"action":"diagnose","sketchId":"sk2"}`,
	},
	"build_part": {
		Tool: "build_part", Kind: "build_part", Summary: "Stage a part or trial against an isolated copy of the active part.",
		Required: []string{"ops:[{type,params},...]"},
		Optional: map[string]any{"newPart": "bool", "title": "part name, omit for *零件 on a new part. Save using workspace save with a named path", "requireExact": "bool, require an OCCT B-Rep before commit and for later edits", "strict": "bool, reject empty cuts, detached merges and new open or non-manifold mesh edges", "dryRun": "bool, do not commit", "inspect": "dryRun only: {what:views|section_view|holes|surfaces|exact|compare|validate_part,...}. Failed acceptance omits commitGuard", "ops.type": "primitive|feature|sketch|configure|design_intent|manage_feature|pmi|ref_geom", "docId": "string", "ifRevision": "integer", "rollbackOnError": "default true"},
		Notes:    "Use $op1, $op2 for prior operation IDs in attach.featureId, plane, surfaceIds, sourceFeature, sketchId, profileSketchIds or manage_feature.featureId. Count from 1 including skipped slots. Dry run returns predicted summary and geometry checks. inspect what=surfaces id=$opN can probe one result even after sewing. exact returns OCCT metrics in world coordinates, optional density. compare uses the original or params.referenceDocId. Replay all commitGuard fields at top level, including referenceGuard when present. Omit dryRun, inspect and preview IDs.",
		Example:  `{"dryRun":true,"newPart":true,"strict":true,"ops":[{"type":"primitive","params":{"kind":"box","width":40,"height":30,"depth":8}}],"inspect":{"what":"section_view","view":"front","mapWidth":0}}`,
	},
	"sketches": {
		Tool: "inspect", Kind: "sketches", Summary: "Read one sketch or look up specific geometry, points, dimensions or relations.",
		Required: []string{"what=sketches"},
		Optional: map[string]any{"sketchId": "defaults to active sketch with filters", "kind": "entities|segments|points|projections|dimensions|relations", "id": "entityId ($1 or $last allowed), or constraint ID for dimensions/relations", "limit": "1..24, default 8", "start": "0-based"},
		Notes:    "Omit filters to list sketches. Supply sketchId plus kind for a filtered list. id narrows dimensions/relations to those on this entity. Point rows give entityId, pointIndex and point for sketch move. Use projections to list only stored links. Use id for sketch rebind, vertexId for a point or startVertexId for a curve. Check supportError before using a saved link. Sketch coordinates in mm, angles in degrees unless marked Rad. Follow nextInspect to read more.",
		Example:  `{"what":"sketches","kind":"points","id":"$1"}`,
	},
	"select_chain": {
		Tool: "sketch", Kind: "select_chain", Summary: "Read a connected chain in either direction up to branches. No changes.",
		Required: []string{"params.entityId"},
		Optional: map[string]any{"sketchId": "defaults to active sketch", "params.start": "0-based", "params.limit": "1..256 (default 64)"},
		Notes:    "Includes construction segments. Returns ordered entityIds, closed, ends and branches in sketch mm. Repeat nextSketch until absent. A closed chain may use construction geometry. Run check_profile before extrusion.",
		Example:  `{"action":"select_chain","params":{"entityId":"$1"}}`,
	},
	"move": {
		Tool: "sketch", Kind: "move", Summary: "Move a sketch point, translate an entity or resize a circle. Return solved positions in mm.",
		Required: []string{"action=move", "entityId"},
		Optional: map[string]any{"point": "[x,y]", "pointIndex": "0-based, default 0", "contacts": "at point, [{kind:midpoint|coincident|pointOnLine|pointOnCircle|fixed,targetEntity,targetPoint}]. Use [{kind:coincident}] at the origin. For intersections supply two curves. For an aligned line endpoint use just [{kind:horizontal}] or [{kind:vertical}].", "delta": "[dx,dy]", "radius": ">0", "preview": "bool, dry run outside build_part", "docId": "string", "ifRevision": "int"},
		Notes:    "Choose exactly one of point, delta, radius. Use preview:true first. Commit with ifRevision from preview. Entity aliases $1 and $last accepted. Point moves return solvedPoint and targetErrorMm (distance to the requested point in mm, omitted if zero at 4 decimal places).",
		Example:  `{"action":"move","params":{"entityId":"$1","pointIndex":1,"point":[30,12],"preview":true}}`,
	},
	"views": {
		Tool: "inspect", Kind: "views",
		Summary:  "Text orthographic projections for solids. No camera or sheet required.",
		Required: []string{"what=views"},
		Optional: map[string]any{
			"view":   "omit for front/top/preferred side, or front|top|side|left|right|back|bottom",
			"normal": "[x,y,z] instead of view", "bodyIndex": "zero-based, omit for all",
			"params.at": "up to 16 v coordinates, one view", "params.probes": "up to 16 [u,v] locations, one view",
			"params.mapWidth": "0..64, default 20. Use 0 for numeric only", "limit": "1..24, default 8 per list",
		},
		Notes:   "All coordinates mm in the returned [u,v,depth] axes. +depth faces viewer. Top v=-Z. Projected rims may be hidden. Probe a rim center: [] means no material along the ray. Compare to model depth to verify a blind cut. Use section_view for interior contours. Extra fields may go in params.",
		Example: `{"what":"views","view":"top","params":{"at":[0,10],"probes":[[0,0],[10,0]],"mapWidth":0}}`,
	},
	"pick": {
		Tool: "inspect", Kind: "pick",
		Summary:  "Pick visible or hidden faces using orthographic UV coordinates in mm, independent of the live camera.",
		Required: []string{"what=pick", "params.probes: 1..16 [u,v] pairs"},
		Optional: map[string]any{"view": "front (default)|top|side|left|right|back|bottom", "normal": "custom [x,y,z] instead of view", "bodyIndex": "zero based, omit for all", "params.layers": "1..8 nearest crossings, default 1, layers × probes <= 32"},
		Notes:    "Use the same view as inspect what=views. Each probe reports materialDepth and hit. hit=null means no face. With layers>1, behind lists further faces by decreasing depth. If moreHits, increase layers or choose bodyIndex. At a shared edge or ambiguous boundary, move into the face. Copy primitiveParams from a planar part hit, add kind and sizes. Assembly hits name the component but cannot attach a part feature. Re-pick after edits.",
		Example:  `{"what":"pick","view":"top","params":{"probes":[[5,3],[0,0]],"layers":2}}`,
	},
	"loop": {
		Tool: "inspect", Kind: "loop", Summary: "Select exactly one closed boundary on a part face, including hidden edges.",
		Required: []string{"what=edges", "kind=loop", "id=edge topoId from inspect edges"},
		Optional: map[string]any{"params.faceTopoId": "one adjacent face, defaults to larger planar face", "start": "zero-based", "limit": "1..24"},
		Notes:    "otherLoop switches to the adjacent face. nextInspect continues the same boundary. In an open sketch pass convertParams to sketch to project the entire loop, even if this page is truncated. Re-query after a revision change.",
		Example:  `{"what":"edges","kind":"loop","id":"<edge topoId>","limit":8}`,
	},
	"tangent": {
		Tool: "inspect", Kind: "tangent", Summary: "Connected analytic tangent edges or faces, including hidden ones.",
		Required: []string{"what=edges|faces", "kind=tangent", "id=topoId from edges or faces"},
		Optional: map[string]any{"start": "zero-based", "limit": "1..24"},
		Notes:    "Edges follow straight lines and circular arcs. Faces follow planes and cylinders sharing a straight generator. A group may contain only the seed. Pass convertParams to sketch to project a tangent edge group into an active sketch.",
		Example:  `{"what":"faces","kind":"tangent","id":"<face topoId>"}`,
	},
	"holes": {
		Tool: "inspect", Kind: "holes", Summary: "Drill sites and final material along each axis. Also supported by build_part dryRun inspect.",
		Required: []string{"what=holes"},
		Optional: map[string]any{"featureId": "one Hole Wizard feature", "start": "zero-based", "limit": "1..24, default 8"},
		Notes:    "Active Hole Wizard sites only. site is 1-based within a feature, reviewIndices are zero-based in the whole query. Through: clear or material_ahead. Blind: compare firstMaterial with design.totalDepth including pointDepth. before_tip, past_tip, no_bottom or ambiguous warrant review. sourceWall=false means original wall topology is absent. nextInspect gives more pages, an axis ray and a section through the first issue or site. Use views for other holes.",
		Example:  `{"what":"holes","limit":4}`,
	},
	"ray": {
		Tool: "inspect", Kind: "ray", Summary: "World XYZ half-line. Find faces and material ahead of a point.",
		Required: []string{"what=ray", "origin [x,y,z] mm", "direction [dx,dy,dz] nonzero"},
		Optional: map[string]any{"kind": "visible or hidden for one display hit (kind, id, distance, pattern if generated) using only origin and direction", "layers": "1..8 (default 1)", "bodyIndex": "zero based", "limit": "intervals 1..24", "ifRevision": "integer", "docId": "string"},
		Notes:    "Tessellated distances along the normalized ray start at zero. hit=null means no forward crossing. Only planar part hits provide primitiveParams. For precision fits use inspect what=measure with two faceTopoId refs, componentId on assemblies and requireExact:true. Ray rejects requireExact.",
		Example:  `{"what":"ray","origin":[10,20,0],"direction":[0,-1,0],"params":{"layers":2}}`,
	},
	"section_view": {
		Tool: "inspect", Kind: "section_view",
		Summary:  "Planar cross section with holes, loop areas (mm²), perimeters and intervals.",
		Required: []string{"what=section_view"},
		Optional: map[string]any{
			"view": "front (default)|top|side|left|right|back|bottom", "normal": "custom [x,y,z] instead of view",
			"offset": "world distance along the viewing normal. Omit for mid-depth.",
			"origin": "point [x,y,z] on cut instead of offset", "params.at": "up to 16 v values", "params.mapWidth": "0..64", "bodyIndex": "zero-based", "limit": "1..24",
		},
		Notes:   "modelMin/Max are full projected model bounds. Rows describe section material. Probes always measure full body depth. Cut area sums per body and excludes holes. Touching outer planes have no area. Approximate tessellated measurements only.",
		Example: `{"what":"section_view","view":"front","offset":5,"params":{"at":[0,10]}}`,
	},
	// Primitives
	"box": {
		Tool:     "create_primitive",
		Kind:     "box",
		Summary:  "Rectangular solid (or rounded box via cornerRadius), plane-based or world-coordinate.",
		Required: []string{"kind", "width+height+depth (or worldCenter+size3, or min+max)"},
		Optional: map[string]any{
			"op": "boss|cut", "plane": "top (default)|front|right|left", "attach": "top|bottom|front|back|left|right or {face,featureId}",
			"offset": "number", "center": "[u,v]", "cornerRadius": "number", "midplane": "bool", "merge": "bool",
			"worldCenter": "[x,y,z]", "size3": "[dx,dy,dz]", "min": "[x1,y1,z1]", "max": "[x2,y2,z2]", "strict": "bool",
		},
		Notes:   "Plane mode: width=u, height=v, depth=normal. World mode: worldCenter+size3 or min+max avoids plane math.",
		Example: `{"kind":"box","plane":"top","width":100,"height":60,"depth":12,"cornerRadius":5}`,
	},
	"cylinder": {
		Tool:     "create_primitive",
		Kind:     "cylinder",
		Summary:  "Circular cylinder boss/cut via plane+radius+depth or 3D endpoints from..to.",
		Required: []string{"kind", "radius|diameter", "depth|height (or from+to)"},
		Optional: map[string]any{
			"op": "boss|cut", "plane": "top|front|right|left", "attach": "top|front|...", "offset": "number",
			"center": "[u,v]", "from": "[x1,y1,z1]", "to": "[x2,y2,z2]", "midplane": "bool", "merge": "bool", "strict": "bool",
		},
		Notes:   "Use attach:\"top\" to place on existing top face, or from/to in world coordinates.",
		Example: `{"kind":"cylinder","attach":"top","radius":15,"depth":20,"merge":true}`,
	},
	"tube": {
		Tool:     "create_primitive",
		Kind:     "tube",
		Summary:  "Hollow circular tube via outerRadius+(innerRadius|wall)+depth or from..to.",
		Required: []string{"kind", "outerRadius|outerDiameter", "innerRadius|innerDiameter|wall", "depth|height (or from+to)"},
		Optional: map[string]any{
			"op": "boss|cut", "plane": "top|front|right|left", "attach": "top|...", "offset": "number",
			"center": "[u,v]", "from": "[x1,y1,z1]", "to": "[x2,y2,z2]", "merge": "bool",
		},
		Example: `{"kind":"tube","plane":"top","outerRadius":20,"wall":4,"depth":30}`,
	},
	"cone": {
		Tool:     "create_primitive",
		Kind:     "cone",
		Summary:  "Pointed cone or frustum via radius1/radius2 + height (or from..to).",
		Required: []string{"kind", "radius1|radius", "height|depth (or from+to)"},
		Optional: map[string]any{
			"radius2": "number (0 for pointed)", "diameter1": "number", "diameter2": "number",
			"plane": "top|front|right|left", "attach": "top|...", "from": "[x1,y1,z1]", "to": "[x2,y2,z2]", "merge": "bool",
		},
		Example: `{"kind":"cone","plane":"top","radius1":20,"radius2":8,"height":25}`,
	},
	"torus": {
		Tool: "create_primitive", Kind: "torus", Summary: "Ring from a revolved circle. majorRadius > radius > 0.",
		Required: []string{"kind", "majorRadius", "radius|diameter (tube)"},
		Optional: map[string]any{"worldCenter": "[x,y,z], normal = axis (default +Y)", "plane|center": "plane with local 2D center instead of worldCenter", "op": "boss|cut", "merge": "false for an independent body"},
		Example:  `{"kind":"torus","worldCenter":[0,0,4],"normal":[0,0,1],"majorRadius":18,"radius":2}`,
	},
	"sphere": {
		Tool:     "create_primitive",
		Kind:     "sphere",
		Summary:  "Solid sphere via radius|diameter and optional worldCenter or plane+center.",
		Required: []string{"kind", "radius|diameter"},
		Optional: map[string]any{"op": "boss|cut", "worldCenter": "[x,y,z]", "plane": "top|front|right|left", "center": "[u,v]", "merge": "bool"},
		Example:  `{"kind":"sphere","worldCenter":[0,15,0],"radius":15}`,
	},
	"prism": {
		Tool:     "create_primitive",
		Kind:     "prism",
		Summary:  "Regular N-sided polygonal prism (hex/oct/etc.).",
		Required: []string{"kind", "radius|diameter", "depth|height (or from+to)"},
		Optional: map[string]any{"sides": "int (3..40, default 6)", "inscribed": "bool", "plane": "top|front|right|left", "attach": "top|...", "from": "[x1,y1,z1]", "to": "[x2,y2,z2]"},
		Example:  `{"kind":"prism","plane":"top","radius":15,"sides":6,"depth":10}`,
	},

	// Features
	"extrude": {
		Tool:     "create_feature",
		Kind:     "extrude",
		Summary:  "Extrude boss or cut from sketchId or inline profile.",
		Required: []string{"kind", "sketchId|profile|regions", "depth | through:true | endCondition"},
		Optional: map[string]any{"regions": "1–128 disjoint profiles, each with optional holes",
			"op": "boss|cut", "plane": "top|front|right|left", "attach": "top|front|...", "faceTopoId": "string",
			"contourPoints": "local [[x,y],...] inside straight/circular cells or an ellipse split by a line, stored as IDs. One non-thin sketch, omit contourIds and regions",
			"contourIds":    "region IDs from inspect sketches, or inner/outer (depth 1/0)", "profileSketchIds": "additional coplanar sketch IDs",
			"offset": "number", "midplane": "bool", "both": "bool", "depth2": "number", "through": "bool",
			"targetDatumId":    "Reference point (upToVertex), plane or frame XY (upToSurface). Works on the first boss. For signed normal clearance set endCondition=offsetFromSurface and depth. Accepts a references ID, standard plane, $pt1, $rp1, $cs1 or an earlier $op1 in build_part. Omit other limits.",
			"targetVertexId":   "Use startVertexId or endVertexId from inspect edges, including neutralSection edges on a split draft. Implies upToVertex (one direction). Inspect features for the resolved targetPoint and stopDepth.",
			"targetFaceTopoId": "upToSurface or offsetFromSurface end plane. Inclined planes also support a single tapered convex circular profile with optional circular holes. Omit thin walls and direction 2. Offset along plane normal. Alternatively use faceFilter",
			"endCondition":     "blind|midplane|twoDir|through|upToSurface|offsetFromSurface|upToVertex|upToNext. Exact upToNext requires a full planar stop with no interruption. Inspect features stopDepth to evaluate atOrigin + du*u + dv*v in mm along the extrusion axis at sketch (u,v)",
			"reverse":          "bool", "draft": "deg (-45,45)", "draft2": "independent second angle for both:true", "draftOutward": "bool", "thin": "bool", "thinThickness": "number", "thinType": "one|reverse|midplane|two. For circles one offsets outward, reverse inward. Line/arc corners use exact miters", "holes": "profile[]", "merge": "bool", "strict": "bool",
		},
		Notes:   "Profiles include rect, circle, lens, crescent, polygon, slot, ellipse, polyline, spline, chain. For untapered solids also conic, parabola, partial_ellipse, centerpoint_arc_slot. Use contourPoints for intersecting straight or circular supports. A circular segment, lens or strictly convex multi-arc chain (up to 32 walls) supports round bores and either independent drafts on two finite sides or a single draft ending on an inclined plane. Zero draft2 continues the first slope. Without picks holes must be inside the outer wire. attach auto-flips op=cut inward.",
		Example: `{"kind":"extrude","op":"cut","attach":"top","profile":{"kind":"slot","width":12,"length":36},"through":true}`,
	},
	"revolve": {
		Tool:     "create_feature",
		Kind:     "revolve",
		Summary:  "Revolve closed 2D profile around sketch axis (x|y) or centerline.",
		Required: []string{"kind", "sketchId|profile|regions"},
		Optional: map[string]any{"regions": "1–128 disjoint profiles, each with optional holes", "contourIds": "region IDs or inner/outer", "contourPoints": "local [[x,y],...] inside non-thin cells including an ellipse split by a single line, omit contourIds and regions", "profileSketchIds": "extra coplanar sketches for contourIds, axis in primary sketch", "op": "boss|cut", "plane": "front|right|left|top", "axis": "x|y", "angle": "deg (default 360)", "axisEntityId": "string", "merge": "bool"},
		Notes:    "Each selected region must lie on one side of the axis. A closing chord may lie along it. Supports conic, parabola, partial_ellipse or centerpoint_arc_slot without thin walls or draft.",
		Example:  `{"kind":"revolve","plane":"front","axis":"y","angle":360,"profile":{"kind":"polyline","points":[[5,0],[20,0],[20,10],[12,10],[12,25],[5,25]],"closed":true}}`,
	},
	"hole": {
		Tool:     "create_feature",
		Kind:     "hole",
		Summary:  "Standard or custom drilled/counterbore/countersink/tapped holes.",
		Required: []string{"kind", "diameter (or standard+size)"},
		Optional: map[string]any{
			"plane": "top|front|right|left", "attach": "top|front|...", "faceTopoId": "string", "offset": "number",
			"points": "[[u,v],...]", "boltCircle": "{center,diameter,count,startAngleDeg}", "rectGrid": "{center,dx,dy,nx,ny}",
			"standard": "ISO|ANSI", "size": "M6|M8|...", "holeType": "hole|counterbore|countersink|tap",
			"depth": "number", "through": "bool", "counterbore": "dia", "counterboreDepth": "depth", "countersink": "dia", "strict": "bool",
		},
		Notes:   "Use boltCircle or rectGrid instead of manually computing trig/grid coordinates.",
		Example: `{"kind":"hole","attach":"top","standard":"ISO","size":"M6","holeType":"counterbore","boltCircle":{"diameter":60,"count":6},"through":true}`,
	},
	"surfaceTrim": {
		Tool: "create_feature", Kind: "surfaceTrim", Summary: "Trim a sheet with a standard or custom datum plane.",
		Required: []string{"kind", "sourceFeature", "plane"}, Optional: map[string]any{"offset": "distance along the plane normal in mm"},
		Example: `{"kind":"surfaceTrim","sourceFeature":"$last","plane":"Front","offset":9}`,
	},
	"surfaceExtend": {
		Tool: "create_feature", Kind: "surfaceExtend", Summary: "Continue the boundary of a single NURBS patch or lengthen an extruded sheet.",
		Required: []string{"sourceFeature", "distance"}, Optional: map[string]any{"extendSide": "u0|u1|v0|v1 (default v1). Extrusion accepts v0 and v1", "distance": "positive added length along the middle isocurve in mm"},
		Notes:   "Extend the basis before offsetting it. For trimmed sheets use surfaceUntrim first.",
		Example: `{"kind":"surfaceExtend","sourceFeature":"$last","extendSide":"v1","distance":10}`,
	},
	"surfaceOffset": {
		Tool: "create_feature", Kind: "surfaceOffset", Summary: "Offset a single regular C2 NURBS sheet along its normals, a filled plane along its sketch normal or an extruded sheet to the right of the section.",
		Required: []string{"sourceFeature", "distance"}, Optional: map[string]any{"distance": "signed mm, magnitude at least 0.001", "requireExact": "check the OCCT result"},
		Example: `{"kind":"surfaceOffset","sourceFeature":"$last","distance":-2}`,
	},
	"surfaceUntrim": {
		Tool: "create_feature", Kind: "surfaceUntrim", Summary: "Restore the analytic sheet before one or more consecutive plane trims. Preserves the original history.",
		Required: []string{"sourceFeature"}, Optional: map[string]any{"count": "1..64 latest trims or 0 for all consecutive trims (default)"},
		Example: `{"kind":"surfaceUntrim","sourceFeature":"$last","count":1}`,
	},
	"surfaceNurbs": {
		Tool: "create_feature", Kind: "surfaceNurbs", Summary: "Create an open NURBS sheet from a world-space control net with no sketch.",
		Required: []string{"kind", "params.net:{degreeU,degreeV,points} or {trimChains:[A,B]}"},
		Optional: map[string]any{"net.trimChains": "Two ordered {edges:[{edgeTopoId,faceTopoId,reverse?}],continuity:G0|G1|G2,gain?,flip?}. Nonempty chains, batched sampling and adaptive block fitting. Keep branch suffixes and choose supportFaces from inspect edges. OCCT required. Inspect patchCount, seams, internalSeams (smooth joins), trimCorners (excluded creases), meshCheck (preview validation).", "net.knotsU,net.knotsV": "expanded clamped [0..1], length count+degree+1 per axis, default open uniform", "requireExact": "verify with OCCT before commit"},
		Notes:    "V rows of U columns, points [x,y,z] in mm with optional fourth weight 1e-6..1e6. Degrees 1..8, 2..64 poles per axis, at most 1024. Regular open patches only. Probe with inspect what=surfaces params.uv or params.pole. Edit via manage_feature update params.pole={u:1,v:0,point:[8,8,1]} (omitted weight retained) or params.net. Refine without changing the shape using params.insertKnot={axis:U,knot:0.5}.",
		Example:  `{"kind":"surfaceNurbs","params":{"net":{"degreeU":2,"degreeV":1,"points":[[[8,0,0],[8,8,0,0.7071067811865476],[0,8,0]],[[8,0,12],[8,8,12,0.7071067811865476],[0,8,12]]]}}}`,
	},
	"measure": {
		Tool: "inspect", Kind: "measure", Summary: "Measure 1 entity or minimum distance between 2 references. mm, mm², mm³.",
		Required: []string{"what=measure", "refs (1..2)"},
		Optional: map[string]any{"params.requireExact": "true = OCCT trimmed geometry, 1 face (area, perimeter), edge (length) or body (area, volume), 2 refs for closest points. No infinite axes or planes.", "refs[]": "faceTopoId, edgeTopoId, bodyIndex (zero based), point:[x,y,z], {a,b} segment or kind:refPoint or vertex with id. For vertex use startVertexId or endVertexId from inspect edges, without coordinates. Set componentId for assembled topology.", "refs[].mode": "geometry (default), trimmed (OCCT, both refs), axis (line, circle, arc, ellipse/ellipseArc section normal, cylinder, cone or torus), center (circle, arc, ellipse/ellipseArc, sphere or torus), apex (cone)", "frameId": "part reporting frame"},
		Notes:    "Single face: areaBasis occt = B-Rep integration, mesh = triangle sum. Radius of a torus is tube radius, majorRadius is ring radius. Signed cone halfAngleDeg uses r(z)=radius-z*tan(halfAngle). Plane and axis references are infinite unless trimmed. A single axis returns center and unit direction. Analytic ellipse sections keep finite trims against points, segments, planes or axes. For two curves use requireExact. A common edge must be unique between two mapped faces. bodyIndex implies trimmed.",
		Example:  `{"what":"measure","params":{"requireExact":true},"refs":[{"faceTopoId":"<trimmed face>"},{"point":[0,0,0]}]}`,
	},
	"select": {
		Tool: "inspect", Kind: "select", Summary: "Filter current solid topology without changing selection. All filters must pass.",
		Required: []string{"what=select", "kind=face|edge"},
		Optional: map[string]any{
			"params.geometry":                 "face: plane|cylinder|cone|sphere|torus|general, edge: line|circle|arc|circular|ellipse|ellipseArc|polyline",
			"params.mode":                     "all (default) or one. one refuses ambiguity, no match or unstable references.",
			"params.parentTopoId|splitBy":     "faces only, direct parent or splitting feature from inspect references kind=history",
			"params.adjacentTo":               "1..16 face topoIds, up to 2 for edges. Require every neighbor.",
			"params.majorRadius|coneAngleDeg": "torus major radius or full included cone angle in degrees. Number or range",
			"params.radius|length|area":       "nonnegative number or {min,max} with optional lower or upper bound",
			"params.axis|normal|furthest":     "[x,y,z]. Axis ignores sign, normal is outward on planes. furthest keeps ties.",
			"params.center|axisPoint":         "[x,y,z] representative center or any point on the analytic axis or line",
			"params.tolerance|angleTolerance": "absolute measure tolerance 1e-6, directions 0.5 deg (0..45)",
			"params.convex|cylinderRoot":      "edge flags", "bodyIndex|featureId": "scope, body is zero based", "params.start|limit": "zero-based offset, page size 1..24",
		},
		Notes:   "Preview topology in mm. Areas, extents and curve recognition can be approximate. Check problem before reusing topoId and pass docId/ifRevision on mutation. Use nextInspect to continue.",
		Example: `{"what":"select","kind":"face","params":{"geometry":"cylinder","axis":[0,0,1],"radius":3,"axisPoint":[10,0,0],"mode":"one"}}`,
	},
	"compare": {
		Tool: "inspect", Kind: "compare", Summary: "Compare the active solid to a second open part in world coordinates.",
		Required: []string{"what=compare", "params.referenceDocId or params.undoSteps"},
		Optional: map[string]any{"params.referenceRevision": "guard for the reference", "params.undoSteps": "1..100 compare the current committed part with the state before that many changes; cannot combine with referenceDocId", "docId": "active candidate", "ifRevision": "guard for candidate"},
		Notes:    "Use workspace status for IDs. Each part needs one closed exact solid with no free sheets. missing = reference minus candidate. extra = candidate minus reference. Volumes in mm³, centers and OCCT fuzzy tolerance in mm. match requires empty cuts and consistent mass, surface area and shell count. Different face splits can match. undoSteps compares revisions within one active part without modifying history.",
		Example:  `{"what":"compare","params":{"undoSteps":1}}`,
	},
	"surfaces": {
		Tool: "inspect", Kind: "surfaces", Summary: "Read sheet summaries, probe one patch, or inspect a blend source boundary.",
		Required: []string{"what=surfaces"},
		Optional: map[string]any{"id": "featureId, optional with one active sheet", "params.uv": "[u,v] within [0,1] on the chosen patch", "params.patch": "0-based, U fastest, default 0", "params.pole": "[u,v] 0-based NURBS control point indices instead of uv", "params.throughPoint": "[u,v] 0-based interpolation point indices instead of uv", "params.boundary": "{side:u0|u1|v0|v1,t:0..1,reverse?:bool,seam?:[0,1)} instead of uv. Closed sections only for nonzero seam. sourceT is the original parameter. Circular sources advance by the corresponding angle from the selected start. Returns point, traversal tangent, surface normal, outward co-normal and transverse normalCurvature (1/mm). See blendSides."},
		Notes:    "Use a ruled, natural or end-controlled solid loft id for its generating skin before capping and booleans. Use id for sampled bridge seams (gap mm, normal angle deg, transverse curvature jump 1/mm), even after sewing. Areas and boundary lengths are display estimates. Evaluation uses exact basis derivatives du,dv, normal du cross dv, signed mean curvature in 1/mm and Gaussian in 1/mm². At an internal knot use the right derivative. internalSeams checks internal meridians on all-circle bridges. For a NURBS thicken id, uv returns the source evaluation and both wallPoints, stage=beforeBoolean. Use what=exact to verify OCCT area.",
		Example:  `{"what":"surfaces","params":{"uv":[0.5,0.5]}}`,
	},
	"surfaceExtrude": {
		Tool: "create_feature", Kind: "surfaceExtrude", Summary: "Extrude one open or closed chain as a sheet without caps.",
		Required: []string{"kind", "profile or sketchId", "depth"},
		Optional: map[string]any{"plane": "sketch plane", "depth2": "extension on the opposite side", "midplane": "center total depth, omit depth2", "reverse": "reverse direction"},
		Notes:    "Supports lines, arcs, circles, full ellipses and cubic splines. Use separate sheets for holes. Add two planar surfaceFill caps and surfaceKnit op=boss for a closed tube. Use inspect what=surfaces id=<feature> params.uv and patch to evaluate an untrimmed sheet.",
		Example:  `{"kind":"surfaceExtrude","plane":"front","profile":{"kind":"ellipse","rx":8,"ry":6},"depth":10}`,
	},
	"surfaceLoft": {
		Tool: "create_feature", Kind: "surfaceLoft", Summary: "Interpolate 2..16 ordered open or closed sections, one chain per sketch.",
		Required: []string{"kind", "profiles or profileSketchIds"},
		Optional: map[string]any{"params.loftContinuity": "natural for C2 interpolation through sections. Omit for ruled, parallel loft."},
		Notes:    "Lines, arcs, circles, full ellipses and cubic splines. Natural lofts use projected spacing along the first section normal. For tilted profiles use origin and normal. No holes, guides or folding back. U follows the profile. V runs between stations. inspect surfaces id=<feature> with params.uv and zero-based patch (U fastest).",
		Example:  `{"kind":"surfaceLoft","params":{"loftContinuity":"natural"},"profiles":[{"plane":"front","profile":{"kind":"circle","radius":6}},{"plane":"front","offset":8,"profile":{"kind":"circle","radius":10}},{"plane":"front","offset":24,"profile":{"kind":"circle","radius":7}}]}`,
	},
	"surfaceBoundary": {
		Tool: "create_feature", Kind: "surfaceBoundary", Summary: "Coons patch, interpolated point grid or Gordon curve network.",
		Required: []string{"kind", "profiles, profileSketchIds or params.network.points"},
		Optional: map[string]any{"params.network.points": "[v][u][x,y,z] world mm, natural cubic interpolation, no sketches", "params.network.uCount": "first N U profiles, then V profiles, 2..8 per family"},
		Notes:    "Default: four open chains in perimeter order for Coons. A legacy rectangle with one minor circular side bulging outwards can export as one trimmed plane. inspect surfaces reports planarArcTrim and uses local rational spans for uv. For Gordon use network.uCount and ordered open curves split at every crossing (line, cubic spline or arc up to 90 degrees). First U and first V meet at a corner. For 2..8 by 2..8 point grids, edit one via manage_feature update params.throughPoint:{u,v,point:[x,y,z]}. Probe a cell with inspect what=surfaces params.patch=v*(countU-1)+u and local uv.",
		Example:  `{"kind":"surfaceBoundary","profiles":[{"profile":{"kind":"line","a":[0,0],"b":[20,0]}},{"profile":{"kind":"line","a":[20,0],"b":[20,10]}},{"profile":{"kind":"line","a":[20,10],"b":[0,10]}},{"profile":{"kind":"line","a":[0,10],"b":[0,0]}}]}`,
	},
	"surfaceFill": {
		Tool: "create_feature", Kind: "surfaceFill", Summary: "Planar face with up to 64 holes. Lines, arcs, circles, cubic splines and full ellipses.",
		Required: []string{"kind", "profile or sketchId"},
		Optional: map[string]any{"plane": "top|front|right|left", "offset": "mm", "profile.holes": "closed profiles strictly inside, no nested islands"},
		Example:  `{"kind":"surfaceFill","plane":"front","profile":{"kind":"circle","radius":20,"holes":[{"kind":"circle","radius":10}]}}`,
	},
	"surfaceBlend": {
		Tool: "create_feature", Kind: "surfaceBlend", Summary: "Two parallel profiles, or natural edges of NURBS/network/four-sided Coons sheets or open/closed end sections of extruded/lofted sheets.",
		Required: []string{"kind", "two profiles or profileSketchIds, OR surfaceIds plus params.blendEnds"},
		Optional: map[string]any{"continuity": "G0, G1 or G2 (default) on both parallel profiles instead of blendEnds", "params.blendEnds": "two {continuity:G0|G1|G2, gain?:0.1..4, side?:u0|u1|v0|v1, reverse?:bool, seam?:[0,1)}. No gain for G0."},
		Notes:    "Use side and optional reverse only with surfaceIds. u0 traverses V. Loft or extrude accepts v0 (first) or v1 (last). Pair two closed ends or two open edges. seam sets the start on a closed section before reversal (equal span widths). Complete circles use matched angular increments. Check inspect surfaces params.boundary first. G1 matches the tangent plane, G2 also matches curvature. Profiles use straight normal extensions. Sources remain active until sewn. inspect what=surfaces id=bridgeId reports sampled seam errors.",
		Example:  `{"kind":"surfaceBlend","continuity":"G2","profiles":[{"plane":"front","profile":{"kind":"circle","radius":10}},{"plane":"front","offset":25,"profile":{"kind":"circle","radius":5}}]}`,
	},
	"thicken": {
		Tool: "create_feature", Kind: "thicken", Summary: "Create a constant thickness solid from a sheet.",
		Required: []string{"kind", "params.sourceFeature", "thickness (mm)"},
		Optional: map[string]any{"reverse": "second side", "midplane": "split total thickness equally, excludes reverse", "merge": "fuse with existing bodies", "params.requireExact": "true for NURBS normal walls"},
		Notes:    "A planar fill accepts holes, offsets and planar trims leaving one region. Untrimmed C2 surfaceNurbs: use strict B-Rep, up to 64 knot cells. Positive offset follows dU cross dV. Reject possible folds and volume disagreement. inspect surfaces id=wall params.uv returns both wallPoints and normalWall (integrated volume before merge, minSampleScale is sampled). Analytic extrusions and coaxial ruled lofts keep their section convention.",
		Example:  `{"kind":"thicken","thickness":1,"midplane":true,"params":{"sourceFeature":"f2","requireExact":true}}`,
	},
	"surfaceKnit": {
		Tool: "create_feature", Kind: "surfaceKnit", Summary: "Sew 2..16 active sheets with matching boundaries. Default is one open sheet; op=boss explicitly requests one closed solid.",
		Required: []string{"kind", "surfaceIds:string[]"},
		Notes:    "Use inspect what=surfaces or $opN references. Use analytic fills, extrusions, ruled lofts, NURBS, blends or Coons patches with optional plane trims. For op=boss requireExact:true is mandatory. It can also use one level of exact, untrimmed open knit groups (16 analytic leaves total). The final body must be a single closed orientable manifold; no gap filling or merging other solids.",
		Example:  `{"kind":"surfaceKnit","surfaceIds":["$op1","$op2"]}`,
	},
	"fillet": {
		Tool:     "create_feature",
		Kind:     "fillet",
		Summary:  "Round solid edges by radius.",
		Required: []string{"kind", "radius + edges, variable + radii + edges, or full_round + 3 faces"},
		Optional: map[string]any{
			"edgeFilter":  "all|convex|concave|cylinderRoot|top|bottom|front|back|left|right|vertical",
			"edgeTopoIds": "string[]", "tangentProp": "bool", "bodyIndex": "int",
			"filletType": "constant|variable|full_round", "radiusStations": "2..16 positive radii, evenly spaced along straight edges",
			"radiusStart": "quadratic alternative, positive start radius", "radiusMid": "radius at halfway, defaults to the mean", "radiusEnd": "positive end radius", "faceTopoIds": "full_round: [side, middle, side] IDs or unique names like [left, top, right], omit radius",
		},
		Notes:   "Full rounds use three planes sharing aligned convex straight edges. Use cylinderRoot alone for constant-radius concave generators on an outer cylinder and parallel plate. Inspect edges for cylinderRoot:true to choose a subset with edgeTopoIds. Both contact strips must be continuous and fit on the supports. Variable radii use straight convex or concave edges between planes including sloped walls. Stations follow the selected edge direction. The start/mid/end quadratic uses the original structural orientation. Intersecting or clipped fillets fail exact rebuild.",
		Example: `{"kind":"fillet","radius":2,"edgeFilter":"top"}`,
	},
	"chamfer": {
		Tool:     "create_feature",
		Kind:     "chamfer",
		Summary:  "Bevel solid edges by distance.",
		Required: []string{"kind", "distance", "edgeFilter|edgeTopoIds"},
		Optional: map[string]any{
			"edgeFilter":  "all|convex|concave|top|bottom|front|back|left|right|vertical",
			"edgeTopoIds": "string[]", "distance2": "number", "chamferAngle": "deg", "bodyIndex": "int",
		},
		Example: `{"kind":"chamfer","distance":1.5,"edgeFilter":"top"}`,
	},
	"shell": {
		Tool:     "create_feature",
		Kind:     "shell",
		Summary:  "Hollow out solid with wall thickness, optionally removing selected faces.",
		Required: []string{"kind", "thickness"},
		Optional: map[string]any{"faceFilter": "top|bottom|front|back|left|right|side", "faceTopoIds": "string[]", "shellOutward": "bool", "faceThickness": "retained face topoId or unique direction/cylindrical to mm, e.g. {bottom:4,cylindrical:2}. Edit via topoId.", "bodyIndex": "int", "bodyIndices": "closed shell only, 0-based indices instead of bodyIndex"},
		Notes:    "For open shells select planar openings. Closed shells without bodyIndex or bodyIndices affect all bodies. Multiple thicknesses support planar and cylindrical walls.",
		Example:  `{"kind":"shell","thickness":3,"faceFilter":"top"}`,
	},
	"replaceFace": {
		Tool: "create_feature", Kind: "replaceFace", Summary: "Trim or extend a prismatic end and all through holes to a reference plane or NURBS sheet.",
		Required: []string{"faceTopoId or faceFilter", "one of plane, targetFaceTopoId, sourceFeature"},
		Optional: map[string]any{"distance": "signed offset in mm. Plane normal oriented toward the old face exterior, or along the old normal for sheets.", "bodyIndex": "scope the edited end only"},
		Notes:    "Use one complete planar end with straight perpendicular side walls or coaxial bores. NURBS requires strict B-Rep, a single unconsumed patch covering the end and a monotone projected product grid. It consumes the sheet. Read references kind=history for the replacement ID.",
		Example:  `{"kind":"replaceFace","faceFilter":"front","plane":"Front","distance":16,"requireExact":true}`,
	},
	"moveFace": {
		Tool: "create_feature", Kind: "moveFace", Summary: "Directly offset planar supports or resize and translate complete cylindrical walls on solids, including imported bodies.",
		Required: []string{"faceTopoIds or faceFilter", "distance or delta"}, Optional: map[string]any{"distance": "signed mm along the outward normal. Positive adds stock and shrinks a hole", "delta": "[x,y,z] mm. Plane uses normal component. Cylinder translation must be transverse", "bodyIndex": "zero-based scope", "requireExact": "OCCT validation"},
		Example: `{"kind":"moveFace","faceFilter":"top","distance":3,"requireExact":true}`,
		Notes:   "Use separate edits for planes and cylinders on the same body. For a full hole use its wall ID. Radius and location may change together.",
	},
	"deleteFace": {
		Tool: "create_feature", Kind: "deleteFace", Summary: "Remove an isolated through bore, flat-bottom blind hole or cylindrical boss and heal the planar supports.",
		Required: []string{"faceTopoIds or faceFilter"}, Optional: map[string]any{"bodyIndex": "zero-based scope", "requireExact": "OCCT validation"},
		Example: `{"kind":"deleteFace","faceTopoIds":["f2:hole:p1:wall"],"requireExact":true}`,
		Notes:   "Pick the entire cylindrical wall only. The end cap, if present, is removed automatically. A solid's main outer wall cannot be deleted.",
	},
	"draft": {
		Tool:     "create_feature",
		Kind:     "draft",
		Summary:  "Taper vertical planes or axial cylinders. Positive adds material above the neutral plane.",
		Required: []string{"kind", "draft|angle", "faceFilter|faceTopoIds"},
		Optional: map[string]any{"neutralPlane": "top|front|right|left|datum ID", "neutralFaceTopoId": "use planar model face instead", "faceFilter": "side (relative to neutral plane)|cylindrical|front|back|left|right", "bodyIndex": "zero based"},
		Example:  `{"kind":"draft","draft":5,"neutralPlane":"top","faceFilter":"side"}`,
	},
	"helix": {
		Tool:     "ref_geom",
		Kind:     "helix",
		Summary:  "Create a helix for sweep or curvePattern. Use pathCurveId with its ID or $opN.",
		Required: []string{"action=add_curve", "kind", "radius|sketchId", "pitch+revolutions|height+pitch|height+revolutions"},
		Optional: map[string]any{"helixMode": "pitchRev|heightPitch|heightRev|spiral", "axis": "[x,y,z]", "origin": "[x,y,z]", "ccw": "bool", "reverse": "bool", "startAngleDeg": "number", "taperAngleDeg": "number", "taperOutward": "bool"},
		Example:  `{"action":"add_curve","kind":"helix","params":{"radius":10,"pitch":6,"revolutions":3,"axis":[0,0,1]}}`,
	},
	"sweep": {
		Tool:     "create_feature",
		Kind:     "sweep",
		Summary:  "Sweep a 2D profile along a path with optional arc-length twist and taper.",
		Required: []string{"kind", "profile|sketchId", "pathProfile|pathSketchId|pathCurveId|pathPoints3d"},
		Optional: map[string]any{"op": "boss|cut", "plane": "top|front|right|left", "pathPlane": "front|right|left|top", "pathPoints3d": "[[x,y,z],...] world polyline", "bendRadius": "mm for automatic tangent elbows", "holes": "profile[]", "twistDeg": "-3600..3600", "endScale": "0.01..100, linear by arc length on open paths", "merge": "bool"},
		Notes:    "OCCT twist/taper on open tangent lines/arcs, rounded 3D paths and cylindrical helices. With no bendRadius, a 2-64 leg open pathPoints3d can use ruled corners for a fixed line/arc profile without holes. Allow section clearance. Guide scaling remains mesh-only.",
		Example:  `{"kind":"sweep","plane":"top","profile":{"kind":"circle","radius":4},"pathPlane":"front","pathProfile":{"kind":"polyline","points":[[0,0],[0,20],[20,30]],"closed":false}}`,
	},
	"pipe": {
		Tool:     "create_feature",
		Kind:     "pipe",
		Summary:  "Circular tube/rod swept along pathProfile or pathSketchId.",
		Required: []string{"kind", "radius", "pathProfile|pathSketchId"},
		Optional: map[string]any{"op": "boss|cut", "thickness": "wall (optional hollow)", "pathPlane": "front|top|right|left", "pathOffset": "number"},
		Example:  `{"kind":"pipe","radius":6,"thickness":1.5,"pathPlane":"front","pathProfile":{"kind":"polyline","points":[[0,0],[0,30],[30,30]],"closed":false}}`,
	},
	"loft": {
		Tool:     "create_feature",
		Kind:     "loft",
		Summary:  "Loft through 2..16 sections including full ellipses and cubic splines. For hollow profiles supply matching profile.holes arrays (1..32 ports) in order. New hollow lofts default to natural.",
		Required: []string{"kind", "profiles (len>=2) or profileSketchIds"},
		Optional: map[string]any{"op": "boss|cut", "ruled": "true for linear transition. Use ruled or loftContinuity or blendEnds for exact solids", "loftContinuity": "natural (2..16 closed profiles at ordered stations) or normal|curvature (two closed profiles), no guides or ruled", "params.blendEnds": "instead of loftContinuity, two {continuity:G0|G1|G2,gain?:0.1..4}, no gain on G0", "guideSketchIds": "string[]", "merge": "bool"},
		Example:  `{"kind":"loft","ruled":true,"profiles":[{"plane":"top","offset":0,"profile":{"kind":"rect","width":40,"height":40}},{"plane":"top","offset":30,"profile":{"kind":"circle","radius":12}}]}`,
	},
	"boundary": {
		Tool:     "create_feature",
		Kind:     "boundary",
		Summary:  "Closed OCCT boundary through 2..16 profiles. Match profile.holes in order. Optional natural rails follow matching outer breakpoints only.",
		Required: []string{"kind", "profiles|profileSketchIds"},
		Optional: map[string]any{"op": "boss|cut", "ruled": "bool (no guides)", "loftContinuity": "natural|normal|curvature", "params.blendEnds": "two independent ends as for loft, no guides", "guidePoints3d": "[[[x,y,z],...],...] interpolating rails", "guideSketchIds": "2D or 3D sketch IDs", "merge": "bool"},
		Example:  `{"kind":"boundary","profiles":[{"plane":"top","offset":0,"profile":{"kind":"circle","radius":20}},{"plane":"top","offset":25,"profile":{"kind":"circle","radius":10}}]}`,
	},
	"cut_list": {
		Tool: "inspect", Kind: "cut_list", Summary: "Grouped weldment cut list. Optional stock plan separates materials and profiles, excluding curved paths and plates. Use export format=cut-csv with the same stock options.",
		Required: []string{"what"},
		Optional: map[string]any{"stock": "{lengths:[mm,...],kerf:mm per blank,endTrim:mm per bar end,allowance:extra mm per blank}", "start": "first bar index (0-based)", "limit": "max bars, default 50"},
		Example:  `{"what":"cut_list","params":{"stock":{"lengths":[3000,6000],"kerf":3,"endTrim":8,"allowance":2}}}`,
	},
	"weldment_profiles": {
		Tool: "inspect", Kind: "weldment_profiles", Summary: "Look up a nominal profile by size, or list a catalog page. Custom mm dimensions use WxHxT for tubes and angles, ODxT for pipe, HxBxwebxflange for beams, WxH for flat bars or D for round bars.",
		Required: []string{"what"},
		Optional: map[string]any{"standard": "GB|ISO|DIN|ANSI|CUSTOM", "profileType": "square_tube|rect_tube|round_pipe|angle_iron|c_channel|i_beam|flat_bar|round_bar", "size": "exact section designation or custom dimensions", "limit": "max catalog entries, default 60", "start": "first index"},
		Example:  `{"what":"weldment_profiles","params":{"standard":"CUSTOM","profileType":"round_pipe","size":"38x2"}}`,
	},
	"structuralMember": {
		Tool: "create_feature", Kind: "structuralMember",
		Summary:  "Build independent stock lengths along an ordered 3D polyline, a planar profile or a path sketch. See inspect what=weldment_profiles and cut_list.",
		Required: []string{"kind", "pathPoints3d|sketchId|profile"},
		Optional: map[string]any{"standard": "ISO|GB|ANSI|DIN|CUSTOM", "profileType": "square_tube|rect_tube|round_pipe|angle_iron|c_channel|i_beam|round_bar|flat_bar", "profileSize": "catalog size or CUSTOM dimensions in mm", "cornerTreatment": "end_miter|end_butt1|end_butt2|none", "weldGap": "mm", "rotationDeg": "degrees", "locateOffset": "[u,v]", "material": "ID", "segmentIds": "sketch entity IDs"},
		Example:  `{"kind":"structuralMember","pathPoints3d":[[0,0,0],[300,0,0],[300,200,0]],"standard":"GB","profileType":"square_tube","profileSize":"40x40x3","cornerTreatment":"end_miter"}`,
	},
	"weldmentTrim": {
		Tool: "create_feature", Kind: "weldmentTrim",
		Summary:  "Trim or extend structural members against a plane or an adjacent beam. Member IDs and stock lengths are available from inspect what=cut_list.",
		Required: []string{"kind", "targetBodyIds|targetBodyIdxs", "toolPlane|toolBodyIds|toolBodyIdxs|faceTopoIds"},
		Optional: map[string]any{"trimType": "end_trim|end_miter|end_butt1|end_butt2", "weldGap": "mm", "allowExtension": "bool", "keepLonger": "bool"},
		Example:  `{"kind":"weldmentTrim","targetBodyIds":["wm1"],"toolBodyIds":["wm2"],"trimType":"end_miter"}`,
	},
	"endCap": {
		Tool: "create_feature", Kind: "endCap", Summary: "Create separate plates. Inward caps shorten the parent member to keep the same outside length.",
		Required: []string{"kind", "memberId|bodyIndex|faceTopoIds", "capThickness"},
		Optional: map[string]any{"capDirection": "outward|inward|internal", "capEnd": "start|end|both", "insetOffset": "mm", "thicknessRatio": "0..1", "cornerTreatmentCap": "chamfer|fillet", "cornerSize": "mm"},
		Example:  `{"kind":"endCap","bodyIndex":0,"capEnd":"both","capThickness":4,"capDirection":"inward"}`,
	},
	"plastic": {
		Tool: "create_feature", Kind: "plastic", Summary: "Parametric moulded part details on a planar face or as an independent front-plane solid.",
		Required: []string{"kind", "plastic.kind", "plastic.nominalWall", "plastic.thickness", "plastic.height"},
		Optional: map[string]any{"faceTopoId": "one planar face, required for groove", "plastic.x|y|rotation": "offset from support bounds centre (mm), then rotate (degrees)", "merge": "default true with support, false without", "boss": "plastic.bore diameter. Optional ribCount (1..12) requires ribThickness and ribLength beyond the outside radius, in mm. rotation sets first rib, others equally spaced. All ribs rise to full height. Update ribCount to 0 to remove ribs.", "rib": "length, draft per side", "snapHook": "width, hookDepth, hookHeight, leadAngle", "lip|groove": "length, width, optional outer cornerRadius. Groove also accepts per-side clearance."},
		Example:  `{"kind":"plastic","params":{"plastic":{"kind":"boss","bore":3,"height":8,"thickness":1.2,"nominalWall":2.4,"ribCount":4,"ribThickness":1.1,"ribLength":5}}}`,
		Notes:    "Use manage_feature update params.plastic for edits. Inspect features for section rules, inspect wall for directional thickness sampling. Guidance is not material or fatigue certification.",
	},
	"wall": {
		Tool: "inspect", Kind: "wall", Summary: "Sample inward normal thickness on one face or its entire solid, in mm.",
		Required: []string{"minimum", "maximum"}, Optional: map[string]any{"faceTopoId": "required unless wholeBody on a single solid", "wholeBody": "sample the whole owning solid, reject spans obstructed by thinner sections", "samples": "1 to 512, default 128 (512 for wholeBody)"},
		Example: `{"what":"wall","params":{"faceTopoId":"f3:cap_top","minimum":1.5,"maximum":2.5}}`,
		Notes:   "Tessellated surface, area-weighted sampling. Rejects first exits more than 20 degrees from the opposite normal. No global minimum guarantee.",
	},
	"weldBead": {
		Tool: "create_feature", Kind: "weldBead", Summary: "Straight fillet weld on two adjacent planar faces. Specify weldLeg with optional weldLeg2 or weldThroat alone. One solid per complete bead.",
		Required: []string{"kind", "faceTopoIds"},
		Optional: map[string]any{"weldLeg": "mm along first face", "weldLeg2": "mm along second face, 0 = same as first", "weldThroat": "mm from root to toe line for equal legs at actual support angle", "weldOffset": "start clearance (mm)", "weldEndOffset": "end clearance (mm)", "weldLength": "mm, 0 = remaining seam", "weldPitch": "mm, greater than weldLength for intermittent welds", "reverse": "measure from opposite end", "material": "material ID"},
		Notes:    "Pick the two outward faces at an inside corner. The complete leg footprint must lie on both faces. Maximum 128 segments. Edit dimensions in params.weldment.",
		Example:  `{"kind":"weldBead","faceTopoIds":["f3:cap_top","f5:side:0:1"],"params":{"weldLeg":3,"weldLeg2":4,"weldLength":12,"weldPitch":24,"weldEndOffset":2}}`,
	},
	"gusset": {
		Tool: "create_feature", Kind: "gusset", Summary: "Create a plate between two intersecting support planes.",
		Required: []string{"kind", "faceTopoIds", "d1", "d2", "gussetThickness"},
		Optional: map[string]any{"gussetProfile": "triangular|polygonal", "d3": "mm", "d4": "mm", "thicknessSide": "both|inner|outer", "location": "start|mid|end", "locationOffset": "mm"},
		Example:  `{"kind":"gusset","faceTopoIds":["f3:wm1:side:0:1","f3:wm2:side:0:2"],"d1":60,"d2":45,"gussetThickness":6}`,
	},
	"thread": {
		Tool: "create_feature", Kind: "thread",
		Summary:  "Physical 60-degree thread on a complete cylindrical shaft or bore. Size sets pitch only. Lead = pitch x starts.",
		Required: []string{"kind", "threadPitch|threadSize"},
		Optional: map[string]any{"targetFaceTopoId": "required for multiple cylinders", "faceFilter": "cylindrical for one wall", "threadOp": "cut (default)|extrude", "threadSize": "M12, M10x1, 1/4-28, #8-32", "threadStandard": "UNC|UNF for inch sizes without TPI", "threadPitch": "mm, overrides threadSize", "threadStarts": "1..8", "threadPhase": "degrees", "threadLeftHand": "bool", "reverse": "start from opposite end", "threadStartOffset": "mm from end", "depth": "axial length, 0.5 to 128 pitches (default 75% of remaining length)", "bodyIndex": "int"},
		Example:  `{"kind":"thread","faceFilter":"cylindrical","threadSize":"M12","depth":10,"threadStartOffset":1,"threadOp":"cut"}`,
	},
	"splitLine": {
		Tool: "create_feature", Kind: "splitLine",
		Summary:  "Project a line, open chain or closed line/arc profile onto planar faces, preserving solid volume. Free straight ends extend past stock.",
		Required: []string{"kind", "profile|sketchId"},
		Optional: map[string]any{"plane": "front|top|right|left", "targetFaceTopoId": "independent of source sketch", "faceFilter": "front|back|left|right|top|bottom", "faceTopoIds": "projection targets", "bodyIndex": "int"},
		Example:  `{"kind":"splitLine","plane":"front","faceFilter":"front","profile":{"kind":"line","a":[-20,0],"b":[20,0]}}`,
	},
	"wrap": {
		Tool: "create_feature", Kind: "wrap",
		Summary:  "Wrap one closed sketch on a plane or cylinder. Cylindrical u is arc length in mm, v is distance from axial midpoint. Sketch normal sets the radial origin.",
		Required: []string{"kind", "profile|sketchId", "targetFaceTopoId|faceFilter"},
		Optional: map[string]any{"wrapType": "emboss|deboss|scribe", "thickness": "mm for emboss or deboss", "faceFilter": "cylindrical or one planar direction", "plane": "front|top|right|left", "bodyIndex": "int"},
		Example:  `{"kind":"wrap","plane":"front","faceFilter":"cylindrical","wrapType":"emboss","thickness":2,"profile":{"kind":"rect","width":12,"height":6}}`,
	},
	"dome": {
		Tool: "create_feature", Kind: "dome",
		Summary:  "Outward dome or inward recess. Exact on complete planar disks. Heights above the rim radius use a half ellipsoid.",
		Required: []string{"kind", "depth", "faceFilter|faceTopoIds"},
		Optional: map[string]any{"reverse": "inward", "elliptical": "half ellipsoid even for shallow domes", "continuousDome": "smooth noncircular mesh preview", "bodyIndex": "int"},
		Example:  `{"kind":"dome","faceFilter":"front","depth":5}`,
	},
	"rib": {
		Tool: "create_feature", Kind: "rib",
		Summary:  "A normal rib thickens an analytic line/arc chain. A parallel web closes it to a perpendicular support, then adds equal material on both sides of the sketch.",
		Required: []string{"kind", "thickness", "profile|sketchId"},
		Optional: map[string]any{"plane": "front|right|left|top", "offset": "number", "ribMode": "normal|parallel. Omit together with depth and end condition for legacy envelope clipping", "endCondition": "blind|upToNext|upToSurface|offsetFromSurface (normal only)", "depth": "blind depth or offset", "reverse": "normal extrusion direction or side of parallel chord", "targetFaceTopoId": "perpendicular support or normal stop plane", "faceFilter": "alternate planar stop selector", "draft": "normal mode degrees", "merge": "bool"},
		Example:  `{"kind":"rib","ribMode":"parallel","plane":"front","thickness":5,"faceFilter":"top","profile":{"kind":"line","a":[-20,10],"b":[20,30]}}`,
	},
	"pattern": {
		Tool:     "create_feature",
		Kind:     "pattern",
		Summary:  "Linear pattern of sourceFeature.",
		Required: []string{"kind", "sourceFeature", "count", "spacing"},
		Optional: map[string]any{"count2": "int", "spacing2": "[dx,dy,dz]"},
		Example:  `{"kind":"pattern","sourceFeature":"f2","count":3,"spacing":[25,0,0]}`,
	},
	"sketchPattern": {
		Tool: "create_feature", Kind: "sketchPattern",
		Summary:  "Copies use point IDs, retaining reserved slots on deletion. Extrusions, revolutions and holes can use the projected material or site center. The seed stays in place.",
		Required: []string{"kind", "sketchId|points"},
		Optional: map[string]any{"sourceFeature": "seed feature ID", "patternOrigin": "world {x,y,z} reference projected onto point sketch. Required for sweep, loft, boundary, pipe and other seeds without a resolved center in exact mode", "points": "[[u,v],...]", "plane": "top|front|right", "offset": "mm"},
		Example:  `{"kind":"sketchPattern","sourceFeature":"f2","plane":"front","points":[[20,0],[20,15],[0,15]]}`,
	},
	"curvePattern": {
		Tool: "create_feature", Kind: "curvePattern",
		Summary:  "Pattern by arc length. Count includes the seed. Closed paths skip the duplicate endpoint.",
		Required: []string{"kind", "count", "pathSketchId|pathCurveId|pathProfile|pathPoints3d"},
		Optional: map[string]any{"sourceFeature": "feature ID, omit to repeat first body", "equalSpacing": "bool", "distance": "step length in mm", "tangentAlign": "bool", "pathPlane": "front|top|right", "pathOffset": "mm"},
		Example:  `{"kind":"curvePattern","sourceFeature":"f2","count":6,"pathPlane":"front","pathProfile":{"kind":"circle","radius":25},"equalSpacing":true,"tangentAlign":true}`,
	},
	"circularPattern": {
		Tool:     "create_feature",
		Kind:     "circularPattern",
		Summary:  "Circular pattern of sourceFeature around axis.",
		Required: []string{"kind", "sourceFeature", "count"},
		Optional: map[string]any{"angle": "deg (default 360)", "axis": "x|y|z|datum ID|$ra|$raN, resolved at feature input", "axisOrigin": "[x,y,z] paired with axisDir instead of axis", "axisDir": "nonzero [dx,dy,dz]", "individualBodies": "separate copies with their own scale centres", "equalSpacing": "bool"},
		Example:  `{"kind":"circularPattern","sourceFeature":"f2","count":6,"axis":"y","angle":360}`,
	},
	"mirror": {
		Tool:     "create_feature",
		Kind:     "mirror",
		Summary:  "Mirror across a standard plane, reference plane (ID, $rp, $rpN) or planar face at feature input.",
		Required: []string{"kind", "mirrorPlane|faceTopoId"},
		Optional: map[string]any{"sourceFeature": "featureId", "merge": "bool"},
		Example:  `{"kind":"mirror","mirrorPlane":"right","merge":true}`,
	},
	"scale": {
		Tool:     "create_feature",
		Kind:     "scale",
		Summary:  "Scale each logical body about its volume centroid. Grouped copies share one centre.",
		Required: []string{"kind", "scaleFactor (or scaleX+scaleY+scaleZ)"},
		Notes:    "All factors must be positive. Set individualBodies when creating the pattern to scale copies separately. Use requireExact to verify OCCT centres before downstream edits.",
		Example:  `{"kind":"scale","scaleFactor":1.2}`,
	},
	"cam_curve": {
		Tool: "assembly", Kind: "cam_curve", Summary: "Read-only follower diagram for one lobe. No mate or selected faces required.",
		Required: []string{"action=cam_curve", "params.transmission.lift (mm)"},
		Optional: map[string]any{"params.transmission.camLaw": "harmonic (default), cycloidal, poly345 or poly4567", "params.transmission": "{lift,camLaw,lobes:1..32,phaseDeg:-360..360,riseDeg,dwellDeg,returnDeg}. Lobe angles default 180/0/180. Rise and return >=1 deg each, sum including dwell <=360. Rest uses remaining angle", "params.rpm": "0.001..6000, default 60", "params.flip": "reverse travel", "params.start": "first point, default 0", "params.limit": "1..16 points, default 4"},
		Example:  `{"action":"cam_curve","params":{"transmission":{"lift":10,"camLaw":"poly345","riseDeg":90,"dwellDeg":60,"returnDeg":120},"rpm":30}}`,
		Notes:    "Shaft degrees, seconds, mm and derivatives per second. Travel relative to zero shaft angle. Constant speed, analytic peaks. Incoming acceleration only at jumps. Use export format=cam-csv and the same params without start/limit for all points. No contact dynamics.",
	},
	"motion_study": {
		Tool: "assembly", Kind: "motion_study", Summary: "Run a rotary motor on a mechanical mate. Kinematic samples only. Default preview preserves all poses and undo history.",
		Required: []string{"action=motion_study"},
		Optional: map[string]any{"params.study": "{mateId,driver:A|B,profile:constant|smooth|oscillate|keyframes,rpm:signed peak,duration:seconds,fps:1..120}. Omit to run the saved study", "params.study.keys": "For keyframes only: 2..32 {time:seconds,percent:-100..100} with times 0..duration, increasing by at least 0.0001 s. Linear interpolation of signed speed relative to rpm. At least one nonzero", "params.mode": "preview, save, apply (requires frame) or remove", "params.frame": "zero-based playhead index for apply", "params.channel": "curve index, default 0 (motor)", "params.start": "first frame, default 0", "params.limit": "1..32 frames per response", "docId": "assembly ID", "revision": "current revision"},
		Example:  `{"action":"motion_study","params":{"study":{"mateId":"m14","driver":"A","profile":"constant","rpm":30,"duration":2,"fps":30},"channel":0,"limit":4}}`,
		Notes:    "At most 1200 intervals. Motor angle is relative to the current pose. Mate positions use unwrapped reference angles or mm. Verified shaft trains use analytic derivatives (analytic=true), others use sampled differences. No force/contact dynamics. Save parameters for export format=motion-csv. Apply saves settings and one pose as one undo step.",
	},
	"linear_travel": {
		Tool: "assembly", Kind: "linear_travel", Summary: "Sample virtual linear travel between two rigid leaves with OCCT. Read-only, including fixed parts.",
		Required: []string{"action=linear_travel", "componentId", "params.againstId", "params.direction:[x,y,z]", "params.minOffset", "params.maxOffset"},
		Optional: map[string]any{"params.intervals": "2..64, default 12", "params.tolerance": "0.00001..1 mm below step, default 0.001", "docId": "assembly", "revision": "current revision"},
		Example:  `{"action":"linear_travel","componentId":"c3","params":{"againstId":"c2","direction":[0,0,1],"minOffset":-100,"maxOffset":100,"intervals":12}}`,
		Notes:    "Offsets in mm from assembled pose along normalized world direction. Reports sampled non-overlap ranges, pair mass in kg and endpoint centers in world mm. Touching is allowed. blockedOffset marks a measured overlap next to an endpoint. Without it the scan ended. Narrow obstacles can be missed. Ignores other parts and mates. Up to 160 checks and 2 minutes.",
	},
	"clearance": {
		Tool: "assembly", Kind: "clearance", Summary: "Measure minimum distance and closest points between assembled parts.",
		Required: []string{"action"}, Optional: map[string]any{"requireExact": "OCCT solids, fail if unavailable", "componentIds": "instance or subassembly IDs", "minClearance": "mm (default 2)", "ignoreTouching": "omit contacts from violations", "limit": "up to 64 pairs", "docId": "active assembly", "revision": "from assembly inspect"},
		Example: `{"action":"clearance","params":{"requireExact":true,"componentIds":["c1","c2"],"minClearance":0.4}}`,
		Notes:   "With requireExact the nearest pair is reported even outside the threshold. Shoulders can touch while shaft and bore have clearance. For this gap measure the two cylindrical faces using inspect measure and requireExact:true.",
	},
	"interference": {
		Tool: "assembly", Kind: "interference", Summary: "Check collisions and optional contacts with exact common volumes.",
		Required: []string{"action"}, Optional: map[string]any{"requireExact": "OCCT", "includeCoincidence": "include contacts", "componentIds": "optional scope", "limit": "up to 64 pairs"},
		Example: `{"action":"interference","params":{"requireExact":true,"includeCoincidence":true}}`,
		Notes:   "For assembly mass, use action=mass with requireExact and the same componentIds. Hidden components participate, suppressed ones do not.",
	},
	"flexible": {
		Tool: "assembly", Kind: "flexible", Summary: "Solve one embedded subassembly with its parent. Inspect its componentId to find leaf IDs. Use move/rotate with a full leaf ID. For mates use root componentId + subPath + topoId.",
		Required: []string{"action", "componentId", "docId", "revision", "params.flexible"}, Notes: "false freezes current poses. insert also accepts params.flexible. Pattern copies follow the solved source.",
		Example: `{"action":"flexible","componentId":"c1","docId":"$DOC","revision":1,"params":{"flexible":true}}`,
	},
	"fastener": {
		Tool: "assembly", Kind: "fastener", Summary: "Match ISO clearance through-holes, stack thickness, washers and a hex nut. Preview with toolbox_catalog. Change to insert_toolbox and pass docId and revision to commit.",
		Required: []string{"action", "componentId", "params.fastener"}, Optional: map[string]any{"boreIds": "cylindrical face IDs on the selected component (default all matching)", "kind": "hex_bolt (default) or socket_cap_screw", "headDirection": "world {x,y,z}, default positive dominant axis", "washers": "both (default), head, nut or none", "length": "override shank length, mm", "size": "ISO size filter", "extraThreads": "minimum protrusion in pitches, default 2", "requireExact": "sibling of fastener, reject new interferences with OCCT"},
		Example: `{"action":"toolbox_catalog","componentId":"c1","params":{"fastener":{"kind":"socket_cap_screw","washers":"both","headDirection":{"y":1}},"requireExact":true}}`,
		Notes:   "Use the same params for commit. Contiguous coaxial plates only. Simplified nominal nut bore, no thread flank or load verification. Explicit boreIds must all be usable.",
	},
	"assembly_cut": {
		Tool: "assembly", Kind: "assembly_cut", Summary: "Extruded assembly cut with a circle, rectangle or polygon in the workplane.",
		Required: []string{"action", "params"}, Optional: map[string]any{"featureId": "patch the existing cut", "docId": "active assembly", "revision": "from assembly inspect", "requireExact": "verify OCCT material removal"},
		Example: `{"action":"assembly_cut","params":{"standardPlane":"Front","planeOrigin":{"z":30},"profileKind":"rect","width":8,"height":6,"through":true,"scopeCompIds":["c1"],"requireExact":true}}`,
		Notes:   "Use assembly inspect + featureId for parameters. Default direction is inward along the negative workplane normal. Optional reverse or midplane. Sources are unchanged.",
	},
	"assembly_hole_series": {
		Tool: "assembly", Kind: "assembly_hole_series", Summary: "Drill scoped assembly instances with standard or explicit hole sections.",
		Required: []string{"action", "params"}, Optional: map[string]any{"featureId": "patch existing series", "drillPointAngle": "blind drill point in degrees, 0 for flat", "requireExact": "validate OCCT volume change"},
		Example: `{"action":"assembly_hole_series","params":{"planeOrigin":{"z":30},"holeCenters":[{"x":9,"y":0}],"holeStandard":"ISO","holeSize":"M6","holeType":"counterbore","through":true,"requireExact":true}}`,
	},
	"materials": {
		Tool: "ref_geom", Kind: "materials", Summary: "Assign a rendering material and density to a part or one body.",
		Required: []string{"action=set_material|clear_material"}, Optional: map[string]any{"materialId": "catalog ID for set_material", "bodyId": "body1, body2, ... (omit for part)", "docId": "part ID", "ifRevision": "current revision"},
		Example: `{"action":"set_material","params":{"materialId":"clear_glass","bodyId":"body1"}}`,
		Notes:   "inspect what=materials accepts id, limit and params.category=metal|plastic|glass|wood. Omitted ior defaults to 1.5 for coated plastics in the viewport. Body overrides win. Setting or clearing the part material removes the active sourceDensity (kg/m³). Lost or conflicting references are suspended. build_part dryRun inspect.what=materials defaults to used materials. Use snapshot to preview or export format=glb for PBR with transmission, IOR and clearcoat.",
	},
	"mass": {
		Tool: "inspect", Kind: "mass", Summary: "Part mass, equivalent density, center and inertia from the active model.",
		Required: []string{"what=mass"}, Optional: map[string]any{"density": "positive uniform override in kg/m³", "frameId": "part frame"},
		Example: `{"what":"mass"}`,
		Notes:   "For parts, omit density to use each body's material, then the verified source configuration density, part material or 7850 kg/m³. Use what=exact for a body selection. For assemblies use assembly action=mass with params.requireExact=true and optional params.componentIds. Check basis (occt or mesh), mass in kg and centerOfMass [x,y,z] in world mm.",
	},
	"exact": {
		Tool: "inspect", Kind: "exact", Summary: "OCCT B-Rep check, volume, area, mass and inertia. Also available after build_part dryRun.",
		Required: []string{"what=exact"}, Optional: map[string]any{"bodyIndices": mcpBodySchema(), "bodyIndex": "single index", "density": "kg/m³", "frameId": "part frame (live only)", "docId": "part id", "ifRevision": "revision"},
		Example: `{"what":"exact","params":{"bodyIndices":[1],"density":7850}}`,
		Notes:   "Omit selection for the whole model. Part density priority is explicit density, body material, verified source configuration, part material, then 7850 kg/m³. massSource=occt_per_body means OCCT integrated each matched body. Indices are zero-based logical bodies. Use the same params.bodyIndices, docId and ifRevision on export with format=step-exact or iges.",
	},
	"combine": {
		Tool:     "create_feature",
		Kind:     "combine",
		Summary:  "Boolean combine (add|subtract|common) across multiple bodies.",
		Required: []string{"kind", "combineOp"},
		Optional: map[string]any{"bodyIndices": "int[]"},
		Example:  `{"kind":"combine","combineOp":"subtract","bodyIndices":[1,0]}`,
		Notes:    "Zero-based input bodies. Omit for all. Subtract cuts the first with the rest. Unselected bodies survive.",
	},
	"moveCopyBody": {
		Tool: "create_feature", Kind: "moveCopyBody", Summary: "Move or copy bodies by translation (mm) and rotation (degrees).",
		Required: []string{"kind", "delta|rotX|rotY|rotZ"},
		Optional: map[string]any{"bodyIndices": "zero-based, omit for all", "copy": "bool", "count": "copies", "rotOrigin": "[x,y,z]"},
		Example:  `{"kind":"moveCopyBody","bodyIndices":[0],"delta":[50,0,0],"copy":true,"count":1}`,
	},
	"splitBody": {
		Tool: "create_feature", Kind: "splitBody", Summary: "Split selected bodies by plane. Each split yields the positive half, then the negative half.",
		Required: []string{"kind", "mirrorPlane|sketchId|faceTopoId"},
		Optional: map[string]any{"bodyIndices": "zero-based inputs", "consumeBodies": "zero-based outputs before filtering"},
		Example:  `{"kind":"splitBody","mirrorPlane":"Right","bodyIndices":[0]}`,
	},
	"deleteKeepBody": {
		Tool: "create_feature", Kind: "deleteKeepBody", Summary: "Delete selected bodies or keep only the selection.",
		Required: []string{"kind", "bodyIndices"}, Optional: map[string]any{"keepBodies": "bool"},
		Example: `{"kind":"deleteKeepBody","bodyIndices":[1],"keepBodies":true}`,
	},
	"flat": {
		Tool: "inspect", Kind: "flat", Summary: "Unfold a sheet metal base. Return bend lines, holes, cutouts, blankArea and netArea in mm² and total cutLength in mm.",
		Required: []string{"what"}, Optional: map[string]any{"params.stage": "{unfold:[1,3],fixedPanel:2,percent:50}. Preview selected bend rows in 3D. 1-based rows and straight panels. [] = folded. Defaults to stored fixed panel and 100% release. Returns current generator midlines, angles, radii and mesh bounds instead of a flat pattern. Limit 1..16, default 6. Does not affect exports or check tooling clearance.", "limit": "Per-list limit. Stock figures use all contours.", "start": "Zero-based offset for outline, bends, holes and cutouts. Continue with nextStart."},
		Example: `{"what":"flat"}`, Notes: "Export flat-dxf or bend-csv for production data. flat-step and flat-iges create the net blank in XY, thickness along +Z, without cutting bend marks.",
	},
	"sheet": {
		Tool:     "create_feature",
		Kind:     "sheet",
		Summary:  "Sheet metal base flange with bends and flat-pattern support.",
		Required: []string{"kind", "sheet"},
		Optional: map[string]any{
			"sheet":         "{width,thickness,insideRadius,kFactor,lengths:[mm],angles:[degrees],holes?:[{segment,offset,across,diameter}],bendRules?,bendDetails?:[{radius}],fixedPanel?}. One more straight length than angles.",
			"sheet.cutouts": "[{kind:slot|rect,segment,offset,across,length,width,angle?,radius?}]. Overall length, width and panel-local centre in mm. Angle in degrees. Only rect takes a corner radius.",
			"sheetOps":      "1..64 sequential forms. For flange, miter, hem, curl or jog use {kind,edge?:start|end,length,...}, where length is the new straight tangent length. Flange adds angle and optional radius. Flange and miter additionally accept edge near (Z=0) or far (Z=width), with segment defaulting to the fixed panel, 0<abs(angle)<=90 and one flange per side on an untrimmed panel. Miter also needs miterAngle (0..90 exclusive, from longitudinal axis) and side?:near|far|both (low X, high X or both in the blank for transverse bends). Jog adds height, angle (up to +/-90) and optional radius. Hem requires gap and optionally angle=180|-180. Curl takes 180<abs(angle)<360 (e.g. 270), radius and a short clear terminal tangent length. Use {kind:bend,segment,at,angle,radius?} to fold at a neutral-axis distance within a straight panel. Use {kind:rip,edge,at,gap,length} for a slit centered at width coordinate at, width gap and depth length. Use {kind:closedCorner,edge,gap} for perpendicular free ends, edge is the covering end.",
		},
		Notes:   "Use 1-based segment numbers. Sheet holes stay on straight panels. Inspect flat, export flat-dxf, flat-step, flat-iges or bend-csv. Append using manage_feature update with params.sheetOps alone. Hems and curls use K or allowance only.",
		Example: `{"kind":"sheet","sheet":{"width":40,"thickness":2,"insideRadius":3,"kFactor":0.4,"lengths":[80],"angles":[]},"sheetOps":[{"kind":"flange","length":25,"angle":90},{"kind":"hem","length":10,"gap":2,"angle":-180}]}`,
	},
	"sketch": {
		Tool:     "sketch",
		Kind:     "sketch",
		Summary:  "Interactive 2D/3D sketch creation and editing.",
		Notes:    "add_entities: pts are [{x,y},...]. Optional dimensions locks sizes atomically: [length,angle] for line/centerline/midpointline (angle from sketch +X, degrees), [diameter] or [radius] for circle/arc, [width,height] for rect. midpointline [midpoint,end] optional mode horizontal|vertical. rect mode corner|center|threePt|threePtCenter|parallelogram, square optional. slot mode straight|centerStraight|arc (center,start,end and cw) + width. polygon center in pts, sides/radius/rotation radians. All direct pts entities accept anchors:[{point:0,kind:coincident}] for the origin, coincident + targetEntity,targetPoint for an existing point, or fixed. For midpoint (line/arc), pointOnLine or pointOnCircle specify targetEntity. For rect corner inputs (center mode: point:1), pointOnLine without targetEntity anchors the origin to a generated edge through the origin and the input corner. Numeric $1 etc reference earlier entities. Simple entities also accept inferred[] referencing __new__. tangentArc or normalArc needs just pts:[{x,y}] for the end. Starts at the previous end, or supply from:{entity:$1,point:1}. reverse:true selects the other sweep.",
		Required: []string{"action"},
		Optional: map[string]any{"plane": "top|front|right|left", "attach": "top|...", "faceTopoId": "string", "sketchId": "string", "entities": "object[]",
			"action":         mcpSketchActions,
			"add_text":       "params.text accepts text, height, pos and curveId. Use the ID of a construction line, arc, circle, ellipse, elliptic arc or spline as the baseline.",
			"convert":        "Project a model edge or face, including off-plane sources. Use the full edgeTopoId from inspect edges (including any branch suffix), optional edgeEndpoint:start|end for one vertex, or faceTopoId for a face boundary. To rebind, use one entityIds entry, edgeTopoId and optional edgeEndpoint to choose the point or the first end of a bounded curve. For existing sketches in build_part use edit with sketchId, rebind, then finish in the same batch.",
			"add_dimension":  "dimension.modelRefs accepts up to two {id,edge:{topoId,endpoint?}} aliases referenced by dimension.refs or dimension.a/b. New sources become linked construction geometry in the same edit. Set dimension.reference:true for fixed sources.",
			"modelEdge":      "For a sketch anchor or inferred contact, supply {topoId,endpoint?} instead of a sketch target. For add_relation, set relation.modelEdge and use relation.modelEntity as the alias in refs or point operands. A new linked construction source and its relation are committed together.",
			"mirror":         "Active sketch. entityIds and axisId (line or centerline) accept IDs or $1/$last. copy defaults to true.",
			"repair_profile": "Active sketch only. params:{preview:true,gapTolerance:0.1} in mm (0.0001,1]. Joins unique gaps and makes free exact duplicates construction geometry. Omit preview to commit.",
			"move":           "params:{entityId,pointIndex,point:[x,y],preview:true,contacts:[{kind:horizontal|vertical}]} for a line endpoint. diagnose returns conflictGroups and local mobility (direction is a tangent)."},
		Example: `{"action":"begin","plane":"top"}`,
	},
	// Inline profiles
	"rect": {
		Tool:     "profile",
		Kind:     "rect",
		Summary:  "2D rectangle profile (optionally rounded via cornerRadius).",
		Required: []string{"kind", "width+height (or a+b or x1,y1,x2,y2)"},
		Optional: map[string]any{"center": "[u,v]", "cornerRadius": "number", "holes": "profile[]"},
		Example:  `{"kind":"rect","center":[0,0],"width":60,"height":40,"cornerRadius":4}`,
	},
	"circle": {
		Tool:     "profile",
		Kind:     "circle",
		Summary:  "2D circle profile.",
		Required: []string{"kind", "radius|diameter"},
		Optional: map[string]any{"center": "[u,v]", "holes": "profile[]"},
		Example:  `{"kind":"circle","center":[0,0],"radius":15}`,
	},
	"slot": {
		Tool:     "profile",
		Kind:     "slot",
		Summary:  "2D straight stadium slot profile.",
		Required: []string{"kind", "width", "length (or a+b)"},
		Optional: map[string]any{"center": "[u,v]", "angleDeg": "number"},
		Example:  `{"kind":"slot","center":[0,0],"width":10,"length":32,"angleDeg":0}`,
	},
	"polygon": {
		Tool:     "profile",
		Kind:     "polygon",
		Summary:  "2D regular polygon profile (3..40 sides).",
		Required: []string{"kind", "radius|diameter"},
		Optional: map[string]any{"center": "[u,v]", "sides": "int (default 6)", "inscribed": "bool"},
		Example:  `{"kind":"polygon","center":[0,0],"radius":15,"sides":6}`,
	},
	"conic": {
		Tool: "profile", Kind: "conic",
		Summary:  "A rational quadratic and its closing line. Extrude or revolve, no holes, thin walls or draft.",
		Required: []string{"kind", "points (start, end, tangent intersection)"},
		Optional: map[string]any{"rho": "0.01 < rho < 0.99. Default 0.5"},
		Example:  `{"kind":"conic","points":[[5,5],[45,5],[25,30]],"rho":0.65}`,
	},
	"parabola": {
		Tool: "profile", Kind: "parabola",
		Summary:  "A parabola closed by its chord for extrusion or revolution. Both endpoints must lie on the curve.",
		Required: []string{"kind", "points (focus, vertex, start, end)"},
		Example:  `{"kind":"parabola","points":[[0,10],[0,0],[-10,2.5],[10,2.5]]}`,
	},
	"partial_ellipse": {
		Tool: "profile", Kind: "partial_ellipse",
		Summary:  "Elliptical arc and closing chord for extrusion or revolution, no holes.",
		Required: []string{"kind", "rx", "ry", "endAngleDeg"},
		Optional: map[string]any{"center": "[u,v]", "angleDeg": "axis rotation", "startAngleDeg": "default 0", "cw": "clockwise"},
		Example:  `{"kind":"partial_ellipse","rx":18,"ry":10,"endAngleDeg":180}`,
	},
	"centerpoint_arc_slot": {
		Tool: "profile", Kind: "centerpoint_arc_slot",
		Summary:  "An arc slot with semicircular ends for extrusion or revolution. Width must be less than twice the centerline radius.",
		Required: []string{"kind", "radius", "width", "endAngleDeg"},
		Optional: map[string]any{"center": "[u,v]", "startAngleDeg": "default 0", "cw": "clockwise"},
		Example:  `{"kind":"centerpoint_arc_slot","radius":16,"width":6,"endAngleDeg":117}`,
	},
	"ellipse": {
		Tool:     "profile",
		Kind:     "ellipse",
		Summary:  "Complete 2D ellipse for cuts, solids, planar fills and sweeps. Supports mixed holes.",
		Required: []string{"kind", "rx+ry (or width+height)"},
		Optional: map[string]any{"center": "[u,v]", "angleDeg": "rotation in degrees", "holes": "closed profiles strictly inside the outer ring"},
		Example:  `{"kind":"ellipse","center":[0,0],"rx":25,"ry":12,"angleDeg":30,"holes":[{"kind":"circle","radius":6}]}`,
	},
	"polyline": {
		Tool:     "profile",
		Kind:     "polyline",
		Summary:  "2D polyline/polygon from vertex list.",
		Required: []string{"kind", "points"},
		Optional: map[string]any{"closed": "bool (default true if >=3 pts)"},
		Example:  `{"kind":"polyline","points":[[0,0],[40,0],[40,20],[15,20],[15,40],[0,40]],"closed":true}`,
	},
	"spline": {
		Tool:     "profile",
		Kind:     "spline",
		Summary:  "2D smooth spline through points.",
		Required: []string{"kind", "points"},
		Optional: map[string]any{"closed": "bool"},
		Example:  `{"kind":"spline","points":[[0,0],[15,10],[30,0],[15,-10]],"closed":true}`,
	},
	"crescent": {
		Tool: "profile", Kind: "crescent",
		Summary:  "Disk a minus disk b, bounded by one convex and one concave arc.",
		Required: []string{"kind", "a", "b", "radius"},
		Optional: map[string]any{"radius2": "radius at b, defaults to radius", "holes": "enclosed profiles, circles only for exact draft"},
		Notes:    "a and b are [x,y] centres. Swap a/b and their radii to keep the opposite side. Need two distinct crossings throughout the taper. Use one or two finite directions, or one planar stop. The bore and notch must remain clear. For sketch action add_entities with pts, use [centreA,centreB,crossing] as {x,y} objects, with optional dimensions radius and radius2.",
		Example:  `{"kind":"crescent","a":[-6,0],"b":[6,0],"radius":10,"holes":[{"kind":"circle","center":[-10,0],"radius":2}]}`,
	},
	"lens": {
		Tool:     "profile",
		Kind:     "lens",
		Summary:  "Closed intersection of two disks with two distinct crossings.",
		Required: []string{"kind", "a", "b", "radius"},
		Optional: map[string]any{"radius2": "radius at b, defaults to radius", "holes": "profile[]"},
		Notes:    "a and b are [x,y] centres. Use draft with circular holes. Choose two finite sides or one planar stop (upToSurface, offsetFromSurface or upToNext). End planes may be inclined if the complete section clears the sketch. Each circular hole must stay open and clear the walls and other holes for its local depth.",
		Example:  `{"kind":"lens","a":[-6,0],"b":[6,0],"radius":10}`,
	},
	"chain": {
		Tool:     "profile",
		Kind:     "chain",
		Summary:  "Closed contour composed of connected line/arc/polyline/spline segments.",
		Required: []string{"kind", "segments (len>=2)"},
		Optional: map[string]any{"holes": "profile[]"},
		Example:  `{"kind":"chain","segments":[{"kind":"line","a":[0,0],"b":[30,0]},{"kind":"line","a":[30,0],"b":[30,20]},{"kind":"line","a":[30,20],"b":[0,20]},{"kind":"line","a":[0,20],"b":[0,0]}]}`,
	},
}

func lookupKindSchema(kind string) (mcpKindSchema, bool) {
	k := strings.TrimSpace(kind)
	switch strings.ToLower(k) {
	case "compare_revision":
		k = "compare"
	case "check_manufacturability":
		k = "manufacturability"
	case "assembly_pattern":
		k = "assembly"
	case "add_dimension", "auto_balloon", "add_bom":
		k = "drawing"
	}
	if k == "" {
		return mcpKindSchema{}, false
	}
	if s, ok := mcpSchemaRegistry[k]; ok {
		return s, true
	}
	kl := strings.ToLower(k)
	if s, ok := mcpSchemaRegistry[kl]; ok {
		return s, true
	}
	for key, s := range mcpSchemaRegistry {
		if strings.ToLower(key) == kl {
			return s, true
		}
	}
	return mcpKindSchema{}, false
}

func schemaIndexPayload() map[string]any {
	prims := []string{"box", "cylinder", "cone", "sphere", "torus", "prism", "tube"}
	profs := []string{"rect", "circle", "lens", "crescent", "slot", "polygon", "ellipse", "polyline", "spline", "chain"}
	return map[string]any{
		"usage":      "Call inspect(what=\"schema\", kind=\"<name>\") or read resource opensolid://schema/<name>.",
		"primitives": prims,
		"features":   mcpFeatureKinds,
		"profiles":   profs,
		"inspection": []string{"flat", "wall", "measure", "views", "section_view", "pick", "ray", "holes", "compare", "validate_part", "manufacturability", "select", "surfaces", "materials", "loop", "tangent", "motion_study", "cam_curve", "linear_travel", "clearance", "interference", "cut_list", "weldment_profiles"},
		"workflows":  []string{"workspace", "build_part", "sketch", "sketches", "move", "select_chain", "set_kernel", "history", "edge_point", "reference_plane", "reference_axis", "repair_references", "diagnose", "design", "configure", "design_intent", "assembly", "generate_bom", "drawing", "refresh_bom", "validate_drawing", "export", "render", "sldprt", "sldasm", "slddrw"},
		"helpers": map[string]string{
			"attach":     `"top"|"bottom"|"front"|"back"|"left"|"right" or {"face":"top","featureId":"$last"}`,
			"worldBox":   `{"kind":"box","worldCenter":[0,6,0],"size3":[100,12,60]} or {"kind":"box","min":[-50,0,-30],"max":[50,12,30]}`,
			"worldCyl":   `{"kind":"cylinder","from":[0,0,0],"to":[0,30,0],"radius":10}`,
			"boltCircle": `{"center":[0,0],"diameter":60,"count":6,"startAngleDeg":0}`,
			"rectGrid":   `{"center":[0,0],"dx":70,"dy":50,"nx":2,"ny":2}`,
		},
	}
}

// appendDecodeWarningsToError appends unknown-field decode diagnostics to an
// error message so typos that caused a missing-field or validation failure are
// never silently dropped.
func appendDecodeWarningsToError(msg string, warns []string) string {
	if len(warns) == 0 {
		return msg
	}
	return msg + "\nWarnings: " + strings.Join(warns, "; ")
}

func sketchActionExample(action string) string {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "move", "select_chain":
		return mcpSchemaRegistry[action].Example
	case "add_entities":
		return `{"action":"add_entities","entities":[{"kind":"rect","width":60,"height":40}]}`
	case "add_text":
		return `{"action":"add_text","params":{"text":{"text":"I I","height":5,"curveId":"e1"}}}`
	case "add_relation":
		return `{"action":"add_relation","relation":{"kind":"horizontal","refs":["e1"]}}`
	case "add_dimension":
		return `{"action":"add_dimension","dimension":{"kind":"distance","refs":["e1"],"value":50}}`
	case "update_dimension":
		return `{"action":"update_dimension","dimensionId":"c1","value":60}`
	case "repair_profile":
		return `{"action":"repair_profile","params":{"preview":true,"gapTolerance":0.1}}`
	case "fillet":
		return `{"action":"fillet","idA":"e1","idB":"e2","radius":5}`
	case "chamfer":
		return `{"action":"chamfer","idA":"e1","idB":"e2","d1":3}`
	case "offset":
		return `{"action":"offset","entityIds":["e1"],"distance":5}`
	case "mirror":
		return `{"action":"mirror","entityIds":["e1"],"axisId":"e2","copy":true}`
	case "trim":
		return `{"action":"trim","trail":[[10,0],[10,5]]}`
	case "pattern":
		return `{"action":"pattern","entityIds":["e1"],"dir1":[1,0],"count1":3,"spacing1":20}`
	case "edit", "delete", "check_profile", "reattach":
		return fmt.Sprintf(`{"action":"%s","sketchId":"sk1"}`, strings.ToLower(strings.TrimSpace(action)))
	case "begin_3d", "finish_3d", "cancel_3d":
		return fmt.Sprintf(`{"action":"%s"}`, strings.ToLower(strings.TrimSpace(action)))
	case "edit_3d", "delete_3d":
		return fmt.Sprintf(`{"action":"%s","sketchId":"sk3d_1"}`, strings.ToLower(strings.TrimSpace(action)))
	case "add_entities_3d":
		return `{"action":"add_entities_3d","entities3d":[{"kind":"3d_line","pts":[{"x":0,"y":0,"z":0},{"x":20,"y":0,"z":0}]}]}`
	case "add_constraint_3d":
		return `{"action":"add_constraint_3d","constraint3d":{"kind":"along_x","entityIds":["e1"]}}`
	case "update_dimension_3d":
		return `{"action":"update_dimension_3d","dimensionId":"c1","value":25}`
	case "delete_constraint_3d":
		return `{"action":"delete_constraint_3d","constraintId":"c1"}`
	default:
		return `{"action":"begin","plane":"top"}`
	}
}

// formatGuidanceErrorLocked enriches a modeling validation or topology error
// with a compact just-in-time minimal valid JSON example and live candidate
// topology hints (zero overhead on successful calls).
func formatGuidanceErrorLocked(t *docTab, tool, kind string, err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	var hints []string

	lower := strings.ToLower(msg)
	if t != nil && t.partBuild != nil {
		if strings.Contains(lower, "edge") && (strings.Contains(lower, "no edges") || strings.Contains(lower, "not found")) {
			hints = append(hints, "Valid edgeFilter: all|convex|concave|top|bottom|front|back|left|right|vertical.")
			if ids := sampleEdgeTopoIDs(t.partBuild, 4); len(ids) > 0 {
				hints = append(hints, "Sample edgeTopoIds: "+strings.Join(ids, ", "))
			}
		} else if strings.Contains(lower, "face") && (strings.Contains(lower, "no faces") || strings.Contains(lower, "not found") || strings.Contains(lower, "attach")) {
			hints = append(hints, "Valid faceFilter/attach: top|bottom|front|back|left|right|side.")
			if ids := samplePlanarFaceTopoIDs(t.partBuild, 4); len(ids) > 0 {
				hints = append(hints, "Sample faceTopoIds: "+strings.Join(ids, ", "))
			}
		}
		if strings.Contains(lower, "does not intersect") || strings.Contains(lower, "does not touch") || strings.Contains(lower, "removed 0 volume") || strings.Contains(msg, "未切到实体") {
			if b := computeBodiesBounds(t.partBuild.Bodies); b != nil {
				hints = append(hints, fmt.Sprintf("Current bounds: min=%v max=%v", b.Min, b.Max))
			}
		}
	}

	if tool == "sketch" {
		hints = append(hints, "Example: "+sketchActionExample(kind))
	} else if s, ok := lookupKindSchema(kind); ok {
		hints = append(hints, "Example: "+s.Example)
	} else if tool == "create_primitive" {
		hints = append(hints, `Example: {"kind":"box","plane":"top","width":80,"height":50,"depth":10}`)
	} else if tool == "create_feature" {
		hints = append(hints, `Tip: call inspect(what="schema", kind="<feature>") for exact parameters.`)
	}

	if len(hints) == 0 {
		return msg
	}
	return msg + "\n" + strings.Join(hints, "\n")
}

func sampleEdgeTopoIDs(build *cad.BuildResult, maxCount int) []string {
	if build == nil || maxCount <= 0 {
		return nil
	}
	var out []string
	for _, tess := range build.BodyTess {
		if tess == nil {
			continue
		}
		for _, eg := range tess.EdgeGroups {
			if eg.ID == "" {
				continue
			}
			out = append(out, string(eg.ID))
			if len(out) >= maxCount {
				return out
			}
		}
	}
	return out
}

func samplePlanarFaceTopoIDs(build *cad.BuildResult, maxCount int) []string {
	if build == nil || maxCount <= 0 {
		return nil
	}
	var out []string
	for _, tess := range build.BodyTess {
		if tess == nil {
			continue
		}
		for _, fg := range tess.FaceGroups {
			if fg.ID == "" || !fg.Planar {
				continue
			}
			out = append(out, string(fg.ID))
			if len(out) >= maxCount {
				return out
			}
		}
	}
	return out
}

// --- Geometric Self-Check Guard Helpers ---

type partMutationBaseline struct {
	build     *cad.BuildResult
	volume    float64
	bodyCount int
	edges     cad.EdgeHealth
}

func capturePartBaselineLocked(t *docTab) partMutationBaseline {
	if t == nil || t.partBuild == nil {
		return partMutationBaseline{}
	}
	return partMutationBaseline{
		build:     t.partBuild,
		volume:    t.partBuild.Volume,
		bodyCount: len(t.partBuild.Bodies),
		edges:     t.partBuild.MeshEdgeHealth(),
	}
}

// A faceted boolean can tear at a circular cutter, particularly when
// several instances meet the same cap. In that case try the analytic
// prefix before deciding if a strict operation must roll back. A valid
// solid alone is insufficient: its output mesh must also pass incidence.
func guardPartChange(t *docTab, base partMutationBaseline, op string, merge bool) (float64, []string) {
	b := t.partBuild
	if b != nil && len(b.Bodies) == 1 && b.MeshEdgeHealth().OpenEdges > 0 && exchange.Available() {
		_ = exchange.ActivatePart(t.partDoc, b, base.build)
	}
	return evaluateGeometricGuard(base, b, op, merge)
}

// evaluateGeometricGuard compares pre/post build metrics and returns
// high-SNR anomaly warnings (empty cut, detached merge body) plus deltaVolume.
func evaluateGeometricGuard(base partMutationBaseline, after *cad.BuildResult, op string, merge bool) (deltaVol float64, anomalies []string) {
	afterVol := 0.0
	afterBodies := 0
	if after != nil {
		afterVol = after.Volume
		afterBodies = len(after.Bodies)
	}
	beforeVol := base.volume
	if base.build.HasNativeSolid() && after.HasNativeSolid() {
		beforeVol, afterVol = base.build.ReportedVolume(), after.ReportedVolume()
	}
	deltaVol = round4(afterVol - beforeVol)

	if op == "cut" && base.bodyCount > 0 && absFloat(afterVol-beforeVol) < 1e-4 {
		anomalies = append(anomalies, "cut removed 0 volume: profile does not intersect solid")
	}
	if op == "boss" && merge && base.bodyCount > 0 && afterBodies > base.bodyCount {
		anomalies = append(anomalies, fmt.Sprintf("merge=true but bodyCount increased (%d->%d): new geometry does not touch existing solid", base.bodyCount, afterBodies))
	}
	health := after.MeshEdgeHealth()
	if health.OpenEdges > base.edges.OpenEdges {
		anomalies = append(anomalies, fmt.Sprintf("mesh has %d open edges. Check profile overlap and cut depth", health.OpenEdges))
	}
	if health.NonManifoldEdges > base.edges.NonManifoldEdges {
		anomalies = append(anomalies, fmt.Sprintf("mesh has %d non-manifold edges near %v mm (XYZ). Check for zero-thickness contact or a gap. Extend the profile into the adjoining solid", health.NonManifoldEdges, vec3Arr(health.FirstNonManifold)))
	}
	return deltaVol, anomalies
}

func absFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// --- URL ?profile=... Tool Filtering & Enriched Core Schemas ---

func (a *mcpAdapter) filterToolsByProfile(ctx context.Context, tools []mcp.Tool) []mcp.Tool {
	profile := mcp.ToolProfileFromContext(ctx)
	if profile == "" || profile == "full" || profile == "all" {
		return tools
	}

	var allowed map[string]bool
	enrichPart := false
	switch profile {
	case "part":
		allowed = map[string]bool{
			"workspace": true, "inspect": true, "create_primitive": true,
			"create_feature": true, "build_part": true, "manage_feature": true,
			"ref_geom": true, "sketch": true, "export": true,
		}
		enrichPart = true
	case "text", "no_vision":
		allowed = map[string]bool{
			"workspace": true, "inspect": true, "create_primitive": true,
			"create_feature": true, "build_part": true, "manage_feature": true, "sketch": true,
		}
	case "part_lite", "basic", "compact":
		allowed = map[string]bool{
			"workspace": true, "inspect": true, "create_primitive": true,
			"create_feature": true, "build_part": true, "manage_feature": true,
		}
		enrichPart = true
	case "assembly":
		allowed = map[string]bool{
			"workspace": true, "inspect": true, "create_primitive": true,
			"create_feature": true, "build_part": true, "manage_feature": true,
			"ref_geom": true, "sketch": true, "export": true, "assembly": true,
		}
	case "drawing":
		allowed = map[string]bool{
			"workspace": true, "inspect": true, "create_primitive": true,
			"create_feature": true, "build_part": true, "manage_feature": true,
			"ref_geom": true, "sketch": true, "export": true, "drawing": true,
		}
	default:
		return tools
	}

	enriched := make([]mcp.Tool, 0, len(tools))
	for _, t := range tools {
		if !allowed[t.Name] {
			continue
		}
		if enrichPart {
			t = enrichToolForPartProfile(t)
		} else if textToolProfile(ctx) {
			t = textProfileTool(t)
		}
		enriched = append(enriched, t)
	}
	return enriched
}

func textToolProfile(ctx context.Context) bool {
	profile := mcp.ToolProfileFromContext(ctx)
	return profile == "text" || profile == "no_vision"
}

// Text-only clients can use the same endpoint and tool names. Keep the
// declaration small and make the probe format explicit for strict clients.
func textProfileTool(t mcp.Tool) mcp.Tool {
	if t.Name != "inspect" {
		// Allow strict clients to replay picks, trial builds and edits with
		// guards. Cloning keeps the registered schemas shared by other sessions
		// unchanged.
		switch t.Name {
		case "workspace":
			t.Description = "Files/tabs, references. SOLIDWORKS reportOnly, SLDASM useCachedMeshes."
			t.InputSchema = maps.Clone(t.InputSchema)
			props := maps.Clone(t.InputSchema["properties"].(map[string]any))
			props["action"] = map[string]any{"enum": workspaceActions(false)}
			t.InputSchema["properties"] = props
		case "create_primitive", "build_part", "sketch":
			t.InputSchema = maps.Clone(t.InputSchema)
			props := maps.Clone(t.InputSchema["properties"].(map[string]any))
			props["docId"] = map[string]any{"type": "string"}
			props["ifRevision"] = map[string]any{"type": "integer"}
			if t.Name == "create_primitive" {
				props["bodyIndex"] = map[string]any{"type": "integer"}
			}
			t.InputSchema["properties"] = props
		}
		switch t.Name {
		case "create_primitive":
			t.Description = "Top box mm (width X,height Z,depth +Y). op=cut,attach=top,strict=true."
		case "create_feature":
			t.Description = "inspect schema, extras in params"
		case "sketch":
			t.Description = "move params {entityId:$1,pointIndex,point:[x,y],preview:true}. schema(sketch)."
		case "build_part":
			t.Description = "dryRun inspect.what=views|surfaces|exact|compare|validate_part. Replay commitGuard."
		}
		return t
	}
	num := map[string]any{"type": "number"}
	vec := map[string]any{"type": "array", "items": num}
	t.Description = "summary → nextInspect. pick(view,probes [[u,v]]) or ray(origin,direction,layers 1..8), at [v] mm. sketches(sketchId), edges(id,loop|tangent), schema(kind)."
	t.InputSchema = map[string]any{
		"type": "object", "required": []string{"what"},
		"properties": map[string]any{
			"what": map[string]any{"type": "string", "enum": []string{"summary", "rebuild", "views", "section_view", "pick", "ray", "holes", "compare", "select", "schema", "check", "mass", "features", "surfaces", "sketches", "faces", "edges", "profile", "measure", "exact", "references", "runtime", "design", "validate_part", "manufacturability", "flat", "wall", "cut_list", "weldment_profiles"}},
			"view": map[string]any{"type": "string", "enum": []string{"front", "top", "side", "left", "right", "bottom", "back"}},
			"kind": map[string]any{"type": "string"}, "id": map[string]any{"type": "string"},
			"at": vec, "probes": map[string]any{"type": "array", "items": vec}, "layers": map[string]any{"type": "integer"},
			"mapWidth":  map[string]any{"type": "integer", "description": "0..64, 0 no map"},
			"start":     map[string]any{"type": "integer", "minimum": 0},
			"featureId": map[string]any{"type": "string"}, "sketchId": map[string]any{"type": "string"},
			"planarOnly": map[string]any{"type": "boolean"},
			"bodyIndex":  map[string]any{"type": "integer", "description": "0-based"},
			"limit":      map[string]any{"type": "integer"}, "normal": vec, "origin": vec, "direction": vec,
			"offset": map[string]any{"type": "number", "description": "cut depth (mm)"},
			"docId":  map[string]any{"type": "string"}, "ifRevision": map[string]any{"type": "integer"},
			"params": map[string]any{"type": "object"},
		},
	}
	return t
}

func enrichToolForPartProfile(t mcp.Tool) mcp.Tool {
	strDesc := func(d string) map[string]any { return map[string]any{"type": "string", "description": d} }
	numDesc := func(d string) map[string]any { return map[string]any{"type": "number", "description": d} }
	boolDesc := func(d string) map[string]any { return map[string]any{"type": "boolean", "description": d} }
	vecDesc := func(d string) map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"type": "number"}, "description": d}
	}
	objDesc := func(d string) map[string]any { return map[string]any{"type": "object", "description": d} }

	switch t.Name {
	case "create_primitive":
		t.Description = "Place by face or XYZ."
		t.InputSchema = map[string]any{
			"type":     "object",
			"required": []string{"kind"},
			"properties": map[string]any{
				"kind":         map[string]any{"type": "string", "enum": []string{"box", "cylinder", "cone", "sphere", "torus", "prism", "tube"}},
				"op":           map[string]any{"type": "string", "enum": []string{"boss", "cut"}, "description": "cut points into attached face"},
				"plane":        strDesc("top|front|right|left"),
				"attach":       map[string]any{"description": `"top"|"bottom"|"front"|"back"|"left"|"right" or {"face","featureId"}`},
				"faceTopoId":   map[string]any{"type": "string"},
				"offset":       numDesc("Normal offset (mm)"),
				"center":       vecDesc("2D [u,v]"),
				"worldCenter":  vecDesc("box/sphere/torus XYZ"),
				"normal":       vecDesc("torus axis"),
				"size3":        vecDesc("box [dx,dy,dz]"),
				"min":          vecDesc("box XYZ"),
				"max":          vecDesc("box XYZ"),
				"from":         vecDesc("start XYZ"),
				"to":           vecDesc("end XYZ"),
				"width":        numDesc("Box u-width"),
				"height":       numDesc("Box v-height / cone height"),
				"depth":        map[string]any{"type": "number"},
				"cornerRadius": map[string]any{"type": "number"},
				"radius":       map[string]any{"type": "number"},
				"diameter":     map[string]any{"type": "number"},
				"majorRadius":  numDesc("Torus centerline radius"),
				"outerRadius":  map[string]any{"type": "number"},
				"innerRadius":  map[string]any{"type": "number"},
				"wall":         map[string]any{"type": "number"},
				"sides":        map[string]any{"type": "integer", "description": "Prism sides (3..40)"},
				"midplane":     boolDesc("Symmetric extrude"),
				"merge":        map[string]any{"type": "boolean"},
				"strict":       boolDesc("Check volume"),
				"requireExact": map[string]any{"type": "boolean"},
				"name":         map[string]any{"type": "string"},
			},
		}
	case "create_feature":
		t.Description = "Help via inspect schema."
		t.InputSchema = map[string]any{
			"type":     "object",
			"required": []string{"kind"},
			"properties": map[string]any{
				"kind":             map[string]any{"type": "string", "enum": mcpFeatureKinds},
				"op":               map[string]any{"type": "string", "enum": []string{"boss", "cut", "surface"}},
				"plane":            strDesc("top|front|right|left"),
				"attach":           map[string]any{"description": `"top"|"bottom"|"front"|"back"|"left"|"right" or {"face","featureId"}`},
				"faceTopoId":       map[string]any{"type": "string"},
				"offset":           map[string]any{"type": "number"},
				"sketchId":         map[string]any{"type": "string"},
				"contourIds":       map[string]any{"type": "array", "items": strDesc("ID or inner/outer")},
				"contourPoints":    map[string]any{"type": "array", "minItems": 1, "maxItems": 2048, "items": map[string]any{"type": "array", "minItems": 2, "maxItems": 2, "items": map[string]any{"type": "number"}}},
				"regions":          map[string]any{"type": "array", "minItems": 1, "maxItems": 128, "items": objDesc("Profile with optional holes")},
				"profileSketchIds": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"profile":          objDesc("2D profile"),
				"profiles":         map[string]any{"type": "array", "items": map[string]any{"type": "object"}, "description": "Loft sections"},
				"depth":            map[string]any{"type": "number"},
				"through":          boolDesc("Through-all cut/hole"),
				"diameter":         map[string]any{"type": "number"},
				"standard":         strDesc("ISO|ANSI"),
				"size":             strDesc("Hole size e.g. M6"),
				"holeType":         map[string]any{"type": "string", "enum": []string{"hole", "counterbore", "countersink", "tap"}},
				"center":           vecDesc("2D [u,v] hole/profile center"),
				"points":           map[string]any{"type": "array", "items": map[string]any{"type": "array", "items": map[string]any{"type": "number"}}, "description": "2D [[u,v],...]"},
				"boltCircle":       objDesc("{center,diameter,count,startAngleDeg}"),
				"rectGrid":         objDesc("{center,dx,dy,nx,ny}"),
				"radius":           map[string]any{"type": "number"},
				"distance":         map[string]any{"type": "number"},
				"thickness":        numDesc("Shell/rib wall"),
				"edgeFilter":       map[string]any{"type": "string", "enum": []string{"all", "convex", "concave", "top", "bottom", "front", "back", "left", "right", "vertical"}},
				"faceFilter":       map[string]any{"type": "string", "enum": []string{"top", "bottom", "front", "back", "left", "right", "side"}},
				"edgeTopoIds":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"faceTopoIds":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"axis":             strDesc("x|y|z"),
				"angle":            numDesc("Angle deg"),
				"merge":            map[string]any{"type": "boolean"},
				"strict":           boolDesc("Check volume"),
				"requireExact":     map[string]any{"type": "boolean"},
				"name":             map[string]any{"type": "string"},
				"params":           objDesc("Extra options"),
			},
		}
	case "ref_geom":
		t.InputSchema = maps.Clone(t.InputSchema)
		props := maps.Clone(t.InputSchema["properties"].(map[string]any))
		props["materialId"] = map[string]any{"type": "string"}
		props["bodyId"] = map[string]any{"type": "string"}
		props["docId"] = map[string]any{"type": "string"}
		props["ifRevision"] = map[string]any{"type": "integer"}
		t.InputSchema["properties"] = props
	case "inspect":
		t.Description = "views, section_view, snapshot or schema by kind."
		if props, ok := t.InputSchema["properties"].(map[string]any); ok {
			cp := make(map[string]any, len(props)+1)
			for k, v := range props {
				cp[k] = v
			}
			cp["kind"] = strDesc("what=schema lookup (box, hole, views, ...)")
			cp["at"] = vecDesc("v rows")
			cp["category"] = map[string]any{"type": "string"}
			cp["probes"] = map[string]any{"type": "array", "items": vecDesc("[u,v]")}
			cp["mapWidth"] = map[string]any{"type": "integer"}
			t.InputSchema = map[string]any{
				"type":       "object",
				"required":   []string{"what"},
				"properties": cp,
			}
		}
	}
	return t
}

func allSchemaKinds() []string {
	keys := make([]string, 0, len(mcpSchemaRegistry))
	for k := range mcpSchemaRegistry {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
