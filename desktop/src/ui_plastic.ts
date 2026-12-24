import type { FaceRef, Plane, PlasticRules, PlasticSpec, Snapshot, WallReport } from "./mygo";
import type { CommandGroupSpec, FeatureDraft, FeaturePanelHandlers, UnitSystem } from "./ui";
import type { FeatureHandleSpec } from "./viewport";
import { escapeHTML, fromUserUnit, toUserUnit, unitLabel } from "./ui_values";
import { planarOptions, type FieldChoices } from "./mechanical_input";

const labels:Record<string,string>={
  boss:"螺丝柱", snapHook:"卡扣", rib:"加强筋", lip:"止口凸缘", groove:"止口凹槽", wall:"壁厚检查"
};

export const PLASTIC_ICONS:Record<string,string>={
  plasticBoss:`<path fill="#7bb9ed" stroke="#295f95" d="M5 6h14v12c0 4-14 4-14 0z"/><ellipse cx="12" cy="6" rx="7" ry="3.6" fill="#bfddfa" stroke="#295f95"/><ellipse cx="12" cy="6" rx="3.4" ry="1.7" fill="#fff" stroke="#295f95"/><path d="M8 8v11" stroke="#daefff"/>`,
  plasticSnap:`<path d="M4 21h16v-3H4z" fill="#adbfd0" stroke="#436484"/><path d="M8 18V3h5l5 5v3h-5v7z" fill="#80bef3" stroke="#295f95" stroke-width="1.3"/><path d="M13 3v8h5V8z" fill="#ffc75a" stroke="#926118"/>`,
  plasticRib:`<path fill="#b6c9dd" stroke="#435f7c" d="M2 16l9-5 11 5-10 6z"/><path fill="#6bb2ee" stroke="#235e91" stroke-width="1.2" d="M6 15l.7-11 11 5 .5 11z"/><path fill="#f9c36b" stroke="#986118" d="M6.7 4l2-1 11 5-2 1z"/>`,
  plasticLip:`<path d="M2 7l10-4 10 4v10l-10 5-10-5z" fill="#82baee" stroke="#2f6596"/><path fill-rule="evenodd" d="M2 7l10-4 10 4-10 5zM6 7l6-2 6 2-6 3z" fill="#ffd579" stroke="#94611c"/><path d="M12 12v10" stroke="#2f6596"/>`,
  plasticGroove:`<rect x="2" y="4" width="20" height="16" fill="#9acdf7" stroke="#386fa7" rx="3"/><rect x="5.5" y="7.5" width="13" height="9" rx="1.5" fill="#cce5fa" stroke="#975f0d" stroke-width="2.5"/>`,
  plasticWall:`<rect x="3" y="4" width="5" height="16" fill="#84b8ea" stroke="#315988"/><rect x="16" y="4" width="5" height="16" fill="#84b8ea" stroke="#315988"/><path d="M8 12h8m-5-3-3 3 3 3m2-6 3 3-3 3" stroke="#c33d35" stroke-width="1.5" fill="none"/>`,
};

export const PLASTIC_COMMANDS:CommandGroupSpec[]=[
  {id:"pl-fastening",label:"安装与支撑",items:[
    {id:"plastic:boss",label:"螺丝柱",icon:"plasticBoss",keywords:"mounting boss screw pilot radial ribs 安装凸台 塑料件 径向支撑筋 带筋柱"},
    {id:"plastic:snapHook",label:"卡扣",icon:"plasticSnap",keywords:"snap hook snap fit 搭扣 卡钩"},
    {id:"plastic:rib",label:"加强筋",icon:"plasticRib",keywords:"drafted rib 拔模 筋板"},
  ]},
  {id:"pl-lip",label:"壳体配合",items:[
    {id:"plastic:lip",label:"止口凸缘",icon:"plasticLip",keywords:"lip 凸止口 唇缘"},
    {id:"plastic:groove",label:"止口凹槽",icon:"plasticGroove",keywords:"lip groove 凹止口 槽"},
  ]},
  {id:"pl-check",label:"注塑设计",items:[
    {id:"plastic:wall",label:"壁厚检查",icon:"plasticWall",keywords:"wall thickness plastic DFM 壁厚规则"},
  ]},
];

