import * as THREE from "three";
import { sampleSpline } from "./spline";
import { LineSegments2 } from "three/examples/jsm/lines/LineSegments2.js";
import { LineSegmentsGeometry } from "three/examples/jsm/lines/LineSegmentsGeometry.js";
import { LineMaterial } from "three/examples/jsm/lines/LineMaterial.js";
import { pickSketchCorner, normalWitness } from "./sketch_corner";
import type { SketchCornerInput, SketchCornerPreview, SketchView, Entity, Vec2, Constraint, RelationInput, EdgeRef, FaceRef } from "./mygo";
import { constraintsOf, entitiesOf } from "./doc";
import {
  Viewport,
  type LabelSpec,
  type RelationGlyphSpec,
  type SelectionItem,
  type SketchViewEx,
} from "./viewport";
import { sampleParabola2D, sampleConic2D, samplePartialEllipse2D, sampleCenterpointArcSlot2D } from "./sketch3d"; // port-sketch3d

export type Tool =
  | "select"
  | "line"
  | "centerline"
  | "midpointLine"
  | "circle"
  | "perimeterCircle"
  | "arc"
  | "tangentArc"
  | "threePtArc"
  | "rect"
  | "centerRect"
  | "threePtRect"
  | "threePtCenterRect"
  | "parallelogram"
  | "slot"
  | "centerSlot"
  | "arcSlot"
  | "polygon"
  | "ellipse"
  | "spline"
  | "point"
  | "dimension"
  | "trim"
  | "extend"
  | "offset"
  | "convert"
  | "mirror"
  | "fillet"
  | "chamfer"
  // port-sketch3d: New 2D entities & split tool
  | "parabola"
  | "conic"
  | "partialEllipse"
  | "centerpointArcSlot"
  | "split";

export interface InferredConstraintSpec {
  kind: string;
  targetEntity?: string;
  targetPoint?: number;
  selfPoint?: number;
  pointPos?: Vec2;
}

export interface AskDimensionRequest {
  id: string | null;
  kind: string;
  label: string;
  initial: number;
  unit: string;
  screenX: number;
  screenY: number;
  driving?: boolean;
}

type EntityOptions = {
  radius?: number; rx?: number; ry?: number; rotation?: number;
  construction?: boolean; cw?: boolean; ccw?: boolean; closed?: boolean;
  rho?: number; startAngle?: number; endAngle?: number; width?: number; // port-sketch3d
};

export interface SketchHost {
  addEntity(
    kind: string,
    pts: Vec2[],
    extra?: EntityOptions,
  ): Promise<void>;
  addRectangle(a: Vec2, b: Vec2): Promise<void>;
  addSlot(a: Vec2, b: Vec2, width: number): Promise<void>;
  addPolygon(center: Vec2, radius: number, sides: number, inscribed: boolean): Promise<void>;
  addDimension(
    kind: string,
    refs: string[],
    a: { entity: string; point: number },
    b: { entity: string; point: number },
    value: number,
    dir: string,
    pos: Vec2,
  ): Promise<void>;
  dragPoint(entity: string, point: number, pos: Vec2): Promise<void>;
  askNumber(title: string, label: string, initial: number): Promise<number | null>;

  // Wave 2 optional rich callbacks (fallback gracefully when Wave 1 main.ts is used)
  addEntityWithRelations?(
    kind: string,
    pts: Vec2[],
    extra: EntityOptions,
    inferred: InferredConstraintSpec[],
  ): Promise<void>;
  addRectangleMode?(mode: "corner" | "center" | "threePt" | "threePtCenter" | "parallelogram", pts: Vec2[], construction: boolean): Promise<void>;
  addArcMode?(mode: "center" | "tangent" | "threePt", pts: Vec2[], ccw: boolean, construction: boolean): Promise<void>;
  addSlotMode?(mode: "straight" | "center" | "arc", pts: Vec2[], width: number): Promise<void>;
  addRelation?(rel: RelationInput): Promise<void>;
  beginDrag?(): Promise<void> | void;
  endDrag?(commit: boolean): Promise<void> | void;
  dragEntity?(entity: string, delta: Vec2): Promise<void>;
  dragCircleRadius?(entity: string, radius: number): Promise<void>;
  trimSketch?(trail: Vec2[]): Promise<void>;
  trimEntity?(entityId: string, point: Vec2): Promise<void>;
  extendEntity?(entityId: string, endPoint: number): Promise<void>;
  offsetEntities?(ids: string[], distance: number, bothSides: boolean, capEnds: boolean): Promise<void>;
  convertEntities?(edges: EdgeRef[], faces: FaceRef[]): Promise<void>;
  mirrorEntities?(ids: string[], axisId: string, copy: boolean): Promise<void>;
  splitEntity?(entityId: string, pt: Vec2): Promise<void>; // port-sketch3d
  previewCorner(input: SketchCornerInput): Promise<SketchCornerPreview>;
  applyCorner(input: SketchCornerInput): Promise<void>;
  reportError(error: unknown): void;
  toggleConstruction?(ids: string[]): Promise<void>;
  updateDimension?(id: string, value: number, driving?: boolean): Promise<void>;
  updateDimensionPos?(id: string, pos: Vec2): Promise<void>;
  askDimensionValue?(req: AskDimensionRequest): Promise<{ value: number; driving?: boolean } | null>;
  onSelectionChange?(items: SelectionItem[]): void;
  onHoverChange?(entityId: string | null, pointRef: { entity: string; point: number } | null): void;
  onCursorInfo?(info: { hint: string; symbol: string; pos: Vec2 | null; readout: string }): void;
  onToolChange?(tool: Tool): void;
}

interface SnapGuideline {
  a: Vec2;
  b: Vec2;
  color: string;
}

interface SnapResult {
  alignedStart?: Vec2;
  p: Vec2;
  hint: string;
  symbol: string;
  guidelines: SnapGuideline[];
  inferred: InferredConstraintSpec[];
}

type DimTarget =
  | { kind: "origin"; pt: Vec2 }
  | { kind: "point"; entity: string; point: number; pt: Vec2 }
  | { kind: "entity"; entity: string };

const arcDimensionKinds = ["radius", "diameter", "arcLength"] as const;
type ArcDimensionKind = typeof arcDimensionKinds[number];

interface DimSpec {
  kind: "distance" | "angle" | ArcDimensionKind;
  refs: string[];
  a: { entity: string; point: number };
  b: { entity: string; point: number };
  dir: string;
  value: number;
  label: string;
  witnessA?: Vec2;
  witnessB?: Vec2;
  lineA?: Vec2;
  lineB?: Vec2;
}

interface DragState {
  mode: "point" | "circleRadius" | "entity";
  entity: string;
  point: number;
  startSketch: Vec2;
  lastSentSketch: Vec2;
  circleCenter?: Vec2;
  origPts?: Vec2[];
  moved: boolean;
}

export class SketchController {
  tool: Tool = "select";
  selection: string[] = [];
  selectedPoints: { entity: string; point: number }[] = [];
  selectedDimId: string | null = null;
  selectedRelId: string | null = null;
  hoverEntity: string | null = null;
  hoverPoint: { entity: string; point: number } | null = null;
  private revealedCenter: string | null = null;
  private centerTimer: ReturnType<typeof setTimeout> | undefined;

  construction = false;
  sides = 6;
  inscribed = true;
  slotWidth = 10;
  offsetDistance = 5;
  offsetBothSides = false;
  filletRadius = 5;
  chamferDistance = 3;
  chamferSecond = 3;
  chamferEqual = true;
  conicRho = 0.5; // port-sketch3d

  private vp: Viewport;
  private host: SketchHost;
  private currentSketch: SketchViewEx | null = null;
  private pending: Vec2[] = [];
  private cursor: Vec2 | null = null;
  private cursorScreen: { x: number; y: number } = { x: 0, y: 0 };
  private lastSnap: SnapResult | null = null;

  private preview: THREE.Group;
  private annotations: THREE.Group;
  private resolution = new THREE.Vector2(1440, 900);

  // Click-drag vs click-click & line->tangent arc state
  private pressState: { screenX: number; screenY: number; p: Vec2; dragged: boolean } | null = null;
  private startInferred: InferredConstraintSpec[] = [];
  private pendingSnaps: InferredConstraintSpec[][] = [];
  private lastSegmentDir: Vec2 | null = null;
  private chainStart: Vec2 | null = null;
  private tangentArcMode = false;
  private backtrackArmed = false;

  // Coalesced drag state (zero lost drag updates on mouse-up!)
  private dragging: DragState | null = null;
  private dragLatest: Vec2 | null = null;
  private dragInFlight = false;
  private dragWaitingFlush: (() => void) | null = null;

  // Smart dimension state
  private dimPending: DimTarget | null = null;
  private dimSecond: DimTarget | null = null;
  private dimDirLock: "auto" | "aligned" | "horizontal" | "vertical" = "auto";
  private arcDimensionKind: ArcDimensionKind = "radius";

  // Power Trim trail & multi-tool state
  private trimActive = false;
  private trimTrail: Vec2[] = [];
  private filletFirstEntity: string | null = null;
  private cornerPreview: SketchCornerPreview | null = null;
  private cornerKey = "";
  private cornerError = "";
  private cornerBusy = false;
  private cornerTicket = 0;
  private docId = "";
  private revision = 0;
  private mirrorSourceIds: string[] = [];

  private snapHint = "";
  private snapSymbol = "";
  private lastClickAt = 0;
  private lastClick: Vec2 | null = null;

  constructor(vp: Viewport, host: SketchHost) {
    this.vp = vp;
    this.host = host;
    this.preview = new THREE.Group();
    this.annotations = new THREE.Group();
    vp.scene.add(this.annotations, this.preview);
    vp.onSnapshot((snap) => {
      if (snap.docId !== this.docId && this.currentSketch) this.setSketch(null);
      if (snap.docId !== this.docId || snap.revision !== this.revision) {
        this.resetCorner();
        this.docId = snap.docId;
        this.revision = snap.revision;
      }
      this.setSketch(snap.sketch ?? null);
    });
  }

  applyBoxSelection(items: SelectionItem[], _crossing: boolean, additive: boolean) {
    const ids = items.filter((i) => i.kind === "sketchEntity" && i.entityId).map((i) => i.entityId!);
    if (additive) {
      const merged = new Set([...this.selection, ...ids]);
      this.selection = [...merged];
    } else {
      this.selection = ids;
    }
    this.selectedPoints = [];
    this.syncViewportSelection();
  }

  setTool(tool: Tool) {
    this.tool = tool;
    this.pending = [];
    this.pendingSnaps = [];
    this.startInferred = [];
    this.pressState = null;
    this.lastSegmentDir = null;
    this.chainStart = null;
    this.tangentArcMode = tool === "tangentArc";
    this.backtrackArmed = false;
    this.dimPending = null;
    this.dimSecond = null;
    this.dimDirLock = "auto";
    this.trimActive = false;
    this.trimTrail = [];
    this.resetCorner();
    this.mirrorSourceIds = tool === "mirror" ? [...this.selection] : [];
    this.hoverEntity = null;
    this.hoverPoint = null;
    this.vp.setHighlightSketchEntities(this.selection, null);
    this.host.onHoverChange?.(null, null);
    this.clearCursorSnap();
    this.renderPreview(this.currentSketch);
    this.host.onToolChange?.(tool);
  }

  setConstruction(v: boolean) {
    this.construction = v;
  }

  toggleTangentArc() {
    if (this.tool === "line" && this.pending.length === 1 && this.lastSegmentDir) {
      this.tangentArcMode = !this.tangentArcMode;
      this.renderPreview(this.currentSketch);
    }
  }

  /** Step-down Esc behavior: clear pending/dim -> revert tool to select -> clear selection. Never exits sketch. */
  handleEscape(): boolean {
    if (this.pending.length > 0 || this.dimPending || this.trimActive || this.filletFirstEntity) {
      this.clearPending();
      return true;
    }
    if (this.tool !== "select") {
      this.setTool("select");
      return true;
    }
    if (this.selection.length > 0 || this.selectedPoints.length > 0 || this.selectedDimId || this.selectedRelId) {
      this.selection = [];
      this.selectedPoints = [];
      this.selectedDimId = null;
      this.selectedRelId = null;
      this.syncViewportSelection();
      return true;
    }
    return false;
  }

  clearPending() {
    this.pending = [];
    this.pendingSnaps = [];
    this.startInferred = [];
    this.pressState = null;
    this.lastSegmentDir = null;
    this.chainStart = null;
    this.tangentArcMode = this.tool === "tangentArc";
    this.backtrackArmed = false;
    this.dimPending = null;
    this.dimSecond = null;
    this.dimDirLock = "auto";
    this.trimActive = false;
    this.trimTrail = [];
    this.resetCorner();
    this.clearCursorSnap();
    this.renderPreview(this.currentSketch);
  }

  setSketch(sk: SketchViewEx | null) {
    const changedId = this.currentSketch?.id !== sk?.id;
    this.currentSketch = sk;
    if (!sk || changedId) {
      this.clearPending();
      this.selection = [];
      this.selectedPoints = [];
      this.selectedDimId = null;
      this.selectedRelId = null;
      this.cursor = null;
      this.hoverEntity = null;
      this.hoverPoint = null;
      this.revealCircleCenter(null);
      this.dragging = null;
      this.dragLatest = null;
    }
    if (!sk) {
      this.vp.setHighlightSketchEntities([], null);
      this.host.onHoverChange?.(null, null);
    }
    this.syncAnnotations(sk);
    this.renderPreview(sk);
  }

  setSelection(entityIds: string[], points: { entity: string; point: number }[] = []) {
    this.selection = [...entityIds];
    this.selectedPoints = [...points];
    this.syncViewportSelection();
  }

  /** Updates both 3D dimension witness lines + clickable relation glyphs. */
  syncAnnotations(sk: SketchViewEx | null) {
    for (const c of [...this.annotations.children]) {
      const o = c as THREE.LineSegments | LineSegments2;
      o.geometry?.dispose();
      const m = o.material;
      if (Array.isArray(m)) m.forEach((x) => x.dispose());
      else m?.dispose();
    }
    this.annotations.clear();

    if (!sk) {
      this.vp.setRelationGlyphs([]);
      return;
    }

    // Build 3D dimension extension lines, dimension line & arrowheads
    const segs: number[] = [];
    const selSegs: number[] = [];
    const conflictSegs: number[] = [];

    for (const c of constraintsOf(sk)) {
      if (!isSketchDimensionKind(c.kind)) continue;
      const geom = computeConstraintDimGeometry(sk, c);
      if (!geom) continue;
      const target =
        sk.conflictingIds?.includes(c.id) ? conflictSegs : this.selectedDimId === c.id ? selSegs : segs;
      for (const s of geom) {
        const w0 = this.vp.toWorld(sk, s.a);
        const w1 = this.vp.toWorld(sk, s.b);
        target.push(w0.x, w0.y, w0.z, w1.x, w1.y, w1.z);
      }
    }

    const pushLines = (arr: number[], color: string, width: number) => {
      if (arr.length < 6) return;
      const g = new LineSegmentsGeometry();
      g.setPositions(arr);
      const m = new LineMaterial({
        color, linewidth: width, transparent: true, opacity: 0.9, depthTest: false, resolution: this.resolution,
      });
      const l = new LineSegments2(g, m);
      l.renderOrder = 9;
      l.frustumCulled = false;
      this.annotations.add(l);
    };
    pushLines(segs, "#2664a8", 1.25);
    pushLines(selSegs, "#00a8e8", 2.0);
    pushLines(conflictSegs, "#d93025", 1.8);

    // The two point-on-line equations support one virtual sharp. Its
    // construction marker already identifies it without duplicate badges.
    const sharpIds = new Set(sk.corners?.map((c) => c.vertex));
    const glyphs: RelationGlyphSpec[] = [];
    const pointOffsets = new Map<string, number>();
    for (const c of constraintsOf(sk)) {
      if (isSketchDimensionKind(c.kind) || c.kind === "coincident") continue;
      if (c.kind === "pointOnLine" && sharpIds.has(c.a.entity)) continue;
      const meta = relationBadgeMeta(c);
      if (!meta) continue;
      const pos2 = relationAnchor(sk, c);
      if (!pos2) continue;
      const key = `${Math.round(pos2.x)},${Math.round(pos2.y)}`;
      const slot = pointOffsets.get(key) ?? 0;
      pointOffsets.set(key, slot + 1);
      const pxStep = this.worldPerPixel(sk) * 16;
      const offsetPos = { x: pos2.x + slot * pxStep, y: pos2.y + pxStep * 0.85 };
      glyphs.push({
        id: c.id,
        symbol: meta.symbol,
        title: meta.title,
        pos: this.vp.toWorld(sk, offsetPos),
        conflicting: sk.conflictingIds?.includes(c.id),
        selected: this.selectedRelId === c.id,
      });
    }
    this.vp.setRelationGlyphs(glyphs);
    this.vp.invalidate();
  }

