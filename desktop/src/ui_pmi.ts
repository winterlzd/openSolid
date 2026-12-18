import { nativeCanvas, nativeDialog, syncNative } from "./native_workspace";
import { Solid, type ModelDimensionEdit, type ModelMeasurement, type Snapshot, type ModelItemView } from "./mygo";
import { escapeHTML as esc, icon, showContextMenu } from "./ui";
import type { SelectionItem } from "./viewport";

const names:Record<string,string>={length:"边长",diameter:"直径",radius:"半径",width:"面间距",center:"中心距",location:"孔定位"};
const kinds:Record<string,string>={plane:"平面",cylinder:"圆柱面",line:"直线",circle:"圆边",arc:"圆弧"};
const message=(e:unknown)=>e instanceof Error?e.message:String(e);
const modelPick=(s:SelectionItem)=>s.kind==="edge"||s.kind==="face"?s.topoId:undefined;

export class ModelDimensionEditor {
  private readonly root=nativeCanvas?null!:document.createElement("div");
  private refs:string[]=[];
  private readonly choices=new Map<string,string>();
  private pending?:ModelDimensionEdit;
  private timer?:ReturnType<typeof setTimeout>;
  private version=0;
  private saving=false;
  private closed=false;
  private q=<T extends HTMLElement=HTMLElement>(id:string)=>this.root.querySelector<T>("#"+id)!;

