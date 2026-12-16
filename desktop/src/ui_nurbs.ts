import { Solid, type SurfaceNet } from "./mygo";
import { fromUserUnit, unitLabel, type FeatureDraft, type FeaturePanelHandlers, type UnitSystem } from "./ui";

export function starterNet(shape = "arch"): SurfaceNet {
  if (shape === "circle") {
    return {degreeU:2, degreeV:1, points:[0,48].map(z=>[[36,0,z],[36,36,z,Math.SQRT1_2],[0,36,z]])};
  }
  if (shape === "saddle") {
    return {degreeU:2, degreeV:2, points:[-30,0,30].map(y=>[-40,0,40].map(x=>[x,y,x*y/60]))};
  }
  return {degreeU:3, degreeV:3, points:[-30,-10,10,30].map((y,v)=>
    [-45,-15,15,45].map((x,u)=>[x,y,u===0 || u===3 ? 0 : 20+(v===u ? 24 : 0)]))};
}

// Never change the control arrays held by the last document snapshot.
export function setPoleValue(net:SurfaceNet, u:number, v:number, axis:number, value:number):SurfaceNet {
  const points = net.points.slice();
  const row = points[v] = points[v]!.slice();
  const p = row[u] = row[u]!.slice();
  p[axis] = value;
  return {...net,points};
}

