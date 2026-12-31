import { expect, test } from "bun:test";
import { diskPairPreview } from "../src/sketch_disks";
import { arcAngles } from "../src/sketch_snaps";

const a = {x:-6,y:0}, b = {x:6,y:0};
const cross = {x:0,y:8}, reflected = {x:0,y:-8};
test("changing picked crossing keeps both arcs and their traversal", () => {
  for (const kind of ["crescent","lens"] as const) {
    const pair = diskPairPreview(kind,a,b,cross)!;
    expect(pair).toEqual(diskPairPreview(kind,a,b,reflected)!);
    expect(pair.ra).toBe(10);
    expect(pair.rb).toBe(10);
    expect(pair.start).toEqual(kind==="crescent"?cross:reflected);
    expect(pair.innerCCW).toBe(kind==="lens");
    const [outer0,outer1] = arcAngles(a,pair.start,pair.end,true);
    const [inner0,inner1] = arcAngles(b,pair.end,pair.start,pair.innerCCW);
    expect(outer1-outer0).toBeCloseTo(2*(kind==="crescent"?Math.PI-Math.acos(.6):Math.acos(.6)),8);
    expect(inner1-inner0).toBeCloseTo((pair.innerCCW?2:-2)*Math.acos(.6),8);
  }
});

test("rotated unequal disks share both endpoints", () => {
  const p = {x:-2,y:7};
  const pair = diskPairPreview("crescent",a,cross,p)!;
  expect(pair.ra).not.toBe(pair.rb);
  for (const point of [pair.start,pair.end]) {
    expect(Math.hypot(point.x-a.x,point.y-a.y)).toBeCloseTo(pair.ra,10);
    expect(Math.hypot(point.x-cross.x,point.y-cross.y)).toBeCloseTo(pair.rb,10);
  }
});

test("rejects coincident, tangent, near-tangent and non-finite disks", () => {
  for (const point of [a,b,{x:4,y:0},{x:100,y:.0001},{x:Infinity,y:2}]) {
    expect(diskPairPreview("crescent",a,b,point)).toBeNull();
  }
  expect(diskPairPreview("lens",a,a,b)).toBeNull();
});
