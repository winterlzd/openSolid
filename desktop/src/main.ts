import { showHistory } from "./ui_history";
import { renderConfigPanel } from "./ui_design";
import {
  renderRefPointPanel,
  renderRefCSYSPanel,
  defaultRefPointDraft,
  defaultRefCSYSDraft,
  type RefPointDraftState,
  type RefCSYSDraftState,
  type RefPointSlot,
  type RefCSYSSlot,
  type RefPointKind,
} from "./ui_refgeom";
import {
  buildSheetMetalParamsFromDraft,
  defaultSheetMetalDraft,
  renderSheetMetalPropertyManager,
  type SheetMetalCommandKind,
  type SheetMetalDraft,
} from "./ui_sheetmetal"; // Sheet Metal
import {
  defaultWeldmentDraft,
  renderWeldmentPropertyManager,
  type WeldmentCommandKind,
  type WeldmentDraft,
} from "./ui_weldment"; // W3-A: Weldments
import { Sketch3DController, renderSketch3DPanel, renderSketchAdvPM, type SketchAdvPMKind } from "./sketch3d"; // W2-C
import * as THREE from "three";
import {
  Solid,
  events,
  type AssemblyMassResult,
  type BodyView,
  type CheckGeometryResult,
  type DimensionInput,
  type DrawingBalloon,
  type DrawingDimension,
  type DrawingNote,
  type DrawingSheetInput,
  type EdgeRef,
  type FaceRef,
  type FeatureInput,
  type HoleStandardSpec,
  type MateInput,
  type MateRef,
  type MateView,
  type MeasureRef,
  type RefPlaneInput,
  type RefPointInput,
  type RefCSYSInput,
  type RelationInput,
  type Report as ExactReport,
  type ProfileReport,
  type ProfileIssue,
  type SketchSupportInput,
  type Snapshot,
  type Vec2,
  type Vec3,
  // W2-B
  type DraftAnalysisResult,
  type MaterialSpec,
} from "./mygo";
// W2-B: advanced part feature, 3D curve, material & draft analysis UI module
import {
  applyPartAdvDraftToInput,
  defaultCurve3DDraft,
  renderCurve3DPanel,
  renderDraftAnalysisPanel,
  renderMaterialLibraryPanel,
  type Curve3DDraft,
  type EvalShadingMode,
} from "./ui_part_adv";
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
import { DrawingCanvas, type DrawingTool } from "./drawing_canvas";
import { SketchController, toRelationInputs, type Tool } from "./sketch";
import { constraintsOf, entitiesOf } from "./doc";
import {
  cycleDocTab,
  docKindLabel,
  hideNewDocDialog,
  isNewDocDialogOpen,
  renderDocTabs,
  showNewDocDialog,
  type DocKind,
} from "./ui_tabs";
import {
  assemblyFeatureDraftToInput,
  axisCodeToVec,
  formatMateRefLabel,
  hideQuickMatesBar,
  patternDraftToInput,
  renderAssemblyFeaturePM,
  renderAssemblyMassPM,
  renderAssemblyTree,
  renderClearancePM,
  renderComponentPatternPM,
  renderCopyWithMatesPM,
  renderExplodedViewPM,
  renderHoleAlignmentPM,
  renderInsertComponentPM,
  renderMirrorComponentPM,
  renderReplaceComponentPM,
  renderToolboxBrowser,
  showComponentConfiguration,
  renderInterferencePM,
  renderMatePM,
  renderMoveRotateComponentPM,
  showQuickMatesBar,
  type AssemblyFeatureDraft,
  type ComponentPatternDraft,
  type CopyWithMatesDraft,
  type ExplodeDraft,
  type InsertComponentDraft,
  type MateDraft,
  type MirrorComponentDraft,
  type MoveRotateDraft,
  type ReplaceComponentDraft,
  type ToolboxDraft,
} from "./ui_assembly";
import {
  defaultDrawingExtraToolDraft,
  makeDrawingViewInput,
  renderBOMPM,
  renderDrawingExtraToolProps,
  renderDrawingToolPM,
  renderDrawingTree,
  renderDrawingViewPM,
  renderDrawingViewsExtPM, // W2-E
  renderSheetFormatPM,
  renderSheetTabs,
  renderViewPalette,
  type DrawingExtraToolDraft,
  type DrawingToolPMOptions,
  type DrawingViewsExtTool, // W2-E
  type ModelViewDraft,
} from "./ui_drawing";
import {
  renderDimXpertManagerPanel,
  renderDimXpertPropertyPanel,
  type DimXpertToolMode,
} from "./ui_dimxpert";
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
  renderProfileReport,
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
let projectionPick = "";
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

let expandedKeys = new Set<string>(["bodies", "surfaces"]);
let selectedTreePrimary = "";
let selectedTreeKeys: string[] = [];
let vpSelection: SelectionItem[] = [];
let selectedFace: PickResult | null = null;
let selectedEdges: EdgeRef[] = [];

type EvalPanelMode = null | "pickPlane" | "relinkPlane" | "measure" | "mass" | "section" | "refPlane" | "refPoint" | "refCsys" | "exact" | "check" | "profile" | "curve3d" | "material" | "draftAnalysis"; // W2-B
let evalPanel: EvalPanelMode = null;
// W2-B: state for 3D curves, material library, draft analysis, and zebra/curvature shading
let curve3DDraft: Curve3DDraft | null = null;
let materialsCache: MaterialSpec[] | null = null;
let selectedMaterialId = "";
let materialTargetBodyId = "";
let draftPullDir: Vec3 = { x: 0, y: 1, z: 0 };
let draftReqAngle = 1.0;
let draftAnalysisResult: DraftAnalysisResult | null = null;
let evalShadingMode: EvalShadingMode = "none";
let relinkSketchID = "";
let exactResult: ExactReport | null = null;
let profileResult: ProfileReport | null = null;

let draft: FeatureDraft | null = null;
let smDraft: SheetMetalDraft | null = null; // Sheet Metal
let wmDraft: WeldmentDraft | null = null; // W3-A: Weldments
let weldmentCatalogCache: import("./mygo").StructuralProfileSpec[] = []; // W3-A: Weldments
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
let refPointDraft: RefPointDraftState = defaultRefPointDraft();
let refCsysDraft: RefCSYSDraftState = defaultRefCSYSDraft();
let massCsysId = "";

let measureItems: { label: string; ref: MeasureRef }[] = [];
let measureResult: MeasureResultUI | null = null;
let massResult: MassResultUI | null = null;
let checkResult: CheckGeometryResult | null = null;
let holeStandardsCache: HoleStandardSpec[] | null = null;

let cursorWorld: { x: number; y: number; z: number } | null = null;
let cursorSketch: { x: number; y: number } | null = null;
let cursorSheet: Vec2 | null = null;
let currentViewName = "等轴测";

// ---- Multi-Document, Assembly & Drawing Workspace State -------------------

let lastDocId = "";
let lastDocType: DocKind = "part";

type AsmPanelMode =
  | null
  | "insert"
  | "mate"
  | "move"
  | "explode"
  | "pattern"
  | "interference"
  | "asmMass"
  | "mirror"
  | "replace"
  | "copyWithMates"
  | "asmFeature"
  | "clearance"
  | "holeAlignment"
  | "toolbox";
let asmPanel: AsmPanelMode = null;

let mirrorDraft: MirrorComponentDraft = {
  sourceCompIds: [],
  standardPlane: "Right",
  createOppositeHand: false,
};

let replaceDraft: ReplaceComponentDraft = {
  compId: "",
  mode: "preset",
  sourceDocId: "",
  presetKind: "block",
  reattachMates: true,
  lastResult: null,
};

let copyWithMatesDraft: CopyWithMatesDraft = {
  sourceCompId: "",
  mateIds: [],
  offset: { x: 40, y: 0, z: 0 },
};

let asmFeatureDraft: AssemblyFeatureDraft = {
  kind: "extrude_cut",
  standardPlane: "Front",
  planeOffset: 0,
  profileKind: "circle",
  centerX: 0,
  centerY: 0,
  width: 20,
  height: 20,
  radius: 8,
  depth: 40,
  through: true,
  midplane: false,
  holeStandard: "ISO",
  holeSize: "M8",
  holeType: "hole",
  holeDiameter: 9,
  autoSelect: true,
  scopeCompIds: [],
};

let clearanceMin = 2.0;
let clearanceIgnoreTouching = true;
let clearanceRunning = false;
let clearanceResult: Awaited<ReturnType<typeof Solid.checkAssemblyClearance>> | null = null;

let holeAlignMaxDev = 5.0;
let holeAlignRunning = false;
let holeAlignResult: Awaited<ReturnType<typeof Solid.checkHoleAlignment>> | null = null;

let toolboxCatalogCache: Awaited<ReturnType<typeof Solid.toolboxCatalog>> = [];
let toolboxDraft: ToolboxDraft = { kind: "hex_bolt", size: "M8", length: 30 };

async function ensureToolboxCatalog() {
  if (toolboxCatalogCache.length > 0) return toolboxCatalogCache;
  try {
    toolboxCatalogCache = await Solid.toolboxCatalog();
  } catch {
    toolboxCatalogCache = [];
  }
  return toolboxCatalogCache;
}

let insertDraft: InsertComponentDraft = {
  mode: "preset",
  sourceDocId: "",
  presetKind: "plate",
  pos: { x: 0, y: 0, z: 0 },
  useCustomPos: false,
  fixed: false,
  keepOpen: false,
};

let mateDraft: MateDraft = {
  refs: [],
  kind: "coincident",
  availableKinds: ["coincident", "parallel", "perpendicular", "tangent", "concentric", "lock", "distance", "angle"],
  alignment: "antiAligned",
  value: 10,
  flip: false,
  lockRotation: false,
};

let moveDraft: MoveRotateDraft = {
  compId: "",
  freeDrag: true,
  dx: 0,
  dy: 0,
  dz: 0,
  rx: 0,
  ry: 0,
  rz: 0,
};

let explodeDraft: ExplodeDraft = {
  viewId: "",
  selectedCompIds: [],
  axis: "+Y",
  distance: 40,
  animating: false,
};

let patternDraft: ComponentPatternDraft = {
  kind: "linear",
  sourceIds: [],
  dir1Axis: "X",
  spacing1: 50,
  count1: 3,
  useDir2: false,
  dir2Axis: "Z",
  spacing2: 50,
  count2: 2,
  axis: "Y",
  axisOrigin: { x: 0, y: 0, z: 0 },
  angleDeg: 60,
  equalSpacing: true,
};

let asmMassResult: AssemblyMassResult | null = null;
let interferenceIncludeCoinc = false;
let interferenceSelectedPair: number | null = null;
let interferenceRunning = false;
let quickMateRefs: { ref: MateRef; label: string }[] = [];
let selectedAsmCompIds: string[] = [];
let explodeAnimTimer: number | null = null;
let asmDragStarted = false;
let asmDragInFlight = false;
let asmDragNextPos: { compId: string; pos: Vec3 } | null = null;
let asmMatePreviewSeq = 0;

// Drawing Workspace State
let drawingCanvas: DrawingCanvas | null = null;
type DrwPanelMode = null | "sheetFormat" | "standard3" | "modelView" | "editView" | "bom" | "tool" | "extraTool" | "viewsExt"; // W2-E
let drwPanel: DrwPanelMode = null;
let drwTool: DrawingTool = "select";
let drwExtraTool: "gdt" | "datum" | "surfaceFinish" | "weld" | "holeCallout" | "centerline" | "holeTable" | "revisionTable" = "gdt";
let drwExtraDraft: DrawingExtraToolDraft = defaultDrawingExtraToolDraft();
let drwViewsExtTool: DrawingViewsExtTool = "auxiliary"; // W2-E

// DimXpert 3D PMI State
let dimXpertMode: DimXpertToolMode | null = null;
let dimXpertEditItem: { kind: "datum" | "dimension" | "gdt"; id: string } | undefined;
let dimXpertSelectedId: string | null = null;
let drwSelected: { kind: string; id: string } | null = null;
let drwPaletteSourceId = "";
let drwViewDraft: ModelViewDraft = {
  mode: "create",
  sourceDocId: "",
  orientation: "front",
  scale: 0,
  displayStyle: "hlr",
  exploded: false,
  includeIso: true,
  showLabel: true,
  posX: 140,
  posY: 165,
};
let drwToolOpts: DrawingToolPMOptions = {
  tool: "projectedView",
  sectionLabel: "A",
  sectionFlip: false,
  detailLabel: "B",
  detailScale: 2,
  noteText: "技术要求：未注倒角 C1",
  noteFontSize: 3.5,
  targetViewId: "",
};

