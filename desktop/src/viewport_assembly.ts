import { revealable } from "./viewport_pages";
import { ASSEMBLY_SHADED_EDGE_LAYER, AssemblyBatches, DENSE_SHADED_EDGE_SEGMENTS, MIN_COPIES, type DrawCopy } from "./assembly_batches";
import { TransmissionGuides } from "./transmission_path";
import { applyFinish, bodyMaterial, type ReflectionMap } from "./render_workspace";
import { geometryPickBounds, indexPickBoxes, nearbyEdges, nearbyVertices, type PickCache, type PickFrame } from "./screen_pick";
import { indexBodyForPicking } from "./body_picking";
import * as THREE from "three";
import { buildBodyTopology, type DisplayFace as BuiltLocalFaceGroup, type DisplayEdge as BuiltLocalEdgeSeg } from "./body_topology";
import { LineSegments2 } from "three/examples/jsm/lines/LineSegments2.js";
import { LineSegmentsGeometry } from "three/examples/jsm/lines/LineSegmentsGeometry.js";
import { LineMaterial } from "three/examples/jsm/lines/LineMaterial.js";
import type {
  AssemblySectionViewResult,
  AssemblyView,
  BodyView,
  ComponentPlacement,
  ComponentView,
  EdgeRef,
  FaceRef,
  InterferenceView,
  MotionPreview,
  Pose,
  Vec3,
} from "./mygo";

export type AssemblyDisplayStyle = "shadedEdges" | "shaded" | "hlv" | "hidden" | "wire";

export interface AssemblyPickResult {
  kind: "face" | "edge" | "vertex" | "component";
  id: string;
  componentId: string;
  componentName: string;
  bodyId: string;
  faceId?: number;
  topoId?: string;
  refKind: "face" | "edge" | "axis" | "vertex" | "plane" | "origin";
  point: Vec3;
  normal: Vec3;
  localPoint: Vec3;
  localNormal?: Vec3;
  localAxis?: Vec3;
  radius?: number;
  edgeRef?: EdgeRef;
  faceRef?: FaceRef;
  vertex?: Vec3;
  distance: number;
}

export interface ExplodeTriadHit {
  axis: "x" | "y" | "z";
  dir: Vec3;
}

interface ComponentTopology {
  pickBounds: THREE.Box3;
  faceGroups: BuiltLocalFaceGroup[];
  triToFace: Int32Array;
  edgeSegments: BuiltLocalEdgeSeg[];
  vertices: Vec3[];
  localBox: THREE.Box3;
}

interface ComponentGeometry extends ComponentTopology {
  solid: THREE.BufferGeometry;
  sharp?: LineSegmentsGeometry;
  hidden?: THREE.BufferGeometry;
  users: number;
}

interface BuiltCompBody extends ComponentTopology {
  finish?: BodyView["finish"];
  pickCache?: PickCache;
  id: string;
  geometry: ComponentGeometry;
  mesh: THREE.Mesh<THREE.BufferGeometry, THREE.MeshStandardMaterial>;
  sharpEdges: LineSegments2 | null;
  hiddenEdges: THREE.LineSegments<THREE.BufferGeometry, THREE.LineDashedMaterial> | null;
}

// Every instance owns its materials and pick cache. Release shared buffers
// only after the last instance, even if the original is removed first.
function disposeComponent(entry: BuiltComponent) {
  for (const body of entry.bodies) {
    body.mesh.material.dispose();
    body.sharpEdges?.material.dispose();
    body.hiddenEdges?.material.dispose();
    const g = body.geometry;
    if (--g.users === 0) {
      g.solid.dispose();
      g.sharp?.dispose();
      g.hidden?.dispose();
    }
  }
}

interface BuiltComponent {
  id: string;
  comp: ComponentView;
  group: THREE.Group;
  bodies: BuiltCompBody[];
  baseColor: string;
  paletteIndex: number;
}

interface BuiltInterferencePair {
  index: number;
  compA: string;
  compB: string;
  mesh: THREE.Mesh;
  edges: THREE.LineSegments | null;
}

interface TriadAxisEntry {
  axis: "x" | "y" | "z";
  dir: THREE.Vector3;
  baseColor: string;
  visualMat: THREE.MeshBasicMaterial;
  hitMeshes: THREE.Mesh[];
}

const COMP_PALETTE = [
  "#b7c3cf",
  "#c6b89e",
  "#9cb6ce",
  "#b4c5a9",
  "#cbb4b9",
  "#a7c3c5",
  "#c9c0a5",
  "#adb8d1",
];

const COLOR_SELECT = "#2b7cff";
const COLOR_SELECT_EMISSIVE = "#1f6feb";
const COLOR_INTERFERENCE = "#e53935";
const COLOR_INTERFERENCE_HI = "#ff1744";
const COLOR_TRIAD_HOVER = "#ff9800";

function normalizeQuat(q: Pose["rot"] | undefined): THREE.Quaternion {
  if (!q) return new THREE.Quaternion();
  const out = new THREE.Quaternion(q.x, q.y, q.z, q.w);
  if (out.lengthSq() < 1e-12) out.identity();
  else out.normalize();
  return out;
}

function hashString(s: string): number {
  let h = 0;
  for (let i = 0; i < s.length; i++) {
    h = (h * 31 + s.charCodeAt(i)) | 0;
  }
  return Math.abs(h);
}

function vec3Len(v: Vec3 | undefined): number {
  if (!v) return 0;
  return Math.hypot(v.x, v.y, v.z);
}

function unitVec3(v: Vec3 | undefined, fallback: Vec3 = { x: 0, y: 1, z: 0 }): Vec3 {
  if (!v) return fallback;
  const len = Math.hypot(v.x, v.y, v.z);
  if (len < 1e-9) return fallback;
  return { x: v.x / len, y: v.y / len, z: v.z / len };
}

function clampVal(v: number, lo: number, hi: number): number {
  return v < lo ? lo : v > hi ? hi : v;
}

function disposeObject3D(obj: THREE.Object3D) {
  obj.traverse((child) => {
    const anyChild = child as THREE.Mesh | THREE.LineSegments | LineSegments2;
    if (anyChild.geometry && typeof anyChild.geometry.dispose === "function") {
      anyChild.geometry.dispose();
    }
    const mat = anyChild.material;
    if (Array.isArray(mat)) {
      for (const m of mat) m?.dispose();
    } else if (mat && typeof mat.dispose === "function") {
      mat.dispose();
    }
  });
}

export class AssemblyViewportLayer {
  readonly root = new THREE.Group();
  private readonly componentsGroup = new THREE.Group();
  private readonly transmissionGuides=new TransmissionGuides();
  private readonly interferenceGroup = new THREE.Group();
  private readonly sectionGroup = new THREE.Group();
  private readonly triadGroup = new THREE.Group();

  private readonly resolution: THREE.Vector2;
  private components = new Map<string, BuiltComponent>();
  private displayedLeaves = 0;
  private shadedSegments = 0;
  private displayedTriangles = 0;
  private readonly drawFrustum = new THREE.Frustum();
  private readonly clipFromWorld = new THREE.Matrix4();
  private readonly clipMargin = new THREE.Matrix4();
  private pickIndex?: ReturnType<typeof indexPickBoxes<BuiltComponent>>;
  private readonly geometry = new WeakMap<BodyView, ComponentGeometry>();
  private interferencePairs: BuiltInterferencePair[] = [];
  private lastInterferenceKey = "";
  private selectedCompIds = new Set<string>();
  private highlightedInterferenceIdx: number | null = null;
  private hasInterferenceOverlay = false;
  private travelComponent: BuiltComponent | null = null;
  private study?: { preview: MotionPreview; entries: BuiltComponent[]; ids: Set<string>; pending?: number };
  private readonly travelBounds = new THREE.Sphere();
  private activeSection: AssemblySectionViewResult | null = null;

