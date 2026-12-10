import * as THREE from "three";
import {
  Solid,
  events,
  type BodyView,
  type CheckGeometryResult,
  type DimensionInput,
  type EdgeRef,
  type FaceRef,
  type FeatureInput,
  type HoleStandardSpec,
  type MeasureRef,
  type RefPlaneInput,
  type RelationInput,
  type Snapshot,
} from "./mygo";
import {
  Viewport,
  type CanvasEvent,
  type DisplayStyle,
  type PickResult,
  type SectionViewConfig,
  type SelectionFilter,
  type SelectionItem,
  type SnapshotEx,
  type StandardView,
  type ViewportPick,
} from "./viewport";
import { SketchController, toRelationInputs, type Tool } from "./sketch";
import { constraintsOf, entitiesOf } from "./doc";
import {
  defaultDraft,
  escapeHTML,
  focusCommandSearch,
  fromUserUnit,
  hideAllPopups,
  hideContextToolbar,
  initManagerResizer,
  normalizeUnitSystem,
  planeName,
  renderBreadcrumb,
  renderCommandBar,
  renderConfigPanel,
  renderConfirmationCorner,
  renderDimXpertPanel,
  renderDisplayPanel,
  renderFeaturePanel,
  renderHeadsUpToolbar,
  renderManagerTabs,
  renderMassPanel,
  renderMeasurePanel,
  renderPlanePickPanel,
  renderRefPlanePanel,
  renderSectionPanel,
  renderSketchPanel,
  renderStatusBar,
  renderTaskPane,
  renderTopBar,
  renderTree,
  setBoxSelectionMarquee,
  showContextMenu,
  showContextToolbar,
  showError,
  showInlineDimensionInput,
  showMouseGestureWheel,
  showShortcutBar,
  showViewOrientationPopup,
  startInlineTreeRename,
  toast,
  toUserUnit,
  unitLabel,
  unitSystemToUnitTag,
  type BreadcrumbItem,
  type ContextAction,
  type ContextMenuItem,
  type FeatureDraft,
  type FeaturePanelHandlers,
  type ManagerTab,
  type MassResultUI,
  type MeasureResultUI,
  type ScenePreset,
  type SketchToolOptions,
  type Tab,
  type TaskPaneTab,
  type UnitSystem,
  type VisibilityFlags,
} from "./ui";

// ---- Application Workspace State ------------------------------------------

let snap: SnapshotEx | null = null;
let cachedBodies: BodyView[] = [];
let lastBodyRev = 0;

let tab: Tab = "features";
let managerTab: ManagerTab = "tree";
let taskPaneTab: TaskPaneTab | null = null;
let displayPaneOpen = false;

let activeTool: Tool = "select";
let sketchOpts: SketchToolOptions = {
  rectMode: "corner",
  circleMode: "center",
  arcMode: "center",
  slotMode: "straight",
  slotWidth: 10,
  polygonSides: 6,
  polygonInscribed: true,
  offsetDistance: 5,
  offsetBidirectional: false,
  filletRadius: 5,
  chamferDistance: 3,
  construction: false,
};

let displayStyle: DisplayStyle = "shadedEdges";
let scenePreset: ScenePreset = "studio";
let visibility: VisibilityFlags = {
  planes: true,
  sketches: true,
  origin: true,
  dimensions: true,
  relations: true,
  axes: true,
};

let bodyAppearances: Record<string, string> = {};
const BODY_COLOR_SWATCHES = ["#c2cdd6", "#b7c3cf", "#d9e2ec", "#dfc068", "#4b8fd6", "#e57845", "#56a36c"];

let expandedKeys = new Set<string>(["bodies"]);
let selectedTreePrimary = "";
let selectedTreeKeys: string[] = [];
let vpSelection: SelectionItem[] = [];
let selectedFace: PickResult | null = null;
let selectedEdges: EdgeRef[] = [];

type EvalPanelMode = null | "pickPlane" | "measure" | "mass" | "section" | "refPlane" | "check";
let evalPanel: EvalPanelMode = null;

let draft: FeatureDraft | null = null;
let editFeatureId = "";
let confirmAtCursor: { x: number; y: number } | null = null;

let sectionCfg: SectionViewConfig = {
  enabled: false,
  plane: "Front",
  normal: { x: 0, y: 0, z: 1 },
  offset: 0,
  flipped: false,
};
let refPlaneDraft = { base: "Front", baseFace: undefined as FaceRef | undefined, offset: 20, flip: false, count: 1 };

let measureItems: { label: string; ref: MeasureRef }[] = [];
let measureResult: MeasureResultUI | null = null;
let massResult: MassResultUI | null = null;
let checkResult: CheckGeometryResult | null = null;
let holeStandardsCache: HoleStandardSpec[] | null = null;

let cursorWorld: { x: number; y: number; z: number } | null = null;
let cursorSketch: { x: number; y: number } | null = null;
let currentViewName = "等轴测";

// Commands unlocked beyond static UI defaults (K2 kernel-backed tools)
const ENABLED_COMMANDS = new Set<string>([
  "feature:draft",
  "feature:rib",
  "feature:combine",
  "ref:plane",
  "ref:axis",
  "sketch:trim",
  "sketch:extend",
  "sketch:offset",
  "sketch:convert",
  "sketch:mirror",
  "sketch:fillet",
  "sketch:chamfer",
  "sketch:construction",
  "evaluate:section",
  "evaluate:check",
]);

// Serialized sketch drag queue
let dragStarted = false;
let dragInFlight = false;
let dragQueueWaiters: (() => void)[] = [];
let dragNextTask: (() => Promise<Snapshot>) | null = null;

// Debounced live preview state
let previewTimer: number | null = null;
let previewReqSeq = 0;

const $ = <T extends HTMLElement = HTMLElement>(sel: string) => document.querySelector<T>(sel)!;

function fatal(msg: string) {
  const el = document.createElement("pre");
  el.style.cssText =
    "position:fixed;left:0;right:0;bottom:0;z-index:99;margin:0;padding:10px;background:#fff3f3;color:#a00;font-size:12px;white-space:pre-wrap";
  el.textContent = `openSolid 前端错误：\n${msg}`;
  document.body.appendChild(el);
}
window.addEventListener("error", (e) => fatal(e.message));
window.addEventListener("unhandledrejection", (e) => fatal(String(e.reason)));

function currentUnits(): UnitSystem {
  return normalizeUnitSystem(snap?.units);
}

// ---- Tool ID Mapping between UI Command Suffixes and SketchController ----

const CMD_TO_SKETCH_TOOL: Record<string, Tool> = {
  select: "select",
  line: "line",
  centerline: "centerline",
  midpointLine: "midpointLine",
  rect: "rect",
  rectCenter: "centerRect",
  rect3pt: "threePtRect",
  threePtCenterRect: "threePtCenterRect",
  parallelogram: "parallelogram",
  circle: "circle",
  circle3pt: "perimeterCircle",
  arc: "arc",
  arcTangent: "tangentArc",
  arc3pt: "threePtArc",
  slot: "slot",
  slotCenter: "centerSlot",
  slotArc: "arcSlot",
  polygon: "polygon",
  ellipse: "ellipse",
  spline: "spline",
  point: "point",
  dimension: "dimension",
  trim: "trim",
  extend: "extend",
  offset: "offset",
  convert: "convert",
  mirror: "mirror",
  fillet: "fillet",
  chamfer: "chamfer",
};

const SKETCH_TOOL_TO_CMD: Record<Tool, string> = {
  select: "select",
  line: "line",
  centerline: "centerline",
  midpointLine: "midpointLine",
  rect: "rect",
  centerRect: "rectCenter",
  threePtRect: "rect3pt",
  threePtCenterRect: "threePtCenterRect",
  parallelogram: "parallelogram",
  circle: "circle",
  perimeterCircle: "circle3pt",
  arc: "arc",
  tangentArc: "arcTangent",
  threePtArc: "arc3pt",
  slot: "slot",
  centerSlot: "slotCenter",
  arcSlot: "slotArc",
  polygon: "polygon",
  ellipse: "ellipse",
  spline: "spline",
  point: "point",
  dimension: "dimension",
  trim: "trim",
  extend: "extend",
  offset: "offset",
  convert: "convert",
  mirror: "mirror",
  fillet: "fillet",
  chamfer: "chamfer",
};

// ---- Viewport Initialization & Rich Callbacks ----------------------------

const canvas = $<HTMLCanvasElement>("#canvas");
const overlay = $("#overlay");

const vp = new Viewport(canvas, overlay, {
  onCanvasDown(ev: CanvasEvent) {
    if (!snap) return;
    hideAllPopups();

    if (snap.sketch) {
      if (activeTool === "convert") {
        void handleViewportConvertPick(ev);
        return;
      }
      sketch.onDown(ev, snap.sketch);
      syncSketchSelectionToState();
      renderProps();
      renderBreadcrumbBar();
      return;
    }

    const hit = vp.pickAt(ev.x, ev.y);
    if (evalPanel === "pickPlane") {
      if (hit && (hit.kind === "plane" || hit.kind === "face")) {
        void startSketchFromPick(hit);
        return;
      }
    }
    handlePartViewportPick(hit, ev);
  },

  onCanvasMove(ev: CanvasEvent) {
    if (!snap) return;
    if (snap.sketch) {
      sketch.onMove(ev, snap.sketch);
    }
  },

  onCanvasUp(ev: CanvasEvent) {
    if (!snap) return;
    if (snap.sketch) {
      void sketch.onUp(ev);
      return;
    }
    if (!draft && !evalPanel && vpSelection.length > 0 && ev.button === 0) {
      showPartSelectionToolbar(ev.clientX, ev.clientY);
    }
  },

  onPick() {},

  onCursor(skPt, worldPt) {
    cursorSketch = skPt;
    cursorWorld = worldPt ?? null;
    updateCursorStatusOnly();
  },

  onSelectionChange(items) {
    if (!snap || snap.sketch) return;
    applyViewportSelection(items, false);
  },

  onBoxMarquee(rect) {
    if (!rect) {
      setBoxSelectionMarquee(null);
      return;
    }
    setBoxSelectionMarquee({
      x1: rect.x,
      y1: rect.y,
      x2: rect.x + rect.w,
      y2: rect.y + rect.h,
      crossing: rect.crossing,
    });
  },

  onBoxSelect(items, crossing, additive) {
    if (!snap) return;
    if (snap.sketch) {
      sketch.applyBoxSelection(items, crossing, additive);
      syncSketchSelectionToState();
      renderProps();
      renderBreadcrumbBar();
      return;
    }
    applyViewportSelection(items, false);
  },

  onLabelSelect(idOrText, clientX, clientY) {
    if (!snap?.sketch) return;
    const c = constraintsOf(snap.sketch).find((x) => x.id === idOrText);
    if (!c) return;
    sketch.selectedDimId = c.id;
    sketch.syncAnnotations(snap.sketch);
    renderDimLabels();
    const lp = vp.getLastPointer();
    void editDimensionInline(c.id, clientX ?? lp.clientX, clientY ?? lp.clientY);
  },

  onLabelDrag(id, sketchPos, committed) {
    if (!committed || !snap?.sketch) return;
    void Solid.updateDimensionPos(id, sketchPos).then(apply).catch((err) => showToast(err, true));
  },

  onRelationSelect(id, clientX, clientY) {
    if (!snap?.sketch) return;
    sketch.selectedRelId = id;
    sketch.syncAnnotations(snap.sketch);
    renderProps();
    showContextToolbar(
      [{ id: `rel:delete:${id}`, label: "删除几何关系", icon: "trash", danger: true }],
      clientX,
      clientY,
      (act) => {
        if (act.startsWith("rel:delete:")) {
          const cid = act.slice("rel:delete:".length);
          void Solid.deleteConstraint(cid).then(apply).catch((err) => showToast(err, true));
        }
      },
    );
  },

  onContextClick(hit, clientX, clientY) {
    if (!snap) return;
    openViewportContextMenu(hit, clientX, clientY);
  },

  onGestureDrag(phase, startX, startY, curX, curY) {
    if (phase === "end" || phase === "cancel") {
      showMouseGestureWheel(null);
      return;
    }
    const rect = canvas.getBoundingClientRect();
    const cx = rect.left + startX;
    const cy = rect.top + startY;
    const dx = curX - startX;
    const dy = curY - startY;
    const activeSector = Math.hypot(dx, dy) < 12
      ? null
      : Math.abs(dy) >= Math.abs(dx)
        ? (dy < 0 ? 0 : 2)
        : (dx > 0 ? 1 : 3);
    const sectors = snap?.sketch
      ? [
          { label: "直线", icon: "line" },
          { label: "圆", icon: "circle" },
          { label: "矩形", icon: "rect" },
          { label: "智能尺寸", icon: "dimension" },
        ]
      : [
          { label: "前视", icon: "plane" },
          { label: "右视", icon: "plane" },
          { label: "等轴测", icon: "viewOrient" },
          { label: "上视", icon: "plane" },
        ];
    showMouseGestureWheel({ visible: true, centerX: cx, centerY: cy, activeSector, sectors });
  },

  onGestureDirection(direction) {
    showMouseGestureWheel(null);
    if (!snap) return;
    if (snap.sketch) {
      const cmdMap = { up: "sketch:line", right: "sketch:circle", down: "sketch:rect", left: "sketch:dimension" };
      void runCommand(cmdMap[direction]);
    } else {
      const cmdMap = { up: "view:front", right: "view:right", down: "view:iso", left: "view:top" };
      void runCommand(cmdMap[direction]);
    }
  },

  onFeatureHandleDrag(_handleId, value, committed) {
    if (!draft) return;
    draft = { ...draft, depth: Math.max(0.2, Number(value.toFixed(2))) };
    const depthEl = document.querySelector<HTMLInputElement>("#f-depth");
    if (depthEl) depthEl.value = String(toUserUnit(draft.depth, currentUnits()));
    schedulePreview();
    if (committed) {
      renderProps();
    }
  },

  onViewChange({ name }) {
    currentViewName = name;
    const el = document.querySelector("#view-name");
    if (el) el.textContent = name.startsWith("*") ? name : `*${name}`;
  },

  onTriadClick(_axis, viewName) {
    currentViewName = viewName;
    const el = document.querySelector("#view-name");
    if (el) el.textContent = viewName.startsWith("*") ? viewName : `*${viewName}`;
  },

  onZoomArea() {
    renderHeadsUp();
  },
});

