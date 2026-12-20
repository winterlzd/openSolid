// MyGo 1.0 emits unknown for types with custom JSON decoders. These are the
// canonical objects sent by Go, independent of legacy document input formats.
function object(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export interface BendRule { mode: string; value: number }

export function bendRule(value: unknown): BendRule {
  if (!object(value) || typeof value.mode !== "string" || typeof value.value !== "number") {
    throw new TypeError("折弯规则数据无效");
  }
  return { mode: value.mode, value: value.value };
}

export interface SurfaceBlendEnd {
  continuity: string;
  side?: string;
  seam?: number;
  reverse?: boolean;
  gain?: number;
}

export function blendEnd(value: unknown): SurfaceBlendEnd {
  if (!object(value) || typeof value.continuity !== "string" ||
      (value.side !== undefined && typeof value.side !== "string") ||
      (value.seam !== undefined && typeof value.seam !== "number") ||
      (value.reverse !== undefined && typeof value.reverse !== "boolean") ||
      (value.gain !== undefined && typeof value.gain !== "number")) {
    throw new TypeError("曲面混接端数据无效");
  }
  return { continuity: value.continuity, side: value.side, seam: value.seam, reverse: value.reverse, gain: value.gain };
}

export interface FinishSpec {
  removal: string;
  parameter: string;
  value: number;
  precision: number;
  lower?: number | null;
  allowance?: number | null;
  process?: string;
  lay?: string;
  allAround?: boolean;
}

export function finishSpec(value: unknown): FinishSpec {
  if (!object(value) || typeof value.removal !== "string" || typeof value.parameter !== "string" ||
      typeof value.value !== "number" || typeof value.precision !== "number" ||
      (value.lower != null && typeof value.lower !== "number") ||
      (value.allowance != null && typeof value.allowance !== "number") ||
      (value.process !== undefined && typeof value.process !== "string") ||
      (value.lay !== undefined && typeof value.lay !== "string") ||
      (value.allAround !== undefined && typeof value.allAround !== "boolean")) {
    throw new TypeError("表面粗糙度数据无效");
  }
  const { removal, parameter, precision, lower, allowance, process, lay, allAround } = value;
  return { removal, parameter, value: value.value, precision, lower, allowance, process, lay, allAround };
}
