import { blendDraft, blendSources, renderBlendFields } from "./ui_blend";
import { renderNetEditor, starterNet, starterGrid } from "./ui_nurbs";
import { planeName, sidePlane, standardPlanes } from "./standard_planes";
import type { BodyView, FeatureInput, NormalWallReport, Snapshot } from "./mygo";
import { escapeHTML, fromUserUnit, unitLabel, type UnitSystem } from "./ui_values";
import type { FeatureDraft, FeaturePanelHandlers } from "./ui";

const tools: Record<string, string> = {
  "surface:extrude": "surfaceExtrude", "surface:loft": "surfaceLoft",
  "surface:boundary": "surfaceBoundary", "surface:network":"surfaceBoundary", "surface:fill": "surfaceFill",
  "surface:nurbs":"surfaceNurbs",
  "surface:blend": "surfaceBlend", "surface:knit": "surfaceKnit",
  "surface:extend":"surfaceExtend", "surface:offset":"surfaceOffset", "surface:untrim":"surfaceUntrim",
  "surface:trim": "surfaceTrim", "surface:thicken":"thicken",
};

const changesSheet = (k: string) => ["surfaceExtend","surfaceOffset","surfaceUntrim"].includes(k);

export const isSurfaceTool = (kind: string) => kind.startsWith("surface") || kind === "thicken";

export function activeFeatureCommand(kind: string, op: string) {
  const entry=Object.entries(tools).find(([,value])=>value===kind);
  if (entry) return entry[0]!;
  if (op==="cut" && ["sweep","boundary"].includes(kind)) return kind+"_cut";
  if (op==="cut" && ["extrude","revolve","loft","pipe"].includes(kind)) return kind+"Cut";
  return kind;
}

export function canThicken(snap: Snapshot, id?: string): boolean {
  if (!id || id === "import") return false;
  const s = snap.surfaces?.find(s => s.featureId === id);
  if (!s || s.surface?.approxInput) return false;
  const history = snap.featureDetails ?? [];
  let trimmed = false, skip = 0;
  for (let i=0; i<=history.length; ++i) {
    const f = history.find(item => item.id === id)?.params;
    if (!f) return false;
    if (f.kind === "surfaceTrim") {
      if (skip) skip--; else trimmed = true;
    } else if (f.kind === "surfaceUntrim") {
      skip = f.count || Infinity;
    } else if (!changesSheet(f.kind)) {
      if (f.kind === "surfaceFill") return true;
      if (f.kind === "surfaceExtrude" || (f.kind === "surfaceLoft" && f.loftContinuity !== "natural")) return true;
      return !trimmed && !!snap.kernel?.required && (f.kind === "surfaceNurbs" || s.surface?.patchCount === 1) &&
        ["surfaceNurbs","surfaceBlend","surfaceBoundary","surfaceLoft"].includes(f.kind);
    }
    id = f.sourceFeature;
  }
  return false;
}

export function surfaceUnavailable(snap: Snapshot, cmd: string): string {
  if (snap.docType !== "part" || snap.sketch) return "请切换到零件并退出草图";
  if (cmd === "surface:nurbs" || cmd === "surface:network") return "";
  if (cmd === "surface:thicken") {
    if (snap.surfaces?.some(s=>canThicken(snap,s.featureId))) return "";
    if (!snap.kernel?.required && snap.surfaces?.some(s=>snap.featureDetails?.some(f=>
      f.id===s.featureId && f.params.kind==="surfaceNurbs"))) return "NURBS 加厚请先在“编辑”菜单开启“仅允许精确重建”";
    return "请选择平面填充、解析拉伸曲面、同轴圆截面直纹放样或未剪裁的 NURBS 曲面";
  }
  if (cmd === "surface:untrim") return snap.surfaces?.some(s=>snap.featureDetails?.some(f=>f.id===s.featureId && f.params.kind==="surfaceTrim")) ? "" : "需要已剪裁的曲面";
  if (cmd === "surface:offset" || cmd === "surface:extend" || cmd === "surface:trim") return snap.surfaces?.length ? "" : "请先创建或导入曲面";
  if (cmd === "surface:knit") return (snap.surfaces?.length ?? 0) >= 2 ? "" : "缝合需要至少两个有公共边的曲面";
  if (cmd === "surface:fill" && !snap.sketches.length) return "填充需要一个闭合的平面草图";
  if (cmd === "surface:boundary" && snap.sketches.length < 4) return "边界曲面需要四个首尾相接的开放草图";
  if (cmd === "surface:blend") return snap.bodies?.length || snap.sketches.length >= 2 || blendSources(snap).size >= 2 ? "" : "混接需要两组实体边、两个平行草图或两张可用曲面";
  if (cmd === "surface:loft" && snap.sketches.length < 2) return "放样需要至少两个不同平面上的截面草图";
  return snap.sketches.length ? "" : "请先绘制一个开放或闭合的截面";
}

