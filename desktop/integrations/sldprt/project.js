// The geometry evaluator normally seeds every Newton solve with a new dense
// sampling of the same spline. During one import the intersection spines
// are immutable. Share their search grids but evaluate the final points and
// derivatives on the rational spline, never on the grid.
import { span, bsplineCurve, curveRange, curveProject, dot, sub, dist } from "sldprt/src/geom/eval.js";
const grids = new WeakMap();

// With two vertex-free rims there is no trim station. Projecting a
// finite set of chart points misses part of the seam on a closed spine.
export function fullBlendRange(sp, face, edges) {
  if (sp.type !== "bspline" || face.loops.length !== 2 || !face.loops.every(l => {
    if (l.coedges.length !== 1) return false;
    const edge = edges.get(l.coedges[0].edge);
    return edge && !edge.v;
  })) return null;
  const [a,b] = curveRange(sp);
  return b > a && dist(bsplineCurve(sp,a).p,bsplineCurve(sp,b).p) < 1e-11 ? [a,b] : null;
}

// polyFn starts from immutable, per-segment feet. Adaptive fitting asks
// for the same stations on every unchanged interval in each new round.
export function cachedStation(fn) {
  const points = new Map();
  return t => {
    if (points.has(t)) return points.get(t);
    const p = fn(t);
    if (points.size < 32768) points.set(t,p);
    return p;
  };
}

// The blend interpolator sets u linearly in the spine parameter. On tight
// bends a local closest-point iteration can jump to another station or
// oscillate forever. Compare with the actual rolling-ball section at u,
// in addition to the reader's radius and boundary contact checks. A large
// arc uses two rational quadratic spans. Reuse one section for all v probes.
const lastSection = new WeakMap();
export function blendStationError(point, section, t, v) {
  let entry = lastSection.get(section);
  if (!entry || t !== entry.t) {
    entry = { t, row: section(t).h };
    lastSection.set(section, entry);
  }
  const row = entry.row;
  if (row.length !== 3 && row.length !== 5) throw Error("不支持的圆角截面");
  const offset = row.length === 5 && v >= 0.5 ? 2 : 0;
  const u = row.length === 5 ? 2*v-offset/2 : v;
  const a = (1-u)*(1-u), b = 2*u*(1-u), c = u*u;
  const coord = j => a*row[offset][j]+b*row[offset+1][j]+c*row[offset+2][j];
  const w = coord(3);
  if (!(w > 0)) throw Error("无效的圆角截面权重");
  return Math.hypot(point[0]-coord(0)/w, point[1]-coord(1)/w, point[2]-coord(2)/w);
}

export function projectSpine(curve, p, seed, keep) {
  const n = curve.ctrl?.length;
  if (curve.type !== "bspline" || seed !== undefined || n < 16 || n > 4096)
    return curveProject(curve,p,seed,keep);
  let grid = grids.get(curve);
  if (!grid) {
    const [lo,hi] = curveRange(curve);
    const count = 16*n, xyz = new Float64Array((count+1)*3);
    for (let i=0;i<=count;i++) xyz.set(evaluateSpine(curve,lo+(hi-lo)*i/count).p,i*3);
    grid = {lo,hi,count,xyz};
    grids.set(curve,grid);
  }
  const {lo,hi,count,xyz} = grid;
  let nearest=0, best=Infinity;
  for (let i=0;i<xyz.length;i+=3) {
    const x=p[0]-xyz[i], y=p[1]-xyz[i+1], z=p[2]-xyz[i+2];
    const d=x*x+y*y+z*z;
    if (d<best) {nearest=i/3;best=d;}
  }
  const start=lo+(hi-lo)*nearest/count, h=(hi-lo)*1e-7;
  let t=start;
  for (let i=0;i<50;i++) {
    const {p:q,d:tangent}=evaluateSpine(curve,t);
    const left=Math.max(lo,t-h), right=Math.min(hi,t+h);
    const delta=sub(evaluateSpine(curve,right).d, evaluateSpine(curve,left).d);
    const offset=sub(q,p);
    const curvature=dot(tangent,tangent)+dot(offset,delta)/(right-left);
    if (!Number.isFinite(curvature) || curvature===0) break;
    const next=Math.min(hi,Math.max(lo,t-dot(offset,tangent)/curvature));
    if (Math.abs(t-next)<1e-15*(1+Math.abs(t))) break;
    t=next;
  }
  const d=dist(p,evaluateSpine(curve,t).p);
  if (!Number.isFinite(d)) return curveProject(curve,p);
  return d*d<=best ? {t,d} : {t:start,d:Math.sqrt(best)};
}

// A non-rational cubic with simple interior knots is the unique cubic
// Hermite polynomial on each span. Precompute its coefficients once. Do
// not extrapolate, or make this substitution at a discontinuous tangent.
const polynomials = new WeakMap();
export function evaluateSpine(c,t) {
  if (c.degree !== 3 || c.weights || c.ctrl.length < 16 || c.ctrl.length > 4096)
    return bsplineCurve(c,t);
  const k=c.knots, n=c.ctrl.length;
  if (!(t>k[3] && t<k[n])) return bsplineCurve(c,t);
  const spans=cubicSpans(c);
  if (!spans) return bsplineCurve(c,t);
  const i=span(k,3,n,t), dt=k[i+1]-k[i], u=(t-k[i])/dt;
  const terms=cubicTerms(c,spans,i,dt);
  const p=[0,0,0], d=[0,0,0];
  for(let j=0;j<3;j++) {
    const row=terms[j];
    p[j]=row[0]+u*(row[1]+u*(row[2]+u*row[3]));
    d[j]=(row[1]+u*(2*row[2]+3*u*row[3]))/dt;
  }
  return {p,d};
}

