import type {
  Snapshot, SketchView, Constraint, Entity, FeatureSummary, EdgeRef, FaceRef, Vec2,
  RefPlaneView, RefAxisView, RefPointView, RefCSYSView, FeatureDetail, HoleStandardSpec, ProfileReport, ProfileIssue,
} from "./mygo";
import { entitiesOf, constraintsOf } from "./doc";
import { SHEET_METAL_COMMAND_GROUPS, SHEET_METAL_ICONS, sheetMetalFeatureIcon } from "./ui_sheetmetal"; // Sheet Metal
import { WELDMENT_COMMAND_GROUPS, WELDMENT_ICONS, weldmentFeatureIcon } from "./ui_weldment"; // W3-A: Weldments
// W2-B: advanced part feature & curve/material UI helpers
import {
  PART_ADV_ICONS,
  partAdvFeatureIcon,
  partAdvFeatureLabel,
  renderPartAdvFeatureFields,
  type PartAdvDraftFields,
} from "./ui_part_adv";

export type { RefPlaneView, RefAxisView, RefPointView, RefCSYSView };

export type Tab =
  | "features"
  | "sketch"
  | "evaluate"
  | "dimxpert"
  | "surfaces"
  | "sheetMetal" // Sheet Metal
  | "weldments" // W3-A: Weldments
  | "view"
  | "assembly"
  | "drawingLayout"
  | "annotation"
  | "sheetFormat";
export type ManagerTab = "tree" | "props" | "config" | "dimxpert" | "display";
export type TaskPaneTab = "library" | "explorer" | "views" | "appearances" | "properties" | "help";
export type UnitSystem = "MMGS" | "CGS" | "MKS" | "IPS";
export type DisplayStyle = "shadedEdges" | "shaded" | "hlv" | "hidden" | "wire";
export type ScenePreset = "studio" | "plain" | "dark" | "blueprint";

export interface VisibilityFlags {
  planes: boolean;
  sketches: boolean;
  origin: boolean;
  dimensions: boolean;
  relations: boolean;
  axes: boolean;
}

export interface FeatureSummaryEx extends FeatureSummary {
  parents?: string[];
  children?: string[];
  bodyIds?: string[];
  params?: Partial<FeatureDraft>;
}

export type SketchViewEx = SketchView;
export type FeatureDetailEx = FeatureDetail;

export interface SnapshotEx extends Snapshot {
  rollbackAfterId?: string;
}

export interface BreadcrumbItem {
  id: string;
  kind: "part" | "body" | "feature" | "sketch" | "plane" | "face" | "edge" | "vertex" | "assembly" | "component" | "mate" | "drawing" | "view";
  label: string;
  icon?: string;
}

export interface ContextAction {
  id: string;
  label: string;
  icon: string;
  danger?: boolean;
  disabled?: boolean;
}

export interface ContextMenuItem {
  reason?: string;
  id?: string;
  label?: string;
  icon?: string;
  shortcut?: string;
  checked?: boolean;
  danger?: boolean;
  disabled?: boolean;
  separator?: boolean;
}

export interface CommandFlyoutItem {
  id: string;
  label: string;
  icon: string;
  hint?: string;
}

export interface CommandSpec {
  id: string;
  label: string;
  icon: string;
  hint?: string;
  disabled?: boolean;
  reason?: string;
  active?: boolean;
  size?: "large" | "small";
  flyout?: CommandFlyoutItem[];
  keywords?: string;
}

export interface CommandGroupSpec {
  id: string;
  label: string;
  items: (CommandSpec | { stack: CommandSpec[] })[];
}

// ---- Units ----------------------------------------------------------------

const UNIT_SCALE_FROM_MM: Record<UnitSystem, number> = {
  MMGS: 1,
  CGS: 0.1,
  MKS: 0.001,
  IPS: 1 / 25.4,
};

export const UNIT_NAMES: Record<UnitSystem, { label: string; desc: string; len: string }> = {
  MMGS: { label: "MMGS", desc: "毫米、克、秒", len: "mm" },
  CGS: { label: "CGS", desc: "厘米、克、秒", len: "cm" },
  MKS: { label: "MKS", desc: "米、千克、秒", len: "m" },
  IPS: { label: "IPS", desc: "英寸、磅、秒", len: "in" },
};

export function normalizeUnitSystem(u?: string): UnitSystem {
  if (!u) return "MMGS";
  const up = u.toUpperCase();
  if (up === "CM" || up === "CGS") return "CGS";
  if (up === "M" || up === "MKS") return "MKS";
  if (up === "IN" || up === "IPS") return "IPS";
  return "MMGS";
}

export function unitLabel(units: UnitSystem): string {
  return UNIT_NAMES[units].len;
}

export function unitSystemToUnitTag(units: UnitSystem): "mm" | "cm" | "m" | "in" {
  return UNIT_NAMES[units].len as "mm" | "cm" | "m" | "in";
}

export function toUserUnit(mm: number, units: UnitSystem): number {
  const s = UNIT_SCALE_FROM_MM[units];
  return Number((mm * s).toFixed(units === "MKS" ? 4 : units === "IPS" ? 3 : 2));
}

export function fromUserUnit(val: number, units: UnitSystem): number {
  return val / UNIT_SCALE_FROM_MM[units];
}

export function formatUnitValue(mm: number, units: UnitSystem): string {
  return `${toUserUnit(mm, units)} ${unitLabel(units)}`;
}

// ---- Multi-Tone SolidWorks CAD SVG Icons ----------------------------------

const ICON_SVG: Record<string, string> = {
  logo: `<polygon points="12,2 21,7 12,12 3,7" fill="#6ab5f7" stroke="#23558c" stroke-width="1.2" stroke-linejoin="round"/><polygon points="3,7 12,12 12,22 3,17" fill="#2c7ad6" stroke="#183f6b" stroke-width="1.2" stroke-linejoin="round"/><polygon points="21,7 12,12 12,22 21,17" fill="#f0bf42" stroke="#7d5c10" stroke-width="1.2" stroke-linejoin="round"/>`,
  new: `<path d="M6 3h8l4 4v14H6Z" fill="#f4f7fb" stroke="#60758c" stroke-width="1.4" stroke-linejoin="round"/><path d="M14 3v4h4" fill="#d3e0ee" stroke="#60758c" stroke-width="1.2"/><path d="M12 11v6M9 14h6" stroke="#2c84d8" stroke-width="1.7" stroke-linecap="round"/>`,
  open: `<path d="M3 7h6l2 2h10v10H3Z" fill="#f2c95d" stroke="#8c6718" stroke-width="1.3" stroke-linejoin="round"/><path d="M3 10h18l-2 9H3Z" fill="#fce18d" stroke="#8c6718" stroke-width="1.3" stroke-linejoin="round"/>`,
  save: `<path d="M4 4h13l3 3v13H4Z" fill="#3a80d2" stroke="#1e497d" stroke-width="1.3" stroke-linejoin="round"/><rect x="7" y="4" width="8" height="6" fill="#eaf2fb" stroke="#1e497d" stroke-width="1"/><rect x="7" y="13" width="10" height="7" fill="#dce6f2" stroke="#1e497d" stroke-width="1"/>`,
  export: `<rect x="4" y="4" width="12" height="16" rx="1.5" fill="#e6eef7" stroke="#4f6782" stroke-width="1.3"/><path d="M12 12h9M18 9l3 3-3 3" stroke="#2880d8" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>`,
  undo: `<path d="M8 7L4 11l4 4" fill="none" stroke="#459bf0" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/><path d="M4 11h10a5 5 0 0 1 0 10h-3" fill="none" stroke="#459bf0" stroke-width="2" stroke-linecap="round"/>`,
  redo: `<path d="M16 7l4 4-4 4" fill="none" stroke="#459bf0" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/><path d="M20 11H10a5 5 0 0 0 0 10h3" fill="none" stroke="#459bf0" stroke-width="2" stroke-linecap="round"/>`,
  rebuild: `<rect x="8" y="3" width="8" height="18" rx="3" fill="#4e5864" stroke="#272e36" stroke-width="1.3"/><circle cx="12" cy="7.5" r="2.2" fill="#e4584a"/><circle cx="12" cy="12" r="2.2" fill="#f3c542"/><circle cx="12" cy="16.5" r="2.2" fill="#46c975"/>`,

  extrude: `<polygon points="4,13 12,9 20,13 12,17" fill="#fae28c" stroke="#996d14" stroke-width="1.2" stroke-linejoin="round"/><polygon points="4,13 12,17 12,22 4,18" fill="#d9a838" stroke="#855b0c" stroke-width="1.2" stroke-linejoin="round"/><polygon points="20,13 12,17 12,22 20,18" fill="#ecc352" stroke="#855b0c" stroke-width="1.2" stroke-linejoin="round"/><path d="M12 11V3M9 6l3-3 3 3" fill="none" stroke="#3aa5f5" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/>`,
  extrudeCut: `<polygon points="4,9 12,5 20,9 12,13" fill="#cfd8e3" stroke="#536578" stroke-width="1.2"/><polygon points="4,9 12,13 12,21 4,17" fill="#9fb0c2" stroke="#536578" stroke-width="1.2"/><polygon points="20,9 12,13 12,21 20,17" fill="#b4c2d1" stroke="#536578" stroke-width="1.2"/><polygon points="9,8 12,6.5 15,8 12,9.5" fill="#eb6c5a" stroke="#9e2a1e" stroke-width="1"/><path d="M12 3v9M9.5 9.5L12 12l2.5-2.5" fill="none" stroke="#eb4e3d" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>`,
  revolve: `<line x1="6" y1="3" x2="6" y2="21" stroke="#5eb4f7" stroke-width="1.4" stroke-dasharray="2.5 2"/><path d="M9 6h6a4 4 0 0 1 4 4v4a4 4 0 0 1-4 4H9Z" fill="#f3c752" stroke="#8d6210" stroke-width="1.3"/><path d="M6 12h14" stroke="#8d6210" stroke-width="1" opacity="0.5"/>`,
  revolveCut: `<line x1="6" y1="3" x2="6" y2="21" stroke="#5eb4f7" stroke-width="1.4" stroke-dasharray="2.5 2"/><path d="M9 5h9v14H9Z" fill="#b8c6d4" stroke="#536578" stroke-width="1.2"/><path d="M11 8h5v8h-5Z" fill="#eb6a58" stroke="#9e2a1e" stroke-width="1.2"/>`,
  sweep: `<path d="M5 19c0-7 6-9 13-9" fill="none" stroke="#5eb4f7" stroke-width="1.6" stroke-dasharray="2.5 1.5"/><path d="M4 17l4 4 9-8-4-4Z" fill="#f2c64d" stroke="#8d6210" stroke-width="1.2" stroke-linejoin="round"/><circle cx="18" cy="10" r="3" fill="#fae28c" stroke="#8d6210" stroke-width="1.2"/>`,
  loft: `<polygon points="4,16 10,14 14,17 8,20" fill="#d9a838" stroke="#7d580d" stroke-width="1.1"/><polygon points="9,5 16,3 20,6 13,8" fill="#fae28c" stroke="#7d580d" stroke-width="1.1"/><path d="M4 16L9 5M14 17l6-11M8 20l5-12" stroke="#7d580d" stroke-width="1.2"/>`,
  hole: `<polygon points="4,9 20,9 20,19 4,19" fill="#c1cedb" stroke="#506275" stroke-width="1.2"/><path d="M8 9h8v4h-2v6h-4v-6H8Z" fill="#e87a68" stroke="#8c2d21" stroke-width="1.1"/><path d="M12 3v6M10 7l2 2 2-2" fill="none" stroke="#3aa5f5" stroke-width="1.6" stroke-linecap="round"/>`,
  pattern: `<rect x="4" y="4" width="6" height="6" rx="1" fill="#f3c752" stroke="#8a600e" stroke-width="1.2"/><rect x="14" y="4" width="6" height="6" rx="1" fill="#7fc1f7" stroke="#24629e" stroke-width="1.2"/><rect x="4" y="14" width="6" height="6" rx="1" fill="#7fc1f7" stroke="#24629e" stroke-width="1.2"/><rect x="14" y="14" width="6" height="6" rx="1" fill="#7fc1f7" stroke="#24629e" stroke-width="1.2"/>`,
  circular: `<circle cx="12" cy="12" r="2" fill="#5eb4f7"/><circle cx="12" cy="5" r="2.4" fill="#f3c752" stroke="#8a600e" stroke-width="1.1"/><circle cx="18.5" cy="12" r="2.4" fill="#7fc1f7" stroke="#24629e" stroke-width="1.1"/><circle cx="12" cy="19" r="2.4" fill="#7fc1f7" stroke="#24629e" stroke-width="1.1"/><circle cx="5.5" cy="12" r="2.4" fill="#7fc1f7" stroke="#24629e" stroke-width="1.1"/>`,
  mirror: `<line x1="12" y1="3" x2="12" y2="21" stroke="#5eb4f7" stroke-width="1.5" stroke-dasharray="2.5 2"/><polygon points="4,8 9,5 9,19 4,16" fill="#f3c752" stroke="#8a600e" stroke-width="1.2"/><polygon points="20,8 15,5 15,19 20,16" fill="#82c2f7" stroke="#24629e" stroke-width="1.2"/>`,
  fillet: `<path d="M5 20V11a6 6 0 0 1 6-6h9v15Z" fill="#c7d4e2" stroke="#4f6174" stroke-width="1.3"/><path d="M5 11a6 6 0 0 1 6-6" fill="none" stroke="#f0a830" stroke-width="2.6" stroke-linecap="round"/>`,
  chamfer: `<polygon points="5,20 5,11 11,5 20,5 20,20" fill="#c7d4e2" stroke="#4f6174" stroke-width="1.3"/><line x1="5" y1="11" x2="11" y2="5" stroke="#f0a830" stroke-width="2.5" stroke-linecap="round"/>`,
  shell: `<polygon points="4,6 16,6 20,10 20,20 8,20 4,16" fill="#c5d3e0" stroke="#4f6174" stroke-width="1.2"/><polygon points="7,9 15,9 17,11 17,17 9,17 7,15" fill="#eb7360" stroke="#962e20" stroke-width="1.1"/>`,
  draft: `<polygon points="6,19 8,5 16,5 18,19" fill="#c5d3e0" stroke="#4f6174" stroke-width="1.3"/><path d="M16 5l3 14" stroke="#f0a830" stroke-width="2"/>`,
  rib: `<path d="M5 19V5h4v10h10v4Z" fill="#b7c6d6" stroke="#4f6174" stroke-width="1.2"/><polygon points="9,7 17,15 9,15" fill="#f2c64d" stroke="#8c6210" stroke-width="1.2"/>`,
  scale: `<rect x="4" y="10" width="8" height="8" fill="#9fb2c7" stroke="#4b5c6e" stroke-width="1.2"/><rect x="9" y="5" width="11" height="11" fill="none" stroke="#4ea8f5" stroke-width="1.5" stroke-dasharray="2 1.5"/><path d="M10 12l7-5" stroke="#f0bf42" stroke-width="1.6"/>`,

  refPlane: `<polygon points="5,15 11,5 19,9 13,19" fill="#7fc3fa" fill-opacity="0.65" stroke="#236bb5" stroke-width="1.3" stroke-linejoin="round"/>`,
  refAxis: `<line x1="5" y1="19" x2="19" y2="5" stroke="#d94e3b" stroke-width="1.8" stroke-dasharray="3 2"/><circle cx="12" cy="12" r="2" fill="#f2c64d"/>`,
  refPoint: `<circle cx="12" cy="12" r="2.6" fill="#46c975" stroke="#1b6e39" stroke-width="1.2"/><path d="M12 4v4M12 16v4M4 12h4M16 12h4" stroke="#3d7bc4" stroke-width="1.3"/>`,
  refCsys: `<path d="M7 17V5M7 17h12M7 17l-3 3" fill="none" stroke="#4ea8f5" stroke-width="1.8" stroke-linecap="round"/><circle cx="7" cy="17" r="2" fill="#f2c64d"/>`,

  sketch: `<rect x="4" y="6" width="13" height="13" fill="none" stroke="#5cb2f7" stroke-width="1.5"/><path d="M13 13l6-6 2 2-6 6-3 1Z" fill="#f3c752" stroke="#855b0c" stroke-width="1.1" stroke-linejoin="round"/>`,
  exitSketch: `<path d="M4 17h8v-5H7l6-7 6 7h-5v5" fill="#46a3f0" stroke="#1b548f" stroke-width="1.2" stroke-linejoin="round"/><path d="M4 20h16" stroke="#47c976" stroke-width="2" stroke-linecap="round"/>`,
  select: `<path d="M6 4l11 8-5 1.5 2.5 5-2 1-2.5-5L6 18Z" fill="#e6edf5" stroke="#2c3e50" stroke-width="1.3" stroke-linejoin="round"/>`,
  line: `<line x1="5" y1="19" x2="19" y2="5" stroke="#5cb2f7" stroke-width="2"/><circle cx="5" cy="19" r="2.1" fill="#f3c752" stroke="#315985" stroke-width="1"/><circle cx="19" cy="5" r="2.1" fill="#f3c752" stroke="#315985" stroke-width="1"/>`,
  centerline: `<line x1="4" y1="20" x2="20" y2="4" stroke="#7cbcf2" stroke-width="1.6" stroke-dasharray="4 2 1.5 2"/><circle cx="12" cy="12" r="1.6" fill="#f3c752"/>`,
  midpointLine: `<line x1="4" y1="18" x2="20" y2="6" stroke="#5cb2f7" stroke-width="2"/><circle cx="12" cy="12" r="2.3" fill="#47c976" stroke="#185e31" stroke-width="1"/>`,
  circle: `<circle cx="12" cy="12" r="7.5" fill="none" stroke="#5cb2f7" stroke-width="1.8"/><circle cx="12" cy="12" r="2" fill="#f3c752" stroke="#315985" stroke-width="1"/>`,
  circle3pt: `<circle cx="12" cy="12" r="7.2" fill="none" stroke="#5cb2f7" stroke-width="1.7"/><circle cx="5" cy="12" r="1.9" fill="#f3c752"/><circle cx="16" cy="6" r="1.9" fill="#f3c752"/><circle cx="16" cy="18" r="1.9" fill="#f3c752"/>`,
  arc: `<path d="M5 17A9 9 0 0 1 19 8" fill="none" stroke="#5cb2f7" stroke-width="2"/><circle cx="12" cy="14" r="1.8" fill="#47c976"/><circle cx="5" cy="17" r="1.9" fill="#f3c752"/><circle cx="19" cy="8" r="1.9" fill="#f3c752"/>`,
  arcTangent: `<line x1="4" y1="18" x2="10" y2="18" stroke="#9fb6cc" stroke-width="1.6"/><path d="M10 18a7 7 0 0 0 7-7" fill="none" stroke="#5cb2f7" stroke-width="2"/><circle cx="10" cy="18" r="2" fill="#47c976"/>`,
  rect: `<rect x="5" y="6" width="14" height="12" fill="#5cb2f7" fill-opacity="0.16" stroke="#5cb2f7" stroke-width="1.8"/><circle cx="5" cy="6" r="1.8" fill="#f3c752"/><circle cx="19" cy="18" r="1.8" fill="#f3c752"/>`,
  rectCenter: `<rect x="5" y="6" width="14" height="12" fill="#5cb2f7" fill-opacity="0.16" stroke="#5cb2f7" stroke-width="1.8"/><path d="M5 6l14 12M19 6L5 18" stroke="#90c6f5" stroke-width="1" stroke-dasharray="2 2"/><circle cx="12" cy="12" r="2" fill="#f3c752"/>`,
  rect3pt: `<polygon points="5,15 14,5 20,10 11,20" fill="#5cb2f7" fill-opacity="0.16" stroke="#5cb2f7" stroke-width="1.7"/><circle cx="5" cy="15" r="1.7" fill="#f3c752"/><circle cx="14" cy="5" r="1.7" fill="#f3c752"/><circle cx="20" cy="10" r="1.7" fill="#f3c752"/>`,
  parallelogram: `<polygon points="7,7 20,7 17,17 4,17" fill="#5cb2f7" fill-opacity="0.16" stroke="#5cb2f7" stroke-width="1.7"/>`,
  slot: `<rect x="4" y="8" width="16" height="8" rx="4" fill="#5cb2f7" fill-opacity="0.16" stroke="#5cb2f7" stroke-width="1.8"/><line x1="8" y1="12" x2="16" y2="12" stroke="#f3c752" stroke-width="1.4" stroke-dasharray="2 1.5"/>`,
  slotArc: `<path d="M6 16a8 8 0 0 1 12-5" fill="none" stroke="#5cb2f7" stroke-width="5.5" stroke-linecap="round"/><path d="M6 16a8 8 0 0 1 12-5" fill="none" stroke="#f3c752" stroke-width="1.4" stroke-dasharray="2 1.5"/>`,
  polygon: `<polygon points="12,4 19.5,9.5 16.5,18.5 7.5,18.5 4.5,9.5" fill="#5cb2f7" fill-opacity="0.16" stroke="#5cb2f7" stroke-width="1.7"/><circle cx="12" cy="12" r="1.8" fill="#f3c752"/>`,
  ellipse: `<ellipse cx="12" cy="12" rx="8.5" ry="5" fill="#5cb2f7" fill-opacity="0.16" stroke="#5cb2f7" stroke-width="1.8"/><circle cx="12" cy="12" r="1.7" fill="#f3c752"/>`,
  spline: `<path d="M4 17C7 5 12 20 20 6" fill="none" stroke="#5cb2f7" stroke-width="2"/><circle cx="4" cy="17" r="1.8" fill="#f3c752"/><circle cx="11" cy="11" r="1.8" fill="#47c976"/><circle cx="20" cy="6" r="1.8" fill="#f3c752"/>`,
  point: `<path d="M12 5v14M5 12h14" stroke="#5cb2f7" stroke-width="1.6" stroke-linecap="round"/><circle cx="12" cy="12" r="2.2" fill="#47c976"/>`,
  dimension: `<path d="M5 4v14M19 4v14M5 11h14" stroke="#47c976" stroke-width="1.6" stroke-linecap="round"/><path d="M8 8.5L5 11l3 2.5M16 8.5L19 11l-3 2.5" fill="none" stroke="#47c976" stroke-width="1.4" stroke-linejoin="round"/><rect x="8.5" y="14" width="7" height="5" rx="1" fill="#5cb2f7"/>`,
  trim: `<circle cx="7" cy="18" r="2.2" fill="none" stroke="#f3c752" stroke-width="1.5"/><circle cx="17" cy="18" r="2.2" fill="none" stroke="#f3c752" stroke-width="1.5"/><path d="M8.5 16L16 4M15.5 16L8 4" stroke="#e45d4a" stroke-width="1.7" stroke-linecap="round"/>`,
  extend: `<line x1="4" y1="16" x2="13" y2="16" stroke="#5cb2f7" stroke-width="1.8"/><line x1="13" y1="16" x2="19" y2="16" stroke="#47c976" stroke-width="1.8" stroke-dasharray="2 1.5"/><line x1="19" y1="6" x2="19" y2="20" stroke="#f3c752" stroke-width="1.8"/>`,
  offset: `<path d="M5 18V8h10" fill="none" stroke="#859bb3" stroke-width="1.6"/><path d="M9 20V12h10" fill="none" stroke="#5cb2f7" stroke-width="2"/>`,
  convert: `<polygon points="4,8 14,4 20,8 20,17 10,20 4,17" fill="#c0cedc" stroke="#5b7085" stroke-width="1.2"/><path d="M10 12l10-4M10 12v8" stroke="#5cb2f7" stroke-width="2.1"/>`,
  sketchFillet: `<path d="M5 19v-8a7 7 0 0 1 7-7h7" fill="none" stroke="#5cb2f7" stroke-width="2"/><path d="M5 11V4h7" fill="none" stroke="#99b1c9" stroke-width="1.2" stroke-dasharray="2 2"/>`,
  sketchChamfer: `<path d="M5 19v-7l7-7h7" fill="none" stroke="#5cb2f7" stroke-width="2"/><path d="M5 12V5h7" fill="none" stroke="#99b1c9" stroke-width="1.2" stroke-dasharray="2 2"/>`,
  construction: `<line x1="4" y1="12" x2="20" y2="12" stroke="#5cb2f7" stroke-width="1.8"/><line x1="4" y1="17" x2="20" y2="17" stroke="#f3c752" stroke-width="1.8" stroke-dasharray="3 2"/>`,
  relations: `<rect x="4" y="6" width="8" height="8" rx="1.5" fill="#47c976" stroke="#186032" stroke-width="1.1"/><path d="M6.5 10h3M8 8.5v3" stroke="#fff" stroke-width="1.2"/><line x1="14" y1="18" x2="20" y2="6" stroke="#5cb2f7" stroke-width="1.8"/>`,

  measure: `<path d="M4 16L16 4l4 4L8 20Z" fill="#f3c752" stroke="#855b0c" stroke-width="1.2" stroke-linejoin="round"/><path d="M9 11l2 2M12 8l2 2M6 14l2 2" stroke="#593c06" stroke-width="1.2"/>`,
  mass: `<polygon points="12,3 20,7 20,17 12,21 4,17 4,7" fill="#c7d4e2" stroke="#4f6174" stroke-width="1.2"/><circle cx="12" cy="12" r="2.4" fill="#e55a47"/>`,
  section: `<rect x="4" y="5" width="7" height="14" fill="#c5d3e0" stroke="#4f6174" stroke-width="1.2"/><rect x="11" y="5" width="9" height="14" fill="none" stroke="#5cb2f7" stroke-width="1.3" stroke-dasharray="2.5 2"/><line x1="11" y1="3" x2="11" y2="21" stroke="#e55a47" stroke-width="1.8"/>`,
  check: `<circle cx="11" cy="11" r="6" fill="#e6f2fd" stroke="#4ea8f5" stroke-width="1.6"/><path d="M8.5 11l2 2 3.5-4" fill="none" stroke="#36b567" stroke-width="1.8" stroke-linecap="round"/><path d="M16 16l4 4" stroke="#4f6174" stroke-width="2" stroke-linecap="round"/>`,

  viewFit: `<rect x="4" y="4" width="16" height="16" rx="2" fill="none" stroke="#54687d" stroke-width="1.3" stroke-dasharray="3 2"/><rect x="8" y="8" width="8" height="8" fill="#7fc1f7" stroke="#225e99" stroke-width="1.2"/><path d="M5 5l3 3M19 5l-3 3M5 19l3-3M19 19l-3-3" stroke="#225e99" stroke-width="1.3"/>`,
  zoomArea: `<circle cx="10" cy="10" r="5.5" fill="#e6f2fd" stroke="#3c7ec4" stroke-width="1.5"/><path d="M14.5 14.5L20 20" stroke="#3c7ec4" stroke-width="2" stroke-linecap="round"/><rect x="7" y="7" width="6" height="6" fill="none" stroke="#f0a830" stroke-width="1.2"/>`,
  prevView: `<path d="M9 7L4 12l5 5" fill="none" stroke="#3c7ec4" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/><path d="M5 12h11a4 4 0 0 1 0 8h-2" fill="none" stroke="#3c7ec4" stroke-width="1.8" stroke-linecap="round"/>`,
  normalTo: `<polygon points="4,15 10,6 20,9 14,18" fill="#82c2f7" fill-opacity="0.55" stroke="#236bb5" stroke-width="1.3"/><path d="M12 12V3M9.5 5.5L12 3l2.5 2.5" fill="none" stroke="#e55a47" stroke-width="1.8" stroke-linecap="round"/>`,
  viewOrient: `<polygon points="12,3 20,7.5 12,12 4,7.5" fill="#86c5f9" stroke="#245d96" stroke-width="1.2"/><polygon points="4,7.5 12,12 12,21 4,16.5" fill="#5fa5e5" stroke="#245d96" stroke-width="1.2"/><polygon points="20,7.5 12,12 12,21 20,16.5" fill="#f3c752" stroke="#7d5910" stroke-width="1.2"/>`,
  shadedEdges: `<polygon points="12,3 20,7.5 12,12 4,7.5" fill="#dfe8f2" stroke="#374859" stroke-width="1.3"/><polygon points="4,7.5 12,12 12,21 4,16.5" fill="#9eb0c4" stroke="#374859" stroke-width="1.3"/><polygon points="20,7.5 12,12 12,21 20,16.5" fill="#bccad9" stroke="#374859" stroke-width="1.3"/>`,
  shaded: `<polygon points="12,3 20,7.5 12,12 4,7.5" fill="#e6eef7"/><polygon points="4,7.5 12,12 12,21 4,16.5" fill="#9db0c4"/><polygon points="20,7.5 12,12 12,21 20,16.5" fill="#c2cfdd"/>`,
  hlv: `<polygon points="12,3 20,7.5 12,12 4,7.5" fill="#fff" stroke="#374859" stroke-width="1.3"/><polygon points="4,7.5 12,12 12,21 4,16.5" fill="#f6f8fa" stroke="#374859" stroke-width="1.3"/><polygon points="20,7.5 12,12 12,21 20,16.5" fill="#eef1f5" stroke="#374859" stroke-width="1.3"/>`,
  hidden: `<polygon points="12,3 20,7.5 12,12 4,7.5" fill="#fff" stroke="#374859" stroke-width="1.2"/><polygon points="4,7.5 12,12 12,21 4,16.5" fill="none" stroke="#374859" stroke-width="1.2"/><polygon points="20,7.5 12,12 12,21 20,16.5" fill="none" stroke="#374859" stroke-width="1.2"/><path d="M12 3v9M4 16.5l8-4.5 8 4.5" stroke="#7d8c9c" stroke-width="1" stroke-dasharray="2 2"/>`,
  wire: `<path d="M12 3l8 4.5v9L12 21l-8-4.5v-9ZM12 3v9M12 12l8-4.5M12 12l-8-4.5M12 12v9M4 16.5l8-4.5 8 4.5" fill="none" stroke="#3c7ec4" stroke-width="1.2"/>`,
  hideShow: `<path d="M3 12s3.5-6 9-6 9 6 9 6-3.5 6-9 6-9-6-9-6Z" fill="#e6f2fd" stroke="#376ca6" stroke-width="1.4"/><circle cx="12" cy="12" r="2.8" fill="#376ca6"/>`,
  appearance: `<circle cx="12" cy="12" r="8" fill="#5cb2f7" stroke="#4c5c6e" stroke-width="1.2"/><path d="M12 4a8 8 0 0 1 8 8h-8Z" fill="#f3c752"/><path d="M12 20a8 8 0 0 1-8-8h8Z" fill="#47c976"/><path d="M12 12h8a8 8 0 0 1-8 8Z" fill="#e55a47"/><circle cx="12" cy="12" r="2.2" fill="#fff" opacity="0.85"/>`,
  scene: `<rect x="4" y="4" width="16" height="16" rx="2" fill="#dbe9f7" stroke="#4f6782" stroke-width="1.3"/><path d="M4 15l5-4 4 3 3-2 4 3v5H4Z" fill="#639cd6"/><circle cx="15.5" cy="8.5" r="2" fill="#f3c752"/>`,

  done: `<path d="M5 12.5l4.5 4.5L19 7" fill="none" stroke="#269450" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/>`,
  cancel: `<path d="M6 6l12 12M18 6L6 18" fill="none" stroke="#cf3636" stroke-width="2.5" stroke-linecap="round"/>`,
  eye: `<path d="M3 12s3.5-5.5 9-5.5S21 12 21 12s-3.5 5.5-9 5.5S3 12 3 12Z" fill="none" stroke="currentColor" stroke-width="1.5"/><circle cx="12" cy="12" r="2.3" fill="currentColor"/>`,
  pin: `<path d="M9 4h6l-1 5 3 3v2H7v-2l3-3Z M12 14v6" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"/>`,
  plane: `<polygon points="4,15 11,6 20,9 13,18" fill="#8bc7fa" fill-opacity="0.6" stroke="#2773bd" stroke-width="1.3"/>`,
  origin: `<path d="M12 12V4M12 12h8M12 12l-5 5" stroke="#2f7ad1" stroke-width="1.8" stroke-linecap="round"/><circle cx="12" cy="12" r="2.2" fill="#f0bf42" stroke="#6b4e09" stroke-width="1"/>`,
  body: `<polygon points="12,3 20,7.5 12,12 4,7.5" fill="#d9e4f0" stroke="#4c6075" stroke-width="1.2"/><polygon points="4,7.5 12,12 12,21 4,16.5" fill="#9fb2c7" stroke="#4c6075" stroke-width="1.2"/><polygon points="20,7.5 12,12 12,21 20,16.5" fill="#bccbd9" stroke="#4c6075" stroke-width="1.2"/>`,
  surface: `<path d="M3 14c4-6 8-6 12-1s6 1 6-3v7c-2 4-5 3-8 0s-6-4-10 2Z" fill="#7ec8f0" fill-opacity="0.78" stroke="#0066cc" stroke-width="1.4" stroke-linejoin="round"/>`,
  surfExtrude: `<path d="M4 17c3-4 7-4 10-1v-9c-3-3-7-3-10 1Z" fill="#7ec8f0" fill-opacity="0.75" stroke="#0066cc" stroke-width="1.35"/><path d="M18 15V6M15.5 8.5L18 6l2.5 2.5" fill="none" stroke="#18873c" stroke-width="1.6" stroke-linecap="round"/>`,
  surfRevolve: `<path d="M12 4v16" stroke="#c7541c" stroke-width="1.3" stroke-dasharray="2 1.5"/><path d="M15 6c3 2 4 9 1 12" fill="none" stroke="#0066cc" stroke-width="1.6"/><ellipse cx="12" cy="12" rx="7" ry="4" fill="#7ec8f0" fill-opacity="0.55" stroke="#0066cc" stroke-width="1.2"/>`,
  surfSweep: `<path d="M4 17c2-7 10-10 16-10" fill="none" stroke="#c7541c" stroke-width="1.4" stroke-dasharray="2 1.5"/><path d="M4 14c3-5 10-8 16-8v5c-5 0-11 3-13 8Z" fill="#7ec8f0" fill-opacity="0.75" stroke="#0066cc" stroke-width="1.3"/>`,
  surfLoft: `<path d="M4 16c2-5 14-5 16-9v8c-3 4-13 4-16 1Z" fill="#7ec8f0" fill-opacity="0.75" stroke="#0066cc" stroke-width="1.35"/><path d="M4 16c2-5 14-5 16-9" fill="none" stroke="#1565c0" stroke-width="1.4"/>`,
  surfPlanar: `<polygon points="4,15 10,6 20,8 14,17" fill="#7ec8f0" fill-opacity="0.75" stroke="#0066cc" stroke-width="1.4" stroke-linejoin="round"/>`,
  surfOffset: `<polygon points="3,17 9,10 18,12 12,19" fill="#c9d7e3" stroke="#5a6c7d" stroke-width="1.15"/><polygon points="5,11 11,4 20,6 14,13" fill="#7ec8f0" fill-opacity="0.78" stroke="#0066cc" stroke-width="1.35"/><path d="M12 14V8" stroke="#18873c" stroke-width="1.5" stroke-linecap="round"/>`,
  surfTrim: `<polygon points="3,15 11,6 20,8 13,17" fill="#7ec8f0" fill-opacity="0.75" stroke="#0066cc" stroke-width="1.3"/><path d="M7 4l10 16" stroke="#d9452b" stroke-width="1.7" stroke-linecap="round"/>`,
  surfKnit: `<path d="M3 14l7-7 2 2-7 7Z" fill="#7ec8f0" fill-opacity="0.75" stroke="#0066cc" stroke-width="1.25"/><path d="M12 9l7 7-5 3-4-4Z" fill="#a0d8f7" fill-opacity="0.8" stroke="#0066cc" stroke-width="1.25"/><path d="M9 10l4 4" stroke="#18873c" stroke-width="2" stroke-linecap="round"/>`,
  surfThicken: `<polygon points="4,14 11,7 19,9 12,16" fill="#7ec8f0" stroke="#0066cc" stroke-width="1.2"/><polygon points="4,14 12,16 12,20 4,18" fill="#ecc352" stroke="#855b0c" stroke-width="1.2"/><polygon points="12,16 19,9 19,13 12,20" fill="#d9a838" stroke="#855b0c" stroke-width="1.2"/>`,
  surfCut: `<polygon points="4,12 12,8 20,12 20,19 12,22 4,19" fill="#d9e4f0" stroke="#4c6075" stroke-width="1.2"/><path d="M3 10c5-4 13-4 18 0" fill="none" stroke="#0066cc" stroke-width="1.8"/><path d="M12 5v6M9.5 8.5L12 11l2.5-2.5" fill="none" stroke="#d9452b" stroke-width="1.6" stroke-linecap="round"/>`,
  folder: `<path d="M3 7h6l2 2h10v10H3Z" fill="#f3cd6d" stroke="#8f6b1b" stroke-width="1.2" stroke-linejoin="round"/>`,
  material: `<circle cx="12" cy="12" r="7" fill="#c7d5e3" stroke="#53667a" stroke-width="1.3"/><path d="M8 9a5 5 0 0 1 7-1" stroke="#fff" stroke-width="1.5" stroke-linecap="round"/>`,
  treeMgr: `<rect x="4" y="4" width="16" height="16" rx="2" fill="#edf4fb" stroke="#3c79b8" stroke-width="1.3"/><path d="M8 8h8M10 12h6M10 16h6" stroke="#3c79b8" stroke-width="1.6" stroke-linecap="round"/>`,
  propMgr: `<rect x="4" y="4" width="16" height="16" rx="2" fill="#f7f9fc" stroke="#4d6075" stroke-width="1.3"/><path d="M7 9l2 2 3-3M14 9h3M7 15h10" stroke="#269450" stroke-width="1.5" stroke-linecap="round"/>`,
  config: `<circle cx="7" cy="6" r="2.2" fill="#4ea8f5"/><circle cx="17" cy="12" r="2.2" fill="#f3c752"/><circle cx="17" cy="18" r="2.2" fill="#47c976"/><path d="M7 8v10h8M7 12h8" fill="none" stroke="#536578" stroke-width="1.4"/>`,
  dimxpert: `<path d="M4 17h16M7 7l5 5 5-5" fill="none" stroke="#2c7ad6" stroke-width="1.6" stroke-linecap="round"/><rect x="8" y="13" width="8" height="4" rx="1" fill="#47c976"/>`,
  gdt: `<rect x="2.5" y="7" width="19" height="10" rx="1" fill="#f7f9fc" stroke="#2c6eb5" stroke-width="1.3"/><line x1="9" y1="7" x2="9" y2="17" stroke="#2c6eb5" stroke-width="1.1"/><line x1="15.5" y1="7" x2="15.5" y2="17" stroke="#2c6eb5" stroke-width="1.1"/><circle cx="5.7" cy="12" r="2" fill="none" stroke="#1f5fa6" stroke-width="1.1"/><path d="M5.7 9v6M2.7 12h6" stroke="#1f5fa6" stroke-width="0.9"/><text x="12.2" y="14.2" font-size="5.8" text-anchor="middle" fill="#1e293b" font-family="sans-serif">.1</text><text x="18.3" y="14.2" font-size="6" text-anchor="middle" fill="#1e293b" font-weight="bold" font-family="sans-serif">A</text>`,
  datumSym: `<polygon points="8,19 16,19 12,14" fill="#2c6eb5"/><line x1="12" y1="14" x2="12" y2="11" stroke="#2c6eb5" stroke-width="1.4"/><rect x="7.5" y="3.5" width="9" height="7.5" fill="#fff" stroke="#2c6eb5" stroke-width="1.3"/><text x="12" y="9.5" font-size="6.5" text-anchor="middle" fill="#1e293b" font-weight="bold" font-family="sans-serif">A</text>`,
  surfaceFinish: `<polyline points="5,13 9,19 17,5 21,5" fill="none" stroke="#2c6eb5" stroke-width="1.6" stroke-linejoin="round" stroke-linecap="round"/><line x1="5" y1="13" x2="12.5" y2="13" stroke="#2c6eb5" stroke-width="1.4"/>`,
  weld: `<polyline points="3,19 9,12 20,12" fill="none" stroke="#2c6eb5" stroke-width="1.5" stroke-linecap="round"/><polygon points="12,12 12,17 16.5,12" fill="none" stroke="#d97706" stroke-width="1.4"/><path d="M9 12V6l4 1.8-4 1.8" fill="#e55a47"/>`,
  holeCallout: `<circle cx="8.5" cy="15.5" r="4.5" fill="#dceafa" stroke="#236bb5" stroke-width="1.4"/><polyline points="11.8,12.2 15.5,7 21,7" fill="none" stroke="#2c6eb5" stroke-width="1.4"/><text x="16.5" y="14" font-size="6.5" fill="#1e293b" font-weight="bold" font-family="sans-serif">Ø</text>`,
  holeTable: `<rect x="3" y="4" width="18" height="16" rx="1" fill="#fff" stroke="#47607a" stroke-width="1.3"/><rect x="3" y="4" width="18" height="4.5" fill="#dceafa" stroke="#2c6eb5" stroke-width="1"/><line x1="8.5" y1="4" x2="8.5" y2="20" stroke="#47607a" stroke-width="1"/><line x1="14" y1="4" x2="14" y2="20" stroke="#47607a" stroke-width="1"/><line x1="3" y1="12.5" x2="21" y2="12.5" stroke="#47607a" stroke-width="0.9"/><line x1="3" y1="16.2" x2="21" y2="16.2" stroke="#47607a" stroke-width="0.9"/>`,
  revisionTable: `<rect x="3" y="4" width="18" height="16" rx="1" fill="#fff" stroke="#47607a" stroke-width="1.3"/><rect x="3" y="4" width="18" height="4.5" fill="#fae28c" stroke="#855b0c" stroke-width="1"/><line x1="9" y1="4" x2="9" y2="20" stroke="#47607a" stroke-width="1"/><line x1="3" y1="12.5" x2="21" y2="12.5" stroke="#47607a" stroke-width="0.9"/><line x1="3" y1="16.2" x2="21" y2="16.2" stroke="#47607a" stroke-width="0.9"/>`,
  tolStatus: `<polygon points="12,3 20,7.5 12,12 4,7.5" fill="#47c976" stroke="#1c6e3b" stroke-width="1.2"/><polygon points="4,7.5 12,12 12,21 4,16.5" fill="#f3c752" stroke="#8f6b1b" stroke-width="1.2"/><polygon points="20,7.5 12,12 12,21 20,16.5" fill="#47c976" stroke="#1c6e3b" stroke-width="1.2"/>`,
  displayMgr: `<circle cx="12" cy="12" r="7.5" fill="#f2c64d" stroke="#5c6c7d" stroke-width="1.3"/><path d="M12 4.5a7.5 7.5 0 0 1 0 15Z" fill="#5cb2f7"/>`,
  library: `<rect x="4" y="5" width="5" height="14" fill="#f3c752" stroke="#7d5910" stroke-width="1.1"/><rect x="10" y="4" width="5" height="15" fill="#6ab5f7" stroke="#245c96" stroke-width="1.1"/><rect x="16" y="7" width="4" height="12" fill="#9fb2c7" stroke="#4c6075" stroke-width="1.1"/>`,
  explorer: `<path d="M3 7h7l2 2h9v10H3Z" fill="#f3cd6d" stroke="#8f6b1b" stroke-width="1.2"/>`,
  palette: `<rect x="4" y="4" width="7" height="7" fill="#d9e4f0" stroke="#4c6075" stroke-width="1.1"/><rect x="13" y="4" width="7" height="7" fill="#82c2f7" stroke="#245c96" stroke-width="1.1"/><rect x="4" y="13" width="7" height="7" fill="#f3c752" stroke="#7d5910" stroke-width="1.1"/><rect x="13" y="13" width="7" height="7" fill="#47c976" stroke="#1c6e3b" stroke-width="1.1"/>`,
  properties: `<rect x="5" y="4" width="14" height="16" rx="1.5" fill="#f7f9fc" stroke="#536578" stroke-width="1.3"/><path d="M8 9h8M8 13h8M8 17h5" stroke="#4c6075" stroke-width="1.4" stroke-linecap="round"/>`,
  help: `<circle cx="12" cy="12" r="8.5" fill="#edf4fb" stroke="#3c79b8" stroke-width="1.4"/><path d="M9.6 9.4a2.5 2.5 0 0 1 4.8.8c0 1.6-2.4 2-2.4 3.4M12 16.8v.2" fill="none" stroke="#1e5c9e" stroke-width="1.7" stroke-linecap="round"/>`,
  trash: `<path d="M5 7h14M9 7V5h6v2M7 7l1 13h8l1-13" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"/>`,
  assemblyDoc: `<polygon points="9,3 16,6.5 9,10 2,6.5" fill="#fae28c" stroke="#855b0c" stroke-width="1.15" stroke-linejoin="round"/><polygon points="2,6.5 9,10 9,17 2,13.5" fill="#d9a838" stroke="#855b0c" stroke-width="1.15" stroke-linejoin="round"/><polygon points="16,6.5 9,10 9,17 16,13.5" fill="#ecc352" stroke="#855b0c" stroke-width="1.15" stroke-linejoin="round"/><polygon points="15,10 22,13.5 15,17 8,13.5" fill="#82c2f7" stroke="#1e538c" stroke-width="1.15" stroke-linejoin="round"/><polygon points="8,13.5 15,17 15,22 8,18.5" fill="#2c7ad6" stroke="#1e538c" stroke-width="1.15" stroke-linejoin="round"/><polygon points="22,13.5 15,17 15,22 22,18.5" fill="#529ee8" stroke="#1e538c" stroke-width="1.15" stroke-linejoin="round"/>`,
  drawingDoc: `<rect x="2.5" y="4" width="19" height="16" rx="1.2" fill="#fff" stroke="#47607a" stroke-width="1.3"/><rect x="5" y="7" width="5.5" height="4" fill="#dceafa" stroke="#2c6eb5" stroke-width="1"/><rect x="5" y="13" width="5.5" height="3.5" fill="none" stroke="#2c6eb5" stroke-width="1"/><rect x="13" y="7" width="5" height="4" fill="none" stroke="#2c6eb5" stroke-width="1"/><rect x="12.5" y="14.5" width="7" height="3.5" fill="#eef3f8" stroke="#536b84" stroke-width="0.9"/>`,
  insertComp: `<polygon points="10,9 18,13 10,17 2,13" fill="#fae28c" stroke="#855b0c" stroke-width="1.2"/><polygon points="2,13 10,17 10,22 2,18" fill="#d9a838" stroke="#855b0c" stroke-width="1.2"/><polygon points="18,13 10,17 10,22 18,18" fill="#ecc352" stroke="#855b0c" stroke-width="1.2"/><path d="M17 3v7M13.5 6.5h7" stroke="#3aa5f5" stroke-width="2" stroke-linecap="round"/>`,
  mate: `<path d="M9.5 14.5l-2 2a3.5 3.5 0 0 1-5-5l3-3a3.5 3.5 0 0 1 5 0" fill="none" stroke="#3c8ce0" stroke-width="2" stroke-linecap="round"/><path d="M14.5 9.5l2-2a3.5 3.5 0 0 1 5 5l-3 3a3.5 3.5 0 0 1-5 0" fill="none" stroke="#f0bf42" stroke-width="2" stroke-linecap="round"/><line x1="9" y1="15" x2="15" y2="9" stroke="#2f5e94" stroke-width="1.6" stroke-linecap="round"/>`,
  mateLock: `<rect x="5" y="11" width="14" height="10" rx="2" fill="#f3c752" stroke="#855b0c" stroke-width="1.3"/><path d="M8 11V8a4 4 0 0 1 8 0v3" fill="none" stroke="#4f6174" stroke-width="1.8"/>`,
  moveComp: `<path d="M12 3v18M3 12h18M9 6l3-3 3 3M9 18l3 3 3-3M6 9l-3 3 3 3M18 9l3 3-3 3" fill="none" stroke="#4ea8f5" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>`,
  explode: `<polygon points="12,3 17,6 12,9 7,6" fill="#fae28c" stroke="#855b0c" stroke-width="1.1"/><polygon points="5,13 10,16 5,19 0.8,16" fill="#7fc1f7" stroke="#1e538c" stroke-width="1.1"/><polygon points="19,13 23.2,16 19,19 14,16" fill="#8fe0ad" stroke="#1b6e39" stroke-width="1.1"/><path d="M12 9v3M10 13l-2 1M14 13l2 1" stroke="#e55a47" stroke-width="1.4" stroke-dasharray="2 1.5"/>`,
  interference: `<rect x="4" y="6" width="10" height="10" fill="#82c2f7" fill-opacity="0.55" stroke="#245d96" stroke-width="1.2"/><rect x="10" y="9" width="10" height="10" fill="#f3c752" fill-opacity="0.55" stroke="#855b0c" stroke-width="1.2"/><rect x="10" y="9" width="4" height="7" fill="#e55a47" stroke="#8c1f14" stroke-width="1.2"/>`,
  drawingView: `<rect x="3" y="4" width="18" height="16" rx="1.5" fill="#f6f9fc" stroke="#4d6176" stroke-width="1.3"/><rect x="6" y="7" width="12" height="10" fill="#dceafa" stroke="#236bb5" stroke-width="1.2"/><line x1="6" y1="12" x2="18" y2="12" stroke="#236bb5" stroke-width="1" stroke-dasharray="2 1.5"/>`,
  projectedView: `<rect x="3" y="10" width="8" height="8" fill="#dceafa" stroke="#236bb5" stroke-width="1.2"/><rect x="14" y="10" width="7" height="8" fill="#fae28c" stroke="#855b0c" stroke-width="1.2"/><path d="M11 14h3M12.5 12.5L14 14l-1.5 1.5" fill="none" stroke="#e55a47" stroke-width="1.4"/>`,
  bomTable: `<rect x="3" y="4" width="18" height="16" rx="1" fill="#fff" stroke="#4c6075" stroke-width="1.3"/><rect x="3" y="4" width="18" height="4.5" fill="#d9e8f8" stroke="#4c6075" stroke-width="1"/><path d="M3 12h18M3 16h18M9 4v16M15 4v16" stroke="#7a8c9e" stroke-width="1"/>`,
  balloon: `<circle cx="15" cy="8" r="5" fill="#fff" stroke="#236bb5" stroke-width="1.5"/><text x="15" y="10.5" text-anchor="middle" font-size="7.5" font-weight="700" fill="#236bb5">1</text><path d="M11.5 11.5L5 19" stroke="#236bb5" stroke-width="1.5"/><circle cx="5" cy="19" r="1.6" fill="#236bb5"/>`,
  autoBalloon: `<circle cx="7" cy="7" r="3.6" fill="#fff" stroke="#236bb5" stroke-width="1.3"/><circle cx="17" cy="7" r="3.6" fill="#fff" stroke="#236bb5" stroke-width="1.3"/><circle cx="17" cy="17" r="3.6" fill="#fff" stroke="#269450" stroke-width="1.3"/><path d="M9.5 9.5L12 12M14.5 9.5L12 12M14.5 14.5L12 12" stroke="#536578" stroke-width="1.2"/>`,
  note: `<rect x="4" y="4" width="16" height="16" rx="1.5" fill="#fff8dc" stroke="#8c6d1f" stroke-width="1.3"/><path d="M7 9h10M7 13h10M7 17h6" stroke="#5c4914" stroke-width="1.4" stroke-linecap="round"/>`,
  centermark: `<circle cx="12" cy="12" r="6.5" fill="none" stroke="#536578" stroke-width="1.3"/><path d="M12 3v18M3 12h18" stroke="#2c7ad6" stroke-width="1.4" stroke-dasharray="3 1.5"/>`,
  sheetFormat: `<rect x="2.5" y="4" width="19" height="16" rx="1" fill="#f7f9fc" stroke="#47607a" stroke-width="1.3"/><rect x="4.5" y="6" width="15" height="12" fill="none" stroke="#2c7ad6" stroke-width="1"/><rect x="12" y="13.5" width="7.5" height="4.5" fill="#dceafa" stroke="#2c7ad6" stroke-width="1"/>`,
  ...SHEET_METAL_ICONS, // Sheet Metal
  ...WELDMENT_ICONS, // W3-A: Weldments
  ...PART_ADV_ICONS, // W2-B
};

