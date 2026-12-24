import type { BodyView, SheetForm, SheetSpec } from "./mygo";
import { availableSheetEdges, changeSheetTarget, isOccupied, setFormEdge, sheetEdgeNames,
  supportsSideFlange, toggleSheetTarget, transverse, type SheetTarget } from "./sheet_selection";
import type { FeatureHandleSpec } from "./viewport";
import { fromUserUnit, unitLabel, type UnitSystem } from "./ui_values";
import type { FeaturePanelHandlers } from "./ui";

export const sheetForms = {
  flange: "边线法兰", miter: "斜接法兰", hem: "卷边", curl: "圆卷边", jog: "转折",
  bend: "板内折弯", closedCorner: "闭合角", rip: "撕裂",
} as const;
type FormKind = keyof typeof sheetForms;
export function sheetFormLabel(kind: string) {
  return sheetForms[kind as FormKind] ?? "钣金成形";
}

// Use the actual terminal plane of the solved preview. Its outward normal
// includes the accumulated bend rotations and the fixed panel transform.
// Rips instead run inward from the original edge, at the specified Z.
export function sheetLengthHandle(form:SheetForm, bodies:Pick<BodyView,"faceGroups"|"positions">[]):FeatureHandleSpec|null {
  if (!form.edge || !form.length) return null;
  const body=bodies[0];
  const face = body?.faceGroups?.find(f=>f.planar && f.topoId?.split("#")[0]?.endsWith(":"+form.edge));
  if (!body || !face?.normal || !face.triCount) return null;
  // The face plane origin need not be its centre (often a corner).
  const pos=body.positions, first=9*face.triStart, end=first+9*face.triCount;
  if (first<0 || end>pos.length) return null;
  const mid=(offset:number)=>{
    let lo=Infinity,hi=-Infinity;
    for(let i=first+offset;i<end;i+=3){lo=Math.min(lo,pos[i]!); hi=Math.max(hi,pos[i]!);}
    return (lo+hi)/2;
  };
  const n=face.normal, c={x:mid(0),y:mid(1),z:mid(2)};
  const rip=form.kind==="rip";
  const value=form.length;
  const dir=rip?{x:-n.x,y:-n.y,z:-n.z}:n;
  const origin=rip?{...c,z:form.at??c.z}:{x:c.x-value*n.x,y:c.y-value*n.y,z:c.z-value*n.z};
  return {id:"sheet-length",value,dir,origin,min:.001,max:100000,unit:"mm",
    label:rip?"撕裂深度":form.kind==="curl"?"末端直长":"切线长度"};
}

export function initialSheetForm(kind: string, sheet: SheetSpec, picked?: string, topoId?:string): SheetForm {
  const cut=(edge:string)=>isOccupied(sheet,edge);
  const edge = picked && (!transverse(picked)||supportsSideFlange(kind)) ? picked :
    supportsSideFlange(kind)?["end","start","near","far"].find(e=>!cut(e))??"end":
    kind!=="rip" && cut("end") && !cut("start") ? "start" : "end";
  const length = Math.min(20, Math.round(sheet.width * .3 * 1000)/1000);
  const radius = sheet.insideRadius;
  switch (kind) {
    case "bend": return {kind, segment: Math.max(1, sheet.fixedPanel ?? 1), at: sheet.lengths[(sheet.fixedPanel || 1)-1]!/2, angle: 45, radius};
    case "hem": return {kind, edge, length: Math.min(12,length), angle: 180, gap: sheet.thickness};
    case "curl": {
      const r = Math.max(radius,2*sheet.thickness);
      return {kind,edge,length: Math.min(3,r/2),angle:270,radius:r};
    }
    case "miter": return setFormEdge(sheet,{kind,length,angle:90,radius,side:"both",miterAngle:45},edge,topoId);
    case "rip": return {kind, edge, at:sheet.width/2, length:Math.min(10, sheet.lengths[edge==="start"?0:sheet.lengths.length-1]!/2), gap: sheet.thickness};
    case "jog": return {kind, edge, length, angle:45, radius, height: Math.max(8, 2*radius+2*sheet.thickness)};
    case "closedCorner": return {kind,edge,gap:Math.min(.5,sheet.thickness/2)};
    case "flange": return setFormEdge(sheet,{kind,length,angle:90,radius},edge,topoId);
    default: throw new Error("未知钣金成形操作");
  }
}

const help: Record<FormKind,string> = {
  flange: "从折弯切点量取直长。内半径填 0 时使用基体设置。",
  miter: "斜接角从直段方向量起。近侧为板宽起点，远侧为板宽终点。",
  hem: "开口卷边折回 180°，间隙为两内表面的净距离。可反向折回。",
  curl: "卷曲角的绝对值须大于 180° 且小于 360°。末端直段从切点量起，避免碰到板面。展开采用 K 因子或折弯余量。",
  bend: "从所选直段的起点量到展开折弯中心，保持展开长度不变。",
  jog: "高度为平行板段中面距离。中间段长度按两次等角反向折弯计算。",
  closedCorner: "沿相互垂直的首末直段延伸或缩短。覆盖边与外侧齐平，对接边预留间隙。",
  rip: "从自由边切入一条通槽。位置从板宽起点量到槽中心，深度应小于末段直长。",
};

