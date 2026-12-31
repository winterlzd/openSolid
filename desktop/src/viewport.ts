import { t } from "./i18n";
import { drawControls, pickControl, type SurfaceControls, type SurfacePoleDrag } from "./surface_controls";
import { modelKinds, sketchKinds, SelectionFilters } from "./selection_filters";
import { OtherFaces } from "./other_faces";
import { nearbyEdges, nearbyVertices, pickFrame, segClosest2D, type PickCache, type PickFrame } from "./screen_pick";
import type { SizeBadge } from "./sketch_size";
import { indexBodyForPicking } from "./body_picking";
import * as THREE from "three";
import { sampleSpline } from "./spline";
import { appendClosedEllipseTriangles, sampleSketchEllipse } from "./sketch_ellipse";
import { buildBodyTopology, type DisplayEdge, type DisplayFace as BodyFaceGroup } from "./body_topology";
import { placeSketchLabel, placeRelationGlyph, type LabelObstacle } from "./sketch_labels";
import { relationIcon } from "./relation_icons";
import { PMIOverlay, type PMIEvents } from "./pmi_overlay";
import { BendOverlay } from "./viewport_sheet_stage";
import type { StageDisplay, StagePick } from "./ui_sheet_stage";
import type { BendLine, ModelMeasurement, MotionPreview, ReferenceTarget } from "./mygo";
import { applyFinish, bodyMaterial, createProceduralStudioEnvironment, type ProceduralStudioEnvironmentHandle } from "./render_workspace";
import { DatumOverlay } from "./datum_overlay";
import { axisPreviewSpan } from "./ref_axis";
import type { DatumView } from "./mygo";
import { Silhouette } from "./silhouette";
import { MotionBlur } from "./motion_blur";
import { CPUViewport, NavigationRaster } from "./cpu_viewport";
import { AssemblyProjection } from "./assembly_projection";
import { FrameQueue, HoverPreview } from "./frame_queue";
import { DeferredBounds } from "./viewport_pages";
import { HiddenPreview } from "./visibility_preview";
import { isolationAssembly } from "./isolation";
import { AssemblyBatches } from "./assembly_batches";
import { planeName, sidePlane, sideView, standardPlane, standardPlanes } from "./standard_planes";
import { viewportPixelRatio, softwareRasterizer, singleSampleSoftware, NavigationMotion, NavigationStats, viewKey, WheelNavigation, mergeNavigation, type NavigationDelta } from "./navigation";
import { adaptiveNavigationEnabled, softwareSampling, viewControls, getViewportFontFamily, onAppSettingsChange, sketchPreferences } from "./settings";
import { LineSegments2 } from "three/examples/jsm/lines/LineSegments2.js";
import { LineSegmentsGeometry } from "three/examples/jsm/lines/LineSegmentsGeometry.js";
import { LineMaterial } from "three/examples/jsm/lines/LineMaterial.js";
import type {
  Snapshot,
  SketchView,
  BodyView,
  ComponentDragFrame,
  ComponentPointer,
  AssemblySectionViewResult,
  FaceGroupView as MygoFaceGroupView,
  EdgeGroupView as MygoEdgeGroupView,
  RefPlaneView as MygoRefPlaneView,
  RefAxisView as MygoRefAxisView,
  Entity,
  Vec2,
  Vec3,
  EdgeRef,
  FaceRef,
  Plane,
  DraftAnalysisResult, // port-part-adv
} from "./mygo";
import type { EvalShadingMode } from "./ui_part_adv"; // port-part-adv
import { constraintsOf, entitiesOf } from "./doc";
import {
  closestPointOnSegment2D,
  computeRayAxisParam,
  nearestPointOnSquareEdge,
  snapSectionOffset,
  type SectionPlaneKey,
} from "./section_math";
import { AssemblyViewportLayer, type AssemblyPickResult } from "./viewport_assembly";
import { renderSketches3DToGroup, sampleAdvanced2DEntity } from "./sketch3d"; // port-sketch3d

export type DisplayStyle = "shadedEdges" | "shaded" | "hlv" | "hidden" | "wire";
export type StandardView =
  | "front" | "back" | "left" | "right" | "top" | "bottom"
  | "iso" | "dimetric" | "trimetric";
export type CaptureViewMode = "current" | "iso" | "front" | "top" | "right" | "back" | "left" | "bottom" | "multi";
export interface CaptureViewportOptions {
  view?: CaptureViewMode;
  sideView?: "left" | "right";
  width?: number;
  height?: number;
  format?: "jpeg" | "png" | "webp";
  quality?: number;
  keepCamera?: boolean;
  fit?: boolean;
  expectedDocId?: string;
  expectedRevision?: number;
}
export interface CaptureViewportResult {
  dataUrl: string;
  width: number;
  height: number;
  mimeType: string;
  renderer: "webgl" | "svg";
  view: CaptureViewMode;
}
export type ScenePreset = "studio" | "plain" | "dark" | "blueprint" | "plainWhite" | "threePoint";
export type SelectionFilter = "all" | "face" | "edge" | "vertex" | "body" | "plane" | "sketch";
export type SelectionKind =
  | "face" | "edge" | "vertex" | "body" | "surface" | "plane" | "axis" | "origin" | "refPoint" | "refFrame"
  | "sketchEntity" | "sketchPoint" | "dimension" | "relation"
  | "component" | "mate" | "drawingView" | "bom" | "balloon";
export type PickKind = SelectionKind | "none" | "handle";

export interface PickResult {
  surfaceId?: string;
  point: Vec3;
  normal: Vec3;
  bodyId: string;
  distance: number;
  faceId?: number;
  topoId?: string;
}

export interface SelectionItem {
  kind: SelectionKind;
  id: string;
  bodyId?: string;
  faceId?: number;
  topoId?: string;
  edgeRef?: EdgeRef;
  sketchModel?: { shape: Entity; edge: EdgeRef; point?: number };
  faceRef?: FaceRef;
  point?: Vec3;
  normal?: Vec3;
  planeKey?: string;
  plane?: Plane;
  sketchId?: string;
  entityId?: string;
  pointIndex?: number;
  dimId?: string;
  label?: string;
  componentId?: string;
  componentName?: string;
  localPoint?: Vec3;
  localNormal?: Vec3;
  localAxis?: Vec3;
  radius?: number;
  refKind?: "face" | "edge" | "axis" | "vertex" | "plane" | "origin";
}

export interface ViewportPick {
  kind: PickKind;
  id: string;
  point: Vec3;
  normal: Vec3;
  bodyId: string;
  faceId?: number;
  topoId?: string;
  edgeRef?: EdgeRef;
  faceRef?: FaceRef;
  vertex?: Vec3;
  curveCenter?: Vec3;
  sketchEdge?: EdgeGroupView;
  planeKey?: string;
  plane?: Plane;
  sketchId?: string;
  entityId?: string;
  pointIndex?: number;
  dimId?: string;
  handleId?: string;
  distance: number;
  screenX: number;
  screenY: number;
  componentId?: string;
  componentName?: string;
  localPoint?: Vec3;
  localNormal?: Vec3;
  localAxis?: Vec3;
  radius?: number;
  refKind?: "face" | "edge" | "axis" | "vertex" | "plane" | "origin";
}

export interface FaceGroupView extends MygoFaceGroupView {
  id?: string;
}

export interface EdgeGroupView extends MygoEdgeGroupView {
  id?: string;
  points?: number[] | Vec3[];
  start?: Vec3;
  end?: Vec3;
  tangentChainId?: number;
  chainId?: string;
}

export interface BodyViewEx extends BodyView {
  faceGroups?: FaceGroupView[];
  edgeGroups?: EdgeGroupView[];
  smoothNormals?: number[];
  hidden?: boolean;
  appearance?: { color?: string; opacity?: number; metalness?: number; roughness?: number; visible?: boolean };
}

export interface SketchViewEx extends SketchView {
  closedLoops?: Vec2[][];
  hidden?: boolean;
}

export interface RefPlaneView extends MygoRefPlaneView {
  plane?: Plane;
  size?: number;
  hidden?: boolean;
}

export interface RefAxisView extends MygoRefAxisView {
  hidden?: boolean;
}

export interface SnapshotEx extends Snapshot {
  bodiesUnchanged?: boolean;
  rollbackAfterId?: string;
  refPlanes?: RefPlaneView[];
  refAxes?: RefAxisView[];
  bodies: BodyViewEx[];
  sketch: SketchViewEx | null;
  sketches: SketchViewEx[];
}

export interface ViewportVisibility {
  planes: boolean;
  refPlanes: boolean;
  axes: boolean;
  origin: boolean;
  sketches: boolean;
  dimensions: boolean;
  relations: boolean;
  grid: boolean;
  shadedContours: boolean;
  hiddenIds: Set<string>;
}

export interface SectionViewConfig {
  enabled: boolean;
  plane: SectionPlaneKey;
  normal: Vec3;
  offset: number;
  flipped: boolean;
  /** True while the Section PropertyManager is open; allows dragging on the section plane interior as well as the frame border. */
  editing?: boolean;
}

export interface FeaturePreviewSpec {
  inspectionRays?: Vec3[][];
  wallMarkers?: import("./mygo").WallMarkers | null;
  blendBoundaries?: Vec3[][];
  blendSources?: BodyView[];
  controls?: SurfaceControls;
  contourSketches?: SketchView[];
  op: "boss" | "cut" | "detail" | "surface";
  replaceSurfaces?: string[];
  detailId?: string;
  bodies: Pick<BodyView, "id" | "positions" | "normals" | "edges" | "faceGroups" | "hidden">[];
  handle?: FeatureHandleSpec | null;
  onDrawn?(): void;
}

export interface FeatureHandleSpec {
  id: string;
  origin: Vec3;
  dir: Vec3;
  value: number;
  unit?: string;
  label?: string;
  min?: number;
  max?: number;
}

export interface RelationGlyphSpec {
  id: string;
  slot: number;
  kind: string;
  title: string;
  pos: THREE.Vector3;
  conflicting?: boolean;
  selected?: boolean;
}

export interface CursorBadgeSpec {
  sizes?: SizeBadge[];
  symbol: string;
  hint: string;
  x: number;
  y: number;
  readout?: string;
}

export interface LabelSpec {
  text: string;
  pos: THREE.Vector3;
  cls: string;
  id?: string;
  selected?: boolean;
  conflicting?: boolean;
  driven?: boolean;
  editable?: boolean;
  draggable?: boolean;
}

export interface CanvasEvent {
  x: number;
  y: number;
  sketch: Vec2 | null;
  button: number;
  shift: boolean;
  ctrl: boolean;
  alt: boolean;
  clientX: number;
  clientY: number;
}

export interface ViewportHost extends PMIEvents {
  onCanvasDown(ev: CanvasEvent): void;
  onCanvasMove(ev: CanvasEvent): void;
  onCanvasUp(ev: CanvasEvent): void;
  onCanvasCancel?(): void;
  onPick(hit: PickResult | null): void;
  onCursor(p: Vec2 | null, world?: Vec3 | null, ev?: CanvasEvent): void;
  onLabelSelect?(idOrText: string, clientX?: number, clientY?: number): void;
  onLabelDrag?(id: string, sketchPos: Vec2, committed: boolean): void;
  onRelationSelect?(id: string, clientX: number, clientY: number): void;
  onSelectionChange?(items: SelectionItem[]): void;
  onHoverChange?(hit: ViewportPick | null): void;
  onBoxMarquee?(rect: { x: number; y: number; w: number; h: number; crossing: boolean } | null): void;
  onBoxSelect?(items: SelectionItem[], crossing: boolean, additive: boolean): void;
  onContextClick?(hit: ViewportPick | null, clientX: number, clientY: number, additive: boolean): void;
  onGestureDrag?(phase: "start" | "move" | "end" | "cancel", startX: number, startY: number, curX: number, curY: number): void;
  onGestureDirection?(direction: "up" | "down" | "left" | "right"): void;
  onSurfacePole?(u:number,v:number,axis:number,value:number,finished:boolean):void;
  onFeatureHandleDrag?(handleId: string, value: number, committed: boolean): void;
  featureHandleValue?(handleId: string): number | undefined;
  onSectionOffsetDrag?(offset: number, committed: boolean): void;
  formatSectionOffset?(offsetMm: number): string;
  onViewChange?(info: { name: string; canPrevious: boolean }): void;
  onSketchCameraChange?(): void;
  onTriadClick?(axis: "x" | "y" | "z" | "-x" | "-y" | "-z" | "iso", viewName: string): void;
  onZoomArea?(rect: { x: number; y: number; w: number; h: number } | null): void;
  onComponentDragStart?(compId: string): void;
  onComponentDragMove?(compId: string, pointer: ComponentPointer): void;
  onComponentDragEnd?(compId: string, commit: boolean): void;
  onExplodeTriadDrag?(compIds: string[], direction: Vec3, distance: number): void;
  onExplodeTriadEnd?(compIds: string[], direction: Vec3, distance: number): void;
}

interface BuiltBody {
  importedColors?: THREE.BufferAttribute;
  curvatureColors?: THREE.BufferAttribute;
  pickCache?: PickCache;
  surfaceId?: string;
  id: string;
  mesh: THREE.Mesh;
  stencilBack?: THREE.Mesh;
  stencilFront?: THREE.Mesh;
  sharpEdges: LineSegments2 | null;
  hiddenEdges: THREE.LineSegments | null;
  silhouetteLines: THREE.LineSegments | null;
  silhouetteAttr: THREE.BufferAttribute | null;
  faceGroups: BodyFaceGroup[];
  triToFace: Int32Array;
  edgeSegments: DisplayEdge[];
  vertices: Vec3[];
  projectionEdges: EdgeGroupView[];
  smoothEdges: Silhouette;
  silhouetteDirection?: THREE.Vector3;
  appearance?: BodyViewEx["appearance"];
  hidden?: boolean;
}

const sketchPlaneTolerance = 1e-5; // mm

function onSketchPlane(plane: THREE.Plane, p: Vec3) {
  const n = plane.normal;
  return Math.abs(n.x*p.x + n.y*p.y + n.z*p.z + plane.constant) <= sketchPlaneTolerance;
}

function sketchEdgeInPlane(plane: THREE.Plane, a: Vec3, b: Vec3, edge?: EdgeGroupView) {
  if (!onSketchPlane(plane,a) || !onSketchPlane(plane,b)) return false;
  const { curveKind, center, normal, radius } = edge ?? {};
  if ((curveKind === "circle" || curveKind === "arc") && center && normal && radius) {
    const axis = new THREE.Vector3().copy(normal).normalize();
    return onSketchPlane(plane,center) && plane.normal.clone().cross(axis).length()*radius <= sketchPlaneTolerance && axis.lengthSq() > 0;
  }
  const points = edge?.pts ?? edge?.points ?? [];
  if (typeof points[0] === "number") {
    const xyz = points as number[];
    for (let i=0; i+2<xyz.length; i+=3) {
      if (!onSketchPlane(plane,{x:xyz[i]!,y:xyz[i+1]!,z:xyz[i+2]!})) return false;
    }
    return true;
  }
  return (points as Vec3[]).every(p => onSketchPlane(plane,p));
}

interface CameraPose {
  target: THREE.Vector3;
  quat: THREE.Quaternion;
  distance: number;
  viewName: string;
}

interface CameraAnim {
  fromTarget: THREE.Vector3;
  toTarget: THREE.Vector3;
  fromQuat: THREE.Quaternion;
  toQuat: THREE.Quaternion;
  fromDist: number;
  toDist: number;
  startMs: number;
  durationMs: number;
}

interface PlaneEntry {
  key: string;
  name: string;
  plane: Plane;
  mesh: THREE.Mesh;
  outline: THREE.LineSegments;
  size: number;
  isStandard: boolean;
}

interface AxisEntry {
  id: string;
  name: string;
  origin: THREE.Vector3;
  dir: THREE.Vector3;
  line: THREE.Line;
}

const AXIS_COLORS = { x: "#d0432d", y: "#389448", z: "#2f68c4" };
const COLOR_HOVER = "#ff8b1a";
const COLOR_SELECT = "#2b7cff";
const COLOR_SKETCH_UNDER = "#0d6ac2";
const COLOR_SKETCH_FULLY = "#161b20";
const COLOR_SKETCH_OVER = "#d93025";
const COLOR_SKETCH_CONST = "#7a8694";
const COLOR_SKETCH_INACTIVE = "#7d8a96";
const COLOR_SKETCH_SELECT = "#00a8e8";

const STANDARD_VIEW_NAMES: Record<StandardView, string> = {
  front: "前视",
  back: "后视",
  left: "左视",
  right: "右视",
  top: "上视",
  bottom: "下视",
  iso: "等轴测",
  dimetric: "二等轴测",
  trimetric: "三等轴测",
};

const SCENE_THEMES: Record<"studio" | "plain" | "dark" | "blueprint", { top: string; bottom: string; bodyColor: string; hlvFill: string }> = {
  studio: { top: "#c3cad7", bottom: "#f6f8fb", bodyColor: "#c5cfd8", hlvFill: "#f4f7fa" },
  plain: { top: "#ffffff", bottom: "#f4f6f8", bodyColor: "#c8d0d8", hlvFill: "#ffffff" },
  blueprint: { top: "#dce9f7", bottom: "#b9d0ea", bodyColor: "#c6d6e6", hlvFill: "#eaf2fb" },
  dark: { top: "#2b313a", bottom: "#1c2026", bodyColor: "#9fb0c0", hlvFill: "#2b313a" },
};

function resolveSceneThemeKey(preset: ScenePreset): "studio" | "plain" | "dark" | "blueprint" {
  if (preset === "plainWhite") return "plain";
  if (preset === "threePoint") return "studio";
  return preset;
}

// Match the two projections' scale at the target plane. Zoom distance in
// parallel projection is a scale parameter, independent of camera clipping.
const verticalFOV = 36;
const halfAngleTan = Math.tan(THREE.MathUtils.degToRad(verticalFOV) / 2);

function createCamera(aspect: number) {
  return viewControls().perspective ? new THREE.PerspectiveCamera(verticalFOV, aspect, 0.2, 50000)
    : new THREE.OrthographicCamera(-aspect, aspect, 1, -1, 0.1, 50000);
}

export class Viewport {
  scene = new THREE.Scene();
  camera: THREE.PerspectiveCamera | THREE.OrthographicCamera;
  private readonly depthBounds = new THREE.Sphere();
  private hasDragPreview = false;
  private modelDock?: HTMLElement;
  private bendOverlay?: BendOverlay;
  private readonly parallelEye = new THREE.Vector3();
  private readonly renderer: THREE.WebGLRenderer | null;
  private readonly cpu?: CPUViewport;
  private navigationRaster?: NavigationRaster | null;
  private projections?: AssemblyProjection;
  private rasterReason="";
  private releaseContextListeners?:()=>void;
  private motionBackend="webgl2";
  host: ViewportHost;

  // Y-up SolidWorks camera pose
  target = new THREE.Vector3(0, 0, 0);
  quat = new THREE.Quaternion();
  distance = 340;
  // Backward-compatible accessors kept synced for callers inspecting az/el
  az = Math.PI / 4;
  el = Math.PI / 5.5;

  bodies = new THREE.Group();
  edges = new THREE.Group();
  sketchGroup = new THREE.Group();
  helpers = new THREE.Group();
  overlayGroup = new THREE.Group();
  previewGroup = new THREE.Group();
  private replacingBody = false;
  private flatDisplay = false;
  private replacingSurfaces = new Set<string>();
  sectionGroup = new THREE.Group();
  handleGroup = new THREE.Group();

  // Kept public for Wave 1 main.ts compatibility (`vp.highlight.visible = false`)
  highlight: THREE.Mesh;

  planes: THREE.Mesh[] = [];
  planeLabels: { key: string; name: string; mesh: THREE.Mesh }[] = [];
  selectedEdges: LineSegments2;
  hoverEdge: LineSegments2;

  style: DisplayStyle = "shadedEdges";
  scenePreset: ScenePreset = "studio";
  snap: SnapshotEx | null = null;
  sketchPlane: THREE.Plane | null = null;
  sketchBasis: { origin: THREE.Vector3; x: THREE.Vector3; y: THREE.Vector3; n: THREE.Vector3 } | null = null;
  grid: THREE.Group;

  visibility: ViewportVisibility = {
    planes: true,
    refPlanes: true,
    axes: true,
    origin: true,
    sketches: true,
    dimensions: true,
    relations: true,
    grid: true,
    shadedContours: true,
    hiddenIds: new Set(),
  };

  selectionFilter: SelectionFilter = "all";
  readonly modelFilters = new SelectionFilters(modelKinds);
  readonly sketchFilters = new SelectionFilters(sketchKinds);
  preferMateAxis = false;
  boxSelectionEnabled = true;

  private raycaster = new THREE.Raycaster();
  private resolution = new THREE.Vector2(1440, 900);
  private overlay: HTMLElement;
  private canvas: HTMLCanvasElement;

  // Dedicated overlay sub-layers so plane, dimension, relation, marquee, badge DOM never collide
  private planeLayer: HTMLDivElement;
  private dimLayer: HTMLDivElement;
  private relLayer: HTMLDivElement;
  private marqueeEl: HTMLDivElement;
  private cursorBadgeEl: HTMLDivElement;
  private handleCalloutEl: HTMLDivElement;

  private labels: LabelSpec[] = [];
  private dimLabelEls: HTMLDivElement[] = [];
  private dimLabelSizes: { w: number; h: number }[] = [];
  private dimLabelSizesDirty = false;
  private planeLabelEls: Map<string, HTMLDivElement> = new Map();
  private planeLabelSizes: Map<string, { w: number; h: number; sig: string }> = new Map();
  private cachedObstacles: LabelObstacle[] | null = null;
  private cachedObstaclesAt = 0;
  private readonly confirmCorner = document.getElementById("confirm-corner");
  private cornerObstacle?: LabelObstacle;
  private cornerDX=0;
  private cornerDY=0;
  private relGlyphs: RelationGlyphSpec[] = [];
  private relGlyphEls: HTMLDivElement[] = [];
  private triadDirty = true;
  private lastTriadQuat = new THREE.Quaternion(NaN, NaN, NaN, NaN);
  private lastTriadHover: string | null = "__init__";
  private lastTriadDark: boolean | null = null;
  private bodyCache: BuiltBody[] = [];
  private readonly builtSources = new WeakMap<BuiltBody,BodyView>();
  private readonly pendingBounds = new DeferredBounds();
  private readonly hiddenPreview = new HiddenPreview();
  private isolatedBodies?: Set<string>;
  private lastBodyRev: number | null = null;
  private planeEntries: PlaneEntry[] = [];
  private previewPlanes: PlaneEntry[] = [];
  private axisEntries: AxisEntry[] = [];
  private previewAxis?: {
    id: string;
    arrow: THREE.ArrowHelper;
    tail: THREE.Line<THREE.BufferGeometry, THREE.LineDashedMaterial>;
    span: number;
    scale: number;
  };
  private readonly datumOverlay = new DatumOverlay();
  private readonly pmi = new PMIOverlay();
  setSizePreview(rows: ModelMeasurement[]) {
    this.pmi.trial = rows;
    this.invalidate();
  }
  setMassCenter(point: Vec3 | null) {
    if (this.datumOverlay.setMassCenter(point)) this.invalidate();
  }
  setWitnesses(points: Vec3[]) {
    if (this.datumOverlay.setWitnesses(points)) this.invalidate();
  }
  setExtrusionStop(point: Vec3 | null, label: string) {
    if (this.datumOverlay.setExtrusionStop(point, label)) this.invalidate();
  }
  setDatumPreview(datum: DatumView | null) {
    if (this.datumOverlay.setPreview(datum)) this.invalidate();
  }
  private originGroup = new THREE.Group();
  // port-part-adv: 3D Curves, Draft Analysis overlay, and Zebra/Curvature shading modes
  private curves3dGroup = new THREE.Group();
  private draftOverlayGroup = new THREE.Group();
  private evalShadingMode: EvalShadingMode = "none";
  private draftAnalysis: DraftAnalysisResult | null = null;
  private baseBodyMats = new WeakMap<THREE.Mesh, THREE.MeshStandardMaterial>();
  private zebraMaterial: THREE.ShaderMaterial | null = null;

  // Selection & hover visual meshes
  private readonly otherFaces = new OtherFaces();
  private hoverFaceMesh: THREE.Mesh;
  private selectedFaceMesh: THREE.Mesh;
  private selectedVertices: THREE.Points;
  private hoverVertex: THREE.Points;
  private sketchModelCenterMarker: THREE.Points;
  private sketchModelCenter: ViewportPick | null = null;
  private sketchModelCenterTimer?: ReturnType<typeof setTimeout>;
  private orbitPivotMesh: THREE.Mesh;
  private sketchSelectedLines: LineSegments2;
  private sketchHoverLines: LineSegments2;
  private sketchHoverPts: THREE.Points;
  private sketchSelectPts: THREE.Points;
  private sketchCenterHint: string | null = null;
  private projectionPicking = false;

  // Section view & stencil cap
  private sectionCfg: SectionViewConfig | null = null;
  private sectionClipPlane = new THREE.Plane(new THREE.Vector3(0, 0, -1), 0);
  private sectionCapMesh: THREE.Mesh;
  private sectionFrameLines: THREE.LineSegments;
  private sectionFrameMat: THREE.LineBasicMaterial;
  private sectionDragArrow: THREE.Group;
  private sectionDragArrowMat: THREE.MeshBasicMaterial;
  private sectionFrameCenter = new THREE.Vector3();
  private sectionFrameQuat = new THREE.Quaternion();
  private sectionFrameSize = 120;
  private sectionBaseNormal = new THREE.Vector3(0, 0, 1);
  private sectionFrameHovered = false;
  private sectionDrag: {
    startOffset: number;
    baseNormal: THREE.Vector3;
    grabPoint: THREE.Vector3;
    arrowOffsetFromCenter: THREE.Vector3;
    startAxisT: number | null;
    startPointer: { x: number; y: number };
    active: boolean;
    fromInterior: boolean;
    lastOffset: number;
  } | null = null;
  private sectionStencilGroup = new THREE.Group();

  // Feature ghost preview & Instant3D handle
  private surfaceControls?: SurfaceControls;
  private poleDrag:SurfacePoleDrag|null=null;
  private activeHandle: FeatureHandleSpec | null = null;
  private nextHandle?: FeatureHandleSpec | null;
  private previewDrawn?: () => void;
  private handleMeshes?: {
    shaft: THREE.Mesh<THREE.CylinderGeometry,THREE.MeshBasicMaterial>;
    cone: THREE.Mesh<THREE.ConeGeometry,THREE.MeshBasicMaterial>;
  };
  private draggingHandle: {
    spec: FeatureHandleSpec; startVal: number; startPointer: { x: number; y: number };
    moved: boolean; fastPreview?: boolean;
  } | null = null;

  // 3D Assembly layer, live component drag & explode triad gizmo
  private assemblyLayer: AssemblyViewportLayer;
  private studio?: ProceduralStudioEnvironmentHandle;
  private readonly reflection = () => {
    if (!this.renderer||this.rasterReason) return null;
    this.studio ??= createProceduralStudioEnvironment(this.renderer, {
      width: 256, height: 128, topColor: "#bcc8d5", horizonColor: "#8392a5", bottomColor: "#485365",
    });
    return this.studio.texture;
  };
  private assemblyDragEnabled = true;
  private lastDocType = "part";
  private lastAsmDocId = "";
  private lastAsmCompCount = 0;
  private compDrag: {
    compId: string;
    pickWorld: THREE.Vector3;
    dragPlane: THREE.Plane;
    startX: number;
    startY: number;
    active: boolean;
  } | null = null;
  private triadDrag: {
    compIds: string[];
    center: Vec3;
    axis: "x" | "y" | "z";
    dir: Vec3;
    startPointer: { x: number; y: number };
    lastDist: number;
  } | null = null;

  // Background gradient scene (skipped when native vibrancy/Acrylic provides translucent glass)
  private readonly macViewport: boolean;
  private readonly linuxViewport: boolean;
  private readonly softwareGL: boolean;
  private readonly nativeThemeEnabled: boolean;
  private nativeVibrancy: boolean;
  private nativeDark = false;
  private background: THREE.Mesh<THREE.PlaneGeometry, THREE.ShaderMaterial>;
  private bgMat: THREE.ShaderMaterial;
  private hemiLight!: THREE.HemisphereLight;
  private keyLight!: THREE.DirectionalLight;
  private fillLight!: THREE.DirectionalLight;
  private rimLight!: THREE.DirectionalLight;
  private gridMinorMat!: THREE.LineBasicMaterial;
  private gridMajorMat!: THREE.LineBasicMaterial;
  private originDotMat!: THREE.MeshBasicMaterial;
  private originAxisMats: THREE.LineBasicMaterial[] = [];

  // Triad
  private triadCanvas: HTMLCanvasElement | null = null;
  private triadHitZones: { axis: "x" | "y" | "z" | "iso"; x: number; y: number; r: number }[] = [];
  private triadHover: string | null = null;

  // Interaction state
  private navMode: "none" | "orbit" | "pan" | "zoom" | "roll" = "none";
  private orbitPivot = new THREE.Vector3();
  private boxDrag: { startX: number; startY: number; curX: number; curY: number; active: boolean; additive: boolean; zoomMode: boolean } | null = null;
  private rmbDrag: { startX: number; startY: number; curX: number; curY: number; active: boolean; hit: ViewportPick | null } | null = null;
  private cssW = 0;
  private cssH = 0;
  private pixelRatio = 0;
  private resizePending = false;
  private canvasRect: DOMRect | null = null;
  private canvasRectAt = 0;
  private lastCamTarget = new THREE.Vector3(NaN, NaN, NaN);
  private lastCamQuat = new THREE.Quaternion(NaN, NaN, NaN, NaN);
  private lastCamDist = NaN;
  private lastCamAspect = NaN;
  private readonly projScratch = new THREE.Vector3();
  private readonly camFwdScratch = new THREE.Vector3();
  private readonly camUpScratch = new THREE.Vector3();
  private pickFrame?: PickFrame;
  private readonly pickVecPt = new THREE.Vector3();
  private activePointer: number | null = null;
  private pendingPointerMove: PointerEvent | null = null;
  private lastHoverKey = "";
  private cachedCursorPick: { x: number; y: number; hit: PickResult | null } | null = null;
  private lastZoomAnchor: { x: number; y: number; at: number; world: THREE.Vector3 | null } | null = null;
  private dimDrag: { id: string; startX: number; startY: number; moved: boolean } | null = null;
  private zoomToAreaMode = false;
  private lastX = 0;
  private lastY = 0;
  private moved = 0;
  private lastMMBDownAt = 0;
  private lastMMBPos = { x: 0, y: 0 };
  private readonly wheel = new WheelNavigation();
  private disposePinch?: () => void;
  private pendingNavigation: NavigationDelta | null = null;
  private wheelHistoryAt = -Infinity;
  private dragHistory = false;
  private lastHoverPick: ViewportPick | null = null;
  private readonly hoverPreview = new HoverPreview<ViewportPick | null>(() => this.frames.requestInput());

  // Selection state mirrored in viewport
  private selectedItems: SelectionItem[] = [];
  private selectedSketchIds: string[] = [];
  private hoverSketchId: string | null = null;
  private hoverSketchPoint?: number;
  private selectedPlaneKeys = new Set<string>();
  private hoverPlaneKey: string | null = null;
  private bodyAppearances = new Map<string, { color?: string; opacity?: number; visible?: boolean }>();

  // Camera animation & view history
  private anim: CameraAnim | null = null;
  private viewName = "等轴测";
  private viewHistory: CameraPose[] = [];
  private activeSketchId: string | null = null;
  private snapshotHooks: ((snap: SnapshotEx) => void)[] = [];
  private silhouetteDirty = true;
  private readonly resizeObserver = new ResizeObserver(() => this.queueResize());
  private readonly resizeMotion = new NavigationMotion(() => this.invalidate());
  private readonly navigationStats = new NavigationStats();
  private wheelGesture: NavigationDelta["kind"] = "zoom";
  private completedGesture?: ReturnType<NavigationStats["finish"]>;
  private movingDrawCalls = 0;
  private movingAssembly?: { deferredAssemblyEdges: boolean; culledAssemblyCopies: number };
  // Test only. Simulate the same logical viewport and pixel workload on
  // hosted 1x displays, without changing user settings or the screen DPR.
  private probeBuffer?: "adaptive2x" | "fixed2x";

  private get adaptiveMotion() {
    return this.probeBuffer ? this.probeBuffer === "adaptive2x" : adaptiveNavigationEnabled();
  }
  private get adaptiveResolution() {
    return this.adaptiveMotion && (this.motion.moving || !!this.anim || this.resizeMotion.moving);
  }
  private readonly motionBlur = new MotionBlur();
  private readonly offSettings: () => void;
  private blurTimer?: number;
  private blurredFrames = 0;
  private displayLinked = false;
  private usedFallback = false;
  private readonly motion = new NavigationMotion(() => {
    this.completedGesture = this.navigationStats.finish();
    this.invalidate();
  });
  private readonly frames = new FrameQueue(now => {
    const report = this.previewDrawn;
    this.previewDrawn = undefined;
    if (!this.cpu && !this.rasterReason && (!this.renderer || this.renderer.getContext().isContextLost())) {
      // The property panel remains usable when no viewport is available.
      report?.();
      return;
    }
    const started = this.motion.moving ? performance.now() : 0;
    if (this.anim) this.stepAnim(now);
    this.updateCamera();
    if (this.nextHandle !== undefined) {
      this.activeHandle = this.nextHandle;
      this.buildHandleVisual(this.activeHandle);
    }
    this.syncDrawingBuffer(this.adaptiveResolution);
    const gesture = this.navMode === "none" ? this.wheelGesture : this.navMode;
    const moving = this.motion.moving && this.macViewport && viewControls().motionBlur;
    const blur = this.motionBlur.prepare(this.camera, this.snap?.revision, moving ? gesture : undefined);
    const assemblyFrame = this.render(this.constrainedMotion, blur, this.adaptiveMotion && (this.motion.moving || !!this.anim));
    if(!this.anim && this.canvas.hasAttribute("data-camera-transition")) delete this.canvas.dataset.cameraTransition;
    report?.();
    window.clearTimeout(this.blurTimer);
    if (blur) {
      this.blurredFrames++;
      // A held pointer can stop without a pointerup. Redraw the sharp pose.
      this.blurTimer = window.setTimeout(() => this.invalidate(), 80);
    }
    // The extra sharp redraw after input stops is not a movement sample.
    if (this.motion.moving && this.motionBlur.poseChanged) {
      this.movingAssembly = assemblyFrame;
      this.usedFallback ||= this.constrainedMotion;
      this.displayLinked = this.frames.displayLinked;
      const surface=this.navigationRaster?.active ? this.navigationRaster.surface : this.canvas;
      this.motionBackend=surface!==this.canvas || this.cpu ? "canvas2d" : "webgl2";
      this.navigationStats.record(now, surface.width, surface.height,
        gesture, performance.now()-started);
      if (this.probeBuffer) this.canvas.dispatchEvent(new Event("opensolid-test-painted"));
    } else if (!this.motion.moving && this.completedGesture && !this.anim) {
      // Publish after the high-resolution frame has been submitted. The
      // resize runs on the next RAF, not synchronously on pointerup.
      this.canvas.dataset.navigation = JSON.stringify({
        ...this.completedGesture, ...this.movingAssembly, idleWidth:this.canvas.width, idleHeight:this.canvas.height,
        displayLink:this.displayLinked, blurredFrames:this.blurredFrames,
        adaptive:this.adaptiveMotion, fallback:this.usedFallback, calls:this.movingDrawCalls, backend:this.motionBackend,
      });
      this.completedGesture = undefined;
    }
    if (!this.motion.moving) { this.usedFallback = false; this.blurredFrames = 0; this.movingAssembly = undefined; }
    this.drawTriad();
    this.bendOverlay?.position(p=>this.project(p),this.cssW,this.cssH,this.cachedObstacles??this.getScreenObstacles());
    if (this.anim) this.invalidate();
  }, () => {
    if (this.resizePending) this.resize(true);
    if (this.modelDock && this.snap?.assembly) {
      const radius = this.depthBounds.radius;
      this.assemblyLayer.flushStudy(this.depthBounds);
      if (radius !== this.depthBounds.radius) this.lastCamDist = NaN;
    }
    this.flushNavigation();
    this.flushPendingPointerMove();
    const preview = this.hoverPreview.take();
    if (preview && !this.motion.moving && !this.anim && !this.rasterReason) {
      this.lastHoverKey = preview.key;
      this.showHover(viewControls().highlight ? preview.value : null);
    }
  });

