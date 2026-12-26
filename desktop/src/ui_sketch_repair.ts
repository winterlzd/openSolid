import { nativeCanvas, nativeDialog, syncNative } from "./native_workspace";
import { Solid, type Constraint, type ConstraintRepair, type SketchView, type Snapshot, type SolveResult } from "./mygo";
import { constraintsOf } from "./doc";
import { escapeHTML as esc, constraintLabel, dimensionLabel, isSketchDimension, type UnitSystem } from "./ui";
import { relationBadge } from "./relation_icons";

const status = (v: { status:string, dof:number }) =>
  v.status === "conflict" ? "约束冲突" : v.status === "over" ? "过定义" :
  v.dof ? `欠定义 · ${v.dof} 个自由度` : "完全定义";

function referenceNames(c: Constraint) {
  const refs = new Set(c.refs??[]);
  for(const p of [c.a,c.b]) if (p?.entity) refs.add(`${p.entity} · ${p.point+1}`);
  return [...refs].join("，") || "原点";
}

function diagnostic(c: Constraint, sk: SketchView) {
  if (sk.conflictingIds?.includes(c.id)) return "冲突";
  if (sk.redundantIds?.includes(c.id)) return "冗余";
  if (sk.partialIds?.includes(c.id)) return "部分相关";
  return isSketchDimension(c) ? (c.driving ? "驱动" : "参考") : "关系";
}

