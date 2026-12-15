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

export function analyticIntersections(model) {
  for (const edge of model.edges.values()) {
    const c = edge.curve.type === "trimmed" ? edge.curve.basis : edge.curve;
    if (c.type !== "intersection" || !edge.v) continue;
    const spun = c.surfaces.find(s => s.type === "spun");
    const plane = c.surfaces.find(s => s.type === "plane");
    if (!spun || !plane) continue;
    const [a,b] = edge.v.map(v => model.vertices.get(v).p);
    const curve = spunConic(spun, plane, a, b);
    if (curve) {
      if (!edge.sameSense) curve.ctrl.reverse();
      edge.curve = curve;
    }
  }
  return model;
}
