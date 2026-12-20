import type { FinishSpec } from "./cad_transport";
import { escapeHTML } from "./ui";

const removals = {any:"任意加工", required:"去除材料", prohibited:"不去除材料"};
const lays = {
  "":"未指定", parallel:"平行  =", perpendicular:"垂直  ⊥", crossed:"交叉  X", multi:"多向  M",
  circular:"同心圆  C", radial:"放射  R", particulate:"颗粒  P",
};

function options(rows:Record<string,string>, selected:string) {
  return Object.entries(rows).map(([value,name]) =>
    `<option value="${value}" ${value===selected?"selected":""}>${name}</option>`).join("");
}

// Roughness is specified in micrometres even when the model uses inches.
// The drawing's machining allowance is a separate millimetre quantity.
export function finishFields(s?:FinishSpec) {
  const param = s?.parameter ?? "Ra", precision = s?.precision ?? 1;
  return `<div class="pm-row"><label for="finish-removal">加工方式</label>
    <select id="finish-removal">${options(removals,s?.removal ?? "required")}</select></div>
    <div class="pm-row"><label for="finish-parameter">参数</label>
    <select id="finish-parameter">${options({Ra:"Ra",Rz:"Rz",Rq:"Rq",Rt:"Rt"},param)}</select></div>
    <div class="pm-row"><label for="finish-value">上限</label>
    <input id="finish-value" type="number" step="any" min="0.0001" max="100000" value="${s?.value ?? 1.6}" required><span class="unit">µm</span></div>
    <div class="pm-row"><label for="finish-lower">下限</label>
    <input id="finish-lower" type="number" step="any" min="0.0001" value="${s?.lower ?? ""}" placeholder="可选"><span class="unit">µm</span></div>
    <div class="pm-row"><label for="finish-precision">小数位数</label>
    <select id="finish-precision">${[0,1,2,3,4].map(n=>`<option ${precision===n?"selected":""}>${n}</option>`).join("")}</select></div>
    <div class="pm-row"><label for="finish-process">工艺</label>
    <input id="finish-process" type="text" maxlength="20" placeholder="如 精磨" value="${escapeHTML(s?.process ?? "")}"></div>
    <div class="pm-row"><label for="finish-lay">纹理方向</label><select id="finish-lay">${options(lays,s?.lay ?? "")}</select></div>
    <div class="pm-row"><label for="finish-allowance">加工余量</label>
    <input id="finish-allowance" type="number" min="0" max="1000" step="any" value="${s?.allowance ?? ""}" placeholder="可选"><span class="unit">mm</span></div>
    <label class="pm-check"><input id="finish-around" type="checkbox" ${s?.allAround?"checked":""}>全周</label>`;
}

export function updateFinishFields(root:HTMLElement) {
  const removal = root.querySelector<HTMLSelectElement>("#finish-removal")!.value;
  const allowance = root.querySelector<HTMLInputElement>("#finish-allowance")!;
  allowance.disabled = removal !== "required";
  allowance.closest<HTMLElement>(".pm-row")!.hidden = allowance.disabled;
}

export function finishInput(root:HTMLElement):FinishSpec {
  const field = (name:string)=>root.querySelector<HTMLInputElement>("#finish-"+name)!;
  const numeric = (name:string) => {
    const el=field(name);
    if (el.disabled) return;
    if (el.validity.badInput) throw new Error("请填写有效数值");
    if (!el.value) return;
    if (!Number.isFinite(el.valueAsNumber)) throw new Error("请填写有效数值");
    return el.valueAsNumber;
  };
  const value=numeric("value");
  if (value===undefined) throw new Error("请输入粗糙度上限");
  return {
    removal:field("removal").value, parameter:field("parameter").value, value,
    lower:numeric("lower"), precision:Number(field("precision").value),
    process:field("process").value.trim(), lay:field("lay").value,
    allowance:numeric("allowance"), allAround:field("around").checked,
  };
}
