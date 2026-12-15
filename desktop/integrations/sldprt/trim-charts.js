// An intersection shared by multiple edges may be a closed loop. Its first
// point appears twice. Nearest-index trimming can then follow the other arc,
// even retracing the preceding edge. Rebase a private chart in curve order.
import { dist } from "sldprt/src/geom/eval.js";
export function orientTrims(model) {
  for (const e of model.edges.values()) {
    const c = e.curve.type === "trimmed" ? e.curve.basis : e.curve;
    if (c.type !== "intersection" || !e.v || !c.chart || c.chart.length < 4 ||
        !(dist(c.chart[0],c.chart.at(-1))<1e-11)) continue;
    const [a,b] = e.v.map(id => model.vertices.get(id).p);
    if (dist(a,b)<1e-10) continue;
    const ring = c.chart.slice(0,-1);
    function closest(p) {
      let best=0;
      for(let i=1;i<ring.length;i++) if (dist(ring[i],p)<dist(ring[best],p)) best=i;
      return best;
    }
    const start=closest(e.sameSense?a:b), end=closest(e.sameSense?b:a);
    if (start === end) continue;
    const chart=ring.slice(start).concat(ring.slice(0,start));
    const local={...c,chart};
    e.curve=e.curve.type==="trimmed" ? {...e.curve,basis:local} : local;
  }
  return model;
}
