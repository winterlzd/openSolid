import type {
  Constraint,
  DimXpertAutoInput,
  DimXpertDatum,
  DimXpertDatumInput,
  DimXpertDimension,
  DimXpertGDT,
  DimXpertGDTInput,
  DimXpertLocationInput,
  DimXpertSizeInput,
  DimXpertTolerance,
  DimXpertUpdateInput,
  DimXpertView,
} from "./mygo";
import { constraintsOf } from "./doc";
import type { SketchViewEx, SnapshotEx } from "./viewport";
import { escapeHTML, icon } from "./ui";

export const GDT_CHARACTERISTICS: { id: string; sym: string; label: string }[] = [
  { id: "position", sym: "⌖", label: "位置度" },
  { id: "flatness", sym: "⏥", label: "平面度" },
  { id: "straightness", sym: "⏤", label: "直线度" },
  { id: "circularity", sym: "○", label: "圆度" },
  { id: "cylindricity", sym: "⌭", label: "圆柱度" },
  { id: "profile_line", sym: "⌒", label: "线轮廓度" },
  { id: "profile_surface", sym: "⌓", label: "面轮廓度" },
  { id: "parallelism", sym: "∥", label: "平行度" },
  { id: "perpendicularity", sym: "⊥", label: "垂直度" },
  { id: "angularity", sym: "∠", label: "倾斜度" },
  { id: "concentricity", sym: "◎", label: "同心度" },
  { id: "symmetry", sym: "⌯", label: "对称度" },
  { id: "runout", sym: "↗", label: "圆跳动" },
  { id: "total_runout", sym: "⌰", label: "全跳动" },
];

export function gdtSymbol(characteristic: string): string {
  return GDT_CHARACTERISTICS.find((c) => c.id === characteristic)?.sym ?? "⌖";
}

export function gdtLabelZH(characteristic: string): string {
  return GDT_CHARACTERISTICS.find((c) => c.id === characteristic)?.label ?? characteristic;
}

export function gdtModSym(mod?: string): string {
  const m = (mod ?? "").toUpperCase();
  if (m === "MMC" || m === "M") return "Ⓜ";
  if (m === "LMC" || m === "L") return "Ⓛ";
  return "";
}

export function formatDimXpertTol(nominal: number, tol?: DimXpertTolerance): string {
  if (!tol || !tol.kind || tol.kind === "none") return "";
  const fmt = (v: number) => String(Math.round(v * 1000) / 1000);
  if (tol.kind === "symmetric" && (tol.plus ?? 0) > 0) return `±${fmt(tol.plus!)}`;
  if (tol.kind === "bilateral") return `+${fmt(Math.abs(tol.plus ?? 0))}/-${fmt(Math.abs(tol.minus ?? 0))}`;
  if (tol.kind === "limit") return `${fmt(nominal - Math.abs(tol.minus ?? 0))}–${fmt(nominal + Math.abs(tol.plus ?? 0))}`;
  if (tol.kind === "fit" && tol.fitCode) return tol.fitCode;
  return "";
}

export function formatDimXpertDimension(d: DimXpertDimension): string {
  let pref = d.prefix ?? "";
  if (!pref) {
    if (d.subKind === "diameter") pref = "Ø";
    else if (d.subKind === "radius") pref = "R";
  }
  const suf = d.suffix || (d.subKind === "angle" ? "°" : "");
  const cnt = (d.count ?? 0) > 1 ? `${d.count}× ` : "";
  const val = String(Math.round(d.nominal * 100) / 100);
  const tol = formatDimXpertTol(d.nominal, d.tolerance);
  if (d.tolerance?.kind === "limit" && tol) return `${cnt}${pref}${tol}${suf}`;
  return tol ? `${cnt}${pref}${val}${suf} ${tol}` : `${cnt}${pref}${val}${suf}`;
}

export function formatDimXpertGDT(g: DimXpertGDT): string {
  const parts = [gdtSymbol(g.characteristic)];
  const zone = `${g.diameterZone ? "Ø" : ""}${Math.round(g.tolerance * 1000) / 1000}${gdtModSym(g.materialCondition)}`;
  parts.push(zone);
  if (g.datum1) parts.push(`${g.datum1}${gdtModSym(g.datum1Mod)}`);
  if (g.datum2) parts.push(`${g.datum2}${gdtModSym(g.datum2Mod)}`);
  if (g.datum3) parts.push(`${g.datum3}${gdtModSym(g.datum3Mod)}`);
  return `[${parts.join(" | ")}]`;
}