function cubicSpans(c) {
  const k=c.knots, n=c.ctrl.length;
  let spans=polynomials.get(c);
  if (spans===undefined) {
    spans=[];
    for (let i=3;i<n;i++) {
      if (!(k[i+1]>k[i])) { spans=null; break; }
    }
    polynomials.set(c,spans);
  }
  return spans;
}

function cubicTerms(c,spans,i,dt) {
  const k=c.knots;
  let terms=spans[i];
  if (!terms) {
    const a=bsplineCurve(c,k[i]), b=bsplineCurve(c,k[i+1]);
    terms=spans[i]=[0,1,2].map(j=>{
      const delta=b.p[j]-a.p[j], left=dt*a.d[j], right=dt*b.d[j];
      return [a.p[j], left, 3*delta-2*left-right, left+right-2*delta];
    });
  }
  return terms;
}

// For a local rolling-ball foot use the analytic curvature of the same
// cubic. A tangent-only correction can oscillate on a tight bend for all
// forty iterations. Stay on the seeded span and reduce squared distance at
// every step up to floating-point noise. Singular, out-of-span and non-cubic cases use the fitter.
export function localSpineParam(c,q,t,fallback) {
  const k=c.knots, n=c.ctrl.length;
  if (c.degree!==3 || c.weights || n<16 || n>4096 || !(t>k[3] && t<k[n]))
    return fallback(c,q,t);
  const spans=cubicSpans(c);
  if (!spans) return fallback(c,q,t);
  const i=span(k,3,n,t), dt=k[i+1]-k[i];
  const terms=cubicTerms(c,spans,i,dt);
  let u=(t-k[i])/dt, best=Infinity;
  for (let iter=0;iter<8;iter++) {
    let dist2=0, slope=0, hessian=0;
    for (let j=0;j<3;j++) {
      const r=terms[j];
      const offset=r[0]+u*(r[1]+u*(r[2]+u*r[3]))-q[j];
      const tangent=r[1]+u*(2*r[2]+3*u*r[3]);
      dist2+=offset*offset;
      slope+=offset*tangent;
      hessian+=tangent*tangent+offset*(2*r[2]+6*u*r[3]);
    }
    if (!(hessian>0 && dist2<=best*(1+1e-12)+1e-26)) break;
    const next=u-slope/hessian;
    if (!(next>=0 && next<=1)) break;
    if (Math.abs(u-next)*dt<=1e-14*(1+Math.abs(t))) return k[i]+next*dt;
    best=dist2;
    u=next;
  }
  return fallback(c,q,t);
}

// The fitter repeatedly projects trial samples on an immutable interpolant.
// Keep the same tangent updates and endpoint clamping as the pinned fitter.
// Evaluate the local cubic in scalars, reusing its span until the step
// crosses a knot. Other curves use the ordinary evaluator.
export function fitParameter(c,q,t) {
  const k=c.knots, n=c.ctrl.length, lo=k[c.degree], hi=k[n];
  const spans=c.degree===3 && !c.weights && n>=16 && n<=4096 && cubicSpans(c);
  let i=-1, start, end, dt, terms, previous;
  for (let it=0; it<40; it++) {
    let x,y,z,dx,dy,dz;
    if (spans && t>lo && t<hi) {
      if (i<0 || t<start || t>=end) {
        i=span(k,3,n,t);
        start=k[i]; end=k[i+1]; dt=end-start;
        terms=cubicTerms(c,spans,i,dt);
      }
      const u=(t-start)/dt, a=terms[0], b=terms[1], r=terms[2];
      x=a[0]+u*(a[1]+u*(a[2]+u*a[3]));
      y=b[0]+u*(b[1]+u*(b[2]+u*b[3]));
      z=r[0]+u*(r[1]+u*(r[2]+u*r[3]));
      dx=(a[1]+u*(2*a[2]+3*u*a[3]))/dt;
      dy=(b[1]+u*(2*b[2]+3*u*b[3]))/dt;
      dz=(r[1]+u*(2*r[2]+3*u*r[3]))/dt;
    } else {
      const e=bsplineCurve(c,t);
      x=e.p[0]; y=e.p[1]; z=e.p[2];
      dx=e.d[0]; dy=e.d[1]; dz=e.d[2];
    }
    const dd=dx*dx+dy*dy+dz*dz;
    if (!dd) break;
    const step=((q[0]-x)*dx+(q[1]-y)*dy+(q[2]-z)*dz)/dd;
    const next=Math.min(hi,Math.max(lo,t+step));
    if (Math.abs(next-t)<1e-16) break;
    // An exact two-cycle visits the same parameters until iteration 40.
    // Preserve the final parity, including cycles at a clamped endpoint.
    if (next===previous) return it%2 ? next : t;
    previous=t;
    t=next;
  }
  return t;
}
