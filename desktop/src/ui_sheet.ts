import { Solid, type FlatPattern, type SheetSpec } from "./mygo";
import { bendModeLabel, bendRows, openBendImport } from "./ui_bend";
import { bendRule } from "./cad_transport";
import { fromUserUnit, unitLabel, type UnitSystem } from "./ui_values";
import type { FeaturePanelHandlers } from "./ui";

// The bend allowance, directions and centre positions are produced in Go.
// Only screen placement and conversion to the displayed units belong here.
function unitsValue(mm: number, units: UnitSystem): number {
  return Number((mm / fromUserUnit(1, units)).toPrecision(10));
}
function sizeLabel(mm: number, units: UnitSystem) {
  return String(Number(unitsValue(mm, units).toFixed(units === "MKS" ? 6 : units === "IPS" ? 5 : 3)));
}

export function sheetPreset(spec:SheetSpec,shape:string):SheetSpec {
  const {width,thickness,insideRadius,kFactor}=spec;
  const profile=shape==="tray"?{
      lengths:[15,80,15],angles:[90,90],fixedPanel:2,
      sideFlanges:["near","far"].map(edge=>({edge,panelKey:2,length:15,angle:90})),
    }:shape==="plate"?{lengths:[80],angles:[]}:
    shape==="box"?{lengths:[30,40,60,30],angles:[90,90,90],fixedPanel:2}:
    shape==="channel"?{lengths:[25,60,25],angles:[90,90],fixedPanel:2}:
    {lengths:[30,20,40],angles:[90,-90]};
  return {width,thickness,insideRadius,kFactor,...profile};
}

