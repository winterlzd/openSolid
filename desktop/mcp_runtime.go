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
func (a *mcpAdapter) runtimeInfo(ctx context.Context, includeStats bool) map[string]any {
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
			return {
				renderer: canvas?.dataset.renderer || "loading",
				frame: canvas?.openSolidFrame || null,
				width: canvas?.width || 0, height: canvas?.height || 0,
				revision: Number(canvas?.dataset.revision || 0),
				docId: canvas?.dataset.doc || "",
				features: document.querySelectorAll('#panel-tree .node[data-kind="feature"]').length
			};
		})()
	`)
	if err != nil {
		info["viewport"] = "pending"
	} else if frame, ok := status.(map[string]any); ok {
		info["viewport"] = frame["renderer"]
		if includeStats && frame["renderer"] == "webgl2" {
			if stats := compactFrameStats(frame["frame"]); stats != nil {
				info["frame"] = stats
			}
		}
		for _, key := range []string{"width", "height", "revision", "docId", "features"} {
			info[key] = frame[key]
		}
	}
	return info
}
