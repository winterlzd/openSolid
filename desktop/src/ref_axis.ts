import type { EdgeRef, RefAxisInput, RefAxisView, Snapshot, Vec3 } from "./mygo";
import type { SelectionItem } from "./viewport";
import { referencePlanes, referencePoints, withCurrentReference, type ReferenceOption as Choice } from "./ref_options";
import { fromUserUnit, type UnitSystem } from "./ui_values";

export const axisMethods = {
  pointPair: "两个参考点",
  vertexPair: "两个实体顶点",
  pointNormal: "过点垂直于平面",
  twoPlane: "两平面交线",
  edge: "实体边线",
  dir: "原点与方向",
} as const;

export type AxisMethod = keyof typeof axisMethods;
type AxisDocument = Pick<Snapshot, "docId" | "revision" | "datums" | "refPlanes">;
export interface AxisDraft {
  docId: string;
  revision: number;
  id?: string;
  name: string;
  method: AxisMethod;
  pointIds: [string, string];
  vertexPicks: [EdgeRef | undefined, EdgeRef | undefined];
  planes: [string, string];
  edgeId: string;
  origin: Vec3;
  dir: Vec3;
  flip: boolean;
  activeSlot: number;
}

function vertexPosition(pick?: EdgeRef) {
  if (!pick?.topoId) return;
  return pick.endpoint === "start" ? pick.a : pick.endpoint === "end" ? pick.b : undefined;
}

// Signed distance from the first point to the direction point. The dashed
// portion of a reversed axis still needs to reach its original second point.
export function axisPreviewSpan(row: RefAxisView, points?: Snapshot["datums"]): number {
  if (row.input?.kind !== "pointPair" && row.input?.kind !== "vertexPair") return 0;
  const second = row.input.pointIds?.[1];
  const pos = row.input.kind === "vertexPair" ? vertexPosition(row.input.vertexPicks?.[1])
    : second && points?.find(p => p.kind === "refPoint" && p.id === second && !p.error)?.pos;
  if (!pos) return 0;
  const length = Math.hypot(pos.x - row.origin.x, pos.y - row.origin.y, pos.z - row.origin.z);
  if (!Number.isFinite(length)) return 0;
  return row.input.flip ? -length : length;
}

function zero(): Vec3 { return { x: 0, y: 0, z: 0 }; }

export function newAxisDraft(snap: AxisDocument, selection: SelectionItem[], axis?: RefAxisView): AxisDraft {
  const current = axis?.input;
  const picked = current ? [] : selection.filter(p => p.kind === "refPoint").map(p => p.id);
  const base = current ? [] : selection.filter(p => p.kind === "plane" && p.planeKey).map(p => p.planeKey!);
  const vertices = current ? [] : selection.filter(p => p.kind === "vertex" && p.point);
  const vertexPicks: AxisDraft["vertexPicks"] = [vertices[0]?.edgeRef, vertices[1]?.edgeRef];
  const a = vertices[0]?.point, b = vertices[1]?.point;
  const candidates = referencePoints(snap);
  const first = current?.pointIds?.[0] ?? picked[0] ?? candidates[0]?.id ?? "";
  const second = current?.pointIds?.[1] ?? picked[1] ?? candidates.find(p => p.id !== first)?.id ?? "";
  const plane = current?.plane1 || base[0] || "Front";
  const method: AxisMethod = current?.kind && Object.hasOwn(axisMethods, current.kind) ? current.kind as AxisMethod
    : vertices.length ? "vertexPair"
    : picked.length >= 2 ? "pointPair" : picked.length === 1 ? "pointNormal"
    : base.length ? "twoPlane" : first ? (second ? "pointPair" : "pointNormal") : "twoPlane";
  return {
    docId: snap.docId, revision: snap.revision, id: axis?.id, name: axis?.name ?? "", method,
    pointIds: [first, second], planes: [plane, current?.plane2 || base[1] || (plane === "Front" ? "Top" : "Front")],
    edgeId: current?.edgeId ?? "", flip: !!current?.flip,
    vertexPicks,
    origin: axis ? { ...axis.origin } : a ? { ...a } : zero(),
    dir: axis ? { ...axis.dir } : a && b ? { x: b.x-a.x, y: b.y-a.y, z: b.z-a.z } : { ...zero(), z: 1 },
    activeSlot: method === "vertexPair" ? (vertexPosition(vertexPicks[0]) && !vertexPosition(vertexPicks[1]) ? 1 : 0)
      : method === "twoPlane" && base.length === 1 ? 1 : 0,
  };
}

