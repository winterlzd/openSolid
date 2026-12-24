import { planarOptions } from "./mechanical_input";
import { planeName, standardPlanes } from "./standard_planes";
import type {
  DrawingCutListTable,
  FaceRef,
  Snapshot,
  StructuralProfileSpec,
  WeldmentFeature,
} from "./mygo";
import type { CommandGroupSpec, UnitSystem } from "./ui";
import { escapeHTML, fromUserUnit, unitLabel } from "./ui_values";

// W3-A: SolidWorks-style Weldments (焊件) Icons, CommandManager, PropertyManagers & Drawing Table SVG.

export const WELDMENT_ICONS: Record<string, string> = {
  weldmentFolder: `<rect x="3" y="5" width="18" height="14" rx="1.2" fill="#f7dfa0" stroke="#855b0c" stroke-width="1.3"/><path d="M3 9h18" stroke="#855b0c" stroke-width="1.1"/><path d="M7 13h10M7 16h7" stroke="#614209" stroke-width="1.2" stroke-linecap="round"/>`,
  structuralMember: `<path d="M3 16l7-11h6l-7 11Z" fill="#7fc3fa" stroke="#245d96" stroke-width="1.3" stroke-linejoin="round"/><path d="M16 5v3l-7 11v-3Z" fill="#529ee8" stroke="#245d96" stroke-width="1.2" stroke-linejoin="round"/><path d="M3 16h6v3H3Z" fill="#a9d7fd" stroke="#245d96" stroke-width="1.2"/>`,
  weldmentTrim: `<rect x="3" y="13" width="14" height="5" fill="#7fc3fa" stroke="#245d96" stroke-width="1.2"/><rect x="13" y="4" width="5" height="14" fill="#fae28c" stroke="#855b0c" stroke-width="1.2"/><line x1="12" y1="12" x2="19" y2="19" stroke="#e55a47" stroke-width="1.7" stroke-linecap="round"/>`,
  endCap: `<rect x="4" y="9" width="12" height="10" fill="#c7d4e2" stroke="#4f6174" stroke-width="1.2"/><rect x="6.5" y="11.5" width="7" height="5" fill="#ffffff" stroke="#4f6174" stroke-width="1"/><rect x="3" y="5" width="14" height="4" rx="0.8" fill="#fae28c" stroke="#855b0c" stroke-width="1.2"/>`,
  gusset: `<rect x="3" y="16" width="18" height="4" fill="#c7d4e2" stroke="#4f6174" stroke-width="1.2"/><rect x="3" y="4" width="4" height="12" fill="#c7d4e2" stroke="#4f6174" stroke-width="1.2"/><polygon points="7,16 7,7 16,16" fill="#fae28c" stroke="#855b0c" stroke-width="1.3" stroke-linejoin="round"/>`,
  weldBead: `<path d="M3 3h4v14h14v4H3z" fill="#c3d2e1" stroke="#3d5e7a" stroke-width="1.2"/><path d="M7 17V8q2 7 9 9z" fill="#ffba4f" stroke="#9c5b09" stroke-width="1.3"/><path d="m11 10 6-6h5" stroke="#386ea4" fill="none" stroke-width="1.3"/>`,
  cutList: `<rect x="3" y="4" width="18" height="16" rx="1" fill="#ffffff" stroke="#3c5e80" stroke-width="1.3"/><rect x="3" y="4" width="18" height="4.5" fill="#f7dfa0" stroke="#855b0c" stroke-width="1"/><line x1="8" y1="4" x2="8" y2="20" stroke="#3c5e80" stroke-width="1"/><line x1="14" y1="4" x2="14" y2="20" stroke="#3c5e80" stroke-width="1"/><line x1="3" y1="12.5" x2="21" y2="12.5" stroke="#3c5e80" stroke-width="0.9"/><line x1="3" y1="16.2" x2="21" y2="16.2" stroke="#3c5e80" stroke-width="0.9"/>`,
  cutListTable: `<rect x="3" y="4" width="18" height="16" rx="1" fill="#ffffff" stroke="#47607a" stroke-width="1.3"/><rect x="3" y="4" width="18" height="4.5" fill="#fae28c" stroke="#855b0c" stroke-width="1"/><line x1="8.5" y1="4" x2="8.5" y2="20" stroke="#47607a" stroke-width="1"/><line x1="14.5" y1="4" x2="14.5" y2="20" stroke="#47607a" stroke-width="1"/><line x1="3" y1="12.5" x2="21" y2="12.5" stroke="#47607a" stroke-width="0.9"/><line x1="3" y1="16.2" x2="21" y2="16.2" stroke="#47607a" stroke-width="0.9"/>`,
};

export const WELDMENT_COMMAND_GROUPS: CommandGroupSpec[] = [
  {
    id: "wmg-member",
    label: "结构构件",
    items: [
      { id: "weld:structuralMember", label: "结构构件", icon: "structuralMember", keywords: "structural member tube pipe beam angle channel weldment 焊件 结构构件 方管 圆管 工字钢" },
      { id: "weld:weldmentTrim", label: "剪裁/延伸", icon: "weldmentTrim", keywords: "trim extend miter butt weldment 剪裁 延伸 斜接 对接" },
    ],
  },
  {
    id: "wmg-detail",
    label: "连接与细节",
    items: [
      { id: "weld:endCap", label: "顶端盖", icon: "endCap", keywords: "end cap plate tube cover 顶端盖" },
      { id: "weld:gusset", label: "角撑板", icon: "gusset", keywords: "gusset rib triangular polygonal stiffening 角撑板" },
      { id: "weld:weldBead", label: "角焊缝", icon: "weldBead", keywords: "weld bead fillet intermittent stitch 角焊缝 焊脚 断续焊 连续焊" },
    ],
  },
  {
    id: "wmg-cutlist",
    label: "切割清单",
    items: [
      { id: "weld:cutList", label: "切割清单", icon: "cutList", keywords: "cut list weldment table length angle mass 切割清单" },
    ],
  },
];