  /** Computes dimension overlay specs for DOM `.lbl.dim` rendering. */
  buildDimensionLabels(sk: SketchViewEx | null): LabelSpec[] {
    if (!sk) return [];
    const out: LabelSpec[] = [];
    for (const c of constraintsOf(sk)) {
      if (!isSketchDimensionKind(c.kind)) continue;
      const anchor = dimensionAnchor(sk, c);
      if (!anchor) continue;
      const pos2 = c.pos && (c.pos.x !== 0 || c.pos.y !== 0) ? c.pos : anchor;
      out.push({
        text: dimensionText(c),
        pos: this.vp.toWorld(sk, pos2),
        cls: "dim",
        id: c.id,
        selected: this.selectedDimId === c.id,
        conflicting: sk.conflictingIds?.includes(c.id),
        driven: c.driving === false,
        editable: c.driving !== false,
        draggable: true,
      });
    }
    return out;
  }

  private worldPerPixel(sk: SketchView): number {
    const o = this.vp.toWorld(sk, { x: 0, y: 0 });
    const x1 = this.vp.toWorld(sk, { x: 10, y: 0 });
    const p0 = this.vp.project(o);
    const p1 = this.vp.project(x1);
    const px = Math.hypot(p1.x - p0.x, p1.y - p0.y);
    return px > 0.01 ? 10 / px : Math.max(0.1, this.vp.distance / 700);
  }

  /** Zoom-adaptive SolidWorks inference & snapping engine. */
  private snap(sk: SketchView, p: Vec2, excludeEntity?: string): SnapResult {
    const wpp = this.worldPerPixel(sk);
    const allEntities = entitiesOf(sk);
    const entities = excludeEntity ? allEntities.filter((e) => e.id !== excludeEntity) : allEntities;
    const ptTol = wpp * 11;
    const edgeTol = wpp * 8;
    const alignTol = wpp * 7;
    const anchor = this.pending.length > 0 ? this.pending[this.pending.length - 1]! : null;
    const guidelines: SnapGuideline[] = [];
    const inferred: InferredConstraintSpec[] = [];

    if (this.tool === "spline" && this.pending.length >= 3 && dist2(this.pending[0]!, p) < (wpp * 7) ** 2) {
      return { p: this.pending[0]!, hint: "闭合样条", symbol: "◎", guidelines, inferred };
    }

    // 2. Existing endpoints, points, circle centers, midpoints, quadrants
    let bestPt: { p: Vec2; hint: string; symbol: string; d: number; rel: InferredConstraintSpec } | null = null;
    const checkCandidate = (cand: Vec2, hint: string, symbol: string, rel: InferredConstraintSpec, priorityBias = 0) => {
      const d = Math.hypot(cand.x - p.x, cand.y - p.y) + priorityBias;
      if (d < ptTol && (!bestPt || d < bestPt.d)) {
        bestPt = { p: cand, hint, symbol, d, rel };
      }
    };

    for (const e of entities) {
      for (let i = 0; i < e.pts.length; i++) {
        const pt = e.pts[i]!;
        const isCenter = (e.kind === "circle" || e.kind === "arc") && i === 0;
        if (isCenter && !this.circleCenterVisible(e.id)) continue;
        checkCandidate(
          pt,
          isCenter ? "圆心" : e.kind === "point" ? "点" : "端点",
          isCenter ? "◎" : "●",
          { kind: "coincident", targetEntity: e.id, targetPoint: i },
        );
      }
      if ((e.kind === "line" || e.kind === "centerline") && e.pts.length >= 2) {
        const m = { x: (e.pts[0]!.x + e.pts[1]!.x) / 2, y: (e.pts[0]!.y + e.pts[1]!.y) / 2 };
        checkCandidate(m, "中点", "┼", { kind: "midpoint", targetEntity: e.id }, wpp * 1.0);
      }
      if (e.kind === "circle" && e.pts[0] && (e.radius ?? 0) > 0) {
        const c = e.pts[0], r = e.radius!;
        const quads: Vec2[] = [
          { x: c.x + r, y: c.y }, { x: c.x - r, y: c.y },
          { x: c.x, y: c.y + r }, { x: c.x, y: c.y - r },
        ];
        for (const q of quads) {
          checkCandidate(q, "象限点", "◆", { kind: "pointOnCircle", targetEntity: e.id }, wpp * 1.5);
        }
      }
    }

    const isLineLike = this.tool === "line" || this.tool === "centerline" || this.tool === "midpointLine";
    const lineStart = isLineLike && !this.tangentArcMode ? anchor : null;
    const withDirection = (contact: SnapResult): SnapResult => {
      if (!lineStart || dist2(lineStart, contact.p) < 1e-4) return contact;
      const dx = Math.abs(lineStart.x - contact.p.x), dy = Math.abs(lineStart.y - contact.p.y);
      const horizontal = dy < dx;
      let alignedStart = lineStart;
      if (Math.min(dx,dy) >= 1e-7) {
        // Only a free first click can follow a nearby point. Never move a
        // snapped start, a preceding segment or the target to force alignment.
        if (this.lastSegmentDir || this.startInferred.length || this.tool === "midpointLine" ||
            Math.min(dx,dy) >= Math.min(alignTol, Math.hypot(dx,dy)*Math.sin(3.5*Math.PI/180)) ||
            !contact.inferred.some(r => r.kind === "coincident" || r.kind === "midpoint" || r.kind === "fixed")) return contact;
        alignedStart = horizontal ? {x:lineStart.x,y:contact.p.y} : {x:contact.p.x,y:lineStart.y};
      }
      return {
        alignedStart, p: contact.p,
        hint: (horizontal ? "水平 · " : "竖直 · ") + contact.hint,
        symbol: (horizontal ? "H" : "V") + contact.symbol,
        guidelines: [{a: alignedStart, b: contact.p, color: "#d4a615"}],
        inferred: [...contact.inferred, {kind: horizontal ? "horizontal" : "vertical"}],
      };
    };
    const found = bestPt as { p: Vec2; hint: string; symbol: string; d: number; rel: InferredConstraintSpec } | null;
    const originDistance = Math.hypot(p.x, p.y);
    if (originDistance < ptTol && !(found && found.d <= originDistance + wpp &&
        entities.some((e) => e.projection && e.id === found.rel.targetEntity))) {
      return withDirection({ p: { x: 0, y: 0 }, hint: "原点", symbol: "◎", guidelines, inferred: [{ kind: "fixed" }] });
    }
    if (found) {
      return withDirection({ p: found.p, hint: found.hint, symbol: found.symbol, guidelines, inferred: [found.rel] });
    }

    const projected = entities.filter((e) => e.projection);
    if (this.tool === "circle" && anchor) {
      const tangent = projectedTangent(projected, anchor, p, edgeTol);
      if (tangent) return tangent;
    }
    const projectedCurve = curveSnap(projected, p, edgeTol);
    if (projectedCurve && !lineStart) return projectedCurve;

    // 3. Entity-entity intersections (line-line)
    const lines = entities.filter((e) => (e.kind === "line" || e.kind === "centerline") && e.pts.length >= 2);
    for (let i = 0; i < lines.length; i++) {
      for (let j = i + 1; j < lines.length; j++) {
        const ix = segmentIntersection2D(lines[i]!.pts[0]!, lines[i]!.pts[1]!, lines[j]!.pts[0]!, lines[j]!.pts[1]!);
        if (ix && Math.hypot(ix.x - p.x, ix.y - p.y) < ptTol) {
          return withDirection({ p: ix, hint: "交点", symbol: "×", guidelines,
            inferred: [lines[i]!, lines[j]!].map(line => ({kind: "pointOnLine", targetEntity: line.id})) });
        }
      }
    }

    let snapped = { x: p.x, y: p.y };
    const hints: string[] = [];
    const symbols: string[] = [];

    // 4. H/V/Perpendicular/Parallel inference from active anchor
    if (lineStart && anchor) {
      const dx = snapped.x - anchor.x;
      const dy = snapped.y - anchor.y;
      const len = Math.hypot(dx, dy);
      const angTol = Math.sin((3.5 * Math.PI) / 180);

      if (len > wpp * 4) {
        if (Math.abs(dy) < alignTol || Math.abs(dy) / len < angTol) {
          snapped.y = anchor.y;
          hints.push("水平");
          symbols.push("H");
          inferred.push({ kind: "horizontal" });
          const span = Math.max(len * 1.4, wpp * 240);
          guidelines.push({ a: { x: anchor.x - span * 0.25, y: anchor.y }, b: { x: anchor.x + Math.sign(dx || 1) * span, y: anchor.y }, color: "#d4a615" });
        } else if (Math.abs(dx) < alignTol || Math.abs(dx) / len < angTol) {
          snapped.x = anchor.x;
          hints.push("竖直");
          symbols.push("V");
          inferred.push({ kind: "vertical" });
          const span = Math.max(len * 1.4, wpp * 240);
          guidelines.push({ a: { x: anchor.x, y: anchor.y - span * 0.25 }, b: { x: anchor.x, y: anchor.y + Math.sign(dy || 1) * span }, color: "#d4a615" });
          } else {
            // Parallel or Perpendicular to existing lines
            const dir = { x: dx / len, y: dy / len };
            let matched = false;
            for (const line of lines) {
              const ldx = line.pts[1]!.x - line.pts[0]!.x;
              const ldy = line.pts[1]!.y - line.pts[0]!.y;
              const ll = Math.hypot(ldx, ldy);
              if (ll < 1e-6) continue;
              const ux = ldx / ll, uy = ldy / ll;
              if (Math.abs(dir.x * uy - dir.y * ux) < angTol) {
                const proj = dx * ux + dy * uy;
                snapped = { x: anchor.x + ux * proj, y: anchor.y + uy * proj };
                hints.push("平行");
                symbols.push("∥");
                inferred.push({ kind: "parallel", targetEntity: line.id });
                guidelines.push({ a: anchor, b: snapped, color: "#d4a615" });
                matched = true;
                break;
              }
              if (Math.abs(dir.x * ux + dir.y * uy) < angTol) {
                const px = -uy, py = ux;
                const proj = dx * px + dy * py;
                snapped = { x: anchor.x + px * proj, y: anchor.y + py * proj };
                hints.push("垂直");
                symbols.push("⊥");
                inferred.push({ kind: "perpendicular", targetEntity: line.id });
                guidelines.push({ a: anchor, b: snapped, color: "#d4a615" });
                matched = true;
                break;
              }
            }
            if (!matched && this.lastSegmentDir) {
              const perp = { x: -this.lastSegmentDir.y, y: this.lastSegmentDir.x };
              if (Math.abs(dir.x * this.lastSegmentDir.x + dir.y * this.lastSegmentDir.y) < angTol) {
                const proj = dx * perp.x + dy * perp.y;
                snapped = { x: anchor.x + perp.x * proj, y: anchor.y + perp.y * proj };
                hints.push("垂直");
                symbols.push("⊥");
                inferred.push({ kind: "perpendicular" });
                guidelines.push({ a: anchor, b: snapped, color: "#d4a615" });
              }
            }
          }
      }
    }

    // A direction and a contact must use the same witness. Projecting the
    // cursor independently on a sloped edge would break horizontal/vertical.
    if (lineStart) {
      const direction = inferred[0]?.kind;
      if (direction === "horizontal" || direction === "vertical") {
        const targets = projectedCurve ? projected : entities;
        const joint = axisContact(targets, lineStart, p, direction === "horizontal", edgeTol);
        if (joint) return withDirection(joint);
      }
      const contact = projectedCurve ?? curveSnap(entities, p, edgeTol);
      if (contact) return withDirection(contact);
    }

    // 5. Alignment guidelines from origin & nearby endpoints (only for drawing tools)
    const isDrawingTool = !["select", "dimension", "trim", "extend", "offset", "convert", "mirror", "fillet", "chamfer"].includes(this.tool);
    if (hints.length === 0 && isDrawingTool) {
      const trackPts: Vec2[] = [{ x: 0, y: 0 }];
      for (const e of entities) {
        for (const pt of e.pts) trackPts.push(pt);
      }
      let bestX: { ref: Vec2; d: number } | null = null;
      let bestY: { ref: Vec2; d: number } | null = null;
      for (const tp of trackPts) {
        if (anchor && Math.hypot(tp.x - anchor.x, tp.y - anchor.y) < 1e-4) continue;
        const dx = Math.abs(snapped.x - tp.x);
        const dy = Math.abs(snapped.y - tp.y);
        if (dx < alignTol && (!bestX || dx < bestX.d)) bestX = { ref: tp, d: dx };
        if (dy < alignTol && (!bestY || dy < bestY.d)) bestY = { ref: tp, d: dy };
      }
      if (bestX) {
        snapped.x = bestX.ref.x;
        guidelines.push({ a: bestX.ref, b: snapped, color: "#4f8dd4" });
        if (!hints.includes("对齐")) { hints.push("竖直对齐"); symbols.push("┆"); }
      }
      if (bestY) {
        snapped.y = bestY.ref.y;
        guidelines.push({ a: bestY.ref, b: snapped, color: "#4f8dd4" });
        if (!hints.includes("水平对齐")) { hints.push("水平对齐"); symbols.push("┄"); }
      }
    }

    if (hints.length === 0 && !lineStart) {
      const curve = curveSnap(entities, snapped, edgeTol);
      if (curve) return curve;
    }

    // 7. Adaptive zoom grid (subtle snap only when very close to major/minor step)
    if (hints.length === 0) {
      const step = adaptiveGridStep(wpp);
      const gx = Math.round(snapped.x / step) * step;
      const gy = Math.round(snapped.y / step) * step;
      if (Math.hypot(gx - snapped.x, gy - snapped.y) < wpp * 3.5) {
        snapped = { x: round3(gx), y: round3(gy) };
      } else {
        snapped = { x: round2(snapped.x), y: round2(snapped.y) };
      }
    } else {
      snapped = { x: round3(snapped.x), y: round3(snapped.y) };
    }

    return {
      p: snapped,
      hint: hints.join(" "),
      symbol: symbols.join(""),
      guidelines,
      inferred,
    };
  }

  private resetCorner(clearFirst = true) {
    const active = this.filletFirstEntity || this.cornerKey || this.cornerPreview || this.cornerError;
    if (clearFirst) this.filletFirstEntity = null;
    this.cornerTicket++;
    this.cornerKey = "";
    this.cornerPreview = null;
    this.cornerError = "";
    if (active) {
      this.vp.setHighlightSketchEntities(this.selection, null);
      this.vp.setCursorBadge(null);
    }
  }

  get cornerFirst() { return this.filletFirstEntity; }

  refreshCornerOptions() {
    if ((this.tool === "fillet" || this.tool === "chamfer") && this.currentSketch) {
      this.resetCorner(false);
      this.renderPreview(this.currentSketch);
    }
  }

  private cornerPick(sk: SketchViewEx, click: boolean) {
    if (this.cornerBusy) return;
    const pick = pickSketchCorner(entitiesOf(sk), new Set(sk.corners?.map((c) => c.blend)),
      this.cursorScreen, (p) => this.vp.project(this.vp.toWorld(sk, p)), this.filletFirstEntity);
    const badge = (hint: string, symbol = "") => this.vp.setCursorBadge(hint ? {
      symbol, hint, x: this.cursorScreen.x, y: this.cursorScreen.y,
    } : null);
    if (pick.kind !== "pair") {
      if (this.cornerKey) this.resetCorner(false);
      if (pick.kind === "line" && click) {
        this.filletFirstEntity = pick.id === this.filletFirstEntity ? null : pick.id;
      }
      this.vp.setHighlightSketchEntities(this.selection, pick.kind === "line" ? pick.id : null);
      if (pick.kind === "blocked") {
        badge(pick.reason, "!");
        if (click) this.host.reportError(pick.reason);
      } else if (this.filletFirstEntity) {
        badge("选择第二条直线", "2");
      } else {
        badge(pick.kind === "line" ? "选择第一条直线" : "");
      }
      this.renderPreview(sk);
      return;
    }
    const round = this.tool === "fillet";
    const input: SketchCornerInput = {
      docId: this.docId, revision: this.revision, kind: this.tool, idA: pick.a, idB: pick.b,
      ...(round ? { radius: this.filletRadius } : { d1: this.chamferDistance, d2: this.chamferEqual ? this.chamferDistance : this.chamferSecond }),
    };
    if (click) {
      this.cornerBusy = true;
      this.resetCorner();
      this.renderPreview(sk);
      void this.host.applyCorner(input)
        .catch((err) => this.host.reportError(err))
        .finally(() => { this.cornerBusy = false; });
      return;
    }
    const hint = () => badge(this.cornerError || (round ? "创建圆角" : "创建倒角"), this.cornerError ? "!" : "✓");
    const key = JSON.stringify(input);
    if (key === this.cornerKey) {
      if (this.cornerError || this.cornerPreview) hint();
      return;
    }
    this.resetCorner(false);
    this.cornerKey = key;
    const ticket = ++this.cornerTicket;
    this.vp.setHighlightSketchEntities(this.selection, this.filletFirstEntity ? pick.b : null);
    this.renderPreview(sk);
    void this.host.previewCorner(input).then((preview) => {
      if (ticket !== this.cornerTicket) return;
      this.cornerPreview = preview;
      hint();
      this.renderPreview(this.currentSketch);
    }).catch((err) => {
      if (ticket !== this.cornerTicket) return;
      this.cornerError = err instanceof Error ? err.message : String(err);
      hint();
    });
  }

