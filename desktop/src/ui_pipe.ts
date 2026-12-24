import type { FeatureInput, PipeInfo, Snapshot } from "./mygo";
import { escapeHTML, fromUserUnit, unitLabel, type UnitSystem } from "./ui_values";
import type { FeatureDraft, FeaturePanelHandlers } from "./ui";

export function pipeInput(d: FeatureDraft, input: FeatureInput): FeatureInput {
  return {...input, sketchId:"", sourceFeature:"", depth:0, depth2:0, endCondition:undefined,
    bendRadius:d.bendRadius, merge:d.op==="boss" && d.merge, thinThickness:undefined, diameter:0};
}

export function renderPipeFields(body: HTMLElement, snap: Snapshot, d: FeatureDraft, units: UnitSystem, h: FeaturePanelHandlers) {
  const u = unitLabel(units);
  const auto = !!d.bendRadius;
  const hollow = d.thickness !== 0;
  const root = document.createElement("div");
  root.className = "surface-fields";
  const group = (name:string, html:string) =>
    `<div class="pm-group"><div class="pm-group-hd">${name}</div><div class="pm-group-body">${html}</div></div>`;
  const field = (id:string, label:string, mm:number) =>
    `<div class="pm-row"><label for="pipe-${id}">${label}</label>
       <input type="number" id="pipe-${id}" required step="any" min="0"
         value="${mm>0 ? Number((mm/fromUserUnit(1,units)).toPrecision(12)) : ""}"><span class="unit">${u}</span></div>`;
  const options = snap.sketches.map(s => `<option value="${escapeHTML(s.id)}" ${s.id===d.pathSketchId?"selected":""}>${escapeHTML(s.name)} · ${escapeHTML(s.support)}</option>`).join("");
  root.innerHTML = group("扫描路径", `<div class="pm-row"><select id="f-path" aria-label="扫描路径">${options}</select></div>
    <label class="pm-check"><input id="pipe-auto" type="checkbox" ${auto?"checked":""}>折线自动弯曲</label>
    ${auto ? field("bend","弯曲半径",d.bendRadius!) : ""}
    <p class="pm-note">${auto?"沿直线草图生成相切弯头。中心线半径需大于外半径。":"选择整圆或首尾相接的相切直线、圆弧。折线请启用自动弯曲。"}</p>`)
    + group("圆形截面", `<div class="pm-row"><label for="pipe-mode">截面</label><select id="pipe-mode">
       <option value="rod" ${!hollow?"selected":""}>实心圆棒</option><option value="tube" ${hollow?"selected":""}>空心管</option></select></div>
       ${field("od","外径",2*d.radius)}${hollow?field("wall","壁厚",d.thickness):""}
       ${d.op==="boss" ? `<label class="pm-check"><input type="checkbox" id="f-merge" ${d.merge?"checked":""}>合并结果</label>`:""}`)
    + group(d.op==="cut"?"切除工具体":"扫描结果（布尔运算前）",`<div id="pipe-preview" aria-live="polite">${d.previewVisible===false?"实时预览已关闭":"正在计算…"}</div>`);
  body.appendChild(root);
  const input = (id:string) => root.querySelector<HTMLInputElement>("#pipe-"+id);
  const mm = (el:HTMLInputElement) => el.valueAsNumber>0 && el.validity.valid ? fromUserUnit(el.valueAsNumber,units) : -1;
  const radius = () => mm(input("od")!)/2;
  input("mode")!.addEventListener("change", () => h.update({thickness:input("mode")!.value==="rod"?0:Math.max(.01,radius()/4)}));
  input("auto")!.addEventListener("change", () => h.update({bendRadius:input("auto")!.checked?Math.max(1,3*radius()):0}));
  for (const id of ["od","wall","bend"]) {
    const el = input(id);
    if (!el) continue;
    el.addEventListener("input", () => {
      const value = mm(el);
      h.update(id==="od"?{radius:value/2}:id==="wall"?{thickness:value}:{bendRadius:value},true);
    });
  }
}

export function refreshPipePreview(info: PipeInfo | undefined, d: FeatureDraft, units: UnitSystem) {
  const el = document.querySelector<HTMLElement>("#pipe-preview");
  if (!el) return;
  if (!info) { el.textContent = d.previewVisible===false ? "实时预览已关闭" : "无有效预览"; return; }
  const u = unitLabel(units);
  const display = (value:number, power=1) => Number((value/fromUserUnit(1,units)**power).toPrecision(7));
  const inner = 28*info.innerRadius/d.radius;
  el.innerHTML = `<div class="hole-preview">
    <svg viewBox="0 0 70 72" aria-label="扫描截面示意图">
      <circle cx="35" cy="36" r="28" fill="#f3cc7e" stroke="#775324"/>
      ${inner>0?`<circle cx="35" cy="36" r="${inner}" fill="white" stroke="#775324"/>`:""}
      <path d="M35 2V70 M2 36H68" fill="none" stroke="#306b98" stroke-dasharray="9 2 2 2"/>
    </svg>
    <div>${info.closed?"闭合":"开放"} · ${info.bends} 段圆弧<br>${inner>0?`内径 ${display(info.innerRadius*2)} ${u}`:"实心截面"}</div>
    </div><div class="datum-report">中心线 ${display(info.length)} ${u}<br>表面积 ${display(info.area,2)} ${u}²<br>体积 ${display(info.volume,3)} ${u}³</div>`;
}