vp.setTriadCanvas($<HTMLCanvasElement>("#triad-canvas"));

// ---- SketchController & Serialized Drag Queue -----------------------------

function pushSketchDragTask(task: () => Promise<Snapshot>): Promise<void> {
  return new Promise((resolve) => {
    dragNextTask = task;
    dragQueueWaiters.push(resolve);
    if (!dragInFlight) {
      void drainSketchDragQueue();
    }
  });
}

async function drainSketchDragQueue() {
  if (dragInFlight) return;
  dragInFlight = true;
  try {
    while (dragNextTask) {
      const run = dragNextTask;
      dragNextTask = null;
      const waiters = dragQueueWaiters.splice(0, dragQueueWaiters.length);
      try {
        if (!dragStarted) {
          dragStarted = true;
          await Solid.beginSketchDrag();
        }
        const res = await run();
        apply(res);
      } catch (err) {
        showToast(err, true);
      } finally {
        for (const w of waiters) w();
      }
    }
  } finally {
    dragInFlight = false;
  }
}

async function flushAndEndDrag(commit: boolean) {
  while (dragInFlight || dragNextTask) {
    await new Promise((r) => setTimeout(r, 10));
  }
  if (dragStarted) {
    dragStarted = false;
    try {
      apply(await Solid.endSketchDrag(commit));
    } catch (err) {
      showToast(err, true);
    }
  }
}

const sketch = new SketchController(vp, {
  async addEntity(kind, pts, extra) {
    apply(await Solid.addEntity({
      kind,
      pts,
      radius: extra?.radius ?? 0,
      rx: extra?.rx ?? 0,
      ry: extra?.ry ?? 0,
      rotation: extra?.rotation ?? 0,
      cw: extra?.cw ?? false,
      sides: 0,
      inscribed: false,
      construction: extra?.construction ?? false,
    }));
  },

  async addEntityWithRelations(kind, pts, extra, inferred) {
    const rels = toRelationInputs(inferred);
    apply(await Solid.addEntityEx(
      {
        kind,
        pts,
        radius: extra?.radius ?? 0,
        rx: extra?.rx ?? 0,
        ry: extra?.ry ?? 0,
        rotation: extra?.rotation ?? 0,
        cw: extra?.cw ?? false,
        sides: 0,
        inscribed: false,
        construction: extra?.construction ?? false,
      },
      rels,
    ));
  },

  async addRectangle(a, b) {
    apply(await Solid.addRectangle(a, b));
  },

  async addRectangleMode(mode, pts, construction) {
    if (mode === "threePtCenter" && pts.length >= 3) {
      const [c, m, p2] = pts as [{ x: number; y: number }, { x: number; y: number }, { x: number; y: number }];
      const p1 = { x: 2 * m.x - p2.x, y: 2 * m.y - p2.y };
      const c0 = { x: 2 * c.x - p2.x, y: 2 * c.y - p2.y };
      apply(await Solid.addRectangleEx("3pt", [c0, p1, p2], construction));
      return;
    }
    const mapped = mode === "threePt" ? "3pt" : mode;
    apply(await Solid.addRectangleEx(mapped, pts, construction));
  },

  async addArcMode(_mode, pts, ccw, construction) {
    // SketchController pre-computes [center, start, end] + ccw for center, tangent, and threePt modes.
    apply(await Solid.addEntity({
      kind: "arc",
      pts,
      radius: 0,
      rx: 0,
      ry: 0,
      rotation: 0,
      cw: !ccw,
      sides: 0,
      inscribed: false,
      construction,
    }));
  },

  async addSlot(a, b, width) {
    apply(await Solid.addSlot(a, b, width));
  },

  async addSlotMode(mode, pts, width) {
    // SketchController normalizes straight & center slots to [endA, endB], and arc slot to [center, p0, p1].
    const mapped = mode === "arc" ? "centerArc" : "straight";
    apply(await Solid.addSlotEx(mapped, pts, width));
  },

  async addPolygon(center, radius, sides, inscribed) {
    apply(await Solid.addPolygon(center, radius, sides, inscribed));
  },

  async addDimension(kind, refs, a, b, value, dir, pos) {
    const input: DimensionInput = { kind, refs, a, b, value, dir, pos };
    apply(await Solid.addDimension(input));
  },

  async addRelation(rel) {
    apply(await Solid.addRelation(rel));
  },

  async beginDrag() {
    if (!dragStarted) {
      dragStarted = true;
      await Solid.beginSketchDrag();
    }
  },

  async endDrag(commit) {
    await flushAndEndDrag(commit);
  },

  async dragPoint(entity, point, pos) {
    await pushSketchDragTask(() => Solid.dragPoint(entity, point, pos));
  },

  async dragCircleRadius(entity, radius) {
    await pushSketchDragTask(() => Solid.dragCircleRadius(entity, radius));
  },

  async dragEntity(entity, delta) {
    await pushSketchDragTask(() => Solid.dragEntity(entity, delta));
  },

  async trimSketch(trail) {
    apply(await Solid.powerTrim(trail));
  },

  async extendEntity(entityId, endPoint) {
    apply(await Solid.extendEntity(entityId, endPoint));
  },

  async offsetEntities(ids, distance, bothSides, capEnds) {
    apply(await Solid.offsetSketch(ids, distance, bothSides, capEnds, false));
  },

  async convertEntities(edges, faces) {
    apply(await Solid.convertEntities(edges, faces));
  },

  async mirrorEntities(ids, axisId, copy) {
    apply(await Solid.mirrorSketch(ids, axisId, copy));
  },

  async sketchFillet(a, b, radius) {
    apply(await Solid.sketchFillet(a, b, radius));
  },

  async sketchChamfer(a, b, distance) {
    apply(await Solid.sketchChamfer(a, b, distance, distance));
  },

  async toggleConstruction(ids) {
    apply(await Solid.toggleConstruction(ids));
  },

  async updateDimension(id, value) {
    apply(await Solid.updateDimension(id, value));
  },

  async updateDimensionPos(id, pos) {
    apply(await Solid.updateDimensionPos(id, pos));
  },

  async askDimensionValue(req) {
    const units = currentUnits();
    const isAngle = req.kind === "angle";
    const initialDisplay = isAngle ? req.initial : toUserUnit(req.initial, units);
    const res = await showInlineDimensionInput({
      label: req.label,
      value: initialDisplay,
      unit: isAngle ? "°" : unitLabel(units),
      x: req.screenX,
      y: req.screenY,
      isAngle,
    });
    if (!res) return null;
    const mmValue = isAngle ? res.value : fromUserUnit(res.value, units);
    return { value: mmValue, driving: req.driving ?? true };
  },

  askNumber() {
    // Non-blocking workflow: numeric values go through inline Modify popover.
    return Promise.resolve(null);
  },

  onSelectionChange() {
    syncSketchSelectionToState();
    renderProps();
    renderBreadcrumbBar();
  },

  onToolChange(t) {
    activeTool = t;
    renderTopCommandBar();
    renderProps();
  },
});

function syncSketchSelectionToState() {
  if (!snap?.sketch) return;
  vpSelection = sketch.selection.map((id) => ({
    kind: "sketchEntity",
    id,
    sketchId: snap?.sketch?.id,
    entityId: id,
    label: id,
  }));
}

async function editDimensionInline(dimId: string, screenX: number, screenY: number) {
  if (!snap?.sketch) return;
  const c = constraintsOf(snap.sketch).find((x) => x.id === dimId);
  if (!c) return;
  const units = currentUnits();
  const isAngle = c.kind === "angle";
  const curVal = c.value ?? 10;
  const res = await showInlineDimensionInput({
    label: c.kind === "diameter" ? "直径" : c.kind === "radius" ? "半径" : isAngle ? "角度" : "尺寸",
    value: isAngle ? curVal : toUserUnit(curVal, units),
    unit: isAngle ? "°" : unitLabel(units),
    x: screenX,
    y: screenY,
    isAngle,
  });
  if (!res) return;
  const mmVal = isAngle ? res.value : fromUserUnit(res.value, units);
  try {
    apply(await Solid.updateDimension(c.id, mmVal));
  } catch (err) {
    showToast(err, true);
  }
}

async function handleViewportConvertPick(ev: CanvasEvent) {
  const hit = vp.pickAt(ev.x, ev.y);
  if (!hit || hit.kind === "none") return;
  const edges: EdgeRef[] = [];
  const faces: FaceRef[] = [];
  if (hit.kind === "edge" && hit.edgeRef) edges.push(edgeRefWithTopo(hit.edgeRef, hit.topoId));
  else if (hit.kind === "face" && hit.faceRef) faces.push({ ...hit.faceRef, topoId: hit.topoId });
  else return;
  try {
    apply(await Solid.convertEntities(edges, faces));
  } catch (err) {
    showToast(err, true);
  }
}

// ---- Part Selection & PropertyManager Slot Routing ------------------------

function edgeRefWithTopo(edge: EdgeRef, topoId?: string): EdgeRef {
  return { ...edge, topoId: edge.topoId ?? topoId };
}

function pickToSelectionItem(hit: ViewportPick): SelectionItem | null {
  if (!hit || hit.kind === "none" || hit.kind === "handle") return null;
  if (hit.kind === "edge") {
    const edgeRef = hit.edgeRef ? edgeRefWithTopo(hit.edgeRef, hit.topoId) : undefined;
    return {
      kind: "edge",
      id: hit.id,
      bodyId: hit.bodyId,
      topoId: hit.topoId ?? edgeRef?.topoId,
      edgeRef,
      label: "实体边线",
    };
  }
  if (hit.kind === "face") {
    return {
      kind: "face",
      id: hit.id,
      bodyId: hit.bodyId,
      faceId: hit.faceId,
      topoId: hit.topoId,
      faceRef: hit.faceRef ? { ...hit.faceRef, topoId: hit.topoId } : undefined,
      normal: hit.normal,
      point: hit.point,
      label: "实体面",
    };
  }
  if (hit.kind === "vertex") {
    return {
      kind: "vertex",
      id: hit.id,
      bodyId: hit.bodyId,
      point: hit.vertex ?? hit.point,
      label: "实体顶点",
    };
  }
  if (hit.kind === "plane") {
    const key = hit.planeKey ?? hit.id;
    return {
      kind: "plane",
      id: key,
      planeKey: key,
      plane: hit.plane,
      normal: hit.normal,
      point: hit.point,
      label: planeLabelForKey(key),
    };
  }
  return null;
}

function planeLabelForKey(key: string): string {
  if (key === "Front" || key === "Top" || key === "Right") return planeName(key);
  const rp = (snap?.refPlanes ?? []).find((p) => p.id === key);
  return rp?.name ?? key;
}

function handlePartViewportPick(hit: ViewportPick | null, ev: CanvasEvent) {
  const additive = ev.shift || ev.ctrl;
  const picked = hit ? pickToSelectionItem(hit) : null;
  if (!picked) {
    if (!additive) {
      applyViewportSelection([], false);
    }
    return;
  }
  let next: SelectionItem[];
  if (additive) {
    const exists = vpSelection.some((x) => x.kind === picked.kind && x.id === picked.id);
    next = exists
      ? vpSelection.filter((x) => !(x.kind === picked.kind && x.id === picked.id))
      : [...vpSelection, picked];
  } else {
    next = [picked];
  }
  applyViewportSelection(next, true);
}

function applyViewportSelection(items: SelectionItem[], syncViewport: boolean) {
  vpSelection = items;
  if (syncViewport) {
    vp.setSelection(items);
  }
  selectedEdges = items
    .filter((i) => i.kind === "edge" && i.edgeRef)
    .map((i) => edgeRefWithTopo(i.edgeRef!, i.topoId));

  const firstFace = items.find((i) => i.kind === "face");
  if (firstFace?.faceRef && firstFace.normal && firstFace.point) {
    selectedFace = {
      point: firstFace.point,
      normal: firstFace.normal,
      bodyId: firstFace.bodyId ?? "",
      distance: 0,
      faceId: firstFace.faceId,
      topoId: firstFace.topoId,
    };
  } else {
    selectedFace = null;
  }

  // Sync planes / refPlanes back to FeatureManager tree selection
  const treeKeys: string[] = [];
  for (const it of items) {
    if (it.kind === "plane" && it.planeKey) {
      const isStd = it.planeKey === "Front" || it.planeKey === "Top" || it.planeKey === "Right";
      treeKeys.push(isStd ? `plane:${it.planeKey}` : `refPlane:${it.planeKey}`);
    } else if (it.kind === "body" && it.bodyId) {
      treeKeys.push(`body:${it.bodyId}`);
    }
  }
  selectedTreeKeys = treeKeys;
  selectedTreePrimary = treeKeys[0] ?? "";

  routeSelectionToActivePanel(items);
  renderTreePanel();
  renderBreadcrumbBar();
}

