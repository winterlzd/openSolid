import type {
  SketchView,
  Entity,
  Constraint,
  Snapshot,
  Vec2,
  Vec3,
  EdgeRef,
  FaceRef,
  BodyView,
  FeatureInput,
} from "./mygo";

// Go returns pointer slices, so the generated client types elements as
// nullable. The kernel never emits nil elements; these helpers narrow them
// once, for the whole page.
export function entitiesOf(sk: SketchView | null | undefined): Entity[] {
  return (sk?.entities ?? []).filter((e): e is Entity => e != null);
}

export function constraintsOf(sk: SketchView | null | undefined): Constraint[] {
  return (sk?.constraints ?? []).filter((c): c is Constraint => c != null);
}

export function sketchOf(snap: Snapshot | null | undefined): SketchView | null {
  return snap?.sketch ?? null;
}

export function defaultStandardPlanesVisible(snap: Snapshot): boolean {
  // Assembly bodies live under their occurrences, including on pose-only updates.
  if (snap.assembly) return !snap.assembly.components?.length && !snap.assembly.leaves?.length;
  return !snap.sketch && !snap.sketch3d && !snap.sketches?.length && !snap.sketches3d?.length &&
    !snap.features?.length && !snap.bodies?.length;
}

// ---- Wave 2 Shared Cross-Layer Contracts -----------------------------------

export type UnitSystem = "mm" | "cm" | "m" | "in";

export type DisplayStyle = "shadedEdges" | "shaded" | "hlv" | "hidden" | "wire";

export type StandardViewName =
  | "front"
  | "back"
  | "left"
  | "right"
  | "top"
  | "bottom"
  | "iso"
  | "dimetric"
  | "trimetric"
  | "normalTo";

export type ScenePreset = "studio" | "plain" | "dark" | "blueprint";

export type SketchStatus = "under" | "fully" | "over" | "conflict";

export type SketchEntityStatus = "underdefined" | "fullydefined" | "overdefined" | "conflicting";

export type SelectionKind =
  | "part"
  | "plane"
  | "refPlane"
  | "refAxis"
  | "origin"
  | "sketch"
  | "feature"
  | "body"
  | "face"
  | "edge"
  | "vertex"
  | "sketchEntity"
  | "sketchPoint"
  | "dimension"
  | "relation"
  | "component"
  | "mate"
  | "drawingView"
  | "bom"
  | "balloon";

export type SelectionFilter = "all" | "face" | "edge" | "vertex" | "body" | "plane";

export interface SelectionItem {
  kind: SelectionKind;
  id: string;
  label: string;
  treeKey?: string;
  sketchId?: string;
  entityId?: string;
  pointIndex?: number;
  bodyId?: string;
  faceId?: number;
  topoId?: string;
  faceRef?: FaceRef;
  edgeRef?: EdgeRef;
  vertex?: Vec3;
  planeName?: string;
  featureId?: string;
  componentId?: string;
  componentName?: string;
  localPoint?: Vec3;
  localNormal?: Vec3;
  localAxis?: Vec3;
  radius?: number;
  refKind?: "face" | "edge" | "axis" | "vertex" | "plane" | "origin";
}

export type ActiveSelectionSlot =
  | "sketch"
  | "edges"
  | "faces"
  | "path"
  | "second"
  | "axis"
  | "plane"
  | "sourceFeature"
  | "neutralPlane"
  | "draftFaces";

export type InteractionMode =
  | { kind: "idle" }
  | { kind: "pickSketchPlane" }
  | { kind: "sketch"; sketchId: string; tool: string }
  | { kind: "featurePM"; featureKind: string; editFeatureId?: string; activeSlot: ActiveSelectionSlot };

export interface FaceGroup {
  faceId: number;
  topoId?: string;
  featureId?: string;
  surfaceKind?: string;
  normal: Vec3;
  center: Vec3;
  origin?: Vec3;
  radius?: number;
  area?: number;
  triStart: number;
  triCount: number;
  planar?: boolean;
}

export interface EdgeGroup {
  edgeId: number;
  topoId?: string;
  featureId?: string;
  curveKind?: string;
  a: Vec3;
  b: Vec3;
  pts?: Vec3[];
  center?: Vec3;
  normal?: Vec3;
  radius?: number;
  length?: number;
  convex?: boolean;
  closed?: boolean;
}

