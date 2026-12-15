// Periodic splitting may create a new corner where the source face already
// had a vertex at the pole. Only weld artificial spherical seams to the
// adjacent source vertex in the same loop. Never proximity-weld a model.
import { dist } from "sldprt/src/geom/eval.js";

export function joinSphereSeams(model) {
  const aliases = new Map(), uses = [];
  for (const face of model.faces) {
    if (face.surface.type !== "sphere") continue;
    for (const {coedges} of face.loops) {
      for (const [i, current] of coedges.entries()) {
        const next = coedges[(i + 1) % coedges.length];
        const a = model.edges.get(current.edge), b = model.edges.get(next.edge);
        if (a.source === "seam") uses.push({face, current, edge:a});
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
    if (a === b || u.face === v.face || u.current.sense === v.current.sense ||
        a.sameSense !== b.sameSense || (!changed.has(a) && !changed.has(b))) continue;
    if (dist(a.curve.c, b.curve.c) < 1e-11 && dist(a.curve.n, b.curve.n) < 1e-10 &&
        Math.abs(a.curve.r - b.curve.r) < 1e-11) {
      v.current.edge = a.id;
    }
  }
}
