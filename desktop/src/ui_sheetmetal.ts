import type {
  EdgeRef,
  FaceRef,
  FlatBendLine,
  SheetMetalParams,
  Snapshot,
} from "./mygo";
import type { CommandGroupSpec, UnitSystem } from "./ui";
import { fromUserUnit, toUserUnit, unitLabel } from "./ui";

// ---- SolidWorks-style Multi-Tone Sheet Metal Icons -------------------------

export const SHEET_METAL_ICONS: Record<string, string> = {
  sheetMetalFolder: `<path d="M3 16l6-9h12l-6 9Z" fill="#7fc3fa" stroke="#245d96" stroke-width="1.3" stroke-linejoin="round"/><path d="M3 16v3h12l6-9v-3" fill="#529ee8" stroke="#245d96" stroke-width="1.2" stroke-linejoin="round"/>`,
  baseFlange: `<polygon points="3,13 11,7 21,11 13,17" fill="#fae28c" stroke="#855b0c" stroke-width="1.2" stroke-linejoin="round"/><polygon points="3,13 13,17 13,20 3,16" fill="#d9a838" stroke="#855b0c" stroke-width="1.2"/><polygon points="21,11 13,17 13,20 21,14" fill="#ecc352" stroke="#855b0c" stroke-width="1.2"/>`,
  edgeFlange: `<path d="M4 17h10a3 3 0 0 0 3-3V5h3v9a6 6 0 0 1-6 6H4Z" fill="#7fc3fa" stroke="#235c96" stroke-width="1.3" stroke-linejoin="round"/><line x1="14" y1="17" x2="14" y2="20" stroke="#e55a47" stroke-width="1.8"/>`,
  miterFlange: `<path d="M3 18h10l7-7V5h-3v4.5L11.5 15H3Z" fill="#f3c752" stroke="#855b0c" stroke-width="1.3" stroke-linejoin="round"/><path d="M6 12l4-4 3 3" fill="none" stroke="#2c7ad6" stroke-width="1.6" stroke-linecap="round"/>`,
  hem: `<path d="M4 16h12a3.5 3.5 0 0 0 0-7H9v2.8h7a.8.8 0 0 1 0 1.4H4Z" fill="#7fc3fa" stroke="#235c96" stroke-width="1.3" stroke-linejoin="round"/>`,
  jog: `<path d="M3 17h6a2 2 0 0 0 2-2V9a2 2 0 0 1 2-2h8v3h-7v5a5 5 0 0 1-5 5H3Z" fill="#f3c752" stroke="#855b0c" stroke-width="1.3" stroke-linejoin="round"/>`,
  sketchedBend: `<polygon points="3,16 11,16 11,19 3,19" fill="#b7c6d6" stroke="#4f6174" stroke-width="1.2"/><path d="M11 16L18 6l2.5 1.8L13.5 18.5Z" fill="#7fc3fa" stroke="#235c96" stroke-width="1.2"/><line x1="11" y1="11" x2="11" y2="21" stroke="#e55a47" stroke-width="1.5" stroke-dasharray="2.5 1.5"/>`,
  closedCorner: `<polygon points="4,18 4,6 10,6 10,12 18,12 18,18" fill="#c7d4e2" stroke="#4f6174" stroke-width="1.2"/><path d="M10 6h8v6h-8Z" fill="#fae28c" stroke="#855b0c" stroke-width="1.2"/><line x1="10" y1="6" x2="18" y2="12" stroke="#e55a47" stroke-width="1.5"/>`,
  vent: `<circle cx="12" cy="12" r="8" fill="#dce8f5" stroke="#3c5e80" stroke-width="1.4"/><circle cx="12" cy="12" r="4.2" fill="none" stroke="#3c5e80" stroke-width="1.3"/><line x1="4" y1="12" x2="20" y2="12" stroke="#3c5e80" stroke-width="1.3"/><line x1="12" y1="4" x2="12" y2="20" stroke="#3c5e80" stroke-width="1.3"/>`,
  unfold: `<rect x="3" y="13" width="8" height="4" fill="#c7d4e2" stroke="#4f6174" stroke-width="1.2"/><rect x="11" y="13" width="10" height="4" fill="#7fc3fa" stroke="#235c96" stroke-width="1.2"/><path d="M14 5a6 6 0 0 1 5 6" fill="none" stroke="#47c976" stroke-width="1.7" stroke-linecap="round"/><path d="M17 9.5l2 2 1.8-2.2" fill="none" stroke="#47c976" stroke-width="1.6" stroke-linecap="round"/>`,
  fold: `<rect x="3" y="14" width="8" height="4" fill="#c7d4e2" stroke="#4f6174" stroke-width="1.2"/><rect x="12" y="5" width="4" height="11" fill="#f3c752" stroke="#855b0c" stroke-width="1.2"/><path d="M20 13a6 6 0 0 0-5-6" fill="none" stroke="#3aa5f5" stroke-width="1.7" stroke-linecap="round"/>`,
  flatten: `<rect x="3" y="5" width="18" height="14" rx="1" fill="#dceafa" stroke="#236bb5" stroke-width="1.4"/><line x1="8.5" y1="5" x2="8.5" y2="19" stroke="#e55a47" stroke-width="1.4" stroke-dasharray="2.5 1.8"/><line x1="15.5" y1="5" x2="15.5" y2="19" stroke="#2a8cff" stroke-width="1.4" stroke-dasharray="2.5 1.8"/>`,
  flatDxf: `<rect x="3" y="4" width="14" height="16" rx="1.2" fill="#edf4fb" stroke="#3c6794" stroke-width="1.3"/><line x1="7" y1="4" x2="7" y2="20" stroke="#e55a47" stroke-width="1.2" stroke-dasharray="2 1.5"/><path d="M13 13h8M18.5 10.5L21 13l-2.5 2.5" fill="none" stroke="#269450" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>`,
};

