import { expect,test } from "bun:test";
import { BoxGeometry, DoubleSide, Mesh, MeshBasicMaterial, Raycaster, SphereGeometry, Vector3 } from "three";
import { indexBodyForPicking } from "../src/body_picking";

test("an indirect per-body index keeps the original face IDs across transforms and clipped front faces", () => {
  for (const geo of [new SphereGeometry(20,80,60).toNonIndexed(), new BoxGeometry(8,12,14,22,24,26)]) {
    const mesh = new Mesh(geo,new MeshBasicMaterial({side:DoubleSide}));
    const original = geo.getIndex();
    const positions = geo.getAttribute("position").array.slice();
    const ray = new Raycaster();
    const cast = () => {
      const hits: Array<{ id: number | undefined | null; distance:number; normal:number[] }[]> = [];
      for (const angle of [0,.4,-1.2]) {
        mesh.position.set(1,3,-2);
        mesh.rotation.set(.2*angle,angle,.25);
        mesh.updateMatrixWorld(true);
        for (const x of [-4.6,0,2.4,4.75,22]) {
          ray.set(new Vector3(1+x,3,26),new Vector3(0,0,-1));
          hits.push(ray.intersectObject(mesh,false).map(h => ({ id:h.faceIndex,distance:+h.distance.toFixed(6),
            normal:h.face!.normal.toArray().map(v=>+v.toFixed(6)) })));
        }
      }
      return hits;
    };
    const expected = cast();
    expect(expected.some(hits=>hits.length>1)).toBeTrue();
    indexBodyForPicking(mesh);
    expect(geo.boundsTree?.indirect).toBeTrue();
    expect(cast()).toEqual(expected);
    expect(geo.getIndex()).toBe(original);
    expect(geo.getAttribute("position").array).toEqual(positions);
    geo.dispose();
    expect(geo.boundsTree).toBeUndefined();
    expect(cast()).toEqual(expected);
    mesh.material.dispose();
  }
});

test("small parts and normal Three.js overlays retain native raycasts", () => {
  const mesh = new Mesh(new BoxGeometry());
  indexBodyForPicking(mesh);
  expect(mesh.raycast).toBe(Mesh.prototype.raycast);
  expect(mesh.geometry.boundsTree).toBeUndefined();
});
