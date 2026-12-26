import { curveProject, dist } from "sldprt/src/geom/eval.js";

// An OCCT edge can be just one half of a fitted, closed intersection.
// The two end tangents of the *whole* spline need not match. Giving XT
// the unused half as well can cause a G1 fault at the edge's vertex.
// Insert the trims as full knots, then keep the exact arc on
// the correct side. No sampling or refitting of the control polygon.
export function trimClosedSpline(c, start, end) {
  if (c.type !== "bspline" || !c.closed || c.periodic || !start || !end) return c;
  const { degree: d, weights } = c;
  if (d < 1 || d > 25 || c.ctrl.length > 4096 ||
      c.knots.length !== c.ctrl.length+d+1 ||
      (weights && (weights.length !== c.ctrl.length || !weights.every(w => w > 0 && Number.isFinite(w))))) return c;
  const knots = c.knots;
  const lo = knots[d], hi = knots[c.ctrl.length];
  if (lo !== knots[0] || hi !== knots.at(-1) || !(lo < hi) ||
      dist(c.ctrl[0],c.ctrl.at(-1)) > 1e-12) return c;
  const left = dist(start,c.ctrl[0]) < 1e-10;
  const right = dist(end,c.ctrl.at(-1)) < 1e-10;
  if (left && right) return c;
  function parameter(point) {
    const hit = curveProject(c,point);
    if (!(hit.d < 1e-10 && hit.t > lo && hit.t < hi)) return NaN;
    // Avoid adding a new, near-coincident knot at an existing trim.
    const near = knots.find(k => Math.abs(k-hit.t) <= (hi-lo)*1e-12);
    return near ?? hit.t;
  }
  const a = left ? lo : parameter(start);
  const b = right ? hi : parameter(end);
  if (!(a < b && b-a > (hi-lo)*1e-12)) return c; // includes seam-crossing arcs
  let arc = c;
  if (a > lo) arc = split(arc, a, false);
  if (b < hi && arc) arc = split(arc, b, true);
  if (!arc || !(dist(arc.ctrl[0],start)<1e-10 && dist(arc.ctrl.at(-1),end)<1e-10)) return c;
  return arc;
}

function split(c, t, left) {
  const { degree:d, weights } = c;
  const knots = c.knots.slice();
  let k = knots.findIndex(v => v > t) - 1;
  let s = knots.reduce((count,v) => count + (v === t ? 1 : 0),0);
  if (s > d || k < d || k >= c.ctrl.length) return null;
  let ctrl = weights ? c.ctrl.map((p,i) => [...p.map(x => x*weights[i]),weights[i]]) : c.ctrl;
  for (;s < d; s++,k++) {
    const next = ctrl.slice(0,k-d+1);
    for (let i=k-d+1; i<=k-s; i++) {
      const alpha = (t-knots[i]) / (knots[i+d]-knots[i]);
      if (!(alpha >= 0 && alpha <= 1)) return null;
      next.push(ctrl[i].map((x,j) => (1-alpha)*ctrl[i-1][j]+alpha*x));
    }
    ctrl = next.concat(ctrl.slice(k-s));
    knots.splice(k+1,0,t);
  }
  ctrl = left ? ctrl.slice(0,k-d+1) : ctrl.slice(k-d);
  const arc = { ...c, closed: false, ctrl,
    knots: left ? knots.slice(0,k+1).concat(t) : [t,...knots.slice(k-d+1)] };
  if (weights) {
    arc.weights = ctrl.map(p => p[3]);
    arc.ctrl = ctrl.map(p => p.slice(0,3).map(x => x/p[3]));
  }
  return arc;
}
