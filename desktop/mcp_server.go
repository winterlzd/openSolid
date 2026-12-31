package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

const (
	mcpServerVersion = "3.6.0"

	mcpResourceWorkspace = "opensolid://workspace"
	mcpResourceActiveDoc = "opensolid://document/active"
	mcpResourceTopology  = "opensolid://document/active/topology"
)

// mcpAdapter bridges openSolid's *Solid service to the MCP protocol server.
type mcpAdapter struct {
	svc *Solid
	srv *mcp.Server
}

// newMCPServer constructs an MCP server wired to svc with all openSolid tools,
// resources, and prompts registered.
func newMCPServer(svc *Solid) *mcp.Server {
	srv := mcp.NewServer(mcp.ServerInfo{
		Name:    "openSolid",
		Version: mcpServerVersion,
	})
	srv.SetInstructions(
		"openSolid (mm,Y-up). Planes (u,v)/normal: front=(+X,+Y)/+Z, top=(+X,-Z)/+Y, right=(-Z,+Y)/+X, left=(+Z,+Y)/-X. " +
			"Top box width=u height=v depth=normal; cylinder/cones depth. " +
			"Start with inspect what=summary. On home use workspace new/open first. Then inspect what=schema kind=index or an action. Use params for extra fields. " +
			"build_part ops primitive|feature|sketch|configure|design_intent|ref_geom|pmi|manage_feature ($op1,$last). Try dryRun with inspect.what=validate_part and requireExact:true. Commit only after ok using commitGuard. " +
			"Check views, pick, section_view, snapshot, holes, exact, manufacturability. Inspect surfaces seams/internalSeams/fitBlocks/sheetBatches/trimSupportCounts/axialBranchCounts/periodicBranchCounts/periodicVBranchCounts/windingBranchCounts/phaseTurnCounts/axialTurnCounts/stationOrder/nativeEdgeGapsMM/periodicFragmentCounts/splitSupportCounts/supportKnotCounts/speedRemapped. Solid edges: surfaceNurbs net.trimChains, keep branch IDs. Closed pairs: check periodicChartsBVH and two boundaryLoops. Use inspect compare params.undoSteps. Preview repair_references. " +
			"docId/ifRevision guard the active tab. Switch first. Save increments revision, reuse its response. Assembly/drawing edits use docId and revision. " +
			"For fits use inspect measure with two cylindrical face refs and requireExact:true. Ray is approximate. Use requireExact:true for interference, mass, generate_bom and auto_balloon. " +
			"Drawing inspect viewId returns circlePicks/rimPicks in paper mm. Use modelDiameter in model mm. Run validate_drawing before PDF. Export step-exact then verify readback.",
	)

	const textGuide = `openSolid CAD, mm, Y up. Start with inspect {"what":"summary"} and reuse nextInspect. ` +
		`UI: inspect {"what":"runtime","kind":"workspace"} for homeUI and visibility, kind="progress" for stage, kind="navigation" for frames. Args: inspect {"what":"schema","kind":"box"} (or sketch, move, views, pick, section_view, build_part, fastener). ` +
		`Top (u,v,depth)=(X,-Z,Y), front=(X,Y,Z). "side" follows settings. ` +
		`Try build_part {"dryRun":true,"ops":[{"type":"primitive","params":{"kind":"box","width":40,"height":20,"depth":8}}],"inspect":{"what":"views","mapWidth":0}}. ` +
		`To commit, repeat ops with commitGuard.docId and ifRevision at top level. Omit dryRun and inspect. ` +
		`Verify using inspect {"what":"pick","view":"top","probes":[[5,2]],"layers":2}. ` +
		`[] materialDepth means void. Merge a planar hit's primitiveParams into create_primitive with kind and sizes. Re-pick after edits.`
	for _, profile := range []string{"text", "no_vision"} {
		srv.SetProfileInstructions(profile, textGuide)
	}

	a := &mcpAdapter{svc: svc, srv: srv}
	srv.SetToolListFilter(a.filterToolsByProfile)
	a.registerTools()
	a.registerResources()
	a.registerPrompts()

	svc.setChangeObserver(func(_ Snapshot) {
		srv.NotifyResourceUpdated(mcpResourceActiveDoc)
		srv.NotifyResourceUpdated(mcpResourceWorkspace)
	})
	return srv
}

func mcpDisabled() bool {
	dis := strings.ToLower(strings.TrimSpace(os.Getenv("OPEN_SOLID_MCP_DISABLED")))
	return dis == "1" || dis == "true" || dis == "yes"
}

// startMCPServer starts the local MCP server unless OPEN_SOLID_MCP_DISABLED is set.
// It returns the server (or nil if disabled/failed to bind) and an idempotent stop function.
func startMCPServer(svc *Solid) (*mcp.Server, func()) {
	if mcpDisabled() {
		log.Print("mcp: disabled via OPEN_SOLID_MCP_DISABLED")
		return nil, func() {}
	}
	addr := strings.TrimSpace(os.Getenv("OPEN_SOLID_MCP_ADDR"))
	if addr == "" {
		addr = mcp.DefaultAddr
	}
	srv := newMCPServer(svc)
	srv.SetLogger(func(format string, args ...any) {
		log.Printf("mcp: "+format, args...)
	})
	if err := srv.Start(addr); err != nil {
		log.Printf("mcp: disabled (%v)", err)
		return nil, func() {}
	}
	log.Printf("mcp: listening on http://%s/mcp (health: http://%s/health)", srv.Addr(), srv.Addr())

	stop := sync.OnceFunc(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			log.Printf("mcp: shutdown error: %v", err)
		}
	})
	return srv, stop
}

