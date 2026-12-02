import { Solid, events, type Snapshot, type SketchView, type FeatureInput, type DimensionInput, type RelationInput, type Vec2, type EdgeRef } from "./mygo";
import { Viewport, type CanvasEvent, type DisplayStyle, type PickResult } from "./viewport";
import { SketchController, type SketchHost, type Tool, dimensionAnchor, dimensionText } from "./sketch";
import { constraintsOf, entitiesOf } from "./doc";
import {
  COMMANDS, TAB_LABELS, askNumber, defaultDraft, escapeHTML, renderCommandBar, renderFeaturePanel,
  renderSketchPanel, renderStatus, renderTree, showError, toast,
  type FeatureDraft, type Tab,
} from "./ui";

let snap: Snapshot;
let tab: Tab = "features";
let selectedNode = "";
let activeTool: Tool = "select";
let draft: FeatureDraft | null = null;
let selectedFace: PickResult | null = null;
let selectedEdges: EdgeRef[] = [];
let managerPanel: "tree" | "props" = "tree";
let hoverTimer: number | null = null;

const $ = <T extends HTMLElement = HTMLElement>(sel: string) => document.querySelector<T>(sel)!;

function fatal(msg: string) {
  const el = document.createElement("pre");
  el.style.cssText = "position:fixed;left:0;right:0;bottom:0;z-index:99;margin:0;padding:10px;background:#fff3f3;color:#a00;font-size:12px;white-space:pre-wrap";
  el.textContent = `openSolid 前端错误：
${msg}`;
  document.body.appendChild(el);
}
window.addEventListener("error", (e) => fatal(e.message));
window.addEventListener("unhandledrejection", (e) => fatal(String(e.reason)));

const canvas = $<HTMLCanvasElement>("#canvas");
const overlay = $("#overlay");

