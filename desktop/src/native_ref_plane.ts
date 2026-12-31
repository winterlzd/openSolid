import type { Snapshot, Vec3 } from "./mygo";
import { planeMethods, switchPlaneMethod, type PlaneDraft, type PlaneMethod } from "./ref_plane";
import { referencePlanes, referencePoints, withCurrentReference, type ReferenceOption } from "./ref_options";
import { fromUserUnit, type UnitSystem } from "./ui_values";

type Supports = Pick<Snapshot, "refPlanes" | "refAxes" | "datums">;

// Native widgets accept scalar fields, with optional ID/label choices. Keep
// the document guards, topology references and inactive modes in the draft.
export function nativePlaneFields(d: PlaneDraft, snap: Supports, units: UnitSystem) {
  const fields: Record<string, unknown> = { name: d.name };
  const choices: Record<string, ReferenceOption[]> = {};
  const length = (v: number) => v / fromUserUnit(1, units);
  const select = (key: string, value = "", options: ReferenceOption[]) => {
    fields[key] = value;
    choices[key] = withCurrentReference(value, options);
  };
  const vector = (prefix: string, point: Vec3, normal = false) => {
    for (const k of ["x","y","z"] as const) fields[prefix+k] = normal ? point[k] : length(point[k]);
  };
  const planes = referencePlanes(snap, [d.base, d.secondId], d.id);
  select("planeMethod", d.method, Object.entries(planeMethods).map(([id, label]) => ({ id, label })));
  if (["offset","parallel","angle","midplane"].includes(d.method)) {
    select("planeBase", d.baseFace ? "" : d.base, d.baseFace ? [{ id:"", label:"实体面" }, ...planes] : planes);
  }
  if (d.method === "parallel" || d.method === "threePoint") {
    const points = referencePoints(snap);
    for (let i = 0; i < (d.method === "parallel" ? 1 : 3); i++) {
      select("planePoint" + (i+1), d.pointIds[i], points);
    }
  }
  switch (d.method) {
    case "offset": case "parallel":
      fields.planeOffset = length(d.offset);
      if (!d.id) fields.planeCount = d.count;
      break;
    case "midplane": {
      const others = planes.filter(p => p.id !== d.base);
      if (d.points.length === 2 && !d.secondId) others.unshift({ id:"", label:"固定平面" });
      select("planeSecond", d.secondId, others);
      break;
    }
    case "angle": {
      const axes = [{ id:"", label:"基面的 X 轴" }];
      if (d.axisRef) axes.push({ id:"@edge", label:"实体边线" });
      for (const ax of snap.refAxes ?? []) if (!ax.error) axes.push({ id:ax.id, label:ax.name });
      select("planeAxis", d.axisRef ? "@edge" : d.secondId, axes);
      fields.planeAngle = d.angle;
      break;
    }
    case "fixedThree":
      d.points.forEach((p,i) => vector("plane"+"ABC"[i], p));
      break;
    case "normal":
      vector("axisO", d.origin);
      vector("planeN", d.normal, true);
      break;
  }
  if (d.method !== "midplane") fields.flip = !!d.flip;
  return { fields, choices };
}

export function nativePlanePatch(d: PlaneDraft, key: string, v: unknown, units: UnitSystem): Partial<PlaneDraft> {
  const value = String(v);
  switch (key) {
    case "name": return { name: value };
    case "planeMethod": return Object.hasOwn(planeMethods, value) ? switchPlaneMethod(d, value as PlaneMethod) : {};
    case "planeBase": return !value && d.baseFace ? {} : { base: value, baseFace: undefined, useSecond: true };
    case "planeSecond": return { secondId: value, useSecond: false };
    case "planeAxis": return value === "@edge" ? {} : { secondId: value, axisRef: undefined };
    case "planeOffset": return { offset: fromUserUnit(Number(v), units) };
    case "planeCount": return { count: Number(v) };
    case "planeAngle": return { angle: Number(v) };
    case "flip": return { flip: !!v };
  }
  if (/^planePoint[123]$/.test(key)) {
    const i = Number(key.at(-1)) - 1;
    const pointIds = d.pointIds.slice();
    pointIds[i] = value;
    return { pointIds, activePoint: (i+1)%3 };
  }
  const coord = key.at(-1)!;
  if (/^planeN[xyz]$/.test(key)) return { normal: { ...d.normal, [coord]: Number(v) } };
  if (/^axisO[xyz]$/.test(key)) return { origin: { ...d.origin, [coord]: fromUserUnit(Number(v), units) } };
  if (/^plane[ABC][xyz]$/.test(key)) {
    const i = "ABC".indexOf(key.at(-2)!);
    const points = d.points.slice();
    points[i] = { ...points[i]!, [coord]: fromUserUnit(Number(v), units) };
    return { points };
  }
  return {};
}
