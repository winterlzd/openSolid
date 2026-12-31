import type { RefPlaneInput, Snapshot, Vec3 } from "./mygo";
import type { SelectionItem } from "./viewport";

export const planeMethods = {
  offset: "等距偏移",
  parallel: "过参考点平行",
  threePoint: "三个参考点",
  midplane: "两面中间面",
  angle: "按角度旋转",
  normal: "点与法向量",
  fixedThree: "三点坐标",
} as const;

export type PlaneMethod = keyof typeof planeMethods;
export interface PlaneDraft extends RefPlaneInput {
  method: PlaneMethod;
  docId: string;
  revision: number;
  count: number;
  pointIds: string[];
  points: Vec3[];
  activePoint: number;
  useSecond: boolean;
}

const zero = (): Vec3 => ({ x: 0, y: 0, z: 0 });
const defaultTriangle = (): Vec3[] => [zero(), { ...zero(), x: 10 }, { ...zero(), y: 10 }];
const zAxis = (): Vec3 => ({ ...zero(), z: 1 });

export function newPlaneDraft(snap: Pick<Snapshot, "docId" | "revision">, selection: SelectionItem[], saved?: RefPlaneInput): PlaneDraft {
  const sources = saved ? [] : selection;
  const pointIds = saved?.pointIds?.slice() ?? sources.filter(it => it.kind === "refPoint").map(it => it.id).slice(0, 3);
  const planes = sources.filter(it => it.kind === "plane" && it.planeKey);
  const face = sources.find(it => it.kind === "face" && it.faceRef);
  const baseFace = saved?.baseFace ?? (face?.faceRef ? { ...face.faceRef, topoId: face.topoId ?? face.faceRef.topoId } : undefined);
  const method: PlaneMethod = saved?.kind === "threePoint" ? (pointIds.length ? "threePoint" : "fixedThree")
    : saved?.kind === "normal" || saved?.kind === "angle" || saved?.kind === "midplane" ? saved.kind
    : pointIds.length >= 2 ? "threePoint" : pointIds.length ? "parallel" : planes.length > 1 ? "midplane" : "offset";
  return {
    docId: snap.docId, revision: snap.revision, method, id: saved?.id, name: saved?.name ?? "",
    base: baseFace ? "" : saved?.base || planes[0]?.planeKey || "Front",
    baseFace, axisRef: saved?.axisRef, secondId: saved?.secondId ?? planes[1]?.planeKey,
    count: 1, useSecond: false, pointIds, activePoint: pointIds.length % 3,
    offset: saved?.offset ?? (method === "offset" ? 20 : 0), angle: saved?.angle ?? 45, flip: !!saved?.flip,
    points: saved?.points?.map(pt => ({ ...pt })) ?? defaultTriangle(),
    origin: method === "normal" ? { ...saved?.points?.[0] ?? saved?.origin ?? zero() } : zero(),
    normal: method === "normal" ? { ...saved?.points?.[1] ?? saved?.normal ?? zAxis() } : zAxis(),
  };
}

// Only send the active construction. In particular an old axis, face or point
// must never survive a method switch and introduce a hidden dependency.
export function planeInput(d: PlaneDraft): RefPlaneInput {
  const input: RefPlaneInput = {
    id: d.id, name: d.name, kind: d.method, flip: d.flip, offset: 0, angle: 0,
    base: "", origin: zero(), normal: zero(),
  };
  if (d.method === "threePoint") return { ...input, pointIds: [0, 1, 2].map(i => d.pointIds[i] ?? "") };
  if (d.method === "fixedThree") return { ...input, kind: "threePoint", points: d.points };
  if (d.method === "normal") return { ...input, origin: d.origin, normal: d.normal };
  input.base = d.baseFace ? "" : d.base;
  input.baseFace = d.baseFace;
  if (d.method === "angle") return { ...input, angle: d.angle, secondId: d.secondId, axisRef: d.axisRef };
  if (d.method === "midplane") return { ...input, secondId: d.secondId, flip: false,
    points: !d.secondId && d.points.length === 2 ? d.points : undefined };
  input.kind = "offset";
  input.offset = d.offset;
  input.count = d.id ? 1 : d.count;
  if (d.method === "parallel") input.pointIds = [d.pointIds[0] ?? ""];
  return input;
}

export function switchPlaneMethod(d: PlaneDraft, method: PlaneMethod): Partial<PlaneDraft> {
  if (method === d.method) return {};
  return {
    method, secondId: undefined, axisRef: undefined, useSecond: false, count: 1, flip: false,
    offset: method === "parallel" ? 0 : d.offset,
    activePoint: method === "threePoint" && d.pointIds[0] && !d.pointIds[1] ? 1 : 0,
    points: d.points.length === 3 ? d.points : defaultTriangle(),
  };
}

export function planePick(d: PlaneDraft, pick: SelectionItem): Partial<PlaneDraft> | undefined {
  if (pick.kind === "refPoint" && (d.method === "parallel" || d.method === "threePoint" || d.method === "offset")) {
    const slot = d.method === "threePoint" ? d.activePoint : 0;
    const pointIds = d.pointIds.slice();
    pointIds[slot] = pick.id;
    return { ...d.method === "offset" ? switchPlaneMethod(d, "parallel") : {}, pointIds, activePoint: (slot + 1) % 3 };
  }
  if (["fixedThree","threePoint","normal"].includes(d.method)) return;
  if (pick.kind === "plane" && pick.planeKey && pick.planeKey !== d.id) {
    return d.method === "midplane" && d.useSecond
      ? { secondId: pick.planeKey, useSecond: false }
      : { base: pick.planeKey, baseFace: undefined, useSecond: true };
  }
  if (pick.kind === "face" && pick.faceRef) {
    return { base: "", baseFace: { ...pick.faceRef, topoId: pick.topoId ?? pick.faceRef.topoId }, useSecond: true };
  }
  if (pick.kind === "edge" && pick.edgeRef && d.method === "angle") {
    return { axisRef: { ...pick.edgeRef, topoId: pick.topoId ?? pick.edgeRef.topoId }, secondId: undefined };
  }
}

export function validPlaneNumbers(d: PlaneDraft): boolean {
  const input = planeInput(d);
  const n = input.count ?? 1;
  return [input.offset, input.angle, ...[input.normal,input.origin,...input.points ?? []].flatMap(p => [p.x,p.y,p.z])].every(Number.isFinite) &&
    Number.isInteger(n) && n >= 1 && n <= 10;
}
