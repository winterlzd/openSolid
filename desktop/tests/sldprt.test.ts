import { expect, test } from "bun:test";
import { trimClosedSpline } from "../integrations/sldprt/trim-closed-spline.js";
import { cylinderArc, spunConic, analyticIntersections, ruledCircle, extrusionSection } from "../integrations/sldprt/conics.js";
import { curveSeed } from "../integrations/sldprt/curve-seed.js";
import { prepareSpunSpine, spunFoot } from "../integrations/sldprt/spun-offset.js";
import { fitIntersection, fitSpunSpine } from "../integrations/sldprt/rotated-fits.js";
import { joinSphereSeams } from "../integrations/sldprt/sphere-seams.js";
import { splitWithCaps } from "../integrations/sldprt/spindle-caps.js";
import { savedHiddenSolids, transferCounts } from "../integrations/sldprt/reader.js";
import { orientTrims } from "../integrations/sldprt/trim-charts.js";
import { resolveEdgeBlends } from "../integrations/sldprt/blends.js";
import { fitParameter, projectSpine, evaluateSpine, fullBlendRange, blendStationError, cachedStation } from "../integrations/sldprt/project.js";
import { bicubic } from "../integrations/sldprt/bicubic.js";
import {evaluateCurve,evaluateSurface} from "../integrations/sldprt/spline-eval.js";
import { projectionGrid, gridDistance, gridSeeds } from "../integrations/sldprt/surface-grid.js";
import { interp } from "sldprt/src/brep/fit.js";
import { span, basisFuns, bsplineCurve, curveProject, curvePoint, bsplineSurface, dist } from "sldprt/src/geom/eval.js";

// Rotating (1,t,t) about Z gives x²+y²=1+z². The section in y=0
// has two branches. The selected one must stay on x>0 or x<0.
const spun = {type:"spun", a:[0,0,1], c:[0,0,0], curve:{type:"line",p:[1,0,0],d:[0,1,1]}};
const plane = {type:"plane", n:[0,1,0],p:[0,0,0]};
const a = [1,0,0], b = [Math.sqrt(2),0,1];

test("spindle caps retain the trimmed meridian, pole and common cylinder rim", () => {
  const c = [0,0,0], x = [1,0,0], axis = [0,0,1];
  const torus = {type:"torus", a:axis, c, x, R:0.001, r:0.005};
  const ring = (id:number, z:number) => ({id, v:null, t0:0, t1:Math.PI*2, sameSense:true,
    curve:{type:"circle", c:[0,0,z], n:axis, x, r:0.004}});
  const loop = (edge:number, sense:boolean) => ({coedges:[{edge,sense}]});
  const h = Math.sqrt(24)*0.001;
  const model = {
    vertices:new Map([[1,{p:[0,0,h]}],[2,{p:[0,0,-h]}]]),
    edges:new Map([[3,ring(3,0.004)],[4,ring(4,-0.004)]]),
    faces:[{id:5,surface:torus,sameSense:true,loops:[loop(3,true),{coedges:[],vertex:1}]},
      {id:6,surface:torus,sameSense:true,loops:[loop(4,false),{coedges:[],vertex:2}]},
      {id:7,surface:{type:"cylinder",a:axis,p:c,x,r:0.004},sameSense:true,loops:[loop(4,true),loop(3,false)]}],
    bodies:[{type:"solid",regions:[{type:"solid",shells:[{faces:[5,6,7],reversed:[]}]}]}],
  };
  const m = splitWithCaps(model);
  expect(transferCounts(m)).toEqual({solids:1,faces:6,surfaceFaces:0});
  const uses = new Map<number, number[]>();
  for (const f of m.faces) {
    for (const l of f.loops) for (const co of l.coedges) {
      const signs = uses.get(co.edge) ?? [];
      signs.push(co.sense ? 1 : -1);
      uses.set(co.edge,signs);
    }
    if (f.source === 7) continue;
    expect(f.surface.type).toBe("spun");
    expect(f.loops[0].coedges.length).toBe(3);
    for (let i=0;i<=12;i++) {
      const [r,,z] = curvePoint(f.surface.curve, i/12);
      expect(Math.hypot(r-0.001,z)).toBeCloseTo(0.005,13);
      expect(r).toBeGreaterThanOrEqual(0);
      expect(Math.sign(z)).toBe(f.source === 5 ? 1 : -1);
    }
  }
  for (const signs of uses.values()) expect(signs.sort()).toEqual([-1,1]);
  model.vertices.get(1)!.p[0] = 0.001;
  expect(() => splitWithCaps(model)).toThrow(/极点/);
});

