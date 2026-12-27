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

// Reject blocks only when an axis alone rules out every point. Keep
// the exact distance calculation and stable row-major order for ties.
// The bounds take 384 KiB for a full cache of 262144 samples.
const blockSize = 32;
const bounds = new WeakMap();
function gridBounds(xyz) {
  let boxes = bounds.get(xyz);
  if (boxes) return boxes;
  boxes = new Float64Array(6*Math.ceil(xyz.length/(3*blockSize)));
  for (let k=0,b=0;k<xyz.length;k+=3*blockSize,b+=6) {
    const end=Math.min(xyz.length,k+3*blockSize);
    for (let axis=0;axis<3;axis++) {
      let lo=Infinity, hi=-Infinity;
      for (let at=k+axis;at<end;at+=3) {
        const x=xyz[at];
        if (x<lo) lo=x;
        if (x>hi) hi=x;
      }
      boxes[b+2*axis]=lo;
      boxes[b+2*axis+1]=hi;
    }
  }
  bounds.set(xyz,boxes);
  return boxes;
}

export function gridSeeds(s,g,h,xyz,p,top) {
  const boxes=gridBounds(xyz);
  const u0=s.ku[s.du],du=s.ku[s.ctrl.length]-u0;
  const v0=s.kv[s.dv],dv=s.kv[s.ctrl[0].length]-v0;
  const x=p[0], y=p[1], z=p[2];
  let limit=Infinity;
  for (let first=0,b=0;first<xyz.length;first+=3*blockSize,b+=6) {
    if (boxes[b]-x>limit || x-boxes[b+1]>limit ||
        boxes[b+2]-y>limit || y-boxes[b+3]>limit ||
        boxes[b+4]-z>limit || z-boxes[b+5]>limit) continue;
    const end=Math.min(first+3*blockSize,xyz.length);
    for (let k=first;k<end;k+=3) {
      const dx=x-xyz[k],dy=y-xyz[k+1],dz=z-xyz[k+2];
      if (dx>limit || dx< -limit || dy>limit || dy< -limit || dz>limit || dz< -limit) continue;
      const d=Math.hypot(dx,dy,dz);
      if (top.length===8 && !(d<top[7].d)) continue;
      let at=Math.min(7,top.length);
      while (at>0 && top[at-1].d>d) {
        top[at]=top[at-1];
        at--;
      }
      const idx=k/3, i=Math.floor(idx/(h+1)), j=idx-i*(h+1);
      top[at]={u:u0+du*i/g,v:v0+dv*j/h,d};
      if (top.length===8) limit=top[7].d*(1+1e-12)+Number.MIN_VALUE;
    }
  }
}
