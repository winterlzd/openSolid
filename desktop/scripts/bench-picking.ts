// One complex, static CAD mesh, different cursor positions. CPU only.
// Run with bun scripts/bench-picking.ts. No renderer or graphics driver needed.
import { DoubleSide, Mesh, MeshBasicMaterial, Raycaster, TorusGeometry, Vector3 } from "three";
import { indexBodyForPicking } from "../src/body_picking";

for (const size of [32,80,200]) {
  const geometry = new TorusGeometry(40,15,size,2*size).toNonIndexed();
  geometry.computeBoundingSphere();
  geometry.computeBoundingBox();
  const body = new Mesh(geometry,new MeshBasicMaterial({side:DoubleSide}));
  const rays = Array.from({length:120},(_,i)=>{
    const r = 35 + 13*Math.sin(i*13.2), a = i*2.092;
    return new Raycaster(new Vector3(r*Math.cos(a),r*Math.sin(a),150),new Vector3(0,0,-1));
  });
  const run = () => {
    let count = 0;
    const times = [];
    for (let i=-12; i<rays.length; i++) {
      const ray = rays[(i+rays.length)%rays.length]!;
      const t = performance.now();
      count += ray.intersectObject(body,false).length;
      if (i >= 0) times.push(performance.now()-t);
    }
    times.sort((a,b)=>a-b);
    return { medianMs:+times[60]!.toFixed(4), p95Ms:+times[113]!.toFixed(4), count };
  };
  const before = run();
  const t = performance.now();
  indexBodyForPicking(body);
  const buildMs = +(performance.now()-t).toFixed(3);
  const after = run();
  if (before.count !== after.count) throw Error("hit count changed");
  console.log({ triangles: geometry.getAttribute("position").count/3, buildMs, before, after });
  geometry.dispose();
  body.material.dispose();
}