  constructor(private readonly snap:Snapshot,private readonly auto:boolean,
    private readonly original:ModelMeasurement|undefined,selection:SelectionItem[],
    private readonly preview:(rows:ModelMeasurement[])=>void,private readonly finish:(next?:Snapshot)=>void){
    const current=original?.spec;
    this.refs=current?.refs.slice()??selection.flatMap(s=>modelPick(s)?[modelPick(s)!]:[]).slice(-2);
    let index=0;
    for(const [i,b] of snap.bodies.entries()){
      const body=snap.bodies.length>1?`实体 ${i+1} · `:"";
      for(const f of b.faceGroups??[]){
        if(!f.topoId || (!f.planar&&f.surfaceKind!=="cylinder"))continue;
        this.choices.set(f.topoId,body+`${f.planar?"平面":"圆柱面"} ${++index}${f.radius?" · Ø"+Number((2*f.radius).toFixed(5)):""}`);
      }
      for(const e of b.edgeGroups??[]){
        if(!e.topoId || !e.curveKind || !kinds[e.curveKind])continue;
        this.choices.set(e.topoId,body+`${kinds[e.curveKind]} ${++index}${e.radius?" · R"+Number(e.radius.toFixed(5)):""}`);
      }
    }
    const limits=current?.limits;
    if(nativeCanvas){
      this.data={...(auto?{locations:false}:{kind:current?.kind??""}),limits:{kind:"none",upper:0,lower:0,precision:2,...limits}};
      this.refresh();return;
    }
    this.root.className="property pmi-editor";
    this.root.innerHTML=`<div class="pm-head"><div class="pm-title-row">
      <strong>${icon("dimxpert")} ${auto?"自动尺寸方案":current?"编辑三维尺寸":"三维尺寸"}</strong>
      <div class="pm-actions"><button class="iconbtn ok" id="pm-ok" title="确定 (Enter)" disabled>✓</button>
      <button class="iconbtn cancel" id="pm-cancel" title="取消 (Esc)">✕</button></div></div></div>
      <div class="pm-body"><div class="pm-group"><div class="pm-group-hd">${auto?"标注范围":"标注对象"}</div><div class="pm-group-body">
      ${auto?`<div class="pm-row"><label for="pmi-body">实体</label><select id="pmi-body"><option value="">全部实体</option>${snap.bodies.map((b,i)=>`<option value="${i}">${esc(b.name||"实体 "+(i+1))}</option>`).join("")}</select></div>
        <label class="pmi-check"><input type="checkbox" id="pmi-locations"> 包含孔中心到基准边的距离</label>
        <p class="pm-note">识别外侧平行面和带完整圆边的圆柱面。保留已有标注，跳过重复项。</p>`
      :`<div class="pmi-picks"></div>
        <select id="pmi-choice" aria-label="添加标注对象"><option value="">也可在视口选边或面…</option>${[...this.choices].slice(0,600).map(([id,name])=>`<option value="${esc(id)}">${esc(name)} · ${esc(id)}</option>`).join("")}</select>
        <div class="pm-row"><label for="pmi-kind">尺寸类型</label><select id="pmi-kind"><option value="">自动识别</option><option value="diameter">直径</option><option value="radius">半径</option></select></div>
        <p class="pm-note">选直边、圆弧、圆柱面或两个平行面。两孔可标中心距，孔与平面可标定位尺寸。</p>`}
      </div></div>
      <div class="pm-group"><div class="pm-group-hd">公差与精度 · mm</div><div class="pm-group-body">
       <div class="pm-row"><label for="pmi-tol">类型</label><select id="pmi-tol">
       <option value="none">无公差</option><option value="precision">仅精度</option><option value="symmetric">对称公差</option><option value="deviation">上下偏差</option><option value="limits">极限尺寸</option></select></div>
       <div class="pm-row"><label for="pmi-upper">上偏差</label><input type="number" step="any" id="pmi-upper"></div>
       <div class="pm-row"><label for="pmi-lower">下偏差</label><input type="number" step="any" id="pmi-lower"></div>
       <div class="pm-row"><label for="pmi-precision">小数位数</label><select id="pmi-precision"><option value="">自动</option>${Array.from({length:7},(_,i)=>`<option value="${i}">${i} 位</option>`).join("")}</select></div>
      </div></div>
      <div class="pm-group"><div class="pm-group-hd">标注预览</div><div class="pm-group-body" aria-live="polite" id="pmi-feedback"></div></div>
      <p class="pm-note">参考尺寸随零件重建更新，不驱动零件形状。</p></div>`;
    const field=(key:string)=>this.q<HTMLInputElement>("pmi-"+key);
    field("tol").value=limits?.kind??"none";
    field("upper").value=String(limits?.upper??.1);
    field("lower").value=String(limits?.lower??(limits?.kind==="deviation"||limits?.kind==="limits"?0:-.1));
    field("precision").value=String(limits?.precision??"");
    if(!auto){
      const selected=current?.kind??"";
      field("kind").value=selected==="radius"||selected==="diameter"?selected:"";
      this.drawRefs();
      field("choice").onchange=()=>{
        if (field("choice").value) this.add(field("choice").value);
        field("choice").value="";
      };
    }
    this.root.oninput=()=>this.refresh();
    this.q("pm-ok").onclick=()=>void this.accept();
    this.q("pm-cancel").onclick=()=>this.finish();
    this.refresh();
  }