export function icon(name: string): string {
  const inner = ICON_SVG[name] ?? ICON_SVG.logo;
  return `<svg viewBox="0 0 24 24" aria-hidden="true">${inner}</svg>`;
}

// ---- Command Catalog & Ribbon Groups -------------------------------------

export const TAB_LABELS: Record<Tab, string> = {
  features: "特征",
  sketch: "草图",
  evaluate: "评估",
  dimxpert: "MBD 尺寸",
  surfaces: "曲面",
  sheetMetal: "钣金", // Sheet Metal
  weldments: "焊件", // W3-A: Weldments
  view: "视图",
  assembly: "装配体",
  drawingLayout: "视图布局",
  annotation: "注解",
  sheetFormat: "图纸格式",
};

export const COMMAND_GROUPS: Record<Tab, CommandGroupSpec[]> = {
  features: [
    {
      id: "fg-base",
      label: "基体特征",
      items: [
        { id: "feature:extrude", label: "拉伸凸台/基体", icon: "extrude", keywords: "extrude boss pad" },
        { id: "feature:revolve", label: "旋转凸台/基体", icon: "revolve", keywords: "revolve boss lathe" },
        {
          stack: [
            { id: "feature:sweep", label: "扫描凸台", icon: "sweep", size: "small", keywords: "sweep" },
            { id: "feature:loft", label: "放样凸台", icon: "loft", size: "small", keywords: "loft" },
            { id: "feature:boundary", label: "边界凸台", icon: "boundary", size: "small", keywords: "boundary boss" }, // W2-B
          ],
        },
      ],
    },
    {
      id: "fg-cut",
      label: "切除与孔",
      items: [
        { id: "feature:extrudeCut", label: "拉伸切除", icon: "extrudeCut", keywords: "cut extrude pocket" },
        { id: "feature:revolveCut", label: "旋转切除", icon: "revolveCut", keywords: "revolve cut" },
        {
          stack: [
            { id: "feature:sweep_cut", label: "扫描切除", icon: "sweepCut", size: "small", keywords: "sweep cut" }, // W2-B
            { id: "feature:loft_cut", label: "放样切除", icon: "loftCut", size: "small", keywords: "loft cut" }, // W2-B
            { id: "feature:boundary_cut", label: "边界切除", icon: "boundary", size: "small", keywords: "boundary cut" }, // W2-B
          ],
        },
        { id: "feature:hole", label: "异型孔向导", icon: "hole", keywords: "hole wizard counterbore countersink" },
      ],
    },
    {
      id: "fg-detail",
      label: "修饰与阵列",
      items: [
        {
          id: "feature:fillet",
          label: "圆角",
          icon: "fillet",
          hint: "Ctrl+Alt+F",
          keywords: "fillet round variable full",
          flyout: [
            { id: "feature:fillet", label: "圆角（常量/变量/完整）", icon: "fillet", hint: "Ctrl+Alt+F" },
            { id: "feature:chamfer", label: "倒角", icon: "chamfer", hint: "Ctrl+Alt+C" },
          ],
        },
        {
          id: "feature:pattern",
          label: "线性阵列",
          icon: "pattern",
          keywords: "linear circular curve sketch mirror pattern",
          flyout: [
            { id: "feature:pattern", label: "线性阵列", icon: "pattern" },
            { id: "feature:circular", label: "圆周阵列", icon: "circular", hint: "Ctrl+Alt+R" },
            { id: "feature:curvePattern", label: "曲线驱动的阵列", icon: "curveComp" }, // W2-B
            { id: "feature:sketchPattern", label: "草图驱动的阵列", icon: "pattern" }, // W2-B
            { id: "feature:mirror", label: "镜像", icon: "mirror" },
          ],
        },
        {
          stack: [
            { id: "feature:shell", label: "抽壳", icon: "shell", size: "small", keywords: "shell hollow" },
            { id: "feature:draft", label: "拔模", icon: "draft", size: "small", keywords: "draft" },
            { id: "feature:rib", label: "筋", icon: "rib", size: "small", keywords: "rib" },
          ],
        },
        // W2-B: Combine prominently on Features ribbon + Direct Body & Advanced Solid Ops
        { id: "feature:combine", label: "组合", icon: "combine", keywords: "combine add subtract common boolean" },
        {
          id: "feature:thread",
          label: "实体工具",
          icon: "thread",
          keywords: "thread dome wrap split move copy delete keep scale",
          flyout: [
            { id: "feature:thread", label: "螺纹线 (Thread)", icon: "thread" },
            { id: "feature:dome", label: "圆顶 (Dome)", icon: "dome" },
            { id: "feature:wrap", label: "包覆 (Wrap)", icon: "wrap" },
            { id: "feature:splitBody", label: "分割实体 (Split)", icon: "splitBody" },
            { id: "feature:moveCopyBody", label: "移动/复制实体", icon: "moveBody" },
            { id: "feature:deleteKeepBody", label: "删除/保留实体", icon: "deleteBody" },
            { id: "feature:scale", label: "缩放比例 (XYZ)", icon: "scale" },
          ],
        },
      ],
    },
    {
      id: "fg-ref",
      label: "参考几何体与曲线",
      items: [
        {
          id: "ref:plane",
          label: "参考几何体",
          icon: "refPlane",
          keywords: "reference plane axis point csys coordinate",
          flyout: [
            { id: "ref:plane", label: "基准面", icon: "refPlane" },
            { id: "ref:axis", label: "基准轴", icon: "refAxis" },
            { id: "ref:point", label: "点", icon: "refPoint" },
            { id: "ref:csys", label: "坐标系", icon: "refCsys" },
          ],
        },
        // W2-B: 3D Curves & Split Line flyout
        {
          id: "curve:helix",
          label: "曲线",
          icon: "curveHelix",
          keywords: "helix spiral projected composite split line curve",
          flyout: [
            { id: "curve:helix", label: "螺旋线 / 涡状线", icon: "curveHelix" },
            { id: "curve:projected", label: "投影曲线", icon: "curveProj" },
            { id: "curve:composite", label: "组合曲线", icon: "curveComp" },
            { id: "feature:splitLine", label: "分割线", icon: "splitLine" },
          ],
        },
      ],
    },
    {
      id: "fg-doc",
      label: "装配与出图",
      items: [
        {
          stack: [
            { id: "doc:makeAssembly", label: "生成装配体", icon: "assemblyDoc", size: "small", keywords: "assembly make" },
            { id: "doc:makeDrawing", label: "生成工程图", icon: "drawingDoc", size: "small", keywords: "drawing make" },
          ],
        },
      ],
    },
  ],
  sketch: [
    {
      id: "sg-session",
      label: "草图",
      items: [
        {
          id: "sketch:new",
          label: "草图绘制",
          icon: "sketch",
          keywords: "sketch new edit 3d",
          flyout: [
            { id: "sketch:new", label: "2D 草图绘制", icon: "sketch" },
            { id: "sketch:new3d", label: "3D 草图", icon: "sketch" }, // W2-C
          ],
        },
        { id: "sketch:dimension", label: "智能尺寸", icon: "dimension", hint: "D / 工具栏", keywords: "smart dimension size" },
      ],
    },
    {
      id: "sg-draw",
      label: "绘制实体",
      items: [
        {
          id: "sketch:line",
          label: "直线",
          icon: "line",
          hint: "L",
          keywords: "line centerline midpoint",
          flyout: [
            { id: "sketch:line", label: "直线", icon: "line", hint: "L" },
            { id: "sketch:centerline", label: "中心线", icon: "centerline" },
            { id: "sketch:midpointLine", label: "中点线", icon: "midpointLine" },
          ],
        },
        {
          id: "sketch:rect",
          label: "矩形",
          icon: "rect",
          hint: "R",
          keywords: "rectangle corner center 3pt",
          flyout: [
            { id: "sketch:rect", label: "边角矩形", icon: "rect", hint: "R" },
            { id: "sketch:rectCenter", label: "中心矩形", icon: "rectCenter" },
            { id: "sketch:rect3pt", label: "3点边角矩形", icon: "rect3pt" },
            { id: "sketch:parallelogram", label: "平行四边形", icon: "parallelogram" },
          ],
        },
        {
          id: "sketch:circle",
          label: "圆",
          icon: "circle",
          hint: "C",
          keywords: "circle perimeter",
          flyout: [
            { id: "sketch:circle", label: "圆", icon: "circle", hint: "C" },
            { id: "sketch:circle3pt", label: "周边圆 (3点)", icon: "circle3pt" },
          ],
        },
        {
          id: "sketch:arc",
          label: "圆弧",
          icon: "arc",
          hint: "A",
          keywords: "arc tangent 3pt",
          flyout: [
            { id: "sketch:arc", label: "圆心/起/终点圆弧", icon: "arc", hint: "A" },
            { id: "sketch:arcTangent", label: "切线弧", icon: "arcTangent" },
            { id: "sketch:arc3pt", label: "3点圆弧", icon: "arc" },
          ],
        },
        {
          id: "sketch:slot",
          label: "直槽口",
          icon: "slot",
          keywords: "slot straight arc",
          flyout: [
            { id: "sketch:slot", label: "直槽口", icon: "slot" },
            { id: "sketch:slotCenter", label: "中心点直槽口", icon: "slot" },
            { id: "sketch:slotArc", label: "三点圆弧槽口", icon: "slotArc" },
            { id: "sketch:slotCenterArc", label: "中心点圆弧槽口", icon: "slotArc" }, // W2-C
          ],
        },
        {
          stack: [
            { id: "sketch:polygon", label: "多边形", icon: "polygon", size: "small" },
            {
              id: "sketch:ellipse",
              label: "椭圆",
              icon: "ellipse",
              size: "small",
              flyout: [
                { id: "sketch:ellipse", label: "椭圆", icon: "ellipse" },
                { id: "sketch:partialEllipse", label: "部分椭圆", icon: "ellipse" }, // W2-C
                { id: "sketch:parabola", label: "抛物线", icon: "spline" }, // W2-C
                { id: "sketch:conic", label: "圆锥曲线 (Rho)", icon: "spline" }, // W2-C
              ],
            },
          ],
        },
        {
          stack: [
            { id: "sketch:spline", label: "样条曲线", icon: "spline", size: "small" },
            { id: "sketch:point", label: "点", icon: "point", size: "small" },
            { id: "sketch:text", label: "草图文字", icon: "note", size: "small", keywords: "sketch text font 3d" }, // W2-C
          ],
        },
      ],
    },
    {
      id: "sg-modify",
      label: "修改与关系",
      items: [
        {
          id: "sketch:trim",
          label: "剪裁实体",
          icon: "trim",
          disabled: true,
          reason: "强力剪裁正在接入内核",
          keywords: "power trim split",
          flyout: [
            { id: "sketch:trim", label: "强力剪裁", icon: "trim" },
            { id: "sketch:split", label: "分割实体", icon: "trim" }, // W2-C
          ],
        },
        {
          stack: [
            { id: "sketch:extend", label: "延伸实体", icon: "extend", size: "small", disabled: true, reason: "延伸正在接入内核" },
            { id: "sketch:offset", label: "等距实体", icon: "offset", size: "small", disabled: true, reason: "等距正在接入内核" },
            { id: "sketch:transform", label: "移动/复制/旋转/缩放", icon: "move", size: "small", keywords: "move copy rotate scale" }, // W2-C
          ],
        },
        {
          stack: [
            { id: "sketch:convert", label: "转换实体引用", icon: "convert", size: "small", keywords: "关联 投影 外部引用 convert entities" },
            {
              id: "sketch:mirror",
              label: "镜像实体",
              icon: "mirror",
              size: "small",
              disabled: true,
              reason: "草图镜像正在接入内核",
              flyout: [
                { id: "sketch:mirror", label: "镜像实体", icon: "mirror" },
                { id: "sketch:dynamicMirror", label: "动态镜像实体", icon: "mirror" }, // W2-C
              ],
            },
            {
              id: "sketch:linearPattern",
              label: "线性草图阵列",
              icon: "pattern",
              size: "small",
              keywords: "linear circular sketch pattern",
              flyout: [
                { id: "sketch:linearPattern", label: "线性草图阵列", icon: "pattern" }, // W2-C
                { id: "sketch:circularPattern", label: "圆周草图阵列", icon: "circularPattern" }, // W2-C
              ],
            },
          ],
        },
        {
          stack: [
            { id: "sketch:fillet", label: "绘制圆角", icon: "sketchFillet", size: "small", disabled: true, reason: "草图圆角正在接入内核" },
            { id: "sketch:chamfer", label: "绘制倒角", icon: "sketchChamfer", size: "small", disabled: true, reason: "草图倒角正在接入内核" },
            { id: "sketch:block", label: "草图块", icon: "bodies", size: "small", keywords: "block make insert explode" }, // W2-C
          ],
        },
        {
          stack: [
            { id: "sketch:construction", label: "构造几何线", icon: "construction", size: "small" },
            { id: "sketch:checkProfile", label: "检查草图", icon: "check", size: "small", keywords: "闭合 自交 轮廓 端点 profile" },
            { id: "sketch:fullyDefine", label: "完全定义草图", icon: "relations", size: "small", keywords: "fully define sketch relations dimensions" }, // W2-C
            { id: "sketch:relations", label: "显示/删除关系", icon: "relations", size: "small" },
          ],
        },
      ],
    },
    {
      id: "sg-done",
      label: "完成",
      items: [
        { id: "sketch:finish", label: "退出草图", icon: "exitSketch", keywords: "finish exit sketch" },
        { id: "sketch:cancel", label: "放弃退出", icon: "cancel", keywords: "cancel discard sketch" },
      ],
    },
  ],
  evaluate: [
    {
      id: "eg-measure",
      label: "几何测量",
      items: [
        { id: "evaluate:measure", label: "测量", icon: "measure", keywords: "measure distance angle" },
        { id: "evaluate:mass", label: "质量属性", icon: "mass", keywords: "mass volume area center" },
        { id: "evaluate:section", label: "剖面视图", icon: "section", disabled: true, reason: "剖面视图正在接入视口", keywords: "section view" },
      ],
    },
    {
      id: "eg-diag",
      label: "诊断与表面评估",
      items: [
        { id: "evaluate:exact", label: "精确几何", icon: "mass", keywords: "OCCT B-Rep STEP IGES 体积" },
        { id: "evaluate:check", label: "检查几何体", icon: "check", keywords: "check geometry valid open edges" },
        // W2-B: Material Library, Draft Analysis, Zebra Stripes, Curvature Shading
        { id: "evaluate:material", label: "编辑材料", icon: "material", keywords: "material library steel aluminum density" },
        { id: "evaluate:draftAnalysis", label: "拔模分析", icon: "draftAnalysis", keywords: "draft analysis angle pull" },
        {
          stack: [
            { id: "evaluate:zebra", label: "斑马条纹", icon: "zebra", size: "small", keywords: "zebra stripes reflection" },
            { id: "evaluate:curvature", label: "曲率", icon: "curvature", size: "small", keywords: "curvature shading surface" },
          ],
        },
      ],
    },
  ],
  dimxpert: [
    {
      id: "dg-scheme",
      label: "方案与公差",
      items: [
        { id: "dimxpert:auto", label: "自动尺寸方案", icon: "dimxpert", keywords: "auto dimension scheme mbd pmi 自动尺寸" },
        { id: "dimxpert:size", label: "大小尺寸", icon: "dimension", keywords: "size diameter radius width thickness 大小尺寸" },
        { id: "dimxpert:location", label: "位置尺寸", icon: "measure", keywords: "location distance angle 位置尺寸" },
      ],
    },
    {
      id: "dg-gdt",
      label: "基准与形位公差",
      items: [
        { id: "dimxpert:datum", label: "基准", icon: "datumSym", keywords: "datum A B C 基准" },
        { id: "dimxpert:gdt", label: "几何公差", icon: "gdt", keywords: "gdt tolerance flatness position 几何公差 形位公差" },
      ],
    },
    {
      id: "dg-display",
      label: "状态与显示",
      items: [
        { id: "dimxpert:status", label: "显示公差状态", icon: "tolStatus", keywords: "tolerance status constrained 约束着色" },
        { id: "dimxpert:toggle", label: "显隐 3D 标注", icon: "eye", keywords: "show hide 3d pmi annotations" },
      ],
    },
  ],
  surfaces: [
    {
      id: "sfg-create",
      label: "生成曲面",
      items: [
        { id: "surface:extrude", label: "拉伸曲面", icon: "surfExtrude", keywords: "surface extrude 拉伸曲面" },
        { id: "surface:revolve", label: "旋转曲面", icon: "surfRevolve", keywords: "surface revolve 旋转曲面" },
        { id: "surface:sweep", label: "扫描曲面", icon: "surfSweep", keywords: "surface sweep 扫描曲面" },
        { id: "surface:loft", label: "放样曲面", icon: "surfLoft", keywords: "surface loft 放样曲面" },
        { id: "surface:planar", label: "平面区域", icon: "surfPlanar", keywords: "planar surface 平面区域" },
      ],
    },
    {
      id: "sfg-edit",
      label: "编辑曲面",
      items: [
        { id: "surface:offset", label: "等距曲面", icon: "surfOffset", keywords: "offset surface copy 等距曲面 复制曲面" },
        { id: "surface:trim", label: "剪裁曲面", icon: "surfTrim", keywords: "trim surface mutual 剪裁曲面" },
        { id: "surface:knit", label: "缝合曲面", icon: "surfKnit", keywords: "knit surface solid 缝合曲面 尝试形成实体" },
      ],
    },
    {
      id: "sfg-solid",
      label: "实体转换",
      items: [
        { id: "surface:thicken", label: "加厚", icon: "surfThicken", keywords: "thicken surface 加厚" },
        { id: "surface:cut", label: "使用曲面切除", icon: "surfCut", keywords: "cut with surface 使用曲面切除" },
      ],
    },
  ],
  sheetMetal: SHEET_METAL_COMMAND_GROUPS, // Sheet Metal
  weldments: WELDMENT_COMMAND_GROUPS, // W3-A: Weldments
  view: [
    {
      id: "vg-orient",
      label: "视角定向",
      items: [
        { id: "view:fit", label: "适合窗口", icon: "viewFit", hint: "F" },
        { id: "view:orient", label: "视图定向", icon: "viewOrient", hint: "Space" },
        {
          stack: [
            { id: "view:normalTo", label: "正视于", icon: "normalTo", size: "small", hint: "Ctrl+8" },
            { id: "view:prev", label: "上一视图", icon: "prevView", size: "small" },
          ],
        },
        {
          stack: [
            { id: "view:iso", label: "等轴测", icon: "viewOrient", size: "small", hint: "Ctrl+7" },
            { id: "view:front", label: "前视", icon: "plane", size: "small", hint: "Ctrl+1" },
          ],
        },
        {
          stack: [
            { id: "view:top", label: "上视", icon: "plane", size: "small", hint: "Ctrl+5" },
            { id: "view:right", label: "右视", icon: "plane", size: "small", hint: "Ctrl+4" },
          ],
        },
      ],
    },
    {
      id: "vg-style",
      label: "显示样式",
      items: [
        { id: "style:shadedEdges", label: "带边线上色", icon: "shadedEdges" },
        { id: "style:shaded", label: "上色", icon: "shaded" },
        {
          stack: [
            { id: "style:hlv", label: "消除隐藏线", icon: "hlv", size: "small" },
            { id: "style:hidden", label: "隐藏线可见", icon: "hidden", size: "small" },
          ],
        },
        { id: "style:wire", label: "线架图", icon: "wire" },
      ],
    },
    {
      id: "vg-vis",
      label: "隐藏/显示",
      items: [
        {
          stack: [
            { id: "vis:planes", label: "基准面", icon: "plane", size: "small" },
            { id: "vis:origin", label: "原点", icon: "origin", size: "small" },
          ],
        },
        {
          stack: [
            { id: "vis:sketches", label: "草图", icon: "sketch", size: "small" },
            { id: "vis:dimensions", label: "尺寸", icon: "dimension", size: "small" },
          ],
        },
      ],
    },
  ],
  assembly: [
    {
      id: "ag-comp",
      label: "零部件",
      items: [
        { id: "asm:insert", label: "插入零部件", icon: "insertComp", keywords: "insert component part subassembly" },
        { id: "asm:toolbox", label: "标准件库", icon: "library", keywords: "toolbox bolt screw nut washer bearing fastener iso gb" },
        { id: "asm:mate", label: "配合", icon: "mate", keywords: "mate coincident concentric distance gear screw hinge slot limit" },
      ],
    },
    {
      id: "ag-move",
      label: "移动与阵列",
      items: [
        { id: "asm:move", label: "移动/旋转", icon: "moveComp", keywords: "move rotate component drag" },
        {
          id: "asm:linearPattern",
          label: "零部件阵列",
          icon: "pattern",
          keywords: "linear circular driven component pattern",
          flyout: [
            { id: "asm:linearPattern", label: "线性零部件阵列", icon: "pattern" },
            { id: "asm:circularPattern", label: "圆周零部件阵列", icon: "circular" },
            { id: "asm:drivenPattern", label: "特征驱动零部件阵列", icon: "pattern" },
          ],
        },
        {
          stack: [
            { id: "asm:mirror", label: "镜像零部件", icon: "mirror", size: "small", keywords: "mirror component opposite hand" },
            { id: "asm:replace", label: "替换零部件", icon: "rebuild", size: "small", keywords: "replace component" },
            { id: "asm:copyWithMates", label: "随配合复制", icon: "mate", size: "small", keywords: "copy with mates" },
          ],
        },
      ],
    },
    {
      id: "ag-feat",
      label: "装配体特征",
      items: [
        {
          stack: [
            { id: "asm:extrudeCut", label: "装配体切除", icon: "extrudeCut", size: "small", keywords: "assembly extrude cut feature" },
            { id: "asm:holeSeries", label: "孔系列", icon: "hole", size: "small", keywords: "assembly hole series wizard" },
          ],
        },
      ],
    },
    {
      id: "ag-explode",
      label: "爆炸视图",
      items: [
        { id: "asm:explode", label: "爆炸视图", icon: "explode", keywords: "explode view step" },
        { id: "asm:toggleExplode", label: "爆炸/解除", icon: "rebuild", keywords: "explode collapse toggle" },
      ],
    },
    {
      id: "ag-eval",
      label: "检查与出图",
      items: [
        { id: "asm:interference", label: "干涉检查", icon: "interference", keywords: "interference clash collision" },
        {
          stack: [
            { id: "asm:clearance", label: "间隙验证", icon: "measure", size: "small", keywords: "clearance verification gap" },
            { id: "asm:holeAlignment", label: "孔对齐检查", icon: "hole", size: "small", keywords: "hole alignment concentricity" },
          ],
        },
        { id: "asm:makeDrawing", label: "生成工程图", icon: "drawingDoc", keywords: "make drawing from assembly" },
      ],
    },
  ],
  drawingLayout: [
    {
      id: "dlg-base",
      label: "基础视图",
      items: [
        { id: "drw:standard3", label: "标准三视图", icon: "drawingDoc", keywords: "standard 3 views orthographic" },
        { id: "drw:modelView", label: "模型视图", icon: "drawingView", keywords: "model view insert" },
      ],
    },
    {
      id: "dlg-derived",
      label: "派生视图",
      items: [
        { id: "drw:projected", label: "投影视图", icon: "projectedView", keywords: "projected view" },
        { id: "drw:auxiliary", label: "辅助视图", icon: "projectedView", keywords: "auxiliary view angled edge 辅助视图" }, // W2-E
        {
          id: "drw:section",
          label: "剖面视图",
          icon: "section",
          keywords: "section view cut offset half aligned 阶梯 半剖 旋转剖视",
          flyout: [ // W2-E
            { id: "drw:section", label: "直线剖面视图", icon: "section" },
            { id: "drw:sectionOffset", label: "阶梯剖视图", icon: "section" },
            { id: "drw:sectionHalf", label: "半剖视图", icon: "section" },
            { id: "drw:sectionAligned", label: "旋转剖视图", icon: "section" },
          ],
        },
        { id: "drw:detail", label: "局部视图", icon: "zoomArea", keywords: "detail view zoom" },
      ],
    },
    { // W2-E
      id: "dlg-advanced",
      label: "高级视图修饰",
      items: [
        { id: "drw:breakView", label: "断开视图", icon: "trim", keywords: "break view gap zigzag 断开视图" },
        { id: "drw:brokenOut", label: "局部剖视图", icon: "section", keywords: "broken out section depth 局部剖视图" },
        { id: "drw:cropView", label: "剪裁视图", icon: "zoomArea", keywords: "crop view clip 剪裁视图" },
        { id: "drw:altPos", label: "交替位置视图", icon: "drawingView", keywords: "alternate position phantom 交替位置视图" },
        { id: "drw:tangentEdges", label: "相切边显示", icon: "eye", keywords: "tangent edges visible phantom removed 相切边显示" },
      ],
    },
    {
      id: "dlg-export",
      label: "导出与缩放",
      items: [
        { id: "drw:exportBook", label: "全部图纸 PDF", icon: "export", keywords: "export pdf 打印 多页" },
        { id: "drw:fit", label: "整屏显示", icon: "viewFit", hint: "F" },
        {
          stack: [
            { id: "drw:exportPdf", label: "导出 PDF", icon: "export", size: "small", keywords: "export pdf 打印" },
            { id: "drw:exportSvg", label: "导出 SVG", icon: "export", size: "small", keywords: "export svg" },
            { id: "drw:exportDxf", label: "导出 DXF", icon: "export", size: "small", keywords: "export dxf" },
          ],
        },
      ],
    },
  ],
  annotation: [
    {
      id: "ann-dim",
      label: "尺寸与孔标注",
      items: [
        { id: "drw:dimension", label: "智能尺寸", icon: "dimension", keywords: "smart dimension 2d" },
        { id: "drw:importModelItems", label: "模型项目", icon: "dimension", keywords: "model items import sketch feature 模型项目" }, // W2-E
        { id: "drw:ordinateDim", label: "坐标尺寸", icon: "dimension", keywords: "ordinate dimension chain 尺寸链 坐标尺寸" }, // W2-E
        { id: "drw:chamferDim", label: "倒角尺寸", icon: "chamfer", keywords: "chamfer dimension C2 45 倒角尺寸" }, // W2-E
        { id: "drw:holeCallout", label: "孔标注", icon: "holeCallout", keywords: "hole callout thru counterbore countersink 孔标注" },
        { id: "drw:areaHatch", label: "区域剖面线", icon: "section", keywords: "area hatch fill solid steel aluminum crosshatch 区域剖面线" }, // W2-E
      ],
    },
    {
      id: "ann-gdt",
      label: "公差与制造符号",
      items: [
        { id: "drw:gdt", label: "形位公差", icon: "gdt", keywords: "gdt geometric tolerance frame 形位公差" },
        { id: "drw:datum", label: "基准特征", icon: "datumSym", keywords: "datum feature symbol A B C 基准" },
        { id: "drw:surfaceFinish", label: "表面粗糙度", icon: "surfaceFinish", keywords: "surface finish roughness Ra Rz 粗糙度" },
        { id: "drw:weld", label: "焊接符号", icon: "weld", keywords: "weld symbol fillet groove 焊接" },
      ],
    },
    {
      id: "ann-text",
      label: "文本与序号",
      items: [
        { id: "drw:note", label: "注释", icon: "note", keywords: "note text" },
        { id: "drw:balloon", label: "零件序号", icon: "balloon", keywords: "balloon callout" },
        { id: "drw:autoBalloon", label: "自动零件序号", icon: "autoBalloon", keywords: "auto balloon" },
      ],
    },
    {
      id: "ann-center",
      label: "中心线与表格",
      items: [
        { id: "drw:centermark", label: "中心符号线", icon: "centermark", keywords: "centermark circle" },
        {
          id: "drw:centerline",
          label: "中心线",
          icon: "centerline",
          keywords: "centerline axis 中心线",
          flyout: [
            { id: "drw:centerline", label: "手动中心线", icon: "centerline" },
            { id: "drw:autoCenterline", label: "自动中心线", icon: "centerline" },
          ],
        },
        { id: "drw:bom", label: "材料明细表", icon: "bomTable", keywords: "bom bill of materials table" },
        { id: "drw:holeTable", label: "孔表", icon: "holeTable", keywords: "hole table X Y coordinates 孔表" },
        { id: "drw:revisionTable", label: "修订表", icon: "revisionTable", keywords: "revision table rev 修订表" },
        { id: "drw:cutListTable", label: "焊件切割清单", icon: "cutListTable", keywords: "weldment cut list table 焊件 切割清单" }, // W3-A
      ],
    },
  ],
  sheetFormat: [
    {
      id: "sfg-sheet",
      label: "图纸格式",
      items: [
        { id: "drw:sheetProps", label: "图纸属性", icon: "sheetFormat", keywords: "sheet format size scale projection" },
        { id: "drw:editTitleBlock", label: "编辑标题栏", icon: "properties", keywords: "title block gb iso" },
        { id: "drw:addSheet", label: "添加图纸", icon: "new", keywords: "add sheet" },
      ],
    },
  ],
};

