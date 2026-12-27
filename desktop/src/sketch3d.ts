import * as THREE from "three";
import { LineSegments2 } from "three/examples/jsm/lines/LineSegments2.js";
import { LineSegmentsGeometry } from "three/examples/jsm/lines/LineSegmentsGeometry.js";
import { LineMaterial } from "three/examples/jsm/lines/LineMaterial.js";
import type {
  Constraint3DInput,
  Entity,
  Entity3D,
  Entity3DInput,
  FullyDefineOptions,
  SketchBlockInput,
  SketchTextInput,
  SketchTransformInput,
  SketchView,
  Sketch3DView,
  Snapshot,
  Vec2,
  Vec3,
} from "./mygo";
import { entitiesOf } from "./doc";
import { relationBadge, relationLabel } from "./relation_icons";
import type { RelationGlyphSpec, Viewport } from "./viewport";

// ---- 2D Advanced Entity Samplers (shared by viewport.ts & sketch.ts) -------

export function sampleParabola2D(pts: Vec2[]): Vec2[] {
  if (pts.length < 4) return [];
  const focus = pts[0]!;
  const apex = pts[1]!;
  const start = pts[2]!;
  const end = pts[3]!;
  const ax = focus.x - apex.x;
  const ay = focus.y - apex.y;
  const p = Math.hypot(ax, ay);
  if (p < 1e-6) return [start, apex, end];
  const ux = ax / p;
  const uy = ay / p;
  const vx = -uy;
  const vy = ux;
  const yS = (start.x - apex.x) * vx + (start.y - apex.y) * vy;
  const yE = (end.x - apex.x) * vx + (end.y - apex.y) * vy;
  if (Math.abs(yE - yS) < 1e-6) return [start, end];
  const n = Math.max(16, Math.min(96, Math.ceil(Math.abs(yE - yS) / 1.2)));
  const out: Vec2[] = [];
  for (let i = 0; i <= n; i++) {
    const t = i / n;
    const y = yS + (yE - yS) * t;
    const x = (y * y) / (4 * p);
    out.push({ x: apex.x + ux * x + vx * y, y: apex.y + uy * x + vy * y });
  }
  return out;
}

export function sampleConic2D(pts: Vec2[], rho?: number): Vec2[] {
  if (pts.length < 3) return [];
  const p0 = pts[0]!;
  const p2 = pts[1]!;
  const p1 = pts[2]!;
  const r = rho && rho > 0.01 && rho < 0.99 ? rho : 0.5;
  const w = r / (1 - r);
  const chord = Math.hypot(p2.x - p0.x, p2.y - p0.y);
  if (chord < 1e-9) return [];
  const n = Math.max(20, Math.min(96, Math.ceil(chord / 1.0)));
  const out: Vec2[] = [];
  for (let i = 0; i <= n; i++) {
    const t = i / n;
    const u = 1 - t;
    const b0 = u * u;
    const b1 = 2 * u * t * w;
    const b2 = t * t;
    const den = b0 + b1 + b2;
    out.push({
      x: (p0.x * b0 + p1.x * b1 + p2.x * b2) / den,
      y: (p0.y * b0 + p1.y * b1 + p2.y * b2) / den,
    });
  }
  return out;
}

export function samplePartialEllipse2D(e: Entity): Vec2[] {
  const pts = e.pts;
  const rx = e.rx ?? 0;
  const ry = e.ry ?? 0;
  if (pts.length < 1 || rx <= 0 || ry <= 0) return [];
  const c = pts[0]!;
  const rot = e.rotation ?? 0;
  const cs = Math.cos(rot);
  const sn = Math.sin(rot);
  let a0 = e.startAngle ?? 0;
  let a1 = e.endAngle ?? Math.PI;
  if (Math.abs(a1 - a0) < 1e-6 && pts.length >= 3) {
    const toAng = (p: Vec2) => {
      const dx = p.x - c.x;
      const dy = p.y - c.y;
      return Math.atan2((-dx * sn + dy * cs) / ry, (dx * cs + dy * sn) / rx);
    };
    a0 = toAng(pts[1]!);
    a1 = toAng(pts[2]!);
  }
  let span = a1 - a0;
  if (e.cw) {
    while (span >= 0) span -= Math.PI * 2;
  } else {
    while (span <= 0) span += Math.PI * 2;
  }
  if (Math.abs(span) < 1e-6) span = Math.PI;
  const n = Math.max(16, Math.min(128, Math.ceil((Math.abs(span) * Math.max(rx, ry)) / 1.2)));
  const out: Vec2[] = [];
  for (let i = 0; i <= n; i++) {
    const a = a0 + (span * i) / n;
    const lx = rx * Math.cos(a);
    const ly = ry * Math.sin(a);
    out.push({ x: c.x + lx * cs - ly * sn, y: c.y + lx * sn + ly * cs });
  }
  return out;
}

export function sampleCenterpointArcSlot2D(e: Entity): Vec2[] {
  const pts = e.pts;
  const r = e.radius ?? 0;
  const w = e.width ?? 0;
  if (pts.length < 1 || r <= w / 2 + 1e-5 || w <= 0) return [];
  const c = pts[0]!;
  const hw = w / 2;
  const a0 = e.startAngle ?? 0;
  const a1 = e.endAngle ?? Math.PI / 2;
  let span = a1 - a0;
  if (e.cw) {
    while (span >= 0) span -= Math.PI * 2;
  } else {
    while (span <= 0) span += Math.PI * 2;
  }
  if (Math.abs(span) < 1e-5) return [];
  const rOut = r + hw;
  const rIn = r - hw;
  const nArc = Math.max(12, Math.min(64, Math.ceil((Math.abs(span) * rOut) / 1.5)));
  const nCap = Math.max(8, Math.min(24, Math.ceil((Math.PI * hw) / 1.5)));
  const ptAt = (rad: number, ang: number): Vec2 => ({ x: c.x + rad * Math.cos(ang), y: c.y + rad * Math.sin(ang) });
  const loop: Vec2[] = [];
  for (let i = 0; i <= nArc; i++) loop.push(ptAt(rOut, a0 + (span * i) / nArc));
  const endC = ptAt(r, a1);
  const capSign = span < 0 ? -1 : 1;
  for (let i = 1; i < nCap; i++) {
    const a = a1 + capSign * (i / nCap) * Math.PI;
    loop.push({ x: endC.x + hw * Math.cos(a), y: endC.y + hw * Math.sin(a) });
  }
  for (let i = 0; i <= nArc; i++) loop.push(ptAt(rIn, a1 - (span * i) / nArc));
  const startC = ptAt(r, a0);
  for (let i = 1; i < nCap; i++) {
    const a = a0 + Math.PI + capSign * (i / nCap) * Math.PI;
    loop.push({ x: startC.x + hw * Math.cos(a), y: startC.y + hw * Math.sin(a) });
  }
  if (loop.length > 0) loop.push(loop[0]!);
  return loop;
}

export function sampleAdvanced2DEntity(e: Entity): Vec2[] {
  switch (e.kind) {
    case "parabola":
      return sampleParabola2D(e.pts);
    case "conic":
      return sampleConic2D(e.pts, e.rho);
    case "partial_ellipse":
      return samplePartialEllipse2D(e);
    case "centerpoint_arc_slot":
      return sampleCenterpointArcSlot2D(e);
    case "text": {
      // Lightweight baseline bounding box wireframe so text is always visible in viewport
      // (filled shaded contours are also emitted directly from Go regionTris!)
      if (!e.pts.length || !e.text) return [];
      const h = e.textHeight && e.textHeight > 0 ? e.textHeight : 10;
      const sp = e.textSpacing && e.textSpacing > 0 ? (e.textSpacing > 5 ? e.textSpacing / 100 : e.textSpacing) : 1;
      const w = Math.max(h * 0.6, e.text.length * h * 0.78 * sp);
      const rot = e.rotation ?? 0;
      const cs = Math.cos(rot);
      const sn = Math.sin(rot);
      const o = e.pts[0]!;
      const xf = (x: number, y: number): Vec2 => ({ x: o.x + x * cs - y * sn, y: o.y + x * sn + y * cs });
      return [xf(0, 0), xf(w, 0), xf(w, h), xf(0, h), xf(0, 0)];
    }
    default:
      return [];
  }
}

// ---- 3D Entity Samplers ----------------------------------------------------