export function initialPlastic(kind:string):PlasticSpec {
  const base={kind,x:0,y:0,rotation:0,nominalWall:2.5,thickness:1.25,height:9};
  switch(kind) {
    case "boss": return {...base,bore:3};
    case "snapHook":return {...base,height:16,width:7,thickness:1.5,hookDepth:1.5,hookHeight:.6,leadAngle:45};
    case "rib":return {...base,length:28,height:6,draft:1};
    case "lip":return {...base,length:36,width:24,height:2,cornerRadius:3};
    case "groove":return {...base,length:36,width:24,height:1.4,cornerRadius:3,clearance:.2};
    default:throw Error("未知塑料件命令");
  }
}

export function setBossRibs(p:PlasticSpec, enabled:boolean):PlasticSpec {
  if(p.kind!=="boss" || Boolean(p.ribCount)===enabled)return p;
  const next={...p};
  if(enabled) {
    next.ribCount=4;
    next.ribLength=Math.max(.05,Math.min(100000,2*p.nominalWall));
    next.ribThickness=Math.max(.01,Math.min(p.nominalWall*.5,(p.bore??0)/2+p.thickness));
  } else {
    delete next.ribCount;
    delete next.ribLength;
    delete next.ribThickness;
  }
  return next;
}

// Only auto-pick an unambiguous support on a single visible solid. Prefer
// front-facing broad caps, leaving the list and canvas available for edits.
export function plasticDefaultFaces(snap:Snapshot, picked:FaceRef[]):FaceRef[] {
  if (picked.length) return picked.slice(-1);
  const bodies=snap.bodies.filter(b=>!b.hidden&&!b.surface);
  if(bodies.length!==1)return [];
  const candidates=(bodies[0]?.faceGroups??[]).filter(f=>f.planar&&f.topoId&&f.normal.z>.999);
  candidates.sort((a,b)=>(b.area??0)-(a.area??0));
  const face=candidates[0];
  return face?[{topoId:face.topoId,normal:face.normal,point:face.origin}]:[];
}

type Key = Exclude<keyof PlasticSpec,"kind"> | "minimum"|"maximum"|"samples";
const names:Record<Key,string>={
  ribCount:"支撑筋数",ribLength:"筋伸出长度",ribThickness:"支撑筋厚",
  x:"偏移 X",y:"偏移 Y",rotation:"旋转角",nominalWall:"名义壁厚",height:"高度",thickness:"壁厚",
  bore:"底孔直径",width:"宽度",length:"长度",hookDepth:"扣合量",hookHeight:"钩端高度",leadAngle:"导入角",
  draft:"单侧拔模角",cornerRadius:"外圆角",clearance:"单侧间隙",minimum:"厚度下限",maximum:"厚度上限",samples:"采样点数"
};
const ribFields:Key[]=["ribCount","ribThickness","ribLength"];
const sections:Record<string,Key[]>={
  boss:["bore","thickness","height"],snapHook:["width","thickness","height","hookDepth","hookHeight","leadAngle"],
  rib:["length","thickness","height","draft"],lip:["length","width","cornerRadius","thickness","height"],
  groove:["length","width","cornerRadius","thickness","clearance","height"],
  wall:["minimum","maximum","samples"]
};
const help:Record<string,string>={
  boss:"底孔贯通柱身，止于支撑面。底板上的通孔需另行加工。",
  snapHook:"钩头沿局部 +X 伸出，导入角从水平面量起。",
  rib:"沿局部 X 拉伸，筋厚从根部向顶部对称收窄。",
  lip:"长度、宽度和圆角均按凸缘外轮廓标注。直角填 0。",
  groove:"输入配对凸缘的外形尺寸和壁厚，凹槽两侧分别增加间隙。",
  wall:"按面积沿法向取首次出射距离。对壁偏角超过 20° 的点不计入结果。整实体模式另排除穿过更薄截面的长射线。"
};

