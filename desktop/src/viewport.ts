import { installMCPFrame } from "./mcpFrame";
import * as THREE from "three";
import { LineSegments2 } from "three/examples/jsm/lines/LineSegments2.js";
import { LineSegmentsGeometry } from "three/examples/jsm/lines/LineSegmentsGeometry.js";
import { LineMaterial } from "three/examples/jsm/lines/LineMaterial.js";
import type {
  Snapshot,
  SketchView,
  BodyView,
  AssemblySectionViewResult,
  FaceGroupView as MygoFaceGroupView,
  EdgeGroupView as MygoEdgeGroupView,
  RefPlaneView as MygoRefPlaneView,
  RefAxisView as MygoRefAxisView,
  RefPointView as MygoRefPointView,
  RefCSYSView as MygoRefCSYSView,
  Entity,
  Vec2,
  Vec3,
  EdgeRef,
  FaceRef,
  Plane,
  DraftAnalysisResult, // W2-B
} from "./mygo";
import type { EvalShadingMode } from "./ui_part_adv"; // W2-B
import { entitiesOf } from "./doc";
import { AssemblyViewportLayer, type AssemblyPickResult } from "./viewport_assembly";
import { DimXpertViewportLayer, type DimXpertViewportCallbacks } from "./viewport_dimxpert";
import { renderSketches3DToGroup, sampleAdvanced2DEntity } from "./sketch3d"; // W2-C

export type DisplayStyle = "shadedEdges" | "shaded" | "hlv" | "hidden" | "wire";
export type StandardView =
  | "front" | "back" | "left" | "right" | "top" | "bottom"
  | "iso" | "dimetric" | "trimetric";
export type ScenePreset = "studio" | "plain" | "dark" | "blueprint" | "plainWhite" | "threePoint";
export type SelectionFilter = "all" | "face" | "edge" | "vertex" | "body" | "plane" | "sketch";
export type SelectionKind =
  | "face" | "edge" | "vertex" | "body" | "surface" | "plane" | "axis" | "refPoint" | "refCsys" | "origin"
  | "sketchEntity" | "sketchPoint" | "dimension" | "relation"
  | "component" | "mate" | "drawingView" | "bom" | "balloon";
export type PickKind = SelectionKind | "none" | "handle";

export interface PickResult {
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

export interface RefPointView extends MygoRefPointView {
  hidden?: boolean;
}

export interface RefCSYSView extends MygoRefCSYSView {
  hidden?: boolean;
}

export interface SnapshotEx extends Snapshot {
  bodiesUnchanged?: boolean;
  rollbackAfterId?: string;
  refPlanes?: RefPlaneView[];
  refAxes?: RefAxisView[];
  refPoints?: RefPointView[];
  refCsys?: RefCSYSView[];
  bodies: BodyViewEx[];
  surfaceBodies?: BodyViewEx[];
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
  plane: "Front" | "Top" | "Right" | "custom";
  normal: Vec3;
  offset: number;
  flipped: boolean;
}

export interface FeaturePreviewSpec {
  op: "boss" | "cut" | "detail" | "surface";
  bodies: { positions: number[]; normals?: number[]; edges?: number[]; openEdges?: number[]; isSurface?: boolean }[];
  handle?: FeatureHandleSpec | null;
}

export interface FeatureHandleSpec {
  id: string;
  origin: Vec3;
  dir: Vec3;
  value: number;
  // Fixed length behind the sketch plane for an affine extrusion preview.
  // Undefined for previews requiring a fresh kernel result (e.g. draft).
  fixedDepth?: number;
  unit?: string;
  label?: string;
  min?: number;
  max?: number;
}

export interface RelationGlyphSpec {
  id: string;
  symbol: string;
  title: string;
  pos: THREE.Vector3;
  conflicting?: boolean;
  selected?: boolean;
}

export interface CursorBadgeSpec {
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

export interface ViewportHost {
  onCanvasDown(ev: CanvasEvent): void;
  onCanvasMove(ev: CanvasEvent): void;
  onCanvasUp(ev: CanvasEvent): void;
  onPick(hit: PickResult | null): void;
  onCursor(p: Vec2 | null, world?: Vec3 | null, ev?: CanvasEvent): void;
  onLabelSelect?(idOrText: string, clientX?: number, clientY?: number): void;
  onLabelDrag?(id: string, sketchPos: Vec2, committed: boolean): void;
  onRelationSelect?(id: string, clientX: number, clientY: number): void;
  onSelectionChange?(items: SelectionItem[]): void;
  onHoverChange?(hit: ViewportPick | null): void;
  onBoxMarquee?(rect: { x: number; y: number; w: number; h: number; crossing: boolean } | null): void;
  onBoxSelect?(items: SelectionItem[], crossing: boolean, additive: boolean): void;
  onContextClick?(hit: ViewportPick | null, clientX: number, clientY: number): void;
  onGestureDrag?(phase: "start" | "move" | "end" | "cancel", startX: number, startY: number, curX: number, curY: number): void;
  onGestureDirection?(direction: "up" | "down" | "left" | "right"): void;
  onFeatureHandleStart?(): void;
  onFeatureHandleDrag?(handleId: string, value: number, committed: boolean): void;
  onViewChange?(info: { name: string; canPrevious: boolean }): void;
  onTriadClick?(axis: "x" | "y" | "z" | "-x" | "-y" | "-z" | "iso", viewName: string): void;
  onZoomArea?(rect: { x: number; y: number; w: number; h: number } | null): void;
  onComponentDragStart?(compId: string): void;
  onComponentDragMove?(compId: string, targetPos: Vec3): void;
  onComponentDragEnd?(compId: string, commit: boolean): void;
  onExplodeTriadDrag?(compIds: string[], direction: Vec3, distance: number): void;
  onExplodeTriadEnd?(compIds: string[], direction: Vec3, distance: number): void;
}

interface BodyFaceGroup {
  faceId: number;
  topoId?: string;
  normal: THREE.Vector3;
  center: THREE.Vector3;
  triIndices: number[];
  positions: Float32Array;
}

interface SmoothEdgeRecord {
  ax: number; ay: number; az: number;
  bx: number; by: number; bz: number;
  n1x: number; n1y: number; n1z: number;
  n2x: number; n2y: number; n2z: number;
}

interface BuiltBody {
  id: string;
  isSurface?: boolean;
  mesh: THREE.Mesh;
  stencilBack?: THREE.Mesh;
  stencilFront?: THREE.Mesh;
  sharpEdges: LineSegments2 | null;
  openBoundaryEdges?: LineSegments2 | null;
  hiddenEdges: THREE.LineSegments | null;
  silhouetteLines: THREE.LineSegments | null;
  faceGroups: BodyFaceGroup[];
  triToFace: Int32Array;
  edgeSegments: { a: Vec3; b: Vec3; topoId?: string }[];
  vertices: Vec3[];
  smoothEdges: SmoothEdgeRecord[];
  appearance?: BodyViewEx["appearance"];
  hidden?: boolean;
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

interface RefPointEntry {
  id: string;
  name: string;
  pos: THREE.Vector3;
  hidden: boolean;
  suppressed: boolean;
  rolledBack: boolean;
  group: THREE.Group;
  dot: THREE.Mesh;
  cross: THREE.LineSegments;
}

interface RefCSYSEntry {
  id: string;
  name: string;
  origin: THREE.Vector3;
  xAxis: THREE.Vector3;
  yAxis: THREE.Vector3;
  zAxis: THREE.Vector3;
  hidden: boolean;
  suppressed: boolean;
  rolledBack: boolean;
  group: THREE.Group;
  originDot: THREE.Mesh;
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
  studio: { top: "#eef3f8", bottom: "#c4d1de", bodyColor: "#c5cfd8", hlvFill: "#f4f7fa" },
  plain: { top: "#ffffff", bottom: "#f4f6f8", bodyColor: "#c8d0d8", hlvFill: "#ffffff" },
  blueprint: { top: "#dce9f7", bottom: "#b9d0ea", bodyColor: "#c6d6e6", hlvFill: "#eaf2fb" },
  dark: { top: "#2b313a", bottom: "#1c2026", bodyColor: "#9fb0c0", hlvFill: "#2b313a" },
};

function resolveSceneThemeKey(preset: ScenePreset): "studio" | "plain" | "dark" | "blueprint" {
  if (preset === "plainWhite") return "plain";
  if (preset === "threePoint") return "studio";
  return preset;
}

export class Viewport {
  scene = new THREE.Scene();
  camera: THREE.PerspectiveCamera;
  renderer: THREE.WebGLRenderer;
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
  sectionGroup = new THREE.Group();
  handleGroup = new THREE.Group();
  bendLinesGroup = new THREE.Group(); // Sheet Metal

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
  private planeLabelEls: Map<string, HTMLDivElement> = new Map();
  private relGlyphs: RelationGlyphSpec[] = [];
  private relGlyphEls: HTMLDivElement[] = [];
  private bodyCache: BuiltBody[] = [];
  private lastBodyRev: number | null = null;
  private planeEntries: PlaneEntry[] = [];
  private axisEntries: AxisEntry[] = [];
  private pointEntries: RefPointEntry[] = [];
  private csysEntries: RefCSYSEntry[] = [];
  private refPointPreviewGroup = new THREE.Group();
  private refCsysPreviewGroup = new THREE.Group();
  private originGroup = new THREE.Group();
  // W2-B: 3D Curves, Draft Analysis overlay, and Zebra/Curvature shading modes
  private curves3dGroup = new THREE.Group();
  private draftOverlayGroup = new THREE.Group();
  private evalShadingMode: EvalShadingMode = "none";
  private draftAnalysis: DraftAnalysisResult | null = null;
  private baseBodyMats = new WeakMap<THREE.Mesh, THREE.MeshStandardMaterial>();
  private zebraMaterial: THREE.ShaderMaterial | null = null;

  // Selection & hover visual meshes
  private hoverFaceMesh: THREE.Mesh;
  private selectedFaceMesh: THREE.Mesh;
  private selectedVertices: THREE.Points;
  private hoverVertex: THREE.Points;
  private orbitPivotMesh: THREE.Mesh;
  private sketchSelectedLines: LineSegments2;
  private sketchHoverLines: LineSegments2;
  private sketchHoverPts: THREE.Points;
  private sketchSelectPts: THREE.Points;

  // Section view & stencil cap
  private sectionCfg: SectionViewConfig | null = null;
  private sectionClipPlane = new THREE.Plane(new THREE.Vector3(0, 0, -1), 0);
  private sectionCapMesh: THREE.Mesh;
  private sectionFrameLines: THREE.LineSegments;
  private sectionStencilGroup = new THREE.Group();

  // Feature ghost preview & Instant3D handle
  private activeHandle: FeatureHandleSpec | null = null;
  private readonly handleShaft = new THREE.Mesh(new THREE.CylinderGeometry(0.09, 0.09, 1, 10),
    new THREE.MeshBasicMaterial({ color: "#1f74d1", depthTest: false, transparent: true, opacity: 0.95 }));
  private readonly handleCone = new THREE.Mesh(new THREE.ConeGeometry(0.34, 0.9, 14), this.handleShaft.material);
  private readonly handleHitMesh = new THREE.Mesh(new THREE.SphereGeometry(0.9, 10, 8), new THREE.MeshBasicMaterial({ visible: false }));
  private previewDepth = 0;
  private pendingHandleMove: PointerEvent | null = null;
  private handleHovered = false;
  private draggingHandle: { spec: FeatureHandleSpec; startVal: number; startPointer: { x: number; y: number } } | null = null;

