import { nativeCanvas, nativeDialog, syncNative } from "./native_workspace";
import { standardPlanes, planeName } from "./standard_planes";
import { Solid, type DatumInput, type DatumView, type Snapshot, type Vec3 } from "./mygo";
import type { SelectionItem } from "./viewport";
import { edgePosition, positionFields, type EdgePosition } from "./datum_position";
import { escapeHTML as esc, fromUserUnit, icon, toUserUnit, unitLabel, type UnitSystem } from "./ui";

type Option = [string,string];
const baseAxes: Option[] = [["X","全局 X"],["Y","全局 Y"],["Z","全局 Z"]];
const methods: Option[] = [["xyz","指定坐标"],["vertex","关联实体顶点"],["edge","沿直边或弧线"],["center","圆或椭圆中心"],["axisPlane","轴与平面交点"],["axes","两轴交点"],["planes","三平面交点"]];
function options(list: Option[], current: string) {
  const values = list.map(([id,name]) => `<option value="${esc(id)}" ${id === current ? "selected" : ""}>${esc(name)}</option>`);
  if (!list.some(([id]) => id === current)) values.unshift(`<option selected value="${esc(current)}">${current ? "原引用 · " + esc(current) : "请选择…"}</option>`);
  return values.join("");
}
function field(key: string, label: string, list: Option[], value: string, extra = "") {
  return `<div class="pm-row"><label for="datum-${key}">${label}</label><select data-key="${key}" id="datum-${key}">${options(list,value)}</select>${extra}</div>`;
}
function triple(v: Vec3, units?: UnitSystem) {
  return [v.x,v.y,v.z].map(k => units ? toUserUnit(k,units) : Number(k.toFixed(5))).join("，");
}

