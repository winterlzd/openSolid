// Keep camera, picking and labels in CSS pixels. The lower floor applies
// only while navigating on a known software rasterizer.
export function viewportPixelRatio(width: number, height: number, dpr: number, moving: boolean,
                                   singleScale = false, software = false) {
  const area = Math.max(1, width * height);
  const full = Math.max(1, Math.min(dpr || 1, 2, Math.sqrt(4_200_000 / area)));
  if (moving && software) {
    const target = Math.max(.625, Math.min(1, Math.sqrt(640_000 / area)));
    return target < full * .89 ? target : full;
  }
  if (!moving || area * full * full < 1_200_000) return full;
  // Choose the WebKit backing size before the first moving frame. A
  // second allocation mid-gesture can block on pending draws.
  const reduced = singleScale ? 1 : Math.max(1, Math.min(1.4, Math.sqrt(1_650_000 / area)));
  // Buffer resize has a cost. Skip it when it would save <20% of the pixels.
  return reduced < full * 0.89 ? reduced : full;
}

export function softwareRasterizer(gl: WebGL2RenderingContext): boolean {
  // Extension availability varies by WebKit version and privacy settings.
  // Query once at setup, never synchronously query the driver during a drag.
  try {
    const info = gl.getExtension("WEBGL_debug_renderer_info");
    const renderer = gl.getParameter(info?.UNMASKED_RENDERER_WEBGL ?? gl.RENDERER);
    return /llvmpipe|softpipe|swiftshader|software rasterizer|swrast|microsoft basic render driver|\bwarp\b/i.test(renderer ?? "");
  } catch { return false; }
}

// Antialiasing is immutable once a context owns the viewport canvas.
// A disposable 1x1 context lets high-DPI software drivers avoid multiplying
// their physical sample count. A missing driver string is not evidence of
// software rendering. Never downsample the actual drawing buffer here.
export function singleSampleSoftware(dpr: number, policy: "auto" | "speed" | "quality",
                                     create: () => HTMLCanvasElement = () => document.createElement("canvas")) {
  if (policy === "quality" || (policy === "auto" && !(dpr >= 2))) return false;
  let probe: WebGL2RenderingContext | null = null;
  try {
    const canvas = create();
    canvas.width = canvas.height = 1;
    probe = canvas.getContext("webgl2", { antialias:false, alpha:false, stencil:true, powerPreference:"high-performance" });
    return !!probe && softwareRasterizer(probe);
  } catch { return false; }
  finally {
    try { probe?.getExtension("WEBGL_lose_context")?.loseContext(); }
    catch { /* Some WebViews deny explicit context loss. */ }
  }
}

// A single wheel notch should not reallocate the drawing buffer twice.
// Wheel inertia has no pointerup. A captured navigation drag does: only
// restore on release/cancel so one slow frame cannot resize twice.
export class NavigationMotion {
  private last = -Infinity;
  private timer?: number;
  private settleFrame?: number;
  private dragging = false;

  constructor(private readonly restore: () => void) {}

  get moving() {
    return this.dragging || this.timer !== undefined || this.settleFrame !== undefined;
  }

  private cancelSettle() {
    window.clearTimeout(this.timer);
    this.timer = undefined;
    if (this.settleFrame !== undefined) window.cancelAnimationFrame(this.settleFrame);
    this.settleFrame = undefined;
  }

  drag() {
    if (this.dragging) return;
    this.cancelSettle();
    this.dragging = true;
  }

  // Dimension previews can arrive shortly after pointerup. Keep the last
  // inexpensive frame until then, avoiding a full draw of the old geometry.
  settleDrag(now: number) {
    if (!this.dragging) return;
    this.dragging = false;
    this.moved(now, true);
  }

  moved(now: number, continuousInput = false, settleMs = 190) {
    if (this.dragging) return;
    const continuous = continuousInput || this.moving || now - this.last <= 140;
    this.last = now;
    if (!continuous) return;
    this.cancelSettle();
    this.timer = window.setTimeout(() => {
      // An expensive submission can delay every wheel event past the idle
      // timer. Let input for the next frame arrive before restoring. A new
      // event cancels this callback, even if the renderer was blocked.
      window.clearTimeout(this.timer);
      this.timer = undefined;
      const frame = window.requestAnimationFrame(() => {
        if (frame === this.settleFrame) this.end();
      });
      this.settleFrame = frame;
    }, settleMs);
  }

