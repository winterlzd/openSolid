import { Vector3 } from "three";
import { t } from "./i18n";
import { diskPairPreview } from "./sketch_disks";
import { arcAngles, closestArcAngle, curveIntersections, isSnapLine, onSweep, quickSnapNames, radialPoint,
  sketchArc, tangentContacts, type QuickSnap } from "./sketch_snaps";
import { ArcTransition, ArcSweep, ArcIntent, squareCorner, squareThird, type SketchPointer } from "./sketch_input";
import { SketchSize, sizeFields, orientedLine, type LineSettings } from "./sketch_size";
import { sketchPreferences } from "./settings";
import { SketchIndex, pickWindow } from "./sketch_index";
import { sampleSpline } from "./spline";
import { SketchLines } from "./sketch_lines";
import { pickSketchCorner, normalWitness } from "./sketch_corner";
import type { DimensionInput, SketchMoveInput, SketchAnchor, SketchCornerInput, SketchCornerPreview, SketchView, Entity, Vec2, Vec3, Constraint, RelationInput, EdgeRef, FaceRef } from "./mygo";
import { constraintsOf, entitiesOf } from "./doc";
import { relationLabel } from "./relation_icons";
import {
  Viewport,
  type LabelSpec,
  type RelationGlyphSpec,
  type SelectionItem,
  type SketchViewEx,
  type ViewportPick,
} from "./viewport";
import { sampleSketchEllipse } from "./sketch_ellipse";
import { sampleAdvanced2DEntity, sampleParabola2D, sampleConic2D, samplePartialEllipse2D } from "./sketch3d"; // port-sketch3d

export type Tool =
  | "select"
  | "line"
  | "centerline"
  | "midpointLine"
  | "circle"
  | "perimeterCircle"
  | "lens"
  | "crescent"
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
  modelEdge?: EdgeRef;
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

type SketchPick = { entity: Entity; point?: number; d: number } | { entity: null; point: 0; d: number };
type CurvePick = { entity: Entity; d: number; segment?: readonly [Vec2, Vec2] };

type ChainLink = { id?: string; start: number; end: number };

type EntityOptions = {
  dimensions?: string[];
  mode?: string; square?: boolean; anchors?: SketchAnchor[]; sides?: number; inscribed?: boolean;
  docId?: string; sketchId?: string;
  radius?: number; rx?: number; ry?: number; rotation?: number;
  construction?: boolean; cw?: boolean; ccw?: boolean; closed?: boolean;
  rho?: number; startAngle?: number; endAngle?: number; width?: number; // port-sketch3d
};

export interface SketchHost {
  lengthUnit?(): { label: string; mm: number };
  addEntity(
    kind: string,
    pts: Vec2[],
    extra?: EntityOptions,
  ): Promise<void>;
  addDimension(
    kind: string,
    refs: string[],
    a: { entity: string; point: number },
    b: { entity: string; point: number },
    value: number,
    dir: string,
    pos: Vec2,
    model?: Pick<DimensionInput, "modelRefs" | "reference" | "docId" | "sketchId" | "ifRevision">,
  ): Promise<void>;
  previewDrag(input: SketchMoveInput): Promise<SketchView>;
  showDragPreview(sketch: SketchView | null): void;
  commitDrag(input: SketchMoveInput): Promise<void>;
  askNumber(title: string, label: string, initial: number): Promise<number | null>;

  // Wave 2 optional rich callbacks (fallback gracefully when Wave 1 main.ts is used)
  addEntityWithRelations?(
    kind: string,
    pts: Vec2[],
    extra: EntityOptions,
    inferred: InferredConstraintSpec[],
  ): Promise<string | void>;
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
  onSelectionChange?(items: SelectionItem[], additive?: boolean): void;
  onBlankSelectionDown?(): void;
  onHoverChange?(entityId: string | null, pointRef: { entity: string; point: number } | null): void;
  onCursorInfo?(info: { hint: string; symbol: string; pos: Vec2 | null; readout: string }): void;
  onToolChange?(tool: Tool): void;
  onQuickSnapChange?(mode: QuickSnap | null, locked: boolean): void;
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
  modelKind?: "edge" | "vertex";
}