  // 3D Assembly layer, live component drag & explode triad gizmo
  private assemblyLayer: AssemblyViewportLayer;
  private dimXpertLayer: DimXpertViewportLayer;
  private assemblyDragEnabled = true;
  private lastDocType = "part";
  private lastAsmDocId = "";
  private lastAsmCompCount = 0;
  private lastAsmPick: AssemblyPickResult | null = null;
  private compDrag: {
    compId: string;
    pickWorld: THREE.Vector3;
    startCompPos: THREE.Vector3;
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

  // Background gradient scene
  private bgScene = new THREE.Scene();
  private bgCamera = new THREE.OrthographicCamera(-1, 1, 1, -1, 0, 1);
  private bgMat: THREE.ShaderMaterial;

  // Triad
  private triadCanvas: HTMLCanvasElement | null = null;
  private triadHitZones: { axis: "x" | "y" | "z" | "iso"; x: number; y: number; r: number }[] = [];
  private triadHover: string | null = null;

  // Interaction state
  private navMode: "none" | "orbit" | "pan" | "zoom" | "roll" = "none";
  private orbitPivot = new THREE.Vector3();
  private boxDrag: { startX: number; startY: number; curX: number; curY: number; active: boolean; additive: boolean; zoomMode: boolean } | null = null;
  private rmbDrag: { startX: number; startY: number; curX: number; curY: number; active: boolean; hit: ViewportPick | null } | null = null;
  private dimDrag: { id: string; startX: number; startY: number; moved: boolean } | null = null;
  private zoomToAreaMode = false;
  private lastX = 0;
  private lastY = 0;
  private moved = 0;
  private lastMMBDownAt = 0;
  private lastMMBPos = { x: 0, y: 0 };
  private trackpadPanUntil = 0;
  private lastPointer = { x: 0, y: 0, clientX: 0, clientY: 0, world: null as Vec3 | null, sketch: null as Vec2 | null };
  private lastHoverPick: ViewportPick | null = null;

  // Selection state mirrored in viewport
  private selectedItems: SelectionItem[] = [];
  private selectedSketchIds: string[] = [];
  private hoverSketchId: string | null = null;
  private selectedPlaneKeys = new Set<string>();
  private hoverPlaneKey: string | null = null;
  private selectedRefPointIds = new Set<string>();
  private selectedRefCsysIds = new Set<string>();
  private bodyAppearances = new Map<string, { color?: string; opacity?: number; visible?: boolean }>();

  // Camera animation & view history
  private anim: CameraAnim | null = null;
  private viewName = "等轴测";
  private viewHistory: CameraPose[] = [];
  private activeSketchId: string | null = null;
  private snapshotHooks: ((snap: SnapshotEx) => void)[] = [];
  private frameId: number | null = null;
  private readonly resizeObserver: ResizeObserver;
  private readonly cameraTarget = new THREE.Vector3();
  private cameraDistance = NaN;
  private readonly viewProjection = new THREE.Matrix4();
  private readonly projected = new THREE.Vector3();
  private readonly triadRotation = new THREE.Quaternion();
  private triadDirty = true;
  private resizePending = false;
  private pixelRatio = 0;
  private readonly frameStats = { frames: 0, drawCalls: 0, cpuMs: 0 };
  private silhouetteDirty = true;
  private disposed = false;

  constructor(canvas: HTMLCanvasElement, overlay: HTMLElement, host: ViewportHost) {
    this.canvas = canvas;
    installMCPFrame(canvas, () => this.invalidate());
    // Read by inspect(runtime) on demand, without a DOM mutation on every frame.
    Object.assign(canvas, { openSolidFrame: this.frameStats });
    this.overlay = overlay;
    this.host = host;

    this.camera = new THREE.PerspectiveCamera(36, 1, 0.2, 50000);
    this.camera.up.set(0, 1, 0);

    const message = document.createElement("div");
    message.className = "viewport-failure";
    message.setAttribute("role", "alert");
    const unavailable = (reason: string, status: string) => {
      canvas.dataset.renderer = status;
      message.textContent = reason;
      if (!message.isConnected) canvas.parentElement?.appendChild(message);
    };
    try {
      this.renderer = new THREE.WebGLRenderer({ canvas, antialias: true, alpha: false, stencil: true, powerPreference: "high-performance" });
    } catch (error) {
      unavailable("三维视口未能启动。请检查系统 WebView 和 WebGL 2 图形支持后重新打开 openSolid。", "unavailable");
      throw error;
    }
    canvas.addEventListener("webglcontextlost", () => {
      unavailable("图形设备连接中断，正在等待视口恢复。", "lost");
    });
    canvas.addEventListener("webglcontextrestored", () => {
      message.remove();
      this.invalidate();
    });
    this.handleShaft.renderOrder = this.handleCone.renderOrder = 22;
    this.handleGroup.add(this.handleShaft, this.handleCone, this.handleHitMesh);
    this.handleGroup.visible = false;
    this.previewGroup.matrixAutoUpdate = false;
    this.renderer.autoClear = false;
    this.renderer.localClippingEnabled = false;
    this.renderer.outputColorSpace = THREE.SRGBColorSpace;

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
    this.bgScene.add(new THREE.Mesh(new THREE.PlaneGeometry(2, 2), this.bgMat));

    this.assemblyLayer = new AssemblyViewportLayer(this.resolution);
    this.dimXpertLayer = new DimXpertViewportLayer(this.overlay);

    this.scene.add(
      this.bodies,
      this.edges,
      this.curves3dGroup, // W2-B
      this.draftOverlayGroup, // W2-B
      this.assemblyLayer.root,
      this.dimXpertLayer.root,
      this.sectionStencilGroup,
      this.sectionGroup,
      this.sketchGroup,
      this.helpers,
      this.previewGroup,
      this.handleGroup,
      this.bendLinesGroup, // Sheet Metal
      this.overlayGroup,
    );

    // 3-point CAD studio lighting
    const hemi = new THREE.HemisphereLight("#ffffff", "#74818e", 1.85);
    this.scene.add(hemi);
    const key = new THREE.DirectionalLight("#ffffff", 1.75);
    key.position.set(1.1, 1.6, 1.4).multiplyScalar(150);
    this.scene.add(key);
    const fill = new THREE.DirectionalLight("#dbe8f8", 0.95);
    fill.position.set(-1.3, 0.6, 0.9).multiplyScalar(150);
    this.scene.add(fill);
    const rim = new THREE.DirectionalLight("#eef4ff", 0.55);
    rim.position.set(0.2, -1.0, -1.2).multiplyScalar(150);
    this.scene.add(rim);

    // Overlay DOM layers
    this.planeLayer = this.makeOverlayLayer("vp-planes");
    this.dimLayer = this.makeOverlayLayer("vp-dims");
    this.relLayer = this.makeOverlayLayer("vp-rels");
    this.marqueeEl = document.createElement("div");
    this.marqueeEl.style.cssText = "position:absolute;display:none;pointer-events:none;box-sizing:border-box;z-index:8";
    this.cursorBadgeEl = document.createElement("div");
    this.cursorBadgeEl.style.cssText =
      "position:absolute;display:none;pointer-events:none;z-index:10;background:#fffbe6;border:1px solid #d4a615;color:#2b2b2b;" +
      "border-radius:3px;padding:1px 5px;font-size:10.5px;font-weight:600;box-shadow:0 1px 4px rgba(0,0,0,.18);white-space:nowrap;transform:translate(14px, 14px)";
    this.handleCalloutEl = document.createElement("div");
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
      new THREE.PointsMaterial({ color: COLOR_SKETCH_SELECT, size: 9, sizeAttenuation: false, depthTest: false }),
    );
    this.sketchSelectPts.renderOrder = 16;
    this.sketchSelectPts.visible = false;
    this.scene.add(this.sketchSelectPts);

    this.sketchHoverPts = new THREE.Points(
      new THREE.BufferGeometry(),
      new THREE.PointsMaterial({ color: COLOR_HOVER, size: 10, sizeAttenuation: false, depthTest: false }),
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
    this.sectionFrameLines = new THREE.LineSegments(
      frameGeo,
      new THREE.LineBasicMaterial({ color: "#2b7cff", transparent: true, opacity: 0.75 }),
    );
    this.sectionFrameLines.visible = false;
    this.sectionGroup.add(this.sectionFrameLines);

    this.buildStandardPlanes();
    this.buildOrigin();
    this.setStandardView("iso", false);
    this.attach(canvas);
    this.resize();
    this.fit("all", false);

    this.resizeObserver = new ResizeObserver(this.resize);
    this.resizeObserver.observe(canvas.parentElement!);
    window.addEventListener("resize", this.resize);
  }

  private makeOverlayLayer(cls: string): HTMLDivElement {
    const el = document.createElement("div");
    el.className = cls;
    el.style.cssText = "position:absolute;inset:0;pointer-events:none;overflow:hidden";
    return el;
  }

  setTriadCanvas(canvas: HTMLCanvasElement) {
    this.triadCanvas = canvas;
    canvas.style.pointerEvents = "auto";
    canvas.style.cursor = "pointer";
    canvas.addEventListener("pointermove", (e) => {
      const rect = canvas.getBoundingClientRect();
      const hit = this.hitTestTriad(e.clientX - rect.left, e.clientY - rect.top);
      const next = hit?.axis ?? null;
      if (next !== this.triadHover) {
        this.triadHover = next;
        canvas.title = next === "iso" ? "等轴测 (Ctrl+7)" : next ? `正视 ${next.toUpperCase()} 轴 (Shift 反向)` : "";
        this.drawTriad();
      }
    });
    canvas.addEventListener("pointerleave", () => {
      if (this.triadHover !== null) {
        this.triadHover = null;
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
        x: ["right", "left"],
        y: ["top", "bottom"],
        z: ["front", "back"],
      };
      const targetView = flip ? viewMap[hit.axis][1] : viewMap[hit.axis][0];
      this.setStandardView(targetView);
      const axisArg = flip ? (`-${hit.axis}` as "-x" | "-y" | "-z") : hit.axis;
      this.host.onTriadClick?.(axisArg, this.viewName);
    });
    this.drawTriad();
  }

  invalidate() {
    if (!this.disposed && this.frameId === null) this.frameId = requestAnimationFrame(this.drawFrame);
  }

  private readonly drawFrame = (now: number) => {
    const start = performance.now();
    if (this.canvas.hidden) {
      this.frameId = null;
      this.anim = null;
      return;
    }
    if (this.resizePending) {
      this.renderer.setDrawingBufferSize(this.resolution.x, this.resolution.y, this.pixelRatio);
      this.resizePending = false;
    }
    // Consume the most recent pointer sample before submitting this same frame.
    if (this.pendingHandleMove) this.updateHandleDrag(this.pendingHandleMove, false);
    this.frameId = null;
    if (this.anim) this.stepAnim(now);
    this.updateCamera();
    if (this.triadDirty || !this.triadRotation.equals(this.quat)) {
      this.triadDirty = false;
      this.triadRotation.copy(this.quat);
      this.drawTriad();
    }
    this.render();
    this.frameStats.frames++;
    this.frameStats.drawCalls = this.renderer.info.render.calls;
    this.frameStats.cpuMs = Math.round((performance.now() - start) * 100) / 100;
    if (this.anim) this.invalidate();
  };

  dispose() {
    this.disposed = true;
    this.resizeObserver.disconnect();
    window.removeEventListener("resize", this.resize);
    if (this.frameId !== null) cancelAnimationFrame(this.frameId);
    this.clearGhostPreview();
    for (const mesh of [this.handleShaft, this.handleCone, this.handleHitMesh]) mesh.geometry.dispose();
    this.handleShaft.material.dispose();
    this.handleHitMesh.material.dispose();
    this.assemblyLayer.dispose();
    this.renderer.dispose();
  }

  private isAssemblyMode(): boolean {
    return this.snap?.docType === "assembly";
  }

  setAssemblyDragEnabled(enabled: boolean): void {
    this.assemblyDragEnabled = enabled;
    if (!enabled && this.compDrag) {
      if (this.compDrag.active) {
        this.host.onComponentDragEnd?.(this.compDrag.compId, false);
      }
      this.compDrag = null;
    }
  }

  highlightComponents(compIds: string[]): void {
    this.assemblyLayer.highlightComponents(compIds);
    this.invalidate();
  }

  highlightInterferencePair(pairIndex: number | null): void {
    this.assemblyLayer.highlightInterferencePair(pairIndex);
    this.invalidate();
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

  getLastPointer() {
    return { ...this.lastPointer };
  }

  setSelectionFilter(filter: SelectionFilter) {
    this.selectionFilter = filter;
  }

  setBoxSelectionEnabled(enabled: boolean) {
    this.boxSelectionEnabled = enabled;
  }

  setZoomToAreaMode(active: boolean) {
    this.zoomToAreaMode = active;
    this.canvas.style.cursor = active ? "zoom-in" : "";
  }

  setScenePreset(preset: ScenePreset) {
    this.scenePreset = preset;
    const theme = SCENE_THEMES[resolveSceneThemeKey(preset)];
    this.bgMat.uniforms.uTop!.value.set(theme.top);
    this.bgMat.uniforms.uBottom!.value.set(theme.bottom);
    this.applyStyle();
    this.invalidate();
  }

  setVisibility(patch: Partial<ViewportVisibility>) {
    const ids = patch.hiddenIds;
    const current = this.visibility.hiddenIds;
    const idsChanged = ids && (ids.size !== current.size || [...ids].some(id => !current.has(id)));
    const rebuild = idsChanged ||
      (patch.sketches !== undefined && patch.sketches !== this.visibility.sketches) ||
      (patch.shadedContours !== undefined && patch.shadedContours !== this.visibility.shadedContours);
    if (patch.hiddenIds !== undefined) {
      this.visibility.hiddenIds = new Set(patch.hiddenIds);
    }
    Object.assign(this.visibility, patch, {
      hiddenIds: this.visibility.hiddenIds,
    });
    this.grid.visible = !!this.snap?.sketch && this.visibility.grid;
    this.originGroup.visible = this.visibility.origin;
    this.syncPlaneAndAxisVisibility();
    if (rebuild && this.snap && !this.isAssemblyMode()) {
      this.rebuildSketch(this.snap);
    }
    this.applyStyle();
    this.invalidate();
  }

  setBodyAppearance(bodyId: string, app: { color?: string; opacity?: number; visible?: boolean } | null) {
    if (!app) this.bodyAppearances.delete(bodyId);
    else this.bodyAppearances.set(bodyId, app);
    this.applyStyle();
    this.invalidate();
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
    const mk = (arr: number[], color: string, opacity: number) => {
      const geo = new THREE.BufferGeometry();
      geo.setAttribute("position", new THREE.Float32BufferAttribute(arr, 3));
      return new THREE.LineSegments(geo, new THREE.LineBasicMaterial({ color, transparent: true, opacity }));
    };
    g.add(mk(minor, "#9fb0bf", 0.35), mk(major, "#7e95aa", 0.58));
    return g;
  }

  private buildStandardPlanes() {
    // SolidWorks Y-up convention matching desktop/internal/cad/vec.go:
    // Front = XY (+Z normal), Top = XZ (+Y normal), Right = YZ (+X normal)
    const defs: { key: string; name: string; plane: Plane }[] = [
      { key: "Front", name: "前视基准面", plane: { origin: { x: 0, y: 0, z: 0 }, xdir: { x: 1, y: 0, z: 0 }, ydir: { x: 0, y: 1, z: 0 } } },
      { key: "Top", name: "上视基准面", plane: { origin: { x: 0, y: 0, z: 0 }, xdir: { x: 1, y: 0, z: 0 }, ydir: { x: 0, y: 0, z: -1 } } },
      { key: "Right", name: "右视基准面", plane: { origin: { x: 0, y: 0, z: 0 }, xdir: { x: 0, y: 0, z: -1 }, ydir: { x: 0, y: 1, z: 0 } } },
    ];
    for (const d of defs) {
      const entry = this.createPlaneEntry(d.key, d.name, d.plane, 140, true);
      this.planeEntries.push(entry);
      this.planes.push(entry.mesh);
      this.planeLabels.push({ key: d.key, name: d.name, mesh: entry.mesh });
    }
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

  private syncPlaneAndAxisVisibility() {
    for (const p of this.planeEntries) {
      const hidden = this.visibility.hiddenIds.has(p.key) || this.visibility.hiddenIds.has(`plane:${p.key}`);
      const vis = !hidden && (p.isStandard ? this.visibility.planes : this.visibility.refPlanes) && !this.snap?.sketch;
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
      } else {
        meshMat.color.set("#6b9ed2");
        meshMat.opacity = 0.06;
        lineMat.color.set("#6b9ed2");
        lineMat.opacity = 0.55;
      }
    }
    for (const a of this.axisEntries) {
      a.line.visible = this.visibility.axes && !this.visibility.hiddenIds.has(a.id) && !this.visibility.hiddenIds.has(`refAxis:${a.id}`);
    }
    const inSketch = !!this.snap?.sketch;
    for (const pt of this.pointEntries) {
      const hidden = pt.hidden || pt.suppressed || pt.rolledBack ||
        this.visibility.hiddenIds.has(pt.id) || this.visibility.hiddenIds.has(`refPoint:${pt.id}`);
      pt.group.visible = !hidden && !inSketch;
      const isSel = this.selectedRefPointIds.has(pt.id);
      const dotMat = pt.dot.material as THREE.MeshBasicMaterial;
      const crossMat = pt.cross.material as THREE.LineBasicMaterial;
      if (isSel) {
        dotMat.color.set(COLOR_SELECT);
        crossMat.color.set(COLOR_SELECT);
      } else {
        dotMat.color.set("#2ebd6b");
        crossMat.color.set("#1c7a45");
      }
    }
    for (const cs of this.csysEntries) {
      const hidden = cs.hidden || cs.suppressed || cs.rolledBack ||
        this.visibility.hiddenIds.has(cs.id) || this.visibility.hiddenIds.has(`refCsys:${cs.id}`);
      cs.group.visible = !hidden && !inSketch;
      const isSel = this.selectedRefCsysIds.has(cs.id);
      (cs.originDot.material as THREE.MeshBasicMaterial).color.set(isSel ? COLOR_SELECT : "#f2c64d");
    }
  }

  private buildOrigin() {
    const len = 24;
    const axes: { dir: THREE.Vector3; color: string }[] = [
      { dir: new THREE.Vector3(1, 0, 0), color: AXIS_COLORS.x },
      { dir: new THREE.Vector3(0, 1, 0), color: AXIS_COLORS.y },
      { dir: new THREE.Vector3(0, 0, 1), color: AXIS_COLORS.z },
    ];
    for (const a of axes) {
      const geo = new THREE.BufferGeometry();
      geo.setAttribute("position", new THREE.Float32BufferAttribute([0, 0, 0, a.dir.x * len, a.dir.y * len, a.dir.z * len], 3));
      const line = new THREE.Line(geo, new THREE.LineBasicMaterial({ color: a.color, transparent: true, opacity: 0.88 }));
      this.originGroup.add(line);
    }
    const dot = new THREE.Mesh(
      new THREE.SphereGeometry(1.15, 14, 10),
      new THREE.MeshBasicMaterial({ color: "#2d333b" }),
    );
    this.originGroup.add(dot);
    this.helpers.add(this.originGroup);
    this.refPointPreviewGroup.visible = false;
    this.refCsysPreviewGroup.visible = false;
    this.helpers.add(this.refPointPreviewGroup);
    this.helpers.add(this.refCsysPreviewGroup);
  }

  private buildCrosshairMesh(pos: THREE.Vector3, dotColor: string, crossColor: string, arm = 4.2, radius = 1.25) {
    const group = new THREE.Group();
    group.position.copy(pos);
    const dot = new THREE.Mesh(
      new THREE.SphereGeometry(radius, 14, 10),
      new THREE.MeshBasicMaterial({ color: dotColor, depthTest: false }),
    );
    dot.renderOrder = 25;
    const crossGeo = new THREE.BufferGeometry().setFromPoints([
      new THREE.Vector3(-arm, 0, 0), new THREE.Vector3(arm, 0, 0),
      new THREE.Vector3(0, -arm, 0), new THREE.Vector3(0, arm, 0),
      new THREE.Vector3(0, 0, -arm), new THREE.Vector3(0, 0, arm),
    ]);
    const cross = new THREE.LineSegments(
      crossGeo,
      new THREE.LineBasicMaterial({ color: crossColor, depthTest: false, transparent: true, opacity: 0.92 }),
    );
    cross.renderOrder = 24;
    group.add(cross, dot);
    return { group, dot, cross };
  }

  private buildCSYSTriadGroup(
    origin: THREE.Vector3,
    xAxis: THREE.Vector3,
    yAxis: THREE.Vector3,
    zAxis: THREE.Vector3,
    len = 22,
    opacity = 0.95,
  ) {
    const group = new THREE.Group();
    group.position.copy(origin);
    const axes: { dir: THREE.Vector3; color: string }[] = [
      { dir: xAxis.clone().normalize(), color: AXIS_COLORS.x },
      { dir: yAxis.clone().normalize(), color: AXIS_COLORS.y },
      { dir: zAxis.clone().normalize(), color: AXIS_COLORS.z },
    ];
    const up = new THREE.Vector3(0, 1, 0);
    for (const a of axes) {
      if (a.dir.lengthSq() < 0.25) continue;
      const shaftLen = len * 0.82;
      const headLen = len * 0.24;
      const geo = new THREE.BufferGeometry().setFromPoints([
        new THREE.Vector3(0, 0, 0),
        a.dir.clone().multiplyScalar(shaftLen),
      ]);
      const line = new THREE.Line(
        geo,
        new THREE.LineBasicMaterial({ color: a.color, depthTest: false, transparent: true, opacity }),
      );
      line.renderOrder = 24;
      const cone = new THREE.Mesh(
        new THREE.ConeGeometry(len * 0.085, headLen, 12),
        new THREE.MeshBasicMaterial({ color: a.color, depthTest: false, transparent: true, opacity }),
      );
      cone.position.copy(a.dir).multiplyScalar(shaftLen + headLen * 0.35);
      cone.quaternion.setFromUnitVectors(up, a.dir);
      cone.renderOrder = 25;
      group.add(line, cone);
    }
    const originDot = new THREE.Mesh(
      new THREE.SphereGeometry(len * 0.075, 14, 10),
      new THREE.MeshBasicMaterial({ color: "#f2c64d", depthTest: false }),
    );
    originDot.renderOrder = 26;
    group.add(originDot);
    return { group, originDot };
  }

  private disposeGroupChildren(group: THREE.Group) {
    while (group.children.length > 0) {
      const child = group.children[0]!;
      group.remove(child);
      if (child instanceof THREE.Group) {
        this.disposeGroupChildren(child);
      } else {
        const obj = child as THREE.Mesh | THREE.Line | THREE.LineSegments;
        obj.geometry?.dispose();
        const m = obj.material;
        if (Array.isArray(m)) m.forEach((mm) => mm.dispose());
        else m?.dispose();
      }
    }
  }

  setRefPointPreview(pos: Vec3 | null) {
    this.disposeGroupChildren(this.refPointPreviewGroup);
    if (!pos) {
      this.refPointPreviewGroup.visible = false;
      this.invalidate();
      return;
    }
    const p = new THREE.Vector3(pos.x, pos.y, pos.z);
    const { group } = this.buildCrosshairMesh(p, "#ff9800", "#ff9800", 5.8, 1.65);
    this.refPointPreviewGroup.add(group);
    this.refPointPreviewGroup.visible = true;
    this.invalidate();
  }

  setRefCSYSPreview(frame: { origin: Vec3; xAxis: Vec3; yAxis: Vec3; zAxis: Vec3 } | null) {
    this.disposeGroupChildren(this.refCsysPreviewGroup);
    if (!frame) {
      this.refCsysPreviewGroup.visible = false;
      this.invalidate();
      return;
    }
    const o = new THREE.Vector3(frame.origin.x, frame.origin.y, frame.origin.z);
    const x = new THREE.Vector3(frame.xAxis.x, frame.xAxis.y, frame.xAxis.z);
    const y = new THREE.Vector3(frame.yAxis.x, frame.yAxis.y, frame.yAxis.z);
    const z = new THREE.Vector3(frame.zAxis.x, frame.zAxis.y, frame.zAxis.z);
    const { group } = this.buildCSYSTriadGroup(o, x, y, z, 26, 0.98);
    this.refCsysPreviewGroup.add(group);
    this.refCsysPreviewGroup.visible = true;
    this.invalidate();
  }

  private attach(canvas: HTMLCanvasElement) {
    canvas.addEventListener("contextmenu", (e) => e.preventDefault());

    canvas.addEventListener("pointerdown", (e) => {
      canvas.setPointerCapture(e.pointerId);
      const rect = canvas.getBoundingClientRect();
      const x = e.clientX - rect.left;
      const y = e.clientY - rect.top;
      this.lastX = e.clientX;
      this.lastY = e.clientY;
      this.moved = 0;
      const ev = this.canvasEvent(e, x, y);

      // Middle mouse button OR Alt+LMB navigation
      if (e.button === 1 || (e.button === 0 && e.altKey && !this.snap?.sketch)) {
        if (e.button === 1) {
          const now = performance.now();
          if (now - this.lastMMBDownAt < 340 && Math.hypot(x - this.lastMMBPos.x, y - this.lastMMBPos.y) < 6) {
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
          this.orbitPivotMesh.visible = true;
        }
        this.invalidate();
        return;
      }

      // Right mouse button: Mouse Gesture Wheel vs Context Menu
      if (e.button === 2) {
        const hit = this.pickAt(x, y);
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
        // 2) Instant3D / Feature Drag Handle
        if (this.activeHandle && this.hitTestFeatureHandle(x, y)) {
          this.anim = null;
          this.host.onFeatureHandleStart?.();
          this.draggingHandle = {
            spec: this.activeHandle,
            startVal: this.activeHandle.value,
            startPointer: { x, y },
          };
          this.updateHandleCallout(x, y, this.activeHandle);
          return;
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
        if (this.isAssemblyMode() && this.assemblyDragEnabled && !ev.ctrl && !ev.shift && !ev.alt) {
          const compHit = this.assemblyLayer.pickComponent(
            x, y, "face", this.camera, this.distance,
            (px, py) => this.toNDC(px, py),
            (p) => this.project(p),
            this.raycaster,
          );
          if (compHit) {
            const comp = this.assemblyLayer.getComponent(compHit.componentId);
            const compPos = this.assemblyLayer.getComponentWorldPosition(compHit.componentId);
            if (comp && !comp.fixed && !comp.suppressed && !comp.patternId && compPos) {
              const pickWorld = new THREE.Vector3(compHit.point.x, compHit.point.y, compHit.point.z);
              const camBack = new THREE.Vector3(0, 0, 1).applyQuaternion(this.quat).normalize();
              this.compDrag = {
                compId: comp.id,
                pickWorld,
                startCompPos: new THREE.Vector3(compPos.x, compPos.y, compPos.z),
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
      if (this.draggingHandle) {
        this.pendingHandleMove = e;
        this.invalidate();
        return;
      }
      const rect = canvas.getBoundingClientRect();
      const x = e.clientX - rect.left;
      const y = e.clientY - rect.top;
      const dx = e.clientX - this.lastX;
      const dy = e.clientY - this.lastY;
      this.lastX = e.clientX;
      this.lastY = e.clientY;
      this.moved += Math.abs(dx) + Math.abs(dy);

      if (this.navMode !== "none") {
        this.applyNavDrag(dx, dy, x, y);
        return;
      }

      if (this.rmbDrag) {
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
        const dist = this.computeTriadDragDistance(this.triadDrag, x, y);
        this.triadDrag.lastDist = dist;
        this.assemblyLayer.setTriadOffset(this.triadDrag.dir, dist);
        this.handleCalloutEl.style.display = "block";
        this.handleCalloutEl.style.transform = "translate(12px,-50%)";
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
          this.compDrag.active = true;
          this.canvas.style.cursor = "grabbing";
          this.host.onComponentDragStart?.(this.compDrag.compId);
        }
        if (this.compDrag.active) {
          this.raycaster.setFromCamera(this.toNDC(x, y), this.camera);
          const hitPt = new THREE.Vector3();
          if (this.raycaster.ray.intersectPlane(this.compDrag.dragPlane, hitPt)) {
            const delta = hitPt.sub(this.compDrag.pickWorld);
            const target = this.compDrag.startCompPos.clone().add(delta);
            this.host.onComponentDragMove?.(this.compDrag.compId, {
              x: target.x,
              y: target.y,
              z: target.z,
            });
          }
          return;
        }
      }

      if (this.boxDrag) {
        this.boxDrag.curX = x;
        this.boxDrag.curY = y;
        if (!this.boxDrag.active && Math.hypot(x - this.boxDrag.startX, y - this.boxDrag.startY) >= 5) {
          this.boxDrag.active = true;
        }
        if (this.boxDrag.active) {
          this.drawMarqueeRect(this.boxDrag.startX, this.boxDrag.startY, x, y, this.boxDrag.zoomMode);
          return;
        }
      }

      const ev = this.canvasEvent(e, x, y);
      // Reuse the same surface ray for the coordinate readout and face hover.
      const surface = ev.sketch ? undefined : this.pick(x, y);
      const worldPt = this.computeCursorWorld(x, y, ev.sketch, surface);
      this.lastPointer = { x, y, clientX: e.clientX, clientY: e.clientY, world: worldPt, sketch: ev.sketch };
      this.host.onCursor(ev.sketch, worldPt, ev);

      this.updateHover(x, y, surface);
      this.host.onCanvasMove(ev);
    });

    canvas.addEventListener("pointerup", (e) => {
      try {
        if (canvas.hasPointerCapture(e.pointerId)) canvas.releasePointerCapture(e.pointerId);
      } catch {
        // Ignore if not captured
      }
      if (this.draggingHandle) {
        this.updateHandleDrag(e, true);
        return;
      }
      const rect = canvas.getBoundingClientRect();
      const x = e.clientX - rect.left;
      const y = e.clientY - rect.top;
      const ev = this.canvasEvent(e, x, y);

      if (this.navMode !== "none") {
        this.navMode = "none";
        this.orbitPivotMesh.visible = false;
        this.syncViewNameFromCamera();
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
          this.host.onContextClick?.(drag.hit, e.clientX, e.clientY);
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
        this.compDrag = null;
        if (cd.active) {
          this.canvas.style.cursor = "";
          this.host.onComponentDragEnd?.(cd.compId, true);
          return;
        }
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

      this.host.onCanvasUp(ev);
    });

    const cancelHandle = () => {
      const drag = this.draggingHandle;
      if (!drag) return;
      this.pendingHandleMove = this.draggingHandle = null;
      this.handleCalloutEl.style.display = "none";
      this.setFeatureHandle(drag.spec);
      this.transformPreview(drag.spec);
      this.host.onFeatureHandleDrag?.(drag.spec.id, drag.startVal, true);
    };
    canvas.addEventListener("pointercancel", cancelHandle);
    canvas.addEventListener("lostpointercapture", cancelHandle);
    canvas.addEventListener("pointerleave", () => {
      if (this.navMode === "none" && !this.draggingHandle) {
        this.clearHover();
        this.host.onHoverChange?.(null);
      }
      this.setCursorBadge(null);
      this.host.onCursor(null, null);
    });

    canvas.addEventListener(
      "wheel",
      (e) => {
        e.preventDefault();
        if (this.draggingHandle) return;
        this.anim = null;
        const rect = canvas.getBoundingClientRect();
        const x = e.clientX - rect.left;
        const y = e.clientY - rect.top;

        // Normalize wheel units across pixels / lines / pages
        const mult = e.deltaMode === 1 ? 18 : e.deltaMode === 2 ? 280 : 1;
        const dx = e.deltaX * mult;
        const dy = e.deltaY * mult;

        // macOS WKWebView trackpad pinch sends wheel with ctrlKey === true
        if (e.ctrlKey) {
          const factor = Math.exp(clamp(dy, -120, 120) * 0.0085);
          this.zoomToCursor(x, y, factor);
          return;
        }

        // Trackpad two-finger swipe (has deltaX or Shift held) -> smooth pixel pan with 150ms latch
        const now = performance.now();
        if (e.deltaMode === 0 && Math.abs(dx) >= 0.8) {
          this.trackpadPanUntil = now + 150;
        }
        if (e.shiftKey || now < this.trackpadPanUntil || Math.abs(dx) > 0.5) {
          this.panByPixels(-dx, -dy);
          return;
        }

        // Default SolidWorks mouse wheel -> zoom toward cursor
        const factor = Math.exp(clamp(dy, -180, 180) * 0.0014);
        this.zoomToCursor(x, y, factor);
      },
      { passive: false },
    );
  }

  private applyNavDrag(dx: number, dy: number, x: number, y: number) {
    if (this.navMode === "orbit") {
      const s = 0.0065;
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
      this.invalidate();
    }
  }

  panByPixels(dx: number, dy: number) {
    const h = this.resolution.y;
    const fovRad = THREE.MathUtils.degToRad(this.camera.fov);
    const worldPerPx = (2 * this.distance * Math.tan(fovRad / 2)) / h;
    const right = new THREE.Vector3(1, 0, 0).applyQuaternion(this.quat);
    const up = new THREE.Vector3(0, 1, 0).applyQuaternion(this.quat);
    this.target.addScaledVector(right, -dx * worldPerPx).addScaledVector(up, dy * worldPerPx);
    this.invalidate();
  }

  private zoomToCursor(x: number, y: number, factor: number) {
    const oldDist = this.distance;
    const newDist = clamp(oldDist * factor, 2, 20000);
    const actualFactor = newDist / oldDist;
    if (Math.abs(actualFactor - 1) < 1e-6) return;

    this.updateCamera();
    const w = this.resolution.x;
    const h = this.resolution.y;
    const ndc = new THREE.Vector2((x / w) * 2 - 1, -(y / h) * 2 + 1);
    this.raycaster.setFromCamera(ndc, this.camera);
    const ray = this.raycaster.ray;
    const fwd = new THREE.Vector3(0, 0, -1).applyQuaternion(this.quat);

    // Anchor depth on sketch plane if active, else body/plane hit, else focal plane at target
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
      const pick = this.raycastSolidOrPlane(x, y);
      if (pick) {
        anchorWorld = new THREE.Vector3(pick.point.x, pick.point.y, pick.point.z);
        tHit = pick.distance;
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

    this.invalidate();
  }

  zoomToArea(x0: number, y0: number, x1: number, y1: number) {
    const rw = Math.abs(x1 - x0);
    const rh = Math.abs(y1 - y0);
    if (rw < 8 || rh < 8) return;
    const w = this.resolution.x;
    const h = this.resolution.y;
    const cx = (x0 + x1) / 2;
    const cy = (y0 + y1) / 2;
    this.pushViewHistory();
    const scale = Math.max(rw / w, rh / h);
    const fovRad = THREE.MathUtils.degToRad(this.camera.fov);
    const worldPerPx = (2 * this.distance * Math.tan(fovRad / 2)) / h;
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
    const allow = (k: SelectionKind) =>
      this.selectionFilter === "all" ||
      (this.selectionFilter === "edge" && k === "edge") ||
      (this.selectionFilter === "face" && k === "face") ||
      (this.selectionFilter === "vertex" && k === "vertex") ||
      (this.selectionFilter === "body" && k === "body") ||
      (this.selectionFilter === "plane" && k === "plane") ||
      (this.selectionFilter === "sketch" && (k === "sketchEntity" || k === "sketchPoint"));

    // Sketch mode box select
    if (this.snap?.sketch && allow("sketchEntity")) {
      const sk = this.snap.sketch;
      for (const e of entitiesOf(sk)) {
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

    // Part mode box select (edges or faces or vertices based on filter; default = edges in box)
    const opaque = this.isOpaqueStyle();
    for (const b of this.bodyCache) {
      if (b.hidden || this.visibility.hiddenIds.has(b.id) || !b.mesh.visible) continue;
      if (allow("edge") && (this.selectionFilter === "edge" || this.selectionFilter === "all")) {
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
      if (this.selectionFilter === "face") {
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
      if (this.selectionFilter === "vertex") {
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
      for (const item of items) {
        if (!merged.some((m) => m.id === item.id && m.kind === item.kind)) merged.push(item);
      }
      this.setSelection(merged);
    } else {
      this.setSelection(items);
    }
    this.host.onSelectionChange?.(this.selectedItems);
  }

  // ---- Coordinate & Picking Helpers ----

  private toNDC(x: number, y: number): THREE.Vector2 {
    this.updateCamera();
    const w = this.resolution.x;
    const h = this.resolution.y;
    return new THREE.Vector2((x / w) * 2 - 1, -(y / h) * 2 + 1);
  }

  private canvasEvent(e: PointerEvent, x: number, y: number): CanvasEvent {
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

  private computeCursorWorld(x: number, y: number, p: Vec2 | null, surface?: PickResult | null): Vec3 | null {
    if (this.sketchBasis && p) {
      const w = this.sketchBasis.origin.clone().addScaledVector(this.sketchBasis.x, p.x).addScaledVector(this.sketchBasis.y, p.y);
      return { x: w.x, y: w.y, z: w.z };
    }
    if (surface) return surface.point;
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

  // W2-C: Project screen coordinates onto an arbitrary 3D working plane (for 3D Sketch Tab-plane cycling)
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
    const camDist = this.camera.position.distanceTo(worldPos);
    const ndc = this.toNDC(sx, sy);
    this.raycaster.setFromCamera(ndc, this.camera);
    const hits = this.raycaster.intersectObjects(this.bodies.children, false);
    if (hits.length === 0) return true;
    const first = hits[0]!;
    const tol = Math.max(0.6, this.distance * 0.004);
    return camDist <= first.distance + tol;
  }

  pickEdge(x: number, y: number, tol = 9): EdgeRef | null {
    const hit = this.pickEdgeDetailed(x, y, tol);
    return hit ? hit.edgeRef : null;
  }

  private pickEdgeDetailed(x: number, y: number, tol = 9): { edgeRef: EdgeRef; bodyId: string; id: string; topoId?: string; point: Vec3; distance: number } | null {
    if (this.bodyCache.length === 0) return null;
    const opaque = this.isOpaqueStyle();
    let best: { edgeRef: EdgeRef; bodyId: string; id: string; topoId?: string; point: Vec3; distance: number; d: number } | null = null;
    for (const b of this.bodyCache) {
      if (b.hidden || this.visibility.hiddenIds.has(b.id) || !b.mesh.visible && this.style !== "wire") continue;
      for (let i = 0; i < b.edgeSegments.length; i++) {
        const seg = b.edgeSegments[i]!;
        const va = new THREE.Vector3(seg.a.x, seg.a.y, seg.a.z);
        const vb = new THREE.Vector3(seg.b.x, seg.b.y, seg.b.z);
        const pa = this.project(va);
        const pb = this.project(vb);
        if (pa.behind && pb.behind) continue;
        const res = segClosest2D({ x, y }, pa, pb);
        if (res.d >= tol || (best && res.d >= best.d)) continue;
        const pt3 = va.clone().lerp(vb, res.t);
        if (opaque && !this.isPointVisible(res.cx, res.cy, pt3)) continue;
        if (!best || res.d < best.d) {
          best = {
            edgeRef: seg.topoId ? { a: seg.a, b: seg.b, topoId: seg.topoId } : { a: seg.a, b: seg.b },
            bodyId: b.id,
            id: seg.topoId || `${b.id}:e${i}`,
            topoId: seg.topoId,
            point: { x: pt3.x, y: pt3.y, z: pt3.z },
            distance: this.camera.position.distanceTo(pt3),
            d: res.d,
          };
        }
      }
    }
    return best;
  }

  private pickVertexDetailed(x: number, y: number, tol = 9): { bodyId: string; id: string; point: Vec3; distance: number } | null {
    const opaque = this.isOpaqueStyle();
    let best: { bodyId: string; id: string; point: Vec3; distance: number; d: number } | null = null;
    for (const b of this.bodyCache) {
      if (b.hidden || this.visibility.hiddenIds.has(b.id)) continue;
      const w = new THREE.Vector3();
      for (let i = 0; i < b.vertices.length; i++) {
        const v = b.vertices[i]!;
        w.copy(v);
        const p = this.project(w);
        if (p.behind) continue;
        const d = Math.hypot(p.x - x, p.y - y);
        if (d >= tol || (best && d >= best.d)) continue;
        if (opaque && !this.isPointVisible(p.x, p.y, w)) continue;
        best = { bodyId: b.id, id: `${b.id}:v${i}`, point: v, distance: this.camera.position.distanceTo(w), d };
      }
    }
    return best;
  }

  pick(x: number, y: number): PickResult | null {
    if (this.isAssemblyMode()) {
      const hit = this.assemblyLayer.pickComponent(
        x, y, "face", this.camera, this.distance,
        (px, py) => this.toNDC(px, py),
        (p) => this.project(p),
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
    const ndc = this.toNDC(x, y);
    this.raycaster.setFromCamera(ndc, this.camera);
    const meshes = this.bodyCache.filter((b) => !b.hidden && !this.visibility.hiddenIds.has(b.id) && b.mesh.visible).map((b) => b.mesh);
    if (meshes.length === 0) return null;
    const hits = this.raycaster.intersectObjects(meshes, false);
    const h = hits[0];
    if (!h || !h.face) return null;
    const body = this.bodyCache.find((b) => b.mesh === h.object);
    const triIdx = h.faceIndex ?? -1;
    const faceId = body && triIdx >= 0 ? body.triToFace[triIdx] : undefined;
    const fg = body && faceId !== undefined ? body.faceGroups[faceId] : undefined;
    const n = fg ? fg.normal.clone() : h.face.normal.clone().transformDirection(h.object.matrixWorld);
    return {
      point: { x: h.point.x, y: h.point.y, z: h.point.z },
      normal: { x: n.x, y: n.y, z: n.z },
      bodyId: body?.id ?? (h.object.userData.bodyId ?? ""),
      distance: h.distance,
      faceId,
      topoId: fg?.topoId,
    };
  }

  pickAt(x: number, y: number, filter: SelectionFilter = this.selectionFilter): ViewportPick | null {
    return this.resolvePick(x, y, filter);
  }

  private resolvePick(x: number, y: number, filter: SelectionFilter, surface?: PickResult | null): ViewportPick | null {
    const makeNone = (): ViewportPick | null => null;
    const allow = (k: SelectionKind) =>
      filter === "all" ||
      (filter === "face" && k === "face") ||
      (filter === "edge" && k === "edge") ||
      (filter === "vertex" && k === "vertex") ||
      (filter === "body" && k === "body") ||
      (filter === "plane" && k === "plane");

    if (this.isAssemblyMode()) {
      this.lastAsmPick = null;
      // 1) Assembly Origin pick when visible
      if (this.visibility.origin && (filter === "all" || filter === "vertex")) {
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
          x, y, filter, this.camera, this.distance,
          (px, py) => this.toNDC(px, py),
          (p) => this.project(p),
          this.raycaster,
        );
        if (asmHit) {
          this.lastAsmPick = asmHit;
          return {
            kind: asmHit.kind,
            id: asmHit.id,
            componentId: asmHit.componentId,
            componentName: asmHit.componentName,
            bodyId: asmHit.bodyId,
            faceId: asmHit.faceId,
            topoId: asmHit.topoId,
            refKind: asmHit.refKind,
            point: asmHit.point,
            normal: asmHit.normal,
            localPoint: asmHit.localPoint,
            localNormal: asmHit.localNormal,
            localAxis: asmHit.localAxis,
            radius: asmHit.radius,
            edgeRef: asmHit.edgeRef,
            faceRef: asmHit.faceRef,
            vertex: asmHit.vertex,
            distance: asmHit.distance,
            screenX: x,
            screenY: y,
          };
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

    if (filter === "all" || filter === "vertex") {
      // Check Reference Points first so users can reliably pick them over faces/edges.
      for (const pt of this.pointEntries) {
        if (!pt.group.visible) continue;
        const pr = this.project(pt.pos);
        if (!pr.behind && Math.hypot(pr.x - x, pr.y - y) <= 11) {
          return {
            kind: "refPoint",
            id: pt.id,
            point: { x: pt.pos.x, y: pt.pos.y, z: pt.pos.z },
            normal: { x: 0, y: 1, z: 0 },
            bodyId: "",
            vertex: { x: pt.pos.x, y: pt.pos.y, z: pt.pos.z },
            distance: this.camera.position.distanceTo(pt.pos),
            screenX: x,
            screenY: y,
          };
        }
      }
      // Check Reference Coordinate Systems (origin hit).
      for (const cs of this.csysEntries) {
        if (!cs.group.visible) continue;
        const pr = this.project(cs.origin);
        if (!pr.behind && Math.hypot(pr.x - x, pr.y - y) <= 11) {
          return {
            kind: "refCsys",
            id: cs.id,
            point: { x: cs.origin.x, y: cs.origin.y, z: cs.origin.z },
            normal: { x: cs.zAxis.x, y: cs.zAxis.y, z: cs.zAxis.z },
            bodyId: "",
            distance: this.camera.position.distanceTo(cs.origin),
            screenX: x,
            screenY: y,
          };
        }
      }
    }
    if (allow("vertex")) {
      const v = this.pickVertexDetailed(x, y, filter === "vertex" ? 11 : 7);
      if (v) {
        return {
          kind: "vertex", id: v.id, point: v.point, normal: { x: 0, y: 1, z: 0 },
          bodyId: v.bodyId, vertex: v.point, distance: v.distance, screenX: x, screenY: y,
        };
      }
    }
    if (allow("edge")) {
      const e = this.pickEdgeDetailed(x, y, filter === "edge" ? 11 : 8);
      if (e) {
        return {
          kind: "edge", id: e.id, point: e.point, normal: { x: 0, y: 1, z: 0 },
          bodyId: e.bodyId, topoId: e.topoId, edgeRef: e.edgeRef, distance: e.distance, screenX: x, screenY: y,
        };
      }
    }
    if (allow("plane")) {
      const borderHit = this.pickPlaneBorder(x, y, 8);
      if (borderHit) return borderHit;
    }
    if (allow("face") || allow("body")) {
      const f = surface === undefined ? this.pick(x, y) : surface;
      if (f) {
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

  private setHandleHovered(hovered: boolean) {
    if (this.handleHovered === hovered) return;
    this.handleHovered = hovered;
    this.handleShaft.material.color.set(hovered ? "#ff9f2e" : "#1f74d1");
    if (!this.zoomToAreaMode) this.canvas.style.cursor = hovered ? "ns-resize" : "";
    this.invalidate();
  }

  private clearHover() {
    this.setHandleHovered(false);
    this.lastHoverPick = null;
    this.hoverFaceMesh.visible = false;
    this.hoverEdge.visible = false;
    this.hoverVertex.visible = false;
    this.hoverPlaneKey = null;
    if (this.hoverSketchId !== null) {
      this.setHighlightSketchEntities(this.selectedSketchIds, null);
    }
    this.syncPlaneAndAxisVisibility();
    this.invalidate();
  }

  private updateHover(x: number, y: number, surface?: PickResult | null) {
    if (this.snap?.sketch) {
      if (this.hoverFaceMesh.visible || this.hoverEdge.visible || this.hoverVertex.visible || this.hoverPlaneKey !== null) {
        this.hoverFaceMesh.visible = false;
        this.hoverEdge.visible = false;
        this.hoverVertex.visible = false;
        this.hoverPlaneKey = null;
        this.syncPlaneAndAxisVisibility();
        this.invalidate();
      }
      return;
    }

    // Handle hover cursor
    if (this.activeHandle && this.hitTestFeatureHandle(x, y)) {
      this.setHandleHovered(true);
      return;
    }
    if (this.isAssemblyMode() && this.assemblyLayer.hasExplodeTriad()) {
      this.raycaster.setFromCamera(this.toNDC(x, y), this.camera);
      const triadHit = this.assemblyLayer.hitTestTriad(this.raycaster);
      if (triadHit) {
        this.assemblyLayer.setTriadHover(triadHit.axis);
        this.canvas.style.cursor = "grab";
        this.invalidate();
        return;
      }
      if (this.assemblyLayer.setTriadHover(null)) {
        this.invalidate();
      }
    }
    if (!this.zoomToAreaMode && this.canvas.style.cursor !== "") {
      this.canvas.style.cursor = "";
    }
    this.setHandleHovered(false);

    const previous = this.lastHoverPick;
    const hit = this.resolvePick(x, y, this.selectionFilter, surface);
    this.lastHoverPick = hit;
    this.host.onHoverChange?.(hit);
    if (!hit && !this.hoverFaceMesh.visible && !this.hoverEdge.visible && !this.hoverVertex.visible && !this.hoverPlaneKey) return;
    // Assembly poses can move under a stable ID. Only reuse part highlights.
    if (!this.isAssemblyMode() && hit && previous?.kind === hit.kind &&
        previous.bodyId === hit.bodyId && previous.id === hit.id && previous.faceId === hit.faceId &&
        previous.vertex === hit.vertex && previous.edgeRef?.a === hit.edgeRef?.a) return;

    this.hoverFaceMesh.visible = false;
    this.hoverEdge.visible = false;
    this.hoverVertex.visible = false;
    let nextHoverPlane: string | null = null;

    if (hit) {
      if ((hit.kind === "vertex" || hit.kind === "origin") && hit.vertex) {
        this.hoverVertex.geometry.setAttribute("position", new THREE.Float32BufferAttribute([hit.vertex.x, hit.vertex.y, hit.vertex.z], 3));
        this.hoverVertex.visible = true;
      } else if (hit.kind === "edge" && hit.edgeRef) {
        if (this.isAssemblyMode() && this.lastAsmPick?.worldEdgeSegments && this.lastAsmPick.worldEdgeSegments.length >= 6) {
          this.hoverEdge.geometry.dispose();
          const g = new LineSegmentsGeometry();
          g.setPositions(this.lastAsmPick.worldEdgeSegments);
          this.hoverEdge.geometry = g;
          this.hoverEdge.visible = true;
        } else {
          this.setLineOverlay(this.hoverEdge, [{ edgeRef: hit.edgeRef, bodyId: hit.bodyId, topoId: hit.topoId }]);
        }
      } else if (hit.kind === "face") {
        if (this.isAssemblyMode() && this.lastAsmPick?.worldFacePositions && this.lastAsmPick.worldFacePositions.length >= 9) {
          this.setFaceHighlight(this.hoverFaceMesh, this.lastAsmPick.worldFacePositions);
        } else if (hit.faceId !== undefined) {
          const body = this.bodyCache.find((b) => b.id === hit.bodyId);
          const fg = body?.faceGroups[hit.faceId];
          if (fg) this.setFaceHighlight(this.hoverFaceMesh, fg.positions);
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
      this.setFaceHighlight(this.hoverFaceMesh, fg.positions);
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

  setSelection(items: SelectionItem[]) {
    this.selectedItems = [...items];
    const edges: { edgeRef: EdgeRef; bodyId?: string; topoId?: string }[] = [];
    const asmEdgeSegs: number[] = [];
    const facePositions: number[] = [];
    const verts: number[] = [];
    const planeKeys = new Set<string>();
    const refPointIds = new Set<string>();
    const refCsysIds = new Set<string>();
    const sketchIds: string[] = [];
    const compIds: string[] = [];

    for (const item of items) {
      if (item.kind === "component" && (item.componentId || item.id)) {
        compIds.push(item.componentId ?? item.id);
      } else if (item.kind === "edge" && item.edgeRef) {
        if (this.isAssemblyMode() && item.componentId) {
          const segs = this.assemblyLayer.getEdgeWorldSegments(item.componentId, item.topoId ?? item.edgeRef.topoId);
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
            for (let i = 0; i < fg.positions.length; i++) facePositions.push(fg.positions[i]!);
          }
        }
      } else if (item.kind === "plane" && item.planeKey) {
        planeKeys.add(item.planeKey);
      } else if (item.kind === "refPoint") {
        refPointIds.add(item.id);
      } else if (item.kind === "refCsys") {
        refCsysIds.add(item.id);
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
    if (verts.length >= 3) {
      this.selectedVertices.geometry.setAttribute("position", new THREE.Float32BufferAttribute(verts, 3));
      this.selectedVertices.visible = true;
    } else {
      this.selectedVertices.visible = false;
    }
    this.selectedPlaneKeys = planeKeys;
    this.selectedRefPointIds = refPointIds;
    this.selectedRefCsysIds = refCsysIds;
    this.syncPlaneAndAxisVisibility();
    this.setHighlightSketchEntities(sketchIds, this.hoverSketchId);
    this.invalidate();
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

  setHighlightSketchEntities(selectedIds: string[], hoverId: string | null) {
    this.selectedSketchIds = selectedIds;
    this.hoverSketchId = hoverId;
    const sk = this.snap?.sketch;
    if (!sk) {
      this.sketchSelectedLines.visible = false;
      this.sketchHoverLines.visible = false;
      this.sketchSelectPts.visible = false;
      this.sketchHoverPts.visible = false;
      this.invalidate();
      return;
    }
    const buildFor = (ids: string[], lineObj: LineSegments2, ptsObj: THREE.Points) => {
      const segs: number[] = [];
      const ptArr: number[] = [];
      for (const id of ids) {
        const e = entitiesOf(sk).find((x) => x.id === id);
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

    buildFor(selectedIds, this.sketchSelectedLines, this.sketchSelectPts);
    buildFor(hoverId ? [hoverId] : [], this.sketchHoverLines, this.sketchHoverPts);
    this.invalidate();
  }

  // ---- Snapshot & Scene Rebuilding ----

  onSnapshot(cb: (snap: SnapshotEx) => void) {
    this.snapshotHooks.push(cb);
  }

  setDimXpertCallbacks(cb: DimXpertViewportCallbacks) {
    this.dimXpertLayer.setCallbacks(cb);
  }

  setDimXpertSelectedId(id: string | null) {
    this.dimXpertLayer.setSelectedId(id, this.bodyCache.map((b) => ({ visible: b.mesh.visible, faceGroups: b.faceGroups })));
    this.invalidate();
  }

  setSnapshot(snap: SnapshotEx) {
    if (snap === this.snap) {
      this.invalidate();
      return;
    }
    const sameDocument = this.snap?.docId === snap.docId;
    const prevBodies = this.snap?.bodies;
    const prevSurfaces = this.snap?.surfaceBodies;
    const prevDocType = this.lastDocType;
    const nextDocType = snap.docType || "part";
    this.lastHoverPick = null;
    this.snap = snap;
    this.lastDocType = nextDocType;

    if (snap.hiddenIds) {
      this.visibility.hiddenIds = new Set(snap.hiddenIds);
    }

    if (nextDocType === "assembly") {
      this.bodies.visible = false;
      this.edges.visible = false;
      this.sectionStencilGroup.visible = false;
      this.sketchGroup.visible = false;
      this.grid.visible = false;
      this.dimXpertLayer.setVisible(false);
      this.assemblyLayer.setVisible(true);

      const theme = SCENE_THEMES[resolveSceneThemeKey(this.scenePreset)];
      const clipPlanes = this.sectionCfg?.enabled ? [this.sectionClipPlane] : null;
      const asm = snap.assembly;
      if (asm) {
        this.assemblyLayer.update(asm, !!snap.bodiesOmitted, this.style, theme.hlvFill, clipPlanes);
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
      for (const cb of this.snapshotHooks) cb(snap);
      this.invalidate();
      return;
    }

    // Part / Sketch mode (100% backward-compatible)
    this.assemblyLayer.setVisible(false);
    this.bodies.visible = true;
    this.edges.visible = true;
    this.sectionStencilGroup.visible = true;
    this.sketchGroup.visible = true;

    const switchedBackToPart = prevDocType !== "part";
    const skipBodies =
      sameDocument && !switchedBackToPart &&
      (((snap.bodiesOmitted || snap.bodiesUnchanged) && prevBodies !== undefined) ||
        (snap.bodyRev !== undefined && snap.bodyRev === this.lastBodyRev && prevBodies !== undefined));

    if (!skipBodies) {
      this.rebuildBodies(snap);
      this.lastBodyRev = snap.bodyRev ?? null;
      if (this.sectionCfg) this.updateSectionGeometry();
    } else {
      this.applyStyle();
    }
    this.rebuildRefGeometry(snap);
    this.rebuildSketch(snap);
    this.dimXpertLayer.setVisible(!snap.sketch);
    this.dimXpertLayer.update(
      snap.dimXpert,
      this.bodyCache.map((b) => ({ visible: b.mesh.visible, faceGroups: b.faceGroups })),
    );
    const hadAnyBodies = (prevBodies?.length ?? 0) + (prevSurfaces?.length ?? 0) > 0;
    const hasAnyBodies = (snap.bodies?.length ?? 0) + (snap.surfaceBodies?.length ?? 0) > 0;
    if (!skipBodies && (!sameDocument || !hadAnyBodies) && hasAnyBodies && !snap.sketch) {
      this.fit("all", false);
    }
    this.resizePlanesToScene();
    this.syncPlaneAndAxisVisibility();
    for (const cb of this.snapshotHooks) cb(snap);
    this.invalidate();
  }

  private rebuildRefGeometry(snap: SnapshotEx) {
    // Sync dynamic user Reference Planes
    const custom = snap.refPlanes ?? [];
    for (let i = this.planeEntries.length - 1; i >= 0; i--) {
      const p = this.planeEntries[i]!;
      if (p.isStandard) continue;
      this.helpers.remove(p.mesh, p.outline);
      p.mesh.geometry.dispose();
      (p.mesh.material as THREE.Material).dispose();
      p.outline.geometry.dispose();
      (p.outline.material as THREE.Material).dispose();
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

    // Sync Reference Points
    for (const pt of this.pointEntries) {
      this.helpers.remove(pt.group);
      this.disposeGroupChildren(pt.group);
    }
    this.pointEntries = [];
    for (const rp of snap.refPoints ?? []) {
      const pos = new THREE.Vector3(rp.pos.x, rp.pos.y, rp.pos.z);
      const { group, dot, cross } = this.buildCrosshairMesh(pos, "#2ebd6b", "#1c7a45", 4.2, 1.25);
      this.helpers.add(group);
      this.pointEntries.push({
        id: rp.id,
        name: rp.name,
        pos,
        hidden: !!rp.hidden,
        suppressed: !!rp.suppressed,
        rolledBack: !!rp.rolledBack,
        group,
        dot,
        cross,
      });
    }

    // Sync Reference Coordinate Systems
    for (const cs of this.csysEntries) {
      this.helpers.remove(cs.group);
      this.disposeGroupChildren(cs.group);
    }
    this.csysEntries = [];
    for (const cs of snap.refCsys ?? []) {
      const origin = new THREE.Vector3(cs.origin.x, cs.origin.y, cs.origin.z);
      const xAxis = new THREE.Vector3(cs.xAxis.x, cs.xAxis.y, cs.xAxis.z);
      const yAxis = new THREE.Vector3(cs.yAxis.x, cs.yAxis.y, cs.yAxis.z);
      const zAxis = new THREE.Vector3(cs.zAxis.x, cs.zAxis.y, cs.zAxis.z);
      const { group, originDot } = this.buildCSYSTriadGroup(origin, xAxis, yAxis, zAxis, 22, 0.94);
      this.helpers.add(group);
      this.csysEntries.push({
        id: cs.id,
        name: cs.name,
        origin,
        xAxis,
        yAxis,
        zAxis,
        hidden: !!cs.hidden,
        suppressed: !!cs.suppressed,
        rolledBack: !!cs.rolledBack,
        group,
        originDot,
      });
    }

    // W2-B: Sync 3D Curves (Helix/Spiral, Projected, Composite) in distinct SolidWorks royal blue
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

  // W2-B: Draft Analysis green/yellow/red face overlay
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

  // W2-B: Zebra Stripes & Curvature Shading evaluation modes
  setEvalShadingMode(mode: EvalShadingMode) {
    if (this.evalShadingMode === mode) return;
    this.evalShadingMode = mode;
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
      if (this.evalShadingMode === "zebra") {
        b.mesh.material = this.ensureZebraMaterial();
      } else if (this.evalShadingMode === "curvature") {
        if (!b.mesh.geometry.getAttribute("color")) {
          b.mesh.geometry.setAttribute("color", this.buildCurvatureColors(b.mesh.geometry));
        }
        b.mesh.material = new THREE.MeshStandardMaterial({
          vertexColors: true,
          roughness: 0.4,
          metalness: 0.1,
          side: THREE.DoubleSide,
        });
      } else {
        b.mesh.material = base;
      }
    }
  }

  private resizePlanesToScene() {
    const box = new THREE.Box3();
    let any = false;
    if (this.isAssemblyMode()) {
      any = this.assemblyLayer.computeWorldBounds(box);
    } else {
      for (const b of this.bodyCache) {
        if (!b.mesh.geometry.boundingBox) b.mesh.geometry.computeBoundingBox();
        if (b.mesh.geometry.boundingBox && !b.mesh.geometry.boundingBox.isEmpty()) {
          box.union(b.mesh.geometry.boundingBox);
          any = true;
        }
      }
    }
    let size = 140;
    if (any) {
      const sz = box.getSize(new THREE.Vector3());
      size = clamp(Math.max(sz.x, sz.y, sz.z) * 1.45, 100, 1200);
    }
    for (const p of this.planeEntries) {
      if (p.isStandard) this.positionPlaneEntry(p, size);
    }
  }

  private rebuildBodies(snap: SnapshotEx) {
    for (const b of this.bodyCache) {
      b.mesh.geometry.dispose();
      (b.mesh.material as THREE.Material).dispose();
      if (b.stencilBack) { b.stencilBack.geometry.dispose(); (b.stencilBack.material as THREE.Material).dispose(); }
      if (b.stencilFront) { b.stencilFront.geometry.dispose(); (b.stencilFront.material as THREE.Material).dispose(); }
      if (b.sharpEdges) { b.sharpEdges.geometry.dispose(); b.sharpEdges.material.dispose(); }
      if (b.openBoundaryEdges) { b.openBoundaryEdges.geometry.dispose(); b.openBoundaryEdges.material.dispose(); }
      if (b.hiddenEdges) { b.hiddenEdges.geometry.dispose(); (b.hiddenEdges.material as THREE.Material).dispose(); }
      if (b.silhouetteLines) { b.silhouetteLines.geometry.dispose(); (b.silhouetteLines.material as THREE.Material).dispose(); }
    }
    this.bodyCache = [];
    this.bodies.clear();
    this.edges.clear();
    this.sectionStencilGroup.clear();

    const allBodies: BodyViewEx[] = [
      ...(snap.bodies ?? []),
      ...((snap.surfaceBodies ?? []).map((sb) => ({ ...sb, isSurface: true }))),
    ];
    for (const b of allBodies) {
      const built = this.buildBodyObject(b);
      this.bodyCache.push(built);
      this.bodies.add(built.mesh);
      if (built.stencilBack) this.sectionStencilGroup.add(built.stencilBack);
      if (built.stencilFront) this.sectionStencilGroup.add(built.stencilFront);
      if (built.sharpEdges) this.edges.add(built.sharpEdges);
      if (built.openBoundaryEdges) this.edges.add(built.openBoundaryEdges);
      if (built.hiddenEdges) this.edges.add(built.hiddenEdges);
      if (built.silhouetteLines) this.edges.add(built.silhouetteLines);
    }
    this.silhouetteDirty = true;
    this.applyStyle();
    this.applyEvalShading(); // W2-B
    this.rebuildDraftOverlay(); // W2-B
  }

  private buildBodyObject(b: BodyViewEx): BuiltBody {
    const topo = buildBodyTopology(b);
    const geo = new THREE.BufferGeometry();
    geo.setAttribute("position", new THREE.Float32BufferAttribute(b.positions, 3));
    geo.setAttribute("normal", new THREE.Float32BufferAttribute(topo.smoothNormals, 3));
    geo.computeBoundingSphere();
    geo.computeBoundingBox();

    const isSurface = !!b.isSurface;
    const mat = new THREE.MeshStandardMaterial({
      color: b.appearance?.color ?? (isSurface ? "#72b4d8" : (b.color ?? SCENE_THEMES[resolveSceneThemeKey(this.scenePreset)].bodyColor)),
      metalness: b.appearance?.metalness ?? (isSurface ? 0.12 : 0.22),
      roughness: b.appearance?.roughness ?? (isSurface ? 0.36 : 0.42),
      transparent: isSurface || (b.appearance?.opacity ?? 1) < 0.99,
      opacity: b.appearance?.opacity ?? (isSurface ? 0.72 : 1),
      depthWrite: !isSurface,
      flatShading: false,
      side: THREE.DoubleSide,
      polygonOffset: true,
      polygonOffsetFactor: 1,
      polygonOffsetUnits: 1,
    });
    const mesh = new THREE.Mesh(geo, mat);
    this.baseBodyMats.set(mesh, mat); // W2-B
    mesh.userData.bodyId = b.id;
    mesh.userData.isSurface = isSurface;
    if (isSurface) mesh.renderOrder = 4;

    // Stencil meshes for real-time Section View solid caps (solids only; skip open surfaces)
    let stencilBack: THREE.Mesh | undefined;
    let stencilFront: THREE.Mesh | undefined;
    if (!isSurface) {
      stencilBack = new THREE.Mesh(
        geo,
        new THREE.MeshBasicMaterial({
          side: THREE.BackSide, colorWrite: false, depthWrite: false, depthTest: false,
          stencilWrite: true, stencilRef: 0,
          stencilFunc: THREE.AlwaysStencilFunc,
          stencilZPass: THREE.IncrementWrapStencilOp,
        }),
      );
      stencilBack.renderOrder = 1;
      stencilBack.visible = false;

      stencilFront = new THREE.Mesh(
        geo,
        new THREE.MeshBasicMaterial({
          side: THREE.FrontSide, colorWrite: false, depthWrite: false, depthTest: false,
          stencilWrite: true, stencilRef: 0,
          stencilFunc: THREE.AlwaysStencilFunc,
          stencilZPass: THREE.DecrementWrapStencilOp,
        }),
      );
      stencilFront.renderOrder = 1;
      stencilFront.visible = false;
    }

    let sharpEdges: LineSegments2 | null = null;
    let openBoundaryEdges: LineSegments2 | null = null;
    let hiddenEdges: THREE.LineSegments | null = null;
    if (topo.sharpPositions.length >= 6) {
      const segGeo = new LineSegmentsGeometry();
      segGeo.setPositions(topo.sharpPositions);
      const segMat = new LineMaterial({
        color: isSurface ? "#3a6380" : "#2c343d", linewidth: isSurface ? 1.3 : 1.5, transparent: true, opacity: 0.92, resolution: this.resolution,
      });
      sharpEdges = new LineSegments2(segGeo, segMat);
      sharpEdges.renderOrder = 3;
      sharpEdges.frustumCulled = false;

      const hGeo = new THREE.BufferGeometry();
      hGeo.setAttribute("position", new THREE.Float32BufferAttribute(topo.sharpPositions, 3));
      const hMat = new THREE.LineDashedMaterial({
        color: isSurface ? "#5f8eb0" : "#74808c", dashSize: 3.5, gapSize: 2.5, transparent: true, opacity: 0.65,
        depthFunc: THREE.GreaterDepth, depthWrite: false,
      });
      hiddenEdges = new THREE.LineSegments(hGeo, hMat);
      hiddenEdges.computeLineDistances();
      hiddenEdges.renderOrder = 3;
      hiddenEdges.visible = false;
    }
    // Highlight open sheet boundary edges in SolidWorks bright blue!
    if (isSurface && b.openEdges && b.openEdges.length >= 6) {
      const obGeo = new LineSegmentsGeometry();
      obGeo.setPositions(b.openEdges);
      const obMat = new LineMaterial({
        color: "#0068e0", linewidth: 2.2, transparent: true, opacity: 0.98, resolution: this.resolution,
      });
      openBoundaryEdges = new LineSegments2(obGeo, obMat);
      openBoundaryEdges.renderOrder = 5;
      openBoundaryEdges.frustumCulled = false;
    }

    let silhouetteLines: THREE.LineSegments | null = null;
    if (topo.smoothEdges.length > 0) {
      const sGeo = new THREE.BufferGeometry();
      const positions = new THREE.BufferAttribute(new Float32Array(topo.smoothEdges.length * 6), 3);
      sGeo.setAttribute("position", positions.setUsage(THREE.DynamicDrawUsage));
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
      isSurface,
      mesh,
      stencilBack,
      stencilFront,
      sharpEdges,
      openBoundaryEdges,
      hiddenEdges,
      silhouetteLines,
      faceGroups: topo.faceGroups,
      triToFace: topo.triToFace,
      edgeSegments: topo.edgeSegments,
      vertices: topo.vertices,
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

  private applyStyle() {
    const theme = SCENE_THEMES[resolveSceneThemeKey(this.scenePreset)];
    const clipPlanes = this.sectionCfg?.enabled ? [this.sectionClipPlane] : null;
    this.renderer.localClippingEnabled = !!clipPlanes;

    for (const b of this.bodyCache) {
      const app = this.bodyAppearances.get(b.id) ?? b.appearance;
      const isHidden = b.hidden || app?.visible === false || this.visibility.hiddenIds.has(b.id);
      const mat = (this.baseBodyMats.get(b.mesh) ?? b.mesh.material) as THREE.MeshStandardMaterial; // W2-B: safe when zebra/curvature active
      if (!(mat instanceof THREE.MeshStandardMaterial)) continue;
      const wasTransparent = mat.transparent;
      const wasClipped = !!mat.clippingPlanes;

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

      if (this.style === "hlv" || this.style === "hidden") {
        // Pure paper-white fill (no light shading) so HLV/Hidden look like crisp CAD drawings
        mat.color.set(b.isSurface ? "#d4ebf7" : theme.hlvFill);
        mat.emissive.set(b.isSurface ? "#d4ebf7" : theme.hlvFill);
        mat.emissiveIntensity = b.isSurface ? 0.45 : 0.72;
        mat.metalness = 0;
        mat.roughness = 1;
        mat.transparent = !!b.isSurface;
        mat.opacity = b.isSurface ? 0.55 : 1;
        mat.depthWrite = !b.isSurface;
      } else {
        mat.color.set(app?.color ?? (b.isSurface ? "#72b4d8" : theme.bodyColor));
        mat.emissive.set("#000000");
        mat.emissiveIntensity = 0;
        mat.metalness = b.appearance?.metalness ?? (b.isSurface ? 0.12 : 0.22);
        mat.roughness = b.appearance?.roughness ?? (b.isSurface ? 0.36 : 0.42);
        const opacity = app?.opacity ?? (b.isSurface ? 0.72 : 1);
        mat.transparent = opacity < 0.99;
        mat.opacity = opacity;
        mat.depthWrite = !b.isSurface && opacity >= 0.99;
      }
      mat.clippingPlanes = clipPlanes;
      if (wasClipped !== !!clipPlanes || wasTransparent !== mat.transparent) mat.needsUpdate = true;

      if (b.sharpEdges) {
        const wasClipped = !!b.sharpEdges.material.clippingPlanes;
        b.sharpEdges.visible = !isHidden && this.style !== "shaded";
        b.sharpEdges.material.color.set(
          b.isSurface ? "#3a6380" : (this.style === "wire" || this.style === "hlv" || this.style === "hidden" ? "#1e252c" : "#2f3842"),
        );
        b.sharpEdges.material.linewidth = b.isSurface ? 1.3 : (this.style === "wire" ? 1.35 : 1.55);
        b.sharpEdges.material.clippingPlanes = clipPlanes;
        if (wasClipped !== !!clipPlanes) b.sharpEdges.material.needsUpdate = true;
      }
      if (b.openBoundaryEdges) {
        const wasClipped = !!b.openBoundaryEdges.material.clippingPlanes;
        b.openBoundaryEdges.visible = !isHidden && this.style !== "shaded";
        b.openBoundaryEdges.material.clippingPlanes = clipPlanes;
        if (wasClipped !== !!clipPlanes) b.openBoundaryEdges.material.needsUpdate = true;
      }
      if (b.hiddenEdges) {
        const hmat = b.hiddenEdges.material as THREE.LineDashedMaterial;
        const wasClipped = !!hmat.clippingPlanes;
        b.hiddenEdges.visible = !isHidden && this.style === "hidden";
        hmat.clippingPlanes = clipPlanes;
        if (wasClipped !== !!clipPlanes) hmat.needsUpdate = true;
      }
      if (b.silhouetteLines) {
        if (!b.silhouetteLines.visible && !isHidden) this.silhouetteDirty = true;
        b.silhouetteLines.visible = !isHidden && this.style !== "shaded";
        const smat = b.silhouetteLines.material as THREE.LineBasicMaterial;
        const wasClipped = !!smat.clippingPlanes;
        smat.color.set(this.style === "wire" || this.style === "hlv" || this.style === "hidden" ? "#1e252c" : "#2f3842");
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

    this.sectionCapMesh.visible = !!clipPlanes && this.style !== "wire" && !this.isAssemblyMode();
    this.sectionFrameLines.visible = !!clipPlanes;
    if (this.isAssemblyMode()) {
      this.assemblyLayer.setStyle(this.style, theme.hlvFill, clipPlanes);
    }
  }

  private updateSilhouettes() {
    if (!this.silhouetteDirty || this.style === "shaded" || this.isAssemblyMode()) return;
    this.silhouetteDirty = false;
    const cam = this.camera.position;
    for (const b of this.bodyCache) {
      if (!b.silhouetteLines?.visible) continue;
      const geometry = b.silhouetteLines.geometry;
      const positions = geometry.getAttribute("position") as THREE.BufferAttribute;
      let count = 0;
      for (const e of b.smoothEdges) {
        const vx = cam.x - e.ax, vy = cam.y - e.ay, vz = cam.z - e.az;
        const d1 = e.n1x * vx + e.n1y * vy + e.n1z * vz;
        const d2 = e.n2x * vx + e.n2y * vy + e.n2z * vz;
        if ((d1 >= 0) !== (d2 >= 0)) {
          positions.setXYZ(count++, e.ax, e.ay, e.az);
          positions.setXYZ(count++, e.bx, e.by, e.bz);
        }
      }
      geometry.setDrawRange(0, count);
      if (count > 0) {
        positions.clearUpdateRanges();
        positions.addUpdateRange(0, count * 3);
        positions.needsUpdate = true;
      }
    }
  }

  // ---- Section View ----

  private updateSectionGeometry() {
    if (!this.sectionCfg) return;
    const n = new THREE.Vector3(this.sectionCfg.normal.x, this.sectionCfg.normal.y, this.sectionCfg.normal.z).normalize();
    if (n.lengthSq() < 0.1) n.set(0, 0, 1);
    if (this.sectionCfg.flipped) n.negate();
    // Three.js clippingPlane keeps points where normal·p + constant >= 0
    // We want to clip away the +n side beyond offset: normal = -n, constant = offset (or +offset if flipped)
    const clipN = n.clone().negate();
    const signedOff = this.sectionCfg.flipped ? -this.sectionCfg.offset : this.sectionCfg.offset;
    this.sectionClipPlane.set(clipN, signedOff);

    const box = new THREE.Box3();
    let any = false;
    if (this.isAssemblyMode()) {
      any = this.assemblyLayer.computeWorldBounds(box);
    } else {
      for (const b of this.bodyCache) {
        if (!b.mesh.geometry.boundingBox) b.mesh.geometry.computeBoundingBox();
        if (b.mesh.geometry.boundingBox && !b.mesh.geometry.boundingBox.isEmpty()) {
          box.union(b.mesh.geometry.boundingBox);
          any = true;
        }
      }
    }
    const boxCenter = any ? box.getCenter(new THREE.Vector3()) : new THREE.Vector3();
    const boxSize = any ? box.getSize(new THREE.Vector3()) : new THREE.Vector3();
    const frameSize = any ? clamp(boxSize.length() * 1.15, 40, 2000) : 120;
    const frameCenter = boxCenter.clone().addScaledVector(n, signedOff - n.dot(boxCenter));

    const capSize = Math.max(frameSize * 2.5, 200);
    const q = new THREE.Quaternion().setFromUnitVectors(new THREE.Vector3(0, 0, 1), n);
    this.sectionCapMesh.quaternion.copy(q);
    this.sectionCapMesh.position.copy(frameCenter);
    this.sectionCapMesh.scale.set(capSize, capSize, 1);
    this.sectionFrameLines.quaternion.copy(q);
    this.sectionFrameLines.position.copy(frameCenter);
    this.sectionFrameLines.scale.set(frameSize, frameSize, 1);
  }

  setSectionView(cfg: SectionViewConfig | null) {
    this.sectionCfg = cfg && cfg.enabled ? { ...cfg } : null;
    if (this.sectionCfg) {
      this.updateSectionGeometry();
    }
    this.applyStyle();
    this.invalidate();
  }

  // ---- Feature Translucent Ghost Preview & Instant3D Drag Handle ----

  setGhostPreview(preview: FeaturePreviewSpec | null) {
    this.previewGroup.matrix.identity();
    this.previewGroup.matrixWorldNeedsUpdate = true;
    this.previewDepth = preview?.handle?.value ?? 0;
    for (const c of [...this.previewGroup.children]) {
      const obj = c as THREE.Mesh | THREE.LineSegments;
      obj.geometry?.dispose();
      const m = obj.material;
      if (Array.isArray(m)) m.forEach((x) => x.dispose());
      else m?.dispose();
    }
    this.previewGroup.clear();
    if (!preview) {
      this.setFeatureHandle(null);
      this.invalidate();
      return;
    }
    this.clearHover();
    this.setCursorBadge(null);

    const isCut = preview.op === "cut";
    const isSurfPreview = preview.op === "surface";
    const fillColor = isCut ? "#e25d43" : isSurfPreview ? "#38a8e8" : "#f5bd1f";
    const edgeColor = isCut ? "#a8331e" : isSurfPreview ? "#005ec4" : "#b87f00";

    for (const b of preview.bodies) {
      const bSurf = isSurfPreview || !!b.isSurface;
      const bFill = isCut ? "#e25d43" : bSurf ? "#38a8e8" : fillColor;
      const bEdge = isCut ? "#a8331e" : bSurf ? "#005ec4" : edgeColor;
      if (b.positions.length >= 9) {
        const g = new THREE.BufferGeometry();
        g.setAttribute("position", new THREE.Float32BufferAttribute(b.positions, 3));
        if (b.normals && b.normals.length === b.positions.length) {
          g.setAttribute("normal", new THREE.Float32BufferAttribute(b.normals, 3));
        } else {
          g.computeVertexNormals();
        }
        const mat = new THREE.MeshStandardMaterial({
          color: bFill,
          transparent: true,
          opacity: bSurf ? 0.52 : 0.44,
          roughness: 0.4,
          metalness: 0.1,
          side: THREE.DoubleSide,
          depthWrite: false,
        });
        const mesh = new THREE.Mesh(g, mat);
        mesh.renderOrder = 7;
        this.previewGroup.add(mesh);
      }
      if (b.edges && b.edges.length >= 6) {
        const eg = new THREE.BufferGeometry();
        eg.setAttribute("position", new THREE.Float32BufferAttribute(b.edges, 3));
        const lines = new THREE.LineSegments(eg, new THREE.LineBasicMaterial({
          // The cutting tool is often completely inside the solid.
          color: bEdge, transparent: true, opacity: isCut ? 0.75 : 0.92,
          depthTest: !isCut, depthWrite: false,
        }));
        lines.renderOrder = 8;
        this.previewGroup.add(lines);
      }
    }
    if (preview.handle !== undefined) {
      this.setFeatureHandle(preview.handle);
    }
    this.invalidate();
  }

  clearGhostPreview() {
    this.setGhostPreview(null);
  }

  setFeatureHandle(handle: FeatureHandleSpec | null) {
    this.activeHandle = handle;
    this.handleGroup.visible = !!handle;
    if (!handle) {
      this.setHandleHovered(false);
      this.pendingHandleMove = this.draggingHandle = null;
      this.handleCalloutEl.style.display = "none";
    } else {
      this.positionHandle(handle);
    }
    this.invalidate();
  }

  private positionHandle(handle: FeatureHandleSpec) {
    const origin = new THREE.Vector3().copy(handle.origin);
    const dir = new THREE.Vector3().copy(handle.dir).normalize();
    if (dir.lengthSq() < 0.1) dir.set(0, 0, 1);
    const scale = clamp(this.distance * 0.045, 4, 24);
    this.handleShaft.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), dir);
    this.handleShaft.position.copy(origin).addScaledVector(dir, handle.value * 0.5);
    this.handleShaft.scale.set(scale, Math.abs(handle.value), scale);
    this.handleCone.quaternion.copy(this.handleShaft.quaternion);
    this.handleCone.position.copy(origin).addScaledVector(dir, handle.value + scale * 0.45);
    this.handleCone.scale.setScalar(scale);
    this.handleHitMesh.position.copy(this.handleCone.position);
    this.handleHitMesh.scale.setScalar(scale);
  }

  private updateHandleDrag(event: PointerEvent, done: boolean) {
    this.pendingHandleMove = null;
    const drag = this.draggingHandle;
    if (!drag) return;
    const rect = this.canvas.getBoundingClientRect();
    const x = event.clientX - rect.left, y = event.clientY - rect.top;
    const value = this.computeHandleDragValue(drag, x, y);
    const handle = { ...drag.spec, value };
    const changed = value !== this.activeHandle?.value;
    if (done) {
      this.draggingHandle = null;
      this.handleCalloutEl.style.display = "none";
    } else {
      this.updateHandleCallout(x, y, handle);
    }
    if (changed || done) {
      this.setFeatureHandle(handle);
      this.transformPreview(handle);
      this.host.onFeatureHandleDrag?.(handle.id, value, done);
    }
  }

  // Stretch only the kernel's extrusion tool along its world-space normal.
  // Anchor the opposite cap for two directions, or the sketch for symmetric
  // extrusions. Always use the original mesh depth, never accumulate deltas.
  private transformPreview(handle: FeatureHandleSpec) {
    if (handle.fixedDepth === undefined || this.previewDepth <= 0) return;
    const n = new THREE.Vector3().copy(handle.dir).normalize();
    const delta = (handle.value - this.previewDepth) / (this.previewDepth + handle.fixedDepth);
    const offset = (handle.fixedDepth - n.dot(handle.origin)) * delta;
    const { x, y, z } = n;
    this.previewGroup.matrix.set(
      1 + delta*x*x, delta*x*y, delta*x*z, offset*x,
      delta*y*x, 1 + delta*y*y, delta*y*z, offset*y,
      delta*z*x, delta*z*y, 1 + delta*z*z, offset*z,
      0, 0, 0, 1,
    );
    this.previewGroup.matrixWorldNeedsUpdate = true;
  }

  private hitTestFeatureHandle(x: number, y: number): boolean {
    if (!this.activeHandle) return false;
    const ndc = this.toNDC(x, y);
    this.handleHitMesh.updateWorldMatrix(true, false);
    this.raycaster.setFromCamera(ndc, this.camera);
    return this.raycaster.intersectObject(this.handleHitMesh, false).length > 0;
  }

  private computeHandleDragValue(drag: { spec: FeatureHandleSpec; startVal: number; startPointer: { x: number; y: number } }, x: number, y: number): number {
    const dx = x - drag.startPointer.x, dy = y - drag.startPointer.y;
    if (dx === 0 && dy === 0) return drag.startVal;
    this.updateCamera();
    // Invert the projected axis at the cone, preserving the grab offset.
    // Perspective changes the screen distance per mm as the tip approaches us.
    const axis = new THREE.Vector3().copy(drag.spec.dir).normalize();
    const tip = new THREE.Vector3().copy(drag.spec.origin)
      .addScaledVector(axis, drag.startVal + this.handleCone.scale.x * 0.45)
      .applyMatrix4(this.camera.matrixWorldInverse);
    axis.transformDirection(this.camera.matrixWorldInverse);
    const focal = this.resolution.y * this.camera.projectionMatrix.elements[5]! / 2;
    const z = Math.max(this.camera.near, -tip.z);
    const sx = axis.x + tip.x * axis.z / z;
    const sy = -axis.y - tip.y * axis.z / z;
    const length = Math.hypot(sx, sy);
    // When looking straight down the axis, use a vertical screen ruler.
    const along = (dx * sx + dy * sy) / Math.max(length, 1e-6);
    const deltaWorld = length < 0.05 ? -dy * z / focal
      : along * z / Math.max(1e-6, focal * length + along * axis.z);
    const raw = Math.round((drag.startVal + deltaWorld) * 10) / 10;
    const min = drag.spec.min ?? 0.5;
    const max = drag.spec.max ?? 5000;
    return clamp(raw, min, max);
  }

  private updateHandleCallout(x: number, y: number, spec: FeatureHandleSpec) {
    this.handleCalloutEl.style.display = "block";
    this.handleCalloutEl.style.left = "0";
    this.handleCalloutEl.style.top = "0";
    this.handleCalloutEl.style.transform = `translate(${x + 12}px, ${y}px) translateY(-50%)`;
    const prefix = spec.label ? `${spec.label} = ` : "";
    const text = `${prefix}${spec.value.toFixed(1)} ${spec.unit ?? "mm"}`;
    if (this.handleCalloutEl.textContent !== text) this.handleCalloutEl.textContent = text;
  }

  // ---- Sketch Rendering (Contoured regions, Status Colors, Dim Lines, Glyphs) ----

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
          for (const p of e.pts) {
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
          transparent: opacity < 1, opacity, depthTest: !editing, resolution: this.resolution,
          clippingPlanes: sketchClip,
        });
        const l = new LineSegments2(g, m);
        l.userData.clipInactiveSketch = !editing;
        if (dashed) l.computeLineDistances();
        l.renderOrder = editing ? 8 : 4;
        l.frustumCulled = false;
        this.sketchGroup.add(l);
      };

      emitSegs(buckets.inactive, COLOR_SKETCH_INACTIVE, 1.5, false, 0.55);
      emitSegs(buckets.construction, COLOR_SKETCH_CONST, 1.5, true, editing ? 0.9 : 0.45);
      emitSegs(buckets.under, COLOR_SKETCH_UNDER, 2.2, false, 1);
      emitSegs(buckets.fully, COLOR_SKETCH_FULLY, 2.2, false, 1);
      emitSegs(buckets.over, COLOR_SKETCH_OVER, 2.4, false, 1);
      emitSegs(pointCrosses, editing ? COLOR_SKETCH_UNDER : COLOR_SKETCH_INACTIVE, 1.6, false, editing ? 0.95 : 0.55);

      if (editing) {
        const emitPts = (arr: number[], color: string) => {
          if (arr.length < 3) return;
          const pg = new THREE.BufferGeometry();
          pg.setAttribute("position", new THREE.Float32BufferAttribute(arr, 3));
          const ptsMesh = new THREE.Points(pg, new THREE.PointsMaterial({ color, size: 6.5, sizeAttenuation: false, depthTest: false }));
          ptsMesh.renderOrder = 9;
          this.sketchGroup.add(ptsMesh);
        };
        emitPts(editPtsUnder, COLOR_SKETCH_UNDER);
        emitPts(editPtsFully, COLOR_SKETCH_FULLY);
        emitPts(editPtsOver, COLOR_SKETCH_OVER);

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
        const oPts = new THREE.Points(og, new THREE.PointsMaterial({ color: "#d0432d", size: 8, sizeAttenuation: false, depthTest: false }));
        oPts.renderOrder = 9;
        this.sketchGroup.add(oPts);
      }
    }

    // W2-C: Render all visible 3D sketches (with status coloring & dashed centerlines)
    renderSketches3DToGroup(this.sketchGroup, snap, this.resolution, this.visibility.hiddenIds);

    // Reapply highlight if any sketch entities are selected/hovered
    if (this.selectedSketchIds.length > 0 || this.hoverSketchId) {
      this.setHighlightSketchEntities(this.selectedSketchIds, this.hoverSketchId);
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
      case "ellipse": {
        const rx = e.rx ?? 0, ry = e.ry ?? 0, rot = e.rotation ?? 0;
        const ex = e as Entity & { startAngle?: number; endAngle?: number };
        const a0 = ex.startAngle ?? 0;
        const a1 = ex.endAngle !== undefined && ex.endAngle !== a0 ? ex.endAngle : a0 + Math.PI * 2;
        const c = p[0]!;
        const out: Vec2[] = [];
        const n = 72;
        for (let i = 0; i <= n; i++) {
          const a = a0 + (i / n) * (a1 - a0);
          const lx = Math.cos(a) * rx, ly = Math.sin(a) * ry;
          out.push({
            x: c.x + lx * Math.cos(rot) - ly * Math.sin(rot),
            y: c.y + lx * Math.sin(rot) + ly * Math.cos(rot),
          });
        }
        return out;
      }
      case "spline":
        return sampleCatmullRom(p);
      // W2-C: Parabola, Conic, Partial Ellipse, Centerpoint Arc Slot, Sketch Text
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

  toSketch(s: SketchView, w: THREE.Vector3): Vec2 {
    const d = w.clone().sub(new THREE.Vector3(s.plane.origin.x, s.plane.origin.y, s.plane.origin.z));
    return {
      x: d.dot(new THREE.Vector3(s.plane.xdir.x, s.plane.xdir.y, s.plane.xdir.z)),
      y: d.dot(new THREE.Vector3(s.plane.ydir.x, s.plane.ydir.y, s.plane.ydir.z)),
    };
  }

  project(p: THREE.Vector3): { x: number; y: number; behind: boolean; ndcZ: number } {
    this.updateCamera();
    const v = this.projected.copy(p).applyMatrix4(this.viewProjection);
    const { x: w, y: h } = this.resolution;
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
      this.selectedItems = this.selectedItems.filter((i) => i.kind !== "sketchEntity" && i.kind !== "plane");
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
    this.sketchPlane = new THREE.Plane().setFromNormalAndCoplanarPoint(nVec, this.sketchBasis.origin);
    const basis = new THREE.Matrix4().makeBasis(xVec, yVec, nVec);
    this.grid.quaternion.setFromRotationMatrix(basis);
    this.grid.position.copy(this.sketchBasis.origin);
    this.grid.visible = this.visibility.grid;
    this.syncPlaneAndAxisVisibility();
    if (autoAlign && isNewSketch) {
      this.normalTo(sketch.plane, true);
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
      this.anim = null;
      this.target.copy(toTarget);
      this.quat.copy(toQuat);
      this.setViewName("正视于");
      this.invalidate();
    }
  }

  setStandardView(name: StandardView, animate = true) {
    this.pushViewHistory();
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

    const right = new THREE.Vector3().crossVectors(up, dir).normalize();
    const trueUp = new THREE.Vector3().crossVectors(dir, right).normalize();
    const toQuat = new THREE.Quaternion().setFromRotationMatrix(new THREE.Matrix4().makeBasis(right, trueUp, dir));
    const label = STANDARD_VIEW_NAMES[name];

    if (animate) {
      this.animateTo(this.target.clone(), toQuat, this.distance, label, 260);
    } else {
      this.anim = null;
      this.quat.copy(toQuat);
      this.setViewName(label);
      this.invalidate();
    }
  }

  previousView() {
    const prev = this.viewHistory.pop();
    if (!prev) return;
    this.animateTo(prev.target, prev.quat, prev.distance, prev.viewName, 240);
  }

  private pushViewHistory() {
    const last = this.viewHistory[this.viewHistory.length - 1];
    if (
      last &&
      last.target.distanceTo(this.target) < 0.5 &&
      last.quat.angleTo(this.quat) < 0.02 &&
      Math.abs(last.distance - this.distance) < 1
    ) {
      return;
    }
    this.viewHistory.push({
      target: this.target.clone(),
      quat: this.quat.clone(),
      distance: this.distance,
      viewName: this.viewName,
    });
    if (this.viewHistory.length > 20) this.viewHistory.shift();
  }

  private animateTo(toTarget: THREE.Vector3, toQuat: THREE.Quaternion, toDist: number, viewName: string, durationMs = 260) {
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
    this.invalidate();
  }

  private stepAnim(now: number) {
    if (!this.anim) return;
    const raw = clamp((now - this.anim.startMs) / this.anim.durationMs, 0, 1);
    const t = 1 - Math.pow(1 - raw, 3); // cubic ease-out
    this.target.lerpVectors(this.anim.fromTarget, this.anim.toTarget, t);
    this.quat.slerpQuaternions(this.anim.fromQuat, this.anim.toQuat, t).normalize();
    this.distance = this.anim.fromDist + (this.anim.toDist - this.anim.fromDist) * t;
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

  fit(scope: "all" | "sketch" | "selection" = "all", animate = true) {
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
          for (const p of e.pts) addPoint(this.toWorld(sk, p));
          if (e.kind === "circle" && e.pts[0] && e.radius) {
            const r = e.radius;
            addPoint(this.toWorld(sk, { x: e.pts[0].x - r, y: e.pts[0].y - r }));
            addPoint(this.toWorld(sk, { x: e.pts[0].x + r, y: e.pts[0].y + r }));
          }
        }
      }
    }

    if (!any || scope === "all") {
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

    const invQuat = this.quat.clone().invert();
    let maxW = 1, maxH = 1, maxD = 1;
    for (const c of corners) {
      const local = c.sub(center).applyQuaternion(invQuat);
      maxW = Math.max(maxW, Math.abs(local.x));
      maxH = Math.max(maxH, Math.abs(local.y));
      maxD = Math.max(maxD, Math.abs(local.z));
    }

    const fovV = THREE.MathUtils.degToRad(this.camera.fov);
    const tanV = Math.tan(fovV / 2);
    const tanH = tanV * Math.max(0.25, this.camera.aspect);
    const dist = clamp(Math.max(maxH / tanV, maxW / tanH) * 1.28 + maxD, 35, 8000);

    if (animate) {
      this.pushViewHistory();
      this.animateTo(center, this.quat.clone(), dist, this.viewName, 240);
    } else {
      this.anim = null;
      this.target.copy(center);
      this.distance = dist;
      this.invalidate();
    }
  }

  // Sheet Metal: render dashed 3D bend centerlines on flattened sheet metal parts.
  setBendLines(lines: { worldStart: Vec3; worldEnd: Vec3; direction: string; label: string }[] | null) {
    while (this.bendLinesGroup.children.length > 0) {
      const ch = this.bendLinesGroup.children[0]!;
      this.bendLinesGroup.remove(ch);
      if (ch instanceof THREE.Line) {
        ch.geometry.dispose();
        (ch.material as THREE.Material).dispose();
      }
    }
    if (!lines || lines.length === 0) {
      this.invalidate();
      return;
    }
    const labels: LabelSpec[] = [];
    for (const bl of lines) {
      const a = new THREE.Vector3(bl.worldStart.x, bl.worldStart.y, bl.worldStart.z);
      const b = new THREE.Vector3(bl.worldEnd.x, bl.worldEnd.y, bl.worldEnd.z);
      const geo = new THREE.BufferGeometry().setFromPoints([a, b]);
      const mat = new THREE.LineDashedMaterial({
        color: bl.direction === "DOWN" ? 0xe05828 : 0x1e78e6,
        dashSize: 4,
        gapSize: 2.5,
        depthTest: false,
      });
      const lineObj = new THREE.Line(geo, mat);
      lineObj.computeLineDistances();
      lineObj.renderOrder = 18;
      this.bendLinesGroup.add(lineObj);
      labels.push({
        text: bl.label,
        pos: a.clone().add(b).multiplyScalar(0.5),
        cls: bl.direction === "DOWN" ? "dim bend-down" : "dim bend-up",
      });
    }
    if (!this.activeSketchId) {
      this.setLabels(labels);
    }
    this.invalidate();
  }

  // ---- Labels & Relation Glyphs Overlay ----

  setLabels(labels: LabelSpec[]) {
    this.labels = labels;
    while (this.dimLabelEls.length < labels.length) {
      const el = document.createElement("div");
      el.className = "lbl";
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
              const rect = this.canvas.getBoundingClientRect();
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
              const rect = this.canvas.getBoundingClientRect();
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
        el.style.display = "none";
        continue;
      }
      el.dataset.idx = String(i);
      el.textContent = spec.text;
      el.className = `lbl ${spec.cls}${spec.selected ? " sel" : ""}${spec.conflicting ? " conflict" : ""}`;
      el.style.color = spec.conflicting ? "#b3261e" : spec.driven ? "#5e6a75" : "";
      el.style.borderColor = spec.conflicting ? "#e28078" : "";
      el.style.display = "";
    }
    this.updateDimLabelPositions();
    this.invalidate();
  }

  setRelationGlyphs(glyphs: RelationGlyphSpec[]) {
    this.relGlyphs = glyphs;
    while (this.relGlyphEls.length < glyphs.length) {
      const el = document.createElement("div");
      el.className = "rel-glyph";
      el.style.cssText =
        "position:absolute;transform:translate(-50%,-50%);width:15px;height:15px;border-radius:3px;" +
        "display:flex;align-items:center;justify-content:center;font-size:9.5px;font-weight:700;" +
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
        el.style.display = "none";
        continue;
      }
      el.dataset.idx = String(i);
      el.textContent = g.symbol;
      el.title = g.title;
      el.style.background = g.conflicting ? "#fde8e8" : g.selected ? "#d7e7fb" : "#e5f7ea";
      el.style.borderColor = g.conflicting ? "#d93025" : g.selected ? "#1f74d1" : "#2e9e4b";
      el.style.color = g.conflicting ? "#a51b14" : g.selected ? "#144f94" : "#146830";
      el.style.display = "flex";
    }
    this.updateRelGlyphPositions();
    this.invalidate();
  }

  setCursorBadge(badge: CursorBadgeSpec | null) {
    if (!badge || (!badge.symbol && !badge.hint && !badge.readout)) {
      this.cursorBadgeEl.style.display = "none";
      return;
    }
    this.cursorBadgeEl.style.display = "block";
    this.cursorBadgeEl.style.left = `${badge.x}px`;
    this.cursorBadgeEl.style.top = `${badge.y}px`;
    const parts = [badge.symbol, badge.hint, badge.readout].filter(Boolean);
    this.cursorBadgeEl.textContent = parts.join(" · ");
  }

  private updateDimLabelPositions() {
    for (let i = 0; i < this.labels.length; i++) {
      const el = this.dimLabelEls[i];
      const spec = this.labels[i];
      if (!el || !spec) continue;
      if (!this.visibility.dimensions && spec.cls.includes("dim")) {
        el.style.display = "none";
        continue;
      }
      const p = this.project(spec.pos);
      if (p.behind) {
        el.style.display = "none";
        continue;
      }
      el.style.display = "";
      el.style.translate = `${p.x}px ${p.y}px`;
    }
  }

  private updateRelGlyphPositions() {
    for (let i = 0; i < this.relGlyphs.length; i++) {
      const el = this.relGlyphEls[i];
      const g = this.relGlyphs[i];
      if (!el || !g) continue;
      if (!this.visibility.relations) {
        el.style.display = "none";
        continue;
      }
      const p = this.project(g.pos);
      if (p.behind) {
        el.style.display = "none";
        continue;
      }
      el.style.display = "flex";
      el.style.translate = `${p.x}px ${p.y}px`;
    }
  }

  private updatePlaneLabels() {
    const activeKeys = new Set<string>();
    for (const p of this.planeEntries) {
      if (!p.mesh.visible) continue;
      activeKeys.add(p.key);
      let el = this.planeLabelEls.get(p.key);
      if (!el) {
        el = document.createElement("div");
        el.className = "lbl plane";
        el.style.pointerEvents = "auto";
        el.style.cursor = "pointer";
        el.addEventListener("pointerdown", (e) => {
          if (e.button !== 0) return;
          e.stopPropagation();
          this.host.onLabelSelect?.(`plane:${p.key}`, e.clientX, e.clientY);
          const item: SelectionItem = { kind: "plane", id: p.key, planeKey: p.key, plane: p.plane, label: p.name };
          this.applySelectionUpdate([item], e.shiftKey || e.ctrlKey || e.metaKey);
        });
        this.planeLayer.appendChild(el);
        this.planeLabelEls.set(p.key, el);
      }
      if (el.textContent !== p.name) el.textContent = p.name;
      const name = `lbl plane${this.selectedPlaneKeys.has(p.key) ? " sel" : ""}`;
      if (el.className !== name) el.className = name;
      const half = p.size * 0.44;
      const localTop = new THREE.Vector3(0, half, 0).applyQuaternion(p.mesh.quaternion).add(p.mesh.position);
      const pr = this.project(localTop);
      if (pr.behind) {
        el.style.display = "none";
      } else {
        el.style.display = "";
        el.style.translate = `${pr.x}px ${pr.y}px`;
      }
    }
    for (const pt of this.pointEntries) {
      if (!pt.group.visible) continue;
      const key = `refPoint:${pt.id}`;
      activeKeys.add(key);
      let el = this.planeLabelEls.get(key);
      if (!el) {
        el = document.createElement("div");
        el.style.pointerEvents = "auto";
        el.style.cursor = "pointer";
        const ptId = pt.id;
        el.addEventListener("pointerdown", (e) => {
          if (e.button !== 0) return;
          e.stopPropagation();
          const live = this.pointEntries.find((entry) => entry.id === ptId);
          if (!live) return;
          this.host.onLabelSelect?.(key, e.clientX, e.clientY);
          const item: SelectionItem = {
            kind: "refPoint",
            id: live.id,
            point: { x: live.pos.x, y: live.pos.y, z: live.pos.z },
            label: live.name,
          };
          this.applySelectionUpdate([item], e.shiftKey || e.ctrlKey || e.metaKey);
        });
        this.planeLayer.appendChild(el);
        this.planeLabelEls.set(key, el);
      }
      if (el.textContent !== pt.name) el.textContent = pt.name;
      const cls = `lbl refpt${this.selectedRefPointIds.has(pt.id) ? " sel" : ""}`;
      if (el.className !== cls) el.className = cls;
      const pr = this.project(pt.pos);
      if (pr.behind) {
        el.style.display = "none";
      } else {
        el.style.display = "";
        el.style.translate = `${pr.x + 10}px ${pr.y - 10}px`;
      }
    }
    for (const cs of this.csysEntries) {
      if (!cs.group.visible) continue;
      const key = `refCsys:${cs.id}`;
      activeKeys.add(key);
      let el = this.planeLabelEls.get(key);
      if (!el) {
        el = document.createElement("div");
        el.style.pointerEvents = "auto";
        el.style.cursor = "pointer";
        const csId = cs.id;
        el.addEventListener("pointerdown", (e) => {
          if (e.button !== 0) return;
          e.stopPropagation();
          const live = this.csysEntries.find((entry) => entry.id === csId);
          if (!live) return;
          this.host.onLabelSelect?.(key, e.clientX, e.clientY);
          const item: SelectionItem = {
            kind: "refCsys",
            id: live.id,
            point: { x: live.origin.x, y: live.origin.y, z: live.origin.z },
            label: live.name,
          };
          this.applySelectionUpdate([item], e.shiftKey || e.ctrlKey || e.metaKey);
        });
        this.planeLayer.appendChild(el);
        this.planeLabelEls.set(key, el);
      }
      if (el.textContent !== cs.name) el.textContent = cs.name;
      const cls = `lbl refcsys${this.selectedRefCsysIds.has(cs.id) ? " sel" : ""}`;
      if (el.className !== cls) el.className = cls;
      const pr = this.project(cs.origin);
      if (pr.behind) {
        el.style.display = "none";
      } else {
        el.style.display = "";
        el.style.translate = `${pr.x + 10}px ${pr.y + 8}px`;
      }
    }
    for (const [k, el] of this.planeLabelEls) {
      if (!activeKeys.has(k)) el.style.display = "none";
    }
  }

  // ---- Camera Matrix, Resize & Render ----

  private updateCamera() {
    if (this.cameraDistance === this.distance && this.cameraTarget.equals(this.target)
        && this.camera.quaternion.equals(this.quat)) return;
    const distanceChanged = this.cameraDistance !== this.distance;
    this.cameraTarget.copy(this.target);
    this.cameraDistance = this.distance;
    this.silhouetteDirty = true;
    if (distanceChanged && this.activeHandle) this.positionHandle(this.activeHandle);
    const fwd = new THREE.Vector3(0, 0, -1).applyQuaternion(this.quat);
    const up = new THREE.Vector3(0, 1, 0).applyQuaternion(this.quat);
    this.camera.quaternion.copy(this.quat);
    this.camera.up.copy(up);
    this.camera.position.copy(this.target).addScaledVector(fwd, -this.distance);
    this.camera.near = Math.max(0.1, this.distance * 0.002);
    this.camera.far = Math.max(20000, this.distance * 40);
    this.camera.updateMatrixWorld();
    if (distanceChanged) this.camera.updateProjectionMatrix();
    this.viewProjection.multiplyMatrices(this.camera.projectionMatrix, this.camera.matrixWorldInverse);

    // Keep az/el approximately synced for legacy inspectors
    const back = fwd.clone().negate();
    this.el = Math.asin(clamp(back.y, -1, 1));
    this.az = Math.atan2(back.x, back.z);
  }

  private readonly resize = () => {
    const parent = this.canvas.parentElement;
    if (!parent) return;
    const w = parent.clientWidth, h = parent.clientHeight;
    if (w === 0 || h === 0) return;
    const ratio = Math.min(window.devicePixelRatio || 1, 2);
    if (this.resolution.x === w && this.resolution.y === h && this.pixelRatio === ratio) return;
    this.pixelRatio = ratio;
    // Resize the WebGL buffer only once, immediately before painting it.
    this.resizePending = true;
    this.triadDirty = true;
    this.resolution.set(w, h);
    this.camera.aspect = w / h;
    this.camera.updateProjectionMatrix();
    this.viewProjection.multiplyMatrices(this.camera.projectionMatrix, this.camera.matrixWorldInverse);
    this.invalidate();
  };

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

  private render() {
    if (this.isAssemblyMode() && this.assemblyLayer.hasExplodeTriad()) {
      this.assemblyLayer.updateTriadScale(this.distance);
    }
    this.updateSilhouettes();
    this.updateDimLabelPositions();
    this.updateRelGlyphPositions();
    this.updatePlaneLabels();
    this.dimXpertLayer.updateScreenPositions(this.camera, this.canvas.clientWidth, this.canvas.clientHeight);

    this.renderer.clear(true, true, true);
    this.renderer.render(this.bgScene, this.bgCamera);
    this.renderer.render(this.scene, this.camera);
    // Report the frame submitted to WebGL, not the last snapshot requested.
    if (this.snap && !this.renderer.getContext().isContextLost()) {
      const info = this.canvas.dataset;
      const rev = String(this.snap.revision);
      if (info.revision !== rev || info.doc !== this.snap.docId || info.renderer !== "webgl2") {
        info.renderer = "webgl2";
        info.doc = this.snap.docId;
        info.revision = rev;
      }
    }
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
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    const cssW = this.triadCanvas.clientWidth || 72;
    const cssH = this.triadCanvas.clientHeight || 72;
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

    const axes: { key: "x" | "y" | "z"; label: string; v: THREE.Vector3; color: string }[] = [
      { key: "x", label: "X", v: new THREE.Vector3(1, 0, 0).applyQuaternion(invQ), color: AXIS_COLORS.x },
      { key: "y", label: "Y", v: new THREE.Vector3(0, 1, 0).applyQuaternion(invQ), color: AXIS_COLORS.y },
      { key: "z", label: "Z", v: new THREE.Vector3(0, 0, 1).applyQuaternion(invQ), color: AXIS_COLORS.z },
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
      ctx.fillStyle = hovered ? COLOR_HOVER : a.color;
      ctx.font = hovered ? "700 10.5px system-ui, sans-serif" : "600 10px system-ui, sans-serif";
      ctx.textAlign = "center";
      ctx.textBaseline = "middle";
      ctx.fillText(a.label, lx, ly);

      this.triadHitZones.push({ axis: a.key, x: lx, y: ly, r: 10 });
    }

    // Center origin sphere
    ctx.fillStyle = this.triadHover === "iso" ? COLOR_HOVER : "#4a535d";
    ctx.beginPath();
    ctx.arc(cx, cy, 3.2, 0, Math.PI * 2);
    ctx.fill();
    ctx.restore();
  }
}

// ---- Topology, Normal Smoothing, Sampling & 2D Box Helpers ----

function buildBodyTopology(b: BodyViewEx) {
  const pos = b.positions;
  const rawNormals = b.normals;
  const triCount = Math.floor(pos.length / 9);
  const triNormals: THREE.Vector3[] = new Array(triCount);

  for (let t = 0; t < triCount; t++) {
    const i = t * 9;
    const ax = pos[i]!, ay = pos[i + 1]!, az = pos[i + 2]!;
    const bx = pos[i + 3]!, by = pos[i + 4]!, bz = pos[i + 5]!;
    const cx = pos[i + 6]!, cy = pos[i + 7]!, cz = pos[i + 8]!;
    const ux = bx - ax, uy = by - ay, uz = bz - az;
    const vx = cx - ax, vy = cy - ay, vz = cz - az;
    const n = new THREE.Vector3(uy * vz - uz * vy, uz * vx - ux * vz, ux * vy - uy * vx);
    if (n.lengthSq() > 1e-18) n.normalize();
    else if (rawNormals.length >= i + 3) n.set(rawNormals[i]!, rawNormals[i + 1]!, rawNormals[i + 2]!).normalize();
    else n.set(0, 1, 0);
    triNormals[t] = n;
  }

  // Vertex welding map + edge adjacency
  const vertKey = (x: number, y: number, z: number) => `${Math.round(x * 1e4)},${Math.round(y * 1e4)},${Math.round(z * 1e4)}`;
  const vertMap = new Map<string, number>();
  const uniqueVerts: Vec3[] = [];
  const triVertIds = new Int32Array(triCount * 3);

  for (let t = 0; t < triCount; t++) {
    for (let k = 0; k < 3; k++) {
      const idx = t * 9 + k * 3;
      const x = pos[idx]!, y = pos[idx + 1]!, z = pos[idx + 2]!;
      const key = vertKey(x, y, z);
      let vid = vertMap.get(key);
      if (vid === undefined) {
        vid = uniqueVerts.length;
        vertMap.set(key, vid);
        uniqueVerts.push({ x, y, z });
      }
      triVertIds[t * 3 + k] = vid;
    }
  }

  const edgeMap = new Map<string, { a: number; b: number; tris: number[] }>();
  for (let t = 0; t < triCount; t++) {
    for (let k = 0; k < 3; k++) {
      const va = triVertIds[t * 3 + k]!;
      const vb = triVertIds[t * 3 + ((k + 1) % 3)]!;
      const lo = va < vb ? va : vb;
      const hi = va < vb ? vb : va;
      const ek = `${lo}:${hi}`;
      let rec = edgeMap.get(ek);
      if (!rec) { rec = { a: lo, b: hi, tris: [] }; edgeMap.set(ek, rec); }
      rec.tris.push(t);
    }
  }

  const triNeighbors: number[][] = Array.from({ length: triCount }, () => []);
  const cosSmooth = Math.cos((22 * Math.PI) / 180);
  const smoothEdges: SmoothEdgeRecord[] = [];
  const sharpPositions: number[] = [];
  const edgeSegments: { a: Vec3; b: Vec3; topoId?: string }[] = [];

  for (const rec of edgeMap.values()) {
    const va = uniqueVerts[rec.a]!, vb = uniqueVerts[rec.b]!;
    if (rec.tris.length >= 2) {
      const t0 = rec.tris[0]!, t1 = rec.tris[1]!;
      const n0 = triNormals[t0]!, n1 = triNormals[t1]!;
      if (n0.dot(n1) >= cosSmooth) {
        triNeighbors[t0]!.push(t1);
        triNeighbors[t1]!.push(t0);
        // A shared normal can never straddle the silhouette.
        if (!n0.equals(n1)) smoothEdges.push({
          ax: va.x, ay: va.y, az: va.z,
          bx: vb.x, by: vb.y, bz: vb.z,
          n1x: n0.x, n1y: n0.y, n1z: n0.z,
          n2x: n1.x, n2y: n1.y, n2z: n1.z,
        });
      } else {
        sharpPositions.push(va.x, va.y, va.z, vb.x, vb.y, vb.z);
        edgeSegments.push({ a: va, b: vb });
      }
    } else {
      sharpPositions.push(va.x, va.y, va.z, vb.x, vb.y, vb.z);
      edgeSegments.push({ a: va, b: vb });
    }
  }

  // Build FaceGroups (prefer kernel faceGroups when present, else dihedral-connected clusters)
  const triToFace = new Int32Array(triCount).fill(-1);
  const faceGroups: BodyFaceGroup[] = [];

  if (b.faceGroups && b.faceGroups.length > 0) {
    for (let fi = 0; fi < b.faceGroups.length; fi++) {
      const kfg: FaceGroupView = b.faceGroups[fi]!;
      const tris: number[] = [];
      const fPos = new Float32Array(kfg.triCount * 9);
      for (let k = 0; k < kfg.triCount; k++) {
        const t = kfg.triStart + k;
        if (t >= triCount) break;
        triToFace[t] = fi;
        tris.push(t);
        const sIdx = t * 9;
        for (let m = 0; m < 9; m++) fPos[k * 9 + m] = pos[sIdx + m]!;
      }
      const cPos = kfg.center ?? kfg.origin ?? { x: 0, y: 0, z: 0 };
      faceGroups.push({
        faceId: kfg.faceId ?? fi,
        topoId: kfg.topoId ?? kfg.id,
        normal: new THREE.Vector3(kfg.normal.x, kfg.normal.y, kfg.normal.z).normalize(),
        center: new THREE.Vector3(cPos.x, cPos.y, cPos.z),
        triIndices: tris,
        positions: fPos,
      });
    }
  } else {
    for (let t = 0; t < triCount; t++) {
      if (triToFace[t] !== -1) continue;
      const fid = faceGroups.length;
      const queue = [t];
      triToFace[t] = fid;
      const tris: number[] = [];
      const sumN = new THREE.Vector3();
      const sumC = new THREE.Vector3();
      let totalArea = 0;

      while (queue.length > 0) {
        const cur = queue.pop()!;
        tris.push(cur);
        const i = cur * 9;
        const ax = pos[i]!, ay = pos[i + 1]!, az = pos[i + 2]!;
        const bx = pos[i + 3]!, by = pos[i + 4]!, bz = pos[i + 5]!;
        const cx = pos[i + 6]!, cy = pos[i + 7]!, cz = pos[i + 8]!;
        const cr = new THREE.Vector3(bx - ax, by - ay, bz - az).cross(new THREE.Vector3(cx - ax, cy - ay, cz - az));
        const area = cr.length() * 0.5;
        totalArea += area;
        sumN.add(cr);
        sumC.add(new THREE.Vector3((ax + bx + cx) / 3, (ay + by + cy) / 3, (az + bz + cz) / 3).multiplyScalar(area));

        for (const nb of triNeighbors[cur]!) {
          if (triToFace[nb] === -1) {
            triToFace[nb] = fid;
            queue.push(nb);
          }
        }
      }

      const fPos = new Float32Array(tris.length * 9);
      for (let ti = 0; ti < tris.length; ti++) {
        const sIdx = tris[ti]! * 9;
        for (let m = 0; m < 9; m++) fPos[ti * 9 + m] = pos[sIdx + m]!;
      }
      const center = totalArea > 1e-12 ? sumC.divideScalar(totalArea) : new THREE.Vector3(pos[t * 9]!, pos[t * 9 + 1]!, pos[t * 9 + 2]!);
      const normal = sumN.lengthSq() > 1e-18 ? sumN.normalize() : triNormals[t]!.clone();
      faceGroups.push({ faceId: fid, normal, center, triIndices: tris, positions: fPos });
    }
  }

  // Smooth normals within each FaceGroup (smooth curved surfaces, sharp across creases)
  let smoothNormals: number[];
  if (b.smoothNormals && b.smoothNormals.length === pos.length) {
    smoothNormals = b.smoothNormals;
  } else {
    smoothNormals = new Array(pos.length);
    const accum = new Map<string, THREE.Vector3>();
    for (let t = 0; t < triCount; t++) {
      const fid = triToFace[t]!;
      const n = triNormals[t]!;
      for (let k = 0; k < 3; k++) {
        const gk = `${fid}:${triVertIds[t * 3 + k]}`;
        let a = accum.get(gk);
        if (!a) { a = new THREE.Vector3(); accum.set(gk, a); }
        a.add(n);
      }
    }
    for (let t = 0; t < triCount; t++) {
      const fid = triToFace[t]!;
      for (let k = 0; k < 3; k++) {
        const gk = `${fid}:${triVertIds[t * 3 + k]}`;
        const n = accum.get(gk)?.clone().normalize() ?? triNormals[t]!;
        const idx = t * 9 + k * 3;
        smoothNormals[idx] = n.x;
        smoothNormals[idx + 1] = n.y;
        smoothNormals[idx + 2] = n.z;
      }
    }
  }

  // Prefer kernel edgeGroups/edges if available for picking & sharp lines
  if (b.edgeGroups && b.edgeGroups.length > 0) {
    const kSharp: number[] = [];
    const kSegs: { a: Vec3; b: Vec3; topoId?: string }[] = [];
    for (const eg of b.edgeGroups) {
      const tid = eg.topoId ?? eg.id;
      const vecPts = eg.pts ?? (Array.isArray(eg.points) && typeof eg.points[0] === "object" ? (eg.points as Vec3[]) : null);
      if (vecPts && vecPts.length >= 2) {
        for (let i = 0; i + 1 < vecPts.length; i++) {
          const a = vecPts[i]!;
          const c = vecPts[i + 1]!;
          kSharp.push(a.x, a.y, a.z, c.x, c.y, c.z);
          kSegs.push({ a, b: c, topoId: tid });
        }
      } else if (Array.isArray(eg.points) && eg.points.length >= 6 && typeof eg.points[0] === "number") {
        const numPts = eg.points as number[];
        for (let i = 0; i + 5 < numPts.length; i += 3) {
          const a = { x: numPts[i]!, y: numPts[i + 1]!, z: numPts[i + 2]! };
          const c = { x: numPts[i + 3]!, y: numPts[i + 4]!, z: numPts[i + 5]! };
          kSharp.push(a.x, a.y, a.z, c.x, c.y, c.z);
          kSegs.push({ a, b: c, topoId: tid });
        }
      } else {
        const ea = eg.a ?? eg.start;
        const eb = eg.b ?? eg.end;
        if (ea && eb) {
          kSharp.push(ea.x, ea.y, ea.z, eb.x, eb.y, eb.z);
          kSegs.push({ a: ea, b: eb, topoId: tid });
        }
      }
    }
    if (kSharp.length >= 6) {
      return { faceGroups, triToFace, sharpPositions: kSharp, edgeSegments: kSegs, vertices: uniqueVerts, smoothEdges, smoothNormals };
    }
  }
  if (b.edges && b.edges.length >= 6 && edgeSegments.length === 0) {
    for (let i = 0; i + 5 < b.edges.length; i += 6) {
      const a = { x: b.edges[i]!, y: b.edges[i + 1]!, z: b.edges[i + 2]! };
      const c = { x: b.edges[i + 3]!, y: b.edges[i + 4]!, z: b.edges[i + 5]! };
      sharpPositions.push(a.x, a.y, a.z, c.x, c.y, c.z);
      edgeSegments.push({ a, b: c });
    }
  }

  return { faceGroups, triToFace, sharpPositions, edgeSegments, vertices: uniqueVerts, smoothEdges, smoothNormals };
}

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
    } else if (e.kind === "ellipse" && e.pts[0] && (e.rx ?? 0) > 0 && (e.ry ?? 0) > 0) {
      const c = e.pts[0];
      const rx = e.rx!, ry = e.ry!, rot = e.rotation ?? 0;
      const n = 48;
      const pt = (a: number) => {
        const lx = Math.cos(a) * rx, ly = Math.sin(a) * ry;
        return { x: c.x + lx * Math.cos(rot) - ly * Math.sin(rot), y: c.y + lx * Math.sin(rot) + ly * Math.cos(rot) };
      };
      for (let i = 0; i < n; i++) {
        const p0 = pt((i / n) * Math.PI * 2);
        const p1 = pt(((i + 1) / n) * Math.PI * 2);
        out.push(c.x, c.y, p0.x, p0.y, p1.x, p1.y);
      }
    }
  }
  return out;
}

function sampleCatmullRom(p: Vec2[]): Vec2[] {
  if (p.length < 2) return [];
  if (p.length === 2) return [p[0]!, p[1]!];
  // Phantom endpoints for 3+ point Catmull-Rom so ALL spans render smoothly
  const ext: Vec2[] = [
    { x: 2 * p[0]!.x - p[1]!.x, y: 2 * p[0]!.y - p[1]!.y },
    ...p,
    { x: 2 * p[p.length - 1]!.x - p[p.length - 2]!.x, y: 2 * p[p.length - 1]!.y - p[p.length - 2]!.y },
  ];
  const out: Vec2[] = [];
  for (let i = 0; i + 3 < ext.length; i++) {
    const [p0, p1, p2, p3] = [ext[i]!, ext[i + 1]!, ext[i + 2]!, ext[i + 3]!];
    for (let k = 0; k < 12; k++) {
      const t = k / 12, tt = t * t, ttt = tt * t;
      out.push({
        x: 0.5 * (2 * p1.x + (-p0.x + p2.x) * t + (2 * p0.x - 5 * p1.x + 4 * p2.x - p3.x) * tt + (-p0.x + 3 * p1.x - 3 * p2.x + p3.x) * ttt),
        y: 0.5 * (2 * p1.y + (-p0.y + p2.y) * t + (2 * p0.y - 5 * p1.y + 4 * p2.y - p3.y) * tt + (-p0.y + 3 * p1.y - 3 * p2.y + p3.y) * ttt),
      });
    }
  }
  out.push(p[p.length - 1]!);
  return out;
}

function segClosest2D(p: { x: number; y: number }, a: { x: number; y: number }, b: { x: number; y: number }) {
  const dx = b.x - a.x, dy = b.y - a.y;
  const len = dx * dx + dy * dy;
  if (len < 1e-9) return { d: Math.hypot(p.x - a.x, p.y - a.y), t: 0, cx: a.x, cy: a.y };
  const t = clamp(((p.x - a.x) * dx + (p.y - a.y) * dy) / len, 0, 1);
  const cx = a.x + t * dx, cy = a.y + t * dy;
  return { d: Math.hypot(p.x - cx, p.y - cy), t, cx, cy };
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