  // Explode triad gizmo state
  private triadCompIds: string[] = [];
  private triadBaseCenter: THREE.Vector3 | null = null;
  private triadAxes: TriadAxisEntry[] = [];
  private triadHoveredAxis: "x" | "y" | "z" | null = null;

  // Style state mirrored from Viewport
  private viewportStyle: AssemblyDisplayStyle = "shadedEdges";
  private themeHlvFill = "#f4f7fa";
  private clipPlanes: THREE.Plane[] | null = null;

  constructor(resolution: THREE.Vector2, private readonly reflection: ReflectionMap = () => null,
              private readonly batches = new AssemblyBatches()) {
    this.resolution = resolution;
    this.root.name = "assembly-layer";
    this.componentsGroup.add(this.batches.root);
    this.root.visible = false;
    this.root.add(this.componentsGroup, this.sectionGroup, this.interferenceGroup, this.triadGroup,this.transmissionGuides.root);
    this.triadGroup.visible = false;
    this.sectionGroup.visible = false;
  }

  setVisible(visible: boolean) {
    this.root.visible = visible;
  }

  isVisible(): boolean {
    return this.root.visible;
  }

  instancedCopies(): number {
    return this.activeSection ? 0 : this.batches.copies;
  }

  projectionSources() {
    return this.root.visible && !this.activeSection && !this.clipPlanes?.length
      ? this.batches.projections : undefined;
  }

  private get deferShadedEdges() {
    return !this.activeSection && !this.clipPlanes?.length && this.shadedSegments >= DENSE_SHADED_EDGE_SEGMENTS;
  }

  get denseView() {
    return !this.activeSection && (this.deferShadedEdges || this.displayedTriangles >= 250_000);
  }

  prepareFrame(camera: THREE.Camera, motionPreview = false) {
    // The layer only contains ordinary opaque strokes. A camera mask keeps
    // the source visibility intact when selection or paging rebuilds batches.
    const deferredAssemblyEdges = motionPreview && this.deferShadedEdges;
    if (deferredAssemblyEdges) camera.layers.disable(ASSEMBLY_SHADED_EDGE_LAYER);
    else camera.layers.enable(ASSEMBLY_SHADED_EDGE_LAYER);
    return { deferredAssemblyEdges, culledAssemblyCopies: this.cullBatches(camera) };
  }

  private cullBatches(camera: THREE.Camera) {
    if (!this.batches.copies) return 0;
    // Widen the side planes by four CSS pixels for thick strokes and caps.
    // Apply this in clip space so it also works with perspective projection.
    const {x:w,y:h} = this.resolution;
    this.clipMargin.makeScale(w / (w + 8), h / (h + 8), 1);
    this.clipFromWorld.multiplyMatrices(camera.projectionMatrix, camera.matrixWorldInverse).premultiply(this.clipMargin);
    this.drawFrustum.setFromProjectionMatrix(this.clipFromWorld);
    return this.batches.cull(this.drawFrustum);
  }

  visibleLeafCount(): number {
    return this.activeSection ? 0 : this.displayedLeaves;
  }

  getComponent(compId: string): ComponentView | null {
    return this.components.get(compId)?.comp ?? null;
  }

  getComponentCount(): number {
    return this.components.size;
  }

  getComponentWorldPosition(compId: string): Vec3 | null {
    const entry = this.components.get(compId);
    if (!entry) return null;
    const p = entry.group.position;
    return { x: p.x, y: p.y, z: p.z };
  }

  // Selection already detached the moving root and its children from the
  // instance buffers. If any still belong to a batch, refresh the whole view
  // instead. Check every entry before moving the first one.
  previewPlacements(placements: ComponentPlacement[], bounds: THREE.Sphere): boolean {
    if (!placements.length || this.activeSection || this.travelComponent || this.hasInterferenceOverlay) return false;
    const seen = new Set<string>();
    for (const p of placements) {
      const entry = this.components.get(p.id);
      if (!entry || seen.has(p.id) || (!entry.group.visible && !entry.comp.hidden && !entry.comp.suppressed)) return false;
      seen.add(p.id);
    }
    this.pickIndex = undefined;
    for (const p of placements) {
      const entry = this.components.get(p.id)!;
      this.applyPoseToGroup(entry.group, p.displayPose);
      if (entry.group.visible) this.includeDepth(entry, bounds);
    }
    return true;
  }

  // Detach only moving occurrences from instancing once per solved study.
  // Static hardware stays batched even while the playhead is moving.
  stageStudy(preview: MotionPreview, frame: number) {
    const result = preview.result;
    if (!result || this.activeSection || this.clipPlanes?.length || this.travelComponent) {
      throw new Error("请关闭剖面视图并结束其他预览");
    }
    if (!Number.isInteger(frame) || frame < 0 || frame >= result.times.length) throw new Error("运动帧超出时间轴范围");
    if (this.study?.preview !== preview) {
      const entries = preview.tracks.map(track => {
        const e = this.components.get(track.id);
        if (!e || track.poses.length !== result.times.length) throw new Error("运动轨迹与当前零部件不匹配");
        return e;
      });
      this.study = { preview, entries, ids: new Set(preview.tracks.map(t => t.id)) };
      this.interferenceGroup.visible = false;
      this.applyAppearanceAndStyle();
    }
    this.study.pending = frame;
  }

  // Timeline input can outpace painting by many events per frame. Poses
  // are absolute, so only the last request needs matrices or depth bounds.
  // Closing or replacing the study drops its pending frame with it.
  flushStudy(bounds: THREE.Sphere) {
    const study = this.study;
    if (study?.pending === undefined) return;
    const {preview, pending: frame} = study;
    study.pending = undefined;
    this.pickIndex = undefined;
    for (let i=0; i<preview.tracks.length; ++i) {
      const entry = study.entries[i]!;
      this.applyPoseToGroup(entry.group, preview.tracks[i]!.poses[frame]);
      if (entry.group.visible) this.includeDepth(entry, bounds);
    }
    for (const c of preview.result!.series) {
      if (c.quantity === "angleA") this.transmissionGuides.phase(c.mateId, c.position[frame]!);
    }
  }

  endStudy(asm: AssemblyView) {
    if (!this.study) return;
    for (const entry of this.study.entries) {
      this.applyPoseToGroup(entry.group, entry.comp.displayPose ?? entry.comp.pose);
    }
    this.study = undefined;
    this.interferenceGroup.visible = true;
    this.pickIndex = undefined;
    this.transmissionGuides.update(asm);
    this.applyAppearanceAndStyle();
  }

  // Keep the moving occurrence out of the static instance buffers for the
  // duration of the study. Only its world matrix changes on subsequent frames.
  previewTranslation(id: string, pos: Vec3, bounds: THREE.Sphere) {
    const entry = this.components.get(id);
    if (!entry || entry.comp.suppressed || this.activeSection) throw new Error("请在完整装配视图中选择活动零件");
    if (this.travelComponent !== entry) {
      this.endTranslation();
      this.travelComponent = entry;
      this.interferenceGroup.visible = false;
      if (this.hasInterferenceOverlay) this.applyAppearanceAndStyle();
      else if (!entry.group.visible) this.refreshBatches();
    }
    entry.group.position.set(pos.x, pos.y, pos.z);
    entry.group.updateMatrixWorld(true);
    this.pickIndex = undefined;
    this.includeDepth(entry, bounds);
  }

  private includeDepth(entry: BuiltComponent, bounds: THREE.Sphere) {
    for (const body of entry.bodies) {
      if (body.localBox.isEmpty()) continue;
      body.localBox.getBoundingSphere(this.travelBounds).applyMatrix4(entry.group.matrixWorld);
      bounds.union(this.travelBounds);
    }
  }