// flattenMCPParams merges keys from an optional nested "params" object into
// top-level JSON fields (without overwriting explicit top-level keys) so callers
// may pass action/feature options either top-level or inside "params".
func flattenMCPParams(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return raw
	}
	pRaw, ok := top["params"]
	if !ok || len(pRaw) == 0 {
		return raw
	}
	var nested map[string]json.RawMessage
	if err := json.Unmarshal(pRaw, &nested); err != nil || len(nested) == 0 {
		return raw
	}
	// Preserve a second params layer inside an operation wrapper.
	if inner, ok := nested["params"]; ok {
		var extras map[string]json.RawMessage
		if json.Unmarshal(inner, &extras) == nil {
			for k, v := range extras {
				if _, exists := nested[k]; !exists {
					nested[k] = v
				}
			}
		}
	}
	for k, v := range nested {
		if _, exists := top[k]; !exists {
			top[k] = v
		}
	}
	out, err := json.Marshal(top)
	if err != nil {
		return raw
	}
	return out
}

var mcpFeatureKinds = []string{"extrude", "revolve", "sweep", "pipe", "loft", "boundary", "hole", "fillet", "chamfer", "shell", "draft", "moveFace", "deleteFace", "replaceFace", "rib", "pattern", "circularPattern", "curvePattern", "sketchPattern", "mirror", "scale", "combine", "splitLine", "thread", "dome", "wrap", "splitBody", "moveCopyBody", "deleteKeepBody", "sheet", "plastic", "surfaceExtrude", "surfaceLoft", "surfaceTrim", "surfaceExtend", "surfaceOffset", "surfaceUntrim", "surfaceFill", "surfaceBoundary", "surfaceBlend", "surfaceNurbs", "surfaceKnit", "thicken", "structuralMember", "weldmentTrim", "endCap", "gusset", "weldBead"}

var mcpSketchActions = []string{"begin", "edit", "reattach", "check_profile", "repair_profile", "select_chain", "toggle_construction", "convert", "rebind", "detach", "finish", "cancel", "delete", "add_entities", "move", "add_relation", "add_dimension", "update_dimension", "diagnose", "repair", "fillet", "chamfer", "offset", "mirror", "trim", "pattern", "delete_entities", "add_text", "split", "dynamic_mirror", "transform", "block", "fully_define", "sketch3d"}

func workspaceActions(images bool) []string {
	actions := []string{"status", "settings", "references", "new", "open", "save", "recent", "list_recovery", "recover", "switch", "close", "set_units", "undo", "redo", "rebuild", "force_rebuild", "cancel_rebuild", "set_kernel", "configure", "design_intent"}
	if images {
		return append(actions, "thumbnail")
	}
	return actions
}

