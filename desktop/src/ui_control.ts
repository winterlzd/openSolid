import { nativeCanvas, nativeDialog, syncNative } from "./native_workspace";
import { Solid, type ControlEdit, type ControlView, type DrawingControl, type Snapshot, type Vec2 } from "./mygo";
import { escapeHTML as esc, icon, showContextMenu } from "./ui";

import { finishFields, finishInput, updateFinishFields } from "./ui_finish";
import { finishSpec } from "./cad_transport";

export type ControlMode = "datumTag"|"geometric"|"surfaceFinish";
export const controlNames: Record<string,string> = {
  straightness:"直线度",flatness:"平面度",circularity:"圆度",cylindricity:"圆柱度",
  lineProfile:"线轮廓度",surfaceProfile:"面轮廓度",angularity:"倾斜度",perpendicularity:"垂直度",
  parallelism:"平行度",position:"位置度",concentricity:"同轴度",symmetry:"对称度",runout:"圆跳动",totalRunout:"全跳动",
};

type ControlActions = {
  editControl(id:string, reattach?:boolean):void;
  deleteControl(id:string):void;
};

export function controlMenu(id:string,x:number,y:number,actions:ControlActions) {
  showContextMenu([
    {id:"edit",label:"编辑标注…",icon:"properties"},
    {id:"reattach",label:"重新关联引线…",icon:"geometric"},
    {id:"delete",label:"删除标注",icon:"trash",danger:true},
  ],x,y,action=>{
    if(action==="delete") actions.deleteControl(id);
    else if(action==="edit" || action==="reattach") actions.editControl(id,action==="reattach");
  });
}

const option=(key:string,name:string,current?:string) =>
  `<option value="${esc(key)}" ${key===current?"selected":""}>${esc(name)}</option>`;

