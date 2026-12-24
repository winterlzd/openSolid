// Shared by property panels without initializing the command/icon registry.
export type UnitSystem = "MMGS" | "CGS" | "MKS" | "IPS";

export const UNIT_SCALE_FROM_MM: Record<UnitSystem, number> = {
  MMGS: 1,
  CGS: 0.1,
  MKS: 0.001,
  IPS: 1 / 25.4,
};

export const UNIT_NAMES: Record<UnitSystem, { label: string; desc: string; len: string }> = {
  MMGS: { label: "MMGS", desc: "毫米、克、秒", len: "mm" },
  CGS: { label: "CGS", desc: "厘米、克、秒", len: "cm" },
  MKS: { label: "MKS", desc: "米、千克、秒", len: "m" },
  IPS: { label: "IPS", desc: "英寸、磅、秒", len: "in" },
};

export function normalizeUnitSystem(u?: string): UnitSystem {
  if (!u) return "MMGS";
  const up = u.toUpperCase();
  if (up === "CM" || up === "CGS") return "CGS";
  if (up === "M" || up === "MKS") return "MKS";
  if (up === "IN" || up === "IPS") return "IPS";
  return "MMGS";
}

export function unitLabel(units: UnitSystem): string {
  return UNIT_NAMES[units].len;
}

export function unitSystemToUnitTag(units: UnitSystem): "mm" | "cm" | "m" | "in" {
  return UNIT_NAMES[units].len as "mm" | "cm" | "m" | "in";
}

export function toUserUnit(mm: number, units: UnitSystem): number {
  const value = mm * UNIT_SCALE_FROM_MM[units];
  const digits = units === "MKS" ? 4 : units === "IPS" ? 3 : 2;
  // Preserve small parameter values when a rounded field is edited again.
  return Math.abs(value) < 10 ** (1 - digits) ? Number(value.toPrecision(7)) : Number(value.toFixed(digits));
}

export function fromUserUnit(val: number, units: UnitSystem): number {
  return val / UNIT_SCALE_FROM_MM[units];
}

export function formatUnitValue(mm: number, units: UnitSystem): string {
  return `${toUserUnit(mm, units)} ${unitLabel(units)}`;
}

export function escapeHTML(s: string): string {
  return s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]!);
}