  end() {
    this.last = -Infinity;
    if (!this.moving) return;
    this.dragging = false;
    this.cancelSettle();
    this.restore();
  }
}

export type NavigationGesture = "orbit" | "roll" | "zoom" | "pan";

// Frame submission cadence, not GPU time or a physical display refresh rate.
// Keep only the last 180 intervals of a continuous gesture. Do no work at idle.
export class NavigationStats {
  private readonly intervals = new Float64Array(180);
  private count = 0;
  private previous?: number;
  private width = 0;
  private height = 0;
  private gesture?: NavigationGesture | "mixed";
  private readonly submit = new Float64Array(180);
  private submitted = 0;
  private slowStreak = 0;
  private constrained = false;

  // One resize or a pause in input is not sustained rendering pressure.
  // Latch until release so dense contours do not flicker in and out.
  get underPressure() { return this.constrained; }

  reset() {
    this.previous = undefined;
    this.count = 0;
    this.gesture = undefined;
    this.submitted = 0;
    this.slowStreak = 0;
    this.constrained = false;
  }

  record(now: number, width: number, height: number, gesture?: NavigationGesture, submitMs?: number) {
    if (gesture) this.gesture = !this.gesture || gesture === this.gesture ? gesture : "mixed";
    if (submitMs !== undefined) this.submit[this.submitted++ % this.submit.length] = submitMs;
    if (this.previous !== undefined && now > this.previous) {
      const dt = now - this.previous;
      this.intervals[this.count++ % this.intervals.length] = dt;
      this.slowStreak = dt > 24 || (submitMs ?? 0) > 12 ? this.slowStreak + 1 : 0;
      if (this.slowStreak >= 2) this.constrained = true;
    }
    this.previous = now;
    this.width = width;
    this.height = height;
  }

  finish() {
    const n = Math.min(this.count, this.intervals.length);
    const gesture = this.gesture;
    const submitted = Math.min(this.submitted,this.submit.length);
    this.reset();
    if (n < 3) return;
    const dt = this.intervals.slice(0, n).sort();
    const mean = dt.reduce((a, b) => a + b, 0) / n;
    const tenth = (v: number) => Math.round(v * 10) / 10;
    const work = this.submit.slice(0,submitted).sort();
    return {
      ...(gesture ? {gesture} : {}),
      ...(submitted ? {submitP95Ms:tenth(work[Math.ceil(.95 * submitted)-1]!)} : {}),
      over24Ms: dt.reduce((n, ms) => n + Number(ms > 24), 0),
      intervals: n, width: this.width, height: this.height,
      meanMs: tenth(mean), medianMs: tenth((dt[(n - 1) >> 1]! + dt[n >> 1]!) / 2),
      p95Ms: tenth(dt[Math.ceil(0.95 * n) - 1]!), fps: tenth(1000 / mean),
    };
  }
}

export type NavigationDelta =
  | { kind: "pan"; dx: number; dy: number }
  | { kind: "zoom"; x: number; y: number; logDistance: number };

export type NavigationKey = NavigationDelta | { kind: "rotate"; x: number; y: number; z: number };

type Modifiers = Pick<KeyboardEvent,"key"|"ctrlKey"|"metaKey"|"altKey"|"shiftKey">;

// Positive logDistance moves the perspective camera away from the object.
// A sheet uses the reciprocal of the same factor for its SVG transform.
export function viewKey(e: Modifiers, degrees: number, w: number, h: number): NavigationKey | null {
  const ctrl = e.ctrlKey || e.metaKey;
  if (e.key.toLowerCase() === "z" && !ctrl && !e.altKey) {
    return { kind:"zoom", x:w/2, y:h/2, logDistance:(e.shiftKey ? -1 : 1) * Math.log(1.25) };
  }
  const dx = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
  const dy = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : 0;
  if (!dx && !dy) return null;
  if (ctrl) {
    if (e.shiftKey || e.altKey) return null;
    return { kind:"pan", dx:dx*w*.05, dy:dy*h*.05 };
  }
  const step = (e.shiftKey ? 90 : degrees) * Math.PI/180;
  if (e.altKey) return dx ? { kind:"rotate", x:0, y:0, z:dx*step } : null;
  return { kind:"rotate", x:-dy*step, y:-dx*step, z:0 };
}

