import { groupSketches } from "./feature_tree";
import { displaySupport, displayTitle, readinessText, t } from "./i18n";
import { type UnitSystem, UNIT_NAMES, UNIT_SCALE_FROM_MM, toUserUnit, fromUserUnit, unitLabel, escapeHTML, normalizeUnitSystem } from "./ui_values";
export { type UnitSystem, UNIT_NAMES, normalizeUnitSystem, unitLabel, unitSystemToUnitTag, toUserUnit, fromUserUnit, formatUnitValue, escapeHTML } from "./ui_values";
import { nativeCanvas, nativeDialog, nativeToolbar } from "./native_workspace";
import type { SurfaceBlendEnd } from "./cad_transport";
import type { LineSettings } from "./sketch_size";
import { quickSnapNames, type QuickSnap } from "./sketch_snaps";
import { gbViewsEnabled, viewControls } from "./settings";
import { planeName, sideLabel, sidePlane, sideView, standardPlanes, type StandardPlaneID } from "./standard_planes";
import { orientationCube, orientationFaceIcon } from "./view_orientation";
import type { Quaternion, Vector3 } from "three";
import { coplanar, regionPatch, selectedCells } from "./extrude_regions";
import { changeExtrusionEnd, changeSecondDirection, chooseDatumStop, extrusionLimitPoint, extrusionMode, extrusionTarget, missingLimit, pickingLimit, twoDirections } from "./extrusion_limits";
import { renderPipeFields } from "./ui_pipe";
import { isSurfaceTool, renderSurfaceFields, surfaceUnavailable } from "./ui_surface";
import { renderSheetFields } from "./ui_sheet";
import { renderSheetForm, sheetFormLabel } from "./ui_sheet_forms";
import { mechanicalConflict } from "./mechanical_input";
import type {
  SurfaceNet, SurfaceNetwork, SheetForm, SheetSpec, Snapshot, SketchView, Constraint, Entity, FeatureSummary, EdgeRef, FaceRef, Vec2,
  RefPlaneView, RefAxisView, FeatureDetail, HoleStandardSpec, ProfileReport, ProfileIssue,
  ExactFeatureCapability, ExactReadinessSummary,
} from "./mygo";
import { entitiesOf, constraintsOf } from "./doc";
import { coincidenceForSelection } from "./sketch_relations";
import { RELATION_ICONS, relationBadge, relationLabel } from "./relation_icons";
import type { SectionPresetPlane } from "./section_math";
// port-part-adv: advanced part feature & curve/material UI helpers
import {
  PART_ADV_ICONS,
  partAdvFeatureIcon,
  partAdvFeatureLabel,
  renderPartAdvFeatureFields,
  type PartAdvDraftFields,
} from "./ui_part_adv";
import { PLASTIC_COMMANDS, PLASTIC_ICONS, renderPlastic } from "./ui_plastic";
import { TRANSMISSION_COMMANDS, TRANSMISSION_ICONS } from "./ui_transmission";
import { motorChoices } from "./motion_chart";
import { WELDMENT_COMMAND_GROUPS, WELDMENT_ICONS, weldmentFeatureIcon } from "./ui_weldment"; // port-weldments

export type { RefPlaneView, RefAxisView };

export type Tab =
  | "features"
  | "sketch"
  | "evaluate"
  | "dimxpert"
  | "sheetMetal"
  | "plastics"
  | "weldments" // port-weldments
  | "surfaces"
  | "view"
  | "render"
  | "assembly"
  | "transmission"
  | "drawingLayout"
  | "annotation"
  | "sheetFormat";
export type ManagerTab = "tree" | "props" | "config" | "dimxpert" | "display";
export type TaskPaneTab = "library" | "explorer" | "views" | "appearances" | "properties" | "help";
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
  exactCapability?: ExactFeatureCapability;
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
  heading?: string;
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

// ---- Multi-Tone SolidWorks CAD SVG Icons ----------------------------------

export const ICON_SVG: Record<string, string> = {
  ...RELATION_ICONS,
  renderCamera: `<path d="M2 7h5l2-3h6l2 3h5v13H2Z" fill="#c5d7e8" stroke="#4c6885" stroke-width="1.4" stroke-linejoin="round"/><circle cx="12" cy="13" r="5" fill="#316cb4" stroke="#244a74"/><circle cx="12" cy="13" r="3.1" fill="#76c4f4"/><circle cx="11" cy="12" r="1.4" fill="#fff"/>`,
  renderLight: `<path d="M9 17c0-4-4-4-4-9a7 7 0 1 1 14 0c0 5-4 5-4 9Z" fill="#ffcf55" stroke="#ac761f" stroke-width="1.3"/><path d="m9 8 3 3 3-3m-3 3v6" fill="none" stroke="#fff7d2" stroke-width="1.6"/><path d="M9 19h6m-5 3h4" stroke="#7895b0" stroke-linecap="round" stroke-width="2"/>`,
  renderImage: `<rect x="2" y="3" width="20" height="18" rx="2.5" fill="#def0ff" stroke="#477498" stroke-width="1.4"/><path d="m3 17 6-7 5 5 3-3 4 4v4H3Z" fill="#478dd6"/><circle cx="16" cy="8" r="2.5" fill="#efa823"/>`,
  renderStart: `<circle cx="12" cy="12" r="10" fill="#2589eb" stroke="#11569d" stroke-width="1.2"/><path d="M9 6.5 18 12l-9 5.5Z" fill="#fff"/><path d="M18 1v6m-3-3h6" stroke="#fbc546" stroke-width="1.8" stroke-linecap="round"/>`,
  renderFloor: `<path d="m1 16 11-5 11 5-11 6Z" fill="#a3bfd9" stroke="#526b89"/><ellipse cx="14" cy="16" rx="6" ry="2" fill="#577493"/><circle cx="10" cy="9" r="6" fill="#e4eaf2" stroke="#5b728c"/><path d="M6 11a6 6 0 0 0 9-5 6 6 0 0 1-9 5" fill="#809cbb"/>`,
  home: `<path d="M2 11 12 3l10 8M5 10v11h5v-7h4v7h5V10" fill="none" stroke="#4799df" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>`,
  historyEmpty: `<g stroke="#7796b5" stroke-width=".7" stroke-linejoin="round"><path fill="#d9e5f2" d="M3 6h7l2 2h9v12H3Z"/><path fill="#f7fbff" d="M7 12V3h8l3 3v6M15 3v3h3"/><path fill="none" d="M9 7h4M9 9h6"/><path fill="#c2dcf6" d="M3 20l2-9h18l-2 9Z"/></g>`,
  selectLoop: `<path d="M3 9l10-5 8 4v9l-10 5-8-4Z" fill="#e5eef9" stroke="#647d92" stroke-width="1.3"/><path d="m3 9 8 4 10-5-8-4Z" fill="#c2dcf4" stroke="#1062ae" stroke-width="2"/><path d="M11 14v7" stroke="#647d92"/><path d="M12 1l3 3-3 3" stroke="#1062ae" stroke-width="1.7" fill="none"/>`,
  selectTangent: `<path d="M3 4h6a11 11 0 0 1 11 11v6" stroke="#1062ae" stroke-width="2" fill="none"/><circle cx="9" cy="4" r="2.1" fill="#d98519"/><circle cx="20" cy="15" r="2.1" fill="#d98519"/>`,
  flipLoop: `<path d="M3 10a9 9 0 0 1 16-4l2 4m0-6v6h-6M21 14a9 9 0 0 1-16 4l-2-4m0 6v-6h6" fill="none" stroke="#1062ae" stroke-width="2" stroke-linejoin="round" stroke-linecap="round"/>`,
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
  pipe: `<path d="M3 20v-6A11 11 0 0 1 14 3h6v6h-6a5 5 0 0 0-5 5v6z" fill="#edc455" stroke="#81571a" stroke-width="1.2"/><ellipse cx="20" cy="6" rx="1.8" ry="3" fill="#fce9aa" stroke="#725213"/><ellipse cx="6" cy="20" rx="3" ry="1.6" fill="#575d64" stroke="#624116"/>`,
  pipeCut: `<path d="M3 5L14 2L22 6V18L10 22L3 18Z" fill="#c8d2d6" stroke="#4a5e69"/><path d="M7 19V14Q7 8 14 8H21" stroke="#bd6215" stroke-width="6" fill="none"/><path d="M7 19V14Q7 8 14 8H21" stroke="#ffe0a3" stroke-width="3.5" fill="none"/><ellipse cx="7" cy="19" rx="2.8" ry="1.6" fill="#7a421e"/>`,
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
  surfaceExtrude: `<path d="M3 18C8 21 11 17 15 14L20 4C15 7 11 11 8 8Z" fill="#9ed8df" stroke="#285969" stroke-width="1.2"/><path d="M3 18C8 21 11 17 15 14" stroke="#aa6717" stroke-width="1.9" fill="none"/><path d="M13 15l4-8m-4 2 4-2 .5 4" stroke="#26525e" stroke-width="1.2" fill="none"/>`,
  loftCut: `<path d="M4 17L13 21L21 17L18 5L10 3L6 5Z" fill="#d8dfe1" stroke="#445663" stroke-width="1.2"/><path d="M6 5L13 8L18 5M13 8V21" stroke="#526571" fill="none"/><path d="M5 6L10 3L18 5L13 8Z" fill="#876458"/><path d="M3 14H20" stroke="#bc531f" stroke-width="2" stroke-dasharray="3 2"/>`,
  surfaceLoft: `<path d="M3 17Q12 25 21 17L17 5Q12 9 7 5Z" fill="#a4dbe1" stroke="#2e5866" stroke-width="1.3"/><path d="M3 17Q12 12 21 17M7 5Q12 1 17 5" fill="none" stroke="#305461" stroke-dasharray="2,1"/><path d="M3 17Q12 25 21 17M7 5Q12 9 17 5" stroke="#a26112" fill="none" stroke-width="1.6"/>`,
  thicken: `<path d="M3 11L13 6L21 10V14L11 19L3 15Z" fill="#76afb6" stroke="#284658"/><path d="M3 11L11 15L21 10M11 15V19" fill="none" stroke="#30576a"/><path d="M6 2V9M4 5L6 2L8 5M18 14V21M16 18L18 21L20 18" fill="none" stroke="#bd741c" stroke-width="1.65"/>`,
  surfaceNetwork: `<path d="M3 17Q6 12 4 5Q12 8 20 4Q18 12 21 19Q12 16 3 17Z" fill="#a6d6dc" stroke="#315560"/><path d="M4 11Q12 15 19 11M11 6Q15 12 12 17" fill="none" stroke="#236587" stroke-width="1.4"/><circle cx="13" cy="13" r="2" fill="#ffe491" stroke="#6c5725"/>`,
  surfaceBoundary: `<path d="M3 18Q6 10 4 5Q13 8 21 3Q17 11 20 19Q11 15 3 18Z" fill="#a4dbe1" stroke="#315560" stroke-width="1.5"/><path d="M11 6Q14 10 11 17M4 12Q13 9 19 12" stroke="#315560" stroke-width="1" fill="none"/><path d="M3 18Q6 10 4 5Q13 8 21 3" stroke="#ae6217" stroke-width="2" fill="none"/>`,
  surfaceFill: `<path d="M3 13Q6 2 13 4L21 9Q18 21 12 20L3 17Z" fill="#a4dbe1" stroke="#315560" stroke-width="1.4"/><path d="M4 13L12 5M5 17L16 6M10 19L20 9M14 19L19 14" fill="none" stroke="#2c7785" stroke-width="1"/><path d="M3 13Q6 2 13 4L21 9" fill="none" stroke="#ae6217" stroke-width="2"/>`,
  surfaceNurbs: `<path d="M3 18Q6 12 3 6Q12 0 21 6Q19 12 21 18Q12 12 3 18Z" fill="#a4dbe1" stroke="#315560" stroke-width="1.2"/><path d="M3 6L12 2L21 6M3 18L12 13L21 18M12 2V13M4 12L12 8L20 12" fill="none" stroke="#315560"/><g fill="#ed8e29" stroke="#885220" stroke-width=".8"><circle cx="3" cy="6" r="1.5"/><circle cx="12" cy="2" r="1.5"/><circle cx="21" cy="6" r="1.5"/><circle cx="12" cy="8" r="1.5"/><circle cx="12" cy="13" r="1.5"/><circle cx="3" cy="18" r="1.5"/><circle cx="21" cy="18" r="1.5"/></g>`,
  surfaceBlend: `<path d="M2 16H6C13 16 10 6 18 6H22V12H18C11 12 14 22 6 22H2Z" fill="#a4dbe1" stroke="#315560" stroke-width="1.4"/><path d="M6 16V22M18 6V12" fill="none" stroke="#ae6217" stroke-width="2"/><path d="M2 10H10M14 2H22" stroke="#315560" stroke-dasharray="2 1" fill="none"/>`,
  surfaceKnit: `<path d="M2 7L12 4L22 8V20L12 16L2 19Z" fill="#a4dbe1" stroke="#315560" stroke-width="1.3"/><path d="M12 4V16" stroke="#315560"/><path d="M9 7H15M9 10H15M9 13H15" stroke="#ae6217" stroke-width="1.7" fill="none"/>`,
  surfaceTrim: `<path d="M2 9L15 4L22 14L9 19Z" fill="#a4dbe1" stroke="#315560"/><path d="M3 9L12 6L9 18Z" fill="#efe4cd"/><path d="M14 2L7 22" stroke="#ae6217" stroke-width="2"/><path d="M3 6l5 6m-5 0 5-6" stroke="#a64027" stroke-width="1.4"/>`,
  edgeFlange: `<path d="M2 15l10 5 10-5-10-5z" fill="#c4daee" stroke="#385e80"/><path d="M2 15V6l10-4v8z" fill="#e6a047" stroke="#754012"/><path d="M2 15l10-5" stroke="#1c5d9c" stroke-width="2"/>`,
  miterFlange: `<path d="M2 15l10 5 10-5-10-5z" fill="#c4daee" stroke="#385e80"/><path d="M2 15l3-9 5-2 2 6z" fill="#e6a047" stroke="#754012"/><path d="M12 10l2-6 5 2 3 9z" fill="#d7e3ee" stroke="#385e80"/>`,
  hem: `<path d="M21 17H7a5 5 0 0 1 0-10h10" fill="none" stroke="#3a6491" stroke-width="3"/><path d="M4 8q1-1 3-1h10" fill="none" stroke="#ec9e3e" stroke-width="3"/>`,
  curl: `<path d="M22 19H9a7 7 0 1 1 7-7" fill="none" stroke="#3a6491" stroke-width="3"/><path d="M9 5a7 7 0 0 1 7 7v3" fill="none" stroke="#ec9e3e" stroke-width="3"/>`,
  jog: `<path d="M2 17h6q2 0 3-3l2-5q1-2 3-2h6" fill="none" stroke="#3a6491" stroke-width="3"/><path d="M10 16l4-8" stroke="#f5ae43" stroke-width="3"/>`,
  closedCorner: `<path d="M3 20V5h17" fill="none" stroke="#3973a5" stroke-width="3"/><path d="M18.5 8v12" stroke="#eea33d" stroke-width="3"/><path d="M8 12l3-3 3 3M11 9v9" stroke="#47607a" fill="none"/>`,
  rip: `<path d="M3 18V6h18v12h-8V9h-2v9z" fill="#c2d9ed" stroke="#47607a"/><path d="M11 18V9h2v9" stroke="#c46125" stroke-width="1.8" fill="none"/>`,
  unfold: `<path d="M2 6h20v12H2z" fill="#bedcf2" stroke="#395e7e"/><path d="M8 6v12m8-12v12" stroke="#ca6521" stroke-width="2" stroke-dasharray="3 1"/><path d="M6 4L2 6l4 3m12-5 4 2-4 3" fill="none" stroke="#3f6384"/>`,
  sheetBase: `<path d="M2 7l7-4 6 3-7 4zM8 10l7-4v7l-7 4zM8 17l7-4 7 3-7 4z" fill="#c0d4e7" stroke="#425c75" stroke-linejoin="round"/><path d="M2 7l6 3v7l7 3" fill="none" stroke="#b06518" stroke-width="2.1" stroke-linejoin="round"/>`,
  flat: `<path d="M2 6h20v12H2z" stroke="#405970" stroke-width="1.2" fill="#d3dfe9"/><path d="M8 4v16" stroke="#1b6eb2" stroke-width="1.7" stroke-dasharray="3 1.5"/><path d="M16 4v16" stroke="#bf6730" stroke-width="1.7" stroke-dasharray="3 1.5"/>`,
  rib: `<path d="M5 19V5h4v10h10v4Z" fill="#b7c6d6" stroke="#4f6174" stroke-width="1.2"/><polygon points="9,7 17,15 9,15" fill="#f2c64d" stroke="#8c6210" stroke-width="1.2"/>`,
  scale: `<rect x="4" y="10" width="8" height="8" fill="#9fb2c7" stroke="#4b5c6e" stroke-width="1.2"/><rect x="9" y="5" width="11" height="11" fill="none" stroke="#4ea8f5" stroke-width="1.5" stroke-dasharray="2 1.5"/><path d="M10 12l7-5" stroke="#f0bf42" stroke-width="1.6"/>`,

  refPlane: `<polygon points="5,15 11,5 19,9 13,19" fill="#7fc3fa" fill-opacity="0.65" stroke="#236bb5" stroke-width="1.3" stroke-linejoin="round"/>`,
  refAxis: `<line x1="5" y1="19" x2="19" y2="5" stroke="#d94e3b" stroke-width="1.8" stroke-dasharray="3 2"/><circle cx="12" cy="12" r="2" fill="#f2c64d"/>`,
  refPoint: `<circle cx="12" cy="12" r="2.6" fill="#46c975" stroke="#1b6e39" stroke-width="1.2"/><path d="M12 4v4M12 16v4M4 12h4M16 12h4" stroke="#3d7bc4" stroke-width="1.3"/>`,
  refCsys: `<path d="M7 17V5M7 17h12M7 17l-3 3" fill="none" stroke="#4ea8f5" stroke-width="1.8" stroke-linecap="round"/><circle cx="7" cy="17" r="2" fill="#f2c64d"/>`,

  sketch: `<rect x="4" y="6" width="13" height="13" fill="none" stroke="#5cb2f7" stroke-width="1.5"/><path d="M13 13l6-6 2 2-6 6-3 1Z" fill="#f3c752" stroke="#855b0c" stroke-width="1.1" stroke-linejoin="round"/>`,
  sketch3d: `<path d="M4 17l7-4 8 3M11 13V4m0 9 7-6" fill="none" stroke="#5cb2f7" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/><circle cx="11" cy="13" r="2" fill="#f3c752"/><circle cx="18" cy="7" r="2" fill="#47c976"/>`,
  exitSketch: `<path d="M4 17h8v-5H7l6-7 6 7h-5v5" fill="#46a3f0" stroke="#1b548f" stroke-width="1.2" stroke-linejoin="round"/><path d="M4 20h16" stroke="#47c976" stroke-width="2" stroke-linecap="round"/>`,
  select: `<path d="M6 4l11 8-5 1.5 2.5 5-2 1-2.5-5L6 18Z" fill="#e6edf5" stroke="#2c3e50" stroke-width="1.3" stroke-linejoin="round"/>`,
  line: `<line x1="5" y1="19" x2="19" y2="5" stroke="#5cb2f7" stroke-width="2"/><circle cx="5" cy="19" r="2.1" fill="#f3c752" stroke="#315985" stroke-width="1"/><circle cx="19" cy="5" r="2.1" fill="#f3c752" stroke="#315985" stroke-width="1"/>`,
  centerline: `<line x1="4" y1="20" x2="20" y2="4" stroke="#7cbcf2" stroke-width="1.6" stroke-dasharray="4 2 1.5 2"/><circle cx="12" cy="12" r="1.6" fill="#f3c752"/>`,
  midpointLine: `<line x1="4" y1="18" x2="20" y2="6" stroke="#5cb2f7" stroke-width="2"/><circle cx="12" cy="12" r="2.3" fill="#47c976" stroke="#185e31" stroke-width="1"/>`,
  circle: `<circle cx="12" cy="12" r="7.5" fill="none" stroke="#5cb2f7" stroke-width="1.8"/><circle cx="12" cy="12" r="2" fill="#f3c752" stroke="#315985" stroke-width="1"/>`,
  circle3pt: `<circle cx="12" cy="12" r="7.2" fill="none" stroke="#5cb2f7" stroke-width="1.7"/><circle cx="5" cy="12" r="1.9" fill="#f3c752"/><circle cx="16" cy="6" r="1.9" fill="#f3c752"/><circle cx="16" cy="18" r="1.9" fill="#f3c752"/>`,
  arc: `<path d="M5 17A9 9 0 0 1 19 8" fill="none" stroke="#5cb2f7" stroke-width="2"/><circle cx="12" cy="14" r="1.8" fill="#47c976"/><circle cx="5" cy="17" r="1.9" fill="#f3c752"/><circle cx="19" cy="8" r="1.9" fill="#f3c752"/>`,
  arcTangent: `<line x1="4" y1="18" x2="10" y2="18" stroke="#9fb6cc" stroke-width="1.6"/><path d="M10 18a7 7 0 0 0 7-7" fill="none" stroke="#5cb2f7" stroke-width="2"/><circle cx="10" cy="18" r="2" fill="#47c976"/>`,
  arc3pt: `<path d="M4 17a8 8 0 0 1 16 0" fill="none" stroke="#5cb2f7" stroke-width="2"/><g fill="#f3c752"><circle cx="4" cy="17" r="2"/><circle cx="12" cy="9" r="2"/><circle cx="20" cy="17" r="2"/></g>`,
  rect: `<rect x="5" y="6" width="14" height="12" fill="#5cb2f7" fill-opacity="0.16" stroke="#5cb2f7" stroke-width="1.8"/><circle cx="5" cy="6" r="1.8" fill="#f3c752"/><circle cx="19" cy="18" r="1.8" fill="#f3c752"/>`,
  rectCenter: `<rect x="5" y="6" width="14" height="12" fill="#5cb2f7" fill-opacity="0.16" stroke="#5cb2f7" stroke-width="1.8"/><path d="M5 6l14 12M19 6L5 18" stroke="#90c6f5" stroke-width="1" stroke-dasharray="2 2"/><circle cx="12" cy="12" r="2" fill="#f3c752"/>`,
  rect3pt: `<polygon points="5,15 14,5 20,10 11,20" fill="#5cb2f7" fill-opacity="0.16" stroke="#5cb2f7" stroke-width="1.7"/><circle cx="5" cy="15" r="1.7" fill="#f3c752"/><circle cx="14" cy="5" r="1.7" fill="#f3c752"/><circle cx="20" cy="10" r="1.7" fill="#f3c752"/>`,
  threePtCenterRect: `<polygon points="3,13 15,4 21,12 9,21" fill="#5cb2f7" fill-opacity="0.16" stroke="#5cb2f7" stroke-width="1.8"/><path d="M3 13l18-1M15 4L9 21M9 8.5l3 4" stroke="#90c6f5" stroke-width="1.2" stroke-dasharray="2 2"/><g fill="#f3c752"><circle cx="12" cy="12.5" r="2.1"/><circle cx="9" cy="8.5" r="1.8"/><circle cx="15" cy="4" r="1.8"/></g>`,
  parallelogram: `<polygon points="8,6 21,6 16,18 3,18" fill="#5cb2f7" fill-opacity="0.16" stroke="#5cb2f7" stroke-width="1.7"/><g fill="#f3c752"><circle cx="3" cy="18" r="1.7"/><circle cx="8" cy="6" r="1.7"/><circle cx="21" cy="6" r="1.7"/></g>`,
  slot: `<rect x="4" y="8" width="16" height="8" rx="4" fill="#5cb2f7" fill-opacity="0.16" stroke="#5cb2f7" stroke-width="1.8"/><line x1="8" y1="12" x2="16" y2="12" stroke="#f3c752" stroke-width="1.4" stroke-dasharray="2 1.5"/>`,
  slotCenter: `<rect x="3" y="7" width="18" height="10" rx="5" fill="#5cb2f7" fill-opacity="0.16" stroke="#5cb2f7" stroke-width="1.8"/><path d="M7 12h10" stroke="#90c6f5" stroke-width="1.2" stroke-dasharray="2 2"/><circle cx="12" cy="12" r="2.3" fill="#f3c752"/>`,
  slotArc: `<path d="M6 16a6 6 0 0 1 12 0" fill="none" stroke="#5cb2f7" stroke-width="6" stroke-linecap="round"/><g fill="#f3c752"><circle cx="6" cy="16" r="1.6"/><circle cx="12" cy="10" r="1.6"/><circle cx="18" cy="16" r="1.6"/></g>`,
  slotCenterArc: `<path d="M5 14a8 8 0 0 1 14 0" fill="none" stroke="#5cb2f7" stroke-width="5.5" stroke-linecap="round"/><path d="M5 14l7 4 7-4" fill="none" stroke="#90c6f5" stroke-width="1.2" stroke-dasharray="2 2"/><circle cx="12" cy="18" r="2.1" fill="#f3c752"/>`,
  polygon: `<polygon points="12,4 19.5,9.5 16.5,18.5 7.5,18.5 4.5,9.5" fill="#5cb2f7" fill-opacity="0.16" stroke="#5cb2f7" stroke-width="1.7"/><circle cx="12" cy="12" r="1.8" fill="#f3c752"/>`,
  ellipse: `<ellipse cx="12" cy="12" rx="8.5" ry="5" fill="#5cb2f7" fill-opacity="0.16" stroke="#5cb2f7" stroke-width="1.8"/><circle cx="12" cy="12" r="1.7" fill="#f3c752"/>`,
  partialEllipse: `<path d="M4 12a8 5 0 1 1 8 5" fill="none" stroke="#5cb2f7" stroke-width="2"/><g fill="#f3c752"><circle cx="4" cy="12" r="1.9"/><circle cx="12" cy="17" r="1.9"/></g>`,
  parabola: `<path d="M4 5Q12 31 20 5" fill="none" stroke="#5cb2f7" stroke-width="2"/><path d="M12 4v13" stroke="#90c6f5" stroke-width="1.2" stroke-dasharray="2 2"/><circle cx="12" cy="18" r="2" fill="#f3c752"/>`,
  conic: `<path d="M4 18 7 4 21 8" fill="none" stroke="#90c6f5" stroke-width="1.3" stroke-dasharray="2 2"/><path d="M4 18Q7 4 21 8" fill="none" stroke="#5cb2f7" stroke-width="2"/><g fill="#f3c752"><circle cx="4" cy="18" r="1.8"/><circle cx="21" cy="8" r="1.8"/></g><circle cx="7" cy="4" r="1.8" fill="#47c976"/>`,
  spline: `<path d="M4 17C7 5 12 20 20 6" fill="none" stroke="#5cb2f7" stroke-width="2"/><circle cx="4" cy="17" r="1.8" fill="#f3c752"/><circle cx="11" cy="11" r="1.8" fill="#47c976"/><circle cx="20" cy="6" r="1.8" fill="#f3c752"/>`,
  point: `<path d="M12 5v14M5 12h14" stroke="#5cb2f7" stroke-width="1.6" stroke-linecap="round"/><circle cx="12" cy="12" r="2.2" fill="#47c976"/>`,
  surfaceFinish: `<path d="M2.5 12l5 8L17 4h5" fill="none" stroke="#5cb2f7" stroke-width="1.8" stroke-linejoin="round"/><path d="M2.5 12h10" stroke="#f3c752" stroke-width="1.8"/><path d="M16 9h5m-5 4h3" stroke="#b7cde4" stroke-width="1.3"/>`,
  datumTag: `<path d="M3 21h18M12 12v6" stroke="#5cb2f7" stroke-width="1.5"/><path d="M12 16l-3.5 5h7Z" fill="#f3c752"/><rect x="6.5" y="2" width="11" height="11" stroke="#5cb2f7" stroke-width="1.5" fill="none"/><path d="M9.5 11L12 4.5l2.5 6.5M10 9h4" fill="none" stroke="#47c976" stroke-width="1.4"/>`,
  geometric: `<rect x="1.5" y="4" width="21" height="10" fill="none" stroke="#5cb2f7" stroke-width="1.4"/><path d="M11 4v10m7-10v10M17 14l-7 6H4" fill="none" stroke="#5cb2f7" stroke-width="1.3"/><circle cx="6.25" cy="9" r="2.4" stroke="#47c976" fill="none"/><path d="M2.7 9h7M6.25 5.5v7M13 9h3" stroke="#47c976" stroke-width="1.2"/><path d="M2 20l5-2v4Z" fill="#f3c752"/>`,
  dimension: `<path d="M5 4v14M19 4v14M5 11h14" stroke="#47c976" stroke-width="1.6" stroke-linecap="round"/><path d="M8 8.5L5 11l3 2.5M16 8.5L19 11l-3 2.5" fill="none" stroke="#47c976" stroke-width="1.4" stroke-linejoin="round"/><rect x="8.5" y="14" width="7" height="5" rx="1" fill="#5cb2f7"/>`,
  trim: `<circle cx="7" cy="18" r="2.2" fill="none" stroke="#f3c752" stroke-width="1.5"/><circle cx="17" cy="18" r="2.2" fill="none" stroke="#f3c752" stroke-width="1.5"/><path d="M8.5 16L16 4M15.5 16L8 4" stroke="#e45d4a" stroke-width="1.7" stroke-linecap="round"/>`,
  sketchSplit: `<path d="M4 20l5-5m6-6 5-5" stroke="#5cb2f7" stroke-width="2" stroke-linecap="round"/><path d="m8 8 8 8" stroke="#f3c752" stroke-width="1.8" stroke-dasharray="2 1.4"/><circle cx="12" cy="12" r="2" fill="#f3c752"/>`,
  dynamicMirror: `<path d="M12 3v18" stroke="#90c6f5" stroke-width="1.3" stroke-dasharray="2 2"/><path d="M3 17l5-9v9Z" fill="#5cb2f7" fill-opacity="0.3" stroke="#5cb2f7" stroke-width="1.6"/><path d="M21 17l-5-9v9Z" fill="none" stroke="#47c976" stroke-width="1.6" stroke-dasharray="2 1.4"/>`,
  circularPattern: `<circle cx="12" cy="12" r="8" fill="none" stroke="#90c6f5" stroke-width="1.3" stroke-dasharray="2 2"/><g fill="#5cb2f7"><rect x="2" y="10" width="4" height="4" rx="1"/><rect x="18" y="10" width="4" height="4" rx="1"/><rect x="10" y="18" width="4" height="4" rx="1"/></g><rect x="10" y="2" width="4" height="4" rx="1" fill="#f3c752"/><circle cx="12" cy="12" r="1.5" fill="#f3c752"/>`,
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
  perspectiveView: `<path d="M3 5l10 3 7-4v15l-7-3-10 3z M13 8v8 M3 5l17 14 M3 19L20 4" fill="#84bde9" fill-opacity=".27" stroke="#3876ac" stroke-width="1.3" stroke-linejoin="round"/>`,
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
  folder: `<path d="M3 7h6l2 2h10v10H3Z" fill="#f3cd6d" stroke="#8f6b1b" stroke-width="1.2" stroke-linejoin="round"/>`,
  material: `<circle cx="12" cy="12" r="7" fill="#c7d5e3" stroke="#53667a" stroke-width="1.3"/><path d="M8 9a5 5 0 0 1 7-1" stroke="#fff" stroke-width="1.5" stroke-linecap="round"/>`,
  treeFilter: `<path d="M3 4h18v3l-7.3 7v6.5l-3.4-1.8V14L3 7Z" fill="#b5d5ea" stroke="#506677" stroke-width="1.3" stroke-linejoin="round"/><path d="M3 7h18" stroke="#4091b9" stroke-width="1.5"/>`,
  treeMgr: `<path d="M2 9l7-4 5 3v4l4-2 4 2v7l-7 4-13-7Z" fill="#e6a523" stroke="#624a18" stroke-linejoin="round"/><path d="M2 9l7-4 5 3-7 4Zm6 6 10-5 4 2-7 4Z" fill="#ffdf78" stroke="#735215"/><path d="M2 9v7l13 7v-7l-8-4Z" fill="#f2ca4f" stroke="#735215"/><path d="M7 12v6" stroke="#735215"/>`,
  propMgr: `<rect x="3" y="3" width="18" height="18" rx="1" fill="#e2e8ef" stroke="#485465" stroke-width="1.3"/><path d="M4 5h16" stroke="#468ac4" stroke-width="2"/><path d="M6 9h3v3H6Zm0 6h3v3H6Z" stroke="#596579" fill="#d8eafb"/><path d="M12 10h6m-6 2h4m-4 4h6m-6 2h3" stroke="#415272" stroke-width="1.2"/>`,
  config: `<path d="M6 6v13h9m-9-7h9" fill="none" stroke="#7a8a9b" stroke-width="1.6"/><path d="M3 2h6v6H3Zm10 7h7v5h-7Zm0 7h7v5h-7Z" fill="#d9e4eb" stroke="#506478" stroke-width="1.3"/><path d="M3 4h6" stroke="#468ac4" stroke-width="2"/>`,
  dimxpert: `<circle cx="12" cy="12" r="7" fill="#e8eff6" stroke="#627688" stroke-width="1.6"/><path d="M2 12h20M12 2v20" fill="none" stroke="#728fa4" stroke-width="1.6"/><circle cx="12" cy="12" r="2" fill="#2e79b0"/>`,
  displayMgr: `<circle cx="12" cy="12" r="9" fill="#61a9ef"/><path d="M12 12V3a9 9 0 0 1 9 9Z" fill="#db6052"/><path d="M12 12h9a9 9 0 0 1-9 9Z" fill="#67b158"/><path d="M12 12v9a9 9 0 0 1-9-9Z" fill="#eeba2b"/><circle cx="12" cy="12" r="9" fill="none" stroke="#495765" stroke-width="1.2"/><circle cx="9" cy="8" r="2" fill="#f1f6fb"/>`,
  library: `<rect x="4" y="5" width="5" height="14" fill="#f3c752" stroke="#7d5910" stroke-width="1.1"/><rect x="10" y="4" width="5" height="15" fill="#6ab5f7" stroke="#245c96" stroke-width="1.1"/><rect x="16" y="7" width="4" height="12" fill="#9fb2c7" stroke="#4c6075" stroke-width="1.1"/>`,
  explorer: `<path d="M3 7h7l2 2h9v10H3Z" fill="#f3cd6d" stroke="#8f6b1b" stroke-width="1.2"/>`,
  palette: `<rect x="4" y="4" width="7" height="7" fill="#d9e4f0" stroke="#4c6075" stroke-width="1.1"/><rect x="13" y="4" width="7" height="7" fill="#82c2f7" stroke="#245c96" stroke-width="1.1"/><rect x="4" y="13" width="7" height="7" fill="#f3c752" stroke="#7d5910" stroke-width="1.1"/><rect x="13" y="13" width="7" height="7" fill="#47c976" stroke="#1c6e3b" stroke-width="1.1"/>`,
  properties: `<rect x="5" y="4" width="14" height="16" rx="1.5" fill="#f7f9fc" stroke="#536578" stroke-width="1.3"/><path d="M8 9h8M8 13h8M8 17h5" stroke="#4c6075" stroke-width="1.4" stroke-linecap="round"/>`,
  help: `<circle cx="12" cy="12" r="8.5" fill="#edf4fb" stroke="#3c79b8" stroke-width="1.4"/><path d="M9.6 9.4a2.5 2.5 0 0 1 4.8.8c0 1.6-2.4 2-2.4 3.4M12 16.8v.2" fill="none" stroke="#1e5c9e" stroke-width="1.7" stroke-linecap="round"/>`,
  settings: `<circle cx="12" cy="12" r="3.2" fill="none" stroke="currentColor" stroke-width="1.7"/><path d="M12 3.2v2.2M12 18.6v2.2M4.8 7.6l1.9 1.1M17.3 15.3l1.9 1.1M4.8 16.4l1.9-1.1M17.3 8.7l1.9-1.1" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"/><circle cx="12" cy="12" r="6.8" fill="none" stroke="currentColor" stroke-width="1.3" stroke-dasharray="3.2 2.4"/>`,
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
  // port-drawing-ext
  weld: `<polyline points="3,19 9,12 20,12" fill="none" stroke="#2c6eb5" stroke-width="1.5" stroke-linecap="round"/><polygon points="12,12 12,17 16.5,12" fill="none" stroke="#d97706" stroke-width="1.4"/><path d="M9 12V6l4 1.8-4 1.8" fill="#e55a47"/>`,
  holeCallout: `<circle cx="8.5" cy="15.5" r="4.5" fill="#dceafa" stroke="#236bb5" stroke-width="1.4"/><polyline points="11.8,12.2 15.5,7 21,7" fill="none" stroke="#2c6eb5" stroke-width="1.4"/><text x="16.5" y="14" font-size="6.5" fill="#1e293b" font-weight="bold" font-family="sans-serif">Ø</text>`,
  holeTable: `<rect x="3" y="4" width="18" height="16" rx="1" fill="#fff" stroke="#47607a" stroke-width="1.3"/><rect x="3" y="4" width="18" height="4.5" fill="#dceafa" stroke="#2c6eb5" stroke-width="1"/><line x1="8.5" y1="4" x2="8.5" y2="20" stroke="#47607a" stroke-width="1"/><line x1="14" y1="4" x2="14" y2="20" stroke="#47607a" stroke-width="1"/><line x1="3" y1="12.5" x2="21" y2="12.5" stroke="#47607a" stroke-width="0.9"/><line x1="3" y1="16.2" x2="21" y2="16.2" stroke="#47607a" stroke-width="0.9"/>`,
  revisionTable: `<rect x="3" y="4" width="18" height="16" rx="1" fill="#fff" stroke="#47607a" stroke-width="1.3"/><rect x="3" y="4" width="18" height="4.5" fill="#fae28c" stroke="#855b0c" stroke-width="1"/><line x1="9" y1="4" x2="9" y2="20" stroke="#47607a" stroke-width="1"/><line x1="3" y1="12.5" x2="21" y2="12.5" stroke="#47607a" stroke-width="0.9"/><line x1="3" y1="16.2" x2="21" y2="16.2" stroke="#47607a" stroke-width="0.9"/>`,
  sheetFormat: `<rect x="2.5" y="4" width="19" height="16" rx="1" fill="#f7f9fc" stroke="#47607a" stroke-width="1.3"/><rect x="4.5" y="6" width="15" height="12" fill="none" stroke="#2c7ad6" stroke-width="1"/><rect x="12" y="13.5" width="7.5" height="4.5" fill="#dceafa" stroke="#2c7ad6" stroke-width="1"/>`,
  ...PART_ADV_ICONS, // port-part-adv
  ...PLASTIC_ICONS,
  ...TRANSMISSION_ICONS,
  ...WELDMENT_ICONS, // port-weldments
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
  sheetMetal: "钣金",
  plastics: "塑料件",
  weldments: "焊件", // port-weldments
  surfaces: "曲面",
  view: "视图",
  render: "渲染",
  assembly: "装配体",
  transmission:"传动与运动",
  drawingLayout: "视图布局",
  annotation: "注解",
  sheetFormat: "图纸格式",
};