export function renderSheetFields(body: HTMLElement, spec: SheetSpec, units: UnitSystem, handlers: FeaturePanelHandlers, editing=false) {
  const label = unitLabel(units);
  const root = document.createElement("div");
  root.className = "sheet-params";
  const inherited = () => ({ mode: "", value: 0 });
  const current = { ...spec, lengths: [...spec.lengths], angles: [...spec.angles ?? []],
    sideFlanges:(spec.sideFlanges??[]).map(c=>({...c})),
    endCuts:(spec.endCuts??[]).map(c=>({...c})),
    bendDetails:spec.bendDetails?.map(b=>({...b})),
    bendRules: [...spec.angles??[],...spec.sideFlanges??[]].map((_,i) => bendRule(spec.bendRules?.[i] ?? inherited())),
    holes: (spec.holes ?? []).map(h => ({ ...h })) };
  const trimmed = current.endCuts.some(c=>c.edge==="end");
  const lockedEnd = trimmed || current.bendDetails?.some(d=>d.kind==="curl" && !d.atStart);
  const canPreset=!editing && !current.holes.length && !current.cutouts?.length;
  const lastUsed = () => current.holes.some(h => h.segment === current.lengths.length)
    || current.cutouts?.some(c => c.segment === current.lengths.length)
    || current.sideFlanges.some(s=>s.panelKey===(current.panelKeys?.at(-1)??current.lengths.length))
    || trimmed || current.fixedPanel === current.lengths.length || current.bendDetails?.at(-1)?.kind === "return";
  const holeField = (i: number, prop: "segment" | "offset" | "across" | "diameter", name: string) => {
    const value = current.holes[i]![prop];
    return `<input type="number" step="${prop === "segment" ? 1 : "any"}" required aria-label="安装孔 ${i+1} ${name}"
      data-hole="${i}" data-property="${prop}" value="${prop === "segment" ? value : unitsValue(value, units)}">`;
  };
  const field = (name: string, title: string, value: number, unit = label) => `
    <div class="pm-row"><label for="sm-${name}">${title}</label>
    <input type="number" step="any" required id="sm-${name}" data-field="${name}" value="${unit ? unitsValue(value, units) : value}"><span class="unit">${unit}</span></div>`;
  const extra = (i:number,key:string,title:string,value:number,angle=false)=>`
    <div class="pm-row"><label for="sm-${key}-${i}">${title}</label>
    <input type="number" step="any" required id="sm-${key}-${i}" data-row="${i}" data-extra="${key}" value="${angle?value:unitsValue(value,units)}"><span class="unit">${angle?"°":label}</span></div>`;
  root.innerHTML = `
    <div class="pm-group">
      <div class="pm-group-hd">钣金参数</div>
      <div class="pm-group-body">
        ${field("width", "板宽", spec.width)}
        ${field("thickness", "板厚", spec.thickness)}
        ${field("insideRadius", "内半径", spec.insideRadius)}
        ${field("kFactor", "K 因子", spec.kFactor, "")}
      </div>
    </div>
    <div class="pm-group">
      <div class="pm-group-hd">边线与折弯</div>
      <div class="pm-group-body">
        ${canPreset?`<div class="sheet-steps sheet-presets" title="重置直段与折弯">
          <button type="button" data-stock="plate">平板</button><button type="button" data-stock="channel">槽形</button>
          <button type="button" data-stock="z">Z 形</button><button type="button" data-stock="box">箱形</button>
          <button type="button" data-stock="tray">托盘</button>
        </div>`:""}
        <div class="pm-row"><label for="sm-fixed">固定面</label><select id="sm-fixed">
          ${current.lengths.map((_,i)=>`<option value="${i+1}" ${(current.fixedPanel||1)===i+1?"selected":""}>直段 ${i+1}</option>`).join("")}
        </select></div>
        <div class="sheet-segments">
          <span>段</span><span>直长 (${label})</span><span>转角 (°)</span>
          ${current.lengths.map((len, i) => `
            <strong>${i + 1}</strong><input type="number" step="any" required aria-label="直段 ${i + 1}" data-length="${i}" value="${unitsValue(len,units)}" ${current.bendDetails?.[i-1]?.kind === "jog" ? "readonly" : ""}>
            ${i < current.angles.length ? `<input type="number" step="any" required aria-label="折弯 ${i + 1}" data-angle="${i}" value="${current.angles[i]}" ${["return","hem"].includes(current.bendDetails?.[i]?.kind ?? "") ? "readonly" : ""}>` : "<span>终端</span>"}`).join("")}
        </div>
        <div class="sheet-steps">
          <button type="button" data-bend-add ${lockedEnd || current.lengths.length >= 256 ? "disabled" : ""}>＋ 添加折弯</button>
          <button type="button" data-bend-remove title="请先移除末段的开孔、裁剪或横向法兰，并检查固定直段" ${lastUsed() || current.lengths.length < 2 ? "disabled" : ""}>－ 移除末段</button>
        </div>
        <p class="pm-note">直长量到圆弧切点。正角向上折，负角向下折。板宽沿 Z 轴。</p>
        ${current.bendDetails?.map((b,i)=>b.kind==="hem"?extra(i,"hemGap",`卷边 ${i+1} 间隙`,(b.radius||current.insideRadius)*2):
          (b.kind==="jog"?extra(i,"jogHeight",`转折 ${i+1} 高度`,b.jogHeight??0):"")+
          (b.radius?extra(i,"radius",`${b.kind==="curl"?"圆卷边":"折弯"} ${i+1} 半径`,b.radius):"")).join("")??""}
      </div>
    </div>
    ${current.sideFlanges.map((s,i)=>{
      const panel=current.panelKeys?.length ? current.panelKeys.indexOf(s.panelKey)+1 : s.panelKey;
      return `<div class="pm-group"><div class="pm-group-hd">${s.edge==="near"?"近边":"远边"}法兰 · 直段 ${panel} · 折弯 ${current.angles.length+i+1}</div>
        <div class="pm-group-body">
          ${extra(i,"sideLength","切线长度",s.length)}
          ${extra(i,"sideAngle","折弯角",s.angle,true)}
          ${extra(i,"sideRadius","内半径",s.radius??0)}
          ${s.miterAngle?extra(i,"sideMiter","斜接角",s.miterAngle,true):""}
          <p class="pm-note">内半径为 0 时继承基体。</p>
          <button type="button" data-remove-side="${i}">移除${s.edge==="near"?"近边":"远边"}法兰</button>
        </div></div>`;
    }).join("")}
    ${current.endCuts.map((c,i)=>`<div class="pm-group"><div class="pm-group-hd">${c.edge==="start"?"起边":"末边"} · ${c.kind==="rip"?"撕裂":"斜接法兰"}</div>
      <div class="pm-group-body">
        ${c.kind==="rip"?extra(i,"depth","撕裂深度",c.depth!)+extra(i,"at","宽向位置",c.at!)+extra(i,"gap","缝宽",c.gap!):extra(i,"angle","斜接角",c.angle!,true)}
        <button type="button" data-remove-trim="${i}">移除${c.kind==="rip"?"撕裂":"斜切"}</button>
      </div></div>`).join("")}
    ${bendRows(current,label,mm=>unitsValue(mm,units))}
    <div class="pm-group">
      <div class="pm-group-hd">安装孔　${current.holes.length}</div>
      <div class="pm-group-body">
        ${current.holes.length ? `
          <div class="sheet-holes">
            <span>直段</span><span>段内</span><span>宽向</span><span>直径</span>
            ${current.holes.map((_,i) => holeField(i,"segment","直段") + holeField(i,"offset","段内距离") +
              holeField(i,"across","宽向距离") + holeField(i,"diameter","直径")).join("")}
          </div>
          <p class="pm-note">段内从该段起点量，宽向从 Z = 0 量。单位 ${label}。</p>
        ` : ""}
        <div class="sheet-steps">
          <button type="button" data-hole-add ${current.holes.length >= 64 ? "disabled" : ""}>＋ 添加圆孔</button>
          <button type="button" data-hole-remove ${current.holes.length ? "" : "disabled"}>－ 移除末孔</button>
        </div>
      </div>
    </div>
    <div class="pm-group">
      <div class="pm-group-hd">展开预览</div>
      <div class="pm-group-body" id="sheet-flat-summary" aria-live="polite">正在计算…</div>
    </div>`;
  body.appendChild(root);
  let generation=0;
  root.querySelectorAll<HTMLButtonElement>("[data-stock]").forEach(b=>b.onclick=()=>handlers.update({sheet:sheetPreset(current,b.dataset.stock!)}));
  root.querySelectorAll<HTMLButtonElement>("[data-remove-trim]").forEach(b=>b.onclick=()=>{
    handlers.update({sheet:{...current,endCuts:current.endCuts.filter((_,i)=>i!==Number(b.dataset.removeTrim))}});
  });
  root.querySelectorAll<HTMLButtonElement>("[data-remove-side]").forEach(b=>b.onclick=()=>{
    const index=Number(b.dataset.removeSide);
    handlers.update({sheet:{...current,sideFlanges:current.sideFlanges.filter((_,i)=>i!==index),
      bendRules:current.bendRules.filter((_,i)=>i!==current.angles.length+index)}});
  });
  const fixed=root.querySelector<HTMLSelectElement>("#sm-fixed")!;
  fixed.onchange=()=>handlers.update({sheet:{...current,fixedPanel:Number(fixed.value)}});
  root.querySelectorAll<HTMLSelectElement>("[data-bend-mode]").forEach(select=>{
    select.onchange=async()=>{
      const i=Number(select.dataset.bendMode);
      const mode=select.value;
      const error=root.querySelector<HTMLElement>(".sheet-rule-error")!;
      const seq=++generation;
      select.value=current.bendRules[i]!.mode;
      error.textContent="";
      try {
        const rule=bendRule(await Solid.changeBendMode(current,i,mode));
        if (!root.isConnected || seq!==generation) return;
        const rules=current.bendRules.slice();
        rules[i]=rule;
        handlers.update({sheet:{...current,bendRules:rules}});
      } catch(err) {
        if (seq===generation) error.textContent=err instanceof Error?err.message:String(err);
      }
    };
  });
  root.querySelector("[data-reset-bends]")?.addEventListener("click",()=>{
    handlers.update({sheet:{...current,bendRules:[]}});
  });
  root.querySelector("[data-import-bends]")?.addEventListener("click",()=>{
    openBendImport(root,current,bendRules=>handlers.update({sheet:{...current,bendRules}}));
  });
  function updateDirection(index:number,value:number) {
    const direction=root.querySelector(`[data-bend-mode="${index}"]`)?.previousElementSibling;
    if (!direction) return;
    direction.className=value>0?"sheet-up":"sheet-down";
    direction.textContent=String(index+1)+(value>0?"↑":"↓");
    direction.setAttribute("title",value+"°");
  }
  root.addEventListener("input", event => {
    const el = event.target;
    if (!(el instanceof HTMLInputElement)) return;
    generation++;
    const value = el.valueAsNumber;
    const { field, length, angle, hole, property, bendValue,extra,row } = el.dataset;
    if (Number.isFinite(value)) {
      if(extra && row!=null) {
        const i=Number(row), dimension=fromUserUnit(value,units);
        if(extra==="hemGap")current.bendDetails![i]!.radius=dimension/2;
        else if(extra==="radius"||extra==="jogHeight")current.bendDetails![i]![extra]=dimension;
        else if(extra==="at"||extra==="gap"||extra==="depth")current.endCuts[i]![extra]=dimension;
        else if(extra==="angle")current.endCuts[i]!.angle=value;
        else if(extra==="sideAngle") {
          current.sideFlanges[i]!.angle=value;
          updateDirection(current.angles.length+i,value);
        } else if(extra==="sideLength")current.sideFlanges[i]!.length=dimension;
        else if(extra==="sideRadius")current.sideFlanges[i]!.radius=dimension;
        else if(extra==="sideMiter")current.sideFlanges[i]!.miterAngle=value;
      } else if (bendValue != null) {
        const rule=current.bendRules[Number(bendValue)]!;
        rule.value=rule.mode==="k"?value:fromUserUnit(value,units);
      } else if (hole != null && property === "segment") current.holes[Number(hole)]!.segment = value;
      else if (hole != null && (property === "offset" || property === "across" || property === "diameter")) {
        current.holes[Number(hole)]![property] = fromUserUnit(value, units);
      } else if (length != null) current.lengths[Number(length)] = fromUserUnit(value, units);
      else if (angle != null) {
        current.angles[Number(angle)] = value;
        if (current.bendDetails?.[Number(angle)]?.kind === "jog") {
          const next = Number(angle)+1;
          current.angles[next] = -value;
          updateDirection(next,-value);
          root.querySelector<HTMLInputElement>(`[data-angle="${next}"]`)!.value = String(-value);
        }
        updateDirection(Number(angle),value);
      }
      else if (field === "width" || field === "thickness" || field === "insideRadius") current[field] = fromUserUnit(value, units);
      else if (field === "kFactor") {
        current.kFactor = value;
        root.querySelectorAll<HTMLInputElement>("[data-bend-value]:disabled").forEach(input=>input.value=String(value));
      }
    }
    const invalid = !!root.querySelector("input:invalid");
    fixed.disabled=invalid;
    root.querySelectorAll<HTMLButtonElement>("[data-stock],[data-remove-trim],[data-remove-side]").forEach(b=>b.disabled=invalid);
    root.querySelectorAll<HTMLSelectElement | HTMLButtonElement>("[data-bend-mode],[data-import-bends],[data-reset-bends]").forEach(b=>{
      b.disabled=invalid || (b.hasAttribute("data-reset-bends") && !current.bendRules.some(r=>r.mode));
    });
    const error=root.querySelector<HTMLElement>(".sheet-rule-error");
    if (error) error.textContent="";
    const ok = body.parentElement?.querySelector<HTMLButtonElement>("#pm-ok");
    if (ok) ok.disabled = invalid;
    root.querySelector<HTMLButtonElement>("[data-bend-add]")!.disabled = invalid || !!lockedEnd || current.lengths.length >= 256;
    root.querySelector<HTMLButtonElement>("[data-bend-remove]")!.disabled = invalid || current.lengths.length < 2 || lastUsed();
    root.querySelector<HTMLButtonElement>("[data-hole-add]")!.disabled = invalid || current.holes.length >= 64;
    root.querySelector<HTMLButtonElement>("[data-hole-remove]")!.disabled = invalid || !current.holes.length;
    const status = root.querySelector<HTMLElement>("#sheet-flat-summary")!;
    status.textContent = invalid ? "请填写所有数值" : "正在计算…";
    handlers.update({sheet:structuredClone(current),sheetInvalid:invalid},true);
  });
  root.querySelector("[data-hole-add]")!.addEventListener("click", () => {
    const segment = current.holes.length % current.lengths.length + 1;
    const length = current.lengths[segment-1]!;
    const used = current.holes.filter(h => h.segment === segment).length;
    const part = [0.5, 0.25, 0.75, 0.125, 0.875][used] ?? 0.5;
    const hole = { segment, offset: length / 2, across: current.width * part, diameter: Math.min(6, length / 3, current.width / 6) };
    handlers.update({ sheet: { ...current, holes: [...current.holes, hole] } });
    requestAnimationFrame(() => document.querySelector<HTMLInputElement>(`[data-hole="${current.holes.length}"]`)?.focus());
  });
  root.querySelector("[data-hole-remove]")!.addEventListener("click", () => {
    handlers.update({ sheet: { ...current, holes: current.holes.slice(0, -1) } });
  });
  root.querySelector("[data-bend-add]")!.addEventListener("click", () => {
    const nextKey = (keys: number[]) => {
      let key = 1;
      while (keys.includes(key)) key++;
      return key;
    };
    const bendDetails = current.bendDetails;
    const bendRules=current.bendRules.slice();
    bendRules.splice(current.angles.length,0,inherited());
    handlers.update({ sheet: { ...current, bendRules, lengths: [...current.lengths, 20],
      panelKeys: current.panelKeys && [...current.panelKeys, nextKey(current.panelKeys)],
      bendDetails: bendDetails && [...bendDetails, {key:nextKey(bendDetails.map((b,i) => b.key || i+1))}],
      angles: [...current.angles, (current.angles.at(-1) ?? -90) > 0 ? -90 : 90] } });
  });
  root.querySelector("[data-bend-remove]")!.addEventListener("click", () => {
    handlers.update({ sheet: { ...current, panelKeys:current.panelKeys?.slice(0,-1),
      bendDetails:current.bendDetails?.slice(0,-1), bendRules:current.bendRules.filter((_,i)=>i!==current.angles.length-1), lengths: current.lengths.slice(0, -1), angles: current.angles.slice(0, -1) } });
  });
}

