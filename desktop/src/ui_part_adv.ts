import { isStandardPlane, sideLabel, sidePlane, type StandardPlaneID } from "./standard_planes";
import type {
  Curve3DInput,
  DraftAnalysisResult,
  FeatureInput,
  MaterialSpec,
  Snapshot,
  Vec3,
} from "./mygo";
import { fromUserUnit, toUserUnit, type UnitSystem } from "./ui_values";
import type { FeatureDraft } from "./ui";

// W2-B: Exclusive UI module for Advanced Part Features, 3D Curves,
// Direct Body Editing, Material Library, and Surface/Draft Evaluation.

export interface PartAdvDraftFields {
  replacePlane?: string;
  pathCurveId?: string;
  filletType?: string;
  radiusStart?: number;
  radiusMid?: number;
  radiusEnd?: number;
  radiusStations?: number[];
  faceThickness?: Record<string, number>;
  endScale?: number;
  loftContinuity?: string;
  nonUniformScale?: boolean;
  scaleX?: number;
  scaleY?: number;
  scaleZ?: number;
  threadOp?: string;
  threadStandard?: string;
  threadSize?: string;
  threadPitch?: number;
  threadStarts?: number;
  threadPhase?: number;
  threadStartOffset?: number;
  threadLeftHand?: boolean;
  elliptical?: boolean;
  continuousDome?: boolean;
  wrapType?: string;
  inputBodyCount?: number;
  bodyIndices?: number[];
  consumeBodies?: number[];
  consumeCut?: boolean;
  copy?: boolean;
  delta?: Vec3;
  rotOrigin?: Vec3;
  rotX?: number;
  rotY?: number;
  rotZ?: number;
  keepBodies?: boolean;
  equalSpacing?: boolean;
  tangentAlign?: boolean;
  patternOrigin?: Vec3;
}

export type EvalShadingMode = "none" | "zebra" | "curvature";

export interface Curve3DDraft {
  kind: "helix" | "projected" | "composite";
  name: string;
  sketchId: string;
  secondSketchId: string;
  radius: number;
  helixMode: "pitchRev" | "heightPitch" | "heightRev" | "spiral";
  pitch: number;
  height: number;
  revolutions: number;
  startAngleDeg: number;
  ccw: boolean;
  reverse: boolean;
  taperAngleDeg: number;
  taperOutward: boolean;
  projMode: "sketchOnSketch" | "sketchOnFaces";
  curveIds: string[];
}

export function defaultCurve3DDraft(kind: "helix" | "projected" | "composite", snap: Snapshot): Curve3DDraft {
  const sk0 = snap.sketches[0]?.id ?? "";
  const sk1 = snap.sketches[1]?.id ?? "";
  return {
    kind,
    name: "",
    sketchId: sk0,
    secondSketchId: sk1,
    radius: 15,
    helixMode: "pitchRev",
    pitch: 5,
    height: 30,
    revolutions: 4,
    startAngleDeg: 0,
    ccw: true,
    reverse: false,
    taperAngleDeg: 0,
    taperOutward: false,
    projMode: sk1 ? "sketchOnSketch" : "sketchOnFaces",
    curveIds: (snap.curves3d ?? []).slice(0, 2).map((c) => c.id),
  };
}

// Resample the editor values when changing the count, retaining both end radii.
export function resizeRadiusStations(values: number[], count: number): number[] {
  return Array.from({length:count}, (_, i) => {
    const x = i * (values.length-1)/(count-1);
    const j = Math.floor(x);
    const a = values[j]!;
    return a + ((values[j+1] ?? a)-a)*(x-j);
  });
}

// The button groups only know standard datums. Keep the actual named
// references separately until the user explicitly replaces them.
export function editFeatureDatums(p: Pick<FeatureInput, "kind" | "axis" | "mirrorPlane">):
  Pick<FeatureDraft, "axis" | "mirrorPlane" | "refAxisId" | "refPlaneId"> {
  const {axis, kind, mirrorPlane} = p;
  const standardAxis = axis === "x" || axis === "y" || axis === "z";
  return {
    axis: standardAxis ? axis : kind === "revolve" ? "y" : "z",
    refAxisId: kind === "circularPattern" && !standardAxis ? axis || undefined : undefined,
    mirrorPlane: isStandardPlane(mirrorPlane) ? mirrorPlane : "Front",
    refPlaneId: (kind === "mirror" || kind === "splitBody") && !isStandardPlane(mirrorPlane)
      ? mirrorPlane || undefined : undefined,
  };
}

function usesAxisScale(d: PartAdvDraftFields): boolean {
  return d.nonUniformScale ?? !!(d.scaleX || d.scaleY || d.scaleZ);
}

export function scaleMode(d: FeatureDraft, uniform: boolean): Partial<FeatureDraft> {
  const factor = d.scaleFactor || d.scaleX || d.scaleY || d.scaleZ || 1;
  return uniform
    ? {nonUniformScale:false, scaleFactor:factor, scaleX:0, scaleY:0, scaleZ:0}
    : {nonUniformScale:true, scaleX:factor, scaleY:factor, scaleZ:factor};
}

export function applyPartAdvDraftToInput(d: FeatureDraft & PartAdvDraftFields, out: FeatureInput): FeatureInput {
  const origin = d.kind === "sketchPattern" ? d.patternOrigin : undefined;
  if (origin && ![origin.x, origin.y, origin.z].every(Number.isFinite)) {
    throw new Error("请输入有效的阵列定位点坐标");
  }
  const axisScale = d.kind === "scale" && usesAxisScale(d);
  const variable = d.kind === "fillet" && d.filletType === "variable";
  const stations = variable && d.radiusStations?.length ? d.radiusStations : undefined;
  const legacy = variable && !stations;
  return {
    ...out,
    pathCurveId: d.pathCurveId,
    filletType: d.filletType,
    radiusStart: legacy ? d.radiusStart : undefined,
    radiusMid: legacy ? d.radiusMid : undefined,
    radiusEnd: legacy ? d.radiusEnd : undefined,
    radiusStations: stations,
    tangentProp: variable ? false : out.tangentProp,
    faceThickness: d.kind === "shell" ? d.faceThickness : undefined,
    endScale: d.kind === "sweep" && d.endScale !== 1 ? d.endScale : undefined,
    loftContinuity: (d.kind === "loft" || d.kind === "boundary") && !d.ruled && !d.blendEnds?.length &&
      (d.loftContinuity === "natural" || (!d.guideSketchIds?.length && (d.profileSketchIds?.length || 2) === 2)) ? d.loftContinuity : undefined,
    blendEnds: d.kind === "loft" || d.kind === "boundary" ? d.blendEnds : undefined,
    axis: d.kind === "circularPattern" ? d.refAxisId || d.axis : out.axis,
    mirrorPlane: d.kind === "mirror" || d.kind === "splitBody" ? d.refPlaneId || d.mirrorPlane : out.mirrorPlane,
    scaleX: axisScale ? d.scaleX : undefined,
    scaleY: axisScale ? d.scaleY : undefined,
    scaleZ: axisScale ? d.scaleZ : undefined,
    threadOp: d.threadOp,
    threadStandard: d.threadStandard,
    threadSize: d.threadSize,
    threadPitch: d.threadPitch,
    threadStarts: d.threadStarts,
    threadPhase: d.threadPhase,
    threadStartOffset: d.threadStartOffset,
    threadLeftHand: d.threadLeftHand,
    elliptical: d.elliptical,
    continuousDome: d.continuousDome,
    wrapType: d.wrapType,
    bodyIndices: d.bodyIndices,
    consumeBodies: d.consumeBodies,
    consumeCut: d.consumeCut,
    copy: d.copy,
    delta: d.delta,
    rotOrigin: d.rotOrigin,
    rotX: d.rotX,
    rotY: d.rotY,
    rotZ: d.rotZ,
    keepBodies: d.keepBodies,
    equalSpacing: d.equalSpacing,
    tangentAlign: d.tangentAlign,
    patternOrigin: origin && { ...origin },
  };
}

