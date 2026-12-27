import { expect, test } from "bun:test";
import { curvePoint } from "sldprt/src/geom/eval.js";
import { boundedRevolution } from "../integrations/sldprt/spun-profile.js";
import { encodeSolid } from "../integrations/sldprt/partition-writer.js";
import { parse } from "sldprt/src/parasolid/xt.js";

const axis = [0,1,0], normal = [0,0,1], x = [1,0,0];
function profile(offset: number, lo: number, hi: number, reverse: boolean) {
  const curve = {type:"circle", n:normal, x, c:[offset,0,0], r:.005};
  const surface = {type:"spun", c:[0,0,0], a:axis, curve};
  const rim = (id: number, p: number[]) => ({id, v:[id,id], sameSense:true,
    curve:{type:"circle", n:axis, x, c:[0,p[1],0], r:p[0]}});
  const [a,b] = [curvePoint(curve,lo),curvePoint(curve,hi)];
  const seam = {id:3, v:reverse ? [2,1] : [1,2], sameSense:!reverse, curve:{...curve,seam:true}};
  const coedges = [{edge:1,sense:true},{edge:3,sense:!reverse},{edge:2,sense:false},{edge:3,sense:reverse}];
  const face = {surface, sameSense:true, loops:[{coedges}]};
  const vertices = new Map([[1,{id:1,p:a}],[2,{id:2,p:b}]]);
  const edges = new Map([rim(1,a),rim(2,b),seam].map(e => [e.id,e]));
  return {model:{faces:[face],edges,vertices,sheet:true}, face};
}

test("spun circle crossing the axis keeps the exact arc across zero in either edge direction", () => {
  for (const offset of [-.002,.00025]) for (const reverse of [true,false]) {
    const {model,face} = profile(offset,-.32,.015,reverse);
    const s = boundedRevolution(model,face);
    expect(s.curve.type).toBe("bspline");
    expect(face.surface.curve.type).toBe("circle");
    for (const t of [0,.25,.5,.75,1]) {
      const [r,h,z] = curvePoint(s.curve,t);
      expect(r).toBeGreaterThan(0);
      expect(z).toBe(0);
      expect(Math.hypot(r-offset,h)).toBeCloseTo(.005,13);
    }
    expect(curvePoint(s.curve,.5)[1]).toBeCloseTo(.005*Math.sin((-.32+.015)/2),13);
    const packet = parse(encodeSolid([model]),true);
    expect(packet.error).toBeFalsy();
    const spun = packet.nodes.find((n:any)=>n.type===68).values;
    expect(packet.nodes.find((n:any)=>n.index===spun.profile).type).toBe(134);
    expect(spun.start_param).toBeNull();
    expect(spun.end_param).toBeNull();
  }
});

test("a non-intersecting circle is unchanged, an ambiguous or self-intersecting arc is rejected", () => {
  const ring = profile(.006,-.32,.01,false);
  expect(boundedRevolution(ring.model,ring.face)).toBe(ring.face.surface);
  const bad = profile(-.002,-.32,.01,false);
  bad.face.loops[0].coedges.pop();
  expect(() => boundedRevolution(bad.model,bad.face)).toThrow();
  const over = profile(-.002,-.32,1.7,false);
  expect(() => boundedRevolution(over.model,over.face)).toThrow();
  const off = profile(.001,-.32,.015,false);
  off.model.vertices.get(1)!.p[2] += .0001;
  expect(() => boundedRevolution(off.model,off.face)).toThrow();
});
