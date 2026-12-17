package main

import (
	"context"
	"errors"
	"log"
	"os"
	"runtime"
	"time"

	"github.com/egoist/mygo"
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
	// Leave the native event loop free to install the initial scripts.
	// Bound the gate so a failed navigation still has diagnostics.
	if start, ok := openingPages.Load(w); ok {
		info["boot"] = "navigation"
		if time.Since(start.(time.Time)) < 8*time.Second {
			info["viewport"] = "pending"
			return info
		}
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
                projection: svg ? null : state?.projection,
                selectionFilters: !svg && state?.filters ? state.filters.split(" ") : null,
                dpr: window.devicePixelRatio || 1,
                navigation: !svg && state?.navigation ? JSON.parse(state.navigation) : null,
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
                instancedCopies: Number(state?.instancedCopies || 0),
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
		var js *mygo.EvalError
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			info["probe"] = "timeout"
		case errors.As(err, &js):
			info["probe"] = "script"
		default:
			info["probe"] = "webview"
		}
		if os.Getenv("OPEN_SOLID_TEST_PACKAGED") == "1" {
			log.Printf("viewport probe: %v", err)
		}
	} else if frame, ok := status.(map[string]any); ok {
		info["viewport"] = frame["renderer"]
		for _, key := range []string{"width", "height", "dpr", "projection", "selectionFilters", "navigation", "revision", "docId", "docType", "visible", "boot", "features", "visibleSurfaces", "datumPoints", "datumFrames", "modelDimensions", "sketchCorners", "cornerDimensions", "sketchIssues", "sketchDimensions", "components", "assemblyLeaves", "instancedCopies", "mates", "views", "dimensions", "controls", "finishes"} {
			info[key] = frame[key]
		}
	}
	return info
}

// Only the packaged smoke test opts in. Exercise the actual WebView frame
// queue with an even, reversible series of trackpad pans on its test part.
// The public runtime query remains passive. No MCP-provided script is run.
func (a *mcpAdapter) startNavigationProbe(ctx context.Context, source string) bool {
	appReg.mu.Lock()
	attached := appReg.svc == a.svc && len(appReg.windows) > 0
	appReg.mu.Unlock()
	if !attached {
		return false
	}
	w := activeWindow()
	if w == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	// Only literal constants enter the test script.
	mode := `"native"`
	switch source {
	case "adaptive2x":
		mode = `"adaptive2x"`
	case "fixed2x":
		mode = `"fixed2x"`
	case "reset":
		mode = `"reset"`
	case "", "native":
	default:
		return false
	}
	ok, err := w.Page().EvalContext(ctx, `
        (() => {
            const canvas = document.getElementById("canvas");
            if (!canvas) return false;
            const mode = `+mode+`;
            canvas.dispatchEvent(new CustomEvent("opensolid-test-buffer", { detail: mode }));
            if (mode === "reset") return true;
            if (canvas.hidden || document.hidden) return false;
            delete canvas.dataset.navigation;
            const revision = canvas.dataset.revision;
            const deadline = performance.now() + 5000;
            let n = 0;
            const pan = deltaX => canvas.dispatchEvent(new WheelEvent("wheel", {deltaX, deltaMode: 0}));
            const tick = () => {
                if (revision !== canvas.dataset.revision) return;
                if (performance.now() > deadline) {
                    // Restore the exact initial position if a slow test
                    // runner only delivered a prefix of the sequence.
                    if (n > 0) pan(-2 * Math.min(n,36-n));
                    return;
                }
                // Shift+wheel is accelerated zoom. A native two-finger
                // pan is an unmodified horizontal pixel delta.
                pan(n < 18 ? 2 : -2);
                if (++n < 36) {
                    // Drive the next input from the actual submission clock.
                    if (mode === "native") requestAnimationFrame(tick);
                    else canvas.addEventListener("opensolid-test-painted", () => queueMicrotask(tick), {once:true});
                }
            };
            requestAnimationFrame(tick);
            return true;
        })()`)
	return err == nil && ok == true
}
