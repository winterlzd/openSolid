import type { AssemblyView, MotionExport, MotionPreview, MotionStudy, Snapshot } from "./mygo";
import { curveData, defaultSeries, initialMotor, motionNumber, motorChoices, motorProfiles, playbackFrame, seriesLabel, type MotionMetric } from "./motion_chart";
import { escapeHTML } from "./ui_values";
import { motorKeyError, motorPattern, rescaleKeys, type MotorKey, type MotorSettings } from "./motor_keys";
import { downloadMotionCSV } from "./motion_csv";
import { openMotorKeys } from "./ui_motor_keys";

type Handlers = {
  open(dock: HTMLElement): () => void;
  compute(study: MotionStudy, signal: AbortSignal): Promise<MotionPreview>;
  present(p: MotionPreview, frame: number, moving: boolean): void;
  restore(): void;
  change(): void;
  cancel(): void;
  save(study: MotionStudy, frame: number): Promise<Snapshot>;
  remove(): Promise<Snapshot>;
  export(study: MotionStudy, signal: AbortSignal): Promise<MotionExport>;
  done(s: Snapshot): void;
  notice(message:string): void;
};

type Option = {id:string; label:string};
const options = (choices:Option[], current:string) => choices.map(o =>
  `<option value="${escapeHTML(o.id)}" ${o.id === current ? "selected" : ""}>${escapeHTML(o.label)}</option>`).join("");
const failure = (err:unknown) => err instanceof Error ? err.message : String(err);
const symbols: Record<string,string> = {
  home:"M3 3h2v12H3zm12 0L6 9l9 6Z", prev:"M14 3 5 9l9 6Z",
  play:"M4 2v14l12-7Z", pause:"M4 2h4v14H4zm7 0h4v14h-4Z",
  next:"M4 3v12l9-6Z", end:"M13 3h2v12h-2zM3 3v12l9-6Z",
};
const icon=(id:string)=>`<svg width="16" height="16" viewBox="0 0 18 18" aria-hidden="true"><path fill="currentColor" d="${symbols[id]}"/></svg>`;
const button=(id:string,name:string,hint=name)=>`<button type="button" id="ms-${id}" title="${hint}" aria-label="${name}">${icon(id)}</button>`;

// The dock owns only display state. The PropertyManager edits the same
// motor on both hosts. All curves, poses and CSV data originate in Go.
export class MotionEditor {
  private readonly dock=document.createElement("section");
  private readonly closeDock:()=>void;
  private readonly motors:ReturnType<typeof motorChoices>;
  private spec:MotorSettings;
  private keyDialog?:HTMLDialogElement;
  private previousKeys?:MotorKey[];
  private panel?:HTMLElement;
  private data?: MotionPreview;
  private curve?:ReturnType<typeof curveData>;
  private channelKey="";
  private index=0;
  private playing=false;
  private saving=false;
  private disposed=false;
  private pending=false;
  private error="";
  private raf=0;
  private timer=0;
  private request?:AbortController;
  private download?:AbortController;
  private applyPose=false;
  private reverse=false;
  private removeArmed=false;
  private readonly find=<T extends HTMLElement=HTMLElement>(id:string)=>this.dock.querySelector<T>("#ms-"+id)!;

