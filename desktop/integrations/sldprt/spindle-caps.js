// A spindle torus crosses its axis. The periodic ring-torus splitter would
// include the other lobe beyond the pole. For a circular cap, revolve only
// the source meridian between its rim and its single on-axis vertex.
import { add, sub, mul, dot, cross, norm, unit } from "sldprt/src/geom/eval.js";
import { split } from "sldprt/src/brep/split.js";

function capFace(model, face) {
  const s = face.surface;
  const pole = face.loops.find(l => !l.coedges.length)?.vertex;
  const rim = face.loops.find(l => l.coedges.length);
  const edge = model.edges.get(rim?.coedges[0].edge);
  const circle = edge?.curve, tip = model.vertices.get(pole)?.p;
  if (face.loops.length !== 2 || !tip || rim?.coedges.length !== 1 || edge?.v ||
      circle?.type !== "circle" || !(s.R > 0 && s.R < s.r && circle.r > s.R &&
        norm(cross(circle.n, s.a)) < 1e-10 && norm(cross(sub(circle.c, s.c), s.a)) < 1e-10 &&
        norm(cross(sub(tip, s.c), s.a)) < 1e-10)) return;
  const center = add(s.c, mul(s.x, s.R));
  const start = add(circle.c, mul(s.x, circle.r));
  const a = sub(start, center), b = sub(tip, center);
  const w2 = (1 + dot(unit(a), unit(b))) / 2;
  const sign = Math.sign(dot(b, s.a));
  const winding = Math.sign(dot(circle.n, s.a)) * (rim.coedges[0].sense === edge.sameSense ? 1 : -1);
  if (!(Math.abs(norm(a)-s.r) < 1e-10 && Math.abs(norm(b)-s.r) < 1e-10 &&
        sign * dot(a, s.a) > 0 && w2 > 0.5 && winding === (face.sameSense ? sign : -sign))) return;
  // Exact rational quadratic circular arc. Keep v increasing towards +axis.
  const ctrl = [start, add(center, mul(add(a, b), 0.5 / w2)), tip];
  if (sign < 0) ctrl.reverse();
  const curve = {type:"bspline", degree:2, knots:[0,0,0,1,1,1], ctrl, weights:[1, Math.sqrt(w2), 1]};
  return {pole, circle, sign, torus:s, face:{...face, loops:[rim], surface:{type:"spun", c:s.c, a:s.a, curve}}};
}

export function splitWithCaps(model) {
  const caps = new Map();
  const faces = model.faces.map(f => {
    if (f.surface.type !== "torus" || f.surface.R > f.surface.r || !f.loops.some(l => !l.coedges.length)) return f;
    const cap = capFace(model, f);
    if (!cap) throw Error("无法验证自交环面的圆形边界和极点");
    caps.set(f.id, cap);
    return cap.face;
  });
  const out = split({...model, faces});
  if (!caps.size) return out;
  // The adjacent wall supplies the split rim. Share each meridian between
  // exactly two consecutive patches and retain the original pole ID.
  let next = 1;
  for (const e of out.edges.keys()) next = Math.max(next, e + 1);
  for (const f of out.faces) next = Math.max(next, f.id + 1);
  const pieces = new Map();
  out.faces = out.faces.flatMap(f => {
    const cap = caps.get(f.source);
    if (!cap) return [f];
    const {pole, circle, sign, torus:s} = cap;
    const seams = new Map();
    const seam = id => {
      if (seams.has(id)) return seams.get(id);
      const x = unit(sub(out.vertices.get(id).p, circle.c));
      const curve = {type:"circle", c:add(s.c, mul(x, s.R)), n:cross(x, s.a), x, r:s.r};
      const key = next++;
      out.edges.set(key, {id:key, source:"seam", v:[id, pole], curve, sameSense:sign > 0});
      seams.set(id, key);
      return key;
    };
    const patches = f.loops[0].coedges.map(co => {
      const v = out.edges.get(co.edge).v;
      if (v[0] === v[1]) throw Error("自交环面的圆形边界缺少分割点");
      const coedges = [co, {edge:seam(v[co.sense ? 1 : 0]), sense:true}, {edge:seam(v[co.sense ? 0 : 1]), sense:false}];
      return {...f, id:next++, loops:[{coedges}]};
    });
    pieces.set(f.id, patches.map(p => p.id));
    return patches;
  });
  for (const b of out.bodies) for (const r of b.regions) for (const shell of r.shells) {
    for (const key of ["faces", "reversed"]) shell[key] = shell[key].flatMap(id => pieces.get(id) ?? [id]);
  }
  return out;
}
