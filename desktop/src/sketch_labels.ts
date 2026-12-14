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

// Relation icons stay about 15 CSS pixels from their entity as the camera
// zooms. Never let the icon capture clicks meant for a dimension or endpoint.
const glyphOffsets = [
  [0,-15], [18,-15], [-18,-15], [0,15], [18,15], [-18,15], [18,0], [-18,0],
] as const;
export function placeRelationGlyph(
  anchor: Vec2, slot: number, width: number, height: number, blocked: LabelObstacle[],
): Vec2 {
  for (let i = 0; i < glyphOffsets.length; i++) {
    const [dx,dy] = glyphOffsets[(slot+i) % glyphOffsets.length]!;
    const x = anchor.x+dx, y = anchor.y+dy;
    if (x < 8 || y < 8 || x > width-8 || y > height-8) continue;
    if (!blocked.some(b => x > b.left-9 && x < b.right+9 && y > b.top-9 && y < b.bottom+9)) {
      return {x,y};
    }
  }
  // In a dense cluster, maintain access to the relationship without placing
  // it directly over its own endpoint.
  return placeSketchLabel({x: anchor.x+slot*18, y: anchor.y-16},15,15,width,height,blocked);
}
