import type { AssemblyView, MateRef, TransmissionSpec } from "./mygo";
import type { MateDraft } from "./ui_assembly";
import type { CommandGroupSpec, UnitSystem } from "./ui";
import { escapeHTML, formatUnitValue, fromUserUnit, unitLabel } from "./ui_values";
import { camLaws, setCamLaw } from "./cam_chart";
import type { FieldChoices } from "./mechanical_input";

export const TRANSMISSION_ICONS:Record<string,string>={
  belt:`<path d="M8 5l11 3a4 4 0 0 1 0 8L8 19A7.3 7.3 0 1 1 8 5Z" fill="none" stroke="#24435f" stroke-width="2"/><g fill="#75b7ea" stroke="#275987"><circle cx="8" cy="12" r="6"/><circle cx="18" cy="12" r="3.3"/></g><g fill="#fff"><circle cx="8" cy="12" r="2"/><circle cx="18" cy="12" r="1.2"/></g>`,
  chain:`<path d="M5 7h14a5 5 0 0 1 0 10H5A5 5 0 1 1 5 7Z" fill="none" stroke="#375676" stroke-width="2.5" stroke-dasharray="2.5 1"/><g fill="#f3bb56" stroke="#92580c"><circle cx="6" cy="12" r="3.8"/><circle cx="18" cy="12" r="3.8"/></g><g fill="#fff"><circle cx="6" cy="12" r="1.5"/><circle cx="18" cy="12" r="1.5"/></g>`,
  cam:`<path d="M10 8V2h4v6M6 8h12" fill="#dfebf5" stroke="#34557a" stroke-width="1.6"/><path d="M16 9Q23 9 20 15L14 21A7 7 0 1 1 6 10Z" fill="#7ebdf1" stroke="#215788" stroke-width="1.3"/><circle cx="9" cy="16" r="2.7" fill="#ffe3a2" stroke="#915620"/>`,
  gearMate:`<g stroke-linejoin="round" stroke-width="1.15"><path fill="#83c0f1" stroke="#225985" d="M6 2h4l.5 2.2 2-.8 2.3 2.4-1.1 2 2 .7V12l-2.2.6.8 1.6-2.2 2.2-2-1L9.5 18H6l-.4-2-1.9.6L1.6 14l1-1.7L1 11.6V8.5l1.9-.6-1-1.8 2.5-2.4 1.4.7Z"/><path fill="#ffca65" stroke="#88591a" d="m18 11 2.6.8-.1 1.8 2 1.1-.4 2-.5.4.5 2.2-2 .8-.5 1.8-2.2-.4-1.6 1-1.3-1.4-2-.2-.2-2 1.9-1.9 1.8.2 1.3-1.4-.2-2.3Z"/><circle cx="8" cy="10" r="3.2" stroke="#225985" fill="#f4faff"/><circle cx="18" cy="17.4" r="1.9" stroke="#88591a" fill="#fff3d9"/></g>`,
  rackMate:`<path fill="#85c2f3" stroke="#245888" stroke-linejoin="round" d="M10 1h4l.3 2.2 1 .5 2-1 2 2.4-1 1.9.2 1 2 .5v3l-2.2.3-.6 1.3 1 1.9-2.2 1.7-2-1.2-.9.4-.6 2h-2l-.6-2-.9-.4-2 1.2L5.3 15l1-1.9-.6-1.3-2.2-.3v-3l2-.5.2-1-1-1.9 2-2.4 2 1 1-.5Z"/><circle cx="12" cy="9.3" r="3.3" fill="#f4faff" stroke="#245888"/><path d="M1 22v-5h2l1 2h3l1-2h1l1 2h4l1-2h1l1 2h3l1-2h2v5Z" stroke="#88591a" fill="#ffca65"/>`,
  screwMate:`<rect x="1.5" y="9" width="21" height="6" rx="1" fill="#a4cbef" stroke="#225985"/><path d="m6 9-3 6m6-6-3 6m6-6-3 6m6-6-3 6m6-6-3 6m6-6-3 6" stroke="#225985" stroke-width="1.4"/><rect x="9" y="6" width="6" height="12" rx="1" stroke="#875219" fill="#ffbf54"/><path d="M6 3h13l-2-2m2 2-2 2M5 6C0 1 0 23 5 18m0 0-3 1m3-1-1 3" fill="none" stroke="#3185c6" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/>`,
  motor:`<path d="M3 8h3v8H3zM16 10h6v4h-6z" fill="#b6c6d9" stroke="#3b5773"/><rect x="5" y="5" width="13" height="14" rx="3" fill="#83bce9" stroke="#2e608d"/><path d="M7 15V9l4.5 4L16 9v6" stroke="#1d4569" fill="none" stroke-width="1.7"/>`,
  study:`<rect x="2" y="3" width="20" height="17" rx="1.5" fill="#d1e6f9" stroke="#34577d"/><path d="M3 8h18M8 8v12" stroke="#42668a"/><path d="M10 12h8M14 16h6" stroke-width="2.5" stroke="#1e79c6"/><path d="M13 2v20" stroke-width="1.8" stroke="#bd630e"/>`,
};

