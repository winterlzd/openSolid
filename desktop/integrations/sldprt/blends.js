// A rolling edge blend between a plane and a sharp intersection can have
// several nearby stations along its spine. Reprojecting an interior point
// onto the nearest station may jump to another section of the fillet.
// Use the two explicit end arcs as limits and compare at fixed stations.
import { add, sub, mul, dot, norm, dist, curvePoint, curveProject, bsplineSurface } from "sldprt/src/geom/eval.js";
import { contact, interp, spineOf } from "sldprt/src/brep/fit.js";

function patch(b, ends, vertices) {
  const r = Math.abs(b.range[0]), {curve:spine,error} = spineOf(b,1e-8);
  if (spine.type !== "bspline" || !(r>0) || Math.abs(Math.abs(b.range[1])-r)>1e-12) return null;
  const cache = new Map();
  const bounds = ends.map(e => {
    const {t,d} = curveProject(spine,e.curve.c);
    if (!(d<1e-8 && Math.abs(e.curve.r-r)<1e-10)) throw Error("混接面端部圆弧与脊线不符");
    const p = curvePoint(spine,t);
    const a = contact(b,0,p,cache), z = contact(b,1,p,cache);
    const [v,w] = e.v.map(id=>vertices.get(id).p);
    const mismatch = Math.min(Math.max(dist(a,v),dist(z,w)),Math.max(dist(a,w),dist(z,v)));
    if (!(mismatch<1e-8)) throw Error("混接面端部接触点不一致");
    return {t,mismatch};
  }).sort((a,z)=>a.t-z.t);
  const [lo,hi] = bounds.map(x=>x.t);
  if (!(hi>lo)) return null;
  let maxContact = Math.max(error,...bounds.map(x=>x.mismatch));
  const sections = new Map();
  function section(u) {
    if (sections.has(u)) return sections.get(u);
    const center = curvePoint(spine,lo+u*(hi-lo));
    const a = contact(b,0,center,cache), z = contact(b,1,center,cache);
    const x = sub(a,center), y = sub(z,center);
    maxContact = Math.max(maxContact,Math.abs(norm(x)-r),Math.abs(norm(y)-r));
    const w = Math.sqrt((1+dot(x,y)/(norm(x)*norm(y)))/2);
    if (!(w>0.1)) throw Error("混接面圆弧跨度过大");
    const mid = add(mul(center,w),mul(add(x,y),0.5/w));
    const q = [[...a,1],[...mid,w],[...z,1]];
    sections.set(u,q);
    return q;
  }
  for (let count=16; count<=256; count*=2) {
    const us=Array.from({length:count+1},(_,i)=>i/count), rows=us.map(section);
    const cols=[0,1,2].map(j=>interp(rows.map(row=>row[j]),us,3));
    const weights=us.map((_,i)=>cols.map(col=>col.ctrl[i][3]));
    if (!weights.every(row=>row.every(w=>w>0))) continue;
    const ctrl=us.map((_,i)=>cols.map((col,j)=>mul(col.ctrl[i].slice(0,3),1/weights[i][j])));
    const surface={type:"bspline", du:3,dv:2,ctrl,weights,ku:cols[0].knots,kv:[0,0,0,1,1,1],
      uClosed:false,vClosed:false,fitted:"blend",spine,radius:r,uRange:[lo,hi]};
    Object.defineProperty(surface,"blend",{value:b});
    let maxError=0;
    for (let i=0;i<count;i++) for (const f of [0.25,0.5,0.75]) {
      const u=(i+f)/count, [a,m,z]=section(u);
      for (const v of [0,0.25,0.5,0.75,1]) {
        const p=(1-v)*(1-v), q=2*v*(1-v), t=v*v;
        const expected=mul(add(add(mul(a,p),mul(m,q)),mul(z,t)),1/(p+q*m[3]+t));
        maxError=Math.max(maxError,dist(expected,bsplineSurface(surface,u,v).p));
      }
    }
    if (maxError+maxContact < 1e-8) return {surface, error:maxError+maxContact};
  }
  throw Error("混接面在指定误差内无法拟合");
}

export function resolveEdgeBlends(model) {
  let fitted = 0, maxError = 0;
  for (const face of model.faces) {
    const b = face.surface;
    if (b.type!=="blend" || b.blendType!=="E" || b.surfaces[0]?.type!=="plane" ||
        b.surfaces[1]?.type!=="blend" || !b.surfaces[1].range.every(r=>r===0) ||
        face.loops.length!==1 || face.loops[0].coedges.length!==4) continue;
    const es=face.loops[0].coedges.map(c=>model.edges.get(c.edge));
    const ends=es.filter(e=>e.v && e.curve.type==="circle");
    if (ends.length!==2 || es.filter(e=>e.curve.type==="intersection").length!==2) continue;
    const result=patch(b,ends,model.vertices);
    if (!result) continue;
    face.surface=result.surface;
    maxError=Math.max(maxError,result.error);
    fitted++;
  }
  return {fitted,maxError};
}