export const PART_ADV_ICONS: Record<string, string> = {
  sweepCut: `<path d="M4 17c4-8 10-8 16-10" stroke="#c84b31" stroke-width="2" fill="none"/><ellipse cx="5" cy="17" rx="2.5" ry="3.5" fill="#f2d3c9" stroke="#c84b31" stroke-width="1.2"/>`,
  loftCut: `<ellipse cx="6" cy="17" rx="3" ry="2" fill="#f2d3c9" stroke="#c84b31" stroke-width="1.2"/><ellipse cx="18" cy="7" rx="4" ry="2.2" fill="#f2d3c9" stroke="#c84b31" stroke-width="1.2"/><path d="M3 17L14 7M9 17L22 7" stroke="#c84b31" stroke-width="1.3"/>`,
  boundary: `<path d="M4 16c4-9 12-9 16-4v5c-4-4-12-4-16 3z" fill="#b7d2eb" stroke="#2c5b8c" stroke-width="1.3"/><path d="M8 12v5M14 10v5" stroke="#2c5b8c" stroke-width="1" stroke-dasharray="2 1"/>`,
  curveHelix: `<path d="M6 19c0-2 12-2 12-4s-12-2-12-4 12-2 12-4-12-2-12-4" fill="none" stroke="#0b6bcb" stroke-width="1.8" stroke-linecap="round"/>`,
  curveProj: `<path d="M4 16c4-8 10-8 16-10" fill="none" stroke="#0b6bcb" stroke-width="1.8"/><path d="M4 19h16" stroke="#7d8f9e" stroke-width="1.2" stroke-dasharray="2 2"/>`,
  curveComp: `<path d="M4 17l6-5 5 2 5-8" fill="none" stroke="#0b6bcb" stroke-width="1.8" stroke-linecap="round"/><circle cx="10" cy="12" r="1.5" fill="#0b6bcb"/><circle cx="15" cy="14" r="1.5" fill="#0b6bcb"/>`,
  splitLine: `<rect x="4" y="6" width="16" height="12" rx="1" fill="#dbe6f2" stroke="#455a6f" stroke-width="1.3"/><path d="M4 14c5-4 11 2 16-3" stroke="#0b6bcb" stroke-width="1.8" fill="none"/>`,
  thread: `<rect x="7" y="4" width="10" height="16" rx="1.5" fill="#d4dee7" stroke="#455a6f" stroke-width="1.3"/><path d="M6 8l12-2M6 12l12-2M6 16l12-2" stroke="#2c5b8c" stroke-width="1.5"/>`,
  dome: `<path d="M4 16h16v3H4z" fill="#c7d5e3" stroke="#455a6f" stroke-width="1.2"/><path d="M4 16c0-7 16-7 16 0z" fill="#b7d2eb" stroke="#2c5b8c" stroke-width="1.4"/>`,
  wrap: `<ellipse cx="12" cy="6" rx="6" ry="2.2" fill="#dbe6f2" stroke="#455a6f" stroke-width="1.2"/><path d="M6 6v11c0 1.4 12 1.4 12 0V6" fill="#c7d5e3" stroke="#455a6f" stroke-width="1.2"/><path d="M8 10h8v4H8z" fill="#f3c669" stroke="#a66d11" stroke-width="1.2"/>`,
  splitBody: `<rect x="3" y="6" width="8" height="12" fill="#b7d2eb" stroke="#2c5b8c" stroke-width="1.2"/><rect x="13" y="6" width="8" height="12" fill="#e5d4b7" stroke="#8a6020" stroke-width="1.2"/><path d="M12 3v18" stroke="#c84b31" stroke-width="1.6" stroke-dasharray="2 2"/>`,
  moveBody: `<rect x="4" y="9" width="8" height="8" fill="#d4dee7" stroke="#66788a" stroke-width="1.1" stroke-dasharray="2 1"/><rect x="12" y="5" width="8" height="8" fill="#b7d2eb" stroke="#2c5b8c" stroke-width="1.3"/><path d="M9 13l4-4" stroke="#1f74d1" stroke-width="1.6"/>`,
  deleteBody: `<rect x="5" y="6" width="14" height="12" fill="#f2d3c9" stroke="#c84b31" stroke-width="1.3"/><path d="M8 9l8 6M16 9l-8 6" stroke="#c84b31" stroke-width="1.8"/>`,
  combine: `<circle cx="9.5" cy="12" r="5.5" fill="#b7d2eb" fill-opacity="0.7" stroke="#2c5b8c" stroke-width="1.3"/><circle cx="14.5" cy="12" r="5.5" fill="#f3c669" fill-opacity="0.7" stroke="#8a6020" stroke-width="1.3"/>`,
  draftAnalysis: `<polygon points="6,19 9,5 15,5 18,19" fill="#22b14c" fill-opacity="0.35" stroke="#22b14c" stroke-width="1.4"/><path d="M12 20V3M9 6l3-3 3 3" stroke="#e53935" stroke-width="1.5" fill="none"/>`,
  zebra: `<circle cx="12" cy="12" r="8" fill="#fff" stroke="#334150" stroke-width="1.4"/><path d="M5 9h14M4 12h16M5 15h14" stroke="#1e293b" stroke-width="2.1"/>`,
  curvature: `<circle cx="12" cy="12" r="8" fill="none" stroke="#2563eb" stroke-width="2"/><circle cx="12" cy="12" r="5" fill="none" stroke="#22c55e" stroke-width="2"/><circle cx="12" cy="12" r="2.2" fill="#ef4444"/>`,
};

export function partAdvFeatureLabel(kind: string, op?: string): string | null {
  const map: Record<string, string> = {
    sweep: op === "cut" ? "扫描切除" : "扫描凸台",
    loft: op === "cut" ? "放样切除" : "放样凸台",
    boundary: op === "cut" ? "边界切除" : "边界凸台",
    combine: "组合实体",
    splitLine: "分割线",
    thread: "螺纹线",
    replaceFace: "替换面",
    moveFace: "移动面",
    deleteFace: "删除并修补面",
    dome: "圆顶",
    wrap: "包覆",
    splitBody: "分割实体",
    moveCopyBody: "移动/复制实体",
    deleteKeepBody: "删除/保留实体",
    curvePattern: "曲线驱动的阵列",
    sketchPattern: "草图驱动的阵列",
  };
  return map[kind] ?? null;
}

export function partAdvFeatureIcon(kind: string, op?: string): string | null {
  switch (kind) {
    case "sweep": return op === "cut" ? "sweepCut" : "sweep";
    case "loft": return op === "cut" ? "loftCut" : "loft";
    case "boundary": return "boundary";
    case "combine": return "combine";
    case "splitLine": return "splitLine";
    case "thread": return "thread";
    case "dome": return "dome";
    case "wrap": return "wrap";
    case "splitBody": return "splitBody";
    case "replaceFace": return "plane";
    case "moveFace": return "moveBody";
    case "deleteFace": return "deleteBody";
    case "moveCopyBody": return "moveBody";
    case "deleteKeepBody": return "deleteBody";
    case "curvePattern": return "curveComp";
    case "sketchPattern": return "pattern";
    default: return null;
  }
}

function esc(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
}

function makeAdvGroup(title: string, html: string): HTMLElement {
  const box = document.createElement("div");
  box.className = "pm-group";
  box.innerHTML = `<div class="pm-group-hd"><span>${esc(title)}</span><span>▾</span></div><div class="pm-group-bd">${html}</div>`;
  return box;
}

/**
 * Renders W2-B PropertyManager controls inside renderFeaturePanel for new feature kinds
 * and extended Fillet (variable / full-round) & Scale (non-uniform XYZ) options.
 * Returns true if it rendered the feature body completely.
 */