  endTranslation(): boolean {
    const entry = this.travelComponent;
    if (!entry) return false;
    this.travelComponent = null;
    this.interferenceGroup.visible = true;
    this.applyPoseToGroup(entry.group, entry.comp.displayPose ?? entry.comp.pose);
    this.pickIndex = undefined;
    if (this.hasInterferenceOverlay) this.applyAppearanceAndStyle();
    else this.refreshBatches();
    return true;
  }

  /**
   * Synchronizes the assembly 3D scene with `AssemblyView`.
   * Fast-path: when `bodiesOmitted` is true, updates ONLY component poses & appearance
   * without rebuilding any BufferGeometry during drag or explode.
   */
  update(
    asm: AssemblyView,
    bodiesOmitted: boolean,
    style: AssemblyDisplayStyle,
    themeHlvFill: string,
    clipPlanes: THREE.Plane[] | null,
  ) {
    // Every entry below is placed from the new snapshot, including a former
    // preview. Never replay an old pose over a changed document.
    this.pickIndex = undefined;
    this.travelComponent = null;
    this.study = undefined;
    this.interferenceGroup.visible = true;
    this.viewportStyle = style;
    this.themeHlvFill = themeHlvFill;
    this.clipPlanes = clipPlanes;

    const comps = [...asm.components, ...(asm.leaves ?? [])];
    // References are scoped to this immutable snapshot (including rigid
    // leaves), and never resolved by part name or against a previous tab.
    const sources = new Map(comps.map(c => [c.id, c]));

    // Remove deleted components
    for (const [id, built] of this.components) {
      if (!sources.has(id)) {
        this.componentsGroup.remove(built.group);
        disposeComponent(built);
        this.components.delete(id);
      }
    }

    // Update or build each component
    for (let idx = 0; idx < comps.length; idx++) {
      const comp = comps[idx]!;
      const existing = this.components.get(comp.id);
      const source = comp.geometryOf ? sources.get(comp.geometryOf) : comp;
      const local = source?.bodies?.filter(b=>!b.deferred) ?? [];
      // A new configuration can replace the owner while an instance
      // retains its own ComponentView. Compare the resolved shapes.
      if (existing && (bodiesOmitted || (existing.bodies.length === local.length &&
        existing.bodies.every((body, i) => this.geometry.get(local[i]!) === body.geometry)))) {
        existing.comp = comp;
        existing.baseColor = comp.color?.trim() || COMP_PALETTE[existing.paletteIndex % COMP_PALETTE.length]!;
        this.applyPoseToGroup(existing.group, comp.displayPose ?? comp.pose);
      } else {
        const built = this.buildComponent(comp, idx, local, existing);
        if (existing) {
          this.componentsGroup.remove(existing.group);
          disposeComponent(existing);
        }
        this.components.set(comp.id, built);
        this.componentsGroup.add(built.group);
      }
    }

    this.updateInterference(asm.interference);
    this.transmissionGuides.update(asm);
    this.transmissionGuides.root.visible=!this.activeSection&&!clipPlanes?.length;
    this.applyAppearanceAndStyle();
  }

  *hiddenMeshes() {
    for (const {comp, bodies} of this.components.values()) {
      const root = this.components.get(comp.ownerId || comp.id)?.comp;
      if (revealable(comp, root)) for (const body of bodies) yield body.mesh;
    }
  }

  private applyPoseToGroup(group: THREE.Group, pose: Pose | undefined) {
    if (!pose) {
      group.position.set(0, 0, 0);
      group.quaternion.identity();
    } else {
      group.position.set(pose.pos.x, pose.pos.y, pose.pos.z);
      group.quaternion.copy(normalizeQuat(pose.rot));
    }
    group.updateMatrixWorld(true);
  }

  private buildComponent(comp: ComponentView, fallbackIdx: number, local: BodyView[], previous?: BuiltComponent): BuiltComponent {
    const group = new THREE.Group();
    group.name = `comp:${comp.id}`;
    group.userData = { componentId: comp.id, componentName: comp.name };
    const paletteIndex = fallbackIdx >= 0 ? fallbackIdx : hashString(comp.partName || comp.id);
    const baseColor = comp.color?.trim() || COMP_PALETTE[paletteIndex % COMP_PALETTE.length]!;

    // A page adds or evicts individual bodies. Keep the other meshes, pick
    // indices and materials alive, even for a component with no instances.
    const reusable = new Map(previous?.bodies.map(body => [body.geometry, body]));
    const bodies: BuiltCompBody[] = [];
    for (const b of local) {
      const geometry = this.geometry.get(b);
      const builtBody = (geometry && reusable.get(geometry)) ?? this.buildComponentBody(comp, b, baseColor);
      if (builtBody) {
        reusable.delete(builtBody.geometry);
        bodies.push(builtBody);
        group.add(builtBody.mesh);
        if (builtBody.sharpEdges) group.add(builtBody.sharpEdges);
        if (builtBody.hiddenEdges) group.add(builtBody.hiddenEdges);
      }
    }
    if (previous) previous.bodies = previous.bodies.filter(body => body.mesh.parent !== group);

    this.applyPoseToGroup(group, comp.displayPose ?? comp.pose);

    return {
      id: comp.id,
      comp,
      group,
      bodies,
      baseColor,
      paletteIndex,
    };
  }

  private componentGeometry(b: BodyView): ComponentGeometry {
    const cached = this.geometry.get(b);
    if (cached && cached.users > 0) return cached;

    const topo = buildBodyTopology(b, false);
    const solid = new THREE.BufferGeometry();
    solid.setAttribute("position", new THREE.BufferAttribute(topo.positions, 3));
    solid.setAttribute("normal", new THREE.BufferAttribute(topo.smoothNormals, 3));
    solid.computeBoundingSphere();
    solid.computeBoundingBox();

    const g: ComponentGeometry = {
      users: 0, solid,
      faceGroups: topo.faceGroups, triToFace: topo.triToFace,
      edgeSegments: topo.edgeSegments, vertices: topo.vertices,
      pickBounds: geometryPickBounds(topo).union(solid.boundingBox!),
      localBox: solid.boundingBox!,
    };
    if (topo.sharpPositions.length >= 6) {
      g.sharp = new LineSegmentsGeometry().setPositions(topo.sharpPositions);
      g.hidden = new THREE.BufferGeometry();
      g.hidden.setAttribute("position", new THREE.Float32BufferAttribute(topo.sharpPositions, 3));
    }
    this.geometry.set(b, g);
    return g;
  }

  private buildComponentBody(comp: ComponentView, b: BodyView, baseColor: string): BuiltCompBody | null {
    if (!b.positions || b.positions.length < 9) return null;
    const geometry = this.componentGeometry(b);
    geometry.users++;

    const mat = bodyMaterial(comp.finish ?? b.finish);
    mat.color.set(b.color || baseColor);
    const mesh = new THREE.Mesh(geometry.solid, mat);
    indexBodyForPicking(mesh);
    mesh.userData = {
      componentId: comp.id,
      componentName: comp.name,
      bodyId: b.id,
    };

    let sharpEdges: LineSegments2 | null = null;
    let hiddenEdges: BuiltCompBody["hiddenEdges"] = null;
    if (geometry.sharp && geometry.hidden) {
      const segMat = new LineMaterial({
        color: "#2c343d",
        linewidth: 1.45,
        transparent: true,
        opacity: 0.92,
        resolution: this.resolution,
      });
      sharpEdges = new LineSegments2(geometry.sharp, segMat);
      sharpEdges.renderOrder = 3;
      sharpEdges.frustumCulled = false;

      const hMat = new THREE.LineDashedMaterial({
        color: "#74808c",
        dashSize: 3.5,
        gapSize: 2.5,
        transparent: true,
        opacity: 0.65,
        depthFunc: THREE.GreaterDepth,
        depthWrite: false,
      });
      hiddenEdges = new THREE.LineSegments(geometry.hidden, hMat);
      if (geometry.users === 1) hiddenEdges.computeLineDistances();
      hiddenEdges.renderOrder = 3;
      hiddenEdges.visible = false;
    }

    return {
      id: b.id, finish: b.finish, geometry, mesh, sharpEdges, hiddenEdges,
      faceGroups: geometry.faceGroups, triToFace: geometry.triToFace,
      edgeSegments: geometry.edgeSegments, vertices: geometry.vertices,
      localBox: geometry.localBox, pickBounds: geometry.pickBounds,
    };
  }

