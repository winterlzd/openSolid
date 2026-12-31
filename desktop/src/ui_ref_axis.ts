import type { Snapshot } from "./mygo";
import { axisFields, axisHint, type AxisDraft } from "./ref_axis";
import { icon } from "./ui";
import { escapeHTML as esc, unitLabel, type UnitSystem } from "./ui_values";
import { t } from "./i18n";

interface Handlers {
  change(key: string, value: unknown, keepFocus?: boolean): void;
  focus(slot: number): void;
  ok(): void;
  cancel(): void;
}

export function renderRefAxisPanel(host: HTMLElement, snap: Snapshot, d: AxisDraft, units: UnitSystem, handlers: Handlers) {
  const fields = axisFields(d, snap, units).map(({ key, value, label, choices, length }) => {
    const id = `id="ra-${key}" data-ra="${key}"`;
    let field: string;
    if (choices) {
      field = `<select ${id}>${choices.map(c =>
        `<option value="${esc(c.id)}" ${c.id === value ? "selected" : ""}>${esc(t(c.label))}</option>`).join("")}</select>`;
    } else if (typeof value === "boolean") {
      field = `<button type="button" class="pm-flip ${value ? "on" : ""}" ${id} aria-pressed="${value}" title="${t(label)}">⇄</button>`;
    } else if (typeof value === "number") {
      field = `<input type="number" required step="any" ${id} value="${Number.isFinite(value) ? Number(value.toPrecision(12)) : ""}">
        ${length ? `<span class="unit">${unitLabel(units)}</span>` : ""}`;
    } else {
      field = `<input type="text" ${id} placeholder="${t("自动命名")}" maxlength="100" value="${esc(value)}">`;
    }
    return `<div class="pm-row"><label for="ra-${key}">${t(label)}</label>${field}</div>`;
  }).join("");
  const wrap = document.createElement("div");
  wrap.className = "property datum-editor";
  wrap.innerHTML = `<div class="pm-head"><div class="pm-title-row">
    <strong>${icon("refAxis")} ${t(d.id ? "编辑基准轴" : "基准轴")}</strong>
    <div class="pm-actions">
      <button type="button" class="iconbtn ok" id="pm-ok" title="${t("确定 (Enter)")}" disabled>✓</button>
      <button type="button" class="iconbtn cancel" id="pm-cancel" title="${t("取消 (Esc)")}">✕</button>
    </div></div></div>
    <div class="pm-body"><div class="pm-group"><div class="pm-group-hd">${t("参考几何体")}</div><div class="pm-group-body">
      ${fields}<p class="pm-note">${t(axisHint(d))}</p></div></div><div class="pm-group">
        <div class="pm-group-hd">${t("预览 · 全局坐标")} (${unitLabel(units)})</div>
        <div id="ra-status" class="pm-group-body datum-report" role="status" aria-live="polite"></div>
      </div></div>`;
  host.replaceChildren(wrap);
  wrap.querySelector("#pm-ok")!.addEventListener("click", handlers.ok);
  wrap.querySelector("#pm-cancel")!.addEventListener("click", handlers.cancel);
  wrap.querySelector("#ra-flip")?.addEventListener("click", () => handlers.change("flip", !d.flip));
  for (const el of wrap.querySelectorAll<HTMLSelectElement>("select[data-ra]")) {
    const key = el.dataset.ra!;
    if (/^axis(Point|Plane)[12]$/.test(key)) el.addEventListener("focus", () => handlers.focus(Number(key.at(-1)) - 1));
    el.addEventListener("change", () => handlers.change(key, el.value));
  }
  for (const el of wrap.querySelectorAll<HTMLInputElement>("input[data-ra]")) {
    el.addEventListener("input", () => handlers.change(el.dataset.ra!, el.type === "number" ? el.valueAsNumber : el.value, true));
  }
}