export function renderPartAdvFeatureFields(
  body: HTMLElement,
  snap: Snapshot,
  draft: FeatureDraft & PartAdvDraftFields,
  update: (patch: Partial<FeatureDraft & PartAdvDraftFields>, keepForm?: boolean) => void,
  unitStr: string,
  units: UnitSystem,
): boolean {
  const sketchOpts = (selId: string) =>
    snap.sketches.map((s) => `<option value="${s.id}" ${s.id === selId ? "selected" : ""}>${esc(s.name)}（${esc(s.support)}）</option>`).join("") ||
    `<option value="">（无草图）</option>`;
  const curveAndSketchOpts = (selId: string) => {
    const curves = (snap.curves3d ?? []).map((c) => `<option value="${c.id}" ${c.id === selId ? "selected" : ""}>[3D曲线] ${esc(c.name)}</option>`);
    const sks3 = (snap.sketches3d ?? []).map((s3) => `<option value="${s3.id}" ${s3.id === selId ? "selected" : ""}>[3D草图] ${esc(s3.name)}</option>`);
    const sks = snap.sketches.map((s) => `<option value="${s.id}" ${s.id === selId ? "selected" : ""}>[草图] ${esc(s.name)}</option>`);
    return [...curves, ...sks3, ...sks].join("") || `<option value="">（无路径）</option>`;
  };
  const featOpts = (selId: string) =>
    `<option value="">（首个实体）</option>` +
    snap.features.map((f) => `<option value="${f.id}" ${f.id === selId ? "selected" : ""}>${esc(f.name)}</option>`).join("");

  // When editing earlier history the final model may contain fewer bodies.
  const bodyNames = draft.inputBodyCount
    ? Array.from({ length: draft.inputBodyCount }, (_, i) => `实体 ${i + 1}`)
    : snap.bodies.map((b, i) => b.name || `实体 ${i + 1}`);
  const all = bodyNames.map((_, i) => i);
  const selected = draft.bodyIndices?.length ? draft.bodyIndices : all;
  const bodyCheckboxes = (indices: number[], minimum = 1) =>
    bodyNames.map((name, i) => `
      <label class="pm-check"><input type="checkbox" data-body-idx="${i}" ${indices.includes(i) ? "checked" : ""}
        ${indices.includes(i) && indices.length <= minimum ? "disabled" : ""}/>${esc(name)}</label>
    `).join("") || `<div class="pm-note">当前没有实体</div>`;
  const bindBodies = (main?: number) => {
    body.querySelectorAll<HTMLInputElement>("[data-body-idx]").forEach(cb => cb.addEventListener("change", () => {
      const indices = Array.from(body.querySelectorAll<HTMLInputElement>("[data-body-idx]:checked"), el => Number(el.dataset.bodyIdx));
      if (main !== undefined && indices.includes(main)) {
        indices.splice(indices.indexOf(main), 1);
        indices.unshift(main);
      }
      update({ bodyIndices: indices });
    }));
  };

  // 1. Extended Sweep (Boss & Cut + 3D Curve Path!)
  if (draft.kind === "sweep") {
    const curPath = draft.pathCurveId || draft.pathSketchId || "";
    body.appendChild(makeAdvGroup("轮廓与路径（支持 3D 曲线）", `
      <div class="pm-row"><label>操作</label>
        <div class="pm-seg">
          <button type="button" data-adv-op="boss" class="${draft.op !== "cut" ? "on" : ""}">扫描凸台</button>
          <button type="button" data-adv-op="cut" class="${draft.op === "cut" ? "on" : ""}">扫描切除</button>
        </div>
      </div>
      <div class="pm-row"><label>轮廓草图</label><select id="adv-sketch">${sketchOpts(draft.sketchId)}</select></div>
      <div class="pm-row"><label>路径</label><select id="adv-path">${curveAndSketchOpts(curPath)}</select></div>
      <div class="pm-row"><label for="adv-end-scale">末端比例</label><input type="number" id="adv-end-scale" value="${draft.endScale || 1}" step="any" min="0.01" max="100" required/><span class="unit">×</span></div>
      <div class="pm-note">沿开放路径按弧长从 1 倍过渡到指定比例，可同时扭转。等截面取 1。</div>
      <div class="pm-row"><label>扭转角度</label><input type="number" id="adv-twist" value="${draft.twistDeg ?? 0}" step="15"/><span class="unit">°</span></div>
      ${draft.op !== "cut" ? `<label class="pm-check"><input type="checkbox" id="adv-merge" ${draft.merge ? "checked" : ""}/>合并结果</label>` : ""}
    `));
    body.querySelectorAll<HTMLButtonElement>("[data-adv-op]").forEach((b) =>
      b.addEventListener("click", () => update({ op: b.dataset.advOp as "boss" | "cut" })));
    body.querySelector<HTMLSelectElement>("#adv-sketch")?.addEventListener("change", (e) =>
      update({ sketchId: (e.target as HTMLSelectElement).value }));
    body.querySelector<HTMLSelectElement>("#adv-path")?.addEventListener("change", (e) => {
      const val = (e.target as HTMLSelectElement).value;
      const isCurve = (snap.curves3d ?? []).some((c) => c.id === val);
      update(isCurve ? { pathCurveId: val, pathSketchId: "" } : { pathSketchId: val, pathCurveId: "" });
    });
    body.querySelector<HTMLInputElement>("#adv-twist")?.addEventListener("change", (e) =>
      update({ twistDeg: Number((e.target as HTMLInputElement).value) },true));
    body.querySelector<HTMLInputElement>("#adv-end-scale")?.addEventListener("input", (e) => {
      const field = e.target as HTMLInputElement;
      update({ endScale: field.validity.valid ? field.valueAsNumber : -1 },true);
    });
    body.querySelector<HTMLInputElement>("#adv-merge")?.addEventListener("change", (e) =>
      update({ merge: (e.target as HTMLInputElement).checked }));
    return true;
  }

  // 2. Loft is handled by main's renderSurfaceFields (supports ruled loft, multi-profiles & boss/cut).

  // 3. Boundary Boss / Cut
  if (draft.kind === "boundary") {
    const guideId = draft.guideSketchIds?.[0] ?? "";
    body.appendChild(makeAdvGroup("方向 1（轮廓）与方向 2（引导线）", `
      <div class="pm-row"><label>操作</label>
        <div class="pm-seg">
          <button type="button" data-adv-op="boss" class="${draft.op !== "cut" ? "on" : ""}">边界凸台</button>
          <button type="button" data-adv-op="cut" class="${draft.op === "cut" ? "on" : ""}">边界切除</button>
        </div>
      </div>
      <div class="pm-row"><label>方向 1 轮廓 1</label><select id="adv-sketch">${sketchOpts(draft.sketchId)}</select></div>
      <div class="pm-row"><label>方向 1 轮廓 2</label><select id="adv-second">${sketchOpts(draft.secondSketchId)}</select></div>
      <div class="pm-row"><label>方向 2 引导</label>
        <select id="adv-guide"><option value="">（无引导曲线）</option>${curveAndSketchOpts(guideId)}</select>
      </div>
      ${draft.op !== "cut" ? `<label class="pm-check"><input type="checkbox" id="adv-merge" ${draft.merge ? "checked" : ""}/>合并结果</label>` : ""}
    `));
    body.querySelectorAll<HTMLButtonElement>("[data-adv-op]").forEach((b) =>
      b.addEventListener("click", () => update({ op: b.dataset.advOp as "boss" | "cut" })));
    body.querySelector<HTMLSelectElement>("#adv-sketch")?.addEventListener("change", (e) =>
      update({ sketchId: (e.target as HTMLSelectElement).value }));
    body.querySelector<HTMLSelectElement>("#adv-second")?.addEventListener("change", (e) =>
      update({ secondSketchId: (e.target as HTMLSelectElement).value }));
    body.querySelector<HTMLSelectElement>("#adv-guide")?.addEventListener("change", (e) => {
      const v = (e.target as HTMLSelectElement).value;
      update({ guideSketchIds: v ? [v] : [] });
    });
    body.querySelector<HTMLInputElement>("#adv-merge")?.addEventListener("change", (e) =>
      update({ merge: (e.target as HTMLInputElement).checked }));
    return true;
  }

  // 4. Combine (Add / Subtract / Common)
  if (draft.kind === "combine") {
    const op = draft.combineOp || "add";
    body.appendChild(makeAdvGroup("组合操作类型", `
      <div class="pm-row"><label>运算方式</label>
        <div class="pm-seg">
          <button type="button" data-comb="add" class="${op === "add" ? "on" : ""}">添加</button>
          <button type="button" data-comb="subtract" class="${op === "subtract" ? "on" : ""}">删减</button>
          <button type="button" data-comb="common" class="${op === "common" ? "on" : ""}">共同</button>
        </div>
      </div>
      ${op === "subtract" ? `<div class="pm-row"><label for="adv-main-body">主实体</label>
        <select id="adv-main-body">${selected.map(i => `<option value="${i}">${esc(bodyNames[i] ?? "引用失效")}</option>`).join("")}</select></div>` : ""}
      <div class="pm-note">${op === "subtract" ? "从主实体中减去其余勾选实体。" : ""}至少选择两个实体，未选中的实体保持不变。</div>
      ${bodyCheckboxes(selected, 2)}
    `));
    bindBodies(selected[0]);
    body.querySelector<HTMLSelectElement>("#adv-main-body")?.addEventListener("change", e => {
      const main = Number((e.target as HTMLSelectElement).value);
      update({ bodyIndices: [main, ...selected.filter(i => i !== main)] });
    });
    body.querySelectorAll<HTMLButtonElement>("[data-comb]").forEach((b) =>
      b.addEventListener("click", () => update({ combineOp: b.dataset.comb })));
    return true;
  }

  // 5. Extended Fillet (Constant / Variable-Radius / Full-Round)
  if (draft.kind === "fillet") {
    const ft = draft.filletType || "constant";
    const start = draft.radiusStart || draft.radiusEnd || draft.radius;
    const end = draft.radiusEnd || draft.radiusStart || draft.radius * 0.5;
    const legacy = [start,draft.radiusMid || (start+end)/2,end];
    const multiple = !!draft.radiusStations?.length;
    const radii = multiple ? [...draft.radiusStations!] : legacy;
    const userLength = (mm:number) => Number((mm/fromUserUnit(1,units)).toPrecision(12));
    body.appendChild(makeAdvGroup("圆角类型与参数", `
      <div class="pm-row"><label>圆角类型</label>
        <div class="pm-seg">
          <button type="button" data-ft="constant" class="${ft === "constant" ? "on" : ""}">常量</button>
          <button type="button" data-ft="variable" class="${ft === "variable" ? "on" : ""}">变量</button>
          <button type="button" data-ft="full_round" class="${ft === "full_round" ? "on" : ""}">完整</button>
        </div>
      </div>
      ${ft === "full_round" ? `
        <div class="pm-selbox ${draft.faces.length ? "populated" : ""}" data-slot="faces">
          <div class="pm-selbox-hd"><span>相邻 3 个面 (${draft.faces.length}/3)</span><button type="button" class="pm-selbox-clear" id="adv-clear-faces">清除</button></div>
          <div class="pm-chips">${draft.faces.map((_, i) => `<span class="pm-chip">${i === 1 ? "中心面" : `侧边面 ${i === 0 ? 1 : 2}`}</span>`).join("") || `<span class="pm-note">依次单击：侧边面1 → 中心面 → 侧边面2</span>`}</div>
        </div>
      ` : `
        <div class="pm-selbox ${draft.edges.length ? "populated" : ""}" data-slot="edges">
          <div class="pm-selbox-hd"><span>要圆角的边线 (${draft.edges.length})</span><button type="button" class="pm-selbox-clear" id="adv-clear-edges">清除</button></div>
          <div class="pm-chips">${draft.edges.map((_, i) => `<span class="pm-chip">边线 ${i + 1}</span>`).join("") || `<span class="pm-note">在 3D 视图中单击边线</span>`}</div>
        </div>
      `}
      ${ft === "constant" ? `
        <div class="pm-row"><label>半径</label><input type="number" id="adv-rad" value="${userLength(draft.radius)}" step="any" min="0"/><span class="unit">${unitStr}</span></div>
        <label class="pm-check" title="对可识别的等截面圆角块或直槽，选一条端面边可处理完整相切外轮廓"><input type="checkbox" id="f-tanprop" ${draft.tangentPropagation ? "checked" : ""}/>切线延伸</label>
        <div class="pm-note" id="detail-count" aria-live="polite"></div>
      ` : ft === "variable" ? `
        <div class="pm-row"><label for="adv-stations">控制点</label><select id="adv-stations">
          ${!multiple ? '<option value="legacy" selected>原三点插值</option>' : ""}
          ${Array.from({length:15},(_,i)=>`<option value="${i+2}" ${multiple && radii.length===i+2?"selected":""}>${i+2} 点 · 等距</option>`).join("")}
        </select></div>
        <div class="pm-note">${multiple ? "仅限直边，按边线方向依次设置半径。结果为网格。" : "原三点插值仅在直边变化，曲边取最大值。改选等距点可切换到多点插值。"}</div>
        ${radii.map((r,i)=>`<div class="pm-row">
          <label for="adv-radius-${i}">${i===0?"起点":i===radii.length-1?"终点":Number((100*i/(radii.length-1)).toFixed(2))+"%"}</label>
          <input type="number" id="adv-radius-${i}" data-radius="${i}" value="${userLength(r)}" step="any" min="0" required/><span class="unit">${unitStr}</span>
        </div>`).join("")}
        ${multiple ? '<button type="button" class="relbtn" id="adv-reverse">反转半径顺序</button>' : ""}
      ` : ``}
    `));
    body.querySelectorAll<HTMLButtonElement>("[data-ft]").forEach((b) =>
      b.addEventListener("click", () => {
        const filletType = b.dataset.ft;
        const initialize = filletType === "variable" && !multiple && !draft.radiusStart && !draft.radiusEnd;
        update({ filletType, ...(initialize ? {radiusStations:legacy} : {}) });
      }));
    body.querySelector("#adv-clear-edges")?.addEventListener("click", (e) => { e.stopPropagation(); update({ edges: [] }); });
    body.querySelector("#adv-clear-faces")?.addEventListener("click", (e) => { e.stopPropagation(); update({ faces: [] }); });
    body.querySelector<HTMLInputElement>("#adv-rad")?.addEventListener("change", (e) =>
      update({ radius: fromUserUnit(Number((e.target as HTMLInputElement).value),units) },true));
    body.querySelector<HTMLSelectElement>("#adv-stations")?.addEventListener("change", e =>
      update({radiusStations:resizeRadiusStations(radii,Number((e.target as HTMLSelectElement).value))}));
    body.querySelector("#adv-reverse")?.addEventListener("click", () => update({radiusStations:[...radii].reverse()}));
    body.querySelectorAll<HTMLInputElement>("[data-radius]").forEach((field,i) => {
      field.addEventListener("input", () => {
        radii[i] = field.valueAsNumber > 0 ? fromUserUnit(field.valueAsNumber,units) : -1;
        update(multiple ? {radiusStations:[...radii]} : {radiusStart:radii[0],radiusMid:radii[1],radiusEnd:radii[2]},true);
      });
    });
    return true;
  }

  // 6. Extended Scale (Uniform + Non-Uniform XYZ)
  if (draft.kind === "scale") {
    const nonUni = usesAxisScale(draft);
    body.appendChild(makeAdvGroup("比例缩放（支持非均匀 XYZ）", `
      <label class="pm-check"><input type="checkbox" id="adv-uniform" ${!nonUni ? "checked" : ""}/>统一比例缩放</label>
      ${!nonUni ? `
        <div class="pm-row"><label>缩放比例</label><input type="number" id="adv-scale" value="${draft.scaleFactor || 1.2}" step="0.1" min="0.01"/><span class="unit">×</span></div>
      ` : `
        <div class="pm-row"><label>X 比例</label><input type="number" id="adv-sx" value="${draft.scaleX || draft.scaleFactor || 1}" step="0.1" min="0.01"/><span class="unit">×</span></div>
        <div class="pm-row"><label>Y 比例</label><input type="number" id="adv-sy" value="${draft.scaleY || draft.scaleFactor || 1}" step="0.1" min="0.01"/><span class="unit">×</span></div>
        <div class="pm-row"><label>Z 比例</label><input type="number" id="adv-sz" value="${draft.scaleZ || draft.scaleFactor || 1}" step="0.1" min="0.01"/><span class="unit">×</span></div>
      `}
    `));
    body.querySelector<HTMLInputElement>("#adv-uniform")?.addEventListener("change", (e) => {
      const uni = (e.target as HTMLInputElement).checked;
      update(scaleMode(draft, uni));
    });
    body.querySelector<HTMLInputElement>("#adv-scale")?.addEventListener("change", (e) => update({ scaleFactor: Number((e.target as HTMLInputElement).value) }));
    body.querySelector<HTMLInputElement>("#adv-sx")?.addEventListener("change", (e) => update({ scaleX: Number((e.target as HTMLInputElement).value), nonUniformScale: true }));
    body.querySelector<HTMLInputElement>("#adv-sy")?.addEventListener("change", (e) => update({ scaleY: Number((e.target as HTMLInputElement).value), nonUniformScale: true }));
    body.querySelector<HTMLInputElement>("#adv-sz")?.addEventListener("change", (e) => update({ scaleZ: Number((e.target as HTMLInputElement).value), nonUniformScale: true }));
    return true;
  }

  // 7. Split Line
  if (draft.kind === "splitLine") {
    body.appendChild(makeAdvGroup("分割线（投影）", `
      <div class="pm-row"><label>草图</label><select id="adv-sketch">${sketchOpts(draft.sketchId)}</select></div>
      <div class="pm-selbox ${draft.faces.length ? "populated" : ""}" data-slot="faces">
        <div class="pm-selbox-hd"><span>要分割的面 (${draft.faces.length})</span><button type="button" class="pm-selbox-clear" id="adv-clear-faces">清除</button></div>
        <div class="pm-chips">${draft.faces.map((_, i) => `<span class="pm-chip">面 ${i + 1}</span>`).join("") || `<span class="pm-note">单击目标面（留空则自动匹配朝向草图的面）</span>`}</div>
      </div>
    `));
    body.querySelector<HTMLSelectElement>("#adv-sketch")?.addEventListener("change", (e) => update({ sketchId: (e.target as HTMLSelectElement).value }));
    body.querySelector("#adv-clear-faces")?.addEventListener("click", (e) => { e.stopPropagation(); update({ faces: [], targetFaces: [] }); });
    return true;
  }

  // 8. Thread
  if (draft.kind === "thread") {
    const thOp = draft.threadOp || "cut";
    body.appendChild(makeAdvGroup("螺纹规格与参数", `
      <div class="pm-row"><label>螺纹方式</label>
        <div class="pm-seg">
          <button type="button" data-thop="cut" class="${thOp === "cut" ? "on" : ""}">切除螺纹</button>
          <button type="button" data-thop="extrude" class="${thOp === "extrude" ? "on" : ""}">拉伸螺纹</button>
        </div>
      </div>
      <div class="pm-row"><label>标准</label>
        <select id="adv-thstd">
          <option value="ISO Metric" ${(draft.threadStandard || "ISO Metric") === "ISO Metric" ? "selected" : ""}>ISO 公制螺纹</option>
          <option value="Unified" ${draft.threadStandard === "Unified" ? "selected" : ""}>Unified (UNC)</option>
          <option value="Custom" ${draft.threadStandard === "Custom" ? "selected" : ""}>自定义</option>
        </select>
      </div>
      <div class="pm-row"><label>规格</label><input type="text" id="adv-thsize" value="${esc(draft.threadSize || "M10")}" placeholder="M10 / 1/4-20"/></div>
      <div class="pm-row"><label>螺距</label><input type="number" id="adv-thpitch" value="${draft.threadPitch || 1.5}" step="0.25" min="0.2"/><span class="unit">${unitStr}</span></div>
      <div class="pm-row"><label>长度</label><input type="number" id="adv-thlen" value="${draft.depth || 15}" step="1" min="0.5"/><span class="unit">${unitStr}</span></div>
      <div class="pm-row"><label>起始偏移</label><input type="number" id="adv-thoff" value="${draft.threadStartOffset || 0}" step="0.5" min="0"/><span class="unit">${unitStr}</span></div>
      <label class="pm-check"><input type="checkbox" id="adv-thlh" ${draft.threadLeftHand ? "checked" : ""}/>左手螺纹</label>
      <label class="pm-check"><input type="checkbox" id="adv-threv" ${draft.reverse ? "checked" : ""}/>反转起始端</label>
      <div class="pm-note">请先选择圆柱面，或自动匹配实体圆柱面。</div>
    `));
    body.querySelectorAll<HTMLButtonElement>("[data-thop]").forEach((b) =>
      b.addEventListener("click", () => update({ threadOp: b.dataset.thop as "cut" | "extrude", op: b.dataset.thop === "cut" ? "cut" : "boss" })));
    body.querySelector<HTMLSelectElement>("#adv-thstd")?.addEventListener("change", (e) => update({ threadStandard: (e.target as HTMLSelectElement).value }));
    body.querySelector<HTMLInputElement>("#adv-thsize")?.addEventListener("change", (e) => update({ threadSize: (e.target as HTMLInputElement).value }));
    body.querySelector<HTMLInputElement>("#adv-thpitch")?.addEventListener("change", (e) => update({ threadPitch: Number((e.target as HTMLInputElement).value) }));
    body.querySelector<HTMLInputElement>("#adv-thlen")?.addEventListener("change", (e) => update({ depth: Number((e.target as HTMLInputElement).value) }));
    body.querySelector<HTMLInputElement>("#adv-thoff")?.addEventListener("change", (e) => update({ threadStartOffset: Number((e.target as HTMLInputElement).value) }));
    body.querySelector<HTMLInputElement>("#adv-thlh")?.addEventListener("change", (e) => update({ threadLeftHand: (e.target as HTMLInputElement).checked }));
    body.querySelector<HTMLInputElement>("#adv-threv")?.addEventListener("change", (e) => update({ reverse: (e.target as HTMLInputElement).checked }));
    return true;
  }

  if (draft.kind === "replaceFace") {
    const faces = draft.targetFaces ?? [];
    const ref = draft.mirrorPlaneFace;
    const choices = [
      { id: "Front", name: "前视基准面" }, { id: "Top", name: "上视基准面" },
      { id: sidePlane(), name: sideLabel() + "基准面" },
      ...(snap.refPlanes ?? []).filter(p => !p.error),
    ];
    const planes = snap.bodies.flatMap(b => b.faceGroups ?? [])
      .filter(f => f.planar && f.topoId && f.topoId !== faces[0]?.topoId);
    const sheets = snap.features.filter(f => f.kind.startsWith("surface") && !f.suppressed &&
      (draft.sourceFeature === f.id || snap.surfaces?.some(s => s.featureId === f.id)));
    const option = (key: string, name: string, active: boolean) =>
      `<option value="${esc(key)}" ${active ? "selected" : ""}>${esc(name)}</option>`;
    body.appendChild(makeAdvGroup("替换面", `
      <div class="pm-selbox ${faces.length === 1 ? "populated" : ""}" data-slot="faces">
        <div class="pm-selbox-hd"><span>被替换端面 (${faces.length}/1)</span><button type="button" class="pm-selbox-clear" id="adv-clear-faces">清除</button></div>
        <div class="pm-chips">${faces.map(f => `<span class="pm-chip">${esc(f.topoId || "端面")}</span>`).join("")}</div>
      </div>
      <div class="pm-row"><label for="adv-cap">替换来源</label><select id="adv-cap">
        <option value="">选择平面或曲面</option>
        <optgroup label="基准面">${choices.map(p => option("p:" + p.id,p.name,draft.replacePlane === p.id)).join("")}</optgroup>
        ${planes.length ? `<optgroup label="实体平面">${planes.map((f,i) => option("f:" + i,f.topoId!,ref?.topoId === f.topoId)).join("")}</optgroup>` : ""}
        ${sheets.length ? `<optgroup label="曲面">${sheets.map(s => option("s:" + s.id,s.name,draft.sourceFeature === s.id)).join("")}</optgroup>` : ""}
      </select></div>
      <div class="pm-row"><label for="adv-cap-offset">偏移</label><input type="number" step="0.1" id="adv-cap-offset" value="${toUserUnit(draft.distance,units)}"><span class="unit">${unitStr}</span></div>
      <div class="pm-note">选择直壁实体的平面端部。用单片 NURBS 替换时需启用严格 B-Rep 并覆盖整个端面，曲面将被消耗。</div>
    `));
    body.querySelector("#adv-clear-faces")?.addEventListener("click", e => { e.stopPropagation(); update({ faces: [], targetFaces: [] }); });
    body.querySelector<HTMLSelectElement>("#adv-cap")?.addEventListener("change", e => {
      const value = (e.target as HTMLSelectElement).value;
      const f = value.startsWith("f:") ? planes[Number(value.slice(2))] : undefined;
      update({ replacePlane: value.startsWith("p:") ? value.slice(2) : "",
        sourceFeature: value.startsWith("s:") ? value.slice(2) : "",
        mirrorPlaneFace: f ? { topoId: f.topoId, normal: f.normal, point: f.origin, surfaceKind: "plane" } : undefined });
    });
    body.querySelector<HTMLInputElement>("#adv-cap-offset")?.addEventListener("input", e =>
      update({ distance: fromUserUnit(Number((e.target as HTMLInputElement).value), units) }, true));
    return true;
  }

  if (draft.kind === "moveFace" || draft.kind === "deleteFace") {
    const move = draft.kind === "moveFace";
    const faces = draft.targetFaces ?? [];
    const delta = draft.delta ?? { x: 0, y: 0, z: 0 };
    const field = (id: string, label: string, value: number) => `<div class="pm-row"><label for="adv-face-${id}">${label}</label>
      <input id="adv-face-${id}" type="number" step="0.1" value="${toUserUnit(value, units)}"/><span class="unit">${unitStr}</span></div>`;
    body.appendChild(makeAdvGroup(move ? "移动面" : "删除并修补面", `
      <div class="pm-selbox ${faces.length ? "populated" : ""}" data-slot="faces">
        <div class="pm-selbox-hd"><span>目标面 (${faces.length})</span><button type="button" class="pm-selbox-clear" id="adv-clear-faces">清除</button></div>
        <div class="pm-chips">${faces.map((f, i) => `<span class="pm-chip">${esc(f.topoId || "面 " + (i + 1))}</span>`).join("")}</div>
      </div>
      <div class="pm-note">${move ? "选平面或完整圆柱壁。正偏移增加材料，孔径随之减小。平面取平移的法向分量，圆柱可横向移动。" :
        "选择通孔、平底盲孔或圆柱凸台的完整圆柱壁，自动修补相邻平面。"}</div>
      ${move ? field("offset", "法向偏移", draft.distance) + field("x", "ΔX", delta.x) + field("y", "ΔY", delta.y) + field("z", "ΔZ", delta.z) : ""}
    `));
    body.querySelector("#adv-clear-faces")?.addEventListener("click", e => { e.stopPropagation(); update({ faces: [], targetFaces: [] }); });
    const read = (id: string) => fromUserUnit(Number(body.querySelector<HTMLInputElement>("#adv-face-" + id)?.value), units);
    body.querySelectorAll<HTMLInputElement>('[id^="adv-face-"]').forEach(el => el.addEventListener("input", () => update({
      distance: read("offset"), delta: { x: read("x"), y: read("y"), z: read("z") },
    }, true)));
    return true;
  }

  // 9. Dome
  if (draft.kind === "dome") {
    body.appendChild(makeAdvGroup("圆顶参数", `
      <div class="pm-selbox ${draft.faces.length ? "populated" : ""}" data-slot="faces">
        <div class="pm-selbox-hd"><span>圆顶面 (${draft.faces.length})</span><button type="button" class="pm-selbox-clear" id="adv-clear-faces">清除</button></div>
        <div class="pm-chips">${draft.faces.map((_, i) => `<span class="pm-chip">面 ${i + 1}</span>`).join("") || `<span class="pm-note">单击实体面放置圆顶</span>`}</div>
      </div>
      <div class="pm-row"><label>高度</label><input type="number" id="adv-dome-h" value="${draft.depth || 5}" step="0.5" min="0.1"/><span class="unit">${unitStr}</span></div>
      <label class="pm-check"><input type="checkbox" id="adv-dome-rev" ${draft.reverse ? "checked" : ""}/>反向（凹面圆顶）</label>
      <label class="pm-check"><input type="checkbox" id="adv-dome-ell" ${draft.elliptical ? "checked" : ""}/>椭圆形圆顶</label>
      <label class="pm-check"><input type="checkbox" id="adv-dome-cont" ${draft.continuousDome ? "checked" : ""}/>连续圆顶</label>
    `));
    body.querySelector("#adv-clear-faces")?.addEventListener("click", (e) => { e.stopPropagation(); update({ faces: [], targetFaces: [] }); });
    body.querySelector<HTMLInputElement>("#adv-dome-h")?.addEventListener("change", (e) => update({ depth: Number((e.target as HTMLInputElement).value) }));
    body.querySelector<HTMLInputElement>("#adv-dome-rev")?.addEventListener("change", (e) => update({ reverse: (e.target as HTMLInputElement).checked }));
    body.querySelector<HTMLInputElement>("#adv-dome-ell")?.addEventListener("change", (e) => update({ elliptical: (e.target as HTMLInputElement).checked }));
    body.querySelector<HTMLInputElement>("#adv-dome-cont")?.addEventListener("change", (e) => update({ continuousDome: (e.target as HTMLInputElement).checked }));
    return true;
  }

  // 10. Wrap (Emboss / Deboss / Scribe)
  if (draft.kind === "wrap") {
    const wt = draft.wrapType || "emboss";
    body.appendChild(makeAdvGroup("包覆类型与参数", `
      <div class="pm-row"><label>类型</label>
        <div class="pm-seg">
          <button type="button" data-wt="emboss" class="${wt === "emboss" ? "on" : ""}">浮雕</button>
          <button type="button" data-wt="deboss" class="${wt === "deboss" ? "on" : ""}">蚀刻</button>
          <button type="button" data-wt="scribe" class="${wt === "scribe" ? "on" : ""}">刻画</button>
        </div>
      </div>
      <div class="pm-row"><label>源草图</label><select id="adv-sketch">${sketchOpts(draft.sketchId)}</select></div>
      <div class="pm-selbox ${draft.faces.length ? "populated" : ""}" data-slot="faces">
        <div class="pm-selbox-hd"><span>目标面 (${draft.faces.length})</span><button type="button" class="pm-selbox-clear" id="adv-clear-faces">清除</button></div>
        <div class="pm-chips">${draft.faces.map((_, i) => `<span class="pm-chip">面 ${i + 1}</span>`).join("") || `<span class="pm-note">单击圆柱面或平面</span>`}</div>
      </div>
      ${wt !== "scribe" ? `<div class="pm-row"><label>厚度</label><input type="number" id="adv-wrap-t" value="${draft.thickness || 2}" step="0.5" min="0.1"/><span class="unit">${unitStr}</span></div>` : ""}
    `));
    body.querySelectorAll<HTMLButtonElement>("[data-wt]").forEach((b) =>
      b.addEventListener("click", () => update({ wrapType: b.dataset.wt as "emboss" | "deboss" | "scribe" })));
    body.querySelector<HTMLSelectElement>("#adv-sketch")?.addEventListener("change", (e) => update({ sketchId: (e.target as HTMLSelectElement).value }));
    body.querySelector("#adv-clear-faces")?.addEventListener("click", (e) => { e.stopPropagation(); update({ faces: [], targetFaces: [] }); });
    body.querySelector<HTMLInputElement>("#adv-wrap-t")?.addEventListener("change", (e) => update({ thickness: Number((e.target as HTMLInputElement).value) }));
    return true;
  }

  // 11. Split Body
  if (draft.kind === "splitBody") {
    body.appendChild(makeAdvGroup("剪裁工具与消耗选项", `
      <div class="pm-row"><label>剪裁平面</label>
        <div class="pm-seg">
          <button type="button" data-sp="Front" class="${draft.mirrorPlane === "Front" ? "on" : ""}">前视</button>
          <button type="button" data-sp="Top" class="${draft.mirrorPlane === "Top" ? "on" : ""}">上视</button>
          <button type="button" data-sp="${sidePlane()}" class="${draft.mirrorPlane === sidePlane() ? "on" : ""}">${sideLabel()}</button>
        </div>
      </div>
      <div class="pm-row"><label>或剪裁草图</label><select id="adv-sketch"><option value="">（使用基准面）</option>${sketchOpts(draft.sketchId)}</select></div>
      <label class="pm-check"><input type="checkbox" id="adv-consume" ${draft.consumeCut ? "checked" : ""}/>消耗切除的实体</label>
    `));
    body.appendChild(makeAdvGroup("分割范围", bodyCheckboxes(selected)));
    bindBodies();
    body.querySelectorAll<HTMLButtonElement>("[data-sp]").forEach((b) =>
      b.addEventListener("click", () => update({ mirrorPlane: b.dataset.sp as StandardPlaneID, refPlaneId: undefined, mirrorPlaneFace: undefined, sketchId: "" })));
    body.querySelector<HTMLSelectElement>("#adv-sketch")?.addEventListener("change", (e) => update({ sketchId: (e.target as HTMLSelectElement).value }));
    body.querySelector<HTMLInputElement>("#adv-consume")?.addEventListener("change", (e) => update({ consumeCut: (e.target as HTMLInputElement).checked }));
    return true;
  }

  // 12. Move / Copy Body
  if (draft.kind === "moveCopyBody") {
    const del = draft.delta ?? { x: 20, y: 0, z: 0 };
    body.appendChild(makeAdvGroup("要移动/复制的实体", bodyCheckboxes(selected)));
    body.appendChild(makeAdvGroup("平移与旋转", `
      <label class="pm-check"><input type="checkbox" id="adv-mc-copy" ${draft.copy ? "checked" : ""}/>复制实体</label>
      ${draft.copy ? `<div class="pm-row"><label>复制份数</label><input type="number" id="adv-mc-cnt" value="${draft.count || 1}" step="1" min="1" max="500"/></div>` : ""}
      <div class="pm-row"><label>ΔX</label><input type="number" id="adv-dx" value="${toUserUnit(del.x, units)}" step="1"/><span class="unit">${unitStr}</span></div>
      <div class="pm-row"><label>ΔY</label><input type="number" id="adv-dy" value="${toUserUnit(del.y, units)}" step="1"/><span class="unit">${unitStr}</span></div>
      <div class="pm-row"><label>ΔZ</label><input type="number" id="adv-dz" value="${toUserUnit(del.z, units)}" step="1"/><span class="unit">${unitStr}</span></div>
      <div class="pm-row"><label>绕 X 旋转</label><input type="number" id="adv-rx" value="${draft.rotX ?? 0}" step="15"/><span class="unit">°</span></div>
      <div class="pm-row"><label>绕 Y 旋转</label><input type="number" id="adv-ry" value="${draft.rotY ?? 0}" step="15"/><span class="unit">°</span></div>
      <div class="pm-row"><label>绕 Z 旋转</label><input type="number" id="adv-rz" value="${draft.rotZ ?? 0}" step="15"/><span class="unit">°</span></div>
    `));
    bindBodies();
    body.querySelector<HTMLInputElement>("#adv-mc-copy")?.addEventListener("change", (e) => update({ copy: (e.target as HTMLInputElement).checked, count: draft.count || 1 }));
    body.querySelector<HTMLInputElement>("#adv-mc-cnt")?.addEventListener("input", (e) => update({ count: Number((e.target as HTMLInputElement).value) }, true));
    const bindDelta = () => update({
      delta: {
        x: fromUserUnit(Number(body.querySelector<HTMLInputElement>("#adv-dx")?.value ?? 0), units),
        y: fromUserUnit(Number(body.querySelector<HTMLInputElement>("#adv-dy")?.value ?? 0), units),
        z: fromUserUnit(Number(body.querySelector<HTMLInputElement>("#adv-dz")?.value ?? 0), units),
      },
    }, true);
    body.querySelector("#adv-dx")?.addEventListener("input", bindDelta);
    body.querySelector("#adv-dy")?.addEventListener("input", bindDelta);
    body.querySelector("#adv-dz")?.addEventListener("input", bindDelta);
    body.querySelector<HTMLInputElement>("#adv-rx")?.addEventListener("input", (e) => update({ rotX: Number((e.target as HTMLInputElement).value) }, true));
    body.querySelector<HTMLInputElement>("#adv-ry")?.addEventListener("input", (e) => update({ rotY: Number((e.target as HTMLInputElement).value) }, true));
    body.querySelector<HTMLInputElement>("#adv-rz")?.addEventListener("input", (e) => update({ rotZ: Number((e.target as HTMLInputElement).value) }, true));
    return true;
  }

  // 13. Delete / Keep Body
  if (draft.kind === "deleteKeepBody") {
    const selBodies = draft.bodyIndices?.length ? draft.bodyIndices : [0];
    body.appendChild(makeAdvGroup("删除 / 保留实体", `
      <div class="pm-row"><label>类型</label>
        <div class="pm-seg">
          <button type="button" data-dk="delete" class="${!draft.keepBodies ? "on" : ""}">删除实体</button>
          <button type="button" data-dk="keep" class="${draft.keepBodies ? "on" : ""}">保留实体</button>
        </div>
      </div>
      ${bodyCheckboxes(selBodies)}
    `));
    body.querySelectorAll<HTMLButtonElement>("[data-dk]").forEach((b) =>
      b.addEventListener("click", () => update({ keepBodies: b.dataset.dk === "keep" })));
    bindBodies();
    return true;
  }

  // 14. Curve-Driven Pattern
  if (draft.kind === "curvePattern") {
    const curPath = draft.pathCurveId || draft.pathSketchId || "";
    body.appendChild(makeAdvGroup("曲线驱动的阵列", `
      <div class="pm-row"><label>方向曲线</label><select id="adv-path">${curveAndSketchOpts(curPath)}</select></div>
      <div class="pm-row"><label>要阵列特征</label><select id="adv-src">${featOpts(draft.sourceFeature)}</select></div>
      <div class="pm-row"><label>实例数</label><input type="number" id="adv-cnt" value="${draft.count || 4}" step="1" min="2" max="500"/></div>
      <label class="pm-check"><input type="checkbox" id="adv-eq" ${draft.equalSpacing ?? true ? "checked" : ""}/>等间距</label>
      ${!(draft.equalSpacing ?? true) ? `<div class="pm-row"><label>步距</label><input type="number" id="adv-dist" value="${draft.distance || 15}" step="1" min="0.1"/><span class="unit">${unitStr}</span></div>` : ""}
      <label class="pm-check"><input type="checkbox" id="adv-tan" ${draft.tangentAlign ? "checked" : ""}/>与曲线相切对齐</label>
    `));
    body.querySelector<HTMLSelectElement>("#adv-path")?.addEventListener("change", (e) => {
      const val = (e.target as HTMLSelectElement).value;
      const isCurve = (snap.curves3d ?? []).some((c) => c.id === val);
      update(isCurve ? { pathCurveId: val, pathSketchId: "" } : { pathSketchId: val, pathCurveId: "" });
    });
    body.querySelector<HTMLSelectElement>("#adv-src")?.addEventListener("change", (e) => update({ sourceFeature: (e.target as HTMLSelectElement).value }));
    body.querySelector<HTMLInputElement>("#adv-cnt")?.addEventListener("change", (e) => update({ count: Number((e.target as HTMLInputElement).value) }));
    body.querySelector<HTMLInputElement>("#adv-eq")?.addEventListener("change", (e) => update({ equalSpacing: (e.target as HTMLInputElement).checked }));
    body.querySelector<HTMLInputElement>("#adv-dist")?.addEventListener("change", (e) => update({ distance: Number((e.target as HTMLInputElement).value) }));
    body.querySelector<HTMLInputElement>("#adv-tan")?.addEventListener("change", (e) => update({ tangentAlign: (e.target as HTMLInputElement).checked }));
    return true;
  }

  // 15. Sketch-Driven Pattern
  if (draft.kind === "sketchPattern") {
    const axes = ["x", "y", "z"] as const;
    let origin = draft.patternOrigin ?? {x: 0, y: 0, z: 0};
    body.appendChild(makeAdvGroup("草图驱动的阵列", `
      <div class="pm-row"><label>参考点草图</label><select id="adv-sketch">${sketchOpts(draft.sketchId)}</select></div>
      <div class="pm-row"><label>要阵列特征</label><select id="adv-src">${featOpts(draft.sourceFeature)}</select></div>
      <label class="pm-check"><input type="checkbox" id="adv-custom-origin" ${draft.patternOrigin ? "checked" : ""}/>指定源特征定位点</label>
      ${draft.patternOrigin ? axes.map(axis => `
        <div class="pm-row">
          <label for="adv-origin-${axis}">世界坐标 ${axis.toUpperCase()}</label>
          <input type="number" required step="any" id="adv-origin-${axis}" value="${Number.isFinite(origin[axis]) ? toUserUnit(origin[axis], units) : ""}"/>
          <span class="unit">${unitStr}</span>
        </div>`).join("") : ""}
      <div class="pm-note">${draft.patternOrigin
        ? "定位点会投影到草图平面，再与各草图点对齐。与投影重合的点会跳过。"
        : "拉伸和孔可自动定位。其他源特征建议指定定位点，以支持精确阵列。"}</div>
    `));
    body.querySelector<HTMLSelectElement>("#adv-sketch")?.addEventListener("change", (e) => update({ sketchId: (e.target as HTMLSelectElement).value }));
    body.querySelector<HTMLSelectElement>("#adv-src")?.addEventListener("change", (e) => update({ sourceFeature: (e.target as HTMLSelectElement).value }));
    body.querySelector<HTMLInputElement>("#adv-custom-origin")?.addEventListener("change", e => {
      update({patternOrigin: (e.target as HTMLInputElement).checked ? {x: 0, y: 0, z: 0} : undefined});
    });
    for (const axis of axes) {
      const field = body.querySelector<HTMLInputElement>(`#adv-origin-${axis}`);
      field?.addEventListener("input", () => {
        // Preserve full precision on untouched axes while the form keeps
        // focus across preview updates. Never modify a submitted draft.
        origin = {...origin, [axis]: fromUserUnit(field.valueAsNumber, units)};
        update({patternOrigin: origin}, true);
      });
    }
    return true;
  }

  return false;
}

