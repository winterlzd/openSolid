import type { Snapshot } from "./mygo";
import { isStandardPlane, planeName, standardPlanes } from "./standard_planes";

export type ReferenceOption = { id: string; label: string };

export function referencePoints(snap: Pick<Snapshot, "datums">): ReferenceOption[] {
  return (snap.datums ?? []).filter(p => p.kind === "refPoint" && !p.error)
    .map(p => ({ id: p.id, label: p.name }));
}

export function referencePlanes(snap: Pick<Snapshot, "refPlanes">, selected: (string | undefined)[], omit?: string) {
  const rows: ReferenceOption[] = standardPlanes().map(id => ({ id, label: planeName(id) }));
  for (const key of selected) {
    if (isStandardPlane(key) && !rows.some(p => p.id === key)) rows.push({ id: key, label: planeName(key) });
  }
  for (const p of snap.refPlanes ?? []) if (p.id !== omit && !p.error) rows.push({ id: p.id, label: p.name });
  return rows;
}

export function withCurrentReference(value: string, choices: ReferenceOption[]) {
  if (choices.some(c => c.id === value)) return choices;
  return [{ id: value, label: value ? "原引用 · " + value : "请选择…" }, ...choices];
}