// ---- SolidWorks 钣金 CommandManager Tab ------------------------------------

export const SHEET_METAL_COMMAND_GROUPS: CommandGroupSpec[] = [
  {
    id: "smg-base",
    label: "基体与法兰",
    items: [
      { id: "sheet:baseFlange", label: "基体法兰/薄片", icon: "baseFlange", keywords: "base flange tab sheet metal 钣金 基体法兰" },
      { id: "sheet:edgeFlange", label: "边线法兰", icon: "edgeFlange", keywords: "edge flange bend 边线法兰" },
      { id: "sheet:miterFlange", label: "斜接法兰", icon: "miterFlange", keywords: "miter flange 斜接法兰" },
    ],
  },
  {
    id: "smg-bend",
    label: "折弯与边角",
    items: [
      { id: "sheet:hem", label: "褶边", icon: "hem", keywords: "hem closed open teardrop rolled 褶边" },
      { id: "sheet:jog", label: "转折", icon: "jog", keywords: "jog offset bend 转折" },
      { id: "sheet:sketchedBend", label: "绘制的折弯", icon: "sketchedBend", keywords: "sketched bend 绘制的折弯" },
      { id: "sheet:closedCorner", label: "闭合角", icon: "closedCorner", keywords: "closed corner butt overlap 闭合角" },
    ],
  },
  {
    id: "smg-modify",
    label: "通风与展开",
    items: [
      { id: "sheet:vent", label: "通风口", icon: "vent", keywords: "vent ribs spars 通风口" },
      {
        stack: [
          { id: "sheet:unfold", label: "展开", icon: "unfold", size: "small", keywords: "unfold bend 展开" },
          { id: "sheet:fold", label: "折叠", icon: "fold", size: "small", keywords: "fold bend 折叠" },
        ],
      },
    ],
  },
  {
    id: "smg-flat",
    label: "平板型式",
    items: [
      { id: "sheet:flatten", label: "展平", icon: "flatten", keywords: "flatten flat pattern 展平 平板型式" },
      { id: "sheet:exportFlatDxf", label: "导出展平 DXF", icon: "flatDxf", keywords: "export flat pattern dxf 导出 展平" },
    ],
  },
];

export function sheetMetalFeatureIcon(kind: string): string | null {
  switch (kind) {
    case "baseFlange": return "baseFlange";
    case "edgeFlange": return "edgeFlange";
    case "miterFlange": return "miterFlange";
    case "hem": return "hem";
    case "jog": return "jog";
    case "sketchedBend": return "sketchedBend";
    case "closedCorner": return "closedCorner";
    case "vent": return "vent";
    case "unfold": return "unfold";
    case "fold": return "fold";
    default: return null;
  }
}

// ---- Sheet Metal PropertyManager Draft -------------------------------------

export type SheetMetalCommandKind =
  | "params"
  | "baseFlange"
  | "edgeFlange"
  | "miterFlange"
  | "hem"
  | "jog"
  | "sketchedBend"
  | "closedCorner"
  | "vent"
  | "unfold"
  | "fold"
  | "flatPattern";

