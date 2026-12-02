import type { Snapshot, SketchView, Constraint, FeatureSummary, EdgeRef, FaceRef } from "./mygo";
import { entitiesOf, constraintsOf } from "./doc";

export type Tab = "features" | "sketch" | "evaluate" | "view";

export interface CommandSpec {
  id: string;
  label: string;
  icon: string;
  hint?: string;
  disabled?: boolean;
  reason?: string;
  active?: boolean;
}

const ICONS: Record<string, string> = {
  extrude: "M4 20V8l8-4 8 4v12l-8 4-8-4Z M4 8l8 4 8-4M12 12v12",
  revolve: "M12 3v18 M6 8a9 9 0 0 1 12 0 M6 16a9 9 0 0 0 12 0",
  hole: "M12 4v9 M9 13h6l2 6H7l2-6Z",
  pattern: "M5 5h5v5H5zM14 5h5v5h-5zM5 14h5v5H5zM14 14h5v5h-5z",
  fillet: "M4 20V10a6 6 0 0 1 6-6h10",
  chamfer: "M4 20V12l8-8h8",
  shell: "M5 5h14v14H5zM9 9h6v8H9z",
  sweep: "M5 18a6 6 0 0 1 6-6v-4h4 M15 4l4 4-4 4 M19 8H9",
  loft: "M4 18h6v6H4zM14 2h6v6h-6zM7 18l7-10",
  mirror: "M12 3v18M4 8l6-4v16l-6-4zM20 8l-6-4v16l6-4z",
  scale: "M5 19h4v-4M5 19l6-6M19 5h-4v4M19 5l-6 6",
  sketch: "M4 18 18 4l2 2-14 14H4v-2Z M13 6l5 5",
  line: "M4 20 20 4",
  centerline: "M4 20 20 4 M8 16l-1 1M16 8l1-1",
  circle: "M12 4a8 8 0 1 0 0 16 8 8 0 0 0 0-16Z M12 12h.01",
  arc: "M4 18a10 10 0 0 1 16-8 M20 14v4h-4",
  rect: "M4 6h16v12H4z",
  slot: "M7 8h10a4 4 0 0 1 0 8H7a4 4 0 0 1 0-8Z",
  polygon: "M12 4l7 5-2 9H7L5 9Z",
  ellipse: "M12 7c5 0 9 2 9 5s-4 5-9 5-9-2-9-5 4-5 9-5Z",
  spline: "M4 18c4-10 8 4 12-6 2-5 3 3 4 4",
  point: "M12 5v14M5 12h14",
  dimension: "M4 8v8M20 8v8M4 12h16M8 8l-4 4 4 4M16 8l4 4-4 4",
  trim: "M6 4v10a4 4 0 0 0 8 0V4M14 18h6",
  measure: "M4 17 17 4l3 3L7 20l-3-3Z M9 12l3 3M12 9l3 3",
  mass: "M12 3l8 4v10l-8 4-8-4V7Z",
  style: "M4 12a8 8 0 1 0 16 0 8 8 0 0 0-16 0Z M4 12h16",
  view: "M4 12s3-6 8-6 8 6 8 6-3 6-8 6-8-6-8-6Z M12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6Z",
  done: "M5 12l4 4L19 6",
  cancel: "M6 6l12 12M18 6 6 18",
  ref: "M12 3v18M3 12h18",
  section: "M4 4h16v16H4z M4 12h16",
  logo: "M12 3l8 4v10l-8 4-8-4V7Z",
};

export function icon(name: string): string {
  const path = ICONS[name] ?? ICONS.logo;
  return `<svg viewBox="0 0 24 24" aria-hidden="true"><path d="${path}" /></svg>`;
}

