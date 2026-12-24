import { type MotorKey, insertMotorKey, maxKeys, motorKeyError, motorPattern, motorTurns, moveMotorKey } from "./motor_keys";
import { motionNumber } from "./motion_chart";

type Preset = Parameters<typeof motorPattern>[1];

// The data grid and the plot edit the same local draft. Only one preview is
// requested when the dialog is accepted, even after a long pointer drag.
export function openMotorKeys(initial: MotorKey[], duration: number, rpm: number,
                              finish: (keys?: MotorKey[]) => void): HTMLDialogElement {
  let keys = initial.map(k => ({ ...k }));
  const dlg = document.createElement("dialog");
  dlg.className = "ms-key-dialog";
  dlg.setAttribute("aria-labelledby","mk-title");
  dlg.innerHTML = `<header>
      <strong id="mk-title">马达速度关键帧</strong><span>100% = ${motionNumber(rpm)} r/min</span>
    </header>
    <div class="mk-tools">
      <span>预设</span>
      <button type="button" data-pattern="ramp">梯形启停</button>
      <button type="button" data-pattern="reverse">正反转</button>
      <button type="button" data-pattern="dwell">中间停留</button>
      <button type="button" id="mk-reset">还原</button>
    </div>
    <div class="mk-chart">
      <div class="mk-labels"><span>100%</span><span>0%</span><span>−100%</span></div>
      <div class="mk-plot" aria-label="马达速度曲线" role="group">
        <svg viewBox="0 0 1000 200" preserveAspectRatio="none" aria-hidden="true">
          <path class="mk-line"/>
        </svg>
        <div class="mk-times">${[0,.25,.5,.75,1].map(u=>`<span>${motionNumber(u*duration)} s</span>`).join("")}</div>
      </div>
    </div>
    <div class="mk-help">拖动节点或按方向键微调，双击图表插入。节点间速度线性变化，负值反向。</div>
    <div class="mk-table">
      <table>
        <thead><tr><th>帧</th><th>时刻 (s)</th><th>速度 (%)</th><th>转速 (r/min)</th><th>编辑</th></tr></thead>
        <tbody></tbody>
      </table>
    </div>
    <div class="mk-summary" role="status"></div>
    <footer>
      <button id="mk-ok" type="button">确定</button>
      <button id="mk-cancel" type="button">取消</button>
    </footer>`;
  const plot = dlg.querySelector<HTMLElement>(".mk-plot")!;
  const line = plot.querySelector<SVGPathElement>(".mk-line")!;
  const summary = dlg.querySelector<HTMLElement>(".mk-summary")!;
  const body = dlg.querySelector("tbody")!;
  const ok = dlg.querySelector<HTMLButtonElement>("#mk-ok")!;
  const nodes: HTMLButtonElement[] = [];
  const rows: {time:HTMLInputElement, percent:HTMLInputElement, rpm:HTMLElement, add:HTMLButtonElement}[] = [];
  const timeOf = (e:MouseEvent,b:DOMRect) => Number(((e.clientX-b.left)/b.width*duration).toFixed(4));
  const percentOf = (e:MouseEvent,b:DOMRect) => Math.max(-100,Math.min(100,Math.round(100-(e.clientY-b.top)/b.height*200)));

  function select(i:number) {
    for(const [j,node] of nodes.entries()) {
      node.classList.toggle("mk-selected",j===i);
      body.rows[j]!.classList.toggle("mk-selected",j===i);
    }
  }

  function draw() {
    const err = motorKeyError(keys,duration);
    ok.disabled = !!err;
    summary.classList.toggle("mk-error",!!err);
    summary.textContent = err || `${keys.length} / ${maxKeys} 帧　净转角 ${motionNumber(360*motorTurns(keys,rpm))}°`;
    let path="";
    for(const [i,k] of keys.entries()) {
      const node=nodes[i]!, row=rows[i]!;
      const validTime=Number.isFinite(k.time) && k.time>=0 && k.time<=duration;
      const validSpeed=Number.isFinite(k.percent) && Math.abs(k.percent)<=100;
      const validOrder = !i || k.time-keys[i-1]!.time>=.0001-1e-12;
      row.time.setAttribute("aria-invalid",String(!validTime || !validOrder));
      row.percent.setAttribute("aria-invalid",String(!validSpeed));
      row.rpm.textContent=validSpeed ? motionNumber(k.percent*rpm/100) : "—";
      row.add.disabled=!!err || keys.length>=maxKeys || !keys[i+1] || keys[i+1]!.time-k.time<.0002-1e-12;
      node.hidden=!(validTime && validSpeed);
      if(node.hidden) continue;
      const x=k.time/duration, y=100-k.percent;
      node.style.left=100*x+"%";
      node.style.top=y/2+"%";
      node.title=`第 ${i+1} 帧　${k.time} s　${k.percent}%　${row.rpm.textContent} r/min`;
      node.setAttribute("aria-label",node.title);
      path+=`${i?"L":"M"}${1000*x} ${y}`;
    }
    line.setAttribute("d",err?"":path);
  }

  function sync(i:number,k:MotorKey) {
    keys[i]=k;
    rows[i]!.time.value=String(k.time);
    rows[i]!.percent.value=String(k.percent);
    draw();
  }

  function remove(i:number) {
    if(i>0 && i<keys.length-1){
      keys.splice(i,1);
      render(i);
    }
  }

  function insert(i:number, point?:MotorKey) {
    const next=insertMotorKey(keys,i,point);
    if(next!==keys) {
      keys=next;
      render(i+1);
    }
  }

  function addNode(i:number) {
    const node = document.createElement("button");
    node.type="button";
    node.className="mk-point";
    node.dataset.index=String(i);
    node.onfocus=()=>{
      select(i);
      body.rows[i]?.scrollIntoView({block:"nearest"});
    };
    node.onkeydown=e=>{
      if(e.ctrlKey||e.altKey||e.metaKey||e.isComposing)return;
      if(e.key==="Delete"||e.key==="Backspace"){e.preventDefault();remove(i);return}
      if(!e.key.startsWith("Arrow"))return;
      e.preventDefault();
      const step=e.shiftKey?10:1;
      const dt=(e.key==="ArrowLeft"?-1:e.key==="ArrowRight"?1:0)*step*duration/100;
      const dv=(e.key==="ArrowDown"?-1:e.key==="ArrowUp"?1:0)*step;
      const k=keys[i]!;
      if(!Number.isFinite(k.time+k.percent))return;
      sync(i,moveMotorKey(keys,i,k.time+dt,k.percent+dv));
    };
    node.onpointerdown=e=>{
      if(e.button!==0||!e.isPrimary)return;
      e.preventDefault();
      node.focus({preventScroll:true});
      const start=keys[i]!;
      const rect=plot.getBoundingClientRect();
      const dx=e.clientX, dy=e.clientY;
      node.setPointerCapture(e.pointerId);
      let dragged=false;
      node.onpointermove=p=>{
        if(p.pointerId!==e.pointerId||!node.hasPointerCapture(p.pointerId))return;
        if(!dragged && Math.hypot(p.clientX-dx,p.clientY-dy)<2)return;
        dragged=true;
        const t=Number((start.time+(p.clientX-dx)/rect.width*duration).toFixed(4));
        const v=Math.round(start.percent-(p.clientY-dy)/rect.height*200);
        sync(i,moveMotorKey(keys,i,t,v));
      };
      node.onpointercancel=()=>sync(i,start);
      node.onlostpointercapture=()=>{node.onpointermove=null;node.onpointercancel=null};
    };
    nodes.push(node);
    plot.append(node);
  }

  function render(focus?: number) {
    nodes.splice(0).forEach(node=>node.remove());
    rows.length=0;
    body.replaceChildren();
    for(const [i,k] of keys.entries()) {
      const tr=body.insertRow();
      const end=i===0 || i===keys.length-1;
      tr.innerHTML=`<th scope="row">${i+1}</th>
        <td><input type="number" aria-label="关键帧 ${i+1} 时刻" min="0" max="${duration}" step="any" required ${end?"readonly":""}></td>
        <td><input type="number" aria-label="关键帧 ${i+1} 速度" min="-100" max="100" step="any" required></td>
        <td class="mk-rpm"></td>
        <td><button type="button" class="mk-add" title="在下一段中点插入" aria-label="在第 ${i+1} 帧后插入">＋</button>
          <button type="button" class="mk-remove" title="删除关键帧" aria-label="删除第 ${i+1} 帧" ${end?"disabled":""}>−</button></td>`;
      const inputs=tr.querySelectorAll("input");
      const time=inputs[0]!,percent=inputs[1]!;
      time.value=String(k.time);
      percent.value=String(k.percent);
      const add=tr.querySelector<HTMLButtonElement>(".mk-add")!;
      const rpmCell=tr.querySelector<HTMLElement>(".mk-rpm")!;
      rows.push({time,percent,rpm:rpmCell,add});
      tr.addEventListener("focusin",()=>select(i));
      time.oninput=()=>{keys[i]!.time=time.valueAsNumber;draw()};
      percent.oninput=()=>{keys[i]!.percent=percent.valueAsNumber;draw()};
      add.onclick=()=>insert(i);
      tr.querySelector<HTMLButtonElement>(".mk-remove")!.onclick=()=>remove(i);
      addNode(i);
    }
    draw();
    if(focus!==undefined)rows[focus]!.percent.focus();
  }

  plot.ondblclick=e=>{
    if((e.target as Element).closest("button")||ok.disabled)return;
    const rect=plot.getBoundingClientRect();
    const time=timeOf(e,rect);
    insert(keys.findIndex(k=>k.time>time)-1,{time,percent:percentOf(e,rect)});
  };
  for(const button of dlg.querySelectorAll<HTMLButtonElement>("[data-pattern]")){
    button.onclick=()=>{ keys=motorPattern(duration,button.dataset.pattern as Preset); render() };
  }
  dlg.querySelector<HTMLButtonElement>("#mk-reset")!.onclick=()=>{keys=initial.map(k=>({...k}));render()};
  dlg.querySelector<HTMLButtonElement>("#mk-cancel")!.onclick=()=>dlg.close();
  ok.onclick=()=>{if(!motorKeyError(keys,duration))dlg.close("ok")};
  dlg.onkeydown=e=>{
    e.stopPropagation();
    if(e.isComposing)return;
    if(e.key==="Enter" && !(e.target instanceof HTMLButtonElement && !e.target.classList.contains("mk-point"))) {
      e.preventDefault();
      if(!e.repeat)ok.click();
    }
  };
  dlg.onclose=()=>{
    dlg.remove();
    finish(dlg.returnValue==="ok"?keys:undefined);
  };
  render();
  document.body.append(dlg);
  dlg.showModal();
  rows[0]!.percent.focus();
  return dlg;
}