const limited = (v:number,max:number) => Math.max(-max,Math.min(v,max));

export class WheelNavigation {
  private panUntil = 0;
  private lastScale: number | undefined;

  wheel(e: Pick<WheelEvent,"deltaMode"|"deltaX"|"deltaY"|"ctrlKey"|"shiftKey">,
        now: number, x: number, y: number, reverse: boolean): NavigationDelta | null {
    if (this.lastScale !== undefined) return null; // don't count a native pinch twice
    const unit = e.deltaMode === 1 ? 18 : e.deltaMode === 2 ? 280 : 1;
    const dx = e.deltaX * unit, dy = e.deltaY * unit;
    if (!dx && !dy) return null;
    if (e.ctrlKey) {
      return dy ? { kind:"zoom", x, y, logDistance:limited(dy,120)*.0085 } : null;
    }
    if (!e.shiftKey && e.deltaMode === 0 && Math.abs(dx)>=.8) this.panUntil = now + 150;
    if (!e.shiftKey && (now<this.panUntil || Math.abs(dx)>.5)) return { kind:"pan", dx:-dx, dy:-dy };
    // Some WebViews deliver Shift+wheel as deltaX only.
    const amount = limited(dy || (e.shiftKey ? dx : 0),180);
    if (!amount) return null;
    return { kind:"zoom", x, y, logDistance:amount*(reverse ? -.0014 : .0014)*(e.shiftKey ? 3 : 1) };
  }

  beginPinch(scale: number) {
    this.panUntil = 0;
    this.lastScale = Number.isFinite(scale) && scale>0 ? scale : 1;
  }

  pinch(scale: number, x: number, y: number): NavigationDelta | null {
    if (this.lastScale === undefined || !Number.isFinite(scale) || scale<=0) return null;
    const logDistance = Math.log(this.lastScale/scale);
    this.lastScale = scale;
    return logDistance ? { kind:"zoom", x, y, logDistance } : null;
  }

  reset() {
    this.lastScale = undefined;
    this.panUntil = 0;
  }

  // WebKit exposes a cumulative GestureEvent.scale. The browser controls
  // page zoom unless the listeners are explicitly non-passive.
  bindPinch(element: Element, onChange: (delta: NavigationDelta) => void) {
    type Gesture = MouseEvent & { scale: number };
    const start = (event: Event) => {
      event.preventDefault();
      this.beginPinch((event as Gesture).scale);
    };
    const change = (event: Event) => {
      event.preventDefault();
      const e = event as Gesture;
      const rect = element.getBoundingClientRect();
      const x = e.clientX-rect.left, y = e.clientY-rect.top;
      const delta = this.pinch(e.scale, x>=0 && x<rect.width ? x : rect.width/2,
                                      y>=0 && y<rect.height ? y : rect.height/2);
      if (delta) onChange(delta);
    };
    const end = (event: Event) => {
      event.preventDefault();
      this.reset();
    };
    element.addEventListener("gesturestart", start, { passive:false });
    element.addEventListener("gesturechange", change, { passive:false });
    element.addEventListener("gestureend", end, { passive:false });
    return () => {
      element.removeEventListener("gesturestart", start);
      element.removeEventListener("gesturechange", change);
      element.removeEventListener("gestureend", end);
      this.reset();
    };
  }
}

// Sum events on the same anchor before raycasting. Never fold a pan into
// a zoom or combine gestures with substantially different pointer positions.
export function mergeNavigation(a: NavigationDelta, b: NavigationDelta): NavigationDelta | null {
  if (a.kind==="pan" && b.kind==="pan") return { kind:"pan", dx:a.dx+b.dx, dy:a.dy+b.dy };
  if (a.kind==="zoom" && b.kind==="zoom" && Math.abs(a.x-b.x)<1 && Math.abs(a.y-b.y)<1 &&
      Math.sign(a.logDistance)===Math.sign(b.logDistance)) {
    return { ...b, logDistance:a.logDistance+b.logDistance };
  }
  return null;
}
