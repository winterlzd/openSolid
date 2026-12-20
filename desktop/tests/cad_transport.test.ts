import { expect, test } from "bun:test";
import { bendRule, blendEnd, finishSpec } from "../src/cad_transport";

test("CAD transport keeps zero, false and nullable finish fields", () => {
  const bend = { mode: "k", value: 0 };
  const blend = { continuity: "G2", side: "v1", seam: 0, reverse: false, gain: 1 };
  const finish = { removal: "required", parameter: "Ra", value: 1.6, precision: 0, allowance: null, lower: 0, allAround: false };
  expect(bendRule(bend)).toEqual(bend);
  expect(blendEnd(blend)).toEqual(blend);
  expect(finishSpec(finish)).toEqual(finish);
});

test("CAD transport rejects incompatible IPC data before editing", () => {
  expect(() => bendRule({ mode: "k" })).toThrow();
  expect(() => blendEnd({ continuity: "G1", reverse: "false" })).toThrow();
  expect(() => finishSpec({ removal: "any", parameter: "Ra", value: 2 })).toThrow();
});
