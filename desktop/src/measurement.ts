import type { DatumView, MeasureRef, MeasureResult, Vec3 } from "./mygo";
import type { MeasureResultUI } from "./ui";

// Generated numeric bindings may supply zero even when the field is omitted.
// Display only quantities that are defined for the actual selection.
export function measurementFields(r: MeasureResult): MeasureResultUI {
  const base = { summary: r.label };
  const clean = (d = 0) => Math.abs(d) < 1e-10 ? 0 : d;
  const position = r.center && {x:clean(r.center.x), y:clean(r.center.y), z:clean(r.center.z)};
  switch (r.kind) {
    case "axis":
    case "point": return { ...base, position };
    case "edge": return { ...base, length:r.length };
    case "arc": return { ...base, length:r.length, radius:r.radius, position, showCenter:true };
    case "face": return { ...base, area:r.area, areaBasis:r.areaBasis, perimeter:r.basis==="occt" ? r.perimeter ?? 0 : undefined, radius:r.radius || undefined, majorRadius:r.majorRadius || undefined, coneAngle:r.halfAngleDeg ? 2*Math.abs(r.halfAngleDeg) : undefined };
    case "plane": return { ...base, position };
    case "face-angle": return { ...base, angle:r.angle };
    case "axis-axis":
    case "axis-plane":
    case "axis-edge":
    case "face-face":
    case "edge-edge":
    case "distance":
      return { ...base, distance:clean(r.distance), dx:clean(r.dx), dy:clean(r.dy), dz:clean(r.dz), angle:r.kind === "distance" ? undefined : clean(r.angle) };
    default: return base;
  }
}

// Measurement points are in the reporting frame. Project their world-space
// counterparts to draw the same witness segment as the returned distance.
export function worldPoint(p: Vec3, frame?: Pick<DatumView,"pos"|"xdir"|"ydir">): Vec3 {
  if (!frame) return p;
  const {pos:o,xdir:x,ydir:y} = frame;
  const z = {x:x.y*y.z-x.z*y.y, y:x.z*y.x-x.x*y.z, z:x.x*y.y-x.y*y.x};
  const at = (k:keyof Vec3) => o[k]+p.x*x[k]+p.y*y[k]+p.z*z[k];
  return { x:at("x"), y:at("y"), z:at("z") };
}

export function worldWitnesses(points?: Vec3[], frame?: Pick<DatumView,"pos"|"xdir"|"ydir">): Vec3[] {
  if (!points || points.length !== 2) return [];
  return frame ? points.map(p => worldPoint(p, frame)) : points;
}

export type MeasureChoice = {label: string; ref: MeasureRef};
export type MeasureRow = {label: string; mode: string; options: {id: string; label: string}[]};

// Use persistent IDs for repeated picks of a face. The cursor position and
// mode can change without changing the selected object.
export function sameMeasureTarget(a: MeasureRef, b: MeasureRef) {
  if (a.kind !== b.kind || a.componentId !== b.componentId) return false;
  const key = (r: MeasureRef) => r.face?.topoId || r.edge?.topoId || r.id;
  if (key(a) || key(b)) return key(a) === key(b);
  return JSON.stringify({...a,mode:undefined}) === JSON.stringify({...b,mode:undefined});
}

export function measurementRows(items: MeasureChoice[]): MeasureRow[] {
  const trimmed = items.some(({ref}) => ref.mode === "trimmed");
  return items.map(({label, ref}) => {
    const curve = ref.edge?.curveKind;
    const round = curve === "arc" || curve === "circle";
    const section = !!ref.edge?.topoId && (curve === "ellipse" || curve === "ellipseArc");
    const surface = ref.face?.surfaceKind;
    const axial = surface === "cylinder" || surface === "cone" || surface === "torus";
    const options = [{id:"geometry", label: ref.kind === "face" ? (surface === "plane" ? "支撑平面" : "面") : section ? "椭圆截线" : round ? "圆边" : "边线"}];
    if (surface === "sphere" || surface === "torus") options.push({id:"center",label:surface === "sphere" ? "球心" : "圆环中心"});
    if (surface === "cone") options.push({id:"apex",label:"锥顶"});
    if (round) options.push({id:"center",label:"圆心"});
    if (section) options.push({id:"center",label:"椭圆中心"}, {id:"axis",label:"截面法轴"});
    if (round || curve === "line" || axial) options.push({id:"axis",label:curve === "line" ? "延长线" : "轴线"});
    if (ref.face?.topoId || ref.edge?.topoId && (!round || items.length === 2 || trimmed)) {
      options.push({id:"trimmed", label:"实际边界 (OCCT)"});
    }
    const mode = ref.mode || (items.length === 2 && axial && !trimmed ? "axis" : "geometry");
    return {label,mode,options};
  });
}
