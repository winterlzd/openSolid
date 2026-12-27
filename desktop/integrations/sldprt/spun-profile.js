// OCCT describes a circular profile by its full circle. When that circle
// crosses the axis, revolving the unused part produces an invalid XT
// surface even if the trimming edges look right. For a full turn bounded
// by two rims and one repeated seam, keep just the exact rational arc.
import { add, sub, dot, cross, norm, mul, curveProject, curvePoint } from "sldprt/src/geom/eval.js";

export function boundedRevolution(model, face) {
  const s = face.surface;
  if (s.type !== "spun" || s.curve.type !== "circle") return s;
  const g = s.curve, delta = sub(g.c,s.c);
  if (Math.abs(dot(g.n,s.a)) > 1e-10 || Math.abs(dot(delta,g.n)) > 1e-11 ||
      norm(cross(delta,s.a)) > g.r) return s;
  const fail = () => { throw Error("Cannot bound a circular profile crossing its rotation axis"); };
  const loop = face.loops[0];
  if (face.loops.length !== 1 || loop.coedges.length !== 4) return fail();
  const edges = loop.coedges.map(c => model.edges.get(c.edge));
  const seam = edges.find(e => e.curve.seam);
  if (!seam || edges.filter(e => e === seam).length !== 2 ||
      seam.v[0] === seam.v[1] || seam.curve.type !== "circle" ||
      norm(sub(g.c,seam.curve.c)) > 1e-11 || Math.abs(g.r-seam.curve.r) > 1e-11 ||
      norm(cross(g.n,seam.curve.n)) > 1e-10) return fail();
  const rims = edges.filter(e => e !== seam);
  for (const id of seam.v) {
    const edge = rims.find(e => e.v[0] === id && e.v[1] === id);
    if (!edge || edge.curve.type !== "circle" || norm(cross(edge.curve.n,s.a)) > 1e-10 ||
        norm(cross(sub(edge.curve.c,s.c),s.a)) > 1e-11) return fail();
  }
  const ends = seam.v.map(id => curveProject(g,model.vertices.get(id).p));
  if (ends.some(q => q.d > 1e-11)) return fail();
  if (seam.sameSense !== (dot(g.n,seam.curve.n) > 0)) ends.reverse();
  const a = ends[0].t, b = ends[1].t + (ends[1].t < a ? 2*Math.PI : 0);
  const w = Math.cos((b-a)/2);
  if (!(b > a && w > 1e-4)) return fail();
  const mid = sub(curvePoint(g,(a+b)/2),g.c);
  const ctrl = [curvePoint(g,a), add(g.c,mul(mid,1/w)), curvePoint(g,b)];
  const radial = cross(s.a,g.n);
  const r = ctrl.map(p => dot(sub(p,s.c),radial));
  if (!r.every(v => v > 1e-11) && !r.every(v => v < -1e-11)) return fail();
  return {...s, curve:{type:"bspline", degree:2, ctrl, knots:[0,0,0,1,1,1], weights:[1,w,1]}};
}
