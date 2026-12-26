// Many gear teeth share a cone. Solving the same cone/extrusion
// intersection from scratch at every tooth is expensive in QuickJS.
// Keep only rigid copies of a verified fit on the SAME cone.
import { add, cross, dot, mul, norm, sub } from "sldprt/src/geom/eval.js";

const rotations = new WeakMap();

function sameKnots(a, b) {
  return a.length === b.length && a.every((v, i) => v === b[i]);
}

function frame(cone, start) {
  const z = cone.a;
  const y = cross(z, sub(start, cone.p));
  const length = norm(y);
  if (!(length > 1e-8 && Math.abs(norm(z)-1) < 1e-14)) return;
  const tangent = mul(y, 1/length);
  return [cross(tangent,z), tangent, z];
}

function rotate(p, origin, from, to) {
  const q = sub(p, origin);
  return add(origin, add(mul(to[0], dot(q,from[0])),
    add(mul(to[1], dot(q,from[1])), mul(to[2], dot(q,from[2])))));
}

export function fitIntersection(e, c, p0, p1, tolerance, solve) {
  const [cone, sweep] = c.surfaces;
  const profile = sweep.curve;
  // A non-rational swept profile parallel to the axis defines a single
  // height on the cone at each profile parameter. Reject shallow slopes
  // and keep the general solver for all other kinds of intersections.
  if (!p0 || !p1 || e.tolerant || cone.type !== "cone" || sweep.type !== "swept" ||
      profile.type !== "bspline" || profile.closed || profile.periodic || profile.weights ||
      profile.ctrl.length > 256 || profile.dim !== 3 || !c.chart?.length || c.chart.length > 256 ||
      !(Math.abs(Math.tan(cone.angle)) >= 0.1 && norm(cross(cone.a,sweep.d)) < 1e-14)) {
    return solve(e, c, p0, p1, tolerance);
  }
  const axes = frame(cone, p0);
  if (!axes) return solve(e, c, p0, p1, tolerance);
  const entries = rotations.get(cone) ?? [];
  // Confirm the entire control polygon, knots, oriented endpoints and
  // section chart. Nothing is reused on the basis of a rounded key.
  const points = [p0, p1, ...c.chart, ...profile.ctrl];
  for (const ref of entries) {
    if (ref.sense !== e.sameSense || ref.degree !== profile.degree ||
        ref.points.length !== points.length || !sameKnots(ref.knots,profile.knots) ||
        !(ref.fit.error + 2e-12 <= tolerance)) continue;
    const transform = p => rotate(p, cone.p, ref.axes, axes);
    if (!points.every((p,i) => norm(sub(p, transform(ref.points[i]))) < 1e-13)) continue;
    const ctrl = ref.fit.curve.ctrl.map(transform);
    return {...ref.fit, curve:{...ref.fit.curve,ctrl}, error:ref.fit.error + 2e-12};
  }
  const fit = solve(e, c, p0, p1, tolerance);
  if (entries.length < 8 && fit.curve?.type === "bspline" && !fit.ringStart &&
      fit.curve.ctrl.length <= 512 && fit.error + 2e-12 <= tolerance) {
    entries.push({axes, points, sense:e.sameSense, degree:profile.degree, knots:profile.knots, fit});
    rotations.set(cone, entries);
  }
  return fit;
}