function routeSelectionToActivePanel(items: SelectionItem[]) {
  if (evalPanel === "measure" && items.length > 0) {
    const last = items[items.length - 1]!;
    const mRef = selectionItemToMeasureRef(last);
    if (mRef) {
      const dup = measureItems.some((x) => x.label === last.label && JSON.stringify(x.ref) === JSON.stringify(mRef));
      if (!dup) {
        if (measureItems.length >= 2) measureItems = [measureItems[1]!, { label: measureItemLabel(last), ref: mRef }];
        else measureItems = [...measureItems, { label: measureItemLabel(last), ref: mRef }];
        void runMeasureEvaluation();
      }
    }
    return;
  }

  if (evalPanel === "refPlane" && items.length > 0) {
    const pl = items.find((i) => i.kind === "plane");
    const fc = items.find((i) => i.kind === "face" && i.faceRef);
    if (pl?.planeKey) {
      refPlaneDraft = { ...refPlaneDraft, base: pl.planeKey, baseFace: undefined };
      renderProps();
    } else if (fc?.faceRef) {
      refPlaneDraft = { ...refPlaneDraft, base: "实体面", baseFace: { ...fc.faceRef, topoId: fc.topoId } };
      renderProps();
    }
    return;
  }

  if (!draft) return;
  if (draft.kind === "fillet" || draft.kind === "chamfer") {
    const edges = items
      .filter((i) => i.kind === "edge" && i.edgeRef)
      .map((i) => edgeRefWithTopo(i.edgeRef!, i.topoId));
    if (edges.length > 0 || items.length === 0) {
      draft = { ...draft, edges };
      schedulePreview();
      renderProps();
    }
  } else if (draft.kind === "shell") {
    const faces = items
      .filter((i) => i.kind === "face" && i.faceRef)
      .map((i) => ({ ...i.faceRef!, topoId: i.topoId }));
    if (faces.length > 0 || items.length === 0) {
      draft = { ...draft, faces };
      schedulePreview();
      renderProps();
    }
  } else if (draft.kind === "draft") {
    const faces = items
      .filter((i) => i.kind === "face" && i.faceRef)
      .map((i) => ({ ...i.faceRef!, topoId: i.topoId }));
    if (faces.length > 0 || items.length === 0) {
      draft = { ...draft, faces, targetFaces: faces };
      schedulePreview();
      renderProps();
    }
  } else if (draft.kind === "mirror") {
    const pl = items.find((i) => i.kind === "plane" && i.planeKey);
    const fc = items.find((i) => i.kind === "face" && i.faceRef);
    if (pl?.planeKey) {
      draft = {
        ...draft,
        mirrorPlane: (pl.planeKey === "Top" || pl.planeKey === "Right" ? pl.planeKey : "Front") as "Front" | "Top" | "Right",
        refPlaneId: pl.planeKey !== "Front" && pl.planeKey !== "Top" && pl.planeKey !== "Right" ? pl.planeKey : undefined,
        mirrorPlaneFace: undefined,
      };
      schedulePreview();
      renderProps();
    } else if (fc?.faceRef) {
      draft = { ...draft, mirrorPlaneFace: { ...fc.faceRef, topoId: fc.topoId } };
      schedulePreview();
      renderProps();
    }
  }
}

function showPartSelectionToolbar(clientX: number, clientY: number) {
  const first = vpSelection[0];
  if (!first) return;
  const actions: ContextAction[] = [];
  if (first.kind === "face") {
    actions.push(
      { id: "sketch:new", label: "草图绘制", icon: "sketch" },
      { id: "view:normalTo", label: "正视于", icon: "normalTo" },
      { id: "feature:shell", label: "抽壳", icon: "shell" },
      { id: "evaluate:measure", label: "测量", icon: "measure" },
    );
  } else if (first.kind === "edge") {
    actions.push(
      { id: "feature:fillet", label: "圆角", icon: "fillet" },
      { id: "feature:chamfer", label: "倒角", icon: "chamfer" },
      { id: "evaluate:measure", label: "测量", icon: "measure" },
    );
  } else if (first.kind === "plane") {
    actions.push(
      { id: "sketch:new", label: "草图绘制", icon: "sketch" },
      { id: "view:normalTo", label: "正视于", icon: "normalTo" },
    );
  }
  if (actions.length > 0) {
    showContextToolbar(actions, clientX, clientY, (act) => void runCommand(act));
  }
}

function openViewportContextMenu(hit: ViewportPick | null, clientX: number, clientY: number) {
  const items: ContextMenuItem[] = [];
  if (snap?.sketch) {
    items.push(
      { id: "sketch:finish", label: "退出并保存草图", icon: "exitSketch" },
      { id: "sketch:cancel", label: "放弃草图修改", icon: "cancel" },
      { separator: true },
      { id: "sketch:dimension", label: "智能尺寸", icon: "dimension", shortcut: "D" },
      { id: "sketch:trim", label: "强力剪裁", icon: "trim" },
      { id: "sketch:offset", label: "等距实体", icon: "offset" },
      { id: "sketch:convert", label: "转换实体引用", icon: "convert" },
    );
    if (sketch.selection.length > 0) {
      items.push(
        { separator: true },
        { id: "sketch:construction", label: "切换构造几何体", icon: "construction" },
        { id: "edit:delete", label: "删除所选实体", icon: "trash", shortcut: "Del", danger: true },
      );
    }
  } else if (hit && hit.kind === "face") {
    const picked = pickToSelectionItem(hit);
    if (picked && !vpSelection.some((s) => s.kind === picked.kind && s.id === picked.id)) {
      applyViewportSelection([picked], true);
    }
    items.push(
      { id: "sketch:new", label: "在面上新建草图", icon: "sketch" },
      { id: "view:normalTo", label: "正视于", icon: "normalTo", shortcut: "Ctrl+8" },
      { separator: true },
      { id: "feature:shell", label: "抽壳…", icon: "shell" },
      { id: "feature:draft", label: "拔模…", icon: "draft" },
      { id: "evaluate:measure", label: "测量", icon: "measure" },
    );
  } else if (hit && hit.kind === "edge") {
    const picked = pickToSelectionItem(hit);
    if (picked && !vpSelection.some((s) => s.kind === picked.kind && s.id === picked.id)) {
      applyViewportSelection([picked], true);
    }
    items.push(
      { id: "feature:fillet", label: "圆角…", icon: "fillet" },
      { id: "feature:chamfer", label: "倒角…", icon: "chamfer" },
      { id: "ref:axis", label: "以此边线建基准轴", icon: "refAxis" },
      { id: "evaluate:measure", label: "测量", icon: "measure" },
    );
  } else if (hit && hit.kind === "plane") {
    const key = hit.planeKey ?? hit.id;
    items.push(
      { id: `sketch:${key}`, label: "新建草图", icon: "sketch" },
      { id: "view:normalTo", label: "正视于", icon: "normalTo" },
      { id: `vis:toggle:plane:${key}`, label: "隐藏基准面", icon: "eye" },
    );
  } else {
    items.push(
      { id: "view:fit", label: "适合窗口", icon: "viewFit", shortcut: "F" },
      { id: "view:orient", label: "视图定向…", icon: "viewOrient", shortcut: "Space" },
      { id: "view:section", label: sectionCfg.enabled ? "关闭剖面视图" : "剖面视图…", icon: "section" },
      { separator: true },
      { id: "style:shadedEdges", label: "带边线上色", icon: "shadedEdges", checked: displayStyle === "shadedEdges" },
      { id: "style:shaded", label: "上色", icon: "shaded", checked: displayStyle === "shaded" },
      { id: "style:hlv", label: "消除隐藏线", icon: "hlv", checked: displayStyle === "hlv" },
      { id: "style:hidden", label: "隐藏线可见", icon: "hidden", checked: displayStyle === "hidden" },
      { id: "style:wire", label: "线架图", icon: "wire", checked: displayStyle === "wire" },
    );
  }
  showContextMenu(items, clientX, clientY, (cmd) => void runCommand(cmd));
}

// ---- Boot & Snapshot Application ------------------------------------------

async function boot() {
  initManagerResizer();
  bindChrome();
  window.addEventListener("keydown", onKey);

  snap = (await Solid.state()) as SnapshotEx;
  cachedBodies = snap.bodies ?? [];
  lastBodyRev = snap.bodyRev || 1;
  render();

  events.command.on((cmd) => void runCommand(cmd));
  events.documentChanged.on(async (rev) => {
    if (snap && rev <= snap.revision) return;
    apply((await Solid.stateFor(lastBodyRev)) as SnapshotEx);
  });

  if (snap.sketches.length === 0) {
    toast($("#toast"), "选择基准面并新建草图，然后拉伸生成实体", false);
  }
}

function apply(nextRaw: Snapshot) {
  const next = nextRaw as SnapshotEx;
  const wasSketch = snap?.sketch?.id ?? null;
  if (next.bodiesOmitted) {
    next.bodies = cachedBodies;
  } else {
    cachedBodies = next.bodies ?? [];
    lastBodyRev = next.bodyRev || lastBodyRev;
  }
  snap = next;
  if (!wasSketch && next.sketch) {
    tab = "sketch";
    evalPanel = null;
    draft = null;
    vpSelection = [];
    selectedFace = null;
    selectedEdges = [];
    selectedTreeKeys = [];
    selectedTreePrimary = "";
    hideContextToolbar();
    managerTab = "props";
  } else if (wasSketch && !next.sketch && tab === "sketch") {
    tab = "features";
    if (!draft && !evalPanel) managerTab = "tree";
  }
  render();
  if (next.message) showToast(next.message, (next.warnings?.length ?? 0) > 0);
}

function showToast(err: unknown, warn = true) {
  const text = err instanceof Error ? err.message : String(err);
  toast($("#toast"), text, warn);
}

function bindChrome() {
  $("#tabs").addEventListener("click", (e) => {
    const b = (e.target as HTMLElement).closest<HTMLElement>("[data-tab]");
    if (!b) return;
    tab = b.dataset.tab as Tab;
    renderTopCommandBar();
  });

  $("#commands").addEventListener("click", (e) => {
    const b = (e.target as HTMLElement).closest<HTMLElement>("[data-command]");
    if (!b || (b as HTMLButtonElement).disabled) return;
    void runCommand(b.dataset.command!);
  });

  const filterInput = $<HTMLInputElement>("#tree-filter");
  const filterClear = $<HTMLButtonElement>("#tree-filter-clear");
  filterInput.addEventListener("input", () => {
    filterClear.hidden = !filterInput.value.trim();
    renderTreePanel();
  });
  filterClear.addEventListener("click", () => {
    filterInput.value = "";
    filterClear.hidden = true;
    renderTreePanel();
  });
}

// ---- Rendering ------------------------------------------------------------

function expandHiddenIdsForViewport(ids?: string[]): Set<string> {
  const out = new Set<string>(ids ?? []);
  for (const key of out) {
    if (key.startsWith("body:")) out.add(key.slice("body:".length));
    else if (key.startsWith("refPlane:")) {
      const id = key.slice("refPlane:".length);
      out.add(id);
      out.add(`plane:${id}`);
    } else if (key.startsWith("refAxis:")) {
      out.add(key.slice("refAxis:".length));
    } else if (key.startsWith("plane:")) {
      out.add(key.slice("plane:".length));
    } else if (key.startsWith("sketch:")) {
      out.add(key.slice("sketch:".length));
    }
  }
  return out;
}

function currentUIOptions() {
  return {
    snapshot: snap!,
    tab,
    selected: selectedTreePrimary,
    selectedKeys: selectedTreeKeys,
    expandedKeys: Array.from(expandedKeys),
    filter: $<HTMLInputElement>("#tree-filter")?.value ?? "",
    sketchTools: !!snap?.sketch,
    activeTool: SKETCH_TOOL_TO_CMD[activeTool] ?? activeTool,
    propertyPanel: draft ? draft.kind : evalPanel ?? "",
    allowTabSwitchInSketch: true,
    displayPaneOpen,
    rollbackAfterId: snap?.rollbackAfter || null,
    hiddenIds: expandHiddenIdsForViewport(snap?.hiddenIds),
    bodyAppearances,
    units: currentUnits(),
    displayStyle,
    visibility,
    enabledCommands: ENABLED_COMMANDS,
  };
}

function render() {
  if (!snap) return;
  const units = currentUnits();

  renderTopBar(
    {
      snapshot: snap,
      displayStyle,
      visibility,
      needsRebuild: false,
      platform: snap.platform,
    },
    (cmd) => void runCommand(cmd),
  );

  renderTopCommandBar();

  renderManagerTabs(managerTab, displayPaneOpen, {
    switchTab(panel) {
      managerTab = panel;
      renderManagerTabs(managerTab, displayPaneOpen, { switchTab: () => {}, toggleDisplayPane: () => {} });
      renderLeftPanels();
    },
    toggleDisplayPane() {
      displayPaneOpen = !displayPaneOpen;
      render();
    },
  });

  renderLeftPanels();
  renderHeadsUp();
  renderConfirmCornerOverlay();
  renderBreadcrumbBar();
  renderStatusBarUI(units);

  renderTaskPane(
    {
      activeTab: taskPaneTab,
      snapshot: snap,
      units,
      scenePreset,
    },
    {
      selectTab(nextTab) {
        taskPaneTab = nextTab;
        renderTaskPane(
          { activeTab: nextTab, snapshot: snap!, units: currentUnits(), scenePreset },
          { selectTab: (t) => { taskPaneTab = t; render(); }, onCommand: (c) => void runCommand(c) },
        );
      },
      onCommand(cmd) {
        void runCommand(cmd);
      },
    },
  );

  vp.setSnapshot(snap);
  vp.setVisibility({
    planes: visibility.planes,
    refPlanes: visibility.planes,
    axes: visibility.axes,
    origin: visibility.origin,
    sketches: visibility.sketches,
    dimensions: visibility.dimensions,
    relations: visibility.relations,
    hiddenIds: expandHiddenIdsForViewport(snap.hiddenIds),
  });
  for (const [bid, color] of Object.entries(bodyAppearances)) {
    vp.setBodyAppearance(bid, { color });
  }
  vp.setDisplayStyle(displayStyle);
  vp.setSelection(vpSelection);
  vp.setSketchMode(snap.sketch ?? null, true);
  renderDimLabels();
  $("#sketch-hud").hidden = true;
}

