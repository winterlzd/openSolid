// Real WebGL2 fixture. Bundled into a blank Playwright page by
// verify-interactions.mjs, independent of the desktop or a user's documents.
import * as THREE from "three";
import { OtherFaces } from "../src/other_faces";
import { AssemblyBatches } from "../src/assembly_batches";
import { AssemblyViewportLayer } from "../src/viewport_assembly";
import type { AssemblyView, BodyView, ComponentView } from "../src/mygo";

const width = 640, height = 480;
const renderer = new THREE.WebGLRenderer({ antialias: true });
renderer.localClippingEnabled = true;
renderer.setSize(width, height);
const gl = renderer.getContext();
const camera = new THREE.OrthographicCamera(-80,80,60,-60,0.1,800);
const scene = new THREE.Scene();
const light = new THREE.DirectionalLight(0xffffff, 2);
light.position.set(100,200,100);
scene.background = new THREE.Color(0xf3f4ff);
scene.add(light, new THREE.AmbientLight(0xffffff, 1.25));

const side = 11, count = side * side;
const shape = new THREE.BoxGeometry(6, 5, 3).toNonIndexed();
const makeBody = (): BodyView => ({
  id:"block", positions:Array.from(shape.getAttribute("position").array),
  normals:Array.from(shape.getAttribute("normal").array), edges:[], volume:90, area:126, triangles:12,
});
function setup(shared: boolean, batches?: AssemblyBatches) {
  const layer = new AssemblyViewportLayer(new THREE.Vector2(width, height), undefined, batches);
  const components = Array.from({ length:count }, (_, i) => {
    const rot = new THREE.Quaternion().setFromEuler(new THREE.Euler(i*.15, i*.3, .29));
    const pos = { x:(i%side-5)*10, y:(Math.floor(i/side)-5)*10, z:i%3*4 };
    const useCopy = shared && i > 0;
    return {id:"c"+i, name:"c"+i, pose:{pos,rot}, color:i%3 === 0 ? "#c9795d" : undefined,
      geometryOf:useCopy ? "c0" : undefined, bodies:useCopy ? [] : [makeBody()]} as unknown as ComponentView;
  });
  const update = () => layer.update({components} as AssemblyView, false, "shadedEdges","#fff",null);
  update();
  scene.add(layer.root);
  return {layer,components,update,masks:new OtherFaces()};
}
const single = setup(false);
let shared = setup(true);
function draw(model: typeof single, angle = 0.15) {
  single.layer.setVisible(model === single);
  shared.layer.setVisible(model === shared);
  camera.position.set(220*Math.sin(angle), -32, 220*Math.cos(angle));
  camera.lookAt(0,0,0);
  camera.updateMatrixWorld();
  model.layer.prepareFrame(camera);
  renderer.render(scene,camera);
}
function image(model: typeof single) {
  draw(model);
  const data = new Uint8Array(width*height*4);
  gl.readPixels(0,0,width,height,gl.RGBA,gl.UNSIGNED_BYTE,data);
  if (gl.getError() !== gl.NO_ERROR || gl.isContextLost()) throw Error("assembly WebGL read failed");
  const {calls,triangles} = renderer.info.render;
  return {data,calls,triangles};
}
function compare(label:string) {
  const a = image(single), b = image(shared);
  let differs = 0, foreground = 0, total = 0;
  for (let i=0; i<a.data.length; i+=4) {
    if (a.data[i] !== a.data[0] || a.data[i+1] !== a.data[1]) foreground++;
    let max = 0;
    for (let j=i; j<i+3; j++) max = Math.max(max,Math.abs(a.data[j]!-b.data[j]!));
    total += max;
    if (max > 4) differs++;
  }
  const meanMaxChannel = +(total/Math.max(1,foreground)).toFixed(4);
  if (foreground < 20000 || a.triangles !== b.triangles || differs > foreground*.005 || meanMaxChannel > 0.25) {
    throw Error(JSON.stringify({label,foreground,differs,meanMaxChannel,calls:[a.calls,b.calls],triangles:[a.triangles,b.triangles]}));
  }
  return {label,foreground,differs,meanMaxChannel,calls:[a.calls,b.calls],triangles:b.triangles};
}
async function orbit(n: number) {
  const times = [[],[]] as [number[], number[]];
  // Alternate the order so software rasterization doesn't systematically
  // favor the first version. The numbers measure submission, not GPU time.
  for (let i=-4; i<n; i++) for (const k of i%2 ? [1,0] : [0,1]) {
    await new Promise(requestAnimationFrame);
    const model = k ? shared : single;
    const t = performance.now();
    draw(model, i*.005);
    const dt = performance.now()-t;
    if (i>=0) times[k]!.push(dt);
  }
  return times.map(samples => {
    samples.sort((a,b)=>a-b);
    return {n,p50:+samples[Math.floor(n/2)]!.toFixed(3),p95:+samples[Math.ceil(n*.95)-1]!.toFixed(3)};
  });
}
async function verify(n=0) {
  const stats = [compare("opaque")];
  const submitMs = n ? await orbit(n) : undefined;
  // Expanding one multi-body component across pages must not recreate
  // geometry already in the scene. Eviction releases only the removed body.
  const initial = single.layer.faceTarget("c0", "block")!;
  const list = single.components[0]!.bodies;
  list.unshift({...makeBody(), id:"extra"});
  single.update();
  const extra = single.layer.faceTarget("c0", "extra")!;
  if (!extra || single.layer.faceTarget("c0", "block") !== initial) throw Error("second page rebuilt resident body");
  let disposed = 0;
  extra.mesh.geometry.addEventListener("dispose", () => disposed++);
  list.shift();
  single.update();
  if (disposed !== 1 || initial.geometry.users !== 1 || single.layer.faceTarget("c0", "block") !== initial) throw Error("incorrect page eviction");
  compare("resident after page eviction");
  for (const model of [single,shared]) {
    const body = model.layer.faceTarget("c0","block")!;
    const face = body.faceGroups.find(f => f.normal.z > .9)!;
    if (!model.masks.hide(body,face.faceId)) throw Error("mask failed");
    model.layer.refreshBatches();
  }
  stats.push(compare("single face masked"));
  for (const model of [single,shared]) {
    model.masks.restore();
    model.layer.refreshBatches();
  }
  stats.push(compare("restored"));
  // Exercise the same dense shader at a smaller per-batch triangle limit.
  // Four batches, including a short final group, use different uniforms.
  shared.layer.dispose();
  scene.remove(shared.layer.root);
  shared = setup(true, new AssemblyBatches(256, 36*12));
  const dense = [compare("dense shared edges")];
  if (dense[0]!.calls[1] !== 8) throw Error("dense copies were not split into four groups");
  shared.layer.clearComponents();
  shared.update();
  dense.push(compare("dense after release"));
  for (const model of [single,shared]) {
    model.components[0]!.hidden = true;
    model.components[2]!.suppressed = true;
    model.components[3]!.transparent = true;
    model.components[4]!.displayStyle = "wire";
    model.components[8]!.displayPose = {pos:{x:68,y:0,z:0}, rot:{x:0,y:0,z:0,w:1}};
    model.update();
    model.layer.highlightComponents(["c11"]);
  }
  dense.push(compare("hidden/suppressed/transparent/wire/pose/selection"));
  for (const model of [single,shared]) model.layer.setStyle("shadedEdges","#fff",[new THREE.Plane(new THREE.Vector3(1,-.3,0).normalize(),4)]);
  dense.push(compare("dense clipped edges"));
  const mixed=shared.components;
  shared.layer.dispose();
  scene.remove(shared.layer.root);
  shared=setup(true);
  shared.components.splice(0, mixed.length, ...mixed);
  shared.update();
  shared.layer.highlightComponents(["c11"]);
  for (const model of [single, shared]) model.layer.setStyle("shadedEdges", "#fff", null);
  stats.push(compare("hidden/suppressed/transparent/wire/pose/selection"));
  for (const model of [single,shared]) model.layer.setStyle("shaded","#fff",[new THREE.Plane(new THREE.Vector3(1,-.3,0).normalize(),4)]);
  stats.push(compare("shaded + clipped"));
  for (const model of [single,shared]) {
    model.layer.dispose();
    scene.remove(model.layer.root);
  }
  shape.dispose();
  renderer.dispose();
  return {stats,dense,submitMs};
}
Object.assign(globalThis,{verifyAssemblyDraw:verify});