  private clearCursorSnap() {
    this.lastSnap = null;
    this.snapHint = "";
    this.snapSymbol = "";
    this.vp.setCursorBadge(null);
    this.host.onCursorInfo?.({ hint: "", symbol: "", pos: null, readout: "" });
  }

  setCursor(p: Vec2 | null, sk: SketchView | null) {
    this.cursor = p;
    if (p && sk) {
      const s = this.snap(sk, p);
      this.lastSnap = s;
      this.cursor = s.p;
      this.snapHint = s.hint;
      this.snapSymbol = s.symbol;
      this.host.onCursorInfo?.({
        hint: s.hint,
        symbol: s.symbol,
        pos: s.p,
        readout: `${s.p.x.toFixed(2)}, ${s.p.y.toFixed(2)} mm`,
      });
      this.updateCursorBadge(sk);
    } else {
      this.clearCursorSnap();
    }
    this.renderPreview(sk);
  }

  private updateCursorBadge(sk: SketchView) {
    const isDrawingTool = !["select", "dimension", "trim", "extend", "offset", "convert", "mirror", "fillet", "chamfer"].includes(this.tool);
    if (!this.cursor || this.dragging || (!isDrawingTool && !this.dimPending)) {
      this.vp.setCursorBadge(null);
      return;
    }
    let readout = "";
    if (this.pending.length > 0) {
      const a = this.lastSnap?.alignedStart ?? this.pending[this.pending.length - 1]!;
      const dist = Math.hypot(this.cursor.x - a.x, this.cursor.y - a.y);
      if (this.tool === "circle" || this.tool === "perimeterCircle") {
        readout = `R${dist.toFixed(2)}`;
      } else if (this.tool === "rect" || this.tool === "centerRect") {
        const w = Math.abs(this.cursor.x - a.x) * (this.tool === "centerRect" ? 2 : 1);
        const h = Math.abs(this.cursor.y - a.y) * (this.tool === "centerRect" ? 2 : 1);
        readout = `${w.toFixed(1)} × ${h.toFixed(1)}`;
      } else if (dist > 0.05) {
        const ang = ((Math.atan2(this.cursor.y - a.y, this.cursor.x - a.x) * 180) / Math.PI + 360) % 360;
        readout = `L=${dist.toFixed(2)}  ${ang.toFixed(1)}°`;
      }
    } else if (this.dimPending) {
      const spec = this.computeSmartDimSpec(sk, this.dimPending, this.dimSecond, this.cursor);
      if (spec) readout = spec.label;
    }
    const sym = this.dimPending ? "" : this.snapSymbol;
    const hint = this.dimPending ? (this.pendingArc(sk) ? "右键切换半径、直径、弧长" : "") : this.snapHint;
    if (!sym && !hint && !readout) {
      this.vp.setCursorBadge(null);
      return;
    }
    this.vp.setCursorBadge({
      symbol: sym,
      hint,
      x: this.cursorScreen.x,
      y: this.cursorScreen.y,
      readout,
    });
  }

  onDown(ev: { sketch: Vec2 | null; shift: boolean; ctrl: boolean; button?: number; x: number; y: number }, sk: SketchViewEx | null) {
    this.currentSketch = sk;
    this.cursorScreen = { x: ev.x, y: ev.y };
    if (!sk || !ev.sketch) return;

    if (ev.button === 2 && this.cycleDimensionMode(sk)) return;

    if (this.tool === "fillet" || this.tool === "chamfer") {
      if (ev.button === 2) this.clearPending();
      else if (!ev.button) this.cornerPick(sk, true);
      return;
    }

    if (this.tool === "select") {
      this.clearCursorSnap();
      // 1) Pick point (endpoints, arc centers, circle centers, spline points, sketch points)
      const nearPt = this.pickPoint(sk, ev.x, ev.y);
      if (nearPt) {
        this.selectedPoints = ev.shift || ev.ctrl ? togglePoint(this.selectedPoints, nearPt) : [nearPt];
        if (!ev.shift && !ev.ctrl) this.selection = [];
        this.syncViewportSelection();
        this.dragging = {
          mode: "point",
          entity: nearPt.entity,
          point: nearPt.point,
          startSketch: ev.sketch,
          lastSentSketch: ev.sketch,
          moved: false,
        };
        void this.host.beginDrag?.();
        return;
      }

      // 2) Pick circle circumference for smooth radius drag, or pick any entity
      const circleHit = this.pickCircleCircumference(sk, ev.x, ev.y);
      if (circleHit && !ev.shift && !ev.ctrl) {
        this.selection = [circleHit.id];
        this.selectedPoints = [];
        this.syncViewportSelection();
        this.dragging = {
          mode: "circleRadius",
          entity: circleHit.id,
          point: 0,
          startSketch: ev.sketch,
          lastSentSketch: ev.sketch,
          circleCenter: circleHit.center,
          moved: false,
        };
        void this.host.beginDrag?.();
        return;
      }

      const entId = this.pickEntity(sk, ev.x, ev.y);
      if (entId) {
        if (ev.shift || ev.ctrl) {
          this.selection = this.selection.includes(entId) ? this.selection.filter((id) => id !== entId) : [...this.selection, entId];
        } else {
          this.selection = [entId];
          this.selectedPoints = [];
          const e = entitiesOf(sk).find((x) => x.id === entId);
          if (e) {
            this.dragging = {
              mode: "entity",
              entity: entId,
              point: 0,
              startSketch: ev.sketch,
              lastSentSketch: ev.sketch,
              origPts: e.pts.map((pt) => ({ ...pt })),
              moved: false,
            };
            void this.host.beginDrag?.();
          }
        }
        this.syncViewportSelection();
        return;
      }

      // 3) Empty canvas in Select mode -> start L->R Blue / R->L Green box selection marquee!
      if (!ev.shift && !ev.ctrl) {
        this.selection = [];
        this.selectedPoints = [];
        this.selectedDimId = null;
        this.selectedRelId = null;
        this.syncViewportSelection();
      }
      this.vp.beginBoxSelection(ev.x, ev.y, ev.shift || ev.ctrl);
      return;
    }

    if (this.tool === "trim") {
      this.trimActive = true;
      this.trimTrail = [ev.sketch];
      this.renderPreview(sk);
      return;
    }

    if (this.tool === "dimension") {
      void this.onDimensionClick(sk, ev.x, ev.y, ev.sketch).catch((err) => this.host.reportError(err));
      return;
    }

    const snapped = this.snap(sk, ev.sketch);
    this.lastSnap = snapped;
    this.pressState = { screenX: ev.x, screenY: ev.y, p: snapped.p, dragged: false };
    this.click(sk, snapped, ev.shift);
  }

  onMove(ev: { sketch: Vec2 | null; x: number; y: number }, sk: SketchViewEx | null) {
    this.currentSketch = sk;
    this.cursorScreen = { x: ev.x, y: ev.y };
    if (!sk) {
      this.clearCursorSnap();
      return;
    }

    if (this.trimActive && ev.sketch) {
      const last = this.trimTrail[this.trimTrail.length - 1];
      if (!last || Math.hypot(ev.sketch.x - last.x, ev.sketch.y - last.y) > this.worldPerPixel(sk) * 3) {
        this.trimTrail.push(ev.sketch);
      }
      this.cursor = ev.sketch;
      this.renderPreview(sk);
      return;
    }

    if (this.dragging && ev.sketch) {
      const drag = this.dragging;
      const snapped = this.snap(sk, ev.sketch, drag.mode === "point" ? drag.entity : undefined);
      if (!this.dragging.moved && Math.hypot(ev.sketch.x - this.dragging.startSketch.x, ev.sketch.y - this.dragging.startSketch.y) > this.worldPerPixel(sk) * 2) {
        this.dragging.moved = true;
      }
      if (this.dragging.moved) {
        if (drag.mode === "point") {
          this.cursor = snapped.p;
          this.snapHint = snapped.hint;
          this.vp.setCursorBadge(snapped.hint ? { x: ev.x, y: ev.y, hint: snapped.hint, symbol: snapped.symbol, readout: "" } : null);
          this.renderPreview(sk);
        }
        this.dragLatest = snapped.p;
        this.pumpDrag();
      }
      return;
    }

    // Track click-drag drawing threshold
    if (this.pressState && this.pending.length === 1) {
      if (Math.hypot(ev.x - this.pressState.screenX, ev.y - this.pressState.screenY) >= 6) {
        this.pressState.dragged = true;
      }
    }

    // Line -> Tangent Arc sweep-back detection
    if (this.tool === "line" && this.pending.length === 1 && this.lastSegmentDir && ev.sketch) {
      const anchor = this.pending[0]!;
      const pAnchor = this.vp.project(this.vp.toWorld(sk, anchor));
      const screenDist = Math.hypot(ev.x - pAnchor.x, ev.y - pAnchor.y);
      if (screenDist < 9) {
        this.backtrackArmed = true;
      } else if (this.backtrackArmed && screenDist > 13) {
        this.backtrackArmed = false;
        this.tangentArcMode = !this.tangentArcMode;
      }
    }

    if (this.tool === "fillet" || this.tool === "chamfer") {
      if (ev.sketch) this.cornerPick(sk, false);
      else {
        this.resetCorner(false);
        this.renderPreview(sk);
      }
      return;
    }

    const hoveredEntity = this.pickEntity(sk, ev.x, ev.y);
    const hoveredCurve = entitiesOf(sk).find((e) => e.id === hoveredEntity);
    if (hoveredCurve?.kind === "arc" || hoveredCurve?.kind === "circle") this.revealCircleCenter(hoveredCurve.id);

    // Hover highlight in Select / Dimension / Offset / Mirror modes
    if (this.tool === "select" || this.tool === "dimension" || this.tool === "offset" || this.tool === "mirror" || this.tool === "extend") {
      const hp = this.pickPoint(sk, ev.x, ev.y);
      const he = hp ? null : hoveredEntity;
      if (he !== this.hoverEntity || hp?.entity !== this.hoverPoint?.entity || hp?.point !== this.hoverPoint?.point) {
        this.hoverEntity = he;
        this.hoverPoint = hp;
        this.vp.setHighlightSketchEntities(this.selection, he);
        this.host.onHoverChange?.(he, hp);
      }
    }

    this.setCursor(ev.sketch, sk);
  }

  async onUp(ev?: { sketch: Vec2 | null; x: number; y: number }) {
    if (this.trimActive) {
      this.trimActive = false;
      const trail = this.trimTrail;
      const sk = this.currentSketch;
      const end = ev?.sketch;
      this.trimTrail = [];
      this.renderPreview(sk);
      try {
        const last = trail.at(-1);
        if (sk && end && last && dist2(last, end) > (this.worldPerPixel(sk) * 3) ** 2) trail.push(end);
        if (trail.length >= 2) {
          await this.host.trimSketch?.(trail);
        } else if (sk && ev && end) {
          const hit = this.pickEntity(sk, ev.x, ev.y);
          if (hit) await this.host.trimEntity?.(hit, end);
        }
      } catch (error) {
        this.host.reportError(error);
      }
      return;
    }

    if (this.dragging) {
      const drag = this.dragging;
      const sk = this.currentSketch;
      const drop = drag.moved && drag.mode === "point" && ev?.sketch && sk
        ? this.snap(sk, ev.sketch, drag.entity) : null;
      const hint = drop?.inferred[0];
      const target = entitiesOf(sk).find((e) => e.id === hint?.targetEntity);
      const onLine = target && (target.kind === "line" || target.kind === "centerline");
      const onCurve = target && (hint?.kind === "pointOnCircle" || (target.kind === "arc" && (hint?.targetPoint ?? 0) > 0));
      this.dragging = null;
      this.clearCursorSnap();
      this.renderPreview(sk);
      if (drag.moved && this.dragInFlight) {
        await new Promise<void>((resolve) => {
          this.dragWaitingFlush = resolve;
        });
      }
      const end = drop?.p ?? this.dragLatest;
      this.dragLatest = null;
      try {
        if (drag.moved && end && dist2(end, drag.lastSentSketch) > 1e-20) await this.dispatchDrag(drag, end);
        if (sk && target && (onLine || onCurve)) {
          await this.host.addRelation?.({
            kind: onLine ? "pointOnLine" : "pointOnCircle", refs: [target.id],
            a: { entity: drag.entity, point: drag.point }, b: { entity: "", point: 0 },
            requireTouch: true, snapTolerance: this.worldPerPixel(sk) * 8,
          });
        }
      } catch (error) {
        this.host.reportError(error);
      } finally {
        await this.host.endDrag?.(drag.moved);
      }
      return;
    }

    // Click-drag drawing release commits shape without chaining
    const press = this.pressState;
    this.pressState = null;
    if (press?.dragged && this.currentSketch && this.pending.length >= 1) {
      const skPos = ev?.sketch ?? this.cursor;
      if (skPos) {
        const snapped = this.snap(this.currentSketch, skPos);
        const singleShotTools: Tool[] = [
          "line", "centerline", "midpointLine", "circle", "rect", "centerRect",
          "parallelogram", "polygon", "ellipse",
        ];
        if (singleShotTools.includes(this.tool)) {
          this.click(this.currentSketch, snapped, false);
          this.pending = [];
          this.pendingSnaps = [];
          this.startInferred = [];
          this.lastSegmentDir = null;
          this.chainStart = null;
          this.tangentArcMode = false;
          this.renderPreview(this.currentSketch);
        }
      }
    }
  }

  private async pumpDrag() {
    if (this.dragInFlight || !this.dragging || !this.dragLatest) return;
    this.dragInFlight = true;
    try {
      while (this.dragging && this.dragLatest) {
        const target = this.dragLatest;
        this.dragLatest = null;
        await this.dispatchDrag(this.dragging, target);
      }
    } finally {
      this.dragInFlight = false;
      const w = this.dragWaitingFlush;
      this.dragWaitingFlush = null;
      w?.();
    }
  }

  private async dispatchDrag(drag: DragState, target: Vec2) {
    if (drag.mode === "point") {
      await this.host.dragPoint(drag.entity, drag.point, target);
      drag.lastSentSketch = target;
    } else if (drag.mode === "circleRadius" && drag.circleCenter) {
      const r = Math.hypot(target.x - drag.circleCenter.x, target.y - drag.circleCenter.y);
      if (!(r > 0)) return;
      if (this.host.dragCircleRadius) {
        await this.host.dragCircleRadius(drag.entity, r);
      } else {
        await this.host.dragPoint(drag.entity, 0, drag.circleCenter);
      }
      drag.lastSentSketch = target;
    } else if (drag.mode === "entity") {
      const delta = { x: target.x - drag.lastSentSketch.x, y: target.y - drag.lastSentSketch.y };
      if (Math.hypot(delta.x, delta.y) < 1e-10) return;
      drag.lastSentSketch = target;
      if (this.host.dragEntity) {
        await this.host.dragEntity(drag.entity, delta);
      } else if (drag.origPts && drag.origPts[0]) {
        const totalDelta = { x: target.x - drag.startSketch.x, y: target.y - drag.startSketch.y };
        await this.host.dragPoint(drag.entity, 0, {
          x: drag.origPts[0].x + totalDelta.x,
          y: drag.origPts[0].y + totalDelta.y,
        });
      }
    }
  }

  // ---- Drawing State Machine ----