  constructor(private readonly assembly:AssemblyView, selected:string|undefined, private readonly h:Handlers){
    this.spec=initialMotor(assembly,selected);
    this.reverse=this.spec.rpm<0;
    this.motors=motorChoices(assembly);
    const dock=this.dock;
    dock.className="motion-dock";
    dock.setAttribute("aria-label","运动研究时间轴");
    dock.innerHTML=`<div class="ms-toolbar">
      <strong class="ms-tab">运动研究 1</strong>
      <div class="ms-controls" role="group" aria-label="回放">
        ${button("home","首帧","首帧 (Home)")}${button("prev","上一帧","上一帧 (←)")}
        ${button("play","播放","播放 / 暂停 (空格)")}${button("next","下一帧","下一帧 (→)")}${button("end","末帧","末帧 (End)")}
      </div>
      <select id="ms-rate" aria-label="播放速率">
        <option value="0.25">0.25×</option><option value="0.5">0.5×</option>
        <option value="1" selected>1×</option><option value="2">2×</option><option value="4">4×</option>
      </select>
      <label class="ms-loop"><input id="ms-loop" type="checkbox">循环</label>
      <output id="ms-time"></output>
      <div class="ms-spacer"></div>
      <button type="button" class="ms-export" id="ms-export" title="导出所有曲线的逐帧结果">导出 CSV</button>
      <button type="button" class="ms-close" id="ms-close" aria-label="关闭运动研究" title="取消并关闭 (Esc)">×</button>
    </div>
    <div class="ms-main">
      <div class="ms-results">
        <select id="ms-series" aria-label="运动曲线"></select>
        <select id="ms-metric" aria-label="结果类型">
          <option value="position">位置</option><option value="speed">速度</option>
          <option value="acceleration">加速度</option>
        </select>
        <strong id="ms-value"></strong><span id="ms-range"></span>
      </div>
      <div class="ms-graph">
        <div id="ms-axis"></div>
        <div class="ms-plot">
          <div id="ms-grid" aria-hidden="true"></div>
          <div id="ms-keys" aria-hidden="true"></div>
          <svg preserveAspectRatio="none" viewBox="0 0 1000 100" aria-hidden="true"><path id="ms-line"/></svg>
          <div id="ms-cursor"><i></i></div>
          <div id="ms-ticks"></div>
          <input id="ms-frame" type="range" min="0" max="1" value="0" step="1" aria-label="运动时间轴">
        </div>
        <div id="ms-state" role="status"></div>
      </div>
    </div>`;
    this.closeDock=h.open(dock);
    this.find("home").onclick=()=>this.seek(0);
    this.find("prev").onclick=()=>this.seek(this.index-1);
    this.find("play").onclick=()=>this.toggle();
    this.find("next").onclick=()=>this.seek(this.index+1);
    this.find("end").onclick=()=>this.seek(this.last);
    this.find("export").onclick=()=>void this.exportCSV();
    this.find("close").onclick=()=>this.cancel();
    this.find("series").onchange=()=>this.graph();
    this.find("metric").onchange=()=>this.graph();
    this.find("rate").onchange=()=>{ if(this.playing){ this.pause(); this.toggle() } };
    const slider=this.find<HTMLInputElement>("frame");
    slider.onpointerdown=()=>this.pause();
    slider.oninput=()=>this.seek(slider.valueAsNumber);
    document.addEventListener("visibilitychange",this.hidden);
    this.schedule(0);
  }

  get locked(){return this.saving}
  get last(){return (this.data?.result?.times.length ?? 1)-1}
  private get measured(){
    const n=Number(this.find<HTMLSelectElement>("series").value);
    return this.data?.result?.series[n];
  }
  private get metric(){return this.find<HTMLSelectElement>("metric").value as MotionMetric}
  private hidden=()=>{if(document.hidden)this.pause()};

  nativeProps() {
    const m=this.spec;
    const motor=this.motors.find(c=>c.id===m.mateId)!;
    const fields={motorMate:m.mateId,motorSide:m.driver,motorProfile:m.profile,motorRPM:Math.abs(m.rpm),motorReverse:this.reverse,
      motorDuration:m.duration,motorFPS:m.fps,motorApply:this.applyPose};
    const choices={motorMate:this.motors.map(({id,label})=>({id,label})),motorSide:motor.options,motorProfile:motorProfiles};
    const actions=[{id:"commit",label:"确定"},{id:"cancel",label:"取消"},{id:"calculate",label:"计算"}];
    if(m.profile==="keyframes")actions.push({id:"keys",label:"编辑关键帧…"});
    if(this.assembly.study)actions.push({id:"remove",label:this.removeArmed?"确认删除":"删除"});
    return {panel:"运动研究",fields,choices,actions,preview:this.status()};
  }

  mount(panel:HTMLElement) {
    if(this.panel===panel && panel.querySelector("#ms-settings"))return;
    this.panel=panel;
    this.rebuildSettings();
  }

