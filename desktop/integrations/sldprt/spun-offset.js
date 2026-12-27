// A rolling-ball spine can extend beyond a revolved profile. Work in
// the meridian plane to avoid clamping a normal foot to the last knot.
// The offset sign follows the Parasolid (profile, angle) parameter order.
import { add, bsplineCurve, curveRange, dot, sub, mul, norm, dist } from "sldprt/src/geom/eval.js";

function meridian(s) {
  const {a:axis,c:origin,curve}=s.basis;
  if (curve.type!=="bspline" || curve.closed || curve.periodic || curve.dim!==3 ||
      curve.ctrl.length<2 || curve.ctrl.length>256 || !(Math.abs(norm(axis)-1)<1e-14)) return;
  const first=sub(curve.ctrl[0],origin);
  const ray=sub(first,mul(axis,dot(first,axis))), length=norm(ray);
  if (!(length>1e-8)) return;
  const radial=mul(ray,1/length);
  // A single radial half-plane is essential. A skew generatrix does
  // not revolve into circles with that same angular registration.
  for (const point of curve.ctrl) {
    const v=sub(point,origin), h=dot(v,axis), r=dot(v,radial);
    if (!(r>1e-8 && norm(sub(sub(v,mul(axis,h)),mul(radial,r)))<1e-13)) return;
  }
  const [lo,hi]=curveRange(curve), stations=[];
  const n=16*curve.ctrl.length;
  for (let i=0;i<=n;i++) {
    const t=lo+(hi-lo)*i/n, v=sub(bsplineCurve(curve,t).p,origin);
    stations.push([t,dot(v,axis),dot(v,radial)]);
  }
  const offset=s.basis.sense===-1 ? -s.d : s.d;
  return (p,near,amount=offset) => {
    const v=sub(p,origin), h=dot(v,axis), arm=sub(v,mul(axis,h)), r=norm(arm);
    if (!(r>1e-12)) return;
    const dir=mul(arm,1/r);
    let t=near?.t;
    if (t===undefined) {
      let best=Infinity;
      for (const station of stations) {
        const x=h-station[1], y=r-station[2], d=x*x+y*y;
        if (d<best) {t=station[0];best=d;}
      }
    }
    for (let i=0;i<28;i++){
      const clamped=Math.min(hi,Math.max(lo,t));
      const {p:pt,d}=bsplineCurve(curve,clamped);
      const dh=dot(d,axis), dr=dot(d,radial), delta=t-clamped;
      // Outside [lo,hi] the generator continues along the end tangent.
      const base=sub(pt,origin);
      const z=dot(base,axis)+dh*delta, radius=dot(base,radial)+dr*delta;
      const speed2=dh*dh+dr*dr, along=(h-z)*dh+(r-radius)*dr;
      if (!(speed2>0)) return;
      if (along*along <= 1e-26*speed2) {
        if (!(radius>0 && radius-amount*dh/Math.sqrt(speed2)>0)) return;
        const normal=mul(sub(mul(axis,dr),mul(dir,dh)),1/Math.sqrt(speed2));
        const q=add(add(origin,add(mul(axis,z),mul(dir,radius))),mul(normal,amount));
        return {t,q,n:normal,d:dot(sub(p,q),normal)};
      }
      t+=along/speed2;
    }
  };
}

const projections=new WeakMap();
export function spunFoot(s,p,cache) {
  const project=projections.get(s);
  if (!project) return;
  const near=cache?.get(s);
  const f=project(p,near) ?? (near && project(p));
  if (!f) throw Error("旋转轮廓的法向投影未收敛");
  if (cache) cache.set(s,{t:f.t});
  return f;
}

// Every supplied chart point and both end stations must be on
// both supports. The original surface and its sense stay unchanged.
export function prepareSpunSpine(c) {
  if (c.type!=="intersection" || !c.start?.p || !c.end?.p ||
      !c.chart?.length || c.chart.length>512) return;
  const s=c.surfaces.find(x=>x.type==="offset" && x.basis?.type==="spun");
  const other=c.surfaces.find(x=>x.type==="cone" || x.type==="cylinder");
  if (!s || !other || c.surfaces.length!==2 || !(Math.abs(s.d)>1e-8) ||
      !(Math.abs(norm(other.a)-1)<1e-14)) return;
  const foot=projections.get(s) ?? meridian(s);
  if (!foot) return;
  for(const p of [c.start.p,...c.chart,c.end.p]){
    const v=sub(p,other.p), h=dot(v,other.a);
    const radius=other.r+(other.type==="cone"?h*Math.tan(other.angle):0);
    if (!(Math.abs(norm(sub(v,mul(other.a,h)))-radius)<1e-8)) return;
    const f=foot(p);
    if (!f || !(dist(f.q,p)<1e-8)) return;
  }
  projections.set(s,foot);
  projections.set(s.basis,(p,near)=>foot(p,near,0));
  return s;
}