// --- 3D Curve Creation PropertyManager ---

export function renderCurve3DPanel(
  host: HTMLElement,
  snap: Snapshot,
  curveDraft: Curve3DDraft,
  handlers: {
    update: (patch: Partial<Curve3DDraft>) => void;
    commit: (input: Curve3DInput) => void;
    cancel: () => void;
  },
) {
  host.replaceChildren();
  const wrap = document.createElement("div");
  wrap.className = "property";
  const titles: Record<Curve3DDraft["kind"], string> = {
    helix: "螺旋线 / 涡状线",
    projected: "投影曲线",
    composite: "组合曲线",
  };
  const skOpts = (sel: string) =>
    `<option value="">（无/手动参数）</option>` +
    snap.sketches.map((s) => `<option value="${s.id}" ${s.id === sel ? "selected" : ""}>${esc(s.name)}（${esc(s.support)}）</option>`).join("");

  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>${titles[curveDraft.kind]}</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn ok" id="c3d-ok" title="确定">✓</button>
          <button type="button" class="iconbtn cancel" id="c3d-cancel" title="取消">✕</button>
        </div>
      </div>
    </div>
    <div class="pm-body" id="c3d-body"></div>
  `;
  host.appendChild(wrap);
  const body = wrap.querySelector<HTMLElement>("#c3d-body")!;

  if (curveDraft.kind === "helix") {
    const mode = curveDraft.helixMode;
    body.appendChild(makeAdvGroup("螺旋线 / 涡状线参数", `
      <div class="pm-row"><label>定义方式</label>
        <select id="c3d-hmode">
          <option value="pitchRev" ${mode === "pitchRev" ? "selected" : ""}>螺距和圈数</option>
          <option value="heightPitch" ${mode === "heightPitch" ? "selected" : ""}>高度和螺距</option>
          <option value="heightRev" ${mode === "heightRev" ? "selected" : ""}>高度和圈数</option>
          <option value="spiral" ${mode === "spiral" ? "selected" : ""}>涡状线（平面）</option>
        </select>
      </div>
      <div class="pm-row"><label>基准圆草图</label><select id="c3d-sk">${skOpts(curveDraft.sketchId)}</select></div>
      ${!curveDraft.sketchId ? `<div class="pm-row"><label>半径</label><input type="number" id="c3d-rad" value="${curveDraft.radius}" step="1" min="0.5"/><span class="unit">mm</span></div>` : ""}
      ${mode !== "heightRev" ? `<div class="pm-row"><label>螺距</label><input type="number" id="c3d-pitch" value="${curveDraft.pitch}" step="0.5" min="0.1"/><span class="unit">mm</span></div>` : ""}
      ${mode === "heightPitch" || mode === "heightRev" ? `<div class="pm-row"><label>高度</label><input type="number" id="c3d-height" value="${curveDraft.height}" step="1" min="0.1"/><span class="unit">mm</span></div>` : ""}
      ${mode !== "heightPitch" ? `<div class="pm-row"><label>圈数</label><input type="number" id="c3d-revs" value="${curveDraft.revolutions}" step="0.5" min="0.25"/></div>` : ""}
      <div class="pm-row"><label>起始角度</label><input type="number" id="c3d-start" value="${curveDraft.startAngleDeg}" step="15"/><span class="unit">°</span></div>
      ${mode !== "spiral" ? `<div class="pm-row"><label>锥度角</label><input type="number" id="c3d-taper" value="${curveDraft.taperAngleDeg}" step="1" min="-80" max="80"/><span class="unit">°</span></div>` : ""}
      <label class="pm-check"><input type="checkbox" id="c3d-ccw" ${curveDraft.ccw ? "checked" : ""}/>逆时针 (CCW)</label>
      <label class="pm-check"><input type="checkbox" id="c3d-rev" ${curveDraft.reverse ? "checked" : ""}/>反向</label>
    `));
    body.querySelector<HTMLSelectElement>("#c3d-hmode")?.addEventListener("change", (e) => handlers.update({ helixMode: (e.target as HTMLSelectElement).value as Curve3DDraft["helixMode"] }));
    body.querySelector<HTMLSelectElement>("#c3d-sk")?.addEventListener("change", (e) => handlers.update({ sketchId: (e.target as HTMLSelectElement).value }));
    const syncNum = (sel: string, key: "radius" | "pitch" | "height" | "revolutions" | "startAngleDeg" | "taperAngleDeg") => {
      body.querySelector<HTMLInputElement>(sel)?.addEventListener("input", (e) => {
        const v = Number((e.target as HTMLInputElement).value);
        if (Number.isFinite(v)) (curveDraft as unknown as Record<string, number>)[key] = v;
      });
    };
    syncNum("#c3d-rad", "radius");
    syncNum("#c3d-pitch", "pitch");
    syncNum("#c3d-height", "height");
    syncNum("#c3d-revs", "revolutions");
    syncNum("#c3d-start", "startAngleDeg");
    syncNum("#c3d-taper", "taperAngleDeg");
    body.querySelector<HTMLInputElement>("#c3d-ccw")?.addEventListener("change", (e) => handlers.update({ ccw: (e.target as HTMLInputElement).checked }));
    body.querySelector<HTMLInputElement>("#c3d-rev")?.addEventListener("change", (e) => handlers.update({ reverse: (e.target as HTMLInputElement).checked }));
  } else if (curveDraft.kind === "projected") {
    body.appendChild(makeAdvGroup("投影类型与草图", `
      <div class="pm-row"><label>投影方式</label>
        <div class="pm-seg">
          <button type="button" data-pm="sketchOnSketch" class="${curveDraft.projMode === "sketchOnSketch" ? "on" : ""}">草图上草图</button>
          <button type="button" data-pm="sketchOnFaces" class="${curveDraft.projMode === "sketchOnFaces" ? "on" : ""}">面上草图</button>
        </div>
      </div>
      <div class="pm-row"><label>草图 1</label><select id="c3d-sk">${skOpts(curveDraft.sketchId)}</select></div>
      ${curveDraft.projMode === "sketchOnSketch" ? `<div class="pm-row"><label>草图 2</label><select id="c3d-sk2">${skOpts(curveDraft.secondSketchId)}</select></div>` : `<div class="pm-note">将沿草图法向自动投影至目标实体面。</div>`}
    `));
    body.querySelectorAll<HTMLButtonElement>("[data-pm]").forEach((b) =>
      b.addEventListener("click", () => handlers.update({ projMode: b.dataset.pm as "sketchOnSketch" | "sketchOnFaces" })));
    body.querySelector<HTMLSelectElement>("#c3d-sk")?.addEventListener("change", (e) => handlers.update({ sketchId: (e.target as HTMLSelectElement).value }));
    body.querySelector<HTMLSelectElement>("#c3d-sk2")?.addEventListener("change", (e) => handlers.update({ secondSketchId: (e.target as HTMLSelectElement).value }));
  } else {
    const items = [
      ...(snap.curves3d ?? []).map((c) => ({ id: c.id, label: `[3D曲线] ${c.name}` })),
      ...snap.sketches.map((s) => ({ id: s.id, label: `[草图] ${s.name}` })),
    ];
    body.appendChild(makeAdvGroup("要组合的曲线/草图", items.map((it) => `
      <label class="pm-check"><input type="checkbox" data-cid="${it.id}" ${curveDraft.curveIds.includes(it.id) ? "checked" : ""}/>${esc(it.label)}</label>
    `).join("") || `<div class="pm-note">请先创建草图或 3D 曲线</div>`));
    body.querySelectorAll<HTMLInputElement>("[data-cid]").forEach((cb) => cb.addEventListener("change", () => {
      const ids: string[] = [];
      body.querySelectorAll<HTMLInputElement>("[data-cid]").forEach((el) => {
        if (el.checked) ids.push(el.dataset.cid!);
      });
      handlers.update({ curveIds: ids });
    }));
  }

  wrap.querySelector("#c3d-cancel")!.addEventListener("click", handlers.cancel);
  wrap.querySelector("#c3d-ok")!.addEventListener("click", () => {
    handlers.commit({
      name: curveDraft.name,
      kind: curveDraft.kind,
      sketchId: curveDraft.sketchId,
      secondSketchId: curveDraft.secondSketchId,
      radius: curveDraft.radius,
      helixMode: curveDraft.helixMode,
      pitch: curveDraft.pitch,
      height: curveDraft.height,
      revolutions: curveDraft.revolutions,
      startAngleDeg: curveDraft.startAngleDeg,
      ccw: curveDraft.ccw,
      reverse: curveDraft.reverse,
      taperAngleDeg: curveDraft.taperAngleDeg,
      taperOutward: curveDraft.taperOutward,
      projMode: curveDraft.projMode,
      curveIds: curveDraft.curveIds,
    });
  });
}

// --- Material Library Picker Panel ---

export function renderMaterialLibraryPanel(
  host: HTMLElement,
  snap: Snapshot,
  materials: MaterialSpec[],
  selectedMatId: string,
  targetBodyId: string,
  handlers: {
    select: (matId: string) => void;
    setTargetBody: (bodyId: string) => void;
    apply: (matId: string, bodyId: string) => void;
    clear: (bodyId: string) => void;
    close: () => void;
  },
) {
  host.replaceChildren();
  const wrap = document.createElement("div");
  wrap.className = "property";
  const active = materials.find((m) => m.id === selectedMatId) ?? materials[0];
  const override = snap.bodyMaterials?.[targetBodyId];
  const current = override ? snap.materialSpecs?.[override] : snap.material;

  // Group materials by category
  const byCat = new Map<string, MaterialSpec[]>();
  for (const m of materials) {
    const category = m.family === "metal" ? "金属" : m.category;
    const arr = byCat.get(category) ?? [];
    arr.push(m);
    byCat.set(category, arr);
  }

  const bodyOpts = `<option value="" ${targetBodyId === "" ? "selected" : ""}>整个零件</option>` +
    snap.bodies.map((b, i) => `<option value="${esc(b.id)}" ${targetBodyId === b.id ? "selected" : ""}>${esc(b.name || `实体 ${i + 1}`)}</option>`).join("");

  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>材质与渲染</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn ok" id="mat-apply" title="应用材质">✓</button>
          <button type="button" class="iconbtn cancel" id="mat-close" title="关闭">✕</button>
        </div>
      </div>
    </div>
    <div class="pm-body" id="mat-body"></div>
  `;
  host.appendChild(wrap);
  const body = wrap.querySelector<HTMLElement>("#mat-body")!;

  body.appendChild(makeAdvGroup("应用范围", `
    <div class="pm-row"><label>目标</label><select id="mat-target">${bodyOpts}</select></div>
    <div class="pm-note">${targetBodyId && !override ? "继承零件材质" : "当前材质"}　<strong>${esc(current?.nameZh || "未指定")}</strong></div>
    ${!override && snap.sourceDensity ? `<div class="pm-note">源配置密度 ${snap.sourceDensity} kg/m³。指定或清除零件材质后将替换此密度。</div>` : ""}
    <div class="pm-note">材质用于上色显示和质量计算。实体材质优先于零件材质。</div>
  `));

  const listHtml = Array.from(byCat.entries()).map(([cat, list]) => `
    <div style="font-size:11px;font-weight:600;color:#5a6b7c;margin:6px 0 3px">${esc(cat)}</div>
    ${list.map((m) => `
      <button type="button" class="node ${m.id === active?.id ? "selected" : ""}" aria-pressed="${m.id === active?.id}" data-mat-id="${m.id}" style="cursor:pointer;padding:3px 6px;display:flex;align-items:center;gap:6px;width:100%;text-align:left">
        <span style="width:12px;height:12px;border-radius:50%;background:${m.color};border:1px solid #455a6f;display:inline-block;flex-shrink:0"></span>
        <span class="label" style="flex:1">${esc(m.nameZh)}</span>
        <span style="font-size:10px;color:#6c7b8a">${m.density}</span>
      </button>
    `).join("")}
  `).join("");
  body.appendChild(makeAdvGroup("工程材料", `<div style="max-height:200px;overflow-y:auto">${listHtml}</div>`));
  body.querySelector("[data-mat-id][aria-pressed=true]")?.scrollIntoView({ block: "nearest" });

  if (active) {
    body.appendChild(makeAdvGroup(active.nameZh, `
      <div class="pm-row"><label>金属度</label><span>${active.metalness}</span></div>
      <div class="pm-row"><label>粗糙度</label><span>${active.roughness}</span></div>
      ${active.clearcoat ? `<div class="pm-row"><label>清漆</label><span>${active.clearcoat}</span></div>` : ""}
      ${active.ior ? `<div class="pm-row"><label>透射率</label><span>${Math.round((active.transmission ?? 0)*100)}%</span></div>
      <div class="pm-row"><label>折射率</label><span>${active.ior}</span></div>` : ""}
      <div class="pm-row"><label>密度</label><span>${active.density} kg/m³</span></div>
      ${active.yieldStrengthMpa ? `<div class="pm-row"><label>屈服强度</label><span>${active.yieldStrengthMpa} MPa</span></div>` : ""}
      ${active.tensileStrengthMpa ? `<div class="pm-row"><label>抗拉强度</label><span>${active.tensileStrengthMpa} MPa</span></div>` : ""}
      <div class="pm-row"><label>弹性模量</label><span>${active.elasticModulusGpa} GPa</span></div>
      <div class="pm-row"><label>热导率</label><span>${active.thermalConductivity} W/(m·K)</span></div>
      <div style="display:flex;gap:6px;margin-top:8px">
        <button type="button" class="pm-btn" id="mat-apply-btn" style="flex:1">应用材质</button>
        <button type="button" class="pm-btn" id="mat-clear-btn">清除材质</button>
      </div>
    `));
  }

  body.querySelector<HTMLSelectElement>("#mat-target")?.addEventListener("change", (e) => handlers.setTargetBody((e.target as HTMLSelectElement).value));
  body.querySelectorAll<HTMLElement>("[data-mat-id]").forEach((el) => el.addEventListener("click", () => handlers.select(el.dataset.matId!)));
  const doApply = () => { if (active) handlers.apply(active.id, targetBodyId); };
  wrap.querySelector("#mat-apply")!.addEventListener("click", doApply);
  body.querySelector("#mat-apply-btn")?.addEventListener("click", doApply);
  body.querySelector("#mat-clear-btn")?.addEventListener("click", () => handlers.clear(targetBodyId));
  wrap.querySelector("#mat-close")!.addEventListener("click", handlers.close);
}