  constructor(canvas: HTMLCanvasElement, overlay: HTMLElement, host: ViewportHost, restartSoftware?: () => Promise<void>) {
    this.canvas = canvas;
    this.overlay = overlay;
    this.host = host;

    this.camera = createCamera(1);
    this.camera.up.set(0, 1, 0);

    const plat = document.documentElement.dataset.platform;
    this.macViewport = plat === "darwin";
    this.linuxViewport = plat === "linux";
    this.nativeThemeEnabled = plat === "darwin" || plat === "win32";
    this.nativeVibrancy =
      (plat === "darwin" &&
        !document.documentElement.classList.contains("mac-reduce-transparency") &&
        document.documentElement.dataset.macVibrancy !== "none") ||
      (plat === "win32" && document.documentElement.dataset.winBackdrop !== "none");
    this.nativeDark = this.nativeThemeEnabled && (
      document.documentElement.dataset.theme === "dark" ||
      !!window.matchMedia?.("(prefers-color-scheme: dark)").matches
    );

    const message = document.createElement("div");
    message.className = "viewport-failure";
    message.setAttribute("role", "alert");
    const unavailable = (reason: string, status: string) => {
      canvas.dataset.renderer = status;
      message.textContent = reason;
      if (!message.isConnected) canvas.parentElement?.appendChild(message);
    };
    const software = new URLSearchParams(location.search).get("graphics") === "software";
    // Windows normally lets WebView2 pick a GPU. A real SwiftShader or
    // WARP context needs the same motion budget as llvmpipe on Linux.
    const adaptiveGL = this.linuxViewport || plat === "win32";
    const singleSample = adaptiveGL && !software &&
      singleSampleSoftware(window.devicePixelRatio, softwareSampling());
    const options: WebGLContextAttributes = {
      antialias: !software && !singleSample, alpha: this.nativeThemeEnabled, premultipliedAlpha: true,
      stencil: true, powerPreference: software ? "default" : "high-performance",
    };
    let renderer: THREE.WebGLRenderer | null = null;
    try {
      let context = canvas.getContext("webgl2", options);
      if (!context && adaptiveGL && !software) {
        options.antialias = false;
        options.powerPreference = "default";
        context = canvas.getContext("webgl2", options);
      }
      if (context) {
        renderer = new THREE.WebGLRenderer({ canvas, context, ...options });
        canvas.dataset.webglProfile = software ? "software" : options.antialias ? "standard" :
          singleSample ? "single-sample" : "compatibility";
      }
    } catch (error) {
      console.warn("openSolid WebGL initialization failed", error);
    }
    this.renderer = renderer;
    this.softwareGL = adaptiveGL && !!renderer && (software || softwareRasterizer(renderer.getContext() as WebGL2RenderingContext));
    let ctx:CanvasRenderingContext2D|null=null;
    if (!renderer && this.linuxViewport) {
      try { ctx=canvas.getContext("2d",{willReadFrequently:true}); }
      catch { /* A partially initialized GL context may own the canvas. */ }
      if (!ctx) this.useRasterBackup("WebGL 初始化失败");
    }
    canvas.parentElement?.classList.toggle("software-viewport",!!ctx || this.softwareGL || !!this.rasterReason);
    if (ctx) {
      this.cpu = new CPUViewport(ctx, message);
    } else if (!renderer && !this.rasterReason) {
      unavailable(software
        ? "软件渲染未能启动。请更新 Microsoft Edge WebView2 和显卡驱动后重试。"
        : "三维视口未能启动。请检查系统 WebView 和 WebGL 2 图形支持。", "unavailable");
      if (plat === "win32" && !software && restartSoftware) {
        const button = document.createElement("button");
        button.type = "button";
        button.textContent = "使用软件渲染重启";
        const status = document.createElement("div");
        status.setAttribute("aria-live", "polite");
        message.append(button, status);
        button.onclick = async () => {
          button.disabled = true;
          status.textContent = "正在重启…";
          try {
            await restartSoftware();
          } catch (error) {
            status.textContent = String(error);
          } finally {
            button.disabled = false;
          }
        };
      }
    }
    if (renderer && this.nativeVibrancy) {
      renderer.setClearColor(0x000000, 0);
      this.scene.background = null;
    }
    if (renderer) {
      const lost=(event:Event)=>{
        event.preventDefault();
        if(this.linuxViewport && this.useRasterBackup("等待图形设备恢复")) {
          this.frames.request(true);
        } else unavailable("图形设备连接中断，正在等待视口恢复。", "lost");
      };
      const restored=()=>{
        message.remove();
        this.rasterReason="";
        this.navigationRaster?.interrupted(false);
        canvas.parentElement?.classList.toggle("software-viewport",this.softwareGL);
        this.projections?.dispose();
        this.projections=undefined;
        this.studio?.dispose();
        this.studio = undefined;
        this.applyStyle();
        this.keyLight.shadow.needsUpdate = true;
        this.frames.request(true);
      };
      canvas.addEventListener("webglcontextlost",lost);
      canvas.addEventListener("webglcontextrestored",restored);
      this.releaseContextListeners=()=>{
        canvas.removeEventListener("webglcontextlost",lost);
        canvas.removeEventListener("webglcontextrestored",restored);
      };
      renderer.autoClear = false;
      renderer.outputColorSpace = THREE.SRGBColorSpace;
      renderer.shadowMap.enabled = true;
      if (this.macViewport && viewControls().motionBlur) this.motionBlur.warmup(renderer);
    }
    this.offSettings = onAppSettingsChange(() => {
      this.clearHover();
      if (this.triadCanvas) this.triadCanvas.hidden = !viewControls().triad;
      if (!viewControls().animate) this.finishCameraAnimation();
      if (!viewControls().motionBlur) this.motionBlur.releaseTarget();
      if ((this.camera instanceof THREE.PerspectiveCamera) !== viewControls().perspective) {
        this.camera = createCamera(this.cameraAspect());
        this.lastCamDist = NaN;
        this.cachedCursorPick = null;
        this.lastZoomAnchor = null;
        this.updateCamera();
        this.clearHover();
      }
      this.dimLabelSizesDirty = true;
      this.planeLabelSizes.clear();
      this.pmi.invalidateSizes();
      this.triadDirty = true;
      this.drawTriad();
      this.invalidate();
    });
    document.fonts?.ready.then(() => {
      this.dimLabelSizesDirty = true;
      this.planeLabelSizes.clear();
      this.pmi.invalidateSizes();
      this.triadDirty = true;
      this.drawTriad();
      this.invalidate();
    });

    // Background vertical studio gradient quad
    this.bgMat = new THREE.ShaderMaterial({
      depthTest: false,
      depthWrite: false,
      uniforms: {
        uTop: { value: new THREE.Color(SCENE_THEMES.studio.top) },
        uBottom: { value: new THREE.Color(SCENE_THEMES.studio.bottom) },
      },
      vertexShader: `varying vec2 vUv; void main() { vUv = uv; gl_Position = vec4(position.xy, 0.0, 1.0); }`,
      fragmentShader: `uniform vec3 uTop; uniform vec3 uBottom; varying vec2 vUv; void main() { gl_FragColor = vec4(mix(uBottom, uTop, smoothstep(0.0, 1.0, vUv.y)), 1.0); }`,
    });
    // Transmission samples the opaque pass of this scene. A separate
    // background scene leaves black pixels behind an isolated glass part.
    this.background = new THREE.Mesh(new THREE.PlaneGeometry(2, 2), this.bgMat);
    this.background.frustumCulled = false;
    this.background.renderOrder = -Infinity;
    this.scene.add(this.background);

    this.assemblyLayer = new AssemblyViewportLayer(this.resolution, this.reflection,
      // The CPU renderer reads the transform arrays directly. Keep the
      // normal bounded batch size even when WebGL exposes no uniforms.
      new AssemblyBatches(renderer?.capabilities.maxVertexUniforms, undefined, this.softwareGL));

    this.scene.add(
      this.pendingBounds.lines,
      this.hiddenPreview.root,
      this.bodies,
      this.edges,
      this.curves3dGroup, // port-part-adv
      this.draftOverlayGroup, // port-part-adv
      this.assemblyLayer.root,
      this.sectionStencilGroup,
      this.sectionGroup,
      this.sketchGroup,
      this.helpers,
      this.previewGroup,
      this.handleGroup,
      this.overlayGroup,
    );

    // 3-point CAD studio lighting
    this.hemiLight = new THREE.HemisphereLight("#ffffff", "#74818e", 1.85);
    this.scene.add(this.hemiLight);
    this.keyLight = new THREE.DirectionalLight("#ffffff", 1.75);
    this.keyLight.position.set(1.1, 1.6, 1.4).multiplyScalar(150);
    this.scene.add(this.keyLight, this.keyLight.target);
    // Model-space shadows give recessed faces and surfaces behind a bore a
    // depth cue without painting over the background or changing picking.
    const shadow = this.keyLight.shadow;
    shadow.autoUpdate = false;
    shadow.mapSize.set(2048, 2048);
    shadow.radius = 2;
    shadow.bias = -0.00015;
    this.fillLight = new THREE.DirectionalLight("#dbe8f8", 0.95);
    this.fillLight.position.set(-1.3, 0.6, 0.9).multiplyScalar(150);
    this.scene.add(this.fillLight);
    this.rimLight = new THREE.DirectionalLight("#eef4ff", 0.55);
    this.rimLight.position.set(0.2, -1.0, -1.2).multiplyScalar(150);
    this.scene.add(this.rimLight);

    // Overlay DOM layers
    this.planeLayer = this.makeOverlayLayer("vp-planes");
    this.dimLayer = this.makeOverlayLayer("vp-dims");
    this.relLayer = this.makeOverlayLayer("vp-rels");
    this.marqueeEl = document.createElement("div");
    this.marqueeEl.style.cssText = "position:absolute;display:none;pointer-events:none;box-sizing:border-box;z-index:8";
    this.cursorBadgeEl = document.createElement("div");
    this.cursorBadgeEl.className = "vp-cursor-badge";
    this.cursorBadgeEl.style.cssText =
      "position:absolute;display:none;pointer-events:none;z-index:10;background:#fffbe6;border:1px solid #d4a615;color:#2b2b2b;" +
      "border-radius:3px;padding:1px 5px;font-size:10.5px;font-weight:600;box-shadow:0 1px 4px rgba(0,0,0,.18);width:max-content;max-width:calc(100% - 12px);overflow-wrap:anywhere";
    this.handleCalloutEl = document.createElement("div");
    this.handleCalloutEl.className="vp-handle-value";
    this.handleCalloutEl.style.cssText =
      "position:absolute;display:none;pointer-events:none;z-index:10;background:#1f74d1;color:#fff;border-radius:3px;" +
      "padding:2px 6px;font-size:11px;font-weight:600;box-shadow:0 2px 6px rgba(0,0,0,.22);white-space:nowrap;transform:translate(12px,-50%)";
    this.overlay.append(this.planeLayer, this.dimLayer, this.relLayer, this.marqueeEl, this.cursorBadgeEl, this.handleCalloutEl);

    this.grid = this.buildGrid(400, 10);
    this.helpers.add(this.grid);
    this.grid.visible = false;

    // Face highlight meshes (orange hover vs blue selection; `highlight` kept as alias to hoverFaceMesh)
    this.hoverFaceMesh = new THREE.Mesh(
      new THREE.BufferGeometry(),
      new THREE.MeshBasicMaterial({
        color: COLOR_HOVER, transparent: true, opacity: 0.34, side: THREE.DoubleSide,
        depthTest: true, depthWrite: false, polygonOffset: true, polygonOffsetFactor: -2, polygonOffsetUnits: -2,
      }),
    );
    this.hoverFaceMesh.renderOrder = 6;
    this.hoverFaceMesh.visible = false;
    this.highlight = this.hoverFaceMesh;
    this.scene.add(this.hoverFaceMesh);

    this.selectedFaceMesh = new THREE.Mesh(
      new THREE.BufferGeometry(),
      new THREE.MeshBasicMaterial({
        color: COLOR_SELECT, transparent: true, opacity: 0.38, side: THREE.DoubleSide,
        depthTest: true, depthWrite: false, polygonOffset: true, polygonOffsetFactor: -2, polygonOffsetUnits: -2,
      }),
    );
    this.selectedFaceMesh.renderOrder = 5;
    this.selectedFaceMesh.visible = false;
    this.scene.add(this.selectedFaceMesh);

    // Thick edge highlight overlays
    this.selectedEdges = new LineSegments2(
      new LineSegmentsGeometry(),
      new LineMaterial({ color: COLOR_SELECT, linewidth: 3, depthTest: false, transparent: true, opacity: 0.96, resolution: this.resolution }),
    );
    this.selectedEdges.renderOrder = 10;
    this.selectedEdges.frustumCulled = false;
    this.selectedEdges.visible = false;
    this.scene.add(this.selectedEdges);

    this.hoverEdge = new LineSegments2(
      new LineSegmentsGeometry(),
      new LineMaterial({ color: COLOR_HOVER, linewidth: 3.5, depthTest: false, transparent: true, opacity: 0.98, resolution: this.resolution }),
    );
    this.hoverEdge.renderOrder = 11;
    this.hoverEdge.frustumCulled = false;
    this.hoverEdge.visible = false;
    this.scene.add(this.hoverEdge);

    // Vertex overlays
    this.selectedVertices = new THREE.Points(
      new THREE.BufferGeometry(),
      new THREE.PointsMaterial({ color: COLOR_SELECT, size: 9, sizeAttenuation: false, depthTest: false }),
    );
    this.selectedVertices.renderOrder = 12;
    this.selectedVertices.visible = false;
    this.scene.add(this.selectedVertices);

    this.hoverVertex = new THREE.Points(
      new THREE.BufferGeometry(),
      new THREE.PointsMaterial({ color: COLOR_HOVER, size: 10, sizeAttenuation: false, depthTest: false }),
    );
    this.hoverVertex.renderOrder = 13;
    this.hoverVertex.visible = false;
    this.scene.add(this.hoverVertex);
    this.sketchModelCenterMarker = new THREE.Points(new THREE.BufferGeometry(), this.hoverVertex.material);
    this.sketchModelCenterMarker.renderOrder = 13;
    this.sketchModelCenterMarker.frustumCulled = false;
    this.sketchModelCenterMarker.visible = false;
    this.scene.add(this.sketchModelCenterMarker);

    // Sketch entity selection & hover overlays
    this.sketchSelectedLines = new LineSegments2(
      new LineSegmentsGeometry(),
      new LineMaterial({ color: COLOR_SKETCH_SELECT, linewidth: 3.2, depthTest: false, transparent: true, opacity: 0.98, resolution: this.resolution }),
    );
    this.sketchSelectedLines.renderOrder = 14;
    this.sketchSelectedLines.frustumCulled = false;
    this.sketchSelectedLines.visible = false;
    this.scene.add(this.sketchSelectedLines);

    this.sketchHoverLines = new LineSegments2(
      new LineSegmentsGeometry(),
      new LineMaterial({ color: COLOR_HOVER, linewidth: 3.4, depthTest: false, transparent: true, opacity: 0.98, resolution: this.resolution }),
    );
    this.sketchHoverLines.renderOrder = 15;
    this.sketchHoverLines.frustumCulled = false;
    this.sketchHoverLines.visible = false;
    this.scene.add(this.sketchHoverLines);

    this.sketchSelectPts = new THREE.Points(
      new THREE.BufferGeometry(),
      new THREE.PointsMaterial({ color: COLOR_SKETCH_SELECT, size: 9, sizeAttenuation: false, depthTest: false, depthWrite: false, transparent: true }),
    );
    this.sketchSelectPts.renderOrder = 16;
    this.sketchSelectPts.visible = false;
    this.scene.add(this.sketchSelectPts);

    this.sketchHoverPts = new THREE.Points(
      new THREE.BufferGeometry(),
      new THREE.PointsMaterial({ color: COLOR_HOVER, size: 10, sizeAttenuation: false, depthTest: false, depthWrite: false, transparent: true }),
    );
    this.sketchHoverPts.renderOrder = 17;
    this.sketchHoverPts.visible = false;
    this.scene.add(this.sketchHoverPts);

    // Transient orbit pivot marker
    this.orbitPivotMesh = new THREE.Mesh(
      new THREE.SphereGeometry(2.2, 14, 10),
      new THREE.MeshBasicMaterial({ color: "#d6328a", depthTest: false, transparent: true, opacity: 0.85 }),
    );
    this.orbitPivotMesh.renderOrder = 20;
    this.orbitPivotMesh.visible = false;
    this.scene.add(this.orbitPivotMesh);

    // Section stencil cap plane + visual frame
    this.sectionCapMesh = new THREE.Mesh(
      new THREE.PlaneGeometry(1, 1),
      new THREE.MeshStandardMaterial({
        color: "#cfa95b", roughness: 0.65, metalness: 0.1,
        polygonOffset: true, polygonOffsetFactor: 0, polygonOffsetUnits: -1,
        stencilWrite: true, stencilRef: 0, stencilFunc: THREE.NotEqualStencilFunc,
        stencilFail: THREE.ReplaceStencilOp, stencilZFail: THREE.ReplaceStencilOp, stencilZPass: THREE.ReplaceStencilOp,
        side: THREE.DoubleSide,
      }),
    );
    this.sectionCapMesh.renderOrder = 2;
    this.sectionCapMesh.visible = false;
    this.sectionGroup.add(this.sectionCapMesh);

    const frameGeo = new THREE.EdgesGeometry(new THREE.PlaneGeometry(1, 1));
    this.sectionFrameMat = new THREE.LineBasicMaterial({ color: "#2b7cff", transparent: true, opacity: 0.72 });
    this.sectionFrameLines = new THREE.LineSegments(frameGeo, this.sectionFrameMat);
    this.sectionFrameLines.visible = false;
    this.sectionGroup.add(this.sectionFrameLines);

    // Compact hover/drag-only bidirectional arrow on the section frame edge (hidden while idle so it never blocks the view)
    this.sectionDragArrowMat = new THREE.MeshBasicMaterial({
      color: "#1f74d1",
      depthTest: false,
      transparent: true,
      opacity: 0.86,
    });
    this.sectionDragArrow = new THREE.Group();
    const secShaftGeo = new THREE.CylinderGeometry(0.055, 0.055, 0.72, 10);
    secShaftGeo.rotateX(Math.PI / 2);
    const secShaft = new THREE.Mesh(secShaftGeo, this.sectionDragArrowMat);
    secShaft.renderOrder = 22;
    const secConePosGeo = new THREE.ConeGeometry(0.17, 0.34, 12);
    secConePosGeo.rotateX(Math.PI / 2);
    const secConePos = new THREE.Mesh(secConePosGeo, this.sectionDragArrowMat);
    secConePos.position.set(0, 0, 0.5);
    secConePos.renderOrder = 22;
    const secConeNegGeo = new THREE.ConeGeometry(0.17, 0.34, 12);
    secConeNegGeo.rotateX(-Math.PI / 2);
    const secConeNeg = new THREE.Mesh(secConeNegGeo, this.sectionDragArrowMat);
    secConeNeg.position.set(0, 0, -0.5);
    secConeNeg.renderOrder = 22;
    this.sectionDragArrow.add(secShaft, secConePos, secConeNeg);
    this.sectionDragArrow.visible = false;
    this.sectionGroup.add(this.sectionDragArrow);

    this.buildStandardPlanes();
    this.buildOrigin();
    this.syncCanvasBackground();
    if (this.nativeThemeEnabled) {
      this.applyNativeAppearance();
    }
    this.setStandardView("iso", false);
    this.attach(canvas);
    this.resize();
    this.fit("all", false);

    this.resizeObserver.observe(canvas.parentElement!);
    document.addEventListener("visibilitychange", this.onVisibilityChange);
    window.addEventListener("scroll", this.invalidateCanvasRect, { passive: true, capture: true });
    window.addEventListener("resize", this.queueResize, { passive: true });
  }

  private readonly onVisibilityChange = () => {
    if (document.hidden) {
      this.motion.end();
      this.resizeMotion.end();
    } else {
      this.queueResize();
      this.frames.request(true);
    }
  };

  private readonly queueResize = () => {
    this.canvasRect = null;
    this.resizePending = true;
    this.frames.requestInput();
  };

  private readonly invalidateCanvasRect = () => {
    this.canvasRect = null;
  };

  private getCanvasSize(): { w: number; h: number } {
    if (this.cssW > 0 && this.cssH > 0) {
      return { w: this.cssW, h: this.cssH };
    }
    const w = this.canvas.clientWidth || 1;
    const h = this.canvas.clientHeight || 1;
    if (w > 1 && h > 1) {
      this.cssW = w;
      this.cssH = h;
    }
    return { w, h };
  }

  private getCanvasRect(): DOMRect {
    const now = performance.now();
    if (!this.canvasRect || now - this.canvasRectAt > 250) {
      this.canvasRect = this.canvas.getBoundingClientRect();
      this.canvasRectAt = now;
    }
    return this.canvasRect;
  }

  private makeOverlayLayer(cls: string): HTMLDivElement {
    const el = document.createElement("div");
    el.className = cls;
    el.style.cssText = "position:absolute;inset:0;pointer-events:none;overflow:hidden";
    return el;
  }

  setTriadCanvas(canvas: HTMLCanvasElement) {
    this.triadCanvas = canvas;
    canvas.hidden = !viewControls().triad;
    canvas.style.pointerEvents = "auto";
    canvas.style.cursor = "pointer";
    canvas.addEventListener("pointermove", (e) => {
      const rect = canvas.getBoundingClientRect();
      const hit = this.hitTestTriad(e.clientX - rect.left, e.clientY - rect.top);
      const next = hit?.axis ?? null;
      if (next !== this.triadHover) {
        this.triadHover = next;
        this.triadDirty = true;
        canvas.title = next === "iso" ? "等轴测 (Ctrl+7)" : next ? `正视 ${next.toUpperCase()} 轴 (Shift 反向)` : "";
        this.drawTriad();
      }
    });
    canvas.addEventListener("pointerleave", () => {
      if (this.triadHover !== null) {
        this.triadHover = null;
        this.triadDirty = true;
        this.drawTriad();
      }
    });
    canvas.addEventListener("pointerdown", (e) => {
      e.stopPropagation();
      if (e.button !== 0) return;
      const rect = canvas.getBoundingClientRect();
      const hit = this.hitTestTriad(e.clientX - rect.left, e.clientY - rect.top);
      if (!hit) return;
      if (hit.axis === "iso") {
        this.setStandardView("iso");
        this.host.onTriadClick?.("iso", this.viewName);
        return;
      }
      const flip = e.shiftKey;
      const viewMap: Record<"x" | "y" | "z", [StandardView, StandardView]> = {
        x: sideView() === "left" ? ["left","right"] : ["right","left"],
        y: ["top", "bottom"],
        z: ["front", "back"],
      };
      const targetView = flip ? viewMap[hit.axis][1] : viewMap[hit.axis][0];
      this.setStandardView(targetView);
      const negative = hit.axis === "x" ? targetView === "left" : flip;
      const axisArg = negative ? (`-${hit.axis}` as "-x" | "-y" | "-z") : hit.axis;
      this.host.onTriadClick?.(axisArg, this.viewName);
    });
    this.drawTriad();
  }

  invalidate() {
    this.frames.request();
  }

  private useRasterBackup(reason:string) {
    this.navigationRaster??=NavigationRaster.create(this.canvas);
    if(!this.navigationRaster) return false;
    this.rasterReason=reason;
    this.navigationRaster.interrupted(true);
    this.canvas.parentElement?.classList.add("software-viewport");
    return true;
  }

  dispose() {
    clearTimeout(this.sketchModelCenterTimer);
    this.sketchModelCenterMarker.geometry.dispose();
    this.hoverPreview.cancel();
    this.releaseContextListeners?.();
    this.navigationRaster?.dispose();
    window.removeEventListener("blur", this.cancelInteraction);
    this.pendingPointerMove = null;
    this.disposePinch?.();
    this.frames.dispose();
    this.motion.end();
    this.resizeMotion.end();
    this.resizeObserver.disconnect();
    document.removeEventListener("visibilitychange", this.onVisibilityChange);
    window.removeEventListener("scroll", this.invalidateCanvasRect, true);
    window.removeEventListener("resize", this.queueResize);
    window.clearTimeout(this.blurTimer);
    this.offSettings();
    this.keyLight.shadow.dispose();
    this.motionBlur.dispose();
    this.pendingBounds.lines.geometry.dispose();
    this.pendingBounds.lines.material.dispose();
    this.hiddenPreview.dispose();
    this.clearBodies();
    this.assemblyLayer.dispose();
    this.projections?.dispose();
    if (this.handleMeshes) {
      const {shaft,cone}=this.handleMeshes;
      shaft.geometry.dispose();
      cone.geometry.dispose();
      shaft.material.dispose();
    }
    this.studio?.dispose();
    this.background.geometry.dispose();
    this.bgMat.dispose();
    this.zebraMaterial?.dispose();
    this.renderer?.dispose();
  }

  private isAssemblyMode(): boolean {
    return this.snap?.docType === "assembly";
  }

  setAssemblyDragEnabled(enabled: boolean): void {
    this.assemblyDragEnabled = enabled;
    if (!enabled) this.cancelComponentDrag();
  }

  cancelComponentDrag(): boolean {
    if (!this.compDrag) return false;
    this.cancelInteraction();
    return true;
  }

  highlightComponents(compIds: string[]): void {
    this.assemblyLayer.highlightComponents(compIds);
    this.invalidate();
  }

  highlightInterferencePair(pairIndex: number | null): void {
    this.assemblyLayer.highlightInterferencePair(pairIndex);
    this.invalidate();
  }

  openStudyDock(dock: HTMLElement) {
    return this.openModelDock(dock,()=>this.endStudyPreview());
  }

  // The temporary workspace reserves canvas space and owns its view
  // history. Redrawing a preview must not modify the saved camera.
  private openModelDock(dock: HTMLElement, clear:()=>void) {
    this.flushNavigation();
    this.finishCameraAnimation();
    const target = this.target.clone(), quat = this.quat.clone(), distance = this.distance;
    const viewName = this.viewName, history = this.viewHistory;
    const parent = this.canvas.parentElement!;
    this.modelDock = dock;
    parent.append(dock);
    parent.classList.add("with-motion");
    this.resizeObserver.observe(dock);
    this.viewHistory = [];
    this.resize();
    this.fit("all", false);
    this.viewHistory = [];
    return () => {
      if (this.modelDock !== dock) return;
      this.flushNavigation();
      this.anim = null;
      clear();
      this.resizeObserver.unobserve(dock);
      this.modelDock = undefined;
      dock.remove();
      parent.classList.remove("with-motion");
      parent.style.removeProperty("--motion-height");
      this.viewHistory = history;
      this.target.copy(target);
      this.quat.copy(quat);
      this.distance = distance;
      this.setViewName(viewName);
      this.resize();
    };
  }

  previewStudy(preview: MotionPreview, frame: number, moving: boolean) {
    if (!this.snap?.assembly || this.snap.docId !== preview.docId ||
        this.snap.revision !== preview.revision || this.snap.bodyRev !== preview.bodyRev) {
      throw new Error("装配已更改，请重新计算运动研究");
    }
    if (!this.pendingBounds.bounds.isEmpty()) throw new Error("装配几何仍在载入，请稍后重试");
    this.assemblyLayer.stageStudy(preview,frame);
    if (moving && (this.linuxViewport || this.softwareGL) && this.adaptiveMotion) this.motion.moved(performance.now(), true);
    this.frames.request(true);
  }

  endStudyPreview() {
    if (this.snap?.assembly) {
      this.assemblyLayer.endStudy(this.snap.assembly);
      this.refreshDepthBounds();
    }
    this.invalidate();
  }

  previewComponentDrag(frame: ComponentDragFrame): boolean {
    if (!frame.placements || !this.snap?.assembly || this.snap.docId !== frame.docId ||
        this.snap.bodyRev !== frame.bodyRev || this.snap.revision !== frame.revision ||
        !this.pendingBounds.bounds.isEmpty()) return false;
    const radius = this.depthBounds.radius;
    if (!this.assemblyLayer.previewPlacements(frame.placements, this.depthBounds)) return false;
    this.hasDragPreview = true;
    if (radius !== this.depthBounds.radius) this.lastCamDist = NaN;
    this.frames.request(true);
    return true;
  }

  previewTranslation(id: string, pos: Vec3) {
    const radius = this.depthBounds.radius;
    this.assemblyLayer.previewTranslation(id, pos, this.depthBounds);
    if (this.depthBounds.radius !== radius) this.lastCamDist = NaN;
    this.frames.request(true);
  }

  endTranslation() {
    if (this.assemblyLayer.endTranslation()) {
      this.refreshDepthBounds();
      this.frames.request(true);
    }
  }

  setAssemblySection(result: AssemblySectionViewResult | null): void {
    this.assemblyLayer.setAssemblySection(result);
    this.invalidate();
  }

  setExplodeTriad(compIds: string[], center: Vec3 | null): void {
    this.assemblyLayer.setExplodeTriad(compIds, center, this.distance);
    if (!center || compIds.length === 0) {
      this.triadDrag = null;
      this.handleCalloutEl.style.display = "none";
    }
    this.invalidate();
  }

  getViewName(): string {
    return this.viewName;
  }

  canPreviousView(): boolean {
    return this.viewHistory.length > 0;
  }

  visibilityRay(clientX = this.lastX, clientY = this.lastY) {
    if (this.activePointer != null || this.navMode !== "none" || this.compDrag || this.hasDragPreview ||
        this.draggingHandle || this.anim || document.elementFromPoint(clientX, clientY) !== this.canvas ||
        !this.canvas.matches(":hover")) return null;
    this.flushNavigation();
    this.updateCamera();
    const rect = this.getCanvasRect();
    this.raycaster.setFromCamera(this.toNDC(clientX - rect.left, clientY - rect.top), this.camera);
    const { origin, direction } = this.raycaster.ray;
    return {
      origin: { x: origin.x, y: origin.y, z: origin.z },
      direction: { x: direction.x, y: direction.y, z: direction.z },
    };
  }

  private *hiddenMeshes() {
    if (this.snap?.assembly) {
      yield* this.assemblyLayer.hiddenMeshes();
      return;
    }
    for (const body of this.bodyCache) {
      if (body.hidden || this.visibility.hiddenIds.has(body.id)) yield body.mesh;
    }
  }

  previewHidden(enabled: boolean) {
    if (enabled && this.snap) {
      const shown = this.hiddenPreview.show(this.snap, this.hiddenMeshes());
      if (shown) this.clearHover();
      this.invalidate();
      return shown;
    }
    if (this.hiddenPreview.root.visible) {
      this.hiddenPreview.hide();
      this.invalidate();
    }
    return false;
  }

  private refreshHiddenPreview() {
    if (this.hiddenPreview.root.visible && this.snap) {
      this.hiddenPreview.show(this.snap, this.hiddenMeshes());
    }
  }

  getLastPointer() {
    // S, D and Space can arrive before the next hover/picking frame.
    return {clientX:this.lastX, clientY:this.lastY};
  }

  setSelectionFilter(filter: SelectionFilter) {
    if (this.selectionFilter !== filter) this.clearHover();
    this.selectionFilter = filter;
  }

  clearFilterHover() {
    this.clearHover();
    this.host.onHoverChange?.(null);
  }

  setBoxSelectionEnabled(enabled: boolean) {
    this.boxSelectionEnabled = enabled;
  }

  setZoomToAreaMode(active: boolean) {
    this.zoomToAreaMode = active;
    this.canvas.style.cursor = active ? "zoom-in" : "";
  }

  // WebView2 can clear an Acrylic surface to transparent black. Draw the
  // selected scene behind that surface, including during software navigation.
  // This avoids an extra full-screen shader pass and makes scene changes
  // visible independently of the Windows desktop behind the window.
  private syncCanvasBackground() {
    if (!this.cpu && (this.macViewport || !this.nativeVibrancy)) {
      this.canvas.style.background = "";
      return;
    }
    const theme = SCENE_THEMES[resolveSceneThemeKey(this.scenePreset)];
    this.canvas.style.background = `linear-gradient(${theme.top}, ${theme.bottom})`;
  }

  setScenePreset(preset: ScenePreset) {
    this.scenePreset = preset;
    const theme = SCENE_THEMES[resolveSceneThemeKey(preset)];
    this.bgMat.uniforms.uTop!.value.set(theme.top);
    this.bgMat.uniforms.uBottom!.value.set(theme.bottom);
    this.syncCanvasBackground();
    if (this.nativeVibrancy) {
      this.scene.background = null;
      this.renderer?.setClearColor(0x000000, 0);
    }
    this.applyStyle();
    this.invalidate();
  }

  /**
   * Adapts the native macOS/Windows 3D canvas (lighting, datum planes,
   * grid, origin, body/edge contrast, sketch colors, triad) to Light or Dark mode.
   */
  setNativeAppearance(theme: "light" | "dark") {
    if (!this.nativeThemeEnabled) return;
    this.nativeDark = theme === "dark";
    this.applyNativeAppearance();
  }

  /** Alias for setNativeAppearance kept for callers using the macOS helper name. */
  setMacAppearance(theme: "light" | "dark") {
    this.setNativeAppearance(theme);
  }

  /**
   * Toggles translucent WebGL canvas clearing (used on macOS vibrancy and
   * Windows 11 22H2+ Acrylic; disabled on Windows 10 or Reduce Transparency).
   */
  setNativeVibrancy(enabled: boolean) {
    if (!this.nativeThemeEnabled) return;
    if (this.nativeVibrancy === enabled) return;
    this.nativeVibrancy = enabled;
    this.syncCanvasBackground();
    if (enabled) {
      this.scene.background = null;
      this.renderer?.setClearColor(0x000000, 0);
    } else {
      this.renderer?.setClearColor(0x000000, 1);
    }
    this.applyStyle();
    this.drawTriad();
    this.invalidate();
  }

  private isNativeDark(): boolean {
    return this.nativeThemeEnabled && this.nativeDark;
  }

  private applyNativeAppearance() {
    if (!this.nativeThemeEnabled) return;
    const dark = this.nativeDark;
    if (this.nativeVibrancy) {
      this.scene.background = null;
      this.renderer?.setClearColor(0x000000, 0);
    }

    // 1. Lighting tuned for translucent frosted glass in Light vs Dark mode
    if (dark) {
      this.hemiLight.color.set("#eef4ff");
      this.hemiLight.groundColor.set("#3b4656");
      this.hemiLight.intensity = 1.65;
      this.keyLight.color.set("#ffffff");
      this.keyLight.intensity = 1.95;
      this.fillLight.color.set("#a8c7ea");
      this.fillLight.intensity = 1.05;
      this.rimLight.color.set("#c7ddff");
      this.rimLight.intensity = 0.95;
    } else {
      this.hemiLight.color.set("#ffffff");
      this.hemiLight.groundColor.set("#6c7a89");
      this.hemiLight.intensity = 1.85;
      this.keyLight.color.set("#ffffff");
      this.keyLight.intensity = 1.8;
      this.fillLight.color.set("#dbe8f8");
      this.fillLight.intensity = 0.95;
      this.rimLight.color.set("#eef4ff");
      this.rimLight.intensity = 0.6;
    }

    // 2. Sketch grid lines
    if (this.gridMinorMat && this.gridMajorMat) {
      if (dark) {
        this.gridMinorMat.color.set("#8fa4bc");
        this.gridMinorMat.opacity = 0.26;
        this.gridMajorMat.color.set("#b4c8de");
        this.gridMajorMat.opacity = 0.48;
      } else {
        this.gridMinorMat.color.set("#6e8296");
        this.gridMinorMat.opacity = 0.32;
        this.gridMajorMat.color.set("#4c637a");
        this.gridMajorMat.opacity = 0.55;
      }
    }

    // 3. Origin axes & center dot
    const axisColors = dark
      ? ["#ff6355", "#46d164", "#589dff"]
      : ["#d0432d", "#2d8a40", "#2460c4"];
    for (let i = 0; i < this.originAxisMats.length; i++) {
      const m = this.originAxisMats[i];
      if (!m) continue;
      m.color.set(axisColors[i] ?? AXIS_COLORS.x);
      m.opacity = dark ? 0.95 : 0.92;
    }
    if (this.originDotMat) {
      this.originDotMat.color.set(dark ? "#e4eaf2" : "#232930");
    }

    // 4. Datum planes, bodies/edges, sketches & triad
    this.syncPlaneAndAxisVisibility();
    this.applyStyle();
    if (this.snap) {
      this.rebuildSketch(this.snap);
    }
    this.drawTriad();
    this.invalidate();
  }

  private getSketchPalette() {
    if (!this.nativeThemeEnabled) {
      return {
        under: COLOR_SKETCH_UNDER,
        fully: COLOR_SKETCH_FULLY,
        over: COLOR_SKETCH_OVER,
        construction: COLOR_SKETCH_CONST,
        inactive: COLOR_SKETCH_INACTIVE,
      };
    }
    if (this.nativeDark) {
      return {
        under: "#52a8ff",
        fully: "#eef3f8",
        over: "#ff5f56",
        construction: "#9aa8b8",
        inactive: "#95a4b5",
      };
    }
    return {
      under: COLOR_SKETCH_UNDER,
      fully: COLOR_SKETCH_FULLY,
      over: COLOR_SKETCH_OVER,
      construction: "#6b7785",
      inactive: "#687684",
    };
  }

  private applyIsolationMask() {
    if (!this.isolatedBodies || this.snap?.isolation?.mode !== "hidden") return;
    for (const b of this.snap.bodies ?? []) if (!this.isolatedBodies.has(b.id)) this.visibility.hiddenIds.add(b.id);
    for (const b of this.snap.surfaces ?? []) this.visibility.hiddenIds.add(b.id);
  }

  setVisibility(patch: Partial<ViewportVisibility>) {
    const hidden = this.visibility.hiddenIds;
    const rebuild =
      (patch.sketches !== undefined && patch.sketches !== this.visibility.sketches) ||
      (patch.shadedContours !== undefined && patch.shadedContours !== this.visibility.shadedContours) ||
      (patch.hiddenIds && (hidden.size !== patch.hiddenIds.size || [...hidden].some(key => !patch.hiddenIds!.has(key))));
    if (patch.hiddenIds !== undefined) {
      this.visibility.hiddenIds = new Set(patch.hiddenIds);
      this.applyIsolationMask();
    }
    Object.assign(this.visibility, patch, {
      hiddenIds: this.visibility.hiddenIds,
    });
    if (this.sketchModelCenter && this.visibility.hiddenIds.has(this.sketchModelCenter.bodyId)) {
      this.clearHover();
    }
    this.grid.visible = !!this.snap?.sketch && this.visibility.grid;
    this.originGroup.visible = this.visibility.origin;
    this.syncPlaneAndAxisVisibility();
    if (this.snap && rebuild) this.rebuildSketch(this.snap);
    this.applyStyle();
    this.invalidate();
  }

  setBodyAppearance(bodyId: string, app: { color?: string; opacity?: number; visible?: boolean } | null) {
    if (!app) this.bodyAppearances.delete(bodyId);
    else this.bodyAppearances.set(bodyId, app);
    this.applyStyle();
    this.invalidate();
  }

  setBodyColors(colors: Record<string, string>) {
    this.syncBodyColors(colors);
    this.applyStyle();
    this.invalidate();
  }

  private syncBodyColors(colors: Record<string, string>) {
    for (const id of this.bodyAppearances.keys()) if (!colors[id]) this.bodyAppearances.delete(id);
    for (const [id, color] of Object.entries(colors)) {
      if (this.bodyAppearances.get(id)?.color !== color) this.bodyAppearances.set(id, { color });
    }
  }

  private buildGrid(size: number, step: number): THREE.Group {
    const g = new THREE.Group();
    const minor: number[] = [];
    const major: number[] = [];
    for (let i = -size / 2; i <= size / 2; i += step) {
      const isMajor = Math.abs(i % (step * 5)) < 1e-6;
      const arr = isMajor ? major : minor;
      arr.push(-size / 2, i, 0, size / 2, i, 0);
      arr.push(i, -size / 2, 0, i, size / 2, 0);
    }
    const mk = (arr: number[], mat: THREE.LineBasicMaterial) => {
      const geo = new THREE.BufferGeometry();
      geo.setAttribute("position", new THREE.Float32BufferAttribute(arr, 3));
      return new THREE.LineSegments(geo, mat);
    };
    this.gridMinorMat = new THREE.LineBasicMaterial({ color: "#9fb0bf", transparent: true, opacity: 0.35 });
    this.gridMajorMat = new THREE.LineBasicMaterial({ color: "#7e95aa", transparent: true, opacity: 0.58 });
    g.add(mk(minor, this.gridMinorMat), mk(major, this.gridMajorMat));
    return g;
  }

  private buildStandardPlanes() {
    for (const key of standardPlanes()) {
      const name = planeName(key);
      const entry = this.createPlaneEntry(key, name, standardPlane(key), 140, true);
      this.planeEntries.push(entry);
      this.planes.push(entry.mesh);
      this.planeLabels.push({ key, name, mesh: entry.mesh });
    }
  }

  syncStandardSide() {
    const side = this.planeEntries.find(p => p.isStandard && (p.key === "Left" || p.key === "Right"));
    const key = sidePlane();
    if (!side || side.key === key) return;
    const old = side.key;
    this.planeLabelEls.get(old)?.remove();
    this.planeLabelEls.delete(old);
    this.planeLabelSizes.delete(old);
    side.key = key;
    side.name = planeName(key);
    side.plane = standardPlane(key);
    side.mesh.userData = { plane:key, name:side.name };
    this.positionPlaneEntry(side, side.size);
    this.planeLabels = this.planeEntries.map(p => ({ key:p.key, name:p.name, mesh:p.mesh }));
    this.syncPlaneAndAxisVisibility();
    if (!this.snap?.sketch && this.viewName === planeName(old).replace("基准面","")) this.setStandardView(sideView());
    this.invalidate();
  }

  private createPlaneEntry(key: string, name: string, plane: Plane, size: number, isStandard: boolean): PlaneEntry {
    const geo = new THREE.PlaneGeometry(1, 1);
    const mat = new THREE.MeshBasicMaterial({
      color: "#6b9ed2", transparent: true, opacity: 0.06, side: THREE.DoubleSide, depthWrite: false,
    });
    const mesh = new THREE.Mesh(geo, mat);
    const edges = new THREE.LineSegments(
      new THREE.EdgesGeometry(geo),
      new THREE.LineBasicMaterial({ color: "#6b9ed2", transparent: true, opacity: 0.55 }),
    );
    const entry: PlaneEntry = { key, name, plane, mesh, outline: edges, size, isStandard };
    this.positionPlaneEntry(entry, size);
    mesh.userData = { plane: key, name };
    this.helpers.add(mesh, edges);
    return entry;
  }

