import type { Entity, Vec2 } from "./mygo";

export const quickSnapNames = {
  endpoint: "端点与草图点", midpoint: "中点", center: "中心点",
  quadrant: "象限点", intersection: "交点", nearest: "最近点",
  tangent: "相切", perpendicular: "垂直", parallel: "平行",
  axis: "水平或竖直", grid: "网格", off: "不捕捉",
} as const;
export type QuickSnap = keyof typeof quickSnapNames;

export function arcAngles(c: Vec2, start: Vec2, end: Vec2, ccw: boolean): [number, number] {
  const a = Math.atan2(start.y - c.y, start.x - c.x);
  let b = Math.atan2(end.y - c.y, end.x - c.x);
  if (ccw) {
    while (b <= a) b += 2 * Math.PI;
  } else {
    while (b >= a) b -= 2 * Math.PI;
  }
  return [a, b];
}

export function sketchArc(e: Entity) {
  const [center, p1, p2] = e.pts;
  if (e.kind !== "arc" || !center || !p1 || !p2) return null;
  const [start, end] = arcAngles(center, p1, p2, !e.cw);
  const radius = Math.hypot(p1.x - center.x, p1.y - center.y);
  return { center, start, end, radius };
}

export function radialPoint(center: Vec2, radius: number, angle: number): Vec2 {
  return { x: center.x + radius * Math.cos(angle), y: center.y + radius * Math.sin(angle) };
}

export function closestArcAngle(angle: number, start: number, end: number): number {
  const turn = 2 * Math.PI;
  const direction = Math.sign(end - start);
  const delta = ((direction * (angle - start)) % turn + turn) % turn;
  if (delta <= Math.abs(end - start)) return angle;
  return Math.cos(angle - start) >= Math.cos(angle - end) ? start : end;
}

function segmentIntersection2D(a0: Vec2, a1: Vec2, b0: Vec2, b1: Vec2): Vec2 | null {
  const dax = a1.x - a0.x, day = a1.y - a0.y;
  const dbx = b1.x - b0.x, dby = b1.y - b0.y;
  const denom = dax * dby - day * dbx;
  if (Math.abs(denom) <= 1e-12*Math.hypot(dax,day)*Math.hypot(dbx,dby)) return null;
  const dx = b0.x - a0.x, dy = b0.y - a0.y;
  const t = (dx * dby - dy * dbx) / denom;
  const u = (dx * day - dy * dax) / denom;
  if (t >= -1e-10 && t <= 1 + 1e-10 && u >= -1e-10 && u <= 1 + 1e-10) {
    return { x: a0.x + t * dax, y: a0.y + t * day };
  }
  return null;
}

export function onSweep(e: Entity, p: Vec2) {
  const arc = sketchArc(e);
  if (!arc) return e.kind === "circle";
  const a = Math.atan2(p.y-arc.center.y,p.x-arc.center.x);
  return Math.abs(Math.sin((a-closestArcAngle(a,arc.start,arc.end))/2)) < 1e-9;
}

function roundEdge(e: Entity) {
  const center = e.pts[0], radius = sketchArc(e)?.radius ?? (e.kind === "circle" ? e.radius : 0);
  return center && radius && radius > 0 ? { center, radius } : null;
}

function lineCircle(line: Entity, curve: Entity, { center, radius }: { center: Vec2; radius: number }): Vec2[] {
  const [a,b] = line.pts;
  if (!a || !b) return [];
  const length = Math.hypot(b.x-a.x,b.y-a.y);
  if (length < 1e-10) return [];
  const ux = (b.x-a.x)/length, uy = (b.y-a.y)/length;
  const dx = center.x-a.x, dy = center.y-a.y;
  const height = dx*uy-dy*ux, foot = dx*ux+dy*uy;
  const half2 = radius*radius-height*height;
  if (half2 < -1e-12*radius*radius) return [];
  const half = Math.sqrt(Math.max(0,half2));
  const roots = half > 1e-10 ? [foot-half,foot+half] : [foot];
  return roots.filter(t => t >= -1e-9 && t <= length+1e-9)
    .map(t => ({ x:a.x+t*ux, y:a.y+t*uy })).filter(p => onSweep(curve,p));
}

export function isSnapLine(e: Entity) {
  return (e.kind === "line" || e.kind === "centerline") && e.pts.length >= 2;
}

/** Analytic intersections only. Never attach a relation to an extension or a tessellated chord. */
export function curveIntersections(a: Entity, b: Entity): Vec2[] {
  if (isSnapLine(a) && isSnapLine(b)) {
    const point = segmentIntersection2D(a.pts[0]!,a.pts[1]!,b.pts[0]!,b.pts[1]!);
    return point ? [point] : [];
  }
  const u = roundEdge(a), v = roundEdge(b);
  if (u && isSnapLine(b)) return lineCircle(b,a,u);
  if (v && isSnapLine(a)) return lineCircle(a,b,v);
  if (!u || !v) return [];
  const dx = v.center.x-u.center.x, dy = v.center.y-u.center.y, d = Math.hypot(dx,dy);
  if (d < 1e-10 || d > u.radius+v.radius+1e-9 || d < Math.abs(u.radius-v.radius)-1e-9) return [];
  const x = (d*d+(u.radius-v.radius)*(u.radius+v.radius))/(2*d);
  const y = Math.sqrt(Math.max(0,u.radius*u.radius-x*x));
  const points: Vec2[] = [];
  for (const h of y > 1e-9 ? [-y,y] : [0]) {
    const p = { x:u.center.x+(x*dx-h*dy)/d, y:u.center.y+(x*dy+h*dx)/d };
    if (onSweep(a,p) && onSweep(b,p)) points.push(p);
  }
  return points;
}

/** Return the points of contact on a finite arc or circle from an external point. */
export function tangentContacts(from: Vec2, e: Entity) {
  const edge = roundEdge(e);
  if (!edge) return [];
  const { center,radius } = edge;
  const dx = from.x-center.x, dy = from.y-center.y, d = Math.hypot(dx,dy);
  if (d <= radius+1e-9) return [];
  const base = Math.atan2(dy,dx), turn = Math.acos(radius/d);
  return [base-turn,base+turn].map(a => radialPoint(center,radius,a)).filter(p => onSweep(e,p));
}