// Do not send stale coordinates or references from inactive methods. A direction
// supplied alongside a linked construction would over-constrain the next edit.
export function axisInput(d: AxisDraft): RefAxisInput {
  const input: RefAxisInput = { id: d.id, name: d.name, kind: d.method, origin: zero(), dir: zero() };
  switch (d.method) {
    case "vertexPair": {
      const [a, b] = d.vertexPicks;
      return { ...input, vertexPicks: a && b && vertexPosition(a) && vertexPosition(b) ? [a, b] : undefined, flip: d.flip };
    }
    case "pointPair": return { ...input, pointIds: d.pointIds.slice(), flip: d.flip };
    case "pointNormal": return { ...input, pointIds: [d.pointIds[0]], plane1: d.planes[0], flip: d.flip };
    case "twoPlane": return { ...input, plane1: d.planes[0], plane2: d.planes[1] };
    case "edge": return { ...input, edgeId: d.edgeId };
    case "dir": return { ...input, origin: { ...d.origin }, dir: { ...d.dir } };
  }
}

export function axisPick(d: AxisDraft, item: SelectionItem): Partial<AxisDraft> | undefined {
  if (item.kind === "refPoint" && (d.method === "pointPair" || d.method === "pointNormal")) {
    return axisFieldPatch(d, d.method === "pointPair" && d.activeSlot === 1 ? "axisPoint2" : "axisPoint1", item.id);
  }
  if (item.kind === "plane" && item.planeKey && (d.method === "twoPlane" || d.method === "pointNormal")) {
    return axisFieldPatch(d, d.method === "twoPlane" && d.activeSlot === 1 ? "axisPlane2" : "axisPlane1", item.planeKey);
  }
  if (d.method === "vertexPair" && item.kind === "vertex" && vertexPosition(item.edgeRef)) {
    const vertexPicks: AxisDraft["vertexPicks"] = [...d.vertexPicks];
    vertexPicks[d.activeSlot] = item.edgeRef;
    return { vertexPicks, activeSlot: d.activeSlot === 1 ? 0 : 1 };
  }
  if (d.method === "edge" && item.kind === "edge") {
    const edgeId = item.topoId || item.edgeRef?.topoId;
    if (edgeId) return { edgeId };
  }
}

type AxisField = { key: string; label: string; value: string | number | boolean; choices?: Choice[]; length?: boolean };

