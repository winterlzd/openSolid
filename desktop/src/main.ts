import * as THREE from "three";
import {
  Solid,
  events,
  type Snapshot,
  type BodyView,
  type FeatureInput,
  type DimensionInput,
  type RelationInput,
  type EdgeRef,
  type MeasureRef,
} from "./mygo";
import { Viewport, type CanvasEvent, type DisplayStyle, type PickResult } from "./viewport";
import { SketchController, type Tool, dimensionAnchor, dimensionText } from "./sketch";
import {
  constraintsOf,
  type SelectionItem,
  type StandardViewName,
} from "./doc";
import {
  askNumber,
  defaultDraft,
  escapeHTML,
  renderCommandBar,
  renderFeaturePanel,
  renderSketchPanel,
  renderStatus,
  renderTree,
  showError,
  toast,
  type FeatureDraft,
  type Tab,
} from "./ui";

let snap: Snapshot | null = null;
let cachedBodies: BodyView[] = [];
let lastBodyRev = 0;

let tab: Tab = "features";
let selectedNode = "";
let activeTool: Tool = "select";
let draft: FeatureDraft | null = null;
let editFeatureId = "";
let selectedFace: PickResult | null = null;
let selectedEdges: EdgeRef[] = [];
let selection: SelectionItem[] = [];
let managerPanel: "tree" | "props" = "tree";
let hoverTimer: number | null = null;

// Serialized drag state so 60fps pointer drags never interleave IPC calls or drop mouseup.
let dragStarted = false;
let dragInFlight = false;
let dragQueued: { entity: string; point: number; pos: { x: number; y: number } } | null = null;

const $ = <T extends HTMLElement = HTMLElement>(sel: string) => document.querySelector<T>(sel)!;

function fatal(msg: string) {
  const el = document.createElement("pre");
  el.style.cssText =
    "position:fixed;left:0;right:0;bottom:0;z-index:99;margin:0;padding:10px;background:#fff3f3;color:#a00;font-size:12px;white-space:pre-wrap";
  el.textContent = `openSolid 前端错误：\n${msg}`;
  document.body.appendChild(el);
}
window.addEventListener("error", (e) => fatal(e.message));
window.addEventListener("unhandledrejection", (e) => fatal(String(e.reason)));

const canvas = $<HTMLCanvasElement>("#canvas");
const overlay = $("#overlay");

const vp = new Viewport(canvas, overlay, {
  onCanvasDown(ev: CanvasEvent) {
    if (!snap) return;
    if (snap.sketch) {
      sketch.onDown(ev, snap.sketch);
      syncSketchSelection();
      renderProps();
      return;
    }
    const edge = vp.pickEdge(ev.x, ev.y);
    if (edge) {
      const same = selectedEdges.some((e) => sameEdge(e, edge));
      if (ev.shift || ev.ctrl) {
        selectedEdges = same ? selectedEdges.filter((e) => !sameEdge(e, edge)) : [...selectedEdges, edge];
      } else {
        selectedEdges = [edge];
      }
      selectedFace = null;
      vp.highlight.visible = false;
      vp.setEdgeOverlay(selectedEdges, null);
      selection = selectedEdges.map((e, i) => ({
        kind: "edge",
        id: `edge:${i}`,
        label: `边线 ${i + 1}`,
        edgeRef: e,
      }));
      $("#stat-message").textContent = selectedEdges.length ? `已选择 ${selectedEdges.length} 条边线` : "";
      if (draft && (draft.kind === "fillet" || draft.kind === "chamfer")) {
        draft = { ...draft, edges: [...selectedEdges] };
        renderProps();
      }
      return;
    }

    const hit = vp.pick(ev.x, ev.y);
    selectedFace = hit;
    if (!(ev.shift || ev.ctrl)) {
      selectedEdges = [];
      vp.setEdgeOverlay([], null);
      $("#stat-message").textContent = "";
    }
    if (hit) {
      vp.highlightFace(ev.x, ev.y);
      const faceItem: SelectionItem = {
        kind: "face",
        id: `face:${hit.bodyId}`,
        label: "实体平面",
        bodyId: hit.bodyId,
        faceRef: { point: hit.point, normal: hit.normal },
      };
      selection = ev.shift || ev.ctrl ? [...selection, faceItem] : [faceItem];
    } else {
      vp.highlight.visible = false;
      if (!(ev.shift || ev.ctrl)) selection = [];
    }
    if (hit && draft && draft.kind === "shell") {
      // Shell's property manager takes faces straight from the viewport.
      const ref = { point: hit.point, normal: hit.normal };
      const dup = draft.faces.some((f) => sameFace(f, ref));
      const faces = dup ? draft.faces : ev.shift || ev.ctrl ? [...draft.faces, ref] : [ref];
      draft = { ...draft, faces };
      renderProps();
    }
  },
  onCanvasMove(ev: CanvasEvent) {
    if (!snap) return;
    if (snap.sketch) {
      sketch.onMove(ev, snap.sketch);
      updateCursorReadout(ev);
      return;
    }
    if (hoverTimer !== null) return;
    hoverTimer = window.setTimeout(() => {
      hoverTimer = null;
      if (!snap || snap.sketch) return;
      const edge = vp.pickEdge(ev.x, ev.y);
      vp.setEdgeOverlay(selectedEdges, edge);
      if (edge) {
        vp.highlight.visible = false;
      } else {
        vp.highlightFace(ev.x, ev.y);
      }
    }, 40);
  },
  onCanvasUp() {
    if (!snap) return;
    if (snap.sketch) {
      sketch.onUp();
      void finishDragQueue();
    }
  },
  onPick() {},
  onCursor() {},
});

