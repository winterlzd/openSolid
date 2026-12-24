import { Solid, type SheetSpec } from "./mygo";
import { bendRule, type BendRule } from "./cad_transport";

const modes = [
  ["", "全局 K"], ["k", "局部 K"], ["allowance", "折弯余量"], ["deduction", "折弯扣除"],
] as const;

export function bendModeLabel(mode: string, inherited = false): string {
  return modes.find(([m]) => m === (inherited ? "" : mode))?.[1] ?? "未知";
}

export function bendRows(spec: Omit<SheetSpec, "bendRules"> & { bendRules: BendRule[] }, unit: string, valueInUnits: (mm: number) => number) {
  const angles=[...spec.angles,...(spec.sideFlanges??[]).map(s=>s.angle)];
  if (!angles.length) return "";
  return `<div class="pm-group">
    <div class="pm-group-hd">逐弯补偿</div>
    <div class="pm-group-body">
      <div class="sheet-bend-rows">
      ${angles.map((angle,i) => {
        const rule = spec.bendRules?.[i];
        const mode = rule?.mode ?? "";
        const value = rule?.value ?? 0;
        const length = mode === "allowance" || mode === "deduction";
        return `<span class="${angle>0?"sheet-up":"sheet-down"}" title="${angle}°">${i+1}${angle>0?"↑":"↓"}</span>
          <select data-bend-mode="${i}" aria-label="折弯 ${i+1} 补偿方式">
            ${modes.filter(([m])=>m!=="deduction"||Math.abs(angle)<180).map(([m,title])=>`<option value="${m}" ${m===mode?"selected":""}>${title}</option>`).join("")}
          </select>
          <input type="number" step="any" data-bend-value="${i}" aria-label="折弯 ${i+1} 补偿值"
            ${mode?"required":"disabled"} value="${length?valueInUnits(value):mode?value:spec.kFactor}">
          <span>${length?unit:"K"}</span>`;
      }).join("")}
      </div>
      <div class="sheet-steps">
        <button type="button" data-import-bends>读入折弯表…</button>
        <button type="button" data-reset-bends ${spec.bendRules?.some(b=>b.mode)?"":"disabled"}>全部用全局 K</button>
      </div>
      <p class="pm-note">余量为中性层弧长，扣除按外侧虚尖计算。补偿只改变展开尺寸。</p>
      <div role="alert" class="sheet-rule-error"></div>
    </div>
  </div>`;
}

// Reading or pasting a table never commits a feature. The surrounding
// PropertyManager keeps preview, cancel and undo identical to a manual edit.
export function openBendImport(root: HTMLElement, spec: SheetSpec, accept: (rules: BendRule[]) => void) {
  if (document.querySelector("dialog[open]")) return;
  const dialog=document.createElement("dialog");
  dialog.className="design-dialog bend-import";
  dialog.setAttribute("aria-label","读入折弯表");
  dialog.innerHTML=`<form>
    <header><strong>读入折弯表</strong><button type="button" data-close aria-label="关闭">×</button></header>
    <section>
      <p>使用「展开图」导出的 CSV。修改 rule_mode 和 rule_value 两列后，选择文件或在下面粘贴整张表。</p>
      <p>global 沿用全局 K，数值留空。k 输入 0–1，allowance 和 deduction 以毫米计。</p>
      <textarea rows="8" spellcheck="false" required aria-label="折弯表 CSV" placeholder="bend,thickness_mm,width_mm,…"></textarea>
      <button type="button" data-read>选择 CSV 文件…</button>
    </section>
    <footer><span role="alert"></span><button class="design-primary" type="submit">应用到预览</button><button type="button" data-close>取消</button></footer>
  </form>`;
  const input=dialog.querySelector("textarea")!;
  const error=dialog.querySelector("[role=alert]")!;
  const run=async (op:()=>Promise<void>)=>{
    const buttons=dialog.querySelectorAll<HTMLButtonElement>("[data-read],[type=submit]");
    buttons.forEach(b=>b.disabled=true);
    input.readOnly=true;
    error.textContent="";
    try { await op(); }
    catch(err) { error.textContent=err instanceof Error?err.message:String(err); }
    finally { input.readOnly=false; buttons.forEach(b=>b.disabled=false); }
  };
  dialog.querySelectorAll<HTMLButtonElement>("[data-close]").forEach(b=>b.onclick=()=>dialog.close());
  dialog.querySelector<HTMLButtonElement>("[data-read]")!.onclick=()=>void run(async()=>{
    const data=await Solid.readBendTable();
    if (data) input.value=data;
  });
  dialog.querySelector("form")!.onsubmit=e=>{
    e.preventDefault();
    void run(async()=>{
      const rules=(await Solid.parseBendTable(spec,input.value)).map(bendRule);
      if (!dialog.open) return;
      if (!root.isConnected) throw new Error("钣金参数已更新，请重新读入");
      dialog.close();
      accept(rules);
    });
  };
  dialog.onclose=()=>dialog.remove();
  document.body.appendChild(dialog);
  dialog.showModal();
}