export const COMMAND_GROUPS: Record<Tab, CommandGroupSpec[]> = {
  render: [
    { id:"render-scene", label:"场景", items:[
      {id:"render:model", label:"模型", icon:"viewOrient", keywords:"渲染范围 实体 零部件"},
      {id:"render:material", label:"外观", icon:"material", keywords:"材质 金属 玻璃 粗糙度 折射 PBR"},
      {id:"render:environment", label:"环境", icon:"scene", keywords:"HDR 背景 背板 环境图"},
      {id:"render:light", label:"灯光", icon:"renderLight", keywords:"光源 主光 补光 轮廓光"},
      {id:"render:floor", label:"地面", icon:"renderFloor", keywords:"阴影 反射 遮蔽"},
      {id:"render:library", label:"库", icon:"library", keywords:"环境预设 场景库"},
    ]},
    { id:"render-camera", label:"相机与镜头", items:[
      {id:"render:camera", label:"相机", icon:"renderCamera", keywords:"透视 正交 焦距 视角"},
      {id:"render:lens", label:"景深", icon:"viewFit", keywords:"光圈 对焦 立体"},
      {id:"render:filter", label:"滤镜", icon:"appearance", keywords:"曝光 饱和度 暗角"},
    ]},
    { id:"render-file", label:"图像输出", items:[
      {id:"render:output", label:"输出设置", icon:"renderImage", keywords:"分辨率 采样 PNG JPEG"},
      {id:"render:reset", label:"重置设置", icon:"undo"},
      {id:"render:start", label:"开始渲染", icon:"renderStart", keywords:"render 保存图片 光线追踪"},
    ]},
  ],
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
            { id: "feature:pipe", label: "圆形扫描", icon: "pipe", size: "small", keywords: "pipe tube 弯管 圆棒 路径" },
            { id: "feature:loft", label: "放样凸台", icon: "loft", size: "small", keywords: "loft" },
            { id: "feature:boundary", label: "边界凸台", icon: "boundary", size: "small", keywords: "boundary boss" }, // port-part-adv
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
        { id: "feature:hole", label: "异型孔向导", icon: "hole", keywords: "hole wizard counterbore countersink" },
        { stack:[
          { id:"feature:pipeCut", label:"圆形扫描切除", icon:"pipeCut", size:"small", keywords:"pipe cut 流道" },
          { id:"feature:sweep_cut", label:"扫描切除", icon:"sweepCut", size:"small", keywords:"sweep cut" }, // port-part-adv
          { id:"feature:loftCut", label:"放样切除", icon:"loftCut", size:"small", keywords:"loft cut 直纹" },
          { id:"feature:boundary_cut", label:"边界切除", icon:"boundary", size:"small", keywords:"boundary cut" }, // port-part-adv
        ] },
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
            { id: "feature:curvePattern", label: "曲线驱动的阵列", icon: "curveComp" }, // port-part-adv
            { id: "feature:sketchPattern", label: "草图驱动的阵列", icon: "pattern" }, // port-part-adv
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
        // port-part-adv: Combine prominently on Features ribbon + Direct Body & Advanced Solid Ops
        { id: "feature:combine", label: "组合", icon: "combine", keywords: "combine add subtract common boolean" },
        {
          id: "feature:thread",
          label: "实体工具",
          icon: "thread",
          keywords: "thread dome wrap split move copy delete keep scale move face heal replace face 移动面 删除面 补面 替换面",
          flyout: [
            { id: "feature:thread", label: "螺纹线 (Thread)", icon: "thread" },
            { id: "feature:dome", label: "圆顶 (Dome)", icon: "dome" },
            { id: "feature:wrap", label: "包覆 (Wrap)", icon: "wrap" },
            { id: "feature:splitBody", label: "分割实体 (Split)", icon: "splitBody" },
            { id: "feature:replaceFace", label: "替换面", icon: "plane" },
            { id: "feature:moveFace", label: "移动面", icon: "moveBody" },
            { id: "feature:deleteFace", label: "删除并修补面", icon: "deleteBody" },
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
          disabled: true,
          reason: "参考基准面/轴正在开发中",
          keywords: "reference plane axis point",
          flyout: [
            { id: "ref:plane", label: "基准面", icon: "refPlane" },
            { id: "ref:axis", label: "基准轴", icon: "refAxis" },
            { id: "ref:point", label: "点", icon: "refPoint" },
            { id: "ref:csys", label: "坐标系", icon: "refCsys" },
          ],
        },
        // port-part-adv: 3D Curves & Split Line flyout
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
            { id: "sketch:new3d", label: "3D 草图", icon: "sketch3d" }, // port-sketch3d
          ],
        },
        { id: "sketch:dimension", label: "智能尺寸", icon: "dimension", hint: "D / 选中圆弧后右键切换半径、直径、弧长", keywords: "smart dimension size" },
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
            { id: "sketch:threePtCenterRect", label: "3点中心矩形", icon: "threePtCenterRect" },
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
            { id: "sketch:arc3pt", label: "3点圆弧", icon: "arc3pt" },
          ],
        },
        {
          id: "sketch:slot",
          label: "直槽口",
          icon: "slot",
          keywords: "slot straight arc",
          flyout: [
            { id: "sketch:slot", label: "直槽口", icon: "slot" },
            { id: "sketch:slotCenter", label: "中心点直槽口", icon: "slotCenter" },
            { id: "sketch:slotArc", label: "三点圆弧槽口", icon: "slotArc" },
            { id: "sketch:slotCenterArc", label: "中心点圆弧槽口", icon: "slotCenterArc" }, // port-sketch3d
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
                { id: "sketch:partialEllipse", label: "部分椭圆", icon: "partialEllipse" }, // port-sketch3d
                { id: "sketch:parabola", label: "抛物线", icon: "parabola" }, // port-sketch3d
                { id: "sketch:conic", label: "圆锥曲线 (Rho)", icon: "conic" }, // port-sketch3d
              ],
            },
          ],
        },
        {
          stack: [
            { id: "sketch:spline", label: "样条曲线", icon: "spline", size: "small" },
            { id: "sketch:point", label: "点", icon: "point", size: "small" },
            { id: "sketch:text", label: "草图文字", icon: "note", size: "small", keywords: "sketch text font 3d" }, // port-sketch3d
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
            { id: "sketch:split", label: "分割实体", icon: "sketchSplit" }, // port-sketch3d
          ],
        },
        {
          stack: [
            { id: "sketch:extend", label: "延伸实体", icon: "extend", size: "small", disabled: true, reason: "延伸正在接入内核" },
            { id: "sketch:offset", label: "等距实体", icon: "offset", size: "small", disabled: true, reason: "等距正在接入内核" },
            { id: "sketch:transform", label: "移动/复制/旋转/缩放", icon: "move", size: "small", keywords: "move copy rotate scale" }, // port-sketch3d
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
              keywords: "mirror sketch entities",
              flyout: [
                { id: "sketch:mirror", label: "镜像实体", icon: "mirror" },
                { id: "sketch:dynamicMirror", label: "动态镜像实体", icon: "dynamicMirror" }, // port-sketch3d
              ],
            },
            {
              id: "sketch:linearPattern",
              label: "线性草图阵列",
              icon: "pattern",
              size: "small",
              keywords: "linear circular sketch pattern",
              flyout: [
                { id: "sketch:linearPattern", label: "线性草图阵列", icon: "pattern" }, // port-sketch3d
                { id: "sketch:circularPattern", label: "圆周草图阵列", icon: "circularPattern" }, // port-sketch3d
              ],
            },
          ],
        },
        {
          stack: [
            { id: "sketch:fillet", label: "绘制圆角", icon: "sketchFillet", size: "small" },
            { id: "sketch:chamfer", label: "绘制倒角", icon: "sketchChamfer", size: "small" },
            { id: "sketch:block", label: "草图块", icon: "bodies", size: "small", keywords: "block make insert explode" }, // port-sketch3d
          ],
        },
        {
          stack: [
            { id: "sketch:construction", label: "构造几何线", icon: "construction", size: "small" },
            { id: "sketch:checkProfile", label: "检查草图", icon: "check", size: "small", keywords: "闭合 自交 轮廓 端点 profile" },
            { id: "sketch:fullyDefine", label: "完全定义草图", icon: "relations", size: "small", keywords: "fully define sketch relations dimensions" }, // port-sketch3d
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
        // port-part-adv: Material Library, Draft Analysis, Zebra Stripes, Curvature Shading
        { id: "evaluate:material", label: "材质与渲染", icon: "material", keywords: "编辑材料 金属 塑料 玻璃 material library steel aluminum density glass plastic" },
        { id: "evaluate:draftAnalysis", label: "拔模分析", icon: "draftAnalysis", keywords: "draft analysis angle pull" },
        {
          stack: [
            { id: "evaluate:zebra", label: "斑马条纹", icon: "zebra", size: "small", keywords: "zebra stripes reflection" },
            { id: "evaluate:curvature", label: "曲率", icon: "curvature", size: "small", keywords: "curvature shading surface" },
          ],
        },
      ],
    },
    {
      id: "eg-export",
      label: "导出与切片",
      items: [
        { id: "export:glb", label: "导出 GLB (.glb)", icon: "export", keywords: "glb gltf pbr 3d mesh export" },
        {
          id: "export:slicer",
          label: "发送到切片软件 (3MF/STL)",
          icon: "export",
          keywords: "slicer bambu orca prusa 3mf stl 3d print 切片",
          flyout: [
            { id: "export:slicer-3mf", label: "发送 3MF 到切片软件", icon: "export" },
            { id: "export:slicer-stl", label: "发送 STL 到切片软件", icon: "export" },
          ],
        },
      ],
    },
  ],
  dimxpert: [
    {
      id: "dg-mbd",
      label: "DimXpert / MBD",
      items: [
        { id: "dimxpert:size", label: "尺寸", icon: "dimension", keywords:"三维公差 PMI size" },
        { id: "dimxpert:auto", label: "自动尺寸方案", icon: "dimxpert", keywords:"MBD 外形尺寸 孔径 孔距" },
        { stack:[
          {id:"dimxpert:manager",label:"管理尺寸",icon:"properties",size:"small"},
          {id:"vis:dimensions",label:"显示尺寸",icon:"dimension",size:"small"},
          {id:"dimxpert:csv",label:"检验表 CSV",icon:"export",size:"small"},
        ] },
      ],
    },
  ],
  sheetMetal: [
    { id: "sheet-base", label: "钣金", items: [
      { id: "feature:sheet", label: "钣金基体", icon: "sheetBase", keywords: "sheet metal base flange 折弯" },
      { id: "sheet:edit", label: "编辑折弯", icon: "properties", keywords: "bend k factor" },
    ] },
    {id:"sheet-form",label:"成形",items:[
      {id:"sheet:form:flange",label:"边线法兰",icon:"edgeFlange",keywords:"edge flange"},
      {id:"sheet:form:miter",label:"斜接法兰",icon:"miterFlange",keywords:"miter flange"},
      {stack:[
        {id:"sheet:form:hem",label:"卷边",icon:"hem",keywords:"hem 开口褶边"},
        {id:"sheet:form:curl",label:"圆卷边",icon:"curl",keywords:"curl rolled hem 圆形褶边"},
      ]},
      {stack:[
        {id:"sheet:form:bend",label:"板内折弯",icon:"sheetBase",keywords:"sketched bend"},
        {id:"sheet:form:jog",label:"转折",icon:"jog",keywords:"jog 偏移"},
      ]},
      {stack:[
        {id:"sheet:form:closedCorner",label:"闭合角",icon:"closedCorner",keywords:"closed corner"},
        {id:"sheet:form:rip",label:"撕裂",icon:"rip",keywords:"rip"},
      ]},
    ]},
    { id: "sheet-output", label: "展开与交付", items: [
      { id: "sheet:unfold", label: "展开/折叠", icon: "unfold", keywords: "flatten unfold fold 切换 展平" },
      { id: "sheet:flat", label: "展开图", icon: "flat", keywords: "flat pattern 折弯余量" },
      { id: "export:flat-dxf", label: "导出展开 DXF", icon: "save", keywords: "dxf blank 展开轮廓" },
      { id: "export:bend-csv", label: "折弯表 CSV", icon: "bomTable", keywords: "导出 bend allowance deduction 折弯扣除" },
      { id: "evaluate:exact", label: "精确几何", icon: "measure", keywords: "occt" },
    ] },
  ],
  plastics: PLASTIC_COMMANDS,
  weldments: WELDMENT_COMMAND_GROUPS, // port-weldments
  surfaces: [
    {
      id: "sfg-surf",
      label: "曲面特征",
      items: [
        { id: "surface:extrude", label: "拉伸曲面", icon: "surfaceExtrude", keywords: "surface extrude 开口 曲线" },
        { id: "surface:loft", label: "放样曲面", icon: "surfaceLoft", keywords: "surface loft 直纹 截面" },
        { id: "surface:boundary", label: "边界曲面", icon: "surfaceBoundary", keywords: "surface boundary Coons 四边" },
        { id: "surface:network", label: "曲线网曲面", icon: "surfaceNetwork", keywords: "曲面 插值 点阵 Gordon network UV 样条" },
        { id: "surface:fill", label: "填充曲面", icon: "surfaceFill", keywords: "surface fill 闭合 平面" },
        { id: "surface:nurbs", label: "NURBS 曲面", icon: "surfaceNurbs", keywords: "surface NURBS 控制网 控制点 节点 权重 自由曲面" },
        { id: "surface:blend", label: "混接曲面", icon: "surfaceBlend", keywords: "surface blend 曲率 连续 曲面边界 强度 G0 G1 G2" },
      ],
    },
    {
      id: "sfg-edit",
      label: "曲面处理",
      items: [
        { id: "surface:knit", label: "缝合曲面", icon: "surfaceKnit", keywords: "surface knit sew stitch 合并" },
        { id: "surface:extend", label: "延伸曲面", icon: "surfaceExtrude", keywords: "extend 延长 外推" },
        { id: "surface:offset", label: "等距曲面", icon: "surfaceLoft", keywords: "offset 法向 偏移" },
        { id: "surface:untrim", label: "解除剪裁", icon: "surfaceTrim", keywords: "untrim 还原" },
        { id: "surface:trim", label: "剪裁曲面", icon: "surfaceTrim", keywords: "surface trim 分割 平面" },
        { id: "surface:thicken", label: "加厚", icon: "thicken", keywords: "thicken 曲面 实体 壁厚" },
      ],
    },
  ],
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
            { get id() { return "view:" + sideView(); }, get label() { return sideLabel(); }, icon: "plane", size: "small", hint: "Ctrl+4" },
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
  transmission:TRANSMISSION_COMMANDS,
  assembly: [
    {
      id: "ag-comp",
      label: "零部件",
      items: [
        { id: "asm:insert", label: "插入零部件", icon: "insertComp", keywords: "insert component part subassembly" },
        // port-assembly-ext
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
            // port-assembly-ext
            { id: "asm:drivenPattern", label: "特征驱动零部件阵列", icon: "pattern" },
          ],
        },
        // port-assembly-ext
        {
          stack: [
            { id: "asm:mirror", label: "镜像零部件", icon: "mirror", size: "small", keywords: "mirror component opposite hand" },
            { id: "asm:replace", label: "替换零部件", icon: "rebuild", size: "small", keywords: "replace component" },
            { id: "asm:copyWithMates", label: "随配合复制", icon: "mate", size: "small", keywords: "copy with mates" },
          ],
        },
      ],
    },
    // port-assembly-ext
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
        // port-assembly-ext
        {
          stack: [
            { id: "asm:clearance", label: "间隙验证", icon: "measure", size: "small", keywords: "clearance verification gap" },
            { id: "asm:holeAlignment", label: "孔对齐检查", icon: "hole", size: "small", keywords: "hole alignment concentricity" },
          ],
        },
        { id: "asm:makeDrawing", label: "生成工程图", icon: "drawingDoc", keywords: "make drawing from assembly" },
        {
          stack: [
            { id: "export:glb", label: "导出 GLB (.glb)", icon: "export", size: "small", keywords: "glb gltf assembly export" },
            { id: "export:urdf", label: "导出 URDF (.urdf)", icon: "export", size: "small", keywords: "urdf ros robot assembly export" },
            { id: "export:slicer", label: "发送到切片软件 (3MF/STL)", icon: "export", size: "small", keywords: "slicer bambu orca prusa 3mf stl 切片" },
          ],
        },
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
        { id: "drw:auxiliary", label: "辅助视图", icon: "projectedView", keywords: "auxiliary view angled edge 辅助视图" }, // port-drawing-ext
        {
          id: "drw:section",
          label: "剖面视图",
          icon: "section",
          keywords: "section view cut offset half aligned 阶梯 半剖 旋转剖视",
          flyout: [ // port-drawing-ext
            { id: "drw:section", label: "直线剖面视图", icon: "section" },
            { id: "drw:sectionOffset", label: "阶梯剖视图", icon: "section" },
            { id: "drw:sectionHalf", label: "半剖视图", icon: "section" },
            { id: "drw:sectionAligned", label: "旋转剖视图", icon: "section" },
          ],
        },
        { id: "drw:detail", label: "局部视图", icon: "zoomArea", keywords: "detail view zoom" },
      ],
    },
    { // port-drawing-ext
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
      label: "尺寸",
      items: [
        { id: "drw:dimension", label: "智能尺寸", icon: "dimension", keywords: "smart dimension 2d" },
        { id: "drw:modelItems",label: "模型项目",icon:"dimxpert",keywords:"导入三维尺寸 Model Items PMI 公差" },
        { id: "drw:importModelItems", label: "导入草图尺寸", icon: "dimension", keywords: "model items import sketch feature 导入草图尺寸" }, // port-drawing-ext
        { id: "drw:ordinateDim", label: "坐标尺寸", icon: "dimension", keywords: "ordinate dimension chain 坐标尺寸" }, // port-drawing-ext
        { id: "drw:chamferDim", label: "倒角尺寸", icon: "chamfer", keywords: "chamfer dimension C2 45 倒角尺寸" }, // port-drawing-ext
        { id: "drw:holeCallout", label: "孔标注", icon: "holeCallout", keywords: "hole callout thru counterbore countersink 孔标注" }, // port-drawing-ext
        { id: "drw:areaHatch", label: "区域剖面线", icon: "section", keywords: "area hatch fill solid steel aluminum crosshatch 区域剖面线" }, // port-drawing-ext
      ],
    },
    {
      id: "ann-gdt",
      label: "基准与公差",
      items: [
        { id: "drw:datumTag", label: "基准特征符号", icon: "datumTag", keywords: "datum feature symbol 基准字母" },
        { id: "drw:geometric", label: "形位公差", icon: "geometric", keywords: "geometric tolerance GD&T 公差框 位置度" },
        { id: "drw:surfaceFinish", label: "表面粗糙度", icon: "surfaceFinish", keywords: "surface finish roughness Ra Rz Rq Rt 纹理 加工余量" },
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
      label: "中心与表格",
      items: [
        { id: "drw:centermark", label: "中心符号线", icon: "centermark", keywords: "centermark circle" },
        { id: "drw:centerline", label: "中心线", icon: "centerline", keywords: "centerline auto symmetry 中心线" }, // port-drawing-ext
        { id: "drw:weld", label: "焊接符号", icon: "weld", keywords: "weld symbol fillet groove 焊接符号" }, // port-drawing-ext
        { id: "drw:bom", label: "材料明细表", icon: "bomTable", keywords: "bom bill of materials table" },
        { id: "drw:holeTable", label: "孔表", icon: "holeTable", keywords: "hole table datum coordinates 孔表" }, // port-drawing-ext
        { id: "drw:revisionTable", label: "修订表", icon: "revisionTable", keywords: "revision table rev history 修订表" }, // port-drawing-ext
        { id: "drw:cutListTable", label: "焊件切割清单", icon: "cutListTable", keywords: "weldment cut list table 焊件 切割清单" }, // port-weldments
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
  sheetMetal: flattenTab("sheetMetal"),
  plastics: flattenTab("plastics"),
  weldments: flattenTab("weldments"), // port-weldments
  surfaces: flattenTab("surfaces"),
  view: flattenTab("view"),
  render: flattenTab("render"),
  assembly: flattenTab("assembly"),
  transmission: flattenTab("transmission"),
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

function commandTabs(type:string|undefined):Tab[] {
  return type==="assembly" ? ["assembly","transmission","evaluate","view","render"]
    : type==="drawing" ? ["drawingLayout","annotation","sheetFormat"]
    : ["features","sketch","sheetMetal","weldments","plastics","evaluate","dimxpert","surfaces","view","render"];
}

function allSearchableCommands(tabs:Tab[]): { tab: Tab; spec: CommandSpec }[] {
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
  tabs.forEach((t) => {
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
  if(nativeCanvas) nativeToolbar([],()=>{});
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
      if (t.closest(".sw-popover, .orient-cube polygon, .menubar, .cmd-flyout-trigger, .htool, .cmd-search-wrap, .stat-unit-wrap")) return;
      hideAllPopups();
      const sr = document.querySelector<HTMLElement>("#cmd-search-results");
      if (sr) sr.hidden = true;
      const up = document.querySelector<HTMLElement>("#unit-popup");
      if (up) up.hidden = true;
    },
    true,
  );
}

export function mountPopup(el: HTMLElement, x: number, y: number, margin = 8, onDismiss?: () => void): HTMLElement {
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
      { id: "findReferences", label: "查找参考…", icon: "folder" },
      { id: "openAssemblyWithReferences", label: "打开 SOLIDWORKS 装配体并定位引用…", icon: "assemblyDoc" },
      { id: "openSolidWorksHistory", label: "重建 SOLIDWORKS 零件特征或装配配合…", icon: "open" },
      { id: "inferFeatures", label: "从缓存网格推断特征…", icon: "rebuild" },
      { id: "openStepAssembly", label: "按装配体打开 STEP…", icon: "assemblyDoc" },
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
      { id: "export:brep", label: "导出 OCCT B-Rep (.brep)…", icon: "export" },
      { id: "export:fcstd", label: "导出 FreeCAD 零件 (.FCStd)…", icon: "export" },
      { id: "export:f3d", label: "导出 Autodesk Fusion (.f3d，需加载项)…", icon: "export" },
      { id: "export:solidworks", label: "导出 SOLIDWORKS 文件（实验性）…", icon: "export" },
      { id: "export:step", label: "导出网格 STEP (AP214)…", icon: "export" },
      { id: "export:obj", label: "导出 OBJ…", icon: "export" },
      { id: "export:3mf", label: "导出 3MF…", icon: "export" },
      { id: "export:glb", label: "导出 GLB (.glb)…", icon: "export" },
      { id: "export:urdf", label: "导出 URDF (.urdf)…", icon: "export" },
      { id: "export:mjcf", label: "导出 MuJoCo (.xml)…", icon: "export" },
      { id: "export:sdf", label: "导出 Gazebo (.sdf)…", icon: "export" },
      { id: "export:usda", label: "导出 OpenUSD 物理代理 (.usda)…", icon: "export" },
      { id: "export:slicer", label: "发送到切片软件 (3MF/STL)…", icon: "export" },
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
      { id: "repairReference", label: "修复拓扑引用…", icon: "rebuild" },
      { id: "requireExact", label: "仅允许精确重建", icon: "rebuild" },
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
      { id: "view:perspective", label: "透视图" },
      { id: "view:filters", label: "选择过滤器", shortcut: "F5" },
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
      { id: "feature:pipe", label: "凸台/基体 → 圆形扫描", icon: "pipe" },
      { id: "feature:loft", label: "凸台/基体 → 放样", icon: "loft" },
      { separator: true },
      { id: "feature:extrudeCut", label: "切除 → 拉伸切除", icon: "extrudeCut" },
      { id: "feature:revolveCut", label: "切除 → 旋转切除", icon: "revolveCut" },
      { id: "feature:pipeCut", label: "切除 → 圆形扫描切除", icon: "pipeCut" },
      { id: "feature:loftCut", label: "切除 → 放样切除", icon: "loftCut" },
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
      { separator: true },
      { id: "app:settings", label: "设置…", icon: "settings", shortcut: "Ctrl+," },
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
const exactExports = new Set(["step-exact", "iges", "brep", "fcstd", "sldprt", "sldasm", "f3d"]);
function exactUnavailable(s: SnapshotEx, partOnly = false): string {
  if (s.docType === "assembly" && partOnly) return "装配体精确交换请选择 STEP";
  if (s.docType !== "part" && s.docType !== "assembly") return "请切换至零件或装配体文档";
  if (!s.exactAvailable) return "此安装未包含 OCCT 精确几何组件";
  if (s.docType === "assembly") {
    return s.assembly?.components.some(c => !c.suppressed) ? "" : "请插入或解除压缩至少一个零件";
  }
  if (s.sketch) return "请先结束草图编辑";
  if (!s.bodies.length && !s.surfaces?.length) return "当前零件尚无实体或曲面";
  return "";
}

export function renderTopBar(state: TopBarState, onCommand: (cmd: string) => void, options:()=>UIOptions) {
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
    badge.textContent = t(
      docType === "drawing"
        ? "工程图"
        : docType === "assembly"
          ? "装配体"
          : state.snapshot.sketch
            ? "草图"
            : "零件");
  }
  const docName = document.querySelector<HTMLElement>("#doc-name");
  if (docName) docName.textContent = displayTitle(state.snapshot.title) || (docType === "assembly" ? "装配体1" : docType === "drawing" ? "工程图1" : "*零件");
  const dirty = document.querySelector<HTMLElement>("#doc-dirty");
  if (dirty) dirty.hidden = !state.snapshot.dirty || state.snapshot.title === "*零件";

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
    undoBtn.title = state.snapshot.undoLabel ? `${t("撤销")} ${t(state.snapshot.undoLabel)} (Ctrl+Z)` : t("撤销 (Ctrl+Z)");
  }
  const redoBtn = setBtnIcon("#tb-redo", "redo");
  if (redoBtn) {
    redoBtn.disabled = !state.snapshot.canRedo;
    redoBtn.title = state.snapshot.redoLabel ? `${t("重做")} ${t(state.snapshot.redoLabel)} (Ctrl+Shift+Z)` : t("重做 (Ctrl+Shift+Z)");
  }
  const rebuildBtn = setBtnIcon("#tb-rebuild", "rebuild");
  if (rebuildBtn) rebuildBtn.classList.toggle("needs-rebuild", !!state.needsRebuild);
  setBtnIcon("#tb-export", "export");
  setBtnIcon("#tb-settings", "settings");

  if (topbarInitialized) {
    document.querySelectorAll("#menubar > button").forEach((button, i) => {
      const menu = MENUBAR_MENUS[i];
      if (menu && button.textContent !== t(menu.label)) button.textContent = t(menu.label);
    });
    return;
  }
  topbarInitialized = true;

  const menubar = document.querySelector<HTMLElement>("#menubar");
  if (menubar) {
    menubar.replaceChildren();
    const openMenu = (m: (typeof MENUBAR_MENUS)[number], btn: HTMLButtonElement) => {
      hideAllPopups();
      btn.classList.add("open");
      const r = btn.getBoundingClientRect();
      const items = m.items.filter(it => !gbViewsEnabled() || it.id !== "view:left").map((it) => {
        if (it.id === "repairReference") {
          const s = latestTopBar.snapshot;
          const reason = s.docType !== "part" ? "仅适用于零件" : s.sketch || s.sketch3d ? "请先完成草图" : "";
          return {...it, disabled: !!reason, reason};
        }
        if (it.id === "requireExact") {
          const s = latestTopBar.snapshot;
          const required = !!s.kernel?.required;
          const reason = s.docType !== "part" ? "仅适用于零件" :
            s.sketch || s.sketch3d ? "请先完成草图" : !s.exactAvailable && !required ? "需要安装 OCCT 组件" : "";
          return {...it, checked: required, disabled: !!reason, reason};
        }
        if (it.id === "view:perspective") return { ...it, checked:viewControls().perspective,
          disabled:latestTopBar.snapshot.docType === "drawing", reason:"透视图适用于零件与装配体" };
        if (it.id === "view:right") return { ...it, id: "view:" + sideView(), label: sideLabel() };
        if (it.id === "findReferences" && !latestTopBar.snapshot.assembly && !latestTopBar.snapshot.drawing) {
          return { ...it, disabled: true, reason: "仅适用于装配体和工程图" };
        }
        if (it.id === "inferFeatures") {
          const { assembly, exactAvailable, exactReadiness } = latestTopBar.snapshot;
          if (!assembly || !exactAvailable || !(exactReadiness?.meshOnlyCount || assembly.components.some(c=>c.solidWorks?.inferred) || assembly.leaves?.some(c=>c.solidWorks?.inferred))) {
            return {...it,disabled:true,reason:"需要含缓存网格的装配体和 OCCT"};
          }
        }
        if ((it.id === "openSolidWorksHistory" || it.id === "openAssemblyWithReferences") && !latestTopBar.snapshot.localSolidWorks) {
          return { ...it, disabled: true, reason: "需要本地 SLDPRT 读取器及 OCCT 组件" };
        }
        if (it.id === "openStepAssembly" && !latestTopBar.snapshot.exactAvailable) {
          return { ...it, disabled: true, reason: "此安装未包含 OCCT 精确几何组件" };
        }
        if (it.id === "export:solidworks") {
          const s = latestTopBar.snapshot;
          const reason = s.docType === "drawing" ? "" : !s.localSolidWorks ? "需要本地 SLDPRT 读取器及 OCCT 组件" : exactUnavailable(s);
          return { ...it, disabled: !!reason, reason };
        }
        if (it.id?.startsWith("export:") && exactExports.has(it.id.slice(7))) {
          if (it.id === "export:f3d" && !/^(Win|Mac)/i.test(navigator.platform))
            return { ...it, disabled: true, reason: "需要 macOS 或 Windows 上的 Autodesk Fusion，可改用精确 STEP" };
          const reason = exactUnavailable(latestTopBar.snapshot, it.id !== "export:step-exact" && it.id !== "export:sldasm");
          if (reason) return { ...it, disabled: true, reason };
          const r = latestTopBar.snapshot.exactReadiness;
          if (r && r.meshOnlyCount > 0) {
            return {
              ...it,
              label: `${it.label} (含 ${r.meshOnlyCount} 个仅网格特征)`,
              reason: r.warning || "包含仅网格特征，点击查看受限详情与替代导出方式",
            };
          }
          if (r && latestTopBar.snapshot.docType === "assembly" && r.hasOpenSurface && it.id !== "export:sldasm") {
            return {
              ...it,
              label: `${it.label} (含开放曲面)`,
              reason: r.warning || "装配体包含开放曲面，仅支持封闭实体",
            };
          }
          return it;
        }
        if (it.id === "export:step") {
          const r = latestTopBar.snapshot.exactReadiness;
          if (r && r.meshOnlyCount > 0) {
            return {
              ...it,
              label: `${it.label} (网格近似)`,
              reason: "当前模型包含仅网格特征，将以 AP214 三角网格导出",
            };
          }
          return it;
        }
        if (["export:urdf","export:mjcf","export:sdf","export:usda"].includes(it.id ?? "")) {
          if (latestTopBar.snapshot.docType !== "assembly") {
            return { ...it, disabled: true, reason: "URDF 导出仅适用于装配体文档" };
          }
          const hasComp = latestTopBar.snapshot.assembly?.components.some((c) => !c.suppressed);
          if (!hasComp) {
            return { ...it, disabled: true, reason: "请插入或解除压缩至少一个零件" };
          }
          return it;
        }
        if ((it.id === "export:glb" || it.id === "export:slicer") && latestTopBar.snapshot.docType === "drawing") {
          return { ...it, disabled: true, reason: "请切换至零件或装配体文档" };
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
      btn.textContent = t(m.label);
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

  for (const b of document.querySelectorAll<HTMLButtonElement>("#qat [data-command], .tb-right [data-command]")) {
    b.addEventListener("click", () => {
      if (!b.disabled && b.dataset.command) onCommand(b.dataset.command);
    });
  }

  bindCommandSearch(onCommand,options);
}

function bindCommandSearch(onCommand: (cmd: string) => void, options:()=>UIOptions) {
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
    const ui=options();
    // A command name must win over a keyword in an earlier tab, even
    // when disabled. Enter must not silently execute a different command.
    const rank=({spec}: {spec:CommandSpec})=>{
      const label=t(spec.label).toLowerCase(), id=spec.id.toLowerCase();
      if (label===q || id===q) return 0;
      if (label.startsWith(q)) return 1;
      if (label.includes(q)) return 2;
      if (id.includes(q)) return 3;
      return (spec.label+" "+(spec.keywords??"")+" "+(spec.hint??"")).toLowerCase().includes(q)?4:5;
    };
    matches = allSearchableCommands(commandTabs(ui.snapshot.docType))
      .map(item=>({...item,rank:rank(item)})).filter(item=>item.rank<5)
      .sort((a,b)=>a.rank-b.rank)
      .slice(0,12)
      .map(({tab,spec})=>({tab,spec:{...spec,...resolveCommandDisabled(spec,ui)}}));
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
      if (m.spec.disabled) {
        row.title=m.spec.reason||"当前不可用";
        row.setAttribute("aria-disabled","true");
      }
      row.className = `csr-item ${i === activeIdx ? "active" : ""} ${m.spec.disabled ? "disabled" : ""}`;
      row.innerHTML = `${icon(m.spec.icon)}<span>${escapeHTML(t(m.spec.label))}</span>${m.spec.hint ? `<span class="csr-key">${escapeHTML(t(m.spec.hint))}</span>` : ""}<span class="csr-cat">${t(TAB_LABELS[m.tab])}</span>`;
      if (m.spec.disabled && i===activeIdx) {
        const reason=document.createElement("span");
        reason.className="csr-reason";
        reason.textContent=row.title;
        row.appendChild(reason);
      }
      row.addEventListener("pointerdown", (e) => {
        e.preventDefault();
        if (m.spec.disabled || resolveCommandDisabled(m.spec,options()).disabled) return;
        results.hidden = true;
        input.value = "";
        input.blur();
        onCommand(m.spec.id);
      });
      results.appendChild(row);
    });
    results.hidden = false;
    results.children[activeIdx]?.scrollIntoView({block:"nearest"});
  };

  input.addEventListener("input", () => {
    activeIdx = 0;
    renderResults();
  });
  input.addEventListener("focus", () => {
    if (input.value.trim()) renderResults();
  });
  input.addEventListener("keydown", (e) => {
    if (e.isComposing) return;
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
      if (hit && !hit.spec.disabled && !resolveCommandDisabled(hit.spec,options()).disabled) {
        results.hidden = true;
        input.value = "";
        input.blur();
        onCommand(hit.spec.id);
      }
    } else if (e.key === "Escape") {
      e.preventDefault();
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
  const sketchOpen = docType === "part" && (!!opts.snapshot.sketch || !!opts.snapshot.sketch3d);
  const visibleTabs=commandTabs(docType);

  const preferredTab: Tab = opts.allowTabSwitchInSketch ? opts.tab : sketchOpen ? "sketch" : opts.tab;
  const activeTab: Tab = visibleTabs.includes(preferredTab) ? preferredTab : visibleTabs[0]!;

  visibleTabs.forEach((tab) => {
    const b = document.createElement("button");
    b.className = `tab ${activeTab === tab ? "active" : ""} ${sketchOpen && tab === "sketch" ? "sketch-live" : ""}`;
    b.textContent = t(TAB_LABELS[tab]);
    b.dataset.tab = tab;
    tabsRoot.appendChild(b);
  });

  const tabsStatus = document.querySelector<HTMLElement>("#tabs-status");
  if (tabsStatus) {
    if (sketchOpen && (opts.snapshot.sketch || opts.snapshot.sketch3d)) {
      const skName = opts.snapshot.sketch?.name ?? opts.snapshot.sketch3d?.name ?? "草图";
      const exitLabel = opts.snapshot.sketch3d ? "退出 3D 草图" : "退出草图";
      tabsStatus.hidden = false;
      tabsStatus.innerHTML = `<span class="sketch-live-pill">${t("正在编辑 ")}${escapeHTML(skName)} <button type="button" class="sketch-live-exit" data-command="sketch:finish">${t(exitLabel)}</button></span>`;
      tabsStatus.querySelector<HTMLElement>(".sketch-live-exit")?.addEventListener("click", () => {
        onCommand?.("sketch:finish");
      });
    } else if (docType === "assembly" && opts.snapshot.assembly && opts.snapshot.assembly.explodeFactor > 0.01) {
      const pct = Math.round(opts.snapshot.assembly.explodeFactor * 100);
      tabsStatus.hidden = false;
      tabsStatus.innerHTML = `<span class="sketch-live-pill">${t("爆炸状态")} ${pct}% <button type="button" class="sketch-live-exit" data-command="asm:toggleExplode">${t("解除爆炸")}</button></span>`;
      tabsStatus.querySelector<HTMLElement>(".sketch-live-exit")?.addEventListener("click", () => {
        onCommand?.("asm:toggleExplode");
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
        label: t("装配体检查"),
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
          const button = makeSmallCmdBtn(spec, opts);
          stackEl.appendChild(activeTab === "sketch" && spec.flyout?.length
            ? wrapCommandButton(button, spec, opts, onCommand)
            : button);
        }
        itemsEl.appendChild(stackEl);
      } else {
        itemsEl.appendChild(makeLargeCmdBtn(entry, opts, onCommand));
      }
    }

    const labelEl = document.createElement("div");
    labelEl.className = "cmd-group-label";
    labelEl.textContent = t(grp.label);
    groupEl.append(itemsEl, labelEl);
    root.appendChild(groupEl);
  }
}

export function resolveCommandDisabled(spec: CommandSpec, opts: UIOptions): { disabled: boolean; reason?: string } {
  if (spec.id.startsWith("render:")) {
    const s = opts.snapshot;
    const visible = s.assembly ? s.assembly.components.some(c=>!c.hidden&&!c.suppressed) :
      s.bodies?.some(b=>!b.hidden) || s.surfaces?.some(b=>!b.hidden);
    const reason = !nativeCanvas ? "请在桌面版原生工作区渲染" :
      s.sketch || s.sketch3d || opts.propertyPanel === "motion" ? "请先完成当前编辑" :
      !visible && spec.id === "render:start" ? "请先显示实体、曲面或零部件" : "";
    return {disabled:!!reason, reason};
  }
  if (spec.id==="asm:motion") {
    const a=opts.snapshot.assembly;
    const reason=!a || !motorChoices(a).length?"请先建立有效的机械配合并解除输入端固定":
      a.explodeFactor?"请先收拢爆炸视图":
      opts.propertyPanel && opts.propertyPanel!=="motion"?"请先完成当前操作":"";
    return {disabled:!!reason,reason};
  }
  if (opts.propertyPanel==="motion" && /^(asm:|evaluate:|edit:)/.test(spec.id)) {
    return {disabled:true,reason:"请先确定或取消运动研究"};
  }
  if(spec.id.startsWith("asm:transmission:")){
    const a=opts.snapshot.assembly;
    const reason=!a||a.components.filter(c=>!c.suppressed&&!c.patternId).length<2?"请先插入两个可用零部件":
      opts.propertyPanel?"请先完成当前操作":"";
    return {disabled:!!reason,reason};
  }
  if (opts.snapshot.docType==="part" && mechanicalConflict(opts.propertyPanel,spec.id)) {
    return {disabled:true,reason:"请先确定或取消当前操作"};
  }
  if (spec.id === "drw:datumTag" || spec.id === "drw:geometric" || spec.id === "drw:surfaceFinish") {
    const ready = opts.snapshot.drawing?.views.some(v => !["section", "detail"].includes(v.view.kind));
    return { disabled: !ready, reason: ready ? "" : "请先添加普通投影视图" };
  }
  if (spec.id.startsWith("plastic:")) {
    const s=opts.snapshot;
    const reason=s.docType!=="part"||s.sketch||s.sketch3d ? "请先退出草图并选择零件" :
      !s.bodies.length && (spec.id==="plastic:groove"||spec.id==="plastic:wall") ? "请先建立实体" : "";
    return {disabled:!!reason,reason};
  }
  if (spec.id.startsWith("weld:")) {
    const s=opts.snapshot;
    const member=s.weldment?.members?.some(m=>m.kind==="structural_member");
    const reason=s.docType!=="part" || s.sketch || s.sketch3d ? "请先退出草图并选择零件" :
      spec.id==="weld:structuralMember" ? (s.sketches.length || s.sketches3d?.length ? "" : "请先绘制二维或三维路径草图") :
      spec.id==="weld:weldmentTrim" && !member ? "请先创建结构构件" :
      spec.id==="weld:cutList" && !s.weldment?.cutList?.items?.length ? "当前零件没有焊件" :
      !s.bodies.length ? "请先建立实体" : "";
    return {disabled:!!reason,reason};
  }
  if (spec.id.startsWith("dimxpert:")) {
    const s=opts.snapshot;
    const reason=s.docType!=="part" || s.sketch ? "请先退出草图并选择零件" :
      spec.id==="dimxpert:manager" ? "" : !s.bodies.length ? "请先建立实体" :
      spec.id==="dimxpert:csv" && !s.modelDimensions?.length ? "请先创建三维尺寸" : "";
    return { disabled:!!reason,reason };
  }
  if (spec.id === "feature:pipe" || spec.id === "feature:pipeCut") {
    const s = opts.snapshot;
    const reason = s.docType !== "part" ? "请切换到零件" : spec.id === "feature:pipeCut" && !s.bodies.length ?
      "请先创建要切除的实体" : !s.sketches.length ? "请先绘制路径草图" : "";
    return { disabled:!!reason, reason };
  }
  if (spec.id === "feature:loft" || spec.id === "feature:loftCut") {
    const s=opts.snapshot;
    const reason=s.docType!=="part"?"请切换到零件":spec.id==="feature:loftCut"&&!s.bodies.length ? "请先创建要切除的实体" : s.sketches.length<2 ? "放样至少需要两个草图" : "";
    return {disabled:!!reason,reason};
  }
  if (spec.id.startsWith("surface:")) {
    const reason = surfaceUnavailable(opts.snapshot, spec.id);
    return { disabled: !!reason, reason };
  }
  if (spec.id.startsWith("sheet:form:") || ["feature:sheet","sheet:edit","sheet:flat","sheet:unfold","export:flat-dxf","export:bend-csv"].includes(spec.id)) {
    const s = opts.snapshot;
    const first = s.features?.[0];
    let reason = "";
    if (s.docType !== "part" || s.sketch) reason = "请切换至零件并退出草图";
    else if (spec.id === "feature:sheet") {
      if (first || s.bodies?.length || s.imported) reason = "钣金基体必须是第一个实体特征";
    } else if (first?.kind !== "sheet") reason = "请先创建钣金基体";
    else if (spec.id !== "sheet:edit") {
      if (first.suppressed || first.error || first.rolledBack) reason = "请先恢复钣金基体";
      else if (s.features.some(f => f.rolledBack)) reason = "请先将回退栏移到末尾";
      else if (s.features.slice(1).some(f => !f.suppressed)) reason = "请先压缩钣金基体之后的特征";
    }
    return { disabled: !!reason, reason };
  }
  if (spec.id === "sketch:convert") {
    const reason = !opts.snapshot?.sketch ? "请先编辑草图" : !opts.snapshot.bodies?.length ? "当前没有可转换的实体" : undefined;
    return { disabled: !!reason, reason };
  }
  if (spec.id === "evaluate:exact") {
    const reason = exactUnavailable(opts.snapshot);
    return { disabled: !!reason, reason };
  }
  if (spec.id === "evaluate:material" && opts.snapshot.docType !== "part") {
    return { disabled: true, reason: "请在零件文档中编辑材质" };
  }
  if (spec.id === "export:urdf") {
    if (opts.snapshot.docType !== "assembly") {
      return { disabled: true, reason: "URDF 导出仅适用于装配体文档" };
    }
    const hasComp = opts.snapshot.assembly?.components.some((c) => !c.suppressed);
    if (!hasComp) {
      return { disabled: true, reason: "请插入或解除压缩至少一个零件" };
    }
    return { disabled: false };
  }
  if (spec.id === "export:glb" || spec.id === "export:slicer" || spec.id === "export:slicer-3mf" || spec.id === "export:slicer-stl") {
    if (opts.snapshot.docType === "drawing") {
      return { disabled: true, reason: "请切换至零件或装配体文档" };
    }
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

export function isCommandActive(spec: CommandSpec, opts: UIOptions): boolean {
  if (opts.activeTool && (spec.id === `sketch:${opts.activeTool}` || spec.id === `drw:${opts.activeTool}` || spec.id === opts.activeTool)) return true;
  if (opts.propertyPanel && (spec.id === `feature:${opts.propertyPanel}` || spec.id === `asm:${opts.propertyPanel}` || spec.id === `drw:${opts.propertyPanel}` || spec.id === opts.propertyPanel)) return true;
  if (activeFlyoutVariant(spec, opts)) return true;
  if (opts.displayStyle && spec.id === `style:${opts.displayStyle}`) return true;
  if (spec.id === "sketch:new" && (!!opts.snapshot.sketch || !!opts.snapshot.sketch3d)) return true;
  if (spec.id === "asm:toggleExplode" && (opts.snapshot.assembly?.explodeFactor ?? 0) > 0.01) return true;
  if (opts.visibility && spec.id.startsWith("vis:")) {
    const k = spec.id.split(":")[1] as keyof VisibilityFlags;
    return !!opts.visibility[k];
  }
  return false;
}

// Keep the last sketch variant without keeping its active highlight.
const sketchFlyoutChoice = new Map<string,string>();

function makeLargeCmdBtn(spec: CommandSpec, opts: UIOptions, onCommand?: (id: string) => void): HTMLElement {
  const { disabled, reason } = resolveCommandDisabled(spec, opts);
  let variant = activeFlyoutVariant(spec, opts);
  if (spec.flyout && ["sketch:line","sketch:circle","sketch:arc","sketch:rect","sketch:slot"].includes(spec.id)) {
    if (variant) sketchFlyoutChoice.set(spec.id,variant.id);
    else variant = spec.flyout.find(f=>f.id===sketchFlyoutChoice.get(spec.id)) ?? null;
  }
  const active = isCommandActive(spec, opts);
  const effectiveId = variant?.id ?? spec.id;
  const effectiveIcon = variant?.icon ?? spec.icon;
  const effectiveLabel = t(
    spec.id === "sketch:new" && opts.snapshot.sketch3d
      ? "3D 草图激活"
      : spec.id === "sketch:new" && opts.snapshot.sketch
        ? "草图激活"
        : (variant?.label ?? spec.label));
  const b = document.createElement("button");
  b.className = `cmd ${active ? "active" : ""}`;
  if (disabled) b.disabled = true;
  b.dataset.command = effectiveId;
  const tip = variant ? variant.hint : spec.hint;
  b.title = disabled ? `${effectiveLabel} — ${t(reason ?? "尚未实现")}` : tip ? `${effectiveLabel} (${t(tip)})` : effectiveLabel;
  b.innerHTML = `${icon(effectiveIcon)}<span>${escapeHTML(effectiveLabel)}</span>`;
  return wrapCommandButton(b, spec, opts, onCommand);
}

function wrapCommandButton(b: HTMLButtonElement, spec: CommandSpec, opts: UIOptions, onCommand?: (id: string) => void): HTMLElement {
  const wrap = document.createElement("div");
  wrap.className = `cmd-wrap ${b.classList.contains("active") ? "active" : ""} ${b.disabled ? "disabled" : ""}`;
  wrap.appendChild(b);

  if (spec.flyout?.length) {
    const care = document.createElement("button");
    care.className = "cmd-flyout-trigger";
    care.type = "button";
    care.textContent = "▾";
    care.title = t(spec.label) + t("选项");
    care.disabled = b.disabled;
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
  const label = t(spec.label);
  b.title = disabled ? `${label} — ${t(reason ?? "尚未实现")}` : spec.hint ? `${label} (${t(spec.hint)})` : label;
  b.innerHTML = `${icon(spec.icon)}<span>${escapeHTML(label)}</span>`;
  return b;
}

// ---- Left Manager Tabs, Splitter & Auxiliary Tabs -------------------------

export interface ManagerTabHandlers {
  switchTab(panel: ManagerTab): void;
  toggleDisplayPane(): void;
}

let managerTabsInit = false;

export function renderManagerTabs(activePanel: ManagerTab, displayPaneOpen: boolean, handlers: ManagerTabHandlers) {
  if (!managerTabsInit) {
    const filter = document.querySelector(".filter-ico");
    if (filter) filter.innerHTML = icon("treeFilter");
  }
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
    managerEl.classList.remove("collapsed");
    document.documentElement.style.setProperty("--manager-w", `${Math.round(w)}px`);
  });
  const endDrag = () => {
    if (!dragging) return;
    dragging = false;
    resizerEl.classList.remove("active");
  };
  resizerEl.addEventListener("pointerup", endDrag);
  resizerEl.addEventListener("pointercancel", endDrag);
  resizerEl.addEventListener("dblclick", (e) => {
    if (e.target === collapseBtn) return;
    managerEl.classList.remove("collapsed");
    document.documentElement.style.setProperty("--manager-w", "268px");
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
  const snap = opts.snapshot;
  // A click updates selection before the second click of a double-click.
  // Keep the rows below the provenance panel at the same screen position.
  const prior = root.querySelector<HTMLDetailsElement>(".reconstruction-record");
  const keepRecordOpen = prior?.open && prior.dataset.docId === snap.docId;
  root.replaceChildren();
  const filter = opts.filter.trim().toLowerCase();
  const expanded = opts.expandedKeys ? new Set(opts.expandedKeys) : localExpanded;
  const hidden = new Set<string>([...(opts.hiddenIds ?? []), ...(snap.hiddenIds ?? [])]);
  const dpOpen = !!opts.displayPaneOpen;
  const selectedSet = new Set(opts.selectedKeys?.length ? opts.selectedKeys : opts.selected ? [opts.selected] : []);
  const isSel = (key: string, id: string) => selectedSet.has(key) || selectedSet.has(id);

  // 1. Root Part node (fixes literal "logo" bug using proper CAD SVG icon)
  const title = displayTitle(snap.title || "*零件");
  addTreeNode(root, {
    depth: 0,
    iconName: "logo",
    label: `${title} (${t("默认")})`,
    key: "part",
    selected: isSel("part", "part"),
    dpOpen,
    hiddenIds: hidden,
    expanded,
  }, opts, handlers);

  // 2. Standard SolidWorks top folders & material
  if (!filter) {
    addTreeNode(root, {
      depth: 1, iconName: "folder", label: t("注解"), key: "folder:annotations",
      selected: isSel("folder:annotations", "annotations"), dpOpen: false, hiddenIds: hidden, expanded,
    }, opts, handlers);
    addTreeNode(root, {
      depth: 1, iconName: "material", label: snap.material ? `${t("材质")} <${t(snap.material.nameZh)}>` : t("材质 <未指定>"), key: "material", // port-part-adv
      selected: isSel("material", "material"), dpOpen: false, hiddenIds: hidden, expanded,
    }, opts, handlers);
  }

  // 3. Standard Planes & Origin
  for (const plane of standardPlanes()) {
    const label = t(planeName(plane));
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

  for (const d of snap.datums ?? []) {
    if (filter && !d.name.toLowerCase().includes(filter)) continue;
    const key = d.kind + ":" + d.id;
    addTreeNode(root, {
      depth: 1, iconName: d.kind === "refFrame" ? "refCsys" : "refPoint", label: d.name, key,
      error: !!d.error, badge: d.error ? "!" : "", badgeClass: "err", tooltip: d.error,
      selected: isSel(key,d.id), dpOpen, hiddenIds: hidden, expanded,
    }, opts, handlers);
  }

  // port-part-adv: 3D Curves in FeatureManager tree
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
      depth: 1, iconName: "origin", label: t("原点"), key: "origin",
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

  if (snap.surfaces?.length && !filter) {
    const open = expanded.has("surfaces");
    addTreeNode(root, {
      depth: 1, iconName: "surfaceExtrude", label: `曲面实体(${snap.surfaces.length})`,
      key:"folder:surfaces", expandable:true, isExpanded:open,
      selected:isSel("folder:surfaces","surfaces"), dpOpen:false, hiddenIds:hidden, expanded,
    }, opts, handlers);
    if (open) for (const sheet of snap.surfaces) {
      const id = sheet.featureId!;
      const key = "surface:" + id;
      addTreeNode(root, {
        depth:2, iconName:snap.features.find(f=>f.id===id)?.kind ?? "surfaceExtrude", label:sheet.name ?? id, key,
        badge: sheet.hidden ? "隐藏" : "", badgeClass: "hidden-flag",
        selected:isSel(key,id), dpOpen, expanded,
        tooltip: `面积约 ${sheet.area.toFixed(3)} mm² · ${sheet.surface?.boundaryLoops} 个边界环`,
        hiddenIds:sheet.hidden ? new Set([...hidden,key]) : hidden,
      }, opts,handlers);
    }
  }

  if (snap.reconstruction && (!filter || "solidworks特征重建导入记录".includes(filter))) {
    const info = snap.reconstruction;
    const record = document.createElement("details");
    record.className = "reconstruction-record";
    record.dataset.docId = snap.docId;
    record.open = !!keepRecordOpen;
    const rules: Record<string, string> = { blind: "给定深度", midplane: "两侧对称", through: "贯穿",
      upToSurface: "至指定面", rootFillet: "柱根圆角", inwardShell: "单面向内抽壳", revolve: "整周旋转",
      twoDir: t("非对称双向拉伸"), partialRevolve: t("部分旋转"), thinRing: t("圆环薄壁拉伸"),
      inferredRevolve: "识别回转轮廓", inferredCrossHole: "识别横向贯穿孔" };
    const summary = document.createElement("summary");
    summary.textContent = `特征重建记录（${info.steps.length} 项）`;
    record.append(summary);
    const add = (text: string) => {
      const row = document.createElement("div");
      row.textContent = text;
      record.append(row);
    };
    add(`源实体　${info.reference.volume.toFixed(6)} mm³ · ${info.reference.faces} 面`);
    add(`重建时　${info.initial.volume.toFixed(6)} mm³ · ${info.initial.faces} 面`);
    add(`导入时双向差集为空，容差 ${info.toleranceMM} mm。此记录不随编辑更新。`);
    if (info.source.fitted) add(`源实体包含 ${info.source.fitted} 处拟合，最大采样偏差 ${info.source.deviationMM.toPrecision(3)} mm。`);
    if (info.source.sketchesRecovered) {
      add(`已还原 ${info.source.sketchesRecovered} 张草图 · ${info.source.drivingDimensions ?? 0} 个驱动尺寸` +
          (info.source.labelPositions ? ` · ${info.source.labelPositions} 处文字位置` : ""));
    }
    add(info.source.sketchStatus === "defeatured" ? "源文件已移除历史。下列草图和特征由解析面推断，编号对应源简化实体。" : "以下参数和关联含推断值，编号对应源文件特征。");
    for (const step of info.steps) {
      const name = snap.features.find(f => f.id === step.id)?.name ?? "已移除";
      add(`#${step.sourceId} ${name} · ${rules[step.rule] ?? "重建"}${step.faceSupport ? " · 面支撑" : ""}`);
    }
    root.append(record);
  }

  if (snap.imported && (!filter || snap.imported.name.toLowerCase().includes(filter))) {
    const { name, metrics, format, parasolid } = snap.imported;
    const source = parasolid ? " · Parasolid 最终实体" +
      (parasolid.configuration ? " · 配置 " + parasolid.configuration : "") +
      (parasolid.sketchesFound ? ` · 已还原草图 ${parasolid.sketchesRecovered ?? 0}/${parasolid.sketchesFound}` : "") +
      (parasolid.fitted ? " · " + parasolid.fitted + " 处拟合，采样最大偏差 " + parasolid.deviationMM.toPrecision(3) + " mm" : "") : "";
    addTreeNode(root, {
      depth: 1, iconName: "body", key: "import:base", label: name,
      badge: format.toUpperCase(),
      tooltip: `导入基体 · ${metrics.solids} 个实体 · 体积 ${metrics.volume.toFixed(4)} mm³${metrics.surfaceFaces ? " · 曲面面积 " + metrics.surfaceArea?.toFixed(4) + " mm²" : ""}${source} · 只读`,
      dpOpen, hiddenIds: hidden, expanded, selected: false,
    }, opts, handlers);
  }
  // port-weldments: Weldment Cut List folder (切割清单(N))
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
          iconName: it.kind === "end_cap" ? "endCap" : it.kind === "gusset" ? "gusset" : it.kind === "weld_bead" ? "weldBead" : "structuralMember",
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
  const capById = new Map<string, ExactFeatureCapability>();
  for (const c of snap.featureCapabilities ?? []) {
    if (c.featureId) capById.set(c.featureId, c);
  }
  for (const d of snap.featureDetails ?? []) {
    if (d.exactCapability && !capById.has(d.id)) {
      capById.set(d.id, d.exactCapability);
    }
  }
  const { children: featureChildSketchIds, consumed: consumedSketchIds } =
    groupSketches(snap.features, snap.sketches, snap.featureDetails);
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
      const cap = capById.get(f.id) ?? (f as FeatureSummaryEx).exactCapability;
      let fBadge = "";
      let fBadgeClass = "";
      let fTooltip = f.error || "";
      if (f.error) {
        fBadge = "!";
        fBadgeClass = "err";
        if (cap?.reason) fTooltip = `${f.error}\n${cap.reason}`;
      } else if (f.suppressed) {
        fBadge = cap?.tier === "mesh_only" ? "压缩 · 仅网格" : "压缩";
        fTooltip = cap?.reason || "";
      } else if (cap?.tier === "mesh_only") {
        fBadge = "仅网格";
        fBadgeClass = "mesh-only";
        fTooltip = `${cap.reason}（仅支持显示与网格导出，不支持 OCCT 精确 B-Rep 导出）`;
      } else if (cap?.tier === "exact") {
        fBadge = "B-Rep";
        fBadgeClass = "exact";
        fTooltip = `${cap.reason}（支持 OCCT 精确 STEP/IGES 导出）`;
      }
      addTreeNode(root, {
        depth: 1,
        iconName: featureIconName(f.kind, f.op),
        label: f.name,
        badge: fBadge,
        badgeClass: fBadgeClass,
        tooltip: fTooltip || undefined,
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

  // 6b. port-sketch3d: 3D Sketches in FeatureManager Design Tree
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

  // Default Rollback Bar at bottom when not rolled above a feature
  if (snap.features.length > 0 && !rollbackInserted) {
    insertRollbackBar();
  }

  if (!snap.imported && snap.features.length === 0 && snap.sketches.length === 0 && !filter) {
    const hint = document.createElement("div");
    hint.className = "pm-note";
    hint.style.padding = "8px 12px";
    hint.textContent = t("双击或右键基准面创建草图，绘制闭合轮廓后使用拉伸或旋转生成实体。");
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

export function featureIconName(kind: string, op?: string): string {
  if (isSurfaceTool(kind)) return kind;
  const adv = partAdvFeatureIcon(kind, op); // port-part-adv
  if (adv) return adv;
  const wmIco = weldmentFeatureIcon(kind); // port-weldments
  if (wmIco) return wmIco;
  if (kind==="plastic") return op==="cut"?"plasticGroove":"plasticBoss";
  if (kind === "extrude") return op === "cut" ? "extrudeCut" : "extrude";
  if (kind === "revolve") return op === "cut" ? "revolveCut" : "revolve";
  if (kind === "hole") return "hole";
  if (kind === "pattern") return "pattern";
  if (kind === "circularPattern") return "circular";
  if (kind === "pipe") return op==="cut"?"pipeCut":"pipe";
  if (kind === "sweep") return "sweep";
  if (kind === "loft") return op === "cut" ? "loftCut" : "loft";
  if (kind === "mirror") return "mirror";
  if (kind === "fillet") return "fillet";
  if (kind === "chamfer") return "chamfer";
  if (kind === "shell") return "shell";
  if (kind === "draft") return "draft";
  if (kind === "sheet") return "sheetBase";
  if (kind === "rib") return "rib";
  if (kind === "scale") return "scale";
  return "body";
}

export { planeName };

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
          ${snap.docType === "part" ? `<button class="relbtn" data-cmd="evaluate:material">材质与渲染…</button>` : ""}
          ${snap.bodies.map((b, i) => {
            const id = snap.bodyMaterials?.[b.id];
            const finish = id ? snap.materialSpecs?.[id] : snap.material;
            return `<div class="pm-note">实体 ${i + 1} · ${escapeHTML(finish?.nameZh ?? "未指定材质")}</div>`;
          }).join("") || `<div class="pm-note">暂无实体</div>`}
        </div>
      </div>
      ${snap.surfaces?.length ? `<div class="pm-group">
        <div class="pm-group-hd">曲面实体 (${snap.surfaces.length})</div>
        <div class="pm-group-body">
          ${snap.surfaces.map(s=>`<button class="relbtn" data-cmd="vis:toggle:surface:${escapeHTML(s.featureId!)}">
            ${s.hidden?"显示":"隐藏"} · ${escapeHTML(s.name ?? "曲面")}</button>`).join("")}
        </div>
      </div>` : ""}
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
  onExactStatusClick?(): void;
}

export function renderStatus(root: HTMLElement[], snap: Snapshot) {
  const mode = root[0]!, sk = root[1]!, msg = root[3]!, vol = root[4]!, plat = root[5]!;
  const docType = snap.docType || "part";

  if (docType === "assembly" && snap.assembly) {
    const asm = snap.assembly;
    mode.textContent = t("正在编辑 装配体");
    const st = asm.solverStatus;
    const label =
      st === "fully_defined"
        ? t("完全定义")
        : st === "over_defined"
          ? t("过定义")
          : st === "unsatisfied"
            ? t("无法解出 / 冲突")
            : `${t("欠定义")} (${asm.totalDof} ${t("自由度")})`;
    const cls = st === "fully_defined" ? "fully" : st === "over_defined" ? "over" : st === "unsatisfied" ? "warn" : "under";
    sk.textContent = label;
    sk.className = `stat ${cls}`;
    msg.textContent = t(snap.message) || asm.solverMessage || snap.warnings.join("；");
    msg.className = "stat grow";
    const expStr = asm.explodeFactor > 0.01 ? ` · 爆炸 ${Math.round(asm.explodeFactor * 100)}%` : "";
    const partCount = asm.components.filter(c => !(c.rigid || c.flexible) && !c.suppressed).length + (asm.leaves?.length ?? 0);
    vol.textContent = `${partCount} ${t("零件")} · ${asm.mates.length} ${t("配合")}${expStr}`;
    plat.textContent = snap.platform;
    return;
  }

  if (docType === "drawing" && snap.drawing) {
    const drw = snap.drawing;
    mode.textContent = t("正在编辑 工程图");
    sk.textContent = `${drw.name} · ${drw.paperSize} (${drw.projectionMethod === "thirdAngle" ? t("第三视角") : t("第一视角")})`;
    sk.className = "stat";
    msg.textContent = t(snap.message) || snap.warnings.join("；");
    msg.className = "stat grow";
    const scaleStr = drw.scale >= 1 ? `${Math.round(drw.scale * 10) / 10}:1` : `1:${Math.round((1 / drw.scale) * 10) / 10}`;
    vol.textContent = `${t("比例")} ${scaleStr} · ${drw.views.length} ${t("视图")}`;
    plat.textContent = snap.platform;
    return;
  }

  mode.textContent = snap.mode === "sketch" ? t("正在编辑 草图") : snap.mode === "sketch3d" ? t("正在编辑 3D 草图 (Tab 切换平面)") : t("正在编辑 零件"); // port-sketch3d
  const skEx = snap.sketch as SketchViewEx | null;
  if (snap.sketch3d) { // port-sketch3d
    const s3 = snap.sketch3d;
    const label = s3.status === "fully" ? t("完全定义") : s3.status === "under" ? `${t("欠定义")} (${s3.dof} ${t("自由度")})` : t("约束冲突");
    sk.textContent = `${s3.name} · ${label}`;
    sk.className = `stat ${s3.status}`;
  } else if (skEx) {
    const st = skEx.status ?? (skEx.solved ? (skEx.dof === 0 ? "fully" : "under") : "over");
    const label = st === "fully" ? t("完全定义") : st === "under" ? `${t("欠定义")} (${skEx.dof} ${t("自由度")})` : st === "conflict" ? t("约束冲突") : t("过定义");
    sk.textContent = `${skEx.name} · ${label}`;
    sk.className = `stat ${st}`;
  } else {
    sk.textContent = snap.sketches.length ? `${snap.sketches.length} ${t("个草图 · 未编辑")}` : t("未编辑草图");
    sk.className = "stat";
  }
  msg.textContent = t(snap.message) || snap.warnings.join("；");
  msg.className = "stat grow";
  const sheetArea = snap.surfaces?.length ? `曲面 ≈ ${snap.surfaces.reduce((sum,b) => sum + b.area,0).toFixed(2)} mm²` : "";
  const metrics = snap.kernel?.metrics;
  const solidInfo = snap.kernel?.source === "archive" && snap.imported ? `存档体积 ${snap.imported.metrics.volume.toFixed(2)} mm³` :
    snap.bodies.length ? metrics ? `${t("体积")} ${metrics.volume.toFixed(2)} mm³` :
    `${snap.kernel?.source === "retained" ? t("上次有效体积") : t("体积")} ≈ ${snap.volume.toFixed(2)} mm³` : "";
  vol.textContent = [solidInfo, sheetArea || (solidInfo && `${snap.bodies.reduce((a,b)=>a+b.triangles,0)} ${t("面片")}`)].filter(Boolean).join(" · ");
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

  let exactBtn = document.querySelector<HTMLButtonElement>("#stat-exact");
  if (!exactBtn && vol?.parentElement) {
    exactBtn = document.createElement("button");
    exactBtn.type = "button";
    exactBtn.id = "stat-exact";
    exactBtn.className = "stat stat-btn stat-exact";
    vol.parentElement.insertBefore(exactBtn, vol);
  }
  if (exactBtn) {
    const docType = state.snapshot.docType || "part";
    const r = state.snapshot.exactReadiness;
    if (docType === "drawing") {
      exactBtn.hidden = true;
    } else {
      exactBtn.hidden = false;
      const k = state.snapshot.kernel;
      if (docType === "part" && k?.source === "occt") {
        exactBtn.textContent = k.required ? t("✓ 严格 B-Rep") : "✓ OCCT B-Rep";
        exactBtn.className = "stat stat-btn stat-exact ready";
        exactBtn.title = `精确重建 ${k.steps ?? 0} 步，复用 ${k.reusedSteps ?? 0} 步。体积与精确导出使用同一份 B-Rep。` +
          (k.firstEvaluated ? `从特征 ${k.firstEvaluated} 开始计算。` : "") +
          (k.retried ? t("增量计算失败后已从头复核。") : "") +
          (k.nativeDisplay ? t("视口使用 OCCT 离散结果。") : t("视口保留带拓扑标识的预览网格。"));
      } else if (docType === "part" && k?.source === "archive") {
        exactBtn.textContent = t("存档预览");
        exactBtn.className = "stat stat-btn stat-exact neutral";
        exactBtn.title = k.reason ?? t("精确几何按需验证");
      } else if (docType === "part" && k?.source === "inspected") {
        exactBtn.textContent = t("OCCT 已测量");
        exactBtn.title = t("当前组件已验证精确体积，需更新组件以缓存 B-Rep");
        exactBtn.className = "stat stat-btn stat-exact neutral";
      } else if (docType === "part" && k?.source === "retained") {
        exactBtn.textContent = t("⚠ 上次有效模型");
        exactBtn.className = "stat stat-btn stat-exact mesh-only";
        exactBtn.title = k.reason || t("重建失败");
      } else if (r && r.meshOnlyCount > 0) {
        exactBtn.textContent = `⚠ ${r.meshOnlyCount} ${t("仅网格特征")}`;
        exactBtn.className = "stat stat-btn stat-exact mesh-only";
        exactBtn.title = readinessText(r, true);
      } else if (docType === "part" && k?.source === "mesh") {
        exactBtn.textContent = t("⚠ 网格预览");
        exactBtn.className = "stat stat-btn stat-exact mesh-only";
        exactBtn.title = k.reason || t("未获得可用的精确实体");
      } else if (docType === "assembly" && r?.hasOpenSurface) {
        exactBtn.textContent = t("⚠ 含开放曲面（装配 STEP 受限）");
        exactBtn.className = "stat stat-btn stat-exact mesh-only";
        exactBtn.title = readinessText(r, true);
      } else if (r?.ready) {
        exactBtn.textContent = state.snapshot.exactAvailable ? t("✓ OCCT B-Rep 就绪") : t("✓ B-Rep 历史就绪");
        exactBtn.className = "stat stat-btn stat-exact ready";
        exactBtn.title = readinessText(r);
      } else {
        exactBtn.textContent = t("B-Rep: 待建模");
        exactBtn.className = "stat stat-btn stat-exact neutral";
        exactBtn.title = r?.summary || t("添加特征后可检查 OCCT 精确 B-Rep 导出就绪状态");
      }
    }
  }

  if (mode && sk && msg && vol && plat) {
    renderStatus([mode, sk, rebuild ?? msg, msg, vol, plat], state.snapshot);
  }
  if (rebuild) {
    const failed = state.snapshot.kernel?.source === "retained";
    rebuild.textContent = failed ? t("⚠ 重建失败") : state.needsRebuild ? t("🚦 需要重建") : t("✓ 已重建");
    rebuild.title = state.snapshot.rebuildIssues?.map(i => `${i.name || i.id}　${i.message}${i.blockedBy ? "（依赖 " + i.blockedBy + "）" : ""}`).join("\n") || t("重建模型");
    rebuild.className = `stat stat-btn ${state.needsRebuild || failed ? "warn" : "ok"}`;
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
  exactBtn?.addEventListener("click", () => handlers.onExactStatusClick?.());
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

const collapsedGroups = new Set<string>(["pm-flyout"]);

function makeGroupBox(id: string, title: string, bodyHTML: string): HTMLElement {
  const grp = document.createElement("div");
  grp.className = "pm-group";
  const hd = document.createElement("button");
  hd.type = "button";
  hd.className = "pm-group-hd";
  const isClosed = collapsedGroups.has(id);
  hd.innerHTML = `<span>${escapeHTML(t(title))}</span><span>${isClosed ? "▸" : "▾"}</span>`;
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

export interface SketchToolOptions extends LineSettings {
  slotFixedWidth?: boolean;
  slotWidth?: number;
  polygonSides?: number;
  polygonInscribed?: boolean;
  offsetDistance?: number;
  offsetBidirectional?: boolean;
  filletRadius?: number;
  chamferDistance?: number;
  chamferSecond?: number;
  chamferEqual?: boolean;
  construction?: boolean;
}

export interface SketchPanelHandlers {
  quickSnaps?: {
    mode: QuickSnap | null; locked: boolean;
    set(mode: QuickSnap | null, locked: boolean): void;
  };
  firstCornerSide?: string | null;
  restoreCorner?(blend: string): void;
  projectionPick?: string;
  selectProjection?(id: string): void;
  rebindProjection?(id: string): void;
  detachProjection?(ids: string[]): void;
  selectRelation(id: string): void;
  deleteRelation(id: string): void;
  editDimension(id: string, value: number): void;
  restoreDimensionLabels?(id: string): void;
  relation(kind: string): void;
  finish(): void;
  cancel(): void;
  setTool(tool: string): void;
  selectedIds?: string[];
  selectedPoints?: { entity: string; point: number }[];
  modelRelationChoices?: ReturnType<typeof relationChoicesForSelection>;
  selectedModelLabel?: string;
  hoverConstraint?(id: string | null): void;
  toggleConstruction?(ids: string[]): void;
  diagnose?(id?: string): void;
  updateEntityPoints?(id: string, pts: Vec2[], radius: number): void;
  openInlineDimension?(id: string, value: number): void;
  toolOptions?: SketchToolOptions;
  updateToolOptions?(patch: Partial<SketchToolOptions>): void;
  activeTool?: string;
  units?: UnitSystem;
}

export function renderSketchMirrorPanel(host: HTMLElement, mirror: {
  count: number; axisId: string; pick: "sources" | "axis"; busy: boolean; canConfirm: boolean;
}, actions: { mirrorSources(): void; mirrorAxis(): void; mirrorConfirm(): void; mirrorCancel(): void }) {
  const panel = document.createElement("div");
  panel.className = "property";
  panel.innerHTML = `
    <div class="pm-head"><div class="pm-title-row">
      <strong>${icon("mirror")} 镜像实体</strong>
      <div class="pm-actions">
        <button type="button" class="iconbtn ok" data-mirror="confirm" title="确定镜像" aria-label="确定镜像">✓</button>
        <button type="button" class="iconbtn cancel" data-mirror="cancel" title="取消镜像" aria-label="取消镜像">✕</button>
      </div>
    </div></div>
    <div class="pm-body">
      <div class="pm-seg" role="group" aria-label="拾取目标">
        <button type="button" data-mirror="sources">待镜像实体 (${mirror.count})</button>
        <button type="button" data-mirror="axis">镜像轴${mirror.axisId ? " (已选)" : ""}</button>
      </div>
      <p class="pm-note" role="status">${mirror.busy ? "正在镜像…" : mirror.pick === "axis"
        ? "在视口中选择一条直线或中心线作为镜像轴。"
        : "在视口中单击图元以添加或移除，支持选择多个图元。"}</p>
    </div>`;
  const bind = (id: string, action: () => void, disabled: boolean) => {
    const button = panel.querySelector<HTMLButtonElement>(`[data-mirror="${id}"]`)!;
    button.disabled = disabled;
    button.onclick = action;
    if (id === "sources" || id === "axis") {
      button.classList.toggle("on", id === mirror.pick);
      button.setAttribute("aria-pressed", String(id === mirror.pick));
    }
  };
  bind("sources", actions.mirrorSources, mirror.busy);
  bind("axis", actions.mirrorAxis, mirror.busy);
  bind("confirm", actions.mirrorConfirm, !mirror.canConfirm);
  bind("cancel", actions.mirrorCancel, mirror.busy);
  host.replaceChildren(panel);
}

export function syncQuickSnapControls(mode: QuickSnap | null, locked: boolean, container: ParentNode = document) {
  const details = container.querySelector<HTMLDetailsElement>(".sk-quick-snaps");
  if (!details) return;
  const badge = details.querySelector<HTMLElement>("summary span")!;
  badge.textContent = mode ? quickSnapNames[mode] + (locked ? " · 连续" : " · 单次") : "自动";
  for (const button of details.querySelectorAll<HTMLButtonElement>("button")) {
    const active = button.dataset.snap === mode;
    button.setAttribute("aria-pressed",String(active));
    button.classList.toggle("locked",active && locked);
  }
}

function makeQuickSnaps(snaps: NonNullable<SketchPanelHandlers["quickSnaps"]>) {
  const details = document.createElement("details");
  details.className = "sk-quick-snaps";
  details.open = !!snaps.mode;
  details.innerHTML = `<summary>${t("快速捕捉")} <span></span></summary><div role="toolbar" aria-label="${t("快速捕捉")}"></div>
    <p class="pm-note">${t("单击仅用于当前图元，双击连续使用。再次单击取消。")}</p>`;
  const toolbar = details.querySelector("div")!;
  for (const id of Object.keys(quickSnapNames) as QuickSnap[]) {
    const button = document.createElement("button");
    button.type = "button";
    button.dataset.snap = id;
    button.textContent = t(quickSnapNames[id]);
    button.addEventListener("click", e => {
      const toggleOff = button.getAttribute("aria-pressed") === "true" && e.detail < 2;
      snaps.set(toggleOff ? null : id,e.detail >= 2);
    });
    toolbar.appendChild(button);
  }
  return details;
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
  const selCount = selectedIds.length + selectedPts.length + (handlers.selectedModelLabel ? 1 : 0);
  const entities = entitiesOf(sk);
  const entitySelection = new Set(selectedIds);
  const selectedEntities = entities.filter(e => entitySelection.has(e.id));
  const relations = handlers.modelRelationChoices ?? relationChoicesForSelection(sk, selectedIds, selectedPts);
  const constraints = constraintsOf(sk);
  const dims = constraints.filter(isSketchDimension);
  const nonDimConstraints = constraints.filter(c => !isSketchDimension(c));

  const wrap = document.createElement("div");
  wrap.className = "property";
  const sourceLabels = sk.solidWorks?.labelPositions;
  const positioned = dims.filter(d => d.sourceDimension && sourceLabels && Object.hasOwn(sourceLabels, d.sourceDimension));
  const displaced = positioned.filter(d => {
    const p = sourceLabels![d.sourceDimension!]!;
    return !d.pos || d.pos.x !== p.x || d.pos.y !== p.y || (!d.labelPlaced && p.x === 0 && p.y === 0);
  });
  const references = sk.solidWorks?.referenceIds ?? [];
  const linked = entities.filter(e => references.includes(e.id) && e.projection).length;
  const fixed = entities.filter(e => references.includes(e.id) && !e.projection &&
    constraints.some(c => c.kind === "fixed" && c.refs?.length === 1 && c.refs[0] === e.id)).length;
  const removed = references.filter(id => !entities.some(e => e.id === id)).length;
  const sketchOwner = sk.solidWorks && _snap.features?.find(f => f.sketchId === sk.id);
  const st = skEx.status ?? (skEx.solved ? (skEx.dof === 0 ? "fully" : "under") : "over");
  const stText = st === "fully" ? "完全定义" : st === "under" ? `${t("欠定义")} (${skEx.dof})` : st === "conflict" ? "约束冲突" : "过定义";

  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("sketch")} ${escapeHTML(sk.name)}</strong>
        <div class="pm-actions">
          <button class="iconbtn ok" id="pm-finish" title="${t("完成并退出草图")}">✓</button>
          <button class="iconbtn cancel" id="pm-cancel" title="${t("放弃并退出草图")}">✕</button>
        </div>
      </div>
      <div class="pm-note" style="display:flex;justify-content:space-between">
        <span>${t("支撑面")} · ${escapeHTML(t(sk.support))}</span>
        <span style="color:${st === "fully" ? "var(--ok)" : st === "under" ? "var(--accent)" : "var(--warn)"};font-weight:600">${escapeHTML(t(stText))}</span>
      </div>
      ${sk.solidWorks ? `<div class="pm-note">${sketchOwner ? `SOLIDWORKS 草图 · 用于 ${escapeHTML(sketchOwner.name)}` : "SOLIDWORKS 独立草图 · 当前未用于轮廓特征"}</div>
        ${references.length ? `<div class="pm-note" id="pm-source-refs" title="关联参考随前序特征更新。固定参考保留导入时的位置。">外部参考 ${references.length} · 已关联 ${linked} · 固定 ${fixed}${removed ? ` · 已删除 ${removed}` : ""}</div>` : ""}
        ${sk.solidWorks.dimensions?.length ? `<details class="pm-note">
          <summary>原始标注 · 已关联 ${dims.filter(d => d.sourceDimension).length}/${sk.solidWorks.dimensions.length}</summary>
          ${positioned.length ? `<div id="pm-label-source" style="display:flex;align-items:center;justify-content:space-between;gap:4px;flex-wrap:wrap">
            <span>已读取 ${positioned.length} 处位置</span>
            <button class="relbtn" type="button" id="pm-restore-labels" ${displaced.length ? "" : "disabled"} title="恢复导入时的文字位置，保留当前尺寸值">${t("全部归位")}</button>
          </div>` : ""}
          <div style="max-height:90px;overflow:auto;overflow-wrap:anywhere">导入时的数值 · ${escapeHTML(sk.solidWorks.dimensions.join("　"))}</div>
        </details>` : ""}` : ""}
    </div>
    <div class="pm-body" id="pm-sk-body"></div>`;
  host.appendChild(wrap);

  wrap.querySelector("#pm-finish")!.addEventListener("click", () => handlers.finish());
  wrap.querySelector("#pm-cancel")!.addEventListener("click", () => handlers.cancel());
  wrap.querySelector("#pm-restore-labels")?.addEventListener("click", () => handlers.restoreDimensionLabels?.(""));
  const body = wrap.querySelector<HTMLElement>("#pm-sk-body")!;

  // port-sketch3d: Show active Dynamic Mirror banner when enabled
  if (sk.dynamicMirrorAxisId) {
    const dmNote = document.createElement("div");
    dmNote.className = "pm-msg-box";
    dmNote.textContent = `动态镜像已开启（镜像轴：${sk.dynamicMirrorAxisId}）— 新绘制实体将自动对称镜像`;
    body.appendChild(dmNote);
  }

  if (constraints.length && handlers.diagnose) {
    const open = document.createElement("button");
    open.id = "sk-diagnose";
    open.className = "relbtn";
    const count = (skEx.conflictingIds?.length ?? 0)+(skEx.redundantIds?.length ?? 0)+(skEx.partialIds?.length ?? 0);
    open.textContent = count ? `约束诊断 · ${count} 项待检查…` : "约束诊断…";
    open.classList.toggle("has-issue", count>0);
    open.dataset.issues = String(count);
    open.onclick = () => handlers.diagnose?.();
    body.appendChild(open);
  }

  // Active Tool Options Group (when drawing/modifying)
  const toolOptsHtml = buildSketchToolOptionsHTML(handlers.activeTool ?? "", handlers.toolOptions ?? {}, units);
  if (toolOptsHtml) {
    const gTool = makeGroupBox("sk-tool", `工具参数 (${toolDisplayName(handlers.activeTool ?? "")})`, toolOptsHtml);
    body.appendChild(gTool);
    bindSketchToolOptionEvents(gTool, handlers, units);
  }

  if (handlers.quickSnaps) {
    body.appendChild(makeQuickSnaps(handlers.quickSnaps));
    syncQuickSnapControls(handlers.quickSnaps.mode,handlers.quickSnaps.locked,body);
  }

  const generatedRelations = new Set(sk.corners?.flatMap((corner) => corner.relations));
  const generatedDimensions = new Set(sk.corners?.flatMap((corner) => corner.dimensions));
  if (handlers.firstCornerSide) {
    const sideHint = document.createElement("div");
    sideHint.className = "pm-note sk-corner-pick";
    sideHint.textContent = "已选第一条直线 " + handlers.firstCornerSide + "，请选择第二条直线。Esc 可取消第一次选择。";
    body.appendChild(sideHint);
  }
  if (sk.corners?.length) {
    const gCorners = makeGroupBox("sk-corners", `草图拐角 (${sk.corners.length})`, '<div class="sk-corner-list"></div>');
    const list = gCorners.querySelector<HTMLElement>(".sk-corner-list")!;
    for (const [index, c] of sk.corners.entries()) {
      const row = document.createElement("div");
      const round = c.dimensions.length === 1;
      const title = document.createElement("span");
      title.textContent = (round ? "圆角" : "倒角") + (index + 1);
      title.title = `直线 ${c.a.entity}、${c.b.entity}，虚拟交点 ${c.vertex}`;
      row.appendChild(title);
      for (const [i, id] of c.dimensions.entries()) {
        const d = dims.find((item) => item.id === id);
        if (!d) continue;
        const b = document.createElement("button");
        b.type = "button";
        b.className = "relbtn";
        b.dataset.cornerDimension = id;
        b.textContent = (round ? "R" : "") + toUserUnit(d.value ?? 0, units);
        b.title = (round ? "半径" : `距离 ${i + 1}`) + " · " + dimensionLabel(d, units);
        b.onclick = () => handlers.openInlineDimension?.(id, d.value ?? 0);
        row.appendChild(b);
      }
      const restore = document.createElement("button");
      restore.type = "button";
      restore.className = "relbtn";
      restore.dataset.restoreCorner = c.blend;
      restore.textContent = "还原尖角";
      restore.title = "删除连接图元，恢复两条直线在虚拟交点的连接";
      restore.onclick = () => handlers.restoreCorner?.(c.blend);
      row.appendChild(restore);
      list.appendChild(row);
    }
    body.appendChild(gCorners);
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
  if (handlers.selectedModelLabel) {
    const chip = document.createElement("span");
    chip.className = "pm-chip";
    chip.textContent = handlers.selectedModelLabel;
    chipBox.appendChild(chip);
  }
  if (selCount === 0) {
    chipBox.innerHTML = `<span class="pm-note">${t("在图形区域单击或框选草图实体与端点…")}</span>`;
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
      chip.textContent = pt.entity === "" ? "草图原点" : `点(${pt.entity.slice(0, 4)}#${pt.point})`;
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
    const pointsOn = new Set(selectedPts.map(p => p.entity));
    const selected = projected.filter(e => entitySelection.has(e.id) || pointsOn.has(e.id));
    const picked = new Set(selected);
    const pickingPoint = projected.find(e => e.id === handlers.projectionPick)?.projection?.endpoint;
    const notice = pickingPoint ? t("选择新的实体端点，按 Esc 取消重选。") :
      handlers.projectionPick ? "单击新的源边，按 Esc 取消重选。" :
      handlers.activeTool === "convert" ? "选择实体边线或面，按 Esc 结束转换。" : "单击列表定位图元。断开引用后可独立编辑。";
    const g = makeGroupBox("sk-projections", `转换实体引用（${projected.length}）`,
      `<div class="pm-note">${notice}</div>
      ${sk.supportError ? `<div class="pm-msg-box">${escapeHTML(sk.supportError)}</div>` : ""}
      <div class="sk-projection-list">
      ${projected.map(e => `<button type="button" data-projection-id="${escapeHTML(e.id)}"
        title="${escapeHTML(e.projection!.edgeTopoId)}" aria-pressed="${picked.has(e)}">
        <span>${entityKindLabel(e.kind)} · ${escapeHTML(e.id)}</span>
        <small>${escapeHTML(sourceName(e.projection!.edgeTopoId))}</small></button>`).join("")}
      </div>
      ${selected.length ? `<div class="sk-projection-actions">
        ${selected.length === 1 ? `<button type="button" class="relbtn" data-rebind>${selected[0]?.projection?.endpoint ? t("重选端点") : t("重选源边")}</button>` : ""}
        <button type="button" class="relbtn" data-detach>${t("断开引用")}</button></div>` : ""}`);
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
    if (sk.corners?.some((c) => [c.a.entity, c.b.entity, c.blend, c.vertex].includes(e.id))) {
      gParam.querySelectorAll<HTMLInputElement>("input").forEach(input => {
        input.disabled = true;
        input.title = "请通过驱动尺寸调整拐角";
      });
    } else if (e.projection) {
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
      b.innerHTML = `${relationBadge(r.iconKind)}${escapeHTML(r.label)}`;
      b.addEventListener("click", () => handlers.relation(r.kind));
      relBox.appendChild(b);
    }
  }

  // Existing Relations Group
  const gRelList = makeGroupBox("sk-rellist", `${t("现有几何关系")} (${nonDimConstraints.length})`, `<div id="pm-rel-list" style="display:flex;flex-direction:column;gap:2px;max-height:190px;overflow:auto"></div>`);
  body.appendChild(gRelList);
  const list = gRelList.querySelector<HTMLElement>("#pm-rel-list")!;
  if (nonDimConstraints.length === 0) {
    list.innerHTML = `<span class="pm-note">${t("暂无几何关系")}</span>`;
  } else {
    for (const c of nonDimConstraints) {
      const isConflict = skEx.conflictingIds?.includes(c.id);
      const row = document.createElement("div");
      const isRedundant = skEx.redundantIds?.includes(c.id);
      const partial = skEx.partialIds?.includes(c.id);
      row.className = `node ${isConflict ? "error" : isRedundant ? "redundant" : ""}`;
      row.style.height = "21px";
      row.style.paddingLeft = "4px";
      row.innerHTML = `${relationBadge(c.kind)}<span class="label">${escapeHTML(constraintLabel(c))}${isConflict?" · 冲突":isRedundant?" · 冗余":partial?" · 部分相关":""}</span><button type="button" class="pm-selbox-clear" title="删除关系">✕</button>`;
      row.addEventListener("pointerenter", () => handlers.hoverConstraint?.(c.id));
      row.addEventListener("pointerleave", () => handlers.hoverConstraint?.(null));
      row.addEventListener("click", () => handlers.selectRelation(c.id));
      const remove = row.querySelector("button")!;
      if (generatedRelations.has(c.id)) {
        remove.disabled = true;
        remove.textContent = "关联";
        remove.title = "请在草图拐角中还原尖角";
      }
      remove.addEventListener("click", (ev) => {
        ev.stopPropagation();
        handlers.deleteRelation(c.id);
      });
      list.appendChild(row);
    }
  }

  // Dimensions Group
  const gDims = makeGroupBox("sk-dims", `${t("草图尺寸")} (${dims.length})`, `<div class="pm-dims" id="pm-dims"></div>`);
  body.appendChild(gDims);
  const dimBox = gDims.querySelector<HTMLElement>("#pm-dims")!;
  if (dims.length === 0) {
    dimBox.innerHTML = `<span>${t("暂无驱动尺寸")}</span><span></span>`;
  } else {
    for (const d of dims) {
      const span = document.createElement("span");
      span.textContent = (d.sourceDimension ? d.sourceDimension + " · " : "") + dimensionLabel(d, units);
      if (d.sourceDimension) {
        span.dataset.sourceDimension = d.sourceDimension;
        span.title = span.textContent;
        span.style.overflowWrap = "anywhere";
        if (displaced.includes(d) && handlers.restoreDimensionLabels) {
          const restore = document.createElement("button");
          restore.type = "button";
          restore.className = "relbtn";
          restore.textContent = "归位";
          restore.ariaLabel = "恢复 " + d.sourceDimension + " 标注位置";
          restore.title = "仅恢复导入时的文字位置";
          restore.addEventListener("click", () => handlers.restoreDimensionLabels?.(d.id));
          span.append(" ", restore);
        }
      }
      if (skEx.conflictingIds?.includes(d.id)) { span.className="error"; span.textContent += " · 冲突"; }
      else if (skEx.redundantIds?.includes(d.id)) { span.className="redundant"; span.textContent += " · 冗余"; }
      const actions = document.createElement("div");
      actions.style.display = "flex";
      actions.style.gap = "3px";
      const edit = document.createElement("button");
      edit.type = "button";
      edit.className = "relbtn";
      edit.textContent = d.driving ? "改" : "参考";
      if (d.sourceDimension && d.driving) edit.ariaLabel = "修改 " + d.sourceDimension;
      edit.disabled = !d.driving;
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
      actions.append(edit);
      if (!generatedDimensions.has(d.id)) {
        if(handlers.diagnose) {
          const toggle=document.createElement("button");
          toggle.type="button";
          toggle.className="relbtn";
          toggle.dataset.toggleDimension=d.id;
          toggle.title=d.driving?"改为参考尺寸…":"改为驱动尺寸…";
          toggle.textContent=d.driving?"转参考":"转驱动";
          toggle.onclick=()=>handlers.diagnose?.(d.id);
          actions.append(toggle);
        }
        actions.append(del);
      }
      dimBox.append(span, actions);
    }
  }
}

function toolDisplayName(tool: string): string {
  const names: Record<string, string> = {
    rect: "矩形", rectCenter: "中心矩形", rect3pt: "3点边角矩形", threePtCenterRect: "3点中心矩形", parallelogram: "平行四边形",
    circle: "圆", circle3pt: "周边圆", arc: "圆弧", arcTangent: "切线弧", arc3pt: "3点圆弧",
    slot: "直槽口", slotCenter: "中心槽口", slotArc: "圆弧槽口", slotCenterArc: "中心点圆弧槽口", // port-sketch3d
    polygon: "多边形", offset: "等距实体", fillet: "草图圆角", chamfer: "草图倒角",
    line: "直线", centerline: "中心线", midpointLine: "中点线",
    // port-sketch3d
    parabola: "抛物线", conic: "圆锥曲线", partialEllipse: "部分椭圆", centerpointArcSlot: "中心点圆弧槽口", split: "分割实体",
  };
  return names[tool] ?? tool;
}

function buildSketchToolOptionsHTML(tool: string, opts: SketchToolOptions, units: UnitSystem): string {
  const u = unitLabel(units);
  const construction = `<label class="pm-check"><input type="checkbox" id="tool-constr" ${opts.construction ? "checked" : ""}/>${t("作为构造线")}</label>`;
  const modes = (entries: Record<string, string>) => `<div class="pm-seg">${Object.entries(entries).map(
    ([id,label]) => `<button type="button" data-sketch-mode="${id}" class="${id === tool ? "on" : ""}" aria-pressed="${id === tool}">${label}</button>`
  ).join("")}</div>`;
  const steps: Record<string,string> = {
    rect: "角点 → 对角点", rectCenter: "中心 → 角点", rect3pt: "起点 → 边长和方向 → 高度",
    threePtCenterRect: "中心 → 第一条边的中点 → 角点", parallelogram: "第一角点 → 第二角点 → 第三角点",
    slot: "起点 → 终点", slotCenter: "中心 → 端点", slotArc: "起点 → 终点 → 弧上点", slotCenterArc: "圆心 → 起点 → 终点",
    arc: "圆心 → 起点 → 终点，移动鼠标指定旋转方向", arcTangent: "点直线、圆弧或开放样条的端点。沿切线或法线起弧，返回端点可换方向", arc3pt: "起点 → 终点 → 弧上点",
    circle: "圆心 → 圆周点", circle3pt: "依次指定圆周上的三个点",
    midpointLine: "中点 → 端点，两端关于中点对称", centerline: "起点 → 终点，双击结束链",
    line: "单击连续绘制，拖动绘制单段。双击结束链，Esc 退出。按 A 切换切线弧，Ctrl 暂停自动关系。",
  };
  if (tool.startsWith("rect") || tool === "threePtCenterRect" || tool === "parallelogram") {
    return modes({ rect:"边角", rectCenter:"中心", parallelogram:"平行四边形" }) +
      modes({ rect3pt:"3点边角", threePtCenterRect:"3点中心" }) +
      `<p class="pm-note">${steps[tool]}${tool === "parallelogram" ? "" : "。按住 Shift 绘制正方形"}</p>` + construction;
  }
  if (tool === "polygon") {
    const sides = opts.polygonSides ?? 6;
    const ins = opts.polygonInscribed ?? true;
    return `
      <div class="pm-row"><label>${t("边数")}</label><input type="number" id="tool-poly-sides" min="3" max="40" step="1" value="${sides}"/></div>
      <div class="pm-seg">
        <button type="button" data-poly-ins="1" class="${ins ? "on" : ""}">${t("内切圆")}</button>
        <button type="button" data-poly-ins="0" class="${!ins ? "on" : ""}">${t("外接圆")}</button>
      </div>`;
  }
  if (tool.startsWith("slot")) {
    const w = toUserUnit(opts.slotWidth ?? 10, units);
    return modes({ slot:"直槽口", slotCenter:"中心直槽口" }) +
      modes({ slotArc:"3点圆弧", slotCenterArc:"中心点圆弧" }) +
      `<p class="pm-note">${steps[tool]}${opts.slotFixedWidth ? "" : " → 槽宽"}</p>
      <label class="pm-check"><input type="checkbox" id="tool-slot-fixed" ${opts.slotFixedWidth ? "checked" : ""}/>${t("使用指定槽宽")}</label>
      <div class="pm-row"><label for="tool-slot-w">${t("槽宽")}</label><input type="number" id="tool-slot-w" min="0" step="any" value="${Number(w.toPrecision(8))}"/><span class="unit">${u}</span></div>` + construction;
  }
  if (tool === "offset") {
    const d = toUserUnit(opts.offsetDistance ?? 5, units);
    return `
      <div class="pm-row"><label>${t("等距距离")}</label><input type="number" id="tool-off-d" min="0.01" step="1" value="${d}"/><span class="unit">${u}</span></div>
      <label class="pm-check"><input type="checkbox" id="tool-off-bi" ${opts.offsetBidirectional ? "checked" : ""}/>${t("双向等距")}</label>`;
  }
  if (tool === "fillet") {
    const r = toUserUnit(opts.filletRadius ?? 5, units);
    return `<p class="pm-note">单击拐点，或依次选择两条直线。保留原交点上的尺寸和关系。</p>
      <div class="pm-row"><label for="tool-fil-r">${t("圆角半径")}</label><input type="number" id="tool-fil-r" min="0.01" step="0.5" value="${r}"/><span class="unit">${u}</span></div>`;
  }
  if (tool === "chamfer") {
    const d = toUserUnit(opts.chamferDistance ?? 3, units);
    const second = toUserUnit(opts.chamferSecond ?? 3, units);
    const equal = opts.chamferEqual !== false;
    return `<p class="pm-note">${equal ? "单击拐点，或依次选择两条直线。" : "按距离 1、距离 2 的顺序选择直线。单击拐点时按图元创建顺序分配距离。"}</p>
      <label class="pm-check"><input type="checkbox" id="tool-cha-equal" ${equal ? "checked" : ""}/>${t("创建等距倒角")}</label>
      <div class="pm-row"><label for="tool-cha-d">${equal ? "倒角距离" : "距离 1"}</label><input type="number" id="tool-cha-d" min="0.01" step="0.5" value="${d}"/><span class="unit">${u}</span></div>
      ${equal ? "" : `<div class="pm-row"><label for="tool-cha-d2">${t("距离 2")}</label><input type="number" id="tool-cha-d2" min="0.01" step="0.5" value="${second}"/><span class="unit">${u}</span></div>`}`;
  }
  if (steps[tool]) {
    const group = tool.startsWith("arc") ? modes({ arc:"圆心", arcTangent:"相切", arc3pt:"3点" })
      : tool.startsWith("circle") ? modes({ circle:"圆心", circle3pt:"周边" })
      : modes({ line:"直线", centerline:"中心线", midpointLine:"中点线" });
    let orientation = "";
    if (["line","centerline","midpointLine"].includes(tool)) {
      const mode = opts.lineOrientation ?? "free";
      const length = opts.lineLength ? toUserUnit(opts.lineLength,units) : "";
      orientation = `<div class="pm-row"><label for="tool-line-mode">${t("方向")}</label>
        <select id="tool-line-mode">${Object.entries({free:"按绘制方向",horizontal:"水平",vertical:"竖直",angle:"指定角度"})
          .map(([key,label])=>`<option value="${key}" ${mode===key?"selected":""}>${label}</option>`).join("")}</select></div>`;
      if (mode!=="free") {
        orientation += `<div class="pm-row"><label for="tool-line-length">${t("长度")}</label>
          <input id="tool-line-length" type="number" min="0" step="any" placeholder="随指针" value="${length}"><span class="unit">${u}</span></div>`;
        if (mode==="angle") orientation += `<div class="pm-row"><label for="tool-line-angle">${t("角度")}</label>
          <input id="tool-line-angle" type="number" min="-360" max="360" step="any" value="${opts.lineAngle ?? 45}"><span class="unit">°</span></div>`;
        orientation += `<label class="pm-check"><input id="tool-line-dim" type="checkbox" ${opts.lineDimensions?"checked":""}/>${t("添加尺寸")}</label>`;
      }
    }
    return group + `<p class="pm-note">${steps[tool]}</p>` + orientation + (tool === "centerline" ? "" : construction);
  }
  return "";
}

function bindSketchToolOptionEvents(container: HTMLElement, handlers: SketchPanelHandlers, units: UnitSystem) {
  container.querySelectorAll<HTMLButtonElement>("[data-sketch-mode]").forEach(b => {
    b.addEventListener("click", () => {
      if (!b.classList.contains("on")) handlers.setTool?.(b.dataset.sketchMode!);
    });
  });
  container.querySelectorAll<HTMLButtonElement>("[data-poly-ins]").forEach((b) => {
    b.addEventListener("click", () => handlers.updateToolOptions?.({ polygonInscribed: b.dataset.polyIns === "1" }));
  });
  container.querySelector<HTMLSelectElement>("#tool-line-mode")?.addEventListener("change", e => {
    const lineOrientation = (e.target as HTMLSelectElement).value as LineSettings["lineOrientation"];
    handlers.updateToolOptions?.({lineOrientation});
  });
  container.querySelector<HTMLInputElement>("#tool-line-length")?.addEventListener("change", e => {
    const input = e.target as HTMLInputElement;
    const v = fromUserUnit(input.valueAsNumber,units);
    if (input.value==="") handlers.updateToolOptions?.({lineLength:undefined});
    else if (Number.isFinite(v) && v>1e-6) handlers.updateToolOptions?.({lineLength:v});
    else input.value = input.defaultValue;
  });
  container.querySelector<HTMLInputElement>("#tool-line-angle")?.addEventListener("change", e => {
    const input = e.target as HTMLInputElement;
    const v = input.valueAsNumber;
    if (Number.isFinite(v) && Math.abs(v)<=360) handlers.updateToolOptions?.({lineAngle:v});
    else input.value = input.defaultValue;
  });
  container.querySelector<HTMLInputElement>("#tool-line-dim")?.addEventListener("change", e => {
    handlers.updateToolOptions?.({lineDimensions:(e.target as HTMLInputElement).checked});
  });
  container.querySelector<HTMLInputElement>("#tool-constr")?.addEventListener("change", (e) => {
    handlers.updateToolOptions?.({ construction: (e.target as HTMLInputElement).checked });
  });
  container.querySelector<HTMLInputElement>("#tool-poly-sides")?.addEventListener("change", (e) => {
    handlers.updateToolOptions?.({ polygonSides: Math.max(3, Math.min(40, Number((e.target as HTMLInputElement).value))) });
  });
  container.querySelector<HTMLInputElement>("#tool-slot-fixed")?.addEventListener("change", (e) => {
    handlers.updateToolOptions?.({ slotFixedWidth: (e.target as HTMLInputElement).checked });
  });
  container.querySelector<HTMLInputElement>("#tool-slot-w")?.addEventListener("change", (e) => {
    const input = e.target as HTMLInputElement;
    const slotWidth = fromUserUnit(input.valueAsNumber, units);
    if (Number.isFinite(slotWidth) && slotWidth > 1e-6) handlers.updateToolOptions?.({ slotWidth, slotFixedWidth: true });
    else input.value = input.defaultValue;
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
  container.querySelector<HTMLInputElement>("#tool-cha-equal")?.addEventListener("change", (e) => {
    handlers.updateToolOptions?.({ chamferEqual: (e.target as HTMLInputElement).checked });
  });
  container.querySelector<HTMLInputElement>("#tool-cha-d2")?.addEventListener("change", (e) => {
    handlers.updateToolOptions?.({ chamferSecond: fromUserUnit(Number((e.target as HTMLInputElement).value), units) });
  });
  container.querySelector<HTMLInputElement>("#tool-cha-d")?.addEventListener("change", (e) => {
    handlers.updateToolOptions?.({ chamferDistance: fromUserUnit(Number((e.target as HTMLInputElement).value), units) });
  });
}

export function entityKindLabel(kind: string): string {
  // port-sketch3d: Added parabola, conic, partial_ellipse, centerpoint_arc_slot, text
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
        <span>${t("长度")}</span><span>${toUserUnit(len, units)} ${u}</span>
        <span>${t("起点")}</span><span>(${toUserUnit(p0.x, units)}, ${toUserUnit(p0.y, units)})</span>
        <span>${t("终点")}</span><span>(${toUserUnit(p1.x, units)}, ${toUserUnit(p1.y, units)})</span>
      </div>`;
  } else if (e.kind === "circle") {
    const r = toUserUnit(e.radius ?? 0, units);
    rows = `<div class="pm-row"><label>${t("半径")}</label><input type="number" id="sk-ent-r" step="any" min="0" value="${r}"/><span class="unit">${u}</span></div>`;
  } else if (e.kind === "point" && e.pts[0]) {
    rows = `<div class="pm-dims"><span>${t("坐标")}</span><span>(${toUserUnit(e.pts[0].x, units)}, ${toUserUnit(e.pts[0].y, units)}) ${u}</span></div>`;
  }
  return `${rows}<label class="pm-check"><input type="checkbox" id="sk-constr" ${e.construction ? "checked" : ""}/>${t("作为构造线")}</label>`;
}

export function isSketchDimension(c:Constraint) { return ["distance","diameter","radius","angle","arcLength"].includes(c.kind); }

export function dimensionLabel(c: Constraint, units: UnitSystem = "MMGS"): string {
  const v = c.value ?? 0;
  if (c.kind === "diameter") return `⌀${toUserUnit(v, units)} ${unitLabel(units)}`;
  if (c.kind === "radius") return `R${toUserUnit(v, units)} ${unitLabel(units)}`;
  if (c.kind === "arcLength") return `⌒${toUserUnit(v, units)} ${unitLabel(units)}`;
  if (c.kind === "angle") return `${Math.abs(v) < 0.1 ? Number(v.toPrecision(7)) : Number(v.toFixed(2))}°`;
  return `${toUserUnit(v, units)} ${unitLabel(units)}`;
}

export function constraintLabel(c: Constraint): string {
  const names: Record<string, string> = {
    distance: "距离", diameter: "直径", radius: "半径", angle: "角度", arcLength: "弧长",
  };
  return names[c.kind] ?? relationLabel(c.kind);
}

export function relationChoicesForSelection(
  sk: SketchView,
  selectedIds: string[],
  selectedPts: { entity: string; point: number }[],
): { kind: string; label: string; iconKind: string }[] {
  const entities = entitiesOf(sk);
  const selection = new Set(selectedIds);
  const picked = selectedIds.length ? entities.filter(e => selection.has(e.id)) : [];
  const out: { kind: string; label: string; iconKind: string }[] = [];
  const add = (kind: string, label: string, iconKind = kind) => out.push({ kind, label, iconKind });
  const coincidence = coincidenceForSelection(sk, selectedIds, selectedPts);
  if (coincidence) add("coincident", "重合", coincidence.kind);

  if (selectedPts.length >= 2 || (selectedPts.length === 1 && picked.length >= 1)) {
    if (selectedPts.length >= 2) {
      add("horizontal", "水平对齐");
      add("vertical", "竖直对齐");
    }
    if (picked.some((e) => e.kind === "line" || e.kind === "centerline")) add("midpoint", "中点");
  }
  if (picked.length === 1) {
    const k = picked[0]!.kind;
    if (selectedPts.length < 2 && (k === "line" || k === "centerline")) {
      add("horizontal", "水平");
      add("vertical", "竖直");
    }
    if (selectedPts[0]?.entity !== "") add("fixed", "固定");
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
    if (selectedPts[0]?.entity !== "") add("fixed", "固定");
    return out;
  }

  if (selectedPts.length) return out;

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
  add("midpoint", "中点");
  add("fixed", "固定");
  return out;
}

// ---- Feature PropertyManager ----------------------------------------------

export interface FeatureDraft extends PartAdvDraftFields { // port-part-adv
  plastic?: import("./mygo").PlasticSpec;
  wall?: import("./mygo").WallOptions;
  pointPlacement?: boolean;
  sheet?: SheetSpec;
  sheetForm?: SheetForm;
  sheetPeers?:import("./sheet_selection").SheetTarget[];
  sheetInvalid?: boolean;
  surfaceInvalid?: boolean;
  net?: SurfaceNet;
  network?: SurfaceNetwork;
  savedGrid?: number[][][];
  savedRows?: number;
  poleU?: number;
  poleV?: number;
  poleAxis?: number;
  hideNet?: boolean;
  showKnots?: boolean;
  surfaceIds?: string[];
  blendEnds?: SurfaceBlendEnd[];
  knitSolid?: boolean;
  continuity?: string;
  trimPlane?: string;
  extendSide?: string;
  trimOffset?: number;
  kind: string;
  op: "boss" | "cut";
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
  drillPointAngle?: number;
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
  mirrorPlane: StandardPlaneID;
  merge: boolean;
  scaleFactor: number;
  // Extended SolidWorks Wave 2 parameters (all optional with safe defaults)
  editingFeatureId?: string;
  endCondition?: string;
  depth2?: number;
  draft2?: number;
  draftOutward?: boolean;
  thin?: boolean;
  contourIds?: string[];
  thinThickness?: number;
  thinType?: string;
  angle2?: number;
  dir2Count?: number;
  dir2Spacing?: { x: number; y: number; z: number };
  chamferType?: "equal" | "distanceDistance" | "angleDistance";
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
  targetVertex?: EdgeRef;
  targetDatumId?: string;
  blindDepth?: number;
  profileSketchIds?: string[];
  bendRadius?: number;
  ruled?: boolean;
  guideSketchIds?: string[];
  twistDeg?: number;
  mirrorPlaneFace?: FaceRef;
  axisRef?: EdgeRef;
  tangentProp?: boolean;
  combineOp?: string;
  refPlaneId?: string;
  refAxisId?: string;
}

export function defaultDraft(kind: string, them: FeatureDraft | null, snap: Snapshot): FeatureDraft {
  const isCut = kind === "extrudeCut" || kind === "revolveCut" || kind === "sweep_cut" || kind === "loftCut" || kind === "loft_cut" || kind === "boundary_cut" || kind === "pipeCut"; // port-part-adv
  const normalizedKind =
    kind === "extrudeCut" ? "extrude" :
    kind === "revolveCut" ? "revolve" :
    kind === "pipeCut" ? "pipe" :
    kind === "sweep_cut" ? "sweep" :
    kind === "loftCut" || kind === "loft_cut" ? "loft" :
    kind === "boundary_cut" ? "boundary" : kind; // port-part-adv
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
    axis: normalizedKind === "revolve" ? "y" : "z",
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
    dir2Count: 1,
    dir2Spacing: { x: 0, y: 30, z: 0 },
    chamferType: "equal",
    distance2: 2,
    chamferAngle: 45,
    tangentPropagation: true,
    shellOutward: false,
    activeSlot: normalizedKind === "fillet" || normalizedKind === "chamfer" ? "edges" : normalizedKind === "shell" ? "faces" : "sketch",
    previewVisible: true,
    holeType: "straight",
  };
  if (isSurfaceTool(normalizedKind)) return { ...base, merge:false, activeSlot:"", depth:0, endCondition:undefined, ...them };
  if (normalizedKind === "pipe") {
    const unused = snap.sketches.filter(s=>!snap.featureDetails?.some(f=>[f.params.sketchId,f.params.pathSketchId,...(f.params.profileSketchIds??[])].includes(s.id)));
    return {...base, pathSketchId:unused.at(-1)?.id ?? snap.sketches.at(-1)?.id ?? "", depth:0, depth2:0,
      endCondition:undefined, activeSlot:"", radius:4, thickness:0, merge:true, ...them};
  }
  if (normalizedKind === "plastic" || normalizedKind === "wallCheck") return {...base,depth:0,merge:false,activeSlot:"",...them};
  if (normalizedKind === "sheet") {
    base.sheet = {width: 45, thickness: 2, insideRadius: 3, kFactor: 0.4, lengths: [30,20,40], angles: [90,-90]};
    base.depth = 0;
    base.merge = false;
    base.activeSlot = "";
    return { ...base, ...them };
  }
  if (them) return { ...base, ...them };
  const unused = snap.sketches.filter((s) => !snap.features.some((f) => f.sketchId === s.id));
  base.sketchId = unused[0]?.id ?? snap.sketches[0]?.id ?? "";
  base.sourceFeature = snap.features[0]?.id ?? "";
  if (normalizedKind === "sweep") {
    base.pathSketchId = (snap.sketches3d ?? [])[0]?.id ?? unused[1]?.id ?? snap.sketches.find((s) => s.id !== base.sketchId)?.id ?? "";
    if (!base.pathSketchId) base.pathCurveId = snap.curves3d?.[0]?.id;
  }
  if (normalizedKind === "loft") {
    base.secondSketchId = unused[1]?.id ?? snap.sketches.find((s) => s.id !== base.sketchId)?.id ?? "";
  }
  if (normalizedKind === "hole") {
    base.op = "cut";
    base.through = true;
    base.drillPointAngle = 118;
  }
  if (normalizedKind === "circularPattern") {
    base.count = 4;
    base.angle = 360;
    base.axis = "z";
  }
  return base;
}

export interface FeaturePanelHandlers {
  update(patch: Partial<FeatureDraft>, keepForm?: boolean): void;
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

function datumLimitOptions(snap: Snapshot, point: boolean, selected?: string): string {
  const rows: { id: string; label: string; disabled?: boolean }[] = [];
  const kind = point ? "refPoint" : "refFrame";
  if (!point) {
    for (const p of snap.refPlanes ?? []) rows.push({ id: p.id, label: p.name, disabled: !!p.error });
  }
  for (const d of snap.datums ?? []) {
    if (d.kind === kind) rows.push({ id: d.id, label: point ? d.name : d.name + " · XY", disabled: !!d.error });
  }
  if (!point) {
    const ids = standardPlanes();
    // The saved support uses the part's original handedness.
    if ((selected === "Left" || selected === "Right") && !ids.includes(selected)) ids.push(selected);
    for (const id of ids) rows.push({ id, label: t(planeName(id)) });
  }
  if (selected && !rows.some(r => r.id === selected)) rows.push({ id: selected, label: selected, disabled: true });
  if (!rows.length) return "";
  const label = point ? t("参考点") : t("参考平面");
  const pick = point ? t("拾取实体顶点") : t("拾取实体平面");
  return `<div class="pm-row"><label for="f-limit-datum">${label}</label>
    <select id="f-limit-datum">
      <option value="" ${!selected ? "selected" : ""}>${pick}</option>
      ${rows.map(r => `<option value="${escapeHTML(r.id)}" ${r.id === selected ? "selected" : ""} ${r.disabled ? "disabled" : ""}>${escapeHTML(r.label)}${r.disabled ? " · " + t("引用失效") : ""}</option>`).join("")}
    </select>
  </div>`;
}

export function renderFeaturePanel(host: HTMLElement, snap: Snapshot, draft: FeatureDraft, handlers: FeaturePanelHandlers) {
  host.replaceChildren();
  const units = handlers.units ?? normalizeUnitSystem((snap as SnapshotEx).units);
  if (draft.plastic || draft.wall) return renderPlastic(host,snap,draft,handlers,units);
  const u = unitLabel(units);
  const wrap = document.createElement("div");
  wrap.className = "property";

  const kindLabel = t(partAdvFeatureLabel(draft.kind, draft.op) ?? ({ // port-part-adv
    extrude: draft.op === "cut" ? "切除-拉伸" : "凸台-拉伸",
    revolve: draft.op === "cut" ? "切除-旋转" : "凸台-旋转",
    pipe: draft.op==="cut"?"圆形扫描切除":"圆形扫描",
    sweep: "扫描",
    loft: draft.op === "cut" ? "放样切除" : "放样凸台",
    hole: "异型孔向导",
    pattern: "线性阵列",
    circularPattern: "圆周阵列",
    mirror: "镜像",
    chamfer: "倒角",
    fillet: "圆角",
    shell: "抽壳",
    sheet: draft.sheetForm ? sheetFormLabel(draft.sheetForm.kind) : "钣金基体",
    surfaceExtrude: "拉伸曲面",
    surfaceLoft: "放样曲面",
    surfaceTrim: "剪裁曲面",
    surfaceExtend: "延伸曲面",
    surfaceOffset: "等距曲面",
    surfaceUntrim: "解除剪裁",
    surfaceBoundary: draft.network ? "曲线网曲面" : "边界曲面",
    surfaceFill: "填充曲面",
    surfaceBlend: "混接曲面",
    surfaceNurbs: "NURBS 曲面",
    surfaceKnit: "缝合曲面",
    thicken: "加厚",
    scale: "缩放",
  } as Record<string, string>)[draft.kind] ?? draft.kind);

  const sketchOptions = snap.sketches.map((s) => `<option value="${s.id}" ${s.id === draft.sketchId ? "selected" : ""}>${escapeHTML(s.name)}（${escapeHTML(displaySupport(s))}）</option>`).join("");
  // port-sketch3d: Allow both 2D sketches and 3D sketches as Sweep path options
  const pathOptions = [
    ...snap.sketches.map((s) => `<option value="${s.id}" ${s.id === draft.pathSketchId ? "selected" : ""}>${escapeHTML(s.name)}</option>`),
    ...(draft.kind === "pipe" ? [] : (snap.sketches3d ?? []).map((s3) => `<option value="${s3.id}" ${s3.id === draft.pathSketchId ? "selected" : ""}>${escapeHTML(s3.name)} (3D)</option>`)),
  ].join("");
  const featureOptions = snap.features.map((f) => `<option value="${f.id}" ${f.id === draft.sourceFeature ? "selected" : ""}>${escapeHTML(f.name)}</option>`).join("");
  const activeSlot = draft.activeSlot ?? "sketch";
  const previewOn = draft.previewVisible ?? true;

  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon(featureIconName(draft.kind, draft.op))} ${draft.editingFeatureId && !draft.sheetForm ? `${t("编辑")} ${kindLabel}` : kindLabel}</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn ${previewOn ? "on" : ""}" id="pm-preview" title="${t("显示/隐藏实时预览")}">${icon("eye")}</button>
          <button type="button" class="iconbtn ok" id="pm-ok" title="${t("确定 (Enter)")}">✓</button>
          <button type="button" class="iconbtn cancel" id="pm-cancel" title="${t("取消 (Esc)")}">✕</button>
        </div>
      </div>
    </div>
    <div class="pm-body" id="pm-f-body"></div>`;
  host.appendChild(wrap);

  wrap.querySelector("#pm-ok")!.addEventListener("click", () => handlers.ok());
  wrap.querySelector("#pm-cancel")!.addEventListener("click", () => handlers.cancel());
  const previewButton = wrap.querySelector("#pm-preview")!;
  previewButton.addEventListener("click", () => {
    const next = previewButton.classList.toggle("on");
    handlers.update({ previewVisible: next });
    handlers.togglePreview?.(next);
  });

  const body = wrap.querySelector<HTMLElement>("#pm-f-body")!;

  // Flyout FeatureManager Mini-Tree inside PropertyManager
  const flyout = document.createElement("div");
  flyout.className = "pm-flyout-tree";
  const flyOpen = !collapsedGroups.has("pm-flyout");
  flyout.innerHTML = `
    <button type="button" class="pm-group-hd" id="pm-fly-hd"><span>${t("设计树")} (${escapeHTML(displayTitle(snap.title || "*零件"))})</span><span>${flyOpen ? "▾" : "▸"}</span></button>
    <div class="pm-flyout-list" id="pm-fly-list" ${flyOpen ? "" : "hidden"}>
      ${snap.sketches.map((s) => `<div class="node ${draft.sketchId === s.id ? "selected" : ""}" data-pick-sketch="${s.id}" style="--depth:1"><span class="ico">${icon("sketch")}</span><span class="label">${escapeHTML(s.name)}</span></div>`).join("")}
      ${snap.features.map((f) => `<div class="node ${draft.sourceFeature === f.id ? "selected" : ""}" data-pick-feat="${f.id}" style="--depth:1"><span class="ico">${icon(featureIconName(f.kind, f.op))}</span><span class="label">${escapeHTML(f.name)}</span></div>`).join("")}
    </div>`;
  if (isSurfaceTool(draft.kind)) renderSurfaceFields(body, snap, draft, units, handlers);
  else if (draft.kind !== "sheet" && draft.kind !== "loft" && draft.kind !== "pipe") body.appendChild(flyout);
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
  flyout.querySelectorAll<HTMLElement>("[data-pick-feat]").forEach((n) => {
    n.addEventListener("click", () => handlers.update({ sourceFeature: n.dataset.pickFeat! }));
  });

  if (draft.kind === "sheet" && draft.sheet && draft.sheetForm) renderSheetForm(body,draft.sheet,draft.sheetForm,units,handlers,draft.sheetPeers);
  else if (draft.kind === "sheet" && draft.sheet) renderSheetFields(body, draft.sheet, units, handlers, !!draft.editingFeatureId);
  if (draft.kind === "extrude" || draft.kind === "revolve" || draft.kind === "loft" || draft.kind === "pipe") {
    const opSeg = document.createElement("div");
    opSeg.className = "pm-row";
    opSeg.innerHTML = `
      <label>${t("操作类型")}</label>
      <div class="pm-seg">
        <button type="button" data-op="boss" class="${draft.op === "boss" ? "on" : ""}">${t("凸台")}</button>
        <button type="button" data-op="cut" class="${draft.op === "cut" ? "on" : ""}">${t("切除")}</button>
      </div>`;
    body.appendChild(opSeg);
  }

  const renderRegions = () => {
    const primary = snap.sketches.find(s => s.id === draft.sketchId);
    if (primary && !draft.thin) {
      const selected = selectedCells(primary, draft.contourIds);
      const rows = [primary, ...snap.sketches.filter(s => s !== primary && coplanar(primary,s))]
        .flatMap(s => (s.contours ?? []).map((c,i) => ({s,c,i})));
      if (rows.length || draft.contourIds?.length) {
        const visible = new Set(rows.map(({c}) => c.id));
        const unlisted = selected.filter(id => !visible.has(id));
        const labels = rows.map(({s,c,i},index) => {
          const nested = s.contours?.some(r => r.depth > 0);
          const name = t(c.depth ? "内部区域" : nested ? "外部区域" : "区域");
          const area = (c.area * UNIT_SCALE_FROM_MM[units] ** 2).toLocaleString(document.documentElement.lang || "zh-CN", {maximumSignificantDigits:5});
          return `<label class="pm-check"><input type="checkbox" data-region="${index}" ${selected.includes(c.id) ? "checked" : ""}/>${escapeHTML(s.name)} · ${name} ${i+1}（${area} ${u}²）</label>`;
        }).join("");
        const group = makeGroupBox("f-regions", t("所选轮廓（%d）").replace("%d", String(selected.length)),
          `<div class="pm-note">${t("单击草图区域选择，按住 Control 或 ⌘ 可多选。也可勾选同平面草图。")}</div>${labels}`);
        group.querySelectorAll<HTMLInputElement>("[data-region]").forEach(el => {
          el.onchange = () => {
            const id = rows[Number(el.dataset.region)]!.c.id;
            handlers.update(regionPatch(snap.sketches, primary.id, el.checked ? [...selected,id] : selected.filter(v => v !== id)));
          };
        });
        // Keep unmatched references visible until the user replaces or
        // explicitly clears them. Do not assign a similar looking region.
        if (unlisted.length) {
          const note = document.createElement("div");
          note.className = "pm-note";
          note.textContent = t("有 %d 个历史轮廓不在当前列表中，请核对草图或重新选择。").replace("%d", String(unlisted.length));
          group.appendChild(note);
        }
        if (draft.contourIds) {
          const reset = document.createElement("button");
          reset.type = "button";
          reset.id = "f-regions-auto";
          reset.textContent = t("按草图自动填充");
          reset.onclick = () => handlers.update({ contourIds: undefined, profileSketchIds: [] });
          group.appendChild(reset);
        }
        body.appendChild(group);
      }
    }
    return primary;
  };

  // port-part-adv: delegate advanced & extended feature fields to exclusive ui_part_adv module
  const renderedAdv = renderPartAdvFeatureFields(body, snap, draft, (patch,keepForm) => handlers.update(patch,keepForm), u, units);
  if (renderedAdv) {
    // Wire selbox focus switching below
  } else if (draft.kind === "extrude") {
    const endCond = extrusionMode(draft);
    const both = twoDirections(draft);
    const limit = extrusionTarget(draft);
    const point = extrusionLimitPoint(draft, snap);
    const label = limit === "vertex" ? (draft.targetDatumId ? t("终止参考点") : t("终止顶点")) : t("终止平面");
    const prompt = draft.targetDatumId ? t("引用失效，请重新选择终止目标") :
      limit === "vertex" ? t("在视口单击实体边线的端点") : t("在视口单击实体上的平面");
    const hint = point ? [point.x, point.y, point.z].map(v => toUserUnit(v, units)).join(", ") + " " + u : prompt;
    const pickActive = !!pickingLimit(draft);
    const offset = endCond === "offsetFromSurface";
    const depthDisabled = !offset && endCond !== "blind" && endCond !== "midplane";
    const dVal = toUserUnit(draft.depth, units);
    if (missingLimit(draft, snap)) wrap.querySelector<HTMLButtonElement>("#pm-ok")!.disabled = true;
    body.appendChild(makeGroupBox("f-dir1", "方向 1", `
      <div class="pm-row"><label>${t("草图轮廓")}</label><select id="f-sketch">${sketchOptions || `<option value="">${t("（无草图）")}</option>`}</select></div>
      <div class="pm-row"><label>${t("终止条件")}</label>
        <select id="f-endcond">
          <option value="blind" ${endCond === "blind" ? "selected" : ""}>${t("给定深度")}</option>
          <option value="through" ${endCond === "through" ? "selected" : ""}>${t("完全贯穿")}</option>
          <option value="midplane" ${endCond === "midplane" ? "selected" : ""}>${t("两侧对称")}</option>
          <option value="upToNext" ${endCond === "upToNext" ? "selected" : ""}>${t("成形到下一面")}</option>
          <option value="upToSurface" ${endCond === "upToSurface" ? "selected" : ""}>${t("成形到面或基准面")}</option>
          <option value="offsetFromSurface" ${offset ? "selected" : ""}>${t("距指定面指定的距离")}</option>
          <option value="upToVertex" ${limit === "vertex" ? "selected" : ""}>${t("成形到顶点或参考点")}</option>
        </select>
      </div>
      ${limit ? datumLimitOptions(snap, limit === "vertex", draft.targetDatumId) : ""}
      ${limit ? `<div id="f-limit" class="pm-selbox ${pickActive ? "active" : ""} ${point ? "populated" : ""}">
        <div class="pm-selbox-hd"><span>${label}</span>
          ${point || draft.targetDatumId ? `<button type="button" class="pm-selbox-clear" id="f-clear-limit">${t("清除")}</button>` : ""}
        </div>
        <div class="pm-chips" aria-live="polite"><span class="${point ? "pm-chip" : "pm-note"}">${escapeHTML(hint)}</span></div>
        ${!draft.thin ? `<button type="button" class="pm-selbox-clear" id="f-toggle-limit">${pickActive ? t("改选轮廓") : t("选择终止目标")}</button>` : ""}
      </div>` : ""}
      ${offset ? `<div class="pm-note">${t("正值在目标面前停止，负值越过目标面。")}</div>` : ""}
      <div class="pm-row">
        <label for="f-depth">${offset ? t("偏移距离") : t("深度")}</label>
        <div class="pm-spin"><input type="number" id="f-depth" value="${depthDisabled ? "" : dVal}" step="1" ${offset ? "" : 'min="0.01"'} ${depthDisabled ? "disabled" : ""}/><div class="pm-spin-btns"><button type="button" data-step="f-depth:1" ${depthDisabled ? "disabled" : ""}>▲</button><button type="button" data-step="f-depth:-1" ${depthDisabled ? "disabled" : ""}>▼</button></div></div>
        <span class="unit">${u}</span>
        <button type="button" class="pm-flip ${draft.reverse ? "on" : ""}" id="f-reverse-btn" title="${t("反向")}">⇄</button>
      </div>
      <div class="pm-row">
        <label>${t("拔模角度")}</label>
        <div class="pm-spin"><input type="number" id="f-draft" value="${draft.draft}" step="1" min="-44" max="44"/><div class="pm-spin-btns"><button type="button" data-step="f-draft:1">▲</button><button type="button" data-step="f-draft:-1">▼</button></div></div>
        <span class="unit">°</span>
      </div>
      <label class="pm-check"><input type="checkbox" id="f-reverse" ${draft.reverse ? "checked" : ""}/>${t("反方向")}</label>
      <label class="pm-check"><input type="checkbox" id="f-merge" ${draft.merge ? "checked" : ""}/>${t("合并结果")}</label>
    `));

    const primary = renderRegions();

    body.querySelector<HTMLSelectElement>("#f-limit-datum")?.addEventListener("change", e =>
      handlers.update(chooseDatumStop((e.currentTarget as HTMLSelectElement).value)));
    body.querySelector("#f-clear-limit")?.addEventListener("click", () => handlers.update(chooseDatumStop("")));
    body.querySelector("#f-toggle-limit")?.addEventListener("click", () =>
      handlers.update({ activeSlot: pickActive ? "profiles" : "limit" }));
    const d2Val = toUserUnit(draft.depth2 || draft.depth || 10, units);
    body.appendChild(makeGroupBox("f-dir2", "方向 2", `
      <label class="pm-check"><input type="checkbox" id="f-both" ${both ? "checked" : ""} ${endCond !== "blind" ? "disabled" : ""}/>${t("启用方向 2")}</label>
      <div class="pm-row"><label for="f-depth2">${t("方向 2 深度")}</label><input type="number" id="f-depth2" value="${d2Val}" step="1" min="0.01" ${both ? "" : "disabled"}/><span class="unit">${u}</span></div>
      ${both ? `<div class="pm-row"><label for="f-draft2">${t("方向 2 拔模角")}</label><input type="number" id="f-draft2" value="${draft.draft2 ?? 0}" step="any" min="-44.999" max="44.999"/><span class="unit">°</span></div>
        <div class="pm-note">${t("方向 2 拔模角为 0 时，延续方向 1 的斜率。")}</div>` : ""}
    `));

    const thinVal = toUserUnit(draft.thinThickness ?? 2, units);
    const ring = draft.thin && primary?.entities?.length === 1 && primary.entities[0]?.kind === "circle" &&
      (!draft.thinType || ["one", "oneDir", "reverse"].includes(draft.thinType));
    body.appendChild(makeGroupBox("f-thin", "薄壁特征", `
      <label class="pm-check"><input type="checkbox" id="f-thin-en" ${draft.thin ? "checked" : ""}/>${t("薄壁特征")}</label>
      ${ring ? `<div class="pm-row"><label for="f-thin-side">${t("薄壁方向")}</label><select id="f-thin-side">
        <option value="one" ${draft.thinType !== "reverse" ? "selected" : ""}>${t("向外偏置")}</option>
        <option value="reverse" ${draft.thinType === "reverse" ? "selected" : ""}>${t("向内偏置")}</option>
      </select></div>` : ""}
      <div class="pm-row"><label>${t("壁厚")}</label><input type="number" id="f-thin-t" value="${thinVal}" step="0.5" min="0.05" ${!draft.thin ? "disabled" : ""}/><span class="unit">${u}</span></div>
    `));
  } else if (draft.kind === "revolve") {
    const axes = (snap.sketches.find(s => s.id === draft.sketchId)?.entities ?? []).flatMap(e => {
      if (!e || (e.kind !== "line" && e.kind !== "centerline") || e.pts.length < 2) return [];
      const coords = e.pts.slice(0, 2).map(p => `(${toUserUnit(p.x, units).toFixed(2)}, ${toUserUnit(p.y, units).toFixed(2)})`);
      return [`<option value="${escapeHTML(e.id)}" ${draft.axisEntityId === e.id ? "selected" : ""}>${e.construction || e.kind === "centerline" ? "中心线" : "直线"} ${escapeHTML(e.id)} · ${coords.join(" → ")} ${u}</option>`];
    });
    body.appendChild(makeGroupBox("f-rev", "旋转参数", `
      <div class="pm-row"><label>${t("草图轮廓")}</label><select id="f-sketch">${sketchOptions || `<option value="">${t("（无草图）")}</option>`}</select></div>
      <div class="pm-row"><label>${t("旋转轴")}</label>
        <div class="pm-seg">
          <button type="button" data-axis="y" class="${!draft.axisEntityId && draft.axis === "y" ? "on" : ""}">${t("竖直 Y")}</button>
          <button type="button" data-axis="x" class="${!draft.axisEntityId && draft.axis === "x" ? "on" : ""}">${t("水平 X")}</button>
        </div>
        <button type="button" class="pm-flip ${draft.reverse ? "on" : ""}" id="f-reverse-btn" title="${t("反向")}">⇄</button>
      </div>
      ${axes.length ? `<div class="pm-row"><label>${t("草图轴线")}</label><select id="f-axis-line"><option value="">${t("使用 X / Y 轴")}</option>${axes.join("")}</select></div>` : ""}
      <div class="pm-row"><label>${t("终止条件")}</label><select id="f-rev-mode">
        <option value="blind" ${!draft.midplane && !draft.both ? "selected" : ""}>${t("单向")}</option>
        <option value="midplane" ${draft.midplane ? "selected" : ""}>${t("两侧对称")}</option>
        <option value="both" ${draft.both ? "selected" : ""}>${t("双向")}</option>
      </select></div>
      <div class="pm-row"><label>${draft.midplane ? "总角度" : "方向 1 角度"}</label><input type="number" id="f-angle" value="${draft.angle}" step="any" min="0.01" max="360"/><span class="unit">°</span></div>
      ${draft.both ? `<div class="pm-row"><label>${t("方向 2 角度")}</label><input type="number" id="f-angle2" value="${draft.angle2 ?? 90}" step="any" min="0.01" max="360"/><span class="unit">°</span></div><p class="pm-note">两个方向各至少 0.01°，合计不超过 360°。</p>` : ""}
      <label class="pm-check"><input type="checkbox" id="f-merge" ${draft.merge ? "checked" : ""}/>${t("合并结果")}</label>
      <label class="pm-check"><input type="checkbox" id="f-thin-en" ${draft.thin ? "checked" : ""}/>${t("薄壁特征")}</label>
    `));
    renderRegions();
  } else if (draft.kind === "hole") {
    const holeType = draft.holeType ?? (draft.counterbore > 0 ? "counterbore" : draft.countersink > 0 ? "countersink" : "straight");
    const normHoleType = normalizeHoleLookupType(holeType);
    const stdTable = handlers.holeStandards?.length ? handlers.holeStandards : DEFAULT_HOLE_STANDARDS;
    const holeStd = draft.holeStandard ?? "";
    const stdSizes = holeStd
      ? Array.from(new Set(stdTable.filter((s) => s.standard === holeStd && s.holeType === normHoleType).map((s) => s.size)))
      : [];
    const holeSize = holeStd && stdSizes.includes(draft.holeSize ?? "") ? (draft.holeSize ?? "") : (stdSizes[0] ?? "");
    const bottom = draft.drillPointAngle == null ? "legacy" : draft.drillPointAngle === 0 ? "flat" : "point";
    const sizeOptions = stdSizes.map((sz) => `<option value="${escapeHTML(sz)}" ${sz === holeSize ? "selected" : ""}>${escapeHTML(sz)}</option>`).join("");
    body.appendChild(makeGroupBox("f-hole", "异型孔规格", `
      <div class="pm-row"><label>${t("位置草图")}</label><select id="f-sketch">${sketchOptions || `<option value="">${t("（无草图）")}</option>`}</select></div>
      <div class="pm-row">
        <div class="pm-seg hole-types" role="group" aria-label="孔类型">
          <button type="button" data-hole="hole" class="${normHoleType === "hole" ? "on" : ""}">${t("直孔")}</button>
          <button type="button" data-hole="counterbore" class="${normHoleType === "counterbore" ? "on" : ""}">${t("柱沉头")}</button>
          <button type="button" data-hole="countersink" class="${normHoleType === "countersink" ? "on" : ""}">${t("锥沉头")}</button>
          <button type="button" data-hole="tap" class="${normHoleType === "tap" ? "on" : ""}" title="按规格开底孔，未生成螺纹牙型">${t("螺纹底孔")}</button>
        </div>
      </div>
      <div class="pm-row"><label>${t("标准")}</label>
        <select id="f-hstd">
          <option value="" ${holeStd === "" ? "selected" : ""}>${t("自定义")}</option>
          <option value="ISO" ${holeStd === "ISO" ? "selected" : ""}>${t("ISO 公制")}</option>
          <option value="ANSI" ${holeStd === "ANSI" ? "selected" : ""}>${t("ANSI 英制")}</option>
        </select>
      </div>
      ${holeStd ? `<div class="pm-row"><label>${t("规格尺寸")}</label>
        <select id="f-hsize">${sizeOptions}</select>
      </div>` : ""}
      <div class="pm-row"><label>${t("孔径")}</label><input type="number" id="f-dia" value="${toUserUnit(draft.diameter, units)}" step="0.5" min="0.1"/><span class="unit">${u}</span></div>
      <label class="pm-check"><input type="checkbox" id="f-through" ${draft.through ? "checked" : ""}/>${t("完全贯穿")}</label>
      <div class="pm-row"><label title="从支撑面到直孔终点，不含钻尖">${t("有效孔深")}</label><input type="number" id="f-depth" value="${toUserUnit(draft.depth, units)}" step="1" min="0.1" ${draft.through ? "disabled" : ""}/><span class="unit">${u}</span></div>
      ${draft.through ? "" : `<div class="pm-row"><label for="f-bottom">${t("孔底")}</label><select id="f-bottom">
        <option value="point" ${bottom === "point" ? "selected" : ""}>${t("钻尖")}</option>
        <option value="flat" ${bottom === "flat" ? "selected" : ""}>${t("平底")}</option>
        <option value="legacy" ${bottom === "legacy" ? "selected" : ""}>${t("自动（旧版）")}</option>
      </select></div>
      ${bottom === "point" ? `<div class="pm-row"><label for="f-tip">${t("钻尖夹角")}</label><input type="number" id="f-tip" list="drill-points" min="1" max="179" step="any" value="${draft.drillPointAngle}"/><span class="unit">°</span></div>
        <datalist id="drill-points"><option value="90"/><option value="118"/><option value="135"/></datalist>` : ""}
      <div class="pm-note">${bottom === "legacy" ? "有效孔深超过孔径的 0.3 倍时使用 118° 钻尖，较浅的孔为平底。" : "有效孔深从支撑面量起，不含钻尖。"}</div>`}
      ${normHoleType === "counterbore" ? `<div class="pm-row"><label>${t("柱沉头径")}</label><input type="number" id="f-cb" value="${toUserUnit(draft.counterbore, units)}" step="0.5" min="0"/><span class="unit">${u}</span></div>
      <div class="pm-row"><label>${t("沉头深度")}</label><input type="number" id="f-cbd" value="${toUserUnit(draft.counterboreDepth, units)}" step="0.5" min="0"/><span class="unit">${u}</span></div>
      ` : ""}
      ${normHoleType === "countersink" ? `<div class="pm-row"><label>${t("锥沉头径")}</label><input type="number" id="f-cs" value="${toUserUnit(draft.countersink, units)}" step="0.5" min="0"/><span class="unit">${u}</span></div>
      <div class="pm-row"><label>${t("锥沉头角")}</label><input type="number" id="f-csa" value="${draft.countersinkAngle}" step="1" min="1" max="179"/><span class="unit">°</span></div>` : ""}
      <div id="hole-preview" class="hole-preview" aria-live="polite"></div>
    `));
  } else if (draft.kind === "fillet" || draft.kind === "chamfer") {
    const isFillet = draft.kind === "fillet";
    const chamferMode = draft.chamferType ?? "equal";
    const grp = makeGroupBox("f-edge", isFillet ? "圆角项目" : "倒角项目", `
      <div class="pm-selbox ${activeSlot === "edges" ? "active" : ""} ${draft.edges.length ? "populated" : ""}" data-slot="edges">
        <div class="pm-selbox-hd"><span>要${isFillet ? "圆角" : "倒角"}的边线 (${draft.edges.length})</span><button type="button" class="pm-selbox-clear" id="f-clear-edges">${t("清除")}</button></div>
        <div class="pm-chips">${draft.edges.map((_, i) => `<span class="pm-chip">边线 ${i + 1}</span>`).join("") || `<span class="pm-note">在 3D 视图中单击边线（Ctrl/Shift 多选）</span>`}</div>
      </div>
      ${isFillet ? `
        <div class="pm-row"><label>${t("半径")}</label><div class="pm-spin"><input type="number" id="f-rad" value="${toUserUnit(draft.radius, units)}" step="0.5" min="0.01"/><div class="pm-spin-btns"><button type="button" data-step="f-rad:0.5">▲</button><button type="button" data-step="f-rad:-0.5">▼</button></div></div><span class="unit">${u}</span></div>
      ` : `
        <div class="pm-row"><label for="f-cmode">${t("倒角方式")}</label><select id="f-cmode">
          <option value="equal" ${chamferMode === "equal" ? "selected" : ""}>${t("等距")}</option>
          <option value="angleDistance" ${chamferMode === "angleDistance" ? "selected" : ""}>${t("距离-角度")}</option>
          <option value="distanceDistance" ${chamferMode === "distanceDistance" ? "selected" : ""}>${t("双距离")}</option>
        </select></div>
        <div class="pm-row"><label for="f-dist">${chamferMode === "distanceDistance" ? "距离 1" : "距离"}</label><div class="pm-spin"><input type="number" id="f-dist" value="${toUserUnit(draft.distance, units)}" step="0.5" min="0.01"/><div class="pm-spin-btns"><button type="button" data-step="f-dist:0.5">▲</button><button type="button" data-step="f-dist:-0.5">▼</button></div></div><span class="unit">${u}</span></div>
        ${chamferMode === "angleDistance" ? `<div class="pm-row"><label for="f-cang">${t("角度")}</label><input type="number" id="f-cang" value="${draft.chamferAngle ?? 45}" step="any" min="0" max="90"/><span class="unit">°</span></div>` : ""}
        ${chamferMode === "distanceDistance" ? `<div class="pm-row"><label for="f-dist2">${t("距离 2")}</label><input type="number" id="f-dist2" value="${toUserUnit(draft.distance2 ?? draft.distance,units)}" step="0.5" min="0.01"/><span class="unit">${u}</span></div>` : ""}
        ${chamferMode !== "equal" ? `<label class="pm-check"><input type="checkbox" id="f-reverse" ${draft.reverse ? "checked" : ""}/>${t("交换两侧")}</label>
        <div class="pm-note">预览中高亮倒角面。整圈延伸时第一侧为端面，可交换两侧。</div>` : ""}
      `}
      <label class="pm-check" title="对可识别的等截面圆角块或直槽，选一条端面边可处理完整相切外轮廓"><input type="checkbox" id="f-tanprop" ${draft.tangentPropagation ? "checked" : ""}/>${t("切线延伸")}</label>
      <div class="pm-note" id="detail-count" aria-live="polite"></div>
    `);
    body.appendChild(grp);
    grp.querySelector("#f-clear-edges")?.addEventListener("click", (e) => {
      e.stopPropagation();
      handlers.update({ edges: [] });
    });
  } else if (draft.kind === "shell") {
    const walls = {...draft.faceThickness};
    const overrides = Object.entries(walls);
    const grp = makeGroupBox("f-shell", "抽壳参数", `
      <div class="pm-row"><label>${t("默认壁厚")}</label><input type="number" id="f-thick" value="${toUserUnit(draft.thickness, units)}" step="any" min="0"/><span class="unit">${u}</span></div>
      <label class="pm-check"><input type="checkbox" id="f-shell-out" ${draft.shellOutward ? "checked" : ""}/>${t("向外抽壳")}</label>
      <div class="pm-selbox ${activeSlot === "faces" ? "active" : ""} ${draft.faces.length ? "populated" : ""}" data-slot="faces">
        <div class="pm-selbox-hd"><span>要移除的面 (${draft.faces.length})</span><button type="button" class="pm-selbox-clear" id="f-clear-faces">${t("清除")}</button></div>
        <div class="pm-chips">${draft.faces.map((_, i) => `<span class="pm-chip">面 ${i + 1}</span>`).join("") || `<span class="pm-note">${t("单击实体面移除（不选则生成封闭空心体）")}</span>`}</div>
      </div>
    `);
    body.appendChild(grp);
    const perFace = makeGroupBox("f-shell-walls", "多厚度设置", `
      <div class="pm-selbox ${activeSlot === "walls" ? "active" : ""} ${overrides.length ? "populated" : ""}" data-slot="walls">
        <div class="pm-selbox-hd"><span>指定壁厚的保留面 (${overrides.length})</span></div>
        <div class="pm-note">点击此处后在视口逐个选取保留面。未指定的面使用默认壁厚。</div>
      </div>
      ${overrides.map(([id,value],i) => `<div class="pm-row">
        <label for="wall-${i}" title="${escapeHTML(id)}">保留面 ${i+1}</label>
        <input type="number" required min="0" step="any" id="wall-${i}" data-wall="${i}" value="${Number((value/fromUserUnit(1,units)).toPrecision(12))}" />
        <span class="unit">${u}</span>
        <button type="button" class="pm-selbox-clear" data-unset="${i}" title="恢复默认壁厚" aria-label="保留面 ${i+1} 恢复默认壁厚">×</button>
      </div>`).join("")}
      ${overrides.length ? '<div class="pm-note">多厚度抽壳需使用可识别的平面或圆柱面，开口需为平面。</div>' : ""}
    `);
    body.appendChild(perFace);
    perFace.querySelectorAll<HTMLInputElement>("[data-wall]").forEach((field,i) => {
      field.addEventListener("input", () => {
        walls[overrides[i]![0]] = field.valueAsNumber > 0 ? fromUserUnit(field.valueAsNumber,units) : -1;
        handlers.update({faceThickness:{...walls}},true);
      });
    });
    perFace.querySelectorAll("[data-unset]").forEach((button,i) => {
      button.addEventListener("click", () => {
        delete walls[overrides[i]![0]];
        handlers.update({faceThickness:{...walls}});
      });
    });
    grp.querySelector("#f-clear-faces")?.addEventListener("click", (e) => {
      e.stopPropagation();
      handlers.update({ faces: [] });
    });
  } else if (draft.kind === "circularPattern") {
    const axisLabel = draft.axisRef ? draft.axisRef.topoId || "自定义轴" :
      snap.refAxes?.find(a => a.id === draft.refAxisId)?.name || draft.refAxisId;
    body.appendChild(makeGroupBox("f-cpat", "圆周阵列参数", `
      <div class="pm-row"><label>${t("要阵列特征")}</label><select id="f-src">${featureOptions || `<option value="">${t("（无）")}</option>`}</select></div>
      <div class="pm-row"><label>${t("阵列轴")}</label>
        <div class="pm-seg">
          <button type="button" data-axis="x" class="${!axisLabel && draft.axis === "x" ? "on" : ""}">X</button>
          <button type="button" data-axis="y" class="${!axisLabel && draft.axis === "y" ? "on" : ""}">Y</button>
          <button type="button" data-axis="z" class="${!axisLabel && draft.axis === "z" ? "on" : ""}">Z</button>
        </div>
      </div>
      ${axisLabel ? `<div class="pm-note">${escapeHTML(axisLabel)}</div>` : ""}
      <div class="pm-row"><label>${t("实例数")}</label><input type="number" id="f-count" value="${draft.count}" step="1" min="2"/></div>
      <div class="pm-row"><label>${t("角度")}</label><input type="number" id="f-angle" value="${draft.angle}" step="15" min="1" max="360"/><span class="unit">°</span></div>
    `));
  } else if (draft.kind === "pattern") {
    body.appendChild(makeGroupBox("f-lpat", "方向 1 线性阵列", `
      <div class="pm-row"><label>${t("要阵列特征")}</label><select id="f-src">${featureOptions || `<option value="">${t("（无）")}</option>`}</select></div>
      <div class="pm-row"><label>${t("实例数")}</label><input type="number" id="f-count" value="${draft.count}" step="1" min="2"/></div>
      <div class="pm-row"><label>${t("间距 X")}</label><input type="number" id="f-dx" value="${toUserUnit(draft.spacing.x, units)}" step="1"/><span class="unit">${u}</span></div>
      <div class="pm-row"><label>${t("间距 Y")}</label><input type="number" id="f-dy" value="${toUserUnit(draft.spacing.y, units)}" step="1"/><span class="unit">${u}</span></div>
      <div class="pm-row"><label>${t("间距 Z")}</label><input type="number" id="f-dz" value="${toUserUnit(draft.spacing.z, units)}" step="1"/><span class="unit">${u}</span></div>
    `));
  } else if (draft.kind === "pipe") {
    renderPipeFields(body,snap,draft,units,handlers);
  } else if (draft.kind === "sweep") {
    body.appendChild(makeGroupBox("f-sweep", "轮廓与路径", `
      <div class="pm-row"><label>${t("轮廓草图")}</label><select id="f-sketch">${sketchOptions || `<option value="">${t("（无）")}</option>`}</select></div>
      <div class="pm-row"><label>${t("路径草图")}</label><select id="f-path">${pathOptions || `<option value="">${t("（无）")}</option>`}</select></div>
    `));
  } else if (draft.kind === "loft") {
    renderSurfaceFields(body, snap, draft, units, handlers);
  } else if (draft.kind === "mirror") {
    const planeLabel = draft.mirrorPlaneFace ? draft.mirrorPlaneFace.topoId || "实体平面" :
      snap.refPlanes?.find(p => p.id === draft.refPlaneId)?.name || draft.refPlaneId;
    body.appendChild(makeGroupBox("f-mirror", "镜像基准面与实体", `
      <div class="pm-row"><label>${t("镜像面")}</label>
        <div class="pm-seg">
          <button type="button" data-mirror="Front" class="${!planeLabel && draft.mirrorPlane === "Front" ? "on" : ""}">${t("前视")}</button>
          <button type="button" data-mirror="Top" class="${!planeLabel && draft.mirrorPlane === "Top" ? "on" : ""}">${t("上视")}</button>
          <button type="button" data-mirror="${sidePlane()}" class="${!planeLabel && draft.mirrorPlane === sidePlane() ? "on" : ""}">${sideLabel()}</button>
        </div>
      </div>
      ${planeLabel ? `<div class="pm-note">${escapeHTML(planeLabel)}</div>` : ""}
      <label class="pm-check"><input type="checkbox" id="f-merge" ${draft.merge ? "checked" : ""}/>${t("合并实体")}</label>
    `));
  } else if (draft.kind === "scale") {
    body.appendChild(makeGroupBox("f-scale", "比例缩放", `
      <div class="pm-row"><label>${t("缩放比例")}</label><input type="number" id="f-scale" value="${draft.scaleFactor}" step="0.1" min="0.01"/><span class="unit">×</span></div>
    `));
  } else if (draft.kind === "draft") {
    body.appendChild(makeGroupBox("f-draft", "拔模参数", `
      <div class="pm-row"><label>${t("拔模角度")}</label><input type="number" id="f-draft" value="${draft.draft || 3}" step="1" min="-44" max="44"/><span class="unit">°</span></div>
      <div class="pm-selbox ${activeSlot === "faces" ? "active" : ""} ${draft.faces.length ? "populated" : ""}" data-slot="faces">
        <div class="pm-selbox-hd"><span>要拔模的面 (${draft.faces.length})</span></div>
        <div class="pm-chips">${draft.faces.map((_, i) => `<span class="pm-chip">面 ${i + 1}</span>`).join("") || `<span class="pm-note">${t("单击实体侧面选择拔模面")}</span>`}</div>
      </div>
    `));
  } else if (draft.kind === "rib") {
    body.appendChild(makeGroupBox("f-rib", "筋参数", `
      <div class="pm-row"><label>${t("草图")}</label><select id="f-sketch">${sketchOptions || `<option value="">${t("（无草图）")}</option>`}</select></div>
      <div class="pm-row"><label>${t("厚度")}</label><input type="number" id="f-thick" value="${toUserUnit(draft.thickness, units)}" step="0.5" min="0.1"/><span class="unit">${u}</span></div>
      <label class="pm-check"><input type="checkbox" id="f-reverse" ${draft.reverse ? "checked" : ""}/>${t("反转材料方向")}</label>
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
  const bindNumeric = (id: string, key: keyof FeatureDraft, linear = false) => {
    const el = body.querySelector<HTMLInputElement>(`#${id}`);
    el?.addEventListener("change", () => {
      let value = Number(el.value);
      if (linear) value = fromUserUnit(value, units);
      const patch: Partial<FeatureDraft> = { [key]: value };
      if (draft.kind === "hole" && key !== "depth") {
        // Keep focus and the OK button in place even if change fires on blur.
        if (value <= 0) Object.assign(patch, { [key]: -1 });
        if (draft.holeStandard && draft[key] !== value) {
          patch.holeStandard = "";
          patch.holeSize = "";
          const standard = body.querySelector<HTMLSelectElement>("#f-hstd");
          if (standard) standard.value = "";
          body.querySelector("#f-hsize")?.closest(".pm-row")?.remove();
        }
      }
      // An omitted angle defaults to a full revolution in legacy files.
      // A cleared field in the editor must instead fail validation.
      if (draft.kind === "revolve" && (key === "angle" || key === "angle2") && value <= 0)
        Object.assign(patch, { [key]: -1 });
      if ((key === "chamferAngle" || key === "distance2") && value <= 0) Object.assign(patch, { [key]: -1 });
      handlers.update(patch, ["hole","fillet","chamfer","shell","revolve"].includes(draft.kind));
    });
  };
  const bindLinear = (id: string, key: keyof FeatureDraft) => bindNumeric(id, key, true);
  const bindRaw = (id: string, key: keyof FeatureDraft) => bindNumeric(id, key);
  bindLinear("f-depth", "depth");
  bindLinear("f-depth2", "depth2");
  bindLinear("f-thin-t", "thinThickness");
  body.querySelector<HTMLSelectElement>("#f-thin-side")?.addEventListener("change", e =>
    handlers.update({ thinType: (e.target as HTMLSelectElement).value }));
  body.querySelector<HTMLSelectElement>("#f-cmode")?.addEventListener("change", e => {
    handlers.update({ chamferType: (e.target as HTMLSelectElement).value as FeatureDraft["chamferType"] });
  });
  bindLinear("f-dist", "distance");
  bindLinear("f-dist2", "distance2");
  bindLinear("f-rad", "radius");
  bindLinear("f-dia", "diameter");
  bindLinear("f-cb", "counterbore");
  bindLinear("f-cbd", "counterboreDepth");
  bindLinear("f-cs", "countersink");
  bindLinear("f-thick", "thickness");
  bindRaw("f-angle", "angle");
  bindRaw("f-angle2", "angle2");
  body.querySelector<HTMLSelectElement>("#f-rev-mode")?.addEventListener("change", e => {
    const mode = (e.target as HTMLSelectElement).value;
    const splitFull = mode === "both" && draft.angle === 360;
    handlers.update({endCondition:mode, midplane:mode==="midplane", both:mode==="both",
      angle:splitFull ? 180 : draft.angle, angle2:splitFull ? 180 : draft.angle2 || 90});
  });
  body.querySelector<HTMLSelectElement>("#f-axis-line")?.addEventListener("change", e =>
    handlers.update({axisEntityId:(e.target as HTMLSelectElement).value}));
  bindRaw("f-csa", "countersinkAngle");
  bindRaw("f-cang", "chamferAngle");
  bindRaw("f-count", "count");
  bindRaw("f-draft", "draft");
  bindRaw("f-draft2", "draft2");
  bindRaw("f-scale", "scaleFactor");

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
  body.querySelector<HTMLInputElement>("#f-both")?.addEventListener("change", e => {
    const both = (e.target as HTMLInputElement).checked;
    handlers.update(changeSecondDirection(draft, both));
  });
  body.querySelector<HTMLInputElement>("#f-through")?.addEventListener("change", e => {
    const through = (e.target as HTMLInputElement).checked;
    handlers.update({ through, endCondition: through ? "through" : "blind" });
  });
  body.querySelector<HTMLSelectElement>("#f-bottom")?.addEventListener("change", e => {
    const mode = (e.target as HTMLSelectElement).value;
    handlers.update({ drillPointAngle: mode === "legacy" ? undefined : mode === "flat" ? 0 : 118 });
  });
  body.querySelector<HTMLInputElement>("#f-tip")?.addEventListener("input", e => {
    const tip = e.target as HTMLInputElement;
    handlers.update({ drillPointAngle: tip.validity.valid && tip.value !== "" ? tip.valueAsNumber : -1 }, true);
  });
  checkbox("f-merge", "merge");
  checkbox("f-thin-en", "thin");
  checkbox("f-tanprop", "tangentPropagation");
  checkbox("f-shell-out", "shellOutward");

  body.querySelector("#f-reverse-btn")?.addEventListener("click", () => handlers.update({ reverse: !draft.reverse }));
  body.querySelector<HTMLSelectElement>("#f-endcond")?.addEventListener("change", (e) => {
    handlers.update(changeExtrusionEnd(draft, (e.target as HTMLSelectElement).value));
  });

  body.querySelector<HTMLSelectElement>("#f-sketch")?.addEventListener("change", (e) => handlers.update({ sketchId: (e.target as HTMLSelectElement).value, axisEntityId: "" }));
  body.querySelector<HTMLSelectElement>("#f-src")?.addEventListener("change", (e) => handlers.update({ sourceFeature: (e.target as HTMLSelectElement).value }));
  body.querySelector<HTMLSelectElement>("#f-path")?.addEventListener("change", (e) => handlers.update({ pathSketchId: (e.target as HTMLSelectElement).value }));

  body.querySelectorAll<HTMLButtonElement>("[data-op]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ op: b.dataset.op as "boss" | "cut" }));
  });
  body.querySelectorAll<HTMLButtonElement>("[data-axis]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ axis: b.dataset.axis as "x" | "y" | "z", axisEntityId: "", refAxisId: undefined, axisRef: undefined }));
  });
  body.querySelectorAll<HTMLButtonElement>("[data-mirror]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ mirrorPlane: b.dataset.mirror as StandardPlaneID, refPlaneId: undefined, mirrorPlaneFace: undefined }));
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

export function renderPlanePickPanel(host: HTMLElement, onPickPlane: (plane: StandardPlaneID) => void, onCancel: () => void, relink = false) {
  host.replaceChildren();
  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("sketch")} ${t(relink ? "编辑草图平面" : "创建草图")}</strong>
        <div class="pm-actions"><button type="button" class="iconbtn cancel" id="pm-cancel" title="${t("取消 (Esc)")}">✕</button></div>
      </div>
    </div>
    <div class="pm-body">
      <div class="pm-msg-box">${t(relink ? "选择新的基准面或实体平面。保留草图尺寸与约束，重建成功后应用更改。" : "单击基准面或实体平面开始绘制草图，也可从下方选择标准基准面。")}</div>
      <div class="pm-quick-planes">
        <button type="button" data-p="Front">${icon("plane")}<span>${t("前视基准面")} (XY)</span></button>
        <button type="button" data-p="Top">${icon("plane")}<span>${t("上视基准面")} (XZ)</span></button>
        <button type="button" data-p="${sidePlane()}">${icon("plane")}<span>${t(planeName(sidePlane()))} (YZ)</span></button>
      </div>
    </div>`;
  host.appendChild(wrap);
  wrap.querySelector("#pm-cancel")!.addEventListener("click", onCancel);
  wrap.querySelectorAll<HTMLButtonElement>("[data-p]").forEach((b) => {
    b.addEventListener("click", () => onPickPlane(b.dataset.p as StandardPlaneID));
  });
}

export interface MeasureResultUI {
  perimeter?: number;
  areaBasis?: string;
  majorRadius?: number;
  coneAngle?: number;
  position?: {x:number; y:number; z:number};
  showCenter?: boolean;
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
  rows: import("./measurement").MeasureRow[],
  result: MeasureResultUI | null,
  units: UnitSystem,
  handlers: { clear(): void; close(): void; changeMode(i:number, mode:string):void; remove(i:number):void },
  notice = "",
  error = "",
) {
  host.replaceChildren();
  const u = unitLabel(units);
  const summaryText = result?.summary ?? result?.label ?? "";
  const area = result?.area === undefined ? undefined : result.area * UNIT_SCALE_FROM_MM[units] ** 2;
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
      <div class="pm-selbox ${rows.length < 2 ? "active" : "populated"}">
        <div class="pm-selbox-hd"><span>测量选择 (${rows.length})</span><button type="button" class="pm-selbox-clear" id="m-clear">清除</button></div>
        ${rows.map(({label,mode,options}, i) => `
          <div class="measure-row">
            <span title="${escapeHTML(label)}">${escapeHTML(label)}</span>
            ${options.length>1 ? `<select data-measure-mode="${i}" aria-label="对象 ${i+1} 的测量方式">
              ${options.map(o => `<option value="${o.id}" ${mode === o.id ? "selected" : ""}>${o.label}</option>`).join("")}
            </select>` : ""}
            <button class="pm-selbox-clear" type="button" data-measure-remove="${i}" title="移除对象 ${i+1}">×</button>
          </div>`).join("") || `<span class="pm-note">选择面、边线、顶点、参考点或基准面。</span>`}
      </div>
      <div class="pm-note">${escapeHTML(notice)}平面、轴线和延长线按无限延伸计算。</div>
      ${error ? `<div class="pm-msg-box" role="alert">${escapeHTML(error)}</div>` : ""}
      ${result ? `
        <div class="pm-msg-box info"><strong>${escapeHTML(summaryText)}</strong></div>
        <div class="pm-dims">
          ${result.position ? (["x","y","z"] as const).map(k => `<span>${result.showCenter ? "圆心 " : ""}${k.toUpperCase()}</span><span>${toUserUnit(result.position![k],units)} ${u}</span>`).join("") : ""}
          ${result.distance !== undefined ? `<span>最短距离</span><span>${toUserUnit(result.distance, units)} ${u}</span>` : ""}
          ${result.dx !== undefined ? `<span>ΔX</span><span>${toUserUnit(result.dx, units)} ${u}</span>` : ""}
          ${result.dy !== undefined ? `<span>ΔY</span><span>${toUserUnit(result.dy, units)} ${u}</span>` : ""}
          ${result.dz !== undefined ? `<span>ΔZ</span><span>${toUserUnit(result.dz, units)} ${u}</span>` : ""}
          ${result.angle !== undefined ? `<span>夹角</span><span>${result.angle.toFixed(2)}°</span>` : ""}
          ${result.length !== undefined ? `<span>长度</span><span>${toUserUnit(result.length, units)} ${u}</span>` : ""}
          ${result.majorRadius !== undefined ? `<span>主半径</span><span>${toUserUnit(result.majorRadius, units)} ${u}</span>` : ""}
          ${result.coneAngle !== undefined ? `<span>锥角</span><span>${result.coneAngle.toFixed(3)}°</span>` : ""}
          ${result.radius !== undefined ? `<span>${result.majorRadius ? "管半径" : result.coneAngle ? "参考截面半径" : "半径"}</span><span>${toUserUnit(result.radius, units)} ${u}</span>` : ""}
          ${result.perimeter !== undefined ? `<span>周长（含内孔）</span><span>${toUserUnit(result.perimeter, units)} ${u}</span>` : ""}
          ${result.area !== undefined ? `<span>${result.areaBasis === "occt" ? "OCCT 面积" : "网格面积"}</span><span>${Number(area!.toPrecision(7))} ${u}²</span>` : ""}
        </div>` : ""}
    </div>`;
  host.appendChild(wrap);
  wrap.querySelector("#pm-cancel")!.addEventListener("click", handlers.close);
  wrap.querySelector("#m-clear")!.addEventListener("click", handlers.clear);
  wrap.querySelectorAll<HTMLSelectElement>("[data-measure-mode]").forEach(el =>
    el.addEventListener("change", () => handlers.changeMode(Number(el.dataset.measureMode), el.value)));
  wrap.querySelectorAll<HTMLButtonElement>("[data-measure-remove]").forEach(el =>
    el.addEventListener("click", () => handlers.remove(Number(el.dataset.measureRemove))));
}

export interface MassResultUI {
  basis?: string;
  volume: number;
  area: number;
  density?: number;
  mass?: number;
  com?: { x: number; y: number; z: number };
  centerOfMass?: { x: number; y: number; z: number };
}

export function renderMassPanel(host: HTMLElement, res: MassResultUI, units: UnitSystem, onClose: () => void) {
  host.replaceChildren();
  const u = unitLabel(units);
  const com = res.centerOfMass ?? res.com;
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
      <div class="pm-note" id="pm-mass-basis">${res.basis === "occt" ? "OCCT 实体积分" : "网格近似"}</div>
      <div class="pm-dims">
        <span>密度</span><span>${(res.density ?? 0.00785).toFixed(5)} g/mm³</span>
        <span>质量</span><span>${(res.mass ?? res.volume * (res.density ?? 0.00785)).toFixed(2)} g</span>
        <span>体积</span><span>${res.volume.toFixed(2)} mm³</span>
        <span>表面积</span><span>${res.area.toFixed(2)} mm²</span>
        ${com ? `<span>重心 X</span><span>${toUserUnit(com.x, units)} ${u}</span><span>重心 Y</span><span>${toUserUnit(com.y, units)} ${u}</span><span>重心 Z</span><span>${toUserUnit(com.z, units)} ${u}</span>` : ""}
      </div>
    </div>`;
  host.appendChild(wrap);
  wrap.querySelector("#pm-cancel")!.addEventListener("click", onClose);
}

export interface CheckGeometryResultUI {
  valid: boolean;
  bodyCount: number;
  triangleCount: number;
  openEdges: number;
  nonManifoldEdges: number;
  invertedBodies: number;
  minVolume: number;
  summary: string;
}

export function renderProfileReport(host: HTMLElement, report: ProfileReport,
  onSelect: (issue: ProfileIssue) => void, onClose: () => void, onRepair?: () => void) {
  const issues = report.issues ?? [];
  const exact = report.exact;
  host.innerHTML = `<div class="property">
    <div class="pm-head"><div class="pm-title-row"><strong>检查草图</strong>
      <button type="button" class="iconbtn cancel" id="pm-cancel" title="关闭 (Esc)">✕</button></div></div>
    <div class="pm-body">
      <div class="pm-msg-box ${report.extrudable && !issues.length ? "info" : ""}">${escapeHTML(report.summary)}</div>
      <p class="pm-note">普通拉伸按采样轮廓检查，忽略构造线和孤立点。</p>
      ${onRepair ? '<button type="button" class="nd-btn" id="repair-gaps">修复草图轮廓…</button>' : ''}
      ${exact ? `<div id="profile-exact" class="pm-msg-box ${exact.eligible ? "info" : ""}">
        <strong>精确截面 · ${exact.eligible ? "可构面" : "不可构面"}</strong>
        ${exact.eligible ? `<div class="pm-dims">
          <span>净面积</span><span>${Number((exact.area ?? 0).toPrecision(9))} mm²</span>
          <span>闭合环</span><span>${exact.loops ?? 0}</span>
          ${exact.quadratics ? `<span>二次曲线段</span><span>${exact.quadratics}</span>` : ""}
          ${exact.cubics ? `<span>三次曲线段</span><span>${exact.cubics}</span>` : ""}
          </div>${exact.maxJoinGap ? `<small>构面时将接合端点，最大间隙 ${Number(exact.maxJoinGap.toPrecision(4))} mm。草图坐标保留。</small>` : ""}` :
          `<p>${escapeHTML(exact.error ?? "")}</p>`}
      </div><p class="pm-note">只检查截面。完整零件可用“精确几何”验证。</p>` : ""}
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
  if (onRepair) host.querySelector("#repair-gaps")?.addEventListener("click",onRepair);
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
        <span>非流形边</span><span>${res.nonManifoldEdges}</span>
        <span>反转实体</span><span>${res.invertedBodies}</span>
        <span>最小体积</span><span>${res.minVolume.toFixed(2)} mm³</span>
      </div>
    </div>`;
  host.appendChild(wrap);
  wrap.querySelector("#pm-cancel")!.addEventListener("click", onClose);
}

export function renderSectionPanel(
  host: HTMLElement,
  state: { plane: SectionPresetPlane; offset: number; flip: boolean },
  units: UnitSystem,
  handlers: { update(patch: Partial<{ plane: SectionPresetPlane; offset: number; flip: boolean }>): void; ok(): void; cancel(): void },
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
          ${gbViewsEnabled() ? "" : `<button type="button" data-sp="Right" class="${state.plane === "Right" ? "on" : ""}">右视</button>`}
          <button type="button" data-sp="Left" class="${state.plane === "Left" ? "on" : ""}">左视</button>
        </div>
      </div>
      <div class="pm-row">
        <label>偏移距离</label>
        <input type="number" id="sec-off" step="1" value="${toUserUnit(state.offset, units)}"/>
        <span class="unit">${u}</span>
        <button type="button" class="pm-flip ${state.flip ? "on" : ""}" id="sec-flip" title="反向">⇄</button>
      </div>
      <div class="pm-note">提示：在视口中拖动剖面边框或在剖面上拖动即可实时调整偏移。</div>
    </div>`;
  host.appendChild(wrap);
  wrap.querySelector("#pm-ok")!.addEventListener("click", handlers.ok);
  wrap.querySelector("#pm-cancel")!.addEventListener("click", handlers.cancel);
  wrap.querySelectorAll<HTMLButtonElement>("[data-sp]").forEach((b) => {
    b.addEventListener("click", () => handlers.update({ plane: b.dataset.sp as SectionPresetPlane }));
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
  onOrientation: (button: HTMLButtonElement) => void,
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
    btn.title = t(title);
    const orientation = cmd === "view:orient";
    if (orientation) {
      btn.setAttribute("aria-expanded", "false");
      btn.setAttribute("aria-controls", "view-orientation-panel");
    }
    btn.innerHTML = `${icon(ic)}${menuItems || orientation ? `<span class="htool-caret">▾</span>` : ""}`;
    btn.addEventListener("click", (e) => {
      e.stopPropagation();
      if (orientation) {
        onOrientation(btn);
      } else if (menuItems) {
        hideAllPopups();
        const r = btn.getBoundingClientRect();
        showContextMenu(menuItems(), r.left, r.bottom + 4, onCommand, "menu-dropdown");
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
  addTool("view:orient", "viewOrient", "视图定向 (Space)");
  addTool(`style:${state.displayStyle}`, state.displayStyle, `显示样式 (${styleDisplayName(state.displayStyle)})`, false, () => [
    { id: "style:shadedEdges", label: "带边线上色", icon: "shadedEdges", checked: state.displayStyle === "shadedEdges" },
    { id: "style:shaded", label: "上色", icon: "shaded", checked: state.displayStyle === "shaded" },
    { id: "style:hlv", label: "消除隐藏线", icon: "hlv", checked: state.displayStyle === "hlv" },
    { id: "style:hidden", label: "隐藏线可见", icon: "hidden", checked: state.displayStyle === "hidden" },
    { id: "style:wire", label: "线架图", icon: "wire", checked: state.displayStyle === "wire" },
    { separator:true },
    { id:"view:perspective", label:"透视图", checked:viewControls().perspective },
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
    { id: "evaluate:material", label: "材质与渲染…", icon: "material" },
    { id: "appearance:steel", label: "钢灰色", icon: "material" },
    { id: "appearance:aluminum", label: "铝白色", icon: "material" },
    { id: "appearance:brass", label: "黄铜色", icon: "material" },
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
  atCursor?: { x: number; y: number } | null,
) {
  if (!root) return;
  root.classList.toggle("teleported", !!atCursor);
  root.style.left = root.style.top = root.style.maxWidth = "";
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
  if (atCursor) {
    const vp = root.closest("#viewport")?.getBoundingClientRect();
    if (!vp) return;
    root.style.maxWidth = Math.max(1, vp.width - 16) + "px";
    const x = atCursor.x + 12 + root.offsetWidth <= vp.right - 8
      ? atCursor.x + 12 : atCursor.x - 12 - root.offsetWidth;
    root.style.left = Math.max(vp.left + 8, x) + "px";
    root.style.top = Math.max(vp.top + 8, Math.min(vp.bottom - 8 - root.offsetHeight, atCursor.y + 12)) + "px";
  }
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
  axisAngle?: boolean;
  allowFlip?: boolean;
}

// The unit conversion already controls display precision. A fixed decimal
// cutoff here could turn a valid small value (especially in metres) into zero.
export function dimensionInputValue(value: number): string {
  return String(value);
}

export function showInlineDimensionInput(opts: InlineDimensionOpts): Promise<{ value: number; flip?: boolean } | null> {
  return new Promise((resolve) => {
    hideAllPopups();
    const box = document.createElement("div");
    box.className = "dim-popover";
    box.setAttribute("role", "dialog");
    box.setAttribute("aria-label", "修改尺寸");
    let flipped = false;
    box.innerHTML = `
      <div class="dim-title">修改</div>
      <div class="dim-actions">
        <button type="button" class="ok" id="dp-ok" title="确定 (Enter)" aria-label="确定"><svg viewBox="0 0 20 20"><path d="M2 10l5 5L18 4" fill="none" stroke="currentColor" stroke-width="3"/></svg></button>
        <button type="button" id="dp-cancel" title="取消 (Esc)" aria-label="取消">${icon("cancel")}</button>
        ${opts.allowFlip ? `<button type="button" id="dp-flip" title="反向" aria-label="反向" aria-pressed="false">⇄</button>` : ""}
        <button type="button" id="dp-reset" title="恢复初始值" aria-label="恢复初始值">${icon("undo")}</button>
      </div>
      <label class="dim-name" for="dp-val" title="${escapeHTML(opts.label)}">${escapeHTML(opts.label)}</label>
      <input class="dim-pop-input" id="dp-val" aria-label="${escapeHTML(opts.label)}" type="number" step="any" value="${dimensionInputValue(opts.value)}" />
      <div class="dim-pop-unit">单位<span>${escapeHTML(opts.unit ?? (opts.isAngle ? "°" : "mm"))}</span></div>`;

    let settled = false;
    const finish = (res: { value: number; flip?: boolean } | null) => {
      if (settled) return;
      settled = true;
      activeFloatingCleanups.delete(box);
      activeFloatingEls = activeFloatingEls.filter((x) => x !== box);
      box.remove();
      resolve(res);
    };

    const input = box.querySelector<HTMLInputElement>("#dp-val")!;
    mountPopup(box, opts.x + 12, opts.y + 12, 8, () => finish(null));
    positionCadPopup(box, input, opts.x + 12, opts.y + 12);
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
      if (input.value!=="" && Number.isFinite(v) && (opts.axisAngle ? Math.abs(v)<=360 : v>0)) finish({ value: v, flip: flipped });
      else {
        input.setAttribute("aria-invalid", "true");
        input.focus();
        input.select();
      }
    };
    input.addEventListener("input", () => input.removeAttribute("aria-invalid"));

    box.querySelector("#dp-ok")!.addEventListener("click", commit);
    box.querySelector("#dp-cancel")!.addEventListener("click", () => finish(null));
    box.querySelector("#dp-reset")!.addEventListener("click", () => {
      input.value = input.defaultValue;
      input.removeAttribute("aria-invalid");
      input.focus();
      input.select();
    });
    const flip = box.querySelector("#dp-flip");
    flip?.addEventListener("click", () => {
      flipped = !flipped;
      flip.setAttribute("aria-pressed", String(flipped));
      input.focus();
    });

    box.addEventListener("keydown", (e) => {
      e.stopPropagation();
      if (e.key === "Escape") { e.preventDefault(); finish(null); }
      if (e.key === "Enter" && e.target === input && !e.isComposing) { e.preventDefault(); commit(); }
    });
  });
}

// Reuse the ribbon catalogue, including flyout choices. Only the order and
// the short labels belong to this palette. The current document decides
// which commands can be used, even when S is pressed during an edit.
export function shortcutLayout(ui:UIOptions) {
  const s=ui.snapshot, tab=ui.tab;
  const specs=new Map(allSearchableCommands(commandTabs(s.docType)).map(({spec})=>[spec.id,spec]));
  const layout=(title:string,keys:string[])=>({
    title:title+"快捷栏",
    items:keys.flatMap(key=>{
      const [id,label]=key.split("|");
      const spec=specs.get(id!);
      return spec?[{...spec,label:label||spec.label,...resolveCommandDisabled(spec,ui)}]:[];
    }),
  });
  const catalogue=(t:Tab)=>COMMANDS[t].map(c=>c.id);
  if (s.sketch3d) {
    for(const [id,label,icon] of [
      ["3d_line","直线","line"],["3d_centerline","中心线","centerline"],["3d_arc","圆弧","arc"],
      ["3d_spline","样条","spline"],["3d_point","点","point"],["3d_dimension","尺寸","dimension"],
    ] as const) specs.set(id,{id,label,icon});
    return layout("三维草图",["3d_line","3d_centerline","3d_arc","3d_spline",
      "3d_point","3d_dimension","view:fit","sketch:finish"]);
  }
  if (s.sketch) return layout("草图",["sketch:line|直线","sketch:centerline","sketch:rect|边角矩形","sketch:rectCenter",
    "sketch:circle|圆","sketch:arc|圆弧","sketch:slot|直槽口","sketch:dimension|智能尺寸",
    "sketch:trim|剪裁","sketch:offset|等距","sketch:construction|构造线","sketch:finish"]);
  if (s.docType==="assembly") {
    if (tab==="transmission") return layout(TAB_LABELS[tab],[...catalogue(tab).map(id=>id==="asm:driveExample"?id+"|联动示例":id),
      "asm:mate","asm:move","view:fit","asm:interference"]);
    return layout("装配体",["asm:insert","asm:mate","asm:move","asm:toolbox",
      "asm:linearPattern|线性阵列","asm:mirror|镜像","asm:explode","asm:interference",
      "asm:motion","evaluate:measure","view:normalTo","view:fit"]);
  }
  if (s.docType==="drawing") return layout("工程图",["drw:standard3","drw:modelView","drw:projected","drw:section|剖面视图",
    "drw:detail","drw:dimension","drw:holeCallout","drw:centermark",
    "drw:note","drw:balloon","drw:bom","drw:fit|适合窗口"]);
  if (tab==="sheetMetal" || tab==="features" && s.features?.[0]?.kind==="sheet")
    return layout("钣金",catalogue("sheetMetal").filter(id=>id.startsWith("sheet:")||id==="feature:sheet"));
  if (tab==="weldments" || tab==="plastics") return layout(TAB_LABELS[tab],[...catalogue(tab),"view:normalTo","evaluate:measure"]);
  return layout("零件",["sketch:new|草图绘制","feature:extrude|拉伸凸台","feature:extrudeCut|拉伸切除","feature:revolve|旋转凸台",
    "feature:hole|异型孔","feature:fillet","feature:chamfer","feature:shell",
    "feature:pattern|线性阵列","view:normalTo","view:fit","evaluate:measure"]);
}

export function showShortcutBar(opts: {
  ui: UIOptions;
  x: number;
  y: number;
  onCommand: (cmd: string) => void;
}) {
  hideAllPopups();
  const {title,items}=shortcutLayout(opts.ui);
  const enabled=items.filter(a=>!a.disabled);
  if (nativeCanvas) {
    void nativeDialog(title,"",enabled.map(({id,label})=>({id,label}))).then(r=>{
      if (enabled.some(item=>item.id===r.id)) opts.onCommand(r.id);
    });
    return;
  }
  const bar = document.createElement("div");
  bar.className = "shortcut-bar";
  bar.setAttribute("role","toolbar");
  bar.setAttribute("aria-label",title);
  bar.innerHTML = `<div class="sb-title"><span>${title} (S)</span><span>Esc 关闭</span></div><div class="sb-grid"></div>`;
  const grid = bar.querySelector<HTMLElement>(".sb-grid")!;
  const buttons=items.map(it=>{
    const b = document.createElement("button");
    b.type = "button";
    b.className = "sb-btn";
    b.disabled=!!it.disabled;
    b.title = t(it.reason || it.label);
    b.dataset.cmd=it.id;
    b.innerHTML = `${icon(it.icon)}<span>${escapeHTML(t(it.label))}</span>`;
    b.addEventListener("click", () => {
      hideAllPopups();
      opts.onCommand(it.id);
    });
    grid.appendChild(b);
    return b;
  });
  // Consume navigation here to protect the underlying sketch, timeline or
  // pending PropertyManager. A disabled command is never the focus target.
  const columns=4;
  function focusFrom(start:number,step:number){
    for(let i=0;i<buttons.length;i++){
      const b=buttons[(start+step*i+buttons.length*columns)%buttons.length];
      if(b && !b.disabled){b.focus({preventScroll:true});return;}
    }
  }
  bar.addEventListener("keydown",e=>{
    if(e.isComposing || e.ctrlKey || e.metaKey || e.altKey)return;
    const ix=buttons.indexOf(document.activeElement as HTMLButtonElement);
    if(e.key==="Escape" || e.key.toLowerCase()==="s"){
      if (!e.repeat) hideAllPopups();
    }else if(e.key==="Enter" || e.key===" "){
      if(!e.repeat)buttons[ix]?.click();
    }else if(e.key==="Home")focusFrom(0,1);
    else if(e.key==="End")focusFrom(buttons.length-1,-1);
    else {
      const step=e.key==="ArrowDown"?columns:e.key==="ArrowUp"?-columns:
        e.key==="ArrowLeft"?-1:e.key==="ArrowRight"?1:e.key==="Tab"?(e.shiftKey?-1:1):0;
      if(!step)return;
      focusFrom(ix+step,step);
    }
    e.preventDefault();
    e.stopPropagation();
  });
  mountPopup(bar,opts.x-10,opts.y-10);
  if(enabled.length)focusFrom(0,1);
  else {bar.tabIndex=-1;bar.focus({preventScroll:true});}
}

export function showViewOrientationPopup(opts: {
  viewport: HTMLElement;
  anchor?: () => { x: number; y: number };
  trigger?: HTMLElement;
  rotation: Quaternion;
  currentView: string;
  canPrevious: boolean;
  onCommand: (cmd: string) => void;
  onDirection: (normal: Vector3) => void;
}) {
  if (document.getElementById("view-orientation-panel")) {
    hideAllPopups();
    return;
  }
  hideAllPopups();
  const pop = document.createElement("div");
  pop.id = "view-orientation-panel";
  pop.className = "orient-popover";
  pop.tabIndex = -1;
  pop.setAttribute("role", "group");
  pop.setAttribute("aria-label", t("视图定向"));
  const views: readonly (readonly [view: string, label: string, markup: string, key: string, area: string])[] = [
    ["iso", "等轴测", icon("viewOrient"), "Ctrl+7", "iso"],
    ["top", "上视", orientationFaceIcon("top"), "Ctrl+5", "top"],
    ["left", "左视", orientationFaceIcon("left"), gbViewsEnabled() ? "Ctrl+3 / Ctrl+4" : "Ctrl+3", "left"],
    ["front", "前视", orientationFaceIcon("front"), "Ctrl+1", "front"],
    ["right", "右视", orientationFaceIcon("right"), gbViewsEnabled() ? "" : "Ctrl+4", "right"],
    ["back", "后视", orientationFaceIcon("back"), "Ctrl+2", "back"],
    ["bottom", "下视", orientationFaceIcon("bottom"), "Ctrl+6", "bottom"],
    ["normalTo", "正视于", icon("normalTo"), "Ctrl+8", "normal"],
    ["prev", "上一视图", icon("prevView"), "", ""],
    ["fit", "适合窗口", icon("viewFit"), "F", ""],
    ["perspective", "透视图", icon("perspectiveView"), "", ""],
  ];
  pop.innerHTML = `<div class="orient-hd"><span>${escapeHTML(t("视图定向"))}</span><button type="button" class="orient-close" aria-label="${escapeHTML(t("关闭"))}" title="Esc">×</button></div><div class="orient-grid"></div><div class="orient-actions"></div>`;
  const grid = pop.querySelector<HTMLElement>(".orient-grid")!;
  const actions = pop.querySelector<HTMLElement>(".orient-actions")!;
  const focusBack = () => {
    const target = opts.trigger?.isConnected ? opts.trigger : opts.viewport.querySelector<HTMLElement>("#canvas");
    target?.focus({ preventScroll: true });
  };
  const dismiss = () => {
    hideAllPopups();
    focusBack();
  };
  const selectView = (view: string) => {
    dismiss();
    opts.onCommand("view:" + view);
  };
  for (const [view, label, markup, key, area] of views) {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "orient-btn";
    b.dataset.view = view;
    b.setAttribute("aria-label", t(label));
    b.title = key ? `${t(label)} (${key})` : t(label);
    if (area) b.style.gridArea = area;
    if (view === "perspective") b.setAttribute("aria-pressed", String(viewControls().perspective));
    else if (area && view !== "normalTo") b.setAttribute("aria-pressed", String(opts.currentView === label));
    b.disabled = view === "prev" && !opts.canPrevious;
    b.innerHTML = markup;
    b.addEventListener("click", () => selectView(view));
    (area ? grid : actions).appendChild(b);
  }
  pop.querySelector(".orient-close")!.addEventListener("click", dismiss);
  const cube = orientationCube(opts.rotation, selectView, normal => {
    dismiss();
    opts.onDirection(normal);
  });
  opts.viewport.appendChild(cube);
  const position = () => {
    const viewport = opts.viewport.getBoundingClientRect();
    const { width, height } = pop.getBoundingClientRect();
    const { x, y } = opts.anchor?.() ?? { x: viewport.right - width - 12, y: viewport.top + 42 };
    const left = Math.max(viewport.left + 4, Math.min(viewport.right - width - 4, x));
    const top = Math.max(viewport.top + 4, Math.min(viewport.bottom - height - 4, y));
    pop.style.left = `${left}px`;
    pop.style.top = `${top}px`;

    let centerX = viewport.width / 2;
    let centerY = viewport.height / 2;
    let size = Math.min(viewport.width * .78, viewport.height * .82, 700);
    const panelX = left - viewport.left;
    const panelY = top - viewport.top;
    const radius = size / 2;
    if (panelX < centerX + radius && panelX + width > centerX - radius &&
        panelY < centerY + radius && panelY + height > centerY - radius) {
      const below = viewport.height - panelY - height - 8;
      const right = viewport.width - panelX - width - 8;
      const left = panelX - 8;
      if (below >= Math.min(size, Math.max(left, right))) {
        centerY = viewport.height - below / 2;
        size = Math.min(size, below);
      } else {
        centerX = left >= right ? left / 2 : viewport.width - right / 2;
        size = Math.min(size, Math.max(left, right));
      }
    }
    Object.assign(cube.style, { left: `${centerX}px`, top: `${centerY}px`, width: `${size}px`, height: `${size}px` });
  };
  const onKey = (e: KeyboardEvent) => {
    if (e.isComposing) return;
    if (e.key === "Escape" || (e.key === " " && e.target === pop)) {
      e.preventDefault();
      e.stopPropagation();
      if (!e.repeat) dismiss();
      return;
    }
    if (e.key === "Tab" && !e.ctrlKey && !e.metaKey && !e.altKey) {
      const controls = [...pop.querySelectorAll<HTMLButtonElement>("button:enabled"), ...cube.querySelectorAll<SVGElement>("polygon")];
      const index = controls.indexOf(document.activeElement as HTMLButtonElement | SVGElement);
      const next = e.shiftKey ? index < 1 ? controls.length - 1 : index - 1 : (index + 1) % controls.length;
      controls[next]?.focus();
      e.preventDefault();
      e.stopPropagation();
    }
  };
  const resize = new ResizeObserver(position);
  const cleanup = () => {
    resize.disconnect();
    window.removeEventListener("resize", position);
    window.removeEventListener("keydown", onKey, true);
    opts.trigger?.setAttribute("aria-expanded", "false");
    cube.remove();
    pop.remove();
  };
  mountPopup(pop, 0, 0, 4, cleanup);
  position();
  resize.observe(opts.viewport);
  window.addEventListener("resize", position);
  window.addEventListener("keydown", onKey, true);
  opts.trigger?.setAttribute("aria-expanded", "true");
  pop.focus({ preventScroll: true });
}

export function showContextToolbar(items: ContextAction[], x: number, y: number, onAction: (id: string) => void) {
  if(nativeCanvas){nativeToolbar(items.filter(a=>!a.disabled),onAction);return;}
  document.querySelectorAll(".context-toolbar").forEach((el) => el.remove());
  if (items.length === 0) return;
  const bar = document.createElement("div");
  bar.className = "context-toolbar";
  for (const it of items) {
    const b = document.createElement("button");
    b.type = "button";
    b.className = `ct-btn ${it.danger ? "danger" : ""}`;
    if (it.disabled) b.disabled = true;
    b.innerHTML = `${icon(it.icon)}<span>${escapeHTML(t(it.label))}</span>`;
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

interface OtherChoice {
  label: string;
  detail: string;
  icon: string;
  face?: boolean;
}

/** Capture Tab, wheel and direct canvas confirmation only for the lifetime
 * of the popup. Cleanup restores hidden faces on every dismissal path. */
export function showSelectOther(choices: OtherChoice[], canvas: HTMLCanvasElement, x: number, y: number, handlers: {
  preview(index: number): void;
  select(index: number, additive: boolean): void;
  hide?(index: number): boolean;
  close(): void;
}) {
  hideAllPopups();
  if (!choices.length) return;
  const menu = document.createElement("div");
  menu.className = "other-menu";
  const controls = new AbortController();
  const { signal } = controls;
  const list = document.createElement("div");
  list.className = "other-list";
  list.role = "listbox";
  list.setAttribute("aria-label", "选择其他");
  const title = document.createElement("strong");
  title.textContent = "选择其他";
  const tip = document.createElement("small");
  tip.textContent = "Tab / 滚轮切换 · 单击确认 · Esc 退出";
  if (handlers.hide && choices.some(c => c.face)) tip.textContent += " · 右键隐藏面";
  menu.append(title,list,tip);

  let active = -1;
  const rows = choices.map((choice,i) => {
    const row = document.createElement("button");
    row.type = "button";
    row.role = "option";
    row.tabIndex = -1;
    row.className = "ctx-item";
    row.innerHTML = icon(choice.icon);
    const label = document.createElement("span");
    label.textContent = choice.label;
    const detail = document.createElement("small");
    detail.textContent = choice.detail;
    row.title = choice.label + " · " + choice.detail;
    row.append(label,detail);
    // Scrolling rows under a stationary pointer must not undo Tab.
    row.onpointermove = () => highlight(i);
    row.onclick = e => choose(i,e);
    row.oncontextmenu = e => { e.preventDefault(); hide(i); };
    list.appendChild(row);
    return row;
  });

  function highlight(index: number, scroll = false) {
    if (!rows[index] || rows[index]!.disabled || index === active) return;
    rows[active]?.setAttribute("aria-selected","false");
    active = index;
    const row = rows[active]!;
    row.setAttribute("aria-selected","true");
    if (scroll) row.scrollIntoView({block:"nearest"});
    handlers.preview(active);
  }
  function cycle(step: number) {
    for (let n = 1; n <= rows.length; n++) {
      const i = (active + step*n + rows.length) % rows.length;
      if (!rows[i]!.disabled) { highlight(i,true); return; }
    }
    hideAllPopups();
  }
  function choose(index: number, e: MouseEvent | KeyboardEvent) {
    if (!rows[index] || rows[index]!.disabled) return;
    hideAllPopups();
    handlers.select(index, e.ctrlKey || e.metaKey || e.shiftKey);
  }
  function hide(index: number) {
    if (index < 0 || rows[index]!.disabled || !choices[index]!.face || !handlers.hide?.(index)) return;
    rows[index]!.disabled = true;
    if (index === active) cycle(1);
  }
  const options = {capture:true, signal};
  window.addEventListener("keydown", e => {
    if (e.key === "Escape") hideAllPopups();
    else if (e.key === "Enter" || e.key === " ") choose(active,e);
    else if (e.key === "Tab" || e.key === "ArrowDown" || e.key === "ArrowUp") {
      cycle(e.shiftKey || e.key === "ArrowUp" ? -1 : 1);
    } else return;
    e.preventDefault();
    e.stopImmediatePropagation();
  }, options);
  window.addEventListener("wheel", e => {
    if (e.target !== canvas && !menu.contains(e.target as Node)) return;
    e.preventDefault();
    e.stopImmediatePropagation();
    if (e.deltaY) cycle(e.deltaY > 0 ? 1 : -1);
  }, {...options,passive:false});
  window.addEventListener("pointerdown", e => {
    if (e.target !== canvas) return;
    e.preventDefault();
    e.stopImmediatePropagation();
    if (e.button === 0) choose(active,e);
    if (e.button === 2) hide(choices.findIndex((c,i) => c.face && !rows[i]!.disabled));
  }, options);
  window.addEventListener("pointermove", e => {
    if (e.target === canvas) e.stopImmediatePropagation();
  }, options);
  window.addEventListener("blur", hideAllPopups, {signal});
  mountPopup(menu,x+12,y+8,8,() => {
    controls.abort();
    menu.remove();
    handlers.close();
  });
  highlight(0);
}

// Anchor the editable row or command list at the pointer, keeping the tools above it.
function positionCadPopup(menu: HTMLElement, anchor: HTMLElement, x: number, y: number) {
  const area = nativeCanvas ? document.getElementById("viewport")!.getBoundingClientRect() : new DOMRect(0, 0, innerWidth, innerHeight);
  menu.style.maxHeight = Math.max(1, area.height - 16) + "px";
  menu.style.maxWidth = Math.max(1, area.width - 16) + "px";
  const tools = menu.querySelector<HTMLElement>(".ctx-tools");
  if (tools && tools.offsetHeight + 80 > area.height) tools.remove();
  menu.style.left = Math.max(area.left + 8, Math.min(x, area.right - menu.offsetWidth - 8)) + "px";
  menu.style.top = Math.max(area.top + 8, Math.min(y - anchor.offsetTop, area.bottom - menu.offsetHeight - 8)) + "px";
}

export function showContextMenu(
  items: ContextMenuItem[],
  x: number,
  y: number,
  onAction: (id: string, event: MouseEvent) => void,
  extraCls = "ctx-menu",
) {
  hideAllPopups();
  const menu = document.createElement("div");
  menu.className = extraCls;
  const context = extraCls === "ctx-menu";
  const list = context ? document.createElement("div") : menu;
  const tools = document.createElement("div");
  if (context) {
    list.className = "ctx-list";
    tools.className = "ctx-tools";
    menu.append(list);
  }
  for (const it of items) {
    if (it.heading) {
      const heading = document.createElement("div");
      heading.className = "ctx-heading";
      heading.textContent = heading.title = it.heading;
      list.append(heading);
      continue;
    }
    if (it.separator) {
      const sep = document.createElement("div");
      sep.className = "ctx-sep";
      list.appendChild(sep);
      continue;
    }
    const b = document.createElement("button");
    b.type = "button";
    b.className = `ctx-item ${it.danger ? "danger" : ""}`;
    if (it.disabled) b.disabled = true;
    if (it.reason) b.title = t(it.reason);
    b.innerHTML = `${it.checked !== undefined ? `<span class="ctx-check">${it.checked ? "✓" : ""}</span>` : ""}${it.icon ? icon(it.icon) : ""}<span>${escapeHTML(t(it.label ?? ""))}</span>${it.shortcut ? `<span class="ctx-key">${escapeHTML(it.shortcut)}</span>` : ""}`;
    const choose = (e: MouseEvent) => {
      if (b.disabled || !b.isConnected) return;
      e.stopPropagation();
      hideAllPopups();
      if (it.id) onAction(it.id, e);
    };
    b.addEventListener("click", choose);
    if (context && it.icon && !it.danger && it.checked === undefined && !it.id?.startsWith("select:") && items.length >= 3) {
      const tool = document.createElement("button");
      tool.type = "button";
      tool.title = t(it.reason ?? it.label ?? "");
      tool.setAttribute("aria-label", t(it.label ?? ""));
      tool.disabled = b.disabled;
      tool.innerHTML = icon(it.icon);
      tool.onclick = choose;
      tools.append(tool);
    }
    // On macOS Ctrl + primary button sends contextmenu instead of click.
    // Honor the additive selection gesture only on selection menu items.
    if (it.id?.startsWith("select:")) {
      b.addEventListener("contextmenu", e => {
        if (e.button !== 0 || !e.ctrlKey) return;
        e.preventDefault();
        choose(e);
      });
    }
    list.appendChild(b);
  }
  if (tools.childElementCount) menu.prepend(tools);
  mountPopup(menu, x, y);
  if (context) positionCadPopup(menu, list, x, y);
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
    // port-assembly-ext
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
          ${gbViewsEnabled() ? "" : `<button type="button" class="tp-view-btn" data-cmd="view:right">${icon("plane")}右视</button>`}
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
          <span>文档名</span><span>${escapeHTML(state.snapshot.title || "*零件")}</span>
          <span>单位制</span><span>${state.units}</span>
          <span>特征数</span><span>${state.snapshot.features.length}</span>
          <span>实体数</span><span>${state.snapshot.bodies.length}</span>
          <span>总体积</span><span>${(state.snapshot.kernel?.metrics?.volume ?? state.snapshot.volume).toFixed(2)} mm³</span>
          <span>表面积</span><span>${(state.snapshot.kernel?.metrics?.area ?? state.snapshot.bodies.reduce((sum, item) => sum + item.area, 0)).toFixed(2)} mm²</span>
        </div>
      </div>`;
  } else if (state.activeTab === "library") {
    // port-assembly-ext
    if (handlers.customLibraryRenderer) {
      handlers.customLibraryRenderer(body);
      return;
    }
    body.innerHTML = `
      <div class="tp-card">
        <h4>快速建模起手式</h4>
        <button type="button" class="tp-view-btn" data-cmd="sketch:Front">${icon("sketch")}在前视基准面建草图</button>
        <button type="button" class="tp-view-btn" data-cmd="sketch:Top">${icon("sketch")}在上视基准面建草图</button>
        <button type="button" class="tp-view-btn" data-cmd="sketch:${sidePlane()}">${icon("sketch")}在${planeName(sidePlane())}建草图</button>
      </div>`;
  } else if (state.activeTab === "explorer") {
    body.innerHTML = `
      <div class="tp-card">
        <h4>当前文件操作</h4>
        <button type="button" class="tp-view-btn" data-cmd="open">${icon("open")}打开 .osd 零件…</button>
        <button type="button" class="tp-view-btn" data-cmd="save">${icon("save")}保存当前零件</button>
        <button type="button" class="tp-view-btn" data-cmd="exportStl">${icon("export")}导出 STL 网格…</button>
        <button type="button" class="tp-view-btn" data-cmd="export:glb">${icon("export")}导出 GLB (.glb)…</button>
        ${state.snapshot.docType === "assembly" ? `<button type="button" class="tp-view-btn" data-cmd="export:urdf">${icon("export")}导出 URDF (.urdf)…</button>` : ""}
        <button type="button" class="tp-view-btn" data-cmd="export:slicer">${icon("export")}发送到切片软件 (3MF/STL)</button>
      </div>`;
  } else {
    body.innerHTML = `
      <div class="tp-card">
        <h4>视口导航</h4>
        <div class="pm-note">中键拖动：旋转视图<br/>Ctrl + 中键：平移视图<br/>Shift + 中键 / 滚轮：缩放<br/>双击中键 / F：适合窗口<br/>Space：视图定向 · S：快捷栏 · D：选择路径 / 确认角</div>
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
  if(nativeCanvas){return nativeDialog(title,label,undefined,String(initial)).then(r=>r.id&&r.value.trim()&&Number.isFinite(+r.value)?+r.value:null);}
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

/**
 * Annotates assembly feature tree nodes (rendered by ui_assembly.ts) with
 * dual-track exact vs mesh-only badges and tooltips.
 */
export function annotateAssemblyTreeCapabilities(root: HTMLElement, snap: SnapshotEx) {
  const capById = new Map<string, ExactFeatureCapability>();
  for (const c of snap.featureCapabilities ?? []) {
    if (c.featureId) capById.set(c.featureId, c);
  }
  const meshOnlyByCompPrefix = new Map<string, ExactFeatureCapability[]>();
  for (const mf of snap.exactReadiness?.meshOnlyFeatures ?? []) {
    const slash = mf.name.indexOf(" / ");
    if (slash > 0) {
      const compName = mf.name.slice(0, slash);
      const list = meshOnlyByCompPrefix.get(compName) ?? [];
      list.push(mf);
      meshOnlyByCompPrefix.set(compName, list);
    }
  }

  const upsertBadge = (row: HTMLElement, text: string, cls: string, tooltip: string) => {
    const existing = row.querySelector<HTMLElement>(".badge");
    if (existing) {
      if (existing.classList.contains("err")) {
        row.title = row.title ? `${row.title}\n${tooltip}` : tooltip;
        return;
      }
      if (!existing.textContent?.includes(text)) {
        existing.textContent = existing.textContent ? `${existing.textContent} · ${text}` : text;
      }
      if (cls && !existing.classList.contains(cls)) existing.classList.add(cls);
    } else {
      const b = document.createElement("span");
      b.className = `badge ${cls}`;
      b.textContent = text;
      const dpCols = row.querySelector(".dp-row-cols");
      if (dpCols) row.insertBefore(b, dpCols);
      else row.appendChild(b);
    }
    row.title = tooltip;
  };

  root.querySelectorAll<HTMLElement>('.node[data-kind="asmFeature"]').forEach((row) => {
    const id = row.dataset.id ?? "";
    const cap = capById.get(id);
    const reason = cap?.reason || "装配体特征当前仅支持显示网格，不支持 OCCT 精确 STEP 导出";
    upsertBadge(row, "仅网格", "mesh-only", `${reason}（仅支持网格 STEP / STL）`);
  });

  if (meshOnlyByCompPrefix.size > 0) {
    root.querySelectorAll<HTMLElement>('.node[data-kind="component"]').forEach((row) => {
      const label = row.querySelector<HTMLElement>(".label")?.textContent?.trim() ?? "";
      const list = meshOnlyByCompPrefix.get(label);
      if (!list?.length) return;
      const summary = list.map((m) => `${m.name.slice(label.length + 3)}：${m.reason}`).join("\n");
      upsertBadge(row, "含仅网格", "mesh-only", `零件包含仅网格特征，阻塞装配精确 STEP：\n${summary}`);
    });
  }
}

export type ExactExportDecision = "proceed" | "mesh-step" | "cancel";

function formatMeshOnlyListHTML(r: ExactReadinessSummary): string {
  const items = r.meshOnlyFeatures ?? [];
  if (items.length === 0 && r.hasOpenSurface) {
    return `<ul class="exact-warn-list"><li><strong>开放曲面</strong><span>装配体精确 STEP 导出仅支持封闭实体。SLDASM 可保留同时含实体和开放曲面的零件。</span></li></ul>`;
  }
  return `<ul class="exact-warn-list">${items
    .map(
      (f) =>
        `<li><strong>${escapeHTML(f.name || f.kind)}</strong> <span class="exact-warn-kind">${escapeHTML(f.kind)}</span><div>${escapeHTML(f.reason)}</div></li>`,
    )
    .join("")}</ul>`;
}

/**
 * Displays a non-silent warning dialog before STEP/IGES export whenever
 * mesh-only features (or assembly open surfaces) are present.
 */
export function confirmStepIgesExport(snap: SnapshotEx, format: string): Promise<ExactExportDecision> {
  const r = snap.exactReadiness;
  if (!r) return Promise.resolve("proceed");
  const isExact = exactExports.has(format);
  const isMeshStep = format === "step" || format === "stp";
  const blockedExact = isExact && (r.meshOnlyCount > 0 || (format !== "sldasm" && snap.docType === "assembly" && r.hasOpenSurface));
  const warnMeshStep = isMeshStep && r.meshOnlyCount > 0;
  if (!blockedExact && !warnMeshStep) {
    return Promise.resolve("proceed");
  }

  if(nativeCanvas){return nativeDialog("导出确认",readinessText(r, true),[{id:"mesh-step",label:"导出网格 STEP"}]).then(a=>a.id?"mesh-step":"cancel");}
  return new Promise((resolve) => {
    const back = document.createElement("div");
    back.className = "modal-back";
    const title = blockedExact
      ? `无法精确导出 ${format === "step-exact" ? "STEP" : format.toUpperCase()}（存在仅网格特征）`
      : "网格 STEP (AP214) 近似导出提示";
    const intro = blockedExact
      ? r.warning || "当前模型包含仅在显示网格轨道生成的特征。为避免静默丢失几何，OCCT 精确 B-Rep 导出已拦截。"
      : `当前模型包含 ${r.meshOnlyCount} 个仅网格特征（${r.exactCount} 个精确特征）。网格 STEP (AP214) 将按三角网格近似保留全部可见几何，不包含 OCCT 精确解析曲面。`;

    const canOfferMeshStep = blockedExact && !(snap.docType === "assembly" && r.hasOpenSurface && r.meshOnlyCount === 0);
    const primaryLabel = blockedExact
      ? canOfferMeshStep
        ? "改用网格 STEP (AP214)…"
        : ""
      : "继续导出网格 STEP…";

    back.innerHTML = `
      <div class="modal modal-wide" role="dialog" aria-modal="true">
        <h3>${escapeHTML(title)}</h3>
        <div class="exact-warn-banner">${escapeHTML(intro)}</div>
        ${formatMeshOnlyListHTML(r)}
        <div class="pm-note">提示：压缩或替换上述“仅网格”特征后，即可恢复 OCCT 精确 B-Rep 导出。</div>
        <div class="row">
          <button type="button" id="ex-cancel">取消</button>
          ${primaryLabel ? `<button type="button" class="primary" id="ex-primary">${escapeHTML(primaryLabel)}</button>` : ""}
        </div>
      </div>`;
    document.body.appendChild(back);

    const finish = (decision: ExactExportDecision) => {
      window.removeEventListener("keydown", onKey);
      back.remove();
      resolve(decision);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") finish("cancel");
    };
    window.addEventListener("keydown", onKey);
    back.querySelector("#ex-cancel")?.addEventListener("click", () => finish("cancel"));
    back.querySelector("#ex-primary")?.addEventListener("click", () => {
      finish(blockedExact ? "mesh-step" : "proceed");
    });
    back.addEventListener("pointerdown", (e) => {
      if (e.target === back) finish("cancel");
    });
  });
}

/**
 * Displays the dual-track exact B-Rep vs mesh-only readiness summary when the
 * user clicks the status bar exact-capability indicator.
 */
export function showExactReadinessDialog(snap: SnapshotEx, onExportMeshStep?: () => void) {
  const r = snap.exactReadiness;
  if (!r) return;
  if(nativeCanvas){void nativeDialog("精确 B-Rep 状态",readinessText(r, true),onExportMeshStep?[{id:"step",label:"导出网格 STEP"}]:[]).then(a=>{if(a.id)onExportMeshStep?.()});return;}
  const back = document.createElement("div");
  back.className = "modal-back";
  const hasIssues = r.meshOnlyCount > 0 || (snap.docType === "assembly" && !!r.hasOpenSurface);
  back.innerHTML = `
    <div class="modal modal-wide" role="dialog" aria-modal="true">
      <h3>OCCT 精确建模状态</h3>
      <div class="${hasIssues ? "exact-warn-banner" : "pm-msg-box info"}">${escapeHTML(readinessText(r, true))}</div>
      <div class="pm-dims">
        <span>精确特征数</span><span>${r.exactCount}</span>
        <span>仅网格特征数</span><span>${r.meshOnlyCount}</span>
        ${r.suppressedMeshCount ? `<span>已压缩/回退的仅网格特征</span><span>${r.suppressedMeshCount}</span>` : ""}
      </div>
      ${hasIssues ? formatMeshOnlyListHTML(r) : ""}
      <div class="row">
        ${hasIssues && onExportMeshStep ? `<button type="button" id="ex-mesh">导出网格 STEP (AP214)…</button>` : ""}
        <button type="button" class="primary" id="ex-close">关闭</button>
      </div>
    </div>`;
  document.body.appendChild(back);
  const close = () => {
    window.removeEventListener("keydown", onKey);
    back.remove();
  };
  const onKey = (e: KeyboardEvent) => {
    if (e.key === "Escape") close();
  };
  window.addEventListener("keydown", onKey);
  back.querySelector("#ex-close")?.addEventListener("click", close);
  back.querySelector("#ex-mesh")?.addEventListener("click", () => {
    close();
    onExportMeshStep?.();
  });
  back.addEventListener("pointerdown", (e) => {
    if (e.target === back) close();
  });
}

/**
 * Prompts the user to pick 3MF or STL when sending the active model to a local 3D-printing slicer.
 */
export function chooseSlicerFormat(): Promise<"3mf" | "stl" | null> {
  if(nativeCanvas){return nativeDialog("发送到切片软件","选择格式",[{id:"3mf",label:"3MF"},{id:"stl",label:"STL"}]).then(r=>r.id==="3mf"||r.id==="stl"?r.id:null);}
  return new Promise((resolve) => {
    const back = document.createElement("div");
    back.className = "modal-back";
    back.innerHTML = `
      <div class="modal" role="dialog" aria-modal="true">
        <h3>发送到切片软件 (3MF/STL)</h3>
        <div class="pm-note">自动导出高精模型至临时目录并尝试启动 Bambu Studio / OrcaSlicer / PrusaSlicer：</div>
        <div class="row">
          <button type="button" id="sl-cancel">取消</button>
          <button type="button" id="sl-stl">导出 STL 并发送</button>
          <button type="button" class="primary" id="sl-3mf">导出 3MF 并发送 (推荐)</button>
        </div>
      </div>`;
    document.body.appendChild(back);
    const finish = (choice: "3mf" | "stl" | null) => {
      window.removeEventListener("keydown", onKey);
      back.remove();
      resolve(choice);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") finish(null);
      else if (e.key === "Enter") finish("3mf");
    };
    window.addEventListener("keydown", onKey);
    back.querySelector("#sl-cancel")?.addEventListener("click", () => finish(null));
    back.querySelector("#sl-stl")?.addEventListener("click", () => finish("stl"));
    back.querySelector("#sl-3mf")?.addEventListener("click", () => finish("3mf"));
    back.addEventListener("pointerdown", (e) => {
      if (e.target === back) finish(null);
    });
  });
}