vp.setTriadCanvas($<HTMLCanvasElement>("#triad-canvas"));

const sketch = new SketchController(vp, {
  async addEntity(kind, pts, extra) {
    const res = await Solid.addEntity({
      kind,
      pts,
      radius: extra?.radius ?? 0,
      rx: extra?.rx ?? 0,
      ry: extra?.ry ?? 0,
      rotation: extra?.rotation ?? 0,
      sides: 0,
      inscribed: false,
      construction: extra?.construction ?? false,
    });
    apply(res);
  },
  async addRectangle(a, b) {
    apply(await Solid.addRectangle(a, b));
  },
  async addSlot(a, b, width) {
    apply(await Solid.addSlot(a, b, width));
  },
  async addPolygon(center, radius, sides, inscribed) {
    apply(await Solid.addPolygon(center, radius, sides, inscribed));
  },
  async addDimension(kind, refs, a, b, value, dir, pos) {
    const input: DimensionInput = { kind, refs, a, b, value, dir, pos };
    apply(await Solid.addDimension(input));
  },
  async dragPoint(entity, point, pos) {
    await enqueueDragPoint(entity, point, pos);
  },
  askNumber,
});

async function enqueueDragPoint(entity: string, point: number, pos: { x: number; y: number }) {
  dragQueued = { entity, point, pos };
  if (dragInFlight) return;
  dragInFlight = true;
  try {
    if (!dragStarted) {
      dragStarted = true;
      await Solid.beginSketchDrag();
    }
    while (dragQueued) {
      const next = dragQueued;
      dragQueued = null;
      try {
        const res = await Solid.dragPoint(next.entity, next.point, next.pos);
        apply(res);
      } catch (err) {
        showToast(err, true);
      }
    }
  } finally {
    dragInFlight = false;
  }
}

async function finishDragQueue() {
  if (!dragStarted && !dragInFlight) return;
  while (dragInFlight) {
    await new Promise((r) => setTimeout(r, 10));
  }
  if (dragStarted) {
    dragStarted = false;
    apply(await Solid.endSketchDrag(true));
  }
}

function syncSketchSelection() {
  selection = sketch.selection.map((id) => ({
    kind: "sketchEntity",
    id,
    label: id,
    sketchId: snap?.sketch?.id,
    entityId: id,
  }));
}

async function boot() {
  bindChrome();
  window.addEventListener("keydown", onKey);
  snap = await Solid.state();
  cachedBodies = snap.bodies ?? [];
  lastBodyRev = snap.bodyRev || 1;
  render();
  events.command.on((cmd) => runCommand(cmd));
  events.documentChanged.on(async (rev) => {
    if (snap && rev <= snap.revision) return;
    apply(await Solid.stateFor(lastBodyRev));
  });
  if (snap.sketches.length === 0) {
    toast($("#toast"), "选择基准面并新建草图，然后拉伸生成实体", false);
  }
}

function sameEdge(a: EdgeRef, b: EdgeRef): boolean {
  const eq = (p: { x: number; y: number; z: number }, q: { x: number; y: number; z: number }) =>
    Math.abs(p.x - q.x) < 1e-3 && Math.abs(p.y - q.y) < 1e-3 && Math.abs(p.z - q.z) < 1e-3;
  return (eq(a.a, b.a) && eq(a.b, b.b)) || (eq(a.a, b.b) && eq(a.b, b.a));
}

