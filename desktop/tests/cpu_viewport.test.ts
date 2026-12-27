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

test("CPU packed colors keep independent vertex tints even on equally lit triangles",()=>{
  const draw=harness(),scene=new THREE.Scene();
  const geometry=new THREE.PlaneGeometry(1.75,1.75).toNonIndexed();
  const colors=new THREE.Float32BufferAttribute([
    1,0,0, 1,0,0, 1,0,0,
    0,0,1, 0,0,1, 0,0,1,
  ],3);
  geometry.setAttribute("color",colors);
  const part=new THREE.Mesh(geometry,new THREE.MeshBasicMaterial({vertexColors:true}));
  scene.add(part);
  const pixel=(frame:Uint8ClampedArray,n:number)=>[...frame.slice(4*(128*n+n),4*(128*n+n)+4)];
  const first=draw(scene);
  const red=pixel(first,32),blue=pixel(first,96);
  expect(red[0]).toBeGreaterThan(160);
  expect(red.slice(1)).toEqual([0,0,255]);
  expect(blue).toEqual([0,0,red[0]!,255]);
  for(let i=0;i<3;i++)colors.setXYZ(i,0,1,0);
  const next=draw(scene);
  expect(pixel(next,32)).toEqual([0,red[0]!,0,255]);
  expect(pixel(next,96)).toEqual(blue);
  expect(pixel(first,32)).toEqual(red);
});

test("reused CPU coverage updates the packed shade table between frames",()=>{
  const draw=harness(),scene=new THREE.Scene();
  const geometry=new THREE.PlaneGeometry(.75,.75,8,8);
  const batch=new THREE.InstancedMesh(geometry,new THREE.MeshBasicMaterial(),2);
  for(let i=0;i<2;i++){
    batch.setMatrixAt(i,new THREE.Matrix4().makeTranslation(i-.5,0,0));
    batch.setColorAt(i,new THREE.Color(0x000000));
  }
  scene.add(batch);
  const pixel=(frame:Uint8ClampedArray,x:number)=>[...frame.slice(4*(128*64+x),4*(128*64+x)+4)];
  const black=draw(scene);
  expect(pixel(black,32)).toEqual([0,0,0,255]);
  expect(pixel(black,96)).toEqual([0,0,0,255]);
  batch.setColorAt(0,new THREE.Color(0xff0000));
  batch.setColorAt(1,new THREE.Color(0x00ff00));
  const next=draw(scene),r=pixel(next,32)[0]!;
  expect(r).toBeGreaterThan(160);
  expect(pixel(next,32)).toEqual([r,0,0,255]);
  expect(pixel(next,96)).toEqual([0,r,0,255]);
  expect(pixel(next,64)).toEqual([0,0,0,0]);
});

test("CPU wheel and release reuse only two pixel buffers and clear old depth and colors",()=>{
  let allocated=0, frame=new Uint8ClampedArray(0);
  const ctx={
    canvas:{},
    createImageData:(w:number,h:number)=>{allocated++;return {data:new Uint8ClampedArray(w*h*4)}},
    putImageData:(image:ImageData)=>{frame=image.data as Uint8ClampedArray<ArrayBuffer>}
  } as unknown as CanvasRenderingContext2D;
  const cpu=new CPUViewport(ctx,{setAttribute:()=>{}} as unknown as HTMLElement);
  const cam=new THREE.OrthographicCamera(-1,1,1,-1,.1,80);
  cam.position.z=5;
  cam.updateMatrixWorld();
  const scene=new THREE.Scene();
  const part=new THREE.Mesh(new THREE.PlaneGeometry(1,1),new THREE.MeshBasicMaterial({color:0xff0000}));
  scene.add(part);
  for(const moving of [false,true,false,true,false,true]){
    const previous=frame;
    cpu.draw(scene,cam,920,620,moving);
    expect(frame.length).not.toBe(previous.length);
    expect(frame.length).toBeLessThanOrEqual(4*(moving?410000:1550000));
    const center=4*(Math.floor(ctx.canvas.height/2)*ctx.canvas.width+Math.floor(ctx.canvas.width/2));
    expect(frame[center+3]).toBe(part.visible?255:0);
    if(part.visible)expect(frame[center]).toBeGreaterThan(170);
    if(moving){
      part.visible=!part.visible;
      part.position.z-=1;
    }
  }
  expect(allocated).toBe(2);
});

test("CPU isolation blends one front layer against clear or solid backgrounds in either order",()=>{
  const draw=harness(),scene=new THREE.Scene();
  const geometry=new THREE.BoxGeometry(1,1,.2);
  const glass=new THREE.Mesh(geometry,new THREE.MeshBasicMaterial({
    color:0xff0000,transparent:true,opacity:.35,depthWrite:false,
  }));
  const rear=glass.clone();
  rear.position.z=-1;
  rear.material=glass.material.clone();
  rear.material.color.set(0x00ff00);
  const at=()=>draw(scene).slice(4*(128*64+64),4*(128*64+65));
  scene.add(rear,glass);
  const clear=at();
  expect(clear[3]).toBe(Math.round(.35*255));
  expect(clear[0]!).toBeGreaterThan(200);
  expect(clear[1]).toBe(0);
  scene.add(rear);
  expect(at()).toEqual(clear);
  const opaque=new THREE.Mesh(geometry,new THREE.MeshBasicMaterial({color:0x0000ff}));
  opaque.position.z=-2;
  scene.add(opaque);
  const blend=at();
  expect(blend[3]).toBe(255);
  // Both the source and composited frame have been rounded to bytes.
  expect(Math.abs(blend[0]!-clear[0]!*.35)).toBeLessThan(.68);
  expect(blend[1]).toBe(0);
  expect(blend[2]!).toBeGreaterThan(120);
  opaque.position.z=2;
  const solid=at();
  expect(solid[0]).toBe(0);
  expect(solid[2]!).toBeGreaterThan(200);
  scene.remove(opaque);
  expect(at()).toEqual(clear);
});