export function weldmentFeatureIcon(kind: string): string | null {
  switch (kind) {
    case "structuralMember": return "structuralMember";
    case "weldmentTrim": return "weldmentTrim";
    case "endCap": return "endCap";
    case "gusset": return "gusset";
    case "weldBead": return "weldBead";
    default: return null;
  }
}

export type WeldmentCommandKind =
  | "structuralMember"
  | "weldmentTrim"
  | "endCap"
  | "gusset"
  | "weldBead"
  | "cutList";

export interface WeldmentDraft {
  kind: WeldmentCommandKind;
  editId?: string;
  original?: WeldmentFeature;
  previewVisible: boolean;
  weldMode: "equal" | "unequal" | "throat";
  weldLeg: number;
  weldLeg2: number;
  weldThroat: number;
  weldEndOffset: number;
  weldLength: number;
  weldPitch: number;
  weldOffset: number;
  reverse: boolean;
  // Structural Member
  sketchId: string;
  standard: string;
  profileType: string;
  profileSize: string;
  cornerTreatment: "end_miter" | "end_butt1" | "end_butt2" | "none";
  weldGap: number;
  rotationDeg: number;
  mirrorProfile: boolean;
  mirrorAxis: "horizontal" | "vertical";
  locateOffsetX: number;
  locateOffsetY: number;
  // Trim / Extend
  trimType: "end_trim" | "end_miter" | "end_butt1" | "end_butt2";
  targetBodyIds: string[];
  toolKind: "body" | "plane" | "face";
  toolBodyIds: string[];
  toolPlane: string;
  toolFaces: FaceRef[];
  allowExtension: boolean;
  // End Cap
  capFaces: FaceRef[];
  capBodyIdx: number;
  capEnd: "end" | "start" | "both";
  capDirection: "outward" | "inward" | "internal";
  capThickness: number;
  useThicknessRatio: boolean;
  thicknessRatio: number;
  insetOffset: number;
  cornerTreatmentCap: "none" | "chamfer" | "fillet";
  cornerSize: number;
  // Gusset
  gussetFaces: FaceRef[];
  gussetProfile: "triangular" | "polygonal";
  d1: number;
  d2: number;
  d3: number;
  d4: number;
  gussetThickness: number;
  thicknessSide: "both" | "inner" | "outer";
  location: "start" | "mid" | "end";
  locationOffset: number;
}

const FALLBACK_PROFILE_TYPES: Array<{ type: string; typeZh: string; sizes: string[] }> = [
  { type: "square_tube", typeZh: "方管", sizes: ["20×20×2", "30×30×2.5", "40×40×3", "50×50×4", "80×80×5"] },
  { type: "rect_tube", typeZh: "矩形管", sizes: ["40×20×2.5", "60×40×3", "80×40×4"] },
  { type: "round_pipe", typeZh: "圆管", sizes: ["DN15 (21.3×2.8)", "DN25 (33.7×3.2)", "DN40 (48.3×3.5)", "DN50 (60.3×3.9)"] },
  { type: "angle_iron", typeZh: "等边角钢", sizes: ["L30×30×3", "L40×40×4", "L50×50×5"] },
  { type: "c_channel", typeZh: "槽钢", sizes: ["C80×40×5", "C100×48×5.3"] },
  { type: "i_beam", typeZh: "工字钢", sizes: ["I100×68×4.5", "H100×100×6×8"] },
];

export function defaultWeldmentDraft(
  kind: WeldmentCommandKind,
  snap: Snapshot,
  faces: FaceRef[],
): WeldmentDraft {
  const s3 = snap.sketches3d ?? [];
  const s2 = snap.sketches ?? [];
  const defaultSketch = s3.length > 0
    ? s3[s3.length - 1]!.id
    : (s2.length > 0 ? s2[s2.length - 1]!.id : "");
  const members = snap.weldment?.members?.filter((m) => m.kind === "structural_member") ?? [];
  const targetIds = members.length > 0 ? [members[0]!.id] : [];
  const toolIds = members.length > 1 ? [members[1]!.id] : [];
  return {
    kind,
    previewVisible: true,
    weldMode: "equal",
    weldLeg: 3,
    weldLeg2: 3,
    weldThroat: 2,
    weldEndOffset: 0,
    weldLength: 0,
    weldPitch: 0,
    weldOffset: 0,
    reverse: false,
    sketchId: defaultSketch,
    standard: "ISO",
    profileType: "square_tube",
    profileSize: "40×40×3",
    cornerTreatment: "end_miter",
    weldGap: 0,
    rotationDeg: 0,
    mirrorProfile: false,
    mirrorAxis: "horizontal",
    locateOffsetX: 0,
    locateOffsetY: 0,
    trimType: "end_trim",
    targetBodyIds: targetIds,
    toolKind: faces.length > 0 ? "face" : (toolIds.length > 0 ? "body" : "plane"),
    toolBodyIds: toolIds,
    toolPlane: "Front",
    toolFaces: faces.slice(),
    allowExtension: true,
    capFaces: faces.slice(),
    capBodyIdx: members[0]?.bodyIndex ?? 0,
    capEnd: "end",
    capDirection: "outward",
    capThickness: 5,
    useThicknessRatio: true,
    thicknessRatio: 0.5,
    insetOffset: 0,
    cornerTreatmentCap: "none",
    cornerSize: 3,
    gussetFaces: faces.slice(0, 2),
    gussetProfile: "triangular",
    d1: 40,
    d2: 40,
    d3: 15,
    d4: 15,
    gussetThickness: 6,
    thicknessSide: "both",
    location: "mid",
    locationOffset: 0,
  };
}