// Backward-compatible flat map of commands per tab
export const COMMANDS: Record<Tab, CommandSpec[]> = {
  features: flattenTab("features"),
  sketch: flattenTab("sketch"),
  evaluate: flattenTab("evaluate"),
  dimxpert: flattenTab("dimxpert"),
  surfaces: flattenTab("surfaces"),
  sheetMetal: flattenTab("sheetMetal"), // Sheet Metal
  weldments: flattenTab("weldments"), // W3-A: Weldments
  view: flattenTab("view"),
  assembly: flattenTab("assembly"),
  drawingLayout: flattenTab("drawingLayout"),
  annotation: flattenTab("annotation"),
  sheetFormat: flattenTab("sheetFormat"),
};

function flattenTab(tab: Tab): CommandSpec[] {
  const out: CommandSpec[] = [];
  for (const g of COMMAND_GROUPS[tab]) {
    for (const item of g.items) {
      if ("stack" in item) out.push(...item.stack);
      else out.push(item);
    }
  }
  return out;
}

function allSearchableCommands(): { tab: Tab; spec: CommandSpec }[] {
  const out: { tab: Tab; spec: CommandSpec }[] = [];
  const seen = new Set<string>();
  const add = (tab: Tab, spec: CommandSpec) => {
    if (seen.has(spec.id)) return;
    seen.add(spec.id);
    out.push({ tab, spec });
    for (const f of spec.flyout ?? []) {
      if (!seen.has(f.id)) {
        seen.add(f.id);
        out.push({ tab, spec: { id: f.id, label: f.label, icon: f.icon, hint: f.hint, disabled: spec.disabled, reason: spec.reason } });
      }
    }
  };
  (Object.keys(COMMAND_GROUPS) as Tab[]).forEach((t) => {
    for (const c of COMMANDS[t]) add(t, c);
  });
  return out;
}

// ---- UI State Options -----------------------------------------------------

export interface UIOptions {
  snapshot: SnapshotEx;
  tab: Tab;
  selected: string;
  selectedKeys?: string[];
  expandedKeys?: string[];
  filter: string;
  sketchTools: boolean;
  activeTool: string;
  propertyPanel: string;
  allowTabSwitchInSketch?: boolean;
  displayPaneOpen?: boolean;
  rollbackAfterId?: string | null;
  hiddenIds?: Set<string>;
  bodyAppearances?: Record<string, string>;
  units?: UnitSystem;
  displayStyle?: DisplayStyle;
  visibility?: VisibilityFlags;
  enabledCommands?: Set<string>;
  disabledReasons?: Record<string, string>;
}

// ---- Floating Popup Lifecycle ---------------------------------------------

let activeFloatingEls: HTMLElement[] = [];
const activeFloatingCleanups = new Map<HTMLElement, () => void>();
let globalDismissBound = false;

export function hideAllPopups() {
  const els = [...activeFloatingEls];
  activeFloatingEls = [];
  for (const el of els) {
    const cleanup = activeFloatingCleanups.get(el);
    activeFloatingCleanups.delete(el);
    if (cleanup) cleanup();
    else el.remove();
  }
  document.querySelectorAll(".menu-btn.open").forEach((b) => b.classList.remove("open"));
}

function ensureGlobalDismiss() {
  if (globalDismissBound) return;
  globalDismissBound = true;
  // Use capture phase so dismissal runs BEFORE target handlers (e.g. <canvas>
  // pointerdown mounting .dim-popover), preventing same-click self-dismissal.
  document.addEventListener(
    "pointerdown",
    (e) => {
      const t = e.target as HTMLElement | null;
      if (!t) return;
      if (t.closest(".sw-popover, .menubar, .cmd-flyout-trigger, .htool, .cmd-search-wrap, .stat-unit-wrap")) return;
      hideAllPopups();
      const sr = document.querySelector<HTMLElement>("#cmd-search-results");
      if (sr) sr.hidden = true;
      const up = document.querySelector<HTMLElement>("#unit-popup");
      if (up) up.hidden = true;
    },
    true,
  );
}

function mountPopup(el: HTMLElement, x: number, y: number, margin = 8, onDismiss?: () => void): HTMLElement {
  ensureGlobalDismiss();
  el.classList.add("sw-popover");
  document.body.appendChild(el);
  activeFloatingEls.push(el);
  if (onDismiss) activeFloatingCleanups.set(el, onDismiss);
  const r = el.getBoundingClientRect();
  const clampedX = Math.max(margin, Math.min(window.innerWidth - r.width - margin, x));
  const clampedY = Math.max(margin, Math.min(window.innerHeight - r.height - margin, y));
  el.style.left = `${clampedX}px`;
  el.style.top = `${clampedY}px`;
  return el;
}

// ---- Top Menu Bar, QAT & Command Search -----------------------------------

export interface TopBarState {
  snapshot: SnapshotEx;
  displayStyle: DisplayStyle;
  visibility: VisibilityFlags;
  needsRebuild?: boolean;
  platform?: string;
  frameless?: boolean;
}

const MENUBAR_MENUS: { id: string; label: string; items: ContextMenuItem[] }[] = [
  {
    id: "file",
    label: "文件(F)",
    items: [
      { id: "newDialog", label: "新建文件…", icon: "new", shortcut: "Ctrl+N" },
      { id: "open", label: "打开…", icon: "open", shortcut: "Ctrl+O" },
      { id: "recover", label: "恢复文档…", icon: "open" },
      { separator: true },
      { id: "doc:makeAssembly", label: "从零件制作装配体", icon: "assemblyDoc" },
      { id: "doc:makeDrawing", label: "从当前文档制作工程图", icon: "drawingDoc" },
      { separator: true },
      { id: "save", label: "保存", icon: "save", shortcut: "Ctrl+S" },
      { id: "saveAs", label: "另存为…", icon: "save", shortcut: "Ctrl+Shift+S" },
      { separator: true },
      { id: "exportStl", label: "导出 STL 网格…", icon: "export" },
      { id: "export:step-exact", label: "导出精确 STEP…", icon: "export" },
      { id: "export:iges", label: "导出精确 IGES…", icon: "export" },
      { id: "export:step", label: "导出网格 STEP (AP214)…", icon: "export" },
      { id: "export:obj", label: "导出 OBJ…", icon: "export" },
      { id: "export:3mf", label: "导出 3MF…", icon: "export" },
      { separator: true },
      { id: "drw:exportSvg", label: "导出工程图 SVG…", icon: "export" },
      { id: "drw:exportDxf", label: "导出工程图 DXF…", icon: "export" },
    ],
  },
  {
    id: "edit",
    label: "编辑(E)",
    items: [
      { id: "undo", label: "撤销", icon: "undo", shortcut: "Ctrl+Z" },
      { id: "redo", label: "重做", icon: "redo", shortcut: "Ctrl+Shift+Z" },
      { separator: true },
      { id: "rebuild", label: "重建模型", icon: "rebuild", shortcut: "Ctrl+B" },
      { id: "forceRebuild", label: "强制重建", icon: "rebuild", shortcut: "Ctrl+Q" },
      { id: "edit:delete", label: "删除所选", icon: "trash", shortcut: "Del", danger: true },
    ],
  },
  {
    id: "view",
    label: "视图(V)",
    items: [
      { id: "view:orient", label: "视图定向…", icon: "viewOrient", shortcut: "Space" },
      { id: "view:fit", label: "适合窗口", icon: "viewFit", shortcut: "F" },
      { id: "view:normalTo", label: "正视于", icon: "normalTo", shortcut: "Ctrl+8" },
      { separator: true },
      { id: "view:front", label: "前视", icon: "plane", shortcut: "Ctrl+1" },
      { id: "view:back", label: "后视", icon: "plane", shortcut: "Ctrl+2" },
      { id: "view:left", label: "左视", icon: "plane", shortcut: "Ctrl+3" },
      { id: "view:right", label: "右视", icon: "plane", shortcut: "Ctrl+4" },
      { id: "view:top", label: "上视", icon: "plane", shortcut: "Ctrl+5" },
      { id: "view:bottom", label: "下视", icon: "plane", shortcut: "Ctrl+6" },
      { id: "view:iso", label: "等轴测", icon: "viewOrient", shortcut: "Ctrl+7" },
      { separator: true },
      { id: "style:shadedEdges", label: "带边线上色", icon: "shadedEdges" },
      { id: "style:shaded", label: "上色", icon: "shaded" },
      { id: "style:hlv", label: "消除隐藏线", icon: "hlv" },
      { id: "style:hidden", label: "隐藏线可见", icon: "hidden" },
      { id: "style:wire", label: "线架图", icon: "wire" },
    ],
  },
  {
    id: "insert",
    label: "插入(I)",
    items: [
      { id: "sketch:new", label: "草图绘制", icon: "sketch" },
      { separator: true },
      { id: "feature:extrude", label: "凸台/基体 → 拉伸", icon: "extrude" },
      { id: "feature:revolve", label: "凸台/基体 → 旋转", icon: "revolve" },
      { id: "feature:sweep", label: "凸台/基体 → 扫描", icon: "sweep" },
      { id: "feature:loft", label: "凸台/基体 → 放样", icon: "loft" },
      { separator: true },
      { id: "feature:extrudeCut", label: "切除 → 拉伸切除", icon: "extrudeCut" },
      { id: "feature:revolveCut", label: "切除 → 旋转切除", icon: "revolveCut" },
      { id: "feature:hole", label: "特征 → 异型孔向导", icon: "hole" },
      { separator: true },
      { id: "feature:fillet", label: "特征 → 圆角", icon: "fillet", shortcut: "Ctrl+Alt+F" },
      { id: "feature:chamfer", label: "特征 → 倒角", icon: "chamfer", shortcut: "Ctrl+Alt+C" },
      { id: "feature:shell", label: "特征 → 抽壳", icon: "shell" },
      { id: "feature:pattern", label: "阵列/镜像 → 线性阵列", icon: "pattern" },
      { id: "feature:circular", label: "阵列/镜像 → 圆周阵列", icon: "circular" },
      { id: "feature:mirror", label: "阵列/镜像 → 镜像", icon: "mirror" },
    ],
  },
  {
    id: "tools",
    label: "工具(T)",
    items: [
      { id: "sketch:line", label: "草图绘制实体 → 直线", icon: "line", shortcut: "L" },
      { id: "sketch:rect", label: "草图绘制实体 → 矩形", icon: "rect", shortcut: "R" },
      { id: "sketch:circle", label: "草图绘制实体 → 圆", icon: "circle", shortcut: "C" },
      { id: "sketch:arc", label: "草图绘制实体 → 圆弧", icon: "arc", shortcut: "A" },
      { id: "sketch:dimension", label: "尺寸 → 智能尺寸", icon: "dimension" },
      { separator: true },
      { id: "evaluate:measure", label: "评估 → 测量", icon: "measure" },
      { id: "evaluate:mass", label: "评估 → 质量属性", icon: "mass" },
      { id: "evaluate:section", label: "剖面视图", icon: "section" },
    ],
  },
  {
    id: "window",
    label: "窗口(W)",
    items: [
      { id: "view:fit", label: "重绘并适合窗口", icon: "viewFit", shortcut: "F" },
      { id: "taskpane:appearances", label: "打开外观与布景", icon: "appearance" },
      { id: "taskpane:views", label: "打开视图调色板", icon: "palette" },
    ],
  },
  {
    id: "help",
    label: "帮助(H)",
    items: [
      { id: "help:shortcuts", label: "SolidWorks 快捷键参考", icon: "help" },
      { id: "help:about", label: "关于 openSolid", icon: "logo" },
    ],
  },
];

let topbarInitialized = false;
let latestTopBar: TopBarState;
function exactUnavailable(s: SnapshotEx): string {
  if (s.docType !== "part") return "请切换至零件文档";
  if (!s.exactAvailable) return "此安装未包含 OCCT 精确几何组件";
  if (s.sketch) return "请先结束草图编辑";
  if (!s.bodies.length) return "当前零件尚无实体";
  return "";
}

export function renderTopBar(state: TopBarState, onCommand: (cmd: string) => void) {
  latestTopBar = state;
  const docType = state.snapshot.docType || "part";
  const app = document.querySelector<HTMLElement>("#app");
  if (app) {
    app.dataset.doctype = docType;
    app.dataset.mode = docType === "drawing" ? "drawing" : docType === "assembly" ? "assembly" : state.snapshot.sketch ? "sketch" : "part";
    app.dataset.platform = state.platform ?? state.snapshot.platform ?? "";
    if (state.frameless) app.dataset.frameless = "true";
  }

  const badge = document.querySelector<HTMLElement>("#doc-badge");
  if (badge) {
    badge.textContent =
      docType === "drawing"
        ? "工程图"
        : docType === "assembly"
          ? "装配体"
          : state.snapshot.sketch
            ? "草图"
            : "零件";
  }
  const docName = document.querySelector<HTMLElement>("#doc-name");
  if (docName) docName.textContent = state.snapshot.title || (docType === "assembly" ? "装配体1" : docType === "drawing" ? "工程图1" : "零件1");
  const dirty = document.querySelector<HTMLElement>("#doc-dirty");
  if (dirty) dirty.hidden = !state.snapshot.dirty;

  const setBtnIcon = (sel: string, ic: string) => {
    const b = document.querySelector<HTMLButtonElement>(sel);
    if (b && !b.dataset.iconSet) {
      b.innerHTML = icon(ic);
      b.dataset.iconSet = "1";
    }
    return b;
  };
  setBtnIcon("#tb-new", "new");
  setBtnIcon("#tb-open", "open");
  setBtnIcon("#tb-save", "save");
  const undoBtn = setBtnIcon("#tb-undo", "undo");
  if (undoBtn) {
    undoBtn.disabled = !state.snapshot.canUndo;
    undoBtn.title = state.snapshot.undoLabel ? `撤销 ${state.snapshot.undoLabel} (Ctrl+Z)` : "撤销 (Ctrl+Z)";
  }
  const redoBtn = setBtnIcon("#tb-redo", "redo");
  if (redoBtn) {
    redoBtn.disabled = !state.snapshot.canRedo;
    redoBtn.title = state.snapshot.redoLabel ? `重做 ${state.snapshot.redoLabel} (Ctrl+Shift+Z)` : "重做 (Ctrl+Shift+Z)";
  }
  const rebuildBtn = setBtnIcon("#tb-rebuild", "rebuild");
  if (rebuildBtn) rebuildBtn.classList.toggle("needs-rebuild", !!state.needsRebuild);
  setBtnIcon("#tb-export", "export");

  if (topbarInitialized) return;
  topbarInitialized = true;

  const menubar = document.querySelector<HTMLElement>("#menubar");
  if (menubar) {
    menubar.replaceChildren();
    const openMenu = (m: (typeof MENUBAR_MENUS)[number], btn: HTMLButtonElement) => {
      hideAllPopups();
      btn.classList.add("open");
      const r = btn.getBoundingClientRect();
      const items = m.items.map((it) => {
        if (it.id === "export:step-exact" || it.id === "export:iges") {
          const reason = exactUnavailable(latestTopBar.snapshot);
          return { ...it, disabled: !!reason, reason };
        }
        if (it.id?.startsWith("style:")) {
          return { ...it, checked: it.id === `style:${latestTopBar.displayStyle}` };
        }
        return it;
      });
      showContextMenu(items, r.left, r.bottom + 2, onCommand, "menu-dropdown");
    };
    for (const m of MENUBAR_MENUS) {
      const btn = document.createElement("button");
      btn.className = "menu-btn";
      btn.textContent = m.label;
      btn.addEventListener("click", (e) => {
        e.stopPropagation();
        if (btn.classList.contains("open")) {
          hideAllPopups();
          return;
        }
        openMenu(m, btn);
      });
      btn.addEventListener("pointerenter", () => {
        if (document.querySelector(".menubar .menu-btn.open") && !btn.classList.contains("open")) {
          openMenu(m, btn);
        }
      });
      menubar.appendChild(btn);
    }
  }

  for (const b of document.querySelectorAll<HTMLButtonElement>("#qat [data-command], #tb-help[data-command]")) {
    b.addEventListener("click", () => {
      if (!b.disabled && b.dataset.command) onCommand(b.dataset.command);
    });
  }

  bindCommandSearch(onCommand);
}

function bindCommandSearch(onCommand: (cmd: string) => void) {
  const input = document.querySelector<HTMLInputElement>("#cmd-search");
  const results = document.querySelector<HTMLElement>("#cmd-search-results");
  if (!input || !results) return;

  let activeIdx = 0;
  let matches: { tab: Tab; spec: CommandSpec }[] = [];

  const renderResults = () => {
    const q = input.value.trim().toLowerCase();
    if (!q) {
      results.hidden = true;
      results.replaceChildren();
      return;
    }
    matches = allSearchableCommands()
      .filter(({ spec }) => {
        const hay = `${spec.label} ${spec.id} ${spec.keywords ?? ""} ${spec.hint ?? ""}`.toLowerCase();
        return hay.includes(q);
      })
      .slice(0, 12);
    activeIdx = Math.min(activeIdx, Math.max(0, matches.length - 1));
    results.replaceChildren();
    if (matches.length === 0) {
      const empty = document.createElement("div");
      empty.className = "pm-note";
      empty.style.padding = "6px 8px";
      empty.textContent = `未找到与“${input.value}”匹配的命令`;
      results.appendChild(empty);
      results.hidden = false;
      return;
    }
    matches.forEach((m, i) => {
      const row = document.createElement("div");
      row.className = `csr-item ${i === activeIdx ? "active" : ""} ${m.spec.disabled ? "disabled" : ""}`;
      row.innerHTML = `${icon(m.spec.icon)}<span>${escapeHTML(m.spec.label)}</span>${m.spec.hint ? `<span class="csr-key">${escapeHTML(m.spec.hint)}</span>` : ""}<span class="csr-cat">${TAB_LABELS[m.tab]}</span>`;
      row.addEventListener("pointerdown", (e) => {
        e.preventDefault();
        if (m.spec.disabled) return;
        results.hidden = true;
        input.value = "";
        input.blur();
        onCommand(m.spec.id);
      });
      results.appendChild(row);
    });
    results.hidden = false;
  };

  input.addEventListener("input", () => {
    activeIdx = 0;
    renderResults();
  });
  input.addEventListener("focus", () => {
    if (input.value.trim()) renderResults();
  });
  input.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      if (matches.length) activeIdx = (activeIdx + 1) % matches.length;
      renderResults();
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      if (matches.length) activeIdx = (activeIdx - 1 + matches.length) % matches.length;
      renderResults();
    } else if (e.key === "Enter") {
      e.preventDefault();
      const hit = matches[activeIdx];
      if (hit && !hit.spec.disabled) {
        results.hidden = true;
        input.value = "";
        input.blur();
        onCommand(hit.spec.id);
      }
    } else if (e.key === "Escape") {
      results.hidden = true;
      input.value = "";
      input.blur();
    }
  });
}

export function focusCommandSearch() {
  const input = document.querySelector<HTMLInputElement>("#cmd-search");
  if (!input) return;
  input.focus();
  input.select();
}

// ---- CommandManager -------------------------------------------------------

export function renderCommandBar(
  root: HTMLElement,
  tabsRoot: HTMLElement,
  opts: UIOptions,
  onCommand?: (id: string) => void,
) {
  const docType = opts.snapshot.docType || "part";
  const sketchOpen = docType === "part" && !!opts.snapshot.sketch;
  const visibleTabs: Tab[] =
    docType === "assembly"
      ? ["assembly", "evaluate", "view"]
      : docType === "drawing"
        ? ["drawingLayout", "annotation", "sheetFormat"]
        : ["features", "sketch", "sheetMetal", "weldments", "evaluate", "dimxpert", "surfaces", "view"]; // Sheet Metal + W3-A

  const preferredTab: Tab = opts.allowTabSwitchInSketch ? opts.tab : sketchOpen ? "sketch" : opts.tab;
  const activeTab: Tab = visibleTabs.includes(preferredTab) ? preferredTab : visibleTabs[0]!;

  visibleTabs.forEach((tab) => {
    const b = document.createElement("button");
    b.className = `tab ${activeTab === tab ? "active" : ""} ${sketchOpen && tab === "sketch" ? "sketch-live" : ""}`;
    b.textContent = TAB_LABELS[tab];
    b.dataset.tab = tab;
    tabsRoot.appendChild(b);
  });

  const tabsStatus = document.querySelector<HTMLElement>("#tabs-status");
  if (tabsStatus) {
    if (sketchOpen && opts.snapshot.sketch) {
      tabsStatus.hidden = false;
      tabsStatus.innerHTML = `<span class="sketch-live-pill">正在编辑 ${escapeHTML(opts.snapshot.sketch.name)} <button type="button" class="sketch-live-exit" data-command="sketch:finish">退出草图</button></span>`;
      tabsStatus.querySelector<HTMLElement>(".sketch-live-exit")?.addEventListener("click", () => {
        onCommand?.("sketch:finish");
      });
    } else if (docType === "assembly" && opts.snapshot.assembly && opts.snapshot.assembly.explodeFactor > 0.01) {
      const pct = Math.round(opts.snapshot.assembly.explodeFactor * 100);
      tabsStatus.hidden = false;
      tabsStatus.innerHTML = `<span class="sketch-live-pill">爆炸状态 ${pct}% <button type="button" class="sketch-live-exit" data-command="asm:toggleExplode">解除爆炸</button></span>`;
      tabsStatus.querySelector<HTMLElement>(".sketch-live-exit")?.addEventListener("click", () => {
        onCommand?.("asm:toggleExplode");
      });
    } else if (docType === "part" && opts.snapshot.sheetMetal?.flattened) { // Sheet Metal
      tabsStatus.hidden = false;
      tabsStatus.innerHTML = `<span class="sketch-live-pill">平板型式（展平中） <button type="button" class="sketch-live-exit" data-command="sheet:flatten">退出展平</button></span>`;
      tabsStatus.querySelector<HTMLElement>(".sketch-live-exit")?.addEventListener("click", () => {
        onCommand?.("sheet:flatten");
      });
    } else {
      tabsStatus.hidden = true;
      tabsStatus.replaceChildren();
    }
  }

  let groups = COMMAND_GROUPS[activeTab];
  if (docType === "assembly" && activeTab === "evaluate") {
    groups = [
      {
        id: "eg-asm-check",
        label: "装配体检查",
        items: [
          { id: "asm:interference", label: "干涉检查", icon: "interference", keywords: "interference clash" },
        ],
      },
      ...groups,
    ];
  }

  for (const grp of groups) {
    const groupEl = document.createElement("div");
    groupEl.className = "cmd-group";
    const itemsEl = document.createElement("div");
    itemsEl.className = "cmd-group-items";

    for (const entry of grp.items) {
      if ("stack" in entry) {
        const stackEl = document.createElement("div");
        stackEl.className = "cmd-stack";
        for (const spec of entry.stack) {
          stackEl.appendChild(makeSmallCmdBtn(spec, opts));
        }
        itemsEl.appendChild(stackEl);
      } else {
        itemsEl.appendChild(makeLargeCmdBtn(entry, opts, onCommand));
      }
    }

    const labelEl = document.createElement("div");
    labelEl.className = "cmd-group-label";
    labelEl.textContent = grp.label;
    groupEl.append(itemsEl, labelEl);
    root.appendChild(groupEl);
  }
}

function resolveCommandDisabled(spec: CommandSpec, opts: UIOptions): { disabled: boolean; reason?: string } {
  if (spec.id === "sketch:convert") {
    const reason = !opts.snapshot?.sketch ? "请先编辑草图" : !opts.snapshot.bodies?.length ? "当前没有可转换的实体" : undefined;
    return { disabled: !!reason, reason };
  }
  if (spec.id === "evaluate:exact") {
    const reason = exactUnavailable(opts.snapshot);
    return { disabled: !!reason, reason };
  }
  if (opts.enabledCommands?.has(spec.id)) return { disabled: false };
  if (opts.disabledReasons && spec.id in opts.disabledReasons) {
    const r = opts.disabledReasons[spec.id];
    return r ? { disabled: true, reason: r } : { disabled: false };
  }
  return { disabled: !!spec.disabled, reason: spec.reason };
}

function activeFlyoutVariant(spec: CommandSpec, opts: UIOptions): CommandFlyoutItem | null {
  if (!spec.flyout?.length) return null;
  for (const f of spec.flyout) {
    if (opts.activeTool && f.id === `sketch:${opts.activeTool}`) return f;
    if (opts.propertyPanel && f.id === `feature:${opts.propertyPanel}`) return f;
  }
  return null;
}

function isCommandActive(spec: CommandSpec, opts: UIOptions): boolean {
  if (opts.activeTool && (spec.id === `sketch:${opts.activeTool}` || spec.id === `drw:${opts.activeTool}` || spec.id === opts.activeTool)) return true;
  if (opts.propertyPanel && (spec.id === `feature:${opts.propertyPanel}` || spec.id === `asm:${opts.propertyPanel}` || spec.id === `drw:${opts.propertyPanel}` || spec.id === opts.propertyPanel)) return true;
  if (activeFlyoutVariant(spec, opts)) return true;
  if (opts.displayStyle && spec.id === `style:${opts.displayStyle}`) return true;
  if (spec.id === "sketch:new" && !!opts.snapshot.sketch) return true;
  if (spec.id === "asm:toggleExplode" && (opts.snapshot.assembly?.explodeFactor ?? 0) > 0.01) return true;
  if (opts.visibility && spec.id.startsWith("vis:")) {
    const k = spec.id.split(":")[1] as keyof VisibilityFlags;
    return !!opts.visibility[k];
  }
  return false;
}

function makeLargeCmdBtn(spec: CommandSpec, opts: UIOptions, onCommand?: (id: string) => void): HTMLElement {
  const { disabled, reason } = resolveCommandDisabled(spec, opts);
  const variant = activeFlyoutVariant(spec, opts);
  const active = isCommandActive(spec, opts);
  const effectiveId = variant?.id ?? spec.id;
  const effectiveIcon = variant?.icon ?? spec.icon;
  const effectiveLabel = spec.id === "sketch:new" && opts.snapshot.sketch ? "草图激活" : (variant?.label ?? spec.label);
  const wrap = document.createElement("div");
  wrap.className = `cmd-wrap ${active ? "active" : ""} ${disabled ? "disabled" : ""}`;

  const b = document.createElement("button");
  b.className = `cmd ${active ? "active" : ""}`;
  if (disabled) b.disabled = true;
  b.dataset.command = effectiveId;
  b.title = disabled ? `${effectiveLabel} — ${reason ?? "尚未实现"}` : spec.hint ? `${effectiveLabel} (${spec.hint})` : effectiveLabel;
  b.innerHTML = `${icon(effectiveIcon)}<span>${escapeHTML(effectiveLabel)}</span>`;
  wrap.appendChild(b);

  if (spec.flyout?.length) {
    const care = document.createElement("button");
    care.className = "cmd-flyout-trigger";
    care.type = "button";
    care.textContent = "▾";
    care.title = `${spec.label} 选项`;
    if (disabled) care.disabled = true;
    care.addEventListener("click", (e) => {
      e.stopPropagation();
      hideAllPopups();
      const r = wrap.getBoundingClientRect();
      const items: ContextMenuItem[] = spec.flyout!.map((f) => ({
        id: f.id,
        label: f.label,
        icon: f.icon,
        shortcut: f.hint,
        disabled: resolveCommandDisabled({ ...spec, id: f.id }, opts).disabled,
      }));
      showContextMenu(items, r.left, r.bottom + 2, (cmdId) => {
        if (onCommand) onCommand(cmdId);
        else {
          b.dataset.command = cmdId;
          b.click();
        }
      }, "flyout-menu");
    });
    wrap.appendChild(care);
  }
  return wrap;
}