function trimSupports(id:string) {
  const match=/^edge:([^|]+)\|([^|]+)#0(?:@[0-9a-f]{24}(?:@[pj][+-])?)?$/.exec(id);
  return match ? [match[1]!,match[2]!] : [];
}

export function surfaceDraft(snap: Snapshot, cmd: string, selected: string[], edges:string[]=[]): Partial<FeatureDraft> {
  const err = surfaceUnavailable(snap,cmd);
  if (err) throw new Error(err);
  const kind = tools[cmd]!;
  const sketches = snap.sketches.map(sk => sk.id);
  const picked = selected.filter(k => k.startsWith("sketch:")).map(k => k.slice(7)).filter(id => sketches.includes(id));
  const ids = [...picked, ...sketches.filter(id => !picked.includes(id))];
  const sheet = snap.surfaces?.find(s => selected.includes("surface:" + s.featureId) || selected.includes("feature:" + s.featureId));
  const plane = selected.find(k => k.startsWith("plane:") || k.startsWith("refPlane:"))?.split(":")[1];
  const base = {kind, merge:false, activeSlot:"", depth:0, endCondition:undefined};
  if (kind === "surfaceBlend" && edges.length) {
    if(edges.length<2) throw Error("请按顺序预选两组实体边，每组至少 1 条");
    const refs=edges.map(edgeTopoId=>{
      const faceTopoId=trimSupports(edgeTopoId)[0];
      if(!faceTopoId) throw Error("所选边无法唯一定位两个相邻面");
      return {edgeTopoId,faceTopoId};
    });
    const cut=Math.floor(refs.length/2);
    const trimChains=[refs.slice(0,cut),refs.slice(cut)].map(edges=>({edges,continuity:"G2"}));
    return {...base,kind:"surfaceNurbs",net:{degreeU:0,degreeV:0,points:[],trimChains}};
  }
  if(kind==="surfaceBlend" && ids.length<2 && blendSources(snap).size<2) throw Error("请先依次多选两组实体边，再启动混接曲面");
  if (kind === "surfaceNurbs") return {...base,net:starterNet(),poleU:1,poleV:1};
  if (kind === "surfaceKnit") {
    const available = (snap.surfaces ?? []).flatMap(s => s.featureId ? [s.featureId] : []);
    const selectedIds = available.filter(id => selected.includes("surface:"+id) || selected.includes("feature:"+id));
    if (selectedIds.length > 16) throw new Error("一次最多缝合 16 个曲面");
    const surfaceIds = [...new Set([...selectedIds,...available])].slice(0, Math.max(2,selectedIds.length));
    return {...base, surfaceIds};
  }
  if (kind === "surfaceFill") return {...base, sketchId:ids[0]};
  if (cmd==="surface:network") {
    if (picked.length>16) throw Error("曲线网最多有 16 条草图曲线");
    return picked.length>=4 ? {...base,network:{uCount:Math.floor(picked.length/2)},profileSketchIds:picked} :
      {...base,network:starterGrid(),poleU:1,poleV:1,profileSketchIds:[]};
  }
  if (kind === "surfaceBoundary") return {...base, profileSketchIds:ids.slice(0,4)};
  if (kind === "surfaceBlend") return {...base, ...blendDraft(snap,selected,ids)};
  if (kind === "thicken") {
    const selectedId = sheet?.featureId;
    if (selectedId && !canThicken(snap,selectedId)) {
      const nurbs = snap.featureDetails?.find(f=>f.id===selectedId)?.params.kind === "surfaceNurbs";
      throw new Error(nurbs && !snap.kernel?.required ? "NURBS 加厚请先在“编辑”菜单开启“仅允许精确重建”" : "当前曲面不支持加厚");
    }
    return {...base, sourceFeature:selectedId ?? snap.surfaces?.find(s=>canThicken(snap,s.featureId))?.featureId, thickness:2};
  }
  if (changesSheet(kind)) {
    const untrim = kind === "surfaceUntrim";
    const options = snap.surfaces?.filter(s => !untrim || snap.featureDetails?.some(f=>f.id===s.featureId && f.params.kind==="surfaceTrim"));
    return {...base,sourceFeature:(options?.find(s=>s===sheet) ?? options?.at(-1))?.featureId,
      distance: untrim ? 0 : kind === "surfaceOffset" ? 2 : 10, count:0, extendSide:kind === "surfaceExtend" ? "v1" : undefined};
  }
  if (kind === "surfaceTrim") return {...base, sourceFeature:(sheet ?? snap.surfaces?.at(-1))?.featureId, trimPlane:plane ?? sidePlane(), trimOffset:0};
  if (kind === "surfaceExtrude") return {...base, sketchId:ids[0], depth:20, endCondition:"blind"};
  return {...base, profileSketchIds:ids.slice(0,Math.min(16,Math.max(2,picked.length)))};
}