export class DatumEditor {
  private readonly root = nativeCanvas ? null! : document.createElement("div");
  private readonly input: DatumInput;
  private readonly frame: boolean;
  private version = 0;
  private timer?: ReturnType<typeof setTimeout>;
  private closed = false;
  private saving = false;
  private nextPoint: "originId" | "xRef" | "yRef" = "originId";
  constructor(private readonly snap: Snapshot, frame: boolean, existing: DatumView | undefined,
              selection: SelectionItem[], private readonly units: UnitSystem,
              private readonly preview: (value: DatumView | null) => void,
              private readonly finish: (state?: Snapshot) => void) {
    this.frame = frame;
    this.input = existing ? { ...existing.input, refs: existing.input.refs?.slice(), pos: {...existing.input.pos} }
      : { kind: frame ? "frame" : "xyz", pos:{ x:0, y:0, z:0 }, xRef: frame ? "X" : undefined, yRef: frame ? "Y" : undefined };
    if (!existing) {
      const points = selection.filter(s => s.kind === "refPoint");
      if (frame) {
        this.input.originId = points[0]?.id;
        this.nextPoint = this.input.originId ? "xRef" : "originId";
        if (points[1]) this.input.xRef = points[1].id;
        if (points[2]) this.input.yRef = points[2].id;
      } else {
        const picked = selection.slice().reverse().find(s => s.kind === "edge" || s.kind === "vertex");
        if (picked) this.readPick(picked);
      }
    }
    if(nativeCanvas){this.draw();return}
    this.root.className = "property datum-editor";
    this.draw();
  }
  mount(host: HTMLElement) { if (this.root.parentElement !== host) host.replaceChildren(this.root); }
  dispose() {
    this.closed = true;
    clearTimeout(this.timer);
    this.version++;
    this.preview(null);
  }
  get pickingEdgePoint() {
    return !this.frame && (this.input.kind === "edge" || this.input.kind === "vertex");
  }
  private readPick(it: SelectionItem) {
    const d = this.input;
    if (this.frame) {
      if (it.kind !== "refPoint") return false;
      d[this.nextPoint] = it.id;
      this.nextPoint = this.nextPoint === "originId" ? "xRef" : "yRef";
    } else if (d.kind === "vertex") {
      if (it.kind !== "vertex" || !it.edgeRef?.topoId || !it.edgeRef.endpoint) return false;
      d.targetVertex = { ...it.edgeRef };
    } else if (it.kind === "edge" && it.topoId) {
      const kind = it.edgeRef?.curveKind ?? this.snap.bodies
        .find(b => b.edgeGroups?.some(e => e.topoId === it.topoId))
        ?.edgeGroups?.find(e => e.topoId === it.topoId)?.curveKind;
      d.kind = kind === "circle" || kind === "ellipse" || (kind === "arc" || kind === "ellipseArc") && d.kind !== "edge" ? "center" : "edge";
      d.edgeId = it.topoId;
      d.refs = undefined;
      if (d.kind !== "edge") {
        d.distance = d.fraction = undefined;
        d.fromEnd = undefined;
      } else if (d.distance == null) d.fraction ??= .5;
    } else if (it.kind === "vertex" && this.pickingEdgePoint) {
      if (!it.edgeRef?.topoId || !it.edgeRef.endpoint) return false;
      d.edgeId = it.edgeRef.topoId;
      if (d.distance != null) d.fromEnd = it.edgeRef.endpoint === "end";
      else d.fraction = it.edgeRef.endpoint === "end" ? 1 : 0;
    } else if (it.kind === "vertex" && it.point) {
      d.kind = "xyz";
      d.pos = {...it.point};
      d.edgeId = d.refs = d.fraction = d.distance = d.fromEnd = undefined;
    } else if (it.kind === "plane" && it.planeKey && d.refs && (d.kind === "axisPlane" || d.kind === "planes")) {
      const slot = d.kind === "axisPlane" ? 1 : Math.max(0,d.refs.findIndex(r => !r));
      d.refs[slot] = it.planeKey;
    } else return false;
    return true;
  }
  pick(item: SelectionItem) { if (this.readPick(item)) this.draw(); }
  private setMethod(kind:string) {
    const d = this.input;
    d.kind = kind;
    d.targetVertex = undefined;
    d.distance = d.fromEnd = undefined;
    d.fraction = kind === "edge" ? 0.5 : undefined;
    if (kind !== "edge" && kind !== "center" || !this.snap.bodies.some(b =>
      b.edgeGroups?.some(e => e.topoId === d.edgeId && (e.curveKind === "arc" || e.curveKind === "ellipseArc")))) d.edgeId = undefined;
    d.refs = kind === "axes" ? ["X","Y"] : kind === "planes" ? standardPlanes() : kind === "axisPlane" ? ["Z","Front"] : undefined;
    this.draw();
  }
  private edgeLength() {
    for (const body of this.snap.bodies) {
      const edge = body.edgeGroups?.find(e => e.topoId === this.input.edgeId);
      if (edge) return edge.length;
    }
    return undefined;
  }
  private edgeFields() {
    const d = this.input;
    const mode = field("position", "定位方式", [["fraction", "按长度比例"], ["start", "距起点"], ["end", "距终点"]], edgePosition(d));
    if (d.distance != null) {
      const value = Number((d.distance / fromUserUnit(1, this.units)).toPrecision(12));
      return mode + `<div class="pm-row"><label for="datum-distance">沿边距离</label>
        <input required id="datum-distance" type="number" min="0" step="any" value="${Number.isFinite(value) ? value : ""}">
        <span class="unit">${unitLabel(this.units)}</span></div>
        <p class="pm-note">距离沿直边或弧线测量，须大于零且小于边长。可拾取端点改变起算位置。</p>`;
    }
    return mode + `<div class="pm-row"><label for="datum-fraction">位置</label><input required id="datum-fraction" type="number" min="0" max="100" step="any" value="${Number(((d.fraction ?? 0.5)*100).toPrecision(12))}"><span class="unit">%</span></div>
      <div class="datum-quick">${["起点","中点","终点"].map((n,i) => `<button class="relbtn" data-percent="${i*50}">${n}</button>`).join("")}</div>
      <p class="pm-note">选择直边、圆弧、椭圆弧或端点。弧线按弧长定位，两端都需要唯一的顶点名称。</p>`;
  }
  private fields() {
    const d = this.input, units = this.units;
    const axes = [...baseAxes,...(this.snap.refAxes ?? []).filter(a => !a.error).map<Option>(a => [a.id,a.name])];
    const planes = [...standardPlanes().map<Option>(p => [p,planeName(p)]),...(this.snap.refPlanes ?? []).filter(p => !p.error).map<Option>(p => [p.id,p.name])];
    if (this.frame) {
      const points = (this.snap.datums ?? []).filter(p => p.kind === "refPoint" && !p.error).map<Option>(p => [p.id,p.name]);
      const flip = (id:"flipX"|"flipY",axis:string) => `<button type="button" class="pm-flip ${d[id] ? "on" : ""}" aria-pressed="${!!d[id]}" data-flip="${id}" title="反转 ${axis} 轴">⇄</button>`;
      return field("originId","原点",[["","全局原点"],...points],d.originId ?? "") +
        field("xRef","X 方向",[...axes,...points],d.xRef ?? "X",flip("flipX","X")) +
        field("yRef","Y 方向",[...axes,...points],d.yRef ?? "Y",flip("flipY","Y")) +
        '<p class="pm-note">依次选择原点、X 方向点和 Y 方向点，也可使用基准轴。保留 X 方向，正交化 Y，按右手定则求 Z。</p>';
    }
    const title = field("kind","定义方式",methods,d.kind);
    if (d.kind === "vertex") {
      const selected = d.targetVertex;
      return title + '<p class="pm-note">在视口选择一个实体顶点。参考点会随相邻面更新。</p>' +
        (selected ? `<div class="pm-row"><label>实体顶点</label><span title="${esc(selected.topoId ?? "")}">${triple(selected.endpoint === "end" ? selected.b : selected.a,units)} ${unitLabel(units)}</span></div>` : "");
    }
    if (d.kind === "edge" || d.kind === "center") {
      const entries: Option[] = [];
      for (const b of this.snap.bodies) {
        if (b.hidden) continue;
        for (const e of b.edgeGroups ?? []) {
          const line = e.curveKind === "line";
          const arc = e.curveKind === "arc";
          const elliptic = e.curveKind === "ellipseArc" || e.curveKind === "ellipse";
          const open = arc || e.curveKind === "ellipseArc";
          if (!e.topoId || !(open || (d.kind === "edge" ? line : e.curveKind === "circle" || e.curveKind === "ellipse"))) continue;
          const type = line ? "直边" : arc ? "圆弧" : elliptic ? (open ? "椭圆弧" : "椭圆") : "圆边";
          const length = line || elliptic;
          const label = type + " " + (entries.length+1) + " · " + (length ? "L " : "R ") +
            toUserUnit((length ? e.length : e.radius) ?? 0,units) + " " + unitLabel(units);
          entries.push([e.topoId,label]);
        }
      }
      return title + field("edgeId","参考边",entries,d.edgeId ?? "") +
        (d.kind === "edge" ? this.edgeFields() :
          '<p class="pm-note">可选择圆、椭圆或它们的弧线。中心点将跟随源特征更新。</p>');
    }
    if (d.kind === "xyz") return title + (["x","y","z"] as const).map(k =>
      `<div class="pm-row"><label for="datum-${k}">${k.toUpperCase()}</label><input required data-coordinate="${k}" id="datum-${k}" type="number" step="any" value="${Number((d.pos[k]/fromUserUnit(1,units)).toPrecision(12))}"><span class="unit">${unitLabel(units)}</span></div>`).join("") +
      '<p class="pm-note">输入全局坐标，或拾取顶点填入当前位置。固定坐标不会随顶点移动。</p>';
    return title + (d.refs ?? []).map((value,i) => {
      const axis = d.kind === "axes" || (d.kind === "axisPlane" && i === 0);
      return field("ref"+i,(axis ? "轴 " : "面 ") + (i+1),axis ? axes : planes,value);
    }).join("");
  }
  nativeFields(){return {...this.input}}
  updateNative(patch:Partial<DatumInput>){
    if(patch.kind)this.setMethod(patch.kind);
    else {Object.assign(this.input,patch);this.queue()}
  }
  private draw() {
    if(nativeCanvas){this.queue();return}
    const d = this.input, name = this.frame ? "坐标系" : "参考点";
    this.root.innerHTML = `<div class="pm-head"><div class="pm-title-row">
      <strong>${icon(this.frame ? "refCsys" : "refPoint")} ${d.id ? "编辑" : ""}${name}</strong>
      <div class="pm-actions"><button type="button" class="iconbtn ok" id="pm-ok" title="确定 (Enter)">✓</button>
        <button type="button" class="iconbtn cancel" id="pm-cancel" title="取消 (Esc)">✕</button></div></div></div>
      <div class="pm-body"><div class="pm-group"><div class="pm-group-hd">参考几何体</div><div class="pm-group-body">
        <div class="pm-row"><label for="datum-name">名称</label><input id="datum-name" type="text" maxlength="100" placeholder="自动命名" value="${esc(d.name ?? "")}"></div>
        ${this.fields()}</div></div>
        <div class="pm-group"><div class="pm-group-hd">预览 · 全局坐标 (${unitLabel(this.units)})</div><div class="pm-group-body datum-report" aria-live="polite"></div></div></div>`;
    this.root.querySelector("#pm-ok")!.addEventListener("click", () => void this.accept());
    this.root.querySelector("#pm-cancel")!.addEventListener("click", () => this.finish());
    for (const el of this.root.querySelectorAll<HTMLSelectElement>("select")) el.onchange = () => {
      const k = el.dataset.key!;
      if (k === "kind") return this.setMethod(el.value);
      if (k === "position") {
        Object.assign(d, positionFields(d, el.value as EdgePosition, this.edgeLength()));
        this.draw();
        return;
      }
      if (k.startsWith("ref")) d.refs![Number(k.slice(3))] = el.value;
      else if (k === "edgeId" || k === "originId" || k === "xRef" || k === "yRef") d[k] = el.value;
      if (k === "originId" || k === "xRef") this.nextPoint = k === "originId" ? "xRef" : "yRef";
      this.queue();
    };
    for (const el of this.root.querySelectorAll<HTMLInputElement>("input")) el.oninput = () => {
      if (el.id === "datum-name") d.name = el.value;
      else if (el.id === "datum-fraction") d.fraction = el.valueAsNumber/100;
      else if (el.id === "datum-distance") d.distance = fromUserUnit(el.valueAsNumber, this.units);
      else d.pos[el.dataset.coordinate as keyof Vec3] = fromUserUnit(el.valueAsNumber, this.units);
      this.queue();
    };
    for (const el of this.root.querySelectorAll<HTMLButtonElement>("[data-percent]")) el.onclick = () => {
      d.fraction = Number(el.dataset.percent)/100;
      this.draw();
    };
    for (const el of this.root.querySelectorAll<HTMLButtonElement>("[data-flip]")) el.onclick = () => {
      const k = el.dataset.flip as "flipX"|"flipY";
      d[k] = !d[k];
      this.draw();
    };
    this.queue();
  }
  private report(text:string, error = false) {
    if(nativeCanvas){if(error)void syncNative("notice",text);return}
    const panel = this.root.querySelector(".datum-report")!;
    panel.textContent = text;
    panel.classList.toggle("error",error);
  }
  private queue() {
    clearTimeout(this.timer);
    this.preview(null);
    const stamp = ++this.version;
    const missingVertex = this.input.kind === "vertex" && !this.input.targetVertex;
    const accept = this.root?.querySelector<HTMLButtonElement>("#pm-ok");
    if (accept) accept.disabled = true;
    if (missingVertex) {
      this.report("在视口单击实体边线的端点"); return;
    }
    if (this.root?.querySelector(":invalid")) { this.report("请输入有效数值",true); return; }
    if ((this.input.kind === "edge" || this.input.kind === "center") && !this.input.edgeId) {
      this.report("请在视口或下拉列表选择参考边"); return;
    }
    this.report("正在计算…");
    this.timer = setTimeout(async () => {
      try {
        const v = await Solid.previewDatum(this.input,this.snap.docId,this.snap.revision);
        if (stamp !== this.version) return;
        this.preview(v);
        if (accept) accept.disabled = false;
        this.report((this.frame ? "原点  " : "位置  ") + triple(v.pos,this.units) +
          (this.frame ? "\nX  " + triple(v.xdir) + "\nY  " + triple(v.ydir) : ""));
      } catch (err) { if (stamp === this.version) this.report(String(err),true); }
    }, 75);
  }
  async accept() {
    if (this.closed || this.saving || (this.input.kind === "vertex" && !this.input.targetVertex)) return;
    const invalid = this.root?.querySelector<HTMLInputElement>(":invalid");
    if (invalid) { invalid.reportValidity(); return; }
    this.saving = true;
    this.version++;
    clearTimeout(this.timer);
    try {
      const state = await Solid.applyDatum(this.input,this.snap.docId,this.snap.revision);
      if (!this.closed) this.finish(state);
    } catch (err) { this.report(String(err),true); }
    finally { this.saving = false; }
  }
}