function makeSmallCmdBtn(spec: CommandSpec, opts: UIOptions): HTMLButtonElement {
  const { disabled, reason } = resolveCommandDisabled(spec, opts);
  const active = isCommandActive(spec, opts);
  const b = document.createElement("button");
  b.className = `cmd-sm ${active ? "active" : ""}`;
  if (disabled) b.disabled = true;
  b.dataset.command = spec.id;
  b.title = disabled ? `${spec.label} — ${reason ?? "尚未实现"}` : spec.hint ? `${spec.label} (${spec.hint})` : spec.label;
  b.innerHTML = `${icon(spec.icon)}<span>${escapeHTML(spec.label)}</span>`;
  return b;
}

// ---- Left Manager Tabs, Splitter & Auxiliary Tabs -------------------------

export interface ManagerTabHandlers {
  switchTab(panel: ManagerTab): void;
  toggleDisplayPane(): void;
}

let managerTabsInit = false;

export function renderManagerTabs(activePanel: ManagerTab, displayPaneOpen: boolean, handlers: ManagerTabHandlers) {
  const tabs: [ManagerTab, string, string][] = [
    ["tree", "treeMgr", "FeatureManager 设计树"],
    ["props", "propMgr", "PropertyManager 属性管理器"],
    ["config", "config", "ConfigurationManager 配置"],
    ["dimxpert", "dimxpert", "DimXpertManager 尺寸"],
    ["display", "displayMgr", "DisplayManager 外观与布景"],
  ];
  for (const [id, ic, title] of tabs) {
    const b = document.querySelector<HTMLButtonElement>(`.mtab[data-panel="${id}"]`);
    if (!b) continue;
    if (!b.dataset.iconSet) {
      b.innerHTML = icon(ic);
      b.title = title;
      b.dataset.iconSet = "1";
    }
    b.classList.toggle("active", activePanel === id);
  }
  const dpBtn = document.querySelector<HTMLButtonElement>("#display-pane-toggle");
  if (dpBtn) {
    dpBtn.textContent = displayPaneOpen ? "<" : ">";
    dpBtn.classList.toggle("open", displayPaneOpen);
    dpBtn.setAttribute("aria-expanded", String(displayPaneOpen));
  }
  const mgr = document.querySelector<HTMLElement>("#manager");
  mgr?.classList.toggle("display-pane-open", displayPaneOpen);
  const dpHead = document.querySelector<HTMLElement>("#dp-header");
  if (dpHead) dpHead.hidden = !displayPaneOpen;

  const panels: ManagerTab[] = ["tree", "props", "config", "dimxpert", "display"];
  for (const p of panels) {
    const el = document.querySelector<HTMLElement>(`#panel-${p}`);
    if (el) el.hidden = activePanel !== p;
  }

  if (managerTabsInit) return;
  managerTabsInit = true;
  document.querySelectorAll<HTMLButtonElement>(".mtab").forEach((b) => {
    b.addEventListener("click", () => handlers.switchTab(b.dataset.panel as ManagerTab));
  });
  dpBtn?.addEventListener("click", () => handlers.toggleDisplayPane());
}

export function initManagerResizer(
  resizerEl = document.querySelector<HTMLElement>("#manager-resizer"),
  managerEl = document.querySelector<HTMLElement>("#manager"),
  collapseBtn = document.querySelector<HTMLButtonElement>("#manager-collapse"),
) {
  if (!resizerEl || !managerEl || resizerEl.dataset.bound) return;
  resizerEl.dataset.bound = "1";

  let dragging = false;
  let startX = 0;
  let startW = 268;
  let requestedWidth = 268;
  let resizeFrame: number | null = null;
  const applyWidth = () => {
    resizeFrame = null;
    managerEl.classList.remove("collapsed");
    managerEl.style.width = `${requestedWidth}px`;
  };

  resizerEl.addEventListener("pointerdown", (e) => {
    if (e.target === collapseBtn) return;
    dragging = true;
    startX = e.clientX;
    startW = managerEl.getBoundingClientRect().width || 268;
    resizerEl.classList.add("active");
    resizerEl.setPointerCapture(e.pointerId);
  });
  resizerEl.addEventListener("pointermove", (e) => {
    if (!dragging) return;
    const w = Math.max(210, Math.min(480, startW + (e.clientX - startX)));
    requestedWidth = Math.round(w);
    if (resizeFrame === null) resizeFrame = requestAnimationFrame(applyWidth);
  });
  const endDrag = () => {
    if (!dragging) return;
    dragging = false;
    if (resizeFrame !== null) {
      cancelAnimationFrame(resizeFrame);
      applyWidth();
    }
    resizerEl.classList.remove("active");
  };
  resizerEl.addEventListener("pointerup", endDrag);
  resizerEl.addEventListener("pointercancel", endDrag);
  resizerEl.addEventListener("dblclick", (e) => {
    if (e.target === collapseBtn) return;
    managerEl.classList.remove("collapsed");
    managerEl.style.removeProperty("width");
  });

  collapseBtn?.addEventListener("click", (e) => {
    e.stopPropagation();
    const collapsed = managerEl.classList.toggle("collapsed");
    collapseBtn.textContent = collapsed ? "▸" : "◂";
  });
}

// ---- FeatureManager Design Tree, Display Pane & Rollback Bar -------------

export interface TreeHandlers {
  select(id: string, kind: string, additive?: boolean): void;
  activate?(id: string, kind: string): void;
  editSketch(id: string): void;
  editFeature?(id: string): void;
  beginSketch(plane: string): void;
  deleteNode(id: string, kind: string): void;
  toggleSuppress(id: string): void;
  renameNode?(id: string, kind: string, newName: string): void;
  toggleExpand?(key: string): void;
  toggleVisibility?(id: string, kind: string): void;
  cycleAppearance?(id: string, kind: string): void;
  setRollback?(afterFeatureId: string): void;
  contextMenu?(id: string, kind: string, clientX: number, clientY: number): void;
  normalTo?(id: string, kind: string): void;
}

const localExpanded = new Set<string>(["bodies"]);

export function renderTree(root: HTMLElement, opts: UIOptions, handlers: TreeHandlers) {
  root.replaceChildren();
  const snap = opts.snapshot;
  const filter = opts.filter.trim().toLowerCase();
  const expanded = opts.expandedKeys ? new Set(opts.expandedKeys) : localExpanded;
  const hidden = new Set<string>([...(opts.hiddenIds ?? []), ...(snap.hiddenIds ?? [])]);
  const dpOpen = !!opts.displayPaneOpen;
  const selectedSet = new Set(opts.selectedKeys?.length ? opts.selectedKeys : opts.selected ? [opts.selected] : []);
  const isSel = (key: string, id: string) => selectedSet.has(key) || selectedSet.has(id);

  // 1. Root Part node (fixes literal "logo" bug using proper CAD SVG icon)
  const title = snap.title || "零件1";
  addTreeNode(root, {
    depth: 0,
    iconName: "logo",
    label: `${title} (默认)`,
    key: "part",
    selected: isSel("part", "part"),
    dpOpen,
    hiddenIds: hidden,
    expanded,
  }, opts, handlers);

  // 2. Standard SolidWorks top folders & material
  if (!filter) {
    addTreeNode(root, {
      depth: 1, iconName: "folder", label: "注解", key: "folder:annotations",
      selected: isSel("folder:annotations", "annotations"), dpOpen: false, hiddenIds: hidden, expanded,
    }, opts, handlers);
    addTreeNode(root, {
      depth: 1, iconName: "material", label: snap.material ? `材质 <${snap.material.nameZh}>` : "材质 <未指定>", key: "material", // W2-B
      selected: isSel("material", "material"), dpOpen: false, hiddenIds: hidden, expanded,
    }, opts, handlers);
  }

  // 3. Standard Planes & Origin
  for (const plane of ["Front", "Top", "Right"]) {
    const label = planeName(plane);
    if (filter && !label.toLowerCase().includes(filter)) continue;
    addTreeNode(root, {
      depth: 1,
      iconName: "plane",
      label,
      badge: hidden.has(`plane:${plane}`) ? "隐藏" : "",
      key: `plane:${plane}`,
      selected: isSel(`plane:${plane}`, plane),
      dpOpen,
      hiddenIds: hidden,
      expanded,
    }, opts, handlers);
  }

  for (const rp of snap.refPlanes ?? []) {
    if (filter && !rp.name.toLowerCase().includes(filter)) continue;
    addTreeNode(root, {
      depth: 1, iconName: "refPlane", label: rp.name, key: `refPlane:${rp.id}`,
      error: !!rp.error, badge: rp.error ? "!" : "", badgeClass: "err", tooltip: rp.error,
      selected: isSel(`refPlane:${rp.id}`, rp.id), dpOpen, hiddenIds: hidden, expanded,
    }, opts, handlers);
  }

  for (const ra of snap.refAxes ?? []) {
    if (filter && !ra.name.toLowerCase().includes(filter)) continue;
    addTreeNode(root, {
      depth: 1, iconName: "refAxis", label: ra.name, key: `refAxis:${ra.id}`,
      error: !!ra.error, badge: ra.error ? "!" : "", badgeClass: "err", tooltip: ra.error,
      selected: isSel(`refAxis:${ra.id}`, ra.id), dpOpen, hiddenIds: hidden, expanded,
    }, opts, handlers);
  }

  for (const pt of snap.refPoints ?? []) {
    if (filter && !pt.name.toLowerCase().includes(filter)) continue;
    const ptHidden = !!pt.hidden || hidden.has(`refPoint:${pt.id}`) || hidden.has(pt.id);
    addTreeNode(root, {
      depth: 1, iconName: "refPoint", label: pt.name, key: `refPoint:${pt.id}`,
      suppressed: !!pt.suppressed, rolledBack: !!pt.rolledBack,
      error: !!pt.error,
      badge: pt.error ? "!" : pt.suppressed ? "压缩" : ptHidden ? "隐藏" : "",
      badgeClass: pt.error ? "err" : ptHidden ? "hidden-flag" : "",
      tooltip: pt.error || `(${pt.pos.x.toFixed(2)}, ${pt.pos.y.toFixed(2)}, ${pt.pos.z.toFixed(2)}) mm`,
      selected: isSel(`refPoint:${pt.id}`, pt.id), dpOpen, hiddenIds: hidden, expanded,
    }, opts, handlers);
  }

  for (const cs of snap.refCsys ?? []) {
    if (filter && !cs.name.toLowerCase().includes(filter)) continue;
    const csHidden = !!cs.hidden || hidden.has(`refCsys:${cs.id}`) || hidden.has(cs.id);
    addTreeNode(root, {
      depth: 1, iconName: "refCsys", label: cs.name, key: `refCsys:${cs.id}`,
      suppressed: !!cs.suppressed, rolledBack: !!cs.rolledBack,
      error: !!cs.error,
      badge: cs.error ? "!" : cs.suppressed ? "压缩" : csHidden ? "隐藏" : "",
      badgeClass: cs.error ? "err" : csHidden ? "hidden-flag" : "",
      tooltip: cs.error || `原点 (${cs.origin.x.toFixed(2)}, ${cs.origin.y.toFixed(2)}, ${cs.origin.z.toFixed(2)}) mm`,
      selected: isSel(`refCsys:${cs.id}`, cs.id), dpOpen, hiddenIds: hidden, expanded,
    }, opts, handlers);
  }

  // W2-B: 3D Curves in FeatureManager tree
  for (const c3 of snap.curves3d ?? []) {
    if (filter && !c3.name.toLowerCase().includes(filter)) continue;
    const cIcon = c3.kind === "helix" ? "curveHelix" : c3.kind === "projected" ? "curveProj" : "curveComp";
    addTreeNode(root, {
      depth: 1, iconName: cIcon, label: c3.name, key: `curve3d:${c3.id}`,
      error: !!c3.error, badge: c3.error ? "!" : (c3.hidden ? "隐藏" : ""), badgeClass: c3.error ? "err" : "hidden-flag",
      tooltip: c3.error || `${c3.name} · 长度 ${c3.length.toFixed(2)} mm`,
      selected: isSel(`curve3d:${c3.id}`, c3.id), dpOpen, hiddenIds: hidden, expanded,
    }, opts, handlers);
  }

  if (!filter) {
    addTreeNode(root, {
      depth: 1, iconName: "origin", label: "原点", key: "origin",
      badge: hidden.has("origin") ? "隐藏" : "",
      selected: isSel("origin", "origin"), dpOpen, hiddenIds: hidden, expanded,
    }, opts, handlers);
  }

  // 4. Solid Bodies folder
  if (snap.bodies.length > 0 && !filter) {
    const bodiesOpen = expanded.has("bodies");
    addTreeNode(root, {
      depth: 1,
      iconName: "body",
      label: `实体(${snap.bodies.length})`,
      key: "folder:bodies",
      expandable: true,
      isExpanded: bodiesOpen,
      selected: isSel("folder:bodies", "bodies"),
      dpOpen: false,
      hiddenIds: hidden,
      expanded,
    }, opts, handlers);
    if (bodiesOpen) {
      snap.bodies.forEach((b, idx) => {
        const bodyHidden = !!b.hidden || hidden.has(`body:${b.id}`) || hidden.has(b.id);
        addTreeNode(root, {
          depth: 2,
          iconName: "body",
          label: b.name || `实体${idx + 1}`,
          badge: bodyHidden ? "隐藏" : "",
          badgeClass: bodyHidden ? "hidden-flag" : "",
          key: `body:${b.id}`,
          selected: isSel(`body:${b.id}`, b.id),
          dpOpen,
          bodyColor: opts.bodyAppearances?.[b.id] ?? b.color ?? "#c2cdd6",
          hiddenIds: bodyHidden ? new Set([...hidden, `body:${b.id}`]) : hidden,
          expanded,
        }, opts, handlers);
      });
    }
  }

  // 4b. Surface Bodies folder (曲面实体)
  const surfaceBodies = snap.surfaceBodies ?? [];
  if (surfaceBodies.length > 0 && !filter) {
    const surfsOpen = expanded.has("surfaces");
    addTreeNode(root, {
      depth: 1,
      iconName: "surface",
      label: `曲面实体(${surfaceBodies.length})`,
      key: "folder:surfaces",
      expandable: true,
      isExpanded: surfsOpen,
      selected: isSel("folder:surfaces", "surfaces"),
      dpOpen: false,
      hiddenIds: hidden,
      expanded,
    }, opts, handlers);
    if (surfsOpen) {
      surfaceBodies.forEach((sb, idx) => {
        const surfHidden = !!sb.hidden || hidden.has(`surface:${sb.id}`) || hidden.has(sb.id);
        addTreeNode(root, {
          depth: 2,
          iconName: "surface",
          label: sb.name || `曲面实体${idx + 1}`,
          badge: surfHidden ? "隐藏" : (sb.closed ? "闭合" : ""),
          badgeClass: surfHidden ? "hidden-flag" : "",
          key: `surface:${sb.id}`,
          selected: isSel(`surface:${sb.id}`, sb.id),
          dpOpen,
          bodyColor: opts.bodyAppearances?.[sb.id] ?? sb.color ?? "#72b4d8",
          hiddenIds: surfHidden ? new Set([...hidden, `surface:${sb.id}`]) : hidden,
          expanded,
        }, opts, handlers);
      });
    }
  }

  if (snap.imported && (!filter || snap.imported.name.toLowerCase().includes(filter))) {
    const { name, metrics, format } = snap.imported;
    addTreeNode(root, {
      depth: 1, iconName: "body", key: "import:base", label: name,
      badge: format.toUpperCase(),
      tooltip: `导入基体 · ${metrics.solids} 个实体 · 体积 ${metrics.volume.toFixed(4)} mm³ · 只读`,
      dpOpen, hiddenIds: hidden, expanded, selected: false,
    }, opts, handlers);
  }
  // Sheet Metal folder (parameters summary)
  if (snap.sheetMetal && !filter) {
    const sm = snap.sheetMetal.params;
    const smUnits = opts.units ?? "MMGS";
    addTreeNode(root, {
      depth: 1,
      iconName: "sheetMetalFolder",
      label: "钣金",
      badge: `T=${toUserUnit(sm.thickness, smUnits)}${unitLabel(smUnits)} K=${sm.kFactor.toFixed(2)}`,
      tooltip: `板厚 ${sm.thickness}mm · 默认折弯半径 ${sm.defaultBendRadius}mm · K因子 ${sm.kFactor}（双击编辑钣金参数）`,
      key: "sheetMetal:params",
      selected: isSel("sheetMetal:params", "params"),
      dpOpen: false,
      hiddenIds: hidden,
      expanded,
    }, opts, handlers);
  }
  // W3-A: Weldment Cut List folder (切割清单(N))
  if (snap.weldment && snap.weldment.cutList.items.length > 0 && (!filter || "切割清单焊件cutlist".includes(filter))) {
    const cl = snap.weldment.cutList;
    const clKey = "weldment:cutList";
    const clExp = expanded.has(clKey);
    addTreeNode(root, {
      depth: 1,
      iconName: "weldmentFolder",
      label: `切割清单(${cl.items.length})`,
      badge: `${cl.totalBodies} 实体 · ${cl.totalMassKg.toFixed(2)}kg`,
      tooltip: `焊件切割清单 · 共 ${cl.items.length} 项 · 总长 ${cl.totalLengthMm.toFixed(1)}mm · 总重 ${cl.totalMassKg.toFixed(2)}kg（双击查看明细）`,
      key: "weldment:cutList",
      expandable: true,
      isExpanded: clExp,
      selected: isSel("weldment:cutList", "cutList"),
      dpOpen: false,
      hiddenIds: hidden,
      expanded,
    }, opts, handlers);
    if (clExp) {
      for (const it of cl.items) {
        const angBadge = it.angle1Deg || it.angle2Deg ? ` ${it.angle1Deg}°/${it.angle2Deg}°` : "";
        addTreeNode(root, {
          depth: 2,
          iconName: it.kind === "end_cap" ? "endCap" : it.kind === "gusset" ? "gusset" : "structuralMember",
          label: `${it.folderName} (${it.quantity})`,
          badge: `${it.description} · ${it.lengthMm.toFixed(1)}mm${angBadge}`,
          tooltip: `${it.description} · 数量 ${it.quantity} · 长度 ${it.lengthMm.toFixed(1)}mm · 材质 ${it.material} · 总重 ${it.totalMassKg.toFixed(2)}kg`,
          key: `weldment:item:${it.itemNo}`,
          selected: isSel(`weldment:item:${it.itemNo}`, `item:${it.itemNo}`),
          dpOpen: false,
          hiddenIds: hidden,
          expanded,
        }, opts, handlers);
      }
    }
  }
  // 5. Chronological Features with Nested Consumed Sketches & Rollback Bar
  const detailMap = new Map((snap.featureDetails ?? []).map((d) => [d.id, d]));
  const consumedSketchIds = new Set<string>();
  const featureChildSketchIds = new Map<string, string[]>();
  for (const f of snap.features) {
    const det = detailMap.get(f.id);
    const fEx = f as FeatureSummaryEx;
    const ids = [
      f.sketchId,
      fEx.params?.pathSketchId ?? det?.params?.pathSketchId,
      fEx.params?.secondSketchId ?? det?.params?.secondSketchId,
    ].filter((id): id is string => !!id);
    const uniq = Array.from(new Set(ids));
    featureChildSketchIds.set(f.id, uniq);
    for (const id of uniq) consumedSketchIds.add(id);
  }

  const sketchById = new Map(snap.sketches.map((s) => [s.id, s]));
  const rbIdx = snap.rollbackIndex;
  const rollbackAfterId = opts.rollbackAfterId ?? snap.rollbackAfterId ??
    (rbIdx !== undefined && rbIdx >= 0 && rbIdx < snap.features.length
      ? (rbIdx === 0 ? "__start__" : (snap.features[rbIdx - 1]?.id ?? ""))
      : "");
  let pastRollback = false;
  let rollbackInserted = false;

  const insertRollbackBar = () => {
    if (rollbackInserted || filter) return;
    rollbackInserted = true;
    root.appendChild(createRollbackBar(root, snap.features, handlers));
  };

  if (rollbackAfterId === "__start__") {
    insertRollbackBar();
    pastRollback = true;
  }

  for (const f of snap.features) {
    const childSketches = (featureChildSketchIds.get(f.id) ?? []).map((id) => sketchById.get(id)).filter((s): s is SketchViewEx => !!s);
    const matchF = !filter || f.name.toLowerCase().includes(filter) || childSketches.some((s) => s.name.toLowerCase().includes(filter));
    if (matchF) {
      const fKey = `feature:${f.id}`;
      const isExpanded = expanded.has(fKey);
      addTreeNode(root, {
        depth: 1,
        iconName: featureIconName(f.kind, f.op),
        label: f.name,
        badge: f.error ? "!" : f.suppressed ? "压缩" : "",
        badgeClass: f.error ? "err" : "",
        tooltip: f.error || undefined,
        key: fKey,
        expandable: childSketches.length > 0,
        isExpanded,
        suppressed: f.suppressed,
        error: !!f.error,
        rolledBack: pastRollback,
        selected: isSel(fKey, f.id),
        dpOpen: false,
        hiddenIds: hidden,
        expanded,
      }, opts, handlers);

      if (isExpanded) {
        for (const childSketch of childSketches) {
          addTreeNode(root, {
            depth: 2,
            iconName: "sketch",
            label: formatSketchTreeLabel(childSketch),
            error: !!childSketch.supportError,
            tooltip: childSketch.supportError,
            badge: childSketch.supportError ? "支撑失效" : childSketch.visible === false || hidden.has(`sketch:${childSketch.id}`) ? "隐藏" : sketchBadge(childSketch, snap),
            badgeClass: childSketch.supportError ? "err" : snap.sketch?.id === childSketch.id ? "edit" : "",
            key: `sketch:${childSketch.id}`,
            rolledBack: pastRollback,
            selected: isSel(`sketch:${childSketch.id}`, childSketch.id),
            dpOpen,
            hiddenIds: hidden,
            expanded,
          }, opts, handlers);
        }
      }
    }

    if (rollbackAfterId && f.id === rollbackAfterId) {
      insertRollbackBar();
      pastRollback = true;
    }
  }

  // 6. Unconsumed Sketches
  for (const s of snap.sketches) {
    if (consumedSketchIds.has(s.id)) continue;
    if (filter && !s.name.toLowerCase().includes(filter)) continue;
    addTreeNode(root, {
      depth: 1,
      iconName: "sketch",
      label: formatSketchTreeLabel(s),
      error: !!s.supportError,
      tooltip: s.supportError,
      badge: s.supportError ? "支撑失效" : s.visible === false || hidden.has(`sketch:${s.id}`) ? "隐藏" : sketchBadge(s, snap),
      badgeClass: s.supportError ? "err" : snap.sketch?.id === s.id ? "edit" : "",
      key: `sketch:${s.id}`,
      rolledBack: pastRollback,
      selected: isSel(`sketch:${s.id}`, s.id),
      dpOpen,
      hiddenIds: hidden,
      expanded,
    }, opts, handlers);
  }

  // 6b. W2-C: 3D Sketches in FeatureManager Design Tree
  for (const s3 of snap.sketches3d ?? []) {
    if (filter && !s3.name.toLowerCase().includes(filter)) continue;
    const isEdit3 = snap.sketch3d?.id === s3.id;
    const prefix = s3.status === "fully" ? "" : s3.status === "conflict" ? "(!) " : "(-) ";
    addTreeNode(root, {
      depth: 1,
      iconName: "sketch",
      label: `${prefix}${s3.name}`,
      badge: s3.visible === false || hidden.has(`sketch3d:${s3.id}`) ? "隐藏" : isEdit3 ? "编辑中" : "3D",
      badgeClass: isEdit3 ? "edit" : "",
      key: `sketch3d:${s3.id}`,
      rolledBack: pastRollback,
      selected: isSel(`sketch3d:${s3.id}`, s3.id),
      dpOpen,
      hiddenIds: hidden,
      expanded,
    }, opts, handlers);
  }

  // Sheet Metal Flat-Pattern node at bottom of FeatureManager tree
  if (snap.sheetMetal && (!filter || "平板型式展平flatpattern".includes(filter))) {
    const fp = snap.sheetMetal.flatPattern;
    const isFlat = !!snap.sheetMetal.flattened;
    const fpUnits = opts.units ?? "MMGS";
    addTreeNode(root, {
      depth: 1,
      iconName: "flatten",
      label: "平板型式",
      badge: isFlat ? "展平中" : "折叠",
      badgeClass: isFlat ? "edit" : "",
      tooltip: fp
        ? `毛坯 ${toUserUnit(fp.width, fpUnits)} × ${toUserUnit(fp.height, fpUnits)} ${unitLabel(fpUnits)} · 折弯 ${fp.bendCount} 处（双击切换展平）`
        : "双击切换展平状态",
      key: "flatPattern:flat",
      suppressed: !isFlat,
      selected: isSel("flatPattern:flat", "flat"),
      dpOpen: false,
      hiddenIds: hidden,
      expanded,
    }, opts, handlers);
  }
  // Default Rollback Bar at bottom when not rolled above a feature
  if (snap.features.length > 0 && !rollbackInserted) {
    insertRollbackBar();
  }

  if (!snap.imported && snap.features.length === 0 && snap.sketches.length === 0 && !filter) {
    const hint = document.createElement("div");
    hint.className = "pm-note";
    hint.style.padding = "8px 12px";
    hint.textContent = "双击或右键基准面创建草图，绘制闭合轮廓后使用拉伸或旋转生成实体。";
    root.appendChild(hint);
  }
}

interface TreeNodeSpec {
  depth: number;
  iconName: string;
  label: string;
  key: string;
  selected: boolean;
  dpOpen: boolean;
  hiddenIds: Set<string>;
  expanded: Set<string>;
  badge?: string;
  badgeClass?: string;
  tooltip?: string;
  expandable?: boolean;
  isExpanded?: boolean;
  suppressed?: boolean;
  error?: boolean;
  rolledBack?: boolean;
  bodyColor?: string;
}

function addTreeNode(root: HTMLElement, spec: TreeNodeSpec, opts: UIOptions, handlers: TreeHandlers) {
  const row = document.createElement("div");
  const colon = spec.key.indexOf(":");
  const kind = colon >= 0 ? spec.key.slice(0, colon) : spec.key;
  const id = colon >= 0 ? spec.key.slice(colon + 1) : spec.key;

  row.className = [
    "node",
    spec.selected ? "selected" : "",
    spec.suppressed ? "suppressed" : "",
    spec.error ? "error" : "",
    spec.rolledBack ? "rolled-back" : "",
  ].filter(Boolean).join(" ");
  row.style.setProperty("--depth", String(spec.depth));
  row.dataset.key = spec.key;
  row.dataset.kind = kind;
  row.dataset.id = id;
  if (spec.tooltip) row.title = spec.tooltip;

  if (spec.expandable) {
    const exp = document.createElement("button");
    exp.type = "button";
    exp.className = "node-exp";
    exp.textContent = spec.isExpanded ? "▾" : "▸";
    exp.addEventListener("click", (e) => {
      e.stopPropagation();
      const mapKey = kind === "folder" ? id : spec.key;
      if (handlers.toggleExpand) handlers.toggleExpand(mapKey);
      else {
        if (localExpanded.has(mapKey)) localExpanded.delete(mapKey);
        else localExpanded.add(mapKey);
        renderTree(root, opts, handlers);
      }
    });
    row.appendChild(exp);
  } else {
    const sp = document.createElement("span");
    sp.className = "node-exp-spacer";
    row.appendChild(sp);
  }

  const ico = document.createElement("span");
  ico.className = "ico";
  ico.innerHTML = icon(spec.iconName);
  const lbl = document.createElement("span");
  lbl.className = "label";
  lbl.textContent = spec.label;
  row.append(ico, lbl);

  if (spec.badge) {
    const b = document.createElement("span");
    b.className = `badge ${spec.badgeClass ?? ""}`;
    b.textContent = spec.badge;
    row.appendChild(b);
  }

  if (spec.dpOpen) {
    const cols = document.createElement("span");
    cols.className = "dp-row-cols";
    const isHidden = spec.hiddenIds.has(spec.key) || spec.hiddenIds.has(id);
    const eyeBtn = document.createElement("button");
    eyeBtn.type = "button";
    eyeBtn.className = `dp-cell ${isHidden ? "off" : ""}`;
    eyeBtn.title = isHidden ? "显示" : "隐藏";
    eyeBtn.innerHTML = icon("eye");
    eyeBtn.addEventListener("click", (e) => {
      e.stopPropagation();
      handlers.toggleVisibility?.(id, kind);
    });

    const styleBtn = document.createElement("button");
    styleBtn.type = "button";
    styleBtn.className = "dp-cell";
    styleBtn.title = "显示样式";
    styleBtn.textContent = kind === "body" ? "▣" : "·";

    const colorBtn = document.createElement("button");
    colorBtn.type = "button";
    colorBtn.className = "dp-cell";
    colorBtn.title = "外观颜色";
    if (kind === "body") {
      colorBtn.innerHTML = `<span class="dp-swatch" style="background:${spec.bodyColor ?? "#c2cdd6"}"></span>`;
      colorBtn.addEventListener("click", (e) => {
        e.stopPropagation();
        handlers.cycleAppearance?.(id, kind);
      });
    } else {
      colorBtn.textContent = "·";
    }

    const transBtn = document.createElement("button");
    transBtn.type = "button";
    transBtn.className = "dp-cell";
    transBtn.title = "透明度";
    transBtn.textContent = kind === "body" ? "◧" : "·";
    cols.append(eyeBtn, styleBtn, colorBtn, transBtn);
    row.appendChild(cols);
  }

  row.addEventListener("click", (e) => {
    e.stopPropagation();
    const additive = e.ctrlKey || e.metaKey || e.shiftKey;
    // SolidWorks rule: single-click selects only — never auto-sketch or delete!
    handlers.select(id, kind, additive);
  });

  row.addEventListener("dblclick", (e) => {
    e.stopPropagation();
    if (handlers.activate) {
      handlers.activate(id, kind);
      return;
    }
    if (kind === "sketch") handlers.editSketch(id);
    else if (kind === "feature") handlers.editFeature?.(id);
    else if (kind === "plane") handlers.beginSketch(id);
  });

  row.addEventListener("contextmenu", (e) => {
    e.preventDefault();
    e.stopPropagation();
    if (handlers.contextMenu) {
      handlers.contextMenu(id, kind, e.clientX, e.clientY);
      return;
    }
    // Safe fallback menu even when controller uses legacy TreeHandlers
    const items: ContextMenuItem[] = [];
    if (kind === "plane") {
      items.push(
        { id: "sketch", label: "新建草图", icon: "sketch" },
        { id: "normalTo", label: "正视于", icon: "normalTo" },
      );
    } else if (kind === "sketch") {
      items.push(
        { id: "edit", label: "编辑草图", icon: "sketch" },
        { id: "delete", label: "删除草图", icon: "trash", danger: true },
      );
    } else if (kind === "feature") {
      items.push(
        { id: "edit", label: "编辑特征", icon: "extrude" },
        { id: "suppress", label: "压缩 / 解除压缩", icon: "cancel" },
        { separator: true },
        { id: "delete", label: "删除特征", icon: "trash", danger: true },
      );
    }
    if (items.length) {
      showContextMenu(items, e.clientX, e.clientY, (act) => {
        if (act === "sketch") handlers.beginSketch(id);
        if (act === "normalTo") handlers.normalTo?.(id, kind);
        if (act === "edit") {
          if (kind === "sketch") handlers.editSketch(id);
          else if (kind === "feature") handlers.editFeature?.(id);
        }
        if (act === "suppress") handlers.toggleSuppress(id);
        if (act === "delete") handlers.deleteNode(id, kind);
      });
    }
  });

  root.appendChild(row);
}

function createRollbackBar(root: HTMLElement, features: FeatureSummaryEx[], handlers: TreeHandlers): HTMLElement {
  const bar = document.createElement("div");
  bar.className = "rollback-bar";
  bar.title = "拖动蓝色退回棒，在特征历史中退回/向前";
  const line = document.createElement("div");
  line.className = "rollback-line";
  bar.appendChild(line);

  let dragging = false;
  let targetFeatureId = "";
  let hintEl: HTMLElement | null = null;

  bar.addEventListener("pointerdown", (e) => {
    if (!handlers.setRollback || features.length === 0) return;
    e.stopPropagation();
    dragging = true;
    bar.classList.add("dragging");
    bar.setPointerCapture(e.pointerId);
    hintEl = document.createElement("div");
    hintEl.className = "rollback-drop-hint";
  });

  bar.addEventListener("pointermove", (e) => {
    if (!dragging || !hintEl) return;
    const rows = Array.from(root.querySelectorAll<HTMLElement>('.node[data-kind="feature"]'));
    let chosenAfter = "";
    let insertBeforeEl: HTMLElement | null = null;
    for (let i = 0; i < rows.length; i++) {
      const r = rows[i]!;
      const rect = r.getBoundingClientRect();
      if (e.clientY < rect.top + rect.height / 2) {
        insertBeforeEl = r;
        if (i === 0) chosenAfter = "__start__";
        break;
      }
      chosenAfter = i === rows.length - 1 ? "" : (r.dataset.id ?? "");
    }
    targetFeatureId = chosenAfter;
    if (insertBeforeEl) root.insertBefore(hintEl, insertBeforeEl);
    else root.appendChild(hintEl);
  });

  const end = () => {
    if (!dragging) return;
    dragging = false;
    bar.classList.remove("dragging");
    hintEl?.remove();
    hintEl = null;
    handlers.setRollback?.(targetFeatureId);
  };
  bar.addEventListener("pointerup", end);
  bar.addEventListener("pointercancel", end);
  return bar;
}

export function startInlineTreeRename(root: HTMLElement, key: string, currentName: string, onCommit: (name: string) => void) {
  const row = root.querySelector<HTMLElement>(`.node[data-key="${CSS.escape(key)}"]`);
  const lbl = row?.querySelector<HTMLElement>(".label");
  if (!row || !lbl) return;
  const input = document.createElement("input");
  input.type = "text";
  input.className = "node-rename";
  input.value = currentName;
  lbl.replaceWith(input);
  input.focus();
  input.select();
  let done = false;
  const finish = (save: boolean) => {
    if (done) return;
    done = true;
    const next = input.value.trim();
    input.replaceWith(lbl);
    if (save && next && next !== currentName) onCommit(next);
  };
  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter") finish(true);
    if (e.key === "Escape") finish(false);
  });
  input.addEventListener("blur", () => finish(true));
}

function formatSketchTreeLabel(s: SketchViewEx): string {
  if (s.status === "over" || s.status === "conflict") return `(+) ${s.name}`;
  if (s.status === "fully" || (s.solved && s.dof === 0)) return s.name;
  return `(-) ${s.name}`;
}

function sketchBadge(s: SketchViewEx, snap: SnapshotEx): string {
  if (snap.sketch?.id === s.id) return "编辑中";
  return "";
}