test("solid and independent sheet transfers require unambiguous face ownership", () => {
  const faces = [{id:1},{id:2},{id:3}];
  const sheet = {type:"sheet",regions:[{type:"void",shells:[{faces:[2],reversed:[3]}]}]};
  const solid = {type:"solid",regions:[{type:"solid",shells:[{faces:[1],reversed:[]}]}]};
  expect(transferCounts({faces,bodies:[sheet,solid]})).toEqual({solids:1,faces:3,surfaceFaces:2});
  expect(transferCounts({faces:faces.slice(1),bodies:[sheet]})).toEqual({solids:0,faces:2,surfaceFaces:2});
  expect(() => transferCounts({faces,bodies:[solid]})).toThrow();
  expect(() => transferCounts({faces,bodies:[solid,sheet,sheet]})).toThrow();
  expect(() => transferCounts({faces,bodies:[solid,{...sheet,type:"wire"}]})).toThrow();
});
test("projection grids reuse the same rational samples and preserve distance ordering", () => {
  const s = {du:1,dv:2,ku:[-2,-2,1,1],kv:[1,1,1,3,3,3],
    weights:[[1,Math.SQRT1_2,1],[1,Math.SQRT1_2,1]],
    ctrl:[0,1].map(z=>[[1,0,z],[1,1,z],[0,1,z]])};
  let calls = 0;
  const sample = (surf: typeof s,u: number,v: number) => {
    calls++;
    return bsplineSurface(surf,u,v);
  };
  const g=24, h=36;
  const grid=projectionGrid(s,g,h,sample);
  expect(calls).toBe((g+1)*(h+1));
  expect(projectionGrid({...s},g,h,bsplineSurface)).not.toBe(grid);
  expect(projectionGrid(s,g,h,sample)).toBe(grid);
  expect(projectionGrid(s,1024,1024,sample)).toBeNull();
  expect(calls).toBe((g+1)*(h+1));
  for (const p of [[0,0,0.5],[0.57,0.81,1.000001]]) {
    const actual:number[]=[], expected:number[]=[];
    for (let i=0;i<=g;i++) for (let j=0;j<=h;j++) {
      const q=bsplineSurface(s,-2+3*i/g,1+2*j/h).p;
      actual.push(gridDistance(grid,i*(h+1)+j,p));
      expected.push(dist(p,q));
    }
    expect(actual).toEqual(expected);
  }
  expect(projectionGrid(s,h,g,sample)).not.toBe(grid);
  expect(calls).toBe(2*(g+1)*(h+1));
});

test("Bezier span acceleration agrees with the independent spline evaluator at knots and tangent extensions", () => {
  const s = {du:3,dv:3,ku:[-1,-1,-1,-1,0.2,0.2,0.2,3,3,3,3],kv:[0,0,0,0,2,2,2,2],
    ctrl:Array.from({length:7},(_,i)=>Array.from({length:4},(_,j)=>[i+j*i,Math.sin(i*j),Math.cos(i+j)]))};
  for (const u of [-3,-1,-0.32,0.1999999,0.2,1.1,3,4.1]) for (const v of [-0.3,0,0.65,2,2.8]) {
    const fast=bicubic(s,u,v), ref=bsplineSurface(s,u,v);
    for (const field of ["p","du","dv"] as const) for (let j=0;j<3;j++) {
      expect(fast![field][j]).toBeCloseTo(ref[field][j],10);
    }
  }
  for (const patch of [{weights:[]},{uClosed:true},{vPeriodic:true},{du:2},{ku:s.ku.slice(1)},
    {ku:[-1,-1,-1,-1,0.2,0.2,0.3,3,3,3,3]}]) expect(bicubic({...s,...patch},0,1)).toBeNull();
});

test("a full rolling rim requires a closed spine and two untrimmed edges", () => {
  const sp={type:"bspline",degree:2,knots:[2,2,2,4,4,4],ctrl:[[0,0,0],[1,1,1],[0,0,0]]};
  const face={loops:[1,2].map(edge=>({coedges:[{edge}]}))};
  const edges=new Map([[1,{}],[2,{}]]);
  expect(fullBlendRange(sp,face,edges)).toEqual([2,4]);
  edges.set(2,{v:[1,3]});
  expect(fullBlendRange(sp,face,edges)).toBeNull();
  edges.set(2,{});
  sp.ctrl[2]=[0,0,0.1];
  expect(fullBlendRange(sp,face,edges)).toBeNull();
});

