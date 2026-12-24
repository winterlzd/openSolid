// CSS-space edge/vertex picking shared by parts and assembly instances.
// Body topology is immutable for its lifetime. The projection depends on
// camera, CSS dimensions and the instance pose, never on the pointer or filter.
import { Box3, Vector3, type Camera, type Matrix4 } from "three";
import type { Vec3 } from "./mygo";

export interface PickFrame {
  camera: Camera;
  view: Matrix4;
  projection: Matrix4;
  w: number;
  h: number;
  scratch: Vector3;
}

export function pickFrame(previous: PickFrame | undefined, camera: Camera, w: number, h: number, scratch: Vector3): PickFrame {
  const { matrixWorldInverse: view, projectionMatrix: projection } = camera;
  if (previous && previous.camera === camera && previous.w === w && previous.h === h &&
      previous.view.equals(view) && previous.projection.equals(projection)) return previous;
  return { camera, w, h, view: view.clone(), projection: projection.clone(), scratch };
}

interface Geometry {
  vertices: Vec3[];
  edgeSegments: { a: Vec3; b: Vec3 }[];
  pickBounds?: Box3;
  pickCache?: PickCache;
}

interface Packed {
  points: Float64Array;
  bounds: Float64Array;
  valid: boolean;
}

export interface PickCache {
  local: Box3;
  frame?: PickFrame;
  world?: Matrix4;
  minX: number; minY: number;
  maxX: number; maxY: number;
  vertices?: Packed;
  edges?: Packed;
}

export function geometryPickBounds(body: Geometry): Box3 {
  // A kernel edge may be more accurate than the triangulation. Include its
  // exact samples, not just the mesh's float32 bounding box.
  const local = new Box3();
  const point = new Vector3();
  const include = (v: Vec3) => local.expandByPoint(point.set(v.x, v.y, v.z));
  for (const v of body.vertices ?? []) include(v);
  for (const seg of body.edgeSegments ?? []) {
    include(seg.a);
    include(seg.b);
  }
  return local;
}

function makeCache(local: Box3): PickCache {
  return { local, minX: 0, minY: 0, maxX: 0, maxY: 0 };
}

// A box wholly in front of the camera has its screen extrema at corners.
// When the eye/near plane cuts the box conservatively keep it for exact tests.
function updateBounds(cache: PickCache, frame: PickFrame, world?: Matrix4) {
  cache.frame = frame;
  if (world) cache.world = cache.world?.copy(world) ?? world.clone();
  else cache.world = undefined;
  if (cache.edges) cache.edges.valid = false;
  if (cache.vertices) cache.vertices.valid = false;
  const { min, max } = cache.local;
  const { scratch, camera, w, h } = frame;
  let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
  for (let i = 0; i < 8; i++) {
    scratch.set(i & 1 ? min.x : max.x, i & 2 ? min.y : max.y, i & 4 ? min.z : max.z);
    if (world) scratch.applyMatrix4(world);
    scratch.project(camera);
    if (!(scratch.z >= -1 && scratch.z <= 1) || !Number.isFinite(scratch.x + scratch.y)) {
      minX = minY = -Infinity;
      maxX = maxY = Infinity;
      break;
    }
    const x = (scratch.x * 0.5 + 0.5) * w, y = (-scratch.y * 0.5 + 0.5) * h;
    minX = Math.min(minX, x); maxX = Math.max(maxX, x);
    minY = Math.min(minY, y); maxY = Math.max(maxY, y);
  }
  cache.minX = minX; cache.maxX = maxX;
  cache.minY = minY; cache.maxY = maxY;
}

function nearBox(cache: PickCache, frame: PickFrame, world: Matrix4 | undefined, x: number, y: number, tol: number) {
  if (cache.frame !== frame || (world ? !cache.world?.equals(world) : !!cache.world)) {
    updateBounds(cache, frame, world);
  }
  return !(cache.maxX < x - tol || cache.minX > x + tol || cache.maxY < y - tol || cache.minY > y + tol);
}

interface PickItem<T> { value: T; box: Box3; order: number }
type PickNode<T> = { cache: PickCache } & ({ items: PickItem<T>[] } | { left: PickNode<T>; right: PickNode<T> });

// Split world-space boxes once per placement change. Camera motion only
// reprojects nodes reached by this pointer, including potential occluders.
export function indexPickBoxes<T>(values: Iterable<T>, bounds: (value: T) => Box3) {
  const items: PickItem<T>[] = [];
  for (const value of values) {
    const box = bounds(value);
    if (!box.isEmpty()) items.push({ value, box, order: items.length });
  }
  function split(entries: PickItem<T>[]): PickNode<T> {
    const box = new Box3();
    for (const item of entries) box.union(item.box);
    const cache = makeCache(box);
    if (entries.length <= 6) return { cache, items: entries };
    const size = box.getSize(new Vector3());
    const axis = size.x >= size.y && size.x >= size.z ? "x" : size.y >= size.z ? "y" : "z";
    entries.sort((a,b) => (a.box.min[axis]+a.box.max[axis]) - (b.box.min[axis]+b.box.max[axis]));
    const mid = entries.length >> 1;
    return { cache, left: split(entries.slice(0,mid)), right: split(entries.slice(mid)) };
  }
  const root = split(items);
  return (frame: PickFrame, x: number, y: number, tol: number) => {
    const found: PickItem<T>[] = [];
    function visit(node: PickNode<T>) {
      if (!nearBox(node.cache, frame, undefined, x, y, tol)) return;
      if ("items" in node) found.push(...node.items);
      else { visit(node.left); visit(node.right); }
    }
    if (items.length) visit(root);
    // Stable ties matter for coincident vertices, faces and Select Other.
    return found.sort((a,b) => a.order-b.order).map(item => item.value);
  };
}