function featureIconName(kind: string, op?: string): string {
  const adv = partAdvFeatureIcon(kind, op); // W2-B
  if (adv) return adv;
  if (kind === "extrude") return op === "cut" ? "extrudeCut" : "extrude";
  if (kind === "revolve") return op === "cut" ? "revolveCut" : "revolve";
  if (kind === "hole") return "hole";
  if (kind === "pattern") return "pattern";
  if (kind === "circularPattern") return "circular";
  if (kind === "sweep") return "sweep";
  if (kind === "loft") return "loft";
  if (kind === "mirror") return "mirror";
  if (kind === "fillet") return "fillet";
  if (kind === "chamfer") return "chamfer";
  if (kind === "shell") return "shell";
  if (kind === "draft") return "draft";
  if (kind === "rib") return "rib";
  if (kind === "scale") return "scale";
  if (kind === "surfaceExtrude") return "surfExtrude";
  if (kind === "surfaceRevolve") return "surfRevolve";
  if (kind === "surfaceSweep") return "surfSweep";
  if (kind === "surfaceLoft") return "surfLoft";
  if (kind === "surfacePlanar") return "surfPlanar";
  if (kind === "surfaceOffset") return "surfOffset";
  if (kind === "surfaceTrim") return "surfTrim";
  if (kind === "surfaceKnit") return "surfKnit";
  if (kind === "surfaceThicken") return "surfThicken";
  if (kind === "surfaceCut") return "surfCut";
  const smIco = sheetMetalFeatureIcon(kind); // Sheet Metal
  if (smIco) return smIco;
  const wmIco = weldmentFeatureIcon(kind); // W3-A: Weldments
  if (wmIco) return wmIco;
  return "body";
}

export function planeName(key: string): string {
  if (key === "Front") return "前视基准面";
  if (key === "Top") return "上视基准面";
  if (key === "Right") return "右视基准面";
  return key;
}

// ---- Secondary Manager Panels (Config / DimXpert / Display) ----------------

export function renderDimXpertPanel(host: HTMLElement, snap: SnapshotEx, onEditDim?: (sketchId: string, dimId: string, val: number) => void) {
  host.replaceChildren();
  const wrap = document.createElement("div");
  wrap.className = "property";
  const rows: { sk: SketchViewEx; c: Constraint }[] = [];
  for (const sk of snap.sketches) {
    for (const c of constraintsOf(sk)) {
      if (["distance", "diameter", "radius", "angle"].includes(c.kind)) rows.push({ sk, c });
    }
  }
  wrap.innerHTML = `
    <div class="pm-head"><div class="pm-title-row"><strong>${icon("dimxpert")} 尺寸与公差汇总</strong></div></div>
    <div class="pm-body" id="dimx-body"></div>`;
  host.appendChild(wrap);
  const body = wrap.querySelector<HTMLElement>("#dimx-body")!;
  if (rows.length === 0) {
    body.innerHTML = `<div class="pm-note">尚无草图驱动尺寸。使用“智能尺寸”添加后将集中显示在此处。</div>`;
    return;
  }
  for (const { sk, c } of rows) {
    const row = document.createElement("div");
    row.className = "node";
    row.innerHTML = `<span class="ico">${icon("dimension")}</span><span class="label">${escapeHTML(sk.name)} · ${escapeHTML(dimensionLabel(c))}</span><span class="badge">${c.driving ? "驱动" : "参考"}</span>`;
    row.addEventListener("dblclick", () => onEditDim?.(sk.id, c.id, c.value ?? 0));
    body.appendChild(row);
  }
}

export function renderDisplayPanel(
  host: HTMLElement,
  snap: SnapshotEx,
  state: { displayStyle: DisplayStyle; scenePreset: ScenePreset; visibility: VisibilityFlags },
  onCommand: (cmd: string) => void,
) {
  host.replaceChildren();
  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head"><div class="pm-title-row"><strong>${icon("displayMgr")} DisplayManager</strong></div></div>
    <div class="pm-body">
      <div class="pm-group">
        <div class="pm-group-hd">当前布景与照明</div>
        <div class="pm-group-body">
          <div class="pm-relations">
            <button class="relbtn ${state.scenePreset === "studio" ? "active" : ""}" data-cmd="scene:studio">三点渐暗</button>
            <button class="relbtn ${state.scenePreset === "plain" ? "active" : ""}" data-cmd="scene:plain">纯白背景</button>
            <button class="relbtn ${state.scenePreset === "dark" ? "active" : ""}" data-cmd="scene:dark">深色摄影棚</button>
            <button class="relbtn ${state.scenePreset === "blueprint" ? "active" : ""}" data-cmd="scene:blueprint">工程蓝图</button>
          </div>
        </div>
      </div>
      <div class="pm-group">
        <div class="pm-group-hd">显示样式 (${escapeHTML(styleDisplayName(state.displayStyle))})</div>
        <div class="pm-group-body">
          <div class="pm-relations">
            <button class="relbtn ${state.displayStyle === "shadedEdges" ? "active" : ""}" data-cmd="style:shadedEdges">带边线上色</button>
            <button class="relbtn ${state.displayStyle === "shaded" ? "active" : ""}" data-cmd="style:shaded">上色</button>
            <button class="relbtn ${state.displayStyle === "hlv" ? "active" : ""}" data-cmd="style:hlv">消除隐藏线</button>
            <button class="relbtn ${state.displayStyle === "hidden" ? "active" : ""}" data-cmd="style:hidden">隐藏线可见</button>
            <button class="relbtn ${state.displayStyle === "wire" ? "active" : ""}" data-cmd="style:wire">线架图</button>
          </div>
        </div>
      </div>
      <div class="pm-group">
        <div class="pm-group-hd">实体 (${snap.bodies.length})</div>
        <div class="pm-group-body">
          ${snap.bodies.map((_, i) => `<div class="pm-note">实体${i + 1} · 默认金属外观</div>`).join("") || `<div class="pm-note">暂无实体</div>`}
        </div>
      </div>
    </div>`;
  host.appendChild(wrap);
  wrap.querySelectorAll<HTMLButtonElement>("[data-cmd]").forEach((b) => {
    b.addEventListener("click", () => onCommand(b.dataset.cmd!));
  });
}

function styleDisplayName(s: DisplayStyle): string {
  return { shadedEdges: "带边线上色", shaded: "上色", hlv: "消除隐藏线", hidden: "隐藏线可见", wire: "线架图" }[s];
}

// ---- Status Bar -----------------------------------------------------------

export interface StatusBarState {
  snapshot: SnapshotEx;
  units: UnitSystem;
  cursorWorld?: { x: number; y: number; z: number } | null;
  cursorSketch?: Vec2 | null;
  cursorSheet?: Vec2 | null;
  needsRebuild?: boolean;
}

export interface StatusBarHandlers {
  onUnitChange?(u: UnitSystem): void;
  onRebuild?(): void;
}

export function renderStatus(root: HTMLElement[], snap: Snapshot) {
  const mode = root[0]!, sk = root[1]!, msg = root[3]!, vol = root[4]!, plat = root[5]!;
  const docType = snap.docType || "part";

  if (docType === "assembly" && snap.assembly) {
    const asm = snap.assembly;
    mode.textContent = "正在编辑 装配体";
    const st = asm.solverStatus;
    const label =
      st === "fully_defined"
        ? "完全定义"
        : st === "over_defined"
          ? "过定义"
          : st === "unsatisfied"
            ? "无法解出 / 冲突"
            : `欠定义 (${asm.totalDof} 自由度)`;
    const cls = st === "fully_defined" ? "fully" : st === "over_defined" ? "over" : st === "unsatisfied" ? "warn" : "under";
    sk.textContent = label;
    sk.className = `stat ${cls}`;
    msg.textContent = snap.message || asm.solverMessage || snap.warnings.join("；");
    msg.className = "stat grow";
    const expStr = asm.explodeFactor > 0.01 ? ` · 爆炸 ${Math.round(asm.explodeFactor * 100)}%` : "";
    vol.textContent = `${asm.components.length} 零部件 · ${asm.mates.length} 配合${expStr}`;
    plat.textContent = snap.platform;
    return;
  }

  if (docType === "drawing" && snap.drawing) {
    const drw = snap.drawing;
    mode.textContent = "正在编辑 工程图";
    sk.textContent = `${drw.name} · ${drw.paperSize} (${drw.projectionMethod === "thirdAngle" ? "第三视角" : "第一视角"})`;
    sk.className = "stat";
    msg.textContent = snap.message || snap.warnings.join("；");
    msg.className = "stat grow";
    const scaleStr = drw.scale >= 1 ? `${Math.round(drw.scale * 10) / 10}:1` : `1:${Math.round((1 / drw.scale) * 10) / 10}`;
    vol.textContent = `比例 ${scaleStr} · ${drw.views.length} 视图`;
    plat.textContent = snap.platform;
    return;
  }

  mode.textContent = snap.mode === "sketch" ? "正在编辑 草图" : snap.mode === "sketch3d" ? "正在编辑 3D 草图 (Tab 切换平面)" : "正在编辑 零件"; // W2-C
  const skEx = snap.sketch as SketchViewEx | null;
  if (snap.sketch3d) { // W2-C
    const s3 = snap.sketch3d;
    const label = s3.status === "fully" ? "完全定义" : s3.status === "under" ? `欠定义 (${s3.dof} 自由度)` : "约束冲突";
    sk.textContent = `${s3.name} · ${label}`;
    sk.className = `stat ${s3.status}`;
  } else if (skEx) {
    const st = skEx.status ?? (skEx.solved ? (skEx.dof === 0 ? "fully" : "under") : "over");
    const label = st === "fully" ? "完全定义" : st === "under" ? `欠定义 (${skEx.dof} 自由度)` : "过定义 / 冲突";
    sk.textContent = `${skEx.name} · ${label}`;
    sk.className = `stat ${st}`;
  } else {
    sk.textContent = snap.sketches.length ? `${snap.sketches.length} 个草图 · 未编辑` : "未编辑草图";
    sk.className = "stat";
  }
  msg.textContent = snap.message || snap.warnings.join("；");
  msg.className = "stat grow";
  vol.textContent = snap.bodies.length ? `体积 ${snap.volume.toFixed(2)} mm³ · ${snap.bodies.reduce((a, b) => a + b.triangles, 0)} 面片` : "";
  plat.textContent = snap.platform;
}

let statusBarInit = false;

export function renderStatusBar(state: StatusBarState, handlers: StatusBarHandlers) {
  const mode = document.querySelector<HTMLElement>("#stat-mode");
  const sk = document.querySelector<HTMLElement>("#stat-sketch");
  const rebuild = document.querySelector<HTMLButtonElement>("#stat-rebuild");
  const msg = document.querySelector<HTMLElement>("#stat-message");
  const vol = document.querySelector<HTMLElement>("#stat-volume");
  const coords = document.querySelector<HTMLElement>("#stat-coords");
  const unitBtn = document.querySelector<HTMLButtonElement>("#stat-unit");
  const unitPop = document.querySelector<HTMLElement>("#unit-popup");
  const plat = document.querySelector<HTMLElement>("#stat-platform");

  if (mode && sk && msg && vol && plat) {
    renderStatus([mode, sk, rebuild ?? msg, msg, vol, plat], state.snapshot);
  }
  if (rebuild) {
    rebuild.textContent = state.needsRebuild ? "🚦 需要重建" : "✓ 已重建";
    rebuild.className = `stat stat-btn ${state.needsRebuild ? "warn" : "ok"}`;
  }
  if (coords) {
    if (state.snapshot.docType === "drawing" && state.cursorSheet) {
      coords.textContent = `图纸 X: ${state.cursorSheet.x.toFixed(1)}  Y: ${state.cursorSheet.y.toFixed(1)} mm`;
    } else if (state.cursorSketch) {
      const x = toUserUnit(state.cursorSketch.x, state.units);
      const y = toUserUnit(state.cursorSketch.y, state.units);
      coords.textContent = `X: ${x.toFixed(2)}  Y: ${y.toFixed(2)} ${unitLabel(state.units)}`;
    } else if (state.cursorWorld) {
      const x = toUserUnit(state.cursorWorld.x, state.units);
      const y = toUserUnit(state.cursorWorld.y, state.units);
      const z = toUserUnit(state.cursorWorld.z, state.units);
      coords.textContent = `X: ${x.toFixed(2)}  Y: ${y.toFixed(2)}  Z: ${z.toFixed(2)} ${unitLabel(state.units)}`;
    }
  }
  if (unitBtn) unitBtn.textContent = `${state.units} ▾`;

  if (statusBarInit) return;
  statusBarInit = true;

  rebuild?.addEventListener("click", () => handlers.onRebuild?.());
  unitBtn?.addEventListener("click", (e) => {
    e.stopPropagation();
    if (!unitPop) return;
    unitPop.replaceChildren();
    (["MMGS", "CGS", "MKS", "IPS"] as UnitSystem[]).forEach((u) => {
      const opt = document.createElement("button");
      opt.type = "button";
      opt.className = `unit-opt ${state.units === u ? "active" : ""}`;
      opt.innerHTML = `<span><strong>${u}</strong> · ${UNIT_NAMES[u].desc}</span><span>${UNIT_NAMES[u].len}</span>`;
      opt.addEventListener("click", () => {
        unitPop.hidden = true;
        handlers.onUnitChange?.(u);
      });
      unitPop.appendChild(opt);
    });
    unitPop.hidden = !unitPop.hidden;
  });
}

// ---- PropertyManager (Collapsible GroupBoxes, Selection Boxes, Spinboxes) --

const collapsedGroups = new Set<string>();

function makeGroupBox(id: string, title: string, bodyHTML: string): HTMLElement {
  const grp = document.createElement("div");
  grp.className = "pm-group";
  const hd = document.createElement("button");
  hd.type = "button";
  hd.className = "pm-group-hd";
  const isClosed = collapsedGroups.has(id);
  hd.innerHTML = `<span>${escapeHTML(title)}</span><span>${isClosed ? "▸" : "▾"}</span>`;
  const body = document.createElement("div");
  body.className = "pm-group-body";
  body.hidden = isClosed;
  body.innerHTML = bodyHTML;
  hd.addEventListener("click", () => {
    if (collapsedGroups.has(id)) collapsedGroups.delete(id);
    else collapsedGroups.add(id);
    const closed = collapsedGroups.has(id);
    body.hidden = closed;
    hd.lastElementChild!.textContent = closed ? "▸" : "▾";
  });
  grp.append(hd, body);
  return grp;
}

export interface SketchToolOptions {
  rectMode?: "corner" | "center" | "threePt" | "parallelogram";
  circleMode?: "center" | "threePt";
  arcMode?: "center" | "tangent" | "threePt";
  slotMode?: "straight" | "center" | "arc";
  slotWidth?: number;
  polygonSides?: number;
  polygonInscribed?: boolean;
  offsetDistance?: number;
  offsetBidirectional?: boolean;
  filletRadius?: number;
  chamferDistance?: number;
  construction?: boolean;
}

export interface SketchPanelHandlers {
  projectionPick?: string;
  selectProjection?(id: string): void;
  rebindProjection?(id: string): void;
  detachProjection?(ids: string[]): void;
  selectRelation(id: string): void;
  deleteRelation(id: string): void;
  editDimension(id: string, value: number): void;
  relation(kind: string): void;
  finish(): void;
  cancel(): void;
  setTool(tool: string): void;
  selectedIds?: string[];
  selectedPoints?: { entity: string; point: number }[];
  hoverConstraint?(id: string | null): void;
  toggleConstruction?(ids: string[]): void;
  toggleDimensionDriving?(id: string, driving: boolean): void;
  updateEntityPoints?(id: string, pts: Vec2[], radius: number): void;
  openInlineDimension?(id: string, value: number): void;
  toolOptions?: SketchToolOptions;
  updateToolOptions?(patch: Partial<SketchToolOptions>): void;
  activeTool?: string;
  units?: UnitSystem;
}

export function renderSketchPanel(
  host: HTMLElement,
  _snap: Snapshot,
  sk: SketchView,
  handlers: SketchPanelHandlers,
) {
  host.replaceChildren();
  const skEx = sk as SketchViewEx;
  const units = handlers.units ?? "MMGS";
  const selectedIds = handlers.selectedIds ?? [];
  const selectedPts = handlers.selectedPoints ?? [];
  const selCount = selectedIds.length + selectedPts.length;
  const entities = entitiesOf(sk);
  const selectedEntities = entities.filter((e) => selectedIds.includes(e.id));
  const relations = relationChoicesForSelection(sk, selectedIds, selectedPts);
  const constraints = constraintsOf(sk);
  const dims = constraints.filter((c) => ["distance", "diameter", "radius", "angle"].includes(c.kind));
  const nonDimConstraints = constraints.filter((c) => !["distance", "diameter", "radius", "angle"].includes(c.kind));

  const wrap = document.createElement("div");
  wrap.className = "property";
  const st = skEx.status ?? (skEx.solved ? (skEx.dof === 0 ? "fully" : "under") : "over");
  const stText = st === "fully" ? "完全定义" : st === "under" ? `欠定义 (${skEx.dof})` : "过定义 / 冲突";

  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("sketch")} ${escapeHTML(sk.name)}</strong>
        <div class="pm-actions">
          <button class="iconbtn ok" id="pm-finish" title="完成并退出草图">✓</button>
          <button class="iconbtn cancel" id="pm-cancel" title="放弃并退出草图">✕</button>
        </div>
      </div>
      <div class="pm-note" style="display:flex;justify-content:space-between">
        <span>支持面：${escapeHTML(sk.support)}</span>
        <span style="color:${st === "fully" ? "var(--ok)" : st === "under" ? "var(--accent)" : "var(--warn)"};font-weight:600">${escapeHTML(stText)}</span>
      </div>
    </div>
    <div class="pm-body" id="pm-sk-body"></div>`;
  host.appendChild(wrap);

  wrap.querySelector("#pm-finish")!.addEventListener("click", () => handlers.finish());
  wrap.querySelector("#pm-cancel")!.addEventListener("click", () => handlers.cancel());
  const body = wrap.querySelector<HTMLElement>("#pm-sk-body")!;

  // W2-C: Show active Dynamic Mirror banner when enabled
  if (sk.dynamicMirrorAxisId) {
    const dmNote = document.createElement("div");
    dmNote.className = "pm-msg-box";
    dmNote.textContent = `动态镜像已开启（镜像轴：${sk.dynamicMirrorAxisId}）— 新绘制实体将自动对称镜像`;
    body.appendChild(dmNote);
  }

  // Active Tool Options Group (when drawing/modifying)
  const toolOptsHtml = buildSketchToolOptionsHTML(handlers.activeTool ?? "", handlers.toolOptions ?? {}, units);
  if (toolOptsHtml) {
    const gTool = makeGroupBox("sk-tool", `工具参数 (${toolDisplayName(handlers.activeTool ?? "")})`, toolOptsHtml);
    body.appendChild(gTool);
    bindSketchToolOptionEvents(gTool, handlers, units);
  }

  // Selected Entities Pink/Blue Selection Box
  const selBox = document.createElement("div");
  selBox.className = `pm-selbox ${selCount === 0 ? "active" : "populated"}`;
  selBox.innerHTML = `
    <div class="pm-selbox-hd">
      <span>所选实体 / 点 (${selCount})</span>
    </div>
    <div class="pm-chips" id="sk-sel-chips"></div>`;
  body.appendChild(selBox);
  const chipBox = selBox.querySelector<HTMLElement>("#sk-sel-chips")!;
  if (selCount === 0) {
    chipBox.innerHTML = `<span class="pm-note">在图形区域单击或框选草图实体与端点…</span>`;
  } else {
    for (const e of selectedEntities) {
      const chip = document.createElement("span");
      chip.className = "pm-chip";
      chip.textContent = `${entityKindLabel(e.kind)}${e.construction ? " (构造)" : ""}`;
      chipBox.appendChild(chip);
    }
    for (const pt of selectedPts) {
      const chip = document.createElement("span");
      chip.className = "pm-chip";
      chip.textContent = `点(${pt.entity.slice(0, 4)}#${pt.point})`;
      chipBox.appendChild(chip);
    }
  }

  const projected = entities.filter(e => e.projection);
  const sourceName = (id: string) => {
    const names = id.replace(/^edge:/, "").split("|").map(part => {
      const owner = part.split(":")[0];
      return _snap.features?.find(f => f.id === owner)?.name ?? (owner === "import" ? "导入实体" : owner);
    });
    return [...new Set(names)].join(" / ");
  };
  if (projected.length || handlers.activeTool === "convert") {
    const selected = projected.filter(e => selectedIds.includes(e.id) || selectedPts.some(p => p.entity === e.id));
    const notice = handlers.projectionPick ? "单击新的源边，按 Esc 取消重选。" :
      handlers.activeTool === "convert" ? "选择实体边线或面，按 Esc 结束转换。" : "单击列表定位图元。断开引用后可独立编辑。";
    const g = makeGroupBox("sk-projections", `转换实体引用（${projected.length}）`,
      `<div class="pm-note">${notice}</div>
      ${sk.supportError ? `<div class="pm-msg-box">${escapeHTML(sk.supportError)}</div>` : ""}
      <div class="sk-projection-list">
      ${projected.map(e => `<button type="button" data-projection-id="${escapeHTML(e.id)}"
        title="${escapeHTML(e.projection!.edgeTopoId)}" aria-pressed="${selected.includes(e)}">
        <span>${entityKindLabel(e.kind)} · ${escapeHTML(e.id)}</span>
        <small>${escapeHTML(sourceName(e.projection!.edgeTopoId))}</small></button>`).join("")}
      </div>
      ${selected.length ? `<div class="sk-projection-actions">
        ${selected.length === 1 ? '<button type="button" class="relbtn" data-rebind>重选源边</button>' : ""}
        <button type="button" class="relbtn" data-detach>断开引用</button></div>` : ""}`);
    g.querySelectorAll<HTMLButtonElement>("[data-projection-id]").forEach(b => {
      b.onclick = () => handlers.selectProjection?.(b.dataset.projectionId!);
    });
    g.querySelector("[data-detach]")?.addEventListener("click", () => handlers.detachProjection?.(selected.map(e => e.id)));
    g.querySelector("[data-rebind]")?.addEventListener("click", () => handlers.rebindProjection?.(selected[0]!.id));
    body.appendChild(g);
    const list = g.querySelector<HTMLElement>(".sk-projection-list")!;
    const match = list.querySelector<HTMLElement>('[aria-pressed="true"]');
    if (match) list.scrollTop = Math.max(0, match.offsetTop - 40);
  }

  // Single Selected Entity Parameters
  if (selectedEntities.length === 1) {
    const e = selectedEntities[0]!;
    const pHtml = buildEntityParamsHTML(e, units);
    const gParam = makeGroupBox("sk-params", `${entityKindLabel(e.kind)} 参数`, pHtml);
    body.appendChild(gParam);
    gParam.querySelector<HTMLInputElement>("#sk-constr")?.addEventListener("change", () => {
      handlers.toggleConstruction?.([e.id]);
    });
    if (e.projection) {
      gParam.querySelectorAll<HTMLInputElement>('input:not([type="checkbox"])').forEach(input => {
        input.readOnly = true;
        input.title = "由源边驱动，断开引用后可编辑";
      });
    } else if (e.kind === "circle" && handlers.updateEntityPoints) {
      const rIn = gParam.querySelector<HTMLInputElement>("#sk-ent-r");
      rIn?.addEventListener("change", () => {
        const mm = fromUserUnit(Number(rIn.value), units);
        if (Number.isFinite(mm) && mm > 0) handlers.updateEntityPoints!(e.id, e.pts, mm);
      });
    }
  }

  // Add Relations Group
  const gAddRel = makeGroupBox("sk-addrel", "添加几何关系", `<div class="pm-relations" id="pm-rel"></div><div class="pm-note" id="pm-rel-hint"></div>`);
  body.appendChild(gAddRel);
  const relBox = gAddRel.querySelector<HTMLElement>("#pm-rel")!;
  const relHint = gAddRel.querySelector<HTMLElement>("#pm-rel-hint")!;
  if (relations.length === 0) {
    relHint.textContent = "选择一个或多个草图实体后显示可用几何关系。";
  } else {
    relHint.textContent = selCount > 0 ? `当前已选择 ${selCount} 项` : "未选择对象，以下为通用关系";
    for (const r of relations) {
      const b = document.createElement("button");
      b.type = "button";
      b.className = "relbtn";
      b.innerHTML = `<span class="rel-glyph">${r.glyph}</span>${escapeHTML(r.label)}`;
      b.addEventListener("click", () => handlers.relation(r.kind));
      relBox.appendChild(b);
    }
  }

  // Existing Relations Group
  const gRelList = makeGroupBox("sk-rellist", `现有几何关系 (${nonDimConstraints.length})`, `<div id="pm-rel-list" style="display:flex;flex-direction:column;gap:2px;max-height:190px;overflow:auto"></div>`);
  body.appendChild(gRelList);
  const list = gRelList.querySelector<HTMLElement>("#pm-rel-list")!;
  if (nonDimConstraints.length === 0) {
    list.innerHTML = `<span class="pm-note">暂无几何关系</span>`;
  } else {
    for (const c of nonDimConstraints) {
      const isConflict = skEx.conflictingIds?.includes(c.id);
      const row = document.createElement("div");
      row.className = `node ${isConflict ? "error" : ""}`;
      row.style.height = "21px";
      row.style.paddingLeft = "4px";
      row.innerHTML = `<span class="rel-glyph">${relationGlyph(c.kind)}</span><span class="label">${escapeHTML(constraintLabel(c))}</span><button type="button" class="pm-selbox-clear" title="删除关系">✕</button>`;
      row.addEventListener("pointerenter", () => handlers.hoverConstraint?.(c.id));
      row.addEventListener("pointerleave", () => handlers.hoverConstraint?.(null));
      row.addEventListener("click", () => handlers.selectRelation(c.id));
      row.querySelector("button")!.addEventListener("click", (ev) => {
        ev.stopPropagation();
        handlers.deleteRelation(c.id);
      });
      list.appendChild(row);
    }
  }

  // Dimensions Group
  const gDims = makeGroupBox("sk-dims", `草图尺寸 (${dims.length})`, `<div class="pm-dims" id="pm-dims"></div>`);
  body.appendChild(gDims);
  const dimBox = gDims.querySelector<HTMLElement>("#pm-dims")!;
  if (dims.length === 0) {
    dimBox.innerHTML = `<span>暂无驱动尺寸</span><span></span>`;
  } else {
    for (const d of dims) {
      const span = document.createElement("span");
      span.textContent = dimensionLabel(d, units);
      const actions = document.createElement("div");
      actions.style.display = "flex";
      actions.style.gap = "3px";
      const edit = document.createElement("button");
      edit.type = "button";
      edit.className = "relbtn";
      edit.textContent = "改";
      edit.addEventListener("click", async () => {
        if (handlers.openInlineDimension) {
          handlers.openInlineDimension(d.id, d.value ?? 0);
          return;
        }
        const v = await askNumber("修改尺寸", dimensionLabel(d, units), d.value ?? 0);
        if (v !== null) handlers.editDimension(d.id, v);
      });
      const del = document.createElement("button");
      del.type = "button";
      del.className = "relbtn";
      del.textContent = "✕";
      del.title = "删除尺寸";
      del.addEventListener("click", () => handlers.deleteRelation(d.id));
      actions.append(edit, del);
      dimBox.append(span, actions);
    }
  }
}

function toolDisplayName(tool: string): string {
  const names: Record<string, string> = {
    rect: "矩形", rectCenter: "中心矩形", rect3pt: "3点矩形", parallelogram: "平行四边形",
    circle: "圆", circle3pt: "周边圆", arc: "圆弧", arcTangent: "切线弧", arc3pt: "3点圆弧",
    slot: "直槽口", slotCenter: "中心槽口", slotArc: "圆弧槽口", slotCenterArc: "中心点圆弧槽口",
    polygon: "多边形", offset: "等距实体", fillet: "草图圆角", chamfer: "草图倒角",
    line: "直线", centerline: "中心线", midpointLine: "中点线",
    // W2-C
    parabola: "抛物线", conic: "圆锥曲线", partialEllipse: "部分椭圆", centerpointArcSlot: "中心点圆弧槽口", split: "分割实体",
  };
  return names[tool] ?? tool;
}

function buildSketchToolOptionsHTML(tool: string, opts: SketchToolOptions, units: UnitSystem): string {
  const u = unitLabel(units);
  if (tool.startsWith("rect") || tool === "parallelogram") {
    const m = opts.rectMode ?? (tool === "rectCenter" ? "center" : tool === "rect3pt" ? "threePt" : tool === "parallelogram" ? "parallelogram" : "corner");
    return `
      <div class="pm-seg">
        <button type="button" data-rect-mode="corner" class="${m === "corner" ? "on" : ""}">边角</button>
        <button type="button" data-rect-mode="center" class="${m === "center" ? "on" : ""}">中心</button>
        <button type="button" data-rect-mode="threePt" class="${m === "threePt" ? "on" : ""}">3点</button>
      </div>
      <label class="pm-check"><input type="checkbox" id="tool-constr" ${opts.construction ? "checked" : ""}/>作为构造线</label>`;
  }
  if (tool === "polygon") {
    const sides = opts.polygonSides ?? 6;
    const ins = opts.polygonInscribed ?? true;
    return `
      <div class="pm-row"><label>边数</label><input type="number" id="tool-poly-sides" min="3" max="40" step="1" value="${sides}"/></div>
      <div class="pm-seg">
        <button type="button" data-poly-ins="1" class="${ins ? "on" : ""}">内切圆</button>
        <button type="button" data-poly-ins="0" class="${!ins ? "on" : ""}">外接圆</button>
      </div>`;
  }
  if (tool.startsWith("slot")) {
    const w = toUserUnit(opts.slotWidth ?? 10, units);
    return `<div class="pm-row"><label>槽宽</label><input type="number" id="tool-slot-w" min="0.1" step="1" value="${w}"/><span class="unit">${u}</span></div>`;
  }
  if (tool === "offset") {
    const d = toUserUnit(opts.offsetDistance ?? 5, units);
    return `
      <div class="pm-row"><label>等距距离</label><input type="number" id="tool-off-d" min="0.01" step="1" value="${d}"/><span class="unit">${u}</span></div>
      <label class="pm-check"><input type="checkbox" id="tool-off-bi" ${opts.offsetBidirectional ? "checked" : ""}/>双向等距</label>`;
  }
  if (tool === "fillet") {
    const r = toUserUnit(opts.filletRadius ?? 3, units);
    return `<div class="pm-row"><label>圆角半径</label><input type="number" id="tool-fil-r" min="0.01" step="0.5" value="${r}"/><span class="unit">${u}</span></div>`;
  }
  if (tool === "chamfer") {
    const d = toUserUnit(opts.chamferDistance ?? 3, units);
    return `<div class="pm-row"><label>倒角距离</label><input type="number" id="tool-cha-d" min="0.01" step="0.5" value="${d}"/><span class="unit">${u}</span></div>`;
  }
  if (tool === "line" || tool === "circle" || tool === "circle3pt" || tool.startsWith("arc")) {
    return `<label class="pm-check"><input type="checkbox" id="tool-constr" ${opts.construction ? "checked" : ""}/>作为构造线</label>`;
  }
  return "";
}

function bindSketchToolOptionEvents(container: HTMLElement, handlers: SketchPanelHandlers, units: UnitSystem) {
  container.querySelectorAll<HTMLButtonElement>("[data-rect-mode]").forEach((b) => {
    b.addEventListener("click", () => handlers.updateToolOptions?.({ rectMode: b.dataset.rectMode as SketchToolOptions["rectMode"] }));
  });
  container.querySelectorAll<HTMLButtonElement>("[data-poly-ins]").forEach((b) => {
    b.addEventListener("click", () => handlers.updateToolOptions?.({ polygonInscribed: b.dataset.polyIns === "1" }));
  });
  container.querySelector<HTMLInputElement>("#tool-constr")?.addEventListener("change", (e) => {
    handlers.updateToolOptions?.({ construction: (e.target as HTMLInputElement).checked });
  });
  container.querySelector<HTMLInputElement>("#tool-poly-sides")?.addEventListener("change", (e) => {
    handlers.updateToolOptions?.({ polygonSides: Math.max(3, Math.min(40, Number((e.target as HTMLInputElement).value))) });
  });
  container.querySelector<HTMLInputElement>("#tool-slot-w")?.addEventListener("change", (e) => {
    handlers.updateToolOptions?.({ slotWidth: fromUserUnit(Number((e.target as HTMLInputElement).value), units) });
  });
  container.querySelector<HTMLInputElement>("#tool-off-d")?.addEventListener("change", (e) => {
    handlers.updateToolOptions?.({ offsetDistance: fromUserUnit(Number((e.target as HTMLInputElement).value), units) });
  });
  container.querySelector<HTMLInputElement>("#tool-off-bi")?.addEventListener("change", (e) => {
    handlers.updateToolOptions?.({ offsetBidirectional: (e.target as HTMLInputElement).checked });
  });
  container.querySelector<HTMLInputElement>("#tool-fil-r")?.addEventListener("change", (e) => {
    handlers.updateToolOptions?.({ filletRadius: fromUserUnit(Number((e.target as HTMLInputElement).value), units) });
  });
  container.querySelector<HTMLInputElement>("#tool-cha-d")?.addEventListener("change", (e) => {
    handlers.updateToolOptions?.({ chamferDistance: fromUserUnit(Number((e.target as HTMLInputElement).value), units) });
  });
}

function entityKindLabel(kind: string): string {
  // W2-C: Added parabola, conic, partial_ellipse, centerpoint_arc_slot, text
  return ({ line: "直线", centerline: "中心线", circle: "圆", arc: "圆弧", point: "点", ellipse: "椭圆", spline: "样条曲线", text: "文字", parabola: "抛物线", conic: "圆锥曲线", partial_ellipse: "部分椭圆", centerpoint_arc_slot: "中心点圆弧槽口" } as Record<string, string>)[kind] ?? kind;
}

function buildEntityParamsHTML(e: Entity, units: UnitSystem): string {
  const u = unitLabel(units);
  let rows = "";
  if (e.kind === "line" || e.kind === "centerline") {
    const p0 = e.pts[0] ?? { x: 0, y: 0 }, p1 = e.pts[1] ?? { x: 0, y: 0 };
    const len = Math.hypot(p1.x - p0.x, p1.y - p0.y);
    rows = `
      <div class="pm-dims">
        <span>长度</span><span>${toUserUnit(len, units)} ${u}</span>
        <span>起点</span><span>(${toUserUnit(p0.x, units)}, ${toUserUnit(p0.y, units)})</span>
        <span>终点</span><span>(${toUserUnit(p1.x, units)}, ${toUserUnit(p1.y, units)})</span>
      </div>`;
  } else if (e.kind === "circle") {
    const r = toUserUnit(e.radius ?? 0, units);
    rows = `<div class="pm-row"><label>半径</label><input type="number" id="sk-ent-r" step="0.5" min="0.01" value="${r}"/><span class="unit">${u}</span></div>`;
  } else if (e.kind === "point" && e.pts[0]) {
    rows = `<div class="pm-dims"><span>坐标</span><span>(${toUserUnit(e.pts[0].x, units)}, ${toUserUnit(e.pts[0].y, units)}) ${u}</span></div>`;
  }
  return `${rows}<label class="pm-check"><input type="checkbox" id="sk-constr" ${e.construction ? "checked" : ""}/>作为构造线</label>`;
}

function dimensionLabel(c: Constraint, units: UnitSystem = "MMGS"): string {
  const v = c.value ?? 0;
  if (c.kind === "diameter") return `⌀${toUserUnit(v, units)} ${unitLabel(units)}`;
  if (c.kind === "radius") return `R${toUserUnit(v, units)} ${unitLabel(units)}`;
  if (c.kind === "angle") return `${Number(v.toFixed(2))}°`;
  return `${toUserUnit(v, units)} ${unitLabel(units)}`;
}

function relationGlyph(kind: string): string {
  const g: Record<string, string> = {
    coincident: "⌖", horizontal: "—", vertical: "|", parallel: "∥",
    perpendicular: "⊥", tangent: "⏊", concentric: "◎", equal: "=",
    equalRadius: "=R", midpoint: "M", pointOnLine: "•/", pointOnCircle: "•○",
    symmetric: "⇋", fixed: "⚓", collinear: "⋯",
  };
  return g[kind] ?? "◇";
}