  private rebuildSettings(){
    const host=this.panel;
    if(!host)return;
    const {fields:f,choices}=this.nativeProps();
    const select=(key:keyof typeof choices,label:string)=>`<label class="pm-row"><span>${label}</span>
      <select aria-label="${label}" data-motor="${key}">${options(choices[key],f[key])}</select></label>`;
    const input=(key:keyof typeof f,label:string,unit:string,min:number,max:number,step="any")=>
      `<label class="pm-row"><span>${label}</span>
        <input type="number" aria-label="${label}" data-motor="${key}" required min="${min}" max="${max}" step="${step}" value="${f[key]}">
        <span class="unit">${unit}</span></label>`;
    host.innerHTML=`<div class="property wm-panel ms-settings" id="ms-settings">
      <div class="pm-head">
        <div class="pm-title-row"><strong>运动研究</strong>
          <div class="pm-actions">
            <button type="button" id="pm-ok" class="iconbtn ok" title="保存研究 (Enter)">✓</button>
            <button type="button" id="pm-cancel" class="iconbtn cancel" title="取消 (Esc)">✕</button>
          </div>
        </div>
        <div id="pm-error" class="pm-error" role="alert" hidden></div>
      </div>
      <div class="pm-body">
        <div class="pm-group">
          <div class="pm-group-title">旋转马达</div>
          ${select("motorMate","驱动配合")}${select("motorSide","输入端")}${select("motorProfile","速度曲线")}
          <button type="button" class="relbtn" id="ms-edit-keys">编辑关键帧…</button>
          ${input("motorRPM","峰值转速","r/min",.001,6000)}
          <label class="pm-check"><input type="checkbox" data-motor="motorReverse" ${f.motorReverse?"checked":""}>反向旋转</label>
        </div>
        <div class="pm-group">
          <div class="pm-group-title">时间与采样</div>
          ${input("motorDuration","时长","s",.05,600)}
          ${input("motorFPS","采样率","帧/s",1,120,"1")}
          <button class="relbtn" id="ms-calc" type="button">重新计算</button>
          <div class="pm-hint" id="ms-summary"></div>
        </div>
        <div class="pm-group">
          <div class="pm-group-title">保存到装配体</div>
          <label class="pm-check"><input type="checkbox" data-motor="motorApply" ${f.motorApply?"checked":""}>应用当前帧的位置</label>
          <div class="pm-hint">确定后保存马达设置。只计算运动学，不检查碰撞或载荷。配合速度和加速度由采样估算。</div>
          ${this.assembly.study?`<button class="relbtn" id="ms-delete" type="button">删除研究</button>`:""}
        </div>
      </div>
    </div>`;
    const element=(id:string)=>host.querySelector<HTMLButtonElement>("#"+id)!;
    element("pm-ok").onclick=()=>void this.commit();
    element("pm-cancel").onclick=()=>this.cancel();
    element("ms-calc").onclick=()=>this.schedule(0);
    element("ms-edit-keys").onclick=()=>this.editKeys();
    if(this.assembly.study)element("ms-delete").onclick=()=>void this.remove();
    for(const el of host.querySelectorAll<HTMLInputElement|HTMLSelectElement>("[data-motor]")){
      el.addEventListener(el.type==="number"?"input":"change",()=>{
        const value=el instanceof HTMLSelectElement?el.value:el.type==="checkbox"?el.checked:el.valueAsNumber;
        this.field(el.dataset.motor!,value);
      });
    }
    this.refresh();
  }

  field(key:string,value:string|number|boolean) {
    if(this.saving||this.disposed||this.keyDialog)return;
    const m=this.spec;
    this.removeArmed=false;
    switch(key){
      case "motorMate":{
        const motor=this.motors.find(c=>c.id===value);
        if(!motor)return;
        this.spec={...m,mateId:motor.id,driver:motor.options[0]!.id};
        this.channelKey="";
        this.rebuildSettings();
        break;
      }
      case "motorSide":m.driver=String(value);break;
      case "motorProfile":{
        if(!motorProfiles.some(p=>p.id===value)||m.profile===value)return;
        m.profile=String(value);
        if(m.profile==="keyframes"){
          const duration=m.duration>=.05&&m.duration<=600?m.duration:2;
          m.keys=rescaleKeys(this.previousKeys,duration);
        }else if(m.keys){
          this.previousKeys=m.keys;
          delete m.keys;
        }
        break;
      }
      case "motorRPM":m.rpm=Number(value)>0 ? (this.reverse?-1:1)*Number(value) : 0;break;
      case "motorReverse":this.reverse=!!value;m.rpm=Math.abs(m.rpm)*(value?-1:1);break;
      case "motorDuration":{
        m.duration=Number(value);
        if(m.keys)m.keys=rescaleKeys(m.keys,m.duration);
        break;
      }
      case "motorFPS":m.fps=Number(value);break;
      case "motorApply":this.applyPose=!!value;this.refresh();return;
      default:return;
    }
    this.schedule(220);
  }


