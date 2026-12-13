import type { RefPointPreview, RefCSYSPreview, Vec3 } from "./mygo";
import { icon, escapeHTML, toUserUnit, fromUserUnit, unitLabel, type UnitSystem } from "./ui";

export type RefPointKind =
  | "arc_center"
  | "face_center"
  | "intersection"
  | "projection"
  | "vertex"
  | "along_curve"
  | "coords";

export type RefPointSlot = "primary" | "secondary";

export interface RefPointDraftState {
  editId?: string;
  name: string;
  kind: RefPointKind;
  activeSlot: RefPointSlot;
  pos: Vec3;
  faceId: string;
  edgeId: string;
  secondEdge: string;
  axisId: string;
  secondAxis: string;
  planeRef: string;
  pointRef: string;
  vertexHint?: Vec3;
  vertexFace: string;
  vertexEdge: string;
  vertexEnd: number;
  ratio: number;
  distance: number;
  useDist: boolean;
  flip: boolean;
  primaryLabel: string;
  secondaryLabel: string;
  preview: RefPointPreview | null;
}

export type RefCSYSSlot = "origin" | "xAxis" | "yAxis" | "zAxis";

export interface RefCSYSDraftState {
  editId?: string;
  name: string;
  activeSlot: RefCSYSSlot;
  originKind: "coords" | "vertex" | "refPoint" | "face_center" | "arc_center";
  originPoint: Vec3;
  originRefId: string;
  originFaceId: string;
  originEdgeId: string;
  originEnd: number;
  originLabel: string;
  xAxisKind: string;
  xAxisRefId: string;
  xAxisVec: Vec3;
  flipX: boolean;
  xLabel: string;
  yAxisKind: string;
  yAxisRefId: string;
  yAxisVec: Vec3;
  flipY: boolean;
  yLabel: string;
  zAxisKind: string;
  zAxisRefId: string;
  zAxisVec: Vec3;
  flipZ: boolean;
  zLabel: string;
  preview: RefCSYSPreview | null;
}

const REF_POINT_MODES: { kind: RefPointKind; label: string; hint: string }[] = [
  { kind: "arc_center", label: "圆弧中心", hint: "选择圆弧/圆形边线或圆柱面" },
  { kind: "face_center", label: "面中心", hint: "选择任意实体面以获取质心" },
  { kind: "intersection", label: "交叉点", hint: "选择两条边线/基准轴，或一条线与一个平面" },
  { kind: "projection", label: "投影", hint: "先选源顶点/参考点，再选目标平面或面" },
  { kind: "vertex", label: "顶点", hint: "在视口中拾取模型顶点" },
  { kind: "along_curve", label: "沿曲线", hint: "选择一条边线并设置比例或距离" },
  { kind: "coords", label: "坐标", hint: "输入精确的 X / Y / Z 坐标" },
];

export function defaultRefPointDraft(): RefPointDraftState {
  return {
    name: "",
    kind: "arc_center",
    activeSlot: "primary",
    pos: { x: 0, y: 0, z: 0 },
    faceId: "",
    edgeId: "",
    secondEdge: "",
    axisId: "",
    secondAxis: "",
    planeRef: "",
    pointRef: "",
    vertexFace: "",
    vertexEdge: "",
    vertexEnd: 0,
    ratio: 0.5,
    distance: 10,
    useDist: false,
    flip: false,
    primaryLabel: "",
    secondaryLabel: "",
    preview: null,
  };
}

export function defaultRefCSYSDraft(): RefCSYSDraftState {
  return {
    name: "",
    activeSlot: "origin",
    originKind: "coords",
    originPoint: { x: 0, y: 0, z: 0 },
    originRefId: "",
    originFaceId: "",
    originEdgeId: "",
    originEnd: 0,
    originLabel: "",
    xAxisKind: "",
    xAxisRefId: "",
    xAxisVec: { x: 1, y: 0, z: 0 },
    flipX: false,
    xLabel: "",
    yAxisKind: "",
    yAxisRefId: "",
    yAxisVec: { x: 0, y: 1, z: 0 },
    flipY: false,
    yLabel: "",
    zAxisKind: "",
    zAxisRefId: "",
    zAxisVec: { x: 0, y: 0, z: 1 },
    flipZ: false,
    zLabel: "",
    preview: null,
  };
}