const axisKeys = ["X","Y","Z","W"] as const;
export function renderNetEditor(area:HTMLElement, d:FeatureDraft, units:UnitSystem, h:FeaturePanelHandlers) {
  let net = d.net ?? starterNet();
  const nv = net.points.length, nu = net.points[0]?.length ?? 0;
  const u = Math.min(d.poleU ?? 1,nu-1), v = Math.min(d.poleV ?? 1,nv-1);
  const p = net.points[v]?.[u];
  if (!p) {
    area.textContent = "控制网不完整，请重新创建曲面";
    return;
  }
  const axis = d.poleAxis ?? 2;
  const label = unitLabel(units);
  const factor = fromUserUnit(1,units);
  const group = (title:string,html:string)=>`<div class="pm-group"><div class="pm-group-hd">${title}</div><div class="pm-group-body">${html}</div></div>`;
  const degree = (a:"U"|"V",n:number,current:number)=>
    `<div class="pm-row"><label for="nf-degree${a}">${a} 向次数</label><select id="nf-degree${a}">
    ${Array.from({length:Math.min(n-1,8)},(_,i)=>`<option ${current===i+1?"selected":""}>${i+1}</option>`).join("")}</select></div>`;
  const field = (key:string,i:number)=>`<div class="pm-row">
    <label for="nf-${key}">${i===3?"权重 W":key}</label>
    <input id="nf-${key}" data-pole-axis="${i}" type="number" step="any" required ${i===3?'min="0.000001" max="1000000"':""}
    value="${i===3?p[3]??1:Number((p[i]!/factor).toPrecision(15))}"/><span class="unit">${i===3?"":label}</span></div>`;
  const buttons = net.points.map((row,j)=>row.map((pt,i)=>
    `<button type="button" aria-pressed="${i===u&&j===v}" data-pole="${i},${j}" title="U ${i} · V ${j} · W ${pt[3]??1}" aria-label="控制点 U ${i} V ${j}"></button>`).join("")).join("");
  area.innerHTML = group(`控制网 · ${nu} × ${nv}`, `
    <div class="pm-row"><label for="nf-reset">重置为</label><select id="nf-reset">
      <option value="">选择初始形状…</option><option value="arch">拱面</option>
      <option value="saddle">鞍面</option><option value="circle">四分之一圆柱</option>
    </select></div>
    <div class="nf-map"><div class="nf-grid" style="grid-template-columns:repeat(${nu},22px)">${buttons}</div></div>
    <div class="pm-row"><label for="nf-axis">拖动方向</label><select id="nf-axis">${axisKeys.slice(0,3).map((key,i)=>
      `<option value="${i}" ${axis===i?"selected":""}>沿 ${key} 轴</option>`).join("")}</select></div>
    <label class="pm-check"><input id="nf-show" type="checkbox" ${d.hideNet?"":"checked"}/>在视口显示控制网</label>
    <p class="pm-note">U 向右，V 向下，从 0 计数。在网格或视口选点，在视口沿指定轴拖动。</p>`)
    + group(`控制点 · U ${u} / V ${v}`,axisKeys.map(field).join(""))
    + group("次数与节点", degree("U",nu,net.degreeU)+degree("V",nv,net.degreeV)+`
      <div class="pm-row"><label for="nf-knot">插入位置</label><input id="nf-knot" type="number" step="any" value="0.5"/></div>
      <div class="pm-seg"><button type="button" data-refine="U">增加 U 列</button><button type="button" data-refine="V">增加 V 行</button></div>
      <p class="pm-note">在 0 与 1 之间插入节点，保留原曲面。修改次数会重设该方向的均匀节点。</p>
      <details ${d.showKnots?"open":""} id="nf-knots"><summary>自定义节点向量</summary>
      ${(["U","V"] as const).map(a=>`<label for="nf-knots${a}">${a} 向节点</label><textarea id="nf-knots${a}" rows="2" placeholder="留空为均匀节点">${net[`knots${a}`]?.join(" ")??""}</textarea>`).join("")}
      <p class="pm-note">按非降序填写完整节点向量，用空格或逗号分隔。0 和 1 各重复次数加一遍。</p></details>
      <div id="nf-error" role="alert"></div>`);
  const input=(id:string)=>area.querySelector<HTMLInputElement>("#nf-"+id)!;
  const alert=area.querySelector<HTMLElement>("#nf-error")!;
  const fields=[...area.querySelectorAll<HTMLInputElement>("[data-pole-axis]")];
  const options=[...area.querySelectorAll<HTMLTextAreaElement>("textarea")];
  let generation = 0;
  const update = () => {
    ++generation;
    const invalid=fields.some(f=>!f.validity.valid||!Number.isFinite(f.valueAsNumber)) || options.some(f=>!f.validity.valid);
    const ok=document.querySelector<HTMLButtonElement>("#pm-ok");
    if (ok) ok.disabled=invalid;
    alert.textContent=invalid?"请检查坐标、权重和节点数值":"";
    if (invalid) {
      const result = area.querySelector("#sf-result");
      if (result) result.textContent="等待有效参数";
    }
    h.update({net,surfaceInvalid:invalid},true);
  };
  input("reset").addEventListener("change",()=>{
    if (input("reset").value) h.update({net:starterNet(input("reset").value),poleU:1,poleV:0,showKnots:false});
  });
  input("axis").addEventListener("change",()=>h.update({poleAxis:Number(input("axis").value)}));
  input("show").addEventListener("change",()=>h.update({hideNet:!input("show").checked}));
  for (const btn of area.querySelectorAll<HTMLButtonElement>("[data-pole]")) {
    btn.addEventListener("click",()=>{
      const [poleU,poleV]=btn.dataset.pole!.split(",").map(Number);
      h.update({poleU,poleV});
    });
    if (btn.getAttribute("aria-pressed")==="true") {
      const map=area.querySelector<HTMLElement>(".nf-map")!;
      requestAnimationFrame(()=>{if (map.isConnected) {
        map.scrollLeft=btn.offsetLeft-map.clientWidth/2+11;
        map.scrollTop=btn.offsetTop-map.clientHeight/2+11;
      }});
    }
  }
  for (const [i,f] of fields.entries()) f.addEventListener("input",()=>{
    if (f.validity.valid && Number.isFinite(f.valueAsNumber)) net=setPoleValue(net,u,v,i,i===3?f.valueAsNumber:fromUserUnit(f.valueAsNumber,units));
    update();
  });
  const details=area.querySelector<HTMLDetailsElement>("#nf-knots")!;
  for (const a of ["U","V"] as const) {
    const field = input("degree"+a);
    field.addEventListener("change",()=>h.update({net:{...net,[`degree${a}`]:Number(field.value),[`knots${a}`]:undefined},showKnots:details.open}));
    const knots = area.querySelector<HTMLTextAreaElement>("#nf-knots"+a)!;
    knots.addEventListener("input",()=>{
      const text=knots.value.trim();
      const values=text ? text.split(/[\s,，]+/).map(Number) : undefined;
      const valid=!values || values.every(Number.isFinite);
      knots.setCustomValidity(valid?"":"请输入数值");
      if (valid) net={...net,[`knots${a}`]:values};
      update();
    });
    const refine=area.querySelector<HTMLButtonElement>(`[data-refine="${a}"]`)!;
    refine.addEventListener("click",async()=>{
      if (area.querySelector(":invalid")) return;
      const stamp=++generation;
      try {
        const t=input("knot").valueAsNumber;
        if (!(t>0&&t<1)) throw Error("插入位置须在 0 与 1 之间");
        const refined=await Solid.refineSurfaceNet(net,a,t);
        if (!area.isConnected || stamp!==generation || !refined) return;
        h.update({net:refined,showKnots:details.open});
      } catch (error) {
        if (stamp===generation) alert.textContent=error instanceof Error?error.message:String(error);
      }
    });
  }
}