// The dialog owns only proposed edits. Even the preview runs against a
// sketch copy in Go, so a stale or cancelled dialog cannot dirty a sketch.
export function showSketchRepair(snapshot: Snapshot, units: UnitSystem,
  highlight: (c: Constraint | null) => void, commit: (next: Snapshot) => void, focusId?: string) {
  const sk = snapshot.sketch;
  if (!sk || document.querySelector("dialog[open]")) return;
  const {docId,sketchRev} = snapshot;
  const internal = new Set(sk.corners?.flatMap(c => [...c.relations,...c.dimensions]));
  const items = constraintsOf(sk);
  if(nativeCanvas){
    void (async()=>{
      const groups=(sk.conflictGroups??[]).map((ids,i)=>`冲突组 ${i+1}　${ids.join("、")}`);
      const choice=focusId??(await nativeDialog("草图约束诊断",[sk.name,...groups].join("\n"),items.filter(c=>!internal.has(c.id)).map(c=>({id:c.id,label:c.id+" · "+c.kind+" "+diagnostic(c,sk)})))).id;
      const c=items.find(c=>c.id===choice);
      if(!c||internal.has(c.id))return;
      highlight(c);
      const options=[{id:"remove",label:"删除"}];
      if(c.value!==undefined)options.unshift({id:c.driving?"reference":"driving",label:c.driving?"改为参考":"改为驱动"});
      const action=await nativeDialog("调整约束",`${c.id}　${referenceNames(c)}\n${groups.filter((_,i)=>sk.conflictGroups![i]!.includes(c.id)).join("\n")}`,options);
      if(!action.id)return;
      const plan=[{id:c.id,action:action.id}];
      await Solid.previewSketchRepair(plan,docId,sketchRev);
      if((await nativeDialog("应用试算结果",c.id)).id)commit(await Solid.applySketchRepair(plan,docId,sketchRev));
    })().catch(e=>syncNative("notice",String(e))).finally(()=>highlight(null));return
  }
  const dialog = document.createElement("dialog");
  dialog.className = "design-dialog sketch-repair";
  dialog.setAttribute("aria-label", "草图约束诊断");
  dialog.innerHTML = `<form>
    <header><strong>草图约束诊断　${esc(sk.name)}</strong><button type="button" data-close aria-label="关闭">×</button></header>
    <section>
      <div class="design-subtitle"><strong>${status(sk)}</strong>
        <span>${items.length} 项约束　${sk.redundantIds?.length??0} 项冗余　${sk.conflictingIds?.length??0} 项冲突</span>
      </div>
      <div class="repair-search">
        <input type="search" aria-label="筛选约束" placeholder="按关系、尺寸或图元 ID 筛选">
        <label><input type="checkbox" name="issues"> 仅看问题</label>
      </div>
      <div class="repair-list"><table>
        <thead><tr><th>关系或尺寸</th><th>关联图元</th><th>状态</th><th>调整方式</th></tr></thead>
        <tbody></tbody></table><p data-empty hidden>没有匹配的约束</p>
      </div>
      <output aria-live="polite"></output>
      <p>改为参考后，尺寸随几何体更新。改为驱动时采用当前测量值。冗余标记只表示方程相关，请按设计意图选择要保留的约束。</p>
    </section>
    <footer><span role="alert"></span><button type="button" data-close>取消</button>
      <button type="submit" class="design-primary" disabled>应用调整</button></footer>
  </form>`;
  const query = <T extends HTMLElement>(q:string) => dialog.querySelector<T>(q)!;
  const ok = query<HTMLButtonElement>('[type="submit"]');
  const output = query<HTMLOutputElement>("output");
  const message = query<HTMLElement>("[role=alert]");
  const search = query<HTMLInputElement>('[type="search"]');
  const issues = query<HTMLInputElement>('[name="issues"]');
  const actions = new Map<string,HTMLSelectElement>();
  let seq = 0, saving = false;
  const changes = ():ConstraintRepair[] => [...actions].flatMap(([id,sel]) => sel.value ? [{id,action:sel.value}] : []);
  const showResult = (v:SolveResult, n:number) => {
    const remaining = [...v.conflicting??[],...v.redundant??[]];
    output.textContent = `${n ? "调整后" : "当前"}　${status(v)}　·　残差 ${v.residual.toExponential(2)}` +
      (remaining.length ? `　·　请检查 ${remaining.slice(0,6).join("、")}${remaining.length>6?"…":""}` : "");
    const groups = v.conflictGroups?.slice(0,4).map((ids,i) => `第 ${i+1} 组 ${ids.slice(0,6).join("、")}`);
    if (groups?.length) output.textContent += "　" + groups.join("　");
    if (v.diagnosticsLimited) output.textContent += "　诊断未穷尽，仅列出已定位分组或待检查项";
    if (v.partial?.length) output.textContent += "　部分方程相关 " + v.partial.slice(0,6).join("、") + "（仍约束其他方向）";
    if (v.solved && v.mobility?.length) {
      const coords = v.mobility.slice(0,6).map(m => m.point < 0 ? `${m.entity} ${m.axes}` : `${m.entity} 点${m.point+1} ${m.direction?`沿 ${+(Math.atan2(m.direction.y,m.direction.x)*180/Math.PI).toFixed(1)}°`:m.axes.toUpperCase()}`);
      output.textContent += "　可动坐标（可相互关联）" + coords.join("、") + (v.mobility.length > 6 ? "…" : "");
    }
    output.dataset.status = v.status;
    clampToViewport();
    ok.disabled = !v.solved || !n;
    ok.textContent = n ? `应用 ${n} 项调整` : "应用调整";
  };
  async function preview() {
    const version=++seq, plan=changes();
    message.textContent="";
    ok.disabled=true;
    output.textContent="正在试算…";
    try {
      const result = await Solid.previewSketchRepair(plan,docId,sketchRev);
      if (version===seq && dialog.open) showResult(result,plan.length);
    } catch(e) {
      if (version!==seq || !dialog.open) return;
      output.textContent="无法应用当前调整";
      output.dataset.status="conflict";
      message.textContent=String(e).replace(/^Error: /,"");
    }
  }
  const rows = items.map(c => {
    const tr = document.createElement("tr");
    const dimension = isSketchDimension(c);
    const state = diagnostic(c,sk);
    const issue = state==="冗余" || state==="冲突" || state==="部分相关";
    tr.dataset.constraint=c.id;
    tr.dataset.state=state;
    const name = constraintLabel(c) + (dimension ? " " + dimensionLabel(c,units) : "");
    const refs = referenceNames(c);
    const change = !dimension ? "" : c.driving ? '<option value="reference">改为参考</option>' : '<option value="driving">改为驱动</option>';
    tr.innerHTML=`<td>${relationBadge(c.kind)}${esc(name)} <small>${esc(c.id)}</small></td><td>${esc(refs)}</td><td>${state}</td>
      <td>${internal.has(c.id) ? '<span title="还原尖角后可调整相关关系">拐角内置</span>' :
        `<select aria-label="调整 ${esc(c.id)}"><option value="">保留</option>${change}<option value="remove">删除</option></select>`}</td>`;
    const sel=tr.querySelector("select");
    if (sel) {
      actions.set(c.id,sel);
      sel.onchange=()=>{ tr.classList.toggle("edited",!!sel.value);void preview(); };
    }
    tr.onpointerenter=()=>highlight(c);
    tr.onpointerleave=()=>highlight(null);
    tr.addEventListener("focusin",()=>highlight(c));
    query("tbody").appendChild(tr);
    return {tr,issue,match:(c.id+" "+name+" "+refs+" "+state).toLowerCase()};
  });
  const filter=()=>{
    let shown=0;
    for(const {tr,issue,match} of rows) {
      tr.hidden=(issues.checked&&!issue) || !match.includes(search.value.trim().toLowerCase());
      if (!tr.hidden) shown++;
    }
    query("[data-empty]").hidden=shown!==0;
    clampToViewport();
  };
  search.oninput=issues.onchange=filter;
  dialog.querySelectorAll<HTMLButtonElement>("[data-close]").forEach(b=>b.onclick=()=>{if(!saving)dialog.close();});
  dialog.oncancel=e=>{if(saving)e.preventDefault();};
  dialog.onclose=()=>{
    seq++;
    window.removeEventListener("resize",clampToViewport);
    highlight(null);
    dialog.remove();
  };
  query("form").onsubmit=async e=>{
    e.preventDefault();
    if (ok.disabled||saving) return;
    saving=true;
    ok.disabled=true;
    ++seq;
    try {
      const next=await Solid.applySketchRepair(changes(),docId,sketchRev);
      dialog.close();
      commit(next);
    }catch(err){
      message.textContent=String(err).replace(/^Error: /,"");
      saving=false;
    }
  };
  // Let the designer uncover the sketch while locating a constraint.
  const header = query("header");
  let drag:{id:number,dx:number,dy:number}|null=null;
  function move(x:number,y:number) {
    dialog.style.margin="0";
    dialog.style.left=Math.max(0,Math.min(window.innerWidth-dialog.offsetWidth,x))+"px";
    dialog.style.top=Math.max(0,Math.min(window.innerHeight-dialog.offsetHeight,y))+"px";
  }
  function clampToViewport() {
    if (!dialog.style.left) return;
    const {left,top}=dialog.getBoundingClientRect();
    move(left,top);
  }
  header.onpointerdown=e=>{
    if(e.button!==0 || drag || (e.target as Element).closest("button")) return;
    const {left,top}=dialog.getBoundingClientRect();
    drag={id:e.pointerId,dx:e.clientX-left,dy:e.clientY-top};
    header.setPointerCapture(e.pointerId);
  };
  header.onpointermove=e=>{
    if (drag?.id===e.pointerId) move(e.clientX-drag.dx,e.clientY-drag.dy);
  };
  header.onlostpointercapture=()=>{drag=null;};
  window.addEventListener("resize",clampToViewport);
  document.body.appendChild(dialog);
  dialog.showModal();
  filter();
  const focused = focusId && actions.get(focusId);
  if (focused) {
    focused.value=items.find(c=>c.id===focusId)?.driving?"reference":"driving";
    focused.closest("tr")?.classList.add("edited");
    focused.focus();
  }
  void preview();
}
