import type { ConfigurationPreview, DesignChange, DesignState, Snapshot } from "./mygo";
import { escapeHTML, icon } from "./ui";
import { displayTitle, t } from "./i18n";
import { dimensionLabel, parameterFilter } from "./design_parameters";

type EditorMode = "create" | "set" | "delete" | "import_csv";
export type DesignActions = {
  change(change: DesignChange): Promise<void>;
  preview(change: DesignChange): Promise<ConfigurationPreview>;
  currentCSV(): Promise<string>;
  openCSV(): Promise<string>;
  exportCSV(): Promise<void>;
  onError(error: unknown): void;
};

// Pass replacements through a function so "$&" and similar sequences in a
// user-supplied configuration name always appear literally.
const namedMessage = (source: string, name: string) =>
  escapeHTML(t(source).replace("{name}", () => name));

const numberText = (n: number) => Number(n.toPrecision(10)).toString();

export function configurationLocked(snap: Snapshot, editing: boolean) {
  return snap.docType !== "part" || !snap.design || !!snap.sketch || !!snap.sketch3d || !!snap.rollbackAfter || editing;
}

// Other dialogs share the design-dialog styles. Only this editor owns a
// configuration trial and needs to block native input until it closes.
export function activeConfigEditor() {
  return document.querySelector<HTMLDialogElement>("dialog[data-config-editor][open]");
}

export function renderConfigPanel(host: HTMLElement, snap: Snapshot, actions: DesignActions, editing: boolean) {
  const state = snap.design;
  if (snap.docType !== "part" || !state) {
    host.innerHTML = `<div class="property"><div class="pm-body">${t("请选择零件文档以管理零件配置。")}</div></div>`;
    return;
  }
  const blocked = configurationLocked(snap, editing);
  const disabled = blocked ? "disabled" : "";
  const driven = state.parameters.filter(p => p.driven);
  host.innerHTML = `<div class="property design-panel">
    <div class="pm-head"><div class="pm-title-row"><strong>${icon("config")} ${t("配置管理器")}</strong></div></div>
    <div class="pm-body">
      <div class="design-heading">${escapeHTML(displayTitle(snap.title))}</div>
      <div class="design-rows">${state.configurations.map((row, index) => {
        const active = row.id === state.activeId;
        return `<button type="button" data-config="${index}" aria-pressed="${active}" ${disabled}
            title="${active ? escapeHTML(row.name + t("（活动配置）")) : namedMessage("切换到 {name}", row.name)}">
          ${icon(active ? "done" : "config")}<span>${escapeHTML(row.name)}</span>
          <small>${active ? t("活动") : row.suppressedCount ? t("压缩 {count}").replace("{count}", String(row.suppressedCount)) : ""}</small>
        </button>`;
      }).join("")}</div>
      ${blocked ? `<div class="pm-msg-box">${t("请先完成当前编辑并将回退栏移至末尾。")}</div>` : ""}
      <div class="design-actions">
        <button type="button" data-action="create" ${disabled}>${t("添加配置…")}</button>
        <button type="button" data-action="delete" ${blocked || state.configurations.length < 2 ? "disabled" : ""}>${t("删除活动配置…")}</button>
        <button type="button" data-action="set" class="design-primary" ${disabled}>${t("编辑配置与方程…")}</button>
      </div>
      <div class="design-heading">${t("全局变量和方程")}</div>
      <div class="design-values">
        ${state.variables.map(v => `<span title="${escapeHTML(v.expression)}">${escapeHTML(v.name)}</span><b>${numberText(v.value)}</b>`).join("")}
        ${driven.map(p => `<span title="${escapeHTML(p.key)}">${escapeHTML(dimensionLabel(p.label))}<small>= ${escapeHTML(p.expression)}</small></span><b>${numberText(p.value)} ${p.unit}</b>`).join("")}
      </div>
      ${!state.variables.length && !driven.length ? `<div class="pm-note">${t("可用全局变量驱动多个特征或草图尺寸。")}</div>` : ""}
      <div class="design-heading">${t("设计表")}</div>
      <div class="design-actions">
        <button type="button" data-action="import_csv" ${disabled}>${t("编辑或导入…")}</button>
        <button type="button" data-export-csv ${disabled}>${t("导出 CSV…")}</button>
      </div>
      <p class="pm-note">${t("各配置共用特征树。参数值、方程和压缩状态分别保存。切换会更新关联装配体和工程图。")}</p>
    </div></div>`;
  for (const button of host.querySelectorAll<HTMLButtonElement>("[data-config]")) {
    const row = state.configurations[Number(button.dataset.config)]!;
    button.onclick = async () => {
      if (row.id === state.activeId) return;
      button.disabled = true;
      try { await actions.change({ action: "activate", id: row.id }); }
      catch (err) { actions.onError(err); }
      finally { button.disabled = false; }
    };
  }
  for (const button of host.querySelectorAll<HTMLButtonElement>("[data-action]")) {
    button.onclick = () => void openConfigEditor(button.dataset.action as EditorMode, snap, state, actions).catch(actions.onError);
  }
  host.querySelector<HTMLButtonElement>("[data-export-csv]")!.onclick = () => void actions.exportCSV().catch(actions.onError);
}