export function renderRefPointPanel(
  host: HTMLElement,
  state: RefPointDraftState,
  units: UnitSystem,
  handlers: {
    update(patch: Partial<RefPointDraftState>): void;
    clearSlot(slot: RefPointSlot): void;
    ok(): void;
    cancel(): void;
  },
) {
  host.replaceChildren();
  const u = unitLabel(units);
  const modeInfo = REF_POINT_MODES.find((m) => m.kind === state.kind) ?? REF_POINT_MODES[0]!;
  const needsTwoSlots = state.kind === "intersection" || state.kind === "projection";
  const primaryTitle =
    state.kind === "projection" ? "源点 / 顶点"
      : state.kind === "intersection" ? "第一参考（边线 / 基准轴）"
        : state.kind === "face_center" ? "参考面"
          : state.kind === "along_curve" ? "参考边线"
            : state.kind === "vertex" ? "参考顶点"
              : "参考圆弧边 / 圆柱面";
  const secondaryTitle =
    state.kind === "projection" ? "目标平面 / 实体面" : "第二参考（边线 / 轴 / 平面）";

  const previewHtml = state.preview?.valid
    ? `<div class="pm-dims">
        <span>预览 X</span><span>${toUserUnit(state.preview.pos.x, units)} ${u}</span>
        <span>预览 Y</span><span>${toUserUnit(state.preview.pos.y, units)} ${u}</span>
        <span>预览 Z</span><span>${toUserUnit(state.preview.pos.z, units)} ${u}</span>
      </div>`
    : state.preview?.error
      ? `<div class="pm-msg-box">${escapeHTML(state.preview.error)}</div>`
      : `<div class="pm-msg-box info">${escapeHTML(modeInfo.hint)}</div>`;

  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("refPoint")} ${state.editId ? "编辑参考点" : "参考点"}</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn ok" id="pm-ok" title="确定 (Enter)">✓</button>
          <button type="button" class="iconbtn cancel" id="pm-cancel" title="取消 (Esc)">✕</button>
        </div>
      </div>
    </div>
    <div class="pm-body">
      <div class="pm-section">
        <div class="pm-section-hd">参考类型</div>
        <div class="pm-mode-grid">
          ${REF_POINT_MODES.map(
            (m) => `<button type="button" data-rp-kind="${m.kind}" class="pm-mode-btn ${state.kind === m.kind ? "on" : ""}">${m.label}</button>`,
          ).join("")}
        </div>
      </div>
      ${state.kind !== "coords" ? `
      <div class="pm-selbox ${state.activeSlot === "primary" ? "active" : ""} ${state.primaryLabel ? "populated" : ""}" data-rp-slot="primary">
        <div class="pm-selbox-hd"><span>${primaryTitle}</span>${state.primaryLabel ? `<button type="button" class="pm-clear-btn" data-rp-clear="primary" title="清除">×</button>` : ""}</div>
        <div class="pm-chips">${state.primaryLabel ? `<span class="pm-chip">${escapeHTML(state.primaryLabel)}</span>` : `<span class="pm-placeholder">点击视口或特征树选择…</span>`}</div>
      </div>` : ""}
      ${needsTwoSlots ? `
      <div class="pm-selbox ${state.activeSlot === "secondary" ? "active" : ""} ${state.secondaryLabel ? "populated" : ""}" data-rp-slot="secondary">
        <div class="pm-selbox-hd"><span>${secondaryTitle}</span>${state.secondaryLabel ? `<button type="button" class="pm-clear-btn" data-rp-clear="secondary" title="清除">×</button>` : ""}</div>
        <div class="pm-chips">${state.secondaryLabel ? `<span class="pm-chip">${escapeHTML(state.secondaryLabel)}</span>` : `<span class="pm-placeholder">点击视口或特征树选择…</span>`}</div>
      </div>` : ""}
      ${state.kind === "along_curve" ? `
      <div class="pm-row">
        <label>分布方式</label>
        <div class="pm-seg">
          <button type="button" data-rp-distmode="ratio" class="${!state.useDist ? "on" : ""}">百分比</button>
          <button type="button" data-rp-distmode="dist" class="${state.useDist ? "on" : ""}">距离</button>
        </div>
      </div>
      ${!state.useDist ? `
      <div class="pm-row">
        <label>比例</label>
        <input type="number" id="rp-ratio" step="5" min="0" max="100" value="${Number((state.ratio * 100).toFixed(2))}"/>
        <span class="unit">%</span>
        <button type="button" class="pm-flip ${state.flip ? "on" : ""}" id="rp-flip" title="从另一端测量">⇄</button>
      </div>` : `
      <div class="pm-row">
        <label>距离</label>
        <input type="number" id="rp-dist" step="1" min="0" value="${toUserUnit(state.distance, units)}"/>
        <span class="unit">${u}</span>
        <button type="button" class="pm-flip ${state.flip ? "on" : ""}" id="rp-flip" title="从另一端测量">⇄</button>
      </div>`}` : ""}
      ${state.kind === "coords" ? `
      <div class="pm-row"><label>X</label><input type="number" id="rp-x" step="1" value="${toUserUnit(state.pos.x, units)}"/><span class="unit">${u}</span></div>
      <div class="pm-row"><label>Y</label><input type="number" id="rp-y" step="1" value="${toUserUnit(state.pos.y, units)}"/><span class="unit">${u}</span></div>
      <div class="pm-row"><label>Z</label><input type="number" id="rp-z" step="1" value="${toUserUnit(state.pos.z, units)}"/><span class="unit">${u}</span></div>` : ""}
      <div class="pm-section">
        <div class="pm-section-hd">实时预览</div>
        ${previewHtml}
      </div>
      <div id="pm-error" class="pm-error" hidden></div>
    </div>`;

  host.appendChild(wrap);
  wrap.querySelector("#pm-ok")!.addEventListener("click", handlers.ok);
  wrap.querySelector("#pm-cancel")!.addEventListener("click", handlers.cancel);

  wrap.querySelectorAll<HTMLButtonElement>("[data-rp-kind]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const nextKind = btn.dataset.rpKind as RefPointKind;
      if (nextKind === state.kind) return;
      handlers.update({
        kind: nextKind,
        activeSlot: "primary",
        faceId: "",
        edgeId: "",
        secondEdge: "",
        axisId: "",
        secondAxis: "",
        planeRef: "",
        pointRef: "",
        vertexHint: undefined,
        vertexFace: "",
        vertexEdge: "",
        vertexEnd: 0,
        primaryLabel: "",
        secondaryLabel: "",
      });
    });
  });

  wrap.querySelectorAll<HTMLElement>("[data-rp-slot]").forEach((box) => {
    box.addEventListener("click", () => {
      handlers.update({ activeSlot: box.dataset.rpSlot as RefPointSlot });
    });
  });

  wrap.querySelectorAll<HTMLButtonElement>("[data-rp-clear]").forEach((btn) => {
    btn.addEventListener("click", (e) => {
      e.stopPropagation();
      handlers.clearSlot(btn.dataset.rpClear as RefPointSlot);
    });
  });

  wrap.querySelectorAll<HTMLButtonElement>("[data-rp-distmode]").forEach((btn) => {
    btn.addEventListener("click", () => {
      handlers.update({ useDist: btn.dataset.rpDistmode === "dist" });
    });
  });

  wrap.querySelector<HTMLInputElement>("#rp-ratio")?.addEventListener("change", (e) => {
    const pct = Math.max(0, Math.min(100, Number((e.target as HTMLInputElement).value)));
    handlers.update({ ratio: pct / 100 });
  });
  wrap.querySelector<HTMLInputElement>("#rp-dist")?.addEventListener("change", (e) => {
    const v = Math.max(0, fromUserUnit(Number((e.target as HTMLInputElement).value), units));
    handlers.update({ distance: v });
  });
  wrap.querySelector("#rp-flip")?.addEventListener("click", () => handlers.update({ flip: !state.flip }));

  const bindCoord = (id: string, axis: "x" | "y" | "z") => {
    wrap.querySelector<HTMLInputElement>(id)?.addEventListener("change", (e) => {
      const v = fromUserUnit(Number((e.target as HTMLInputElement).value), units);
      handlers.update({ pos: { ...state.pos, [axis]: v } });
    });
  };
  bindCoord("#rp-x", "x");
  bindCoord("#rp-y", "y");
  bindCoord("#rp-z", "z");
}

export function renderRefCSYSPanel(
  host: HTMLElement,
  state: RefCSYSDraftState,
  units: UnitSystem,
  handlers: {
    update(patch: Partial<RefCSYSDraftState>): void;
    clearSlot(slot: RefCSYSSlot): void;
    ok(): void;
    cancel(): void;
  },
) {
  host.replaceChildren();
  const u = unitLabel(units);
  const fmtVec = (v: Vec3) => `(${v.x.toFixed(3)}, ${v.y.toFixed(3)}, ${v.z.toFixed(3)})`;
  const previewHtml = state.preview?.valid
    ? `<div class="pm-dims">
        <span>原点</span><span>(${toUserUnit(state.preview.origin.x, units)}, ${toUserUnit(state.preview.origin.y, units)}, ${toUserUnit(state.preview.origin.z, units)}) ${u}</span>
        <span style="color:#d0432d;font-weight:600">X 轴</span><span>${fmtVec(state.preview.xAxis)}</span>
        <span style="color:#389448;font-weight:600">Y 轴</span><span>${fmtVec(state.preview.yAxis)}</span>
        <span style="color:#2f68c4;font-weight:600">Z 轴</span><span>${fmtVec(state.preview.zAxis)}</span>
      </div>`
    : state.preview?.error
      ? `<div class="pm-msg-box">${escapeHTML(state.preview.error)}</div>`
      : `<div class="pm-msg-box info">选择原点和任意 1~2 个轴方向（边线/基准轴/面法向），自动右手正交化。</div>`;

  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("refCsys")} ${state.editId ? "编辑坐标系" : "坐标系"}</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn ok" id="pm-ok" title="确定 (Enter)">✓</button>
          <button type="button" class="iconbtn cancel" id="pm-cancel" title="取消 (Esc)">✕</button>
        </div>
      </div>
    </div>
    <div class="pm-body">
      <div class="pm-selbox ${state.activeSlot === "origin" ? "active" : ""} ${state.originLabel ? "populated" : ""}" data-cs-slot="origin">
        <div class="pm-selbox-hd"><span>原点（顶点 / 参考点 / 面中心）</span>${state.originLabel ? `<button type="button" class="pm-clear-btn" data-cs-clear="origin" title="恢复手动坐标">×</button>` : ""}</div>
        <div class="pm-chips">${state.originLabel ? `<span class="pm-chip">${escapeHTML(state.originLabel)}</span>` : `<span class="pm-placeholder">默认手动坐标，或点选顶点/参考点/面…</span>`}</div>
      </div>
      ${state.originKind === "coords" ? `
      <div class="pm-row"><label>原点 X</label><input type="number" id="cs-ox" step="1" value="${toUserUnit(state.originPoint.x, units)}"/><span class="unit">${u}</span></div>
      <div class="pm-row"><label>原点 Y</label><input type="number" id="cs-oy" step="1" value="${toUserUnit(state.originPoint.y, units)}"/><span class="unit">${u}</span></div>
      <div class="pm-row"><label>原点 Z</label><input type="number" id="cs-oz" step="1" value="${toUserUnit(state.originPoint.z, units)}"/><span class="unit">${u}</span></div>` : ""}

      <div class="pm-selbox ${state.activeSlot === "xAxis" ? "active" : ""} ${state.xLabel ? "populated" : ""}" data-cs-slot="xAxis">
        <div class="pm-selbox-hd">
          <span style="color:#d0432d;font-weight:600">X 轴方向</span>
          <div style="display:flex;gap:4px">
            <button type="button" class="pm-flip ${state.flipX ? "on" : ""}" id="cs-flipx" title="反转 X 轴">⇄</button>
            ${state.xLabel ? `<button type="button" class="pm-clear-btn" data-cs-clear="xAxis" title="清除">×</button>` : ""}
          </div>
        </div>
        <div class="pm-chips">${state.xLabel ? `<span class="pm-chip">${escapeHTML(state.xLabel)}</span>` : `<span class="pm-placeholder">默认 +X，点选边线 / 基准轴 / 面法向…</span>`}</div>
      </div>

      <div class="pm-selbox ${state.activeSlot === "yAxis" ? "active" : ""} ${state.yLabel ? "populated" : ""}" data-cs-slot="yAxis">
        <div class="pm-selbox-hd">
          <span style="color:#389448;font-weight:600">Y 轴方向</span>
          <div style="display:flex;gap:4px">
            <button type="button" class="pm-flip ${state.flipY ? "on" : ""}" id="cs-flipy" title="反转 Y 轴">⇄</button>
            ${state.yLabel ? `<button type="button" class="pm-clear-btn" data-cs-clear="yAxis" title="清除">×</button>` : ""}
          </div>
        </div>
        <div class="pm-chips">${state.yLabel ? `<span class="pm-chip">${escapeHTML(state.yLabel)}</span>` : `<span class="pm-placeholder">默认自动正交，点选边线 / 基准轴 / 面法向…</span>`}</div>
      </div>

      <div class="pm-selbox ${state.activeSlot === "zAxis" ? "active" : ""} ${state.zLabel ? "populated" : ""}" data-cs-slot="zAxis">
        <div class="pm-selbox-hd">
          <span style="color:#2f68c4;font-weight:600">Z 轴方向</span>
          <div style="display:flex;gap:4px">
            <button type="button" class="pm-flip ${state.flipZ ? "on" : ""}" id="cs-flipz" title="反转 Z 轴">⇄</button>
            ${state.zLabel ? `<button type="button" class="pm-clear-btn" data-cs-clear="zAxis" title="清除">×</button>` : ""}
          </div>
        </div>
        <div class="pm-chips">${state.zLabel ? `<span class="pm-chip">${escapeHTML(state.zLabel)}</span>` : `<span class="pm-placeholder">默认 X×Y，点选边线 / 基准轴 / 面法向…</span>`}</div>
      </div>

      <div class="pm-section">
        <div class="pm-section-hd">实时三轴预览</div>
        ${previewHtml}
      </div>
      <div id="pm-error" class="pm-error" hidden></div>
    </div>`;

  host.appendChild(wrap);
  wrap.querySelector("#pm-ok")!.addEventListener("click", handlers.ok);
  wrap.querySelector("#pm-cancel")!.addEventListener("click", handlers.cancel);

  wrap.querySelectorAll<HTMLElement>("[data-cs-slot]").forEach((box) => {
    box.addEventListener("click", () => {
      handlers.update({ activeSlot: box.dataset.csSlot as RefCSYSSlot });
    });
  });

  wrap.querySelectorAll<HTMLButtonElement>("[data-cs-clear]").forEach((btn) => {
    btn.addEventListener("click", (e) => {
      e.stopPropagation();
      handlers.clearSlot(btn.dataset.csClear as RefCSYSSlot);
    });
  });

  wrap.querySelector("#cs-flipx")?.addEventListener("click", (e) => {
    e.stopPropagation();
    handlers.update({ flipX: !state.flipX });
  });
  wrap.querySelector("#cs-flipy")?.addEventListener("click", (e) => {
    e.stopPropagation();
    handlers.update({ flipY: !state.flipY });
  });
  wrap.querySelector("#cs-flipz")?.addEventListener("click", (e) => {
    e.stopPropagation();
    handlers.update({ flipZ: !state.flipZ });
  });

  const bindOriginCoord = (id: string, axis: "x" | "y" | "z") => {
    wrap.querySelector<HTMLInputElement>(id)?.addEventListener("change", (e) => {
      const v = fromUserUnit(Number((e.target as HTMLInputElement).value), units);
      handlers.update({ originPoint: { ...state.originPoint, [axis]: v } });
    });
  };
  bindOriginCoord("#cs-ox", "x");
  bindOriginCoord("#cs-oy", "y");
  bindOriginCoord("#cs-oz", "z");
}