  private positionPlaneEntry(entry: PlaneEntry, size: number) {
    entry.size = size;
    const xb = new THREE.Vector3(entry.plane.xdir.x, entry.plane.xdir.y, entry.plane.xdir.z).normalize();
    const yb = new THREE.Vector3(entry.plane.ydir.x, entry.plane.ydir.y, entry.plane.ydir.z).normalize();
    const nb = new THREE.Vector3().crossVectors(xb, yb).normalize();
    const basis = new THREE.Matrix4().makeBasis(xb, yb, nb);
    const q = new THREE.Quaternion().setFromRotationMatrix(basis);
    const o = new THREE.Vector3(entry.plane.origin.x, entry.plane.origin.y, entry.plane.origin.z);
    entry.mesh.quaternion.copy(q);
    entry.mesh.position.copy(o);
    entry.mesh.scale.set(size, size, 1);
    entry.outline.quaternion.copy(q);
    entry.outline.position.copy(o);
    entry.outline.scale.set(size, size, 1);
  }

  private removePlaneEntry(p: PlaneEntry) {
    this.helpers.remove(p.mesh, p.outline);
    p.mesh.geometry.dispose();
    (p.mesh.material as THREE.Material).dispose();
    p.outline.geometry.dispose();
    (p.outline.material as THREE.Material).dispose();
  }

  // Keep the temporary overlay out of both the pick lists and document bounds.
  setPlanePreview(rows: MygoRefPlaneView[]) {
    if (!rows.length && !this.previewPlanes.length) return;
    for (const p of this.previewPlanes) this.removePlaneEntry(p);
    const size = this.planeEntries[0]?.size ?? 140;
    this.previewPlanes = rows.map(row => {
      const plane = { origin: row.origin, xdir: row.xdir, ydir: row.ydir };
      const p = this.createPlaneEntry(row.id, row.name, plane, size, false);
      const fill = p.mesh.material as THREE.MeshBasicMaterial;
      const line = p.outline.material as THREE.LineBasicMaterial;
      fill.color.set(COLOR_HOVER);
      fill.opacity = 0.13;
      line.color.set(COLOR_HOVER);
      line.opacity = 0.92;
      return p;
    });
    this.syncPlaneAndAxisVisibility();
    this.invalidate();
  }

  // A solid arrow starts at the reference point. Its dashed negative half
  // remains visible through the part and cannot become an accidental pick.
  setAxisPreview(row?: MygoRefAxisView) {
    if (!this.previewAxis && !row) return;
    if (this.previewAxis) {
      const { arrow, tail } = this.previewAxis;
      this.helpers.remove(arrow, tail);
      arrow.dispose();
      tail.geometry.dispose();
      (tail.material as THREE.Material).dispose();
      this.previewAxis = undefined;
    }
    if (row) {
      const origin = new THREE.Vector3().copy(row.origin);
      const dir = new THREE.Vector3().copy(row.dir).normalize();
      const arrow = new THREE.ArrowHelper(dir, origin, 1, COLOR_HOVER);
      const tail = new THREE.Line(
        new THREE.BufferGeometry().setFromPoints([new THREE.Vector3(), dir.clone().negate()]),
        new THREE.LineDashedMaterial({ color: COLOR_HOVER, dashSize: 7, gapSize: 5 }));
      tail.position.copy(origin);
      tail.computeLineDistances();
      for (const part of [arrow.line, arrow.cone, tail]) {
        const material = part.material as THREE.Material;
        material.transparent = true;
        material.depthTest = material.depthWrite = false;
        part.renderOrder = 99;
      }
      this.helpers.add(arrow, tail);
      this.previewAxis = { id: row.id, arrow, tail, span: axisPreviewSpan(row, this.snap?.datums), scale: 0 };
    }
    this.syncPlaneAndAxisVisibility();
    this.invalidate();
  }

  // Extend beyond both linked points while keeping the head and dashes
  // legible on zoom. No line buffers are rebuilt while navigating.
  private updateAxisPreviewScale(height: number) {
    const axis = this.previewAxis;
    if (!axis) return;
    const px = 2 * this.distance * halfAngleTan / Math.max(1, height);
    if (axis.scale === px || !(px > 0)) return;
    axis.scale = px;
    const forward = Math.max(90 * px, axis.span + 24 * px);
    const backward = Math.max(90 * px, -axis.span + 24 * px);
    axis.arrow.setLength(forward, 14 * px, 7 * px);
    axis.tail.scale.setScalar(backward);
    axis.tail.material.scale = backward / px;
  }

  private syncPlaneAndAxisVisibility() {
    for (const p of this.planeEntries) {
      const hidden = this.visibility.hiddenIds.has(p.key) || this.visibility.hiddenIds.has(`plane:${p.key}`);
      const vis = !hidden && !this.previewPlanes.some(q => q.key === p.key) &&
        (p.isStandard ? this.visibility.planes : this.visibility.refPlanes);
      p.mesh.visible = vis;
      p.outline.visible = vis;
      const isSel = this.selectedPlaneKeys.has(p.key);
      const isHover = this.hoverPlaneKey === p.key;
      const meshMat = p.mesh.material as THREE.MeshBasicMaterial;
      const lineMat = p.outline.material as THREE.LineBasicMaterial;
      if (isSel) {
        meshMat.color.set(COLOR_SELECT);
        meshMat.opacity = 0.16;
        lineMat.color.set(COLOR_SELECT);
        lineMat.opacity = 0.92;
      } else if (isHover) {
        meshMat.color.set(COLOR_HOVER);
        meshMat.opacity = 0.14;
        lineMat.color.set(COLOR_HOVER);
        lineMat.opacity = 0.92;
      } else if (this.nativeThemeEnabled) {
        if (this.nativeDark) {
          meshMat.color.set("#5fa8ff");
          meshMat.opacity = 0.11;
          lineMat.color.set("#74b8ff");
          lineMat.opacity = 0.78;
        } else {
          meshMat.color.set("#3b82d6");
          meshMat.opacity = 0.08;
          lineMat.color.set("#2e72c4");
          lineMat.opacity = 0.68;
        }
      } else {
        meshMat.color.set("#6b9ed2");
        meshMat.opacity = 0.06;
        lineMat.color.set("#6b9ed2");
        lineMat.opacity = 0.55;
      }
    }
    for (const a of this.axisEntries) {
      a.line.visible = this.visibility.axes && !this.visibility.hiddenIds.has(a.id) && this.previewAxis?.id !== a.id;
    }
  }

  private buildOrigin() {
    const len = 24;
    const axes: { dir: THREE.Vector3; color: string }[] = [
      { dir: new THREE.Vector3(1, 0, 0), color: AXIS_COLORS.x },
      { dir: new THREE.Vector3(0, 1, 0), color: AXIS_COLORS.y },
      { dir: new THREE.Vector3(0, 0, 1), color: AXIS_COLORS.z },
    ];
    this.originAxisMats = [];
    for (const a of axes) {
      const geo = new THREE.BufferGeometry();
      geo.setAttribute("position", new THREE.Float32BufferAttribute([0, 0, 0, a.dir.x * len, a.dir.y * len, a.dir.z * len], 3));
      const mat = new THREE.LineBasicMaterial({ color: a.color, transparent: true, opacity: 0.88 });
      this.originAxisMats.push(mat);
      const line = new THREE.Line(geo, mat);
      this.originGroup.add(line);
    }
    this.originDotMat = new THREE.MeshBasicMaterial({ color: "#2d333b" });
    const dot = new THREE.Mesh(
      new THREE.SphereGeometry(1.15, 14, 10),
      this.originDotMat,
    );
    this.originGroup.add(dot);
    this.helpers.add(this.originGroup);
  }

  private sendComponentPointer(x: number, y: number) {
    const drag = this.compDrag;
    if (!drag?.active) return;
    this.raycaster.setFromCamera(this.toNDC(x, y), this.camera);
    const hit = this.raycaster.ray.intersectPlane(drag.dragPlane, new THREE.Vector3());
    if (hit) this.host.onComponentDragMove?.(drag.compId, {
      grab: drag.pickWorld, delta: hit.sub(drag.pickWorld), ray: this.raycaster.ray.direction.clone(),
    });
  }

  private cancelInteraction = () => {
    this.wheel.reset();
    this.wheelHistoryAt = -Infinity;
    this.pendingNavigation = null;
    this.cancelPendingPointerMove();
    this.motion.end();
    if (this.activePointer === null) return;
    const id = this.activePointer;
    this.activePointer = null;
    if (this.canvas.hasPointerCapture(id)) this.canvas.releasePointerCapture(id);
    this.navMode = "none";
    this.orbitPivotMesh.visible = false;
    this.boxDrag = null;
    this.hideMarquee();
    const rmb = this.rmbDrag;
    if (rmb?.active) this.host.onGestureDrag?.("cancel", rmb.startX, rmb.startY, rmb.curX, rmb.curY);
    this.rmbDrag = null;
    if (this.compDrag?.active) this.host.onComponentDragEnd?.(this.compDrag.compId, false);
    this.compDrag = null;
    if (this.triadDrag) {
      this.assemblyLayer.setTriadOffset(this.triadDrag.dir, 0);
      this.assemblyLayer.setTriadHover(null);
      this.triadDrag = null;
    }
    if (this.sectionDrag?.active && this.sectionCfg) {
      this.sectionCfg = { ...this.sectionCfg, offset: this.sectionDrag.startOffset };
      this.updateSectionGeometry();
      this.host.onSectionOffsetDrag?.(this.sectionDrag.startOffset, true);
    }
    this.sectionDrag = null;
    this.clearSectionHover();
    if (this.poleDrag) {
      const d=this.poleDrag;
      this.poleDrag=null;
      this.host.onSurfacePole?.(d.u,d.v,d.axis,d.startVal,true);
    }
    if (this.draggingHandle) {
      const {spec,moved}=this.draggingHandle;
      this.draggingHandle = null;
      if (moved) {
        this.activeHandle = spec;
        this.buildHandleVisual(spec);
        this.host.onFeatureHandleDrag?.(spec.id, spec.value, true);
      }
    }
    this.handleCalloutEl.style.display = "none";
    this.canvas.style.cursor = "";
    this.setCursorBadge(null);
    this.host.onCanvasCancel?.();
    this.invalidate();
  };

  private attach(canvas: HTMLCanvasElement) {
    canvas.addEventListener("opensolid-test-buffer", e => {
      const mode = (e as CustomEvent).detail;
      this.motion.end();
      this.completedGesture = undefined;
      this.navigationStats.reset();
      delete canvas.dataset.navigation;
      this.probeBuffer = mode === "fixed2x" || mode === "adaptive2x" ? mode : undefined;
      this.resizeMotion.end();
      this.resize();
      this.invalidate();
    });

    canvas.addEventListener("pointerdown", (e) => {
      if (this.activePointer !== null || !e.isPrimary || e.button > 2) return;
      if (this.resizePending) this.resize();
      this.flushNavigation();
      // Finish Normal To / Fit for both sketch input and the context menu.
      // Otherwise a right-click can pick a different edge at the same pixel.
      if (this.anim && (this.snap?.sketch || this.isAssemblyMode()) && (e.button === 0 || e.button === 2)) {
        this.finishCameraAnimation();
        this.updateCamera();
        this.invalidate();
      }
      this.flushPendingPointerMove();
      this.hoverPreview.cancel();
      canvas.setPointerCapture(e.pointerId);
      this.activePointer = e.pointerId;
      const rect = this.getCanvasRect();
      const x = e.clientX - rect.left;
      const y = e.clientY - rect.top;
      this.lastX = e.clientX;
      this.lastY = e.clientY;
      this.moved = 0;
      const ev = this.canvasEvent(e, x, y);

      // Middle mouse button OR Alt+LMB navigation
      if (e.button === 1 || (e.button === 0 && e.altKey && !this.snap?.sketch)) {
        this.dragHistory = false;
        if (e.button === 1 && !e.ctrlKey && !e.metaKey && !e.shiftKey && !e.altKey) {
          // A software GL frame can delay delivery of the second press well
          // past the double-click interval. Compare the input times instead.
          const now = e.timeStamp;
          const elapsed = now - this.lastMMBDownAt;
          if (this.lastMMBDownAt > 0 && elapsed >= 0 && elapsed < 340 && Math.hypot(x - this.lastMMBPos.x, y - this.lastMMBPos.y) < 6) {
            this.lastMMBDownAt = 0;
            this.navMode = "none";
            this.fit("all", true);
            return;
          }
          this.lastMMBDownAt = now;
          this.lastMMBPos = { x, y };
        }
        this.anim = null;
        if (e.ctrlKey || e.metaKey) {
          this.navMode = "pan";
        } else if (e.shiftKey) {
          this.navMode = "zoom";
        } else if (e.altKey && e.button === 1) {
          this.navMode = "roll";
        } else {
          this.navMode = "orbit";
          const hit = this.pickOrbitAnchor(x, y);
          this.orbitPivot.copy(hit);
          this.orbitPivotMesh.position.copy(this.orbitPivot);
          this.orbitPivotMesh.scale.setScalar(Math.max(0.4, this.distance / 320));
          this.orbitPivotMesh.visible = viewControls().pivot;
        }
        // Draw the pivot on the same surface as the drag. Otherwise the
        // full-resolution frame on press can stall the very first movement.
        if (this.immediateNavigationPreview) this.motion.drag();
        this.invalidate();
        return;
      }

      // Right mouse button: Mouse Gesture Wheel vs Context Menu
      if (e.button === 2) {
        const hit = this.snap?.sketch ? this.pickSketchModel(x, y) : this.pickAt(x, y);
        this.rmbDrag = { startX: x, startY: y, curX: x, curY: y, active: false, hit };
        return;
      }

      // Left mouse button
      if (e.button === 0) {
        // 1) Zoom-to-Area mode
        if (this.zoomToAreaMode) {
          this.boxDrag = { startX: x, startY: y, curX: x, curY: y, active: false, additive: false, zoomMode: true };
          return;
        }
        if (this.flatDisplay) return;
        if (this.surfaceControls) {
          const d=pickControl(this.surfaceControls,x,y,p=>this.project(p),this.sectionCfg?.enabled?this.sectionClipPlane:undefined);
          if (d) {
            this.poleDrag=d;
            this.host.onSurfacePole?.(d.u,d.v,d.axis,d.startVal,false);
            return;
          }
        }
        // 2) Instant3D / Feature Drag Handle
        if (this.activeHandle && this.hitTestFeatureHandle(x, y)) {
          // The visible mesh can predate the latest valid numeric input
          // while the kernel is rebuilding. Anchor the drag to the draft.
          const value=this.host.featureHandleValue?.(this.activeHandle.id) ?? this.activeHandle.value;
          const spec={...this.activeHandle,value};
          this.draggingHandle = {
            spec, startVal: value, moved: false,
            startPointer: { x, y },
          };
          this.updateHandleCallout(x, y, spec);
          return;
        }
        // 2.5) Section Plane Offset Drag (frame edge anytime; interior also while section panel is open)
        if (this.sectionCfg?.enabled && !this.snap?.sketch && !ev.ctrl && !ev.shift && !ev.alt) {
          const edgeHit = this.hitTestSectionFrameEdge(x, y);
          if (edgeHit) {
            const baseNormal = this.sectionBaseNormal.clone();
            const arrowOffset = edgeHit.clone().sub(this.sectionFrameCenter);
            const startAxisT = this.computeSectionRayParam(x, y, edgeHit, baseNormal);
            this.sectionDrag = {
              startOffset: this.sectionCfg.offset,
              baseNormal,
              grabPoint: edgeHit.clone(),
              arrowOffsetFromCenter: arrowOffset,
              startAxisT,
              startPointer: { x, y },
              active: true,
              fromInterior: false,
              lastOffset: this.sectionCfg.offset,
            };
            this.sectionFrameHovered = true;
            this.setSectionFrameHighlight(true);
            this.showSectionDragArrow(edgeHit, true);
            this.canvas.style.cursor = "grabbing";
            this.updateSectionCallout(x, y, this.sectionCfg.offset);
            this.invalidate();
            return;
          }
          if (this.sectionCfg.editing) {
            const interiorHit = this.hitTestSectionPlaneInterior(x, y);
            if (interiorHit) {
              const baseNormal = this.sectionBaseNormal.clone();
              const edgeAnchor = this.nearestPointOnSectionFrameEdge(interiorHit);
              const arrowOffset = edgeAnchor.clone().sub(this.sectionFrameCenter);
              const startAxisT = this.computeSectionRayParam(x, y, interiorHit, baseNormal);
              this.sectionDrag = {
                startOffset: this.sectionCfg.offset,
                baseNormal,
                grabPoint: interiorHit.clone(),
                arrowOffsetFromCenter: arrowOffset,
                startAxisT,
                startPointer: { x, y },
                active: false,
                fromInterior: true,
                lastOffset: this.sectionCfg.offset,
              };
              return;
            }
          }
        }
        // 3) Assembly 3D Explode Triad Gizmo
        if (this.isAssemblyMode() && this.assemblyLayer.hasExplodeTriad()) {
          this.raycaster.setFromCamera(this.toNDC(x, y), this.camera);
          const triadHit = this.assemblyLayer.hitTestTriad(this.raycaster);
          const triadInfo = this.assemblyLayer.getTriadInfo();
          if (triadHit && triadInfo) {
            this.triadDrag = {
              compIds: triadInfo.compIds,
              center: triadInfo.center,
              axis: triadHit.axis,
              dir: triadHit.dir,
              startPointer: { x, y },
              lastDist: 0,
            };
            this.assemblyLayer.setTriadHover(triadHit.axis);
            this.canvas.style.cursor = "grabbing";
            this.invalidate();
            return;
          }
        }
        // 4) Assembly Live Component Dragging (non-fixed components when enabled)
        if (this.isAssemblyMode() && this.assemblyDragEnabled && !this.modelFilters.active && !ev.ctrl && !ev.shift && !ev.alt) {
          const compHit = this.assemblyLayer.pickComponent(
            x, y, "face", this.currentPickFrame(), this.distance,
            (px, py) => this.toNDC(px, py),
            this.raycaster,
          );
          if (compHit) {
            const hitPart = this.assemblyLayer.getComponent(compHit.componentId);
            const comp = hitPart?.ownerId && !hitPart.movableMember ? this.assemblyLayer.getComponent(hitPart.ownerId) : hitPart;
            if (comp && !comp.fixed && !comp.suppressed && !comp.patternId) {
              const pickWorld = new THREE.Vector3(compHit.point.x, compHit.point.y, compHit.point.z);
              const camBack = new THREE.Vector3(0, 0, 1).applyQuaternion(this.quat).normalize();
              this.compDrag = {
                compId: comp.id,
                pickWorld,
                dragPlane: new THREE.Plane().setFromNormalAndCoplanarPoint(camBack, pickWorld),
                startX: x,
                startY: y,
                active: false,
              };
            }
          }
        }
        // 5) Forward to host/sketch controller; if in part/assembly mode on empty space, allow marquee
        this.host.onCanvasDown(ev);
        if (this.boxSelectionEnabled && !this.snap?.sketch && !this.compDrag) {
          this.boxDrag = {
            startX: x, startY: y, curX: x, curY: y, active: false,
            additive: ev.shift || ev.ctrl, zoomMode: false,
          };
        }
      }
    });

    canvas.addEventListener("pointermove", (e) => {
      if (!e.isPrimary || (this.activePointer !== null && this.activePointer !== e.pointerId)) return;
      const rect = this.getCanvasRect();
      const x = e.clientX - rect.left;
      const y = e.clientY - rect.top;
      const dx = e.clientX - this.lastX;
      const dy = e.clientY - this.lastY;
      this.lastX = e.clientX;
      this.lastY = e.clientY;
      this.moved += Math.abs(dx) + Math.abs(dy);

      if (this.navMode !== "none") {
        this.cancelPendingPointerMove();
        if (dx || dy) {
          if (!this.dragHistory) {
            this.dragHistory = true;
            this.lastMMBDownAt = 0;
            this.pushViewHistory();
          }
          this.motion.drag();
          this.applyNavDrag(dx, dy, x, y);
        }
        return;
      }

      if (this.rmbDrag) {
        this.cancelPendingPointerMove();
        this.rmbDrag.curX = x;
        this.rmbDrag.curY = y;
        const d = Math.hypot(x - this.rmbDrag.startX, y - this.rmbDrag.startY);
        if (!this.rmbDrag.active && d >= 14) {
          this.rmbDrag.active = true;
          this.host.onGestureDrag?.("start", this.rmbDrag.startX, this.rmbDrag.startY, x, y);
        } else if (this.rmbDrag.active) {
          this.host.onGestureDrag?.("move", this.rmbDrag.startX, this.rmbDrag.startY, x, y);
        }
        return;
      }

      if (this.triadDrag) {
        this.cancelPendingPointerMove();
        const dist = this.computeTriadDragDistance(this.triadDrag, x, y);
        this.triadDrag.lastDist = dist;
        this.assemblyLayer.setTriadOffset(this.triadDrag.dir, dist);
        this.handleCalloutEl.style.display = "block";
        this.handleCalloutEl.style.left = `${x}px`;
        this.handleCalloutEl.style.top = `${y}px`;
        const sign = dist >= 0 ? "+" : "";
        this.handleCalloutEl.textContent = `爆炸 Δ${this.triadDrag.axis.toUpperCase()} = ${sign}${dist.toFixed(1)} mm`;
        this.host.onExplodeTriadDrag?.(this.triadDrag.compIds, this.triadDrag.dir, dist);
        this.invalidate();
        return;
      }

      if (this.compDrag) {
        const dPx = Math.hypot(x - this.compDrag.startX, y - this.compDrag.startY);
        if (!this.compDrag.active && dPx >= 5) {
          // Hover faces and edges are in world coordinates. Keeping them here
          // leaves an orange copy at the start of the drag.
          this.clearHover();
          this.host.onHoverChange?.(null);
          this.compDrag.active = true;
          this.canvas.style.cursor = "grabbing";
          this.host.onComponentDragStart?.(this.compDrag.compId);
        }
        if (this.compDrag.active) {
          this.cancelPendingPointerMove();
          this.sendComponentPointer(x, y);
          return;
        }
      }

      if (this.sectionDrag) {
        this.cancelPendingPointerMove();
        const sd = this.sectionDrag;
        if (!sd.active && Math.hypot(x - sd.startPointer.x, y - sd.startPointer.y) >= 4) {
          sd.active = true;
        }
        if (sd.active && this.sectionCfg) {
          const nextOffset = this.computeSectionDragOffset(sd, x, y);
          sd.lastOffset = nextOffset;
          this.sectionCfg = { ...this.sectionCfg, offset: nextOffset };
          this.updateSectionGeometry();
          this.setSectionFrameHighlight(true);
          this.showSectionDragArrow(this.sectionFrameCenter.clone().add(sd.arrowOffsetFromCenter), true);
          this.canvas.style.cursor = "grabbing";
          this.updateSectionCallout(x, y, nextOffset);
          this.host.onSectionOffsetDrag?.(nextOffset, false);
          this.invalidate();
        }
        return;
      }

      if (this.poleDrag) {
        this.cancelPendingPointerMove();
        this.moveSurfacePole(this.poleDrag,x,y,false);
        return;
      }
      if (this.draggingHandle) {
        this.cancelPendingPointerMove();
        const d=this.draggingHandle;
        if(!d.moved && Math.hypot(x-d.startPointer.x,y-d.startPointer.y)<3)return;
        if (!d.moved && this.immediateNavigationPreview) {
          this.motion.drag();
          d.fastPreview=true;
        }
        d.moved=true;
        const nextVal = this.computeHandleDragValue(d, x, y);
        this.activeHandle = { ...d.spec, value: nextVal };
        this.buildHandleVisual(this.activeHandle);
        this.updateHandleCallout(x, y, this.activeHandle);
        this.host.onFeatureHandleDrag?.(this.activeHandle.id, nextVal, false);
        this.invalidate();
        return;
      }

      if (this.boxDrag) {
        this.boxDrag.curX = x;
        this.boxDrag.curY = y;
        if (!this.boxDrag.active && Math.hypot(x - this.boxDrag.startX, y - this.boxDrag.startY) >= 5) {
          this.boxDrag.active = true;
        }
        if (this.boxDrag.active) {
          this.cancelPendingPointerMove();
          this.drawMarqueeRect(this.boxDrag.startX, this.boxDrag.startY, x, y, this.boxDrag.zoomMode);
          return;
        }
      }

      this.pendingPointerMove = e;
      this.frames.requestInput();
    });

    canvas.addEventListener("pointerup", (e) => {
      if (this.activePointer !== e.pointerId) return;
      if (this.snap?.sketch && e.button === 0) {
        const { left, right, top, bottom } = this.getCanvasRect();
        if (e.clientX < left || e.clientX > right || e.clientY < top || e.clientY > bottom) {
          this.cancelInteraction();
          return;
        }
      }
      this.activePointer = null;
      this.flushPendingPointerMove();
      try {
        if (canvas.hasPointerCapture(e.pointerId)) canvas.releasePointerCapture(e.pointerId);
      } catch {
        // Ignore if not captured
      }
      const rect = this.getCanvasRect();
      const x = e.clientX - rect.left;
      const y = e.clientY - rect.top;
      const ev = this.canvasEvent(e, x, y);

      if (this.navMode !== "none") {
        this.motion.end();
        this.navMode = "none";
        this.orbitPivotMesh.visible = false;
        if (this.dragHistory) this.syncViewNameFromCamera();
        this.invalidate();
        return;
      }

      if (this.rmbDrag) {
        const drag = this.rmbDrag;
        this.rmbDrag = null;
        if (drag.active) {
          this.host.onGestureDrag?.("end", drag.startX, drag.startY, x, y);
          const gdx = x - drag.startX;
          const gdy = y - drag.startY;
          const dir: "up" | "down" | "left" | "right" =
            Math.abs(gdx) >= Math.abs(gdy) ? (gdx >= 0 ? "right" : "left") : (gdy >= 0 ? "down" : "up");
          this.host.onGestureDirection?.(dir);
        } else {
          this.host.onContextClick?.(drag.hit, e.clientX, e.clientY, e.ctrlKey || e.metaKey);
        }
        return;
      }

      if (this.triadDrag) {
        const td = this.triadDrag;
        const finalDist = this.computeTriadDragDistance(td, x, y);
        this.triadDrag = null;
        this.handleCalloutEl.style.display = "none";
        this.canvas.style.cursor = "";
        this.assemblyLayer.setTriadHover(null);
        this.host.onExplodeTriadEnd?.(td.compIds, td.dir, finalDist);
        this.invalidate();
        return;
      }

      if (this.compDrag) {
        const cd = this.compDrag;
        if (e.clientX !== this.lastX || e.clientY !== this.lastY) this.sendComponentPointer(x,y);
        this.compDrag = null;
        if (cd.active) {
          this.canvas.style.cursor = "";
          this.host.onComponentDragEnd?.(cd.compId, true);
          return;
        }
      }

      if (this.sectionDrag) {
        const sd = this.sectionDrag;
        this.sectionDrag = null;
        this.handleCalloutEl.style.display = "none";
        this.canvas.style.cursor = "";
        if (sd.active && this.sectionCfg) {
          const finalOffset = this.computeSectionDragOffset(sd, x, y);
          this.sectionCfg = { ...this.sectionCfg, offset: finalOffset };
          this.updateSectionGeometry();
          this.clearSectionHover();
          this.host.onSectionOffsetDrag?.(finalOffset, true);
          this.updateHover(x, y, ev);
          this.invalidate();
          return;
        }
        this.clearSectionHover();
        this.invalidate();
        return;
      }

      if (this.poleDrag) {
        const d=this.poleDrag;
        this.poleDrag=null;
        this.moveSurfacePole(d,x,y,true);
        return;
      }
      if (this.draggingHandle) {
        const d=this.draggingHandle;
        this.draggingHandle = null;
        if (d.fastPreview) this.motion.settleDrag(performance.now());
        this.handleCalloutEl.style.display = "none";
        if(!d.moved && Math.hypot(x-d.startPointer.x,y-d.startPointer.y)<3)return;
        const finalVal=this.computeHandleDragValue(d,x,y);
        const id=d.spec.id;
        this.activeHandle = { ...d.spec, value: finalVal };
        this.buildHandleVisual(this.activeHandle);
        this.host.onFeatureHandleDrag?.(id, finalVal, true);
        this.invalidate();
        return;
      }

      if (this.boxDrag) {
        const box = this.boxDrag;
        this.boxDrag = null;
        this.hideMarquee();
        if (box.active) {
          if (box.zoomMode) {
            this.zoomToArea(box.startX, box.startY, x, y);
            this.setZoomToAreaMode(false);
            this.host.onZoomArea?.(null);
            return;
          }
          const crossing = x < box.startX;
          const items = this.collectBoxSelection(box.startX, box.startY, x, y, crossing);
          if (items.length > 0 || !box.additive) {
            this.applySelectionUpdate(items, box.additive);
          }
          this.host.onBoxSelect?.(items, crossing, box.additive);
          return;
        }
      }

      if(this.flatDisplay && e.button===0){
        if(this.bendOverlay && this.moved<5) {
          this.updateCamera();
          this.raycaster.setFromCamera(this.toNDC(x,y),this.camera);
          this.bendOverlay.select(this.raycaster);
        }
        return;
      }
      this.host.onCanvasUp(ev);
    });

    const cancel = (e: PointerEvent) => {
      if (this.activePointer === e.pointerId) this.cancelInteraction();
    };
    canvas.addEventListener("pointercancel", cancel);
    canvas.addEventListener("lostpointercapture", cancel);
    window.addEventListener("blur", this.cancelInteraction);

    canvas.addEventListener("pointerleave", () => {
      if (this.activePointer !== null) return;
      this.cancelPendingPointerMove();
      if (this.navMode === "none" && !this.poleDrag && !this.draggingHandle && !this.sectionDrag) {
        this.clearHandleHover();
        this.clearHover();
        this.host.onHoverChange?.(null);
      }
      this.setCursorBadge(null);
      this.host.onCursor(null, null);
    });

    this.disposePinch = this.wheel.bindPinch(canvas, delta => this.queueNavigation(delta,true));
    canvas.addEventListener("wheel", (e) => {
      e.preventDefault();
      const rect = this.getCanvasRect();
      const { reverseWheel, zoomAboutCenter } = viewControls();
      const x = zoomAboutCenter && !e.ctrlKey ? rect.width/2 : e.clientX-rect.left;
      const y = zoomAboutCenter && !e.ctrlKey ? rect.height/2 : e.clientY-rect.top;
      const delta = this.wheel.wheel(e,performance.now(),x,y,reverseWheel);
      if (delta) this.queueNavigation(delta, delta.kind === "pan" || (e.ctrlKey && e.deltaMode === 0));
    }, { passive: false });
  }

  private queueNavigation(delta: NavigationDelta, continuousInput: boolean) {
    this.hoverPreview.cancel();
    const now = performance.now();
    this.anim = null;
    if (!this.motion.moving && now - this.wheelHistoryAt > 300) this.pushViewHistory();
    this.wheelHistoryAt = now;
    this.wheelGesture = delta.kind;
    // Enter the preview on the first notch when a full frame can block
    // the next input event. Small hardware views still avoid a resize.
    // A single discrete wheel tick needs a quick return to full detail.
    // A second tick cancels this short wait and uses the normal burst delay.
    const firstTick = !continuousInput && !this.motion.moving && this.canRasterNavigate;
    this.motion.moved(now, continuousInput || this.immediateNavigationPreview, firstTick ? 80 : undefined);
    const combined = this.pendingNavigation && mergeNavigation(this.pendingNavigation,delta);
    if (!combined) this.flushNavigation();
    this.pendingNavigation = combined ?? delta;
    this.frames.requestInput();
  }

  private flushNavigation() {
    const delta = this.pendingNavigation;
    if (!delta) return;
    this.pendingNavigation = null;
    if (delta.kind === "pan") this.panByPixels(delta.dx, delta.dy);
    else this.zoomToCursor(delta.x, delta.y, Math.exp(delta.logDistance));
    // A click arriving before the next paint must see the final transform.
    this.updateCamera();
  }

  handleViewKey(e: KeyboardEvent): boolean {
    const { w,h } = this.getCanvasSize();
    const delta = viewKey(e, viewControls().arrowDegrees, w, h);
    if (!delta) return false;
    this.hoverPreview.cancel();
    this.finishCameraAnimation();
    if (!e.repeat) this.pushViewHistory();
    if (delta.kind === "pan") this.panByPixels(delta.dx, delta.dy);
    if (delta.kind === "zoom") this.zoomToCursor(delta.x, delta.y, Math.exp(delta.logDistance));
    if (delta.kind === "rotate") {
      this.quat.multiply(new THREE.Quaternion().setFromEuler(new THREE.Euler(delta.x, delta.y, delta.z))).normalize();
      this.syncViewNameFromCamera();
      this.invalidate();
    }
    this.updateCamera();
    return true;
  }

  private cancelPendingPointerMove() {
    this.hoverPreview.cancel();
    this.pendingPointerMove = null;
  }

  private flushPendingPointerMove() {
    const evPending = this.pendingPointerMove;
    this.pendingPointerMove = null;
    if (evPending) {
      this.processIdlePointerMove(evPending);
    }
  }

  private processIdlePointerMove(e: PointerEvent) {
    const rect = this.getCanvasRect();
    const x = e.clientX - rect.left;
    const y = e.clientY - rect.top;
    const ev = this.canvasEvent(e, x, y);
    try {
      const worldPt = this.computeCursorWorld(x, y, ev.sketch);
      this.host.onCursor(ev.sketch, worldPt, ev);
      this.updateHover(x, y, ev);
      this.host.onCanvasMove(ev);
    } finally {
      this.cachedCursorPick = null;
    }
  }

  private applyNavDrag(dx: number, dy: number, x: number, y: number) {
    if (this.navMode === "orbit") {
      const s = 0.0065 * viewControls().rotationSpeed / 100;
      const camUp = new THREE.Vector3(0, 1, 0).applyQuaternion(this.quat);
      const camRight = new THREE.Vector3(1, 0, 0).applyQuaternion(this.quat);
      const yawSign = camUp.y >= -0.05 ? 1 : -1;
      const qYaw = new THREE.Quaternion().setFromAxisAngle(new THREE.Vector3(0, 1, 0), -dx * s * yawSign);
      const qPitch = new THREE.Quaternion().setFromAxisAngle(camRight, -dy * s);
      const qStep = qYaw.multiply(qPitch).normalize();

      const offset = this.target.clone().sub(this.orbitPivot).applyQuaternion(qStep);
      this.target.copy(this.orbitPivot).add(offset);
      this.quat.premultiply(qStep).normalize();
      this.orbitPivotMesh.position.copy(this.orbitPivot);
      this.silhouetteDirty = true;
      this.invalidate();
      return;
    }

    if (this.navMode === "pan") {
      this.panByPixels(dx, dy);
      return;
    }

    if (this.navMode === "zoom") {
      const factor = Math.exp(dy * 0.008);
      this.zoomToCursor(x, y, factor);
      return;
    }

    if (this.navMode === "roll") {
      const fwd = new THREE.Vector3(0, 0, -1).applyQuaternion(this.quat);
      const qRoll = new THREE.Quaternion().setFromAxisAngle(fwd, dx * 0.007);
      this.quat.premultiply(qRoll).normalize();
      this.silhouetteDirty = true;
      this.invalidate();
    }
  }

  panByPixels(dx: number, dy: number) {
    this.lastZoomAnchor = null;
    const { h } = this.getCanvasSize();
    const worldPerPx = (2 * this.distance * halfAngleTan) / Math.max(1, h);
    const right = new THREE.Vector3(1, 0, 0).applyQuaternion(this.quat);
    const up = new THREE.Vector3(0, 1, 0).applyQuaternion(this.quat);
    this.target.addScaledVector(right, -dx * worldPerPx).addScaledVector(up, dy * worldPerPx);
    this.silhouetteDirty = true;
    this.invalidate();
  }

  private zoomToCursor(x: number, y: number, factor: number) {
    const oldDist = this.distance;
    const newDist = clamp(oldDist * factor, 2, 20000);
    const actualFactor = newDist / oldDist;
    if (Math.abs(actualFactor - 1) < 1e-6) return;

    this.updateCamera();
    const { w, h } = this.getCanvasSize();
    const ndc = new THREE.Vector2((x / Math.max(1, w)) * 2 - 1, -(y / Math.max(1, h)) * 2 + 1);
    if (this.camera instanceof THREE.OrthographicCamera) {
      // All points along a ray share the same pixel. No mesh pick or
      // anchor-depth lookup is needed for wheel or trackpad zoom.
      const span = (oldDist - newDist) * halfAngleTan;
      const delta = new THREE.Vector3(ndc.x * span * this.cameraAspect(), ndc.y * span, 0);
      this.target.add(delta.applyQuaternion(this.quat));
      this.distance = newDist;
      this.invalidate();
      return;
    }
    this.raycaster.setFromCamera(ndc, this.camera);
    const ray = this.raycaster.ray;
    const fwd = new THREE.Vector3(0, 0, -1).applyQuaternion(this.quat);

    // Anchor depth on sketch plane if active, else cached/fresh body/plane hit, else focal plane at target
    let anchorWorld: THREE.Vector3 | null = null;
    let tHit = 0;
    if (this.sketchPlane) {
      const pt = new THREE.Vector3();
      if (ray.intersectPlane(this.sketchPlane, pt)) {
        anchorWorld = pt;
        tHit = pt.distanceTo(this.camera.position);
      }
    }
    if (!anchorWorld) {
      const now = performance.now();
      const cached = this.lastZoomAnchor;
      if (cached && now - cached.at < 140 && Math.hypot(x - cached.x, y - cached.y) <= 2.5) {
        if (cached.world) {
          // Reuse the depth, not the pixel. Trackpad pinch centers drift.
          const depth = cached.world.clone().sub(this.camera.position).dot(fwd);
          if (depth > 0) {
            tHit = depth / ray.direction.dot(fwd);
            anchorWorld = ray.at(tHit, new THREE.Vector3());
          }
        }
        cached.at = now;
      } else {
        const pick = this.raycastSolidOrPlane(x, y);
        const worldHit = pick ? new THREE.Vector3(pick.point.x, pick.point.y, pick.point.z) : null;
        this.lastZoomAnchor = { x, y, at: now, world: worldHit };
        if (worldHit && pick) {
          anchorWorld = worldHit;
          tHit = pick.distance;
        }
      }
    }
    if (!anchorWorld) {
      const focalPlane = new THREE.Plane().setFromNormalAndCoplanarPoint(fwd.clone().negate(), this.target);
      const pt = new THREE.Vector3();
      if (ray.intersectPlane(focalPlane, pt)) {
        anchorWorld = pt;
        tHit = pt.distanceTo(this.camera.position);
      }
    }

    if (anchorWorld && tHit > 0.1) {
      const newCamPos = anchorWorld.clone().addScaledVector(ray.direction, -tHit * actualFactor);
      this.distance = newDist;
      this.target.copy(newCamPos).addScaledVector(fwd, newDist);
    } else {
      this.distance = newDist;
    }

    this.silhouetteDirty = true;
    this.invalidate();
  }

