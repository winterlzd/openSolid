import { expect, test } from "bun:test";
import { Group, Mesh, MeshBasicMaterial, OrthographicCamera, PlaneGeometry, Raycaster, Vector3 } from "three";
import { boundaryVertices } from "../src/selection_topology";
import { Viewport } from "../src/viewport";

const a = {x: 4,y: 3,z: 0}, b = {x: 2,y: 3,z: 0}, c = {x: 2,y: 5,z: 0};
test("only open edge end points survive tessellation and seam filtering", () => {
  const circle = {curveKind:"circle",a,b,pts:[a,c,b]};
  expect(boundaryVertices([circle,{curveKind:"polyline",a,b,closed:true}])).toEqual([]);
  expect(boundaryVertices([circle, {a,b,curveKind:"line"},{start:b,end:c,curveKind:"arc"}])).toEqual([a,b,c]);
});

test("a visible off-axis vertex on a normal-to-face sketch can be selected for projection", () => {
  const camera = new OrthographicCamera(-100, 100, 100, -100, 0.1, 400);
  camera.position.z = 100;
  camera.updateMatrixWorld();
  const bodies = new Group();
  bodies.add(new Mesh(new PlaneGeometry(200, 200), new MeshBasicMaterial()));
  bodies.updateMatrixWorld(true);
  const a = { x: 80, y: 0, z: 0 }, b = { x: 80, y: 50, z: 0 };
  const vp = Object.assign(Object.create(Viewport.prototype) as Viewport, {
    camera, raycaster: new Raycaster(), bodies, distance: 100, style: "shadedEdges",
    projScratch: new Vector3(), pickVecPt: new Vector3(), visibility: { hiddenIds: new Set() },
    bodyCache: [{ id: "body", vertices: [a], projectionEdges: [{ a, b, topoId: "edge", curveKind: "line" }] }],
    cssW: 200, cssH: 200, updateCamera: () => {},
  });
  expect(vp.pickProjectionSource(180, 100)?.edgeRef?.endpoint).toBe("start");
  const visibility = vp as unknown as { isPointVisible(x: number, y: number, p: Vector3): boolean };
  expect(visibility.isPointVisible(180, 100, new Vector3(80, 0, -8))).toBeFalse();
});
