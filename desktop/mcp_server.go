package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

const (
	mcpServerVersion = "0.2.0"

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
	srv.SetInstructions("drawing.update_sheet patches titleBlock {title,drawingNo,partNo,material,drawnBy,checkedBy,date,company,revision}, optional docId/revision guards. drawing.control accepts {action:set,viewId,anchor:{x,y},pos:{x,y},finish:{removal:any|required|prohibited,parameter:Ra|Rq|Rz|Rt,value,precision,lower?,process?,lay?,allowance?,allAround?}}. Roughness in micrometres, paper and machining allowance in mm. Optional control.preview, docId, revision. Profiles: spline {points:[[x,y],...],closed:true} or chain {segments:[line {a,b},arc {center,start,end,cw},spline {points},polyline {points}],holes:[...]}. sketch.check_profile returns exact eligibility, net mm2, cubic count and maxJoinGap. Revolve: angle 0.01..360 deg; midplane or both + angle2. assembly mate/update_mate accepts mateKind limitDistance (mm) or limitAngle (0..180 deg), two references and params {min,max}. A plane gives signed distance. flip reverses the sign or supplements an angle. drive_mate with driver position sets the absolute limit value, preserving bounds. assembly inspect returns mates[].limit with value, unit, remaining travel toLower/toUpper and status. drawing inspect lists bom dimensions in mm and flags outsideFrame. drawing edit_bom takes bom {docId,revision,id,item,description} from inspect. Empty description restores component text. workspace open on STEP defaults to a part. Use docKind assembly for an embedded fixed component tree (self-contained STEP only). assembly properties: supply componentId, docId and revision from assembly inspect and params with any of material, density (positive kg/m³), description, color (#rrggbb), transparent. Empty strings clear values. Direct parts only. assembly inspect returns component color (#rrggbb), material and density (kg/m³, default 7850). inspect exact and step-exact support assemblies at solved poses, including hidden parts, excluding suppressed ones. IGES is part-only. inspect exact returns massProperties for solids (kg, mm, kg·mm², inertiaCom and inertiaOrigin). Parts accept optional density (kg/m³, default 7850) and frameId. Assemblies use individual materials. Measure refs accept mode geometry, center (circle/arc) or axis. In assemblies use full componentId paths with edgeTopoId or faceTopoId. Positions are in the assembled model. Assembly: insert .osa as a rigid snapshot. Inspect componentId for children, full leaf path for local topology. Mate using parent componentId + relative subPath + topoId. Refresh via refresh with docId and revision. openSolid parametric 3D CAD MCP server (mm default). Plane 2D (u,v)->world: front=(+X,+Y)/+Z, top=(+X,-Z)/+Y, right=(-Z,+Y)/+X. Primitive box: width=u, height=v, depth=extrude along normal; cylinder/cone/prism/tube accept depth or height as extrude length. Prefer build_part/create_primitive/create_feature over manual sketching. Atomic build_part.ops items are {type:primitive|feature|sketch|configure|ref_geom|pmi|manage_feature,params}; inspect faces/edges (supports featureId filter) and verify with inspect(what=check). First feature kind=sheet takes sheet:{width,thickness,insideRadius,kFactor,lengths,angles} in mm and signed degrees. One fewer bend than straight lengths. Optional sheet.holes:[{segment (1-based),offset,across,diameter}] on straight runs. For per-bend rules supply sheet.bendRules (one per angle): {} inherits K, or {mode:k|allowance|deduction,value} in K or mm. Inspect what=flat (allowance, deduction, effectiveK) and export flat-dxf or bend-csv. manage_feature update uses params.sheet.bendRules, [] resets all, or params.bendCSV with the complete table as text. On drawing.add_dimension use dimension.limits or drawing.set_tolerance with dimensionId and limits:{kind:symmetric|deviation|limits|precision|none,upper,lower,precision}. Signed deviations in mm or degrees; 0..6 places. Use none to clear. move_dimension takes dimensionId and pos:[x,y], the label anchor or radial leader elbow on paper. Mechanical assembly mateKind gear: value = teeth A/B. rack/screw: mm/rev. flip reverses. drive_mate takes mateId, driver A or B (rack A), value in degrees. inspect gives cumulative angles and travel. hole: points in local UV, depth to shoulder; drillPointAngle in degrees (0 flat, 1..179 pointed, omitted legacy). Set counterbore + counterboreDepth or countersink + countersinkAngle. inspect.features returns resolved hole dimensions. Sketch fillet(idA,idB,radius) or chamfer(idA,idB,d1,d2=d1) preserves the virtual intersection. In build_part, sketch fillet/chamfer, add_dimension and add_relation accept $1, $2, ... as entity IDs in sketch order. inspect sketches returns corner dimensionIds for update_dimension. ref_geom point uses kind xyz (origin:[x,y,z]), center (edgeTopoId), edge (edgeTopoId, datum.fraction=0..1), axes|planes|axisPlane (datum.refs). frame takes datum:{originId,xRef,yRef,flipX,flipY}. xRef/yRef are X/Y/Z, axis or point IDs. Supply id to replace a definition. inspect references, measure with refs [{kind:refPoint,id}] or mass and 3D part export accept frameId. For build_part use $pt1/$cs1/$ra1/$rp1 for a document's first point/frame/axis/plane, omit the index for its latest. Set plane to a frame ID to sketch on XY. Part PMI: use build_part op type pmi or manage_feature(action=pmi) with params:{action:auto|set|move|hide|show|delete,id,refs:[topoIDs],kind,limits,offset:{x,y}}. Auto accepts optional bodyIndex and locations=true, set accepts 1-2 references (line, circle, arc, cylinder or two planes, axes or a plane and axis); omit kind to infer; set replaces tolerance, omit limits to clear. inspect what=pmi, export pmi-csv. Drawing import_pmi takes optional viewId and dimensionId (model item ID). Open sheets: surfaceExtrude(profile or sketchId, depth, optional reverse, midplane or depth2), surfaceLoft(profiles, 2-16 parallel sections), surfaceTrim(sourceFeature, plane, offset, reverse). Trim keeps positive side by default. In build_part use sourceFeature=$last for previous surface. inspect what=surfaces. Only step-exact and iges include sheets. thicken(sourceFeature,thickness) consumes an analytic extrusion or coaxial round loft. Optional reverse or midplane, merge defaults false. Independent bosses use merge=false to preserve contact faces on exact export. Closed loft with ruled=true supports exact boss/cut from 2–16 parallel, ordered, simple closed profiles (lines and arcs). Smooth loft remains mesh only. Use pipe with radius (outer), thickness (zero = solid), pathSketchId or pathProfile (open polyline by default, pathPlane=Front and pathOffset=0). For straight polylines use bendRadius>radius to insert tangent bends. Otherwise path segments must be tangent lines and arcs or a single circle. In build_part pathSketchId=$last uses the latest sketch. inspect.features pipe has path length, area and tool volume before Boolean operations. Sketch.diagnose optionally previews repairs:[{id,action:reference|driving|remove}], sketch.repair commits on active sketch; in build_part use $last for latest relation or dimension. Drawing.control takes control:{action:set|move|reattach|delete|probe,id,viewId,anchor:{x,y},pos:{x,y},label or spec:{kind,value,precision,diameter,modifier,datums:[IDs]}}. Set without id creates. Anchor snaps to straight edge or circle on the selected projection, pos is box center in paper mm, label A-Z identifies a datum. Use drawing.inspect for IDs. Drawing.add_dimension takes dimension:{viewId,kind,p1,p2,center,radius,textPos,limits}; points as {x,y} mm. For distances between lines retain parallelism when switching dimensions or deleting relations. For workspace.configure pass params:{action:create|set|rename|activate|delete|import_csv,id,name,variables,parameters,suppressed}.")

	a := &mcpAdapter{svc: svc, srv: srv}
	a.registerTools()
	a.registerResources()
	a.registerPrompts()

	svc.setChangeObserver(func(_ Snapshot) {
		srv.NotifyResourceUpdated(mcpResourceActiveDoc)
		srv.NotifyResourceUpdated(mcpResourceWorkspace)
	})
	return srv
}

