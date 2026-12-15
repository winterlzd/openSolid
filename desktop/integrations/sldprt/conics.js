// Intersect an oblique straight-line surface of revolution with a plane.
// A generic surface march is ill-conditioned for an unbounded generatrix.
// In the plane this is a conic. Its tangent intersection and the polar form
// of the quadric give a rational quadratic Bézier with no fitted segments.
import { add, sub, mul, dot, cross, norm, unit, curvePoint } from "sldprt/src/geom/eval.js";

export function spunConic(spun, plane, a, b) {
  if (spun?.curve?.type !== "line" || plane?.type !== "plane") return null;
  const axis = unit(spun.a), normal = unit(plane.n);
  const dz = dot(spun.curve.d, axis);
  if (Math.abs(dz) < 1e-9 || norm(cross(axis,normal)) < 1e-9) return null;
  const slope = mul(spun.curve.d, 1 / dz);
  // u is the displacement from the axis. v is its counterpart on the
  // generating line at exactly the same axial height.
  const radial = p => {
    const z = dot(sub(p, spun.c), axis);
    const center = add(spun.c, mul(axis, z));
    const v = sub(add(spun.curve.p, mul(slope, dot(sub(center, spun.curve.p), axis))), center);
    return [sub(p, center), v];
  };
  function gradient(p) {
    const [u,v] = radial(p);
    return sub(u, mul(axis, dot(v, slope)));
  }
  function polar(p,q) {
    const [u,v] = radial(p), [x,y] = radial(q);
    return dot(u,x)-dot(v,y);
  }
  const tangent = cross(normal, gradient(a)), end = gradient(b);
  const divisor = dot(end,tangent);
  if (Math.abs(divisor) < 1e-12 * norm(end) * norm(tangent)) return null;
  const mid = add(a, mul(tangent, dot(end,sub(b,a)) / divisor));
  const w = Math.sqrt(-polar(a,b) / (2*polar(mid,mid)));
  if (!(w > 1e-6 && w < 1e6)) return null;
  const curve = {type:"bspline", degree:2, dim:3, closed:false, ctrl:[a,mid,b],
    weights:[1,w,1], knots:[0,0,0,1,1,1]};
  // Reject a vertex outside the intersection, or a branch that folds in
  // axial height. Let the original solver handle the non-monotonic case.
  const deltaZ = dot(sub(b,a),axis);
  let previous = -1;
  for (let i=0; i<=64; i++) {
    const p = curvePoint(curve,i/64), [u,v] = radial(p);
    const h = dot(sub(p,a),axis) / deltaZ;
    if (!(h >= previous - 1e-10 && h >= -1e-10 && h <= 1+1e-10 &&
          Math.abs(norm(u)-norm(v)) < 1e-10 && Math.abs(dot(sub(p,plane.p),normal)) < 1e-10)) return null;
    previous = h;
  }
  return curve;
}

// A ruled NURBS cut at constant transverse parameter can be an exact circle.
// For a closed intersection chart both end points may admit two arcs. Follow
// the chart's winding instead of the shorter path between projected endpoints.
export function ruledCircle(s, plane, chart, a, b) {
  if (s?.type !== "bspline" || s.dv !== 1 || ![2,3].includes(s.du) ||
      !s.weights || !chart || chart.length < 5 || norm(sub(chart[0],chart.at(-1))) > 1e-10) return null;
  const height = p => dot(sub(p, plane.p),plane.n);
  const ctrl = [], weights = [];
  let t;
  for (let i=0; i<s.ctrl.length; i++) {
    const row = s.ctrl[i], w = s.weights[i];
    if (row.length !== 2 || w.length !== 2 || !(w[0] > 0) || w[0] !== w[1]) return null;
    const h0 = height(row[0]), h1 = height(row[1]);
    if (Math.abs(h0-h1) < 1e-11) return null;
    const u = h0/(h0-h1);
    if (!(u>=0 && u<=1) || (t !== undefined && Math.abs(t-u)>1e-11)) return null;
    t = u;
    ctrl.push(add(row[0],mul(sub(row[1],row[0]),u)));
    weights.push(w[0]);
  }
  if (ctrl.length < 3 || norm(sub(ctrl[0],ctrl.at(-1))) > 1e-10) return null;
  const p = chart[0], v = sub(chart[Math.floor(chart.length/3)],p);
  const w = sub(chart[Math.floor(2*chart.length/3)],p), z = cross(v,w);
  if (!(norm(z)>1e-12)) return null;
  const d = add(mul(cross(w,z),dot(v,v)),mul(cross(z,v),dot(w,w)));
  const c = add(p,mul(d,0.5/dot(z,z))), r = norm(sub(p,c)), n = unit(z);
  if (!(r > 1e-8 && norm(cross(n,plane.n))<1e-9)) return null;
  const onCircle = q => Math.abs(height(q))<1e-10 && Math.abs(norm(sub(q,c))-r)<1e-10;
  if (![a,b].every(onCircle) || !chart.every(onCircle)) return null;
  for (let i=1; i<chart.length; i++) {
    if (dot(n,cross(sub(chart[i-1],c),sub(chart[i],c))) < -1e-10*r*r) return null;
  }
  const curve = {type:"bspline", degree:s.du, ctrl, weights, knots:s.ku};
  // Squared radius after clearing the denominator has degree at most 2d
  // on each knot span. Verify the entire section, not just the trim chart.
  const steps = 4*s.du;
  for (let i=s.du; i<ctrl.length; i++) {
    const lo=s.ku[i], hi=s.ku[i+1];
    if (hi<=lo) continue;
    for (let j=0; j<=steps; j++)
      if (!onCircle(curvePoint(curve,lo+(hi-lo)*j/steps))) return null;
  }
  return {type:"circle", c, r, n, x:unit(sub(p,c))};
}

export function analyticIntersections(model) {
  for (const edge of model.edges.values()) {
    const c = edge.curve.type === "trimmed" ? edge.curve.basis : edge.curve;
    if (c.type !== "intersection" || !edge.v) continue;
    const spun = c.surfaces.find(s => s.type === "spun");
    const plane = c.surfaces.find(s => s.type === "plane");
    if (!plane) continue;
    const [a,b] = edge.v.map(v => model.vertices.get(v).p);
    if (!spun) {
      const surface = c.surfaces.find(s => s.type === "bspline");
      const circle = ruledCircle(surface, plane, c.chart, a, b);
      if (circle) edge.curve = circle;
      continue;
    }
    const curve = spunConic(spun, plane, a, b);
    if (curve) {
      if (!edge.sameSense) curve.ctrl.reverse();
      edge.curve = curve;
    }
  }
  return model;
}
