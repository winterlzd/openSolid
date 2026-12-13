package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"math"
	"strings"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

// Bounded, revision-consistent text for planning the next edit. Only the
// newest features are needed here; inspect summary remains the full history.
type modelState struct {
	mcpMutationSummary
	Recent      []recentFeature `json:"recent,omitempty"`
	Truncated   bool            `json:"truncated,omitempty"`
	Editing     string          `json:"editingSketchId,omitempty"`
	Entities    int             `json:"entityCount,omitempty"`
	ImageStatus string          `json:"imageStatus,omitempty"`
}

type recentFeature struct {
	ID         string          `json:"id"`
	Kind       cad.FeatureKind `json:"kind"`
	Op         string          `json:"op,omitempty"`
	SketchID   string          `json:"sketchId,omitempty"`
	Center     *[3]float64     `json:"center,omitempty"`
	Size       *[2]float64     `json:"size,omitempty"`
	Diameter   float64         `json:"diameter,omitempty"`
	Through    bool            `json:"through,omitempty"`
	Profile    string          `json:"profile,omitempty"`
	Depth      float64         `json:"depth,omitempty"`
	Radius     float64         `json:"radius,omitempty"`
	Suppressed bool            `json:"suppressed,omitempty"`
	Error      string          `json:"error,omitempty"`
}

func (a *mcpAdapter) modelState(limit int) modelState {
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	t := a.svc.ws.activeTab()
	state := modelState{mcpMutationSummary: a.mutationSummaryLocked("")}
	state.CreatedID, state.Message = "", ""
	if len(state.Warnings) > 3 {
		state.Warnings = state.Warnings[:3]
		state.Truncated = true
	}
	if t.kind != DocKindPart {
		return state
	}
	if sk := t.partDoc.Sketch(t.editID); sk != nil {
		state.Editing = sk.ID
		state.Entities = len(sk.Entities)
	}
	if limit <= 0 {
		limit = 4
	}
	features := t.partDoc.Features
	if start := len(features) - min(limit, 16); start > 0 {
		features = features[start:]
		state.Truncated = true
	}
	for _, f := range features {
		item := recentFeature{
			ID: f.ID, Kind: f.Kind, Op: f.Op, SketchID: f.SketchID,
			Depth: round4(f.Depth), Radius: round4(f.Radius), Diameter: round4(f.HoleDiameter),
			Through: f.Through, Suppressed: f.Suppressed, Error: f.Error,
		}
		if sk := t.partDoc.Sketch(f.SketchID); sk != nil {
			item.describeSketch(sk)
		}
		state.Recent = append(state.Recent, item)
	}
	return state
}

// Recognize simple stored profiles only when the current geometry agrees.
// Center is in model coordinates; size is in local sketch coordinates.
func (item *recentFeature) describeSketch(sk *cad.Sketch) {
	entities := sk.Entities
	item.Profile = fmt.Sprintf("%d entities", len(entities))
	var center cad.Vec2
	switch len(entities) {
	case 1:
		e := entities[0]
		item.Profile = string(e.Kind)
		if e.Kind != cad.EntityCircle || len(e.Pts) == 0 {
			return
		}
		item.Radius = round4(e.Radius)
		center = e.Pts[0]
	case 4:
		var points [4]cad.Vec2
		for i, e := range entities {
			if e.Kind != cad.EntityLine || e.Construction || len(e.Pts) != 2 {
				return
			}
			points[i] = e.Pts[0]
		}
		for i, e := range entities {
			if e.Pts[1].Dist(points[(i+1)%4]) > 1e-7 {
				return
			}
		}
		a, b, c, d := points[0], points[1], points[2], points[3]
		if math.Abs(a.Y-b.Y) > 1e-7 || math.Abs(b.X-c.X) > 1e-7 || math.Abs(c.Y-d.Y) > 1e-7 || math.Abs(d.X-a.X) > 1e-7 || a.Dist(b) < 1e-7 || b.Dist(c) < 1e-7 {
			return
		}
		item.Profile = "rect"
		item.Size = &[2]float64{round4(a.Dist(b)), round4(b.Dist(c))}
		center = a.Add(c).Scale(.5)
	default:
		return
	}
	world := vec3Arr(sk.Plane.ToWorld(center))
	item.Center = &world
}

func (a *mcpAdapter) inspectState(ctx context.Context, args mcpInspectArgs) *mcp.ToolResult {
	state := a.modelState(args.Limit)
	var data string
	if args.Image {
		state.ImageStatus, data = a.viewportFrame(ctx, state.mcpMutationSummary, true)
	}
	result := mcp.CompactResult(state)
	if data != "" && !result.IsError {
		result.Content = append(result.Content, mcp.ContentBlock{Type: "image", MimeType: "image/jpeg", Data: data})
	}
	return result
}

// Wait outside the workspace lock. Only service-issued document IDs, revisions
// and a boolean cross the bridge. Never accept a client script or selector.
func (a *mcpAdapter) viewportFrame(ctx context.Context, summary mcpMutationSummary, image bool) (string, string) {
	if summary.DocType == string(DocKindDrawing) {
		return "drawing", ""
	}
	appReg.mu.Lock()
	attached := appReg.svc == a.svc && len(appReg.windows) > 0
	appReg.mu.Unlock()
	if !attached {
		return "headless", ""
	}
	w := activeWindow()
	if w == nil || w.Page() == nil {
		return "unavailable", ""
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	id, _ := json.Marshal(summary.DocID)
	script := fmt.Sprintf(`document.getElementById("canvas")?.openSolidReadFrame?.(%s,%d,%t) ?? "pending"`, id, summary.Revision, image)
	value, err := w.Page().EvalContext(ctx, script)
	if err != nil {
		return "pending", ""
	}
	status, _ := value.(string)
	switch status {
	case "pending", "stale", "lost", "unavailable":
		return status, ""
	case "ready":
		if !image {
			return status, ""
		}
	}
	if image {
		data, ok := strings.CutPrefix(status, "data:image/jpeg;base64,")
		if ok && len(data) <= 512*1024 {
			config, err := jpeg.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
			if err == nil && config.Width <= 640 && config.Height <= 640 {
				return "ready", data
			}
		}
	}
	return "unavailable", ""
}
