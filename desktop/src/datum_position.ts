import type { DatumInput } from "./mygo";

export type EdgePosition = "fraction" | "start" | "end";
export function edgePosition(d: DatumInput): EdgePosition {
  return d.distance == null ? "fraction" : d.fromEnd ? "end" : "start";
}

// Switching the reference end retains the dimension. Converting to/from
// a fraction preserves a valid interior point on the current edge.
export function positionFields(d: DatumInput, mode: EdgePosition, length?: number): Pick<DatumInput,"fraction"|"distance"|"fromEnd"> {
  const L = length && length > 0 && Number.isFinite(length) ? length : 0;
  if (mode === "fraction") {
    let t = d.fraction ?? 0.5;
    if (d.distance != null && d.distance > 0 && d.distance < L) t = d.fromEnd ? 1 - d.distance / L : d.distance / L;
    return { fraction: t, distance: undefined, fromEnd: undefined };
  }
  const fromEnd = mode === "end";
  const f = d.fraction ?? 0.5;
  const ratio = f > 0 && f < 1 ? (fromEnd ? 1-f : f) : 0.5;
  return { fraction: undefined, distance: d.distance ?? (L ? ratio * L : 1), fromEnd };
}
