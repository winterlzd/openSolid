import { pickFrame, type PickFrame } from "../src/screen_pick";
// CPU only. Pass the grid width (default 11) to run larger assemblies,
// e.g. bun scripts/bench-assembly.ts 32. Preserve the screen coverage.
import * as THREE from "three";
import { AssemblyViewportLayer } from "../src/viewport_assembly";
import type { AssemblyView, ComponentView } from "../src/mygo";

const w = 1600, h = 1000;
const side = Number(process.argv[2] ?? 11);
if (!Number.isInteger(side) || side < 1 || side > 64) throw new Error("grid width must be 1–64");
const scale = side/11, center = (side-1)/2;
const camera = new THREE.PerspectiveCamera(50, w/h, 0.1, 1000*Math.max(1,scale));
camera.position.z = 180*scale;
camera.updateMatrixWorld();
const raycaster = new THREE.Raycaster();
const scratch = new THREE.Vector3();
let frame: PickFrame | undefined;
const toNDC = (x:number,y:number) => new THREE.Vector2(x/w*2-1,1-y/h*2);
const geometry = new THREE.TorusGeometry(4, 1.2, 6, 32).toNonIndexed();
const positions = Array.from(geometry.getAttribute("position").array);
const normals = Array.from(geometry.getAttribute("normal").array);
const components = Array.from({ length: side*side }, (_,i) => {
  const q = new THREE.Quaternion().setFromEuler(new THREE.Euler(0.3*Math.sin(i), i*0.35, 0.8));
  const pose = { pos:{x: (i%side-center)*13, y: (Math.floor(i/side)-center)*13, z: (i%4)*3}, rot:q };
  return { id: "c"+i, name: "part-"+i, pose, geometryOf:i ? "c0" : undefined, bodies: i ? [] : [
    { id:"b", positions:positions.slice(), normals:normals.slice(), edges:[], triangles:positions.length/9 }
  ] } as unknown as ComponentView;
});
const layer = new AssemblyViewportLayer(new THREE.Vector2(w,h));
layer.setVisible(true);
const t = performance.now();
layer.update({components} as AssemblyView, false, "shadedEdges", "#fff", null);
console.log({ components:components.length, triangles:components.length*positions.length/9, buildMs:+(performance.now()-t).toFixed(3) });
for (const orbit of [false, true]) {
  const times = [];
  const counts: Record<string,number> = {};
  let fingerprint = 0;
  for (let i = -20; i < 240; i++) {
    if (orbit) {
      camera.position.x = 50 * scale * Math.sin(i/50);
      camera.lookAt(0,0,0);
      camera.updateMatrixWorld();
    }
    const x = w/2 - 448 + ((i+240)*31)%896;
    const y = h/2 - 437 + ((i+240)*71)%874;
    const start = performance.now();
    frame = pickFrame(frame, camera, w, h, scratch);
    const hit = layer.pickComponent(x,y,"all",frame,180*scale,toNDC,raycaster);
    if (i < 0) continue;
    times.push(performance.now() - start);
    const kind = hit?.kind ?? "miss";
    counts[kind] = (counts[kind] ?? 0) + 1;
    for (const c of hit?.id ?? "-") fingerprint = (Math.imul(fingerprint,31)+c.charCodeAt(0))|0;
  }
  times.sort((a,b)=>a-b);
  console.log({ orbit, medianMs:+times[120]!.toFixed(4), p95Ms:+times[227]!.toFixed(4), counts, fingerprint });
}

// Same rigid translation and world depth bounds, without WebGL submission.
// Include detaching and restoring the moving instance once per playback.
const bounds = new THREE.Sphere(), box = new THREE.Box3();
const moving = components[Math.floor(components.length/2)]!;
function playback(single: boolean) {
  const start = performance.now();
  for (let i=0; i<60; i++) {
    const pos = {...moving.pose.pos, z:i*2};
    if (single) layer.previewTranslation(moving.id, pos, bounds);
    else {
      const preview = components.map(c => c === moving ? {...c, displayPose:{...c.pose, pos}} : c);
      layer.update({components:preview} as AssemblyView, true, "shadedEdges", "#fff", null);
      layer.computeWorldBounds(box.makeEmpty());
      box.getBoundingSphere(bounds);
    }
  }
  if (layer.getComponentWorldPosition(moving.id)?.z !== 118) throw new Error("missing preview");
  if (single) layer.endTranslation();
  else layer.update({components} as AssemblyView, true, "shadedEdges", "#fff", null);
  layer.computeWorldBounds(box.makeEmpty());
  box.getBoundingSphere(bounds);
  return performance.now() - start;
}
const full: number[] = [], single: number[] = [];
for (let i=-4; i<21; i++) {
  for (const mode of i%2 ? [true,false] : [false,true]) {
    const ms = playback(mode);
    if (i>=0) (mode ? single : full).push(ms);
  }
}
for (const [mode,times] of Object.entries({full,single})) {
  times.sort((a,b)=>a-b);
  console.log({mode, frames:60, medianMs:+times[10]!.toFixed(3), p95Ms:+times[19]!.toFixed(3)});
}
layer.dispose();