function sameFace(
  a: { point: { x: number; y: number; z: number }; normal: { x: number; y: number; z: number } },
  b: { point: { x: number; y: number; z: number }; normal: { x: number; y: number; z: number } },
): boolean {
  const dot = a.normal.x * b.normal.x + a.normal.y * b.normal.y + a.normal.z * b.normal.z;
  if (dot < 0.999) return false;
  const off =
    (b.point.x - a.point.x) * a.normal.x +
    (b.point.y - a.point.y) * a.normal.y +
    (b.point.z - a.point.z) * a.normal.z;
  return Math.abs(off) < 0.5;
}

function apply(next: Snapshot) {
  const wasSketch = snap?.sketch?.id ?? null;
  if (next.bodiesOmitted) {
    next.bodies = cachedBodies;
  } else {
    cachedBodies = next.bodies ?? [];
    lastBodyRev = next.bodyRev || lastBodyRev;
  }
  snap = next;
  if (!wasSketch && next.sketch) {
    tab = "sketch";
  } else if (wasSketch && !next.sketch && tab === "sketch") {
    tab = "features";
  }
  render();
  if (next.message) showToast(next.message, next.warnings.length > 0);
}

function showToast(err: unknown, warn = true) {
  const text = err instanceof Error ? err.message : String(err);
  toast($("#toast"), text, warn);
}

function bindChrome() {
  $("#titlebar").addEventListener("dblclick", () => void 0);
  $("#tb-undo").addEventListener("click", () => void runCommand("undo"));
  $("#tb-redo").addEventListener("click", () => void runCommand("redo"));
  $("#tb-save").addEventListener("click", () => void runCommand("save"));

  $("#tabs").addEventListener("click", (e) => {
    const b = (e.target as HTMLElement).closest<HTMLElement>("[data-tab]");
    if (!b) return;
    tab = b.dataset.tab as Tab;
    render();
  });

  $("#commands").addEventListener("click", (e) => {
    const b = (e.target as HTMLElement).closest<HTMLElement>("[data-command]");
    if (!b || (b as HTMLButtonElement).disabled) return;
    void runCommand(b.dataset.command!);
  });

  for (const b of document.querySelectorAll<HTMLElement>(".vtool")) {
    b.addEventListener("click", () => void runCommand(b.dataset.command!));
  }

  $("#tree-filter").addEventListener("input", (e) => {
    renderTreePanel((e.target as HTMLInputElement).value);
  });

  document.querySelectorAll<HTMLElement>(".mtab").forEach((b) => {
    b.addEventListener("click", () => {
      managerPanel = b.dataset.panel as "tree" | "props";
      setManagerPanel();
    });
  });
}

function setManagerPanel() {
  document.querySelectorAll<HTMLElement>(".mtab").forEach((b) => {
    b.classList.toggle("active", b.dataset.panel === managerPanel);
  });
  $("#panel-tree").hidden = managerPanel !== "tree";
  $("#panel-props").hidden = managerPanel !== "props";
}

function applyStandardView(name: StandardViewName) {
  const labelMap: Record<StandardViewName, string> = {
    front: "前视",
    back: "后视",
    left: "左视",
    right: "右视",
    top: "上视",
    bottom: "下视",
    iso: "等轴测",
    dimetric: "二等轴测",
    trimetric: "三等轴测",
    normalTo: "正视于",
  };
  const viewEl = $("#view-name");
  const ex = vp as unknown as { setStandardViewEx?: (n: StandardViewName) => void };
  if (typeof ex.setStandardViewEx === "function") {
    ex.setStandardViewEx(name);
    viewEl.textContent = labelMap[name];
    return;
  }
  switch (name) {
    case "front":
    case "top":
    case "right":
    case "iso":
      vp.setStandardView(name);
      break;
    case "back":
      vp.viewToPlane(new THREE.Vector3(0, 0, -1));
      break;
    case "left":
      vp.viewToPlane(new THREE.Vector3(-1, 0, 0));
      break;
    case "bottom":
      vp.viewToPlane(new THREE.Vector3(0, -1, 0));
      break;
    case "normalTo":
      if (snap?.sketch) {
        const x = snap.sketch.plane.xdir;
        const y = snap.sketch.plane.ydir;
        const vx = new THREE.Vector3(x.x, x.y, x.z);
        const vy = new THREE.Vector3(y.x, y.y, y.z);
        vp.viewToPlane(vx.cross(vy).normalize());
      } else if (selectedFace) {
        vp.viewToPlane(new THREE.Vector3(selectedFace.normal.x, selectedFace.normal.y, selectedFace.normal.z));
      } else {
        vp.setStandardView("front");
      }
      break;
    default:
      vp.setStandardView("iso");
      break;
  }
  viewEl.textContent = labelMap[name];
}