export const COMMANDS: Record<Tab, CommandSpec[]> = {
  features: [
    { id: "feature:extrude", label: "拉伸凸台/基体", icon: "extrude" },
    { id: "feature:revolve", label: "旋转凸台/基体", icon: "revolve" },
    { id: "feature:sweep", label: "扫描凸台/基体", icon: "sweep" },
    { id: "feature:loft", label: "放样凸台/基体", icon: "loft" },
    { id: "feature:hole", label: "异型孔向导", icon: "hole" },
    { id: "feature:pattern", label: "线性阵列", icon: "pattern" },
    { id: "feature:circular", label: "圆周阵列", icon: "revolve" },
    { id: "feature:mirror", label: "镜像", icon: "mirror" },
    { id: "feature:fillet", label: "圆角", icon: "fillet" },
    { id: "feature:chamfer", label: "倒角", icon: "chamfer" },
    { id: "feature:shell", label: "抽壳", icon: "shell" },
    { id: "feature:scale", label: "缩放", icon: "scale" },
    { id: "evaluate:mass", label: "质量属性", icon: "mass" },
  ],
  sketch: [
    { id: "sketch:new", label: "草图绘制", icon: "sketch" },
    { id: "sketch:line", label: "直线", icon: "line", hint: "L" },
    { id: "sketch:centerline", label: "中心线", icon: "centerline" },
    { id: "sketch:circle", label: "圆", icon: "circle", hint: "C" },
    { id: "sketch:arc", label: "圆弧", icon: "arc", hint: "A" },
    { id: "sketch:rect", label: "矩形", icon: "rect", hint: "R" },
    { id: "sketch:slot", label: "直槽口", icon: "slot" },
    { id: "sketch:polygon", label: "多边形", icon: "polygon" },
    { id: "sketch:ellipse", label: "椭圆", icon: "ellipse" },
    { id: "sketch:spline", label: "样条曲线", icon: "spline" },
    { id: "sketch:point", label: "点", icon: "point" },
    { id: "sketch:dimension", label: "智能尺寸", icon: "dimension", hint: "S" },
    { id: "sketch:trim", label: "剪裁实体", icon: "trim", disabled: true, reason: "剪裁尚未移植" },
    { id: "sketch:finish", label: "完成草图", icon: "done" },
    { id: "sketch:cancel", label: "退出草图", icon: "cancel" },
  ],
  evaluate: [
    { id: "evaluate:measure", label: "测量", icon: "measure" },
    { id: "evaluate:mass", label: "质量属性", icon: "mass" },
    { id: "evaluate:check", label: "检查", icon: "done", disabled: true, reason: "尚未实现几何诊断面板" },
    { id: "evaluate:section", label: "剖面视图", icon: "section", disabled: true, reason: "尚未实现剖面视图" },
  ],
  view: [
    { id: "view:iso", label: "等轴测", icon: "view" },
    { id: "view:front", label: "前视", icon: "rect" },
    { id: "view:top", label: "上视", icon: "rect" },
    { id: "view:right", label: "右视", icon: "rect" },
    { id: "view:fit", label: "适合窗口", icon: "view" },
    { id: "style:shadedEdges", label: "带边线上色", icon: "style" },
    { id: "style:shaded", label: "上色", icon: "style" },
    { id: "style:hlv", label: "消除隐藏线", icon: "style" },
    { id: "style:hidden", label: "隐藏线可见", icon: "style" },
    { id: "style:wire", label: "线架图", icon: "style" },
    { id: "view:ref", label: "参考几何体", icon: "ref", disabled: true, reason: "基准面／基准轴创建尚未移植" },
  ],
};

export const TAB_LABELS: Record<Tab, string> = {
  features: "特征",
  sketch: "草图",
  evaluate: "评估",
  view: "视图",
};

export interface UIOptions {
  snapshot: Snapshot;
  tab: Tab;
  selected: string;
  filter: string;
  sketchTools: boolean;
  activeTool: string;
  propertyPanel: string;
}

export function renderCommandBar(root: HTMLElement, tabsRoot: HTMLElement, opts: UIOptions) {
  (["features", "sketch", "evaluate", "view"] as Tab[]).forEach((tab) => {
    const b = document.createElement("button");
    b.className = `tab ${opts.tab === tab ? "active" : ""}`;
    b.textContent = TAB_LABELS[tab];
    b.dataset.tab = tab;
    tabsRoot.appendChild(b);
  });
  const active = opts.snapshot.sketch ? "sketch" : opts.tab;
  for (const cmd of COMMANDS[active]) {
    const b = document.createElement("button");
    b.className = `cmd ${isActiveCommand(cmd, opts) ? "active" : ""}`;
    if (cmd.disabled) b.disabled = true;
    b.dataset.command = cmd.id;
    if (cmd.disabled) b.title = `${cmd.label} — ${cmd.reason ?? "尚未实现"}`;
    else if (cmd.hint) b.title = `${cmd.label} (${cmd.hint})`;
    b.innerHTML = `${icon(cmd.icon)}<span>${cmd.label}</span>`;
    root.appendChild(b);
  }
}

function isActiveCommand(cmd: CommandSpec, opts: UIOptions): boolean {
  if (opts.activeTool && cmd.id === `sketch:${opts.activeTool}`) return true;
  return false;
}

