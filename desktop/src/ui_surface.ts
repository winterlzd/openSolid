import { sidePlane, standardPlanes } from "./standard_planes";
import type { BodyView, FeatureInput, Snapshot } from "./mygo";
import { escapeHTML, fromUserUnit, planeName, unitLabel, type FeatureDraft, type FeaturePanelHandlers, type UnitSystem } from "./ui";

const tools: Record<string, string> = { "surface:extrude": "surfaceExtrude", "surface:loft": "surfaceLoft", "surface:trim": "surfaceTrim", "surface:thicken":"thicken" };

export const isSurfaceTool = (kind: string) => kind.startsWith("surface") || kind === "thicken";

export function activeFeatureCommand(kind: string, op: string) {
  const entry=Object.entries(tools).find(([,value])=>value===kind);
  if (entry) return entry[0]!;
  if (op==="cut" && ["extrude","revolve","loft","pipe"].includes(kind)) return kind+"Cut";
  return kind;
}

export function canThicken(snap: Snapshot, id?: string): boolean {
  if (!id || id === "import") return false;
  const s = snap.surfaces?.find(s => s.featureId === id);
  if (!s || s.surface?.approxInput) return false;
  const history = snap.featureDetails ?? [];
  for (let i=0; i<=history.length; ++i) {
    const f = history.find(item => item.id === id)?.params;
    if (!f || f.kind !== "surfaceTrim") return f?.kind === "surfaceLoft" || f?.kind === "surfaceExtrude";
    id = f.sourceFeature;
  }
  return false;
}

export function surfaceUnavailable(snap: Snapshot, cmd: string): string {
  if (snap.docType !== "part" || snap.sketch) return "请切换到零件并退出草图";
  if (cmd === "surface:thicken") return snap.surfaces?.some(s=>canThicken(snap,s.featureId)) ? "" : "请先创建可加厚的拉伸曲面或同轴圆截面放样曲面";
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
  if (kind === "thicken") {
    const selectedId = sheet?.featureId;
    if (selectedId && !canThicken(snap,selectedId)) throw new Error("所选曲面没有可加厚的解析截面");
    return {...base, sourceFeature:selectedId ?? snap.surfaces?.find(s=>canThicken(snap,s.featureId))?.featureId, thickness:2};
  }
  if (kind === "surfaceTrim") return {...base, sourceFeature:(sheet ?? snap.surfaces?.at(-1))?.featureId, trimPlane:plane ?? sidePlane(), trimOffset:0};
  if (kind === "surfaceExtrude") return {...base, sketchId:ids[0], depth:20, endCondition:"blind"};
  return {...base, profileSketchIds:ids.slice(0,Math.min(16,Math.max(2,picked.length)))};
}

// Keep solid-only defaults and any unused second direction out of the history.
export function surfaceInput(d: FeatureDraft, base: FeatureInput): FeatureInput {
  const extrude = d.kind === "surfaceExtrude";
  const ids = d.kind === "surfaceLoft" ? d.profileSketchIds ?? [] : [];
  const trim = d.kind === "surfaceTrim";
  const wall = d.kind === "thicken";
  return {...base, op:wall ? "boss" : "surface", merge:wall && d.merge, thickness:wall ? d.thickness : 0,
    sketchId: extrude ? d.sketchId : ids[0] ?? "", secondSketchId: ids[1] ?? "",
    profileSketchIds:ids, sourceFeature:trim || wall ? d.sourceFeature : "",
    trimPlane:trim ? d.trimPlane : undefined, trimOffset:trim ? d.trimOffset : undefined,
    reverse: (extrude || trim || wall) && d.reverse && !d.midplane,
    depth:extrude ? d.depth : 0, depth2:extrude && d.both ? d.depth2 : undefined,
    both:extrude && d.both, midplane:(extrude || wall) && d.midplane,
    endCondition:extrude ? d.midplane ? "midplane" : d.both ? "both" : "blind" : undefined,
  };
}