function renderTopCommandBar() {
  if (!snap) return;
  const cmdRoot = $("#commands");
  const tabsRoot = $("#tabs");
  cmdRoot.replaceChildren();
  tabsRoot.replaceChildren();
  renderCommandBar(cmdRoot, tabsRoot, currentUIOptions(), (cmd) => void runCommand(cmd));
}

function renderLeftPanels() {
  if (!snap) return;
  renderTreePanel();
  renderProps();
  renderConfigPanel($("#panel-config"), snap);
  renderDimXpertPanel($("#panel-dimxpert"), snap, (sketchId, dimId, val) => {
    void editDimFromDimXpert(sketchId, dimId, val);
  });
  renderDisplayPanel(
    $("#panel-display"),
    snap,
    { displayStyle, scenePreset, visibility },
    (cmd) => void runCommand(cmd),
  );
}

async function editDimFromDimXpert(sketchId: string, dimId: string, val: number) {
  try {
    if (snap?.sketch?.id !== sketchId) {
      apply(await Solid.editSketch(sketchId));
    }
    apply(await Solid.updateDimension(dimId, val));
  } catch (err) {
    showToast(err, true);
  }
}

function renderTreePanel() {
  if (!snap) return;
  renderTree($("#tree"), currentUIOptions(), {
    select(id, kind, additive) {
      const key = canonicalTreeKey(kind, id);
      if (additive) {
        selectedTreeKeys = selectedTreeKeys.includes(key)
          ? selectedTreeKeys.filter((k) => k !== key)
          : [...selectedTreeKeys, key];
        selectedTreePrimary = key;
      } else {
        selectedTreeKeys = [key];
        selectedTreePrimary = key;
      }
      syncTreeSelectionToViewport(id, kind);
      renderTreePanel();
      renderBreadcrumbBar();
      if (!snap?.sketch && !draft && !evalPanel && !additive) {
        const row = document.querySelector<HTMLElement>(`#tree .node[data-key="${CSS.escape(key)}"]`);
        if (row) {
          const r = row.getBoundingClientRect();
          showTreeSelectionToolbar(id, kind, r.right + 8, r.top + 8);
        }
      }
    },
    activate(id, kind) {
      if (kind === "sketch") {
        void Solid.editSketch(id).then((s) => {
          selectedTreePrimary = `sketch:${id}`;
          selectedTreeKeys = [selectedTreePrimary];
          apply(s);
        }).catch((err) => showToast(err, true));
      } else if (kind === "feature") {
        void openEditFeature(id);
      } else if (kind === "plane" || kind === "refPlane") {
        void Solid.beginSketch(id).then(apply).catch((err) => showToast(err, true));
      }
    },
    editSketch(id) {
      void Solid.editSketch(id).then(apply).catch((err) => showToast(err, true));
    },
    editFeature(id) {
      void openEditFeature(id);
    },
    beginSketch(plane) {
      void Solid.beginSketch(plane).then(apply).catch((err) => showToast(err, true));
    },
    deleteNode(id, kind) {
      void deleteTreeNode(id, kind);
    },
    toggleSuppress(id) {
      void Solid.toggleSuppress(id).then(apply).catch((err) => showToast(err, true));
    },
    renameNode(id, kind, newName) {
      void Solid.renameItem(kind, id, newName).then(apply).catch((err) => showToast(err, true));
    },
    toggleExpand(key) {
      if (expandedKeys.has(key)) expandedKeys.delete(key);
      else expandedKeys.add(key);
      renderTreePanel();
    },
    toggleVisibility(id, kind) {
      const hidden = expandHiddenIdsForViewport(snap?.hiddenIds);
      const isHidden = hidden.has(`${kind}:${id}`) || hidden.has(id);
      void Solid.setVisible(kind, id, isHidden).then(apply).catch((err) => showToast(err, true));
    },
    cycleAppearance(id) {
      const cur = bodyAppearances[id] ?? BODY_COLOR_SWATCHES[0]!;
      const idx = BODY_COLOR_SWATCHES.indexOf(cur);
      const next = BODY_COLOR_SWATCHES[(idx + 1) % BODY_COLOR_SWATCHES.length]!;
      bodyAppearances = { ...bodyAppearances, [id]: next };
      vp.setBodyAppearance(id, { color: next });
      renderTreePanel();
    },
    setRollback(afterFeatureId) {
      void Solid.rollbackTo(afterFeatureId).then(apply).catch((err) => showToast(err, true));
    },
    normalTo(id, kind) {
      if (kind === "plane" || kind === "refPlane") {
        const pl = resolvePlaneByKey(id);
        if (pl) vp.normalTo(pl, true);
      }
    },
    contextMenu(id, kind, clientX, clientY) {
      openTreeContextMenu(id, kind, clientX, clientY);
    },
  });
}

function canonicalTreeKey(kind: string, id: string): string {
  if (kind === "part" || kind === "origin" || kind === "material") return kind;
  return `${kind}:${id}`;
}

function resolvePlaneByKey(key: string) {
  if (key === "Front") return { origin: { x: 0, y: 0, z: 0 }, xdir: { x: 1, y: 0, z: 0 }, ydir: { x: 0, y: 1, z: 0 } };
  if (key === "Top") return { origin: { x: 0, y: 0, z: 0 }, xdir: { x: 1, y: 0, z: 0 }, ydir: { x: 0, y: 0, z: -1 } };
  if (key === "Right") return { origin: { x: 0, y: 0, z: 0 }, xdir: { x: 0, y: 0, z: -1 }, ydir: { x: 0, y: 1, z: 0 } };
  const rp = (snap?.refPlanes ?? []).find((p) => p.id === key);
  return rp ? { origin: rp.origin, xdir: rp.xdir, ydir: rp.ydir } : null;
}

function syncTreeSelectionToViewport(id: string, kind: string) {
  if (kind === "plane" || kind === "refPlane") {
    const pl = resolvePlaneByKey(id);
    if (pl) {
      vpSelection = [{ kind: "plane", id, planeKey: id, plane: pl, label: planeLabelForKey(id) }];
      vp.setSelection(vpSelection);
      if (evalPanel === "pickPlane") {
        void Solid.beginSketch(id).then(apply).catch((err) => showToast(err, true));
      }
      if (evalPanel === "refPlane") {
        refPlaneDraft = { ...refPlaneDraft, base: id, baseFace: undefined };
        renderProps();
      }
    }
  } else if (kind === "body") {
    vpSelection = [{ kind: "body", id, bodyId: id, label: "实体" }];
    vp.setSelection(vpSelection);
  } else {
    vpSelection = [];
    selectedFace = null;
    selectedEdges = [];
    vp.setSelection([]);
  }
}

function showTreeSelectionToolbar(id: string, kind: string, x: number, y: number) {
  const actions: ContextAction[] = [];
  if (kind === "plane" || kind === "refPlane") {
    actions.push(
      { id: `sketch:${id}`, label: "草图绘制", icon: "sketch" },
      { id: "tree:normalTo", label: "正视于", icon: "normalTo" },
    );
  } else if (kind === "sketch") {
    actions.push(
      { id: "tree:edit", label: "编辑草图", icon: "sketch" },
      { id: "feature:extrude", label: "拉伸", icon: "extrude" },
      { id: "tree:delete", label: "删除", icon: "trash", danger: true },
    );
  } else if (kind === "feature") {
    actions.push(
      { id: "tree:edit", label: "编辑特征", icon: "extrude" },
      { id: "tree:suppress", label: "压缩", icon: "cancel" },
      { id: "tree:delete", label: "删除", icon: "trash", danger: true },
    );
  }
  if (actions.length === 0) return;
  showContextToolbar(actions, x, y, (act) => {
    if (act === "tree:normalTo") {
      const pl = resolvePlaneByKey(id);
      if (pl) vp.normalTo(pl, true);
    } else if (act === "tree:edit") {
      if (kind === "sketch") void Solid.editSketch(id).then(apply).catch((err) => showToast(err, true));
      else if (kind === "feature") void openEditFeature(id);
    } else if (act === "tree:suppress") {
      void Solid.toggleSuppress(id).then(apply).catch((err) => showToast(err, true));
    } else if (act === "tree:delete") {
      void deleteTreeNode(id, kind);
    } else {
      void runCommand(act);
    }
  });
}

function openTreeContextMenu(id: string, kind: string, clientX: number, clientY: number) {
  const key = canonicalTreeKey(kind, id);
  const hidden = expandHiddenIdsForViewport(snap?.hiddenIds);
  const isHidden = hidden.has(key) || hidden.has(id);
  const items: ContextMenuItem[] = [];

  if (kind === "plane" || kind === "refPlane") {
    items.push(
      { id: "tree:sketch", label: "新建草图", icon: "sketch" },
      { id: "tree:normalTo", label: "正视于", icon: "normalTo" },
      { id: "tree:vis", label: isHidden ? "显示基准面" : "隐藏基准面", icon: "eye" },
    );
    if (kind === "refPlane") {
      items.push(
        { id: "tree:rename", label: "重命名", icon: "properties", shortcut: "F2" },
        { separator: true },
        { id: "tree:delete", label: "删除基准面", icon: "trash", danger: true },
      );
    }
  } else if (kind === "refAxis") {
    items.push(
      { id: "tree:vis", label: isHidden ? "显示基准轴" : "隐藏基准轴", icon: "eye" },
      { id: "tree:rename", label: "重命名", icon: "properties", shortcut: "F2" },
      { separator: true },
      { id: "tree:delete", label: "删除基准轴", icon: "trash", danger: true },
    );
  } else if (kind === "sketch") {
    const editingThis = snap?.sketch?.id === id;
    items.push(
      editingThis
        ? { id: "sketch:finish", label: "退出并保存草图", icon: "exitSketch" }
        : { id: "tree:edit", label: "编辑草图", icon: "sketch" },
      { id: "tree:vis", label: isHidden ? "显示草图" : "隐藏草图", icon: "eye" },
      { id: "tree:exportDxf", label: "导出 DXF…", icon: "export" },
      { id: "tree:rename", label: "重命名", icon: "properties", shortcut: "F2" },
      { separator: true },
      { id: "tree:delete", label: "删除草图", icon: "trash", danger: true },
    );
  } else if (kind === "feature") {
    const feat = snap?.features.find((f) => f.id === id);
    items.push(
      { id: "tree:edit", label: "编辑特征", icon: "extrude" },
      ...(feat?.sketchId ? [{ id: "tree:editSketch", label: "编辑草图", icon: "sketch" }] : []),
      { id: "tree:suppress", label: feat?.suppressed ? "解除压缩" : "压缩", icon: "cancel" },
      { id: "tree:rollbackHere", label: "退回到此处", icon: "rebuild" },
      ...(snap?.rollbackAfter ? [{ id: "tree:rollbackEnd", label: "退回到结尾", icon: "rebuild" }] : []),
      { id: "tree:rename", label: "重命名", icon: "properties", shortcut: "F2" },
      { separator: true },
      { id: "tree:delete", label: "删除特征", icon: "trash", danger: true },
    );
  } else if (kind === "body") {
    items.push(
      { id: "tree:vis", label: isHidden ? "显示实体" : "隐藏实体", icon: "eye" },
      { id: "tree:color", label: "切换外观颜色", icon: "appearance" },
    );
  } else if (kind === "part") {
    items.push(
      { id: "tree:rename", label: "重命名零件", icon: "properties", shortcut: "F2" },
      { id: "rebuild", label: "重建模型", icon: "rebuild", shortcut: "Ctrl+B" },
    );
  }
  if (items.length === 0) return;

  showContextMenu(items, clientX, clientY, (act) => {
    if (act === "tree:sketch") void Solid.beginSketch(id).then(apply).catch((err) => showToast(err, true));
    else if (act === "tree:normalTo") {
      const pl = resolvePlaneByKey(id);
      if (pl) vp.normalTo(pl, true);
    } else if (act === "tree:vis") void Solid.setVisible(kind, id, isHidden).then(apply).catch((err) => showToast(err, true));
    else if (act === "tree:exportDxf") void Solid.exportSketchDXF(id).then(() => Solid.stateFor(lastBodyRev)).then(apply).catch((err) => showToast(err, true));
    else if (act === "tree:rename") startInlineRenameForNode(id, kind);
    else if (act === "tree:delete") void deleteTreeNode(id, kind);
    else if (act === "tree:edit") {
      if (kind === "sketch") void Solid.editSketch(id).then(apply).catch((err) => showToast(err, true));
      else if (kind === "feature") void openEditFeature(id);
    } else if (act === "tree:editSketch") {
      const feat = snap?.features.find((f) => f.id === id);
      if (feat?.sketchId) void Solid.editSketch(feat.sketchId).then(apply).catch((err) => showToast(err, true));
    } else if (act === "tree:suppress") void Solid.toggleSuppress(id).then(apply).catch((err) => showToast(err, true));
    else if (act === "tree:rollbackHere") void Solid.rollbackTo(id).then(apply).catch((err) => showToast(err, true));
    else if (act === "tree:rollbackEnd") void Solid.rollbackTo("").then(apply).catch((err) => showToast(err, true));
    else if (act === "tree:color") {
      const cur = bodyAppearances[id] ?? BODY_COLOR_SWATCHES[0]!;
      const next = BODY_COLOR_SWATCHES[(BODY_COLOR_SWATCHES.indexOf(cur) + 1) % BODY_COLOR_SWATCHES.length]!;
      bodyAppearances = { ...bodyAppearances, [id]: next };
      vp.setBodyAppearance(id, { color: next });
      renderTreePanel();
    } else void runCommand(act);
  });
}

