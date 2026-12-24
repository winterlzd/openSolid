import { expandViewportTriangles } from "./cad_transport";
import type { SheetStage, SheetStageInput, SheetStagePreview } from "./mygo";
import { changeBends, degrees, stageBendName, type BendAction } from "./sheet_stage";

export type StagePick=(kind:"panel"|"bend",index:number)=>void;
export type StageDisplay={
  show(p: SheetStagePreview, first:boolean, moving:boolean):void;
  fit():void;
  close():void;
};
type Host={
  open(dock:HTMLElement,pick:StagePick):StageDisplay;
  compute(input:SheetStageInput,signal:AbortSignal):Promise<SheetStagePreview|null>;
  plan():void;
  cancel():void;
};

// The viewport and labels both describe the last successful backend result.
// Do not predict bend angles or approximate the radii in the UI.
export function openSheetStage(host:Host):()=>void {
  const dock=document.createElement("section");
  dock.className="bend-dock";
  dock.setAttribute("aria-label","逐弯预览");
  dock.innerHTML=`
    <div class="bend-toolbar">
      <strong>逐弯预览</strong>
      <label>固定直段 <select data-fixed title="也可直接在图形区点选直面" disabled></select></label>
      <div class="bend-steps">
        <button data-step="previous" title="折回最近选中的折弯" disabled>上一步</button>
        <button data-step="next" title="按折弯表顺序展开下一道" disabled>下一步</button>
      </div>
      <button data-step="all" aria-label="全部展开" disabled><span class="bend-extra">全部</span>展开</button>
      <button data-step="fold" aria-label="全部折叠" disabled><span class="bend-extra">全部</span>折叠</button>
      <div class="bend-fill"></div>
      <button data-fit title="适合窗口 (F)" aria-label="适合窗口" disabled>适合<span class="bend-extra">窗口</span></button>
      <button data-plan title="查看完整展开图和导出">展开图</button>
      <button data-exit title="退出预览 (Esc)" aria-label="退出预览">退出<span class="bend-extra">预览</span></button>
    </div>
    <div class="bend-body">
      <div class="bend-list" role="group" aria-label="选择折弯"></div>
      <div class="bend-open">
        <label for="bend-progress">展开程度</label>
        <input id="bend-progress" type="range" min="0" max="100" step="1" value="100" disabled>
        <input aria-label="展开百分比" type="number" min="0" max="100" step="1" value="100" disabled><span>%</span>
      </div>
    </div>
    <div class="bend-status">
      <span role="status">正在读取折弯表…</span>
      <span>点直面固定 · 点折弯或编号切换 · Esc 退出</span>
    </div>`;
  const find=<T extends HTMLElement=HTMLButtonElement>(q:string)=>dock.querySelector<T>(q)!;
  const fixed=find<HTMLSelectElement>("[data-fixed]");
  const list=find<HTMLDivElement>(".bend-list");
  const status=find<HTMLSpanElement>('[role="status"]');
  const progress=find<HTMLInputElement>("[type=range]"), number=find<HTMLInputElement>("[type=number]");
  let selection:number[]=[];
  let percent=100, panel=0;
  let stage:SheetStage|undefined, stable:number[]=[];
  let timer:number|undefined, token=0;
  let active:AbortController|undefined, closed=false, slideQueued=false;
  const display=host.open(dock,(kind,index)=>{
    if(!stage||closed) return;
    if(kind==="panel"){
      if(panel===index) return;
      panel=index;
      fixed.value=String(index);
      schedule();
    } else change(index);
  });

  const renderControls=()=>{
    if(!stage) return;
    const empty=!selection.length, all=selection.length===stage.bends.length;
    find("[data-step=previous]").disabled=empty;
    find("[data-step=next]").disabled=all;
    find("[data-step=all]").disabled=all&&percent===100;
    find("[data-step=fold]").disabled=empty;
    fixed.value=String(panel);
    progress.value=number.value=String(percent);
    progress.disabled=number.disabled=empty;
    for(const el of list.querySelectorAll<HTMLButtonElement>("button")) {
      el.setAttribute("aria-pressed",String(selection.includes(+el.dataset.bend!)));
    }
  };

  function change(action:BendAction) {
    if(!stage) return;
    selection=changeBends(selection,stage.bends.length,action);
    if(action==="all"||action==="fold") percent=100;
    const row=typeof action==="number"?action:selection.at(-1);
    if(row) list.children.item(row-1)?.scrollIntoView({block:"nearest",inline:"nearest"});
    schedule();
  }

  function render(next:SheetStage) {
    if(!stage) {
      for(let i=1;i<=next.panelCount;i++) fixed.add(new Option(String(i),String(i)));
      fixed.disabled=false;
      find("[data-fit]").disabled=false;
      for(const b of next.bends){
        const row=document.createElement("button");
        row.type="button";
        row.dataset.bend=String(b.index);
        row.innerHTML=`<span>B${b.index}</span><span class="${b.original>0?"sheet-up":"sheet-down"}">${b.original>0?"↑":"↓"}</span><span class="bend-angle"></span>`;
        row.onclick=()=>change(b.index);
        list.append(row);
      }
    }
    stage=next;
    panel=stage.fixedPanel;
    if(!slideQueued) percent=stage.percent;
    stable=[...selection];
    for(const b of stage.bends) {
      const row=list.children.item(b.index-1) as HTMLButtonElement;
      row.title=stageBendName(b);
      row.setAttribute("aria-label",row.title);
      row.querySelector(".bend-angle")!.textContent=degrees(b.angle);
    }
    status.textContent=`已选 ${selection.length} / ${stage.bends.length} 道 · 固定直段 ${panel} · ${selection.length?"展开 "+stage.percent+"%":"折叠状态"}`;
    renderControls();
  }

  async function update(seq:number,moving:boolean) {
    if(closed||seq!==token) return;
    timer=undefined;
    slideQueued=false;
    const requested=percent;
    const job=active=new AbortController();
    try {
      const p=await host.compute({fixedPanel:panel,unfold:[...selection],percent},job.signal);
      if(closed||seq!==token) return;
      if(!p?.stage||!p.bodies?.length) throw new Error("未生成折弯预览");
      expandViewportTriangles(p.bodies);
      display.show(p,!stage,moving);
      render(p.stage);
    } catch(error) {
      if(closed||seq!==token||slideQueued&&percent!==requested) return;
      slideQueued=false;
      if(stage) {
        panel=stage.fixedPanel;
        percent=stage.percent;
        selection=[...stable];
        renderControls();
      }
      status.classList.add("error");
      status.textContent=(error instanceof Error?error.message:String(error))+(stage?"，已恢复上次预览":"");
    } finally {
      if(seq===token) {
        active=undefined;
        if(slideQueued&&percent!==requested) schedule(true);
        else dock.setAttribute("aria-busy","false");
      }
    }
  }
  function schedule(sliding=false) {
    status.classList.remove("error");
    dock.setAttribute("aria-busy","true");
    if(sliding) {
      // Allow a preview to finish during a continuous drag. Only the
      // latest percentage waits behind it, regardless of input frequency.
      number.value=String(percent);
      if(active) {slideQueued=true;return}
      if(timer===undefined) timer=window.setTimeout(()=>void update(token,true),45);
      return;
    }
    const seq=++token;
    active?.abort();
    clearTimeout(timer);
    renderControls();
    if(stage) status.textContent="正在更新折弯…";
    void update(seq,false);
  }

  find("[data-plan]").onclick=host.plan;
  find("[data-exit]").onclick=host.cancel;
  find("[data-fit]").onclick=()=>display.fit();
  fixed.onchange=()=>{panel=+fixed.value;schedule()};
  for(const a of ["next","previous","all","fold"] as const) find(`[data-step=${a}]`).onclick=()=>change(a);
  progress.oninput=()=>{percent=progress.valueAsNumber;schedule(true)};
  progress.onchange=()=>{
    if(timer!==undefined) { clearTimeout(timer);void update(token,true); }
  };
  number.onchange=()=>{
    const p=number.valueAsNumber;
    if(!Number.isInteger(p)||p<0||p>100){
      number.value=String(percent);
      status.classList.add("error");
      status.textContent="展开程度请输入 0 到 100 之间的整数";
      return;
    }
    percent=p;
    schedule();
  };
  number.onkeydown=e=>{
    if(e.key==="Enter"&&!e.isComposing) {
      e.preventDefault();
      number.blur();
    }
  };
  schedule();
  return ()=>{
    closed=true;
    ++token;
    clearTimeout(timer);
    active?.abort();
    display.close();
  };
}