  editKeys(){
    if(this.disposed||this.saving||this.keyDialog||this.spec.profile!=="keyframes")return;
    const {duration,rpm,keys}=this.spec;
    if(!(duration>=.05 && duration<=600 && Math.abs(rpm)>=.001 && Math.abs(rpm)<=6000)){
      this.h.notice("请先输入有效的时长和转速");
      return;
    }
    this.pause();
    this.keyDialog=openMotorKeys(keys??motorPattern(duration),duration,rpm,draft=>{
      this.keyDialog=undefined;
      if(!draft||this.disposed)return;
      this.spec.keys=draft;
      this.removeArmed=false;
      this.schedule(0);
    });
  }

  private status(){
    if(this.error)return this.error;
    if(this.saving)return "正在保存运动研究…";
    if(this.pending)return "正在计算运动曲线…";
    if(!this.data?.result)return "请检查马达参数";
    const {times,series,warning}=this.data.result;
    const motor=series[0]!.position;
    return `${times.length} 帧 · ${series.length} 条曲线\n马达 ${motionNumber(Math.min(...motor))}° 至 ${motionNumber(Math.max(...motor))}°` +
      (warning?"\n"+warning:"");
  }

  private refresh(){
    if(this.disposed)return;
    const ready=!!this.data?.result;
    const state=this.find("state");
    state.textContent=ready?"":this.status();
    state.hidden=ready;
    this.dock.classList.toggle("ms-empty",!ready);
    for(const el of this.dock.querySelectorAll<HTMLButtonElement|HTMLInputElement|HTMLSelectElement>("button,select,input")){
      el.disabled=this.saving || (!ready && el.id!=="ms-close");
    }
    this.find<HTMLButtonElement>("export").disabled=!ready || this.saving || !!this.download;
    const p=this.panel;
    if(p){
      const alert=p.querySelector<HTMLElement>("#pm-error");
      if(alert){alert.hidden=!this.error;alert.textContent=this.error}
      const summary=p.querySelector<HTMLElement>("#ms-summary");
      if(summary)summary.textContent=this.error?"":this.status();
      const edit=p.querySelector<HTMLButtonElement>("#ms-edit-keys");
      if(edit){
        edit.hidden=this.spec.profile!=="keyframes";
        edit.textContent="编辑关键帧 ("+(this.spec.keys?.length??0)+")…";
      }
      for (const el of p.querySelectorAll<HTMLInputElement|HTMLButtonElement|HTMLSelectElement>("button,input,select")){
        el.disabled=this.saving || el.id==="pm-ok" && (!ready&&!this.pending || this.applyPose&&!ready);
      }
      const remove=p.querySelector<HTMLElement>("#ms-delete");
      if(remove)remove.textContent=this.removeArmed?"确认删除研究":"删除研究";
    }
    if(!ready) {
      for(const id of ["time","value","range"])this.find(id).textContent="";
      this.find("series").replaceChildren();
    }
    this.h.change();
  }

  private valid() {
    const m=this.spec;
    if(!Number.isFinite(m.rpm)||Math.abs(m.rpm)<.001||Math.abs(m.rpm)>6000)return "转速应在 0.001 至 6000 r/min 之间";
    if(!Number.isFinite(m.duration)||m.duration<.05||m.duration>600)return "时长应在 0.05 至 600 秒之间";
    if(!Number.isInteger(m.fps)||m.fps<1||m.fps>120)return "采样率应为 1 至 120 的整数";
    if(Math.ceil(m.fps*m.duration)>1200)return "采样间隔超过 1200 个，请缩短时长或降低采样率";
    if(m.profile==="keyframes")return motorKeyError(m.keys??[],m.duration);
    return "";
  }

  private interrupt(){
    this.pause();
    window.clearTimeout(this.timer);
    this.request?.abort();
    this.request=undefined;
    this.download?.abort();
    this.download=undefined;
    this.pending=false;
  }

  private schedule(delay:number) {
    if(this.disposed||this.saving)return;
    this.interrupt();
    if(this.data)this.h.restore();
    this.data=undefined;
    this.curve=undefined;
    this.error=this.valid();
    this.pending=!this.error;
    this.refresh();
    if(!this.pending)return;
    this.timer=window.setTimeout(()=>void this.compute(),delay);
  }

