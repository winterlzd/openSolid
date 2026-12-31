import type { DesignChange, DesignState, Snapshot } from "./mygo";
import { escapeHTML, icon } from "./ui";
import { t } from "./i18n";
import { dimensionLabel, parameterFilter } from "./design_parameters";

type EditorMode = "create" | "set" | "delete" | "import_csv";
type DesignActions = {
  change(change: DesignChange): Promise<void>;
  currentCSV(): Promise<string>;
  openCSV(): Promise<string>;
  exportCSV(): Promise<void>;
  onError(error: unknown): void;
};

const numberText = (n: number) => Number(n.toPrecision(10)).toString();

export function renderConfigPanel(host: HTMLElement, snap: Snapshot, actions: DesignActions, editing: boolean) {
  const state = snap.design;
  if (snap.docType !== "part" || !state) {
    host.innerHTML = '<div class="property"><div class="pm-body">请选择零件文档以管理零件配置。</div></div>';
    return;
  }
  const blocked = !!snap.sketch || !!snap.rollbackAfter || editing;
  const disabled = blocked ? "disabled" : "";
  const driven = state.parameters.filter(p => p.driven);
  host.innerHTML = `<div class="property design-panel">
    <div class="pm-head"><div class="pm-title-row"><strong>${icon("config")} 配置管理器</strong></div></div>
    <div class="pm-body">
      <div class="design-heading">${escapeHTML(snap.title)}</div>
      <div class="design-rows">${state.configurations.map((row, index) => {
        const active = row.id === state.activeId;
        return `<button type="button" data-config="${index}" aria-pressed="${active}" ${disabled}
            title="${escapeHTML(active ? row.name + "（活动配置）" : "切换到 " + row.name)}">
          ${icon(active ? "done" : "config")}<span>${escapeHTML(row.name)}</span>
          <small>${active ? "活动" : row.suppressedCount ? "压缩 " + row.suppressedCount : ""}</small>
        </button>`;
      }).join("")}</div>
      ${blocked ? '<div class="pm-msg-box">请先完成当前编辑并将回退栏移至末尾。</div>' : ""}
      <div class="design-actions">
        <button type="button" data-action="create" ${disabled}>添加配置…</button>
        <button type="button" data-action="delete" ${blocked || state.configurations.length < 2 ? "disabled" : ""}>删除活动配置…</button>
        <button type="button" data-action="set" class="design-primary" ${disabled}>编辑配置与方程…</button>
      </div>
      <div class="design-heading">全局变量和方程</div>
      <div class="design-values">
        ${state.variables.map(v => `<span title="${escapeHTML(v.expression)}">${escapeHTML(v.name)}</span><b>${numberText(v.value)}</b>`).join("")}
        ${driven.map(p => `<span title="${escapeHTML(p.key)}">${escapeHTML(dimensionLabel(p.label))}<small>= ${escapeHTML(p.expression)}</small></span><b>${numberText(p.value)} ${p.unit}</b>`).join("")}
      </div>
      ${!state.variables.length && !driven.length ? '<div class="pm-note">可用全局变量驱动多个特征或草图尺寸。</div>' : ""}
      <div class="design-heading">设计表</div>
      <div class="design-actions">
        <button type="button" data-action="import_csv" ${disabled}>编辑或导入…</button>
        <button type="button" data-export-csv ${disabled}>导出 CSV…</button>
      </div>
      <p class="pm-note">各配置共用特征树。参数值、方程和压缩状态分别保存。切换会更新关联装配体和工程图。</p>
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
    button.onclick = () => void openEditor(button.dataset.action as EditorMode, snap, state, actions).catch(actions.onError);
  }
  host.querySelector<HTMLButtonElement>("[data-export-csv]")!.onclick = () => void actions.exportCSV().catch(actions.onError);
}

async function openEditor(mode: EditorMode, snap: Snapshot, state: DesignState, actions: DesignActions) {
  const active = state.configurations.find(c => c.id === state.activeId)!;
  const name = mode === "create" ? "" : active.name;
  const title = { create: "添加配置", set: "编辑配置与方程", delete: "删除活动配置", import_csv: "编辑设计表" }[mode];
  const dialog = document.createElement("dialog");
  dialog.className = "design-dialog";
  dialog.setAttribute("aria-labelledby", "design-title");
  const csv = mode === "import_csv" ? await actions.currentCSV() : "";
  if (document.querySelector(".design-dialog[open]")) return;
  const content = mode === "delete"
    ? `<p>删除「${escapeHTML(name)}」并切换到首个剩余配置？此操作可以撤销。</p>`
    : mode === "import_csv"
      ? `<p>提交后将用表格替换全部配置。新增行请留空 id，只保留一行 active 为 true。所有行通过试算后才会应用。</p>
         <button type="button" data-load-csv>从 CSV 文件读取…</button>
         <textarea aria-label="CSV 设计表" rows="14" spellcheck="false" wrap="off" required></textarea>
         <p>var 为变量，param 为参数，suppress 为压缩状态。长度以 mm、角度以度为单位。</p>`
      : `<label class="design-name">名称<input name="name" value="${escapeHTML(name)}" required maxlength="96" placeholder="输入配置名称"></label>
        ${mode === "create" ? `<p>从「${escapeHTML(active.name)}」复制当前参数，确定后激活新配置。</p>` : ""}
        <div class="design-subtitle"><strong>全局变量</strong><button type="button" data-add>＋ 添加变量</button></div>
        <div class="design-vars"></div>
        <p>示例　板厚 = 10mm，深度 = 板厚 * 2。支持 mm、cm、m、in、pi 和 sin、cos、tan、sqrt、abs、min、max。三角函数按度计算。</p>
        <div class="design-subtitle"><strong>${t("参数和驱动尺寸")}</strong><span>当前值为编辑前的数值</span></div>
        ${state.parameters.length ? `<div class="design-filter">
          <input type="search" data-search aria-label="${t("筛选参数")}" placeholder="${t("按名称、参数键或表达式筛选")}" spellcheck="false">
          <label><input type="checkbox" data-driven>${t("仅看方程驱动")}</label>
          <output aria-live="polite" data-count></output>
        </div>
        <div class="design-params">${state.parameters.map((p, i) => `
          <label><span>${escapeHTML(dimensionLabel(p.label))}<small>${escapeHTML(p.key)}</small></span>
            <input required data-param="${i}" aria-label="${escapeHTML(dimensionLabel(p.label))}" value="${escapeHTML(p.expression)}" spellcheck="false">
            <output>${numberText(p.value)} ${p.unit}</output>
          </label>`).join("")}</div>` : "<p>当前没有可配置的数值参数。</p>"}
        ${snap.features.length ? `<div class="design-subtitle"><strong>压缩特征</strong></div>
        <div class="design-suppress">${snap.features.map((f, i) => `
          <label><input type="checkbox" data-suppress="${i}" ${f.suppressed ? "checked" : ""}>${escapeHTML(f.name)}</label>`).join("")}</div>` : ""}`;
  dialog.innerHTML = `<form>
    <header><strong id="design-title">${title}</strong><button type="button" data-cancel aria-label="关闭">✕</button></header>
    <section>${content}</section>
    <footer><span role="alert"></span><button type="button" data-cancel>取消</button>
      <button type="submit" class="design-primary">${mode === "delete" ? "确认删除" : mode === "import_csv" ? "检查并应用" : "确定"}</button>
    </footer></form>`;
  const form = dialog.querySelector("form")!;
  const status = dialog.querySelector<HTMLElement>('[role="alert"]')!;
  const submit = form.querySelector<HTMLButtonElement>('[type="submit"]')!;
  const search = form.querySelector<HTMLInputElement>("[data-search]");
  if (search) {
    const onlyDriven = form.querySelector<HTMLInputElement>("[data-driven]")!;
    const count = form.querySelector<HTMLOutputElement>("[data-count]")!;
    const fields = [...form.querySelectorAll<HTMLInputElement>("[data-param]")];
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
        if (source) table.value = source.replace(/^\uFEFF/, "");
      } catch (err) { status.textContent = String(err); }
    };
  }
  const vars = form.querySelector<HTMLElement>(".design-vars");
  const addVariable = (key = "", expr = "") => {
    if (!vars) return;
    const row = document.createElement("div");
    row.innerHTML = `<input aria-label="变量名" placeholder="变量名" required maxlength="128" spellcheck="false">
      <span>=</span><input aria-label="变量表达式" placeholder="表达式或数值" required spellcheck="false">
      <button type="button" aria-label="删除变量">✕</button>`;
    const inputs = row.querySelectorAll("input");
    inputs[0]!.value = key;
    inputs[1]!.value = expr;
    row.querySelector("button")!.onclick = () => row.remove();
    vars.appendChild(row);
    if (!key) inputs[0]!.focus();
  };
  if (vars) {
    for (const v of state.variables) addVariable(v.name, v.expression);
    form.querySelector<HTMLButtonElement>("[data-add]")!.onclick = () => addVariable();
  }
  for (const b of dialog.querySelectorAll<HTMLButtonElement>("[data-cancel]")) {
    b.onclick = () => { if (!submit.disabled) dialog.close(); };
  }
  dialog.oncancel = e => { if (submit.disabled) e.preventDefault(); };
  dialog.onclose = () => dialog.remove();
  form.onsubmit = async event => {
    event.preventDefault();
    if (submit.disabled) return;
    submit.disabled = true;
    try {
      const change: DesignChange = { action: mode, id: active.id };
      if (table) change.csv = table.value;
      if (vars) {
        change.name = form.querySelector<HTMLInputElement>('[name="name"]')!.value.trim();
        if (!change.name) throw new Error("请输入配置名称");
        const values = new Map(state.variables.map(v => [v.name, ""]));
        const used = new Set<string>();
        for (const row of vars.children) {
          const [key, expr] = [...row.querySelectorAll("input")].map(input => input.value.trim());
          if (!key || !expr || used.has(key)) throw new Error("请检查变量名是否重复，变量名和表达式不能为空");
          used.add(key);
          values.set(key, expr);
        }
        change.variables = Object.fromEntries(values);
        change.parameters = Object.fromEntries([...form.querySelectorAll<HTMLInputElement>("[data-param]")]
          .filter(input => input.value.trim() !== state.parameters[Number(input.dataset.param)]!.expression)
          .map(input => [state.parameters[Number(input.dataset.param)]!.key, input.value.trim()]));
        change.suppressed = Object.fromEntries([...form.querySelectorAll<HTMLInputElement>("[data-suppress]")].map(input =>
          [snap.features[Number(input.dataset.suppress)]!.id, input.checked]));
      }
      status.textContent = "正在试算…";
      await actions.change(change);
      dialog.close();
    } catch (err) {
      status.textContent = String(err).replace(/^Error: /, "");
      submit.disabled = false;
    }
  };
  document.body.append(dialog);
  dialog.showModal();
  form.querySelector<HTMLInputElement>('input[name="name"]')?.select();
}