function currentLabelForNode(id: string, kind: string): string {
  if (!snap) return id;
  if (kind === "part") return snap.title || "零件1";
  if (kind === "sketch") return snap.sketches.find((s) => s.id === id)?.name ?? id;
  if (kind === "feature") return snap.features.find((f) => f.id === id)?.name ?? id;
  if (kind === "refPlane") return (snap.refPlanes ?? []).find((p) => p.id === id)?.name ?? id;
  if (kind === "refAxis") return (snap.refAxes ?? []).find((a) => a.id === id)?.name ?? id;
  return id;
}

function startInlineRenameForNode(id: string, kind: string) {
  const key = canonicalTreeKey(kind, id);
  const currentName = currentLabelForNode(id, kind);
  startInlineTreeRename($("#tree"), key, currentName, (newName) => {
    void Solid.renameItem(kind, id, newName).then(apply).catch((err) => showToast(err, true));
  });
}

async function deleteTreeNode(id: string, kind: string) {
  try {
    if (kind === "sketch") apply(await Solid.deleteSketch(id));
    else if (kind === "feature") apply(await Solid.deleteFeature(id));
    else if (kind === "refPlane") apply(await Solid.deleteRefPlane(id));
    else if (kind === "refAxis") apply(await Solid.deleteRefAxis(id));
  } catch (err) {
    showToast(err, true);
  }
}

// ---- PropertyManager ------------------------------------------------------

function renderProps() {
  if (!snap) return;
  const panel = $("#panel-props");
  const units = currentUnits();

  if (evalPanel === "pickPlane") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderPlanePickPanel(
      panel,
      (plane) => {
        evalPanel = null;
        void runCommand(`sketch:${plane}`);
      },
      () => {
        evalPanel = null;
        managerTab = "tree";
        render();
      },
    );
    return;
  }

  if (evalPanel === "measure") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderMeasurePanel(
      panel,
      measureItems.map((m) => m.label),
      measureResult,
      units,
      {
        clear() {
          measureItems = [];
          measureResult = null;
          renderProps();
        },
        close() {
          evalPanel = null;
          managerTab = snap?.sketch ? "props" : "tree";
          render();
        },
      },
    );
    return;
  }

  if (evalPanel === "mass" && massResult) {
    managerTab = "props";
    renderManagerTabsOnly();
    renderMassPanel(panel, massResult, units, () => {
      evalPanel = null;
      managerTab = snap?.sketch ? "props" : "tree";
      render();
    });
    return;
  }

  if (evalPanel === "check" && checkResult) {
    managerTab = "props";
    renderManagerTabsOnly();
    const close = () => {
      evalPanel = null;
      managerTab = snap?.sketch ? "props" : "tree";
      render();
    };
    panel.replaceChildren();
    const wrap = document.createElement("div");
    wrap.className = "property";
    wrap.innerHTML = `
      <div class="pm-head">
        <div class="pm-title-row">
          <strong>检查几何体</strong>
          <div class="pm-actions"><button type="button" class="iconbtn cancel" id="pm-cancel" title="关闭">✕</button></div>
        </div>
      </div>
      <div class="pm-body">
        <div class="pm-msg-box ${checkResult.valid ? "info" : ""}"><strong>${escapeHTML(checkResult.summary)}</strong></div>
        <div class="pm-dims">
          <span>状态</span><span>${checkResult.valid ? "有效" : "异常"}</span>
          <span>实体数</span><span>${checkResult.bodyCount}</span>
          <span>三角面数</span><span>${checkResult.triangleCount}</span>
          <span>开边数</span><span>${checkResult.openEdges}</span>
          <span>反向实体</span><span>${checkResult.invertedBodies}</span>
          <span>最小体积</span><span>${checkResult.minVolume.toFixed(2)} mm³</span>
        </div>
      </div>`;
    panel.appendChild(wrap);
    wrap.querySelector("#pm-cancel")!.addEventListener("click", close);
    return;
  }

  if (evalPanel === "section") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderSectionPanel(
      panel,
      { plane: sectionCfg.plane as "Front" | "Top" | "Right", offset: sectionCfg.offset, flip: sectionCfg.flipped },
      units,
      {
        update(patch) {
          const pl = (patch.plane ?? sectionCfg.plane) as "Front" | "Top" | "Right";
          const normal = pl === "Top" ? { x: 0, y: 1, z: 0 } : pl === "Right" ? { x: 1, y: 0, z: 0 } : { x: 0, y: 0, z: 1 };
          const nextOffset = patch.offset !== undefined
            ? patch.offset
            : pl !== sectionCfg.plane
              ? computeDefaultSectionOffset(normal)
              : sectionCfg.offset;
          sectionCfg = {
            enabled: true,
            plane: pl,
            normal,
            offset: nextOffset,
            flipped: patch.flip ?? sectionCfg.flipped,
          };
          vp.setSectionView(sectionCfg);
          renderProps();
        },
        ok() {
          evalPanel = null;
          managerTab = "tree";
          confirmAtCursor = null;
          render();
        },
        cancel() {
          evalPanel = null;
          sectionCfg = { ...sectionCfg, enabled: false };
          vp.setSectionView(null);
          managerTab = "tree";
          confirmAtCursor = null;
          render();
        },
      },
    );
    return;
  }

  if (evalPanel === "refPlane") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderRefPlanePanel(
      panel,
      { base: refPlaneDraft.base, offset: refPlaneDraft.offset, flip: refPlaneDraft.flip, count: refPlaneDraft.count },
      units,
      {
        update(patch) {
          refPlaneDraft = { ...refPlaneDraft, ...patch };
          renderProps();
        },
        ok() {
          void commitRefPlanes();
        },
        cancel() {
          evalPanel = null;
          managerTab = "tree";
          confirmAtCursor = null;
          render();
        },
      },
    );
    return;
  }

  if (draft) {
    managerTab = "props";
    renderManagerTabsOnly();
    if (draft.kind === "hole" && holeStandardsCache === null) {
      holeStandardsCache = [];
      void Solid.holeStandards().then((stds) => {
        holeStandardsCache = stds;
        if (draft?.kind === "hole") renderProps();
      }).catch(() => {});
    }
    const handlers: FeaturePanelHandlers & { holeStandards?: HoleStandardSpec[] } = {
      units,
      holeStandards: holeStandardsCache ?? [],
      update(patch) {
        draft = { ...draft!, ...patch };
        syncSelectionFilterToDraft(draft);
        schedulePreview();
        renderProps();
      },
      ok() {
        void commitFeature();
      },
      cancel() {
        cancelFeaturePM();
      },
      pickSource(slot) {
        if (!draft) return;
        draft = { ...draft, activeSlot: slot };
        syncSelectionFilterToDraft(draft);
        renderProps();
      },
      togglePreview(visible) {
        if (!visible) vp.clearGhostPreview();
        else schedulePreview();
      },
    };
    renderFeaturePanel(panel, snap, draft, handlers);
    return;
  }

  if (snap.sketch) {
    managerTab = "props";
    renderManagerTabsOnly();
    renderSketchPanel(panel, snap, snap.sketch, {
      units,
      activeTool: SKETCH_TOOL_TO_CMD[activeTool] ?? activeTool,
      selectedIds: sketch.selection,
      selectedPoints: sketch.selectedPoints,
      toolOptions: sketchOpts,
      updateToolOptions(patch) {
        sketchOpts = { ...sketchOpts, ...patch };
        if (patch.construction !== undefined) sketch.setConstruction(patch.construction);
        if (patch.polygonSides !== undefined) sketch.sides = patch.polygonSides;
        if (patch.polygonInscribed !== undefined) sketch.inscribed = patch.polygonInscribed;
        if (patch.slotWidth !== undefined) sketch.slotWidth = patch.slotWidth;
        if (patch.offsetDistance !== undefined) sketch.offsetDistance = patch.offsetDistance;
        if (patch.offsetBidirectional !== undefined) sketch.offsetBothSides = patch.offsetBidirectional;
        if (patch.filletRadius !== undefined) sketch.filletRadius = patch.filletRadius;
        if (patch.chamferDistance !== undefined) sketch.chamferDistance = patch.chamferDistance;
        if (patch.rectMode) {
          const map: Record<string, Tool> = {
            corner: "rect",
            center: "centerRect",
            threePt: "threePtRect",
            parallelogram: "parallelogram",
          };
          const nextTool = map[patch.rectMode] ?? "rect";
          activeTool = nextTool;
          sketch.setTool(nextTool);
        }
        renderProps();
      },
      selectRelation(id) {
        sketch.selectedRelId = id;
        if (snap?.sketch) sketch.syncAnnotations(snap.sketch);
      },
      deleteRelation(id) {
        void Solid.deleteConstraint(id).then(apply).catch((err) => showToast(err, true));
      },
      editDimension(id, value) {
        void Solid.updateDimension(id, value).then(apply).catch((err) => showToast(err, true));
      },
      openInlineDimension(id, _value) {
        const lp = vp.getLastPointer();
        void editDimensionInline(id, lp.clientX || window.innerWidth * 0.45, lp.clientY || window.innerHeight * 0.45);
      },
      relation(kind) {
        applyRelation(kind);
      },
      toggleConstruction(ids) {
        void Solid.toggleConstruction(ids).then(apply).catch((err) => showToast(err, true));
      },
      updateEntityPoints(id, pts, radius) {
        void Solid.setEntityPoints(id, pts, radius).then(apply).catch((err) => showToast(err, true));
      },
      finish() {
        void runCommand("sketch:finish");
      },
      cancel() {
        void runCommand("sketch:cancel");
      },
      setTool(t) {
        void runCommand(t.includes(":") ? t : `sketch:${t}`);
      },
    });
    return;
  }

  panel.replaceChildren();
  const hint = document.createElement("div");
  hint.className = "property";
  hint.innerHTML = `<div class="pm-note">属性管理器没有活动命令。</div>
    <div class="pm-note">常用流程：选择基准面 → 草图绘制 → 画闭合轮廓 → 退出草图 → 拉伸凸台/基体。</div>
    <div class="pm-note">快捷键：S 快捷栏 · Space 视图定向 · W 搜索命令 · L/R/C/A/D 草图工具 · F2 重命名。</div>`;
  panel.appendChild(hint);
}

function renderManagerTabsOnly() {
  renderManagerTabs(managerTab, displayPaneOpen, {
    switchTab(panel) {
      managerTab = panel;
      renderManagerTabsOnly();
      renderLeftPanels();
    },
    toggleDisplayPane() {
      displayPaneOpen = !displayPaneOpen;
      render();
    },
  });
}

function renderHeadsUp() {
  renderHeadsUpToolbar(
    $("#headsup-bar"),
    {
      displayStyle,
      visibility,
      sectionActive: sectionCfg.enabled,
      canPrevView: vp.canPreviousView(),
      scenePreset,
    },
    (cmd) => void runCommand(cmd),
  );
}

function renderConfirmCornerOverlay() {
  const mode: "none" | "sketch" | "feature" = snap?.sketch
    ? "sketch"
    : draft || evalPanel === "section" || evalPanel === "refPlane"
      ? "feature"
      : "none";
  renderConfirmationCorner(
    $("#confirm-corner"),
    mode,
    {
      ok() {
        confirmAtCursor = null;
        if (snap?.sketch) void runCommand("sketch:finish");
        else if (draft) void commitFeature();
        else if (evalPanel === "section") { evalPanel = null; managerTab = "tree"; render(); }
        else if (evalPanel === "refPlane") void commitRefPlanes();
      },
      cancel() {
        confirmAtCursor = null;
        if (snap?.sketch) void runCommand("sketch:cancel");
        else if (draft) cancelFeaturePM();
        else if (evalPanel === "section") {
          evalPanel = null;
          sectionCfg = { ...sectionCfg, enabled: false };
          vp.setSectionView(null);
          managerTab = "tree";
          render();
        } else if (evalPanel === "refPlane") {
          evalPanel = null;
          managerTab = "tree";
          render();
        }
      },
    },
    confirmAtCursor,
  );
}

function renderBreadcrumbBar() {
  if (!snap) return;
  const items: BreadcrumbItem[] = [{ id: "part", kind: "part", label: snap.title || "零件1" }];
  if (snap.sketch) {
    items.push({ id: snap.sketch.id, kind: "sketch", label: snap.sketch.name });
  } else if (vpSelection.length > 0) {
    const first = vpSelection[0]!;
    if (first.bodyId) items.push({ id: first.bodyId, kind: "body", label: "实体1" });
    if (first.kind === "plane") items.push({ id: first.id, kind: "plane", label: first.label ?? planeLabelForKey(first.id) });
    else if (first.kind === "face") items.push({ id: first.id, kind: "face", label: "面" });
    else if (first.kind === "edge") items.push({ id: first.id, kind: "edge", label: "边线" });
    else if (first.kind === "vertex") items.push({ id: first.id, kind: "vertex", label: "顶点" });
  } else if (selectedTreePrimary.startsWith("feature:")) {
    const fid = selectedTreePrimary.slice("feature:".length);
    const f = snap.features.find((x) => x.id === fid);
    if (f) items.push({ id: f.id, kind: "feature", label: f.name });
  }
  renderBreadcrumb($("#breadcrumb"), items, (it) => {
    if (it.kind === "feature") void openEditFeature(it.id);
    else if (it.kind === "sketch" && snap?.sketch?.id !== it.id) void Solid.editSketch(it.id).then(apply);
    else if (it.kind === "plane") syncTreeSelectionToViewport(it.id, "plane");
  });
}