export interface DimXpertManagerHandlers {
  onCommand(cmd: string): void;
  onSelectItem(kind: "datum" | "dimension" | "gdt", id: string, faceId?: string): void;
  onEditItem(kind: "datum" | "dimension" | "gdt", id: string): void;
  onDeleteItem(kind: "datum" | "dimension" | "gdt", id: string): void;
  onToggleDisplay(showAnnotations: boolean, showToleranceStatus: boolean): void;
  onClear(): void;
  onEditSketchDim?(sketchId: string, dimId: string, val: number): void;
}

export function renderDimXpertManagerPanel(
  host: HTMLElement,
  snap: SnapshotEx,
  selectedId: string | null,
  handlers: DimXpertManagerHandlers,
) {
  host.replaceChildren();
  const wrap = document.createElement("div");
  wrap.className = "property";

  const dx: DimXpertView | undefined = snap.dimXpert ?? undefined;
  const datums = dx?.datums ?? [];
  const dims = dx?.dimensions ?? [];
  const gdts = dx?.gdts ?? [];
  const showAnn = dx ? dx.showAnnotations : true;
  const showStatus = dx ? dx.showToleranceStatus : false;
  const totalFaces = dx?.totalFaces ?? 0;
  const fully = dx?.fullyCount ?? 0;
  const under = dx?.underCount ?? 0;
  const over = dx?.overCount ?? 0;

  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row"><strong>${icon("dimxpert")} DimXpertManager (MBD)</strong></div>
    </div>
    <div class="pm-body">
      <div class="pm-group">
        <div class="pm-group-hd">公差方案与显示</div>
        <div class="pm-group-body">
          <div class="pm-relations">
            <button class="relbtn" data-dx-cmd="dimxpert:auto">自动尺寸方案</button>
            <button class="relbtn ${showAnn ? "active" : ""}" data-dx-toggle="ann">${showAnn ? "隐藏 3D 标注" : "显示 3D 标注"}</button>
            <button class="relbtn ${showStatus ? "active" : ""}" data-dx-toggle="status">公差状态着色</button>
            <button class="relbtn" data-dx-cmd="dimxpert:size">大小尺寸</button>
            <button class="relbtn" data-dx-cmd="dimxpert:location">位置尺寸</button>
            <button class="relbtn" data-dx-cmd="dimxpert:datum">基准</button>
            <button class="relbtn" data-dx-cmd="dimxpert:gdt">几何公差</button>
            ${datums.length + dims.length + gdts.length > 0 ? `<button class="relbtn" data-dx-clear="1">清空标注</button>` : ""}
          </div>
          ${totalFaces > 0 ? `
          <div class="dx-status-bar">
            <span class="dx-pill dx-fully" title="完全约束面">● 完全 ${fully}</span>
            <span class="dx-pill dx-under" title="欠约束面">● 欠约束 ${under}</span>
            <span class="dx-pill dx-over" title="过约束面">● 过约束 ${over}</span>
          </div>` : `<div class="pm-note">创建实体后可使用 DimXpert 自动尺寸方案或手动添加 3D PMI。</div>`}
        </div>
      </div>

      <div class="pm-group">
        <div class="pm-group-hd">基准特征 (${datums.length})</div>
        <div class="pm-group-body" id="dx-datums"></div>
      </div>

      <div class="pm-group">
        <div class="pm-group-hd">3D 尺寸 (${dims.length})</div>
        <div class="pm-group-body" id="dx-dims"></div>
      </div>

      <div class="pm-group">
        <div class="pm-group-hd">几何公差 (${gdts.length})</div>
        <div class="pm-group-body" id="dx-gdts"></div>
      </div>

      <div class="pm-group">
        <div class="pm-group-hd">草图驱动尺寸</div>
        <div class="pm-group-body" id="dx-skdims"></div>
      </div>
    </div>`;

  host.appendChild(wrap);

  wrap.querySelectorAll<HTMLButtonElement>("[data-dx-cmd]").forEach((b) => {
    b.addEventListener("click", () => handlers.onCommand(b.dataset.dxCmd!));
  });
  wrap.querySelector<HTMLButtonElement>('[data-dx-toggle="ann"]')?.addEventListener("click", () => {
    handlers.onToggleDisplay(!showAnn, showStatus);
  });
  wrap.querySelector<HTMLButtonElement>('[data-dx-toggle="status"]')?.addEventListener("click", () => {
    handlers.onToggleDisplay(showAnn, !showStatus);
  });
  wrap.querySelector<HTMLButtonElement>("[data-dx-clear]")?.addEventListener("click", () => {
    handlers.onClear();
  });

  const addItemRow = (
    container: HTMLElement,
    kind: "datum" | "dimension" | "gdt",
    id: string,
    icoName: string,
    label: string,
    badge: string,
    faceId?: string,
    err?: string,
  ) => {
    const row = document.createElement("div");
    row.className = `node ${selectedId === id ? "selected" : ""}`;
    row.innerHTML = `
      <span class="ico">${icon(icoName)}</span>
      <span class="label" title="${escapeHTML(err || label)}">${escapeHTML(label)}</span>
      ${err ? `<span class="badge warn">!</span>` : badge ? `<span class="badge">${escapeHTML(badge)}</span>` : ""}
      <button class="pm-inline-del" title="删除">×</button>`;
    row.addEventListener("click", () => handlers.onSelectItem(kind, id, faceId));
    row.addEventListener("dblclick", () => handlers.onEditItem(kind, id));
    row.querySelector<HTMLButtonElement>(".pm-inline-del")?.addEventListener("click", (e) => {
      e.stopPropagation();
      handlers.onDeleteItem(kind, id);
    });
    container.appendChild(row);
  };

  const dtHost = wrap.querySelector<HTMLElement>("#dx-datums")!;
  if (datums.length === 0) {
    dtHost.innerHTML = `<div class="pm-note">尚无 3D 基准</div>`;
  } else {
    for (const dt of datums) {
      addItemRow(dtHost, "datum", dt.id, "datumSym", `基准 ${dt.label}`, dt.faceKind || "plane", dt.faceId, dt.error);
    }
  }

  const dimHost = wrap.querySelector<HTMLElement>("#dx-dims")!;
  if (dims.length === 0) {
    dimHost.innerHTML = `<div class="pm-note">尚无 3D 大小/位置尺寸</div>`;
  } else {
    for (const d of dims) {
      addItemRow(
        dimHost,
        "dimension",
        d.id,
        "dimension",
        `${d.featureLabel || (d.kind === "location" ? "位置" : "大小")}: ${formatDimXpertDimension(d)}`,
        d.kind === "location" ? "位置" : "大小",
        d.faceId,
        d.error,
      );
    }
  }

  const gdtHost = wrap.querySelector<HTMLElement>("#dx-gdts")!;
  if (gdts.length === 0) {
    gdtHost.innerHTML = `<div class="pm-note">尚无 3D 几何公差</div>`;
  } else {
    for (const g of gdts) {
      addItemRow(gdtHost, "gdt", g.id, "gdt", `${gdtLabelZH(g.characteristic)} ${formatDimXpertGDT(g)}`, g.datum1 || "", g.faceId, g.error);
    }
  }

  const skHost = wrap.querySelector<HTMLElement>("#dx-skdims")!;
  const skRows: { sk: SketchViewEx; c: Constraint }[] = [];
  for (const sk of snap.sketches) {
    for (const c of constraintsOf(sk)) {
      if (["distance", "diameter", "radius", "angle"].includes(c.kind)) skRows.push({ sk, c });
    }
  }
  if (skRows.length === 0) {
    skHost.innerHTML = `<div class="pm-note">尚无草图驱动尺寸</div>`;
  } else {
    for (const { sk, c } of skRows) {
      const row = document.createElement("div");
      row.className = "node";
      const val = c.value !== undefined ? String(Math.round(c.value * 100) / 100) : "";
      row.innerHTML = `<span class="ico">${icon("dimension")}</span><span class="label">${escapeHTML(sk.name)} · ${escapeHTML(val)}</span><span class="badge">${c.driving ? "驱动" : "参考"}</span>`;
      row.addEventListener("dblclick", () => handlers.onEditSketchDim?.(sk.id, c.id, c.value ?? 0));
      skHost.appendChild(row);
    }
  }
}

export type DimXpertToolMode =
  | "dimxpert:auto"
  | "dimxpert:size"
  | "dimxpert:location"
  | "dimxpert:datum"
  | "dimxpert:gdt"
  | "dimxpert:edit";

export interface DimXpertPropertyContext {
  mode: DimXpertToolMode;
  snap: SnapshotEx;
  pickedFaceIds: string[];
  pickedEdgeIds: string[];
  editItem?: { kind: "datum" | "dimension" | "gdt"; id: string };
  onClose(): void;
  onApplyAuto(input: DimXpertAutoInput): void;
  onApplyDatum(input: DimXpertDatumInput): void;
  onApplySize(input: DimXpertSizeInput): void;
  onApplyLocation(input: DimXpertLocationInput): void;
  onApplyGDT(input: DimXpertGDTInput): void;
  onApplyUpdate(input: DimXpertUpdateInput): void;
  onDeleteItem(kind: "datum" | "dimension" | "gdt", id: string): void;
}

export function renderDimXpertPropertyPanel(host: HTMLElement, ctx: DimXpertPropertyContext) {
  host.replaceChildren();
  const wrap = document.createElement("div");
  wrap.className = "property";
  const datums = ctx.snap.dimXpert?.datums ?? [];
  const datumOptions = `<option value="">（无）</option>` + datums.map((d) => `<option value="${escapeHTML(d.label)}">基准 ${escapeHTML(d.label)}</option>`).join("");

  const titleMap: Record<DimXpertToolMode, string> = {
    "dimxpert:auto": "自动尺寸方案",
    "dimxpert:size": "DimXpert 大小尺寸",
    "dimxpert:location": "DimXpert 位置尺寸",
    "dimxpert:datum": "DimXpert 基准",
    "dimxpert:gdt": "DimXpert 几何公差",
    "dimxpert:edit": "编辑 3D PMI 标注",
  };

  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${icon("dimxpert")} ${titleMap[ctx.mode]}</strong>
        <div class="pm-actions">
          <button class="pm-ok" id="dx-ok" title="确定">✓</button>
          <button class="pm-cancel" id="dx-cancel" title="取消">✕</button>
        </div>
      </div>
    </div>
    <div class="pm-body" id="dx-pm-body"></div>`;
  host.appendChild(wrap);
  const body = wrap.querySelector<HTMLElement>("#dx-pm-body")!;
  wrap.querySelector("#dx-cancel")!.addEventListener("click", () => ctx.onClose());

  const f1 = ctx.pickedFaceIds[0] ?? "";
  const f2 = ctx.pickedFaceIds[1] ?? "";
  const e1 = ctx.pickedEdgeIds[0] ?? "";

  if (ctx.mode === "dimxpert:auto") {
    const scheme = ctx.snap.dimXpert?.scheme;
    body.innerHTML = `
      <div class="pm-note">自动分析零件的基准平面、阶梯面与孔/圆柱特征，一键建立主/次/三基准 A/B/C 并生成完整 3D 尺寸与公差方案。</div>
      <div class="pm-group">
        <div class="pm-group-hd">零件类型与公差模式</div>
        <div class="pm-group-body">
          <label class="pm-row"><span>零件类型</span>
            <select id="dx-part-type">
              <option value="prismatic" ${scheme?.partType !== "turned" ? "selected" : ""}>棱柱体 (Prismatic)</option>
              <option value="turned" ${scheme?.partType === "turned" ? "selected" : ""}>车削体 / 回转体 (Turned)</option>
            </select>
          </label>
          <label class="pm-row"><span>公差类型</span>
            <select id="dx-tol-type">
              <option value="geometric" ${scheme?.toleranceType !== "plusMinus" ? "selected" : ""}>几何公差 (GD&amp;T)</option>
              <option value="plusMinus" ${scheme?.toleranceType === "plusMinus" ? "selected" : ""}>正负公差 (±)</option>
            </select>
          </label>
        </div>
      </div>
      <div class="pm-group">
        <div class="pm-group-hd">默认公差</div>
        <div class="pm-group-body">
          <label class="pm-row"><span>线性公差 (±mm)</span><input id="dx-lin-tol" type="number" step="0.01" value="${scheme?.defaultLinearTol ?? 0.1}"/></label>
          <label class="pm-row"><span>角度公差 (±°)</span><input id="dx-ang-tol" type="number" step="0.1" value="${scheme?.defaultAngularTol ?? 0.5}"/></label>
          <label class="pm-row"><span>形位公差 (mm)</span><input id="dx-gdt-tol" type="number" step="0.01" value="${scheme?.defaultGdtTol ?? 0.05}"/></label>
        </div>
      </div>`;
    wrap.querySelector("#dx-ok")!.addEventListener("click", () => {
      ctx.onApplyAuto({
        partType: (body.querySelector<HTMLSelectElement>("#dx-part-type")!).value,
        toleranceType: (body.querySelector<HTMLSelectElement>("#dx-tol-type")!).value,
        defaultLinearTol: parseFloat((body.querySelector<HTMLInputElement>("#dx-lin-tol")!).value) || 0.1,
        defaultAngularTol: parseFloat((body.querySelector<HTMLInputElement>("#dx-ang-tol")!).value) || 0.5,
        defaultGdtTol: parseFloat((body.querySelector<HTMLInputElement>("#dx-gdt-tol")!).value) || 0.05,
      });
    });
    return;
  }

  if (ctx.mode === "dimxpert:datum") {
    body.innerHTML = `
      <div class="pm-note">在 3D 视口中选择一个平面或圆柱面作为基准特征。</div>
      <div class="pm-group">
        <div class="pm-group-hd">基准设置</div>
        <div class="pm-group-body">
          <div class="pm-row"><span>所选拓扑面</span><code class="pm-sel-box">${escapeHTML(f1 || "请在视口中点击选择面")}</code></div>
          <label class="pm-row"><span>基准标签</span><input id="dx-lbl" type="text" maxlength="3" placeholder="自动 (A/B/C)"/></label>
        </div>
      </div>`;
    wrap.querySelector("#dx-ok")!.addEventListener("click", () => {
      ctx.onApplyDatum({
        faceTopoId: f1,
        label: (body.querySelector<HTMLInputElement>("#dx-lbl")!).value.trim(),
      });
    });
    return;
  }

  if (ctx.mode === "dimxpert:size") {
    body.innerHTML = `
      <div class="pm-note">在视口中选择一个圆柱面/孔、一对平行平面或一条边以创建 3D 大小尺寸。</div>
      <div class="pm-group">
        <div class="pm-group-hd">所选几何</div>
        <div class="pm-group-body">
          <div class="pm-row"><span>面 / 边 1</span><code class="pm-sel-box">${escapeHTML(f1 || e1 || "请在视口中点击面或边")}</code></div>
          <div class="pm-row"><span>配对面 2 (可选)</span><code class="pm-sel-box">${escapeHTML(f2 || "自动匹配相对平行面")}</code></div>
          <label class="pm-row"><span>尺寸类型</span>
            <select id="dx-subkind">
              <option value="">自动识别</option>
              <option value="diameter">直径 (Ø)</option>
              <option value="radius">半径 (R)</option>
              <option value="width">宽度/厚度</option>
              <option value="depth">深度</option>
              <option value="length">长度</option>
            </select>
          </label>
        </div>
      </div>
      <div class="pm-group">
        <div class="pm-group-hd">公差设置</div>
        <div class="pm-group-body">
          <label class="pm-row"><span>公差样式</span>
            <select id="dx-tol-kind">
              <option value="symmetric">对称 (±)</option>
              <option value="bilateral">双边 (+ / -)</option>
              <option value="limit">极限范围</option>
              <option value="fit">公差配合 (H7)</option>
              <option value="none">无公差</option>
            </select>
          </label>
          <label class="pm-row"><span>上偏差 / ±值</span><input id="dx-tol-plus" type="number" step="0.01" value="0.1"/></label>
          <label class="pm-row"><span>下偏差 (双边/极限)</span><input id="dx-tol-minus" type="number" step="0.01" value="0.05"/></label>
          <label class="pm-row"><span>配合代号</span><input id="dx-tol-fit" type="text" placeholder="如 H7 / g6"/></label>
        </div>
      </div>`;
    wrap.querySelector("#dx-ok")!.addEventListener("click", () => {
      const tolKind = (body.querySelector<HTMLSelectElement>("#dx-tol-kind")!).value;
      ctx.onApplySize({
        faceTopoId: f1,
        faceTopoId2: f2,
        edgeTopoId: f1 ? "" : e1,
        subKind: (body.querySelector<HTMLSelectElement>("#dx-subkind")!).value,
        tolerance: {
          kind: tolKind,
          plus: parseFloat((body.querySelector<HTMLInputElement>("#dx-tol-plus")!).value) || 0,
          minus: parseFloat((body.querySelector<HTMLInputElement>("#dx-tol-minus")!).value) || 0,
          fitCode: (body.querySelector<HTMLInputElement>("#dx-tol-fit")!).value.trim(),
        },
      });
    });
    return;
  }

  if (ctx.mode === "dimxpert:location") {
    body.innerHTML = `
      <div class="pm-note">在视口中按住 Ctrl 选择两个面，或选择一个面并指定参考基准。</div>
      <div class="pm-group">
        <div class="pm-group-hd">定位参考</div>
        <div class="pm-group-body">
          <div class="pm-row"><span>目标面 1</span><code class="pm-sel-box">${escapeHTML(f1 || "请在视口中选择目标面")}</code></div>
          <div class="pm-row"><span>参考面 2</span><code class="pm-sel-box">${escapeHTML(f2 || "可选（或使用下方基准）")}</code></div>
          <label class="pm-row"><span>参考基准</span><select id="dx-datum-ref">${datumOptions}</select></label>
          <label class="pm-row"><span>测量类型</span>
            <select id="dx-loc-sub">
              <option value="">自动 (距离/角度)</option>
              <option value="distance">线性距离</option>
              <option value="angle">夹角 (°)</option>
            </select>
          </label>
          <label class="pm-row"><span>对称公差 (±)</span><input id="dx-loc-tol" type="number" step="0.01" value="0.1"/></label>
        </div>
      </div>`;
    wrap.querySelector("#dx-ok")!.addEventListener("click", () => {
      ctx.onApplyLocation({
        faceTopoId1: f1,
        faceTopoId2: f2,
        datumRef: (body.querySelector<HTMLSelectElement>("#dx-datum-ref")!).value,
        subKind: (body.querySelector<HTMLSelectElement>("#dx-loc-sub")!).value,
        tolerance: {
          kind: "symmetric",
          plus: parseFloat((body.querySelector<HTMLInputElement>("#dx-loc-tol")!).value) || 0.1,
        },
      });
    });
    return;
  }

  if (ctx.mode === "dimxpert:gdt") {
    let selectedChar = "position";
    body.innerHTML = `
      <div class="pm-note">在视口中选择一个面，然后选择几何公差符号、公差值与基准参考。</div>
      <div class="pm-group">
        <div class="pm-group-hd">所选面与符号</div>
        <div class="pm-group-body">
          <div class="pm-row"><span>目标面</span><code class="pm-sel-box">${escapeHTML(f1 || "请在视口中点击选择面")}</code></div>
          <div class="gdt-sym-grid" id="dx-gdt-grid">
            ${GDT_CHARACTERISTICS.map((c) => `<button type="button" class="gdt-sym-btn ${c.id === selectedChar ? "active" : ""}" data-char="${c.id}" title="${c.label}">${c.sym}</button>`).join("")}
          </div>
          <div class="pm-row"><span>当前符号</span><strong id="dx-gdt-lbl">⌖ 位置度</strong></div>
        </div>
      </div>
      <div class="pm-group">
        <div class="pm-group-hd">公差框格参数</div>
        <div class="pm-group-body">
          <label class="pm-row"><span>公差值 (mm)</span><input id="dx-gdt-val" type="number" step="0.01" value="0.05"/></label>
          <label class="pm-row"><span>直径公差带 (Ø)</span><input id="dx-gdt-dia" type="checkbox" checked/></label>
          <label class="pm-row"><span>实体状态</span>
            <select id="dx-gdt-mod">
              <option value="">无 (RFS)</option>
              <option value="MMC">Ⓜ 最大实体 (MMC)</option>
              <option value="LMC">Ⓛ 最小实体 (LMC)</option>
            </select>
          </label>
          <label class="pm-row"><span>第一基准</span><select id="dx-gdt-d1">${datumOptions}</select></label>
          <label class="pm-row"><span>第二基准</span><select id="dx-gdt-d2">${datumOptions}</select></label>
          <label class="pm-row"><span>第三基准</span><select id="dx-gdt-d3">${datumOptions}</select></label>
        </div>
      </div>`;
    body.querySelectorAll<HTMLButtonElement>("[data-char]").forEach((btn) => {
      btn.addEventListener("click", () => {
        selectedChar = btn.dataset.char!;
        body.querySelectorAll(".gdt-sym-btn").forEach((b) => b.classList.toggle("active", b === btn));
        body.querySelector<HTMLElement>("#dx-gdt-lbl")!.textContent = `${gdtSymbol(selectedChar)} ${gdtLabelZH(selectedChar)}`;
      });
    });
    wrap.querySelector("#dx-ok")!.addEventListener("click", () => {
      ctx.onApplyGDT({
        faceTopoId: f1,
        characteristic: selectedChar,
        tolerance: parseFloat((body.querySelector<HTMLInputElement>("#dx-gdt-val")!).value) || 0.05,
        diameterZone: (body.querySelector<HTMLInputElement>("#dx-gdt-dia")!).checked,
        materialCondition: (body.querySelector<HTMLSelectElement>("#dx-gdt-mod")!).value,
        datum1: (body.querySelector<HTMLSelectElement>("#dx-gdt-d1")!).value,
        datum2: (body.querySelector<HTMLSelectElement>("#dx-gdt-d2")!).value,
        datum3: (body.querySelector<HTMLSelectElement>("#dx-gdt-d3")!).value,
      });
    });
    return;
  }

  // Edit existing DimXpert item
  if (ctx.mode === "dimxpert:edit" && ctx.editItem) {
    const { kind, id } = ctx.editItem;
    const dx = ctx.snap.dimXpert;
    if (kind === "datum") {
      const dt: DimXpertDatum | undefined = dx?.datums.find((d) => d.id === id);
      if (!dt) return;
      body.innerHTML = `
        <div class="pm-group"><div class="pm-group-hd">基准属性</div><div class="pm-group-body">
          <label class="pm-row"><span>基准标签</span><input id="dx-e-lbl" type="text" maxlength="3" value="${escapeHTML(dt.label)}"/></label>
          <button type="button" class="relbtn" id="dx-e-del">删除此基准</button>
        </div></div>`;
      body.querySelector("#dx-e-del")!.addEventListener("click", () => ctx.onDeleteItem("datum", id));
      wrap.querySelector("#dx-ok")!.addEventListener("click", () => {
        ctx.onApplyUpdate({ kind: "datum", id, label: (body.querySelector<HTMLInputElement>("#dx-e-lbl")!).value.trim() });
      });
    } else if (kind === "dimension") {
      const dim: DimXpertDimension | undefined = dx?.dimensions.find((d) => d.id === id);
      if (!dim) return;
      body.innerHTML = `
        <div class="pm-group"><div class="pm-group-hd">尺寸公差 (${escapeHTML(formatDimXpertDimension(dim))})</div><div class="pm-group-body">
          <label class="pm-row"><span>公差样式</span>
            <select id="dx-e-tk">
              <option value="symmetric" ${dim.tolerance?.kind === "symmetric" ? "selected" : ""}>对称 (±)</option>
              <option value="bilateral" ${dim.tolerance?.kind === "bilateral" ? "selected" : ""}>双边 (+ / -)</option>
              <option value="limit" ${dim.tolerance?.kind === "limit" ? "selected" : ""}>极限范围</option>
              <option value="fit" ${dim.tolerance?.kind === "fit" ? "selected" : ""}>公差配合</option>
              <option value="none" ${!dim.tolerance?.kind || dim.tolerance?.kind === "none" ? "selected" : ""}>无公差</option>
            </select>
          </label>
          <label class="pm-row"><span>上偏差 / ±值</span><input id="dx-e-tp" type="number" step="0.01" value="${dim.tolerance?.plus ?? 0.1}"/></label>
          <label class="pm-row"><span>下偏差</span><input id="dx-e-tm" type="number" step="0.01" value="${dim.tolerance?.minus ?? 0.05}"/></label>
          <label class="pm-row"><span>配合代号</span><input id="dx-e-tf" type="text" value="${escapeHTML(dim.tolerance?.fitCode ?? "")}"/></label>
          <button type="button" class="relbtn" id="dx-e-del">删除此尺寸</button>
        </div></div>`;
      body.querySelector("#dx-e-del")!.addEventListener("click", () => ctx.onDeleteItem("dimension", id));
      wrap.querySelector("#dx-ok")!.addEventListener("click", () => {
        ctx.onApplyUpdate({
          kind: "dimension",
          id,
          tolerance: {
            kind: (body.querySelector<HTMLSelectElement>("#dx-e-tk")!).value,
            plus: parseFloat((body.querySelector<HTMLInputElement>("#dx-e-tp")!).value) || 0,
            minus: parseFloat((body.querySelector<HTMLInputElement>("#dx-e-tm")!).value) || 0,
            fitCode: (body.querySelector<HTMLInputElement>("#dx-e-tf")!).value.trim(),
          },
        });
      });
    } else if (kind === "gdt") {
      const g: DimXpertGDT | undefined = dx?.gdts.find((x) => x.id === id);
      if (!g) return;
      body.innerHTML = `
        <div class="pm-group"><div class="pm-group-hd">形位公差属性</div><div class="pm-group-body">
          <label class="pm-row"><span>几何特征</span>
            <select id="dx-e-char">
              ${GDT_CHARACTERISTICS.map((c) => `<option value="${c.id}" ${c.id === g.characteristic ? "selected" : ""}>${c.sym} ${c.label}</option>`).join("")}
            </select>
          </label>
          <label class="pm-row"><span>公差值 (mm)</span><input id="dx-e-gv" type="number" step="0.01" value="${g.tolerance}"/></label>
          <label class="pm-row"><span>直径公差带 (Ø)</span><input id="dx-e-gd" type="checkbox" ${g.diameterZone ? "checked" : ""}/></label>
          <label class="pm-row"><span>实体状态</span>
            <select id="dx-e-gm">
              <option value="" ${!g.materialCondition ? "selected" : ""}>无 (RFS)</option>
              <option value="MMC" ${g.materialCondition === "MMC" ? "selected" : ""}>Ⓜ MMC</option>
              <option value="LMC" ${g.materialCondition === "LMC" ? "selected" : ""}>Ⓛ LMC</option>
            </select>
          </label>
          <label class="pm-row"><span>基准 1</span><input id="dx-e-d1" type="text" maxlength="3" value="${escapeHTML(g.datum1 ?? "")}"/></label>
          <label class="pm-row"><span>基准 2</span><input id="dx-e-d2" type="text" maxlength="3" value="${escapeHTML(g.datum2 ?? "")}"/></label>
          <label class="pm-row"><span>基准 3</span><input id="dx-e-d3" type="text" maxlength="3" value="${escapeHTML(g.datum3 ?? "")}"/></label>
          <button type="button" class="relbtn" id="dx-e-del">删除此公差</button>
        </div></div>`;
      body.querySelector("#dx-e-del")!.addEventListener("click", () => ctx.onDeleteItem("gdt", id));
      wrap.querySelector("#dx-ok")!.addEventListener("click", () => {
        ctx.onApplyUpdate({
          kind: "gdt",
          id,
          characteristic: (body.querySelector<HTMLSelectElement>("#dx-e-char")!).value,
          gdtValue: parseFloat((body.querySelector<HTMLInputElement>("#dx-e-gv")!).value) || g.tolerance,
          diameterZone: (body.querySelector<HTMLInputElement>("#dx-e-gd")!).checked,
          materialCondition: (body.querySelector<HTMLSelectElement>("#dx-e-gm")!).value,
          datum1: (body.querySelector<HTMLInputElement>("#dx-e-d1")!).value.trim(),
          datum2: (body.querySelector<HTMLInputElement>("#dx-e-d2")!).value.trim(),
          datum3: (body.querySelector<HTMLInputElement>("#dx-e-d3")!).value.trim(),
        });
      });
    }
  }
}
