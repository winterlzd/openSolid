import { expect, test } from "bun:test";
import { Vector3 } from "three";
import { LineSegments2 } from "three/examples/jsm/lines/LineSegments2.js";
import { Silhouette } from "../src/silhouette";
import { NavigationStats } from "../src/navigation";
import { SketchLines } from "../src/sketch_lines";

test("perspective silhouettes track the eye and share a triangle across edges", () => {
  const v = [new Vector3(1, 0, 2), new Vector3(4, 0, 2), new Vector3(1, 5, 2)];
  const n = [new Vector3(0, 0, 1), new Vector3(0, 0.2, 1).normalize(), new Vector3(-0.1, 0, 1).normalize()];
  const data = new Silhouette([0, 1, 0, 1, 0, 2, 0, 2], v, n);
  const out = new Float32Array(data.length * 6);
  for (const x of [-10, 0, 10]) for (const y of [-10, 0, 10]) for (const z of [1.5, 2, 2.5]) {
    const eye = new Vector3(x, y, z);
    const forward = n.map(dir => dir.dot(eye.clone().sub(v[0]!)) >= 0);
    const expected = [];
    for (const k of [1, 2]) {
      if (forward[0] !== forward[k]) expected.push(...v[0]!.toArray(), ...v[k]!.toArray());
    }
    expect([...out.slice(0, data.write(eye, out))]).toEqual(expected);
  }
  expect(new Silhouette([], [], []).write(v[0]!, out)).toBe(0);
});

test("shorter previews reuse the big buffer without drawing the old tail", () => {
  const lines = new SketchLines(8, 0.9);
  lines.draw([0, 0, 0, 3, 4, 0, 3, 4, 0, 3, 4, 8], "#ffcc00", 1.2, true);
  const first = lines.children[0] as LineSegments2;
  const geometry = first.geometry;
  const distances = geometry.getAttribute("instanceDistanceEnd");
  expect(distances.getX(0)).toBe(5);
  expect(distances.getX(1)).toBe(13);
  lines.begin();
  expect(first.visible).toBeFalse();
  lines.draw([3, 4, 0, 3, 8, 0], "#ffffff", 2.5, true);
  expect(first.geometry).toBe(geometry);
  expect(first.visible).toBeTrue();
  expect(distances.getX(0)).toBe(4);
  expect(geometry.instanceCount).toBe(1);
  expect(first.material.linewidth).toBe(2.5);
  lines.begin();
  lines.draw(Array(6 * 3).fill(7), "#ffffff", 2, true);
  expect(first.geometry).not.toBe(geometry);
  expect(first.geometry.instanceCount).toBe(3);
  lines.draw([0, 0, 0, 0, 0, 1], "#ffffff", 2);
  expect(lines.children.length).toBe(2);
  lines.dispose();
  expect(lines.children.length).toBe(0);
  expect(lines.active).toBeFalse();
});

test("navigation metrics ignore isolated movement and reset at revision boundaries", () => {
  const stats = new NavigationStats();
  stats.record(0, 1920, 1200);
  stats.record(20, 1920, 1200);
  expect(stats.finish()).toBeUndefined();
  for (const t of [100, 110, 130, 150, 180]) stats.record(t, 1600, 1000);
  expect(stats.finish()).toEqual({
    width: 1600, height: 1000, intervals: 4, over24Ms: 1, meanMs: 20, medianMs: 20, p95Ms: 30, fps: 50,
  });
  for (let i = 0; i < 500; i++) stats.record(i * 10, 1000, 600);
  expect(stats.finish()?.intervals).toBe(180);
  expect(stats.finish()).toBeUndefined();
});

test("parallel silhouettes depend on viewing direction alone", () => {
  const vertices = [new Vector3(1,0,2000), new Vector3(4,0,2000)];
  const normals = [new Vector3(0,0,1),new Vector3(0,.2,1).normalize()];
  const silhouette = new Silhouette([0,1,0,1],vertices,normals);
  const out = new Float32Array(6);
  expect(silhouette.write(new Vector3(0,-1,.1),out,true)).toBe(6);
  expect([...out]).toEqual([1,0,2000,4,0,2000]);
  expect(silhouette.write(new Vector3(0,1,.1),out,true)).toBe(0);
});

test("navigation metrics identify the gesture and keep CPU submission timing separate", () => {
  const stats = new NavigationStats();
  for (let i = 0; i < 36; i++) stats.record(i*20,1200,800,"pan",i<34?2:8);
  const pan = stats.finish()!;
  expect(pan.intervals).toBe(35);
  expect(pan.gesture).toBe("pan");
  expect(pan.p95Ms).toBe(20);
  expect(pan.submitP95Ms).toBe(8);
  for (let i = 0; i < 10; i++) stats.record(i*10,1200,800,i<5?"orbit":"roll",1);
  expect(stats.finish()?.gesture).toBe("mixed");
  for (let i = 0; i < 10; i++) stats.record(i*10,1200,800,"zoom",1);
  expect(stats.finish()?.gesture).toBe("zoom");
});

test("slow frames latch the Mac fallback only until the gesture ends", () => {
  const stats = new NavigationStats();
  for (const t of [0, 33, 50, 100, 116, 266]) stats.record(t, 1624, 1015);
  expect(stats.underPressure).toBeFalse();
  stats.record(416, 1624, 1015);
  expect(stats.underPressure).toBeTrue();
  for (let i = 1; i <= 200; i++) stats.record(416 + i * 16, 1200, 750);
  expect(stats.underPressure).toBeTrue();
  expect(stats.finish()?.over24Ms).toBe(0);
  expect(stats.underPressure).toBeFalse();
  for (const t of [0, 16, 32]) stats.record(t, 1200, 750, "orbit", 14);
  expect(stats.underPressure).toBeTrue();
  stats.reset();
  expect(stats.underPressure).toBeFalse();
});

import { MotionBlur } from "../src/motion_blur";
import { OrthographicCamera, PerspectiveCamera } from "three";

test("motion blur tracks camera moves, never a stale pose, zoom or new document", () => {
  const blur = new MotionBlur();
  for (const camera of [new OrthographicCamera(), new PerspectiveCamera()]) {
    expect(blur.prepare(camera, 1, "orbit")).toBeFalse();
    camera.position.x += 1;
    camera.updateMatrixWorld();
    expect(blur.prepare(camera, 1, "pan")).toBeTrue();
    expect(blur.prepare(camera, 1, "pan")).toBeFalse();
    camera.rotateY(.1);
    camera.updateMatrixWorld();
    expect(blur.prepare(camera, 1, "orbit")).toBeTrue();
    camera.rotateZ(.1);
    camera.updateMatrixWorld();
    expect(blur.prepare(camera, 1, "roll")).toBeTrue();
    camera.position.z += 1;
    camera.updateMatrixWorld();
    expect(blur.prepare(camera, 1, "zoom")).toBeFalse();
    camera.rotateY(.3);
    camera.updateMatrixWorld();
    expect(blur.prepare(camera, 2, "orbit")).toBeFalse();
    expect(blur.prepare(camera, 2)).toBeFalse();
  }
  blur.dispose();
});
