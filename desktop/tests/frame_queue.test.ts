import { afterEach, beforeEach, expect, test } from "bun:test";
import { FrameQueue, HoverPreview } from "../src/frame_queue";

const frames = new Map<number, FrameRequestCallback>();
const timers = new Map<number, () => void>();
const initial = Object.getOwnPropertyDescriptor(globalThis, "window");
let serial = 0;
let timerDelay = 0;

beforeEach(() => {
  serial = 0; // zero also has to be a valid handle
  frames.clear();
  timers.clear();
  Object.defineProperty(globalThis, "window", {
    configurable: true,
    value: {
      requestAnimationFrame(cb: FrameRequestCallback) {
        frames.set(serial, cb);
        return serial++;
      },
      cancelAnimationFrame(id: number) { frames.delete(id); },
      setTimeout(cb: () => void, ms: number) { timerDelay = ms; timers.set(serial, cb); return serial++; },
      clearTimeout(id: number) { timers.delete(id); },
    },
  });
});

afterEach(() => {
  if (initial) Object.defineProperty(globalThis, "window", initial);
  else Reflect.deleteProperty(globalThis, "window");
});

function frame() {
  const callbacks = Array.from(frames.values());
  frames.clear();
  callbacks.forEach(cb => cb(100));
}

test("software preselection waits for a stable target and consumes only the latest input", () => {
  let events = 0;
  const hover = new HoverPreview<number | null>(() => events++);
  hover.defer("face/a",1);
  const first = [...timers.values()][0]!;
  hover.defer("face/a",1);
  expect([...timers.values()]).toEqual([first]); // moving on the same face does not restart the timer
  expect(hover.take()).toBeUndefined();
  hover.defer("face/b",2);
  first(); // expired while a frame was being drawn
  expect(events).toBe(0);
  [...timers.values()][0]!();
  expect(events).toBe(1);
  hover.defer("face/c",3); // newer input precedes paint
  expect(hover.take()).toBeUndefined();
  [...timers.values()][0]!();
  expect(hover.take()).toEqual({key:"face/c",value:3});
  expect(hover.take()).toBeUndefined();
  expect(timers.size).toBe(0);
  hover.defer("",null);
  [...timers.values()][0]!();
  expect(hover.take()).toEqual({key:"",value:null});
  hover.defer("face/a",1);
  const current=[...timers.values()][0]!;
  hover.cancel();
  current();
  expect(hover.take()).toBeUndefined();
  expect(timers.size).toBe(0);
  expect(events).toBe(3);
});

test("coalesce changes into one frame, then idle", () => {
  let paints = 0;
  const q = new FrameQueue(() => paints++);
  q.request();
  q.request(true);
  q.request(true);
  expect(frames.size).toBe(1);
  expect(timers.size).toBe(1);
  frame();
  expect(timers.size).toBe(0);
  expect(frames.size).toBe(0);
  expect(paints).toBe(1);
});

test("a stalled document still paints its newest revision exactly once", () => {
  let revision = 0;
  const shown: number[] = [];
  const q = new FrameQueue(() => shown.push(revision));
  q.request();
  expect(timers.size).toBe(0);
  for (revision = 1; revision <= 10; revision++) q.request(true);
  revision = 10;
  expect(timers.size).toBe(1);
  Array.from(timers.values())[0]!();
  frame(); // WebView resumes
  expect(shown).toEqual([10]);
  expect(timers.size).toBe(0);
});

test("keep invalidation from inside a draw, cancel on dispose", () => {
  let paints = 0;
  const q = new FrameQueue(() => {
    if (++paints < 3) q.request();
  });
  q.request();
  frame();
  frame();
  frame();
  expect(paints).toBe(3);
  q.request(true);
  q.dispose();
  q.request();
  frame();
  expect(paints).toBe(3);
  expect(frames.size).toBe(0);
  expect(timers.size).toBe(0);
});

test("an input burst produces its preview in the same RAF, unchanged hovers skip drawing", () => {
  const events: string[] = [];
  let changed = false;
  const q = new FrameQueue(() => events.push("paint"), () => {
    events.push("input");
    if (changed) { q.request(); q.request(true); }
  });
  q.requestInput();
  q.requestInput();
  frame();
  expect(events).toEqual(["input"]);
  changed = true;
  q.requestInput();
  q.requestInput();
  frame();
  expect(events).toEqual(["input", "input", "paint"]);
  expect(frames.size).toBe(0);
  expect(timers.size).toBe(0);
  q.requestInput();
  q.request(true);
  expect(timers.size).toBe(1);
  frame();
  expect(events.slice(3)).toEqual(["input", "paint"]);
  expect(frames.size).toBe(0);
  expect(timers.size).toBe(0);
});

import { NavigationMotion, softwareRasterizer, viewportPixelRatio } from "../src/navigation";

test("navigation preserves the CSS viewport, avoids small screens and caps Retina fill", () => {
  expect(viewportPixelRatio(1200, 700, 2, false)).toBe(2);
  expect(viewportPixelRatio(1200, 700, 2, true)).toBeLessThanOrEqual(1.4);
  expect(viewportPixelRatio(400, 400, 2, true, true)).toBe(2);
  expect(viewportPixelRatio(1200, 750, 1, true, true)).toBe(1);
  expect(viewportPixelRatio(1200, 750, 2, true, true)).toBe(1);
  expect(viewportPixelRatio(1200, 750, 2, false, true)).toBe(2);
  expect(viewportPixelRatio(400, 400, 2, true)).toBe(2);
  expect(viewportPixelRatio(1200, 700, 1, true)).toBe(1);
  expect(viewportPixelRatio(1600, 1000, 2, false) ** 2 * 1600000).toBeCloseTo(4200000);
  expect(viewportPixelRatio(1600, 1000, 2, true) ** 2 * 1600000).toBeCloseTo(1650000);
  expect(viewportPixelRatio(3000, 2400, 3, true)).toBe(1);
});

