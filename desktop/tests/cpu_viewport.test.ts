import { expect, test } from "bun:test";
import * as THREE from "three";
import { CPUViewport } from "../src/cpu_viewport";

function harness() {
  let frame: Uint8ClampedArray = new Uint8ClampedArray();
  const ctx = {
    canvas:{},
    createImageData: (w:number,h:number) => ({data:new Uint8ClampedArray(w*h*4)}),
    putImageData: (image: ImageData) => { frame=image.data; }
  } as unknown as CanvasRenderingContext2D;
  const cpu=new CPUViewport(ctx,{setAttribute:()=>{}} as unknown as HTMLElement);
  const camera=new THREE.OrthographicCamera(-1,1,1,-1,.1,80);
  camera.position.z=5;
  camera.updateMatrixWorld();
  return (scene:THREE.Scene)=>{
    cpu.draw(scene,camera,128,128,true);
    return frame.slice();
  };
}

test("offscreen solids never exhaust the detail of the visible CPU preview",()=>{
  const draw=harness(), scene=new THREE.Scene();
  const geometry=new THREE.BoxGeometry(1,1,1,20,20,20);
  const part=new THREE.Mesh(geometry, new THREE.MeshBasicMaterial({color:0x118811}));
  scene.add(part);
  const full=draw(scene);
  const offset=4*(64*128+64);
  expect(full[offset+1]!).toBeGreaterThan(50);
  scene.clear();
  for(let i=0;i<20;i++){
    const hidden=part.clone();
    hidden.position.x=5+i;
    scene.add(hidden);
  }
  scene.add(part);
  expect(draw(scene)).toEqual(full);
});

test("CPU selection blends a sloping support over an opaque result without coplanar stripes",()=>{
  const draw=harness(),scene=new THREE.Scene();
  const geometry=new THREE.PlaneGeometry(1.6,1.6).rotateX(.43).rotateY(.28);
  const highlight=new THREE.Mesh(geometry,new THREE.MeshBasicMaterial({
    color:0x3078ff,transparent:true,opacity:.38,depthWrite:false,polygonOffset:true,polygonOffsetFactor:-2,
  }));
  const preview=new THREE.Mesh(geometry,new THREE.MeshBasicMaterial({color:0xaaaaaa}));
  highlight.renderOrder=5;
  preview.renderOrder=7;
  scene.add(highlight,preview);
  const frame=draw(scene);
  for(let y=28;y<100;y++){
    for(let x=28;x<100;x++){
      const i=4*(y*128+x);
      if(frame[i+2]!-frame[i]! < 40 || frame[i]! < 90)
        throw new Error(`Missing or opaque overlay at ${x},${y}`);
    }
  }
  const cover=new THREE.Mesh(new THREE.PlaneGeometry(.4,.4),new THREE.MeshBasicMaterial({color:0xffffff}));
  cover.position.z=1;
  scene.add(cover);
  const shaded=draw(scene);
  const i=4*(64*128+64);
  expect(shaded[i+2]).toBe(shaded[i]);
});


test("CPU draws both tangent legs of a face-on loop, honoring the indexed draw range",()=>{
  const draw=harness(),scene=new THREE.Scene();
  const geometry=new THREE.BufferGeometry().setFromPoints([
    new THREE.Vector3(.5,.5,0), new THREE.Vector3(.5,-.5,0),
    new THREE.Vector3(-.5,-.5,0), new THREE.Vector3(-.5,.5,0),
    new THREE.Vector3(0,0,0),
  ]);
  geometry.setIndex([4,3,2,1,0,4]);
  geometry.setDrawRange(1,4);
  scene.add(new THREE.LineLoop(geometry,new THREE.LineBasicMaterial()));
  const frame=draw(scene);
  for (const y of [32,96]) expect(frame[4*(y*128+64)+3]).toBe(255);
  expect(frame[4*(64*128+64)+3]).toBe(0);
});

test("Linux orthographic copies share coverage and preserve depth, holes, color, rotation and per-frame transforms",()=>{
  const draw=harness(),scene=new THREE.Scene();
  const ring=new THREE.RingGeometry(.058,.114,128);
  const batch=new THREE.InstancedMesh(ring,new THREE.MeshBasicMaterial(),99);
  batch.setMatrixAt(0,new THREE.Matrix4().makeTranslation(-10,0,0));
  for(let i=0;i<64;i++){
    batch.setMatrixAt(i+1,new THREE.Matrix4().makeTranslation(-.875+(i%8)/4,-.875+Math.floor(i/8)/4,0));
    batch.setColorAt(i+1,new THREE.Color(i%2?0x1199cc:0xff5533));
  }
  for(let i=65;i<98;i++){
    batch.setMatrixAt(i,new THREE.Matrix4().makeTranslation(-.875,-.875,-1));
    batch.setColorAt(i,new THREE.Color(0x22ff22));
  }
  batch.setMatrixAt(98,new THREE.Matrix4().makeRotationY(Math.PI/2).setPosition(.875,.875,1));
  batch.setColorAt(98,new THREE.Color(0x00ff00));
  scene.add(batch);
  const pixels=draw(scene);
  const at=(p:Uint8ClampedArray,x:number,y:number)=>p.slice(4*(y*128+x),4*(y*128+x)+4);
  for (let i=0;i<64;i++) {
    const x=8+16*(i%8),y=120-16*Math.floor(i/8);
    expect(at(pixels,x,y)[3]).toBe(0);
    const [r,g,b,a]=at(pixels,x+5,y);
    expect(a).toBe(255);
    expect(i%2?b!>g!&&g!>r!:r!>g!&&g!>b!).toBe(true);
  }
  batch.setMatrixAt(65,new THREE.Matrix4().makeTranslation(-.875,-.875,1));
  const next=draw(scene);
  expect(at(next,13,120)[1]).toBeGreaterThan(200);
  expect(at(next,13,120)[0]).toBeLessThan(90);
  batch.position.y=2;
  const moved=draw(scene);
  expect(moved.some(n=>n!==0)).toBe(false);
});

test("Linux dense edge strokes honor all shader instance transforms without a phantom at the origin",()=>{
  const draw=harness(),scene=new THREE.Scene();
  const g=new THREE.InstancedBufferGeometry();
  g.setAttribute("instanceStart",new THREE.Float32BufferAttribute([0,-.25,0],3));
  g.setAttribute("instanceEnd",new THREE.Float32BufferAttribute([0,.25,0],3));
  g.instanceCount=2;
  const matrices=new Float32Array(32);
  for(let j=0;j<2;j++)new THREE.Matrix4().makeTranslation(j-.5,0,0).toArray(matrices,16*j);
  const mat=new THREE.LineBasicMaterial();
  Object.assign(mat,{uniforms:{copyTransforms:{value:matrices},copyCount:{value:2}}});
  scene.add(new THREE.LineSegments(g,mat));
  const p=draw(scene);
  for (const x of [32,96]) expect(p[4*(64*128+x)+3]).toBe(255);
  expect(p[4*(64*128+64)+3]).toBe(0);
});