export interface TreeHandlers {
  select(id: string, kind: string): void;
  editSketch(id: string): void;
  beginSketch(plane: string): void;
  deleteNode(id: string, kind: string): void;
  toggleSuppress(id: string): void;
}

export function renderTree(root: HTMLElement, opts: UIOptions, handlers: TreeHandlers) {
  root.replaceChildren();
  const title = opts.snapshot.title || "零件1";
  addNode(root, 0, "logo", title, "", "part", opts.selected === "part", handlers);
  for (const plane of ["Front", "Top", "Right"]) {
    addNode(root, 1, "▱", planeName(plane), "", `plane:${plane}`, opts.selected === `plane:${plane}`, handlers);
  }
  for (const s of opts.snapshot.sketches) {
    if (opts.filter && !s.name.toLowerCase().includes(opts.filter.toLowerCase())) continue;
    addNode(root, 1, "✎", s.name, sketchBadge(s, opts.snapshot), `sketch:${s.id}`, opts.selected === s.id, handlers);
  }
  for (const f of opts.snapshot.features) {
    if (opts.filter && !f.name.toLowerCase().includes(opts.filter.toLowerCase())) continue;
    addNode(root, 1, featureIcon(f.kind), f.name, f.suppressed ? "压缩" : "", `feature:${f.id}`, opts.selected === f.id, handlers);
  }
  if (opts.snapshot.features.length === 0) {
    const hint = document.createElement("div");
    hint.className = "pm-note";
    hint.style.padding = "8px 12px";
    hint.textContent = "没有特征。选择基准面新建草图，再用拉伸或旋转生成实体。";
    root.appendChild(hint);
  }
}

function sketchBadge(s: SketchView, snap: Snapshot): string {
  if (snap.sketch?.id === s.id) return "编辑中";
  if (snap.features.some((f) => f.sketchId === s.id)) return "已使用";
  return "";
}

function featureIcon(kind: string): string {
  if (kind === "extrude") return "▤";
  if (kind === "revolve") return "◎";
  if (kind === "hole") return "◉";
  if (kind === "pattern") return "▦";
  if (kind === "circularPattern") return "◌";
  if (kind === "sweep") return "➜";
  if (kind === "loft") return "▱";
  if (kind === "mirror") return "⇋";
  if (kind === "shell") return "▢";
  if (kind === "scale") return "⤢";
  return "◆";
}

function addNode(
  root: HTMLElement, depth: number, iconText: string, label: string, badge: string,
  key: string, selected: boolean, handlers: TreeHandlers,
) {
  const row = document.createElement("div");
  row.className = `node ${selected ? "selected" : ""}`;
  row.style.setProperty("--depth", String(depth));
  row.dataset.key = key;
  row.innerHTML = `<span class="ico">${iconText}</span><span class="label">${escapeHTML(label)}</span>${badge ? `<span class="badge">${escapeHTML(badge)}</span>` : ""}`;
  const id = key.includes(":") ? key.split(":")[1]! : key;
  const kind = key.includes(":") ? key.split(":")[0]! : "part";
  row.addEventListener("click", (e) => {
    e.stopPropagation();
    if (kind === "sketch") handlers.editSketch(id);
    if (kind === "plane") handlers.beginSketch(id);
    handlers.select(id, kind);
  });
  row.addEventListener("dblclick", () => {
    if (kind === "sketch") handlers.editSketch(id);
  });
  row.addEventListener("contextmenu", (e) => {
    e.preventDefault();
    if (kind === "feature") handlers.toggleSuppress(id);
    if (kind === "sketch") handlers.deleteNode(id, "sketch");
  });
  root.appendChild(row);
}

export function planeName(key: string): string {
  if (key === "Front") return "前视基准面";
  if (key === "Top") return "上视基准面";
  if (key === "Right") return "右视基准面";
  return key;
}

export function renderStatus(root: HTMLElement[], snap: Snapshot) {
  const mode = root[0]!, sk = root[1]!, msg = root[3]!, vol = root[4]!, plat = root[5]!;
  mode.textContent = snap.mode === "sketch" ? "草图" : "零件";
  if (snap.sketch) {
    sk.textContent = `${snap.sketch.name} · ${snap.sketch.message}`;
    sk.className = `stat ${snap.sketch.solved ? "ok" : "warn"}`;
  } else {
    sk.textContent = snap.sketches.length ? `${snap.sketches.length} 个草图 · 未编辑` : "未编辑草图";
    sk.className = "stat";
  }
  msg.textContent = snap.message || snap.warnings.join("；");
  msg.className = "stat grow";
  vol.textContent = snap.bodies.length ? `体积 ${snap.volume.toFixed(2)} mm³ · ${snap.bodies.reduce((a, b) => a + b.triangles, 0)} 面片` : "";
  plat.textContent = snap.platform;
}

