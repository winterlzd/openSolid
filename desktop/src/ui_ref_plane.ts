import type { Snapshot, Vec3 } from "./mygo";
import { standardPlanes, isStandardPlane, planeName } from "./standard_planes";
import { planeMethods, switchPlaneMethod, type PlaneDraft, type PlaneMethod } from "./ref_plane";
import { icon } from "./ui";
import { escapeHTML as esc, fromUserUnit, unitLabel, type UnitSystem } from "./ui_values";

type Option = [string, string];
type Handlers = {
  update(patch: Partial<PlaneDraft>, keepFocus?: boolean): void;
  ok(): void;
  cancel(): void;
};

function select(key: string, label: string, items: Option[], current = "") {
  const rows = items.slice();
  if (!rows.some(([id]) => current === id)) rows.unshift([current, current ? "原引用 · " + current : "请选择…"]);
  return `<div class="pm-row"><label for="rp-${key}">${label}</label>
    <select id="rp-${key}" data-rp="${key}">${rows.map(([id, name]) =>
      `<option value="${esc(id)}" ${id === current ? "selected" : ""}>${esc(name)}</option>`).join("")}</select></div>`;
}

function numberField(key: string, label: string, value: number, units?: UnitSystem, suffix = "") {
  const shown = units ? value / fromUserUnit(1, units) : value;
  return `<div class="pm-row"><label for="rp-${key}">${label}</label>
    <input required type="number" step="any" id="rp-${key}" data-rp="${key}"
      value="${Number.isFinite(shown) ? Number(shown.toPrecision(12)) : ""}">
    <span class="unit">${units ? unitLabel(units) : suffix}</span></div>`;
}

function vector(key: string, label: string, v: Vec3, units?: UnitSystem) {
  return `<div class="pm-note">${label}</div>` +
    (["x","y","z"] as const).map(axis => numberField(key + "-" + axis, axis.toUpperCase(), v[axis], units)).join("");
}