  private click(sk: SketchViewEx, snapped: SnapResult, _shift: boolean) {
    const p = snapped.p;
    const now = Date.now();
    const dbl = now - this.lastClickAt < 320 && this.lastClick !== null && dist2(this.lastClick, p) < Math.pow(this.worldPerPixel(sk) * 6, 2);
    this.lastClickAt = now;
    this.lastClick = p;

    switch (this.tool) {
      case "line":
      case "centerline":
      case "midpointLine": {
        if (this.pending.length === 0) {
          this.pending = [p];
          this.chainStart = p;
          this.startInferred = startContacts(snapped.inferred);
          this.lastSegmentDir = null;
          this.tangentArcMode = false;
          this.backtrackArmed = false;
        } else {
          const a = this.pending[this.pending.length - 1]!;
          if (dbl) {
            this.pending = [];
            this.startInferred = [];
            this.lastSegmentDir = null;
            this.chainStart = null;
            this.tangentArcMode = false;
            break;
          }
          if (this.tangentArcMode && this.lastSegmentDir) {
            const solved = solveTangentArc(a, this.lastSegmentDir, p);
            const rels: InferredConstraintSpec[] = [
              ...this.startInferred.map((r) => ({ ...r, selfPoint: 1 })),
              { kind: "tangent" },
              ...snapped.inferred.map((r) => ({ ...r, selfPoint: 2 })),
            ];
            if (solved) {
              if (this.host.addArcMode) {
                void this.commitWithPointAnchors(
                  sk,
                  [
                    { pos: a, inferred: this.startInferred },
                    { pos: p, inferred: snapped.inferred },
                  ],
                  () => this.host.addArcMode!("tangent", [solved.center, a, p], solved.ccw, this.construction),
                );
              } else {
                void this.commitEntity("arc", [solved.center, a, p], { construction: this.construction, ccw: solved.ccw, cw: !solved.ccw }, rels);
              }
              this.lastSegmentDir = tangentAtArcEnd(solved.center, p, solved.ccw);
              this.tangentArcMode = false;
              this.pending = [p];
              this.startInferred = startContacts(snapped.inferred);
              break;
            }
          }

          if (dist2(a, p) > 1e-4) {
            let p0 = snapped.alignedStart ?? a, p1 = p;
            if (snapped.alignedStart && this.chainStart === a) this.chainStart = p0;
            if (this.tool === "midpointLine") {
              p0 = { x: 2 * a.x - p.x, y: 2 * a.y - p.y };
              p1 = p;
            }
            const kind = this.tool === "centerline" ? "centerline" : "line";
            const isConst = this.construction || this.tool === "centerline";
            const rels = [
              ...(this.tool === "midpointLine" ? [] : this.startInferred),
              ...snapped.inferred.map((r) => ({ ...r, selfPoint: 1 })),
            ];
            void this.commitEntity(kind, [p0, p1], { construction: isConst }, rels);

            if (this.tool === "midpointLine") {
              this.pending = [];
              this.startInferred = [];
              this.chainStart = null;
              this.lastSegmentDir = null;
            } else {
              const len = Math.hypot(p1.x - p0.x, p1.y - p0.y);
              this.lastSegmentDir = len > 1e-6 ? { x: (p1.x - p0.x) / len, y: (p1.y - p0.y) / len } : null;
              const closedLoop = this.chainStart !== null && Math.hypot(p.x - this.chainStart.x, p.y - this.chainStart.y) < this.worldPerPixel(sk) * 5;
              if (closedLoop) {
                this.pending = [];
                this.startInferred = [];
                this.chainStart = null;
                this.lastSegmentDir = null;
              } else {
                this.pending = [p];
                this.startInferred = startContacts(snapped.inferred);
              }
            }
          }
        }
        break;
      }

      case "circle":
        if (this.pending.length === 0) {
          this.pending = [p];
          this.startInferred = snapped.inferred.map((r) => ({ ...r, selfPoint: 0 }));
        } else {
          const c = this.pending[0]!;
          const r = Math.hypot(p.x - c.x, p.y - c.y);
          if (r > 0.05) {
            const radiusSnap = snapped.inferred.find((hint) => entitiesOf(sk).some((e) => e.id === hint.targetEntity && e.projection));
            const rim = radiusSnap?.kind === "coincident" ? [{ ...radiusSnap, kind: "pointOnNewCircle" }]
              : radiusSnap?.kind === "tangent" ? [radiusSnap] : [];
            void this.commitEntity("circle", [c], { radius: r, construction: this.construction }, [...this.startInferred, ...rim]);
          }
          this.pending = [];
          this.startInferred = [];
        }
        break;

      case "perimeterCircle":
        this.pending.push(p);
        this.pendingSnaps.push(snapped.inferred);
        if (this.pending.length === 3) {
          const res = computeArcFrom3Pts(this.pending[0]!, this.pending[1]!, this.pending[2]!);
          if (res && res.radius > 0.05) {
            const rim = this.pendingSnaps.flat().filter((hint) => hint.kind === "coincident" &&
              entitiesOf(sk).some((e) => e.id === hint.targetEntity && e.projection))
              .map((hint) => ({ ...hint, kind: "pointOnNewCircle" }));
            void this.commitEntity("circle", [res.center], { radius: res.radius, construction: this.construction }, rim);
          }
          this.pending = [];
          this.pendingSnaps = [];
        }
        break;

      case "arc":
        this.pending.push(p);
        this.pendingSnaps.push(snapped.inferred);
        if (this.pending.length === 3) {
          const [c, s, e] = this.pending as [Vec2, Vec2, Vec2];
          const [sc, ss, se] = this.pendingSnaps;
          this.pending = [];
          this.pendingSnaps = [];
          if (this.host.addArcMode) {
            void this.commitWithPointAnchors(
              sk,
              [
                { pos: c, inferred: sc ?? [] },
                { pos: s, inferred: ss ?? [] },
                { pos: e, inferred: se ?? [] },
              ],
              () => this.host.addArcMode!("center", [c, s, e], true, this.construction),
            );
          } else {
            const rels: InferredConstraintSpec[] = [
              ...(sc ?? []).map((r) => ({ ...r, selfPoint: 0 })),
              ...(ss ?? []).map((r) => ({ ...r, selfPoint: 1 })),
              ...(se ?? []).map((r) => ({ ...r, selfPoint: 2 })),
            ];
            void this.commitEntity("arc", [c, s, e], { construction: this.construction, ccw: true, cw: false }, rels);
          }
        }
        break;

      case "threePtArc":
        this.pending.push(p);
        this.pendingSnaps.push(snapped.inferred);
        if (this.pending.length === 3) {
          const [p0, p1, mid] = this.pending as [Vec2, Vec2, Vec2];
          const [s0, s1] = this.pendingSnaps;
          this.pending = [];
          this.pendingSnaps = [];
          const res = computeArcFrom3Pts(p0, mid, p1);
          if (res) {
            if (this.host.addArcMode) {
              void this.commitWithPointAnchors(
                sk,
                [
                  { pos: p0, inferred: s0 ?? [] },
                  { pos: p1, inferred: s1 ?? [] },
                ],
                () => this.host.addArcMode!("threePt", [res.center, p0, p1], res.ccw, this.construction),
              );
            } else {
              const rels: InferredConstraintSpec[] = [
                ...(s0 ?? []).map((r) => ({ ...r, selfPoint: 1 })),
                ...(s1 ?? []).map((r) => ({ ...r, selfPoint: 2 })),
              ];
              void this.commitEntity("arc", [res.center, p0, p1], { construction: this.construction, ccw: res.ccw, cw: !res.ccw }, rels);
            }
          }
        }
        break;

      case "tangentArc":
        if (this.pending.length === 0) {
          this.pending = [p];
          this.pendingSnaps = [snapped.inferred];
        } else {
          const a = this.pending[0]!;
          const s0 = this.pendingSnaps[0] ?? [];
          const s1 = snapped.inferred;
          this.pending = [];
          this.pendingSnaps = [];
          const dir = this.findTangentAtPoint(sk, a) ?? { x: 1, y: 0 };
          const solved = solveTangentArc(a, dir, p);
          if (solved) {
            if (this.host.addArcMode) {
              void this.commitWithPointAnchors(
                sk,
                [
                  { pos: a, inferred: s0 },
                  { pos: p, inferred: s1 },
                ],
                () => this.host.addArcMode!("tangent", [solved.center, a, p], solved.ccw, this.construction),
              );
            } else {
              const rels: InferredConstraintSpec[] = [
                ...s0.map((r) => ({ ...r, selfPoint: 1 })),
                ...s1.map((r) => ({ ...r, selfPoint: 2 })),
              ];
              void this.commitEntity("arc", [solved.center, a, p], { construction: this.construction, ccw: solved.ccw, cw: !solved.ccw }, rels);
            }
          }
        }
        break;

      case "rect":
      case "centerRect":
        if (this.pending.length === 0) {
          this.pending = [p];
          this.pendingSnaps = [snapped.inferred];
        } else {
          const a = this.pending[0]!;
          const sa = this.pendingSnaps[0] ?? [];
          const sb = snapped.inferred;
          const isCenter = this.tool === "centerRect";
          this.pending = [];
          this.pendingSnaps = [];
          if (isCenter) {
            const p0 = { x: 2 * a.x - p.x, y: 2 * a.y - p.y };
            if (Math.abs(p0.x - p.x) > 0.05 && Math.abs(p0.y - p.y) > 0.05) {
              void this.commitWithPointAnchors(
                sk,
                [
                  { pos: a, inferred: sa, preferCenterMidpoint: true },
                  { pos: p, inferred: sb },
                ],
                () =>
                  this.host.addRectangleMode
                    ? this.host.addRectangleMode("center", [a, p], this.construction)
                    : this.host.addRectangle(p0, p),
              );
            }
          } else if (Math.abs(a.x - p.x) > 0.05 && Math.abs(a.y - p.y) > 0.05) {
            void this.commitWithPointAnchors(
              sk,
              [
                { pos: a, inferred: sa },
                { pos: p, inferred: sb },
              ],
              () =>
                this.host.addRectangleMode
                  ? this.host.addRectangleMode("corner", [a, p], this.construction)
                  : this.host.addRectangle(a, p),
            );
          }
        }
        break;

      case "threePtRect":
      case "threePtCenterRect":
      case "parallelogram":
        this.pending.push(p);
        this.pendingSnaps.push(snapped.inferred);
        if (this.pending.length === 3) {
          const [p0, p1, p2] = this.pending as [Vec2, Vec2, Vec2];
          const [s0, s1, s2] = this.pendingSnaps;
          const curTool = this.tool;
          this.pending = [];
          this.pendingSnaps = [];
          if (this.host.addRectangleMode) {
            const mode = curTool === "threePtRect" ? "threePt" : curTool === "threePtCenterRect" ? "threePtCenter" : "parallelogram";
            const targets =
              curTool === "threePtCenterRect"
                ? [{ pos: p2, inferred: s2 ?? [] }]
                : [
                    { pos: p0, inferred: s0 ?? [] },
                    { pos: p1, inferred: s1 ?? [] },
                    ...(curTool === "parallelogram" ? [{ pos: p2, inferred: s2 ?? [] }] : []),
                  ];
            void this.commitWithPointAnchors(sk, targets, () => this.host.addRectangleMode!(mode, [p0, p1, p2], this.construction));
          } else {
            const corners = computeThreePtRectCorners(p0, p1, p2, curTool === "threePtCenterRect", curTool === "parallelogram");
            for (let i = 0; i < 4; i++) {
              void this.commitEntity("line", [corners[i]!, corners[(i + 1) % 4]!], { construction: this.construction }, []);
            }
          }
        }
        break;

      case "slot":
      case "centerSlot":
        if (this.pending.length < 2) {
          this.pending.push(p);
          this.pendingSnaps.push(snapped.inferred);
        } else {
          const [p0, p1] = this.pending as [Vec2, Vec2];
          const [s0, s1] = this.pendingSnaps;
          const isCenterSlot = this.tool === "centerSlot";
          this.pending = [];
          this.pendingSnaps = [];
          const a = isCenterSlot ? { x: 2 * p0.x - p1.x, y: 2 * p0.y - p1.y } : p0;
          const b = p1;
          const width = Math.max(0.5, 2 * segDist(p, a, b));
          this.slotWidth = round2(width);
          const targets = isCenterSlot
            ? [
                { pos: p0, inferred: s0 ?? [], preferCenterMidpoint: true },
                { pos: p1, inferred: s1 ?? [] },
              ]
            : [
                { pos: p0, inferred: s0 ?? [] },
                { pos: p1, inferred: s1 ?? [] },
              ];
          void this.commitWithPointAnchors(sk, targets, () =>
            this.host.addSlotMode
              ? this.host.addSlotMode(isCenterSlot ? "center" : "straight", [a, b], this.slotWidth)
              : this.host.addSlot(a, b, this.slotWidth),
          );
        }
        break;

      case "arcSlot":
        this.pending.push(p);
        this.pendingSnaps.push(snapped.inferred);
        if (this.pending.length === 4) {
          const [p0, p1, p2, wPt] = this.pending as [Vec2, Vec2, Vec2, Vec2];
          const [s0, s1] = this.pendingSnaps;
          this.pending = [];
          this.pendingSnaps = [];
          const arc = computeArcFrom3Pts(p0, p2, p1);
          if (arc) {
            const w = Math.max(0.5, 2 * Math.abs(Math.hypot(wPt.x - arc.center.x, wPt.y - arc.center.y) - arc.radius));
            void this.commitWithPointAnchors(
              sk,
              [
                { pos: p0, inferred: s0 ?? [] },
                { pos: p1, inferred: s1 ?? [] },
              ],
              () =>
                this.host.addSlotMode
                  ? this.host.addSlotMode("arc", [arc.center, p0, p1], round2(w))
                  : this.host.addSlot(p0, p1, round2(w)),
            );
          }
        }
        break;

      case "polygon":
        if (this.pending.length === 0) {
          this.pending = [p];
          this.pendingSnaps = [snapped.inferred];
        } else {
          const c = this.pending[0]!;
          const sc = this.pendingSnaps[0] ?? [];
          this.pending = [];
          this.pendingSnaps = [];
          const r = Math.hypot(p.x - c.x, p.y - c.y);
          if (r > 0.05) {
            void this.commitWithPointAnchors(sk, [{ pos: c, inferred: sc }], () => this.host.addPolygon(c, r, this.sides, this.inscribed));
          }
        }
        break;

      case "ellipse":
        this.pending.push(p);
        this.pendingSnaps.push(snapped.inferred);
        if (this.pending.length === 3) {
          const [c, majorPt, minorPt] = this.pending as [Vec2, Vec2, Vec2];
          const sc = this.pendingSnaps[0] ?? [];
          this.pending = [];
          this.pendingSnaps = [];
          const rx = Math.hypot(majorPt.x - c.x, majorPt.y - c.y);
          const rot = Math.atan2(majorPt.y - c.y, majorPt.x - c.x);
          const perp = { x: -Math.sin(rot), y: Math.cos(rot) };
          const ry = Math.abs((minorPt.x - c.x) * perp.x + (minorPt.y - c.y) * perp.y);
          if (rx > 0.05 && ry > 0.05) {
            void this.commitEntity("ellipse", [c], { rx, ry, rotation: rot, construction: this.construction }, sc.map((r) => ({ ...r, selfPoint: 0 })));
          }
        }
        break;

      case "spline": {
        const closedToStart = this.pending.length >= 3 && dist2(this.pending[0]!, p) < Math.pow(this.worldPerPixel(sk) * 7, 2);
        if ((dbl && this.pending.length >= 2) || closedToStart) {
          void this.commitEntity("spline", this.pending.slice(), {
            construction: this.construction, closed: closedToStart,
          }, []);
          this.pending = [];
          break;
        }
        this.pending.push(p);
        break;
      }

      case "point":
        void this.commitEntity("point", [p], {}, snapped.inferred);
        break;

      // port-sketch3d: Parabola (focus, apex, start, end)
      case "parabola":
        this.pending.push(p);
        if (this.pending.length === 4) {
          const pts = this.pending.slice();
          this.pending = [];
          void this.commitEntity("parabola", pts, { construction: this.construction }, []);
        }
        break;

      // port-sketch3d: Conic (start, end, top vertex, rho)
      case "conic":
        this.pending.push(p);
        if (this.pending.length === 3) {
          const pts = this.pending.slice();
          this.pending = [];
          void this.commitEntity("conic", pts, { rho: this.conicRho, construction: this.construction }, []);
        }
        break;

      // port-sketch3d: Partial Ellipse (center, major axis pt, minor/start pt, end pt)
      case "partialEllipse":
        this.pending.push(p);
        if (this.pending.length === 4) {
          const [c, majorPt, startPt, endPt] = this.pending as [Vec2, Vec2, Vec2, Vec2];
          this.pending = [];
          const rx = Math.hypot(majorPt.x - c.x, majorPt.y - c.y);
          const rot = Math.atan2(majorPt.y - c.y, majorPt.x - c.x);
          const cs = Math.cos(rot), sn = Math.sin(rot);
          const ry = Math.max(0.5, Math.abs(-(startPt.x - c.x) * sn + (startPt.y - c.y) * cs));
          const toAng = (q: Vec2) => Math.atan2((-(q.x - c.x) * sn + (q.y - c.y) * cs) / ry, ((q.x - c.x) * cs + (q.y - c.y) * sn) / rx);
          if (rx > 0.05 && ry > 0.05) {
            void this.commitEntity("partial_ellipse", [c], {
              rx, ry, rotation: rot, startAngle: toAng(startPt), endAngle: toAng(endPt), construction: this.construction,
            }, []);
          }
        }
        break;

      // port-sketch3d: Centerpoint Arc Slot (arc center, start pt, end pt)
      case "centerpointArcSlot":
        this.pending.push(p);
        if (this.pending.length === 3) {
          const [c, sPt, ePt] = this.pending as [Vec2, Vec2, Vec2];
          this.pending = [];
          const r = Math.hypot(sPt.x - c.x, sPt.y - c.y);
          if (r > this.slotWidth / 2 + 0.1) {
            void this.commitEntity("centerpoint_arc_slot", [c], {
              radius: r,
              startAngle: Math.atan2(sPt.y - c.y, sPt.x - c.x),
              endAngle: Math.atan2(ePt.y - c.y, ePt.x - c.x),
              width: this.slotWidth,
              construction: this.construction,
            }, []);
          }
        }
        break;

      // port-sketch3d: Split Entities
      case "split": {
        const hit = this.pickEntity(sk, this.cursorScreen.x, this.cursorScreen.y, 9);
        if (hit) {
          void this.host.splitEntity?.(hit, p);
        }
        break;
      }

      case "extend": {
        const hit = this.pickEntity(sk, this.cursorScreen.x, this.cursorScreen.y, 9);
        if (!hit) break;
        const e = entitiesOf(sk).find((x) => x.id === hit);
        if (!e || e.pts.length < 2) break;
        const d0 = dist2(e.pts[0]!, p);
        const d1 = dist2(e.pts[e.pts.length - 1]!, p);
        void this.host.extendEntity?.(hit, d0 <= d1 ? 0 : 1);
        break;
      }

      case "offset": {
        const hit = this.pickEntity(sk, this.cursorScreen.x, this.cursorScreen.y, 9);
        const ids = hit ? [hit] : this.selection;
        if (ids.length > 0) {
          void this.host.offsetEntities?.(ids, this.offsetDistance, this.offsetBothSides, false);
        }
        break;
      }

      case "mirror": {
        const hit = this.pickEntity(sk, this.cursorScreen.x, this.cursorScreen.y, 9);
        if (hit && this.mirrorSourceIds.length > 0 && !this.mirrorSourceIds.includes(hit)) {
          void this.host.mirrorEntities?.(this.mirrorSourceIds, hit, true);
          this.mirrorSourceIds = [];
        }
        break;
      }

      default:
        break;
    }
    this.renderPreview(sk);
  }