// startMCPServer starts the local MCP server unless OPEN_SOLID_MCP_DISABLED is set.
// It returns the server (or nil if disabled/failed to bind) and an idempotent stop function.
func startMCPServer(svc *Solid) (*mcp.Server, func()) {
	dis := strings.ToLower(strings.TrimSpace(os.Getenv("OPEN_SOLID_MCP_DISABLED")))
	if dis == "1" || dis == "true" || dis == "yes" {
		log.Printf("mcp: disabled via OPEN_SOLID_MCP_DISABLED=%s", dis)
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

func (a *mcpAdapter) registerTools() {
	ro := &mcp.ToolAnnotations{ReadOnlyHint: mcp.BoolPtr(true), OpenWorldHint: mcp.BoolPtr(false)}
	mut := &mcp.ToolAnnotations{DestructiveHint: mcp.BoolPtr(false), OpenWorldHint: mcp.BoolPtr(false)}
	dest := &mcp.ToolAnnotations{DestructiveHint: mcp.BoolPtr(true), OpenWorldHint: mcp.BoolPtr(false)}

	strT := map[string]any{"type": "string"}
	numT := map[string]any{"type": "number"}
	intT := map[string]any{"type": "integer"}
	boolT := map[string]any{"type": "boolean"}
	objT := map[string]any{"type": "object"}
	vecT := map[string]any{"type": "array", "items": numT}
	strArr := map[string]any{"type": "array", "items": strT}
	objArr := map[string]any{"type": "array", "items": objT}
	ptsArr := map[string]any{"type": "array", "items": vecT}

	a.srv.AddTool(mcp.Tool{
		Name:        "workspace",
		Annotations: mut,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action":     map[string]any{"enum": []string{"status", "new", "open", "save", "list_recovery", "recover", "switch", "close", "set_units", "undo", "redo", "rebuild", "force_rebuild", "configure"}},
				"params":     objT,
				"docKind":    map[string]any{"enum": []string{"part", "assembly", "drawing"}},
				"recoveryId": strT,
				"docId":      strT,
				"path":       strT,
				"units":      map[string]any{"enum": []string{"mm", "cm", "m", "in"}},
				"replace":    boolT,
			},
		},
	}, a.handleWorkspace)

	a.srv.AddTool(mcp.Tool{
		Name:        "inspect",
		Annotations: ro,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"what"},
			"properties": map[string]any{
				"id": strT, "frameId": strT,
				"sketchId":   strT,
				"what":       map[string]any{"enum": []string{"summary", "runtime", "dependencies", "references", "pmi", "surfaces", "design", "exact", "flat", "profile", "faces", "edges", "features", "sketches", "mass", "check", "measure", "section", "hole_standards"}},
				"bodyIndex":  intT,
				"planarOnly": boolT,
				"normal":     vecT,
				"origin":     vecT,
				"featureId":  strT,
				"density":    numT,
				"refs":       objArr,
				"standard":   strT,
				"size":       strT,
				"limit":      intT,
			},
		},
	}, a.handleInspect)

	a.srv.AddTool(mcp.Tool{
		Name:        "create_primitive",
		Annotations: mut,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"kind"},
			"properties": map[string]any{
				"kind":        map[string]any{"enum": []string{"box", "cylinder", "cone", "sphere", "prism", "tube"}},
				"op":          map[string]any{"enum": []string{"boss", "cut"}},
				"plane":       strT,
				"faceTopoId":  strT,
				"offset":      numT,
				"center":      vecT,
				"width":       numT,
				"height":      numT,
				"depth":       numT,
				"radius":      numT,
				"radius1":     numT,
				"radius2":     numT,
				"outerRadius": numT,
				"innerRadius": numT,
				"wall":        numT,
				"sides":       intT,
				"midplane":    boolT,
				"reverse":     boolT,
				"merge":       boolT,
				"name":        strT,
			},
		},
	}, a.handleCreatePrimitive)

	a.srv.AddTool(mcp.Tool{
		Name:        "create_feature",
		Annotations: mut,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"kind"},
			"properties": map[string]any{
				"kind":       map[string]any{"enum": []string{"extrude", "revolve", "sweep", "pipe", "loft", "hole", "fillet", "chamfer", "shell", "draft", "rib", "pattern", "circularPattern", "mirror", "scale", "combine", "sheet", "surfaceExtrude", "surfaceLoft", "surfaceTrim", "thicken"}},
				"op":         map[string]any{"enum": []string{"boss", "cut", "surface"}},
				"sketchId":   strT,
				"plane":      strT,
				"faceTopoId": strT,
				"offset":     numT,
				"profile":    objT,
				"sheet":      objT,
				"holes":      objArr,
				"profiles":   objArr, "profileSketchIds": strArr, "ruled": boolT,
				"pathPlane":   strT,
				"pathProfile": objT, "pathSketchId": strT, "pathOffset": numT, "bendRadius": numT,
				"depth": numT, "depth2": numT,
				"endCondition": strT,
				"through":      boolT,
				"midplane":     boolT,
				"reverse":      boolT,
				"angle":        numT, "angle2": numT, "both": boolT,
				"axis":            strT,
				"points":          ptsArr,
				"standard":        strT,
				"size":            strT,
				"holeType":        strT,
				"drillPointAngle": numT, "counterbore": numT, "counterboreDepth": numT, "countersink": numT, "countersinkAngle": numT,
				"diameter": numT,
				"radius":   numT,
				"distance": numT, "distance2": numT, "chamferAngle": numT, "shellOutward": boolT, "tangentProp": boolT,
				"edgeTopoIds":   strArr,
				"edgeFilter":    strT,
				"faceTopoIds":   strArr,
				"faceFilter":    strT,
				"thickness":     numT,
				"sourceFeature": strT,
				"count":         intT,
				"spacing":       vecT,
				"mirrorPlane":   strT,
				"merge":         boolT,
				"scaleFactor":   numT,
				"combineOp":     strT,
				"name":          strT,
			},
		},
	}, a.handleCreateFeature)

	a.srv.AddTool(mcp.Tool{
		Name:        "build_part",
		Description: "Atomic ops.",
		Annotations: mut,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"ops"},
			"properties": map[string]any{
				"newPart":         boolT,
				"title":           strT,
				"units":           map[string]any{"enum": []string{"mm", "cm", "m", "in"}},
				"rollbackOnError": boolT,
				"ops":             objArr,
			},
		},
	}, a.handleBuildPart)

	a.srv.AddTool(mcp.Tool{
		Name:        "manage_feature",
		Description: "History and PMI.",
		Annotations: dest,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"cascade":   boolT,
				"action":    map[string]any{"enum": []string{"get", "update", "pmi", "delete", "suppress", "reorder", "rollback", "rename", "set_visible"}},
				"featureId": strT,
				"beforeId":  strT,
				"name":      strT,
				"visible":   boolT,
				"kind":      strT,
				"params":    objT,
			},
		},
	}, a.handleManageFeature)

	a.srv.AddTool(mcp.Tool{
		Name:        "ref_geom",
		Description: "Datums.",
		Annotations: mut,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"cascade": boolT, "edgeTopoId": strT, "datum": objT,
				"action":     map[string]any{"enum": []string{"add_plane", "add_axis", "delete_plane", "delete_axis", "point", "frame", "delete_datum"}},
				"id":         strT,
				"name":       strT,
				"kind":       strT,
				"base":       strT,
				"faceTopoId": strT,
				"secondId":   strT,
				"offset":     numT,
				"angle":      numT,
				"flip":       boolT,
				"points":     ptsArr,
				"origin":     vecT,
				"normal":     vecT,
				"dir":        vecT,
				"plane1":     strT,
				"plane2":     strT,
				"a":          vecT,
				"b":          vecT,
			},
		},
	}, a.handleRefGeom)

	a.srv.AddTool(mcp.Tool{
		Name:        "sketch",
		Annotations: mut,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"cascade":     boolT,
				"action":      map[string]any{"enum": []string{"begin", "edit", "reattach", "check_profile", "toggle_construction", "convert", "rebind", "detach", "finish", "cancel", "delete", "add_entities", "add_relation", "add_dimension", "update_dimension", "diagnose", "repair", "fillet", "chamfer", "offset", "mirror", "trim", "pattern", "delete_entities"}},
				"sketchId":    strT,
				"plane":       strT,
				"faceTopoId":  strT,
				"edgeTopoId":  strT,
				"entities":    objArr,
				"entityIds":   strArr,
				"relation":    objT,
				"dimension":   objT,
				"dimensionId": strT,
				"repairs":     objArr,
				"value":       numT,
				"idA":         strT,
				"idB":         strT,
				"radius":      numT,
				"d1":          numT,
				"d2":          numT,
				"distance":    numT,
				"axisId":      strT,
				"trail":       ptsArr,
			},
		},
	}, a.handleSketch)

	a.srv.AddTool(mcp.Tool{
		Name:        "export",
		Description: "step-exact or mesh step.",
		Annotations: mut,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"format", "path"},
			"properties": map[string]any{
				"format": map[string]any{"enum": []string{"design-csv", "pmi-csv", "flat-dxf", "bend-csv", "step-exact", "iges", "step", "stl", "3mf", "obj", "pdf", "pdf-all", "svg", "dxf"}},
				"path":   strT, "frameId": strT,
				"sketchId": strT,
			},
		},
	}, a.handleExport)

	a.srv.AddTool(mcp.Tool{
		Name:        "assembly",
		Description: "Mates.",
		Annotations: mut,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action":     map[string]any{"enum": []string{"create_from_parts", "insert", "refresh", "set_configuration", "properties", "remove", "transform", "move", "rotate", "fix", "suppress", "mate", "drive_mate", "repair_mate", "update_mate", "delete_mate", "pattern", "explode", "interference", "mass", "inspect"}},
				"partDocIds": strArr, "params": objT,
				"docId": strT, "revision": intT, "alignment": strT, "lockRotation": boolT, "limit": intT,
				"sourceDocId":     strT,
				"sourcePath":      strT,
				"presetKind":      strT,
				"name":            strT,
				"componentId":     strT,
				"configurationId": strT,
				"pos":             vecT,
				"rotEulerDeg":     vecT,
				"delta":           vecT,
				"fixed":           boolT,
				"driver":          strT,
				"flip":            boolT,
				"mateId":          strT,
				"mateKind":        strT,
				"refA":            objT,
				"refB":            objT,
				"refC":            objT, "refD": objT,
				"value":         numT,
				"pattern":       objT,
				"explodeViewId": strT,
				"explodeFactor": numT,
			},
		},
	}, a.handleAssembly)

	a.srv.AddTool(mcp.Tool{
		Name:        "drawing",
		Description: "Views, BOM, finish, GD&T.",
		Annotations: mut,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action":      map[string]any{"enum": []string{"create_from_doc", "add_sheet", "switch_sheet", "update_sheet", "standard_3views", "add_view", "move_view", "delete_view", "add_dimension", "reattach_dimension", "move_dimension", "import_pmi", "control", "set_tolerance", "delete_dimension", "add_note", "add_bom", "edit_bom", "auto_balloon", "auto_centermarks", "inspect"}},
				"sourceDocId": strT,
				"includeIso":  boolT,
				"sheetId":     strT,
				"titleBlock":  objT, "docId": strT, "revision": intT, "standard": strT,
				"name":             strT,
				"paperSize":        strT,
				"orientation":      strT,
				"scale":            numT,
				"projectionMethod": strT,
				"viewId":           strT,
				"viewKind":         strT,
				"pos":              vecT,
				"dimensionId":      strT,
				"dimension":        objT, "control": objT,
				"limits": objT,
				"note":   objT, "bom": objT,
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
		text := "Model in openSolid (mm units, Y-up right-handed planes):\n" +
			"- Plane 2D axes (u,v)->world & extrude normal: Front=(+X,+Y)/+Z, Top=(+X,-Z)/+Y, Right=(-Z,+Y)/+X.\n" +
			"- Primitive box: width=plane u, height=plane v, depth=extrude along normal (e.g. on Top: width=X, height=Z, depth=Y). Cylinder/cone/prism/tube: depth (or height)=extrude along normal.\n" +
			"1. Prefer build_part to construct multi-feature parts atomically in 1 call, or create_primitive / create_feature for incremental edits (no manual 2D sketching needed).\n" +
			"2. Use inline profiles (rect, circle, polygon, slot, ellipse, spline, mixed chain, polyline + holes) on plane=front|top|right, offset planes, or existing faceTopoId.\n" +
			"3. Discover face/edge topoIds via inspect(what=\"faces\"|\"edges\", optional featureId) or use edgeFilter/faceFilter for fillet/chamfer/shell.\n" +
			"4. Always verify finished geometry with inspect(what=\"check\") and inspect(what=\"mass\")."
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

type mcpMutationSummary struct {
	SurfaceCount int               `json:"surfaceCount,omitempty"`
	Rebuild      *cad.RebuildStats `json:"rebuild,omitempty"`
	DocID        string            `json:"docId"`
	DocType      string            `json:"docType"`
	Title        string            `json:"title,omitempty"`
	Units        string            `json:"units,omitempty"`
	Revision     int               `json:"revision"`
	CreatedID    string            `json:"createdId,omitempty"`
	FeatureCount int               `json:"featureCount,omitempty"`
	BodyCount    int               `json:"bodyCount"`
	Volume       float64           `json:"volume"`
	Bounds       *mcpBounds        `json:"bounds,omitempty"`
	Warnings     []string          `json:"warnings,omitempty"`
	Message      string            `json:"message,omitempty"`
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
		Title:     t.title(),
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
			out.SurfaceCount, _ = surfaceTotals(t.partBuild)
			out.Volume = round4(t.partBuild.Volume)
			out.Bounds = computeBodiesBounds(t.partBuild.Bodies)
			out.Warnings = modelWarnings(t, t.partDoc.Measurements(t.partBuild))
		}
	case DocKindAssembly:
		if t.asmBuild != nil {
			out.BodyCount = len(t.asmBuild.Components)
			out.Volume = round4(assemblyTotalVolume(t.asmBuild))
			if len(t.asmBuild.Warnings) > 0 {
				out.Warnings = append([]string{}, t.asmBuild.Warnings...)
			}
		}
	case DocKindDrawing:
		if t.drwBuild != nil {
			out.Warnings = append([]string{}, t.drwBuild.Warnings...)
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
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	t := a.svc.ws.activeTab()
	return map[string]any{
		"activeDocId": t.id,
		"docType":     string(t.kind),
		"title":       t.title(),
		"units":       t.units(),
		"revision":    t.rev,
		"dirty":       t.dirty,
		"canUndo":     len(t.undo) > 0,
		"canRedo":     len(t.redo) > 0,
		"tabs":        a.svc.ws.summaries(),
	}
}

func (a *mcpAdapter) compactActiveDoc() map[string]any {
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	return a.compactActiveDocLocked()
}

func (a *mcpAdapter) compactActiveDocLocked() map[string]any {
	t := a.svc.ws.activeTab()
	out := map[string]any{
		"docId":    t.id,
		"docType":  string(t.kind),
		"title":    t.title(),
		"path":     t.path,
		"units":    t.units(),
		"revision": t.rev,
		"dirty":    t.dirty,
		"canUndo":  len(t.undo) > 0,
		"canRedo":  len(t.redo) > 0,
	}
	switch t.kind {
	case DocKindPart:
		if t.partDoc != nil {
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
				out["imported"] = ImportedView{Name: imp.Name, Format: imp.Format, Metrics: *t.partBuild.ImportedMetrics}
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
				bodies = append(bodies, map[string]any{
					"index":     i,
					"id":        fmt.Sprintf("body%d", i+1),
					"volume":    round4(b.Volume()),
					"area":      round4(b.Area()),
					"triangles": len(b.Tris),
					"faces":     faceCnt,
					"edges":     edgeCnt,
					"bounds":    mcpBounds{Min: vec3Arr(bMin), Max: vec3Arr(bMax)},
				})
			}
			out["bodyCount"] = len(bodies)
			out["volume"] = round4(t.partBuild.Volume)
			if n, area := surfaceTotals(t.partBuild); n > 0 {
				out["surfaceCount"] = n
				out["surfaceArea"] = round4(area)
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
		out["assembly"] = a.compactAssemblyLocked(t)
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
