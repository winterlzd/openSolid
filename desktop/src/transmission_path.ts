import * as THREE from "three";
import type { AssemblyView, MateView, TransmissionPath } from "./mygo";

const vector=({x,y,z}:{x:number;y:number;z:number})=>new THREE.Vector3(x,y,z);

// Exact pitch-curve parameterization by arc length. Start at the upper
// tangent of A and walk counter-clockwise around A. In a crossed drive B
// is traversed clockwise. This is a visual guide, never a solid or pick ID.
export class PitchCurve {
  readonly normal:THREE.Vector3;
  readonly a:THREE.Vector3;
  readonly b:THREE.Vector3;
  readonly x:THREE.Vector3;
  readonly y:THREE.Vector3;
  private readonly alpha:number;
  readonly arcA:number;
  readonly arcB:number;
  readonly leg:number;
  private readonly ab:THREE.Vector3;
  private readonly ba:THREE.Vector3;
  private readonly startA:THREE.Vector3;
  private readonly startB:THREE.Vector3;
  constructor(readonly path:TransmissionPath,readonly crossed:boolean){
    this.a=vector(path.centerA);
    this.b=vector(path.centerB);
    this.normal=vector(path.axis).normalize();
    this.x=this.b.clone().sub(this.a).normalize();
    this.y=this.normal.clone().cross(this.x).normalize();
    this.alpha=Math.acos((path.radiusA+(crossed?path.radiusB:-path.radiusB))/path.centers);
    this.arcA=path.radiusA*path.wrapA*Math.PI/180;
    this.arcB=path.radiusB*path.wrapB*Math.PI/180;
    this.leg=(path.length-this.arcA-this.arcB)/2;
    const endA=this.radial(this.a,path.radiusA,this.alpha,new THREE.Vector3());
    this.startA=this.radial(this.a,path.radiusA,-this.alpha,new THREE.Vector3());
    const radius=crossed?-path.radiusB:path.radiusB;
    const endB=this.radial(this.b,radius,-this.alpha,new THREE.Vector3());
    this.startB=this.radial(this.b,radius,this.alpha,new THREE.Vector3());
    this.ab=endB.sub(this.startA).normalize();
    this.ba=endA.sub(this.startB).normalize();
  }
  private radial(center:THREE.Vector3,r:number,theta:number,out:THREE.Vector3){
    return out.copy(center).addScaledVector(this.x,r*Math.cos(theta)).addScaledVector(this.y,r*Math.sin(theta));
  }
  at(distance:number,out=new THREE.Vector3()){
    const p=this.path;
    let t=distance%p.length;
    if(t<0)t+=p.length;
    if(t<=this.arcA)return this.radial(this.a,p.radiusA,this.alpha+t/p.radiusA,out);
    t-=this.arcA;
    if(t<=this.leg)return out.copy(this.startA).addScaledVector(this.ab,t);
    t-=this.leg;
    if(t<=this.arcB)return this.radial(this.b,p.radiusB,this.crossed?Math.PI-this.alpha-t/p.radiusB:-this.alpha+t/p.radiusB,out);
    return out.copy(this.startB).addScaledVector(this.ba,t-this.arcB);
  }
  polyline(steps=48){
    const points:THREE.Vector3[]=[];
    for(let i=0;i<=steps;i++)points.push(this.at(this.arcA*i/steps));
    for(let i=0;i<=steps;i++)points.push(this.at(this.arcA+this.leg+this.arcB*i/steps));
    return points;
  }
}

type GuideMesh=THREE.Mesh<THREE.BufferGeometry,THREE.MeshBasicMaterial|THREE.MeshStandardMaterial>;

// A thin rectangular section keeps the illustrative belt legible face-on.
// Use the local radial normal at each arc station. At a crossed belt's B
// pulley the direction is reversed, so the two tangent legs have no twist.
function band(curve:PitchCurve,halfWidth:number,color:number):GuideMesh{
  const points=curve.polyline();
  const verts:number[]=[],indices:number[]=[];
  const radial=halfWidth*.38;
  for (const [i,p] of points.entries()){
    const onA=i<points.length/2;
    const outward=p.clone().sub(onA?curve.a:curve.b).normalize()
      .multiplyScalar(!onA&&curve.crossed?-1:1);
    for (const [r,w] of [[-radial,-halfWidth],[radial,-halfWidth],[radial,halfWidth],[-radial,halfWidth]] as const){
      verts.push(...p.clone().addScaledVector(outward,r).addScaledVector(curve.normal,w).toArray());
    }
    const j=i*4,k=(j+4)%(4*points.length);
    for(let a=0;a<4;a++){
      const b=(a+1)%4;
      indices.push(j+a,k+a,k+b,j+a,k+b,j+b);
    }
  }
  const g=new THREE.BufferGeometry();
  g.setAttribute("position",new THREE.Float32BufferAttribute(verts,3));
  g.setIndex(indices);
  g.computeVertexNormals();
  return new THREE.Mesh(g,new THREE.MeshStandardMaterial({color,side:THREE.DoubleSide,flatShading:true,roughness:.65}));
}