// Keep solid-only defaults and any unused second direction out of the history.
export function surfaceInput(d: FeatureDraft, base: FeatureInput): FeatureInput {
  const extrude = d.kind === "surfaceExtrude";
  const bridge = d.kind === "surfaceBlend" && !!d.surfaceIds?.length;
  const ids = !bridge && !d.network?.points && ["surfaceLoft","surfaceBoundary","surfaceBlend"].includes(d.kind) ? d.profileSketchIds ?? [] : [];
  const trim = d.kind === "surfaceTrim";
  const wall = d.kind === "thicken";
  const solidKnit = d.kind === "surfaceKnit" && d.knitSolid;
  return {...base, op:wall || solidKnit ? "boss" : "surface", merge:wall && d.merge, thickness:wall ? d.thickness : 0,
    sketchId: extrude || d.kind === "surfaceFill" ? d.sketchId : ids[0] ?? "", secondSketchId: ids[1] ?? "",
    network:d.kind==="surfaceBoundary"?d.network:undefined,
    loftContinuity: d.kind === "surfaceLoft" && d.loftContinuity === "natural" ? "natural" : undefined,
    net: d.kind === "surfaceNurbs" ? d.net : undefined,
    continuity: d.kind === "surfaceBlend" && !d.blendEnds?.length ? d.continuity || "G2" : undefined,
    blendEnds: d.kind === "surfaceBlend" ? d.blendEnds : undefined,
    surfaceIds: d.kind === "surfaceKnit" || bridge ? d.surfaceIds : undefined,
    profileSketchIds:ids, sourceFeature:trim || wall || changesSheet(d.kind) ? d.sourceFeature : "",
    extendSide:d.kind==="surfaceExtend" ? d.extendSide : undefined,
    distance:d.kind==="surfaceExtend" || d.kind==="surfaceOffset" ? d.distance : 0,
    count:d.kind==="surfaceUntrim" ? d.count : 0,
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
    if ((((f.params.kind === "surfaceTrim" || changesSheet(f.params.kind)) && f.params.sourceFeature === id) ||
         (f.params.kind === "surfaceKnit" && f.params.surfaceIds?.includes(id))) &&
        snap.features.some(entry => entry.id === f.id && !entry.suppressed && !entry.rolledBack && !entry.error)) id = f.id;
  }
  return id;
}

export function replacedSheets(snap: Snapshot, d: FeatureDraft): string[] {
  const live = replacedSheet(snap,d);
  const ids = new Set(live ? [live] : []);
  if (d.kind === "surfaceKnit") for (const id of d.surfaceIds ?? []) ids.add(id);
  return [...ids];
}