function menu(snap:Snapshot,d:FeatureDraft) {
  const list=planarOptions(snap,d.faces);
  if (d.wall) {
    for(const b of snap.bodies) {
      if(b.hidden||b.surface)continue;
      for(const f of b.faceGroups??[]) {
        if(!f.topoId||f.planar||list.has(f.topoId)||list.size>=256)continue;
        list.set(f.topoId,{ref:{topoId:f.topoId,point:f.origin,normal:f.normal},label:`${b.name||b.id} · 曲面 ${f.faceId}`});
      }
    }
  }
  return list;
}

function emptyFace(d:FeatureDraft) {
  return d.wall ? "选择待测面…" : d.op==="cut" ? "选择支撑面…" : "前视基准面 · 独立实体";
}

export function plasticFacePatch(d:FeatureDraft, ref?:FaceRef):Partial<FeatureDraft> {
  const faces=ref?[ref]:[];
  if(d.wall)return {faces,wall:{...d.wall,faceTopoId:ref?.topoId??""}};
  return {faces,merge:d.op!=="cut"&&!!ref&&(!d.faces.length||d.merge)};
}

export function plasticFields(d:FeatureDraft,snap:Snapshot) {
  const p=d.plastic, kind=p?.kind??"wall", fields:Record<string,unknown>={};
  const choices:FieldChoices={};
  fields.plasticSupport=d.faces[0]?.topoId??"";
  choices.plasticSupport=[{id:"",label:emptyFace(d)},...Array.from(menu(snap,d),([id,f])=>({id,label:f.label}))];
  if(p) {
    fields.pointPlacement=!!d.pointPlacement;
    if(d.faces.length&&d.op!=="cut")fields.merge=d.merge;
    const params:Record<string,number>={};
    for(const key of ["x","y","rotation",...sections[kind]!,"nominalWall"])params[key]=Number(p[key as keyof PlasticSpec]??0);
    if (kind==="boss") {
      fields.bossRibs=!!p.ribCount;
      if(p.ribCount) for(const k of ribFields)params[k]=Number(p[k as keyof PlasticSpec]??0);
    }
    fields.plastic=params;
  } else if(d.wall) {
    const {faceTopoId:_,wholeBody,...opts}=d.wall;
    fields.wholeBody=!!wholeBody;
    fields.wall=opts;
  }
  fields.previewVisible=d.previewVisible!==false;
  return {fields,choices,panel:labels[kind]!,hint:help[kind]!};
}

export function plasticMenuFace(snap:Snapshot,d:FeatureDraft,id:string) {
  return menu(snap,d).get(id)?.ref;
}


