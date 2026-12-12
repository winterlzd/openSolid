import type { BodyView, FeatureInput, Snapshot } from "./mygo";
import { escapeHTML, fromUserUnit, planeName, unitLabel, type FeatureDraft, type FeaturePanelHandlers, type UnitSystem } from "./ui";

const tools: Record<string, string> = { "surface:extrude": "surfaceExtrude", "surface:loft": "surfaceLoft", "surface:trim": "surfaceTrim" };

export function surfaceUnavailable(snap: Snapshot, cmd: string): string {
  if (snap.docType !== "part" || snap.sketch) return "请切换到零件并退出草图";
  if (cmd === "surface:trim") return snap.surfaces?.length ? "" : "请先创建或导入曲面";
  if (cmd === "surface:loft" && snap.sketches.length < 2) return "放样需要至少两个不同平面上的截面草图";
  return snap.sketches.length ? "" : "请先绘制一个开放或闭合的截面";
}

export function surfaceDraft(snap: Snapshot, cmd: string, selected: string[]): Partial<FeatureDraft> {
  const err = surfaceUnavailable(snap,cmd);
  if (err) throw new Error(err);
  const kind = tools[cmd]!;
  const sketches = snap.sketches.map(sk => sk.id);
  const picked = selected.filter(k => k.startsWith("sketch:")).map(k => k.slice(7)).filter(id => sketches.includes(id));
  const ids = [...picked, ...sketches.filter(id => !picked.includes(id))];
  const sheet = snap.surfaces?.find(s => selected.includes("surface:" + s.featureId) || selected.includes("feature:" + s.featureId));
  const plane = selected.find(k => k.startsWith("plane:") || k.startsWith("refPlane:"))?.split(":")[1];
  const base = {kind, merge:false, activeSlot:"", depth:0, endCondition:undefined};
  if (kind === "surfaceTrim") return {...base, sourceFeature:(sheet ?? snap.surfaces?.at(-1))?.featureId, trimPlane:plane ?? "Right", trimOffset:0};
  if (kind === "surfaceExtrude") return {...base, sketchId:ids[0], depth:20, endCondition:"blind"};
  return {...base, profileSketchIds:ids.slice(0,Math.min(16,Math.max(2,picked.length)))};
}

// Keep solid-only defaults and any unused second direction out of the history.
export function surfaceInput(d: FeatureDraft, base: FeatureInput): FeatureInput {
  const extrude = d.kind === "surfaceExtrude";
  const ids = d.kind === "surfaceLoft" ? d.profileSketchIds ?? [] : [];
  const trim = d.kind === "surfaceTrim";
  return {...base, op:"surface", merge:false,
    sketchId: extrude ? d.sketchId : ids[0] ?? "", secondSketchId: ids[1] ?? "",
    profileSketchIds:ids, sourceFeature:trim ? d.sourceFeature : "",
    trimPlane:trim ? d.trimPlane : undefined, trimOffset:trim ? d.trimOffset : undefined,
    reverse: (extrude || trim) && d.reverse,
    depth:extrude ? d.depth : 0, depth2:extrude && d.both ? d.depth2 : undefined,
    both:extrude && d.both, midplane:extrude && d.midplane,
    endCondition:extrude ? d.midplane ? "midplane" : d.both ? "both" : "blind" : undefined,
  };
}

// When editing an upstream sheet, hide just the live descendant of that
// sheet. Other sheets and the solid workpiece stay visible for comparison.
export function replacedSheet(snap: Snapshot, d: FeatureDraft): string {
  let id = d.editingFeatureId || d.sourceFeature;
  if (!id) return "";
  for (const f of snap.featureDetails ?? []) {
    if (f.params.kind === "surfaceTrim" && f.params.sourceFeature === id &&
        snap.features.some(entry => entry.id === f.id && !entry.suppressed && !entry.rolledBack && !entry.error)) id = f.id;
  }
  return id;
}