test("rolling-ball verification keeps the original station and both rational arc spans",()=>{
  let calls=0;
  const w=Math.SQRT1_2;
  const section=(t:number)=>{calls++;return {h:[[t,1,0,1],[t*w,w,w,w],[t,0,1,1],[t*w,-w,w,w],[t,-1,0,1]]}};
  for (const [v,y,z] of [[0,1,0],[0.25,w,w],[0.5,0,1],[0.75,-w,w],[1,-1,0]]) {
    expect(blendStationError([2,y,z],section,2,v)).toBeLessThan(1e-12);
    expect(blendStationError([3,y,z],section,2,v)).toBeCloseTo(1,12);
  }
  expect(calls).toBe(1);
  expect(blendStationError([3,1,0],section,3,0)).toBe(0);
  expect(calls).toBe(2);
  const sample=cachedStation(section);
  expect(sample(1)).toBe(sample(1));
  expect(calls).toBe(3);
});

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

test("a closed circular chart on an oblique ruled surface selects the directed arc", () => {
  const weights = [1,1/3,1/3,1,1/3,1/3,1].map(w => [w,w]);
  const xy = [[1,0],[1,2],[-1,2],[-1,0],[-1,-2],[1,-2],[1,0]];
  const ctrl = xy.map(([x,y]) => [[x!-1, y, -2],[x!+1, y, 2]]);
  const s = {type:"bspline", du:3, dv:1, weights, ctrl, ku:[0,0,0,0,0.5,0.5,0.5,1,1,1,1]};
  const plane = {type:"plane", p:[0,0,0], n:[0,0,1]};
  const chart = Array.from({length:21}, (_,i)=>[Math.cos(i*Math.PI/10),Math.sin(i*Math.PI/10),0]);
  const a = [-1,0,0], b = [1,0,0];
  const c = ruledCircle(s,plane,chart,a,b);
  expect(c.n[2]).toBeCloseTo(1,12);
  expect(c.r).toBeCloseTo(1,12);
  expect(ruledCircle(s,plane,chart.slice().reverse(),a,b).n[2]).toBeCloseTo(-1,12);
  expect(ruledCircle(s,plane,chart.slice(0,-1),a,b)).toBeNull();
  // Even a circular intersection chart cannot override a non-circular section.
  ctrl[2]![0]![1] = 2.01;
  expect(ruledCircle(s,plane,chart,a,b)).toBeNull();
});

test("closed intersection edges follow their own trim direction and keep the shared chart intact", () => {
  const a=[0,1,0],b=[-1,0,0],c=[0,-1,0],d=[1,0,0];
  const curve={type:"intersection",chart:[a,b,c,d,[...a]]};
  const forward={v:[2,1],sameSense:true,curve};
  const backward={v:[2,1],sameSense:false,curve:{type:"trimmed",basis:curve}};
  const model={vertices:new Map([[1,{p:a}],[2,{p:d}]]),edges:new Map([[1,forward],[2,backward]])};
  orientTrims(model);
  expect(forward.curve.chart.slice(0,2)).toEqual([d,a]);
  expect(backward.curve.basis.chart).toEqual([a,b,c,d]);
  expect(curve.chart).toEqual([a,b,c,d,a]);
});

function rollingEdge(radius=1) {
  const b={type:"blend",blendType:"E",range:[-1,1],
    spine:{type:"bspline",degree:1,knots:[0,0,1,1],ctrl:[[0,0,0],[1,0,0]]},
    surfaces:[{type:"plane",p:[0,0,1],n:[0,0,1],x:[1,0,0]},
      {type:"blend",range:[0,0],spine:{type:"line",p:[0,1,0],d:[1,0,0]}}]};
  const vertices = new Map([[1,{p:[0,0,1]}],[2,{p:[0,1,0]}],[3,{p:[1,0,1]}],[4,{p:[1,1,0]}]]);
  const edges = new Map([
    [1,{v:[1,2],curve:{type:"circle",r:radius,c:[0,0,0]}}],
    [2,{v:[2,4],curve:{type:"intersection"}}],
    [3,{v:[4,3],curve:{type:"circle",r:1,c:[1,0,0]}}],
    [4,{v:[3,1],curve:{type:"intersection"}}],
  ]);
  return {faces:[{surface:b,loops:[{coedges:[1,2,3,4].map(edge=>({edge}))}]}],edges,vertices};
}