function renderStatusBarUI(units: UnitSystem) {
  if (!snap) return;
  renderStatusBar(
    {
      snapshot: snap,
      units,
      cursorWorld,
      cursorSketch,
      needsRebuild: false,
    },
    {
      onUnitChange(u) {
        void Solid.setUnits(unitSystemToUnitTag(u)).then(apply).catch((err) => showToast(err, true));
      },
      onRebuild() {
        void runCommand("rebuild");
      },
    },
  );
}

function updateCursorStatusOnly() {
  const coords = document.querySelector<HTMLElement>("#stat-coords");
  if (!coords) return;
  const units = currentUnits();
  const u = unitLabel(units);
  if (cursorSketch) {
    coords.textContent = `X: ${toUserUnit(cursorSketch.x, units).toFixed(2)}  Y: ${toUserUnit(cursorSketch.y, units).toFixed(2)} ${u}`;
  } else if (cursorWorld) {
    coords.textContent = `X: ${toUserUnit(cursorWorld.x, units).toFixed(2)}  Y: ${toUserUnit(cursorWorld.y, units).toFixed(2)}  Z: ${toUserUnit(cursorWorld.z, units).toFixed(2)} ${u}`;
  }
}

function renderDimLabels() {
  vp.setLabels(sketch.buildDimensionLabels(snap?.sketch ?? null));
}

// ---- Relations, Features, Live Preview & Reference Geometry ---------------

function applyRelation(kind: string) {
  const selected = sketch.selection;
  const pts = sketch.selectedPoints;
  if (selected.length === 0 && pts.length === 0) {
    showToast("先在视图中选择草图实体或端点", true);
    return;
  }
  let refs = selected;
  let a = pts[0] ?? { entity: selected[0] ?? "", point: kind === "coincident" ? 1 : 0 };
  let b = pts[1] ?? (selected[1] ? { entity: selected[1], point: 0 } : { entity: "", point: 0 });
  let points = pts;
  if (kind === "fixed") {
    if (pts.length > 0) {
      refs = [];
      a = pts[0]!;
      b = { entity: "", point: 0 };
    } else if (selected.length > 0 && snap?.sketch) {
      const ent = entitiesOf(snap.sketch).find((e) => e.id === selected[0]);
      const hasConstr = ent && constraintsOf(snap.sketch).some((c) =>
        c.refs?.includes(ent.id) &&
        ["horizontal", "vertical", "parallel", "perpendicular", "collinear", "equal", "distance"].includes(c.kind),
      );
      if (ent && (ent.kind === "point" || hasConstr)) {
        refs = [];
        a = { entity: ent.id, point: 0 };
        b = { entity: "", point: 0 };
        points = [];
      } else {
        refs = selected;
        a = { entity: "", point: 0 };
        b = { entity: "", point: 0 };
        points = [];
      }
    }
  }
  const rel: RelationInput = {
    kind,
    refs,
    a,
    b,
    points,
  };
  Solid.addRelation(rel)
    .then((s) => {
      sketch.selection = [];
      sketch.selectedPoints = [];
      vpSelection = [];
      apply(s);
    })
    .catch((err) => showToast(err, true));
}

function syncSelectionFilterToDraft(d: FeatureDraft | null) {
  let filter: SelectionFilter = "all";
  if (d) {
    if (d.kind === "fillet" || d.kind === "chamfer") filter = "edge";
    else if (d.kind === "shell" || d.kind === "draft") filter = "face";
    else if (d.kind === "mirror") filter = "plane";
  }
  vp.setSelectionFilter(filter);
}

function draftToFeatureInput(d: FeatureDraft): FeatureInput {
  return {
    editId: editFeatureId || d.editId || d.editingFeatureId || undefined,
    kind: d.kind,
    sketchId: d.sketchId,
    op: d.op,
    depth: d.depth,
    depth2: d.depth2,
    reverse: d.reverse,
    midplane: d.midplane,
    both: d.both,
    through: d.through,
    endCondition: d.endCondition,
    thin: d.thin,
    thinType: d.thinType,
    thinThickness: d.thinThickness,
    draftOutward: d.draftOutward,
    angle: d.angle,
    angle2: d.angle2,
    axis: d.axis,
    axisEntityId: d.axisEntityId,
    diameter: d.diameter,
    counterbore: d.counterbore,
    counterboreDepth: d.counterboreDepth,
    countersink: d.countersink,
    countersinkAngle: d.countersinkAngle,
    holeType: d.holeType,
    holeStandard: d.holeStandard,
    holeSize: d.holeSize,
    sourceFeature: d.sourceFeature,
    count: d.count,
    count2: d.count2 ?? d.dir2Count,
    spacing: d.spacing,
    spacing2: d.spacing2 ?? d.dir2Spacing,
    distance: d.distance,
    distance2: d.distance2,
    radius: d.radius,
    edges: d.edges,
    draft: d.draft,
    draft2: d.draft2,
    thickness: d.thickness,
    faces: d.faces,
    targetFaces: d.targetFaces,
    pathSketchId: d.pathSketchId,
    secondSketchId: d.secondSketchId,
    profileSketchIds: d.profileSketchIds,
    guideSketchIds: d.guideSketchIds,
    twistDeg: d.twistDeg,
    mirrorPlane: d.mirrorPlane,
    mirrorPlaneFace: d.mirrorPlaneFace,
    merge: d.merge,
    scaleFactor: d.scaleFactor,
    axisRef: d.axisRef,
    tangentProp: d.tangentProp ?? d.tangentPropagation,
    combineOp: d.combineOp,
    refPlaneId: d.refPlaneId,
    refAxisId: d.refAxisId,
  };
}

function buildHandleForDraft(d: FeatureDraft) {
  if (!snap || d.kind !== "extrude" || d.through) return null;
  const sk = snap.sketches.find((s) => s.id === d.sketchId);
  if (!sk) return null;
  const xb = new THREE.Vector3(sk.plane.xdir.x, sk.plane.xdir.y, sk.plane.xdir.z).normalize();
  const yb = new THREE.Vector3(sk.plane.ydir.x, sk.plane.ydir.y, sk.plane.ydir.z).normalize();
  const nb = new THREE.Vector3().crossVectors(xb, yb).normalize();
  if (d.reverse) nb.negate();
  const ents = entitiesOf(sk);
  let cx = 0, cy = 0, cnt = 0;
  for (const e of ents) {
    for (const pt of e.pts) { cx += pt.x; cy += pt.y; cnt++; }
  }
  const orig2 = cnt > 0 ? { x: cx / cnt, y: cy / cnt } : { x: 0, y: 0 };
  const worldOrig = vp.toWorld(sk, orig2);
  return {
    id: "extrude-depth",
    origin: { x: worldOrig.x, y: worldOrig.y, z: worldOrig.z },
    dir: { x: nb.x, y: nb.y, z: nb.z },
    value: d.depth,
    min: 0.5,
    max: 2000,
    unit: "mm",
    label: "深度",
  };
}

function schedulePreview() {
  if (!draft || draft.previewVisible === false) {
    vp.clearGhostPreview();
    return;
  }
  if (previewTimer !== null) clearTimeout(previewTimer);
  previewTimer = window.setTimeout(() => {
    previewTimer = null;
    void runLivePreview();
  }, 45);
}

async function runLivePreview() {
  if (!draft || draft.previewVisible === false) return;
  const current = draft;
  const seq = ++previewReqSeq;
  try {
    const prev = await Solid.previewFeature(draftToFeatureInput(current));
    if (seq !== previewReqSeq || !draft) return;
    if (prev.bodies.length === 0 && prev.error) {
      vp.clearGhostPreview();
    } else {
      const op = prev.op === "cut" ? "cut" : prev.op === "detail" ? "detail" : "boss";
      vp.setGhostPreview({
        op,
        bodies: prev.bodies.map((b) => ({ positions: b.positions, normals: b.normals, edges: b.edges })),
        handle: buildHandleForDraft(current),
      });
    }
    const pmHost = document.querySelector<HTMLElement>("#panel-props");
    if (pmHost) showError(pmHost, prev.error ?? "");
  } catch (err) {
    if (seq !== previewReqSeq) return;
    vp.clearGhostPreview();
    const pmHost = document.querySelector<HTMLElement>("#panel-props");
    if (pmHost) showError(pmHost, err instanceof Error ? err.message : String(err));
  }
}

export async function openEditFeature(featureId: string) {
  if (!snap) return;
  try {
    const params = await Solid.getFeature(featureId);
    if (params.kind === "hole" && !holeStandardsCache) {
      try {
        holeStandardsCache = await Solid.holeStandards();
      } catch {
        holeStandardsCache = [];
      }
    }
    editFeatureId = featureId;
    evalPanel = null;
    vpSelection = [];
    selectedTreeKeys = [];
    selectedTreePrimary = "";
    hideContextToolbar();
    draft = {
      ...defaultDraft(params.kind, null, snap),
      ...params,
      editingFeatureId: featureId,
      op: (params.op === "cut" ? "cut" : "boss") as "boss" | "cut",
      axis: (params.axis === "x" || params.axis === "y" || params.axis === "z" ? params.axis : "z") as "x" | "y" | "z",
      mirrorPlane: (params.mirrorPlane === "Top" || params.mirrorPlane === "Right" ? params.mirrorPlane : "Front") as
        | "Front"
        | "Top"
        | "Right",
      dir2Count: params.count2 ?? 1,
      dir2Spacing: params.spacing2 ?? { x: 0, y: 30, z: 0 },
      tangentPropagation: params.tangentProp ?? true,
    };
    managerTab = "props";
    syncSelectionFilterToDraft(draft);
    render();
    schedulePreview();
  } catch (err) {
    showToast(err, true);
  }
}

function cancelFeaturePM() {
  draft = null;
  editFeatureId = "";
  confirmAtCursor = null;
  vp.clearGhostPreview();
  syncSelectionFilterToDraft(null);
  managerTab = snap?.sketch ? "props" : "tree";
  render();
}

async function commitFeature() {
  if (!draft) return;
  const input = draftToFeatureInput(draft);
  try {
    const next = editFeatureId
      ? await Solid.updateFeature(editFeatureId, input)
      : await Solid.addFeature(input);
    draft = null;
    editFeatureId = "";
    confirmAtCursor = null;
    selectedEdges = [];
    vpSelection = [];
    selectedTreeKeys = [];
    selectedTreePrimary = "";
    vp.clearGhostPreview();
    syncSelectionFilterToDraft(null);
    vp.setSelection([]);
    managerTab = "tree";
    apply(next);
    if (next.features.some((f) => f.error)) {
      showToast("特征重建失败，详见特征树", true);
    }
  } catch (err) {
    showToast(err, true);
    const pmHost = document.querySelector<HTMLElement>("#panel-props");
    if (pmHost) showError(pmHost, err instanceof Error ? err.message : String(err));
  }
}

async function commitRefPlanes() {
  try {
    const count = Math.max(1, Math.min(10, Math.round(refPlaneDraft.count)));
    let latest: Snapshot | null = null;
    for (let i = 0; i < count; i++) {
      const input: RefPlaneInput = {
        name: "",
        kind: "offset",
        base: refPlaneDraft.baseFace ? "" : refPlaneDraft.base || "Front",
        baseFace: refPlaneDraft.baseFace,
        offset: refPlaneDraft.offset * (i + 1),
        angle: 0,
        flip: refPlaneDraft.flip,
        origin: { x: 0, y: 0, z: 0 },
        normal: { x: 0, y: 0, z: 0 },
      };
      latest = await Solid.addRefPlane(input);
    }
    evalPanel = null;
    confirmAtCursor = null;
    managerTab = "tree";
    if (latest) apply(latest);
  } catch (err) {
    showToast(err, true);
  }
}

async function createRefAxisFromSelection() {
  const edge = vpSelection.find((i) => i.kind === "edge" && i.edgeRef);
  const verts = vpSelection.filter((i) => i.kind === "vertex" && i.point);
  const planes = vpSelection.filter((i) => i.kind === "plane" && i.planeKey);
  try {
    if (edge?.edgeRef) {
      const er = edgeRefWithTopo(edge.edgeRef, edge.topoId);
      const d = {
        x: er.b.x - er.a.x,
        y: er.b.y - er.a.y,
        z: er.b.z - er.a.z,
      };
      apply(await Solid.addRefAxis({ name: "", kind: "edge", origin: er.a, dir: d, a: er.a, b: er.b }));
      return;
    }
    if (verts.length >= 2) {
      const a = verts[0]!.point!, b = verts[1]!.point!;
      apply(await Solid.addRefAxis({ name: "", kind: "twoPoint", origin: a, dir: { x: b.x - a.x, y: b.y - a.y, z: b.z - a.z }, a, b }));
      return;
    }
    if (planes.length >= 2) {
      apply(await Solid.addRefAxis({
        name: "",
        kind: "twoPlane",
        plane1: planes[0]!.planeKey,
        plane2: planes[1]!.planeKey,
        origin: { x: 0, y: 0, z: 0 },
        dir: { x: 0, y: 0, z: 1 },
      }));
      return;
    }
    showToast("请在视图中选择一条边线、两个顶点或两个基准面以创建基准轴", true);
  } catch (err) {
    showToast(err, true);
  }
}

// ---- Measure & Mass Evaluation --------------------------------------------

function selectionItemToMeasureRef(it: SelectionItem): MeasureRef | null {
  if (it.kind === "edge" && it.edgeRef) return { kind: "edge", id: it.id, edge: edgeRefWithTopo(it.edgeRef, it.topoId) };
  if (it.kind === "face" && it.faceRef) return { kind: "face", id: it.id, face: { ...it.faceRef, topoId: it.topoId } };
  if (it.kind === "vertex" && it.point) return { kind: "point", id: it.id, point: it.point };
  if (it.kind === "plane" && it.normal && it.point) {
    return { kind: "plane", id: it.planeKey ?? it.id, point: it.point, normal: it.normal };
  }
  return null;
}

