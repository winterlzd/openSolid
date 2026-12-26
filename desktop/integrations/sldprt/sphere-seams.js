// Periodic splitting may create a new corner where the source face already
// had a vertex at the pole. Only weld artificial spherical seams to the
// adjacent source vertex in the same loop. Never proximity-weld a model.
import { dist, dot, sub } from "sldprt/src/geom/eval.js";

// At an existing pole the periodic splitter may take a detour to
// the synthetic opposite pole and straight back, on the SAME face.
// Neither seam has a neighbour. One of the trims stops before the pole
// even though its vertex is the pole. Only discard this inconsistent
// pair, never a real pair of meridians bounding two hemispheres.
function removePoleDetour(model, u, v) {
  const {edge:a, face, coedges} = u, b = v.edge;
  if (coedges !== v.coedges || coedges.length < 4 ||
      dist(a.curve.n, b.curve.n.map(x => -x)) >= 1e-10) return;
  const s = face.surface, [start,end] = a.v.map(id => model.vertices.get(id));
  if (!start.corner || end.corner || !(s.r > 0) ||
      ![a,b].every(e => dist(e.curve.c, s.c) < 1e-11 && Math.abs(e.curve.r-s.r) < 1e-11 &&
        Math.abs(e.t0 + Math.PI/2) < 1e-10) ||
      !(Math.abs(dot(sub(start.p,s.c),s.a)+s.r) < 1e-11 &&
        Math.abs(dot(sub(end.p,s.c),s.a)-s.r) < 1e-11)) return;
  const poles = [a.t1,b.t1].sort((x,y) => x-y);
  if (!(poles[0] > -Math.PI/2 && poles[0] < Math.PI/2-1e-8 &&
      Math.abs(poles[1]-Math.PI/2) < 1e-10)) return;
  const [back,out] = u.current.sense ? [v.current,u.current] : [u.current,v.current];
  const i = coedges.indexOf(back);
  if (i < 0 || coedges[(i+1)%coedges.length] !== out) return;
  coedges.splice(i,1);
  coedges.splice(i % coedges.length,1);
}

export function joinSphereSeams(model) {
  const aliases = new Map(), uses = [];
  for (const face of model.faces) {
    if (face.surface.type !== "sphere") continue;
    for (const {coedges} of face.loops) {
      for (const [i, current] of coedges.entries()) {
        const next = coedges[(i + 1) % coedges.length];
        const a = model.edges.get(current.edge), b = model.edges.get(next.edge);
        if (a.source === "seam") uses.push({face, coedges, current, edge:a});
        const v = a.v[current.sense ? 1 : 0], w = b.v[next.sense ? 0 : 1];
        if (v === w) continue;
        const p = model.vertices.get(v), q = model.vertices.get(w);
        if (!!p.corner === !!q.corner || (p.corner ? a : b).source !== "seam" ||
            !(dist(p.p, q.p) < 1e-11)) continue;
        const from = p.corner ? v : w, to = p.corner ? w : v;
        if (aliases.has(from) && aliases.get(from) !== to)
          throw Error("球面极点存在多个可能的源顶点");
        aliases.set(from, to);
      }
    }
  }
  if (!aliases.size) return;
  const groups = new Map(), changed = new Set();
  for (const use of uses) {
    const {face,edge} = use;
    if (edge.v.some(id => aliases.has(id))) changed.add(edge);
    edge.v = edge.v.map(id => aliases.get(id) ?? id);
    if (edge.v[0] === edge.v[1] || edge.curve.type !== "circle") continue;
    const key = [face.source, ...edge.v].join("/");
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(use);
  }
  // An oriented STEP arc is determined by its circle, endpoints and sense.
  // Keep independent source faces and opposite arcs on the same circle apart.
  for (const group of groups.values()) {
    if (group.length !== 2) continue;
    const [u, v] = group, a = u.edge, b = v.edge;
    if (a === b || u.current.sense === v.current.sense ||
        a.sameSense !== b.sameSense || (!changed.has(a) && !changed.has(b))) continue;
    if (u.face === v.face) {
      removePoleDetour(model,u,v);
      continue;
    }
    if (dist(a.curve.c, b.curve.c) < 1e-11 && dist(a.curve.n, b.curve.n) < 1e-10 &&
        Math.abs(a.curve.r - b.curve.r) < 1e-11) {
      v.current.edge = a.id;
    }
  }
}