  private async commitEntity(
    kind: string,
    pts: Vec2[],
    extra: EntityOptions,
    inferred: InferredConstraintSpec[],
  ) {
    if (this.host.addEntityWithRelations) {
      await this.host.addEntityWithRelations(kind, pts, extra, inferred);
      return;
    }
    await this.host.addEntity(kind, pts, extra);
  }

  /**
   * Anchors snapped vertices (Origin fixed, coincident points, midpoints) on multi-entity
   * shapes created via addRectangleMode / addSlotMode / addPolygon / addArcMode, checking
   * existing constraints first to avoid duplicate or redundant relations.
   */
  private async commitWithPointAnchors(
    sk: SketchViewEx,
    targets: { pos: Vec2; inferred: InferredConstraintSpec[]; preferCenterMidpoint?: boolean }[],
    createFn: () => Promise<void>,
  ) {
    const positionalKinds = new Set(["fixed", "coincident", "midpoint", "pointOnLine", "pointOnCircle"]);
    const hasPositional = targets.some((t) => t.inferred.some((r) => positionalKinds.has(r.kind)));
    const prevIds = new Set(entitiesOf(sk).map((e) => e.id));
    await createFn();
    if (!hasPositional || !this.host.addRelation) return;
    const after = this.currentSketch;
    if (!after) return;
    const added = entitiesOf(after).filter((e) => !prevIds.has(e.id));
    if (added.length === 0) return;
    const addedIds = new Set(added.map((e) => e.id));

    for (const target of targets) {
      const rels = target.inferred.filter((r) => positionalKinds.has(r.kind));
      if (rels.length === 0) continue;

      let matchedPt: { entity: string; point: number } | null = null;
      let bestScore = Infinity;
      for (const e of added) {
        for (let i = 0; i < e.pts.length; i++) {
          const d = Math.hypot(e.pts[i]!.x - target.pos.x, e.pts[i]!.y - target.pos.y);
          if (d < 1e-3) {
            const score = d + (e.construction ? 0.01 : 0) + (i === 0 ? 0 : 0.001);
            if (score < bestScore) {
              bestScore = score;
              matchedPt = { entity: e.id, point: i };
            }
          }
        }
      }

      const centerLine =
        !matchedPt || target.preferCenterMidpoint
          ? added.find((e) => {
              if (e.kind !== "centerline" || e.pts.length < 2) return false;
              const mx = (e.pts[0]!.x + e.pts[1]!.x) * 0.5;
              const my = (e.pts[0]!.y + e.pts[1]!.y) * 0.5;
              return Math.hypot(mx - target.pos.x, my - target.pos.y) < 1e-3;
            })
          : undefined;

      const curSketch = this.currentSketch ?? after;
      const curEntities = entitiesOf(curSketch);
      const isOrigin = Math.hypot(target.pos.x, target.pos.y) < 1e-3;
      const hasOriginFixOnAdded = (consList: Constraint[]) =>
        consList.some((c) => {
          if (c.kind !== "fixed") return false;
          if (c.refs?.some((id) => addedIds.has(id))) return true;
          if (!addedIds.has(c.a.entity)) return false;
          if (!isOrigin && matchedPt) return c.a.entity === matchedPt.entity && c.a.point === matchedPt.point;
          const ent = added.find((e) => e.id === c.a.entity);
          const pt = ent?.pts[c.a.point];
          return !!pt && Math.hypot(pt.x - target.pos.x, pt.y - target.pos.y) < 1e-3;
        });

      for (const r of rels) {
        const cons = constraintsOf(this.currentSketch ?? after);
        if (centerLine && (r.kind === "fixed" || (r.kind === "coincident" && r.targetEntity))) {
          const targetEntity = r.kind === "fixed" ? "" : r.targetEntity!;
          const targetPoint = r.kind === "fixed" ? 0 : (r.targetPoint ?? 0);
          const existsMid = cons.some((c) => {
            if (c.kind !== "midpoint" || !c.refs?.includes(centerLine.id)) return false;
            if (c.a.entity === targetEntity && c.a.point === targetPoint) return true;
            if (r.kind === "fixed") {
              const ent = curEntities.find((e) => e.id === c.a.entity);
              const pt = ent?.pts[c.a.point];
              return !!pt && Math.hypot(pt.x - target.pos.x, pt.y - target.pos.y) < 1e-3;
            }
            return false;
          });
          if (!existsMid && (r.kind !== "fixed" || !hasOriginFixOnAdded(cons))) {
            await this.host.addRelation({
              kind: "midpoint",
              refs: [centerLine.id],
              a: { entity: targetEntity, point: targetPoint },
              b: { entity: centerLine.id, point: 0 },
            });
          }
          continue;
        }

        if (!matchedPt) continue;

        if (r.kind === "fixed") {
          if (!hasOriginFixOnAdded(cons)) {
            await this.host.addRelation({
              kind: "fixed",
              refs: [],
              a: matchedPt,
              b: { entity: "", point: 0 },
            });
          }
        } else if (r.kind === "coincident" && r.targetEntity) {
          const targetPoint = r.targetPoint ?? 0;
          const exists = cons.some(
            (c) =>
              c.kind === "coincident" &&
              ((c.a.entity === matchedPt.entity && c.a.point === matchedPt.point && c.b.entity === r.targetEntity && c.b.point === targetPoint) ||
                (c.b.entity === matchedPt.entity && c.b.point === matchedPt.point && c.a.entity === r.targetEntity && c.a.point === targetPoint)),
          );
          if (!exists) {
            await this.host.addRelation({
              kind: "coincident",
              refs: [matchedPt.entity, r.targetEntity],
              a: matchedPt,
              b: { entity: r.targetEntity, point: targetPoint },
            });
          }
        } else if ((r.kind === "midpoint" || r.kind === "pointOnLine" || r.kind === "pointOnCircle") && r.targetEntity) {
          await this.host.addRelation({
            kind: r.kind,
            refs: [r.targetEntity],
            a: matchedPt,
            b: { entity: r.targetEntity, point: 0 },
          });
        }
      }
    }
  }

  // ---- Smart Dimension Interactive Placement & Inline Modify Popover ----

  cycleDimensionMode(sk: SketchViewEx): boolean {
    if (this.tool !== "dimension" || !this.dimPending) return false;
    if (this.pendingArc(sk)) {
      this.arcDimensionKind = arcDimensionKinds[(arcDimensionKinds.indexOf(this.arcDimensionKind) + 1) % arcDimensionKinds.length]!;
    } else {
      const order = ["auto", "horizontal", "vertical", "aligned"] as const;
      this.dimDirLock = order[(order.indexOf(this.dimDirLock) + 1) % order.length]!;
    }
    this.renderPreview(sk);
    this.updateCursorBadge(sk);
    return true;
  }

  private pendingArc(sk: SketchView): boolean {
    const target = this.dimPending;
    return !this.dimSecond && target?.kind === "entity" &&
      entitiesOf(sk).some((e) => e.id === target.entity && e.kind === "arc");
  }

  private async onDimensionClick(sk: SketchViewEx, sx: number, sy: number, skPos: Vec2) {
    const target = this.pickDimensionTarget(sk, sx, sy);

    if (!this.dimPending) {
      if (!target) return;
      this.dimPending = target;
      this.dimSecond = null;
      this.dimDirLock = "auto";
      this.arcDimensionKind = "radius";
      this.renderPreview(sk);
      this.updateCursorBadge(sk);
      return;
    }

    // If user clicked a SECOND entity/point while previewing entity 1 -> combine into 2-item distance/angle!
    if (target && !sameDimTarget(this.dimPending, target) && !this.dimSecond &&
        !(this.pendingArc(sk) && this.arcDimensionKind !== "radius")) {
      this.dimSecond = target;
      this.renderPreview(sk);
      return;
    }

    // Clicked empty space (or already have 2 targets) -> place dimension at skPos & open inline Modify box!
    const spec = this.computeSmartDimSpec(sk, this.dimPending, this.dimSecond, skPos);
    this.dimPending = null;
    this.dimSecond = null;
    this.dimDirLock = "auto";
    this.clearCursorSnap();
    this.renderPreview(sk);
    if (!spec) return;

    // Defer mounting `.dim-popover` until the current canvas pointerdown finishes bubbling
    // so document-level outside-click handlers do not immediately close it.
    await new Promise<void>((resolve) => setTimeout(resolve, 0));

    const sp = this.vp.project(this.vp.toWorld(sk, skPos));
    let val: number | null = null;
    if (this.host.askDimensionValue) {
      const res = await this.host.askDimensionValue({
        id: null,
        kind: spec.kind,
        label: spec.label,
        initial: spec.value,
        unit: spec.kind === "angle" ? "°" : "mm",
        screenX: sp.x,
        screenY: sp.y,
        driving: true,
      });
      val = res ? res.value : null;
    } else {
      val = await this.host.askNumber("智能尺寸", spec.label, round2(spec.value));
    }
    if (val !== null && val > 0) {
      await this.host.addDimension(spec.kind, spec.refs, spec.a, spec.b, val, spec.dir, skPos);
    }
  }

  private pickDimensionTarget(sk: SketchView, x: number, y: number): DimTarget | null {
    // 1) Origin (0,0)
    const op = this.vp.project(this.vp.toWorld(sk, { x: 0, y: 0 }));
    if (!op.behind && Math.hypot(op.x - x, op.y - y) < 10) {
      return { kind: "origin", pt: { x: 0, y: 0 } };
    }
    // 2) Point
    const pt = this.pickPoint(sk, x, y);
    if (pt) {
      const e = entitiesOf(sk).find((en) => en.id === pt.entity);
      const pos = e?.pts[pt.point];
      if (pos) return { kind: "point", entity: pt.entity, point: pt.point, pt: pos };
    }
    // 3) Entity
    const eid = this.pickEntity(sk, x, y, 9);
    if (eid) return { kind: "entity", entity: eid };
    return null;
  }

  private computeSmartDimSpec(sk: SketchView, t1: DimTarget, t2: DimTarget | null, cursor: Vec2): DimSpec | null {
    const getEntity = (id: string) => entitiesOf(sk).find((e) => e.id === id);

    // 1-entity dimensions
    if (!t2) {
      if (t1.kind !== "entity") return null;
      const e = getEntity(t1.entity);
      if (!e) return null;

      if ((e.kind === "line" || e.kind === "centerline") && e.pts.length >= 2) {
        const p0 = e.pts[0]!, p1 = e.pts[1]!;
        let dir = this.dimDirLock;
        if (dir === "auto") {
          const minX = Math.min(p0.x, p1.x), maxX = Math.max(p0.x, p1.x);
          const minY = Math.min(p0.y, p1.y), maxY = Math.max(p0.y, p1.y);
          if (cursor.x < minX - 1 || cursor.x > maxX + 1) dir = "vertical";
          else if (cursor.y < minY - 1 || cursor.y > maxY + 1) dir = "horizontal";
          else dir = "aligned";
        }
        const value =
          dir === "horizontal" ? Math.abs(p1.x - p0.x)
          : dir === "vertical" ? Math.abs(p1.y - p0.y)
          : Math.hypot(p1.x - p0.x, p1.y - p0.y);
        if (value < 1e-6) return null;
        return {
          kind: "distance",
          refs: [],
          a: { entity: e.id, point: 0 },
          b: { entity: e.id, point: 1 },
          dir,
          value,
          label: `${round2(value)}`,
          witnessA: p0,
          witnessB: p1,
        };
      }

      if (e.kind === "circle" && e.pts[0]) {
        const dia = (e.radius ?? 0) * 2;
        return {
          kind: "diameter",
          refs: [e.id],
          a: { entity: e.id, point: 0 },
          b: { entity: e.id, point: 0 },
          dir: "",
          value: dia,
          label: `⌀${round2(dia)}`,
        };
      }

      const arc = sketchArc(e);
      if (arc) {
        const kind = this.arcDimensionKind;
        const value = kind === "arcLength" ? arc.radius * Math.abs(arc.end - arc.start)
          : kind === "diameter" ? arc.radius * 2 : arc.radius;
        return {
          kind,
          refs: [e.id],
          a: { entity: e.id, point: 0 },
          b: { entity: e.id, point: 0 },
          dir: "",
          value,
          label: formatSketchDimension(kind, value),
        };
      }
      return null;
    }

    // Point to support line (including the origin and circle centres).
    const e1 = t1.kind === "entity" ? getEntity(t1.entity) : undefined;
    const e2 = t2.kind === "entity" ? getEntity(t2.entity) : undefined;
    const line = e1?.kind === "line" || e1?.kind === "centerline" ? e1
      : e2?.kind === "line" || e2?.kind === "centerline" ? e2 : undefined;
    if (line) {
      const point = resolveTargetPoint(sk, line === e1 ? t2 : t1);
      const ends = point && normalWitness(line.pts, point.pt);
      if (point && ends) {
        const [foot, p] = ends;
        const value = Math.hypot(foot.x - p.x, foot.y - p.y);
        if (value < 1e-6) return null;
        return { kind: "distance", refs: [line.id], a: { entity: point.entity, point: point.point },
          b: { entity: "", point: 0 }, dir: "aligned", value, label: round2(value).toString(),
          witnessA: foot, witnessB: p };
      }
    }

    // 2-entity / 2-point dimensions
    if (t1.kind === "entity" && t2.kind === "entity") {
      const e1 = getEntity(t1.entity), e2 = getEntity(t2.entity);
      if (!e1 || !e2) return null;
      if ((e1.kind === "line" || e1.kind === "centerline") && (e2.kind === "line" || e2.kind === "centerline") && e1.pts.length >= 2 && e2.pts.length >= 2) {
        const d1 = { x: e1.pts[1]!.x - e1.pts[0]!.x, y: e1.pts[1]!.y - e1.pts[0]!.y };
        const d2 = { x: e2.pts[1]!.x - e2.pts[0]!.x, y: e2.pts[1]!.y - e2.pts[0]!.y };
        const l1 = Math.hypot(d1.x, d1.y), l2 = Math.hypot(d2.x, d2.y);
        if (l1 < 1e-6 || l2 < 1e-6) return null;
        const cross = Math.abs((d1.x * d2.y - d1.y * d2.x) / (l1 * l2));
        if (cross <= 1e-6) {
          // Parallel lines -> perpendicular distance
          const n = { x: -d1.y / l1, y: d1.x / l1 };
          const dist = Math.abs((e2.pts[0]!.x - e1.pts[0]!.x) * n.x + (e2.pts[0]!.y - e1.pts[0]!.y) * n.y);
          return {
            kind: "distance",
            refs: [e1.id, e2.id],
            a: { entity: "", point: 0 },
            b: { entity: "", point: 0 },
            dir: "aligned",
            value: dist,
            label: `${round2(dist)}`,
            witnessA: e1.pts[0],
            witnessB: e2.pts[0],
          };
        }
        const a1 = Math.atan2(d1.y, d1.x);
        const a2 = Math.atan2(d2.y, d2.x);
        const deg = Math.abs((((a1 - a2) * 180) / Math.PI + 540) % 360 - 180);
        return {
          kind: "angle",
          refs: [e1.id, e2.id],
          a: { entity: e1.id, point: 0 },
          b: { entity: e2.id, point: 0 },
          dir: "",
          value: deg,
          label: `${round2(deg)}°`,
          witnessA: e1.pts[0],
          witnessB: e2.pts[0],
        };
      }
      if ((e1.kind === "circle" || e1.kind === "arc") && (e2.kind === "circle" || e2.kind === "arc")) {
        const c1 = e1.pts[0]!, c2 = e2.pts[0]!;
        return pointPairDimSpec({ entity: e1.id, point: 0, pt: c1 }, { entity: e2.id, point: 0, pt: c2 }, cursor, this.dimDirLock);
      }
    }

    // Point-to-point (or origin-to-point)
    const p1 = resolveTargetPoint(sk, t1);
    const p2 = resolveTargetPoint(sk, t2);
    if (p1 && p2) {
      return pointPairDimSpec(p1, p2, cursor, this.dimDirLock);
    }

    return null;
  }