// Editing a knit must offer the original, now consumed inputs. A downstream
// feature is never a legal input, even if its sheet is currently visible.
export function knitSources(snap: Snapshot, d: FeatureDraft): Map<string,string> {
  const history = snap.featureDetails ?? [];
  const end = history.findIndex(f => f.id === d.editingFeatureId);
  const sources = new Map<string,string>();
  for (const id of history[end]?.params.surfaceIds ?? []) {
    sources.set(id, snap.features.find(f => f.id === id)?.name ?? (id === "import" ? "导入曲面" : id));
  }
  for (const s of snap.surfaces ?? []) {
    const id = s.featureId;
    if (!id || end >= 0 && history.findIndex(f => f.id === id) >= end) continue;
    sources.set(id, s.name ?? id);
  }
  return sources;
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
  let readGrid: (() => number[][][]) | undefined;
  if(d.kind==="surfaceNurbs" && d.net?.trimChains?.length===2){
    const net=structuredClone(d.net), chains=net.trimChains!;
    const refs=chains.flatMap(c=>c.edges);
    const update=()=>h.update({net});
    area.innerHTML=group("实体边链混接",`<div class="pm-row"><label>第一组边数</label><input id="chain-count" type="number" min="1" max="${refs.length-1}" value="${chains[0]!.edges.length}"/></div><p class="pm-note">按预选顺序连接。逐边选择剪裁支撑面和参数方向，确保两组同向。需要 OCCT。</p>`)+chains.map((c,i)=>group(`边链 ${i+1}`,`<div class="pm-row"><select id="chain-mode-${i}">${["G0","G1","G2"].map(k=>option(k,k,c.continuity)).join("")}</select></div>
      <label class="pm-check"><input type="checkbox" id="chain-flip-${i}" ${c.flip?"checked":""}/>翻转横向切线</label>`+c.edges.map((e,j)=>`<div class="pm-row"><label>边 ${j+1}</label><select data-support="${i}-${j}">${trimSupports(e.edgeTopoId).map(f=>option(f,f,e.faceTopoId)).join("")}</select></div><label class="pm-check"><input type="checkbox" data-back="${i}-${j}" ${e.reverse?"checked":""}/>反向遍历</label>`).join(""))).join("");
    const count=area.querySelector<HTMLInputElement>("#chain-count")!;
    count.onchange=()=>{if(count.value && count.checkValidity()){chains[0]!.edges=refs.slice(0,count.valueAsNumber);chains[1]!.edges=refs.slice(count.valueAsNumber);update()}};
    chains.forEach((c,i)=>{
      const mode=area.querySelector<HTMLSelectElement>(`#chain-mode-${i}`)!;
      mode.onchange=()=>{c.continuity=mode.value;update()};
      const flip=area.querySelector<HTMLInputElement>(`#chain-flip-${i}`)!;
      flip.onchange=()=>{c.flip=flip.checked;update()};
      c.edges.forEach((e,j)=>{
        const face=area.querySelector<HTMLSelectElement>(`[data-support="${i}-${j}"]`)!;
        face.onchange=()=>{e.faceTopoId=face.value;update()};
        const back=area.querySelector<HTMLInputElement>(`[data-back="${i}-${j}"]`)!;
        back.onchange=()=>{e.reverse=back.checked;update()};
      });
    });
  } else if (d.kind === "surfaceNurbs" || d.network?.points) {
    readGrid = renderNetEditor(area,d,units,h);
  } else if (d.kind === "surfaceExtrude") {
    const mode = d.both ? "both" : d.midplane ? "midplane" : "blind";
    area.innerHTML = group("轮廓",`<div class="pm-row"><select id="sf-sketch" aria-label="截面草图">${sketchOptions(d.sketchId)}</select></div>
      <p class="pm-note">选一条连续曲线。闭合轮廓只生成侧壁。</p>`)
      + group("方向 1", `<div class="pm-row"><select id="sf-mode" aria-label="终止条件">
        ${option("blind","给定深度",mode)}${option("midplane","两侧对称",mode)}${option("both","双向",mode)}</select></div>
        ${field("depth",d.midplane?"总深度":"深度",d.depth)}${d.midplane?"":reverse("反向") }`)
      + (d.both ? group("方向 2",field("depth2","深度",d.depth2 ?? 10)) : "");
  } else if (d.kind === "surfaceFill") {
    area.innerHTML = group("平面轮廓",`<div class="pm-row"><select id="sf-sketch" aria-label="闭合草图">${sketchOptions(d.sketchId)}</select></div>
      <p class="pm-note">选择一个外轮廓，可带不相交的内孔。支持直线、圆弧、圆、样条和完整椭圆。</p>`);
  } else if (d.kind === "surfaceKnit") {
    const ids = d.surfaceIds ?? [];
    const sources = [...knitSources(snap,d)];
    area.innerHTML = group(`要缝合的曲面（${ids.length}/16）`,sources.map(([id,name],i) =>
      `<label class="pm-check"><input type="checkbox" data-knit="${i}" ${ids.includes(id)?"checked":ids.length>=16?"disabled":""}/>${escapeHTML(name)}</label>`
    ).join("") + `<p class="pm-note">选择 2–16 个共享完整边的相邻曲面。默认结果是开放片体。</p>`
      + `<label class="pm-check"><input id="sf-knit-solid" type="checkbox" ${d.knitSolid?"checked":""} ${snap.kernel?.required?"":"disabled"}/>闭壳成实体</label>
      <p class="pm-note">${snap.kernel?.required?"可选精确片体（含平面剪裁）或已缝的开放组（一级）。需组成完整闭壳，不补缺口或合并其它实体。":"先在“编辑”菜单开启“仅允许精确重建”。"}</p>`);
    area.querySelector<HTMLInputElement>("#sf-knit-solid")?.addEventListener("change", e => h.update({knitSolid:(e.target as HTMLInputElement).checked}));
    area.querySelectorAll<HTMLInputElement>("[data-knit]").forEach((el,i) => {
      const id = sources[i]![0];
      el.addEventListener("change", () => h.update({surfaceIds:el.checked ? [...ids,id] : ids.filter(s=>s!==id)}));
    });
  } else if (d.kind === "surfaceBlend" && d.surfaceIds?.length) {
    // Source and end selectors are rendered together below.
  } else if (["surfaceLoft","loft","surfaceBoundary","surfaceBlend"].includes(d.kind)) {
    const boundary = d.kind === "surfaceBoundary";
    const blend = d.kind === "surfaceBlend";
    const network = d.network?.uCount;
    const fixed = (boundary && !network) || blend;
    const solid = d.kind === "loft";
    const ids = d.profileSketchIds?.length ? [...d.profileSketchIds] : [d.sketchId,d.secondSketchId];
    const style = d.loftContinuity === "natural" ? "natural" : !solid || d.ruled ? "ruled" : "smooth";
    const next = snap.sketches.find(s => !ids.includes(s.id));
    const edit = () => h.update({profileSketchIds: ids, sketchId:ids[0], secondSketchId:ids[1],
      network:network?{uCount:Math.max(2,ids.length-8,Math.min(ids.length-2,network))}:undefined});
    const btn = (label:string, symbol:string, op:string, disabled:boolean) =>
      `<button type="button" data-order="${op}" title="${label}" aria-label="${label}" ${disabled?"disabled":""}>${symbol}</button>`;
    const mode = solid || d.kind === "surfaceLoft" ? group("放样方式", `<div class="pm-row"><select id="sf-loft" aria-label="放样方式">
      ${option("ruled","直纹 · 精确截面",style)}
      ${d.guideSketchIds?.length ? "" : option("natural","自然三次 · 精确",style)}
      ${solid ? option("smooth","平滑 · 端部控制",style) : ""}</select></div>
      ${style !== "smooth" || ids.length !== 2 || d.guideSketchIds?.length ? "" : `<div class="pm-row"><label for="sf-end">端部</label><select id="sf-end">
        ${d.blendEnds?.length ? option("custom","独立端部 · "+d.blendEnds.map(e=>e.continuity).join(" / "),"custom") : ""}
        ${option("","默认插值",d.blendEnds?.length ? "custom" : d.loftContinuity ?? "")}
        ${option("normal","法向相切",d.loftContinuity ?? "")}
        ${option("curvature","零曲率过渡",d.loftContinuity ?? "")}</select></div>`}
      ${!solid || d.op==="cut" ? "" : `<label class="pm-check"><input type="checkbox" id="sf-merge" ${d.merge?"checked":""}/>合并结果</label>`}`) : "";
    const hint = network ? "先排 U 向曲线，再排 V 向曲线。每条开放草图在各交点处分段，曲线方向自动匹配。每向 2–8 条。" : boundary ? "按环绕顺序排列四个开放草图，端点须首尾相接。自动匹配方向，由四条边界插值生成 Coons 曲面。"
      : blend ? "选择两个平行截面，按指定的端部条件过渡。"
      : style === "natural" ? `沿首截面法向按顺序选择 2–16 个截面，可倾斜、间距不等。沿放样方向保持二阶连续，首尾二阶导数为零。${solid?"闭合截面可带对应内孔，按图元顺序配对。":"截面须全部开放或全部闭合，暂不支持直接加厚。"}`
      : !solid ? "按同一方向排列 2–16 个平行截面，依次直纹连接。截面须全部开放或全部闭合。"
      : style === "ruled" ? "沿同一方向排列 2–16 个平行的闭合截面。每段直纹连接，各截面内孔数量和顺序须一致。"
      : "新建带孔截面默认自然三次，孔数和顺序须一致。端部控制需要两个闭合截面，允许偏心、倾斜，不带引导线。";
    const minU = Math.max(2,ids.length-8);
    const split = network ? `<div class="pm-row"><label for="sf-rows">U 向曲线</label><select id="sf-rows">${Array.from(
      {length:Math.min(8,ids.length-2)-minU+1},(_,i)=>option(String(i+minU),`${i+minU} 条`,String(network))).join("")}</select></div>` : "";
    const indexLabel = (i:number) => network ? i<network?`U${i+1}`:`V${i-network+1}` : i+1;
    area.innerHTML = mode + group(network ? "U / V 曲线顺序" : boundary ? "边界顺序" : "截面顺序",`${split}<div class="sf-stations">${ids.map((id,i) =>
      `<div class="sf-station" data-station="${i}"><span>${indexLabel(i)}</span>
        <select aria-label="${boundary?"边界":"截面"} ${i+1}" title="${escapeHTML(snap.sketches.find(s=>s.id===id)?.name ?? id)}">${sketchOptions(id)}</select>
        ${btn("上移","↑","up",!i)}${btn("下移","↓","down",i===ids.length-1)}${fixed?"":btn("移除","×","remove",ids.length<=(network?4:2))}</div>`
    ).join("")}</div>
    ${fixed?"":`<button id="sf-more" type="button" class="relbtn" ${!next || ids.length>=16?"disabled":""}>＋ 添加${network?"曲线":"截面"}</button>`}
    <p class="pm-note">${hint}</p>`);
    area.querySelector<HTMLSelectElement>("#sf-rows")?.addEventListener("change",ev=>h.update({network:{uCount:Number((ev.target as HTMLSelectElement).value)}}));
    area.querySelector<HTMLSelectElement>("#sf-loft")?.addEventListener("change",ev=>{
      const value = (ev.target as HTMLSelectElement).value;
      h.update({ruled:solid && value==="ruled",loftContinuity:value==="natural"?"natural":undefined,blendEnds:undefined});
    });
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
      if (d.kind==="surfaceUntrim" && !snap.featureDetails?.some(f=>f.id===s.featureId && f.params.kind==="surfaceTrim")) continue;
      if (s.featureId && s.featureId !== d.editingFeatureId && (d.kind !== "thicken" || canThicken(snap,s.featureId))) sources.set(s.featureId, s.name ?? s.featureId);
    }
    const pl = d.trimPlane ?? "";
    const source = `<div class="pm-row"><label for="sf-source">曲面</label>
        <select id="sf-source">${[...sources].map(([k,v])=>option(k,v,d.sourceFeature)).join("")}</select></div>`;
    if (d.kind === "surfaceExtend") {
      area.innerHTML = group("延伸曲面",source + `<div class="pm-row"><label for="sf-boundary">边界</label><select id="sf-boundary">
        ${["v0","v1","u0","u1"].map(k=>option(k,k.toUpperCase(),d.extendSide ?? "v1")).join("")}</select></div>
        ${field("distance","长度",d.distance)}<p class="pm-note">拉伸曲面选起端 V0 或末端 V1。样条曲面按边界中点等参线的新增弧长延伸。</p>`);
    } else if (d.kind === "surfaceOffset") {
      area.innerHTML = group("等距曲面",source + field("distance","偏移距离",d.distance) +
        '<p class="pm-note">正值沿曲面法向，负值反向。拉伸曲面正向取闭环外侧或开放链右侧。</p>');
    } else if (d.kind === "surfaceUntrim") {
      area.innerHTML = group("解除剪裁",source + `<div class="pm-row"><label for="sf-restore">剪裁层数</label>
        <select id="sf-restore">${option("0","全部连续剪裁",String(d.count || 0))}
        ${Array.from({length:64},(_,i)=>option(String(i+1),String(i+1),String(d.count))).join("")}</select></div>`);
    } else if (d.kind === "thicken") {
      const normalWall = snap.featureDetails?.find(f=>f.id===d.sourceFeature)?.params.kind === "surfaceNurbs";
      const side = d.midplane ? "midplane" : d.reverse ? "reverse" : "normal";
      area.innerHTML = group("要加厚的曲面",source)
        + group("厚度",`<div class="pm-row"><label for="sf-side">方向</label><select id="sf-side">
          ${option("normal",normalWall?"沿法向":"第一侧",side)}${option("midplane","两侧对称",side)}${option("reverse",normalWall?"逆法向":"第二侧",side)}
        </select></div>${field("thickness",d.midplane?"总厚度":"厚度",d.thickness)}
        <label class="pm-check"><input id="sf-merge" type="checkbox" ${d.merge?"checked":""}/>合并结果</label>
        <p class="pm-note">${normalWall?"正向取 U 切向 × V 切向。仅支持未剪裁的 C2 控制网。局部曲率过大时请减小厚度或反向。":"平面填充沿草图法向，可保留孔和剪裁。拉伸曲面第一侧沿闭环外侧或开放链右侧。也支持同轴圆截面直纹放样。"}加厚后将消耗源曲面。</p>`);

    } else area.innerHTML = group("剪裁工具",source + `<div class="pm-row"><label for="sf-plane">基准面</label><select id="sf-plane">
        ${standardPlanes().map(k=>option(k,planeName(k),pl)).join("")}
        ${(snap.refPlanes ?? []).map(p=>option(p.id,p.name,pl)).join("")}</select></div>
      ${field("trimOffset","偏移",d.trimOffset ?? 0)}${reverse("保留法向负侧")}
      <p class="pm-note">也可在视口选择曲面和基准面。偏移沿基准面法向，剪裁后保留一侧，不封口。</p>`);
  }
  if (d.kind === "surfaceBlend") {
    renderBlendFields(area,snap,d,h,group,message=>refreshSurfacePreview(undefined,units,message));
  }
  if (d.network) {
    const pointMode = !!d.network.points;
    area.insertAdjacentHTML("afterbegin",group("定义方式",`
      <div class="pm-row"><select id="sf-network" aria-label="曲线网定义方式">
      <option value="points" ${pointMode?"selected":""}>穿过点阵 · 自然三次插值</option>
      <option value="curves" ${pointMode?"":"selected"} ${snap.sketches.length<4?"disabled":""}>U / V 草图 · Gordon 曲面</option>
      </select></div>${snap.sketches.length<4?'<div class="pm-note">交叉曲线模式至少需要四张开放草图。</div>':""}`));
    area.querySelector("#sf-network")?.addEventListener("change",()=>{
      if (pointMode) {
        const ids = d.profileSketchIds?.length ? [...d.profileSketchIds] : snap.sketches.slice(0,16).map(sk=>sk.id);
        h.update({network:{uCount:d.savedRows??Math.floor(ids.length/2)},savedGrid:readGrid?.() ?? d.network?.points,
          profileSketchIds:ids,sketchId:ids[0],secondSketchId:ids[1],surfaceInvalid:false});
      } else {
        h.update({network:d.savedGrid?{points:d.savedGrid}:starterGrid(),savedRows:d.network?.uCount,
          sketchId:"",secondSketchId:"",surfaceInvalid:false});
      }
    });
  }
  area.querySelector<HTMLInputElement>("#sf-merge")?.addEventListener("change",ev=>h.update({merge:(ev.target as HTMLInputElement).checked}));
  area.insertAdjacentHTML("beforeend",group("预览测量",'<div id="sf-result" role="status" class="pm-dims"></div>'));
  area.querySelector<HTMLElement>("#sf-result")!.dataset.measure = d.kind === "loft" ? (d.op === "cut" ? "切除工具体积" : "放样体积") : "加厚体积";
  root.appendChild(area);
  const select = (id:string,fn:(val:string)=>Partial<FeatureDraft>) =>
    area.querySelector<HTMLSelectElement>("#sf-"+id)?.addEventListener("change",ev => h.update(fn((ev.target as HTMLSelectElement).value)));
  select("boundary", extendSide=>({extendSide}));
  select("restore", count=>({count:Number(count)}));
  select("source", sourceFeature=>({sourceFeature}));
  select("end", loftContinuity=>loftContinuity==="custom" ? {} : {loftContinuity,blendEnds:undefined});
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