function constraintLabel(c: Constraint): string {
  const names: Record<string, string> = {
    coincident: "重合", horizontal: "水平", vertical: "竖直", parallel: "平行",
    perpendicular: "垂直", tangent: "相切", concentric: "同心", equal: "相等",
    equalRadius: "等半径", midpoint: "中点", pointOnLine: "点在线上",
    pointOnCircle: "点在圆上", symmetric: "对称", fixed: "固定", collinear: "共线",
    distance: "距离", diameter: "直径", radius: "半径", angle: "角度",
  };
  return names[c.kind] ?? c.kind;
}

function relationChoicesForSelection(
  sk: SketchView,
  selectedIds: string[],
  selectedPts: { entity: string; point: number }[],
): { kind: string; label: string; glyph: string }[] {
  const entities = entitiesOf(sk);
  const picked = selectedIds.length ? entities.filter((e) => selectedIds.includes(e.id)) : [];
  const kinds = new Set(picked.map((e) => e.kind));
  const out: { kind: string; label: string; glyph: string }[] = [];
  const add = (kind: string, label: string) => out.push({ kind, label, glyph: relationGlyph(kind) });

  if (selectedPts.length >= 2 || (selectedPts.length === 1 && picked.length >= 1)) {
    add("coincident", "重合");
    add("horizontal", "水平对齐");
    add("vertical", "竖直对齐");
    if (picked.some((e) => e.kind === "line" || e.kind === "centerline")) add("midpoint", "中点");
  }
  if (picked.length === 1) {
    const k = picked[0]!.kind;
    if (k === "line" || k === "centerline") {
      add("horizontal", "水平");
      add("vertical", "竖直");
    }
    add("fixed", "固定");
    return out;
  }
  if (picked.length >= 2) {
    const lineCount = picked.filter((e) => e.kind === "line" || e.kind === "centerline").length;
    const curveCount = picked.filter((e) => e.kind === "circle" || e.kind === "arc").length;
    if (lineCount >= 2) {
      add("parallel", "平行");
      add("perpendicular", "垂直");
      add("collinear", "共线");
      add("equal", "等长");
    }
    if (curveCount >= 1 && lineCount >= 1) add("tangent", "相切");
    if (curveCount >= 2) {
      add("concentric", "同心");
      add("tangent", "相切");
      add("equalRadius", "等半径");
    }
    if (kinds.has("point")) add("coincident", "重合");
    add("fixed", "固定");
    return out;
  }

  // Fallback when controller hasn't synced sketch selection yet
  const allKinds = new Set(entities.map((e) => e.kind));
  add("horizontal", "水平");
  add("vertical", "竖直");
  if (allKinds.has("line") || allKinds.has("centerline")) {
    add("parallel", "平行");
    add("perpendicular", "垂直");
    add("collinear", "共线");
    add("equal", "等长");
  }
  if (allKinds.has("circle") || allKinds.has("arc")) {
    add("tangent", "相切");
    add("concentric", "同心");
    add("equalRadius", "等半径");
  }
  add("coincident", "重合");
  add("midpoint", "中点");
  add("fixed", "固定");
  return out;
}

// ---- Feature PropertyManager ----------------------------------------------

export interface FeatureDraft extends PartAdvDraftFields { // W2-B
  kind: string;
  op: "boss" | "cut" | "surface";
  sketchId: string;
  depth: number;
  reverse: boolean;
  midplane: boolean;
  both: boolean;
  through: boolean;
  angle: number;
  axis: "x" | "y" | "z";
  diameter: number;
  counterbore: number;
  counterboreDepth: number;
  countersink: number;
  countersinkAngle: number;
  sourceFeature: string;
  count: number;
  spacing: { x: number; y: number; z: number };
  distance: number;
  radius: number;
  edges: EdgeRef[];
  draft: number;
  thickness: number;
  faces: FaceRef[];
  pathSketchId: string;
  secondSketchId: string;
  mirrorPlane: "Front" | "Top" | "Right";
  merge: boolean;
  scaleFactor: number;
  // Extended SolidWorks Wave 2 parameters (all optional with safe defaults)
  editingFeatureId?: string;
  endCondition?: string;
  depth2?: number;
  draft2?: number;
  draftOutward?: boolean;
  thin?: boolean;
  thinThickness?: number;
  thinType?: string;
  angle2?: number;
  revolveDir2?: boolean;
  dir2Count?: number;
  dir2Spacing?: { x: number; y: number; z: number };
  chamferType?: "distanceDistance" | "angleDistance";
  distance2?: number;
  chamferAngle?: number;
  tangentPropagation?: boolean;
  shellOutward?: boolean;
  activeSlot?: string;
  previewVisible?: boolean;
  holeType?: string;
  editId?: string;
  axisEntityId?: string;
  holeStandard?: string;
  holeSize?: string;
  count2?: number;
  spacing2?: { x: number; y: number; z: number };
  targetFaces?: FaceRef[];
  profileSketchIds?: string[];
  guideSketchIds?: string[];
  twistDeg?: number;
  mirrorPlaneFace?: FaceRef;
  axisRef?: EdgeRef;
  tangentProp?: boolean;
  combineOp?: string;
  refPlaneId?: string;
  refAxisId?: string;
  // Surfaces suite parameters
  capEnds?: boolean;
  surfaceId?: string;
  surfaceIds?: string[];
  trimToolKind?: "plane" | "sketch" | "surface";
  trimToolId?: string;
  trimMode?: "standard" | "mutual";
  trimKeep?: boolean;
  tryFormSolid?: boolean;
  mergeEntities?: boolean;
  knitTolerance?: number;
  thickenSide?: "side1" | "both" | "side2";
  flipCut?: boolean;
  flipOffset?: boolean;
}

export function defaultDraft(kind: string, them: FeatureDraft | null, snap: Snapshot): FeatureDraft {
  const isCut = kind === "extrudeCut" || kind === "revolveCut" || kind === "sweep_cut" || kind === "loft_cut" || kind === "boundary_cut"; // W2-B
  const normalizedKind =
    kind === "extrudeCut" ? "extrude" :
    kind === "revolveCut" ? "revolve" :
    kind === "sweep_cut" ? "sweep" :
    kind === "loft_cut" ? "loft" :
    kind === "boundary_cut" ? "boundary" : kind; // W2-B
  const base: FeatureDraft = {
    kind: normalizedKind,
    op: isCut ? "cut" : "boss",
    sketchId: "",
    depth: 20,
    reverse: false,
    midplane: false,
    both: false,
    through: false,
    angle: 360,
    axis: "z",
    diameter: 10,
    counterbore: 0,
    counterboreDepth: 0,
    countersink: 0,
    countersinkAngle: 82,
    sourceFeature: "",
    count: 3,
    spacing: { x: 30, y: 0, z: 0 },
    distance: 2,
    radius: 2,
    edges: [],
    draft: 0,
    thickness: 2,
    faces: [],
    pathSketchId: "",
    secondSketchId: "",
    mirrorPlane: "Front",
    merge: true,
    scaleFactor: 2,
    endCondition: "blind",
    depth2: 10,
    draft2: 0,
    draftOutward: false,
    thin: false,
    thinThickness: 2,
    thinType: "oneDir",
    angle2: 90,
    revolveDir2: false,
    dir2Count: 1,
    dir2Spacing: { x: 0, y: 30, z: 0 },
    chamferType: "distanceDistance",
    distance2: 2,
    chamferAngle: 45,
    tangentPropagation: true,
    shellOutward: false,
    activeSlot: normalizedKind === "fillet" || normalizedKind === "chamfer" || normalizedKind === "surfacePlanar"
      ? "edges"
      : normalizedKind === "shell" || normalizedKind === "surfaceOffset"
        ? "faces"
        : normalizedKind === "surfaceKnit"
          ? "surfaces"
          : normalizedKind === "surfaceTrim" || normalizedKind === "surfaceThicken" || normalizedKind === "surfaceCut"
            ? "surface"
            : "sketch",
    previewVisible: true,
    holeType: "straight",
    capEnds: false,
    surfaceId: "",
    surfaceIds: [],
    trimToolKind: "plane",
    trimToolId: "Right",
    trimMode: "standard",
    trimKeep: true,
    tryFormSolid: true,
    mergeEntities: false,
    knitTolerance: 0.05,
    thickenSide: "side1",
    flipCut: false,
    flipOffset: false,
  };
  if (them) return { ...base, ...them };
  const unused = snap.sketches.filter((s) => !snap.features.some((f) => f.sketchId === s.id));
  base.sketchId = unused[0]?.id ?? snap.sketches[0]?.id ?? "";
  base.sourceFeature = snap.features[0]?.id ?? "";
  const surfBodies = (snap as SnapshotEx).surfaceBodies ?? [];
  base.surfaceId = surfBodies[0]?.id ?? "";
  if (normalizedKind === "surfaceKnit") {
    base.surfaceIds = surfBodies.map((sb) => sb.id);
    base.op = "surface";
  }
  if (normalizedKind === "surfaceExtrude" || normalizedKind === "surfaceRevolve" || normalizedKind === "surfaceSweep" ||
      normalizedKind === "surfaceLoft" || normalizedKind === "surfacePlanar" || normalizedKind === "surfaceOffset" ||
      normalizedKind === "surfaceTrim") {
    base.op = "surface";
  }
  if (normalizedKind === "surfaceRevolve") {
    base.axis = "y";
  }
  if (normalizedKind === "surfaceOffset") {
    base.distance = 0;
  }
  if (normalizedKind === "surfaceThicken") {
    base.op = "boss";
    base.thickness = 2;
    base.merge = false;
  }
  if (normalizedKind === "surfaceCut") {
    base.op = "cut";
  }
  if (normalizedKind === "sweep" || normalizedKind === "surfaceSweep") {
    base.pathSketchId = (snap.sketches3d ?? [])[0]?.id ?? unused[1]?.id ?? snap.sketches.find((s) => s.id !== base.sketchId)?.id ?? ""; // W2-C
  }
  if (normalizedKind === "loft" || normalizedKind === "surfaceLoft") {
    base.secondSketchId = unused[1]?.id ?? snap.sketches.find((s) => s.id !== base.sketchId)?.id ?? "";
  }
  if (normalizedKind === "hole") {
    base.op = "cut";
    base.through = true;
  }
  if (normalizedKind === "circularPattern") {
    base.count = 4;
    base.angle = 360;
    base.axis = "z";
  }
  return base;
}

export interface FeaturePanelHandlers {
  update(patch: Partial<FeatureDraft>): void;
  ok(): void;
  cancel(): void;
  pickSource(slot?: string): void;
  togglePreview?(visible: boolean): void;
  units?: UnitSystem;
  holeStandards?: HoleStandardSpec[];
}

const DEFAULT_HOLE_STANDARDS: HoleStandardSpec[] = (() => {
  const out: HoleStandardSpec[] = [];
  const iso: [string, number, number, number, number, number, number][] = [
    ["M2", 0.4, 2.4, 1.6, 4.4, 2.0, 4.4],
    ["M2.5", 0.45, 2.9, 2.05, 5.4, 2.5, 5.5],
    ["M3", 0.5, 3.4, 2.5, 6.5, 3.0, 6.6],
    ["M4", 0.7, 4.5, 3.3, 8.0, 4.0, 8.8],
    ["M5", 0.8, 5.5, 4.2, 9.5, 5.0, 11.0],
    ["M6", 1.0, 6.6, 5.0, 11.0, 6.0, 13.2],
    ["M8", 1.25, 9.0, 6.8, 14.5, 8.0, 17.6],
    ["M10", 1.5, 11.0, 8.5, 17.5, 10.0, 22.0],
    ["M12", 1.75, 13.5, 10.2, 20.0, 12.0, 26.4],
    ["M16", 2.0, 17.5, 14.0, 26.0, 16.0, 33.0],
    ["M20", 2.5, 22.0, 17.5, 33.0, 20.0, 40.0],
  ];
  for (const [size, pitch, clear, tap, cbDia, cbDepth, csDia] of iso) {
    out.push(
      { standard: "ISO", size, holeType: "hole", diameter: clear },
      { standard: "ISO", size, holeType: "counterbore", diameter: clear, counterbore: cbDia, counterboreDepth: cbDepth },
      { standard: "ISO", size, holeType: "countersink", diameter: clear, countersink: csDia, countersinkAngle: 90 },
      { standard: "ISO", size, holeType: "tap", diameter: tap, tapDrill: tap, pitch },
    );
  }
  const ansi: [string, number, number, number, number, number][] = [
    ["#6", 3.66, 2.72, 6.35, 3.5, 7.8],
    ["#8", 4.50, 3.45, 7.54, 4.2, 9.2],
    ["#10", 5.10, 3.80, 8.73, 4.8, 10.5],
    ["1/4\"", 6.76, 5.10, 10.32, 6.4, 13.5],
    ["5/16\"", 8.33, 6.50, 12.70, 7.9, 16.7],
    ["3/8\"", 10.08, 7.95, 15.08, 9.5, 19.9],
    ["1/2\"", 13.50, 10.72, 19.84, 12.7, 26.2],
  ];
  for (const [size, clear, tap, cbDia, cbDepth, csDia] of ansi) {
    out.push(
      { standard: "ANSI", size, holeType: "hole", diameter: clear },
      { standard: "ANSI", size, holeType: "counterbore", diameter: clear, counterbore: cbDia, counterboreDepth: cbDepth },
      { standard: "ANSI", size, holeType: "countersink", diameter: clear, countersink: csDia, countersinkAngle: 82 },
      { standard: "ANSI", size, holeType: "tap", diameter: tap, tapDrill: tap },
    );
  }
  return out;
})();

function normalizeHoleLookupType(holeType?: string): string {
  if (!holeType || holeType === "straight") return "hole";
  return holeType;
}

