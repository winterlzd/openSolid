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
	if item, ok := workspaces.Load(w); ok && item.(*nativeWorkspace).ready.Load() {
		s := item.(*nativeWorkspace)
		info["workspaceUI"] = "mygo"
		info["homeVisible"] = s.homeVisible.Load()
		info["homeUI"] = "mygo"
		if s.home.panel != nil {
			info["homeUI"] = "appkit"
		}
		info["workspaceVisible"] = w.IsVisible()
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
	status, err := canvasPage(w).EvalContext(ctx, `
		(() => {
			const canvas = document.getElementById("canvas");
			const stage = document.getElementById("drawing-stage");
			const svg = stage && !stage.hidden && stage.querySelector("svg .drw-sheet-bg");
			const state = svg ? stage.dataset : canvas?.dataset;
			const count = selector => document.querySelectorAll(selector).length;
			return {
				renderer: svg ? "svg" : state?.renderer || "loading",
				webglProfile: svg ? null : state?.webglProfile,
				docType: svg ? "drawing" : state?.kind || "",
				boot: document.documentElement.dataset.boot || "loading",
				visible: !document.hidden,
                canvasOnly: document.documentElement.hasAttribute("data-native-canvas") &&
                    !document.querySelector("#app,#tabs,#commands,#panel-tree,#panel-props,#settings-modal,#statusbar"),
				width: svg ? stage.clientWidth : canvas?.width || 0,
				height: svg ? stage.clientHeight : canvas?.height || 0,
                projection: svg ? null : state?.projection,
                selectionFilters: !svg && state?.filters ? state.filters.split(" ") : null,
                dpr: window.devicePixelRatio || 1,
                navigation: !svg && state?.navigation ? {
                    ...JSON.parse(state.navigation),
                    ...(state.frameFence ? JSON.parse(state.frameFence) : {})
                } : null,
				revision: Number(state?.revision || 0),
                visibleSurfaces: Number(state?.surfaces || 0),
				docId: state?.doc || "",
				features: Number(canvas?.dataset.features || 0),
				datumPoints: count('.datum-marker.point:not(.trial)'),
                datumFrames: count('.datum-marker.frame:not(.trial)'),
                modelDimensions: count('.pmi-label:not(.trial)'),
                sketchCorners: Number(canvas?.dataset.sketchCorners || 0),
                cornerDimensions: Number(canvas?.dataset.cornerDimensions || 0),
                sketchIssues: Number(canvas?.dataset.sketchIssues || 0),
                sketchDimensions: Number(canvas?.dataset.sketchDimensions || 0),
                components: Number(canvas?.dataset.components || 0),
                assemblyLeaves: Number(state?.assemblyLeaves || 0),
                instancedCopies: Number(state?.instancedCopies || 0),
				mates: Number(canvas?.dataset.mates || 0),
				views: count('#drawing-stage .drw-view'),
				rasterViews: count('#drawing-stage .drw-view image.drw-shaded'),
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
		for _, key := range []string{"webglProfile", "width", "height", "dpr", "projection", "selectionFilters", "navigation", "revision", "docId", "docType", "visible", "canvasOnly", "boot", "features", "visibleSurfaces", "datumPoints", "datumFrames", "modelDimensions", "sketchCorners", "cornerDimensions", "sketchIssues", "sketchDimensions", "components", "assemblyLeaves", "instancedCopies", "mates", "views", "rasterViews", "dimensions", "controls", "finishes"} {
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
	case "adaptive2x-fence":
		mode = `"adaptive2x-fence"`
	case "fixed2x-fence":
		mode = `"fixed2x-fence"`
	case "reset":
		mode = `"reset"`
	case "", "native":
	default:
		return false
	}
	ok, err := canvasPage(w).EvalContext(ctx, `
        (() => {
            const canvas = document.getElementById("canvas");
            if (!canvas) return false;
            const probe = `+mode+`;
            const mode = probe.replace(/-fence$/, "");
            delete canvas.dataset.frameFence;
            canvas.dispatchEvent(new CustomEvent("opensolid-test-buffer", { detail: mode }));
            if (mode === "reset") return true;
            if (canvas.hidden || document.hidden) return false;
            delete canvas.dataset.navigation;
            const revision = canvas.dataset.revision;
            const deadline = performance.now() + 5000;
            let n = 0;
            const pan = deltaX => canvas.dispatchEvent(new WheelEvent("wheel", {deltaX, deltaMode: 0}));
            // In a separate pass, allow only one outstanding input. A signalled
            // fence includes the draw and WebKit scheduling, but not scanout.
            const gl = mode === probe ? null : canvas.getContext("webgl2");
            if (mode !== probe && !gl) return false;
            const total = gl ? 28 : 36;
            const times = [];
            const afterDraw = start => {
                const fence = gl.fenceSync(gl.SYNC_GPU_COMMANDS_COMPLETE, 0);
                if (!fence) return;
                gl.flush();
                const check = () => {
                    const state = gl.clientWaitSync(fence, 0, 0);
                    if (state === gl.TIMEOUT_EXPIRED && performance.now() < deadline) {
                        setTimeout(check, 1);
                        return;
                    }
                    gl.deleteSync(fence);
                    if (revision !== canvas.dataset.revision || gl.getError() !== gl.NO_ERROR ||
                        (state !== gl.ALREADY_SIGNALED && state !== gl.CONDITION_SATISFIED)) return;
                    if (n > 4) times.push(performance.now() - start);
                    if (n < total) return tick();
                    times.sort((a,b) => a-b);
                    const pct = p => +times[Math.ceil(times.length*p)-1].toFixed(2);
                    canvas.dataset.frameFence = JSON.stringify({fenceFrames:times.length,
                        fenceMedianMs:pct(.5), fenceP95Ms:pct(.95)});
                };
                setTimeout(check, 0);
            };
            const tick = () => {
                if (revision !== canvas.dataset.revision) return;
                if (performance.now() > deadline) {
                    // Restore the exact initial position if a slow test
                    // runner only delivered a prefix of the sequence.
                    if (n > 0) pan(-2 * Math.min(n,total-n));
                    return;
                }
                // Shift+wheel is accelerated zoom. A native two-finger
                // pan is an unmodified horizontal pixel delta.
                if (gl) {
                    const start = performance.now();
                    canvas.addEventListener("opensolid-test-painted", () => afterDraw(start), {once:true});
                }
                pan(n < total/2 ? 2 : -2);
                if (++n < total && !gl) {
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
