import { expect, test } from "bun:test";
import { cellAt, defaultCut, selectedCells, regionPatch } from "../src/extrude_regions";
import type { SketchView } from "../src/mygo";

function circle(id: string, radius: number, depth: number, x = 0) {
  return {id, depth, area: Math.PI*radius**2, outer: Array.from({length:64},(_,i) =>
    ({x:x+radius*Math.cos(i*Math.PI/32),y:radius*Math.sin(i*Math.PI/32)}))};
}
const sk = {id:"a", contours:[circle("disk",4,1),circle("ring",9,0),circle("side",2,0,15)]} as SketchView;

test("cut defaults to core and separate profiles, legacy/boss retains annulus", () => {
  expect(defaultCut(sk.contours!)).toEqual(["disk","side"]);
  expect(selectedCells(sk)).toEqual(["ring","side"]);
  expect(cellAt(sk.contours!,{x:0,y:1})?.id).toBe("disk");
  expect(cellAt(sk.contours!,{x:7,y:1})?.id).toBe("ring");
  expect(cellAt(sk.contours!,{x:11,y:0})).toBeUndefined();
});

test("only selected additional sketches become dependencies", () => {
  const extra = {id:"b", contours:[circle("other",1,0)]} as SketchView;
  expect(regionPatch([sk,extra],"a",["disk","other"]).profileSketchIds).toEqual(["b"]);
  expect(regionPatch([sk,extra],"a",["disk"]).profileSketchIds).toEqual([]);
});