export function renderPlastic(host:HTMLElement,snap:Snapshot,d:FeatureDraft,h:FeaturePanelHandlers,units:UnitSystem) {
  const p=d.plastic, kind=p?.kind??"wall", list=menu(snap,d);
  const sub=p?.kind==="groove";
  const dimensions={...(p??d.wall)} as Partial<Record<Key,number>>;
  const dim=(key:Key)=>{
    const maxCount=key==="samples"?512:key==="ribCount"?12:0;
    const linear=!maxCount && !["rotation","draft","leadAngle"].includes(key);
    const unit=linear?unitLabel(units):maxCount?"":"°";
    const label=key==="height"&&sub?"槽深":sub&&key==="thickness"?"凸缘壁厚":names[key];
    const show=(num:number)=>Number((linear?num/fromUserUnit(1,units):num).toPrecision(12));
    const min=["rotation","x","y"].includes(key)?undefined:maxCount?1:key==="ribLength" ? .05 :
      ["draft","cornerRadius","clearance"].includes(key)?0:.01;
    return `<label class="pm-row"><span>${label}</span>
      <input type="number" data-param="${key}" aria-label="${label}" id="pl-${key}" required
        ${min===undefined?"":`min="${show(min)}"`} ${maxCount?`max="${maxCount}" step="1"`:'step="any"'}
        data-linear="${linear}" value="${show(dimensions[key]??0)}"><span class="unit">${unit}</span></label>`;
  };
  const select=`<select id="pl-support" aria-label="${p?"支撑面":"待测面"}">
    <option value="">${emptyFace(d)}</option>
    ${Array.from(list,([id,entry])=>`<option value="${escapeHTML(id)}" ${id===d.faces[0]?.topoId?"selected":""}>${escapeHTML(entry.label)}</option>`).join("")}
  </select>`;
  host.innerHTML=`<div class="property wm-panel plastic-panel">
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${d.editingFeatureId?"编辑":""}${labels[kind]}</strong>
        <div class="pm-actions">
          <button id="pm-ok" type="button" class="iconbtn ok" title="${d.wall?"完成":"确定"} (Enter)">✓</button>
          <button id="pm-cancel" type="button" class="iconbtn cancel" title="取消 (Esc)">✕</button>
        </div>
      </div>
      <div class="pm-error" role="alert" id="pm-error" hidden></div>
    </div>
    <div class="pm-body" id="pm-f-body">
      <div class="pm-group">
        <div class="pm-group-title">${p?"定位":"测量范围"}</div>
        <label class="pm-row"><span>${p?"支撑面":"待测面"}</span>${select}</label>
        ${d.wall?`<label class="pm-check"><input id="pl-whole" type="checkbox" ${d.wall.wholeBody?"checked":""}>检查整个实体</label>
          <div class="pm-hint">多实体零件请选择目标实体上的任意面。</div>`:""}
        ${p?`<label class="pm-check"><input id="pl-pick" type="checkbox" ${d.pointPlacement?"checked":""}>点选定位</label>
          <div class="pm-hint">${d.pointPlacement?"在平面单击，用点击位置更新偏移。":"单击平面可更换支撑，偏移从面包围盒中心量起。"}</div>
          ${dim("x")}${dim("y")}${dim("rotation")}`:""}
      </div>
      <div class="pm-group">
        <div class="pm-group-title">${p?"截面尺寸":"壁厚规则"}</div>
        ${sections[kind]!.map(dim).join("")}
        <div class="pm-hint">${help[kind]}</div>
        ${d.faces.length&&!sub&&p?`<label class="pm-check"><input id="pl-merge" type="checkbox" ${d.merge?"checked":""}>合并结果</label>`:""}
      </div>
      ${p?.kind==="boss"?`<div class="pm-group">
        <label class="pm-check"><input id="pl-ribs" type="checkbox" ${p.ribCount?"checked":""}>径向支撑筋</label>
        ${p.ribCount?ribFields.map(dim).join("")+`<div class="pm-hint">1 至 12 条等高筋，第一条沿局部 +X，随旋转角转动。长度从外圆量到筋端面中心。</div>`:""}
      </div>`:""}
      <div class="pm-group">
        <div class="pm-group-title">${p?"设计检查":"采样结果"}</div>
        ${p?dim("nominalWall"):""}
        <div id="pl-report" aria-live="polite" class="pm-hint">${p?"等待预览":"选择面后开始采样"}</div>
        ${d.wall?`<div class="wall-legend" aria-label="测点颜色"><span>偏薄</span><span>范围内</span><span>偏厚</span></div>`:""}
      </div>
      <label class="pm-check"><input id="pl-preview" type="checkbox" ${d.previewVisible===false?"":"checked"}>${p?"显示预览":"显示厚度标记"}</label>
    </div>
  </div>`;
  host.querySelector("#pm-ok")!.addEventListener("click",h.ok);
  host.querySelector("#pm-cancel")!.addEventListener("click",h.cancel);
  const picker=host.querySelector<HTMLSelectElement>("#pl-support")!;
  const whole=host.querySelector<HTMLInputElement>("#pl-whole");
  const values:Record<string,number>={};
  host.querySelector<HTMLInputElement>("#pl-ribs")?.addEventListener("change",e=>{
    const box=e.currentTarget as HTMLInputElement;
    const invalid=host.querySelector<HTMLInputElement>("[data-param]:invalid");
    if(invalid && (box.checked || !ribFields.includes(invalid.dataset.param as Key))) {
      box.checked=!box.checked;
      invalid.reportValidity();
      return;
    }
    h.update({plastic:setBossRibs({...p!,...values},box.checked)});
  });
  const wall=()=>({...d.wall!,...values,wholeBody:!!whole?.checked});
  picker.addEventListener("change",()=>{
    // Changing the target must preserve the latest entered limits and scope.
    const merge=host.querySelector<HTMLInputElement>("#pl-merge")?.checked??d.merge;
    h.update(plasticFacePatch({...d,merge,wall:d.wall?wall():undefined},list.get(picker.value)?.ref));
  });
  whole?.addEventListener("change",()=>h.update({wall:wall()},true));
  host.querySelector<HTMLInputElement>("#pl-pick")?.addEventListener("change",e=>h.update({pointPlacement:(e.target as HTMLInputElement).checked}));
  host.querySelector<HTMLInputElement>("#pl-merge")?.addEventListener("change",e=>h.update({merge:(e.target as HTMLInputElement).checked},true));
  host.querySelector<HTMLInputElement>("#pl-preview")!.addEventListener("change",e=>h.update({previewVisible:(e.target as HTMLInputElement).checked},true));
  // Only patch the dimension touched. A closure over the original draft
  // would revert previous inputs when tabbing through successive fields.
  const inputs=host.querySelectorAll<HTMLInputElement>("[data-param]");
  inputs.forEach(el=>el.addEventListener("input",()=>{
    if (!el.validity.valid){h.update({},true);return}
    values[el.dataset.param!]=el.dataset.linear==="true"?fromUserUnit(el.valueAsNumber,units):el.valueAsNumber;
    h.update(p?{plastic:{...p,...values}}:{wall:wall()},true);
  }));
}