export interface SheetMetalDraft {
  kind: SheetMetalCommandKind;
  editId?: string;
  sketchId: string;
  edges: EdgeRef[];
  faces: FaceRef[];
  fixedFace?: FaceRef;

  // Sheet Metal global params
  thickness: number;
  bendRadius: number;
  useDefaultRad: boolean;
  kFactor: number;
  bendAllowanceMode: "kfactor" | "bendAllowance" | "bendDeduction";
  bendAllowanceValue: number;
  bendDeductionValue: number;
  autoRelief: "rectangular" | "obround" | "tear";
  reliefRatio: number;

  // Flange / Hem / Jog / SketchedBend
  angleDeg: number;
  length: number;
  position: "material_inside" | "material_outside" | "bend_outside" | "bend_centerline";
  miterGap: number;
  offset: number;
  reverseDir: boolean;
  hemType: "closed" | "open" | "teardrop" | "rolled";
  gap: number;

  // Closed Corner
  cornerType: "butt" | "overlap" | "underlap";
  cornerGap: number;

  // Vent
  ribWidth: number;
  sparWidth: number;
  ribCount: number;
  sparCount: number;

  // Unfold / Fold
  allBends: boolean;
  bendIds: string[];
}

export function defaultSheetMetalDraft(
  kind: SheetMetalCommandKind,
  snap: Snapshot,
  edges: EdgeRef[],
  faces: FaceRef[],
): SheetMetalDraft {
  const sm = snap.sheetMetal?.params;
  const sketches = snap.sketches ?? [];
  const lastSketch = sketches[sketches.length - 1]?.id ?? "";
  return {
    kind,
    sketchId: lastSketch,
    edges: [...edges],
    faces: [...faces],
    fixedFace: faces[0],
    thickness: sm?.thickness ?? 2.0,
    bendRadius: sm?.defaultBendRadius ?? 2.0,
    useDefaultRad: kind !== "baseFlange" && kind !== "params",
    kFactor: sm?.kFactor ?? 0.5,
    bendAllowanceMode: (sm?.bendAllowanceMode as SheetMetalDraft["bendAllowanceMode"]) || "kfactor",
    bendAllowanceValue: sm?.bendAllowanceValue ?? 0,
    bendDeductionValue: sm?.bendDeductionValue ?? 0,
    autoRelief: (sm?.autoRelief as SheetMetalDraft["autoRelief"]) || "rectangular",
    reliefRatio: sm?.reliefRatio ?? 0.5,
    angleDeg: kind === "hem" ? 210 : 90,
    length: kind === "hem" ? 10 : 25,
    position: kind === "sketchedBend" ? "bend_centerline" : "material_inside",
    miterGap: 0.5,
    offset: kind === "jog" ? 10 : 0,
    reverseDir: false,
    hemType: "closed",
    gap: 1.0,
    cornerType: "butt",
    cornerGap: 0.5,
    ribWidth: 2.0,
    sparWidth: 2.0,
    ribCount: 4,
    sparCount: 1,
    allBends: true,
    bendIds: [],
  };
}

export interface SheetMetalPanelHandlers {
  update(patch: Partial<SheetMetalDraft>): void;
  commit(): void;
  cancel(): void;
  toggleFlatten(): void;
  exportFlatDxf(): void;
}