  // ---- Picking ----

  private revealCircleCenter(id: string | null) {
    clearTimeout(this.centerTimer);
    if (this.revealedCenter !== id) {
      this.revealedCenter = id;
      this.vp.setSketchCenterHint(id);
    }
    if (id) this.centerTimer = setTimeout(() => this.revealCircleCenter(null), 1800);
  }

  private circleCenterVisible(id: string): boolean {
    return this.revealedCenter === id || this.selectedPoints.some((p) => p.entity === id && p.point === 0);
  }

  pickPoint(sk: SketchView, x: number, y: number): { entity: string; point: number } | null {
    let best: { entity: string; point: number; d: number } | null = null;
    for (const e of entitiesOf(sk)) {
      for (let i = 0; i < e.pts.length; i++) {
        if (i === 0 && (e.kind === "circle" || e.kind === "arc") && !this.circleCenterVisible(e.id)) continue;
        const pr = this.vp.project(this.vp.toWorld(sk, e.pts[i]!));
        if (pr.behind) continue;
        const d = Math.hypot(pr.x - x, pr.y - y);
        if (d < 8 && (!best || d < best.d)) best = { entity: e.id, point: i, d };
      }
    }
    return best ? { entity: best.entity, point: best.point } : null;
  }

  private pickCircleCircumference(sk: SketchView, x: number, y: number, tol = 7): { id: string; center: Vec2 } | null {
    for (const e of entitiesOf(sk)) {
      if (e.kind !== "circle" || !e.pts[0] || !(e.radius ?? 0)) continue;
      const pts = sampleEntity(e);
      for (let i = 0; i + 1 < pts.length; i++) {
        const a = this.vp.project(this.vp.toWorld(sk, pts[i]!));
        const b = this.vp.project(this.vp.toWorld(sk, pts[i + 1]!));
        if (a.behind && b.behind) continue;
        if (pointSegDist({ x, y }, a, b) < tol) return { id: e.id, center: e.pts[0] };
      }
    }
    return null;
  }

  pickEntity(sk: SketchView, x: number, y: number, tol = 7): string | null {
    let best: { id: string; d: number } | null = null;
    for (const e of entitiesOf(sk)) {
      if (e.kind === "point") {
        const pr = this.vp.project(this.vp.toWorld(sk, e.pts[0]!));
        if (pr.behind) continue;
        const d = Math.hypot(pr.x - x, pr.y - y);
        if (d < tol + 2 && (!best || d < best.d)) best = { id: e.id, d };
        continue;
      }
      const pts = sampleEntity(e);
      for (let i = 0; i + 1 < pts.length; i++) {
        const a = this.vp.project(this.vp.toWorld(sk, pts[i]!));
        const b = this.vp.project(this.vp.toWorld(sk, pts[i + 1]!));
        if (a.behind && b.behind) continue;
        const d = pointSegDist({ x, y }, a, b);
        if (d < tol && (!best || d < best.d)) best = { id: e.id, d };
      }
    }
    return best?.id ?? null;
  }

  // ---- Interactive Previews (Curves, Guidelines, Smart Dim, Power Trim) ----

  private renderPreview(sk?: SketchViewEx | null) {
    for (const c of [...this.preview.children]) {
      const o = c as THREE.Line | LineSegments2;
      o.geometry?.dispose();
      const m = o.material;
      if (Array.isArray(m)) m.forEach((x) => x.dispose());
      else m?.dispose();
    }
    this.preview.clear();
    if (!sk) return;

    const addPolyline = (pts: Vec2[], color: string, dashed = false, width = 2) => {
      if (pts.length < 2) return;
      const segs: number[] = [];
      for (let i = 0; i + 1 < pts.length; i++) {
        const w0 = this.vp.toWorld(sk, pts[i]!);
        const w1 = this.vp.toWorld(sk, pts[i + 1]!);
        segs.push(w0.x, w0.y, w0.z, w1.x, w1.y, w1.z);
      }
      if (segs.length < 6) return;
      const g = new LineSegmentsGeometry();
      g.setPositions(segs);
      const m = new LineMaterial({
        color, linewidth: width, dashed, dashSize: 2.5, gapSize: 2.0,
        transparent: true, opacity: 0.94, depthTest: false, resolution: this.resolution,
      });
      const l = new LineSegments2(g, m);
      if (dashed) l.computeLineDistances();
      l.renderOrder = 18;
      l.frustumCulled = false;
      this.preview.add(l);
    };

    if (this.tool === "fillet" || this.tool === "chamfer") {
      const first = entitiesOf(sk).find((e) => e.id === this.filletFirstEntity);
      if (first) addPolyline(first.pts, "#0098df", false, 3);
      const blend = this.cornerPreview?.blend;
      if (blend && this.cornerPreview) {
        const v = this.cornerPreview.vertex, pts = sampleEntity(blend);
        if (pts.length > 1) {
          addPolyline([pts[0]!, v, pts[pts.length - 1]!], "#d05b2b", true, 2.5);
          addPolyline(pts, "#ff9200", false, 3.7);
        }
      }
      this.vp.invalidate();
      return;
    }

    // 1) Inference guidelines (dotted yellow/blue)
    if (this.lastSnap) {
      for (const g of this.lastSnap.guidelines) {
        addPolyline([g.a, g.b], g.color, true, 1.4);
      }
    }

    // 2) Power Trim red trail
    if (this.trimActive && this.trimTrail.length >= 2) {
      addPolyline(this.trimTrail, "#e12d39", false, 3.0);
    }

    // 3) Smart Dimension live preview
    if (this.tool === "dimension" && this.dimPending && this.cursor) {
      const spec = this.computeSmartDimSpec(sk, this.dimPending, this.dimSecond, this.cursor);
      if (spec) {
        const tempConstraint: Constraint = {
          id: "preview", kind: spec.kind, a: spec.a, b: spec.b,
          refs: spec.refs, value: spec.value, dir: spec.dir, driving: true, pos: this.cursor,
        };
        const lines = computeConstraintDimGeometry(sk, tempConstraint) ?? (spec.witnessA && spec.witnessB ? [
          { a: spec.witnessA, b: this.cursor }, { a: spec.witnessB, b: this.cursor },
        ] : []);
        for (const l of lines) addPolyline([l.a, l.b], "#1f74d1", true, 1.5);
      }
    }

    // 4) Entity creation live previews
    if (this.cursor && this.pending.length > 0) {
      const p0 = this.pending[0]!;
      const cur = this.cursor;
      const color = this.construction || this.tool === "centerline" ? "#7a8694" : "#1f74d1";

      switch (this.tool) {
        case "line":
        case "centerline": {
          if (this.tangentArcMode && this.lastSegmentDir) {
            const solved = solveTangentArc(p0, this.lastSegmentDir, cur);
            if (solved) {
              addPolyline(sampleArcPts(solved.center, p0, cur, solved.ccw), color, false, 2.2);
              addPolyline([solved.center, cur], "#90a4b8", true, 1.1);
            } else {
              addPolyline([p0, cur], color, true, 2.0);
            }
          } else {
            addPolyline([this.lastSnap?.alignedStart ?? p0, cur], color, this.tool === "centerline", 2.2);
          }
          break;
        }

        case "midpointLine": {
          const mirrorP = { x: 2 * p0.x - cur.x, y: 2 * p0.y - cur.y };
          addPolyline([mirrorP, cur], color, this.construction, 2.2);
          break;
        }

        case "circle": {
          const r = Math.hypot(cur.x - p0.x, cur.y - p0.y);
          addPolyline(sampleCirclePts(p0, r), color, this.construction, 2.2);
          addPolyline([p0, cur], "#8a9bb0", true, 1.2);
          break;
        }

        case "perimeterCircle": {
          if (this.pending.length === 1) {
            addPolyline([p0, cur], "#8a9bb0", true, 1.4);
          } else if (this.pending.length === 2) {
            const res = computeArcFrom3Pts(p0, this.pending[1]!, cur);
            if (res) addPolyline(sampleCirclePts(res.center, res.radius), color, this.construction, 2.2);
          }
          break;
        }

        case "arc": {
          if (this.pending.length === 1) {
            addPolyline([p0, cur], "#8a9bb0", true, 1.4);
          } else if (this.pending.length === 2) {
            const start = this.pending[1]!;
            const r = Math.hypot(start.x - p0.x, start.y - p0.y);
            const angEnd = Math.atan2(cur.y - p0.y, cur.x - p0.x);
            const projEnd = { x: p0.x + Math.cos(angEnd) * r, y: p0.y + Math.sin(angEnd) * r };
            addPolyline(sampleArcPts(p0, start, projEnd, true), color, this.construction, 2.2);
            addPolyline([p0, projEnd], "#8a9bb0", true, 1.2);
          }
          break;
        }

        case "threePtArc": {
          if (this.pending.length === 1) {
            addPolyline([p0, cur], color, true, 1.8);
          } else if (this.pending.length === 2) {
            const endPt = this.pending[1]!;
            const res = computeArcFrom3Pts(p0, cur, endPt);
            if (res) {
              addPolyline(sampleArcPts(res.center, p0, endPt, res.ccw), color, this.construction, 2.2);
            } else {
              addPolyline([p0, endPt], color, true, 1.8);
            }
          }
          break;
        }

        case "tangentArc": {
          const dir = this.findTangentAtPoint(sk, p0) ?? { x: 1, y: 0 };
          const solved = solveTangentArc(p0, dir, cur);
          if (solved) addPolyline(sampleArcPts(solved.center, p0, cur, solved.ccw), color, this.construction, 2.2);
          break;
        }

        case "rect":
          addPolyline([p0, { x: p0.x, y: cur.y }, cur, { x: cur.x, y: p0.y }, p0], color, this.construction, 2.2);
          break;

        case "centerRect": {
          const pMin = { x: 2 * p0.x - cur.x, y: 2 * p0.y - cur.y };
          addPolyline([pMin, { x: pMin.x, y: cur.y }, cur, { x: cur.x, y: pMin.y }, pMin], color, this.construction, 2.2);
          addPolyline([pMin, cur], "#8a9bb0", true, 1.1);
          addPolyline([{ x: pMin.x, y: cur.y }, { x: cur.x, y: pMin.y }], "#8a9bb0", true, 1.1);
          break;
        }

        case "threePtRect":
        case "threePtCenterRect":
        case "parallelogram": {
          if (this.pending.length === 1) {
            addPolyline([p0, cur], color, false, 2.0);
          } else if (this.pending.length === 2) {
            const corners = computeThreePtRectCorners(p0, this.pending[1]!, cur, this.tool === "threePtCenterRect", this.tool === "parallelogram");
            addPolyline([...corners, corners[0]!], color, this.construction, 2.2);
          }
          break;
        }

        case "slot":
        case "centerSlot": {
          if (this.pending.length === 1) {
            const a = this.tool === "centerSlot" ? { x: 2 * p0.x - cur.x, y: 2 * p0.y - cur.y } : p0;
            addPolyline([a, cur], "#8a9bb0", true, 1.6);
          } else if (this.pending.length === 2) {
            const p1 = this.pending[1]!;
            const a = this.tool === "centerSlot" ? { x: 2 * p0.x - p1.x, y: 2 * p0.y - p1.y } : p0;
            const width = Math.max(0.5, 2 * segDist(cur, a, p1));
            const outline = computeSlotOutline(a, p1, width);
            addPolyline(outline, color, this.construction, 2.2);
            addPolyline([a, p1], "#8a9bb0", true, 1.1);
          }
          break;
        }

        case "polygon": {
          const r = Math.hypot(cur.x - p0.x, cur.y - p0.y);
          const baseAng = Math.atan2(cur.y - p0.y, cur.x - p0.x);
          const circumR = this.inscribed ? r : r / Math.cos(Math.PI / this.sides);
          const pts: Vec2[] = [];
          for (let i = 0; i <= this.sides; i++) {
            const ang = baseAng + (i / this.sides) * Math.PI * 2;
            pts.push({ x: p0.x + Math.cos(ang) * circumR, y: p0.y + Math.sin(ang) * circumR });
          }
          addPolyline(pts, color, this.construction, 2.2);
          addPolyline(sampleCirclePts(p0, r), "#8a9bb0", true, 1.1);
          break;
        }

        case "ellipse": {
          if (this.pending.length === 1) {
            addPolyline([p0, cur], "#8a9bb0", true, 1.5);
          } else if (this.pending.length === 2) {
            const major = this.pending[1]!;
            const rx = Math.hypot(major.x - p0.x, major.y - p0.y);
            const rot = Math.atan2(major.y - p0.y, major.x - p0.x);
            const perp = { x: -Math.sin(rot), y: Math.cos(rot) };
            const ry = Math.max(0.2, Math.abs((cur.x - p0.x) * perp.x + (cur.y - p0.y) * perp.y));
            addPolyline(sampleEllipsePts(p0, rx, ry, rot), color, this.construction, 2.2);
            addPolyline([p0, major], "#8a9bb0", true, 1.1);
          }
          break;
        }

        case "spline": {
          const closed = this.pending.length >= 3 && dist2(this.pending[0]!, cur) < (this.worldPerPixel(sk) * 7) ** 2;
          const pts = closed || dist2(this.pending[this.pending.length - 1]!, cur) < 1e-18
            ? this.pending : [...this.pending, cur];
          addPolyline(sampleSpline(pts, closed), color, this.construction, 2.2);
          addPolyline(closed ? [...pts, pts[0]!] : pts, "#9cb0c4", true, 1.0);
          break;
        }

        // port-sketch3d: Live previews for Parabola, Conic, Partial Ellipse, Centerpoint Arc Slot
        case "parabola": {
          if (this.pending.length === 3) {
            addPolyline(sampleParabola2D([this.pending[0]!, this.pending[1]!, this.pending[2]!, cur]), color, this.construction, 2.2);
          } else {
            addPolyline([...this.pending, cur], "#8a9bb0", true, 1.4);
          }
          break;
        }

        case "conic": {
          if (this.pending.length === 2) {
            addPolyline(sampleConic2D([this.pending[0]!, this.pending[1]!, cur], this.conicRho), color, this.construction, 2.2);
            addPolyline([this.pending[0]!, cur, this.pending[1]!], "#8a9bb0", true, 1.1);
          } else {
            addPolyline([p0, cur], "#8a9bb0", true, 1.4);
          }
          break;
        }

        case "partialEllipse": {
          if (this.pending.length === 3) {
            const [c, majorPt, startPt] = this.pending as [Vec2, Vec2, Vec2];
            const rx = Math.hypot(majorPt.x - c.x, majorPt.y - c.y);
            const rot = Math.atan2(majorPt.y - c.y, majorPt.x - c.x);
            const cs = Math.cos(rot), sn = Math.sin(rot);
            const ry = Math.max(0.5, Math.abs(-(startPt.x - c.x) * sn + (startPt.y - c.y) * cs));
            const toAng = (q: Vec2) => Math.atan2((-(q.x - c.x) * sn + (q.y - c.y) * cs) / ry, ((q.x - c.x) * cs + (q.y - c.y) * sn) / rx);
            addPolyline(samplePartialEllipse2D({
              id: "", kind: "partial_ellipse", pts: [c], rx, ry, rotation: rot, startAngle: toAng(startPt), endAngle: toAng(cur),
            }), color, this.construction, 2.2);
          } else {
            addPolyline([...this.pending, cur], "#8a9bb0", true, 1.4);
          }
          break;
        }

        case "centerpointArcSlot": {
          if (this.pending.length === 2) {
            const c = this.pending[0]!;
            const sPt = this.pending[1]!;
            const r = Math.hypot(sPt.x - c.x, sPt.y - c.y);
            if (r > this.slotWidth / 2 + 0.1) {
              addPolyline(sampleCenterpointArcSlot2D({
                id: "", kind: "centerpoint_arc_slot", pts: [c], radius: r,
                startAngle: Math.atan2(sPt.y - c.y, sPt.x - c.x),
                endAngle: Math.atan2(cur.y - c.y, cur.x - c.x),
                width: this.slotWidth,
              }), color, this.construction, 2.2);
            }
          } else {
            addPolyline([p0, cur], "#8a9bb0", true, 1.4);
          }
          break;
        }

        default:
          addPolyline([this.pending[this.pending.length - 1]!, cur], color, true, 1.8);
      }
    }

    // 5) Snap target crosshair / icon marker
    if (this.snapHint && this.cursor) {
      const p = this.cursor;
      const size = this.worldPerPixel(sk) * 5.5;
      addPolyline([{ x: p.x - size, y: p.y }, { x: p.x + size, y: p.y }], "#ff8b1a", false, 2.0);
      addPolyline([{ x: p.x, y: p.y - size }, { x: p.x, y: p.y + size }], "#ff8b1a", false, 2.0);
    }
    this.vp.invalidate();
  }