function flatGraphic(p: FlatPattern, units: UnitSystem) {
  const scale = Math.min(490 / p.length, 184 / p.width);
  const w = scale * p.length, h = scale * p.width;
  const left = (580 - w) / 2, top = (244 - h) / 2;
  const bottom = top + h, right = left + w;
  const u = unitLabel(units);
  const length = sizeLabel(p.length, units), width = sizeLabel(p.width, units);
  const marks = p.bends.map((bend, i) => {
    const color = bend.angle > 0 ? "#2269a4" : "#b45420";
    const a = bend.allowance * scale;
    const x1=left+scale*(bend.from?.x??bend.center), y1=bottom-scale*(bend.from?.y??0);
    const x2=left+scale*(bend.to?.x??bend.center), y2=bottom-scale*(bend.to?.y??p.width);
    const sideways=!!bend.edge;
    const x=sideways?x1:x1-a/2, y=sideways?y1-a/2:y2;
    return `<rect x="${x}" y="${y}" width="${sideways?x2-x1:a}" height="${sideways?a:y1-y2}" fill="${color}" opacity="0.13"/>
      <path d="M${x1} ${y2}${sideways?"H"+x2:"V"+y1}" stroke="${color}" stroke-dasharray="7 3 2 3" stroke-width="1.4"/>
      ${p.bends.length <= 12 ? `<text x="${sideways?x1-10:x1}" y="${sideways?y1+4:y2-8}" fill="${color}">${i+1}</text>` : ""}`;
  }).join("");
  return `<svg class="sheet-flat-svg" role="img" aria-label="展开轮廓，长 ${length}，宽 ${width} ${u}" viewBox="0 0 580 258">
    ${p.outline?.length ? `<polygon points="${p.outline.map(pt=>[left+scale*pt.x,bottom-scale*pt.y].join(",")).join(" ")}" fill="#edf2f5" stroke="#32495e" stroke-width="1.4"/>` :
      `<rect x="${left}" y="${top}" width="${w}" height="${h}" fill="#edf2f5" stroke="#32495e" stroke-width="1.4"/>`}
    ${marks}
    ${(p.cutouts ?? []).map(c => `<rect x="${-scale*c.length/2}" y="${-scale*c.width/2}" width="${scale*c.length}" height="${scale*c.width}"
      rx="${scale*c.radius}" transform="translate(${left+scale*c.x} ${bottom-scale*c.y}) rotate(${-c.angle})" fill="white" stroke="#32495e" stroke-width="1.2"/>`).join("")}
    ${(p.holes ?? []).map(hole => `<circle cx="${left + scale*hole.x}" cy="${bottom - scale*hole.y}" r="${scale*hole.diameter/2}" fill="white" stroke="#32495e" stroke-width="1.2"/>`).join("")}
    <path d="M${left} ${bottom+5}v18m0 -6h${w}m0 6v-18M${right+6} ${top}h14m-5 0v${h}m5 0h-14" fill="none" stroke="#617d97"/>
    <path d="M${left} ${bottom+17}l7 -2v4zM${right} ${bottom+17}l-7 -2v4zM${right+15} ${top}l2 7h-4zM${right+15} ${bottom}l2 -7h-4z" fill="#617d97"/>
    <text x="290" y="${bottom+34}">${length}</text>
    <text transform="translate(${right+32} 122) rotate(-90)">${width}</text>
  </svg>`;
}

