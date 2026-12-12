import { afterEach, beforeEach, expect, test } from "bun:test";
import { FrameQueue } from "../src/frame_queue";

const frames = new Map<number, FrameRequestCallback>();
const timers = new Map<number, () => void>();
const initial = Object.getOwnPropertyDescriptor(globalThis, "window");
let serial = 0;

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
      setTimeout(cb: () => void) { timers.set(serial, cb); return serial++; },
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