function esc(s: string): string {
  return s
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

const PM_TITLES: Record<SheetMetalCommandKind, string> = {
  params: "钣金参数",
  baseFlange: "基体法兰/薄片",
  edgeFlange: "边线法兰",
  miterFlange: "斜接法兰",
  hem: "褶边",
  jog: "转折",
  sketchedBend: "绘制的折弯",
  closedCorner: "闭合角",
  vent: "通风口",
  unfold: "展开",
  fold: "折叠",
  flatPattern: "平板型式（展平）",
};

export function renderSheetMetalPropertyManager(
  host: HTMLElement,
  snap: Snapshot,
  draft: SheetMetalDraft,
  units: UnitSystem,
  handlers: SheetMetalPanelHandlers,
) {
  const uLbl = unitLabel(units);
  const toU = (mm: number) => toUserUnit(mm, units);
  const sketches = snap.sketches ?? [];
  const bends = snap.sheetMetal?.bends ?? [];
  const fp = snap.sheetMetal?.flatPattern;

  const sketchOptions = sketches
    .map((s) => `<option value="${esc(s.id)}" ${s.id === draft.sketchId ? "selected" : ""}>${esc(s.name)}</option>`)
    .join("");

  let bodyHTML = "";

  if (draft.kind === "flatPattern") {
    const isFlat = !!snap.sheetMetal?.flattened;
    const bendRows = (fp?.bendLines ?? [])
      .map((bl: FlatBendLine, i: number) => `
        <tr>
          <td>${i + 1}</td>
          <td><span style="color:${bl.direction === "DOWN" ? "#d9532f" : "#1f75d6"};font-weight:600">${bl.direction === "DOWN" ? "向下" : "向上"}</span></td>
          <td>${bl.angleDeg.toFixed(1)}°</td>
          <td>${toU(bl.bendRadius)}${uLbl}</td>
          <td>${toU(bl.bendAllowance)}${uLbl}</td>
        </tr>`)
      .join("");
    bodyHTML = `
      <div class="pm-msg-box info">
        ${isFlat ? "当前处于实时三维展平视图，已显示虚线折弯中心线。" : "当前处于折叠状态，点击下方按钮可实时切换展平视图。"}
      </div>
      ${fp ? `
      <div class="pm-group">
        <div class="pm-group-title">展开毛坯尺寸</div>
        <div class="pm-dims">
          <span>展开宽度</span><span>${toU(fp.width)} ${uLbl}</span>
          <span>展开高度</span><span>${toU(fp.height)} ${uLbl}</span>
          <span>展开面积</span><span>${fp.area.toFixed(2)} mm²</span>
          <span>板厚 / K 因子</span><span>${toU(fp.thickness)} ${uLbl} / ${fp.kFactor.toFixed(3)}</span>
          <span>折弯数 / 内孔数</span><span>${fp.bendCount} / ${fp.innerLoopCount}</span>
        </div>
      </div>
      <div class="pm-group">
        <div class="pm-group-title">折弯线表 (${fp.bendLines.length})</div>
        ${fp.bendLines.length > 0 ? `
          <table style="width:100%;font-size:11px;border-collapse:collapse">
            <thead><tr style="opacity:0.75;text-align:left"><th>#</th><th>方向</th><th>角度</th><th>半径</th><th>BA</th></tr></thead>
            <tbody>${bendRows}</tbody>
          </table>` : `<div class="pm-note">尚无折弯线</div>`}
      </div>` : `<div class="pm-note">未生成平板型式数据</div>`}
      <div class="pm-group">
        <div class="pm-quick-planes">
          <button type="button" id="sm-toggle-flat">${isFlat ? "退出展平" : "切换展平"}</button>
          <button type="button" id="sm-export-dxf">导出展平 DXF…</button>
        </div>
      </div>`;
  } else if (draft.kind === "params" || draft.kind === "baseFlange") {
    bodyHTML = `
      ${draft.kind === "baseFlange" ? `
      <div class="pm-group">
        <div class="pm-group-title">轮廓草图</div>
        <label class="pm-row"><span>草图</span>
          <select id="sm-sketch">${sketchOptions || `<option value="">（请先绘制闭合草图）</option>`}</select>
        </label>
      </div>` : ""}
      <div class="pm-group">
        <div class="pm-group-title">钣金参数</div>
        <label class="pm-row"><span>厚度 (${uLbl})</span><input id="sm-thickness" type="number" step="0.5" min="0.1" value="${toU(draft.thickness)}" /></label>
        <label class="pm-row"><span>默认折弯半径 (${uLbl})</span><input id="sm-radius" type="number" step="0.5" min="0.05" value="${toU(draft.bendRadius)}" /></label>
        ${draft.kind === "baseFlange" ? `<label class="pm-check"><input id="sm-rev" type="checkbox" ${draft.reverseDir ? "checked" : ""} /> 反向厚度</label>` : ""}
      </div>
      <div class="pm-group">
        <div class="pm-group-title">折弯系数</div>
        <label class="pm-row"><span>计算方式</span>
          <select id="sm-bamode">
            <option value="kfactor" ${draft.bendAllowanceMode === "kfactor" ? "selected" : ""}>K 因子</option>
            <option value="bendAllowance" ${draft.bendAllowanceMode === "bendAllowance" ? "selected" : ""}>折弯系数 (BA)</option>
            <option value="bendDeduction" ${draft.bendAllowanceMode === "bendDeduction" ? "selected" : ""}>折弯扣除 (BD)</option>
          </select>
        </label>
        ${draft.bendAllowanceMode === "kfactor" ? `<label class="pm-row"><span>K 因子 (0–1)</span><input id="sm-kfactor" type="number" step="0.05" min="0" max="1" value="${draft.kFactor}" /></label>` : ""}
        ${draft.bendAllowanceMode === "bendAllowance" ? `<label class="pm-row"><span>BA (${uLbl})</span><input id="sm-baval" type="number" step="0.2" min="0" value="${toU(draft.bendAllowanceValue)}" /></label>` : ""}
        ${draft.bendAllowanceMode === "bendDeduction" ? `<label class="pm-row"><span>BD (${uLbl})</span><input id="sm-bdval" type="number" step="0.2" min="0" value="${toU(draft.bendDeductionValue)}" /></label>` : ""}
      </div>
      <div class="pm-group">
        <div class="pm-group-title">自动释放槽</div>
        <label class="pm-row"><span>类型</span>
          <select id="sm-relief">
            <option value="rectangular" ${draft.autoRelief === "rectangular" ? "selected" : ""}>矩形</option>
            <option value="obround" ${draft.autoRelief === "obround" ? "selected" : ""}>矩圆形</option>
            <option value="tear" ${draft.autoRelief === "tear" ? "selected" : ""}>撕裂形</option>
          </select>
        </label>
        <label class="pm-row"><span>释放槽比例</span><input id="sm-reliefratio" type="number" step="0.1" min="0.1" max="2" value="${draft.reliefRatio}" /></label>
      </div>`;
  } else if (draft.kind === "edgeFlange") {
    bodyHTML = `
      <div class="pm-group">
        <div class="pm-group-title">法兰参数（在视图中点选线性边线）</div>
        <div class="pm-msg-box info">已选边线：${draft.edges.length} 条${draft.edges.length > 0 ? "" : "（按 Ctrl 可多选相邻边线自动斜接）"}</div>
        ${draft.edges.length > 0 ? `<button type="button" id="sm-clear-edges" class="pm-btn-sm">清空边线选择</button>` : ""}
        <label class="pm-check"><input id="sm-usedefrad" type="checkbox" ${draft.useDefaultRad ? "checked" : ""} /> 使用默认折弯半径 (${toU(snap.sheetMetal?.params.defaultBendRadius ?? draft.bendRadius)} ${uLbl})</label>
        ${!draft.useDefaultRad ? `<label class="pm-row"><span>折弯半径 (${uLbl})</span><input id="sm-radius" type="number" step="0.5" min="0.1" value="${toU(draft.bendRadius)}" /></label>` : ""}
      </div>
      <div class="pm-group">
        <div class="pm-group-title">角度与长度</div>
        <label class="pm-row"><span>折弯角度 (°)</span><input id="sm-angle" type="number" step="5" min="5" max="175" value="${draft.angleDeg}" /></label>
        <label class="pm-row"><span>法兰长度 (${uLbl})</span><input id="sm-length" type="number" step="2" min="1" value="${toU(draft.length)}" /></label>
        <label class="pm-check"><input id="sm-rev" type="checkbox" ${draft.reverseDir ? "checked" : ""} /> 反转折弯方向</label>
      </div>
      <div class="pm-group">
        <div class="pm-group-title">法兰位置与斜接间隙</div>
        <label class="pm-row"><span>法兰位置</span>
          <select id="sm-pos">
            <option value="material_inside" ${draft.position === "material_inside" ? "selected" : ""}>材料在内</option>
            <option value="material_outside" ${draft.position === "material_outside" ? "selected" : ""}>材料在外</option>
            <option value="bend_outside" ${draft.position === "bend_outside" ? "selected" : ""}>折弯在外</option>
          </select>
        </label>
        <label class="pm-row"><span>斜接间隙 (${uLbl})</span><input id="sm-mitergap" type="number" step="0.1" min="0.05" value="${toU(draft.miterGap)}" /></label>
      </div>`;
  } else if (draft.kind === "miterFlange") {
    bodyHTML = `
      <div class="pm-group">
        <div class="pm-group-title">斜接法兰轮廓与路径</div>
        <label class="pm-row"><span>轮廓草图</span><select id="sm-sketch">${sketchOptions}</select></label>
        <div class="pm-msg-box info">已选边线：${draft.edges.length} 条（可多选连续边线自动斜接）</div>
        <label class="pm-check"><input id="sm-usedefrad" type="checkbox" ${draft.useDefaultRad ? "checked" : ""} /> 使用默认折弯半径</label>
        ${!draft.useDefaultRad ? `<label class="pm-row"><span>折弯半径 (${uLbl})</span><input id="sm-radius" type="number" step="0.5" min="0.1" value="${toU(draft.bendRadius)}" /></label>` : ""}
        <label class="pm-row"><span>斜接间隙 (${uLbl})</span><input id="sm-mitergap" type="number" step="0.1" min="0.05" value="${toU(draft.miterGap)}" /></label>
        <label class="pm-check"><input id="sm-rev" type="checkbox" ${draft.reverseDir ? "checked" : ""} /> 反转方向</label>
      </div>`;
  } else if (draft.kind === "hem") {
    bodyHTML = `
      <div class="pm-group">
        <div class="pm-group-title">褶边边线与类型</div>
        <div class="pm-msg-box info">已选边线：${draft.edges.length} 条</div>
        <label class="pm-row"><span>类型与大小</span>
          <select id="sm-hemtype">
            <option value="closed" ${draft.hemType === "closed" ? "selected" : ""}>闭合褶边</option>
            <option value="open" ${draft.hemType === "open" ? "selected" : ""}>打开褶边</option>
            <option value="teardrop" ${draft.hemType === "teardrop" ? "selected" : ""}>泪滴形褶边</option>
            <option value="rolled" ${draft.hemType === "rolled" ? "selected" : ""}>卷边</option>
          </select>
        </label>
        ${(draft.hemType === "closed" || draft.hemType === "open") ? `<label class="pm-row"><span>长度 (${uLbl})</span><input id="sm-length" type="number" step="1" min="1" value="${toU(draft.length)}" /></label>` : ""}
        ${draft.hemType === "open" ? `<label class="pm-row"><span>间隙 (${uLbl})</span><input id="sm-gap" type="number" step="0.5" min="0.2" value="${toU(draft.gap)}" /></label>` : ""}
        ${(draft.hemType === "teardrop" || draft.hemType === "rolled") ? `
          <label class="pm-row"><span>角度 (°)</span><input id="sm-angle" type="number" step="10" min="185" max="300" value="${draft.angleDeg}" /></label>
          <label class="pm-row"><span>半径 (${uLbl})</span><input id="sm-radius" type="number" step="0.5" min="0.5" value="${toU(draft.bendRadius)}" /></label>` : ""}
        <label class="pm-check"><input id="sm-rev" type="checkbox" ${draft.reverseDir ? "checked" : ""} /> 反转方向</label>
      </div>`;
  } else if (draft.kind === "jog") {
    bodyHTML = `
      <div class="pm-group">
        <div class="pm-group-title">转折参数</div>
        <label class="pm-row"><span>折弯线草图</span><select id="sm-sketch">${sketchOptions}</select></label>
        <div class="pm-msg-box info">固定面：${draft.fixedFace ? (draft.fixedFace.topoId || "已选面") : "默认基体侧"}</div>
        <label class="pm-row"><span>转折偏移 (${uLbl})</span><input id="sm-offset" type="number" step="1" min="1" value="${toU(draft.offset)}" /></label>
        <label class="pm-row"><span>转折角度 (°)</span><input id="sm-angle" type="number" step="5" min="15" max="90" value="${draft.angleDeg}" /></label>
        <label class="pm-check"><input id="sm-usedefrad" type="checkbox" ${draft.useDefaultRad ? "checked" : ""} /> 使用默认折弯半径</label>
        ${!draft.useDefaultRad ? `<label class="pm-row"><span>折弯半径 (${uLbl})</span><input id="sm-radius" type="number" step="0.5" min="0.1" value="${toU(draft.bendRadius)}" /></label>` : ""}
        <label class="pm-check"><input id="sm-rev" type="checkbox" ${draft.reverseDir ? "checked" : ""} /> 反转方向</label>
      </div>`;
  } else if (draft.kind === "sketchedBend") {
    bodyHTML = `
      <div class="pm-group">
        <div class="pm-group-title">绘制的折弯参数</div>
        <label class="pm-row"><span>折弯线草图</span><select id="sm-sketch">${sketchOptions}</select></label>
        <div class="pm-msg-box info">固定面：${draft.fixedFace ? (draft.fixedFace.topoId || "已选面") : "默认基体侧"}</div>
        <label class="pm-row"><span>折弯角度 (°)</span><input id="sm-angle" type="number" step="5" min="5" max="175" value="${draft.angleDeg}" /></label>
        <label class="pm-row"><span>折弯位置</span>
          <select id="sm-pos">
            <option value="bend_centerline" ${draft.position === "bend_centerline" ? "selected" : ""}>折弯中心线</option>
            <option value="material_inside" ${draft.position === "material_inside" ? "selected" : ""}>材料在内</option>
            <option value="material_outside" ${draft.position === "material_outside" ? "selected" : ""}>材料在外</option>
            <option value="bend_outside" ${draft.position === "bend_outside" ? "selected" : ""}>折弯在外</option>
          </select>
        </label>
        <label class="pm-check"><input id="sm-usedefrad" type="checkbox" ${draft.useDefaultRad ? "checked" : ""} /> 使用默认折弯半径</label>
        ${!draft.useDefaultRad ? `<label class="pm-row"><span>折弯半径 (${uLbl})</span><input id="sm-radius" type="number" step="0.5" min="0.1" value="${toU(draft.bendRadius)}" /></label>` : ""}
        <label class="pm-check"><input id="sm-rev" type="checkbox" ${draft.reverseDir ? "checked" : ""} /> 反转方向</label>
      </div>`;
  } else if (draft.kind === "closedCorner") {
    bodyHTML = `
      <div class="pm-group">
        <div class="pm-group-title">要延伸的法兰面</div>
        <div class="pm-msg-box info">已选面：${draft.faces.length} 个（留空则自动匹配相邻折弯法兰）</div>
        <label class="pm-row"><span>边角类型</span>
          <select id="sm-cornertype">
            <option value="butt" ${draft.cornerType === "butt" ? "selected" : ""}>对接 (Butt)</option>
            <option value="overlap" ${draft.cornerType === "overlap" ? "selected" : ""}>重叠 (Overlap)</option>
            <option value="underlap" ${draft.cornerType === "underlap" ? "selected" : ""}>下重叠 (Underlap)</option>
          </select>
        </label>
        <label class="pm-row"><span>缝隙距离 (${uLbl})</span><input id="sm-cornergap" type="number" step="0.1" min="0.05" value="${toU(draft.cornerGap)}" /></label>
      </div>`;
  } else if (draft.kind === "vent") {
    bodyHTML = `
      <div class="pm-group">
        <div class="pm-group-title">通风口边界与栅格</div>
        <label class="pm-row"><span>边界草图</span><select id="sm-sketch">${sketchOptions}</select></label>
        <label class="pm-row"><span>径向筋数量</span><input id="sm-ribcount" type="number" step="1" min="0" max="16" value="${draft.ribCount}" /></label>
        <label class="pm-row"><span>筋宽度 (${uLbl})</span><input id="sm-ribwidth" type="number" step="0.5" min="0.5" value="${toU(draft.ribWidth)}" /></label>
        <label class="pm-row"><span>同心翼梁数</span><input id="sm-sparcount" type="number" step="1" min="0" max="8" value="${draft.sparCount}" /></label>
        <label class="pm-row"><span>翼梁宽度 (${uLbl})</span><input id="sm-sparwidth" type="number" step="0.5" min="0.5" value="${toU(draft.sparWidth)}" /></label>
      </div>`;
  } else if (draft.kind === "unfold" || draft.kind === "fold") {
    const targetBends = bends.filter((b) => (draft.kind === "unfold" ? !b.unfolded : b.unfolded));
    const listHTML = targetBends
      .map((b) => {
        const checked = draft.allBends || draft.bendIds.includes(b.id);
        return `<label class="pm-check"><input type="checkbox" class="sm-bend-chk" value="${esc(b.id)}" ${checked ? "checked" : ""} ${draft.allBends ? "disabled" : ""} /> ${esc(b.label)} (${b.angleDeg.toFixed(0)}°)</label>`;
      })
      .join("");
    bodyHTML = `
      <div class="pm-group">
        <div class="pm-group-title">${draft.kind === "unfold" ? "要展开的折弯" : "要重新折叠的折弯"}</div>
        <div class="pm-msg-box info">固定面：${draft.fixedFace ? (draft.fixedFace.topoId || "已选面") : "默认基体平面"}</div>
        <label class="pm-check"><input id="sm-allbends" type="checkbox" ${draft.allBends ? "checked" : ""} /> 收集所有折弯 (${targetBends.length})</label>
        <div style="margin-top:4px">${listHTML || `<div class="pm-note">当前没有可操作的折弯</div>`}</div>
      </div>`;
  }

  host.innerHTML = `
    <div class="property">
      <div class="pm-head">
        <div class="pm-title-row">
          <strong>${esc(PM_TITLES[draft.kind])}</strong>
          <div class="pm-actions">
            ${draft.kind !== "flatPattern" ? `<button type="button" class="iconbtn ok" id="pm-ok" title="确定 (Enter)">✓</button>` : ""}
            <button type="button" class="iconbtn cancel" id="pm-cancel" title="取消 (Esc)">✕</button>
          </div>
        </div>
      </div>
      <div class="pm-body">${bodyHTML}</div>
    </div>`;

  host.querySelector("#pm-ok")?.addEventListener("click", () => handlers.commit());
  host.querySelector("#pm-cancel")?.addEventListener("click", () => handlers.cancel());
  host.querySelector("#sm-toggle-flat")?.addEventListener("click", () => handlers.toggleFlatten());
  host.querySelector("#sm-export-dxf")?.addEventListener("click", () => handlers.exportFlatDxf());
  host.querySelector("#sm-clear-edges")?.addEventListener("click", () => handlers.update({ edges: [] }));

  const bindLinear = (sel: string, key: keyof SheetMetalDraft) => {
    const el = host.querySelector<HTMLInputElement>(sel);
    el?.addEventListener("change", () => handlers.update({ [key]: fromUserUnit(Number(el.value), units) } as Partial<SheetMetalDraft>));
  };
  const bindNum = (sel: string, key: keyof SheetMetalDraft) => {
    const el = host.querySelector<HTMLInputElement>(sel);
    el?.addEventListener("change", () => handlers.update({ [key]: Number(el.value) } as Partial<SheetMetalDraft>));
  };
  const bindSelect = (sel: string, key: keyof SheetMetalDraft) => {
    const el = host.querySelector<HTMLSelectElement>(sel);
    el?.addEventListener("change", () => handlers.update({ [key]: el.value } as Partial<SheetMetalDraft>));
  };
  const bindCheck = (sel: string, key: keyof SheetMetalDraft) => {
    const el = host.querySelector<HTMLInputElement>(sel);
    el?.addEventListener("change", () => handlers.update({ [key]: el.checked } as Partial<SheetMetalDraft>));
  };

  bindSelect("#sm-sketch", "sketchId");
  bindLinear("#sm-thickness", "thickness");
  bindLinear("#sm-radius", "bendRadius");
  bindNum("#sm-kfactor", "kFactor");
  bindSelect("#sm-bamode", "bendAllowanceMode");
  bindLinear("#sm-baval", "bendAllowanceValue");
  bindLinear("#sm-bdval", "bendDeductionValue");
  bindSelect("#sm-relief", "autoRelief");
  bindNum("#sm-reliefratio", "reliefRatio");
  bindCheck("#sm-usedefrad", "useDefaultRad");
  bindNum("#sm-angle", "angleDeg");
  bindLinear("#sm-length", "length");
  bindLinear("#sm-offset", "offset");
  bindLinear("#sm-mitergap", "miterGap");
  bindLinear("#sm-gap", "gap");
  bindSelect("#sm-pos", "position");
  bindSelect("#sm-hemtype", "hemType");
  bindSelect("#sm-cornertype", "cornerType");
  bindLinear("#sm-cornergap", "cornerGap");
  bindNum("#sm-ribcount", "ribCount");
  bindLinear("#sm-ribwidth", "ribWidth");
  bindNum("#sm-sparcount", "sparCount");
  bindLinear("#sm-sparwidth", "sparWidth");
  bindCheck("#sm-rev", "reverseDir");
  bindCheck("#sm-allbends", "allBends");

  host.querySelectorAll<HTMLInputElement>(".sm-bend-chk").forEach((chk) => {
    chk.addEventListener("change", () => {
      const ids = Array.from(host.querySelectorAll<HTMLInputElement>(".sm-bend-chk"))
        .filter((c) => c.checked)
        .map((c) => c.value);
      handlers.update({ bendIds: ids });
    });
  });
}

export function buildSheetMetalParamsFromDraft(d: SheetMetalDraft, prev?: SheetMetalParams): SheetMetalParams {
  return {
    thickness: d.thickness,
    defaultBendRadius: d.bendRadius,
    kFactor: d.kFactor,
    bendAllowanceMode: d.bendAllowanceMode,
    bendAllowanceValue: d.bendAllowanceValue,
    bendDeductionValue: d.bendDeductionValue,
    autoRelief: d.autoRelief,
    reliefRatio: d.reliefRatio,
    flattened: prev?.flattened ?? false,
    baseFeatureId: prev?.baseFeatureId ?? "",
  };
}