  setStyle(style: AssemblyDisplayStyle, themeHlvFill: string, clipPlanes: THREE.Plane[] | null) {
    this.transmissionGuides.root.visible=!this.activeSection&&!clipPlanes?.length;
    this.viewportStyle = style;
    this.themeHlvFill = themeHlvFill;
    this.clipPlanes = clipPlanes;
    this.applyAppearanceAndStyle();
  }

  highlightComponents(compIds: string[]) {
    const next = new Set(compIds);
    if (next.size === this.selectedCompIds.size && compIds.every(id => this.selectedCompIds.has(id))) return;
    this.selectedCompIds = next;
    this.applyAppearanceAndStyle();
  }

  highlightInterferencePair(pairIndex: number | null) {
    this.highlightedInterferenceIdx = pairIndex;
    this.applyInterferenceHighlights();
    this.applyAppearanceAndStyle();
  }

  private updateInterference(interference: InterferenceView | undefined) {
    const pairs = interference?.pairs ?? [];
    const key = pairs
      .map((p) => `${p.compA}:${p.compB}:${p.volume.toFixed(3)}:${p.body?.positions?.length ?? 0}`)
      .join("|");

    this.hasInterferenceOverlay = pairs.length > 0;
    if (key === this.lastInterferenceKey) {
      this.applyInterferenceHighlights();
      return;
    }
    this.lastInterferenceKey = key;

    for (const item of this.interferencePairs) {
      this.interferenceGroup.remove(item.mesh);
      disposeObject3D(item.mesh);
      if (item.edges) {
        this.interferenceGroup.remove(item.edges);
        disposeObject3D(item.edges);
      }
    }
    this.interferencePairs = [];
    this.interferenceGroup.clear();

    if (this.highlightedInterferenceIdx !== null && this.highlightedInterferenceIdx >= pairs.length) {
      this.highlightedInterferenceIdx = null;
    }

    for (let i = 0; i < pairs.length; i++) {
      const pair = pairs[i]!;
      const body = pair.body;
      if (!body || !body.positions || body.positions.length < 9) continue;

      const geo = new THREE.BufferGeometry();
      geo.setAttribute("position", new THREE.Float32BufferAttribute(body.positions, 3));
      if (body.normals && body.normals.length === body.positions.length) {
        geo.setAttribute("normal", new THREE.Float32BufferAttribute(body.normals, 3));
      } else {
        geo.computeVertexNormals();
      }
      const mat = new THREE.MeshStandardMaterial({
        color: COLOR_INTERFERENCE,
        emissive: "#8e1111",
        emissiveIntensity: 0.25,
        roughness: 0.35,
        metalness: 0.08,
        transparent: true,
        opacity: 0.88,
        side: THREE.DoubleSide,
        depthTest: true,
        depthWrite: true,
        polygonOffset: true,
        polygonOffsetFactor: -1,
        polygonOffsetUnits: -1,
      });
      const mesh = new THREE.Mesh(geo, mat);
      mesh.renderOrder = 5;
      this.interferenceGroup.add(mesh);

      let edges: THREE.LineSegments | null = null;
      if (body.edges && body.edges.length >= 6) {
        const eg = new THREE.BufferGeometry();
        eg.setAttribute("position", new THREE.Float32BufferAttribute(body.edges, 3));
        edges = new THREE.LineSegments(
          eg,
          new THREE.LineBasicMaterial({ color: "#7f0000", transparent: true, opacity: 0.92, depthTest: true }),
        );
        edges.renderOrder = 6;
        this.interferenceGroup.add(edges);
      }

      this.interferencePairs.push({
        index: i,
        compA: pair.compA,
        compB: pair.compB,
        mesh,
        edges,
      });
    }

    this.applyInterferenceHighlights();
  }

  private applyInterferenceHighlights() {
    for (const item of this.interferencePairs) {
      const mat = item.mesh.material as THREE.MeshStandardMaterial;
      const focused = this.highlightedInterferenceIdx === null || this.highlightedInterferenceIdx === item.index;
      if (this.highlightedInterferenceIdx === item.index) {
        mat.color.set(COLOR_INTERFERENCE_HI);
        mat.emissive.set("#b71c1c");
        mat.emissiveIntensity = 0.5;
        mat.opacity = 0.96;
        mat.depthWrite = true;
      } else if (focused) {
        mat.color.set(COLOR_INTERFERENCE);
        mat.emissive.set("#8e1111");
        mat.emissiveIntensity = 0.25;
        mat.opacity = 0.88;
        mat.depthWrite = true;
      } else {
        mat.color.set(COLOR_INTERFERENCE);
        mat.emissive.set("#5a0d0d");
        mat.emissiveIntensity = 0.1;
        mat.opacity = 0.26;
        mat.depthWrite = false;
      }
      if (item.edges) {
        const em = item.edges.material as THREE.LineBasicMaterial;
        em.opacity = focused ? 0.94 : 0.28;
      }
    }
  }

  private isComponentInActiveInterference(compId: string): boolean {
    if (!this.hasInterferenceOverlay) return false;
    if (this.highlightedInterferenceIdx !== null) {
      const pair = this.interferencePairs.find((p) => p.index === this.highlightedInterferenceIdx);
      return !!pair && (pair.compA === compId || pair.compB === compId);
    }
    return this.interferencePairs.some((p) => p.compA === compId || p.compB === compId);
  }

  private applyAppearanceAndStyle() {
    const clipPlanes = this.activeSection ? null : this.clipPlanes;

    for (const entry of this.components.values()) {
      const comp = entry.comp;
      const visible = !comp.suppressed && !comp.hidden;
      if (!visible) continue;

      const style: AssemblyDisplayStyle =
        comp.displayStyle === "shadedEdges" ||
        comp.displayStyle === "shaded" ||
        comp.displayStyle === "hlv" ||
        comp.displayStyle === "hidden" ||
        comp.displayStyle === "wire"
          ? comp.displayStyle
          : this.viewportStyle;

      const isSelected = this.selectedCompIds.has(comp.id) || (!!comp.ownerId && this.selectedCompIds.has(comp.ownerId));
      const overlay = this.hasInterferenceOverlay && !this.travelComponent && !this.study;
      const semiInterfering = overlay && this.isComponentInActiveInterference(comp.id);
      const ghostNonInterfering = overlay && !semiInterfering;

      for (const b of entry.bodies) {
        const finish = comp.finish ?? b.finish;
        const lit = style === "shaded" || style === "shadedEdges";
        const alpha = ghostNonInterfering ? (lit ? 0.2 : 0.22) : comp.transparent ? 0.35 : semiInterfering && lit ? 0.58 : 1;
        const mat = b.mesh.material = applyFinish(b.mesh.material, finish, this.reflection, lit,
          Math.min(alpha, lit ? finish?.opacity ?? 1 : 1));
        b.mesh.visible = style !== "wire";

        if (style === "hlv" || style === "hidden") {
          mat.color.set(isSelected ? "#d6e6ff" : this.themeHlvFill);
          mat.emissive.set(isSelected ? COLOR_SELECT_EMISSIVE : this.themeHlvFill);
          mat.emissiveIntensity = isSelected ? 0.25 : 0.72;
        } else {
          mat.color.set(finish && (comp.defaultColor || !comp.color) ? finish.color : entry.baseColor);
          if (isSelected) {
            mat.color.lerp(new THREE.Color(COLOR_SELECT), 0.34);
            mat.emissive.set(COLOR_SELECT_EMISSIVE);
            mat.emissiveIntensity = 0.26;
          } else {
            mat.emissive.set("#000000");
            mat.emissiveIntensity = 0;
          }
        }

        const wasClipped = !!mat.clippingPlanes;
        mat.clippingPlanes = clipPlanes;
        if (wasClipped !== !!clipPlanes) mat.needsUpdate = true;

        if (b.sharpEdges) {
          const eMat = b.sharpEdges.material;
          const eWasClipped = !!eMat.clippingPlanes;
          b.sharpEdges.visible = style !== "shaded";
          b.sharpEdges.layers.set(style === "shadedEdges" && !isSelected && !mat.transparent && !clipPlanes?.length
            ? ASSEMBLY_SHADED_EDGE_LAYER : 0);
          eMat.color.set(
            isSelected
              ? COLOR_SELECT
              : style === "wire" || style === "hlv" || style === "hidden"
                ? "#1e252c"
                : "#2f3842",
          );
          eMat.linewidth = isSelected ? 2.1 : style === "wire" ? 1.35 : 1.45;
          eMat.opacity = ghostNonInterfering ? 0.28 : 0.92;
          eMat.clippingPlanes = clipPlanes;
          if (eWasClipped !== !!clipPlanes) eMat.needsUpdate = true;
        }

        if (b.hiddenEdges) {
          const hMat = b.hiddenEdges.material as THREE.LineDashedMaterial;
          const hWasClipped = !!hMat.clippingPlanes;
          b.hiddenEdges.visible = style === "hidden";
          hMat.clippingPlanes = clipPlanes;
          if (hWasClipped !== !!clipPlanes) hMat.needsUpdate = true;
        }
      }
    }
    this.refreshBatches();
  }

