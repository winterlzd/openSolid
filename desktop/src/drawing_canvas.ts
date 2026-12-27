import { viewKey, WheelNavigation, type NavigationDelta } from "./navigation";
import { finishSpec } from "./cad_transport";
import { viewControls } from "./settings";
import type {
  ControlView,
  BOMTable,
  DrawingBalloon,
  DrawingCentermark,
  DrawingDimension,
  DimensionLayout,
  DrawPrim, // port-drawing-ext
  DrawingHoleCallout,
  DrawingHoleTable,
  DrawingRevisionTable,
  DrawingWeld,
  ModelItemView,
  DrawingNote,
  DrawingSheetView,
  DrawingViewSummary,
  ProjectedCircle,
  SheetFrameGroup,
  Vec2,
} from "./mygo";
import { buildCutListTableSVGGroup } from "./ui_weldment"; // port-weldments

export type DrawingTool =
  | "select"
  | "projectedView"
  | "sectionLine"
  | "detailCircle"
  | "dimension"
  | "control"
  | "balloon"
  | "note"
  | "centermark"
  // port-drawing-ext
  | "weld"
  | "holeCallout"
  | "centerline"
  | "holeTable"
  | "revisionTable"
  | "cutListTable" // port-weldments
  | "auxiliaryView"
  | "chamferDim"
  | "ordinateDim";

export interface DrawingCanvasCallbacks {
  onSelect?(sel: { kind: SelectableKind; id: string } | null): void;
  onMoveView?(viewId: string, pos: Vec2): void;
  onMoveBOM?(bomId: string, pos: Vec2): void;
  onMoveBalloon?(balloonId: string, anchor: Vec2, elbow: Vec2, textPos: Vec2): void;
  onMoveAnnotation?(kind: "weld" | "holeCallout" | "holeTable" | "revisionTable" | "cutListTable", id: string, pos: Vec2): void; // port-drawing-ext + port-weldments
  onCreateProjectedView?(parentViewId: string, dir: "top" | "bottom" | "left" | "right" | "iso", pos: Vec2): void;
  onCreateSectionLine?(parentViewId: string, start: Vec2, end: Vec2): void;
  onCreateDetailCircle?(parentViewId: string, center: Vec2, radius: number): void;
  onControlPick?(viewId: string, pos: Vec2): void;
  onControlHover?(pos: Vec2): void;
  onControlMenu?(id: string, x: number, y: number): void;
  onDrawingMenu?(kind: SelectableKind, id: string, x: number, y: number): void;
  onEditControl?(id: string): void;
  onPreviewControlMove?(id: string, pos: Vec2): Promise<ControlView>;
  onMoveControl?(id: string, pos: Vec2): void;
  onEditTolerance?(id: string): void;
  onPreviewDimension?(id: string, anchor: Vec2): Promise<DimensionLayout>;
  onMoveDimension?(id: string, anchor: Vec2): void;
  onDimensionMenu?(id: string, x: number, y: number): void;
  onCreateDimension?(viewId: string, p1: Vec2, p2: Vec2, textPos: Vec2, kind: string, circle?: { center: Vec2; radius: number }): void;
  onCreateBalloon?(viewId: string, anchor: Vec2, elbow: Vec2, textPos: Vec2): void;
  onCreateNote?(pos: Vec2): void;
  onCreateCentermark?(viewId: string, center: Vec2, radius: number): void;
  // port-drawing-ext
  onCreateWeld?(viewId: string, anchor: Vec2, pos: Vec2): void;
  onCreateHoleCallout?(viewId: string, anchor: Vec2, textPos: Vec2): void;
  onCreateCenterline?(viewId: string, p1: Vec2, p2: Vec2): void;
  onCreateHoleTable?(viewId: string, origin: Vec2, pos: Vec2): void;
  onCreateRevisionTable?(pos: Vec2): void;
  onCreateAuxiliaryView?(parentViewId: string, start: Vec2, end: Vec2): void;
  onCreateChamferDim?(viewId: string, p1: Vec2, p2: Vec2): void;
  onCreateOrdinateDim?(viewId: string, origin: Vec2, pt: Vec2): void;
  onCursorSheet?(pos: Vec2 | null): void;
}

export type SelectableKind =
  | "control"
  | "sheet"
  | "view"
  | "bom"
  | "balloon"
  | "dimension"
  | "note"
  | "centermark"
  | "weld"
  | "holeCallout"
  | "centerline"
  | "holeTable"
  | "revisionTable"
  | "cutListTable"; // port-weldments

type SnapHit =
  | { kind: "circle"; viewId: string; circle: ProjectedCircle; pos: Vec2; dist: number }
  | { kind: "point"; viewId: string; pos: Vec2; dist: number };

type DragState =
  | { mode: "pan"; startClientX: number; startClientY: number; startPanX: number; startPanY: number; zoom?: boolean }
  | { mode: "view"; viewId: string; origPos: Vec2; startSheet: Vec2; curDelta: Vec2; moved: boolean }
  | { mode: "bom"; bomId: string; origPos: Vec2; startSheet: Vec2; curDelta: Vec2; moved: boolean }
  | { mode: "control"; id: string; origPos: Vec2; startSheet: Vec2; curDelta: Vec2; moved: boolean; preview?: ControlView; busy?: boolean }
  | { mode: "dimension"; id: string; origPos: Vec2; startSheet: Vec2; curDelta: Vec2; moved: boolean; preview?: DimensionLayout; busy?: boolean }
  | { mode: "balloon"; balloon: DrawingBalloon; startSheet: Vec2; curDelta: Vec2; moved: boolean }
  | { mode: "annotation"; kind: "weld" | "holeCallout" | "holeTable" | "revisionTable" | "cutListTable"; id: string; origPos: Vec2; startSheet: Vec2; curDelta: Vec2; moved: boolean }; // port-drawing-ext + port-weldments

