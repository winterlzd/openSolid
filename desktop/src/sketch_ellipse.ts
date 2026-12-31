import type { Entity, Vec2 } from "./mygo";

const turn = 2 * Math.PI;
const minAngle = 1e-6;

// Match cad.directedSketchSpan without iterating through extra turns.
export function directedSketchSpan(start: number, end: number, cw = false): number {
  const delta = end - start;
  if (cw && delta >= 0) return delta % turn - turn;
  if (!cw && delta <= 0) return delta % turn + turn;
  return delta;
}

function isTrimmed(e: Entity): boolean {
  // Both angles use omitempty. A missing end can mean a trim ending at zero.
  const delta = Math.abs((e.endAngle ?? 0) - (e.startAngle ?? 0));
  return delta > minAngle && delta < turn - minAngle;
}

export function sampleSketchEllipse(e: Entity, fullSegments: 48 | 72 = 72): Vec2[] {
  const c = e.pts[0], rx = e.rx ?? 0, ry = e.ry ?? 0, rotation = e.rotation ?? 0;
  if (!c || rx <= 0 || ry <= 0 || !Number.isFinite(c.x) || !Number.isFinite(c.y) ||
      !Number.isFinite(rx) || !Number.isFinite(ry) || !Number.isFinite(rotation) ||
      !Number.isFinite((e.endAngle ?? 0) - (e.startAngle ?? 0))) return [];
  const trimmed = isTrimmed(e);
  const start = trimmed ? (e.startAngle ?? 0) : 0;
  const end = trimmed ? (e.endAngle ?? 0) : 0;
  const span = trimmed ? directedSketchSpan(start, end, e.cw) : turn;
  // Use the same samples for displaying and picking a finite arc.
  const n = trimmed ? 72 : fullSegments;
  const cs = Math.cos(rotation), sn = Math.sin(rotation);
  const out: Vec2[] = [];
  for (let i = 0; i <= n; i++) {
    const a = i === n ? end : start + span * i / n;
    const x = rx * Math.cos(a), y = ry * Math.sin(a);
    out.push({ x: (x * cs - y * sn) + c.x, y: (x * sn + y * cs) + c.y });
  }
  return out;
}

// Only the kernel can determine whether other edges close a trimmed arc.
export function appendClosedEllipseTriangles(out: number[], e: Entity): void {
  const c = e.pts[0];
  if (!c || e.construction || isTrimmed(e)) return;
  const points = sampleSketchEllipse(e, 48);
  for (let i = 1; i < points.length; i++) {
    const a = points[i - 1]!, b = points[i]!;
    out.push(c.x, c.y, a.x, a.y, b.x, b.y);
  }
}