function circleFrom3Points3D(a: Vec3, b: Vec3, c: Vec3): { center: Vec3; normal: Vec3; radius: number } | null {
  const va = new THREE.Vector3(a.x, a.y, a.z);
  const vb = new THREE.Vector3(b.x, b.y, b.z);
  const vc = new THREE.Vector3(c.x, c.y, c.z);
  const ab = vb.clone().sub(va);
  const ac = vc.clone().sub(va);
  const n = new THREE.Vector3().crossVectors(ab, ac);
  const n2 = n.lengthSq();
  if (n2 < 1e-10) return null;
  const ab2 = ab.lengthSq();
  const ac2 = ac.lengthSq();
  const num = new THREE.Vector3()
    .crossVectors(n, ab)
    .multiplyScalar(ac2)
    .add(new THREE.Vector3().crossVectors(ac, n).multiplyScalar(ab2));
  const offset = num.divideScalar(2 * n2);
  const center = va.clone().add(offset);
  const radius = offset.length();
  return {
    center: { x: center.x, y: center.y, z: center.z },
    normal: { x: n.x / Math.sqrt(n2), y: n.y / Math.sqrt(n2), z: n.z / Math.sqrt(n2) },
    radius,
  };
}

export function sampleArc3D(start: Vec3, mid: Vec3, end: Vec3): Vec3[] {
  const info = circleFrom3Points3D(start, mid, end);
  if (!info || info.radius < 1e-6) return [start, mid, end];
  const c = new THREE.Vector3(info.center.x, info.center.y, info.center.z);
  const n = new THREE.Vector3(info.normal.x, info.normal.y, info.normal.z).normalize();
  const u = new THREE.Vector3(start.x, start.y, start.z).sub(c).normalize();
  const v = new THREE.Vector3().crossVectors(n, u).normalize();
  const angOf = (p: Vec3) => {
    const d = new THREE.Vector3(p.x, p.y, p.z).sub(c);
    let a = Math.atan2(d.dot(v), d.dot(u));
    if (a < 0) a += Math.PI * 2;
    return a;
  };
  const aMid = angOf(mid);
  const aEnd = angOf(end);
  const sweep = aMid > aEnd ? aEnd - Math.PI * 2 : aEnd;
  const steps = Math.max(14, Math.min(96, Math.ceil((Math.abs(sweep) * info.radius) / 1.5)));
  const out: Vec3[] = [];
  for (let i = 0; i <= steps; i++) {
    if (i === 0) {
      out.push(start);
      continue;
    }
    if (i === steps) {
      out.push(end);
      continue;
    }
    const a = (sweep * i) / steps;
    const p = c.clone().addScaledVector(u, info.radius * Math.cos(a)).addScaledVector(v, info.radius * Math.sin(a));
    out.push({ x: p.x, y: p.y, z: p.z });
  }
  return out;
}

export function sampleSpline3D(pts: Vec3[], closed = false): Vec3[] {
  const n = pts.length;
  if (n < 2) return pts.slice();
  if (n === 2 && !closed) return [pts[0]!, pts[1]!];
  const ctrl: Vec3[] = [];
  let spans = n - 1;
  if (closed && n >= 3) {
    spans = n;
    ctrl.push(pts[n - 1]!, ...pts, pts[0]!, pts[1]!);
  } else {
    const p0 = pts[0]!;
    const p1 = pts[1]!;
    const pn1 = pts[n - 1]!;
    const pn2 = pts[n - 2]!;
    ctrl.push(
      { x: 2 * p0.x - p1.x, y: 2 * p0.y - p1.y, z: 2 * p0.z - p1.z },
      ...pts,
      { x: 2 * pn1.x - pn2.x, y: 2 * pn1.y - pn2.y, z: 2 * pn1.z - pn2.z },
    );
  }
  const dist3 = (a: Vec3, b: Vec3) => Math.hypot(a.x - b.x, a.y - b.y, a.z - b.z);
  const evalCR = (p0: Vec3, p1: Vec3, p2: Vec3, p3: Vec3, u: number): Vec3 => {
    const knot = (tp: number, a: Vec3, b: Vec3) => tp + Math.pow(Math.max(dist3(a, b), 1e-4), 0.5);
    const t0 = 0;
    const t1 = knot(t0, p0, p1);
    const t2 = knot(t1, p1, p2);
    const t3 = knot(t2, p2, p3);
    const t = t1 + u * (t2 - t1);
    const lerp = (a: Vec3, b: Vec3, ta: number, tb: number): Vec3 => {
      const den = tb - ta;
      if (Math.abs(den) < 1e-12) return a;
      const w0 = (tb - t) / den;
      const w1 = (t - ta) / den;
      return { x: a.x * w0 + b.x * w1, y: a.y * w0 + b.y * w1, z: a.z * w0 + b.z * w1 };
    };
    const a1 = lerp(p0, p1, t0, t1);
    const a2 = lerp(p1, p2, t1, t2);
    const a3 = lerp(p2, p3, t2, t3);
    const b1 = lerp(a1, a2, t0, t2);
    const b2 = lerp(a2, a3, t1, t3);
    return lerp(b1, b2, t1, t2);
  };
  const stepsPerSpan = 12;
  const out: Vec3[] = [];
  for (let i = 0; i < spans; i++) {
    for (let s = 0; s < stepsPerSpan; s++) {
      out.push(evalCR(ctrl[i]!, ctrl[i + 1]!, ctrl[i + 2]!, ctrl[i + 3]!, s / stepsPerSpan));
    }
  }
  out.push(closed ? pts[0]! : pts[n - 1]!);
  return out;
}

export function entity3DPolyline(e: Entity3D): Vec3[] {
  switch (e.kind) {
    case "3d_line":
    case "3d_centerline":
      return e.pts.length >= 2 ? [e.pts[0]!, e.pts[1]!] : [];
    case "3d_arc":
      return e.pts.length >= 3 ? sampleArc3D(e.pts[0]!, e.pts[1]!, e.pts[2]!) : [];
    case "3d_spline":
      return sampleSpline3D(e.pts, !!e.closed);
    case "3d_point":
      return e.pts.length >= 1 ? [e.pts[0]!] : [];
    default:
      return [];
  }
}

// ---- Render All Visible 3D Sketches in Viewport ----------------------------

export function renderSketches3DToGroup(
  group: THREE.Group,
  snap: Snapshot,
  resolution: THREE.Vector2,
  hiddenIds: Set<string>,
  selectedIds: string[] = [],
  hoverId: string | null = null,
) {
  const list = snap.sketches3d ?? [];
  if (!list.length) return;
  const activeId = snap.sketch3d?.id ?? "";
  const selSet = new Set(selectedIds);

  for (const sk3 of list) {
    const editing = activeId === sk3.id;
    if (!editing && (sk3.visible === false || hiddenIds.has(sk3.id) || hiddenIds.has(`sketch3d:${sk3.id}`))) {
      continue;
    }
    const buckets: Record<"under" | "fully" | "over" | "construction" | "inactive" | "selected" | "hover", number[]> = {
      under: [],
      fully: [],
      over: [],
      construction: [],
      inactive: [],
      selected: [],
      hover: [],
    };
    const editPts: number[] = [];
    const pointCrosses: number[] = [];

    for (const e of sk3.entities ?? []) {
      if (!e) continue;
      if (e.kind === "3d_point") {
        for (const p of e.pts) {
          const sz = editing ? 2.0 : 1.3;
          pointCrosses.push(
            p.x - sz, p.y, p.z, p.x + sz, p.y, p.z,
            p.x, p.y - sz, p.z, p.x, p.y + sz, p.z,
            p.x, p.y, p.z - sz, p.x, p.y, p.z + sz,
          );
          if (editing) editPts.push(p.x, p.y, p.z);
        }
        continue;
      }
      const pl = entity3DPolyline(e);
      if (pl.length < 2) continue;

      let bucket: keyof typeof buckets = "inactive";
      if (selSet.has(e.id)) bucket = "selected";
      else if (hoverId === e.id) bucket = "hover";
      else if (e.construction || e.kind === "3d_centerline") bucket = "construction";
      else if (editing) {
        const st = sk3.entityStates?.[e.id];
        bucket = st === "fullydefined" ? "fully" : st === "conflicting" || st === "overdefined" ? "over" : "under";
      }
      const arr = buckets[bucket];
      for (let i = 0; i + 1 < pl.length; i++) {
        const a = pl[i]!;
        const b = pl[i + 1]!;
        arr.push(a.x, a.y, a.z, b.x, b.y, b.z);
      }
      if (editing) {
        for (const p of e.pts) editPts.push(p.x, p.y, p.z);
      }
    }

    const emit = (arr: number[], color: string, width: number, dashed: boolean, opacity: number) => {
      if (arr.length < 6) return;
      const g = new LineSegmentsGeometry();
      g.setPositions(arr);
      const m = new LineMaterial({
        color,
        linewidth: width,
        dashed,
        dashSize: 3,
        gapSize: 2.2,
        transparent: opacity < 1,
        opacity,
        depthTest: !editing,
        resolution,
      });
      const l = new LineSegments2(g, m);
      if (dashed) l.computeLineDistances();
      l.renderOrder = editing ? 9 : 5;
      l.frustumCulled = false;
      group.add(l);
    };

    emit(buckets.inactive, "#5e748b", 1.8, false, 0.72);
    emit(buckets.construction, "#3d6b99", 1.5, true, editing ? 0.9 : 0.5);
    emit(buckets.under, "#1870d5", 2.4, false, 1);
    emit(buckets.fully, "#182230", 2.4, false, 1);
    emit(buckets.over, "#d63b2f", 2.6, false, 1);
    emit(buckets.hover, "#f08c20", 3.0, false, 1);
    emit(buckets.selected, "#00a2ff", 3.2, false, 1);
    emit(pointCrosses, editing ? "#1870d5" : "#5e748b", 1.7, false, 0.95);

    if (editing && editPts.length >= 3) {
      const pg = new THREE.BufferGeometry();
      pg.setAttribute("position", new THREE.Float32BufferAttribute(editPts, 3));
      const ptsMesh = new THREE.Points(
        pg,
        new THREE.PointsMaterial({ color: "#1870d5", size: 7, sizeAttenuation: false, depthTest: false }),
      );
      ptsMesh.renderOrder = 10;
      group.add(ptsMesh);
    }
  }
}