export function escapeHTML(s: string): string {
  return s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]!);
}

// ---- property manager -----------------------------------------------------

export interface SketchPanelHandlers {
  selectRelation(id: string): void;
  deleteRelation(id: string): void;
  editDimension(id: string, value: number): void;
  relation(kind: string): void;
  finish(): void;
  cancel(): void;
  setTool(tool: string): void;
}

export function renderSketchPanel(
  host: HTMLElement, snap: Snapshot, sk: SketchView, handlers: SketchPanelHandlers,
) {
  host.replaceChildren();
  const wrap = document.createElement("div");
  wrap.className = "property";
  const relations = relationChoices(sk);
  const dims = constraintsOf(sk).filter((c) => ["distance", "diameter", "radius", "angle"].includes(c.kind));

  wrap.innerHTML = `
    <div class="pm-head">
      <strong>${escapeHTML(sk.name)}</strong>
      <div class="pm-actions">
        <button class="iconbtn ok" id="pm-finish" title="完成草图">✓</button>
        <button class="iconbtn cancel" id="pm-cancel" title="退出草图">✕</button>
      </div>
    </div>
    <div class="pm-section">
      <h4>草图状态</h4>
      <div class="pm-dims">
        <span>状态</span><span style="color:${sk.solved ? "var(--ok)" : "var(--warn)"}">${escapeHTML(sk.message)}</span>
        <span>自由度</span><span>${sk.dof}</span>
        <span>实体</span><span>${entitiesOf(sk).length}</span>
        <span>支持面</span><span>${escapeHTML(sk.support)}</span>
      </div>
    </div>
    <div class="pm-section">
      <h4>几何关系</h4>
      <div class="pm-relations" id="pm-rel"></div>
      <div class="pm-note" id="pm-rel-hint"></div>
    </div>
    <div class="pm-section">
      <h4>尺寸</h4>
      <div class="pm-dims" id="pm-dims"></div>
    </div>
    <div class="pm-section">
      <h4>关系列表</h4>
      <div id="pm-rel-list" style="display:flex;flex-direction:column;gap:3px;max-height:220px;overflow:auto"></div>
    </div>
  `;
  host.appendChild(wrap);

  host.querySelector("#pm-finish")!.addEventListener("click", () => handlers.finish());
  host.querySelector("#pm-cancel")!.addEventListener("click", () => handlers.cancel());

  const relBox = host.querySelector("#pm-rel")!;
  if (relations.length === 0) {
    (host.querySelector("#pm-rel-hint") as HTMLElement).textContent = "在视图中选择两个草图实体后，可添加关系。";
  } else {
    (host.querySelector("#pm-rel-hint") as HTMLElement).textContent = `已选择 ${selectedCount(sk, handlers)} 个实体。`;
    for (const r of relations) {
      const b = document.createElement("button");
      b.className = "relbtn";
      b.textContent = r.label;
      b.addEventListener("click", () => handlers.relation(r.kind));
      relBox.appendChild(b);
    }
  }

  const dimBox = host.querySelector("#pm-dims")!;
  if (dims.length === 0) {
    dimBox.innerHTML = `<span>无</span><span></span>`;
  }
  for (const d of dims) {
    const label = dimensionLabel(d);
    const edit = document.createElement("button");
    edit.className = "relbtn";
    edit.textContent = "改";
    edit.addEventListener("click", async () => {
      const v = await askNumber("修改尺寸", label, d.value ?? 0);
      if (v !== null) handlers.editDimension(d.id, v);
    });
    const span = document.createElement("span");
    span.textContent = label;
    dimBox.append(span, edit);
  }

  const list = host.querySelector("#pm-rel-list")!;
  for (const c of constraintsOf(sk)) {
    const row = document.createElement("div");
    row.className = "node";
    row.style.height = "20px";
    row.style.paddingLeft = "2px";
    row.innerHTML = `<span class="ico">◇</span><span class="label">${escapeHTML(constraintLabel(c))}</span><span class="badge">删</span>`;
    row.addEventListener("click", () => handlers.deleteRelation(c.id));
    list.appendChild(row);
  }
}

