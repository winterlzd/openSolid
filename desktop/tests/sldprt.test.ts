import { expect, test } from "bun:test";
import { spunConic, analyticIntersections } from "../integrations/sldprt/conics.js";
import { curvePoint } from "sldprt/src/geom/eval.js";

// Rotating (1,t,t) about Z gives x²+y²=1+z². The section in y=0
// has two branches. The selected one must stay on x>0 or x<0.
const spun = {type:"spun", a:[0,0,1], c:[0,0,0], curve:{type:"line",p:[1,0,0],d:[0,1,1]}};
const plane = {type:"plane", n:[0,1,0],p:[0,0,0]};
const a = [1,0,0], b = [Math.sqrt(2),0,1];
test("spun line section is a rational conic on the requested branch", () => {
  const c = spunConic(spun,plane,a,b);
  expect(c.degree).toBe(2);
  for(let i=0; i<=100;i++) {
    const [x,y,z]=curvePoint(c,i/100);
    expect(x).toBeGreaterThan(0);
    expect(y).toBeCloseTo(0,12);
    expect(x*x-z*z).toBeCloseTo(1,12);
  }
  const e={curve:{type:"intersection",surfaces:[plane,spun]},v:[1,2],sameSense:false};
  analyticIntersections({edges:new Map([[1,e]]),vertices:new Map([[1,{p:a}],[2,{p:b}]])});
  expect(curvePoint(e.curve,0)).toEqual(b);
  expect(curvePoint(e.curve,1)).toEqual(a);
});
test("invalid and degenerate intersection inputs are never accepted", () => {
  expect(spunConic(spun,plane,a,[1.4,0,1])).toBeNull();
  expect(spunConic(spun,plane,a,[-b[0]!,0,1])).toBeNull();
  expect(spunConic(spun,plane,a,a)).toBeNull();
  expect(spunConic(spun,{...plane,n:[0,0,1]},a,b)).toBeNull();
});

import { joinSphereSeams } from "../integrations/sldprt/sphere-seams.js";

function sphereSplit(gap = 0, sameFace = true, normal = 1) {
  const circle = {type:"circle", r:1, c:[0,0,0], n:[0,1,0]};
  const original = {id:1, source:1, v:[0,1]}, opposite = {id:2,source:2,v:[0,1]};
  const seam = {id:3, source:"seam", curve:circle, v:[0,2], sameSense:true};
  const other = {id:4, source:"seam", curve:{...circle,n:[0,normal,0]},v:[0,1], sameSense:true};
  const second = {edge:4, sense:false};
  const model = {
    vertices:new Map([[0,{p:[1,0,0]}],[1,{p:[0,0,1]}],[2,{p:[0,gap,1],corner:true}]]),
    edges:new Map([original,opposite,seam,other].map(e=>[e.id,e])),
    faces:[
      {source:7, surface:{type:"sphere"}, loops:[{coedges:[{edge:3,sense:true},{edge:1,sense:false}]}]},
      {source:sameFace?7:8, surface:{type:"sphere"}, loops:[{coedges:[{edge:2,sense:true},second]}]},
    ],
  };
  joinSphereSeams(model);
  return {seam,second,original};
}

test("spherical pole splitting shares a unique source vertex and one artificial seam", () => {
  const m = sphereSplit(1e-16);
  expect(m.seam.v).toEqual([0,1]);
  expect(m.second.edge).toBe(3);
  expect(m.original.v).toEqual([0,1]);
});

test("a real gap, a different face or a complementary arc cannot be stitched", () => {
  expect(sphereSplit(1e-7).seam.v).toEqual([0,2]);
  expect(sphereSplit(0,false).second.edge).toBe(4);
  expect(sphereSplit(0,true,-1).second.edge).toBe(4);
});