// Keep spatially adjacent curve segments together, preserving the original
// iteration order (the tie-breaker for coincident geometry).
const blockSize = 32;

function projected(body: Geometry, frame: PickFrame, world: Matrix4 | undefined,
                   x: number, y: number, tol: number, kind: "edges" | "vertices"): Packed | null {
  const edges = kind === "edges";
  const count = edges ? body.edgeSegments?.length : body.vertices?.length;
  if (!count) return null;
  const cache = body.pickCache ??= makeCache(body.pickBounds ?? geometryPickBounds(body));
  if (!nearBox(cache, frame, world, x, y, tol)) return null;

  const packed = cache[kind] ??= {
    points: new Float64Array(count * (edges ? 6 : 3)),
    bounds: new Float64Array(4 * Math.ceil(count / blockSize)),
    valid: false,
  };
  if (packed.valid) return packed;
  const { points, bounds } = packed;
  const { camera, scratch, w, h } = frame;
  let p = 0;
  for (let i = 0, b = 0; i < count; b += 4) {
    const stop = Math.min(i + blockSize, count);
    let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
    for (; i < stop; i++) {
      const seg = edges ? body.edgeSegments[i] : undefined;
      for (let k = 0; k < (edges ? 2 : 1); k++) {
        const v = seg ? (k === 0 ? seg.a : seg.b) : body.vertices[i]!;
        scratch.set(v.x, v.y, v.z);
        if (world) scratch.applyMatrix4(world);
        scratch.project(camera);
        const px = (scratch.x * 0.5 + 0.5) * w, py = (-scratch.y * 0.5 + 0.5) * h;
        points[p++] = px; points[p++] = py; points[p++] = scratch.z;
        minX = Math.min(minX, px); maxX = Math.max(maxX, px);
        minY = Math.min(minY, py); maxY = Math.max(maxY, py);
      }
    }
    bounds[b] = minX; bounds[b + 1] = minY; bounds[b + 2] = maxX; bounds[b + 3] = maxY;
  }
  packed.valid = true;
  return packed;
}

export function nearbyVertices(body: Geometry, frame: PickFrame, world: Matrix4 | undefined,
                              x: number, y: number, tol: number,
                              visit: (index: number, px: number, py: number, d: number) => void) {
  const packed = projected(body, frame, world, x, y, tol, "vertices");
  if (!packed) return;
  const { points, bounds } = packed;
  for (let b = 0, start = 0; b < bounds.length; b += 4, start += blockSize) {
    if (bounds[b]! > x + tol || bounds[b+1]! > y + tol || bounds[b+2]! < x - tol || bounds[b+3]! < y - tol) continue;
    const stop = Math.min(start + blockSize, body.vertices.length);
    for (let i = start; i < stop; i++) {
      const px = points[i * 3]!, py = points[i * 3 + 1]!;
      if (Math.abs(px - x) >= tol || Math.abs(py - y) >= tol || points[i * 3 + 2]! > 1) continue;
      const d = Math.hypot(px - x, py - y);
      if (d < tol) visit(i, px, py, d);
    }
  }
}

export function segClosest2D(p: { x: number; y: number }, a: { x: number; y: number }, b: { x: number; y: number }) {
  const dx = b.x - a.x, dy = b.y - a.y;
  const len = dx * dx + dy * dy;
  const t = len < 1e-9 ? 0 : Math.max(0, Math.min(1, ((p.x - a.x) * dx + (p.y - a.y) * dy) / len));
  const cx = a.x + t * dx, cy = a.y + t * dy;
  return { d: Math.hypot(p.x - cx, p.y - cy), t, cx, cy };
}

export function nearbyEdges(body: Geometry, frame: PickFrame, world: Matrix4 | undefined,
                           x: number, y: number, tol: number,
                           visit: (index: number, closest: ReturnType<typeof segClosest2D>) => void) {
  const packed = projected(body, frame, world, x, y, tol, "edges");
  if (!packed) return;
  const { points, bounds } = packed;
  for (let b = 0, start = 0; b < bounds.length; b += 4, start += blockSize) {
    if (bounds[b]! > x + tol || bounds[b+1]! > y + tol || bounds[b+2]! < x - tol || bounds[b+3]! < y - tol) continue;
    const stop = Math.min(start + blockSize, body.edgeSegments.length);
    for (let i = start; i < stop; i++) {
      const off = i * 6;
      const ax = points[off]!, bx = points[off + 3]!;
      if (Math.max(ax, bx) < x - tol || Math.min(ax, bx) > x + tol) continue;
      const ay = points[off + 1]!, by = points[off + 4]!;
      if (Math.max(ay, by) < y - tol || Math.min(ay, by) > y + tol) continue;
      if (points[off + 2]! > 1 && points[off + 5]! > 1) continue;
      const res = segClosest2D({ x, y }, { x: ax, y: ay }, { x: bx, y: by });
      if (res.d < tol) visit(i, res);
    }
  }
}