type ToolDraft =
  | { kind: "projected"; parentViewId: string; startSheet: Vec2; curSheet: Vec2; dragging: boolean }
  | { kind: "section"; parentViewId: string; start: Vec2; cur: Vec2 }
  | { kind: "detail"; parentViewId: string; center: Vec2; cur: Vec2; dragging: boolean }
  | { kind: "dimCircle"; viewId: string; circle: ProjectedCircle; cur: Vec2 }
  | { kind: "dimP1"; viewId: string; p1: Vec2; cur: Vec2 }
  | { kind: "dimPlace"; viewId: string; p1: Vec2; p2: Vec2; cur: Vec2 }
  | { kind: "balloon"; viewId: string; anchor: Vec2; cur: Vec2 }
  | { kind: "twoPt"; tool: "weld" | "holeCallout" | "centerline" | "holeTable" | "auxiliaryView" | "chamferDim" | "ordinateDim"; viewId: string; p1: Vec2; cur: Vec2 }; // port-drawing-ext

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
  private readonly annotationLayer = svgEl('g', {class:'drw-annotations'});
  private readonly viewGroups = new Map<string, SVGGElement>();
  private readonly interactiveLayer: SVGGElement;
  private readonly resizeObserver: ResizeObserver;

  private sheet: DrawingSheetView | null = null;
  private modelItems: ModelItemView[] = [];

  private readonly controlLayer = svgEl("g", {class:"drw-controls"});
  private controlPreview?: ControlView;
  private controlMark?: Vec2;

  previewControl(view?: ControlView, mark?: Vec2) {
    this.controlPreview = view;
    this.controlMark = mark;
    this.renderControls();
  }

  previewModelItems(items:ModelItemView[]) {
    this.modelItems=items;
    if(this.sheet)this.renderAnnotations(this.sheet);
  }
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
  private lastDimClick: { id: string; at: number; x: number; y: number } | null = null;
  private readonly wheel = new WheelNavigation();
  private readonly disposePinch: () => void;
  private lastMMBPos = { x:0, y:0 };
  private resetWheel = () => this.wheel.reset();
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
        font-family: var(--drawing-font);
        font-kerning: none;
        user-select: none;
      }
      .drw-view-frame { transition: stroke 0.08s ease; }
      .drw-view.hovered > .drw-view-frame { fill: rgba(245,158,11,.03); stroke: ${COLOR_HOVER}; stroke-width: .35; }
      .drw-view.selected > .drw-view-frame { fill: rgba(43,124,255,.035); stroke: ${COLOR_SELECT}; stroke-width: .45; stroke-dasharray: 3 1.5; }
      .drw-view.selected > .drw-caption { fill: ${COLOR_SELECT}; font-weight: 600; }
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
    this.onContextMenuBound = (e) => {
      e.preventDefault();
      if (!this.sheet || this.tool !== "select" || this.drag) return;
      const { kind, id } = this.findTargetFromEvent(e) ?? { kind: "sheet", id: this.sheet.activeSheetId };
      if (kind === "control") this.callbacks.onControlMenu?.(id, e.clientX, e.clientY);
      else if (kind === "dimension") this.callbacks.onDimensionMenu?.(id, e.clientX, e.clientY);
      else this.callbacks.onDrawingMenu?.(kind, id, e.clientX, e.clientY);
    };

    this.svg.addEventListener("pointerdown", this.onPointerDownBound);
    this.svg.addEventListener("pointermove", this.onPointerMoveBound);
    this.svg.addEventListener("pointerup", this.onPointerUpBound);
    this.svg.addEventListener("pointerleave", this.onPointerLeaveBound);
    this.svg.addEventListener("wheel", this.onWheelBound, { passive: false });
    this.disposePinch = this.wheel.bindPinch(this.svg, delta => this.applyNavigation(delta));
    window.addEventListener("blur", this.resetWheel);
    this.svg.addEventListener("contextmenu", this.onContextMenuBound);
    this.svg.addEventListener("pointercancel", this.cancelDrag);
    window.addEventListener("keydown", this.onKeyDownBound);
    window.addEventListener("keyup", this.onKeyUpBound);

    this.resizeObserver = new ResizeObserver(() => {
      if (this.disposed) return;
      this.cachedSvgRect = null;
      if (this.sheet && !this.hasFittedOnce && this.container.clientWidth > 20 && this.container.clientHeight > 20) {
        this.zoomToFit();
      }
    });
    this.resizeObserver.observe(this.container);
    this.applyCameraTransform();
  }

  // ---- Public Pinned Contract ----

  setSheet(sheet: DrawingSheetView | null): void {
    // Panels and selection changes render against the same immutable snapshot.
    if (this.sheet === sheet) return;
    this.viewGroups.clear();
    this.hoverTarget = null;
    this.sheet = sheet;
    this.toolDraft = null;
    this.activeSnap = null;
    this.drag = null;
    this.updateCursor();

    if (!sheet) {
      this.annotationLayer.replaceChildren();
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
    if (this.tool === tool) return;
    if (this.drag) this.cancelDrag();
    this.setHover(null);
    this.tool = tool;
    this.toolDraft = null;
    this.activeSnap = null;
    this.updateCursor();
    this.renderInteractiveOverlay();
  }

  setSelected(kind: string | null, id: string | null): void {
    if (kind === this.selectedKind && id === this.selectedId) return;
    const previous = this.selectedKind;
    if (previous === 'view' && this.selectedId) this.viewGroups.get(this.selectedId)?.classList.remove('selected');
    this.selectedKind = kind;
    this.selectedId = id;
    if (kind === 'view' && id) this.viewGroups.get(id)?.classList.add('selected');
    const annotation = (k: string | null) => k && k !== 'view' && k !== 'sheet';
    if (this.sheet && (annotation(previous) || annotation(kind))) this.renderAnnotations(this.sheet);
  }

  private setHover(next: DrawingCanvas['hoverTarget']) {
    const previous = this.hoverTarget;
    if (next?.kind === previous?.kind && next?.id === previous?.id) return;
    this.hoverTarget = next;
    if (previous?.kind === 'view') this.viewGroups.get(previous.id)?.classList.remove('hovered');
    if (next?.kind === 'view') this.viewGroups.get(next.id)?.classList.add('hovered');
    if (this.sheet && ((previous && previous.kind !== 'view') || (next && next.kind !== 'view'))) {
      this.renderAnnotations(this.sheet);
    }
  }

  // A successful move replaces the preview with a new sheet. On failure
  // restore only the original snapshot, never a subsequent document or drag.
  restoreMove(sheet: DrawingSheetView | undefined, viewId?: string) {
    if (!sheet || this.sheet !== sheet || this.drag) return;
    if (viewId) this.viewGroups.get(viewId)?.removeAttribute('transform');
    else this.renderAnnotations(sheet);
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
    this.disposePinch();
    window.removeEventListener("blur", this.resetWheel);
    this.svg.removeEventListener("contextmenu", this.onContextMenuBound);
    this.svg.removeEventListener("pointercancel", this.cancelDrag);
    window.removeEventListener("keydown", this.onKeyDownBound);
    window.removeEventListener("keyup", this.onKeyUpBound);
    this.svg.remove();
  }

  // ---- Coordinate & Camera Helpers ----

  private cachedSvgRect: DOMRect | null = null;
  private cachedSvgRectAt = 0;

  private getSvgRect(): DOMRect {
    const now = performance.now();
    if (!this.cachedSvgRect || now - this.cachedSvgRectAt > 250) {
      this.cachedSvgRect = this.svg.getBoundingClientRect();
      this.cachedSvgRectAt = now;
    }
    return this.cachedSvgRect;
  }

  private fy(sheetY: number): number {
    const sh = this.sheet?.height || 297;
    return sh - sheetY;
  }

  private clientToSheet(clientX: number, clientY: number): Vec2 {
    const rect = this.getSvgRect();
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

    // 1) Crisp white paper with lightweight vector shadow (avoids WebKit SVG feDropShadow offscreen rasterization on pan/zoom)
    const bgG = svgEl("g", { class: "drw-sheet-bg", "data-kind": "sheet", "data-id": sh.activeSheetId });
    bgG.appendChild(svgEl("rect", {
      x: 1.8, y: 2.4, width: sw, height: shH,
      fill: "rgba(30, 41, 59, 0.16)",
      "pointer-events": "none",
    }));
    bgG.appendChild(svgEl("rect", {
      x: 0, y: 0, width: sw, height: shH,
      fill: "#ffffff",
      stroke: "#94a3b8",
      "stroke-width": 0.25,
      "data-kind": "sheet",
      "data-id": sh.activeSheetId,
    }));
    if (sh.background?.primitives?.length) {
      const vectors = svgEl("g", { class: "drw-cached-vectors", "pointer-events": "none" });
      this.appendDrawPrims(vectors, sh.background.primitives);
      bgG.appendChild(vectors);
    } else if (sh.background?.png) {
      bgG.appendChild(svgEl("image", {
        x: 0, y: 0, width: sw, height: sh.background.reviewLayout ? shH : shH - 8,
        href: `data:image/png;base64,${sh.background.png}`,
        preserveAspectRatio: sh.background.reviewLayout ? "none" : "xMidYMid meet",
        "pointer-events": "none",
      }));
    }
    this.sheetLayer.appendChild(bgG);

    // 2–3) Shared zone grid and title block in sheet millimetres
    this.renderFrame("drw-border", sh.frame.border);
    this.renderFrame("drw-title-block", sh.frame.title);

    // 4) Drawing Views (shaded, hatch, hidden, visible, bounding frame, caption)
    const viewsG = svgEl("g", { class: "drw-views" });
    for (const vs of sh.views ?? []) {
      const group = this.buildViewGroup(vs);
      this.viewGroups.set(vs.view.id, group);
      viewsG.appendChild(group);
    }
    this.sheetLayer.appendChild(viewsG);

    // 5) Section cutting lines & Detail circles drawn on parent views
    const cutsG = svgEl("g", { class: "drw-section-detail-markers" });
    for (const vs of sh.views ?? []) {
      const v = vs.view;
      if (v.kind === "section" && v.sectionLine && (!v.sectionLine.mode || v.sectionLine.mode === "straight")) { // port-drawing-ext
        cutsG.appendChild(this.buildSectionLineMarker(v.id, v.sectionLine));
      }
      if (v.kind === "detail" && v.detailCircle) {
        cutsG.appendChild(this.buildDetailCircleMarker(v.id, v.detailCircle));
      }
    }
    this.sheetLayer.appendChild(cutsG);

    this.renderAnnotations(sh);
    this.sheetLayer.appendChild(this.annotationLayer);
    if (sh.extPrims?.length) {
      const extG = svgEl('g', { class: 'drw-views-ext', 'pointer-events': 'none' });
      this.appendDrawPrims(extG, sh.extPrims);
      this.sheetLayer.appendChild(extG);
    }
  }

  private renderAnnotations(sh: DrawingSheetView) {
    this.annotationLayer.replaceChildren();

    // 6) Centermarks
    const cmG = svgEl("g", { class: "drw-centermarks" });
    for (const cm of sh.centermarks ?? []) {
      cmG.appendChild(this.buildCentermarkGroup(cm));
    }
    this.annotationLayer.appendChild(cmG);

    // 7) BOM Tables
    const bomG = svgEl("g", { class: "drw-boms" });
    for (const bom of sh.bomTables ?? []) {
      bomG.appendChild(this.buildBOMGroup(bom));
    }
    this.annotationLayer.appendChild(bomG);

    // 8) Balloons
    const balG = svgEl("g", { class: "drw-balloons" });
    for (const b of sh.balloons ?? []) {
      balG.appendChild(this.buildBalloonGroup(b));
    }
    this.annotationLayer.appendChild(balG);

    // 9) 2D Engineering Dimensions
    const dimG = svgEl("g", { class: "drw-dimensions" });
    for (const d of sh.dimensions ?? []) {
      dimG.appendChild(this.buildDimensionGroup(d));
    }
    for(const item of this.modelItems){
      const g=svgEl("g",{class:"drw-model-preview","pointer-events":"none"});
      this.drawDimension(g,item.layout,item.label,"#0873cd",false);
      dimG.appendChild(g);
    }
    this.annotationLayer.appendChild(dimG);
    this.annotationLayer.appendChild(this.controlLayer);
    this.renderControls();

    // 10) Notes
    const noteG = svgEl("g", { class: "drw-notes" });
    for (const n of sh.notes ?? []) {
      noteG.appendChild(this.buildNoteGroup(n));
    }
    this.annotationLayer.appendChild(noteG);

    // 11) port-drawing-ext: Centerlines, Welds, Hole Callouts, Hole & Revision Tables
    this.renderExtAnnotations(sh);

  }

  // port-drawing-ext: unified renderer for DrawPrim (parity with SVG, DXF & PDF exporters)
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
          transform: p.rot ? `rotate(${-p.rot} ${round2(p0.x)} ${round2(this.fy(p0.y))})` : undefined,
        }, p.text));
      }
    }
  }

  // port-drawing-ext: render centerlines, welds, hole callouts, hole & revision tables
  private renderExtAnnotations(sh: DrawingSheetView): void {
    const fy = (y: number) => this.fy(y);
    const dragOffset = (kind: "weld" | "holeCallout" | "holeTable" | "revisionTable" | "cutListTable", id: string): string | undefined => {
      if (this.drag?.mode === "annotation" && this.drag.kind === kind && this.drag.id === id) {
        return `translate(${this.drag.curDelta.x.toFixed(2)}, ${(-this.drag.curDelta.y).toFixed(2)})`;
      }
      return undefined;
    };

    if (sh.centerlines?.length) {
      const g = svgEl("g", { class: "drw-centerlines" });
      for (const cl of sh.centerlines) {
        const sel = this.selectedKind === "centerline" && this.selectedId === cl.id;
        g.appendChild(svgEl("line", {
          x1: round2(cl.p1.x), y1: round2(fy(cl.p1.y)),
          x2: round2(cl.p2.x), y2: round2(fy(cl.p2.y)),
          stroke: sel ? COLOR_SELECT : COLOR_CENTER,
          "stroke-width": sel ? 0.35 : 0.18,
          "stroke-dasharray": "5 1.2 1 1.2",
          "data-kind": "centerline", "data-id": cl.id,
        }));
      }
      this.annotationLayer.appendChild(g);
    }

    if (sh.welds?.length) {
      const wg = svgEl("g", { class: "drw-welds" });
      for (const w of sh.welds) {
        wg.appendChild(this.buildWeldGroup(w, this.selectedKind === "weld" && this.selectedId === w.id, dragOffset("weld", w.id)));
      }
      this.annotationLayer.appendChild(wg);
    }

    if (sh.holeCallouts?.length) {
      const hcg = svgEl("g", { class: "drw-hole-callouts" });
      for (const hc of sh.holeCallouts) {
        hcg.appendChild(this.buildHoleCalloutGroup(hc, this.selectedKind === "holeCallout" && this.selectedId === hc.id, dragOffset("holeCallout", hc.id)));
      }
      this.annotationLayer.appendChild(hcg);
    }

    if (sh.holeTables?.length) {
      const htg = svgEl("g", { class: "drw-hole-tables" });
      for (const ht of sh.holeTables) {
        htg.appendChild(this.buildHoleTableGroup(ht, this.selectedKind === "holeTable" && this.selectedId === ht.id, dragOffset("holeTable", ht.id)));
      }
      this.annotationLayer.appendChild(htg);
    }

    if (sh.revisionTables?.length) {
      const rtg = svgEl("g", { class: "drw-revision-tables" });
      for (const rt of sh.revisionTables) {
        rtg.appendChild(this.buildRevisionTableGroup(rt, this.selectedKind === "revisionTable" && this.selectedId === rt.id, dragOffset("revisionTable", rt.id)));
      }
      this.annotationLayer.appendChild(rtg);
    }

    if (sh.cutListTables?.length) { // port-weldments
      const cltg = svgEl("g", { class: "drw-cut-list-tables" });
      for (const ct of sh.cutListTables) {
        cltg.appendChild(buildCutListTableSVGGroup(ct, fy, this.selectedKind === "cutListTable" && this.selectedId === ct.id, dragOffset("cutListTable", ct.id)));
      }
      this.annotationLayer.appendChild(cltg);
    }
  }

  private buildWeldGroup(w: DrawingWeld, sel: boolean, transform?: string): SVGGElement {
    const fy = (y: number) => this.fy(y);
    const g = svgEl("g", { "data-kind": "weld", "data-id": w.id, cursor: "move", transform });
    const stroke = sel ? COLOR_SELECT : COLOR_INK;
    const missingEnd = w.pos.x === 0 && w.pos.y === 0;
    const elbow = w.elbow && Math.hypot(w.elbow.x, w.elbow.y) >= 1e-6 ? w.elbow
      : missingEnd ? { x: w.anchor.x + 12, y: w.anchor.y + 12 } : { x: w.pos.x - 18, y: w.pos.y };
    const refEnd = missingEnd || Math.hypot(w.pos.x - elbow.x, w.pos.y - elbow.y) < 10 ? { x: elbow.x + 20, y: elbow.y } : w.pos;

    g.appendChild(svgEl("rect", {
      x: Math.min(elbow.x, refEnd.x) - 2, y: fy(elbow.y + 6), width: Math.abs(refEnd.x - elbow.x) + 8, height: 12, fill: "transparent",
    }));
    g.appendChild(svgEl("polyline", {
      points: `${w.anchor.x},${fy(w.anchor.y)} ${elbow.x},${fy(elbow.y)} ${refEnd.x},${fy(refEnd.y)}`,
      fill: "none", stroke, "stroke-width": 0.3,
    }));
    const ap = arrowPointsSvg(elbow.x, fy(elbow.y), w.anchor.x, fy(w.anchor.y));
    if (ap) g.appendChild(svgEl("polygon", { points: ap, fill: stroke }));

    if (w.allAround) {
      g.appendChild(svgEl("circle", { cx: elbow.x, cy: fy(elbow.y), r: 1.5, fill: "none", stroke, "stroke-width": 0.28 }));
    }
    if (w.fieldWeld) {
      g.appendChild(svgEl("line", { x1: elbow.x, y1: fy(elbow.y), x2: elbow.x, y2: fy(elbow.y + 5.5), stroke, "stroke-width": 0.3 }));
      g.appendChild(svgEl("polygon", {
        points: `${elbow.x},${fy(elbow.y + 5.5)} ${elbow.x + 4},${fy(elbow.y + 4.3)} ${elbow.x},${fy(elbow.y + 3)}`,
        fill: stroke,
      }));
    }

    const midX = (elbow.x + refEnd.x) * 0.5;
    const drawSide = (below: boolean) => {
      const sign = below ? -1 : 1;
      const y0 = elbow.y;
      switch (w.weldType) {
        case "v_groove":
          g.appendChild(svgEl("polyline", {
            points: `${midX - 2.5},${fy(y0 + sign * 3.5)} ${midX},${fy(y0)} ${midX + 2.5},${fy(y0 + sign * 3.5)}`,
            fill: "none", stroke, "stroke-width": 0.32,
          }));
          break;
        case "bevel":
          g.appendChild(svgEl("polyline", {
            points: `${midX - 1.5},${fy(y0 + sign * 3.5)} ${midX - 1.5},${fy(y0)} ${midX + 2.2},${fy(y0 + sign * 3.5)}`,
            fill: "none", stroke, "stroke-width": 0.32,
          }));
          break;
        case "square":
          g.appendChild(svgEl("line", { x1: midX - 1.2, y1: fy(y0), x2: midX - 1.2, y2: fy(y0 + sign * 3.5), stroke, "stroke-width": 0.32 }));
          g.appendChild(svgEl("line", { x1: midX + 1.2, y1: fy(y0), x2: midX + 1.2, y2: fy(y0 + sign * 3.5), stroke, "stroke-width": 0.32 }));
          break;
        case "plug":
          g.appendChild(svgEl("rect", {
            x: midX - 2.2, y: fy(below ? y0 : y0 + 3.0), width: 4.4, height: 3.0, fill: "none", stroke, "stroke-width": 0.32,
          }));
          break;
        case "spot":
          g.appendChild(svgEl("circle", { cx: midX, cy: fy(y0 + sign * 1.8), r: 1.6, fill: "none", stroke, "stroke-width": 0.32 }));
          break;
        default:
          g.appendChild(svgEl("polygon", {
            points: `${midX - 2},${fy(y0)} ${midX - 2},${fy(y0 + sign * 3.6)} ${midX + 2},${fy(y0)}`,
            fill: "none", stroke, "stroke-width": 0.32,
          }));
      }
      if (w.size) {
        g.appendChild(svgEl("text", { x: midX - 3, y: fy(y0 + sign * 1.2) + 1, fill: stroke, "font-size": 2.8, "text-anchor": "end" }, w.size));
      }
      if (w.length) {
        const lp = w.pitch ? `${w.length}-${w.pitch}` : w.length;
        g.appendChild(svgEl("text", { x: midX + 3.2, y: fy(y0 + sign * 1.2) + 1, fill: stroke, "font-size": 2.8 }, lp));
      }
    };
    if (w.side === "other") drawSide(false);
    else if (w.side === "both") { drawSide(true); drawSide(false); }
    else drawSide(true);

    if (w.tailNote) {
      const dirX = refEnd.x < elbow.x ? -1 : 1;
      g.appendChild(svgEl("polyline", {
        points: `${refEnd.x + dirX * 3},${fy(refEnd.y + 2.5)} ${refEnd.x},${fy(refEnd.y)} ${refEnd.x + dirX * 3},${fy(refEnd.y - 2.5)}`,
        fill: "none", stroke, "stroke-width": 0.28,
      }));
      g.appendChild(svgEl("text", {
        x: refEnd.x + dirX * 3.6, y: fy(refEnd.y) + 1, fill: stroke, "font-size": 2.8,
        "text-anchor": dirX < 0 ? "end" : "start",
      }, w.tailNote));
    }
    return g;
  }

  private buildHoleCalloutGroup(hc: DrawingHoleCallout, sel: boolean, transform?: string): SVGGElement {
    const fy = (y: number) => this.fy(y);
    const g = svgEl("g", { "data-kind": "holeCallout", "data-id": hc.id, cursor: "move", transform });
    const stroke = sel ? COLOR_SELECT : COLOR_INK;
    const txt = hc.overrideText || hc.text || `Ø${hc.diameter}`;
    g.appendChild(svgEl("polyline", {
      points: `${hc.anchor.x},${fy(hc.anchor.y)} ${hc.elbow.x},${fy(hc.elbow.y)} ${hc.textPos.x},${fy(hc.textPos.y)}`,
      fill: "none", stroke, "stroke-width": 0.24,
    }));
    const ap = arrowPointsSvg(hc.elbow.x, fy(hc.elbow.y), hc.anchor.x, fy(hc.anchor.y));
    if (ap) g.appendChild(svgEl("polygon", { points: ap, fill: stroke }));
    const isLeft = hc.textPos.x < hc.elbow.x;
    g.appendChild(svgEl("text", {
      x: hc.textPos.x + (isLeft ? -1 : 1), y: fy(hc.textPos.y) - 0.8,
      fill: stroke, "font-size": 3.2, "text-anchor": isLeft ? "end" : "start",
    }, txt));
    return g;
  }

  private buildHoleTableGroup(ht: DrawingHoleTable, sel: boolean, transform?: string): SVGGElement {
    const fy = (y: number) => this.fy(y);
    const g = svgEl("g", { "data-kind": "holeTable", "data-id": ht.id, cursor: "move" });
    const stroke = sel ? COLOR_SELECT : COLOR_INK;
    const o = ht.origin;
    g.appendChild(svgEl("line", { x1: o.x, y1: fy(o.y), x2: o.x + 10, y2: fy(o.y), stroke, "stroke-width": 0.3 }));
    g.appendChild(svgEl("line", { x1: o.x, y1: fy(o.y), x2: o.x, y2: fy(o.y + 10), stroke, "stroke-width": 0.3 }));
    const axX = arrowPointsSvg(o.x, fy(o.y), o.x + 10, fy(o.y), 2.5, 0.8);
    const axY = arrowPointsSvg(o.x, fy(o.y), o.x, fy(o.y + 10), 2.5, 0.8);
    if (axX) g.appendChild(svgEl("polygon", { points: axX, fill: stroke }));
    if (axY) g.appendChild(svgEl("polygon", { points: axY, fill: stroke }));
    g.appendChild(svgEl("text", { x: o.x - 2, y: fy(o.y) + 3.2, fill: stroke, "font-size": 2.6 }, ht.originLabel || "0,0"));
    for (const row of ht.rows ?? []) {
      g.appendChild(svgEl("text", {
        x: row.centerSheet.x + 2, y: fy(row.centerSheet.y) - 2,
        fill: "#1d4ed8", "font-size": 2.8, "font-weight": "bold",
      }, row.tag));
    }

    const tbl = svgEl("g", { transform });
    const colW = [16, 20, 20, 48];
    const headers = ["标签", "X", "Y", "尺寸"];
    const totalW = colW.reduce((a, b) => a + b, 0);
    const rowH = 6.5;
    const rows = ht.rows ?? [];
    const nRows = rows.length + (ht.showHeader ? 1 : 0);
    const topY = fy(ht.pos.y);
    const leftX = ht.pos.x;
    tbl.appendChild(svgEl("rect", {
      x: leftX, y: topY, width: totalW, height: nRows * rowH,
      fill: sel ? "#f2f8ff" : "#ffffff", stroke, "stroke-width": sel ? 0.65 : 0.45,
    }));
    let curRow = 0;
    if (ht.showHeader) {
      let cx = leftX;
      for (let i = 0; i < headers.length; i++) {
        tbl.appendChild(svgEl("text", {
          x: cx + colW[i]! * 0.5, y: topY + rowH * 0.7,
          fill: stroke, "font-size": 2.8, "font-weight": "bold", "text-anchor": "middle",
        }, headers[i]!));
        cx += colW[i]!;
      }
      curRow++;
      tbl.appendChild(svgEl("line", { x1: leftX, y1: topY + curRow * rowH, x2: leftX + totalW, y2: topY + curRow * rowH, stroke, "stroke-width": 0.4 }));
    }
    for (const row of rows) {
      const vals = [row.tag, String(Math.round(row.x * 100) / 100), String(Math.round(row.y * 100) / 100), row.size];
      let cx = leftX;
      for (let i = 0; i < vals.length; i++) {
        tbl.appendChild(svgEl("text", {
          x: cx + colW[i]! * 0.5, y: topY + curRow * rowH + rowH * 0.7,
          fill: stroke, "font-size": 2.6, "text-anchor": "middle",
        }, vals[i]!));
        cx += colW[i]!;
      }
      curRow++;
      if (curRow < nRows) {
        tbl.appendChild(svgEl("line", { x1: leftX, y1: topY + curRow * rowH, x2: leftX + totalW, y2: topY + curRow * rowH, stroke, "stroke-width": 0.25 }));
      }
    }
    let cx = leftX;
    for (let i = 0; i + 1 < colW.length; i++) {
      cx += colW[i]!;
      tbl.appendChild(svgEl("line", { x1: cx, y1: topY, x2: cx, y2: topY + nRows * rowH, stroke, "stroke-width": 0.25 }));
    }
    g.appendChild(tbl);
    return g;
  }

  private buildRevisionTableGroup(rt: DrawingRevisionTable, sel: boolean, transform?: string): SVGGElement {
    const fy = (y: number) => this.fy(y);
    const g = svgEl("g", { "data-kind": "revisionTable", "data-id": rt.id, cursor: "move", transform });
    const stroke = sel ? COLOR_SELECT : COLOR_INK;
    const colW = [14, 14, 52, 24, 22];
    const headers = ["区域", "版本", "说明", "日期", "批准"];
    const totalW = colW.reduce((a, b) => a + b, 0);
    const rowH = 6.5;
    const rows = rt.rows ?? [];
    const nRows = rows.length + (rt.showHeader ? 1 : 0);
    const topY = fy(rt.pos.y);
    const leftX = rt.pos.x;

    g.appendChild(svgEl("rect", {
      x: leftX, y: topY, width: totalW, height: nRows * rowH,
      fill: sel ? "#f2f8ff" : "#ffffff", stroke, "stroke-width": sel ? 0.65 : 0.45,
    }));
    let curRow = 0;
    if (rt.showHeader) {
      let cx = leftX;
      for (let i = 0; i < headers.length; i++) {
        g.appendChild(svgEl("text", {
          x: cx + colW[i]! * 0.5, y: topY + rowH * 0.7,
          fill: stroke, "font-size": 2.8, "font-weight": "bold", "text-anchor": "middle",
        }, headers[i]!));
        cx += colW[i]!;
      }
      curRow++;
      g.appendChild(svgEl("line", { x1: leftX, y1: topY + curRow * rowH, x2: leftX + totalW, y2: topY + curRow * rowH, stroke, "stroke-width": 0.4 }));
    }
    for (const row of rows) {
      const vals = [row.zone || "", row.rev, row.description, row.date, row.approved || ""];
      let cx = leftX;
      for (let i = 0; i < vals.length; i++) {
        g.appendChild(svgEl("text", {
          x: cx + colW[i]! * 0.5, y: topY + curRow * rowH + rowH * 0.7,
          fill: stroke, "font-size": 2.6, "text-anchor": "middle",
        }, vals[i]!));
        cx += colW[i]!;
      }
      curRow++;
      if (curRow < nRows) {
        g.appendChild(svgEl("line", { x1: leftX, y1: topY + curRow * rowH, x2: leftX + totalW, y2: topY + curRow * rowH, stroke, "stroke-width": 0.25 }));
      }
    }
    let cx = leftX;
    for (let i = 0; i + 1 < colW.length; i++) {
      cx += colW[i]!;
      g.appendChild(svgEl("line", { x1: cx, y1: topY, x2: cx, y2: topY + nRows * rowH, stroke, "stroke-width": 0.25 }));
    }
    return g;
  }

  // Updating a leader while the pointer moves should not redraw the model views.
  private renderControls() {
    this.controlLayer.replaceChildren();
    if (!this.sheet) return;
    for (const c of this.sheet.controls ?? []) {
      const drag = this.drag?.mode === "control" && this.drag.id === c.item.id ? this.drag.preview : undefined;
      this.controlLayer.appendChild(this.controlGroup(drag ?? c));
    }
    if (this.controlPreview) this.controlLayer.appendChild(this.controlGroup(this.controlPreview, true));
    if (this.controlMark) this.controlLayer.appendChild(svgEl("circle", {
      cx: this.controlMark.x, cy: this.fy(this.controlMark.y), r: 1.25, fill: COLOR_SNAP, "pointer-events": "none",
    }));
  }

  private renderFrame(name: string, group: SheetFrameGroup) {
    const g = svgEl("g", { class: name, fill: "none", stroke: COLOR_INK, "pointer-events": "none" });
    for (const r of group.rects ?? []) {
      g.appendChild(svgEl("rect", {
        x: r.min.x, y: this.fy(r.max.y), width: r.max.x - r.min.x, height: r.max.y - r.min.y,
        "stroke-width": r.weight,
      }));
    }
    for (const line of group.lines ?? []) {
      g.appendChild(svgEl("line", {
        x1: line.a.x, y1: this.fy(line.a.y), x2: line.b.x, y2: this.fy(line.b.y),
        "stroke-width": line.weight,
        ...(line.center ? { stroke: COLOR_CENTER, "stroke-dasharray": "3 1 0.8 1" } : {}),
      }));
    }
    for (const c of group.circles ?? []) {
      g.appendChild(svgEl("circle", {
        cx: c.center.x, cy: this.fy(c.center.y), r: c.radius, "stroke-width": 0.35,
      }));
    }
    for (const cell of group.cells ?? []) {
      g.appendChild(svgEl("text", {
        x: cell.pos.x, y: this.fy(cell.pos.y), stroke: "none", fill: COLOR_INK,
        "font-size": cell.size, "font-weight": cell.bold ? "bold" : "normal", "text-anchor": cell.anchor,
      }, cell.text));
    }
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

    const g = svgEl("g", {
      class: isSel ? "drw-view selected" : "drw-view",
      "data-kind": "view",
      "data-id": v.id,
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
      fill: "transparent", stroke: "#cbd5e1", "stroke-width": 0.2, "stroke-dasharray": "2 2",
      "data-kind": "view",
      "data-id": v.id,
    }));

    // 1) Shaded triangle fills (when shaded/shadedEdges or triangles emitted)
    const showShaded = v.displayStyle === "shaded" || v.displayStyle === "shadedEdges" || v.displayStyle === "";
    if (showShaded && pv.shadedPng) {
      g.appendChild(svgEl('image', {
        class: 'drw-shaded', 'pointer-events': 'none', preserveAspectRatio: 'none',
        x: pv.boundsMin.x, y: this.fy(pv.boundsMax.y),
        width: pv.boundsMax.x - pv.boundsMin.x, height: pv.boundsMax.y - pv.boundsMin.y,
        href: `data:image/png;base64,${pv.shadedPng}`,
      }));
    } else if (showShaded && pv.shadedPaths?.length) {
      const sg = svgEl("g", { class: "drw-shaded", "pointer-events":"none", "stroke-linejoin":"round" });
      for(const {fill,path} of pv.shadedPaths) {
        sg.appendChild(svgEl("path", {d:path,fill,stroke:fill,"stroke-width":0.55,"vector-effect":"non-scaling-stroke"}));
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

    // 4b) port-drawing-ext: Phantom lines (alternate position & phantom tangent edges) & per-view break/crop/broken-out prims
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
        class: 'drw-caption', fill: COLOR_INK,
        "font-size": 3.4, "text-anchor": "middle",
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

    const table = this.sheet!.bomLayouts[bom.id]!;
    const { width: totalW, height: totalH } = table;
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

    if (table.headerHeight > 0) {
      g.appendChild(svgEl("rect", {
        x: round2(leftX), y: round2(topY), width: round2(totalW), height: round2(table.headerHeight),
        fill: "#f1f5f9", stroke: "none", "pointer-events": "none",
      }));
    }
    for (const { a, b } of table.lines ?? []) {
      g.appendChild(svgEl("line", {
        x1: round2(leftX + a.x), y1: round2(topY + a.y),
        x2: round2(leftX + b.x), y2: round2(topY + b.y),
        stroke: "#334155", "stroke-width": 0.22, "pointer-events": "none",
      }));
    }
    for (const label of table.labels ?? []) {
      g.appendChild(svgEl("text", {
        x: round2(leftX + label.x), y: round2(topY + label.y), fill: COLOR_INK,
        "font-size": label.size, "font-weight": label.header ? "bold" : "normal",
        "text-anchor": "middle", "pointer-events": "none",
      }, label.text));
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
    const label = this.sheet?.dimensionLabels[dim.id];
    const broken = !!label?.error || dim.status === "dangling";
    const stroke = broken ? "#be2828" : isSel ? COLOR_SELECT : isHover ? COLOR_HOVER : COLOR_INK;
    const text = dim.status === "dangling" ? "⚠ 引用失效" : label?.text ?? "";

    const g = svgEl("g", { class: "drw-dimension", "data-kind": "dimension", "data-id": dim.id });

    g.appendChild(svgEl("title", {}, label?.error ?? (dim.link?.modelId?"三维尺寸 "+dim.link.modelId+" · 公差随零件更新":"拖动调整标注，双击编辑公差与精度")));
    const layout = this.drag?.mode === "dimension" && this.drag.id === dim.id
      ? this.drag.preview ?? label?.layout : label?.layout;
    if (layout) this.drawDimension(g,layout,text,stroke,isSel,dim,broken);
    return g;
  }

  private drawDimension(g:SVGGElement,layout:DimensionLayout,text:string,stroke:string,isSel:boolean,dim?:DrawingDimension,broken=false) {
    for (const {a,b} of layout.lines) {
      const endpoints = {x1:round2(a.x),y1:round2(this.fy(a.y)),x2:round2(b.x),y2:round2(this.fy(b.y))};
      g.appendChild(svgEl("line",{...endpoints,stroke:"transparent","stroke-width":2.5}));
      g.appendChild(svgEl("line",{...endpoints,stroke,"stroke-width":isSel ? 0.35 : 0.22,"pointer-events":"none"}));
    }
    for (const {a,b} of layout.arrows) {
      const points = arrowPointsSvg(a.x,this.fy(a.y),b.x,this.fy(b.y),2.8,0.85);
      if (points) g.appendChild(svgEl("polygon",{points,fill:stroke}));
    }
    const pos = layout.textPos;
    g.appendChild(svgEl("text", {
      transform: `translate(${round2(pos.x)} ${round2(this.fy(pos.y))}) rotate(${-layout.angle})`,
      fill: stroke, "font-size": 3.2, "font-weight": isSel ? "600" : "normal", "text-anchor": "middle",
      ...(dim?{"data-kind": "dimension", "data-id": dim.id, cursor: broken ? "default" : "move"}:{}),
    }, text));
  }

  private controlGroup(v: ControlView, preview = false) {
    const { item, layout, error } = v;
    const selected = this.selectedKind === "control" && this.selectedId === item.id;
    const hovered = this.hoverTarget?.kind === "control" && this.hoverTarget.id === item.id;
    const color = error ? "#be2417" : preview || selected ? COLOR_SELECT : hovered ? COLOR_HOVER : COLOR_INK;
    const g = svgEl("g", preview
      ? { class: "drw-control-preview", "pointer-events": "none" }
      : { class: "drw-control", "data-kind": "control", "data-id": item.id,
          opacity: this.controlPreview?.item.id === item.id ? .16 : 1, cursor: error ? "help" : "move" });
    if (item.finish) g.setAttribute("data-finish",finishSpec(item.finish).parameter);
    g.appendChild(svgEl("title", {}, error ?? (v.caption ? v.caption+" · " : "")+"拖动标注，双击编辑，右键重新关联引线"));
    const xy = (p: Vec2) => `${round2(p.x)} ${round2(this.fy(p.y))}`;
    const path = layout.lines.map(({a, b}) => `M${xy(a)}L${xy(b)}`).join("");
    g.appendChild(svgEl("path", { d: path, stroke: color, "stroke-width": selected || preview ? .34 : .25, fill: "none" }));
    if (layout.triangle?.length) {
      g.appendChild(svgEl("polygon", { points: layout.triangle.map(xy).join(" "), fill: color }));
    }
    for (const t of layout.texts) {
      g.appendChild(svgEl("text", {
        x: round2(t.pos.x), y: round2(this.fy(t.pos.y)+1.12), fill: color, "font-size": 3.2, "text-anchor": "middle",
      }, t.text));
    }
    const { min, max } = layout;
    g.appendChild(svgEl("rect", { class: "drw-control-box", x: min.x, y: this.fy(max.y),
      width: max.x-min.x, height: max.y-min.y, fill: "transparent" }));
    return g;
  }

  private dragAnchor(d: Extract<DragState, {mode: "dimension" | "control"}>): Vec2 {
    return { x: round2(d.origPos.x + d.curDelta.x), y: round2(d.origPos.y + d.curDelta.y) };
  }

  // Coalesce pointer moves and discard late replies after release, cancellation
  // or document changes. The kernel owns every layout, including previews.
  private async previewDrag(d: Extract<DragState, {mode: "dimension" | "control"}>) {
    if (d.busy) return;
    d.busy = true;
    const delta = d.curDelta;
    try {
      if (d.mode === "control") {
        d.preview = await this.callbacks.onPreviewControlMove?.(d.id, this.dragAnchor(d));
      } else {
        d.preview = await this.callbacks.onPreviewDimension?.(d.id, this.dragAnchor(d));
      }
      if (this.drag !== d || this.disposed) return;
      this.refreshPreview(d);
    } catch {
      // Keep the last valid preview. The final commit reports any invalid position.
    } finally {
      d.busy = false;
      if (this.drag === d && !this.disposed && delta !== d.curDelta) void this.previewDrag(d);
    }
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
    if (!this.activeSnap && !this.toolDraft) {
      if (this.interactiveLayer.childNodes.length > 0) {
        this.interactiveLayer.innerHTML = "";
      }
      return;
    }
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

      case "twoPt": { // port-drawing-ext
        const { p1, cur } = this.toolDraft;
        this.interactiveLayer.appendChild(svgEl("line", {
          x1: round2(p1.x), y1: round2(this.fy(p1.y)),
          x2: round2(cur.x), y2: round2(this.fy(cur.y)),
          stroke: COLOR_SELECT, "stroke-width": 0.35, "stroke-dasharray": "3 1.5",
        }));
        this.interactiveLayer.appendChild(svgEl("circle", {
          cx: round2(p1.x), cy: round2(this.fy(p1.y)), r: 1.2, fill: COLOR_SELECT,
        }));
        break;
      }
    }
  }

  // ---- Hit Testing & Snapping ----

  private findTargetFromEvent(e: MouseEvent): { kind: SelectableKind; id: string } | null {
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
          const dx = sheetPos.x - sp.x, dy = sheetPos.y - sp.y;
          if (Math.abs(dx) > tolMm || Math.abs(dy) > tolMm) continue;
          const d = Math.hypot(dx, dy);
          if (d <= tolMm && (!best || d < best.dist)) {
            best = { kind: "point", viewId: vid, pos: { ...sp }, dist: d };
          }
        }
      }
    }
    return best;
  }

  // ---- Pointer & Keyboard Event Handlers ----

  private refreshPreview(d: Extract<DragState,{mode:'dimension'|'control'|'balloon'}>) {
    if (!this.sheet) return;
    if (d.mode === 'control') { this.renderControls(); return; }
    const id = d.mode === 'balloon' ? d.balloon.id : d.id;
    const node = this.annotationLayer.querySelector(`g[data-kind="${d.mode}"][data-id="${CSS.escape(id)}"]`);
    if (!node) return;
    if (d.mode === 'balloon') node.replaceWith(this.buildBalloonGroup(d.balloon));
    else {
      const dim = this.sheet.dimensions.find(item => item.id === id);
      if (dim) node.replaceWith(this.buildDimensionGroup(dim));
    }
  }

  private translateDrag(d: Extract<DragState,{mode:'view'|'annotation'|'bom'}>, reset = false) {
    let node: Element | null | undefined;
    if (d.mode === 'view') node = this.viewGroups.get(d.viewId);
    else {
      const kind = d.mode === 'bom' ? 'bom' : d.kind;
      const id = d.mode === 'bom' ? d.bomId : d.id;
      node = this.annotationLayer.querySelector(`g[data-kind="${kind}"][data-id="${CSS.escape(id)}"]`);
    }
    if (reset) node?.removeAttribute('transform');
    else node?.setAttribute('transform', `translate(${d.curDelta.x.toFixed(2)}, ${(-d.curDelta.y).toFixed(2)})`);
  }

  private cancelDrag = () => {
    const drag = this.drag;
    this.drag = null;
    this.lastDimClick = null;
    this.updateCursor();
    if (drag && drag.mode !== 'pan' && drag.moved) {
      if (drag.mode === 'dimension' || drag.mode === 'control' || drag.mode === 'balloon') this.refreshPreview(drag);
      else this.translateDrag(drag, true);
    }
  };

  private handleKeyDown(e: KeyboardEvent) {
    if (document.querySelector("dialog[open]")) return;
    if (e.key === "Escape" && this.drag) {
      this.cancelDrag();
      return;
    }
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
    if (!this.sheet || e.button === 2) return;
    try {
      this.svg.setPointerCapture(e.pointerId);
    } catch {
      // ignore if capture unavailable
    }

    // Pan via MMB, Space+LMB, or Alt+LMB
    if (e.button === 1 || (e.button === 0 && (this.spaceDown || e.altKey))) {
      if (e.button === 1 && !e.shiftKey && !e.ctrlKey && !e.altKey && !e.metaKey) {
        const now = performance.now();
        if (now - this.lastMMBDownAt < 340 && Math.hypot(e.clientX-this.lastMMBPos.x,e.clientY-this.lastMMBPos.y)<6) {
          this.lastMMBDownAt = 0;
          this.zoomToFit();
          return;
        }
        this.lastMMBDownAt = now;
        this.lastMMBPos = { x:e.clientX, y:e.clientY };
      }
      this.drag = {
        mode: "pan",
        zoom: e.button===1 && e.shiftKey,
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
        // The selection redraw replaces the DOM target between clicks.
        if (hit?.kind === "dimension" || hit?.kind === "control") {
          const last = this.lastDimClick, now = performance.now();
          if (last?.id === hit.id && now - last.at < 420 && Math.hypot(e.clientX-last.x, e.clientY-last.y) < 5) {
            this.lastDimClick = null;
            if (hit.kind === "control") this.callbacks.onEditControl?.(hit.id);
            else this.callbacks.onEditTolerance?.(hit.id);
            return;
          }
          this.lastDimClick = {id:hit.id,at:now,x:e.clientX,y:e.clientY};
        } else this.lastDimClick = null;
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
      case "control":
        this.callbacks.onControlPick?.(this.findViewAtSheetPos(sheetPos)?.view.id ?? "", sheetPos);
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
      case "revisionTable": // port-drawing-ext
        this.callbacks.onCreateRevisionTable?.({ x: round2(sheetPos.x), y: round2(sheetPos.y) });
        return;
      case "weld":
      case "holeCallout":
      case "centerline":
      case "holeTable":
      case "auxiliaryView":
      case "chamferDim":
      case "ordinateDim":
        this.handleTwoPtAnnotationDown(this.tool, sheetPos);
        return;
    }
  }

  private handleSelectDown(sheetPos: Vec2, hit: { kind: SelectableKind; id: string } | null) {
    if (!this.sheet) return;
    if (!hit) {
      this.setSelected(null,null);
      this.callbacks.onSelect?.(null);
      return;
    }

    this.setSelected(hit.kind,hit.id);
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
    } else if (hit.kind === "control") {
      const c = this.sheet.controls?.find(v => v.item.id === hit.id);
      if (c && !c.error) {
        this.drag = { mode: "control", id: hit.id, origPos: c.item.pos, startSheet: sheetPos,
          curDelta: { x: 0, y: 0 }, moved: false };
      }
    } else if (hit.kind === "dimension") {
      const label = this.sheet.dimensionLabels[hit.id];
      if (label && !label.error) {
        this.drag = { mode: "dimension", id: hit.id, origPos: label.layout.anchor, startSheet: sheetPos,
          curDelta: { x: 0, y: 0 }, moved: false };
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
    } else if (hit.kind === "weld" || hit.kind === "holeCallout" || hit.kind === "holeTable" || hit.kind === "revisionTable" || hit.kind === "cutListTable") { // port-drawing-ext + port-weldments
      let origPos: Vec2 | null = null;
      if (hit.kind === "weld") origPos = this.sheet.welds?.find((w) => w.id === hit.id)?.pos ?? null;
      else if (hit.kind === "holeCallout") origPos = this.sheet.holeCallouts?.find((h) => h.id === hit.id)?.textPos ?? null;
      else if (hit.kind === "holeTable") origPos = this.sheet.holeTables?.find((h) => h.id === hit.id)?.pos ?? null;
      else if (hit.kind === "revisionTable") origPos = this.sheet.revisionTables?.find((r) => r.id === hit.id)?.pos ?? null;
      else if (hit.kind === "cutListTable") origPos = this.sheet.cutListTables?.find((c) => c.id === hit.id)?.pos ?? null; // port-weldments
      if (origPos) {
        this.drag = {
          mode: "annotation",
          kind: hit.kind,
          id: hit.id,
          origPos: { ...origPos },
          startSheet: sheetPos,
          curDelta: { x: 0, y: 0 },
          moved: false,
        };
      }
    }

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

  // port-drawing-ext: two-point interactive annotation / view tools
  private handleTwoPtAnnotationDown(
    tool: "weld" | "holeCallout" | "centerline" | "holeTable" | "auxiliaryView" | "chamferDim" | "ordinateDim",
    sheetPos: Vec2,
  ) {
    if (!this.sheet) return;
    if (this.toolDraft?.kind === "twoPt" && this.toolDraft.tool === tool) {
      const { viewId, p1 } = this.toolDraft;
      const snap2 = this.findSnap(sheetPos, false);
      const p2 = snap2 ? { x: round2(snap2.pos.x), y: round2(snap2.pos.y) } : { x: round2(sheetPos.x), y: round2(sheetPos.y) };
      this.toolDraft = null;
      this.renderInteractiveOverlay();
      if (tool === "weld") this.callbacks.onCreateWeld?.(viewId, p1, p2);
      else if (tool === "holeCallout") this.callbacks.onCreateHoleCallout?.(viewId, p1, p2);
      else if (tool === "centerline") this.callbacks.onCreateCenterline?.(viewId, p1, p2);
      else if (tool === "holeTable") this.callbacks.onCreateHoleTable?.(viewId, p1, p2);
      else if (tool === "auxiliaryView") this.callbacks.onCreateAuxiliaryView?.(viewId, p1, p2);
      else if (tool === "chamferDim") this.callbacks.onCreateChamferDim?.(viewId, p1, p2);
      else if (tool === "ordinateDim") this.callbacks.onCreateOrdinateDim?.(viewId, p1, p2);
      return;
    }
    const snap = this.findSnap(sheetPos, tool === "holeCallout");
    const view = snap
      ? this.sheet.views.find((v) => v.view.id === snap.viewId) ?? null
      : this.findNearestView(sheetPos);
    if (!view) return;
    const p1 = snap ? { x: round2(snap.pos.x), y: round2(snap.pos.y) } : { x: round2(sheetPos.x), y: round2(sheetPos.y) };
    this.toolDraft = { kind: "twoPt", tool, viewId: view.view.id, p1, cur: sheetPos };
    this.renderInteractiveOverlay();
  }

  private handlePointerMove(e: PointerEvent) {
    if (!this.sheet) return;

    if (this.drag?.mode === "pan") {
      this.lastMMBDownAt = 0;
      if (this.drag.zoom) {
        const rect = this.getSvgRect();
        this.zoomAtContainerPoint(this.drag.startClientX-rect.left, this.drag.startClientY-rect.top,
                                  Math.exp((this.drag.startClientY-e.clientY)*.008));
        this.drag.startClientY = e.clientY;
        return;
      }
      this.panX = this.drag.startPanX + (e.clientX - this.drag.startClientX);
      this.panY = this.drag.startPanY + (e.clientY - this.drag.startClientY);
      this.applyCameraTransform();
      return;
    }

    const sheetPos = this.clientToSheet(e.clientX, e.clientY);
    this.callbacks.onCursorSheet?.({ x: round2(sheetPos.x), y: round2(sheetPos.y) });

    if (this.drag) {
      const dx = sheetPos.x - this.drag.startSheet.x;
      const dy = sheetPos.y - this.drag.startSheet.y;
      if (!this.drag.moved && Math.hypot(dx, dy) > 0.8) {
        this.drag.moved = true;
      }
      if (this.drag.moved) {
        this.drag.curDelta = { x: dx, y: dy };
        if (this.drag.mode === "dimension" || this.drag.mode === "control") {
          this.lastDimClick = null;
          void this.previewDrag(this.drag);
        } else if (this.drag.mode === 'balloon') this.refreshPreview(this.drag);
        else this.translateDrag(this.drag);
      }
      return;
    }

    if (this.tool === "control") this.callbacks.onControlHover?.(sheetPos);
    // Update snap indicator for dimension / centermark tools
    if (this.tool === "dimension" && this.toolDraft?.kind !== "dimPlace" && this.toolDraft?.kind !== "dimCircle") {
      this.activeSnap = this.findSnap(sheetPos, false);
    } else if (this.tool === "centermark") {
      this.activeSnap = this.findSnap(sheetPos, true);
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
      } else if (this.toolDraft.kind === "balloon") {
        this.toolDraft.cur = sheetPos;
      } else if (this.toolDraft.kind === "twoPt") { // port-drawing-ext
        this.toolDraft.cur = sheetPos;
      }
      this.renderInteractiveOverlay();
      return;
    }

    // Hover highlight in select mode
    if (this.tool === "select") {
      const hit = this.findTargetFromEvent(e);
      const next = hit && hit.kind !== "sheet" ? hit : null;
      this.setHover(next);
      return;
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

      if (d.mode === "control" && d.moved) {
        this.refreshPreview(d);
        this.callbacks.onMoveControl?.(d.id, this.dragAnchor(d));
      } else if (d.mode === "dimension" && d.moved) {
        this.refreshPreview(d);
        this.callbacks.onMoveDimension?.(d.id, this.dragAnchor(d));
      } else if (d.mode === "view" && d.moved) {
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
      } else if (d.mode === "annotation" && d.moved) { // port-drawing-ext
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
    this.setHover(null);
    if (this.activeSnap !== null) {
      this.activeSnap = null;
      this.renderInteractiveOverlay();
    }
  }

  handleViewKey(e: KeyboardEvent): boolean {
    const {width,height} = this.getSvgRect();
    const delta = viewKey(e, viewControls().arrowDegrees, width, height);
    if (!delta || delta.kind==="rotate") return false;
    this.applyNavigation(delta);
    return true;
  }

  private applyNavigation(delta: NavigationDelta) {
    if (delta.kind === "zoom") {
      this.zoomAtContainerPoint(delta.x,delta.y,Math.exp(-delta.logDistance));
    } else {
      this.panX += delta.dx;
      this.panY += delta.dy;
      this.applyCameraTransform();
    }
  }

  private handleWheel(e: WheelEvent) {
    e.preventDefault();
    const rect = this.getSvgRect();
    const {reverseWheel,zoomAboutCenter} = viewControls();
    const x = zoomAboutCenter && !e.ctrlKey ? rect.width/2 : e.clientX-rect.left;
    const y = zoomAboutCenter && !e.ctrlKey ? rect.height/2 : e.clientY-rect.top;
    const delta = this.wheel.wheel(e,performance.now(),x,y,reverseWheel);
    if (delta) this.applyNavigation(delta);
  }
}