test("Linux software navigation bounds fill rate and restores the original DPR", () => {
  for (const renderer of ["Mesa Intel(R) Xe Graphics", "llvmpipe (LLVM)", "ANGLE (SwiftShader Device)", "WebKit WebGL"]) {
    const gl = { getExtension: () => null, getParameter: () => renderer } as unknown as WebGL2RenderingContext;
    expect(softwareRasterizer(gl)).toBe(renderer.startsWith("llvmpipe") || renderer.includes("SwiftShader"));
  }
  expect(viewportPixelRatio(400, 400, 1, true, true, true)).toBe(1);
  expect(viewportPixelRatio(1200, 750, 2, true, true, true)**2 * 900000).toBeCloseTo(640000);
  expect(viewportPixelRatio(1200, 750, 2, false, true, true)).toBe(2);
  expect(viewportPixelRatio(1920, 1080, 1, true, true, true)).toBe(.625);
  expect(viewportPixelRatio(1920, 1080, 1, false, true, true)).toBe(1);
  expect(viewportPixelRatio(1920, 1080, 1, true, true, false)).toBe(1);
});

test("one wheel notch stays sharp, bursts settle once on release or inactivity", () => {
  let restored = 0;
  const motion = new NavigationMotion(() => restored++);
  motion.moved(0);
  motion.moved(300);
  expect(motion.moving).toBe(false);
  motion.moved(310);
  motion.moved(330);
  expect(timers.size).toBe(1);
  expect(motion.moving).toBe(true);
  [...timers.values()][0]!();
  frame();
  expect(motion.moving).toBe(false);
  expect(restored).toBe(1);
  motion.moved(610);
  motion.moved(630);
  motion.end();
  motion.end();
  expect(timers.size).toBe(0);
  expect(restored).toBe(2);
});

test("a second notch replaces the shorter software preview timeout", () => {
  let restored = 0;
  const motion = new NavigationMotion(() => restored++);
  motion.moved(0, true, 80);
  expect(timerDelay).toBe(80);
  motion.moved(48, true);
  expect(timerDelay).toBe(190);
  expect(timers.size).toBe(1);
  [...timers.values()][0]!();
  frame();
  expect(restored).toBe(1);
});

test("a held middle button keeps resolution stable across a slow frame", () => {
  let restored = 0;
  const motion = new NavigationMotion(() => restored++);
  motion.moved(0);
  motion.moved(28);
  motion.drag();
  motion.moved(350);
  motion.drag();
  expect(timers.size).toBe(0);
  expect(motion.moving).toBe(true);
  expect(restored).toBe(0);
  motion.end();
  motion.end();
  expect(motion.moving).toBe(false);
  expect(restored).toBe(1);
});

test("dimension drag settles once after release and a new grab supersedes it", () => {
  let restored=0;
  const motion=new NavigationMotion(()=>restored++);
  motion.settleDrag(0);
  expect(motion.moving).toBe(false);
  motion.drag();
  motion.settleDrag(40);
  expect(motion.moving).toBe(true);
  expect(timers.size).toBe(1);
  [...timers.values()][0]!();
  motion.drag();
  frame();
  expect(restored).toBe(0);
  expect(timers.size+frames.size).toBe(0);
  motion.settleDrag(280);
  [...timers.values()][0]!();
  frame();
  expect(restored).toBe(1);
  expect(motion.moving).toBe(false);
});

test("slow trackpad input cancels a pending full-size restoration before the next draw", () => {
  let restored = 0;
  const motion = new NavigationMotion(() => restored++);
  motion.moved(100,true);
  expect(motion.moving).toBe(true);
  for (let i=1;i<=6;i++) {
    // A 500 ms frame can let the 190 ms timer expire before input
    // arrives. Resizing back and forth at this point starves the renderer.
    [...timers.values()][0]!();
    expect(motion.moving).toBe(true);
    expect(frames.size).toBe(1);
    motion.moved(100+i*500);
    frame();
    expect(restored).toBe(0);
    expect(motion.moving).toBe(true);
  }
  [...timers.values()][0]!();
  frame();
  expect(motion.moving).toBe(false);
  expect(restored).toBe(1);
  expect(timers.size + frames.size).toBe(0);
});

test("a native display tick consumes one coalesced frame and stalls revert to RAF", () => {
  const events = new EventTarget();
  const doc = Object.getOwnPropertyDescriptor(globalThis, "document");
  Object.defineProperty(globalThis, "document", { configurable: true, value: { hidden: false } });
  let requests = 0, painted = 0;
  Object.assign(window, {
    addEventListener: events.addEventListener.bind(events),
    removeEventListener: events.removeEventListener.bind(events),
    webkit: { messageHandlers: { openSolidDisplay: { postMessage: () => requests++ } } },
  });
  const q = new FrameQueue(() => painted++);
  const tick = () => events.dispatchEvent(new Event("opensolid-display-frame"));
  try {
    q.request();
    q.request();
    expect(requests).toBe(1);
    expect(frames.size).toBe(0);
    tick();
    tick();
    expect(painted).toBe(1);
    expect(q.displayLinked).toBeTrue();
    expect(timers.size).toBe(0);
    q.request();
    Array.from(timers.values())[0]!();
    tick();
    frame();
    expect(painted).toBe(2);
    expect(q.displayLinked).toBeFalse();
    q.request();
    q.dispose();
    tick();
    expect(painted).toBe(2);
  } finally {
    q.dispose();
    if (doc) Object.defineProperty(globalThis, "document", doc);
    else Reflect.deleteProperty(globalThis, "document");
  }
});