// The native shell and the web panel use the same values, including unavailable
// references. Never silently substitute the first valid datum when reopening.
export function axisFields(d: AxisDraft, snap: AxisDocument, units: UnitSystem): AxisField[] {
  const rows: AxisField[] = [{ key: "name", label: "名称", value: d.name }];
  function select(key: string, label: string, value: string, choices: Choice[]) {
    rows.push({ key, label, value, choices: withCurrentReference(value, choices) });
  }
  select("axisMethod", "定义方式", d.method, Object.entries(axisMethods).map(([id, label]) => ({ id, label })));
  if (d.method === "pointPair" || d.method === "pointNormal") {
    const choices = referencePoints(snap);
    select("axisPoint1", "原点", d.pointIds[0], choices);
    if (d.method === "pointPair") select("axisPoint2", "方向点", d.pointIds[1], choices);
  }
  if (d.method === "twoPlane" || d.method === "pointNormal") {
    const planes = referencePlanes(snap, d.planes);
    select("axisPlane1", "基准面", d.planes[0], planes);
    if (d.method === "twoPlane") select("axisPlane2", "第二参考", d.planes[1], planes);
  }
  if (d.method === "vertexPair") {
    select("axisVertex", "拾取顶点", String(d.activeSlot), [
      { id: "0", label: vertexPosition(d.vertexPicks[0]) ? "起始顶点（已选）" : "起始顶点（待选）" },
      { id: "1", label: vertexPosition(d.vertexPicks[1]) ? "方向顶点（已选）" : "方向顶点（待选）" },
    ]);
  }
  if (d.method === "edge") select("axisEdge", "实体边线", d.edgeId, [{ id: d.edgeId, label: d.edgeId || "请选择…" }]);
  if (d.method === "pointPair" || d.method === "pointNormal" || d.method === "vertexPair") rows.push({ key: "flip", label: "反向", value: d.flip });
  if (d.method === "dir") {
    for (const length of [true, false]) for (const k of ["x", "y", "z"] as const) {
      const value = length ? d.origin[k] / fromUserUnit(1, units) : d.dir[k];
      rows.push({ key: (length ? "axisO" : "axisD") + k, label: (length ? "原点 " : "方向 ") + k.toUpperCase(), value, length });
    }
  }
  return rows;
}

export function axisFieldPatch(d: AxisDraft, key: string, v: unknown, units: UnitSystem = "MMGS"): Partial<AxisDraft> {
  const value = String(v);
  switch (key) {
    case "name": return { name: value };
    case "axisMethod": return Object.hasOwn(axisMethods, value) ? { method: value as AxisMethod, activeSlot: 0, flip: false } : {};
    case "axisVertex": return value === "0" || value === "1" ? { activeSlot: Number(value) } : {};
    case "axisPoint1": return { pointIds: [value, d.pointIds[1]], activeSlot: 1 };
    case "axisPoint2": return { pointIds: [d.pointIds[0], value], activeSlot: 0 };
    case "axisPlane1": return { planes: [value, d.planes[1]], activeSlot: 1 };
    case "axisPlane2": return { planes: [d.planes[0], value], activeSlot: 0 };
    case "flip": return { flip: !!v };
  }
  if (/^axis[OD][xyz]$/.test(key)) {
    const coord = key.at(-1)!;
    return key.startsWith("axisO") ? { origin: { ...d.origin, [coord]: fromUserUnit(Number(v), units) } }
      : { dir: { ...d.dir, [coord]: Number(v) } };
  }
  return {};
}

export function axisHint(d: AxisDraft) {
  switch (d.method) {
    case "vertexPair": return "依次拾取两个实体顶点。确认后会新建两个隐藏的参考点，轴随顶点更新。";
    case "pointPair": return d.flip ? "原点不变，箭头背离方向点。虚线标出方向点所在的一侧。" : "从原点指向方向点，移动参考点时轴随之更新。";
    case "pointNormal": return d.flip ? "基准轴通过参考点，方向与所选平面的法向相反。" : "基准轴通过参考点，方向沿所选平面的法向。";
    case "edge": return "在视口选择直边或圆弧，圆弧使用中心轴。";
    case "twoPlane": return "依次选择两个不平行的基准面。";
    default: return "输入全局坐标和非零方向向量。";
  }
}

export function patternAxes(snap: Pick<Snapshot, "refAxes">, selected?: string) {
  const choices = (snap.refAxes ?? []).filter(a => !a.error).map(a => ({ id: a.id, label: a.name }));
  if (selected && !choices.some(a => a.id === selected)) choices.unshift({ id: selected, label: "原引用 · " + selected });
  return choices;
}

export function patternAxisPatch(id: string) {
  const base = { axisRef: undefined, axisEntityId: "" };
  if (id === "x" || id === "y" || id === "z") return { ...base, axis: id, refAxisId: undefined } as const;
  return { ...base, refAxisId: id || undefined };
}