  refreshBatches() {
    const groups = new Map<string, DrawCopy[]>();
    this.displayedLeaves = 0;
    this.shadedSegments = 0;
    this.displayedTriangles = 0;
    for (const { group, comp, bodies } of this.components.values()) {
      group.visible = !comp.hidden && !comp.suppressed && !this.activeSection;
      if (!group.visible) continue;
      if (comp.ownerId && bodies.length) this.displayedLeaves++;
      for (const { mesh, sharpEdges, geometry } of bodies) {
        if (mesh.visible) this.displayedTriangles += (mesh.geometry.index?.count ?? mesh.geometry.getAttribute("position").count) / 3;
        if (sharpEdges?.visible && sharpEdges.layers.isEnabled(ASSEMBLY_SHADED_EDGE_LAYER)) {
          this.shadedSegments += geometry.sharp!.instanceCount;
        }
      }
      if (bodies.length !== 1 || this.travelComponent?.group === group || this.study?.ids.has(comp.id)) continue;
      const { mesh, geometry, sharpEdges, hiddenEdges } = bodies[0]!;
      // Preserve individual display for temporary face masks, selections,
      // hidden-line styles, interference, wireframe and transparency.
      if (geometry.users < MIN_COPIES || mesh.geometry !== geometry.solid || !mesh.visible ||
          mesh.material.transparent || mesh.material.emissiveIntensity || hiddenEdges?.visible) continue;
      // Instance colors may differ, but a draw shares every other uniform.
      const key = `${geometry.solid.id}:${mesh.material.name}`;
      let copies = groups.get(key);
      if (!copies) groups.set(key, copies = []);
      copies.push({
        group, mesh, edges:sharpEdges,
        localEdges:geometry.hidden?.getAttribute("position").array,
      });
    }
    this.batches.update(groups);
  }

  // ---- Assembly Section View ----

  setAssemblySection(result: AssemblySectionViewResult | null) {
    this.activeSection = result?.components?.length ? result : null;
    this.transmissionGuides.root.visible=!this.activeSection&&!this.clipPlanes?.length;
    for (const child of [...this.sectionGroup.children]) {
      this.sectionGroup.remove(child);
      disposeObject3D(child);
    }
    this.sectionGroup.clear();

    if (!result || !result.components || result.components.length === 0) {
      this.sectionGroup.visible = false;
      this.componentsGroup.visible = true;
      this.applyAppearanceAndStyle();
      return;
    }

    const capN = unitVec3(result.capNormal, { x: 0, y: 0, z: 1 });

    for (let ci = 0; ci < result.components.length; ci++) {
      const sc = result.components[ci]!;
      const compColor = sc.color?.trim() || this.components.get(sc.componentId)?.baseColor || COMP_PALETTE[ci % COMP_PALETTE.length]!;
      const secColor = new THREE.Color(compColor);
      const capColor = secColor.clone().multiplyScalar(0.82).lerp(new THREE.Color("#d6b265"), 0.32);

      for (const b of sc.bodies ?? []) {
        if (!b.positions || b.positions.length < 9) continue;
        const geo = new THREE.BufferGeometry();
        geo.setAttribute("position", new THREE.Float32BufferAttribute(b.positions, 3));
        if (b.normals && b.normals.length === b.positions.length) {
          geo.setAttribute("normal", new THREE.Float32BufferAttribute(b.normals, 3));
        } else {
          geo.computeVertexNormals();
        }
        const mat = new THREE.MeshStandardMaterial({
          color: secColor,
          metalness: 0.22,
          roughness: 0.42,
          side: THREE.DoubleSide,
          polygonOffset: true,
          polygonOffsetFactor: 1,
          polygonOffsetUnits: 1,
        });
        const mesh = new THREE.Mesh(geo, mat);
        mesh.userData = { componentId: sc.componentId, componentName: sc.name, bodyId: b.id };
        this.sectionGroup.add(mesh);

        if (b.edges && b.edges.length >= 6) {
          const eg = new LineSegmentsGeometry();
          eg.setPositions(b.edges);
          const el = new LineSegments2(
            eg,
            new LineMaterial({ color: "#2c343d", linewidth: 1.4, transparent: true, opacity: 0.9, resolution: this.resolution }),
          );
          el.renderOrder = 3;
          el.frustumCulled = false;
          this.sectionGroup.add(el);
        }
      }

      if (sc.capPositions && sc.capPositions.length >= 9) {
        const capGeo = new THREE.BufferGeometry();
        capGeo.setAttribute("position", new THREE.Float32BufferAttribute(sc.capPositions, 3));
        const capNormals = new Float32Array(sc.capPositions.length);
        for (let i = 0; i + 2 < capNormals.length; i += 3) {
          capNormals[i] = capN.x;
          capNormals[i + 1] = capN.y;
          capNormals[i + 2] = capN.z;
        }
        capGeo.setAttribute("normal", new THREE.BufferAttribute(capNormals, 3));
        const capMat = new THREE.MeshStandardMaterial({
          color: capColor,
          metalness: 0.08,
          roughness: 0.62,
          side: THREE.DoubleSide,
          polygonOffset: true,
          polygonOffsetFactor: -1,
          polygonOffsetUnits: -1,
        });
        const capMesh = new THREE.Mesh(capGeo, capMat);
        capMesh.renderOrder = 4;
        this.sectionGroup.add(capMesh);

        // Crisp dark perimeter edges around cap triangles (boundary edges)
        const capEdgeGeo = new THREE.EdgesGeometry(capGeo, 25);
        const capEdgeLines = new THREE.LineSegments(
          capEdgeGeo,
          new THREE.LineBasicMaterial({ color: "#2b323b", transparent: true, opacity: 0.92 }),
        );
        capEdgeLines.renderOrder = 5;
        this.sectionGroup.add(capEdgeLines);
      }
    }

    this.componentsGroup.visible = false;
    this.sectionGroup.visible = true;
  }

  // ---- 3D Explode Triad Gizmo ----