  zoomToArea(x0: number, y0: number, x1: number, y1: number) {
    const rw = Math.abs(x1 - x0);
    const rh = Math.abs(y1 - y0);
    if (rw < 8 || rh < 8) return;
    const { w: rawW, h: rawH } = this.getCanvasSize();
    const w = Math.max(1, rawW);
    const h = Math.max(1, rawH);
    const cx = (x0 + x1) / 2;
    const cy = (y0 + y1) / 2;
    this.pushViewHistory();
    const scale = Math.max(rw / w, rh / h);
    const worldPerPx = (2 * this.distance * halfAngleTan) / h;
    const right = new THREE.Vector3(1, 0, 0).applyQuaternion(this.quat);
    const up = new THREE.Vector3(0, 1, 0).applyQuaternion(this.quat);
    const toTarget = this.target
      .clone()
      .addScaledVector(right, (cx - w / 2) * worldPerPx)
      .addScaledVector(up, -(cy - h / 2) * worldPerPx);
    const toDist = clamp(this.distance * scale, 2, 20000);
    this.animateTo(toTarget, this.quat.clone(), toDist, this.viewName, 220);
  }

  beginBoxSelection(x: number, y: number, additive: boolean) {
    if (!this.boxSelectionEnabled) return;
    this.boxDrag = {
      startX: x,
      startY: y,
      curX: x,
      curY: y,
      active: false,
      additive,
      zoomMode: false,
    };
  }

  private pickOrbitAnchor(x: number, y: number): THREE.Vector3 {
    const hit = this.raycastSolidOrPlane(x, y);
    if (hit) return new THREE.Vector3(hit.point.x, hit.point.y, hit.point.z);
    if (this.sketchPlane) {
      const p = this.sketchPoint(x, y);
      if (p && this.sketchBasis) {
        return this.sketchBasis.origin.clone().addScaledVector(this.sketchBasis.x, p.x).addScaledVector(this.sketchBasis.y, p.y);
      }
    }
    return this.target.clone();
  }

  private raycastSolidOrPlane(x: number, y: number): PickResult | null {
    const p = this.pick(x, y);
    if (p) return p;
    const visPlanes = this.planeEntries.filter((e) => e.mesh.visible).map((e) => e.mesh);
    if (visPlanes.length === 0) return null;
    const ndc = this.toNDC(x, y);
    this.raycaster.setFromCamera(ndc, this.camera);
    const hits = this.raycaster.intersectObjects(visPlanes, false);
    if (!hits[0]) return null;
    const h = hits[0];
    return {
      point: { x: h.point.x, y: h.point.y, z: h.point.z },
      normal: { x: 0, y: 1, z: 0 },
      bodyId: "",
      distance: h.distance,
    };
  }

  // ---- Marquee Overlay (Window L->R solid blue, Crossing R->L dashed green) ----

  showBoxMarquee(x0: number, y0: number, x1: number, y1: number) {
    this.drawMarqueeRect(x0, y0, x1, y1, false);
  }

  hideBoxMarquee() {
    this.hideMarquee();
  }

  private drawMarqueeRect(x0: number, y0: number, x1: number, y1: number, zoomMode: boolean) {
    const left = Math.min(x0, x1);
    const top = Math.min(y0, y1);
    const w = Math.abs(x1 - x0);
    const h = Math.abs(y1 - y0);
    const crossing = !zoomMode && x1 < x0;
    if (this.host.onBoxMarquee) {
      this.marqueeEl.style.display = "none";
      this.host.onBoxMarquee({ x: left, y: top, w, h, crossing });
      return;
    }
    this.marqueeEl.style.display = "block";
    this.marqueeEl.style.left = `${left}px`;
    this.marqueeEl.style.top = `${top}px`;
    this.marqueeEl.style.width = `${w}px`;
    this.marqueeEl.style.height = `${h}px`;
    if (zoomMode) {
      this.marqueeEl.style.border = "1.5px dashed #3d4854";
      this.marqueeEl.style.background = "rgba(90, 110, 130, 0.10)";
    } else if (crossing) {
      this.marqueeEl.style.border = "1.5px dashed #2e9e4b";
      this.marqueeEl.style.background = "rgba(46, 158, 75, 0.11)";
    } else {
      this.marqueeEl.style.border = "1.5px solid #2b7cff";
      this.marqueeEl.style.background = "rgba(43, 124, 255, 0.11)";
    }
  }

  private hideMarquee() {
    this.marqueeEl.style.display = "none";
    this.host.onBoxMarquee?.(null);
    this.host.onZoomArea?.(null);
  }

  collectBoxSelection(x0: number, y0: number, x1: number, y1: number, crossing: boolean): SelectionItem[] {
    const rect = { minX: Math.min(x0, x1), minY: Math.min(y0, y1), maxX: Math.max(x0, x1), maxY: Math.max(y0, y1) };
    const out: SelectionItem[] = [];
    if (this.snap?.sketch) {
      const sk = this.snap.sketch;
      for (const e of entitiesOf(sk)) {
        // With the point filter active a marquee selects explicit point
        // references (including segment endpoints), not their parent curves.
        if (this.sketchFilters.active && this.sketchFilters.has("sketchPoint")) {
          e.pts.forEach((p, i) => {
            const q = this.project(this.toWorld(sk, p));
            if (!q.behind && pointInRect2D(q, rect)) out.push({
              kind:"sketchPoint", id:e.id+":"+i, sketchId:sk.id, entityId:e.id, pointIndex:i,
            });
          });
        }
        if (!this.sketchFilters.allows("sketchEntity") || (e.kind === "point" && this.sketchFilters.active)) continue;
        const pts = this.entityPoints(sk, e);
        const screenPts = (e.kind === "point" ? e.pts : pts).map((p) => this.project(this.toWorld(sk, p)));
        if (screenPts.length === 0) continue;
        let hit = false;
        if (crossing) {
          for (let i = 0; i < screenPts.length; i++) {
            const p = screenPts[i]!;
            if (!p.behind && pointInRect2D(p, rect)) { hit = true; break; }
            if (i + 1 < screenPts.length) {
              const q = screenPts[i + 1]!;
              if (!p.behind && !q.behind && segmentIntersectsRect2D(p, q, rect)) { hit = true; break; }
            }
          }
        } else {
          hit = screenPts.every((p) => !p.behind && pointInRect2D(p, rect));
        }
        if (hit) {
          out.push({ kind: "sketchEntity", id: e.id, sketchId: sk.id, entityId: e.id });
        }
      }
      return out;
    }

    // Default to edges. During a feature command, its required selection
    // takes priority over the user's filters.
    const filtered = this.selectionFilter === "all" && this.modelFilters.active;
    const allow = (kind: typeof modelKinds[number]) => filtered ? this.modelFilters.has(kind) :
      this.selectionFilter === kind || (kind === "edge" && this.selectionFilter === "all");
    if (allow("plane")) {
      for (const {mesh, key, name, plane} of this.planeEntries) {
        if (!mesh.visible) continue;
        mesh.updateWorldMatrix(true, false);
        const q = [[-1,-1],[1,-1],[1,1],[-1,1]].map(([u,v]) =>
          this.project(new THREE.Vector3(u!*0.5,v!*0.5,0).applyMatrix4(mesh.matrixWorld)));
        if (q.some(p => p.behind)) continue;
        const hit = crossing ? (triIntersectsRect2D(q[0]!,q[1]!,q[2]!,rect) ||
          triIntersectsRect2D(q[2]!,q[3]!,q[0]!,rect)) : q.every(p => pointInRect2D(p,rect));
        if (hit) out.push({kind:"plane",id:key,planeKey:key,plane,label:name});
      }
    }
    // The part cache may still contain a previous tab while viewing an assembly.
    if (this.isAssemblyMode()) return out;
    const opaque = this.isOpaqueStyle();
    for (const b of this.bodyCache) {
      if (b.hidden || this.visibility.hiddenIds.has(b.id) || !b.mesh.visible) continue;
      if (b.surfaceId) {
        // A sheet is one logical selection. Its display seams aren't solid edges.
        if (this.selectionFilter !== "all" || filtered) continue;
        let any = false;
        let all = true;
        for (const v of b.vertices) {
          const p = new THREE.Vector3(v.x,v.y,v.z);
          const q = this.project(p);
          const inside = !q.behind && pointInRect2D(q, rect);
          all &&= inside;
          if (inside && (!opaque || this.isPointVisible(q.x,q.y,p))) any = true;
          if (crossing ? any : !all) break;
        }
        if (any && (crossing || all)) out.push({kind:"surface",id:b.surfaceId,bodyId:b.id});
        continue;
      }
      if (allow("edge")) {
        const seenBoxEdgeTopos = new Set<string>();
        for (let ei = 0; ei < b.edgeSegments.length; ei++) {
          const edge = b.edgeSegments[ei]!;
          if (edge.topoId && seenBoxEdgeTopos.has(edge.topoId)) continue;
          const pa = this.project(new THREE.Vector3(edge.a.x, edge.a.y, edge.a.z));
          const pb = this.project(new THREE.Vector3(edge.b.x, edge.b.y, edge.b.z));
          if (pa.behind || pb.behind) continue;
          const hit = crossing ? segmentIntersectsRect2D(pa, pb, rect) : (pointInRect2D(pa, rect) && pointInRect2D(pb, rect));
          if (!hit) continue;
          if (opaque) {
            const mx = (pa.x + pb.x) / 2;
            const my = (pa.y + pb.y) / 2;
            const mid = new THREE.Vector3((edge.a.x + edge.b.x) / 2, (edge.a.y + edge.b.y) / 2, (edge.a.z + edge.b.z) / 2);
            if (!this.isPointVisible(mx, my, mid)) continue;
          }
          if (edge.topoId) seenBoxEdgeTopos.add(edge.topoId);
          out.push({
            kind: "edge",
            id: edge.topoId || `${b.id}:e${ei}`,
            bodyId: b.id,
            topoId: edge.topoId,
            edgeRef: edge.topoId ? { a: edge.a, b: edge.b, topoId: edge.topoId } : { a: edge.a, b: edge.b },
          });
        }
      }
      if (allow("face")) {
        for (const fg of b.faceGroups) {
          const pos = fg.positions;
          let hit = !crossing && pos.length > 0;
          for (let i = 0; i + 8 < pos.length; i += 9) {
            const p0 = this.project(new THREE.Vector3(pos[i]!, pos[i + 1]!, pos[i + 2]!));
            const p1 = this.project(new THREE.Vector3(pos[i + 3]!, pos[i + 4]!, pos[i + 5]!));
            const p2 = this.project(new THREE.Vector3(pos[i + 6]!, pos[i + 7]!, pos[i + 8]!));
            if (p0.behind || p1.behind || p2.behind) { if (!crossing) { hit = false; break; } continue; }
            if (crossing) {
              if (triIntersectsRect2D(p0, p1, p2, rect)) { hit = true; break; }
            } else {
              if (!pointInRect2D(p0, rect) || !pointInRect2D(p1, rect) || !pointInRect2D(p2, rect)) { hit = false; break; }
            }
          }
          if (hit) {
            out.push({
              kind: "face",
              id: fg.topoId || `${b.id}:f${fg.faceId}`,
              bodyId: b.id,
              faceId: fg.faceId,
              topoId: fg.topoId,
              point: { x: fg.center.x, y: fg.center.y, z: fg.center.z },
              normal: { x: fg.normal.x, y: fg.normal.y, z: fg.normal.z },
              faceRef: fg.topoId
                ? {
                    topoId: fg.topoId,
                    point: { x: fg.center.x, y: fg.center.y, z: fg.center.z },
                    normal: { x: fg.normal.x, y: fg.normal.y, z: fg.normal.z },
                  }
                : {
                    point: { x: fg.center.x, y: fg.center.y, z: fg.center.z },
                    normal: { x: fg.normal.x, y: fg.normal.y, z: fg.normal.z },
                  },
            });
          }
        }
      }
      if (allow("vertex")) {
        for (let vi = 0; vi < b.vertices.length; vi++) {
          const v = b.vertices[vi]!;
          const pv = this.project(new THREE.Vector3(v.x, v.y, v.z));
          if (pv.behind || !pointInRect2D(pv, rect)) continue;
          if (opaque && !this.isPointVisible(pv.x, pv.y, new THREE.Vector3(v.x, v.y, v.z))) continue;
          out.push({ kind: "vertex", id: `${b.id}:v${vi}`, bodyId: b.id, point: v });
        }
      }
    }
    return out;
  }

  private applySelectionUpdate(items: SelectionItem[], additive: boolean) {
    if (additive) {
      const merged = [...this.selectedItems];
      const keys = new Set(merged.map(m => m.kind+":"+m.id));
      for (const item of items) {
        const key = item.kind+":"+item.id;
        if (!keys.has(key)) { merged.push(item); keys.add(key); }
      }
      this.setSelection(merged);
    } else {
      this.setSelection(items);
    }
    this.host.onSelectionChange?.(this.selectedItems);
  }

  // ---- Coordinate & Picking Helpers ----

  private toNDC(x: number, y: number): THREE.Vector2 {
    const { w, h } = this.getCanvasSize();
    return new THREE.Vector2((x / Math.max(1, w)) * 2 - 1, -(y / Math.max(1, h)) * 2 + 1);
  }

  private canvasEvent(e: PointerEvent, px?: number, py?: number): CanvasEvent {
    let x = px;
    let y = py;
    if (x === undefined || y === undefined) {
      const rect = this.getCanvasRect();
      x = e.clientX - rect.left;
      y = e.clientY - rect.top;
    }
    return {
      x, y,
      sketch: this.sketchPoint(x, y),
      button: e.button,
      shift: e.shiftKey,
      ctrl: e.ctrlKey || e.metaKey,
      alt: e.altKey,
      clientX: e.clientX,
      clientY: e.clientY,
    };
  }

  private computeCursorWorld(x: number, y: number, precomputedSketch?: Vec2 | null): Vec3 | null {
    if (this.sketchBasis && this.sketchPlane) {
      const p = precomputedSketch !== undefined ? precomputedSketch : this.sketchPoint(x, y);
      if (p) {
        const w = this.sketchBasis.origin.clone().addScaledVector(this.sketchBasis.x, p.x).addScaledVector(this.sketchBasis.y, p.y);
        return { x: w.x, y: w.y, z: w.z };
      }
    }
    const hit = this.pick(x, y);
    this.cachedCursorPick = { x, y, hit };
    if (hit) return hit.point;
    const ndc = this.toNDC(x, y);
    this.raycaster.setFromCamera(ndc, this.camera);
    const plane = new THREE.Plane().setFromNormalAndCoplanarPoint(new THREE.Vector3(0, 0, -1).applyQuaternion(this.quat).negate(), this.target);
    const out = new THREE.Vector3();
    if (this.raycaster.ray.intersectPlane(plane, out)) return { x: out.x, y: out.y, z: out.z };
    return null;
  }

  sketchPoint(x: number, y: number): Vec2 | null {
    if (!this.sketchPlane || !this.sketchBasis) return null;
    this.updateCamera();
    const ndc = this.toNDC(x, y);
    this.raycaster.setFromCamera(ndc, this.camera);
    const hit = new THREE.Vector3();
    if (!this.raycaster.ray.intersectPlane(this.sketchPlane, hit)) return null;
    const d = hit.sub(this.sketchBasis.origin);
    return { x: d.dot(this.sketchBasis.x), y: d.dot(this.sketchBasis.y) };
  }

  // port-sketch3d: Project screen coordinates onto an arbitrary 3D working plane (for 3D Sketch Tab-plane cycling)
  rayOnWorldPlane(x: number, y: number, plane: THREE.Plane): Vec3 | null {
    this.updateCamera();
    const ndc = this.toNDC(x, y);
    this.raycaster.setFromCamera(ndc, this.camera);
    const hit = new THREE.Vector3();
    if (!this.raycaster.ray.intersectPlane(plane, hit)) return null;
    return { x: hit.x, y: hit.y, z: hit.z };
  }

  private isOpaqueStyle(): boolean {
    return this.style === "shadedEdges" || this.style === "shaded" || this.style === "hlv";
  }

  private isPointVisible(sx: number, sy: number, worldPos: THREE.Vector3): boolean {
    const ndc = this.toNDC(sx, sy);
    this.raycaster.setFromCamera(ndc, this.camera);
    const { origin, direction } = this.raycaster.ray;
    // Orthographic picking uses a different ray origin for each screen point.
    const depth = (worldPos.x - origin.x) * direction.x +
      (worldPos.y - origin.y) * direction.y + (worldPos.z - origin.z) * direction.z;
    // Reprojecting a silhouette via CSS pixels can move the parallel ray a
    // few ulps outside the solid. Anchor it to the actual edge or vertex.
    if (this.camera instanceof THREE.OrthographicCamera) {
      origin.copy(worldPos).addScaledVector(direction, -depth);
    }
    const hits = this.raycaster.intersectObjects(this.bodies.children, false);
    const first = hits.find(h => h.object.visible && (!this.sectionCfg?.enabled || this.sectionClipPlane.distanceToPoint(h.point) >= 0));
    if (!first) return true;
    const tol = Math.max(0.6, this.distance * 0.004);
    return depth <= first.distance + tol;
  }

  pickEdge(x: number, y: number, tol = 9): EdgeRef | null {
    const hit = this.pickEdgeDetailed(x, y, tol);
    return hit ? hit.edgeRef : null;
  }

  pickProjectionSource(x: number, y: number): ViewportPick | null {
    const vertex = this.pickVertexDetailed(x, y, 7);
    if (vertex) {
      const edgeRef = this.vertexProjectionRef(vertex.bodyId, vertex.point);
      if (edgeRef) {
        return { ...vertex, kind: "vertex", vertex: vertex.point, edgeRef,
          normal: { x: 0, y: 1, z: 0 }, screenX: x, screenY: y };
      }
    }
    return this.pickAt(x, y, "edge") ?? this.pickAt(x, y, "face");
  }

  private vertexProjectionRef(bodyId: string, point: Vec3): EdgeRef | undefined {
    const body = this.bodyCache.find(b => b.id === bodyId);
    const distance = (p: Vec3) => Math.hypot(p.x - point.x, p.y - point.y, p.z - point.z);
    for (const edge of body?.projectionEdges ?? []) {
      if (!edge.topoId || edge.closed || edge.curveKind === "circle") continue;
      const { a, b, topoId } = edge;
      const endpoint = distance(a) < 1e-7 ? "start" : distance(b) < 1e-7 ? "end" : null;
      if (endpoint) return { a, b, topoId, endpoint };
    }
  }

  pickSketchModel(x: number, y: number, includeFace = true, target?: "endpoint" | "center" | "nearest" | "reference"): ViewportPick | null {
    const plane = this.sketchPlane;
    if (!plane || !this.bodyCache.length || (!target && this.sketchFilters.active)) return null;
    const vertex = target !== "center" && target !== "nearest" && this.pickAt(x, y, "vertex", plane);
    if (vertex) return vertex;
    const center = this.sketchModelCenter;
    if (center && target !== "endpoint" && target !== "nearest") {
      const p = this.project(this.pickVecPt.copy(center.point));
      if (!p.behind && Math.hypot(p.x - x, p.y - y) <= 7 * viewControls().pickRadius / 100) {
        return { ...center, screenX: x, screenY: y };
      }
    }
    if (target === "endpoint" || target === "center") return null;
    return this.pickAt(x, y, "edge", plane) ?? (includeFace ? this.pickAt(x, y, "face", plane) : null);
  }

  sketchModelItemInPlane(item: SelectionItem | ViewportPick): boolean {
    const plane = this.sketchPlane;
    const body = this.bodyCache.find(b => b.id === item.bodyId);
    if (!plane || !body) return false;
    if (item.kind === "vertex") return !!item.point && onSketchPlane(plane,item.point);
    if (item.kind === "edge" && item.edgeRef) {
      const edge = body.projectionEdges.find(e => e.topoId === item.topoId);
      return sketchEdgeInPlane(plane, item.edgeRef.a, item.edgeRef.b, edge);
    }
    if (item.kind === "face" && item.faceId !== undefined) {
      const face = body.faceGroups[item.faceId];
      return !!face?.planar && onSketchPlane(plane,face.origin) && Math.abs(face.normal.dot(plane.normal)) >= 1 - 1e-10;
    }
    return false;
  }

  setProjectionPicking(active: boolean) {
    if (this.projectionPicking === active) return;
    this.projectionPicking = active;
    this.clearHover();
  }

  private currentPickFrame(): PickFrame {
    this.updateCamera();
    const { w, h } = this.getCanvasSize();
    return this.pickFrame = pickFrame(this.pickFrame, this.camera, w, h, this.projScratch);
  }

  private pickEdgeDetailed(x: number, y: number, tol = 9, others?: ViewportPick[], plane?: THREE.Plane): { edgeRef: EdgeRef; bodyId: string; id: string; topoId?: string; point: Vec3; distance: number; curveCenter?: Vec3; sketchEdge?: EdgeGroupView } | null {
    tol *= viewControls().pickRadius / 100;
    if (this.bodyCache.length === 0) return null;
    const frame = this.currentPickFrame();
    const opaque = this.isOpaqueStyle();
    const candidates: {
      seg: DisplayEdge;
      bodyId: string;
      id: string;
      px: number;
      py: number;
      cx: number;
      cy: number;
      cz: number;
      d: number;
    }[] = [];
    for (const b of this.bodyCache) {
      if (b.surfaceId || b.hidden || this.visibility.hiddenIds.has(b.id) || !b.mesh.visible && this.style !== "wire") continue;
      nearbyEdges(b, frame, undefined, x, y, tol, (i, res) => {
        const seg = b.edgeSegments[i]!;
        candidates.push({
          seg,
          bodyId: b.id,
          id: seg.topoId || `${b.id}:e${i}`,
          px: res.cx,
          py: res.cy,
          cx: seg.a.x + (seg.b.x - seg.a.x) * res.t,
          cy: seg.a.y + (seg.b.y - seg.a.y) * res.t,
          cz: seg.a.z + (seg.b.z - seg.a.z) * res.t,
          d: res.d,
        });
      });
    }
    if (candidates.length === 0) return null;
    candidates.sort((a, b) => a.d - b.d);
    const checked = plane ? new Map<EdgeGroupView, boolean>() : undefined;
    for (const c of candidates) {
      const { a, b, edgeGroup } = c.seg;
      if (plane) {
        let inPlane = edgeGroup ? checked?.get(edgeGroup) : undefined;
        if (inPlane === undefined) {
          inPlane = sketchEdgeInPlane(plane,edgeGroup?.a ?? a,edgeGroup?.b ?? b,edgeGroup);
          if (edgeGroup) checked?.set(edgeGroup,inPlane);
        }
        if (!inPlane) continue;
      }
      const pt3 = this.pickVecPt.set(c.cx, c.cy, c.cz);
      if (this.sectionCfg?.enabled && this.sectionClipPlane.distanceToPoint(pt3) < 0) continue;
      if (!others && opaque && !this.isPointVisible(c.px, c.py, pt3)) continue;
      const edge = {
        edgeRef: c.seg.topoId ? { a: c.seg.a, b: c.seg.b, topoId: c.seg.topoId } : { a: c.seg.a, b: c.seg.b },
        bodyId: c.bodyId,
        id: c.id,
        topoId: c.seg.topoId,
        point: { x: c.cx, y: c.cy, z: c.cz },
        distance: this.camera.position.distanceTo(pt3),
        sketchEdge: plane ? edgeGroup : undefined,
        curveCenter: plane && (edgeGroup?.curveKind === "arc" || edgeGroup?.curveKind === "circle") &&
          (edgeGroup.radius ?? 0) > 0 && edgeGroup.center && onSketchPlane(plane,edgeGroup.center) ? edgeGroup.center : undefined,
      };
      if (!others) return edge;
      others.push({ ...edge, kind: "edge", normal: {x:0,y:1,z:0}, screenX:x, screenY:y });
    }
    return null;
  }

  private pickVertexDetailed(x: number, y: number, tol = 9, others?: ViewportPick[], plane?: THREE.Plane): { bodyId: string; id: string; point: Vec3; distance: number } | null {
    tol *= viewControls().pickRadius / 100;
    const frame = this.currentPickFrame();
    const opaque = this.isOpaqueStyle();
    const candidates: { bodyId: string; id: string; point: Vec3; px: number; py: number; d: number }[] = [];
    for (const b of this.bodyCache) {
      if (b.surfaceId || b.hidden || this.visibility.hiddenIds.has(b.id)) continue;
      nearbyVertices(b, frame, undefined, x, y, tol, (i, px, py, d) => {
        candidates.push({ bodyId: b.id, id: `${b.id}:v${i}`, point: b.vertices[i]!, px, py, d });
      });
    }
    if (candidates.length === 0) return null;
    candidates.sort((a, b) => a.d - b.d);
    for (const c of candidates) {
      if (plane && !onSketchPlane(plane,c.point)) continue;
      const w = this.pickVecPt.set(c.point.x, c.point.y, c.point.z);
      if (this.sectionCfg?.enabled && this.sectionClipPlane.distanceToPoint(w) < 0) continue;
      if (!others && opaque && !this.isPointVisible(c.px, c.py, w)) continue;
      const vertex = { bodyId: c.bodyId, id: c.id, point: c.point, distance: this.camera.position.distanceTo(w) };
      if (!others) return vertex;
      others.push({ ...vertex, vertex:c.point, kind:"vertex", normal:{x:0,y:1,z:0}, screenX:x, screenY:y });
    }
    return null;
  }

  pick(x: number, y: number): PickResult | null {
    if (this.flatDisplay) return null;
    if (this.cachedCursorPick && this.cachedCursorPick.x === x && this.cachedCursorPick.y === y) {
      return this.cachedCursorPick.hit;
    }
    if (this.isAssemblyMode()) {
      const hit = this.assemblyLayer.pickComponent(
        x, y, "face", this.currentPickFrame(), this.distance,
        (px, py) => this.toNDC(px, py),
        this.raycaster,
      );
      if (!hit) return null;
      return {
        point: hit.point,
        normal: hit.normal,
        bodyId: hit.bodyId,
        distance: hit.distance,
        faceId: hit.faceId,
        topoId: hit.topoId,
      };
    }
    const h = this.partIntersections(x, y).find(hit => !this.sectionCfg?.enabled || this.sectionClipPlane.distanceToPoint(hit.point) >= 0);
    return h ? this.partFace(h) : null;
  }

  private partIntersections(x: number, y: number) {
    const ndc = this.toNDC(x, y);
    this.raycaster.setFromCamera(ndc, this.camera);
    const meshes = this.bodyCache.filter((b) => !b.hidden && !this.visibility.hiddenIds.has(b.id) && b.mesh.visible).map((b) => b.mesh);
    if (meshes.length === 0) return [];
    return this.raycaster.intersectObjects(meshes, false);
  }

  private partFace(h: THREE.Intersection): PickResult | null {
    if (!h.face) return null;
    const body = this.bodyCache.find((b) => b.mesh === h.object);
    const triIdx = h.faceIndex ?? -1;
    const faceId = body && triIdx >= 0 ? body.triToFace[triIdx] : undefined;
    const fg = body && faceId !== undefined ? body.faceGroups[faceId] : undefined;
    const n = fg ? fg.normal.clone() : h.face.normal.clone().transformDirection(h.object.matrixWorld);
    return {
      point: { x: h.point.x, y: h.point.y, z: h.point.z },
      normal: { x: n.x, y: n.y, z: n.z },
      bodyId: body?.id ?? (h.object.userData.bodyId ?? ""),
      surfaceId: body?.surfaceId,
      distance: h.distance,
      faceId,
      topoId: fg?.topoId,
    };
  }

  private partFacePick(f: PickResult, x: number, y: number, filter: SelectionFilter): ViewportPick | null {
    if (f.surfaceId) {
      if (filter !== "all") return null;
      return { kind: "surface", id: f.surfaceId, bodyId: f.bodyId, point: f.point,
        normal: f.normal, distance: f.distance, screenX: x, screenY: y };
    }
    return {
      kind: filter === "body" ? "body" : "face",
      id: f.topoId || (f.faceId !== undefined ? `${f.bodyId}:f${f.faceId}` : f.bodyId),
      point: f.point,
      normal: f.normal,
      bodyId: f.bodyId,
      faceId: f.faceId,
      topoId: f.topoId,
      faceRef: f.topoId ? { topoId: f.topoId, point: f.point, normal: f.normal } : { point: f.point, normal: f.normal },
      distance: f.distance,
      screenX: x,
      screenY: y,
    };
  }

  /** Select Other is an explicit query. It includes occluded geometry but
   * still respects hidden bodies, suppressed instances and section planes. */
  pickOthers(x: number, y: number, filter: SelectionFilter = this.selectionFilter): ViewportPick[] {
    const frame = this.currentPickFrame();
    const results: ViewportPick[] = [];
    if (filter === "all" && this.modelFilters.active && !this.snap?.sketch) {
      for (const kind of modelKinds) {
        if (this.modelFilters.has(kind)) results.push(...this.pickOthers(x,y,kind));
      }
    } else if (this.isAssemblyMode()) {
      const hits: AssemblyPickResult[] = [];
      this.assemblyLayer.pickComponent(x, y, filter, frame, this.distance,
        (px, py) => this.toNDC(px, py), this.raycaster, false, hits);
      for (const h of hits) results.push({ ...h, screenX:x, screenY:y });
    } else {
      if (filter === "vertex" || filter === "all") this.pickVertexDetailed(x, y, filter === "all" ? 7 : 11, results);
      if (filter === "edge" || filter === "all") this.pickEdgeDetailed(x, y, filter === "all" ? 8 : 11, results);
      if (filter === "face" || filter === "body" || filter === "all") {
        for (const hit of this.partIntersections(x, y)) {
          if (this.sectionCfg?.enabled && this.sectionClipPlane.distanceToPoint(hit.point) < 0) continue;
          const f = this.partFace(hit);
          const pick = f && this.partFacePick(f, x, y, filter);
          if (pick) results.push(pick);
        }
      }
    }
    // Use depth along the view direction. Euclidean distance from the eye
    // can reorder edge and vertex hits in off-axis orthographic projections.
    const m = frame.view.elements;
    const depth = ({point}: ViewportPick) => point.x*m[2] + point.y*m[6] + point.z*m[10];
    results.sort((a,b) => depth(b) - depth(a));
    const seen = new Set<string>();
    return results.filter(hit => {
      const key = this.hoverIdentityKey(hit);
      if (seen.has(key)) return false; // multiple triangles of the same face
      seen.add(key);
      return true;
    });
  }

  pickAt(x: number, y: number, filter: SelectionFilter = this.selectionFilter, plane?: THREE.Plane): ViewportPick | null {
    if (filter === "all" && this.modelFilters.active && !this.snap?.sketch) {
      for (const kind of modelKinds) {
        if (!this.modelFilters.has(kind)) continue;
        const hit = this.pickAt(x,y,kind);
        if (hit) return hit;
      }
      return null;
    }
    const makeNone = (): ViewportPick | null => null;
    const allow = (k: SelectionKind) =>
      filter === "all" ||
      (filter === "face" && k === "face") ||
      (filter === "edge" && k === "edge") ||
      (filter === "vertex" && k === "vertex") ||
      (filter === "body" && k === "body") ||
      (filter === "plane" && k === "plane");

    if (this.isAssemblyMode()) {
      // 1) Assembly Origin pick when visible
      if (this.visibility.origin && ((filter === "all" && !this.preferMateAxis) || filter === "vertex")) {
        const op = this.project(new THREE.Vector3(0, 0, 0));
        if (!op.behind && Math.hypot(op.x - x, op.y - y) <= 9) {
          return {
            kind: "origin",
            id: "Origin",
            componentId: "",
            componentName: "装配体原点",
            topoId: "Origin",
            refKind: "origin",
            point: { x: 0, y: 0, z: 0 },
            normal: { x: 0, y: 1, z: 0 },
            localPoint: { x: 0, y: 0, z: 0 },
            vertex: { x: 0, y: 0, z: 0 },
            bodyId: "",
            distance: this.camera.position.length(),
            screenX: x,
            screenY: y,
          };
        }
      }
      // 2) Assembly components (vertex -> edge -> face/cylinder -> body)
      if (filter !== "plane") {
        const asmHit = this.assemblyLayer.pickComponent(
          x, y, filter, this.currentPickFrame(), this.distance,
          (px, py) => this.toNDC(px, py),
          this.raycaster,
          this.preferMateAxis,
        );
        if (asmHit) {
          return { ...asmHit, screenX: x, screenY: y };
        }
      }
      // 3) Assembly reference planes (Front / Top / Right)
      if (allow("plane")) {
        const borderHit = this.pickPlaneBorder(x, y, 8);
        if (borderHit) {
          return {
            ...borderHit,
            componentId: "",
            topoId: borderHit.planeKey,
            refKind: "plane",
            localPoint: borderHit.plane?.origin ?? { x: 0, y: 0, z: 0 },
            localNormal: borderHit.normal,
          };
        }
        const visPlanes = this.planeEntries.filter((p) => p.mesh.visible).map((p) => p.mesh);
        if (visPlanes.length > 0) {
          const ndc = this.toNDC(x, y);
          this.raycaster.setFromCamera(ndc, this.camera);
          const hits = this.raycaster.intersectObjects(visPlanes, false);
          if (hits[0]) {
            const entry = this.planeEntries.find((p) => p.mesh === hits[0]!.object);
            if (entry) {
              const p = entry.plane;
              const n = new THREE.Vector3(p.xdir.x, p.xdir.y, p.xdir.z).cross(new THREE.Vector3(p.ydir.x, p.ydir.y, p.ydir.z)).normalize();
              const normal = { x: n.x, y: n.y, z: n.z };
              return {
                kind: "plane",
                id: entry.key,
                planeKey: entry.key,
                plane: entry.plane,
                componentId: "",
                topoId: entry.key,
                refKind: "plane",
                localPoint: entry.plane.origin,
                localNormal: normal,
                point: { x: hits[0]!.point.x, y: hits[0]!.point.y, z: hits[0]!.point.z },
                normal,
                bodyId: "",
                distance: hits[0]!.distance,
                screenX: x,
                screenY: y,
              };
            }
          }
        }
      }
      return makeNone();
    }

    if (allow("vertex")) {
      const v = this.pickVertexDetailed(x, y, !plane && filter === "vertex" ? 11 : 7, undefined, plane);
      if (v) {
        return {
          kind: "vertex", id: v.id, point: v.point, normal: { x: 0, y: 1, z: 0 },
          bodyId: v.bodyId, vertex: v.point, distance: v.distance, screenX: x, screenY: y,
          edgeRef: plane ? this.vertexProjectionRef(v.bodyId,v.point) : undefined,
        };
      }
    }
    if (allow("edge")) {
      const e = this.pickEdgeDetailed(x, y, !plane && filter === "edge" ? 11 : 8, undefined, plane);
      if (e) {
        return {
          ...e, kind: "edge", normal: { x: 0, y: 1, z: 0 }, screenX: x, screenY: y,
        };
      }
    }
    if (allow("plane")) {
      const borderHit = this.pickPlaneBorder(x, y, 8);
      if (borderHit) return borderHit;
    }
    if (allow("face") || allow("body")) {
      const f = this.pick(x, y);
      const hit = f && this.partFacePick(f, x, y, filter);
      if (hit && (!plane || this.sketchModelItemInPlane(hit))) return hit;
    }
    if (allow("plane")) {
      const visPlanes = this.planeEntries.filter((p) => p.mesh.visible).map((p) => p.mesh);
      if (visPlanes.length > 0) {
        const ndc = this.toNDC(x, y);
        this.raycaster.setFromCamera(ndc, this.camera);
        const hits = this.raycaster.intersectObjects(visPlanes, false);
        if (hits[0]) {
          const entry = this.planeEntries.find((p) => p.mesh === hits[0]!.object);
          if (entry) {
            const p = entry.plane;
            const n = new THREE.Vector3(p.xdir.x, p.xdir.y, p.xdir.z).cross(new THREE.Vector3(p.ydir.x, p.ydir.y, p.ydir.z)).normalize();
            return {
              kind: "plane", id: entry.key, planeKey: entry.key, plane: entry.plane,
              point: { x: hits[0]!.point.x, y: hits[0]!.point.y, z: hits[0]!.point.z },
              normal: { x: n.x, y: n.y, z: n.z },
              bodyId: "", distance: hits[0]!.distance, screenX: x, screenY: y,
            };
          }
        }
      }
    }
    return makeNone();
  }

  private pickPlaneBorder(x: number, y: number, tol = 8): ViewportPick | null {
    for (const entry of this.planeEntries) {
      if (!entry.mesh.visible) continue;
      const half = entry.size * 0.5;
      const corners = [
        new THREE.Vector3(-half, -half, 0),
        new THREE.Vector3(half, -half, 0),
        new THREE.Vector3(half, half, 0),
        new THREE.Vector3(-half, half, 0),
      ].map((c) => c.applyQuaternion(entry.mesh.quaternion).add(entry.mesh.position));
      for (let i = 0; i < 4; i++) {
        const w0 = corners[i]!;
        const w1 = corners[(i + 1) % 4]!;
        const p0 = this.project(w0);
        const p1 = this.project(w1);
        if (p0.behind && p1.behind) continue;
        const res = segClosest2D({ x, y }, p0, p1);
        if (res.d < tol) {
          const hit3 = w0.clone().lerp(w1, res.t);
          const p = entry.plane;
          const n = new THREE.Vector3(p.xdir.x, p.xdir.y, p.xdir.z).cross(new THREE.Vector3(p.ydir.x, p.ydir.y, p.ydir.z)).normalize();
          return {
            kind: "plane",
            id: entry.key,
            planeKey: entry.key,
            plane: entry.plane,
            point: { x: hit3.x, y: hit3.y, z: hit3.z },
            normal: { x: n.x, y: n.y, z: n.z },
            bodyId: "",
            distance: this.camera.position.distanceTo(hit3),
            screenX: x,
            screenY: y,
          };
        }
      }
    }
    return null;
  }

  private clearHover() {
    this.clearSketchModelCenter();
    this.hoverPreview.cancel();
    const hadHover =
      this.lastHoverKey !== "" ||
      this.hoverFaceMesh.visible ||
      this.hoverEdge.visible ||
      this.hoverVertex.visible ||
      this.hoverPlaneKey !== null ||
      this.sectionFrameHovered ||
      this.sectionDragArrow.visible ||
      this.hoverSketchId !== null;
    this.lastHoverPick = null;
    this.lastHoverKey = "";
    this.hoverFaceMesh.visible = false;
    this.hoverEdge.visible = false;
    this.hoverVertex.visible = false;
    const hadPlane = this.hoverPlaneKey !== null;
    this.hoverPlaneKey = null;
    this.clearSectionHover();
    if (this.hoverSketchId !== null) {
      this.setHighlightSketchEntities(this.selectedSketchIds, null);
    }
    if (hadPlane) {
      this.syncPlaneAndAxisVisibility();
    }
    if (hadHover) {
      this.invalidate();
    }
  }

  private hoverIdentityKey(hit: ViewportPick | null): string {
    if (!hit) return "";
    return `${hit.kind}|${hit.componentId ?? ""}|${hit.bodyId}|${hit.id}|${hit.faceId ?? ""}|${hit.planeKey ?? ""}|${hit.topoId ?? ""}`;
  }

  private clearSketchModelCenter() {
    clearTimeout(this.sketchModelCenterTimer);
    this.sketchModelCenter = null;
    if (this.sketchModelCenterMarker.visible) {
      this.sketchModelCenterMarker.visible = false;
      this.invalidate();
    }
  }