// --- Draft Analysis PropertyManager ---

export function renderDraftAnalysisPanel(
  host: HTMLElement,
  pullDir: Vec3,
  requiredAngle: number,
  result: DraftAnalysisResult | null,
  handlers: {
    update: (pullDir: Vec3, requiredAngle: number) => void;
    run: () => void;
    close: () => void;
  },
) {
  host.replaceChildren();
  const wrap = document.createElement("div");
  wrap.className = "property";
  wrap.innerHTML = `
    <div class="pm-head">
      <div class="pm-title-row">
        <strong>拔模分析 (Draft Analysis)</strong>
        <div class="pm-actions">
          <button type="button" class="iconbtn ok" id="da-run" title="重新计算">✓</button>
          <button type="button" class="iconbtn cancel" id="da-close" title="关闭并清除着色">✕</button>
        </div>
      </div>
    </div>
    <div class="pm-body" id="da-body"></div>
  `;
  host.appendChild(wrap);
  const body = wrap.querySelector<HTMLElement>("#da-body")!;

  body.appendChild(makeAdvGroup("拔模方向与基准角", `
    <div class="pm-row"><label>拔模方向</label>
      <div class="pm-seg">
        <button type="button" data-pdir="0,1,0" class="${pullDir.y > 0.5 ? "on" : ""}">+Y</button>
        <button type="button" data-pdir="0,-1,0" class="${pullDir.y < -0.5 ? "on" : ""}">-Y</button>
        <button type="button" data-pdir="0,0,1" class="${pullDir.z > 0.5 ? "on" : ""}">+Z</button>
        <button type="button" data-pdir="1,0,0" class="${pullDir.x > 0.5 ? "on" : ""}">+X</button>
      </div>
    </div>
    <div class="pm-row"><label>拔模基准角</label><input type="number" id="da-ang" value="${requiredAngle}" step="0.5" min="0.1" max="45"/><span class="unit">°</span></div>
  `));

  if (result) {
    body.appendChild(makeAdvGroup("面分类结果", `
      <div class="pm-row"><label style="display:flex;align-items:center;gap:5px"><span style="width:10px;height:10px;background:#22b14c;display:inline-block"></span>正拔模</label><span>${result.positiveCount} 面 (${result.positiveArea.toFixed(1)} mm²)</span></div>
      <div class="pm-row"><label style="display:flex;align-items:center;gap:5px"><span style="width:10px;height:10px;background:#f9c716;display:inline-block"></span>需要拔模</label><span>${result.requiresDraftCount} 面 (${result.requiresDraftArea.toFixed(1)} mm²)</span></div>
      <div class="pm-row"><label style="display:flex;align-items:center;gap:5px"><span style="width:10px;height:10px;background:#e53935;display:inline-block"></span>负拔模</label><span>${result.negativeCount} 面 (${result.negativeArea.toFixed(1)} mm²)</span></div>
      <div style="max-height:180px;overflow-y:auto;margin-top:6px;font-size:11px">
        ${result.faces.slice(0, 40).map((f) => {
          const col = f.status === "positive" ? "#22b14c" : f.status === "negative" ? "#e53935" : "#d4a106";
          return `<div style="display:flex;justify-content:space-between;padding:2px 0;border-bottom:1px solid #e5ebf0">
            <span style="color:${col};font-weight:600">${esc(String(f.topoId))}</span>
            <span>${f.angleDeg.toFixed(2)}°</span>
          </div>`;
        }).join("")}
      </div>
    `));
  }

  body.querySelectorAll<HTMLButtonElement>("[data-pdir]").forEach((b) => {
    b.addEventListener("click", () => {
      const [x, y, z] = b.dataset.pdir!.split(",").map(Number);
      handlers.update({ x: x!, y: y!, z: z! }, requiredAngle);
      handlers.run();
    });
  });
  body.querySelector<HTMLInputElement>("#da-ang")?.addEventListener("change", (e) => {
    const raw = Number((e.target as HTMLInputElement).value);
    const clamped = Number.isFinite(raw) ? Math.max(0.1, Math.min(45, raw)) : requiredAngle;
    handlers.update(pullDir, clamped);
    handlers.run();
  });
  wrap.querySelector("#da-run")!.addEventListener("click", handlers.run);
  wrap.querySelector("#da-close")!.addEventListener("click", handlers.close);
}