export function renderRefPlanePanel(host: HTMLElement, snap: Snapshot, d: PlaneDraft, units: UnitSystem, handlers: Handlers) {
  const planes: Option[] = standardPlanes().map(id => [id, planeName(id)]);
  for (const key of [d.base, d.secondId]) {
    if (isStandardPlane(key) && !planes.some(([id]) => id === key)) planes.push([key, planeName(key)]);
  }
  for (const p of snap.refPlanes ?? []) if (p.id !== d.id && !p.error) planes.push([p.id, p.name]);
  let fields = select("method", "定义方式", Object.entries(planeMethods), d.method);
  if (["offset","parallel","angle","midplane"].includes(d.method)) {
    const base: Option[] = d.baseFace ? [["", "实体面"], ...planes] : planes;
    fields += select("base", "第一参考", base, d.baseFace ? "" : d.base);
    fields += '<p class="pm-note">可在视口选择基准面或实体平面。</p>';
  }
  if (d.method === "threePoint" || d.method === "parallel") {
    const points: Option[] = (snap.datums ?? []).filter(p => p.kind === "refPoint" && !p.error).map(p => [p.id, p.name]);
    const labels = d.method === "parallel" ? ["参考点"] : ["原点", "X 方向点", "平面内点"];
    fields += labels.map((label, i) => select("pt" + i, label, points, d.pointIds[i])).join("");
    fields += points.length ? (d.method === "parallel"
      ? '<p class="pm-note">偏移为零时，基准面通过参考点。</p>'
      : '<p class="pm-note">依次选择三个不共线的参考点，第三点决定平面的 Y 方向。</p>')
      : '<p class="pm-note">请先创建参考点。</p>';
  }
  if (d.method === "offset" || d.method === "parallel") {
    fields += numberField("off", "偏移距离", d.offset, units);
    if (!d.id) fields += `<div class="pm-row"><label for="rp-cnt">创建平面数</label>
      <input required type="number" id="rp-cnt" data-rp="cnt" step="1" min="1" max="10" value="${Number.isFinite(d.count) ? d.count : ""}"></div>`;
  } else if (d.method === "midplane") {
    const other: Option[] = planes.filter(([id]) => id !== d.base);
    if (d.points.length === 2 && !d.secondId) other.unshift(["", "固定平面"]);
    fields += select("second", "第二参考", other, d.secondId);
  } else if (d.method === "angle") {
    const axes: Option[] = [["", "基面的 X 轴"]];
    if (d.axisRef) axes.push(["@edge", "实体边线"]);
    for (const ax of snap.refAxes ?? []) if (!ax.error) axes.push([ax.id, ax.name]);
    fields += select("axis", "旋转轴", axes, d.axisRef ? "@edge" : d.secondId);
    fields += '<p class="pm-note">也可在视口选择直边或圆弧的轴线。</p>';
    fields += numberField("angle", "角度", d.angle, undefined, "°");
  } else if (d.method === "fixedThree") {
    fields += d.points.map((p,i) => vector("p" + i, ["第一点", "第二点", "第三点"][i]!, p, units)).join("");
  } else if (d.method === "normal") {
    fields += vector("origin", "原点", d.origin, units) + vector("normal", "法向量", d.normal);
  }
  if (d.method !== "midplane") {
    const label = d.method === "parallel" || d.method === "offset" ? "反转偏移" : d.method === "angle" ? "反转角度" : "反转法向";
    fields += `<div class="pm-row"><label for="rp-flip">${label}</label>
      <button type="button" class="pm-flip ${d.flip ? "on" : ""}" id="rp-flip" aria-pressed="${!!d.flip}" title="${label}">⇄</button></div>`;
  }
  const wrap = document.createElement("div");
  wrap.className = "property datum-editor";
  wrap.innerHTML = `<div class="pm-head"><div class="pm-title-row">
    <strong>${icon("refPlane")} ${d.id ? "编辑基准面" : "基准面"}</strong>
    <div class="pm-actions">
      <button type="button" class="iconbtn ok" id="pm-ok" title="确定 (Enter)" disabled>✓</button>
      <button type="button" class="iconbtn cancel" id="pm-cancel" title="取消 (Esc)">✕</button>
    </div></div></div>
    <div class="pm-body"><div class="pm-group"><div class="pm-group-hd">参考几何体</div><div class="pm-group-body">
      <div class="pm-row"><label for="rp-name">名称</label><input id="rp-name" type="text" maxlength="100" placeholder="自动命名" value="${esc(d.name)}"></div>
      ${fields}</div></div><div class="pm-group">
        <div class="pm-group-hd">预览 · 全局坐标 (${unitLabel(units)})</div>
        <div id="rp-status" class="pm-group-body datum-report" role="status" aria-live="polite"></div>
      </div></div>`;
  host.replaceChildren(wrap);
  wrap.querySelector("#pm-ok")!.addEventListener("click", handlers.ok);
  wrap.querySelector("#pm-cancel")!.addEventListener("click", handlers.cancel);
  wrap.querySelector("#rp-flip")?.addEventListener("click", () => handlers.update({ flip: !d.flip }));
  wrap.querySelector<HTMLInputElement>("#rp-name")!.addEventListener("input", e =>
    handlers.update({ name: (e.target as HTMLInputElement).value }, true));
  wrap.querySelectorAll<HTMLSelectElement>("select[data-rp]").forEach(el => {
    const key = el.dataset.rp!;
    el.addEventListener("focus", () => {
      if (key.startsWith("pt")) handlers.update({ activePoint: Number(key.slice(2)) }, true);
      if (key === "base" || key === "second") handlers.update({ useSecond: key === "second" }, true);
    });
    el.addEventListener("change", () => {
      const v = el.value;
      if (key === "method") handlers.update(switchPlaneMethod(d, v as PlaneMethod));
      else if (key === "base") handlers.update({ base: v, baseFace: undefined, useSecond: true });
      else if (key === "second") handlers.update({ secondId: v, useSecond: false });
      else if (key === "axis") handlers.update({ secondId: v, axisRef: undefined });
      else {
        const i = Number(key.slice(2));
        const pointIds = d.pointIds.slice();
        pointIds[i] = v;
        handlers.update({ pointIds, activePoint: (i + 1) % 3 });
      }
    });
  });
  wrap.querySelectorAll<HTMLInputElement>("input[data-rp]").forEach(el => {
    el.addEventListener("input", () => {
      const [key, coord] = el.dataset.rp!.split("-") as [string, keyof Vec3 | undefined];
      const v = el.valueAsNumber;
      if (key === "off") handlers.update({ offset: fromUserUnit(v, units) }, true);
      else if (key === "cnt") handlers.update({ count: v }, true);
      else if (key === "angle") handlers.update({ angle: v }, true);
      else if (coord) {
        // Keep the latest vector while several fields are edited without a redraw.
        const point = key === "origin" || key === "normal" ? d[key] : d.points[Number(key.slice(1))]!;
        point[coord] = key === "normal" ? v : fromUserUnit(v, units);
        if (key === "origin" || key === "normal") handlers.update({ [key]: point }, true);
        else handlers.update({ points: d.points }, true);
      }
    });
  });
}