  private findTangentAtPoint(sk: SketchView, pt: Vec2): Vec2 | null {
    const tol = this.worldPerPixel(sk) * 8;
    for (const e of entitiesOf(sk)) {
      if ((e.kind === "line" || e.kind === "centerline") && e.pts.length >= 2) {
        if (Math.hypot(e.pts[1]!.x - pt.x, e.pts[1]!.y - pt.y) < tol) {
          const dx = e.pts[1]!.x - e.pts[0]!.x, dy = e.pts[1]!.y - e.pts[0]!.y;
          const l = Math.hypot(dx, dy);
          if (l > 1e-6) return { x: dx / l, y: dy / l };
        }
        if (Math.hypot(e.pts[0]!.x - pt.x, e.pts[0]!.y - pt.y) < tol) {
          const dx = e.pts[0]!.x - e.pts[1]!.x, dy = e.pts[0]!.y - e.pts[1]!.y;
          const l = Math.hypot(dx, dy);
          if (l > 1e-6) return { x: dx / l, y: dy / l };
        }
      }
    }
    return null;
  }

  private syncViewportSelection() {
    if (this.currentSketch) {
      const items: SelectionItem[] = [
        ...this.selection.map((id): SelectionItem => ({
          kind: "sketchEntity",
          id,
          sketchId: this.currentSketch!.id,
          entityId: id,
        })),
        ...this.selectedPoints.map((pt): SelectionItem => ({
          kind: "sketchPoint",
          id: `${pt.entity}:${pt.point}`,
          sketchId: this.currentSketch!.id,
          entityId: pt.entity,
          pointIndex: pt.point,
        })),
      ];
      this.vp.setSelection(items);
      this.host.onSelectionChange?.(items);
    }
  }

  snapLabel(): string {
    return this.snapHint;
  }
}

// ---- Geometry Sampling & Constraint Overlay Helpers ----

export function sampleEntity(e: Entity): Vec2[] {
  const p = e.pts;
  switch (e.kind) {
    case "line":
    case "centerline":
      return p.length >= 2 ? [p[0]!, p[1]!] : [];
    case "circle":
      return p[0] ? sampleCirclePts(p[0], e.radius ?? 0, 48) : [];
    case "arc": {
      if (p.length < 3) return [];
      const ex = e as Entity & { cw?: boolean; ccw?: boolean };
      const ccw = !(ex.cw === true || ex.ccw === false);
      return sampleArcPts(p[0]!, p[1]!, p[2]!, ccw, 32);
    }
    case "ellipse":
      return p[0] ? sampleEllipsePts(p[0], e.rx ?? 0, e.ry ?? 0, e.rotation ?? 0, 48) : [];
    case "spline":
      return sampleSpline(p, e.closed);
    case "point":
      return p.length ? [p[0]!] : [];
    default:
      return [];
  }
}

function sampleCirclePts(c: Vec2, r: number, n = 64): Vec2[] {
  const out: Vec2[] = [];
  for (let i = 0; i <= n; i++) {
    const a = (i / n) * Math.PI * 2;
    out.push({ x: c.x + Math.cos(a) * r, y: c.y + Math.sin(a) * r });
  }
  return out;
}

function sampleArcPts(c: Vec2, start: Vec2, end: Vec2, ccw = true, minSegs = 24): Vec2[] {
  const r = Math.hypot(start.x - c.x, start.y - c.y);
  const [a0, a1] = arcAngles(c, start, end, ccw);
  const n = Math.max(minSegs, Math.ceil((Math.abs(a1 - a0) * Math.max(r, 1)) / 2));
  const out: Vec2[] = [];
  for (let i = 0; i <= n; i++) {
    const a = a0 + ((a1 - a0) * i) / n;
    out.push(radialPoint(c, r, a));
  }
  return out;
}

function arcAngles(c: Vec2, start: Vec2, end: Vec2, ccw: boolean): [number, number] {
  const a = Math.atan2(start.y - c.y, start.x - c.x);
  let b = Math.atan2(end.y - c.y, end.x - c.x);
  if (ccw) {
    while (b <= a) b += 2 * Math.PI;
  } else {
    while (b >= a) b -= 2 * Math.PI;
  }
  return [a, b];
}

function sketchArc(e: Entity) {
  const [center, p1, p2] = e.pts;
  if (e.kind !== "arc" || !center || !p1 || !p2) return null;
  const [start, end] = arcAngles(center, p1, p2, !e.cw);
  const radius = Math.hypot(p1.x - center.x, p1.y - center.y);
  return { center, start, end, radius };
}

function radialPoint(center: Vec2, radius: number, angle: number): Vec2 {
  return { x: center.x + radius * Math.cos(angle), y: center.y + radius * Math.sin(angle) };
}

function closestArcAngle(angle: number, start: number, end: number): number {
  const turn = 2 * Math.PI;
  const direction = Math.sign(end - start);
  const delta = ((direction * (angle - start)) % turn + turn) % turn;
  if (delta <= Math.abs(end - start)) return angle;
  return Math.cos(angle - start) >= Math.cos(angle - end) ? start : end;
}

// Only the vertex is shared by successive segments, never their directions.
function startContacts(inferred: InferredConstraintSpec[]) {
  return inferred.filter(r => ["fixed", "coincident", "pointOnLine", "pointOnCircle", "midpoint"].includes(r.kind))
    .map(r => ({ ...r, selfPoint: 0 }));
}

// Intersect the inferred axis with finite geometry, choosing the nearest
// valid root (including tangency) inside the screen-space snap tolerance.
function axisContact(entities: Entity[], anchor: Vec2, cursor: Vec2, horizontal: boolean, tolerance: number): SnapResult | null {
  const u = horizontal ? "x" : "y", v = horizontal ? "y" : "x";
  let best: SnapResult | null = null;
  for (const e of entities) {
    const [a,b] = e.pts;
    if (!a) continue;
    const roots: number[] = [];
    if ((e.kind === "line" || e.kind === "centerline") && b) {
      const span = b[v]-a[v];
      if (Math.abs(span) < 1e-10) {
        if (Math.abs(a[v]-anchor[v]) < 1e-8) roots.push(closestOnSegment2D(cursor,a,b).pt[u]);
      } else {
        const t = (anchor[v]-a[v])/span;
        if (t >= 0 && t <= 1) roots.push(a[u]+t*(b[u]-a[u]));
      }
    } else if (e.kind === "circle" || e.kind === "arc") {
      const r = sketchArc(e)?.radius ?? e.radius ?? 0;
      const d = r*r - (anchor[v]-a[v])**2;
      if (r > 0 && d >= -1e-10) {
        const delta = Math.sqrt(Math.max(0,d));
        roots.push(a[u]-delta, a[u]+delta);
      }
    }
    for (const root of roots) {
      const point = horizontal ? {x:root,y:anchor.y} : {x:anchor.x,y:root};
      const distance = Math.sqrt(dist2(cursor,point));
      if (distance >= tolerance || dist2(point,anchor) < 1e-4) continue;
      // Reuse the finite arc sweep check and the contact's relation metadata.
      const snap = curveSnap([e],point,1e-7);
      if (snap) {
        best = {...snap,p:point};
        tolerance = distance;
      }
    }
  }
  return best;
}

function curveSnap(entities: Entity[], p: Vec2, tolerance: number): SnapResult | null {
  let nearest: SnapResult | null = null;
  for (const e of entities) {
    let point: Vec2, kind: string, hint: string, symbol: string;
    if ((e.kind === "line" || e.kind === "centerline") && e.pts.length >= 2) {
      point = closestOnSegment2D(p, e.pts[0]!, e.pts[1]!).pt;
      kind = "pointOnLine"; hint = "点在线上"; symbol = "⏀";
    } else if ((e.kind === "circle" || e.kind === "arc") && e.pts[0]) {
      const arc = sketchArc(e);
      const center = e.pts[0], radius = arc?.radius ?? e.radius ?? 0;
      if (radius <= 0 || dist2(center, p) < 1e-12) continue;
      const angle = Math.atan2(p.y - center.y, p.x - center.x);
      point = radialPoint(center, radius, arc ? closestArcAngle(angle, arc.start, arc.end) : angle);
      kind = "pointOnCircle"; hint = arc ? "点在圆弧上" : "点在圆上"; symbol = "◔";
    } else continue;
    const distance = Math.hypot(point.x - p.x, point.y - p.y);
    if (distance >= tolerance) continue;
    tolerance = distance;
    nearest = { p: point, hint, symbol, guidelines: [], inferred: [{ kind, targetEntity: e.id }] };
  }
  return nearest;
}

function projectedTangent(entities: Entity[], center: Vec2, cursor: Vec2, tolerance: number): SnapResult | null {
  let nearest: SnapResult | null = null;
  for (const e of entities) {
    const [a, b] = e.pts;
    if (!a) continue;
    const candidates: Vec2[] = [];
    if (b && e.kind === "line") {
      const witness = normalWitness(e.pts, center);
      if (witness && closestOnSegment2D(witness[0], a, b).d <= 1e-7) candidates.push(witness[0]);
    } else if ((e.kind === "arc" || e.kind === "circle") && dist2(a, center) > 1e-8) {
      const arc = sketchArc(e);
      const radius = arc?.radius ?? e.radius ?? 0;
      const angle = Math.atan2(center.y - a.y, center.x - a.x);
      for (const approach of [angle, angle + Math.PI]) {
        if (radius > 0 && (!arc || closestArcAngle(approach, arc.start, arc.end) === approach)) {
          candidates.push(radialPoint(a, radius, approach));
        }
      }
    }
    for (const point of candidates) {
      const distance = Math.hypot(point.x - cursor.x, point.y - cursor.y);
      if (distance >= tolerance || dist2(point, center) < 1e-8) continue;
      tolerance = distance;
      nearest = { p: point, hint: "与投影边相切", symbol: "⏊", guidelines: [], inferred: [{ kind: "tangent", targetEntity: e.id }] };
    }
  }
  return nearest;
}

function sampleEllipsePts(c: Vec2, rx: number, ry: number, rot = 0, n = 64): Vec2[] {
  const out: Vec2[] = [];
  const cs = Math.cos(rot), sn = Math.sin(rot);
  for (let i = 0; i <= n; i++) {
    const a = (i / n) * Math.PI * 2;
    const lx = Math.cos(a) * rx, ly = Math.sin(a) * ry;
    out.push({ x: c.x + lx * cs - ly * sn, y: c.y + lx * sn + ly * cs });
  }
  return out;
}

function computeThreePtRectCorners(p0: Vec2, p1: Vec2, p2: Vec2, fromCenter: boolean, parallelogram: boolean): [Vec2, Vec2, Vec2, Vec2] {
  if (parallelogram) {
    const dx = p2.x - p1.x, dy = p2.y - p1.y;
    return [p0, p1, p2, { x: p0.x + dx, y: p0.y + dy }];
  }
  const dir = { x: p1.x - p0.x, y: p1.y - p0.y };
  const len = Math.hypot(dir.x, dir.y);
  const u = len > 1e-6 ? { x: dir.x / len, y: dir.y / len } : { x: 1, y: 0 };
  const n = { x: -u.y, y: u.x };
  const h = (p2.x - p1.x) * n.x + (p2.y - p1.y) * n.y;
  if (fromCenter) {
    const c = p0;
    const hw = len;
    return [
      { x: c.x - u.x * hw - n.x * h, y: c.y - u.y * hw - n.y * h },
      { x: c.x + u.x * hw - n.x * h, y: c.y + u.y * hw - n.y * h },
      { x: c.x + u.x * hw + n.x * h, y: c.y + u.y * hw + n.y * h },
      { x: c.x - u.x * hw + n.x * h, y: c.y - u.y * hw + n.y * h },
    ];
  }
  return [
    p0,
    p1,
    { x: p1.x + n.x * h, y: p1.y + n.y * h },
    { x: p0.x + n.x * h, y: p0.y + n.y * h },
  ];
}

function computeSlotOutline(a: Vec2, b: Vec2, width: number): Vec2[] {
  const dx = b.x - a.x, dy = b.y - a.y;
  const len = Math.hypot(dx, dy);
  if (len < 1e-6) return sampleCirclePts(a, width / 2);
  const r = width / 2;
  const ang = Math.atan2(dy, dx);
  const out: Vec2[] = [];
  for (let i = 0; i <= 16; i++) {
    const th = ang - Math.PI / 2 + (i / 16) * Math.PI;
    out.push({ x: b.x + Math.cos(th) * r, y: b.y + Math.sin(th) * r });
  }
  for (let i = 0; i <= 16; i++) {
    const th = ang + Math.PI / 2 + (i / 16) * Math.PI;
    out.push({ x: a.x + Math.cos(th) * r, y: a.y + Math.sin(th) * r });
  }
  out.push(out[0]!);
  return out;
}

function solveTangentArc(start: Vec2, startDir: Vec2, end: Vec2): { center: Vec2; ccw: boolean } | null {
  const dx = end.x - start.x, dy = end.y - start.y;
  const chordSq = dx * dx + dy * dy;
  if (chordSq < 1e-6) return null;
  const t = normalize2D(startDir);
  if (!t) return null;
  // Center lies on perpendicular through start AND perpendicular bisector of (start, end):
  // center = start + s * n, where (start + s*n - end)^2 = s^2 => s = |end-start|^2 / (2 * dot(end-start, n))
  const n = { x: -t.y, y: t.x };
  const denom = 2 * (dx * n.x + dy * n.y);
  if (Math.abs(denom) < 1e-5) return null;
  const s = chordSq / denom;
  const center = { x: start.x + n.x * s, y: start.y + n.y * s };
  // Determine CCW vs CW so start tangent matches +startDir
  const rVec = { x: start.x - center.x, y: start.y - center.y };
  const ccwTan = { x: -rVec.y, y: rVec.x };
  const ccw = ccwTan.x * t.x + ccwTan.y * t.y >= 0;
  return { center, ccw };
}

function tangentAtArcEnd(center: Vec2, end: Vec2, ccw: boolean): Vec2 | null {
  const rx = end.x - center.x, ry = end.y - center.y;
  const t = ccw ? { x: -ry, y: rx } : { x: ry, y: -rx };
  return normalize2D(t);
}