// Keep fixed geometry for every motion frame. The stripe and index marker
// make motion legible even for a rotationally symmetric part.
class Guide {
  readonly root=new THREE.Group();
  private readonly curve:PitchCurve;
  private readonly marker:THREE.Mesh<THREE.SphereGeometry,THREE.MeshBasicMaterial>;
  private readonly pins?:THREE.InstancedMesh;
  private readonly plates?:THREE.InstancedMesh;
  private readonly next=new THREE.Vector3();
  private readonly tangent=new THREE.Vector3();
  private readonly lateral=new THREE.Vector3();
  private readonly plateOffset=new THREE.Vector3();
  private readonly scratch=new THREE.Vector3();
  private readonly matrix=new THREE.Matrix4();
  private offset=NaN;
  private readonly pitchRadius:number;
  constructor(readonly key:string,m:MateView){
    const p=m.drive!.path!;
    this.curve=new PitchCurve(p,m.flip);
    const width=Math.min(p.radiusA,p.radiusB)*.16;
    this.pitchRadius=m.kind==="chain" ? p.length*(m.transmission?.teethA??0)/(p.links!*Math.PI*2):p.radiusA;
    const preview=m.id==="preview_mate";
    if (p.links && p.links<=256) {
      // Two side plates per pitch and one pin. Copies share the same
      // buffers throughout playback. Long chains use a continuous band.
      const r=Math.min(width*.60,p.length/p.links*.28);
      this.plates=new THREE.InstancedMesh(new THREE.BoxGeometry(1,r*2.1,width*.31),
        new THREE.MeshStandardMaterial({roughness:.63}),2*p.links);
      const color=new THREE.Color();
      for(let i=0;i<p.links;i++){
        color.set(preview ? 0xcf840d : i%2 ? 0x326486 : 0x224768);
        this.plates.setColorAt(2*i,color);
        this.plates.setColorAt(2*i+1,color);
      }
      this.plates.frustumCulled=false;
      this.plateOffset.copy(this.curve.normal).multiplyScalar(width);
      this.root.add(this.plates);
      const g=new THREE.CylinderGeometry(r*.73,r*.73,width*2.75,8);
      g.applyQuaternion(new THREE.Quaternion().setFromUnitVectors(new THREE.Vector3(0,1,0),this.curve.normal));
      this.pins=new THREE.InstancedMesh(g,new THREE.MeshStandardMaterial({color:0x88a6b9}),p.links);
      this.pins.frustumCulled=false;
      this.root.add(this.pins);
    } else {
      this.root.add(band(this.curve,width,preview?0xcf840d:p.links?0x447e99:0x385069));
      for(const side of [-1,1]){
        const pts=this.curve.polyline().map(v=>v.addScaledVector(this.curve.normal,width*side));
        const ring=new THREE.LineLoop(new THREE.BufferGeometry().setFromPoints(pts),
          new THREE.LineBasicMaterial({color:preview?0xb56800:0x193b53}));
        this.root.add(ring);
      }
    }
    this.marker=new THREE.Mesh(new THREE.SphereGeometry(width*.82,10,7),new THREE.MeshBasicMaterial({color:0xff9b14}));
    this.root.add(this.marker);
    this.root.name="transmission-"+m.id;
    this.phase(m.drive!.angleA);
  }
  phase(degrees:number){
    const offset=degrees*(Math.PI/180)*this.pitchRadius;
    if(this.offset===offset)return;
    this.offset=offset;
    this.curve.at(offset,this.marker.position).addScaledVector(this.curve.normal,this.marker.geometry.parameters.radius);
    if(!this.pins || !this.plates)return;
    const step=this.curve.path.length/this.pins.count;
    for(let i=0;i<this.pins.count;i++){
      this.curve.at(i*step+offset,this.scratch);
      this.pins.setMatrixAt(i,this.matrix.makeTranslation(this.scratch.x,this.scratch.y,this.scratch.z));
      this.curve.at((i+1)*step+offset,this.next);
      this.tangent.subVectors(this.next,this.scratch);
      this.lateral.crossVectors(this.curve.normal,this.tangent).normalize();
      this.matrix.makeBasis(this.tangent,this.lateral,this.curve.normal);
      const side=i%2?.78:1.12;
      this.scratch.lerp(this.next,.5).addScaledVector(this.plateOffset,side);
      this.plates.setMatrixAt(2*i,this.matrix.setPosition(this.scratch));
      this.scratch.addScaledVector(this.plateOffset,-2*side);
      this.plates.setMatrixAt(2*i+1,this.matrix.setPosition(this.scratch));
    }
    this.pins.instanceMatrix.needsUpdate=true;
    this.plates.instanceMatrix.needsUpdate=true;
  }
  dispose(){
    this.root.removeFromParent();
    for (const o of this.root.children) {
      if(o instanceof THREE.InstancedMesh)o.dispose();
      if(o instanceof THREE.Mesh||o instanceof THREE.Line){o.geometry.dispose();o.material.dispose()}
    }
  }
}

export class TransmissionGuides {
  readonly root=new THREE.Group();
  private readonly entries=new Map<string,Guide>();
  update(asm?:AssemblyView){
    const active=new Set<string>();
    if(asm && !asm.explodeFactor && asm.mates?.some(m=>m.drive?.path)){
      const hidden=new Set(asm.components.filter(c=>c.hidden||c.suppressed).map(c=>c.id));
      for(const m of asm.mates){
        if(!m.drive?.path || m.suppressed || m.error || hidden.has(m.refA.componentId)||hidden.has(m.refB.componentId))continue;
        const key=JSON.stringify([m.kind,m.flip,m.drive.path,m.transmission?.teethA]);
        const old=this.entries.get(m.id);
        if(old && old.key===key)old.phase(m.drive.angleA);
        else{
          old?.dispose();
          const next=new Guide(key,m);
          this.entries.set(m.id,next);
          this.root.add(next.root);
        }
        active.add(m.id);
      }
    }
    for(const [id,g] of this.entries)if(!active.has(id)){g.dispose();this.entries.delete(id)}
  }
  phase(id:string,degrees:number){this.entries.get(id)?.phase(degrees)}
}