  setExplodeTriad(compIds: string[], center: Vec3 | null, cameraDistance = 300) {
    for (const child of [...this.triadGroup.children]) {
      this.triadGroup.remove(child);
      disposeObject3D(child);
    }
    this.triadGroup.clear();
    this.triadAxes = [];
    this.triadHoveredAxis = null;

    if (!center || compIds.length === 0) {
      this.triadCompIds = [];
      this.triadBaseCenter = null;
      this.triadGroup.visible = false;
      return;
    }

    this.triadCompIds = [...compIds];
    this.triadBaseCenter = new THREE.Vector3(center.x, center.y, center.z);
    this.triadGroup.position.copy(this.triadBaseCenter);
    this.triadGroup.visible = true;

    // Build normalized 1-unit arrows scaled dynamically by camera distance
    const axisSpecs: { axis: "x" | "y" | "z"; dir: THREE.Vector3; color: string }[] = [
      { axis: "x", dir: new THREE.Vector3(1, 0, 0), color: "#e53935" },
      { axis: "y", dir: new THREE.Vector3(0, 1, 0), color: "#43a047" },
      { axis: "z", dir: new THREE.Vector3(0, 0, 1), color: "#1e88e5" },
    ];

    const centerSphere = new THREE.Mesh(
      new THREE.SphereGeometry(0.11, 14, 10),
      new THREE.MeshBasicMaterial({ color: "#374151", depthTest: false, transparent: true, opacity: 0.95 }),
    );
    centerSphere.renderOrder = 26;
    this.triadGroup.add(centerSphere);

    for (const spec of axisSpecs) {
      const visualMat = new THREE.MeshBasicMaterial({
        color: spec.color,
        depthTest: false,
        transparent: true,
        opacity: 0.96,
      });
      const q = new THREE.Quaternion().setFromUnitVectors(new THREE.Vector3(0, 1, 0), spec.dir);

      const shaftLen = 0.72;
      const shaft = new THREE.Mesh(new THREE.CylinderGeometry(0.035, 0.035, shaftLen, 10), visualMat);
      shaft.quaternion.copy(q);
      shaft.position.copy(spec.dir).multiplyScalar(shaftLen * 0.5);
      shaft.renderOrder = 25;

      const coneLen = 0.28;
      const cone = new THREE.Mesh(new THREE.ConeGeometry(0.11, coneLen, 14), visualMat);
      cone.quaternion.copy(q);
      cone.position.copy(spec.dir).multiplyScalar(shaftLen + coneLen * 0.5);
      cone.renderOrder = 25;

      // Invisible generous hit cylinder covering shaft + cone
      const hitMat = new THREE.MeshBasicMaterial({ visible: false });
      const hitCyl = new THREE.Mesh(new THREE.CylinderGeometry(0.18, 0.18, 1.12, 8), hitMat);
      hitCyl.quaternion.copy(q);
      hitCyl.position.copy(spec.dir).multiplyScalar(0.56);
      hitCyl.userData = { triadAxis: spec.axis };

      this.triadGroup.add(shaft, cone, hitCyl);
      this.triadAxes.push({
        axis: spec.axis,
        dir: spec.dir.clone(),
        baseColor: spec.color,
        visualMat,
        hitMeshes: [hitCyl],
      });
    }

    this.updateTriadScale(cameraDistance);
  }

  hasExplodeTriad(): boolean {
    return this.triadGroup.visible && this.triadBaseCenter !== null && this.triadCompIds.length > 0;
  }

  getTriadInfo(): { compIds: string[]; center: Vec3 } | null {
    if (!this.hasExplodeTriad() || !this.triadBaseCenter) return null;
    return {
      compIds: [...this.triadCompIds],
      center: { x: this.triadBaseCenter.x, y: this.triadBaseCenter.y, z: this.triadBaseCenter.z },
    };
  }

  updateTriadScale(cameraDistance: number) {
    if (!this.triadGroup.visible) return;
    const s = clampVal(cameraDistance * 0.16, 16, 180);
    this.triadGroup.scale.setScalar(s);
    this.triadGroup.updateMatrixWorld(true);
  }

  setTriadOffset(dir: Vec3, distance: number) {
    if (!this.triadBaseCenter) return;
    this.triadGroup.position.set(
      this.triadBaseCenter.x + dir.x * distance,
      this.triadBaseCenter.y + dir.y * distance,
      this.triadBaseCenter.z + dir.z * distance,
    );
    this.triadGroup.updateMatrixWorld(true);
  }

  hitTestTriad(raycaster: THREE.Raycaster): ExplodeTriadHit | null {
    if (!this.triadGroup.visible || this.triadAxes.length === 0) return null;
    const hitTargets: THREE.Object3D[] = [];
    for (const a of this.triadAxes) hitTargets.push(...a.hitMeshes);
    const hits = raycaster.intersectObjects(hitTargets, false);
    if (hits.length === 0) return null;
    const axis = hits[0]!.object.userData?.triadAxis as "x" | "y" | "z" | undefined;
    const match = this.triadAxes.find((a) => a.axis === axis);
    if (!match) return null;
    return {
      axis: match.axis,
      dir: { x: match.dir.x, y: match.dir.y, z: match.dir.z },
    };
  }

  setTriadHover(axis: "x" | "y" | "z" | null): boolean {
    if (this.triadHoveredAxis === axis) return false;
    this.triadHoveredAxis = axis;
    for (const a of this.triadAxes) {
      a.visualMat.color.set(a.axis === axis ? COLOR_TRIAD_HOVER : a.baseColor);
    }
    return true;
  }

  // ---- Bounds Calculation ----

  computeWorldBounds(outBox: THREE.Box3): boolean {
    const bounds = new THREE.Box3();
    let any = false;
    for (const entry of this.components.values()) {
      if (entry.comp.suppressed || entry.comp.hidden) continue;
      for (const b of entry.bodies) {
        if (b.localBox.isEmpty()) continue;
        outBox.union(bounds.copy(b.localBox).applyMatrix4(entry.group.matrixWorld));
        any = true;
      }
    }
    return any;
  }

  // ---- Picking (Faces / Cylindrical Axes / Edges / Vertices) ----

  private isClipped(point: THREE.Vector3) {
    return !!this.clipPlanes?.some(plane => plane.distanceToPoint(point) < 0);
  }

  private isWorldPointVisible(
    sx: number,
    sy: number,
    worldPos: THREE.Vector3,
    camera: THREE.Camera,
    toNDC: (x: number, y: number) => THREE.Vector2,
    raycaster: THREE.Raycaster,
    cameraDistance: number,
    meshes: THREE.Mesh[],
  ): boolean {
    if (meshes.length === 0) return true;
    raycaster.setFromCamera(toNDC(sx, sy), camera);
    const { origin, direction } = raycaster.ray;
    // Orthographic rays originate at the pointer, not at the camera.
    const depth = (worldPos.x - origin.x) * direction.x +
      (worldPos.y - origin.y) * direction.y + (worldPos.z - origin.z) * direction.z;
    const first = raycaster.intersectObjects(meshes, false).find(h => !this.isClipped(h.point));
    return !first || depth <= first.distance + Math.max(0.6, cameraDistance * 0.004);
  }

  private readonly pickScratchA = new THREE.Vector3();
  private readonly pickScratchB = new THREE.Vector3();
  private readonly pickScratchPt = new THREE.Vector3();

  private pickCandidates(frame: PickFrame, x: number, y: number, tolerance: number) {
    if (this.components.size < 64) return this.components.values();
    this.pickIndex ??= indexPickBoxes(this.components.values(), entry => {
      const box = new THREE.Box3();
      for (const body of entry.bodies) box.union(body.pickBounds);
      return box.applyMatrix4(entry.group.matrixWorld);
    });
    return this.pickIndex(frame, x, y, tolerance);
  }

