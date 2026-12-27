import type { ComponentPropertyPatch, ComponentView } from "./mygo";
import { escapeHTML, type ContextMenuItem } from "./ui";

export const COMP_COLOR_SWATCHES = ["#b7c3cf", "#dfc068", "#4b8fd6", "#e57845", "#56a36c", "#9b7bd4", "#d9e2ec"];

// Convenience starting values. The density field remains editable.
const presets = [
  ["合金钢", 7850], ["不锈钢", 8000], ["铝合金", 2700], ["黄铜", 8500],
  ["紫铜", 8960], ["钛合金", 4430], ["ABS", 1050],
] as const;

export function componentPropertyItems(comp: ComponentView): ContextMenuItem[] {
  if (comp.patternId) return [];
  return [
    { id: "properties", label: "零部件属性…", icon: "material", disabled: comp.rigid || comp.flexible,
      reason: "请在源装配中编辑零件属性后更新快照" },
    { id: "excludeFromBom", label: "从材料明细表中排除", checked: !!comp.excludeFromBom },
  ];
}

export function showComponentProperties(comp: ComponentView, copies: number,
    submit: (patch: ComponentPropertyPatch) => Promise<void>) {
  if (document.querySelector("dialog[open]")) return;
  const dialog = document.createElement("dialog");
  dialog.className = "design-dialog component-properties";
  dialog.setAttribute("aria-labelledby", "cp-title");
  dialog.innerHTML = `<form>
    <header><strong id="cp-title">零部件属性</strong>
      <button type="button" data-close aria-label="关闭">×</button></header>
    <section>
      <div class="cp-summary"><i aria-hidden="true"></i><div>
        <strong>${escapeHTML(comp.name)}</strong>
        <span>${escapeHTML(comp.configurationName || "当前配置")}${copies ? `　·　含 ${copies} 个阵列副本` : ""}</span>
      </div></div>
      <fieldset><legend>材料与质量</legend>
        <label>参考材料<select name="preset">
          <option value="">自定义</option>
          ${presets.map(([m,d]) => `<option value="${m}">${m}　${d} kg/m³</option>`).join("")}
        </select></label>
        <label>材料名称<input name="material" autocomplete="off" placeholder="未指定材料" autofocus></label>
        <label>密度 <span class="cp-unit"><input type="number" name="density" min="0" required step="any">kg/m³</span></label>
        <div class="cp-mass"><span>单件估算质量</span><output name="estimate"></output></div>
      </fieldset>
      <fieldset><legend>明细表与外观</legend>
        <label>零件说明<input name="description" autocomplete="off" placeholder="用于工程图明细表"></label>
        <label>颜色 <span class="cp-color">
          <input type="color" name="picker" aria-label="选取颜色">
          <input name="color" aria-label="十六进制颜色" placeholder="默认" autocomplete="off" spellcheck="false">
          <button type="button" data-default>默认</button>
        </span></label>
        <div class="cp-swatches">${COMP_COLOR_SWATCHES.map(col =>
          `<button type="button" data-color="${col}" style="background:${col}" aria-label="颜色 ${col}" title="${col}"></button>`).join("")}</div>
        <div class="cp-options">
          <label class="cp-transparent"><input type="checkbox" name="transparent">半透明显示</label>
          <label class="cp-transparent"><input type="checkbox" name="excludeFromBom">从材料明细表中排除</label>
        </div>
      </fieldset>
      <p>仅修改当前实例及其阵列副本。参考密度可调整，估算质量按显示网格计算。精确值请用「评估 → 精确几何」。</p>
    </section>
    <footer><span role="alert"></span><button type="submit" class="design-primary">确定</button><button type="button" data-close>取消</button></footer>
  </form>`;
  const form = dialog.querySelector("form")!;
  const input = (name:string) => form.elements.namedItem(name) as HTMLInputElement;
  const preset = form.elements.namedItem("preset") as HTMLSelectElement;
  const material = input("material"), density = input("density"), description = input("description");
  const color = input("color"), picker = input("picker"), transparent = input("transparent");
  const estimate = form.querySelector("output")!, swatch = form.querySelector("i")!;
  const alert = form.querySelector<HTMLElement>("[role=alert]")!;
  const ok = form.querySelector<HTMLButtonElement>("button[type=submit]")!;
  const originalColor = comp.defaultColor ? "" : comp.color;
  material.value = comp.material || "";
  density.value = String(comp.density || 7850);
  description.value = comp.description || "";
  color.value = originalColor;
  transparent.checked = comp.transparent;
  const exclude = input("excludeFromBom");
  exclude.checked = !!comp.excludeFromBom;

  function update() {
    alert.textContent = "";
    const rho = density.valueAsNumber;
    density.setCustomValidity(rho > 0 ? "" : "请输入大于零的密度");
    const kg = comp.volume * rho * 1e-9;
    estimate.value = kg > 0 && Number.isFinite(kg) ? `≈ ${Number(kg.toPrecision(6))} kg` : "—";
    preset.value = presets.find(([m,d]) => m === material.value && d === rho)?.[0] || "";
    const hex = color.value.trim().toLowerCase();
    const valid = /^#[0-9a-f]{6}$/.test(hex);
    color.setCustomValidity(!hex || valid ? "" : "请输入 # 开头的六位十六进制颜色");
    swatch.style.backgroundColor = picker.value = valid ? hex : "#b7c3cf";
    swatch.style.opacity = transparent.checked ? "0.35" : "1";
    form.querySelectorAll<HTMLButtonElement>("[data-color]").forEach(b =>
      b.setAttribute("aria-pressed",String(b.dataset.color === hex)));
  }

  preset.onchange = () => {
    const chosen = presets.find(([m]) => m === preset.value);
    if (chosen) {
      material.value = chosen[0];
      density.value = String(chosen[1]);
      update();
    } else {
      material.focus();
      material.select();
    }
  };
  for (const field of [material,density,description,transparent,color]) field.oninput = update;
  picker.oninput = () => { color.value = picker.value; update(); };
  form.querySelectorAll<HTMLButtonElement>("[data-default],[data-color]").forEach(b => {
    b.onclick = () => { color.value = b.dataset.color || ""; update(); };
  });
  form.querySelectorAll<HTMLButtonElement>("[data-close]").forEach(b => b.onclick = () => {
    if (!ok.disabled) dialog.close();
  });
  dialog.oncancel = e => { if (ok.disabled) e.preventDefault(); };
  form.onsubmit = async e => {
    e.preventDefault();
    if (ok.disabled) return;
    const patch: ComponentPropertyPatch = {};
    if (material.value !== (comp.material || "")) patch.material = material.value;
    if (description.value !== (comp.description || "")) patch.description = description.value;
    if (density.valueAsNumber !== (comp.density || 7850)) patch.density = density.valueAsNumber;
    if (color.value.trim().toLowerCase() !== originalColor) patch.color = color.value.trim();
    if (transparent.checked !== comp.transparent) patch.transparent = transparent.checked;
    if (exclude.checked !== !!comp.excludeFromBom) patch.excludeFromBom = exclude.checked;
    if (!Object.keys(patch).length) return dialog.close();
    ok.disabled = true;
    try {
      await submit(patch);
      dialog.close();
    } catch (err) {
      alert.textContent = err instanceof Error ? err.message : String(err);
      ok.disabled = false;
    }
  };
  dialog.onclose = () => dialog.remove();
  document.body.appendChild(dialog);
  update();
  dialog.showModal();
}