// Pick an edge, place the box, then confirm one command. Keep the live paper
// coordinates in this tool session. Only the service can bind the reference.
export class ControlEditor {
  private root=nativeCanvas?null!:document.createElement("div");
  private phase:"edge"|"place"|"ready"="edge";
  private viewId="";
  private anchor?:Vec2;
  private pos?:Vec2;
  private request=0;
  private timer?:ReturnType<typeof setTimeout>;
  private saving=false;
  private closed=false;
  private valid=false;
  private bound=false;
  private readonly ok!:HTMLButtonElement;
  private readonly message!:HTMLElement;
  private readonly prompt!:HTMLElement;
  private readonly place!:HTMLButtonElement;
  constructor(private snap:Snapshot,private mode:ControlMode, private old:DrawingControl|undefined,
    reattach:boolean, private draw:(v?:ControlView,mark?:Vec2)=>void,private finish:(s?:Snapshot)=>void){
    const items=snap.drawing!.controls.filter(x=>!!x.item.label).map(x=>x.item);
    const next=[..."ABCDEFGHIJKLMNOPQRSTUVWXYZ"].find(c=>!items.some(t=>t.label===c))??"";
    const spec=old?.spec;
    const roughness=old?.finish == null ? undefined : finishSpec(old.finish);
    const datum=mode==="datumTag", surface=mode==="surfaceFinish";
    const title=datum?"基准特征符号":surface?"表面粗糙度":"形位公差";
    if(nativeCanvas){
      this.data=datum?{label:old?.label??next}:surface?{finish:roughness??{removal:"required",parameter:"Ra",value:3.2,precision:1}}:
        {spec:{kind:"flatness",value:0.1,precision:2,diameter:false,modifier:"",...spec,datums:[...(spec?.datums??[]),"","",""].slice(0,3)}};
      if(old){this.pos=old.pos;this.viewId=old.viewId;if(!reattach){this.anchor=old.anchor;this.phase="ready"}}
      this.refresh();return;
    }
    this.root.className="property pmi-editor gdt-editor";
    this.root.innerHTML=`<div class="pm-head"><div class="pm-title-row">
      <strong>${icon(mode)} ${title}</strong><div class="pm-actions">
      <button class="iconbtn ok" id="pm-ok" title="确定 (Enter)" disabled>✓</button>
      <button class="iconbtn cancel" id="pm-cancel" title="取消 (Esc)">✕</button></div></div></div>
      <div class="pm-body">
        <div class="pm-group"><div class="pm-group-hd">引线与放置</div>
        <div class="pm-group-body"><p id="gdt-prompt" class="pm-note"></p>
          <div class="pm-seg"><button id="gdt-edge">重选边线</button><button id="gdt-place">移动标注</button></div>
        </div></div>
        <div class="pm-group"><div class="pm-group-hd">${datum?"基准标识":surface?"表面要求":"公差框"}</div><div class="pm-group-body">
          ${surface?finishFields(roughness):datum?`<div class="pm-row"><label for="gdt-label">基准字母</label><input type="text" id="gdt-label" maxlength="1" value="${esc(old?.label??next)}"></div>
         <p class="pm-note">同页字母唯一。重命名时，引用这个基准的公差框会同步更新。</p>`:
          `<div class="pm-row"><label for="gdt-kind">公差特征</label><select id="gdt-kind">${Object.entries(controlNames).map(([k,v])=>option(k,v,spec?.kind??"position")).join("")}</select></div>
           <div class="pm-row"><label for="gdt-value">公差值</label><input type="number" id="gdt-value" required min="0" step="any" value="${spec?.value??.05}"><span class="unit">mm</span></div>
           <div class="pm-row"><label for="gdt-precision">小数位数</label><select id="gdt-precision">${[0,1,2,3,4,5,6].map(n=>option(String(n),String(n),String(spec?.precision??2))).join("")}</select></div>
           <label class="pm-check"><input type="checkbox" id="gdt-diameter" ${(spec?.diameter??!old)?"checked":""}>直径符号 Ø</label>
           <div class="pm-row"><label for="gdt-modifier">修饰符</label><select id="gdt-modifier">${option("","无",spec?.modifier)}${option("M","最大实体 Ⓜ",spec?.modifier)}${option("L","最小实体 Ⓛ",spec?.modifier)}</select></div>`}
        </div></div>
        ${datum||surface?"":`<div class="pm-group" id="gdt-datums"><div class="pm-group-hd">基准顺序</div><div class="pm-group-body">
         ${["第一基准","第二基准","第三基准"].map((label,i)=>{
           const id=spec?.datums?.[i];
           const missing=id && !items.some(d=>d.id===id);
           return `<div class="pm-row"><label for="gdt-ref-${i}">${label}</label><select id="gdt-ref-${i}">
             ${option("","无",id)}${missing?option(id,"失效 "+id,id):""}${items.map(d=>option(d.id,d.label!,id)).join("")}</select></div>`;
         }).join("")}
         <p class="pm-note">${items.length?"按顺序选用本页已定义的基准。":"如需引用基准，请先放置基准特征符号。"}</p>
        </div></div>`}
        <div class="pm-group"><div class="pm-group-hd">预览</div>
         <div class="pm-group-body"><div id="gdt-info" aria-live="polite"></div></div></div>
      </div>`;
    this.ok=this.root.querySelector("#pm-ok")!;
    this.message=this.root.querySelector("#gdt-info")!;
    this.prompt=this.root.querySelector("#gdt-prompt")!;
    this.place=this.root.querySelector("#gdt-place")!;
    this.root.querySelector<HTMLButtonElement>("#pm-cancel")!.onclick=()=>this.finish();
    this.ok.onclick=()=>void this.accept();
    this.root.querySelector<HTMLButtonElement>("#gdt-edge")!.onclick=()=>this.resetEdge();
    this.place.onclick=()=>{this.phase="place";this.refresh();};
    this.root.oninput=()=>{this.options();this.refresh();};
    this.root.onkeydown=e=>{
      if(e.isComposing || e.keyCode===229 || this.saving || this.closed)return;
      if(e.key==="Escape"){
        e.preventDefault();e.stopPropagation();this.finish();
      }else if(e.key==="Enter" && e.target instanceof HTMLInputElement){
        // A just-entered value can still have a pending preview. The service
        // validates this exact edit again as one revision-guarded operation.
        e.preventDefault();e.stopPropagation();void this.accept(true);
      }
    };
    if(old){
      this.pos=old.pos;
      this.viewId=old.viewId;
      if(!reattach){this.anchor=old.anchor;this.phase="ready";}
    }
    this.options();
    this.refresh();
  }

