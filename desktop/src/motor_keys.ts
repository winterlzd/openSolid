import type { MotionStudy } from "./mygo";

// MotorKey validates JSON itself in Go. MyGo intentionally exposes custom
// unmarshalers as unknown so narrow the shape at the snapshot boundary.
export interface MotorKey { time: number; percent: number }
export type MotorSettings = Omit<MotionStudy, "keys"> & { keys?: MotorKey[] };
export function readMotorKeys(values: unknown[]): MotorKey[] {
  return values.map(value => {
    if (!value || typeof value !== "object" || !("time" in value) || !("percent" in value) ||
        typeof value.time !== "number" || typeof value.percent !== "number") {
      throw new Error("无法读取马达关键帧");
    }
    return { time:value.time, percent:value.percent };
  });
}

export const maxKeys = 32;
const gap = .0001;
const roundTime = (n: number) => Number(n.toFixed(9));
const clamp = (n: number, a: number, b: number) => Math.max(a, Math.min(b, n));

export function motorPattern(duration: number, kind: "ramp" | "reverse" | "dwell" = "ramp"): MotorKey[] {
  const knots = kind === "reverse" ? [[0,0],[.25,100],[.5,100],[.75,-100],[1,0]] :
    kind === "dwell" ? [[0,0],[.2,100],[.4,0],[.6,0],[.8,-100],[1,0]] :
    [[0,0],[.25,100],[.75,100],[1,0]];
  return knots.map(([u, percent]) => ({time:u === 1 ? duration : roundTime(u!*duration), percent:percent!}));
}

// Keep the shape while editing duration. Scale from the last valid endpoint,
// as a number field can temporarily be empty (NaN) during keyboard entry.
export function rescaleKeys(keys: MotorKey[] | undefined, duration: number) {
  if (!keys?.length) return motorPattern(duration);
  const old = keys.at(-1)!.time;
  if (old === duration || !Number.isFinite(duration) || duration < .05 || duration > 600) return keys;
  return keys.map(({time,percent},i) => ({
    time: i === keys.length-1 ? duration : roundTime(time/old*duration), percent
  }));
}

export function motorKeyError(keys: MotorKey[], duration: number): string {
  if (keys.length < 2 || keys.length > maxKeys) return "需要 2 至 32 个关键帧";
  if (keys[0]!.time !== 0 || keys.at(-1)!.time !== duration) return "首末帧需对应起止时间";
  for (const [i,k] of keys.entries()) {
    if (!Number.isFinite(k.time) || k.time < 0 || k.time > duration) return `请检查第 ${i+1} 帧时刻`;
    if (i > 0 && k.time - keys[i-1]!.time < gap - 1e-12) return `第 ${i+1} 帧须比前一帧至少晚 0.0001 秒`;
    if (!Number.isFinite(k.percent) || Math.abs(k.percent) > 100) return `第 ${i+1} 帧速度应在 −100% 至 100% 之间`;
  }
  return keys.some(k => k.percent !== 0) ? "" : "至少一个关键帧的速度应非零";
}

// Insert between i and i+1. A plain table insertion preserves the integral.
export function insertMotorKey(keys: MotorKey[], i: number, point?: MotorKey): MotorKey[] {
  const a = keys[i], b = keys[i+1];
  if (!a || !b || keys.length >= maxKeys || b.time-a.time < 2*gap-1e-12) return keys;
  const mid = point ?? {time:roundTime((a.time+b.time)/2), percent:(a.percent+b.percent)/2};
  if (!Number.isFinite(mid.time) || mid.time < a.time+gap-1e-12 || mid.time > b.time-gap+1e-12 ||
      !Number.isFinite(mid.percent) || Math.abs(mid.percent) > 100) return keys;
  return [...keys.slice(0,i+1), mid, ...keys.slice(i+1)];
}

// Endpoints can change speed but never time. Dragging must not reorder keys.
export function moveMotorKey(keys: MotorKey[], i: number, time: number, percent: number): MotorKey {
  const prev = keys[i-1], next = keys[i+1];
  return {
    time:prev && next ? clamp(roundTime(time), prev.time+gap, next.time-gap) : keys[i]!.time,
    percent:clamp(percent,-100,100)
  };
}

export function motorTurns(keys: MotorKey[], rpm: number) {
  let turns = 0;
  for (let i=1; i<keys.length; i++) {
    const a=keys[i-1]!, b=keys[i]!;
    turns += (a.percent+b.percent) * (b.time-a.time) * rpm / 12000;
  }
  return turns;
}