  /**
   * Raycasts assembly components (vertices -> edges -> faces) and returns both world-space
   * pick data and exact local-space MateRef fields (localPoint, localNormal, localAxis, radius).
   */
  pickComponent(
    x: number,
    y: number,
    filter: "all" | "face" | "edge" | "vertex" | "body" | "plane" | "sketch",
    frame: PickFrame,
    cameraDistance: number,
    toNDC: (x: number, y: number) => THREE.Vector2,
    raycaster: THREE.Raycaster,
    preferMateAxis = false,
    others?: AssemblyPickResult[],
  ): AssemblyPickResult | null {
    if (!this.root.visible || this.activeSection || this.components.size === 0) return null;

    const { camera } = frame;
    const opaque = this.viewportStyle === "shadedEdges" || this.viewportStyle === "shaded" || this.viewportStyle === "hlv";
    // A narrow bore can put every tessellation vertex within the usual snap
    // radius. Match a visible cylindrical surface first for axial mates.
    if (!others && preferMateAxis && filter === "all") {
      const surface = this.pickComponent(x, y, "face", frame, cameraDistance, toNDC, raycaster);
      if (surface?.localAxis && surface.radius) return surface;
    }
    const allowVertex = (filter === "all" && !preferMateAxis) || filter === "vertex";
    const allowEdge = filter === "all" || filter === "edge";
    const allowFace = filter === "all" || filter === "face" || filter === "body";

    const activeEntries: BuiltComponent[] = [];
    const visibleMeshes: THREE.Mesh[] = [];
    const vertexTol = filter === "vertex" ? 11 : 7;
    const edgeTol = filter === "edge" ? 11 : 8;
    // Occlusion rays originate at a snap candidate up to this far from the
    // cursor. Keep every box touching that aperture, including batched copies.
    const radius = Math.max(allowVertex ? vertexTol : 0, allowEdge ? edgeTol : 0);
    for (const entry of this.pickCandidates(frame, x, y, radius + 1e-6)) {
      if (entry.comp.suppressed || entry.comp.hidden) continue;
      if (allowVertex || allowEdge) activeEntries.push(entry);
      if (opaque || allowFace) {
        for (const b of entry.bodies) if (b.mesh.visible) visibleMeshes.push(b.mesh);
      }
    }

    // 1) Vertex pick
    if (allowVertex) {
      const vCands: {
        entry: BuiltComponent;
        body: BuiltCompBody;
        vi: number;
        localV: Vec3;
        wx: number;
        wy: number;
        wz: number;
        px: number;
        py: number;
        d: number;
      }[] = [];

      for (const entry of activeEntries) {
        const mw = entry.group.matrixWorld;
        for (const b of entry.bodies) {
          nearbyVertices(b, frame, mw, x, y, vertexTol, (vi, px, py, d) => {
            const lv = b.vertices[vi]!;
            const wv = this.pickScratchA.set(lv.x, lv.y, lv.z).applyMatrix4(mw);
            vCands.push({ entry, body: b, vi, localV: lv, wx: wv.x, wy: wv.y, wz: wv.z, px, py, d });
          });
        }
      }
      vCands.sort((a, b) => a.d - b.d);
      for (const cand of vCands) {
        const wv = this.pickScratchPt.set(cand.wx, cand.wy, cand.wz);
        if (this.isClipped(wv)) continue;
        if (!others && opaque && !this.isWorldPointVisible(cand.px, cand.py, wv, camera, toNDC, raycaster, cameraDistance, visibleMeshes)) continue;
        const wp = { x: cand.wx, y: cand.wy, z: cand.wz };
        const picked: AssemblyPickResult = {
          kind: "vertex",
          id: `${cand.entry.id}:${cand.body.id}:v${cand.vi}`,
          componentId: cand.entry.id,
          componentName: cand.entry.comp.name,
          bodyId: cand.body.id,
          refKind: "vertex",
          point: wp,
          normal: { x: 0, y: 1, z: 0 },
          localPoint: { ...cand.localV },
          vertex: wp,
          distance: camera.position.distanceTo(wv),
        };
        if (!others) return picked;
        others.push(picked);
      }
    }

    // 2) Edge pick (supports straight edges AND circular/arc edges with localAxis & radius!)
    if (allowEdge) {
      const eCands: {
        entry: BuiltComponent;
        body: BuiltCompBody;
        segIdx: number;
        seg: BuiltLocalEdgeSeg;
        ax: number; ay: number; az: number;
        bx: number; by: number; bz: number;
        hx: number; hy: number; hz: number;
        px: number; py: number;
        t: number;
        d: number;
      }[] = [];

      for (const entry of activeEntries) {
        const mw = entry.group.matrixWorld;
        for (const b of entry.bodies) {
          nearbyEdges(b, frame, mw, x, y, edgeTol, (si, res) => {
            const seg = b.edgeSegments[si]!;
            const wa = this.pickScratchA.set(seg.a.x, seg.a.y, seg.a.z).applyMatrix4(mw);
            const wb = this.pickScratchB.set(seg.b.x, seg.b.y, seg.b.z).applyMatrix4(mw);
            eCands.push({
              entry, body: b, segIdx: si, seg,
              ax: wa.x, ay: wa.y, az: wa.z,
              bx: wb.x, by: wb.y, bz: wb.z,
              hx: wa.x + (wb.x - wa.x) * res.t,
              hy: wa.y + (wb.y - wa.y) * res.t,
              hz: wa.z + (wb.z - wa.z) * res.t,
              px: res.cx, py: res.cy,
              t: res.t, d: res.d,
            });
          });
        }
      }
      eCands.sort((a, b) => a.d - b.d);

      for (const cand of eCands) {
        const hitWorld = this.pickScratchPt.set(cand.hx, cand.hy, cand.hz);
        if (this.isClipped(hitWorld)) continue;
        if (!others && opaque && !this.isWorldPointVisible(cand.px, cand.py, hitWorld, camera, toNDC, raycaster, cameraDistance, visibleMeshes)) continue;
        const seg = cand.seg;
        const best = {
          entry: cand.entry,
          body: cand.body,
          segIdx: cand.segIdx,
          seg,
          worldA: new THREE.Vector3(cand.ax, cand.ay, cand.az),
          worldB: new THREE.Vector3(cand.bx, cand.by, cand.bz),
          hitWorld: hitWorld.clone(),
          camDist: camera.position.distanceTo(hitWorld),
        };
        const eg = best.seg.edgeGroup;
        const tid = best.seg.topoId;
        let localPoint: Vec3;
        let localAxis: Vec3 | undefined;
        let localNormal: Vec3 | undefined;
        let radius: number | undefined;

        if (eg && (eg.curveKind === "circle" || eg.curveKind === "arc") && eg.center) {
          localPoint = { ...eg.center };
          const n = unitVec3(eg.normal, { x: 0, y: 0, z: 1 });
          localAxis = n;
          localNormal = n;
          radius = eg.radius ?? 0;
        } else {
          const la = eg?.a ?? best.seg.a;
          const lb = eg?.b ?? best.seg.b;
          localPoint = { x: (la.x + lb.x) * 0.5, y: (la.y + lb.y) * 0.5, z: (la.z + lb.z) * 0.5 };
          const dir = { x: lb.x - la.x, y: lb.y - la.y, z: lb.z - la.z };
          if (vec3Len(dir) > 1e-6) {
            localAxis = unitVec3(dir);
          }
        }

        const worldNormal = localNormal
          ? new THREE.Vector3(localNormal.x, localNormal.y, localNormal.z).applyQuaternion(best.entry.group.quaternion).normalize()
          : new THREE.Vector3(0, 1, 0);

        const picked: AssemblyPickResult = {
          kind: "edge",
          id: tid ? `${best.entry.id}:${tid}` : `${best.entry.id}:${best.body.id}:e${best.segIdx}`,
          componentId: best.entry.id,
          componentName: best.entry.comp.name,
          bodyId: best.body.id,
          topoId: tid,
          refKind: "edge",
          point: { x: best.hitWorld.x, y: best.hitWorld.y, z: best.hitWorld.z },
          normal: { x: worldNormal.x, y: worldNormal.y, z: worldNormal.z },
          localPoint,
          localNormal,
          localAxis,
          radius,
          edgeRef: {
            topoId: tid,
            curveKind: eg?.curveKind,
            a: { x: best.worldA.x, y: best.worldA.y, z: best.worldA.z },
            b: { x: best.worldB.x, y: best.worldB.y, z: best.worldB.z },
          },
          distance: best.camDist,
        };
        if (!others) return picked;
        others.push(picked);
      }
    }

    // 3) Face / Body pick via raycast
    if (allowFace) {
      const meshes = visibleMeshes;
      if (meshes.length === 0) return null;
      raycaster.setFromCamera(toNDC(x, y), camera);
      for (const h of raycaster.intersectObjects(meshes, false)) {
        if (this.isClipped(h.point)) continue;
        const picked = this.componentFace(h, filter === "body");
        if (!picked) continue;
        if (!others) return picked;
        others.push(picked);
      }
    }
    return null;
  }

