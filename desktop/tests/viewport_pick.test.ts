import { expect, test } from "bun:test";
import * as THREE from "three";
import { Viewport } from "../src/viewport";

// Exercise the public part picker without constructing a DOM or WebGL renderer.
function scene(count: number) {
  const vertices = Array.from({ length: count }, (_, i) => ({
    x: i % 200 - 100, y: Math.floor(i / 200) - 50, z: 0,
  }));
  const body = {
    id: "part", mesh: { visible: true }, vertices,
    edgeSegments: vertices.map((a, i) => ({ a, b: { ...a, x: a.x + 0.75 }, topoId: "edge" + i })),
  };
  const camera = new THREE.PerspectiveCamera(90, 2, 0.1, 20000);
  const view = Object.assign(Object.create(Viewport.prototype), {
    camera, distance: 100, quat: new THREE.Quaternion(), target: new THREE.Vector3(),
    lastCamTarget: new THREE.Vector3(), lastCamQuat: new THREE.Quaternion(),
    camFwdScratch: new THREE.Vector3(), camUpScratch: new THREE.Vector3(),
    cssW: 1600, cssH: 800, style: "wire", visibility: { hiddenIds: new Set() },
    pickVecA: new THREE.Vector3(), pickVecB: new THREE.Vector3(),
    pickVecPt: new THREE.Vector3(), projScratch: new THREE.Vector3(), bodyCache: [body],
  });
  return { view: view as Viewport, state: view, body, camera };
}

test("dense part picks follow camera, canvas, visibility and geometry changes", () => {
  const { view, state, camera } = scene(20000);
  const check = (x: number, y: number) => {
    expect(view.pickAt(x, y, "vertex")?.id).toBe("part:v10100");
    expect(view.pickAt(x + 1, y, "edge")?.id).toBe("edge10100");
  };
  check(800, 400);
  check(800, 400);
  state.target.x = 10;
  check(760, 400);
  state.cssW = 2400;
  check(1140, 400);
  camera.zoom = 2;
  camera.updateProjectionMatrix();
  check(1080, 400);
  state.visibility.hiddenIds.add("part");
  expect(view.pickAt(1080, 400, "vertex")).toBeNull();
  expect(view.pickAt(1080, 400, "edge")).toBeNull();
  state.visibility.hiddenIds.clear();
  state.bodyCache = [scene(200).body];
  expect(view.pickAt(1080, 400, "edge")).toBeNull();
  expect(view.pickAt(1080, 400, "vertex")).toBeNull();
});

if (process.env.BENCH_PICK) {
  test("dense part pointer sweep", () => {
    const { view } = scene(20000);
    for (const filter of ["edge", "vertex"] as const) {
      const times = [];
      for (let pass = 0; pass < 8; pass++) {
        const start = performance.now();
        let hits = 0;
        for (let i = 0; i < 100; i++) {
          if (view.pickAt(450 + i * 7, 230 + (i * 19) % 340, filter)) hits++;
        }
        times.push((performance.now() - start) / 100);
        expect(hits).toBe(100);
      }
      console.log(filter, times.slice(1).sort((a, b) => a - b)[3], "median ms/pick");
    }
  }, 30000);
}

test("warm moves reuse projections without caching the hit or the tolerance", () => {
  const { view, state } = scene(1000);
  let projections = 0;
  state.projScratch = new class extends THREE.Vector3 {
    override project(camera: THREE.Camera) {
      projections++;
      return super.project(camera);
    }
  }();
  expect(view.pickEdge(400, 600)?.topoId).toBe("edge0");
  expect(projections).toBeGreaterThan(0);
  const cold = projections;
  expect(view.pickEdge(440, 600)?.topoId).toBe("edge10");
  expect(view.pickEdge(440, 605, 4)).toBeNull();
  expect(view.pickEdge(440, 605, 6)?.topoId).toBe("edge10");
  expect(projections).toBe(cold);
});