export function refreshSheetPreview(flat: FlatPattern | undefined, units: UnitSystem) {
  const el = document.querySelector<HTMLElement>("#sheet-flat-summary");
  if (!el) return;
  el.innerHTML = flat
    ? `<strong>${sizeLabel(flat.length,units)} × ${sizeLabel(flat.width,units)} ${unitLabel(units)}</strong>
       ${flatGraphic(flat, units)}<div><span class="sheet-up">┄ 上折</span>　<span class="sheet-down">┄ 下折</span></div>`
    : "当前参数无法展开";
}

export function showFlatDialog(flat: FlatPattern, units: UnitSystem, save: (format: "flat-dxf" | "bend-csv") => Promise<void>) {
  const dialog = document.createElement("dialog");
  dialog.className = "design-dialog flat-dialog";
  dialog.setAttribute("aria-label", "钣金展开图");
  const u = unitLabel(units);
  dialog.innerHTML = `<form method="dialog">
    <header><strong>钣金展开图</strong><button aria-label="关闭">×</button></header>
    <section>
      <div class="design-subtitle"><strong>${sizeLabel(flat.length,units)} × ${sizeLabel(flat.width,units)} ${u}</strong>
        <span>板厚 ${sizeLabel(flat.thickness,units)} ${u}　折弯 ${flat.bends.length} 处</span></div>
      ${flatGraphic(flat,units)}
      <p>净面积 ${Number((flat.netArea / fromUserUnit(1,units)**2).toPrecision(6))} ${u}²　切割总长 ${sizeLabel(flat.cutLength,units)} ${u}　轮廓 ${flat.contourCount} 个</p>
      ${flat.bends.length ? `<table><thead><tr><th>序号</th><th>方向</th><th>角度</th><th>补偿方式</th><th>有效 K</th><th>折弯中心 (${u})</th><th>余量 (${u})</th><th>扣除 (${u})</th></tr></thead>
        <tbody>${flat.bends.map((b,i) => `<tr><td>${i+1}</td><td class="${b.angle > 0 ? "sheet-up" : "sheet-down"}">${b.angle > 0 ? "上折" : "下折"}</td>
          <td>${Math.abs(b.angle)}°</td><td>${bendModeLabel(b.mode,b.inherited)}</td><td>${Number(b.effectiveK.toFixed(5))}</td>
          <td>${b.edge==="near"?"近边 Y ":b.edge==="far"?"远边 Y ":b.from?"X ":""}${sizeLabel(b.center,units)}</td><td>${sizeLabel(b.allowance,units)}</td><td>${b.noDeduction ? "—" : sizeLabel(b.deduction,units)}</td></tr>`).join("")}</tbody></table>` : ""}
      ${flat.holes?.length ? `<table class="flat-holes"><thead><tr><th>安装孔</th><th>直段</th><th>中心 X (${u})</th><th>中心 Y (${u})</th><th>直径 (${u})</th></tr></thead>
        <tbody>${flat.holes.map((h,i) => `<tr><td>${i+1}</td><td>${h.segment}</td><td>${sizeLabel(h.x,units)}</td>
          <td>${sizeLabel(h.y,units)}</td><td>${sizeLabel(h.diameter,units)}</td></tr>`).join("")}</tbody></table>` : ""}
      <p>从左下角量取折弯中心和孔位。DXF 采用毫米，外轮廓、圆孔和两个方向的折弯中心线分层输出。</p>
    </section>
    <footer><span role="alert"></span><button type="button" data-export-bends ${flat.bends.length?"":"disabled"}>导出折弯表 CSV…</button><button type="button" data-export-flat>导出展开 DXF…</button><button>关闭</button></footer>
  </form>`;
  const buttons = dialog.querySelectorAll<HTMLButtonElement>("[data-export-flat],[data-export-bends]:enabled");
  buttons.forEach(button => button.onclick = async () => {
    const error = dialog.querySelector("[role=alert]")!;
    error.textContent = "";
    buttons.forEach(b => b.disabled = true);
    try { await save(button.hasAttribute("data-export-bends") ? "bend-csv" : "flat-dxf"); }
    catch (err) { error.textContent = err instanceof Error ? err.message : String(err); }
    finally { buttons.forEach(b => b.disabled = false); }
  });
  dialog.onclose = () => dialog.remove();
  document.body.appendChild(dialog);
  dialog.showModal();
}
