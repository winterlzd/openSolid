import type { Vec2 } from "./mygo";

// Match the kernel's centripetal Catmull–Rom knots and mirrored open ends.
// These samples are for preview, hit testing and display only. Exact exchange
// constructs cubic spans directly from the document's original fit points.
export function sampleSpline(points: readonly Vec2[], closed = false): Vec2[] {
  const n = points.length;
  if (n < 3) return points.slice();

  const mirror = (a: Vec2, b: Vec2) => ({ x: 2 * a.x - b.x, y: 2 * a.y - b.y });
  const first = points[0]!, last = points[n - 1]!;
  const p = closed
    ? [last, ...points, first, points[1]!]
    : [mirror(first, points[1]!), ...points, mirror(last, points[n - 2]!)];
  const knots = [0];
  for (let i = 1; i < p.length; ++i) {
    const a = p[i - 1]!, b = p[i]!;
    const chord = Math.hypot(b.x - a.x, b.y - a.y);
    // A pending cursor may coincide with the last point while drawing.
    knots.push(knots[i - 1]! + Math.sqrt(chord < 1e-9 ? 1e-4 : chord));
  }

  const result: Vec2[] = [];
  for (let i = 0; i + 3 < p.length; ++i) {
    const a = p[i]!, b = p[i + 1]!, c = p[i + 2]!, d = p[i + 3]!;
    const t0 = knots[i]!, t1 = knots[i + 1]!, t2 = knots[i + 2]!, t3 = knots[i + 3]!;
    // Hermite tangents in span-local coordinates. Subtractions keep a large
    // sketch offset out of all intermediate products.
    const m = (x: number, y: number, z: number, l: number, r: number) =>
      ((y - x) * (r / l) + (z - y) * (l / r)) * (t2 - t1) / (l + r);
    const bx = m(a.x, b.x, c.x, t1 - t0, t2 - t1), by = m(a.y, b.y, c.y, t1 - t0, t2 - t1);
    const cx = m(b.x, c.x, d.x, t2 - t1, t3 - t2), cy = m(b.y, c.y, d.y, t2 - t1, t3 - t2);
    result.push(b);
    for (let j = 1; j < 12; ++j) {
      const t = j / 12, u = 1 - t;
      const h = t * t * (3 - 2 * t), s = u * u * t, e = -t * t * u;
      result.push({
        x: b.x + h * (c.x - b.x) + s * bx + e * cx,
        y: b.y + h * (c.y - b.y) + s * by + e * cy,
      });
    }
  }
  result.push(closed ? first : last);
  return result;
}