export function refreshSurfacePreview(body: BodyView | undefined, units: UnitSystem, empty = "无有效曲面", wall?: NormalWallReport) {
  const el = document.getElementById("sf-result");
  if (!el) return;
  const b = body?.surface;
  if (!body) {el.textContent = empty; return;}
  const unit = fromUserUnit(1,units);
  const u = unitLabel(units);
  const fmt = (x:number) => Number(x.toPrecision(7)).toString();
  if (wall) {
    el.innerHTML = `<span>法向范围</span><b>${fmt(wall.start/unit)} 至 ${fmt(wall.end/unit)} ${u}</b>
      <span>源曲面面积</span><b>${fmt(wall.sourceArea/(unit*unit))} ${u}²</b>
      <span>合并前体积</span><b>${fmt(wall.integralVolume/(unit**3))} ${u}³</b>
      <span class="sf-seam">按源曲面法向积分，确认时验证实体</span>`;
    return;
  }
  if (!b) {
    el.innerHTML = `<span>${escapeHTML(el.dataset.measure ?? "体积")}</span><b>≈ ${fmt(body.volume/(unit**3))} ${u}³</b><span>表面积</span><b>≈ ${fmt(body.area/(unit*unit))} ${u}²</b>`;
    return;
  }
  el.innerHTML = `<span>曲面面积</span><b>≈ ${fmt(body.area/(unit*unit))} ${u}²</b>
    <span>边界总长</span><b>≈ ${fmt(b.boundaryLength/unit)} ${u}</b>
    <span>边界环</span><b>${b.boundaryLoops}</b>`;
  if (b.patchCount) el.insertAdjacentHTML("beforeend",`<span>精确曲面片</span><b>${b.patchCount}</b>`);
  const checks = [...b.seams ?? []];
  if (b.internalSeams) checks.push(b.internalSeams);
  checks.forEach((q,i)=>{
    const metric = (value:number) => Number(value.toPrecision(3)).toString();
    el.insertAdjacentHTML("beforeend",`
      <span class="sf-seam">${i===0?"起端":i===1?"末端":"内部分片"} · ${q.samples} 点采样最大值</span>
      <span>间隙</span><b>${metric(q.maxGap/unit)} ${u}</b>
      <span>法向夹角</span><b>${metric(q.maxNormalAngleDeg)}°</b>
      <span>法曲率差</span><b>${metric(q.maxCurvatureJump*unit)} /${u}</b>`);
  });
  if (b.approxInput) el.insertAdjacentHTML("beforeend",'<span class="sf-warning">此曲面仅有网格表示，无法导出精确 STEP / IGES</span>');
}