func (a *mcpAdapter) registerTools() {
	ro := &mcp.ToolAnnotations{ReadOnlyHint: mcp.BoolPtr(true), OpenWorldHint: mcp.BoolPtr(false)}
	mut := &mcp.ToolAnnotations{DestructiveHint: mcp.BoolPtr(false), OpenWorldHint: mcp.BoolPtr(false)}
	// Tools that can delete or replace user content retain MCP's default
	// destructiveHint=true. Only additive tools opt out explicitly.
	dest := &mcp.ToolAnnotations{OpenWorldHint: mcp.BoolPtr(false)}

	strT := map[string]any{"type": "string"}
	numT := map[string]any{"type": "number"}
	intT := map[string]any{"type": "integer"}
	boolT := map[string]any{"type": "boolean"}
	objT := map[string]any{"type": "object"}
	vecT := map[string]any{"type": "array", "items": numT}
	strArr := map[string]any{"type": "array", "items": strT}
	objArr := map[string]any{"type": "array", "items": objT}

	a.srv.AddTool(mcp.Tool{
		Name:        "workspace",
		Description: "Files/tabs",
		Annotations: dest,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action":     map[string]any{"enum": workspaceActions(true)},
				"title":      strT,
				"docKind":    map[string]any{"enum": []string{"part", "assembly", "drawing", "driveTrain"}},
				"docId":      strT,
				"ifRevision": intT,
				"path":       strT,
				"units":      map[string]any{"enum": []string{"mm", "cm", "m", "in"}},
				"recoveryId": strT,
				"replace":    boolT,
				"params":     objT,
			},
		},
	}, a.handleWorkspace)

	a.srv.AddTool(mcp.Tool{
		Name:        "inspect",
		Description: "Geometry",
		Annotations: ro,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"what"},
			"properties": map[string]any{
				"what":      map[string]any{"enum": []string{"summary", "rebuild", "views", "section_view", "pick", "ray", "holes", "compare", "select", "snapshot", "schema", "runtime", "dependencies", "references", "pmi", "surfaces", "design", "exact", "flat", "wall", "profile", "faces", "edges", "features", "sketches", "sketches3d", "mass", "check", "measure", "section", "hole_standards", "curves", "materials", "draft_analysis", "cut_list", "weldment_profiles", "validate_part", "manufacturability"}},
				"kind":      strT,
				"view":      strT,
				"id":        strT,
				"sketchId":  strT,
				"featureId": strT,
				"frameId":   strT,
				"bodyIndex": intT,
				"normal":    vecT,
				"offset":    numT,
				"origin":    vecT,
				"direction": vecT,
				"angle":     numT,
				"refs":      map[string]any{"type": "array", "items": objT},
				"limit":     intT,
				"params":    objT,
			},
		},
	}, a.handleInspect)

	a.srv.AddTool(mcp.Tool{
		Name:        "create_primitive",
		Description: "Solid/cut",
		Annotations: mut,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"kind"},
			"properties": map[string]any{
				"kind":         map[string]any{"enum": []string{"box", "cylinder", "cone", "sphere", "torus", "prism", "tube"}},
				"op":           map[string]any{"enum": []string{"boss", "cut"}},
				"plane":        strT,
				"attach":       map[string]any{},
				"faceTopoId":   strT,
				"offset":       numT,
				"center":       vecT,
				"width":        numT,
				"height":       numT,
				"depth":        numT,
				"radius":       numT,
				"majorRadius":  numT,
				"merge":        boolT,
				"strict":       boolT,
				"requireExact": boolT,
				"name":         strT,
				"params":       objT,
			},
		},
	}, a.handleCreatePrimitive)

	a.srv.AddTool(mcp.Tool{
		Name:        "create_feature",
		Description: "Feature",
		Annotations: mut,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"kind"},
			"properties": map[string]any{
				"kind":             strT,
				"op":               map[string]any{"enum": []string{"boss", "cut", "surface"}},
				"sketchId":         strT,
				"contourIds":       strArr,
				"contourPoints":    map[string]any{"type": "array", "items": vecT},
				"regions":          objArr,
				"profileSketchIds": strArr,
				"plane":            strT,
				"axis":             strT,
				"attach":           map[string]any{},
				"faceTopoId":       strT,
				"offset":           numT,
				// Draft, secondary dimensions and profile kinds are documented
				// by inspect schema so the default handshake stays compact.
				"profile":        objT,
				"targetVertexId": strT,
				"targetDatumId":  strT,
				"depth":          numT,
				"radius":         numT,
				"distance":       numT,
				"thickness":      numT,
				"edgeTopoIds":    strArr,
				"edgeFilter":     strT,
				"faceTopoIds":    strArr,
				"merge":          boolT,
				"strict":         boolT,
				"requireExact":   boolT,
				"name":           strT,
				"params":         objT,
			},
		},
	}, a.handleCreateFeature)

	a.srv.AddTool(mcp.Tool{
		Name:        "build_part",
		Description: "Batch/preview",
		Annotations: dest, // A batch may delete an existing feature or datum.
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"ops"},
			"properties": map[string]any{
				"newPart": boolT,
				"title":   strT,
				"units":   map[string]any{"enum": []string{"mm", "cm", "m", "in"}},
				"dryRun":  boolT, "inspect": objT,
				"docId": strT, "ifRevision": intT, "referenceGuard": objT,
				"rollbackOnError": boolT,
				"requireExact":    boolT,
				"strict":          boolT,
				"ops":             objArr,
			},
		},
	}, a.handleBuildPart)

	a.srv.AddTool(mcp.Tool{
		Name:        "manage_feature",
		Description: "Edit/repair",
		Annotations: dest,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"docId":      strT,
				"ifRevision": intT,
				"cascade":    boolT,
				"action":     map[string]any{"enum": []string{"get", "update", "pmi", "delete", "suppress", "reorder", "rollback", "repair", "repair_references", "rename", "set_visible", "isolate"}},
				"featureId":  strT,
				"beforeId":   strT,
				"name":       strT,
				"visible":    boolT,
				"kind":       strT,
				"params":     objT,
			},
		},
	}, a.handleManageFeature)

	a.srv.AddTool(mcp.Tool{
		Name:        "ref_geom",
		Description: "Datums/curves",
		Annotations: dest,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action":     map[string]any{"enum": []string{"add_plane", "edit_plane", "add_axis", "edit_axis", "delete_plane", "delete_axis", "point", "frame", "delete_datum", "add_curve", "delete_curve", "set_material", "clear_material"}},
				"id":         strT,
				"name":       strT,
				"kind":       strT,
				"base":       strT,
				"faceTopoId": strT,
				"edgeTopoId": strT,
				"cascade":    boolT,
				"params":     objT,
			},
		},
	}, a.handleRefGeom)

	a.srv.AddTool(mcp.Tool{
		Name:        "sketch",
		Description: "Sketch",
		Annotations: dest,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action":       strT,
				"sketchId":     strT,
				"plane":        strT,
				"faceTopoId":   strT,
				"edgeTopoId":   strT,
				"edgeEndpoint": map[string]any{"enum": []string{"start", "end"}},
				"entities":     objArr,
				"entityIds":    strArr,
				"cascade":      boolT,
				"relation":     objT,
				"dimension":    objT,
				"params":       objT,
			},
		},
	}, a.handleSketch)

	a.srv.AddTool(mcp.Tool{
		Name:        "export",
		Description: "Export",
		Annotations: dest, // Exports can replace an existing destination file.
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"format", "path"},
			"properties": map[string]any{
				"params":   objT,
				"format":   map[string]any{"enum": []string{"render", "design-csv", "cut-csv", "motion-csv", "cam-csv", "pmi-csv", "flat-dxf", "flat-step", "flat-iges", "bend-csv", "step-exact", "iges", "brep", "urdf", "mjcf", "sdf", "usda", "fcstd", "sldprt", "sldasm", "slddrw", "f3d", "step", "stl", "3mf", "obj", "glb", "pdf", "pdf-all", "svg", "dxf"}},
				"path":     strT,
				"frameId":  strT,
				"sketchId": strT,
			},
		},
	}, a.handleExport)

	a.srv.AddTool(mcp.Tool{
		Name:        "assembly",
		Description: "Mate/BOM params.excludeFromBom dragAxis",
		Annotations: dest,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action":      map[string]any{"enum": []string{"create_from_parts", "infer_features", "open_part", "insert", "insert_toolbox", "toolbox_catalog", "refresh", "flexible", "set_configuration", "properties", "remove", "transform", "move", "rotate", "fix", "suppress", "mirror", "replace", "copy_with_mates", "mate", "drive_mate", "motion_study", "cam_curve", "repair_mate", "update_mate", "delete_mate", "pattern", "explode", "assembly_cut", "assembly_hole_series", "delete_assembly_feature", "suppress_assembly_feature", "interference", "linear_travel", "clearance", "hole_alignment", "mass", "inspect", "generate_bom"}},
				"componentId": strT,
				"featureId":   strT,
				"mateId":      strT,
				"mateKind":    strT,
				"name":        strT,
				"sourceDocId": strT,
				"sourcePath":  strT,
				"docId":       strT,
				"revision":    intT,
				"params":      objT,
			},
		},
	}, a.handleAssembly)

	a.srv.AddTool(mcp.Tool{
		Name:        "drawing",
		Description: "Views/BOM backgroundMode includeAnnotations",
		Annotations: dest,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action":      map[string]any{"enum": []string{"create_from_doc", "add_sheet", "switch_sheet", "update_sheet", "standard_3views", "add_view", "move_view", "delete_view", "add_dimension", "reattach_dimension", "move_dimension", "import_pmi", "control", "set_tolerance", "delete_dimension", "add_note", "update_note", "add_bom", "edit_bom", "refresh_bom", "auto_balloon", "auto_centermarks", "auxiliary", "break", "crop", "broken_out", "alt_pos", "tangent", "hatch", "ordinate", "chamfer", "import_items", "add_weld", "add_hole_callout", "add_centerline", "auto_centerlines", "add_hole_table", "add_revision_table", "add_revision_row", "cut_list_table", "delete_annotation", "inspect", "validate_drawing"}},
				"id":          strT,
				"sourceDocId": strT,
				"sheetId":     strT,
				"viewId":      strT,
				"name":        strT,
				"docId":       strT,
				"revision":    intT,
				"params":      objT,
			},
		},
	}, a.handleDrawing)
}