export const TRANSMISSION_COMMANDS:CommandGroupSpec[]=[
  {id:"tr-power",label:"传动配合",items:[
    {id:"asm:transmission:belt",label:"皮带",icon:"belt",keywords:"belt pulley 皮带轮 开口交叉"},
    {id:"asm:transmission:chain",label:"链条",icon:"chain",keywords:"chain sprocket 链轮节距"},
    {id:"asm:transmission:cam",label:"凸轮",icon:"cam",keywords:"cam follower 从动件 升程 运动规律 试算 摆线 多项式"},
  ]},
  {id:"tr-mates",label:"机构联动",items:[
    {id:"asm:transmission:gear",label:"齿轮",icon:"gearMate",keywords:"gear 齿轮比"},
    {id:"asm:transmission:rack",label:"齿轮齿条",icon:"rackMate",keywords:"rack pinion 齿条"},
    {id:"asm:transmission:screw",label:"螺旋",icon:"screwMate",keywords:"screw lead 丝杠导程"},
  ]},
  {id:"tr-study",label:"运动学",items:[
    {id:"asm:motion",label:"运动研究",icon:"study",keywords:"motion motor 时间轴 旋转马达 运动曲线 结果导出 CSV"},
  ]},
  {id:"tr-samples",label:"教学示例",items:[
    {id:"asm:driveExample",label:"新建联动示例",icon:"motor",keywords:"demo 示例 皮带 链条 偏心凸轮"},
  ]},
];

export function powerKind(k:string) {return k==="belt" || k==="chain" || k==="cam"}
export function linearFollower(k:string) {return k==="rack" || k==="cam"}
export const transmissionLabels:Record<string,string>={belt:"皮带",chain:"链条",cam:"凸轮",gear:"齿轮",rack:"齿轮齿条",screw:"螺旋"};
const notes:Record<string,string>={
  belt:"选两个平行轴。按节径计算无滑动传动，Tab 切换交叉。视口显示理想节线。",
  chain:"选两个平行轴。按齿数比同向驱动，建议偶数节数需结合张紧量校核。",
  cam:"A 为转轴，B 为垂直于 A 的直动方向。按 Tab 反向。各段角度按一个周期 360° 输入。",
  gear:"选两个平行转轴。默认外啮合，按 Tab 切换为同向。",
  rack:"A 为旋转轴，B 为垂直于 A 的直动方向。按 Tab 反向。",
  screw:"两个参考必须同轴。每转行程为沿轴的相对位移，按 Tab 反向。",
};
type RefItem=MateDraft["refs"][number];
type Dimension=Exclude<keyof TransmissionSpec,"camLaw">;
const labels:Record<Dimension,string>={
  diameterA:"节径 A",diameterB:"节径 B",teethA:"齿数 A",teethB:"齿数 B",pitch:"链节距",
  lift:"升程",phaseDeg:"初始相位",lobes:"每转周期数",riseDeg:"推程角",dwellDeg:"远休止角",returnDeg:"回程角"
};
export function initialTransmission(kind:string,refs:RefItem[]=[]):TransmissionSpec|undefined{
  if(kind==="belt")return {diameterA:Number(((refs[0]?.ref.radius||10)*2).toPrecision(12)),diameterB:Number(((refs[1]?.ref.radius||20)*2).toPrecision(12))};
  if(kind==="chain")return {teethA:12,teethB:24,pitch:6.35};
  if(kind==="cam")return {lift:10,lobes:1,phaseDeg:0,riseDeg:180,dwellDeg:0,returnDeg:180};
}
export function transmissionPatch(kind:string,refs:RefItem[]):Partial<MateDraft>{
  return {kind,refs:refs.slice(0,2),transmission:initialTransmission(kind,refs),drive:undefined,
    customPitch:false,value:kind==="gear"?1:kind==="screw"?2:kind==="rack"?20:0,
    flip:false,lockRotation:false,previewError:undefined,replaceIndex:undefined};
}

