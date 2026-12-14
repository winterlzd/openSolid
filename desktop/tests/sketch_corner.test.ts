import { expect, test } from "bun:test";
import { normalWitness, pickSketchCorner } from "../src/sketch_corner";
import type { Entity, Vec2 } from "../src/mygo";

const p = (x: number, y: number) => ({x, y});
const line = (id: string, a: Vec2, b: Vec2, construction = false): Entity => ({ id, kind: "line", pts: [a, b], construction });
const a = line("a", p(0,0), p(100,0)), b = line("b",p(100,0),p(100,70));
const project = (pt: Vec2) => p(pt.x + 3, 140 - pt.y);
const corner = p(106,139);

test("a projected corner uses a real shared endpoint and preserves side order", () => {
  const axes = line("d",p(100,0),p(0,70),true);
  expect(pickSketchCorner([axes,a,b],new Set(),corner,project,null)).toEqual({kind:"pair",a:"a",b:"b"});
  expect(pickSketchCorner([a,b],new Set(),corner,project,"b")).toEqual({kind:"pair",a:"b",b:"a"});
  expect(pickSketchCorner([a,b],new Set(),p(103,110),project,null)).toEqual({kind:"line",id:"b"});
  expect(pickSketchCorner([a,b],new Set(),p(43,140),project,"b")).toEqual({kind:"pair",a:"b",b:"a"});
  const close = line("c",p(101,0),p(101,70));
  expect(pickSketchCorner([a,close],new Set(),corner,project,null).kind).toBe("line");
});

test("a branch and a previously generated chamfer are never picked as new corners", () => {
  const branch = line("c",p(100,0),p(115,-4));
  expect(pickSketchCorner([a,b,branch],new Set(),corner,project,null).kind).toBe("blocked");
  expect(pickSketchCorner([a,b],new Set(["b"]),corner,project,null).kind).toBe("blocked");
  expect(pickSketchCorner([a,b],new Set(),corner,() => ({x:106,y:139,behind:true}),null).kind).toBe("none");
});

test("normal witness uses perpendicular distance, independent of the first vertex", () => {
  const close = (got: Vec2[] | null, want: Vec2[]) => {
    expect(got?.length).toBe(2);
    for (let i = 0; i < 2; i++) {
      expect(got![i]!.x).toBeCloseTo(want[i]!.x, 10);
      expect(got![i]!.y).toBeCloseTo(want[i]!.y, 10);
    }
  };
  close(normalWitness(a.pts,p(55,25)),[p(55,0),p(55,25)]);
  close(normalWitness(b.pts,p(15,40),p(60,12),true),[p(100,12),p(15,12)]);
  expect(normalWitness([p(0,0),p(10,10)],p(0,10))).toEqual([p(5,5),p(0,10)]);
  expect(normalWitness([p(1,1),p(1,1)],p(0,1))).toBeNull();
});

import { placeSketchLabel, placeRelationGlyph } from "../src/sketch_labels";

test("dimension avoids floating controls without moving the document anchor", () => {
  const anchor = p(955,18);
  const blocked = [{ left:890, right:964, top:8, bottom:46 }];
  const displayed = placeSketchLabel(anchor, 28, 20, 976, 600, blocked);
  expect(displayed.y).toBeGreaterThanOrEqual(56);
  expect(displayed.x).toBeLessThanOrEqual(962);
  expect(anchor).toEqual(p(955,18));
  expect(placeSketchLabel(p(70,84),28,20,976,600,blocked)).toEqual(p(70,84));
});

test("relation icons leave a short line's dimensions and endpoints clickable", () => {
  const anchor = p(80,60);
  const label = { left:70, right:107, top:34, bottom:53 };
  const a=placeRelationGlyph(anchor,0,350,280,[label]);
  expect(a.y-7.5 >= label.bottom || a.x+7.5 <= label.left).toBeTrue();
  expect(Math.hypot(a.x-anchor.x,a.y-anchor.y)).toBeGreaterThan(11);
  const b=placeRelationGlyph(anchor,1,350,280,[label,{
    left:a.x-7.5,right:a.x+7.5,top:a.y-7.5,bottom:a.y+7.5,
  }]);
  expect(a).not.toEqual(b);
  const corner = placeRelationGlyph(p(1,1),0,350,280,[]);
  expect(corner.x).toBeGreaterThan(7.5);
  expect(corner.y).toBeGreaterThan(7.5);
});
