import * as THREE from "three";
import { boundaryVertices } from "./selection_topology";
import { LineSegments2 } from "three/examples/jsm/lines/LineSegments2.js";
import { LineSegmentsGeometry } from "three/examples/jsm/lines/LineSegmentsGeometry.js";
import { LineMaterial } from "three/examples/jsm/lines/LineMaterial.js";
import type {
  AssemblySectionViewResult,
  AssemblyView,
  BodyView,
  ComponentView,
  EdgeGroupView,
  EdgeRef,
  FaceGroupView,
  FaceRef,
  InterferenceView,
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
  worldFacePositions?: Float32Array;
  worldEdgeSegments?: number[];
}

export interface ExplodeTriadHit {
  axis: "x" | "y" | "z";
  dir: Vec3;
}

interface BuiltLocalFaceGroup {
  faceId: number;
  topoId?: string;
  surfaceKind?: string;
  normal: THREE.Vector3;
  origin: THREE.Vector3;
  center: THREE.Vector3;
  radius: number;
  planar: boolean;
  positions: Float32Array;
}

interface BuiltLocalEdgeSeg {
  a: Vec3;
  b: Vec3;
  topoId?: string;
  edgeGroup?: EdgeGroupView;
}

interface BuiltCompBody {
  id: string;
  mesh: THREE.Mesh;
  sharpEdges: LineSegments2 | null;
  hiddenEdges: THREE.LineSegments | null;
  faceGroups: BuiltLocalFaceGroup[];
  triToFace: Int32Array;
  edgeSegments: BuiltLocalEdgeSeg[];
  vertices: Vec3[];
  localBox: THREE.Box3;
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

function segClosest2D(p: { x: number; y: number }, a: { x: number; y: number }, b: { x: number; y: number }) {
  const dx = b.x - a.x;
  const dy = b.y - a.y;
  const len = dx * dx + dy * dy;
  if (len < 1e-9) return { d: Math.hypot(p.x - a.x, p.y - a.y), t: 0, cx: a.x, cy: a.y };
  const t = clampVal(((p.x - a.x) * dx + (p.y - a.y) * dy) / len, 0, 1);
  const cx = a.x + t * dx;
  const cy = a.y + t * dy;
  return { d: Math.hypot(p.x - cx, p.y - cy), t, cx, cy };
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

function buildLocalBodyTopology(b: BodyView) {
  const pos = b.positions ?? [];
  const rawNormals = b.normals ?? [];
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

  const vertKey = (x: number, y: number, z: number) =>
    `${Math.round(x * 1e4)},${Math.round(y * 1e4)},${Math.round(z * 1e4)}`;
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
      if (!rec) {
        rec = { a: lo, b: hi, tris: [] };
        edgeMap.set(ek, rec);
      }
      rec.tris.push(t);
    }
  }

  const triNeighbors: number[][] = Array.from({ length: triCount }, () => []);
  const cosSmooth = Math.cos((22 * Math.PI) / 180);
  const sharpPositions: number[] = [];
  const edgeSegments: BuiltLocalEdgeSeg[] = [];

  for (const rec of edgeMap.values()) {
    const va = uniqueVerts[rec.a]!;
    const vb = uniqueVerts[rec.b]!;
    if (rec.tris.length >= 2) {
      const t0 = rec.tris[0]!, t1 = rec.tris[1]!;
      const n0 = triNormals[t0]!, n1 = triNormals[t1]!;
      if (n0.dot(n1) >= cosSmooth) {
        triNeighbors[t0]!.push(t1);
        triNeighbors[t1]!.push(t0);
      } else {
        sharpPositions.push(va.x, va.y, va.z, vb.x, vb.y, vb.z);
        edgeSegments.push({ a: va, b: vb });
      }
    } else {
      sharpPositions.push(va.x, va.y, va.z, vb.x, vb.y, vb.z);
      edgeSegments.push({ a: va, b: vb });
    }
  }

  const triToFace = new Int32Array(triCount).fill(-1);
  const faceGroups: BuiltLocalFaceGroup[] = [];