// ---- 3D Sketch Interactive Controller with SolidWorks Tab-Plane Cycling ----

export type WorkPlane3D = "XY" | "YZ" | "ZX";
export type Tool3D = "select3d" | "3d_line" | "3d_centerline" | "3d_arc" | "3d_spline" | "3d_point" | "3d_dimension";

export interface Sketch3DHost {
  addEntity3D(input: Entity3DInput, cons?: Constraint3DInput[]): Promise<void>;
  addConstraint3D(input: Constraint3DInput): Promise<void>;
  deleteEntities3D(ids: string[]): Promise<void>;
  askNumber(title: string, label: string, initial: number): Promise<number | null>;
  onStateChange?(): void;
}

interface Snap3DResult {
  pt: Vec3;
  label: string;
  axisHint?: "along_x" | "along_y" | "along_z";
  coincidentRef?: { entity: string; point: number };
}

export class Sketch3DController {
  tool: Tool3D = "3d_line";
  plane: WorkPlane3D = "XY";
  anchor: Vec3 = { x: 0, y: 0, z: 0 };
  selection: string[] = [];
  hoverEntity: string | null = null;
  pending: Vec3[] = [];
  cursor: Vec3 | null = null;
  lastSnap: Snap3DResult | null = null;

  private vp: Viewport;
  private host: Sketch3DHost;
  private snap: Snapshot | null = null;
  private activeSketch: Sketch3DView | null = null;
  private selectedRelation: string | null = null;
  private group = new THREE.Group();
  private resolution = new THREE.Vector2(1440, 900);
  private lastPointRef: { entity: string; point: number } | null = null;

  constructor(vp: Viewport, host: Sketch3DHost) {
    this.vp = vp;
    this.host = host;
    this.group.visible = false;
    this.vp.overlayGroup.add(this.group);
  }

  setResolution(w: number, h: number) {
    this.resolution.set(w, h);
  }

  sync(snap: Snapshot | null) {
    const sk3 = snap?.mode === "sketch3d" ? (snap.sketch3d ?? null) : null;
    const wasActive = !!this.activeSketch;
    if (sk3?.id !== this.activeSketch?.id || snap?.docId !== this.snap?.docId) this.selectedRelation = null;
    this.snap = snap;
    this.activeSketch = sk3;
    if (!sk3) {
      if (wasActive) {
        this.pending = [];
        this.selection = [];
        this.hoverEntity = null;
        this.lastPointRef = null;
        this.group.visible = false;
        this.clearGroup();
        this.vp.setCursorBadge(null);
      }
      return;
    }
    this.group.visible = true;
    const validIds = new Set((sk3.entities ?? []).filter((e): e is Entity3D => !!e).map((e) => e.id));
    this.selection = this.selection.filter((id) => validIds.has(id));
    this.rebuildVisuals();
    this.syncRelationGlyphs();
  }

  selectRelation(id: string) {
    this.selectedRelation = id;
    this.syncRelationGlyphs();
  }

  private syncRelationGlyphs() {
    const sk = this.activeSketch;
    if (!sk) return;
    const entities = new Map((sk.entities ?? []).flatMap(e => e ? [[e.id, e] as const] : []));
    const slots = new Map<string, number>();
    const glyphs: RelationGlyphSpec[] = [];
    for (const c of sk.constraints ?? []) {
      if (!c || isDimension3D(c.kind)) continue;
      const point = [c.a, c.b].map(ref => {
        if (ref?.entity === "__origin__") return { x: 0, y: 0, z: 0 };
        return ref ? entities.get(ref.entity)?.pts[ref.point] : undefined;
      }).find(p => p !== undefined);
      const entity = entities.get(c.refs?.[0] ?? "");
      const a = entity?.pts[0], b = entity?.pts[1];
      const anchor = point ?? (a && b ? { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2, z: (a.z + b.z) / 2 } : a);
      if (!anchor) continue;
      const key = `${Math.round(anchor.x)},${Math.round(anchor.y)},${Math.round(anchor.z)}`;
      const slot = slots.get(key) ?? 0;
      slots.set(key, slot + 1);
      glyphs.push({
        id: c.id, kind: c.kind, slot, title: relationLabel(c.kind),
        pos: new THREE.Vector3(anchor.x, anchor.y, anchor.z), selected: this.selectedRelation === c.id,
      });
    }
    this.vp.setRelationGlyphs(glyphs);
  }

  isActive(): boolean {
    return !!this.activeSketch;
  }

  setTool(tool: Tool3D) {
    this.tool = tool;
    this.pending = [];
    this.lastPointRef = null;
    this.rebuildVisuals();
    this.host.onStateChange?.();
  }

  setPlane(plane: WorkPlane3D) {
    this.plane = plane;
    this.rebuildVisuals();
    this.host.onStateChange?.();
  }

  /** SolidWorks Tab-key working plane cycling: XY → YZ → ZX → XY */
  cyclePlane(): WorkPlane3D {
    this.plane = this.plane === "XY" ? "YZ" : this.plane === "YZ" ? "ZX" : "XY";
    this.rebuildVisuals();
    this.host.onStateChange?.();
    return this.plane;
  }

  /** Build the THREE.Plane for the active working plane passing through anchor. */
  private currentWorkPlane(): THREE.Plane {
    const a = new THREE.Vector3(this.anchor.x, this.anchor.y, this.anchor.z);
    const n =
      this.plane === "XY"
        ? new THREE.Vector3(0, 0, 1)
        : this.plane === "YZ"
          ? new THREE.Vector3(1, 0, 0)
          : new THREE.Vector3(0, 1, 0);
    return new THREE.Plane().setFromNormalAndCoplanarPoint(n, a);
  }