export function renderFeaturePanel(host: HTMLElement, snap: Snapshot, draft: FeatureDraft, handlers: FeaturePanelHandlers) {
  host.replaceChildren();
  const units = handlers.units ?? normalizeUnitSystem((snap as SnapshotEx).units);
  const u = unitLabel(units);
  const wrap = document.createElement("div");
  wrap.className = "property";

  const kindLabel = partAdvFeatureLabel(draft.kind, draft.op) ?? ({ // W2-B
    extrude: draft.op === "cut" ? "切除-拉伸" : "凸台-拉伸",
    revolve: draft.op === "cut" ? "切除-旋转" : "凸台-旋转",
    sweep: "扫描",
    loft: "放样",
    hole: "异型孔向导",
    pattern: "线性阵列",
    circularPattern: "圆周阵列",
    mirror: "镜像",
    chamfer: "倒角",
    fillet: "圆角",
    shell: "抽壳",
    scale: "缩放",
    surfaceExtrude: "拉伸曲面",
    surfaceRevolve: "旋转曲面",
    surfaceSweep: "扫描曲面",
    surfaceLoft: "放样曲面",
    surfacePlanar: "平面区域",
    surfaceOffset: "等距曲面",
    surfaceTrim: "剪裁曲面",
    surfaceKnit: "缝合曲面",
    surfaceThicken: "加厚",
    surfaceCut: "使用曲面切除",
  } as Record<string, string>)[draft.kind] ?? draft.kind;

  const surfBodies = (snap as SnapshotEx).surfaceBodies ?? [];
  const surfaceOptions = surfBodies.map((sb) => `<option value="${sb.id}" ${sb.id === draft.surfaceId ? "selected" : ""}>${escapeHTML(sb.name || sb.id)}${sb.closed ? "（闭合）" : ""}</option>`).join("");
  const trimToolSurfOptions = surfBodies.map((sb) => `<option value="${sb.id}" ${sb.id === draft.trimToolId ? "selected" : ""}>${escapeHTML(sb.name || sb.id)}</option>`).join("");
  const trimToolSketchOptions = snap.sketches.map((s) => `<option value="${s.id}" ${s.id === draft.trimToolId ? "selected" : ""}>${escapeHTML(s.name)}</option>`).join("");
  const refPlaneOptions = [
    `<option value="Front" ${draft.trimToolId === "Front" ? "selected" : ""}>前视基准面</option>`,
    `<option value="Top" ${draft.trimToolId === "Top" ? "selected" : ""}>上视基准面</option>`,
    `<option value="Right" ${draft.trimToolId === "Right" ? "selected" : ""}>右视基准面</option>`,
    ...((snap as SnapshotEx).refPlanes ?? []).map((rp) => `<option value="${rp.id}" ${rp.id === draft.trimToolId ? "selected" : ""}>${escapeHTML(rp.name)}</option>`),
  ].join("");

  const sketchOptions = snap.sketches.map((s) => `<option value="${s.id}" ${s.id === draft.sketchId ? "selected" : ""}>${escapeHTML(s.name)}（${escapeHTML(s.support)}）</option>`).join("");
  // W2-C: Allow both 2D sketches and 3D sketches as Sweep path options!
  const pathOptions = [
    ...snap.sketches.map((s) => `<option value="${s.id}" ${s.id === draft.pathSketchId ? "selected" : ""}>${escapeHTML(s.name)}</option>`),
    ...(snap.sketches3d ?? []).map((s3) => `<option value="${s3.id}" ${s3.id === draft.pathSketchId ? "selected" : ""}>${escapeHTML(s3.name)} (3D)</option>`),
  ].join("");
  const secondOptions = snap.sketches.map((s) => `<option value="${s.id}" ${s.id === draft.secondSketchId ? "selected" : ""}>${escapeHTML(s.name)}</option>`).join("");
  const featureOptions = snap.features.map((f) => `<option value="${f.id}" ${f.id === draft.sourceFeature ? "selected" : ""}>${escapeHTML(f.name)}</option>`).join("");
  const activeSlot = draft.activeSlot ?? "sketch";
  const previewOn = draft.previewVisible ?? true;

  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon(featureIconName(draft.kind, draft.op))} ${draft.editingFeatureId ? `编辑 ${kindLabel}` : kindLabel}</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn ${previewOn ? "on" : ""}" id="pm-preview" title="显示/隐藏实时预览">${icon("eye")}</button>
          <button type="button" class="iconbtn ok" id="pm-ok" title="确定 (Enter)">✓</button>
          <button type="button" class="iconbtn cancel" id="pm-cancel" title="取消 (Esc)">✕</button>
        </div>
      </div>
    </div>
    <div class="pm-body" id="pm-f-body"></div>`;
  host.appendChild(wrap);

  wrap.querySelector("#pm-ok")!.addEventListener("click", () => handlers.ok());
  wrap.querySelector("#pm-cancel")!.addEventListener("click", () => handlers.cancel());
  wrap.querySelector("#pm-preview")!.addEventListener("click", () => {
    const next = !previewOn;
    handlers.update({ previewVisible: next });
    handlers.togglePreview?.(next);
  });

  const body = wrap.querySelector<HTMLElement>("#pm-f-body")!;

  // Flyout FeatureManager Mini-Tree inside PropertyManager
  const flyout = document.createElement("div");
  flyout.className = "pm-flyout-tree";
  const flyOpen = !collapsedGroups.has("pm-flyout");
  flyout.innerHTML = `
    <button type="button" class="pm-group-hd" id="pm-fly-hd"><span>设计树 (${snap.title || "零件1"})</span><span>${flyOpen ? "▾" : "▸"}</span></button>
    <div class="pm-flyout-list" id="pm-fly-list" ${flyOpen ? "" : "hidden"}>
      ${snap.sketches.map((s) => `<div class="node ${draft.sketchId === s.id ? "selected" : ""}" data-pick-sketch="${s.id}" style="--depth:1"><span class="ico">${icon("sketch")}</span><span class="label">${escapeHTML(s.name)}</span></div>`).join("")}
      ${surfBodies.map((sb) => `<div class="node ${draft.surfaceId === sb.id ? "selected" : ""}" data-pick-surf="${sb.id}" style="--depth:1"><span class="ico">${icon("surface")}</span><span class="label">${escapeHTML(sb.name || sb.id)}</span></div>`).join("")}
      ${snap.features.map((f) => `<div class="node ${draft.sourceFeature === f.id ? "selected" : ""}" data-pick-feat="${f.id}" style="--depth:1"><span class="ico">${icon(featureIconName(f.kind, f.op))}</span><span class="label">${escapeHTML(f.name)}</span></div>`).join("")}
    </div>`;
  body.appendChild(flyout);
  flyout.querySelector("#pm-fly-hd")!.addEventListener("click", () => {
    if (collapsedGroups.has("pm-flyout")) collapsedGroups.delete("pm-flyout");
    else collapsedGroups.add("pm-flyout");
    const open = !collapsedGroups.has("pm-flyout");
    flyout.querySelector<HTMLElement>("#pm-fly-list")!.hidden = !open;
    flyout.querySelector("#pm-fly-hd")!.lastElementChild!.textContent = open ? "▾" : "▸";
  });
  flyout.querySelectorAll<HTMLElement>("[data-pick-sketch]").forEach((n) => {
    n.addEventListener("click", () => handlers.update({ sketchId: n.dataset.pickSketch! }));
  });
  flyout.querySelectorAll<HTMLElement>("[data-pick-surf]").forEach((n) => {
    n.addEventListener("click", () => {
      const sid = n.dataset.pickSurf!;
      if (draft.kind === "surfaceKnit" || (draft.kind === "surfaceTrim" && draft.trimMode === "mutual")) {
        const cur = draft.surfaceIds ?? [];
        const next = cur.includes(sid) ? cur.filter((x) => x !== sid) : [...cur, sid];
        handlers.update({ surfaceIds: next });
      } else {
        handlers.update({ surfaceId: sid });
      }
    });
  });
  flyout.querySelectorAll<HTMLElement>("[data-pick-feat]").forEach((n) => {
    n.addEventListener("click", () => handlers.update({ sourceFeature: n.dataset.pickFeat! }));
  });

  if (draft.kind === "extrude" || draft.kind === "revolve") {
    const opSeg = document.createElement("div");
    opSeg.className = "pm-row";
    opSeg.innerHTML = `
      <label>操作类型</label>
      <div class="pm-seg">
        <button type="button" data-op="boss" class="${draft.op === "boss" ? "on" : ""}">凸台</button>
        <button type="button" data-op="cut" class="${draft.op === "cut" ? "on" : ""}">切除</button>
      </div>`;
    body.appendChild(opSeg);
  }

  // W2-B: delegate advanced & extended feature fields to exclusive ui_part_adv module
  const renderedAdv = renderPartAdvFeatureFields(body, snap, draft, (patch) => handlers.update(patch), u);
  if (renderedAdv) {
    // Wire selbox focus switching below
  } else if (draft.kind === "extrude") {
    const endCond = draft.endCondition ?? (draft.midplane ? "midplane" : draft.through ? "through" : "blind");
    const dVal = toUserUnit(draft.depth, units);
    body.appendChild(makeGroupBox("f-dir1", "方向 1", `
      <div class="pm-row"><label>草图轮廓</label><select id="f-sketch">${sketchOptions || `<option value="">（无草图）</option>`}</select></div>
      <div class="pm-row"><label>终止条件</label>
        <select id="f-endcond">
          <option value="blind" ${endCond === "blind" ? "selected" : ""}>给定深度</option>
          <option value="through" ${endCond === "through" ? "selected" : ""}>完全贯穿</option>
          <option value="midplane" ${endCond === "midplane" ? "selected" : ""}>两侧对称</option>
          <option value="upToNext" ${endCond === "upToNext" ? "selected" : ""}>成形到下一面</option>
          <option value="upToSurface" ${endCond === "upToSurface" ? "selected" : ""}>成形到一面</option>
        </select>
      </div>
      <div class="pm-row">
        <label>深度</label>
        <div class="pm-spin"><input type="number" id="f-depth" value="${dVal}" step="1" min="0.01" ${endCond === "through" ? "disabled" : ""}/><div class="pm-spin-btns"><button type="button" data-step="f-depth:1">▲</button><button type="button" data-step="f-depth:-1">▼</button></div></div>
        <span class="unit">${u}</span>
        <button type="button" class="pm-flip ${draft.reverse ? "on" : ""}" id="f-reverse-btn" title="反向">⇄</button>
      </div>
      <div class="pm-row">
        <label>拔模角度</label>
        <div class="pm-spin"><input type="number" id="f-draft" value="${draft.draft}" step="1" min="-44" max="44"/><div class="pm-spin-btns"><button type="button" data-step="f-draft:1">▲</button><button type="button" data-step="f-draft:-1">▼</button></div></div>
        <span class="unit">°</span>
      </div>
      <label class="pm-check"><input type="checkbox" id="f-reverse" ${draft.reverse ? "checked" : ""}/>反方向</label>
      <label class="pm-check"><input type="checkbox" id="f-merge" ${draft.merge ? "checked" : ""}/>合并结果</label>
    `));

    const d2Val = toUserUnit(draft.depth2 ?? 10, units);
    body.appendChild(makeGroupBox("f-dir2", "方向 2", `
      <label class="pm-check"><input type="checkbox" id="f-both" ${draft.both ? "checked" : ""}/>启用方向 2</label>
      <div class="pm-row"><label>方向 2 深度</label><input type="number" id="f-depth2" value="${d2Val}" step="1" min="0.01" ${!draft.both ? "disabled" : ""}/><span class="unit">${u}</span></div>
    `));

    const thinVal = toUserUnit(draft.thinThickness ?? 2, units);
    body.appendChild(makeGroupBox("f-thin", "薄壁特征", `
      <label class="pm-check"><input type="checkbox" id="f-thin-en" ${draft.thin ? "checked" : ""}/>薄壁特征</label>
      <div class="pm-row"><label>壁厚</label><input type="number" id="f-thin-t" value="${thinVal}" step="0.5" min="0.05" ${!draft.thin ? "disabled" : ""}/><span class="unit">${u}</span></div>
    `));
  } else if (draft.kind === "revolve") {
    body.appendChild(makeGroupBox("f-rev", "旋转参数", `
      <div class="pm-row"><label>草图轮廓</label><select id="f-sketch">${sketchOptions || `<option value="">（无草图）</option>`}</select></div>
      <div class="pm-row"><label>旋转轴</label>
        <div class="pm-seg">
          <button type="button" data-axis="y" class="${draft.axis === "y" ? "on" : ""}">竖直 Y</button>
          <button type="button" data-axis="x" class="${draft.axis === "x" ? "on" : ""}">水平 X</button>
        </div>
        <button type="button" class="pm-flip ${draft.reverse ? "on" : ""}" id="f-reverse-btn" title="反向">⇄</button>
      </div>
      <div class="pm-row"><label>方向 1 角度</label><input type="number" id="f-angle" value="${draft.angle}" step="5" min="1" max="360"/><span class="unit">°</span></div>
      <label class="pm-check"><input type="checkbox" id="f-merge" ${draft.merge ? "checked" : ""}/>合并结果</label>
      <label class="pm-check"><input type="checkbox" id="f-thin-en" ${draft.thin ? "checked" : ""}/>薄壁特征</label>
    `));
  } else if (draft.kind === "hole") {
    const holeType = draft.holeType ?? (draft.counterbore > 0 ? "counterbore" : draft.countersink > 0 ? "countersink" : "straight");
    const normHoleType = normalizeHoleLookupType(holeType);
    const stdTable = handlers.holeStandards?.length ? handlers.holeStandards : DEFAULT_HOLE_STANDARDS;
    const holeStd = draft.holeStandard ?? "";
    const stdSizes = holeStd
      ? Array.from(new Set(stdTable.filter((s) => s.standard === holeStd && s.holeType === normHoleType).map((s) => s.size)))
      : [];
    const holeSize = holeStd && stdSizes.includes(draft.holeSize ?? "") ? (draft.holeSize ?? "") : (stdSizes[0] ?? "");
    const sizeOptions = stdSizes.map((sz) => `<option value="${escapeHTML(sz)}" ${sz === holeSize ? "selected" : ""}>${escapeHTML(sz)}</option>`).join("");
    body.appendChild(makeGroupBox("f-hole", "异型孔规格", `
      <div class="pm-row"><label>位置草图</label><select id="f-sketch">${sketchOptions || `<option value="">（无草图）</option>`}</select></div>
      <div class="pm-row"><label>孔类型</label>
        <div class="pm-seg">
          <button type="button" data-hole="hole" class="${normHoleType === "hole" ? "on" : ""}">直孔</button>
          <button type="button" data-hole="counterbore" class="${normHoleType === "counterbore" ? "on" : ""}">柱沉头</button>
          <button type="button" data-hole="countersink" class="${normHoleType === "countersink" ? "on" : ""}">锥沉头</button>
          <button type="button" data-hole="tap" class="${normHoleType === "tap" ? "on" : ""}">螺纹孔</button>
        </div>
      </div>
      <div class="pm-row"><label>标准</label>
        <select id="f-hstd">
          <option value="" ${holeStd === "" ? "selected" : ""}>自定义</option>
          <option value="ISO" ${holeStd === "ISO" ? "selected" : ""}>ISO 公制</option>
          <option value="ANSI" ${holeStd === "ANSI" ? "selected" : ""}>ANSI 英制</option>
        </select>
      </div>
      <div class="pm-row"><label>规格尺寸</label>
        <select id="f-hsize" ${!holeStd ? "disabled" : ""}>${sizeOptions || `<option value="">（自定义尺寸）</option>`}</select>
      </div>
      <div class="pm-row"><label>孔径</label><input type="number" id="f-dia" value="${toUserUnit(draft.diameter, units)}" step="0.5" min="0.1"/><span class="unit">${u}</span></div>
      <label class="pm-check"><input type="checkbox" id="f-through" ${draft.through ? "checked" : ""}/>完全贯穿</label>
      <div class="pm-row"><label>盲孔深度</label><input type="number" id="f-depth" value="${toUserUnit(draft.depth, units)}" step="1" min="0.1" ${draft.through ? "disabled" : ""}/><span class="unit">${u}</span></div>
      <div class="pm-row"><label>柱沉头径</label><input type="number" id="f-cb" value="${toUserUnit(draft.counterbore, units)}" step="0.5" min="0"/><span class="unit">${u}</span></div>
      <div class="pm-row"><label>沉头深度</label><input type="number" id="f-cbd" value="${toUserUnit(draft.counterboreDepth, units)}" step="0.5" min="0"/><span class="unit">${u}</span></div>
      <div class="pm-row"><label>锥沉头径</label><input type="number" id="f-cs" value="${toUserUnit(draft.countersink, units)}" step="0.5" min="0"/><span class="unit">${u}</span></div>
      <div class="pm-row"><label>锥沉头角</label><input type="number" id="f-csa" value="${draft.countersinkAngle}" step="1" min="1" max="179"/><span class="unit">°</span></div>
    `));
  } else if (draft.kind === "fillet" || draft.kind === "chamfer") {
    const isFillet = draft.kind === "fillet";
    const grp = makeGroupBox("f-edge", isFillet ? "圆角项目" : "倒角项目", `
      <div class="pm-selbox ${activeSlot === "edges" ? "active" : ""} ${draft.edges.length ? "populated" : ""}" data-slot="edges">
        <div class="pm-selbox-hd"><span>要${isFillet ? "圆角" : "倒角"}的边线 (${draft.edges.length})</span><button type="button" class="pm-selbox-clear" id="f-clear-edges">清除</button></div>
        <div class="pm-chips">${draft.edges.map((_, i) => `<span class="pm-chip">边线 ${i + 1}</span>`).join("") || `<span class="pm-note">在 3D 视图中单击边线（Ctrl/Shift 多选）</span>`}</div>
      </div>
      ${isFillet ? `
        <div class="pm-row"><label>半径</label><div class="pm-spin"><input type="number" id="f-rad" value="${toUserUnit(draft.radius, units)}" step="0.5" min="0.01"/><div class="pm-spin-btns"><button type="button" data-step="f-rad:0.5">▲</button><button type="button" data-step="f-rad:-0.5">▼</button></div></div><span class="unit">${u}</span></div>
        <label class="pm-check"><input type="checkbox" id="f-tanprop" ${draft.tangentPropagation ?? true ? "checked" : ""}/>切线延伸</label>
      ` : `
        <div class="pm-row"><label>距离</label><div class="pm-spin"><input type="number" id="f-dist" value="${toUserUnit(draft.distance, units)}" step="0.5" min="0.01"/><div class="pm-spin-btns"><button type="button" data-step="f-dist:0.5">▲</button><button type="button" data-step="f-dist:-0.5">▼</button></div></div><span class="unit">${u}</span></div>
        <div class="pm-row"><label>角度</label><input type="number" id="f-cang" value="${draft.chamferAngle ?? 45}" step="5" min="1" max="89"/><span class="unit">°</span></div>
      `}
    `);
    body.appendChild(grp);
    grp.querySelector("#f-clear-edges")?.addEventListener("click", (e) => {
      e.stopPropagation();
      handlers.update({ edges: [] });
    });
  } else if (draft.kind === "shell") {
    const grp = makeGroupBox("f-shell", "抽壳参数", `
      <div class="pm-row"><label>厚度</label><input type="number" id="f-thick" value="${toUserUnit(draft.thickness, units)}" step="0.5" min="0.01"/><span class="unit">${u}</span></div>
      <label class="pm-check"><input type="checkbox" id="f-shell-out" ${draft.shellOutward ? "checked" : ""}/>向外抽壳</label>
      <div class="pm-selbox ${activeSlot === "faces" ? "active" : ""} ${draft.faces.length ? "populated" : ""}" data-slot="faces">
        <div class="pm-selbox-hd"><span>要移除的面 (${draft.faces.length})</span><button type="button" class="pm-selbox-clear" id="f-clear-faces">清除</button></div>
        <div class="pm-chips">${draft.faces.map((_, i) => `<span class="pm-chip">面 ${i + 1}</span>`).join("") || `<span class="pm-note">单击实体面移除（不选则生成封闭空心体）</span>`}</div>
      </div>
    `);
    body.appendChild(grp);
    grp.querySelector("#f-clear-faces")?.addEventListener("click", (e) => {
      e.stopPropagation();
      handlers.update({ faces: [] });
    });
  } else if (draft.kind === "circularPattern") {
    body.appendChild(makeGroupBox("f-cpat", "圆周阵列参数", `
      <div class="pm-row"><label>要阵列特征</label><select id="f-src">${featureOptions || `<option value="">（无）</option>`}</select></div>
      <div class="pm-row"><label>阵列轴</label>
        <div class="pm-seg">
          <button type="button" data-axis="x" class="${draft.axis === "x" ? "on" : ""}">X</button>
          <button type="button" data-axis="y" class="${draft.axis === "y" ? "on" : ""}">Y</button>
          <button type="button" data-axis="z" class="${draft.axis === "z" ? "on" : ""}">Z</button>
        </div>
      </div>
      <div class="pm-row"><label>实例数</label><input type="number" id="f-count" value="${draft.count}" step="1" min="2"/></div>
      <div class="pm-row"><label>角度</label><input type="number" id="f-angle" value="${draft.angle}" step="15" min="1" max="360"/><span class="unit">°</span></div>
    `));
  } else if (draft.kind === "pattern") {
    body.appendChild(makeGroupBox("f-lpat", "方向 1 线性阵列", `
      <div class="pm-row"><label>要阵列特征</label><select id="f-src">${featureOptions || `<option value="">（无）</option>`}</select></div>
      <div class="pm-row"><label>实例数</label><input type="number" id="f-count" value="${draft.count}" step="1" min="2"/></div>
      <div class="pm-row"><label>间距 X</label><input type="number" id="f-dx" value="${toUserUnit(draft.spacing.x, units)}" step="1"/><span class="unit">${u}</span></div>
      <div class="pm-row"><label>间距 Y</label><input type="number" id="f-dy" value="${toUserUnit(draft.spacing.y, units)}" step="1"/><span class="unit">${u}</span></div>
      <div class="pm-row"><label>间距 Z</label><input type="number" id="f-dz" value="${toUserUnit(draft.spacing.z, units)}" step="1"/><span class="unit">${u}</span></div>
    `));
  } else if (draft.kind === "sweep") {
    body.appendChild(makeGroupBox("f-sweep", "轮廓与路径", `
      <div class="pm-row"><label>轮廓草图</label><select id="f-sketch">${sketchOptions || `<option value="">（无）</option>`}</select></div>
      <div class="pm-row"><label>路径草图</label><select id="f-path">${pathOptions || `<option value="">（无）</option>`}</select></div>
    `));
  } else if (draft.kind === "loft") {
    body.appendChild(makeGroupBox("f-loft", "放样轮廓", `
      <div class="pm-row"><label>轮廓 1</label><select id="f-sketch">${sketchOptions || `<option value="">（无）</option>`}</select></div>
      <div class="pm-row"><label>轮廓 2</label><select id="f-second">${secondOptions || `<option value="">（无）</option>`}</select></div>
    `));
  } else if (draft.kind === "mirror") {
    body.appendChild(makeGroupBox("f-mirror", "镜像基准面与实体", `
      <div class="pm-row"><label>镜像面</label>
        <div class="pm-seg">
          <button type="button" data-mirror="Front" class="${draft.mirrorPlane === "Front" ? "on" : ""}">前视</button>
          <button type="button" data-mirror="Top" class="${draft.mirrorPlane === "Top" ? "on" : ""}">上视</button>
          <button type="button" data-mirror="Right" class="${draft.mirrorPlane === "Right" ? "on" : ""}">右视</button>
        </div>
      </div>
      <label class="pm-check"><input type="checkbox" id="f-merge" ${draft.merge ? "checked" : ""}/>合并实体</label>
    `));
  } else if (draft.kind === "scale") {
    body.appendChild(makeGroupBox("f-scale", "比例缩放", `
      <div class="pm-row"><label>缩放比例</label><input type="number" id="f-scale" value="${draft.scaleFactor}" step="0.1" min="0.01"/><span class="unit">×</span></div>
    `));
  } else if (draft.kind === "draft") {
    body.appendChild(makeGroupBox("f-draft", "拔模参数", `
      <div class="pm-row"><label>拔模角度</label><input type="number" id="f-draft" value="${draft.draft || 3}" step="1" min="-44" max="44"/><span class="unit">°</span></div>
      <div class="pm-selbox ${activeSlot === "faces" ? "active" : ""} ${draft.faces.length ? "populated" : ""}" data-slot="faces">
        <div class="pm-selbox-hd"><span>要拔模的面 (${draft.faces.length})</span></div>
        <div class="pm-chips">${draft.faces.map((_, i) => `<span class="pm-chip">面 ${i + 1}</span>`).join("") || `<span class="pm-note">单击实体侧面选择拔模面</span>`}</div>
      </div>
    `));
  } else if (draft.kind === "rib") {
    body.appendChild(makeGroupBox("f-rib", "筋参数", `
      <div class="pm-row"><label>草图</label><select id="f-sketch">${sketchOptions || `<option value="">（无草图）</option>`}</select></div>
      <div class="pm-row"><label>厚度</label><input type="number" id="f-thick" value="${toUserUnit(draft.thickness, units)}" step="0.5" min="0.1"/><span class="unit">${u}</span></div>
      <label class="pm-check"><input type="checkbox" id="f-reverse" ${draft.reverse ? "checked" : ""}/>反转材料方向</label>
    `));
  } else if (draft.kind === "surfaceExtrude") {
    const ec = draft.endCondition || (draft.midplane ? "midplane" : draft.both ? "both" : "blind");
    body.appendChild(makeGroupBox("f-sext-sk", "轮廓草图（开放或闭合）", `
      <div class="pm-row"><label>草图</label><select id="f-sketch">${sketchOptions || `<option value="">（无草图）</option>`}</select></div>
    `));
    body.appendChild(makeGroupBox("f-sext-d1", "方向 1", `
      <div class="pm-row"><label>终止条件</label>
        <select id="f-endcond">
          <option value="blind" ${ec === "blind" ? "selected" : ""}>给定深度</option>
          <option value="midplane" ${ec === "midplane" ? "selected" : ""}>两侧对称</option>
          <option value="both" ${ec === "both" || ec === "twoDir" ? "selected" : ""}>双向拉伸</option>
        </select>
        <button type="button" class="pm-rev-btn ${draft.reverse ? "on" : ""}" id="f-reverse-btn" title="反向">⇄</button>
      </div>
      <div class="pm-row"><label>深度 D1</label><div class="pm-spin"><input type="number" id="f-depth" value="${toUserUnit(draft.depth, units)}" step="1" min="0.01"/><div class="pm-spin-btns"><button type="button" data-step="f-depth:1">▲</button><button type="button" data-step="f-depth:-1">▼</button></div></div><span class="unit">${u}</span></div>
      ${ec === "both" || ec === "twoDir" ? `<div class="pm-row"><label>深度 D2</label><input type="number" id="f-depth2" value="${toUserUnit(draft.depth2 ?? 10, units)}" step="1" min="0.01"/><span class="unit">${u}</span></div>` : ""}
      <div class="pm-row"><label>拔模角度</label><input type="number" id="f-draft" value="${draft.draft}" step="1" min="-44" max="44"/><span class="unit">°</span></div>
      <label class="pm-check"><input type="checkbox" id="f-cap-ends" ${draft.capEnds ? "checked" : ""}/>封端（仅闭合轮廓）</label>
    `));
  } else if (draft.kind === "surfaceRevolve") {
    body.appendChild(makeGroupBox("f-srev", "旋转曲面参数", `
      <div class="pm-row"><label>草图</label><select id="f-sketch">${sketchOptions || `<option value="">（无草图）</option>`}</select></div>
      <div class="pm-row"><label>旋转轴</label>
        <div class="pm-seg">
          <button type="button" data-axis="x" class="${draft.axis === "x" ? "on" : ""}">水平轴 X</button>
          <button type="button" data-axis="y" class="${draft.axis !== "x" ? "on" : ""}">竖直轴 Y</button>
        </div>
      </div>
      <div class="pm-row"><label>旋转角度</label><div class="pm-spin"><input type="number" id="f-angle" value="${draft.angle}" step="15" min="1" max="360"/><div class="pm-spin-btns"><button type="button" data-step="f-angle:15">▲</button><button type="button" data-step="f-angle:-15">▼</button></div></div><span class="unit">°</span></div>
      <label class="pm-check"><input type="checkbox" id="f-reverse" ${draft.reverse ? "checked" : ""}/>反向旋转</label>
    `));
  } else if (draft.kind === "surfaceSweep") {
    body.appendChild(makeGroupBox("f-ssw", "扫描曲面轮廓与路径", `
      <div class="pm-row"><label>轮廓草图</label><select id="f-sketch">${sketchOptions || `<option value="">（无）</option>`}</select></div>
      <div class="pm-row"><label>路径草图</label><select id="f-path">${pathOptions || `<option value="">（无）</option>`}</select></div>
      <div class="pm-row"><label>扭转角度</label><input type="number" id="f-twist" value="${draft.twistDeg ?? 0}" step="15"/><span class="unit">°</span></div>
    `));
  } else if (draft.kind === "surfaceLoft") {
    body.appendChild(makeGroupBox("f-sloft", "放样曲面轮廓", `
      <div class="pm-row"><label>轮廓 1</label><select id="f-sketch">${sketchOptions || `<option value="">（无）</option>`}</select></div>
      <div class="pm-row"><label>轮廓 2</label><select id="f-second">${secondOptions || `<option value="">（无）</option>`}</select></div>
      <div class="pm-note">支持开放曲线或闭合轮廓平滑放样生成片体</div>
    `));
  } else if (draft.kind === "surfacePlanar") {
    const grp = makeGroupBox("f-splanar", "平面区域边界", `
      <div class="pm-row"><label>闭合草图</label><select id="f-sketch"><option value="">（使用边线环）</option>${sketchOptions}</select></div>
      <div class="pm-selbox ${activeSlot === "edges" ? "active" : ""} ${draft.edges.length ? "populated" : ""}" data-slot="edges">
        <div class="pm-selbox-hd"><span>共面边线环 (${draft.edges.length})</span><button type="button" class="pm-selbox-clear" id="f-clear-edges">清除</button></div>
        <div class="pm-chips">${draft.edges.map((_, i) => `<span class="pm-chip">边线 ${i + 1}</span>`).join("") || `<span class="pm-note">选择闭合草图或在视图中点选共面闭合边线</span>`}</div>
      </div>
    `);
    body.appendChild(grp);
    grp.querySelector("#f-clear-edges")?.addEventListener("click", (e) => {
      e.stopPropagation();
      handlers.update({ edges: [] });
    });
  } else if (draft.kind === "surfaceOffset") {
    const grp = makeGroupBox("f-soff", "等距曲面参数", `
      <div class="pm-selbox ${activeSlot === "faces" ? "active" : ""} ${draft.faces.length ? "populated" : ""}" data-slot="faces">
        <div class="pm-selbox-hd"><span>要等距的曲面/面 (${draft.faces.length})</span><button type="button" class="pm-selbox-clear" id="f-clear-faces">清除</button></div>
        <div class="pm-chips">${draft.faces.map((_, i) => `<span class="pm-chip">面 ${i + 1}</span>`).join("") || `<span class="pm-note">在视图中单击实体面或曲面面（距离为 0 即复制曲面）</span>`}</div>
      </div>
      <div class="pm-row"><label>等距距离</label><div class="pm-spin"><input type="number" id="f-dist" value="${toUserUnit(draft.distance, units)}" step="1" min="0"/><div class="pm-spin-btns"><button type="button" data-step="f-dist:1">▲</button><button type="button" data-step="f-dist:-1">▼</button></div></div><span class="unit">${u}</span></div>
      <label class="pm-check"><input type="checkbox" id="f-flip-off" ${draft.flipOffset ? "checked" : ""}/>反转等距方向</label>
    `);
    body.appendChild(grp);
    grp.querySelector("#f-clear-faces")?.addEventListener("click", (e) => {
      e.stopPropagation();
      handlers.update({ faces: [] });
    });
  } else if (draft.kind === "surfaceTrim") {
    const mode = draft.trimMode ?? "standard";
    const toolKind = draft.trimToolKind ?? "plane";
    const keep = draft.trimKeep ?? true;
    const selSurfs = draft.surfaceIds ?? [];
    const grp = makeGroupBox("f-strim", "剪裁类型与选择", `
      <div class="pm-row"><label>剪裁类型</label>
        <div class="pm-seg">
          <button type="button" data-trimmode="standard" class="${mode === "standard" ? "on" : ""}">标准</button>
          <button type="button" data-trimmode="mutual" class="${mode === "mutual" ? "on" : ""}">相互</button>
        </div>
      </div>
      ${mode === "standard" ? `
        <div class="pm-row"><label>目标曲面</label><select id="f-surf-id">${surfaceOptions || `<option value="">（无曲面）</option>`}</select></div>
        <div class="pm-row"><label>剪裁工具类型</label>
          <div class="pm-seg">
            <button type="button" data-trimtool="plane" class="${toolKind === "plane" ? "on" : ""}">基准面</button>
            <button type="button" data-trimtool="sketch" class="${toolKind === "sketch" ? "on" : ""}">草图</button>
            <button type="button" data-trimtool="surface" class="${toolKind === "surface" ? "on" : ""}">曲面</button>
          </div>
        </div>
        <div class="pm-row"><label>剪裁工具</label>
          <select id="f-trim-tool-id">
            ${toolKind === "plane" ? refPlaneOptions : toolKind === "sketch" ? (trimToolSketchOptions || `<option value="">（无草图）</option>`) : (trimToolSurfOptions || `<option value="">（无曲面）</option>`)}
          </select>
        </div>
      ` : `
        <div class="pm-selbox ${activeSlot === "surfaces" ? "active" : ""} ${selSurfs.length ? "populated" : ""}" data-slot="surfaces">
          <div class="pm-selbox-hd"><span>相互剪裁曲面 (${selSurfs.length})</span><button type="button" class="pm-selbox-clear" id="f-clear-surfs">清除</button></div>
          <div class="pm-chips">${selSurfs.map((sid) => `<span class="pm-chip">${escapeHTML(surfBodies.find((b) => b.id === sid)?.name || sid)}</span>`).join("") || `<span class="pm-note">在视图或设计树中选择 2 个相交曲面</span>`}</div>
        </div>
      `}
      <div class="pm-row"><label>保留/移除</label>
        <div class="pm-seg">
          <button type="button" data-trimkeep="keep" class="${keep ? "on" : ""}">保留选择</button>
          <button type="button" data-trimkeep="remove" class="${!keep ? "on" : ""}">移除选择</button>
        </div>
      </div>
    `);
    body.appendChild(grp);
    grp.querySelector("#f-clear-surfs")?.addEventListener("click", (e) => {
      e.stopPropagation();
      handlers.update({ surfaceIds: [] });
    });
  } else if (draft.kind === "surfaceKnit") {
    const selSurfs = draft.surfaceIds ?? [];
    const grp = makeGroupBox("f-sknit", "缝合曲面选项", `
      <div class="pm-selbox ${activeSlot === "surfaces" ? "active" : ""} ${selSurfs.length ? "populated" : ""}" data-slot="surfaces">
        <div class="pm-selbox-hd"><span>要缝合的曲面 (${selSurfs.length})</span><button type="button" class="pm-selbox-clear" id="f-clear-surfs">清除</button></div>
        <div class="pm-chips">${selSurfs.map((sid) => `<span class="pm-chip">${escapeHTML(surfBodies.find((b) => b.id === sid)?.name || sid)}</span>`).join("") || `<span class="pm-note">留空将缝合全部曲面，或在设计树/视图点选</span>`}</div>
      </div>
      <div class="pm-row"><label>缝合公差</label><input type="number" id="f-knit-tol" value="${draft.knitTolerance ?? 0.05}" step="0.01" min="0.001"/><span class="unit">${u}</span></div>
      <label class="pm-check"><input type="checkbox" id="f-try-solid" ${draft.tryFormSolid ? "checked" : ""}/>尝试形成实体（闭合时自动生成实体）</label>
      <label class="pm-check"><input type="checkbox" id="f-merge-ents" ${draft.mergeEntities ? "checked" : ""}/>合并共面实体</label>
    `);
    body.appendChild(grp);
    grp.querySelector("#f-clear-surfs")?.addEventListener("click", (e) => {
      e.stopPropagation();
      handlers.update({ surfaceIds: [] });
    });
  } else if (draft.kind === "surfaceThicken") {
    const side = draft.thickenSide ?? "side1";
    body.appendChild(makeGroupBox("f-sthk", "加厚参数", `
      <div class="pm-row"><label>要加厚曲面</label><select id="f-surf-id">${surfaceOptions || `<option value="">（无曲面）</option>`}</select></div>
      <div class="pm-row"><label>加厚侧</label>
        <div class="pm-seg">
          <button type="button" data-thkside="side1" class="${side === "side1" ? "on" : ""}">侧 1</button>
          <button type="button" data-thkside="both" class="${side === "both" ? "on" : ""}">两侧</button>
          <button type="button" data-thkside="side2" class="${side === "side2" ? "on" : ""}">侧 2</button>
        </div>
      </div>
      <div class="pm-row"><label>厚度</label><div class="pm-spin"><input type="number" id="f-thick" value="${toUserUnit(draft.thickness, units)}" step="0.5" min="0.01"/><div class="pm-spin-btns"><button type="button" data-step="f-thick:0.5">▲</button><button type="button" data-step="f-thick:-0.5">▼</button></div></div><span class="unit">${u}</span></div>
      <label class="pm-check"><input type="checkbox" id="f-merge" ${draft.merge ? "checked" : ""}/>合并结果到已有实体</label>
    `));
  } else if (draft.kind === "surfaceCut") {
    body.appendChild(makeGroupBox("f-scut", "使用曲面切除参数", `
      <div class="pm-row"><label>切除曲面</label><select id="f-surf-id">${surfaceOptions || `<option value="">（无曲面）</option>`}</select></div>
      <label class="pm-check"><input type="checkbox" id="f-flip-cut" ${draft.flipCut ? "checked" : ""}/>反转切除侧</label>
    `));
  }

  const errEl = document.createElement("div");
  errEl.className = "pm-error";
  errEl.id = "pm-error";
  errEl.hidden = true;
  body.appendChild(errEl);

  // Wire Selection Box focus switching
  body.querySelectorAll<HTMLElement>(".pm-selbox[data-slot]").forEach((box) => {
    box.addEventListener("click", () => {
      handlers.update({ activeSlot: box.dataset.slot });
      handlers.pickSource(box.dataset.slot);
    });
  });

  // Wire numeric inputs with unit conversion
  const bindLinear = (id: string, key: keyof FeatureDraft) => {
    const el = body.querySelector<HTMLInputElement>(`#${id}`);
    el?.addEventListener("change", () => handlers.update({ [key]: fromUserUnit(Number(el.value), units) } as Partial<FeatureDraft>));
  };
  const bindRaw = (id: string, key: keyof FeatureDraft) => {
    const el = body.querySelector<HTMLInputElement>(`#${id}`);
    el?.addEventListener("change", () => handlers.update({ [key]: Number(el.value) } as Partial<FeatureDraft>));
  };
  bindLinear("f-depth", "depth");
  bindLinear("f-depth2", "depth2");
  bindLinear("f-thin-t", "thinThickness");
  bindLinear("f-dist", "distance");
  bindLinear("f-rad", "radius");
  bindLinear("f-dia", "diameter");
  bindLinear("f-cb", "counterbore");
  bindLinear("f-cbd", "counterboreDepth");
  bindLinear("f-cs", "countersink");
  bindLinear("f-thick", "thickness");
  bindRaw("f-angle", "angle");
  bindRaw("f-csa", "countersinkAngle");
  bindRaw("f-cang", "chamferAngle");
  bindRaw("f-count", "count");
  bindRaw("f-draft", "draft");
  bindRaw("f-scale", "scaleFactor");
  bindRaw("f-twist", "twistDeg");
  bindLinear("f-knit-tol", "knitTolerance");

  body.querySelectorAll<HTMLButtonElement>("[data-step]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const [inputId, deltaStr] = btn.dataset.step!.split(":");
      const el = body.querySelector<HTMLInputElement>(`#${inputId}`);
      if (!el || el.disabled) return;
      el.value = String(Number((Number(el.value) + Number(deltaStr)).toFixed(3)));
      el.dispatchEvent(new Event("change"));
    });
  });

  const dx = body.querySelector<HTMLInputElement>("#f-dx");
  const dy = body.querySelector<HTMLInputElement>("#f-dy");
  const dz = body.querySelector<HTMLInputElement>("#f-dz");
  const bindSpacing = () => handlers.update({
    spacing: {
      x: fromUserUnit(Number(dx?.value ?? 0), units),
      y: fromUserUnit(Number(dy?.value ?? 0), units),
      z: fromUserUnit(Number(dz?.value ?? 0), units),
    },
  });
  dx?.addEventListener("change", bindSpacing);
  dy?.addEventListener("change", bindSpacing);
  dz?.addEventListener("change", bindSpacing);

  const checkbox = (id: string, key: keyof FeatureDraft) => {
    const el = body.querySelector<HTMLInputElement>(`#${id}`);
    el?.addEventListener("change", () => handlers.update({ [key]: el.checked } as Partial<FeatureDraft>));
  };
  checkbox("f-reverse", "reverse");
  checkbox("f-both", "both");
  checkbox("f-through", "through");
  checkbox("f-merge", "merge");
  checkbox("f-thin-en", "thin");
  checkbox("f-tanprop", "tangentPropagation");
  checkbox("f-shell-out", "shellOutward");
  checkbox("f-cap-ends", "capEnds");
  checkbox("f-flip-off", "flipOffset");
  checkbox("f-try-solid", "tryFormSolid");
  checkbox("f-merge-ents", "mergeEntities");
  checkbox("f-flip-cut", "flipCut");

  body.querySelector<HTMLSelectElement>("#f-surf-id")?.addEventListener("change", (e) => handlers.update({ surfaceId: (e.target as HTMLSelectElement).value }));
  body.querySelector<HTMLSelectElement>("#f-trim-tool-id")?.addEventListener("change", (e) => handlers.update({ trimToolId: (e.target as HTMLSelectElement).value }));
  body.querySelectorAll<HTMLButtonElement>("[data-trimmode]").forEach((b) => {
    b.addEventListener("click", () => {
      const m = b.dataset.trimmode as "standard" | "mutual";
      const patch: Partial<FeatureDraft> = { trimMode: m };
      if (m === "mutual" && !(draft.surfaceIds?.length)) {
        patch.surfaceIds = surfBodies.slice(0, 2).map((sb) => sb.id);
      }
      handlers.update(patch);
    });
  });
  body.querySelectorAll<HTMLButtonElement>("[data-trimtool]").forEach((b) => {
    b.addEventListener("click", () => {
      const tk = b.dataset.trimtool as "plane" | "sketch" | "surface";
      let defaultId = "Right";
      if (tk === "sketch") defaultId = snap.sketches[0]?.id ?? "";
      if (tk === "surface") defaultId = surfBodies.find((sb) => sb.id !== draft.surfaceId)?.id ?? surfBodies[0]?.id ?? "";
      handlers.update({ trimToolKind: tk, trimToolId: defaultId });
    });
  });
  body.querySelectorAll<HTMLButtonElement>("[data-trimkeep]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ trimKeep: b.dataset.trimkeep === "keep" }));
  });
  body.querySelectorAll<HTMLButtonElement>("[data-thkside]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ thickenSide: b.dataset.thkside as "side1" | "both" | "side2" }));
  });

  body.querySelector("#f-reverse-btn")?.addEventListener("click", () => handlers.update({ reverse: !draft.reverse }));
  body.querySelector<HTMLSelectElement>("#f-endcond")?.addEventListener("change", (e) => {
    const val = (e.target as HTMLSelectElement).value as FeatureDraft["endCondition"];
    handlers.update({
      endCondition: val,
      midplane: val === "midplane",
      through: val === "through",
    });
  });

  body.querySelector<HTMLSelectElement>("#f-sketch")?.addEventListener("change", (e) => handlers.update({ sketchId: (e.target as HTMLSelectElement).value }));
  body.querySelector<HTMLSelectElement>("#f-src")?.addEventListener("change", (e) => handlers.update({ sourceFeature: (e.target as HTMLSelectElement).value }));
  body.querySelector<HTMLSelectElement>("#f-path")?.addEventListener("change", (e) => handlers.update({ pathSketchId: (e.target as HTMLSelectElement).value }));
  body.querySelector<HTMLSelectElement>("#f-second")?.addEventListener("change", (e) => handlers.update({ secondSketchId: (e.target as HTMLSelectElement).value }));

  body.querySelectorAll<HTMLButtonElement>("[data-op]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ op: b.dataset.op as "boss" | "cut" }));
  });
  body.querySelectorAll<HTMLButtonElement>("[data-axis]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ axis: b.dataset.axis as "x" | "y" | "z" }));
  });
  body.querySelectorAll<HTMLButtonElement>("[data-mirror]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ mirrorPlane: b.dataset.mirror as "Front" | "Top" | "Right" }));
  });
  const applyHoleSpec = (standard: string, size: string, holeTypeRaw: string): Partial<FeatureDraft> => {
    const ht = normalizeHoleLookupType(holeTypeRaw);
    const stdTable = handlers.holeStandards?.length ? handlers.holeStandards : DEFAULT_HOLE_STANDARDS;
    if (!standard) {
      const patch: Partial<FeatureDraft> = { holeStandard: "", holeSize: "", holeType: ht };
      if (ht === "hole" || ht === "tap") { patch.counterbore = 0; patch.counterboreDepth = 0; patch.countersink = 0; }
      else if (ht === "counterbore") { patch.counterbore = Math.max(draft.counterbore, draft.diameter * 1.6); patch.counterboreDepth = Math.max(draft.counterboreDepth, 4); patch.countersink = 0; }
      else if (ht === "countersink") { patch.countersink = Math.max(draft.countersink, draft.diameter * 1.8); patch.counterbore = 0; patch.counterboreDepth = 0; }
      return patch;
    }
    const candidates = stdTable.filter((s) => s.standard === standard && s.holeType === ht);
    const spec = candidates.find((s) => s.size === size) ?? candidates[0];
    if (!spec) return { holeStandard: standard, holeSize: size, holeType: ht };
    return {
      holeStandard: spec.standard,
      holeSize: spec.size,
      holeType: spec.holeType,
      diameter: spec.diameter,
      counterbore: spec.counterbore ?? 0,
      counterboreDepth: spec.counterboreDepth ?? 0,
      countersink: spec.countersink ?? 0,
      countersinkAngle: spec.countersinkAngle ?? draft.countersinkAngle,
    };
  };

  body.querySelector<HTMLSelectElement>("#f-hstd")?.addEventListener("change", (e) => {
    const std = (e.target as HTMLSelectElement).value;
    handlers.update(applyHoleSpec(std, draft.holeSize ?? "", draft.holeType ?? "hole"));
  });
  body.querySelector<HTMLSelectElement>("#f-hsize")?.addEventListener("change", (e) => {
    const sz = (e.target as HTMLSelectElement).value;
    handlers.update(applyHoleSpec(draft.holeStandard ?? "ISO", sz, draft.holeType ?? "hole"));
  });
  body.querySelectorAll<HTMLButtonElement>("[data-hole]").forEach((b) => {
    b.addEventListener("click", () => {
      const ht = b.dataset.hole ?? "hole";
      handlers.update(applyHoleSpec(draft.holeStandard ?? "", draft.holeSize ?? "", ht));
    });
  });
}

export function renderPlanePickPanel(host: HTMLElement, onPickPlane: (plane: "Front" | "Top" | "Right") => void, onCancel: () => void, relink = false) {
  host.replaceChildren();
  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("sketch")} ${relink ? "编辑草图平面" : "创建草图"}</strong>
        <div class="pm-actions"><button type="button" class="iconbtn cancel" id="pm-cancel" title="取消 (Esc)">✕</button></div>
      </div>
    </div>
    <div class="pm-body">
      <div class="pm-msg-box">${relink ? "选择新的基准面或实体平面。保留草图尺寸与约束，重建成功后应用更改。" : "单击基准面或实体平面开始绘制草图，也可从下方选择标准基准面。"}</div>
      <div class="pm-quick-planes">
        <button type="button" data-p="Front">${icon("plane")}<span>前视基准面 (XY)</span></button>
        <button type="button" data-p="Top">${icon("plane")}<span>上视基准面 (XZ)</span></button>
        <button type="button" data-p="Right">${icon("plane")}<span>右视基准面 (YZ)</span></button>
      </div>
    </div>`;
  host.appendChild(wrap);
  wrap.querySelector("#pm-cancel")!.addEventListener("click", onCancel);
  wrap.querySelectorAll<HTMLButtonElement>("[data-p]").forEach((b) => {
    b.addEventListener("click", () => onPickPlane(b.dataset.p as "Front" | "Top" | "Right"));
  });
}

export interface MeasureResultUI {
  summary?: string;
  label?: string;
  distance?: number;
  dx?: number;
  dy?: number;
  dz?: number;
  angle?: number;
  area?: number;
  length?: number;
  radius?: number;
}

export function renderMeasurePanel(
  host: HTMLElement,
  itemsLabel: string[],
  result: MeasureResultUI | null,
  units: UnitSystem,
  handlers: { clear(): void; close(): void },
) {
  host.replaceChildren();
  const u = unitLabel(units);
  const summaryText = result?.summary ?? result?.label ?? "";
  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("measure")} 测量</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn cancel" id="pm-cancel" title="关闭 (Esc)">✕</button>
        </div>
      </div>
    </div>
    <div class="pm-body">
      <div class="pm-selbox ${itemsLabel.length < 2 ? "active" : "populated"}">
        <div class="pm-selbox-hd"><span>测量选择 (${itemsLabel.length})</span><button type="button" class="pm-selbox-clear" id="m-clear">清除</button></div>
        <div class="pm-chips">${itemsLabel.map((l) => `<span class="pm-chip">${escapeHTML(l)}</span>`).join("") || `<span class="pm-note">单击 1 个或 2 个面、边线、顶点或基准面</span>`}</div>
      </div>
      ${result ? `
        <div class="pm-msg-box info"><strong>${escapeHTML(summaryText)}</strong></div>
        <div class="pm-dims">
          ${result.distance !== undefined ? `<span>最短距离</span><span>${toUserUnit(result.distance, units)} ${u}</span>` : ""}
          ${result.dx !== undefined ? `<span>ΔX</span><span>${toUserUnit(result.dx, units)} ${u}</span>` : ""}
          ${result.dy !== undefined ? `<span>ΔY</span><span>${toUserUnit(result.dy, units)} ${u}</span>` : ""}
          ${result.dz !== undefined ? `<span>ΔZ</span><span>${toUserUnit(result.dz, units)} ${u}</span>` : ""}
          ${result.angle !== undefined ? `<span>夹角</span><span>${result.angle.toFixed(2)}°</span>` : ""}
          ${result.length !== undefined ? `<span>长度</span><span>${toUserUnit(result.length, units)} ${u}</span>` : ""}
          ${result.radius !== undefined ? `<span>半径</span><span>${toUserUnit(result.radius, units)} ${u}</span>` : ""}
          ${result.area !== undefined ? `<span>面积</span><span>${result.area.toFixed(2)} mm²</span>` : ""}
        </div>` : ""}
    </div>`;
  host.appendChild(wrap);
  wrap.querySelector("#pm-cancel")!.addEventListener("click", handlers.close);
  wrap.querySelector("#m-clear")!.addEventListener("click", handlers.clear);
}

export interface MassResultUI {
  volume: number;
  area: number;
  density?: number;
  mass?: number;
  com?: { x: number; y: number; z: number };
  centerOfMass?: { x: number; y: number; z: number };
  csysId?: string;
  csysName?: string;
  inertiaCom?: { ixx: number; iyy: number; izz: number; ixy: number; ixz: number; iyz: number };
  inertiaOrigin?: { ixx: number; iyy: number; izz: number; ixy: number; ixz: number; iyz: number };
}

export function renderMassPanel(
  host: HTMLElement,
  res: MassResultUI,
  units: UnitSystem,
  onClose: () => void,
  csysOptions?: { id: string; name: string }[],
  selectedCsysId?: string,
  onSelectCsys?: (csysId: string) => void,
) {
  host.replaceChildren();
  const u = unitLabel(units);
  const com = res.centerOfMass ?? res.com;
  const csysList = csysOptions ?? [];
  const curCsys = selectedCsysId ?? res.csysId ?? "";
  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("mass")} 质量属性</strong>
        <div class="pm-actions"><button type="button" class="iconbtn cancel" id="pm-cancel" title="关闭">✕</button></div>
      </div>
    </div>
    <div class="pm-body">
      ${onSelectCsys ? `
      <div class="pm-row">
        <label>报告坐标系</label>
        <select id="mass-csys">
          <option value="" ${!curCsys ? "selected" : ""}>-- 默认 (世界坐标系) --</option>
          ${csysList.map((c) => `<option value="${escapeHTML(c.id)}" ${curCsys === c.id ? "selected" : ""}>${escapeHTML(c.name)}</option>`).join("")}
        </select>
      </div>` : ""}
      <div class="pm-dims">
        <span>密度</span><span>${(res.density ?? 0.00785).toFixed(5)} g/mm³</span>
        <span>质量</span><span>${(res.mass ?? res.volume * (res.density ?? 0.00785)).toFixed(2)} g</span>
        <span>体积</span><span>${res.volume.toFixed(2)} mm³</span>
        <span>表面积</span><span>${res.area.toFixed(2)} mm²</span>
        ${com ? `<span>重心 X</span><span>${toUserUnit(com.x, units)} ${u}</span><span>重心 Y</span><span>${toUserUnit(com.y, units)} ${u}</span><span>重心 Z</span><span>${toUserUnit(com.z, units)} ${u}</span>` : ""}
      </div>
      ${res.inertiaCom ? `
      <div class="pm-section">
        <div class="pm-section-hd">惯性矩（质心，kg·mm²）</div>
        <div class="pm-dims">
          <span>Ixx</span><span>${res.inertiaCom.ixx.toFixed(4)}</span>
          <span>Iyy</span><span>${res.inertiaCom.iyy.toFixed(4)}</span>
          <span>Izz</span><span>${res.inertiaCom.izz.toFixed(4)}</span>
          <span>Ixy</span><span>${res.inertiaCom.ixy.toFixed(4)}</span>
          <span>Ixz</span><span>${res.inertiaCom.ixz.toFixed(4)}</span>
          <span>Iyz</span><span>${res.inertiaCom.iyz.toFixed(4)}</span>
        </div>
      </div>` : ""}
    </div>`;
  host.appendChild(wrap);
  wrap.querySelector("#pm-cancel")!.addEventListener("click", onClose);
  wrap.querySelector<HTMLSelectElement>("#mass-csys")?.addEventListener("change", (e) => {
    onSelectCsys?.((e.target as HTMLSelectElement).value);
  });
}

export interface CheckGeometryResultUI {
  valid: boolean;
  bodyCount: number;
  triangleCount: number;
  openEdges: number;
  invertedBodies: number;
  minVolume: number;
  summary: string;
}

export function renderProfileReport(host: HTMLElement, report: ProfileReport,
  onSelect: (issue: ProfileIssue) => void, onClose: () => void) {
  const issues = report.issues ?? [];
  host.innerHTML = `<div class="property">
    <div class="pm-head"><div class="pm-title-row"><strong>检查草图</strong>
      <button type="button" class="iconbtn cancel" id="pm-cancel" title="关闭 (Esc)">✕</button></div></div>
    <div class="pm-body">
      <div class="pm-msg-box ${report.extrudable && !issues.length ? "info" : ""}">${escapeHTML(report.summary)}</div>
      <p class="pm-note">按普通拉伸的轮廓提取规则检查，曲线按采样线段判断。构造线和孤立点不参与检查。</p>
      ${issues.some(i => i.entityIds?.length) ? '<p class="pm-note">单击问题可编辑草图并选中相关图元。</p>' : ""}
      <div class="profile-issues">${issues.map((issue, i) => `
        <button type="button" data-issue="${i}" class="${issue.severity === "error" ? "error" : "warning"}"
          ${issue.entityIds?.length ? "" : "disabled"}>
          <b>${issue.severity === "error" ? "错误" : "警告"}</b> ${escapeHTML(issue.message)}
          ${issue.anchor ? `<small>（${issue.anchor.x.toFixed(4)}, ${issue.anchor.y.toFixed(4)}）mm</small>` : ""}
        </button>`).join("")}</div>
      ${report.truncated ? '<p class="pm-note">已达到检查或显示上限，部分结果已省略。请分组检查。</p>' : ""}
    </div></div>`;
  host.querySelector("#pm-cancel")!.addEventListener("click", onClose);
  host.querySelectorAll<HTMLButtonElement>("[data-issue]").forEach(button =>
    button.onclick = () => onSelect(issues[Number(button.dataset.issue)]!));
}

export function renderCheckGeometryPanel(host: HTMLElement, res: CheckGeometryResultUI, onClose: () => void) {
  host.replaceChildren();
  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("check")} 检查几何体</strong>
        <div class="pm-actions"><button type="button" class="iconbtn cancel" id="pm-cancel" title="关闭 (Esc)">✕</button></div>
      </div>
    </div>
    <div class="pm-body">
      <div class="pm-msg-box ${res.valid ? "info" : ""}"><strong>${escapeHTML(res.summary || (res.valid ? "几何体完整无误" : "检测到拓扑问题"))}</strong></div>
      <div class="pm-dims">
        <span>检查结果</span><span style="color:${res.valid ? "var(--ok)" : "var(--warn)"};font-weight:600">${res.valid ? "通过 (有效闭合)" : "存在异常"}</span>
        <span>实体数量</span><span>${res.bodyCount}</span>
        <span>三角面片</span><span>${res.triangleCount}</span>
        <span>开放边界边</span><span>${res.openEdges}</span>
        <span>反转实体</span><span>${res.invertedBodies}</span>
        <span>最小体积</span><span>${res.minVolume.toFixed(2)} mm³</span>
      </div>
    </div>`;
  host.appendChild(wrap);
  wrap.querySelector("#pm-cancel")!.addEventListener("click", onClose);
}

