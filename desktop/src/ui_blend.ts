import { Vector3 } from "three";
import type { FeatureInput, Snapshot } from "./mygo";
import type { SurfaceBlendEnd } from "./cad_transport";
import { escapeHTML } from "./ui_values";
import type { FeatureDraft, FeaturePanelHandlers } from "./ui";

// Replay only the input availability up to the edited feature. Downstream
// knits may have consumed both original sheets by the end of the history.
export function blendSources(snap: Snapshot, editing?: string): Map<string, string> {
  const options = new Map<string, string>();
  const unavailable = new Set(snap.surfaces?.filter(s=>s.surface?.approxInput || s.surface?.planarArcTrim).map(s=>s.featureId));
  const labels = new Map(snap.features.map(f => [f.id, f]));
  for (const {id, params} of snap.featureDetails ?? []) {
    if (id === editing) break;
    const label = labels.get(id);
    if (label?.suppressed || label?.rolledBack || label?.error || unavailable.has(id)) continue;
    if (isSection(params) || params.kind === "surfaceNurbs" || params.kind === "surfaceBoundary") {
      options.set(id, label?.name || id);
    }
    if (["surfaceTrim","surfaceUntrim","surfaceExtend","surfaceOffset","thicken"].includes(params.kind) && params.sourceFeature) options.delete(params.sourceFeature);
    if (params.kind === "surfaceKnit") for (const key of params.surfaceIds ?? []) options.delete(key);
  }
  return options;
}

const sides = ["u0", "u1", "v0", "v1"] as const;

function isSection(f?: FeatureInput) {
  return f?.kind === "surfaceExtrude" || f?.kind === "surfaceLoft";
}

// Locate the terminal planes purely to suggest the facing sides. The
// kernel still owns the exact boundary and validates every preview.
function sectionHints(snap: Snapshot, f?: FeatureInput) {
  if (!isSection(f) || !f) return;
  const profile = (id?: string) => {
    const p = snap.sketches.find(s=>s.id===id)?.plane;
    if (!p) return;
    const vec = ({x,y,z}:typeof p.origin) => new Vector3(x,y,z);
    return {origin:vec(p.origin), normal:vec(p.xdir).cross(vec(p.ydir)).normalize()};
  };
  if (f.kind === "surfaceLoft") {
    const first = profile(f.profileSketchIds?.[0] ?? f.sketchId);
    const last = profile(f.profileSketchIds?.at(-1) ?? f.secondSketchId);
    if (first && last) return [first,last];
    return;
  }
  const base = profile(f.sketchId);
  if (!base) return;
  const d = f.depth;
  const ends = f.midplane ? [-d/2,d/2] : [f.both ? -(f.depth2 ?? 0) : 0,d];
  if (f.reverse && !f.midplane) ends.reverse().forEach((v,i)=>ends[i]=-v);
  return ends.map(v=>({normal:base.normal,origin:base.origin.clone().addScaledVector(base.normal,v)}));
}

function corners(f?: FeatureInput) {
  const grid = f?.net?.points ?? f?.network?.points;
  if (!grid?.length) return;
  const lo = grid[0]!, hi = grid.at(-1)!;
  const a = lo[0]!, b = lo.at(-1)!, c = hi[0]!, d = hi.at(-1)!;
  return {u0:[a,c], u1:[b,d], v0:[a,b], v1:[c,d]};
}

// Corner distance is a suggestion for the selectors, never a substitute
// for the kernel's full boundary and regularity checks.
export function matchBlendEnds(snap: Snapshot, ids: string[]): SurfaceBlendEnd[] {
  const inputs = ids.map(id => snap.featureDetails?.find(f => f.id === id)?.params);
  let pair: SurfaceBlendEnd[] = inputs.map((f,i)=>({side:(isSection(f)?"v":"u")+(1-i),continuity:"G2"}));
  const [left,right] = inputs.map(f=>sectionHints(snap,f));
  if (left && right) {
    const rings = ids.every(id=>snap.surfaces?.find(s=>s.featureId===id)?.surface?.boundaryLoops===2);
    let best = Infinity;
    for (const [i,p] of left.entries()) for (const [j,q] of right.entries()) {
      const delta = q.origin.clone().sub(p.origin);
      const score = Math.abs(p.normal.dot(delta)) + Math.abs(q.normal.dot(delta));
      if (score < best) {
        best = score;
        pair = [{side:"v"+i,continuity:"G2"}, {side:"v"+j,continuity:"G2",reverse:rings && left[0]!.normal.dot(right[0]!.normal)<0}];
      }
    }
    return pair;
  }
  const [a,b] = inputs.map(corners);
  if (!a || !b) return pair;
  const cost = (p: number[], q: number[]) =>
    (p[0]!-q[0]!)**2 + (p[1]!-q[1]!)**2 + (p[2]!-q[2]!)**2;
  let best = Infinity;
  for (const l of sides) for (const r of sides) for (const flip of [0,1]) {
    const distance = cost(a[l][0]!, b[r][flip]!) + cost(a[l][1]!, b[r][1-flip]!);
    if (distance < best) {
      best = distance;
      pair = [{side:l, continuity:"G2"},{side:r, continuity:"G2", reverse:!!flip}];
    }
  }
  return pair;
}

