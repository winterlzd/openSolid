import type { CamDiagram, MotionExport, TransmissionSpec } from "./mygo";
import type { UnitSystem } from "./ui_values";
import { escapeHTML, UNIT_SCALE_FROM_MM, unitLabel } from "./ui_values";
import { camBands, camChannels, camLaws, camPhases, camPlot, nearestCamPoint, setCamLaw } from "./cam_chart";
import { downloadMotionCSV } from "./motion_csv";

type Handlers={
  preview(p:TransmissionSpec,rpm:number,signal:AbortSignal):Promise<CamDiagram|null>;
  export(p:TransmissionSpec,rpm:number,signal:AbortSignal):Promise<MotionExport>;
  apply(law:string):void;
};

const number=(n:number)=>String(Number(n.toPrecision(6)));
const lawName=(id:string)=>camLaws.find(l=>l.id===id)?.label??"";
const message=(e:unknown)=>e instanceof Error?e.message:String(e);

// This dialog is shared by the native canvas and the browser property
// manager. Only Apply updates the draft. RPM never writes to the motor.
export function openCamCurve(spec:TransmissionSpec,flip:boolean,units:UnitSystem,h:Handlers){
  const dlg=document.createElement("dialog");
  dlg.className="cam-dialog";
  dlg.setAttribute("aria-labelledby","cam-title");
  const baseLaw=spec.camLaw||"harmonic";
  const len=unitLabel(units), scale=UNIT_SCALE_FROM_MM[units];
  const value=(n:number)=>number(scale*n);
  dlg.innerHTML=`<header><strong id="cam-title">凸轮运动曲线</strong>
      <span>升程 ${value(spec.lift??0)} ${len}　·　${spec.lobes||1} 周期/转　·　${flip?"反向":"正向"}</span>
    </header>
    <div class="cam-tools">
      <label>运动规律 <select id="cam-law">${camLaws.map(l=>`<option value="${l.id}" ${l.id===baseLaw?"selected":""}>${l.label}</option>`).join("")}</select></label>
      <label>试算转速 <input id="cam-rpm" type="number" min="0.001" max="6000" step="any" value="60" required> r/min</label>
      <label id="cam-overlay" hidden><input id="cam-compare" type="checkbox" checked><i></i> 原规律 · ${escapeHTML(lawName(baseLaw))}</label>
    </div>
    <div id="cam-error" role="alert" hidden></div>
    <div id="cam-chart">
      <div class="cam-stats">
        <div>单周期 <b id="cam-period"></b></div>
        <div>速度峰值 <b id="cam-vmax"></b></div>
        <div>加速度峰值 <b id="cam-amax"></b></div>
      </div>
      <div id="cam-scales">
        <div id="cam-bands"></div>
        <div id="cam-plots"></div>
        <div id="cam-axis"></div>
        <div id="cam-tracker" role="slider" tabindex="0" aria-label="主动轴转角" aria-valuemin="0"
          title="移动指针读数，方向键逐点查看，Home / End 跳到首尾">
          <i id="cam-cross"></i>
        </div>
      </div>
      <div class="cam-readout"><strong id="cam-phase"></strong><span id="cam-angle"></span><span id="cam-time"></span><span id="cam-jump"></span></div>
      <div id="cam-note"></div>
    </div>
    <div id="cam-pending" role="status">正在试算…</div>
    <footer><button id="cam-csv" type="button" title="导出当前规律一个周期的采样点和突变前加速度，长度单位为 mm">导出 CSV…</button>
      <span role="status" id="cam-status">试算转速不会写入马达</span>
      <button type="button" id="cam-ok">应用规律</button>
      <button type="button" id="cam-cancel">取消</button>
    </footer>`;
  const el=<T extends HTMLElement=HTMLElement>(name:string)=>dlg.querySelector<T>("#cam-"+name)!;
  const rpm=el<HTMLInputElement>("rpm"), law=el<HTMLSelectElement>("law");
  const apply=el<HTMLButtonElement>("ok"), csv=el<HTMLButtonElement>("csv");
  const compare=el<HTMLInputElement>("compare"), tracker=el("tracker");
  const chart=el("chart"), error=el("error"), pending=el("pending");
  let timer=0, request:AbortController|undefined, saving:AbortController|undefined;
  let result:CamDiagram|undefined, original:CamDiagram|undefined;
  let cursor=0, angle=0;
  let readers:((i:number)=>void)[]=[];

  function seek(index:number){
    const d=result;
    if(!d)return;
    cursor=Math.min(d.points.length-1,Math.max(0,index));
    const point=d.points[cursor]!;
    angle=point.angle;
    el("cross").style.left=100*angle/d.degrees+"%";
    el("angle").textContent="主动轴 "+number(angle)+"°";
    el("time").textContent=number(point.time)+" s";
    el("phase").textContent=camPhases[point.phase]??"";
    el("phase").className="cam-"+point.phase;
    el("jump").textContent=point.incomingAcceleration==null?"":`突变前 ${value(point.incomingAcceleration)} ${len}/s²`;
    for(const read of readers)read(cursor);
    tracker.setAttribute("aria-valuenow",String(angle));
    tracker.setAttribute("aria-valuetext",`${number(angle)}°，${camPhases[point.phase]}，行程 ${value(point.travel)} ${len}，速度 ${value(point.speed)} ${len}/s，加速度 ${value(point.acceleration)} ${len}/s²`);
  }

  function render(){
    const d=result;
    if(!d)return;
    const base=compare.checked?original:undefined;
    const peak=(n:number,other:number|undefined,suffix:string)=>{
      const delta=other?(n/other-1)*100:0;
      return `${value(n)} ${len}${suffix}${other?` <small>${delta>0?"+":""}${Number(delta.toFixed(1))}%</small>`:""}`;
    };
    el("period").textContent=number(d.degrees)+"° / "+number(d.period)+" s";
    el("vmax").innerHTML=peak(d.peakSpeed,base?.peakSpeed,"/s");
    el("amax").innerHTML=peak(d.peakAcceleration,base?.peakAcceleration,"/s²");
    const bands=camBands(d);
    el("bands").innerHTML=bands.map(b=>{
      const width=100*(b.end-b.start)/d.degrees;
      const label=camPhases[b.phase]!;
      return `<span class="cam-${b.phase}" style="width:${width}%" title="${label} ${number(b.start)}° – ${number(b.end)}°">${width>=8?label:""}</span>`;
    }).join("");
    const grid=[1,2,3,4,5,6,7].map(i=>`M${i*125} 0V100`).join("");
    const joins=bands.slice(1).map(b=>`M${1000*b.start/d.degrees} 0V100`).join("");
    const plots=el("plots");
    plots.replaceChildren();
    readers=camChannels.map(({key,label,suffix})=>{
      const plot=camPlot(key,d,base);
      const row=document.createElement("div");
      row.className="cam-track cam-"+key;
      row.innerHTML=`<div class="cam-meta"><span>${label} · ${len}${suffix}</span><strong></strong></div>
        <div class="cam-yticks"><span>${value(plot.high)}</span><span>${value(plot.low)}</span></div>
        <svg viewBox="0 0 1000 100" preserveAspectRatio="none" aria-hidden="true">
          <path class="cam-grid" d="${grid}M0 5H1000M0 95H1000"/>
          <path class="cam-joins" d="${joins}"/>
          <path class="cam-zero" d="M0 ${plot.y(0)}H1000"/>
          ${plot.reference?`<path class="cam-ghost" d="${plot.reference}"/>`:""}
          <path class="cam-line" d="${plot.path}"/>
        </svg><i class="cam-point"></i>`;
      plots.append(row);
      const point=row.querySelector<HTMLElement>(".cam-point")!, readout=row.querySelector("strong")!;
      return (i:number)=>{
        const p=d.points[i]!;
        readout.textContent=value(p[key]);
        point.style.left=100*p.angle/d.degrees+"%";
        point.style.top=plot.y(p[key])+"%";
      };
    });
    el("axis").innerHTML=[0,1,2,3,4].map(i=>`<span style="left:${25*i}%">${number(i*d.degrees/4)}°</span>`).join("");
    tracker.setAttribute("aria-valuemax",String(d.degrees));
    el("note").textContent=(d.accelerationJump?"加速度在分段交界处突变。":"加速度连续。")+"行程以 0° 为零点。仅计算理想直动从动件，不修改凸轮实体。";
    el("note").classList.toggle("warning",d.accelerationJump);
    seek(nearestCamPoint(d.points,angle));
    chart.hidden=false;
  }

  function buttons(){
    apply.disabled=csv.disabled=!result||!!saving;
    rpm.disabled=law.disabled=!!saving;
    compare.disabled=!result||!!saving;
  }
  function fail(text:string){
    pending.hidden=true;
    error.textContent=text;
    error.hidden=false;
  }
  function schedule(ms:number){
    clearTimeout(timer);
    request?.abort();
    result=original=undefined;
    error.hidden=true;
    pending.hidden=false;
    chart.hidden=true;
    buttons();
    el("overlay").hidden=law.value===baseLaw;
    el("status").textContent="试算转速不会写入马达";
    if(!rpm.validity.valid){
      fail("请输入 0.001 至 6000 r/min 的试算转速");
      return;
    }
    const job=request=new AbortController();
    timer=window.setTimeout(async()=>{
      const trial=law.value, speed=rpm.valueAsNumber;
      try{
        const [d,reference]=await Promise.all([
          h.preview(setCamLaw(spec,trial),speed,job.signal),
          trial!==baseLaw?h.preview(spec,speed,job.signal):undefined
        ]);
        if(!dlg.open||job.signal.aborted)return;
        if(!d?.points.length)throw Error("未获得凸轮曲线");
        result=d;
        original=reference??undefined;
        pending.hidden=true;
        render();
      }catch(e){
        if(job.signal.aborted||!dlg.open)return;
        result=undefined;
        fail(message(e));
      }finally{
        if(!job.signal.aborted&&dlg.open)buttons();
      }
    },ms);
  }

  tracker.onpointermove=tracker.onpointerdown=e=>{
    if(!result)return;
    if(e.type==="pointerdown"){
      tracker.focus({preventScroll:true});
      tracker.setPointerCapture(e.pointerId);
    }
    const rect=tracker.getBoundingClientRect();
    const index=nearestCamPoint(result.points,(e.clientX-rect.left)/rect.width*result.degrees);
    if(index!==cursor)seek(index);
  };
  tracker.onkeydown=e=>{
    if(!result)return;
    const step=e.shiftKey?10:1;
    const index=({ArrowLeft:cursor-step,ArrowRight:cursor+step,ArrowDown:cursor-step,
      ArrowUp:cursor+step,Home:0,End:result.points.length-1} as Record<string,number>)[e.key];
    if(index!=null){e.preventDefault();seek(index)}
  };
  compare.onchange=render;
  rpm.oninput=()=>schedule(70);
  law.onchange=()=>schedule(0);
  el("cancel").onclick=()=>dlg.close();
  apply.onclick=()=>{if(result&&!saving)dlg.close("apply")};
  csv.onclick=async()=>{
    if(!result||saving)return;
    const job=saving=new AbortController();
    buttons();
    error.hidden=true;
    try{
      const out=await h.export(setCamLaw(spec,result.law),rpm.valueAsNumber,job.signal);
      if(job.signal.aborted||!dlg.open)return;
      downloadMotionCSV(out);
      if(out.path||out.csv)el("status").textContent="已导出 "+(out.path||out.name);
    }catch(e){
      if(!job.signal.aborted&&dlg.open)fail(message(e));
    }finally{
      if(saving===job){saving=undefined;buttons()}
    }
  };
  dlg.onkeydown=e=>{
    e.stopPropagation();
    if(!e.isComposing&&e.key==="Enter"&&(e.target===rpm||e.target===tracker)){
      e.preventDefault();
      if(!e.repeat)apply.click();
    }
  };
  dlg.onclose=()=>{
    clearTimeout(timer);
    request?.abort();
    saving?.abort();
    dlg.remove();
    if(dlg.returnValue==="apply"&&result)h.apply(result.law);
  };
  document.body.append(dlg);
  schedule(0);
  dlg.showModal();
  law.focus();
}
