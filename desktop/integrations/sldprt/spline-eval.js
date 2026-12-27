// A translation runs synchronously on a private JS runtime. The recurrence
// only needs one row: the penultimate row also supplies the derivative.
// Keep the arithmetic order of the reader, including the weight sum even
// for non-rational splines. No scratch arrays escape to the caller.
function scratch() {
  return { values: [], derivatives: [], left: [], right: [] };
}
const curve = scratch(), row = scratch(), column = scratch();

function fill(axis, knots, degree, k, t) {
  const {values, derivatives, left, right} = axis;
  values[0] = 1;
  if (!degree) {
    derivatives[0] = 0;
    return;
  }
  for (let d=1; d<=degree; d++) {
    if (d === degree) {
      // Nonzero functions on the span for degree d-1 start one pole later.
      for (let i=0; i<=degree; i++) {
        const z=k-degree+i;
        let v=0;
        if (i>0) {
          const span=knots[z+degree]-knots[z];
          if (span) v+=values[i-1]/span;
        }
        if (i<degree) {
          const span=knots[z+degree+1]-knots[z+1];
          if (span) v-=values[i]/span;
        }
        derivatives[i]=degree*v;
      }
    }
    left[d]=t-knots[k+1-d];
    right[d]=knots[k+d]-t;
    let next=0;
    for (let i=0; i<d; i++) {
      const factor=values[i]/(right[i+1]+left[d-i]);
      values[i]=next+right[i+1]*factor;
      next=left[d-i]*factor;
    }
    values[d]=next;
  }
}

// Accumulate scalar components directly. Allocating points for every
// weighted pole dominates the interpreter during intersection fitting.
export function evaluateCurve(c, t, span) {
  const degree=c.degree, k=span(c.knots,degree,c.ctrl.length,t);
  fill(curve,c.knots,degree,k,t);
  const {values,derivatives}=curve;
  let x=0,y=0,z=0,w=0,dx=0,dy=0,dz=0,dw=0;
  for (let j=0; j<=degree; j++) {
    const i=k-degree+j, h=c.weights ? c.weights[i] : 1;
    const a=values[j]*h, b=derivatives[j]*h, p=c.ctrl[i];
    x+=p[0]*a; y+=p[1]*a; z+=p[2]*a; w+=a;
    dx+=p[0]*b; dy+=p[1]*b; dz+=p[2]*b; dw+=b;
  }
  const r=1/w;
  x*=r; y*=r; z*=r;
  return {p:[x,y,z],d:[(dx-x*dw)*r,(dy-y*dw)*r,(dz-z*dw)*r]};
}

export function evaluateSurface(s,u,v,span) {
  const du=s.du, dv=s.dv;
  const ku=span(s.ku,du,s.ctrl.length,u), kv=span(s.kv,dv,s.ctrl[0].length,v);
  fill(row,s.ku,du,ku,u);
  fill(column,s.kv,dv,kv,v);
  const {values:bu,derivatives:dU}=row, {values:bv,derivatives:dV}=column;
  let x=0,y=0,z=0,w=0,ux=0,uy=0,uz=0,uw=0,vx=0,vy=0,vz=0,vw=0;
  for (let a=0; a<=du; a++) {
    const i=ku-du+a, points=s.ctrl[i], weights=s.weights && s.weights[i];
    for (let b=0; b<=dv; b++) {
      const j=kv-dv+b, h=weights ? weights[j] : 1, p=points[j];
      const f=bu[a]*bv[b]*h, fu=dU[a]*bv[b]*h, fv=bu[a]*dV[b]*h;
      const px=p[0], py=p[1], pz=p[2];
      x+=px*f; y+=py*f; z+=pz*f; w+=f;
      ux+=px*fu; uy+=py*fu; uz+=pz*fu; uw+=fu;
      vx+=px*fv; vy+=py*fv; vz+=pz*fv; vw+=fv;
    }
  }
  const r=1/w;
  x*=r; y*=r; z*=r;
  return {p:[x,y,z],du:[(ux-x*uw)*r,(uy-y*uw)*r,(uz-z*uw)*r],
    dv:[(vx-x*vw)*r,(vy-y*vw)*r,(vz-z*vw)*r]};
}