  updateSketchModelHover(x?: number, y?: number, forTool = false) {
    if (this.projectionPicking) return;
    const hit = x === undefined || y === undefined ? null : this.pickSketchModel(x,y,false,forTool ? "reference" : undefined);
    const center = hit?.curveCenter;
    if (center && hit.kind === "edge" &&
        (!this.sectionCfg?.enabled || this.sectionClipPlane.distanceToPoint(this.pickVecPt.copy(center)) >= 0)) {
      const id = `${hit.id}:center`;
      if (this.sketchModelCenter?.id !== id || this.sketchModelCenter.bodyId !== hit.bodyId) {
        this.sketchModelCenter = { ...hit, kind:"vertex", id, point:center, vertex:center, edgeRef:undefined, topoId:undefined };
        this.sketchModelCenterMarker.geometry.setAttribute("position", new THREE.Float32BufferAttribute([center.x,center.y,center.z],3));
        this.sketchModelCenterMarker.visible = true;
        this.invalidate();
      }
    }
    if (this.sketchModelCenter && (center || this.lastHoverPick?.curveCenter)) {
      clearTimeout(this.sketchModelCenterTimer);
      if (!(center && hit.kind === "vertex")) {
        this.sketchModelCenterTimer = setTimeout(() => this.clearSketchModelCenter(), 1800);
      }
    }
    this.lastHoverPick = hit;
    const key = this.hoverIdentityKey(hit);
    if (key === this.lastHoverKey) return;
    this.lastHoverKey = key;
    this.showHover(viewControls().highlight ? hit : null);
  }

  private updateHover(x: number, y: number, _ev: CanvasEvent) {
    const defer = this.canRasterNavigate && !this.rasterReason && !this.activeHandle &&
      this.activePointer === null && !(this.isAssemblyMode() && this.assemblyLayer.hasExplodeTriad());
    if (!defer) this.hoverPreview.cancel();
    if (this.snap?.sketch && !this.projectionPicking) return;

    // Handle hover cursor
    if (this.activeHandle && this.hitTestFeatureHandle(x, y)) {
      this.clearSectionHover();
      const {origin:o,dir:d}=this.activeHandle;
      const a=this.project(new THREE.Vector3(o.x,o.y,o.z));
      const b=this.project(new THREE.Vector3(o.x+d.x,o.y+d.y,o.z+d.z));
      const angle=Math.atan2(b.y-a.y,b.x-a.x);
      const cursor=["ew","nwse","ns","nesw"][(Math.round(angle*4/Math.PI)+4)%4]+"-resize";
      if(this.canvas.style.cursor!==cursor){
        this.canvas.style.cursor=cursor;
        this.handleMeshes?.shaft.material.color.set("#ff9f2e");
        this.invalidate();
      }
      return;
    }
    // Section plane frame hover (reveals compact arrow on frame edge only while hovering)
    if (this.sectionCfg?.enabled && !this.snap?.sketch) {
      const edgeHit = this.hitTestSectionFrameEdge(x, y);
      if (edgeHit) {
        this.lastHoverKey = "__section_edge__";
        this.hoverFaceMesh.visible = false;
        this.hoverEdge.visible = false;
        this.hoverVertex.visible = false;
        this.sectionFrameHovered = true;
        this.setSectionFrameHighlight(true);
        this.showSectionDragArrow(edgeHit, false);
        this.canvas.style.cursor = "grab";
        this.invalidate();
        return;
      }
      if (this.sectionCfg.editing && this.hitTestSectionPlaneInterior(x, y)) {
        const changed = this.lastHoverKey !== "__section_interior__";
        this.lastHoverKey = "__section_interior__";
        this.hoverFaceMesh.visible = false;
        this.hoverEdge.visible = false;
        this.hoverVertex.visible = false;
        this.sectionFrameHovered = true;
        this.setSectionFrameHighlight(true);
        this.sectionDragArrow.visible = false;
        this.canvas.style.cursor = "grab";
        if (changed) this.invalidate();
        return;
      }
      if (this.sectionFrameHovered || this.sectionDragArrow.visible) {
        this.lastHoverKey = "";
        this.clearSectionHover();
        this.invalidate();
      }
    }
    if (this.isAssemblyMode() && this.assemblyLayer.hasExplodeTriad()) {
      this.raycaster.setFromCamera(this.toNDC(x, y), this.camera);
      const triadHit = this.assemblyLayer.hitTestTriad(this.raycaster);
      if (triadHit) {
        const changed = this.assemblyLayer.setTriadHover(triadHit.axis);
        this.canvas.style.cursor = "grab";
        if (changed) this.invalidate();
        return;
      }
      if (this.assemblyLayer.setTriadHover(null)) {
        this.invalidate();
      }
    }
    if (!this.zoomToAreaMode && this.canvas.style.cursor !== "") {
      this.canvas.style.cursor = "";
    }
    this.clearHandleHover();

    const hit = this.snap?.sketch && this.projectionPicking ? this.pickProjectionSource(x, y) : this.pickAt(x, y);
    const nextKey = this.hoverIdentityKey(hit);
    if (this.host.onHoverChange && nextKey !== this.hoverIdentityKey(this.lastHoverPick)) {
      this.host.onHoverChange(hit);
    }
    this.lastHoverPick = hit;
    if (nextKey === this.lastHoverKey) {
      this.hoverPreview.cancel();
      return;
    }
    if (defer) {
      this.hoverPreview.defer(nextKey,hit);
      return;
    }
    this.lastHoverKey = nextKey;
    this.showHover(viewControls().highlight ? hit : null);
  }

  hideOtherFace(hit: ViewportPick) {
    if (hit.kind !== "face" || hit.faceId === undefined) return false;
    const body = hit.componentId ? this.assemblyLayer.faceTarget(hit.componentId, hit.bodyId)
      : this.bodyCache.find(b => b.id === hit.bodyId);
    if (!body || !this.otherFaces.hide(body, hit.faceId)) return false;
    if (hit.componentId) this.assemblyLayer.refreshBatches();
    this.invalidate();
    return true;
  }

  /** Hidden faces need a depth-independent highlight in Select Other. */
  previewOther(hit: ViewportPick | null) {
    this.clearHover();
    if (!hit && this.otherFaces.restore() && this.isAssemblyMode()) this.assemblyLayer.refreshBatches();
    (this.hoverFaceMesh.material as THREE.Material).depthTest = !hit;
    this.showHover(hit);
  }

  private showHover(hit: ViewportPick | null) {
    this.hoverFaceMesh.visible = false;
    this.hoverEdge.visible = false;
    this.hoverVertex.visible = false;
    let nextHoverPlane: string | null = null;

    if (hit) {
      if ((hit.kind === "vertex" || hit.kind === "origin") && hit.vertex) {
        this.hoverVertex.geometry.setAttribute("position", new THREE.Float32BufferAttribute([hit.vertex.x, hit.vertex.y, hit.vertex.z], 3));
        this.hoverVertex.visible = true;
      } else if (hit.kind === "edge" && hit.edgeRef) {
        if (this.isAssemblyMode() && hit.componentId) {
          // Expand topology only on a hover identity change, never on each
          // raycast over the same large cylinder or spline.
          const segments = this.assemblyLayer.getEdgeWorldSegments(hit.componentId, hit.topoId, hit.bodyId);
          const { a, b } = hit.edgeRef;
          this.hoverEdge.geometry.dispose();
          const g = new LineSegmentsGeometry();
          g.setPositions(segments.length ? segments : [a.x, a.y, a.z, b.x, b.y, b.z]);
          this.hoverEdge.geometry = g;
          this.hoverEdge.visible = true;
        } else {
          this.setLineOverlay(this.hoverEdge, [{ edgeRef: hit.edgeRef, bodyId: hit.bodyId, topoId: hit.topoId }]);
        }
      } else if (hit.kind === "surface") {
        const sheet = this.bodyCache.find(b => b.surfaceId === hit.id);
        if (sheet) this.setFaceHighlight(this.hoverFaceMesh, sheet.mesh.geometry.getAttribute("position").array as Float32Array);
      } else if (hit.kind === "face") {
        if (this.isAssemblyMode() && hit.componentId) {
          const positions = this.assemblyLayer.getFaceWorldPositions(hit.componentId, hit.bodyId, hit.faceId, hit.topoId);
          if (positions) this.setFaceHighlight(this.hoverFaceMesh, positions);
        } else if (hit.faceId !== undefined) {
          const body = this.bodyCache.find((b) => b.id === hit.bodyId);
          const fg = body?.faceGroups[hit.faceId];
          if (fg) this.setFaceHighlight(this.hoverFaceMesh, fg.regionPositions ?? fg.positions);
        }
      } else if (hit.kind === "plane" && hit.planeKey) {
        nextHoverPlane = hit.planeKey;
      }
    }
    if (nextHoverPlane !== this.hoverPlaneKey) {
      this.hoverPlaneKey = nextHoverPlane;
      this.syncPlaneAndAxisVisibility();
    }
    this.invalidate();
  }

  /** Backward-compatible single-call logical face hover highlight. */
  highlightFace(x: number, y: number) {
    const hit = this.pick(x, y);
    if (!hit) {
      this.hoverFaceMesh.visible = false;
      this.invalidate();
      return;
    }
    const body = this.bodyCache.find((b) => b.id === hit.bodyId);
    const fg = body && hit.faceId !== undefined ? body.faceGroups[hit.faceId] : undefined;
    if (fg) {
      this.setFaceHighlight(this.hoverFaceMesh, fg.regionPositions ?? fg.positions);
    } else {
      this.hoverFaceMesh.visible = false;
    }
    this.invalidate();
  }

  private setFaceHighlight(targetMesh: THREE.Mesh, positions: Float32Array) {
    if (positions.length < 9) {
      targetMesh.visible = false;
      return;
    }
    targetMesh.geometry.dispose();
    const g = new THREE.BufferGeometry();
    g.setAttribute("position", new THREE.BufferAttribute(positions, 3));
    targetMesh.geometry = g;
    targetMesh.visible = true;
  }

  private setLineOverlay(
    target: LineSegments2,
    edges: (EdgeRef | { edgeRef: EdgeRef; bodyId?: string; topoId?: string })[],
  ) {
    if (edges.length === 0) {
      target.visible = false;
      return;
    }
    const arr: number[] = [];
    const seenTopoKeys = new Set<string>();

    for (const raw of edges) {
      const e = "edgeRef" in raw ? raw.edgeRef : raw;
      const bodyId = "edgeRef" in raw ? raw.bodyId : undefined;
      const tid = ("edgeRef" in raw ? raw.topoId : undefined) ?? e.topoId;
      let expanded = false;

      if (tid) {
        const key = `${bodyId ?? "*"}:${tid}`;
        if (seenTopoKeys.has(key)) continue;
        seenTopoKeys.add(key);

        const pushTopoFromBody = (b: BuiltBody) => {
          for (const seg of b.edgeSegments) {
            if (seg.topoId !== tid) continue;
            arr.push(seg.a.x, seg.a.y, seg.a.z, seg.b.x, seg.b.y, seg.b.z);
            expanded = true;
          }
        };
        if (bodyId) {
          const matchBody = this.bodyCache.find((b) => b.id === bodyId);
          if (matchBody) pushTopoFromBody(matchBody);
        }
        if (!expanded) {
          for (const b of this.bodyCache) {
            if (b.hidden || this.visibility.hiddenIds.has(b.id)) continue;
            pushTopoFromBody(b);
          }
        }
      }

      if (!expanded) {
        arr.push(e.a.x, e.a.y, e.a.z, e.b.x, e.b.y, e.b.z);
      }
    }

    if (arr.length < 6) {
      target.visible = false;
      return;
    }
    target.geometry.dispose();
    const g = new LineSegmentsGeometry();
    g.setPositions(arr);
    target.geometry = g;
    target.visible = true;
  }

  setEdgeOverlay(selected: EdgeRef[], hover: EdgeRef | null) {
    this.setLineOverlay(this.selectedEdges, selected);
    this.setLineOverlay(this.hoverEdge, hover ? [hover] : []);
    this.invalidate();
  }

  // Repair candidates refer to the history prefix. Highlight only exact
  // names still visible in this revision, never a nearby coplanar region.
  previewReferences(targets: ReferenceTarget[]) {
    if (!targets.length) { this.setSelection(this.selectedItems); return 0; }
    const wanted = new Set(targets.map(t=>t.id)), shown = new Set<string>();
    const faces: number[] = [], edges: number[] = [], vertices: number[] = [];
    const shownBodies = new Set<string>();
    for (const b of this.bodyCache) {
      if (b.hidden || this.visibility.hiddenIds.has(b.id) || b.surfaceId || this.bodyAppearances.get(b.id)?.visible === false) continue;
      shownBodies.add(b.id);
      for (const face of b.faceGroups) {
        if (!face.topoId || !wanted.has(face.topoId)) continue;
        shown.add(face.topoId);
        for (const x of face.positions) faces.push(x);
      }
      for (const {a,b:end,topoId} of b.edgeSegments) {
        if (!topoId || !wanted.has(topoId)) continue;
        shown.add(topoId);
        edges.push(a.x,a.y,a.z,end.x,end.y,end.z);
      }
    }
    for (const t of targets) {
      if (t.geometry !== "vertex" || !t.displayBodyId || !shownBodies.has(t.displayBodyId)) continue;
      vertices.push(t.point.x, t.point.y, t.point.z);
      shown.add(t.id);
    }
    this.setVertexOverlay(vertices);
    this.selectedFaceMesh.visible = faces.length > 0;
    if (faces.length) this.setFaceHighlight(this.selectedFaceMesh, new Float32Array(faces));
    this.selectedEdges.visible = edges.length > 0;
    if (edges.length) {
      this.selectedEdges.geometry.dispose();
      this.selectedEdges.geometry = new LineSegmentsGeometry().setPositions(edges);
    }
    this.invalidate();
    return shown.size;
  }

  setSelection(items: SelectionItem[]) {
    const center = this.sketchModelCenter;
    if (center && items.some(item => item.kind === "vertex" && item.id === center.id && item.bodyId === center.bodyId)) {
      this.clearSketchModelCenter();
    }
    this.selectedItems = [...items];
    const edges: { edgeRef: EdgeRef; bodyId?: string; topoId?: string }[] = [];
    const asmEdgeSegs: number[] = [];
    const facePositions: number[] = [];
    const highlighted = new Set<Float32Array>();
    const verts: number[] = [];
    const planeKeys = new Set<string>();
    const sketchIds: string[] = [];
    const compIds: string[] = [];

    for (const item of items) {
      if (item.kind === "component" && (item.componentId || item.id)) {
        compIds.push(item.componentId ?? item.id);
      } else if (item.kind === "edge" && item.edgeRef) {
        if (this.isAssemblyMode() && item.componentId) {
          const segs = this.assemblyLayer.getEdgeWorldSegments(item.componentId, item.topoId ?? item.edgeRef.topoId, item.bodyId);
          if (segs.length >= 6) {
            for (let i = 0; i < segs.length; i++) asmEdgeSegs.push(segs[i]!);
          } else {
            asmEdgeSegs.push(
              item.edgeRef.a.x, item.edgeRef.a.y, item.edgeRef.a.z,
              item.edgeRef.b.x, item.edgeRef.b.y, item.edgeRef.b.z,
            );
          }
        } else {
          edges.push({ edgeRef: item.edgeRef, bodyId: item.bodyId, topoId: item.topoId });
        }
      } else if ((item.kind === "vertex" || item.kind === "origin") && item.point) {
        verts.push(item.point.x, item.point.y, item.point.z);
      } else if (item.kind === "surface") {
        const sheet = this.bodyCache.find(b => b.surfaceId === item.id && b.mesh.visible);
        if (sheet) {
          for (const x of sheet.mesh.geometry.getAttribute("position").array) facePositions.push(x);
        }
      } else if (item.kind === "face") {
        if (this.isAssemblyMode() && item.componentId) {
          const pos = this.assemblyLayer.getFaceWorldPositions(item.componentId, item.bodyId, item.faceId, item.topoId ?? item.faceRef?.topoId);
          if (pos) {
            for (let i = 0; i < pos.length; i++) facePositions.push(pos[i]!);
          }
        } else {
          const body = this.bodyCache.find((b) => b.id === item.bodyId);
          let fg = body && item.faceId !== undefined ? body.faceGroups[item.faceId] : undefined;
          if (!fg && body && item.faceRef) {
            fg = this.findMatchingFaceGroup(body, item.faceRef);
          }
          if (fg) {
            const span = fg.regionPositions ?? fg.positions;
            if (highlighted.has(span)) continue;
            highlighted.add(span);
            for (let i = 0; i < span.length; i++) facePositions.push(span[i]!);
          }
        }
      } else if (item.kind === "plane" && item.planeKey) {
        planeKeys.add(item.planeKey);
      } else if (item.kind === "sketchEntity" && item.entityId) {
        sketchIds.push(item.entityId);
      }
    }

    if (this.isAssemblyMode() && asmEdgeSegs.length >= 6) {
      this.selectedEdges.geometry.dispose();
      const g = new LineSegmentsGeometry();
      g.setPositions(asmEdgeSegs);
      this.selectedEdges.geometry = g;
      this.selectedEdges.visible = true;
    } else {
      this.setLineOverlay(this.selectedEdges, edges);
    }
    if (this.isAssemblyMode() && compIds.length > 0) {
      this.assemblyLayer.highlightComponents(compIds);
    }
    if (facePositions.length >= 9) {
      this.setFaceHighlight(this.selectedFaceMesh, new Float32Array(facePositions));
    } else {
      this.selectedFaceMesh.visible = false;
    }
    this.setVertexOverlay(verts);
    this.selectedPlaneKeys = planeKeys;
    this.syncPlaneAndAxisVisibility();
    this.setHighlightSketchEntities(sketchIds, this.hoverSketchId, this.snap?.sketch, this.hoverSketchPoint);
    this.invalidate();
  }

  private setVertexOverlay(verts: number[]) {
    this.selectedVertices.visible = verts.length >= 3;
    if (!this.selectedVertices.visible) return;
    this.selectedVertices.geometry.dispose();
    const geometry = new THREE.BufferGeometry();
    geometry.setAttribute("position", new THREE.Float32BufferAttribute(verts, 3));
    this.selectedVertices.geometry = geometry;
  }

  private findMatchingFaceGroup(body: BuiltBody, ref: FaceRef): BodyFaceGroup | undefined {
    const rn = new THREE.Vector3(ref.normal.x, ref.normal.y, ref.normal.z).normalize();
    const rp = new THREE.Vector3(ref.point.x, ref.point.y, ref.point.z);
    let best: BodyFaceGroup | undefined;
    let bestDist = Infinity;
    for (const fg of body.faceGroups) {
      if (fg.normal.dot(rn) < 0.995) continue;
      const planeOff = Math.abs(fg.center.clone().sub(rp).dot(fg.normal));
      if (planeOff > 1.0) continue;
      const d = fg.center.distanceTo(rp);
      if (d < bestDist) { bestDist = d; best = fg; }
    }
    return best;
  }

  setHighlightSketchEntities(selectedIds: string[], hoverId: string | null, sk = this.snap?.sketch, hoverPoint?: number) {
    this.selectedSketchIds = selectedIds;
    this.hoverSketchId = hoverId;
    this.hoverSketchPoint = hoverPoint;
    if (!sk) {
      this.sketchSelectedLines.visible = false;
      this.sketchHoverLines.visible = false;
      this.sketchSelectPts.visible = false;
      this.sketchHoverPts.visible = false;
      this.invalidate();
      return;
    }
    const buildFor = (ids: string[], lineObj: LineSegments2, ptsObj: THREE.Points, items: SelectionItem[] = []) => {
      const segs: number[] = [];
      const ptArr: number[] = [];
      const entities = entitiesOf(sk);
      for (const item of items) {
        if (item.kind !== "sketchPoint" || item.sketchId !== sk.id || item.pointIndex === undefined) continue;
        const p = item.entityId === "" && item.pointIndex === 0
          ? { x: 0, y: 0 }
          : entities.find((e) => e.id === item.entityId)?.pts[item.pointIndex];
        if (!p) continue;
        const w = this.toWorld(sk, p);
        ptArr.push(w.x, w.y, w.z);
      }
      for (const id of ids) {
        const e = entities.find((x) => x.id === id);
        if (!e) continue;
        if (e.kind === "point") {
          for (const p of e.pts) {
            const w = this.toWorld(sk, p);
            ptArr.push(w.x, w.y, w.z);
          }
          continue;
        }
        const pts = this.entityPoints(sk, e);
        for (let i = 0; i + 1 < pts.length; i++) {
          const w0 = this.toWorld(sk, pts[i]!);
          const w1 = this.toWorld(sk, pts[i + 1]!);
          segs.push(w0.x, w0.y, w0.z, w1.x, w1.y, w1.z);
        }
      }
      if (segs.length >= 6) {
        lineObj.geometry.dispose();
        const g = new LineSegmentsGeometry();
        g.setPositions(segs);
        lineObj.geometry = g;
        lineObj.visible = true;
      } else {
        lineObj.visible = false;
      }
      if (ptArr.length >= 3) {
        ptsObj.geometry.dispose();
        const pg = new THREE.BufferGeometry();
        pg.setAttribute("position", new THREE.Float32BufferAttribute(ptArr, 3));
        ptsObj.geometry = pg;
        ptsObj.visible = true;
      } else {
        ptsObj.visible = false;
      }
    };

    buildFor(selectedIds, this.sketchSelectedLines, this.sketchSelectPts, this.selectedItems);
    const center = this.sketchCenterHint;
    const centerItems: SelectionItem[] = center ? [{
      kind: "sketchPoint", id: `${center}:0`, entityId: center, pointIndex: 0, sketchId: sk.id,
    }] : [];
    if (hoverId !== null && hoverPoint !== undefined && !(hoverId === center && hoverPoint === 0)) {
      centerItems.push({ kind: "sketchPoint", id:hoverId+":"+hoverPoint, entityId:hoverId, pointIndex:hoverPoint, sketchId:sk.id });
    }
    buildFor(hoverId && hoverPoint === undefined ? [hoverId] : [], this.sketchHoverLines, this.sketchHoverPts, centerItems);
    this.invalidate();
  }

  setSketchCenterHint(id: string | null) {
    this.sketchCenterHint = id;
    this.setHighlightSketchEntities(this.selectedSketchIds, this.hoverSketchId, this.snap?.sketch, this.hoverSketchPoint);
  }

  // ---- Snapshot & Scene Rebuilding ----

  onSnapshot(cb: (snap: SnapshotEx) => void) {
    this.snapshotHooks.push(cb);
  }

  releaseDisplay() {
    this.setPlanePreview([]);
    if (!this.snap) return;
    this.cancelComponentDrag();
    this.hasDragPreview = false;
    this.clearBodies();
    this.assemblyLayer.clearComponents();
    this.pendingBounds.clear();
    this.hiddenPreview.hide();
    this.lastBodyRev=null;
    this.snap=null;
  }

  refreshGeometry(snap:SnapshotEx) {
    if (this.snap!==snap) {
      if (!this.snap?.assembly || !this.snap.bodiesOmitted || this.snap.docId!==snap.docId || this.snap.bodyRev!==snap.bodyRev) return;
      snap=this.snap;
    }
    this.otherFaces.restore();
    this.pendingBounds.update(snap);
    if (snap.assembly) {
      const theme=SCENE_THEMES[resolveSceneThemeKey(this.scenePreset)];
      this.assemblyLayer.update(isolationAssembly(snap.assembly, snap.isolation),false,this.style,theme.hlvFill,this.sectionCfg?.enabled?[this.sectionClipPlane]:null);
    } else {
      this.rebuildBodies(snap);
      this.setSelection(this.selectedItems);
    }
    this.refreshDepthBounds();
    this.refreshHiddenPreview();
    if (this.sectionCfg) this.updateSectionGeometry();
    this.invalidate();
  }

  setSnapshot(snap: SnapshotEx, colors?: Record<string, string>) {
    this.hoverPreview.cancel();
    this.otherFaces.restore();
    if (this.compDrag && (this.snap?.docId !== snap.docId || this.snap?.revision !== snap.revision)) {
      this.cancelInteraction();
    }
    if (this.snap?.docId !== snap.docId) {
      this.hiddenPreview.hide();
      this.bodyAppearances.clear();
      this.viewHistory.length = 0;
      this.pendingNavigation = null;
      this.wheelHistoryAt = -Infinity;
      this.lastZoomAnchor = null;
      this.anim = null;
      this.motion.end();
    }
    if (colors) this.syncBodyColors(colors);
    const prevBodies = this.snap?.docId === snap.docId ? this.snap?.bodies : undefined;
    const prevAsm = this.snap?.assembly;
    const prevDocType = this.lastDocType;
    const nextDocType = snap.docType || "part";
    const wasIsolated = !!this.isolatedBodies;
    this.isolatedBodies = snap.isolation && !snap.assembly ? new Set(snap.isolation.ids) : undefined;
    this.snap = snap;
    this.lastDocType = nextDocType;
    if (!snap.assembly || prevAsm!==snap.assembly) this.pendingBounds.update(snap);

    this.visibility.hiddenIds = new Set(snap.hiddenIds);
    this.applyIsolationMask();

    if (nextDocType === "assembly") {
      if (this.bodyCache.length) this.clearBodies();
      this.bodies.visible = false;
      this.edges.visible = false;
      this.sectionStencilGroup.visible = false;
      this.sketchGroup.visible = false;
      this.grid.visible = false;
      this.assemblyLayer.setVisible(true);
      this.keyLight.castShadow = false;

      const theme = SCENE_THEMES[resolveSceneThemeKey(this.scenePreset)];
      const clipPlanes = this.sectionCfg?.enabled ? [this.sectionClipPlane] : null;
      const asm = snap.assembly;
      if (asm) {
        this.assemblyLayer.update(isolationAssembly(asm, snap.isolation), !!snap.bodiesOmitted, this.style, theme.hlvFill, clipPlanes);
        if (asm !== prevAsm || this.hasDragPreview) this.refreshDepthBounds();
        this.hasDragPreview = false;
      }

      const compCount = asm?.components?.length ?? 0;
      const switchedIntoAsm = prevDocType !== "assembly" || snap.docId !== this.lastAsmDocId;
      const newlyPopulated = compCount > 0 && this.lastAsmCompCount === 0;
      this.lastAsmDocId = snap.docId;
      this.lastAsmCompCount = compCount;

      if (!snap.bodiesOmitted) {
        this.rebuildRefGeometry(snap);
        this.resizePlanesToScene();
        this.syncPlaneAndAxisVisibility();
        if ((switchedIntoAsm && compCount > 0) || newlyPopulated) {
          this.fit("all", false);
        }
      }
      this.refreshHiddenPreview();
      for (const cb of this.snapshotHooks) cb(snap);
      this.frames.request(true);
      return;
    }

    // Part / Sketch mode (100% backward-compatible)
    this.assemblyLayer.setVisible(false);
    this.bodies.visible = !this.replacingBody;
    this.edges.visible = !this.replacingBody;
    this.sectionStencilGroup.visible = true;
    this.sketchGroup.visible = true;

    const switchedBackToPart = prevDocType !== "part";
    if (prevDocType === "assembly") this.assemblyLayer.clearComponents();
    const skipBodies =
      !switchedBackToPart &&
      (((snap.bodiesOmitted || snap.bodiesUnchanged) && prevBodies !== undefined) ||
        (snap.bodyRev !== undefined && snap.bodyRev === this.lastBodyRev && prevBodies === snap.bodies));

    if (!skipBodies) {
      this.rebuildBodies(snap);
      this.refreshDepthBounds();
      this.lastBodyRev = snap.bodyRev ?? null;
      if (this.sectionCfg) this.updateSectionGeometry();
    } else {
      this.applyStyle();
      if (wasIsolated || this.isolatedBodies) this.refreshDepthBounds();
    }
    this.rebuildRefGeometry(snap);
    this.rebuildSketch(snap);
    this.resizePlanesToScene();
    this.syncPlaneAndAxisVisibility();
    this.refreshHiddenPreview();
    for (const cb of this.snapshotHooks) cb(snap);
    this.frames.request(true);
  }

  private rebuildRefGeometry(snap: SnapshotEx) {
    // Sync dynamic user Reference Planes
    const custom = snap.refPlanes ?? [];
    for (let i = this.planeEntries.length - 1; i >= 0; i--) {
      const p = this.planeEntries[i]!;
      if (p.isStandard) continue;
      this.removePlaneEntry(p);
      this.planeEntries.splice(i, 1);
    }
    this.planes = this.planeEntries.map((p) => p.mesh);
    this.planeLabels = this.planeEntries.map((p) => ({ key: p.key, name: p.name, mesh: p.mesh }));
    for (const rp of custom) {
      const plane: Plane = rp.plane ?? {
        origin: rp.origin ?? { x: 0, y: 0, z: 0 },
        xdir: rp.xdir ?? { x: 1, y: 0, z: 0 },
        ydir: rp.ydir ?? { x: 0, y: 1, z: 0 },
      };
      const entry = this.createPlaneEntry(rp.id, rp.name, plane, rp.size ?? 140, false);
      this.planeEntries.push(entry);
      this.planes.push(entry.mesh);
      this.planeLabels.push({ key: rp.id, name: rp.name, mesh: entry.mesh });
    }

    // Sync Reference Axes
    for (const a of this.axisEntries) {
      this.helpers.remove(a.line);
      a.line.geometry.dispose();
      (a.line.material as THREE.Material).dispose();
    }
    this.axisEntries = [];
    for (const ax of snap.refAxes ?? []) {
      const o = new THREE.Vector3(ax.origin.x, ax.origin.y, ax.origin.z);
      const d = new THREE.Vector3(ax.dir.x, ax.dir.y, ax.dir.z).normalize();
      const a = o.clone().addScaledVector(d, -120);
      const b = o.clone().addScaledVector(d, 120);
      const geo = new THREE.BufferGeometry().setFromPoints([a, b]);
      const mat = new THREE.LineDashedMaterial({ color: "#b6821c", dashSize: 4, gapSize: 3, transparent: true, opacity: 0.85 });
      const line = new THREE.Line(geo, mat);
      line.computeLineDistances();
      this.helpers.add(line);
      this.axisEntries.push({ id: ax.id, name: ax.name, origin: o, dir: d, line });
    }

    // port-part-adv: Sync 3D Curves (Helix/Spiral, Projected, Composite) in distinct SolidWorks royal blue
    this.rebuildCurves3D(snap);
  }

  private rebuildCurves3D(snap: SnapshotEx) {
    while (this.curves3dGroup.children.length > 0) {
      const ch = this.curves3dGroup.children[0]!;
      this.curves3dGroup.remove(ch);
      if ((ch as THREE.Line).geometry) (ch as THREE.Line).geometry.dispose();
      const mat = (ch as THREE.Line).material;
      if (mat && !Array.isArray(mat)) mat.dispose();
    }
    const curves = snap.curves3d ?? [];
    for (const c of curves) {
      if (!c || c.hidden || !c.points || c.points.length < 2) continue;
      if (this.visibility.hiddenIds.has(`curve3d:${c.id}`)) continue;
      const pts = c.points.map((p) => new THREE.Vector3(p.x, p.y, p.z));
      if (c.closed && pts.length >= 3) pts.push(pts[0]!.clone());
      const geo = new THREE.BufferGeometry().setFromPoints(pts);
      const mat = new THREE.LineBasicMaterial({ color: "#0b6bcb", transparent: true, opacity: 0.96 });
      const line = new THREE.Line(geo, mat);
      line.userData = { kind: "curve3d", curveId: c.id, name: c.name };
      line.renderOrder = 6;
      this.curves3dGroup.add(line);
    }
  }

  // port-part-adv: Draft Analysis green/yellow/red face overlay
  setDraftAnalysis(result: DraftAnalysisResult | null) {
    this.draftAnalysis = result;
    this.rebuildDraftOverlay();
    this.invalidate();
  }

  private rebuildDraftOverlay() {
    while (this.draftOverlayGroup.children.length > 0) {
      const ch = this.draftOverlayGroup.children[0] as THREE.Mesh;
      this.draftOverlayGroup.remove(ch);
      ch.geometry.dispose();
      (ch.material as THREE.Material).dispose();
    }
    const res = this.draftAnalysis;
    if (!res || !res.faces?.length) return;

    const colorMap: Record<string, [number, number, number]> = {
      positive: [0.133, 0.694, 0.298],       // SolidWorks Green #22b14c
      requires_draft: [0.976, 0.780, 0.086], // SolidWorks Yellow #f9c716
      negative: [0.898, 0.224, 0.208],       // SolidWorks Red #e53935
    };
    const byBody = new Map<string, DraftAnalysisResult["faces"]>();
    for (const f of res.faces) {
      const arr = byBody.get(f.bodyId) ?? [];
      arr.push(f);
      byBody.set(f.bodyId, arr);
    }
    for (const b of this.bodyCache) {
      const faces = byBody.get(b.id);
      if (!faces?.length) continue;
      const posAttr = b.mesh.geometry.getAttribute("position") as THREE.BufferAttribute | undefined;
      const nrmAttr = b.mesh.geometry.getAttribute("normal") as THREE.BufferAttribute | undefined;
      if (!posAttr) continue;
      const triTotal = Math.floor(posAttr.count / 3);
      const colors = new Float32Array(posAttr.count * 3);
      for (let i = 0; i < posAttr.count; i++) {
        colors[i * 3] = 0.75;
        colors[i * 3 + 1] = 0.78;
        colors[i * 3 + 2] = 0.82;
      }
      for (const f of faces) {
        const rgb = colorMap[f.status] ?? [0.8, 0.8, 0.8];
        const end = Math.min(triTotal, f.triStart + f.triCount);
        for (let ti = Math.max(0, f.triStart); ti < end; ti++) {
          for (let k = 0; k < 3; k++) {
            const vi = ti * 3 + k;
            colors[vi * 3] = rgb[0];
            colors[vi * 3 + 1] = rgb[1];
            colors[vi * 3 + 2] = rgb[2];
          }
        }
      }
      const geo = new THREE.BufferGeometry();
      geo.setAttribute("position", posAttr.clone());
      if (nrmAttr) geo.setAttribute("normal", nrmAttr.clone());
      geo.setAttribute("color", new THREE.BufferAttribute(colors, 3));
      const mat = new THREE.MeshStandardMaterial({
        vertexColors: true,
        roughness: 0.45,
        metalness: 0.08,
        side: THREE.DoubleSide,
        polygonOffset: true,
        polygonOffsetFactor: -1,
        polygonOffsetUnits: -2,
      });
      const overlay = new THREE.Mesh(geo, mat);
      overlay.renderOrder = 2;
      this.draftOverlayGroup.add(overlay);
    }
  }

  // port-part-adv: Zebra Stripes & Curvature Shading evaluation modes
  setEvalShadingMode(mode: EvalShadingMode) {
    if (this.evalShadingMode === mode) return;
    this.evalShadingMode = mode;
    this.applyStyle();
    this.applyEvalShading();
    this.invalidate();
  }

  getEvalShadingMode(): EvalShadingMode {
    return this.evalShadingMode;
  }

  private ensureZebraMaterial(): THREE.ShaderMaterial {
    if (!this.zebraMaterial) {
      this.zebraMaterial = new THREE.ShaderMaterial({
        side: THREE.DoubleSide,
        uniforms: { uFreq: { value: 26.0 } },
        vertexShader: `
          varying vec3 vViewNormal;
          varying vec3 vViewPos;
          void main() {
            vec4 mvPos = modelViewMatrix * vec4(position, 1.0);
            vViewPos = -mvPos.xyz;
            vViewNormal = normalize(normalMatrix * normal);
            gl_Position = projectionMatrix * mvPos;
          }
        `,
        fragmentShader: `
          uniform float uFreq;
          varying vec3 vViewNormal;
          varying vec3 vViewPos;
          void main() {
            vec3 N = normalize(gl_FrontFacing ? vViewNormal : -vViewNormal);
            vec3 V = normalize(vViewPos);
            vec3 R = reflect(-V, N);
            float stripe = sin(R.y * uFreq + R.x * 4.0);
            float band = smoothstep(-0.12, 0.12, stripe);
            vec3 col = mix(vec3(0.08, 0.09, 0.11), vec3(0.96, 0.97, 0.99), band);
            gl_FragColor = vec4(col, 1.0);
          }
        `,
      });
    }
    return this.zebraMaterial;
  }

  private buildCurvatureColors(geo: THREE.BufferGeometry): THREE.BufferAttribute {
    const pos = geo.getAttribute("position") as THREE.BufferAttribute;
    const nrm = geo.getAttribute("normal") as THREE.BufferAttribute;
    const count = pos.count;
    const colors = new Float32Array(count * 3);
    const curvVals = new Float32Array(count);
    const triCount = Math.floor(count / 3);
    for (let t = 0; t < triCount; t++) {
      const i0 = t * 3, i1 = t * 3 + 1, i2 = t * 3 + 2;
      const p0 = new THREE.Vector3(pos.getX(i0), pos.getY(i0), pos.getZ(i0));
      const p1 = new THREE.Vector3(pos.getX(i1), pos.getY(i1), pos.getZ(i1));
      const p2 = new THREE.Vector3(pos.getX(i2), pos.getY(i2), pos.getZ(i2));
      const n0 = new THREE.Vector3(nrm.getX(i0), nrm.getY(i0), nrm.getZ(i0));
      const n1 = new THREE.Vector3(nrm.getX(i1), nrm.getY(i1), nrm.getZ(i1));
      const n2 = new THREE.Vector3(nrm.getX(i2), nrm.getY(i2), nrm.getZ(i2));
      const k01 = n1.clone().sub(n0).length() / Math.max(0.5, p1.distanceTo(p0));
      const k12 = n2.clone().sub(n1).length() / Math.max(0.5, p2.distanceTo(p1));
      const k20 = n0.clone().sub(n2).length() / Math.max(0.5, p0.distanceTo(p2));
      const kAvg = (k01 + k12 + k20) / 3;
      curvVals[i0] = curvVals[i1] = curvVals[i2] = kAvg;
    }
    // Map curvature -> SolidWorks rainbow (blue flat -> cyan -> green -> yellow -> red high)
    for (let i = 0; i < count; i++) {
      const t = Math.min(1, Math.max(0, curvVals[i]! / 0.25));
      let r = 0, g = 0, b = 0;
      if (t < 0.25) {
        const s = t / 0.25;
        r = 0.12; g = 0.35 + 0.55 * s; b = 0.92;
      } else if (t < 0.5) {
        const s = (t - 0.25) / 0.25;
        r = 0.12 + 0.15 * s; g = 0.90; b = 0.92 * (1 - s);
      } else if (t < 0.75) {
        const s = (t - 0.5) / 0.25;
        r = 0.27 + 0.70 * s; g = 0.90 - 0.10 * s; b = 0.08;
      } else {
        const s = (t - 0.75) / 0.25;
        r = 0.97; g = 0.80 * (1 - s) + 0.12 * s; b = 0.08;
      }
      colors[i * 3] = r;
      colors[i * 3 + 1] = g;
      colors[i * 3 + 2] = b;
    }
    return new THREE.BufferAttribute(colors, 3);
  }

  private applyEvalShading() {
    for (const b of this.bodyCache) {
      let base = this.baseBodyMats.get(b.mesh);
      if (!base && b.mesh.material instanceof THREE.MeshStandardMaterial) {
        base = b.mesh.material;
        this.baseBodyMats.set(b.mesh, base);
      }
      if (!base) continue;
      if (b.mesh.material !== base && b.mesh.material !== this.zebraMaterial) (b.mesh.material as THREE.Material).dispose();
      if (this.evalShadingMode === "zebra") {
        b.mesh.material = this.ensureZebraMaterial();
      } else if (this.evalShadingMode === "curvature") {
        b.curvatureColors ??= this.buildCurvatureColors(b.mesh.geometry);
        b.mesh.geometry.setAttribute("color", b.curvatureColors);
        b.mesh.material = new THREE.MeshStandardMaterial({
          vertexColors: true,
          roughness: 0.4,
          metalness: 0.1,
          side: THREE.DoubleSide,
        });
      } else {
        if (b.importedColors) b.mesh.geometry.setAttribute("color", b.importedColors);
        b.mesh.material = base;
      }
    }
  }

