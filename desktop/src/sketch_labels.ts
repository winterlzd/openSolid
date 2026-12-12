import type { Vec2 } from "./mygo";

export type LabelObstacle = { left: number; right: number; top: number; bottom: number };

// A screen-only displacement keeps dimension labels clickable beneath the
// floating toolbars. It must never become a persisted annotation position.
export function placeSketchLabel(
  p: Vec2, w: number, h: number, width: number, height: number, blocked: LabelObstacle[],
): Vec2 {
  const rx = Math.min(w / 2 + 3, width / 2), ry = Math.min(h / 2 + 3, height / 2);
  const clamp = (x: number, y: number) => ({
    x: Math.max(rx, Math.min(width - rx, x)), y: Math.max(ry, Math.min(height - ry, y)),
  });
  const overlaps = (q: Vec2, b: LabelObstacle) => q.x > b.left - rx && q.x < b.right + rx && q.y > b.top - ry && q.y < b.bottom + ry;
  const initial = clamp(p.x, p.y);
  const hit = blocked.find(b => overlaps(initial, b));
  let best = initial;
  if (hit) {
    let distance = Infinity;
    for (const q of [
      clamp(initial.x, hit.bottom + ry), clamp(initial.x, hit.top - ry),
      clamp(hit.left - rx, initial.y), clamp(hit.right + rx, initial.y),
    ]) {
      const d = Math.hypot(q.x - p.x, q.y - p.y);
      if (d < distance && !blocked.some(b => overlaps(q, b))) {
        best = q;
        distance = d;
      }
    }
  }
  return best;
}