function measureItemLabel(it: SelectionItem): string {
  if (it.kind === "edge") return "边线";
  if (it.kind === "face") return "面";
  if (it.kind === "vertex") return "顶点";
  if (it.kind === "plane") return it.label ?? "基准面";
  return it.id;
}

async function runMeasureEvaluation() {
  if (measureItems.length === 0) {
    measureResult = null;
    renderProps();
    return;
  }
  try {
    const res = await Solid.measure(measureItems.map((m) => m.ref));
    measureResult = {
      summary: res.label,
      label: res.label,
      distance: res.distance,
      dx: res.dx,
      dy: res.dy,
      dz: res.dz,
      angle: res.angle,
      area: res.area,
      length: res.length,
      radius: res.radius,
    };
    renderProps();
  } catch (err) {
    showToast(err, true);
  }
}

// ---- Unified Command Dispatcher -------------------------------------------

async function startSketchFromPick(hit: ViewportPick) {
  evalPanel = null;
  activeTool = "select";
  draft = null;
  editFeatureId = "";
  confirmAtCursor = null;
  if (hit.kind === "plane" && hit.planeKey) {
    const key = hit.planeKey;
    const isStd = key === "Front" || key === "Top" || key === "Right";
    apply(await Solid.beginSketchOnPlane({
      kind: isStd ? "standard" : "refPlane",
      id: key,
      origin: hit.point,
      normal: hit.normal,
    }));
  } else {
    apply(await Solid.beginSketchOnPlane({
      kind: "face",
      id: hit.bodyId,
      topoId: hit.topoId,
      origin: hit.point,
      normal: hit.normal,
    }));
  }
}

async function runCommand(id: string) {
  if (!snap && id !== "refresh") return;
  hideAllPopups();
  try {
    if (id.startsWith("style:")) {
      displayStyle = id.slice("style:".length) as DisplayStyle;
      vp.setDisplayStyle(displayStyle);
      renderHeadsUp();
      renderLeftPanels();
      return;
    }
    if (id.startsWith("scene:")) {
      scenePreset = id.slice("scene:".length) as ScenePreset;
      vp.setScenePreset(scenePreset);
      renderHeadsUp();
      renderLeftPanels();
      return;
    }
    if (id.startsWith("vis:toggle:")) {
      const rest = id.slice("vis:toggle:".length);
      const sep = rest.indexOf(":");
      const kind = sep >= 0 ? rest.slice(0, sep) : rest;
      const objId = sep >= 0 ? rest.slice(sep + 1) : rest;
      const hidden = expandHiddenIdsForViewport(snap?.hiddenIds);
      const isHidden = hidden.has(`${kind}:${objId}`) || hidden.has(objId);
      apply(await Solid.setVisible(kind, objId, isHidden));
      return;
    }
    if (id.startsWith("vis:")) {
      const k = id.slice("vis:".length) as keyof VisibilityFlags;
      if (k in visibility) {
        visibility = { ...visibility, [k]: !visibility[k] };
        render();
      }
      return;
    }
    if (id.startsWith("appearance:")) {
      const map: Record<string, string> = {
        steel: "#b7c3cf",
        aluminum: "#d9e2ec",
        brass: "#dfc068",
        blue: "#4b8fd6",
        orange: "#e57845",
      };
      const color = map[id.slice("appearance:".length)];
      if (color && snap) {
        const targets = vpSelection.filter((s) => s.bodyId).map((s) => s.bodyId!);
        const ids = targets.length > 0 ? targets : snap.bodies.map((b) => b.id);
        for (const bid of ids) {
          bodyAppearances = { ...bodyAppearances, [bid]: color };
          vp.setBodyAppearance(bid, { color });
        }
        renderTreePanel();
      }
      return;
    }
    if (id.startsWith("taskpane:")) {
      taskPaneTab = id.slice("taskpane:".length) as TaskPaneTab;
      render();
      return;
    }
    if (id.startsWith("view:")) {
      const sub = id.slice("view:".length);
      if (sub === "fit") { vp.fit(); return; }
      if (sub === "prev") { vp.previousView(); renderHeadsUp(); return; }
      if (sub === "zoomArea") { vp.setZoomToAreaMode(true); showToast("拖动框选放大区域", false); return; }
      if (sub === "orient") {
        const lp = vp.getLastPointer();
        showViewOrientationPopup({ x: lp.clientX || window.innerWidth / 2, y: lp.clientY || window.innerHeight / 2, onCommand: (c) => void runCommand(c) });
        return;
      }
      if (sub === "section") {
        if (sectionCfg.enabled && evalPanel !== "section") {
          sectionCfg = { ...sectionCfg, enabled: false };
          vp.setSectionView(null);
          renderHeadsUp();
        } else {
          const offset = sectionCfg.enabled ? sectionCfg.offset : computeDefaultSectionOffset(sectionCfg.normal);
          sectionCfg = { ...sectionCfg, enabled: true, offset };
          vp.setSectionView(sectionCfg);
          evalPanel = "section";
          managerTab = "props";
          render();
        }
        return;
      }
      vp.setStandardViewEx(sub as StandardView | "normalTo", true);
      return;
    }

    switch (id) {
      case "new":
        if (!(await Solid.confirmDiscard())) return;
        draft = null;
        editFeatureId = "";
        evalPanel = null;
        vpSelection = [];
        selectedTreeKeys = [];
        selectedTreePrimary = "";
        selectedEdges = [];
        selectedFace = null;
        confirmAtCursor = null;
        sectionCfg = { ...sectionCfg, enabled: false };
        vp.clearGhostPreview();
        vp.setSectionView(null);
        apply(await Solid.new());
        vp.fit();
        break;

      case "open":
        if (!(await Solid.confirmDiscard())) return;
        draft = null;
        editFeatureId = "";
        evalPanel = null;
        vpSelection = [];
        selectedTreeKeys = [];
        selectedTreePrimary = "";
        selectedEdges = [];
        selectedFace = null;
        confirmAtCursor = null;
        vp.clearGhostPreview();
        apply(await Solid.open());
        vp.fit();
        break;

      case "save":
        await Solid.save();
        apply(await Solid.stateFor(lastBodyRev));
        break;

      case "saveAs":
        await Solid.saveAs();
        apply(await Solid.stateFor(lastBodyRev));
        break;

      case "exportStl":
        await Solid.exportSTL();
        apply(await Solid.stateFor(lastBodyRev));
        break;

      case "exportStep":
      case "export:step":
        await Solid.exportFile("step");
        apply(await Solid.stateFor(lastBodyRev));
        break;

      case "export3mf":
      case "export:3mf":
        await Solid.exportFile("3mf");
        apply(await Solid.stateFor(lastBodyRev));
        break;

      case "exportObj":
      case "export:obj":
        await Solid.exportFile("obj");
        apply(await Solid.stateFor(lastBodyRev));
        break;

      case "exportDxf":
      case "export:dxf": {
        const skId = snap?.sketch?.id ?? (selectedTreePrimary.startsWith("sketch:") ? selectedTreePrimary.slice(7) : snap?.sketches[0]?.id ?? "");
        await Solid.exportSketchDXF(skId);
        apply(await Solid.stateFor(lastBodyRev));
        break;
      }

      case "undo":
        apply(await Solid.undo());
        break;

      case "redo":
        apply(await Solid.redo());
        break;

      case "rebuild":
        apply(await Solid.rebuildAll());
        break;

      case "refresh":
        apply(await Solid.stateFor(0));
        break;

      case "edit:delete":
        await handleDeleteAction();
        break;

      case "sketch:Front":
      case "sketch:Top":
      case "sketch:Right":
        evalPanel = null;
        draft = null;
        editFeatureId = "";
        activeTool = "select";
        apply(await Solid.beginSketch(id.slice("sketch:".length)));
        break;

      case "sketch:new": {
        if (snap?.sketch) {
          showToast(`当前已在编辑 ${snap.sketch.name}`, false);
          return;
        }
        const selPlane = vpSelection.find((s) => s.kind === "plane" && s.planeKey);
        if (selectedTreePrimary.startsWith("plane:") || selectedTreePrimary.startsWith("refPlane:")) {
          const pk = selectedTreePrimary.split(":")[1]!;
          evalPanel = null;
          apply(await Solid.beginSketch(pk));
        } else if (selPlane?.planeKey) {
          evalPanel = null;
          apply(await Solid.beginSketch(selPlane.planeKey));
        } else if (selectedFace) {
          evalPanel = null;
          apply(await Solid.beginSketchOnPlane({
            kind: "face",
            id: selectedFace.bodyId,
            topoId: selectedFace.topoId,
            origin: selectedFace.point,
            normal: selectedFace.normal,
          }));
        } else {
          evalPanel = "pickPlane";
          managerTab = "props";
          render();
          return;
        }
        activeTool = "select";
        draft = null;
        editFeatureId = "";
        break;
      }

      case "sketch:finish":
        await flushAndEndDrag(true);
        confirmAtCursor = null;
        activeTool = "select";
        sketch.setTool("select");
        apply(await Solid.finishSketch());
        break;

      case "sketch:cancel":
        await flushAndEndDrag(false);
        confirmAtCursor = null;
        activeTool = "select";
        sketch.setTool("select");
        apply(await Solid.cancelSketch());
        break;

      case "sketch:relations":
        if (!snap?.sketch) {
          showToast("请先开始或编辑草图", true);
          return;
        }
        managerTab = "props";
        render();
        break;

      case "sketch:construction":
        if (!snap?.sketch) {
          showToast("请先开始或编辑草图", true);
          return;
        }
        if (sketch.selection.length > 0) {
          apply(await Solid.toggleConstruction(sketch.selection));
        } else {
          const next = !sketch.construction;
          sketch.setConstruction(next);
          sketchOpts = { ...sketchOpts, construction: next };
          renderProps();
          showToast(next ? "已开启构造线绘制模式" : "已关闭构造线绘制模式", false);
        }
        break;

      case "sketch:convert": {
        if (!snap?.sketch) {
          showToast("请先开始或编辑草图", true);
          return;
        }
        const edges = vpSelection
          .filter((s) => s.kind === "edge" && s.edgeRef)
          .map((s) => edgeRefWithTopo(s.edgeRef!, s.topoId));
        const faces = vpSelection.filter((s) => s.kind === "face" && s.faceRef).map((s) => ({ ...s.faceRef!, topoId: s.topoId }));
        if (edges.length > 0 || faces.length > 0) {
          apply(await Solid.convertEntities(edges, faces));
          return;
        }
        activeTool = "convert";
        sketch.setTool("convert");
        renderTopCommandBar();
        showToast("在视图中单击实体边线或面将其投影到当前草图", false);
        break;
      }

      case "feature:extrude":
      case "feature:extrudeCut":
      case "feature:revolve":
      case "feature:revolveCut":
      case "feature:sweep":
      case "feature:loft":
      case "feature:hole":
      case "feature:pattern":
      case "feature:rib": {
        await openSketchBasedFeaturePM(id.slice("feature:".length));
        break;
      }

      case "feature:mirror":
      case "feature:shell":
      case "feature:scale":
      case "feature:fillet":
      case "feature:chamfer":
      case "feature:circular":
      case "feature:draft":
      case "feature:combine": {
        openBodyFeaturePM(id.slice("feature:".length));
        break;
      }

      case "ref:plane":
        evalPanel = "refPlane";
        draft = null;
        refPlaneDraft = {
          base: vpSelection.find((i) => i.kind === "plane")?.planeKey ?? "Front",
          baseFace: selectedFace ? { topoId: selectedFace.topoId, point: selectedFace.point, normal: selectedFace.normal } : undefined,
          offset: 20,
          flip: false,
          count: 1,
        };
        managerTab = "props";
        render();
        break;

      case "ref:axis":
        await createRefAxisFromSelection();
        break;

      case "evaluate:measure": {
        evalPanel = "measure";
        draft = null;
        managerTab = "props";
        measureItems = vpSelection
          .slice(0, 2)
          .map((s) => ({ label: measureItemLabel(s), ref: selectionItemToMeasureRef(s) }))
          .filter((x): x is { label: string; ref: MeasureRef } => !!x.ref);
        measureResult = null;
        render();
        if (measureItems.length > 0) await runMeasureEvaluation();
        break;
      }

      case "evaluate:mass": {
        if (!snap || snap.bodies.length === 0) {
          showToast("还没有实体可计算质量属性", true);
          return;
        }
        const mass = await Solid.massProperties(7850);
        massResult = {
          volume: mass.volume,
          area: mass.area,
          density: mass.density / 1_000_000,
          mass: mass.mass * 1000,
          centerOfMass: mass.centerOfMass,
        };
        evalPanel = "mass";
        draft = null;
        managerTab = "props";
        render();
        break;
      }

      case "evaluate:section": {
        const offset = sectionCfg.enabled ? sectionCfg.offset : computeDefaultSectionOffset(sectionCfg.normal);
        sectionCfg = { ...sectionCfg, enabled: true, offset };
        vp.setSectionView(sectionCfg);
        evalPanel = "section";
        draft = null;
        managerTab = "props";
        render();
        break;
      }

      case "evaluate:check": {
        checkResult = await Solid.checkGeometry();
        evalPanel = "check";
        draft = null;
        managerTab = "props";
        render();
        showToast(checkResult.summary, !checkResult.valid);
        break;
      }

      case "help:shortcuts":
        taskPaneTab = "help";
        render();
        break;

      case "help:about":
        showToast("openSolid 参数化 CAD 原型 · Go + mygo + TypeScript", false);
        break;

      default:
        if (id.startsWith("sketch:")) {
          const suffix = id.slice("sketch:".length);
          const mapped = CMD_TO_SKETCH_TOOL[suffix];
          if (!mapped) break;
          if (!snap?.sketch) {
            showToast("请先开始或编辑草图", true);
            return;
          }
          evalPanel = null;
          activeTool = mapped;
          sketch.setTool(mapped);
          renderTopCommandBar();
          renderProps();
        }
        break;
    }
  } catch (err) {
    showToast(err, true);
    snap = (await Solid.stateFor(lastBodyRev)) as SnapshotEx;
    if (snap.bodiesOmitted) snap.bodies = cachedBodies;
    render();
  }
}