  private async compute() {
    const job=this.request=new AbortController();
    try{
      const p=await this.h.compute({...this.spec},job.signal);
      if(job.signal.aborted||this.disposed)return;
      const r=p.result;
      if(!r?.times.length || !r.series.length)throw new Error("未生成运动曲线");
      this.data=p;
      const select=this.find<HTMLSelectElement>("series");
      select.replaceChildren(...r.series.map((s,i)=>new Option(seriesLabel(s),String(i))));
      const retained=r.series.findIndex(s=>s.mateId+"/"+s.quantity===this.channelKey);
      select.value=String(retained>=0?retained:defaultSeries(r));
      this.index=0;
      this.find<HTMLInputElement>("frame").max=String(this.last);
      this.graph();
      this.paint(false);
    }catch(e){
      if(job.signal.aborted||this.disposed)return;
      this.error=failure(e);
      this.data=undefined;
      this.h.restore();
    }finally{
      if(this.request===job){this.request=undefined;this.pending=false;this.refresh()}
    }
  }

  private graph(){
    const s=this.measured;
    if(!s)return;
    this.channelKey=s.mateId+"/"+s.quantity;
    const c=this.curve=curveData(s,this.metric);
    const metric=this.find<HTMLSelectElement>("metric");
    const method=s.analytic?"解析":"差分";
    metric.options[1]!.text="速度 · "+method;
    metric.options[2]!.text="加速度 · "+method;
    metric.title=s.analytic?"根据马达和已核实的传动关系求导":"由求解位置差分得到，提高帧率可减小误差";
    this.dock.querySelector("#ms-line")!.setAttribute("d",c.path);
    const ticks=(node:HTMLElement,labels:string[])=>node.replaceChildren(...labels.map(text=>{
      const el=document.createElement("span");el.textContent=text;return el;
    }));
    const axis=this.find("axis");
    ticks(axis,c.ticks.map(motionNumber));
    for(const [i,node] of Array.from(axis.children).entries()){
      (node as HTMLElement).style.top=c.y(c.ticks[i]!)*100+"%";
    }
    const grid=this.find("grid");
    grid.replaceChildren(...c.ticks.map(n=>{
      const line=document.createElement("i");
      line.style.top=c.y(n)*100+"%";
      if(!n)line.className="zero";
      return line;
    }));
    ticks(this.find("ticks"),[0,.25,.5,.75,1].map(u=>motionNumber(u*this.spec.duration)+" s"));
    this.find("keys").replaceChildren(...(this.spec.keys??[]).slice(1,-1).map(k=>{
      const mark=document.createElement("i");
      mark.style.left=k.time/this.spec.duration*100+"%";
      return mark;
    }));
    const range=this.find("range");
    range.textContent=motionNumber(c.min)+" 至 "+motionNumber(c.max)+" "+c.unit;
    range.title=range.textContent;
    this.readout();
  }

  private readout(){
    const r=this.data?.result,c=this.curve;
    if(!r||!c)return;
    const i=this.index;
    const value=c.values[i]!;
    const time=r.times[i]!.toFixed(3)+" s";
    const display=motionNumber(value)+" "+c.unit;
    this.find("value").textContent=display;
    this.find("time").textContent=`${time}  ·  ${i} / ${this.last}`;
    const cursor=this.find("cursor");
    cursor.style.left=100*c.x(i)+"%";
    cursor.style.setProperty("--ms-dot",100*c.y(value)+"%");
    const slider=this.find<HTMLInputElement>("frame");
    slider.valueAsNumber=i;
    slider.setAttribute("aria-valuetext",`第 ${i} 帧，${time}，${display}`);
  }

  private paint(moving:boolean) {
    if(!this.data||this.disposed)return;
    this.h.present(this.data,this.index,moving);
    this.readout();
  }

  private safePaint(moving:boolean) {
    try{this.paint(moving)}
    catch(e){
      this.pause();
      this.error=failure(e);
      this.data=undefined;
      this.h.restore();
      this.refresh();
    }
  }

  private seek(i:number){
    if(this.saving||!this.data)return;
    this.pause();
    const next=Math.max(0,Math.min(this.last,i));
    if(this.index===next)return;
    this.index=next;
    this.safePaint(true);
  }

  private setPlaying(on:boolean){
    if(on===this.playing)return;
    this.playing=on;
    const b=this.find("play");
    b.innerHTML=icon(on?"pause":"play");
    b.setAttribute("aria-label",on?"暂停":"播放");
    this.dock.classList.toggle("ms-playing",on);
  }

  private pause(){
    window.cancelAnimationFrame(this.raf);
    this.setPlaying(false);
  }