export function renderWeldmentPropertyManager(
  panel: HTMLElement,
  snap: Snapshot,
  draft: WeldmentDraft,
  catalog: StructuralProfileSpec[],
  units: UnitSystem,
  handlers: {
    update: (patch: Partial<WeldmentDraft>, keepForm?: boolean) => void;
    commit: () => void;
    cancel: () => void;
  },
) {
  const uLbl = unitLabel(units);
  const toU = (mm: number) => Number((mm/fromUserUnit(1,units)).toPrecision(12));
  const fromU = (v: number) => fromUserUnit(v, units);

  const titles: Record<WeldmentCommandKind, string> = {
    structuralMember: draft.editId ? "编辑结构构件" : "结构构件",
    weldmentTrim: draft.editId ? "编辑剪裁/延伸" : "剪裁/延伸",
    endCap: draft.editId ? "编辑顶端盖" : "顶端盖",
    gusset: draft.editId ? "编辑角撑板" : "角撑板",
    weldBead: draft.editId ? "编辑角焊缝" : "角焊缝",
    cutList: "焊件切割清单",
  };

  // Profile catalog cascading lists
  const standards = catalog.length > 0
    ? Array.from(new Set(catalog.map((p) => p.standard)))
    : ["ISO", "GB", "ANSI"];
  const typesForStd = catalog.length > 0
    ? Array.from(new Map(catalog.filter((p) => p.standard === draft.standard).map((p) => [p.type, p.typeZh])).entries())
    : FALLBACK_PROFILE_TYPES.map((t) => [t.type, t.typeZh] as [string, string]);
  const sizesForType = catalog.length > 0
    ? catalog.filter((p) => p.standard === draft.standard && p.type === draft.profileType)
    : (FALLBACK_PROFILE_TYPES.find((t) => t.type === draft.profileType)?.sizes ?? ["40×40×3"]).map((sz) => ({
        standard: draft.standard,
        type: draft.profileType,
        typeZh: "",
        size: sz,
        label: `${draft.standard} ${sz}`,
        width: 40,
        height: 40,
        thickness: 3,
        hollow: true,
        crossSectionArea: 0,
        linearMassSteelKg: 0,
      }));
  const activeSpec = sizesForType.find((p) => p.size === draft.profileSize) ?? sizesForType[0];

  const allSketches: Array<{ id: string; label: string }> = [
    ...(snap.sketches3d ?? []).map((s) => ({ id: s.id, label: `[3D] ${s.name}` })),
    ...(snap.sketches ?? []).map((s) => ({ id: s.id, label: `[2D] ${s.name}` })),
  ];
  const members = snap.weldment?.members ?? [];
  const structMembers = members.filter((m) => m.kind === "structural_member");

  const pair = draft.kind === "weldBead" || draft.kind === "gusset";
  const faceMenu = pair ? planarOptions(snap, draft.gussetFaces) : new Map<never, never>();
  const supports = !pair ? "" : `
    <div class="pm-group">
      <div class="pm-group-title">支撑面 (${draft.gussetFaces.length}/2)</div>
      <div class="pm-hint">依次单击相邻的两个平面，或从列表选择。选择空项可移除。</div>
      ${[0,1].map(i => `<label class="pm-row"><span>面 ${i+1}</span>
        <select id="wm-support-${i}" ${i>draft.gussetFaces.length?"disabled":""}>
          <option value="">选择平面…</option>
          ${Array.from(faceMenu.entries()).map(([id,f]) => `<option value="${escapeHTML(id)}"
            ${draft.gussetFaces[i]?.topoId === id ? "selected" : ""}
            ${draft.gussetFaces[1-i]?.topoId === id ? "disabled" : ""}>${escapeHTML(f.label)}</option>`).join("")}
        </select></label>`).join("")}
    </div>`;

  let bodyHTML = "";

  if (draft.kind === "structuralMember") {
    bodyHTML = `
      <div class="pm-group">
        <div class="pm-group-title">选择型材</div>
        <label class="pm-row"><span>标准</span>
          <select id="wm-std">${standards.map((s) => `<option value="${escapeHTML(s)}" ${s === draft.standard ? "selected" : ""}>${escapeHTML(s)}</option>`).join("")}</select>
        </label>
        <label class="pm-row"><span>类型</span>
          <select id="wm-type">${typesForStd.map(([t, zh]) => `<option value="${escapeHTML(t)}" ${t === draft.profileType ? "selected" : ""}>${escapeHTML(zh || t)}</option>`).join("")}</select>
        </label>
        <label class="pm-row"><span>大小</span>
          <select id="wm-size">${sizesForType.map((p) => `<option value="${escapeHTML(p.size)}" ${p.size === (activeSpec?.size ?? draft.profileSize) ? "selected" : ""}>${escapeHTML(p.size)}</option>`).join("")}</select>
        </label>
        ${activeSpec && activeSpec.crossSectionArea > 0 ? `<div class="pm-hint">截面积 ${activeSpec.crossSectionArea.toFixed(1)} mm² · 理论线重 ${activeSpec.linearMassSteelKg.toFixed(2)} kg/m</div>` : ""}
      </div>
      <div class="pm-group">
        <div class="pm-group-title">组（路径草图）</div>
        <label class="pm-row"><span>2D/3D 草图</span>
          <select id="wm-sketch">
            ${allSketches.length === 0 ? `<option value="">（请先创建 2D 或 3D 草图）</option>` : allSketches.map((s) => `<option value="${escapeHTML(s.id)}" ${s.id === draft.sketchId ? "selected" : ""}>${escapeHTML(s.label)}</option>`).join("")}
          </select>
        </label>
        <label class="pm-row"><span>边角处理</span>
          <select id="wm-corner">
            <option value="end_miter" ${draft.cornerTreatment === "end_miter" ? "selected" : ""}>端面斜接 (45°/角平分)</option>
            <option value="end_butt1" ${draft.cornerTreatment === "end_butt1" ? "selected" : ""}>端面对接 1</option>
            <option value="end_butt2" ${draft.cornerTreatment === "end_butt2" ? "selected" : ""}>端面对接 2</option>
            <option value="none" ${draft.cornerTreatment === "none" ? "selected" : ""}>无边角处理</option>
          </select>
        </label>
        <label class="pm-row"><span>焊缝间隙 (${uLbl})</span><input id="wm-gap" type="number" step="0.5" min="0" value="${toU(draft.weldGap)}"/></label>
      </div>
      <div class="pm-group">
        <div class="pm-group-title">轮廓方位</div>
        <label class="pm-row"><span>旋转角度 (°)</span><input id="wm-rot" type="number" step="15" value="${draft.rotationDeg}"/></label>
        <label class="pm-row"><span>偏移 X (${uLbl})</span><input id="wm-locate-x" type="number" value="${toU(draft.locateOffsetX)}"/></label>
        <label class="pm-row"><span>偏移 Y (${uLbl})</span><input id="wm-locate-y" type="number" value="${toU(draft.locateOffsetY)}"/></label>
        <label class="pm-check"><input id="wm-mirror" type="checkbox" ${draft.mirrorProfile ? "checked" : ""}/> 镜像轮廓</label>
        ${draft.mirrorProfile ? `
          <label class="pm-row"><span>镜像轴</span>
            <select id="wm-mirror-axis">
              <option value="horizontal" ${draft.mirrorAxis === "horizontal" ? "selected" : ""}>水平轮廓轴</option>
              <option value="vertical" ${draft.mirrorAxis === "vertical" ? "selected" : ""}>竖直轮廓轴</option>
            </select>
          </label>
        ` : ""}
      </div>
    `;
  } else if (draft.kind === "weldmentTrim") {
    const refPlanes = [...standardPlanes(), ...(snap.refPlanes ?? []).map((rp) => rp.id)];
    const planeLabel = (id: string) => {
      if (id === "Front") return "前视基准面";
      if (id === "Top") return "上视基准面";
      if (id === "Right" || id === "Left") return planeName(id);
      return snap.refPlanes?.find((rp) => rp.id === id)?.name ?? id;
    };
    bodyHTML = `
      <div class="pm-group">
        <div class="pm-group-title">边角类型</div>
        <label class="pm-row"><span>剪裁方式</span>
          <select id="wm-trim-type">
            <option value="end_trim" ${draft.trimType === "end_trim" ? "selected" : ""}>端点剪裁</option>
            <option value="end_miter" ${draft.trimType === "end_miter" ? "selected" : ""}>端面斜接</option>
            <option value="end_butt1" ${draft.trimType === "end_butt1" ? "selected" : ""}>端面对接 1</option>
            <option value="end_butt2" ${draft.trimType === "end_butt2" ? "selected" : ""}>端面对接 2</option>
          </select>
        </label>
        <label class="pm-check"><input id="wm-allow-ext" type="checkbox" ${draft.allowExtension ? "checked" : ""}/> 允许延伸</label>
        <label class="pm-row"><span>焊缝间隙 (${uLbl})</span><input id="wm-gap" type="number" step="0.5" min="0" value="${toU(draft.weldGap)}"/></label>
      </div>
      <div class="pm-group">
        <div class="pm-group-title">要剪裁的实体 (${draft.targetBodyIds.length})</div>
        ${structMembers.length === 0 ? `<div class="pm-hint">请先创建结构构件</div>` : structMembers.map((m) => `
          <label class="pm-check">
            <input type="checkbox" class="wm-target-cb" value="${escapeHTML(m.id)}" ${draft.targetBodyIds.includes(m.id) ? "checked" : ""}/>
            ${escapeHTML(m.bodyId)} · ${escapeHTML(m.description)} (${m.cutLength.toFixed(1)}mm)
          </label>
        `).join("")}
      </div>
      <div class="pm-group">
        <div class="pm-group-title">剪裁边界</div>
        <label class="pm-row"><span>边界类型</span>
          <select id="wm-tool-kind">
            <option value="body" ${draft.toolKind === "body" ? "selected" : ""}>结构构件实体</option>
            <option value="plane" ${draft.toolKind === "plane" ? "selected" : ""}>基准面</option>
            <option value="face" ${draft.toolKind === "face" ? "selected" : ""}>已选实体面 (${draft.toolFaces.length})</option>
          </select>
        </label>
        ${draft.toolKind === "body" ? structMembers.map((m) => `
          <label class="pm-check">
            <input type="checkbox" class="wm-tool-cb" value="${escapeHTML(m.id)}" ${draft.toolBodyIds.includes(m.id) ? "checked" : ""}/>
            ${escapeHTML(m.bodyId)} · ${escapeHTML(m.description)}
          </label>
        `).join("") : ""}
        ${draft.toolKind === "plane" ? `
          <label class="pm-row"><span>基准面</span>
            <select id="wm-tool-plane">${refPlanes.map((p) => `<option value="${escapeHTML(p)}" ${p === draft.toolPlane ? "selected" : ""}>${escapeHTML(planeLabel(p))}</option>`).join("")}</select>
          </label>
        ` : ""}
        ${draft.toolKind === "face" ? `<div class="pm-hint">已在视口选择 ${draft.toolFaces.length} 个平面作为剪裁边界</div>` : ""}
      </div>
    `;
  } else if (draft.kind === "endCap") {
    bodyHTML = `
      <div class="pm-group">
        <div class="pm-group-title">管端面</div>
        <div class="pm-hint">${draft.capFaces.length > 0 ? `已选择 ${draft.capFaces.length} 个管端平面` : "可在视口点击管端面，或选择下方构件端面"}</div>
        ${draft.capFaces.length === 0 && structMembers.length > 0 ? `
          <label class="pm-row"><span>目标构件</span>
            <select id="wm-cap-body">${structMembers.map((m) => `<option value="${m.bodyIndex}" ${m.bodyIndex === draft.capBodyIdx ? "selected" : ""}>${escapeHTML(m.bodyId)} · ${escapeHTML(m.description)}</option>`).join("")}</select>
          </label>
          <label class="pm-row"><span>封盖端</span>
            <select id="wm-cap-end">
              <option value="end" ${draft.capEnd === "end" ? "selected" : ""}>终点端面</option>
              <option value="start" ${draft.capEnd === "start" ? "selected" : ""}>起点端面</option>
              <option value="both" ${draft.capEnd === "both" ? "selected" : ""}>两端封盖</option>
            </select>
          </label>
        ` : ""}
      </div>
      <div class="pm-group">
        <div class="pm-group-title">参数</div>
        <label class="pm-row"><span>厚度方向</span>
          <select id="wm-cap-dir">
            <option value="outward" ${draft.capDirection === "outward" ? "selected" : ""}>向外 (Outward)</option>
            <option value="inward" ${draft.capDirection === "inward" ? "selected" : ""}>向内 (Inward)</option>
            <option value="internal" ${draft.capDirection === "internal" ? "selected" : ""}>内部 (Internal)</option>
          </select>
        </label>
        <label class="pm-row"><span>厚度 (${uLbl})</span><input id="wm-cap-thick" type="number" step="0.5" min="0.5" value="${toU(draft.capThickness)}"/></label>
        <label class="pm-check"><input id="wm-cap-use-ratio" type="checkbox" ${draft.useThicknessRatio ? "checked" : ""}/> 使用厚度比例偏置</label>
        ${draft.useThicknessRatio
          ? `<label class="pm-row"><span>厚度比例 (0–1)</span><input id="wm-cap-ratio" type="number" step="0.1" min="0" max="1" value="${draft.thicknessRatio}"/></label>`
          : `<label class="pm-row"><span>向内偏置 (${uLbl})</span><input id="wm-cap-inset" type="number" step="0.5" min="0" value="${toU(draft.insetOffset)}"/></label>`
        }
      </div>
      <div class="pm-group">
        <div class="pm-group-title">边角处理</div>
        <label class="pm-row"><span>边角类型</span>
          <select id="wm-cap-corner">
            <option value="none" ${draft.cornerTreatmentCap === "none" ? "selected" : ""}>无</option>
            <option value="chamfer" ${draft.cornerTreatmentCap === "chamfer" ? "selected" : ""}>倒角</option>
            <option value="fillet" ${draft.cornerTreatmentCap === "fillet" ? "selected" : ""}>圆角</option>
          </select>
        </label>
        ${draft.cornerTreatmentCap !== "none"
          ? `<label class="pm-row"><span>尺寸 (${uLbl})</span><input id="wm-cap-csize" type="number" step="0.5" min="0.2" value="${toU(draft.cornerSize)}"/></label>`
          : ""
        }
      </div>
    `;
  } else if (draft.kind === "weldBead") {
    bodyHTML = `${supports}
      <div class="pm-group">
        <div class="pm-group-title">角焊缝截面</div>
        <label class="pm-row"><span>尺寸方式</span>
          <select id="wm-mode">
            <option value="equal" ${draft.weldMode==="equal"?"selected":""}>等焊脚</option>
            <option value="unequal" ${draft.weldMode==="unequal"?"selected":""}>不等焊脚</option>
            <option value="throat" ${draft.weldMode==="throat"?"selected":""}>等脚喉厚</option>
          </select>
        </label>
        ${draft.weldMode==="throat"?
          `<label class="pm-row"><span>喉厚 a (${uLbl})</span><input id="wm-throat" type="number" min="0.01" value="${toU(draft.weldThroat)}"/></label>`:
          `<label class="pm-row"><span>${draft.weldMode==="unequal"?"面 1 焊脚":"焊脚"} (${uLbl})</span><input id="wm-leg" type="number" min="0.01" value="${toU(draft.weldLeg)}"/></label>`}
        ${draft.weldMode==="unequal"?
          `<label class="pm-row"><span>面 2 焊脚 (${uLbl})</span><input id="wm-leg2" type="number" min="0.01" value="${toU(draft.weldLeg2)}"/></label>
           <button class="relbtn" id="wm-swap" type="button">交换焊脚</button>`:""}
        <div class="pm-hint" id="wm-section" role="status"></div>
      </div>
      <div class="pm-group">
        <div class="pm-group-title">焊缝范围</div>
        <label class="pm-row"><span>起始偏移 (${uLbl})</span><input id="wm-offset" type="number" min="0" value="${toU(draft.weldOffset)}"/></label>
        <label class="pm-row"><span>末端偏移 (${uLbl})</span><input id="wm-end-offset" type="number" min="0" value="${toU(draft.weldEndOffset)}"/></label>
        <label class="pm-check"><input id="wm-reverse" type="checkbox" ${draft.reverse?"checked":""}/> 反向焊接</label>
      </div>
      <div class="pm-group">
        <div class="pm-group-title">焊段分布</div>
        <label class="pm-row"><span>焊段长度 (${uLbl})</span><input id="wm-length" type="number" min="0" value="${toU(draft.weldLength)}"/></label>
        <label class="pm-row"><span>节距 (${uLbl})</span><input id="wm-pitch" type="number" min="0" value="${toU(draft.weldPitch)}"/></label>
        <div class="pm-hint">长度为 0 时焊至末端偏移处。节距为 0 时只焊一段。断续焊仅保留完整焊段，节距须大于焊段长度。</div>
      </div>`;
  } else if (draft.kind === "gusset") {
    bodyHTML = `${supports}
      <div class="pm-group">
        <div class="pm-group-title">轮廓</div>
        <label class="pm-row"><span>轮廓类型</span>
          <select id="wm-gus-prof">
            <option value="triangular" ${draft.gussetProfile === "triangular" ? "selected" : ""}>三角形轮廓</option>
            <option value="polygonal" ${draft.gussetProfile === "polygonal" ? "selected" : ""}>多边形轮廓</option>
          </select>
        </label>
        <label class="pm-row"><span>d1 (${uLbl})</span><input id="wm-gus-d1" type="number" step="5" min="2" value="${toU(draft.d1)}"/></label>
        <label class="pm-row"><span>d2 (${uLbl})</span><input id="wm-gus-d2" type="number" step="5" min="2" value="${toU(draft.d2)}"/></label>
        ${draft.gussetProfile === "polygonal" ? `
          <label class="pm-row"><span>d3 (${uLbl})</span><input id="wm-gus-d3" type="number" step="2" min="1" value="${toU(draft.d3)}"/></label>
          <label class="pm-row"><span>d4 (${uLbl})</span><input id="wm-gus-d4" type="number" step="2" min="1" value="${toU(draft.d4)}"/></label>
        ` : ""}
        <label class="pm-row"><span>厚度 (${uLbl})</span><input id="wm-gus-thick" type="number" step="1" min="0.5" value="${toU(draft.gussetThickness)}"/></label>
        <label class="pm-row"><span>厚度方向</span>
          <select id="wm-gus-tside">
            <option value="both" ${draft.thicknessSide === "both" ? "selected" : ""}>两侧对称</option>
            <option value="inner" ${draft.thicknessSide === "inner" ? "selected" : ""}>内侧</option>
            <option value="outer" ${draft.thicknessSide === "outer" ? "selected" : ""}>外侧</option>
          </select>
        </label>
      </div>
      <div class="pm-group">
        <div class="pm-group-title">位置</div>
        <label class="pm-row"><span>放置点</span>
          <select id="wm-gus-loc">
            <option value="start" ${draft.location === "start" ? "selected" : ""}>起点</option>
            <option value="mid" ${draft.location === "mid" ? "selected" : ""}>中点</option>
            <option value="end" ${draft.location === "end" ? "selected" : ""}>终点</option>
          </select>
        </label>
        <label class="pm-row"><span>偏移 (${uLbl})</span><input id="wm-gus-off" type="number" step="2" value="${toU(draft.locationOffset)}"/></label>
      </div>
    `;
  } else {
    // Cut List viewer
    const cl = snap.weldment?.cutList;
    const items = cl?.items ?? [];
    bodyHTML = `
      <div class="pm-group">
        <div class="pm-group-title">汇总 (${items.length} 项 / ${cl?.totalBodies ?? 0} 个实体)</div>
        <div class="pm-hint">型材 ${(cl?.totalLengthMm ?? 0).toFixed(1)} mm · 焊长 ${(cl?.weldLengthMm ?? 0).toFixed(1)} mm · 总质量 ${(cl?.totalMassKg ?? 0).toFixed(2)} kg</div>
      </div>
      <div class="pm-group">
        <div class="pm-group-title">切割清单明细</div>
        ${items.length === 0 ? `<div class="pm-hint">当前零件暂无焊件切割清单项</div>` : `
          <div style="overflow-x:auto;">
            <table style="width:100%;border-collapse:collapse;font-size:11px;">
              <thead>
                <tr style="background:#e8eef5;text-align:left;">
                  <th style="padding:3px 4px;border:1px solid #cbd5e1;">#</th>
                  <th style="padding:3px 4px;border:1px solid #cbd5e1;">数量</th>
                  <th style="padding:3px 4px;border:1px solid #cbd5e1;">说明</th>
                  <th style="padding:3px 4px;border:1px solid #cbd5e1;">长度</th>
                  <th style="padding:3px 4px;border:1px solid #cbd5e1;">角度</th>
                  <th style="padding:3px 4px;border:1px solid #cbd5e1;">质量</th>
                </tr>
              </thead>
              <tbody>
                ${items.map((it) => `
                  <tr>
                    <td style="padding:3px 4px;border:1px solid #e2e8f0;">${it.itemNo}</td>
                    <td style="padding:3px 4px;border:1px solid #e2e8f0;">${it.quantity}</td>
                    <td style="padding:3px 4px;border:1px solid #e2e8f0;">${escapeHTML(it.description)}</td>
                    <td style="padding:3px 4px;border:1px solid #e2e8f0;">${it.lengthMm.toFixed(1)}</td>
                    <td style="padding:3px 4px;border:1px solid #e2e8f0;">${it.angle1Deg || it.angle2Deg ? `${it.angle1Deg}°/${it.angle2Deg}°` : "-"}</td>
                    <td style="padding:3px 4px;border:1px solid #e2e8f0;">${it.totalMassKg.toFixed(2)}kg</td>
                  </tr>
                `).join("")}
              </tbody>
            </table>
          </div>
        `}
      </div>
    `;
  }

  panel.innerHTML = `
    <div class="property wm-panel">
      <div class="pm-head">
        <div class="pm-title-row">
          <strong>${escapeHTML(titles[draft.kind])}</strong>
          <div class="pm-actions">
            ${draft.kind !== "cutList" ? `<button type="button" class="iconbtn ok" id="wm-ok" title="确定">✓</button>` : ""}
            <button type="button" class="iconbtn cancel" id="wm-cancel" title="关闭">✕</button>
          </div>
        </div>
        ${draft.kind !== "cutList" ? `<label class="pm-check"><input id="wm-preview" type="checkbox" ${draft.previewVisible?"checked":""}/> 显示预览</label>` : ""}
        <div id="pm-error" class="pm-error" role="alert" hidden></div>
      </div>
      <div class="pm-body">${bodyHTML}</div>
    </div>
  `;

  panel.querySelector("#wm-ok")?.addEventListener("click", handlers.commit);
  panel.querySelector("#wm-cancel")?.addEventListener("click", handlers.cancel);

  panel.querySelector<HTMLInputElement>("#wm-preview")?.addEventListener("change", (e) => {
    handlers.update({previewVisible: (e.target as HTMLInputElement).checked}, true);
  });
  panel.querySelector<HTMLInputElement>("#wm-reverse")?.addEventListener("change", (e) => {
    handlers.update({reverse: (e.target as HTMLInputElement).checked}, true);
  });
  for (const i of [0, 1]) {
    const sel = panel.querySelector<HTMLSelectElement>("#wm-support-"+i);
    sel?.addEventListener("change", () => {
      const list = draft.gussetFaces.slice();
      const face = faceMenu.get(sel.value);
      if (face) list[i] = face.ref;
      else list.splice(i,1);
      handlers.update({gussetFaces:list});
    });
  }
  panel.querySelector<HTMLSelectElement>("#wm-mode")?.addEventListener("change",e=>{
    handlers.update({weldMode:(e.target as HTMLSelectElement).value as WeldmentDraft["weldMode"]});
  });
  panel.querySelector("#wm-swap")?.addEventListener("click",()=>{
    // Numeric edits keep this form mounted, so read the live fields.
    const first=panel.querySelector<HTMLInputElement>("#wm-leg")!;
    const second=panel.querySelector<HTMLInputElement>("#wm-leg2")!;
    if(first.reportValidity()&&second.reportValidity())
      handlers.update({weldLeg:fromU(second.valueAsNumber),weldLeg2:fromU(first.valueAsNumber)});
  });
  const numeric:Record<string,keyof WeldmentDraft> = {
    "gap":"weldGap", "rot":"rotationDeg", "locate-x":"locateOffsetX", "locate-y":"locateOffsetY",
    "cap-thick":"capThickness", "cap-ratio":"thicknessRatio", "cap-inset":"insetOffset", "cap-csize":"cornerSize",
    "gus-d1":"d1", "gus-d2":"d2", "gus-d3":"d3", "gus-d4":"d4", "gus-thick":"gussetThickness", "gus-off":"locationOffset",
    "leg":"weldLeg", "leg2":"weldLeg2", "throat":"weldThroat", "end-offset":"weldEndOffset", "length":"weldLength", "pitch":"weldPitch", "offset":"weldOffset",
  };
  panel.querySelectorAll<HTMLInputElement>('input[type="number"]').forEach(el => {
    const key = numeric[el.id.slice(3)];
    if (!key) return;
    const isLength = key !== "rotationDeg" && key !== "thicknessRatio";
    if (isLength && el.min) el.min = String(toU(Number(el.min)));
    el.required = true;
    el.step = "any";
    el.addEventListener("input", () => {
      const value = el.valueAsNumber;
      handlers.update(el.validity.valid ? { [key]:isLength ? fromU(value) : value } : {}, true);
    });
  });

  // Structural Member bindings
  panel.querySelector<HTMLSelectElement>("#wm-std")?.addEventListener("change", (e) => {
    const standard = (e.target as HTMLSelectElement).value;
    const forStd = catalog.filter((p) => p.standard === standard);
    const nextType = forStd.some((p) => p.type === draft.profileType)
      ? draft.profileType
      : (forStd[0]?.type ?? draft.profileType);
    const nextSize = forStd.find((p) => p.type === nextType)?.size
      ?? (FALLBACK_PROFILE_TYPES.find((t) => t.type === nextType)?.sizes[0] ?? draft.profileSize);
    handlers.update({ standard, profileType: nextType, profileSize: nextSize });
  });
  panel.querySelector<HTMLSelectElement>("#wm-type")?.addEventListener("change", (e) => {
    const profileType = (e.target as HTMLSelectElement).value;
    const firstSz = (catalog.find((p) => p.standard === draft.standard && p.type === profileType)?.size)
      ?? (FALLBACK_PROFILE_TYPES.find((t) => t.type === profileType)?.sizes[0] ?? "");
    handlers.update({ profileType, profileSize: firstSz });
  });
  panel.querySelector<HTMLSelectElement>("#wm-size")?.addEventListener("change", (e) => {
    handlers.update({ profileSize: (e.target as HTMLSelectElement).value });
  });
  panel.querySelector<HTMLSelectElement>("#wm-sketch")?.addEventListener("change", (e) => {
    handlers.update({ sketchId: (e.target as HTMLSelectElement).value });
  });
  panel.querySelector<HTMLSelectElement>("#wm-corner")?.addEventListener("change", (e) => {
    handlers.update({ cornerTreatment: (e.target as HTMLSelectElement).value as WeldmentDraft["cornerTreatment"] });
  });
  panel.querySelector<HTMLInputElement>("#wm-mirror")?.addEventListener("change", (e) => {
    handlers.update({ mirrorProfile: (e.target as HTMLInputElement).checked });
  });
  panel.querySelector<HTMLSelectElement>("#wm-mirror-axis")?.addEventListener("change", (e) => {
    handlers.update({ mirrorAxis: (e.target as HTMLSelectElement).value as "horizontal" | "vertical" });
  });

  // Trim / Extend bindings
  panel.querySelector<HTMLSelectElement>("#wm-trim-type")?.addEventListener("change", (e) => {
    handlers.update({ trimType: (e.target as HTMLSelectElement).value as WeldmentDraft["trimType"] });
  });
  panel.querySelector<HTMLInputElement>("#wm-allow-ext")?.addEventListener("change", (e) => {
    handlers.update({ allowExtension: (e.target as HTMLInputElement).checked });
  });
  panel.querySelector<HTMLSelectElement>("#wm-tool-kind")?.addEventListener("change", (e) => {
    handlers.update({ toolKind: (e.target as HTMLSelectElement).value as WeldmentDraft["toolKind"] });
  });
  panel.querySelector<HTMLSelectElement>("#wm-tool-plane")?.addEventListener("change", (e) => {
    handlers.update({ toolPlane: (e.target as HTMLSelectElement).value });
  });
  panel.querySelectorAll<HTMLInputElement>(".wm-target-cb").forEach((cb) => {
    cb.addEventListener("change", () => {
      const checked = Array.from(panel.querySelectorAll<HTMLInputElement>(".wm-target-cb:checked")).map((c) => c.value);
      handlers.update({ targetBodyIds: checked });
    });
  });
  panel.querySelectorAll<HTMLInputElement>(".wm-tool-cb").forEach((cb) => {
    cb.addEventListener("change", () => {
      const checked = Array.from(panel.querySelectorAll<HTMLInputElement>(".wm-tool-cb:checked")).map((c) => c.value);
      handlers.update({ toolBodyIds: checked });
    });
  });

  // End Cap bindings
  panel.querySelector<HTMLSelectElement>("#wm-cap-body")?.addEventListener("change", (e) => {
    handlers.update({ capBodyIdx: parseInt((e.target as HTMLSelectElement).value, 10) || 0 });
  });
  panel.querySelector<HTMLSelectElement>("#wm-cap-end")?.addEventListener("change", (e) => {
    handlers.update({ capEnd: (e.target as HTMLSelectElement).value as WeldmentDraft["capEnd"] });
  });
  panel.querySelector<HTMLSelectElement>("#wm-cap-dir")?.addEventListener("change", (e) => {
    handlers.update({ capDirection: (e.target as HTMLSelectElement).value as WeldmentDraft["capDirection"] });
  });
  panel.querySelector<HTMLInputElement>("#wm-cap-use-ratio")?.addEventListener("change", (e) => {
    handlers.update({ useThicknessRatio: (e.target as HTMLInputElement).checked });
  });
  panel.querySelector<HTMLSelectElement>("#wm-cap-corner")?.addEventListener("change", (e) => {
    handlers.update({ cornerTreatmentCap: (e.target as HTMLSelectElement).value as WeldmentDraft["cornerTreatmentCap"] });
  });

  // Gusset bindings
  panel.querySelector<HTMLSelectElement>("#wm-gus-prof")?.addEventListener("change", (e) => {
    handlers.update({ gussetProfile: (e.target as HTMLSelectElement).value as WeldmentDraft["gussetProfile"] });
  });
  panel.querySelector<HTMLSelectElement>("#wm-gus-tside")?.addEventListener("change", (e) => {
    handlers.update({ thicknessSide: (e.target as HTMLSelectElement).value as WeldmentDraft["thicknessSide"] });
  });
  panel.querySelector<HTMLSelectElement>("#wm-gus-loc")?.addEventListener("change", (e) => {
    handlers.update({ location: (e.target as HTMLSelectElement).value as WeldmentDraft["location"] });
  });
}

