import { expect, test } from "bun:test";
import * as THREE from "three";
import { HiddenPreview } from "../src/visibility_preview";
import { DeferredBounds, ViewportPages, revealable } from "../src/viewport_pages";
import type { BodyView, ComponentView, Snapshot } from "../src/mygo";

function page(hidden = false): BodyView {
  return { id: "body1", hidden, triangles: 1, volume: 1, area: 1,
    positions: [], normals: [], edges: [],
    deferred: { index: 0, min: {x:-1,y:-2,z:-3}, max: {x:4,y:5,z:6}, memoryBytes: 200, gpuBytes: 300 },
  };
}

function state(bodyRev: number, hidden = false, geometryFromRev?: number) {
  return { docId:"part", bodyRev, geometryFromRev, bodies:[page(hidden)] } as Snapshot;
}

test("a hidden preview borrows geometry and leaves the model and its transforms alone", () => {
  const preview = new HiddenPreview();
  const parent = new THREE.Group();
  const source = new THREE.Mesh(new THREE.BoxGeometry(), new THREE.MeshStandardMaterial());
  parent.visible = false;
  parent.position.set(12, 0, 0);
  source.position.set(-5, 0, 2);
  parent.add(source);
  let releases = 0;
  source.geometry.addEventListener("dispose", () => releases++);
  const s = state(1);
  expect(preview.show(s, [source])).toBe(true);
  const ghost = preview.root.children[0] as THREE.Mesh;
  expect(ghost.geometry).toBe(source.geometry);
  expect(ghost.material).not.toBe(source.material);
  expect(new THREE.Vector3().setFromMatrixPosition(ghost.matrix).toArray()).toEqual([7,0,2]);
  expect(preview.show(s, [])).toBe(false);
  expect(preview.root.children.length).toBe(0);
  expect(preview.show(state(2, true), [])).toBe(true);
  expect(preview.root.children[0]).toBeInstanceOf(THREE.LineSegments);
  preview.hide();
  preview.dispose();
  expect(source.material.transparent).toBe(false);
  expect(source.parent).toBe(parent);
  expect(parent.visible).toBe(false);
  expect(releases).toBe(0);
  source.geometry.dispose();
  source.material.dispose();
});

test("hidden bounds use the occurrence transform and skip suppressed parts, generated copies and visible owners", () => {
  const root = { id:"top", hidden:true, suppressed:false, bodies:[] } as unknown as ComponentView;
  const src = { ...root, id:"source", hidden:false, bodies:[page()], worldMat4:new THREE.Matrix4().toArray() };
  const child = { ...root, ownerId:"top", id:"top/1", geometryOf:"source", worldMat4:new THREE.Matrix4().makeTranslation(13,-5,0).toArray() };
  expect(revealable(child, src)).toBe(false);
  expect(revealable(child, {...root, suppressed:true})).toBe(false);
  expect(revealable(child, {...root, patternId:"p1"})).toBe(false);
  expect(revealable({...child, suppressed:true}, root)).toBe(false);
  const s = { assembly: { components:[root, src], leaves:[child] } } as Snapshot;
  const bounds = new DeferredBounds();
  bounds.update(s);
  expect(bounds.bounds.min.toArray()).toEqual([-1,-2,-3]);
  bounds.update(s, true);
  expect(bounds.bounds.min.toArray()).toEqual([12,-7,-3]);
  expect(bounds.bounds.max.toArray()).toEqual([17,0,6]);
  bounds.clear();
  bounds.lines.material.dispose();
});

test("a display edit retains loaded pages only for the advertised predecessor and aborts stale fetches", async () => {
  const raf = globalThis.requestAnimationFrame, caf = globalThis.cancelAnimationFrame;
  const frames: FrameRequestCallback[] = [];
  globalThis.requestAnimationFrame = cb => frames.push(cb);
  globalThis.cancelAnimationFrame = () => {};
  try {
    const requests: { signal:AbortSignal, deliver:(b:BodyView[])=>void }[] = [];
    const changed: number[] = [];
    const pages = new ViewportPages((doc, rev, ids, signal) =>
      new Promise(resolve => requests.push({ signal, deliver:resolve })),
      s => changed.push(s.bodyRev), () => {}, e => { throw e; });
    const policy = {lightweight:false, memoryMiB:64, gpuMiB:32};
    const bind = (s: Snapshot) => pages.bind(s, policy);
    bind(state(1));
    frames.shift()!(0);
    const early = state(2,true,1);
    bind(early);
    expect(requests[0]!.signal.aborted).toBe(true);
    const loaded = { ...page(), deferred:undefined, positions:[2,3,4] };
    requests[0]!.deliver([loaded]);
    await Promise.resolve();
    expect(early.bodies[0]!.deferred).toBeDefined();
    const shown = state(3,false,2);
    bind(shown);
    frames.shift()!(1);
    requests[1]!.deliver([loaded]);
    await Promise.resolve();
    expect(changed).toEqual([3]);
    expect(shown.bodies[0]!.positions).toBe(loaded.positions);
    const reused = state(4,true,3);
    bind(reused);
    expect(reused.bodies[0]!.hidden).toBe(true);
    expect(reused.bodies[0]!.positions).toBe(loaded.positions);
    expect(shown.bodies[0]!.hidden).toBe(false);
    expect(frames).toHaveLength(0);
    const stale = state(6,false,5);
    bind(stale);
    expect(stale.bodies[0]!.deferred).toBeDefined();
    expect(frames).toHaveLength(1);
  } finally {
    if (raf) globalThis.requestAnimationFrame = raf;
    else Reflect.deleteProperty(globalThis,"requestAnimationFrame");
    if (caf) globalThis.cancelAnimationFrame = caf;
    else Reflect.deleteProperty(globalThis,"cancelAnimationFrame");
  }
});
