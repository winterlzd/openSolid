import type { Vec2 } from "./mygo";

// Reflect the picked contact in the centre line to find the other one.
// This is only a drawing preview. Go constructs and checks both exact arcs.
export function diskPairPreview(kind: "lens" | "crescent", a: Vec2, b: Vec2, p: Vec2) {
  const dx = b.x - a.x, dy = b.y - a.y;
  const spacing = Math.hypot(dx, dy);
  const ra = Math.hypot(p.x - a.x, p.y - a.y), rb = Math.hypot(p.x - b.x, p.y - b.y);
  const tolerance = 1e-4; // cad.exactEndpointTol
  if (!Number.isFinite(ra + rb + spacing) ||
      ra + rb - spacing <= tolerance || spacing - Math.abs(ra - rb) <= tolerance) return null;
  const nx = -dy / spacing, ny = dx / spacing;
  const h = (p.x - a.x) * nx + (p.y - a.y) * ny;
  if (Math.abs(h) <= tolerance) return null;
  const other = { x: p.x - 2 * h * nx, y: p.y - 2 * h * ny };
  const subtract = kind === "crescent";
  const [start, end] = (h > 0) === subtract ? [p, other] : [other, p];
  return { ra, rb, start, end, innerCCW: !subtract };
}