func (a *mcpAdapter) registerResources() {
	a.srv.AddResource(mcp.Resource{
		URI:         mcpResourceWorkspace,
		Name:        "workspace",
		Description: "Open document tabs and active workspace state",
		MimeType:    "application/json",
	}, func(_ context.Context, uri string) (*mcp.ResourceContent, error) {
		return mcp.JSONResourceContent(uri, a.compactWorkspace())
	})

	a.srv.AddResource(mcp.Resource{
		URI:         mcpResourceActiveDoc,
		Name:        "active_document",
		Description: "Compact active document summary (zero raw mesh arrays)",
		MimeType:    "application/json",
	}, func(_ context.Context, uri string) (*mcp.ResourceContent, error) {
		return mcp.JSONResourceContent(uri, a.compactActiveDoc())
	})

	a.srv.AddResource(mcp.Resource{
		URI:         mcpResourceTopology,
		Name:        "active_topology",
		Description: "Compact face and edge topoId descriptors for active part",
		MimeType:    "application/json",
	}, func(_ context.Context, uri string) (*mcp.ResourceContent, error) {
		return mcp.JSONResourceContent(uri, a.compactTopology(50))
	})

	const schemaURIPrefix = "opensolid://schema/"
	a.srv.AddResourceTemplate(mcp.ResourceTemplate{
		URITemplate: "opensolid://schema/{kind}",
		Name:        "kind_schema",
		Description: "On-demand exact parameter schema and minimal JSON example for one primitive/feature/profile kind",
		MimeType:    "application/json",
	}, func(uri string) bool {
		return strings.HasPrefix(uri, schemaURIPrefix) && len(uri) > len(schemaURIPrefix)
	}, func(_ context.Context, uri string) (*mcp.ResourceContent, error) {
		kind := strings.TrimPrefix(uri, schemaURIPrefix)
		if kind == "index" || kind == "all" {
			return mcp.JSONResourceContent(uri, schemaIndexPayload())
		}
		if s, ok := lookupKindSchema(kind); ok {
			return mcp.JSONResourceContent(uri, s)
		}
		return nil, mcp.NewRPCError(mcp.ErrCodeResourceNotFound, fmt.Sprintf("unknown schema kind %q (available: %s)", kind, strings.Join(allSchemaKinds(), ", ")))
	})
}