export function addFrameSelector(host:HTMLElement, snap:Snapshot, id:string, update:(id:string)=>void) {
  const list:Option[] = (snap.datums ?? []).filter(d => d.kind === "refFrame" && !d.error).map(d => [d.id,d.name]);
  if (!list.length) return;
  host.querySelector(".pm-body")?.insertAdjacentHTML("afterbegin", field("measureFrame","坐标系",[["","全局坐标系"],...list],id));
  const el = host.querySelector<HTMLSelectElement>("#datum-measureFrame");
  if (el) el.onchange = () => update(el.value);
}

// A one-shot output choice prevents a measurement selection from silently
// changing the coordinate system of a later export.
export function selectOutputFrame(snap: Snapshot): Promise<string | null> {
  const list: Option[] = (snap.datums ?? []).filter(d => d.kind === "refFrame" && !d.error).map(d => [d.id,d.name]);
  if (!list.length || snap.docType !== "part") return Promise.resolve("");
  if(nativeCanvas)return nativeDialog("输出坐标系","",[{id:"global",label:"全局坐标系"},...list.map(([id,label])=>({id,label}))]).then(r=>r.id==="global"?"":r.id||null);
  return new Promise(resolve => {
    const dialog = document.createElement("dialog");
    dialog.className = "datum-output";
    dialog.innerHTML = `<form method="dialog"><strong>${icon("refCsys")} 导出零件</strong>
      ${field("output","输出坐标系",[["","全局坐标系"],...list],"")}
      <footer><button class="relbtn" value="cancel" type="button">取消</button><button type="submit" value="ok" class="relbtn">继续…</button></footer></form>`;
    dialog.querySelector('button[type="button"]')!.addEventListener("click",() => dialog.close("cancel"));
    dialog.addEventListener("close",() => {
      const id = dialog.querySelector("select")!.value;
      dialog.remove();
      resolve(dialog.returnValue === "ok" ? id : null);
    },{once:true});
    document.body.append(dialog);
    dialog.showModal();
  });
}
