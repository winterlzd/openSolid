import { pickFrame, type PickFrame } from "../src/screen_pick";
// CPU only. Move across 121 separately rotated components, with and without
// camera motion. Run with bun scripts/bench-assembly.ts.
import * as THREE from "three";
import { AssemblyViewportLayer } from "../src/viewport_assembly";
import type { AssemblyView, ComponentView } from "../src/mygo";

const w = 1600, h = 1000;
const camera = new THREE.PerspectiveCamera(50, w/h, 0.1, 1000);
camera.position.z = 180;
camera.updateMatrixWorld();
const raycaster = new THREE.Raycaster();
const scratch = new THREE.Vector3();
let frame: PickFrame | undefined;
const toNDC = (x:number,y:number) => new THREE.Vector2(x/w*2-1,1-y/h*2);
const geometry = new THREE.TorusGeometry(4, 1.2, 6, 32).toNonIndexed();
const positions = Array.from(geometry.getAttribute("position").array);
const normals = Array.from(geometry.getAttribute("normal").array);
const components = Array.from({ length: 121 }, (_,i) => {
  const q = new THREE.Quaternion().setFromEuler(new THREE.Euler(0.3*Math.sin(i), i*0.35, 0.8));
  const pose = { pos:{x: (i%11-5)*13, y: (Math.floor(i/11)-5)*13, z: (i%4)*3}, rot:q };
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
      camera.position.x = 50 * Math.sin(i/50);
      camera.lookAt(0,0,0);
      camera.updateMatrixWorld();
    }
    const x = w/2 - 448 + ((i+240)*31)%896;
    const y = h/2 - 437 + ((i+240)*71)%874;
    const start = performance.now();
    frame = pickFrame(frame, camera, w, h, scratch);
    const hit = layer.pickComponent(x,y,"all",frame,180,toNDC,raycaster);
    if (i < 0) continue;
    times.push(performance.now() - start);
    const kind = hit?.kind ?? "miss";
    counts[kind] = (counts[kind] ?? 0) + 1;
    for (const c of hit?.id ?? "-") fingerprint = (Math.imul(fingerprint,31)+c.charCodeAt(0))|0;
  }
  times.sort((a,b)=>a-b);
  console.log({ orbit, medianMs:+times[120]!.toFixed(4), p95Ms:+times[227]!.toFixed(4), counts, fingerprint });
}