function computeDefaultSectionOffset(normal: { x: number; y: number; z: number }): number {
  const box = new THREE.Box3();
  let any = false;
  for (const b of cachedBodies) {
    for (let i = 0; i + 2 < b.positions.length; i += 3) {
      box.expandByPoint(new THREE.Vector3(b.positions[i]!, b.positions[i + 1]!, b.positions[i + 2]!));
      any = true;
    }
  }
  if (!any || box.isEmpty()) return 0;
  const center = box.getCenter(new THREE.Vector3());
  const n = new THREE.Vector3(normal.x, normal.y, normal.z).normalize();
  return Number(center.dot(n).toFixed(2));
}

function shouldReverseCutForSketch(sketchId: string): boolean {
  const sk = snap?.sketches.find((s) => s.id === sketchId);
  if (!sk) return false;
  const box = new THREE.Box3();
  let any = false;
  for (const b of cachedBodies) {
    for (let i = 0; i + 2 < b.positions.length; i += 3) {
      box.expandByPoint(new THREE.Vector3(b.positions[i]!, b.positions[i + 1]!, b.positions[i + 2]!));
      any = true;
    }
  }
  if (any && !box.isEmpty()) {
    const bodyCenter = box.getCenter(new THREE.Vector3());
    const xb = new THREE.Vector3(sk.plane.xdir.x, sk.plane.xdir.y, sk.plane.xdir.z).normalize();
    const yb = new THREE.Vector3(sk.plane.ydir.x, sk.plane.ydir.y, sk.plane.ydir.z).normalize();
    const nb = new THREE.Vector3().crossVectors(xb, yb).normalize();
    const orig = new THREE.Vector3(sk.plane.origin.x, sk.plane.origin.y, sk.plane.origin.z);
    if (orig.sub(bodyCenter).dot(nb) > 1e-3) return true;
    return false;
  }
  return sk.support === "实体平面";
}

async function openSketchBasedFeaturePM(rawKind: string) {
  const isCut = rawKind === "extrudeCut" || rawKind === "revolveCut";
  const kind = rawKind === "extrudeCut" ? "extrude" : rawKind === "revolveCut" ? "revolve" : rawKind;
  if (snap?.sketch) {
    await flushAndEndDrag(true);
    apply(await Solid.finishSketch());
  }
  if (!snap || snap.sketches.length === 0) {
    showToast("还没有草图，无法创建特征", true);
    return;
  }
  if ((kind === "sweep" || kind === "loft") && snap.sketches.length < 2) {
    showToast(kind === "sweep" ? "扫描需要轮廓草图和一个路径草图" : "放样至少需要两个轮廓草图", true);
    return;
  }
  if (kind === "pattern" && snap.features.length === 0) {
    showToast("还没有特征，无法阵列", true);
    return;
  }
  if (kind === "hole" && !holeStandardsCache) {
    try {
      holeStandardsCache = await Solid.holeStandards();
    } catch {
      holeStandardsCache = [];
    }
  }
  const pickedSketchId = selectedTreePrimary.startsWith("sketch:") ? selectedTreePrimary.slice("sketch:".length) : "";
  editFeatureId = "";
  evalPanel = null;
  vpSelection = [];
  selectedTreeKeys = [];
  selectedTreePrimary = "";
  selectedFace = null;
  selectedEdges = [];
  hideContextToolbar();
  draft = defaultDraft(kind, null, snap);
  if (pickedSketchId) {
    draft.sketchId = pickedSketchId;
  }
  if (isCut) {
    draft.op = "cut";
    if (kind === "extrude") {
      draft.reverse = shouldReverseCutForSketch(draft.sketchId);
    }
  }
  if (kind === "hole" && holeStandardsCache?.length) {
    const std = holeStandardsCache[0]!;
    draft.holeStandard = std.standard;
    draft.holeSize = std.size;
    draft.diameter = std.diameter || draft.diameter;
  }
  managerTab = "props";
  syncSelectionFilterToDraft(draft);
  render();
  schedulePreview();
}

function openBodyFeaturePM(rawKind: string) {
  if (!snap || snap.bodies.length === 0) {
    showToast("还没有实体，无法创建该特征", true);
    return;
  }
  if (rawKind === "combine" && snap.bodies.length < 2) {
    showToast("组合特征需要至少两个实体", true);
    return;
  }
  if (rawKind === "circular" && snap.features.length === 0) {
    showToast("还没有特征，无法圆周阵列", true);
    return;
  }
  const kind = rawKind === "circular" ? "circularPattern" : rawKind;
  editFeatureId = "";
  evalPanel = null;
  draft = defaultDraft(kind, null, snap);
  if (kind === "shell" && selectedFace) {
    draft.faces = [{ topoId: selectedFace.topoId, point: selectedFace.point, normal: selectedFace.normal }];
  }
  if (kind === "draft") {
    const faces = vpSelection.filter((i) => i.kind === "face" && i.faceRef).map((i) => ({ ...i.faceRef!, topoId: i.topoId }));
    draft.faces = faces;
    draft.targetFaces = faces;
    draft.draft = 3;
  }
  if ((kind === "fillet" || kind === "chamfer") && selectedEdges.length > 0) {
    draft.edges = [...selectedEdges];
  }
  if (kind === "combine") {
    draft.combineOp = "add";
  }
  vpSelection = vpSelection.filter((s) => s.kind === "edge" || s.kind === "face");
  selectedTreeKeys = [];
  selectedTreePrimary = "";
  hideContextToolbar();
  managerTab = "props";
  syncSelectionFilterToDraft(draft);
  render();
  schedulePreview();
}

// ---- Keyboard Shortcuts ---------------------------------------------------

function isEditableElement(target: EventTarget | null): boolean {
  const el = target as HTMLElement | null;
  if (!el) return false;
  const tag = el.tagName;
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || el.isContentEditable;
}

async function handleDeleteAction() {
  if (!snap) return;
  if (snap.sketch) {
    if (sketch.selectedRelId) {
      const id = sketch.selectedRelId;
      sketch.selectedRelId = null;
      apply(await Solid.deleteConstraint(id));
      return;
    }
    if (sketch.selectedDimId) {
      const id = sketch.selectedDimId;
      sketch.selectedDimId = null;
      apply(await Solid.deleteConstraint(id));
      return;
    }
    if (sketch.selection.length > 0) {
      const ids = [...sketch.selection];
      sketch.setSelection([], []);
      vpSelection = [];
      apply(await Solid.deleteEntities(ids));
      return;
    }
  }
  if (selectedTreePrimary.includes(":")) {
    const idx = selectedTreePrimary.indexOf(":");
    const kind = selectedTreePrimary.slice(0, idx);
    const id = selectedTreePrimary.slice(idx + 1);
    if (kind === "sketch" || kind === "feature" || kind === "refPlane" || kind === "refAxis") {
      selectedTreePrimary = "";
      selectedTreeKeys = [];
      await deleteTreeNode(id, kind);
    }
  }
}

function hasOpenPopup(): boolean {
  if (document.querySelector(".sw-popover")) return true;
  const sr = document.querySelector<HTMLElement>("#cmd-search-results");
  if (sr && !sr.hidden) return true;
  const up = document.querySelector<HTMLElement>("#unit-popup");
  if (up && !up.hidden) return true;
  return false;
}

function dismissOpenPopups() {
  hideAllPopups();
  const sr = document.querySelector<HTMLElement>("#cmd-search-results");
  if (sr) sr.hidden = true;
  const up = document.querySelector<HTMLElement>("#unit-popup");
  if (up) up.hidden = true;
}

function onKey(e: KeyboardEvent) {
  if (!snap) return;
  if (isEditableElement(e.target)) return;
  const mod = e.ctrlKey || e.metaKey;
  const key = e.key.toLowerCase();

  if (mod && key === "z") { e.preventDefault(); void runCommand(e.shiftKey ? "redo" : "undo"); return; }
  if (mod && key === "y") { e.preventDefault(); void runCommand("redo"); return; }
  if (mod && key === "b") { e.preventDefault(); void runCommand("rebuild"); return; }
  if (mod && key === "n") { e.preventDefault(); void runCommand("new"); return; }
  if (mod && key === "o") { e.preventDefault(); void runCommand("open"); return; }
  if (mod && key === "s") { e.preventDefault(); void runCommand(e.shiftKey ? "saveAs" : "save"); return; }
  if (mod && e.altKey && key === "f") { e.preventDefault(); void runCommand("feature:fillet"); return; }
  if (mod && e.altKey && key === "c") { e.preventDefault(); void runCommand("feature:chamfer"); return; }
  if (mod && e.altKey && key === "r") { e.preventDefault(); void runCommand("feature:circular"); return; }

  if (mod && !e.shiftKey && !e.altKey) {
    const viewKeys: Record<string, string> = {
      "1": "view:front",
      "2": "view:back",
      "3": "view:left",
      "4": "view:right",
      "5": "view:top",
      "6": "view:bottom",
      "7": "view:iso",
      "8": "view:normalTo",
    };
    if (viewKeys[key]) {
      e.preventDefault();
      void runCommand(viewKeys[key]!);
      return;
    }
  }

  if (e.key === "Escape") {
    if (hasOpenPopup()) {
      dismissOpenPopups();
      return;
    }
    if (draft) {
      cancelFeaturePM();
      return;
    }
    if (evalPanel) {
      if (evalPanel === "section") {
        sectionCfg = { ...sectionCfg, enabled: false };
        vp.setSectionView(null);
      }
      evalPanel = null;
      confirmAtCursor = null;
      managerTab = snap.sketch ? "props" : "tree";
      render();
      return;
    }
    if (snap.sketch) {
      if (sketch.handleEscape()) {
        activeTool = sketch.tool;
        syncSketchSelectionToState();
        renderTopCommandBar();
        renderProps();
        renderBreadcrumbBar();
      }
      return;
    }
    applyViewportSelection([], true);
    hideContextToolbar();
    return;
  }

  if (e.key === "Enter") {
    if (draft) { e.preventDefault(); void commitFeature(); return; }
    if (evalPanel === "refPlane") { e.preventDefault(); void commitRefPlanes(); return; }
    if (evalPanel === "section") { e.preventDefault(); evalPanel = null; managerTab = "tree"; confirmAtCursor = null; render(); return; }
  }

  if (e.key === "Delete" || e.key === "Backspace") {
    e.preventDefault();
    void handleDeleteAction();
    return;
  }

  if (e.key === "F2" && !snap.sketch && selectedTreePrimary) {
    const colon = selectedTreePrimary.indexOf(":");
    const kind = colon >= 0 ? selectedTreePrimary.slice(0, colon) : selectedTreePrimary;
    const id = colon >= 0 ? selectedTreePrimary.slice(colon + 1) : selectedTreePrimary;
    if (kind === "part" || kind === "sketch" || kind === "feature" || kind === "refPlane" || kind === "refAxis") {
      e.preventDefault();
      startInlineRenameForNode(id, kind);
    }
    return;
  }

  if (mod || e.altKey) return;

  if (key === "w") {
    e.preventDefault();
    focusCommandSearch();
    return;
  }
  if (e.key === " ") {
    e.preventDefault();
    const lp = vp.getLastPointer();
    showViewOrientationPopup({
      x: lp.clientX || window.innerWidth * 0.5,
      y: lp.clientY || window.innerHeight * 0.45,
      onCommand: (cmd) => void runCommand(cmd),
    });
    return;
  }
  if (key === "s") {
    e.preventDefault();
    const lp = vp.getLastPointer();
    showShortcutBar({
      mode: snap.sketch ? "sketch" : "part",
      x: lp.clientX || window.innerWidth * 0.5,
      y: lp.clientY || window.innerHeight * 0.45,
      onCommand: (cmd) => void runCommand(cmd),
    });
    return;
  }
  if (key === "d") {
    const hasConfirm = !!(snap.sketch || draft || evalPanel === "section" || evalPanel === "refPlane");
    if (hasConfirm) {
      e.preventDefault();
      const lp = vp.getLastPointer();
      confirmAtCursor = confirmAtCursor ? null : { x: lp.clientX || window.innerWidth * 0.5, y: lp.clientY || window.innerHeight * 0.4 };
      renderConfirmCornerOverlay();
      return;
    }
  }
  if (key === "f") {
    e.preventDefault();
    vp.fit();
    return;
  }

  if (!snap.sketch) return;
  if (key === "a" && activeTool === "line") {
    const midChain = ((sketch as unknown as { pending?: unknown[]; lastSegmentDir?: unknown }).pending?.length ?? 0) === 1
      && !!(sketch as unknown as { lastSegmentDir?: unknown }).lastSegmentDir;
    if (midChain) {
      e.preventDefault();
      sketch.toggleTangentArc();
      return;
    }
  }
  const sketchHotkeys: Record<string, string> = {
    l: "sketch:line",
    c: "sketch:circle",
    a: "sketch:arc",
    r: "sketch:rect",
    t: "sketch:trim",
  };
  const cmd = sketchHotkeys[key];
  if (cmd) {
    e.preventDefault();
    void runCommand(cmd);
  }
}

boot().catch((err) => {
  document.body.insertAdjacentHTML(
    "beforeend",
    `<pre style="position:fixed;bottom:0;left:0;right:0;background:#fff;color:#a00;z-index:99;margin:0;padding:8px">${escapeHTML(String(err))}</pre>`,
  );
});