  private snapPoint3D(raw: Vec3): Snap3DResult {
    const snapTol = Math.max(1.5, this.vp.distance * 0.015);
    let best: Snap3DResult | null = null;
    let bestD = snapTol;

    const consider = (pt: Vec3, label: string, ref?: { entity: string; point: number }) => {
      const d = Math.hypot(pt.x - raw.x, pt.y - raw.y, pt.z - raw.z);
      if (d < bestD) {
        bestD = d;
        best = { pt, label, coincidentRef: ref };
      }
    };

    // 1. Global Origin
    consider({ x: 0, y: 0, z: 0 }, "原点 (0,0,0)", { entity: "__origin__", point: 0 });

    // 2. Existing 3D sketch vertices & line midpoints
    for (const e of this.activeSketch?.entities ?? []) {
      if (!e) continue;
      e.pts.forEach((p, idx) => consider(p, "3D 端点", { entity: e.id, point: idx }));
      if ((e.kind === "3d_line" || e.kind === "3d_centerline") && e.pts.length >= 2) {
        const a = e.pts[0]!;
        const b = e.pts[1]!;
        consider({ x: 0.5 * (a.x + b.x), y: 0.5 * (a.y + b.y), z: 0.5 * (a.z + b.z) }, "中点");
      }
    }

    // 3. Solid body vertices from edge groups
    for (const body of this.snap?.bodies ?? []) {
      if (body.hidden) continue;
      for (const eg of body.edgeGroups ?? []) {
        consider(eg.a, "实体顶点");
        consider(eg.b, "实体顶点");
      }
    }

    if (best) return best;

    // 4. Principal axis alignment (Along X / Y / Z) relative to last pending point
    const refPt = this.pending.length > 0 ? this.pending[this.pending.length - 1]! : this.anchor;
    const dx = raw.x - refPt.x;
    const dy = raw.y - refPt.y;
    const dz = raw.z - refPt.z;
    const len = Math.hypot(dx, dy, dz);
    if (len > 1e-3 && this.pending.length > 0) {
      const angTol = 0.08; // ~4.5 degrees
      if (Math.hypot(dy, dz) / len < angTol) {
        return { pt: { x: raw.x, y: refPt.y, z: refPt.z }, label: "沿 X", axisHint: "along_x" };
      }
      if (Math.hypot(dx, dz) / len < angTol) {
        return { pt: { x: refPt.x, y: raw.y, z: refPt.z }, label: "沿 Y", axisHint: "along_y" };
      }
      if (Math.hypot(dx, dy) / len < angTol) {
        return { pt: { x: refPt.x, y: refPt.y, z: raw.z }, label: "沿 Z", axisHint: "along_z" };
      }
    }

    return { pt: raw, label: `平面 ${this.plane}` };
  }

  onPointerMove(screenX: number, screenY: number) {
    if (!this.activeSketch) return;
    if (this.tool === "select3d" || this.tool === "3d_dimension") {
      this.hoverEntity = this.pickEntity3D(screenX, screenY);
      this.vp.setCursorBadge({
        x: screenX,
        y: screenY,
        symbol: this.plane,
        hint: this.hoverEntity ? "拾取 3D 实体" : "Tab 切换平面",
      });
      this.rebuildVisuals();
      return;
    }
    const raw = this.vp.rayOnWorldPlane(screenX, screenY, this.currentWorkPlane());
    if (!raw) return;
    this.lastSnap = this.snapPoint3D(raw);
    this.cursor = this.lastSnap.pt;
    const p = this.cursor;
    this.vp.setCursorBadge({
      x: screenX,
      y: screenY,
      symbol: this.plane,
      hint: this.lastSnap.label,
      readout: `(${p.x.toFixed(1)}, ${p.y.toFixed(1)}, ${p.z.toFixed(1)})`,
    });
    this.rebuildVisuals();
  }

  async onPointerClick(screenX: number, screenY: number, additive = false): Promise<boolean> {
    if (!this.activeSketch) return false;
    if (this.tool === "select3d") {
      const hit = this.pickEntity3D(screenX, screenY);
      if (!hit) {
        if (!additive) this.selection = [];
      } else if (additive) {
        if (this.selection.includes(hit)) this.selection = this.selection.filter((x) => x !== hit);
        else this.selection = [...this.selection, hit];
      } else {
        this.selection = [hit];
      }
      this.rebuildVisuals();
      this.host.onStateChange?.();
      return true;
    }

    if (this.tool === "3d_dimension") {
      const hit = this.pickEntity3D(screenX, screenY);
      if (!hit) return false;
      const e = (this.activeSketch.entities ?? []).find((x) => x?.id === hit);
      if (!e) return false;
      if ((e.kind === "3d_line" || e.kind === "3d_centerline") && e.pts.length >= 2) {
        const cur = Math.hypot(
          e.pts[1]!.x - e.pts[0]!.x,
          e.pts[1]!.y - e.pts[0]!.y,
          e.pts[1]!.z - e.pts[0]!.z,
        );
        const val = await this.host.askNumber("3D 智能尺寸", "长度 (mm)", Number(cur.toFixed(2)));
        if (val !== null && val > 0) {
          await this.host.addConstraint3D({
            kind: "distance_3d",
            refs: [e.id],
            a: { entity: "", point: 0 },
            b: { entity: "", point: 0 },
            value: val,
          });
        }
        return true;
      }
      if (e.kind === "3d_arc" && e.pts.length >= 3) {
        const info = circleFrom3Points3D(e.pts[0]!, e.pts[1]!, e.pts[2]!);
        const val = await this.host.askNumber("3D 圆弧半径", "半径 (mm)", Number((info?.radius ?? 10).toFixed(2)));
        if (val !== null && val > 0) {
          await this.host.addConstraint3D({
            kind: "radius_3d",
            refs: [e.id],
            a: { entity: "", point: 0 },
            b: { entity: "", point: 0 },
            value: val,
          });
        }
        return true;
      }
      return false;
    }

    const raw = this.vp.rayOnWorldPlane(screenX, screenY, this.currentWorkPlane());
    if (!raw) return false;
    const snapped = this.snapPoint3D(raw);
    const pt = snapped.pt;

    if (this.tool === "3d_point") {
      await this.host.addEntity3D({ kind: "3d_point", pts: [pt] });
      this.anchor = pt;
      this.rebuildVisuals();
      return true;
    }

    if (this.tool === "3d_line" || this.tool === "3d_centerline") {
      if (this.pending.length === 0) {
        this.pending = [pt];
        this.anchor = pt;
        this.lastPointRef = snapped.coincidentRef ?? null;
        this.rebuildVisuals();
        return true;
      }
      const p0 = this.pending[0]!;
      const cons: Constraint3DInput[] = [];
      if (this.lastPointRef) {
        cons.push({
          kind: "coincident_3d",
          a: { entity: "__new__", point: 0 },
          b: this.lastPointRef,
        });
      }
      if (snapped.coincidentRef) {
        cons.push({
          kind: "coincident_3d",
          a: { entity: "__new__", point: 1 },
          b: snapped.coincidentRef,
        });
      }
      if (snapped.axisHint) {
        cons.push({
          kind: snapped.axisHint,
          refs: ["__new__"],
          a: { entity: "", point: 0 },
          b: { entity: "", point: 0 },
        });
      }
      await this.host.addEntity3D(
        { kind: this.tool, pts: [p0, pt], construction: this.tool === "3d_centerline" },
        cons,
      );
      // Chain next 3D line segment from endpoint and move working triad to new endpoint!
      const newEnts = this.activeSketch?.entities ?? [];
      const newest = newEnts[newEnts.length - 1];
      this.pending = [pt];
      this.anchor = pt;
      this.lastPointRef = newest ? { entity: newest.id, point: 1 } : null;
      this.rebuildVisuals();
      return true;
    }

    if (this.tool === "3d_arc") {
      this.pending.push(pt);
      this.anchor = pt;
      if (this.pending.length === 3) {
        const [sPt, mPt, ePt] = this.pending;
        this.pending = [];
        await this.host.addEntity3D({ kind: "3d_arc", pts: [sPt!, mPt!, ePt!] });
      }
      this.rebuildVisuals();
      return true;
    }

    if (this.tool === "3d_spline") {
      this.pending.push(pt);
      this.anchor = pt;
      this.rebuildVisuals();
      return true;
    }

    return false;
  }

  async finishPending(): Promise<boolean> {
    if (this.tool === "3d_spline" && this.pending.length >= 2) {
      const pts = this.pending.slice();
      this.pending = [];
      await this.host.addEntity3D({ kind: "3d_spline", pts });
      this.rebuildVisuals();
      return true;
    }
    if (this.pending.length > 0) {
      this.pending = [];
      this.lastPointRef = null;
      this.rebuildVisuals();
      return true;
    }
    return false;
  }

  async onKeyDown(ev: KeyboardEvent): Promise<boolean> {
    if (!this.activeSketch) return false;
    if (ev.key === "Tab") {
      ev.preventDefault();
      this.cyclePlane();
      return true;
    }
    if (ev.key === "Enter") {
      return this.finishPending();
    }
    if (ev.key === "Escape") {
      if (this.pending.length > 0) {
        this.pending = [];
        this.lastPointRef = null;
        this.rebuildVisuals();
        return true;
      }
      if (this.tool !== "select3d") {
        this.setTool("select3d");
        return true;
      }
    }
    if ((ev.key === "Delete" || ev.key === "Backspace") && this.selection.length > 0) {
      ev.preventDefault();
      const ids = this.selection.slice();
      this.selection = [];
      await this.host.deleteEntities3D(ids);
      return true;
    }
    return false;
  }

