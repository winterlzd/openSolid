import { expect, test } from "bun:test";
import type { FeatureDraft } from "../src/ui";
import type { FeatureSummary } from "../src/mygo";
import { changeExtrusionEnd, changeSecondDirection, extrusionInput, extrusionLimitPoint, extrusionMode, extrusionTarget, extrusionVertexMarker, missingLimit, pickingLimit, twoDirections } from "../src/extrusion_limits";

const face = { topoId: "f:top", point: { x: 0, y: 0, z: 10 }, normal: { x: 0, y: 0, z: 1 } };
const edge = { topoId: "edge:f:a|f:b#0", endpoint: "end", a: { x: 0, y: 3, z: 1 }, b: { x: 0, y: 3, z: 10 } };
const blind = { kind: "extrude", depth: 25, depth2: 8, draft: 4, both: false, through: false, midplane: false } as FeatureDraft;

test("direction 2 survives loading either historical mode, switches cleanly to blind", () => {
  for (const endCondition of ["both", "twoDir"]) {
    const loaded = { ...blind, endCondition, draft2: -5 };
    expect(extrusionMode(loaded)).toBe("blind");
    expect(twoDirections(loaded)).toBe(true);
    expect(extrusionInput(loaded)).toMatchObject({ both: true, endCondition: "twoDir", depth2: 8, draft2: -5 });
    const single = { ...loaded, ...changeSecondDirection(loaded, false) };
    expect(twoDirections(single)).toBe(false);
    expect(extrusionInput(single)).toMatchObject({ both: false, endCondition: "blind", depth2: undefined, draft2: undefined });
    expect(changeSecondDirection(single, true)).toMatchObject({ both: true, depth2: 25, draft2: 0 });
  }
});

test("surface offset does not reuse a depth or lose the selected plane", () => {
  const from = { ...blind, ...changeExtrusionEnd(blind, "upToSurface") };
  expect(pickingLimit(from)).toBe("face");
  expect(missingLimit(from)).toBe(true);
  const selected = { ...from, targetFaces: [face] };
  const offset = { ...selected, ...changeExtrusionEnd(selected, "offsetFromSurface") };
  expect(missingLimit(offset)).toBe(false);
  expect(offset.depth).toBe(0);
  expect(extrusionInput(offset).targetFaces).toEqual([face]);
  const after = changeExtrusionEnd({ ...offset, depth: -2 }, "blind");
  expect(after.depth).toBe(blind.depth);
  expect(after.targetFaces).toBeUndefined();
});

test("vertex picks replace a persisted target and exclude secondary controls", () => {
  const from = { ...blind, both: true, endCondition: "both", draft2: 3 };
  const picking = { ...from, ...changeExtrusionEnd(from, "upToVertex") };
  expect(missingLimit(picking)).toBe(true);
  const old = { ...picking, targetFaces: [{ ...face, topoId: "vertex:a|b|c" }] };
  expect(missingLimit(old)).toBe(false);
  const selected = { ...old, targetVertex: edge };
  expect(pickingLimit(selected)).toBe("vertex");
  expect(missingLimit(selected)).toBe(false);
  expect(extrusionInput(selected)).toMatchObject({ targetVertex: edge, targetFaces: undefined, both: false, draft2: undefined });
  expect(pickingLimit({ ...selected, activeSlot: "profiles" })).toBeNull();
  expect(extrusionTarget({ ...selected, activeSlot: "profiles" })).toBe("vertex");
  for (const mode of ["upToNext", "midplane", "through", "blind", "upToSurface"]) {
    const next = { ...selected, ...changeExtrusionEnd(selected, mode) };
    expect(next.targetVertex).toBeUndefined();
    expect(next.targetFaces).toBeUndefined();
    expect(next.midplane).toBe(mode === "midplane");
    expect(next.through).toBe(mode === "through");
    expect(next.both).toBe(false);
    expect(missingLimit(next)).toBe(mode === "upToSurface");
  }
});

test("non-extrusion tools keep their original end controls", () => {
  for (const kind of ["revolve", "surfaceExtrude", "rib"]) {
    const d = { ...blind, kind, both: true, endCondition: "upToSurface" };
    expect(extrusionInput(d)).toEqual({});
    expect(pickingLimit(d)).toBeNull();
    expect(missingLimit(d)).toBe(false);
  }
});

test("the stop marker follows a current pick or a resolved vertex, never a stale position", () => {
  const saved = { ...blind, endCondition: "upToVertex", editingFeatureId: "f", targetFaces: [{ ...face, topoId: "vertex:a|b|c" }] };
  const feature = { id: "f", kind: "extrude", suppressed: false } as FeatureSummary;
  expect(extrusionLimitPoint(saved)).toEqual(face.point);
  expect(extrusionVertexMarker(saved, [feature])).toEqual(face.point);
  expect(extrusionVertexMarker(saved, [])).toBeNull();
  for (const stale of [{ error: "lost" }, { suppressed: true }, { rolledBack: true }]) {
    expect(extrusionVertexMarker(saved, [{ ...feature, ...stale }])).toBeNull();
  }
  const live = { ...saved, targetVertex: edge };
  expect(extrusionVertexMarker(live, [{ ...feature, error: "lost" }])).toEqual(edge.b);
  expect(extrusionVertexMarker({ ...live, targetVertex: { ...edge, endpoint: "start" } }, [])).toEqual(edge.a);
  expect(extrusionVertexMarker({ ...live, targetVertex: { ...edge, endpoint: "" } }, [])).toBeNull();
  expect(extrusionVertexMarker({ ...live, targetVertex: { ...edge, b: { ...edge.b, y: NaN } } }, [])).toBeNull();
  expect(extrusionVertexMarker({ ...live, endCondition: "upToSurface" }, [feature])).toBeNull();
  expect(extrusionLimitPoint({ ...live, endCondition: "upToSurface" })).toEqual(face.point);
  expect(extrusionVertexMarker(null, [])).toBeNull();
});