test("rolling edge blend is evaluated at matching stations with both ends checked", () => {
  const model=rollingEdge();
  const info=resolveEdgeBlends(model);
  expect(info.fitted).toBe(1);
  expect(info.maxError).toBeLessThan(1e-9);
  for (const u of [0,0.1,0.5,0.77,1]) for (const v of [0,0.25,0.5,0.75,1]) {
    const [x,y,z]=bsplineSurface(model.faces[0]!.surface,u,v).p;
    expect(x).toBeCloseTo(u,11);
    expect(Math.hypot(y,z)).toBeCloseTo(1,11);
  }
  expect(()=>resolveEdgeBlends(rollingEdge(0.95))).toThrow();
});

test("spline acceleration preserves evaluated coordinates, tangents and projections", () => {
  const ts=Array.from({length:29},(_,i)=>Math.pow(i/28,1.3));
  const c=interp(ts.map(t=>[Math.cos(10*t),Math.sin(10*t),2*t]),ts,3);
  const spline={...c,type:"bspline"};
  for (const s of [spline, {...spline,weights:ts.map(t=>1+t)}]) {
    for (const t of [0,0.037,0.11,0.37,0.51,0.8887,1,...ts]) {
      const actual=evaluateSpine(s,t), ref=bsplineCurve(s,t);
      for (let k=0;k<3;k++) {
        expect(actual.p[k]).toBeCloseTo(ref.p[k],12);
        expect(actual.d[k]).toBeCloseTo(ref.d[k],10);
      }
    }
    for (const p of [[0.77,0.61,0.12],[-0.3,0.65,1.7],[1,0,-1]]) {
      const expected=curveProject(s,p), actual=projectSpine(s,p);
      expect(actual.t).toBeCloseTo(expected.t,10);
      expect(actual.d).toBeCloseTo(expected.d,10);
      expect(projectSpine(s,p,0.7,0.01)).toEqual(curveProject(s,p,0.7,0.01));
    }
  }
});

test("a tolerant plane trim on an oblique rational extrusion has an exact section", () => {
  const w = Math.SQRT1_2;
  const surface = {
    type: "bspline", du: 2, dv: 3,
    ctrl: [[0,1,0],[1,1,0],[1,0,0]].map(([x,y]) =>
      [0,1,2,3].map(v=>[x!+v/10, y!, v])),
    weights: [[1,1,1,1],[w,w,w,w-Number.EPSILON],[1,1,1,1]],
  };
  const plane = {type:"plane", p:[0,0,1], n:[0,0,1]};
  const a = [0.1,1,1], b = [1.1,0,1];
  for (const [start,end] of [[a,b], [b,a]]) {
    const curve = extrusionSection(surface,plane,start,end);
    expect(curve).not.toBeNull();
    expect(dist(curvePoint(curve,0),start)).toBeLessThan(1e-12);
    expect(dist(curvePoint(curve,1),end)).toBeLessThan(1e-12);
    for (let i=0; i<=10; ++i) {
      const [x,y,z] = curvePoint(curve,i/10);
      expect(z).toBeCloseTo(1,12);
      expect(Math.hypot(x-0.1,y)).toBeCloseTo(1,12);
    }
  }
  expect(extrusionSection(surface, plane, a, [1.1,0.02,1])).toBeNull();
  expect(extrusionSection(surface, {...plane,n:[0,1,0]}, a, b)).toBeNull();
  surface.ctrl[1]![2]![1] = 1.01;
  expect(extrusionSection(surface,plane,a,b)).toBeNull();
});

test("hidden final solids require an unambiguous saved display table", () => {
  const first = "D5F0638D-5F80-40E0-B7A0-2E2BC7FE617B";
  const second = "1AB90A84-30A6-4063-87CE-B9D823EA5669";
  const visual = (names: string[]) => {
    const data = new Uint8Array(4 + 78 * names.length);
    data[0] = names.length;
    names.forEach((s, i) => {
      const at = 4 + 78*i;
      data.set([255,254,255,36], at);
      for (let j=0; j<s.length; j++) data[at+4+2*j] = s.charCodeAt(j);
    });
    return data;
  };
  const parsed = { hidden: [8], nodes: [
    {index:1, type:12, values:{body_type:1}},
    {index:8, type:12, values:{body_type:1}},
    {index:9, type:81, values:{owner:8, definition:10, fields:[12,0]}},
    {index:10, type:80, values:{identifier:11}},
    {index:11, type:84, values:{string:"SW_INTERNAL_BODY_NAME"}},
    {index:12, type:84, values:{values:second}},
  ]};
  const v = visual([second.toLowerCase(),first]);
  expect(savedHiddenSolids(parsed,v)).toEqual([2]);
  expect(savedHiddenSolids({...parsed, hidden:[1]},v)).toBeUndefined();
  expect(savedHiddenSolids({...parsed, sections:2},v)).toBeUndefined();
  expect(savedHiddenSolids(parsed,visual([first]))).toBeUndefined();
  expect(savedHiddenSolids(parsed,visual([second,second]))).toBeUndefined();
  expect(savedHiddenSolids(parsed,v.subarray(1))).toBeUndefined();
  expect(savedHiddenSolids(parsed,undefined)).toBeUndefined();
});

