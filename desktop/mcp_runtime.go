package main

import (
	"context"
	"runtime"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

// Diagnostics are opt-in, read-only and independent of the CAD model. Read
// only presentation status from our own window. No script or selector comes
// from an MCP argument. Never hold the workspace lock while awaiting the page.
func (a *mcpAdapter) runtimeInfo(ctx context.Context) map[string]any {
	info := map[string]any{"platform": runtime.GOOS, "arch": runtime.GOARCH, "occt": exchange.Available(), "viewport": "headless"}
	appReg.mu.Lock()
	attached := appReg.svc == a.svc && len(appReg.windows) > 0
	appReg.mu.Unlock()
	if !attached {
		return info
	}
	w := activeWindow()
	if w == nil {
		return info
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	status, err := w.Page().EvalContext(ctx, `
		(() => {
			const canvas = document.getElementById("canvas");
			const stage = document.getElementById("drawing-stage");
			const svg = stage && !stage.hidden && stage.querySelector("svg .drw-sheet-bg");
			const state = svg ? stage.dataset : canvas?.dataset;
			const count = selector => document.querySelectorAll(selector).length;
			return {
				renderer: svg ? "svg" : state?.renderer || "loading",
				docType: svg ? "drawing" : state?.kind || "",
				boot: document.documentElement.dataset.boot || "loading",
				visible: !document.hidden,
				width: svg ? stage.clientWidth : canvas?.width || 0,
				height: svg ? stage.clientHeight : canvas?.height || 0,
				revision: Number(state?.revision || 0),
                visibleSurfaces: Number(state?.surfaces || 0),
				docId: state?.doc || "",
				features: count('#panel-tree .node[data-kind="feature"]'),
				datumPoints: count('.datum-marker.point:not(.trial)'),
                datumFrames: count('.datum-marker.frame:not(.trial)'),
                modelDimensions: count('.pmi-label:not(.trial)'),
                sketchCorners: count('#panel-props [data-restore-corner]'),
                cornerDimensions: count('#panel-props [data-corner-dimension]'),
                sketchIssues: Number(document.getElementById("sk-diagnose")?.dataset.issues || 0),
                sketchDimensions: count('#panel-props [data-toggle-dimension]'),
                components: count('#panel-tree .node[data-kind="component"]'),
                assemblyLeaves: Number(state?.assemblyLeaves || 0),
				mates: count('#panel-tree .node[data-kind="mate"]'),
				views: count('#drawing-stage .drw-view'),
				dimensions: count('#drawing-stage .drw-dimension'),
				controls: count('#drawing-stage .drw-control'),
				finishes: count('#drawing-stage .drw-control[data-finish]')
			};
		})()
	`)
	if err != nil {
		info["viewport"] = "pending"
	} else if frame, ok := status.(map[string]any); ok {
		info["viewport"] = frame["renderer"]
		for _, key := range []string{"width", "height", "revision", "docId", "docType", "visible", "boot", "features", "visibleSurfaces", "datumPoints", "datumFrames", "modelDimensions", "sketchCorners", "cornerDimensions", "sketchIssues", "sketchDimensions", "components", "assemblyLeaves", "mates", "views", "dimensions", "controls", "finishes"} {
			info[key] = frame[key]
		}
	}
	return info
}