  private drawRefs(){
    const wrap=this.root.querySelector<HTMLElement>(".pmi-picks")!;
    wrap.replaceChildren();
    for (const id of this.refs) {
      const button=document.createElement("button");
      button.textContent=(this.choices.get(id)??"失效 · "+id)+"  ×";
      button.title="移除 "+id;
      button.onclick=()=>{
        this.refs=this.refs.filter(r=>r!==id);
        if(nativeCanvas){this.data.kind="";this.refresh();return}
    this.q<HTMLSelectElement>("pmi-kind").value="";
        this.drawRefs();this.refresh();
      };
      wrap.append(button);
    }
  }
  private add(id:string){
    if(this.refs.includes(id))return;
    this.refs=this.refs.slice(-1).concat(id);
    if(nativeCanvas){this.data.kind="";this.refresh();return}
    this.q<HTMLSelectElement>("pmi-kind").value="";
    this.drawRefs();this.refresh();
  }
  pick(item:SelectionItem){
    if(this.auto||this.saving)return;
    const id=modelPick(item);
    if(id)this.add(id);
  }
  private data:Partial<ModelDimensionEdit>={};
  nativeFields(){return {...this.data,...(this.auto?{}:{refs:this.refs})}}
  updateNative(patch:Partial<ModelDimensionEdit>){
    if(patch.refs)this.refs=patch.refs;
    Object.assign(this.data,patch);this.refresh()
  }
  private read():ModelDimensionEdit{
    if(nativeCanvas)return {...this.data,action:this.auto?"auto":"set",id:this.original?.spec.id,
      refs:this.auto?undefined:this.refs.slice(),limits:this.data.limits?.kind==="none"?undefined:this.data.limits};
    const field=(key:string)=>this.q<HTMLInputElement>("pmi-"+key);
    const kind=field("tol").value,upper=field("upper"),lower=field("lower");
    const decimals=this.q<HTMLSelectElement>("pmi-precision");
    upper.closest<HTMLElement>(".pm-row")!.hidden=kind==="none"||kind==="precision";
    lower.closest<HTMLElement>(".pm-row")!.hidden=kind!=="deviation"&&kind!=="limits";
    this.root.querySelector('label[for="pmi-upper"]')!.textContent=kind==="symmetric"?"± 公差":"上偏差";
    decimals.closest<HTMLElement>(".pm-row")!.hidden=kind==="none";
    decimals.options[0]!.disabled=kind==="precision";
    if(kind==="precision"&&!decimals.value)decimals.value="2";
    const edit:ModelDimensionEdit={action:this.auto?"auto":"set"};
    if(kind!=="none"){
      const a=kind==="precision"?0:upper.valueAsNumber;
      const b=kind==="deviation"||kind==="limits"?lower.valueAsNumber:0;
      if(!Number.isFinite(a)||!Number.isFinite(b))throw new Error("请输入有效的偏差值");
      edit.limits={kind,upper:a,lower:b,precision:decimals.value?Number(decimals.value):undefined};
    }
    if (this.auto){
      edit.locations=field("locations").checked;
      if(field("body").value!=="")edit.bodyIndex=Number(field("body").value);
    }else{
      if(!this.refs.length)throw new Error("请先选择标注对象");
      edit.id=this.original?.spec.id;
      const same=this.original && this.refs.length===this.original.spec.refs.length &&
        this.refs.every((r,i)=>r===this.original!.spec.refs[i]);
      if(!same)edit.refs=this.refs.slice();
      edit.kind=field("kind").value;
    }
    return edit;
  }
  private refresh(){
    const seq=++this.version;
    clearTimeout(this.timer);
    if(nativeCanvas){
      this.pending=undefined;
      const edit=this.read();
      this.timer=setTimeout(async()=>{
        try{const rows=await Solid.previewModelDimensions(edit,this.snap.docId,this.snap.revision);
          if(seq===this.version&&!this.closed){this.preview(rows);this.pending=edit}
        }catch(e){if(seq===this.version)void syncNative("notice",String(e))}
      },80);return;
    }
    const ok=this.q<HTMLButtonElement>("pm-ok"),info=this.q("pmi-feedback");
    ok.disabled=true;
    info.textContent="正在计算…";
    info.classList.remove("bad");
    this.pending=undefined;
    this.preview([]);
    this.timer=setTimeout(async()=>{
      try{
        const edit=this.read();
        const rows=await Solid.previewModelDimensions(edit,this.snap.docId,this.snap.revision);
        if(seq!==this.version||this.closed)return;
        this.preview(rows);
        info.innerHTML=`<strong>${rows.length} 个尺寸</strong>${rows.map(row=>`<div class="pmi-result"><span>${esc(names[row.spec.kind]??row.spec.kind)}</span><b>${esc(row.label)}</b></div>`).join("")}`;
        this.pending=edit;
        ok.disabled=false;
      }catch(e){
        if(seq!==this.version || this.closed)return;
        info.textContent=message(e);
        info.classList.add("bad");
      }
    },65);
  }
  mount(host:HTMLElement){if(this.root.parentElement!==host)host.replaceChildren(this.root);}
  dispose(){
    this.closed=true;this.version++;clearTimeout(this.timer);this.preview([]);
  }
  async accept(){
    if(!this.pending || this.saving || this.closed)return;
    this.saving=true;
    if(this.root)this.root.inert=true;
    try{
      const next=await Solid.applyModelDimensions(this.pending,this.snap.docId,this.snap.revision);
      if(!this.closed)this.finish(next);
    } catch(e) {
      this.saving=false;if(nativeCanvas){void syncNative("notice",String(e));return}this.root.inert=false;
      this.q("pmi-feedback").textContent=message(e);
      this.q("pmi-feedback").classList.add("bad");
    }
  }
}

