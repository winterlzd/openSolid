// CPU topology construction only. Same positions, groups and normals on both paths.
import { TorusGeometry } from "three";
import { buildBodyTopology } from "../src/body_topology";
import type { BodyViewEx } from "../src/viewport";

const n = Number(process.argv[2]) || 80;
const geo = new TorusGeometry(40,15,n,2*n).toNonIndexed();
const positions = Array.from(geo.getAttribute("position").array);
const normals = Array.from(geo.getAttribute("normal").array);
const triangles = positions.length / 9;
const center = {x:0,y:0,z:0}, normal = {x:0,y:0,z:1};
const body: BodyViewEx = {
  id:"ring", area:0, volume:0, triangles, positions, normals, edges:[],
  faceGroups:[{faceId:0, center, origin:center, normal, planar:false, triStart:0, triCount:triangles}],
  edgeGroups:[{edgeId:0, a:center, b:normal, convex:true}],
};

for (const part of [true,false]) {
  const times: number[] = [];
  for (let run=0; run<14; run++) {
    const start = performance.now();
    const result = buildBodyTopology(body, part);
    const elapsed = performance.now()-start;
    if (result.triToFace.length!==triangles || result.smoothNormals.length!==positions.length ||
        result.faceGroups[0]?.positions.length!==positions.length) throw new Error("invalid topology");
    if (run>=3) times.push(elapsed);
  }
  times.sort((a,b)=>a-b);
  console.log(JSON.stringify({part,triangles, medianMs:times[5], p90Ms:times[9]}));
}