test("a lone invalid pair of spherical trims at an existing pole does not open a solid", () => {
  function split(t1:number, corner=true, native=false) {
    const s = {type:"sphere", c:[0,0,0], a:[0,0,1], r:1};
    const arc = (id:number,normal:number,tip:number,end:number) => ({
      id, source:"seam", v:[3,tip], sameSense:true, t0:-Math.PI/2, t1:end,
      curve:{type:"circle", c:s.c, n:[0,normal,0], r:1},
    });
    const edges = [
      {id:1,source:1,v:[0,1]}, {id:2,source:2,v:[1,0]},
      arc(3,1,1,t1), arc(4,-1,2,Math.PI/2),
    ];
    if (native) edges[2].source = 3;
    const coedges = [{edge:1,sense:true},{edge:3,sense:false},{edge:4,sense:true},{edge:2,sense:true}];
    joinSphereSeams({
      vertices:new Map([[0,{p:[1,0,0]}],[1,{p:[0,0,1]}],[2,{p:[0,0,1],corner:true}],[3,{p:[0,0,-1],corner}]]),
      edges:new Map(edges.map(e=>[e.id,e])),
      faces:[{source:7,surface:s,loops:[{coedges}]}],
    });
    return coedges.map(c=>c.edge);
  }
  expect(split(0.47)).toEqual([1,2]);
  expect(split(Math.PI/2)).toEqual([1,3,4,2]);
  expect(split(0.47,false)).toEqual([1,3,4,2]);
  expect(split(0.47,true,true)).toEqual([1,3,4,2]);
});

test("gear fits rotate only for the same cone, profile, chart and oriented trim", () => {
  const cone = {type:"cone", p:[0,0,0], a:[0,0,1], angle:Math.PI/4, r:1};
  const ctrl = [[1,0,0],[2,0,0],[3,0,0]];
  const knots = [0,0,0,1,1,1];
  const turn = ([x,y,z]:number[]) => [-y,x,z];
  let calls = 0;
  function solve() {
    calls++;
    return {curve:{type:"bspline",ctrl:[[1,0,0],[2,0,1],[3,0,2]]},t0:0,t1:1,error:1e-11};
  }
  function edge(points:number[][], sameSense=true, k=knots, middle=0) {
    const s = {type:"swept", d:[0,0,1], curve:{type:"bspline", degree:2, dim:3, ctrl:points, knots:k}};
    const a = points[0], b = [points[2][0],points[2][1],2];
    return fitIntersection({sameSense}, {surfaces:[cone,s], chart:[a,[0,0,middle],b]}, a,b,1e-8,solve);
  }
  const a = edge(ctrl);
  const rotated = ctrl.map(turn);
  const b = edge(rotated);
  expect(calls).toBe(1);
  expect(b.curve.ctrl[1]).toEqual([0,2,1]);
  expect(a.curve.ctrl[1]).toEqual([2,0,1]);
  expect(b.error).toBeGreaterThan(a.error);
  edge([rotated[0],[1e-10,2,0],rotated[2]]);
  edge(rotated,false);
  edge(rotated,true,knots.map(k=>k*2));
  edge(rotated,true,knots,0.1);
  expect(calls).toBe(5);
});

test("curve projection preserves each seed and the first nearest sample across profiles", () => {
  for (const degree of [1,2,3,4,5]) {
    const n = 16;
    const knots = Array.from({length:n+degree+1}, (_,i) =>
      Math.max(0,Math.min(1,(i-degree)/(n-degree))));
    for (const shift of [0,.2,1]) {
      const ctrl = Array.from({length:n}, (_,i) => [i/n+shift, Math.sin(i*.4), Math.cos(i*.3)]);
      const c = {type:"bspline",dim:3,degree,ctrl,knots:knots.slice()};
      for (const p of [[-.3,1,1], [.6,.2,-1], [2,-1,0]]) {
        let expected = {t:0,d:Infinity};
        for (let i=0; i<=n*16; i++) {
          const t = i/(n*16), d = dist(p,curvePoint(c,t));
          if (d < expected.d) expected = {t,d};
        }
        expect(curveSeed(c,p,0,1,n*16,span,basisFuns)).toEqual(expected);
      }
      expect(curveSeed({...c,weights:ctrl.map(()=>1)},a,0,1,256,span,basisFuns)).toBeNull();
    }
  }
  const flat = {type:"bspline",dim:3,degree:1,ctrl:[[1,0,0],[1,0,0]],knots:[0,0,1,1]};
  expect(curveSeed(flat,[0,0,0],0,1,64,span,basisFuns)).toEqual({t:0,d:1});
  expect(curveSeed(flat,[0,0,0],0,1,8193,span,basisFuns)).toBeNull();
});