export interface RefPlaneView {
  id: string;
  name: string;
  origin: Vec3;
  xdir: Vec3;
  ydir: Vec3;
}

export interface RefAxisView {
  id: string;
  name: string;
  origin: Vec3;
  dir: Vec3;
}

export interface FeatureDetail {
  id: string;
  params: FeatureInput;
  parents?: string[];
  children?: string[];
  bodyIds?: string[];
}

export interface VisibilityState {
  planes: boolean;
  origin: boolean;
  sketches: boolean;
  dimensions: boolean;
  relations: boolean;
  axes: boolean;
}

export interface SectionPlaneSpec {
  enabled: boolean;
  normal: Vec3;
  offset: number;
  flipped: boolean;
}

export interface BodyAppearance {
  color: string;
  opacity: number;
  style?: DisplayStyle;
}

export interface FeaturePreviewMesh {
  bodies: BodyView[];
  op?: "boss" | "cut" | string;
  error?: string;
  warnings?: string[];
}

export interface MeasureRef {
  kind: SelectionKind;
  id?: string;
  point?: Vec3;
  normal?: Vec3;
  edge?: EdgeRef;
  face?: FaceRef;
}

export interface MeasureResult {
  kind: string;
  distance?: number;
  dx?: number;
  dy?: number;
  dz?: number;
  angle?: number;
  area?: number;
  length?: number;
  radius?: number;
  center?: Vec3;
  label: string;
}

export interface InertiaTensor {
  ixx: number;
  iyy: number;
  izz: number;
  ixy: number;
  ixz: number;
  iyz: number;
}

export interface MassResult {
  volume: number;
  area: number;
  centerOfMass: Vec3;
  boundsMin: Vec3;
  boundsMax: Vec3;
  density: number;
  mass: number;
  inertiaCom?: InertiaTensor;
  inertiaOrigin?: InertiaTensor;
}

export interface SectionViewResult {
  bodies: BodyView[];
  capPositions: number[];
  capNormal: Vec3;
  sectionArea: number;
}

export interface DimensionValueRequest {
  kind: string;
  label: string;
  initial: number;
  unit: string;
  screenX: number;
  screenY: number;
  canFlip?: boolean;
}

export interface BreadcrumbItem {
  kind: SelectionKind;
  id: string;
  label: string;
  treeKey?: string;
}

export interface ContextMenuItem {
  id: string;
  label: string;
  icon?: string;
  shortcut?: string;
  disabled?: boolean;
  separator?: boolean;
  danger?: boolean;
  checked?: boolean;
}

export interface ContextMenuRequest {
  x: number;
  y: number;
  target: SelectionItem | null;
  items: ContextMenuItem[];
}

export interface ViewportPick {
  kind: SelectionKind;
  id: string;
  label: string;
  point: Vec3;
  normal?: Vec3;
  bodyId?: string;
  faceId?: number;
  topoId?: string;
  edgeRef?: EdgeRef;
  faceRef?: FaceRef;
  planeName?: string;
  sketchId?: string;
  entityId?: string;
  pointIndex?: number;
  componentId?: string;
  componentName?: string;
  localPoint?: Vec3;
  localNormal?: Vec3;
  localAxis?: Vec3;
  radius?: number;
  refKind?: "face" | "edge" | "axis" | "vertex" | "plane" | "origin";
}

export interface ViewportCallbacks {
  onSelectionChange?(items: SelectionItem[]): void;
  onHoverChange?(hit: ViewportPick | null): void;
  onContextClick?(hit: ViewportPick | null, clientX: number, clientY: number): void;
  onBoxSelect?(items: SelectionItem[], crossing: boolean): void;
  onGestureDrag?(direction: "up" | "down" | "left" | "right"): void;
  onLabelSelect?(id: string, clientX: number, clientY: number): void;
  onInlineDimOpen?(dimId: string | null, screenPos: Vec2, value: number, commitFn: (v: number) => void): void;
  onFeatureHandleDrag?(patch: Partial<FeatureInput>, committed: boolean): void;
  onViewChange?(name: string, canPrev: boolean): void;
  onCursor?(world: Vec3 | null, sketch: Vec2 | null, snapHint?: string): void;
}
