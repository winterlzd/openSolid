import { expect, test } from "bun:test";
import { bendRule, blendEnd, expandViewportTriangles, finishSpec } from "../src/cad_transport";
import type { BodyView } from "../src/mygo";

test("indexed viewport data preserves triangle order and double precision", () => {
  const bytes = new Uint8Array(3 * 48 + 6 * 4);
  const view = new DataView(bytes.buffer);
  const vertices = [Math.PI, 1, 0, 0, 0, 1, 0, 1, 0];
  const normals = [0, -1, 0, 0, 0, -1, 1, 0, 0];
  const indices = [2, 1, 0, 0, 1, 2];
  [...vertices, ...normals].forEach((n, i) => view.setFloat64(8 * i, n, true));
  indices.forEach((n, i) => view.setUint32(144 + i * 4, n, true));
  const encode = () => btoa(String.fromCharCode(...bytes));
  const body: BodyView = {id: "a", triangles: 2, volume: 1, area: 1, positions: [], normals: [], edges: [], indexedTriangles: encode()};
  expandViewportTriangles([body]);
  expect(body.indexedTriangles).toBeUndefined();
  expandViewportTriangles([body]);
  expect(body.positions).toEqual(indices.flatMap(i => vertices.slice(3 * i, 3 * i + 3)));
  expect(body.normals).toEqual(indices.flatMap(i => normals.slice(3 * i, 3 * i + 3)));
  view.setUint32(144, 3, true);
  expect(() => expandViewportTriangles([{...body, indexedTriangles: encode()}])).toThrow(/索引/);
  expect(() => expandViewportTriangles([{...body, indexedTriangles: encode(), triangles: 3}])).toThrow(/长度/);
});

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