async function runCommand(id: string) {
  if (!snap && id !== "refresh") return;
  try {
    switch (id) {
      case "new":
        if (!(await Solid.confirmDiscard())) return;
        draft = null;
        editFeatureId = "";
        selectedEdges = [];
        selectedFace = null;
        selection = [];
        apply(await Solid.new());
        vp.fit();
        break;
      case "open":
        if (!(await Solid.confirmDiscard())) return;
        draft = null;
        editFeatureId = "";
        selectedEdges = [];
        selectedFace = null;
        selection = [];
        apply(await Solid.open());
        vp.fit();
        break;
      case "save":
        await Solid.save();
        apply(await Solid.stateFor(lastBodyRev));
        break;
      case "saveAs":
        await Solid.saveAs();
        apply(await Solid.stateFor(lastBodyRev));
        break;
      case "exportStl":
        await Solid.exportSTL();
        apply(await Solid.stateFor(lastBodyRev));
        break;
      case "exportStep":
        await Solid.exportFile("step");
        apply(await Solid.stateFor(lastBodyRev));
        break;
      case "export3mf":
        await Solid.exportFile("3mf");
        apply(await Solid.stateFor(lastBodyRev));
        break;
      case "exportObj":
        await Solid.exportFile("obj");
        apply(await Solid.stateFor(lastBodyRev));
        break;
      case "exportDxf":
        await Solid.exportSketchDXF(snap?.sketch?.id ?? selectedNode);
        apply(await Solid.stateFor(lastBodyRev));
        break;
      case "undo":
        apply(await Solid.undo());
        break;
      case "redo":
        apply(await Solid.redo());
        break;
      case "rebuild":
        apply(await Solid.rebuildAll());
        break;
      case "refresh":
        apply(await Solid.stateFor(0));
        break;
      case "sketch:Front":
      case "sketch:Top":
      case "sketch:Right":
        apply(await Solid.beginSketch(id.split(":")[1]!));
        activeTool = "select";
        draft = null;
        editFeatureId = "";
        break;
      case "sketch:new": {
        if (selectedNode.startsWith("plane:")) {
          apply(await Solid.beginSketch(selectedNode.split(":")[1]!));
        } else if (selectedFace) {
          apply(await Solid.beginSketchOnFace(selectedFace.point, selectedFace.normal));
        } else {
          showToast("请先选择基准面或实体的平面，再单击“草图绘制”", true);
          return;
        }
        activeTool = "select";
        draft = null;
        editFeatureId = "";
        break;
      }
      case "sketch:finish":
        await finishDragQueue();
        apply(await Solid.finishSketch());
        activeTool = "select";
        break;
      case "sketch:cancel":
        await finishDragQueue();
        apply(await Solid.cancelSketch());
        activeTool = "select";
        break;
      case "sketch:select":
      case "sketch:line":
      case "sketch:centerline":
      case "sketch:circle":
      case "sketch:arc":
      case "sketch:rect":
      case "sketch:slot":
      case "sketch:polygon":
      case "sketch:ellipse":
      case "sketch:spline":
      case "sketch:point":
      case "sketch:dimension": {
        if (!snap?.sketch) {
          showToast("请先开始或编辑草图", true);
          return;
        }
        activeTool = id.split(":")[1] as Tool;
        sketch.setTool(activeTool);
        render();
        break;
      }
      case "sketch:construction": {
        if (!snap?.sketch || sketch.selection.length === 0) {
          showToast("请先选择要切换构造线的草图实体", true);
          return;
        }
        apply(await Solid.toggleConstruction(sketch.selection));
        break;
      }
      case "feature:extrude":
      case "feature:extrudeCut":
      case "feature:revolve":
      case "feature:revolveCut":
      case "feature:sweep":
      case "feature:loft":
      case "feature:hole":
      case "feature:pattern": {
        const rawKind = id.split(":")[1]!;
        const isCut = rawKind === "extrudeCut" || rawKind === "revolveCut";
        const kind = rawKind === "extrudeCut" ? "extrude" : rawKind === "revolveCut" ? "revolve" : rawKind;
        if (snap?.sketch) {
          await finishDragQueue();
          apply(await Solid.finishSketch());
        }
        if (!snap || snap.sketches.length === 0) {
          showToast("还没有草图，无法创建特征", true);
          return;
        }
        if ((kind === "sweep" || kind === "loft") && snap.sketches.length < 2) {
          showToast(kind === "sweep" ? "扫描需要轮廓草图和一个路径草图" : "放样至少需要两个轮廓草图", true);
          return;
        }
        if (kind === "pattern" && snap.features.length === 0) {
          showToast("还没有特征，无法阵列", true);
          return;
        }
        editFeatureId = "";
        draft = defaultDraft(kind, null, snap);
        if (isCut) draft.op = "cut";
        managerPanel = "props";
        render();
        break;
      }
      case "feature:mirror":
      case "feature:shell":
      case "feature:scale":
      case "feature:fillet":
      case "feature:chamfer":
      case "feature:circular": {
        if (!snap || !snap.bodies.length) {
          showToast("还没有实体，无法创建该特征", true);
          return;
        }
        if (id === "feature:circular" && snap.features.length === 0) {
          showToast("还没有特征，无法圆周阵列", true);
          return;
        }
        const kind = id === "feature:circular" ? "circularPattern" : id.split(":")[1]!;
        editFeatureId = "";
        draft = defaultDraft(kind, null, snap);
        if (kind === "shell" && selectedFace) {
          draft.faces = [{ point: selectedFace.point, normal: selectedFace.normal }];
        }
        if ((kind === "fillet" || kind === "chamfer") && selectedEdges.length > 0) {
          draft.edges = [...selectedEdges];
        }
        managerPanel = "props";
        render();
        break;
      }
      case "evaluate:mass": {
        if (!snap || !snap.bodies.length) {
          showToast("没有实体可测量", true);
          return;
        }
        const mass = await Solid.massProperties(7850);
        const tris = snap.bodies.reduce((a, b) => a + b.triangles, 0);
        showToast(
          `体积 ${mass.volume.toFixed(2)} mm³ · 表面积 ${mass.area.toFixed(2)} mm² · 质量 ${mass.mass.toFixed(4)} kg · 重心 (${mass.centerOfMass.x.toFixed(1)}, ${mass.centerOfMass.y.toFixed(1)}, ${mass.centerOfMass.z.toFixed(1)}) · ${tris} 面片`,
          false,
        );
        break;
      }
      case "evaluate:measure": {
        const refs: MeasureRef[] = [];
        for (const e of selectedEdges.slice(0, 2)) {
          refs.push({ kind: "edge", edge: e });
        }
        if (refs.length === 0 && selectedFace) {
          refs.push({ kind: "face", face: { point: selectedFace.point, normal: selectedFace.normal } });
        }
        if (refs.length === 0) {
          showToast("请在视图中选择点、边线或面进行测量", true);
          return;
        }
        const res = await Solid.measure(refs);
        showToast(res.label, false);
        break;
      }
      case "view:iso":
      case "view:front":
      case "view:back":
      case "view:left":
      case "view:right":
      case "view:top":
      case "view:bottom":
      case "view:dimetric":
      case "view:trimetric":
      case "view:normalTo":
        applyStandardView(id.split(":")[1] as StandardViewName);
        break;
      case "view:fit":
        vp.fit();
        break;
      case "style:shadedEdges":
      case "style:shaded":
      case "style:hlv":
      case "style:hidden":
      case "style:wire":
        vp.setDisplayStyle(id.split(":")[1] as DisplayStyle);
        break;
      default:
        break;
    }
  } catch (err) {
    showToast(err, true);
    snap = await Solid.stateFor(lastBodyRev);
    if (snap.bodiesOmitted) snap.bodies = cachedBodies;
    render();
  }
}