export function transmissionReferencePatch(d:MateDraft,index:number,picked?:RefItem):Partial<MateDraft>{
  const refs=d.refs.slice(0,2);
  if (!picked) refs.splice(index,1);
  else refs[Math.min(index,refs.length)]=picked;
  const patch:Partial<MateDraft>={refs,drive:undefined,replaceIndex:undefined,previewError:undefined};
  if (d.kind==="belt"&&!d.customPitch)patch.transmission=initialTransmission(d.kind,refs);
  return patch;
}

function refId(r:MateRef):string{
  return JSON.stringify([r.componentId,r.subPath??"",r.refKind,r.topoId??r.localAxis??r.localNormal]);
}

// The menu provides an alternative to picking a small, hidden cylindrical
// face. Directions all use component-local coordinates. Never infer axes by
// fitting screen pixels or lose a split face's persistent topology.
export function transmissionOptions(asm:AssemblyView,d:MateDraft,index:number){
  const options=new Map<string,RefItem>();
  const linear=index===1&&linearFollower(d.kind);
  const other=d.refs[1-index]?.ref;
  const existing=d.refs[index];
  const members=[...asm.components,...asm.leaves??[]];
  const sources=new Map(members.map(c=>[c.id,c]));
  const zero={x:0,y:0,z:0};
  for (const c of members) {
    if(options.size>=384) break;
    const componentId=c.ownerId??c.id;
    const root=sources.get(componentId);
    if(c.hidden||c.suppressed||root?.hidden||root?.suppressed||root?.patternId||other?.componentId===componentId) continue;
    const add=(ref:MateRef,name:string)=>options.set(refId(ref),{ref,label:`${c.name} · ${name}${root?.fixed?" (固定)":""}`});
    const bodies=(c.geometryOf?sources.get(c.geometryOf):c)?.bodies??[];
    for (const body of bodies){
      if(body.hidden)continue;
      for(const f of body.faceGroups??[]){
        if(options.size>=384)break;
        if(!f.topoId)continue;
        const ref={componentId,subPath:c.subPath,topoId:f.topoId,refKind:"face",localPoint:f.origin,localNormal:f.normal};
        if(linear&&f.planar) {
          const k=(["x","y","z"] as const).find(k=>Math.abs(f.normal[k])>.99999);
          add(ref,(k?(f.normal[k]>0?"+":"−")+k.toUpperCase()+" ":"")+"面 "+f.faceId);
        }else if(!linear&&!f.planar&&f.surfaceKind==="cylinder"&&f.radius){
          add({...ref,localAxis:f.normal,radius:f.radius},`Ø${Number((2*f.radius).toPrecision(7))} mm · 面 ${f.faceId}`);
        }
      }
    }
    if (!c.subPath) for(const k of ["x","y","z"] as const){
      add({componentId,refKind:"axis",localPoint:zero,localAxis:{...zero,[k]:1}},`局部 ${k.toUpperCase()} 轴`);
    }
  }
  if(existing&&!options.has(refId(existing.ref)))options.set(refId(existing.ref),existing);
  return options;
}

export function transmissionSummary(d:MateDraft,units:UnitSystem){
  const p=d.transmission;
  const fmt=(n:number)=>formatUnitValue(n,units);
  if(d.previewError)return d.previewError;
  const lines:string[]=[];
  if(d.kind==="cam" && p){
    const rest=!p.riseDeg&&!p.dwellDeg&&!p.returnDeg?0:360-(p.riseDeg||0)-(p.dwellDeg||0)-(p.returnDeg||0);
    if(rest>=0) lines.push(`近休止角 ${Number(rest.toFixed(5))}°`);
    lines.push(`${p.lobes||1} 周期/转 · 升程 ${fmt(p.lift??0)}`);
  } else if(d.kind==="belt"||d.kind==="chain"){
    const ratio=d.kind==="belt"?(p?.diameterA??0)/(p?.diameterB??0):(p?.teethA??0)/(p?.teethB??0);
    if(Number.isFinite(ratio)&&ratio>0)lines.push(`转速 B/A  ${d.flip?"−":""}${Number(ratio.toPrecision(7))}`);
    const path=d.drive?.path;
    if(path){
      lines.push(`中心距 ${fmt(path.centers)}`,`包角  A ${path.wrapA.toFixed(1)}° · B ${path.wrapB.toFixed(1)}°`);
      if(path.links) lines.push(`建议 ${path.links} 节 · ${fmt(path.linkLength!)}`,`节圆路径约 ${fmt(path.length)}`);
      else lines.push(`带长 ${fmt(path.length)}`);
    }
  }
  if(d.refs.length<2)lines.push(d.refs.length?"请选择从动件 B":"请选择输入轴 A");
  else if(d.drive)lines.push("配合有效");
  else lines.push("正在检查配合…");
  return lines.join("\n");
}

