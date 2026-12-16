import * as THREE from "three";
import type { FeatureHandleSpec } from "./viewport";

export interface SurfaceControls {
  points: number[][][];
  u: number;
  v: number;
  axis: number;
}

export interface SurfacePoleDrag {
  u:number;
  v:number;
  axis:number;
  spec:FeatureHandleSpec;
  startVal:number;
  startPointer:{x:number;y:number};
}

function position(p:number[]) {
  return new THREE.Vector3(p[0],p[1],p[2]);
}

// Add flat children so the preview's existing geometry/material disposal
// also covers the lattice. The control polygon is not part of solid picks.
export function drawControls(group:THREE.Group, net:SurfaceControls, clippingPlanes:THREE.Plane[]|null, pixelRatio:number) {
  const links:THREE.Vector3[] = [], poles:THREE.Vector3[] = [];
  const rows = net.points.map(row=>row.map(position));
  rows.forEach((row,v)=>row.forEach((p,u)=>{
    poles.push(p);
    if (u) links.push(row[u-1]!,p);
    if (v) links.push(rows[v-1]![u]!,p);
  }));
  const overlay = {clippingPlanes,transparent:true,depthWrite:false,depthTest:false};
  const cage = new THREE.LineSegments(new THREE.BufferGeometry().setFromPoints(links),
    new THREE.LineBasicMaterial({...overlay,color:0x19599c,opacity:0.7}));
  cage.renderOrder = 12;
  group.add(cage);
  const dots=(points:THREE.Vector3[],color:number,size:number,order:number)=>{
    const dots=new THREE.Points(new THREE.BufferGeometry().setFromPoints(points),
      new THREE.PointsMaterial({...overlay,color,size:size*pixelRatio,sizeAttenuation:false}));
    dots.renderOrder=order;
    group.add(dots);
  };
  dots(poles,0xffffff,8,13);
  dots(poles,0x145483,6,14);
  const selected = rows[net.v]?.[net.u];
  if (selected) {
    dots([selected],0x692b02,12,15);
    dots([selected],0xff9527,10,16);
  }
}

export function pickControl(net:SurfaceControls,x:number,y:number,project:(p:THREE.Vector3)=>{x:number;y:number;ndcZ:number;behind:boolean},clip?:THREE.Plane):SurfacePoleDrag|null {
  let best=9, depth=Infinity;
  let hit:SurfacePoleDrag|null=null;
  const axis=net.axis;
  net.points.forEach((row,v)=>row.forEach((pt,u)=>{
    const p=position(pt);
    if (clip && clip.distanceToPoint(p)<0) return;
    const s=project(p);
    const dist=Math.hypot(s.x-x,s.y-y);
    if (s.behind || dist>best || (Math.abs(dist-best)<1e-6&&s.ndcZ>=depth)) return;
    best=dist;
    depth=s.ndcZ;
    const value=pt[axis]!;
    const dir=new THREE.Vector3().setComponent(axis,1);
    const origin=p.setComponent(axis,0);
    hit={u,v,axis,startVal:value,startPointer:{x,y},
      spec:{id:"surface-pole",value,dir,origin,min:-1e7,max:1e7,label:"XYZ"[axis],unit:"mm"}};
  }));
  return hit;
}