export function blendDraft(snap: Snapshot, selected: string[], profileIds: string[]): Partial<FeatureDraft> {
  const sources = blendSources(snap);
  const picked = selected.flatMap(key => {
    const [type,id] = key.split(":");
    return (type === "feature" || type === "surface") && id && sources.has(id) ? [id] : [];
  });
  if (sources.size >= 2 && (picked.length > 0 || profileIds.length < 2 || !selected.some(k=>k.startsWith("sketch:")))) {
    const ids = [...new Set([...picked, ...sources.keys()])].slice(0,2);
    return {surfaceIds:ids, blendEnds:matchBlendEnds(snap,ids), profileSketchIds:[]};
  }
  return {profileSketchIds:profileIds.slice(0,2), continuity:"G2"};
}

function choices(current: string) {
  return ["位置","相切","曲率"].map((title,i) =>
    `<option value="G${i}" ${current==="G"+i?"selected":""}>G${i} · ${title}</option>`).join("");
}

export function renderBlendFields(area: HTMLElement, snap: Snapshot, d: FeatureDraft,
    h: FeaturePanelHandlers, group: (title:string, html:string)=>string, invalid:(message:string)=>void) {
  const options = blendSources(snap, d.editingFeatureId);
  const ids = d.surfaceIds ?? [];
  const bridge = ids.length === 2;
  const ends = d.blendEnds?.map(e=>({...e}));
  const sourcePicker = group("混接对象", `
    <div class="pm-row"><select id="sf-blend-type" aria-label="混接对象">
      <option value="profiles" ${bridge?"":"selected"} ${snap.sketches.length<2?"disabled":""}>平行草图截面</option>
      <option value="sheets" ${bridge?"selected":""} ${options.size<2?"disabled":""}>曲面边界</option>
    </select></div>
    ${bridge ? '<p class="pm-note">方点标出遍历起点。两端需同时开放或同时闭合。可反向调整对应方向。</p>' : options.size<2 ? '<p class="pm-note">支持未剪裁的 NURBS、四边曲面、曲线网、拉伸和放样曲面。</p>' : ""}`);
  const uniform = bridge ? "" : group("端部连续性", `
    <div class="pm-row"><select id="sf-continuity" aria-label="端部连续性">
      ${choices(ends?"":d.continuity || "G2")}
      <option value="custom" ${ends?"selected":""}>两端分别设置</option>
    </select></div><p class="pm-note">以沿截面法向直拉的曲面为参照。</p>`);
  const fields = ends?.map((e,i) => {
    const title = i===0 ? "起端" : "末端";
    const sources = [...options].map(([id,label]) =>
      `<option value="${escapeHTML(id)}" ${ids[i]===id?"selected":""}>${escapeHTML(label)}</option>`).join("");
    const input = snap.featureDetails?.find(f=>f.id===ids[i]);
    const section = isSection(input?.params);
    const closed = section && (input?.closedSection || !!e.seam);
    const side = sides.filter(k=>!section || k[0]==="v").map(k => `<option value="${k}" ${k===e.side?"selected":""}>${section?(k==="v0"?"首截面 · ":"末截面 · "):""}${k[0]!.toUpperCase()} = ${k[1]}</option>`).join("");
    return group(bridge ? `<span class="sf-side-key sf-side-${i}"></span>${title}` : title, `
      ${bridge ? `<div class="pm-row"><select id="sf-sheet-${i}" aria-label="${title}曲面">${sources}</select></div>
        <div class="pm-row"><label for="sf-side-${i}">边界</label><select id="sf-side-${i}">${side}</select></div>
        ${closed ? `<div class="pm-row"><label for="sf-seam-${i}">起点参数</label>
          <input id="sf-seam-${i}" aria-label="${title}起点参数" type="number" min="0" max="0.9999999999999999" step="any" required value="${e.seam ?? 0}"></div>
          <div class="pm-note">0 ≤ 参数 &lt; 1，按曲线段均分。反向时起点不变。</div>` : ""}
        <label class="pm-check"><input type="checkbox" id="sf-flip-${i}" ${e.reverse?"checked":""}/>反向遍历</label>` : ""}
      <div class="pm-row"><label for="sf-cont-${i}">连续性</label>
        <select id="sf-cont-${i}" aria-label="${title}连续性">${choices(e.continuity)}</select></div>
      ${e.continuity==="G0"?"":`<div class="pm-row"><label for="sf-gain-${i}">强度</label>
        <input id="sf-gain-${i}" aria-label="${title}强度" type="number" min="0.1" max="4" step="any" required value="${e.gain || 1}"></div>`}`);
  }).join("") ?? "";
  area.insertAdjacentHTML("afterbegin",sourcePicker + uniform + fields);
  const onSelect = (id:string, run:(v:string)=>void) =>
    area.querySelector<HTMLSelectElement>("#sf-"+id)?.addEventListener("change", ev=>run((ev.target as HTMLSelectElement).value));
  onSelect("blend-type", mode => {
    if (mode==="sheets") {
      const surfaceIds = [...options.keys()].slice(0,2);
      h.update({surfaceIds, blendEnds:matchBlendEnds(snap,surfaceIds), continuity:undefined,
        sketchId:"", secondSketchId:"", profileSketchIds:[]});
    } else {
      const profiles = snap.sketches.slice(0,2).map(s=>s.id);
      h.update({surfaceIds:undefined, blendEnds:undefined, continuity:"G2", profileSketchIds:profiles,
        sketchId:profiles[0],secondSketchId:profiles[1]});
    }
  });
  onSelect("continuity", v=>{
    const continuity = d.continuity || "G2";
    h.update(v==="custom" ? {continuity:undefined,blendEnds:[{continuity},{continuity}]} : {continuity:v,blendEnds:undefined});
  });
  ends?.forEach((_,i)=>{
    function patch(p: Partial<SurfaceBlendEnd>, keep=false) {
      ends![i] = {...ends![i]!, ...p};
      const valid = [...area.querySelectorAll<HTMLInputElement>('[id^="sf-gain-"],[id^="sf-seam-"]')].every(el=>el.validity.valid);
      h.update({blendEnds:ends!.map(end=>({...end})),surfaceInvalid:!valid},keep);
      if (!valid) invalid(area.querySelector('[id^="sf-seam-"]:invalid')
        ? "起点参数须大于等于 0 且小于 1" : "强度须在 0.1 到 4 之间");
    }
    onSelect("sheet-"+i, id => {
      const next = [...ids];
      if (next[1-i]===id) next[1-i]=next[i]!;
      next[i]=id;
      const match=matchBlendEnds(snap,next);
      h.update({surfaceIds:next, surfaceInvalid:false, blendEnds:ends!.map((end,k)=>({
        ...end,side:match[k]!.side,reverse:match[k]!.reverse,seam:ids[k]===next[k]?end.seam:undefined
      }))});
    });
    onSelect("side-"+i, side=>patch({side}));
    onSelect("cont-"+i, continuity=>patch(continuity==="G0"?{continuity,gain:undefined}:{continuity}));
    area.querySelector<HTMLInputElement>("#sf-flip-"+i)?.addEventListener("change",ev=>patch({reverse:(ev.target as HTMLInputElement).checked}));
    area.querySelector<HTMLInputElement>("#sf-seam-"+i)?.addEventListener("input",ev=>{
      const field = ev.target as HTMLInputElement;
      patch(field.validity.valid ? {seam:field.valueAsNumber || undefined} : {},true);
    });
    area.querySelector<HTMLInputElement>("#sf-gain-"+i)?.addEventListener("input",ev=>{
      const field = ev.target as HTMLInputElement;
      patch(field.validity.valid ? {gain:field.valueAsNumber} : {},true);
    });
  });
}