export function transmissionFields(asm:AssemblyView,d:MateDraft,units:UnitSystem) {
  const choices:FieldChoices={};
  const fields:Record<string,unknown>={};
  for (const i of [0,1]){
    if(i>d.refs.length)break;
    const key=i===0?"shaftA":"shaftB";
    const options=transmissionOptions(asm,d,i);
    choices[key]=[{id:"",label:i===0?"选择输入轴 A…":linearFollower(d.kind)?"选择直动方向 B…":"选择输出轴 B…"},
      ...Array.from(options,([id,row])=>({id,label:row.label}))];
    fields[key]=d.refs[i]?refId(d.refs[i]!.ref):"";
  }
  if (d.transmission) {
    // Go's JSON v2 bridge includes zero-valued numeric fields for other
    // variants. A cam must never display or validate sprocket teeth.
    const def=initialTransmission(d.kind,d.refs)!;
    const values:TransmissionSpec={};
    for (const key of Object.keys(def) as Dimension[]) {
      const n=d.transmission[key];
      const useDefault=(key==="lobes"&&!n)||
        ((key==="riseDeg"||key==="returnDeg") && !d.transmission.riseDeg&&!d.transmission.dwellDeg&&!d.transmission.returnDeg);
      values[key]=useDefault?def[key]:n??def[key];
    }
    if (d.kind==="cam") {
      fields.camLaw=d.transmission.camLaw||"harmonic";
      choices.camLaw=camLaws;
    }
    fields.transmission=values;
  }
  else fields.value=d.value;
  if(d.kind!=="chain")fields.flip=d.flip;
  const trial=d.kind==="cam"?[{id:"camCurve",label:"试算运动曲线…"}]:[];
  return {fields,choices,actions:[...trial,{id:"commitAndClose",label:"确定"},...d.editId?[]:[{id:"commitAndContinue",label:"添加并继续"}],{id:"cancel",label:"取消"}],
    panel:transmissionLabels[d.kind]+"配合",preview:transmissionSummary(d,units)+"\n"+notes[d.kind]};
}


