import type { Vec2 } from "./mygo";

export type SketchPointer = { x: number; y: number; sketch: Vec2 | null; shift?: boolean; ctrl?: boolean; button?: number };

/** A new stroke must first leave the endpoint. Jitter inside it is not a return. */
export class ArcTransition {
  private phase: "initial" | "away" | "returned" = "initial";

  reset() { this.phase = "initial"; }

  move(pixels: number) {
    if (pixels < 8 && this.phase === "away") this.phase = "returned";
    if (pixels <= 14) return false;
    const toggle = this.phase === "returned";
    this.phase = "away";
    return toggle;
  }
}

/** Accumulate the signed sweep. Taking just atan2(end - start) loses major arcs. */
export class ArcSweep {
  private angle = 0;
  private sweep = 0;

  start(center: Vec2, start: Vec2) {
    this.angle = Math.atan2(start.y - center.y, start.x - center.x);
    this.sweep = 0;
  }

  move(center: Vec2, p: Vec2) {
    if (Math.hypot(p.x - center.x, p.y - center.y) < 1e-9) return;
    const a = Math.atan2(p.y - center.y, p.x - center.x);
    this.sweep += Math.atan2(Math.sin(a - this.angle), Math.cos(a - this.angle));
    this.angle = a;
  }

  get ccw() { return this.sweep >= 0; }
}

export function squareCorner(a: Vec2, cursor: Vec2): Vec2 {
  const dx = cursor.x - a.x, dy = cursor.y - a.y;
  const side = Math.max(Math.abs(dx), Math.abs(dy));
  return { x: a.x + Math.sign(dx || 1) * side, y: a.y + Math.sign(dy || 1) * side };
}

export function squareThird(a: Vec2, b: Vec2, cursor: Vec2): Vec2 {
  const dx = b.x - a.x, dy = b.y - a.y;
  const sign = dx * (cursor.y - b.y) - dy * (cursor.x - b.x) < 0 ? -1 : 1;
  return { x: b.x - sign * dy, y: b.y + sign * dx };
}
