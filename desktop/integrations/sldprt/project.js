// The geometry evaluator normally seeds every Newton solve with a new dense
// sampling of the same spline. During one import the intersection spines
// are immutable. Share their search grids but evaluate the final points and
// derivatives on the rational spline, never on the grid.
import { span, bsplineCurve, curveRange, curveProject, dot, sub, dist } from "sldprt/src/geom/eval.js";
const grids = new WeakMap();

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
  let spans=polynomials.get(c);
  if (spans===undefined) {
    spans=[];
    for (let i=3;i<n;i++) {
      if (!(k[i+1]>k[i])) { spans=null; break; }
    }
    polynomials.set(c,spans);
  }
  if (!spans) return bsplineCurve(c,t);
  const i=span(k,3,n,t), dt=k[i+1]-k[i], u=(t-k[i])/dt;
  let terms=spans[i];
  if (!terms) {
    const a=bsplineCurve(c,k[i]), b=bsplineCurve(c,k[i+1]);
    terms=spans[i]=[0,1,2].map(j=>{
      const delta=b.p[j]-a.p[j], left=dt*a.d[j], right=dt*b.d[j];
      return [a.p[j], left, 3*delta-2*left-right, left+right-2*delta];
    });
  }
  const p=[0,0,0], d=[0,0,0];
  for(let j=0;j<3;j++) {
    const row=terms[j];
    p[j]=row[0]+u*(row[1]+u*(row[2]+u*row[3]));
    d[j]=(row[1]+u*(2*row[2]+3*u*row[3]))/dt;
  }
  return {p,d};
}