  if (b.faceGroups && b.faceGroups.length > 0) {
    for (let fi = 0; fi < b.faceGroups.length; fi++) {
      const kfg: FaceGroupView = b.faceGroups[fi]!;
      const fPos = new Float32Array(kfg.triCount * 9);
      let actualTris = 0;
      for (let k = 0; k < kfg.triCount; k++) {
        const t = kfg.triStart + k;
        if (t >= triCount) break;
        triToFace[t] = fi;
        const sIdx = t * 9;
        for (let m = 0; m < 9; m++) fPos[k * 9 + m] = pos[sIdx + m]!;
        actualTris++;
      }
      const nVec = new THREE.Vector3(kfg.normal.x, kfg.normal.y, kfg.normal.z);
      if (nVec.lengthSq() > 1e-12) nVec.normalize();
      else nVec.set(0, 1, 0);
      const origPos = kfg.origin ?? kfg.center ?? { x: 0, y: 0, z: 0 };
      const cenPos = kfg.center ?? kfg.origin ?? { x: 0, y: 0, z: 0 };
      faceGroups.push({
        faceId: kfg.faceId ?? fi,
        topoId: kfg.topoId,
        surfaceKind: kfg.surfaceKind,
        normal: nVec,
        origin: new THREE.Vector3(origPos.x, origPos.y, origPos.z),
        center: new THREE.Vector3(cenPos.x, cenPos.y, cenPos.z),
        radius: kfg.radius ?? 0,
        planar: kfg.planar,
        positions: actualTris === kfg.triCount ? fPos : fPos.slice(0, actualTris * 9),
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
      const center = totalArea > 1e-12
        ? sumC.divideScalar(totalArea)
        : new THREE.Vector3(pos[t * 9]!, pos[t * 9 + 1]!, pos[t * 9 + 2]!);
      const normal = sumN.lengthSq() > 1e-18 ? sumN.normalize() : triNormals[t]!.clone();
      faceGroups.push({
        faceId: fid,
        normal,
        origin: center.clone(),
        center,
        radius: 0,
        planar: true,
        positions: fPos,
      });
    }
  }

  // Smooth normals within each face group
  let smoothNormals: number[];
  if (rawNormals.length === pos.length) {
    smoothNormals = rawNormals;
  } else {
    smoothNormals = new Array(pos.length);
    const accum = new Map<string, THREE.Vector3>();
    for (let t = 0; t < triCount; t++) {
      const fid = triToFace[t]!;
      const n = triNormals[t]!;
      for (let k = 0; k < 3; k++) {
        const gk = `${fid}:${triVertIds[t * 3 + k]}`;
        let a = accum.get(gk);
        if (!a) {
          a = new THREE.Vector3();
          accum.set(gk, a);
        }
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

  // Prefer kernel edgeGroups when present so circular/arc edges carry exact Center/Normal/Radius/TopoID
  if (b.edgeGroups && b.edgeGroups.length > 0) {
    const kSharp: number[] = [];
    const kSegs: BuiltLocalEdgeSeg[] = [];
    for (const eg of b.edgeGroups) {
      const tid = eg.topoId;
      if (eg.pts && eg.pts.length >= 2) {
        for (let i = 0; i + 1 < eg.pts.length; i++) {
          const a = eg.pts[i]!;
          const c = eg.pts[i + 1]!;
          kSharp.push(a.x, a.y, a.z, c.x, c.y, c.z);
          kSegs.push({ a, b: c, topoId: tid, edgeGroup: eg });
        }
      } else if (eg.a && eg.b) {
        kSharp.push(eg.a.x, eg.a.y, eg.a.z, eg.b.x, eg.b.y, eg.b.z);
        kSegs.push({ a: eg.a, b: eg.b, topoId: tid, edgeGroup: eg });
      }
    }
    if (kSharp.length >= 6) {
      return { faceGroups, triToFace, sharpPositions: kSharp, edgeSegments: kSegs, vertices: boundaryVertices(b.edgeGroups), smoothNormals };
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

  return { faceGroups, triToFace, sharpPositions, edgeSegments, vertices: uniqueVerts, smoothNormals };
}

export class AssemblyViewportLayer {
  readonly root = new THREE.Group();
  private readonly componentsGroup = new THREE.Group();
  private readonly interferenceGroup = new THREE.Group();
  private readonly sectionGroup = new THREE.Group();
  private readonly triadGroup = new THREE.Group();

  private readonly resolution: THREE.Vector2;
  private components = new Map<string, BuiltComponent>();
  private interferencePairs: BuiltInterferencePair[] = [];
  private lastInterferenceKey = "";
  private selectedCompIds = new Set<string>();
  private highlightedInterferenceIdx: number | null = null;
  private hasInterferenceOverlay = false;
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

  constructor(resolution: THREE.Vector2) {
    this.resolution = resolution;
    this.root.name = "assembly-layer";
    this.root.visible = false;
    this.root.add(this.componentsGroup, this.sectionGroup, this.interferenceGroup, this.triadGroup);
    this.triadGroup.visible = false;
    this.sectionGroup.visible = false;
  }

  setVisible(visible: boolean) {
    this.root.visible = visible;
  }

  isVisible(): boolean {
    return this.root.visible;
  }

  visibleLeafCount(): number {
    let count = 0;
    for (const {comp, group, bodies} of this.components.values()) {
      if (comp.ownerId && group.visible && bodies.length > 0) count++;
    }
    return count;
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

  /**
   * Synchronizes the assembly 3D scene with `AssemblyView`.
   * Fast-path: when `bodiesOmitted` is true, updates ONLY component poses & appearance
   * without rebuilding any BufferGeometry (60fps live drag & explode slider).
   */
  update(
    asm: AssemblyView,
    bodiesOmitted: boolean,
    style: AssemblyDisplayStyle,
    themeHlvFill: string,
    clipPlanes: THREE.Plane[] | null,
  ) {
    this.viewportStyle = style;
    this.themeHlvFill = themeHlvFill;
    this.clipPlanes = clipPlanes;

    const comps = [...asm.components, ...(asm.leaves ?? [])];
    const nextIds = new Set<string>();
    for (const c of comps) nextIds.add(c.id);

    // Remove deleted components
    for (const [id, built] of this.components) {
      if (!nextIds.has(id)) {
        this.componentsGroup.remove(built.group);
        disposeObject3D(built.group);
        this.components.delete(id);
      }
    }

    // Update or build each component
    for (let idx = 0; idx < comps.length; idx++) {
      const comp = comps[idx]!;
      const existing = this.components.get(comp.id);
      const canReuseGeometry = existing !== undefined && bodiesOmitted;

      if (canReuseGeometry && existing) {
        // Fast-path pose & metadata update — zero BufferGeometry allocation!
        existing.comp = comp;
        existing.baseColor = comp.color?.trim() || COMP_PALETTE[existing.paletteIndex % COMP_PALETTE.length]!;
        this.applyPoseToGroup(existing.group, comp.displayPose ?? comp.pose);
      } else {
        if (existing) {
          this.componentsGroup.remove(existing.group);
          disposeObject3D(existing.group);
        }
        const built = this.buildComponent(comp, idx);
        this.components.set(comp.id, built);
        this.componentsGroup.add(built.group);
      }
    }

    this.updateInterference(asm.interference);
    this.applyAppearanceAndStyle();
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

  private buildComponent(comp: ComponentView, fallbackIdx: number): BuiltComponent {
    const group = new THREE.Group();
    group.name = `comp:${comp.id}`;
    group.userData = { componentId: comp.id, componentName: comp.name };
    const paletteIndex = fallbackIdx >= 0 ? fallbackIdx : hashString(comp.partName || comp.id);
    const baseColor = comp.color?.trim() || COMP_PALETTE[paletteIndex % COMP_PALETTE.length]!;

    const bodies: BuiltCompBody[] = [];
    for (const b of comp.bodies ?? []) {
      const builtBody = this.buildComponentBody(comp, b, baseColor);
      if (builtBody) {
        bodies.push(builtBody);
        group.add(builtBody.mesh);
        if (builtBody.sharpEdges) group.add(builtBody.sharpEdges);
        if (builtBody.hiddenEdges) group.add(builtBody.hiddenEdges);
      }
    }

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

  private buildComponentBody(comp: ComponentView, b: BodyView, baseColor: string): BuiltCompBody | null {
    if (!b.positions || b.positions.length < 9) return null;
    const topo = buildLocalBodyTopology(b);
    const geo = new THREE.BufferGeometry();
    geo.setAttribute("position", new THREE.Float32BufferAttribute(b.positions, 3));
    geo.setAttribute("normal", new THREE.Float32BufferAttribute(topo.smoothNormals, 3));
    geo.computeBoundingSphere();
    geo.computeBoundingBox();

    const mat = new THREE.MeshStandardMaterial({
      color: b.color || baseColor,
      metalness: 0.22,
      roughness: 0.42,
      flatShading: false,
      side: THREE.DoubleSide,
      polygonOffset: true,
      polygonOffsetFactor: 1,
      polygonOffsetUnits: 1,
    });
    const mesh = new THREE.Mesh(geo, mat);
    mesh.userData = {
      componentId: comp.id,
      componentName: comp.name,
      bodyId: b.id,
    };

    let sharpEdges: LineSegments2 | null = null;
    let hiddenEdges: THREE.LineSegments | null = null;
    if (topo.sharpPositions.length >= 6) {
      const segGeo = new LineSegmentsGeometry();
      segGeo.setPositions(topo.sharpPositions);
      const segMat = new LineMaterial({
        color: "#2c343d",
        linewidth: 1.45,
        transparent: true,
        opacity: 0.92,
        resolution: this.resolution,
      });
      sharpEdges = new LineSegments2(segGeo, segMat);
      sharpEdges.renderOrder = 3;
      sharpEdges.frustumCulled = false;

      const hGeo = new THREE.BufferGeometry();
      hGeo.setAttribute("position", new THREE.Float32BufferAttribute(topo.sharpPositions, 3));
      const hMat = new THREE.LineDashedMaterial({
        color: "#74808c",
        dashSize: 3.5,
        gapSize: 2.5,
        transparent: true,
        opacity: 0.65,
        depthFunc: THREE.GreaterDepth,
        depthWrite: false,
      });
      hiddenEdges = new THREE.LineSegments(hGeo, hMat);
      hiddenEdges.computeLineDistances();
      hiddenEdges.renderOrder = 3;
      hiddenEdges.visible = false;
    }

    const localBox = geo.boundingBox ? geo.boundingBox.clone() : new THREE.Box3();

    return {
      id: b.id,
      mesh,
      sharpEdges,
      hiddenEdges,
      faceGroups: topo.faceGroups,
      triToFace: topo.triToFace,
      edgeSegments: topo.edgeSegments,
      vertices: topo.vertices,
      localBox,
    };
  }

  setStyle(style: AssemblyDisplayStyle, themeHlvFill: string, clipPlanes: THREE.Plane[] | null) {
    this.viewportStyle = style;
    this.themeHlvFill = themeHlvFill;
    this.clipPlanes = clipPlanes;
    this.applyAppearanceAndStyle();
  }

  highlightComponents(compIds: string[]) {
    this.selectedCompIds = new Set(compIds);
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
      entry.group.visible = visible && !this.activeSection;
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
      const ghostNonInterfering = this.hasInterferenceOverlay && !this.isComponentInActiveInterference(comp.id);
      const semiInterfering = this.hasInterferenceOverlay && this.isComponentInActiveInterference(comp.id);

      for (const b of entry.bodies) {
        const mat = b.mesh.material as THREE.MeshStandardMaterial;
        b.mesh.visible = style !== "wire";

        if (style === "hlv" || style === "hidden") {
          mat.color.set(isSelected ? "#d6e6ff" : this.themeHlvFill);
          mat.emissive.set(isSelected ? COLOR_SELECT_EMISSIVE : this.themeHlvFill);
          mat.emissiveIntensity = isSelected ? 0.25 : 0.72;
          mat.metalness = 0;
          mat.roughness = 1;
          mat.transparent = ghostNonInterfering || comp.transparent;
          mat.opacity = ghostNonInterfering ? 0.22 : comp.transparent ? 0.35 : 1;
          mat.depthWrite = !mat.transparent;
        } else {
          mat.color.set(entry.baseColor);
          if (isSelected) {
            mat.color.lerp(new THREE.Color(COLOR_SELECT), 0.34);
            mat.emissive.set(COLOR_SELECT_EMISSIVE);
            mat.emissiveIntensity = 0.26;
          } else {
            mat.emissive.set("#000000");
            mat.emissiveIntensity = 0;
          }
          mat.metalness = 0.22;
          mat.roughness = 0.42;

          let opacity = 1;
          if (ghostNonInterfering) {
            opacity = 0.2;
          } else if (comp.transparent) {
            opacity = 0.35;
          } else if (semiInterfering) {
            opacity = 0.58;
          }
          mat.transparent = opacity < 0.99;
          mat.opacity = opacity;
          mat.depthWrite = !mat.transparent;
        }

        const wasClipped = !!mat.clippingPlanes;
        mat.clippingPlanes = clipPlanes;
        if (wasClipped !== !!clipPlanes) mat.needsUpdate = true;

        if (b.sharpEdges) {
          const eMat = b.sharpEdges.material;
          const eWasClipped = !!eMat.clippingPlanes;
          b.sharpEdges.visible = style !== "shaded";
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
  }

  // ---- Assembly Section View ----

  setAssemblySection(result: AssemblySectionViewResult | null) {
    this.activeSection = result;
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
    let any = false;
    for (const entry of this.components.values()) {
      if (entry.comp.suppressed || entry.comp.hidden) continue;
      entry.group.updateMatrixWorld(true);
      for (const b of entry.bodies) {
        if (b.localBox.isEmpty()) continue;
        const wb = b.localBox.clone().applyMatrix4(entry.group.matrixWorld);
        outBox.union(wb);
        any = true;
      }
    }
    return any;
  }

  // ---- Picking (Faces / Cylindrical Axes / Edges / Vertices) ----

  private getVisibleComponentMeshes(): THREE.Mesh[] {
    const meshes: THREE.Mesh[] = [];
    for (const entry of this.components.values()) {
      if (entry.comp.suppressed || entry.comp.hidden || !entry.group.visible) continue;
      for (const b of entry.bodies) {
        if (b.mesh.visible) meshes.push(b.mesh);
      }
    }
    return meshes;
  }

  private isWorldPointVisible(
    sx: number,
    sy: number,
    worldPos: THREE.Vector3,
    camera: THREE.Camera,
    toNDC: (x: number, y: number) => THREE.Vector2,
    raycaster: THREE.Raycaster,
    cameraDistance: number,
    visibleMeshes?: THREE.Mesh[],
  ): boolean {
    const camDist = camera.position.distanceTo(worldPos);
    const meshes = visibleMeshes ?? this.getVisibleComponentMeshes();
    if (meshes.length === 0) return true;
    raycaster.setFromCamera(toNDC(sx, sy), camera);
    const hits = raycaster.intersectObjects(meshes, false);
    if (hits.length === 0) return true;
    const tol = Math.max(0.6, cameraDistance * 0.004);
    return camDist <= hits[0]!.distance + tol;
  }

  private readonly pickScratchA = new THREE.Vector3();
  private readonly pickScratchB = new THREE.Vector3();
  private readonly pickScratchPt = new THREE.Vector3();

  /**
   * Raycasts assembly components (vertices -> edges -> faces) and returns both world-space
   * pick data and exact local-space MateRef fields (localPoint, localNormal, localAxis, radius).
   */
  pickComponent(
    x: number,
    y: number,
    filter: "all" | "face" | "edge" | "vertex" | "body" | "plane" | "sketch",
    camera: THREE.Camera,
    cameraDistance: number,
    toNDC: (x: number, y: number) => THREE.Vector2,
    project: (p: THREE.Vector3) => { x: number; y: number; behind: boolean; ndcZ: number },
    raycaster: THREE.Raycaster,
    preferMateAxis = false,
  ): AssemblyPickResult | null {
    if (!this.root.visible || this.components.size === 0) return null;

    const opaque = this.viewportStyle === "shadedEdges" || this.viewportStyle === "shaded" || this.viewportStyle === "hlv";
    // A narrow bore can put every tessellation vertex within the usual snap
    // radius. Match a visible cylindrical surface first for axial mates.
    if (preferMateAxis && filter === "all") {
      const surface = this.pickComponent(x, y, "face", camera, cameraDistance, toNDC, project, raycaster);
      if (surface?.localAxis && surface.radius) return surface;
    }
    const allowVertex = (filter === "all" && !preferMateAxis) || filter === "vertex";
    const allowEdge = filter === "all" || filter === "edge";
    const allowFace = filter === "all" || filter === "face" || filter === "body";

    const activeEntries: BuiltComponent[] = [];
    for (const entry of this.components.values()) {
      if (entry.comp.suppressed || entry.comp.hidden || !entry.group.visible) continue;
      entry.group.updateMatrixWorld(true);
      activeEntries.push(entry);
    }
    const visibleMeshes = opaque || allowFace ? this.getVisibleComponentMeshes() : [];

    // 1) Vertex pick
    if (allowVertex) {
      const tol = filter === "vertex" ? 11 : 7;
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
          for (let vi = 0; vi < b.vertices.length; vi++) {
            const lv = b.vertices[vi]!;
            const wv = this.pickScratchA.set(lv.x, lv.y, lv.z).applyMatrix4(mw);
            const sp = project(wv);
            if (sp.behind) continue;
            const d = Math.hypot(sp.x - x, sp.y - y);
            if (d >= tol) continue;
            vCands.push({ entry, body: b, vi, localV: lv, wx: wv.x, wy: wv.y, wz: wv.z, px: sp.x, py: sp.y, d });
          }
        }
      }
      vCands.sort((a, b) => a.d - b.d);
      for (const cand of vCands) {
        const wv = this.pickScratchPt.set(cand.wx, cand.wy, cand.wz);
        if (opaque && !this.isWorldPointVisible(cand.px, cand.py, wv, camera, toNDC, raycaster, cameraDistance, visibleMeshes)) continue;
        const wp = { x: cand.wx, y: cand.wy, z: cand.wz };
        return {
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
      }
    }

    // 2) Edge pick (supports straight edges AND circular/arc edges with localAxis & radius!)
    if (allowEdge) {
      const tol = filter === "edge" ? 11 : 8;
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
          for (let si = 0; si < b.edgeSegments.length; si++) {
            const seg = b.edgeSegments[si]!;
            const wa = this.pickScratchA.set(seg.a.x, seg.a.y, seg.a.z).applyMatrix4(mw);
            const pa = project(wa);
            const wb = this.pickScratchB.set(seg.b.x, seg.b.y, seg.b.z).applyMatrix4(mw);
            const pb = project(wb);
            if (pa.behind && pb.behind) continue;
            const res = segClosest2D({ x, y }, pa, pb);
            if (res.d >= tol) continue;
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
          }
        }
      }
      eCands.sort((a, b) => a.d - b.d);

      let best: {
        entry: BuiltComponent;
        body: BuiltCompBody;
        segIdx: number;
        seg: BuiltLocalEdgeSeg;
        worldA: THREE.Vector3;
        worldB: THREE.Vector3;
        hitWorld: THREE.Vector3;
        hitLocal: Vec3;
        d: number;
        camDist: number;
      } | null = null;

      for (const cand of eCands) {
        const hitWorld = this.pickScratchPt.set(cand.hx, cand.hy, cand.hz);
        if (opaque && !this.isWorldPointVisible(cand.px, cand.py, hitWorld, camera, toNDC, raycaster, cameraDistance, visibleMeshes)) continue;
        const seg = cand.seg;
        best = {
          entry: cand.entry,
          body: cand.body,
          segIdx: cand.segIdx,
          seg,
          worldA: new THREE.Vector3(cand.ax, cand.ay, cand.az),
          worldB: new THREE.Vector3(cand.bx, cand.by, cand.bz),
          hitWorld: hitWorld.clone(),
          hitLocal: {
            x: seg.a.x + (seg.b.x - seg.a.x) * cand.t,
            y: seg.a.y + (seg.b.y - seg.a.y) * cand.t,
            z: seg.a.z + (seg.b.z - seg.a.z) * cand.t,
          },
          d: cand.d,
          camDist: camera.position.distanceTo(hitWorld),
        };
        break;
      }

      if (best) {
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

        // Gather all world segments of matching topoId for clean edge hover highlight
        const worldEdgeSegments: number[] = [];
        if (tid) {
          for (const s of best.body.edgeSegments) {
            if (s.topoId !== tid) continue;
            const wa = new THREE.Vector3(s.a.x, s.a.y, s.a.z).applyMatrix4(best.entry.group.matrixWorld);
            const wb = new THREE.Vector3(s.b.x, s.b.y, s.b.z).applyMatrix4(best.entry.group.matrixWorld);
            worldEdgeSegments.push(wa.x, wa.y, wa.z, wb.x, wb.y, wb.z);
          }
        }
        if (worldEdgeSegments.length < 6) {
          worldEdgeSegments.push(
            best.worldA.x, best.worldA.y, best.worldA.z,
            best.worldB.x, best.worldB.y, best.worldB.z,
          );
        }

        const worldNormal = localNormal
          ? new THREE.Vector3(localNormal.x, localNormal.y, localNormal.z).applyQuaternion(best.entry.group.quaternion).normalize()
          : new THREE.Vector3(0, 1, 0);

        return {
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
          worldEdgeSegments,
        };
      }
    }

    // 3) Face / Body pick via raycast
    if (allowFace) {
      const meshes = visibleMeshes;
      if (meshes.length === 0) return null;
      raycaster.setFromCamera(toNDC(x, y), camera);
      const hits = raycaster.intersectObjects(meshes, false);
      const h = hits[0];
      if (!h || !h.face) return null;

      const compId = h.object.userData?.componentId as string | undefined;
      const bodyId = h.object.userData?.bodyId as string | undefined;
      const entry = compId ? this.components.get(compId) : undefined;
      const body = entry?.bodies.find((b) => b.mesh === h.object || b.id === bodyId);
      if (!entry || !body) return null;

      entry.group.updateMatrixWorld(true);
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

      // Transform matched FaceGroup triangles to world space for Viewport hover/selection highlight
      let worldFacePositions: Float32Array | undefined;
      if (fg && fg.positions.length >= 9) {
        worldFacePositions = new Float32Array(fg.positions.length);
        const tmp = new THREE.Vector3();
        for (let i = 0; i + 2 < fg.positions.length; i += 3) {
          tmp.set(fg.positions[i]!, fg.positions[i + 1]!, fg.positions[i + 2]!).applyMatrix4(entry.group.matrixWorld);
          worldFacePositions[i] = tmp.x;
          worldFacePositions[i + 1] = tmp.y;
          worldFacePositions[i + 2] = tmp.z;
        }
      }

      const worldPt: Vec3 = { x: h.point.x, y: h.point.y, z: h.point.z };
      const worldN: Vec3 = { x: worldNormalVec.x, y: worldNormalVec.y, z: worldNormalVec.z };
      const tid = fg?.topoId;

      return {
        kind: filter === "body" ? "component" : "face",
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
        worldFacePositions,
      };
    }

    return null;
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
      if (!fg || fg.positions.length < 9) continue;
      const out = new Float32Array(fg.positions.length);
      const tmp = new THREE.Vector3();
      for (let i = 0; i + 2 < fg.positions.length; i += 3) {
        tmp.set(fg.positions[i]!, fg.positions[i + 1]!, fg.positions[i + 2]!).applyMatrix4(entry.group.matrixWorld);
        out[i] = tmp.x;
        out[i + 1] = tmp.y;
        out[i + 2] = tmp.z;
      }
      return out;
    }
    return null;
  }

  /** Returns world-transformed edge segments for a selected component edge topoId. */
  getEdgeWorldSegments(componentId: string, topoId?: string): number[] {
    if (!topoId) return [];
    const entry = this.components.get(componentId);
    if (!entry || entry.comp.suppressed || entry.comp.hidden) return [];
    entry.group.updateMatrixWorld(true);
    const out: number[] = [];
    const va = new THREE.Vector3();
    const vb = new THREE.Vector3();
    for (const b of entry.bodies) {
      for (const s of b.edgeSegments) {
        if (s.topoId !== topoId) continue;
        va.set(s.a.x, s.a.y, s.a.z).applyMatrix4(entry.group.matrixWorld);
        vb.set(s.b.x, s.b.y, s.b.z).applyMatrix4(entry.group.matrixWorld);
        out.push(va.x, va.y, va.z, vb.x, vb.y, vb.z);
      }
    }
    return out;
  }

  dispose() {
    for (const entry of this.components.values()) {
      disposeObject3D(entry.group);
    }
    this.components.clear();
    this.componentsGroup.clear();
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