export async function openConfigEditor(mode: EditorMode, snap: Snapshot, state: DesignState, actions: DesignActions) {
  const active = state.configurations.find(c => c.id === state.activeId)!;
  const name = mode === "create" ? "" : active.name;
  const title = { create: "添加配置", set: "编辑配置与方程", delete: "删除活动配置", import_csv: "编辑设计表" }[mode];
  const dialog = document.createElement("dialog");
  dialog.className = "design-dialog";
  dialog.dataset.configEditor = mode;
  dialog.setAttribute("aria-labelledby", "design-title");
  const csv = mode === "import_csv" ? await actions.currentCSV() : "";
  if (document.querySelector("dialog[open]")) return;
  const content = mode === "delete"
    ? `<p>${namedMessage("删除「{name}」并切换到首个剩余配置？此操作可以撤销。", name)}</p>`
    : mode === "import_csv"
      ? `<p>${t("提交后将用表格替换全部配置。新增行请留空 id，只保留一行 active 为 true。所有行通过试算后才会应用。")}</p>
         <button type="button" data-load-csv>${t("从 CSV 文件读取…")}</button>
         <textarea aria-label="${escapeHTML(t("CSV 设计表"))}" rows="14" spellcheck="false" wrap="off" required></textarea>
         <p>${t("var 为变量，param 为参数，suppress 为压缩状态。长度以 mm、角度以度为单位。")}</p>`
      : `<label class="design-name">${t("名称")}<input name="name" value="${escapeHTML(name)}" required maxlength="96" placeholder="${escapeHTML(t("输入配置名称"))}"></label>
        ${mode === "create" ? `<p>${namedMessage("从「{name}」复制当前参数，确定后激活新配置。", active.name)}</p>` : ""}
        <div class="design-subtitle"><strong>${t("全局变量")}</strong><button type="button" data-add>${t("＋ 添加变量")}</button></div>
        <div class="design-vars"></div>
        <p>${t("示例　板厚 = 10mm，深度 = 板厚 * 2。支持 mm、cm、m、in、pi 和 sin、cos、tan、sqrt、abs、min、max。三角函数按度计算。")}</p>
        <div class="design-subtitle"><strong>${t("参数和驱动尺寸")}</strong><span data-values-hint>${t("当前值为编辑前的数值")}</span></div>
        ${state.parameters.length ? `<div class="design-filter">
          <input type="search" data-search aria-label="${t("筛选参数")}" placeholder="${t("按名称、参数键或表达式筛选")}" spellcheck="false">
          <label><input type="checkbox" data-driven>${t("仅看方程驱动")}</label>
          <output aria-live="polite" data-count></output>
        </div>
        <div class="design-params">${state.parameters.map((p, i) => `
          <label><span>${escapeHTML(dimensionLabel(p.label))}<small>${escapeHTML(p.key)}</small></span>
            <input required data-param="${i}" aria-label="${escapeHTML(dimensionLabel(p.label))}" value="${escapeHTML(p.expression)}" spellcheck="false">
            <output>${numberText(p.value)} ${p.unit}</output>
          </label>`).join("")}</div>` : `<p>${t("当前没有可配置的数值参数。")}</p>`}
        ${snap.features.length ? `<div class="design-subtitle"><strong>${t("压缩特征")}</strong></div>
        <div class="design-suppress">${snap.features.map((f, i) => `
          <label><input type="checkbox" data-suppress="${i}" ${f.suppressed ? "checked" : ""}>${escapeHTML(f.name)}</label>`).join("")}</div>` : ""}`;
  dialog.innerHTML = `<form>
    <header><strong id="design-title">${t(title)}</strong><button type="button" data-cancel aria-label="${escapeHTML(t("关闭"))}">✕</button></header>
    <section>${content}</section>
    <div class="design-trial" data-trial role="status" hidden>
      <strong>${t("试算结果")}</strong><span data-trial-name></span><span data-trial-bodies></span>
      <span data-trial-volume></span><span data-trial-delta></span>
    </div>
    <footer><span role="alert"></span><button type="button" data-cancel>${t("取消")}</button>
      <button type="button" data-preview>${t("试算")}</button>
      <button type="submit" class="design-primary">${t(mode === "delete" ? "确认删除" : mode === "import_csv" ? "检查并应用" : "确定")}</button>
    </footer></form>`;
  const form = dialog.querySelector("form")!;
  const status = dialog.querySelector<HTMLElement>('[role="alert"]')!;
  const submit = form.querySelector<HTMLButtonElement>('[type="submit"]')!;
  const preview = form.querySelector<HTMLButtonElement>("[data-preview]")!;
  const summary = form.querySelector<HTMLElement>("[data-trial]")!;
  const hint = form.querySelector<HTMLElement>("[data-values-hint]");
  const fields = [...form.querySelectorAll<HTMLInputElement>("[data-param]")];
  let generation = 0;
  let committing = false;

  // Look up values by persistent key. A feature can change the set or order
  // of exposed dimensions. Never pair two rows just because their indices match.
  function evaluated(result?: ConfigurationPreview) {
    const values = new Map(result?.parameters.map(p => [p.key, p]));
    for (const [index, field] of fields.entries()) {
      const original = state.parameters[index]!;
      const next = values.get(original.key);
      const out = field.parentElement!.querySelector("output")!;
      const old = numberText(original.value);
      const current = next && next.unit === original.unit ? numberText(next.value) : undefined;
      const changed = current !== undefined && old !== current;
      out.classList.toggle("changed", changed);
      out.value = result && current === undefined ? "—"
        : `${changed ? old + " → " : ""}${current ?? old} ${original.unit}`;
    }
    if (hint) hint.textContent = t(result ? "编辑前 → 试算值" : "当前值为编辑前的数值");
    const variables = new Map(result?.variables.map(v => [v.name, v.value]));
    for (const row of form.querySelectorAll(".design-vars > div")) {
      const value = variables.get(row.querySelector("input")!.value.trim());
      const out = row.querySelector("output")!;
      out.hidden = value === undefined;
      out.value = value === undefined ? "" : numberText(value);
    }
    summary.hidden = !result;
    if (result) {
      const delta = (result.deltaVolume > 0 ? "+" : "") + numberText(result.deltaVolume);
      const source = result.exact ? "OCCT" : result.source === "empty" ? t("无实体") : t("估算");
      summary.querySelector<HTMLElement>("[data-trial-name]")!.textContent = result.name;
      summary.querySelector<HTMLElement>("[data-trial-bodies]")!.textContent =
        `${source} · ${t("实体数")} ${result.bodyCount}`;
      summary.querySelector<HTMLElement>("[data-trial-volume]")!.textContent =
        `${t("体积")} ${result.exact ? "" : "≈ "}${numberText(result.volume)} mm³`;
      summary.querySelector<HTMLElement>("[data-trial-delta]")!.textContent =
        `Δ ${result.deltaExact ? "" : "≈ "}${delta} mm³`;
    }
  }
  function invalidate() {
    generation++;
    status.textContent = "";
    if (!summary.hidden) evaluated();
  }
  form.addEventListener("input", event => {
    if (!(event.target instanceof Element && event.target.matches("[data-search],[data-driven]"))) invalidate();
  });
  const search = form.querySelector<HTMLInputElement>("[data-search]");
  if (search) {
    const onlyDriven = form.querySelector<HTMLInputElement>("[data-driven]")!;
    const count = form.querySelector<HTMLOutputElement>("[data-count]")!;
    const refresh = () => {
      const matches = parameterFilter(search.value, onlyDriven.checked);
      let visible = 0;
      for (const [index, input] of fields.entries()) {
        const show = matches(state.parameters[index]!, input.value);
        input.parentElement!.hidden = !show;
        if (show) visible++;
      }
      count.value = `${visible} / ${fields.length}`;
    };
    search.oninput = refresh;
    search.onkeydown = event => {
      if (event.key === "Enter" && !event.isComposing) event.preventDefault();
    };
    onlyDriven.onchange = refresh;
    // A filtered-out required cell still participates in the transaction.
    // Reveal it before the browser focuses the invalid field.
    form.addEventListener("invalid", event => {
      if (event.target instanceof HTMLInputElement && event.target.matches("[data-param]")) {
        search.value = "";
        onlyDriven.checked = false;
        refresh();
      }
    }, true);
    refresh();
  }
  const table = form.querySelector("textarea");
  if (table) {
    table.value = csv.replace(/^\uFEFF/, "");
    form.querySelector<HTMLButtonElement>("[data-load-csv]")!.onclick = async () => {
      try {
        const source = await actions.openCSV();
        if (source && dialog.open && !committing) {
          invalidate();
          table.value = source.replace(/^\uFEFF/, "");
        }
      } catch (err) { status.textContent = String(err); }
    };
  }
  const vars = form.querySelector<HTMLElement>(".design-vars");
  const addVariable = (key = "", expr = "") => {
    if (!vars) return;
    const row = document.createElement("div");
    row.innerHTML = `<input aria-label="${escapeHTML(t("变量名"))}" placeholder="${escapeHTML(t("变量名"))}" required maxlength="128" spellcheck="false">
      <span>=</span><input aria-label="${escapeHTML(t("变量表达式"))}" placeholder="${escapeHTML(t("表达式或数值"))}" required spellcheck="false">
      <output hidden></output><button type="button" aria-label="${escapeHTML(t("删除变量"))}">✕</button>`;
    const inputs = row.querySelectorAll("input");
    inputs[0]!.value = key;
    inputs[1]!.value = expr;
    row.querySelector("button")!.onclick = () => { invalidate(); row.remove(); };
    vars.appendChild(row);
    if (!key) inputs[0]!.focus();
  };
  if (vars) {
    for (const v of state.variables) addVariable(v.name, v.expression);
    form.querySelector<HTMLButtonElement>("[data-add]")!.onclick = () => { invalidate(); addVariable(); };
  }
  for (const b of dialog.querySelectorAll<HTMLButtonElement>("[data-cancel]")) {
    b.onclick = () => { if (!committing) dialog.close(); };
  }
  dialog.oncancel = e => { if (committing) e.preventDefault(); };
  dialog.onclose = () => dialog.remove();

  function collectChange(): DesignChange {
    const change: DesignChange = { action: mode, id: active.id };
    if (table) change.csv = table.value;
    if (vars) {
      change.name = form.querySelector<HTMLInputElement>('[name="name"]')!.value.trim();
      if (!change.name) throw new Error(t("请输入配置名称"));
      const values = new Map(state.variables.map(v => [v.name, ""]));
      const used = new Set<string>();
      for (const row of vars.children) {
        const [key, expr] = [...row.querySelectorAll("input")].map(input => input.value.trim());
        if (!key || !expr || used.has(key)) throw new Error(t("请检查变量名是否重复，变量名和表达式不能为空"));
        used.add(key);
        values.set(key, expr);
      }
      change.variables = Object.fromEntries(values);
      change.parameters = Object.fromEntries(fields
        .filter(input => input.value.trim() !== state.parameters[Number(input.dataset.param)]!.expression)
        .map(input => [state.parameters[Number(input.dataset.param)]!.key, input.value.trim()]));
      change.suppressed = Object.fromEntries([...form.querySelectorAll<HTMLInputElement>("[data-suppress]")].map(input =>
        [snap.features[Number(input.dataset.suppress)]!.id, input.checked]));
    }
    return change;
  }

  async function run(commit: boolean) {
    if (submit.disabled || !form.reportValidity()) return;
    invalidate();
    const stamp = generation;
    committing = commit;
    submit.disabled = preview.disabled = true;
    const section = form.querySelector("section")!;
    section.inert = commit;
    try {
      const change = collectChange();
      status.textContent = t("正在试算…");
      if (commit) {
        await actions.change(change);
        dialog.close();
      } else {
        const result = await actions.preview(change);
        if (stamp !== generation || !dialog.open) return;
        status.textContent = "";
        evaluated(result);
      }
    } catch (err) {
      if (stamp === generation && dialog.open) status.textContent = t(String(err).replace(/^Error: /, ""));
    } finally {
      section.inert = committing = submit.disabled = preview.disabled = false;
    }
  }
  preview.onclick = () => void run(false);
  form.onsubmit = event => {
    event.preventDefault();
    void run(true);
  };
  document.body.append(dialog);
  dialog.showModal();
  form.querySelector<HTMLInputElement>('input[name="name"]')?.select();
  return dialog;
}