test("trimming a clamped closed spline preserves the exact directed subarc and rational weights", () => {
  const curve = {type:"bspline", closed:true, degree:2, dim:3,
    knots:[0,0,0,.25,.5,.75,1,1,1],
    ctrl:[[0,0,0],[1,0,0],[2,1,0],[1,2,0],[0,1,0],[0,0,0]]};
  for (const c of [curve,{...curve, weights:[1,.92,1.1,1.5,.8,1]}]) {
    const original = JSON.stringify(c);
    const at = (t:number) => curvePoint(c,t);
    for (const [start,end] of [[0,.5],[.25,1],[.19,.86],[.6,.625]] as const) {
      const arc = trimClosedSpline(c,at(start),at(end));
      expect(arc.closed).toBe(false);
      expect(arc.knots.length).toBe(arc.ctrl.length+arc.degree+1);
      expect(arc.knots[0]).toBeCloseTo(start,10);
      expect(arc.knots.at(-1)).toBeCloseTo(end,10);
      for (let i=0;i<=32;i++) {
        const t = start+(end-start)*i/32;
        expect(dist(curvePoint(arc,t),at(t))).toBeLessThan(1e-10);
      }
    }
    expect(trimClosedSpline(c,at(.8),at(.1))).toBe(c);
    expect(trimClosedSpline(c,at(0),at(1))).toBe(c);
    expect(trimClosedSpline(c,at(.3),at(.3))).toBe(c);
    expect(trimClosedSpline(c,[.3,0,1e-5],at(.3))).toBe(c);
    expect(JSON.stringify(c)).toBe(original);
  }
});

test("both tolerant trims and endpoints must agree on the cylinder-plane minor arc", () => {
  const x = [1,0,0], z = [0,0,1], r=.015, h=.03;
  const cyl = {type:"cylinder",a:z,x,p:[0,0,0],r};
  const flat = {type:"plane",n:z,x,p:[0,0,h]};
  const line = {degree:1,dim:2,knots:[0,0,1,1],ctrl:[[Math.PI/2,h],[0,h]]};
  const quarter = {degree:2,dim:2,knots:[0,0,0,1,1,1],ctrl:[[r,0],[r,r],[0,r]],weights:[1,Math.SQRT1_2,1]};
  const first = {curve:{type:"spcurve",surface:cyl,c2:line}};
  const second = {curve:{type:"spcurve",surface:flat,c2:quarter}};
  const edge = {v:[1,2],sameSense:true,tolerant:true,tolerance:1e-6,pcurves:[first,second]};
  const model = {vertices:new Map([[1,{p:[r,0,h]}],[2,{p:[0,r,h]}]])};
  const arc = cylinderArc(edge,model);
  expect(arc?.r).toBe(r);
  expect(arc?.c).toEqual([0,0,h]);
  expect(arc?.n).toEqual(z);
  expect(cylinderArc({...edge,sameSense:false},model)?.n[2]).toBe(-1);
  quarter.ctrl[1] = [r+5e-7,r];
  expect(cylinderArc(edge,model)?.r).toBe(r);
  expect(cylinderArc({...edge,tolerance:1e-9},model)).toBeNull();
  line.ctrl[0] = [-3*Math.PI/2,h];
  expect(cylinderArc(edge,model)).toBeNull();
  line.ctrl[0] = [Math.PI/2,h];
  model.vertices.set(1,{p:[r+1e-7,0,h]});
  expect(cylinderArc(edge,model)).toBeNull();
});

