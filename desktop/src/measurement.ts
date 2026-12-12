import type { DatumView, MeasureResult, Vec3 } from "./mygo";
import type { MeasureResultUI } from "./ui";

// Generated numeric bindings may supply zero even when the field is omitted.
// Display only quantities that are defined for the actual selection.
export function measurementFields(r: MeasureResult): MeasureResultUI {
  const base = { summary: r.label };
  switch (r.kind) {
    case "point": return { ...base, position: r.center };
    case "edge": return { ...base, length:r.length };
    case "arc": return { ...base, length:r.length, radius:r.radius, position:r.center, showCenter:true };
    case "face": return { ...base, area:r.area, radius:r.radius || undefined };
    case "plane": return { ...base, position:r.center };
    case "face-angle": return { ...base, angle:r.angle };
    case "face-face":
    case "edge-edge":
    case "distance":
      return { ...base, distance:r.distance ?? 0, dx:r.dx ?? 0, dy:r.dy ?? 0, dz:r.dz ?? 0, angle:r.kind === "distance" ? undefined : r.angle ?? 0 };
    default: return base;
  }
}

// Measurement points are in the reporting frame. Project their world-space
// counterparts to draw the same witness segment as the returned distance.
export function worldWitnesses(points?: Vec3[], frame?: Pick<DatumView,"pos"|"xdir"|"ydir">): Vec3[] {
  if (!points || points.length !== 2) return [];
  if (!frame) return points;
  const {pos:o,xdir:x,ydir:y} = frame;
  const z = {x:x.y*y.z-x.z*y.y, y:x.z*y.x-x.x*y.z, z:x.x*y.y-x.y*y.x};
  return points.map(p => {
    const at = (k:keyof Vec3) => o[k]+p.x*x[k]+p.y*y[k]+p.z*z[k];
    return { x:at("x"), y:at("y"), z:at("z") };
  });
}