  private toggle(){
    if(this.playing){this.pause();return}
    if(!this.data?.result||this.saving||this.disposed)return;
    if(this.index>=this.last)this.seek(0);
    if(!this.data?.result)return;
    const rate=Number(this.find<HTMLSelectElement>("rate").value);
    const loop=this.find<HTMLInputElement>("loop");
    const offset=this.data.result.times[this.index]!;
    const start=performance.now();
    this.setPlaying(true);
    const tick=(now:number)=>{
      if(!this.playing||this.disposed)return;
      const elapsed=offset+Math.max(0,now-start)*rate/1000;
      const {index,done}=playbackFrame(elapsed,this.spec.duration,this.last,loop.checked);
      if(index!==this.index){
        this.index=index;
        this.safePaint(!done);
      }
      if(done)this.pause();
      else if(this.playing)this.raf=requestAnimationFrame(tick);
    };
    this.raf=requestAnimationFrame(tick);
  }

  key(e:KeyboardEvent){
    if(e.isComposing||e.ctrlKey||e.shiftKey||e.metaKey||e.altKey||e.defaultPrevented)return false;
    if(e.key==="Escape"){
      e.preventDefault();
      if(!e.repeat)this.cancel();
      return true;
    }
    const target=e.target;
    const dockNavigation = target instanceof HTMLButtonElement && this.dock.contains(target) &&
      (["Home","End","ArrowLeft","ArrowRight"].includes(e.key) || e.key===" " && !!target.closest(".ms-controls"));
    if(!dockNavigation && target instanceof HTMLElement&&
      (target.matches("input:not([type=range]),select,textarea,button")||target.isContentEditable)){
      if(e.key==="Enter"&&target instanceof HTMLInputElement&&target.type==="number"&&this.panel?.contains(target)){
        e.preventDefault();
        if(!e.repeat&&target.reportValidity())void this.commit();
        return true;
      }
      return false;
    }
    const action:Record<string,()=>void>={
      " ":()=>{if(!e.repeat)this.toggle()},Home:()=>this.seek(0),End:()=>this.seek(this.last),
      ArrowLeft:()=>this.seek(this.index-1),ArrowRight:()=>this.seek(this.index+1),
      Enter:()=>{if(!e.repeat)void this.commit()},
    };
    if(!Object.hasOwn(action,e.key))return false;
    e.preventDefault();
    action[e.key]!();
    return true;
  }

  private async exportCSV(){
    if(!this.data||this.saving||this.disposed||this.download)return;
    this.pause();
    const job=this.download=new AbortController();
    this.refresh();
    try{
      const out=await this.h.export({...this.spec},job.signal);
      if(job.signal.aborted||this.disposed)return;
      downloadMotionCSV(out);
      if(out.csv||out.path)this.h.notice("已导出 "+(out.path||out.name));
    }catch(e){
      if(!job.signal.aborted&&!this.disposed)this.error=failure(e);
    }finally{
      if(this.download===job){this.download=undefined;this.refresh()}
    }
  }

  async commit(){
    if(this.saving||this.disposed||this.keyDialog)return;
    const invalid=this.panel?.querySelector<HTMLInputElement>("input:invalid");
    if(invalid){invalid.reportValidity();return}
    if(this.valid()||(!this.data&&!this.pending))return;
    if(this.applyPose&&!this.data){this.h.notice("请等待当前帧计算完成");return}
    await this.write(()=>this.h.save({...this.spec},this.applyPose?this.index:-1));
  }

  async remove(){
    if(!this.assembly.study||this.saving||this.disposed||this.keyDialog)return;
    if(!this.removeArmed){this.removeArmed=true;this.refresh();return}
    await this.write(this.h.remove);
  }

  private async write(op:()=>Promise<Snapshot>){
    this.interrupt();
    this.saving=true;
    this.error="";
    this.refresh();
    try{
      const s=await op();
      if(!this.disposed)this.h.done(s);
    }catch(e){
      if(!this.disposed){this.error=failure(e);this.saving=false;this.refresh()}
    }
  }

  redisplay(){if(this.data&&!this.playing)this.safePaint(false)}
  calculate(){if(!this.keyDialog)this.schedule(0)}
  cancel(){
    if(this.keyDialog){this.keyDialog.close();return}
    if(!this.disposed&&!this.saving)this.h.cancel();
  }

  dispose(){
    if(this.disposed)return;
    this.disposed=true;
    this.keyDialog?.close();
    this.interrupt();
    document.removeEventListener("visibilitychange",this.hidden);
    this.closeDock();
    this.panel=undefined;
    this.data=undefined;
  }
}
