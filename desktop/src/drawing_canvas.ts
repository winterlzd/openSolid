import type {
  BOMRow,
  BOMTable,
  DrawingBalloon,
  DrawingCentermark,
  DrawingDimension,
  DrawingNote,
  DrawingSheetView,
  DrawingViewSummary,
  DrawPrim, // W2-E
  ProjectedCircle,
  TitleBlock,
  Vec2,
} from "./mygo";
import { renderExtraDrawingAnnotations } from "./drawing_canvas_annotations";

export type DrawingTool =
  | "select"
  | "projectedView"
  | "sectionLine"
  | "detailCircle"
  | "dimension"
  | "balloon"
  | "note"
  | "centermark"
  | "gdt"
  | "datum"
  | "surfaceFinish"
  | "weld"
  | "holeCallout"
  | "centerline"
  | "holeTable"
  | "revisionTable"
  | "cutListTable" // W3-A: Weldments
  | "auxiliaryView" // W2-E
  | "chamferDim"
  | "ordinateDim";

export interface DrawingCanvasCallbacks {
  onSelect?(sel: { kind: SelectableKind; id: string } | null): void;
  onMoveView?(viewId: string, pos: Vec2): void;
  onMoveBOM?(bomId: string, pos: Vec2): void;
  onMoveBalloon?(balloonId: string, anchor: Vec2, elbow: Vec2, textPos: Vec2): void;
  onMoveAnnotation?(kind: string, id: string, pos: Vec2): void;
  onCreateProjectedView?(parentViewId: string, dir: "top" | "bottom" | "left" | "right" | "iso", pos: Vec2): void;
  onCreateSectionLine?(parentViewId: string, start: Vec2, end: Vec2): void;
  onCreateDetailCircle?(parentViewId: string, center: Vec2, radius: number): void;
  onCreateDimension?(viewId: string, p1: Vec2, p2: Vec2, textPos: Vec2, kind: string, circle?: { center: Vec2; radius: number }): void;
  onCreateBalloon?(viewId: string, anchor: Vec2, elbow: Vec2, textPos: Vec2): void;
  onCreateNote?(pos: Vec2): void;
  onCreateCentermark?(viewId: string, center: Vec2, radius: number): void;
  onCreateGDT?(viewId: string, anchor: Vec2, pos: Vec2): void;
  onCreateDatum?(viewId: string, anchor: Vec2, pos: Vec2): void;
  onCreateSurfaceFinish?(viewId: string, anchor: Vec2, pos: Vec2): void;
  onCreateWeld?(viewId: string, anchor: Vec2, pos: Vec2): void;
  onCreateHoleCallout?(viewId: string, anchor: Vec2, textPos: Vec2): void;
  onCreateCenterline?(viewId: string, p1: Vec2, p2: Vec2): void;
  onCreateHoleTable?(viewId: string, origin: Vec2, pos: Vec2): void;
  onCreateRevisionTable?(pos: Vec2): void;
  onCreateAuxiliaryView?(parentViewId: string, start: Vec2, end: Vec2): void; // W2-E
  onCreateChamferDim?(viewId: string, p1: Vec2, p2: Vec2): void;
  onCreateOrdinateDim?(viewId: string, origin: Vec2, pt: Vec2): void;
  onCursorSheet?(pos: Vec2 | null): void;
}

type SelectableKind =
  | "sheet" | "view" | "bom" | "balloon" | "dimension" | "note" | "centermark"
  | "gdt" | "datum" | "surfaceFinish" | "weld" | "holeCallout" | "centerline" | "holeTable" | "revisionTable" | "cutListTable"; // W3-A

type SnapHit =
  | { kind: "circle"; viewId: string; circle: ProjectedCircle; pos: Vec2; dist: number }
  | { kind: "point"; viewId: string; pos: Vec2; dist: number };

type DragState =
  | { mode: "pan"; startClientX: number; startClientY: number; startPanX: number; startPanY: number }
  | { mode: "view"; viewId: string; origPos: Vec2; startSheet: Vec2; curDelta: Vec2; moved: boolean }
  | { mode: "bom"; bomId: string; origPos: Vec2; startSheet: Vec2; curDelta: Vec2; moved: boolean }
  | { mode: "balloon"; balloon: DrawingBalloon; startSheet: Vec2; curDelta: Vec2; moved: boolean }
  | { mode: "ann"; kind: string; id: string; origPos: Vec2; startSheet: Vec2; curDelta: Vec2; moved: boolean };

type ToolDraft =
  | { kind: "projected"; parentViewId: string; startSheet: Vec2; curSheet: Vec2; dragging: boolean }
  | { kind: "section"; parentViewId: string; start: Vec2; cur: Vec2 }
  | { kind: "detail"; parentViewId: string; center: Vec2; cur: Vec2; dragging: boolean }
  | { kind: "dimCircle"; viewId: string; circle: ProjectedCircle; cur: Vec2 }
  | { kind: "dimP1"; viewId: string; p1: Vec2; cur: Vec2 }
  | { kind: "dimPlace"; viewId: string; p1: Vec2; p2: Vec2; cur: Vec2 }
  | { kind: "balloon"; viewId: string; anchor: Vec2; cur: Vec2 }
  | { kind: "twoPt"; tool: "gdt" | "datum" | "surfaceFinish" | "weld" | "holeCallout" | "centerline" | "holeTable" | "auxiliaryView" | "chamferDim" | "ordinateDim"; viewId: string; p1: Vec2; cur: Vec2 };

const SVG_NS = "http://www.w3.org/2000/svg";
const DESK_BG = "#cfd6df";
const COLOR_SELECT = "#2b7cff";
const COLOR_HOVER = "#f59e0b";
const COLOR_SNAP = "#ff8b1a";
const COLOR_INK = "#111827";
const COLOR_HIDDEN = "#667788";
const COLOR_HATCH = "#445566";
const COLOR_CENTER = "#225588";

function svgEl<K extends keyof SVGElementTagNameMap>(
  tag: K,
  attrs?: Record<string, string | number | undefined>,
  text?: string,
): SVGElementTagNameMap[K] {
  const el = document.createElementNS(SVG_NS, tag);
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      if (v !== undefined) el.setAttribute(k, String(v));
    }
  }
  if (text !== undefined) el.textContent = text;
  return el;
}

function clamp(v: number, lo: number, hi: number): number {
  return v < lo ? lo : v > hi ? hi : v;
}

function round2(v: number): number {
  return Math.round(v * 100) / 100;
}

