import { groupSketches } from "./feature_tree";
import { t, displayTitle, readinessText } from "./i18n";
import { nativeCanvas, listenNative, syncNative, nativeDialog, type NativeAction } from "./native_workspace";
import { blendEnd, expandDragFrame, expandViewportTriangles } from "./cad_transport";
import { isolationTargets } from "./isolation";
import { COMMAND_GROUPS, TAB_LABELS, ICON_SVG, icon, resolveCommandDisabled, isCommandActive, featureIconName } from "./ui";
import { applySettingsEdits, settingsPages } from "./settings";
import { ViewportPages } from "./viewport_pages";
import { connectedItems, mergeModelSelection, type ConnectedKind } from "./model_selection";
import "./macos.css";
import { filterKeys, filterLabels, renderFilterBar } from "./selection_filters";
import { defaultCut, pickableProfiles, regionPatch, selectedCells, sketchPlane } from "./extrude_regions";
import { chooseDatumStop, extrusionInput, extrusionTarget, extrusionVertexMarker, missingLimit, pickingLimit } from "./extrusion_limits";
import "./windows.css";
import "./cad-popups.css";
import { dismissLaunchSplash, initMacOSUI, markUserScenePresetOverride } from "./macos_ui";
import { initWindowsUI, setWindowsWorkspaceTheme } from "./windows_ui";
import { measurementFields, measurementRows, sameMeasureTarget, worldPoint, worldWitnesses, type MeasureChoice } from "./measurement";
import { renderExactPanel } from "./ui_exact";
import { componentPropertyItems, showComponentProperties } from "./ui_component";
import { showFileReferences } from "./ui_file_references";
import { showReferenceRepair } from "./ui_reference_repair";
import { showSketchRepair } from "./ui_sketch_repair";
import { chooseSlicerFormat, isSketchDimension } from "./ui";
import { ControlEditor, controlMenu, type ControlMode } from "./ui_control";
import { ModelItemsEditor, ModelDimensionEditor, appendSizeManager, sizeMenu, type SizeActions } from "./ui_pmi";
import { DatumEditor, addFrameSelector, selectOutputFrame } from "./ui_datum";
import { newPlaneDraft, planeInput, planePick, validPlaneNumbers, type PlaneDraft } from "./ref_plane";
import { renderRefPlanePanel } from "./ui_ref_plane";
import { nativePlaneFields, nativePlanePatch } from "./native_ref_plane";
import { newAxisDraft, axisPick, axisFields, axisHint, axisInput, axisFieldPatch, patternAxes, patternAxisPatch, type AxisDraft } from "./ref_axis";
import { renderRefAxisPanel } from "./ui_ref_axis";
import { datumItem } from "./datum_overlay";
import { showHistory } from "./ui_history";
import { configurationLocked, openConfigEditor, renderConfigPanel, type DesignActions } from "./ui_design";
import { applyAppSettings, getAppSettings, sketchPreferences, gbViewsEnabled, onAppSettingsChange, openSettingsModal } from "./settings";
import { isStandardPlane, sideLabel, sidePlane, sideView, standardPlane } from "./standard_planes";
import { Sketch3DController, relationChoices3D, renderSketch3DPanel, renderSketchAdvPM, type SketchAdvPMKind } from "./sketch3d"; // port-sketch3d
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
  type ComponentView,
  type ComponentPointer,
  type MateInput,
  type MateRef,
  type MateView,
  type MeasureRef,
  type RelationInput,
  type Report as ExactReport,
  type ProfileReport,
  type ProfileIssue,
  type SketchSupportInput,
  type SketchView,
  type Snapshot,
  type Vec2,
  type Vec3,
  // port-part-adv
  type DraftAnalysisResult,
  type MaterialSpec,
  // port-weldments
  type StructuralProfileSpec,
} from "./mygo";
import { initialPlastic, plasticDefaultFaces, plasticMenuFace, plasticFacePatch, plasticHandle,
  plasticFields, setBossRibs, ruleSummary, wallSummary } from "./ui_plastic";
import { featureCommand, weldmentInput, weldmentFields, planarOptions, mechanicalConflict } from "./mechanical_input";
import {
  defaultWeldmentDraft,
  renderWeldmentPropertyManager,
  type WeldmentCommandKind,
  type WeldmentDraft,
} from "./ui_weldment";
// port-part-adv: advanced part feature, 3D curve, material & draft analysis UI module
import {
  applyPartAdvDraftToInput,
  editFeatureDatums,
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
  type CaptureViewportOptions,
  type CaptureViewportResult,
  type DisplayStyle,
  type PickResult,
  type SectionViewConfig,
  type SelectionFilter,
  type SelectionItem,
  type SnapshotEx,
  type StandardView,
  type ViewportPick,
} from "./viewport";
import { DrawingCanvas, type DrawingTool, type SelectableKind } from "./drawing_canvas";
import { quickSnapNames, type QuickSnap } from "./sketch_snaps";
import { SketchController, toRelationInputs, type Tool } from "./sketch";
import { coincidenceForSelection } from "./sketch_relations";
import { relationIconName, relationLabel } from "./relation_icons";
import { constraintsOf, defaultStandardPlanesVisible, entitiesOf } from "./doc";
import { sectionPlaneNormal, type SectionPresetPlane } from "./section_math";
import {
  docKindLabel,
  hideNewDocDialog,
  isNewDocDialogOpen,
  renderDocTabs,
  showNewDocDialog,
  type DocKind,
} from "./ui_tabs";
import { browseDocuments, checkDocumentBrowser } from "./ui_document_browser";
import {
  // port-assembly-ext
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
  drawingOrientations,
  drawingPaperSizes,
  drawingToolInfo,
  drawingVectorLabel,
  drawingViewStyles,
  formatDrawingViewLabel,
  makeDrawingViewInput,
  renderBOMPM,
  renderDrawingToolPM,
  renderDrawingTree,
  renderDrawingViewPM,
  renderSheetFormatPM,
  renderSheetTabs,
  renderDrawingViewsExtPM, // port-drawing-ext
  defaultDrawingWeldDraft,
  renderViewPalette,
  type DrawingToolPMOptions,
  type DrawingViewsExtTool,
  type DrawingWeldDraft,
  type ModelViewDraft,
} from "./ui_drawing";
import { isMechanical, showDriveEditor } from "./ui_drive";
import { powerKind, transmissionFields, transmissionReferencePatch, transmissionPatch, transmissionSummary,
  transmissionOptions, renderTransmissionPM, transmissionLabels } from "./ui_transmission";
import { setCamLaw } from "./cam_chart";
import { openCamCurve } from "./ui_cam_curve";
import { showTravelStudy } from "./ui_travel";
import { MotionEditor } from "./ui_motion";
import { openSheetStage } from "./ui_sheet_stage";
import { canFlipLimit, isLimit, limitDefaults, refreshMoveLimits, renderTravel } from "./ui_limit";
import { showToleranceEditor, dimensionMenu } from "./ui_tolerance";
import { pipeInput, refreshPipePreview } from "./ui_pipe";
import { setPoleValue } from "./ui_nurbs";
import { activeFeatureCommand, canThicken, isSurfaceTool, refreshSurfacePreview, replacedSheets, surfaceDraft, surfaceInput } from "./ui_surface";
import { refreshSheetPreview, sheetPreset, showFlatDialog } from "./ui_sheet";
import { initialSheetForm, sheetFormLabel, sheetLengthHandle } from "./ui_sheet_forms";
import { availableSheetEdges,changeSheetTarget,pickedSheetEdge,setFormEdge,sheetOperationBatch,
  sheetTargets,supportsSideFlange,toggleSheetTarget } from "./sheet_selection";
import { refreshHolePreview } from "./ui_hole";
import {
  annotateAssemblyTreeCapabilities,
  confirmStepIgesExport,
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
  askNumber,
  renderConfirmationCorner,
  renderDimXpertPanel,
  renderDisplayPanel,
  renderFeaturePanel,
  renderHeadsUpToolbar,
  renderManagerTabs,
  renderMassPanel,
  renderMeasurePanel,
  renderPlanePickPanel,
  renderSectionPanel,
  renderSketchPanel,
  renderSketchMirrorPanel,
  syncQuickSnapControls,
  renderStatusBar,
  renderTaskPane,
  renderTopBar,
  renderTree,
  setBoxSelectionMarquee,
  showContextMenu,
  showSelectOther,
  entityKindLabel,
  showContextToolbar,
  showError,
  showExactReadinessDialog,
  showInlineDimensionInput,
  relationChoicesForSelection,
  showMouseGestureWheel,
  showShortcutBar,
  showViewOrientationPopup,
  startInlineTreeRename,
  toast,
  formatUnitValue,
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
let cachedSurfaces: BodyView[] = [];
let lastBodyRev = 0;
let openingDocument: Promise<void> | null = null;
let externalOpens = 0;
let showOpenProgress = 0;

function guardOpenInput() {
  const busy = !!openingDocument || externalOpens > 0;
  $(nativeCanvas ? "#viewport" : "#app").inert = busy;
  // The desktop host has a system progress sheet. Only the standalone web
  // workspace needs its own indicator while waiting for the first snapshot.
  if (nativeCanvas) return;
  const indicator = $("#document-opening");
  if (!busy) {
    clearTimeout(showOpenProgress);
    showOpenProgress = 0;
    indicator.hidden = true;
  } else if (!showOpenProgress) {
    showOpenProgress = window.setTimeout(() => { indicator.hidden = false; }, 150);
  }
}

// apply() schedules zoom-to-fit, which in turn requests the first model frame.
// A minimized window may stop receiving animation frames altogether.
function afterOpeningFrame() {
  if (document.hidden) return;
  return new Promise<void>(resolve => {
    const timeout = window.setTimeout(resolve, 250);
    requestAnimationFrame(() => requestAnimationFrame(() => {
      clearTimeout(timeout);
      resolve();
    }));
  });
}

let tab: Tab = "features";
let managerTab: ManagerTab = "tree";
let taskPaneTab: TaskPaneTab | null = null;
let displayPaneOpen = false;

let activeTool: Tool = "select";
let projectionPick = "";
const planeVisibilityByDocument = new Map<string, boolean>();
let sketchOpts: SketchToolOptions = {
  slotWidth: 10,
  polygonSides: 6,
  polygonInscribed: true,
  offsetDistance: 5,
  offsetBidirectional: false,
  filletRadius: 5,
  chamferDistance: 3,
  chamferEqual: true,
  chamferSecond: 3,
  construction: false,
};

let displayStyle: DisplayStyle = getAppSettings().displayStyle;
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

let expandedKeys = new Set<string>(["bodies","surfaces"]);
let selectedTreePrimary = "";
let selectedTreeKeys: string[] = [];
let vpSelection: SelectionItem[] = [];
let beforeSupportPick:{docId:string;revision:number;items:SelectionItem[]}|null=null;
let groupRequest = 0;
// A blank sketch click may be over a model edge or face. Wait for pointer
// up so a crossing marquee can start on that same geometry.
let modelClick: {docId:string; revision:number; sketchId:string} | null = null;
let selectedFace: PickResult | null = null;
let selectedEdges: EdgeRef[] = [];

type EvalPanelMode = null | "pickPlane" | "relinkPlane" | "measure" | "mass" | "section" | "refPlane" | "refAxis" | "datum" | "pmi" | "exact" | "check" | "profile" | "curve3d" | "material" | "draftAnalysis"; // port-part-adv
let evalPanel: EvalPanelMode = null;
// port-part-adv: state for 3D curves, material library, draft analysis, and zebra/curvature shading
let curve3DDraft: Curve3DDraft | null = null;
let materialsCache: MaterialSpec[] | null = null;
let selectedMaterialId = "";
let materialTargetBodyId = "";

function selectMaterialTarget(doc: Snapshot, bodyId: string) {
  materialTargetBodyId = bodyId;
  selectedMaterialId = doc.bodyMaterials?.[bodyId] ?? doc.material?.id ?? materialsCache?.[0]?.id ?? "";
}
let draftPullDir: Vec3 = { x: 0, y: 1, z: 0 };
let draftReqAngle = 1.0;
let draftAnalysisResult: DraftAnalysisResult | null = null;
let evalShadingMode: EvalShadingMode = "none";
let relinkSketchID = "";
let exactResult: ExactReport | null = null;
let exactRequest = 0;
let profileResult: ProfileReport | null = null;

let draft: FeatureDraft | null = null;
let wmDraft: WeldmentDraft | null = null; // port-weldments
let weldProfile: { draft:WeldmentDraft; section:import("./mygo").WeldSection } | undefined;
let weldmentCatalogCache: StructuralProfileSpec[] = []; // port-weldments
let editFeatureId = "";
let confirmAtCursor: { x: number; y: number } | null = null;
let breadcrumbAtCursor: { x: number; y: number; key: string } | null = null;

let sectionCfg: SectionViewConfig = {
  enabled: false,
  plane: "Front",
  normal: { x: 0, y: 0, z: 1 },
  offset: 0,
  flipped: false,
  editing: false,
};
let asmSectionSeq = 0;
let asmSectionDragPreviewing = false;
let refPlaneDraft: PlaneDraft;
let planePreviewTimer: ReturnType<typeof setTimeout> | undefined;
let previewSequence = 0;
let savingPlane = false;
let planePreviewText = "";
let readyPlane = false;
let refAxisDraft: AxisDraft;
let axisPreviewTimer: ReturnType<typeof setTimeout> | undefined;
let axisPreviewSequence = 0;
let axisPreviewJob: Promise<void> = Promise.resolve();
let axisPreviewText = "";
let readyAxis = false;
let savingAxis = false;

let datumEditor: DatumEditor | null = null;
let pmiEditor: ModelDimensionEditor | null = null;
let measureFrameId = "";
let measureVersion = 0;
let measureItems: MeasureChoice[] = [];
let measureError = "";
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

// port-assembly-ext
type AsmPanelMode =
  | null
  | "motion"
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
let motionEditor: MotionEditor | undefined;

let mirrorDraft: MirrorComponentDraft = {
  sourceCompIds: [],
  standardPlane: sidePlane(),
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
let quickMateSeq = 0;
let selectedAsmCompIds: string[] = [];
let explodeAnimTimer: number | null = null;
interface AssemblyDrag {
  docId: string;
  revision: number;
  compId: string;
  ready: Promise<number>;
  next?: ComponentPointer;
  running?: Promise<void>;
  ending?: boolean;
  cancelled?: boolean;
}
let asmDragStarted: AssemblyDrag | null = null;
let positionRequest = 0;
let pendingPosition: Promise<Snapshot> | null = null;
let asmMatePreviewSeq = 0;
let matePreviewBusy=false, matePreviewQueued=false, mateSaving=false;
let matePreviewTimer:number|undefined;

// Drawing Workspace State
let drawingCanvas: DrawingCanvas | null = null;
let modelItems: ModelItemsEditor | null=null;
let controlEditor: ControlEditor | null = null;
type DrwPanelMode = null | ControlMode | "modelItems" | "sheetFormat" | "standard3" | "modelView" | "editView" | "bom" | "tool" | "viewsExt"; // port-drawing-ext
let drwPanel: DrwPanelMode = null;
let drwTool: DrawingTool = "select";
let drwViewsExtTool: DrawingViewsExtTool = "auxiliary"; // port-drawing-ext
let drwWeldDraft: DrawingWeldDraft = defaultDrawingWeldDraft(); // port-drawing-ext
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
  // port-sketch3d: 3D Sketch & 2D Sketch power commands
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
  // port-part-adv: unlock advanced part features, 3D curves & surface/material evaluate commands
  "feature:sweep_cut",
  "feature:loft_cut",
  "feature:boundary",
  "feature:boundary_cut",
  "feature:curvePattern",
  "feature:sketchPattern",
  "feature:splitLine",
  "feature:thread",
  "feature:dome",
  "feature:replaceFace",
  "feature:moveFace",
  "feature:deleteFace",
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

// Debounced live preview state
let previewTimer: number | null = null;
let previewReqSeq = 0;
let previewInFlight = false;
let newestPreviewPending = false;
let closeFlatView: (()=>void) | undefined;
let flatViewSequence = 0;

const $ = <T extends HTMLElement = HTMLElement>(sel: string) => document.querySelector<T>(sel)!;

function fatal(msg: string) {
  document.documentElement.dataset.boot = "error";
  if(nativeCanvas){void syncNative("notice",msg);return}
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
  circleLens: "lens",
  circleCrescent: "crescent",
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
  // port-sketch3d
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
  lens: "circleLens",
  crescent: "circleCrescent",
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
  // port-sketch3d
  parabola: "parabola",
  conic: "conic",
  partialEllipse: "partialEllipse",
  centerpointArcSlot: "slotCenterArc",
  split: "split",
};

let activeSketchAdvPM: SketchAdvPMKind | null = null; // port-sketch3d

// ---- Viewport Initialization & Rich Callbacks ----------------------------

const canvas = $<HTMLCanvasElement>("#canvas");
// On Windows the contextmenu event may target a newly mounted menu,
// drawing, or HUD after pointerup releases capture. Cancel only the browser
// default. Drawing and annotation handlers still need the event.
window.addEventListener("contextmenu", event => {
  const target = event.target;
  if (!(target instanceof Element)) return;
  if (target.closest("input, textarea, select") || (target instanceof HTMLElement && target.isContentEditable)) return;
  if (nativeCanvas || target.closest("#viewport, .ctx-menu")) event.preventDefault();
}, { capture: true });
const overlay = $("#overlay");
const loadingGeometry = document.createElement("div");
loadingGeometry.className="geometry-status";
loadingGeometry.setAttribute("role","status");
canvas.parentElement!.append(loadingGeometry);
function displayPolicy() {
  const {lightweight,memoryMiB,gpuMiB}=getAppSettings();
  return {lightweight,memoryMiB,gpuMiB};
}
const pages = new ViewportPages((doc,rev,req,signal)=>Solid.viewportPage.with({signal})(doc,rev,req), state=>{
  if (state===snap) vp.refreshGeometry(state as SnapshotEx);
},(text,action)=>{
  loadingGeometry.textContent=text;
  if (action) {
    const button=document.createElement("button");
    button.type="button";
    button.textContent=action;
    button.onclick=()=>{ if (!pages.pause()) pages.resume(); };
    loadingGeometry.append(button);
  }
},e=>showToast(e,true));

let filterBarOpen = false;
const vp = new Viewport(canvas, overlay, {
  onCanvasDown(ev: CanvasEvent) {
    modelClick = null;
    groupRequest++;
    if (!snap) return;
    hideAllPopups();
    hideQuickMatesBar();

    if (snap.docType === "assembly") {
      void handleAssemblyCanvasDown(ev);
      return;
    }

    if (snap.sketch3d) { // port-sketch3d: 3D Sketch canvas interaction
      void sketch3d.onPointerClick(ev.x, ev.y, ev.shift || ev.ctrl);
      return;
    }

    if (snap.sketch) {
      if (activeTool === "convert") {
        void handleViewportConvertPick(ev);
        return;
      }
      // Selection changes are delivered through onSelectionChange.
      sketch.onDown(ev, snap.sketch);
      return;
    }

    if (evalPanel === "refAxis" && refAxisDraft.method === "vertexPair" && ev.button === 0) {
      const hit = vp.pickProjectionSource(ev.x, ev.y);
      if (hit?.kind !== "vertex" || !hit.edgeRef?.endpoint || !hit.edgeRef.topoId) {
        showToast(t("在视口单击实体边线的端点"), true);
        return;
      }
      handlePartViewportPick(hit, ev);
      return;
    }
    if (evalPanel === "datum" && datumEditor?.pickingEdgePoint && ev.button === 0) {
      handlePartViewportPick(vp.pickProjectionSource(ev.x, ev.y), ev);
      return;
    }
    const limit = draft && pickingLimit(draft);
    if (draft && limit && ev.button === 0) {
      const hit = limit === "vertex" ? vp.pickProjectionSource(ev.x, ev.y) : vp.pickAt(ev.x, ev.y, "face");
      const item = hit && pickToSelectionItem(hit);
      if (limit === "vertex") {
        if (item?.kind !== "vertex" || !item.edgeRef?.endpoint || !item.edgeRef.topoId) {
          showToast(t("在视口单击实体边线的端点"), true);
          return;
        }
        draft = { ...draft, targetVertex: item.edgeRef, targetFaces: undefined, targetDatumId: undefined };
      } else {
        const face = snap.bodies.find(b => b.id === item?.bodyId)?.faceGroups?.find(f => f.topoId === item?.topoId);
        if (item?.kind !== "face" || !item.faceRef || !item.topoId || !face?.planar) {
          showToast(t("在视口单击实体上的平面"), true);
          return;
        }
        draft = { ...draft, targetFaces: [{ ...item.faceRef, topoId: item.topoId }], targetVertex: undefined, targetDatumId: undefined };
      }
      applyViewportSelection([item], true);
      schedulePreview();
      renderProps();
      return;
    }
    if ((draft?.kind === "extrude" || draft?.kind === "revolve") && !draft.thin && ev.button === 0) {
      const profiles = pickableProfiles(snap.sketches, draft.sketchId, draft.profileSketchIds);
      const primary = profiles[0];
      const hit = primary && vp.rayOnWorldPlane(ev.x, ev.y, sketchPlane(primary));
      if (primary && hit) {
        queueProfilePick(ev, profiles, hit);
        return;
      }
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
    if (snap.sketch3d) { // port-sketch3d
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
      const down = modelClick;
      modelClick = null;
      if (down?.docId === snap.docId && down.revision === snap.revision &&
          down.sketchId === snap.sketch.id && sketch.tool === "select" && ev.button === 0) {
        const hit = vp.pickSketchModel(ev.x,ev.y);
        if (hit) selectSketchSource(hit,ev);
      }
      void sketch.onUp(ev).catch(error => showToast(error, true));
      return;
    }
    if (!draft && !wmDraft && !evalPanel && vpSelection.length > 0 && ev.button === 0) {
      showPartSelectionToolbar(ev.clientX, ev.clientY);
    }
  },

  onCanvasCancel() {
    modelClick = null;
    if (snap?.sketch) void sketch.cancelPointer().catch(error => showToast(error, true));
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
    modelClick = null;
    // The viewport delivers the merged part selection via onSelectionChange.
    // Taking the raw box contents again would lose a Ctrl-additive selection.
    if (snap?.sketch) sketch.applyBoxSelection(items, crossing, additive);
  },

  onPMIEdit(id) { openSizeEditor(false,id); },
  onPMIMenu(id,x,y) {
    const m=snap?.modelDimensions?.find(row=>row.spec.id===id);
    if (m && !pmiEditor) sizeMenu(m,x,y,sizeActions);
  },
  onPMIMove(id,offset,doc,rev) {
    if (pmiEditor) { vp.invalidate(); return; }
    void Solid.applyModelDimensions({action:"move",id,offset},doc,rev)
      .then(apply).catch(err=>{vp.invalidate();showToast(err);});
  },

  onLabelSelect(idOrText, clientX, clientY) {
    if (!snap?.sketch) return;
    const c = constraintsOf(snap.sketch).find((x) => x.id === idOrText);
    if (!c) return;
    sketch.setSelection([]);
    sketch.selectedRelId = null;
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
    const is3D = !!snap?.sketch3d;
    if (is3D) {
      sketch3d.selectRelation(id);
    } else if (snap?.sketch) {
      sketch.setSelection([]);
      sketch.selectedDimId = null;
      sketch.selectedRelId = id;
      sketch.syncAnnotations(snap.sketch);
      renderDimLabels();
      renderProps();
      if (snap.sketch.corners?.some(corner => corner.relations.includes(id))) return;
    } else {
      return;
    }
    showContextToolbar(
      [{ id: `rel:delete:${id}`, label: "删除几何关系", icon: "trash", danger: true }],
      clientX,
      clientY,
      (act) => {
        if (act.startsWith("rel:delete:")) {
          const cid = act.slice("rel:delete:".length);
          const request = is3D ? Solid.deleteConstraint3D(cid) : Solid.deleteConstraint(cid);
          void request.then(apply).catch((err) => showToast(err, true));
        }
      },
    );
  },

  onContextClick(hit, clientX, clientY, additive) {
    if (!snap) return;
    if (snap.sketch && sketch.cycleDimensionMode(snap.sketch)) return;
    if (snap.sketch && sketch.tool==="perimeterCircle") {
      const rect=canvas.getBoundingClientRect();
      if (sketch.finishPerimeterCircle(clientX-rect.left,clientY-rect.top)) return;
    }
    openViewportContextMenu(hit, clientX, clientY, additive);
  },

  onGestureDrag(phase, startX, startY, curX, curY) {
    if (phase === "end" || phase === "cancel") {
      if(nativeCanvas)void syncNative("gesture",{});else showMouseGestureWheel(null);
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
          { label: sideLabel(), icon: "plane" },
          { label: "等轴测", icon: "viewOrient" },
          { label: "上视", icon: "plane" },
        ];
    if(nativeCanvas){void syncNative("gesture",{x:cx,y:cy,active:activeSector??-1,sectors});return}
    showMouseGestureWheel({ visible: true, centerX: cx, centerY: cy, activeSector, sectors });
  },

  onGestureDirection(direction) {
    if(nativeCanvas)void syncNative("gesture",{});else showMouseGestureWheel(null);
    if (!snap) return;
    if (snap.sketch) {
      const cmdMap = { up: "sketch:line", right: "sketch:circle", down: "sketch:rect", left: "sketch:dimension" };
      void runCommand(cmdMap[direction]);
    } else {
      const cmdMap = { up: "view:front", right: "view:side", down: "view:iso", left: "view:top" };
      void runCommand(cmdMap[direction]);
    }
  },

  onSurfacePole(u,v,axis,value,finished) {
    if (!draft || draft.surfaceInvalid) return;
    const changed = draft.poleU!==u || draft.poleV!==v;
    if (draft.network?.points?.[v]?.[u]) {
      const network = setPoleValue({points:draft.network.points},u,v,axis,value);
      draft = {...draft,network,poleU:u,poleV:v};
    } else if (draft.kind==="surfaceNurbs" && !draft.net?.trimChains && draft.net?.points[v]?.[u]) {
      const net = setPoleValue(draft.net,u,v,axis,value);
      draft = {...draft,net,poleU:u,poleV:v};
    } else return;
    if (changed || finished) renderProps();
    else {
      const el = document.querySelector<HTMLInputElement>(`[data-pole-axis="${axis}"]`);
      if (el) el.value=String(toUserUnit(value,currentUnits()));
    }
    schedulePreview();
  },

  featureHandleValue(id) {
    if (id==="sheet-length") return draft?.sheetForm?.length;
    if (id==="plastic-height") return draft?.plastic?.height;
    if (id==="extrude-depth") return draft?.depth;
  },

  onFeatureHandleDrag(handleId, value, committed) {
    if (!draft) return;
    if (handleId==="sheet-length" || handleId==="plastic-height") {
      const sheet=handleId==="sheet-length";
      const current=sheet?draft.sheetForm?.length:draft.plastic?.height;
      if (current===undefined || value===current) return;
      const field=document.querySelector<HTMLInputElement>(sheet?"#form-length":"#pl-height");
      if (field) {
        // Drive the same state as typed edits. This updates the form's
        // local copy without rebuilding it or rounding the value twice.
        field.value=String(Number((value/fromUserUnit(1,currentUnits())).toPrecision(12)));
        field.dispatchEvent(new Event("input",{bubbles:true}));
      } else {
        draft=sheet ? {...draft,sheetForm:{...draft.sheetForm!,length:value}}
          : {...draft,plastic:{...draft.plastic!,height:value}};
        schedulePreview();
        if(nativeCanvas)scheduleNative();
      }
      return;
    }
    if (handleId!=="extrude-depth" || value===draft.depth) return;
    draft = { ...draft, depth: value };
    const depthEl = document.querySelector<HTMLInputElement>("#f-depth, #sf-depth");
    if (depthEl) depthEl.value = String(toUserUnit(draft.depth, currentUnits()));
    schedulePreview();
    if (committed) {
      renderProps();
    }
  },

  onSectionOffsetDrag(offset, committed) {
    if (!sectionCfg.enabled) return;
    sectionCfg = { ...sectionCfg, offset };
    const offEl = document.querySelector<HTMLInputElement>("#sec-off");
    if (offEl) offEl.value = String(toUserUnit(offset, currentUnits()));
    if (snap?.docType === "assembly") {
      if (!committed) {
        if (!asmSectionDragPreviewing) {
          asmSectionDragPreviewing = true;
          ++asmSectionSeq;
          vp.setAssemblySection(null);
        }
      } else {
        asmSectionDragPreviewing = false;
        void applyAssemblySectionSlice();
      }
    }
  },

  formatSectionOffset(offsetMm) {
    return formatUnitValue(offsetMm, currentUnits());
  },

  onViewChange({ name }) {
    currentViewName = name;
    if(nativeCanvas)scheduleNative();
    const el = document.querySelector("#view-name");
    if (el) el.textContent = "*" + t(name.replace(/^\*/, ""));
  },

  onSketchCameraChange() {
    sketch.refreshOverlayScale();
  },

  onTriadClick(_axis, viewName) {
    currentViewName = viewName;
    const el = document.querySelector("#view-name");
    if (el) el.textContent = "*" + t(viewName.replace(/^\*/, ""));
  },

  onZoomArea() {
    renderHeadsUp();
  },

  onComponentDragStart(compId: string) {
    if (!snap?.assembly || asmDragStarted) return;
    const comp = snap.assembly.components.find((c) => c.id === compId) ?? snap.assembly.leaves?.find((c) => c.id === compId);
    if (comp?.fixed) {
      showToast("所选零部件已固定 (f)，无法移动。", true);
      return;
    }
    ++positionRequest;
    const { docId, revision } = snap;
    const ready = Solid.startComponentDrag(docId, revision, compId);
    const session = asmDragStarted = { docId, revision, compId, ready };
    void ready.catch(err => {
      if (asmDragStarted === session) {
        asmDragStarted = null;
        if (isCurrentDragDocument(session)) showToast(err, true);
      }
    });
  },

  onComponentDragMove(compId: string, pointer: ComponentPointer) {
    const session = asmDragStarted;
    if (!session || session.ending || session.compId !== compId) return;
    session.next = pointer;
    session.running ??= drainAsmDragQueue(session);
  },

  onComponentDragEnd(compId: string, commit: boolean) {
    if (asmDragStarted?.compId === compId) void flushAndEndAsmDrag(asmDragStarted, commit);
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
}, nativeCanvas ? () => syncNative("restartSoftwareRendering") : undefined);

vp.setTriadCanvas($<HTMLCanvasElement>("#triad-canvas"));

// ---- SketchController ----------------------------------------------------

const sketch = new SketchController(vp, {
  lengthUnit() {
    const units = currentUnits();
    return { label:unitLabel(units), mm:fromUserUnit(1,units) };
  },
  async addEntity(kind, pts, extra) {
    apply(await Solid.addEntity({
      radius:0, rx:0, ry:0, rotation:0, sides:0, inscribed:false, construction:false,
      ...extra, kind, pts,
    }));
  },

  async addEntityWithRelations(kind, pts, extra, inferred) {
    const result = await Solid.addEntityEx({
      radius:0, rx:0, ry:0, rotation:0, sides:0, inscribed:false, construction:false,
      ...extra, kind, pts,
    }, toRelationInputs(inferred));
    apply(result);
    return result.created;
  },

  async splitEntity(entityId, pt) { // port-sketch3d
    apply(await Solid.splitSketchEntity(entityId, pt));
  },



  async addDimension(kind, refs, a, b, value, dir, pos, model) {
    const input: DimensionInput = { kind, refs, a, b, value, dir, pos, ...model };
    apply(await Solid.addDimension(input));
  },

  previewDrag: input => Solid.previewSketchMove(input),

  showDragPreview(view) {
    const shown = view ?? snap?.sketch;
    if (!shown || shown.id !== snap?.sketch?.id) return;
    vp.previewSketchMove(shown);
    sketch.syncAnnotations(shown);
    vp.setLabels(sketch.buildDimensionLabels(shown));
  },

  async commitDrag(input) {
    apply(await Solid.commitSketchMove(input));
  },

  async trimSketch(trail) {
    apply(await Solid.powerTrim(trail));
  },

  async trimEntity(entityId, point) {
    apply(await Solid.trimEntityAt(entityId, point));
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

  previewCorner(input) {
    return Solid.previewSketchCorner(input);
  },

  async applyCorner(input) {
    apply(await Solid.applySketchCorner(input));
  },

  reportError(error) {
    showToast(error, true);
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
    // Viewport.project returns canvas-local CSS pixels; body popovers use client coordinates.
    const rect = canvas.getBoundingClientRect();
    const res = await showInlineDimensionInput({
      label: req.label,
      value: initialDisplay,
      unit: isAngle ? "°" : unitLabel(units),
      x: rect.left + req.screenX,
      y: rect.top + req.screenY,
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

  onBlankSelectionDown() {
    if (snap?.sketch && snap.bodies.length && !vp.sketchFilters.active) {
      modelClick = {docId:snap.docId, revision:snap.revision, sketchId:snap.sketch.id};
    }
  },

  onSelectionChange(items, additive) {
    const model = additive ? vpSelection.filter(i=>i.sketchModel) : [];
    syncSketchSelectionToState();
    if (model.length) {
      vpSelection.push(...model);
      vp.setSelection(vpSelection);
    }
    if (snap?.sketch && items.length + model.length >= 2 && managerTab !== "props") {
      managerTab = "props";
      renderManagerTabsOnly();
    }
    renderProps();
    renderBreadcrumbBar();
  },

  onQuickSnapChange(mode,locked) { syncQuickSnapControls(mode,locked); },

  onToolChange(t) {
    modelClick = null;
    groupRequest++;
    syncFilterBar();
    if (t !== "convert") projectionPick = "";
    vp.setProjectionPicking(t === "convert");
    vp.updateSketchModelHover();
    activeTool = t;
    if (t !== "select" && snap?.sketch) {
      managerTab = "props";
      renderManagerTabsOnly();
    }
    renderTopCommandBar();
    renderProps();
  },
});

// port-sketch3d: 3D Sketch Interactive Controller with Tab-plane cycling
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
  const sketchId = snap.sketch.id;
  vpSelection = [
    ...sketch.selection.map((id): SelectionItem => ({
      kind: "sketchEntity", id, sketchId, entityId: id, label: id,
    })),
    ...sketch.selectedPoints.map((pt): SelectionItem => ({
      kind: "sketchPoint", id: `${pt.entity}:${pt.point}`, sketchId, entityId: pt.entity, pointIndex: pt.point,
      label: pt.entity === "" ? "草图原点" : undefined,
    })),
  ];
}

async function editDimensionInline(dimId: string, screenX: number, screenY: number) {
  if (!snap?.sketch) return;
  const c = constraintsOf(snap.sketch).find((x) => x.id === dimId);
  if (!c) return;
  if (!c.driving) {
    showToast("参考尺寸随几何体更新，可拖动标注位置", false);
    return;
  }
  const units = currentUnits();
  const isAngle = c.kind === "angle";
  const curVal = c.value ?? 10;
  const kindLabel = c.kind === "diameter" ? "直径" : c.kind === "radius" ? "半径" : c.kind === "arcLength" ? "弧长" : isAngle ? "角度" : "尺寸";
  const res = await showInlineDimensionInput({
    label: c.sourceDimension ? `${c.sourceDimension} · ${kindLabel}` : kindLabel,
    value: isAngle ? curVal : toUserUnit(curVal, units),
    unit: isAngle ? "°" : unitLabel(units),
    x: screenX,
    y: screenY,
    isAngle, axisAngle:c.dir==="xAxis",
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
  const point = projectionPick && snap?.sketch?.entities?.find(e => e?.id === projectionPick)?.projection?.endpoint;
  const hit = projectionPick && !point ? vp.pickAt(ev.x, ev.y, "edge") : vp.pickProjectionSource(ev.x, ev.y);
  if (!hit || hit.kind === "none") return;
  if (projectionPick && snap) {
    if (point) {
      if (hit.kind !== "vertex" || !hit.edgeRef?.endpoint || !hit.edgeRef.topoId) return showToast(t("在视口单击实体边线的端点"), true);
    } else if (!hit.topoId) return showToast("请选择带拓扑标识的实体边线", true);
    try {
      const id = projectionPick;
      const next = point
        ? await Solid.rebindProjectionEndpoint(snap.docId, snap.revision, id, hit.edgeRef!)
        : await Solid.editProjection("rebind", [id], hit.topoId!);
      projectionPick = "";
      sketch.setTool("select");
      apply(next);
      sketch.setSelection([id]);
    } catch (error) { showToast(error, true); }
    return;
  }
  const edges: EdgeRef[] = [];
  const faces: FaceRef[] = [];
  if ((hit.kind === "edge" || hit.kind === "vertex") && hit.edgeRef) edges.push(edgeRefWithTopo(hit.edgeRef, hit.topoId));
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
  if (hit.kind === "surface") {
    const body = snap?.surfaces?.find(b=>b.featureId===hit.id);
    return {kind:"surface",id:hit.id,bodyId:hit.bodyId,label:body?.name ?? "曲面"};
  }
  const instance = {componentId:hit.componentId, componentName:hit.componentName, localPoint:hit.localPoint};
  if (hit.kind === "edge") {
    const edgeRef = hit.edgeRef ? edgeRefWithTopo(hit.edgeRef, hit.topoId) : undefined;
    if (edgeRef && !hit.componentId && hit.topoId) {
      edgeRef.curveKind ??= snap?.bodies.find(b=>b.id===hit.bodyId)?.edgeGroups?.find(e=>e.topoId===hit.topoId)?.curveKind;
    }
    return {
      ...instance,
      kind: "edge",
      id: hit.id,
      bodyId: hit.bodyId,
      topoId: hit.topoId ?? edgeRef?.topoId,
      edgeRef,
      label: "实体边线",
    };
  }
  if (hit.kind === "face") {
    const face = hit.faceRef ? { ...hit.faceRef, topoId: hit.topoId } : undefined;
    if (face && !hit.componentId && hit.topoId) {
      const kind = snap?.bodies.find(b=>b.id===hit.bodyId)?.faceGroups?.find(f=>f.topoId===hit.topoId)?.surfaceKind;
      if (kind === "cylinder" || kind === "cone" || kind === "sphere" || kind === "torus") face.surfaceKind = kind;
    }
    return {
      ...instance,
      kind: "face",
      id: hit.id,
      bodyId: hit.bodyId,
      faceId: hit.faceId,
      topoId: hit.topoId,
      faceRef: face,
      normal: hit.normal,
      point: hit.point,
      label: "实体面",
    };
  }
  if (hit.kind === "vertex" || hit.kind === "origin") {
    return {
      ...instance,
      kind: "vertex",
      id: hit.id,
      bodyId: hit.bodyId,
      point: hit.vertex ?? hit.point,
      edgeRef: hit.edgeRef,
      sketchId: hit.curveCenter ? snap?.sketch?.id : undefined,
      label: hit.curveCenter ? "实体圆心" : "实体顶点",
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
  if (isStandardPlane(key)) return planeName(key);
  const rp = (snap?.refPlanes ?? []).find((p) => p.id === key);
  return rp?.name ?? key;
}

function showConnectedToolbar(x: number, y: number, total: number, alternate?: () => void) {
  const actions: ContextAction[] = [];
  if (alternate) actions.push({id:"flip",label:"切换相邻面",icon:"flipLoop"});
  if (snap?.sketch) {
    actions.push({id:"sketch:convert",label:"转换实体引用 (" + total + ")",icon:"convert"});
  } else if (!draft && !evalPanel && vpSelection[0]?.kind === "edge") {
    actions.push({id:"feature:fillet",label:"圆角",icon:"fillet"},
      {id:"feature:chamfer",label:"倒角",icon:"chamfer"});
  }
  const selection = vpSelection;
  const doc = snap;
  if (actions.length) showContextToolbar(actions,x,y,id => {
    if (selection !== vpSelection || snap?.docId !== doc?.docId || snap?.revision !== doc?.revision) return;
    if (id === "flip") alternate?.();
    else void runCommand(id);
  });
}

function applyModelGroup(items: SelectionItem[], additive = false) {
  if (!snap?.sketch) {applyViewportSelection(items,true);return;}
  const current = additive ? vpSelection.filter(i=>i.kind==="sketchPoint" || i.kind==="sketchEntity") : [];
  if (!additive && (sketch.selection.length || sketch.selectedPoints.length || sketch.selectedDimId || sketch.selectedRelId)) {
    sketch.selectSegments([]);
  }
  vpSelection = [...current,...items];
  vp.setSelection(vpSelection);
  if (current.length && items.some(i=>i.sketchModel) && managerTab !== "props") {
    managerTab = "props";
    renderManagerTabsOnly();
  }
  renderProps();
  renderBreadcrumbBar();
}

async function selectConnected(hit: ViewportPick, kind: ConnectedKind, x: number,y: number,
    faceId = "", original: SelectionItem[] = [], fallback?: () => void) {
  if (!snap || !hit.topoId) return;
  const {docId,revision} = snap, sketchId = snap.sketch?.id;
  const request = ++groupRequest;
  const current = () => request === groupRequest && snap?.docId === docId &&
    snap.revision === revision && snap.sketch?.id === sketchId;
  try {
    const result = await Solid.selectConnected(docId,revision,kind,hit.topoId,faceId);
    if (!current()) return;
    const body = snap.bodies.find(b => b.id === hit.bodyId);
    if (!body) throw Error("未找到边线所属实体");
    const connected = connectedItems(body,kind,result);
    const members = sketchId ? connected.filter(item => vp.sketchModelItemInPlane(item)) : connected;
    const items = mergeModelSelection(original,members);
    applyModelGroup(items);
    const next = result.otherFaceTopoId;
    const switchFace = next ? () => void selectConnected(hit,kind,x,y,next,original) : undefined;
    showConnectedToolbar(x,y,items.length,switchFace);
    if (kind !== "loop" && members.length === 1) showToast("未找到其他可确认相切的相邻几何",false);
  } catch (err) {
    if (!current()) return;
    if (fallback) fallback();
    else showToast(err,true);
  }
}

// Face + Ctrl-edge narrows the conversion to one boundary. An unrelated edge
// should retain ordinary additive selection, never replace an existing face.
function selectFaceLoop(hit: ViewportPick,ev: CanvasEvent) {
  const face = vpSelection[0];
  if (!ev.ctrl || hit.kind!=="edge" || !hit.topoId || vpSelection.length!==1 ||
      face?.kind!=="face" || !face.topoId || face.bodyId!==hit.bodyId) return false;
  void selectConnected(hit,"loop",ev.clientX,ev.clientY,face.topoId,[],() => {
    const edge = pickToSelectionItem(hit);
    if (!edge) return;
    applyModelGroup([face,edge]);
    showConnectedToolbar(ev.clientX,ev.clientY,2);
  });
  return true;
}

function selectSketchSource(hit: ViewportPick, ev: CanvasEvent) {
  if (selectFaceLoop(hit,ev)) return;
  const item = pickToSelectionItem(hit);
  if (!item) return;
  const target = snap?.sketch && sketch.modelReferenceTarget(snap.sketch,hit);
  if (target && target.model) item.sketchModel = {...target.model, point: target.kind === "point" ? target.point : undefined};
  const prior = ev.ctrl || ev.shift ? vpSelection.filter(i=>i.kind==="edge" || i.kind==="face" || i.kind==="vertex") : [];
  const same = (i: SelectionItem) => i.kind===item.kind && i.bodyId===item.bodyId && i.id===item.id;
  const items = prior.some(same) ? prior.filter(i=>!same(i)) : [...prior,item];
  applyModelGroup(items,ev.ctrl || ev.shift);
  const sources = items.filter(i => i.edgeRef || i.faceRef);
  if (sources.length && !vpSelection.some(i=>i.kind==="sketchPoint" || i.kind==="sketchEntity")) {
    showConnectedToolbar(ev.clientX,ev.clientY,sources.length);
  }
}

// Serialize additive clicks. Accepting immediately after a pick must use
// the new contour, and a late reply cannot edit another draft or revision.
type ProfilePickQueue = { target: FeatureDraft; done: Promise<void>; accept: boolean };
let pendingProfilePick: ProfilePickQueue | undefined;

function queueProfilePick(ev: CanvasEvent, profiles: SketchView[], point: Vec3) {
  if (!snap || !draft) return;
  const { docId, revision } = snap;
  const primary = profiles[0]!;
  const queue: ProfilePickQueue = pendingProfilePick?.target === draft ? pendingProfilePick :
    { target: draft, done: Promise.resolve(), accept: false };
  pendingProfilePick = queue;
  const current = () => queue.target === draft && snap?.docId === docId && snap.revision === revision;
  const done = queue.done.then(async () => {
    if (!current()) return;
    const id = await Solid.pickProfileAt(docId, revision, profiles.map(sk => sk.id), point);
    if (!current() || !draft || !snap) return;
    if (!id) {
      handlePartViewportPick(vp.pickAt(ev.x, ev.y), ev);
      return;
    }
    const ids = selectedCells(primary, draft.contourIds);
    const next = ev.ctrl || ev.shift ? (ids.includes(id) ? ids.filter(v => v !== id) : [...ids, id]) : [id];
    queue.target = draft = {...draft, ...regionPatch(snap.sketches, primary.id, next)};
    schedulePreview();
    renderProps();
  }).catch(error => {
    queue.accept = false;
    if (current()) showToast(error, true);
  });
  queue.done = done;
  void done.then(() => {
    if (pendingProfilePick !== queue || queue.done !== done) return;
    pendingProfilePick = undefined;
    if (queue.accept && current()) void commitFeature();
  });
}

function handlePartViewportPick(hit: ViewportPick | null, ev: CanvasEvent) {
  const additive = ev.shift || ev.ctrl;
  const picked = hit ? pickToSelectionItem(hit) : null;
  if (hit && !draft && !wmDraft && !evalPanel && selectFaceLoop(hit,ev)) return;
  if (!picked) {
    if (!additive) {
      applyViewportSelection([], true);
    }
    return;
  }
  if ((wmDraft?.kind === "gusset" || wmDraft?.kind === "weldBead") && picked.kind === "face") {
    const previous = vpSelection.filter(item => item.kind === "face");
    const index = previous.findIndex(item => item.topoId === picked.topoId);
    if (index >= 0) {
      if (additive) applyViewportSelection(previous.filter((_, i) => i !== index), true);
    } else {
      // Two sequential clicks fill the support pair. A third replaces
      // the second support. Ctrl-click can remove either existing pick.
      applyViewportSelection([...previous.slice(0,1), picked], true);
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
      const isStd = isStandardPlane(it.planeKey);
      treeKeys.push(isStd ? `plane:${it.planeKey}` : `refPlane:${it.planeKey}`);
    } else if (it.kind === "refPoint" || it.kind === "refFrame") {
      treeKeys.push(it.kind + ":" + it.id);
    } else if (it.kind === "surface") {
      treeKeys.push("surface:" + it.id);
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
  const pick = items.at(-1);
  if (draft?.wall || draft?.plastic) {
    if (pick?.kind==="face" && pick.faceRef && pick.topoId) {
      const ref={...pick.faceRef,topoId:pick.topoId,point:pick.point??pick.faceRef.point};
      void pickPlasticFace(draft,ref);
    } else if (!items.length) void pickPlasticFace(draft);
    else showToast(draft.wall?"请选择一个实体面":"请选择一个平面");
    return;
  }
  if (draft?.sheetForm?.edge && draft.sheet && pick) {
    const topoId=pick.topoId ?? pick.id;
    const edge=pickedSheetEdge(topoId);
    const form=draft.sheetForm;
    if(draft.sheetInvalid) {showToast("请先补全成形尺寸");return}
    const next=edge && setFormEdge(draft.sheet,form,edge,topoId);
    const peers=next && supportsSideFlange(form.kind)
      ? sheetTargets(draft.sheet,items.map(i=>i.topoId??i.id)).filter(t=>t.edge!==next.edge) : [];
    if (next && (next.edge!==form.edge||next.segment!==form.segment||peers.length||draft.sheetPeers?.length)) {
      draft={...draft,sheetForm:next,sheetPeers:peers};
      renderProps();
      schedulePreview();
    } else if (!next || next===form) showToast(supportsSideFlange(form.kind)
      ?"请选择直段的自由边或端面":"请选择钣金起边或末边的端面或边线");
    return;
  }
  if (pick && evalPanel === "pmi") { pmiEditor?.pick(pick); return; }
  if (pick && evalPanel === "datum") { datumEditor?.pick(pick); return; }
  if (wmDraft) {
    const faces = items.filter(i => i.kind === "face" && i.faceRef)
      .map(i => ({ ...i.faceRef!, topoId: i.topoId }));
    if (faces.length || !items.length) {
      if (wmDraft.kind === "endCap") updateWeldmentDraft({ capFaces: faces });
      else if (wmDraft.kind === "gusset" || wmDraft.kind === "weldBead") updateWeldmentDraft({ gussetFaces: faces.slice(0,2) });
      else if (wmDraft.kind === "weldmentTrim" && wmDraft.toolKind === "face") updateWeldmentDraft({ toolFaces: faces });
    }
    return;
  }
  if ((pick?.kind === "refFrame" || pick?.kind === "plane") && (evalPanel === "pickPlane" || evalPanel === "relinkPlane")) {
    void selectSketchPlane(planeSupport(pick.planeKey ?? pick.id));
    return;
  }
  if (evalPanel === "measure" && items.length > 0) {
    const last = items[items.length - 1]!;
    const mRef = selectionItemToMeasureRef(last);
    if (mRef) {
      const dup = measureItems.some(x => sameMeasureTarget(x.ref,mRef));
      if (!dup) {
        if (measureItems.length >= 2) measureItems = [measureItems[1]!, { label: measureItemLabel(last), ref: mRef }];
        else measureItems = [...measureItems, { label: measureItemLabel(last), ref: mRef }];
        void runMeasureEvaluation();
      }
    }
    return;
  }

  if (evalPanel === "refAxis" && pick) {
    const patch = axisPick(refAxisDraft, pick);
    if (patch) updateAxisDraft(patch);
    return;
  }

  if (evalPanel === "refPlane" && pick) {
    const patch = planePick(refPlaneDraft, pick);
    if (patch) updatePlaneDraft(patch);
    return;
  }

  if (!draft) return;
  const stop = pickingLimit(draft);
  if (pick && (stop === "vertex" && pick.kind === "refPoint" ||
      stop === "face" && (pick.kind === "refFrame" || pick.kind === "plane"))) {
    draft = { ...draft, ...chooseDatumStop(pick.planeKey ?? pick.id) };
    schedulePreview();
    renderProps();
    return;
  }
  if (["surfaceTrim","surfaceExtend","surfaceOffset","surfaceUntrim","thicken"].includes(draft.kind)) {
    if (pick?.kind === "surface" && pick.id !== draft.editingFeatureId) {
      if (draft.kind === "thicken" && (!snap || !canThicken(snap,pick.id))) return;
      draft = {...draft, sourceFeature:pick.id};
    } else if (draft.kind === "surfaceTrim" && pick?.kind === "plane") draft = {...draft, trimPlane:pick.planeKey ?? pick.id};
    else return;
    schedulePreview();
    renderProps();
  } else if (draft.kind === "fillet" && draft.filletType === "full_round") { // port-part-adv: full-round fillet picks 3 adjacent faces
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
  } else if (draft.kind === "shell" && draft.activeSlot === "walls") {
    if (pick?.kind !== "face") return;
    const id = pick.topoId;
    if (!id) return showToast("请选择具有拓扑标识的实体面", true);
    if (draft.faces.some(f => f.topoId === id)) return showToast("移除面不能设置壁厚", true);
    if (Object.hasOwn(draft.faceThickness ?? {},id)) return;
    draft = { ...draft, faceThickness:{ ...draft.faceThickness, [id]:draft.thickness } };
    schedulePreview();
    renderProps();
  } else if (draft.kind === "shell") {
    const faces = items
      .filter((i) => i.kind === "face" && i.faceRef)
      .map((i) => ({ ...i.faceRef!, topoId: i.topoId }));
    if (faces.length > 0 || items.length === 0) {
      draft = { ...draft, faces };
      schedulePreview();
      renderProps();
    }
  } else if (draft.kind === "draft" || draft.kind === "replaceFace" || draft.kind === "moveFace" || draft.kind === "deleteFace" || draft.kind === "dome" || draft.kind === "wrap" || draft.kind === "splitLine" || draft.kind === "thread") { // port-part-adv
    const faces = items
      .filter((i) => i.kind === "face" && i.faceRef)
      .map((i) => ({ ...i.faceRef!, topoId: i.topoId }));
    if (faces.length > 0 || items.length === 0) {
      draft = { ...draft, faces, targetFaces: faces };
      schedulePreview();
      renderProps();
    }
  } else if (draft.kind === "mirror" || draft.kind === "splitBody") { // port-part-adv
    const pl = items.find((i) => i.kind === "plane" && i.planeKey);
    const fc = items.find((i) => i.kind === "face" && i.faceRef);
    if (pl?.planeKey) {
      draft = {
        ...draft,
        mirrorPlane: isStandardPlane(pl.planeKey) ? pl.planeKey : "Front",
        refPlaneId: !isStandardPlane(pl.planeKey) ? pl.planeKey : undefined,
        mirrorPlaneFace: undefined,
      };
      schedulePreview();
      renderProps();
    } else if (fc?.faceRef) {
      draft = { ...draft, refPlaneId: undefined, mirrorPlaneFace: { ...fc.faceRef, topoId: fc.topoId } };
      schedulePreview();
      renderProps();
    }
  }
}

// Selecting a free edge should make its forming commands available at
// the pointer, regardless of the active CommandManager tab. Suppressed
// or rolled back stock follows the same restrictions as the ribbon.
function sheetSelectionTools(items:SelectionItem[]): ContextAction[] {
  const first=snap?.features[0];
  if(!snap || snap.docType!=="part" || first?.kind!=="sheet" || first.suppressed || first.error ||
      first.rolledBack || snap.features.slice(1).some(f=>!f.suppressed||f.rolledBack)) return [];
  if(!items.length||items.some(t=>t.kind!=="face" && t.kind!=="edge"))return [];
  const faces=snap.bodies[0]?.faceGroups;
  const occupied=items.some(item=>{
    const id=item.topoId??item.id;
    const edge=pickedSheetEdge(id);
    return /:side:(?:near|far):/.test(id) || !!edge && (edge==="near"||edge==="far") &&
      faces?.some(f=>f.topoId===first.id+":"+edge);
  });
  if (occupied) return [{id:"sheet:edit",label:"编辑横向法兰",icon:"properties"}];
  if(items.some(t=>!pickedSheetEdge(t.topoId??t.id)))return [];
  return [{id:"sheet:form:flange",label:"边线法兰",icon:"edgeFlange"},
    {id:"sheet:form:miter",label:"斜接法兰",icon:"miterFlange"}];
}

function showPartSelectionToolbar(clientX: number, clientY: number) {
  const first = vpSelection[0];
  if (!first) return;
  const actions=sheetSelectionTools(vpSelection);
  if (first.kind === "surface") {
    actions.push({id:"surface:trim",label:"剪裁曲面",icon:"surfaceTrim"});
    if ((snap?.surfaces?.length ?? 0) > 1) actions.push({id:"surface:knit",label:"缝合曲面",icon:"surfaceKnit"});
    if (snap && canThicken(snap,first.id)) actions.push({id:"surface:thicken",label:"加厚",icon:"thicken"});
  } else if (first.kind === "face") {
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
    const selected=vpSelection, revision=snap?.revision, docId=snap?.docId;
    showContextToolbar(actions, clientX, clientY, act=>{
      if (selected!==vpSelection || snap?.revision!==revision || snap?.docId!==docId) return;
      void runCommand(act);
    });
  }
}

function openSelectOther(clientX: number, clientY: number) {
  if (!snap) return;
  const {docId, revision} = snap;
  const valid = () => snap?.docId === docId && snap.revision === revision;
  const rect = canvas.getBoundingClientRect();
  const x = clientX-rect.left, y = clientY-rect.top;
  if (snap.sketch) {
    const sk = snap.sketch;
    const candidates = sketch.pickOthers(sk,x,y);
    if (!candidates.length) { showToast("指针下没有草图线段或点",false); return; }
    const choices = candidates.map(({entity:e,point}) => e ? ({
      label: entityKindLabel(e.kind) + (point === undefined ? "" : " · 点 " + (point+1)),
      icon: point === undefined ? e.kind : "point",
      detail: (e.construction ? "构造 · " : "") + e.id,
    }) : { label: "草图原点", icon: "point", detail: "(0, 0)" });
    showSelectOther(choices,canvas,clientX,clientY,{
      preview(i) {
        const c = candidates[i]!;
        vp.setHighlightSketchEntities(sketch.selection,c.entity?.id ?? "",sk,c.point);
      },
      select(i,add) { if (valid()) sketch.selectOther(candidates[i]!,add); },
      close() { vp.setHighlightSketchEntities(sketch.selection,null); },
    });
    return;
  }

  const candidates = vp.pickOthers(x,y);
  if (!candidates.length) { showToast("指针下没有符合当前选择过滤器的几何体",false); return; }
  const units = currentUnits();
  const choices = candidates.map(hit => {
    const {x,y,z} = hit.point;
    const detail = [x,y,z].map(n => +toUserUnit(n,units).toFixed(3)).join(", ") + " " + unitLabel(units);
    const name = hit.componentName ?? snap?.bodies?.find(b => b.id === hit.bodyId)?.name ?? hit.bodyId;
    const kind = hit.kind === "face" ? "面 " + ((hit.faceId ?? 0)+1) :
      hit.kind === "edge" ? "边线" : hit.kind === "vertex" ? "顶点" : hit.kind === "surface" ? "曲面" : "实体";
    return {
      label: name ? kind + " · " + name : kind,
      icon: hit.kind === "edge" ? "line" : hit.kind === "vertex" ? "point" : hit.kind === "face" ? "plane" : "body",
      detail, face: hit.kind === "face",
    };
  });
  showSelectOther(choices,canvas,clientX,clientY,{
    preview(i) { vp.previewOther(candidates[i]!); },
    hide(i) { return valid() && vp.hideOtherFace(candidates[i]!); },
    select(i,add) {
      if (!valid()) return;
      const hit = candidates[i]!;
      const ev: CanvasEvent = {x,y,clientX,clientY,button:0,ctrl:add,shift:false,alt:false,sketch:null};
      if (snap?.docType === "assembly") void handleAssemblyCanvasDown(ev,hit);
      else if ((evalPanel === "pickPlane" || evalPanel === "relinkPlane") && hit.kind === "face") void startSketchFromPick(hit);
      else handlePartViewportPick(hit,ev);
    },
    close() { vp.previewOther(null); },
  });
}

function componentPropertyCommand(cmd: string, source: SnapshotEx, comp: ComponentView): boolean {
  if (cmd !== "properties" && cmd !== "excludeFromBom") return false;
  const { docId, revision, assembly } = source;
  if (comp.patternId || !assembly || snap?.docId !== docId || snap.revision !== revision) return true;
  if (cmd === "excludeFromBom") {
    void Solid.setComponentProperties(comp.id, { excludeFromBom: !comp.excludeFromBom }, docId, revision)
      .then(apply).catch(err => showToast(err, true));
  } else if (!comp.rigid && !comp.flexible) {
    const copies = assembly.components.filter(c => c.patternSourceId === comp.id).length;
    showComponentProperties(comp, copies, async patch => {
      apply(await Solid.setComponentProperties(comp.id, patch, docId, revision));
    });
  }
  return true;
}

function openViewportContextMenu(hit: ViewportPick | null, clientX: number, clientY: number, additive = false) {
  const items: ContextMenuItem[] = [];
  const source = snap;
  let seed: string | null = null;
  if (source?.sketch && sketch.tool === "select") {
    const r = canvas.getBoundingClientRect();
    seed = sketch.pickEntity(source.sketch, clientX-r.left, clientY-r.top);
    const entity = seed && source.sketch.entities.find(e => e?.id === seed);
    if (entity && entity.kind !== "point" && entity.kind !== "text") {
      items.push({ id:"select:chain", label:"选择链", icon:"line" });
    }
  }
  const oldSelection = vpSelection.filter(i=>i.kind==="edge" || i.kind==="face");
  const modelSeed = !seed && hit?.topoId && !hit.componentId && !source?.sketch3d &&
    (!source?.sketch || (sketch.tool==="select" && !vp.sketchFilters.active)) ? hit : null;
  if (modelSeed?.kind==="edge") items.push({id:"select:loop",label:"选择环",icon:"selectLoop"});
  if (modelSeed?.kind==="edge" || modelSeed?.kind==="face") {
    items.push({id:"select:tangent",label:"选择相切",icon:"selectTangent"});
  }
  if (snap?.sketch ? sketch.tool === "select" : hit && ["face", "edge", "vertex", "body", "component"].includes(hit.kind)) {
    items.push({ id:"select:other", label:"选择其他…", icon:"select" }, {separator:true});
  }
  if (snap?.sketch) {
    if (sketch.canQuickSnap) items.push({ id:"sketch:quickSnaps",label:"快速捕捉",shortcut:"›" });
    items.push({ id:"sketch:numeric", label:"草图数字输入", checked:sketchPreferences().numericInput });
    if (sketch.hasChain) items.push({ id: "sketch:endChain", label: "结束链", icon: "line" });
    if (sketch.tool !== "select") items.push({ id:"sketch:select", label:"选择", icon:"select", shortcut:"Esc" }, {separator:true});
    items.push(
      { id: "sketch:finish", label: "退出并保存草图", icon: "exitSketch" },
      { id: "sketch:cancel", label: "放弃草图修改", icon: "cancel" },
      { heading: "草图工具" },
      { id: "sketch:dimension", label: "智能尺寸", icon: "dimension", shortcut: "D" },
      { id: "sketch:trim", label: "强力剪裁", icon: "trim" },
      { id: "sketch:offset", label: "等距实体", icon: "offset" },
      { id: "sketch:convert", label: "转换实体引用", icon: "convert" },
    );
    if (sketch.selection.length > 0) {
      items.push(
        { heading: "所选实体" },
        { id: "sketch:construction", label: "切换构造几何体", icon: "construction" },
        { id: "edit:delete", label: "删除所选实体", icon: "trash", shortcut: "Del", danger: true },
      );
    }
  } else if (snap?.docType === "assembly" && hit?.componentId) {
    items.push(
      {id:"view:fit",label:"适合窗口",icon:"viewFit",shortcut:"F"},
      {id:"evaluate:measure",label:"测量",icon:"measure"},
    );
  } else if (hit?.kind === "surface") {
    const picked = pickToSelectionItem(hit);
    if (picked) applyViewportSelection([picked],true);
    openTreeContextMenu(hit.id, "surface", clientX, clientY);
    return;
  } else if (hit && hit.kind === "face") {
    const picked = pickToSelectionItem(hit);
    if (!draft && !evalPanel && picked && !vpSelection.some((s) => s.kind === picked.kind && s.id === picked.id)) {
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
    if (!draft && !evalPanel && picked && !vpSelection.some((s) => s.kind === picked.kind && s.id === picked.id)) {
      applyViewportSelection([picked], true);
    }
    items.push(
      { id: "feature:fillet", label: "圆角…", icon: "fillet" },
      { id: "feature:chamfer", label: "倒角…", icon: "chamfer" },
      { id: "ref:axis", label: "以此边线建基准轴", icon: "refAxis" },
      { id: "ref:point", label: "以此边线建参考点", icon: "refPoint" },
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
  let isolateId = "";
  let propertyOwner: ComponentView | undefined;
  if (source?.isolation && viewportVisibilityReady()) {
    items.push({ separator: true }, { id: "vis:exitIsolation", label: "退出孤立", icon: "done", shortcut: "Esc" });
  } else if (source && hit && viewportVisibilityReady()) {
    if (source.assembly && hit.componentId) {
      const leaf = source.assembly.leaves?.find(c => c.id === hit.componentId);
      const owner = source.assembly.components.find(c => c.id === (leaf?.ownerId ?? hit.componentId));
      if (owner && !owner.hidden && !owner.suppressed) isolateId = owner.id;
      if (owner && !owner.hidden && !owner.suppressed && !owner.patternId) {
        propertyOwner = owner;
        items.push({ separator:true }, { id:"vis:toggle:component:" + owner.id, label:"隐藏零部件", icon:"eye", shortcut:"Tab" },
          ...componentPropertyItems(owner));
      }
    } else if (hit.bodyId && source.docType === "part" && source.bodies?.some(b => b.id === hit.bodyId && !b.hidden)) {
      isolateId = hit.bodyId;
      items.push({ separator:true }, { id:"vis:toggle:body:" + hit.bodyId, label:"隐藏实体", icon:"eye", shortcut:"Tab" });
    }
  }
  if (source && isolateId && chosenForIsolation(source, isolateId).length) {
    items.push({ id: "vis:isolate", label: "孤立", icon: "hideShow" });
  }
  showContextMenu(items, clientX, clientY, (cmd, e) => {
    if (source && propertyOwner && componentPropertyCommand(cmd, source, propertyOwner)) return;
    if (cmd === "vis:isolate") { isolateItem(source, isolateId); return; }
    if (cmd === "vis:exitIsolation") { void changeIsolation("exit", [], source); return; }
    if (cmd.startsWith("vis:toggle:") && (snap?.docId !== source?.docId || snap?.revision !== source?.revision)) return;
    if (modelSeed && (cmd==="select:loop" || cmd==="select:tangent")) {
      if (snap?.docId!==source?.docId || snap?.revision!==source?.revision) return;
      const kind = cmd==="select:loop" ? "loop" : modelSeed.kind==="edge" ? "tangent_edges" : "tangent_faces";
      const add = additive || e.ctrlKey || e.metaKey;
      void selectConnected(modelSeed,kind,clientX,clientY,"",add ? oldSelection : []);
      return;
    }
    if (cmd === "select:chain" && source?.sketch && seed) {
      const add = additive || e.ctrlKey || e.metaKey;
      void Solid.sketchChain(source.docId, source.revision, source.sketch.id, seed).then(chain => {
        if (sketch.tool !== "select" || snap?.docId !== source.docId ||
          snap.revision !== source.revision || snap.sketch?.id !== source.sketch?.id) return;
        sketch.selectSegments(chain.entityIds,add);
        if (chain.branches?.length) showToast("已选至分支点，可按住 Ctrl 继续选择",false);
      }).catch(err => showToast(err,true));
      return;
    }
    if (cmd === "select:other") { openSelectOther(clientX,clientY); return; }
    if (cmd === "sketch:numeric") {
      const settings = getAppSettings();
      settings.sketch.numericInput = !settings.sketch.numericInput;
      applyAppSettings(settings);
      return;
    }
    if (cmd !== "sketch:quickSnaps") { void runCommand(cmd); return; }
    const choices: ContextMenuItem[] = Object.entries(quickSnapNames).map(([id,label]) => ({
      id,label,checked:sketch.quickSnap === id,
    }));
    showContextMenu([
      { id:"auto", label:"自动捕捉", checked:!sketch.quickSnap }, { separator:true },
      ...choices, { separator:true }, {id:"app:settings",label:"几何关系和捕捉选项…"},
    ],clientX,clientY,id => {
      if (id === "app:settings") openSettingsModal();
      else sketch.setQuickSnap(id === "auto" ? null : id as QuickSnap);
    });
  });
}

// ---- Boot & Snapshot Application ------------------------------------------

// The first native call can race WebView startup. Retry only the idempotent
// preference write, never a modeling command or a document mutation.
async function syncInitialViews() {
  const enabled = gbViewsEnabled();
  for (const timeout of [6000, 15000]) {
    const controller = new AbortController();
    const timer = window.setTimeout(() => controller.abort(), timeout);
    try {
      await Solid.setGBViews.with({ signal: controller.signal })(enabled);
      return;
    } catch (error) {
      if (!controller.signal.aborted) throw error;
    } finally {
      window.clearTimeout(timer);
    }
  }
  throw new Error("与桌面服务同步视图设置超时");
}

async function boot() {
  if(nativeCanvas){
    listenNative(nativeAction,showToast);
    await syncNative("catalog",{groups:COMMAND_GROUPS,labels:TAB_LABELS,icons:ICON_SVG});
  }
  document.documentElement.dataset.boot = "preferences";
  initMacOSUI({
    onThemeChange(theme) {
      vp.setNativeAppearance(theme);
    },
    onBackdropChange(enabled) {
      vp.setNativeVibrancy(enabled);
    },
    onAutoScenePreset(preset) {
      scenePreset = preset;
      vp.setScenePreset(preset);
      if (snap) {
        renderHeadsUp();
        renderLeftPanels();
      }
    },
  });
  initWindowsUI({
    onThemeChange(theme) {
      vp.setNativeAppearance(theme);
    },
    onBackdropChange(enabled) {
      vp.setNativeVibrancy(enabled);
    },
    onAutoScenePreset(preset) {
      scenePreset = preset;
      vp.setScenePreset(preset);
      if (snap) {
        renderHeadsUp();
        renderLeftPanels();
      }
    },
  });
  applyAppSettings();
  let policy=displayPolicy();
  await Solid.configureViewport(policy);
  if(nativeCanvas) await syncNative("settings",settingsPages());
  let preferredSide = sidePlane();
  await syncInitialViews();
  let preferSolidWorks = getAppSettings().defaultSolidWorks;
  let verifyExport = getAppSettings().verifyExactExport;
  await Promise.all([Solid.setDefaultSolidWorks(preferSolidWorks), Solid.setVerifyExactExport(verifyExport)]);
  onAppSettingsChange(() => {
    const { defaultSolidWorks: nextSave, verifyExactExport } = getAppSettings();
    if (verifyExport !== verifyExactExport) {
      verifyExport = verifyExactExport;
      void Solid.setVerifyExactExport(verifyExport).catch(error => showToast(error, true));
    }
    if (preferSolidWorks !== nextSave) {
      preferSolidWorks = nextSave;
      void Solid.setDefaultSolidWorks(nextSave).catch(error => showToast(error, true));
    }
    const nextPolicy=displayPolicy();
    if (JSON.stringify(policy)!==JSON.stringify(nextPolicy)) {
      policy=nextPolicy;
      void Solid.configureViewport(policy).then(()=>Solid.state()).then(state=>{
        if (policy===nextPolicy && state.docId===snap?.docId && state.revision===snap.revision) apply(state);
      }).catch(showToast);
    }
    if(nativeCanvas) void syncNative("settings",settingsPages());
    displayStyle = getAppSettings().displayStyle;
    sketch.resetInputSize();
    const next = sidePlane();
    if (next === preferredSide) { if (snap) render(); return; }
    const old = preferredSide;
    preferredSide = next;
    void Solid.setGBViews(gbViewsEnabled()).catch(error => showToast(error,true));
    // Only update transient UI state. An existing sketch, feature or drawing
    // can still refer to the other side and must keep its original basis.
    if (mirrorDraft.standardPlane === old) mirrorDraft.standardPlane = next;
    if (asmFeatureDraft.standardPlane === old) asmFeatureDraft.standardPlane = next;
    if (sectionCfg.plane === old) {
      sectionCfg = { ...sectionCfg, plane:next, normal:sectionPlaneNormal(next), offset:-sectionCfg.offset };
      vp.setSectionView(sectionCfg);
      if (sectionCfg.enabled && snap?.assembly) void applyAssemblySectionSlice();
    }
    if (vpSelection.some(it => it.planeKey === old)) {
      vpSelection = vpSelection.filter(it => it.planeKey !== old);
      vp.setSelection(vpSelection);
    }
    selectedTreeKeys = selectedTreeKeys.filter(key => key !== "plane:" + old);
    if (selectedTreePrimary === "plane:" + old) selectedTreePrimary = selectedTreeKeys[0] ?? "";
    vp.syncStandardSide();
    render();
  });
  if(!nativeCanvas){initManagerResizer(); bindChrome();}
  window.addEventListener("keydown", onKey);
  window.addEventListener("keyup", e => {
    if (["Tab", "Shift", "Control"].includes(e.key)) stopRevealing();
  }, true);
  window.addEventListener("blur", stopRevealing);
  canvas.addEventListener("pointerdown", revealPointer, true);
  const modifiers = (e: KeyboardEvent) => {
    if (snap?.sketch && ["Control","Meta","Shift"].includes(e.key)) {
      sketch.updateModifiers(e.ctrlKey || e.metaKey, e.shiftKey);
    }
  };
  window.addEventListener("keydown", modifiers);
  window.addEventListener("keyup", modifiers);

  document.documentElement.dataset.boot = "state";
  snap = (await Solid.state()) as SnapshotEx;
  expandViewportTriangles(snap.bodies ?? []);
  document.documentElement.dataset.boot = "scene";
  lastDocId = snap.docId || "";
  lastDocType = (snap.docType as DocKind) || "part";
  if (lastDocType === "assembly") tab = "assembly";
  else if (lastDocType === "drawing") tab = "drawingLayout";
  else if (snap.sketch) { tab = "sketch"; managerTab = "props"; }
  cachedBodies = snap.bodies ?? [];
  cachedSurfaces = snap.surfaces ?? [];
  lastBodyRev = snap.bodyRev || 1;
  render();
  // A part restored before the first snapshot has no document-switch
  // event. Use its bounds immediately, without adding a fictitious view
  // to Previous View. Leave active sketch camera transitions alone.
  if (lastDocType==="part" && !snap.sketch && !snap.sketch3d && (cachedBodies.length || cachedSurfaces.length)) {
    vp.fit("all",false);
  }
  dismissLaunchSplash();

  events.command.on(runCommand);

  // Single-flight serialized sync for real-time MCP / external document updates.
  // Never drop events when rev <= snap.revision (a document switch or undo can
  // land on a lower revision), and refetch full state if a switched doc omitted bodies.
  let docSyncPromise: Promise<void> | null = null;
  let docSyncQueued = false;
  const syncDocumentFromBackend = (): Promise<void> => {
    if (docSyncPromise) {
      docSyncQueued = true;
      return docSyncPromise;
    }
    docSyncPromise = (async () => {
      try {
        do {
          docSyncQueued = false;
          let next = (await Solid.stateFor(lastBodyRev)) as SnapshotEx;
          if (
            snap &&
            next.docId === snap.docId &&
            next.revision === snap.revision &&
            (next.docType || "part") === (snap.docType || "part")
          ) {
            continue;
          }
          const switched = (next.docId || "") !== lastDocId || ((next.docType as DocKind) || "part") !== lastDocType;
          if (switched && next.bodiesOmitted) {
            next = (await Solid.state()) as SnapshotEx;
          }
          apply(next);
        } while (docSyncQueued);
      } finally {
        docSyncPromise = null;
      }
    })();
    return docSyncPromise;
  };
  events.documentOpening.on(async started => {
    if (!started) {
      await docSyncPromise?.catch(() => {});
      await afterOpeningFrame();
    }
    externalOpens = Math.max(0, externalOpens + (started ? 1 : -1));
    guardOpenInput();
  });
  events.documentChanged.on(async revision => {
    // OpenPath already returns the full mesh. Wait for its result before
    // deciding whether a concurrent external edit still needs a fetch.
    if (openingDocument) await openingDocument.catch(() => {});
    if (revision !== snap?.revision) void syncDocumentFromBackend();
  });

  // Expose live viewport/drawing visual capture hook for MCP `inspect(what="snapshot")`.
  (window as unknown as {
    __openSolidCapture?: (opts?: CaptureViewportOptions) => Promise<CaptureViewportResult | { error: string }>;
  }).__openSolidCapture = async (opts: CaptureViewportOptions = {}) => {
    // Ensure the frontend has applied the exact document & revision requested by MCP
    // before reading back the WebGL canvas or 2D drawing SVG (prevents stale-frame races).
    const wantDoc = opts.expectedDocId || "";
    const wantRev = opts.expectedRevision;
    const isSynced = () =>
      !!snap &&
      (!wantDoc || snap.docId === wantDoc) &&
      (wantRev === undefined || snap.revision === wantRev);

    // Share an in-flight fetch without queueing a duplicate mesh transfer.
    // The backend has already committed the requested revision. One fresh
    // read after any older fetch completes is enough to detect a conflict.
    const syncedNow = !!docSyncPromise || !isSynced();
    if (docSyncPromise) await docSyncPromise;
    if (!isSynced()) await syncDocumentFromBackend();
    if (!isSynced()) return { error: "stale" };
    // A live capture tagged with a committed revision cannot include trial poses.
    if (asmDragStarted && isCurrentDragDocument(asmDragStarted)) return { error: "正在拖动零部件" };

    const stage = document.getElementById("drawing-stage");
    const svg = stage && !stage.hidden ? stage.querySelector<SVGSVGElement>("svg") : null;
    if (svg) {
      if (syncedNow) {
        await new Promise((r) => requestAnimationFrame(() => r(undefined)));
        if (!isSynced()) return { error: "stale" };
      }
      const width = Math.max(64, Math.min(2048, Math.round(opts.width ?? 768)));
      const height = Math.max(64, Math.min(2048, Math.round(opts.height ?? 576)));
      const reqFormat = opts.format ?? "jpeg";
      const quality = Math.max(0.1, Math.min(1, opts.quality ?? 0.82));
      const clone = svg.cloneNode(true) as SVGSVGElement;
      if (!clone.getAttribute("xmlns")) clone.setAttribute("xmlns", "http://www.w3.org/2000/svg");
      const vb = svg.viewBox?.baseVal;
      const srcW = vb && vb.width > 0 ? vb.width : svg.clientWidth || width;
      const srcH = vb && vb.height > 0 ? vb.height : svg.clientHeight || height;
      clone.setAttribute("width", String(srcW));
      clone.setAttribute("height", String(srcH));
      const svgXml = new XMLSerializer().serializeToString(clone);
      const blob = new Blob([svgXml], { type: "image/svg+xml;charset=utf-8" });
      const url = URL.createObjectURL(blob);
      try {
        const img = await new Promise<HTMLImageElement>((resolve, reject) => {
          const el = new Image();
          el.onload = () => resolve(el);
          el.onerror = () => reject(new Error("Failed to rasterize drawing SVG"));
          el.src = url;
        });
        const out = document.createElement("canvas");
        out.width = width;
        out.height = height;
        const ctx = out.getContext("2d");
        if (!ctx) throw new Error("2D canvas context unavailable for drawing capture");
        ctx.fillStyle = "#ffffff";
        ctx.fillRect(0, 0, width, height);
        const scale = Math.min(width / srcW, height / srcH);
        const dw = Math.round(srcW * scale);
        const dh = Math.round(srcH * scale);
        ctx.drawImage(img, Math.round((width - dw) / 2), Math.round((height - dh) / 2), dw, dh);
        const reqMime = reqFormat === "png" ? "image/png" : reqFormat === "webp" ? "image/webp" : "image/jpeg";
        let dataUrl = reqMime === "image/png" ? out.toDataURL("image/png") : out.toDataURL(reqMime, quality);
        let mimeType = reqMime;
        if (reqMime === "image/webp" && !dataUrl.startsWith("data:image/webp")) {
          dataUrl = out.toDataURL("image/jpeg", quality);
          mimeType = "image/jpeg";
        }
        return { dataUrl, width, height, mimeType, renderer: "svg", view: opts.view ?? "current" };
      } finally {
        URL.revokeObjectURL(url);
      }
    }
    return vp.captureSnapshot(opts);
  };

  document.documentElement.dataset.boot = "ready";
  // A native Home dialog owns recovery and file choices on desktop. Catch an
  // OS/MCP open between the first state request and listener registration.
  if (nativeCanvas) {
    if (snap.docType === "home") await syncDocumentFromBackend();
    return;
  }
  const recovery = await Solid.listRecovery().catch(() => []);
  if (recovery.some((entry) => !entry.backup)) {
    showToast("发现自动恢复副本，可在「文件 → 恢复文档」中打开");
  } else if (snap.docType === "part" && snap.sketches.length === 0 && snap.features.length === 0 && snap.bodies.length === 0 && !snap.surfaces?.length) {
    showToast("选择基准面绘制草图，或从「钣金」创建折弯件", false);
  }
}

function resetTransientWorkspaceState() {
  beforeSupportPick=null;
  pendingPlacement=null;
  closeSizeEditor();
  closeDatumEditor();
  measureFrameId = "";
  measureVersion++;
  stopExplodeAnimation();
  hideQuickMatesBar();
  draft = null;
  wmDraft = null; // port-weldments
  weldProfile=undefined;
  activeSketchAdvPM = null;
  curve3DDraft = null;
  draftAnalysisResult = null;
  evalShadingMode = "none";
  clearanceResult = null;
  holeAlignResult = null;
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
  confirmAtCursor = breadcrumbAtCursor = null;
  interferenceSelectedPair = null;
  sectionCfg = { ...sectionCfg, enabled: false, editing: false };
  asmSectionDragPreviewing = false;
  ++asmSectionSeq;
  vp.finishFeaturePreview();
  vp.setDraftAnalysis(null);
  vp.setEvalShadingMode("none");
  vp.setSectionView(null);
  vp.setAssemblySection(null);
  vp.highlightInterferencePair(null);
  vp.setExplodeTriad([], null);
  hideContextToolbar();
}

function apply(nextRaw: Snapshot) {
  checkDocumentBrowser(nextRaw.tabs ?? []);
  expandViewportTriangles(nextRaw.bodies ?? []);
  if (document.querySelector(".other-menu") ||
      (snap?.docId !== nextRaw.docId && document.getElementById("view-orientation-panel"))) hideAllPopups();
  const next = nextRaw as SnapshotEx;
  if (evalPanel === "refPlane" && (refPlaneDraft.docId !== next.docId || refPlaneDraft.revision !== next.revision) ||
      evalPanel === "refAxis" && (refAxisDraft.docId !== next.docId || refAxisDraft.revision !== next.revision)) {
    clearAxisPreview();
    clearPlanePreview();
    evalPanel = null;
    managerTab = next.sketch ? "props" : "tree";
  }
  if (evalPanel === "profile" && snap?.sketchRev !== next.sketchRev) {
    profileResult = null;
    evalPanel = null;
    managerTab = next.sketch ? "props" : "tree";
  }
  const revised = snap?.docId !== next.docId || snap?.revision !== next.revision;
  if (revised) {
    ++quickMateSeq;
    quickMateRefs = [];
    hideQuickMatesBar();
    disposeStudy();
    flatViewSequence++;
    closeFlatView?.();
  }
  if (snap?.docId !== next.docId) document.querySelector<HTMLDialogElement>(".design-dialog[open]")?.close();
  if (revised) document.querySelector<HTMLDialogElement>(".travel-dialog[open]")?.close();
  if (revised) document.querySelector<HTMLDialogElement>(".cam-dialog[open]")?.close();
  if (revised && (asmPanel === "asmMass" || evalPanel === "mass")) {
    measureVersion++;
    if (asmPanel === "asmMass") { asmMassResult = null; asmPanel = null; }
    if (evalPanel === "mass") { massResult = null; evalPanel = null; }
    managerTab = "tree";
  }
  if (evalPanel === "exact" && revised) {
    exactRequest++;
    exactResult = null;
    evalPanel = null;
    managerTab = "tree";
  }
  if (evalPanel === "measure" && snap?.bodyRev !== next.bodyRev) {
    // World picks, in particular vertices, cannot survive a geometry revision.
    measureVersion++;
    measureItems = [];
    measureResult = null;
    measureError = "";
    vpSelection = [];
    vp.setWitnesses([]);
  }
  if (measureFrameId && !next.datums?.some(d => d.id === measureFrameId && !d.error)) {
    measureFrameId = "";
    measureVersion++;
    if (evalPanel === "mass" || evalPanel === "measure") { evalPanel = null; managerTab = "tree"; }
  }
  const docSwitched = (next.docId || "") !== lastDocId || ((next.docType as DocKind) || "part") !== lastDocType;
  const wasSketch = !docSwitched ? (snap?.sketch?.id ?? null) : null;
  const wasSketch3D = !docSwitched ? (snap?.sketch3d?.id ?? null) : null; // port-sketch3d
  if (docSwitched || !next.sketch?.entities?.some(e => e?.projection && e.id === projectionPick)) projectionPick = "";
  if (docSwitched || !next.sketch) activeSketchAdvPM = null; // port-sketch3d

  if (docSwitched) {
    stopRevealing();
    rebuilding = null;
    bodyAppearances = {};
    materialTargetBodyId = "";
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
    cachedSurfaces = next.surfaces ?? [];
    lastBodyRev = next.bodyRev || 1;
  } else if (next.bodiesOmitted) {
    next.bodies = cachedBodies;
    next.surfaces = cachedSurfaces.map(s => {
      const owner = next.features.find(f=>f.id===s.featureId);
      return owner ? {...s,name:owner.name,hidden:owner.hidden} : s;
    });
    cachedSurfaces = next.surfaces;
  } else {
    cachedBodies = next.bodies ?? [];
    cachedSurfaces = next.surfaces ?? [];
    lastBodyRev = next.bodyRev || lastBodyRev;
  }

  if (evalPanel === "material" && snap?.bodyRev !== next.bodyRev && materialTargetBodyId) {
    // The same ordinal may name another solid after a history edit.
    evalPanel = null;
    managerTab = "tree";
    materialTargetBodyId = "";
  }
  if (!docSwitched && next.docType === "part") {
    for (const id of Object.keys(bodyAppearances)) {
      if ((snap?.bodyRev !== next.bodyRev && snap?.bodyRev !== next.geometryFromRev) || (snap?.bodyMaterials?.[id] ?? snap?.material?.id) !== (next.bodyMaterials?.[id] ?? next.material?.id)) {
        delete bodyAppearances[id];
      }
    }
  }
  const displayEdit = !docSwitched && next.geometryFromRev != null && next.geometryFromRev === snap?.bodyRev;
  snap = next;
  if (displayEdit && !next.assembly && vpSelection.length) {
    const hidden = new Set((next.bodies ?? []).filter(b => b.hidden).map(b => b.id));
    const sheets = new Set(next.surfaces?.filter(b => b.hidden).map(b => b.featureId));
    const kept = vpSelection.filter(it => !(it.bodyId && hidden.has(it.bodyId)) && !(it.kind === "surface" && sheets.has(it.id)));
    if (kept.length !== vpSelection.length) {
      hideContextToolbar();
      applyViewportSelection(kept, false);
    }
  }
  if (wasSketch && wasSketch !== next.sketch?.id) {
    vpSelection = vpSelection.filter(item => item.sketchId !== wasSketch);
  }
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
  // port-sketch3d: Switch manager tab on entering/exiting 3D Sketch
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
  if(nativeCanvas){void syncNative("notice",text);return}
  toast($("#toast"), t(text), warn);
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
    } else if (/^ref(Axis|Frame|Point):/.test(key)) {
      out.add(key.slice(key.indexOf(":") + 1));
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
      ? (asmPanel==="mate" && mateDraft.transmissionPanel ? "transmission:"+mateDraft.kind :
        asmPanel === "pattern" ? (patternDraft.kind === "circular" ? "circularPattern" : "linearPattern") : asmPanel ?? "")
      : docType === "drawing"
        ? (drwPanel === "sheetFormat" ? "sheetProps" : drwPanel === "tool" ? drwToolOpts.tool : drwPanel ?? "")
        : wmDraft ? "weld:"+wmDraft.kind
        : draft?.plastic ? "plastic:"+draft.plastic.kind : draft?.wall ? "plastic:wall"
        : draft?.sheetForm ? "sheet:form:"+draft.sheetForm.kind
        : (draft ? draft.network ? "surface:network" : activeFeatureCommand(draft.kind,draft.op) : evalPanel ?? "");
  return {
    snapshot: snap!,
    tab,
    selected: selectedTreePrimary,
    selectedKeys: selectedTreeKeys,
    expandedKeys: Array.from(expandedKeys),
    filter: nativeCanvas?"":$<HTMLInputElement>("#tree-filter")?.value ?? "",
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
  renderIsolation(snap);
  if (snap.docType === "home") {
    vp.releaseDisplay();
    drawingCanvas?.dispose();
    drawingCanvas = null;
    $("#drawing-stage").hidden = true;
    Object.assign(canvas.dataset, { kind: "home", doc: "", revision: snap.revision, features: 0, components: 0 });
    scheduleNative();
    return;
  }
  if (asmPanel !== "motion") disposeStudy();
  pages.bind(snap,displayPolicy());
  if (snap.drawing) vp.releaseDisplay();
  // A document already open at launch reaches render without going through apply.
  const planes = planeVisibilityByDocument.get(snap.docId) ?? defaultStandardPlanesVisible(snap);
  if (planes !== visibility.planes) visibility = { ...visibility, planes };
  if (drwPanel !== "geometric" && drwPanel !== "datumTag" && drwPanel !== "surfaceFinish" && controlEditor) {
    controlEditor.dispose();
    controlEditor = null;
    if (drwTool === "control") drwTool = "select";
  }
  if (drwPanel !== "modelItems" && modelItems) { modelItems.dispose(); modelItems=null; }
  if (evalPanel !== "pmi" && pmiEditor) closeSizeEditor();
  if (evalPanel !== "datum" && datumEditor) closeDatumEditor();
  if (evalPanel !== "refPlane") clearPlanePreview();
  if (evalPanel !== "refAxis") clearAxisPreview();
  if (evalPanel !== "measure") vp.setWitnesses([]);
  if (sectionCfg.enabled && !!sectionCfg.editing !== (evalPanel === "section")) {
    sectionCfg = { ...sectionCfg, editing: evalPanel === "section" };
    vp.setSectionView(sectionCfg);
  }
  const mass = evalPanel === "exact" ? exactResult?.massProperties :
    asmPanel === "asmMass" ? asmMassResult : evalPanel === "mass" ? massResult : null;
  const massFrame = evalPanel === "exact" ? exactResult?.frameId : measureFrameId;
  const frame = massFrame ? snap.datums?.find(d => d.id === massFrame && !d.error) : undefined;
  vp.setMassCenter(mass?.centerOfMass && mass.mass && (!massFrame || frame) && !snap.assembly?.explodeFactor
    ? worldPoint(mass.centerOfMass, frame) : null);
  const units = currentUnits();
  const docType = snap.docType || "part";

  if(!nativeCanvas){
  $("#view-name").textContent = "*" + t(currentViewName.replace(/^\*/, ""));
  renderTopBar(
    {
      snapshot: snap,
      displayStyle,
      visibility,
      needsRebuild: false,
      platform: snap.platform,
    },
    (cmd) => void runCommand(cmd),
    currentUIOptions,
  );

  renderDocTabs($("#doc-tabs"), snap.tabs ?? [], {
    onSwitch(docId) {
      void sketch.finishDrag(true).then(() => Solid.switchTab(docId)).then(apply).catch((err) => showToast(err, true));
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

  // port-assembly-ext: ISO/GB Toolbox browser inside Task Pane Library tab when editing an assembly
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

  }else{syncFilterBar();renderProps();scheduleNative()}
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
    if(sheetTabsEl) sheetTabsEl.hidden = false;

    const dc = ensureDrawingCanvas();
    dc.setSheet(snap.drawing ?? null);
    dc.setTool(drwTool);
    dc.setSelected(drwSelected?.kind ?? null, drwSelected?.id ?? null);
    drwStage.dataset.doc = snap.docId;
    drwStage.dataset.revision = String(snap.revision);

    if (snap.drawing && sheetTabsEl) {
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
    if(sheetTabsEl) sheetTabsEl.hidden = true;

    vp.setSnapshot(snap, bodyAppearances);
    vp.setVisibility({
      planes: evalPanel === "pickPlane" || evalPanel === "relinkPlane" || visibility.planes,
      refPlanes: evalPanel === "pickPlane" || evalPanel === "relinkPlane" || (planeVisibilityByDocument.get(snap.docId) ?? !snap.sketch),
      axes: visibility.axes,
      origin: visibility.origin,
      sketches: visibility.sketches,
      grid: sketchPreferences().showGrid,
      dimensions: visibility.dimensions,
      relations: visibility.relations,
      hiddenIds: expandHiddenIdsForViewport(snap.hiddenIds),
    });
    vp.setDisplayStyle(displayStyle);
    vp.setSelection(vpSelection);
    vp.setSketchMode(docType === "part" ? (snap.sketch ?? null) : null, true);
    sketch3d.sync(docType === "part" ? snap : null); // port-sketch3d

    if (docType === "assembly") {
      const dragAllowed = evalPanel !== "measure" && evalPanel !== "section" && (asmPanel === null || (asmPanel === "move" && moveDraft.freeDrag));
      vp.setAssemblyDragEnabled(dragAllowed);
      vp.highlightComponents(selectedAsmCompIds);
      vp.highlightInterferencePair(interferenceSelectedPair);
      syncExplodeTriadToViewport();
      motionEditor?.redisplay();
    } else {
      vp.setAssemblyDragEnabled(false);
      vp.highlightComponents([]);
      vp.highlightInterferencePair(null);
      vp.setExplodeTriad([], null);
      vp.setAssemblySection(null);
    }
    renderDimLabels();
  }
  if(!nativeCanvas) $("#sketch-hud").hidden = true;
}

function renderTopCommandBar() {
  if(nativeCanvas){scheduleNative();return}
  if (!snap) return;
  const cmdRoot = $("#commands");
  const tabsRoot = $("#tabs");
  cmdRoot.replaceChildren();
  tabsRoot.replaceChildren();
  renderCommandBar(cmdRoot, tabsRoot, currentUIOptions(), (cmd) => void runCommand(cmd));
}

function designActions({ docId, revision }: Snapshot): DesignActions {
  return {
    async change(input) {
      const next = await Solid.configure(input, docId, revision);
      if (snap?.docId !== docId || snap.revision > next.revision) return;
      vpSelection = [];
      selectedFace = null;
      selectedEdges = [];
      vp.setSelection([]);
      apply(next);
    },
    preview: input => Solid.previewConfiguration(input, docId, revision),
    currentCSV: () => Solid.designTableCSV(),
    openCSV: () => Solid.readDesignTable(),
    async exportCSV() {
      const path = await Solid.exportFile("design-csv");
      if (path) showToast("已导出设计表 " + path, false);
    },
    onError: err => showToast(err, true),
  };
}

function renderLeftPanels() {
  if(nativeCanvas){renderProps();scheduleNative();return}
  if (!snap) return;
  renderTreePanel();
  renderProps();
  if (managerTab === "config") {
    renderConfigPanel($("#panel-config"), snap, designActions(snap), !!draft || !!evalPanel);
  }
  renderDimXpertPanel($("#panel-dimxpert"), snap, (sketchId, dimId, val) => {
    void editDimFromDimXpert(sketchId, dimId, val);
  });
  appendSizeManager($("#panel-dimxpert"),snap,sizeActions);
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
  if(nativeCanvas){scheduleNative();return}
  if (!snap) return;
  const filter = $<HTMLInputElement>("#tree-filter")?.value ?? "";

  if (snap.docType === "assembly" && snap.assembly) {
    const source = snap;
    renderAssemblyTree(
      $("#tree"),
      snap.title || "装配体1",
      snap.assembly,
      {
        units: currentUnits(),
        filter,
        selectedKeys: selectedTreeKeys,
        expandedKeys,
        displayPaneOpen,
      },
      {
        select(id, kind, additive) {
          selectTreeKey(kind, id, additive);
          selectedAsmCompIds = selectedTreeKeys
            .filter((k) => k.startsWith("component:"))
            .map((k) => k.slice("component:".length));
          pages.select(selectedAsmCompIds);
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
          void Solid.setComponentAppearance(compId, "", !currentlyTransparent, c.hidden, c.displayStyle || "")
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
        isolating: !!source.isolation,
        isolateComponent(compId) {
          if (source.isolation) void changeIsolation("exit", [], source);
          else isolateItem(source, compId);
        },
        properties(comp) { componentPropertyCommand("properties", source, comp); },
        toggleBom(comp) { componentPropertyCommand("excludeFromBom", source, comp); },
        configure(comp) {
          if (!snap) return;
          const { docId, revision } = snap;
          showComponentConfiguration(comp, async id => {
            apply(await Solid.setComponentConfiguration(comp.id, id, docId, revision));
          });
        },
        setFlexible(compId, enabled) {
          if (!snap?.assembly) return;
          void Solid.setComponentFlexible(compId, enabled, snap.docId, snap.revision)
            .then(apply).catch((err) => showToast(err, true));
        },
        refreshSubassembly(compId) {
          if (!snap?.assembly) return;
          void Solid.refreshSubassembly(compId, snap.docId, snap.revision)
            .then(apply).catch((err) => showToast(err, true));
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
        motionStudy(m) { openMotionStudy(m?.id); },
        driveMate(m) {
          if (!snap?.assembly) return;
          const {docId,revision,assembly}=snap;
          if (asmPanel) closeAssemblyPanel(true);
          showDriveEditor(m,assembly.components,currentUnits(),{
            preview: (driver, degrees) => Solid.previewMateDrive(m.id,driver,degrees,docId,revision),
            present(frame) {
              if (snap?.docId!==docId || snap.revision!==revision) throw new Error("装配已更改，请重新打开配合");
              applyFastAssemblyPose(frame);
            },
            async commit(driver,degrees) {apply(await Solid.driveMate(m.id,driver,degrees,docId,revision));},
            restore() {if (snap?.docId===docId) vp.setSnapshot(snap);}
          });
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
        // port-assembly-ext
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
    annotateAssemblyTreeCapabilities($("#tree"), snap);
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
        ...drawingDimensionActions,
        ...drawingControlActions,
        deleteNote(id) {
          void Solid.deleteDrawingNote(id).then(apply).catch((err) => showToast(err, true));
        },
        deleteCentermark(id) {
          void Solid.deleteCentermark(id).then(apply).catch((err) => showToast(err, true));
        },
        deleteCutListTable(id) { // port-weldments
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
      const key = selectTreeKey(kind, id, additive);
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
      } else if (kind === "sketch3d") { // port-sketch3d
        void Solid.editSketch3D(id).then((s) => {
          selectedTreePrimary = `sketch3d:${id}`;
          selectedTreeKeys = [selectedTreePrimary];
          apply(s);
        }).catch((err) => showToast(err, true));
      } else if (kind === "feature" || (kind === "surface" && id !== "import")) {
        void openEditFeature(id);
      } else if (kind === "refAxis") {
        openRefAxisEditor(id);
      } else if (kind === "refPoint" || kind === "refFrame") {
        openDatumEditor(kind === "refFrame", id);
      } else if (kind === "plane" || kind === "refPlane") {
        void selectSketchPlane(planeSupport(id));
      } else if (kind === "weldment") { // port-weldments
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
      const isHidden = hidden.has(`${kind}:${id}`) || hidden.has(id) ||
        (kind==="surface" && !!snap?.surfaces?.find(s=>s.featureId===id)?.hidden);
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

// The last retained item is the target of F2, Delete and sketch creation.
// Never leave the item just toggled off as the primary selection.
function selectTreeKey(kind: string, id: string, additive = false) {
  const key = canonicalTreeKey(kind, id);
  if (!additive) selectedTreeKeys = [key];
  else if (selectedTreeKeys.includes(key)) selectedTreeKeys = selectedTreeKeys.filter(k => k !== key);
  else selectedTreeKeys = [...selectedTreeKeys, key];
  selectedTreePrimary = selectedTreeKeys.at(-1) ?? "";
  return key;
}

function resolvePlaneByKey(key: string) {
  if (isStandardPlane(key)) return standardPlane(key);
  const frame = snap?.datums?.find(d => d.id === key && d.kind === "refFrame" && !d.error);
  if (frame) return { origin: frame.pos, xdir: frame.xdir, ydir: frame.ydir };
  const rp = (snap?.refPlanes ?? []).find((p) => p.id === key);
  return rp ? { origin: rp.origin, xdir: rp.xdir, ydir: rp.ydir } : null;
}

function syncTreeSelectionToViewport(id: string, kind: string) {
  const bodyIds=selectedTreeKeys.filter(k=>k.startsWith("body:")).map(k=>k.slice("body:".length));
  pages.select(bodyIds);
  if (kind === "surface" || (kind === "feature" && snap?.surfaces?.some(s=>s.featureId===id))) {
    vpSelection = (snap?.surfaces ?? []).filter(s=>s.featureId && (selectedTreeKeys.includes("surface:"+s.featureId) ||
      selectedTreeKeys.includes("feature:"+s.featureId))).map(s=>({kind:"surface",id:s.featureId!,bodyId:s.id,label:s.name}));
    vp.setSelection(vpSelection);
    selectedFace = null;
    selectedEdges = [];
    routeSelectionToActivePanel(vpSelection);
    return;
  }
  if (kind === "refPoint" || kind === "refFrame" || kind === "plane" || kind === "refPlane") {
    // A mixed point + plane or two planes must reach the property editor in
    // selection order, even when the last click removed an unrelated pick.
    const datums = snap?.datums ?? [];
    vpSelection = selectedTreeKeys.flatMap<SelectionItem>(key => {
      if (key.startsWith("plane:") || key.startsWith("refPlane:")) {
        const planeKey = key.slice(key.indexOf(":") + 1);
        const plane = resolvePlaneByKey(planeKey);
        if (!plane || snap?.refPlanes?.some(p => p.id === planeKey && p.error)) return [];
        return [{ kind: "plane", id: planeKey, planeKey, plane, label: planeLabelForKey(planeKey) }];
      }
      const d = datums.find(v => v.kind + ":" + v.id === key && !v.error);
      return d ? [datumItem(d)] : [];
    });
    vp.setSelection(vpSelection);
    selectedFace = null;
    selectedEdges = [];
    if (kind === "refPoint" || kind === "refFrame") {
      routeSelectionToActivePanel(vpSelection);
    } else if (vpSelection.some(p => p.kind === "plane" && p.id === id)) {
      if (evalPanel === "pickPlane" || evalPanel === "relinkPlane") {
        void selectSketchPlane(planeSupport(id));
      }
      if ((draft && pickingLimit(draft) === "face") || evalPanel === "refPlane" || evalPanel === "refAxis") {
        routeSelectionToActivePanel(vpSelection);
      }
    }
  } else if (kind === "material") { // port-part-adv: clicking Material node opens Material Library
    void runCommand("evaluate:material");
    return;
  } else if (kind === "body") {
    vpSelection = bodyIds.map(bodyId=>({kind:"body",id:bodyId,bodyId,label:"实体"}));
    selectedFace = null;
    selectedEdges = [];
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
      void runHistoryAction(id, "suppress");
    } else if (act === "tree:delete") {
      void deleteTreeNode(id, kind);
    } else {
      void runCommand(act);
    }
  });
}

function openTreeContextMenu(id: string, kind: string, clientX: number, clientY: number) {
  const source = snap;
  const key = canonicalTreeKey(kind, id);
  const hidden = expandHiddenIdsForViewport(snap?.hiddenIds);
  const surface = kind === "surface" || kind === "feature" ? snap?.surfaces?.find(s=>s.featureId===id) : undefined;
  const isHidden = hidden.has(key) || hidden.has(id) || !!snap?.datums?.find(d => d.id === id)?.hidden || !!surface?.hidden;
  const items: ContextMenuItem[] = [];

  if (kind === "plane" || kind === "refPlane") {
    items.push(
      { id: "tree:sketch", label: "新建草图", icon: "sketch" },
      { id: "tree:normalTo", label: "正视于", icon: "normalTo" },
      { id: "tree:vis", label: isHidden ? "显示基准面" : "隐藏基准面", icon: "eye" },
    );
    if (kind === "refPlane") {
      if (snap?.refPlanes?.find(p => p.id === id)?.input) {
        items.unshift({ id: "tree:editPlane", label: "编辑基准面…", icon: "refPlane" });
      }
      items.push(
        { id: "tree:rename", label: "重命名", icon: "properties", shortcut: "F2" },
        { separator: true },
        { id: "tree:delete", label: "删除基准面", icon: "trash", danger: true },
      );
    }
  } else if (kind === "refPoint" || kind === "refFrame") {
    const frame = kind === "refFrame";
    const name = frame ? "坐标系" : "参考点";
    items.push({ id: "tree:datum", label: "编辑" + name + "…", icon: frame ? "refCsys" : "refPoint" });
    if (frame) items.push(
      { id: "tree:sketch", label: "在 XY 平面新建草图", icon: "sketch" },
      { id: "tree:normalTo", label: "正视于 XY 平面", icon: "normalTo" },
      { id: "tree:frameMass", label: "在此坐标系计算质量属性", icon: "mass" },
      { id: "tree:frameExport", label: "导出局部坐标 STEP…", icon: "export", disabled: !snap?.exactAvailable });
    else items.push(
      { id: "tree:newAxis", label: "过此点建基准轴…", icon: "refAxis" },
      { id: "tree:newFrame", label: "以此点为原点建坐标系", icon: "refCsys" });
    items.push({ id: "tree:vis", label: (isHidden ? "显示" : "隐藏") + name, icon: "eye" },
      { id: "tree:rename", label: "重命名", icon: "properties", shortcut: "F2" },
      { separator:true }, { id: "tree:delete", label:"删除" + name, icon:"trash", danger:true });
  } else if (kind === "refAxis") {
    if (snap?.refAxes?.find(a => a.id === id)?.input) {
      items.push({ id: "tree:editAxis", label: "编辑基准轴…", icon: "refAxis" });
    }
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
      ...(!snap?.sketch || editingThis ? [{ id: "tree:profile", label: "检查草图", icon: "check" }] : []),
      { id: "tree:vis", label: isHidden ? "显示草图" : "隐藏草图", icon: "eye" },
      ...(!snap?.sketch ? [{ id: "tree:relink", label: "编辑草图平面…", icon: "plane" }] : []),
      { id: "tree:exportDxf", label: "导出 DXF…", icon: "export" },
      { id: "tree:rename", label: "重命名", icon: "properties", shortcut: "F2" },
      { separator: true },
      { id: "tree:delete", label: "删除草图", icon: "trash", danger: true },
    );
  } else if (kind === "sketch3d") { // port-sketch3d: 3D Sketch tree context menu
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
  } else if (kind === "surface" && id !== "import") {
    items.push({id:"tree:surfaceEdit",label:"编辑特征…",icon:"properties"});
  } else if (kind === "material") { // port-part-adv: right-clicking Material node opens Material Library
    void runCommand("evaluate:material");
    return;
  } else if (kind === "curve3d") { // port-part-adv
    items.push(
      { id: "tree:vis", label: isHidden ? "显示 3D 曲线" : "隐藏 3D 曲线", icon: "eye" },
      { separator: true },
      { id: "tree:delete", label: "删除 3D 曲线", icon: "trash", danger: true },
    );
  } else if (kind === "body") {
    items.push(
      { id: "tree:vis", label: isHidden ? "显示实体" : "隐藏实体", icon: "eye" },
      { id: "tree:color", label: "切换外观颜色", icon: "appearance" },
    );
    if (source?.isolation) items.push({ id: "tree:exitIsolation", label: "退出孤立", icon: "done", shortcut: "Esc" });
    else if (source && !isHidden && chosenForIsolation(source, id).length && viewportVisibilityReady()) {
      items.push({ id: "tree:isolate", label: "孤立", icon: "hideShow" });
    }
  } else if (kind === "part") {
    items.push(
      { id: "tree:rename", label: "重命名零件", icon: "properties", shortcut: "F2" },
      { id: "rebuild", label: "重建模型", icon: "rebuild", shortcut: "Ctrl+B" },
      { id: "forceRebuild", label: "强制重建", icon: "rebuild", shortcut: "Ctrl+Q" },
    );
  }
  if (surface) {
    items.unshift({id:"tree:vis",label:isHidden?"显示曲面":"隐藏曲面",icon:"eye"},
      {id:"tree:surfaceTrim",label:"剪裁曲面…",icon:"surfaceTrim"});
    if ((snap?.surfaces?.length ?? 0) > 1) items.splice(2,0,{id:"tree:surfaceKnit",label:"缝合曲面…",icon:"surfaceKnit"});
    if (snap && canThicken(snap,id)) items.splice(2,0,{id:"tree:thicken",label:"加厚…",icon:"thicken"});
  }
  if (["sketch", "sketch3d", "feature", "refPlane", "refAxis", "refPoint", "refFrame"].includes(kind)) { // port-sketch3d
    items.splice(1, 0, { id: "tree:dependencies", label: "父子关系…", icon: "treeMgr" });
  }
  if (items.length === 0) return;

  if (["feature", "sketch", "sketch3d"].includes(kind)) {
    items.unshift({ heading: `特征 (${currentLabelForNode(id, kind)})` });
  }
  showContextMenu(items, clientX, clientY, (act) => {
    if (act === "tree:isolate") isolateItem(source, id);
    else if (act === "tree:exitIsolation") void changeIsolation("exit", [], source);
    else if (act === "tree:surfaceEdit") void openEditFeature(id);
    else if (act === "tree:surfaceKnit") {
      if (!selectedTreeKeys.includes("surface:"+id) && !selectedTreeKeys.includes("feature:"+id)) selectedTreeKeys = ["surface:"+id];
      void runCommand("surface:knit");
    } else if (act === "tree:surfaceTrim" || act === "tree:thicken") {
      selectedTreeKeys = ["surface:"+id];
      void runCommand(act === "tree:thicken" ? "surface:thicken" : "surface:trim");
    } else if (act === "tree:sketch") void selectSketchPlane(planeSupport(id));
    else if (act === "tree:editPlane") openRefPlaneEditor(id);
    else if (act === "tree:editAxis") openRefAxisEditor(id);
    else if (act === "tree:newAxis") openRefAxisEditor(undefined, id);
    else if (act === "tree:datum") openDatumEditor(kind === "refFrame", id);
    else if (act === "tree:newFrame") openDatumEditor(true, undefined, id);
    else if (act === "tree:frameMass") { measureFrameId = id; void runCommand("evaluate:mass"); }
    else if (act === "tree:frameExport") void exportModelFile("step-exact", id).catch(err => showToast(err,true));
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
      else if (kind === "sketch3d") void Solid.editSketch3D(id).then(apply).catch((err) => showToast(err, true)); // port-sketch3d
      else if (kind === "feature") void openEditFeature(id);
    } else if (act === "tree:editSketch") {
      const feat = snap?.features.find((f) => f.id === id);
      if (feat?.sketchId) void Solid.editSketch(feat.sketchId).then(apply).catch((err) => showToast(err, true));
    } else if (act === "tree:suppress") void runHistoryAction(id, "suppress");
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
  if (kind === "sketch3d") return (snap.sketches3d ?? []).find((s) => s.id === id)?.name ?? id; // port-sketch3d
  if (kind === "feature") return snap.features.find((f) => f.id === id)?.name ?? id;
  if (kind === "refPlane") return (snap.refPlanes ?? []).find((p) => p.id === id)?.name ?? id;
  if (kind === "refPoint" || kind === "refFrame") return snap.datums?.find(d => d.id === id)?.name ?? id;
  if (kind === "refAxis") return (snap.refAxes ?? []).find((a) => a.id === id)?.name ?? id;
  return id;
}

function startInlineRenameForNode(id: string, kind: string) {
  const key = canonicalTreeKey(kind, id);
  const currentName = currentLabelForNode(id, kind);
  if(nativeCanvas){
    void nativeDialog("重命名","",undefined,currentName).then(async r=>{if(r.id&&r.value.trim())apply(await Solid.renameItem(kind,id,r.value.trim()))}).catch(showToast);
    return;
  }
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
    if (action !== "inspect" && (snap.sketch || snap.sketch3d || draft)) throw new Error("请先完成当前编辑"); // port-sketch3d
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
  await sketch.finishDrag(true);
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

async function closeProfileGaps(id: string) {
  if (!snap?.sketch || snap.sketch.id !== id) return;
  const {docId,revision} = snap;
  const tol = await askNumber("修复草图轮廓", "最大间隙，范围 0.0001 至 1", 0.1);
  if (tol === null) return;
  if (!(tol > .0001 && tol <= 1)) throw new Error("间隙公差应大于 0.0001 mm 且不超过 1 mm");
  const report = await Solid.repairProfile(docId,revision,id,tol,true);
  const message=[report.joins?`将添加 ${report.joins} 个重合关系，最大间隙 ${+report.maxGap.toPrecision(4)} mm。`:"",
    report.duplicates?`将 ${report.duplicates} 个重复图元转为构造几何，保留原图元。`:"",
    `修复后有 ${report.profiles} 个轮廓和 ${report.holes} 个内孔。`].join("");
  const yes = nativeCanvas ? (await nativeDialog("确认修复轮廓",message,[{id:"apply",label:"应用"}])).id : window.confirm(message);
  if (!yes) return;
  await Solid.repairProfile(docId,revision,id,tol,false);
  apply(await Solid.stateFor(lastBodyRev));
  if (snap?.docId===docId && snap.sketch?.id===id) await checkProfile(id);
}

async function inspectExact(density: number, frame: string, indices?: number[]) {
  if (!snap) return;
  const { docId, revision } = snap;
  const request = ++exactRequest;
  const before = evalPanel;
  try {
    const report = indices?.length
      ? await Solid.inspectExactBodies(density, frame, indices, docId, revision)
      : await Solid.inspectExactInFrame(density, frame);
    if (request !== exactRequest || evalPanel !== before || snap?.docId !== docId || snap.revision !== revision) return;
    exactResult = report;
    asmPanel = null;
    evalPanel = "exact";
    draft = null;
    managerTab = "props";
    render();
  } catch (err) {
    if (request === exactRequest && snap?.docId === docId && evalPanel === before) {
      if (before === "exact") renderProps();
      showToast(err, true);
    }
  }
}

function renderProps() {
  if (!snap) return;
  const stop = snap.docType === "part" && !snap.sketch && !snap.sketch3d ? extrusionVertexMarker(draft, snap.features, snap) : null;
  vp.setExtrusionStop(stop, stop ? (draft?.targetDatumId ? t("终止参考点") : t("终止顶点")) : "");
  if(nativeCanvas){nativeHandlers={};scheduleNative()}
  const panel = nativeCanvas ? null! : $("#panel-props");
  const units = currentUnits();

  vp.preferMateAxis = snap.docType === "assembly" && asmPanel === "mate" &&
    (isMechanical(mateDraft.kind) || mateDraft.kind === "concentric");
  if (snap.docType === "assembly" && snap.assembly) {
    if (renderAssemblyPropsPanel(panel, snap.assembly, units)) return;
  }
  if (snap.docType === "drawing" && snap.drawing) {
    if (renderDrawingPropsPanel(panel, snap.drawing)) return;
  }

  if (wmDraft) { // port-weldments
    managerTab = "props";
    renderManagerTabsOnly();
    bindProperties(renderWeldmentPropertyManager,panel, snap, wmDraft, weldmentCatalogCache, units, {
      update: updateWeldmentDraft,
      commit: () => void commitWeldmentDraft(),
      cancel: cancelFeaturePM,
    });
    return;
  }

  if (evalPanel === "profile" && profileResult) {
    const id = profileResult.sketchId!;
    const repair = snap.sketch?.id===id && profileResult.issues?.some(i=>i.kind==="open_endpoint"||i.kind==="duplicate_overlap")
      ? () => void closeProfileGaps(id).catch(e=>showToast(e,true)) : undefined;
    const close = () => {
      profileResult = null;
      evalPanel = null;
      managerTab = snap?.sketch ? "props" : "tree";
      render();
    };
    bindProperties(renderProfileReport,panel, profileResult,
      issue => void selectProfileIssue(id, issue).catch(err => showToast(err)),
      close,repair);
    if (nativeCanvas) nativeHandlers = {close,repairGaps:repair};
    return;
  }
  if (evalPanel === "exact" && exactResult) {
    bindProperties(renderExactPanel,panel, snap, exactResult, {
      inspect: inspectExact,
      export: (format, indices) => {
        if (indices?.length) {
          void exportModelFile(format, undefined, indices).catch(err => showToast(err, true));
        } else {
          void runCommand(`export:${format}`);
        }
      },
      close: () => {
        exactRequest++;
        exactResult = null;
        evalPanel = null;
        managerTab = "tree";
        render();
      },
    });
    return;
  }

  if (evalPanel === "pickPlane" || evalPanel === "relinkPlane") {
    managerTab = "props";
    renderManagerTabsOnly();
    bindProperties(renderPlanePickPanel,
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
    bindProperties(renderMeasurePanel,
      panel,
      measurementRows(measureItems),
      measureResult,
      units,
      {
        clear() {
          measureItems = [];
          vp.setSelection([]);
          vpSelection = [];
          void runMeasureEvaluation();
        },
        changeMode(i,mode) {
          const item = measureItems[i];
          if (!item) return;
          item.ref = {...item.ref, mode};
          void runMeasureEvaluation();
        },
        remove(i) {
          const removed = measureItems.splice(i,1)[0];
          if (removed) vpSelection = vpSelection.filter(s => s.id !== removed.ref.id);
          vp.setSelection(vpSelection);
          void runMeasureEvaluation();
        },
        close() {
          measureVersion++;
          evalPanel = null;
          managerTab = snap?.sketch ? "props" : "tree";
          render();
        },
      },
      snap?.assembly ? (snap.assembly.explodeFactor > 0 ? "按未爆炸位置测量。收拢后显示测量线。" : "按装配坐标测量。") : "",
      measureError,
    );
    if(!nativeCanvas)addFrameSelector(panel,snap,measureFrameId,id => {
      measureFrameId = id;
      measureResult = null;
      void runMeasureEvaluation();
    });
    return;
  }

  if (evalPanel === "mass" && massResult) {
    managerTab = "props";
    renderManagerTabsOnly();
    bindProperties(renderMassPanel,panel, massResult, units, () => {
      evalPanel = null;
      managerTab = snap?.sketch ? "props" : "tree";
      render();
    });
    if(!nativeCanvas)addFrameSelector(panel,snap,measureFrameId,id => {
      measureFrameId = id;
      void runCommand("evaluate:mass");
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
    if(nativeCanvas)return;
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
          <span>非流形边数</span><span>${checkResult.nonManifoldEdges}</span>
          <span>反向实体</span><span>${checkResult.invertedBodies}</span>
          <span>最小体积</span><span>${checkResult.minVolume.toFixed(2)} mm³</span>
        </div>
      </div>`;
    panel.appendChild(wrap);
    wrap.querySelector("#pm-cancel")!.addEventListener("click", close);
    return;
  }

  // port-part-adv: 3D Curve, Material Library & Draft Analysis PropertyManagers
  if (evalPanel === "curve3d" && curve3DDraft && snap) {
    managerTab = "props";
    renderManagerTabsOnly();
    bindProperties(renderCurve3DPanel,panel, snap, curve3DDraft, {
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
    const { docId, revision } = snap;
    async function changeMaterial(matId: string, bodyId: string) {
      try {
        const next = await Solid.editMaterial(matId, bodyId, docId, revision);
        if (snap?.docId !== docId || snap.revision > next.revision) return;
        apply(next);
        showToast(matId ? "已应用材质" : "已清除材质", false);
      } catch (err) {
        showToast(err, true);
      }
    }
    bindProperties(renderMaterialLibraryPanel,panel, snap, list, selectedMaterialId || snap.material?.id || list[0]?.id || "", materialTargetBodyId, {
      select(id) {
        selectedMaterialId = id;
        renderProps();
      },
      setTargetBody(bodyId) {
        if (snap) selectMaterialTarget(snap, bodyId);
        renderProps();
      },
      apply: changeMaterial,
      clear: bodyId => changeMaterial("", bodyId),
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
    bindProperties(renderDraftAnalysisPanel,panel, draftPullDir, draftReqAngle, draftAnalysisResult, {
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

  if (evalPanel === "section") {
    managerTab = "props";
    renderManagerTabsOnly();
    const presetPlane: SectionPresetPlane =
      sectionCfg.plane === "Top" || sectionCfg.plane === "Right" || sectionCfg.plane === "Left"
        ? sectionCfg.plane
        : "Front";
    bindProperties(renderSectionPanel,
      panel,
      { plane: presetPlane, offset: sectionCfg.offset, flip: sectionCfg.flipped },
      units,
      {
        update(patch) {
          const pl: SectionPresetPlane = patch.plane ?? presetPlane;
          const normal = sectionPlaneNormal(pl);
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
            editing: true,
          };
          asmSectionDragPreviewing = false;
          vp.setSectionView(sectionCfg);
          if (snap?.docType === "assembly") {
            void applyAssemblySectionSlice();
          }
          renderProps();
        },
        ok() {
          evalPanel = null;
          sectionCfg = { ...sectionCfg, editing: false };
          vp.setSectionView(sectionCfg);
          managerTab = "tree";
          confirmAtCursor = null;
          render();
        },
        cancel() {
          evalPanel = null;
          sectionCfg = { ...sectionCfg, enabled: false, editing: false };
          asmSectionDragPreviewing = false;
          ++asmSectionSeq;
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

  if (evalPanel === "pmi" && pmiEditor) {
    managerTab="props";
    renderManagerTabsOnly();
    if(!nativeCanvas)pmiEditor.mount(panel);
    return;
  }

  if (evalPanel === "datum" && datumEditor) {
    managerTab = "props";
    renderManagerTabsOnly();
    if(!nativeCanvas)datumEditor.mount(panel);
    return;
  }

  if (evalPanel === "refAxis") {
    managerTab = "props";
    renderManagerTabsOnly();
    bindProperties(renderRefAxisPanel, panel, snap, refAxisDraft, units, {
      change(key, value, keepFocus) { updateAxisDraft(axisFieldPatch(refAxisDraft, key, value, units), keepFocus); },
      focus(slot) { refAxisDraft.activeSlot = slot; },
      ok() { void commitRefAxis(); },
      cancel() {
        if (savingAxis) return;
        evalPanel = null;
        managerTab = "tree";
        confirmAtCursor = null;
        render();
      },
    });
    queueAxisPreview();
    return;
  }

  if (evalPanel === "refPlane") {
    managerTab = "props";
    renderManagerTabsOnly();
    bindProperties(renderRefPlanePanel, panel, snap, refPlaneDraft, units, {
      update: updatePlaneDraft,
      ok() { void commitRefPlanes(); },
      cancel() {
        evalPanel = null;
        managerTab = "tree";
        confirmAtCursor = null;
        render();
      },
    });
    queuePlanePreview();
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
      update(patch, keepForm) {
        const resetRegions = (draft?.kind === "extrude" || draft?.kind === "revolve") &&
          ((patch.sketchId !== undefined && patch.sketchId !== draft.sketchId) ||
           (draft.kind === "extrude" && patch.op !== undefined && patch.op !== draft.op));
        if (draft?.kind === "shell" && patch.activeSlot && patch.activeSlot !== draft.activeSlot) {
          // Face picks from the previous slot must never become removal faces.
          vpSelection = [];
          selectedFace = null;
          vp.setSelection([]);
        }
        if (draft?.kind === "extrude" && ("endCondition" in patch || "targetFaces" in patch || "targetDatumId" in patch || "targetVertex" in patch)) {
          vpSelection = [];
          selectedFace = null;
          selectedEdges = [];
          vp.setSelection([]);
        }
        const previous = draft;
        draft = { ...draft!, ...patch };
        // Keep queued picks across an independent parameter edit. A new
        // sketch, selection or tool takes precedence over a pending click.
        if (pendingProfilePick && pendingProfilePick.target === previous && !resetRegions &&
          !("contourIds" in patch || "profileSketchIds" in patch || "thin" in patch ||
            "kind" in patch || "activeSlot" in patch || "endCondition" in patch)) {
          pendingProfilePick.target = draft;
        }
        if ((draft.plastic||draft.wall) && patch.faces) showSupportSelection(patch.faces);
        if (draft.sheetForm && (patch.sheetPeers || patch.sheetForm && !keepForm)) showSheetSelection(draft);
        if (resetRegions) {
          draft.profileSketchIds = [];
          draft.contourIds = draft.kind === "extrude" && draft.op === "cut" ? defaultCut(snap?.sketches.find(s => s.id === draft?.sketchId)?.contours ?? []) : undefined;
          if (draft.kind === "extrude") draft.reverse = draft.op === "cut" && shouldReverseCutForSketch(draft.sketchId);
        }
        if (!keepForm && draft.surfaceInvalid && patch.previewVisible === undefined) draft.surfaceInvalid = false;
        syncSelectionFilterToDraft(draft);
        if (patch.op) renderTopCommandBar();
        schedulePreview();
        // Keep focus and ensure blur doesn't swallow OK on a numeric edit.
        if (keepForm) return;
        // A preview toggle must not rebuild the form while a field is midway through an edit.
        if (patch.sheetInvalid === undefined && !(draft.kind === "sheet" && patch.previewVisible !== undefined) &&
            !(draft.surfaceInvalid && patch.previewVisible !== undefined)) renderProps();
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
    const scroll = panel?.querySelector("#pm-f-body")?.scrollTop;
    bindProperties(renderFeaturePanel,panel, snap, draft, handlers);
    if ((draft.kind === "extrude" || draft.kind === "revolve" || draft.kind==="sheet") && scroll) panel.querySelector("#pm-f-body")?.scrollTo(0, scroll);
    return;
  }

  // port-sketch3d: 3D Sketch PropertyManager
  if (snap.sketch3d) {
    managerTab = "props";
    renderManagerTabsOnly();
    bindProperties(renderSketch3DPanel,panel, snap.sketch3d, {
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
      async askNumber(label, initial, unit) {
        const lp = vp.getLastPointer();
        const res = await showInlineDimensionInput({
          label,
          value: unit === "°" ? initial : toUserUnit(initial, currentUnits()),
          unit: unit ?? unitLabel(currentUnits()),
          x: lp.clientX || window.innerWidth * 0.5,
          y: lp.clientY || window.innerHeight * 0.45,
        });
        if (!res) return null;
        return unit === "°" ? res.value : fromUserUnit(res.value, currentUnits());
      },
      finish() { void runCommand("sketch:finish"); },
      cancel() { void runCommand("sketch:cancel"); },
    });
    return;
  }

  if (snap.sketch) {
    // Respect a manual switch to the design tree. The sketch and tool entry
    // handlers already select the PropertyManager when it is needed.
    if (managerTab !== "props" && !activeSketchAdvPM) return;
    const mirror = sketch.mirrorState;
    if (mirror) {
      bindProperties(renderSketchMirrorPanel, panel, mirror, {
        mirrorSources: () => sketch.setMirrorPick("sources"),
        mirrorAxis: () => sketch.setMirrorPick("axis"),
        mirrorConfirm: () => sketch.confirmMirror(),
        mirrorCancel: () => sketch.cancelMirror(),
      });
      return;
    }
    if (activeSketchAdvPM && managerTab !== "props") {
      managerTab = "props";
      renderManagerTabsOnly();
    }
    // port-sketch3d: 2D Advanced Sketch PropertyManagers (Text / Transform / Block / FullyDefine / Patterns)
    if (activeSketchAdvPM) {
      bindProperties(renderSketchAdvPM,panel, activeSketchAdvPM, snap, snap.sketch, {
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
    const modelSelection = modelRelationSelection(snap.sketch);
    bindProperties(renderSketchPanel,panel, snap, snap.sketch, {
      quickSnaps: sketch.canQuickSnap ? {
        mode:sketch.quickSnap, locked:sketch.quickSnapLocked,
        set: (mode,locked) => sketch.setQuickSnap(mode,locked),
      } : undefined,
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
        const point = snap?.sketch?.entities?.find(e => e?.id === id)?.projection?.endpoint;
        showToast(point ? t("在视口单击实体边线的端点") : "单击新的实体边线，按 Esc 取消重选", false);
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
      modelRelationChoices: modelSelection?.choices,
      selectedModelLabel: modelSelection?.label,
      toolOptions: { ...sketchOpts, slotWidth: sketch.slotWidth },
      firstCornerSide: sketch.cornerFirst,
      restoreCorner(id) {
        sketch.selectedDimId = null;
        sketch.selectedRelId = null;
        sketch.setSelection([], []);
        void Solid.deleteEntities([id]).then(apply).catch((err) => showToast(err, true));
      },
      updateToolOptions(patch) {
        sketchOpts = { ...sketchOpts, ...patch };
        if (Object.keys(patch).some(k=>k.startsWith("line"))) sketch.setLineSettings(sketchOpts);
        if (patch.construction !== undefined) sketch.setConstruction(patch.construction);
        if (patch.polygonSides !== undefined) sketch.sides = patch.polygonSides;
        if (patch.polygonInscribed !== undefined) sketch.inscribed = patch.polygonInscribed;
        if (patch.slotFixedWidth !== undefined) sketch.slotFixedWidth = patch.slotFixedWidth;
        if (patch.slotWidth !== undefined) sketch.slotWidth = patch.slotWidth;
        if (patch.offsetDistance !== undefined) sketch.offsetDistance = patch.offsetDistance;
        if (patch.offsetBidirectional !== undefined) sketch.offsetBothSides = patch.offsetBidirectional;
        if (patch.filletRadius !== undefined) sketch.filletRadius = patch.filletRadius;
        if (patch.chamferDistance !== undefined) sketch.chamferDistance = patch.chamferDistance;
        if (patch.chamferSecond !== undefined) sketch.chamferSecond = patch.chamferSecond;
        if (patch.chamferEqual !== undefined) sketch.chamferEqual = patch.chamferEqual;
        sketch.refreshCornerOptions();
        renderProps();
      },
      selectRelation(id) {
        sketch.selectedRelId = id;
        if (snap?.sketch) sketch.syncAnnotations(snap.sketch);
      },
      deleteRelation(id) {
        if (!snap?.sketch) return;
        void Solid.applySketchRepair([{id,action:"remove"}],snap.docId,snap.sketchRev).then(apply).catch((err) => showToast(err, true));
      },
      diagnose(id) {
        if (!snap?.sketch) return;
        const active=snap.sketch.id;
        const doc=snap.docId;
        showSketchRepair(snap, currentUnits(), c=>{
          if(snap?.docId!==doc || snap.sketch?.id!==active) return;
          sketch.selectedRelId = c && !isSketchDimension(c) ? c.id : null;
          sketch.selectedDimId = c && isSketchDimension(c) ? c.id : null;
          const group = c && snap.sketch.conflictGroups?.find(ids => ids.includes(c.id));
          const affected = group ? constraintsOf(snap.sketch).filter(k=>group.includes(k.id)) : c ? [c] : [];
          vp.setHighlightSketchEntities(c ? [...new Set(affected.flatMap(k=>[...k.refs??[],k.a?.entity,k.b?.entity]).filter(Boolean))] : sketch.selection,null);
          sketch.syncAnnotations(snap.sketch);
        }, apply, id);
      },
      editDimension(id, value) {
        void Solid.updateDimension(id, value).then(apply).catch((err) => showToast(err, true));
      },
      restoreDimensionLabels(id) {
        void Solid.restoreDimensionLabels(id).then(apply).catch((err) => showToast(err, true));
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

  if(nativeCanvas)return;
  panel.replaceChildren();
  const hint = document.createElement("div");
  hint.className = "property";
  hint.innerHTML = `<div class="pm-note">属性管理器没有活动命令。</div>
    <div class="pm-note">常用流程：选择基准面 → 草图绘制 → 画闭合轮廓 → 退出草图 → 拉伸凸台/基体。</div>
    <div class="pm-note">快捷键：S 快捷栏 · Space 视图定向 · W 搜索命令 · L/R/C/A/D 草图工具 · F2 重命名。</div>`;
  panel.appendChild(hint);
}

function renderManagerTabsOnly() {
  if(nativeCanvas){scheduleNative();return}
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

function activeFilterSet() {
  if (!snap || snap.docType === "drawing" || snap.sketch3d) return null;
  return snap.sketch ? vp.sketchFilters : vp.modelFilters;
}

function syncFilterBar() {
  const filters = activeFilterSet();
  const suspended = snap?.sketch ? sketch.tool !== "select" : vp.selectionFilter !== "all";
  const on = !!filters?.active && !suspended;
  const stage = $("#viewport");
  stage.classList.toggle("skip-sketch-dims",on && !filters?.allows("dimension"));
  stage.classList.toggle("skip-sketch-rels",on && !filters?.allows("relation"));
  stage.classList.toggle("skip-planes",on && !filters?.allows("plane"));
  canvas.classList.toggle("filtering",on);
  if (on) canvas.dataset.filters = filters!.chosen.join(" ");
  else delete canvas.dataset.filters;
  if(nativeCanvas){scheduleNative();return}
  renderFilterBar($("#filter-bar"),filters,filterBarOpen,suspended,
    () => { filterBarOpen = !filterBarOpen; }, refreshFilters);
}

function refreshFilters() {
  hideAllPopups();
  vp.clearFilterHover();
  if (snap?.sketch) {
    sketch.hoverPoint = sketch.hoverEntity = null;
    vp.setHighlightSketchEntities(sketch.selection,null);
  }
  syncFilterBar();
}

function renderHeadsUp() {
  syncFilterBar();
  if(nativeCanvas)return;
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
    (button) => openViewOrientation(() => {
      const rect = button.getBoundingClientRect();
      return { x: rect.left, y: rect.bottom + 5 };
    }, button),
  );
}

function openViewOrientation(anchor?: () => { x: number; y: number }, trigger?: HTMLElement) {
  if (!snap || (snap.docType !== "part" && snap.docType !== "assembly")) return;
  showViewOrientationPopup({
    viewport: $("#viewport"), anchor, trigger,
    rotation: vp.quat,
    currentView: currentViewName,
    canPrevious: vp.canPreviousView(),
    onCommand: (cmd) => void runCommand(cmd),
    onDirection: (normal) => vp.setObliqueView(normal),
  });
}

function confirmationMode() {
  return snap?.sketch || snap?.sketch3d
    ? "sketch"
    : draft || asmPanel==="mate" || asmPanel==="motion" || (wmDraft && wmDraft.kind !== "cutList") || evalPanel === "section" || evalPanel === "refPlane" || evalPanel === "refAxis" || evalPanel === "datum" || evalPanel === "pmi"
      ? "feature"
      : "none";
}

function renderConfirmCornerOverlay() {
  const mode=confirmationMode();
  if (mode==="none") confirmAtCursor=null;
  if(nativeCanvas){scheduleNative();return}
  renderConfirmationCorner(
    $("#confirm-corner"),
    mode,
    {
      ok() {
        confirmAtCursor = null;
        if (snap?.sketch || snap?.sketch3d) void runCommand("sketch:finish"); // port-sketch3d
        else if (asmPanel==="motion") void motionEditor?.commit();
        else if (asmPanel==="mate") void commitActiveMate(false);
        else if (draft) void commitFeature();
        else if (wmDraft) void commitWeldmentDraft();
        else if (evalPanel === "section") {
          evalPanel = null;
          sectionCfg = { ...sectionCfg, editing: false };
          vp.setSectionView(sectionCfg);
          managerTab = "tree";
          render();
        }
        else if (evalPanel === "refPlane") void commitRefPlanes();
        else if (evalPanel === "refAxis") void commitRefAxis();
        else if (evalPanel === "datum") void datumEditor?.accept();
        else if (evalPanel === "pmi") void pmiEditor?.accept();
      },
      cancel() {
        confirmAtCursor = null;
        if (snap?.sketch || snap?.sketch3d) void runCommand("sketch:cancel"); // port-sketch3d
        else if (asmPanel==="motion") motionEditor?.cancel();
        else if (asmPanel==="mate") closeAssemblyPanel(true);
        else if (draft || wmDraft) cancelFeaturePM();
        else if (evalPanel === "section") {
          evalPanel = null;
          sectionCfg = { ...sectionCfg, enabled: false, editing: false };
          asmSectionDragPreviewing = false;
          ++asmSectionSeq;
          vp.setSectionView(null);
          vp.setAssemblySection(null);
          managerTab = "tree";
          render();
        } else if (evalPanel === "refPlane" || evalPanel === "refAxis" || evalPanel === "datum" || evalPanel === "pmi") {
          evalPanel = null;
          managerTab = "tree";
          render();
        }
      },
    },
    confirmAtCursor,
  );
}

// The WebView and the native window use the same selection path. A body
// can contain faces from different operations. Prefer the picked topology's
// feature over the body producer and never guess a name from its position.
function selectionPath(): BreadcrumbItem[] {
  if (!snap) return [];
  const title = displayTitle(snap.title);
  if (snap.drawing) {
    const d = snap.drawing;
    const items: BreadcrumbItem[] = [
      { id: "drawing", kind: "drawing", label: title, icon: "drawingDoc" },
      { id: d.activeSheetId, kind: "view", label: d.name, icon: "sheetFormat" },
    ];
    const v = drwSelected?.kind === "view" && d.views.find(x => x.view.id === drwSelected?.id);
    if (v) items.push({ id: v.view.id, kind: "view", label: v.view.name, icon: "drawingView" });
    return items;
  }
  if (snap.assembly) {
    const items: BreadcrumbItem[] = [{ id: "assembly", kind: "assembly", label: title, icon: "assemblyDoc" }];
    const comp = snap.assembly.components.find(c => c.id === selectedAsmCompIds[0]);
    if (comp) items.push({ id: comp.id, kind: "component", label: comp.name, icon: comp.rigid || comp.flexible ? "assemblyDoc" : "logo" });
    return items;
  }
  const items: BreadcrumbItem[] = [{ id: "part", kind: "part", label: title, icon: "logo" }];
  const first = vpSelection[0];
  const editing = snap.sketch || snap.sketch3d;
  const feature = (id?: string) => {
    const f = id && snap?.features?.find(x => x.id === id);
    if (f) items.push({ id: f.id, kind: "feature", label: f.name, icon: featureIconName(f.kind, f.op) });
  };
  if (editing) {
    items.push({ id: editing.id, kind: "sketch", label: editing.name, icon: "sketch" });
  } else if (first) {
    if (first.kind === "surface") {
      feature(first.id);
    } else if (first.bodyId) {
      const body = snap.bodies?.find(b => b.id === first.bodyId);
      if (body) {
        items.push({ id: body.id, kind: "body", label: body.name || body.id, icon: "body" });
        if (first.kind === "face") {
          const face = body.faceGroups?.find(f => first.topoId ? f.topoId === first.topoId : f.faceId === first.faceId);
          feature(face?.featureId || body.featureId);
        } else if (first.kind === "edge") {
          const edge = first.topoId && body.edgeGroups?.find(e => e.topoId === first.topoId);
          feature((edge && edge.featureId) || body.featureId);
        }
      }
    }
    if (first.kind === "plane") items.push({ id: first.id, kind: "plane", label: first.label || planeLabelForKey(first.id), icon: "plane" });
    if (first.kind === "face" || first.kind === "edge" || first.kind === "vertex") {
      const label = { face: "面", edge: "边线", vertex: "顶点" }[first.kind];
      items.push({ id: first.id, kind: first.kind, label: t(label), icon: "select" });
    }
  } else if (selectedTreePrimary.startsWith("feature:")) {
    feature(selectedTreePrimary.slice("feature:".length));
  } else if (selectedTreePrimary.startsWith("sketch:")) {
    const sk = snap.sketches?.find(s => "sketch:" + s.id === selectedTreePrimary);
    if (sk) items.push({ id: sk.id, kind: "sketch", label: sk.name, icon: "sketch" });
  }
  return items;
}

function activateBreadcrumb(it: BreadcrumbItem) {
  if (!snap || confirmationMode() !== "none") return;
  breadcrumbAtCursor = null;
  if (it.kind === "component") {
    void Solid.openComponentPart(it.id).then(apply).catch(err => showToast(err, true));
  } else if (it.kind === "view" && snap.drawing?.views.some(v => v.view.id === it.id)) {
    openEditDrawingViewPM(it.id);
  } else if (it.kind === "feature") {
    void openEditFeature(it.id);
  } else if (it.kind === "sketch") {
    void Solid.editSketch(it.id).then(apply).catch(err => showToast(err, true));
  } else if (it.kind === "body" || it.kind === "plane") {
    const kind = it.kind === "plane" && !isStandardPlane(it.id) ? "refPlane" : it.kind;
    selectedTreePrimary = canonicalTreeKey(kind, it.id);
    selectedTreeKeys = [selectedTreePrimary];
    syncTreeSelectionToViewport(it.id, kind);
    renderTreePanel();
  } else if (it.kind === "part" || it.kind === "assembly") {
    selectedAsmCompIds = [];
    quickMateRefs = [];
    if (snap.assembly) vp.highlightComponents([]);
    pages.select([]);
    applyViewportSelection([], true);
    hideContextToolbar();
  } else if (it.kind === "face" || it.kind === "edge" || it.kind === "vertex") {
    const p = vp.getLastPointer();
    showPartSelectionToolbar(p.clientX, p.clientY);
  }
  renderBreadcrumbBar();
}

function breadcrumbKey(items: BreadcrumbItem[]) {
  return JSON.stringify([snap?.docId, ...items.map(it => [it.kind, it.id])]);
}

function breadcrumbPosition(items: BreadcrumbItem[]) {
  if (breadcrumbAtCursor && (confirmationMode() !== "none" || breadcrumbAtCursor.key !== breadcrumbKey(items))) {
    breadcrumbAtCursor = null;
  }
  return breadcrumbAtCursor;
}

function renderBreadcrumbBar() {
  if (nativeCanvas) { scheduleNative(); return; }
  const items = selectionPath();
  renderBreadcrumb($("#breadcrumb"), items, activateBreadcrumb, breadcrumbPosition(items));
}

function renderStatusBarUI(units: UnitSystem) {
  if(nativeCanvas){scheduleNative();return}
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
      onExactStatusClick() {
        if (!snap) return;
        const r = snap.exactReadiness;
        if (r?.ready && snap.exactAvailable && r.meshOnlyCount === 0) {
          void inspectExact(0, "");
          return;
        }
        showExactReadinessDialog(snap, () => {
          void exportModelFile("step").catch((err) => showToast(err, true));
        });
      },
    },
  );
}

function updateCursorStatusOnly() {
  const coords = nativeCanvas ? {set textContent(value:string){void syncNative("coords",value)}} : document.querySelector<HTMLElement>("#stat-coords");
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

function modelRelationSelection(sk: SketchView) {
  const sources = vpSelection.filter(i=>i.sketchModel);
  if (sources.length !== 1 || sketch.selection.length + sketch.selectedPoints.length !== 1) return null;
  const item = sources[0]!;
  const model = item.sketchModel!;
  const view = {...sk,entities:[...entitiesOf(sk),model.shape]};
  const ids = model.point === undefined ? [...sketch.selection,model.shape.id] : sketch.selection;
  const points = model.point === undefined ? sketch.selectedPoints : [...sketch.selectedPoints,{entity:model.shape.id,point:model.point}];
  const choices = relationChoicesForSelection(view,ids,points).filter(r=>r.kind !== "fixed" &&
    (points.length === 2 || (r.kind !== "horizontal" && r.kind !== "vertical")));
  return {view,ids,points,choices,model,label:item.label};
}

function applyRelation(kind: string) {
  const modelSelection = snap?.sketch && modelRelationSelection(snap.sketch);
  const selected = modelSelection?.ids ?? sketch.selection;
  const pts = modelSelection?.points ?? sketch.selectedPoints;
  if (selected.length === 0 && pts.length === 0) {
    showToast("先在视图中选择草图实体或端点", true);
    return;
  }
  let refs = selected;
  let a = pts[0] ?? { entity: selected[0] ?? "", point: kind === "coincident" ? 1 : 0 };
  let b = pts[1] ?? (selected[1] ? { entity: selected[1], point: 0 } : { entity: "", point: 0 });
  let points = pts;
  if (kind === "horizontal" || kind === "vertical") {
    if (pts.length >= 2) {
      refs = [];
    } else {
      if (selected.length !== 1) {
        showToast("请选择一条直线或两个草图点", true);
        return;
      }
      a = b = { entity: "", point: 0 };
      points = [];
    }
  }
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
  const rel: RelationInput | null = kind === "coincident" && snap?.sketch
    ? coincidenceForSelection(modelSelection?.view ?? snap.sketch, selected, pts) : {
    kind,
    refs,
    a,
    b,
    points,
  };
  if (!rel) {
    showToast("请选择两个点，或一个点与一条直线、圆或圆弧", true);
    return;
  }
  if (modelSelection) {
    if (!modelSelection.choices.some(choice=>choice.kind===kind)) return;
    rel.modelEdge = modelSelection.model.edge;
    rel.modelEntity = modelSelection.model.shape.id;
  }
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
  if (wmDraft && (wmDraft.kind === "gusset" || wmDraft.kind === "weldBead" || wmDraft.kind === "endCap"
    || (wmDraft.kind === "weldmentTrim" && wmDraft.toolKind === "face"))) filter = "face";
  if (d) {
    if (d.kind === "extrude") filter = pickingLimit(d) ?? "all";
    else if (d.plastic || d.wall) filter = "face";
    else if (d.kind === "fillet" && d.filletType === "full_round") filter = "face"; // port-part-adv
    else if (d.kind === "fillet" || d.kind === "chamfer") filter = "edge";
    else if (d.kind === "shell" || d.kind === "draft" || d.kind === "replaceFace" || d.kind === "moveFace" || d.kind === "deleteFace" || d.kind === "dome" || d.kind === "wrap" || d.kind === "splitLine" || d.kind === "thread") filter = "face"; // port-part-adv
    else if (d.kind === "mirror" || d.kind === "splitBody") filter = "plane"; // port-part-adv
  }
  vp.setSelectionFilter(filter);
  syncFilterBar();
}

function draftToFeatureInput(d: FeatureDraft): FeatureInput {
  if (d.plastic) return {...featureCommand("plastic",editFeatureId||undefined),op:d.op,plastic:d.plastic,faces:d.faces,merge:d.merge};
  if (d.wall) throw Error("壁厚采样不创建特征");
  const input: FeatureInput = applyPartAdvDraftToInput(d, { // port-part-adv
    sheet: d.sheet,
    editId: editFeatureId || d.editId || d.editingFeatureId || undefined,
    kind: d.kind,
    sketchId: d.sketchId,
    op: d.op,
    depth: d.depth,
    depth2: d.depth2,
    reverse: d.kind === "chamfer" && d.chamferType === "equal" ? false : d.reverse,
    midplane: d.midplane,
    both: d.both,
    through: d.through,
    endCondition: d.endCondition,
    thin: d.thin,
    thinType: d.thinType,
    contourIds: d.thin ? undefined : d.contourIds,
    thinThickness: d.thinThickness,
    draftOutward: d.draftOutward,
    angle: d.angle,
    angle2: d.angle2,
    axis: d.kind === "revolve" && d.axisEntityId ? "entity" : d.axis,
    axisEntityId: d.axisEntityId,
    diameter: d.diameter,
    counterbore: d.counterbore,
    counterboreDepth: d.counterboreDepth,
    countersink: d.countersink,
    countersinkAngle: d.countersinkAngle,
    drillPointAngle: d.kind === "hole" && !d.through ? d.drillPointAngle : undefined,
    holeType: d.holeType,
    holeStandard: d.holeStandard,
    holeSize: d.holeSize,
    sourceFeature: d.sourceFeature,
    count: d.count,
    count2: d.count2 ?? d.dir2Count,
    spacing: d.spacing,
    spacing2: d.spacing2 ?? d.dir2Spacing,
    distance: d.distance,
    distance2: d.kind === "chamfer" && d.chamferType === "distanceDistance" ? d.distance2 : undefined,
    chamferAngle: d.kind === "chamfer" && d.chamferType === "angleDistance" ? d.chamferAngle : undefined,
    shellOutward: d.kind === "shell" && d.shellOutward,
    radius: d.radius,
    edges: d.edges,
    draft: d.draft,
    draft2: d.draft2,
    thickness: d.thickness,
    faces: d.faces,
    targetFaces: d.targetFaces,
    pathSketchId: d.pathSketchId,
    secondSketchId: d.secondSketchId,
    profileSketchIds: (d.kind === "extrude" || d.kind === "revolve") && d.thin ? undefined : d.profileSketchIds,
    ruled: d.ruled,
    guideSketchIds: d.guideSketchIds,
    twistDeg: d.twistDeg,
    mirrorPlane: d.kind === "replaceFace" ? d.replacePlane ?? "" : d.mirrorPlane,
    mirrorPlaneFace: d.mirrorPlaneFace,
    merge: d.merge,
    scaleFactor: d.scaleFactor,
    axisRef: d.axisRef,
    tangentProp: (d.kind === "fillet" || d.kind === "chamfer") && !!d.tangentPropagation,
    combineOp: d.combineOp,
    refPlaneId: d.refPlaneId,
    refAxisId: d.refAxisId,
  }); // port-part-adv
  if (d.kind === "extrude") return { ...input, ...extrusionInput(d) };
  if (d.kind === "pipe") return pipeInput(d,input);
  if (d.kind === "loft") {
    const ids = d.profileSketchIds?.length ? d.profileSketchIds : [d.sketchId,d.secondSketchId];
    return {...input, profileSketchIds:ids, sketchId:ids[0] ?? "", secondSketchId:ids[1] ?? "", sourceFeature:"",
      reverse:d.loftContinuity || d.blendEnds?.length ? false : input.reverse,
      depth:0, depth2:0, endCondition:undefined, merge:d.op!=="cut" && d.merge};
  }
  return isSurfaceTool(d.kind) ? surfaceInput(d,input) : input;
}

function buildHandleForDraft(d: FeatureDraft) {
  if (extrusionTarget(d) || d.endCondition === "upToNext") return null;
  if (!snap || (d.kind !== "extrude" && (d.kind !== "surfaceExtrude" || d.midplane)) || d.through) return null;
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

function missingRegion(d: FeatureDraft) {
  return (d.kind === "extrude" || d.kind === "revolve") && !d.thin && d.contourIds?.length === 0;
}

async function resolvedFeatureInput(current:FeatureDraft) {
  const input = draftToFeatureInput(current);
  if (current.sheet && current.sheetForm) {
    const sheet=await Solid.formSheet(current.sheet,sheetOperationBatch(current.sheetForm,current.sheetPeers));
    if (!sheet) throw new Error("无法生成钣金成形预览");
    input.sheet = sheet;
  }
  return input;
}

function openPlasticPM(s: Snapshot,kind:string) {
  rememberSupportSelection(s);
  const refs=vpSelection.filter(i=>i.kind==="face"&&i.faceRef&&i.topoId)
    .map(i=>({...i.faceRef!,topoId:i.topoId}));
  const faces=plasticDefaultFaces(s,refs);
  const groove=kind==="groove";
  editFeatureId="";
  evalPanel=null;
  draft=kind==="wall"
    ? {...defaultDraft("wallCheck",null,s),faces,wall:{faceTopoId:faces[0]?.topoId??"",minimum:1.5,maximum:3.5,samples:128}}
    : {...defaultDraft("plastic",null,s),plastic:initialPlastic(kind),faces,op:groove?"cut":"boss",merge:!groove&&!!faces.length};
  managerTab="props";
  selectedTreeKeys=[];
  selectedTreePrimary="";
  hideContextToolbar();
  showSupportSelection(faces);
  syncSelectionFilterToDraft(draft);
  render();
  schedulePreview();
}

let pendingPlacement:{target:FeatureDraft;accept:boolean}|null=null;
async function pickPlasticFace(d:FeatureDraft, ref?:FaceRef) {
  const pick={target:d,accept:false};
  pendingPlacement=null;
  const patch=plasticFacePatch(d,ref);
  if (ref && d.plastic && d.pointPlacement) {
    pendingPlacement=pick;
    try {
      const p=await Solid.plasticPoint(ref);
      if (pick!==pendingPlacement || draft!==d) return;
      patch.plastic={...d.plastic,x:Number(p.x.toFixed(3)),y:Number(p.y.toFixed(3))};
    } catch (error) {
      if (pick===pendingPlacement && draft===d) {
        showSupportSelection(d.faces);
        parameterError(String(error));
      }
      return;
    } finally {
      if (pendingPlacement===pick) pendingPlacement=null;
    }
  }
  draft={...d,...patch};
  showSupportSelection(draft.faces);
  renderProps();
  if (pick.accept) void commitFeature();
  else schedulePreview();
}

function showPlasticReport(message:string,warn=false) {
  if (nativeCanvas) { nativePreview=message; scheduleNative(); return; }
  const report=document.querySelector<HTMLElement>("#pl-report");
  if (!report) return;
  report.textContent=message;
  report.classList.toggle("alert",warn);
}

function parameterPreviewReady(d:FeatureDraft) {
  if (missingLimit(d, snap ?? undefined)) return false;
  if (d.plastic || d.wall) {
    if (!validMechanicalFields()) return false;
    if (d.wall) return !!d.wall.faceTopoId || !!d.wall.wholeBody;
    if (d.op==="cut" && !d.faces.length) return false;
  }
  // A wall report is still useful with its viewport markers hidden.
  return !!d.wall || d.previewVisible!==false;
}

function schedulePreview() {
  ++previewReqSeq;
  newestPreviewPending = false;
  if (draft?.plastic || draft?.wall) {
    parameterError("");
    showPlasticReport(!validMechanicalFields()?"请检查尺寸":draft.wall&&!draft.wall.wholeBody&&!draft.faces.length?"请选择待测面":
      draft.wall?"正在取样…":draft.plastic&&draft.previewVisible===false?"预览已关闭":"");
  }
  if (draft?.kind === "sheet" && !draft.sheetInvalid && draft.previewVisible === false) {
    const summary = document.querySelector<HTMLElement>("#sheet-flat-summary");
    if (summary) summary.textContent = "实时预览已关闭";
  }
  if(wmDraft?.kind==="weldBead"){
    const section=document.querySelector<HTMLElement>("#wm-section");
    if(section)section.textContent=!wmDraft.previewVisible?"预览已关闭":weldmentReady(wmDraft)?"正在计算截面…":"";
  }
  if (wmDraft ? !weldmentReady(wmDraft) || !wmDraft.previewVisible :
      !draft || missingRegion(draft) || draft.sheetInvalid || draft.surfaceInvalid || !parameterPreviewReady(draft)) {
    if (previewTimer !== null) clearTimeout(previewTimer);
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
  if (rebuilding) return;
  if (wmDraft ? !weldmentReady(wmDraft) || !wmDraft.previewVisible :
      !draft || draft.sheetInvalid || draft.surfaceInvalid || !parameterPreviewReady(draft)) return;
  // A large rebuild can take several debounces. Keep a single kernel
  // request and the newest edit so a drag cannot saturate the RPC queue.
  if (previewInFlight) { newestPreviewPending=true; return; }
  previewInFlight=true;
  const current = draft;
  const seq = ++previewReqSeq;
  try {
    if (wmDraft) {
      await previewWeldment(wmDraft, seq);
      return;
    }
    if (!current) return;
    if (current.wall) {
      const wall=await Solid.inspectPlasticWall(current.wall);
      if (seq!==previewReqSeq || current!==draft || !wall) return;
      showPlasticReport(wallSummary(wall,currentUnits()),!!(wall.thin||wall.thick));
      if(current.previewVisible===false) vp.clearGhostPreview();
      else vp.setGhostPreview({op:"detail",bodies:[],wallMarkers:wall.markers,inspectionRays:[wall.thinnest,wall.thickest].map(r=>[r.from,r.to])});
      return;
    }
    const input = await resolvedFeatureInput(current);
    if (seq !== previewReqSeq || current !== draft) return;
    const prev = await Solid.previewFeature(input);
    if (seq !== previewReqSeq || current !== draft) return;
    const count = document.querySelector<HTMLElement>("#detail-count");
    if (count) count.textContent = prev.detailEdges ?
      `已选 ${current.edges.length} 条，实际修饰 ${prev.detailEdges} 条边线` : "";
    if (isSurfaceTool(current.kind) || current.kind === "loft") refreshSurfacePreview(prev.bodies[0], currentUnits(),
      prev.error ? current.kind==="thicken" ? prev.error : "无有效预览" : undefined, prev.normalWall);
    if (current.kind === "pipe") refreshPipePreview(prev.pipe, current, currentUnits());
    const showRules = () => showPlasticReport(ruleSummary(prev.plasticRules,currentUnits()),!!prev.plasticRules?.hints?.length);
    if (current.kind === "hole") refreshHolePreview(prev.hole, currentUnits());
    const grid = current.kind==="surfaceNurbs" ? current.net?.points : current.network?.points;
    const controls = grid?.length && !current.net?.trimChains && !current.hideNet ?
      {points:grid,u:current.poleU??1,v:current.poleV??1,axis:current.poleAxis??2} : undefined;
    if (prev.bodies.length === 0 && prev.error && !controls && !prev.blendBoundaries?.length) {
      vp.clearGhostPreview();
      if (current.kind === "sheet") refreshSheetPreview(undefined, currentUnits());
      if (current.plastic) showRules();
    } else {
      const replaced = !!current.plastic || current.kind === "fillet" || current.kind === "chamfer" || current.kind === "shell" || (current.kind==="sheet" && !!current.editingFeatureId);
      const op = replaced ? "detail" : prev.op === "surface" ? "surface" : prev.op === "cut" ? "cut" : prev.op === "detail" ? "detail" : "boss";
      vp.setGhostPreview({
        op,
        controls,
        replaceSurfaces: !prev.error && isSurfaceTool(current.kind) && snap ? replacedSheets(snap,current) : undefined,
        detailId: replaced ? (editFeatureId || current.editId || current.editingFeatureId || "preview") : undefined,
        bodies: prev.bodies,
        blendBoundaries:prev.blendBoundaries, blendSources:prev.blendSources,
        contourSketches: (current.kind === "extrude" || current.kind === "revolve") && !current.thin && snap
          ? pickableProfiles(snap.sketches, current.sketchId, current.profileSketchIds) : undefined,
        handle: current.sheetForm ? sheetLengthHandle(current.sheetForm,prev.bodies)
          : current.plastic ? plasticHandle(prev.plasticFrame,current.plastic) : buildHandleForDraft(current),
        onDrawn: current.kind==="sheet" || current.plastic ? () => {
          if (seq!==previewReqSeq || current!==draft) return;
          if (current.kind==="sheet") refreshSheetPreview(prev.flat, currentUnits());
          else if (!nativeCanvas || !prev.error) showRules();
        } : undefined,
      });
    }
    const pmHost = nativeCanvas?null:document.querySelector<HTMLElement>("#panel-props");
    if(nativeCanvas){if(!current.plastic||prev.error)nativePreview=prev.error??"";scheduleNative()}
    if (pmHost) showError(pmHost, prev.error ?? "");
  } catch (err) {
    if (!current || seq !== previewReqSeq || current !== draft) return;
    if (isSurfaceTool(current.kind) || current.kind === "loft") refreshSurfacePreview(undefined, currentUnits());
    if (current.kind === "pipe") refreshPipePreview(undefined, current, currentUnits());
    if (current.kind === "sheet") refreshSheetPreview(undefined, currentUnits());
    if (current.kind === "hole") refreshHolePreview(undefined, currentUnits());
    vp.clearGhostPreview();
    const pmHost = nativeCanvas?null:document.querySelector<HTMLElement>("#panel-props");
    if(nativeCanvas){nativePreview=String(err);scheduleNative()}
    if (pmHost) showError(pmHost, err instanceof Error ? err.message : String(err));
  } finally {
    previewInFlight=false;
    if (newestPreviewPending) {
      newestPreviewPending=false;
      void runLivePreview();
    }
  }
}

export async function openEditFeature(featureId: string, formKind?:string) {
  if (!snap) return;
  if (draft || wmDraft || rebuilding) {showToast("请先确定或取消当前特征",true);return}
  const docId=snap.docId,revision=snap.revision;
  const selectedEdge=vpSelection.at(-1)?.topoId ?? vpSelection.at(-1)?.id;
  const edge=pickedSheetEdge(selectedEdge);
  try {
    const params = await Solid.getFeature(featureId);
    if (snap?.docId!==docId||snap.revision!==revision || draft || wmDraft || rebuilding) return;
    // port-weldments: Weldments edit PropertyManager
    const wmKinds: WeldmentCommandKind[] = ["structuralMember", "weldmentTrim", "endCap", "gusset", "weldBead"];
    if (wmKinds.includes(params.kind as WeldmentCommandKind)) {
      if (weldmentCatalogCache.length === 0) {
        try { weldmentCatalogCache = await Solid.getWeldmentProfiles(); } catch { /* fallback */ }
      }
      if (snap?.docId!==docId||snap.revision!==revision || draft || wmDraft || rebuilding) return;
      rememberSupportSelection(snap);
      const base = defaultWeldmentDraft(params.kind as WeldmentCommandKind, snap, params.faces ?? []);
      const wf = params.weldment;
      wmDraft = {
        ...base,
        editId: featureId,
        original: wf,
        reverse: params.reverse,
        weldMode: wf?.weldThroat?"throat":wf?.weldLeg2?"unequal":"equal",
        weldLeg: wf?.weldLeg || base.weldLeg,
        weldLeg2: wf?.weldLeg2 || wf?.weldLeg || base.weldLeg2,
        weldThroat: wf?.weldThroat || base.weldThroat,
        weldEndOffset: wf?.weldEndOffset ?? 0,
        weldLength: wf?.weldLength ?? base.weldLength,
        weldPitch: wf?.weldPitch ?? base.weldPitch,
        weldOffset: wf?.weldOffset ?? base.weldOffset,
        locateOffsetX: wf?.locateOffset?.x ?? 0,
        locateOffsetY: wf?.locateOffset?.y ?? 0,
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
        targetBodyIds: wf?.targetBodyIds?.length ? wf.targetBodyIds : weldmentMemberIDs(wf?.targetBodyIdxs, base.targetBodyIds),
        toolBodyIds: wf?.toolBodyIds?.length ? wf.toolBodyIds : weldmentMemberIDs(wf?.toolBodyIdxs, base.toolBodyIds),
        toolPlane: wf?.toolPlane || base.toolPlane,
        toolFaces: wf?.toolFaces ?? base.toolFaces,
        toolKind: (wf?.toolFaces?.length ? "face" : (wf?.toolPlane ? "plane" : "body")),
        allowExtension: wf?.allowExtension ?? false,
        capFaces: wf?.capFaces ?? base.capFaces,
        capBodyIdx: wf?.capBodyIdx ?? base.capBodyIdx,
        capEnd: (wf?.capEnd as WeldmentDraft["capEnd"]) || base.capEnd,
        capDirection: (wf?.capDirection as WeldmentDraft["capDirection"]) || base.capDirection,
        capThickness: wf?.capThickness || params.thickness || base.capThickness,
        useThicknessRatio: wf?.useThicknessRatio ?? false,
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
      showWeldmentPM();
      return;
    }
    if (params.kind === "hole" && !holeStandardsCache) {
      try {
        holeStandardsCache = await Solid.holeStandards();
      } catch {
        holeStandardsCache = [];
      }
    }
    if (params.plastic || params.sheet) rememberSupportSelection(snap);
    const sheetForm=formKind && params.sheet ? initialSheetForm(formKind,params.sheet,edge,selectedEdge) : undefined;
    const sheetPeers=sheetForm && supportsSideFlange(sheetForm.kind) && params.sheet && edge
      ? sheetTargets(params.sheet,vpSelection.map(i=>i.topoId??i.id)).filter(t=>t.edge!==sheetForm.edge) : undefined;
    editFeatureId = featureId;
    wmDraft=null;
    weldProfile=undefined;
    evalPanel = null;
    vpSelection = [];
    selectedTreeKeys = [];
    selectedTreePrimary = "";
    hideContextToolbar();
    draft = {
      ...defaultDraft(params.kind, null, snap),
      ...params,
      sheetForm,sheetPeers,
      blendEnds: params.blendEnds?.map(blendEnd),
      ...(params.kind === "replaceFace" || params.kind === "moveFace" || params.kind === "deleteFace" ? { faces: params.targetFaces ?? [], distance: params.distance ?? 0 } : {}),
      drillPointAngle: params.drillPointAngle,
      chamferType: params.chamferAngle ? "angleDistance" : params.distance2 ? "distanceDistance" : "equal",
      distance2: params.distance2 || params.distance,
      chamferAngle: params.chamferAngle || 45,
      editingFeatureId: featureId,
      knitSolid: params.kind === "surfaceKnit" && params.op === "boss",
      op: (params.op === "cut" ? "cut" : "boss") as "boss" | "cut",
      ...editFeatureDatums(params),
      replacePlane: params.kind === "replaceFace" ? params.mirrorPlane ?? "" : undefined,
      dir2Count: params.count2 ?? 1,
      dir2Spacing: params.spacing2 ?? { x: 0, y: 30, z: 0 },
      tangentPropagation: !!params.tangentProp,
    };
    if (draft.plastic) showSupportSelection(draft.faces);
    if (draft.sheetForm) showSheetSelection(draft);
    managerTab = "props";
    syncSelectionFilterToDraft(draft);
    render();
    schedulePreview();
  } catch (err) {
    showToast(err, true);
  }
}

function cancelFeaturePM() {
  const restore = (draft?.plastic || draft?.wall || draft?.sheet || wmDraft) && beforeSupportPick;
  beforeSupportPick=null;
  pendingPlacement=null;
  ++previewReqSeq;
  newestPreviewPending=false;
  if (previewTimer!==null) {clearTimeout(previewTimer);previewTimer=null;}
  draft = null;
  wmDraft = null; // port-weldments
  weldProfile=undefined;
  editFeatureId = "";
  confirmAtCursor = null;
  vp.finishFeaturePreview();
  syncSelectionFilterToDraft(null);
  managerTab = snap?.sketch ? "props" : "tree";
  if (restore) {
    const same=snap?.docId===restore.docId && snap.revision===restore.revision;
    applyViewportSelection(same?restore.items:[],true);
  }
  render();
}

async function commitFeature() {
  if (!snap || rebuilding || !draft || draft.sheetInvalid || draft.surfaceInvalid) return;
  if (draft.wall) { cancelFeaturePM(); return; }
  // If the user hits Enter just after clicking the support, commit the
  // new point when the kernel returns its local coordinates.
  if (pendingPlacement?.target===draft) {pendingPlacement.accept=true;return}
  if (pendingProfilePick?.target === draft) {pendingProfilePick.accept = true;return}
  if (draft.plastic && !validMechanicalFields(true)) return;
  if (missingRegion(draft)) { showToast("请至少选择一个封闭区域", true); return; }
  if (missingLimit(draft, snap ?? undefined)) {
    showToast(t(draft.targetDatumId ? "引用失效，请重新选择终止目标" : extrusionTarget(draft) === "vertex" ? "在视口单击实体边线的端点" : "在视口单击实体上的平面"), true);
    return;
  }
  const current = draft;
  const task = { docId: snap.docId, revision: snap.revision };
  rebuilding = task;
  ++previewReqSeq;
  newestPreviewPending=false;
  if (previewTimer!==null) { clearTimeout(previewTimer); previewTimer=null; }
  try {
    const input = await resolvedFeatureInput(current);
    if (rebuilding !== task || current !== draft || snap.docId!==task.docId || snap.revision!==task.revision) return;
    const next = editFeatureId
      ? await Solid.updateFeature(editFeatureId, input)
      : await Solid.addFeature(input);
    if (rebuilding !== task || snap.docId !== task.docId || next.revision < snap.revision) return;
    beforeSupportPick=null;
    draft = null;
    editFeatureId = "";
    confirmAtCursor = null;
    selectedEdges = [];
    vpSelection = [];
    selectedTreeKeys = [];
    selectedTreePrimary = "";
    vp.finishFeaturePreview();
    syncSelectionFilterToDraft(null);
    vp.setSelection([]);
    managerTab = "tree";
    apply(next);
    if (current.sheetForm || ((input.kind === "sheet" || input.plastic&&!input.faces.length || isSurfaceTool(input.kind)) && !input.editId)) vp.fit();
    if (next.features.some((f) => f.error)) {
      showToast("特征重建失败，详见特征树", true);
    }
  } catch (err) {
    if (rebuilding !== task) return;
    const pmHost = nativeCanvas?null:document.querySelector<HTMLElement>("#panel-props");
    if (pmHost?.querySelector("#pm-error") && managerTab === "props") {
      showError(pmHost, err instanceof Error ? err.message : String(err));
    } else showToast(err, true);
  } finally { if (rebuilding === task) rebuilding = null; }
}

function openRefPlaneEditor(id?: string) {
  if (!snap || snap.docType !== "part" || snap.sketch || snap.sketch3d || draft) {
    showToast("请先完成当前编辑并选择零件文档", true);
    return;
  }
  const saved = snap.refPlanes?.find(p => p.id === id)?.input;
  if (id && !saved) return;
  const selected = vpSelection.slice();
  if (!id && selectedFace && !selected.some(it => it.kind === "face" || it.kind === "plane")) {
    const { topoId, point, normal } = selectedFace;
    selected.push({ kind: "face", id: topoId ?? "", faceRef: { topoId, point, normal } });
  }
  refPlaneDraft = newPlaneDraft(snap, selected, saved);
  evalPanel = "refPlane";
  managerTab = "props";
  render();
}

function updatePlaneDraft(patch: Partial<PlaneDraft>, keepFocus = false) {
  if (savingPlane) return;
  refPlaneDraft = { ...refPlaneDraft, ...patch };
  if (!keepFocus) renderProps();
  else if (!("activePoint" in patch || "useSecond" in patch)) queuePlanePreview();
}

function clearPlanePreview() {
  clearTimeout(planePreviewTimer);
  planePreviewTimer = undefined;
  ++previewSequence;
  vp.setPlanePreview([]);
}

function planeStatus(message: string, ready = false, error = false) {
  readyPlane = ready;
  planePreviewText = message;
  if (nativeCanvas) { scheduleNative(); return; }
  const status = document.getElementById("rp-status");
  if (!status) return;
  status.textContent = message;
  status.classList.toggle("error", error);
  const ok = status.closest(".property")?.querySelector<HTMLButtonElement>("#pm-ok");
  if (ok) ok.disabled = !ready || savingPlane;
}

function queuePlanePreview() {
  if (savingPlane) return;
  clearTimeout(planePreviewTimer);
  const ticket = ++previewSequence;
  const d = refPlaneDraft;
  if (!validPlaneNumbers(d)) {
    vp.setPlanePreview([]);
    planeStatus(t("请检查数值，平面数须为 1 至 10 的整数。"), false, true);
    return;
  }
  planeStatus(t("正在预览…"));
  const current = () => ticket === previewSequence && evalPanel === "refPlane" &&
    snap?.docId === d.docId && snap.revision === d.revision;
  planePreviewTimer = setTimeout(async () => {
    if (!current()) return;
    try {
      const rows = await Solid.previewRefPlane(planeInput(d), d.docId, d.revision);
      if (!current()) return;
      vp.setPlanePreview(rows);
      const u = currentUnits();
      planeStatus(rows.map(({ name, origin }) => name + "  (" +
        [origin.x, origin.y, origin.z].map(v => toUserUnit(v, u)).join(", ") + ")").join("\n"), true);
    } catch (err) {
      if (!current()) return;
      vp.setPlanePreview([]);
      planeStatus(err instanceof Error ? err.message : String(err), false, true);
    }
  }, 120);
}

async function commitRefPlanes() {
  const d = refPlaneDraft;
  if (evalPanel !== "refPlane" || savingPlane || !validPlaneNumbers(d) || nativeCanvas && !readyPlane) return;
  savingPlane = true;
  clearPlanePreview();
  planeStatus(t("正在重建…"));
  try {
    const state = await Solid.applyRefPlane(planeInput(d), d.docId, d.revision);
    if (snap?.docId !== d.docId || snap.revision > state.revision) return;
    evalPanel = null;
    confirmAtCursor = null;
    managerTab = "tree";
    apply(state);
  } catch (err) {
    if (evalPanel === "refPlane") planeStatus(err instanceof Error ? err.message : String(err), false, true);
    else showToast(err, true);
  } finally {
    savingPlane = false;
  }
}

function openRefAxisEditor(id?: string, point?: string) {
  if (!snap || snap.docType !== "part" || snap.sketch || snap.sketch3d || draft) {
    showToast("请先完成当前编辑并选择零件文档", true);
    return;
  }
  const axis = snap.refAxes?.find(a => a.id === id);
  if (id && !axis?.input) return;
  // Resolve the endpoint only at command entry, never in the hover pass.
  const selected: SelectionItem[] = point ? [{ kind: "refPoint", id: point }] : axis ? [] : vpSelection.map(item =>
    item.kind === "vertex" && item.bodyId && item.point && !item.edgeRef
      ? { ...item, edgeRef: vp.vertexProjectionRef(item.bodyId, item.point) } : item);
  refAxisDraft = newAxisDraft(snap, selected, axis);
  evalPanel = "refAxis";
  managerTab = "props";
  render();
}

function updateAxisDraft(patch: Partial<AxisDraft>, keepFocus = false) {
  if (savingAxis || evalPanel !== "refAxis") return;
  refAxisDraft = { ...refAxisDraft, ...patch };
  if (keepFocus) queueAxisPreview();
  else renderProps();
}

function clearAxisPreview() {
  clearTimeout(axisPreviewTimer);
  axisPreviewTimer = undefined;
  ++axisPreviewSequence;
  readyAxis = false;
  vp.setAxisPreview();
}

function axisStatus(message: string, ready = false, error = false) {
  readyAxis = ready;
  axisPreviewText = message;
  if (nativeCanvas) { scheduleNative(); return; }
  const status = document.getElementById("ra-status");
  if (!status) return;
  status.textContent = message;
  status.classList.toggle("error", error);
  const ok = status.closest(".property")?.querySelector<HTMLButtonElement>("#pm-ok");
  if (ok) ok.disabled = !ready || savingAxis;
}

function queueAxisPreview() {
  if (savingAxis) return;
  clearTimeout(axisPreviewTimer);
  const ticket = ++axisPreviewSequence;
  const d = refAxisDraft;
  const input = axisInput(d);
  if (input.kind === "edge" && !input.edgeId || input.kind === "vertexPair" && !input.vertexPicks ||
      input.pointIds?.some(id => !id) ||
      ![...Object.values(input.origin), ...Object.values(input.dir)].every(Number.isFinite)) {
    vp.setAxisPreview();
    axisStatus(t("请补全基准轴的参考或坐标。"), false, true);
    return;
  }
  axisStatus(t("正在预览…"));
  const current = () => ticket === axisPreviewSequence && evalPanel === "refAxis" &&
    snap?.docId === d.docId && snap.revision === d.revision;
  axisPreviewTimer = setTimeout(() => {
    // Editing an axis may replay a dependency chain. Queue only the latest
    // input behind the active job, so previews never compete for the same tab.
    axisPreviewJob = axisPreviewJob.then(async () => {
      if (!current()) return;
      try {
        const row = await Solid.previewRefAxis(input, d.docId, d.revision);
        if (!current()) return;
        vp.setAxisPreview(row);
        const u = currentUnits();
        const origin = [row.origin.x, row.origin.y, row.origin.z].map(v => toUserUnit(v, u)).join(", ");
        const dir = [row.dir.x, row.dir.y, row.dir.z].map(v => Number(v.toPrecision(6))).join(", ");
        axisStatus(t("原点") + "  (" + origin + ") " + unitLabel(u) + "\n" + t("方向") + "  (" + dir + ")", true);
      } catch (err) {
        if (!current()) return;
        vp.setAxisPreview();
        axisStatus(t(err instanceof Error ? err.message : String(err)), false, true);
      }
    });
  }, 120);
}

async function commitRefAxis() {
  if (evalPanel !== "refAxis" || savingAxis || !readyAxis) return;
  const d = refAxisDraft;
  savingAxis = true;
  clearAxisPreview();
  axisStatus(t("正在重建…"));
  try {
    const next = await Solid.applyRefAxis(axisInput(d), d.docId, d.revision);
    if (snap?.docId !== d.docId || snap.revision > next.revision) return;
    evalPanel = null;
    confirmAtCursor = null;
    managerTab = "tree";
    apply(next);
  } catch (err) {
    if (evalPanel === "refAxis") axisStatus(t(err instanceof Error ? err.message : String(err)), false, true);
    else showToast(err, true);
  } finally {
    savingAxis = false;
  }
}

async function createRefAxisFromSelection() {
  if (!snap || snap.docType !== "part" || snap.sketch || snap.sketch3d || draft) {
    showToast("请先完成当前编辑并选择零件文档", true);
    return;
  }
  const edge = vpSelection.find(i => i.kind === "edge" && i.edgeRef);
  const verts = vpSelection.filter(i => i.kind === "vertex" && i.point);
  const planes = vpSelection.filter(i => i.kind === "plane" && i.planeKey);
  const { docId, revision } = snap;
  const create = async (input: Parameters<typeof Solid.applyRefAxis>[0]) => {
    const next = await Solid.applyRefAxis(input, docId, revision);
    if (snap?.docId === docId && snap.revision <= next.revision) apply(next);
  };
  try {
    if (edge?.edgeRef) {
      const er = edgeRefWithTopo(edge.edgeRef, edge.topoId);
      const d = { x: er.b.x - er.a.x, y: er.b.y - er.a.y, z: er.b.z - er.a.z };
      await create({ name: "", kind: "edge", edgeId: er.topoId, origin: er.a, dir: d, a: er.a, b: er.b });
      return;
    }
    if (verts.length >= 2) {
      openRefAxisEditor();
      return;
    }
    if (planes.length >= 2) {
      await create({ name: "", kind: "twoPlane", plane1: planes[0]!.planeKey, plane2: planes[1]!.planeKey,
        origin: { x: 0, y: 0, z: 0 }, dir: { x: 0, y: 0, z: 0 } });
      return;
    }
    openRefAxisEditor();
  } catch (err) {
    showToast(err, true);
  }
}

// ---- Measure & Mass Evaluation --------------------------------------------

const sizeActions:SizeActions={
  edit(id){openSizeEditor(false,id);},
  change(edit) {
    if(!snap || draft || pmiEditor) return;
    void Solid.applyModelDimensions(edit,snap.docId,snap.revision).then(apply).catch(err=>showToast(err));
  },
};

function closeSizeEditor(){
  pmiEditor?.dispose();
  pmiEditor=null;
}

function openSizeEditor(auto:boolean,id?:string){
  if (!snap || snap.docType!=="part" || snap.sketch || draft) {
    showToast("请先完成编辑并选择零件"); return;
  }
  const existing=snap.modelDimensions?.find(m=>m.spec.id===id);
  if(id && !existing)return;
  closeSizeEditor();
  evalPanel="pmi";
  managerTab="props";
  pmiEditor=new ModelDimensionEditor(snap,auto,existing,vpSelection,rows=>vp.setSizePreview(rows),state=>{
    closeSizeEditor();
    evalPanel=null;
    confirmAtCursor=null;
    managerTab="dimxpert";
    if(state){
      vpSelection=[];selectedFace=null;selectedEdges=[];
      vp.setSelection([]);
      apply(state);
    }else render();
  });
  render();
}

function closeDatumEditor() {
  datumEditor?.dispose();
  datumEditor = null;
}

function openDatumEditor(frame: boolean, id?: string, originId?: string) {
  if (!snap || snap.docType !== "part" || snap.sketch || draft) {
    showToast("请先完成当前编辑并选择零件文档",true);
    return;
  }
  const existing = snap.datums?.find(d => d.id === id);
  if (id && !existing) return;
  closeDatumEditor();
  evalPanel = "datum";
  managerTab = "props";
  const selection: SelectionItem[] = originId ? [{ kind:"refPoint", id:originId }] : vpSelection;
  datumEditor = new DatumEditor(snap,frame,existing,selection,currentUnits(),d => vp.setDatumPreview(d), state => {
    closeDatumEditor();
    evalPanel = null;
    confirmAtCursor = null;
    managerTab = "tree";
    if (state) {
      const item = state.datums?.find(d => d.id === state.created);
      apply(state);
      if (item) applyViewportSelection([datumItem(item)], true);
    } else render();
  });
  render();
}

async function exportModelFile(format:string, frameId?:string, indices?:number[]) {
  if (!snap) return "";
  const { docId,revision } = snap;
  let exportFormat = format;
  const decision = await confirmStepIgesExport(snap, format);
  if (decision === "cancel") return "";
  if (decision === "mesh-step") {
    if (indices?.length) throw new Error("选中实体需要精确 STEP 或 IGES 导出");
    exportFormat = "step";
  }
  if (!snap || snap.docId !== docId || snap.revision !== revision) throw new Error("文档已更改，请重新导出");
  const output = frameId ?? await selectOutputFrame(snap);
  if (output === null) return "";
  if (snap.docId !== docId || snap.revision !== revision) throw new Error("文档已更改，请重新导出");
  const path = indices?.length
    ? await Solid.exportBodiesInFrame(exportFormat, output, indices, docId, revision)
    : await Solid.exportFileInFrame(exportFormat, output);
  if (path) apply(await Solid.stateFor(lastBodyRev));
  return path;
}

function selectionItemToMeasureRef(it: SelectionItem): MeasureRef | null {
  if (it.kind === "refPoint") return { kind: "refPoint", id:it.id };
  if (it.kind === "edge" && it.edgeRef) return { kind: "edge", id: it.id, componentId:it.componentId, edge: edgeRefWithTopo(it.edgeRef, it.topoId) };
  if (it.kind === "face" && it.faceRef) return { kind: "face", id: it.id, componentId:it.componentId, face: { ...it.faceRef, topoId: it.topoId } };
  if (it.kind === "vertex" && it.point) return { kind: "point", id: it.id, componentId:it.componentId, point: it.componentId ? it.localPoint ?? it.point : it.point };
  if (it.kind === "plane" && it.plane) {
    const {origin,xdir:x,ydir:y} = it.plane;
    return { kind: "plane", id:it.id, point:origin, normal:{ x:x.y*y.z-x.z*y.y, y:x.z*y.x-x.x*y.z, z:x.x*y.y-x.y*y.x } };
  }
  if (it.kind === "plane" && it.normal && it.point) {
    return { kind: "plane", id: it.planeKey ?? it.id, point: it.point, normal: it.normal };
  }
  return null;
}

function measureItemLabel(it: SelectionItem): string {
  if (it.componentId) {
    const kind = it.kind === "edge" ? "边线" : it.kind === "vertex" ? "顶点" : "面";
    const name = it.componentName?.split(" / ").at(-1) || it.componentId;
    return `${kind} · ${name} (${it.componentId})`;
  }
  if (it.kind === "refPoint") return it.label ?? "参考点";
  if (it.kind === "edge") return "边线";
  if (it.kind === "face") return "面";
  if (it.kind === "vertex") return "顶点";
  if (it.kind === "plane") return it.label ?? "基准面";
  return it.id;
}

async function runMeasureEvaluation() {
  const version = ++measureVersion;
  measureError = "";
  vp.setWitnesses([]);
  measureResult = null;
  renderProps();
  if (measureItems.length === 0) return;
  try {
    const rows = measurementRows(measureItems);
    const refs = measureItems.map((m,i) => ({...m.ref,mode:rows[i]!.mode}));
    const res = measureFrameId ? await Solid.measureInFrame(refs,measureFrameId) : await Solid.measure(refs);
    if (version !== measureVersion || evalPanel !== "measure") return;
    measureResult = measurementFields(res);
    if (!snap?.assembly?.explodeFactor) vp.setWitnesses(worldWitnesses(res.closest, snap?.datums?.find(d => d.id === measureFrameId)));
    renderProps();
  } catch (err) {
    if (version === measureVersion && evalPanel === "measure") {
      measureError = err instanceof Error ? err.message : String(err);
      renderProps();
    }
  }
}

// ---- Unified Command Dispatcher -------------------------------------------

function planeSupport(id: string): SketchSupportInput {
  return {
    kind: isStandardPlane(id) ? "standard" : snap?.datums?.some(d => d.id === id && d.kind === "refFrame") ? "refFrame" : "refPlane",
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

async function chooseInferredCopy() {
  const title = t("从缓存网格推断特征…");
  const text = t("在新副本中重建可识别的零件。尺寸由网格推断，请核对后使用。只保留推断件可单独导出精确 STEP。");
  const choices = [{id:"all",label:t("保留全部组件")},{id:"only",label:t("仅保留推断件")}];
  if (nativeCanvas) return (await nativeDialog(title, text, choices)).id;
  return new Promise<string>(resolve => {
    const dialog = document.createElement("dialog");
    dialog.className = "nd-dialog recovery-dialog";
    dialog.setAttribute("aria-label", title);
    dialog.innerHTML = `<div class="nd-header"><strong class="nd-title">${escapeHTML(title)}</strong></div>
      <p>${escapeHTML(text)}</p><div class="recovery-list"></div>`;
    for (const choice of [...choices, {id:"cancel",label:t("取消")}]) {
      const button = document.createElement("button");
      button.textContent = choice.label;
      button.onclick = () => dialog.close(choice.id);
      dialog.querySelector(".recovery-list")!.appendChild(button);
    }
    dialog.onclose = () => { dialog.remove(); resolve(dialog.returnValue); };
    document.body.appendChild(dialog);
    dialog.showModal();
  });
}

async function showRecoveryDialog() {
  if (document.querySelector(".recovery-dialog")) return;
  const entries = await Solid.listRecovery();
  if (!entries.length) {
    showToast("没有可恢复的文档");
    return;
  }
  if(nativeCanvas){
    const choice=await nativeDialog("恢复文档","作为未保存的副本打开",entries.map(e=>({id:e.id,label:e.title+" · "+new Date(e.savedAt).toLocaleString()})));
    if(choice.id){apply(await Solid.recoverDocument(choice.id));vp.fit()}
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

async function openFlatView() {
  if (!snap || draft || wmDraft || snap.sketch || evalPanel) throw new Error("请先完成当前操作");
  const docId=snap.docId,revision=snap.revision,seq=++flatViewSequence;
  const {flat,bodies}=await Solid.previewFlatSheet();
  if (!flat || docId!==snap?.docId || revision!==snap.revision || seq!==flatViewSequence || draft || wmDraft) return;
  applyViewportSelection([],true);
  const restore=vp.showFlatSheet(bodies,flat.bends,flat.width,flat.thickness);
  const bar=document.createElement("div");
  bar.className="sheet-fold-bar";
  bar.setAttribute("role","toolbar");
  bar.setAttribute("aria-label","展开状态");
  bar.innerHTML=`<strong>展开</strong><span class="sheet-up">↑ 上折</span><span class="sheet-down">↓ 下折</span>
    ${flat.bends.length?'<button type="button" data-stage>逐弯预览</button>':""}
    <button type="button" data-plan>展开图</button><button type="button" data-fold title="返回折叠状态 (Esc)">折叠</button>`;
  $("#viewport").appendChild(bar);
  closeFlatView=()=>{
    closeFlatView=undefined;
    bar.remove();
    restore();
  };
  bar.querySelector("[data-stage]")?.addEventListener("click",()=>{
    if(docId!==snap?.docId || revision!==snap.revision || seq!==flatViewSequence) return;
    closeFlatView?.();
    const dispose=openSheetStage({
      open:(dock,pick)=>vp.openSheetStage(dock,pick),
      compute:(input,signal)=>Solid.previewSheetStage.with({signal})(input,docId,revision),
      plan:()=>void runCommand("sheet:flat"),
      cancel:()=>closeFlatView?.(),
    });
    closeFlatView=()=>{
      closeFlatView=undefined;
      dispose();
    };
  });
  bar.querySelector("[data-fold]")!.addEventListener("click",closeFlatView);
  bar.querySelector("[data-plan]")!.addEventListener("click",()=>void runCommand("sheet:flat"));
}

let savingDocument = false;

function openDocumentBrowser(key?: KeyboardEvent) {
  if (!snap || isNewDocDialogOpen() || document.querySelector("dialog[open]")) return;
  hideAllPopups();
  browseDocuments(snap.tabs ?? [], id => {
    void sketch.finishDrag(true).then(() => Solid.switchTab(id)).then(apply).catch(err => showToast(err, true));
  }, key);
}

async function runCommand(id: string) {
  if (openingDocument || externalOpens) return;
  if (snap?.docType === "home" && !["open", "new", "newDialog", "recover", "app:settings", "refresh"].includes(id)) return;
  if (id === "browseDocuments") { openDocumentBrowser(); return; }
  if (id === "view:orient") { openViewOrientation(); return; }
  if (nativeCanvas && id.startsWith("render:")) { await syncNative("renderCommand", id.slice(7)); return; }
  if (id!=="sheet:unfold" && id!=="sheet:flat" && !id.startsWith("view:") && !id.startsWith("export:")) {
    ++flatViewSequence;
    closeFlatView?.();
  }
  if (id === "view:side") id = "view:" + sideView();
  if (id === "sketch:Side" || id === "sketch:Right") id = "sketch:" + sidePlane();
  if (!snap && id !== "refresh") return;
  if (snap?.sketch && !id.startsWith("view:")) await sketch.flushEdits();
  hideAllPopups();
  try {
    if (motionEditor) {
      if (id==="asm:motion") {managerTab="props";renderLeftPanels();return}
      if (id==="undo"||id==="redo") {motionEditor.cancel();return}
      if (/^(asm:|evaluate:|edit:|feature:|ref:|sketch:|view:section)/.test(id)) throw Error("请先确定或取消运动研究");
    }
    if (snap?.docType==="part" && (draft || wmDraft)) {
      const active=wmDraft?"weld:"+wmDraft.kind:draft?.plastic||draft?.wall?"plastic:":draft?.kind??"";
      if (mechanicalConflict(active,id)) throw Error("请先确定或取消当前特征");
      if ((id==="undo" || id==="redo") && !rebuilding && (wmDraft||draft?.plastic||draft?.wall||draft?.sheet)) {
        cancelFeaturePM();
        return;
      }
    }
    if (id.startsWith("plastic:")) {
      if (!snap || snap.docType!=="part" || snap.sketch || snap.sketch3d) throw Error("请先退出草图并选择零件");
      if (draft || wmDraft || rebuilding) throw Error("请先确定或取消当前特征");
      openPlasticPM(snap,id.slice("plastic:".length));
      return;
    }
    if (id.startsWith("sheet:form:")) {
      if (!snap || snap.features[0]?.kind!=="sheet" || snap.sketch) throw new Error("请先退出草图并建立钣金基体");
      if (draft||wmDraft) throw new Error("请先确认或取消当前特征");
      await openEditFeature(snap.features[0].id,id.slice("sheet:form:".length));
      return;
    }
    if (id.startsWith("style:")) {
      applyAppSettings({ ...getAppSettings(), displayStyle: id.slice("style:".length) as DisplayStyle });
      return;
    }
    if (id.startsWith("scene:")) {
      markUserScenePresetOverride();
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
      const isHidden = hidden.has(`${kind}:${objId}`) || hidden.has(objId) ||
        (kind==="surface" && !!snap?.surfaces?.find(s=>s.featureId===objId)?.hidden);
      apply(await Solid.setVisible(kind, objId, isHidden));
      return;
    }
    if (id.startsWith("vis:")) {
      const k = id.slice("vis:".length) as keyof VisibilityFlags;
      if (k in visibility) {
        visibility = { ...visibility, [k]: !visibility[k] };
        if (k === "planes" && snap) planeVisibilityByDocument.set(snap.docId, visibility.planes);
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
        bodyAppearances = { ...bodyAppearances };
        for (const bid of ids) bodyAppearances[bid] = color;
        vp.setBodyColors(bodyAppearances);
        renderTreePanel();
      }
      return;
    }
    if (id.startsWith("taskpane:")) {
      if(nativeCanvas){void syncNative("task",id.slice(9));return}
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
      if (sub === "filters") {
        if (!activeFilterSet()) { showToast("可在零件、装配体或二维草图中使用选择过滤器",false); return; }
        filterBarOpen = !filterBarOpen;
        syncFilterBar();
        return;
      }
      if (sub === "perspective") {
        if (snap?.docType === "drawing") return;
        const settings = getAppSettings();
        settings.controls.perspective = !settings.controls.perspective;
        applyAppSettings(settings);
        renderHeadsUp();
        return;
      }
      if (sub === "prev") { vp.previousView(); renderHeadsUp(); return; }
      if (sub === "zoomArea") { vp.setZoomToAreaMode(true); showToast("拖动框选放大区域", false); return; }
      if (sub === "section") {
        if (sectionCfg.enabled && evalPanel !== "section") {
          sectionCfg = { ...sectionCfg, enabled: false, editing: false };
          asmSectionDragPreviewing = false;
          ++asmSectionSeq;
          vp.setSectionView(null);
          vp.setAssemblySection(null);
          renderHeadsUp();
        } else {
          const offset = sectionCfg.enabled ? sectionCfg.offset : computeDefaultSectionOffset(sectionCfg.normal);
          sectionCfg = { ...sectionCfg, enabled: true, offset, editing: true };
          asmSectionDragPreviewing = false;
          vp.setSectionView(sectionCfg);
          if (snap?.docType === "assembly") {
            void applyAssemblySectionSlice();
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

      case "findReferences": {
        if (!snap?.assembly && !snap?.drawing) return;
        if (nativeCanvas) await syncNative("references");
        else {
          const report = await Solid.documentReferences();
          if (report.docId === snap.docId) showFileReferences(report);
        }
        break;
      }

      case "inferFeatures": {
        if (!snap?.assembly || !snap.exactAvailable || !snap.docId) throw Error(t("需要含缓存网格的装配体和 OCCT"));
        const {docId,revision}=snap;
        const choice = await chooseInferredCopy();
        if ((choice!=="all" && choice!=="only") || openingDocument || externalOpens) return;
        openingDocument=Promise.resolve().then(async()=>{
          guardOpenInput();
          const next=await Solid.inferAssemblyFeatures(docId,revision,choice==="only");
          apply(next);
          await afterOpeningFrame();
          showToast(next.message);
        });
        try {await openingDocument} finally {openingDocument=null;guardOpenInput()}
        break;
      }
      case "openAssemblyWithReferences":
      case "openStepAssembly":
      case "openSolidWorksHistory":
      case "open": {
        const reconstruct = id === "openSolidWorksHistory";
        const assembly = id === "openStepAssembly";
        if (id === "open" && !(await Solid.confirmDiscard())) return;
        const refs = id === "openAssemblyWithReferences" ? await Solid.pickAssemblyReferences() : null;
        const path = refs ? refs.path : await (assembly ? Solid.pickStepAssemblyPath() :
          reconstruct ? Solid.pickSolidWorksPath() : Solid.pickDocumentPath());
        if (!path || openingDocument || externalOpens) return;
        // Install the guard before the bridge can publish a change event.
        openingDocument = Promise.resolve().then(async () => {
          guardOpenInput();
          const next = await (refs ? Solid.openAssemblyWithReferences(path, refs.searchRoots) :
            assembly ? Solid.openStepAssemblyPath(path) :
            reconstruct ? Solid.openSolidWorksHistory(path) : Solid.openPath(path));
          const sameTab = next.docId === snap?.docId;
          if (sameTab) resetTransientWorkspaceState();
          apply(next);
          if (sameTab && next.docType === "part") vp.fit();
          await afterOpeningFrame();
        });
        try {
          await openingDocument;
        } finally {
          openingDocument = null;
          guardOpenInput();
        }
        break;
      }

      case "save":
      case "saveAs":
        if (savingDocument) return;
        savingDocument = true;
        try {
          const path = await (id === "save" ? Solid.save() : Solid.saveAs());
          if (path) {
            const next = await Solid.stateFor(lastBodyRev);
            if (next.docId !== snap?.docId || next.revision !== snap.revision) apply(next);
          }
        } finally {
          savingDocument = false;
        }
        break;

      case "exportStl":
        await exportModelFile("stl");
        break;

      case "export:solidworks": {
        if (!snap) break;
        const format = snap.docType === "drawing" ? "slddrw" : snap.docType === "assembly" ? "sldasm" : "sldprt";
        if (format === "slddrw") {
          if (!await Solid.exportDrawingFile(format)) break;
          apply(await Solid.stateFor(lastBodyRev));
        } else if (!await exportModelFile(format)) break;
        showToast(snap.message, false);
        break;
      }
      case "export:step-exact":
      case "export:brep":
      case "export:fcstd":
      case "export:f3d":
      case "export:sldprt":
      case "export:iges":
        if (!snap || snap.docType === "drawing") throw new Error("请切换至零件或装配体");
        if (snap.docType === "assembly" && id !== "export:step-exact") throw new Error("装配体精确交换请选择 STEP");
        if (await exportModelFile(id.slice("export:".length))) {
          showToast(snap.message, false);
        }
        break;

      case "exportStep":
      case "export:step":
        await exportModelFile("step");
        break;

      case "export3mf":
      case "export:3mf":
        await exportModelFile("3mf");
        break;

      case "exportObj":
      case "export:obj":
        await exportModelFile("obj");
        break;

      case "exportGlb":
      case "export:glb":
        if (!snap || snap.docType === "drawing") throw new Error("请切换至零件或装配体文档");
        await exportModelFile("glb");
        break;

      case "export:mjcf":
      case "export:sdf":
      case "export:usda":
        if (snap?.docType !== "assembly") throw new Error("请切换至装配体文档");
        await exportModelFile(id.slice(7));
        break;
      case "exportUrdf":
      case "export:urdf":
        if (!snap || snap.docType !== "assembly") throw new Error("URDF 导出仅适用于装配体文档");
        await exportModelFile("urdf");
        break;

      case "export:slicer":
      case "export:slicer-3mf":
      case "export:slicer-stl": {
        if (!snap || snap.docType === "drawing") throw new Error("请切换至零件或装配体文档");
        const fmt = id === "export:slicer-3mf"
          ? "3mf"
          : id === "export:slicer-stl"
            ? "stl"
            : await chooseSlicerFormat();
        if (!fmt) break;
        const res = await Solid.sendToSlicer(fmt);
        apply(await Solid.stateFor(lastBodyRev));
        showToast(res.message || `已导出切片文件：${res.path}`, false);
        break;
      }

      case "exportDxf":
      case "export:dxf": {
        const skId = snap?.sketch?.id ?? (selectedTreePrimary.startsWith("sketch:") ? selectedTreePrimary.slice(7) : snap?.sketches[0]?.id ?? "");
        await Solid.exportSketchDXF(skId);
        apply(await Solid.stateFor(lastBodyRev));
        break;
      }

      case "undo": case "redo":
      case "rebuild": case "forceRebuild": case "requireExact": {
        if (id === "requireExact" && snap?.docType !== "part") break;
        if (!snap || rebuilding) break;
        if (snap.sketch && (id === "undo" || id === "redo")) sketch.clearPending();
        const task = { docId: snap.docId, revision: snap.revision };
        if (snap.docType === "part") rebuilding = task;
        try {
          const next = await (id === "undo" ? Solid.undo()
            : id === "redo" ? Solid.redo()
            : id === "requireExact" ? Solid.setRequireExact(!snap.kernel?.required, task.docId, task.revision)
            : id === "forceRebuild" ? Solid.rebuildAll() : Solid.rebuildChanged());
          if (snap.docId === task.docId && next.docId === task.docId && next.revision >= snap.revision) apply(next);
        } finally { if (rebuilding === task) rebuilding = null; }
        break;
      }
      case "repairReference":
        await showReferenceRepair(apply, targets => vp.previewReferences(targets));
        break;

      case "refresh":
        apply(await Solid.stateFor(0));
        break;

      case "edit:delete":
        await handleDeleteAction();
        break;

      case "sketch:endChain":
        sketch.endChain();
        break;
      case "sketch:select":
        sketch.setTool("select");
        break;
      case "sketch:Front":
      case "sketch:Top":
      case "sketch:Right":
      case "sketch:Left":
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
        if (selectedTreePrimary.startsWith("plane:") || selectedTreePrimary.startsWith("refPlane:") || selectedTreePrimary.startsWith("refFrame:")) {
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

      case "sketch:new3d": { // port-sketch3d: Start a new 3D Sketch
        if (snap?.sketch3d) {
          showToast(`当前已在编辑 ${snap.sketch3d.name}`, false);
          return;
        }
        if (snap?.sketch) {
          await sketch.finishDrag(true);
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
        if (snap?.sketch3d) { // port-sketch3d
          confirmAtCursor = null;
          apply(await Solid.finishSketch3D());
          break;
        }
        await sketch.finishDrag(true);
        confirmAtCursor = null;
        activeSketchAdvPM = null; // port-sketch3d
        activeTool = "select";
        sketch.setTool("select");
        apply(await Solid.finishSketch());
        break;

      case "sketch:cancel":
        if (snap?.sketch3d) { // port-sketch3d
          confirmAtCursor = null;
          apply(await Solid.cancelSketch3D());
          break;
        }
        await sketch.finishDrag(false);
        confirmAtCursor = null;
        activeSketchAdvPM = null; // port-sketch3d
        activeTool = "select";
        sketch.setTool("select");
        apply(await Solid.cancelSketch());
        break;

      // port-sketch3d: 2D Sketch Power Tools & PropertyManagers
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
          .filter((s) => (s.kind === "edge" || s.kind === "vertex") && s.edgeRef)
          .map((s) => edgeRefWithTopo(s.edgeRef!, s.topoId));
        const faces = vpSelection.filter((s) => s.kind === "face" && s.faceRef).map((s) => ({ ...s.faceRef!, topoId: s.topoId }));
        if (edges.length > 0 || faces.length > 0) {
          apply(await Solid.convertEntities(edges, faces));
          sketch.setSelection([]);
          return;
        }
        activeTool = "convert";
        sketch.setTool("convert");
        renderTopCommandBar();
        renderProps();
        showToast("单击实体顶点、边线或面，将其投影到当前草图", false);
        break;
      }

      case "feature:extrude":
      case "feature:extrudeCut":
      case "feature:revolve":
      case "feature:revolveCut":
      case "feature:pipe":
      case "feature:pipeCut":
      case "feature:sweep":
      case "feature:sweep_cut": // port-part-adv
      case "feature:loftCut":
      case "feature:loft_cut": // port-part-adv
      case "feature:loft":
      case "feature:boundary": // port-part-adv
      case "feature:boundary_cut": // port-part-adv
      case "feature:hole":
      case "feature:pattern":
      case "feature:curvePattern": // port-part-adv
      case "feature:sketchPattern": // port-part-adv
      case "feature:splitLine": // port-part-adv
      case "feature:wrap": // port-part-adv
      case "feature:rib": {
        await openSketchBasedFeaturePM(id.slice("feature:".length));
        break;
      }

      case "surface:extrude":
      case "surface:loft":
      case "surface:network":
      case "surface:boundary":
      case "surface:fill":
      case "surface:nurbs":
      case "surface:blend":
      case "surface:knit":
      case "surface:thicken":
      case "surface:extend":
      case "surface:offset":
      case "surface:untrim":
      case "surface:trim": {
        if (!snap) break;
        const params = surfaceDraft(snap,id,selectedTreeKeys,selectedEdges.map(e=>e.topoId ?? ""));
        editFeatureId = "";
        evalPanel = null;
        draft = {...defaultDraft(params.kind!,null,snap),...params};
        vp.clearGhostPreview();
        applyViewportSelection([],true);
        managerTab = "props";
        syncSelectionFilterToDraft(draft);
        render();
        schedulePreview();
        break;
      }
      case "feature:sheet": {
        if (!snap || snap.docType !== "part" || snap.sketch || snap.features.length || snap.bodies.length || snap.imported) {
          throw new Error("钣金基体需要没有实体特征的零件，请先退出草图");
        }
        editFeatureId = "";
        evalPanel = null;
        draft = defaultDraft("sheet", null, snap);
        selectedTreeKeys = [];
        selectedTreePrimary = "";
        vpSelection = [];
        managerTab = "props";
        syncSelectionFilterToDraft(draft);
        render();
        schedulePreview();
        break;
      }
      case "sheet:edit": {
        if (!snap || snap.features[0]?.kind !== "sheet" || snap.sketch) throw new Error("请先退出草图并建立钣金基体");
        await openEditFeature(snap.features[0].id);
        break;
      }
      case "sheet:unfold": {
        if (closeFlatView) closeFlatView();
        else await openFlatView();
        break;
      }
      case "sheet:flat":
      case "export:bend-csv":
      case "export:flat-dxf": {
        if (draft) throw new Error("请先确认或取消当前特征");
        const docId = snap?.docId, revision = snap?.revision;
        const save = async (format:"flat-dxf" | "bend-csv") => {
          if (snap?.docId !== docId || snap?.revision !== revision) throw new Error("模型已更改，请重新生成展开图");
          const path = await Solid.exportFile(format);
          if (path) showToast("已导出 " + path);
        };
        if (id === "sheet:flat") {
          const flat = await Solid.sheetPattern();
          if (!flat) throw new Error("没有可用的钣金展开图");
          if (snap?.docId !== docId || snap?.revision !== revision) throw new Error("模型已更改，请重新生成展开图");
          showFlatDialog(flat, currentUnits(), save);
        } else await save(id==="export:bend-csv"?"bend-csv":"flat-dxf");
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
      case "feature:thread": // port-part-adv
      case "feature:replaceFace":
      case "feature:moveFace":
      case "feature:deleteFace":
      case "feature:dome": // port-part-adv
      case "feature:splitBody": // port-part-adv
      case "feature:moveCopyBody": // port-part-adv
      case "feature:deleteKeepBody": { // port-part-adv
        openBodyFeaturePM(id.slice("feature:".length));
        break;
      }

      // port-weldments: Weldments commands
      case "weld:structuralMember":
      case "weld:weldmentTrim":
      case "weld:endCap":
      case "weld:gusset":
      case "weld:weldBead":
      case "weld:cutList": {
        void openWeldmentPM(id.slice("weld:".length) as WeldmentCommandKind);
        break;
      }

      // port-part-adv: 3D Curves creation PropertyManagers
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

      // port-part-adv: Material Library, Draft Analysis, Zebra Stripes & Curvature Shading
      case "evaluate:material": {
        if (!snap || snap.docType !== "part") { showToast("请在零件文档中编辑材料"); return; }
        const doc = snap;
        if (!materialsCache) {
          try {
            materialsCache = await Solid.listMaterials();
          } catch (err) {
            showToast(err, true);
            return;
          }
        }
        if (snap !== doc) return;
        const selected = new Set(vpSelection.map(item => item.bodyId).filter(Boolean));
        const target = selected.size === 1 ? doc.bodies.find(b => selected.has(b.id)) : undefined;
        selectMaterialTarget(doc, target?.id ?? "");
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
        openRefPlaneEditor();
        break;

      case "dimxpert:size":
      case "dimxpert:auto":
        openSizeEditor(id==="dimxpert:auto");
        break;
      case "dimxpert:manager":
        if(!draft && !snap?.sketch) {evalPanel=null;managerTab="dimxpert";render();}
        break;
      case "dimxpert:csv": {
        const path=await Solid.exportFile("pmi-csv");
        if(path)showToast("已导出检验尺寸 "+path,false);
        break;
      }
      case "ref:point":
      case "ref:csys":
        openDatumEditor(id === "ref:csys");
        break;

      case "ref:axis":
        await createRefAxisFromSelection();
        break;

      case "evaluate:measure": {
        asmPanel = null;
        measureError = "";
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
        if (!snap) return;
        const { docId, revision } = snap;
        if (snap.docType === "assembly") {
          const result = await Solid.assemblyMassProperties();
          if (snap?.docId !== docId || snap.revision !== revision) return;
          asmMassResult = result;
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
        const version = ++measureVersion;
        // port-part-adv: 0 density automatically uses assigned part/body material density (defaults to 7850).
        const mass = await Solid.massPropertiesInFrame(0, measureFrameId);
        if (version !== measureVersion || snap?.docId !== docId || snap.revision !== revision) return;
        if (mass.error) throw new Error(mass.error);
        massResult = {
          basis: mass.basis,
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
        sectionCfg = { ...sectionCfg, enabled: true, offset, editing: true };
        asmSectionDragPreviewing = false;
        vp.setSectionView(sectionCfg);
        if (snap?.docType === "assembly") {
          void applyAssemblySectionSlice();
        }
        evalPanel = "section";
        asmPanel = null;
        draft = null;
        managerTab = "props";
        render();
        break;
      }

      case "evaluate:exact": {
        await inspectExact(0, "");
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
        if(nativeCanvas){void syncNative("task","help");return}
        taskPaneTab = "help";
        render();
        break;

      case "help:about":
        showToast("openSolid 参数化 CAD 原型 · Go + mygo + TypeScript", false);
        break;

      case "app:settings":
        openSettingsModal();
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
          if (mapped === "mirror") activeSketchAdvPM = null;
          sketch.setTool(mapped);
        }
        break;
    }
  } catch (err) {
    showToast(err, true);
    snap = (await Solid.stateFor(lastBodyRev)) as SnapshotEx;
    expandViewportTriangles(snap.bodies ?? []);
    if (snap.bodiesOmitted) {
      snap.bodies = cachedBodies;
      snap.surfaces = cachedSurfaces;
    }
    render();
  }
}

function computeDefaultSectionOffset(normal: { x: number; y: number; z: number }): number {
  const n = new THREE.Vector3(normal.x, normal.y, normal.z).normalize();
  const vpCenter = vp.getModelBoundsCenter();
  if (vpCenter) {
    return Number(new THREE.Vector3(vpCenter.x, vpCenter.y, vpCenter.z).dot(n).toFixed(2));
  }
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
  const editingSketch = snap?.sketch?.id;
  const isCut = ["extrudeCut", "revolveCut", "loftCut", "pipeCut", "sweep_cut", "loft_cut", "boundary_cut"].includes(rawKind); // port-part-adv
  const kind = rawKind.endsWith("_cut") ? rawKind.slice(0, -4) : isCut ? rawKind.slice(0, -3) : rawKind; // port-part-adv
  if (snap?.sketch) {
    await sketch.finishDrag(true);
    apply(await Solid.finishSketch());
  }
  if (snap?.sketch3d) { // port-sketch3d: auto-finish 3D sketch before starting Sweep/Loft
    apply(await Solid.finishSketch3D());
  }
  const hasCurvePath = (snap?.curves3d?.length ?? 0) > 0 || (snap?.sketches3d?.length ?? 0) > 0;
  if (!snap || (snap.sketches.length === 0 && !(kind === "curvePattern" && hasCurvePath))) {
    showToast("还没有草图，无法创建特征", true);
    return;
  }
  const totalPathSources = snap.sketches.length + (snap.sketches3d?.length ?? 0) + (snap.curves3d?.length ?? 0);
  if (kind === "sweep" && totalPathSources < 2) {
    showToast("扫描需要轮廓草图和一个 2D/3D 路径草图或 3D 曲线", true);
    return;
  }
  if ((kind === "loft" || kind === "boundary") && snap.sketches.length < 2) {
    showToast(kind === "boundary" ? "边界特征至少需要两个轮廓草图" : "放样至少需要两个轮廓草图", true);
    return;
  }
  if ((kind === "pattern" || kind === "curvePattern" || kind === "sketchPattern") && snap.features.length === 0) {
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
  const pickedProfiles = kind==="loft" ? selectedTreeKeys.filter(k=>k.startsWith("sketch:")).map(k=>k.slice(7)) : [];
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
    if (kind==="pipe") draft.pathSketchId = pickedSketchId;
    else draft.sketchId = pickedSketchId;
  }
  if (kind === "sweep" && draft.sketchId === draft.pathSketchId) {
    draft.pathSketchId = snap.sketches.find(s => s.id !== draft?.sketchId)?.id ?? "";
  }
  if (kind === "extrude" || kind === "revolve") {
    const closed = [...snap.sketches].reverse().filter(s => s.contours?.length);
    draft.sketchId = editingSketch || pickedSketchId || closed.find(s => !s.consumed)?.id || closed[0]?.id || draft.sketchId;
  }
  if (kind==="loft") {
    const ids = Array.from(new Set([...pickedProfiles,draft.sketchId,draft.secondSketchId,...snap.sketches.map(s=>s.id)].filter(Boolean))).slice(0,Math.min(16,Math.max(pickedProfiles.length,2)));
    draft = {...draft, ruled:true, activeSlot:"", sourceFeature:"", sketchId:ids[0]!, secondSketchId:ids[1]!, profileSketchIds:ids};
  }
  if (isCut) {
    draft.op = "cut";
    if (kind === "extrude") {
      draft.contourIds = defaultCut(snap.sketches.find(s => s.id === draft?.sketchId)?.contours ?? []);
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
  if (kind === "shell") {
    draft.faces = vpSelection.filter(i => i.kind === "face" && i.faceRef)
      .map(i => ({ ...i.faceRef!, topoId: i.topoId }));
    if (!draft.faces.length && selectedFace) {
      draft.faces = [{ topoId: selectedFace.topoId, point: selectedFace.point, normal: selectedFace.normal }];
    }
  }
  if (kind === "draft" || kind === "replaceFace" || kind === "moveFace" || kind === "deleteFace" || kind === "dome" || kind === "wrap" || kind === "splitLine" || kind === "thread") { // port-part-adv
    const faces = vpSelection.filter((i) => i.kind === "face" && i.faceRef).map((i) => ({ ...i.faceRef!, topoId: i.topoId }));
    draft.faces = faces;
    draft.targetFaces = faces;
    if (kind === "draft") draft.draft = 3;
    if (kind === "replaceFace" || kind === "moveFace" || kind === "deleteFace") {
      draft.sketchId = "";
      draft.distance = kind === "moveFace" ? 1 : 0;
      if (kind === "replaceFace") {
        draft.sourceFeature = "";
        draft.replacePlane = "";
      }
      draft.delta = { x: 0, y: 0, z: 0 };
    }
    if (kind === "dome") draft.depth = 5;
    if (kind === "thread") { draft.depth = 15; draft.threadPitch = 1.5; draft.threadOp = "cut"; }
  }
  if ((kind === "fillet" || kind === "chamfer") && selectedEdges.length > 0) {
    draft.edges = [...selectedEdges];
  }
  if (["moveCopyBody", "splitBody", "combine", "deleteKeepBody"].includes(kind)) {
    draft.sketchId = "";
    draft.angle = 0;
  }
  if (kind === "combine") draft.combineOp = "add";
  if (kind === "deleteKeepBody") draft.bodyIndices = [0];
  if (kind === "moveCopyBody") {
    draft.delta = { x: 20, y: 0, z: 0 };
    draft.count = 1;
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
    if (kind === "view") {
      const next = await Solid.deleteDrawingView(id);
      if (drwPanel === "editView" && drwViewDraft.editViewId === id) {
        drwPanel = null;
        managerTab = "tree";
      }
      apply(next);
    }
    else if (kind === "bom") apply(await Solid.deleteBOMTable(id));
    else if (kind === "balloon") apply(await Solid.deleteBalloon(id));
    else if (kind === "control") apply(await Solid.applyDrawingControl({action:"delete",id},snap.docId,snap.revision));
    else if (kind === "dimension") apply(await Solid.deleteDrawingDimension(id));
    else if (kind === "note") apply(await Solid.deleteDrawingNote(id));
    else if (kind === "centermark") apply(await Solid.deleteCentermark(id));
    else if (kind === "centerline") apply(await Solid.deleteDrawingCenterline(id));
    else if (kind === "holeCallout") apply(await Solid.deleteDrawingHoleCallout(id));
    else if (kind === "holeTable") apply(await Solid.deleteDrawingHoleTable(id));
    else if (kind === "revisionTable") apply(await Solid.deleteDrawingRevisionTable(id));
    else if (kind === "cutListTable") apply(await Solid.deleteDrawingCutListTable(id));
    else if (kind === "weld") apply(await Solid.deleteDrawingWeld(id));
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
    // A selected endpoint belongs to its segment. Never fall through to
    // a stale FeatureManager node when deleting in sketch edit mode.
    if (sketch.selectedPoints.length) {
      const points = sketch.selectedPoints.filter(pt => pt.entity !== "");
      if (points.length === 0) {
        showToast("草图原点不能删除", false);
        return;
      }
      if (points.some(pt => !snap?.sketch?.entities.some(e => e?.id === pt.entity && e.kind === "point"))) {
        showToast("端点不能单独删除，请选择所属草图线段",false);
        return;
      }
      sketch.setSelection([]);
      apply(await Solid.deleteEntities(points.map(pt => pt.entity)));
    }
    return;
  }
  if (selectedTreePrimary.includes(":")) {
    const idx = selectedTreePrimary.indexOf(":");
    const kind = selectedTreePrimary.slice(0, idx);
    const id = selectedTreePrimary.slice(idx + 1);
    if (kind === "sketch" || kind === "feature" || kind === "refPlane" || kind === "refAxis" || kind === "refFrame" || kind === "refPoint") {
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

let revealingDoc = "";
let isolationPending = false;

async function changeIsolation(mode: string, ids: string[] = [], source = snap) {
  if (!source || source.docId !== snap?.docId || source.revision !== snap?.revision ||
      isolationPending || visibilityPending) return;
  isolationPending = true;
  stopRevealing();
  try {
    const delta = await Solid.setIsolation(ids, mode, source.docId, source.revision);
    apply(delta);
    if (snap?.docId === source.docId) canvas.focus({ preventScroll: true });
  } catch (err) {
    showToast(err, true);
  } finally {
    isolationPending = false;
  }
}

function chosenForIsolation(source: Snapshot, id: string) {
  if (source.assembly) {
    const owners = new Map(source.assembly.leaves?.map(c => [c.id, c.ownerId || c.id]));
    const selected = [...selectedAsmCompIds, ...vpSelection.flatMap(p => p.componentId ? [p.componentId] : [])];
    return isolationTargets(source, id, selected.map(key => owners.get(key) || key));
  }
  const selected = selectedTreeKeys.filter(k => k.startsWith("body:")).map(k => k.slice(5));
  for (const item of vpSelection) if (item.bodyId) selected.push(item.bodyId);
  return isolationTargets(source, id, selected);
}

function isolateItem(source: SnapshotEx | null, id: string) {
  if (!source || !viewportVisibilityReady()) return;
  const ids = chosenForIsolation(source, id);
  if (ids.length) void changeIsolation("hidden", ids, source);
  else showToast("请选择部分可见实体或零部件", true);
}

function renderIsolation(s: SnapshotEx) {
  const host = document.querySelector<HTMLElement>("#ui-overlays");
  let bar = document.getElementById("isolate-bar");
  if (!host || !s.isolation) {
    bar?.remove();
    return;
  }
  const state = s.isolation;
  if (!bar) {
    bar = document.createElement("div");
    bar.id = "isolate-bar";
    bar.setAttribute("role", "toolbar");
    host.append(bar);
  }
  bar.setAttribute("aria-label", t("孤立"));
  bar.replaceChildren();
  const title = document.createElement("span");
  title.textContent = t("孤立") + " (" + state.ids.length + ")";
  bar.append(title);
  const add = (mode: string, label: string, glyph: string) => {
    const button = document.createElement("button");
    button.type = "button";
    button.dataset.mode = mode;
    button.title = t(label);
    button.setAttribute("aria-label", t(label));
    if (mode !== "exit") button.setAttribute("aria-pressed", String(state.mode === mode));
    button.innerHTML = icon(glyph);
    if (mode === "exit") button.append(t("退出孤立"));
    button.onclick = () => {
      if (state.mode !== mode) void changeIsolation(mode, [], s);
    };
    bar.append(button);
  };
  add("hidden", "隐藏未选中项", "hideShow");
  add("transparent", "未选中项透明显示", "appearance");
  if (s.assembly) add("wire", "未选中项线架图显示", "wire");
  add("exit", "退出孤立", "done");
}

let visibilityPending = false;

function stopRevealing() {
  if (!revealingDoc) return;
  revealingDoc = "";
  vp.previewHidden(false);
}

// A stale pick must never be applied to a new tab, including a new revision
// with the same body ordinals. The service checks the guard under its lock.
async function changeVisibility(ray: NonNullable<ReturnType<Viewport["visibilityRay"]>>, hidden: boolean) {
  if (visibilityPending || !snap) return;
  const { docId, revision } = snap;
  visibilityPending = true;
  try {
    const next = await Solid.setVisibleAt({ ...ray, docId, revision, hidden });
    if (next && snap?.docId === docId && snap.revision === revision) apply(next);
  } catch (err) {
    if (snap?.docId === docId) showToast(err, true);
  } finally {
    visibilityPending = false;
  }
}

function viewportVisibilityReady() {
  const hasTargets = snap?.assembly ? snap.assembly.components?.length :
    snap?.docType === "part" && (snap.bodies?.length || snap.surfaces?.length);
  return snap && !!hasTargets &&
    activeTool === "select" && !snap.sketch && !snap.sketch3d && !draft && !wmDraft && !curve3DDraft &&
    !asmPanel && !asmDragStarted && !evalPanel && !pmiEditor && !sectionCfg.enabled && !closeFlatView &&
    !motionEditor && !openingDocument && !externalOpens && !rebuilding && !hasOpenPopup() && !document.querySelector(".ctx-menu, .other-menu, dialog[open]");
}

function visibilityKey(e: KeyboardEvent) {
  if (revealingDoc) {
    if (e.key === "Escape" || e.key === "Tab") {
      e.preventDefault();
      if (e.key === "Escape") stopRevealing();
      return true;
    }
    if (!["Control", "Shift"].includes(e.key)) stopRevealing();
  }
  if (!snap || snap.isolation || e.key !== "Tab" || e.isComposing || e.altKey || e.metaKey || (e.ctrlKey && !e.shiftKey) ||
      (e.target !== document.body && e.target !== canvas) || !viewportVisibilityReady()) return false;
  const ray = vp.visibilityRay();
  if (!ray) return false;
  if (e.ctrlKey) {
    // Preserve reverse document cycling when there are no hidden objects.
    if (!vp.previewHidden(true)) return false;
    revealingDoc = snap.docId;
  } else if (!e.repeat) {
    void changeVisibility(ray, e.shiftKey);
  }
  e.preventDefault();
  return true;
}

function revealPointer(e: PointerEvent) {
  if (!revealingDoc) return;
  if (e.button !== 0 || revealingDoc !== snap?.docId || !viewportVisibilityReady()) {
    stopRevealing();
    return;
  }
  e.preventDefault();
  e.stopImmediatePropagation();
  const ray = vp.visibilityRay(e.clientX, e.clientY);
  if (ray && e.isPrimary) void changeVisibility(ray, true);
}

function onKey(e: KeyboardEvent) {
  if (openingDocument || externalOpens) return;
  if (!snap || e.defaultPrevented) return;
  if (snap.docType === "home") return;
  if (e.key === "Escape" && !e.isComposing && rebuilding?.docId === snap.docId && rebuilding.revision === snap.revision) {
    e.preventDefault();
    if (!e.repeat) void Solid.cancelRebuild(snap.docId,snap.revision).then(ok=>{ if(ok)showToast("已请求取消重建"); }).catch(showToast);
    return;
  }
  if (isNewDocDialogOpen() || document.querySelector("dialog[open]")) return;
  if (motionEditor && !hasOpenPopup() && motionEditor.key(e)) return;
  if (closeFlatView && e.key==="Escape" && !e.isComposing) {
    e.preventDefault();
    closeFlatView();
    return;
  }
  if (isEditableElement(e.target)) {
    // Only the active PropertyManager owns these keys. Leave search, inline
    // rename, native select menus, IME composition and text undo alone.
    if (!e.isComposing && !e.repeat && !e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey &&
        (e.target instanceof HTMLInputElement || e.target instanceof HTMLSelectElement) &&
        e.target.closest("#panel-props") && (draft || wmDraft || asmPanel==="mate")) {
      if (e.key === "Escape" && (e.target instanceof HTMLSelectElement ||
          e.target.type === "number" || e.target.type === "checkbox")) {
        e.preventDefault();
        if (asmPanel==="mate") closeAssemblyPanel(true);
        else cancelFeaturePM();
      } else if (e.key === "Enter" && e.target.type === "number") {
        e.preventDefault();
        if (!e.target.reportValidity()) return;
        e.target.blur();
        if (asmPanel==="mate") void commitActiveMate(false);
        else if (draft) void commitFeature();
        else if (wmDraft) void commitWeldmentDraft();
      }
    }
    return;
  }
  const mod = e.ctrlKey || e.metaKey;
  const key = e.key.toLowerCase();

  if (nativeCanvas && !mod && !e.altKey && !e.shiftKey && !e.isComposing &&
      (e.key === "F9" || e.key === "F10" || e.key === "F11")) {
    e.preventDefault();
    if (!e.repeat) void syncNative("workspaceVisibility", e.key);
    return;
  }

  if (snap.assembly && !mod && !e.altKey && !e.isComposing && !e.repeat &&
      e.key === "Enter" && !(e.target instanceof HTMLButtonElement)) {
    const confirm = document.querySelector<HTMLButtonElement>("#qm-ok");
    if (confirm) { e.preventDefault(); confirm.click(); return; }
  }

  if (snap.sketch && !mod && !e.altKey && !e.isComposing && !hasOpenPopup() && sketch.handleSizeKey(e.key, e.shiftKey)) {
    e.preventDefault();
    return;
  }

  if (!mod && !e.altKey && !e.shiftKey && !e.isComposing && !hasOpenPopup()) {
    const filters = activeFilterSet();
    const kind = !snap.sketch && Object.hasOwn(filterKeys,key) ? filterKeys[key as keyof typeof filterKeys] : null;
    if (filters && (kind || key === "f5" || key === "f6")) {
      e.preventDefault();
      if (e.repeat) return;
      if (kind) filters.toggle(kind);
      else if (key === "f5") filterBarOpen = !filterBarOpen;
      else if (filters.size) filters.toggleEnabled();
      else filterBarOpen = true;
      refreshFilters();
      return;
    }
  }

  if (snap.isolation && e.key === "Escape" && !e.isComposing && viewportVisibilityReady() &&
      (e.target === document.body || e.target === canvas || (e.target instanceof Element && e.target.closest("#isolate-bar")))) {
    e.preventDefault();
    void changeIsolation("exit");
    return;
  }
  if (visibilityKey(e)) return;

  if (e.ctrlKey && e.key === "Tab" && !e.altKey && !e.metaKey && !e.isComposing) {
    e.preventDefault();
    if (!e.repeat) openDocumentBrowser(e);
    return;
  }

  // Reverse only with focus in the viewport. Keep keyboard traversal in
  // the fields, toolbar and feature tree.
  if (draft?.sheetForm?.angle && !draft.sheetInvalid && e.key==="Tab" && !e.repeat &&
      !mod && !e.shiftKey && !e.altKey && (e.target===document.body || e.target===document.querySelector("#canvas"))) {
    e.preventDefault();
    draft={...draft,sheetForm:{...draft.sheetForm,angle:-draft.sheetForm.angle}};
    renderProps();
    schedulePreview();
    return;
  }
  // Tab flips mate alignment live during Assembly Mate PM
  if (!mod && !e.altKey && e.key === "Tab" && snap.docType === "assembly" && asmPanel === "mate") {
    if(mateDraft.kind==="chain" || mateDraft.invalidInput || mateSaving || e.repeat)return;
    e.preventDefault();
    mateDraft = {
      ...mateDraft,
      ...(isMechanical(mateDraft.kind) || canFlipLimit(mateDraft.kind, mateDraft.refs.map(r => r.ref))
        ? { flip: !mateDraft.flip }
        : { alignment: mateDraft.alignment === "aligned" ? "antiAligned" : "aligned" }),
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
  if (mod && e.key === ",") { e.preventDefault(); openSettingsModal(); return; }
  if (mod && e.altKey && key === "f") { e.preventDefault(); void runCommand("feature:fillet"); return; }
  if (mod && e.altKey && key === "c") { e.preventDefault(); void runCommand("feature:chamfer"); return; }
  if (mod && e.altKey && key === "r") { e.preventDefault(); void runCommand("feature:circular"); return; }

  if (mod && !e.shiftKey && !e.altKey) {
    const viewKeys: Record<string, string> = {
      "1": "view:front",
      "2": "view:back",
      "3": "view:left",
      "4": "view:side",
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

  if (snap.sketch3d) { // port-sketch3d: 3D Sketch keyboard handling (Tab cycles XY/YZ/ZX plane!)
    if (e.key === "Tab" || e.key === "Enter" || e.key === "Escape" || e.key === "Delete" || e.key === "Backspace") {
      void sketch3d.onKeyDown(e);
      return;
    }
  }

  if (e.key === "Escape") {
    if (vp.cancelComponentDrag()) { e.preventDefault(); return; }
    if (pages.pause()) { e.preventDefault(); return; }
    if (isNewDocDialogOpen()) {
      hideNewDocDialog();
      return;
    }
    if (hasOpenPopup()) {
      if (document.querySelector("#qm-cancel")) {
        document.querySelector<HTMLButtonElement>("#qm-cancel")!.click();
      }
      dismissOpenPopups();
      hideQuickMatesBar();
      return;
    }
    if (confirmAtCursor) {
      confirmAtCursor = null;
      renderConfirmCornerOverlay();
    }
    if (snap.docType === "assembly" && asmPanel) {
      closeAssemblyPanel(true);
      return;
    }
    if (snap.docType === "drawing" && (drwPanel || drwTool !== "select")) {
      modelItems?.dispose();
      modelItems = null;
      controlEditor?.dispose();
      controlEditor = null;
      drwPanel = null;
      drwTool = "select";
      managerTab = "tree";
      render();
      return;
    }
    if (draft || wmDraft) {
      cancelFeaturePM();
      return;
    }
    if (evalPanel) {
      if (evalPanel === "draftAnalysis") {
        draftAnalysisResult = null;
        vp.setDraftAnalysis(null);
      }
      if (evalPanel === "curve3d") {
        curve3DDraft = null;
      }
      if (evalPanel === "section") {
        sectionCfg = { ...sectionCfg, enabled: false, editing: false };
        asmSectionDragPreviewing = false;
        ++asmSectionSeq;
        vp.setSectionView(null);
        vp.setAssemblySection(null);
      }
      evalPanel = null;
      confirmAtCursor = null;
      managerTab = snap.sketch ? "props" : "tree";
      render();
      return;
    }
    if (snap.sketch) {
      if (activeSketchAdvPM) {
        activeSketchAdvPM = null;
        renderProps();
        return;
      }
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
      } else if (vpSelection.length) {
        applyModelGroup([]);
      }
      return;
    }
    if (snap.docType === "assembly") {
      ++quickMateSeq;
      selectedAsmCompIds = [];
      quickMateRefs = [];
      vp.highlightComponents([]);
    }
    applyViewportSelection([], true);
    hideContextToolbar();
    return;
  }

  if (e.key === "Enter") {
    if (asmPanel==="mate" && !(e.target instanceof HTMLButtonElement) && !e.isComposing && !e.repeat && !mod && !e.altKey) {
      e.preventDefault(); void commitActiveMate(false); return;
    }
    if (draft) { e.preventDefault(); void commitFeature(); return; }
    if (wmDraft) { e.preventDefault(); void commitWeldmentDraft(); return; }
    if (controlEditor) {e.preventDefault();void controlEditor.accept();return;}
    if (drwPanel==="modelItems") {e.preventDefault();void modelItems?.accept();return;}
    if (evalPanel === "pmi") { e.preventDefault(); void pmiEditor?.accept(); return; }
    if (evalPanel === "datum") { e.preventDefault(); void datumEditor?.accept(); return; }
    if (evalPanel === "refPlane") { e.preventDefault(); void commitRefPlanes(); return; }
    if (evalPanel === "refAxis") { e.preventDefault(); void commitRefAxis(); return; }
    if (evalPanel === "section") {
      e.preventDefault();
      evalPanel = null;
      sectionCfg = { ...sectionCfg, editing: false };
      vp.setSectionView(sectionCfg);
      managerTab = "tree";
      confirmAtCursor = null;
      render();
      return;
    }
  }

  if (!hasOpenPopup() && (e.key.startsWith("Arrow") || key==="z")) {
    const handled = snap.docType === "drawing" ? drawingCanvas?.handleViewKey(e) : vp.handleViewKey(e);
    if (handled) { e.preventDefault(); return; }
  }
  if (e.key==="Enter" && !e.repeat && !mod && !e.altKey && !e.shiftKey &&
      snap.sketch && !evalPanel && !hasOpenPopup() && !(e.target instanceof HTMLButtonElement) &&
      sketch.repeatLastTool()) {
    e.preventDefault();
    return;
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
    if (kind === "part" || kind === "sketch" || kind === "feature" || kind === "refPlane" || kind === "refAxis" || kind === "refFrame" || kind === "refPoint") {
      e.preventDefault();
      startInlineRenameForNode(id, kind);
    }
    return;
  }

  if (mod || e.altKey) return;

  if (key === "w") {
    e.preventDefault();
    if (e.repeat || e.isComposing) return;
    hideAllPopups();
    if(nativeCanvas)void syncNative("search");else focusCommandSearch();
    return;
  }
  if (e.key === " " && !(e.target instanceof HTMLButtonElement) && snap.docType !== "drawing") {
    e.preventDefault();
    if (!e.repeat) void runCommand("view:orient");
    return;
  }
  if (key === "s") {
    e.preventDefault();
    if (e.repeat || e.isComposing) return;
    if (document.querySelector(".shortcut-bar")) { hideAllPopups(); return; }
    const lp = vp.getLastPointer();
    showShortcutBar({
      ui:currentUIOptions(),
      x: lp.clientX || window.innerWidth * 0.5,
      y: lp.clientY || window.innerHeight * 0.45,
      onCommand(cmd) {
        if (snap?.sketch3d && cmd.startsWith("3d_")) {
          sketch3d.setTool(cmd as typeof sketch3d.tool);
        } else void runCommand(cmd);
      },
    });
    return;
  }
  if (key === "d" && !e.shiftKey && !e.isComposing && !hasOpenPopup()) {
    const confirming = confirmationMode() !== "none";
    const items = confirming ? [] : selectionPath();
    if (confirming || (items.length > 1 && !snap.drawing)) {
      e.preventDefault();
      if (e.repeat) return;
      const lp = vp.getLastPointer();
      const at = lp.clientX || lp.clientY
        ? { x: lp.clientX, y: lp.clientY }
        : { x: window.innerWidth * .5, y: window.innerHeight * .4 };
      hideContextToolbar();
      if (confirming) {
        confirmAtCursor = confirmAtCursor ? null : at;
        renderConfirmCornerOverlay();
      } else {
        breadcrumbAtCursor = breadcrumbPosition(items) ? null : { ...at, key: breadcrumbKey(items) };
        renderBreadcrumbBar();
      }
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
  if (key === "a" && activeTool === "line" && (e.repeat || sketch.toggleTangentArc())) {
    e.preventDefault();
    return;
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
  if(nativeCanvas){void syncNative("new");return}
  const curType = ((snap?.docType as DocKind) || "part");
  showNewDocDialog({
    currentDocType: curType,
    currentDocTitle: snap?.title || (curType === "assembly" ? "装配体1" : curType === "drawing" ? "工程图1" : "*零件"),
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

function pickToMateRef(hit: ViewportPick | null, silent=false): { ref: MateRef; label: string } | null {
  if (!hit || hit.kind === "none" || hit.kind === "handle" || !snap?.assembly) return null;
  if (hit.kind === "plane" && !hit.componentId) {
    const pk = hit.planeKey || hit.id || "Front";
    const pl = resolvePlaneByKey(pk);
    const n = hit.normal ?? sectionPlaneNormal(isStandardPlane(pk) ? pk : "Front");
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
    const leaf = snap.assembly.leaves?.find(c => c.id === hit.componentId);
    const root = snap.assembly.components.find(c => c.id === (leaf?.ownerId ?? hit.componentId));
    if (!root || root.patternId) {
      if (!silent) showToast("阵列实例由源零部件驱动，请选择源零部件建立配合", true);
      return null;
    }
    if (leaf && (!hit.topoId || hit.kind === "vertex")) {
      if (!silent) showToast("子装配配合需要选择可追踪的面或边线", true);
      return null;
    }
    const rk = hit.refKind ?? (hit.kind === "edge" ? "edge" : hit.kind === "vertex" ? "vertex" : "face");
    const ref: MateRef = {
      componentId: root.id,
      subPath: leaf?.subPath,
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

async function handleAssemblyCanvasDown(ev: CanvasEvent, chosen?: ViewportPick) {
  if (!snap?.assembly || motionEditor) return;
  const hit = chosen ?? vp.pickAt(ev.x, ev.y);
  const pickedLeaf = hit?.componentId ? snap.assembly.leaves?.find(c => c.id === hit.componentId) : undefined;
  const ownerId = pickedLeaf?.ownerId ?? hit?.componentId;

  if (asmPanel === "mate") {
    const picked = pickToMateRef(hit);
    if (!picked || mateSaving) return;
    const refs = [...mateDraft.refs];
    const idx = mateDraft.replaceIndex;
    if(mateDraft.transmissionPanel){
      const slot=idx??Math.min(1,refs.length);
      const selected=refs[slot]?.ref;
      const remove=ev.ctrl&&selected?.componentId===picked.ref.componentId&&selected?.topoId===picked.ref.topoId;
      if (!remove && (!picked.ref.componentId || picked.ref.componentId===refs[1-slot]?.ref.componentId)){
        showToast("请选择两个不同零部件的参考",true);
        return;
      }
      updateMatePanel(transmissionReferencePatch(mateDraft,slot,remove?undefined:picked));
      return;
    }
    if (idx !== undefined && idx >= 0 && idx < refs.length) refs[idx] = picked;
    else if (refs.length >= 2 && (isMechanical(mateDraft.kind) || isLimit(mateDraft.kind))) refs[1] = picked;
    else refs.push(picked);
    mateDraft = { ...mateDraft, refs, replaceIndex: undefined, previewError: undefined, limit: undefined };
    const pickSeq = ++asmMatePreviewSeq;
    if (refs.length >= 2) {
      try {
        const inf = await Solid.inferMateKind(refs[0]!.ref, refs[1]!.ref);
        if (pickSeq !== asmMatePreviewSeq || asmPanel !== "mate") return;
        mateDraft = {
          ...mateDraft,
          kind: mateDraft.editId || isMechanical(mateDraft.kind) || isLimit(mateDraft.kind) ? mateDraft.kind : (inf.defaultKind || mateDraft.kind),
          availableKinds: inf.availableKinds.length ? inf.availableKinds : mateDraft.availableKinds,
        };
      } catch {
        // Keep current kinds
      }
      if (pickSeq !== asmMatePreviewSeq || asmPanel !== "mate") return;
      void previewActiveMate();
    }
    renderProps();
    return;
  }

  if (asmPanel === "explode") {
    if (ownerId) {
      const exists = explodeDraft.selectedCompIds.includes(ownerId);
      const next = ev.ctrl || ev.shift
        ? (exists ? explodeDraft.selectedCompIds.filter((id) => id !== ownerId) : [...explodeDraft.selectedCompIds, ownerId])
        : [ownerId];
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

  // Preselection is shared by the tree, Quick Mates and the full
  // PropertyManager. Ctrl toggles a component, including array instances
  // that can be selected but cannot own an independent mate.
  const sequence = ++quickMateSeq;
  const previous = selectedAsmCompIds;
  const additive = (ev.ctrl || ev.shift) && !asmPanel;
  const remove = !!ownerId && additive && previous.includes(ownerId);
  if (ownerId) {
    selectedAsmCompIds = !additive ? [ownerId] : remove
      ? previous.filter(id => id !== ownerId) : [...previous, ownerId];
    if (asmPanel === "move") {
      moveDraft = { ...moveDraft, compId: pickedLeaf?.movableMember ? pickedLeaf.id : ownerId };
      renderProps();
    }
  } else if (!additive) selectedAsmCompIds = [];
  selectedTreeKeys = selectedAsmCompIds.map(id => `component:${id}`);
  selectedTreePrimary = selectedTreeKeys.at(-1) ?? "";
  vp.highlightComponents(selectedAsmCompIds);
  renderTreePanel();
  renderBreadcrumbBar();

  const picked = asmPanel || ev.shift || remove ? null : pickToMateRef(hit,true);
  const previousRef = quickMateRefs.at(-1);
  quickMateRefs = picked ? [picked] : [];
  if (!ev.ctrl || !picked || !previousRef || selectedAsmCompIds.length > 2 ||
      previousRef.ref.componentId === picked.ref.componentId) return;
  const a = previousRef, b = picked;
  quickMateRefs = [a,b];
  const {docId, revision} = snap;
  const current = () => sequence === quickMateSeq && !asmPanel && snap?.docId === docId && snap.revision === revision;
  let previewVisible = false;
  const restore = (clear: boolean) => {
    if (!current() || !snap) return;
    ++quickMateSeq;
    // A pending solve never changed the assembly. Reapplying the entire
    // snapshot here would rebuild display state and disturb preselection.
    if (previewVisible) vp.setSnapshot(snap);
    if (clear) {
      quickMateRefs = [];
      selectedAsmCompIds = [];
      vp.highlightComponents([]);
      applyViewportSelection([],true);
    }
  };
  // Only one mate solve may be outstanding for this popup. Do not let
  // preview responses re-position components after Esc or a tab switch.
  let next: MateInput | undefined;
  let pending = false;
  async function preview(input: MateInput) {
    if (!current()) return;
    next = {...input,docId,revision};
    if (pending) return;
    pending = true;
    try {
      while (next && current()) {
        const candidate = next;
        next = undefined;
        try {
          const proposal = await Solid.previewMate(candidate);
          if (current() && !next) {
            applyFastAssemblyPose(proposal);
            previewVisible=true;
          }
        } catch {
          if (current() && !next && snap && previewVisible) {
            vp.setSnapshot(snap);
            previewVisible=false;
          }
        }
      }
    } finally { pending = false; }
  }
  try {
    const inf = await Solid.inferMateKind(a.ref,b.ref);
    if (!current()) return;
    showQuickMatesBar({
      x: ev.clientX, y: ev.clientY, refA:a.ref, refB:b.ref, inference:inf, units:currentUnits(),
      onPreview(input) { void preview(input); },
      async onCommit(input) {
        if (!current()) return;
        ++quickMateSeq;
        quickMateRefs = [];
        try {
          apply(await Solid.addMate({...input,docId,revision}));
        } catch (err) {
          showToast(err,true);
          if (snap?.docId === docId) apply(await Solid.stateFor(lastBodyRev));
        }
      },
      onOpenFullPM(kind,alignment,value,flip,lockRotation) {
        if (!current()) return;
        ++quickMateSeq;
        quickMateRefs = [];
        mateDraft = {
          refs:[a,b],kind,docId,revision,
          ...(isLimit(kind) ? limitDefaults(kind) : {}),
          availableKinds:inf.availableKinds,alignment,value,flip,lockRotation,
        };
        asmPanel = "mate";
        managerTab = "props";
        render();
        void previewActiveMate();
      },
      onCancel() { restore(true); },
      onDismiss() { restore(false); },
    });
  } catch (err) {
    if (current()) showToast(err,true);
  }
}

function applyFastAssemblyPose(previewSnap: Snapshot) {
  if (!previewSnap.assembly || previewSnap.docId!==snap?.docId || previewSnap.bodyRev!==snap.bodyRev) return;
  pages.inherit(previewSnap);
  vp.setSnapshot(previewSnap as SnapshotEx);
  if (!nativeCanvas && asmPanel === "move") refreshMoveLimits($("#panel-props"), [...previewSnap.assembly.mates, ...previewSnap.assembly.joints ?? []], currentUnits());
}

function isCurrentDragDocument(session: AssemblyDrag) {
  return session.docId === snap?.docId && session.revision === snap.revision;
}

async function drainAsmDragQueue(session: AssemblyDrag) {
  try {
    const serial = await session.ready;
    while (session.next && session === asmDragStarted && isCurrentDragDocument(session)) {
      const target = session.next;
      session.next = undefined;
      try {
        const frame = await Solid.dragPickedComponentFrame(serial, target);
        if (session.cancelled || session !== asmDragStarted || !isCurrentDragDocument(session)) return;
        if (vp.previewComponentDrag(frame)) continue;
        const preview = expandDragFrame(snap, frame);
        if (preview) applyFastAssemblyPose(preview);
      } catch {
        // An unsatisfiable target leaves the last successful placement intact.
      }
    }
  } catch {
    // The start handler reports a failed transaction once.
  } finally {
    session.running = undefined;
  }
}

async function flushAndEndAsmDrag(session: AssemblyDrag, commit: boolean) {
  if (session.ending) return;
  session.ending = true;
  if (!commit) {
    session.cancelled = true;
    session.next = undefined;
    if (snap && isCurrentDragDocument(session)) applyFastAssemblyPose(snap);
  }
  try {
    const serial = await session.ready;
    await session.running;
    const result = await Solid.finishComponentDrag(serial, commit && isCurrentDragDocument(session));
    if (session !== asmDragStarted || !isCurrentDragDocument(session)) return;
    if (result) apply(result);
    else if (commit && snap) applyFastAssemblyPose(snap);
  } catch (err) {
    if (session === asmDragStarted && isCurrentDragDocument(session)) {
      if (snap) applyFastAssemblyPose(snap);
      showToast(err, true);
    }
  } finally {
    if (session === asmDragStarted) asmDragStarted = null;
  }
}

function buildMateInputFromDraft(): MateInput | null {
  if (mateDraft.refs.length < 2) return null;
  if ((mateDraft.kind === "symmetric" || mateDraft.kind === "width") && mateDraft.refs.length < 3) return null;
  return {
    editId: mateDraft.editId,
    kind: mateDraft.kind,
    docId: mateDraft.docId, revision: mateDraft.revision,
    ...(isLimit(mateDraft.kind) ? { min: mateDraft.min, max: mateDraft.max } : {}),
    refA: mateDraft.refs[0]!.ref,
    refB: mateDraft.refs[1]!.ref,
    refC: mateDraft.refs[2]?.ref,
    refD: mateDraft.refs[3]?.ref,
    alignment: mateDraft.alignment,
    transmission:powerKind(mateDraft.kind)?mateDraft.transmission:undefined,
    value: mateDraft.kind === "distance" || mateDraft.kind === "angle" || isMechanical(mateDraft.kind)&&!powerKind(mateDraft.kind) || mateDraft.kind === "profile_center" || mateDraft.kind === "slot" ? mateDraft.value : 0,
    flip: mateDraft.flip && (!isLimit(mateDraft.kind) || canFlipLimit(mateDraft.kind, mateDraft.refs.map(r => r.ref))),
    lockRotation: mateDraft.kind === "concentric" || mateDraft.kind === "profile_center" ? mateDraft.lockRotation : false,
    // port-assembly-ext
    minValue: mateDraft.minValue ?? 0,
    maxValue: mateDraft.maxValue ?? 0,
    ratio: mateDraft.ratio ?? 0,
    ratioA: mateDraft.ratioA ?? 0,
    ratioB: mateDraft.ratioB ?? 0,
    reverse: mateDraft.reverse ?? false,
    slotLength: mateDraft.slotLength ?? 0,
    slotMode: mateDraft.slotMode ?? "",
    useAngleLimits: mateDraft.useAngleLimits ?? false,
  };
}

function camCurve(){
  const spec=mateDraft.transmission;
  if(!spec||!snap||mateSaving||asmPanel!=="mate"||mateDraft.kind!=="cam"||!mateDraft.transmissionPanel)return;
  if(!validMechanicalFields(true)||mateDraft.invalidInput||document.querySelector(".cam-dialog[open]"))return;
  const {docId,revision}=snap;
  const flip=mateDraft.flip;
  openCamCurve(spec,flip,currentUnits(),{
    preview:(p,rpm,signal)=>Solid.previewCamDiagram.with({signal})(p,flip,rpm),
    export:(p,rpm,signal)=>Solid.exportCamCSV.with({signal})(p,flip,rpm),
    apply(law){
      if(snap?.docId!==docId||snap.revision!==revision||asmPanel!=="mate"||mateSaving||
        mateDraft.transmission!==spec||mateDraft.flip!==flip||mateDraft.kind!=="cam")return;
      if(law===(spec.camLaw||"harmonic"))return;
      updateMatePanel({transmission:setCamLaw(spec,law)});
      renderProps();
    }
  });
}

function refreshTransmissionReport(){
  if (!mateDraft.transmissionPanel) return;
  if(nativeCanvas){scheduleNative();return}
  const report=document.querySelector<HTMLElement>("#tr-report");
  if (report) report.textContent=mateDraft.previewError?"":mateDraft.invalidInput?"请检查传动尺寸":transmissionSummary(mateDraft,currentUnits());
}

function updateMatePanel(patch:Partial<MateDraft>){
  if(mateSaving||asmPanel!=="mate")return;
  const numeric=patch.kind===undefined && !patch.refs && ("value" in patch || "min" in patch || "max" in patch || "transmission" in patch);
  if(mateDraft.invalidInput && !numeric && !validMechanicalFields(true))return;
  mateDraft={...mateDraft,...patch,drive:undefined,previewError:undefined};
  if (!numeric) {
    if (patch.kind)renderTopCommandBar();
    renderProps();
    if (mateDraft.transmissionPanel) vp.highlightComponents(mateDraft.refs.map(r=>r.ref.componentId));
  }
  if(!mateDraft.transmissionPanel){void previewActiveMate();return}
  ++asmMatePreviewSeq;
  matePreviewQueued=false;
  window.clearTimeout(matePreviewTimer);
  if(!nativeCanvas)showError($("#panel-props"),"");
  refreshTransmissionReport();
  if(!snap)return;
  if(mateDraft.invalidInput || mateDraft.refs.length<2){
    vp.setSnapshot(snap);
    return;
  }
  if (numeric)matePreviewTimer=window.setTimeout(()=>void previewActiveMate(),55);
  else void previewActiveMate();
}

async function previewActiveMate() {
  if(asmPanel!=="mate" || mateSaving || mateDraft.invalidInput)return;
  const seq = ++asmMatePreviewSeq;
  const input = buildMateInputFromDraft();
  if (!input) return;
  if (matePreviewBusy){matePreviewQueued=true;return}
  matePreviewBusy=true;
  try {
    if (isLimit(input.kind) && (!Number.isFinite(input.min) || !Number.isFinite(input.max))) {
      throw new Error("请同时输入下限和上限");
    }
    const prev = await Solid.previewMate(input);
    if (seq !== asmMatePreviewSeq || asmPanel !== "mate") return;
    const proposed = prev.assembly?.mates.find(m => m.id === (input.editId ?? "preview_mate"));
    const limit=proposed?.limit;
    if(mateDraft.transmissionPanel && !proposed?.drive)throw Error(proposed?.error||"传动参考无效");
    mateDraft = { ...mateDraft, previewError: undefined, limit,drive:proposed?.drive };
    refreshTransmissionReport();
    const host = nativeCanvas?null:document.querySelector<HTMLElement>("#panel-props");
    if (host) {
      showError(host, "");
      if (isLimit(input.kind)) renderTravel(host, limit, currentUnits());
    }
    applyFastAssemblyPose(prev);
  } catch (err) {
    if (seq !== asmMatePreviewSeq || asmPanel!=="mate") return;
    if (snap) vp.setSnapshot(snap);
    mateDraft = { ...mateDraft, drive:undefined,limit: undefined, previewError: err instanceof Error ? err.message : String(err) };
    refreshTransmissionReport();
    const pmHost = nativeCanvas?null:document.querySelector<HTMLElement>("#panel-props");
    if (pmHost) {
      showError(pmHost, mateDraft.previewError ?? "");
      if (isLimit(input.kind)) renderTravel(pmHost, undefined, currentUnits(), true);
    }
  } finally {
    matePreviewBusy=false;
    if(matePreviewQueued){matePreviewQueued=false;void previewActiveMate()}
  }
}

async function commitActiveMate(keepOpen: boolean) {
  if(mateSaving || asmPanel!=="mate" || document.querySelector(".cam-dialog[open]"))return;
  if(mateDraft.transmissionPanel && (!validMechanicalFields(true)||mateDraft.invalidInput))return;
  window.clearTimeout(matePreviewTimer);
  matePreviewQueued=false;
  ++asmMatePreviewSeq;
  const input = buildMateInputFromDraft();
  if (!input) {
    if(mateDraft.transmissionPanel) parameterError("请先选择输入与输出参考");
    else if (!keepOpen) closeAssemblyPanel(true);
    else showToast("请先在 3D 视口选择至少两个几何实体", true);
    return;
  }
  mateSaving=true;
  try {
    ++asmMatePreviewSeq;
    if (isLimit(input.kind) && (!Number.isFinite(input.min) || !Number.isFinite(input.max))) throw new Error("请同时输入下限和上限");
    const res = mateDraft.editId
      ? await Solid.updateMate(mateDraft.editId, input)
      : await Solid.addMate(input);
    if(snap?.docId!==res.docId || snap.revision>res.revision)return;
    if (keepOpen && !mateDraft.editId) {
      mateDraft = {
        ...mateDraft,
        editId: undefined,
        docId: res.docId, revision: res.revision,
        refs: [], limit: undefined,drive:undefined,replaceIndex:undefined,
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
  } finally {mateSaving=false}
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
    docId: snap.docId, revision: snap.revision,
    min: m.min, max: m.max, limit: m.limit,
    transmission:m.transmission,drive:m.drive,transmissionPanel:powerKind(m.kind),customPitch:true,
    replaceIndex: m.brokenRefs?.length ? "ABCD".indexOf(m.brokenRefs[0]!) : undefined,
    previewError: m.error,
    refs,
    kind: m.kind,
    // port-assembly-ext
    availableKinds: ["coincident", "parallel", "perpendicular", "tangent", "concentric", "lock", "distance", "angle", "limitDistance", "limitAngle", "symmetric", "width", "profile_center", "gear", "rack", "screw", "slot", "hinge", "linear_coupler"],
    alignment: m.alignment === "aligned" ? "aligned" : "antiAligned",
    value: m.value || 0,
    flip: !!m.flip,
    lockRotation: !!m.lockRotation,
    minValue: m.minValue,
    maxValue: m.maxValue,
    ratio: m.ratio,
    ratioA: m.ratioA,
    ratioB: m.ratioB,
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
  const seq = ++asmSectionSeq;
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
    if (seq !== asmSectionSeq || !sectionCfg.enabled) return;
    vp.setAssemblySection(res);
  } catch (err) {
    if (seq === asmSectionSeq) showToast(err, true);
  }
}

function disposeStudy(){
  if (!motionEditor) return;
  const editor = motionEditor;
  motionEditor = undefined;
  if (asmPanel === "motion") {asmPanel = null;managerTab="tree"}
  editor.dispose();
}

function openMotionStudy(selected?:string) {
  if(!snap?.assembly || motionEditor)return;
  if(asmPanel||evalPanel||sectionCfg.enabled||snap.assembly.explodeFactor) {
    showToast("请先完成当前操作，并关闭剖面或爆炸视图");return;
  }
  try{
    const {docId,revision,assembly}=snap;
    const current=()=>snap?.docId===docId && snap.revision===revision;
    selectedAsmCompIds=[];
    selectedTreeKeys=[];
    selectedTreePrimary="";
    hideQuickMatesBar();
    motionEditor=new MotionEditor(assembly,selected,{
      open:dock=>vp.openStudyDock(dock),
      compute:(study,signal)=>Solid.previewMotionStudy.with({signal})(study,docId,revision),
      present:(preview,frame,moving)=>vp.previewStudy(preview,frame,moving),
      restore:()=>{if(current())vp.endStudyPreview()},
      change:()=>{if(nativeCanvas)scheduleNative()},
      cancel:()=>closeAssemblyPanel(true),
      save:(study,frame)=>Solid.saveMotionStudy(study,frame,docId,revision),
      remove:()=>Solid.removeMotionStudy(docId,revision),
      export:(study,signal)=>Solid.exportMotionCSV.with({signal})(study,docId,revision),
      done:next=>{
        disposeStudy();
        if(current()) apply(next);
        else render();
      },
      notice:text=>showToast(text,false),
    });
    asmPanel="motion";
    managerTab="props";
    render();
  }catch(e){disposeStudy();showToast(e,true)}
}

function closeAssemblyPanel(revertPreview: boolean) {
  if(motionEditor?.locked)return;
  document.querySelector<HTMLDialogElement>(".cam-dialog[open]")?.close();
  disposeStudy();
  if(asmPanel==="mate" && mateSaving)return;
  stopExplodeAnimation();
  const wasMate = asmPanel === "mate";
  const wasMove = asmPanel === "move";
  ++positionRequest;
  if (wasMate) {++asmMatePreviewSeq; matePreviewQueued=false;window.clearTimeout(matePreviewTimer)}
  asmPanel = null;
  managerTab = "tree";
  interferenceSelectedPair = null;
  vp.highlightInterferencePair(null);
  vp.setExplodeTriad([], null);
  if (((revertPreview && wasMate) || wasMove) && snap) {
    vp.setSnapshot(snap);
  }
  render();
}

async function handleAssemblyCommand(id: string) {
  if (!snap?.assembly) return;
  const asm = snap.assembly;
  if (asmPanel==="mate" && mateDraft.transmissionPanel && id!=="asm:mate") throw Error("请先确定或取消当前配合");
  evalPanel = null;

  if(id==="asm:motion"){openMotionStudy();return}

  if(id==="asm:driveExample"){
    apply(await Solid.newDoc("driveTrain"));
    tab="transmission";
    render();
    vp.setStandardViewEx("front",false);
    vp.fit("all",false);
    return;
  }

  if (id === "asm:insert") {
    const openParts = (snap.tabs ?? []).filter((t) => t.kind === "part" || t.kind === "assembly" && t.id !== snap?.docId);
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

  if (id === "asm:mate" || id.startsWith("asm:transmission:")) {
    if(asmPanel==="mate"){managerTab="props";render();return}
    const kind=id.slice("asm:transmission:".length);
    if (kind && !Object.hasOwn(transmissionLabels,kind))return;
    const refs=quickMateRefs.slice(-2);
    quickMateRefs=[];
    hideQuickMatesBar();
    mateDraft = {
      docId: snap.docId, revision: snap.revision,
      refs,
      kind: "coincident",
      availableKinds: ["coincident", "parallel", "perpendicular", "tangent", "concentric", "lock", "distance", "angle"],
      alignment: "antiAligned",
      value: 10,
      flip: false,
      lockRotation: false,
      ...(kind?{...transmissionPatch(kind,refs),transmissionPanel:true}:{}),
    };
    asmPanel = "mate";
    managerTab = "props";
    render();
    if(refs.length===2)void previewActiveMate();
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

  // port-assembly-ext
  if (id === "asm:linearPattern" || id === "asm:circularPattern" || id === "asm:drivenPattern") {
    const topComps = asm.components.filter((c) => !c.patternId);
    const defaultSrc = selectedAsmCompIds.length
      ? [...selectedAsmCompIds]
      : topComps[0] ? [topComps[0].id] : [];
    const hostId = topComps.find((c) => !(c.rigid || c.flexible) && !defaultSrc.includes(c.id))?.id ?? topComps.find((c) => !(c.rigid || c.flexible))?.id ?? "";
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
    const topComps = asm.components.filter((c) => !c.patternId && !(c.rigid || c.flexible));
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
    const topComps = asm.components.filter((c) => !c.patternId && !(c.rigid || c.flexible));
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
    const topComps = asm.components.filter((c) => !c.patternId);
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
  if (asmPanel === "motion" && motionEditor) {
    managerTab="props";
    renderManagerTabsOnly();
    if(!nativeCanvas)motionEditor.mount(panel);
    return true;
  }
  if (asmPanel === "insert") {
    managerTab = "props";
    renderManagerTabsOnly();
    const openParts = (snap?.tabs ?? []).filter((t) => t.kind === "part" || t.kind === "assembly" && t.id !== snap?.docId);
    bindProperties(renderInsertComponentPM,panel, openParts, insertDraft, units, asm.components.length === 0, {
      update(patch) {
        if (patch.sourceDocId && patch.sourceDocId !== insertDraft.sourceDocId) patch.configurationId = "";
        insertDraft = { ...insertDraft, ...patch };
        renderProps();
      },
      async insert() {
        try {
          const input = {
            sourceDocId: insertDraft.mode === "openDoc" ? insertDraft.sourceDocId : "",
            configurationId: insertDraft.mode === "openDoc" ? insertDraft.configurationId : "",
            presetKind: insertDraft.mode === "preset" ? insertDraft.presetKind : "",
            pos: insertDraft.pos,
            hasPos: insertDraft.useCustomPos,
            fixed: insertDraft.fixed,
          };
          const res = await Solid.insertComponent(input);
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
      // port-assembly-ext
      openToolbox() {
        void runCommand("asm:toolbox");
      },
      close() {
        closeAssemblyPanel(false);
      },
    });
    return true;
  }

  if (asmPanel === "mate") {
    managerTab = "props";
    renderManagerTabsOnly();
    const handlers:Parameters<typeof renderMatePM>[3]={
      update:updateMatePanel,
      removeRef(index) {
        ++asmMatePreviewSeq;
        if (snap) vp.setSnapshot(snap);
        if (mateDraft.editId) {
          mateDraft = { ...mateDraft, replaceIndex: mateDraft.replaceIndex === index ? undefined : index };
        } else {
          mateDraft = { ...mateDraft, limit: undefined, refs: mateDraft.refs.filter((_, i) => i !== index) };
        }
        renderProps();
      },
      clearRefs() {
        ++asmMatePreviewSeq;
        mateDraft = { ...mateDraft, refs: [], limit: undefined, replaceIndex: undefined, previewError: undefined };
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
    };
    if(mateDraft.transmissionPanel)bindProperties(renderTransmissionPM,panel,asm,mateDraft,units,{...handlers,camCurve});
    else bindProperties(renderMatePM,panel,mateDraft,units,handlers);
    return true;
  }

  if (asmPanel === "move") {
    managerTab = "props";
    renderManagerTabsOnly();
    const documentId = snap!.docId, revision = snap!.revision;
    ++positionRequest;
    const members = (asm.leaves ?? []).filter(c => c.movableMember).map(c => ({ ...c, name: `${c.id} · ${c.name}` }));
    bindProperties(renderMoveRotateComponentPM,panel, [...asm.components, ...members], asm.mates, moveDraft, units, {
      joints: asm.joints,
      async position(id, target, preview) {
        if (asmDragStarted || asmPanel !== "move") return;
        const ticket = ++positionRequest;
        try {
          if (preview) {
            if (pendingPosition) return;
            const trial = await Solid.previewMateDrive(id, "position", target, documentId, revision);
            if (ticket === positionRequest && asmPanel === "move" && snap?.docId === documentId && snap.revision === revision) {
              applyFastAssemblyPose(trial);
            }
            return;
          }
          // A second key press can arrive after a commit but before its
          // snapshot. Chain actual writes, dropping only stale previews.
          const previous = pendingPosition;
          const commit = async () => {
            const rev = previous ? (await previous).revision : revision;
            if (asmPanel !== "move" || snap?.docId !== documentId || snap.revision !== rev || asmDragStarted) {
              throw new Error("装配体已更改，请重新定位");
            }
            const next = await Solid.driveMate(id, "position", target, documentId, rev);
            if (snap?.docId === documentId && snap.revision === rev) {
              const focused = document.activeElement;
              const field = focused instanceof HTMLInputElement && focused.closest<HTMLElement>("[data-joint]")?.dataset.joint === id
                ? focused : undefined;
              apply(next);
              if (field) {
                const replacement = panel.querySelector<HTMLInputElement>('[data-joint="' + CSS.escape(id) + '"] input[type="' + field.type + '"]');
                if (replacement && field.type === "number" && field.dataset.edited === "yes") replacement.value = field.value;
                replacement?.focus({ preventScroll: true });
              }
            }
            return next;
          };
          const writing = commit();
          pendingPosition = writing;
          try { await writing; } finally { if (pendingPosition === writing) pendingPosition = null; }
        } catch (err) {
          if (preview && ticket !== positionRequest || asmPanel !== "move" || snap?.docId !== documentId) return;
          vp.setSnapshot(snap);
          refreshMoveLimits(panel, [...snap.assembly?.mates ?? [], ...snap.assembly?.joints ?? []], units);
          throw err;
        }
      },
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
    bindProperties(renderExplodedViewPM,panel, asm, explodeDraft, units, {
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
    bindProperties(renderComponentPatternPM,panel, asm.components, patternDraft, units, {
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
    bindProperties(renderInterferencePM,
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
        travel() {
          if (!snap?.assembly || interferenceRunning) return;
          if (explodeAnimTimer !== null || asm.explodeFactor > 0 && asm.activeExplodeId) return showToast("请先折叠爆炸视图", true);
          if (sectionCfg.enabled) return showToast("请先退出剖面视图", true);
          const { docId, revision } = snap;
          const parts = [...asm.components, ...asm.leaves ?? []].filter(c => !c.suppressed && !c.rigid && !c.flexible);
          if (parts.length < 2) return showToast("行程检查需要两个活动零件", true);
          showTravelStudy(parts, selectedAsmCompIds, units, {
            scan: (opts, signal) => Solid.scanLinearTravel.with({signal})(opts, docId, revision),
            present(id, pos) {
              if (snap?.docId !== docId || snap.revision !== revision || !snap.assembly) throw new Error("装配已更改，请重新检查");
              vp.previewTranslation(id, pos);
            },
            restore() { if (snap?.docId === docId) vp.endTranslation(); },
          });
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
    bindProperties(renderAssemblyMassPM,panel, asmMassResult, units, () => closeAssemblyPanel(false));
    return true;
  }

  // port-assembly-ext
  if (asmPanel === "mirror") {
    managerTab = "props";
    renderManagerTabsOnly();
    bindProperties(renderMirrorComponentPM,panel, asm.components, mirrorDraft, {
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
    bindProperties(renderReplaceComponentPM,panel, asm.components, openParts, replaceDraft, {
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
    bindProperties(renderCopyWithMatesPM,panel, asm, copyWithMatesDraft, units, {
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
    bindProperties(renderAssemblyFeaturePM,panel, asm.components, asmFeatureDraft, units, {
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
    bindProperties(renderClearancePM,panel, clearanceResult, { minClearance: clearanceMin, ignoreTouching: clearanceIgnoreTouching, running: clearanceRunning }, units, {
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
    bindProperties(renderHoleAlignmentPM,panel, holeAlignResult, { maxDeviation: holeAlignMaxDev, running: holeAlignRunning }, units, {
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
    bindProperties(renderToolboxBrowser,panel, toolboxCatalogCache, toolboxDraft, {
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

function openDrawingControl(mode: ControlMode, id?: string, reattach = false) {
  if (!snap?.drawing) return;
  const old = snap.drawing.controls.find(c => c.item.id === id)?.item;
  if (id && !old) return;
  controlEditor?.dispose();
  if (old) mode = old.finish ? "surfaceFinish" : old.label ? "datumTag" : "geometric";
  drwPanel = mode;
  drwTool = "control";
  drwSelected = null;
  managerTab = "props";
  controlEditor = new ControlEditor(snap, mode, old, reattach, (v,mark) => drawingCanvas?.previewControl(v, mark), next => {
    drwPanel = null;
    drwTool = "select";
    managerTab = "tree";
    if (next) apply(next);
    else render();
  });
  render();
}

const drawingControlActions = {
  editControl(id: string, reattach = false) { openDrawingControl("geometric", id, reattach); },
  deleteControl(id: string) {
    if (!snap?.drawing) return;
    void Solid.applyDrawingControl({action:"delete",id},snap.docId,snap.revision).then(s => {
      if (drwSelected?.id === id) drwSelected = null;
      apply(s);
    }).catch(err => showToast(err, true));
  },
};

const drawingDimensionActions = {
  editTolerance(id: string) {
    const d = snap?.drawing?.dimensions.find(dim => dim.id === id);
    if (!d || !snap) return;
    const { docId, revision } = snap;
    if(d.link?.modelId) {showToast("请在源零件的 MBD 尺寸中编辑 "+d.link.modelId+" 的公差",false);return;}
    showToleranceEditor(d, rule => Solid.previewDrawingTolerance(id, rule, docId, revision),
      async rule => { apply(await Solid.setDrawingTolerance(id, rule, docId, revision)); });
  },
  reattachDimension(id: string) {
    void handleDrawingCommand("drw:dimension", id);
  },
  deleteDimension(id: string) {
    void Solid.deleteDrawingDimension(id).then(apply).catch(err => showToast(err, true));
  },
};

function openDrawingMenu(kind: SelectableKind, id: string, x: number, y: number) {
  if (!snap?.drawing || drwTool !== "select") return;
  const { docId, revision, drawing } = snap;
  const items: ContextMenuItem[] = [];
  if (kind === "view") {
    if (!drawing.views.some(v => v.view.id === id)) return;
    items.push(
      { id: "editView", label: "编辑视图属性…", icon: "drawingView" },
      { id: "drw:projected", label: "投影视图", icon: "projectedView" },
      { id: "drw:section", label: "剖面视图", icon: "section" },
      { id: "drw:detail", label: "局部视图", icon: "zoomArea" },
    );
  } else if (kind === "sheet") {
    if (id !== drawing.activeSheetId) return;
    items.push(
      { id: "drw:sheetProps", label: "图纸属性", icon: "sheetFormat" },
      { id: "drw:addSheet", label: "添加图纸", icon: "new" },
      { id: "drw:note", label: "注释", icon: "note" },
    );
  } else if (kind === "bom") {
    items.push({ id: "drw:bom", label: "材料明细表", icon: "bomTable" });
  }
  if (items.length) items.push({ separator: true });
  items.push({ id: "drw:fit", label: "适合窗口", icon: "viewFit", shortcut: "F" });
  if (kind !== "sheet") {
    items.push({ id: "edit:delete", label: kind === "view" ? "删除视图" : "删除所选", icon: "trash", danger: true, shortcut: "Del" });
  }
  drwSelected = { kind, id };
  drawingCanvas?.setSelected(kind, id);
  renderTreePanel();
  renderBreadcrumbBar();
  showContextMenu(items, x, y, action => {
    // The active sheet may have changed via the native shell while the popup was open.
    if (snap?.docId !== docId || snap.revision !== revision || snap.drawing?.activeSheetId !== drawing.activeSheetId ||
        drwTool !== "select" || drwSelected?.kind !== kind || drwSelected.id !== id) return;
    if (action === "editView") openEditDrawingViewPM(id);
    else void runCommand(action);
  });
}

function ensureDrawingCanvas(): DrawingCanvas {
  if (drawingCanvas) return drawingCanvas;
  const commitMove = (move: Promise<Snapshot>, viewId?: string) => {
    const sheet = snap?.drawing;
    void move.then(apply).catch((err) => {
      drawingCanvas?.restoreMove(sheet, viewId);
      showToast(err, true);
    });
  };
  drawingCanvas = new DrawingCanvas($("#drawing-stage"), {
    onControlPick(viewId, pos) { void controlEditor?.pick(viewId,pos); },
    onControlHover(pos) { controlEditor?.hover(pos); },
    onEditControl: drawingControlActions.editControl,
    onControlMenu(id,x,y) { controlMenu(id,x,y,drawingControlActions); },
    onPreviewControlMove(id, pos) {
      return Solid.previewDrawingControl({action:"move",id,pos},snap!.docId,snap!.revision);
    },
    onMoveControl(id, pos) {
      if (!snap?.drawing) return;
      void Solid.applyDrawingControl({action:"move",id,pos},snap.docId,snap.revision).then(apply).catch(err => showToast(err,true));
    },
    onEditTolerance: drawingDimensionActions.editTolerance,
    onPreviewDimension(id, pos) {
      return Solid.previewDimensionPosition(id, pos, snap!.docId, snap!.revision);
    },
    onMoveDimension(id, pos) {
      if (!snap) return;
      void Solid.moveDrawingDimension(id, pos, snap.docId, snap.revision).then(apply).catch(err => showToast(err, true));
    },
    onDimensionMenu(id,x,y) { dimensionMenu(id,x,y,drawingDimensionActions); },
    onDrawingMenu: openDrawingMenu,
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
      commitMove(Solid.moveDrawingView(viewId, pos), viewId);
    },
    onMoveBOM(bomId, pos) {
      commitMove(Solid.moveBOMTable(bomId, pos));
    },
    onMoveBalloon(balloonId, anchor, elbow, textPos) {
      commitMove(Solid.moveBalloon(balloonId, anchor, elbow, textPos));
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
    // port-drawing-ext: interactive callbacks for welds, hole callouts, centerlines, hole/revision tables & W2-E tools
    onMoveAnnotation(kind, id, pos) {
      commitMove(Solid.moveDrawingAnnotation(kind, id, pos));
    },
    onCreateWeld(viewId, anchor, pos) {
      const elbow = { x: pos.x >= anchor.x ? pos.x - 18 : pos.x + 18, y: pos.y };
      void Solid.addDrawingWeld({
        id: "",
        viewId,
        weldType: drwWeldDraft.weldType,
        side: drwWeldDraft.side,
        size: drwWeldDraft.size,
        length: drwWeldDraft.length,
        pitch: drwWeldDraft.pitch,
        allAround: drwWeldDraft.allAround,
        fieldWeld: drwWeldDraft.fieldWeld,
        tailNote: drwWeldDraft.tailNote,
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
        elbow: { x: 0, y: 0 },
        textPos,
        diameter: 0,
      }).then(apply).catch((err) => showToast(err, true));
    },
    onCreateCenterline(viewId, p1, p2) {
      void Solid.addDrawingCenterline({ id: "", viewId, p1, p2 }).then(apply).catch((err) => showToast(err, true));
    },
    onCreateHoleTable(viewId, origin, pos) {
      void Solid.addDrawingHoleTable(viewId, origin, pos, "A").then((s) => {
        drwTool = "select";
        drwPanel = null;
        managerTab = "tree";
        apply(s);
      }).catch((err) => showToast(err, true));
    },
    onCreateRevisionTable(pos) {
      void Solid.addDrawingRevisionTable(pos).then((s) => {
        drwTool = "select";
        drwPanel = null;
        managerTab = "tree";
        apply(s);
      }).catch((err) => showToast(err, true));
    },
    onCreateAuxiliaryView(parentViewId, start, end) {
      void Solid.addAuxiliaryView(parentViewId, { label: "", start, end }, { x: 0, y: 0 }, 0).then((s) => {
        drwTool = "select";
        drwPanel = null;
        managerTab = "tree";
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
    const { width: bw, height: bh } = drw.bomLayouts[bom.id]!;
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
      const { width: bw, height: bh } = drw.bomLayouts[bom.id]!;
      const ox = Math.min(bmax.x, bom.pos.x + bw + 6) - Math.max(bmin.x, bom.pos.x - 6);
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
          showLabel: getAppSettings().viewLabels,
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

  if (id === "drw:datumTag" || id === "drw:geometric" || id === "drw:surfaceFinish") {
    openDrawingControl(id === "drw:surfaceFinish" ? "surfaceFinish" : id === "drw:datumTag" ? "datumTag" : "geometric");
    return;
  }
  if(id==="drw:modelItems"){
    modelItems?.dispose();
    drwPanel="modelItems";
    drwTool="select";
    managerTab="props";
    modelItems=new ModelItemsEditor(snap,rows=>drawingCanvas?.previewModelItems(rows),next=>{
      drwPanel=null;
      managerTab="tree";
      if(next)apply(next);else render();
    });
    render();
    return;
  }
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

  // port-drawing-ext: Advanced Drawing Views, Detailing & Missing Annotations/Tables commands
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
    "drw:weld": { tool: "weld", canvas: "weld" },
    "drw:holeCallout": { tool: "holeCallout", canvas: "holeCallout" },
    "drw:centerline": { tool: "centerline", canvas: "centerline" },
    "drw:holeTable": { tool: "holeTable", canvas: "holeTable" },
    "drw:revisionTable": { tool: "revisionTable", canvas: "revisionTable" },
  };
  if (id === "drw:cutListTable") { // port-weldments: Drawing Cut List Table
    try {
      const vid = drwSelected?.kind === "view" ? drwSelected.id : (snap?.drawing?.views[0]?.view.id ?? "");
      apply(await Solid.addDrawingCutListTable(vid, { x: 0, y: 0 }));
    } catch (err) {
      showToast(err, true);
    }
    return;
  }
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
  if (controlEditor && (drwPanel === "geometric" || drwPanel === "datumTag" || drwPanel === "surfaceFinish")) {
    managerTab = "props";
    renderManagerTabsOnly();
    if(!nativeCanvas)controlEditor.mount(panel);
    return true;
  }
  if(drwPanel==="modelItems" && modelItems){
    managerTab="props";
    renderManagerTabsOnly();
    if(!nativeCanvas)modelItems.mount(panel);
    return true;
  }
  if (drwPanel === "sheetFormat") {
    managerTab = "props";
    renderManagerTabsOnly();
    const docId = snap!.docId, revision = snap!.revision;
    if(nativeCanvas)nativeSheet={sheetId:drw.activeSheetId,name:drw.name,paperSize:drw.paperSize,orientation:drw.orientation,scale:drw.scale,standard:drw.standard,projectionMethod:drw.projectionMethod,titleBlock:drw.titleBlock,
      backgroundMode:drw.background?.vectorScope ? drw.background.mode : undefined};
    bindProperties(renderSheetFormatPM,panel, drw, {
      async apply(input: DrawingSheetInput) {
        try {
          const res = await Solid.updateDrawingSheet({ ...input, docId, revision });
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
    bindProperties(renderDrawingViewPM,panel, openModels, drwViewDraft, {
      update(patch) {
        drwViewDraft = { ...drwViewDraft, ...patch };
        if (patch.sourceDocId && openModels.find(m => m.id === patch.sourceDocId)?.kind !== "assembly") {
          drwViewDraft.exploded = false;
        }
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
    const { docId, revision } = snap!;
    bindProperties(renderBOMPM,panel, drw, drwSelected?.kind === "view" ? drwSelected.id : "", {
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
      async updateCell(bomId, item, description) {
        try {
          apply(await Solid.updateBOMItem(bomId, item, description, docId, revision));
        } catch (err) {
          // Repaint the actual row if numbering changed while the editor was open.
          if (snap?.docId === docId) apply(await Solid.state());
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
    bindProperties(renderDrawingToolPM,panel, drw, drwToolOpts, {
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

  // port-drawing-ext: Advanced Drawing Views, Detailing & Annotations PropertyManager
  if (drwPanel === "viewsExt") {
    managerTab = "props";
    renderManagerTabsOnly();
    const selVid = drwSelected?.kind === "view" ? drwSelected.id : (drw.views[0]?.view.id ?? "");
    bindProperties(renderDrawingViewsExtPM,panel, drw, drwViewsExtTool, selVid, drwWeldDraft, {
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
          apply(await Solid.importDrawingModelItems(viewId));
          drwPanel = null;
        } catch (err) {
          showToast(err, true);
        }
      },
      updateWeldDraft(patch) {
        drwWeldDraft = { ...drwWeldDraft, ...patch };
      },
      async deleteWeld(id) {
        try {
          apply(await Solid.deleteDrawingWeld(id));
        } catch (err) {
          showToast(err, true);
        }
      },
      async deleteHoleCallout(id) {
        try {
          apply(await Solid.deleteDrawingHoleCallout(id));
        } catch (err) {
          showToast(err, true);
        }
      },
      async autoCenterlines(viewId) {
        try {
          apply(await Solid.autoDrawingCenterlines(viewId));
        } catch (err) {
          showToast(err, true);
        }
      },
      async deleteCenterline(id) {
        try {
          apply(await Solid.deleteDrawingCenterline(id));
        } catch (err) {
          showToast(err, true);
        }
      },
      async addHoleTable(viewId, tagPrefix) {
        try {
          apply(await Solid.addDrawingHoleTable(viewId, { x: 0, y: 0 }, { x: 0, y: 0 }, tagPrefix));
        } catch (err) {
          showToast(err, true);
        }
      },
      async deleteHoleTable(id) {
        try {
          apply(await Solid.deleteDrawingHoleTable(id));
        } catch (err) {
          showToast(err, true);
        }
      },
      async addRevisionTable() {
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
      async deleteRevisionTable(id) {
        try {
          apply(await Solid.deleteDrawingRevisionTable(id));
        } catch (err) {
          showToast(err, true);
        }
      },
    });
    return true;
  }

  return false;
}

function weldmentMemberIDs(indexes: number[]|undefined, fallback: string[]):string[] {
  if (!indexes?.length) return fallback;
  return (snap?.weldment?.members ?? []).filter(m=>indexes.includes(m.bodyIndex)).map(m=>m.id);
}

// Match the upper rim of each chosen free edge. Keeping the highlighted
// items in the same order as the form also makes Ctrl-click removal work
// after using the drop-down or a checkbox instead of another canvas pick.
function showSheetSelection(current:FeatureDraft) {
  const sheet=current.sheet, form=current.sheetForm;
  const body=snap?.bodies[0];
  if(!sheet||!form?.edge||!body) return;
  const items:SelectionItem[]=[];
  for(const target of [...current.sheetPeers??[],form]) {
    const panel=target.segment??sheet.fixedPanel??1;
    const key=(sheet.panelKeys?.[panel-1]??panel)-1;
    const edge=body.edgeGroups?.find(e=>{
      if(!e.topoId || pickedSheetEdge(e.topoId)!==target.edge)return false;
      const match=e.topoId.match(/:top:(\d+)(?:[|#]|$)/);
      return match && (!target.segment||Number(match[1])===key);
    });
    if(!edge?.topoId) continue;
    items.push({kind:"edge",bodyId:body.id,id:edge.topoId,topoId:edge.topoId,label:"实体边线",
      edgeRef:{a:edge.a,b:edge.b,topoId:edge.topoId}});
  }
  selectedFace=null;
  selectedEdges=items.map(i=>i.edgeRef!);
  vpSelection=items;
  vp.setSelection(items);
  renderBreadcrumbBar();
}

function rememberSupportSelection(s:Snapshot) {
  beforeSupportPick={docId:s.docId,revision:s.revision,items:vpSelection.slice()};
}

// Keep viewport highlights and selection boxes in the same order, even
// when the user selects an occluded face from a menu.
function showSupportSelection(refs: FaceRef[]) {
  const items: SelectionItem[] = [];
  for (const ref of refs) {
    if (!ref.topoId) continue;
    for (const b of snap?.bodies ?? []) {
      const fg = b.faceGroups?.find(g => g.topoId === ref.topoId);
      if (!fg) continue;
      items.push({kind:"face",id:ref.topoId,topoId:ref.topoId,bodyId:b.id,faceId:fg.faceId,
        point:fg.center,normal:fg.normal,faceRef:ref,label:"实体面"});
      break;
    }
  }
  vpSelection=items;
  selectedFace=null;
  selectedEdges=[];
  vp.setSelection(items);
}

function highlightWeldment(d:WeldmentDraft) {
  showSupportSelection(d.kind === "gusset" || d.kind === "weldBead" ? d.gussetFaces :
    d.kind === "endCap" ? d.capFaces : d.kind === "weldmentTrim" && d.toolKind === "face" ? d.toolFaces : []);
}

function showWeldmentPM() {
  if (!wmDraft) return;
  weldProfile=undefined;
  draft = null;
  editFeatureId = "";
  evalPanel = null;
  managerTab = "props";
  nativePreview = "";
  vp.clearGhostPreview();
  syncSelectionFilterToDraft(null);
  highlightWeldment(wmDraft);
  render();
  schedulePreview();
}

async function openWeldmentPM(kind: WeldmentCommandKind) {
  if (!snap || rebuilding || draft || wmDraft) return;
  const doc=snap;
  if (kind === "structuralMember" && !weldmentCatalogCache.length) {
    try { weldmentCatalogCache = await Solid.getWeldmentProfiles(); } catch { /* fallback */ }
  }
  if (snap!==doc || draft || wmDraft || rebuilding) return;
  rememberSupportSelection(snap);
  const faces = vpSelection.filter(i => i.kind === "face" && i.faceRef)
    .map(i => ({...i.faceRef!, topoId:i.topoId}));
  wmDraft = defaultWeldmentDraft(kind, snap, faces);
  if (kind === "structuralMember") {
    const sk = [...snap.sketches,...(snap.sketches3d??[])].find(s =>
      selectedTreePrimary === "sketch:"+s.id || selectedTreePrimary === "sketch3d:"+s.id);
    if (sk) wmDraft.sketchId=sk.id;
  }
  showWeldmentPM();
}

function updateWeldmentDraft(patch: Partial<WeldmentDraft>, keepForm = false) {
  if (!wmDraft || rebuilding) return;
  if(wmDraft.kind==="weldBead" && patch.weldMode && patch.weldMode!==wmDraft.weldMode){
    // Preserve geometry on a simple leg ↔ throat conversion. Derive sizes
    // from this exact preview, never from an older pair of support faces.
    const section=weldProfile?.draft===wmDraft ? weldProfile.section : undefined;
    if(patch.weldMode==="throat" && section)patch.weldThroat=section.throat;
    if(wmDraft.weldMode==="throat" && section)patch.weldLeg=section.leg1;
    if(patch.weldMode==="unequal")patch.weldLeg2=section?.leg2??wmDraft.weldLeg;
  }
  weldProfile=undefined;
  wmDraft = {...wmDraft,...patch};
  if (patch.gussetFaces || patch.capFaces || patch.toolFaces || patch.toolKind) {
    highlightWeldment(wmDraft);
    syncSelectionFilterToDraft(null);
  }
  if (!keepForm) {
    const panel=nativeCanvas ? null : document.querySelector<HTMLElement>("#panel-props");
    const scroll=panel?.scrollTop ?? 0;
    renderProps();
    if(panel) panel.scrollTop=scroll;
  }
  parameterError("");
  schedulePreview();
}

function parameterError(message:string) {
  if (nativeCanvas) { nativePreview=message; scheduleNative(); }
  else showError($("#panel-props"),message);
}

function validMechanicalFields(report=false):boolean {
  const first = !nativeCanvas && document.querySelector<HTMLInputElement>('#panel-props input[type="number"]:invalid');
  if (first && report) first.reportValidity();
  return !first;
}

function weldmentReady(d: WeldmentDraft, report=false) {
  if (!validMechanicalFields(report)) return false;
  let message="";
  if ((d.kind==="gusset"||d.kind==="weldBead") && d.gussetFaces.length!==2) message="请依次选择两个相邻平面";
  else if(d.kind==="weldBead" && d.weldMode==="unequal" && !(d.weldLeg2>=.01))message="请填写第二焊脚尺寸";
  else if(d.kind==="weldBead" && d.weldMode==="throat" && !(d.weldThroat>=.01))message="请填写喉厚尺寸";
  else if (d.kind==="weldmentTrim") {
    if (!d.targetBodyIds.length) message="请选择要剪裁的构件";
    else if (d.toolKind==="body" && !d.toolBodyIds.length || d.toolKind==="face" && !d.toolFaces.length) message="请选择剪裁边界";
  }
  if (message && report) parameterError(message);
  return !message && d.kind!=="cutList";
}

async function previewWeldment(d:WeldmentDraft,seq:number) {
  try {
    const prev=await Solid.previewFeature(weldmentInput(d));
    if (seq!==previewReqSeq || wmDraft!==d) return;
    if (prev.error || !prev.bodies.length) vp.clearGhostPreview();
    else vp.setGhostPreview({op:"detail",detailId:d.editId||"preview",bodies:prev.bodies});
    parameterError(prev.error??"");
    if(d.kind==="weldBead"){
      const bead=prev.weldBead;
      let info="";
      if(bead && !prev.error) {
        const s=bead.section;
        weldProfile={draft:d,section:s};
        const unit=nativeCanvas?"mm":unitLabel(currentUnits());
        const scale=nativeCanvas?1:fromUserUnit(1,currentUnits());
        const val=(n:number,power=1)=>String(Number((n/scale**power).toPrecision(6)));
        info=`焊脚 ${val(s.leg1)} × ${val(s.leg2)} ${unit} · 夹角 ${Number(s.angleDeg.toFixed(2))}°\n`+
          `喉厚 ${val(s.throat)} ${unit} · 截面 ${val(s.areaMm2,2)} ${unit}²\n`+
          `${bead.segments} 段 · 焊长 ${val(bead.lengthMm)} ${unit} · 体积 ${val(bead.volumeMm3,3)} ${unit}³`;
      }
      const el=document.querySelector<HTMLElement>("#wm-section");
      if(el)el.textContent=info;
      if(nativeCanvas&&info){nativePreview=info;scheduleNative()}
    }
  } catch (err) {
    if (seq!==previewReqSeq || wmDraft!==d) return;
    vp.clearGhostPreview();
    parameterError(err instanceof Error ? err.message : String(err));
  }
}

async function commitWeldmentDraft() {
  if (!wmDraft || !snap || rebuilding) return;
  const d = wmDraft;
  if (d.kind==="cutList") { cancelFeaturePM(); return; }
  if (!weldmentReady(d,true)) return;
  const task={docId:snap.docId,revision:snap.revision};
  rebuilding=task;
  ++previewReqSeq;
  newestPreviewPending=false;
  if (previewTimer!==null) {clearTimeout(previewTimer);previewTimer=null;}
  try {
    const input=weldmentInput(d);
    const next = d.editId ? await Solid.updateFeature(d.editId,input) : await Solid.addFeature(input);
    if (rebuilding!==task || snap?.docId!==task.docId || next.revision<snap.revision) return;
    beforeSupportPick=null;
    wmDraft=null;
    weldProfile=undefined;
    managerTab="tree";
    confirmAtCursor=null;
    selectedTreeKeys=[];
    selectedTreePrimary="";
    showSupportSelection([]);
    vp.clearGhostPreview();
    syncSelectionFilterToDraft(null);
    apply(next);
    if (!d.editId && d.kind==="structuralMember") vp.fit();
  } catch (err) {
    if (rebuilding!==task || d!==wmDraft) return;
    parameterError(err instanceof Error ? err.message : String(err));
  } finally {
    if (rebuilding===task) rebuilding=null;
  }
}

// The browser development entry and the native shell share CAD operations.
// In the desktop entry we only bind the operations, without mounting a form.
let nativeSheet:DrawingSheetInput={};
let rebuilding: {docId:string;revision:number}|null=null;
let nativePreview="";
let nativeHandlers: Record<string,any> = {};
function bindProperties<A extends unknown[]>(renderWeb:(...args:A)=>unknown,...args:A){
  if(!nativeCanvas){renderWeb(...args);return}
  const last=args.slice().reverse().find(a=>a&&typeof a==="object"&&Object.values(a).some(v=>typeof v==="function"))??args.at(-1);
  if(last && typeof last==="object")nativeHandlers=last;
  else if(typeof last==="function")nativeHandlers={close:last};
}
const nativeActions:Record<string,string>={
  ok:"确定",finish:"完成",commit:"确定",commitAndClose:"确定",insert:"插入",browseFile:"浏览",run:"运行",
  calculate:"计算",travel:"直线行程检查…",applyMove:"移动",applyRotate:"旋转",createView:"创建",addStep:"添加步骤",
  repairGaps:"修复草图轮廓…",cancel:"取消",close:"关闭"
};
function panelState(){
  const mirror=sketch.mirrorState;
  if(snap?.sketch && mirror) {
    const actions = mirror.busy ? [] : [
      ...(mirror.canConfirm ? [{id:"mirrorConfirm",label:"确定"}] : []),
      {id:"mirrorCancel",label:"取消"},
      {id:"mirrorSources",label:`待镜像实体 (${mirror.count})`},
      {id:"mirrorAxis",label:mirror.axisId ? "镜像轴 (已选)" : "镜像轴"},
    ];
    const preview = mirror.busy ? "正在镜像…" : mirror.pick === "axis"
      ? "在视口中选择一条直线或中心线作为镜像轴。"
      : "在视口中单击图元以添加或移除，支持选择多个图元。";
    return {panel:"镜像实体",fields:{},actions,preview};
  }
  if(motionEditor) {
    const props=motionEditor.nativeProps();
    return {...props,fields:props.fields as Record<string,unknown>};
  }
  const editor=controlEditor||modelItems||pmiEditor||datumEditor;
  if(editor)return {panel:({pmi:"三维尺寸",datum:"参考几何",modelItems:"模型项目",geometric:"形位公差",surfaceFinish:"表面粗糙度",datumTag:"基准特征符号"} as Record<string,string>)[evalPanel||drwPanel||""],fields:editor.nativeFields() as Record<string,unknown>,actions:[{id:"acceptEditor",label:"确定"},{id:"dismiss",label:"取消"}],preview:""};
  const kind = asmPanel||drwPanel||evalPanel||draft?.kind||(wmDraft?"焊件":snap?.sketch||snap?.sketch3d?"草图":"");
  const models:Record<string,object|null>={
    insert:insertDraft,mate:mateDraft,move:moveDraft,explode:explodeDraft,pattern:patternDraft,
    mirror:mirrorDraft,replace:replaceDraft,copyWithMates:copyWithMatesDraft,asmFeature:asmFeatureDraft,toolbox:toolboxDraft,
    section:{plane:sectionCfg.plane,offset:sectionCfg.offset,flip:sectionCfg.flipped},
    draftAnalysis:{direction:draftPullDir,angle:draftReqAngle}, material:{materialId:selectedMaterialId,materialBody:materialTargetBodyId},curve3d:curve3DDraft,草图:{...sketchOpts,slotWidth:sketch.slotWidth},
  };
  if (snap && evalPanel === "refPlane") {
    const units = currentUnits();
    const actions = [];
    if (readyPlane && !savingPlane) actions.push({ id: "ok", label: "确定" });
    if (!savingPlane) actions.push({ id: "cancel", label: "取消" });
    return { panel: refPlaneDraft.id ? "编辑基准面" : "基准面", actions, ...nativePlaneFields(refPlaneDraft, snap, units),
      preview: t("预览 · 全局坐标") + " (" + unitLabel(units) + ")\n" + planePreviewText };
  }
  if (snap && evalPanel === "refAxis") {
    const rows = axisFields(refAxisDraft, snap, currentUnits());
    const choices: Record<string, { id: string; label: string }[]> = {};
    for (const row of rows) if (row.choices) choices[row.key] = row.choices;
    const actions = [];
    if (readyAxis && !savingAxis) actions.push({ id: "ok", label: "确定" });
    if (!savingAxis) actions.push({ id: "cancel", label: "取消" });
    return { panel: refAxisDraft.id ? "编辑基准轴" : "基准轴", choices, actions,
      fields: Object.fromEntries(rows.map(r => [r.key, r.value])) as Record<string, unknown>,
      preview: t(axisHint(refAxisDraft)) + "\n" + axisPreviewText };
  }
  if (snap?.assembly && asmPanel==="mate" && mateDraft.transmissionPanel) return transmissionFields(snap.assembly,mateDraft,currentUnits());
  if (snap && draft && (draft.wall||draft.plastic)) {
    const {panel,fields,choices,hint}=plasticFields(draft,snap);
    return {panel,fields,choices,actions:[{id:"ok",label:draft.wall?"完成":"确定"},{id:"cancel",label:"取消"}],preview:nativePreview||hint};
  }
  const weld = wmDraft && snap ? weldmentFields(wmDraft,snap,weldmentCatalogCache) : undefined;
  const fields:Record<string,unknown>={...(draft||weld?.fields||models[kind])};
  if(kind==="bom")fields.viewId=drwSelected?.kind==="view"?drwSelected.id:snap?.drawing?.views[0]?.view.id;
  if(draft||wmDraft||evalPanel==="curve3d")delete fields.kind;
  if(draft){
    const params:Record<string,string>={
      sheet: draft.sheetForm ? "sheetForm" : "sheet",
      extrude:"op sketchId depth depth2 reverse midplane both through draft merge",
      revolve:"op sketchId angle axis reverse both angle2 merge",
      hole:"sketchId holeType diameter depth through reverse counterbore counterboreDepth countersink countersinkAngle",
      fillet:"radius tangentPropagation edges",chamfer:"distance distance2 chamferAngle tangentPropagation edges",
      shell:"thickness shellOutward faces",pattern:"sourceFeature count spacing dir2Count dir2Spacing",
      circularPattern:"sourceFeature count axis angle",mirror:"sourceFeature mirrorPlane",scale:"scaleFactor",
      pipe:"pathSketchId radius thickness merge",sweep:"op sketchId pathSketchId merge",loft:"op sketchId secondSketchId merge",
    };
    const allowed=params[draft.kind];
    for(const key of Object.keys(fields))if(allowed&&!allowed.split(" ").includes(key)&&key!=="previewVisible")delete fields[key];
    if (draft.sheetForm) {
      const {kind:_,...values}=draft.sheetForm;
      fields.sheetForm=values;
      if(draft.sheet&&draft.sheetForm.edge&&supportsSideFlange(draft.sheetForm.kind)) {
        fields.sheetAdditional=Object.fromEntries(availableSheetEdges(draft.sheet,draft.sheetForm.edge)
          .map(edge=>[edge,!!draft?.sheetPeers?.some(t=>t.edge===edge)]));
      }
    }
  }
  for(const key of ["mesh","bodies","embeddedPart","embeddedAssembly","preview","surfaceInvalid","sheetInvalid"])delete fields[key];
  const actions: { id: string; label: string; icon?: string }[] = Object.entries(nativeActions).filter(([id])=>typeof nativeHandlers[id]==="function").map(([id,label])=>({id,label}));
  if(wmDraft?.kind==="cutList") {
    actions.splice(0,actions.length,{id:"cancel",label:"关闭"});
  }
  if(wmDraft?.kind==="weldBead" && wmDraft.weldMode==="unequal")actions.push({id:"swapLegs",label:"交换焊脚"});
  if(kind==="bom")actions.unshift({id:"insertBOM",label:"插入明细表"});
  if (draft?.kind==="sheet" && !draft.editingFeatureId && !draft.sheetForm) {
    actions.push({id:"stock:plate",label:"平板"},{id:"stock:channel",label:"槽形"},{id:"stock:z",label:"Z 形"},{id:"stock:box",label:"箱形"},{id:"stock:tray",label:"托盘"});
  }
  if(kind==="sheetFormat"||kind==="material")actions.unshift({id:"apply",label:"应用"});
  if(kind==="material")actions.splice(1,0,{id:"clear",label:"清除"});
  if(kind==="pickPlane"||kind==="relinkPlane")actions.push({id:"dismiss",label:"取消"});
  if(kind==="草图"&&snap?.sketch){
    actions.push({id:"diagnose",label:"诊断"});
    if (nativeHandlers.relation && (sketch.selection.length || sketch.selectedPoints.length)) {
      const choices = modelRelationSelection(snap.sketch)?.choices ?? relationChoicesForSelection(snap.sketch, sketch.selection, sketch.selectedPoints);
      for (const choice of choices) {
        actions.push({id:`relation:${choice.kind}`, label:choice.label, icon:relationIconName(choice.iconKind)});
      }
    }
  }
  if (kind === "草图" && snap?.sketch3d && nativeHandlers.addConstraint) {
    for (const { kind: relation } of relationChoices3D(sketch3d.selection.length)) {
      actions.push({ id: `relation:${relation}`, label: relationLabel(relation), icon: relationIconName(relation) });
    }
  }
  if(kind&&!actions.length)actions.push({id:"dismiss",label:"关闭"});
  if (snap && draft?.kind === "circularPattern") {
    const axis = [{ id: "x", label: "X" }, { id: "y", label: "Y" }, { id: "z", label: "Z" },
      ...patternAxes(snap, draft.refAxisId)];
    if (draft.axisRef) axis.push({ id: "@edge", label: draft.axisRef.topoId || "自定义轴" });
    fields.axis = draft.axisRef ? "@edge" : draft.refAxisId || draft.axis;
    return { panel: "圆周阵列", choices: { axis }, actions, fields, preview: nativePreview };
  }
  const result=({mass:massResult,asmMass:asmMassResult,check:checkResult,measure:measureResult,exact:exactResult?.massProperties} as Record<string,unknown>)[kind];
  const currentPanel=currentUIOptions().propertyPanel;
  const title=Object.values(COMMAND_GROUPS).flatMap(gs=>gs.flatMap(g=>g.items.flatMap(a=>"stack" in a?a.stack:[a]))).find(a=>a.id===currentPanel)?.label;
  let preview=result?Object.entries(result).filter(([,v])=>typeof v==="string"||typeof v==="number").map(([k,v])=>k+"  "+v).join("\n"):"";
  if (kind==="profile" && profileResult) preview=[profileResult.summary,...(profileResult.issues??[]).slice(0,6).map(i=>i.message)].join("\n");
  if (kind==="草图" && snap?.sketch?.dof) preview=`${snap.sketch.dof} 个自由度。选择图元查看青色可动方向，多个箭头可能联动。`;
  if (snap?.drawing && (kind === "standard3" || kind === "modelView" || kind === "editView")) {
    const choices: Record<string, {id:string;label:string}[]> = {};
    const {sourceDocId, includeIso, orientation, displayStyle, scale, exploded, showLabel, posX, posY} = drwViewDraft;
    const models = (snap.tabs ?? []).filter(m => m.kind === "part" || m.kind === "assembly");
    if (kind !== "editView") {
      if (models.length) {
        fields.sourceDocId = sourceDocId;
        choices.sourceDocId = models.map(m => ({id: m.id, label: m.title}));
      } else {
        return {panel: kind === "standard3" ? "标准三视图" : "模型视图", fields,
          actions: actions.filter(a => a.id === "close"), preview: t("请先打开零件或装配体")};
      }
    }
    if (kind === "standard3") {
      fields.includeIso = includeIso;
      return {panel: "标准三视图", fields, choices, actions, preview};
    }
    Object.assign(fields, {orientation, displayStyle, scale, showLabel, posX, posY});
    choices.orientation = drawingOrientations(orientation);
    choices.displayStyle = drawingViewStyles.map(({id, label}) => ({id, label}));
    const source = kind === "editView"
      ? snap.drawing.views.find(v => v.view.id === drwViewDraft.editViewId)?.view.sourceKind
      : models.find(m => m.id === sourceDocId)?.kind;
    if (source === "assembly") fields.exploded = exploded;
    return {panel: kind === "editView" ? "工程视图属性" : "模型视图", fields, choices, actions,
      preview: t("比例为 0 时使用图纸比例。")};
  }
  if (snap?.drawing && kind === "tool") {
    const opts = drwToolOpts;
    const {title, tip} = drawingToolInfo(opts);
    const choices: Record<string, {id:string;label:string}[]> = {};
    switch (opts.tool) {
      case "sectionLine":
        Object.assign(fields, {sectionLabel: opts.sectionLabel, sectionFlip: opts.sectionFlip});
        break;
      case "detailCircle":
        Object.assign(fields, {detailLabel: opts.detailLabel, detailScale: opts.detailScale});
        break;
      case "note":
        Object.assign(fields, {noteText: opts.noteText, noteFontSize: opts.noteFontSize});
        actions.unshift({id: "addQuickNote", label: "立即放置注释"});
        break;
      case "autoBalloon":
      case "centermark":
        if (snap.drawing.views.length) {
          const views = snap.drawing.views.map(({view}) => ({id: view.id, label: formatDrawingViewLabel(view)}));
          if (opts.tool === "centermark") {
            views.unshift({id: "", label: "当前图纸全部视图"});
            actions.unshift({id: "runAutoCentermarks", label: "自动添加全部中心符号线"});
          } else {
            actions.unshift({id: "runAutoBalloon", label: "生成自动零件序号"});
          }
          fields.targetViewId = opts.targetViewId || views[0]!.id;
          choices.targetViewId = views;
        }
        break;
    }
    return {panel: title, fields, choices, actions, preview: t(tip)};
  }
  if (kind === "sheetFormat" && snap?.drawing) {
    const {name, paperSize, orientation, scale, standard, projectionMethod, titleBlock: tb} = nativeSheet;
    Object.assign(fields, {name, paperSize, orientation, scale, standard, projectionMethod});
    if (tb) fields.titleBlock = {
      title: tb.title, drawingNo: tb.drawingNo, partNo: tb.partNo ?? "", material: tb.material ?? "",
      drawnBy: tb.drawnBy ?? "", checkedBy: tb.checkedBy ?? "", date: tb.date ?? "",
      company: tb.company ?? "", revision: tb.revision ?? "",
    };
    const choices: Record<string, {id:string;label:string}[]> = {
      paperSize: drawingPaperSizes.map(id => ({id, label: id})),
      orientation: [{id: "landscape", label: "横向"}, {id: "portrait", label: "纵向"}],
      projectionMethod: [{id: "firstAngle", label: "第一视角 (GB/ISO)"}, {id: "thirdAngle", label: "第三视角 (ANSI)"}],
      standard: [{id: "GB", label: "GB"}, {id: "ISO", label: "ISO"}],
    };
    const bg = snap.drawing.background;
    if (bg?.vectorScope) {
      const modes = [{id:"vector", label:drawingVectorLabel(bg.vectorScope!)}];
      if (bg.width > 0) modes.unshift({id:"preview", label:"整页预览"});
      preview = (bg.vectorScope === "format" ? t("矢量底图不含模型视图。") : "") + t("底图仅供审阅，导出 PDF 和 SVG 时使用当前选择。");
      const items = snap.drawing.staticItemNames;
      if (items?.length) {
        preview += `\n\n${t("原图明细（只读）")} · ${items.length}\n` + items.slice(0, 12).map((name, i) => `${i + 1}  ${name}`).join("\n");
        if (items.length > 12) preview += "\n…";
      }
      fields.backgroundMode = nativeSheet.backgroundMode;
      choices.backgroundMode = modes;
    }
    return {panel: "图纸属性", fields, choices, actions, preview};
  }
  if (kind === "material" && snap) {
    const m = materialsCache?.find(entry => entry.id === selectedMaterialId);
    const current = snap.materialSpecs?.[snap.bodyMaterials?.[materialTargetBodyId] ?? ""] ?? snap.material;
    if (m) preview = [`${t("当前材质")}  ${t(current?.nameZh ?? "未指定")}`, ...(!snap.bodyMaterials?.[materialTargetBodyId] && snap.sourceDensity ? [`${t("源配置密度")}  ${snap.sourceDensity} kg/m³`] : []), `${t(m.category)} · ${t(m.nameZh)}`, `${t("密度")}  ${m.density} kg/m³`,
      `${t("金属度")}  ${m.metalness}    ${t("粗糙度")}  ${m.roughness}`, ...(m.ior ? [`${t("透射率")}  ${m.transmission}    ${t("折射率")}  ${m.ior}`] : [])].join("\n");
  }
  const labels:Record<string,string>={pickPlane:"选择草图基准面",relinkPlane:"替换草图基准面",curve3d:"三维曲线",section:"剖面视图",refPlane:"基准面",sheetFormat:"图纸属性",material:"材质",mass:"质量属性",check:"检查几何体",measure:"测量",draftAnalysis:"拔模分析",mate:"配合",move:"移动零部件",insert:"插入零部件"};
  return {panel:draft?.sheetForm ? sheetFormLabel(draft.sheetForm.kind) : labels[kind]||title||kind,fields,choices:weld?.choices,actions,preview:draft?nativePreview:weld ? nativePreview||weld.preview : preview};

}
let queued=false;
let sending=false;
let nativeFrame=0;
let publishedRevision=-1;
// A WebView with zero bounds on Home, or one under a native sheet, can stop
// delivering animation frames. Document changes must still reach MyGo so it
// can mount the workspace and give the canvas its bounds again.
function flushNative() {
  if (!queued || sending || !snap) return;
  if (document.hidden || snap.revision !== publishedRevision || snap.docType === "home") {
    if (nativeFrame) cancelAnimationFrame(nativeFrame);
    nativeFrame=0;
    queueMicrotask(()=>{ if (queued && !sending) void sendNativeState(); });
  } else if (!nativeFrame) {
    nativeFrame=requestAnimationFrame(()=>{ nativeFrame=0; void sendNativeState(); });
  }
}
if (nativeCanvas) document.addEventListener("visibilitychange",flushNative);
function scheduleNative(){
  if(!nativeCanvas||!snap)return;
  if (queued && !nativeFrame) return;
  queued=true;
  flushNative();
}
async function sendNativeState(){
  queued=false;
  if(!snap)return;
  publishedRevision=snap.revision;
  if (snap.docType === "home") {
    sending=true;
    try { await syncNative("state", {docType:"home", revision:snap.revision, platform:snap.platform, tabs:[]}); }
    finally { sending=false; flushNative(); }
    return;
  }
  const opts=currentUIOptions();
  const disabled:Record<string,string>={},active:Record<string,boolean>={};
  for(const groups of Object.values(COMMAND_GROUPS))for(const g of groups)for(const item of g.items){
    for(const a of "stack" in item?item.stack:[item]){
      const d=resolveCommandDisabled(a,opts);
      if(d.disabled)disabled[a.id]=d.reason||"当前不可用";
      if(isCommandActive(a,opts))active[a.id]=true;
    }
  }
  type TreeFlags = { parent?: string; expandable?: boolean; muted?: boolean };
  const tree:({id:string;label:string;kind:string;icon:string;selected:boolean} & TreeFlags)[]=[];
  const selectedKeys = new Set(selectedTreeKeys);
  const selectedLabels = new Map<string,string>();
  function add(kind:string,id:string,label:string,icon=kind,flags?:TreeFlags){
    if (["annotations","material","plane","origin"].includes(kind)) label = t(label);
    const key = canonicalTreeKey(kind,id);
    const selected = selectedKeys.has(key) || drwSelected?.id===id;
    if (selected) selectedLabels.set(key,label);
    tree.push({kind,id,label,icon,selected,...flags});
  }
  add("part","part",displayTitle(snap.title),snap.assembly ? "assemblyDoc" : snap.drawing ? "drawingDoc" : "treeMgr");
  if(snap.assembly){
    const meshOwners = new Set(snap.assembly.leaves?.filter(c=>c.solidWorks?.meshOnly).map(c=>c.ownerId));
    const renamedOwners = new Set(snap.assembly.leaves?.filter(c=>c.solidWorks?.resolvedFile).map(c=>c.ownerId));
    const inferredOwners = new Set(snap.assembly.leaves?.filter(c=>c.solidWorks?.inferred).map(c=>c.ownerId));
    if (!snap.exactAvailable || !(meshOwners.size || inferredOwners.size || snap.assembly.components.some(c=>c.solidWorks?.meshOnly || c.solidWorks?.inferred))) disabled.inferFeatures=t("需要含缓存网格的装配体和 OCCT");
    for(const a of snap.assembly.components??[]) {
      const mesh = a.solidWorks?.meshOnly || meshOwners.has(a.id);
      const inferred = a.solidWorks?.inferred || inferredOwners.has(a.id);
      const labels=[(a.solidWorks?.resolvedFile || renamedOwners.has(a.id)) && t("已改名"),mesh && t("缓存网格"),inferred && t("推断件"),a.solidWorks?.bodyPartition && t("内嵌实体")].filter(Boolean).join(" · ");
      add("component",a.id,labels ? `[${labels}] ${a.name}` : a.name,a.rigid || a.flexible ? "assemblyDoc" : "logo");
    }
    for(const a of snap.assembly.mates??[])add("mate",a.id,a.name);
  }else if(snap.drawing){
    for(const {view} of snap.drawing.views)add("view",view.id,view.name,"viewOrient");
  }else{
    add("annotations","annotations","注解","folder");
    for (const body of snap.bodies ?? []) add("body",body.id,body.name||body.id,"body",{muted:body.hidden});
    // Surface commands work with the owning feature ID in the viewport.
    for (const sheet of snap.surfaces ?? []) {
      if (sheet.featureId) add("surface",sheet.featureId,sheet.name||sheet.id,"surfaceExtrude",{muted:sheet.hidden});
    }
    add("material","material",snap.material?.nameZh||"材质〈未指定〉");
    add("plane","Front","前视基准面");add("plane","Top","上视基准面");add("plane",sidePlane(),sidePlane()==="Left"?"左视基准面":"右视基准面");
    add("origin","origin","原点");
    for(const p of snap.refPlanes??[])add("refPlane",p.id,p.name,"plane");
    for(const p of snap.datums??[])add(p.kind,p.id,p.name,"origin");
    const sketches = new Map<string,{id:string; name:string; kind:string}>();
    for (const {id,name} of snap.sketches ?? []) sketches.set(id,{id,name,kind:"sketch"});
    for (const {id,name} of snap.sketches3d ?? []) sketches.set(id,{id,name,kind:"sketch3d"});
    const {children,consumed} = groupSketches(snap.features ?? [], [...sketches.values()], snap.featureDetails);
    for (const sk of sketches.values()) {
      if (!consumed.has(sk.id)) add(sk.kind,sk.id,sk.name,"sketch");
    }
    for(const a of snap.refAxes??[])add("refAxis",a.id,(a.error ? "⚠ " : "")+a.name,"refAxis",{muted:a.hidden});
    for(const a of snap.curves3d??[])add("curve3d",a.id,a.name,"spline");
    for (const f of snap.features ?? []) {
      const nested = children.get(f.id);
      const muted = f.suppressed || f.rolledBack;
      add("feature", f.id, (f.error ? "⚠ " : "") + f.name, featureIconName(f.kind,f.op),
        {expandable: nested?.length ? true : undefined, muted});
      for (const id of nested ?? []) {
        const sk = sketches.get(id)!;
        add(sk.kind,id,sk.name,"sketch",{parent:f.id,muted});
      }
    }
  }
  active["view:section"]=sectionCfg.enabled;
  if (!snap.assembly && !snap.drawing) disabled.findReferences = "仅适用于装配体和工程图";
  if (!snap.localSolidWorks) disabled.openAssemblyWithReferences = disabled.openSolidWorksHistory = "需要本地 SOLIDWORKS 读取器及 OCCT 组件";
  if(!vp.canPreviousView())disabled["view:prev"]="没有上一视图";
  const sk=snap.sketch, corners=sk?.corners??[],generated=new Set(corners.flatMap(c=>c.dimensions));
  const dims=sk?constraintsOf(sk).filter(a=>isSketchDimension(a)&&!generated.has(a.id)):[];
  Object.assign(canvas.dataset,{features:snap.features?.length??0,components:snap.assembly?.components.filter(c=>!c.patternId).length??0,mates:snap.assembly?.mates.length??0,
    sketchCorners:corners.length,cornerDimensions:corners.reduce((n,c)=>n+c.dimensions.length,0),sketchDimensions:dims.length,
    sketchIssues:(sk?.conflictingIds?.length??0)+(sk?.redundantIds?.length??0)+(sk?.partialIds?.length??0)});
  const filters=activeFilterSet();
  const dimensions=snap.sketches?.flatMap(sketch=>constraintsOf(sketch).filter(isSketchDimension).map(d=>({id:d.id,kind:sketch.id,label:sketch.name+" · "+d.id+"  "+d.value})))??[];
  const renderItems = tab !== "render" ? [] : visibleRenderItems(snap);
  const path = selectionPath();
  const breadcrumbs = path.length > 1 && !snap.drawing && confirmationMode() === "none" ? path : [];
  const anchor = breadcrumbPosition(breadcrumbs);
  const state={
    breadcrumbs, breadcrumbAt:anchor && {x:anchor.x, y:anchor.y},
    confirmAt:confirmationMode() !== "none" ? confirmAtCursor : null,
    renderItems, rollbackAfter:snap.rollbackAfter,
    filters:filterBarOpen?filters?.kinds.map(id=>({id,label:filterLabels[id],selected:filters.has(id)})):[],
    configLocked: configurationLocked(snap, !!draft || !!evalPanel) || !!document.querySelector(".design-dialog[open]"),
    configs:snap.design?.configurations?.map(a=>({id:a.id,label:a.name,selected:a.id===snap?.design?.activeId})),
    dimensions:[...dimensions,...(snap.modelDimensions??[]).map(a=>({id:a.spec.id,kind:"model",label:a.label}))],
    materials:evalPanel==="material"?materialsCache?.map(m=>({id:m.id,label:m.nameZh})):[],
    style:displayStyle,side:sidePlane(),platform:snap.platform,docID:snap.docId,docType:snap.docType,title:displayTitle(snap.title),tab,manager:managerTab,units:currentUnits(),view:currentViewName,
    tabs:snap.tabs?.map(t=>({id:t.id,label:(t.dirty&&!t.title.startsWith("*")?"*":"")+displayTitle(t.title),icon:t.kind==="part"?"logo":t.kind+"Doc",selected:t.active})),tree,disabled,active,
    sheets:snap.drawing?.sheets?.map(t=>({id:t.id,label:t.name,selected:t.active})),
    selection:[...selectedLabels.values()].join(" › "),canUndo:snap.canUndo,canRedo:snap.canRedo,dirty:snap.dirty,
    revision:snap.revision,status:snap.exactReadiness ? readinessText(snap.exactReadiness) : snap.message,tool:sk?.name||"",
    editorID:editFeatureId || wmDraft?.editId || "", ...panelState()};
  sending=true;
  try{await syncNative("state",state)}finally{sending=false;flushNative()}
}
function visibleRenderItems(doc:SnapshotEx) {
  if (doc.assembly) {
    const roots = doc.assembly.components.filter(c=>!c.hidden && !c.suppressed);
    const ids = new Set(roots.map(c=>c.id));
    const leaves = (doc.assembly.leaves??[]).filter(c=>!c.hidden && !c.suppressed && ids.has(c.ownerId??""));
    const parents = new Set(leaves.map(c=>c.ownerId));
    return [...roots.filter(c=>!parents.has(c.id)), ...leaves].map(c=>({id:c.id,label:c.name||c.id}));
  }
  return [...(doc.bodies??[]), ...(doc.surfaces??[])].filter(b=>!b.hidden).map(b=>({id:b.id,label:b.name||b.id}));
}
async function nativeAction({kind,id,value}:NativeAction){
  if (kind === "workspaceTheme" && typeof value === "boolean") { setWindowsWorkspaceTheme(value); return; }
  if(kind === "settings") { applySettingsEdits(value); return; }
  if(!snap||openingDocument||externalOpens||document.querySelector(".design-dialog[open]"))return;
  if (kind === "command" && id === "view:orient") {
    openViewOrientation(value ? () => ({ x: innerWidth - value.fromRight, y: value.top }) : undefined);
    return;
  }
  if (document.getElementById("view-orientation-panel")) hideAllPopups();
  switch(kind){
    case "renderCamera": {
      const {x,y,z,w}=vp.quat;
      await syncNative("renderCamera", {action:id,docID:snap.docId,revision:snap.revision,colors:bodyAppearances,
        camera:{target:vp.target,rotation:{x,y,z,w},distance:vp.distance,perspective:"fov" in vp.camera}});
      return;
    }
    case "tab":tab=id as Tab;break;
    case "rollback":
      if (value?.docID === snap.docId && value.revision === snap.revision && !snap.sketch && !snap.sketch3d) {
        apply(await Solid.rollbackTo(id));
      }
      break;
    case "filter":{const f=activeFilterSet();const k=f?.kinds.find(k=>k===id);if(k)f?.toggle(k);else f?.clear();refreshFilters();break}
    case "config":
    case "design": {
      if (!snap.design || value?.docID !== snap.docId || value?.revision !== snap.revision ||
          configurationLocked(snap, !!draft || !!evalPanel)) break;
      const actions = designActions(snap);
      if (kind === "config") {
        if (id !== snap.design.activeId && snap.design.configurations.some(row => row.id === id))
          await actions.change({ action: "activate", id });
      } else if (id === "export_csv") await actions.exportCSV();
      else if (id === "set" || id === "create" || id === "import_csv" || id === "delete" && snap.design.configurations.length > 1) {
        const dialog = await openConfigEditor(id, snap, snap.design, actions);
        if (snap?.docId !== value.docID || snap.revision !== value.revision) dialog?.close();
        else dialog?.addEventListener("close", scheduleNative, { once: true });
      }
      break;
    }
    case "dimension":{
      if(value==="model")openSizeEditor(false,id);
      else {const sk=snap.sketches.find(sk=>sk.id===value);const dim=sk&&constraintsOf(sk).find(c=>c.id===id);if(dim)void editDimFromDimXpert(value,id,dim.value??0)}
      break;
    }
    case "manager":managerTab=id as ManagerTab;break;
    case "command":await runCommand(id);break;
    case "new":apply(await Solid.newDoc(id));break;
    case "switch":await sketch.finishDrag(true);apply(await Solid.switchTab(id));break;
    case "close":if(await Solid.confirmCloseTab(id))apply(await Solid.closeTab(id));break;
    case "units":apply(await Solid.setUnits(unitSystemToUnitTag(id as UnitSystem)));break;
    case "sheet":if(id)apply(await Solid.switchDrawingSheet(id));else await runCommand("drw:addSheet");break;
    case "context":{
      const {type,y}=value;
      const comp=snap.assembly?.components.find(a=>a.id===id);
      if(type==="component"&&comp){
        const parts = comp.solidWorks && !comp.suppressed && !comp.flexible && !comp.patternId && !comp.sourcePath && !comp.sourceDocId
          ? comp.rigid ? (snap.assembly?.leaves ?? []).filter(c=>c.ownerId===id && c.solidWorks && !c.patternId) : [comp] : [];
        const source = snap, currentDoc = source.docId, revision = source.revision;
        showContextMenu([...(parts.length ? [{id:"openPart",label:t("打开零件")}] : []),
          {id:"fixed",label:comp.fixed?"浮动":"固定"},{id:"visible",label:comp.hidden?"显示":"隐藏"},
          {id:"suppress",label:comp.suppressed?"解除压缩":"压缩"},
          ...componentPropertyItems(comp), {id:"rename",label:"重命名"}],4,y,cmd=>{
          if (snap?.docId !== currentDoc || snap.revision !== revision) return;
          if (componentPropertyCommand(cmd, source, comp)) return;
          if(cmd==="rename"){startInlineRenameForNode(id,type);return}
          if(cmd==="openPart") {
            const open = async () => {
              const selected = parts.length === 1 ? parts[0]!.id : (await nativeDialog(t("打开零件"),comp.name,parts.map(p=>({
                id:p.id,label:`[${t(p.solidWorks?.inferred ? "推断件" : p.solidWorks?.meshOnly ? "缓存网格" : "内嵌实体")}] ${p.name.replace(comp.name+" / ","")}`,
              })))).id;
              if(selected && snap?.docId===currentDoc && snap.revision===revision) apply(await Solid.openComponentPart(selected));
            };
            void open().catch(showToast);
            return;
          }
          const op=cmd==="fixed"?Solid.toggleComponentFixed(id):cmd==="visible"?Solid.setVisible("component",id,comp.hidden):Solid.toggleComponentSuppress(id);
            void op.then(apply).catch(showToast);
          });
      }else if(type==="mate"){
        const mate=snap.assembly?.mates.find(a=>a.id===id);
        showContextMenu([...(mate?.drive?[{id:"motion",label:"运动研究…"}]:[]),
          {id:"edit",label:"编辑配合"},...(mate?.kind==="chain"?[]:[{id:"flip",label:"翻转对齐"}]),{id:"suppress",label:"切换压缩"}],4,y,cmd=>{
          if(cmd==="motion"){openMotionStudy(id);return}
          const m=snap?.assembly?.mates.find(a=>a.id===id);
          if(cmd==="edit"&&m)openEditMatePM(m);
          else void (cmd==="flip"?Solid.flipMateAlignment(id):Solid.toggleMateSuppress(id)).then(apply).catch(showToast)
        });
      }else if(type==="view")openDrawingMenu("view",id,4,y);
      else openTreeContextMenu(id,type,4,y);
      break;
    }
    case "breadcrumb": {
      // Ignore a button left over from an earlier snapshot.
      const item = selectionPath().find(it => it.id === id && it.kind === value);
      if (item) activateBreadcrumb(item);
      break;
    }
    case "activate":
      if(value==="plane"||value==="refPlane")await selectSketchPlane(planeSupport(id));
      if(value==="refAxis")openRefAxisEditor(id);
      if(value==="refPoint"||value==="refFrame")openDatumEditor(value==="refFrame",id);
      if(value==="feature")await openEditFeature(id);
      if(value==="sketch3d")apply(await Solid.editSketch3D(id));
      if(value==="sketch")apply(await Solid.editSketch(id));
      if(value==="mate"){const mate=snap.assembly?.mates.find(a=>a.id===id);if(mate)openEditMatePM(mate)}
      if(value==="view")openEditDrawingViewPM(id);
      break;
    case "add":case "select":{
      selectTreeKey(value, id, kind === "add");
      if(snap.assembly){
        selectedAsmCompIds=selectedTreeKeys.filter(k=>k.startsWith("component:")).map(k=>k.slice(10));
        pages.select(selectedAsmCompIds);
        vp.highlightComponents(selectedAsmCompIds);
      }else if(snap.drawing){drwSelected={kind:value,id};drawingCanvas?.setSelected(value,id)}
      else if(value==="plane"&&(evalPanel==="pickPlane"||evalPanel==="relinkPlane"))await selectSketchPlane(planeSupport(id));
      else syncTreeSelectionToViewport(id,value);
      break;
    }
    case "field":{
      if(motionEditor){motionEditor.field(id,value);break}
      const fields=panelState().fields;
      const path=id.split(".");
      if(path.some(k=>["__proto__","prototype","constructor"].includes(k)))return;
      const key=path[0]!;
      const patch:any=structuredClone(fields);
      let obj=patch;
      for(const k of path.slice(0,-1))obj=obj[k];
      obj[path.at(-1)!]=value;
      const editor=controlEditor||modelItems||pmiEditor||datumEditor;
      if(editor){editor.updateNative({[key]:patch[key]});break}
      if (drwPanel === "sheetFormat") {
        // The sheet identity belongs to the command, never to an editable field.
        if (Object.hasOwn(fields, key)) nativeSheet = {...nativeSheet, ...patch,
          titleBlock: nativeSheet.titleBlock && {...nativeSheet.titleBlock, ...patch.titleBlock}};
        break;
      }
      if (drwPanel && ["standard3", "modelView", "editView", "tool"].includes(drwPanel) && !Object.hasOwn(fields, key)) return;
      if(drwPanel==="bom"){drwSelected={kind:"view",id:value};break}
      if (evalPanel === "refPlane" || evalPanel === "refAxis") {
        if (id !== key || !Object.hasOwn(fields, key)) break;
        if (evalPanel === "refPlane") updatePlaneDraft(nativePlanePatch(refPlaneDraft, key, value, currentUnits()));
        else updateAxisDraft(axisFieldPatch(refAxisDraft, key, value, currentUnits()));
        break;
      }
      if (draft?.kind === "circularPattern" && key === "axis") {
        if (value !== "@edge") nativeHandlers.update(patternAxisPatch(String(value)));
        break;
      }
      if(evalPanel==="draftAnalysis"){nativeHandlers.update(patch.direction,patch.angle);break}
      if(evalPanel==="material"){
        if(key==="materialBody")nativeHandlers.setTargetBody(value);
        else if(key==="materialId")nativeHandlers.select(value);
        break;
      }
      if (asmPanel==="mate" && mateDraft.transmissionPanel && snap.assembly) {
        if (key==="shaftA"||key==="shaftB"){
          const i=key==="shaftA"?0:1;
          updateMatePanel(transmissionReferencePatch(mateDraft,i,transmissionOptions(snap.assembly,mateDraft,i).get(value)));
        }else if(key==="camLaw"&&mateDraft.kind==="cam"&&mateDraft.transmission)
          updateMatePanel({transmission:setCamLaw(mateDraft.transmission,value)});
        else if(key==="transmission")updateMatePanel({transmission:{...mateDraft.transmission,...patch.transmission},customPitch:true});
        else updateMatePanel({[key]:value});
        break;
      }
      if (draft && (draft.plastic || draft.wall)) {
        if (key==="plasticSupport") nativeHandlers.update(plasticFacePatch(draft,plasticMenuFace(snap,draft,value)));
        else if (key==="bossRibs" && draft.plastic) nativeHandlers.update({plastic:setBossRibs(draft.plastic,!!value)});
        else if (key==="wholeBody" && draft.wall) nativeHandlers.update({wall:{...draft.wall,wholeBody:!!value}},true);
        else if (key==="plastic") nativeHandlers.update({plastic:{...draft.plastic,...patch.plastic}},true);
        else if (key==="wall") nativeHandlers.update({wall:{...draft.wall,...patch.wall}},true);
        else nativeHandlers.update({[key]:value},true);
        break;
      }
      if (wmDraft) {
        if (key==="support1" || key==="support2") {
          const refs=wmDraft.gussetFaces.slice(),index=key==="support1"?0:1;
          const next=planarOptions(snap,refs).get(value);
          if (next) refs[index]=next.ref;
          else refs.splice(index,1);
          updateWeldmentDraft({gussetFaces:refs});
        } else if (key==="standard" || key==="profileType") {
          const profiles=weldmentCatalogCache.filter(p=>p.standard===patch.standard);
          const next=profiles.find(p=>p.type===patch.profileType)??profiles[0];
          if (next) updateWeldmentDraft({standard:next.standard,profileType:next.type,profileSize:next.size});
        } else updateWeldmentDraft({[key]:key==="capBodyIdx"?Number(value):patch[key]},true);
        break;
      }
      const update=nativeHandlers.update??nativeHandlers.updateToolOptions;
      if(key==="sheetAdditional" && draft?.sheet && draft.sheetForm) {
        update?.({sheetPeers:toggleSheetTarget(draft.sheet,draft.sheetPeers??[],path[1]!,!!value)});
        break;
      }
      if(key==="sheetForm" && draft?.sheetForm) {
        patch[key].kind=draft.sheetForm.kind;
        if (draft.sheet && id==="sheetForm.edge") {
          update?.(changeSheetTarget(draft.sheet,draft.sheetForm,draft.sheetPeers??[],String(value)));
          break;
        }
      }
      if(update)update({[key]:patch[key]},true);
      if(key==="previewVisible")nativeHandlers.togglePreview?.(value);
      break;
    }
    case "action":
      if(motionEditor){
        if(id==="commit")await motionEditor.commit();
        else if(id==="cancel")motionEditor.cancel();
        else if(id==="calculate")motionEditor.calculate();
        else if(id==="keys")motionEditor.editKeys();
        else if(id==="remove")await motionEditor.remove();
        break;
      }
      if(id==="swapLegs"&&wmDraft?.kind==="weldBead"&&wmDraft.weldMode==="unequal")
        updateWeldmentDraft({weldLeg:wmDraft.weldLeg2,weldLeg2:wmDraft.weldLeg});
      else if(id.startsWith("stock:")&&draft?.sheet&&!draft.editingFeatureId) nativeHandlers.update({sheet:sheetPreset(draft.sheet,id.slice(6))});
      else if(id==="acceptEditor")await (controlEditor||modelItems||pmiEditor||datumEditor)?.accept();
      else if(id==="commit"&&evalPanel==="curve3d")await nativeHandlers.commit(curve3DDraft);
      else if(id==="insert"&&asmPanel==="toolbox")await nativeHandlers.insert({...toolboxDraft,standard:toolboxCatalogCache.find(a=>a.kind===toolboxDraft.kind)?.standard});
      else if(id==="insertBOM")await nativeHandlers.insertBOM(panelState().fields.viewId);
      else if (id === "addQuickNote" && drwPanel === "tool" && drwToolOpts.tool === "note")
        await nativeHandlers.addQuickNote(drwToolOpts.noteText.trim() || "技术要求", drwToolOpts.noteFontSize || 3.5);
      else if (id === "runAutoCentermarks" && drwPanel === "tool" && drwToolOpts.tool === "centermark")
        await nativeHandlers.runAutoCentermarks(drwToolOpts.targetViewId);
      else if (id === "runAutoBalloon" && drwPanel === "tool" && drwToolOpts.tool === "autoBalloon")
        await nativeHandlers.runAutoBalloon(panelState().fields.targetViewId);
      else if(id==="apply"&&drwPanel==="sheetFormat")await nativeHandlers.apply(nativeSheet);
      else if(id==="apply"&&evalPanel==="material")await nativeHandlers.apply(selectedMaterialId||materialsCache?.[0]?.id,materialTargetBodyId);
      else if(id==="clear"&&evalPanel==="material")await nativeHandlers.clear(materialTargetBodyId);
      else if(id==="dismiss"){if(asmPanel)closeAssemblyPanel(true);drwPanel=null;evalPanel=null;managerTab="tree";render()}
      else if (id.startsWith("relation:")) {
        const kind = id.slice(9);
        if (snap?.sketch3d && relationChoices3D(sketch3d.selection.length).some(r => r.kind === kind)) {
          const origin = { entity: "", point: 0 };
          nativeHandlers.addConstraint?.({ kind, refs: sketch3d.selection.slice(0, 2), a: origin, b: origin });
        } else {
          nativeHandlers.relation?.(kind);
        }
      }
      else await nativeHandlers[id]?.();
      break;
  }
  scheduleNative();
}

boot().catch((err) => {
  dismissLaunchSplash();
  document.documentElement.dataset.boot = "error";
  if(nativeCanvas){fatal(String(err));return}
  document.body.insertAdjacentHTML(
    "beforeend",
    `<pre style="position:fixed;bottom:0;left:0;right:0;background:#fff;color:#a00;z-index:99;margin:0;padding:8px">${escapeHTML(String(err))}</pre>`,
  );
});
