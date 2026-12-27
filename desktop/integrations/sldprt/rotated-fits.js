// Many gear teeth share a cone. Solving the same cone/flank
// intersection from scratch at every tooth is expensive in QuickJS.
// Keep only rigid copies of a verified fit on the SAME cone.
import { add, cross, dot, mul, norm, sub } from "sldprt/src/geom/eval.js";

import { prepareSpunSpine } from "./spun-offset.js";

const rotations = new WeakMap();

function sameParameters(a, b) {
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

// Compare the complete supporting geometry, including its parameter
// domain. A bevel gear can have a rational, non-affine tooth flank
// even though every ruling is straight. A different weight or knot
// invalidates the cached curve regardless of the endpoint agreement.
function flank(cone, s) {
  if (s.type === "swept" && norm(cross(cone.a,s.d)) < 1e-14) {
    const p = s.curve;
    if (p.type === "bspline" && !p.closed && !p.periodic && !p.weights &&
        p.ctrl.length <= 256 && p.dim === 3)
      return {points:p.ctrl, parameters:[p.degree,...p.knots]};
  }
  if (s.type !== "bspline" || s.fitted || s.du !== 3 || s.dv !== 1 ||
      s.uPeriodic || s.vPeriodic || s.uClosed || s.vClosed ||
      s.ku.length !== 8 || s.kv.length !== 4 || s.ctrl.length !== 4 ||
      !s.ctrl.every(row=>row.length===2) || s.weights?.length !== 4 ||
      !s.weights.every(row=>row.length===2 && row.every(w=>w>0 && Number.isFinite(w)))) return;
  return {points:s.ctrl.flat(), parameters:[s.sense,...s.ku,...s.kv,...s.weights.flat()]};
}

export function fitIntersection(e, c, p0, p1, tolerance, solve) {
  const [cone, surface] = c.surfaces;
  if (!p0 || !p1 || e.tolerant || cone.type !== "cone" || !c.chart?.length ||
      c.chart.length > 256 || !(Math.abs(Math.tan(cone.angle)) >= 0.1))
    return solve(e, c, p0, p1, tolerance);
  const profile = flank(cone,surface);
  if (!profile) return solve(e, c, p0, p1, tolerance);
  const axes = frame(cone, p0);
  if (!axes) return solve(e, c, p0, p1, tolerance);
  const entries = rotations.get(cone) ?? [];
  // Confirm the entire control polygon, knots, oriented endpoints and
  // section chart. Nothing is reused on the basis of a rounded key.
  const points = [p0, p1, ...c.chart, ...profile.points];
  for (const ref of entries) {
    if (ref.sense !== e.sameSense || ref.type !== surface.type ||
        ref.points.length !== points.length || !sameParameters(ref.parameters,profile.parameters) ||
        !(ref.fit.error + 2e-12 <= tolerance)) continue;
    const transform = p => rotate(p, cone.p, ref.axes, axes);
    if (!points.every((p,i) => norm(sub(p, transform(ref.points[i]))) < 1e-13)) continue;
    const ctrl = ref.fit.curve.ctrl.map(transform);
    return {...ref.fit, curve:{...ref.fit.curve,ctrl}, error:ref.fit.error + 2e-12};
  }
  const fit = solve(e, c, p0, p1, tolerance);
  if (entries.length < 8 && fit.curve?.type === "bspline" && !fit.ringStart &&
      fit.curve.ctrl.length <= 512 && fit.error + 2e-12 <= tolerance) {
    entries.push({axes, points, sense:e.sameSense, type:surface.type, parameters:profile.parameters, fit});
    rotations.set(cone, entries);
  }
  return fit;
}

const spines=new WeakMap();

// Repeated ports on the same revolved offset have congruent fillets.
// Both endpoints and every chart station must follow the rotation.
// Both supporting surfaces must also match, including the auxiliary
// cone/cylinder origin, axis, radius and angle. Never chain rotations.
export function fitSpunSpine(c, tolerance, solve) {
  const offset=prepareSpunSpine(c);
  if (!offset) return solve(tolerance);
  // Near a tangency, fitting the spine at the usual 1/10 curve
  // tolerance can move the contact edge more than a micron.
  const target=Math.min(tolerance,1e-11);
  const other=c.surfaces.find(x=>x!==offset);
  const {c:origin,a}=offset.basis;
  const axes=frame({p:origin,a},c.start.p);
  if (!axes || !(norm(cross(a,other.a))<1e-14)) return solve(target);
  const points=[c.start.p,c.end.p,...c.chart,other.p];
  const entries=spines.get(offset) ?? [];
  for (const ref of entries) {
    const s=ref.other;
    if (s.type!==other.type || s.r!==other.r || s.angle!==other.angle ||
        s.sense!==other.sense || norm(sub(s.a,other.a))>1e-14 ||
        ref.points.length!==points.length || !(ref.fit.error+2e-13<=target)) continue;
    const transform=p=>rotate(p,origin,ref.axes,axes);
    if (!points.every((p,i)=>norm(sub(p,transform(ref.points[i])))<1e-14)) continue;
    const ctrl=ref.fit.curve.ctrl.map(transform);
    return {curve:{...ref.fit.curve,ctrl},error:ref.fit.error+2e-13};
  }
  const fit=solve(target*.95);
  if (entries.length<8 && fit.curve?.type==="bspline" && fit.curve.ctrl.length<=2048 &&
      fit.error+2e-13<=target) {
    entries.push({other,axes,points,fit});
    spines.set(offset,entries);
  }
  return fit;
}