function computeArcFrom3Pts(p0: Vec2, p1: Vec2, p2: Vec2): { center: Vec2; radius: number; ccw: boolean } | null {
  const d = 2 * (p0.x * (p1.y - p2.y) + p1.x * (p2.y - p0.y) + p2.x * (p0.y - p1.y));
  if (Math.abs(d) < 1e-6) return null;
  const p0s = p0.x * p0.x + p0.y * p0.y;
  const p1s = p1.x * p1.x + p1.y * p1.y;
  const p2s = p2.x * p2.x + p2.y * p2.y;
  const cx = (p0s * (p1.y - p2.y) + p1s * (p2.y - p0.y) + p2s * (p0.y - p1.y)) / d;
  const cy = (p0s * (p2.x - p1.x) + p1s * (p0.x - p2.x) + p2s * (p1.x - p0.x)) / d;
  const center = { x: cx, y: cy };
  const radius = Math.hypot(p0.x - cx, p0.y - cy);
  const ccw = (p1.x - p0.x) * (p2.y - p0.y) - (p1.y - p0.y) * (p2.x - p0.x) > 0;
  return { center, radius, ccw };
}

function pointPairDimSpec(
  a: { entity: string; point: number; pt: Vec2 },
  b: { entity: string; point: number; pt: Vec2 },
  cursor: Vec2,
  lock: "auto" | "aligned" | "horizontal" | "vertical",
): DimSpec | null {
  let dir = lock;
  if (dir === "auto") {
    const minX = Math.min(a.pt.x, b.pt.x), maxX = Math.max(a.pt.x, b.pt.x);
    const minY = Math.min(a.pt.y, b.pt.y), maxY = Math.max(a.pt.y, b.pt.y);
    if (cursor.x < minX - 1 || cursor.x > maxX + 1) dir = "vertical";
    else if (cursor.y < minY - 1 || cursor.y > maxY + 1) dir = "horizontal";
    else dir = "aligned";
  }
  const value =
    dir === "horizontal" ? Math.abs(b.pt.x - a.pt.x)
    : dir === "vertical" ? Math.abs(b.pt.y - a.pt.y)
    : Math.hypot(b.pt.x - a.pt.x, b.pt.y - a.pt.y);
  if (value < 1e-6) return null;
  return {
    kind: "distance",
    refs: [],
    a: { entity: a.entity, point: a.point },
    b: { entity: b.entity, point: b.point },
    dir,
    value,
    label: `${round2(value)}`,
    witnessA: a.pt,
    witnessB: b.pt,
  };
}

function resolveTargetPoint(sk: SketchView, t: DimTarget): { entity: string; point: number; pt: Vec2 } | null {
  if (t.kind === "origin") return { entity: "", point: 0, pt: { x: 0, y: 0 } };
  if (t.kind === "point") return { entity: t.entity, point: t.point, pt: t.pt };
  const e = entitiesOf(sk).find((x) => x.id === t.entity);
  if (!e || !e.pts[0]) return null;
  if (e.kind === "point" || e.kind === "circle" || e.kind === "arc") {
    return { entity: e.id, point: 0, pt: e.pts[0] };
  }
  return null;
}

function sameDimTarget(a: DimTarget, b: DimTarget): boolean {
  if (a.kind !== b.kind) return false;
  if (a.kind === "origin") return true;
  if (a.kind === "point" && b.kind === "point") return a.entity === b.entity && a.point === b.point;
  if (a.kind === "entity" && b.kind === "entity") return a.entity === b.entity;
  return false;
}

function distanceWitness(sk: SketchView, c: Constraint): [Vec2, Vec2] | null {
  const find = (id: string) => entitiesOf(sk).find((e) => e.id === id);
  const point = (ref: Constraint["a"]) => ref.entity ? find(ref.entity)?.pts[ref.point] : { x: 0, y: 0 };
  const a = point(c.a), b = point(c.b);
  if (!a || !b) return null;
  if (!c.refs?.length || (c.a.entity && c.b.entity)) return [a, b];
  const base = find(c.refs[0]!);
  const other = c.refs.length > 1 ? find(c.refs[1]!)?.pts[0] : a;
  return base && other ? normalWitness(base.pts, other) : null;
}

export function computeConstraintDimGeometry(sk: SketchView, c: Constraint): { a: Vec2; b: Vec2 }[] | null {
  const ents = entitiesOf(sk);
  const find = (id: string) => ents.find((x) => x.id === id);

  if (c.kind === "diameter" || c.kind === "radius" || c.kind === "arcLength") {
    const e = find(c.refs?.[0] ?? "");
    if (!e || !e.pts[0]) return null;
    const ctr = e.pts[0];
    const arc = sketchArc(e);
    const r = arc?.radius ?? e.radius ?? (c.dir === "ry" ? e.ry : e.rx) ?? 0;
    const labelPos = c.pos && (c.pos.x !== 0 || c.pos.y !== 0) ? c.pos : radialLabelAnchor(e);
    if (!labelPos || r <= 0) return null;
    const offset = Math.hypot(labelPos.x - ctr.x, labelPos.y - ctr.y);
    const angle = offset > 1e-9 ? Math.atan2(labelPos.y - ctr.y, labelPos.x - ctr.x)
      : arc ? (arc.start + arc.end) / 2 : Math.PI / 4;
    const hitAngle = arc ? closestArcAngle(angle, arc.start, arc.end) : angle;
    const onRim = radialPoint(ctr, r, hitAngle);
    if (c.kind === "arcLength") {
      if (!arc) return null;
      const rd = offset > 1e-9 ? offset : r * 1.2;
      const start = radialPoint(ctr, rd, arc.start);
      const end = radialPoint(ctr, rd, arc.end);
      const out = [
        { a: radialPoint(ctr, r, arc.start), b: start },
        { a: radialPoint(ctr, r, arc.end), b: end },
      ];
      const segments = 48;
      let prev = start;
      for (let i = 1; i <= segments; i++) {
        const next = radialPoint(ctr, rd, arc.start + (arc.end - arc.start) * i / segments);
        out.push({ a: prev, b: next });
        prev = next;
      }
      if (hitAngle !== angle) out.push({ a: radialPoint(ctr, rd, hitAngle), b: labelPos });
      return out;
    }
    const out = [{ a: c.kind === "diameter" ? radialPoint(ctr, r, hitAngle + Math.PI) : ctr, b: onRim }];
    if (offset > r || hitAngle !== angle) out.push({ a: onRim, b: labelPos });
    return out;
  }

  if (c.kind === "distance") {
    const ends = distanceWitness(sk, c);
    if (!ends) return null;
    const [pa, pb] = ends;
    const mid = { x: (pa.x + pb.x) / 2, y: (pa.y + pb.y) / 2 };
    const pos = c.pos && (c.pos.x !== 0 || c.pos.y !== 0) ? c.pos : { x: mid.x, y: mid.y + 8 };

    if (c.dir === "horizontal") {
      const da = { x: pa.x, y: pos.y };
      const db = { x: pb.x, y: pos.y };
      return [{ a: pa, b: da }, { a: pb, b: db }, { a: da, b: db }];
    }
    if (c.dir === "vertical") {
      const da = { x: pos.x, y: pa.y };
      const db = { x: pos.x, y: pb.y };
      return [{ a: pa, b: da }, { a: pb, b: db }, { a: da, b: db }];
    }
    const dir = normalize2D({ x: pb.x - pa.x, y: pb.y - pa.y }) ?? { x: 1, y: 0 };
    const perp = { x: -dir.y, y: dir.x };
    const off = (pos.x - pa.x) * perp.x + (pos.y - pa.y) * perp.y;
    const da = { x: pa.x + perp.x * off, y: pa.y + perp.y * off };
    const db = { x: pb.x + perp.x * off, y: pb.y + perp.y * off };
    return [{ a: pa, b: da }, { a: pb, b: db }, { a: da, b: db }];
  }

  if (c.kind === "angle") {
    const e1 = find(c.refs?.[0] ?? ""), e2 = find(c.refs?.[1] ?? "");
    if (!e1 || !e2 || e1.pts.length < 2 || e2.pts.length < 2) return null;
    const pos = c.pos && (c.pos.x !== 0 || c.pos.y !== 0) ? c.pos : e1.pts[0]!;
    return [{ a: e1.pts[0]!, b: pos }, { a: e2.pts[0]!, b: pos }];
  }
  return null;
}

function relationBadgeMeta(c: Constraint): { symbol: string; title: string } | null {
  const map: Record<string, { symbol: string; title: string }> = {
    horizontal: { symbol: "H", title: "水平" },
    vertical: { symbol: "V", title: "竖直" },
    parallel: { symbol: "∥", title: "平行" },
    perpendicular: { symbol: "⊥", title: "垂直" },
    tangent: { symbol: "◔", title: "相切" },
    concentric: { symbol: "◎", title: "同心" },
    equal: { symbol: "=", title: "相等" },
    equalRadius: { symbol: "=", title: "等半径" },
    midpoint: { symbol: "┼", title: "中点" },
    pointOnLine: { symbol: "⏀", title: "点在线上" },
    pointOnCircle: { symbol: "◔", title: "点在圆上" },
    symmetric: { symbol: "↔", title: "对称" },
    fixed: { symbol: "⚓", title: "固定" },
    collinear: { symbol: "═", title: "共线" },
  };
  return map[c.kind] ?? null;
}

function relationAnchor(sk: SketchView, c: Constraint): Vec2 | null {
  const ents = entitiesOf(sk);
  const find = (id: string) => ents.find((x) => x.id === id);
  if (c.a.entity) {
    const ea = find(c.a.entity);
    if (ea?.pts[c.a.point]) return ea.pts[c.a.point]!;
  }
  const ref = find(c.refs?.[0] ?? "");
  if (!ref || ref.pts.length === 0) return null;
  if (ref.pts.length >= 2) {
    return { x: (ref.pts[0]!.x + ref.pts[1]!.x) / 2, y: (ref.pts[0]!.y + ref.pts[1]!.y) / 2 };
  }
  return ref.pts[0]!;
}

/** Anchor in sketch coordinates where a dimension's label is drawn. */
function radialLabelAnchor(e: Entity): Vec2 | null {
  const center = e.pts[0];
  if (!center) return null;
  const arc = sketchArc(e);
  return arc ? radialPoint(center, arc.radius * 1.2, (arc.start + arc.end) / 2)
    : radialPoint(center, (e.radius ?? e.rx ?? 0) * 1.2, Math.PI / 4);
}

export function dimensionAnchor(sk: SketchView, c: Constraint): Vec2 | null {
  const e = (id: string) => entitiesOf(sk).find((x) => x.id === id);
  if (c.kind === "diameter" || c.kind === "radius" || c.kind === "arcLength") {
    const target = e(c.refs?.[0] ?? "");
    return target ? radialLabelAnchor(target) : null;
  }
  if (c.kind === "distance") {
    const ends = distanceWitness(sk, c);
    if (!ends) return null;
    const [pa, pb] = ends;
    return { x: (pa.x + pb.x) / 2, y: (pa.y + pb.y) / 2 };
  }
  if (c.kind === "angle") {
    const a = e(c.refs?.[0] ?? "");
    if (!a) return null;
    return a.pts[0] ?? null;
  }
  return null;
}

export function dimensionText(c: Constraint): string {
  return formatSketchDimension(c.kind, c.value ?? 0);
}

export function isSketchDimensionKind(kind: string): boolean {
  return kind === "distance" || kind === "angle" || arcDimensionKinds.some((arcKind) => arcKind === kind);
}

function formatSketchDimension(kind: string, v: number): string {
  if (kind === "diameter") return `⌀${round2(v)}`;
  if (kind === "radius") return `R${round2(v)}`;
  if (kind === "arcLength") return `⌒${round2(v)}`;
  if (kind === "angle") return `${round2(v)}°`;
  return `${round2(v)}`;
}

function togglePoint(list: { entity: string; point: number }[], p: { entity: string; point: number }) {
  const exists = list.some((x) => x.entity === p.entity && x.point === p.point);
  return exists ? list.filter((x) => !(x.entity === p.entity && x.point === p.point)) : [...list, p];
}

function normalize2D(v: Vec2): Vec2 | null {
  const l = Math.hypot(v.x, v.y);
  return l > 1e-9 ? { x: v.x / l, y: v.y / l } : null;
}

function adaptiveGridStep(worldPerPx: number): number {
  const targetWorld = worldPerPx * 12;
  const pow = Math.pow(10, Math.floor(Math.log10(Math.max(1e-4, targetWorld))));
  if (targetWorld / pow < 2) return pow;
  if (targetWorld / pow < 5) return pow * 2;
  return pow * 5;
}

function closestOnSegment2D(p: Vec2, a: Vec2, b: Vec2): { pt: Vec2; d: number } {
  const dx = b.x - a.x, dy = b.y - a.y;
  const len = dx * dx + dy * dy;
  if (len < 1e-9) return { pt: a, d: Math.hypot(p.x - a.x, p.y - a.y) };
  const t = Math.max(0, Math.min(1, ((p.x - a.x) * dx + (p.y - a.y) * dy) / len));
  const pt = { x: a.x + t * dx, y: a.y + t * dy };
  return { pt, d: Math.hypot(p.x - pt.x, p.y - pt.y) };
}

function segmentIntersection2D(a0: Vec2, a1: Vec2, b0: Vec2, b1: Vec2): Vec2 | null {
  const dax = a1.x - a0.x, day = a1.y - a0.y;
  const dbx = b1.x - b0.x, dby = b1.y - b0.y;
  const denom = dax * dby - day * dbx;
  if (Math.abs(denom) < 1e-9) return null;
  const dx = b0.x - a0.x, dy = b0.y - a0.y;
  const t = (dx * dby - dy * dbx) / denom;
  const u = (dx * day - dy * dax) / denom;
  if (t > 1e-4 && t < 1 - 1e-4 && u > 1e-4 && u < 1 - 1e-4) {
    return { x: a0.x + t * dax, y: a0.y + t * day };
  }
  return null;
}

function dist2(a: Vec2, b: Vec2) {
  return (a.x - b.x) ** 2 + (a.y - b.y) ** 2;
}

function pointSegDist(p: { x: number; y: number }, a: { x: number; y: number }, b: { x: number; y: number }) {
  const dx = b.x - a.x, dy = b.y - a.y;
  const len = dx * dx + dy * dy;
  if (len < 1e-9) return Math.hypot(p.x - a.x, p.y - a.y);
  const t = Math.max(0, Math.min(1, ((p.x - a.x) * dx + (p.y - a.y) * dy) / len));
  return Math.hypot(p.x - (a.x + t * dx), p.y - (a.y + t * dy));
}

export function segDist(p: Vec2, a: Vec2, b: Vec2) {
  return pointSegDist(p, a, b);
}

export function toRelationInputs(inferred: InferredConstraintSpec[]): RelationInput[] {
  const out: RelationInput[] = [];
  for (const r of inferred) {
    if (r.kind === "pointOnNewCircle" && r.targetEntity !== undefined) {
      out.push({
        kind: "pointOnCircle", refs: ["__new__"],
        a: { entity: r.targetEntity, point: r.targetPoint ?? 0 }, b: { entity: "", point: 0 },
      });
    } else if (r.kind === "coincident" && r.targetEntity !== undefined) {
      out.push({
        kind: "coincident",
        refs: ["__new__", r.targetEntity],
        a: { entity: "__new__", point: r.selfPoint ?? 0 },
        b: { entity: r.targetEntity, point: r.targetPoint ?? 0 },
      });
    } else if (r.kind === "horizontal" || r.kind === "vertical") {
      out.push({
        kind: r.kind,
        refs: ["__new__"],
        a: { entity: "__new__", point: 0 },
        b: { entity: "__new__", point: 1 },
      });
    } else if (r.kind === "midpoint" || r.kind === "pointOnLine" || r.kind === "pointOnCircle") {
      if (r.targetEntity) {
        out.push({
          kind: r.kind,
          refs: [r.targetEntity],
          a: { entity: "__new__", point: r.selfPoint ?? 0 },
          b: { entity: r.targetEntity, point: 0 },
        });
      }
    } else if (r.kind === "fixed") {
      out.push({
        kind: "fixed",
        refs: [],
        a: { entity: "__new__", point: r.selfPoint ?? 0 },
        b: { entity: "", point: 0 },
      });
    } else if (r.kind === "perpendicular" || r.kind === "parallel" || r.kind === "tangent") {
      if (r.targetEntity) {
        out.push({
          kind: r.kind,
          refs: ["__new__", r.targetEntity],
          a: { entity: "__new__", point: 0 },
          b: { entity: r.targetEntity, point: 0 },
        });
      }
    }
  }
  return out;
}

export function round2(v: number) {
  return Math.abs(v) < 0.1 ? Number(v.toPrecision(7)) : Math.round(v * 100) / 100;
}

function round3(v: number) {
  return Math.abs(v) < 0.01 ? Number(v.toPrecision(7)) : Math.round(v * 1000) / 1000;
}