  private resizePlanesToScene() {
    const box = this.modelBounds();
    let size = 140;
    if (box) {
      const sz = box.getSize(new THREE.Vector3());
      size = clamp(Math.max(sz.x, sz.y, sz.z) * 1.45, 100, 1200);
    }
    for (const p of this.planeEntries) {
      if (p.isStandard) this.positionPlaneEntry(p, size);
    }
  }

  private clearBodies(keep = new Set<BodyView>()): Map<BodyView,BuiltBody> {
    const cached = new Map<BodyView,BuiltBody>();
    for (const b of this.bodyCache) {
      const source = this.builtSources.get(b);
      if (source && keep.has(source)) { cached.set(source,b); continue; }
      b.mesh.geometry.dispose();
      const base = this.baseBodyMats.get(b.mesh);
      base?.dispose();
      if (b.mesh.material !== base && b.mesh.material !== this.zebraMaterial) (b.mesh.material as THREE.Material).dispose();
      if (b.stencilBack) { b.stencilBack.geometry.dispose(); (b.stencilBack.material as THREE.Material).dispose(); }
      if (b.stencilFront) { b.stencilFront.geometry.dispose(); (b.stencilFront.material as THREE.Material).dispose(); }
      if (b.sharpEdges) { b.sharpEdges.geometry.dispose(); b.sharpEdges.material.dispose(); }
      if (b.hiddenEdges) { b.hiddenEdges.geometry.dispose(); (b.hiddenEdges.material as THREE.Material).dispose(); }
      if (b.silhouetteLines) { b.silhouetteLines.geometry.dispose(); (b.silhouetteLines.material as THREE.Material).dispose(); }
    }
    this.bodyCache = [];
    this.bodies.clear();
    this.edges.clear();
    this.sectionStencilGroup.clear();
    return cached;
  }

  private rebuildBodies(snap: SnapshotEx) {
    this.clearHover();
    const visible = [...snap.bodies, ...(snap.surfaces ?? [])].filter(b=>!b.deferred);
    const cached = this.clearBodies(new Set(visible));
    for (const b of visible) {
      const built = cached.get(b) ?? this.buildBodyObject(b.surface
        ? { ...b, appearance: { color: b.color, metalness: 0.24, roughness: 0.38 } }
        : (b.color || b.opacity) ? { ...b, appearance: { color: b.color || undefined, opacity: b.opacity || undefined } } : b); // port-part-adv
      this.builtSources.set(built,b);
      this.bodyCache.push(built);
      this.bodies.add(built.mesh);
      if (built.stencilBack) this.sectionStencilGroup.add(built.stencilBack);
      if (built.stencilFront) this.sectionStencilGroup.add(built.stencilFront);
      if (built.sharpEdges) this.edges.add(built.sharpEdges);
      if (built.hiddenEdges) this.edges.add(built.hiddenEdges);
      if (built.silhouetteLines) this.edges.add(built.silhouetteLines);
    }
    this.silhouetteDirty = true;
    this.lastHoverKey = "";
    this.cachedCursorPick = null;
    this.lastZoomAnchor = null;
    this.applyStyle();
    this.applyEvalShading(); // port-part-adv
    this.rebuildDraftOverlay(); // port-part-adv
  }

  private buildBodyObject(b: BodyViewEx): BuiltBody {
    const topo = buildBodyTopology(b);
    // Uniform STEP colors already use the normal body material.
    let importedColors: THREE.BufferAttribute | undefined;
    if (b.faceGroups?.some(f => f.color && f.color !== b.color)) {
      const colors = new Float32Array(topo.positions.length);
      const fallback = b.color || SCENE_THEMES[resolveSceneThemeKey(this.scenePreset)].bodyColor;
      const rgb = new THREE.Color();
      for (const face of b.faceGroups) {
        rgb.set(face.color || fallback);
        const end = (face.triStart + face.triCount) * 9;
        for (let i = face.triStart * 9; i < end; i += 3) rgb.toArray(colors, i);
      }
      importedColors = new THREE.BufferAttribute(colors, 3);
    }
    const geo = new THREE.BufferGeometry();
    geo.setAttribute("position", new THREE.BufferAttribute(topo.positions, 3));
    geo.setAttribute("normal", new THREE.BufferAttribute(topo.smoothNormals, 3));
    geo.computeBoundingSphere();
    geo.computeBoundingBox();

    const mat = bodyMaterial(this.finishFor(b.id, !!b.surface));
    const mesh = new THREE.Mesh(geo, mat);
    indexBodyForPicking(mesh);
    this.baseBodyMats.set(mesh, mat); // port-part-adv
    mesh.userData.bodyId = b.id;

    // Stencil meshes for real-time Section View solid caps (depthTest: false per Three.js clipping stencil)
    const stencilBack = b.surface ? undefined : new THREE.Mesh(
      geo,
      new THREE.MeshBasicMaterial({
        side: THREE.BackSide, colorWrite: false, depthWrite: false, depthTest: false,
        stencilWrite: true, stencilRef: 0,
        stencilFunc: THREE.AlwaysStencilFunc,
        stencilZPass: THREE.IncrementWrapStencilOp,
      }),
    );
    if (stencilBack) {
      stencilBack.renderOrder = 1;
      stencilBack.visible = false;
    }

    const stencilFront = b.surface ? undefined : new THREE.Mesh(
      geo,
      new THREE.MeshBasicMaterial({
        side: THREE.FrontSide, colorWrite: false, depthWrite: false, depthTest: false,
        stencilWrite: true, stencilRef: 0,
        stencilFunc: THREE.AlwaysStencilFunc,
        stencilZPass: THREE.DecrementWrapStencilOp,
      }),
    );
    if (stencilFront) {
      stencilFront.renderOrder = 1;
      stencilFront.visible = false;
    }

    let sharpEdges: LineSegments2 | null = null;
    let hiddenEdges: THREE.LineSegments | null = null;
    if (topo.sharpPositions.length >= 6) {
      const segGeo = new LineSegmentsGeometry();
      segGeo.setPositions(topo.sharpPositions);
      const segMat = new LineMaterial({
        color: "#2c343d", linewidth: 1.5, transparent: true, opacity: 0.92, resolution: this.resolution,
      });
      sharpEdges = new LineSegments2(segGeo, segMat);
      sharpEdges.renderOrder = 3;
      sharpEdges.frustumCulled = false;

      const hGeo = new THREE.BufferGeometry();
      hGeo.setAttribute("position", new THREE.Float32BufferAttribute(topo.sharpPositions, 3));
      const hMat = new THREE.LineDashedMaterial({
        color: "#74808c", dashSize: 3.5, gapSize: 2.5, transparent: true, opacity: 0.65,
        depthFunc: THREE.GreaterDepth, depthWrite: false,
      });
      hiddenEdges = new THREE.LineSegments(hGeo, hMat);
      hiddenEdges.computeLineDistances();
      hiddenEdges.renderOrder = 3;
      hiddenEdges.visible = false;
    }

    let silhouetteLines: THREE.LineSegments | null = null;
    let silhouetteAttr: THREE.BufferAttribute | null = null;
    if (topo.smoothEdges.length > 0) {
      const sGeo = new THREE.BufferGeometry();
      const sBuf = new Float32Array(topo.smoothEdges.length * 6);
      silhouetteAttr = new THREE.BufferAttribute(sBuf, 3);
      silhouetteAttr.setUsage(THREE.DynamicDrawUsage);
      sGeo.setAttribute("position", silhouetteAttr);
      sGeo.setDrawRange(0, 0);
      silhouetteLines = new THREE.LineSegments(
        sGeo,
        new THREE.LineBasicMaterial({ color: "#2c343d", transparent: true, opacity: 0.9 }),
      );
      silhouetteLines.renderOrder = 3;
      silhouetteLines.frustumCulled = false;
    }

    return {
      id: b.id,
      importedColors,
      surfaceId: b.surface ? b.featureId : undefined,
      mesh,
      stencilBack,
      stencilFront,
      sharpEdges,
      hiddenEdges,
      silhouetteLines,
      silhouetteAttr,
      faceGroups: topo.faceGroups,
      triToFace: topo.triToFace,
      edgeSegments: topo.edgeSegments,
      vertices: topo.vertices,
      projectionEdges: b.edgeGroups ?? [],
      smoothEdges: topo.smoothEdges,
      appearance: b.appearance,
      hidden: b.hidden,
    };
  }

  setDisplayStyle(style: DisplayStyle) {
    if (this.style === style) return;
    this.style = style;
    this.applyStyle();
    this.invalidate();
  }

  private finishFor(id: string, surface: boolean) {
    if (surface || this.isAssemblyMode()) return undefined;
    const override = this.snap?.bodyMaterials?.[id];
    return override ? this.snap?.materialSpecs?.[override] : this.snap?.material;
  }

  private applyStyle() {
    const theme = SCENE_THEMES[resolveSceneThemeKey(this.scenePreset)];
    const nativeDark = this.isNativeDark();
    const hlvFillColor = this.nativeThemeEnabled ? (nativeDark ? "#252a33" : "#f2f5f9") : theme.hlvFill;
    const defaultBodyColor = this.nativeThemeEnabled ? (nativeDark ? "#a6b7c8" : "#c5cfd8") : theme.bodyColor;
    const wireEdgeColor = this.nativeThemeEnabled ? (nativeDark ? "#d8e4f0" : "#1c232b") : "#1e252c";
    const shadedEdgeColor = this.nativeThemeEnabled ? (nativeDark ? "#222a33" : "#2b343e") : "#2f3842";
    const hiddenEdgeColor = this.nativeThemeEnabled ? (nativeDark ? "#8ea2b8" : "#6b7785") : "#74808c";
    const clipPlanes = this.sectionCfg?.enabled ? [this.sectionClipPlane] : null;
    if (this.renderer) this.renderer.localClippingEnabled = !!clipPlanes;
    const shaded = !this.isAssemblyMode() && !clipPlanes && this.evalShadingMode === "none"
      && (this.style === "shadedEdges" || this.style === "shaded");
    let hasCaster = false;

    for (const b of this.bodyCache) {
      const app = this.bodyAppearances.get(b.id);
      const finish = this.finishFor(b.id, !!b.surfaceId);
      const isHidden = b.hidden || (app?.visible ?? b.appearance?.visible) === false || this.visibility.hiddenIds.has(b.id) || (!!b.surfaceId && this.replacingSurfaces.has(b.surfaceId));
      const base = this.baseBodyMats.get(b.mesh);
      if (!base) continue;
      const lit = this.style === "shaded" || this.style === "shadedEdges";
      const focusFade = this.isolatedBodies && !this.isolatedBodies.has(b.id) && this.snap?.isolation?.mode === "transparent";
      const opacity = lit ? app?.opacity ?? finish?.opacity ?? b.appearance?.opacity : 1;
      const mat = applyFinish(base, finish, this.reflection, lit, focusFade ? Math.min(.32, opacity ?? 1) : opacity);
      if (mat !== base) {
        this.baseBodyMats.set(b.mesh, mat);
        if (b.mesh.material === base) b.mesh.material = mat;
      }

      b.mesh.visible = !isHidden && this.style !== "wire";
      if (b.stencilBack) {
        const smat = b.stencilBack.material as THREE.Material;
        const wasClipped = !!smat.clippingPlanes;
        b.stencilBack.visible = !isHidden && !!clipPlanes && this.style !== "wire";
        smat.clippingPlanes = clipPlanes;
        if (wasClipped !== !!clipPlanes) smat.needsUpdate = true;
      }
      if (b.stencilFront) {
        const smat = b.stencilFront.material as THREE.Material;
        const wasClipped = !!smat.clippingPlanes;
        b.stencilFront.visible = !isHidden && !!clipPlanes && this.style !== "wire";
        smat.clippingPlanes = clipPlanes;
        if (wasClipped !== !!clipPlanes) smat.needsUpdate = true;
      }

      const wasClipped = !!mat.clippingPlanes;
      const useColors = !!b.importedColors && !app?.color && !finish
        && this.style !== "hlv" && this.style !== "hidden";
      if (mat.vertexColors !== useColors) {
        mat.vertexColors = useColors;
        mat.needsUpdate = true;
      }
      if (this.style === "hlv" || this.style === "hidden") {
        // Pure paper-white fill (no light shading) so HLV/Hidden look like crisp CAD drawings
        mat.color.set(hlvFillColor);
        mat.emissive.set(hlvFillColor);
        mat.emissiveIntensity = 0.72;
      } else {
        mat.color.set(useColors ? "#ffffff" : app?.color ?? finish?.color ?? b.appearance?.color ?? defaultBodyColor);
        mat.emissive.set("#000000");
        mat.emissiveIntensity = 0;
        if (!finish) {
          mat.metalness = b.appearance?.metalness ?? 0.22;
          mat.roughness = b.appearance?.roughness ?? 0.42;
        }
      }
      const casts = shaded && b.mesh.visible && !b.surfaceId && !mat.transparent;
      if (b.mesh.castShadow !== casts) this.keyLight.shadow.needsUpdate = true;
      b.mesh.castShadow = b.mesh.receiveShadow = casts;
      hasCaster ||= casts;

      mat.clippingPlanes = clipPlanes;
      if (wasClipped !== !!clipPlanes) mat.needsUpdate = true;

      if (b.sharpEdges) {
        const wasClipped = !!b.sharpEdges.material.clippingPlanes;
        b.sharpEdges.visible = !isHidden && this.style !== "shaded";
        b.sharpEdges.material.color.set(this.style === "wire" || this.style === "hlv" || this.style === "hidden" ? wireEdgeColor : shadedEdgeColor);
        b.sharpEdges.material.linewidth = this.style === "wire" ? 1.35 : 1.55;
        b.sharpEdges.material.clippingPlanes = clipPlanes;
        if (wasClipped !== !!clipPlanes) b.sharpEdges.material.needsUpdate = true;
      }
      if (b.hiddenEdges) {
        const hmat = b.hiddenEdges.material as THREE.LineDashedMaterial;
        const wasClipped = !!hmat.clippingPlanes;
        b.hiddenEdges.visible = !isHidden && this.style === "hidden";
        hmat.color.set(hiddenEdgeColor);
        hmat.clippingPlanes = clipPlanes;
        if (wasClipped !== !!clipPlanes) hmat.needsUpdate = true;
      }
      if (b.silhouetteLines) {
        const visible = !isHidden && this.style !== "shaded";
        if (visible && !b.silhouetteLines.visible) this.silhouetteDirty = true;
        b.silhouetteLines.visible = visible;
        const smat = b.silhouetteLines.material as THREE.LineBasicMaterial;
        const wasClipped = !!smat.clippingPlanes;
        smat.color.set(this.style === "wire" || this.style === "hlv" || this.style === "hidden" ? wireEdgeColor : shadedEdgeColor);
        smat.clippingPlanes = clipPlanes;
        if (wasClipped !== !!clipPlanes) smat.needsUpdate = true;
      }
    }

    for (const child of this.sketchGroup.children) {
      if (!child.userData?.clipInactiveSketch) continue;
      const mat = (child as THREE.LineSegments | LineSegments2).material as THREE.Material | undefined;
      if (!mat) continue;
      const wasClipped = !!mat.clippingPlanes;
      mat.clippingPlanes = clipPlanes;
      if (wasClipped !== !!clipPlanes) mat.needsUpdate = true;
    }

    this.keyLight.castShadow = hasCaster;
    this.sectionCapMesh.visible = !!clipPlanes && this.style !== "wire" && !this.isAssemblyMode();
    this.sectionFrameLines.visible = !!clipPlanes;
    if (this.isAssemblyMode()) {
      this.assemblyLayer.setStyle(this.style, hlvFillColor, clipPlanes);
    }
  }

  private updateSilhouettes(constrained: boolean) {
    if (!this.silhouetteDirty || this.style === "shaded" || !this.edges.visible) return;
    this.silhouetteDirty = false;
    const parallel = this.camera instanceof THREE.OrthographicCamera;
    const cam = parallel ? this.parallelEye.set(0,0,1).applyQuaternion(this.quat) : this.camera.position;
    for (const b of this.bodyCache) {
      if (!b.silhouetteLines?.visible || !b.silhouetteAttr) continue;
      if (parallel) {
        // Translation and zoom preserve silhouettes in parallel projection.
        if (b.silhouetteDirection?.equals(cam)) continue;
      }
      // Never display the previous eye's contour. Keep structural edges and
      // shaded faces, then regenerate dense contours on the idle/capture pass.
      if (constrained && this.style === "shadedEdges" && b.smoothEdges.length >= 50000) {
        b.silhouetteLines.geometry.setDrawRange(0, 0);
        b.silhouetteDirection = undefined;
        this.silhouetteDirty = true;
        continue;
      }
      if (parallel) (b.silhouetteDirection ??= new THREE.Vector3()).copy(cam);
      else b.silhouetteDirection = undefined;
      const idx = b.smoothEdges.write(cam, b.silhouetteAttr.array as Float32Array, parallel);
      b.silhouetteAttr.clearUpdateRanges();
      if (idx > 0) {
        b.silhouetteAttr.addUpdateRange(0, idx);
        b.silhouetteAttr.needsUpdate = true;
      }
      b.silhouetteLines.geometry.setDrawRange(0, idx / 3);
    }
  }

  // ---- Section View ----

  private modelBounds(): THREE.Box3 | null {
    const box = this.pendingBounds.bounds.clone();
    if (this.isAssemblyMode()) {
      this.assemblyLayer.computeWorldBounds(box);
    } else {
      for (const b of this.bodyCache) {
        if (this.isolatedBodies && this.visibility.hiddenIds.has(b.id)) continue;
        if (!b.mesh.geometry.boundingBox) b.mesh.geometry.computeBoundingBox();
        if (b.mesh.geometry.boundingBox && !b.mesh.geometry.boundingBox.isEmpty()) {
          box.union(b.mesh.geometry.boundingBox);
        }
      }
    }
    return !box.isEmpty() ? box : null;
  }

  private refreshDepthBounds() {
    this.depthBounds.makeEmpty();
    this.modelBounds()?.getBoundingSphere(this.depthBounds);
    if (!this.isAssemblyMode() && this.depthBounds.radius > 0) {
      // Fit even off-origin parts. Orbit, pan and zoom reuse the depth map.
      const { center, radius } = this.depthBounds;
      const light = this.keyLight;
      light.target.position.copy(center);
      light.position.set(1.1, 1.6, 1.4).setLength(2 * radius).add(center);
      const shadow = light.shadow;
      const r = radius * 1.02;
      Object.assign(shadow.camera, { left: -r, right: r, top: r, bottom: -r, near: radius * .9, far: radius * 3.1 });
      shadow.camera.updateProjectionMatrix();
      shadow.normalBias = 2 * r / shadow.mapSize.x;
      shadow.needsUpdate = true;
    }
    if (this.camera instanceof THREE.OrthographicCamera) this.lastCamDist = NaN;
  }

  getModelBoundsCenter(): Vec3 | null {
    const box = this.modelBounds();
    if (!box) return null;
    const c = box.getCenter(new THREE.Vector3());
    return { x: c.x, y: c.y, z: c.z };
  }

  private updateSectionGeometry() {
    if (!this.sectionCfg) return;
    const baseN = new THREE.Vector3(this.sectionCfg.normal.x, this.sectionCfg.normal.y, this.sectionCfg.normal.z).normalize();
    if (baseN.lengthSq() < 0.1) baseN.set(0, 0, 1);
    this.sectionBaseNormal.copy(baseN);
    const n = this.sectionCfg.flipped ? baseN.clone().negate() : baseN.clone();
    // Three.js clippingPlane keeps points where normal·p + constant >= 0
    // We want to clip away the +n side beyond offset: normal = -n, constant = offset (or -offset if flipped)
    const clipN = n.clone().negate();
    const signedOff = this.sectionCfg.flipped ? -this.sectionCfg.offset : this.sectionCfg.offset;
    this.sectionClipPlane.set(clipN, signedOff);

    const box = this.modelBounds();
    const boxCenter = box ? box.getCenter(new THREE.Vector3()) : new THREE.Vector3();
    const boxSize = box ? box.getSize(new THREE.Vector3()) : new THREE.Vector3();
    const frameSize = box ? clamp(boxSize.length() * 1.15, 40, 2000) : 120;
    const frameCenter = boxCenter.clone().addScaledVector(n, signedOff - n.dot(boxCenter));

    const capSize = Math.max(frameSize * 2.5, 200);
    const q = new THREE.Quaternion().setFromUnitVectors(new THREE.Vector3(0, 0, 1), n);
    this.sectionFrameCenter.copy(frameCenter);
    this.sectionFrameQuat.copy(q);
    this.sectionFrameSize = frameSize;

    this.sectionCapMesh.quaternion.copy(q);
    this.sectionCapMesh.position.copy(frameCenter);
    this.sectionCapMesh.scale.set(capSize, capSize, 1);
    this.sectionFrameLines.quaternion.copy(q);
    this.sectionFrameLines.position.copy(frameCenter);
    this.sectionFrameLines.scale.set(frameSize, frameSize, 1);
  }

  private setSectionFrameHighlight(highlighted: boolean) {
    this.sectionFrameMat.color.set(highlighted ? "#ff9f2e" : "#2b7cff");
    this.sectionFrameMat.opacity = highlighted ? 0.96 : 0.72;
  }

  private showSectionDragArrow(worldPos: THREE.Vector3, dragging: boolean) {
    const q = new THREE.Quaternion().setFromUnitVectors(new THREE.Vector3(0, 0, 1), this.sectionBaseNormal);
    const s = clamp(this.distance * 0.032, 3.2, 16);
    this.sectionDragArrow.position.copy(worldPos);
    this.sectionDragArrow.quaternion.copy(q);
    this.sectionDragArrow.scale.setScalar(s);
    this.sectionDragArrowMat.color.set(dragging ? "#ff9f2e" : "#1f74d1");
    this.sectionDragArrowMat.opacity = dragging ? 0.92 : 0.85;
    this.sectionDragArrow.visible = true;
  }

  private clearSectionHover() {
    this.sectionFrameHovered = false;
    this.sectionDragArrow.visible = false;
    this.setSectionFrameHighlight(false);
  }

  private getSectionFrameBasis(): { right: THREE.Vector3; up: THREE.Vector3; half: number } {
    return {
      right: new THREE.Vector3(1, 0, 0).applyQuaternion(this.sectionFrameQuat),
      up: new THREE.Vector3(0, 1, 0).applyQuaternion(this.sectionFrameQuat),
      half: this.sectionFrameSize * 0.5,
    };
  }

  private hitTestSectionFrameEdge(x: number, y: number): THREE.Vector3 | null {
    if (!this.sectionCfg?.enabled || !this.sectionFrameLines.visible) return null;
    this.updateCamera();
    const { right, up, half } = this.getSectionFrameBasis();
    const c = this.sectionFrameCenter;
    const corners = [
      c.clone().addScaledVector(right, -half).addScaledVector(up, -half),
      c.clone().addScaledVector(right, half).addScaledVector(up, -half),
      c.clone().addScaledVector(right, half).addScaledVector(up, half),
      c.clone().addScaledVector(right, -half).addScaledVector(up, half),
    ];

    const w = this.canvas.clientWidth;
    const h = this.canvas.clientHeight;
    const nearClipZ = -Math.max(this.camera.near, 0.5);
    const invView = this.camera.matrixWorldInverse;
    const hitTolPx = 12;
    let bestDist = hitTolPx;
    let bestPoint: THREE.Vector3 | null = null;

    for (let i = 0; i < 4; i++) {
      let a = corners[i]!.clone();
      let b = corners[(i + 1) % 4]!.clone();
      const va = a.clone().applyMatrix4(invView);
      const vb = b.clone().applyMatrix4(invView);
      if (va.z > nearClipZ && vb.z > nearClipZ) continue;
      if (va.z > nearClipZ) {
        const t = (nearClipZ - va.z) / (vb.z - va.z);
        a = a.clone().lerp(b, t);
      } else if (vb.z > nearClipZ) {
        const t = (nearClipZ - vb.z) / (va.z - vb.z);
        b = b.clone().lerp(a, t);
      }
      const pa = a.clone().project(this.camera);
      const pb = b.clone().project(this.camera);
      const ax = (pa.x * 0.5 + 0.5) * w;
      const ay = (-pa.y * 0.5 + 0.5) * h;
      const bx = (pb.x * 0.5 + 0.5) * w;
      const by = (-pb.y * 0.5 + 0.5) * h;
      const hit = closestPointOnSegment2D(x, y, ax, ay, bx, by);
      if (hit.dist <= bestDist) {
        bestDist = hit.dist;
        bestPoint = a.clone().lerp(b, hit.u);
      }
    }
    return bestPoint;
  }

  private hitTestSectionPlaneInterior(x: number, y: number): THREE.Vector3 | null {
    if (!this.sectionCfg?.enabled) return null;
    this.updateCamera();
    this.raycaster.setFromCamera(this.toNDC(x, y), this.camera);
    if (Math.abs(this.raycaster.ray.direction.dot(this.sectionBaseNormal)) <= 0.08) return null;
    const plane = new THREE.Plane().setFromNormalAndCoplanarPoint(this.sectionBaseNormal, this.sectionFrameCenter);
    const hitPt = new THREE.Vector3();
    if (!this.raycaster.ray.intersectPlane(plane, hitPt)) return null;
    const { right, up, half } = this.getSectionFrameBasis();
    const rel = hitPt.clone().sub(this.sectionFrameCenter);
    const u = rel.dot(right);
    const v = rel.dot(up);
    if (Math.abs(u) <= half && Math.abs(v) <= half) return hitPt;
    return null;
  }

  private nearestPointOnSectionFrameEdge(worldPt: THREE.Vector3): THREE.Vector3 {
    const { right, up, half } = this.getSectionFrameBasis();
    const rel = worldPt.clone().sub(this.sectionFrameCenter);
    const edgeUV = nearestPointOnSquareEdge(rel.dot(right), rel.dot(up), half);
    return this.sectionFrameCenter
      .clone()
      .addScaledVector(right, edgeUV.u)
      .addScaledVector(up, edgeUV.v);
  }

  private computeSectionRayParam(x: number, y: number, lineOrigin: THREE.Vector3, lineDir: THREE.Vector3): number | null {
    this.updateCamera();
    this.raycaster.setFromCamera(this.toNDC(x, y), this.camera);
    return computeRayAxisParam(
      this.raycaster.ray.origin,
      this.raycaster.ray.direction,
      lineOrigin,
      lineDir,
      true,
    );
  }

  private computeSectionDragOffset(
    sd: { startOffset: number; baseNormal: THREE.Vector3; grabPoint: THREE.Vector3; startAxisT: number | null; startPointer: { x: number; y: number } },
    x: number,
    y: number,
  ): number {
    let deltaWorld: number;
    const curT = this.computeSectionRayParam(x, y, sd.grabPoint, sd.baseNormal);
    if (sd.startAxisT !== null && curT !== null) {
      deltaWorld = curT - sd.startAxisT;
    } else {
      // Fallback when viewing almost straight down the section normal: vertical drag adjusts depth
      deltaWorld = -(y - sd.startPointer.y) * clamp(this.distance * 0.0025, 0.05, 5);
    }
    return snapSectionOffset(sd.startOffset + deltaWorld, this.distance);
  }

  private updateSectionCallout(x: number, y: number, offsetMm: number) {
    this.handleCalloutEl.style.display = "block";
    this.handleCalloutEl.style.left = `${x}px`;
    this.handleCalloutEl.style.top = `${y}px`;
    const formatted = this.host.formatSectionOffset
      ? this.host.formatSectionOffset(offsetMm)
      : `${offsetMm.toFixed(1)} mm`;
    this.handleCalloutEl.textContent = `偏移 = ${formatted}`;
  }

  setSectionView(cfg: SectionViewConfig | null) {
    this.sectionCfg = cfg && cfg.enabled ? { ...cfg } : null;
    if (this.sectionCfg) {
      this.updateSectionGeometry();
    } else {
      if (this.sectionDrag) {
        this.sectionDrag = null;
        this.handleCalloutEl.style.display = "none";
        this.canvas.style.cursor = "";
      }
      this.clearSectionHover();
    }
    this.applyStyle();
    this.invalidate();
  }

  // ---- Feature Translucent Ghost Preview & Instant3D Drag Handle ----

  openSheetStage(dock:HTMLElement,pick:StagePick):StageDisplay {
    const overlay=this.bendOverlay=new BendOverlay(this.canvas.parentElement!,pick);
    const close=this.openModelDock(dock,()=>{
      this.cancelInteraction();
      this.bendOverlay=undefined;
      overlay.dispose();
      this.flatDisplay=false;
      this.clearGhostPreview();
    });
    this.flatDisplay=true;
    return {
      show:(preview,first,moving)=>{
        if(this.bendOverlay!==overlay) return;
        this.setGhostPreview({op:"detail",detailId:"sheet-stage",bodies:preview.bodies});
        overlay.decorate(preview,this.previewGroup);
        if(first) {
          this.setStandardView("iso",false);
          this.fit("all",false);
          this.viewHistory=[];
        }
        if(moving && (this.linuxViewport || this.softwareGL) && this.adaptiveMotion) this.motion.moved(performance.now(),true);
        this.invalidate();
      },
      fit:()=>this.fit("all"),
      close,
    };
  }

  // The flat view owns a transient camera and uses a separate mesh. Keep
  // the folded display buffers intact and out of picking until refolding.
  showFlatSheet(bodies:FeaturePreviewSpec["bodies"],bends:Pick<BendLine,"center"|"angle"|"from"|"to">[],width:number,thickness:number) {
    this.flushNavigation();
    this.finishCameraAnimation();
    const target=this.target.clone(), quat=this.quat.clone(), distance=this.distance;
    const viewName=this.viewName, history=this.viewHistory;
    this.viewHistory=[];
    this.flatDisplay=true;
    this.setGhostPreview({op:"detail",detailId:"flat-display",bodies});
    for (const up of [true,false]) {
      const edges:number[]=[];
      for (const b of bends) {
        if ((b.angle>0)!==up) continue;
        for(const z of [thickness,0]) {
          edges.push(b.from?.x??b.center,b.from?.y??0,z,b.to?.x??b.center,b.to?.y??width,z);
        }
      }
      if (!edges.length) continue;
      const geo=new THREE.BufferGeometry();
      geo.setAttribute("position",new THREE.Float32BufferAttribute(edges,3));
      const line=new THREE.LineSegments(geo,new THREE.LineDashedMaterial({color:up?0x196ab5:0xc55219,dashSize:width/26,gapSize:width/65}));
      line.computeLineDistances();
      line.renderOrder=9;
      this.previewGroup.add(line);
    }
    this.setStandardView("front",false);
    this.fit("all",false);
    this.viewHistory=[];
    return () => {
      this.flushNavigation();
      this.anim=null;
      this.flatDisplay=false;
      this.clearGhostPreview();
      this.viewHistory=history;
      this.target.copy(target);
      this.quat.copy(quat);
      this.distance=distance;
      this.setViewName(viewName);
      this.invalidate();
    };
  }

  setGhostPreview(preview: FeaturePreviewSpec | null) {
    // The previous arrow remains pickable until its replacement is drawn.
    // The flat-pattern panel must not publish a result one frame earlier.
    this.nextHandle = preview?.handle ?? null;
    this.previewDrawn = preview?.onDrawn;
    for (const c of [...this.previewGroup.children]) {
      const obj = c as THREE.Mesh | THREE.LineSegments;
      obj.geometry?.dispose();
      const m = obj.material;
      if (Array.isArray(m)) m.forEach((x) => x.dispose());
      else m?.dispose();
    }
    this.previewGroup.clear();
    this.surfaceControls=preview?.controls;
    const hideSheets = preview?.replaceSurfaces ?? [];
    if (hideSheets.length !== this.replacingSurfaces.size || hideSheets.some(id => !this.replacingSurfaces.has(id))) {
      this.replacingSurfaces = new Set(hideSheets);
      this.applyStyle();
      this.setSelection(this.selectedItems);
    }
    // Detail trials include the full result. Hide the original render groups
    // together while keeping their pick buffers available for adding edges.
    if (this.replacingBody || preview?.detailId) {
      const part = this.lastDocType === "part";
      this.replacingBody = !!preview?.detailId && part;
      this.bodies.visible = this.edges.visible = part && !this.replacingBody;
    }
    if (!preview) {
      this.activeHandle=null;
      this.buildHandleVisual(null);
      this.invalidate();
      return;
    }
    this.clearHover();
    this.setCursorBadge(null);

    const isCut = preview.op === "cut";
    const result = this.replacingBody;
    const fillColor = result ? "#ffffff" : isCut ? "#e25d43" : preview.op === "surface" ? "#ffc52c" : "#f5bd1f";
    const edgeColor = result ? "#394650" : isCut ? "#a8331e" : "#b87f00";
    const clippingPlanes = this.sectionCfg?.enabled ? [this.sectionClipPlane] : null;

    for (const b of [...preview.bodies,...(preview.blendSources ?? [])]) {
      const context = !preview.bodies.includes(b);
      if (result && !this.flatDisplay && (b.hidden || this.visibility.hiddenIds.has(b.id) || this.bodyAppearances.get(b.id)?.visible === false)) continue;
      if (b.positions.length >= 9) {
        const g = new THREE.BufferGeometry();
        g.setAttribute("position", new THREE.Float32BufferAttribute(b.positions, 3));
        if (b.normals && b.normals.length === b.positions.length) {
          g.setAttribute("normal", new THREE.Float32BufferAttribute(b.normals, 3));
        } else {
          g.computeVertexNormals();
        }
        if (result) {
          const colors = new Float32Array(b.positions.length);
          const base = new THREE.Color("#bdc8d4");
          const accent = new THREE.Color("#ffc840");
          for (let i = 0; i < colors.length; i += 3) base.toArray(colors, i);
          for (const f of b.faceGroups ?? []) {
            if (f.featureId !== preview.detailId) continue;
            const end = Math.min(colors.length, (f.triStart + f.triCount) * 9);
            for (let i = f.triStart * 9; i < end; i += 3) accent.toArray(colors, i);
          }
          g.setAttribute("color", new THREE.BufferAttribute(colors, 3));
        }
        const mat = new THREE.MeshStandardMaterial({
          color: context ? "#8ec5ce" : fillColor,
          vertexColors: result,
          transparent: !result,
          opacity: context ? 0.86 : result ? 1 : preview.op === "surface" ? 0.72 : 0.44,
          roughness: 0.4,
          metalness: 0.1,
          side: THREE.DoubleSide,
          depthWrite: result,
          polygonOffset: result,
          polygonOffsetFactor: 1,
          polygonOffsetUnits: 1,
          clippingPlanes,
        });
        const mesh = new THREE.Mesh(g, mat);
        mesh.renderOrder = 7;
        this.previewGroup.add(mesh);
      }
      if (b.edges && b.edges.length >= 6) {
        const eg = new THREE.BufferGeometry();
        eg.setAttribute("position", new THREE.Float32BufferAttribute(b.edges, 3));
        const lines = new THREE.LineSegments(eg, new THREE.LineBasicMaterial({ color: context ? "#396a77" : edgeColor, transparent: true, opacity: 0.9, clippingPlanes }));
        lines.renderOrder = 8;
        this.previewGroup.add(lines);
      }
    }

    if (preview.wallMarkers) {
      // Three depth-tested point batches allow inspecting the front wall
      // without projecting measurements from the back through the part.
      const {thin,thick,normal}=preview.wallMarkers;
      for (const [points,color,size] of [[normal,0x148266,4],[thin,0xcc242b,6],[thick,0xe77c08,6]] as const) {
        if (!points?.length) continue;
        const markers=new THREE.Points(
          new THREE.BufferGeometry().setFromPoints(points.map(p=>new THREE.Vector3(p.x,p.y,p.z))),
          new THREE.PointsMaterial({color,size,sizeAttenuation:false,clippingPlanes,transparent:true,depthWrite:false}));
        markers.renderOrder=13;
        this.previewGroup.add(markers);
      }
    }
    // Two oriented seam overlays remain visible on invalid pairings. The
    // white-rimmed start markers distinguish traversal from sheet normal.
    (preview.inspectionRays??preview.blendBoundaries)?.forEach((path,i)=>{
      if (path.length<2) return;
      const color = i===0 ? 0x1464bd : 0xa52d75;
      const overlay = {clippingPlanes, transparent:true, depthWrite:false, depthTest:false};
      const segments:number[]=[];
      for (let j=1;j<path.length;j++) {
        const a=path[j-1]!, b=path[j]!;
        segments.push(a.x,a.y,a.z,b.x,b.y,b.z);
      }
      const edge = new LineSegments2(new LineSegmentsGeometry().setPositions(segments),
        new LineMaterial({...overlay,color,linewidth:3,resolution:this.resolution}));
      edge.renderOrder=14;
      this.previewGroup.add(edge);
      const start = path[0]!;
      for (const [shade,size,order] of [[0xffffff,13,15],[color,9,16]] as const) {
        const point = new THREE.Points(
          new THREE.BufferGeometry().setFromPoints([new THREE.Vector3(start.x,start.y,start.z)]),
          new THREE.PointsMaterial({...overlay,color:shade,size:size*(this.renderer?.getPixelRatio() ?? 1),sizeAttenuation:false}));
        point.renderOrder=order;
        this.previewGroup.add(point);
      }
    });
    if (preview.controls) drawControls(this.previewGroup,preview.controls,clippingPlanes,this.renderer?.getPixelRatio() ?? 1);
    for (const sk of preview.contourSketches ?? []) {
      for (const cell of sk.contours ?? []) {
        const loop = new THREE.LineLoop(new THREE.BufferGeometry().setFromPoints(cell.outer.map(p => this.toWorld(sk,p))),
          new THREE.LineBasicMaterial({color: 0x246eb4, transparent: true, opacity: 0.85, depthTest: false, depthWrite: false}));
        loop.renderOrder = 9;
        this.previewGroup.add(loop);
      }
    }
    this.invalidate();
  }

  clearGhostPreview() {
    this.setGhostPreview(null);
  }

  // A failed intermediate preview may be recovered by continuing to drag.
  // Closing the command, on the other hand, must release pointer capture
  // and prevent a later move/up from bringing the arrow back.
  finishFeaturePreview() {
    if (this.draggingHandle) {
      this.draggingHandle = null;
      this.cancelInteraction();
    }
    this.clearGhostPreview();
  }

  private buildHandleVisual(handle: FeatureHandleSpec | null) {
    // A drag processed before paint supersedes a queued kernel reply.
    this.nextHandle=undefined;
    if (!!handle!==this.handleGroup.visible) this.cachedObstacles=null;
    this.handleGroup.visible=!!handle;
    if (!handle) {
      this.clearHandleHover();
      this.moveConfirmation(0,0);
      this.handleCalloutEl.style.display = "none";
      return;
    }

    // Mesh creation and buffer disposal used to run on every pointer
    // event (and again on each RPC reply). Only the pose and scale change.
    if (!this.handleMeshes) {
      const mat=new THREE.MeshBasicMaterial({color:"#1f74d1",depthTest:false,transparent:true,opacity:.95});
      const shaft=new THREE.Mesh(new THREE.CylinderGeometry(.09,.09,1,10),mat);
      const cone=new THREE.Mesh(new THREE.ConeGeometry(.34,.9,14),mat);
      shaft.renderOrder=cone.renderOrder=22;
      this.handleMeshes={shaft,cone};
      this.handleGroup.add(shaft,cone);
    }
    const {shaft,cone}=this.handleMeshes;
    const {origin:o,dir:v,value}=handle;
    const dir=new THREE.Vector3(v.x,v.y,v.z).normalize();
    if (dir.lengthSq()<.1) dir.set(0,0,1);
    const scale=clamp(this.distance*.045,4,24);
    shaft.quaternion.setFromUnitVectors(new THREE.Vector3(0,1,0),dir);
    shaft.scale.set(scale,Math.max(.001,Math.abs(value)),scale);
    shaft.position.set(o.x,o.y,o.z).addScaledVector(dir,value*.5);
    cone.quaternion.copy(shaft.quaternion);
    cone.scale.setScalar(scale);
    cone.position.set(o.x,o.y,o.z).addScaledVector(dir,value+scale*.45);
    // Picking may run before the next animation frame.
    this.handleGroup.updateMatrixWorld(true);
  }