const vp = new Viewport(canvas, overlay, {
  onCanvasDown(ev: CanvasEvent) {
    if (snap.sketch) {
      sketch.onDown(ev, snap.sketch);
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
      $("#stat-message").textContent = selectedEdges.length ? `已选择 ${selectedEdges.length} 条边线` : "";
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
    } else {
      vp.highlight.visible = false;
    }
    if (hit && draft && draft.kind === "shell") {
      // Shell's property manager takes faces straight from the viewport,
      // as SolidWorks does; Shift/Ctrl adds a second removed face.
      const ref = { point: hit.point, normal: hit.normal };
      const dup = draft.faces.some((f) => sameFace(f, ref));
      const faces = dup ? draft.faces : (ev.shift || ev.ctrl) ? [...draft.faces, ref] : [ref];
      draft = { ...draft, faces };
      renderProps();
    }
  },
  onCanvasMove(ev: CanvasEvent) {
    if (snap.sketch) {
      sketch.onMove(ev, snap.sketch);
      updateCursorReadout(ev);
      return;
    }
    if (hoverTimer !== null) return;
    hoverTimer = window.setTimeout(() => {
      hoverTimer = null;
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
    if (snap.sketch) sketch.onUp();
  },
  onPick() {},
  onCursor() {},
});

vp.setTriadCanvas($<HTMLCanvasElement>("#triad-canvas"));

const sketch = new SketchController(vp, {
  async addEntity(kind, pts, extra) {
    const res = await Solid.addEntity({
      kind, pts,
      radius: extra?.radius ?? 0,
      rx: extra?.rx ?? 0, ry: extra?.ry ?? 0, rotation: extra?.rotation ?? 0,
      sides: 0, inscribed: false, construction: extra?.construction ?? false,
    });
    apply(res);
  },
  async addRectangle(a, b) { apply(await Solid.addRectangle(a, b)); },
  async addSlot(a, b, width) { apply(await Solid.addSlot(a, b, width)); },
  async addPolygon(center, radius, sides, inscribed) { apply(await Solid.addPolygon(center, radius, sides, inscribed)); },
  async addDimension(kind, refs, a, b, value, dir, pos) {
    const input: DimensionInput = { kind, refs, a, b, value, dir, pos };
    apply(await Solid.addDimension(input));
  },
  async dragPoint(entity, point, pos) {
    try {
      apply(await Solid.dragPoint(entity, point, pos));
    } catch (err) {
      showToast(err, true);
    }
  },
  askNumber,
});

async function boot() {
  snap = await Solid.state();
  render();
  events.command.on((cmd) => runCommand(cmd));
  events.documentChanged.on(async () => {
    snap = await Solid.state();
    render();
  });
  bindChrome();
  window.addEventListener("keydown", onKey);
  if (snap.sketches.length === 0) {
    toast($("#toast"), "选择基准面并新建草图，然后拉伸生成实体", false);
  }
}

function sameEdge(a: EdgeRef, b: EdgeRef): boolean {
  const eq = (p: { x: number; y: number; z: number }, q: { x: number; y: number; z: number }) =>
    Math.abs(p.x - q.x) < 1e-3 && Math.abs(p.y - q.y) < 1e-3 && Math.abs(p.z - q.z) < 1e-3;
  return (eq(a.a, b.a) && eq(a.b, b.b)) || (eq(a.a, b.b) && eq(a.b, b.a));
}

function sameFace(a: { point: { x: number; y: number; z: number }; normal: { x: number; y: number; z: number } },
  b: { point: { x: number; y: number; z: number }; normal: { x: number; y: number; z: number } }): boolean {
  const dot = a.normal.x * b.normal.x + a.normal.y * b.normal.y + a.normal.z * b.normal.z;
  if (dot < 0.999) return false;
  const off = (b.point.x - a.point.x) * a.normal.x + (b.point.y - a.point.y) * a.normal.y + (b.point.z - a.point.z) * a.normal.z;
  return Math.abs(off) < 0.5;
}

function apply(next: Snapshot) {
  const wasSketch = snap?.sketch?.id ?? null;
  snap = next;
  if (wasSketch && !next.sketch) {
    // Leaving a sketch returns to the isometric view, as SolidWorks does.
    vp.setStandardView("iso");
    $("#view-name").textContent = "等轴测";
    vp.fit();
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
  $("#tb-undo").addEventListener("click", () => runCommand("undo"));
  $("#tb-redo").addEventListener("click", () => runCommand("redo"));
  $("#tb-save").addEventListener("click", () => runCommand("save"));

  $("#tabs").addEventListener("click", (e) => {
    const b = (e.target as HTMLElement).closest<HTMLElement>("[data-tab]");
    if (!b) return;
    tab = b.dataset.tab as Tab;
    render();
  });

  $("#commands").addEventListener("click", (e) => {
    const b = (e.target as HTMLElement).closest<HTMLElement>("[data-command]");
    if (!b || (b as HTMLButtonElement).disabled) return;
    runCommand(b.dataset.command!);
  });

  for (const b of document.querySelectorAll<HTMLElement>(".vtool")) {
    b.addEventListener("click", () => runCommand(b.dataset.command!));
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

async function runCommand(id: string) {
  try {
    switch (id) {
      case "new":
        apply(await Solid.new());
        break;
      case "open":
        apply(await Solid.open());
        break;
      case "save":
        await Solid.save();
        break;
      case "saveAs":
        await Solid.saveAs();
        break;
      case "exportStl":
        await Solid.exportSTL();
        break;
      case "undo":
        apply(await Solid.undo());
        break;
      case "redo":
        apply(await Solid.redo());
        break;
      case "refresh":
        snap = await Solid.state();
        render();
        break;
      case "sketch:Front":
      case "sketch:Top":
      case "sketch:Right":
        apply(await Solid.beginSketch(id.split(":")[1]!));
        activeTool = "select";
        draft = null;
        break;
      case "sketch:new": {
        if (selectedNode.startsWith("plane:")) {
          apply(await Solid.beginSketch(selectedNode.split(":")[1]!));
        } else if (selectedFace) {
          apply(await Solid.beginSketchOnFace(selectedFace.point, selectedFace.normal));
        } else {
          showToast("请先选择基准面或实体的平面，再单击“草图绘制”", true);
        }
        activeTool = "select";
        draft = null;
        break;
      }
      case "sketch:finish":
        apply(await Solid.finishSketch());
        break;
      case "sketch:cancel":
        apply(await Solid.cancelSketch());
        break;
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
        if (!snap.sketch) {
          showToast("请先开始或编辑草图", true);
          return;
        }
        activeTool = id.split(":")[1] as Tool;
        sketch.setTool(activeTool);
        render();
        break;
      }
      case "feature:extrude":
      case "feature:revolve":
      case "feature:sweep":
      case "feature:loft":
      case "feature:hole":
      case "feature:pattern": {
        const kind = id.split(":")[1]!;
        if (kind === "extrude" && snap.sketch) {
          // SolidWorks exits the sketch and then asks the extrusion params.
          apply(await Solid.finishSketch());
        }
        if (snap.sketches.length === 0) {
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
        draft = defaultDraft(kind, null, snap);
        managerPanel = "props";
        render();
        break;
      }
      case "feature:mirror":
      case "feature:shell":
      case "feature:scale": {
        if (!snap.bodies.length) {
          showToast("还没有实体，无法创建该特征", true);
          return;
        }
        const kind = id.split(":")[1]!;
        draft = defaultDraft(kind, null, snap);
        if (kind === "shell" && selectedFace) {
          draft.faces = [{ point: selectedFace.point, normal: selectedFace.normal }];
        }
        managerPanel = "props";
        render();
        break;
      }
      case "feature:fillet":
      case "feature:chamfer":
      case "feature:circular": {
        if (!snap.bodies.length) {
          showToast("还没有实体，无法创建该特征", true);
          return;
        }
        if ((id === "feature:fillet" || id === "feature:chamfer") && selectedEdges.length === 0) {
          showToast("请先在视图中单击要处理的边线（Shift/Ctrl 可多选）", true);
          return;
        }
        if (id === "feature:circular" && snap.features.length === 0) {
          showToast("还没有特征，无法圆周阵列", true);
          return;
        }
        const kind = id === "feature:circular" ? "circularPattern" : id.split(":")[1]!;
        draft = defaultDraft(kind, null, snap);
        if (kind === "fillet" || kind === "chamfer") draft.edges = [...selectedEdges];
        managerPanel = "props";
        render();
        break;
      }
      case "evaluate:measure":
      case "evaluate:mass": {
        if (!snap.bodies.length) {
          showToast("没有实体可测量", true);
          return;
        }
        const b = snap.bodies[0]!;
        showToast(`体积 ${b.volume.toFixed(2)} mm³ · 表面积 ${b.area.toFixed(2)} mm² · ${b.triangles} 个三角面`, false);
        break;
      }
      case "view:iso":
        vp.setStandardView("iso");
        $("#view-name").textContent = "等轴测";
        break;
      case "view:front":
        vp.setStandardView("front");
        $("#view-name").textContent = "前视";
        break;
      case "view:top":
        vp.setStandardView("top");
        $("#view-name").textContent = "上视";
        break;
      case "view:right":
        vp.setStandardView("right");
        $("#view-name").textContent = "右视";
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
    snap = await Solid.state();
    render();
  }
}

function onKey(e: KeyboardEvent) {
  if ((e.target as HTMLElement)?.tagName === "INPUT") return;
  const mod = e.ctrlKey || e.metaKey;
  if (mod && e.key.toLowerCase() === "z") {
    e.preventDefault();
    void runCommand(e.shiftKey ? "redo" : "undo");
    return;
  }
  if (mod && e.altKey && e.key.toLowerCase() === "f") {
    e.preventDefault();
    void runCommand("feature:fillet");
    return;
  }
  if (mod && e.altKey && e.key.toLowerCase() === "c") {
    e.preventDefault();
    void runCommand("feature:chamfer");
    return;
  }
  if (mod && e.altKey && e.key.toLowerCase() === "r") {
    e.preventDefault();
    void runCommand("feature:circular");
    return;
  }
  if (mod && e.key.toLowerCase() === "s") {
    e.preventDefault();
    void runCommand("save");
    return;
  }
  if (e.key === "Escape") {
    if (draft) {
      draft = null;
      managerPanel = snap.sketch ? "props" : "tree";
      render();
    } else if (snap.sketch) {
      if (activeTool !== "select") {
        activeTool = "select";
        sketch.setTool("select");
        render();
      } else {
        sketch.clearPending();
      }
    }
    return;
  }
  if (e.key === "Enter" && draft) {
    // Enter confirms a feature's property manager, as SolidWorks does.
    void createFeature();
    return;
  }
  if (e.key === "Enter" && snap.sketch) {
    void runCommand("sketch:finish");
    return;
  }
  if (e.key.toLowerCase() === "f") {
    vp.fit();
    return;
  }
  if (!snap.sketch) return;
  const map: Record<string, string> = { l: "sketch:line", c: "sketch:circle", a: "sketch:arc", r: "sketch:rect", s: "sketch:dimension" };
  const cmd = map[e.key.toLowerCase()];
  if (cmd) void runCommand(cmd);
}

function render() {
  $("#doc-name").textContent = snap.title || "零件1";
  $("#doc-dirty").hidden = !snap.dirty;

  const cmdRoot = $("#commands");
  const tabsRoot = $("#tabs");
  cmdRoot.replaceChildren();
  tabsRoot.replaceChildren();
  renderCommandBar(cmdRoot, tabsRoot, {
    snapshot: snap, tab, selected: selectedNode, filter: $<HTMLInputElement>("#tree-filter").value,
    sketchTools: !!snap.sketch, activeTool, propertyPanel: draft ? draft.kind : "",
  });
  if (snap.sketch) {
    tabsRoot.querySelectorAll<HTMLElement>(".tab").forEach((t) => t.classList.toggle("active", t.dataset.tab === "sketch"));
  }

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
  renderTree($("#tree"), {
    snapshot: snap, tab, selected: selectedNode, filter, sketchTools: !!snap.sketch,
    activeTool, propertyPanel: "",
  }, {
    select(id, kind) {
      selectedNode = kind === "plane" ? `plane:${id}` : id;
      renderTreePanel(filter);
    },
    editSketch(id) {
      void Solid.editSketch(id).then((s) => {
        selectedNode = id;
        managerPanel = "props";
        apply(s);
      }).catch((err) => showToast(err, true));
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
  });
}

function renderStatusBar() {
  renderStatus([
    $("#stat-mode"), $("#stat-sketch"), $("#stat-unit"), $("#stat-message"),
    $("#stat-volume"), $("#stat-platform"),
  ], snap);
}

function renderProps() {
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
      finish() { void runCommand("sketch:finish"); },
      cancel() { void runCommand("sketch:cancel"); },
      setTool(t) { activeTool = t as Tool; sketch.setTool(activeTool); render(); },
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
      ok() { void createFeature(); },
      cancel() {
        draft = null;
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
    <div class="pm-note">快捷键：L 直线 · C 圆 · R 矩形 · S 智能尺寸 · F 适合窗口 · Esc 取消 · Ctrl+Z 撤销。</div>`;
  panel.appendChild(hint);
  // No command runs: the feature manager is what the user manages the part
  // in, as SolidWorks returns to it when a command ends.
  managerPanel = "tree";
  setManagerPanel();
}

function applyRelation(kind: string) {
  const selected = sketch.selection;
  if (selected.length === 0) {
    showToast("先在视图中选择草图实体", true);
    return;
  }
  const rel: RelationInput = {
    kind,
    refs: selected,
    a: { entity: selected[0]!, point: kind === "coincident" ? 1 : 0 },
    b: selected[1] ? { entity: selected[1]!, point: 0 } : { entity: "", point: 0 },
  };
  Solid.addRelation(rel).then((s) => {
    apply(s);
    sketch.selection = [];
  }).catch((err) => showToast(err, true));
}

async function createFeature() {
  if (!draft) return;
  const input: FeatureInput = {
    kind: draft.kind,
    sketchId: draft.sketchId,
    op: draft.op,
    depth: draft.depth,
    reverse: draft.reverse,
    midplane: draft.midplane,
    both: draft.both,
    through: draft.through,
    angle: draft.angle,
    axis: draft.axis,
    diameter: draft.diameter,
    counterbore: draft.counterbore,
    counterboreDepth: draft.counterboreDepth,
    countersink: draft.countersink,
    countersinkAngle: draft.countersinkAngle,
    sourceFeature: draft.sourceFeature,
    count: draft.count,
    spacing: draft.spacing,
    distance: draft.distance,
    radius: draft.radius,
    edges: draft.edges,
    draft: draft.draft,
    thickness: draft.thickness,
    faces: draft.faces,
    pathSketchId: draft.pathSketchId,
    secondSketchId: draft.secondSketchId,
    mirrorPlane: draft.mirrorPlane,
    merge: draft.merge,
    scaleFactor: draft.scaleFactor,
  };
  try {
    const next = await Solid.addFeature(input);
    draft = null;
    selectedEdges = [];
    vp.setEdgeOverlay([], null);
    managerPanel = "tree";
    selectedNode = "";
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
    ["select", "选择", "↖"], ["line", "直线", "L"], ["centerline", "中心线", "—"],
    ["circle", "圆", "C"], ["arc", "圆弧", "A"], ["rect", "矩形", "R"],
    ["slot", "直槽", "⌾"], ["polygon", "多边形", "⬡"], ["ellipse", "椭圆", "◯"],
    ["spline", "样条", "∿"], ["point", "点", "·"], ["dimension", "智能尺寸", "S"],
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
  const sk = snap.sketch;
  if (!sk) {
    vp.setLabels([]);
    return;
  }
  const labels: { text: string; pos: import("three").Vector3; cls: string; id?: string }[] = [];
  for (const c of constraintsOf(sk)) {
    if (!["distance", "diameter", "radius", "angle"].includes(c.kind)) continue;
    const anchor = dimensionAnchor(sk, c);
    if (!anchor) continue;
    const pos = vp.toWorld(sk, c.pos && c.pos.x !== 0 ? c.pos : anchor);
    labels.push({ text: dimensionText(c), pos, cls: "dim", id: c.id });
  }
  vp.setLabels(labels);
}

boot().catch((err) => {
  document.body.insertAdjacentHTML("beforeend", `<pre style="position:fixed;bottom:0;left:0;right:0;background:#fff;color:#a00;z-index:99;margin:0;padding:8px">${escapeHTML(String(err))}</pre>`);
});
