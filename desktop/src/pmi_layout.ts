import type { Vec2 } from "./mygo";
import type { LabelObstacle } from "./sketch_labels";

export const midpoint = (a: Vec2, b: Vec2) => ({ x:(a.x+b.x)/2, y:(a.y+b.y)/2 });
export const delta = (a: Vec2, b: Vec2) => ({ x:a.x-b.x, y:a.y-b.y });
export const shift = (p: Vec2, dir: Vec2, s: number) => ({x:p.x+s*dir.x, y:p.y+s*dir.y});
const dot = (a: Vec2,b: Vec2) => a.x*b.x+a.y*b.y;
export function direction(v: Vec2) {
  const len=Math.hypot(v.x,v.y);
  return len<1e-6 ? {x:1,y:0} : {x:v.x/len,y:v.y/len};
}

// Offsets live on the camera-facing annotation plane in mm (+Y up).
export function labelOffset(at: Vec2, base: Vec2, mmPerPixel: number) {
  return {x:(at.x-base.x)*mmPerPixel,y:(base.y-at.y)*mmPerPixel};
}
export function labelAt(base: Vec2, offset: Vec2, mmPerPixel: number) {
  return {x:base.x+offset.x/mmPerPixel,y:base.y-offset.y/mmPerPixel};
}

export type Leader = [Vec2,Vec2];
export function leaderSegments(a:Vec2,b:Vec2,label:Vec2,radial:boolean): Leader[] {
  if (radial) return [[b,label]];
  const d=delta(b,a);
  if (Math.hypot(d.x,d.y)<7) return [[a,label]];
  const u=direction(d), n={x:-u.y,y:u.x};
  const start=shift(a,n,dot(delta(label,a),n)),end=shift(b,n,dot(delta(label,b),n));
  const low=dot(delta(label,start),u)<0,high=dot(delta(label,end),u)>0;
  return [[a,start],[b,end],[low?label:start,high?label:end]];
}

// A segment intersects the label if projections overlap on both box axes
// and on the segment normal. Zero-length leaders reduce to a point test.
function cutsText(line:Leader,l:number,r:number,t:number,f:number) {
  const [a,b]=line;
  if(Math.max(a.x,b.x)<l||Math.min(a.x,b.x)>r||Math.max(a.y,b.y)<t||Math.min(a.y,b.y)>f)return false;
  const nx=b.y-a.y,ny=a.x-b.x;
  return Math.abs(nx*(l+r-2*a.x)+ny*(t+f-2*a.y))<=Math.abs(nx)*(r-l)+Math.abs(ny)*(f-t);
}

// Small, bounded search on each side of a line or around a circle. No
// candidate here changes the saved position of a manually moved dimension.
export function autoLabel(a: Vec2,b: Vec2,radial: boolean,w: number,h: number,
  width: number,height: number,blocked: LabelObstacle[],outer=false,silhouette: Vec2[]=[],leaders:Leader[]=[]): Vec2 {
  const center={x:width/2,y:height/2}, mid=radial?a:midpoint(a,b);
  const u=direction(delta(b,a)), n={x:-u.y,y:u.x};
  const outward=dot(delta(mid,center),n)>0?1:-1;
  const span=Math.hypot(b.x-a.x,b.y-a.y), projectedText=Math.abs(u.x)*w+Math.abs(u.y)*h;
  const long=projectedText+18>span;
  // Support values of the projected part, reused on all search layers.
  // If the view is tightly zoomed in, allow an inside label before clipping it.
  const reach=(dir:Vec2)=>{
    let r=0;
    for(const p of silhouette)r=Math.max(r,(p.x-mid.x)*dir.x+(p.y-mid.y)*dir.y);
    return r;
  };
  const normalReach=radial?[]:[reach(n),reach({x:-n.x,y:-n.y})];
  const arms=radial?Array.from({length:8},(_,i)=>{
    const angle=Math.PI*(i*2+1)/8,dir={x:Math.cos(angle),y:Math.sin(angle)};
    return {dir,r:reach(dir)};
  }):[];
  let min=Infinity,best=mid;
  const consider=(p: Vec2,price: number)=>{
    const l=p.x-w/2-4,r=p.x+w/2+4,t=p.y-h/2-3,f=p.y+h/2+3;
    let cost=price+200*Math.max(0,-l,r-width,-t,f-height);
    if(cost>=min)return;
    // A circular arrow will reach the actual rim on the chosen side.
    const start=radial?shift(a,direction(delta(p,a)),span):b;
    const own=leaders.length?leaderSegments(a,start,p,radial):[];
    for (const other of blocked) {
      if (cost>=min) return;
      if (other.right>l && other.left<r && other.bottom>t && other.top<f) cost+=5000;
      for (const line of own) if(cutsText(line,other.left,other.right,other.top,other.bottom))cost+=2300;
    }
    for(const line of leaders){
      if(cost>=min)return;
      if(cutsText(line,l,r,t,f))cost+=2300;
    }
    if (cost<min) {min=cost;best=p;}
  };
  for (let layer=0;layer<7;layer++) {
    if (radial) {
      const base=Math.max(38,span+20)+w/2+layer*26;
      arms.forEach(({dir,r},i)=>{
        const arm=Math.max(base,r+20+(Math.abs(dir.x)*w+Math.abs(dir.y)*h)/2+layer*26);
        const cost=layer*22+i+(dot(dir,delta(mid,center))<0?18:0);
        consider(shift(mid,dir,arm),cost+arm*.06);
        if(arm>base)consider(shift(mid,dir,base),cost+900);
      });
    } else {
      for (const sign of [outward,-outward]) {
        const base=30+layer*26+Math.abs(n.x)*w/2;
        const margin=normalReach[sign===1?0:1]!;
        const sideCost=layer*23+(sign===outward?0:outer?600:10);
        const offer=(length:number,cost:number)=>{
          const p=shift(mid,n,sign*length);
          if(!long) consider(p,cost);
          else {
            const dist=(span+projectedText)/2+15;
            consider(shift(p,u,dist),cost);
            consider(shift(p,u,-dist),cost+1);
          }
        };
        offer(base+margin,sideCost+margin*.13);
        if(margin>0)offer(base,sideCost+900);
      }
    }
    if (min<20*(layer+1)) break;
  }
  return best;
}

export function dimensionLines(a: Vec2,b: Vec2,label: Vec2,radial: boolean):string {
  const line=(a:Vec2,b:Vec2)=>`M${a.x.toFixed(1)} ${a.y.toFixed(1)}L${b.x.toFixed(1)} ${b.y.toFixed(1)}`;
  const arrow=(tip:Vec2,to:Vec2)=>{
    const d=direction(delta(to,tip)),p=shift(tip,d,7),n={x:-d.y,y:d.x};
    return line(tip,shift(p,n,-2.5))+line(tip,shift(p,n,2.5));
  };
  const parts=leaderSegments(a,b,label,radial);
  if(parts.length===1)return line(...parts[0]!)+arrow(...parts[0]!);
  const start=parts[0]![1],end=parts[1]![1];
  return parts.map(s=>line(...s)).join("")+arrow(start,end)+arrow(end,start);
}
