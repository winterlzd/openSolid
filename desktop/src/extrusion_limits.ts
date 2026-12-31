import type { FeatureDraft } from "./ui";
import type { FeatureInput, FeatureSummary, Snapshot, Vec3 } from "./mygo";
import { isStandardPlane, standardPlane } from "./standard_planes";

type References = Pick<Snapshot, "datums" | "refPlanes">;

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

// A datum's pose belongs to the active snapshot. Keep only its ID in the
// draft, including while a failed reference is being replaced.
function datumPosition(id: string, point: boolean, refs?: References) {
  if (!point) {
    if (isStandardPlane(id)) return standardPlane(id).origin;
    const plane = refs?.refPlanes?.find(p => p.id === id && !p.error);
    if (plane) return plane.origin;
  }
  const kind = point ? "refPoint" : "refFrame";
  return refs?.datums?.find(d => d.id === id && d.kind === kind && !d.error)?.pos;
}

export function chooseDatumStop(id: string): Partial<FeatureDraft> {
  return { activeSlot: "limit", targetDatumId: id || undefined, targetVertex: undefined, targetFaces: undefined };
}

// The property panel and the screen marker must agree on the current
// endpoint. A pick replaces the saved point until it has been committed.
export function extrusionLimitPoint(d: FeatureDraft, refs?: References): Vec3 | null {
  const target = extrusionTarget(d);
  if (!target) return null;
  const pick = target === "vertex" ? d.targetVertex : undefined;
  const p = d.targetDatumId ? datumPosition(d.targetDatumId, target === "vertex", refs)
    : pick ? (pick.endpoint === "end" ? pick.b : pick.endpoint === "start" ? pick.a : null)
    : d.targetFaces?.length === 1 ? d.targetFaces[0]?.point : null;
  return p && Number.isFinite(p.x) && Number.isFinite(p.y) && Number.isFinite(p.z) ? p : null;
}

export function extrusionVertexMarker(d: FeatureDraft | null, features: readonly FeatureSummary[], refs?: References): Vec3 | null {
  if (!d || extrusionTarget(d) !== "vertex") return null;
  // Do not turn the last known position of a broken reference into a
  // visual confirmation. A fresh pick can still repair that reference.
  if (!d.targetVertex && d.editingFeatureId) {
    const feature = features.find(f => f.id === d.editingFeatureId);
    if (!feature || feature.error || feature.suppressed || feature.rolledBack) return null;
  }
  return extrusionLimitPoint(d, refs);
}

export function pickingLimit(d: FeatureDraft) {
  return d.activeSlot === "profiles" && !d.thin ? null : extrusionTarget(d);
}

export function missingLimit(d: FeatureDraft, refs?: References): boolean {
  const kind = extrusionTarget(d);
  if (kind && d.targetDatumId) return !extrusionLimitPoint(d, refs);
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
    targetDatumId: keep ? d.targetDatumId : undefined,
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
  const targetDatumId = target ? d.targetDatumId : undefined;
  const targetVertex = target === "vertex" && !targetDatumId ? d.targetVertex : undefined;
  return {
    both, endCondition, through: endCondition === "through", midplane: endCondition === "midplane",
    depth2: both ? d.depth2 : undefined,
    draft2: both ? d.draft2 : undefined,
    targetDatumId,
    targetFaces: target && !targetVertex && !targetDatumId ? d.targetFaces : undefined,
    targetVertex,
  };
}