test("spline evaluator preserves positions and first derivatives across repeated knots", () => {
  function knots(degree: number) {
    return [...Array(degree+1).fill(0), .1, ...Array(degree).fill(.35), .79, ...Array(degree+1).fill(1)];
  }
  const params=[0,.07,.1,.3499999999999999,.35,.3500000000000001,.73,.79,1];
  for (const [du,dv] of [[1,2],[3,1],[2,3],[5,6],[7,2],[1,1],[2,2],[3,3]] as const) {
    const ku=knots(du), kv=knots(dv);
    const ctrl=Array.from({length:ku.length-du-1},(_,i) =>
      Array.from({length:kv.length-dv-1},(_,j)=>[i*1.1,j*.31,Math.sin(i-j*.3)]));
    for (const rational of [true,false]) {
      const weights=rational?ctrl.map((row,i)=>row.map((_,j)=>1.1+.36*Math.sin(i)*Math.cos(j))):undefined;
      const s={type:"bspline",ctrl,weights,ku,kv,du,dv};
      const c={type:"bspline",ctrl:ctrl[0],degree:dv,weights:weights?.[0],knots:kv};
      for (const t of params) {
        expect(evaluateCurve(c,t,span)).toEqual(bsplineCurve(c,t));
        for(const v of params) expect(evaluateSurface(s,t,v,span)).toEqual(bsplineSurface(s,t,v));
      }
    }
  }
});

test("grid culling retains all eight nearest projection seeds in order, including ties", () => {
  const s={ctrl:[[0,1],[2,3]],ku:[-4,-4,5,5],kv:[.01,.01,2,2],du:1,dv:1};
  for(const [g,h] of [[24,24],[63,33],[24,1153]] as const) {
    const evaluate=(_:unknown,u:number,v:number)=>({p:[Math.cos(2*u),v,Math.sin(3*v)]});
    const xyz=projectionGrid(s,g,h,evaluate)!;
    for(const p of [[0,0,0],[4,3,5],[1,.02,.1],[-.9,1.5,.95]]) {
      const expected=[];
      for(let i=0;i<=g;i++)for(let j=0;j<=h;j++){
        const u=-4+9*i/g,v=.01+(2-.01)*j/h;
        expected.push({u,v,d:dist(p,evaluate(s,u,v).p)});
      }
      expected.sort((a,b)=>a.d-b.d);
      const actual:typeof expected=[];
      gridSeeds(s,g,h,xyz,p,actual);
      expect(actual).toEqual(expected.slice(0,8));
    }
    const tied=projectionGrid({...s},g,h,()=>({p:[3,0,4]}))!;
    const top:{u:number;v:number;d:number}[]=[];
    gridSeeds(s,g,h,tied,[0,0,0],top);
    expect(top).toEqual(Array.from({length:8},(_,j)=>({u:-4,v:.01+(2-.01)*j/h,d:5})));
  }
});

test("bevel tooth fits require the entire rational surface to rotate with the trim", () => {
  const cone = {type:"cone", p:[3,2,1], a:[0,0,1], angle:Math.PI/4, r:1};
  const ctrl = Array.from({length:4}, (_,i) => [[4,i*.3+2,1],[5,i*.2+2,2]]);
  const weights = [[1,1],[.8,.9],[.8,.9],[1,1]];
  const ku = [0,0,0,0,1,1,1,1], kv = [0,0,1,1];
  const rotate = ([x,y,z]:number[]) => [5-y,x-1,z];
  let calls = 0;
  function solve() {
    calls++;
    return {curve:{type:"bspline",ctrl:[[4,2,1],[4.5,2.5,1.5],[5,2.6,2]]},t0:0,t1:1,error:2e-11};
  }
  function fit(turn:boolean, patch:object={}, tolerant=false, limit=1e-8) {
    const cv = (p:number[]) => turn ? rotate(p) : p.slice();
    const s = {type:"bspline", du:3,dv:1,ku,kv,weights,ctrl:ctrl.map(row=>row.map(cv)),...patch};
    const a=cv([4,2,1]), b=cv([5,2.6,2]);
    return fitIntersection({sameSense:true,tolerant}, {surfaces:[cone,s],chart:[a,cv([4.5,2.5,1.5]),b]},a,b,limit,solve);
  }
  const before = fit(false);
  const after = fit(true);
  expect(calls).toBe(1);
  expect(after.curve.ctrl).toEqual(before.curve.ctrl.map(rotate));
  expect(after.error).toBeGreaterThan(before.error);
  fit(true,{weights:weights.map((row,i)=>i===1?[.8,.9000000001]:row)});
  fit(true,{kv:[0,0,2,2]});
  fit(true,{uPeriodic:true});
  fit(true,{ctrl:ctrl.map((row,i)=>row.map((v,j)=>i===2 && j===0 ? [2,3,4] : rotate(v)))});
  fit(true,{},true);
  fit(true,{},false,2.1e-11);
  expect(calls).toBe(7);
});