// ---- 2D Drawing Canvas SVG Renderer for DrawingCutListTable ----------------

export function buildCutListTableSVGGroup(
  ct: DrawingCutListTable,
  fy: (y: number) => number,
  sel: boolean,
  transform?: string,
): SVGGElement {
  const NS = "http://www.w3.org/2000/svg";
  const el = <K extends keyof SVGElementTagNameMap>(tag: K, attrs: Record<string, string | number>, text?: string) => {
    const node = document.createElementNS(NS, tag);
    for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, String(v));
    if (text !== undefined) node.textContent = text;
    return node;
  };
  const gAttrs: Record<string, string | number> = { "data-kind": "cutListTable", "data-id": ct.id, cursor: "move" };
  if (transform) gAttrs.transform = transform;
  const g = el("g", gAttrs);
  const stroke = sel ? "#2563eb" : "#111111";
  const colW = [14, 14, 58, 22, 18, 18, 22];
  const headers = ["项目号", "数量", "说明", "长度(mm)", "角度1", "角度2", "质量(kg)"];
  const totalW = colW.reduce((a, b) => a + b, 0);
  const rowH = 6.5;
  const rows = ct.rows ?? [];
  const nRows = rows.length + (ct.showHeader ? 1 : 0);
  const topY = fy(ct.pos.y);
  const leftX = ct.pos.x;

  g.appendChild(el("rect", {
    x: leftX, y: topY, width: totalW, height: nRows * rowH,
    fill: sel ? "#f2f8ff" : "#ffffff", stroke, "stroke-width": sel ? 0.65 : 0.45,
  }));
  let curRow = 0;
  if (ct.showHeader) {
    let cx = leftX;
    for (let i = 0; i < headers.length; i++) {
      g.appendChild(el("text", {
        x: cx + colW[i]! * 0.5, y: topY + rowH * 0.7,
        fill: stroke, "font-size": 2.7, "font-weight": "bold", "text-anchor": "middle",
      }, headers[i]!));
      cx += colW[i]!;
    }
    curRow++;
    g.appendChild(el("line", {
      x1: leftX, y1: topY + curRow * rowH, x2: leftX + totalW, y2: topY + curRow * rowH,
      stroke, "stroke-width": 0.4,
    }));
  }
  for (const row of rows) {
    const a1 = row.angle1Deg || row.angle2Deg ? `${row.angle1Deg.toFixed(1)}°` : "-";
    const a2 = row.angle1Deg || row.angle2Deg ? `${row.angle2Deg.toFixed(1)}°` : "-";
    const vals = [
      String(row.itemNo),
      String(row.quantity),
      row.description,
      row.lengthMm.toFixed(1),
      a1,
      a2,
      row.massKg.toFixed(2),
    ];
    let cx = leftX;
    for (let i = 0; i < vals.length; i++) {
      g.appendChild(el("text", {
        x: cx + colW[i]! * 0.5, y: topY + curRow * rowH + rowH * 0.7,
        fill: stroke, "font-size": 2.4, "text-anchor": "middle",
      }, vals[i]!));
      cx += colW[i]!;
    }
    curRow++;
    if (curRow < nRows) {
      g.appendChild(el("line", {
        x1: leftX, y1: topY + curRow * rowH, x2: leftX + totalW, y2: topY + curRow * rowH,
        stroke, "stroke-width": 0.25,
      }));
    }
  }
  let cx = leftX;
  for (let i = 0; i + 1 < colW.length; i++) {
    cx += colW[i]!;
    g.appendChild(el("line", {
      x1: cx, y1: topY, x2: cx, y2: topY + nRows * rowH,
      stroke, "stroke-width": 0.25,
    }));
  }
  return g;
}
