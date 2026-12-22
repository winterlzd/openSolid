// A clamped degree-three spline with triple interior knots is a sequence
// of Bezier patches. Cache their power coefficients for the thousands of
// evaluations used by inverse surface projection during a rolling blend.
const cache = new WeakMap();

function intervals(knots, n) {
  if (n < 4 || n > 193 || n % 3 !== 1 || knots.length !== n+4) return null;
  const ends = [knots[3]];
  if (knots[0] !== ends[0] || knots[n+3] !== knots[n]) return null;
  for (let i=0;i<=n;i+=3) {
    const start = i === 0 ? 0 : i+1;
    const x = knots[start];
    if (knots[start+1] !== x || knots[start+2] !== x) return null;
    if (i && !(x > ends[ends.length-1])) return null;
    if (i) ends.push(x);
  }
  return ends;
}

function power(p, i, stride) {
  const a=p[i], b=p[i+stride], c=p[i+2*stride], d=p[i+3*stride];
  const ab=b-a, bc=c-b, cd=d-c;
  p[i+stride]=3*ab;
  p[i+2*stride]=3*(bc-ab);
  p[i+3*stride]=(cd-bc)-(bc-ab);
}

function coefficients(s, i, j) {
  const p = new Float64Array(48);
  for (let k=0;k<3;k++) {
    for (let a=0;a<4;a++) {
      const row = s.ctrl[3*i+a];
      for (let b=0;b<4;b++) p[16*k+4*a+b]=row[3*j+b][k];
      power(p,16*k+4*a,1);
    }
    for (let b=0;b<4;b++) power(p,16*k+b,4);
  }
  return p;
}

// Return null to keep the original evaluator for rational, periodic,
// unclamped or non-Bezier spans. At a shared knot use the right span.
export function bicubic(s,u,v) {
  if (s.du !== 3 || s.dv !== 3 || s.weights || s.uPeriodic || s.vPeriodic || s.uClosed || s.vClosed) return null;
  let table = cache.get(s);
  if (table === undefined) {
    const x=intervals(s.ku,s.ctrl.length), y=intervals(s.kv,s.ctrl[0].length);
    table=x && y && (x.length-1)*(y.length-1)<=64 ? {x,y,patches:[]} : null;
    cache.set(s,table);
  }
  if (!table) return null;
  const {x,y,patches}=table;
  const uc=Math.max(x[0],Math.min(x[x.length-1],u)), vc=Math.max(y[0],Math.min(y[y.length-1],v));
  const extraU=u-uc, extraV=v-vc;
  let i=0,j=0;
  while (i<x.length-2 && u>=x[i+1]) i++;
  while (j<y.length-2 && v>=y[j+1]) j++;
  const h=x[i+1]-x[i], w=y[j+1]-y[j];
  const a=(uc-x[i])/h, b=(vc-y[j])/w;
  const c=patches[i*(y.length-1)+j] ??= coefficients(s,i,j);
  const p=[0,0,0], du=[0,0,0], dv=[0,0,0];
  for (let k=0;k<3;k++) {
    let value=0, dx=0, dy=0, dxy=0;
    for (let r=16*k+12;r>=16*k;r-=4) {
      dx=dx*a+value;
      dxy=dxy*a+dy;
      value=value*a+c[r]+b*(c[r+1]+b*(c[r+2]+b*c[r+3]));
      dy=dy*a+c[r+1]+b*(2*c[r+2]+3*b*c[r+3]);
    }
    // The reader continues a support along its tangent at the knot limit.
    // Past a corner this extension is bilinear in both excess parameters.
    const mixed=dxy/(h*w);
    p[k]=value+dx/h*extraU+dy/w*extraV+mixed*extraU*extraV;
    du[k]=dx/h+mixed*extraV;
    dv[k]=dy/w+mixed*extraU;
  }
  return {p,du,dv};
}