test("a signed revolved offset follows an open meridian beyond both end knots", () => {
  const basis = {type:"spun",a:[0,0,1],c:[0,0,0],sense:1,
    curve:{type:"bspline",dim:3,degree:1,knots:[0,0,1,1],ctrl:[[2,0,1],[2,0,-1]]}};
  const offset = {type:"offset",basis,d:.5};
  function spine(turn:boolean, radius=1, dy=0, support=offset, x=2.5) {
    const spin=([a,b,c]:number[])=>turn ? [-b,a,c] : [a,b,c];
    const chart=[spin([x,0,1.5]),spin([x,dy,0]),spin([x,0,-1.5])];
    const cylinder={type:"cylinder",a:[0,0,1],p:spin([x,radius,0]),r:radius};
    return {type:"intersection",chart,start:{p:chart[0]},end:{p:chart[2]},surfaces:[support,cylinder]};
  }
  let calls=0;
  function solve(limit:number) {
    calls++;
    return {curve:{type:"bspline",ctrl:[[2.5,0,1.5],[2.5,0,0],[2.5,0,-1.5]]},error:limit*.25};
  }
  const original=fitSpunSpine(spine(false),1e-9,solve);
  const copy=fitSpunSpine(spine(true),1e-9,solve);
  expect(calls).toBe(1);
  expect(copy.curve.ctrl[2]).toEqual([0,2.5,-1.5]);
  expect(original.curve.ctrl[2]).toEqual([2.5,0,-1.5]);
  expect(original.error).toBeLessThan(1e-11);
  const cache = new Map();
  const q=spunFoot(offset,[0,2.7,1.5],cache);
  expect(q.q).toEqual([0,2.5,1.5]);
  expect(q.d).toBeCloseTo(.2,12);
  expect(spunFoot(offset,[-3,0,-1.5],cache).q).toEqual([-2.5,0,-1.5]);
  expect(spunFoot(basis,[0,3,.7],cache).q).toEqual([0,2,.7]);
  fitSpunSpine(spine(true,.9),1e-9,solve);
  fitSpunSpine(spine(true,1,1e-5),1e-9,solve);
  expect(calls).toBe(3);
  const flipped={...offset,basis:{...basis,sense:-1}};
  expect(prepareSpunSpine(spine(false,1,0,flipped))).toBeUndefined();
  expect(prepareSpunSpine(spine(false,1,0,flipped,1.5))).toBe(flipped);
  expect(spunFoot(flipped,[0,2,0],cache).q).toEqual([0,1.5,0]);
  const skew={...basis,curve:{...basis.curve,ctrl:[[2,0,1],[2,.1,-1]]}};
  expect(prepareSpunSpine(spine(false,1,0,{...offset,basis:skew}))).toBeUndefined();
  expect(spunFoot(skew,[0,2,0],cache)).toBeUndefined();
});

test("adaptive fit uses the same parameter after every full tangent search", () => {
  function reference(c:any, q:number[], t:number) {
    for (let iter=0; iter<40; iter++) {
      const {p,d}=evaluateSpine(c,t);
      const dd=d[0]*d[0]+d[1]*d[1]+d[2]*d[2];
      if (!dd) break;
      const step=((q[0]!-p[0])*d[0]+(q[1]!-p[1])*d[1]+(q[2]!-p[2])*d[2])/dd;
      const next=Math.min(c.knots[c.ctrl.length],Math.max(c.knots[c.degree],t+step));
      if (Math.abs(next-t)<1e-16) break;
      t=next;
    }
    return t;
  }
  for (const count of [12,32]) {
    const knots=Array.from({length:count}, (_,i)=>(i/(count-1))**1.2);
    const source=interp(knots.map(t=>[Math.sin(t*15),Math.cos(t*15),t*t]),knots,3);
    const c={...source,type:"bspline"};
    for (const curve of [c,{...c,weights:knots.map(t=>1+t)}]) {
      for (const seed of [0,1,.084,.512,.79,...knots]) {
        for (const q of [[0,0,0],[4,-3,0],[0,2,1],[-7,0,.3],[-1,0,.88]]) {
          expect(fitParameter(curve,q,seed)).toBe(reference(curve,q,seed));
        }
      }
    }
  }
  // A target far below a concave parabola makes the iteration alternate
  // between the two clamped ends, with both possible starting parities.
  const bounced={type:"bspline",degree:2,knots:[0,0,0,1,1,1],ctrl:[[-1,1,0],[0,-1,0],[1,1,0]]};
  for (const seed of [0,.1,1,.9]) {
    expect(fitParameter(bounced,[0,-20,0],seed)).toBe(reference(bounced,[0,-20,0],seed));
  }
});