  private clearHandleHover() {
    if (this.handleMeshes?.shaft.material.color.getHex()!==0xff9f2e) return;
    this.handleMeshes.shaft.material.color.set("#1f74d1");
    if (this.canvas.style.cursor.endsWith("-resize")) this.canvas.style.cursor="";
    this.invalidate();
  }

  private moveConfirmation(dx:number,dy:number) {
    if (!this.confirmCorner || (dx===this.cornerDX && dy===this.cornerDY)) return;
    this.cornerDX=dx;
    this.cornerDY=dy;
    this.confirmCorner.style.setProperty("--handle-clearance",dx||dy?`translate(${dx}px,${dy}px)`:"");
    this.cachedObstacles=null;
  }

  // Move the controls, never the model or its pick ray. Use the unshifted
  // rectangle for the next test so the corner cannot oscillate between frames.
  private keepHandleAccessible(h:number) {
    const corner=this.confirmCorner;
    if (!this.activeHandle || !this.handleMeshes || !corner) return;
    if (corner.hidden || corner.classList.contains("teleported")) {
      this.moveConfirmation(0,0);
      return;
    }
    const blocked=this.getScreenObstacles(), box=this.cornerObstacle;
    if (!box) return;
    const {origin:o}=this.activeHandle;
    const a=this.project(new THREE.Vector3(o.x,o.y,o.z));
    const b=this.project(new THREE.Vector3(0,.5,0).applyMatrix4(this.handleMeshes.cone.matrixWorld));
    const left=box.left-this.cornerDX,right=box.right-this.cornerDX;
    const top=box.top-this.cornerDY,bottom=box.bottom-this.cornerDY;
    const hits=(dx:number,dy:number,pad:number)=>!a.behind && !b.behind && segmentIntersectsRect2D(a,b,{
      minX:left+dx-pad,maxX:right+dx+pad,minY:top+dy-pad,maxY:bottom+dy+pad,
    });
    if (hits(0,0,this.cornerDX||this.cornerDY?18:14)) {
      const w=right-left+14, step=bottom-top+12;
      for (const [dx,dy] of [[-w,0],[0,step],[-w,step],[-2*w,step],[0,2*step]] as const) {
        if (left+dx<6 || bottom+dy>h-6 || hits(dx,dy,14)) continue;
        if (blocked.some(r=>r!==box && right+dx>r.left-5 && left+dx<r.right+5 &&
            bottom+dy>r.top-5 && top+dy<r.bottom+5)) continue;
        this.moveConfirmation(dx,dy);
        return;
      }
    }
    this.moveConfirmation(0,0);
  }

  private hitTestFeatureHandle(x: number, y: number): boolean {
    if (!this.handleMeshes || !this.activeHandle) return false;
    // Both the cone and the shaft are visible affordances. Keep a small
    // CSS-pixel margin when zoomed out. A world-space hit sphere can also
    // steal clicks from unrelated geometry when zoomed far in.
    const {shaft,cone}=this.handleMeshes;
    const o=this.activeHandle.origin;
    const a=this.project(new THREE.Vector3(o.x,o.y,o.z));
    const b=this.project(new THREE.Vector3(0,.5,0).applyMatrix4(cone.matrixWorld));
    if(!a.behind&&!b.behind && segClosest2D({x,y},a,b).d<=7) return true;
    const ndc = this.toNDC(x, y);
    this.raycaster.setFromCamera(ndc, this.camera);
    return this.raycaster.intersectObject(cone,false).length>0 || this.raycaster.intersectObject(shaft,false).length>0;
  }

  private moveSurfacePole(d:SurfacePoleDrag,x:number,y:number,finished:boolean) {
    // A click must preserve the full precision of a refined pole.
    const value=this.computeHandleDragValue(d,x,y);
    if (finished) this.handleCalloutEl.style.display="none";
    else this.updateHandleCallout(x,y,{...d.spec,value});
    this.host.onSurfacePole?.(d.u,d.v,d.axis,value,finished);
  }

  private computeHandleDragValue(drag: { spec: FeatureHandleSpec; startVal: number; startPointer: { x: number; y: number } }, x: number, y: number): number {
    if (Math.hypot(x-drag.startPointer.x,y-drag.startPointer.y)<3) return drag.startVal;
    const o = new THREE.Vector3(drag.spec.origin.x, drag.spec.origin.y, drag.spec.origin.z);
    const d = new THREE.Vector3(drag.spec.dir.x, drag.spec.dir.y, drag.spec.dir.z).normalize();
    const p0 = this.project(o);
    const p1 = this.project(o.clone().addScaledVector(d, 20));
    const axisScreen = new THREE.Vector2(p1.x - p0.x, p1.y - p0.y);
    const pxPer20 = axisScreen.length();
    if (pxPer20 < 1) return drag.startVal;
    const dir2 = axisScreen.normalize();
    const deltaPx = (x - drag.startPointer.x) * dir2.x + (y - drag.startPointer.y) * dir2.y;
    const deltaWorld = (deltaPx / pxPer20) * 20;
    const raw = Math.round((drag.startVal + deltaWorld) * 10) / 10;
    const min = drag.spec.min ?? 0.5;
    const max = drag.spec.max ?? 5000;
    return clamp(raw, min, max);
  }

  private updateHandleCallout(x: number, y: number, spec: FeatureHandleSpec) {
    this.handleCalloutEl.style.display = "block";
    this.handleCalloutEl.style.left = `${x}px`;
    this.handleCalloutEl.style.top = `${y}px`;
    const prefix = spec.label ? `${spec.label} = ` : "";
    const measurement = (!spec.unit || spec.unit==="mm") && this.host.formatSectionOffset
      ? this.host.formatSectionOffset(spec.value) : `${spec.value.toFixed(1)} ${spec.unit ?? "mm"}`;
    this.handleCalloutEl.textContent = prefix+measurement;
  }

  // ---- Sketch Rendering (Contoured regions, Status Colors, Dim Lines, Glyphs) ----

  // A drag is a detached trial. Keep picking and the document revision on
  // the committed snapshot, and do not rebuild bodies, reference geometry or UI.
  previewSketchMove(sketch: SketchViewEx) {
    if (!this.snap || this.snap.sketch?.id !== sketch.id) return;
    this.rebuildSketch({ ...this.snap, sketch });
    this.invalidate();
  }

  private rebuildSketch(snap: SnapshotEx) {
    for (const child of [...this.sketchGroup.children]) {
      const o = child as THREE.Mesh | LineSegments2 | THREE.Points | THREE.Line;
      o.geometry?.dispose();
      const m = o.material;
      if (Array.isArray(m)) m.forEach((x) => x.dispose());
      else m?.dispose();
    }
    this.sketchGroup.clear();
    if (!this.visibility.sketches) return;

    const sketches: SketchViewEx[] = [];
    if (snap.sketch) sketches.push(snap.sketch);
    for (const s of snap.sketches) {
      if (!snap.sketch || s.id !== snap.sketch.id) sketches.push(s);
    }

    for (const s of sketches) {
      const editing = snap.sketch?.id === s.id;
      if (!editing && (s.visible === false || s.hidden || this.visibility.hiddenIds.has(s.id) || this.visibility.hiddenIds.has(`sketch:${s.id}`))) {
        continue;
      }
      const faceOverlay = !editing && s.supportRef?.kind === "face" && !s.supportError;

      // 1) Shaded Sketch Contours (active sketch closed loops)
      if (editing && this.visibility.shadedContours) {
        const tris2D = s.regionTris && s.regionTris.length >= 6 ? s.regionTris : computeFallbackClosedLoopTris(s);
        if (tris2D.length >= 6) {
          const nrm = new THREE.Vector3(s.plane.xdir.x, s.plane.xdir.y, s.plane.xdir.z)
            .cross(new THREE.Vector3(s.plane.ydir.x, s.plane.ydir.y, s.plane.ydir.z))
            .normalize()
            .multiplyScalar(0.03);
          const pos: number[] = [];
          for (let i = 0; i + 1 < tris2D.length; i += 2) {
            const w = this.toWorld(s, { x: tris2D[i]!, y: tris2D[i + 1]! }).add(nrm);
            pos.push(w.x, w.y, w.z);
          }
          const rg = new THREE.BufferGeometry();
          rg.setAttribute("position", new THREE.Float32BufferAttribute(pos, 3));
          const rm = new THREE.MeshBasicMaterial({
            color: "#9ac6ee", transparent: true, opacity: 0.22, side: THREE.DoubleSide, depthWrite: false,
          });
          const rMesh = new THREE.Mesh(rg, rm);
          rMesh.renderOrder = 3;
          this.sketchGroup.add(rMesh);
        }
      }

      // 2) Categorize curve segments by status color & dashed construction
      const buckets: Record<"under" | "fully" | "over" | "construction" | "inactive", number[]> = {
        under: [], fully: [], over: [], construction: [], inactive: [],
      };
      const editPtsUnder: number[] = [];
      const editPtsFully: number[] = [];
      const editPtsOver: number[] = [];
      const pointCrosses: number[] = [];

      for (const e of entitiesOf(s)) {
        if (e.kind === "point") {
          for (const p of e.pts) {
            const w = this.toWorld(s, p);
            const sz = editing ? 1.8 : 1.2;
            const wx = new THREE.Vector3(s.plane.xdir.x, s.plane.xdir.y, s.plane.xdir.z).normalize().multiplyScalar(sz);
            const wy = new THREE.Vector3(s.plane.ydir.x, s.plane.ydir.y, s.plane.ydir.z).normalize().multiplyScalar(sz);
            pointCrosses.push(
              w.x - wx.x, w.y - wx.y, w.z - wx.z, w.x + wx.x, w.y + wx.y, w.z + wx.z,
              w.x - wy.x, w.y - wy.y, w.z - wy.z, w.x + wy.x, w.y + wy.y, w.z + wy.z,
            );
            if (editing) {
              const st = resolveEntityStatus(s, e);
              const targetPts = st === "fully" ? editPtsFully : st === "over" ? editPtsOver : editPtsUnder;
              targetPts.push(w.x, w.y, w.z);
            }
          }
          continue;
        }

        const pts = this.entityPoints(s, e);
        if (pts.length < 2) continue;

        let bucket: keyof typeof buckets = "inactive";
        if (e.construction || e.kind === "centerline") {
          bucket = "construction";
        } else if (editing) {
          bucket = resolveEntityStatus(s, e);
        }

        const arr = buckets[bucket];
        for (let i = 0; i + 1 < pts.length; i++) {
          const w0 = this.toWorld(s, pts[i]!);
          const w1 = this.toWorld(s, pts[i + 1]!);
          arr.push(w0.x, w0.y, w0.z, w1.x, w1.y, w1.z);
        }

        if (editing) {
          const st = resolveEntityStatus(s, e);
          const targetPts = st === "fully" ? editPtsFully : st === "over" ? editPtsOver : editPtsUnder;
          for (const p of e.kind === "circle" || e.kind === "arc" ? e.pts.slice(1) : e.pts) {
            const w = this.toWorld(s, p);
            targetPts.push(w.x, w.y, w.z);
          }
        }
      }

      const sketchClip = !editing && this.sectionCfg ? [this.sectionClipPlane] : null;
      const emitSegs = (arr: number[], color: string, width: number, dashed: boolean, opacity: number) => {
        if (arr.length < 6) return;
        const g = new LineSegmentsGeometry();
        g.setPositions(arr);
        const m = new LineMaterial({
          color, linewidth: width, dashed, dashSize: 3, gapSize: 2.2,
          // Keep edit strokes in the overlay pass, after transparent model edges.
          transparent: editing || faceOverlay || opacity < 1, opacity, depthTest: !editing,
          // LineSegments2 uses triangles. Bias their depth on coplanar faces
          // while still letting nearer solids occlude the sketch.
          depthWrite: !editing && !faceOverlay,
          polygonOffset: faceOverlay, polygonOffsetFactor: -1, polygonOffsetUnits: -4,
          resolution: this.resolution,
          clippingPlanes: sketchClip,
        });
        const l = new LineSegments2(g, m);
        l.userData.clipInactiveSketch = !editing;
        if (dashed) l.computeLineDistances();
        l.renderOrder = editing ? 12 : 4;
        l.frustumCulled = false;
        this.sketchGroup.add(l);
      };

      const skPal = this.getSketchPalette();
      const inactiveColor = faceOverlay ? (this.isNativeDark() ? "#54c6ef" : "#145579") : skPal.inactive;
      emitSegs(buckets.inactive, inactiveColor, faceOverlay ? 2.5 : 1.5, false, faceOverlay ? 1 : 0.55);
      emitSegs(buckets.construction, faceOverlay ? inactiveColor : skPal.construction, faceOverlay ? 2 : 1.5, true, editing || faceOverlay ? 0.9 : 0.45);
      emitSegs(buckets.under, skPal.under, 2.2, false, 1);
      emitSegs(buckets.fully, skPal.fully, 2.2, false, 1);
      emitSegs(buckets.over, skPal.over, 2.4, false, 1);
      emitSegs(pointCrosses, editing ? skPal.under : inactiveColor, faceOverlay ? 2.5 : 1.6, false, faceOverlay ? 1 : editing ? 0.95 : 0.55);

      if (editing) {
        const emitPts = (arr: number[], color: string) => {
          if (arr.length < 3) return;
          const pg = new THREE.BufferGeometry();
          pg.setAttribute("position", new THREE.Float32BufferAttribute(arr, 3));
          const ptsMesh = new THREE.Points(pg, new THREE.PointsMaterial({ color, size: 6.5, sizeAttenuation: false,
            transparent: true, depthTest: false, depthWrite: false }));
          ptsMesh.renderOrder = 13;
          this.sketchGroup.add(ptsMesh);
        };
        emitPts(editPtsUnder, skPal.under);
        emitPts(editPtsFully, skPal.fully);
        emitPts(editPtsOver, skPal.over);

        // Sketch origin marker (SolidWorks-style red projected origin + 2D X/Y arrows)
        const ow = this.toWorld(s, { x: 0, y: 0 });
        const ox = this.toWorld(s, { x: 8, y: 0 });
        const oy = this.toWorld(s, { x: 0, y: 8 });
        const oxL = this.toWorld(s, { x: 6.2, y: 1.1 });
        const oxR = this.toWorld(s, { x: 6.2, y: -1.1 });
        const oyL = this.toWorld(s, { x: -1.1, y: 6.2 });
        const oyR = this.toWorld(s, { x: 1.1, y: 6.2 });
        emitSegs([
          ow.x, ow.y, ow.z, ox.x, ox.y, ox.z,
          ox.x, ox.y, ox.z, oxL.x, oxL.y, oxL.z,
          ox.x, ox.y, ox.z, oxR.x, oxR.y, oxR.z,
          ow.x, ow.y, ow.z, oy.x, oy.y, oy.z,
          oy.x, oy.y, oy.z, oyL.x, oyL.y, oyL.z,
          oy.x, oy.y, oy.z, oyR.x, oyR.y, oyR.z,
        ], "#d0432d", 1.8, false, 0.95);
        const og = new THREE.BufferGeometry().setAttribute("position", new THREE.Float32BufferAttribute([ow.x, ow.y, ow.z], 3));
        const oPts = new THREE.Points(og, new THREE.PointsMaterial({ color: "#d0432d", size: 8, sizeAttenuation: false,
          transparent: true, depthTest: false, depthWrite: false }));
        oPts.renderOrder = 13;
        this.sketchGroup.add(oPts);
      }
    }

    // port-sketch3d: Render all visible 3D sketches (with status coloring & dashed centerlines)
    renderSketches3DToGroup(this.sketchGroup, snap, this.resolution, this.visibility.hiddenIds);

    // Reapply highlight if any sketch entities are selected/hovered
    if (this.selectedSketchIds.length > 0 || this.hoverSketchId !== null || this.selectedItems.some(i => i.kind === "sketchPoint")) {
      this.setHighlightSketchEntities(this.selectedSketchIds, this.hoverSketchId, snap.sketch, this.hoverSketchPoint);
    }
  }

  private entityPoints(_s: SketchView, e: Entity): Vec2[] {
    const p = e.pts;
    switch (e.kind) {
      case "line":
      case "centerline":
        return p.length >= 2 ? [p[0]!, p[1]!] : [];
      case "circle": {
        const r = e.radius ?? 0;
        const out: Vec2[] = [];
        const n = 72;
        for (let i = 0; i <= n; i++) {
          const a = (i / n) * Math.PI * 2;
          out.push({ x: p[0]!.x + Math.cos(a) * r, y: p[0]!.y + Math.sin(a) * r });
        }
        return out;
      }
      case "arc": {
        if (p.length < 3) return [];
        const c = p[0]!;
        const r = Math.hypot(p[1]!.x - c.x, p[1]!.y - c.y);
        let a0 = Math.atan2(p[1]!.y - c.y, p[1]!.x - c.x);
        let a1 = Math.atan2(p[2]!.y - c.y, p[2]!.x - c.x);
        const ex = e as Entity & { cw?: boolean; ccw?: boolean };
        const isCW = ex.cw === true || ex.ccw === false;
        if (!isCW) {
          while (a1 <= a0) a1 += Math.PI * 2;
        } else {
          while (a1 >= a0) a1 -= Math.PI * 2;
        }
        const n = Math.max(12, Math.ceil((Math.abs(a1 - a0) * Math.max(r, 1)) / 1.5));
        const out: Vec2[] = [];
        for (let i = 0; i <= n; i++) {
          const a = a0 + ((a1 - a0) * i) / n;
          out.push({ x: c.x + Math.cos(a) * r, y: c.y + Math.sin(a) * r });
        }
        return out;
      }
      case "ellipse":
        return sampleSketchEllipse(e);
      case "spline":
        return sampleSpline(p, e.closed);
      // port-sketch3d: Parabola, Conic, Partial Ellipse, Centerpoint Arc Slot, Sketch Text
      case "parabola":
      case "conic":
      case "partial_ellipse":
      case "centerpoint_arc_slot":
      case "text":
        return sampleAdvanced2DEntity(e);
      case "point":
        return [];
      default:
        return [];
    }
  }

  toWorld(s: SketchView, p: Vec2): THREE.Vector3 {
    return new THREE.Vector3(
      s.plane.origin.x + s.plane.xdir.x * p.x + s.plane.ydir.x * p.y,
      s.plane.origin.y + s.plane.xdir.y * p.x + s.plane.ydir.y * p.y,
      s.plane.origin.z + s.plane.xdir.z * p.x + s.plane.ydir.z * p.y,
    );
  }

  toSketch(s: SketchView, w: Vec3): Vec2 {
    const {origin,xdir,ydir} = s.plane;
    const x = w.x-origin.x, y = w.y-origin.y, z = w.z-origin.z;
    return {
      x: x*xdir.x + y*xdir.y + z*xdir.z,
      y: x*ydir.x + y*ydir.y + z*ydir.z,
    };
  }

  project(p: THREE.Vector3): { x: number; y: number; behind: boolean; ndcZ: number } {
    this.updateCamera();
    const v = this.projScratch.copy(p).project(this.camera);
    const { w, h } = this.getCanvasSize();
    return { x: (v.x * 0.5 + 0.5) * w, y: (-v.y * 0.5 + 0.5) * h, behind: v.z > 1, ndcZ: v.z };
  }

  // ---- Sketch Mode & Normal-To Alignment ----

  setSketchMode(sketch: SketchViewEx | null, autoAlign = true) {
    if (!sketch) {
      this.activeSketchId = null;
      this.sketchPlane = null;
      this.sketchBasis = null;
      this.grid.visible = false;
      this.grid.quaternion.identity();
      this.grid.position.set(0, 0, 0);
      this.selectedPlaneKeys.clear();
      this.selectedItems = this.selectedItems.filter((i) => i.kind !== "sketchEntity" && i.kind !== "sketchPoint" && i.kind !== "plane");
      this.clearHover();
      this.setCursorBadge(null);
      this.updatePlaneLabels();
      this.invalidate();
      return;
    }
    const isNewSketch = this.activeSketchId !== sketch.id;
    this.activeSketchId = sketch.id;
    if (isNewSketch) {
      this.selectedPlaneKeys.clear();
      this.selectedItems = [];
      this.selectedFaceMesh.visible = false;
      this.selectedEdges.visible = false;
      this.selectedVertices.visible = false;
      this.clearHover();
      this.updatePlaneLabels();
    }
    const o = sketch.plane.origin;
    const xb = sketch.plane.xdir;
    const yb = sketch.plane.ydir;
    const xVec = new THREE.Vector3(xb.x, xb.y, xb.z).normalize();
    const yVec = new THREE.Vector3(yb.x, yb.y, yb.z).normalize();
    const nVec = new THREE.Vector3().crossVectors(xVec, yVec).normalize();
    this.sketchBasis = {
      origin: new THREE.Vector3(o.x, o.y, o.z),
      x: xVec,
      y: yVec,
      n: nVec,
    };
    const plane = new THREE.Plane().setFromNormalAndCoplanarPoint(nVec, this.sketchBasis.origin);
    if (this.sketchPlane && !this.sketchPlane.equals(plane)) this.clearHover();
    this.sketchPlane = plane;
    const basis = new THREE.Matrix4().makeBasis(xVec, yVec, nVec);
    this.grid.quaternion.setFromRotationMatrix(basis);
    this.grid.position.copy(this.sketchBasis.origin);
    this.grid.visible = this.visibility.grid;
    this.syncPlaneAndAxisVisibility();
    if (autoAlign && isNewSketch && sketchPreferences().normalTo) {
      this.flushNavigation();
      // Keep the area under inspection centered when rotating into the sketch.
      const center = plane.projectPoint(this.target, new THREE.Vector3());
      this.viewToPlane(nVec, center, xVec, yVec);
    }
    this.invalidate();
  }

  setStandardViewEx(name: StandardView | "normalTo", animate = true) {
    if (name === "normalTo") {
      this.normalTo(undefined, animate);
      return;
    }
    this.setStandardView(name, animate);
  }

  normalTo(plane?: Plane | null, animate = true) {
    if (!plane && this.sketchBasis) {
      this.viewToPlane(this.sketchBasis.n, this.sketchBasis.origin, this.sketchBasis.x, this.sketchBasis.y, animate);
      return;
    }
    if (!plane) {
      // Pick selected plane/face if any, else align to nearest standard orthogonal view
      const selPlane = this.selectedItems.find((i) => i.plane || i.planeKey || i.faceRef);
      if (selPlane?.plane) {
        plane = selPlane.plane;
      } else if (selPlane?.faceRef) {
        const n = new THREE.Vector3(selPlane.faceRef.normal.x, selPlane.faceRef.normal.y, selPlane.faceRef.normal.z).normalize();
        const o = new THREE.Vector3(selPlane.faceRef.point.x, selPlane.faceRef.point.y, selPlane.faceRef.point.z);
        this.viewToPlane(n, o, undefined, undefined, animate);
        return;
      } else {
        const fwd = new THREE.Vector3(0, 0, -1).applyQuaternion(this.quat);
        const candidates: { v: StandardView; dir: THREE.Vector3 }[] = [
          { v: "front", dir: new THREE.Vector3(0, 0, -1) },
          { v: "back", dir: new THREE.Vector3(0, 0, 1) },
          { v: "right", dir: new THREE.Vector3(-1, 0, 0) },
          { v: "left", dir: new THREE.Vector3(1, 0, 0) },
          { v: "top", dir: new THREE.Vector3(0, -1, 0) },
          { v: "bottom", dir: new THREE.Vector3(0, 1, 0) },
        ];
        let best: StandardView = "front";
        let bestDot = -Infinity;
        for (const c of candidates) {
          const d = fwd.dot(c.dir);
          if (d > bestDot) { bestDot = d; best = c.v; }
        }
        this.setStandardView(best, animate);
        return;
      }
    }
    const xb = new THREE.Vector3(plane.xdir.x, plane.xdir.y, plane.xdir.z).normalize();
    const yb = new THREE.Vector3(plane.ydir.x, plane.ydir.y, plane.ydir.z).normalize();
    const nb = new THREE.Vector3().crossVectors(xb, yb).normalize();
    const orig = new THREE.Vector3(plane.origin.x, plane.origin.y, plane.origin.z);
    this.viewToPlane(nb, orig, xb, yb, animate);
  }

  /** Aligns camera orthogonally to a plane with zero gimbal lock or pole skew. */
  viewToPlane(normal: THREE.Vector3, origin?: THREE.Vector3, xdir?: THREE.Vector3, ydir?: THREE.Vector3, animate = true) {
    const n = normal.clone().normalize();
    if (n.lengthSq() < 0.1) return;

    let right: THREE.Vector3;
    let up: THREE.Vector3;
    let back = n.clone();

    if (xdir && ydir) {
      right = xdir.clone().normalize();
      up = ydir.clone().normalize();
      back = new THREE.Vector3().crossVectors(right, up).normalize();
    } else {
      const refUp = Math.abs(n.y) > 0.95 ? new THREE.Vector3(0, 0, -Math.sign(n.y) || -1) : new THREE.Vector3(0, 1, 0);
      right = new THREE.Vector3().crossVectors(refUp, back).normalize();
      up = new THREE.Vector3().crossVectors(back, right).normalize();
    }

    // If camera is already aligned within 2° of +back, flip 180° (SolidWorks Normal To behavior) unless entering a sketch
    const curBack = new THREE.Vector3(0, 0, 1).applyQuaternion(this.quat);
    if (!this.snap?.sketch && curBack.dot(back) > 0.999) {
      back.negate();
      right.negate();
    }

    const mat = new THREE.Matrix4().makeBasis(right, up, back);
    const toQuat = new THREE.Quaternion().setFromRotationMatrix(mat);
    const toTarget = origin ? origin.clone() : this.target.clone();
    this.pushViewHistory();

    if (animate) {
      this.animateTo(toTarget, toQuat, this.distance, "正视于", 260);
    } else {
      this.target.copy(toTarget);
      this.quat.copy(toQuat);
      this.setViewName("正视于");
      this.invalidate();
    }
  }

  setStandardView(name: StandardView, animate = true) {
    let dir: THREE.Vector3;
    let up = new THREE.Vector3(0, 1, 0);

    switch (name) {
      case "front":
        dir = new THREE.Vector3(0, 0, 1);
        break;
      case "back":
        dir = new THREE.Vector3(0, 0, -1);
        break;
      case "right":
        dir = new THREE.Vector3(1, 0, 0);
        break;
      case "left":
        dir = new THREE.Vector3(-1, 0, 0);
        break;
      case "top":
        dir = new THREE.Vector3(0, 1, 0);
        up = new THREE.Vector3(0, 0, -1);
        break;
      case "bottom":
        dir = new THREE.Vector3(0, -1, 0);
        up = new THREE.Vector3(0, 0, 1);
        break;
      case "dimetric":
        dir = new THREE.Vector3(0.45, 0.45, 0.77).normalize();
        break;
      case "trimetric":
        dir = new THREE.Vector3(0.56, 0.41, 0.72).normalize();
        break;
      case "iso":
      default:
        dir = new THREE.Vector3(1, 1, 1).normalize();
        break;
    }

    this.orientCamera(dir, up, STANDARD_VIEW_NAMES[name], animate);
  }

  setObliqueView(normal: THREE.Vector3) {
    this.orientCamera(normal.clone().normalize(), new THREE.Vector3(0, 1, 0), "自定义", true);
  }

  private orientCamera(dir: THREE.Vector3, up: THREE.Vector3, label: string, animate: boolean) {
    this.pushViewHistory();
    const right = new THREE.Vector3().crossVectors(up, dir).normalize();
    const trueUp = new THREE.Vector3().crossVectors(dir, right).normalize();
    const toQuat = new THREE.Quaternion().setFromRotationMatrix(new THREE.Matrix4().makeBasis(right, trueUp, dir));

    if (animate && viewControls().fitStandard) {
      const { center, dist } = this.fitBounds("all", toQuat);
      this.animateTo(center, toQuat, dist, label, 260);
    } else if (animate) {
      this.animateTo(this.target.clone(), toQuat, this.distance, label, 260);
    } else {
      this.quat.copy(toQuat);
      this.setViewName(label);
      this.invalidate();
    }
  }

  previousView() {
    this.flushNavigation();
    this.wheelHistoryAt = -Infinity;
    this.lastZoomAnchor = null;
    const prev = this.viewHistory.pop();
    if (!prev) return;
    this.animateTo(prev.target, prev.quat, prev.distance, prev.viewName, 240);
  }

  private pushViewHistory() {
    this.flushNavigation();
    this.wheelHistoryAt = -Infinity;
    this.lastZoomAnchor = null;
    const last = this.viewHistory[this.viewHistory.length - 1];
    if (
      last &&
      last.target.distanceTo(this.target) < 1e-7 &&
      last.quat.angleTo(this.quat) < 1e-7 &&
      Math.abs(last.distance - this.distance) < 1e-7
    ) {
      return;
    }
    this.viewHistory.push({
      target: this.target.clone(),
      quat: this.quat.clone(),
      distance: this.distance,
      viewName: this.viewName,
    });
    if (this.viewHistory.length > 10) this.viewHistory.shift();
  }

  private animateTo(toTarget: THREE.Vector3, toQuat: THREE.Quaternion, toDist: number, viewName: string, durationMs = 260) {
    this.hoverPreview.cancel();
    // Dimensions can match the finished view before the first motion RAF.
    // Clear the transition only after the destination frame is submitted.
    this.canvas.dataset.cameraTransition=viewName;
    this.anim = {
      fromTarget: this.target.clone(),
      toTarget: toTarget.clone(),
      fromQuat: this.quat.clone(),
      toQuat: toQuat.clone().normalize(),
      fromDist: this.distance,
      toDist,
      startMs: performance.now(),
      durationMs,
    };
    this.setViewName(viewName);
    if (!viewControls().animate) this.finishCameraAnimation();
    this.invalidate();
  }

  private finishCameraAnimation() {
    if (this.anim) this.stepAnim(this.anim.startMs + this.anim.durationMs);
  }

  private stepAnim(now: number) {
    if (!this.anim) return;
    const { startMs, durationMs } = this.anim;
    const raw = now >= startMs + durationMs ? 1 : clamp((now - startMs) / durationMs, 0, 1);
    const t = 1 - Math.pow(1 - raw, 3); // cubic ease-out
    this.target.lerpVectors(this.anim.fromTarget, this.anim.toTarget, t);
    this.quat.slerpQuaternions(this.anim.fromQuat, this.anim.toQuat, t).normalize();
    this.distance = this.anim.fromDist + (this.anim.toDist - this.anim.fromDist) * t;
    this.silhouetteDirty = true;
    if (raw >= 1) {
      this.anim = null;
    }
  }

  private setViewName(name: string) {
    this.viewName = name;
    this.host.onViewChange?.({ name, canPrevious: this.viewHistory.length > 0 });
  }

  private syncViewNameFromCamera() {
    const fwd = new THREE.Vector3(0, 0, 1).applyQuaternion(this.quat);
    const axes: [StandardView, THREE.Vector3][] = [
      ["front", new THREE.Vector3(0, 0, 1)],
      ["back", new THREE.Vector3(0, 0, -1)],
      ["right", new THREE.Vector3(1, 0, 0)],
      ["left", new THREE.Vector3(-1, 0, 0)],
      ["top", new THREE.Vector3(0, 1, 0)],
      ["bottom", new THREE.Vector3(0, -1, 0)],
    ];
    for (const [k, v] of axes) {
      if (fwd.dot(v) > 0.995) {
        this.setViewName(STANDARD_VIEW_NAMES[k]);
        return;
      }
    }
    this.setViewName("自定义");
  }

  private fitBounds(scope: "all" | "sketch" | "selection", orientation: THREE.Quaternion) {
    const box = new THREE.Box3();
    let any = false;

    const addPoint = (w: THREE.Vector3) => { box.expandByPoint(w); any = true; };

    if (scope === "selection" && this.selectedItems.length > 0) {
      for (const item of this.selectedItems) {
        if (item.point) addPoint(new THREE.Vector3(item.point.x, item.point.y, item.point.z));
        if (item.edgeRef) {
          addPoint(new THREE.Vector3(item.edgeRef.a.x, item.edgeRef.a.y, item.edgeRef.a.z));
          addPoint(new THREE.Vector3(item.edgeRef.b.x, item.edgeRef.b.y, item.edgeRef.b.z));
        }
      }
    }

    if (!any && (scope === "sketch" || (scope === "all" && this.snap?.sketch))) {
      const sk = this.snap?.sketch;
      if (sk) {
        for (const e of entitiesOf(sk)) {
          // The support centre of a finite ellipse can be far outside
          // the sketch. Fit the same contour that is drawn and picked.
          if (e.kind === "ellipse" || e.kind === "partial_ellipse" || e.kind === "centerpoint_arc_slot") {
            for (const p of this.entityPoints(sk, e)) addPoint(this.toWorld(sk, p));
            continue;
          }
          for (const p of e.pts) addPoint(this.toWorld(sk, p));
          if (e.kind === "circle" && e.pts[0] && e.radius) {
            const r = e.radius;
            addPoint(this.toWorld(sk, { x: e.pts[0].x - r, y: e.pts[0].y - r }));
            addPoint(this.toWorld(sk, { x: e.pts[0].x + r, y: e.pts[0].y + r }));
          }
        }
        if (this.visibility.dimensions) {
          for (const c of constraintsOf(sk)) {
            if (c.pos && c.labelPlaced) addPoint(this.toWorld(sk, c.pos));
          }
        }
      }
    }

    if (this.flatDisplay) {
      box.setFromObject(this.previewGroup);
      any=!box.isEmpty();
    } else if (!any || scope === "all") {
      if (!this.pendingBounds.bounds.isEmpty()) { box.union(this.pendingBounds.bounds); any=true; }
      if (this.isAssemblyMode()) {
        if (this.assemblyLayer.computeWorldBounds(box)) {
          any = true;
        }
      } else {
        for (const b of this.bodyCache) {
          if (b.hidden || this.visibility.hiddenIds.has(b.id)) continue;
          if (!b.mesh.geometry.boundingBox) b.mesh.geometry.computeBoundingBox();
          if (b.mesh.geometry.boundingBox && !b.mesh.geometry.boundingBox.isEmpty()) {
            box.union(b.mesh.geometry.boundingBox);
            any = true;
          }
        }
      }
    }

    if (!any) {
      if (this.sketchBasis) {
        const o = this.sketchBasis.origin;
        box.set(o.clone().addScalar(-60), o.clone().addScalar(60));
      } else {
        box.set(new THREE.Vector3(-60, -60, -40), new THREE.Vector3(60, 60, 40));
      }
    }

    const center = box.getCenter(new THREE.Vector3());
    const min = box.min, max = box.max;
    const corners = [
      new THREE.Vector3(min.x, min.y, min.z), new THREE.Vector3(max.x, min.y, min.z),
      new THREE.Vector3(min.x, max.y, min.z), new THREE.Vector3(max.x, max.y, min.z),
      new THREE.Vector3(min.x, min.y, max.z), new THREE.Vector3(max.x, min.y, max.z),
      new THREE.Vector3(min.x, max.y, max.z), new THREE.Vector3(max.x, max.y, max.z),
    ];

    const invQuat = orientation.clone().invert();
    let maxW = 1, maxH = 1, maxD = 1;
    for (const c of corners) {
      const local = c.sub(center).applyQuaternion(invQuat);
      maxW = Math.max(maxW, Math.abs(local.x));
      maxH = Math.max(maxH, Math.abs(local.y));
      maxD = Math.max(maxD, Math.abs(local.z));
    }

    const tanH = halfAngleTan * Math.max(0.25, this.cameraAspect());
    const extra = this.camera instanceof THREE.PerspectiveCamera ? maxD : 0;
    // Leave room above the part for the floating toolbar even when the
    // lower dock reduces the available height on small displays.
    const margin=this.bendOverlay ? clamp(this.cssH/Math.max(1,this.cssH-96),1.28,1.62) : 1.28;
    const dist = clamp(Math.max(maxH / halfAngleTan, maxW / tanH) * margin + extra, 35, 8000);
    return { center, dist };
  }

  fit(scope: "all" | "sketch" | "selection" = "all", animate = true) {
    // Ctrl+1 then F should fit the requested view, even before its first paint.
    if (animate) this.finishCameraAnimation();
    const { center, dist } = this.fitBounds(scope, this.quat);
    if (animate) {
      this.pushViewHistory();
      this.animateTo(center, this.quat.clone(), dist, this.viewName, 240);
    } else {
      this.target.copy(center);
      this.distance = dist;
      this.invalidate();
    }
  }

  // ---- Labels & Relation Glyphs Overlay ----

  setLabels(labels: LabelSpec[]) {
    this.labels = labels;
    while (this.dimLabelEls.length < labels.length) {
      const el = document.createElement("div");
      el.className = "lbl";
      el.style.left = "0px";
      el.style.top = "0px";
      el.style.willChange = "transform";
      el.style.pointerEvents = "auto";
      el.style.cursor = "pointer";
      el.addEventListener("pointerdown", (e) => {
        const idx = Number(el.dataset.idx);
        const spec = this.labels[idx];
        if (!spec || e.button !== 0) return;
        e.stopPropagation();
        if (spec.id && (spec.draggable ?? spec.cls.includes("dim"))) {
          this.dimDrag = { id: spec.id, startX: e.clientX, startY: e.clientY, moved: false };
          const onMove = (me: PointerEvent) => {
            if (!this.dimDrag) return;
            if (!this.dimDrag.moved && Math.hypot(me.clientX - this.dimDrag.startX, me.clientY - this.dimDrag.startY) > 4) {
              this.dimDrag.moved = true;
            }
            if (this.dimDrag.moved) {
              const rect = this.getCanvasRect();
              const skPt = this.sketchPoint(me.clientX - rect.left, me.clientY - rect.top);
              if (skPt) {
                if (this.snap?.sketch) spec.pos.copy(this.toWorld(this.snap.sketch, skPt));
                this.updateDimLabelPositions();
                this.host.onLabelDrag?.(this.dimDrag.id, skPt, false);
              }
            }
          };
          const onUp = (ue: PointerEvent) => {
            window.removeEventListener("pointermove", onMove);
            window.removeEventListener("pointerup", onUp);
            if (!this.dimDrag) return;
            const d = this.dimDrag;
            this.dimDrag = null;
            if (d.moved) {
              const rect = this.getCanvasRect();
              const skPt = this.sketchPoint(ue.clientX - rect.left, ue.clientY - rect.top);
              if (skPt) this.host.onLabelDrag?.(d.id, skPt, true);
            } else {
              this.host.onLabelSelect?.(spec.id ?? spec.text, ue.clientX, ue.clientY);
            }
          };
          window.addEventListener("pointermove", onMove);
          window.addEventListener("pointerup", onUp);
          return;
        }
        this.host.onLabelSelect?.(spec.id ?? spec.text, e.clientX, e.clientY);
      });
      this.dimLayer.appendChild(el);
      this.dimLabelEls.push(el);
    }

    for (let i = 0; i < this.dimLabelEls.length; i++) {
      const el = this.dimLabelEls[i]!;
      const spec = labels[i];
      if (!spec || (!this.visibility.dimensions && spec.cls.includes("dim"))) {
        if (el.style.display !== "none") el.style.display = "none";
        continue;
      }
      el.dataset.idx = String(i);
      if (el.textContent !== spec.text) el.textContent = spec.text;
      const nextCls = `lbl ${spec.cls}${spec.selected ? " sel" : ""}${spec.conflicting ? " conflict" : ""}`;
      if (el.className !== nextCls) el.className = nextCls;
      el.style.color = spec.conflicting ? "#b3261e" : spec.driven ? "#5e6a75" : "";
      el.style.borderColor = spec.conflicting ? "#e28078" : "";
      if (el.style.display !== "") el.style.display = "";
    }
    this.dimLabelSizesDirty = true;
    this.invalidate();
  }