export type SizeActions={
  edit:(id:string)=>void;
  change:(input:ModelDimensionEdit)=>void;
};
export function sizeMenu(row: ModelMeasurement,x:number,y:number,actions:SizeActions){
  const {id,hidden}=row.spec;
  showContextMenu([
    {id:"edit",label:row.error?"重新指定标注对象…":"编辑尺寸与公差…",icon:"dimension"},
    {id:hidden?"show":"hide",label:hidden?"显示":"隐藏",icon:"view"},
    {id:"move",label:"恢复自动位置",icon:"viewFit",disabled:!row.spec.offset||!!row.error},
    {id:"delete",label:"删除尺寸",icon:"trash",danger:true},
  ],x,y,cmd=>cmd==="edit"?actions.edit(id):actions.change({action:cmd,id}));
}

export function appendSizeManager(panel:HTMLElement,snap:Snapshot,actions:SizeActions){
  const body=panel.querySelector<HTMLElement>("#dimx-body");
  if(!body || snap.docType!=="part")return;
  const sizes=snap.modelDimensions??[];
  const group=document.createElement("div");
  group.className="pmi-group";
  group.innerHTML=`<div class="pm-group-hd">三维尺寸 · ${sizes.length}</div>`;
  if(!sizes.length)group.innerHTML+='<p class="pm-note">在「MBD 尺寸」中选择尺寸或自动尺寸方案。</p>';
  for(const row of sizes){
    const {spec}=row;
    const el=document.createElement("button");
    el.className="pmi-node"+(row.error?" issue":spec.hidden?" hidden-size":"");
    el.dataset.size=spec.id;
    el.innerHTML=`<span>${esc(names[spec.kind]??spec.kind)}</span><b>${esc(row.error?"引用失效":row.label)}</b><small>${spec.hidden?"隐藏":esc(spec.id)}</small>`;
    el.title=row.error||spec.refs.join(" / ");
    el.onclick=()=>actions.edit(spec.id);
    el.oncontextmenu=e=>{e.preventDefault();e.stopPropagation();sizeMenu(row,e.clientX,e.clientY,actions);};
    group.append(el);
  }
  const caption=document.createElement("div");
  caption.className="pm-group-hd";caption.textContent="草图驱动尺寸";
  body.prepend(group,caption);
}

