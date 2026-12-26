// A translation runs in one private process. Surface control points and knots
// stay fixed while the reader projects many points on the same faces. Cache
// only the coarse search coordinates, with a 6 MiB limit across all faces.
const grids = new Map();
const maxPoints = 262144;
let points = 0;

export function projectionGrid(s, g, h, evaluate) {
  const count = (g+1)*(h+1);
  if (count > maxPoints) return null;
  const previous = grids.get(s);
  if (previous) {
    grids.delete(s);
    if (previous.g === g && previous.h === h) {
      grids.set(s, previous);
      return previous.xyz;
    }
    points -= previous.xyz.length/3;
  }
  while (points + count > maxPoints) {
    const oldest = grids.keys().next().value;
    points -= grids.get(oldest).xyz.length/3;
    grids.delete(oldest);
  }
  const u0 = s.ku[s.du], u1 = s.ku[s.ctrl.length];
  const v0 = s.kv[s.dv], v1 = s.kv[s.ctrl[0].length];
  const xyz = new Float64Array(3*count);
  let k = 0;
  for (let i=0; i<=g; i++) for (let j=0; j<=h; j++) {
    const p = evaluate(s, u0+(u1-u0)*i/g, v0+(v1-v0)*j/h).p;
    xyz[k++] = p[0];
    xyz[k++] = p[1];
    xyz[k++] = p[2];
  }
  grids.set(s, {g,h,xyz});
  points += count;
  return xyz;
}

export function gridDistance(xyz, index, p) {
  const k = 3*index;
  return Math.hypot(p[0]-xyz[k], p[1]-xyz[k+1], p[2]-xyz[k+2]);
}