  setRelationGlyphs(glyphs: RelationGlyphSpec[]) {
    this.relGlyphs = glyphs;
    while (this.relGlyphEls.length < glyphs.length) {
      const el = document.createElement("div");
      el.className = "rel-glyph";
      el.style.cssText =
        "position:absolute;left:0;top:0;will-change:transform;transform:translate(-50%,-50%);width:15px;height:15px;border-radius:3px;" +
        "display:flex;align-items:center;justify-content:center;" +
        "border:1px solid #1e7a3d;background:#e5f7ea;color:#146830;cursor:pointer;pointer-events:auto;" +
        "box-shadow:0 1px 2px rgba(0,0,0,.15);user-select:none;";
      el.addEventListener("pointerdown", (e) => {
        if (e.button !== 0) return;
        e.stopPropagation();
        const idx = Number(el.dataset.idx);
        const g = this.relGlyphs[idx];
        if (g) this.host.onRelationSelect?.(g.id, e.clientX, e.clientY);
      });
      this.relLayer.appendChild(el);
      this.relGlyphEls.push(el);
    }
    for (let i = 0; i < this.relGlyphEls.length; i++) {
      const el = this.relGlyphEls[i]!;
      const g = glyphs[i];
      if (!g || !this.visibility.relations) {
        if (el.style.display !== "none") el.style.display = "none";
        continue;
      }
      el.dataset.idx = String(i);
      if (el.dataset.relationKind !== g.kind) {
        el.innerHTML = relationIcon(g.kind);
        el.dataset.relationKind = g.kind;
      }
      if (el.title !== g.title) el.title = g.title;
      el.style.background = g.conflicting ? "#fde8e8" : g.selected ? "#d7e7fb" : "#e5f7ea";
      el.style.borderColor = g.conflicting ? "#d93025" : g.selected ? "#1f74d1" : "#2e9e4b";
      el.style.color = g.conflicting ? "#a51b14" : g.selected ? "#144f94" : "#146830";
      if (el.style.display !== "flex") el.style.display = "flex";
    }
    this.invalidate();
  }

  setCursorBadge(badge: CursorBadgeSpec | null) {
    if (!badge || (!badge.symbol && !badge.hint && !badge.readout && !badge.sizes)) {
      if (this.cursorBadgeEl.style.display !== "none") this.cursorBadgeEl.style.display = "none";
      return;
    }
    if (this.cursorBadgeEl.style.display !== "block") this.cursorBadgeEl.style.display = "block";
    const message = [badge.symbol, t(badge.hint), badge.readout].filter(Boolean).join(" · ");
    const el = this.cursorBadgeEl;
    if (badge.sizes) {
      if (el.childElementCount !== badge.sizes.length+1) {
        el.replaceChildren(document.createElement("span"));
        for (const _ of badge.sizes) el.appendChild(document.createElement("span"));
      }
      const hint = el.children[0]!;
      if (hint.textContent!==message) hint.textContent = message;
      badge.sizes.forEach((field,i) => {
        const chip = el.children[i+1]!;
        const cls = "sk-size" + (field.active ? " active" : "") + (field.locked ? " locked" : "");
        if (chip.className!==cls) chip.className = cls;
        const text = field.label + " " + field.value;
        if (chip.textContent!==text) chip.textContent = text;
      });
    } else if (el.childElementCount || el.textContent!==message) {
      el.textContent = message;
    }
    const { w: cw, h: ch } = this.getCanvasSize();
    const w = this.cursorBadgeEl.offsetWidth, h = this.cursorBadgeEl.offsetHeight;
    const x = badge.x + 14 + w < cw ? badge.x + 14 : badge.x - 14 - w;
    const y = badge.y + 14 + h < ch ? badge.y + 14 : badge.y - 14 - h;
    this.cursorBadgeEl.style.left = "0px";
    this.cursorBadgeEl.style.top = "0px";
    this.cursorBadgeEl.style.transform = `translate3d(${Math.max(4, x)}px,${Math.max(4, y)}px,0)`;
  }

  private getScreenObstacles(): LabelObstacle[] {
    const now = performance.now();
    if (!this.cachedObstacles || now - this.cachedObstaclesAt > 180) {
      const area = this.getCanvasRect();
      const blocked: LabelObstacle[] = [];
      this.cornerObstacle=undefined;
      for (const selector of ["#breadcrumb", "#headsup-bar", "#confirm-corner"]) {
        const el = document.querySelector<HTMLElement>(selector);
        if (!el || el.hidden) continue;
        const r = el.getBoundingClientRect();
        if (r.width && r.height) blocked.push({
          left: r.left - area.left, right: r.right - area.left,
          top: r.top - area.top, bottom: r.bottom - area.top,
        });
        if (el===this.confirmCorner && r.width && r.height) this.cornerObstacle=blocked.at(-1);
      }
      this.cachedObstacles = blocked;
      this.cachedObstaclesAt = now;
    }
    return this.cachedObstacles.slice();
  }

  private updateDimLabelPositions(baseObstacles?: LabelObstacle[]): LabelObstacle[] {
    if (!this.labels.length) return baseObstacles?.slice() ?? [];
    const { w: areaW, h: areaH } = this.getCanvasSize();
    const blocked = this.snap?.sketch && this.visibility.dimensions
      ? (baseObstacles ? baseObstacles.slice() : this.getScreenObstacles())
      : [];
    if (this.dimLabelSizesDirty || this.dimLabelSizes.length < this.labels.length) {
      this.dimLabelSizes = this.labels.map((_, i) => {
        const el = this.dimLabelEls[i];
        return { w: el?.offsetWidth || 24, h: el?.offsetHeight || 18 };
      });
      this.dimLabelSizesDirty = false;
    }
    for (let i = 0; i < this.labels.length; i++) {
      const el = this.dimLabelEls[i];
      const spec = this.labels[i];
      if (!el || !spec) continue;
      if (!this.visibility.dimensions && spec.cls.includes("dim")) {
        if (el.style.display !== "none") el.style.display = "none";
        continue;
      }
      const p = this.project(spec.pos);
      if (p.behind) {
        if (el.style.display !== "none") el.style.display = "none";
        continue;
      }
      const { w, h } = this.dimLabelSizes[i] ?? { w: 24, h: 18 };
      const inside = p.x >= 0 && p.x <= areaW && p.y >= 0 && p.y <= areaH;
      const adjust = !!this.snap?.sketch && spec.cls.includes("dim") && inside && !this.dimDrag;
      const q = adjust ? placeSketchLabel(p, w, h, areaW, areaH, blocked) : p;
      // Keep work bounded for dense sketches. The toolbar exclusions always apply.
      if (adjust && blocked.length < 96) blocked.push({
        left: q.x - w / 2, right: q.x + w / 2, top: q.y - h / 2, bottom: q.y + h / 2,
      });
      const dx = p.x - q.x, dy = p.y - q.y;
      const length = Math.hypot(dx, dy);
      const inset = Math.min(Math.abs(w * length / (2 * dx)), Math.abs(h * length / (2 * dy)));
      const displaced = length > 0 && length > inset;
      if (el.classList.contains("displaced") !== displaced) {
        el.classList.toggle("displaced", displaced);
      }
      if (displaced) {
        el.style.setProperty("--reach", `${(length - inset).toFixed(1)}px`);
        el.style.setProperty("--inset", `${inset.toFixed(1)}px`);
        el.style.setProperty("--angle", `${Math.atan2(dy, dx).toFixed(4)}rad`);
      }
      if (el.style.display !== "") el.style.display = "";
      el.style.transform = `translate3d(${q.x.toFixed(1)}px,${q.y.toFixed(1)}px,0) translate(-50%,-50%)`;
    }
    return blocked;
  }

  private updateRelGlyphPositions(blocked: LabelObstacle[]) {
    if (!this.relGlyphs.length) return;
    const { w, h } = this.getCanvasSize();
    for (let i = 0; i < this.relGlyphs.length; i++) {
      const el = this.relGlyphEls[i];
      const g = this.relGlyphs[i];
      if (!el || !g) continue;
      if (!this.visibility.relations) {
        if (el.style.display !== "none") el.style.display = "none";
        continue;
      }
      const p = this.project(g.pos);
      if (p.behind || p.x<0 || p.y<0 || p.x>w || p.y>h) {
        if (el.style.display !== "none") el.style.display = "none";
        continue;
      }
      // Keep placement work bounded even when a sketch contains thousands
      // of relationships. Dimensions and the toolbar have first priority.
      const q = placeRelationGlyph(p,g.slot,w,h,blocked);
      if (blocked.length < 128) blocked.push({
        left:q.x-7.5, right:q.x+7.5, top:q.y-7.5, bottom:q.y+7.5,
      });
      if (el.style.display !== "flex") el.style.display = "flex";
      el.style.transform = `translate3d(${q.x.toFixed(1)}px,${q.y.toFixed(1)}px,0) translate(-50%,-50%)`;
    }
  }

  private updatePlaneLabels(baseObstacles?: LabelObstacle[]) {
    const hasVisiblePlane = this.planeEntries.some(p => p.mesh.visible);
    if (!hasVisiblePlane) {
      for (const [, el] of this.planeLabelEls) {
        if (el.style.display !== "none") el.style.display = "none";
      }
      return;
    }
    const { w: areaW, h: areaH } = this.getCanvasSize();
    const blocked = baseObstacles ? baseObstacles.slice() : this.getScreenObstacles();
    const anchors: { key: string; el: HTMLDivElement; x: number; y: number; sig: string }[] = [];
    const activeKeys = new Set<string>();
    const localTop = new THREE.Vector3();
    for (const p of this.planeEntries) {
      if (!p.mesh.visible) continue;
      activeKeys.add(p.key);
      let el = this.planeLabelEls.get(p.key);
      if (!el) {
        el = document.createElement("div");
        el.className = "lbl plane";
        el.style.left = "0px";
        el.style.top = "0px";
        el.style.willChange = "transform";
        el.style.pointerEvents = "auto";
        el.style.cursor = "pointer";
        el.addEventListener("pointerdown", (e) => {
          if (e.button !== 0) return;
          e.stopPropagation();
          const current = this.planeEntries.find(q => q.key === p.key);
          if (!current?.mesh.visible) return;
          this.host.onLabelSelect?.(`plane:${p.key}`, e.clientX, e.clientY);
          const item: SelectionItem = { kind: "plane", id: p.key, planeKey: current.key, plane: current.plane, label: current.name };
          this.applySelectionUpdate([item], e.shiftKey || e.ctrlKey || e.metaKey);
        });
        this.planeLayer.appendChild(el);
        this.planeLabelEls.set(p.key, el);
      }
      const nextCls = `lbl plane${this.selectedPlaneKeys.has(p.key) ? " sel" : ""}`;
      const label = p.isStandard ? t(p.name) : p.name;
      if (el.textContent !== label) el.textContent = label;
      if (el.className !== nextCls) el.className = nextCls;
      const half = p.size * 0.44;
      localTop.set(0, half, 0).applyQuaternion(p.mesh.quaternion).add(p.mesh.position);
      const pr = this.project(localTop);
      if (pr.behind || pr.x < 0 || pr.x > areaW || pr.y < 0 || pr.y > areaH) {
        if (el.style.display !== "none") el.style.display = "none";
      } else {
        if (el.style.display !== "") el.style.display = "";
        anchors.push({ key: p.key, el, x: pr.x, y: pr.y, sig: `${label}|${nextCls}` });
      }
    }
    // Measure only uncached/changed plane labels before any positional writes
    for (const a of anchors) {
      const cached = this.planeLabelSizes.get(a.key);
      if (!cached || cached.sig !== a.sig || cached.w === 0) {
        this.planeLabelSizes.set(a.key, {
          w: a.el.offsetWidth || 56,
          h: a.el.offsetHeight || 18,
          sig: a.sig,
        });
      }
    }
    for (const anchor of anchors) {
      const { el } = anchor;
      const sz = this.planeLabelSizes.get(anchor.key)!;
      const pos = placeSketchLabel(anchor, sz.w, sz.h, areaW, areaH, blocked);
      if (blocked.length < 96) blocked.push({
        left: pos.x - sz.w / 2, right: pos.x + sz.w / 2, top: pos.y - sz.h / 2, bottom: pos.y + sz.h / 2,
      });
      el.style.transform = `translate3d(${pos.x.toFixed(1)}px,${pos.y.toFixed(1)}px,0) translate(-50%,-50%)`;
    }
    for (const [k, el] of this.planeLabelEls) {
      if (!activeKeys.has(k) && el.style.display !== "none") el.style.display = "none";
    }
  }

  // ---- Camera Matrix, Resize & Render ----

  private cameraAspect() {
    return this.cssW > 0 && this.cssH > 0 ? this.cssW / this.cssH : 1;
  }

  private updateCamera(sizeChanged = false) {
    const aspect = this.camera instanceof THREE.PerspectiveCamera ? this.camera.aspect : this.cameraAspect();
    const samePose =
      this.distance === this.lastCamDist &&
      this.target.equals(this.lastCamTarget) && this.quat.equals(this.lastCamQuat);
    if (samePose) {
      const aspectChanged = aspect !== this.lastCamAspect;
      if (aspectChanged) {
        this.lastCamAspect = aspect;
        if (this.camera instanceof THREE.OrthographicCamera) {
          this.camera.left = -this.camera.top * aspect;
          this.camera.right = this.camera.top * aspect;
        }
        this.camera.updateProjectionMatrix();
      }
      if ((sizeChanged || aspectChanged) && this.snap?.sketch) this.host.onSketchCameraChange?.();
      return;
    }
    this.silhouetteDirty = true;
    this.lastCamDist = this.distance;
    this.lastCamAspect = aspect;
    this.lastCamTarget.copy(this.target);
    this.lastCamQuat.copy(this.quat);

    const fwd = this.camFwdScratch.set(0, 0, -1).applyQuaternion(this.quat);
    const up = this.camUpScratch.set(0, 1, 0).applyQuaternion(this.quat);
    this.camera.quaternion.copy(this.quat);
    this.camera.up.copy(up);
    if (this.camera instanceof THREE.OrthographicCamera) {
      const halfH = this.distance * halfAngleTan;
      this.camera.left = -halfH * aspect;
      this.camera.right = halfH * aspect;
      this.camera.bottom = -halfH;
      this.camera.top = halfH;
      // Leave the eye outside the part even when zoomed in more than
      // its depth. A close zoom must not silently section a deep body.
      const extent = this.depthBounds.radius + this.depthBounds.center.distanceTo(this.target);
      const eye = Math.max(500, this.distance, extent + 10);
      this.camera.near = 0.1;
      this.camera.far = 2 * eye;
      this.camera.position.copy(this.target).addScaledVector(fwd, -eye);
    } else {
      this.camera.position.copy(this.target).addScaledVector(fwd, -this.distance);
      this.camera.near = Math.max(0.1, this.distance * 0.002);
      this.camera.far = Math.max(20000, this.distance * 40);
    }
    this.camera.updateMatrixWorld();
    this.camera.updateProjectionMatrix();

    // Keep az/el approximately synced for legacy inspectors
    this.el = Math.asin(clamp(-fwd.y, -1, 1));
    this.az = Math.atan2(-fwd.x, -fwd.z);
    if (this.snap?.sketch) this.host.onSketchCameraChange?.();
  }

  private resize(observed = false) {
    this.resizePending = false;
    const parent = this.canvas.parentElement;
    if (!parent) return;
    const w = this.probeBuffer ? 1200 : parent.clientWidth;
    const dockHeight = this.modelDock?.offsetHeight ?? 0;
    if (this.modelDock && parent.style.getPropertyValue("--motion-height") !== dockHeight + "px") {
      parent.style.setProperty("--motion-height", dockHeight + "px");
    }
    const h = this.probeBuffer ? 750 : Math.max(0, parent.clientHeight - dockHeight);
    if (w === 0 || h === 0) return;
    const ratio = this.probeBuffer ? 2 : globalThis.devicePixelRatio || 1;
    const sizeChanged = w !== this.cssW || h !== this.cssH;
    if (!sizeChanged && ratio === this.pixelRatio) return;
    this.pixelRatio = ratio;
    if (sizeChanged) {
      this.cssW = w;
      this.cssH = h;
      this.canvasRect = null;
      this.cachedObstacles = null;
      this.lastZoomAnchor = null;
      this.resolution.set(w, h);
      if (this.camera instanceof THREE.PerspectiveCamera) this.camera.aspect = w / h;
      this.updateCamera(true);
      if (observed && this.adaptiveMotion && (this.cpu || this.rasterReason || this.bufferPixelRatio(true) < this.bufferPixelRatio(false))) {
        // A full-resolution draw can block until the next resize notification.
        // Reduce the buffer on the first frame so slow renderers benefit too.
        this.resizeMotion.moved(performance.now(), true);
      }
    }
    this.triadDirty = true;
    this.invalidate();
  }

  private get constrainedMotion() {
    return this.adaptiveMotion && this.motion.moving && this.navigationStats.underPressure;
  }

  private bufferPixelRatio(moving: boolean) {
    return viewportPixelRatio(this.cssW, this.cssH, this.pixelRatio, moving,
      this.macViewport || this.linuxViewport, this.softwareGL);
  }

  private syncDrawingBuffer(moving: boolean) {
    const w = this.cssW, h = this.cssH;
    if (!this.renderer || this.rasterReason || !w || !h) return;
    if (moving && (this.motion.moving || this.anim) && this.canRasterNavigate) {
      if (this.navigationRaster===undefined) this.navigationRaster=NavigationRaster.create(this.canvas);
      if (this.navigationRaster) return;
    }
    const ratio = this.bufferPixelRatio(moving);
    if (this.renderer.getPixelRatio() !== ratio ||
        this.canvas.width !== Math.floor(w * ratio) || this.canvas.height !== Math.floor(h * ratio)) {
      this.renderer.setDrawingBufferSize(w, h, ratio);
    }
  }

  private get canRasterNavigate() {
    return this.softwareGL && this.adaptiveMotion && !this.sectionCfg?.enabled &&
      !this.snap?.sketch && !this.snap?.sketch3d && this.snap?.docType!=="drawing" &&
      (this.style==="shadedEdges" || this.style==="shaded");
  }

  private get immediateNavigationPreview() {
    return this.canRasterNavigate || (this.adaptiveMotion && (!!this.cpu || !!this.rasterReason ||
      (this.isAssemblyMode() && this.assemblyLayer.denseView)));
  }

  private computeTriadDragDistance(
    drag: { center: Vec3; dir: Vec3; startPointer: { x: number; y: number } },
    x: number,
    y: number,
  ): number {
    const o = new THREE.Vector3(drag.center.x, drag.center.y, drag.center.z);
    const d = new THREE.Vector3(drag.dir.x, drag.dir.y, drag.dir.z).normalize();
    const p0 = this.project(o);
    const p1 = this.project(o.clone().addScaledVector(d, 20));
    const axisScreen = new THREE.Vector2(p1.x - p0.x, p1.y - p0.y);
    const pxPer20 = axisScreen.length();
    if (pxPer20 < 1) return 0;
    const dir2 = axisScreen.normalize();
    const deltaPx = (x - drag.startPointer.x) * dir2.x + (y - drag.startPointer.y) * dir2.y;
    const deltaWorld = (deltaPx / pxPer20) * 20;
    return Math.round(deltaWorld * 10) / 10;
  }

  private readonly drawScene = () => {
    if (!this.renderer) return;
    this.renderer.clear(true, true, true);
    this.background.visible = !this.nativeVibrancy;
    this.renderer.render(this.scene, this.camera);
  };

  private render(constrained = false, blur = false, motionPreview = false) {
    const renderer = this.renderer;
    if (!renderer && !this.cpu && !this.rasterReason) return;
    const assembly = this.isAssemblyMode();
    if (assembly && this.assemblyLayer.hasExplodeTriad()) {
      this.assemblyLayer.updateTriadScale(this.distance);
    }
    this.updateSilhouettes(constrained);
    const assemblyFrame = assembly ? this.assemblyLayer.prepareFrame(this.camera, motionPreview) : undefined;
    const { w: cw, h: ch } = this.getCanvasSize();
    this.keepHandleAccessible(ch);
    if (this.previewAxis) this.updateAxisPreviewScale(ch);
    const hasPmi = !!(this.pmi.trial.length || this.snap?.modelDimensions?.length);
    const hasSketchDims = !!(this.labels.length && this.snap?.sketch && this.visibility.dimensions);
    const hasVisPlanes = this.planeEntries.some(p => p.mesh.visible);
    const baseObstacles = (hasPmi || hasSketchDims || hasVisPlanes || (this.relGlyphs.length && this.visibility.relations)) ? this.getScreenObstacles() : undefined;

    const labelBoxes = this.updateDimLabelPositions(baseObstacles);
    this.updateRelGlyphPositions(labelBoxes);
    this.updatePlaneLabels(baseObstacles);
    this.pmi.update(
      this.planeLayer,
      this.snap,
      this.camera,
      cw,
      ch,
      this.visibility.dimensions,
      this.visibility.hiddenIds,
      hasPmi && baseObstacles ? baseObstacles.slice() : [],
      this.host,
      () => this.invalidate(),
    );
    this.datumOverlay.update(
      this.planeLayer,
      this.snap,
      this.camera,
      cw,
      ch,
      this.visibility.hiddenIds,
      this.selectedItems,
      (item, e) => this.applySelectionUpdate([item], e.shiftKey || e.ctrlKey || e.metaKey),
    );

    if (this.rasterReason && this.navigationRaster) {
      this.movingDrawCalls=this.navigationRaster.paint(this.scene,this.camera,cw,ch,this.bgMat,
        this.adaptiveResolution,this.rasterReason);
    } else if (!renderer) {
      this.movingDrawCalls=this.cpu!.draw(this.scene,this.camera,cw,ch,this.adaptiveResolution);
    } else if (this.navigationRaster && this.canRasterNavigate && motionPreview) {
      this.movingDrawCalls=this.navigationRaster.paint(this.scene,this.camera,cw,ch,this.bgMat);
    } else if (blur) {
      this.navigationRaster?.restore();
      this.motionBlur.draw(renderer, () => {
        this.drawScene();
        this.movingDrawCalls = renderer.info.render.calls;
      });
      this.movingDrawCalls += renderer.info.render.calls;
    } else {
      const sources = this.canRasterNavigate && assembly && !motionPreview
        ? this.assemblyLayer.projectionSources() : undefined;
      let projected = 0, culled = 0;
      if (sources?.size && this.camera instanceof THREE.OrthographicCamera) {
        this.projections ??= new AssemblyProjection();
        projected = this.projections.draw(renderer,this.scene,this.camera,sources,this.drawScene);
        culled = this.projections.culled;
      } else this.drawScene();
      if (culled) this.canvas.dataset.culledCopies=String(culled);
      else if (this.canvas.dataset.culledCopies) delete this.canvas.dataset.culledCopies;
      if (projected) this.canvas.dataset.projectedCopies = String(projected);
      else if (this.canvas.dataset.projectedCopies) delete this.canvas.dataset.projectedCopies;
      this.navigationRaster?.restore();
      if (this.motion.moving && this.motionBlur.poseChanged) this.movingDrawCalls = renderer.info.render.calls;
    }
    // Report the frame actually drawn, including the Linux CPU preview.
    if (this.snap && (this.rasterReason || !renderer?.getContext().isContextLost())) {
      const info = this.canvas.dataset;
      const backend = renderer && !this.rasterReason ? "webgl2" : "canvas2d";
      const projection = this.camera instanceof THREE.OrthographicCamera ? "orthographic" : "perspective";
      const copies = String(this.isAssemblyMode() ? this.assemblyLayer.instancedCopies() : 0);
      if (info.instancedCopies !== copies) info.instancedCopies = copies;
      // Pages can finish or be evicted without changing the document revision.
      const leaves = String(this.isAssemblyMode() ? this.assemblyLayer.visibleLeafCount() : 0);
      if (info.assemblyLeaves !== leaves) info.assemblyLeaves = leaves;
      const rev = String(this.snap.revision);
      if (info.revision !== rev || info.doc !== this.snap.docId || info.renderer !== backend || info.projection !== projection) {
        info.projection = projection;
        this.navigationStats.reset();
        this.usedFallback = false;
        this.blurredFrames = 0;
        this.completedGesture = undefined;
        delete info.navigation;
        info.renderer = backend;
        info.doc = this.snap.docId;
        info.kind = this.snap.docType || "part";
        info.surfaces = String(info.kind === "part" ? this.bodyCache.filter(b => b.surfaceId &&
          (b.mesh.visible || b.sharpEdges?.visible)).length : 0);
        info.revision = rev;
      }
    }
    return assemblyFrame;
  }

  /**
   * Synchronously renders the WebGL viewport into an offscreen 2D canvas for
   * MCP visual inspection (`preserveDrawingBuffer` is false, so we render
   * immediately before blitting). Restores camera & display style cleanly.
   */
  captureSnapshot(opts: CaptureViewportOptions = {}): CaptureViewportResult {
    if (!this.renderer || this.renderer.getContext().isContextLost()) throw Error("三维视口不可用");
    if (!this.pendingBounds.bounds.isEmpty()) throw Error("可见几何尚未加载完成，请先加载组件或调整视口预算");
    const view: CaptureViewMode = opts.view ?? "iso";
    const side = opts.sideView ?? sideView();
    const width = Math.max(64, Math.min(2048, Math.round(opts.width ?? 768)));
    const height = Math.max(64, Math.min(2048, Math.round(opts.height ?? 576)));
    const reqFormat = opts.format ?? "jpeg";
    const quality = clamp(opts.quality ?? 0.82, 0.1, 1);
    const keepCamera = opts.keepCamera ?? false;
    const doFit = opts.fit ?? true;

    this.flushNavigation();
    const prevTarget = this.target.clone();
    const prevQuat = this.quat.clone();
    const prevDist = this.distance;
    const prevViewName = this.viewName;
    const prevAnim = this.anim;
    const prevStyle = this.style;
    const prevHistory = this.viewHistory.slice();
    const prevWheelAt = this.wheelHistoryAt;
    const prevZoomAnchor = this.lastZoomAnchor;

    const out = document.createElement("canvas");
    out.width = width;
    out.height = height;
    const ctx = out.getContext("2d");
    if (!ctx) {
      throw new Error("2D canvas context unavailable for viewport capture");
    }
    if (this.nativeVibrancy) {
      const grad = ctx.createLinearGradient(0, 0, 0, height);
      if (!this.macViewport) {
        const theme = SCENE_THEMES[resolveSceneThemeKey(this.scenePreset)];
        grad.addColorStop(0, theme.top);
        grad.addColorStop(1, theme.bottom);
      } else if (this.nativeDark) {
        grad.addColorStop(0, "#252a33");
        grad.addColorStop(1, "#171a20");
      } else {
        grad.addColorStop(0, "#eef2f7");
        grad.addColorStop(1, "#d5dee8");
      }
      ctx.fillStyle = grad;
    } else {
      ctx.fillStyle = "#e8edf2";
    }
    ctx.fillRect(0, 0, width, height);

    const blitCanvas = (dx: number, dy: number, dw: number, dh: number) => {
      const sw = this.canvas.width;
      const sh = this.canvas.height;
      if (sw <= 0 || sh <= 0) return;
      const srcAspect = sw / sh;
      const dstAspect = dw / dh;
      let sx = 0, sy = 0, cropW = sw, cropH = sh;
      if (srcAspect > dstAspect) {
        cropW = Math.round(sh * dstAspect);
        sx = Math.round((sw - cropW) / 2);
      } else if (srcAspect < dstAspect) {
        cropH = Math.round(sw / dstAspect);
        sy = Math.round((sh - cropH) / 2);
      }
      ctx.drawImage(this.canvas, sx, sy, cropW, cropH, dx, dy, dw, dh);
    };

    // A concurrent MCP capture must never read a downsampled navigation frame.
    if (this.resizePending) this.resize();
    this.syncDrawingBuffer(false);
    const renderSyncView = (v: Exclude<CaptureViewMode, "multi">) => {
      if (v !== "current") {
        this.setStandardView(v, false);
      }
      if (doFit) {
        this.fit("all", false);
      }
      this.updateCamera();
      this.silhouetteDirty = true;
      this.render();
    };

    try {
      this.anim = null;
      if (this.style === "shaded") {
        this.setDisplayStyle("shadedEdges");
      }

      if (view === "multi") {
        const hw = Math.floor(width / 2);
        const hh = Math.floor(height / 2);
        const panels: { v: Exclude<CaptureViewMode, "multi">; label: string; x: number; y: number; w: number; h: number }[] = [
          { v: "iso", label: "ISO", x: 0, y: 0, w: hw, h: hh },
          { v: "front", label: "FRONT", x: hw, y: 0, w: width - hw, h: hh },
          { v: "top", label: "TOP", x: 0, y: hh, w: hw, h: height - hh },
          { v: side, label: side.toUpperCase(), x: hw, y: hh, w: width - hw, h: height - hh },
        ];
        for (const p of panels) {
          renderSyncView(p.v);
          blitCanvas(p.x, p.y, p.w, p.h);
          ctx.save();
          ctx.font = `600 11px ${getViewportFontFamily()}`;
          const tw = ctx.measureText(p.label).width;
          ctx.fillStyle = "rgba(15, 23, 42, 0.72)";
          ctx.fillRect(p.x + 6, p.y + 6, tw + 10, 18);
          ctx.fillStyle = "#f8fafc";
          ctx.textBaseline = "middle";
          ctx.fillText(p.label, p.x + 11, p.y + 15);
          ctx.restore();
        }
        ctx.save();
        ctx.strokeStyle = "rgba(100, 116, 139, 0.55)";
        ctx.lineWidth = 1;
        ctx.beginPath();
        ctx.moveTo(hw + 0.5, 0);
        ctx.lineTo(hw + 0.5, height);
        ctx.moveTo(0, hh + 0.5);
        ctx.lineTo(width, hh + 0.5);
        ctx.stroke();
        ctx.restore();
      } else {
        renderSyncView(view);
        blitCanvas(0, 0, width, height);
      }
    } finally {
      if (this.style !== prevStyle) {
        this.setDisplayStyle(prevStyle);
      }
      if (!keepCamera || view === "multi") {
        this.target.copy(prevTarget);
        this.quat.copy(prevQuat);
        this.distance = prevDist;
        this.anim = prevAnim;
        this.viewHistory = prevHistory;
        this.wheelHistoryAt = prevWheelAt;
        this.lastZoomAnchor = prevZoomAnchor;
        this.setViewName(prevViewName);
      }
      this.updateCamera();
      this.silhouetteDirty = true;
      this.render();
    }

    const reqMime = reqFormat === "png" ? "image/png" : reqFormat === "webp" ? "image/webp" : "image/jpeg";
    let dataUrl = reqMime === "image/png" ? out.toDataURL("image/png") : out.toDataURL(reqMime, quality);
    let mimeType = reqMime;
    if (reqMime === "image/webp" && !dataUrl.startsWith("data:image/webp")) {
      dataUrl = out.toDataURL("image/jpeg", quality);
      mimeType = "image/jpeg";
    }
    return { dataUrl, width, height, mimeType, renderer: "webgl", view };
  }

  // ---- HiDPI Clickable Reference Triad ----

  private hitTestTriad(lx: number, ly: number) {
    for (const z of this.triadHitZones) {
      if (Math.hypot(lx - z.x, ly - z.y) <= z.r) return z;
    }
    return null;
  }

  private drawTriad() {
    if (!this.triadCanvas) return;
    const nativeDark = this.isNativeDark();
    if (
      !this.triadDirty &&
      this.triadHover === this.lastTriadHover &&
      nativeDark === this.lastTriadDark &&
      Math.abs(this.quat.x - this.lastTriadQuat.x) < 1e-6 &&
      Math.abs(this.quat.y - this.lastTriadQuat.y) < 1e-6 &&
      Math.abs(this.quat.z - this.lastTriadQuat.z) < 1e-6 &&
      Math.abs(this.quat.w - this.lastTriadQuat.w) < 1e-6
    ) {
      return;
    }
    this.triadDirty = false;
    this.lastTriadHover = this.triadHover;
    this.lastTriadDark = nativeDark;
    this.lastTriadQuat.copy(this.quat);

    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    const cssW = this.triadCanvas.clientWidth || 76;
    const cssH = this.triadCanvas.clientHeight || 76;
    if (this.triadCanvas.width !== Math.round(cssW * dpr) || this.triadCanvas.height !== Math.round(cssH * dpr)) {
      this.triadCanvas.width = Math.round(cssW * dpr);
      this.triadCanvas.height = Math.round(cssH * dpr);
    }
    const ctx = this.triadCanvas.getContext("2d");
    if (!ctx) return;
    ctx.save();
    ctx.scale(dpr, dpr);
    ctx.clearRect(0, 0, cssW, cssH);

    const cx = cssW * 0.44;
    const cy = cssH * 0.56;
    const len = Math.min(cssW, cssH) * 0.34;
    const invQ = this.quat.clone().invert();

    const triadColors = this.nativeThemeEnabled
      ? (nativeDark
        ? { x: "#ff6355", y: "#46d164", z: "#589dff", origin: "#d6dee8" }
        : { x: "#c93824", y: "#268038", z: "#2059b8", origin: "#333b44" })
      : { ...AXIS_COLORS, origin: "#4a535d" };

    const axes: { key: "x" | "y" | "z"; label: string; v: THREE.Vector3; color: string }[] = [
      { key: "x", label: "X", v: new THREE.Vector3(1, 0, 0).applyQuaternion(invQ), color: triadColors.x },
      { key: "y", label: "Y", v: new THREE.Vector3(0, 1, 0).applyQuaternion(invQ), color: triadColors.y },
      { key: "z", label: "Z", v: new THREE.Vector3(0, 0, 1).applyQuaternion(invQ), color: triadColors.z },
    ];
    // Sort back-to-front by Z so nearer axis overlaps cleanly
    axes.sort((a, b) => a.v.z - b.v.z);

    this.triadHitZones = [{ axis: "iso", x: cx, y: cy, r: 7 }];

    for (const a of axes) {
      const tx = cx + a.v.x * len;
      const ty = cy - a.v.y * len;
      const hovered = this.triadHover === a.key;
      ctx.strokeStyle = hovered ? COLOR_HOVER : a.color;
      ctx.lineWidth = hovered ? 2.6 : 1.9;
      ctx.lineCap = "round";
      ctx.beginPath();
      ctx.moveTo(cx, cy);
      ctx.lineTo(tx, ty);
      ctx.stroke();

      // Arrowhead if axis isn't pointing nearly straight toward/away from camera
      const plen = Math.hypot(a.v.x, a.v.y);
      if (plen > 0.25) {
        const ux = a.v.x / plen, uy = -a.v.y / plen;
        const px = -uy, py = ux;
        ctx.fillStyle = hovered ? COLOR_HOVER : a.color;
        ctx.beginPath();
        ctx.moveTo(tx + ux * 4, ty + uy * 4);
        ctx.lineTo(tx - ux * 3.5 + px * 2.5, ty - uy * 3.5 + py * 2.5);
        ctx.lineTo(tx - ux * 3.5 - px * 2.5, ty - uy * 3.5 - py * 2.5);
        ctx.closePath();
        ctx.fill();
      }

      const lx = cx + a.v.x * (len + 9);
      const ly = cy - a.v.y * (len + 9);
      ctx.font = `${hovered ? "700 10.5px" : "600 10px"} ${getViewportFontFamily()}`;
      ctx.textAlign = "center";
      ctx.textBaseline = "middle";
      if (this.nativeThemeEnabled) {
        ctx.lineWidth = 2.4;
        ctx.lineJoin = "round";
        ctx.strokeStyle = nativeDark ? "rgba(0, 0, 0, 0.72)" : "rgba(255, 255, 255, 0.88)";
        ctx.strokeText(a.label, lx, ly);
      }
      ctx.fillStyle = hovered ? COLOR_HOVER : a.color;
      ctx.fillText(a.label, lx, ly);

      this.triadHitZones.push({ axis: a.key, x: lx, y: ly, r: 10 });
    }

    // Center origin sphere
    ctx.fillStyle = this.triadHover === "iso" ? COLOR_HOVER : triadColors.origin;
    ctx.beginPath();
    ctx.arc(cx, cy, 3.2, 0, Math.PI * 2);
    ctx.fill();
    ctx.restore();
  }
}

// ---- Sampling & 2D Box Helpers ----

function resolveEntityStatus(s: SketchViewEx, e: Entity): "under" | "fully" | "over" {
  const raw = s.entityStates?.[e.id];
  if (raw === "fully" || raw === "fullydefined") return "fully";
  if (raw === "over" || raw === "overdefined" || raw === "conflict" || raw === "conflicting") return "over";
  if (raw === "under" || raw === "underdefined") return "under";
  if (!s.solved) return "over";
  if (s.dof === 0 && s.solved) return "fully";
  return "under";
}

function computeFallbackClosedLoopTris(sk: SketchView): number[] {
  const out: number[] = [];
  for (const e of entitiesOf(sk)) {
    if (e.construction) continue;
    if (e.kind === "circle" && e.pts[0] && (e.radius ?? 0) > 0) {
      const c = e.pts[0];
      const r = e.radius!;
      const n = 48;
      for (let i = 0; i < n; i++) {
        const a0 = (i / n) * Math.PI * 2;
        const a1 = ((i + 1) / n) * Math.PI * 2;
        out.push(c.x, c.y, c.x + Math.cos(a0) * r, c.y + Math.sin(a0) * r, c.x + Math.cos(a1) * r, c.y + Math.sin(a1) * r);
      }
    } else if (e.kind === "ellipse") {
      appendClosedEllipseTriangles(out, e);
    }
  }
  return out;
}

function pointInRect2D(p: { x: number; y: number }, r: { minX: number; minY: number; maxX: number; maxY: number }): boolean {
  return p.x >= r.minX && p.x <= r.maxX && p.y >= r.minY && p.y <= r.maxY;
}

function segmentIntersectsRect2D(
  a: { x: number; y: number },
  b: { x: number; y: number },
  r: { minX: number; minY: number; maxX: number; maxY: number },
): boolean {
  if (pointInRect2D(a, r) || pointInRect2D(b, r)) return true;
  const dx = b.x - a.x, dy = b.y - a.y;
  let t0 = 0, t1 = 1;
  const clip = (p: number, q: number) => {
    if (Math.abs(p) < 1e-12) return q >= 0;
    const t = q / p;
    if (p < 0) { if (t > t1) return false; if (t > t0) t0 = t; }
    else { if (t < t0) return false; if (t < t1) t1 = t; }
    return true;
  };
  return (
    clip(-dx, a.x - r.minX) &&
    clip(dx, r.maxX - a.x) &&
    clip(-dy, a.y - r.minY) &&
    clip(dy, r.maxY - a.y)
  );
}

function triIntersectsRect2D(
  p0: { x: number; y: number },
  p1: { x: number; y: number },
  p2: { x: number; y: number },
  r: { minX: number; minY: number; maxX: number; maxY: number },
): boolean {
  return (
    segmentIntersectsRect2D(p0, p1, r) ||
    segmentIntersectsRect2D(p1, p2, r) ||
    segmentIntersectsRect2D(p2, p0, r)
  );
}

export function clamp(v: number, lo: number, hi: number) {
  return v < lo ? lo : v > hi ? hi : v;
}