function selectedCount(_: SketchView, __: SketchPanelHandlers): number {
  return 0;
}

function dimensionLabel(c: Constraint): string {
  const v = c.value ?? 0;
  if (c.kind === "diameter") return `⌀${v}`;
  if (c.kind === "radius") return `R${v}`;
  if (c.kind === "angle") return `${v}°`;
  return `${v} mm`;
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

function relationChoices(sk: SketchView): { kind: string; label: string }[] {
  const kinds = new Set(entitiesOf(sk).map((e) => e.kind));
  const out: { kind: string; label: string }[] = [];
  const add = (kind: string, label: string) => out.push({ kind, label });
  add("horizontal", "水平");
  add("vertical", "竖直");
  if (kinds.has("line")) {
    add("parallel", "平行");
    add("perpendicular", "垂直");
    add("collinear", "共线");
    add("equal", "相等");
  }
  if (kinds.has("circle") || kinds.has("arc")) {
    add("tangent", "相切");
    add("concentric", "同心");
    add("equalRadius", "等半径");
  }
  add("coincident", "重合");
  add("midpoint", "中点");
  add("fixed", "固定");
  return out;
}

// ---- feature panels -----------------------------------------------------

export interface FeatureDraft {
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
}

export function defaultDraft(kind: string, them: FeatureDraft | null, snap: Snapshot): FeatureDraft {
  const base: FeatureDraft = {
    kind, op: "boss", sketchId: "", depth: 20, reverse: false, midplane: false,
    both: false, through: false, angle: 360, axis: "z", diameter: 10,
    counterbore: 0, counterboreDepth: 0, countersink: 0, countersinkAngle: 82,
    sourceFeature: "", count: 3, spacing: { x: 30, y: 0, z: 0 },
    distance: 2, radius: 2, edges: [],
    draft: 0, thickness: 2, faces: [], pathSketchId: "", secondSketchId: "",
    mirrorPlane: "Front", merge: true, scaleFactor: 2,
  };
  if (them) return { ...base, ...them };
  const unused = snap.sketches.filter((s) => !snap.features.some((f) => f.sketchId === s.id));
  base.sketchId = unused[0]?.id ?? snap.sketches[0]?.id ?? "";
  base.sourceFeature = snap.features[0]?.id ?? "";
  if (kind === "sweep") {
    base.pathSketchId = unused[1]?.id ?? snap.sketches.find((s) => s.id !== base.sketchId)?.id ?? "";
  }
  if (kind === "loft") {
    base.secondSketchId = unused[1]?.id ?? snap.sketches.find((s) => s.id !== base.sketchId)?.id ?? "";
  }
  if (kind === "hole") {
    base.op = "cut";
    base.through = true;
  }
  if (kind === "extrude") base.depth = 20;
  if (kind === "shell") base.thickness = 2;
  if (kind === "scale") base.scaleFactor = 2;
  if (kind === "circularPattern") {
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
  pickSource(): void;
}

export function renderFeaturePanel(host: HTMLElement, snap: Snapshot, draft: FeatureDraft, handlers: FeaturePanelHandlers) {
  host.replaceChildren();
  const wrap = document.createElement("div");
  wrap.className = "property";
  const kindLabel = ({ extrude: "拉伸", revolve: "旋转", sweep: "扫描", loft: "放样",
    hole: "异型孔向导", pattern: "线性阵列", circularPattern: "圆周阵列",
    mirror: "镜像", chamfer: "倒角", fillet: "圆角", shell: "抽壳", scale: "缩放" } as Record<string, string>)[draft.kind] ?? draft.kind;
  const sketchOptions = snap.sketches.map((s) => `<option value="${s.id}" ${s.id === draft.sketchId ? "selected" : ""}>${escapeHTML(s.name)}（${escapeHTML(s.support)}）</option>`).join("");
  const pathOptions = snap.sketches.map((s) => `<option value="${s.id}" ${s.id === draft.pathSketchId ? "selected" : ""}>${escapeHTML(s.name)}</option>`).join("");
  const secondOptions = snap.sketches.map((s) => `<option value="${s.id}" ${s.id === draft.secondSketchId ? "selected" : ""}>${escapeHTML(s.name)}</option>`).join("");
  const featureOptions = snap.features.map((f) => `<option value="${f.id}" ${f.id === draft.sourceFeature ? "selected" : ""}>${escapeHTML(f.name)}</option>`).join("");

  const opSeg = draft.kind === "extrude" || draft.kind === "revolve" ? `
    <div class="pm-row"><label>操作</label>
      <div class="pm-seg">
        <button data-op="boss" class="${draft.op === "boss" ? "on" : ""}">凸台</button>
        <button data-op="cut" class="${draft.op === "cut" ? "on" : ""}">切除</button>
      </div>
    </div>` : "";

  let body = "";
  if (draft.kind === "extrude") {
    body = `
      ${opSeg}
      <div class="pm-row"><label>深度</label><input type="number" id="f-depth" value="${draft.depth}" step="1" min="0.01" /><span class="unit">mm</span></div>
      <div class="pm-check"><input type="checkbox" id="f-reverse" ${draft.reverse ? "checked" : ""}/>反向</div>
      <div class="pm-check"><input type="checkbox" id="f-mid" ${draft.midplane ? "checked" : ""}/>两侧对称（中面）</div>
      <div class="pm-check"><input type="checkbox" id="f-both" ${draft.both ? "checked" : ""}/>双向</div>
      <div class="pm-row"><label>拔模角</label><input type="number" id="f-draft" value="${draft.draft}" step="1" min="-44" max="44" /><span class="unit">°</span></div>
      <div class="pm-note">拔模角正值为向外扩张、负值为向内收缩；0 为直壁。</div>`;
  } else if (draft.kind === "revolve") {
    body = `
      ${opSeg}
      <div class="pm-row"><label>角度</label><input type="number" id="f-angle" value="${draft.angle}" step="5" min="1" max="360" /><span class="unit">°</span></div>
      <div class="pm-row"><label>旋转轴</label>
        <div class="pm-seg">
          <button data-axis="y" class="${draft.axis === "y" ? "on" : ""}">竖直轴</button>
          <button data-axis="x" class="${draft.axis === "x" ? "on" : ""}">水平轴</button>
        </div>
      </div>
      <div class="pm-note">旋转轴取草图原点的水平或竖直轴；轮廓不能穿过旋转轴。</div>`;
  } else if (draft.kind === "hole") {
    body = `
      <div class="pm-row"><label>孔径</label><input type="number" id="f-dia" value="${draft.diameter}" step="0.5" min="0.1" /><span class="unit">mm</span></div>
      <div class="pm-check"><input type="checkbox" id="f-through" ${draft.through ? "checked" : ""}/>贯通</div>
      <div class="pm-row"><label>盲孔深度</label><input type="number" id="f-depth" value="${draft.depth}" step="1" min="0.1" ${draft.through ? "disabled" : ""}/><span class="unit">mm</span></div>
      <div class="pm-row"><label>柱形沉头</label><input type="number" id="f-cb" value="${draft.counterbore}" step="0.5" min="0" /><span class="unit">⌀</span></div>
      <div class="pm-row"><label>沉头深度</label><input type="number" id="f-cbd" value="${draft.counterboreDepth}" step="0.5" min="0" /><span class="unit">mm</span></div>
      <div class="pm-row"><label>锥形沉头</label><input type="number" id="f-cs" value="${draft.countersink}" step="0.5" min="0" /><span class="unit">⌀</span></div>
      <div class="pm-row"><label>沉头角度</label><input type="number" id="f-csa" value="${draft.countersinkAngle}" step="1" min="1" max="179" /><span class="unit">°</span></div>
      <div class="pm-note">孔位取草图里的点或圆的圆心；每个点生成一个孔。</div>`;
  } else if (draft.kind === "chamfer") {
    body = `
      <div class="pm-row"><label>距离</label><input type="number" id="f-dist" value="${draft.distance}" step="0.5" min="0.01" /><span class="unit">mm</span></div>
      <div class="pm-note">已选择 <b>${draft.edges.length}</b> 条边线。在视图中单击边线可选中，Shift/Ctrl 可多选；只对凸边生效。</div>`;
  } else if (draft.kind === "fillet") {
    body = `
      <div class="pm-row"><label>半径</label><input type="number" id="f-rad" value="${draft.radius}" step="0.5" min="0.01" /><span class="unit">mm</span></div>
      <div class="pm-note">已选择 <b>${draft.edges.length}</b> 条边线。圆角按滚动圆柱切除，只对凸边生效；半径大于相邻面尺寸时会失败。</div>`;
  } else if (draft.kind === "circularPattern") {
    body = `
      <div class="pm-row"><label>源特征</label><select id="f-src">${featureOptions || `<option value="">（无）</option>`}</select></div>
      <div class="pm-row"><label>数量</label><input type="number" id="f-count" value="${draft.count}" step="1" min="2" /></div>
      <div class="pm-row"><label>总角度</label><input type="number" id="f-angle" value="${draft.angle}" step="15" min="1" max="360" /><span class="unit">°</span></div>
      <div class="pm-row"><label>旋转轴</label>
        <div class="pm-seg">
          <button data-axis="x" class="${draft.axis === "x" ? "on" : ""}">X</button>
          <button data-axis="y" class="${draft.axis === "y" ? "on" : ""}">Y</button>
          <button data-axis="z" class="${draft.axis === "z" ? "on" : ""}">Z</button>
        </div>
      </div>
      <div class="pm-note">绕原点坐标轴等间距复制源特征；数量包含源特征本身。</div>`;
  } else if (draft.kind === "sweep") {
    body = `
      <div class="pm-row"><label>轮廓草图</label><select id="f-sketch">${sketchOptions || `<option value="">（无草图）</option>`}</select></div>
      <div class="pm-row"><label>路径草图</label><select id="f-path">${pathOptions || `<option value="">（无草图）</option>`}</select></div>
      <div class="pm-note">路径必须是单条连续曲线；轮廓截面沿路径保持形状。建议轮廓平面与路径起点垂直。</div>`;
  } else if (draft.kind === "loft") {
    body = `
      <div class="pm-row"><label>轮廓 1</label><select id="f-sketch">${sketchOptions || `<option value="">（无草图）</option>`}</select></div>
      <div class="pm-row"><label>轮廓 2</label><select id="f-second">${secondOptions || `<option value="">（无草图）</option>`}</select></div>
      <div class="pm-note">两个闭合轮廓按选择的顺序放样；带孔的轮廓暂不支持。</div>`;
  } else if (draft.kind === "mirror") {
    body = `
      <div class="pm-row"><label>镜像面</label>
        <div class="pm-seg">
          <button data-mirror="Front" class="${draft.mirrorPlane === "Front" ? "on" : ""}">前视</button>
          <button data-mirror="Top" class="${draft.mirrorPlane === "Top" ? "on" : ""}">上视</button>
          <button data-mirror="Right" class="${draft.mirrorPlane === "Right" ? "on" : ""}">右视</button>
        </div>
      </div>
      <div class="pm-check"><input type="checkbox" id="f-merge" ${draft.merge ? "checked" : ""}/>合并实体</div>
      <div class="pm-note">镜像当前已有的全部实体；合并后与原件连成一个实体。</div>`;
  } else if (draft.kind === "shell") {
    body = `
      <div class="pm-row"><label>壁厚</label><input type="number" id="f-thick" value="${draft.thickness}" step="0.5" min="0.01" /><span class="unit">mm</span></div>
      <div class="pm-note">要移除的面：已选 <b>${draft.faces.length}</b> 个。可先在视图中单击实体平面再启动抽壳，或在面板打开时改选。不选面生成封闭空心体；当前仅支持凸实体。</div>`;
  } else if (draft.kind === "scale") {
    body = `
      <div class="pm-row"><label>比例</label><input type="number" id="f-scale" value="${draft.scaleFactor}" step="0.1" min="0.01" /><span class="unit">×</span></div>
      <div class="pm-note">以各实体自身重心为中心等比缩放；体积按比例的三次方变化。</div>`;
  } else {
    body = `
      <div class="pm-row"><label>源特征</label><select id="f-src">${featureOptions || `<option value="">（无）</option>`}</select></div>
      <div class="pm-row"><label>数量</label><input type="number" id="f-count" value="${draft.count}" step="1" min="2" /></div>
      <div class="pm-row"><label>间距 X</label><input type="number" id="f-dx" value="${draft.spacing.x}" step="1" /><span class="unit">mm</span></div>
      <div class="pm-row"><label>间距 Y</label><input type="number" id="f-dy" value="${draft.spacing.y}" step="1" /><span class="unit">mm</span></div>
      <div class="pm-row"><label>间距 Z</label><input type="number" id="f-dz" value="${draft.spacing.z}" step="1" /><span class="unit">mm</span></div>
      <div class="pm-note">数量包含源特征本身，沿间距方向按序复制。</div>`;
  }

  const needsSketchRow = draft.kind === "extrude" || draft.kind === "revolve" || draft.kind === "hole";
  const sketchRow = !needsSketchRow ? "" : `
      <div class="pm-row"><label>草图</label><select id="f-sketch">${sketchOptions || `<option value="">（无草图）</option>`}</select></div>`;

  wrap.innerHTML = `
    <div class="pm-head"><strong>${kindLabel}</strong>
      <div class="pm-actions">
        <button class="iconbtn ok" id="pm-ok" title="确定">✓</button>
        <button class="iconbtn cancel" id="pm-cancel" title="取消">✕</button>
      </div>
    </div>
    <div class="pm-section">${sketchRow}${body}</div>
    <div class="pm-error" id="pm-error"></div>
    <div class="pm-note">参数修改后按 ✓ 生成；Esc 取消。</div>`;
  host.appendChild(wrap);

  const bindNumber = (id: string, key: keyof FeatureDraft) => {
    const el = host.querySelector<HTMLInputElement>(`#${id}`);
    if (!el) return;
    el.addEventListener("change", () => handlers.update({ [key]: Number(el.value) } as Partial<FeatureDraft>));
  };
  bindNumber("f-depth", "depth");
  bindNumber("f-angle", "angle");
  bindNumber("f-dist", "distance");
  bindNumber("f-rad", "radius");
  bindNumber("f-dia", "diameter");
  bindNumber("f-cb", "counterbore");
  bindNumber("f-cbd", "counterboreDepth");
  bindNumber("f-cs", "countersink");
  bindNumber("f-csa", "countersinkAngle");
  bindNumber("f-count", "count");
  bindNumber("f-draft", "draft");
  bindNumber("f-thick", "thickness");
  bindNumber("f-scale", "scaleFactor");
  const dx = host.querySelector<HTMLInputElement>("#f-dx");
  const dy = host.querySelector<HTMLInputElement>("#f-dy");
  const dz = host.querySelector<HTMLInputElement>("#f-dz");
  const bindSpacing = () => handlers.update({ spacing: { x: Number(dx?.value ?? 0), y: Number(dy?.value ?? 0), z: Number(dz?.value ?? 0) } });
  dx?.addEventListener("change", bindSpacing);
  dy?.addEventListener("change", bindSpacing);
  dz?.addEventListener("change", bindSpacing);

  const checkbox = (id: string, key: keyof FeatureDraft) => {
    const el = host.querySelector<HTMLInputElement>(`#${id}`);
    el?.addEventListener("change", () => handlers.update({ [key]: el.checked } as Partial<FeatureDraft>));
  };
  checkbox("f-reverse", "reverse");
  checkbox("f-mid", "midplane");
  checkbox("f-both", "both");
  checkbox("f-through", "through");
  checkbox("f-merge", "merge");

  host.querySelector<HTMLSelectElement>("#f-sketch")?.addEventListener("change", (e) => handlers.update({ sketchId: (e.target as HTMLSelectElement).value }));
  host.querySelector<HTMLSelectElement>("#f-src")?.addEventListener("change", (e) => handlers.update({ sourceFeature: (e.target as HTMLSelectElement).value }));
  host.querySelector<HTMLSelectElement>("#f-path")?.addEventListener("change", (e) => handlers.update({ pathSketchId: (e.target as HTMLSelectElement).value }));
  host.querySelector<HTMLSelectElement>("#f-second")?.addEventListener("change", (e) => handlers.update({ secondSketchId: (e.target as HTMLSelectElement).value }));
  for (const b of host.querySelectorAll<HTMLButtonElement>("[data-op]")) {
    b.addEventListener("click", () => handlers.update({ op: b.dataset.op as "boss" | "cut" }));
  }
  for (const b of host.querySelectorAll<HTMLButtonElement>("[data-axis]")) {
    b.addEventListener("click", () => handlers.update({ axis: b.dataset.axis as "x" | "y" }));
  }
  for (const b of host.querySelectorAll<HTMLButtonElement>("[data-mirror]")) {
    b.addEventListener("click", () => handlers.update({ mirrorPlane: b.dataset.mirror as "Front" | "Top" | "Right" }));
  }
  host.querySelector("#pm-ok")!.addEventListener("click", () => handlers.ok());
  host.querySelector("#pm-cancel")!.addEventListener("click", () => handlers.cancel());
}

export function showError(host: HTMLElement, text: string) {
  const el = host.querySelector<HTMLElement>("#pm-error");
  if (el) el.textContent = text;
}

// ---- modal prompt ---------------------------------------------------------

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
  }, 2200);
}