function isEditableElement(target: EventTarget | null): boolean {
  const el = target as HTMLElement | null;
  if (!el) return false;
  const tag = el.tagName;
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || el.isContentEditable;
}

function onKey(e: KeyboardEvent) {
  if (!snap) return;
  if (isEditableElement(e.target)) return;
  const mod = e.ctrlKey || e.metaKey;
  const key = e.key.toLowerCase();

  if (mod && key === "z") {
    e.preventDefault();
    void runCommand(e.shiftKey ? "redo" : "undo");
    return;
  }
  if (mod && key === "y") {
    e.preventDefault();
    void runCommand("redo");
    return;
  }
  if (mod && key === "b") {
    e.preventDefault();
    void runCommand("rebuild");
    return;
  }
  if (mod && e.altKey && key === "f") {
    e.preventDefault();
    void runCommand("feature:fillet");
    return;
  }
  if (mod && e.altKey && key === "c") {
    e.preventDefault();
    void runCommand("feature:chamfer");
    return;
  }
  if (mod && e.altKey && key === "r") {
    e.preventDefault();
    void runCommand("feature:circular");
    return;
  }
  if (mod && key === "s") {
    e.preventDefault();
    void runCommand(e.shiftKey ? "saveAs" : "save");
    return;
  }
  if (mod && !e.shiftKey && !e.altKey) {
    const viewKeys: Record<string, string> = {
      "1": "view:front",
      "2": "view:back",
      "3": "view:left",
      "4": "view:right",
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

  if (e.key === "Escape") {
    if (draft) {
      draft = null;
      editFeatureId = "";
      managerPanel = snap.sketch ? "props" : "tree";
      render();
    } else if (snap.sketch) {
      if (activeTool !== "select") {
        activeTool = "select";
        sketch.setTool("select");
        render();
      } else {
        sketch.clearPending();
        sketch.selection = [];
        sketch.selectedPoints = [];
        selection = [];
        renderProps();
      }
    } else {
      selectedEdges = [];
      selectedFace = null;
      selection = [];
      vp.highlight.visible = false;
      vp.setEdgeOverlay([], null);
      $("#stat-message").textContent = "";
    }
    return;
  }

  if (e.key === "Enter" && draft) {
    // Enter confirms a feature's property manager, never exits sketch editing.
    void commitFeature();
    return;
  }

  if (e.key === "Delete" || e.key === "Backspace") {
    if (snap.sketch && sketch.selection.length > 0) {
      e.preventDefault();
      const ids = [...sketch.selection];
      sketch.selection = [];
      sketch.selectedPoints = [];
      selection = [];
      void Solid.deleteEntities(ids).then(apply).catch((err) => showToast(err, true));
    } else if (!snap.sketch && selectedNode) {
      if (selectedNode.startsWith("sketch:")) {
        const id = selectedNode.split(":")[1]!;
        selectedNode = "";
        void Solid.deleteSketch(id).then(apply).catch((err) => showToast(err, true));
      } else if (selectedNode && !selectedNode.startsWith("plane:") && selectedNode !== "part") {
        const id = selectedNode;
        selectedNode = "";
        void Solid.deleteFeature(id).then(apply).catch((err) => showToast(err, true));
      }
    }
    return;
  }

  if (key === "f") {
    vp.fit();
    return;
  }

  if (!snap.sketch) return;
  const map: Record<string, string> = {
    l: "sketch:line",
    c: "sketch:circle",
    a: "sketch:arc",
    r: "sketch:rect",
    d: "sketch:dimension",
  };
  const cmd = map[key];
  if (cmd) void runCommand(cmd);
}

function render() {
  if (!snap) return;
  $("#doc-name").textContent = snap.title || "零件1";
  $("#doc-dirty").hidden = !snap.dirty;

  const cmdRoot = $("#commands");
  const tabsRoot = $("#tabs");
  cmdRoot.replaceChildren();
  tabsRoot.replaceChildren();
  renderCommandBar(cmdRoot, tabsRoot, {
    snapshot: snap,
    tab,
    selected: selectedNode,
    filter: $<HTMLInputElement>("#tree-filter").value,
    sketchTools: !!snap.sketch,
    activeTool,
    propertyPanel: draft ? draft.kind : "",
  });

  renderTreePanel($<HTMLInputElement>("#tree-filter").value);
  renderStatusBar();
  renderProps();

  vp.setSnapshot(snap);
  vp.setEdgeOverlay(selectedEdges, null);
  vp.setSketchMode(snap.sketch ?? null);
  renderLabels();
  $("#sketch-hud").hidden = !snap.sketch;
  if (snap.sketch) renderSketchTools();
  $("#stat-platform").textContent = snap.platform;
}

function renderTreePanel(filter: string) {
  if (!snap) return;
  renderTree(
    $("#tree"),
    {
      snapshot: snap,
      tab,
      selected: selectedNode,
      filter,
      sketchTools: !!snap.sketch,
      activeTool,
      propertyPanel: "",
    },
    {
      select(id, kind) {
        selectedNode = kind === "plane" ? `plane:${id}` : id;
        renderTreePanel(filter);
      },
      editSketch(id) {
        void Solid.editSketch(id)
          .then((s) => {
            selectedNode = id;
            managerPanel = "props";
            apply(s);
          })
          .catch((err) => showToast(err, true));
      },
      beginSketch(plane) {
        void runCommand(`sketch:${plane}`);
      },
      deleteNode(id, kind) {
        if (kind === "sketch") {
          void Solid.deleteSketch(id).then(apply).catch((err) => showToast(err, true));
        } else {
          void Solid.deleteFeature(id).then(apply).catch((err) => showToast(err, true));
        }
      },
      toggleSuppress(id) {
        void Solid.toggleSuppress(id).then(apply).catch((err) => showToast(err, true));
      },
    },
  );
}

function renderStatusBar() {
  if (!snap) return;
  renderStatus(
    [
      $("#stat-mode"),
      $("#stat-sketch"),
      $("#stat-unit"),
      $("#stat-message"),
      $("#stat-volume"),
      $("#stat-platform"),
    ],
    snap,
  );
}

function renderProps() {
  if (!snap) return;
  const panel = $("#panel-props");
  if (snap.sketch) {
    managerPanel = managerPanel === "tree" && !draft ? "props" : managerPanel;
    setManagerPanel();
    renderSketchPanel(panel, snap, snap.sketch, {
      selectRelation() {},
      deleteRelation(id) {
        void Solid.deleteConstraint(id).then(apply).catch((err) => showToast(err, true));
      },
      editDimension(id, value) {
        void Solid.updateDimension(id, value).then(apply).catch((err) => showToast(err, true));
      },
      relation(kind) {
        applyRelation(kind);
      },
      finish() {
        void runCommand("sketch:finish");
      },
      cancel() {
        void runCommand("sketch:cancel");
      },
      setTool(t) {
        activeTool = t as Tool;
        sketch.setTool(activeTool);
        render();
      },
    });
    return;
  }
  if (draft) {
    managerPanel = "props";
    setManagerPanel();
    renderFeaturePanel(panel, snap, draft, {
      update(patch) {
        draft = { ...draft!, ...patch };
        renderProps();
      },
      ok() {
        void commitFeature();
      },
      cancel() {
        draft = null;
        editFeatureId = "";
        managerPanel = "tree";
        render();
      },
      pickSource() {},
    });
    return;
  }
  panel.replaceChildren();
  const hint = document.createElement("div");
  hint.className = "property";
  hint.innerHTML = `<div class="pm-note">属性管理器没有活动命令。</div>
    <div class="pm-note">常用流程：选择基准面 → 草图绘制 → 画闭合轮廓 → 完成草图 → 拉伸凸台/基体。</div>
    <div class="pm-note">快捷键：L 直线 · C 圆 · R 矩形 · D 智能尺寸 · F 适合窗口 · Delete 删除 · Esc 取消 · Ctrl+Z/Y 撤销/重做。</div>`;
  panel.appendChild(hint);
  managerPanel = "tree";
  setManagerPanel();
}

function applyRelation(kind: string) {
  const selected = sketch.selection;
  const pts = sketch.selectedPoints;
  if (selected.length === 0 && pts.length === 0) {
    showToast("先在视图中选择草图实体或端点", true);
    return;
  }
  const rel: RelationInput = {
    kind,
    refs: selected,
    a: pts[0] ?? { entity: selected[0] ?? "", point: kind === "coincident" ? 1 : 0 },
    b: pts[1] ?? (selected[1] ? { entity: selected[1], point: 0 } : { entity: "", point: 0 }),
    points: pts,
  };
  Solid.addRelation(rel)
    .then((s) => {
      apply(s);
      sketch.selection = [];
      sketch.selectedPoints = [];
      selection = [];
    })
    .catch((err) => showToast(err, true));
}

function draftToFeatureInput(d: FeatureDraft): FeatureInput {
  return {
    kind: d.kind,
    sketchId: d.sketchId,
    op: d.op,
    depth: d.depth,
    reverse: d.reverse,
    midplane: d.midplane,
    both: d.both,
    through: d.through,
    angle: d.angle,
    axis: d.axis,
    diameter: d.diameter,
    counterbore: d.counterbore,
    counterboreDepth: d.counterboreDepth,
    countersink: d.countersink,
    countersinkAngle: d.countersinkAngle,
    sourceFeature: d.sourceFeature,
    count: d.count,
    spacing: d.spacing,
    distance: d.distance,
    radius: d.radius,
    edges: d.edges,
    draft: d.draft,
    thickness: d.thickness,
    faces: d.faces,
    pathSketchId: d.pathSketchId,
    secondSketchId: d.secondSketchId,
    mirrorPlane: d.mirrorPlane,
    merge: d.merge,
    scaleFactor: d.scaleFactor,
  };
}

export async function openEditFeature(featureId: string) {
  if (!snap) return;
  try {
    const params = await Solid.getFeature(featureId);
    editFeatureId = featureId;
    draft = {
      ...defaultDraft(params.kind, null, snap),
      ...params,
      op: (params.op === "cut" ? "cut" : "boss") as "boss" | "cut",
      axis: (params.axis === "x" || params.axis === "y" || params.axis === "z" ? params.axis : "z") as "x" | "y" | "z",
      mirrorPlane: (params.mirrorPlane === "Top" || params.mirrorPlane === "Right" ? params.mirrorPlane : "Front") as
        | "Front"
        | "Top"
        | "Right",
    };
    managerPanel = "props";
    render();
  } catch (err) {
    showToast(err, true);
  }
}

async function commitFeature() {
  if (!draft) return;
  const input = draftToFeatureInput(draft);
  try {
    const next = editFeatureId
      ? await Solid.updateFeature(editFeatureId, input)
      : await Solid.addFeature(input);
    draft = null;
    editFeatureId = "";
    selectedEdges = [];
    vp.setEdgeOverlay([], null);
    managerPanel = "tree";
    selectedNode = "";
    selection = [];
    apply(next);
    if (next.features.some((f) => f.error)) {
      showToast("特征重建失败，详见特征树", true);
    }
  } catch (err) {
    showToast(err, true);
    if ($("#panel-props")) showError($("#panel-props"), err instanceof Error ? err.message : String(err));
  }
}

function renderSketchTools() {
  const root = $("#sketch-tools");
  root.replaceChildren();
  const tools: [string, string, string][] = [
    ["select", "选择", "↖"],
    ["line", "直线", "L"],
    ["centerline", "中心线", "—"],
    ["circle", "圆", "C"],
    ["arc", "圆弧", "A"],
    ["rect", "矩形", "R"],
    ["slot", "直槽", "⌾"],
    ["polygon", "多边形", "⬡"],
    ["ellipse", "椭圆", "◯"],
    ["spline", "样条", "∿"],
    ["point", "点", "·"],
    ["dimension", "智能尺寸", "D"],
  ];
  for (const [tool, label, glyph] of tools) {
    const b = document.createElement("button");
    b.className = `stool ${activeTool === tool ? "active" : ""}`;
    b.textContent = `${glyph} ${label}`;
    b.addEventListener("click", () => {
      activeTool = tool as Tool;
      sketch.setTool(activeTool);
      render();
    });
    root.appendChild(b);
  }
}

function updateCursorReadout(ev: CanvasEvent) {
  const box = $("#cursor-readout");
  if (!ev.sketch) {
    box.textContent = "";
    return;
  }
  const p = ev.sketch;
  const hint = sketch.snapLabel();
  box.textContent = `${p.x.toFixed(1)}, ${p.y.toFixed(1)} mm${hint ? ` · ${hint}` : ""}`;
}

function renderLabels() {
  const sk = snap?.sketch ?? null;
  if (!sk) {
    vp.setLabels([]);
    return;
  }
  const labels: { text: string; pos: THREE.Vector3; cls: string; id?: string }[] = [];
  for (const c of constraintsOf(sk)) {
    if (!["distance", "diameter", "radius", "angle"].includes(c.kind)) continue;
    const anchor = dimensionAnchor(sk, c);
    if (!anchor) continue;
    const hasCustomPos = c.pos != null && (c.pos.x !== 0 || c.pos.y !== 0);
    const pos = vp.toWorld(sk, hasCustomPos ? c.pos! : anchor);
    labels.push({ text: dimensionText(c), pos, cls: "dim", id: c.id });
  }
  vp.setLabels(labels);
}

boot().catch((err) => {
  document.body.insertAdjacentHTML(
    "beforeend",
    `<pre style="position:fixed;bottom:0;left:0;right:0;background:#fff;color:#a00;z-index:99;margin:0;padding:8px">${escapeHTML(String(err))}</pre>`,
  );
});