func (a *mcpAdapter) registerPrompts() {
	a.srv.AddPrompt(mcp.Prompt{
		Name:        "model_part",
		Description: "Parametric modeling guidance for openSolid MCP",
		Arguments: []mcp.PromptArg{
			{Name: "goal", Description: "Part description to model", Required: false},
		},
	}, func(_ context.Context, args map[string]string) (*mcp.PromptResult, error) {
		goal := strings.TrimSpace(args["goal"])
		text := "Model step-by-step in openSolid (mm units, Y-up right-handed planes):\n" +
			"- Plane 2D axes (u,v)->world & extrude normal: Front=(+X,+Y)/+Z, Top=(+X,-Z)/+Y, Right=(-Z,+Y)/+X, Left=(+Z,+Y)/-X.\n" +
			"- Prefer semantic attach:\"top\"|\"front\"|{\"face\":\"top\",\"featureId\":\"$last\"} (auto-flips cuts inward) or world coordinates (box: worldCenter+size3 or min+max; cylinder/tube/cone: from+to) instead of manual plane offset math.\n" +
			"- Use ref_geom point with kind=edge and datum.distance in mm or datum.fraction. Read inspect schema edge_point for endpoint rules. To join two named vertices use ref_geom action=add_axis kind=vertexPair with params.vertexIds in order. See schema reference_axis.\n" +
			"- For linked or editable planes see inspect schema reference_plane. To rename or hide a datum, use manage_feature with its kind and featureId set to the id from inspect references. Extrude to a reference point, plane or frame XY with targetDatumId, including the first boss. For two intersecting disks see inspect schema lens (overlap) or crescent (disk a minus b). Inspect features for axial depth at sketch (u,v) = stopDepth.atOrigin + du*u + dv*v. Only resolved upToVertex stops include targetPoint. Use inspect edges for ellipseArc lengths and named corners, including neutralSection edges between draft bands. Measure center or section normal with mode=center or axis. Use kind=vertex with id to measure a named corner, or ref_geom action=point kind=vertex with datum.refs containing its name. See schema edge_point for length fractions. Read stored links with inspect what=sketches kind=projections. Use sketch rebind with edgeTopoId and edgeEndpoint.\n" +
			"- Use box.cornerRadius for rounded plates, and hole.boltCircle / hole.rectGrid for hole patterns.\n" +
			"- Check deltaVolume, size, and warnings after each call; if unsure of parameters, call inspect(what=\"schema\", kind=\"...\").\n" +
			"- For complex parts, split into 2-3 small stages (base -> cuts/holes -> fillets/chamfers) instead of one huge build_part.\n" +
			"- Record requirements, assumptions and checks with design_intent. Read inspect design for formula keys. Filter by id or $last, pass nextStart as start. Trial changes with inspect what=design kind=preview params.change. Commit via workspace configure with the same change as params, docId and ifRevision. Use requireExact to check each CSV row. Edit radiusA, radiusB and centerDistance together. In build_part use configure parameters such as $op1.z, $rp.offset or $last.endOffset. Preview dryRun with inspect.what=validate_part and inspect.params.requireExact=true. If ok, replay ops with commitGuard. Compare edits with undoSteps=1. Run manufacturability for explicit rules.\n" +
			"- After workspace save use its new revision. For assemblies check mates, exact interference and exact generate_bom. Measure fits with requireExact on the opposed cylindrical faces, since other faces can be in contact.\n" +
			"- Drawing inspect with viewId gives circlePicks and rimPicks. Supply dimension.componentId for overlaps and modelDiameter in model mm. Use auto_balloon with requireExact, then validate_drawing with requireLinkedDimensions, requireInsideFrame and requireBom for assembly drawings. Reopen the native files, check STEP readback and visually review the PDF.\n" +
			"- Verify geometry with inspect(what=check). For text-only models start with inspect(what=views), then request a planar slice or depth probes at the projected centers of suspected holes. Inspect the rows, not just the sampled map.\n" +
			`  {"what":"section_view","view":"front","params":{"at":[0,5]}} or {"what":"views","view":"top","params":{"probes":[[0,0],[10,0]]}}. Use inspect(what=schema,kind=views) for axes. Vision models can request inspect(what=snapshot,view=multi).` + "\n" +
			"Example build_part arguments (rounded plate, boss and six through holes):\n" +
			`{"newPart":true,"strict":true,"ops":[{"type":"primitive","params":{"kind":"box","width":100,"height":80,"depth":12,"cornerRadius":8}},{"type":"primitive","params":{"kind":"cylinder","attach":"top","radius":22,"depth":18}},{"type":"feature","params":{"kind":"hole","attach":"top","diameter":6,"boltCircle":{"diameter":66,"count":6},"through":true}}]}`
		if goal != "" {
			text += "\nTarget part: " + goal
		}
		return &mcp.PromptResult{
			Description: "openSolid sketchless modeling workflow",
			Messages: []mcp.PromptMessage{{
				Role:    "user",
				Content: mcp.ContentBlock{Type: "text", Text: text},
			}},
		}, nil
	})
}

// --- Compact, token-efficient summary types (ZERO raw vertex/normal/index dumps) ---

type mcpBounds struct {
	Min [3]float64 `json:"min"`
	Max [3]float64 `json:"max"`
}

func limitedIssues(issues []cad.RebuildIssue) []cad.RebuildIssue { return issues[:min(8, len(issues))] }

