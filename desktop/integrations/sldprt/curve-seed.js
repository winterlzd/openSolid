// curveProject seeds Newton's method on a uniform parameter grid.
// Profiles on different teeth often have identical knots. Reuse only
// basis values, never the control points or the projected parameters.
// Keep four small grids at most (less than 2 MiB of coefficients).
const recent = [];

function coefficients(c, a, b, n, span, basisFuns) {
  const {degree:d, knots:k} = c;
  const match = recent.findIndex(g => g.d === d && g.n === n && g.a === a && g.b === b &&
    g.count === c.ctrl.length && g.k.length === k.length && k.every((x,i) => x === g.k[i]));
  if (match >= 0) {
    const [g] = recent.splice(match, 1);
    recent.unshift(g);
    return g.table;
  }
  const table = new Float64Array((n+1)*(d+2));
  let at = 0;
  for (let i=0; i<=n; i++) {
    const t = a+(b-a)*i/n, index = span(k,d,c.ctrl.length,t);
    table[at++] = index-d;
    const basis = basisFuns(k,d,index,t);
    for (let j=0; j<=d; j++) table[at++] = basis[j];
  }
  if (recent.length === 4) recent.pop();
  recent.unshift({table, k:k.slice(), count:c.ctrl.length, d,n,a,b});
  return table;
}

export function curveSeed(c, p, a, b, n, span, basisFuns) {
  if (c.type !== "bspline" || c.dim !== 3 || c.weights || c.degree < 1 || c.degree > 5 ||
      n > 8192 || c.knots.length !== c.ctrl.length + c.degree + 1) return null;
  const table = coefficients(c,a,b,n,span,basisFuns);
  // Same samples, accumulation order, normalization and tie break as
  // bsplineCurve, without evaluating derivatives for discarded samples.
  let best = Infinity, winner = 0, at = 0;
  for (let i=0; i<=n; i++) {
    const first = table[at++];
    let x=0, y=0, z=0, sum=0;
    for (let j=0; j<=c.degree; j++) {
      const q = c.ctrl[first+j], w = table[at++];
      x += q[0]*w;
      y += q[1]*w;
      z += q[2]*w;
      sum += w;
    }
    const scale = 1/sum;
    const distance = Math.hypot(p[0]-x*scale, p[1]-y*scale, p[2]-z*scale);
    if (distance < best) {
      best = distance;
      winner = i;
    }
  }
  return {t:a+(b-a)*winner/n, d:best};
}
