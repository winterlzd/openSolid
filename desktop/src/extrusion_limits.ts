import type { FeatureDraft } from "./ui";
import type { FeatureInput } from "./mygo";

// Stored files may use "both" or "twoDir". Direction 2 is a separate
// checkbox on the blind extrusion panel, never a second termination.
export function extrusionMode(d: FeatureDraft): string {
  if (d.endCondition === "twoDir" || d.endCondition === "both") return "blind";
  return d.endCondition || (d.midplane ? "midplane" : d.through ? "through" : "blind");
}

export function twoDirections(d: FeatureDraft): boolean {
  return extrusionMode(d) === "blind" && (d.both || d.endCondition === "twoDir" || d.endCondition === "both");
}

export function extrusionTarget(d: FeatureDraft): "vertex" | "face" | null {
  if (d.kind !== "extrude") return null;
  if (d.endCondition === "upToVertex") return "vertex";
  return d.endCondition === "upToSurface" || d.endCondition === "offsetFromSurface" ? "face" : null;
}

export function pickingLimit(d: FeatureDraft) {
  return d.activeSlot === "profiles" && !d.thin ? null : extrusionTarget(d);
}

export function missingLimit(d: FeatureDraft): boolean {
  const kind = extrusionTarget(d);
  if (!kind || d.targetFaces?.length === 1) return false;
  return kind !== "vertex" || !d.targetVertex;
}

export function changeExtrusionEnd(d: FeatureDraft, endCondition: string): Partial<FeatureDraft> {
  const offset = endCondition === "offsetFromSurface";
  const wasOffset = d.endCondition === "offsetFromSurface";
  const next = extrusionTarget({ ...d, endCondition });
  const keep = !!next && next === extrusionTarget(d);
  return {
    endCondition, midplane: endCondition === "midplane", through: endCondition === "through",
    both: false, depth2: undefined, draft2: 0,
    activeSlot: next ? "limit" : "sketch",
    targetFaces: keep ? d.targetFaces : undefined,
    targetVertex: keep && next === "vertex" ? d.targetVertex : undefined,
    // An offset is a signed distance along the end plane's normal.
    // Never reuse a blind depth as a clearance (or vice versa).
    depth: offset ? (wasOffset ? d.depth : 0) : wasOffset ? d.blindDepth ?? 20 :
      d.depth > 0 ? d.depth : 20,
    blindDepth: offset && !wasOffset && d.depth > 0 ? d.depth : d.blindDepth,
  };
}

export function changeSecondDirection(d: FeatureDraft, both: boolean): Partial<FeatureDraft> {
  return {
    ...changeExtrusionEnd(d, "blind"),
    endCondition: both ? "twoDir" : "blind", both,
    depth2: both ? d.depth2 || d.depth || 10 : undefined,
    draft2: both ? d.draft2 ?? 0 : 0,
  };
}

// Strip inactive controls from both preview and commit. A live endpoint
// pick replaces a saved limit. The kernel verifies it and assigns a name.
export function extrusionInput(d: FeatureDraft): Partial<FeatureInput> {
  if (d.kind !== "extrude") return {};
  const both = twoDirections(d);
  const target = extrusionTarget(d);
  const endCondition = both ? "twoDir" : extrusionMode(d);
  const targetVertex = target === "vertex" ? d.targetVertex : undefined;
  return {
    both, endCondition, through: endCondition === "through", midplane: endCondition === "midplane",
    depth2: both ? d.depth2 : undefined,
    draft2: both ? d.draft2 : undefined,
    targetFaces: target && !targetVertex ? d.targetFaces : undefined,
    targetVertex,
  };
}
