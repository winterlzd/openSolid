import { nativeCanvas, nativeDialog, syncNative } from "./native_workspace";
import { Solid, type FlatPattern, type SheetSpec } from "./mygo";
import { bendModeLabel, bendRows, openBendImport } from "./ui_bend";
import { bendRule } from "./cad_transport";
import { fromUserUnit, unitLabel, type FeaturePanelHandlers, type UnitSystem } from "./ui";

// The bend allowance, directions and centre positions are produced in Go.
// Only screen placement and conversion to the displayed units belong here.
function unitsValue(mm: number, units: UnitSystem): number {
  return Number((mm / fromUserUnit(1, units)).toPrecision(10));
}
function sizeLabel(mm: number, units: UnitSystem) {
  return String(Number(unitsValue(mm, units).toFixed(units === "MKS" ? 6 : units === "IPS" ? 5 : 3)));
}

export function renderSheetFields(body: HTMLElement, spec: SheetSpec, units: UnitSystem, handlers: FeaturePanelHandlers) {
  const label = unitLabel(units);
  const root = document.createElement("div");
  root.className = "sheet-params";
  const inherited = () => ({ mode: "", value: 0 });
  const current = { ...spec, lengths: [...spec.lengths], angles: [...spec.angles ?? []],
    bendRules: (spec.angles ?? []).map((_,i) => bendRule(spec.bendRules?.[i] ?? inherited())),
    holes: (spec.holes ?? []).map(h => ({ ...h })) };
  const lastUsed = () => current.holes.some(h => h.segment === current.lengths.length)
    || current.cutouts?.some(c => c.segment === current.lengths.length)
    || current.fixedPanel === current.lengths.length || current.bendDetails?.at(-1)?.kind === "return";
  const holeField = (i: number, prop: "segment" | "offset" | "across" | "diameter", name: string) => {
    const value = current.holes[i]![prop];
    return `<input type="number" step="${prop === "segment" ? 1 : "any"}" required aria-label="安装孔 ${i+1} ${name}"
      data-hole="${i}" data-property="${prop}" value="${prop === "segment" ? value : unitsValue(value, units)}">`;
  };
  const field = (name: string, title: string, value: number, unit = label) => `
    <div class="pm-row"><label for="sm-${name}">${title}</label>
    <input type="number" step="any" required id="sm-${name}" data-field="${name}" value="${unit ? unitsValue(value, units) : value}"><span class="unit">${unit}</span></div>`;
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
        <div class="sheet-segments">
          <span>段</span><span>直长 (${label})</span><span>转角 (°)</span>
          ${current.lengths.map((len, i) => `
            <strong>${i + 1}</strong><input type="number" step="any" required aria-label="直段 ${i + 1}" data-length="${i}" value="${unitsValue(len,units)}" ${current.bendDetails?.[i-1]?.kind === "jog" ? "readonly" : ""}>
            ${i < current.angles.length ? `<input type="number" step="any" required aria-label="折弯 ${i + 1}" data-angle="${i}" value="${current.angles[i]}" ${["return","hem"].includes(current.bendDetails?.[i]?.kind ?? "") ? "readonly" : ""}>` : "<span>终端</span>"}`).join("")}
        </div>
        <div class="sheet-steps">
          <button type="button" data-bend-add ${current.lengths.length >= 256 ? "disabled" : ""}>＋ 添加折弯</button>
          <button type="button" data-bend-remove title="删除前请移除或移动末段安装孔" ${lastUsed() || current.lengths.length < 2 ? "disabled" : ""}>－ 移除末段</button>
        </div>
        <p class="pm-note">直长量到圆弧切点。正角向上折，负角向下折。板宽沿 Z 轴。</p>
      </div>
    </div>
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
  root.addEventListener("input", event => {
    const el = event.target;
    if (!(el instanceof HTMLInputElement)) return;
    generation++;
    const value = el.valueAsNumber;
    const { field, length, angle, hole, property, bendValue } = el.dataset;
    if (Number.isFinite(value)) {
      if (bendValue != null) {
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
          root.querySelector<HTMLInputElement>(`[data-angle="${next}"]`)!.value = String(-value);
        }
        const select=root.querySelector<HTMLElement>(`[data-bend-mode="${angle}"]`);
        const direction=select?.previousElementSibling;
        if(direction) {
          direction.className=value>0?"sheet-up":"sheet-down";
          direction.textContent=String(Number(angle)+1)+(value>0?"↑":"↓");
          direction.setAttribute("title",value+"°");
        }
      }
      else if (field === "width" || field === "thickness" || field === "insideRadius") current[field] = fromUserUnit(value, units);
      else if (field === "kFactor") {
        current.kFactor = value;
        root.querySelectorAll<HTMLInputElement>("[data-bend-value]:disabled").forEach(input=>input.value=String(value));
      }
    }
    const invalid = !!root.querySelector("input:invalid");
    root.querySelectorAll<HTMLSelectElement | HTMLButtonElement>("[data-bend-mode],[data-import-bends],[data-reset-bends]").forEach(b=>{
      b.disabled=invalid || (b.hasAttribute("data-reset-bends") && !current.bendRules.some(r=>r.mode));
    });
    const error=root.querySelector<HTMLElement>(".sheet-rule-error");
    if (error) error.textContent="";
    const ok = body.parentElement?.querySelector<HTMLButtonElement>("#pm-ok");
    if (ok) ok.disabled = invalid;
    root.querySelector<HTMLButtonElement>("[data-bend-add]")!.disabled = invalid || current.lengths.length >= 256;
    root.querySelector<HTMLButtonElement>("[data-bend-remove]")!.disabled = invalid || current.lengths.length < 2 || lastUsed();
    root.querySelector<HTMLButtonElement>("[data-hole-add]")!.disabled = invalid || current.holes.length >= 64;
    root.querySelector<HTMLButtonElement>("[data-hole-remove]")!.disabled = invalid || !current.holes.length;
    const status = root.querySelector<HTMLElement>("#sheet-flat-summary")!;
    status.textContent = invalid ? "请填写所有数值" : "正在计算…";
    handlers.update({ sheet: { ...current, lengths: [...current.lengths], angles: [...current.angles], bendRules: current.bendRules.map(r=>({...r})), holes: current.holes.map(h => ({ ...h })) }, sheetInvalid: invalid });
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
    handlers.update({ sheet: { ...current, bendRules:[...current.bendRules,inherited()], lengths: [...current.lengths, 20],
      panelKeys: current.panelKeys && [...current.panelKeys, nextKey(current.panelKeys)],
      bendDetails: bendDetails && [...bendDetails, {key:nextKey(bendDetails.map((b,i) => b.key || i+1))}],
      angles: [...current.angles, (current.angles.at(-1) ?? -90) > 0 ? -90 : 90] } });
  });
  root.querySelector("[data-bend-remove]")!.addEventListener("click", () => {
    handlers.update({ sheet: { ...current, panelKeys:current.panelKeys?.slice(0,-1),
      bendDetails:current.bendDetails?.slice(0,-1), bendRules:current.bendRules.slice(0,-1), lengths: current.lengths.slice(0, -1), angles: current.angles.slice(0, -1) } });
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
    const x = left + bend.center * scale;
    const color = bend.angle > 0 ? "#2269a4" : "#b45420";
    const a = bend.allowance * scale;
    return `<rect x="${x - a/2}" y="${top}" width="${a}" height="${h}" fill="${color}" opacity="0.13"/>
      <path d="M${x} ${top}V${bottom}" stroke="${color}" stroke-dasharray="7 3 2 3" stroke-width="1.4"/>
      ${p.bends.length <= 12 ? `<text x="${x}" y="${top-8}" fill="${color}">${i+1}</text>` : ""}`;
  }).join("");
  return `<svg class="sheet-flat-svg" role="img" aria-label="展开轮廓，长 ${length}，宽 ${width} ${u}" viewBox="0 0 580 258">
    <rect x="${left}" y="${top}" width="${w}" height="${h}" fill="#edf2f5" stroke="#32495e" stroke-width="1.4"/>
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
  if(nativeCanvas){
    void nativeDialog("展开预览",sizeLabel(flat.length,units)+" × "+sizeLabel(flat.width,units)+" · "+flat.bends.length+" 处折弯",[{id:"flat-dxf",label:"导出 DXF"},{id:"bend-csv",label:"折弯表 CSV"}]).then(r=>{if(r.id==="flat-dxf"||r.id==="bend-csv")return save(r.id)});
    return
  }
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
      ${flat.bends.length ? `<table><thead><tr><th>序号</th><th>方向</th><th>角度</th><th>补偿方式</th><th>有效 K</th><th>折弯中心 (${u})</th><th>余量 (${u})</th><th>扣除 (${u})</th></tr></thead>
        <tbody>${flat.bends.map((b,i) => `<tr><td>${i+1}</td><td class="${b.angle > 0 ? "sheet-up" : "sheet-down"}">${b.angle > 0 ? "上折" : "下折"}</td>
          <td>${Math.abs(b.angle)}°</td><td>${bendModeLabel(b.mode,b.inherited)}</td><td>${Number(b.effectiveK.toFixed(5))}</td>
          <td>${sizeLabel(b.center,units)}</td><td>${sizeLabel(b.allowance,units)}</td><td>${b.noDeduction ? "—" : sizeLabel(b.deduction,units)}</td></tr>`).join("")}</tbody></table>` : ""}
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