type mcpMutationSummary struct {
	// Only present when a STEP, IGES, SLDPRT or SLDASM open reused all source geometry.
	ImportCacheHit bool `json:"importCacheHit,omitempty"`

	ColoredFaces int                `json:"coloredFaces,omitempty"`
	Kernel       string             `json:"kernel,omitempty"`
	VolumeBasis  string             `json:"volumeBasis,omitempty"`
	RequireExact bool               `json:"requireExact,omitempty"`
	Issues       []cad.RebuildIssue `json:"issues,omitempty"`
	SurfaceArea  float64            `json:"surfaceArea,omitempty"`
	SurfaceCount int                `json:"surfaceCount,omitempty"`
	Rebuild      *cad.RebuildStats  `json:"rebuild,omitempty"`
	DocID        string             `json:"docId"`
	DocType      string             `json:"docType"`
	Title        string             `json:"title,omitempty"`
	Units        string             `json:"units,omitempty"`
	Revision     int                `json:"revision"`
	CreatedID    string             `json:"createdId,omitempty"`
	FeatureCount int                `json:"featureCount,omitempty"`
	RasterViews  int                `json:"rasterViews,omitempty"`
	BodyCount    int                `json:"bodyCount"`
	Volume       float64            `json:"volume"`
	DeltaVolume  *float64           `json:"deltaVolume,omitempty"`
	Size         *[3]float64        `json:"size,omitempty"`
	Bounds       *mcpBounds         `json:"bounds,omitempty"`
	Warnings     []string           `json:"warnings,omitempty"`
	Message      string             `json:"message,omitempty"`
}

func round4(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	r := math.Round(v*10000) / 10000
	if r == 0 {
		return 0
	}
	return r
}

func vec3Arr(v cad.Vec3) [3]float64 {
	return [3]float64{round4(v.X), round4(v.Y), round4(v.Z)}
}

// Measurements can be compared across file formats or used as input to a
// later operation. Keep the four-place rounding confined to display summaries.
func measurementXYZ(v cad.Vec3) [3]float64 {
	return [3]float64{v.X, v.Y, v.Z}
}

func vec2Arr(v cad.Vec2) [2]float64 {
	return [2]float64{round4(v.X), round4(v.Y)}
}

func parseVec3(arr []float64) cad.Vec3 {
	var out cad.Vec3
	if len(arr) > 0 {
		out.X = arr[0]
	}
	if len(arr) > 1 {
		out.Y = arr[1]
	}
	if len(arr) > 2 {
		out.Z = arr[2]
	}
	return out
}

func parseVec2(arr []float64) cad.Vec2 {
	var out cad.Vec2
	if len(arr) > 0 {
		out.X = arr[0]
	}
	if len(arr) > 1 {
		out.Y = arr[1]
	}
	return out
}

func computeBodiesBounds(bodies []*cad.Mesh) *mcpBounds {
	var mn, mx cad.Vec3
	has := false
	for _, b := range bodies {
		if b == nil || len(b.Verts) == 0 {
			continue
		}
		bMin, bMax := b.Bounds()
		if !has {
			mn, mx = bMin, bMax
			has = true
		} else {
			if bMin.X < mn.X {
				mn.X = bMin.X
			}
			if bMin.Y < mn.Y {
				mn.Y = bMin.Y
			}
			if bMin.Z < mn.Z {
				mn.Z = bMin.Z
			}
			if bMax.X > mx.X {
				mx.X = bMax.X
			}
			if bMax.Y > mx.Y {
				mx.Y = bMax.Y
			}
			if bMax.Z > mx.Z {
				mx.Z = bMax.Z
			}
		}
	}
	if !has {
		return nil
	}
	return &mcpBounds{Min: vec3Arr(mn), Max: vec3Arr(mx)}
}

func (a *mcpAdapter) mutationSummary(createdID string) mcpMutationSummary {
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	return a.mutationSummaryLocked(createdID)
}

func (a *mcpAdapter) mutationSummaryLocked(createdID string) mcpMutationSummary {
	t := a.svc.ws.activeTab()
	if t == nil {
		return mcpMutationSummary{}
	}
	if createdID == "" {
		createdID = t.created
	}
	out := mcpMutationSummary{
		DocID:     t.id,
		DocType:   string(t.kind),
		Title:     t.displayTitle(),
		Units:     t.units(),
		Revision:  t.rev,
		CreatedID: createdID,
		Message:   t.last,
	}
	switch t.kind {
	case DocKindPart:
		if t.partDoc != nil {
			out.FeatureCount = len(t.partDoc.Features)
		}
		if t.partBuild != nil {
			out.BodyCount = len(t.partBuild.Bodies)
			out.SurfaceCount, out.SurfaceArea = surfaceTotals(t.partBuild)
			out.SurfaceArea = round4(out.SurfaceArea)
			out.Volume = round4(t.partBuild.ReportedVolume())
			out.Kernel = t.partBuild.Kernel.Source
			if out.Kernel == "archive" {
				out.VolumeBasis = "archive"
			}
			out.RequireExact = t.partDoc.RequireExact
			out.Issues = limitedIssues(t.partBuild.Issues)
			out.Bounds = computeBodiesBounds(t.partBuild.Bodies)
			if out.Bounds != nil {
				sz := [3]float64{
					round4(out.Bounds.Max[0] - out.Bounds.Min[0]),
					round4(out.Bounds.Max[1] - out.Bounds.Min[1]),
					round4(out.Bounds.Max[2] - out.Bounds.Min[2]),
				}
				out.Size = &sz
			}
			out.Warnings = modelWarnings(t, t.partDoc.Measurements(t.partBuild))
		}
	case DocKindAssembly:
		if t.asmBuild != nil {
			out.BodyCount = assemblyActiveCount(t.asmBuild)
			out.Volume = round4(assemblyTotalVolume(t.asmBuild))
			if len(t.asmBuild.Warnings) > 0 {
				out.Warnings = append([]string{}, t.asmBuild.Warnings...)
			}
		}
	case DocKindDrawing:
		if t.drwBuild != nil {
			out.Warnings = append([]string{}, t.drwBuild.Warnings...)
			for _, view := range t.drwBuild.Views {
				if view != nil && view.ShadedPNG != "" {
					out.RasterViews++
				}
			}
		}
		if t.drwDoc != nil {
			if sh := t.drwDoc.Sheet(t.activeSheetID); sh != nil {
				out.FeatureCount = len(sh.Views)
			}
		}
	}
	return out
}