type DimTarget = (
  | { kind: "origin"; pt: Vec2 }
  | { kind: "point"; entity: string; point: number; pt: Vec2 }
  | { kind: "entity"; entity: string }
) & { model?: { shape: Entity; edge: EdgeRef } };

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
  base?: Pick<SketchMoveInput, "docId" | "sketchId" | "revision">;
  target?: SnapResult;
  circleCenter?: Vec2;
  moved: boolean;
  queued?: boolean;
  bypassSnap?: boolean;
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
  slotFixedWidth = false;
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
  private readonly sizeInput = new SketchSize();
  private lineSettings: LineSettings = {};

  setLineSettings(opts:LineSettings) {
    this.lineSettings = {...opts};
    this.resetInputSize();
  }
  private pending: Vec2[] = [];
  private cursor: Vec2 | null = null;
  private cursorScreen: { x: number; y: number } = { x: 0, y: 0 };
  private lastSnap: SnapResult | null = null;

  private readonly preview = new SketchLines(18, 0.94);
  private readonly annotations = new SketchLines(9, 0.9);
  private readonly mobility = new SketchLines(9, 0.9);

  // Click-drag vs click-click & line->tangent arc state
  private pressState: { x: number; y: number; dragged: boolean } | null = null;
  private readonly transition = new ArcTransition();
  private readonly arcIntent = new ArcIntent();
  private readonly sweep = new ArcSweep();
  private firstLink: ChainLink | null = null;
  private lastLink: ChainLink | null = null;
  private editTail: Promise<void> | null = null;
  private editSession = 0;
  private lastPointer: SketchPointer | null = null;
  private startInferred: InferredConstraintSpec[] = [];
  private pendingSnaps: InferredConstraintSpec[][] = [];
  private lastSegmentDir: Vec2 | null = null;
  private chainStart: Vec2 | null = null;
  private tangentArcMode = false;


  // Only intermediate moves can be coalesced. Each press owns its final update.
  private dragging: DragState | null = null;

  // Smart dimension state
  private dimPending: DimTarget | null = null;
  private dimSecond: DimTarget | null = null;
  private editingDimension: Vec2 | null = null;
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
  private mirrorDraft: { pick: "sources" | "axis"; axisId: string; busy: boolean } | null = null;

  private snapHint = "";
  private snapSymbol = "";
  private lastClickAt = 0;
  private lastClick: Vec2 | null = null;

  constructor(vp: Viewport, host: SketchHost) {
    this.vp = vp;
    this.host = host;
    vp.scene.add(this.annotations, this.mobility, this.preview);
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
    const pts = items.flatMap(i => i.kind === "sketchPoint" && i.entityId && i.pointIndex !== undefined
      ? [{entity:i.entityId,point:i.pointIndex}] : []);
    const joined = additive ? [...this.selectedPoints,...pts] : pts;
    this.selectedDimId = this.selectedRelId = null;
    this.selection = additive ? [...new Set([...this.selection,...ids])] : ids;
    this.selectedPoints = [...new Map(joined.map(p => [p.entity+":"+p.point,p])).values()];
    this.syncViewportSelection();
  }

  selectSegments(ids: string[], additive = false) {
    this.selectedRelId = this.selectedDimId = null;
    this.selection = additive ? [...new Set([...this.selection, ...ids])] : ids;
    this.selectedPoints = [];
    this.syncViewportSelection();
  }

  quickSnap: QuickSnap | null = null;
  quickSnapLocked = false;

  get canQuickSnap() {
    return !["select","dimension","trim","split","extend","offset","convert","mirror","fillet","chamfer"].includes(this.tool);
  }

  setQuickSnap(mode: QuickSnap | null, locked = false) {
    if (mode && !this.canQuickSnap) return;
    this.quickSnap = mode;
    this.quickSnapLocked = !!mode && locked;
    this.host.onQuickSnapChange?.(mode,this.quickSnapLocked);
    if (this.lastPointer?.sketch) this.setCursor(this.lastPointer.sketch,this.currentSketch,this.lastPointer);
  }

  private resetQuickSnap() {
    if (!this.quickSnap) return;
    this.quickSnap = null;
    this.quickSnapLocked = false;
    this.host.onQuickSnapChange?.(null,false);
  }

  private lastTool: Tool | null = null;

  repeatLastTool(): boolean {
    if (!this.currentSketch || !this.lastTool || this.tool !== "select" || this.dragging) return false;
    this.setTool(this.lastTool);
    return true;
  }

  setTool(tool: Tool) {
    this.sizeInput.reset();
    if (tool !== "select") this.lastTool = tool;
    if (this.tool !== tool) this.resetQuickSnap();
    this.tool = tool;
    this.pending = [];
    this.pendingSnaps = [];
    this.startInferred = [];
    this.pressState = null;
    this.lastSegmentDir = null;
    this.chainStart = null;
    this.tangentArcMode = tool === "tangentArc";
    this.firstLink = this.lastLink = null;
    this.transition.reset();
    this.arcIntent.reset();
    this.lastClick = null;
    this.editingDimension = null;
    this.dimPending = null;
    this.dimSecond = null;
    this.dimDirLock = "auto";
    this.trimActive = false;
    this.trimTrail = [];
    this.resetCorner();
    this.mirrorDraft = null;
    if (tool === "mirror") {
      const points = this.currentSketch ? this.index(this.currentSketch).byId : undefined;
      this.selection = [...new Set([...this.selection, ...this.selectedPoints
        .filter(p => points?.get(p.entity)?.kind === "point").map(p => p.entity)])];
      this.selectedPoints = [];
      this.selectedDimId = this.selectedRelId = null;
      this.mirrorDraft = { pick: this.selection.length ? "axis" : "sources", axisId: "", busy: false };
      this.syncViewportSelection();
    }
    this.hoverEntity = null;
    this.hoverPoint = null;
    this.vp.setHighlightSketchEntities(this.selection, null);
    this.host.onHoverChange?.(null, null);
    this.drawMobility(this.currentSketch);
    this.clearCursorSnap();
    this.renderPreview(this.currentSketch);
    this.host.onToolChange?.(tool);
  }

  get mirrorState() {
    const draft = this.mirrorDraft;
    if (!draft) return null;
    const count = this.selection.length;
    return { ...draft, count, canConfirm: !!draft.axisId && count > 0 && !draft.busy };
  }

  setMirrorPick(pick: "sources" | "axis") {
    if (!this.mirrorDraft || this.mirrorDraft.busy) return;
    this.mirrorDraft.pick = pick;
    this.syncViewportSelection();
  }

  async confirmMirror() {
    const draft = this.mirrorDraft;
    if (!draft || !this.mirrorState?.canConfirm || !this.host.mirrorEntities) return;
    draft.busy = true;
    this.syncViewportSelection();
    try {
      await this.host.mirrorEntities([...this.selection], draft.axisId, true);
      if (this.mirrorDraft === draft) this.setTool("select");
    } catch (error) {
      if (this.mirrorDraft === draft) {
        draft.busy = false;
        this.syncViewportSelection();
        this.host.reportError(error);
      }
    }
  }

  cancelMirror() {
    if (this.mirrorDraft && !this.mirrorDraft.busy) this.setTool("select");
  }

  setConstruction(v: boolean) {
    this.construction = v;
  }

  get hasChain() {
    return !!this.pending.length && (this.tool === "line" || this.tool === "centerline" || this.tool === "spline");
  }

  toggleTangentArc() {
    if (this.tool !== "line" || !this.lastSegmentDir) return false;
    this.sizeInput.reset();
    this.tangentArcMode = !this.tangentArcMode;
    this.transition.reset();
    if (this.lastPointer) this.setCursor(this.lastPointer.sketch, this.currentSketch, this.lastPointer);
    return true;
  }

  finishPerimeterCircle(x:number,y:number) {
    if (this.tool!=="perimeterCircle" || this.pending.length!==2 || !this.currentSketch) return false;
    const p = this.vp.sketchPoint(x,y);
    if (!p) return false;
    this.click(this.currentSketch,this.placement(this.currentSketch,p,this.lastPointer ?? {}),false);
    return true;
  }

  endChain() {
    if (this.tool === "spline" && this.pending.length >= 2) {
      this.commitEntity("spline", this.pending.slice(), { construction:this.construction, closed:false }, []);
    }
    this.clearPending();
  }

  // Esc releases the drawing tool. Double-click and End Chain keep it armed.
  handleEscape(): boolean {
    if (this.mirrorDraft) {
      this.cancelMirror();
      return true;
    }
    if (this.dragging) {
      void this.cancelPointer();
      return true;
    }
    if (this.hasChain) {
      this.endChain();
      this.setTool("select");
      return true;
    }
    if (this.dimPending || this.trimActive || this.filletFirstEntity) {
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
    this.sizeInput.reset();
    this.pending = [];
    this.pendingSnaps = [];
    this.startInferred = [];
    this.pressState = null;
    this.lastSegmentDir = null;
    this.chainStart = null;
    this.tangentArcMode = this.tool === "tangentArc";
    this.firstLink = this.lastLink = null;
    this.transition.reset();
    this.arcIntent.reset();
    this.lastClick = null;
    this.editingDimension = null;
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
      this.lastTool = null;
      this.resetQuickSnap();
      this.cachedIndex = null;
      this.editSession++;
      this.lastPointer = null;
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
      if (this.mirrorDraft) this.setTool("select");
    } else if (this.mirrorDraft) {
      const { byId } = this.index(sk);
      this.selection = this.selection.filter(id => byId.has(id));
      if (!byId.has(this.mirrorDraft.axisId)) this.mirrorDraft.axisId = "";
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

  private dimensionPixel = 0;

  /** Updates both 3D dimension witness lines + clickable relation glyphs. */
  syncAnnotations(sk: SketchViewEx | null) {
    if (!sk) {
      this.annotations.dispose();
      this.mobility.dispose();
      this.vp.setRelationGlyphs([]);
      return;
    }

    this.drawDimensionLines(sk);
    const find = (id: string) => this.index(sk).byId.get(id);
    this.drawMobility(sk);

    const glyphs: RelationGlyphSpec[] = [];
    const pointOffsets = new Map<string, number>();
    for (const c of constraintsOf(sk)) {
      if (isSketchDimensionKind(c.kind)) continue;
      const pos2 = relationAnchor(c, find);
      if (!pos2) continue;
      const key = `${Math.round(pos2.x)},${Math.round(pos2.y)}`;
      const slot = pointOffsets.get(key) ?? 0;
      pointOffsets.set(key, slot + 1);
      glyphs.push({
        slot,
        id: c.id,
        kind: c.kind,
        title: relationBadgeTitle(c),
        pos: this.vp.toWorld(sk, pos2),
        conflicting: sk.conflictingIds?.includes(c.id),
        selected: this.selectedRelId === c.id,
      });
    }
    this.vp.setRelationGlyphs(glyphs);
    this.vp.invalidate();
  }

  private drawDimensionLines(sk: SketchViewEx) {
    this.annotations.begin();
    this.dimensionPixel = this.worldPerPixel(sk);
    // Build 3D dimension extension lines, dimension line & arrowheads
    const segs: number[] = [];
    const selSegs: number[] = [];
    const conflictSegs: number[] = [];
    const find = (id: string) => this.index(sk).byId.get(id);

    for (const c of constraintsOf(sk)) {
      if (!isSketchDimensionKind(c.kind)) continue;
      const geom = computeConstraintDimGeometry(sk, c, find, this.dimensionPixel);
      if (!geom) continue;
      const target =
        sk.conflictingIds?.includes(c.id) ? conflictSegs : this.selectedDimId === c.id ? selSegs : segs;
      for (const s of geom) {
        const w0 = this.vp.toWorld(sk, s.a);
        const w1 = this.vp.toWorld(sk, s.b);
        target.push(w0.x, w0.y, w0.z, w1.x, w1.y, w1.z);
      }
    }

    this.annotations.draw(segs, "#2664a8", 1.25);
    this.annotations.draw(selSegs, "#00a8e8", 2);
    this.annotations.draw(conflictSegs, "#d93025", 1.8);
  }

  refreshOverlayScale() {
    const sk = this.currentSketch;
    if (!sk || this.dragging?.moved) return;
    if (this.mobility.active) this.drawMobility(sk);
    if (this.annotations.active && Math.abs(this.worldPerPixel(sk) - this.dimensionPixel) > this.dimensionPixel * 0.02) {
      this.drawDimensionLines(sk);
    }
    if (!this.dimPending) return;
    const p = this.lastPointer;
    if (p?.sketch && !this.editingDimension) {
      // Zoom and pan can change the suggested direction without a mousemove.
      const point = this.vp.sketchPoint(p.x, p.y);
      this.lastPointer = { ...p, sketch: point };
      this.setCursor(point, sk, p);
    } else {
      this.renderPreview(sk);
    }
  }

  // Show local instantaneous directions. Several handles can share a DOF.
  // Selection and zoom only update this layer, leaving dimension labels intact.
  private drawMobility(sk: SketchView | null) {
    this.mobility.begin();
    if (!sk?.solved || !sk.mobility?.length || this.tool !== "select") return;
    const focus = new Set([...this.selection, ...this.selectedPoints.map(p => p.entity)]);
    if (this.dragging) focus.add(this.dragging.entity);
    const lines: number[] = [], seen = new Set<string>();
    const unit = this.worldPerPixel(sk);
    const arrow = (p:Vec2,x:number,y:number) => {
      const key = [p.x/unit,p.y/unit,x*10,y*10].map(Math.round).join("/");
      if (seen.has(key)) return;
      seen.add(key);
      const point = (along:number, across:number) => this.vp.toWorld(sk, {
        x:p.x+unit*(x*along-y*across), y:p.y+unit*(y*along+x*across),
      });
      for (const sign of [-1,1]) {
        const tip = point(13*sign,0);
        for (const tail of [point(4*sign,0),point(10*sign,2),point(10*sign,-2)])
          lines.push(tail.x,tail.y,tail.z,tip.x,tip.y,tip.z);
      }
    };
    for (const m of sk.mobility) {
      if (seen.size >= 80) break;
      if (focus.size && !focus.has(m.entity)) continue;
      const e = this.index(sk).byId.get(m.entity);
      if (!e) continue;
      const p = e.pts[m.point];
      if (p) {
        if (m.direction) arrow(p,m.direction.x,m.direction.y);
        else {
          if (m.axes.includes("x")) arrow(p,1,0);
          if (m.axes.includes("y")) arrow(p,0,1);
        }
      } else if (e.pts[0]) {
        const a = (e.rotation??0)+(m.axes==="ry"?Math.PI/2:0);
        const x = Math.cos(a), y = Math.sin(a), r = m.axes==="ry"?e.ry:e.rx??e.radius;
        if (r) {
          const rim = {x:e.pts[0].x+x*r,y:e.pts[0].y+y*r};
          if (m.axes==="rotation") arrow(rim,-y,x); else arrow(rim,x,y);
        }
      }
    }
    this.mobility.draw(lines,"#008d83",1.5);
  }

  /** Computes dimension overlay specs for DOM `.lbl.dim` rendering. */
  buildDimensionLabels(sk: SketchViewEx | null): LabelSpec[] {
    if (!sk) return [];
    const out: LabelSpec[] = [];
    const find = (id: string) => this.index(sk).byId.get(id);
    for (const c of constraintsOf(sk)) {
      if (!isSketchDimensionKind(c.kind)) continue;
      const anchor = dimensionAnchor(sk, c, find);
      if (!anchor) continue;
      const pos2 = placedLabel(c) ?? anchor;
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

  private cachedIndex: { source: SketchView["entities"]; index: SketchIndex } | null = null;

  private index(sk: SketchView) {
    if (!this.cachedIndex || this.cachedIndex.source !== sk.entities) {
      this.cachedIndex = { source: sk.entities, index: new SketchIndex(sk,sampleEntity) };
    }
    return this.cachedIndex.index;
  }

  private pickCandidates(sk: SketchView, x: number, y: number, tolerance: number) {
    const index = this.index(sk);
    if (index.all.length <= 12 || !this.vp.sketchPoint) return index.all;
    const box = pickWindow(x,y,tolerance,(x,y) => this.vp.sketchPoint(x,y));
    return box ? index.inBox(box) : index.all;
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
    const filter = this.quickSnap;
    const prefs = sketchPreferences();
    const allow = (kind: QuickSnap) => {
      if (filter) return kind === filter;
      if (kind === "midpoint" || kind === "quadrant" || kind === "intersection" || kind === "tangent") return prefs[kind];
      return true;
    };
    const radius = wpp * prefs.snapRadius / 100;
    const ptTol = radius * 11;
    const index = this.index(sk);
    const entities = index.near(p,ptTol,excludeEntity);
    const edgeTol = radius * 8;
    const alignTol = radius * 7;
    const anchor = this.pending.length > 0 ? this.pending[this.pending.length - 1]! : null;
    const guidelines: SnapGuideline[] = [];
    const inferred: InferredConstraintSpec[] = [];

    if (allow("endpoint") && this.tool === "spline" && this.pending.length >= 3 && dist2(this.pending[0]!, p) < (wpp * 7) ** 2) {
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
        const isCenter = ["circle","arc","ellipse","partial_ellipse"].includes(e.kind) && i === 0;
        if (isCenter ? !allow("center") || (!filter && !this.circleCenterVisible(e.id)) : !allow("endpoint")) continue;
        checkCandidate(pt,isCenter ? "圆心" : e.kind === "point" ? "点" : "端点",isCenter ? "◎" : "●",
          { kind: "coincident", targetEntity: e.id, targetPoint: i });
      }
      const arc = sketchArc(e);
      if (allow("midpoint")) {
        const [a,b] = e.pts;
        const mid = isSnapLine(e) && a && b ? {x:(a.x+b.x)/2,y:(a.y+b.y)/2}
          : arc ? radialPoint(arc.center,arc.radius,(arc.start+arc.end)/2) : null;
        if (mid) checkCandidate(mid,"中点","┼",{ kind:"midpoint", targetEntity:e.id },wpp);
      }
      const center = e.pts[0], r = arc?.radius ?? e.radius;
      if (allow("quadrant") && (arc || e.kind === "circle") && center && r && r > 0) {
        for (const q of [{x:center.x+r,y:center.y},{x:center.x-r,y:center.y},
                         {x:center.x,y:center.y+r},{x:center.x,y:center.y-r}]) {
          if (onSweep(e,q)) checkCandidate(q,"象限点","◆",{kind:"pointOnCircle",targetEntity:e.id},wpp*1.5);
        }
      }
    }

    const isLineLike = this.tool === "line" || this.tool === "centerline" || this.tool === "midpointLine";
    const lineStart = isLineLike && !this.tangentArcMode ? anchor : null;
    const withDirection = (contact: SnapResult): SnapResult => {
      if (!allow("axis") || !lineStart || dist2(lineStart, contact.p) < 1e-4) return contact;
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
        ...contact, alignedStart,
        hint: (horizontal ? "水平 · " : "竖直 · ") + contact.hint,
        symbol: (horizontal ? "H" : "V") + contact.symbol,
        guidelines: [{a: alignedStart, b: contact.p, color: "#d4a615"}],
        inferred: [...contact.inferred, {kind: horizontal ? "horizontal" : "vertical"}],
      };
    };
    const found = bestPt as { p: Vec2; hint: string; symbol: string; d: number; rel: InferredConstraintSpec } | null;
    const model = this.canQuickSnap || excludeEntity ? this.modelSnap(sk, p, filter) : null;
    const originDistance = Math.hypot(p.x, p.y);
    if (model?.modelKind === "vertex") {
      const d = Math.sqrt(dist2(model.p,p));
      if ((!found || d < found.d - 1e-8) && (!allow("endpoint") || d < originDistance - 1e-8)) return withDirection(model);
    }
    if (allow("endpoint") && originDistance < ptTol && !(found && (found.d < originDistance ||
        (found.d <= originDistance+wpp && entities.some(e => e.projection && e.id === found.rel.targetEntity))))) {
      return withDirection({ p: { x: 0, y: 0 }, hint: "原点", symbol: "⌖", guidelines, inferred: [{ kind: "coincident", targetEntity: "" }] });
    }
    if (found) {
      return withDirection({ p: found.p, hint: found.hint, symbol: found.symbol, guidelines, inferred: [found.rel] });
    }

    const projected = entities.filter(e => e.projection);
    if (allow("tangent") && this.tool === "circle" && anchor) {
      const tangent = circleTangent(entities,anchor,p,edgeTol);
      if (tangent) return tangent;
    }
    if (allow("tangent") && lineStart) {
      let best = edgeTol*edgeTol, tangent: SnapResult | null = null;
      for (const e of entities) for (const contact of tangentContacts(lineStart,e)) {
        const d = dist2(contact,p);
        if (d >= best) continue;
        best = d;
        tangent = { p:contact, hint:"相切", symbol:"⏊", guidelines,
          inferred:[{kind:"pointOnCircle",targetEntity:e.id},{kind:"tangent",targetEntity:e.id}] };
      }
      if (tangent) return tangent;
    }
    const projectedCurve = allow("nearest") ? curveSnap(projected,p,edgeTol) : null;

    if (allow("intersection")) {
      // Limit the pair search to actual curves at this pick, never their extensions.
      const nearby = entities.filter(e => isSnapLine(e) ? segDist(p,e.pts[0]!,e.pts[1]!) < ptTol
        : (e.kind === "arc" || e.kind === "circle") && !!curveSnap([e],p,ptTol));
      let closest: SnapResult | null = null, nearest = ptTol*ptTol;
      for (let i=0; i<nearby.length-1 && nearest>0; i++) {
        for (let j=i+1; j<nearby.length && nearest>0; j++) {
          const a = nearby[i]!, b = nearby[j]!;
          for (const ix of curveIntersections(a,b)) {
            const d = dist2(ix,p);
            if (d >= nearest) continue;
            nearest = d;
            closest = { p:ix, hint:"交点", symbol:"×", guidelines,
              inferred:[a,b].map(e => ({kind:isSnapLine(e) ? "pointOnLine" : "pointOnCircle",targetEntity:e.id})) };
          }
        }
      }
      if (closest) return withDirection(closest);
    }
    if (projectedCurve && !lineStart) return projectedCurve;
    if (model?.modelKind === "edge" && !curveSnap(entities,p,edgeTol)) return withDirection(model);

    let snapped = { x: p.x, y: p.y };
    const hints: string[] = [];
    const symbols: string[] = [];

    // 4. H/V/Perpendicular/Parallel inference from active anchor
    if (lineStart && anchor && (!filter || filter === "axis" || filter === "parallel" || filter === "perpendicular")) {
      const dx = snapped.x - anchor.x;
      const dy = snapped.y - anchor.y;
      const len = Math.hypot(dx, dy);
      const angTol = Math.sin((3.5 * Math.PI) / 180);

      if (len > wpp * 4) {
        if (allow("axis") && Math.abs(dy) < Math.abs(dx) && (Math.abs(dy) < alignTol || Math.abs(dy) / len < angTol)) {
          snapped.y = anchor.y;
          hints.push("水平");
          symbols.push("H");
          inferred.push({ kind: "horizontal" });
          const span = Math.max(len * 1.4, wpp * 240);
          guidelines.push({ a: { x: anchor.x - span * 0.25, y: anchor.y }, b: { x: anchor.x + Math.sign(dx || 1) * span, y: anchor.y }, color: "#d4a615" });
        } else if (allow("axis") && Math.abs(dx) < Math.abs(dy) && (Math.abs(dx) < alignTol || Math.abs(dx) / len < angTol)) {
          snapped.x = anchor.x;
          hints.push("竖直");
          symbols.push("V");
          inferred.push({ kind: "vertical" });
          const span = Math.max(len * 1.4, wpp * 240);
          guidelines.push({ a: { x: anchor.x, y: anchor.y - span * 0.25 }, b: { x: anchor.x, y: anchor.y + Math.sign(dy || 1) * span }, color: "#d4a615" });
        } else if (allow("parallel") || allow("perpendicular")) {
          // Do not adopt the first matching slope from a distant (possibly off-screen)
          // line. Prefer the smallest displacement among lines near either endpoint.
          const reach = 42*wpp;
          let error = Math.min(alignTol,angTol*len);
          let direction: InferredConstraintSpec | null = null;
          const consider = (ux: number, uy: number, targetEntity?: string) => {
            const across = dx*uy-dy*ux, along = dx*ux+dy*uy;
            const parallel = Math.abs(across) < Math.abs(along);
            if ((!targetEntity && parallel) || !allow(parallel ? "parallel" : "perpendicular")) return;
            const offset = Math.abs(parallel ? across : along);
            if (offset >= error) return;
            error = offset;
            direction = { kind: parallel ? "parallel" : "perpendicular", targetEntity };
            snapped = parallel
              ? { x:anchor.x+ux*along, y:anchor.y+uy*along }
              : { x:anchor.x+uy*across, y:anchor.y-ux*across };
          };
          if (this.lastSegmentDir && this.lastLink?.start === 0) {
            consider(this.lastSegmentDir.x,this.lastSegmentDir.y);
          }
          for (const here of [anchor,p]) {
            for (const line of index.near(here,reach,excludeEntity)) {
              if (line.kind !== "line" && line.kind !== "centerline") continue;
              const [a,b] = line.pts;
              if (!a || !b || segDist(here,a,b) > reach) continue;
              const d = Math.hypot(b.x-a.x,b.y-a.y);
              if (d > 1e-6) consider((b.x-a.x)/d,(b.y-a.y)/d,line.id);
            }
          }
          if (direction) {
            inferred.push(direction);
            const parallel = inferred[0]?.kind === "parallel";
            hints.push(parallel ? "平行" : "垂直");
            symbols.push(parallel ? "∥" : "⊥");
            guidelines.push({ a:anchor, b:snapped, color:"#d4a615" });
          }
        }
      }
    }

    // A direction and a contact must use the same witness. Projecting the
    // cursor independently on a sloped edge would break horizontal/vertical.
    if (lineStart && allow("nearest")) {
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
    if (hints.length === 0 && isDrawingTool && allow("axis")) {
      const trackPts: Vec2[] = [{ x: 0, y: 0 }];
      for (const e of index.near(p,wpp*240,excludeEntity)) {
        for (const pt of e.pts) if (dist2(p,pt) <= (wpp*240)**2) trackPts.push(pt);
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
      if ((this.tool === "rect" || (this.tool === "centerRect" && anchor)) &&
          (bestX?.ref.x === 0 && bestX.ref.y === 0 || bestY?.ref.x === 0 && bestY.ref.y === 0)) {
        inferred.push({ kind: "pointOnLine" });
      }
    }

    if (hints.length === 0 && !lineStart && allow("nearest")) {
      const curve = curveSnap(entities, snapped, edgeTol);
      if (curve) return curve;
    }

    // Preserve full model precision. Grid snap is opt-in, independent of
    // the dotted inferencing lines. Round only labels, never stored points.
    if (!hints.length && (filter === "grid" || (!filter && sketchPreferences().gridSnap))) {
      const step = prefs.gridStep || adaptiveGridStep(wpp);
      snapped = { x: Math.round(snapped.x / step) * step, y: Math.round(snapped.y / step) * step };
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

  private lengthUnit() { return this.host.lengthUnit?.() ?? {label:"mm",mm:1}; }

  private inputFields() {
    if (!sketchPreferences().numericInput) return [];
    const fields = sizeFields(this.tool,this.pending.length,this.tangentArcMode);
    if (this.lineSettings.lineOrientation && this.lineSettings.lineOrientation!=="free") {
      return fields.filter(f=>f!=="angle");
    }
    return fields;
  }

  resetInputSize() {
    this.sizeInput.reset();
    if (this.lastPointer && this.currentSketch && this.tool!=="select") {
      this.setCursor(this.lastPointer.sketch,this.currentSketch,this.lastPointer);
    }
  }

  handleSizeKey(key: string, backwards = false): boolean {
    const sk = this.currentSketch, ev = this.lastPointer;
    if (!sk || !ev?.sketch || this.dragging) return false;
    const fields = this.inputFields();
    if (!fields.length) return false;
    const result = this.sizeInput.key(key,fields,this.lengthUnit(),backwards);
    if (!result) return false;
    if (result==="invalid") {
      this.host.reportError("长度须为正数，角度范围为 -360° 至 360°");
      return true;
    }
    this.setCursor(ev.sketch,sk,ev);
    if (result==="accept" && this.lastSnap) {
      // A typed short dimension is an explicit segment, never a double click.
      this.lastClick = null;
      this.pressState = null;
      this.click(sk,this.lastSnap,!!ev.shift);
      this.updateCursorBadge(sk);
    }
    return true;
  }

  private placement(sk: SketchView, p: Vec2, mods: Pick<SketchPointer, "ctrl" | "shift">): SnapResult {
    const start = this.pending[0];
    if (this.tool === "tangentArc" && start && this.lastSegmentDir) {
      const a = this.vp.project(this.vp.toWorld(sk,start));
      const b = this.vp.project(this.vp.toWorld(sk,p));
      this.arcIntent.move(start,p,this.lastSegmentDir,Math.hypot(a.x-b.x,a.y-b.y));
    }
    const snap = this.automaticPlacement(sk,p,mods);
    const orientation = this.lineSettings.lineOrientation;
    if (start && !this.tangentArcMode && orientation && orientation!=="free" &&
        (this.tool==="line" || this.tool==="centerline" || this.tool==="midpointLine")) {
      // An explicit line direction has priority over an incompatible snap.
      const projected = orientedLine(start,p,this.lineSettings,this.tool==="midpointLine");
      const candidate = orientedLine(start,snap.p,this.lineSettings,this.tool==="midpointLine");
      const matches = dist2(candidate,snap.p)<1e-14 && dist2(start,candidate)>1e-12;
      const end = matches ? candidate : projected;
      snap.alignedStart = undefined;
      snap.p = end;
      snap.guidelines = [{a:start,b:end,color:"#d4a615"}];
      snap.inferred = matches ? snap.inferred.filter(isContact) : [];
      if (orientation!=="angle") snap.inferred.push({kind:orientation});
      snap.hint = orientation==="angle" ? (this.lineSettings.lineAngle ?? 45)+"°" : orientation==="horizontal" ? "水平" : "竖直";
      snap.symbol = "";
    }
    if (!this.sizeInput.editing) return snap;
    const fields = this.inputFields();
    if (!start || !fields.length) return snap;
    const unit = this.lengthUnit();
    const angled = this.sizeInput.hasAngle(fields, unit);
    const alignedStart = angled ? undefined : snap.alignedStart;
    // Enter may follow the first click without any pointer movement.
    const direction = orientation==="vertical" ? 90 : orientation==="angle" ? this.lineSettings.lineAngle ?? 45 : 0;
    const fallback = fields[0]==="length" ? direction : 0;
    const adjusted = this.sizeInput.adjust(alignedStart ?? start,snap.p,this.tool,fields,unit,!!mods.shift,fallback);
    if (dist2(adjusted,snap.p)<1e-16 && !angled) return snap;
    // A typed angle supersedes a directional inference. A new length can
    // move an endpoint away from the point or curve under the pointer.
    return {
      p: adjusted, alignedStart, hint:"", symbol:"", guidelines:[],
      inferred: angled ? [] : snap.inferred.filter(r =>
        ["horizontal","vertical","perpendicular","parallel"].includes(r.kind)),
    };
  }

  private automaticPlacement(sk: SketchView, p: Vec2, mods: Pick<SketchPointer, "ctrl" | "shift">): SnapResult {
    const plain = (pos: Vec2, hint = "", symbol = ""): SnapResult =>
      ({ p: pos, hint, symbol, inferred: [], guidelines: [] });
    // Dimension references use picking. Its text follows the pointer, even
    // near another curve or with grid snap enabled.
    if (this.tool === "dimension") return plain(p);
    const a = this.pending[0], b = this.pending[1];
    if (mods.shift && a) {
      if (this.tool === "rect" || this.tool === "centerRect") return plain(squareCorner(a,p),"正方形","□");
      if (b && (this.tool === "threePtRect" || this.tool === "threePtCenterRect")) return plain(squareThird(a,b,p),"正方形","□");
    }
    if (mods.ctrl || this.quickSnap === "off" || (!sketchPreferences().snapping && !this.quickSnap)) return plain(p);
    const next = this.snap(sk,p);
    const anchor = this.chainStart;
    if ((!this.quickSnap || this.quickSnap === "endpoint") && anchor && this.lastLink && dist2(anchor,p) < (this.worldPerPixel(sk)*9)**2 &&
        dist2(anchor,next.p) > 1e-12 && !next.inferred.some(r=>r.kind==="coincident")) {
      return plain(anchor,"闭合轮廓","◎");
    }
    if (mods.shift && a && !next.modelKind && !this.quickSnap && !this.tangentArcMode && ["line","centerline","midpointLine"].includes(this.tool) &&
        next.inferred.every(r=>["horizontal","vertical","parallel","perpendicular"].includes(r.kind))) {
      const dx = next.p.x - a.x, dy = next.p.y - a.y, length = Math.hypot(dx,dy);
      const step = adaptiveGridStep(this.worldPerPixel(sk));
      const snappedLength = Math.round(length / step) * step;
      if (length > 0 && snappedLength > 0) {
        next.p = {x:a.x+dx*snappedLength/length, y:a.y+dy*snappedLength/length};
        next.hint = "长度捕捉 " + next.hint;
      }
    }
    if (!sketchPreferences().relations) next.inferred = [];
    return next;
  }

  updateModifiers(ctrl: boolean, shift: boolean) {
    const p = this.lastPointer;
    if (!p || !this.currentSketch || this.trimActive) return;
    if (this.dragging) {
      if (this.dragging.mode === "point" && this.dragging.moved && !!p.ctrl !== ctrl) {
        this.onMove({ ...p, ctrl, shift }, this.currentSketch);
      }
      return;
    }
    if (this.tool === "select") return;
    this.lastPointer = { ...p, ctrl, shift };
    this.setCursor(p.sketch, this.currentSketch, this.lastPointer);
  }

  setCursor(p: Vec2 | null, sk: SketchView | null, mods: Pick<SketchPointer, "ctrl" | "shift"> = {}) {
    if (this.editingDimension) return;
    this.cursor = p;
    if (p && sk) {
      const s = this.placement(sk, p, mods);
      if ((this.tool === "arc" || this.tool === "centerpointArcSlot") && this.pending.length === 2) this.sweep.move(this.pending[0]!, s.p);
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
      if (this.tangentArcMode && this.lastSegmentDir) {
        const standalone = this.tool === "tangentArc";
        const t = standalone ? this.arcIntent.direction(this.lastSegmentDir) : this.lastSegmentDir;
        const arc = solveTangentArc(a,t,this.cursor);
        readout = standalone && this.arcIntent.normal ? "法向弧" : "相切弧";
        if (arc) {
          const [start,end] = arcAngles(arc.center,a,this.cursor,arc.ccw);
          readout += "  R" + Math.sqrt(dist2(arc.center,a)).toFixed(2) + "  " +
            (Math.abs(end-start)*180/Math.PI).toFixed(1) + "°";
        }
      } else if ((this.tool === "lens" || this.tool === "crescent") && this.pending[1]) {
        const ra = Math.sqrt(dist2(this.pending[0]!, this.cursor));
        const rb = Math.sqrt(dist2(this.pending[1], this.cursor));
        readout = `R₁ ${ra.toFixed(2)}   R₂ ${rb.toFixed(2)} mm`;
      } else if (this.tool === "circle" || this.tool === "perimeterCircle") {
        readout = `R${dist.toFixed(2)}`;
      } else if (this.tool === "rect" || this.tool === "centerRect") {
        const w = Math.abs(this.cursor.x - a.x) * (this.tool === "centerRect" ? 2 : 1);
        const h = Math.abs(this.cursor.y - a.y) * (this.tool === "centerRect" ? 2 : 1);
        readout = `${w.toFixed(1)} × ${h.toFixed(1)}`;
      } else if ((this.tool === "slot" || this.tool === "centerSlot") && this.pending[1]) {
        const w = this.slotFixedWidth ? this.slotWidth : 2 * segHeight(this.pending[0]!,this.pending[1],this.cursor);
        readout = "槽宽 " + w.toFixed(2);
      } else if ((this.tool === "arcSlot" || this.tool === "centerpointArcSlot") && this.pending[1]) {
        const arc = slotSpine(this.tool === "centerpointArcSlot",this.pending[0]!,this.pending[1],this.pending[2] ?? this.cursor,this.sweep.ccw);
        if (arc) {
          const w = this.slotFixedWidth ? this.slotWidth : arcSlotWidth(arc,this.cursor);
          const [a0,a1] = arcAngles(arc.center,arc.start,arc.end,arc.ccw);
          readout = "R" + arc.radius.toFixed(2) + (this.pending[2] || this.slotFixedWidth
            ? "  槽宽 " + w.toFixed(2) : "  " + (Math.abs(a1-a0)*180/Math.PI).toFixed(1) + "°");
        }
      } else if (dist > 0.05) {
        const ang = ((Math.atan2(this.cursor.y - a.y, this.cursor.x - a.x) * 180) / Math.PI + 360) % 360;
        readout = `L=${dist.toFixed(2)}  ${ang.toFixed(1)}°`;
      }
    } else if (this.dimPending) {
      const spec = this.computeSmartDimSpec(sk, this.dimPending, this.dimSecond, this.cursor);
      if (spec) {
        const direction = spec.dir === "horizontal" ? "水平" : spec.dir === "vertical" ? "竖直"
          : spec.dir === "aligned" && !spec.refs.length ? "对齐" : "";
        readout = direction ? t(direction) + " " + spec.label : spec.label;
      } else if (!this.dimSecond && this.dimPending.kind !== "entity") {
        readout = t("选择第二个点或直线");
      }
    }
    const sym = this.dimPending ? "" : this.snapSymbol;
    const hint = this.dimPending ? (this.pendingArc(sk) ? "右键切换半径、直径、弧长" : "")
      : this.snapHint || (this.quickSnap ? "快速捕捉 · " + quickSnapNames[this.quickSnap] : "");
    const fields = this.inputFields();
    const sizes = fields.length ? this.sizeInput.badge(this.lastSnap?.alignedStart ?? this.pending[0]!,this.cursor,
      this.tool,fields,this.lengthUnit()) : undefined;
    if (!sym && !hint && !readout && !sizes) {
      this.vp.setCursorBadge(null);
      return;
    }
    this.vp.setCursorBadge({
      symbol: sym,
      hint,
      x: this.cursorScreen.x,
      y: this.cursorScreen.y,
      readout:sizes ? "" : readout, sizes,
    });
  }

  onDown(ev: { sketch: Vec2 | null; shift: boolean; ctrl: boolean; button?: number; x: number; y: number }, sk: SketchViewEx | null) {
    this.currentSketch = sk;
    this.lastPointer = ev;
    this.cursorScreen = { x: ev.x, y: ev.y };
    if (!sk || !ev.sketch) return;

    if (ev.button === 2 && this.cycleDimensionMode(sk)) return;
    if (ev.button) return;

    if (this.tool === "fillet" || this.tool === "chamfer") {
      this.cornerPick(sk, true);
      return;
    }

    const mirror = this.mirrorDraft;
    if (mirror) {
      if (mirror.busy) return;
      const hit = this.pickEntity(sk, ev.x, ev.y, 9);
      if (!hit) return;
      if (mirror.pick === "axis") {
        const entity = this.index(sk).byId.get(hit);
        if (!entity || !isSnapLine(entity) || entity.pts.length !== 2 || dist2(entity.pts[0]!, entity.pts[1]!) < 1e-24) {
          this.host.reportError("请选择一条有效的直线或中心线作为镜像轴");
          return;
        }
        mirror.axisId = mirror.axisId === hit ? "" : hit;
        this.selection = this.selection.filter(id => id !== hit);
      } else if (hit !== mirror.axisId) {
        this.selection = this.selection.includes(hit) ? this.selection.filter(id => id !== hit) : [...this.selection, hit];
      }
      this.syncViewportSelection();
      return;
    }

    if (this.tool === "select") {
      this.clearCursorSnap();
      this.selectedRelId = this.selectedDimId = null;
      // Pick a point before testing curves or starting a marquee.
      const nearPt = this.pickPoint(sk, ev.x, ev.y);
      if (nearPt) {
        this.selectedPoints = ev.shift || ev.ctrl ? togglePoint(this.selectedPoints, nearPt) : [nearPt];
        if (!ev.shift && !ev.ctrl) this.selection = [];
        this.syncViewportSelection(ev.shift || ev.ctrl);
        if (ev.shift || ev.ctrl || nearPt.entity === "" || this.index(sk).byId.get(nearPt.entity)?.projection) return;
        this.dragging = {
          mode: "point",
          entity: nearPt.entity,
          point: nearPt.point,
          startSketch: ev.sketch,
          moved: false,
        };
        return;
      }

      // Use the same nearest curve for hover and drag. A circle within the
      // tolerance must not steal a nearer line or a smaller concentric ring.
      const entId = this.pickEntity(sk, ev.x, ev.y);
      if (entId) {
        if (ev.shift || ev.ctrl) {
          this.selection = this.selection.includes(entId) ? this.selection.filter((id) => id !== entId) : [...this.selection, entId];
        } else {
          this.selection = [entId];
          this.selectedPoints = [];
          const e = this.index(sk).byId.get(entId);
          if (e && !e.projection) {
            this.dragging = {
              mode: e.kind === "circle" ? "circleRadius" : "entity",
              circleCenter: e.kind === "circle" ? e.pts[0] : undefined,
              entity: entId,
              point: 0,
              startSketch: ev.sketch,
              moved: false,
            };
          }
        }
        this.syncViewportSelection(ev.shift || ev.ctrl);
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
      this.host.onBlankSelectionDown?.();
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

    const snapped = this.placement(sk, ev.sketch, ev);
    this.lastSnap = snapped;
    this.cursor = snapped.p;
    const before = this.pending.length;
    this.click(sk, snapped, ev.shift);
    if (sketchPreferences().numericInput) this.updateCursorBadge(sk);
    // A click finishing a chained segment must not start a second drag from
    // that endpoint. Multi-click shapes can advance one step on a drag.
    this.pressState = this.pending.length > before && this.tool !== "spline"
      ? { x: ev.x, y: ev.y, dragged: false } : null;
  }

  onMove(ev: SketchPointer, sk: SketchViewEx | null) {
    this.currentSketch = sk;
    this.lastPointer = ev;
    this.cursorScreen = { x: ev.x, y: ev.y };
    if (!sk) {
      this.clearCursorSnap();
      return;
    }
    if (this.editingDimension) return;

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
      if (drag.mode === "point") {
        drag.bypassSnap = !!ev.ctrl;
        if (ev.ctrl) this.vp.updateSketchModelHover?.();
        else this.vp.updateSketchModelHover?.(ev.x,ev.y,true);
      }
      const snapped = this.dragTarget(sk, drag, ev.sketch, !!ev.ctrl);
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
        this.queueDrag(drag, snapped);
      }
      return;
    }

    // Track click-drag drawing threshold
    if (this.pressState) {
      if (Math.hypot(ev.x - this.pressState.x, ev.y - this.pressState.y) >= 6) {
        this.pressState.dragged = true;
      }
    }

    // Line -> Tangent Arc sweep-back detection
    if (this.tool === "line" && this.pending.length === 1 && this.lastSegmentDir && ev.sketch) {
      const anchor = this.pending[0]!;
      const pAnchor = this.vp.project(this.vp.toWorld(sk, anchor));
      const screenDist = Math.hypot(ev.x - pAnchor.x, ev.y - pAnchor.y);
      if (!ev.ctrl && !this.sizeInput.editing && this.transition.move(screenDist)) this.tangentArcMode = !this.tangentArcMode;
    }

    if (this.tool === "fillet" || this.tool === "chamfer") {
      if (ev.sketch) this.cornerPick(sk, false);
      else {
        this.resetCorner(false);
        this.renderPreview(sk);
      }
      return;
    }

    // Match the actual click target. Curve-only commands should keep
    // highlighting the curve all the way to the end.
    const pointTool = this.tool === "select" || this.tool === "dimension";
    const curveTool = this.tool === "offset" || this.tool === "mirror" || this.tool === "extend";
    const hoveredEntity = this.pickEntity(sk, ev.x, ev.y, this.tool === "dimension" || curveTool ? 9 : 7);
    const hoveredCurve = hoveredEntity ? this.index(sk).byId.get(hoveredEntity) : null;
    if (hoveredCurve?.kind === "arc" || hoveredCurve?.kind === "circle") this.revealCircleCenter(hoveredCurve.id);
    const hp = pointTool || (!hoveredEntity && this.canQuickSnap) ? this.pickPoint(sk, ev.x, ev.y) : null;
    if (pointTool || this.canQuickSnap) {
      if (!hoveredEntity && !hp) this.vp.updateSketchModelHover?.(ev.x,ev.y,this.tool !== "select");
      else this.vp.updateSketchModelHover?.();
    }

    if (pointTool || curveTool) {
      const he = hp ? null : hoveredEntity;
      if (he !== this.hoverEntity || hp?.entity !== this.hoverPoint?.entity || hp?.point !== this.hoverPoint?.point) {
        this.hoverEntity = he;
        this.hoverPoint = hp;
        const axis = this.mirrorDraft?.axisId;
        this.vp.setHighlightSketchEntities(axis ? [...this.selection, axis] : this.selection, hp?.entity ?? he, sk, hp?.point);
        this.host.onHoverChange?.(he, hp);
      }
    }

    if (this.tool === "select") return;
    this.setCursor(ev.sketch, sk, ev);
  }

  private dragTarget(sk: SketchView, drag: DragState, p: Vec2, ctrl: boolean): SnapResult {
    // Translating an entire entity or resizing its radius uses raw pointer
    // deltas. Snapping onto the entity itself otherwise makes it stick.
    if (drag.mode !== "point" || ctrl || this.quickSnap === "off" || (!sketchPreferences().snapping && !this.quickSnap)) {
      return { p, hint:"", symbol:"", inferred:[], guidelines:[] };
    }
    const next = this.snap(sk, p, drag.entity);
    const line = this.index(sk).byId.get(drag.entity);
    if ((!this.quickSnap || this.quickSnap === "axis") && !next.modelKind && !next.inferred.length && line && isSnapLine(line)) {
      const other = line.pts[1-drag.point];
      if (other) {
        const dx=Math.abs(other.x-p.x), dy=Math.abs(other.y-p.y), tol=this.worldPerPixel(sk)*5;
        if (Math.min(dx,dy)<Math.min(tol,Math.max(dx,dy)*0.06)) {
          const h=dy<dx;
          next.p=h?{x:p.x,y:other.y}:{x:other.x,y:p.y};
          next.hint=h?"水平":"竖直";
          next.symbol=h?"H":"V";
          next.inferred=[{kind:h?"horizontal":"vertical"}];
        }
      }
    }
    if (!sketchPreferences().relations) next.inferred = [];
    return next;
  }

  async cancelPointer() {
    const drag = this.dragging;
    this.dragging = null;
    this.clearPending();
    if (drag?.moved) this.host.showDragPreview(null);
    await this.flushEdits();
  }

  async finishDrag(commit: boolean) {
    if (this.dragging) {
      if (commit) await this.onUp();
      else await this.cancelPointer();
    }
    await this.flushEdits();
  }

  async onUp(ev?: SketchPointer) {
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
      if (sk && ev?.sketch && dist2(drag.startSketch, ev.sketch) > (this.worldPerPixel(sk) * 2)**2) drag.moved = true;
      // Saving, finishing the sketch or switching tabs can end a drag without
      // another pointer event. Keep the preview's contacts with its position.
      const drop = drag.moved && ev?.sketch && sk
        ? this.dragTarget(sk, drag, ev.sketch, !!ev.ctrl) : drag.target;
      this.dragging = null;
      this.clearCursorSnap();
      this.renderPreview(sk);
      if (!drag.moved || !drop) return;
      this.enqueueEdit(async () => {
        const input = this.dragInput(drag, drop.p, drop.inferred);
        try {
          await this.host.commitDrag(input);
        } catch (error) {
          this.host.showDragPreview(null);
          throw error;
        }
      });
      await this.flushEdits();
      return;
    }

    const press = this.pressState;
    this.pressState = null;
    if (press && this.currentSketch && ev?.sketch &&
        (press.dragged || Math.hypot(ev.x-press.x,ev.y-press.y) >= 6)) {
      const snapped = this.placement(this.currentSketch, ev.sketch, ev);
      this.cursor = snapped.p;
      this.lastSnap = snapped;
      this.click(this.currentSketch, snapped, !!ev.shift);
      if (this.tool === "line" || this.tool === "centerline") this.clearPending();
    }
    await this.flushEdits();
  }

  private dragInput(drag: DragState, target: Vec2, inferred: InferredConstraintSpec[] = []): SketchMoveInput {
    // Capture the revision after older queued edits have finished. Every
    // preview and the final drop then refer to this same baseline.
    drag.base ??= { docId: this.docId, sketchId: this.currentSketch!.id, revision: this.revision };
    const contacts = inferred.filter(h=>isContact(h)||h.kind==="horizontal"||h.kind==="vertical").map(h=>({
      kind:h.kind, refs:h.targetEntity && h.kind!=="coincident"?[h.targetEntity]:[],
      a:{entity:drag.entity,point:drag.point}, b:{entity:h.kind==="coincident"?(h.targetEntity ?? ""):"",point:h.targetPoint??0},
      ...(h.modelEdge ? {modelEdge:h.modelEdge} : {}),
      requireTouch:true,snapTolerance:this.worldPerPixel(this.currentSketch!)*8,
    }));
    return {
      ...(contacts.length ? {contacts} : {}),
      ...drag.base, entityId: drag.entity, mode: drag.mode, pointIndex: drag.point, target,
      delta: { x: target.x - drag.startSketch.x, y: target.y - drag.startSketch.y },
      radius: drag.circleCenter ? Math.hypot(target.x - drag.circleCenter.x, target.y - drag.circleCenter.y) : 0,
    };
  }

  private queueDrag(drag: DragState, snap: SnapResult) {
    drag.target = snap;
    if (drag.queued) return;
    drag.queued = true;
    this.enqueueEdit(async () => {
      try {
        let previewed: SnapResult | undefined;
        while (this.dragging === drag && drag.target && drag.target !== previewed) {
          previewed = drag.target;
          const bypassSnap = drag.bypassSnap;
          const input = this.dragInput(drag, previewed.p, previewed.inferred);
          if (drag.mode === "circleRadius" && input.radius < 1e-9) continue;
          try {
            const view = await this.host.previewDrag(input);
            // Keep rendering during continuous motion, but discard a solve
            // started before the user toggled snapping.
            if (this.dragging === drag && drag.bypassSnap === bypassSnap && this.docId === input.docId && this.revision === input.revision) {
              this.host.showDragPreview(view);
            }
          } catch {
            // A transient unsatisfiable position must not cancel the gesture.
            // The release is always solved and validated independently.
          }
        }
      } finally {
        drag.queued = false;
      }
    });
  }

  // ---- Drawing State Machine ----

  private click(sk: SketchViewEx, snapped: SnapResult, shift: boolean) {
    const fields = this.inputFields();
    if (fields.length && !this.sizeInput.accept(fields,this.lengthUnit())) {
      this.host.reportError("长度须为正数，角度范围为 -360° 至 360°");
      return;
    }
    const p = snapped.p;
    const now = Date.now();
    const dbl = !this.sizeInput.editing && now-this.lastClickAt<320 && this.lastClick!==null &&
      dist2(this.lastClick,p)<Math.pow(this.worldPerPixel(sk)*2,2);
    this.lastClickAt = now;
    this.lastClick = p;

    switch (this.tool) {
      case "line":
      case "centerline":
      case "midpointLine": {
        if (dbl) {
          this.clearPending();
          return;
        }
        if (!this.pending.length) {
          this.pending = [p];
          this.chainStart = p;
          this.startInferred = startContacts(snapped.inferred);
          this.transition.reset();
          break;
        }
        const a = snapped.alignedStart ?? this.pending[0]!;
        if (dist2(a,p) < 1e-12) break;
        if (this.tool === "midpointLine") {
          this.commitEntity("midpointline", [a,p], {
            construction: this.construction,
            mode: snapped.inferred.find(r => r.kind === "horizontal" || r.kind === "vertical")?.kind,
            anchors: shapeAnchors([this.startInferred, snapped.inferred]),
          }, []);
          this.clearPending();
          return;
        }
        if (!this.lastLink) this.chainStart = a;
        const closed = !!this.firstLink && !!this.chainStart && dist2(p,this.chainStart) < 1e-12;
        const arc = this.tangentArcMode && this.lastSegmentDir ? solveTangentArc(a,this.lastSegmentDir,p) : null;
        if (this.tangentArcMode && !arc) {
          this.host.reportError("请将圆弧终点移离切线，或按 A 切回直线");
          break;
        }
        const link: ChainLink = arc ? { start:1, end:2 } : { start:0, end:1 };
        const rels = [
          ...this.startInferred.map(r=>({...r,selfPoint:link.start})),
          ...snapped.inferred.map(r=>({...r,selfPoint:link.end})),
        ];
        this.commitEntity(arc ? "arc" : this.tool, arc ? [arc.center,a,p] : [a,p],
          { construction:this.construction || this.tool === "centerline", cw:arc ? !arc.ccw : false }, rels,
          { link, previous:this.lastLink, close:closed ? this.firstLink : null });
        this.firstLink ??= link;
        this.lastLink = link;
        this.lastSegmentDir = arc ? tangentAtArcEnd(arc.center,p,arc.ccw) : normalize2D({x:p.x-a.x,y:p.y-a.y});
        this.tangentArcMode = false;
        this.transition.reset();
        const endOnEntity = snapped.inferred.some(r=> {
          if (r.kind !== "coincident") return false;
          const target = r.targetEntity ? this.index(sk).byId.get(r.targetEntity) : null;
          return target && (target.kind === "line" || target.kind === "centerline" ||
            (target.kind === "arc" && r.targetPoint !== 0) ||
            (target.kind === "spline" && (r.targetPoint === 0 || r.targetPoint === target.pts.length-1)));
        });
        if (closed || endOnEntity) {
          this.clearPending();
          // Swallow the second press of a double-click that also closes a loop.
          this.lastClick = p;
          return;
        }
        this.pending = [p];
        this.startInferred = startContacts(snapped.inferred);
        break;
      }


      case "circle":
        if (this.pending.length === 0) {
          this.pending = [p];
          this.startInferred = snapped.inferred.map((r) => ({ ...r, selfPoint: 0 }));
        } else {
          const c = this.pending[0]!;
          const r = Math.hypot(p.x - c.x, p.y - c.y);
          if (r <= 1e-6) {
            this.host.reportError("半径不能为零，请移离圆心指定圆周");
            break;
          }
          const radiusSnap = snapped.inferred.find(hint => hint.kind === "tangent" || hint.kind === "coincident");
          const rim = radiusSnap?.kind === "coincident" ? [{ ...radiusSnap, kind: "pointOnNewCircle" }]
            : radiusSnap?.kind === "tangent" ? [radiusSnap] : [];
          this.commitEntity("circle", [c], { radius:r,construction:this.construction }, [...this.startInferred,...rim]);
          this.clearPending();
          return;
        }
        break;

      case "lens":
      case "crescent": {
        const [a,b] = this.pending;
        if (!a || !b) {
          if (a && dist2(a,p) <= 1e-8) {
            this.host.reportError(t("请指定两个不同的圆心"));
            break;
          }
          this.pending.push(p);
          this.pendingSnaps.push(snapped.inferred);
          break;
        }
        if (!diskPairPreview(this.tool,a,b,p)) {
          this.host.reportError(t("请移离圆心连线指定交点"));
          break;
        }
        this.commitEntity(this.tool, [a,b,p], {
          construction: this.construction,
          anchors: shapeAnchors([...this.pendingSnaps,snapped.inferred]),
        }, []);
        this.clearPending();
        return;
      }

      case "perimeterCircle": {
        const [a,b] = this.pending;
        if (!a || !b) {
          if (a && dist2(a,p)<1e-12) {
            this.host.reportError("第二个圆周点不能与起点重合");
            break;
          }
          this.pending.push(p);
          this.pendingSnaps.push(snapped.inferred);
          break;
        }
        const res = computeArcFrom3Pts(a,b,p);
        if (!res || res.radius<=1e-6) {
          this.host.reportError("三点不能共线，请重新指定第三个圆周点");
          break;
        }
        const rim = [...this.pendingSnaps.flat(),...snapped.inferred].filter(hint => hint.kind==="coincident")
          .map(hint => ({...hint,kind:"pointOnNewCircle"}));
        this.commitEntity("circle",[res.center],{radius:res.radius,construction:this.construction},rim);
        this.clearPending();
        return;
      }

      case "arc":
      case "threePtArc": {
        const centerMode = this.tool === "arc";
        if (this.pending.length < 2) {
          if (this.pending[0] && dist2(this.pending[0],p)<1e-12) break;
          if (centerMode && this.pending[0]) this.sweep.start(this.pending[0],p);
          this.pending.push(p);
          this.pendingSnaps.push(snapped.inferred);
          break;
        }
        const [a,b] = this.pending as [Vec2,Vec2];
        const [first=[],second=[]] = this.pendingSnaps;
        if (centerMode) {
          if (dist2(a,p)<1e-12) break;
          this.sweep.move(a,p);
          const end = radialPoint(a, Math.sqrt(dist2(a,b)), Math.atan2(p.y-a.y,p.x-a.x));
          if (dist2(end,b)<1e-12) break;
          this.commitEntity("arc", [a,b,end], {construction:this.construction,cw:!this.sweep.ccw}, [
            ...first.map(r=>({...r,selfPoint:0})), ...second.map(r=>({...r,selfPoint:1})),
            ...(dist2(end,p)<1e-12 ? snapped.inferred.map(r=>({...r,selfPoint:2})) : []),
          ]);
        } else {
          const arc = computeArcFrom3Pts(a,p,b);
          if (!arc) { this.host.reportError("第三点不能在弦上，请重新选择"); break; }
          this.commitEntity("arc", [arc.center,a,b], {construction:this.construction,cw:!arc.ccw}, [
            ...first.map(r=>({...r,selfPoint:1})), ...second.map(r=>({...r,selfPoint:2})),
          ]);
        }
        this.clearPending();
        return;
      }

      case "tangentArc": {
        const a = this.pending[0];
        if (!a) {
          const target = this.tangentEndpoint(sk, p);
          if (!target) { this.host.reportError("请选择直线、圆弧或开放样条的端点"); break; }
          this.pending = [target.p];
          this.lastSegmentDir = target.dir;
          this.arcIntent.reset();
          this.startInferred = [{kind:"coincident",targetEntity:target.id,targetPoint:target.point,selfPoint:1}];
          break;
        }
        const solved = this.lastSegmentDir && solveTangentArc(a,this.arcIntent.direction(this.lastSegmentDir),p);
        if (!solved) { this.host.reportError("请将终点移离起始切线，或返回端点重新起弧"); break; }
        const joint = this.startInferred[0]!;
        this.commitEntity("arc", [solved.center,a,p], {construction:this.construction,cw:!solved.ccw},
          [joint, {...joint,kind:this.arcIntent.normal ? "perpendicular" : "tangent"},
           ...snapped.inferred.map(r=>({...r,selfPoint:2}))]);
        this.clearPending();
        return;
      }

      case "rect":
      case "centerRect":
      case "threePtRect":
      case "threePtCenterRect":
      case "parallelogram": {
        const mode = { rect:"corner", centerRect:"center", threePtRect:"threePt",
          threePtCenterRect:"threePtCenter", parallelogram:"parallelogram" }[this.tool];
        const rotated = mode !== "corner" && mode !== "center";
        const [a,b] = this.pending;
        if (!a || (rotated && !b)) {
          if (a && dist2(a,p)<1e-12) break;
          this.pending.push(p);
          this.pendingSnaps.push(snapped.inferred);
          break;
        }
        if (b ? segHeight(a,b,p)<1e-6 : Math.min(Math.abs(a.x-p.x),Math.abs(a.y-p.y))<1e-6) {
          this.host.reportError("矩形宽高不能为零，请重新指定角点");
          break;
        }
        this.commitEntity("rect", [...this.pending,p], {
          mode, square:shift && mode !== "parallelogram", construction:this.construction,
          anchors:shapeAnchors([...this.pendingSnaps,snapped.inferred]),
        }, []);
        this.clearPending();
        return;
      }

      case "slot":
      case "centerSlot": {
        const [a,b] = this.pending;
        if (a && !b && dist2(a,p) < 1e-12) break;
        if (!a || (!b && !this.slotFixedWidth)) {
          this.pending.push(p);
          this.pendingSnaps.push(snapped.inferred);
          break;
        }
        const width = b && !this.slotFixedWidth ? 2 * segHeight(a,b,p) : this.slotWidth;
        if (!(width > 1e-6)) { this.host.reportError("请移离中心线指定槽宽"); break; }
        this.slotWidth = width;
        const contacts = b ? this.pendingSnaps : [...this.pendingSnaps, snapped.inferred];
        this.commitEntity("slot", [a,b ?? p], {
          mode: this.tool === "centerSlot" ? "centerStraight" : "straight",
          construction: this.construction, width, anchors: shapeAnchors(contacts),
        }, []);
        this.clearPending();
        return;
      }

      case "arcSlot":
      case "centerpointArcSlot": {
        const centered = this.tool === "centerpointArcSlot";
        const [a,b,third] = this.pending;
        if (!a || !b) {
          if (a && dist2(a,p) < 1e-12) break;
          if (centered && a) this.sweep.start(a,p);
          this.pending.push(p);
          this.pendingSnaps.push(snapped.inferred);
          break;
        }
        if (centered && !third) this.sweep.move(a,p);
        const arc = slotSpine(centered, a, b, third ?? p, this.sweep.ccw);
        if (!arc) {
          this.host.reportError(centered ? "请指定不同的圆弧终点" : "第三点不能在弦上，请重新选择");
          break;
        }
        if (!third && !this.slotFixedWidth) {
          this.pending.push(p);
          this.pendingSnaps.push(snapped.inferred);
          break;
        }
        const width = this.slotFixedWidth ? this.slotWidth : arcSlotWidth(arc,p);
        const issue = slotIssue(arc,width);
        if (issue) { this.host.reportError(issue); break; }
        this.slotWidth = width;
        const contacts = centered
          ? [this.pendingSnaps[0]!, this.pendingSnaps[1]!, this.pendingSnaps[2] ?? snapped.inferred]
          : [[], ...this.pendingSnaps.slice(0,2)];
        // A polar end direction may be snapped outside the actual center arc.
        if (centered && dist2(arc.end,third ?? p) > 1e-12) contacts[2] = [];
        this.commitEntity("slot", [arc.center,arc.start,arc.end], {
          mode: "arc", cw: !arc.ccw, width, construction: this.construction, anchors: shapeAnchors(contacts),
        }, []);
        this.clearPending();
        return;
      }

      case "polygon": {
        const c = this.pending[0];
        if (!c) {
          this.pending = [p];
          this.pendingSnaps = [snapped.inferred];
          break;
        }
        const radius = Math.sqrt(dist2(c,p));
        if (radius < 1e-6) break;
        this.commitEntity("polygon", [c], { radius, rotation:Math.atan2(p.y-c.y,p.x-c.x),
          construction:this.construction,sides:this.sides,inscribed:this.inscribed,anchors:shapeAnchors(this.pendingSnaps) }, []);
        this.clearPending();
        return;
      }


      case "ellipse":
      case "partialEllipse": {
        const [c,major,start] = this.pending;
        if (!c || !major) {
          if (c && dist2(c,p)<1e-12) {
            this.host.reportError("请移离中心点指定长轴");
            break;
          }
          this.pending.push(p);
          this.pendingSnaps.push(snapped.inferred);
          break;
        }
        const rx = Math.sqrt(dist2(major,c));
        const rotation = Math.atan2(major.y-c.y,major.x-c.x);
        const cs = Math.cos(rotation), sn = Math.sin(rotation);
        const perp = (q:Vec2) => -(q.x-c.x)*sn+(q.y-c.y)*cs;
        const ry = Math.abs(perp(start ?? p));
        if (ry<=1e-6) {
          this.host.reportError("短轴不能为零，请移离长轴");
          break;
        }
        const options = { rx,ry,rotation,construction:this.construction };
        const hints = (this.pendingSnaps[0] ?? []).map(r=>({...r,selfPoint:0}));
        if (this.tool==="ellipse") {
          this.commitEntity("ellipse",[c],options,hints);
        } else {
          if (!start) {this.pending.push(p);break;}
          const angle = (q:Vec2) => Math.atan2(perp(q)/ry, ((q.x-c.x)*cs+(q.y-c.y)*sn)/rx);
          const startAngle = angle(start), endAngle = angle(p);
          if (dist2(p,c)<1e-12 || Math.cos(startAngle-endAngle)>1-1e-12) {
            this.host.reportError("请沿椭圆轮廓指定不同的终点");
            break;
          }
          this.commitEntity("partial_ellipse",[c],{...options,startAngle,endAngle},hints);
        }
        this.clearPending();
        return;
      }

      case "spline": {
        if (dbl && this.pending.length<2) break;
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

      default:
        break;
    }
    this.renderPreview(sk);
  }

  async flushEdits() {
    while (this.editTail) await this.editTail;
  }

  // A fast user can place the next segment before the last RPC has returned.
  // Resolve IDs in submission order. Never infer them from a document-wide diff.
  private commitEntity(
    kind: string, pts: Vec2[], extra: EntityOptions, inferred: InferredConstraintSpec[],
    chain?: {link: ChainLink; previous: ChainLink | null; close: ChainLink | null},
  ) {
    if (!this.quickSnapLocked) this.resetQuickSnap();
    const dimensions = this.sizeInput.dimensions(sizeFields(this.tool,1,this.tangentArcMode));
    const { lineOrientation,lineDimensions,lineLength } = this.lineSettings;
    if (["line","midpointline","centerline"].includes(kind) && lineOrientation && lineOrientation!=="free" && lineDimensions) {
      if (lineLength && !dimensions.includes("length")) dimensions.push("length");
      if (lineOrientation==="angle" && !dimensions.includes("angle")) dimensions.push("angle");
    }
    if (dimensions.length) extra = { ...extra, dimensions };
    this.sizeInput.reset();
    const input = { ...extra, docId:this.docId, sketchId:this.currentSketch?.id };
    this.enqueueEdit(async () => {
      let rels = inferred;
      if (chain) {
        const {previous,link,close} = chain;
        if (previous?.id) {
          // One true join replaces the positional hints inherited from the
          // prior click. Directions belong to the current segment only.
          rels = rels.filter(r=>r.selfPoint !== link.start);
          rels.unshift({kind:"coincident", selfPoint:link.start, targetEntity:previous.id, targetPoint:previous.end});
          if (kind==="arc") rels.push({kind:"tangent", targetEntity:previous.id});
          for (const r of rels) if (r.kind==="perpendicular" && !r.targetEntity) r.targetEntity = previous.id;
        }
        if (close?.id) {
          rels = rels.filter(r=>r.selfPoint !== link.end || !isContact(r));
          rels.push({kind:"coincident",selfPoint:link.end,targetEntity:close.id,targetPoint:close.start});
        }
      }
      if (this.host.addEntityWithRelations) {
        const id = await this.host.addEntityWithRelations(kind,pts,input,rels);
        if (chain && id) chain.link.id = id;
      } else {
        await this.host.addEntity(kind,pts,input);
      }
    });
  }

  private enqueueEdit(action: () => Promise<void>) {
    const session = this.editSession;
    const submit = async () => {
      if (session === this.editSession) await action();
    };
    const work = (this.editTail ? this.editTail.then(submit) : submit()).catch(error=>{
      if (session !== this.editSession) return;
      this.editSession++;
      this.clearPending();
      this.host.reportError(error);
    });
    this.editTail = work;
    void work.then(()=>{ if (this.editTail === work) this.editTail = null; });
  }


  // ---- Smart Dimension Interactive Placement & Inline Modify Popover ----

  cycleDimensionMode(sk: SketchViewEx): boolean {
    if (this.tool !== "dimension" || !this.dimPending) return false;
    if (this.editingDimension) return true;
    if (this.pendingArc(sk)) {
      this.arcDimensionKind = arcDimensionKinds[(arcDimensionKinds.indexOf(this.arcDimensionKind) + 1) % arcDimensionKinds.length]!;
    } else {
      const order = ["auto", "horizontal", "vertical", "aligned"] as const;
      // A zero projected length cannot be a driving dimension. Keep
      // cycling instead of leaving the operator with an empty preview.
      do {
        this.dimDirLock = order[(order.indexOf(this.dimDirLock) + 1) % order.length]!;
      } while (this.dimDirLock !== "auto" && this.cursor &&
        !this.computeSmartDimSpec(sk, this.dimPending, this.dimSecond, this.cursor));
    }
    this.renderPreview(sk);
    this.updateCursorBadge(sk);
    return true;
  }

  private pendingArc(sk: SketchView): boolean {
    const target = this.dimPending;
    return !this.dimSecond && target?.kind === "entity" &&
      (target.model?.shape ?? this.index(sk).byId.get(target.entity))?.kind === "arc";
  }

  private async onDimensionClick(sk: SketchViewEx, sx: number, sy: number, skPos: Vec2) {
    if (this.editingDimension) return;
    this.cursor = skPos;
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
      this.updateCursorBadge(sk);
      return;
    }

    // Clicked empty space (or already have 2 targets) -> place dimension at skPos & open inline Modify box!
    const spec = this.computeSmartDimSpec(sk, this.dimPending, this.dimSecond, skPos);
    const targets = this.dimSecond ? [this.dimPending,this.dimSecond] : [this.dimPending];
    const modelRefs = targets.flatMap(t => t.model ? [{id:t.model.shape.id,edge:t.model.edge}] : []);
    const reference = modelRefs.length > 0 && targets.every(t => t.model || t.kind === "origin" || this.index(sk).byId.get(t.entity)?.projection);
    const model = modelRefs.length ? { modelRefs, reference, docId:this.docId, sketchId:sk.id, ifRevision:this.revision } : undefined;
    if (!spec) {
      this.clearPending();
      return;
    }
    // Pin the witness lines and picks to the click until Modify closes.
    // A tool switch or document change cancels this particular placement.
    this.editingDimension = skPos;
    this.clearCursorSnap();
    this.renderPreview(sk);
    try {
      let value: number | null = spec.value;
      if (!reference) {
        // Let pointerdown finish before registering the outside-click handler.
        await new Promise<void>(resolve => setTimeout(resolve, 0));
        if (this.editingDimension !== skPos) return;
        value = await this.askDimension(sk, skPos, spec);
      }
      if (this.editingDimension !== skPos || value === null || value <= 0) return;
      this.clearPending();
      await this.host.addDimension(spec.kind, spec.refs, spec.a, spec.b, value, spec.dir, skPos, model);
    } finally {
      if (this.editingDimension === skPos) this.clearPending();
    }
  }

  private async askDimension(sk: SketchView, skPos: Vec2, spec: DimSpec): Promise<number | null> {
    const sp = this.vp.project(this.vp.toWorld(sk, skPos));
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
      return res?.value ?? null;
    }
    return this.host.askNumber("智能尺寸", spec.label, round2(spec.value));
  }

  private pickDimensionTarget(sk: SketchView, x: number, y: number): DimTarget | null {
    const pt = this.pickPoint(sk, x, y);
    if (pt) {
      if (pt.entity === "") return { kind: "origin", pt: { x: 0, y: 0 } };
      const e = this.index(sk).byId.get(pt.entity);
      const pos = e?.pts[pt.point];
      if (pos) return { kind: "point", entity: pt.entity, point: pt.point, pt: pos };
    }
    const eid = this.pickEntity(sk, x, y, 9);
    if (eid) return { kind: "entity", entity: eid };
    const hit = this.vp.pickSketchModel?.(x,y,false,"reference");
    return hit ? this.modelReferenceTarget(sk,hit) : null;
  }

  modelReferenceTarget(sk: SketchView, hit: ViewportPick): DimTarget | null {
    const edge = hit.sketchEdge;
    const entity = `@model:${hit.bodyId}:${hit.id}`;
    const local = (p: Vec3) => this.vp.toSketch(sk,p);
    if (hit.kind === "vertex" && hit.edgeRef?.endpoint) {
      const pt = local(hit.point);
      return { kind:"point", entity, point:0, pt, model:{shape:{id:entity,kind:"point",pts:[pt]},edge:hit.edgeRef} };
    }
    if (!edge?.topoId) return null;
    let shape: Entity;
    if (edge.curveKind === "line") {
      shape = {id:entity,kind:"line",pts:[local(edge.a),local(edge.b)]};
    } else if (hit.curveCenter && edge.curveKind === "circle") {
      shape = {id:entity,kind:"circle",pts:[local(hit.curveCenter)],radius:edge.radius};
    } else if (hit.curveCenter && edge.curveKind === "arc" && hit.edgeRef) {
      const c = local(hit.curveCenter), p = local(hit.edgeRef.a), q = local(hit.edgeRef.b);
      const cw = (p.x-c.x)*(q.y-c.y)-(p.y-c.y)*(q.x-c.x) < 0;
      shape = {id:entity,kind:"arc",pts:[c,local(edge.a),local(edge.b)],cw};
    } else if (hit.kind === "vertex" && hit.curveCenter && edge.curveKind === "arc") {
      // Only the center coordinate is needed when dimensioning the center as a point.
      shape = {id:entity,kind:"arc",pts:[local(hit.curveCenter),local(edge.a),local(edge.b)]};
    } else return null;
    const model = {shape,edge:{a:edge.a,b:edge.b,topoId:edge.topoId}};
    return hit.kind === "vertex" ? {kind:"point",entity,point:0,pt:shape.pts[0]!,model} : {kind:"entity",entity,model};
  }

  private computeSmartDimSpec(sk: SketchView, t1: DimTarget, t2: DimTarget | null, cursor: Vec2): DimSpec | null {
    const getEntity = (id: string) => [t1.model?.shape,t2?.model?.shape].find(e=>e?.id===id) ?? this.index(sk).byId.get(id);

    // 1-entity dimensions
    if (!t2) {
      if (t1.kind !== "entity") return null;
      const e = getEntity(t1.entity);
      if (!e) return null;

      if ((e.kind === "line" || e.kind === "centerline") && e.pts.length >= 2) {
        return pointPairDimSpec(
          { entity: e.id, point: 0, pt: e.pts[0]! }, { entity: e.id, point: 1, pt: e.pts[1]! },
          cursor, this.dimDirLock, this.worldPerPixel(sk),
        );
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
      const point = resolveTargetPoint(line === e1 ? t2 : t1, getEntity);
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
    }

    // Point-to-point (or origin-to-point)
    const p1 = resolveTargetPoint(t1, getEntity);
    const p2 = resolveTargetPoint(t2, getEntity);
    if (p1 && p2) {
      return pointPairDimSpec(p1, p2, cursor, this.dimDirLock, this.worldPerPixel(sk));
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
    return this.revealedCenter === id || (this.hoverPoint?.entity === id && this.hoverPoint.point === 0)
      || this.selectedPoints.some((p) => p.entity === id && p.point === 0);
  }

  private modelSnap(sk: SketchView, p: Vec2, filter: QuickSnap | null): SnapResult | null {
    if (filter && filter !== "endpoint" && filter !== "center" && filter !== "nearest") return null;
    const {x,y,behind} = this.vp.project(this.vp.toWorld(sk,p));
    const hit = behind ? null : this.vp.pickSketchModel?.(x,y,false,filter ?? "reference");
    if (!hit || (hit.kind !== "vertex" && hit.kind !== "edge")) return null;
    const contact = this.vp.toSketch(sk,hit.point);
    const edge = hit.sketchEdge;
    const curveRef = edge?.topoId ? {a:edge.a,b:edge.b,topoId:edge.topoId} : undefined;
    if (hit.kind === "vertex") {
      const source = hit.curveCenter ? curveRef : hit.edgeRef;
      return { p:contact, hint:hit.curveCenter ? "实体圆心" : "实体顶点", symbol:hit.curveCenter ? "◎" : "●",
        guidelines:[], inferred:source ? [{kind:"coincident",modelEdge:source,targetPoint:0}] : [], modelKind:"vertex" };
    }
    const center = hit.curveCenter && this.vp.toSketch(sk,hit.curveCenter);
    const radius = hit.sketchEdge?.radius;
    const closest = center && radius ? radialPoint(center,radius,Math.atan2(contact.y-center.y,contact.x-center.x)) : contact;
    const kind = center && radius ? "pointOnCircle" : edge?.curveKind === "line" ? "pointOnLine" : null;
    return { p:closest, hint:"实体边线", symbol:"◊", guidelines:[],
      inferred:curveRef && kind ? [{kind,modelEdge:curveRef}] : [], modelKind:"edge" };
  }

  pickOthers(sk: SketchView, x: number, y: number): SketchPick[] {
    const points: SketchPick[] = [], segments: SketchPick[] = [];
    this.pickPoint(sk,x,y,points);
    const first = this.pickEntity(sk,x,y,7,segments);
    segments.sort((a,b) => Number(b.entity?.id === first) - Number(a.entity?.id === first) || a.d - b.d);
    return [...points.sort((a,b)=>a.d-b.d), ...segments];
  }

  selectOther(pick: SketchPick, additive = false) {
    if (!this.currentSketch || this.tool !== "select" ||
        (pick.entity && this.index(this.currentSketch).byId.get(pick.entity.id) !== pick.entity)) return;
    const id = pick.entity?.id ?? "";
    this.selectedRelId = this.selectedDimId = null;
    if (!additive) {
      this.selection = [];
      this.selectedPoints = [];
    }
    if (pick.point !== undefined) {
      this.selectedPoints = togglePoint(this.selectedPoints, { entity:id, point:pick.point });
    } else {
      this.selection = this.selection.includes(id) ? this.selection.filter(s => s !== id) : [...this.selection, id];
    }
    this.syncViewportSelection();
  }

  pickPoint(sk: SketchView, x: number, y: number, others?: SketchPick[]): { entity: string; point: number } | null {
    if (this.tool === "select" && this.vp.sketchFilters?.allows("sketchPoint") === false) return null;
    let best: { entity: string; point: number; d: number } | null = null;
    for (const e of this.pickCandidates(sk,x,y,8)) {
      for (let i = 0; i < e.pts.length; i++) {
        if (!others && i === 0 && (e.kind === "circle" || e.kind === "arc") && !this.circleCenterVisible(e.id) &&
            !(this.tool === "select" && this.vp.sketchFilters?.active)) continue;
        const pr = this.vp.project(this.vp.toWorld(sk, e.pts[i]!));
        if (pr.behind) continue;
        const d = Math.hypot(pr.x - x, pr.y - y);
        if (d < 8) {
          others?.push({entity:e, point:i, d});
          if (!best || d < best.d) best = {entity:e.id, point:i, d};
        }
      }
    }
    if (this.tool === "select" || this.tool === "dimension") {
      const origin = this.vp.project(this.vp.toWorld(sk, { x: 0, y: 0 }));
      const d = Math.hypot(origin.x - x, origin.y - y);
      if (!origin.behind && d < (this.tool === "dimension" ? 10 : 8)) {
        others?.push({ entity: null, point: 0, d });
        // The solver uses an empty entity ID for the sketch origin.
        // Keep an endpoint editable when it lies exactly on the origin.
        if (!best || d < best.d || (this.tool === "dimension" && d === best.d)) best = { entity: "", point: 0, d };
      }
    }
    return best ? { entity: best.entity, point: best.point } : null;
  }

  pickEntity(sk: SketchView, x: number, y: number, tol = 7, others?: SketchPick[]): string | null {
    const filtered = this.tool === "select" && this.vp.sketchFilters?.active;
    if (filtered && !this.vp.sketchFilters.has("sketchEntity")) return null;
    let best: CurvePick | null = null;
    const cursor = { x,y };
    for (const e of this.pickCandidates(sk,x,y,tol+2)) {
      if (e.kind === "point") {
        if (filtered) continue;
        const pr = this.vp.project(this.vp.toWorld(sk, e.pts[0]!));
        if (pr.behind) continue;
        const d = Math.hypot(pr.x - x, pr.y - y);
        if (d < tol + 2 && (!best || d < best.d)) best = { entity: e, d };
        continue;
      }
      const pts = this.index(sk).polyline(e);
      if (pts.length < 2) continue;
      let nearest = tol;
      const start = this.vp.project(this.vp.toWorld(sk, pts[0]!));
      let a = start;
      for (let i = 1; i < pts.length; i++) {
        const b = this.vp.project(this.vp.toWorld(sk, pts[i]!));
        if (!a.behind || !b.behind) {
          const d = pointSegDist(cursor,a,b);
          if (d < nearest) nearest = d;
        }
        a = b;
      }
      if (nearest < tol) {
        others?.push({entity:e, d:nearest});
        const segment = isSnapLine(e) && !start.behind && !a.behind ? [start, a] as const : undefined;
        const hit = {entity:e, d:nearest, segment};
        if (!best || preferCurvePick(hit, best)) best = hit;
      }
    }
    return best?.entity.id ?? null;
  }

  // ---- Interactive Previews (Curves, Guidelines, Smart Dim, Power Trim) ----

  private renderPreview(sk?: SketchViewEx | null) {
    const wasActive = this.preview.begin();
    if (!sk) {
      this.preview.dispose();
      if (wasActive) this.vp.invalidate();
      return;
    }

    const addPolyline = (pts: Vec2[], color: string, dashed = false, width = 2) => {
      if (pts.length < 2) return;
      const segs: number[] = [];
      let start = this.vp.toWorld(sk, pts[0]!);
      for (let i = 1; i < pts.length; i++) {
        const end = this.vp.toWorld(sk, pts[i]!);
        segs.push(start.x, start.y, start.z, end.x, end.y, end.z);
        start = end;
      }
      this.preview.draw(segs, color, width, dashed);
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
      if (wasActive || this.preview.active) this.vp.invalidate();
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
      // Keep the references visible while the pointer moves away to
      // place text. These are temporary picks, independent of selection.
      const index = this.index(sk);
      for (const target of [this.dimPending, this.dimSecond]) {
        if (!target) continue;
        if (target.kind === "entity") {
          const e = target.model?.shape ?? index.byId.get(target.entity);
          if (e && this.hoverEntity !== e.id) addPolyline(target.model ? sampleEntity(e) : index.polyline(e), "#00a8e8", false, 3);
        } else {
          const {x,y} = target.pt, r = this.worldPerPixel(sk) * 5;
          addPolyline([{x:x-r,y:y-r},{x:x+r,y:y-r},{x:x+r,y:y+r},{x:x-r,y:y+r},{x:x-r,y:y-r}], "#00a8e8", false, 2);
        }
      }
      const spec = this.computeSmartDimSpec(sk, this.dimPending, this.dimSecond, this.cursor);
      if (spec) {
        const tempConstraint: Constraint = {
          id: "preview", kind: spec.kind, a: spec.a, b: spec.b,
          refs: spec.refs, value: spec.value, dir: spec.dir, driving: true, pos: this.cursor,
        };
        const first = this.dimPending.model?.shape, second = this.dimSecond?.model?.shape;
        const find = (id: string) => first?.id === id ? first : second?.id === id ? second : index.byId.get(id);
        const lines = computeConstraintDimGeometry(sk, tempConstraint, find, this.worldPerPixel(sk)) ?? (spec.witnessA && spec.witnessB ? [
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

        case "lens":
        case "crescent": {
          const b = this.pending[1];
          addPolyline([p0, b ?? cur], "#8a9bb0", true, 1.2);
          if (!b) break;
          const pair = diskPairPreview(this.tool, p0, b, cur);
          if (!pair) {
            addPolyline([p0, cur, b], "#cc6a43", true, 1.2);
            break;
          }
          addPolyline(sampleCirclePts(p0, pair.ra), "#8a9bb0", true, 1.0);
          addPolyline(sampleCirclePts(b, pair.rb), "#8a9bb0", true, 1.0);
          addPolyline(sampleArcPts(p0, pair.start, pair.end), color, this.construction, 2.2);
          addPolyline(sampleArcPts(b, pair.end, pair.start, pair.innerCCW), color, this.construction, 2.2);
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
            addPolyline(sampleArcPts(p0, start, projEnd, this.sweep.ccw), color, this.construction, 2.2);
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
          const solved = this.lastSegmentDir && solveTangentArc(p0,this.arcIntent.direction(this.lastSegmentDir),cur);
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
          const b = this.pending[1] ?? cur;
          const a = this.tool === "centerSlot" ? { x: 2*p0.x-b.x, y: 2*p0.y-b.y } : p0;
          if (this.slotFixedWidth || this.pending.length === 2) {
            const width = this.slotFixedWidth ? this.slotWidth : 2 * segHeight(a,b,cur);
            if (width > 1e-6 && dist2(a,b) > 1e-12) {
              addPolyline(computeSlotOutline(a,b,width), color, this.construction, 2.2);
            }
          }
          addPolyline([a,b], "#8a9bb0", true, 1.4);
          break;
        }

        case "arcSlot":
        case "centerpointArcSlot": {
          const b = this.pending[1];
          const centered = this.tool === "centerpointArcSlot";
          if (!b) {
            addPolyline([p0, cur], "#8a9bb0", true, 1.4);
            break;
          }
          const arc = slotSpine(centered,p0,b,this.pending[2] ?? cur,this.sweep.ccw);
          if (!arc) {
            addPolyline([p0,b], "#8a9bb0", true, 1.4);
            break;
          }
          if (centered && !this.pending[2]) addPolyline([b,p0,arc.end], "#8a9bb0", true, 1.2);
          addPolyline(sampleArcPts(arc.center,arc.start,arc.end,arc.ccw), "#8a9bb0", true, 1.4);
          if (this.slotFixedWidth || this.pending.length === 3) {
            const width = this.slotFixedWidth ? this.slotWidth : arcSlotWidth(arc,cur);
            if (!slotIssue(arc,width)) addPolyline(arcSlotOutline(arc,width), color, this.construction, 2.2);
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
            const ry = Math.abs(-(startPt.x - c.x) * sn + (startPt.y - c.y) * cs);
            const toAng = (q: Vec2) => Math.atan2((-(q.x - c.x) * sn + (q.y - c.y) * cs) / ry, ((q.x - c.x) * cs + (q.y - c.y) * sn) / rx);
            addPolyline(samplePartialEllipse2D({
              id: "", kind: "partial_ellipse", pts: [c], rx, ry, rotation: rot, startAngle: toAng(startPt), endAngle: toAng(cur),
            }), color, this.construction, 2.2);
          } else {
            addPolyline([...this.pending, cur], "#8a9bb0", true, 1.4);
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
    if (wasActive || this.preview.active) this.vp.invalidate();
  }

  private tangentEndpoint(sk: SketchView, cursor: Vec2) {
    let best: { id:string; point:number; p:Vec2; dir:Vec2 } | null = null;
    let tolerance = (this.worldPerPixel(sk)*11)**2;
    for (const e of this.index(sk).near(cursor,Math.sqrt(tolerance))) {
      const arc = e.kind === "arc";
      const spline = e.kind === "spline" && !e.closed;
      if (!arc && !spline && e.kind !== "line" && e.kind !== "centerline") continue;
      for (const point of arc ? [1,2] : [0,e.pts.length-1]) {
        const p = e.pts[point], q = e.pts[arc ? 0 : point === 0 ? 1 : point-1];
        if (!p || !q || dist2(p,cursor) >= tolerance) continue;
        const dir = arc ? tangentAtArcEnd(q,p,point === 2 ? !e.cw : !!e.cw)
          : normalize2D({ x:p.x-q.x, y:p.y-q.y });
        if (!dir) continue;
        tolerance = dist2(p,cursor);
        best = {id:e.id,point,p,dir};
      }
    }
    return best;
  }

  private syncViewportSelection(additive = false) {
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
      if (this.mirrorDraft?.axisId) this.vp.setHighlightSketchEntities([...this.selection, this.mirrorDraft.axisId], null);
      this.drawMobility(this.currentSketch);
      this.host.onSelectionChange?.(items,additive);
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
      return sampleSketchEllipse(e, 48);
    case "spline":
      return sampleSpline(p, e.closed);
    case "point":
      return p.length ? [p[0]!] : [];
    default:
      return sampleAdvanced2DEntity(e);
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
  const n = Math.min(512, Math.max(minSegs, Math.ceil((Math.abs(a1 - a0) * Math.max(r, 1)) / 2)));
  const out: Vec2[] = [];
  for (let i = 0; i <= n; i++) {
    const a = a0 + ((a1 - a0) * i) / n;
    out.push(radialPoint(c, r, a));
  }
  return out;
}

function segHeight(a: Vec2, b: Vec2, p: Vec2) {
  const dx = b.x-a.x, dy = b.y-a.y;
  return Math.abs((p.y-a.y)*dx-(p.x-a.x)*dy) / Math.max(1e-12,Math.hypot(dx,dy));
}

function isContact(r: InferredConstraintSpec) {
  return ["fixed","coincident","pointOnLine","pointOnCircle","midpoint"].includes(r.kind);
}

function shapeAnchors(hints: InferredConstraintSpec[][]): SketchAnchor[] {
  return hints.flatMap((rs,point)=>rs.filter(isContact).map(({kind,targetEntity,targetPoint,modelEdge})=>
    ({ point,kind,targetEntity,targetPoint, ...(modelEdge ? {modelEdge} : {}) })));
}

// Only the vertex is shared by successive segments, never their directions.
function startContacts(inferred: InferredConstraintSpec[]) {
  return inferred.filter(isContact)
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

function circleTangent(entities: Entity[], center: Vec2, cursor: Vec2, tolerance: number): SnapResult | null {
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
      nearest = { p: point, hint: e.projection ? "与投影边相切" : "相切", symbol: "⏊", guidelines: [], inferred: [{ kind: "tangent", targetEntity: e.id }] };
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
  if (chordSq < 1e-12) return null;
  const t = normalize2D(startDir);
  if (!t) return null;
  // Center lies on perpendicular through start AND perpendicular bisector of (start, end):
  // center = start + s * n, where (start + s*n - end)^2 = s^2 => s = |end-start|^2 / (2 * dot(end-start, n))
  const n = { x: -t.y, y: t.x };
  const denom = 2 * (dx * n.x + dy * n.y);
  if (Math.abs(denom) < 2e-9 * Math.sqrt(chordSq)) return null;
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

type SlotSpine = { center: Vec2; start: Vec2; end: Vec2; radius: number; ccw: boolean };

function slotSpine(centered: boolean, a: Vec2, b: Vec2, third: Vec2, ccw: boolean): SlotSpine | null {
  if (!centered) {
    const arc = computeArcFrom3Pts(a,third,b);
    return arc && { ...arc, start: a, end: b };
  }
  if (dist2(a,third) < 1e-12) return null;
  const radius = Math.sqrt(dist2(a,b));
  const end = radialPoint(a,radius,Math.atan2(third.y-a.y,third.x-a.x));
  if (dist2(b,end) < 1e-12) return null;
  return { center: a, start: b, end, radius, ccw };
}

function arcSlotWidth(arc: SlotSpine, p: Vec2) {
  return 2*Math.abs(Math.sqrt(dist2(p,arc.center))-arc.radius);
}

function slotIssue({ center,start,end,radius,ccw }: SlotSpine, width: number) {
  if (!(width > 1e-6 && width < 2*radius)) return "槽宽应大于零且小于中心弧直径";
  const [a,b] = arcAngles(center,start,end,ccw);
  if (Math.abs(b-a) > Math.PI && Math.sqrt(dist2(start,end)) <= width + 1e-6) {
    return "圆弧端盖重叠，请减小槽宽或弧长";
  }
  return "";
}

function arcSlotOutline({ center,start,end,radius,ccw }: SlotSpine, width: number): Vec2[] {
  const [a,b] = arcAngles(center,start,end,ccw);
  const outer = radius+width/2, inner = radius-width/2;
  const ao = radialPoint(center,outer,a), ai = radialPoint(center,inner,a);
  const bo = radialPoint(center,outer,b), bi = radialPoint(center,inner,b);
  return [
    ...sampleArcPts(center,ao,bo,ccw),
    ...sampleArcPts(end,bo,bi,ccw).slice(1),
    ...sampleArcPts(center,bi,ai,!ccw).slice(1),
    ...sampleArcPts(start,ai,ao,ccw).slice(1),
  ];
}

function computeArcFrom3Pts(p0: Vec2, p1: Vec2, p2: Vec2): { center: Vec2; radius: number; ccw: boolean } | null {
  // Work in local coordinates so a large sketch offset cannot cancel out a small radius.
  const ux = p1.x-p0.x, uy = p1.y-p0.y, vx = p2.x-p0.x, vy = p2.y-p0.y;
  const u2 = ux*ux+uy*uy, v2 = vx*vx+vy*vy;
  const det = ux*vy-uy*vx;
  if (Math.min(u2,v2,dist2(p1,p2)) < 1e-12 || Math.abs(det) <= 1e-10*Math.sqrt(u2*v2)) return null;
  const dx = (u2*vy-v2*uy)/(2*det), dy = (v2*ux-u2*vx)/(2*det);
  return { center: { x: p0.x+dx, y: p0.y+dy }, radius: Math.hypot(dx,dy), ccw: det > 0 };
}

function pointPairDimSpec(
  a: { entity: string; point: number; pt: Vec2 },
  b: { entity: string; point: number; pt: Vec2 },
  cursor: Vec2,
  lock: "auto" | "aligned" | "horizontal" | "vertical",
  worldPerPixel: number,
): DimSpec | null {
  const dx = Math.abs(b.pt.x - a.pt.x), dy = Math.abs(b.pt.y - a.pt.y);
  let dir = lock;
  if (dir === "auto") {
    // Keep the true span of an axis-aligned pair even when its text is
    // outside both witnesses. At a corner choose the nearer extension.
    const outsideX = Math.abs(cursor.x - (a.pt.x+b.pt.x)/2) - dx/2;
    const outsideY = Math.abs(cursor.y - (a.pt.y+b.pt.y)/2) - dy/2;
    if (dy < 1e-6) dir = "horizontal";
    else if (dx < 1e-6) dir = "vertical";
    else if (Math.max(outsideX,outsideY) <= 3 * worldPerPixel) dir = "aligned";
    else dir = outsideX > outsideY ? "vertical" : "horizontal";
  }
  const value = dir === "horizontal" ? dx : dir === "vertical" ? dy : Math.hypot(dx, dy);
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

function resolveTargetPoint(t: DimTarget, find: FindEntity): { entity: string; point: number; pt: Vec2 } | null {
  if (t.kind === "origin") return { entity: "", point: 0, pt: { x: 0, y: 0 } };
  if (t.kind === "point") return { entity: t.entity, point: t.point, pt: t.pt };
  const e = find(t.entity);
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

type FindEntity = (id: string) => Entity | undefined;

function distanceWitness(c: Constraint, find: FindEntity): [Vec2, Vec2] | null {
  const point = (ref: Constraint["a"]) => ref.entity ? find(ref.entity)?.pts[ref.point] : { x: 0, y: 0 };
  const a = point(c.a), b = point(c.b);
  if (!a || !b) return null;
  if (!c.refs?.length || (c.a.entity && c.b.entity)) return [a, b];
  const base = find(c.refs[0]!);
  const other = c.refs.length > 1 ? find(c.refs[1]!)?.pts[0] : a;
  return base && other ? normalWitness(base.pts, other) : null;
}

function placedLabel(c: Constraint): Vec2 | undefined {
  return c.pos && (c.labelPlaced || c.pos.x !== 0 || c.pos.y !== 0) ? c.pos : undefined;
}

type DimSegment = { a: Vec2; b: Vec2 };

// The reported angle is between the directed lines. Reversing both
// rays preserves it. Reversing only one would show the supplement.
function angleSector(e1: Entity, e2: Entity, label?: Vec2) {
  const [a, b] = e1.pts, [d, f] = e2.pts;
  if (!a || !b || !d || !f) return null;
  const u = normalize2D({ x: b.x - a.x, y: b.y - a.y });
  const v = normalize2D({ x: f.x - d.x, y: f.y - d.y });
  if (!u || !v) return null;
  const cross = u.x * v.y - u.y * v.x;
  if (Math.abs(cross) < 1e-9) return null;
  const s = ((d.x - a.x) * v.y - (d.y - a.y) * v.x) / cross;
  const center = { x: a.x + s * u.x, y: a.y + s * u.y };
  const sweep = Math.atan2(cross, u.x * v.x + u.y * v.y);
  let start = Math.atan2(u.y, u.x);
  const mid = start + sweep / 2;
  const side = label ?? { x: (a.x + b.x + d.x + f.x) / 4, y: (a.y + b.y + d.y + f.y) / 4 };
  if ((side.x - center.x) * Math.cos(mid) + (side.y - center.y) * Math.sin(mid) < 0) start += Math.PI;
  let r = label ? Math.sqrt(dist2(center, label)) : 0;
  if (r < 1e-8) r = .65 * Math.min(Math.sqrt(dist2(a, b)), Math.sqrt(dist2(d, f)));
  if (!(r > 0 && r < 1e7)) return null;
  return { center, start, sweep, r, anchor: radialPoint(center, r, start + sweep / 2) };
}

function angleWitness(first: Entity, second: Entity, label?: Vec2): DimSegment[] | null {
  const sector = angleSector(first, second, label);
  if (!sector) return null;
  const { center, start, sweep, r } = sector;
  const out: DimSegment[] = [];
  const q = radialPoint(center, r, start), end = radialPoint(center, r, start + sweep);
  // Extend each finite edge only when the dimension lands outside it.
  const extend = (e: Entity, p: Vec2) => {
    const a = e.pts[0]!, b = e.pts[1]!;
    const t = ((p.x - a.x) * (b.x - a.x) + (p.y - a.y) * (b.y - a.y)) / dist2(a, b);
    if (t < -1e-9 || t > 1 + 1e-9) out.push({ a: t < 0 ? a : b, b: p });
  };
  extend(first, q);
  extend(second, end);
  const steps = Math.max(8, Math.ceil(Math.abs(sweep) * 24));
  let prev = q;
  for (let i = 1; i <= steps; i++) {
    const next = radialPoint(center, r, start + sweep * i / steps);
    out.push({ a: prev, b: next });
    prev = next;
  }
  if (label) {
    const a = Math.atan2(label.y - center.y, label.x - center.x) - start;
    const t = Math.atan2(Math.sin(a), Math.cos(a)) / sweep;
    if (t < -1e-8 || t > 1 + 1e-8 || dist2(center, label) < 1e-16) {
      out.push({ a: dist2(label, q) < dist2(label, end) ? q : end, b: label });
    }
  }
  return out;
}

// Open arrowheads stay the same size on screen. Short spans put the
// wings outside the witnesses so the two tips remain distinguishable.
function dimensionArrows(lines: DimSegment[], a: Vec2, b: Vec2, pixel: number, both: boolean) {
  if (!pixel) return;
  const length = Math.sqrt(dist2(a,b));
  if (length < 1e-9) return;
  const scale = (length < (both ? 24 : 12) * pixel ? -pixel : pixel) / length;
  const x = (b.x-a.x)*scale, y = (b.y-a.y)*scale;
  const tip = (p: Vec2, sign: number) => {
    for (const w of [-2.5,2.5]) {
      lines.push({a:p, b:{x:p.x + sign*8*x - w*y, y:p.y + sign*8*y + w*x}});
    }
  };
  if (both) tip(a,1);
  tip(b,-1);
}

// Continue the dimension line to outlying text instead of leaving the
// label disconnected when it lies outside the two extension lines.
function distanceLines(a: Vec2, b: Vec2, da: Vec2, db: Vec2, pos: Vec2, pixel: number): DimSegment[] {
  const out = [{ a, b: da }, { a: b, b: db }, { a: da, b: db }];
  dimensionArrows(out, da, db, pixel, true);
  const t = ((pos.x - da.x) * (db.x - da.x) + (pos.y - da.y) * (db.y - da.y)) / dist2(da, db);
  if (t < -1e-9 || t > 1 + 1e-9) out.push({ a: t < 0 ? da : db, b: pos });
  return out;
}

export function computeConstraintDimGeometry(sk: SketchView, c: Constraint,
  find: FindEntity = id => entitiesOf(sk).find(x => x.id === id), pixel = 0,
): { a: Vec2; b: Vec2 }[] | null {

  if (c.kind === "diameter" || c.kind === "radius" || c.kind === "arcLength") {
    const e = find(c.refs?.[0] ?? "");
    if (!e || !e.pts[0]) return null;
    const ctr = e.pts[0];
    const arc = sketchArc(e);
    const r = arc?.radius ?? e.radius ?? (c.dir === "ry" ? e.ry : e.rx) ?? 0;
    const labelPos = placedLabel(c) ?? radialLabelAnchor(e);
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
    dimensionArrows(out, out[0]!.a, onRim, pixel, c.kind === "diameter");
    if (offset > r || hitAngle !== angle) out.push({ a: onRim, b: labelPos });
    return out;
  }

  if (c.kind === "distance") {
    const ends = distanceWitness(c, find);
    if (!ends) return null;
    const [pa, pb] = ends;
    const mid = { x: (pa.x + pb.x) / 2, y: (pa.y + pb.y) / 2 };
    const pos = placedLabel(c) ?? { x: mid.x, y: mid.y + 8 };

    if (c.dir === "horizontal") {
      const da = { x: pa.x, y: pos.y };
      const db = { x: pb.x, y: pos.y };
      return distanceLines(pa, pb, da, db, pos, pixel);
    }
    if (c.dir === "vertical") {
      const da = { x: pos.x, y: pa.y };
      const db = { x: pos.x, y: pb.y };
      return distanceLines(pa, pb, da, db, pos, pixel);
    }
    const dir = normalize2D({ x: pb.x - pa.x, y: pb.y - pa.y }) ?? { x: 1, y: 0 };
    const perp = { x: -dir.y, y: dir.x };
    const off = (pos.x - pa.x) * perp.x + (pos.y - pa.y) * perp.y;
    const da = { x: pa.x + perp.x * off, y: pa.y + perp.y * off };
    const db = { x: pb.x + perp.x * off, y: pb.y + perp.y * off };
    return distanceLines(pa, pb, da, db, pos, pixel);
  }

  if (c.kind === "angle") {
    const e1 = find(c.refs?.[0] ?? ""), e2 = find(c.refs?.[1] ?? "");
    if (c.dir==="xAxis" && e1?.pts[0] && e1.pts[1]) {
      const a=e1.pts[0], d=e1.pts[1];
      const radius=Math.max(4,Math.min(Math.sqrt(dist2(a,d))*.6,Math.sqrt(dist2(a,c.pos ?? d))));
      const start={x:a.x+radius,y:a.y};
      const end=radialPoint(a,radius,Math.atan2(d.y-a.y,d.x-a.x));
      if (dist2(start,end)<1e-16) return [{a,b:start}];
      const arc=sampleArcPts(a,start,end,true);
      return [{a,b:start},...arc.slice(1).map((b,i)=>({a:arc[i]!,b}))];
    }
    if (!e1 || !e2 || e1.pts.length < 2 || e2.pts.length < 2) return null;
    return angleWitness(e1, e2, placedLabel(c));
  }
  return null;
}

function relationBadgeTitle(c: Constraint): string {
  if (c.kind === "coincident" && (!c.a?.entity || !c.b?.entity)) return "与草图原点重合";
  if (c.kind === "pointOnLine" && !c.a?.entity) return "草图原点在线上";
  if (c.kind === "pointOnCircle" && !c.a?.entity) return "草图原点在圆上";
  return relationLabel(c.kind);
}

function relationAnchor(c: Constraint, find: FindEntity): Vec2 | null {
  if ((c.kind === "coincident" && (!c.a?.entity || !c.b?.entity)) ||
      ((c.kind === "pointOnLine" || c.kind === "pointOnCircle") && !c.a?.entity)) {
    return { x: 0, y: 0 };
  }
  for (const point of [c.a, c.b]) {
    if (!point?.entity) continue;
    const pos = find(point.entity)?.pts[point.point];
    if (pos) return pos;
  }
  for (const id of c.refs ?? []) {
    const ref = find(id);
    const a = ref?.pts[0];
    const b = ref?.pts[1];
    if (!a) continue;
    if (b && (ref.kind === "line" || ref.kind === "centerline")) {
      return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
    }
    return a;
  }
  return null;
}

/** Anchor in sketch coordinates where a dimension's label is drawn. */
function radialLabelAnchor(e: Entity): Vec2 | null {
  const center = e.pts[0];
  if (!center) return null;
  const arc = sketchArc(e);
  return arc ? radialPoint(center, arc.radius * 1.2, (arc.start + arc.end) / 2)
    : radialPoint(center, (e.radius ?? e.rx ?? 0) * 1.2, Math.PI / 4);
}

export function dimensionAnchor(sk: SketchView, c: Constraint,
  e: FindEntity = id => entitiesOf(sk).find(x => x.id === id),
): Vec2 | null {
  if (c.kind === "diameter" || c.kind === "radius" || c.kind === "arcLength") {
    const target = e(c.refs?.[0] ?? "");
    return target ? radialLabelAnchor(target) : null;
  }
  if (c.kind === "distance") {
    const ends = distanceWitness(c, e);
    if (!ends) return null;
    const [pa, pb] = ends;
    return { x: (pa.x + pb.x) / 2, y: (pa.y + pb.y) / 2 };
  }
  if (c.kind === "angle") {
    const a = e(c.refs?.[0] ?? "");
    if (!a) return null;
    const b = e(c.refs?.[1] ?? "");
    return (b && angleSector(a, b)?.anchor) ?? a.pts[0] ?? null;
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

function preferCurvePick(hit: CurvePick, current: CurvePick): boolean {
  const eps = 1e-6; // CSS pixels, to account for projection rounding on coincident lines.
  if (hit.segment && current.segment && Math.abs(hit.d - current.d) <= eps) {
    const [a, b] = hit.segment, [c, d] = current.segment;
    const inside = pointSegDist(a, c, d) <= eps && pointSegDist(b, c, d) <= eps;
    const contains = pointSegDist(c, a, b) <= eps && pointSegDist(d, a, b) <= eps;
    if (inside !== contains) return inside;
    if (inside) return !hit.entity.projection && !!current.entity.projection;
  }
  return hit.d < current.d;
}

export function segDist(p: Vec2, a: Vec2, b: Vec2) {
  return pointSegDist(p, a, b);
}

export function toRelationInputs(inferred: InferredConstraintSpec[]): RelationInput[] {
  const out: RelationInput[] = [];
  for (const r of inferred) {
    if (r.modelEdge && (isContact(r) || r.kind === "pointOnNewCircle")) {
      out.push({
        kind:r.kind === "pointOnNewCircle" ? "pointOnCircle" : r.kind,
        refs:r.kind === "pointOnNewCircle" ? ["__new__"] : [],
        a:{entity:r.kind === "pointOnNewCircle" ? "" : "__new__",point:r.selfPoint ?? 0},
        b:{entity:"",point:r.targetPoint ?? 0}, modelEdge:r.modelEdge,
      });
    } else if (r.kind === "pointOnNewCircle" && r.targetEntity !== undefined) {
      out.push({
        kind: "pointOnCircle", refs: ["__new__"],
        a: { entity: r.targetEntity, point: r.targetPoint ?? 0 }, b: { entity: "", point: 0 },
      });
    } else if (r.kind === "coincident" && r.targetEntity !== undefined) {
      out.push({
        kind: "coincident",
        refs: r.targetEntity === "" ? [] : ["__new__", r.targetEntity],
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
          a: { entity: "__new__", point: r.selfPoint ?? 0 },
          b: { entity: r.targetEntity, point: r.targetPoint ?? 0 },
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