  private pickEntity3D(sx: number, sy: number): string | null {
    if (!this.activeSketch) return null;
    let bestId: string | null = null;
    let bestDist = 11;
    for (const e of this.activeSketch.entities ?? []) {
      if (!e) continue;
      const pl = entity3DPolyline(e);
      if (pl.length === 1) {
        const pr = this.vp.project(new THREE.Vector3(pl[0]!.x, pl[0]!.y, pl[0]!.z));
        if (!pr.behind) {
          const d = Math.hypot(pr.x - sx, pr.y - sy);
          if (d < bestDist) {
            bestDist = d;
            bestId = e.id;
          }
        }
        continue;
      }
      for (let i = 0; i + 1 < pl.length; i++) {
        const a = this.vp.project(new THREE.Vector3(pl[i]!.x, pl[i]!.y, pl[i]!.z));
        const b = this.vp.project(new THREE.Vector3(pl[i + 1]!.x, pl[i + 1]!.y, pl[i + 1]!.z));
        if (a.behind || b.behind) continue;
        const dx = b.x - a.x;
        const dy = b.y - a.y;
        const l2 = dx * dx + dy * dy;
        const t = l2 > 1e-6 ? Math.max(0, Math.min(1, ((sx - a.x) * dx + (sy - a.y) * dy) / l2)) : 0;
        const d = Math.hypot(sx - (a.x + t * dx), sy - (a.y + t * dy));
        if (d < bestDist) {
          bestDist = d;
          bestId = e.id;
        }
      }
    }
    return bestId;
  }

  private clearGroup() {
    for (const child of [...this.group.children]) {
      const o = child as THREE.Mesh | LineSegments2 | THREE.Points;
      o.geometry?.dispose();
      const m = o.material;
      if (Array.isArray(m)) m.forEach((x) => x.dispose());
      else m?.dispose();
    }
    this.group.clear();
  }

  private rebuildVisuals() {
    this.clearGroup();
    if (!this.activeSketch) {
      this.vp.invalidate();
      return;
    }

    // 1. Visual 3D Working Plane Triad & Active Plane Patch at anchor
    const sz = Math.max(12, Math.min(45, this.vp.distance * 0.1));
    const a = this.anchor;
    const emitLine = (pts: number[], color: string, width: number, dashed = false) => {
      if (pts.length < 6) return;
      const g = new LineSegmentsGeometry();
      g.setPositions(pts);
      const m = new LineMaterial({ color, linewidth: width, dashed, dashSize: 2.5, gapSize: 2, depthTest: false, resolution: this.resolution });
      const l = new LineSegments2(g, m);
      if (dashed) l.computeLineDistances();
      l.renderOrder = 11;
      l.frustumCulled = false;
      this.group.add(l);
    };

    // Active triad axes (active plane's 2 axes are bright & thick, normal axis is thin dashed)
    const xActive = this.plane === "XY" || this.plane === "ZX";
    const yActive = this.plane === "XY" || this.plane === "YZ";
    const zActive = this.plane === "YZ" || this.plane === "ZX";
    emitLine([a.x, a.y, a.z, a.x + sz, a.y, a.z], "#e23d32", xActive ? 2.8 : 1.3, !xActive);
    emitLine([a.x, a.y, a.z, a.x, a.y + sz, a.z], "#28a745", yActive ? 2.8 : 1.3, !yActive);
    emitLine([a.x, a.y, a.z, a.x, a.y, a.z + sz], "#2278e8", zActive ? 2.8 : 1.3, !zActive);

    // Translucent active working plane square patch
    const patchSz = sz * 0.72;
    const pGeom = new THREE.PlaneGeometry(patchSz, patchSz);
    const patchColor = this.plane === "XY" ? "#3b82f6" : this.plane === "YZ" ? "#ef4444" : "#22c55e";
    const pMat = new THREE.MeshBasicMaterial({
      color: patchColor,
      transparent: true,
      opacity: 0.14,
      side: THREE.DoubleSide,
      depthWrite: false,
    });
    const patch = new THREE.Mesh(pGeom, pMat);
    if (this.plane === "XY") {
      patch.position.set(a.x + patchSz / 2, a.y + patchSz / 2, a.z);
    } else if (this.plane === "YZ") {
      patch.rotation.y = Math.PI / 2;
      patch.position.set(a.x, a.y + patchSz / 2, a.z + patchSz / 2);
    } else {
      patch.rotation.x = -Math.PI / 2;
      patch.position.set(a.x + patchSz / 2, a.y, a.z + patchSz / 2);
    }
    patch.renderOrder = 6;
    this.group.add(patch);

    // 2. Live drawing preview
    if (this.pending.length > 0 && this.cursor) {
      let prevPts: Vec3[] = [];
      if (this.tool === "3d_line" || this.tool === "3d_centerline") {
        prevPts = [this.pending[0]!, this.cursor];
      } else if (this.tool === "3d_arc") {
        if (this.pending.length === 1) prevPts = [this.pending[0]!, this.cursor];
        else prevPts = sampleArc3D(this.pending[0]!, this.pending[1]!, this.cursor);
      } else if (this.tool === "3d_spline") {
        prevPts = sampleSpline3D([...this.pending, this.cursor], false);
      }
      if (prevPts.length >= 2) {
        const segs: number[] = [];
        for (let i = 0; i + 1 < prevPts.length; i++) {
          segs.push(prevPts[i]!.x, prevPts[i]!.y, prevPts[i]!.z, prevPts[i + 1]!.x, prevPts[i + 1]!.y, prevPts[i + 1]!.z);
        }
        const hintColor = this.lastSnap?.axisHint === "along_x" ? "#e23d32"
          : this.lastSnap?.axisHint === "along_y" ? "#28a745"
          : this.lastSnap?.axisHint === "along_z" ? "#2278e8" : "#0095ff";
        emitLine(segs, hintColor, 2.2, this.tool === "3d_centerline");
      }
    }

    this.vp.invalidate();
  }
}

// ---- 3D Sketch PropertyManager Renderer ------------------------------------

export interface Sketch3DPanelHandlers {
  activeTool: Tool3D;
  activePlane: WorkPlane3D;
  selectedIds: string[];
  setTool(t: Tool3D): void;
  setPlane(p: WorkPlane3D): void;
  addPointXYZ(pt: Vec3): void;
  addConstraint(c: Constraint3DInput): void;
  updateDimension(id: string, value: number): void;
  deleteConstraint(id: string): void;
  askNumber?(label: string, initial: number, unit?: string): Promise<number | null>;
  finish(): void;
  cancel(): void;
}