func (a *mcpAdapter) compactWorkspace() map[string]any {
	localSW := exchange.CanReadSolidWorksLocally()
	offline := []string{"slddrw"}
	if localSW {
		offline = append(offline, "sldprt", "sldasm")
	}
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	t := a.svc.ws.activeTab()
	return map[string]any{
		"activeDocId":                t.id,
		"localSolidWorks":            localSW,
		"offlineSolidWorksExport":    offline,
		"solidWorksSheetBodies":      localSW,
		"solidWorksBodyVisibility":   localSW,
		"solidWorksMixedAssembly":    localSW,
		"solidWorksCylinderOverlay":  localSW,
		"solidWorksBearingFit":       localSW,
		"solidWorksTurnPair":         localSW,
		"solidWorksExplodedView":     localSW,
		"solidWorksGeometryReadback": localSW,
		"solidWorksRenamedParts":     localSW,
		"referenceArchiveSizes":      true,
		"visibilityRay":              true,
		"isolate":                    true,
		"legacyPlanarArcTrim":        true,
		"spatialCornerSweep":         map[string]any{"path": "pathPoints3d", "maxSegments": 64, "maxPatches": 256},
		"conicExtrusionProfiles":     []string{"conic", "parabola", "partial_ellipse", "centerpoint_arc_slot"},
		"solidWorksSketchLayouts":    map[string]string{"4700": "OLE lines + terminal inward shell", "15000..19000": "lines, circles, arcs in supported records", "19000": "also checked label anchors"},
		"solidWorksSketchModes":      []string{"auto", "skip", "require", "rebuild"},
		"solidWorksDimension":        map[string]string{"tool": "sketch", "action": "update_dimension", "by": "sketchId + params.sourceDimension or dimensionId", "set": "params.value | labelPos:[x,y] mm | restoreLabel:true", "read": "inspect sketches kind=dimensions: pos, sourcePos"},
		"solidWorksHelp":             map[string]string{"what": "schema", "kind": "sldprt"},
		"solidWorksDrawingHelp":      map[string]string{"what": "schema", "kind": "slddrw"},
		"solidWorksAssemblyHelp":     map[string]string{"what": "schema", "kind": "sldasm"},
		"sheetStageHelp":             map[string]string{"what": "schema", "kind": "flat"},
		"camCurveHelp":               map[string]string{"what": "schema", "kind": "cam_curve"},
		"motionStudyHelp":            map[string]string{"what": "schema", "kind": "motion_study"},
		"weldBeadHelp":               map[string]string{"what": "schema", "kind": "weldBead"},
		"plasticHelp":                map[string]string{"what": "schema", "kind": "plastic"},
		"linearTravelHelp":           map[string]string{"what": "schema", "kind": "linear_travel"},
		"docType":                    string(t.kind),
		"title":                      t.displayTitle(),
		"units":                      t.units(),
		"revision":                   t.rev,
		"dirty":                      t.dirty,
		"canUndo":                    len(t.undo) > 0,
		"canRedo":                    len(t.redo) > 0,
		"tabs":                       a.svc.ws.summaries(),
	}
}

func (a *mcpAdapter) compactActiveDoc() map[string]any {
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	return a.compactActiveDocLocked()
}