export type TransmissionHandlers={
  update(patch:Partial<MateDraft>):void;
  camCurve():void;
  commitAndClose():void;
  commitAndContinue():void;
  cancel():void;
};
export function renderTransmissionPM(host:HTMLElement,asm:AssemblyView,d:MateDraft,units:UnitSystem,h:TransmissionHandlers){
  const {choices,fields,panel}=transmissionFields(asm,d,units);
  const options=(key:string,label:string,i:number)=>`<label class="pm-row"><span>${label}</span>
    <select id="tr-${key}" aria-label="${label}" ${i>d.refs.length?"disabled":""}>
    ${(choices[key]??[{id:"",label:"请先选择 A…"}]).map(o=>`<option value="${escapeHTML(o.id)}" ${fields[key]===o.id?"selected":""}>${escapeHTML(o.label)}</option>`).join("")}
    </select></label>`;
  const numeric=(k:Dimension|"value",n:number)=>{
    const angular=k.endsWith("Deg");
    const integer=k==="lobes"||k==="teethA"||k==="teethB";
    const linear=!angular&&!integer&&d.kind!=="gear";
    const label=k==="value"?d.kind==="gear"?"齿数比 A/B":"每转行程":labels[k];
    const min=k==="phaseDeg"?-360:k==="dwellDeg"?0:integer?k==="lobes"?1:3:angular?1:0;
    const max=k==="lobes"?32:integer?5000:angular?360:undefined;
    const value=Number((linear?n/fromUserUnit(1,units):n).toPrecision(12));
    return `<label class="pm-row"><span>${label}</span><input id="${k==="value"?"mate-val":"tr-"+k}" required
      data-transmission="${k}" data-linear="${linear}" type="number" step="${integer?1:"any"}" aria-label="${label}"
      min="${min}" ${max===undefined?"":`max="${max}"`} value="${value}"><span class="unit">${angular?"°":linear?unitLabel(units):""}</span></label>`;
  };
  const dimensions=fields.transmission as Pick<TransmissionSpec,Dimension>|undefined;
  host.innerHTML=`<div class="property wm-panel transmission-panel">
    <div class="pm-head"><div class="pm-title-row">
      <strong>${d.editId?"编辑":""}${panel}</strong>
      <div class="pm-actions">
        <button type="button" class="iconbtn ok" id="pm-ok" title="确定 (Enter)">✓</button>
        <button type="button" class="iconbtn cancel" id="pm-cancel" title="取消 (Esc)">✕</button>
      </div>
    </div>
    <div id="pm-error" role="alert" class="pm-error" ${d.previewError?"":"hidden"}>${escapeHTML(d.previewError??"")}</div></div>
    <div class="pm-body">
      <div class="pm-group"><div class="pm-group-title">配合选择 (${d.refs.length}/2)</div>
        ${options("shaftA","输入轴 A",0)}
        ${options("shaftB",linearFollower(d.kind)?"直动方向 B":"输出轴 B",1)}
        <div class="tr-ref-actions">
          ${[0,1].map(i=>`<button type="button" class="${(d.replaceIndex??Math.min(1,d.refs.length))===i?"active":""}" data-slot="${i}" ${i>d.refs.length?"disabled":""}>点选 ${"AB"[i]}</button>`).join("")}
          <button id="mate-clear-refs" type="button" ${!d.refs.length?"disabled":""}>清除</button>
        </div>
        <div class="pm-hint">${notes[d.kind]}</div>
      </div>
      <div class="pm-group"><div class="pm-group-title">${d.kind==="cam"?"运动规律":"传动参数"}</div>
        ${d.kind==="cam"?options("camLaw","凸轮规律",0):""}
        ${dimensions?Object.entries(dimensions).map(([k,n])=>numeric(k as Dimension,n)).join(""):numeric("value",d.value)}
        ${d.kind==="chain"?"":`<label class="pm-check"><input id="mate-reverse" type="checkbox" ${d.flip?"checked":""}/>${d.kind==="belt"?"交叉皮带":d.kind==="cam"?"反转从动方向":"反转传动方向"}</label>`}
        ${d.kind==="cam"?`<button id="tr-curve" class="tr-continue" type="button">试算运动曲线…</button>`:""}
      </div>
      <div class="pm-group"><div class="pm-group-title">计算结果</div>
        <div id="tr-report" aria-live="polite" class="pm-hint">${escapeHTML(d.previewError?"":transmissionSummary(d,units))}</div>
      </div>
      <div class="pm-hint">${d.editId?"修改后以当前姿态重新计数。":"可在设计树右键驱动配合。"}${powerKind(d.kind)?"传动配合不增加实体或质量。":""}</div>
      ${d.editId?"":`<button type="button" class="tr-continue" id="mate-add-next">添加并继续</button>`}
    </div></div>`;
  host.querySelector("#pm-ok")!.addEventListener("click",h.commitAndClose);
  host.querySelector("#pm-cancel")!.addEventListener("click",h.cancel);
  host.querySelector("#mate-add-next")?.addEventListener("click",h.commitAndContinue);
  host.querySelector("#mate-clear-refs")!.addEventListener("click",()=>h.update({refs:[],replaceIndex:undefined,drive:undefined,previewError:undefined}));
  host.querySelectorAll<HTMLButtonElement>("[data-slot]").forEach(b=>b.onclick=()=>h.update({replaceIndex:Number(b.dataset.slot)}));
  host.querySelector<HTMLInputElement>("#mate-reverse")?.addEventListener("change",e=>h.update({flip:(e.target as HTMLInputElement).checked}));
  for(const [i,key] of ["shaftA","shaftB"].entries()){
    const select=host.querySelector<HTMLSelectElement>("#tr-"+key)!;
    select.onchange=()=>h.update(transmissionReferencePatch(d,i,transmissionOptions(asm,d,i).get(select.value)));
  }
  const law=host.querySelector<HTMLSelectElement>("#tr-camLaw");
  const changed:TransmissionSpec={};
  const spec=()=>law?setCamLaw({...dimensions,...changed},law.value):{...dimensions,...changed};
  if(law)law.onchange=()=>h.update({transmission:spec()});
  host.querySelector("#tr-curve")?.addEventListener("click",h.camCurve);
  host.querySelectorAll<HTMLInputElement>("[data-transmission]").forEach(el=>el.oninput=()=>{
    const key=el.dataset.transmission! as Dimension|"value";
    if (!el.validity.valid){h.update({invalidInput:true,transmission:dimensions?spec():undefined});return}
    const value=el.dataset.linear==="true"?fromUserUnit(el.valueAsNumber,units):el.valueAsNumber;
    const invalidInput=!!host.querySelector("input:invalid");
    if(key==="value")h.update({value,invalidInput});
    else{
      changed[key]=value;
      h.update({transmission:spec(),customPitch:true,invalidInput});
    }
  });
}