  private field(id:string){return this.root.querySelector<HTMLInputElement>("#gdt-"+id)!;}
  private options(){
    if(this.mode==="datumTag")return;
    if(this.mode==="surfaceFinish")return updateFinishFields(this.root);
    const kind=this.field("kind").value;
    this.field("diameter").disabled=["flatness","circularity","cylindricity","lineProfile","surfaceProfile","symmetry","runout","totalRunout"].includes(kind);
    this.field("modifier").disabled=!["position","parallelism","perpendicularity","angularity","straightness","flatness"].includes(kind);
    this.root.querySelector<HTMLElement>("#gdt-datums")!.hidden=["straightness","flatness","circularity","cylindricity"].includes(kind);
  }
  private data:Partial<ControlEdit>={};
  nativeFields(){return {...this.data}}
  updateNative(patch:Partial<ControlEdit>){Object.assign(this.data,patch);this.refresh()}
  private value():ControlEdit {
    const in_:ControlEdit={action:"set",id:this.old?.id,viewId:this.viewId,pos:this.pos,anchor:this.bound?this.anchor:undefined};
    if(nativeCanvas)return {...in_,...this.data,spec:this.data.spec?{...this.data.spec,datums:this.data.spec.datums?.filter(Boolean)}:undefined};
    if(this.mode==="surfaceFinish"){in_.finish=finishInput(this.root);return in_;}
    if(this.mode==="datumTag"){in_.label=this.field("label").value.trim().toUpperCase();return in_;}
    const val=this.field("value").valueAsNumber;
    if(!Number.isFinite(val) || val<=0)throw new Error("请输入大于 0 的公差值");
    const refs=this.root.querySelector<HTMLElement>("#gdt-datums")!.hidden ? [] : [0,1,2].map(i=>this.field("ref-"+i).value);
    if(refs.some((id,i)=>id && refs.slice(0,i).includes("")))throw new Error("请从第一基准开始依次选择");
    const modifier=this.field("modifier"), diameter=this.field("diameter");
    in_.spec={kind:this.field("kind").value,value:val,precision:Number(this.field("precision").value),
      diameter:!diameter.disabled && diameter.checked,modifier:modifier.disabled?"":modifier.value,datums:refs.filter(Boolean)};
    return in_;
  }
  private feedback(msg:string,error=false){
    if(nativeCanvas){if(error)void syncNative("notice",msg);return}
    this.message.textContent=msg;
    this.message.classList.toggle("invalid",error);
  }
  private resetEdge(){
    this.phase="edge";
    this.anchor=undefined;
    this.bound=false;
    this.refresh();
  }
  async pick(viewId:string,pos:Vec2){
    if(this.saving || this.closed)return;
    if(this.phase==="edge"){
      const seq=++this.request;
      try {
        if(!viewId)throw new Error("请在视图中选择一条直线或整圆");
        const probe=await Solid.previewDrawingControl({action:"probe",viewId,anchor:pos},this.snap.docId,this.snap.revision);
        if(seq!==this.request || this.closed)return;
        this.viewId=viewId;this.anchor=probe.item.anchor;this.bound=true;
        this.phase=this.old?"ready":"place";
        this.refresh();
      }catch(err){if(seq===this.request)this.feedback(String(err),true);}
    } else {
      this.pos=pos;
      this.phase="ready";
      this.refresh();
    }
  }
  hover(pos:Vec2){
    if(this.phase!=="place" || this.closed || this.saving)return;
    this.pos=pos;
    // Read the latest cursor position on each tick, even during a continuous move.
    if(this.timer===undefined)this.refresh(true);
  }
  private refresh(moving=false){
    clearTimeout(this.timer);
    this.timer=undefined;
    const seq=++this.request;
    if(nativeCanvas){
      this.valid=false;
      if(!this.anchor||!this.pos){this.draw(undefined,this.anchor);void syncNative("notice",this.anchor?"单击放置标注":"选择视图中的直线或整圆");return}
      this.timer=setTimeout(async()=>{
        this.timer=undefined;
        try{const result=await Solid.previewDrawingControl(this.value(),this.snap.docId,this.snap.revision);
          if(seq===this.request&&!this.closed){this.draw(result);this.valid=this.phase==="ready"}
        }catch(e){if(seq===this.request)this.feedback(String(e),true)}
      },moving?30:0);return;
    }
    this.valid=false;this.ok.disabled=true;
    this.place.disabled=!this.anchor;
    const view=this.snap.drawing!.views.find(v=>v.view.id===this.viewId)?.view.name??"";
    this.prompt.textContent=this.phase==="edge"?"选择投影视图的直线或整圆，避开相交点。":
      this.phase==="place"?`${view} · 移动光标预览，单击放置标注。`:`${view} · 单击可调整位置，确认后写入图纸。`;
    if(!this.anchor || !this.pos){this.draw(undefined,this.anchor);this.feedback(this.anchor?"等待放置标注":"等待选择边线");return;}
    const run=async()=>{
      try{
        const result=await Solid.previewDrawingControl(this.value(),this.snap.docId,this.snap.revision);
        if(this.closed || seq!==this.request)return;
        this.draw(result);
        this.feedback(`${result.caption ? result.caption+" · " : ""}引线起点 ${result.item.anchor.x.toFixed(2)}, ${result.item.anchor.y.toFixed(2)} mm`);
        this.valid=this.phase==="ready";
        this.ok.disabled=!this.valid;
      }catch(err){
        if(this.closed || seq!==this.request)return;
        this.draw(undefined,this.anchor);this.feedback(String(err),true);
      }
    };
    this.timer=setTimeout(()=>{this.timer=undefined;void run();},moving?24:0);
  }
  async accept(fromInput=false){
    if(this.phase!=="ready" || (!fromInput && !this.valid) || this.saving || this.closed)return;
    clearTimeout(this.timer);++this.request;
    this.saving=true;if(this.ok)this.ok.disabled=true;
    try{
      const st=await Solid.applyDrawingControl(this.value(),this.snap.docId,this.snap.revision);
      if(!this.closed)this.finish(st);
    }catch(e){this.feedback(String(e),true);this.saving=false;if(this.ok)this.ok.disabled=!this.valid;}
  }
  mount(panel:HTMLElement){panel.replaceChildren(this.root);}
  dispose(){this.closed=true;++this.request;clearTimeout(this.timer);this.draw();}
}