export function renderSurfaceFields(root: HTMLElement, snap: Snapshot, d: FeatureDraft, units: UnitSystem, h: FeaturePanelHandlers) {
  const u = unitLabel(units);
  const option = (id:string, label:string, current:string) =>
    `<option value="${escapeHTML(id)}" ${id===current?"selected":""}>${escapeHTML(label)}</option>`;
  const sketchOptions = (id:string) => snap.sketches.map(s => option(s.id, s.name+" · "+s.support,id)).join("");
  const group = (name:string, html:string) =>
    `<div class="pm-group"><div class="pm-group-hd">${name}</div><div class="pm-group-body">${html}</div></div>`;
  const field = (k:string,name:string,value:number) =>
    `<div class="pm-row"><label for="sf-${k}">${name}</label>
    <input id="sf-${k}" data-sf="${k}" type="number" step="any" required value="${Number((value/fromUserUnit(1,units)).toPrecision(12))}"/><span class="unit">${u}</span></div>`;
  const reverse = (label:string) => `<label class="pm-check"><input id="sf-reverse" type="checkbox" ${d.reverse?"checked":""}/>${label}</label>`;
  const area = document.createElement("div");
  area.className = "surface-fields";
  if (d.kind === "surfaceExtrude") {
    const mode = d.both ? "both" : d.midplane ? "midplane" : "blind";
    area.innerHTML = group("轮廓",`<div class="pm-row"><select id="sf-sketch" aria-label="截面草图">${sketchOptions(d.sketchId)}</select></div>
      <p class="pm-note">选一条连续曲线。闭合轮廓只生成侧壁。</p>`)
      + group("方向 1", `<div class="pm-row"><select id="sf-mode" aria-label="终止条件">
        ${option("blind","给定深度",mode)}${option("midplane","两侧对称",mode)}${option("both","双向",mode)}</select></div>
        ${field("depth",d.midplane?"总深度":"深度",d.depth)}${d.midplane?"":reverse("反向") }`)
      + (d.both ? group("方向 2",field("depth2","深度",d.depth2 ?? 10)) : "");
  } else if (d.kind === "surfaceLoft") {
    const ids = [...(d.profileSketchIds ?? [])];
    const next = snap.sketches.find(s => !ids.includes(s.id));
    const edit = () => h.update({profileSketchIds: ids});
    const btn = (label:string, symbol:string, op:string, disabled:boolean) =>
      `<button type="button" data-order="${op}" title="${label}" aria-label="${label}" ${disabled?"disabled":""}>${symbol}</button>`;
    area.innerHTML = group("截面顺序",`<div class="sf-stations">${ids.map((id,i) =>
      `<div class="sf-station" data-station="${i}"><span>${i+1}</span>
        <select aria-label="截面 ${i+1}">${sketchOptions(id)}</select>
        ${btn("上移","↑","up",!i)}${btn("下移","↓","down",i===ids.length-1)}${btn("移除","×","remove",ids.length<=2)}</div>`
    ).join("")}</div>
    <button id="sf-more" type="button" class="relbtn" ${!next || ids.length>=16?"disabled":""}>＋ 添加截面</button>
    <p class="pm-note">按同一方向排列 2–16 个平行截面，依次直纹连接。截面须全部开放或全部闭合。</p>`);
    area.querySelector("#sf-more")?.addEventListener("click",()=>{ if (next) {ids.push(next.id); edit();} });
    area.querySelectorAll<HTMLElement>("[data-station]").forEach((row,i) => {
      row.querySelector("select")!.addEventListener("change",ev=>{
        const id = (ev.target as HTMLSelectElement).value;
        const prev = ids.indexOf(id);
        if (prev>=0) ids[prev]=ids[i]!;
        ids[i]=id;
        edit();
      });
      for (const b of row.querySelectorAll<HTMLButtonElement>("[data-order]")) b.addEventListener("click",()=>{
        const [value] = ids.splice(i,1);
        if (b.dataset.order !== "remove") ids.splice(i+(b.dataset.order==="up"?-1:1),0,value!);
        edit();
      });
    });
  } else {
    const sources = new Map<string,string>();
    // A consumed parent is absent from the list of current results.
    const original = snap.featureDetails?.find(f=>f.id===d.editingFeatureId)?.params.sourceFeature;
    if (original) sources.set(original, snap.features.find(f=>f.id===original)?.name ?? "导入曲面");
    for (const s of snap.surfaces ?? []) {
      if (s.featureId && s.featureId !== d.editingFeatureId) sources.set(s.featureId, s.name ?? s.featureId);
    }
    const pl = d.trimPlane ?? "";
    area.innerHTML = group("剪裁工具", `<div class="pm-row"><label for="sf-source">曲面</label>
        <select id="sf-source">${[...sources].map(([k,v])=>option(k,v,d.sourceFeature)).join("")}</select></div>
      <div class="pm-row"><label for="sf-plane">基准面</label><select id="sf-plane">
        ${["Front","Top","Right"].map(k=>option(k,planeName(k),pl)).join("")}
        ${(snap.refPlanes ?? []).map(p=>option(p.id,p.name,pl)).join("")}</select></div>
      ${field("trimOffset","偏移",d.trimOffset ?? 0)}${reverse("保留法向负侧")}
      <p class="pm-note">也可在视口选择曲面和基准面。偏移沿基准面法向，剪裁后保留一侧，不封口。</p>`);
  }
  area.insertAdjacentHTML("beforeend",group("预览测量",'<div id="sf-result" role="status" class="pm-dims"></div>'));
  root.appendChild(area);
  const select = (id:string,fn:(val:string)=>Partial<FeatureDraft>) =>
    area.querySelector<HTMLSelectElement>("#sf-"+id)?.addEventListener("change",ev => h.update(fn((ev.target as HTMLSelectElement).value)));
  select("source", sourceFeature=>({sourceFeature}));
  select("plane", trimPlane=>({trimPlane}));
  select("sketch", sketchId=>({sketchId}));
  select("mode", mode=>({both:mode==="both",midplane:mode==="midplane",reverse:mode!=="midplane" && d.reverse, depth2:d.depth2 || 10}));
  area.querySelector<HTMLInputElement>("#sf-reverse")?.addEventListener("change",ev=>h.update({reverse:(ev.target as HTMLInputElement).checked}));
  const fields = Array.from(area.querySelectorAll<HTMLInputElement>("[data-sf]"));
  for (const el of fields) el.addEventListener("input",()=>{
    const complete = fields.every(v=>v.validity.valid && Number.isFinite(v.valueAsNumber));
    const value = Number.isFinite(el.valueAsNumber) ? {[el.dataset.sf!]:fromUserUnit(el.valueAsNumber,units)} : {};
    h.update({ ...value, surfaceInvalid:!complete },true);
    if (!complete) refreshSurfacePreview(undefined,units,"请输入有效长度");
  });
  refreshSurfacePreview(undefined,units,d.previewVisible===false?"实时预览已关闭":"正在计算…");
}

export function refreshSurfacePreview(body: BodyView | undefined, units: UnitSystem, empty = "无有效曲面") {
  const el = document.getElementById("sf-result");
  if (!el) return;
  const b = body?.surface;
  if (!b || !body) {el.textContent = empty; return;}
  const unit = fromUserUnit(1,units);
  const u = unitLabel(units);
  const fmt = (x:number) => Number(x.toPrecision(7)).toString();
  el.innerHTML = `<span>曲面面积</span><b>≈ ${fmt(body.area/(unit*unit))} ${u}²</b>
    <span>边界总长</span><b>≈ ${fmt(b.boundaryLength/unit)} ${u}</b>
    <span>边界环</span><b>${b.boundaryLoops}</b>`;
  if (b.approxInput) el.insertAdjacentHTML("beforeend",'<span class="sf-warning">含离散轮廓，无法导出精确 STEP / IGES</span>');
}