const mm=(v:number,units:UnitSystem)=>Number(toUserUnit(v,units).toPrecision(5))+" "+unitLabel(units);
export function ruleSummary(r:PlasticRules|undefined,units:UnitSystem) {
  if (!r) return "";
  const summary:string[]=[];
  if (r.outerDiameter) summary.push("外径 "+mm(r.outerDiameter,units));
  if (r.ribReach) summary.push("轴心至筋端 "+mm(r.ribReach,units));
  if (r.ribRatio) summary.push("筋厚 / 名义壁厚 "+(r.ribRatio*100).toFixed(1)+"%");
  if (r.tipThickness) summary.push("筋顶厚度 "+mm(r.tipThickness,units));
  if (r.strainPercent) summary.push("悬臂应变估算 "+r.strainPercent.toFixed(2)+"%");
  if (r.ratio) summary.push("根部 / 名义壁厚 "+(r.ratio*100).toFixed(1)+"%");
  return [...summary,...r.hints].join("\n")||"截面尺寸有效";
}

export function wallSummary(r:WallReport,units:UnitSystem) {
  return [`最薄 (蓝) ${mm(r.thinnest.thickness,units)}`,`最厚 (紫) ${mm(r.thickest.thickness,units)}`,
    `平均 ${mm(r.mean,units)} · 有效 ${r.accepted} 点`,
    `偏薄 ${r.thin} · 偏厚 ${r.thick} · 排除 ${r.rejected}`,
    r.wholeBody?`整个实体 · ${r.measuredFaces} 个面有有效测点\n已排除 ${r.obstructed??0} 条跨薄区射线。有限采样可能遗漏局部薄壁。`:"采样结果仅代表选中面的测点。"].join("\n");
}

export function plasticHandle(frame:Plane|undefined,p:PlasticSpec):FeatureHandleSpec|null {
  if(!frame)return null;
  const {origin,xdir:u,ydir:v}=frame;
  const x=p.x??0, y=p.y??0, sign=p.kind==="groove"?-1:1;
  return {id:"plastic-height",origin:{x:origin.x+x*u.x+y*v.x,y:origin.y+x*u.y+y*v.y,z:origin.z+x*u.z+y*v.z},
    dir:{x:(u.y*v.z-u.z*v.y)*sign,y:(u.z*v.x-u.x*v.z)*sign,z:(u.x*v.y-u.y*v.x)*sign},
    value:p.height,unit:"mm",label:sign>0?"高度":"槽深",min:.05,max:10000};
}