// When editing an upstream sheet, hide just the live descendant of that
// sheet. Other sheets and the solid workpiece stay visible for comparison.
export function replacedSheet(snap: Snapshot, d: FeatureDraft): string {
  if (d.kind === "thicken") return d.sourceFeature;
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
  } else if (d.kind === "surfaceLoft" || d.kind === "loft") {
    const solid = d.kind === "loft";
    const ids = d.profileSketchIds?.length ? [...d.profileSketchIds] : [d.sketchId,d.secondSketchId];
    const ruled = !solid || d.ruled;
    const next = snap.sketches.find(s => !ids.includes(s.id));
    const edit = () => h.update({profileSketchIds: ids, sketchId:ids[0], secondSketchId:ids[1]});
    const btn = (label:string, symbol:string, op:string, disabled:boolean) =>
      `<button type="button" data-order="${op}" title="${label}" aria-label="${label}" ${disabled?"disabled":""}>${symbol}</button>`;
    const mode = solid ? group("放样方式", `<div class="pm-row"><select id="sf-loft" aria-label="放样方式">
      ${option("ruled","直纹 · 精确截面",ruled?"ruled":"smooth")}
      ${option("smooth","平滑 · 网格",ruled?"ruled":"smooth")}</select></div>
      ${d.op==="cut" ? "" : `<label class="pm-check"><input type="checkbox" id="sf-merge" ${d.merge?"checked":""}/>合并结果</label>`}`) : "";
    const hint = !solid ? "按同一方向排列 2–16 个平行截面，依次直纹连接。截面须全部开放或全部闭合。"
      : ruled ? "沿同一方向排列 2–16 个平行的闭合截面。每段直纹连接，首尾自动封口。"
      : "平滑过渡使用网格插值。无法导出精确 STEP 或 IGES。";
    area.innerHTML = mode + group("截面顺序",`<div class="sf-stations">${ids.map((id,i) =>
      `<div class="sf-station" data-station="${i}"><span>${i+1}</span>
        <select aria-label="截面 ${i+1}" title="${escapeHTML(snap.sketches.find(s=>s.id===id)?.name ?? id)}">${sketchOptions(id)}</select>
        ${btn("上移","↑","up",!i)}${btn("下移","↓","down",i===ids.length-1)}${btn("移除","×","remove",ids.length<=2)}</div>`
    ).join("")}</div>
    <button id="sf-more" type="button" class="relbtn" ${!next || ids.length>=16?"disabled":""}>＋ 添加截面</button>
    <p class="pm-note">${hint}</p>`);
    area.querySelector<HTMLSelectElement>("#sf-loft")?.addEventListener("change",ev=>h.update({ruled:(ev.target as HTMLSelectElement).value==="ruled"}));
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
      if (s.featureId && s.featureId !== d.editingFeatureId && (d.kind !== "thicken" || canThicken(snap,s.featureId))) sources.set(s.featureId, s.name ?? s.featureId);
    }
    const pl = d.trimPlane ?? "";
    const source = `<div class="pm-row"><label for="sf-source">曲面</label>
        <select id="sf-source">${[...sources].map(([k,v])=>option(k,v,d.sourceFeature)).join("")}</select></div>`;
    if (d.kind === "thicken") {
      const side = d.midplane ? "midplane" : d.reverse ? "reverse" : "normal";
      area.innerHTML = group("要加厚的曲面",source)
        + group("厚度",`<div class="pm-row"><label for="sf-side">方向</label><select id="sf-side">
          ${option("normal","第一侧",side)}${option("midplane","两侧对称",side)}${option("reverse","第二侧",side)}
        </select></div>${field("thickness",d.midplane?"总厚度":"厚度",d.thickness)}
        <label class="pm-check"><input id="sf-merge" type="checkbox" ${d.merge?"checked":""}/>合并结果</label>
        <p class="pm-note">第一侧沿闭环外侧或开放链右侧。支持直线与相切圆弧拉伸、同轴圆截面直纹放样。加厚后将消耗源曲面。</p>`);

    } else area.innerHTML = group("剪裁工具",source + `<div class="pm-row"><label for="sf-plane">基准面</label><select id="sf-plane">
        ${standardPlanes().map(k=>option(k,planeName(k),pl)).join("")}
        ${(snap.refPlanes ?? []).map(p=>option(p.id,p.name,pl)).join("")}</select></div>
      ${field("trimOffset","偏移",d.trimOffset ?? 0)}${reverse("保留法向负侧")}
      <p class="pm-note">也可在视口选择曲面和基准面。偏移沿基准面法向，剪裁后保留一侧，不封口。</p>`);
  }
  area.querySelector<HTMLInputElement>("#sf-merge")?.addEventListener("change",ev=>h.update({merge:(ev.target as HTMLInputElement).checked}));
  area.insertAdjacentHTML("beforeend",group("预览测量",'<div id="sf-result" role="status" class="pm-dims"></div>'));
  area.querySelector<HTMLElement>("#sf-result")!.dataset.measure = d.kind === "loft" ? (d.op === "cut" ? "切除工具体积" : "放样体积") : "加厚体积";
  root.appendChild(area);
  const select = (id:string,fn:(val:string)=>Partial<FeatureDraft>) =>
    area.querySelector<HTMLSelectElement>("#sf-"+id)?.addEventListener("change",ev => h.update(fn((ev.target as HTMLSelectElement).value)));
  select("source", sourceFeature=>({sourceFeature}));
  select("side", side=>({reverse:side==="reverse", midplane:side==="midplane"}));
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
  if (!body) {el.textContent = empty; return;}
  const unit = fromUserUnit(1,units);
  const u = unitLabel(units);
  const fmt = (x:number) => Number(x.toPrecision(7)).toString();
  if (!b) {
    el.innerHTML = `<span>${escapeHTML(el.dataset.measure ?? "体积")}</span><b>≈ ${fmt(body.volume/(unit**3))} ${u}³</b><span>表面积</span><b>≈ ${fmt(body.area/(unit*unit))} ${u}²</b>`;
    return;
  }
  el.innerHTML = `<span>曲面面积</span><b>≈ ${fmt(body.area/(unit*unit))} ${u}²</b>
    <span>边界总长</span><b>≈ ${fmt(b.boundaryLength/unit)} ${u}</b>
    <span>边界环</span><b>${b.boundaryLoops}</b>`;
  if (b.approxInput) el.insertAdjacentHTML("beforeend",'<span class="sf-warning">含离散轮廓，无法导出精确 STEP / IGES</span>');
}
