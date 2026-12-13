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
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

const modelingGuide = "mm. front=XY/+Z, top(default)=X(-Z)/+Y, right=(-Z)Y/+X. Start with inspect what=state. Edit one feature per call (create_primitive/create_feature/manage_feature), pass ifRevision on creates/updates for compact replies. For visible sequences use build_part mode=live. Omitting mode commits once. Request image=true on state only if vision is needed and supported. Verify with inspect what=check."

const (
	mcpServerVersion = "0.3.0"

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
	srv.SetInstructions(modelingGuide)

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

func (a *mcpAdapter) registerTools() {
	ro := &mcp.ToolAnnotations{ReadOnlyHint: mcp.BoolPtr(true), OpenWorldHint: mcp.BoolPtr(false)}
	mut := &mcp.ToolAnnotations{DestructiveHint: mcp.BoolPtr(false), OpenWorldHint: mcp.BoolPtr(false)}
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
		Description: "Workspace tabs, files, units, undo/redo, configure.",
		Annotations: dest,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action":     map[string]any{"type": "string", "enum": []string{"status", "new", "open", "save", "list_recovery", "recover", "switch", "close", "set_units", "undo", "redo", "rebuild", "force_rebuild", "configure"}},
				"docKind":    map[string]any{"type": "string", "enum": []string{"part", "assembly", "drawing"}},
				"docId":      strT,
				"path":       strT,
				"units":      map[string]any{"type": "string", "enum": []string{"mm", "cm", "m", "in"}},
				"recoveryId": strT,
				"replace":    boolT,
				"params":     objT,
			},
		},
	}, a.handleWorkspace)

	a.srv.AddTool(mcp.Tool{
		Name:        "inspect",
		Description: "Read-only model, topology, and eval queries (image=true on state).",
		Annotations: ro,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"what"},
			"properties": map[string]any{
				"what":       map[string]any{"type": "string", "enum": []string{"state", "summary", "runtime", "dependencies", "design", "dimxpert", "exact", "profile", "faces", "edges", "surfaces", "features", "sketches", "sketches3d", "ref_geom", "curves", "materials", "draft_analysis", "mass", "check", "measure", "section", "hole_standards", "sheet_metal", "flat_pattern", "cut_list", "weldment_profiles"}}, // W3-A
				"id":         strT,
				"sketchId":   strT,
				"featureId":  strT,
				"csysId":     strT,
				"bodyIndex":  intT,
				"planarOnly": boolT,
				"image":      boolT,
				"frameStats": boolT,
				"normal":     vecT,
				"origin":     vecT,
				"density":    numT,
				"angle":      numT, // W2-B: required draft angle deg for draft_analysis
				"refs":       objArr,
				"limit":      intT,
				"params":     objT,
			},
		},
	}, a.handleInspect)

	a.srv.AddTool(mcp.Tool{
		Name:        "create_primitive",
		Description: "Sketchless 3D solid primitive (boss/cut).",
		Annotations: mut,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"kind"},
			"properties": map[string]any{
				"ifRevision": intT,
				"kind":       map[string]any{"type": "string", "enum": []string{"box", "cylinder", "cone", "sphere", "prism", "tube"}},
				"op":         map[string]any{"type": "string", "enum": []string{"boss", "cut"}},
				"plane":      strT,
				"faceTopoId": strT,
				"offset":     numT,
				"center":     vecT,
				"width":      numT,
				"height":     numT,
				"depth":      numT,
				"radius":     numT,
				"diameter":   numT,
				"merge":      boolT,
				"name":       strT,
				"params":     objT,
			},
		},
	}, a.handleCreatePrimitive)

	a.srv.AddTool(mcp.Tool{
		Name:        "create_feature",
		Description: "Part feature (solid, surface, sheet metal, dimxpert). Extra options top-level or in params.",
		Annotations: mut,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"kind"},
			"properties": map[string]any{
				"ifRevision":  intT,
				"kind":        map[string]any{"type": "string", "enum": []string{"extrude", "revolve", "sweep", "loft", "boundary", "hole", "fillet", "chamfer", "shell", "draft", "rib", "pattern", "circularPattern", "curvePattern", "sketchPattern", "mirror", "scale", "combine", "splitLine", "thread", "dome", "wrap", "splitBody", "moveCopyBody", "deleteKeepBody", "surfaceExtrude", "surfaceRevolve", "surfaceSweep", "surfaceLoft", "surfacePlanar", "surfaceOffset", "surfaceTrim", "surfaceKnit", "surfaceThicken", "surfaceCut", "dimxpert", "baseFlange", "edgeFlange", "miterFlange", "hem", "jog", "sketchedBend", "closedCorner", "vent", "unfold", "fold", "structuralMember", "weldmentTrim", "endCap", "gusset"}}, // W3-A
				"op":          map[string]any{"type": "string", "enum": []string{"boss", "cut", "surface"}},
				"sketchId":    strT,
				"plane":       strT,
				"faceTopoId":  strT,
				"offset":      numT,
				"profile":     objT,
				"depth":       numT,
				"radius":      numT,
				"distance":    numT,
				"thickness":   numT,
				"edgeTopoIds": strArr,
				"faceTopoIds": strArr,
				"merge":       boolT,
				"name":        strT,
				"params":      objT,
			},
		},
	}, a.handleCreateFeature)

	a.srv.AddTool(mcp.Tool{
		Name:        "build_part",
		Description: "Batch ops (op.type: primitive|feature|sketch|configure|ref_geom|manage_feature|dimxpert). Default atomic.",
		Annotations: dest,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"ops"},
			"properties": map[string]any{
				"mode":            map[string]any{"type": "string", "enum": []string{"live", "atomic"}},
				"ifRevision":      intT,
				"newPart":         boolT,
				"title":           strT,
				"units":           map[string]any{"type": "string", "enum": []string{"mm", "cm", "m", "in"}},
				"rollbackOnError": boolT,
				"ops": map[string]any{
					"type": "array", "minItems": 1,
					"items": map[string]any{
						"type": "object", "required": []string{"type"},
						"properties": map[string]any{
							"type":   strT,
							"params": objT,
						},
					},
				},
			},
		},
	}, a.handleBuildPart)

	a.srv.AddTool(mcp.Tool{
		Name:        "manage_feature",
		Description: "Edit, query, reorder, suppress, flatten, or rollback history.",
		Annotations: dest,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"ifRevision": intT,
				"cascade":    boolT,
				"action":     map[string]any{"type": "string", "enum": []string{"get", "update", "delete", "suppress", "reorder", "rollback", "rename", "set_visible", "set_flatten", "toggle_flatten"}},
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
		Description: "Planes, axes, points, CSYS, 3D curves, materials. Pass options top-level or in params.",
		Annotations: mut,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action":     map[string]any{"type": "string", "enum": []string{"add_plane", "add_axis", "delete_plane", "delete_axis", "add_point", "update_point", "delete_point", "add_csys", "update_csys", "delete_csys", "add_curve", "delete_curve", "set_material", "clear_material"}},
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
		Description: "2D/3D sketch entities, relations, dims, power ops. Pass options top-level or in params.",
		Annotations: mut,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action":     map[string]any{"type": "string", "enum": []string{"begin", "edit", "reattach", "check_profile", "toggle_construction", "convert", "rebind", "detach", "finish", "cancel", "delete", "add_entities", "add_relation", "add_dimension", "update_dimension", "fillet", "chamfer", "offset", "mirror", "trim", "pattern", "delete_entities", "add_text", "split", "dynamic_mirror", "transform", "block", "fully_define", "sketch3d"}},
				"sketchId":   strT,
				"plane":      strT,
				"faceTopoId": strT,
				"edgeTopoId": strT,
				"entities":   objArr,
				"entityIds":  strArr,
				"cascade":    boolT,
				"params":     objT,
			},
		},
	}, a.handleSketch)

	a.srv.AddTool(mcp.Tool{
		Name:        "export",
		Description: "Export CAD, mesh, flat-dxf, or drawing.",
		Annotations: mut,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"format", "path"},
			"properties": map[string]any{
				"format":   map[string]any{"type": "string", "enum": []string{"design-csv", "step-exact", "iges", "step", "stl", "3mf", "obj", "pdf", "pdf-all", "svg", "dxf", "flat-dxf"}},
				"path":     strT,
				"sketchId": strT,
			},
		},
	}, a.handleExport)

	a.srv.AddTool(mcp.Tool{
		Name:        "assembly",
		Description: "Assembly components, mates, features, toolbox, eval. Pass options top-level or in params.",
		Annotations: mut,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action": map[string]any{"type": "string", "enum": []string{
					"create_from_parts", "insert", "insert_subassembly", "insert_toolbox", "toolbox_catalog",
					"set_configuration", "remove", "transform", "move", "rotate", "fix", "suppress",
					"mirror", "replace", "copy_with_mates",
					"mate", "repair_mate", "update_mate", "delete_mate",
					"pattern", "explode",
					"assembly_cut", "assembly_hole_series", "delete_assembly_feature", "suppress_assembly_feature",
					"interference", "clearance", "hole_alignment", "mass", "bom", "inspect",
				}},
				"componentId": strT,
				"mateId":      strT,
				"mateKind":    strT,
				"name":        strT,
				"sourceDocId": strT,
				"sourcePath":  strT,
				"params":      objT,
			},
		},
	}, a.handleAssembly)

	a.srv.AddTool(mcp.Tool{
		Name:        "drawing",
		Description: "2D drawing sheets, advanced views, GD&T, detailing, tables. Pass options top-level or in params.",
		Annotations: mut,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action":      map[string]any{"type": "string", "enum": []string{"create_from_doc", "add_sheet", "switch_sheet", "update_sheet", "standard_3views", "add_view", "move_view", "delete_view", "add_dimension", "reattach_dimension", "delete_dimension", "add_note", "add_bom", "auto_balloon", "auto_centermarks", "add_gdt", "add_datum", "add_surface_finish", "add_weld", "add_hole_callout", "add_centerline", "auto_centerlines", "add_hole_table", "add_revision_table", "add_revision_row", "cut_list_table", "delete_annotation", "auxiliary", "break", "crop", "broken_out", "alt_pos", "tangent", "hatch", "ordinate", "chamfer", "import_items", "inspect"}}, // W3-A
				"id":          strT,
				"sourceDocId": strT,
				"sheetId":     strT,
				"viewId":      strT,
				"name":        strT,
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
}

func (a *mcpAdapter) registerPrompts() {
	a.srv.AddPrompt(mcp.Prompt{
		Name:        "model_part",
		Description: "Sketchless parametric modeling guidance for openSolid MCP",
		Arguments: []mcp.PromptArg{
			{Name: "goal", Description: "Part description to model", Required: false},
		},
	}, func(_ context.Context, args map[string]string) (*mcp.PromptResult, error) {
		goal := strings.TrimSpace(args["goal"])
		text := modelingGuide + "\nUse sketchId=$last for the latest sketch. Query faces/edges by featureId and limit. Avoid IDs with problem. Live errors retain committed steps. Inspect state before retrying."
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
	Viewport         string            `json:"viewport,omitempty"`
	Rebuild          *cad.RebuildStats `json:"rebuild,omitempty"`
	DocID            string            `json:"docId"`
	DocType          string            `json:"docType"`
	Title            string            `json:"title,omitempty"`
	Units            string            `json:"units,omitempty"`
	Revision         int               `json:"revision"`
	CreatedID        string            `json:"createdId,omitempty"`
	FeatureCount     int               `json:"featureCount,omitempty"`
	BodyCount        int               `json:"bodyCount"`
	SurfaceBodyCount int               `json:"surfaceBodyCount,omitempty"`
	Volume           float64           `json:"volume"`
	Bounds           *mcpBounds        `json:"bounds,omitempty"`
	Warnings         []string          `json:"warnings,omitempty"`
	Message          string            `json:"message,omitempty"`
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
			out.SurfaceBodyCount = len(t.partBuild.SurfaceBodies)
			out.Volume = round4(t.partBuild.Volume)
			allMeshes := append([]*cad.Mesh{}, t.partBuild.Bodies...)
			for _, sb := range t.partBuild.SurfaceBodies {
				if sb != nil && sb.Mesh != nil {
					allMeshes = append(allMeshes, sb.Mesh)
				}
			}
			out.Bounds = computeBodiesBounds(allMeshes)
			if len(t.partBuild.Warnings) > 0 {
				out.Warnings = append([]string{}, t.partBuild.Warnings...)
			}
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
				item := map[string]any{
					"id":     rp.ID,
					"name":   rp.Name,
					"kind":   rp.Kind,
					"origin": vec3Arr(rp.Plane.Origin),
					"normal": vec3Arr(rp.Plane.Normal()),
				}
				if t.partBuild != nil && t.partBuild.PlaneErrors[rp.ID] != "" {
					item["error"] = t.partBuild.PlaneErrors[rp.ID]
				}
				refPlanes = append(refPlanes, item)
			}
			refAxes := make([]map[string]any, 0, len(t.partDoc.RefAxes))
			for _, ra := range t.partDoc.RefAxes {
				item := map[string]any{
					"id":     ra.ID,
					"name":   ra.Name,
					"kind":   ra.Kind,
					"origin": vec3Arr(ra.Origin),
					"dir":    vec3Arr(ra.Dir),
				}
				if t.partBuild != nil && t.partBuild.AxisErrors[ra.ID] != "" {
					item["error"] = t.partBuild.AxisErrors[ra.ID]
				}
				refAxes = append(refAxes, item)
			}
			refPoints := make([]map[string]any, 0, len(t.partDoc.RefPoints))
			for _, pt := range t.partDoc.RefPoints {
				item := map[string]any{
					"id":   pt.ID,
					"name": pt.Name,
					"kind": pt.Kind,
					"pos":  vec3Arr(pt.Pos),
				}
				if pt.Hidden {
					item["hidden"] = true
				}
				if pt.Suppressed {
					item["suppressed"] = true
				}
				if t.partBuild != nil && t.partBuild.PointErrors[pt.ID] != "" {
					item["error"] = t.partBuild.PointErrors[pt.ID]
				}
				refPoints = append(refPoints, item)
			}
			refCSYS := make([]map[string]any, 0, len(t.partDoc.RefCSYS))
			for _, cs := range t.partDoc.RefCSYS {
				item := map[string]any{
					"id":     cs.ID,
					"name":   cs.Name,
					"origin": vec3Arr(cs.Origin),
					"xAxis":  vec3Arr(cs.XAxis),
					"yAxis":  vec3Arr(cs.YAxis),
					"zAxis":  vec3Arr(cs.ZAxis),
				}
				if cs.Hidden {
					item["hidden"] = true
				}
				if cs.Suppressed {
					item["suppressed"] = true
				}
				if t.partBuild != nil && t.partBuild.CSYSErrors[cs.ID] != "" {
					item["error"] = t.partBuild.CSYSErrors[cs.ID]
				}
				refCSYS = append(refCSYS, item)
			}
			if imp := t.partDoc.Imported; imp != nil && t.partBuild != nil && t.partBuild.ImportedMetrics != nil {
				out["imported"] = ImportedView{Name: imp.Name, Format: imp.Format, Metrics: *t.partBuild.ImportedMetrics}
			}
			out["features"] = feats
			out["sketches"] = sketches
			if len(refPlanes) > 0 {
				out["refPlanes"] = refPlanes
			}
			if len(refAxes) > 0 {
				out["refAxes"] = refAxes
			}
			if len(refPoints) > 0 {
				out["refPoints"] = refPoints
			}
			if len(refCSYS) > 0 {
				out["refCsys"] = refCSYS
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
			out["bodies"] = bodies
			if len(t.partBuild.SurfaceBodies) > 0 {
				surfs := make([]map[string]any, 0, len(t.partBuild.SurfaceBodies))
				for i, sb := range t.partBuild.SurfaceBodies {
					if sb == nil || sb.Mesh == nil {
						continue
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
						"bounds":    mcpBounds{Min: vec3Arr(bMin), Max: vec3Arr(bMax)},
					})
				}
				out["surfaceBodyCount"] = len(surfs)
				out["surfaceBodies"] = surfs
			}
			allMeshes := append([]*cad.Mesh{}, t.partBuild.Bodies...)
			for _, sb := range t.partBuild.SurfaceBodies {
				if sb != nil && sb.Mesh != nil {
					allMeshes = append(allMeshes, sb.Mesh)
				}
			}
			if b := computeBodiesBounds(allMeshes); b != nil {
				out["bounds"] = b
			}
			if len(t.partBuild.Warnings) > 0 {
				out["warnings"] = t.partBuild.Warnings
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