export class ModelItemsEditor {
  private readonly root=nativeCanvas?null!:document.createElement("div");
  private readonly view!:HTMLSelectElement;
  private readonly id!:HTMLInputElement;
  private readonly info!:HTMLElement;
  private readonly ok!:HTMLButtonElement;
  private version=0;
  private saving=false;
  private closed=false;
  private timer?:ReturnType<typeof setTimeout>;
  constructor(private readonly snap:Snapshot,private readonly preview:(rows:ModelItemView[])=>void,
    private readonly finish:(next?:Snapshot)=>void){
    if(nativeCanvas){this.refresh();return}
    this.root.className="property pmi-editor model-items";
    const views=snap.drawing!.views.filter(v=>v.view.sourceKind!=="assembly" && !["detail","section"].includes(v.view.kind));
    this.root.innerHTML=`<div class="pm-head"><div class="pm-title-row">
      <strong>${icon("dimxpert")} 导入模型项目</strong>
      <div class="pm-actions"><button class="iconbtn ok" id="pm-ok" title="确定 (Enter)" disabled>✓</button>
      <button class="iconbtn cancel" id="pm-cancel" title="取消 (Esc)">✕</button></div></div></div>
      <div class="pm-body">
        <div class="pm-group"><div class="pm-group-hd">三维尺寸</div><div class="pm-group-body">
        <div class="pm-row"><label for="pmi-view">目标视图</label><select id="pmi-view"><option value="">所有合适视图</option>
          ${views.map(v=>`<option value="${esc(v.view.id)}">${esc(v.view.name)}</option>`).join("")}</select></div>
        <div class="pm-row"><label for="pmi-filter">尺寸编号</label><input type="text" id="pmi-filter" placeholder="留空导入可见项"></div>
        <p class="pm-note">只导入投影符合实际尺寸的项目，跳过本页已关联项。公差随源零件更新。</p></div></div>
        <div class="pm-group"><div class="pm-group-hd">预览</div><div class="pm-group-body" id="pmi-feedback" aria-live="polite"></div></div>
      </div>`;
    this.view=this.root.querySelector("#pmi-view")!;
    this.id=this.root.querySelector("#pmi-filter")!;
    this.info=this.root.querySelector("#pmi-feedback")!;
    this.ok=this.root.querySelector("#pm-ok")!;
    this.root.oninput=()=>this.refresh();
    this.ok.onclick=()=>void this.accept();
    this.root.querySelector<HTMLButtonElement>("#pm-cancel")!.onclick=()=>this.finish();
    this.refresh();
  }
  private data={viewId:"",filter:""};
  nativeFields(){return {...this.data}}
  updateNative(patch:Partial<typeof this.data>){Object.assign(this.data,patch);this.refresh()}
  private refresh(){
    const seq=++this.version;
    clearTimeout(this.timer);
    if(nativeCanvas){
      this.timer=setTimeout(async()=>{
        try{const rows=await Solid.previewModelItems(this.data.viewId,this.data.filter,this.snap.docId,this.snap.revision);
          if(seq===this.version&&!this.closed)this.preview(rows)
        }catch(e){if(seq===this.version)void syncNative("notice",String(e))}
      },80);return;
    }
    this.ok.disabled=true;
    this.info.textContent="正在排布…";
    this.info.classList.remove("bad");
    this.preview([]);
    this.timer=setTimeout(async()=>{
      try{
        const rows=await Solid.previewModelItems(this.view.value,this.id.value.trim(),this.snap.docId,this.snap.revision);
        if(seq!==this.version||this.closed)return;
        this.preview(rows);
        this.info.innerHTML=`<strong>${rows.length} 个尺寸</strong>${rows.map(r=>`<div class="pmi-result">
          <span>${esc(r.viewName)} · ${esc(r.id)}</span><b>${esc(r.label)}</b></div>`).join("")}`;
        this.ok.disabled=false;
      }catch(e){
        if(this.closed||seq!==this.version)return;
        this.info.textContent=message(e);this.info.classList.add("bad");
      }
    },80);
  }
  mount(host:HTMLElement){if(this.root.parentElement!==host)host.replaceChildren(this.root);}
  dispose(){this.closed=true;this.version++;clearTimeout(this.timer);this.preview([]);}
  async accept(){
    if(this.closed||this.saving||this.ok?.disabled)return;
    this.saving=true;if(this.root)this.root.inert=true;
    try{
      const next=await Solid.importModelItems(this.view?.value??this.data.viewId,this.id?.value.trim()??this.data.filter,this.snap.docId,this.snap.revision);
      if(!this.closed)this.finish(next);
    }catch(e){
      this.saving=false;if(nativeCanvas){void syncNative("notice",String(e));return}this.root.inert=false;
      this.info.textContent=message(e);this.info.classList.add("bad");
    }
  }
}