  private componentFace(h: THREE.Intersection, bodyOnly: boolean): AssemblyPickResult | null {
    if (!h.face) return null;
    const compId = h.object.userData?.componentId as string | undefined;
    const bodyId = h.object.userData?.bodyId as string | undefined;
    const entry = compId ? this.components.get(compId) : undefined;
    const body = entry?.bodies.find((b) => b.mesh === h.object || b.id === bodyId);
    if (!entry || !body) return null;

    const triIdx = h.faceIndex ?? -1;
    const faceIdx = triIdx >= 0 && triIdx < body.triToFace.length ? body.triToFace[triIdx]! : -1;
    const fg = faceIdx >= 0 ? body.faceGroups[faceIdx] : undefined;

    // Compute inverse pose to transform world hit point into component local space
    const invMat = entry.group.matrixWorld.clone().invert();
    const hitLocalVec = h.point.clone().applyMatrix4(invMat);

    let localPoint: Vec3;
    let localNormal: Vec3;
    let localAxis: Vec3 | undefined;
    let radius: number | undefined;
    let worldNormalVec: THREE.Vector3;

    const isCyl = fg && (fg.surfaceKind === "cylinder" || fg.surfaceKind === "cone");

    if (fg && isCyl) {
      // Cylindrical / conical face: fg.origin lies on the axis, fg.normal is axis direction
      localPoint = { x: fg.origin.x, y: fg.origin.y, z: fg.origin.z };
      const ax = unitVec3({ x: fg.normal.x, y: fg.normal.y, z: fg.normal.z }, { x: 0, y: 0, z: 1 });
      localAxis = ax;
      localNormal = ax;
      radius = fg.radius > 0 ? fg.radius : hitLocalVec.clone().sub(fg.origin).cross(fg.normal).length();
      worldNormalVec = h.face.normal.clone().transformDirection(h.object.matrixWorld).normalize();
    } else if (fg) {
      localPoint = { x: fg.origin.x, y: fg.origin.y, z: fg.origin.z };
      localNormal = unitVec3({ x: fg.normal.x, y: fg.normal.y, z: fg.normal.z });
      radius = fg.radius > 0 ? fg.radius : undefined;
      worldNormalVec = fg.normal.clone().applyQuaternion(entry.group.quaternion).normalize();
    } else {
      localPoint = { x: hitLocalVec.x, y: hitLocalVec.y, z: hitLocalVec.z };
      const nLocal = h.face.normal.clone().normalize();
      localNormal = { x: nLocal.x, y: nLocal.y, z: nLocal.z };
      worldNormalVec = nLocal.clone().applyQuaternion(entry.group.quaternion).normalize();
    }

    const worldPt: Vec3 = { x: h.point.x, y: h.point.y, z: h.point.z };
    const worldN: Vec3 = { x: worldNormalVec.x, y: worldNormalVec.y, z: worldNormalVec.z };
    const tid = fg?.topoId;

    return {
      kind: bodyOnly ? "component" : "face",
      id: tid ? `${entry.id}:${tid}` : `${entry.id}:${body.id}:f${fg?.faceId ?? 0}`,
      componentId: entry.id,
      componentName: entry.comp.name,
      bodyId: body.id,
      faceId: fg?.faceId,
      topoId: tid,
      refKind: "face",
      point: worldPt,
      normal: worldN,
      localPoint,
      localNormal,
      localAxis,
      radius,
      faceRef: {
        topoId: tid,
        surfaceKind: fg?.surfaceKind === "cylinder" || fg?.surfaceKind === "cone" ? fg.surfaceKind : undefined,
        point: worldPt,
        normal: worldN,
      },
      distance: h.distance,
    };
  }

  faceTarget(componentId: string, bodyId: string) {
    return this.components.get(componentId)?.bodies.find(b => b.id === bodyId);
  }

  /** Returns world-transformed face triangle positions for a selected component face. */
  getFaceWorldPositions(componentId: string, bodyId?: string, faceId?: number, topoId?: string): Float32Array | null {
    const entry = this.components.get(componentId);
    if (!entry || entry.comp.suppressed || entry.comp.hidden) return null;
    entry.group.updateMatrixWorld(true);
    for (const b of entry.bodies) {
      if (bodyId && b.id !== bodyId) continue;
      let fg: BuiltLocalFaceGroup | undefined;
      if (topoId) fg = b.faceGroups.find((f) => f.topoId === topoId);
      if (!fg && faceId !== undefined) fg = b.faceGroups.find((f) => f.faceId === faceId);
      if (!fg) continue;
      const span = fg.regionPositions ?? fg.positions;
      if (span.length < 9) continue;
      const out = new Float32Array(span.length);
      const tmp = new THREE.Vector3();
      for (let i = 0; i + 2 < span.length; i += 3) {
        tmp.set(span[i]!, span[i + 1]!, span[i + 2]!).applyMatrix4(entry.group.matrixWorld);
        out[i] = tmp.x;
        out[i + 1] = tmp.y;
        out[i + 2] = tmp.z;
      }
      return out;
    }
    return null;
  }

  /** Returns world-transformed edge segments for a selected component edge topoId. */
  getEdgeWorldSegments(componentId: string, topoId?: string, bodyId?: string): number[] {
    if (!topoId) return [];
    const entry = this.components.get(componentId);
    if (!entry || entry.comp.suppressed || entry.comp.hidden) return [];
    entry.group.updateMatrixWorld(true);
    const out: number[] = [];
    const va = new THREE.Vector3();
    const vb = new THREE.Vector3();
    for (const b of entry.bodies) {
      if (bodyId && b.id !== bodyId) continue;
      for (const s of b.edgeSegments) {
        if (s.topoId !== topoId) continue;
        va.set(s.a.x, s.a.y, s.a.z).applyMatrix4(entry.group.matrixWorld);
        vb.set(s.b.x, s.b.y, s.b.z).applyMatrix4(entry.group.matrixWorld);
        out.push(va.x, va.y, va.z, vb.x, vb.y, vb.z);
      }
    }
    return out;
  }

  clearComponents() {
    this.pickIndex = undefined;
    this.displayedLeaves = 0;
    this.travelComponent = null;
    this.batches.update(new Map());
    for (const entry of this.components.values()) {
      disposeComponent(entry);
    }
    this.components.clear();
    this.study = undefined;
    this.transmissionGuides.update();
    this.componentsGroup.clear();
    this.componentsGroup.add(this.batches.root);
    this.updateInterference(undefined);
    if (this.activeSection) this.setAssemblySection(null);
    this.selectedCompIds.clear();
  }

  dispose() {
    this.clearComponents();
    this.batches.dispose();
    disposeObject3D(this.interferenceGroup);
    this.interferenceGroup.clear();
    this.interferencePairs = [];
    disposeObject3D(this.sectionGroup);
    this.sectionGroup.clear();
    disposeObject3D(this.triadGroup);
    this.triadGroup.clear();
    this.triadAxes = [];
  }
}
