import type { Entity, Vec2 } from "./mygo";

export type CornerPick =
  | { kind: "pair"; a: string; b: string }
  | { kind: "line"; id: string }
  | { kind: "blocked"; reason: string }
  | { kind: "none" };

type Screen = Vec2 & { behind?: boolean };

// Screen-space tolerance selects a vertex. Its incident lines must share
// the same sketch coordinate, even at low zoom or in an oblique view.
export function pickSketchCorner(
  entities: readonly Entity[],
  generated: ReadonlySet<string>,
  cursor: Vec2,
  project: (point: Vec2) => Screen,
  first: string | null,
  tolerance = 9,
): CornerPick {
  let vertex: Vec2 | null = null;
  let pointDistance = tolerance;
  let lineDistance = tolerance;
  let side: Entity | null = null;
  const candidates = entities.filter((e) => e.kind === "line" && !e.construction && e.pts.length === 2);
  for (const e of candidates) {
    const a = project(e.pts[0]!);
    const b = project(e.pts[1]!);
    if (a.behind || b.behind) continue;
    for (const [i, p] of [a, b].entries()) {
      const d = Math.hypot(cursor.x - p.x, cursor.y - p.y);
      if (d < pointDistance) {
        pointDistance = d;
        vertex = e.pts[i]!;
      }
    }
    const dx = b.x - a.x, dy = b.y - a.y;
    const lenSq = dx * dx + dy * dy;
    if (lenSq < 1e-8) continue;
    const t = Math.max(0, Math.min(1, ((cursor.x - a.x) * dx + (cursor.y - a.y) * dy) / lenSq));
    const dist = Math.hypot(cursor.x - a.x - t * dx, cursor.y - a.y - t * dy);
    if (dist < lineDistance) {
      lineDistance = dist;
      side = e;
    }
  }
  const blocked = (e: Entity) => e.projection ? "请先断开转换引用" : generated.has(e.id) ? "请选原始直线" : "";
  if (vertex) {
    const v = vertex;
    const joined = candidates.filter((e) => e.pts.some((p) => Math.hypot(v.x - p.x, v.y - p.y) <= 1e-4));
    if (joined.length > 2) return { kind: "blocked", reason: "拐点有分支，请先修剪" };
    if (joined.length === 2 && (!first || joined.some((e) => e.id === first))) {
      const reason = joined.map(blocked).find(Boolean);
      if (reason) return { kind: "blocked", reason };
      if (joined[1]!.id === first) joined.reverse();
      return { kind: "pair", a: joined[0]!.id, b: joined[1]!.id };
    }
  }
  if (!side) return { kind: "none" };
  const reason = blocked(side);
  if (reason) return { kind: "blocked", reason };
  if (first && side.id !== first) return { kind: "pair", a: first, b: side.id };
  return { kind: "line", id: side.id };
}

// A pair of lines or a point and line uses the foot of the normal.
// The dimension's annotation stays aligned with the measured distance.
export function normalWitness(
  base: readonly Vec2[], other: Vec2, cursor?: Vec2, slide = false,
): [Vec2, Vec2] | null {
  if (base.length < 2) return null;
  const [a, b] = [base[0]!, base[1]!];
  const dx = b.x - a.x, dy = b.y - a.y, l2 = dx * dx + dy * dy;
  if (l2 < 1e-12) return null;
  const along = (p: Vec2) => ((p.x - a.x) * dx + (p.y - a.y) * dy) / l2;
  const t = along(other), u = slide && cursor ? along(cursor) : t;
  return [
    { x: a.x + u * dx, y: a.y + u * dy },
    { x: other.x + (u - t) * dx, y: other.y + (u - t) * dy },
  ];
}