function shadeHexColor(hex: string | undefined, shade: number): string {
  const raw = (hex ?? "").trim().replace(/^#/, "");
  let r = 183, g = 195, b = 207;
  if (raw.length === 6) {
    const n = Number.parseInt(raw, 16);
    if (!Number.isNaN(n)) {
      r = (n >> 16) & 0xff;
      g = (n >> 8) & 0xff;
      b = n & 0xff;
    }
  }
  const ch = (v: number) => clamp(Math.round(v * shade), 0, 255).toString(16).padStart(2, "0");
  return `#${ch(r)}${ch(g)}${ch(b)}`;
}

function formatScaleLabel(scale: number): string {
  if (!scale || scale <= 0) return "1:1";
  if (Math.abs(scale - 1) < 1e-4) return "1:1";
  if (scale < 1) {
    const inv = Number((1 / scale).toPrecision(6));
    return `1:${inv % 1 === 0 ? inv.toFixed(0) : inv}`;
  }
  const s = Number(scale.toPrecision(6));
  return `${s % 1 === 0 ? s.toFixed(0) : s}:1`;
}

function bomColWidth(col: string): number {
  switch (col) {
    case "itemNo": return 14;
    case "partName": return 34;
    case "description": return 40;
    case "quantity": return 14;
    case "material": return 24;
    case "mass": return 20;
    default: return 24;
  }
}

function bomColHeader(col: string): string {
  switch (col) {
    case "itemNo": return "项目号";
    case "partName": return "零件号";
    case "description": return "说明";
    case "quantity": return "数量";
    case "material": return "材料";
    case "mass": return "质量(kg)";
    default: return col;
  }
}

function bomCellText(row: BOMRow, col: string): string {
  switch (col) {
    case "itemNo": return String(row.itemNo);
    case "partName": return row.partName;
    case "description": return row.description;
    case "quantity": return String(row.quantity);
    case "material": return row.material;
    case "mass": return row.massKg.toFixed(3);
    default: return "";
  }
}

function formatDimensionText(dim: Pick<DrawingDimension, "kind" | "value" | "prefix" | "overrideText" | "tolerance">): string {
  if (dim.overrideText) return dim.overrideText;
  let pref = dim.prefix ?? "";
  if (!pref) {
    if (dim.kind === "radius") pref = "R";
    else if (dim.kind === "diameter") pref = "Ø";
  }
  const suffix = dim.kind === "angle" ? "°" : "";
  const rounded = Math.round(dim.value * 100) / 100;
  const valStr = Number.isInteger(rounded) ? String(rounded) : rounded.toFixed(2).replace(/\.?0+$/, "");
  return dim.tolerance ? `${pref}${valStr}${suffix} ${dim.tolerance}` : `${pref}${valStr}${suffix}`;
}

function arrowPointsSvg(fromX: number, fromY: number, tipX: number, tipY: number, length = 2.8, halfW = 0.95): string | null {
  const dx = tipX - fromX;
  const dy = tipY - fromY;
  const len = Math.hypot(dx, dy);
  if (len < 1e-4) return null;
  const ux = dx / len;
  const uy = dy / len;
  const bx = tipX - ux * length;
  const by = tipY - uy * length;
  const px = -uy * halfW;
  const py = ux * halfW;
  return `${tipX.toFixed(2)},${tipY.toFixed(2)} ${(bx + px).toFixed(2)},${(by + py).toFixed(2)} ${(bx - px).toFixed(2)},${(by - py).toFixed(2)}`;
}

function computeDimGeometry(p1: Vec2, p2: Vec2, textPos: Vec2, kind: string): { d1: Vec2; d2: Vec2; mid: Vec2 } {
  if (kind === "horizontal") {
    const d1 = { x: p1.x, y: textPos.y };
    const d2 = { x: p2.x, y: textPos.y };
    return { d1, d2, mid: { x: (d1.x + d2.x) * 0.5, y: d1.y } };
  }
  if (kind === "vertical") {
    const d1 = { x: textPos.x, y: p1.y };
    const d2 = { x: textPos.x, y: p2.y };
    return { d1, d2, mid: { x: d1.x, y: (d1.y + d2.y) * 0.5 } };
  }
  const dx = p2.x - p1.x;
  const dy = p2.y - p1.y;
  const len = Math.hypot(dx, dy);
  const ux = len > 1e-6 ? dx / len : 1;
  const uy = len > 1e-6 ? dy / len : 0;
  const nx = -uy;
  const ny = ux;
  const off = (textPos.x - p1.x) * nx + (textPos.y - p1.y) * ny;
  const d1 = { x: p1.x + nx * off, y: p1.y + ny * off };
  const d2 = { x: p2.x + nx * off, y: p2.y + ny * off };
  return { d1, d2, mid: { x: (d1.x + d2.x) * 0.5, y: (d1.y + d2.y) * 0.5 } };
}

function classifyDimKind(p1: Vec2, p2: Vec2, textPos: Vec2): "horizontal" | "vertical" | "linear" {
  const dx = Math.abs(p2.x - p1.x);
  const dy = Math.abs(p2.y - p1.y);
  if (dy < 0.25) return "horizontal";
  if (dx < 0.25) return "vertical";
  const minX = Math.min(p1.x, p2.x);
  const maxX = Math.max(p1.x, p2.x);
  const minY = Math.min(p1.y, p2.y);
  const maxY = Math.max(p1.y, p2.y);
  const inX = textPos.x >= minX - 2 && textPos.x <= maxX + 2;
  const inY = textPos.y >= minY - 2 && textPos.y <= maxY + 2;
  if (inX && !inY) return "horizontal";
  if (inY && !inX) return "vertical";
  return "linear";
}

function computeProjectedDirection(
  parentCenter: Vec2,
  cursor: Vec2,
): { dir: "top" | "bottom" | "left" | "right" | "iso"; alignedPos: Vec2 } {
  const dx = cursor.x - parentCenter.x;
  const dy = cursor.y - parentCenter.y;
  const adx = Math.abs(dx);
  const ady = Math.abs(dy);
  if (adx < 1 && ady < 1) {
    return { dir: "right", alignedPos: { x: parentCenter.x + 80, y: parentCenter.y } };
  }
  const ratio = Math.min(adx, ady) / Math.max(adx, ady);
  if (ratio > 0.52) {
    return { dir: "iso", alignedPos: { x: round2(cursor.x), y: round2(cursor.y) } };
  }
  if (adx >= ady) {
    return {
      dir: dx >= 0 ? "right" : "left",
      alignedPos: { x: round2(cursor.x), y: round2(parentCenter.y) },
    };
  }
  return {
    dir: dy >= 0 ? "top" : "bottom",
    alignedPos: { x: round2(parentCenter.x), y: round2(cursor.y) },
  };
}

export class DrawingCanvas {
  private readonly container: HTMLElement;
  private readonly callbacks: DrawingCanvasCallbacks;
  private readonly svg: SVGSVGElement;
  private readonly cameraG: SVGGElement;
  private readonly sheetLayer: SVGGElement;
  private readonly interactiveLayer: SVGGElement;
  private readonly resizeObserver: ResizeObserver;

  private sheet: DrawingSheetView | null = null;
  private tool: DrawingTool = "select";
  private selectedKind: string | null = null;
  private selectedId: string | null = null;
  private hoverTarget: { kind: SelectableKind; id: string } | null = null;

  // Camera state (CSS pixels per sheet mm)
  private zoom = 2.0;
  private panX = 40;
  private panY = 40;
  private hasFittedOnce = false;
  private lastSheetKey = "";

  // Input / interaction state
  private spaceDown = false;
  private drag: DragState | null = null;
  private toolDraft: ToolDraft | null = null;
  private activeSnap: SnapHit | null = null;
  private lastMMBDownAt = 0;
  private trackpadPanUntil = 0;
  private disposed = false;

  // Bound event listeners for clean disposal
  private readonly onKeyDownBound: (e: KeyboardEvent) => void;
  private readonly onKeyUpBound: (e: KeyboardEvent) => void;
  private readonly onPointerDownBound: (e: PointerEvent) => void;
  private readonly onPointerMoveBound: (e: PointerEvent) => void;
  private readonly onPointerUpBound: (e: PointerEvent) => void;
  private readonly onPointerLeaveBound: () => void;
  private readonly onWheelBound: (e: WheelEvent) => void;
  private readonly onContextMenuBound: (e: MouseEvent) => void;

  constructor(container: HTMLElement, callbacks: DrawingCanvasCallbacks) {
    this.container = container;
    this.callbacks = callbacks;

    this.svg = svgEl("svg", {
      width: "100%",
      height: "100%",
      role: "img",
      "aria-label": "2D 工程图纸画布",
    });
    this.svg.style.cssText =
      `display:block;width:100%;height:100%;background:${DESK_BG};user-select:none;touch-action:none;overflow:hidden;`;

    // Global paper drop shadow & crisp typography style
    const defs = svgEl("defs");
    const filter = svgEl("filter", { id: "drw-sheet-shadow", x: "-8%", y: "-8%", width: "118%", height: "118%" });
    filter.appendChild(svgEl("feDropShadow", { dx: "1.5", dy: "2.2", stdDeviation: "2.8", "flood-color": "#1e293b", "flood-opacity": "0.26" }));
    defs.appendChild(filter);

    const styleEl = svgEl("style", undefined, `
      .drw-root text {
        font-family: "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans CJK SC", -apple-system, BlinkMacSystemFont, Arial, sans-serif;
        user-select: none;
      }
      .drw-view-frame { transition: stroke 0.08s ease; }
    `);
    this.svg.append(defs, styleEl);

    this.cameraG = svgEl("g", { class: "drw-root" });
    this.sheetLayer = svgEl("g", { class: "drw-sheet-layer" });
    this.interactiveLayer = svgEl("g", { class: "drw-interactive-layer", "pointer-events": "none" });
    this.cameraG.append(this.sheetLayer, this.interactiveLayer);
    this.svg.appendChild(this.cameraG);

    this.container.innerHTML = "";
    this.container.appendChild(this.svg);

    this.onKeyDownBound = (e) => this.handleKeyDown(e);
    this.onKeyUpBound = (e) => this.handleKeyUp(e);
    this.onPointerDownBound = (e) => this.handlePointerDown(e);
    this.onPointerMoveBound = (e) => this.handlePointerMove(e);
    this.onPointerUpBound = (e) => this.handlePointerUp(e);
    this.onPointerLeaveBound = () => this.handlePointerLeave();
    this.onWheelBound = (e) => this.handleWheel(e);
    this.onContextMenuBound = (e) => e.preventDefault();

    this.svg.addEventListener("pointerdown", this.onPointerDownBound);
    this.svg.addEventListener("pointermove", this.onPointerMoveBound);
    this.svg.addEventListener("pointerup", this.onPointerUpBound);
    this.svg.addEventListener("pointerleave", this.onPointerLeaveBound);
    this.svg.addEventListener("wheel", this.onWheelBound, { passive: false });
    this.svg.addEventListener("contextmenu", this.onContextMenuBound);
    window.addEventListener("keydown", this.onKeyDownBound);
    window.addEventListener("keyup", this.onKeyUpBound);

    this.resizeObserver = new ResizeObserver(() => {
      if (this.disposed) return;
      if (this.sheet && !this.hasFittedOnce && this.container.clientWidth > 20 && this.container.clientHeight > 20) {
        this.zoomToFit();
      }
    });
    this.resizeObserver.observe(this.container);
    this.applyCameraTransform();
  }

  // ---- Public Pinned Contract ----

  setSheet(sheet: DrawingSheetView | null): void {
    this.sheet = sheet;
    this.toolDraft = null;
    this.activeSnap = null;
    this.drag = null;

    if (!sheet) {
      this.sheetLayer.innerHTML = "";
      this.interactiveLayer.innerHTML = "";
      return;
    }

    const sheetKey = `${sheet.activeSheetId}:${sheet.width}x${sheet.height}`;
    const shouldFit = !this.hasFittedOnce || sheetKey !== this.lastSheetKey;
    this.lastSheetKey = sheetKey;

    this.renderSheet();
    this.renderInteractiveOverlay();

    if (shouldFit && this.container.clientWidth > 20 && this.container.clientHeight > 20) {
      this.zoomToFit();
    } else if (shouldFit) {
      this.hasFittedOnce = false;
    }
  }

  setTool(tool: DrawingTool): void {
    this.tool = tool;
    this.toolDraft = null;
    this.activeSnap = null;
    this.updateCursor();
    this.renderInteractiveOverlay();
  }

  setSelected(kind: string | null, id: string | null): void {
    this.selectedKind = kind;
    this.selectedId = id;
    if (this.sheet) {
      this.renderSheet();
      this.renderInteractiveOverlay();
    }
  }

  zoomToFit(): void {
    if (!this.sheet) return;
    const cw = this.container.clientWidth;
    const ch = this.container.clientHeight;
    if (cw < 20 || ch < 20) return;

    const pad = 28;
    const sw = Math.max(10, this.sheet.width || 420);
    const sh = Math.max(10, this.sheet.height || 297);
    const scaleX = (cw - pad * 2) / sw;
    const scaleY = (ch - pad * 2) / sh;
    this.zoom = clamp(Math.min(scaleX, scaleY), 0.15, 25);
    this.panX = (cw - sw * this.zoom) * 0.5;
    this.panY = (ch - sh * this.zoom) * 0.5;
    this.hasFittedOnce = true;
    this.applyCameraTransform();
  }

  zoomIn(): void {
    this.zoomAtContainerPoint(this.container.clientWidth * 0.5, this.container.clientHeight * 0.5, 1.25);
  }

  zoomOut(): void {
    this.zoomAtContainerPoint(this.container.clientWidth * 0.5, this.container.clientHeight * 0.5, 0.8);
  }

  dispose(): void {
    this.disposed = true;
    this.resizeObserver.disconnect();
    this.svg.removeEventListener("pointerdown", this.onPointerDownBound);
    this.svg.removeEventListener("pointermove", this.onPointerMoveBound);
    this.svg.removeEventListener("pointerup", this.onPointerUpBound);
    this.svg.removeEventListener("pointerleave", this.onPointerLeaveBound);
    this.svg.removeEventListener("wheel", this.onWheelBound);
    this.svg.removeEventListener("contextmenu", this.onContextMenuBound);
    window.removeEventListener("keydown", this.onKeyDownBound);
    window.removeEventListener("keyup", this.onKeyUpBound);
    this.svg.remove();
  }

  // ---- Coordinate & Camera Helpers ----

  private fy(sheetY: number): number {
    const sh = this.sheet?.height || 297;
    return sh - sheetY;
  }

  private clientToSheet(clientX: number, clientY: number): Vec2 {
    const rect = this.svg.getBoundingClientRect();
    const sx = (clientX - rect.left - this.panX) / this.zoom;
    const sy = (clientY - rect.top - this.panY) / this.zoom;
    return { x: sx, y: (this.sheet?.height || 297) - sy };
  }

  private applyCameraTransform() {
    this.cameraG.setAttribute("transform", `translate(${this.panX.toFixed(2)}, ${this.panY.toFixed(2)}) scale(${this.zoom.toFixed(5)})`);
  }

  private zoomAtContainerPoint(cx: number, cy: number, factor: number) {
    const nextZoom = clamp(this.zoom * factor, 0.15, 32);
    const actual = nextZoom / this.zoom;
    if (Math.abs(actual - 1) < 1e-6) return;
    this.panX = cx - (cx - this.panX) * actual;
    this.panY = cy - (cy - this.panY) * actual;
    this.zoom = nextZoom;
    this.applyCameraTransform();
  }

  private updateCursor() {
    if (this.drag?.mode === "pan") {
      this.svg.style.cursor = "grabbing";
    } else if (this.spaceDown) {
      this.svg.style.cursor = "grab";
    } else if (this.tool === "select") {
      this.svg.style.cursor = "default";
    } else if (this.tool === "note") {
      this.svg.style.cursor = "text";
    } else {
      this.svg.style.cursor = "crosshair";
    }
  }

  // ---- Sheet Rendering ----

  private renderSheet() {
    this.sheetLayer.innerHTML = "";
    const sh = this.sheet;
    if (!sh) return;

    const sw = sh.width || 420;
    const shH = sh.height || 297;

    // 1) Crisp white paper with drop shadow
    const bgG = svgEl("g", { class: "drw-sheet-bg", "data-kind": "sheet", "data-id": sh.activeSheetId });
    bgG.appendChild(svgEl("rect", {
      x: 0, y: 0, width: sw, height: shH,
      fill: "#ffffff",
      filter: "url(#drw-sheet-shadow)",
      "data-kind": "sheet",
      "data-id": sh.activeSheetId,
    }));
    this.sheetLayer.appendChild(bgG);

    // 2) Standard GB/ISO double border + alphanumeric zone grid
    this.renderBorderAndZones(sw, shH);

    // 3) Bottom-right GB/T 10609 / ISO Title Block
    this.renderTitleBlock(sw, shH, sh.titleBlock, sh);

    // 4) Drawing Views (shaded, hatch, hidden, visible, bounding frame, caption)
    const viewsG = svgEl("g", { class: "drw-views" });
    for (const vs of sh.views ?? []) {
      viewsG.appendChild(this.buildViewGroup(vs));
    }
    this.sheetLayer.appendChild(viewsG);

    // 5) Section cutting lines & Detail circles drawn on parent views
    const cutsG = svgEl("g", { class: "drw-section-detail-markers" });
    for (const vs of sh.views ?? []) {
      const v = vs.view;
      if (v.kind === "section" && v.sectionLine && (!v.sectionLine.mode || v.sectionLine.mode === "straight")) { // W2-E
        cutsG.appendChild(this.buildSectionLineMarker(v.id, v.sectionLine));
      }
      if (v.kind === "detail" && v.detailCircle) {
        cutsG.appendChild(this.buildDetailCircleMarker(v.id, v.detailCircle));
      }
    }
    this.sheetLayer.appendChild(cutsG);

    // 6) Centermarks
    const cmG = svgEl("g", { class: "drw-centermarks" });
    for (const cm of sh.centermarks ?? []) {
      cmG.appendChild(this.buildCentermarkGroup(cm));
    }
    this.sheetLayer.appendChild(cmG);

    // 7) BOM Tables
    const bomG = svgEl("g", { class: "drw-boms" });
    for (const bom of sh.bomTables ?? []) {
      bomG.appendChild(this.buildBOMGroup(bom));
    }
    this.sheetLayer.appendChild(bomG);

    // 8) Balloons
    const balG = svgEl("g", { class: "drw-balloons" });
    for (const b of sh.balloons ?? []) {
      balG.appendChild(this.buildBalloonGroup(b));
    }
    this.sheetLayer.appendChild(balG);

    // 9) 2D Engineering Dimensions
    const dimG = svgEl("g", { class: "drw-dimensions" });
    for (const d of sh.dimensions ?? []) {
      dimG.appendChild(this.buildDimensionGroup(d));
    }
    this.sheetLayer.appendChild(dimG);

    // 10) Notes
    const noteG = svgEl("g", { class: "drw-notes" });
    for (const n of sh.notes ?? []) {
      noteG.appendChild(this.buildNoteGroup(n));
    }
    this.sheetLayer.appendChild(noteG);

    // 11) GD&T, Datums, Surface Finishes, Welds, Hole Callouts, Centerlines, Hole & Revision Tables
    renderExtraDrawingAnnotations(
      this.sheetLayer,
      sh,
      (y) => this.fy(y),
      (kind, id) => this.selectedKind === kind && this.selectedId === id,
    );

    // 12) W2-E: Extended view markers (auxiliary arrows, offset/half/aligned section lines),
    // area hatches/fills, ordinate dims & chamfer dims.
    if (sh.extPrims && sh.extPrims.length > 0) {
      const extG = svgEl("g", { class: "drw-views-ext", "pointer-events": "none" });
      this.appendDrawPrims(extG, sh.extPrims);
      this.sheetLayer.appendChild(extG);
    }
  }

  // W2-E: unified renderer for DrawPrim (parity with SVG, DXF & PDF exporters)
  private appendDrawPrims(parent: SVGGElement, prims: DrawPrim[]): void {
    const styleSpec = (s: string): { width: number; dash?: string; color: string } => {
      switch ((s || "").toLowerCase()) {
        case "visible": return { width: 0.35, color: COLOR_INK };
        case "thin":
        case "break": return { width: 0.18, color: COLOR_INK };
        case "hidden": return { width: 0.18, dash: "2.5 1.5", color: COLOR_HIDDEN };
        case "phantom": return { width: 0.18, dash: "6 1 0.8 1 0.8 1", color: "#333344" };
        case "center": return { width: 0.18, dash: "6 1.2 1.2 1.2", color: COLOR_CENTER };
        case "hatch": return { width: 0.18, color: COLOR_HATCH };
        case "section": return { width: 0.5, dash: "6 1.5 1.2 1.5", color: COLOR_INK };
        case "section_thick": return { width: 0.65, color: COLOR_INK };
        case "dim": return { width: 0.22, color: COLOR_INK };
        default: return { width: 0.25, color: COLOR_INK };
      }
    };
    for (const p of prims) {
      const st = styleSpec(p.style);
      const col = p.fill && p.kind !== "fill" ? p.fill : st.color;
      const p0 = p.pts[0];
      const p1 = p.pts[1];
      if (p.kind === "line" && p0 && p1) {
        parent.appendChild(svgEl("line", {
          x1: round2(p0.x), y1: round2(this.fy(p0.y)),
          x2: round2(p1.x), y2: round2(this.fy(p1.y)),
          stroke: col, "stroke-width": st.width, "stroke-dasharray": st.dash, fill: "none",
        }));
      } else if (p.kind === "poly" && p.pts.length >= 2) {
        const pts = p.pts.map((pt) => `${round2(pt.x)},${round2(this.fy(pt.y))}`).join(" ");
        parent.appendChild(svgEl("polyline", {
          points: pts, stroke: col, "stroke-width": st.width, "stroke-dasharray": st.dash, fill: "none",
        }));
      } else if (p.kind === "polygon" && p.pts.length >= 3) {
        const pts = p.pts.map((pt) => `${round2(pt.x)},${round2(this.fy(pt.y))}`).join(" ");
        parent.appendChild(svgEl("polygon", {
          points: pts, stroke: col, "stroke-width": st.width, "stroke-dasharray": st.dash, fill: "none",
        }));
      } else if (p.kind === "fill" && p.pts.length >= 3) {
        const pts = p.pts.map((pt) => `${round2(pt.x)},${round2(this.fy(pt.y))}`).join(" ");
        parent.appendChild(svgEl("polygon", {
          points: pts, fill: p.fill || "#cbd5e1", "fill-opacity": 0.65, stroke: "none",
        }));
      } else if (p.kind === "circle" && p0 && (p.r ?? 0) > 0) {
        parent.appendChild(svgEl("circle", {
          cx: round2(p0.x), cy: round2(this.fy(p0.y)), r: round2(p.r!),
          stroke: col, "stroke-width": st.width, "stroke-dasharray": st.dash, fill: "none",
        }));
      } else if (p.kind === "arrow" && p0 && p1) {
        const pts = arrowPointsSvg(p0.x, this.fy(p0.y), p1.x, this.fy(p1.y), 2.8, 0.95);
        if (pts) parent.appendChild(svgEl("polygon", { points: pts, fill: col, stroke: "none" }));
      } else if (p.kind === "text" && p0 && p.text) {
        parent.appendChild(svgEl("text", {
          x: round2(p0.x), y: round2(this.fy(p0.y)),
          fill: col, stroke: "none", "font-size": p.size || 3.2,
          "font-weight": p.style === "visible" || p.style === "section" ? "bold" : "normal",
          "text-anchor": p.anchor || "start",
        }, p.text));
      }
    }
  }

  private renderBorderAndZones(sw: number, shH: number) {
    const mLeft = 25;
    const mRight = 10;
    const mTop = 10;
    const mBot = 10;
    const innerW = Math.max(20, sw - mLeft - mRight);
    const innerH = Math.max(20, shH - mTop - mBot);

    const g = svgEl("g", { class: "drw-border", fill: "none", "pointer-events": "none" });
    // Outer trim line
    g.appendChild(svgEl("rect", { x: 0, y: 0, width: sw, height: shH, stroke: "#334155", "stroke-width": 0.25 }));
    // Zone margin outer guide (5mm outside inner frame)
    g.appendChild(svgEl("rect", {
      x: mLeft - 5, y: mTop - 5, width: innerW + 10, height: innerH + 10,
      stroke: "#94a3b8", "stroke-width": 0.18,
    }));
    // Inner drawing frame (GB/ISO thick solid)
    g.appendChild(svgEl("rect", {
      x: mLeft, y: mTop, width: innerW, height: innerH,
      stroke: COLOR_INK, "stroke-width": 0.7,
    }));

    // Alphanumeric zone grid ticks & labels (1..8 horizontally on A3+, 1..6 on A4; A..F vertically on A2+, A..D on A3/A4)
    const hZones = sw >= 380 ? 8 : 6;
    const vZones = shH >= 400 ? 6 : 4;
    const letters = "ABCDEFGH";

    for (let i = 0; i < hZones; i++) {
      const x0 = mLeft + (innerW * i) / hZones;
      const x1 = mLeft + (innerW * (i + 1)) / hZones;
      const xm = (x0 + x1) * 0.5;
      const label = String(i + 1);

      if (i > 0) {
        g.appendChild(svgEl("line", { x1: x0, y1: mTop - 5, x2: x0, y2: mTop, stroke: "#475569", "stroke-width": 0.25 }));
        g.appendChild(svgEl("line", { x1: x0, y1: shH - mBot, x2: x0, y2: shH - mBot + 5, stroke: "#475569", "stroke-width": 0.25 }));
      }
      g.appendChild(svgEl("text", {
        x: xm, y: mTop - 1.5, fill: "#475569", "font-size": 2.6, "text-anchor": "middle",
      }, label));
      g.appendChild(svgEl("text", {
        x: xm, y: shH - mBot + 3.6, fill: "#475569", "font-size": 2.6, "text-anchor": "middle",
      }, label));
    }

    for (let i = 0; i < vZones; i++) {
      const y0 = mTop + (innerH * i) / vZones;
      const y1 = mTop + (innerH * (i + 1)) / vZones;
      const ym = (y0 + y1) * 0.5;
      const label = letters[i] ?? String(i + 1);

      if (i > 0) {
        g.appendChild(svgEl("line", { x1: mLeft - 5, y1: y0, x2: mLeft, y2: y0, stroke: "#475569", "stroke-width": 0.25 }));
        g.appendChild(svgEl("line", { x1: sw - mRight, y1: y0, x2: sw - mRight + 5, y2: y0, stroke: "#475569", "stroke-width": 0.25 }));
      }
      g.appendChild(svgEl("text", {
        x: mLeft - 2.5, y: ym + 0.9, fill: "#475569", "font-size": 2.6, "text-anchor": "middle",
      }, label));
      g.appendChild(svgEl("text", {
        x: sw - mRight + 2.5, y: ym + 0.9, fill: "#475569", "font-size": 2.6, "text-anchor": "middle",
      }, label));
    }

    // Centering marks (ISO 5457)
    const cx = mLeft + innerW * 0.5;
    const cy = mTop + innerH * 0.5;
    g.appendChild(svgEl("line", { x1: cx, y1: mTop - 3, x2: cx, y2: mTop + 4, stroke: COLOR_INK, "stroke-width": 0.45 }));
    g.appendChild(svgEl("line", { x1: cx, y1: shH - mBot - 4, x2: cx, y2: shH - mBot + 3, stroke: COLOR_INK, "stroke-width": 0.45 }));
    g.appendChild(svgEl("line", { x1: mLeft - 3, y1: cy, x2: mLeft + 4, y2: cy, stroke: COLOR_INK, "stroke-width": 0.45 }));
    g.appendChild(svgEl("line", { x1: sw - mRight - 4, y1: cy, x2: sw - mRight + 3, y2: cy, stroke: COLOR_INK, "stroke-width": 0.45 }));

    this.sheetLayer.appendChild(g);
  }

  private renderTitleBlock(sw: number, shH: number, rawTb: TitleBlock, sh: DrawingSheetView) {
    const mLeft = 25;
    const mRight = 10;
    const mBot = 10;
    const innerW = Math.max(20, sw - mLeft - mRight);

    const tbW = Math.min(180, innerW - 4);
    const scale = tbW / 180;
    const tbH = 56 * Math.max(0.78, scale);
    const tbX = sw - mRight - tbW;
    const tbY = shH - mBot - tbH;

    const tb: TitleBlock = {
      ...rawTb,
      scale: rawTb.scale || formatScaleLabel(sh.scale),
      projectionMethod: rawTb.projectionMethod || sh.projectionMethod || "firstAngle",
      standard: rawTb.standard || sh.standard || "GB",
    };

    const g = svgEl("g", { class: "drw-title-block", fill: "none", stroke: COLOR_INK, "pointer-events": "none" });
    g.appendChild(svgEl("rect", {
      x: tbX, y: tbY, width: tbW, height: tbH,
      fill: "#ffffff", "stroke-width": 0.7,
    }));

    const rowH = tbH / 4;
    for (let r = 1; r <= 3; r++) {
      const ry = tbY + rowH * r;
      g.appendChild(svgEl("line", { x1: tbX, y1: ry, x2: tbX + tbW, y2: ry, "stroke-width": 0.35 }));
    }

    const col1 = tbX + tbW * 0.38;
    const col2 = tbX + tbW * 0.70;
    g.appendChild(svgEl("line", { x1: col1, y1: tbY, x2: col1, y2: tbY + tbH, "stroke-width": 0.35 }));
    g.appendChild(svgEl("line", { x1: col2, y1: tbY, x2: col2, y2: tbY + tbH, "stroke-width": 0.35 }));

    const fs = (base: number) => round2(base * Math.max(0.76, scale));
    const emitText = (x: number, y: number, size: number, weight: string, anchor: string, text: string, fill = COLOR_INK) => {
      g.appendChild(svgEl("text", {
        x: round2(x), y: round2(y), fill, stroke: "none",
        "font-size": fs(size), "font-weight": weight, "text-anchor": anchor,
      }, text));
    };

    // Left column: Drawn / Checked / Date / Standard & Rev
    emitText(tbX + 3.5 * scale, tbY + rowH * 0.68, 3.1, "normal", "start", `设计: ${tb.drawnBy || "—"}`);
    emitText(tbX + 3.5 * scale, tbY + rowH * 1.68, 3.1, "normal", "start", `审核: ${tb.checkedBy || "—"}`);
    emitText(tbX + 3.5 * scale, tbY + rowH * 2.68, 3.1, "normal", "start", `日期: ${tb.date || "—"}`);
    emitText(tbX + 3.5 * scale, tbY + rowH * 3.68, 3.0, "normal", "start", `标准: ${tb.standard}${tb.revision ? `  版本 ${tb.revision}` : ""}`);

    // Center column: Title / Drawing No / Material / Company
    const midC = (col1 + col2) * 0.5;
    emitText(midC, tbY + rowH * 0.72, 4.8, "bold", "middle", tb.title || sh.name || "未命名图样");
    emitText(midC, tbY + rowH * 1.68, 3.3, "normal", "middle", `代号: ${tb.drawingNo || tb.partNo || "—"}`);
    emitText(midC, tbY + rowH * 2.68, 3.1, "normal", "middle", `材料: ${tb.material || "—"}`);
    emitText(midC, tbY + rowH * 3.68, 3.1, "normal", "middle", tb.company || "openSolid CAD");

    // Right column: Scale / Projection Cone Symbol / Projection Label
    const midR = (col2 + tbX + tbW) * 0.5;
    emitText(midR, tbY + rowH * 0.68, 3.4, "bold", "middle", `比例  ${tb.scale}`);

    const isThird = tb.projectionMethod.toLowerCase() === "thirdangle";
    emitText(midR, tbY + rowH * 3.68, 2.9, "normal", "middle", isThird ? "第三视角 (ANSI)" : "第一视角 (GB/ISO)", "#334155");

    // Authentic ISO 128 First-Angle / Third-Angle projection cone symbol in middle 2 rows
    const symCx = midR;
    const symCy = tbY + rowH * 2.0;
    const symScale = Math.max(0.72, scale);
    const coneX = isThird ? symCx + 9.0 * symScale : symCx - 9.5 * symScale;
    const circX = isThird ? symCx - 9.5 * symScale : symCx + 9.0 * symScale;
    const rBig = 5.6 * symScale;
    const rSmall = 3.2 * symScale;
    const halfLen = 5.8 * symScale;

    // Truncated cone trapezoid (small face toward left, big face toward right)
    const trapPts = `${(coneX - halfLen).toFixed(2)},${(symCy - rSmall).toFixed(2)} ${(coneX + halfLen).toFixed(2)},${(symCy - rBig).toFixed(2)} ${(coneX + halfLen).toFixed(2)},${(symCy + rBig).toFixed(2)} ${(coneX - halfLen).toFixed(2)},${(symCy + rSmall).toFixed(2)}`;

    g.appendChild(svgEl("polygon", { points: trapPts, "stroke-width": 0.35 }));
    g.appendChild(svgEl("circle", { cx: circX, cy: symCy, r: rBig, "stroke-width": 0.35 }));
    g.appendChild(svgEl("circle", { cx: circX, cy: symCy, r: rSmall, "stroke-width": 0.35 }));
    // Centerlines
    g.appendChild(svgEl("line", {
      x1: symCx - 18 * symScale, y1: symCy, x2: symCx + 18 * symScale, y2: symCy,
      stroke: COLOR_CENTER, "stroke-width": 0.18, "stroke-dasharray": "3 1 0.8 1",
    }));
    g.appendChild(svgEl("line", {
      x1: circX, y1: symCy - 8 * symScale, x2: circX, y2: symCy + 8 * symScale,
      stroke: COLOR_CENTER, "stroke-width": 0.18, "stroke-dasharray": "3 1 0.8 1",
    }));

    this.sheetLayer.appendChild(g);
  }

  private getViewBounds(vs: DrawingViewSummary): { minX: number; minY: number; maxX: number; maxY: number } {
    const pv = vs.projected;
    const valid =
      pv &&
      Number.isFinite(pv.boundsMin?.x) &&
      Number.isFinite(pv.boundsMax?.x) &&
      pv.boundsMax.x >= pv.boundsMin.x &&
      pv.boundsMax.y >= pv.boundsMin.y &&
      (pv.boundsMax.x - pv.boundsMin.x > 0.1 || pv.boundsMax.y - pv.boundsMin.y > 0.1);
    if (valid) {
      return {
        minX: pv.boundsMin.x,
        minY: pv.boundsMin.y,
        maxX: pv.boundsMax.x,
        maxY: pv.boundsMax.y,
      };
    }
    const cx = vs.view.pos?.x ?? 100;
    const cy = vs.view.pos?.y ?? 150;
    return { minX: cx - 25, minY: cy - 20, maxX: cx + 25, maxY: cy + 20 };
  }

  private buildViewGroup(vs: DrawingViewSummary): SVGGElement {
    const v = vs.view;
    const pv = vs.projected;
    const isSel = this.selectedKind === "view" && this.selectedId === v.id;
    const isHover = this.hoverTarget?.kind === "view" && this.hoverTarget.id === v.id;

    // Live drag visual offset if this view is being dragged
    let dx = 0;
    let dy = 0;
    if (this.drag?.mode === "view" && this.drag.viewId === v.id) {
      dx = this.drag.curDelta.x;
      dy = -this.drag.curDelta.y; // SVG Y-down
    }

    const g = svgEl("g", {
      class: "drw-view",
      "data-kind": "view",
      "data-id": v.id,
      transform: dx !== 0 || dy !== 0 ? `translate(${dx.toFixed(2)}, ${dy.toFixed(2)})` : undefined,
    });

    const b = this.getViewBounds(vs);
    const pad = 4;
    const rx = b.minX - pad;
    const ry = this.fy(b.maxY + pad);
    const rw = Math.max(12, b.maxX - b.minX + pad * 2);
    const rh = Math.max(12, b.maxY - b.minY + pad * 2);

    // Subtle dashed view boundary box (always hit-testable)
    g.appendChild(svgEl("rect", {
      class: "drw-view-frame",
      x: round2(rx),
      y: round2(ry),
      width: round2(rw),
      height: round2(rh),
      fill: isSel ? "rgba(43,124,255,0.035)" : isHover ? "rgba(245,158,11,0.03)" : "rgba(0,0,0,0)",
      stroke: isSel ? COLOR_SELECT : isHover ? COLOR_HOVER : "#cbd5e1",
      "stroke-width": isSel ? 0.45 : isHover ? 0.35 : 0.2,
      "stroke-dasharray": isSel ? "3 1.5" : "2 2",
      "data-kind": "view",
      "data-id": v.id,
    }));

    // 1) Shaded triangle fills (when shaded/shadedEdges or triangles emitted)
    const showShaded =
      (pv.shadedTris?.length ?? 0) > 0 &&
      (v.displayStyle === "shaded" || v.displayStyle === "shadedEdges" || v.displayStyle === "");
    if (showShaded && pv.shadedTris) {
      const sg = svgEl("g", { class: "drw-shaded", "pointer-events": "none" });
      for (const tri of pv.shadedTris) {
        const fill = shadeHexColor(tri.color, tri.shade);
        const pts = `${tri.a.x.toFixed(2)},${this.fy(tri.a.y).toFixed(2)} ${tri.b.x.toFixed(2)},${this.fy(tri.b.y).toFixed(2)} ${tri.c.x.toFixed(2)},${this.fy(tri.c.y).toFixed(2)}`;
        sg.appendChild(svgEl("polygon", { points: pts, fill, stroke: fill, "stroke-width": 0.06 }));
      }
      g.appendChild(sg);
    }

    // 2) Cross-hatch lines (section views)
    if (pv.hatchLines && pv.hatchLines.length > 0) {
      let d = "";
      for (const ln of pv.hatchLines) {
        d += `M${ln.a.x.toFixed(2)} ${this.fy(ln.a.y).toFixed(2)}L${ln.b.x.toFixed(2)} ${this.fy(ln.b.y).toFixed(2)}`;
      }
      g.appendChild(svgEl("path", {
        d, fill: "none", stroke: COLOR_HATCH, "stroke-width": 0.18, "pointer-events": "none",
      }));
    }

    // 3) Hidden dashed lines
    const showHidden =
      (pv.hiddenLines?.length ?? 0) > 0 &&
      (v.displayStyle === "hlv" || v.displayStyle === "wireframe" || v.displayStyle === "hidden");
    if (showHidden && pv.hiddenLines) {
      let d = "";
      for (const ln of pv.hiddenLines) {
        d += `M${ln.a.x.toFixed(2)} ${this.fy(ln.a.y).toFixed(2)}L${ln.b.x.toFixed(2)} ${this.fy(ln.b.y).toFixed(2)}`;
      }
      g.appendChild(svgEl("path", {
        d, fill: "none", stroke: COLOR_HIDDEN, "stroke-width": 0.18, "stroke-dasharray": "2.5 1.5", "pointer-events": "none",
      }));
    }

    // 4) Visible sharp/silhouette solid lines
    const showEdges = v.displayStyle !== "shaded";
    if (showEdges && pv.visibleLines && pv.visibleLines.length > 0) {
      let d = "";
      for (const ln of pv.visibleLines) {
        d += `M${ln.a.x.toFixed(2)} ${this.fy(ln.a.y).toFixed(2)}L${ln.b.x.toFixed(2)} ${this.fy(ln.b.y).toFixed(2)}`;
      }
      g.appendChild(svgEl("path", {
        d, fill: "none", stroke: COLOR_INK, "stroke-width": 0.35, "stroke-linecap": "round", "pointer-events": "none",
      }));
    }

    // 4b) W2-E: Phantom lines (alternate position & phantom tangent edges) & per-view break/crop/broken-out prims
    if (pv.ext?.phantomLines && pv.ext.phantomLines.length > 0) {
      let d = "";
      for (const ln of pv.ext.phantomLines) {
        d += `M${ln.a.x.toFixed(2)} ${this.fy(ln.a.y).toFixed(2)}L${ln.b.x.toFixed(2)} ${this.fy(ln.b.y).toFixed(2)}`;
      }
      g.appendChild(svgEl("path", {
        d, fill: "none", stroke: "#333344", "stroke-width": 0.18, "stroke-dasharray": "6 1 0.8 1 0.8 1", "pointer-events": "none",
      }));
    }
    if (pv.ext?.prims && pv.ext.prims.length > 0) {
      const vg = svgEl("g", { class: "drw-view-ext", "pointer-events": "none" });
      this.appendDrawPrims(vg, pv.ext.prims);
      g.appendChild(vg);
    }

    // Error indicator if HLR failed
    if (pv.error) {
      g.appendChild(svgEl("text", {
        x: round2((b.minX + b.maxX) * 0.5),
        y: round2(this.fy((b.minY + b.maxY) * 0.5)),
        fill: "#dc2626", "font-size": 3.0, "text-anchor": "middle", "pointer-events": "none",
      }, pv.error));
    }

    // 5) View caption
    if (v.showLabel) {
      const lblX = pv.captionPos?.x ?? (b.minX + b.maxX) * 0.5;
      const lblY = this.fy(pv.captionPos?.y ?? b.minY - 6);
      g.appendChild(svgEl("text", {
        x: round2(lblX), y: round2(lblY),
        fill: isSel ? COLOR_SELECT : COLOR_INK,
        "font-size": 3.4, "font-weight": isSel ? "600" : "normal", "text-anchor": "middle",
        "pointer-events": "none",
      }, pv.caption || v.name));
    }

    return g;
  }

  private buildSectionLineMarker(viewId: string, sl: NonNullable<DrawingViewSummary["view"]["sectionLine"]>): SVGGElement {
    const g = svgEl("g", { class: "drw-section-line", "data-kind": "view", "data-id": viewId });
    const sx1 = sl.start.x, sy1 = this.fy(sl.start.y);
    const sx2 = sl.end.x, sy2 = this.fy(sl.end.y);
    const dx = sl.end.x - sl.start.x;
    const dy = sl.end.y - sl.start.y;
    const len = Math.hypot(dx, dy);
    const ux = len > 1e-5 ? dx / len : 0;
    const uy = len > 1e-5 ? dy / len : 1;
    // Perpendicular viewing arrow direction in sheet coords
    const sign = sl.flipDir ? -1 : 1;
    const px = -uy * sign;
    const py = ux * sign;

    // Main dash-dot cutting line
    g.appendChild(svgEl("line", {
      x1: round2(sx1), y1: round2(sy1), x2: round2(sx2), y2: round2(sy2),
      stroke: COLOR_INK, "stroke-width": 0.4, "stroke-dasharray": "6 1.5 1.2 1.5",
    }));

    // Thick GB/ISO end bars (5mm each) + viewing direction arrows + labels
    const endLen = Math.min(5, len * 0.25);
    const endBars: [Vec2, Vec2][] = [
      [sl.start, { x: sl.start.x + ux * endLen, y: sl.start.y + uy * endLen }],
      [sl.end, { x: sl.end.x - ux * endLen, y: sl.end.y - uy * endLen }],
    ];
    for (const [a, b] of endBars) {
      g.appendChild(svgEl("line", {
        x1: round2(a.x), y1: round2(this.fy(a.y)),
        x2: round2(b.x), y2: round2(this.fy(b.y)),
        stroke: COLOR_INK, "stroke-width": 0.85, "stroke-linecap": "square",
      }));
    }

    for (const pt of [sl.start, sl.end]) {
      const tip: Vec2 = { x: pt.x + px * 6.5, y: pt.y + py * 6.5 };
      const sx = pt.x, sy = this.fy(pt.y);
      const tx = tip.x, ty = this.fy(tip.y);
      g.appendChild(svgEl("line", {
        x1: round2(sx), y1: round2(sy), x2: round2(tx), y2: round2(ty),
        stroke: COLOR_INK, "stroke-width": 0.45,
      }));
      const ap = arrowPointsSvg(sx, sy, tx, ty, 3.0, 1.05);
      if (ap) g.appendChild(svgEl("polygon", { points: ap, fill: COLOR_INK }));

      const lblPt: Vec2 = { x: tip.x + px * 3.8, y: tip.y + py * 3.8 };
      g.appendChild(svgEl("text", {
        x: round2(lblPt.x), y: round2(this.fy(lblPt.y) + 1.4),
        fill: COLOR_INK, "font-size": 4.2, "font-weight": "bold", "text-anchor": "middle",
      }, sl.label || "A"));
    }

    return g;
  }

  private buildDetailCircleMarker(viewId: string, dc: NonNullable<DrawingViewSummary["view"]["detailCircle"]>): SVGGElement {
    const g = svgEl("g", { class: "drw-detail-circle", "data-kind": "view", "data-id": viewId });
    const cx = dc.center.x;
    const cy = this.fy(dc.center.y);
    g.appendChild(svgEl("circle", {
      cx: round2(cx), cy: round2(cy), r: round2(Math.max(1, dc.radius)),
      fill: "none", stroke: COLOR_INK, "stroke-width": 0.35, "stroke-dasharray": "3 1.5",
    }));
    const lx = cx + dc.radius * 0.78 + 1.5;
    const ly = this.fy(dc.center.y + dc.radius * 0.78);
    g.appendChild(svgEl("text", {
      x: round2(lx), y: round2(ly),
      fill: COLOR_INK, "font-size": 4.0, "font-weight": "bold",
    }, dc.label || "B"));
    return g;
  }

  private buildCentermarkGroup(cm: DrawingCentermark): SVGGElement {
    const isSel = this.selectedKind === "centermark" && this.selectedId === cm.id;
    const isHover = this.hoverTarget?.kind === "centermark" && this.hoverTarget.id === cm.id;
    const stroke = isSel ? COLOR_SELECT : isHover ? COLOR_HOVER : COLOR_CENTER;
    const cx = cm.center.x;
    const cy = this.fy(cm.center.y);
    const ext = Math.max(4, cm.radius + 2.5);
    const inner = Math.min(1.6, ext * 0.35);

    const g = svgEl("g", { class: "drw-centermark", "data-kind": "centermark", "data-id": cm.id });
    // Invisible hit circle for easy clicking
    g.appendChild(svgEl("circle", {
      cx: round2(cx), cy: round2(cy), r: round2(Math.max(3.5, cm.radius * 0.6)),
      fill: "rgba(0,0,0,0)", stroke: "none", "data-kind": "centermark", "data-id": cm.id,
    }));
    // Center cross `+`
    g.appendChild(svgEl("line", {
      x1: round2(cx - inner), y1: round2(cy), x2: round2(cx + inner), y2: round2(cy),
      stroke, "stroke-width": isSel ? 0.35 : 0.22, "pointer-events": "none",
    }));
    g.appendChild(svgEl("line", {
      x1: round2(cx), y1: round2(cy - inner), x2: round2(cx), y2: round2(cy + inner),
      stroke, "stroke-width": isSel ? 0.35 : 0.22, "pointer-events": "none",
    }));
    // Extended tick arms
    const gap = inner + 1.0;
    if (ext > gap + 0.5) {
      const arms: [number, number, number, number][] = [
        [cx - ext, cy, cx - gap, cy],
        [cx + gap, cy, cx + ext, cy],
        [cx, cy - ext, cx, cy - gap],
        [cx, cy + gap, cx, cy + ext],
      ];
      for (const [x1, y1, x2, y2] of arms) {
        g.appendChild(svgEl("line", {
          x1: round2(x1), y1: round2(y1), x2: round2(x2), y2: round2(y2),
          stroke, "stroke-width": isSel ? 0.3 : 0.18, "pointer-events": "none",
        }));
      }
    }
    return g;
  }

  private buildBOMGroup(bom: BOMTable): SVGGElement {
    const isSel = this.selectedKind === "bom" && this.selectedId === bom.id;
    const isHover = this.hoverTarget?.kind === "bom" && this.hoverTarget.id === bom.id;

    let dx = 0, dy = 0;
    if (this.drag?.mode === "bom" && this.drag.bomId === bom.id) {
      dx = this.drag.curDelta.x;
      dy = -this.drag.curDelta.y;
    }

    const cols = bom.columns && bom.columns.length > 0
      ? bom.columns
      : ["itemNo", "partName", "description", "quantity", "material", "mass"];
    const colWidths = cols.map(bomColWidth);
    const totalW = colWidths.reduce((a, b) => a + b, 0);
    const rowH = 7.0;
    const rows = bom.rows ?? [];
    const nRows = rows.length + (bom.showHeader ? 1 : 0);
    const totalH = Math.max(rowH, nRows * rowH);
    const leftX = bom.pos.x;
    const topY = this.fy(bom.pos.y);

    const g = svgEl("g", {
      class: "drw-bom",
      "data-kind": "bom",
      "data-id": bom.id,
      transform: dx !== 0 || dy !== 0 ? `translate(${dx.toFixed(2)}, ${dy.toFixed(2)})` : undefined,
    });

    const borderStroke = isSel ? COLOR_SELECT : isHover ? COLOR_HOVER : COLOR_INK;

    // White opaque table backdrop
    g.appendChild(svgEl("rect", {
      x: round2(leftX), y: round2(topY), width: round2(totalW), height: round2(totalH),
      fill: "#ffffff", stroke: borderStroke, "stroke-width": isSel ? 0.65 : 0.5,
      "data-kind": "bom", "data-id": bom.id,
    }));

    let curRow = 0;
    if (bom.showHeader) {
      g.appendChild(svgEl("rect", {
        x: round2(leftX), y: round2(topY), width: round2(totalW), height: round2(rowH),
        fill: "#f1f5f9", stroke: "none", "pointer-events": "none",
      }));
      let cx = leftX;
      for (let i = 0; i < cols.length; i++) {
        const w = colWidths[i]!;
        g.appendChild(svgEl("text", {
          x: round2(cx + w * 0.5), y: round2(topY + rowH * 0.68),
          fill: COLOR_INK, "font-size": 2.9, "font-weight": "bold", "text-anchor": "middle",
          "pointer-events": "none",
        }, bomColHeader(cols[i]!)));
        cx += w;
      }
      curRow++;
      g.appendChild(svgEl("line", {
        x1: round2(leftX), y1: round2(topY + rowH),
        x2: round2(leftX + totalW), y2: round2(topY + rowH),
        stroke: COLOR_INK, "stroke-width": 0.4, "pointer-events": "none",
      }));
    }

    for (const row of rows) {
      const yText = topY + curRow * rowH + rowH * 0.68;
      let cx = leftX;
      for (let i = 0; i < cols.length; i++) {
        const w = colWidths[i]!;
        g.appendChild(svgEl("text", {
          x: round2(cx + w * 0.5), y: round2(yText),
          fill: COLOR_INK, "font-size": 2.75, "text-anchor": "middle", "pointer-events": "none",
        }, bomCellText(row, cols[i]!)));
        cx += w;
      }
      curRow++;
      if (curRow < nRows) {
        g.appendChild(svgEl("line", {
          x1: round2(leftX), y1: round2(topY + curRow * rowH),
          x2: round2(leftX + totalW), y2: round2(topY + curRow * rowH),
          stroke: "#334155", "stroke-width": 0.22, "pointer-events": "none",
        }));
      }
    }

    // Vertical column dividers
    let vx = leftX;
    for (let i = 0; i + 1 < cols.length; i++) {
      vx += colWidths[i]!;
      g.appendChild(svgEl("line", {
        x1: round2(vx), y1: round2(topY), x2: round2(vx), y2: round2(topY + totalH),
        stroke: "#334155", "stroke-width": 0.22, "pointer-events": "none",
      }));
    }

    // Re-stroke outer frame on top for clean corners
    g.appendChild(svgEl("rect", {
      x: round2(leftX), y: round2(topY), width: round2(totalW), height: round2(totalH),
      fill: "none", stroke: borderStroke, "stroke-width": isSel ? 0.65 : 0.5, "pointer-events": "none",
    }));

    return g;
  }

  private buildBalloonGroup(b: DrawingBalloon): SVGGElement {
    const isSel = this.selectedKind === "balloon" && this.selectedId === b.id;
    const isHover = this.hoverTarget?.kind === "balloon" && this.hoverTarget.id === b.id;
    const stroke = b.error ? "#bd3d25" : isSel ? COLOR_SELECT : isHover ? COLOR_HOVER : COLOR_INK;

    let textPos = b.textPos;
    let elbow = b.elbow;
    if (this.drag?.mode === "balloon" && this.drag.balloon.id === b.id) {
      textPos = { x: b.textPos.x + this.drag.curDelta.x, y: b.textPos.y + this.drag.curDelta.y };
      elbow = { x: b.elbow.x + this.drag.curDelta.x, y: b.elbow.y + this.drag.curDelta.y };
    }

    const ax = b.anchor.x, ay = this.fy(b.anchor.y);
    const ex = elbow.x, ey = this.fy(elbow.y);
    const tx = textPos.x, ty = this.fy(textPos.y);
    const rad = 4.5;

    const g = svgEl("g", { class: "drw-balloon", "data-kind": "balloon", "data-id": b.id });

    // Leader polyline
    g.appendChild(svgEl("polyline", {
      points: `${ax.toFixed(2)},${ay.toFixed(2)} ${ex.toFixed(2)},${ey.toFixed(2)} ${tx.toFixed(2)},${ty.toFixed(2)}`,
      fill: "none", stroke, "stroke-width": isSel ? 0.38 : 0.25,
      "data-kind": "balloon", "data-id": b.id,
    }));

    if (b.leaderKind === "dot") {
      g.appendChild(svgEl("circle", { cx: round2(ax), cy: round2(ay), r: 0.9, fill: stroke, "pointer-events": "none" }));
    } else {
      const ap = arrowPointsSvg(ex, ey, ax, ay, 2.8, 0.95);
      if (ap) g.appendChild(svgEl("polygon", { points: ap, fill: stroke, "pointer-events": "none" }));
    }

    if (b.style === "underline") {
      g.appendChild(svgEl("line", {
        x1: round2(tx - 4), y1: round2(ty + 1), x2: round2(tx + 4), y2: round2(ty + 1),
        stroke, "stroke-width": 0.35, "data-kind": "balloon", "data-id": b.id,
      }));
      g.appendChild(svgEl("text", {
        x: round2(tx), y: round2(ty - 0.5),
        fill: stroke, "font-size": 3.5, "font-weight": "bold", "text-anchor": "middle",
        "data-kind": "balloon", "data-id": b.id,
      }, b.error ? "?" : String(b.itemNo)));
    } else {
      g.appendChild(svgEl("circle", {
        cx: round2(tx), cy: round2(ty), r: rad,
        fill: isSel ? "#eff6ff" : "#ffffff", stroke, "stroke-width": isSel ? 0.5 : 0.35,
        "data-kind": "balloon", "data-id": b.id,
      }));
      g.appendChild(svgEl("text", {
        x: round2(tx), y: round2(ty + 1.2),
        fill: stroke, "font-size": 3.4, "font-weight": "bold", "text-anchor": "middle",
        "pointer-events": "none",
      }, b.error ? "?" : String(b.itemNo)));
    }

    return g;
  }

  private buildDimensionGroup(dim: DrawingDimension): SVGGElement {
    const isSel = this.selectedKind === "dimension" && this.selectedId === dim.id;
    const isHover = this.hoverTarget?.kind === "dimension" && this.hoverTarget.id === dim.id;
    const broken = dim.status === "dangling";
    const stroke = broken ? "#be2828" : isSel ? COLOR_SELECT : isHover ? COLOR_HOVER : COLOR_INK;
    const text = broken ? "⚠ 引用失效" : formatDimensionText(dim);

    const g = svgEl("g", { class: "drw-dimension", "data-kind": "dimension", "data-id": dim.id });

    if (dim.kind === "radius" || dim.kind === "diameter") {
      const c = dim.center ?? dim.p1;
      const cx = c.x, cy = this.fy(c.y);
      const tx = dim.textPos.x, ty = this.fy(dim.textPos.y);
      const dx = tx - cx;
      const dy = ty - cy;
      const len = Math.hypot(dx, dy);
      const r = dim.radius ?? 0;
      const rimX = len > 1e-4 && r > 0 ? cx + (dx / len) * r : cx;
      const rimY = len > 1e-4 && r > 0 ? cy + (dy / len) * r : cy;

      g.appendChild(svgEl("line", {
        x1: round2(cx), y1: round2(cy), x2: round2(tx), y2: round2(ty),
        stroke, "stroke-width": isSel ? 0.35 : 0.22,
        "data-kind": "dimension", "data-id": dim.id,
      }));
      const ap = arrowPointsSvg(tx, ty, rimX, rimY, 2.6, 0.85);
      if (ap) g.appendChild(svgEl("polygon", { points: ap, fill: stroke, "pointer-events": "none" }));

      if (dim.kind === "diameter" && len > 1e-4 && r > 0) {
        const oppX = cx - (dx / len) * r;
        const oppY = cy - (dy / len) * r;
        g.appendChild(svgEl("line", {
          x1: round2(oppX), y1: round2(oppY), x2: round2(cx), y2: round2(cy),
          stroke, "stroke-width": isSel ? 0.35 : 0.22, "pointer-events": "none",
        }));
        const ap2 = arrowPointsSvg(cx, cy, oppX, oppY, 2.6, 0.85);
        if (ap2) g.appendChild(svgEl("polygon", { points: ap2, fill: stroke, "pointer-events": "none" }));
      }

      // Small horizontal landing tail & text
      const tailDir = dx >= 0 ? 1 : -1;
      g.appendChild(svgEl("line", {
        x1: round2(tx), y1: round2(ty), x2: round2(tx + tailDir * 6), y2: round2(ty),
        stroke, "stroke-width": 0.22, "pointer-events": "none",
      }));
      g.appendChild(svgEl("text", {
        x: round2(tx + tailDir * 3), y: round2(ty - 1.1),
        fill: stroke, "font-size": 3.2, "text-anchor": "middle",
        "data-kind": "dimension", "data-id": dim.id,
      }, text));
      return g;
    }

    // Linear / Horizontal / Vertical
    const { d1, d2, mid } = computeDimGeometry(dim.p1, dim.p2, dim.textPos, dim.kind);
    const extLine = (p: Vec2, d: Vec2) => {
      const ex = d.x - p.x;
      const ey = d.y - p.y;
      const l = Math.hypot(ex, ey);
      const ux = l > 1e-4 ? ex / l : 0;
      const uy = l > 1e-4 ? ey / l : 0;
      const startGap = Math.min(1.0, l * 0.2);
      const overshoot = 1.5;
      g.appendChild(svgEl("line", {
        x1: round2(p.x + ux * startGap), y1: round2(this.fy(p.y + uy * startGap)),
        x2: round2(d.x + ux * overshoot), y2: round2(this.fy(d.y + uy * overshoot)),
        stroke, "stroke-width": 0.18, "pointer-events": "none",
      }));
    };
    extLine(dim.p1, d1);
    extLine(dim.p2, d2);

    const sx1 = d1.x, sy1 = this.fy(d1.y);
    const sx2 = d2.x, sy2 = this.fy(d2.y);

    // Wide invisible hit line for easy selection
    g.appendChild(svgEl("line", {
      x1: round2(sx1), y1: round2(sy1), x2: round2(sx2), y2: round2(sy2),
      stroke: "rgba(0,0,0,0)", "stroke-width": 3.5,
      "data-kind": "dimension", "data-id": dim.id,
    }));
    // Visible dimension line
    g.appendChild(svgEl("line", {
      x1: round2(sx1), y1: round2(sy1), x2: round2(sx2), y2: round2(sy2),
      stroke, "stroke-width": isSel ? 0.35 : 0.22, "pointer-events": "none",
    }));

    const a1 = arrowPointsSvg(sx2, sy2, sx1, sy1, 2.8, 0.9);
    const a2 = arrowPointsSvg(sx1, sy1, sx2, sy2, 2.8, 0.9);
    if (a1) g.appendChild(svgEl("polygon", { points: a1, fill: stroke, "pointer-events": "none" }));
    if (a2) g.appendChild(svgEl("polygon", { points: a2, fill: stroke, "pointer-events": "none" }));

    g.appendChild(svgEl("text", {
      x: round2(mid.x), y: round2(this.fy(mid.y) - 1.2),
      fill: stroke, "font-size": 3.2, "font-weight": isSel ? "600" : "normal", "text-anchor": "middle",
      "data-kind": "dimension", "data-id": dim.id,
    }, text));

    return g;
  }

  private buildNoteGroup(n: DrawingNote): SVGGElement {
    const isSel = this.selectedKind === "note" && this.selectedId === n.id;
    const isHover = this.hoverTarget?.kind === "note" && this.hoverTarget.id === n.id;
    const fill = isSel ? COLOR_SELECT : isHover ? COLOR_HOVER : COLOR_INK;
    const fs = n.fontSize > 0 ? n.fontSize : 3.5;

    const g = svgEl("g", { class: "drw-note", "data-kind": "note", "data-id": n.id });

    if (n.hasLeader && n.leaderTarget) {
      const sx1 = n.pos.x, sy1 = this.fy(n.pos.y);
      const sx2 = n.leaderTarget.x, sy2 = this.fy(n.leaderTarget.y);
      g.appendChild(svgEl("line", {
        x1: round2(sx1), y1: round2(sy1), x2: round2(sx2), y2: round2(sy2),
        stroke: fill, "stroke-width": 0.22,
      }));
      const ap = arrowPointsSvg(sx1, sy1, sx2, sy2, 2.8, 0.9);
      if (ap) g.appendChild(svgEl("polygon", { points: ap, fill }));
    }

    const lines = (n.text || "").split("\n");
    for (let i = 0; i < lines.length; i++) {
      g.appendChild(svgEl("text", {
        x: round2(n.pos.x),
        y: round2(this.fy(n.pos.y) + i * fs * 1.35),
        fill, "font-size": fs, "font-weight": n.bold ? "bold" : "normal",
        "data-kind": "note", "data-id": n.id,
      }, lines[i]!));
    }

    return g;
  }

  // ---- Interactive Tool Previews & Snap Highlights ----

  private renderInteractiveOverlay() {
    this.interactiveLayer.innerHTML = "";
    if (!this.sheet) return;

    // 1) Orange snap indicator for dimension / centermark tools
    if (this.activeSnap) {
      if (this.activeSnap.kind === "circle") {
        const c = this.activeSnap.circle;
        this.interactiveLayer.appendChild(svgEl("circle", {
          cx: round2(c.center.x), cy: round2(this.fy(c.center.y)), r: round2(Math.max(1.2, c.radius)),
          fill: "none", stroke: COLOR_SNAP, "stroke-width": 0.55,
        }));
        this.interactiveLayer.appendChild(svgEl("circle", {
          cx: round2(c.center.x), cy: round2(this.fy(c.center.y)), r: 1.3,
          fill: COLOR_SNAP, stroke: "#ffffff", "stroke-width": 0.35,
        }));
      } else {
        this.interactiveLayer.appendChild(svgEl("circle", {
          cx: round2(this.activeSnap.pos.x), cy: round2(this.fy(this.activeSnap.pos.y)), r: 1.6,
          fill: "none", stroke: COLOR_SNAP, "stroke-width": 0.55,
        }));
        this.interactiveLayer.appendChild(svgEl("circle", {
          cx: round2(this.activeSnap.pos.x), cy: round2(this.fy(this.activeSnap.pos.y)), r: 0.7,
          fill: COLOR_SNAP,
        }));
      }
    }

    if (!this.toolDraft) return;

    // 2) Active tool rubber-band preview
    switch (this.toolDraft.kind) {
      case "projected": {
        const parentViewId = this.toolDraft.parentViewId;
        const parent = this.sheet.views.find((v) => v.view.id === parentViewId);
        if (!parent) break;
        const pb = this.getViewBounds(parent);
        const pCenter = { x: (pb.minX + pb.maxX) * 0.5, y: (pb.minY + pb.maxY) * 0.5 };
        const pw = Math.max(18, pb.maxX - pb.minX);
        const ph = Math.max(18, pb.maxY - pb.minY);
        const { dir, alignedPos } = computeProjectedDirection(pCenter, this.toolDraft.curSheet);
        const ghostX = alignedPos.x - pw * 0.5;
        const ghostY = this.fy(alignedPos.y + ph * 0.5);

        // Alignment dashed guide
        this.interactiveLayer.appendChild(svgEl("line", {
          x1: round2(pCenter.x), y1: round2(this.fy(pCenter.y)),
          x2: round2(alignedPos.x), y2: round2(this.fy(alignedPos.y)),
          stroke: COLOR_SELECT, "stroke-width": 0.3, "stroke-dasharray": "2.5 1.5",
        }));
        // Ghost bounding box
        this.interactiveLayer.appendChild(svgEl("rect", {
          x: round2(ghostX), y: round2(ghostY), width: round2(pw), height: round2(ph),
          fill: "rgba(43,124,255,0.08)", stroke: COLOR_SELECT, "stroke-width": 0.5, "stroke-dasharray": "3 2",
        }));
        const dirLabels: Record<string, string> = { top: "上方投影", bottom: "下方投影", left: "左侧投影", right: "右侧投影", iso: "等轴测投影" };
        this.interactiveLayer.appendChild(svgEl("text", {
          x: round2(alignedPos.x), y: round2(this.fy(alignedPos.y) + 1.2),
          fill: COLOR_SELECT, "font-size": 3.5, "font-weight": "bold", "text-anchor": "middle",
        }, dirLabels[dir] ?? dir));
        break;
      }

      case "section": {
        const { start, cur } = this.toolDraft;
        this.interactiveLayer.appendChild(svgEl("line", {
          x1: round2(start.x), y1: round2(this.fy(start.y)),
          x2: round2(cur.x), y2: round2(this.fy(cur.y)),
          stroke: COLOR_SELECT, "stroke-width": 0.55, "stroke-dasharray": "6 1.5 1.2 1.5",
        }));
        this.interactiveLayer.appendChild(svgEl("circle", {
          cx: round2(start.x), cy: round2(this.fy(start.y)), r: 1.2, fill: COLOR_SELECT,
        }));
        this.interactiveLayer.appendChild(svgEl("circle", {
          cx: round2(cur.x), cy: round2(this.fy(cur.y)), r: 1.2, fill: COLOR_SELECT,
        }));
        break;
      }

      case "detail": {
        const { center, cur } = this.toolDraft;
        const r = Math.max(2, Math.hypot(cur.x - center.x, cur.y - center.y));
        this.interactiveLayer.appendChild(svgEl("circle", {
          cx: round2(center.x), cy: round2(this.fy(center.y)), r: round2(r),
          fill: "rgba(43,124,255,0.06)", stroke: COLOR_SELECT, "stroke-width": 0.45, "stroke-dasharray": "3 1.5",
        }));
        this.interactiveLayer.appendChild(svgEl("text", {
          x: round2(center.x + r * 0.75 + 1.5), y: round2(this.fy(center.y + r * 0.75)),
          fill: COLOR_SELECT, "font-size": 3.3, "font-weight": "bold",
        }, `R${r.toFixed(1)}`));
        break;
      }

      case "dimCircle": {
        const { circle, cur } = this.toolDraft;
        this.interactiveLayer.appendChild(svgEl("circle", {
          cx: round2(circle.center.x), cy: round2(this.fy(circle.center.y)), r: round2(circle.radius),
          fill: "none", stroke: COLOR_SELECT, "stroke-width": 0.45,
        }));
        this.interactiveLayer.appendChild(svgEl("line", {
          x1: round2(circle.center.x), y1: round2(this.fy(circle.center.y)),
          x2: round2(cur.x), y2: round2(this.fy(cur.y)),
          stroke: COLOR_SELECT, "stroke-width": 0.3,
        }));
        const dia = (circle.modelR * 2).toFixed(2).replace(/\.?0+$/, "");
        this.interactiveLayer.appendChild(svgEl("text", {
          x: round2(cur.x), y: round2(this.fy(cur.y) - 1.2),
          fill: COLOR_SELECT, "font-size": 3.3, "font-weight": "bold", "text-anchor": "middle",
        }, `Ø${dia}`));
        break;
      }

      case "dimP1": {
        const { p1, cur } = this.toolDraft;
        this.interactiveLayer.appendChild(svgEl("circle", {
          cx: round2(p1.x), cy: round2(this.fy(p1.y)), r: 1.4, fill: COLOR_SELECT,
        }));
        this.interactiveLayer.appendChild(svgEl("line", {
          x1: round2(p1.x), y1: round2(this.fy(p1.y)),
          x2: round2(cur.x), y2: round2(this.fy(cur.y)),
          stroke: COLOR_SELECT, "stroke-width": 0.25, "stroke-dasharray": "2 1.5",
        }));
        break;
      }

      case "dimPlace": {
        const { viewId, p1, p2, cur } = this.toolDraft;
        const kind = classifyDimKind(p1, p2, cur);
        const { d1, d2, mid } = computeDimGeometry(p1, p2, cur, kind);
        const view = this.sheet.views.find((v) => v.view.id === viewId);
        const vScale = view?.projected.scale || view?.view.scale || this.sheet.scale || 1;
        const sheetDist =
          kind === "horizontal" ? Math.abs(p2.x - p1.x)
            : kind === "vertical" ? Math.abs(p2.y - p1.y)
              : Math.hypot(p2.x - p1.x, p2.y - p1.y);
        const modelDist = sheetDist / Math.max(1e-4, vScale);

        this.interactiveLayer.appendChild(svgEl("line", {
          x1: round2(p1.x), y1: round2(this.fy(p1.y)), x2: round2(d1.x), y2: round2(this.fy(d1.y)),
          stroke: COLOR_SELECT, "stroke-width": 0.2,
        }));
        this.interactiveLayer.appendChild(svgEl("line", {
          x1: round2(p2.x), y1: round2(this.fy(p2.y)), x2: round2(d2.x), y2: round2(this.fy(d2.y)),
          stroke: COLOR_SELECT, "stroke-width": 0.2,
        }));
        this.interactiveLayer.appendChild(svgEl("line", {
          x1: round2(d1.x), y1: round2(this.fy(d1.y)), x2: round2(d2.x), y2: round2(this.fy(d2.y)),
          stroke: COLOR_SELECT, "stroke-width": 0.3,
        }));
        this.interactiveLayer.appendChild(svgEl("text", {
          x: round2(mid.x), y: round2(this.fy(mid.y) - 1.2),
          fill: COLOR_SELECT, "font-size": 3.2, "font-weight": "bold", "text-anchor": "middle",
        }, modelDist.toFixed(2).replace(/\.?0+$/, "")));
        break;
      }

      case "balloon": {
        const { anchor, cur } = this.toolDraft;
        const elbowX = cur.x >= anchor.x ? cur.x - 6 : cur.x + 6;
        const elbow: Vec2 = { x: elbowX, y: cur.y };
        this.interactiveLayer.appendChild(svgEl("polyline", {
          points: `${anchor.x.toFixed(2)},${this.fy(anchor.y).toFixed(2)} ${elbow.x.toFixed(2)},${this.fy(elbow.y).toFixed(2)} ${cur.x.toFixed(2)},${this.fy(cur.y).toFixed(2)}`,
          fill: "none", stroke: COLOR_SELECT, "stroke-width": 0.3, "stroke-dasharray": "2 1.2",
        }));
        this.interactiveLayer.appendChild(svgEl("circle", {
          cx: round2(cur.x), cy: round2(this.fy(cur.y)), r: 4.5,
          fill: "rgba(43,124,255,0.1)", stroke: COLOR_SELECT, "stroke-width": 0.4,
        }));
        break;
      }
      case "twoPt": {
        const p1 = this.toolDraft.p1;
        const p2 = this.toolDraft.cur;
        this.interactiveLayer.appendChild(svgEl("line", {
          x1: p1.x, y1: this.fy(p1.y), x2: p2.x, y2: this.fy(p2.y),
          stroke: COLOR_SELECT, "stroke-width": 0.35,
          "stroke-dasharray": this.toolDraft.tool === "centerline" ? "5 1.2 1 1.2" : "2 1",
        }));
        this.interactiveLayer.appendChild(svgEl("circle", {
          cx: p1.x, cy: this.fy(p1.y), r: 1.2, fill: COLOR_SELECT,
        }));
        break;
      }
    }
  }

  // ---- Hit Testing & Snapping ----

  private findTargetFromEvent(e: PointerEvent): { kind: SelectableKind; id: string } | null {
    let el = e.target as Element | null;
    while (el && el !== this.svg) {
      const k = el.getAttribute("data-kind") as SelectableKind | null;
      const id = el.getAttribute("data-id");
      if (k && id !== null) {
        return { kind: k, id };
      }
      el = el.parentElement;
    }
    return null;
  }

  private findViewAtSheetPos(p: Vec2): DrawingViewSummary | null {
    if (!this.sheet) return null;
    const pad = 5;
    for (let i = this.sheet.views.length - 1; i >= 0; i--) {
      const vs = this.sheet.views[i]!;
      const b = this.getViewBounds(vs);
      if (p.x >= b.minX - pad && p.x <= b.maxX + pad && p.y >= b.minY - pad && p.y <= b.maxY + pad) {
        return vs;
      }
    }
    return null;
  }

  private findNearestView(p: Vec2): DrawingViewSummary | null {
    if (!this.sheet || this.sheet.views.length === 0) return null;
    const inside = this.findViewAtSheetPos(p);
    if (inside) return inside;
    let best: DrawingViewSummary | null = null;
    let bestD = Infinity;
    for (const vs of this.sheet.views) {
      const b = this.getViewBounds(vs);
      const cx = (b.minX + b.maxX) * 0.5;
      const cy = (b.minY + b.maxY) * 0.5;
      const d = Math.hypot(p.x - cx, p.y - cy);
      if (d < bestD) {
        bestD = d;
        best = vs;
      }
    }
    return best;
  }

  private findSnap(sheetPos: Vec2, circlesOnly = false): SnapHit | null {
    if (!this.sheet) return null;
    const tolMm = Math.max(3.5, 11 / this.zoom);
    let best: SnapHit | null = null;

    for (const vs of this.sheet.views ?? []) {
      const vid = vs.view.id;
      for (const c of vs.projected.circles ?? []) {
        const dCenter = Math.hypot(sheetPos.x - c.center.x, sheetPos.y - c.center.y);
        const dRim = Math.abs(dCenter - c.radius);
        const d = Math.min(dCenter, dRim);
        if (d <= tolMm && (!best || d < best.dist)) {
          best = { kind: "circle", viewId: vid, circle: c, pos: { ...c.center }, dist: d };
        }
      }
      if (!circlesOnly) {
        for (const sp of vs.projected.snapPoints ?? []) {
          const d = Math.hypot(sheetPos.x - sp.x, sheetPos.y - sp.y);
          if (d <= tolMm && (!best || d < best.dist)) {
            best = { kind: "point", viewId: vid, pos: { ...sp }, dist: d };
          }
        }
      }
    }
    return best;
  }

  // ---- Pointer & Keyboard Event Handlers ----

  private handleKeyDown(e: KeyboardEvent) {
    if (e.code === "Space" && !this.spaceDown) {
      const tag = (document.activeElement?.tagName ?? "").toLowerCase();
      if (tag !== "input" && tag !== "textarea") {
        this.spaceDown = true;
        this.updateCursor();
      }
    } else if (e.key === "Escape" && this.toolDraft) {
      this.toolDraft = null;
      this.renderInteractiveOverlay();
    }
  }

  private handleKeyUp(e: KeyboardEvent) {
    if (e.code === "Space") {
      this.spaceDown = false;
      this.updateCursor();
    }
  }

  private handlePointerDown(e: PointerEvent) {
    if (!this.sheet) return;
    try {
      this.svg.setPointerCapture(e.pointerId);
    } catch {
      // ignore if capture unavailable
    }

    // Pan via MMB, Space+LMB, or Alt+LMB
    if (e.button === 1 || (e.button === 0 && (this.spaceDown || e.altKey))) {
      if (e.button === 1) {
        const now = performance.now();
        if (now - this.lastMMBDownAt < 340) {
          this.lastMMBDownAt = 0;
          this.zoomToFit();
          return;
        }
        this.lastMMBDownAt = now;
      }
      this.drag = {
        mode: "pan",
        startClientX: e.clientX,
        startClientY: e.clientY,
        startPanX: this.panX,
        startPanY: this.panY,
      };
      this.updateCursor();
      return;
    }

    if (e.button !== 0) return;

    const sheetPos = this.clientToSheet(e.clientX, e.clientY);
    const hit = this.findTargetFromEvent(e);

    // Dispatch by active tool
    switch (this.tool) {
      case "select":
        this.handleSelectDown(sheetPos, hit);
        return;
      case "projectedView":
        this.handleProjectedViewDown(sheetPos, hit);
        return;
      case "sectionLine":
        this.handleSectionLineDown(sheetPos, e.shiftKey);
        return;
      case "detailCircle":
        this.handleDetailCircleDown(sheetPos);
        return;
      case "dimension":
        this.handleDimensionDown(sheetPos);
        return;
      case "balloon":
        this.handleBalloonDown(sheetPos);
        return;
      case "note":
        this.callbacks.onCreateNote?.({ x: round2(sheetPos.x), y: round2(sheetPos.y) });
        return;
      case "centermark":
        this.handleCentermarkDown(sheetPos);
        return;
      case "revisionTable":
        this.callbacks.onCreateRevisionTable?.({ x: round2(sheetPos.x), y: round2(sheetPos.y) });
        return;
      case "gdt":
      case "datum":
      case "surfaceFinish":
      case "weld":
      case "holeCallout":
      case "centerline":
      case "holeTable":
      case "auxiliaryView": // W2-E
      case "chamferDim":
      case "ordinateDim":
        this.handleTwoPtAnnotationDown(this.tool, sheetPos);
        return;
    }
  }

  private handleTwoPtAnnotationDown(
    tool: "gdt" | "datum" | "surfaceFinish" | "weld" | "holeCallout" | "centerline" | "holeTable" | "auxiliaryView" | "chamferDim" | "ordinateDim",
    sheetPos: Vec2,
  ) {
    if (!this.sheet) return;
    if (this.toolDraft?.kind === "twoPt" && this.toolDraft.tool === tool) {
      const { viewId, p1 } = this.toolDraft;
      const p2 = { x: round2(sheetPos.x), y: round2(sheetPos.y) };
      this.toolDraft = null;
      this.renderInteractiveOverlay();
      if (tool === "gdt") this.callbacks.onCreateGDT?.(viewId, p1, p2);
      else if (tool === "datum") this.callbacks.onCreateDatum?.(viewId, p1, p2);
      else if (tool === "surfaceFinish") this.callbacks.onCreateSurfaceFinish?.(viewId, p1, p2);
      else if (tool === "weld") this.callbacks.onCreateWeld?.(viewId, p1, p2);
      else if (tool === "holeCallout") this.callbacks.onCreateHoleCallout?.(viewId, p1, p2);
      else if (tool === "centerline") this.callbacks.onCreateCenterline?.(viewId, p1, p2);
      else if (tool === "holeTable") this.callbacks.onCreateHoleTable?.(viewId, p1, p2);
      else if (tool === "auxiliaryView") this.callbacks.onCreateAuxiliaryView?.(viewId, p1, p2);
      else if (tool === "chamferDim") this.callbacks.onCreateChamferDim?.(viewId, p1, p2);
      else if (tool === "ordinateDim") this.callbacks.onCreateOrdinateDim?.(viewId, p1, p2);
      return;
    }
    const snap = this.findSnap(sheetPos, tool === "holeCallout");
    const p1 = snap ? { x: round2(snap.pos.x), y: round2(snap.pos.y) } : { x: round2(sheetPos.x), y: round2(sheetPos.y) };
    const viewId = snap?.viewId ?? this.findNearestView(sheetPos)?.view.id ?? "";
    this.toolDraft = { kind: "twoPt", tool, viewId, p1, cur: p1 };
    this.renderInteractiveOverlay();
  }

  private handleSelectDown(sheetPos: Vec2, hit: { kind: SelectableKind; id: string } | null) {
    if (!this.sheet) return;
    if (!hit) {
      this.selectedKind = null;
      this.selectedId = null;
      this.callbacks.onSelect?.(null);
      this.renderSheet();
      return;
    }

    this.selectedKind = hit.kind;
    this.selectedId = hit.id;
    this.callbacks.onSelect?.(hit);

    if (hit.kind === "view") {
      const vs = this.sheet.views.find((v) => v.view.id === hit.id);
      if (vs) {
        this.drag = {
          mode: "view",
          viewId: hit.id,
          origPos: { ...vs.view.pos },
          startSheet: sheetPos,
          curDelta: { x: 0, y: 0 },
          moved: false,
        };
      }
    } else if (hit.kind === "bom") {
      const bom = this.sheet.bomTables.find((b) => b.id === hit.id);
      if (bom) {
        this.drag = {
          mode: "bom",
          bomId: hit.id,
          origPos: { ...bom.pos },
          startSheet: sheetPos,
          curDelta: { x: 0, y: 0 },
          moved: false,
        };
      }
    } else if (hit.kind === "balloon") {
      const bal = this.sheet.balloons.find((b) => b.id === hit.id);
      if (bal) {
        this.drag = {
          mode: "balloon",
          balloon: { ...bal, anchor: { ...bal.anchor }, elbow: { ...bal.elbow }, textPos: { ...bal.textPos } },
          startSheet: sheetPos,
          curDelta: { x: 0, y: 0 },
          moved: false,
        };
      }
    } else if (["gdt", "datum", "surfaceFinish", "weld", "holeCallout", "holeTable", "revisionTable", "cutListTable"].includes(hit.kind)) { // W3-A
      let orig: Vec2 | null = null;
      if (hit.kind === "gdt") orig = this.sheet.gdts?.find((x) => x.id === hit.id)?.pos ?? null;
      else if (hit.kind === "datum") orig = this.sheet.datums?.find((x) => x.id === hit.id)?.pos ?? null;
      else if (hit.kind === "surfaceFinish") orig = this.sheet.surfaceFinishes?.find((x) => x.id === hit.id)?.pos ?? null;
      else if (hit.kind === "weld") orig = this.sheet.welds?.find((x) => x.id === hit.id)?.pos ?? null;
      else if (hit.kind === "holeCallout") orig = this.sheet.holeCallouts?.find((x) => x.id === hit.id)?.textPos ?? null;
      else if (hit.kind === "holeTable") orig = this.sheet.holeTables?.find((x) => x.id === hit.id)?.pos ?? null;
      else if (hit.kind === "revisionTable") orig = this.sheet.revisionTables?.find((x) => x.id === hit.id)?.pos ?? null;
      else if (hit.kind === "cutListTable") orig = this.sheet.cutListTables?.find((x) => x.id === hit.id)?.pos ?? null; // W3-A
      if (orig) {
        this.drag = {
          mode: "ann",
          kind: hit.kind,
          id: hit.id,
          origPos: { ...orig },
          startSheet: sheetPos,
          curDelta: { x: 0, y: 0 },
          moved: false,
        };
      }
    }

    this.renderSheet();
  }

  private handleProjectedViewDown(sheetPos: Vec2, hit: { kind: SelectableKind; id: string } | null) {
    if (!this.sheet) return;
    if (this.toolDraft?.kind === "projected") {
      const parentViewId = this.toolDraft.parentViewId;
      const parent = this.sheet.views.find((v) => v.view.id === parentViewId);
      if (parent) {
        const pb = this.getViewBounds(parent);
        const pCenter = { x: (pb.minX + pb.maxX) * 0.5, y: (pb.minY + pb.maxY) * 0.5 };
        const { dir, alignedPos } = computeProjectedDirection(pCenter, sheetPos);
        this.toolDraft = null;
        this.renderInteractiveOverlay();
        this.callbacks.onCreateProjectedView?.(parent.view.id, dir, alignedPos);
        return;
      }
    }

    const parentView =
      (hit?.kind === "view" ? this.sheet.views.find((v) => v.view.id === hit.id) : null) ??
      this.findViewAtSheetPos(sheetPos) ??
      (this.selectedKind === "view" ? this.sheet.views.find((v) => v.view.id === this.selectedId) : null) ??
      this.sheet.views[0] ??
      null;

    if (!parentView) return;
    this.toolDraft = {
      kind: "projected",
      parentViewId: parentView.view.id,
      startSheet: sheetPos,
      curSheet: sheetPos,
      dragging: true,
    };
    this.renderInteractiveOverlay();
  }

  private handleSectionLineDown(sheetPos: Vec2, shiftKey: boolean) {
    if (!this.sheet) return;
    if (this.toolDraft?.kind === "section") {
      const end = this.constrainSectionEnd(this.toolDraft.start, sheetPos, shiftKey);
      if (Math.hypot(end.x - this.toolDraft.start.x, end.y - this.toolDraft.start.y) >= 2) {
        const { parentViewId, start } = this.toolDraft;
        this.toolDraft = null;
        this.renderInteractiveOverlay();
        this.callbacks.onCreateSectionLine?.(
          parentViewId,
          { x: round2(start.x), y: round2(start.y) },
          { x: round2(end.x), y: round2(end.y) },
        );
      }
      return;
    }
    const parent = this.findNearestView(sheetPos);
    if (!parent) return;
    this.toolDraft = {
      kind: "section",
      parentViewId: parent.view.id,
      start: sheetPos,
      cur: sheetPos,
    };
    this.renderInteractiveOverlay();
  }

  private constrainSectionEnd(start: Vec2, cur: Vec2, shiftKey: boolean): Vec2 {
    if (!shiftKey) return cur;
    if (Math.abs(cur.x - start.x) >= Math.abs(cur.y - start.y)) {
      return { x: cur.x, y: start.y };
    }
    return { x: start.x, y: cur.y };
  }

  private handleDetailCircleDown(sheetPos: Vec2) {
    if (!this.sheet) return;
    if (this.toolDraft?.kind === "detail") {
      const r = Math.hypot(sheetPos.x - this.toolDraft.center.x, sheetPos.y - this.toolDraft.center.y);
      if (r >= 2) {
        const { parentViewId, center } = this.toolDraft;
        this.toolDraft = null;
        this.renderInteractiveOverlay();
        this.callbacks.onCreateDetailCircle?.(
          parentViewId,
          { x: round2(center.x), y: round2(center.y) },
          round2(r),
        );
      }
      return;
    }
    const parent = this.findNearestView(sheetPos);
    if (!parent) return;
    this.toolDraft = {
      kind: "detail",
      parentViewId: parent.view.id,
      center: sheetPos,
      cur: sheetPos,
      dragging: true,
    };
    this.renderInteractiveOverlay();
  }

  private handleDimensionDown(sheetPos: Vec2) {
    if (!this.sheet) return;

    if (this.toolDraft?.kind === "dimCircle") {
      const { viewId, circle } = this.toolDraft;
      const edgePt: Vec2 = { x: round2(circle.center.x + circle.radius), y: round2(circle.center.y) };
      this.toolDraft = null;
      this.renderInteractiveOverlay();
      this.callbacks.onCreateDimension?.(
        viewId,
        { x: round2(circle.center.x), y: round2(circle.center.y) },
        edgePt,
        { x: round2(sheetPos.x), y: round2(sheetPos.y) },
        "diameter",
        { center: circle.center, radius: circle.radius },
      );
      return;
    }

    if (this.toolDraft?.kind === "dimPlace") {
      const { viewId, p1, p2 } = this.toolDraft;
      const kind = classifyDimKind(p1, p2, sheetPos);
      this.toolDraft = null;
      this.renderInteractiveOverlay();
      this.callbacks.onCreateDimension?.(
        viewId,
        p1,
        p2,
        { x: round2(sheetPos.x), y: round2(sheetPos.y) },
        kind,
      );
      return;
    }

    const snap = this.findSnap(sheetPos, false);

    if (this.toolDraft?.kind === "dimP1") {
      if (snap && snap.viewId !== this.toolDraft.viewId) return;
      const p2 = snap ? snap.pos : sheetPos;
      if (Math.hypot(p2.x - this.toolDraft.p1.x, p2.y - this.toolDraft.p1.y) < 0.2) return;
      this.toolDraft = {
        kind: "dimPlace",
        viewId: this.toolDraft.viewId,
        p1: this.toolDraft.p1,
        p2,
        cur: sheetPos,
      };
      this.renderInteractiveOverlay();
      return;
    }

    // First click in dimension tool
    if (snap?.kind === "circle") {
      this.toolDraft = {
        kind: "dimCircle",
        viewId: snap.viewId,
        circle: snap.circle,
        cur: { x: snap.circle.center.x + snap.circle.radius + 12, y: snap.circle.center.y + 10 },
      };
      this.renderInteractiveOverlay();
      return;
    }

    const view = snap
      ? this.sheet.views.find((v) => v.view.id === snap.viewId) ?? null
      : this.findNearestView(sheetPos);
    if (!view) return;
    const p1 = snap ? snap.pos : sheetPos;
    this.toolDraft = { kind: "dimP1", viewId: view.view.id, p1, cur: sheetPos };
    this.renderInteractiveOverlay();
  }

  private handleBalloonDown(sheetPos: Vec2) {
    if (!this.sheet) return;
    if (this.toolDraft?.kind === "balloon") {
      const { viewId, anchor } = this.toolDraft;
      const textPos: Vec2 = { x: round2(sheetPos.x), y: round2(sheetPos.y) };
      const elbowX = textPos.x >= anchor.x ? textPos.x - 6 : textPos.x + 6;
      const elbow: Vec2 = { x: round2(elbowX), y: textPos.y };
      this.toolDraft = null;
      this.renderInteractiveOverlay();
      this.callbacks.onCreateBalloon?.(
        viewId,
        { x: round2(anchor.x), y: round2(anchor.y) },
        elbow,
        textPos,
      );
      return;
    }
    const view = this.findNearestView(sheetPos);
    if (!view) return;
    this.toolDraft = { kind: "balloon", viewId: view.view.id, anchor: sheetPos, cur: sheetPos };
    this.renderInteractiveOverlay();
  }

  private handleCentermarkDown(sheetPos: Vec2) {
    const snap = this.findSnap(sheetPos, true);
    if (snap?.kind === "circle") {
      this.callbacks.onCreateCentermark?.(
        snap.viewId,
        { x: round2(snap.circle.center.x), y: round2(snap.circle.center.y) },
        round2(snap.circle.radius),
      );
    }
  }

  private handlePointerMove(e: PointerEvent) {
    if (!this.sheet) return;

    const sheetPos = this.clientToSheet(e.clientX, e.clientY);
    this.callbacks.onCursorSheet?.({ x: round2(sheetPos.x), y: round2(sheetPos.y) });

    if (this.drag) {
      if (this.drag.mode === "pan") {
        this.panX = this.drag.startPanX + (e.clientX - this.drag.startClientX);
        this.panY = this.drag.startPanY + (e.clientY - this.drag.startClientY);
        this.applyCameraTransform();
        return;
      }
      const dx = sheetPos.x - this.drag.startSheet.x;
      const dy = sheetPos.y - this.drag.startSheet.y;
      if (!this.drag.moved && Math.hypot(dx, dy) > 0.8) {
        this.drag.moved = true;
      }
      if (this.drag.moved) {
        this.drag.curDelta = { x: dx, y: dy };
        this.renderSheet();
      }
      return;
    }

    // Update snap indicator for dimension / centermark tools
    if (this.tool === "dimension" && this.toolDraft?.kind !== "dimPlace" && this.toolDraft?.kind !== "dimCircle") {
      this.activeSnap = this.findSnap(sheetPos, false);
    } else if (this.tool === "centermark" || (this.tool === "holeCallout" && !this.toolDraft)) {
      this.activeSnap = this.findSnap(sheetPos, true);
    } else if (["gdt", "datum", "surfaceFinish", "weld", "centerline", "holeTable"].includes(this.tool) && !this.toolDraft) {
      this.activeSnap = this.findSnap(sheetPos, false);
    } else {
      this.activeSnap = null;
    }

    // Update active tool rubber-band preview
    if (this.toolDraft) {
      if (this.toolDraft.kind === "projected") {
        this.toolDraft.curSheet = sheetPos;
      } else if (this.toolDraft.kind === "section") {
        this.toolDraft.cur = this.constrainSectionEnd(this.toolDraft.start, sheetPos, e.shiftKey);
      } else if (this.toolDraft.kind === "detail") {
        this.toolDraft.cur = sheetPos;
      } else if (this.toolDraft.kind === "dimCircle" || this.toolDraft.kind === "dimP1" || this.toolDraft.kind === "dimPlace") {
        this.toolDraft.cur = this.activeSnap && this.toolDraft.kind === "dimP1" ? this.activeSnap.pos : sheetPos;
      } else if (this.toolDraft.kind === "balloon" || this.toolDraft.kind === "twoPt") {
        this.toolDraft.cur = sheetPos;
      }
      this.renderInteractiveOverlay();
      return;
    }

    // Hover highlight in select mode
    if (this.tool === "select") {
      const hit = this.findTargetFromEvent(e);
      const next = hit && hit.kind !== "sheet" ? hit : null;
      if (next?.kind !== this.hoverTarget?.kind || next?.id !== this.hoverTarget?.id) {
        this.hoverTarget = next;
        this.renderSheet();
      }
    }

    this.renderInteractiveOverlay();
  }

  private handlePointerUp(e: PointerEvent) {
    try {
      if (this.svg.hasPointerCapture(e.pointerId)) this.svg.releasePointerCapture(e.pointerId);
    } catch {
      // ignore
    }

    if (this.drag) {
      const d = this.drag;
      this.drag = null;
      this.updateCursor();

      if (d.mode === "view" && d.moved) {
        this.callbacks.onMoveView?.(d.viewId, {
          x: round2(d.origPos.x + d.curDelta.x),
          y: round2(d.origPos.y + d.curDelta.y),
        });
      } else if (d.mode === "bom" && d.moved) {
        this.callbacks.onMoveBOM?.(d.bomId, {
          x: round2(d.origPos.x + d.curDelta.x),
          y: round2(d.origPos.y + d.curDelta.y),
        });
      } else if (d.mode === "balloon" && d.moved) {
        const b = d.balloon;
        this.callbacks.onMoveBalloon?.(
          b.id,
          { x: round2(b.anchor.x), y: round2(b.anchor.y) },
          { x: round2(b.elbow.x + d.curDelta.x), y: round2(b.elbow.y + d.curDelta.y) },
          { x: round2(b.textPos.x + d.curDelta.x), y: round2(b.textPos.y + d.curDelta.y) },
        );
      } else if (d.mode === "ann" && d.moved) {
        this.callbacks.onMoveAnnotation?.(d.kind, d.id, {
          x: round2(d.origPos.x + d.curDelta.x),
          y: round2(d.origPos.y + d.curDelta.y),
        });
      }
      return;
    }

    // Support drag-and-release gesture for Projected View & Detail Circle!
    const sheetPos = this.clientToSheet(e.clientX, e.clientY);
    if (this.toolDraft?.kind === "projected" && this.toolDraft.dragging && this.sheet) {
      this.toolDraft.dragging = false;
      const dist = Math.hypot(sheetPos.x - this.toolDraft.startSheet.x, sheetPos.y - this.toolDraft.startSheet.y);
      if (dist >= 12) {
        const parentViewId = this.toolDraft.parentViewId;
        const parent = this.sheet.views.find((v) => v.view.id === parentViewId);
        if (parent) {
          const pb = this.getViewBounds(parent);
          const pCenter = { x: (pb.minX + pb.maxX) * 0.5, y: (pb.minY + pb.maxY) * 0.5 };
          const { dir, alignedPos } = computeProjectedDirection(pCenter, sheetPos);
          this.toolDraft = null;
          this.renderInteractiveOverlay();
          this.callbacks.onCreateProjectedView?.(parent.view.id, dir, alignedPos);
        }
      }
    } else if (this.toolDraft?.kind === "detail" && this.toolDraft.dragging) {
      this.toolDraft.dragging = false;
      const r = Math.hypot(sheetPos.x - this.toolDraft.center.x, sheetPos.y - this.toolDraft.center.y);
      if (r >= 4) {
        const { parentViewId, center } = this.toolDraft;
        this.toolDraft = null;
        this.renderInteractiveOverlay();
        this.callbacks.onCreateDetailCircle?.(
          parentViewId,
          { x: round2(center.x), y: round2(center.y) },
          round2(r),
        );
      }
    }
  }

  private handlePointerLeave() {
    this.callbacks.onCursorSheet?.(null);
    if (this.hoverTarget !== null) {
      this.hoverTarget = null;
      if (this.sheet) this.renderSheet();
    }
    if (this.activeSnap !== null) {
      this.activeSnap = null;
      this.renderInteractiveOverlay();
    }
  }

  private handleWheel(e: WheelEvent) {
    e.preventDefault();
    const rect = this.svg.getBoundingClientRect();
    const x = e.clientX - rect.left;
    const y = e.clientY - rect.top;

    const mult = e.deltaMode === 1 ? 18 : e.deltaMode === 2 ? 280 : 1;
    const dx = e.deltaX * mult;
    const dy = e.deltaY * mult;

    // Trackpad pinch (ctrlKey) -> smooth cursor-centered zoom
    if (e.ctrlKey) {
      const factor = Math.exp(-clamp(dy, -120, 120) * 0.0085);
      this.zoomAtContainerPoint(x, y, factor);
      return;
    }

    // Trackpad two-finger swipe / Shift -> smooth pan
    const now = performance.now();
    if (e.deltaMode === 0 && Math.abs(dx) >= 0.8) {
      this.trackpadPanUntil = now + 150;
    }
    if (e.shiftKey || now < this.trackpadPanUntil || Math.abs(dx) > 0.5) {
      this.panX -= dx;
      this.panY -= dy;
      this.applyCameraTransform();
      return;
    }

    // Default mouse wheel -> cursor-centered zoom
    const factor = Math.exp(-clamp(dy, -180, 180) * 0.0016);
    this.zoomAtContainerPoint(x, y, factor);
  }
}
