import type { Entity, SketchView, Vec2 } from "./mygo";
import { entitiesOf } from "./doc";

export interface Box2 {
  minX: number;
  minY: number;
  maxX: number;
  maxY: number;
}

type Entry = Box2 & { entity: Entity; order: number };
type Node = Box2 & ({ entries: Entry[] } | { left: Node; right: Node });

function empty(): Box2 {
  return { minX: Infinity, minY: Infinity, maxX: -Infinity, maxY: -Infinity };
}

function extend(bounds: Box2, {x,y}: Vec2, radius = 0) {
  bounds.minX = Math.min(bounds.minX, x-radius);
  bounds.maxX = Math.max(bounds.maxX, x+radius);
  bounds.minY = Math.min(bounds.minY, y-radius);
  bounds.maxY = Math.max(bounds.maxY, y+radius);
}

function overlaps(a: Box2, b: Box2) {
  return a.minX <= b.maxX && a.maxX >= b.minX && a.minY <= b.maxY && a.maxY >= b.minY;
}

function tree(entries: Entry[]): Node {
  const box = empty();
  for (const e of entries) {
    box.minX = Math.min(box.minX,e.minX);
    box.minY = Math.min(box.minY,e.minY);
    box.maxX = Math.max(box.maxX,e.maxX);
    box.maxY = Math.max(box.maxY,e.maxY);
  }
  if (entries.length <= 12) return { ...box, entries };
  entries.sort(box.maxX-box.minX >= box.maxY-box.minY
    ? (a,b) => (a.minX+a.maxX)-(b.minX+b.maxX)
    : (a,b) => (a.minY+a.maxY)-(b.minY+b.maxY));
  const mid = entries.length >> 1;
  return { ...box, left: tree(entries.slice(0,mid)), right: tree(entries.slice(mid)) };
}

function collect(node: Node, box: Box2, exclude: string | undefined, result: Entry[]) {
  if (!overlaps(node,box)) return;
  if ("entries" in node) {
    for (const e of node.entries) if (e.entity.id !== exclude && overlaps(e,box)) result.push(e);
  } else {
    collect(node.left,box,exclude,result);
    collect(node.right,box,exclude,result);
  }
}

/** Immutable snapshot coordinates. Zoom, orbit and resize do not rebuild the index. */
export class SketchIndex {
  readonly all: Entity[];
  readonly byId = new Map<string,Entity>();
  private readonly polylines = new Map<Entity,Vec2[]>();
  private readonly root: Node;

  constructor(sk: SketchView, private readonly sample: (e: Entity) => Vec2[]) {
    this.all = entitiesOf(sk);
    this.root = tree(this.all.map((entity,order) => {
      this.byId.set(entity.id,entity);
      const box = empty();
      for (const p of entity.pts) extend(box,p);
      const [c,s] = entity.pts;
      if (entity.kind === "circle" && c) extend(box,c,entity.radius ?? 0);
      else if (entity.kind === "arc" && c && s) extend(box,c,Math.hypot(c.x-s.x,c.y-s.y));
      else if (entity.kind === "ellipse" && c) extend(box,c,Math.max(entity.rx ?? 0,entity.ry ?? 0));
      else if (entity.kind !== "point" && entity.kind !== "line" && entity.kind !== "centerline") {
        // A spline may overshoot the control polygon. Use the exact displayed samples.
        for (const p of this.polyline(entity)) extend(box,p);
      }
      return { ...box, entity, order };
    }));
  }

  polyline(entity: Entity) {
    if (entity.kind === "line" || entity.kind === "centerline") return entity.pts;
    let points = this.polylines.get(entity);
    if (!points) this.polylines.set(entity,points = this.sample(entity));
    return points;
  }

  inBox(box: Box2, exclude?: string): Entity[] {
    const found: Entry[] = [];
    collect(this.root,box,exclude,found);
    // Traversal order depends on the tree. Preserve the original tie breaker for shared points.
    if (found.length > 1) found.sort((a,b) => a.order-b.order);
    return found.map(e => e.entity);
  }

  near(p: Vec2, radius: number, exclude?: string) {
    return this.inBox({ minX:p.x-radius, maxX:p.x+radius, minY:p.y-radius, maxY:p.y+radius },exclude);
  }
}

/** Inverse-project all four corners. If an edge crosses the horizon, fall back to a full scan. */
export function pickWindow(x: number, y: number, tolerance: number, point: (x:number,y:number) => Vec2 | null): Box2 | null {
  const box = empty();
  for (const dx of [-tolerance,tolerance]) for (const dy of [-tolerance,tolerance]) {
    const p = point(x+dx,y+dy);
    if (!p || !Number.isFinite(p.x) || !Number.isFinite(p.y)) return null;
    extend(box,p);
  }
  return box;
}
