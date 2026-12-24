import { expect, test } from "bun:test";
import * as THREE from "three";
import { PitchCurve, TransmissionGuides } from "../src/transmission_path";
import type { AssemblyView, MateView, TransmissionPath } from "../src/mygo";

function transmission(crossed:boolean,ra:number,rb:number):TransmissionPath{
  const centers=72,diff=crossed?ra+rb:ra-rb;
  const alpha=Math.asin(diff/centers),wrapA=Math.PI+2*alpha,wrapB=crossed?wrapA:Math.PI-2*alpha;
  return {centerA:{x:2,y:0,z:1},centerB:{x:74,y:0,z:1},axis:{x:0,y:0,z:1},centers,
    radiusA:ra,radiusB:rb,wrapA:wrapA*180/Math.PI,wrapB:wrapB*180/Math.PI,
    length:2*Math.sqrt(centers**2-diff**2)+wrapA*ra+wrapB*rb};
}

test("pitch lines join both tangencies and close after a whole loop",()=>{
  for(const crossed of [true,false])for(const [ra,rb] of [[12,18],[20,10],[17,17]] as const){
    const path=transmission(crossed,ra,rb);
    const curve=new PitchCurve(path,crossed);
    const pts=curve.polyline();
    for(const [i,p] of pts.entries()){
      expect(p.distanceTo(i<49?curve.a:curve.b)).toBeCloseTo(i<49?ra:rb,9);
      expect(p.z).toBe(1);
    }
    const line=pts[49]!.clone().sub(pts[48]!);
    expect(line.length()).toBeCloseTo(curve.leg,9);
    expect(line.dot(pts[48]!.clone().sub(curve.a))).toBeCloseTo(0,9);
    expect(line.dot(pts[49]!.clone().sub(curve.b))).toBeCloseTo(0,9);
    expect(Math.sign(pts[48]!.y*pts[49]!.y)).toBe(crossed?-1:1);
    for(const t of [0,curve.arcA,curve.arcA+curve.leg,curve.arcA+curve.leg+curve.arcB]){
      const prev=curve.at(t-1e-4),current=curve.at(t),next=curve.at(t+1e-4);
      expect(current.distanceTo(curve.at(t+path.length))).toBeLessThan(1e-8);
      expect(current.distanceTo(curve.at(t-path.length))).toBeLessThan(1e-8);
      expect(prev.lerp(next,.5).distanceTo(current)).toBeLessThan(1e-8);
    }
  }
});

test("transmission guides move the index without allocating new geometry, hide on explode and clean up",()=>{
  const path=transmission(false,12,18);
  const guides=new TransmissionGuides();
  const mate={id:"m",kind:"belt",flip:false,refA:{componentId:"a"},refB:{componentId:"b"},drive:{angleA:0,path}} as MateView;
  const asm={components:[{id:"a"},{id:"b"}],mates:[mate]} as AssemblyView;
  guides.update(asm);
  const group=guides.root.children[0]!;
  const marker=group.children.at(-1)!;
  const before=marker.position.clone();
  mate.drive!.angleA=90;
  guides.update(asm);
  expect(guides.root.children[0]===group).toBe(true);
  expect(marker.position.distanceTo(before)).toBeGreaterThan(1);
  let disposed=0;
  for(const child of group.children)(child as THREE.Mesh).geometry.addEventListener("dispose",()=>disposed++);
  guides.update({...asm,explodeFactor:.5});
  expect(guides.root.children.length).toBe(0);
  expect(disposed).toBe(group.children.length);
  guides.update(asm);
  expect(guides.root.children.length).toBe(1);
  guides.update();
  expect(guides.root.children.length).toBe(0);
});

test("a roller chain keeps the two plates aligned with their pins after negative and multi-turn travel",()=>{
  const path={...transmission(false,16,8),links:54,linkLength:270};
  const guides=new TransmissionGuides();
  const m={id:"chain",kind:"chain",flip:false,refA:{componentId:"a"},refB:{componentId:"b"},
    transmission:{teethA:24},drive:{angleA:0,path}} as MateView;
  guides.update({components:[{id:"a"},{id:"b"}],mates:[m]} as AssemblyView);
  const [plates,pins]=guides.root.children[0]!.children as THREE.InstancedMesh[];
  const a=new THREE.Matrix4(), b=new THREE.Matrix4(), c=new THREE.Matrix4();
  expect(plates!.count).toBe(2*pins!.count);
  for(const angle of [0,90,-947,360*10]){
    guides.phase("chain",angle);
    for(let i=0;i<pins!.count;++i){
      pins!.getMatrixAt(i,a);
      pins!.getMatrixAt((i+1)%pins!.count,b);
      const from=new THREE.Vector3().setFromMatrixPosition(a),to=new THREE.Vector3().setFromMatrixPosition(b);
      plates!.getMatrixAt(i*2,c);
      const p=new THREE.Vector3(-.5,0,0).applyMatrix4(c),q=new THREE.Vector3(.5,0,0).applyMatrix4(c);
      expect(p.setZ(from.z).distanceTo(from)).toBeLessThan(1e-5);
      expect(q.setZ(to.z).distanceTo(to)).toBeLessThan(1e-5);
    }
  }
  guides.update();
});