export function renderSectionPanel(
  host: HTMLElement,
  state: { plane: "Front" | "Top" | "Right"; offset: number; flip: boolean },
  units: UnitSystem,
  handlers: { update(patch: Partial<{ plane: "Front" | "Top" | "Right"; offset: number; flip: boolean }>): void; ok(): void; cancel(): void },
) {
  host.replaceChildren();
  const u = unitLabel(units);
  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("section")} 剖面视图</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn ok" id="pm-ok" title="应用剖面">✓</button>
          <button type="button" class="iconbtn cancel" id="pm-cancel" title="关闭剖面 (Esc)">✕</button>
        </div>
      </div>
    </div>
    <div class="pm-body">
      <div class="pm-row"><label>基准面</label>
        <div class="pm-seg">
          <button type="button" data-sp="Front" class="${state.plane === "Front" ? "on" : ""}">前视</button>
          <button type="button" data-sp="Top" class="${state.plane === "Top" ? "on" : ""}">上视</button>
          <button type="button" data-sp="Right" class="${state.plane === "Right" ? "on" : ""}">右视</button>
        </div>
      </div>
      <div class="pm-row">
        <label>偏移距离</label>
        <input type="number" id="sec-off" step="1" value="${toUserUnit(state.offset, units)}"/>
        <span class="unit">${u}</span>
        <button type="button" class="pm-flip ${state.flip ? "on" : ""}" id="sec-flip" title="反向">⇄</button>
      </div>
    </div>`;
  host.appendChild(wrap);
  wrap.querySelector("#pm-ok")!.addEventListener("click", handlers.ok);
  wrap.querySelector("#pm-cancel")!.addEventListener("click", handlers.cancel);
  wrap.querySelectorAll<HTMLButtonElement>("[data-sp]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ plane: b.dataset.sp as "Front" | "Top" | "Right" }));
  });
  wrap.querySelector<HTMLInputElement>("#sec-off")!.addEventListener("change", (e) => {
    handlers.update({ offset: fromUserUnit(Number((e.target as HTMLInputElement).value), units) });
  });
  wrap.querySelector("#sec-flip")!.addEventListener("click", () => handlers.update({ flip: !state.flip }));
}

export function renderRefPlanePanel(
  host: HTMLElement,
  state: { base: string; offset: number; flip: boolean; count: number },
  units: UnitSystem,
  handlers: { update(patch: Partial<{ base: string; offset: number; flip: boolean; count: number }>): void; ok(): void; cancel(): void },
) {
  host.replaceChildren();
  const u = unitLabel(units);
  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("refPlane")} 基准面</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn ok" id="pm-ok" title="创建基准面">✓</button>
          <button type="button" class="iconbtn cancel" id="pm-cancel" title="取消 (Esc)">✕</button>
        </div>
      </div>
    </div>
    <div class="pm-body">
      <div class="pm-selbox ${state.base ? "populated" : "active"}">
        <div class="pm-selbox-hd"><span>第一参考</span></div>
        <div class="pm-chips"><span class="pm-chip">${escapeHTML(planeName(state.base || "Front"))}</span></div>
      </div>
      <div class="pm-row"><label>偏移距离</label><input type="number" id="rp-off" step="1" min="0" value="${toUserUnit(state.offset, units)}"/><span class="unit">${u}</span><button type="button" class="pm-flip ${state.flip ? "on" : ""}" id="rp-flip" title="反转偏移">⇄</button></div>
      <div class="pm-row"><label>创建平面数</label><input type="number" id="rp-cnt" step="1" min="1" max="10" value="${state.count}"/></div>
    </div>`;
  host.appendChild(wrap);
  wrap.querySelector("#pm-ok")!.addEventListener("click", handlers.ok);
  wrap.querySelector("#pm-cancel")!.addEventListener("click", handlers.cancel);
  wrap.querySelector<HTMLInputElement>("#rp-off")!.addEventListener("change", (e) => {
    handlers.update({ offset: fromUserUnit(Number((e.target as HTMLInputElement).value), units) });
  });
  wrap.querySelector<HTMLInputElement>("#rp-cnt")!.addEventListener("change", (e) => {
    handlers.update({ count: Math.max(1, Number((e.target as HTMLInputElement).value)) });
  });
  wrap.querySelector("#rp-flip")!.addEventListener("click", () => handlers.update({ flip: !state.flip }));
}

export function showError(host: HTMLElement, text: string) {
  const el = host.querySelector<HTMLElement>("#pm-error");
  if (el) {
    el.textContent = text;
    el.hidden = !text;
  }
}

// ---- Viewport Overlays: Heads-up Bar, Confirmation Corner, Breadcrumb ----

export interface HeadsUpState {
  displayStyle: DisplayStyle;
  visibility: VisibilityFlags;
  sectionActive?: boolean;
  canPrevView?: boolean;
  scenePreset?: ScenePreset;
}

let headsUpBound = false;

export function renderHeadsUpToolbar(
  root = document.querySelector<HTMLElement>("#headsup-bar"),
  state: HeadsUpState,
  onCommand: (cmd: string) => void,
) {
  if (!root) return;
  root.replaceChildren();

  const addTool = (cmd: string, ic: string, title: string, active = false, menuItems?: () => ContextMenuItem[]) => {
    const wrap = document.createElement("div");
    wrap.className = "htool-wrap";
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = `htool vtool ${active ? "active" : ""}`;
    btn.dataset.command = cmd;
    btn.title = title;
    btn.innerHTML = `${icon(ic)}${menuItems ? `<span class="htool-caret">▾</span>` : ""}`;
    btn.addEventListener("click", (e) => {
      e.stopPropagation();
      if (menuItems) {
        hideAllPopups();
        const r = btn.getBoundingClientRect();
        showContextMenu(menuItems(), r.left, r.bottom + 4, onCommand);
      } else {
        onCommand(cmd);
      }
    });
    wrap.appendChild(btn);
    root.appendChild(wrap);
  };

  const addSep = () => {
    const s = document.createElement("span");
    s.className = "hsep";
    root.appendChild(s);
  };

  addTool("view:fit", "viewFit", "适合窗口 (F)");
  addTool("view:zoomArea", "zoomArea", "区域放大");
  addTool("view:prev", "prevView", "上一视图");
  addTool("view:section", "section", "剖面视图", !!state.sectionActive);
  addSep();
  addTool("view:orient", "viewOrient", "视图定向 (Space)", false, () => [
    { id: "view:normalTo", label: "正视于", icon: "normalTo", shortcut: "Ctrl+8" },
    { separator: true },
    { id: "view:front", label: "前视", icon: "plane", shortcut: "Ctrl+1" },
    { id: "view:back", label: "后视", icon: "plane", shortcut: "Ctrl+2" },
    { id: "view:left", label: "左视", icon: "plane", shortcut: "Ctrl+3" },
    { id: "view:right", label: "右视", icon: "plane", shortcut: "Ctrl+4" },
    { id: "view:top", label: "上视", icon: "plane", shortcut: "Ctrl+5" },
    { id: "view:bottom", label: "下视", icon: "plane", shortcut: "Ctrl+6" },
    { id: "view:iso", label: "等轴测", icon: "viewOrient", shortcut: "Ctrl+7" },
  ]);
  addTool(`style:${state.displayStyle}`, state.displayStyle, `显示样式 (${styleDisplayName(state.displayStyle)})`, false, () => [
    { id: "style:shadedEdges", label: "带边线上色", icon: "shadedEdges", checked: state.displayStyle === "shadedEdges" },
    { id: "style:shaded", label: "上色", icon: "shaded", checked: state.displayStyle === "shaded" },
    { id: "style:hlv", label: "消除隐藏线", icon: "hlv", checked: state.displayStyle === "hlv" },
    { id: "style:hidden", label: "隐藏线可见", icon: "hidden", checked: state.displayStyle === "hidden" },
    { id: "style:wire", label: "线架图", icon: "wire", checked: state.displayStyle === "wire" },
  ]);
  addTool("vis:menu", "hideShow", "隐藏/显示项目", false, () => [
    { id: "vis:planes", label: "基准面", icon: "plane", checked: state.visibility.planes },
    { id: "vis:sketches", label: "草图", icon: "sketch", checked: state.visibility.sketches },
    { id: "vis:origin", label: "原点", icon: "origin", checked: state.visibility.origin },
    { id: "vis:dimensions", label: "草图尺寸", icon: "dimension", checked: state.visibility.dimensions },
    { id: "vis:relations", label: "几何关系图标", icon: "relations", checked: state.visibility.relations },
  ]);
  addSep();
  addTool("appearance:menu", "appearance", "编辑外观", false, () => [
    { id: "appearance:steel", label: "拉丝钢", icon: "material" },
    { id: "appearance:aluminum", label: "阳极铝", icon: "material" },
    { id: "appearance:brass", label: "黄铜", icon: "material" },
    { id: "appearance:blue", label: "工程蓝", icon: "material" },
    { id: "appearance:orange", label: "警示橙", icon: "material" },
  ]);
  addTool("scene:menu", "scene", "应用布景", false, () => [
    { id: "scene:studio", label: "三点渐暗", icon: "scene", checked: state.scenePreset === "studio" },
    { id: "scene:plain", label: "纯白背景", icon: "scene", checked: state.scenePreset === "plain" },
    { id: "scene:dark", label: "深色摄影棚", icon: "scene", checked: state.scenePreset === "dark" },
    { id: "scene:blueprint", label: "工程蓝图", icon: "scene", checked: state.scenePreset === "blueprint" },
  ]);

  if (!headsUpBound) headsUpBound = true;
}

export function renderConfirmationCorner(
  root = document.querySelector<HTMLElement>("#confirm-corner"),
  mode: "none" | "sketch" | "feature",
  handlers: { ok(): void; cancel(): void },
  atCursor?: { x: number; y: number } | null,
) {
  if (!root) return;
  if (mode === "none") {
    root.hidden = true;
    root.classList.remove("teleported");
    root.replaceChildren();
    root.style.left = "";
    root.style.top = "";
    root.style.right = "";
    return;
  }
  root.hidden = false;
  root.innerHTML = `
    <button type="button" class="cc-btn ok" id="cc-ok" title="${mode === "sketch" ? "退出并保存草图" : "确定 (Enter)"}">${icon(mode === "sketch" ? "exitSketch" : "done")}</button>
    <button type="button" class="cc-btn cancel" id="cc-cancel" title="${mode === "sketch" ? "放弃草图修改" : "取消 (Esc)"}">${icon("cancel")}</button>`;
  root.querySelector("#cc-ok")!.addEventListener("click", () => handlers.ok());
  root.querySelector("#cc-cancel")!.addEventListener("click", () => handlers.cancel());
  if (atCursor) {
    const vp = root.closest<HTMLElement>("#viewport");
    const vr = vp?.getBoundingClientRect();
    if (vr) {
      root.classList.add("teleported");
      root.style.right = "auto";
      root.style.left = `${Math.max(8, Math.min(vr.width - 80, atCursor.x - vr.left + 12))}px`;
      root.style.top = `${Math.max(8, Math.min(vr.height - 44, atCursor.y - vr.top - 16))}px`;
    }
  } else {
    root.classList.remove("teleported");
    root.style.left = "";
    root.style.top = "";
    root.style.right = "";
  }
}

export function renderBreadcrumb(
  root = document.querySelector<HTMLElement>("#breadcrumb"),
  items: BreadcrumbItem[],
  onSelect: (item: BreadcrumbItem) => void,
) {
  if (!root) return;
  if (items.length === 0) {
    root.hidden = true;
    root.replaceChildren();
    return;
  }
  root.hidden = false;
  root.replaceChildren();
  items.forEach((it, idx) => {
    if (idx > 0) {
      const sep = document.createElement("span");
      sep.className = "bc-sep";
      sep.textContent = "›";
      root.appendChild(sep);
    }
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = `bc-item ${idx === items.length - 1 ? "current" : ""}`;
    btn.innerHTML = `${icon(it.icon ?? (it.kind === "part" ? "logo" : it.kind === "sketch" ? "sketch" : "body"))}<span>${escapeHTML(it.label)}</span>`;
    btn.addEventListener("click", () => onSelect(it));
    root.appendChild(btn);
  });
}

export function setBoxSelectionMarquee(rect: { x1: number; y1: number; x2: number; y2: number; crossing: boolean } | null) {
  const el = document.querySelector<HTMLElement>("#box-marquee");
  if (!el) return;
  if (!rect) {
    el.hidden = true;
    return;
  }
  const left = Math.min(rect.x1, rect.x2);
  const top = Math.min(rect.y1, rect.y2);
  const w = Math.abs(rect.x2 - rect.x1);
  const h = Math.abs(rect.y2 - rect.y1);
  el.hidden = w < 3 && h < 3;
  el.className = `marquee ${rect.crossing ? "crossing" : "window"}`;
  el.style.left = `${left}px`;
  el.style.top = `${top}px`;
  el.style.width = `${w}px`;
  el.style.height = `${h}px`;
}

export function showMouseGestureWheel(state: {
  visible: boolean;
  centerX: number;
  centerY: number;
  activeSector: number | null;
  sectors: { label: string; icon: string }[];
} | null) {
  const el = document.querySelector<HTMLElement>("#gesture-wheel");
  if (!el) return;
  if (!state || !state.visible) {
    el.hidden = true;
    el.replaceChildren();
    return;
  }
  el.hidden = false;
  el.style.left = `${state.centerX}px`;
  el.style.top = `${state.centerY}px`;
  const n = state.sectors.length || 4;
  const cx = 88, cy = 88, rIn = 26, rOut = 80;
  const segs = state.sectors.map((s, i) => {
    const a0 = ((i - 0.5) / n) * Math.PI * 2 - Math.PI / 2;
    const a1 = ((i + 0.5) / n) * Math.PI * 2 - Math.PI / 2;
    const am = (a0 + a1) / 2;
    const x1 = cx + Math.cos(a0) * rIn, y1 = cy + Math.sin(a0) * rIn;
    const x2 = cx + Math.cos(a0) * rOut, y2 = cy + Math.sin(a0) * rOut;
    const x3 = cx + Math.cos(a1) * rOut, y3 = cy + Math.sin(a1) * rOut;
    const x4 = cx + Math.cos(a1) * rIn, y4 = cy + Math.sin(a1) * rIn;
    const tx = cx + Math.cos(am) * ((rIn + rOut) / 2), ty = cy + Math.sin(am) * ((rIn + rOut) / 2);
    const active = state.activeSector === i;
    return `
      <path d="M${x1},${y1} L${x2},${y2} A${rOut},${rOut} 0 0 1 ${x3},${y3} L${x4},${y4} A${rIn},${rIn} 0 0 0 ${x1},${y1} Z"
        fill="${active ? "rgba(31,116,209,0.88)" : "rgba(255,255,255,0.86)"}"
        stroke="#8aa0b8" stroke-width="1"/>
      <text x="${tx}" y="${ty + 3}" text-anchor="middle" font-size="10" font-weight="600"
        fill="${active ? "#fff" : "#22303d"}">${escapeHTML(s.label)}</text>`;
  }).join("");
  el.innerHTML = `<svg width="176" height="176" viewBox="0 0 176 176">${segs}<circle cx="${cx}" cy="${cy}" r="${rIn}" fill="rgba(244,247,250,0.9)" stroke="#8aa0b8"/></svg>`;
}

// ---- Inline Floating Popups (Dimension Modify, S-Bar, Space, Context) -----

export interface InlineDimensionOpts {
  label: string;
  value: number;
  unit?: string;
  x: number;
  y: number;
  isAngle?: boolean;
  allowFlip?: boolean;
}

export function showInlineDimensionInput(opts: InlineDimensionOpts): Promise<{ value: number; flip?: boolean } | null> {
  return new Promise((resolve) => {
    hideAllPopups();
    const box = document.createElement("div");
    box.className = "dim-popover";
    let flipped = false;
    box.innerHTML = `
      <div class="dim-pop-hd" id="dp-drag">
        <span>修改 · ${escapeHTML(opts.label)}</span>
        <div class="pm-actions">
          <button type="button" class="iconbtn ok" id="dp-ok" title="确定 (Enter)">✓</button>
          <button type="button" class="iconbtn cancel" id="dp-cancel" title="取消 (Esc)">✕</button>
        </div>
      </div>
      <div class="dim-pop-row">
        <input class="dim-pop-input" id="dp-val" type="number" step="0.01" value="${Number(opts.value.toFixed(3))}" />
        <span class="dim-pop-unit">${escapeHTML(opts.unit ?? (opts.isAngle ? "°" : "mm"))}</span>
      </div>
      <div class="dim-pop-tools">
        <button type="button" class="dim-mini-btn" id="dp-half">÷2</button>
        <button type="button" class="dim-mini-btn" id="dp-dbl">×2</button>
        ${opts.allowFlip ? `<button type="button" class="dim-mini-btn" id="dp-flip">⇄ 反向</button>` : ""}
      </div>`;

    let settled = false;
    const finish = (res: { value: number; flip?: boolean } | null) => {
      if (settled) return;
      settled = true;
      activeFloatingCleanups.delete(box);
      activeFloatingEls = activeFloatingEls.filter((x) => x !== box);
      box.remove();
      resolve(res);
    };

    mountPopup(box, opts.x + 12, opts.y - 36, 8, () => finish(null));
    const input = box.querySelector<HTMLInputElement>("#dp-val")!;
    const focusInput = () => {
      if (settled || !box.isConnected) return;
      if (document.activeElement !== input) {
        input.focus();
        input.select();
      }
    };
    input.focus();
    input.select();
    // Re-assert focus after pointerdown/mousedown on <canvas tabindex="0"> settles.
    requestAnimationFrame(focusInput);
    window.setTimeout(focusInput, 24);

    const commit = () => {
      const v = Number(input.value);
      if (Number.isFinite(v) && v > 0) finish({ value: v, flip: flipped });
      else finish(null);
    };

    box.querySelector("#dp-ok")!.addEventListener("click", commit);
    box.querySelector("#dp-cancel")!.addEventListener("click", () => finish(null));
    box.querySelector("#dp-half")!.addEventListener("click", () => {
      const v = Number(input.value);
      if (Number.isFinite(v) && v > 0) input.value = String(Number((v / 2).toFixed(3)));
      input.focus();
    });
    box.querySelector("#dp-dbl")!.addEventListener("click", () => {
      const v = Number(input.value);
      if (Number.isFinite(v) && v > 0) input.value = String(Number((v * 2).toFixed(3)));
      input.focus();
    });
    box.querySelector("#dp-flip")?.addEventListener("click", () => {
      flipped = !flipped;
      input.focus();
    });

    input.addEventListener("keydown", (e) => {
      e.stopPropagation();
      if (e.key === "Enter") { e.preventDefault(); commit(); }
      if (e.key === "Escape") { e.preventDefault(); finish(null); }
    });
    box.addEventListener("keydown", (e) => {
      if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); finish(null); }
      if (e.key === "Enter" && (e.target as HTMLElement)?.id !== "dp-cancel") {
        e.preventDefault();
        e.stopPropagation();
        commit();
      }
    });

    // Draggable header
    const hd = box.querySelector<HTMLElement>("#dp-drag")!;
    let dragging = false, dx = 0, dy = 0;
    hd.addEventListener("pointerdown", (e) => {
      if ((e.target as HTMLElement).closest("button")) return;
      dragging = true;
      const r = box.getBoundingClientRect();
      dx = e.clientX - r.left;
      dy = e.clientY - r.top;
      hd.setPointerCapture(e.pointerId);
    });
    hd.addEventListener("pointermove", (e) => {
      if (!dragging) return;
      box.style.left = `${e.clientX - dx}px`;
      box.style.top = `${e.clientY - dy}px`;
    });
    hd.addEventListener("pointerup", () => { dragging = false; });
  });
}

export function showShortcutBar(opts: {
  mode: "part" | "sketch";
  x: number;
  y: number;
  disabledReasons?: Record<string, string>;
  onCommand: (cmd: string) => void;
}) {
  hideAllPopups();
  const items: { id: string; label: string; icon: string }[] = opts.mode === "sketch" ? [
    { id: "sketch:line", label: "直线", icon: "line" },
    { id: "sketch:centerline", label: "中心线", icon: "centerline" },
    { id: "sketch:rect", label: "边角矩形", icon: "rect" },
    { id: "sketch:rectCenter", label: "中心矩形", icon: "rectCenter" },
    { id: "sketch:circle", label: "圆", icon: "circle" },
    { id: "sketch:arc", label: "圆弧", icon: "arc" },
    { id: "sketch:slot", label: "直槽口", icon: "slot" },
    { id: "sketch:dimension", label: "智能尺寸", icon: "dimension" },
    { id: "sketch:trim", label: "剪裁", icon: "trim" },
    { id: "sketch:offset", label: "等距", icon: "offset" },
    { id: "sketch:construction", label: "构造线", icon: "construction" },
    { id: "sketch:finish", label: "退出草图", icon: "exitSketch" },
  ] : [
    { id: "sketch:new", label: "草图绘制", icon: "sketch" },
    { id: "feature:extrude", label: "拉伸凸台", icon: "extrude" },
    { id: "feature:extrudeCut", label: "拉伸切除", icon: "extrudeCut" },
    { id: "feature:revolve", label: "旋转凸台", icon: "revolve" },
    { id: "feature:hole", label: "异型孔", icon: "hole" },
    { id: "feature:fillet", label: "圆角", icon: "fillet" },
    { id: "feature:chamfer", label: "倒角", icon: "chamfer" },
    { id: "feature:shell", label: "抽壳", icon: "shell" },
    { id: "feature:pattern", label: "线性阵列", icon: "pattern" },
    { id: "view:normalTo", label: "正视于", icon: "normalTo" },
    { id: "view:fit", label: "适合窗口", icon: "viewFit" },
    { id: "evaluate:measure", label: "测量", icon: "measure" },
  ];

  const bar = document.createElement("div");
  bar.className = "shortcut-bar";
  bar.innerHTML = `<div class="sb-title"><span>${opts.mode === "sketch" ? "草图快捷栏 (S)" : "零件快捷栏 (S)"}</span><span>Esc 关闭</span></div><div class="sb-grid"></div>`;
  const grid = bar.querySelector<HTMLElement>(".sb-grid")!;
  for (const it of items) {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "sb-btn";
    const disReason = opts.disabledReasons?.[it.id];
    if (disReason) { b.disabled = true; b.title = disReason; }
    b.innerHTML = `${icon(it.icon)}<span>${escapeHTML(it.label)}</span>`;
    b.addEventListener("click", () => {
      hideAllPopups();
      opts.onCommand(it.id);
    });
    grid.appendChild(b);
  }
  mountPopup(bar, opts.x - 10, opts.y - 10);
}

export function showViewOrientationPopup(opts: {
  x: number;
  y: number;
  onCommand: (cmd: string) => void;
}) {
  hideAllPopups();
  const pop = document.createElement("div");
  pop.className = "orient-popover";
  const views: { id: string; label: string; icon: string; key: string }[] = [
    { id: "view:front", label: "前视", icon: "plane", key: "Ctrl+1" },
    { id: "view:top", label: "上视", icon: "plane", key: "Ctrl+5" },
    { id: "view:right", label: "右视", icon: "plane", key: "Ctrl+4" },
    { id: "view:back", label: "后视", icon: "plane", key: "Ctrl+2" },
    { id: "view:bottom", label: "下视", icon: "plane", key: "Ctrl+6" },
    { id: "view:left", label: "左视", icon: "plane", key: "Ctrl+3" },
    { id: "view:iso", label: "等轴测", icon: "viewOrient", key: "Ctrl+7" },
    { id: "view:normalTo", label: "正视于", icon: "normalTo", key: "Ctrl+8" },
    { id: "view:fit", label: "适合窗口", icon: "viewFit", key: "F" },
  ];
  pop.innerHTML = `<div class="orient-hd"><span>视图定向 (Space)</span><button type="button" class="iconbtn cancel" id="op-close">✕</button></div><div class="orient-grid"></div>`;
  const grid = pop.querySelector<HTMLElement>(".orient-grid")!;
  for (const v of views) {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "orient-btn";
    b.innerHTML = `${icon(v.icon)}<span>${escapeHTML(v.label)}</span><span class="shortcut">${v.key}</span>`;
    b.addEventListener("click", () => {
      hideAllPopups();
      opts.onCommand(v.id);
    });
    grid.appendChild(b);
  }
  pop.querySelector("#op-close")!.addEventListener("click", hideAllPopups);
  mountPopup(pop, opts.x - 120, opts.y - 40);
}

export function showContextToolbar(items: ContextAction[], x: number, y: number, onAction: (id: string) => void) {
  document.querySelectorAll(".context-toolbar").forEach((el) => el.remove());
  if (items.length === 0) return;
  const bar = document.createElement("div");
  bar.className = "context-toolbar";
  for (const it of items) {
    const b = document.createElement("button");
    b.type = "button";
    b.className = `ct-btn ${it.danger ? "danger" : ""}`;
    if (it.disabled) b.disabled = true;
    b.innerHTML = `${icon(it.icon)}<span>${escapeHTML(it.label)}</span>`;
    b.addEventListener("click", (e) => {
      e.stopPropagation();
      hideAllPopups();
      onAction(it.id);
    });
    bar.appendChild(b);
  }
  mountPopup(bar, x + 10, y - 38);
}

export function hideContextToolbar() {
  document.querySelectorAll<HTMLElement>(".context-toolbar").forEach((el) => {
    el.remove();
    activeFloatingEls = activeFloatingEls.filter((x) => x !== el);
  });
}

export function showContextMenu(
  items: ContextMenuItem[],
  x: number,
  y: number,
  onAction: (id: string) => void,
  extraCls = "ctx-menu",
) {
  hideAllPopups();
  const menu = document.createElement("div");
  menu.className = extraCls;
  for (const it of items) {
    if (it.separator) {
      const sep = document.createElement("div");
      sep.className = "ctx-sep";
      menu.appendChild(sep);
      continue;
    }
    const b = document.createElement("button");
    b.type = "button";
    b.className = `ctx-item ${it.danger ? "danger" : ""}`;
    if (it.disabled) b.disabled = true;
    if (it.reason) b.title = it.reason;
    b.innerHTML = `${it.checked !== undefined ? `<span class="ctx-check">${it.checked ? "✓" : ""}</span>` : ""}${it.icon ? icon(it.icon) : ""}<span>${escapeHTML(it.label ?? "")}</span>${it.shortcut ? `<span class="ctx-key">${escapeHTML(it.shortcut)}</span>` : ""}`;
    b.addEventListener("click", (e) => {
      e.stopPropagation();
      hideAllPopups();
      if (it.id) onAction(it.id);
    });
    menu.appendChild(b);
  }
  mountPopup(menu, x, y);
}

// ---- Right Task Pane ------------------------------------------------------

export interface TaskPaneState {
  activeTab: TaskPaneTab | null;
  snapshot: SnapshotEx;
  units: UnitSystem;
  scenePreset: ScenePreset;
}

export function renderTaskPane(
  state: TaskPaneState,
  handlers: {
    selectTab(tab: TaskPaneTab | null): void;
    onCommand(cmd: string): void;
    onApplyTemplate?(template: "plate" | "flange" | "bracket"): void;
    customViewsRenderer?(body: HTMLElement): void;
    customLibraryRenderer?(body: HTMLElement): void;
  },
) {
  const rail = document.querySelector<HTMLElement>("#taskpane");
  const drawer = document.querySelector<HTMLElement>("#taskpane-drawer");
  if (!rail || !drawer) return;

  const icons: Record<TaskPaneTab, string> = {
    library: "library",
    explorer: "explorer",
    views: "palette",
    appearances: "appearance",
    properties: "properties",
    help: "help",
  };

  rail.querySelectorAll<HTMLButtonElement>(".tp").forEach((b) => {
    const id = b.dataset.tp as TaskPaneTab;
    if (!b.dataset.iconSet) {
      b.innerHTML = icon(icons[id] ?? "help");
      b.dataset.iconSet = "1";
    }
    b.classList.toggle("active", state.activeTab === id);
    if (!b.dataset.bound) {
      b.dataset.bound = "1";
      b.addEventListener("click", () => {
        const cur = b.classList.contains("active");
        handlers.selectTab(cur ? null : id);
      });
    }
  });

  if (!state.activeTab) {
    drawer.hidden = true;
    drawer.replaceChildren();
    return;
  }

  drawer.hidden = false;
  const titles: Record<TaskPaneTab, string> = {
    library: "设计库 (Design Library)",
    explorer: "文件资源管理器",
    views: "视图调色板 (View Palette)",
    appearances: "外观、布景和贴图",
    properties: "自定义属性与质量",
    help: "SolidWorks 操作速查",
  };
  drawer.innerHTML = `
    <div class="tp-hd">
      <span>${titles[state.activeTab]}</span>
      <div class="tp-hd-btns"><button type="button" class="iconbtn cancel" id="tp-close" title="折叠任务窗格">✕</button></div>
    </div>
    <div class="tp-body" id="tp-body"></div>`;
  drawer.querySelector("#tp-close")!.addEventListener("click", () => handlers.selectTab(null));
  const body = drawer.querySelector<HTMLElement>("#tp-body")!;

  if (state.activeTab === "appearances") {
    body.innerHTML = `
      <div class="tp-card">
        <h4>零件外观颜色</h4>
        <div class="tp-swatch-grid">
          <button type="button" class="tp-swatch-btn" data-cmd="appearance:steel"><span class="tp-swatch-dot" style="background:#b7c3cf"></span>拉丝钢</button>
          <button type="button" class="tp-swatch-btn" data-cmd="appearance:aluminum"><span class="tp-swatch-dot" style="background:#d9e2ec"></span>阳极铝</button>
          <button type="button" class="tp-swatch-btn" data-cmd="appearance:brass"><span class="tp-swatch-dot" style="background:#dfc068"></span>黄铜</button>
          <button type="button" class="tp-swatch-btn" data-cmd="appearance:blue"><span class="tp-swatch-dot" style="background:#4b8fd6"></span>工程蓝</button>
        </div>
      </div>
      <div class="tp-card">
        <h4>视口布景 (Scene)</h4>
        <div class="tp-view-grid">
          <button type="button" class="tp-view-btn" data-cmd="scene:studio">${icon("scene")}三点渐暗</button>
          <button type="button" class="tp-view-btn" data-cmd="scene:plain">${icon("scene")}纯白背景</button>
          <button type="button" class="tp-view-btn" data-cmd="scene:dark">${icon("scene")}深色影棚</button>
          <button type="button" class="tp-view-btn" data-cmd="scene:blueprint">${icon("scene")}工程蓝图</button>
        </div>
      </div>`;
  } else if (state.activeTab === "views") {
    if (handlers.customViewsRenderer) {
      handlers.customViewsRenderer(body);
      return;
    }
    body.innerHTML = `
      <div class="tp-card">
        <h4>标准工程视图</h4>
        <div class="tp-view-grid">
          <button type="button" class="tp-view-btn" data-cmd="view:front">${icon("plane")}前视</button>
          <button type="button" class="tp-view-btn" data-cmd="view:back">${icon("plane")}后视</button>
          <button type="button" class="tp-view-btn" data-cmd="view:left">${icon("plane")}左视</button>
          <button type="button" class="tp-view-btn" data-cmd="view:right">${icon("plane")}右视</button>
          <button type="button" class="tp-view-btn" data-cmd="view:top">${icon("plane")}上视</button>
          <button type="button" class="tp-view-btn" data-cmd="view:bottom">${icon("plane")}下视</button>
          <button type="button" class="tp-view-btn" data-cmd="view:iso">${icon("viewOrient")}等轴测</button>
          <button type="button" class="tp-view-btn" data-cmd="view:normalTo">${icon("normalTo")}正视于</button>
        </div>
      </div>`;
  } else if (state.activeTab === "properties") {
    const b = state.snapshot.bodies[0];
    body.innerHTML = `
      <div class="tp-card">
        <h4>零件概要</h4>
        <div class="pm-dims">
          <span>文档名</span><span>${escapeHTML(state.snapshot.title || "零件1")}</span>
          <span>单位制</span><span>${state.units}</span>
          <span>特征数</span><span>${state.snapshot.features.length}</span>
          <span>实体数</span><span>${state.snapshot.bodies.length}</span>
          <span>总体积</span><span>${state.snapshot.volume.toFixed(2)} mm³</span>
          <span>表面积</span><span>${b ? b.area.toFixed(2) : "0.00"} mm²</span>
        </div>
      </div>`;
  } else if (state.activeTab === "library") {
    if (handlers.customLibraryRenderer) {
      handlers.customLibraryRenderer(body);
      return;
    }
    body.innerHTML = `
      <div class="tp-card">
        <h4>快速建模起手式</h4>
        <button type="button" class="tp-view-btn" data-cmd="sketch:Front">${icon("sketch")}在前视基准面建草图</button>
        <button type="button" class="tp-view-btn" data-cmd="sketch:Top">${icon("sketch")}在上视基准面建草图</button>
        <button type="button" class="tp-view-btn" data-cmd="sketch:Right">${icon("sketch")}在右视基准面建草图</button>
      </div>`;
  } else if (state.activeTab === "explorer") {
    body.innerHTML = `
      <div class="tp-card">
        <h4>当前文件操作</h4>
        <button type="button" class="tp-view-btn" data-cmd="open">${icon("open")}打开 .osd 零件…</button>
        <button type="button" class="tp-view-btn" data-cmd="save">${icon("save")}保存当前零件</button>
        <button type="button" class="tp-view-btn" data-cmd="exportStl">${icon("export")}导出 STL 网格…</button>
      </div>`;
  } else {
    body.innerHTML = `
      <div class="tp-card">
        <h4>视口导航</h4>
        <div class="pm-note">中键拖动：旋转视图<br/>Ctrl + 中键：平移视图<br/>Shift + 中键 / 滚轮：缩放<br/>双击中键 / F：适合窗口<br/>Space：视图定向 · S：快捷栏 · D：确认角</div>
      </div>
      <div class="tp-card">
        <h4>草图与建模</h4>
        <div class="pm-note">L 直线 · C 圆 · A 圆弧 · R 矩形<br/>W 搜索命令 · Ctrl+B 重建 · Ctrl+Q 强制重建 · Ctrl+1..8 视图<br/>Esc 取消当前工具（不退出草图）</div>
      </div>`;
  }

  body.querySelectorAll<HTMLButtonElement>("[data-cmd]").forEach((b) => {
    b.addEventListener("click", () => handlers.onCommand(b.dataset.cmd!));
  });
}

// ---- Fallback Modal & Toast -----------------------------------------------

export function askNumber(title: string, label: string, initial: number): Promise<number | null> {
  return new Promise((resolve) => {
    const back = document.createElement("div");
    back.className = "modal-back";
    back.innerHTML = `
      <div class="modal">
        <h3>${escapeHTML(title)}</h3>
        <label class="pm-note">${escapeHTML(label)}（mm）</label>
        <input type="number" step="0.01" value="${initial}" />
        <div class="row"><button id="m-cancel">取消</button><button class="primary" id="m-ok">确定</button></div>
      </div>`;
    document.body.appendChild(back);
    const input = back.querySelector("input")!;
    input.focus();
    input.select();
    const done = (v: number | null) => {
      back.remove();
      resolve(v);
    };
    back.querySelector("#m-ok")!.addEventListener("click", () => {
      const v = Number(input.value);
      done(Number.isFinite(v) && v > 0 ? v : null);
    });
    back.querySelector("#m-cancel")!.addEventListener("click", () => done(null));
    input.addEventListener("keydown", (e) => {
      if (e.key === "Enter") (back.querySelector("#m-ok") as HTMLButtonElement).click();
      if (e.key === "Escape") done(null);
    });
    back.addEventListener("pointerdown", (e) => {
      if (e.target === back) done(null);
    });
  });
}

let toastTimer: number | null = null;
export function toast(root: HTMLElement, text: string, warn = false) {
  root.textContent = text;
  root.className = `toast${warn ? " warn" : ""}`;
  root.hidden = false;
  if (toastTimer !== null) clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => {
    root.hidden = true;
  }, 2400);
}

export function escapeHTML(s: string): string {
  return s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]!);
}
