import type { Intersection, Mesh, Raycaster } from "three";
import { acceleratedRaycast, MeshBVH } from "three-mesh-bvh";

// Mesh.raycast enumerates faces in document order. Keep that tie breaker
// for a ray exactly on a shared edge. Preserve *all* intersections because
// the nearest one can be on the clipped side of a section plane.
function raycastBody(this: Mesh, raycaster: Raycaster, hits: Intersection[]) {
  const first = hits.length;
  acceleratedRaycast.call(this,raycaster,hits);
  if (hits.length-first > 1) {
    const ordered = hits.splice(first).sort((a,b) => (a.faceIndex ?? 0)-(b.faceIndex ?? 0));
    for (const hit of ordered) hits.push(hit);
  }
}

/** Only static part / component meshes use this. The same local tree remains
 * valid under assembly pose changes. No Three.js prototypes are replaced. */
export function indexBodyForPicking(mesh: Mesh) {
  const geo = mesh.geometry;
  const count = geo.index?.count ?? geo.getAttribute("position").count;
  if (count < 2048 * 3) return;
  // indirect is essential. Face groups and CAD topology IDs refer to the
  // original triangle order and the stencil meshes share this geometry.
  if (!geo.boundsTree) {
    geo.boundsTree = new MeshBVH(geo,{ indirect:true, setBoundingBox:false });
    geo.addEventListener("dispose", () => { geo.boundsTree = undefined; });
  }
  mesh.raycast = raycastBody;
}