function esc(s: string): string {
  return s.replace(/[&<>"']/g, (m) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[m] ?? m));
}

const relations3D = [
  { kind: "along_x", min: 1 }, { kind: "along_y", min: 1 }, { kind: "along_z", min: 1 },
  { kind: "fixed_3d", min: 1 }, { kind: "parallel_3d", min: 2 },
  { kind: "perpendicular_3d", min: 2 }, { kind: "equal_3d", min: 2 },
];

export function relationChoices3D(selectionCount: number) {
  return relations3D.filter(r => selectionCount >= r.min);
}

function isDimension3D(kind: string) {
  return kind === "distance_3d" || kind === "angle_3d" || kind === "radius_3d";
}

export function renderSketch3DPanel(host: HTMLElement, sk3: Sketch3DView, h: Sketch3DPanelHandlers) {
  host.replaceChildren();
  const wrap = document.createElement("div");
  wrap.className = "property";
  const stText = sk3.status === "fully" ? "完全定义" : sk3.status === "under" ? `欠定义 (${sk3.dof})` : "约束冲突";
  const stColor = sk3.status === "fully" ? "var(--ok)" : sk3.status === "under" ? "var(--accent)" : "var(--warn)";

  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${esc(sk3.name)} (3D 草图)</strong>
        <div class="pm-actions">
          <button class="iconbtn ok" id="pm3-ok" title="退出并保存 3D 草图">✓</button>
          <button class="iconbtn cancel" id="pm3-cancel" title="放弃 3D 草图修改">✕</button>
        </div>
      </div>
      <div class="pm-note" style="display:flex;justify-content:space-between">
        <span>活动平面：<strong>${h.activePlane}</strong> (按 Tab 切换)</span>
        <span style="color:${stColor};font-weight:600">${esc(stText)}</span>
      </div>
    </div>
    <div class="pm-body" id="pm3-body"></div>`;
  host.appendChild(wrap);
  wrap.querySelector("#pm3-ok")!.addEventListener("click", () => h.finish());
  wrap.querySelector("#pm3-cancel")!.addEventListener("click", () => h.cancel());

  const body = wrap.querySelector<HTMLElement>("#pm3-body")!;

  // 1. Working Plane Triad Selector (XY / YZ / ZX)
  const gPlane = document.createElement("div");
  gPlane.className = "pm-group";
  gPlane.innerHTML = `
    <div class="pm-group-hd"><span>工作平面 (Tab 循环切换)</span></div>
    <div class="pm-group-body">
      <div class="pm-seg" id="pm3-planes">
        ${(["XY", "YZ", "ZX"] as WorkPlane3D[]).map((pl) => `<button type="button" data-pl="${pl}" class="${h.activePlane === pl ? "on" : ""}">${pl} 平面</button>`).join("")}
      </div>
      <div class="pm-note" style="margin-top:4px">绘制 3D 直线/圆弧/样条时按 <strong>Tab</strong> 实时切换 XY → YZ → ZX 工作平面。</div>
    </div>`;
  gPlane.querySelectorAll<HTMLButtonElement>("[data-pl]").forEach((b) => {
    b.addEventListener("click", () => h.setPlane(b.dataset.pl as WorkPlane3D));
  });
  body.appendChild(gPlane);

  // 2. 3D Drawing Tools + Direct XYZ Input
  const tools: { id: Tool3D; label: string }[] = [
    { id: "select3d", label: "选择" },
    { id: "3d_line", label: "3D直线" },
    { id: "3d_centerline", label: "3D中心线" },
    { id: "3d_arc", label: "3D圆弧" },
    { id: "3d_spline", label: "3D样条" },
    { id: "3d_point", label: "3D点" },
    { id: "3d_dimension", label: "3D尺寸" },
  ];
  const gTools = document.createElement("div");
  gTools.className = "pm-group";
  gTools.innerHTML = `
    <div class="pm-group-hd"><span>3D 草图工具</span></div>
    <div class="pm-group-body">
      <div class="pm-relations" id="pm3-tools">
        ${tools.map((t) => `<button type="button" class="relbtn ${h.activeTool === t.id ? "on" : ""}" data-t3="${t.id}">${t.label}</button>`).join("")}
      </div>
      <div class="pm-row" style="margin-top:6px"><label>X</label><input type="number" id="pm3-x" value="0" step="5"/></div>
      <div class="pm-row"><label>Y</label><input type="number" id="pm3-y" value="0" step="5"/></div>
      <div class="pm-row"><label>Z</label><input type="number" id="pm3-z" value="0" step="5"/></div>
      <button type="button" class="relbtn" id="pm3-addpt" style="width:100%;margin-top:4px">在坐标处放置 3D 点</button>
    </div>`;
  gTools.querySelectorAll<HTMLButtonElement>("[data-t3]").forEach((b) => {
    b.addEventListener("click", () => h.setTool(b.dataset.t3 as Tool3D));
  });
  gTools.querySelector("#pm3-addpt")!.addEventListener("click", () => {
    const x = Number((gTools.querySelector("#pm3-x") as HTMLInputElement).value) || 0;
    const y = Number((gTools.querySelector("#pm3-y") as HTMLInputElement).value) || 0;
    const z = Number((gTools.querySelector("#pm3-z") as HTMLInputElement).value) || 0;
    h.addPointXYZ({ x, y, z });
  });
  body.appendChild(gTools);

  // 3. 3D Relations & Dimensions on Selected Entities
  const gRel = document.createElement("div");
  gRel.className = "pm-group";
  const relBtns: { kind: string; label: string; min: number }[] = [
    ...relationChoices3D(h.selectedIds.length).map(r => ({ ...r, label: relationLabel(r.kind) })),
    { kind: "distance_3d", label: "长度", min: 1 },
    { kind: "angle_3d", label: "角度", min: 2 },
    { kind: "radius_3d", label: "半径", min: 1 },
  ];
  gRel.innerHTML = `
    <div class="pm-group-hd"><span>添加 3D 几何关系（已选 ${h.selectedIds.length}）</span></div>
    <div class="pm-group-body">
      <div class="pm-relations" id="pm3-rels">
        ${relBtns
          .filter((r) => h.selectedIds.length >= r.min)
          .map((r) => `<button type="button" class="relbtn" data-r3="${r.kind}">${relationBadge(r.kind)}${r.label}</button>`)
          .join("") || `<span class="pm-note">选择 1–2 个 3D 实体后可添加 3D 关系（沿 X/Y/Z、平行、垂直、相等、距离、角度、半径）。</span>`}
      </div>
    </div>`;
  gRel.querySelectorAll<HTMLButtonElement>("[data-r3]").forEach((b) => {
    b.addEventListener("click", async () => {
      const kind = b.dataset.r3!;
      let value: number | undefined;
      if (isDimension3D(kind)) {
        const defVal = kind === "angle_3d" ? 90 : 20;
        const unit = kind === "angle_3d" ? "°" : "mm";
        const label = kind === "angle_3d" ? "3D 角度" : kind === "radius_3d" ? "3D 半径" : "3D 长度/距离";
        if (h.askNumber) {
          const picked = await h.askNumber(label, defVal, unit);
          if (picked === null || !Number.isFinite(picked) || picked <= 0) return;
          value = picked;
        } else {
          value = defVal;
        }
      }
      h.addConstraint({
        kind,
        refs: h.selectedIds.slice(0, 2),
        a: { entity: "", point: 0 },
        b: { entity: "", point: 0 },
        value,
      });
    });
  });
  body.appendChild(gRel);

  // 4. Existing 3D Constraints & Dimensions List
  const cons = (sk3.constraints ?? []).filter((c): c is NonNullable<typeof c> => !!c);
  const gList = document.createElement("div");
  gList.className = "pm-group";
  gList.innerHTML = `
    <div class="pm-group-hd"><span>现有 3D 约束与尺寸 (${cons.length})</span></div>
    <div class="pm-group-body" id="pm3-clist">
      ${cons.length === 0 ? `<span class="pm-note">暂无 3D 约束</span>` : ""}
    </div>`;
  const clist = gList.querySelector<HTMLElement>("#pm3-clist")!;
  for (const c of cons) {
    const row = document.createElement("div");
    row.className = "node";
    row.style.height = "22px";
    const isDim = isDimension3D(c.kind);
    const valStr = isDim ? ` = ${(c.value ?? 0).toFixed(2)}${c.kind === "angle_3d" ? "°" : " mm"}` : "";
    row.innerHTML = `${relationBadge(c.kind)}<span class="label">${esc(relationLabel(c.kind))}${valStr}</span><div style="display:flex;gap:3px">${isDim ? `<button type="button" class="relbtn" data-ed="${c.id}">改</button>` : ""}<button type="button" class="relbtn" data-del="${c.id}">✕</button></div>`;
    row.querySelector(`[data-del="${c.id}"]`)?.addEventListener("click", () => h.deleteConstraint(c.id));
    row.querySelector(`[data-ed="${c.id}"]`)?.addEventListener("click", async () => {
      const unit = c.kind === "angle_3d" ? "°" : "mm";
      const next = h.askNumber
        ? await h.askNumber(`修改 ${c.kind}`, c.value ?? 10, unit)
        : null;
      if (next !== null && Number.isFinite(next) && next > 0) {
        h.updateDimension(c.id, next);
      }
    });
    clist.appendChild(row);
  }
  body.appendChild(gList);
}

// ---- 2D Advanced Sketch PropertyManagers (Text / Transform / Block / FullyDefine / Patterns) ----

export type SketchAdvPMKind =
  | "text"
  | "transform"
  | "block"
  | "fullyDefine"
  | "linearPattern"
  | "circularPattern";

export interface SketchAdvPMHandlers {
  selectedIds: string[];
  onClose(): void;
  onAddOrUpdateText(input: SketchTextInput): Promise<void>;
  onTransform(input: SketchTransformInput): Promise<void>;
  onBlockOp(input: SketchBlockInput): Promise<void>;
  onFullyDefine(opts: FullyDefineOptions): Promise<void>;
  onLinearPattern(
    entityIds: string[],
    dir1: Vec2,
    count1: number,
    spacing1: number,
    dir2: Vec2,
    count2: number,
    spacing2: number,
  ): Promise<void>;
  onCircularPattern(entityIds: string[], center: Vec2, count: number, angleDeg: number): Promise<void>;
}

export function renderSketchAdvPM(
  host: HTMLElement,
  kind: SketchAdvPMKind,
  snap: Snapshot,
  sk: SketchView,
  h: SketchAdvPMHandlers,
) {
  host.replaceChildren();
  const titles: Record<SketchAdvPMKind, string> = {
    text: "草图文字",
    transform: "移动 / 复制 / 旋转 / 缩放实体",
    block: "草图块",
    fullyDefine: "完全定义草图",
    linearPattern: "线性草图阵列",
    circularPattern: "圆周草图阵列",
  };
  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${titles[kind]}</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn ok" id="pmadv-ok" title="确定">✓</button>
          <button type="button" class="iconbtn cancel" id="pmadv-cancel" title="返回草图">✕</button>
        </div>
      </div>
    </div>
    <div class="pm-body" id="pmadv-body"></div>`;
  host.appendChild(wrap);
  wrap.querySelector("#pmadv-cancel")!.addEventListener("click", () => h.onClose());
  const body = wrap.querySelector<HTMLElement>("#pmadv-body")!;
  const ents = entitiesOf(sk);
  const numVal = (sel: string, fb: number) => {
    const raw = (body.querySelector(sel) as HTMLInputElement | null)?.value;
    const n = raw !== undefined && raw !== "" ? Number(raw) : NaN;
    return Number.isFinite(n) ? n : fb;
  };

  if (kind === "text") {
    const existingText = ents.find((e) => h.selectedIds.includes(e.id) && e.kind === "text");
    const curves = ents.filter((e) => e.kind !== "text" && e.kind !== "point");
    const guide = existingText?.textCurveId;
    const missingGuide = guide && !curves.some(e => e.id === guide);
    body.innerHTML = `
      <div class="pm-group">
        <div class="pm-group-hd"><span>文字内容与样式</span></div>
        <div class="pm-group-body">
          <div class="pm-row"><label>文字</label><input type="text" id="st-txt" value="${esc(existingText?.text ?? "OPENSOLID")}"/></div>
          <div class="pm-row"><label>字高 (mm)</label><input type="number" id="st-h" value="${existingText?.textHeight ?? 10}" min="1" step="1"/></div>
          <div class="pm-row"><label>间距 (%)</label><input type="number" id="st-sp" value="${Math.round(((existingText?.textSpacing ?? 1) > 5 ? (existingText?.textSpacing ?? 100) : (existingText?.textSpacing ?? 1) * 100))}" min="50" max="300" step="5"/></div>
          <div class="pm-row"><label>旋转 (°)</label><input type="number" id="st-rot" value="${Math.round(((existingText?.rotation ?? 0) * 180) / Math.PI)}" step="5"/></div>
          <div class="pm-row"><label>位置 X</label><input type="number" id="st-x" value="${existingText?.pts[0]?.x ?? 0}" step="2"/></div>
          <div class="pm-row"><label>位置 Y</label><input type="number" id="st-y" value="${existingText?.pts[0]?.y ?? 0}" step="2"/></div>
          <label class="pm-check"><input type="checkbox" id="st-bold" ${existingText?.textBold ? "checked" : ""}/>粗体 (Bold)</label>
          <label class="pm-check"><input type="checkbox" id="st-italic" ${existingText?.textItalic ? "checked" : ""}/>斜体 (Italic)</label>
          <div class="pm-row"><label>沿曲线</label>
            <select id="st-curve">
              <option value="">（无 — 自由放置）</option>
              ${missingGuide ? `<option selected value="${esc(guide)}">基线已丢失（${esc(guide)}）</option>` : ""}
              ${curves.map((c) => `<option value="${esc(c.id)}" ${existingText?.textCurveId === c.id ? "selected" : ""}>${esc(c.kind)} (${esc(c.id)})</option>`).join("")}
            </select>
          </div>
          <div class="pm-note">沿直线、圆弧、圆、椭圆或样条排布时，字形按弧长定位。仅用于定位的基线请设为构造线。退出草图后可拉伸或旋转文字。</div>
        </div>
      </div>`;
    wrap.querySelector("#pmadv-ok")!.addEventListener("click", async () => {
      await h.onAddOrUpdateText({
        entityId: existingText?.id,
        text: (body.querySelector("#st-txt") as HTMLInputElement).value.trim() || "CAD",
        pos: {
          x: Number((body.querySelector("#st-x") as HTMLInputElement).value) || 0,
          y: Number((body.querySelector("#st-y") as HTMLInputElement).value) || 0,
        },
        height: Number((body.querySelector("#st-h") as HTMLInputElement).value) || 10,
        spacing: (Number((body.querySelector("#st-sp") as HTMLInputElement).value) || 100) / 100,
        rotationDeg: Number((body.querySelector("#st-rot") as HTMLInputElement).value) || 0,
        bold: (body.querySelector("#st-bold") as HTMLInputElement).checked,
        italic: (body.querySelector("#st-italic") as HTMLInputElement).checked,
        curveId: (body.querySelector("#st-curve") as HTMLSelectElement).value,
      });
      h.onClose();
    });
    return;
  }

  if (kind === "transform") {
    const ids = h.selectedIds.length ? h.selectedIds : ents.map((e) => e.id);
    body.innerHTML = `
      <div class="pm-group">
        <div class="pm-group-hd"><span>变换参数（目标实体：${ids.length}）</span></div>
        <div class="pm-group-body">
          <div class="pm-row"><label>模式</label>
            <select id="tr-mode">
              <option value="move">移动实体</option>
              <option value="copy">复制实体</option>
              <option value="rotate">旋转实体</option>
              <option value="scale">缩放实体</option>
            </select>
          </div>
          <div class="pm-row"><label>ΔX (mm)</label><input type="number" id="tr-dx" value="20" step="5"/></div>
          <div class="pm-row"><label>ΔY (mm)</label><input type="number" id="tr-dy" value="0" step="5"/></div>
          <div class="pm-row"><label>中心 X</label><input type="number" id="tr-cx" value="0" step="5"/></div>
          <div class="pm-row"><label>中心 Y</label><input type="number" id="tr-cy" value="0" step="5"/></div>
          <div class="pm-row"><label>角度 (°)</label><input type="number" id="tr-ang" value="45" step="15"/></div>
          <div class="pm-row"><label>比例</label><input type="number" id="tr-sc" value="1.5" min="0.05" step="0.1"/></div>
          <div class="pm-row"><label>副本数</label><input type="number" id="tr-cp" value="0" min="0" max="50" step="1"/></div>
          <label class="pm-check"><input type="checkbox" id="tr-keep" checked/>保留几何关系</label>
        </div>
      </div>`;
    wrap.querySelector("#pmadv-ok")!.addEventListener("click", async () => {
      await h.onTransform({
        mode: (body.querySelector("#tr-mode") as HTMLSelectElement).value,
        entityIds: ids,
        dx: Number((body.querySelector("#tr-dx") as HTMLInputElement).value) || 0,
        dy: Number((body.querySelector("#tr-dy") as HTMLInputElement).value) || 0,
        center: {
          x: Number((body.querySelector("#tr-cx") as HTMLInputElement).value) || 0,
          y: Number((body.querySelector("#tr-cy") as HTMLInputElement).value) || 0,
        },
        angleDeg: Number((body.querySelector("#tr-ang") as HTMLInputElement).value) || 0,
        scaleFactor: Number((body.querySelector("#tr-sc") as HTMLInputElement).value) || 1,
        copies: Number((body.querySelector("#tr-cp") as HTMLInputElement).value) || 0,
        keepRelations: (body.querySelector("#tr-keep") as HTMLInputElement).checked,
      });
      h.onClose();
    });
    return;
  }

  if (kind === "block") {
    const blocks = (snap.sketchBlocks ?? []).filter((b): b is NonNullable<typeof b> => !!b);
    const instances = (sk.blockInstances ?? []).filter((bi): bi is NonNullable<typeof bi> => !!bi);
    const selIds = h.selectedIds.length ? h.selectedIds : ents.map((e) => e.id);
    body.innerHTML = `
      <div class="pm-group">
        <div class="pm-group-hd"><span>制作块（选中 ${selIds.length} 个实体）</span></div>
        <div class="pm-group-body">
          <div class="pm-row"><label>块名称</label><input type="text" id="blk-name" value="块${blocks.length + 1}"/></div>
          <div class="pm-row"><label>插入点 X</label><input type="number" id="blk-ix" value="0" step="5"/></div>
          <div class="pm-row"><label>插入点 Y</label><input type="number" id="blk-iy" value="0" step="5"/></div>
          <button type="button" class="relbtn" id="blk-make" style="width:100%">制作草图块</button>
        </div>
      </div>
      <div class="pm-group">
        <div class="pm-group-hd"><span>插入块（已有块：${blocks.length}）</span></div>
        <div class="pm-group-body">
          <div class="pm-row"><label>选择块</label>
            <select id="blk-sel">
              ${blocks.map((b) => `<option value="${b.id}">${esc(b.name)} (${(b.entities ?? []).length} 实体)</option>`).join("") || `<option value="">（无可用块）</option>`}
            </select>
          </div>
          <div class="pm-row"><label>位置 X</label><input type="number" id="blk-px" value="30" step="5"/></div>
          <div class="pm-row"><label>位置 Y</label><input type="number" id="blk-py" value="0" step="5"/></div>
          <div class="pm-row"><label>旋转 (°)</label><input type="number" id="blk-rot" value="0" step="15"/></div>
          <div class="pm-row"><label>比例</label><input type="number" id="blk-sc" value="1" min="0.1" step="0.1"/></div>
          <button type="button" class="relbtn" id="blk-ins" style="width:100%" ${blocks.length === 0 ? "disabled" : ""}>插入块实例</button>
        </div>
      </div>
      <div class="pm-group">
        <div class="pm-group-hd"><span>当前草图块实例 (${instances.length})</span></div>
        <div class="pm-group-body" id="blk-insts">
          ${instances.length === 0 ? `<span class="pm-note">暂无块实例</span>` : instances.map((bi) => `<div class="node" style="height:24px"><span class="label">${esc(bi.name)} (${bi.insertion.x.toFixed(1)}, ${bi.insertion.y.toFixed(1)})</span><button type="button" class="relbtn" data-exp="${bi.id}">爆炸</button></div>`).join("")}
        </div>
      </div>`;
    body.querySelector("#blk-make")!.addEventListener("click", async () => {
      await h.onBlockOp({
        action: "make",
        name: (body.querySelector("#blk-name") as HTMLInputElement).value.trim(),
        entityIds: selIds,
        insertion: {
          x: Number((body.querySelector("#blk-ix") as HTMLInputElement).value) || 0,
          y: Number((body.querySelector("#blk-iy") as HTMLInputElement).value) || 0,
        },
      });
    });
    body.querySelector("#blk-ins")?.addEventListener("click", async () => {
      const blockId = (body.querySelector("#blk-sel") as HTMLSelectElement).value;
      if (!blockId) return;
      await h.onBlockOp({
        action: "insert",
        blockId,
        insertion: {
          x: Number((body.querySelector("#blk-px") as HTMLInputElement).value) || 0,
          y: Number((body.querySelector("#blk-py") as HTMLInputElement).value) || 0,
        },
        rotationDeg: Number((body.querySelector("#blk-rot") as HTMLInputElement).value) || 0,
        scale: Number((body.querySelector("#blk-sc") as HTMLInputElement).value) || 1,
      });
    });
    body.querySelectorAll<HTMLButtonElement>("[data-exp]").forEach((b) => {
      b.addEventListener("click", async () => {
        await h.onBlockOp({ action: "explode", instanceId: b.dataset.exp! });
      });
    });
    wrap.querySelector("#pmadv-ok")!.addEventListener("click", () => h.onClose());
    return;
  }

  if (kind === "fullyDefine") {
    body.innerHTML = `
      <div class="pm-group">
        <div class="pm-group-hd"><span>完全定义草图选项</span></div>
        <div class="pm-group-body">
          <div class="pm-row"><label>尺寸方案</label>
            <select id="fd-scheme">
              <option value="baseline">基准尺寸 (Baseline)</option>
              <option value="ordinate">坐标尺寸 (Ordinate)</option>
              <option value="chain">链式尺寸 (Chain)</option>
            </select>
          </div>
          <div class="pm-row"><label>X 基准 (mm)</label><input type="number" id="fd-dx" value="0" step="5"/></div>
          <div class="pm-row"><label>Y 基准 (mm)</label><input type="number" id="fd-dy" value="0" step="5"/></div>
          <label class="pm-check"><input type="checkbox" id="fd-rels" checked/>自动添加几何关系（水平/竖直/重合/同心）</label>
          <label class="pm-check"><input type="checkbox" id="fd-dims" checked/>自动添加驱动尺寸至 0 自由度</label>
          <div class="pm-note">默认以草图原点 (0,0) 为基准，自动补齐缺失约束与尺寸，避免过定义冲突。</div>
        </div>
      </div>`;
    wrap.querySelector("#pmadv-ok")!.addEventListener("click", async () => {
      await h.onFullyDefine({
        entityIds: h.selectedIds.length ? h.selectedIds : undefined,
        scheme: (body.querySelector("#fd-scheme") as HTMLSelectElement).value,
        datumX: Number((body.querySelector("#fd-dx") as HTMLInputElement).value) || 0,
        datumY: Number((body.querySelector("#fd-dy") as HTMLInputElement).value) || 0,
        skipRelations: !(body.querySelector("#fd-rels") as HTMLInputElement).checked,
        skipDimensions: !(body.querySelector("#fd-dims") as HTMLInputElement).checked,
      });
      h.onClose();
    });
    return;
  }

  if (kind === "linearPattern") {
    const ids = h.selectedIds.length ? h.selectedIds : ents.filter((e) => !e.construction).map((e) => e.id);
    body.innerHTML = `
      <div class="pm-group">
        <div class="pm-group-hd"><span>方向 1 (X 轴)</span></div>
        <div class="pm-group-body">
          <div class="pm-row"><label>间距 (mm)</label><input type="number" id="lp-s1" value="25" step="5"/></div>
          <div class="pm-row"><label>数量</label><input type="number" id="lp-c1" value="3" min="1" max="50" step="1"/></div>
          <div class="pm-row"><label>角度 (°)</label><input type="number" id="lp-a1" value="0" step="5"/></div>
        </div>
      </div>
      <div class="pm-group">
        <div class="pm-group-hd"><span>方向 2 (Y 轴)</span></div>
        <div class="pm-group-body">
          <div class="pm-row"><label>间距 (mm)</label><input type="number" id="lp-s2" value="25" step="5"/></div>
          <div class="pm-row"><label>数量</label><input type="number" id="lp-c2" value="1" min="1" max="50" step="1"/></div>
          <div class="pm-row"><label>角度 (°)</label><input type="number" id="lp-a2" value="90" step="5"/></div>
        </div>
      </div>
      <div class="pm-note" style="padding:4px 8px">待阵列实体：${ids.length} 个</div>`;
    wrap.querySelector("#pmadv-ok")!.addEventListener("click", async () => {
      const a1 = (numVal("#lp-a1", 0) * Math.PI) / 180;
      const a2 = (numVal("#lp-a2", 90) * Math.PI) / 180;
      await h.onLinearPattern(
        ids,
        { x: Math.cos(a1), y: Math.sin(a1) },
        Math.max(1, Math.round(numVal("#lp-c1", 2))),
        numVal("#lp-s1", 20),
        { x: Math.cos(a2), y: Math.sin(a2) },
        Math.max(1, Math.round(numVal("#lp-c2", 1))),
        numVal("#lp-s2", 20),
      );
      h.onClose();
    });
    return;
  }

  if (kind === "circularPattern") {
    const ids = h.selectedIds.length ? h.selectedIds : ents.filter((e) => !e.construction).map((e) => e.id);
    body.innerHTML = `
      <div class="pm-group">
        <div class="pm-group-hd"><span>圆周草图阵列参数（实体：${ids.length}）</span></div>
        <div class="pm-group-body">
          <div class="pm-row"><label>中心 X</label><input type="number" id="cp-cx" value="0" step="5"/></div>
          <div class="pm-row"><label>中心 Y</label><input type="number" id="cp-cy" value="0" step="5"/></div>
          <div class="pm-row"><label>数量</label><input type="number" id="cp-n" value="6" min="2" max="100" step="1"/></div>
          <div class="pm-row"><label>总角度 (°)</label><input type="number" id="cp-ang" value="360" min="1" max="360" step="15"/></div>
        </div>
      </div>`;
    wrap.querySelector("#pmadv-ok")!.addEventListener("click", async () => {
      await h.onCircularPattern(
        ids,
        {
          x: Number((body.querySelector("#cp-cx") as HTMLInputElement).value) || 0,
          y: Number((body.querySelector("#cp-cy") as HTMLInputElement).value) || 0,
        },
        Number((body.querySelector("#cp-n") as HTMLInputElement).value) || 4,
        Number((body.querySelector("#cp-ang") as HTMLInputElement).value) || 360,
      );
      h.onClose();
    });
  }
}