func (a *mcpAdapter) compactActiveDocLocked() map[string]any {
	t := a.svc.ws.activeTab()
	if t.kind == "home" {
		return map[string]any{"docType": "home", "docId": "", "revision": t.rev, "tabs": []string{}, "next": "workspace action=new, open or recover"}
	}
	out := map[string]any{
		"sideView":           strings.ToLower(a.svc.ws.sidePlane()),
		"newSheetProjection": a.svc.ws.projectionMethod(),
		"docId":              t.id,
		"docType":            string(t.kind),
		"title":              t.displayTitle(),
		"path":               t.path,
		"units":              t.units(),
		"revision":           t.rev,
		"dirty":              t.dirty,
		"canUndo":            len(t.undo) > 0,
		"canRedo":            len(t.redo) > 0,
	}
	if v := t.activeIsolation(); v != nil {
		out["isolation"] = compactIsolation(v)
	}
	switch t.kind {
	case DocKindPart:
		if t.partDoc != nil {
			if r := t.partDoc.Reconstruction; r != nil {
				out["reconstruction"] = compactReconstruction(r)
			}
			if count := len(t.partDoc.ModelDimensions); count != 0 {
				out["modelDimensionCount"] = count
			}
			if design := t.partDoc.Design; design != nil {
				out["configurationId"] = design.ActiveID
				out["configurationCount"] = len(design.Rows)
			}
			feats := make([]map[string]any, 0, len(t.partDoc.Features))
			for _, f := range t.partDoc.Features {
				item := map[string]any{
					"id":   f.ID,
					"name": f.Name,
					"kind": string(f.Kind),
					"op":   f.Op,
				}
				if f.Suppressed {
					item["suppressed"] = true
				}
				if f.Error != "" {
					item["error"] = f.Error
				}
				feats = append(feats, item)
			}
			sketches := make([]map[string]any, 0, len(t.partDoc.Sketches))
			for _, sk := range t.partDoc.Sketches {
				item := map[string]any{
					"id":          sk.ID,
					"name":        sk.Name,
					"support":     sk.Support,
					"entityCount": len(sk.Entities),
				}
				if len(sk.Corners) > 0 {
					item["cornerCount"] = len(sk.Corners)
				}
				if sk.SupportRef != nil {
					item["supportKind"] = sk.SupportRef.Kind
					if sk.SupportRef.Face != nil {
						item["faceTopoId"] = sk.SupportRef.Face.TopoID
					}
				}
				if t.partBuild != nil && t.partBuild.SupportErrors[sk.ID] != "" {
					item["supportError"] = t.partBuild.SupportErrors[sk.ID]
				}
				sketches = append(sketches, item)
			}
			refPlanes := make([]map[string]any, 0, len(t.partDoc.RefPlanes))
			for _, rp := range t.partDoc.RefPlanes {
				refPlanes = append(refPlanes, map[string]any{
					"id":     rp.ID,
					"name":   rp.Name,
					"kind":   rp.Kind,
					"origin": vec3Arr(rp.Plane.Origin),
					"normal": vec3Arr(rp.Plane.Normal()),
				})
			}
			if imp := t.partDoc.Imported; imp != nil && t.partBuild != nil && t.partBuild.ImportedMetrics != nil {
				out["imported"] = ImportedView{Parasolid: imp.Parasolid, Name: imp.Name, Format: imp.Format, Metrics: *t.partBuild.ImportedMetrics}
			}
			out["features"] = feats
			out["sketches"] = sketches
			if len(refPlanes) > 0 {
				out["refPlanes"] = refPlanes
			}
			if t.editID != "" {
				out["editingSketchId"] = t.editID
			}
		}
		if t.partBuild != nil {
			bodies := make([]map[string]any, 0, len(t.partBuild.Bodies))
			for i, b := range t.partBuild.Bodies {
				var faceCnt, edgeCnt int
				if i < len(t.partBuild.BodyTess) && t.partBuild.BodyTess[i] != nil {
					faceCnt = len(t.partBuild.BodyTess[i].FaceGroups)
					edgeCnt = len(t.partBuild.BodyTess[i].EdgeGroups)
				}
				bMin, bMax := b.Bounds()
				volume, area, basis := b.Volume(), b.Area(), "mesh"
				if v, a, ok := t.partBuild.BodyMeasures(i); ok {
					volume, area, basis = v, a, "occt"
				}
				bodyID := fmt.Sprintf("body%d", i+1)
				density := t.partDoc.EffectiveDensity(bodyID)
				bodies = append(bodies, map[string]any{
					"measurementBasis": basis,
					"density":          density,
					"mass":             volume * density * 1e-9,
					"index":            i,
					"id":               bodyID,
					"volume":           round4(volume),
					"area":             round4(area),
					"triangles":        len(b.Tris),
					"faces":            faceCnt,
					"edges":            edgeCnt,
					"bounds":           mcpBounds{Min: vec3Arr(bMin), Max: vec3Arr(bMax)},
				})
			}
			splits := 0
			for _, step := range t.partBuild.FaceHistory {
				for _, change := range step.Modified {
					if change.WasSplit {
						splits++
					}
				}
			}
			if splits > 0 {
				out["faceSplits"] = splits
			}
			if t.partBuild.HistoryLimited {
				out["historyLimited"] = true
			}
			out["bodyCount"] = len(bodies)
			out["volume"] = round4(t.partBuild.ReportedVolume())
			if t.partBuild.Kernel.Source == "archive" {
				out["volumeBasis"] = "archive"
			}
			out["kernel"] = t.partBuild.Kernel
			if h := t.partBuild.MeshEdgeHealth(); h.NonManifoldEdges > 0 {
				out["nonManifoldEdges"] = h.NonManifoldEdges
				out["nonManifoldNear"] = vec3Arr(h.FirstNonManifold)
			}
			if len(t.partBuild.Issues) > 0 {
				out["issues"] = limitedIssues(t.partBuild.Issues)
			}
			if n, area := surfaceTotals(t.partBuild); n > 0 {
				out["surfaceCount"] = n
				out["surfaceArea"] = round4(area)
				if m := t.partBuild.Kernel.Metrics; m != nil && m.SurfaceArea > 0 && !t.partBuild.Retained {
					out["surfaceAreaBasis"] = "occt"
				}
			}
			out["bodies"] = bodies
			if b := computeBodiesBounds(t.partBuild.Bodies); b != nil {
				out["bounds"] = b
			}
			if w := modelWarnings(t, t.partDoc.Measurements(t.partBuild)); len(w) > 0 {
				out["warnings"] = w
			}
		}
	case DocKindAssembly:
		out["assembly"] = a.compactAssemblyLocked(t, 0, 0)
	case DocKindDrawing:
		out["drawing"] = a.compactDrawingLocked(t)
	}
	return out
}

func (a *mcpAdapter) compactTopology(limit int) map[string]any {
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	t, err := a.svc.requirePartTab()
	if err != nil || t.partBuild == nil {
		return map[string]any{"faces": []any{}, "edges": []any{}}
	}
	return map[string]any{
		"docId": t.id,
		"faces": collectCompactFaces(t.partBuild.BodyTess, -1, false, nil, "", limit),
		"edges": collectCompactEdges(t.partBuild.BodyTess, -1, "", limit),
	}
}
