import { nativeCanvas, nativeDialog, syncNative } from "./native_workspace";
import type { DimensionTolerance, DrawingDimension } from "./mygo";
import { showContextMenu } from "./ui";

type DimensionActions = {
  editTolerance(id: string): void;
  reattachDimension(id: string): void;
  deleteDimension(id: string): void;
};

export function dimensionMenu(id: string, x: number, y: number, actions: DimensionActions) {
  showContextMenu([
    { id: "tolerance", label: "公差与精度…", icon: "dimension" },
    { id: "reattach", label: "重新关联尺寸…", icon: "dimension" },
    { id: "delete", label: "删除尺寸", icon: "trash", danger: true },
  ], x, y, (action) => {
    if (action === "tolerance") actions.editTolerance(id);
    else if (action === "reattach") actions.reattachDimension(id);
    else if (action === "delete") actions.deleteDimension(id);
  });
}

export function showToleranceEditor(
  dim: DrawingDimension,
  preview: (rule: DimensionTolerance) => Promise<string>,
  commit: (rule: DimensionTolerance) => Promise<void>,
) {
  if (document.querySelector(".tolerance-dialog[open]")) return;
  if(nativeCanvas){
    void (async()=>{
      const choice=await nativeDialog("公差与精度","",["none","precision","symmetric","deviation","limits"].map((id,i)=>({id,label:["无公差","仅精度","对称公差","上下偏差","极限尺寸"][i]!})));
      if(!choice.id)return;
      const rule:DimensionTolerance={kind:choice.id,upper:0};
      for(const field of ["precision","upper","lower"] as const){
        if(choice.id==="none"||field==="upper"&&choice.id==="precision"||field==="lower"&&!["deviation","limits"].includes(choice.id))continue;
        const result=await nativeDialog({precision:"小数位数",upper:"上偏差",lower:"下偏差"}[field],"",undefined,field==="precision"?"2":"0");
        if(!result.id||!Number.isFinite(+result.value))return;
        rule[field]=+result.value;
      }
      if((await nativeDialog("确认公差",await preview(rule))).id)await commit(rule);
    })().catch(e=>syncNative("notice",String(e)));return;
  }
  const dialog = document.createElement("dialog");
  dialog.className = "design-dialog tolerance-dialog";
  dialog.setAttribute("aria-label", "公差与精度");
  const units = dim.kind === "angle" ? "°" : "mm";
  const source = dim.status === "linked" ? "关联模型" : dim.status === "local" ? "仅随视图" : "引用失效";
  dialog.innerHTML = `<form novalidate>
    <header><strong>公差与精度</strong><button type="button" data-close aria-label="关闭">×</button></header>
    <section>
      <div class="design-subtitle"><strong>公称尺寸　${Number(dim.value.toFixed(6))} ${units}</strong><span>${source}</span></div>
      <output aria-label="标注预览" aria-live="polite"></output>
      <label>公差类型<select name="kind">
        <option value="none">无公差</option><option value="precision">仅设置精度</option>
        <option value="symmetric">对称公差</option><option value="deviation">上下偏差</option><option value="limits">极限尺寸</option>
      </select></label>
      <label><span data-upper-name>上偏差</span><input name="upper" type="number" step="any"></label>
      <label>下偏差 (${units})<input name="lower" type="number" step="any"></label>
      <label>小数位数<select name="precision"><option value="">自动</option>
        ${Array.from({length:7},(_,i)=>`<option value="${i}">${i} 位</option>`).join("")}
      </select></label>
      <p data-help></p><p data-legacy hidden></p>
    </section>
    <footer><span role="alert"></span><button type="button" data-close>取消</button>
      <button class="design-primary" type="submit" disabled>确定</button></footer>
  </form>`;
  const form = dialog.querySelector("form")!;
  const kind = form.querySelector<HTMLSelectElement>('[name="kind"]')!;
  const precision = form.querySelector<HTMLSelectElement>('[name="precision"]')!;
  const upper = form.querySelector<HTMLInputElement>('[name="upper"]')!;
  const lower = form.querySelector<HTMLInputElement>('[name="lower"]')!;
  const upperName = form.querySelector<HTMLElement>("[data-upper-name]")!;
  const help = form.querySelector<HTMLElement>("[data-help]")!;
  const error = form.querySelector<HTMLElement>('[role="alert"]')!;
  const ok = form.querySelector<HTMLButtonElement>('[type="submit"]')!;
  const output = form.querySelector("output")!;
  const legacy = form.querySelector<HTMLElement>("[data-legacy]")!;
  const original = dim.limits;
  kind.value = original?.kind ?? "none";
  precision.value = String(original?.precision ?? "");
  upper.value = String(original && original.kind !== "precision" ? original.upper : 0.1);
  lower.value = String(original?.lower ?? (original?.kind === "deviation" || original?.kind === "limits" ? 0 : -0.1));
  if (dim.tolerance) {
    legacy.textContent = `旧版公差「${dim.tolerance}」将在确定时替换，选择无公差可清除。`;
    legacy.hidden = false;
  }
  let generation = 0;
  let pending: DimensionTolerance | null = null;
  let saving = false;
  const message = (e: unknown) => e instanceof Error ? e.message : String(e);
  async function refresh() {
    const seq = ++generation;
    ok.disabled = true;
    error.textContent = "";
    output.textContent = "…";
    pending = null;
    const k = kind.value;
    const useUpper = k !== "none" && k !== "precision";
    const useLower = k === "deviation" || k === "limits";
    upper.closest("label")!.hidden = !useUpper;
    lower.closest("label")!.hidden = !useLower;
    precision.closest("label")!.hidden = k === "none";
    precision.options[0]!.disabled = k === "precision";
    if (k === "precision" && precision.value === "") precision.value = "2";
    upperName.textContent = (k === "symmetric" ? "± 公差" : "上偏差") + ` (${units})`;
    help.textContent = useLower
      ? "填写相对公称尺寸的有符号偏差。模型尺寸变化时，极限尺寸随之更新。"
      : k === "symmetric" ? "填入非负值。自动精度保留有效小数，最多六位。"
      : "显示精度只影响标注，不改变模型尺寸。";
    const rule: DimensionTolerance = {kind:k,upper:useUpper ? upper.valueAsNumber : 0};
    if (useLower) rule.lower = lower.valueAsNumber;
    if (k !== "none" && precision.value !== "") rule.precision = Number(precision.value);
    try {
      if (!Number.isFinite(rule.upper) || !Number.isFinite(rule.lower ?? 0)) throw new Error("请填入数值");
      const text = await preview(rule);
      if (seq !== generation || !dialog.open) return;
      output.textContent = text;
      pending = rule;
      ok.disabled = false;
    } catch (e) {
      if (seq !== generation) return;
      output.textContent = "—";
      error.textContent = message(e);
    }
  }
  form.oninput = () => { if (!saving) void refresh(); };
  form.onsubmit = async event => {
    event.preventDefault();
    if (saving || !pending || ok.disabled) return;
    saving = true;
    ok.disabled = true;
    form.inert = true;
    try { await commit(pending); dialog.close(); }
    catch (e) { error.textContent = message(e); form.inert = false; saving = false; ok.disabled = false; }
  };
  dialog.oncancel = event => { if (saving) event.preventDefault(); };
  dialog.onclose = () => { ++generation; dialog.remove(); };
  form.querySelectorAll<HTMLButtonElement>("[data-close]").forEach(b => b.onclick = () => dialog.close());
  document.body.appendChild(dialog);
  dialog.showModal();
  kind.focus();
  void refresh();
}