// Only collect values here. Go applies the form once to the original
// snapshot for every preview and again on acceptance, never cumulatively.
export function renderSheetForm(body:HTMLElement,sheet:SheetSpec,form:SheetForm,units:UnitSystem,handlers:FeaturePanelHandlers,others:SheetTarget[]=[]) {
  const current = {...form};
  const kind = form.kind as FormKind;
  const u = unitLabel(units);
  const dim = (key:keyof SheetForm,label:string,angle=false) => {
    const x = form[key];
    if(typeof x!=="number") return "";
    const value = angle ? x : Number((x / fromUserUnit(1,units)).toPrecision(10));
    return `<div class="pm-row"><label for="form-${key}">${label}</label>
      <input id="form-${key}" type="number" step="any" required data-form="${key}" value="${value}"><span class="unit">${angle?"°":u}</span></div>`;
  };
  const choice = (key:keyof SheetForm,label:string,options:string[][]) => `<div class="pm-row"><label for="form-${key}">${label}</label>
    <select id="form-${key}" data-form="${key}">${options.map(([v,s])=>`<option value="${v}" ${String(form[key])===v?"selected":""}>${s}</option>`).join("")}</select></div>`;
  const root=document.createElement("div");
  const edges=[["start","起边"],["end","末边"]];
  if (supportsSideFlange(kind)) edges.push(["near","近边"],["far","远边"]);
  const side=transverse(form.edge);
  const additional=supportsSideFlange(kind)?availableSheetEdges(sheet,form.edge!):[];
  const support=choice("segment",kind==="bend"?"直段":"支撑直段",sheet.lengths.map((_,i)=>[String(i+1),`直段 ${i+1}`]));
  root.className="sheet-params sheet-form";
  root.innerHTML=`<div class="pm-group"><div class="pm-group-hd">${sheetFormLabel(kind)}</div>
    <div class="pm-group-body">
      ${kind==="bend" ? support : choice("edge",kind==="closedCorner"?"覆盖边":"自由边",edges)}
      ${side?support:""}
      ${additional.length?`<fieldset class="sheet-edge-set">
        <legend>同时折弯 · 共 ${others.length+1} 条</legend>
        ${additional.map(edge=>{
          const other=others.find(s=>s.edge===edge);
          return `<label class="pm-check"><input type="checkbox" data-sheet-peer="${edge}" ${other?"checked":""}>
            ${sheetEdgeNames[edge]}${other?.segment?` · 直段 ${other.segment}`:""}</label>`;
        }).join("")}
      </fieldset>`:""}
      ${kind==="miter"?choice("side","裁剪侧",[["both","两侧"],["near",side?"直段起点":"近侧"],["far",side?"直段终点":"远侧"]]):""}
      ${dim("at",kind==="bend"?"中心距离":"宽向位置")}
      ${dim("length",kind==="rip"?"撕裂深度":kind==="curl"?"末端直长":"切线长度")}
      ${kind==="hem"?choice("angle","卷边方向",[["180","正向 180°"],["-180","反向 180°"]]):dim("angle",kind==="curl"?"卷曲角":"折弯角",true)}
      ${dim("miterAngle","斜接角",true)}
      ${dim("radius","内半径")}
      ${dim("gap",kind==="rip"?"缝宽":"间隙")}
      ${dim("height","转折高度")}
      ${form.angle!==undefined&&kind!=="hem"?' <button type="button" data-reverse-bend>⇄ 反向折弯</button>':""}
      <p class="pm-note">${side?"近边和远边沿所选直段折起，可正反折弯至 90°。长度从切点量取。":help[kind]}</p>
      ${supportsSideFlange(kind)?'<p class="pm-note">在图形区点选自由边，按住 Ctrl 加选或取消。所选各边使用同一组尺寸。</p>':
        kind!=="bend"?'<p class="pm-note">也可在图形区选择端面或端部边线。</p>':""}
    </div></div>
    <div class="pm-group"><div class="pm-group-hd">展开预览</div><div class="pm-group-body" id="sheet-flat-summary" aria-live="polite">正在计算…</div></div>`;
  body.appendChild(root);
  function update() {
    const invalid=!!root.querySelector("input:invalid");
    const ok=body.parentElement?.querySelector<HTMLButtonElement>("#pm-ok");
    if (ok) ok.disabled=invalid;
    root.querySelector<HTMLElement>("#sheet-flat-summary")!.textContent=invalid?"请填写所有数值":"正在计算…";
    handlers.update({sheetForm:{...current},sheetInvalid:invalid},true);
  }
  root.addEventListener("input",event=>{
    const el=event.target;
    if (!(el instanceof HTMLInputElement||el instanceof HTMLSelectElement)) return;
    if (el instanceof HTMLInputElement && el.dataset.sheetPeer) {
      if(root.querySelector("input:invalid")) {el.checked=!el.checked;return}
      handlers.update({sheetForm:current,sheetPeers:toggleSheetTarget(sheet,others,el.dataset.sheetPeer,el.checked)});
      return;
    }
    const key=el.dataset.form;
    if (!key || !(key in current)) return;
    if (key==="edge") {
      if (root.querySelector("input:invalid")) {el.value=current.edge!;return}
      handlers.update(changeSheetTarget(sheet,current,others,el.value));
      return;
    } else if (key==="side") current[key]=el.value;
    else if (key==="segment") {
      current.segment=Number(el.value);
      if(kind!=="bend"){update();return}
      current.at=sheet.lengths[current.segment-1]!/2;
      root.querySelector<HTMLInputElement>("#form-at")!.value=String(Number((current.at/fromUserUnit(1,units)).toPrecision(10)));
    } else if(key==="angle"||key==="miterAngle") current[key]=Number(el.value);
    else if(key==="at"||key==="length"||key==="radius"||key==="height"||key==="gap") current[key]=fromUserUnit(Number(el.value),units);
    update();
  });
  root.querySelector("[data-reverse-bend]")?.addEventListener("click",()=>{
    const input=root.querySelector<HTMLInputElement>("#form-angle")!;
    if (!input.checkValidity()) return;
    current.angle=-input.valueAsNumber;
    input.value=String(current.angle);
    update();
  });
}