// Commands unlocked beyond static UI defaults (K2 kernel-backed tools)
const ENABLED_COMMANDS = new Set<string>([
  "feature:draft",
  "feature:rib",
  "feature:combine",
  "surface:extrude",
  "surface:revolve",
  "surface:sweep",
  "surface:loft",
  "surface:planar",
  "surface:offset",
  "surface:trim",
  "surface:knit",
  "surface:thicken",
  "surface:cut",
  "ref:plane",
  "ref:axis",
  "ref:point",
  "ref:csys",
  "sketch:trim",
  "sketch:extend",
  "sketch:offset",
  "sketch:convert",
  "sketch:mirror",
  "sketch:fillet",
  "sketch:chamfer",
  // W2-C: 3D Sketch & 2D Sketch power commands
  "sketch:new3d",
  "sketch:slotCenterArc",
  "sketch:partialEllipse",
  "sketch:parabola",
  "sketch:conic",
  "sketch:text",
  "sketch:split",
  "sketch:dynamicMirror",
  "sketch:transform",
  "sketch:block",
  "sketch:fullyDefine",
  "sketch:linearPattern",
  "sketch:circularPattern",
  "evaluate:section",
  "evaluate:check",
  // W2-B: unlock advanced part features, 3D curves & surface/material evaluate commands
  "feature:sweep_cut",
  "feature:loft_cut",
  "feature:boundary",
  "feature:boundary_cut",
  "feature:curvePattern",
  "feature:sketchPattern",
  "feature:splitLine",
  "feature:thread",
  "feature:dome",
  "feature:wrap",
  "feature:splitBody",
  "feature:moveCopyBody",
  "feature:deleteKeepBody",
  "curve:helix",
  "curve:projected",
  "curve:composite",
  "evaluate:material",
  "evaluate:draftAnalysis",
  "evaluate:zebra",
  "evaluate:curvature",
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
  // W2-C
  parabola: "parabola",
  conic: "conic",
  partialEllipse: "partialEllipse",
  slotCenterArc: "centerpointArcSlot",
  split: "split",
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
  // W2-C
  parabola: "parabola",
  conic: "conic",
  partialEllipse: "partialEllipse",
  centerpointArcSlot: "slotCenterArc",
  split: "split",
};

let activeSketchAdvPM: SketchAdvPMKind | null = null; // W2-C

// ---- Viewport Initialization & Rich Callbacks ----------------------------

const canvas = $<HTMLCanvasElement>("#canvas");
const overlay = $("#overlay");

const vp = new Viewport(canvas, overlay, {
  onCanvasDown(ev: CanvasEvent) {
    if (!snap) return;
    hideAllPopups();
    hideQuickMatesBar();

    if (snap.docType === "assembly") {
      void handleAssemblyCanvasDown(ev);
      return;
    }

    if (snap.sketch3d) { // W2-C: 3D Sketch canvas interaction
      void sketch3d.onPointerClick(ev.x, ev.y, ev.shift || ev.ctrl);
      return;
    }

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
    if (evalPanel === "pickPlane" || evalPanel === "relinkPlane") {
      if (hit && (hit.kind === "plane" || hit.kind === "face")) {
        void startSketchFromPick(hit);
        return;
      }
    }
    handlePartViewportPick(hit, ev);
  },

  onCanvasMove(ev: CanvasEvent) {
    if (!snap) return;
    if (snap.sketch3d) { // W2-C
      sketch3d.onPointerMove(ev.x, ev.y);
      return;
    }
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

  onFeatureHandleStart() {
    cancelPendingPreview();
  },

  onFeatureHandleDrag(_handleId, value, committed) {
    if (dimXpertMode) {
    renderProps();
    return;
  }

  if (!draft) return;
    draft = { ...draft, depth: Math.max(0.2, Number(value.toFixed(2))) };
    const depthEl = document.querySelector<HTMLInputElement>("#f-depth");
    if (depthEl) depthEl.value = String(toUserUnit(draft.depth, currentUnits()));
    // The viewport has already moved the tool. Only the kernel can validate
    // downstream features. Never let an older preview overwrite this drag.
    if (committed) {
      cancelPendingPreview();
      void runLivePreview();
    } else if (draft.draft || draft.draft2) {
      schedulePreview(true);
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

  onComponentDragStart(compId: string) {
    if (!snap?.assembly) return;
    const comp = snap.assembly.components.find((c) => c.id === compId);
    if (comp?.fixed) {
      showToast("所选零部件已固定 (f)，无法移动。", true);
      return;
    }
    asmDragStarted = true;
    void Solid.beginComponentDrag(compId).catch((err) => showToast(err, true));
  },

  onComponentDragMove(compId: string, targetPos: Vec3) {
    if (!asmDragStarted) return;
    asmDragNextPos = { compId, pos: targetPos };
    if (!asmDragInFlight) {
      void drainAsmDragQueue();
    }
  },

  onComponentDragEnd(_compId: string, commit: boolean) {
    void flushAndEndAsmDrag(commit);
  },

  onExplodeTriadDrag(compIds: string[], direction: Vec3, distance: number) {
    if (asmPanel !== "explode") return;
    const ax = vecToAxisCode(direction);
    explodeDraft = {
      ...explodeDraft,
      selectedCompIds: compIds.length ? compIds : explodeDraft.selectedCompIds,
      axis: ax,
      distance: Math.max(1, Number(Math.abs(distance).toFixed(1))),
    };
    const distEl = document.querySelector<HTMLInputElement>("#exp-dist");
    if (distEl) distEl.value = String(toUserUnit(explodeDraft.distance, currentUnits()));
  },

  onExplodeTriadEnd(compIds: string[], direction: Vec3, distance: number) {
    if (asmPanel !== "explode") return;
    const ax = vecToAxisCode(direction);
    explodeDraft = {
      ...explodeDraft,
      selectedCompIds: compIds.length ? compIds : explodeDraft.selectedCompIds,
      axis: ax,
      distance: Math.max(1, Number(Math.abs(distance).toFixed(1))),
    };
    renderProps();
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

vp.setDimXpertCallbacks({
  onSelect(_kind, id) {
    dimXpertSelectedId = id;
    vp.setDimXpertSelectedId(id);
    render();
  },
  onEdit(kind, id) {
    dimXpertSelectedId = id;
    dimXpertEditItem = { kind, id };
    dimXpertMode = "dimxpert:edit";
    managerTab = "props";
    vp.setDimXpertSelectedId(id);
    render();
  },
  onDelete(kind, id) {
    void Solid.deleteDimXpertItem(kind, id).then((s) => {
      if (dimXpertSelectedId === id) dimXpertSelectedId = null;
      if (dimXpertEditItem?.id === id) {
        dimXpertMode = null;
        dimXpertEditItem = undefined;
      }
      apply(s);
    }).catch((err) => showToast(err, true));
  },
});

const sketch = new SketchController(vp, {
  async addEntity(kind, pts, extra) {
    apply(await Solid.addEntity({
      kind,
      pts,
      radius: extra?.radius ?? 0,
      rx: extra?.rx ?? 0,
      ry: extra?.ry ?? 0,
      rotation: extra?.rotation ?? 0,
      startAngle: extra?.startAngle ?? 0, // W2-C
      endAngle: extra?.endAngle ?? 0,     // W2-C
      rho: extra?.rho ?? 0,               // W2-C
      width: extra?.width ?? 0,           // W2-C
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
        startAngle: extra?.startAngle ?? 0, // W2-C
        endAngle: extra?.endAngle ?? 0,     // W2-C
        rho: extra?.rho ?? 0,               // W2-C
        width: extra?.width ?? 0,           // W2-C
        cw: extra?.cw ?? false,
        sides: 0,
        inscribed: false,
        construction: extra?.construction ?? false,
      },
      rels,
    ));
  },

  async splitEntity(entityId, pt) { // W2-C
    apply(await Solid.splitSketchEntity(entityId, pt));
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
    if (t !== "convert") projectionPick = "";
    activeTool = t;
    renderTopCommandBar();
    renderProps();
  },
});

// W2-C: 3D Sketch Interactive Controller with Tab-plane cycling
const sketch3d = new Sketch3DController(vp, {
  async addEntity3D(input, cons) {
    apply(await Solid.addEntity3D(input, cons ?? []));
  },
  async addConstraint3D(input) {
    apply(await Solid.addConstraint3D(input));
  },
  async deleteEntities3D(ids) {
    apply(await Solid.deleteEntities3D(ids));
  },
  async askNumber(_title, label, initial) {
    const lp = vp.getLastPointer();
    const res = await showInlineDimensionInput({
      label,
      value: initial,
      unit: unitLabel(currentUnits()),
      x: lp.clientX || window.innerWidth * 0.5,
      y: lp.clientY || window.innerHeight * 0.45,
    });
    return res ? fromUserUnit(res.value, currentUnits()) : null;
  },
  onStateChange() {
    renderProps();
  },
});
canvas.addEventListener("dblclick", () => {
  if (snap?.sketch3d) void sketch3d.finishPending();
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
  const hit = vp.pickAt(ev.x, ev.y, "edge") ?? (projectionPick ? null : vp.pickAt(ev.x, ev.y, "face"));
  if (!hit || hit.kind === "none") return;
  if (projectionPick) {
    if (!hit.topoId) return showToast("请选择带拓扑标识的实体边线", true);
    try {
      const id = projectionPick;
      const next = await Solid.editProjection("rebind", [id], hit.topoId);
      projectionPick = "";
      sketch.setTool("select");
      apply(next);
      sketch.setSelection([id]);
    } catch (error) { showToast(error, true); }
    return;
  }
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

  // Sync planes / refPlanes / refPoints / refCsys back to FeatureManager tree selection
  const treeKeys: string[] = [];
  for (const it of items) {
    if (it.kind === "plane" && it.planeKey) {
      const isStd = it.planeKey === "Front" || it.planeKey === "Top" || it.planeKey === "Right";
      treeKeys.push(isStd ? `plane:${it.planeKey}` : `refPlane:${it.planeKey}`);
    } else if (it.kind === "refPoint") {
      treeKeys.push(`refPoint:${it.id}`);
    } else if (it.kind === "refCsys") {
      treeKeys.push(`refCsys:${it.id}`);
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

  if (evalPanel === "refPoint" && items.length > 0) {
    applySelectionToRefPointDraft(items[items.length - 1]!);
    return;
  }

  if (evalPanel === "refCsys" && items.length > 0) {
    applySelectionToRefCSYSDraft(items[items.length - 1]!);
    return;
  }

  if (dimXpertMode) {
    renderProps();
    return;
  }

  if (smDraft) { // Sheet Metal
    const edges = items
      .filter((i) => i.kind === "edge" && i.edgeRef)
      .map((i) => edgeRefWithTopo(i.edgeRef!, i.topoId));
    const faces = items
      .filter((i) => i.kind === "face" && i.faceRef)
      .map((i) => ({ ...i.faceRef!, topoId: i.topoId }));
    if (smDraft.kind === "edgeFlange" || smDraft.kind === "miterFlange" || smDraft.kind === "hem") {
      if (edges.length > 0 || items.length === 0) {
        smDraft = { ...smDraft, edges };
        renderProps();
      }
    } else if (smDraft.kind === "closedCorner") {
      if (faces.length > 0 || items.length === 0) {
        smDraft = { ...smDraft, faces };
        renderProps();
      }
    } else if (smDraft.kind === "jog" || smDraft.kind === "sketchedBend" || smDraft.kind === "unfold" || smDraft.kind === "fold") {
      if (faces.length > 0) {
        smDraft = { ...smDraft, fixedFace: faces[0] };
        renderProps();
      }
    }
    return;
  }

  if (wmDraft) { // W3-A: Weldments live face picking
    const faces = items
      .filter((i) => i.kind === "face" && i.faceRef)
      .map((i) => ({ ...i.faceRef!, topoId: i.topoId }));
    if (wmDraft.kind === "endCap" && (faces.length > 0 || items.length === 0)) {
      wmDraft = { ...wmDraft, capFaces: faces };
      renderProps();
    } else if (wmDraft.kind === "gusset" && (faces.length > 0 || items.length === 0)) {
      wmDraft = { ...wmDraft, gussetFaces: faces.slice(0, 2) };
      renderProps();
    } else if (wmDraft.kind === "weldmentTrim" && wmDraft.toolKind === "face" && (faces.length > 0 || items.length === 0)) {
      wmDraft = { ...wmDraft, toolFaces: faces };
      renderProps();
    }
    return;
  }

  if (!draft) return;
  if (draft.kind === "fillet" && draft.filletType === "full_round") { // W2-B: full-round fillet picks 3 adjacent faces
    const faces = items
      .filter((i) => i.kind === "face" && i.faceRef)
      .map((i) => ({ ...i.faceRef!, topoId: i.topoId }));
    if (faces.length > 0 || items.length === 0) {
      draft = { ...draft, faces };
      schedulePreview();
      renderProps();
    }
  } else if (draft.kind === "fillet" || draft.kind === "chamfer") {
    const edges = items
      .filter((i) => i.kind === "edge" && i.edgeRef)
      .map((i) => edgeRefWithTopo(i.edgeRef!, i.topoId));
    if (edges.length > 0 || items.length === 0) {
      draft = { ...draft, edges };
      schedulePreview();
      renderProps();
    }
  } else if (draft.kind === "shell" || draft.kind === "surfaceOffset") {
    const faces = items
      .filter((i) => i.kind === "face" && i.faceRef)
      .map((i) => ({ ...i.faceRef!, topoId: i.topoId }));
    if (faces.length > 0 || items.length === 0) {
      draft = { ...draft, faces };
      schedulePreview();
      renderProps();
    }
  } else if (draft.kind === "surfacePlanar") {
    const edges = items
      .filter((i) => i.kind === "edge" && i.edgeRef)
      .map((i) => edgeRefWithTopo(i.edgeRef!, i.topoId));
    if (edges.length > 0) {
      draft = { ...draft, edges, sketchId: "" };
      schedulePreview();
      renderProps();
    }
  } else if (draft.kind === "surfaceKnit" || (draft.kind === "surfaceTrim" && draft.trimMode === "mutual")) {
    const surfBodyIds = new Set((snap?.surfaceBodies ?? []).map((sb) => sb.id));
    const pickedSurfs = Array.from(new Set(
      items
        .map((i) => i.bodyId || (i.kind === "surface" ? i.id : ""))
        .filter((id) => !!id && surfBodyIds.has(id)),
    ));
    if (pickedSurfs.length > 0) {
      draft = { ...draft, surfaceIds: pickedSurfs };
      schedulePreview();
      renderProps();
    }
  } else if (draft.kind === "surfaceTrim" || draft.kind === "surfaceThicken" || draft.kind === "surfaceCut") {
    const surfBodyIds = new Set((snap?.surfaceBodies ?? []).map((sb) => sb.id));
    const pickedSurf = items
      .map((i) => i.bodyId || (i.kind === "surface" ? i.id : ""))
      .find((id) => !!id && surfBodyIds.has(id));
    const pickedPlane = items.find((i) => i.kind === "plane" && i.planeKey);
    if (draft.kind === "surfaceTrim" && draft.trimToolKind === "plane" && pickedPlane?.planeKey) {
      draft = { ...draft, trimToolId: pickedPlane.planeKey };
      schedulePreview();
      renderProps();
    } else if (pickedSurf) {
      if (draft.kind === "surfaceTrim" && draft.trimToolKind === "surface" && draft.surfaceId && pickedSurf !== draft.surfaceId) {
        draft = { ...draft, trimToolId: pickedSurf };
      } else {
        draft = { ...draft, surfaceId: pickedSurf };
      }
      schedulePreview();
      renderProps();
    }
  } else if (draft.kind === "draft" || draft.kind === "dome" || draft.kind === "wrap" || draft.kind === "splitLine" || draft.kind === "thread") { // W2-B
    const faces = items
      .filter((i) => i.kind === "face" && i.faceRef)
      .map((i) => ({ ...i.faceRef!, topoId: i.topoId }));
    if (faces.length > 0 || items.length === 0) {
      draft = { ...draft, faces, targetFaces: faces };
      schedulePreview();
      renderProps();
    }
  } else if (draft.kind === "mirror" || draft.kind === "splitBody") { // W2-B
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
  lastDocId = snap.docId || "";
  lastDocType = (snap.docType as DocKind) || "part";
  if (lastDocType === "assembly") tab = "assembly";
  else if (lastDocType === "drawing") tab = "drawingLayout";
  else if (snap.sketch) { tab = "sketch"; managerTab = "props"; }
  cachedBodies = snap.bodies ?? [];
  lastBodyRev = snap.bodyRev || 1;
  render();

  events.command.on((cmd) => void runCommand(cmd));
  events.documentChanged.on(async (rev) => {
    if (snap && rev <= snap.revision) return;
    apply((await Solid.stateFor(lastBodyRev)) as SnapshotEx);
  });

  const recovery = await Solid.listRecovery().catch(() => []);
  if (recovery.some((entry) => !entry.backup)) {
    showToast("发现自动恢复副本，可在「文件 → 恢复文档」中打开");
  } else if (snap.docType === "part" && snap.sketches.length === 0) {
    toast($("#toast"), "选择基准面并新建草图，然后拉伸生成实体", false);
  }
}

function resetTransientWorkspaceState() {
  cancelPendingPreview();
  stopExplodeAnimation();
  hideQuickMatesBar();
  draft = null;
  smDraft = null; // Sheet Metal
  wmDraft = null; // W3-A: Weldments
  editFeatureId = "";
  evalPanel = null;
  profileResult = null;
  asmPanel = null;
  drwPanel = null;
  drwTool = "select";
  drwSelected = null;
  quickMateRefs = [];
  selectedAsmCompIds = [];
  vpSelection = [];
  selectedFace = null;
  selectedEdges = [];
  selectedTreeKeys = [];
  selectedTreePrimary = "";
  confirmAtCursor = null;
  interferenceSelectedPair = null;
  sectionCfg = { ...sectionCfg, enabled: false };
  vp.clearGhostPreview();
  vp.setSectionView(null);
  vp.setAssemblySection(null);
  vp.highlightInterferencePair(null);
  vp.setExplodeTriad([], null);
  vp.setBendLines(null); // Sheet Metal
  hideContextToolbar();
}

function apply(nextRaw: Snapshot) {
  const next = nextRaw as SnapshotEx;
  if (evalPanel === "profile" && snap?.sketchRev !== next.sketchRev) {
    profileResult = null;
    evalPanel = null;
    managerTab = next.sketch ? "props" : "tree";
  }
  if (evalPanel === "exact" && snap?.bodyRev !== next.bodyRev) {
    exactResult = null;
    evalPanel = null;
    managerTab = "tree";
  }
  const docSwitched = (next.docId || "") !== lastDocId || ((next.docType as DocKind) || "part") !== lastDocType;
  const wasSketch = !docSwitched ? (snap?.sketch?.id ?? null) : null;
  const wasSketch3D = !docSwitched ? (snap?.sketch3d?.id ?? null) : null; // W2-C
  if (docSwitched || !next.sketch?.entities?.some(e => e?.projection && e.id === projectionPick)) projectionPick = "";
  if (docSwitched || !next.sketch) activeSketchAdvPM = null; // W2-C

  if (docSwitched) {
    resetTransientWorkspaceState();
    lastDocId = next.docId || "";
    lastDocType = ((next.docType as DocKind) || "part");
    if (lastDocType === "assembly") {
      tab = "assembly";
      managerTab = "tree";
    } else if (lastDocType === "drawing") {
      tab = "drawingLayout";
      managerTab = "tree";
      if (!taskPaneTab) taskPaneTab = "views";
    } else {
      tab = next.sketch ? "sketch" : "features";
      managerTab = next.sketch ? "props" : "tree";
    }
    cachedBodies = next.bodies ?? [];
    lastBodyRev = next.bodyRev || 1;
  } else if (next.bodiesOmitted) {
    next.bodies = cachedBodies;
  } else {
    cachedBodies = next.bodies ?? [];
    lastBodyRev = next.bodyRev || lastBodyRev;
  }

  snap = next;
  if (!wasSketch && next.sketch && lastDocType === "part") {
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
  // W2-C: Switch manager tab on entering/exiting 3D Sketch
  if (!wasSketch3D && next.sketch3d && lastDocType === "part") {
    tab = "sketch";
    evalPanel = null;
    draft = null;
    managerTab = "props";
  } else if (wasSketch3D && !next.sketch3d && tab === "sketch") {
    tab = "features";
    if (!draft && !evalPanel) managerTab = "tree";
  }
  render();
  if (docSwitched && lastDocType === "drawing") {
    requestAnimationFrame(() => drawingCanvas?.zoomToFit());
  } else if (docSwitched && (lastDocType === "part" || lastDocType === "assembly")) {
    requestAnimationFrame(() => vp.fit());
  }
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
    else if (key.startsWith("surface:")) out.add(key.slice("surface:".length));
    else if (key.startsWith("refPlane:")) {
      const id = key.slice("refPlane:".length);
      out.add(id);
      out.add(`plane:${id}`);
    } else if (key.startsWith("refAxis:")) {
      out.add(key.slice("refAxis:".length));
    } else if (key.startsWith("refPoint:")) {
      out.add(key.slice("refPoint:".length));
    } else if (key.startsWith("refCsys:")) {
      out.add(key.slice("refCsys:".length));
    } else if (key.startsWith("plane:")) {
      out.add(key.slice("plane:".length));
    } else if (key.startsWith("sketch:")) {
      out.add(key.slice("sketch:".length));
    }
  }
  return out;
}

function currentUIOptions() {
  const docType = snap?.docType || "part";
  const activeCmdTool =
    docType === "drawing"
      ? (drwTool === "select" ? "" : drwTool)
      : (SKETCH_TOOL_TO_CMD[activeTool] ?? activeTool);
  const activePropPanel =
    docType === "assembly"
      ? (asmPanel === "pattern" ? (patternDraft.kind === "circular" ? "circularPattern" : "linearPattern") : asmPanel ?? "")
      : docType === "drawing"
        ? (drwPanel === "sheetFormat" ? "sheetProps" : drwPanel === "tool" ? drwToolOpts.tool : drwPanel ?? "")
        : (draft ? draft.kind : evalPanel ?? "");
  return {
    snapshot: snap!,
    tab,
    selected: selectedTreePrimary,
    selectedKeys: selectedTreeKeys,
    expandedKeys: Array.from(expandedKeys),
    filter: $<HTMLInputElement>("#tree-filter")?.value ?? "",
    sketchTools: docType === "part" && !!snap?.sketch,
    activeTool: activeCmdTool,
    propertyPanel: activePropPanel,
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
  const docType = snap.docType || "part";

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

  renderDocTabs($("#doc-tabs"), snap.tabs ?? [], {
    onSwitch(docId) {
      void Solid.switchTab(docId).then(apply).catch((err) => showToast(err, true));
    },
    async onClose(docId) {
      try {
        if (!(await Solid.confirmCloseTab(docId))) return;
        apply(await Solid.closeTab(docId));
      } catch (err) {
        showToast(err, true);
      }
    },
    onNewDialog() {
      openNewDocModal();
    },
  });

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

  const customViewsRenderer =
    docType === "drawing"
      ? (body: HTMLElement) => renderDrawingViewPaletteInto(body)
      : undefined;

  const customLibraryRenderer =
    docType === "assembly"
      ? (body: HTMLElement) => {
          const draw = () => {
            renderToolboxBrowser(body, toolboxCatalogCache, toolboxDraft, {
              update(patch) {
                toolboxDraft = { ...toolboxDraft, ...patch };
                draw();
              },
              async insert(spec) {
                try {
                  const res = await Solid.insertToolboxComponent({ spec, pos: { x: 0, y: 0, z: 0 }, hasPos: false, fixed: false });
                  apply(res);
                  vp.fit();
                } catch (err) {
                  showToast(err, true);
                }
              },
            });
          };
          if (toolboxCatalogCache.length === 0) {
            void ensureToolboxCatalog().then(draw);
          } else {
            draw();
          }
        }
      : undefined;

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
        render();
      },
      onCommand(cmd) {
        void runCommand(cmd);
      },
      customViewsRenderer,
      customLibraryRenderer,
    },
  );

  const drwStage = $("#drawing-stage");
  const sheetTabsEl = $("#sheet-tabs");
  const viewHud = document.querySelector<HTMLElement>(".view-hud");
  const headsupEl = document.querySelector<HTMLElement>("#headsup-bar");

  if (docType === "drawing") {
    canvas.hidden = true;
    overlay.hidden = true;
    if (viewHud) viewHud.hidden = true;
    if (headsupEl) headsupEl.hidden = true;
    drwStage.hidden = false;
    sheetTabsEl.hidden = false;

    const dc = ensureDrawingCanvas();
    dc.setSheet(snap.drawing ?? null);
    dc.setTool(drwTool);
    dc.setSelected(drwSelected?.kind ?? null, drwSelected?.id ?? null);

    if (snap.drawing) {
      renderSheetTabs(sheetTabsEl, snap.drawing, {
        switchSheet(sheetId) {
          void Solid.switchDrawingSheet(sheetId).then(apply).catch((err) => showToast(err, true));
        },
        addSheet() {
          void runCommand("drw:addSheet");
        },
        openSheetProps() {
          void runCommand("drw:sheetProps");
        },
        deleteSheet(sheetId) {
          void Solid.deleteDrawingSheet(sheetId).then(apply).catch((err) => showToast(err, true));
        },
      });
    }
  } else {
    canvas.hidden = false;
    overlay.hidden = false;
    if (viewHud) viewHud.hidden = false;
    if (headsupEl) headsupEl.hidden = false;
    drwStage.hidden = true;
    sheetTabsEl.hidden = true;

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
    vp.setSketchMode(docType === "part" ? (snap.sketch ?? null) : null, true);
    sketch3d.sync(docType === "part" ? snap : null); // W2-C

    if (docType === "assembly") {
      const dragAllowed = asmPanel === null || (asmPanel === "move" && moveDraft.freeDrag);
      vp.setAssemblyDragEnabled(dragAllowed);
      vp.highlightComponents(selectedAsmCompIds);
      vp.highlightInterferencePair(interferenceSelectedPair);
      syncExplodeTriadToViewport();
    } else {
      vp.setAssemblyDragEnabled(false);
      vp.highlightComponents([]);
      vp.highlightInterferencePair(null);
      vp.setExplodeTriad([], null);
      vp.setAssemblySection(null);
    }
    renderDimLabels();
    // Sheet Metal: display dashed 3D bend centerlines when flattened
    if (docType === "part" && !snap.sketch && snap.sheetMetal?.flattened && snap.sheetMetal.flatPattern?.bendLines?.length) {
      vp.setBendLines(snap.sheetMetal.flatPattern.bendLines);
    } else {
      vp.setBendLines(null);
    }
  }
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
  if (managerTab === "config") {
    const { docId, revision } = snap;
    renderConfigPanel($("#panel-config"), snap, {
      async change(input) {
        const next = await Solid.configure(input, docId, revision);
        vpSelection = [];
        selectedFace = null;
        selectedEdges = [];
        vp.setSelection([]);
        apply(next);
      },
      currentCSV: () => Solid.designTableCSV(),
      openCSV: () => Solid.readDesignTable(),
      async exportCSV() {
        const path = await Solid.exportFile("design-csv");
        if (path) showToast("已导出设计表 " + path, false);
      },
      onError: err => showToast(err, true),
    }, !!draft || !!evalPanel);
  }
  renderDimXpertManagerPanel($("#panel-dimxpert"), snap, dimXpertSelectedId, {
    onCommand: (cmd) => void runCommand(cmd),
    onSelectItem(_kind, id) {
      dimXpertSelectedId = id;
      vp.setDimXpertSelectedId(id);
      render();
    },
    onEditItem(kind, id) {
      dimXpertSelectedId = id;
      dimXpertEditItem = { kind, id };
      dimXpertMode = "dimxpert:edit";
      managerTab = "props";
      vp.setDimXpertSelectedId(id);
      render();
    },
    onDeleteItem(kind, id) {
      void Solid.deleteDimXpertItem(kind, id).then((s) => {
        if (dimXpertSelectedId === id) dimXpertSelectedId = null;
        if (dimXpertEditItem?.id === id) {
          dimXpertMode = null;
          dimXpertEditItem = undefined;
        }
        apply(s);
      }).catch((err) => showToast(err, true));
    },
    onToggleDisplay(showAnn, showStatus) {
      void Solid.setDimXpertDisplay(showAnn, showStatus).then(apply).catch((err) => showToast(err, true));
    },
    onClear() {
      void Solid.clearDimXpert().then((s) => {
        dimXpertSelectedId = null;
        dimXpertMode = null;
        dimXpertEditItem = undefined;
        apply(s);
      }).catch((err) => showToast(err, true));
    },
    onEditSketchDim(sketchId, dimId, val) {
      void editDimFromDimXpert(sketchId, dimId, val);
    },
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
  const filter = $<HTMLInputElement>("#tree-filter")?.value ?? "";

  if (snap.docType === "assembly" && snap.assembly) {
    renderAssemblyTree(
      $("#tree"),
      snap.title || "装配体1",
      snap.assembly,
      {
        filter,
        selectedKeys: selectedTreeKeys,
        expandedKeys,
        displayPaneOpen,
      },
      {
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
          selectedAsmCompIds = selectedTreeKeys
            .filter((k) => k.startsWith("component:"))
            .map((k) => k.slice("component:".length));
          vp.highlightComponents(selectedAsmCompIds);
          if (asmPanel === "move" && selectedAsmCompIds[0]) {
            moveDraft = { ...moveDraft, compId: selectedAsmCompIds[0] };
            renderProps();
          }
          renderTreePanel();
          renderBreadcrumbBar();
        },
        toggleExpand(key) {
          if (key === "folder:mates") {
            if (expandedKeys.has("__mates_collapsed__")) expandedKeys.delete("__mates_collapsed__");
            else expandedKeys.add("__mates_collapsed__");
          } else if (key === "folder:patterns") {
            if (expandedKeys.has("__pat_collapsed__")) expandedKeys.delete("__pat_collapsed__");
            else expandedKeys.add("__pat_collapsed__");
          } else if (expandedKeys.has(key)) {
            expandedKeys.delete(key);
          } else {
            expandedKeys.add(key);
          }
          renderTreePanel();
        },
        toggleFixed(compId) {
          void Solid.toggleComponentFixed(compId).then(apply).catch((err) => showToast(err, true));
        },
        toggleSuppress(compId) {
          void Solid.toggleComponentSuppress(compId).then(apply).catch((err) => showToast(err, true));
        },
        toggleVisibility(compId, currentlyHidden) {
          void Solid.setVisible("component", compId, currentlyHidden).then(apply).catch((err) => showToast(err, true));
        },
        toggleTransparent(compId, currentlyTransparent) {
          const c = snap?.assembly?.components.find((x) => x.id === compId);
          if (!c) return;
          void Solid.setComponentAppearance(compId, c.color || "", !currentlyTransparent, c.hidden, c.displayStyle || "")
            .then(apply)
            .catch((err) => showToast(err, true));
        },
        cycleColor(compId, nextColor) {
          const c = snap?.assembly?.components.find((x) => x.id === compId);
          if (!c) return;
          void Solid.setComponentAppearance(compId, nextColor, c.transparent, c.hidden, c.displayStyle || "")
            .then(apply)
            .catch((err) => showToast(err, true));
        },
        async isolateComponent(compId) {
          if (!snap?.assembly) return;
          try {
            let latest: Snapshot | null = null;
            for (const c of snap.assembly.components) {
              if (c.patternId) continue;
              const shouldShow = c.id === compId;
              if (c.hidden === shouldShow) {
                latest = await Solid.setVisible("component", c.id, shouldShow);
              }
            }
            if (latest) apply(latest);
          } catch (err) {
            showToast(err, true);
          }
        },
        configure(comp) {
          if (!snap) return;
          const { docId, revision } = snap;
          showComponentConfiguration(comp, async id => {
            apply(await Solid.setComponentConfiguration(comp.id, id, docId, revision));
          });
        },
        openPart(compId) {
          void Solid.openComponentPart(compId).then(apply).catch((err) => showToast(err, true));
        },
        removeComponent(compId) {
          void Solid.removeComponent(compId).then(apply).catch((err) => showToast(err, true));
        },
        renameItem(kind, id) {
          startInlineRenameForNode(id, kind);
        },
        editMate(m) {
          openEditMatePM(m);
        },
        repairMate(mateId) {
          void Solid.repairMate(mateId).then(apply).catch((err) => showToast(err, true));
        },
        flipMate(mateId) {
          void Solid.flipMateAlignment(mateId).then(apply).catch((err) => showToast(err, true));
        },
        toggleMateSuppress(mateId) {
          void Solid.toggleMateSuppress(mateId).then(apply).catch((err) => showToast(err, true));
        },
        deleteMate(mateId) {
          void Solid.deleteMate(mateId).then(apply).catch((err) => showToast(err, true));
        },
        deletePattern(patId) {
          void Solid.deleteComponentPattern(patId).then(apply).catch((err) => showToast(err, true));
        },
        toggleExplode(viewId, exploded) {
          stopExplodeAnimation();
          void Solid.setActiveExplodedView(viewId, exploded ? 1 : 0).then(apply).catch((err) => showToast(err, true));
        },
        animateExplode(viewId) {
          void toggleExplodeAnimation(viewId);
        },
        openExplodePM(viewId) {
          openExplodedViewPM(viewId);
        },
        deleteExplodedView(viewId) {
          stopExplodeAnimation();
          void Solid.deleteExplodedView(viewId).then(apply).catch((err) => showToast(err, true));
        },
        openInsertPM() {
          void runCommand("asm:insert");
        },
        mirrorComponent(compId) {
          selectedAsmCompIds = [compId];
          void runCommand("asm:mirror");
        },
        replaceComponent(compId) {
          selectedAsmCompIds = [compId];
          void runCommand("asm:replace");
        },
        copyWithMates(compId) {
          selectedAsmCompIds = [compId];
          void runCommand("asm:copyWithMates");
        },
        toggleAsmFeatureSuppress(featId) {
          void Solid.toggleAssemblyFeatureSuppress(featId).then(apply).catch((err) => showToast(err, true));
        },
        deleteAsmFeature(featId) {
          void Solid.deleteAssemblyFeature(featId).then(apply).catch((err) => showToast(err, true));
        },
      },
    );
    return;
  }

  if (snap.docType === "drawing" && snap.drawing) {
    renderDrawingTree(
      $("#tree"),
      snap.title || "工程图1",
      snap.drawing,
      {
        filter,
        selectedKind: drwSelected?.kind ?? null,
        selectedId: drwSelected?.id ?? null,
        expandedKeys,
      },
      {
        select(kind, id) {
          drwSelected = { kind, id };
          drawingCanvas?.setSelected(kind, id);
          if (kind === "view") {
            openEditDrawingViewPM(id);
          } else {
            renderTreePanel();
            renderBreadcrumbBar();
          }
        },
        toggleExpand(key) {
          if (key.startsWith("sheet:")) {
            const ck = `__collapsed:${key}`;
            if (expandedKeys.has(ck)) expandedKeys.delete(ck);
            else expandedKeys.add(ck);
          } else if (expandedKeys.has(key)) {
            expandedKeys.delete(key);
          } else {
            expandedKeys.add(key);
          }
          renderTreePanel();
        },
        switchSheet(sheetId) {
          void Solid.switchDrawingSheet(sheetId).then(apply).catch((err) => showToast(err, true));
        },
        openSheetProps() {
          void runCommand("drw:sheetProps");
        },
        editView(viewId) {
          openEditDrawingViewPM(viewId);
        },
        deleteView(viewId) {
          void Solid.deleteDrawingView(viewId).then((s) => {
            if (drwSelected?.id === viewId) drwSelected = null;
            if (drwPanel === "editView") drwPanel = null;
            apply(s);
          }).catch((err) => showToast(err, true));
        },
        editBOM(bomId) {
          drwSelected = { kind: "bom", id: bomId };
          drwPanel = "bom";
          managerTab = "props";
          render();
        },
        deleteBOM(bomId) {
          void Solid.deleteBOMTable(bomId).then(apply).catch((err) => showToast(err, true));
        },
        deleteBalloon(id) {
          void Solid.deleteBalloon(id).then(apply).catch((err) => showToast(err, true));
        },
        reattachDimension(id) {
          void handleDrawingCommand("drw:dimension", id);
        },
        deleteDimension(id) {
          void Solid.deleteDrawingDimension(id).then(apply).catch((err) => showToast(err, true));
        },
        deleteNote(id) {
          void Solid.deleteDrawingNote(id).then(apply).catch((err) => showToast(err, true));
        },
        deleteCentermark(id) {
          void Solid.deleteCentermark(id).then(apply).catch((err) => showToast(err, true));
        },
        deleteGDT(id) {
          void Solid.deleteDrawingGDT(id).then(apply).catch((err) => showToast(err, true));
        },
        deleteDatum(id) {
          void Solid.deleteDrawingDatum(id).then(apply).catch((err) => showToast(err, true));
        },
        deleteSurfaceFinish(id) {
          void Solid.deleteDrawingSurfaceFinish(id).then(apply).catch((err) => showToast(err, true));
        },
        deleteWeld(id) {
          void Solid.deleteDrawingWeld(id).then(apply).catch((err) => showToast(err, true));
        },
        deleteHoleCallout(id) {
          void Solid.deleteDrawingHoleCallout(id).then(apply).catch((err) => showToast(err, true));
        },
        deleteCenterline(id) {
          void Solid.deleteDrawingCenterline(id).then(apply).catch((err) => showToast(err, true));
        },
        deleteHoleTable(id) {
          void Solid.deleteDrawingHoleTable(id).then(apply).catch((err) => showToast(err, true));
        },
        deleteRevisionTable(id) {
          void Solid.deleteDrawingRevisionTable(id).then(apply).catch((err) => showToast(err, true));
        },
        deleteCutListTable(id) { // W3-A: Weldments
          void Solid.deleteDrawingCutListTable(id).then(apply).catch((err) => showToast(err, true));
        },
        addSheet() {
          void runCommand("drw:addSheet");
        },
        deleteSheet(sheetId) {
          void Solid.deleteDrawingSheet(sheetId).then(apply).catch((err) => showToast(err, true));
        },
        renameItem(kind, id) {
          startInlineRenameForNode(id, kind);
        },
      },
    );
    return;
  }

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
      } else if (kind === "sketch3d") { // W2-C
        void Solid.editSketch3D(id).then((s) => {
          selectedTreePrimary = `sketch3d:${id}`;
          selectedTreeKeys = [selectedTreePrimary];
          apply(s);
        }).catch((err) => showToast(err, true));
      } else if (kind === "feature") {
        void openEditFeature(id);
      } else if (kind === "refPoint") {
        openEditRefPoint(id);
      } else if (kind === "refCsys") {
        openEditRefCSYS(id);
      } else if (kind === "plane" || kind === "refPlane") {
        void selectSketchPlane(planeSupport(id));
      } else if (kind === "sheetMetal") { // Sheet Metal
        openSheetMetalPM("params");
      } else if (kind === "flatPattern") { // Sheet Metal
        void runCommand("sheet:flatten");
      } else if (kind === "weldment") { // W3-A: Weldments
        void openWeldmentPM("cutList");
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
      void runHistoryAction(id, "suppress");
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
      if (evalPanel === "pickPlane" || evalPanel === "relinkPlane") {
        void Solid.beginSketch(id).then(apply).catch((err) => showToast(err, true));
      }
      if (evalPanel === "refPlane") {
        refPlaneDraft = { ...refPlaneDraft, base: id, baseFace: undefined };
        renderProps();
      }
      if (evalPanel === "refPoint") {
        applySelectionToRefPointDraft({ kind: "plane", id, planeKey: id, plane: pl, label: planeLabelForKey(id) });
      }
      if (evalPanel === "refCsys") {
        applySelectionToRefCSYSDraft({ kind: "plane", id, planeKey: id, plane: pl, label: planeLabelForKey(id) });
      }
    }
  } else if (kind === "refAxis") {
    const ra = (snap?.refAxes ?? []).find((a) => a.id === id);
    if (ra) {
      if (evalPanel === "refPoint") {
        applySelectionToRefPointDraft({ kind: "axis", id: ra.id, label: ra.name, point: ra.origin, normal: ra.dir });
      } else if (evalPanel === "refCsys") {
        applySelectionToRefCSYSDraft({ kind: "axis", id: ra.id, label: ra.name, point: ra.origin, normal: ra.dir });
      }
    }
  } else if (kind === "refPoint") {
    const pt = (snap?.refPoints ?? []).find((p) => p.id === id);
    if (pt) {
      vpSelection = [{ kind: "refPoint", id: pt.id, point: pt.pos, label: pt.name }];
      vp.setSelection(vpSelection);
      if (evalPanel === "refPoint") {
        applySelectionToRefPointDraft(vpSelection[0]!);
      } else if (evalPanel === "refCsys") {
        applySelectionToRefCSYSDraft(vpSelection[0]!);
      } else if (evalPanel === "measure") {
        routeSelectionToActivePanel(vpSelection);
      }
    }
  } else if (kind === "refCsys") {
    const cs = (snap?.refCsys ?? []).find((c) => c.id === id);
    if (cs) {
      vpSelection = [{ kind: "refCsys", id: cs.id, point: cs.origin, label: cs.name }];
      vp.setSelection(vpSelection);
    }
  } else if (kind === "material") { // W2-B: clicking Material node opens Material Library
    void runCommand("evaluate:material");
    return;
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
  } else if (kind === "refPoint") {
    actions.push(
      { id: "tree:edit", label: "编辑参考点", icon: "refPoint" },
      { id: "tree:suppress", label: "压缩", icon: "cancel" },
      { id: "tree:delete", label: "删除", icon: "trash", danger: true },
    );
  } else if (kind === "refCsys") {
    actions.push(
      { id: "tree:edit", label: "编辑坐标系", icon: "refCsys" },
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
      else if (kind === "refPoint") openEditRefPoint(id);
      else if (kind === "refCsys") openEditRefCSYS(id);
    } else if (act === "tree:suppress") {
      void runHistoryAction(id, "suppress", kind);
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
  } else if (kind === "refPoint") {
    const pt = (snap?.refPoints ?? []).find((p) => p.id === id);
    items.push(
      { id: "tree:edit", label: "编辑参考点", icon: "refPoint" },
      { id: "tree:vis", label: isHidden ? "显示参考点" : "隐藏参考点", icon: "eye" },
      { id: "tree:suppress", label: pt?.suppressed ? "解除压缩" : "压缩", icon: "cancel" },
      { id: "tree:rename", label: "重命名", icon: "properties", shortcut: "F2" },
      { separator: true },
      { id: "tree:delete", label: "删除参考点", icon: "trash", danger: true },
    );
  } else if (kind === "refCsys") {
    const cs = (snap?.refCsys ?? []).find((c) => c.id === id);
    items.push(
      { id: "tree:edit", label: "编辑坐标系", icon: "refCsys" },
      { id: "tree:vis", label: isHidden ? "显示坐标系" : "隐藏坐标系", icon: "eye" },
      { id: "tree:suppress", label: cs?.suppressed ? "解除压缩" : "压缩", icon: "cancel" },
      { id: "tree:rename", label: "重命名", icon: "properties", shortcut: "F2" },
      { separator: true },
      { id: "tree:delete", label: "删除坐标系", icon: "trash", danger: true },
    );
  } else if (kind === "sketch") {
    const editingThis = snap?.sketch?.id === id;
    items.push(
      editingThis
        ? { id: "sketch:finish", label: "退出并保存草图", icon: "exitSketch" }
        : { id: "tree:edit", label: "编辑草图", icon: "sketch" },
      ...(!snap?.sketch || editingThis ? [{ id: "tree:profile", label: "检查草图", icon: "check" }] : []),
      { id: "tree:vis", label: isHidden ? "显示草图" : "隐藏草图", icon: "eye" },
      ...(!snap?.sketch ? [{ id: "tree:relink", label: "编辑草图平面…", icon: "plane" }] : []),
      { id: "tree:exportDxf", label: "导出 DXF…", icon: "export" },
      { id: "tree:rename", label: "重命名", icon: "properties", shortcut: "F2" },
      { separator: true },
      { id: "tree:delete", label: "删除草图", icon: "trash", danger: true },
    );
  } else if (kind === "sketch3d") { // W2-C: 3D Sketch tree context menu
    const editingThis = snap?.sketch3d?.id === id;
    items.push(
      editingThis
        ? { id: "sketch:finish", label: "退出并保存 3D 草图", icon: "exitSketch" }
        : { id: "tree:edit", label: "编辑 3D 草图", icon: "sketch" },
      { id: "tree:vis", label: isHidden ? "显示 3D 草图" : "隐藏 3D 草图", icon: "eye" },
      { id: "tree:rename", label: "重命名", icon: "properties", shortcut: "F2" },
      { separator: true },
      { id: "tree:delete", label: "删除 3D 草图", icon: "trash", danger: true },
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
  } else if (kind === "material") { // W2-B: clicking Material node opens Material Library
    void runCommand("evaluate:material");
    return;
  } else if (kind === "body") {
    items.push(
      { id: "tree:vis", label: isHidden ? "显示实体" : "隐藏实体", icon: "eye" },
      { id: "tree:color", label: "切换外观颜色", icon: "appearance" },
    );
  } else if (kind === "part") {
    items.push(
      { id: "tree:rename", label: "重命名零件", icon: "properties", shortcut: "F2" },
      { id: "rebuild", label: "重建模型", icon: "rebuild", shortcut: "Ctrl+B" },
      { id: "forceRebuild", label: "强制重建", icon: "rebuild", shortcut: "Ctrl+Q" },
    );
  }
  if (["sketch", "sketch3d", "feature", "refPlane", "refAxis", "refPoint", "refCsys", "curve3d"].includes(kind)) {
    items.splice(1, 0, { id: "tree:dependencies", label: "父子关系…", icon: "treeMgr" });
  }
  if (items.length === 0) return;

  showContextMenu(items, clientX, clientY, (act) => {
    if (act === "tree:sketch") void Solid.beginSketch(id).then(apply).catch((err) => showToast(err, true));
    else if (act === "tree:normalTo") {
      const pl = resolvePlaneByKey(id);
      if (pl) vp.normalTo(pl, true);
    } else if (act === "tree:vis") void Solid.setVisible(kind, id, isHidden).then(apply).catch((err) => showToast(err, true));
    else if (act === "tree:dependencies") void runHistoryAction(id, "inspect");
    else if (act === "tree:profile") void checkProfile(id).catch(err => showToast(err));
    else if (act === "tree:relink") {
      draft = null;
      editFeatureId = "";
      confirmAtCursor = null;
      relinkSketchID = id;
      evalPanel = "relinkPlane";
      managerTab = "props";
      render();
    } else if (act === "tree:exportDxf") void Solid.exportSketchDXF(id).then(() => Solid.stateFor(lastBodyRev)).then(apply).catch((err) => showToast(err, true));
    else if (act === "tree:rename") startInlineRenameForNode(id, kind);
    else if (act === "tree:delete") void deleteTreeNode(id, kind);
    else if (act === "tree:edit") {
      if (kind === "sketch") void Solid.editSketch(id).then(apply).catch((err) => showToast(err, true));
      else if (kind === "sketch3d") void Solid.editSketch3D(id).then(apply).catch((err) => showToast(err, true)); // W2-C
      else if (kind === "feature") void openEditFeature(id);
      else if (kind === "refPoint") openEditRefPoint(id);
      else if (kind === "refCsys") openEditRefCSYS(id);
    } else if (act === "tree:editSketch") {
      const feat = snap?.features.find((f) => f.id === id);
      if (feat?.sketchId) void Solid.editSketch(feat.sketchId).then(apply).catch((err) => showToast(err, true));
    } else if (act === "tree:suppress") void runHistoryAction(id, "suppress", kind);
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
  if (kind === "part" || kind === "assembly" || kind === "drawing") return snap.title || id;
  if (kind === "component") return snap.assembly?.components.find((c) => c.id === id)?.name ?? id;
  if (kind === "sheet") return snap.drawing?.sheets.find((s) => s.id === id)?.name ?? id;
  if (kind === "sketch") return snap.sketches.find((s) => s.id === id)?.name ?? id;
  if (kind === "sketch3d") return (snap.sketches3d ?? []).find((s) => s.id === id)?.name ?? id; // W2-C
  if (kind === "feature") return snap.features.find((f) => f.id === id)?.name ?? id;
  if (kind === "refPlane") return (snap.refPlanes ?? []).find((p) => p.id === id)?.name ?? id;
  if (kind === "refAxis") return (snap.refAxes ?? []).find((a) => a.id === id)?.name ?? id;
  if (kind === "refPoint") return (snap.refPoints ?? []).find((p) => p.id === id)?.name ?? id;
  if (kind === "refCsys") return (snap.refCsys ?? []).find((c) => c.id === id)?.name ?? id;
  return id;
}

function startInlineRenameForNode(id: string, kind: string) {
  const key = canonicalTreeKey(kind, id);
  const currentName = currentLabelForNode(id, kind);
  startInlineTreeRename($("#tree"), key, currentName, (newName) => {
    void Solid.renameItem(kind, id, newName).then(apply).catch((err) => showToast(err, true));
  });
}

function deleteTreeNode(id: string, kind: string) {
  return runHistoryAction(id, "delete", kind);
}

async function runHistoryAction(id: string, action: "inspect" | "suppress" | "delete", kind = "feature") {
  if (!snap) return;
  const { docId, revision } = snap;
  try {
    if (action !== "inspect" && (snap.sketch || draft)) throw new Error("请先完成当前编辑");
    while (id) {
      const impact = await Solid.historyImpact(id);
      if (snap.docId !== docId || snap.revision !== revision) throw new Error("历史已更改，请重新检查父子关系");
      if (action === "inspect") {
        id = (await showHistory(impact, action)) ?? "";
        continue;
      }
      const cascade = action === "delete" ? impact.dependents.length > 0
        : !impact.node.suppressed && impact.dependents.some(n => n.kind === "feature" && !n.suppressed);
      if (cascade && await showHistory(impact, action) !== "confirm") return;
      const next = await Solid.changeHistory({ id, kind, action, cascade }, docId, revision);
      selectedTreeKeys = [];
      selectedTreePrimary = "";
      vpSelection = [];
      selectedFace = null;
      selectedEdges = [];
      vp.setSelection([]);
      apply(next);
      return;
    }
  } catch (err) {
    showToast(err, true);
  }
}

// ---- PropertyManager ------------------------------------------------------

async function checkProfile(id?: string) {
  if (!snap || !id) throw new Error("请先编辑草图，或右键单击特征树中的草图");
  if (draft) throw new Error("请先完成或取消特征编辑");
  await flushAndEndDrag(true);
  const { docId, sketchRev } = snap;
  const result = await Solid.checkSketchProfile(id);
  if (snap.docId !== docId || snap.sketchRev !== sketchRev) return;
  if (snap.sketch) {
    activeTool = "select";
    sketch.setTool("select");
  }
  profileResult = result;
  evalPanel = "profile";
  managerTab = "props";
  render();
}

async function selectProfileIssue(id: string, issue: ProfileIssue) {
  if (!issue.entityIds?.length || !snap) return;
  if (!snap.sketch) apply(await Solid.editSketch(id));
  if (snap?.sketch?.id !== id) return;
  evalPanel = null;
  profileResult = null;
  managerTab = "props";
  activeTool = "select";
  sketch.setTool("select");
  sketch.selectedDimId = sketch.selectedRelId = null;
  const pts = issue.kind === "open_endpoint" && issue.anchor
    ? entitiesOf(snap.sketch).filter(e => issue.entityIds!.includes(e.id)).flatMap(e =>
        (e.pts ?? []).flatMap((p, point) =>
          Math.hypot(p.x - issue.anchor!.x, p.y - issue.anchor!.y) < 0.0001 ? [{ entity: e.id, point }] : []))
    : [];
  sketch.setSelection(issue.entityIds, pts);
  syncSketchSelectionToState();
  render();
  showToast(issue.message, issue.severity === "error");
}

function renderProps() {
  if (!snap) return;
  const panel = $("#panel-props");
  const units = currentUnits();

  if (snap.docType === "assembly" && snap.assembly) {
    if (renderAssemblyPropsPanel(panel, snap.assembly, units)) return;
  }
  if (snap.docType === "drawing" && snap.drawing) {
    if (renderDrawingPropsPanel(panel, snap.drawing)) return;
  }

  if (dimXpertMode && snap.docType === "part") {
    managerTab = "props";
    renderManagerTabsOnly();
    const pickedFaceIds = vpSelection
      .filter((s) => s.kind === "face" && s.topoId)
      .map((s) => s.topoId!);
    if (pickedFaceIds.length === 0 && selectedFace?.topoId) {
      pickedFaceIds.push(selectedFace.topoId);
    }
    const pickedEdgeIds = vpSelection
      .filter((s) => s.kind === "edge" && s.topoId)
      .map((s) => s.topoId!);
    renderDimXpertPropertyPanel(panel, {
      mode: dimXpertMode,
      snap,
      pickedFaceIds,
      pickedEdgeIds,
      editItem: dimXpertEditItem,
      onClose() {
        dimXpertMode = null;
        dimXpertEditItem = undefined;
        managerTab = "dimxpert";
        render();
      },
      async onApplyAuto(input) {
        try {
          const s = await Solid.autoDimXpertScheme(input);
          dimXpertMode = null;
          managerTab = "dimxpert";
          apply(s);
        } catch (err) {
          showToast(err, true);
        }
      },
      async onApplyDatum(input) {
        try {
          const s = await Solid.addDimXpertDatum(input);
          apply(s);
        } catch (err) {
          showToast(err, true);
        }
      },
      async onApplySize(input) {
        try {
          const s = await Solid.addDimXpertSize(input);
          apply(s);
        } catch (err) {
          showToast(err, true);
        }
      },
      async onApplyLocation(input) {
        try {
          const s = await Solid.addDimXpertLocation(input);
          apply(s);
        } catch (err) {
          showToast(err, true);
        }
      },
      async onApplyGDT(input) {
        try {
          const s = await Solid.addDimXpertGDT(input);
          apply(s);
        } catch (err) {
          showToast(err, true);
        }
      },
      async onApplyUpdate(input) {
        try {
          const s = await Solid.updateDimXpertItem(input);
          dimXpertMode = null;
          dimXpertEditItem = undefined;
          managerTab = "dimxpert";
          apply(s);
        } catch (err) {
          showToast(err, true);
        }
      },
      async onDeleteItem(kind, id) {
        try {
          const s = await Solid.deleteDimXpertItem(kind, id);
          dimXpertMode = null;
          dimXpertEditItem = undefined;
          if (dimXpertSelectedId === id) dimXpertSelectedId = null;
          managerTab = "dimxpert";
          apply(s);
        } catch (err) {
          showToast(err, true);
        }
      },
    });
    return;
  }

  if (smDraft) { // Sheet Metal
    managerTab = "props";
    renderManagerTabsOnly();
    renderSheetMetalPropertyManager(panel, snap, smDraft, units, {
      update(patch) {
        if (!smDraft) return;
        smDraft = { ...smDraft, ...patch };
        renderProps();
      },
      commit() {
        void commitSheetMetalDraft();
      },
      cancel() {
        smDraft = null;
        managerTab = "tree";
        render();
      },
      toggleFlatten() {
        void runCommand("sheet:flatten");
      },
      exportFlatDxf() {
        void runCommand("sheet:exportFlatDxf");
      },
    });
    return;
  }

  if (wmDraft) { // W3-A: Weldments
    managerTab = "props";
    renderManagerTabsOnly();
    renderWeldmentPropertyManager(panel, snap, wmDraft, weldmentCatalogCache, units, {
      update(patch) {
        if (!wmDraft) return;
        wmDraft = { ...wmDraft, ...patch };
        renderProps();
      },
      commit() {
        void commitWeldmentDraft();
      },
      cancel() {
        wmDraft = null;
        managerTab = "tree";
        render();
      },
    });
    return;
  }

  if (evalPanel === "profile" && profileResult) {
    const id = profileResult.sketchId!;
    renderProfileReport(panel, profileResult,
      issue => void selectProfileIssue(id, issue).catch(err => showToast(err)),
      () => {
        profileResult = null;
        evalPanel = null;
        managerTab = snap?.sketch ? "props" : "tree";
        render();
      });
    return;
  }
  if (evalPanel === "exact" && exactResult) {
    const m = exactResult.model;
    panel.innerHTML = `<div class="property">
      <div class="pm-head"><div class="pm-title-row"><strong>精确几何</strong>
      <button type="button" class="iconbtn cancel" id="pm-cancel" title="关闭 (Esc)">✕</button></div></div>
      <div class="pm-body"><div class="pm-msg-box info">OCCT 7.9.3 已验证闭合实体</div>
      <div class="pm-dims">
        <span>体积</span><span>${m.volume.toFixed(4)} mm³</span>
        <span>面积</span><span>${m.area.toFixed(4)} mm²</span>
        <span>实体 / 壳</span><span>${m.solids} / ${m.shells}</span>
        <span>面 / 边 / 顶点</span><span>${m.faces} / ${m.edges} / ${m.vertices}</span>
        <span>平面 / 圆柱面</span><span>${m.planes} / ${m.cylinders}</span>
      </div>
      <p class="pm-note">当前零件按特征历史精确重建。常规质量属性仍按显示网格计算。</p>
      <div class="pm-quick-planes"><button data-exact="step-exact">导出 STEP…</button><button data-exact="iges">导出 IGES…</button></div>
      </div></div>`;
    panel.querySelector("#pm-cancel")!.addEventListener("click", () => {
      evalPanel = null;
      managerTab = "tree";
      render();
    });
    panel.querySelectorAll<HTMLButtonElement>("[data-exact]").forEach(b =>
      b.addEventListener("click", () => void runCommand(`export:${b.dataset.exact}`)));
    return;
  }

  if (evalPanel === "pickPlane" || evalPanel === "relinkPlane") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderPlanePickPanel(
      panel,
      (plane) => void selectSketchPlane(planeSupport(plane)),
      () => {
        evalPanel = null;
        managerTab = "tree";
        render();
      },
      evalPanel === "relinkPlane",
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
    const csysOpts = (snap?.refCsys ?? [])
      .filter((c) => !c.suppressed && !c.rolledBack && !c.error)
      .map((c) => ({ id: c.id, name: c.name }));
    renderMassPanel(
      panel,
      massResult,
      units,
      () => {
        evalPanel = null;
        managerTab = snap?.sketch ? "props" : "tree";
        render();
      },
      csysOpts,
      massCsysId,
      (nextCsysId) => {
        massCsysId = nextCsysId;
        void refreshMassProperties();
      },
    );
    return;
  }

  // W2-B: 3D Curve, Material Library & Draft Analysis PropertyManagers
  if (evalPanel === "curve3d" && curve3DDraft && snap) {
    managerTab = "props";
    renderManagerTabsOnly();
    renderCurve3DPanel(panel, snap, curve3DDraft, {
      update(patch) {
        if (!curve3DDraft) return;
        curve3DDraft = { ...curve3DDraft, ...patch };
        renderProps();
      },
      async commit(input) {
        try {
          const next = await Solid.addCurve3D(input);
          evalPanel = null;
          curve3DDraft = null;
          managerTab = "tree";
          apply(next);
        } catch (err) {
          showToast(err, true);
        }
      },
      cancel() {
        evalPanel = null;
        curve3DDraft = null;
        managerTab = "tree";
        render();
      },
    });
    return;
  }

  if (evalPanel === "material" && snap) {
    managerTab = "props";
    renderManagerTabsOnly();
    const list = materialsCache ?? [];
    renderMaterialLibraryPanel(panel, snap, list, selectedMaterialId || snap.material?.id || list[0]?.id || "", materialTargetBodyId, {
      select(id) {
        selectedMaterialId = id;
        renderProps();
      },
      setTargetBody(bodyId) {
        materialTargetBodyId = bodyId;
        renderProps();
      },
      async apply(matId, bodyId) {
        try {
          const next = await Solid.setMaterial(matId, bodyId);
          apply(next);
          showToast(`已应用材质`, false);
        } catch (err) {
          showToast(err, true);
        }
      },
      async clear(bodyId) {
        try {
          const next = await Solid.clearMaterial(bodyId);
          apply(next);
        } catch (err) {
          showToast(err, true);
        }
      },
      close() {
        evalPanel = null;
        managerTab = "tree";
        render();
      },
    });
    return;
  }

  if (evalPanel === "draftAnalysis") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderDraftAnalysisPanel(panel, draftPullDir, draftReqAngle, draftAnalysisResult, {
      update(pdir, ang) {
        draftPullDir = pdir;
        draftReqAngle = ang;
      },
      async run() {
        try {
          draftAnalysisResult = await Solid.analyzeDraft(draftPullDir, draftReqAngle);
          vp.setDraftAnalysis(draftAnalysisResult);
          renderProps();
        } catch (err) {
          showToast(err, true);
        }
      },
      close() {
        evalPanel = null;
        draftAnalysisResult = null;
        vp.setDraftAnalysis(null);
        managerTab = "tree";
        render();
      },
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
          if (snap?.docType === "assembly") {
            void applyAssemblySectionSlice();
          } else {
            vp.setSectionView(sectionCfg);
          }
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
          vp.setAssemblySection(null);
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

  if (evalPanel === "refPoint") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderRefPointPanel(panel, refPointDraft, units, {
      update(patch) {
        refPointDraft = { ...refPointDraft, ...patch };
        renderProps();
        void previewRefPointDraft();
      },
      clearSlot(slot) {
        clearRefPointSlot(slot);
      },
      ok() {
        void commitRefPoint();
      },
      cancel() {
        closeRefGeomPanels();
      },
    });
    return;
  }

  if (evalPanel === "refCsys") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderRefCSYSPanel(panel, refCsysDraft, units, {
      update(patch) {
        refCsysDraft = { ...refCsysDraft, ...patch };
        renderProps();
        void previewRefCSYSDraft();
      },
      clearSlot(slot) {
        clearRefCSYSSlot(slot);
      },
      ok() {
        void commitRefCSYS();
      },
      cancel() {
        closeRefGeomPanels();
      },
    });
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
        if (dimXpertMode) {
    renderProps();
    return;
  }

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

  // W2-C: 3D Sketch PropertyManager
  if (snap.sketch3d) {
    managerTab = "props";
    renderManagerTabsOnly();
    renderSketch3DPanel(panel, snap.sketch3d, {
      activeTool: sketch3d.tool,
      activePlane: sketch3d.plane,
      selectedIds: sketch3d.selection,
      setTool(t) { sketch3d.setTool(t); },
      setPlane(p) { sketch3d.setPlane(p); },
      addPointXYZ(pt) {
        void Solid.addEntity3D({ kind: "3d_point", pts: [pt] }, []).then(apply).catch((err) => showToast(err, true));
      },
      addConstraint(c) {
        void Solid.addConstraint3D(c).then(apply).catch((err) => showToast(err, true));
      },
      updateDimension(id, value) {
        void Solid.updateDimension3D(id, value).then(apply).catch((err) => showToast(err, true));
      },
      deleteConstraint(id) {
        void Solid.deleteConstraint3D(id).then(apply).catch((err) => showToast(err, true));
      },
      finish() { void runCommand("sketch:finish"); },
      cancel() { void runCommand("sketch:cancel"); },
    });
    return;
  }

  if (snap.sketch) {
    managerTab = "props";
    renderManagerTabsOnly();
    // W2-C: 2D Advanced Sketch PropertyManagers (Text / Transform / Block / FullyDefine / Patterns)
    if (activeSketchAdvPM) {
      renderSketchAdvPM(panel, activeSketchAdvPM, snap, snap.sketch, {
        selectedIds: sketch.selection,
        onClose() {
          activeSketchAdvPM = null;
          renderProps();
        },
        async onAddOrUpdateText(input) { apply(await Solid.addOrUpdateSketchText(input)); },
        async onTransform(input) { apply(await Solid.transformSketchEntities(input)); },
        async onBlockOp(input) { apply(await Solid.sketchBlockOp(input)); },
        async onFullyDefine(opts) { apply(await Solid.fullyDefineSketch(opts)); },
        async onLinearPattern(ids, d1, c1, s1, d2, c2, s2) {
          apply(await Solid.linearSketchPattern(ids, d1, c1, s1, d2, c2, s2));
        },
        async onCircularPattern(ids, center, count, angleDeg) {
          apply(await Solid.circularSketchPattern(ids, center, count, angleDeg));
        },
      });
      return;
    }
    renderSketchPanel(panel, snap, snap.sketch, {
      projectionPick,
      selectProjection(id) {
        projectionPick = "";
        sketch.setTool("select");
        sketch.setSelection([id]);
        syncSketchSelectionToState();
        renderProps();
      },
      rebindProjection(id) {
        projectionPick = id;
        activeTool = "convert";
        sketch.setTool("convert");
        renderProps();
        showToast("单击新的实体边线，按 Esc 取消重选", false);
      },
      detachProjection(ids) {
        projectionPick = "";
        sketch.setTool("select");
        void Solid.editProjection("detach", ids, "").then(apply).catch(error => showToast(error, true));
      },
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
  const mode: "none" | "sketch" | "feature" = snap?.sketch || snap?.sketch3d // W2-C
    ? "sketch"
    : draft || evalPanel === "section" || evalPanel === "refPlane" || evalPanel === "refPoint" || evalPanel === "refCsys"
      ? "feature"
      : "none";
  renderConfirmationCorner(
    $("#confirm-corner"),
    mode,
    {
      ok() {
        confirmAtCursor = null;
        if (snap?.sketch || snap?.sketch3d) void runCommand("sketch:finish"); // W2-C
        else if (draft) void commitFeature();
        else if (evalPanel === "section") { evalPanel = null; managerTab = "tree"; render(); }
        else if (evalPanel === "refPlane") void commitRefPlanes();
        else if (evalPanel === "refPoint") void commitRefPoint();
        else if (evalPanel === "refCsys") void commitRefCSYS();
      },
      cancel() {
        confirmAtCursor = null;
        if (snap?.sketch || snap?.sketch3d) void runCommand("sketch:cancel"); // W2-C
        else if (draft) cancelFeaturePM();
        else if (evalPanel === "section") {
          evalPanel = null;
          sectionCfg = { ...sectionCfg, enabled: false };
          vp.setSectionView(null);
          managerTab = "tree";
          render();
        } else if (evalPanel === "refPlane" || evalPanel === "refPoint" || evalPanel === "refCsys") {
          closeRefGeomPanels();
        }
      },
    },
    confirmAtCursor,
  );
}

function renderBreadcrumbBar() {
  if (!snap) return;
  const docType = snap.docType || "part";
  if (docType === "drawing" && snap.drawing) {
    const items: BreadcrumbItem[] = [
      { id: "drawing", kind: "drawing", label: snap.title || "工程图1", icon: "drawingDoc" },
      { id: snap.drawing.activeSheetId, kind: "view", label: snap.drawing.name, icon: "sheetFormat" },
    ];
    if (drwSelected?.kind === "view") {
      const v = snap.drawing.views.find((x) => x.view.id === drwSelected!.id);
      if (v) items.push({ id: v.view.id, kind: "view", label: v.view.name, icon: "drawingView" });
    }
    renderBreadcrumb($("#breadcrumb"), items, (it) => {
      if (it.kind === "view" && snap?.drawing?.views.some((v) => v.view.id === it.id)) {
        openEditDrawingViewPM(it.id);
      }
    });
    return;
  }
  if (docType === "assembly" && snap.assembly) {
    const items: BreadcrumbItem[] = [
      { id: "assembly", kind: "assembly", label: snap.title || "装配体1", icon: "assemblyDoc" },
    ];
    if (selectedAsmCompIds[0]) {
      const comp = snap.assembly.components.find((c) => c.id === selectedAsmCompIds[0]);
      if (comp) items.push({ id: comp.id, kind: "component", label: comp.name, icon: "logo" });
    }
    renderBreadcrumb($("#breadcrumb"), items, (it) => {
      if (it.kind === "component") {
        void Solid.openComponentPart(it.id).then(apply).catch((err) => showToast(err, true));
      }
    });
    return;
  }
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
      cursorSheet,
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
  if (snap?.docType === "drawing" && cursorSheet) {
    coords.textContent = `图纸 X: ${cursorSheet.x.toFixed(1)}  Y: ${cursorSheet.y.toFixed(1)} mm`;
    return;
  }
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
    if (d.kind === "fillet" && d.filletType === "full_round") filter = "face"; // W2-B
    else if (d.kind === "fillet" || d.kind === "chamfer" || d.kind === "surfacePlanar") filter = "edge";
    else if (d.kind === "shell" || d.kind === "draft" || d.kind === "surfaceOffset" || d.kind === "dome" || d.kind === "wrap" || d.kind === "splitLine" || d.kind === "thread") filter = "face"; // W2-B
    else if (d.kind === "mirror" || d.kind === "splitBody") filter = "plane"; // W2-B
  }
  vp.setSelectionFilter(filter);
}

function draftToFeatureInput(d: FeatureDraft): FeatureInput {
  return applyPartAdvDraftToInput(d, { // W2-B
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
    capEnds: d.capEnds,
    surfaceId: d.surfaceId,
    surfaceIds: d.surfaceIds,
    trimToolKind: d.trimToolKind,
    trimToolId: d.trimToolId,
    trimMode: d.trimMode,
    trimKeep: d.trimKeep,
    tryFormSolid: d.tryFormSolid,
    mergeEntities: d.mergeEntities,
    knitTolerance: d.knitTolerance,
    thickenSide: d.thickenSide,
    flipCut: d.flipCut,
    flipOffset: d.flipOffset,
  }); // W2-B
}

function buildHandleForDraft(d: FeatureDraft, isToolMesh: boolean) {
  if (!snap || (d.kind !== "extrude" && d.kind !== "surfaceExtrude") || d.through ||
      !["", "blind", "midplane", "twoDir", "both"].includes(d.endCondition ?? "")) return null;
  const symmetric = d.midplane || d.endCondition === "midplane";
  const twoDirections = d.both || d.endCondition === "twoDir" || d.endCondition === "both";
  const fixedDepth = !symmetric && twoDirections ? Math.max(0, d.depth2 ?? 0) : 0;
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
    fixedDepth: isToolMesh && !d.draft && !d.draft2 ? fixedDepth : undefined,
    origin: { x: worldOrig.x, y: worldOrig.y, z: worldOrig.z },
    dir: { x: nb.x, y: nb.y, z: nb.z },
    value: d.depth,
    min: 0.5,
    max: 2000,
    unit: "mm",
    label: "深度",
  };
}

function cancelPendingPreview() {
  ++previewReqSeq;
  if (previewTimer !== null) clearTimeout(previewTimer);
  previewTimer = null;
}

function schedulePreview(dragging = false) {
  cancelPendingPreview();
  if (!draft || draft.previewVisible === false) {
    vp.clearGhostPreview();
    return;
  }
  // A changed sketch/direction must not be draggable using the old mesh.
  if (!dragging) vp.setFeatureHandle(null);
  previewTimer = window.setTimeout(() => {
    previewTimer = null;
    void runLivePreview(dragging);
  }, 45);
}

async function runLivePreview(dragging = false) {
  if (!draft || draft.previewVisible === false) return;
  const current = draft;
  const seq = ++previewReqSeq;
  try {
    const prev = await Solid.previewFeature(draftToFeatureInput(current));
    if (seq !== previewReqSeq || draft !== current) return;
    if (prev.bodies.length === 0 && prev.error) {
      if (!dragging) vp.clearGhostPreview();
    } else {
      const op = prev.op === "cut" ? "cut" : prev.op === "detail" ? "detail" : prev.op === "surface" ? "surface" : "boss";
      vp.setGhostPreview({
        op,
        bodies: prev.bodies.map((b) => ({
          positions: b.positions,
          normals: b.normals,
          edges: b.edges,
          openEdges: b.openEdges,
          isSurface: b.isSurface,
        })),
        handle: buildHandleForDraft(current, prev.bodies.length === 1 && (prev.bodies[0]?.id === "preview" || prev.bodies[0]?.id === "preview_surface")),
      });
    }
    const pmHost = document.querySelector<HTMLElement>("#panel-props");
    if (pmHost) showError(pmHost, prev.error ?? "");
  } catch (err) {
    if (seq !== previewReqSeq || draft !== current) return;
    if (!dragging) vp.clearGhostPreview();
    const pmHost = document.querySelector<HTMLElement>("#panel-props");
    if (pmHost) showError(pmHost, err instanceof Error ? err.message : String(err));
  }
}

export async function openEditFeature(featureId: string) {
  if (!snap) return;
  try {
    const params = await Solid.getFeature(featureId);
    // Sheet Metal: open dedicated Sheet Metal PropertyManager when editing a sheet metal feature.
    const smKinds: SheetMetalCommandKind[] = [
      "baseFlange", "edgeFlange", "miterFlange", "hem", "jog",
      "sketchedBend", "closedCorner", "vent", "unfold", "fold",
    ];
    if (smKinds.includes(params.kind as SheetMetalCommandKind)) {
      const base = defaultSheetMetalDraft(params.kind as SheetMetalCommandKind, snap, params.edges ?? [], params.faces ?? []);
      const sm = params.sheetMetal;
      smDraft = {
        ...base,
        editId: featureId,
        sketchId: params.sketchId || base.sketchId,
        fixedFace: sm?.fixedFace ?? base.fixedFace,
        thickness: sm?.thickness || params.thickness || base.thickness,
        bendRadius: sm?.bendRadius || params.radius || base.bendRadius,
        useDefaultRad: sm?.useDefaultRad ?? base.useDefaultRad,
        kFactor: sm?.kFactor || base.kFactor,
        bendAllowanceMode: (sm?.bendAllowanceMode as SheetMetalDraft["bendAllowanceMode"]) || base.bendAllowanceMode,
        bendAllowanceValue: sm?.bendAllowanceValue ?? base.bendAllowanceValue,
        bendDeductionValue: sm?.bendDeductionValue ?? base.bendDeductionValue,
        autoRelief: (sm?.autoRelief as SheetMetalDraft["autoRelief"]) || base.autoRelief,
        reliefRatio: sm?.reliefRatio || base.reliefRatio,
        angleDeg: sm?.angleDeg || params.angle || base.angleDeg,
        length: sm?.length || params.depth || base.length,
        position: (sm?.position as SheetMetalDraft["position"]) || base.position,
        miterGap: sm?.miterGap || base.miterGap,
        offset: sm?.offset ?? base.offset,
        reverseDir: sm?.reverseDir ?? params.reverse ?? false,
        hemType: (sm?.hemType as SheetMetalDraft["hemType"]) || base.hemType,
        gap: sm?.gap || base.gap,
        cornerType: (sm?.cornerType as SheetMetalDraft["cornerType"]) || base.cornerType,
        cornerGap: sm?.cornerGap || base.cornerGap,
        ribWidth: sm?.ribWidth || base.ribWidth,
        sparWidth: sm?.sparWidth || base.sparWidth,
        ribCount: sm?.ribCount || base.ribCount,
        sparCount: sm?.sparCount || base.sparCount,
        allBends: sm?.allBends ?? base.allBends,
        bendIds: sm?.bendIds ?? [],
      };
      draft = null;
      evalPanel = null;
      managerTab = "props";
      render();
      return;
    }
    // W3-A: Weldments edit PropertyManager
    const wmKinds: WeldmentCommandKind[] = ["structuralMember", "weldmentTrim", "endCap", "gusset"];
    if (wmKinds.includes(params.kind as WeldmentCommandKind)) {
      if (weldmentCatalogCache.length === 0) {
        try { weldmentCatalogCache = await Solid.getWeldmentProfiles(); } catch { /* fallback */ }
      }
      const base = defaultWeldmentDraft(params.kind as WeldmentCommandKind, snap, params.faces ?? []);
      const wf = params.weldment;
      wmDraft = {
        ...base,
        editId: featureId,
        sketchId: params.sketchId || base.sketchId,
        standard: wf?.standard || base.standard,
        profileType: wf?.profileType || base.profileType,
        profileSize: wf?.profileSize || base.profileSize,
        cornerTreatment: (wf?.cornerTreatment as WeldmentDraft["cornerTreatment"]) || base.cornerTreatment,
        weldGap: wf?.weldGap ?? base.weldGap,
        rotationDeg: wf?.rotationDeg ?? base.rotationDeg,
        mirrorProfile: wf?.mirrorProfile ?? base.mirrorProfile,
        mirrorAxis: (wf?.mirrorAxis as WeldmentDraft["mirrorAxis"]) || base.mirrorAxis,
        trimType: (wf?.trimType as WeldmentDraft["trimType"]) || base.trimType,
        targetBodyIds: wf?.targetBodyIds ?? base.targetBodyIds,
        toolBodyIds: wf?.toolBodyIds ?? base.toolBodyIds,
        toolPlane: wf?.toolPlane || base.toolPlane,
        toolFaces: wf?.toolFaces ?? base.toolFaces,
        toolKind: (wf?.toolFaces?.length ? "face" : (wf?.toolPlane ? "plane" : "body")),
        allowExtension: wf?.allowExtension ?? base.allowExtension,
        capFaces: wf?.capFaces ?? base.capFaces,
        capBodyIdx: wf?.capBodyIdx ?? base.capBodyIdx,
        capEnd: (wf?.capEnd as WeldmentDraft["capEnd"]) || base.capEnd,
        capDirection: (wf?.capDirection as WeldmentDraft["capDirection"]) || base.capDirection,
        capThickness: wf?.capThickness || params.thickness || base.capThickness,
        useThicknessRatio: wf?.useThicknessRatio ?? base.useThicknessRatio,
        thicknessRatio: wf?.thicknessRatio ?? base.thicknessRatio,
        insetOffset: wf?.insetOffset ?? base.insetOffset,
        cornerTreatmentCap: (wf?.cornerTreatmentCap as WeldmentDraft["cornerTreatmentCap"]) || base.cornerTreatmentCap,
        cornerSize: wf?.cornerSize ?? base.cornerSize,
        gussetFaces: wf?.gussetFaces ?? base.gussetFaces,
        gussetProfile: (wf?.gussetProfile as WeldmentDraft["gussetProfile"]) || base.gussetProfile,
        d1: wf?.d1 || base.d1,
        d2: wf?.d2 || base.d2,
        d3: wf?.d3 || base.d3,
        d4: wf?.d4 || base.d4,
        gussetThickness: wf?.gussetThickness || params.thickness || base.gussetThickness,
        thicknessSide: (wf?.thicknessSide as WeldmentDraft["thicknessSide"]) || base.thicknessSide,
        location: (wf?.location as WeldmentDraft["location"]) || base.location,
        locationOffset: wf?.locationOffset ?? base.locationOffset,
      };
      draft = null;
      smDraft = null;
      evalPanel = null;
      managerTab = "props";
      render();
      return;
    }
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
      op: (params.op === "cut" ? "cut" : params.op === "surface" ? "surface" : "boss") as "boss" | "cut" | "surface",
      axis: (params.axis === "x" || params.axis === "y" || params.axis === "z" ? params.axis : "z") as "x" | "y" | "z",
      mirrorPlane: (params.mirrorPlane === "Top" || params.mirrorPlane === "Right" ? params.mirrorPlane : "Front") as
        | "Front"
        | "Top"
        | "Right",
      dir2Count: params.count2 ?? 1,
      dir2Spacing: params.spacing2 ?? { x: 0, y: 30, z: 0 },
      tangentPropagation: params.tangentProp ?? true,
      trimToolKind: (params.trimToolKind === "sketch" || params.trimToolKind === "surface" ? params.trimToolKind : "plane") as "plane" | "sketch" | "surface",
      trimMode: (params.trimMode === "mutual" ? "mutual" : "standard") as "standard" | "mutual",
      thickenSide: (params.thickenSide === "both" || params.thickenSide === "side2" ? params.thickenSide : "side1") as "side1" | "both" | "side2",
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
  cancelPendingPreview();
  draft = null;
  smDraft = null; // Sheet Metal
  wmDraft = null; // W3-A: Weldments
  editFeatureId = "";
  confirmAtCursor = null;
  vp.clearGhostPreview();
  syncSelectionFilterToDraft(null);
  managerTab = snap?.sketch ? "props" : "tree";
  render();
}

async function commitFeature() {
  if (dimXpertMode) {
    renderProps();
    return;
  }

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
      apply(await Solid.addRefAxis({ name: "", kind: "edge", edgeId: er.topoId, origin: er.a, dir: d, a: er.a, b: er.b }));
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

function closeRefGeomPanels() {
  evalPanel = null;
  confirmAtCursor = null;
  vp.setRefPointPreview(null);
  vp.setRefCSYSPreview(null);
  managerTab = "tree";
  render();
}

function refPointDraftToInput(d: RefPointDraftState): RefPointInput {
  return {
    name: d.name,
    kind: d.kind,
    pos: d.pos,
    faceId: d.faceId || undefined,
    edgeId: d.edgeId || undefined,
    secondEdge: d.secondEdge || undefined,
    axisId: d.axisId || undefined,
    secondAxis: d.secondAxis || undefined,
    planeRef: d.planeRef || undefined,
    pointRef: d.pointRef || undefined,
    vertexHint: d.vertexHint,
    vertexFace: d.vertexFace || undefined,
    vertexEdge: d.vertexEdge || undefined,
    vertexEnd: d.vertexEnd,
    ratio: d.ratio,
    distance: d.distance,
    useDist: d.useDist,
    flip: d.flip,
  };
}

function refCSYSDraftToInput(d: RefCSYSDraftState): RefCSYSInput {
  return {
    name: d.name,
    originKind: d.originKind,
    originPoint: d.originPoint,
    originRefId: d.originRefId || undefined,
    originFaceId: d.originFaceId || undefined,
    originEdgeId: d.originEdgeId || undefined,
    originEnd: d.originEnd,
    xAxisKind: d.xAxisKind || undefined,
    xAxisRefId: d.xAxisRefId || undefined,
    xAxisVec: d.xAxisVec,
    flipX: d.flipX,
    yAxisKind: d.yAxisKind || undefined,
    yAxisRefId: d.yAxisRefId || undefined,
    yAxisVec: d.yAxisVec,
    flipY: d.flipY,
    zAxisKind: d.zAxisKind || undefined,
    zAxisRefId: d.zAxisRefId || undefined,
    zAxisVec: d.zAxisVec,
    flipZ: d.flipZ,
  };
}

async function previewRefPointDraft() {
  if (evalPanel !== "refPoint") return;
  try {
    const prev = await Solid.previewRefPoint(refPointDraftToInput(refPointDraft));
    if (evalPanel !== "refPoint") return;
    refPointDraft = { ...refPointDraft, preview: prev };
    vp.setRefPointPreview(prev.valid ? prev.pos : null);
    renderProps();
  } catch (err) {
    vp.setRefPointPreview(null);
    refPointDraft = { ...refPointDraft, preview: { pos: { x: 0, y: 0, z: 0 }, valid: false, error: String(err) } };
    renderProps();
  }
}

async function previewRefCSYSDraft() {
  if (evalPanel !== "refCsys") return;
  try {
    const prev = await Solid.previewRefCSYS(refCSYSDraftToInput(refCsysDraft));
    if (evalPanel !== "refCsys") return;
    refCsysDraft = { ...refCsysDraft, preview: prev };
    vp.setRefCSYSPreview(prev.valid ? { origin: prev.origin, xAxis: prev.xAxis, yAxis: prev.yAxis, zAxis: prev.zAxis } : null);
    renderProps();
  } catch (err) {
    vp.setRefCSYSPreview(null);
    refCsysDraft = {
      ...refCsysDraft,
      preview: {
        origin: { x: 0, y: 0, z: 0 },
        xAxis: { x: 1, y: 0, z: 0 },
        yAxis: { x: 0, y: 1, z: 0 },
        zAxis: { x: 0, y: 0, z: 1 },
        valid: false,
        error: String(err),
      },
    };
    renderProps();
  }
}

function clearRefPointSlot(slot: RefPointSlot) {
  if (slot === "primary") {
    refPointDraft = {
      ...refPointDraft,
      activeSlot: "primary",
      primaryLabel: "",
      edgeId: "",
      axisId: "",
      pointRef: "",
      vertexHint: undefined,
      vertexFace: "",
      vertexEdge: "",
      vertexEnd: 0,
      ...(refPointDraft.kind === "face_center" || refPointDraft.kind === "arc_center" ? { faceId: "" } : {}),
    };
  } else {
    refPointDraft = {
      ...refPointDraft,
      activeSlot: "secondary",
      secondaryLabel: "",
      secondEdge: "",
      secondAxis: "",
      planeRef: "",
      faceId: "",
    };
  }
  renderProps();
  void previewRefPointDraft();
}

function clearRefCSYSSlot(slot: RefCSYSSlot) {
  if (slot === "origin") {
    refCsysDraft = {
      ...refCsysDraft,
      activeSlot: "origin",
      originKind: "coords",
      originRefId: "",
      originFaceId: "",
      originEdgeId: "",
      originEnd: 0,
      originLabel: "",
    };
  } else if (slot === "xAxis") {
    refCsysDraft = { ...refCsysDraft, activeSlot: "xAxis", xAxisKind: "", xAxisRefId: "", xLabel: "" };
  } else if (slot === "yAxis") {
    refCsysDraft = { ...refCsysDraft, activeSlot: "yAxis", yAxisKind: "", yAxisRefId: "", yLabel: "" };
  } else {
    refCsysDraft = { ...refCsysDraft, activeSlot: "zAxis", zAxisKind: "", zAxisRefId: "", zLabel: "" };
  }
  renderProps();
  void previewRefCSYSDraft();
}

function applySelectionToRefPointDraft(it: SelectionItem) {
  const k = refPointDraft.kind;
  const topo = it.topoId || it.edgeRef?.topoId || it.faceRef?.topoId || "";
  if (k === "arc_center") {
    if (it.kind === "edge" && topo) {
      refPointDraft = { ...refPointDraft, edgeId: topo, faceId: "", primaryLabel: `边线 (${topo})` };
    } else if (it.kind === "face" && topo) {
      refPointDraft = { ...refPointDraft, faceId: topo, edgeId: "", primaryLabel: `面 (${topo})` };
    } else return;
  } else if (k === "face_center") {
    if (it.kind === "face" && topo) {
      refPointDraft = { ...refPointDraft, faceId: topo, primaryLabel: `面 (${topo})` };
    } else return;
  } else if (k === "vertex") {
    if ((it.kind === "vertex" || it.kind === "refPoint" || it.kind === "origin") && it.point) {
      const p = it.point;
      refPointDraft = {
        ...refPointDraft,
        vertexHint: p,
        vertexEdge: "",
        vertexFace: "",
        primaryLabel: it.label || `顶点 (${p.x.toFixed(1)}, ${p.y.toFixed(1)}, ${p.z.toFixed(1)})`,
      };
    } else return;
  } else if (k === "along_curve") {
    if (it.kind === "edge" && topo) {
      refPointDraft = { ...refPointDraft, edgeId: topo, primaryLabel: `边线 (${topo})` };
    } else return;
  } else if (k === "intersection") {
    if (refPointDraft.activeSlot === "primary") {
      if (it.kind === "edge" && topo) {
        refPointDraft = { ...refPointDraft, edgeId: topo, axisId: "", primaryLabel: `边线 (${topo})`, activeSlot: "secondary" };
      } else if (it.kind === "axis") {
        refPointDraft = { ...refPointDraft, axisId: it.id, edgeId: "", primaryLabel: it.label || it.id, activeSlot: "secondary" };
      } else return;
    } else {
      if (it.kind === "edge" && topo) {
        refPointDraft = { ...refPointDraft, secondEdge: topo, secondAxis: "", planeRef: "", faceId: "", secondaryLabel: `边线 (${topo})` };
      } else if (it.kind === "axis") {
        refPointDraft = { ...refPointDraft, secondAxis: it.id, secondEdge: "", planeRef: "", faceId: "", secondaryLabel: it.label || it.id };
      } else if (it.kind === "plane" && it.planeKey) {
        refPointDraft = { ...refPointDraft, planeRef: it.planeKey, faceId: "", secondEdge: "", secondAxis: "", secondaryLabel: planeLabelForKey(it.planeKey) };
      } else if (it.kind === "face" && topo) {
        refPointDraft = { ...refPointDraft, faceId: topo, planeRef: "", secondEdge: "", secondAxis: "", secondaryLabel: `面 (${topo})` };
      } else return;
    }
  } else if (k === "projection") {
    if (refPointDraft.activeSlot === "primary") {
      if (it.kind === "refPoint") {
        refPointDraft = { ...refPointDraft, pointRef: it.id, vertexHint: undefined, primaryLabel: it.label || it.id, activeSlot: "secondary" };
      } else if ((it.kind === "vertex" || it.kind === "origin") && it.point) {
        const p = it.point;
        refPointDraft = {
          ...refPointDraft,
          pointRef: "",
          vertexHint: p,
          primaryLabel: `顶点 (${p.x.toFixed(1)}, ${p.y.toFixed(1)}, ${p.z.toFixed(1)})`,
          activeSlot: "secondary",
        };
      } else return;
    } else {
      if (it.kind === "plane" && it.planeKey) {
        refPointDraft = { ...refPointDraft, planeRef: it.planeKey, faceId: "", secondaryLabel: planeLabelForKey(it.planeKey) };
      } else if (it.kind === "face" && topo) {
        refPointDraft = { ...refPointDraft, faceId: topo, planeRef: "", secondaryLabel: `面 (${topo})` };
      } else return;
    }
  } else {
    return;
  }
  renderProps();
  void previewRefPointDraft();
}

function applySelectionToRefCSYSDraft(it: SelectionItem) {
  const slot = refCsysDraft.activeSlot;
  const topo = it.topoId || it.edgeRef?.topoId || it.faceRef?.topoId || "";
  if (slot === "origin") {
    if (it.kind === "refPoint") {
      refCsysDraft = {
        ...refCsysDraft,
        originKind: "refPoint",
        originRefId: it.id,
        originFaceId: "",
        originEdgeId: "",
        originLabel: it.label || it.id,
        activeSlot: "xAxis",
      };
    } else if ((it.kind === "vertex" || it.kind === "origin") && it.point) {
      const p = it.point;
      refCsysDraft = {
        ...refCsysDraft,
        originKind: "vertex",
        originPoint: p,
        originRefId: "",
        originFaceId: "",
        originEdgeId: "",
        originLabel: `顶点 (${p.x.toFixed(1)}, ${p.y.toFixed(1)}, ${p.z.toFixed(1)})`,
        activeSlot: "xAxis",
      };
    } else if (it.kind === "face" && topo) {
      refCsysDraft = {
        ...refCsysDraft,
        originKind: "face_center",
        originFaceId: topo,
        originRefId: "",
        originEdgeId: "",
        originLabel: `面中心 (${topo})`,
        activeSlot: "xAxis",
      };
    } else if (it.kind === "edge" && topo) {
      refCsysDraft = {
        ...refCsysDraft,
        originKind: "arc_center",
        originEdgeId: topo,
        originFaceId: "",
        originRefId: "",
        originLabel: `边圆心 (${topo})`,
        activeSlot: "xAxis",
      };
    } else return;
  } else {
    let axKind = "";
    let axRef = "";
    let label = "";
    if (it.kind === "edge" && topo) {
      axKind = "edge";
      axRef = topo;
      label = `边线 (${topo})`;
    } else if (it.kind === "axis") {
      axKind = "refAxis";
      axRef = it.id;
      label = it.label || it.id;
    } else if (it.kind === "face" && topo) {
      axKind = "face_normal";
      axRef = topo;
      label = `面法向 (${topo})`;
    } else if (it.kind === "plane" && it.planeKey) {
      axKind = "plane_normal";
      axRef = it.planeKey;
      label = `${planeLabelForKey(it.planeKey)} 法向`;
    } else return;

    if (slot === "xAxis") {
      refCsysDraft = { ...refCsysDraft, xAxisKind: axKind, xAxisRefId: axRef, xLabel: label, activeSlot: "yAxis" };
    } else if (slot === "yAxis") {
      refCsysDraft = { ...refCsysDraft, yAxisKind: axKind, yAxisRefId: axRef, yLabel: label };
    } else {
      refCsysDraft = { ...refCsysDraft, zAxisKind: axKind, zAxisRefId: axRef, zLabel: label };
    }
  }
  renderProps();
  void previewRefCSYSDraft();
}

function openEditRefPoint(id: string) {
  const pt = (snap?.refPoints ?? []).find((p) => p.id === id);
  if (!pt) return;
  const kind = ((pt.kind || "coords") as RefPointKind);
  const primLabel = pt.edgeId ? `边线 (${pt.edgeId})`
    : pt.axisId ? pt.axisId
      : pt.pointRef ? ((snap?.refPoints ?? []).find((x) => x.id === pt.pointRef)?.name ?? pt.pointRef)
        : pt.vertexEdge ? `顶点 (${pt.vertexEdge})`
          : pt.vertexHint ? `顶点 (${pt.vertexHint.x.toFixed(1)}, ${pt.vertexHint.y.toFixed(1)}, ${pt.vertexHint.z.toFixed(1)})`
            : (kind === "face_center" || kind === "arc_center") && pt.faceId ? `面 (${pt.faceId})` : "";
  const secLabel = pt.secondEdge ? `边线 (${pt.secondEdge})`
    : pt.secondAxis ? pt.secondAxis
      : pt.planeRef ? planeLabelForKey(pt.planeRef)
        : (kind === "intersection" || kind === "projection") && pt.faceId ? `面 (${pt.faceId})` : "";
  refPointDraft = {
    ...defaultRefPointDraft(),
    editId: pt.id,
    name: pt.name,
    kind,
    pos: { ...pt.pos },
    faceId: pt.faceId ?? "",
    edgeId: pt.edgeId ?? "",
    secondEdge: pt.secondEdge ?? "",
    axisId: pt.axisId ?? "",
    secondAxis: pt.secondAxis ?? "",
    planeRef: pt.planeRef ?? "",
    pointRef: pt.pointRef ?? "",
    vertexHint: pt.vertexHint ? { ...pt.vertexHint } : undefined,
    vertexFace: pt.vertexFace ?? "",
    vertexEdge: pt.vertexEdge ?? "",
    vertexEnd: pt.vertexEnd ?? 0,
    ratio: pt.ratio ?? 0.5,
    distance: pt.distance ?? 10,
    useDist: !!pt.useDist,
    flip: !!pt.flip,
    primaryLabel: primLabel,
    secondaryLabel: secLabel,
  };
  draft = null;
  evalPanel = "refPoint";
  managerTab = "props";
  render();
  void previewRefPointDraft();
}

function openEditRefCSYS(id: string) {
  const cs = (snap?.refCsys ?? []).find((c) => c.id === id);
  if (!cs) return;
  const axisLabel = (kind?: string, refId?: string) => {
    if (!kind || !refId) return "";
    if (kind === "edge") return `边线 (${refId})`;
    if (kind === "face_normal") return `面法向 (${refId})`;
    if (kind === "plane_normal") return `${planeLabelForKey(refId)} 法向`;
    return refId;
  };
  const origKind = (cs.originKind || "coords") as RefCSYSDraftState["originKind"];
  const origLabel = origKind === "refPoint"
    ? ((snap?.refPoints ?? []).find((p) => p.id === cs.originRefId)?.name ?? cs.originRefId ?? "")
    : origKind === "face_center" && cs.originFaceId ? `面中心 (${cs.originFaceId})`
      : origKind === "arc_center" && (cs.originEdgeId || cs.originFaceId) ? `圆心 (${cs.originEdgeId || cs.originFaceId})`
        : origKind === "vertex" ? `顶点 (${cs.origin.x.toFixed(1)}, ${cs.origin.y.toFixed(1)}, ${cs.origin.z.toFixed(1)})` : "";
  refCsysDraft = {
    ...defaultRefCSYSDraft(),
    editId: cs.id,
    name: cs.name,
    originKind: origKind,
    originPoint: cs.originPoint ? { ...cs.originPoint } : { ...cs.origin },
    originRefId: cs.originRefId ?? "",
    originFaceId: cs.originFaceId ?? "",
    originEdgeId: cs.originEdgeId ?? "",
    originEnd: cs.originEnd ?? 0,
    originLabel: origLabel,
    xAxisKind: cs.xAxisKind ?? "",
    xAxisRefId: cs.xAxisRefId ?? "",
    xAxisVec: cs.xAxisVec ?? { x: 1, y: 0, z: 0 },
    flipX: !!cs.flipX,
    xLabel: axisLabel(cs.xAxisKind, cs.xAxisRefId),
    yAxisKind: cs.yAxisKind ?? "",
    yAxisRefId: cs.yAxisRefId ?? "",
    yAxisVec: cs.yAxisVec ?? { x: 0, y: 1, z: 0 },
    flipY: !!cs.flipY,
    yLabel: axisLabel(cs.yAxisKind, cs.yAxisRefId),
    zAxisKind: cs.zAxisKind ?? "",
    zAxisRefId: cs.zAxisRefId ?? "",
    zAxisVec: cs.zAxisVec ?? { x: 0, y: 0, z: 1 },
    flipZ: !!cs.flipZ,
    zLabel: axisLabel(cs.zAxisKind, cs.zAxisRefId),
  };
  draft = null;
  evalPanel = "refCsys";
  managerTab = "props";
  render();
  void previewRefCSYSDraft();
}

async function commitRefPoint() {
  try {
    const input = refPointDraftToInput(refPointDraft);
    const next = refPointDraft.editId
      ? await Solid.updateRefPoint(refPointDraft.editId, input)
      : await Solid.addRefPoint(input);
    closeRefGeomPanels();
    apply(next);
  } catch (err) {
    const pmHost = document.querySelector<HTMLElement>("#panel-props");
    if (pmHost) showError(pmHost, err instanceof Error ? err.message : String(err));
    showToast(err, true);
  }
}

async function commitRefCSYS() {
  try {
    const input = refCSYSDraftToInput(refCsysDraft);
    const next = refCsysDraft.editId
      ? await Solid.updateRefCSYS(refCsysDraft.editId, input)
      : await Solid.addRefCSYS(input);
    closeRefGeomPanels();
    apply(next);
  } catch (err) {
    const pmHost = document.querySelector<HTMLElement>("#panel-props");
    if (pmHost) showError(pmHost, err instanceof Error ? err.message : String(err));
    showToast(err, true);
  }
}

async function refreshMassProperties() {
  try {
    const mass = await Solid.massPropertiesInCSYS(7850, massCsysId);
    if (mass.error) {
      showToast(mass.error, true);
      return;
    }
    massResult = {
      volume: mass.volume,
      area: mass.area,
      density: mass.density / 1_000_000,
      mass: mass.mass * 1000,
      centerOfMass: mass.centerOfMass,
      csysId: mass.csysId,
      csysName: mass.csysName,
      inertiaCom: mass.inertiaCom,
      inertiaOrigin: mass.inertiaOrigin,
    };
    renderProps();
  } catch (err) {
    showToast(err, true);
  }
}

// ---- Measure & Mass Evaluation --------------------------------------------

function selectionItemToMeasureRef(it: SelectionItem): MeasureRef | null {
  if (it.kind === "edge" && it.edgeRef) return { kind: "edge", id: it.id, edge: edgeRefWithTopo(it.edgeRef, it.topoId) };
  if (it.kind === "face" && it.faceRef) return { kind: "face", id: it.id, face: { ...it.faceRef, topoId: it.topoId } };
  if ((it.kind === "vertex" || it.kind === "refPoint" || it.kind === "origin") && it.point) return { kind: "point", id: it.id, point: it.point };
  if (it.kind === "plane" && it.normal && it.point) {
    return { kind: "plane", id: it.planeKey ?? it.id, point: it.point, normal: it.normal };
  }
  return null;
}

function measureItemLabel(it: SelectionItem): string {
  if (it.kind === "edge") return "边线";
  if (it.kind === "face") return "面";
  if (it.kind === "vertex") return "顶点";
  if (it.kind === "refPoint") return it.label ?? "参考点";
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

function planeSupport(id: string): SketchSupportInput {
  return {
    kind: ["Front", "Top", "Right"].includes(id) ? "standard" : "refPlane",
    id, origin: { x: 0, y: 0, z: 0 }, normal: { x: 0, y: 0, z: 0 },
  };
}

async function selectSketchPlane(input: SketchSupportInput) {
  const relink = evalPanel === "relinkPlane";
  try {
    const result = relink
      ? await Solid.reattachSketchSupport(relinkSketchID, input)
      : await Solid.beginSketchOnPlane(input);
    evalPanel = null;
    activeTool = "select";
    draft = null;
    editFeatureId = "";
    confirmAtCursor = null;
    if (relink) managerTab = "tree";
    apply(result);
  } catch (error) {
    showToast(error, true);
  }
}

async function startSketchFromPick(hit: ViewportPick) {
  if (hit.kind === "plane" && hit.planeKey) return selectSketchPlane(planeSupport(hit.planeKey));
  return selectSketchPlane({
    kind: "face", id: hit.bodyId, topoId: hit.topoId, origin: hit.point, normal: hit.normal,
  });
}

async function showRecoveryDialog() {
  if (document.querySelector(".recovery-dialog")) return;
  const entries = await Solid.listRecovery();
  if (!entries.length) {
    showToast("没有可恢复的文档");
    return;
  }
  const dialog = document.createElement("dialog");
  dialog.className = "nd-dialog recovery-dialog";
  dialog.setAttribute("aria-label", "恢复文档");
  dialog.innerHTML = `
    <div class="nd-header"><strong class="nd-title">恢复文档</strong>
      <button class="nd-close" aria-label="关闭">×</button></div>
    <p>选择一个版本作为未保存的副本打开。原文件保持不变。</p>
    <div class="recovery-list"></div>`;
  dialog.querySelector("button")!.onclick = () => dialog.close();
  const list = dialog.querySelector(".recovery-list")!;
  for (const entry of entries) {
    const button = document.createElement("button");
    const time = new Date(entry.savedAt).toLocaleString("zh-CN", { hour12: false });
    button.innerHTML = `<strong>${escapeHTML(entry.title)}</strong><span>${docKindLabel(entry.kind)} · ${entry.backup ? "保存前备份" : "自动恢复"} · ${time}</span>`;
    button.onclick = async () => {
      button.disabled = true;
      try {
        const next = await Solid.recoverDocument(entry.id);
        dialog.close();
        apply(next);
        vp.fit();
      } catch (err) {
        dialog.close();
        showToast(err, true);
      }
    };
    list.appendChild(button);
  }
  dialog.onclose = () => dialog.remove();
  document.body.appendChild(dialog);
  dialog.showModal();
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
      if (sub === "fit") {
        if (snap?.docType === "drawing") drawingCanvas?.zoomToFit();
        else vp.fit();
        return;
      }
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
          vp.setAssemblySection(null);
          renderHeadsUp();
        } else {
          const offset = sectionCfg.enabled ? sectionCfg.offset : computeDefaultSectionOffset(sectionCfg.normal);
          sectionCfg = { ...sectionCfg, enabled: true, offset };
          if (snap?.docType === "assembly") {
            void applyAssemblySectionSlice();
          } else {
            vp.setSectionView(sectionCfg);
          }
          evalPanel = "section";
          asmPanel = null;
          managerTab = "props";
          render();
        }
        return;
      }
      vp.setStandardViewEx(sub as StandardView | "normalTo", true);
      return;
    }

    if (id.startsWith("asm:")) {
      await handleAssemblyCommand(id);
      return;
    }
    if (id.startsWith("drw:")) {
      await handleDrawingCommand(id);
      return;
    }
    if (id.startsWith("dimxpert:")) {
      await handleDimXpertCommand(id);
      return;
    }

    switch (id) {
      case "new":
      case "newDialog":
        openNewDocModal();
        break;

      case "doc:makeAssembly": {
        const src = snap?.docType === "part" && snap.docId ? [snap.docId] : [];
        apply(await Solid.createAssemblyFromOpenParts(src));
        break;
      }

      case "doc:makeDrawing": {
        const src = (snap?.docType === "part" || snap?.docType === "assembly") ? (snap.docId || "") : "";
        apply(await Solid.createDrawingFromDoc(src, "A3", true));
        break;
      }

      case "recover":
        await showRecoveryDialog();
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
        if (snap?.docType === "assembly") await Solid.exportFile("stl");
        else await Solid.exportSTL();
        apply(await Solid.stateFor(lastBodyRev));
        break;

      case "export:step-exact":
      case "export:iges":
        if (snap?.docType !== "part") throw new Error("精确导出当前仅支持零件");
        if (await Solid.exportFile(id.slice("export:".length))) {
          apply(await Solid.stateFor(lastBodyRev));
          showToast(snap.message, false);
        }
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
        apply(await Solid.rebuildChanged());
        break;
      case "forceRebuild":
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

      case "sketch:new3d": { // W2-C: Start a new 3D Sketch
        if (snap?.sketch3d) {
          showToast(`当前已在编辑 ${snap.sketch3d.name}`, false);
          return;
        }
        if (snap?.sketch) {
          await flushAndEndDrag(true);
          apply(await Solid.finishSketch());
        }
        evalPanel = null;
        draft = null;
        editFeatureId = "";
        sketch3d.setTool("3d_line");
        apply(await Solid.beginSketch3D());
        break;
      }

      case "sketch:finish":
        if (snap?.sketch3d) { // W2-C
          confirmAtCursor = null;
          apply(await Solid.finishSketch3D());
          break;
        }
        await flushAndEndDrag(true);
        confirmAtCursor = null;
        activeSketchAdvPM = null;
        activeTool = "select";
        sketch.setTool("select");
        apply(await Solid.finishSketch());
        break;

      case "sketch:cancel":
        if (snap?.sketch3d) { // W2-C
          confirmAtCursor = null;
          apply(await Solid.cancelSketch3D());
          break;
        }
        await flushAndEndDrag(false);
        confirmAtCursor = null;
        activeSketchAdvPM = null;
        activeTool = "select";
        sketch.setTool("select");
        apply(await Solid.cancelSketch());
        break;

      // W2-C: 2D Sketch Power Tools & PropertyManagers
      case "sketch:text":
      case "sketch:transform":
      case "sketch:block":
      case "sketch:fullyDefine":
      case "sketch:linearPattern":
      case "sketch:circularPattern": {
        if (!snap?.sketch) {
          showToast("请先开始或编辑 2D 草图", true);
          return;
        }
        const pmMap: Record<string, SketchAdvPMKind> = {
          "sketch:text": "text",
          "sketch:transform": "transform",
          "sketch:block": "block",
          "sketch:fullyDefine": "fullyDefine",
          "sketch:linearPattern": "linearPattern",
          "sketch:circularPattern": "circularPattern",
        };
        activeSketchAdvPM = pmMap[id] ?? null;
        managerTab = "props";
        renderProps();
        break;
      }

      case "sketch:dynamicMirror": {
        if (!snap?.sketch) {
          showToast("请先开始或编辑 2D 草图", true);
          return;
        }
        if (snap.sketch.dynamicMirrorAxisId) {
          apply(await Solid.setDynamicMirror(""));
          break;
        }
        const skEnts = entitiesOf(snap.sketch);
        const selAxis = sketch.selection.find((eid) => {
          const ent = skEnts.find((x) => x.id === eid);
          return ent && (ent.kind === "centerline" || ent.kind === "line");
        }) ?? skEnts.find((x) => x.kind === "centerline")?.id;
        if (!selAxis) {
          showToast("请先绘制并选择一条中心线作为动态镜像轴", true);
          return;
        }
        apply(await Solid.setDynamicMirror(selAxis));
        break;
      }

      case "sketch:checkProfile":
        await checkProfile(snap?.sketch?.id ?? (selectedTreePrimary.startsWith("sketch:") ? selectedTreePrimary.slice(7) : undefined));
        break;
      case "sketch:relations":
        evalPanel = null;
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
        projectionPick = "";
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
        renderProps();
        showToast("在视图中单击实体边线或面将其投影到当前草图", false);
        break;
      }

      case "feature:extrude":
      case "feature:extrudeCut":
      case "feature:revolve":
      case "feature:revolveCut":
      case "feature:sweep":
      case "feature:sweep_cut": // W2-B
      case "feature:loft":
      case "feature:loft_cut": // W2-B
      case "feature:boundary": // W2-B
      case "feature:boundary_cut": // W2-B
      case "feature:hole":
      case "feature:pattern":
      case "feature:curvePattern": // W2-B
      case "feature:sketchPattern": // W2-B
      case "feature:splitLine": // W2-B
      case "feature:wrap": // W2-B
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
      case "feature:combine":
      case "feature:thread": // W2-B
      case "feature:dome": // W2-B
      case "feature:splitBody": // W2-B
      case "feature:moveCopyBody": // W2-B
      case "feature:deleteKeepBody": { // W2-B
        openBodyFeaturePM(id.slice("feature:".length));
        break;
      }

      case "surface:extrude":
      case "surface:revolve":
      case "surface:sweep":
      case "surface:loft":
      case "surface:planar":
      case "surface:offset":
      case "surface:trim":
      case "surface:knit":
      case "surface:thicken":
      case "surface:cut": {
        await openSurfaceFeaturePM(id.slice("surface:".length));
        break;
      }

      // Sheet Metal commands
      case "sheet:baseFlange":
      case "sheet:edgeFlange":
      case "sheet:miterFlange":
      case "sheet:hem":
      case "sheet:jog":
      case "sheet:sketchedBend":
      case "sheet:closedCorner":
      case "sheet:vent":
      case "sheet:unfold":
      case "sheet:fold":
      case "sheet:params": {
        openSheetMetalPM(id.slice("sheet:".length) as SheetMetalCommandKind);
        break;
      }

      case "sheet:flatten": {
        const next = await Solid.toggleFlatten();
        apply(next);
        if (next.sheetMetal?.flattened) {
          smDraft = defaultSheetMetalDraft("flatPattern", next, [], []);
          managerTab = "props";
          renderProps();
        } else if (smDraft?.kind === "flatPattern") {
          smDraft = null;
          managerTab = "tree";
          renderProps();
        }
        break;
      }

      case "sheet:exportFlatDxf": {
        const path = await Solid.exportFlatPatternDXF();
        if (path) showToast("已导出展平 DXF：" + path, false);
        break;
      }

      // W3-A: Weldments commands
      case "weld:structuralMember":
      case "weld:weldmentTrim":
      case "weld:endCap":
      case "weld:gusset":
      case "weld:cutList": {
        void openWeldmentPM(id.slice("weld:".length) as WeldmentCommandKind);
        break;
      }

      // W2-B: 3D Curves creation PropertyManagers
      case "curve:helix":
      case "curve:projected":
      case "curve:composite": {
        if (!snap) return;
        const cKind = id.slice("curve:".length) as "helix" | "projected" | "composite";
        curve3DDraft = defaultCurve3DDraft(cKind, snap);
        evalPanel = "curve3d";
        draft = null;
        managerTab = "props";
        render();
        break;
      }

      // W2-B: Material Library, Draft Analysis, Zebra Stripes & Curvature Shading
      case "evaluate:material": {
        if (!materialsCache) {
          try {
            materialsCache = await Solid.listMaterials();
          } catch (err) {
            showToast(err, true);
            return;
          }
        }
        selectedMaterialId = snap?.material?.id ?? materialsCache[0]?.id ?? "";
        materialTargetBodyId = "";
        evalPanel = "material";
        draft = null;
        managerTab = "props";
        render();
        break;
      }

      case "evaluate:draftAnalysis": {
        if (!snap || snap.bodies.length === 0) {
          showToast("还没有实体可进行拔模分析", true);
          return;
        }
        try {
          draftAnalysisResult = await Solid.analyzeDraft(draftPullDir, draftReqAngle);
          vp.setDraftAnalysis(draftAnalysisResult);
          evalPanel = "draftAnalysis";
          draft = null;
          managerTab = "props";
          render();
        } catch (err) {
          showToast(err, true);
        }
        break;
      }

      case "evaluate:zebra": {
        evalShadingMode = evalShadingMode === "zebra" ? "none" : "zebra";
        vp.setEvalShadingMode(evalShadingMode);
        showToast(evalShadingMode === "zebra" ? "已开启斑马条纹表面评估" : "已关闭斑马条纹", false);
        renderTopCommandBar();
        break;
      }

      case "evaluate:curvature": {
        evalShadingMode = evalShadingMode === "curvature" ? "none" : "curvature";
        vp.setEvalShadingMode(evalShadingMode);
        showToast(evalShadingMode === "curvature" ? "已开启曲率着色评估" : "已关闭曲率着色", false);
        renderTopCommandBar();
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

      case "ref:point":
        evalPanel = "refPoint";
        draft = null;
        refPointDraft = defaultRefPointDraft();
        if (vpSelection.length > 0) {
          const first = vpSelection[0]!;
          if (first.kind === "face") refPointDraft.kind = "face_center";
          else if (first.kind === "vertex") refPointDraft.kind = "vertex";
          else if (first.kind === "edge") refPointDraft.kind = "along_curve";
          applySelectionToRefPointDraft(first);
        }
        managerTab = "props";
        render();
        void previewRefPointDraft();
        break;

      case "ref:csys":
        evalPanel = "refCsys";
        draft = null;
        refCsysDraft = defaultRefCSYSDraft();
        if (vpSelection.length > 0) {
          applySelectionToRefCSYSDraft(vpSelection[0]!);
        }
        managerTab = "props";
        render();
        void previewRefCSYSDraft();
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
        if (snap?.docType === "assembly") {
          asmMassResult = await Solid.assemblyMassProperties();
          asmPanel = "asmMass";
          evalPanel = null;
          draft = null;
          managerTab = "props";
          render();
          return;
        }
        if (!snap || snap.bodies.length === 0) {
          showToast("还没有实体可计算质量属性", true);
          return;
        }
        // W2-B + RefCSYS: 0 density automatically uses assigned part/body material density.
        const mass = await Solid.massPropertiesInCSYS(0, massCsysId);
        if (mass.error) {
          massCsysId = "";
        }
        const resolvedMass = mass.error ? await Solid.massProperties(0) : mass;
        massResult = {
          volume: resolvedMass.volume,
          area: resolvedMass.area,
          density: resolvedMass.density / 1_000_000,
          mass: resolvedMass.mass * 1000,
          centerOfMass: resolvedMass.centerOfMass,
          csysId: resolvedMass.csysId,
          csysName: resolvedMass.csysName,
          inertiaCom: resolvedMass.inertiaCom,
          inertiaOrigin: resolvedMass.inertiaOrigin,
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
        if (snap?.docType === "assembly") {
          void applyAssemblySectionSlice();
        } else {
          vp.setSectionView(sectionCfg);
        }
        evalPanel = "section";
        asmPanel = null;
        draft = null;
        managerTab = "props";
        render();
        break;
      }

      case "evaluate:exact": {
        const doc = snap?.docId;
        const rev = snap?.bodyRev;
        const report = await Solid.inspectExact();
        if (!snap || snap.docId !== doc || snap.bodyRev !== rev) break;
        exactResult = report;
        evalPanel = "exact";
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
  if (snap?.sketch3d) { // W2-C: auto-finish 3D sketch before starting Sweep/Loft
    apply(await Solid.finishSketch3D());
  }
  if (!snap || snap.sketches.length === 0) {
    showToast("还没有草图，无法创建特征", true);
    return;
  }
  const totalPathSketches = snap.sketches.length + (snap.sketches3d?.length ?? 0); // W2-C
  if ((kind === "sweep" && totalPathSketches < 2) || (kind === "loft" && snap.sketches.length < 2)) {
    showToast(kind === "sweep" ? "扫描需要轮廓草图和一个 2D/3D 路径草图" : "放样至少需要两个轮廓草图", true);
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
  if (kind === "draft" || kind === "dome" || kind === "wrap" || kind === "splitLine" || kind === "thread") { // W2-B
    const faces = vpSelection.filter((i) => i.kind === "face" && i.faceRef).map((i) => ({ ...i.faceRef!, topoId: i.topoId }));
    draft.faces = faces;
    draft.targetFaces = faces;
    if (kind === "draft") draft.draft = 3;
    if (kind === "dome") draft.depth = 5;
    if (kind === "thread") { draft.depth = 15; draft.threadPitch = 1.5; draft.threadOp = "cut"; }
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

async function openSurfaceFeaturePM(rawKind: string) {
  if (!snap) return;
  const kindMap: Record<string, string> = {
    extrude: "surfaceExtrude",
    revolve: "surfaceRevolve",
    sweep: "surfaceSweep",
    loft: "surfaceLoft",
    planar: "surfacePlanar",
    offset: "surfaceOffset",
    trim: "surfaceTrim",
    knit: "surfaceKnit",
    thicken: "surfaceThicken",
    cut: "surfaceCut",
  };
  const kind = kindMap[rawKind] ?? rawKind;
  if (snap.sketch && ["surfaceExtrude", "surfaceRevolve", "surfaceSweep", "surfaceLoft", "surfacePlanar"].includes(kind)) {
    const finished = await Solid.finishSketch();
    apply(finished);
  }
  const surfBodies = snap.surfaceBodies ?? [];
  if (["surfaceExtrude", "surfaceRevolve", "surfaceSweep", "surfaceLoft"].includes(kind) && snap.sketches.length === 0) {
    showToast("请先创建草图后再生成曲面", true);
    return;
  }
  if (kind === "surfacePlanar" && snap.sketches.length === 0 && selectedEdges.length === 0 && snap.bodies.length === 0 && surfBodies.length === 0) {
    showToast("平面区域需要闭合草图或共面边线环", true);
    return;
  }
  if (kind === "surfaceOffset" && snap.bodies.length === 0 && surfBodies.length === 0) {
    showToast("请先创建实体或曲面后再等距曲面", true);
    return;
  }
  if (["surfaceTrim", "surfaceKnit", "surfaceThicken"].includes(kind) && surfBodies.length === 0) {
    showToast("当前没有曲面实体，请先生成曲面", true);
    return;
  }
  if (kind === "surfaceCut") {
    if (snap.bodies.length === 0) {
      showToast("使用曲面切除需要已有实体", true);
      return;
    }
    if (surfBodies.length === 0) {
      showToast("当前没有可用于切除的曲面实体", true);
      return;
    }
  }

  editFeatureId = "";
  evalPanel = null;
  draft = defaultDraft(kind, null, snap);

  // Auto-populate from current viewport / tree selection!
  const selSurfId =
    (selectedTreePrimary.startsWith("surface:") ? selectedTreePrimary.slice("surface:".length) : "") ||
    vpSelection.map((i) => i.bodyId || "").find((id) => surfBodies.some((sb) => sb.id === id)) ||
    "";
  if (selSurfId) {
    draft.surfaceId = selSurfId;
  }
  if (kind === "surfaceOffset") {
    const pickedFaces = vpSelection
      .filter((i) => i.kind === "face" && i.faceRef)
      .map((i) => ({ ...i.faceRef!, topoId: i.topoId }));
    if (pickedFaces.length > 0) draft.faces = pickedFaces;
    else if (selectedFace) draft.faces = [{ topoId: selectedFace.topoId, point: selectedFace.point, normal: selectedFace.normal }];
  }
  if (kind === "surfacePlanar" && selectedEdges.length > 0) {
    draft.edges = [...selectedEdges];
    draft.sketchId = "";
  }
  if (kind === "surfaceKnit") {
    const selSurfs = selectedTreeKeys
      .filter((k) => k.startsWith("surface:"))
      .map((k) => k.slice("surface:".length));
    if (selSurfs.length > 0) draft.surfaceIds = selSurfs;
  }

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
  if (snap.docType === "assembly") {
    if (selectedTreePrimary.startsWith("mate:")) {
      const mid = selectedTreePrimary.slice("mate:".length);
      selectedTreePrimary = "";
      selectedTreeKeys = [];
      apply(await Solid.deleteMate(mid));
      return;
    }
    if (selectedTreePrimary.startsWith("component:")) {
      const cid = selectedTreePrimary.slice("component:".length);
      selectedTreePrimary = "";
      selectedTreeKeys = [];
      selectedAsmCompIds = [];
      apply(await Solid.removeComponent(cid));
      return;
    }
    if (selectedTreePrimary.startsWith("pattern:")) {
      const pid = selectedTreePrimary.slice("pattern:".length);
      selectedTreePrimary = "";
      selectedTreeKeys = [];
      apply(await Solid.deleteComponentPattern(pid));
      return;
    }
    return;
  }
  if (snap.docType === "drawing" && drwSelected) {
    const { kind, id } = drwSelected;
    drwSelected = null;
    if (kind === "view") apply(await Solid.deleteDrawingView(id));
    else if (kind === "bom") apply(await Solid.deleteBOMTable(id));
    else if (kind === "balloon") apply(await Solid.deleteBalloon(id));
    else if (kind === "dimension") apply(await Solid.deleteDrawingDimension(id));
    else if (kind === "note") apply(await Solid.deleteDrawingNote(id));
    else if (kind === "centermark") apply(await Solid.deleteCentermark(id));
    return;
  }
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
    if (kind === "sketch" || kind === "feature" || kind === "refPlane" || kind === "refAxis" || kind === "refPoint" || kind === "refCsys") {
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
  if (isNewDocDialogOpen() || document.querySelector(".recovery-dialog[open], .design-dialog[open]")) return;
  if (isEditableElement(e.target)) return;
  const mod = e.ctrlKey || e.metaKey;
  const key = e.key.toLowerCase();

  // Ctrl+Tab cycles open document tabs (SolidWorks multi-doc workflow)
  if (e.ctrlKey && e.key === "Tab") {
    e.preventDefault();
    const nextId = cycleDocTab(snap.tabs ?? [], e.shiftKey);
    if (nextId) void Solid.switchTab(nextId).then(apply).catch((err) => showToast(err, true));
    return;
  }

  // Tab flips mate alignment live during Assembly Mate PM
  if (!mod && !e.altKey && e.key === "Tab" && snap.docType === "assembly" && asmPanel === "mate") {
    e.preventDefault();
    mateDraft = {
      ...mateDraft,
      alignment: mateDraft.alignment === "aligned" ? "antiAligned" : "aligned",
    };
    renderProps();
    void previewActiveMate();
    return;
  }

  if (mod && key === "z") { e.preventDefault(); void runCommand(e.shiftKey ? "redo" : "undo"); return; }
  if (mod && key === "y") { e.preventDefault(); void runCommand("redo"); return; }
  if (e.ctrlKey && !e.metaKey && !e.altKey && key === "q") { e.preventDefault(); void runCommand("forceRebuild"); return; }
  if (mod && key === "b") { e.preventDefault(); void runCommand("rebuild"); return; }
  if (mod && key === "n") { e.preventDefault(); openNewDocModal(); return; }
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

  if (snap.sketch3d) { // W2-C: 3D Sketch keyboard handling (Tab cycles XY/YZ/ZX plane!)
    if (e.key === "Tab" || e.key === "Enter" || e.key === "Escape" || e.key === "Delete" || e.key === "Backspace") {
      void sketch3d.onKeyDown(e);
      return;
    }
  }

  if (e.key === "Escape") {
    if (isNewDocDialogOpen()) {
      hideNewDocDialog();
      return;
    }
    if (hasOpenPopup()) {
      dismissOpenPopups();
      hideQuickMatesBar();
      return;
    }
    if (snap.docType === "assembly" && asmPanel) {
      closeAssemblyPanel(true);
      return;
    }
    if (snap.docType === "drawing" && (drwPanel || drwTool !== "select")) {
      drwPanel = null;
      drwTool = "select";
      managerTab = "tree";
      render();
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
        vp.setAssemblySection(null);
      }
      if (evalPanel === "refPoint" || evalPanel === "refCsys") {
        vp.setRefPointPreview(null);
        vp.setRefCSYSPreview(null);
      }
      evalPanel = null;
      confirmAtCursor = null;
      managerTab = snap.sketch ? "props" : "tree";
      render();
      return;
    }
    if (snap.sketch) {
      if (projectionPick) {
        projectionPick = "";
        activeTool = "select";
        sketch.setTool("select");
        renderProps();
        return;
      }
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
    if (evalPanel === "refPoint") { e.preventDefault(); void commitRefPoint(); return; }
    if (evalPanel === "refCsys") { e.preventDefault(); void commitRefCSYS(); return; }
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
    if (kind === "part" || kind === "sketch" || kind === "feature" || kind === "refPlane" || kind === "refAxis" || kind === "refPoint" || kind === "refCsys") {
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
    const hasConfirm = !!(snap.sketch || draft || evalPanel === "section" || evalPanel === "refPlane" || evalPanel === "refPoint" || evalPanel === "refCsys");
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
    if (snap.docType === "drawing") drawingCanvas?.zoomToFit();
    else vp.fit();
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

// ---- Multi-Document, Assembly & Drawing Orchestration Helpers -------------

function openNewDocModal() {
  const curType = ((snap?.docType as DocKind) || "part");
  showNewDocDialog({
    currentDocType: curType,
    currentDocTitle: snap?.title || (curType === "assembly" ? "装配体1" : curType === "drawing" ? "工程图1" : "零件1"),
    onCreate(kind) {
      void Solid.newDoc(kind).then(apply).catch((err) => showToast(err, true));
    },
    onMakeAssemblyFromCurrent() {
      void runCommand("doc:makeAssembly");
    },
    onMakeDrawingFromCurrent() {
      void runCommand("doc:makeDrawing");
    },
  });
}

function vecToAxisCode(v: Vec3): ExplodeDraft["axis"] {
  const ax = Math.abs(v.x), ay = Math.abs(v.y), az = Math.abs(v.z);
  if (ax >= ay && ax >= az) return v.x >= 0 ? "+X" : "-X";
  if (ay >= ax && ay >= az) return v.y >= 0 ? "+Y" : "-Y";
  return v.z >= 0 ? "+Z" : "-Z";
}

function pickToMateRef(hit: ViewportPick | null): { ref: MateRef; label: string } | null {
  if (!hit || hit.kind === "none" || hit.kind === "handle" || !snap?.assembly) return null;
  if (hit.kind === "plane" && !hit.componentId) {
    const pk = hit.planeKey || hit.id || "Front";
    const pl = resolvePlaneByKey(pk);
    const n = hit.normal ?? (pk === "Top" ? { x: 0, y: 1, z: 0 } : pk === "Right" ? { x: 1, y: 0, z: 0 } : { x: 0, y: 0, z: 1 });
    const ref: MateRef = {
      componentId: "",
      refKind: "plane",
      topoId: pk,
      localPoint: pl?.origin ?? { x: 0, y: 0, z: 0 },
      localNormal: n,
    };
    return { ref, label: formatMateRefLabel(ref, snap.assembly.components) };
  }
  if (hit.componentId) {
    const rk = hit.refKind ?? (hit.kind === "edge" ? "edge" : hit.kind === "vertex" ? "vertex" : "face");
    const ref: MateRef = {
      componentId: hit.componentId,
      refKind: rk,
      topoId: hit.topoId,
      localPoint: hit.localPoint ?? hit.point,
      localNormal: hit.localNormal ?? hit.normal,
      localAxis: hit.localAxis,
      radius: hit.radius,
    };
    return { ref, label: formatMateRefLabel(ref, snap.assembly.components) };
  }
  return null;
}

async function handleAssemblyCanvasDown(ev: CanvasEvent) {
  if (!snap?.assembly) return;
  const hit = vp.pickAt(ev.x, ev.y);

  if (asmPanel === "mate") {
    const picked = pickToMateRef(hit);
    if (!picked) return;
    const refs = [...mateDraft.refs];
    const idx = mateDraft.replaceIndex;
    if (idx !== undefined && idx >= 0 && idx < refs.length) refs[idx] = picked;
    else refs.push(picked);
    mateDraft = { ...mateDraft, refs, replaceIndex: undefined, previewError: undefined };
    if (refs.length >= 2) {
      try {
        const inf = await Solid.inferMateKind(refs[0]!.ref, refs[1]!.ref);
        mateDraft = {
          ...mateDraft,
          kind: mateDraft.editId ? mateDraft.kind : (inf.defaultKind || mateDraft.kind),
          availableKinds: inf.availableKinds.length ? inf.availableKinds : mateDraft.availableKinds,
        };
      } catch {
        // Keep current kinds
      }
      void previewActiveMate();
    }
    renderProps();
    return;
  }

  if (asmPanel === "explode") {
    if (hit?.componentId) {
      const exists = explodeDraft.selectedCompIds.includes(hit.componentId);
      const next = ev.ctrl || ev.shift
        ? (exists ? explodeDraft.selectedCompIds.filter((id) => id !== hit.componentId) : [...explodeDraft.selectedCompIds, hit.componentId])
        : [hit.componentId];
      explodeDraft = { ...explodeDraft, selectedCompIds: next };
      selectedAsmCompIds = next;
      vp.highlightComponents(next);
      syncExplodeTriadToViewport();
      renderProps();
    }
    return;
  }

  if (evalPanel === "measure") {
    handlePartViewportPick(hit, ev);
    return;
  }

  // SolidWorks Quick Mates workflow: Ctrl/Cmd+click 2 entities from different components
  if (ev.ctrl) {
    const picked = pickToMateRef(hit);
    if (picked) {
      const sameComp = quickMateRefs.length === 1 && quickMateRefs[0]!.ref.componentId === picked.ref.componentId;
      quickMateRefs = sameComp ? [picked] : [...quickMateRefs.slice(-1), picked];
      if (quickMateRefs.length === 2) {
        const a = quickMateRefs[0]!;
        const b = quickMateRefs[1]!;
        try {
          const inf = await Solid.inferMateKind(a.ref, b.ref);
          showQuickMatesBar({
            x: ev.clientX,
            y: ev.clientY,
            refA: a.ref,
            refB: b.ref,
            inference: inf,
            units: currentUnits(),
            onPreview(input) {
              void Solid.previewMate(input).then((s) => applyFastAssemblyPose(s)).catch(() => {});
            },
            async onCommit(input) {
              quickMateRefs = [];
              try {
                apply(await Solid.addMate(input));
              } catch (err) {
                showToast(err, true);
                apply(await Solid.stateFor(lastBodyRev));
              }
            },
            onOpenFullPM(kind, alignment, value, flip, lockRotation) {
              quickMateRefs = [];
              mateDraft = {
                refs: [a, b],
                kind,
                availableKinds: inf.availableKinds,
                alignment,
                value,
                flip,
                lockRotation,
              };
              asmPanel = "mate";
              managerTab = "props";
              render();
              void previewActiveMate();
            },
            onCancel() {
              quickMateRefs = [];
              if (snap) vp.setSnapshot(snap);
            },
          });
        } catch (err) {
          showToast(err, true);
        }
        return;
      }
    }
  } else {
    quickMateRefs = [];
  }

  if (hit?.componentId) {
    selectedAsmCompIds = [hit.componentId];
    selectedTreePrimary = `component:${hit.componentId}`;
    selectedTreeKeys = [selectedTreePrimary];
    vp.highlightComponents(selectedAsmCompIds);
    if (asmPanel === "move") {
      moveDraft = { ...moveDraft, compId: hit.componentId };
      renderProps();
    }
    renderTreePanel();
    renderBreadcrumbBar();
  } else if (!ev.shift && !ev.ctrl) {
    selectedAsmCompIds = [];
    selectedTreePrimary = "";
    selectedTreeKeys = [];
    vp.highlightComponents([]);
    renderTreePanel();
    renderBreadcrumbBar();
  }
}

function applyFastAssemblyPose(previewSnap: Snapshot) {
  if (!previewSnap.assembly) return;
  vp.setSnapshot(previewSnap as SnapshotEx);
}

async function drainAsmDragQueue() {
  if (asmDragInFlight) return;
  asmDragInFlight = true;
  try {
    while (asmDragNextPos) {
      const task = asmDragNextPos;
      asmDragNextPos = null;
      try {
        const res = await Solid.dragComponent(task.compId, task.pos, null);
        applyFastAssemblyPose(res);
      } catch {
        // Ignore transient drag error ticks
      }
    }
  } finally {
    asmDragInFlight = false;
  }
}

async function flushAndEndAsmDrag(commit: boolean) {
  while (asmDragInFlight || asmDragNextPos) {
    await new Promise((r) => setTimeout(r, 8));
  }
  if (!asmDragStarted) return;
  asmDragStarted = false;
  try {
    apply(await Solid.endComponentDrag(commit));
  } catch (err) {
    showToast(err, true);
  }
}

function buildMateInputFromDraft(): MateInput | null {
  if (mateDraft.refs.length < 2) return null;
  if ((mateDraft.kind === "symmetric" || mateDraft.kind === "width") && mateDraft.refs.length < 3) return null;
  return {
    editId: mateDraft.editId,
    kind: mateDraft.kind,
    refA: mateDraft.refs[0]!.ref,
    refB: mateDraft.refs[1]!.ref,
    refC: mateDraft.refs[2]?.ref,
    refD: mateDraft.refs[3]?.ref,
    alignment: mateDraft.alignment,
    value: mateDraft.value,
    flip: mateDraft.flip,
    lockRotation: mateDraft.kind === "concentric" || mateDraft.kind === "profile_center" ? mateDraft.lockRotation : false,
    minValue: mateDraft.minValue ?? 0,
    maxValue: mateDraft.maxValue ?? 0,
    ratio: mateDraft.ratio ?? 0,
    ratioA: mateDraft.ratioA ?? 0,
    ratioB: mateDraft.ratioB ?? 0,
    pitch: mateDraft.pitch ?? 0,
    pitchDiameter: mateDraft.pitchDiameter ?? 0,
    pitchMode: mateDraft.pitchMode ?? "",
    reverse: mateDraft.reverse ?? false,
    slotLength: mateDraft.slotLength ?? 0,
    slotMode: mateDraft.slotMode ?? "",
    useAngleLimits: mateDraft.useAngleLimits ?? false,
  };
}

async function previewActiveMate() {
  const input = buildMateInputFromDraft();
  if (!input) return;
  const seq = ++asmMatePreviewSeq;
  try {
    const prev = await Solid.previewMate(input);
    if (seq !== asmMatePreviewSeq || asmPanel !== "mate") return;
    mateDraft = { ...mateDraft, previewError: undefined };
    applyFastAssemblyPose(prev);
  } catch (err) {
    if (seq !== asmMatePreviewSeq) return;
    mateDraft = { ...mateDraft, previewError: err instanceof Error ? err.message : String(err) };
    const pmHost = document.querySelector<HTMLElement>("#panel-props");
    if (pmHost) showError(pmHost, mateDraft.previewError ?? "");
  }
}

async function commitActiveMate(keepOpen: boolean) {
  const input = buildMateInputFromDraft();
  if (!input) {
    if (!keepOpen) closeAssemblyPanel(false);
    else showToast("请先在 3D 视口选择至少两个几何实体", true);
    return;
  }
  try {
    const res = mateDraft.editId
      ? await Solid.updateMate(mateDraft.editId, input)
      : await Solid.addMate(input);
    if (keepOpen && !mateDraft.editId) {
      mateDraft = {
        ...mateDraft,
        editId: undefined,
        refs: [],
        previewError: undefined,
      };
      apply(res);
    } else {
      asmPanel = null;
      managerTab = "tree";
      apply(res);
    }
  } catch (err) {
    showToast(err, true);
    mateDraft = { ...mateDraft, previewError: err instanceof Error ? err.message : String(err) };
    renderProps();
  }
}

function openEditMatePM(m: MateView) {
  if (!snap?.assembly) return;
  const comps = snap.assembly.components;
  const refs: { ref: MateRef; label: string }[] = [
    { ref: m.refA, label: formatMateRefLabel(m.refA, comps) },
    { ref: m.refB, label: formatMateRefLabel(m.refB, comps) },
  ];
  if (m.refC) refs.push({ ref: m.refC, label: formatMateRefLabel(m.refC, comps) });
  if (m.refD) refs.push({ ref: m.refD, label: formatMateRefLabel(m.refD, comps) });
  mateDraft = {
    editId: m.id,
    replaceIndex: m.brokenRefs?.length ? "ABCD".indexOf(m.brokenRefs[0]!) : undefined,
    previewError: m.error,
    refs,
    kind: m.kind,
    availableKinds: ["coincident", "parallel", "perpendicular", "tangent", "concentric", "lock", "distance", "angle", "symmetric", "width", "profile_center", "limit_distance", "limit_angle", "gear", "rack_pinion", "screw", "slot", "hinge", "linear_coupler"],
    alignment: m.alignment === "aligned" ? "aligned" : "antiAligned",
    value: m.value || 0,
    flip: !!m.flip,
    lockRotation: !!m.lockRotation,
    minValue: m.minValue,
    maxValue: m.maxValue,
    ratio: m.ratio,
    ratioA: m.ratioA,
    ratioB: m.ratioB,
    pitch: m.pitch,
    pitchDiameter: m.pitchDiameter,
    pitchMode: m.pitchMode === "rev_per_mm" ? "rev_per_mm" : "mm_per_rev",
    reverse: !!m.reverse,
    slotLength: m.slotLength,
    slotMode: (m.slotMode as MateDraft["slotMode"]) || "free",
    useAngleLimits: !!m.useAngleLimits,
  };
  asmPanel = "mate";
  managerTab = "props";
  render();
}

function openExplodedViewPM(viewId?: string) {
  const asm = snap?.assembly;
  const vid = viewId || asm?.activeExplodeId || asm?.explodedViews[0]?.id || "";
  explodeDraft = {
    ...explodeDraft,
    viewId: vid,
    selectedCompIds: selectedAsmCompIds.length ? [...selectedAsmCompIds] : explodeDraft.selectedCompIds,
  };
  asmPanel = "explode";
  managerTab = "props";
  render();
}

function syncExplodeTriadToViewport() {
  if (asmPanel !== "explode" || !snap?.assembly || explodeDraft.selectedCompIds.length === 0) {
    vp.setExplodeTriad([], null);
    return;
  }
  const selected = snap.assembly.components.filter((c) => explodeDraft.selectedCompIds.includes(c.id));
  if (selected.length === 0) {
    vp.setExplodeTriad([], null);
    return;
  }
  let cx = 0, cy = 0, cz = 0;
  for (const c of selected) {
    cx += c.displayPose.pos.x;
    cy += c.displayPose.pos.y;
    cz += c.displayPose.pos.z;
  }
  const n = selected.length;
  vp.setExplodeTriad(explodeDraft.selectedCompIds, { x: cx / n, y: cy / n, z: cz / n });
}

function stopExplodeAnimation() {
  if (explodeAnimTimer !== null) {
    clearInterval(explodeAnimTimer);
    explodeAnimTimer = null;
  }
  if (explodeDraft.animating) {
    explodeDraft = { ...explodeDraft, animating: false };
  }
}

async function toggleExplodeAnimation(viewId?: string) {
  if (!snap?.assembly) return;
  if (explodeAnimTimer !== null) {
    stopExplodeAnimation();
    renderProps();
    return;
  }
  const vid = viewId || explodeDraft.viewId || snap.assembly.activeExplodeId || snap.assembly.explodedViews[0]?.id;
  if (!vid) {
    showToast("请先新建爆炸视图并添加至少一个爆炸步骤", true);
    return;
  }
  const startFactor = snap.assembly.explodeFactor ?? 0;
  const targetFactor = startFactor > 0.5 ? 0 : 1;
  if (snap.assembly.activeExplodeId !== vid) {
    apply(await Solid.setActiveExplodedView(vid, startFactor));
  }
  explodeDraft = { ...explodeDraft, viewId: vid, animating: true };
  renderProps();

  let step = 0;
  const totalSteps = 28;
  let busy = false;
  explodeAnimTimer = window.setInterval(async () => {
    if (busy) return;
    busy = true;
    step++;
    const t = Math.min(1, step / totalSteps);
    const ease = t < 0.5 ? 2 * t * t : 1 - Math.pow(-2 * t + 2, 2) / 2;
    const f = startFactor + (targetFactor - startFactor) * ease;
    try {
      const s = await Solid.setExplodeFactor(f);
      if (snap?.assembly && s.assembly) {
        snap.assembly.explodeFactor = s.assembly.explodeFactor;
      }
      applyFastAssemblyPose(s);
      const sl = document.querySelector<HTMLInputElement>("#exp-slider");
      const pct = document.querySelector<HTMLElement>("#exp-pct");
      if (sl) sl.value = String(Math.round(f * 100));
      if (pct) pct.textContent = `${Math.round(f * 100)}%`;
    } catch {
      stopExplodeAnimation();
    } finally {
      busy = false;
    }
    if (step >= totalSteps) {
      stopExplodeAnimation();
      try {
        apply(await Solid.setActiveExplodedView(vid, targetFactor));
      } catch {
        renderProps();
      }
    }
  }, 30);
}

async function applyAssemblySectionSlice() {
  if (!snap?.assembly) return;
  const n = sectionCfg.flipped
    ? { x: -sectionCfg.normal.x, y: -sectionCfg.normal.y, z: -sectionCfg.normal.z }
    : sectionCfg.normal;
  const origin = {
    x: sectionCfg.normal.x * sectionCfg.offset,
    y: sectionCfg.normal.y * sectionCfg.offset,
    z: sectionCfg.normal.z * sectionCfg.offset,
  };
  try {
    const res = await Solid.assemblySectionView(origin, n);
    vp.setAssemblySection(res);
  } catch (err) {
    showToast(err, true);
  }
}

function closeAssemblyPanel(revertPreview: boolean) {
  stopExplodeAnimation();
  const wasMate = asmPanel === "mate";
  asmPanel = null;
  managerTab = "tree";
  interferenceSelectedPair = null;
  vp.highlightInterferencePair(null);
  vp.setExplodeTriad([], null);
  if (revertPreview && wasMate && snap) {
    vp.setSnapshot(snap);
  }
  render();
}

async function handleAssemblyCommand(id: string) {
  if (!snap?.assembly) return;
  const asm = snap.assembly;
  evalPanel = null;

  if (id === "asm:insert") {
    const openParts = (snap.tabs ?? []).filter((t) => t.kind === "part");
    insertDraft = {
      ...insertDraft,
      mode: openParts.length > 0 ? "openDoc" : "preset",
      sourceDocId: openParts[0]?.id ?? "",
      configurationId: "",
      fixed: asm.components.length === 0,
    };
    asmPanel = "insert";
    managerTab = "props";
    render();
    return;
  }

  if (id === "asm:mate") {
    mateDraft = {
      refs: [],
      kind: "coincident",
      availableKinds: ["coincident", "parallel", "perpendicular", "tangent", "concentric", "lock", "distance", "angle"],
      alignment: "antiAligned",
      value: 10,
      flip: false,
      lockRotation: false,
    };
    asmPanel = "mate";
    managerTab = "props";
    render();
    return;
  }

  if (id === "asm:move") {
    const firstFree = asm.components.find((c) => !c.fixed && !c.patternId) ?? asm.components[0];
    moveDraft = {
      ...moveDraft,
      compId: selectedAsmCompIds[0] || firstFree?.id || "",
    };
    asmPanel = "move";
    managerTab = "props";
    render();
    return;
  }

  if (id === "asm:linearPattern" || id === "asm:circularPattern" || id === "asm:drivenPattern") {
    const topComps = asm.components.filter((c) => !c.patternId && !c.parentSubId);
    const defaultSrc = selectedAsmCompIds.length
      ? [...selectedAsmCompIds]
      : topComps[0] ? [topComps[0].id] : [];
    const hostId = topComps.find((c) => !defaultSrc.includes(c.id))?.id ?? topComps[0]?.id ?? "";
    patternDraft = {
      ...patternDraft,
      kind: id === "asm:circularPattern" ? "circular" : id === "asm:drivenPattern" ? "pattern_driven" : "linear",
      sourceIds: defaultSrc,
      hostCompId: patternDraft.hostCompId || hostId,
    };
    asmPanel = "pattern";
    managerTab = "props";
    render();
    return;
  }

  if (id === "asm:mirror") {
    const topComps = asm.components.filter((c) => !c.patternId && !c.parentSubId && !c.isSubAssembly);
    mirrorDraft = {
      ...mirrorDraft,
      sourceCompIds: selectedAsmCompIds.length ? [...selectedAsmCompIds] : (topComps[0] ? [topComps[0].id] : []),
    };
    asmPanel = "mirror";
    managerTab = "props";
    render();
    return;
  }

  if (id === "asm:replace") {
    const topComps = asm.components.filter((c) => !c.patternId && !c.parentSubId && !c.isSubAssembly);
    const openParts = (snap.tabs ?? []).filter((t) => t.kind === "part");
    replaceDraft = {
      ...replaceDraft,
      compId: selectedAsmCompIds[0] || topComps[0]?.id || "",
      mode: openParts.length > 0 ? "openDoc" : "preset",
      sourceDocId: openParts[0]?.id ?? "",
      lastResult: null,
    };
    asmPanel = "replace";
    managerTab = "props";
    render();
    return;
  }

  if (id === "asm:copyWithMates") {
    const topComps = asm.components.filter((c) => !c.patternId && !c.parentSubId);
    copyWithMatesDraft = {
      ...copyWithMatesDraft,
      sourceCompId: selectedAsmCompIds[0] || topComps[0]?.id || "",
      mateIds: [],
    };
    asmPanel = "copyWithMates";
    managerTab = "props";
    render();
    return;
  }

  if (id === "asm:extrudeCut" || id === "asm:holeSeries") {
    asmFeatureDraft = {
      ...asmFeatureDraft,
      kind: id === "asm:holeSeries" ? "hole_series" : "extrude_cut",
    };
    asmPanel = "asmFeature";
    managerTab = "props";
    render();
    return;
  }

  if (id === "asm:clearance") {
    asmPanel = "clearance";
    managerTab = "props";
    render();
    return;
  }

  if (id === "asm:holeAlignment") {
    asmPanel = "holeAlignment";
    managerTab = "props";
    render();
    return;
  }

  if (id === "asm:toolbox") {
    await ensureToolboxCatalog();
    asmPanel = "toolbox";
    managerTab = "props";
    render();
    return;
  }

  if (id === "asm:explode") {
    openExplodedViewPM();
    return;
  }

  if (id === "asm:toggleExplode") {
    stopExplodeAnimation();
    const vid = asm.activeExplodeId || asm.explodedViews[0]?.id;
    if (!vid) {
      openExplodedViewPM();
      showToast("尚无爆炸视图，请先添加爆炸步骤", false);
      return;
    }
    const nextFactor = asm.explodeFactor > 0.01 ? 0 : 1;
    apply(await Solid.setActiveExplodedView(vid, nextFactor));
    return;
  }

  if (id === "asm:interference") {
    asmPanel = "interference";
    managerTab = "props";
    render();
    return;
  }

  if (id === "asm:makeDrawing") {
    apply(await Solid.createDrawingFromDoc(snap.docId || "", "A3", true));
    return;
  }
}

function renderAssemblyPropsPanel(panel: HTMLElement, asm: NonNullable<Snapshot["assembly"]>, units: UnitSystem): boolean {
  if (asmPanel === "insert") {
    managerTab = "props";
    renderManagerTabsOnly();
    const openParts = (snap?.tabs ?? []).filter((t) => t.kind === "part");
    const openAsms = (snap?.tabs ?? []).filter((t) => t.kind === "assembly" && t.id !== snap?.docId);
    renderInsertComponentPM(panel, openParts, insertDraft, units, asm.components.length === 0, {
      update(patch) {
        if (patch.sourceDocId && patch.sourceDocId !== insertDraft.sourceDocId) patch.configurationId = "";
        insertDraft = { ...insertDraft, ...patch };
        renderProps();
      },
      async insert() {
        try {
          let res: Snapshot;
          if (insertDraft.mode === "openAsm") {
            res = await Solid.insertSubAssembly({
              sourceDocId: insertDraft.sourceDocId,
              pos: insertDraft.pos,
              hasPos: insertDraft.useCustomPos,
              fixed: insertDraft.fixed,
            });
          } else {
            const input = {
              sourceDocId: insertDraft.mode === "openDoc" ? insertDraft.sourceDocId : "",
              configurationId: insertDraft.mode === "openDoc" ? insertDraft.configurationId : "",
              presetKind: insertDraft.mode === "preset" ? insertDraft.presetKind : "",
              pos: insertDraft.pos,
              hasPos: insertDraft.useCustomPos,
              fixed: insertDraft.fixed,
            };
            res = await Solid.insertComponent(input);
          }
          if (!insertDraft.keepOpen) {
            asmPanel = null;
            managerTab = "tree";
          } else {
            insertDraft = { ...insertDraft, fixed: false };
          }
          apply(res);
          vp.fit();
        } catch (err) {
          showToast(err, true);
        }
      },
      async browseFile() {
        try {
          const res = await Solid.insertComponentDialog();
          if (!insertDraft.keepOpen) {
            asmPanel = null;
            managerTab = "tree";
          }
          apply(res);
          vp.fit();
        } catch (err) {
          showToast(err, true);
        }
      },
      async browseSubAssembly() {
        try {
          const res = await Solid.insertSubAssemblyDialog();
          if (!insertDraft.keepOpen) {
            asmPanel = null;
            managerTab = "tree";
          }
          apply(res);
          vp.fit();
        } catch (err) {
          showToast(err, true);
        }
      },
      openToolbox() {
        void runCommand("asm:toolbox");
      },
      close() {
        closeAssemblyPanel(false);
      },
    }, openAsms);
    return true;
  }

  if (asmPanel === "mate") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderMatePM(panel, mateDraft, units, {
      update(patch) {
        mateDraft = { ...mateDraft, ...patch };
        renderProps();
        void previewActiveMate();
      },
      removeRef(index) {
        if (mateDraft.editId) {
          mateDraft = { ...mateDraft, replaceIndex: mateDraft.replaceIndex === index ? undefined : index };
        } else {
          mateDraft = { ...mateDraft, refs: mateDraft.refs.filter((_, i) => i !== index) };
        }
        renderProps();
      },
      clearRefs() {
        mateDraft = { ...mateDraft, refs: [], replaceIndex: undefined, previewError: undefined };
        if (snap) vp.setSnapshot(snap);
        renderProps();
      },
      commitAndContinue() {
        void commitActiveMate(true);
      },
      commitAndClose() {
        void commitActiveMate(false);
      },
      cancel() {
        closeAssemblyPanel(true);
      },
    });
    return true;
  }

  if (asmPanel === "move") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderMoveRotateComponentPM(panel, asm.components, moveDraft, units, {
      update(patch) {
        moveDraft = { ...moveDraft, ...patch };
        vp.setAssemblyDragEnabled(moveDraft.freeDrag);
        renderProps();
      },
      async applyMove() {
        const cid = moveDraft.compId || asm.components[0]?.id;
        if (!cid) return;
        try {
          apply(await Solid.moveComponentDelta(cid, moveDraft.dx, moveDraft.dy, moveDraft.dz));
        } catch (err) {
          showToast(err, true);
        }
      },
      async applyRotate() {
        const cid = moveDraft.compId || asm.components[0]?.id;
        if (!cid) return;
        try {
          apply(await Solid.rotateComponentDelta(cid, moveDraft.rx, moveDraft.ry, moveDraft.rz));
        } catch (err) {
          showToast(err, true);
        }
      },
      close() {
        closeAssemblyPanel(false);
      },
    });
    return true;
  }

  if (asmPanel === "explode") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderExplodedViewPM(panel, asm, explodeDraft, units, {
      update(patch) {
        explodeDraft = { ...explodeDraft, ...patch };
        if (patch.selectedCompIds) {
          selectedAsmCompIds = patch.selectedCompIds;
          vp.highlightComponents(selectedAsmCompIds);
          syncExplodeTriadToViewport();
        }
        renderProps();
      },
      async createView() {
        try {
          const res = await Solid.addExplodedView(`爆炸视图${asm.explodedViews.length + 1}`);
          explodeDraft = { ...explodeDraft, viewId: res.assembly?.activeExplodeId || "" };
          apply(res);
        } catch (err) {
          showToast(err, true);
        }
      },
      selectView(viewId) {
        explodeDraft = { ...explodeDraft, viewId };
        void Solid.setActiveExplodedView(viewId, asm.explodeFactor).then(apply).catch((err) => showToast(err, true));
      },
      async addStep() {
        try {
          let vid = explodeDraft.viewId || asm.activeExplodeId || asm.explodedViews[0]?.id || "";
          if (!vid) {
            const created = await Solid.addExplodedView("爆炸视图1");
            vid = created.assembly?.activeExplodeId || "";
            apply(created);
          }
          const dir = axisCodeToVec(explodeDraft.axis);
          const stepIdx = (snap?.assembly?.explodedViews.find((v) => v.id === vid)?.steps.length ?? 0) + 1;
          const res = await Solid.addExplodeStep(vid, {
            id: "",
            name: `爆炸步骤${stepIdx}`,
            componentIds: explodeDraft.selectedCompIds,
            direction: dir,
            distance: explodeDraft.distance,
          });
          apply(res);
          apply(await Solid.setActiveExplodedView(vid, 1));
        } catch (err) {
          showToast(err, true);
        }
      },
      deleteStep(viewId, stepId) {
        void Solid.deleteExplodeStep(viewId, stepId).then(apply).catch((err) => showToast(err, true));
      },
      setFactor(factor) {
        stopExplodeAnimation();
        void Solid.setExplodeFactor(factor).then((s) => {
          if (snap?.assembly && s.assembly) snap.assembly.explodeFactor = s.assembly.explodeFactor;
          applyFastAssemblyPose(s);
          renderStatusBarUI(currentUnits());
        }).catch((err) => showToast(err, true));
      },
      toggleAnimate() {
        void toggleExplodeAnimation();
      },
      close() {
        closeAssemblyPanel(false);
      },
    });
    return true;
  }

  if (asmPanel === "pattern") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderComponentPatternPM(panel, asm.components, patternDraft, units, {
      update(patch) {
        patternDraft = { ...patternDraft, ...patch };
        renderProps();
      },
      async commit() {
        if (patternDraft.sourceIds.length === 0) {
          showToast("请至少选择一个源零部件", true);
          return;
        }
        try {
          const res = await Solid.addComponentPattern(patternDraftToInput(patternDraft));
          asmPanel = null;
          managerTab = "tree";
          apply(res);
        } catch (err) {
          showToast(err, true);
        }
      },
      cancel() {
        closeAssemblyPanel(false);
      },
    });
    return true;
  }

  if (asmPanel === "interference") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderInterferencePM(
      panel,
      asm.interference ?? null,
      {
        includeCoincidence: interferenceIncludeCoinc,
        selectedPairIndex: interferenceSelectedPair,
        running: interferenceRunning,
      },
      {
        setIncludeCoincidence(v) {
          interferenceIncludeCoinc = v;
          renderProps();
        },
        async calculate() {
          interferenceRunning = true;
          interferenceSelectedPair = null;
          renderProps();
          try {
            const res = await Solid.detectInterference(interferenceIncludeCoinc);
            interferenceRunning = false;
            apply(await Solid.stateFor(0));
            if (res.pairs.length > 0) {
              interferenceSelectedPair = 0;
              vp.highlightInterferencePair(0);
              renderProps();
            }
            showToast(res.summary, res.hasInterference);
          } catch (err) {
            interferenceRunning = false;
            showToast(err, true);
            renderProps();
          }
        },
        selectPair(idx) {
          interferenceSelectedPair = idx;
          vp.highlightInterferencePair(idx);
          renderProps();
        },
        async clear() {
          interferenceSelectedPair = null;
          vp.highlightInterferencePair(null);
          apply(await Solid.clearInterference());
        },
        close() {
          closeAssemblyPanel(false);
        },
      },
    );
    return true;
  }

  if (asmPanel === "asmMass" && asmMassResult) {
    managerTab = "props";
    renderManagerTabsOnly();
    renderAssemblyMassPM(panel, asmMassResult, units, () => closeAssemblyPanel(false));
    return true;
  }

  if (asmPanel === "mirror") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderMirrorComponentPM(panel, asm.components, mirrorDraft, {
      update(patch) {
        mirrorDraft = { ...mirrorDraft, ...patch };
        renderProps();
      },
      async commit() {
        try {
          const res = await Solid.mirrorComponent({
            sourceCompIds: mirrorDraft.sourceCompIds,
            planeOrigin: { x: 0, y: 0, z: 0 },
            planeNormal: { x: 0, y: 0, z: 0 },
            standardPlane: mirrorDraft.standardPlane,
            createOppositeHand: mirrorDraft.createOppositeHand,
          });
          asmPanel = null;
          managerTab = "tree";
          apply(res);
        } catch (err) {
          showToast(err, true);
        }
      },
      cancel() {
        closeAssemblyPanel(false);
      },
    });
    return true;
  }

  if (asmPanel === "replace") {
    managerTab = "props";
    renderManagerTabsOnly();
    const openParts = (snap?.tabs ?? []).filter((t) => t.kind === "part");
    renderReplaceComponentPM(panel, asm.components, openParts, replaceDraft, {
      update(patch) {
        replaceDraft = { ...replaceDraft, ...patch };
        renderProps();
      },
      async commit() {
        try {
          const res = await Solid.replaceComponent({
            compId: replaceDraft.compId,
            sourceDocId: replaceDraft.mode === "openDoc" ? replaceDraft.sourceDocId : "",
            presetKind: replaceDraft.mode === "preset" ? replaceDraft.presetKind : "",
            reattachMates: replaceDraft.reattachMates,
          });
          replaceDraft = { ...replaceDraft, lastResult: res };
          apply(await Solid.stateFor(0));
        } catch (err) {
          showToast(err, true);
        }
      },
      cancel() {
        closeAssemblyPanel(false);
      },
    });
    return true;
  }

  if (asmPanel === "copyWithMates") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderCopyWithMatesPM(panel, asm, copyWithMatesDraft, units, {
      update(patch) {
        copyWithMatesDraft = { ...copyWithMatesDraft, ...patch };
        renderProps();
      },
      async commit() {
        try {
          const res = await Solid.copyWithMates({
            sourceCompId: copyWithMatesDraft.sourceCompId,
            mateIds: copyWithMatesDraft.mateIds,
            offset: copyWithMatesDraft.offset,
          });
          asmPanel = null;
          managerTab = "tree";
          apply(res);
        } catch (err) {
          showToast(err, true);
        }
      },
      cancel() {
        closeAssemblyPanel(false);
      },
    });
    return true;
  }

  if (asmPanel === "asmFeature") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderAssemblyFeaturePM(panel, asm.components, asmFeatureDraft, units, {
      update(patch) {
        asmFeatureDraft = { ...asmFeatureDraft, ...patch };
        renderProps();
      },
      async commit() {
        try {
          const res = await Solid.addAssemblyFeature(assemblyFeatureDraftToInput(asmFeatureDraft));
          asmPanel = null;
          managerTab = "tree";
          apply(res);
        } catch (err) {
          showToast(err, true);
        }
      },
      cancel() {
        closeAssemblyPanel(false);
      },
    });
    return true;
  }

  if (asmPanel === "clearance") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderClearancePM(panel, clearanceResult, { minClearance: clearanceMin, ignoreTouching: clearanceIgnoreTouching, running: clearanceRunning }, units, {
      setMinClearance(v) {
        clearanceMin = v;
        renderProps();
      },
      setIgnoreTouching(v) {
        clearanceIgnoreTouching = v;
        renderProps();
      },
      async calculate() {
        clearanceRunning = true;
        renderProps();
        try {
          clearanceResult = await Solid.checkAssemblyClearance({ minClearance: clearanceMin, ignoreTouching: clearanceIgnoreTouching });
          showToast(clearanceResult.summary, clearanceResult.violationCount > 0);
        } catch (err) {
          showToast(err, true);
        } finally {
          clearanceRunning = false;
          renderProps();
        }
      },
      close() {
        closeAssemblyPanel(false);
      },
    });
    return true;
  }

  if (asmPanel === "holeAlignment") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderHoleAlignmentPM(panel, holeAlignResult, { maxDeviation: holeAlignMaxDev, running: holeAlignRunning }, units, {
      setMaxDeviation(v) {
        holeAlignMaxDev = v;
        renderProps();
      },
      async calculate() {
        holeAlignRunning = true;
        renderProps();
        try {
          holeAlignResult = await Solid.checkHoleAlignment({ maxDeviation: holeAlignMaxDev, alignedTol: 0.01, angleTolDeg: 2.0 });
          showToast(holeAlignResult.summary, holeAlignResult.misalignedCount > 0);
        } catch (err) {
          showToast(err, true);
        } finally {
          holeAlignRunning = false;
          renderProps();
        }
      },
      close() {
        closeAssemblyPanel(false);
      },
    });
    return true;
  }

  if (asmPanel === "toolbox") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderToolboxBrowser(panel, toolboxCatalogCache, toolboxDraft, {
      update(patch) {
        toolboxDraft = { ...toolboxDraft, ...patch };
        renderProps();
      },
      async insert(spec) {
        try {
          const res = await Solid.insertToolboxComponent({ spec, pos: { x: 0, y: 0, z: 0 }, hasPos: false, fixed: false });
          apply(res);
          vp.fit();
        } catch (err) {
          showToast(err, true);
        }
      },
      close() {
        closeAssemblyPanel(false);
      },
    });
    return true;
  }

  return false;
}

// ---- Drawing Canvas & PropertyManager Orchestration -----------------------

function ensureDrawingCanvas(): DrawingCanvas {
  if (drawingCanvas) return drawingCanvas;
  drawingCanvas = new DrawingCanvas($("#drawing-stage"), {
    onSelect(sel) {
      drwSelected = sel ? { kind: sel.kind, id: sel.id } : null;
      if (sel?.kind === "view" && drwTool === "select") {
        openEditDrawingViewPM(sel.id);
      } else if (sel?.kind === "bom" && drwTool === "select") {
        drwPanel = "bom";
        managerTab = "props";
        render();
      } else {
        renderTreePanel();
        renderBreadcrumbBar();
      }
    },
    onMoveView(viewId, pos) {
      void Solid.moveDrawingView(viewId, pos).then(apply).catch((err) => showToast(err, true));
    },
    onMoveBOM(bomId, pos) {
      void Solid.moveBOMTable(bomId, pos).then(apply).catch((err) => showToast(err, true));
    },
    onMoveBalloon(balloonId, anchor, elbow, textPos) {
      void Solid.moveBalloon(balloonId, anchor, elbow, textPos).then(apply).catch((err) => showToast(err, true));
    },
    onMoveAnnotation(kind, id, pos) {
      void Solid.moveDrawingAnnotation(kind, id, pos).then(apply).catch((err) => showToast(err, true));
    },
    onCreateProjectedView(parentViewId, dir, pos) {
      void Solid.addDrawingView({
        kind: "projected",
        parentViewId,
        projectedDir: dir,
        pos,
        showLabel: true,
      }).then((s) => {
        drwTool = "select";
        drwPanel = null;
        apply(s);
      }).catch((err) => showToast(err, true));
    },
    onCreateSectionLine(parentViewId, start, end) {
      const drw = snap?.drawing;
      const parentSum = drw?.views.find((v) => v.view.id === parentViewId);
      const parent = parentSum?.view;
      let offsetPos: Vec2 = { x: 260, y: 165 };
      let candidates: Vec2[] = [];
      if (drw) {
        const dx = end.x - start.x;
        const dy = end.y - start.y;
        const len = Math.hypot(dx, dy) || 1;
        // Perpendicular unit vector to the cutting line
        const nx = -dy / len;
        const ny = dx / len;
        const pb = parentSum?.projected;
        const pw = pb && pb.boundsMax.x > pb.boundsMin.x ? (pb.boundsMax.x - pb.boundsMin.x) : 75;
        const ph = pb && pb.boundsMax.y > pb.boundsMin.y ? (pb.boundsMax.y - pb.boundsMin.y) : 65;
        const estW = Math.max(56, Math.min(76, pw));
        const estH = Math.max(52, Math.min(68, ph));
        const stepX = (pw + estW) * 0.5 + 18;
        const stepY = (ph + estH) * 0.5 + 18;
        const base = parent?.pos ?? { x: drw.width * 0.35, y: drw.height * 0.6 };
        candidates = [
          { x: base.x + nx * stepX, y: base.y + ny * stepY },
          { x: base.x - nx * stepX, y: base.y - ny * stepY },
          { x: base.x + stepX, y: base.y },
          { x: base.x, y: base.y - stepY },
          { x: base.x - stepX, y: base.y },
          { x: base.x, y: base.y + stepY },
        ];
        offsetPos = findFreeSheetPos(drw, estW, estH, candidates[0], candidates, { reserveBomCorner: true });
      }
      const prevIds = new Set((drw?.views ?? []).map((v) => v.view.id));
      void Solid.addDrawingView({
        kind: "section",
        parentViewId,
        pos: offsetPos,
        sectionLine: {
          label: drwToolOpts.sectionLabel || "A",
          start,
          end,
          flipDir: drwToolOpts.sectionFlip,
        },
        showLabel: true,
      }).then(async (s) => {
        const settled = await deoverlapNewDrawingView(s, prevIds, candidates[0] ?? offsetPos, candidates);
        const nextChar = String.fromCharCode(((drwToolOpts.sectionLabel || "A").charCodeAt(0) - 65 + 1) % 26 + 65);
        drwToolOpts = { ...drwToolOpts, sectionLabel: nextChar };
        drwTool = "select";
        drwPanel = null;
        apply(settled);
      }).catch((err) => showToast(err, true));
    },
    onCreateDetailCircle(parentViewId, center, radius) {
      const drw = snap?.drawing;
      const parent = drw?.views.find((v) => v.view.id === parentViewId)?.view;
      const preferred = parent ? { x: parent.pos.x + 115, y: parent.pos.y - 60 } : { x: 300, y: 120 };
      const offsetPos = drw ? findFreeSheetPos(drw, 68, 68, preferred, [preferred], { reserveBomCorner: true }) : preferred;
      const baseScale = parent?.scale || drw?.scale || 1;
      const prevIds = new Set((drw?.views ?? []).map((v) => v.view.id));
      void Solid.addDrawingView({
        kind: "detail",
        parentViewId,
        scale: baseScale * (drwToolOpts.detailScale || 2),
        pos: offsetPos,
        detailCircle: {
          label: drwToolOpts.detailLabel || "B",
          center,
          radius: Math.max(4, radius),
        },
        showLabel: true,
      }).then(async (s) => {
        const settled = await deoverlapNewDrawingView(s, prevIds, preferred, [preferred]);
        drwTool = "select";
        drwPanel = null;
        apply(settled);
      }).catch((err) => showToast(err, true));
    },
    onCreateDimension(viewId, p1, p2, textPos, kind, circle) {
      const dim: DrawingDimension = {
        id: "",
        viewId,
        kind: kind || "linear",
        p1,
        p2,
        center: circle?.center,
        radius: circle?.radius,
        textPos,
        value: 0,
      };
      const repairId = drwToolOpts.repairId;
      const request = repairId ? Solid.reattachDrawingDimension(repairId, dim) : Solid.addDrawingDimension(dim);
      void request.then((next) => {
        if (repairId) {
          drwTool = "select";
          drwPanel = null;
          managerTab = "tree";
        }
        apply(next);
      }).catch((err) => showToast(err, true));
    },
    onCreateBalloon(viewId, anchor, elbow, textPos) {
      const nextNo = (snap?.drawing?.balloons.length ?? 0) + 1;
      const b: DrawingBalloon = {
        id: "",
        viewId,
        itemNo: nextNo,
        anchor,
        elbow,
        textPos,
        leaderKind: "arrow",
        style: "circle",
      };
      void Solid.addBalloon(b).then(apply).catch((err) => showToast(err, true));
    },
    onCreateNote(pos) {
      const n: DrawingNote = {
        id: "",
        pos,
        text: drwToolOpts.noteText || "技术要求：未注倒角 C1",
        fontSize: drwToolOpts.noteFontSize || 3.5,
      };
      void Solid.addDrawingNote(n).then((s) => {
        drwTool = "select";
        drwPanel = null;
        apply(s);
      }).catch((err) => showToast(err, true));
    },
    onCreateCentermark(viewId, center, radius) {
      void Solid.addCentermark(viewId, center, radius).then(apply).catch((err) => showToast(err, true));
    },
    onCreateGDT(viewId, anchor, pos) {
      void Solid.addDrawingGDT({
        id: "",
        viewId,
        characteristic: drwExtraDraft.gdtChar,
        diameterZone: drwExtraDraft.gdtDia,
        tolerance: drwExtraDraft.gdtTol,
        materialCondition: drwExtraDraft.gdtMod,
        datum1: drwExtraDraft.gdtD1,
        datum2: drwExtraDraft.gdtD2,
        datum3: drwExtraDraft.gdtD3,
        anchor,
        pos,
        hasLeader: true,
      }).then(apply).catch((err) => showToast(err, true));
    },
    onCreateDatum(viewId, anchor, pos) {
      void Solid.addDrawingDatum({
        id: "",
        viewId,
        label: drwExtraDraft.datumLabel,
        anchor,
        pos,
        filledTriangle: drwExtraDraft.datumFilled,
      }).then(apply).catch((err) => showToast(err, true));
    },
    onCreateSurfaceFinish(viewId, anchor, pos) {
      void Solid.addDrawingSurfaceFinish({
        id: "",
        viewId,
        kind: drwExtraDraft.sfKind,
        ra: drwExtraDraft.sfRa,
        method: drwExtraDraft.sfMethod,
        lay: drwExtraDraft.sfLay,
        anchor,
        pos,
        hasLeader: Math.hypot(pos.x - anchor.x, pos.y - anchor.y) > 2,
      }).then(apply).catch((err) => showToast(err, true));
    },
    onCreateWeld(viewId, anchor, pos) {
      const elbow = { x: pos.x - 20, y: pos.y };
      void Solid.addDrawingWeld({
        id: "",
        viewId,
        weldType: drwExtraDraft.weldType,
        side: drwExtraDraft.weldSide,
        size: drwExtraDraft.weldSize,
        length: drwExtraDraft.weldLength,
        allAround: drwExtraDraft.weldAllAround,
        fieldWeld: drwExtraDraft.weldField,
        tailNote: drwExtraDraft.weldTail,
        anchor,
        elbow,
        pos,
      }).then(apply).catch((err) => showToast(err, true));
    },
    onCreateHoleCallout(viewId, anchor, textPos) {
      void Solid.addDrawingHoleCallout({
        id: "",
        viewId,
        center: anchor,
        radius: 0,
        anchor,
        elbow: { x: textPos.x - 4, y: textPos.y },
        textPos,
        diameter: 0,
      }).then(apply).catch((err) => showToast(err, true));
    },
    onCreateCenterline(viewId, p1, p2) {
      void Solid.addDrawingCenterline({
        id: "",
        viewId,
        p1,
        p2,
      }).then(apply).catch((err) => showToast(err, true));
    },
    onCreateHoleTable(viewId, origin, pos) {
      void Solid.addDrawingHoleTable(viewId, origin, pos, drwExtraDraft.holeTablePrefix || "A").then((s) => {
        drwTool = "select";
        drwPanel = null;
        apply(s);
      }).catch((err) => showToast(err, true));
    },
    onCreateRevisionTable(pos) {
      void Solid.addDrawingRevisionTable(pos).then((s) => {
        drwTool = "select";
        drwPanel = null;
        apply(s);
      }).catch((err) => showToast(err, true));
    },
    // W2-E: interactive 2-point callbacks for Auxiliary View, Chamfer Dim & Ordinate Dim
    onCreateAuxiliaryView(parentViewId, start, end) {
      void Solid.addAuxiliaryView(parentViewId, { label: "", start, end }, { x: 0, y: 0 }, 0).then((s) => {
        drwTool = "select";
        drwPanel = null;
        apply(s);
      }).catch((err) => showToast(err, true));
    },
    onCreateChamferDim(viewId, p1, p2) {
      const tp = { x: Math.max(p1.x, p2.x) + 12, y: Math.max(p1.y, p2.y) + 10 };
      void Solid.addDrawingChamferDim({ id: "", viewId, p1, p2, textPos: tp, format: "dxa" }).then(apply).catch((err) => showToast(err, true));
    },
    onCreateOrdinateDim(viewId, origin, pt) {
      const axis = Math.abs(pt.y - origin.y) > Math.abs(pt.x - origin.x) ? "vertical" : "horizontal";
      void Solid.addDrawingOrdinateDim({ id: "", viewId, axis, origin, points: [pt], precision: 2 }).then(apply).catch((err) => showToast(err, true));
    },
    onCursorSheet(pos) {
      cursorSheet = pos;
      updateCursorStatusOnly();
    },
  });
  return drawingCanvas;
}

function openEditDrawingViewPM(viewId: string) {
  const vs = snap?.drawing?.views.find((x) => x.view.id === viewId);
  if (!vs) return;
  const v = vs.view;
  drwSelected = { kind: "view", id: viewId };
  drawingCanvas?.setSelected("view", viewId);
  drwViewDraft = {
    mode: "edit",
    editViewId: v.id,
    sourceDocId: v.sourceDocId || "",
    orientation: v.orientation || "front",
    scale: v.scale || 0,
    displayStyle: v.displayStyle || "hlr",
    exploded: !!v.exploded,
    includeIso: false,
    showLabel: v.showLabel,
    posX: v.pos.x,
    posY: v.pos.y,
  };
  drwPanel = "editView";
  managerTab = "props";
  render();
}

interface FreeSheetPosOpts {
  excludeViewId?: string;
  reserveBomCorner?: boolean;
  viewPad?: number;
}

function findFreeSheetPos(
  drw: NonNullable<Snapshot["drawing"]>,
  estW: number,
  estH: number,
  preferredPos?: Vec2,
  extraCandidates?: Vec2[],
  opts?: FreeSheetPosOpts,
): Vec2 {
  type Rect = { x0: number; y0: number; x1: number; y1: number; weight: number };
  const occupied: Rect[] = [];
  const viewPad = opts?.viewPad ?? 12;

  // GB/ISO Title Block bottom-right protected zone
  occupied.push({
    x0: drw.width - 196,
    y0: 0,
    x1: drw.width,
    y1: 76,
    weight: 20,
  });

  // Existing views (actual projected bounds + label/balloon padding)
  for (const vs of drw.views) {
    if (opts?.excludeViewId && vs.view.id === opts.excludeViewId) continue;
    const bmin = vs.projected?.boundsMin;
    const bmax = vs.projected?.boundsMax;
    const valid = bmin && bmax && bmax.x > bmin.x + 1 && bmax.y > bmin.y + 1;
    const x0 = (valid ? bmin.x : vs.view.pos.x - 42) - viewPad;
    const x1 = (valid ? bmax.x : vs.view.pos.x + 42) + viewPad;
    const y0 = (valid ? bmin.y : vs.view.pos.y - 34) - (viewPad + 2);
    const y1 = (valid ? bmax.y : vs.view.pos.y + 34) + viewPad;
    occupied.push({ x0, y0, x1, y1, weight: 1 });
  }

  // Existing BOM tables (top-left anchor)
  for (const bom of drw.bomTables) {
    const bw = 160;
    const bh = 12 + Math.max(2, bom.rows.length) * 7.5;
    occupied.push({
      x0: bom.pos.x - 6,
      y0: bom.pos.y - bh - 6,
      x1: bom.pos.x + bw + 6,
      y1: bom.pos.y + 6,
      weight: 5,
    });
  }

  // Soft-preference reserve for the standard GB top-right BOM corner when placing views
  const bomReserve: Rect | null =
    opts?.reserveBomCorner && drw.bomTables.length === 0
      ? { x0: drw.width - 188, y0: drw.height - 58, x1: drw.width, y1: drw.height, weight: 2 }
      : null;

  const minX = Math.min(drw.width * 0.5, 32 + estW * 0.5);
  const maxX = Math.max(minX, drw.width - 16 - estW * 0.5);
  const minY = Math.min(drw.height * 0.5, 20 + estH * 0.5);
  const maxY = Math.max(minY, drw.height - 16 - estH * 0.5);

  const clamp = (p: Vec2): Vec2 => ({
    x: Math.round(Math.max(minX, Math.min(maxX, p.x))),
    y: Math.round(Math.max(minY, Math.min(maxY, p.y))),
  });

  const rectOverlap = (p: Vec2, r: Rect): number => {
    const ox = Math.min(p.x + estW * 0.5, r.x1) - Math.max(p.x - estW * 0.5, r.x0);
    const oy = Math.min(p.y + estH * 0.5, r.y1) - Math.max(p.y - estH * 0.5, r.y0);
    return ox > 0 && oy > 0 ? ox * oy * r.weight : 0;
  };

  const hardPenalty = (p: Vec2): number => {
    let pen = 0;
    for (const r of occupied) pen += rectOverlap(p, r);
    return pen;
  };

  const softPenalty = (p: Vec2): number => (bomReserve ? rectOverlap(p, bomReserve) : 0);

  // 1. Check caller-supplied preferred slots first (zero hard + zero soft wins immediately)
  for (const raw of extraCandidates ?? []) {
    const c = clamp(raw);
    if (hardPenalty(c) === 0 && softPenalty(c) === 0) return c;
  }

  // 2. Scan sheet grid: prefer zero-hard & zero-soft, then zero-hard, then min weighted overlap
  const target = clamp(preferredPos ?? { x: drw.width * 0.65, y: drw.height * 0.48 });
  const step = 8;
  let bestIdeal: Vec2 | null = null;
  let bestIdealDist = Infinity;
  let bestFree: Vec2 | null = null;
  let bestFreeScore = Infinity;
  let bestFallback: Vec2 = target;
  let bestFallbackScore = Infinity;

  for (let y = maxY; y >= minY; y -= step) {
    for (let x = minX; x <= maxX; x += step) {
      const c = { x: Math.round(x), y: Math.round(y) };
      const hp = hardPenalty(c);
      const sp = softPenalty(c);
      const dist = Math.hypot(c.x - target.x, c.y - target.y);
      if (hp === 0 && sp === 0) {
        if (dist < bestIdealDist) {
          bestIdealDist = dist;
          bestIdeal = c;
        }
      } else if (hp === 0) {
        const s = sp + dist * 0.5;
        if (s < bestFreeScore) {
          bestFreeScore = s;
          bestFree = c;
        }
      } else {
        const s = hp * 10 + sp + dist * 0.5;
        if (s < bestFallbackScore) {
          bestFallbackScore = s;
          bestFallback = c;
        }
      }
    }
  }

  return bestIdeal ?? bestFree ?? bestFallback;
}

/**
 * Post-projection exact clamp & de-overlap: inspects the kernel's actual
 * projected bbox of the newly created view and, if it clips the inner sheet
 * border or overlaps any existing view/BOM/Title Block, issues one exact
 * MoveDrawingView to guarantee zero overlap and clean border clearance.
 */
async function deoverlapNewDrawingView(
  res: Snapshot,
  prevViewIds: Set<string>,
  preferredPos?: Vec2,
  extraCandidates?: Vec2[],
): Promise<Snapshot> {
  const drw = res.drawing;
  if (!drw) return res;
  const newVs = drw.views.find((vs) => !prevViewIds.has(vs.view.id));
  if (!newVs) return res;
  const bmin = newVs.projected?.boundsMin;
  const bmax = newVs.projected?.boundsMax;
  if (!bmin || !bmax || bmax.x <= bmin.x + 1 || bmax.y <= bmin.y + 1) return res;

  const actualW = bmax.x - bmin.x;
  const actualH = bmax.y - bmin.y;
  const curCx = (bmin.x + bmax.x) * 0.5;
  const curCy = (bmin.y + bmax.y) * 0.5;
  const offX = curCx - newVs.view.pos.x;
  const offY = curCy - newVs.view.pos.y;

  const outOfBorder =
    bmin.x < 31 || bmax.x > drw.width - 15 || bmin.y < 19 || bmax.y > drw.height - 15;
  const hitsTitleBlock = bmax.x > drw.width - 196 && bmin.y < 76;
  const hitsBomCorner = drw.bomTables.length === 0 && bmax.x > drw.width - 188 && bmax.y > drw.height - 58;

  let hitsOther = false;
  for (const other of drw.views) {
    if (other.view.id === newVs.view.id) continue;
    const obmin = other.projected?.boundsMin;
    const obmax = other.projected?.boundsMax;
    if (!obmin || !obmax || obmax.x <= obmin.x + 1) continue;
    const ox = Math.min(bmax.x, obmax.x + 12) - Math.max(bmin.x, obmin.x - 12);
    const oy = Math.min(bmax.y, obmax.y + 12) - Math.max(bmin.y, obmin.y - 14);
    if (ox > 0 && oy > 0) {
      hitsOther = true;
      break;
    }
  }
  if (!hitsOther) {
    for (const bom of drw.bomTables) {
      const bh = 12 + Math.max(2, bom.rows.length) * 7.5;
      const ox = Math.min(bmax.x, bom.pos.x + 166) - Math.max(bmin.x, bom.pos.x - 6);
      const oy = Math.min(bmax.y, bom.pos.y + 6) - Math.max(bmin.y, bom.pos.y - bh - 6);
      if (ox > 0 && oy > 0) {
        hitsOther = true;
        break;
      }
    }
  }

  if (!outOfBorder && !hitsTitleBlock && !hitsOther && !hitsBomCorner) {
    return res;
  }

  const targetCenter = findFreeSheetPos(
    drw,
    actualW,
    actualH,
    preferredPos ?? { x: curCx, y: curCy },
    extraCandidates,
    { excludeViewId: newVs.view.id, reserveBomCorner: true, viewPad: 12 },
  );
  const nextPos: Vec2 = {
    x: Math.round(targetCenter.x - offX),
    y: Math.round(targetCenter.y - offY),
  };
  if (Math.hypot(nextPos.x - newVs.view.pos.x, nextPos.y - newVs.view.pos.y) < 1) {
    return res;
  }
  try {
    return await Solid.moveDrawingView(newVs.view.id, nextPos);
  } catch {
    return res;
  }
}

function renderDrawingViewPaletteInto(body: HTMLElement) {
  if (!snap) return;
  const openModels = (snap.tabs ?? []).filter((t) => t.kind === "part" || t.kind === "assembly");
  if (!drwPaletteSourceId || !openModels.some((m) => m.id === drwPaletteSourceId)) {
    drwPaletteSourceId = openModels.find((m) => m.kind === "assembly")?.id ?? openModels[0]?.id ?? "";
  }
  renderViewPalette(body, openModels, drwPaletteSourceId, {
    selectSource(docId) {
      drwPaletteSourceId = docId;
      render();
    },
    async refresh() {
      try {
        apply(await Solid.stateFor(lastBodyRev));
      } catch (err) {
        showToast(err, true);
      }
    },
    async placeView(orientation, exploded) {
      const src = openModels.find((m) => m.id === drwPaletteSourceId);
      if (!src || !snap?.drawing) return;
      const drw = snap.drawing;
      const scale = exploded ? Number(((drw.scale || 1) * 0.6).toFixed(2)) : 0;
      const estW = exploded ? 86 : 78;
      const estH = exploded ? 62 : 60;
      const preferred = exploded
        ? { x: drw.width * 0.56, y: drw.height * 0.45 }
        : { x: drw.width * 0.62, y: drw.height * 0.5 };
      const pos = findFreeSheetPos(drw, estW, estH, preferred, undefined, { reserveBomCorner: true });
      const prevIds = new Set(drw.views.map((v) => v.view.id));
      try {
        const created = await Solid.addDrawingView({
          kind: orientation === "iso" ? "iso" : "model",
          sourceKind: src.kind === "assembly" ? "assembly" : "part",
          sourceDocId: src.id,
          orientation,
          scale,
          displayStyle: orientation === "iso" ? "shadedEdges" : "hlr",
          exploded,
          pos,
          showLabel: true,
        });
        apply(await deoverlapNewDrawingView(created, prevIds, preferred));
      } catch (err) {
        showToast(err, true);
      }
    },
    async placeStandard3Views() {
      if (!drwPaletteSourceId) return;
      try {
        apply(await Solid.createStandard3Views(drwPaletteSourceId, true));
      } catch (err) {
        showToast(err, true);
      }
    },
  });
}

async function handleDrawingCommand(id: string, repairId?: string) {
  if (!snap?.drawing) {
    if (id.startsWith("drw:export")) {
      showToast("请先切换到工程图文档", true);
    }
    return;
  }
  const drw = snap.drawing;
  const openModels = (snap.tabs ?? []).filter((t) => t.kind === "part" || t.kind === "assembly");
  const defaultSrc = drwPaletteSourceId || openModels.find((m) => m.kind === "assembly")?.id || openModels[0]?.id || "";

  if (id === "drw:fit") {
    drawingCanvas?.zoomToFit();
    return;
  }
  if (id === "drw:exportBook" || id === "drw:exportPdf" || id === "drw:exportSvg" || id === "drw:exportDxf") {
    await Solid.exportDrawingFile(id === "drw:exportBook" ? "pdf-all" : id.slice("drw:export".length).toLowerCase());
    apply(await Solid.stateFor(lastBodyRev));
    return;
  }
  if (id === "drw:addSheet") {
    const nextIdx = drw.sheets.length + 1;
    apply(await Solid.addDrawingSheet(`图纸${nextIdx}`, drw.paperSize || "A3", drw.orientation || "landscape", drw.scale || 1));
    return;
  }
  if (id === "drw:sheetProps" || id === "drw:editTitleBlock") {
    drwTool = "select";
    drwPanel = "sheetFormat";
    managerTab = "props";
    render();
    return;
  }
  if (id === "drw:standard3") {
    drwTool = "select";
    drwViewDraft = {
      ...drwViewDraft,
      mode: "standard3",
      sourceDocId: defaultSrc,
      includeIso: true,
    };
    drwPanel = "standard3";
    managerTab = "props";
    render();
    return;
  }
  if (id === "drw:modelView") {
    drwTool = "select";
    const freePos = findFreeSheetPos(drw, 82, 64, { x: drw.width * 0.35, y: drw.height * 0.58 }, undefined, { reserveBomCorner: true });
    drwViewDraft = {
      ...drwViewDraft,
      mode: "create",
      editViewId: undefined,
      sourceDocId: defaultSrc,
      posX: Math.round(freePos.x),
      posY: Math.round(freePos.y),
    };
    drwPanel = "modelView";
    managerTab = "props";
    render();
    return;
  }
  if (id === "drw:bom") {
    drwTool = "select";
    drwPanel = "bom";
    managerTab = "props";
    render();
    return;
  }

  if (id === "drw:autoCenterline") {
    apply(await Solid.autoDrawingCenterlines(drwSelected?.kind === "view" ? drwSelected.id : ""));
    return;
  }
  if (id === "drw:cutListTable") { // W3-A: Weldments Cut List Table
    try {
      const vid = drwSelected?.kind === "view" ? drwSelected.id : (snap?.drawing?.views[0]?.view.id ?? "");
      apply(await Solid.addDrawingCutListTable(vid, { x: 0, y: 0 }));
    } catch (err) {
      showToast(err, true);
    }
    return;
  }
  const extraTools: Record<string, typeof drwExtraTool> = {
    "drw:gdt": "gdt",
    "drw:datum": "datum",
    "drw:surfaceFinish": "surfaceFinish",
    "drw:weld": "weld",
    "drw:holeCallout": "holeCallout",
    "drw:centerline": "centerline",
    "drw:holeTable": "holeTable",
    "drw:revisionTable": "revisionTable",
  };
  if (extraTools[id]) {
    drwExtraTool = extraTools[id]!;
    drwTool = drwExtraTool;
    drwPanel = "extraTool";
    managerTab = "props";
    render();
    return;
  }

  // W2-E: Advanced Drawing Views & Detailing commands
  const viewsExtMap: Record<string, { tool: DrawingViewsExtTool; canvas?: DrawingTool }> = {
    "drw:auxiliary": { tool: "auxiliary", canvas: "auxiliaryView" },
    "drw:sectionOffset": { tool: "sectionOffset" },
    "drw:sectionHalf": { tool: "sectionHalf" },
    "drw:sectionAligned": { tool: "sectionAligned" },
    "drw:breakView": { tool: "breakView" },
    "drw:brokenOut": { tool: "brokenOut" },
    "drw:cropView": { tool: "cropView" },
    "drw:altPos": { tool: "altPos" },
    "drw:tangentEdges": { tool: "tangentEdges" },
    "drw:areaHatch": { tool: "areaHatch" },
    "drw:ordinateDim": { tool: "ordinateDim", canvas: "ordinateDim" },
    "drw:chamferDim": { tool: "chamferDim", canvas: "chamferDim" },
    "drw:importModelItems": { tool: "importModelItems" },
  };
  if (viewsExtMap[id]) {
    drwViewsExtTool = viewsExtMap[id]!.tool;
    drwTool = viewsExtMap[id]!.canvas ?? "select";
    drwPanel = "viewsExt";
    managerTab = "props";
    render();
    return;
  }

  const toolMap: Record<string, { canvasTool: DrawingTool; pmTool: DrawingToolPMOptions["tool"] }> = {
    "drw:projected": { canvasTool: "projectedView", pmTool: "projectedView" },
    "drw:section": { canvasTool: "sectionLine", pmTool: "sectionLine" },
    "drw:detail": { canvasTool: "detailCircle", pmTool: "detailCircle" },
    "drw:dimension": { canvasTool: "dimension", pmTool: "dimension" },
    "drw:balloon": { canvasTool: "balloon", pmTool: "balloon" },
    "drw:autoBalloon": { canvasTool: "select", pmTool: "autoBalloon" },
    "drw:note": { canvasTool: "note", pmTool: "note" },
    "drw:centermark": { canvasTool: "centermark", pmTool: "centermark" },
  };
  const mapped = toolMap[id];
  if (mapped) {
    drwTool = mapped.canvasTool;
    const defaultTargetViewId =
      mapped.pmTool === "centermark"
        ? ""
        : drwSelected?.kind === "view"
          ? drwSelected.id
          : (drw.views[0]?.view.id ?? "");
    drwToolOpts = {
      ...drwToolOpts,
      tool: mapped.pmTool,
      repairId,
      targetViewId: defaultTargetViewId,
    };
    drwPanel = "tool";
    managerTab = "props";
    render();
  }
}

function renderDrawingPropsPanel(panel: HTMLElement, drw: NonNullable<Snapshot["drawing"]>): boolean {
  if (drwPanel === "sheetFormat") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderSheetFormatPM(panel, drw, {
      async apply(input: DrawingSheetInput) {
        try {
          const res = await Solid.updateDrawingSheet(input);
          drwPanel = null;
          managerTab = "tree";
          apply(res);
          requestAnimationFrame(() => drawingCanvas?.zoomToFit());
        } catch (err) {
          showToast(err, true);
        }
      },
      close() {
        drwPanel = null;
        managerTab = "tree";
        render();
      },
    });
    return true;
  }

  if (drwPanel === "standard3" || drwPanel === "modelView" || drwPanel === "editView") {
    managerTab = "props";
    renderManagerTabsOnly();
    const openModels = (snap?.tabs ?? []).filter((t) => t.kind === "part" || t.kind === "assembly");
    renderDrawingViewPM(panel, openModels, drwViewDraft, {
      update(patch) {
        drwViewDraft = { ...drwViewDraft, ...patch };
        renderProps();
      },
      async commit() {
        try {
          if (drwViewDraft.mode === "standard3") {
            apply(await Solid.createStandard3Views(drwViewDraft.sourceDocId, drwViewDraft.includeIso));
          } else if (drwViewDraft.mode === "edit" && drwViewDraft.editViewId) {
            const existing = drw.views.find((x) => x.view.id === drwViewDraft.editViewId)?.view;
            const srcKind = existing?.sourceKind === "assembly" ? "assembly" : "part";
            apply(await Solid.updateDrawingView(drwViewDraft.editViewId, makeDrawingViewInput(drwViewDraft, srcKind)));
          } else {
            const src = openModels.find((m) => m.id === drwViewDraft.sourceDocId);
            const srcKind = src?.kind === "assembly" ? "assembly" : "part";
            const prevIds = new Set(drw.views.map((v) => v.view.id));
            const created = await Solid.addDrawingView(makeDrawingViewInput(drwViewDraft, srcKind));
            apply(await deoverlapNewDrawingView(created, prevIds, { x: drwViewDraft.posX, y: drwViewDraft.posY }));
          }
          drwPanel = null;
          managerTab = "tree";
          render();
        } catch (err) {
          showToast(err, true);
        }
      },
      async deleteView(viewId) {
        try {
          drwPanel = null;
          drwSelected = null;
          managerTab = "tree";
          apply(await Solid.deleteDrawingView(viewId));
        } catch (err) {
          showToast(err, true);
        }
      },
      close() {
        drwPanel = null;
        managerTab = "tree";
        render();
      },
    });
    return true;
  }

  if (drwPanel === "bom") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderBOMPM(panel, drw, drwSelected?.kind === "view" ? drwSelected.id : "", {
      async insertBOM(viewId) {
        try {
          const bomW = 160;
          const bomH = 42;
          const pref = { x: drw.width - 100, y: drw.height - 36 };
          const center = findFreeSheetPos(drw, bomW, bomH, pref, [pref], { reserveBomCorner: false, viewPad: 8 });
          const pos = {
            x: Math.round(center.x - bomW * 0.5),
            y: Math.round(center.y + bomH * 0.5),
          };
          apply(await Solid.addBOMTable(viewId, pos));
        } catch (err) {
          showToast(err, true);
        }
      },
      async updateCell(bomId, partName, description) {
        try {
          apply(await Solid.updateBOMCell(bomId, partName, description));
        } catch (err) {
          showToast(err, true);
        }
      },
      async deleteBOM(bomId) {
        try {
          apply(await Solid.deleteBOMTable(bomId));
        } catch (err) {
          showToast(err, true);
        }
      },
      close() {
        drwPanel = null;
        managerTab = "tree";
        render();
      },
    });
    return true;
  }

  if (drwPanel === "tool") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderDrawingToolPM(panel, drw, drwToolOpts, {
      update(patch) {
        drwToolOpts = { ...drwToolOpts, ...patch };
        renderProps();
      },
      async runAutoBalloon(viewId) {
        try {
          apply(await Solid.autoBalloon(viewId));
        } catch (err) {
          showToast(err, true);
        }
      },
      async runAutoCentermarks(viewId) {
        try {
          apply(await Solid.autoCentermarks(viewId));
        } catch (err) {
          showToast(err, true);
        }
      },
      async addQuickNote(text, fontSize) {
        try {
          apply(await Solid.addDrawingNote({
            id: "",
            pos: { x: 40, y: 45 },
            text,
            fontSize,
          }));
        } catch (err) {
          showToast(err, true);
        }
      },
      close() {
        drwTool = "select";
        drwPanel = null;
        managerTab = "tree";
        render();
      },
    });
    return true;
  }

  if (drwPanel === "extraTool") {
    managerTab = "props";
    renderManagerTabsOnly();
    renderDrawingExtraToolProps(panel, drw, drwExtraTool, drwExtraDraft, {
      update(patch) {
        drwExtraDraft = { ...drwExtraDraft, ...patch };
      },
      close() {
        drwTool = "select";
        drwPanel = null;
        managerTab = "tree";
        render();
      },
      async runAutoCenterlines(viewId) {
        try {
          apply(await Solid.autoDrawingCenterlines(viewId));
        } catch (err) {
          showToast(err, true);
        }
      },
      async quickInsertHoleTable(viewId) {
        try {
          apply(await Solid.addDrawingHoleTable(viewId, { x: 0, y: 0 }, { x: 0, y: 0 }, drwExtraDraft.holeTablePrefix || "A"));
          drwTool = "select";
          drwPanel = null;
        } catch (err) {
          showToast(err, true);
        }
      },
      async quickInsertRevisionTable() {
        try {
          apply(await Solid.addDrawingRevisionTable({ x: 0, y: 0 }));
        } catch (err) {
          showToast(err, true);
        }
      },
      async addRevisionRow(tableId, zone, rev, description, approved) {
        try {
          apply(await Solid.addDrawingRevisionRow(tableId, { zone, rev, description, date: "", approved }));
        } catch (err) {
          showToast(err, true);
        }
      },
    });
    return true;
  }

  // W2-E: Advanced Drawing Views & Detailing PropertyManager
  if (drwPanel === "viewsExt") {
    managerTab = "props";
    renderManagerTabsOnly();
    const selVid = drwSelected?.kind === "view" ? drwSelected.id : (drw.views[0]?.view.id ?? "");
    renderDrawingViewsExtPM(panel, drw, drwViewsExtTool, selVid, {
      close() {
        drwTool = "select";
        drwPanel = null;
        managerTab = "tree";
        render();
      },
      async addAuxiliary(parentViewId, label, start, end, flip, scale) {
        try {
          apply(await Solid.addAuxiliaryView(parentViewId, { label, start, end, flip }, { x: 0, y: 0 }, scale));
          drwTool = "select";
          drwPanel = null;
        } catch (err) {
          showToast(err, true);
        }
      },
      async addExtSection(parentViewId, mode, label, pts, flip) {
        try {
          if (pts.length < 2) throw new Error("请至少输入 2 个剖切顶点");
          const parent = drw.views.find((v) => v.view.id === parentViewId)?.view;
          const pos = { x: (parent?.pos.x ?? 120) + 110, y: parent?.pos.y ?? 160 };
          apply(await Solid.addDrawingView({
            kind: "section",
            parentViewId,
            pos,
            sectionLine: { label, start: pts[0]!, end: pts[pts.length - 1]!, flipDir: flip, mode, points: pts },
            showLabel: true,
          }));
          drwPanel = null;
        } catch (err) {
          showToast(err, true);
        }
      },
      async setBreak(viewId, style, gap, axis, from, to) {
        try {
          apply(await Solid.setDrawingViewBreak(viewId, { style, gap, cuts: [{ axis, from, to }] }));
        } catch (err) {
          showToast(err, true);
        }
      },
      async clearBreak(viewId) {
        try {
          apply(await Solid.clearDrawingViewBreak(viewId));
        } catch (err) {
          showToast(err, true);
        }
      },
      async addBrokenOut(viewId, depth, spline, pts) {
        try {
          apply(await Solid.addBrokenOutSection(viewId, { id: "", depth, spline, points: pts }));
        } catch (err) {
          showToast(err, true);
        }
      },
      async removeBrokenOut(viewId) {
        try {
          apply(await Solid.removeBrokenOutSection(viewId, ""));
        } catch (err) {
          showToast(err, true);
        }
      },
      async setCrop(viewId, shape, cx, cy, radius, pts) {
        try {
          apply(await Solid.setDrawingViewCrop(viewId, { shape, center: { x: cx, y: cy }, radius, points: pts }));
        } catch (err) {
          showToast(err, true);
        }
      },
      async clearCrop(viewId) {
        try {
          apply(await Solid.clearDrawingViewCrop(viewId));
        } catch (err) {
          showToast(err, true);
        }
      },
      async addAltPos(viewId, name, dx, dy, dz, rotDeg, exploded) {
        try {
          apply(await Solid.addAlternatePositionView(viewId, {
            id: "",
            name,
            offset: { x: dx, y: dy, z: dz },
            rotAxis: { x: 0, y: 0, z: 1 },
            rotDeg,
            exploded,
          }));
        } catch (err) {
          showToast(err, true);
        }
      },
      async removeAltPos(viewId) {
        try {
          apply(await Solid.removeAlternatePositionView(viewId, ""));
        } catch (err) {
          showToast(err, true);
        }
      },
      async setTangentEdges(viewId, mode) {
        try {
          apply(await Solid.setDrawingViewTangentEdges(viewId, mode));
        } catch (err) {
          showToast(err, true);
        }
      },
      async addHatch(viewId, pattern, scale, angle, color, pts) {
        try {
          apply(await Solid.addDrawingHatch({
            id: "",
            viewId,
            boundary: pts.length >= 3 ? [pts] : [],
            pattern,
            scale,
            angle,
            color,
          }));
        } catch (err) {
          showToast(err, true);
        }
      },
      async deleteHatch(id) {
        try {
          apply(await Solid.deleteDrawingHatch(id));
        } catch (err) {
          showToast(err, true);
        }
      },
      async addOrdinate(viewId, axis, origin, pts, precision) {
        try {
          apply(await Solid.addDrawingOrdinateDim({ id: "", viewId, axis, origin, points: pts, precision }));
        } catch (err) {
          showToast(err, true);
        }
      },
      async deleteOrdinate(id) {
        try {
          apply(await Solid.deleteDrawingOrdinateDim(id));
        } catch (err) {
          showToast(err, true);
        }
      },
      async addChamfer(viewId, p1, p2, textPos, distance, angle, format) {
        try {
          apply(await Solid.addDrawingChamferDim({ id: "", viewId, p1, p2, textPos, distance, angle, format }));
        } catch (err) {
          showToast(err, true);
        }
      },
      async deleteChamfer(id) {
        try {
          apply(await Solid.deleteDrawingChamferDim(id));
        } catch (err) {
          showToast(err, true);
        }
      },
      async importModelItems(viewId) {
        try {
          apply(await Solid.importModelItems(viewId));
          drwPanel = null;
        } catch (err) {
          showToast(err, true);
        }
      },
    });
    return true;
  }

  return false;
}

async function handleDimXpertCommand(id: string) {
  if (!snap || snap.docType !== "part") {
    showToast("DimXpert 仅适用于零件文档", true);
    return;
  }
  const dx = snap.dimXpert;
  if (id === "dimxpert:status") {
    const showAnn = dx ? dx.showAnnotations : true;
    const nextStatus = !(dx?.showToleranceStatus ?? false);
    apply(await Solid.setDimXpertDisplay(showAnn, nextStatus));
    return;
  }
  if (id === "dimxpert:toggle") {
    const nextAnn = !(dx?.showAnnotations ?? true);
    const showStatus = dx?.showToleranceStatus ?? false;
    apply(await Solid.setDimXpertDisplay(nextAnn, showStatus));
    return;
  }
  if (id === "dimxpert:auto" || id === "dimxpert:size" || id === "dimxpert:location" || id === "dimxpert:datum" || id === "dimxpert:gdt") {
    dimXpertMode = id;
    dimXpertEditItem = undefined;
    managerTab = "props";
    render();
  }
}

// Sheet Metal PropertyManager lifecycle helpers
function openSheetMetalPM(kind: SheetMetalCommandKind) {
  if (!snap) return;
  const edges = vpSelection
    .filter((i) => i.kind === "edge" && i.edgeRef)
    .map((i) => edgeRefWithTopo(i.edgeRef!, i.topoId));
  const faces = vpSelection
    .filter((i) => i.kind === "face" && i.faceRef)
    .map((i) => ({ ...i.faceRef!, topoId: i.topoId }));
  draft = null;
  evalPanel = null;
  smDraft = defaultSheetMetalDraft(kind, snap, edges, faces);
  managerTab = "props";
  render();
}

async function commitSheetMetalDraft() {
  if (!smDraft || !snap) return;
  const d = smDraft;
  try {
    let next: Snapshot;
    switch (d.kind) {
      case "params":
        next = await Solid.updateSheetMetalParams(buildSheetMetalParamsFromDraft(d, snap.sheetMetal?.params));
        break;
      case "baseFlange":
        next = await Solid.baseFlange({
          editId: d.editId,
          sketchId: d.sketchId,
          thickness: d.thickness,
          bendRadius: d.bendRadius,
          kFactor: d.kFactor,
          bendAllowanceMode: d.bendAllowanceMode,
          bendAllowanceValue: d.bendAllowanceValue,
          bendDeductionValue: d.bendDeductionValue,
          autoRelief: d.autoRelief,
          reliefRatio: d.reliefRatio,
          reverse: d.reverseDir,
        });
        break;
      case "edgeFlange":
        next = await Solid.edgeFlange({
          editId: d.editId,
          edges: d.edges,
          angleDeg: d.angleDeg,
          length: d.length,
          bendRadius: d.bendRadius,
          useDefaultRad: d.useDefaultRad,
          position: d.position,
          miterGap: d.miterGap,
          offset: d.offset,
          reverseDir: d.reverseDir,
        });
        break;
      case "miterFlange":
        next = await Solid.miterFlange({
          editId: d.editId,
          sketchId: d.sketchId,
          edges: d.edges,
          bendRadius: d.bendRadius,
          useDefaultRad: d.useDefaultRad,
          miterGap: d.miterGap,
          position: d.position,
          reverseDir: d.reverseDir,
        });
        break;
      case "hem":
        next = await Solid.hem({
          editId: d.editId,
          edges: d.edges,
          hemType: d.hemType,
          length: d.length,
          gap: d.gap,
          bendRadius: d.bendRadius,
          angleDeg: d.angleDeg,
          reverseDir: d.reverseDir,
        });
        break;
      case "jog":
        next = await Solid.jog({
          editId: d.editId,
          sketchId: d.sketchId,
          fixedFace: d.fixedFace,
          offset: d.offset,
          angleDeg: d.angleDeg,
          bendRadius: d.bendRadius,
          useDefaultRad: d.useDefaultRad,
          reverseDir: d.reverseDir,
        });
        break;
      case "sketchedBend":
        next = await Solid.sketchedBend({
          editId: d.editId,
          sketchId: d.sketchId,
          fixedFace: d.fixedFace,
          angleDeg: d.angleDeg,
          bendRadius: d.bendRadius,
          useDefaultRad: d.useDefaultRad,
          position: d.position,
          reverseDir: d.reverseDir,
        });
        break;
      case "closedCorner":
        next = await Solid.closedCorner({
          editId: d.editId,
          faces: d.faces,
          cornerType: d.cornerType,
          cornerGap: d.cornerGap,
        });
        break;
      case "vent":
        next = await Solid.vent({
          editId: d.editId,
          sketchId: d.sketchId,
          faces: d.faces,
          ribWidth: d.ribWidth,
          sparWidth: d.sparWidth,
          ribCount: d.ribCount,
          sparCount: d.sparCount,
        });
        break;
      case "unfold":
        next = await Solid.unfold({
          editId: d.editId,
          fixedFace: d.fixedFace,
          bendIds: d.bendIds,
          allBends: d.allBends,
        });
        break;
      case "fold":
        next = await Solid.fold({
          editId: d.editId,
          fixedFace: d.fixedFace,
          bendIds: d.bendIds,
          allBends: d.allBends,
        });
        break;
      default:
        return;
    }
    smDraft = null;
    managerTab = "tree";
    apply(next);
  } catch (err) {
    showToast(err, true);
  }
}

// W3-A: Weldments PropertyManager lifecycle helpers
async function openWeldmentPM(kind: WeldmentCommandKind) {
  if (!snap) return;
  if (weldmentCatalogCache.length === 0) {
    try { weldmentCatalogCache = await Solid.getWeldmentProfiles(); } catch { /* fallback */ }
  }
  const faces = vpSelection
    .filter((i) => i.kind === "face" && i.faceRef)
    .map((i) => ({ ...i.faceRef!, topoId: i.topoId }));
  draft = null;
  smDraft = null;
  evalPanel = null;
  wmDraft = defaultWeldmentDraft(kind, snap, faces);
  managerTab = "props";
  render();
}

async function commitWeldmentDraft() {
  if (!wmDraft || !snap) return;
  const d = wmDraft;
  try {
    let next: Snapshot;
    switch (d.kind) {
      case "structuralMember":
        next = await Solid.addStructuralMember({
          editId: d.editId,
          sketchId: d.sketchId,
          standard: d.standard,
          profileType: d.profileType,
          profileSize: d.profileSize,
          cornerTreatment: d.cornerTreatment,
          weldGap: d.weldGap,
          rotationDeg: d.rotationDeg,
          mirrorProfile: d.mirrorProfile,
          mirrorAxis: d.mirrorAxis,
          locateOffset: { x: d.locateOffsetX, y: d.locateOffsetY },
        });
        break;
      case "weldmentTrim":
        next = await Solid.addWeldmentTrim({
          editId: d.editId,
          trimType: d.trimType,
          targetBodyIds: d.targetBodyIds,
          toolBodyIds: d.toolKind === "body" ? d.toolBodyIds : undefined,
          toolPlane: d.toolKind === "plane" ? d.toolPlane : undefined,
          toolFaces: d.toolKind === "face" ? d.toolFaces : undefined,
          allowExtension: d.allowExtension,
          weldGap: d.weldGap,
        });
        break;
      case "endCap":
        next = await Solid.addEndCap({
          editId: d.editId,
          faces: d.capFaces,
          capBodyIdx: d.capBodyIdx,
          capEnd: d.capEnd,
          capDirection: d.capDirection,
          thickness: d.capThickness,
          useThicknessRatio: d.useThicknessRatio,
          thicknessRatio: d.thicknessRatio,
          insetOffset: d.insetOffset,
          cornerTreatmentCap: d.cornerTreatmentCap,
          cornerSize: d.cornerSize,
        });
        break;
      case "gusset":
        next = await Solid.addGusset({
          editId: d.editId,
          faces: d.gussetFaces,
          gussetProfile: d.gussetProfile,
          d1: d.d1,
          d2: d.d2,
          d3: d.d3,
          d4: d.d4,
          thickness: d.gussetThickness,
          thicknessSide: d.thicknessSide,
          location: d.location,
          locationOffset: d.locationOffset,
        });
        break;
      default:
        return;
    }
    wmDraft = null;
    managerTab = "tree";
    apply(next);
  } catch (err) {
    showToast(err, true);
  }
}

boot().catch((err) => {
  document.body.insertAdjacentHTML(
    "beforeend",
    `<pre style="position:fixed;bottom:0;left:0;right:0;background:#fff;color:#a00;z-index:99;margin:0;padding:8px">${escapeHTML(String(err))}</pre>`,
  );
});
