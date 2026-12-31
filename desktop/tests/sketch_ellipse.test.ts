import { expect, test } from "bun:test";
import { Box3, Group, type Mesh, OrthographicCamera, Quaternion, Vector2, Vector3 } from "three";
import type { Entity, SketchView, Vec2 } from "../src/mygo";
import { SelectionFilters, sketchKinds } from "../src/selection_filters";
import { sampleEntity } from "../src/sketch";
import { sampleCenterpointArcSlot2D, samplePartialEllipse2D } from "../src/sketch3d";
import { directedSketchSpan, sampleSketchEllipse } from "../src/sketch_ellipse";
import { SketchIndex } from "../src/sketch_index";
import { Viewport } from "../src/viewport";

const base: Entity = { id: "rim", kind: "ellipse", pts: [{ x: 0, y: 0 }], rx: 10, ry: 4 };
const quarter = { ...base, startAngle: Math.PI / 2, cw: true };

function sketch(e: Entity): SketchView {
  return { id: "links", entities: [e] } as SketchView;
}

function pointAt(e: Entity, angle: number): Vec2 {
  const { x, y } = e.pts[0]!;
  const rx = e.rx! * Math.cos(angle), ry = e.ry! * Math.sin(angle);
  const cs = Math.cos(e.rotation ?? 0), sn = Math.sin(e.rotation ?? 0);
  return { x: x + rx * cs - ry * sn, y: y + rx * sn + ry * cs };
}

function gap(a: Vec2, b: Vec2): number {
  return Math.hypot(a.x - b.x, a.y - b.y);
}

test("a zero end omitted by Go still clips drawing, hover and marquee selection", () => {
  const sk = sketch(quarter);
  const view = Object.assign(Object.create(Viewport.prototype), {
    snap: { sketch: sk },
    sketchFilters: new SelectionFilters(sketchKinds),
    toWorld: (_s: SketchView, p: Vec2) => p,
    project: (p: Vec2) => ({ ...p, behind: false }),
  });
  const pts: Vec2[] = view.entityPoints(sk, quarter);
  const index = new SketchIndex(sk, sampleEntity);
  expect(pts).toEqual(index.polyline(quarter));
  expect(pts).toEqual(sampleEntity({ ...quarter, endAngle: 0 }));
  expect(gap(pts[0]!, { x: 0, y: 4 })).toBeLessThan(1e-12);
  expect(pts.at(-1)).toEqual({ x: 10, y: 0 });
  expect(view.collectBoxSelection(-0.01, -0.01, 10.01, 4.01, false)).toHaveLength(1);
  expect(view.collectBoxSelection(-10.01, -0.01, -9.99, 0.01, true)).toEqual([]);
  expect(view.collectBoxSelection(9.99, -0.01, 10.01, 0.01, true)).toHaveLength(1);
});

test("clockwise, major and wrapped projected ellipses follow their finite sweep", () => {
  const pi = Math.PI;
  const cases: [number, number | undefined, boolean, number][] = [
    [pi / 2, undefined, false, 1.5 * pi],
    [0, pi / 2, true, -1.5 * pi],
    [3 * pi / 4, -3 * pi / 4, false, pi / 2],
    [-3 * pi / 4, 3 * pi / 4, true, -pi / 2],
    [2.4, 7.3, false, 4.9],
    [-2.4, -7.3, true, -4.9],
  ];
  for (const [startAngle, endAngle, cw, sweep] of cases) {
    const e = { ...base, pts: [{ x: 9, y: -13 }], rotation: .67, startAngle, endAngle, cw };
    const pts = sampleEntity(e);
    expect(pts.length).toBeGreaterThan(2);
    let worst = 0;
    for (const [i, p] of pts.entries()) {
      worst = Math.max(worst, gap(p, pointAt(e, startAngle + sweep * i / (pts.length - 1))));
    }
    expect(worst).toBeLessThan(1e-11);
  }
});

// Exercise the actual Three.js contour mesh with no GPU or browser.
function shadedTriangles(e: Entity, regionTris?: number[]): number {
  const group = new Group();
  const view = Object.assign(Object.create(Viewport.prototype), {
    snap: { sketch: { id: "links" }, sketches: [] }, sketchGroup: group, resolution: new Vector2(800, 600),
    visibility: { sketches: true, shadedContours: true, hiddenIds: new Set() },
    selectedSketchIds: [], selectedItems: [], hoverSketchId: null, invalidate() {},
  });
  const plane = { origin: { x: 0, y: 0, z: 0 }, xdir: { x: 1, y: 0, z: 0 }, ydir: { x: 0, y: 1, z: 0 } };
  view.previewSketchMove({ ...sketch(e), plane, regionTris });
  const fill = group.children.find(o => o.type === "Mesh") as Mesh | undefined;
  return fill ? fill.geometry.getAttribute("position").count / 3 : 0;
}

test("fallback shading excludes open curves while preserving closed ellipses and kernel regions", () => {
  for (const arc of [quarter, { ...base, startAngle: -1.1e-6 }, { ...base, construction: true }]) {
    expect(shadedTriangles(arc)).toBe(0);
  }
  expect(shadedTriangles(quarter, [0, 0, 1, 0, 0, 1])).toBe(1);
  for (const loop of [base, { ...base, startAngle: 2, endAngle: 2 },
    { ...base, endAngle: 0.5e-6 }, { ...base, endAngle: 2 * Math.PI }]) {
    const ring = sampleEntity(loop);
    expect(ring).toHaveLength(49);
    expect(ring[0]).toEqual(ring.at(-1));
    expect(shadedTriangles(loop)).toBe(48);
  }
  for (const bad of [{ ...base, pts: [] }, { ...base, rx: 0 }, { ...base, startAngle: Infinity }]) {
    expect(sampleEntity(bad)).toEqual([]);
    expect(shadedTriangles(bad)).toBe(0);
  }
});

// Orthographic view of two opposite tapers with radii 10+kz and 17-kz,
// centre separation 12. The ellipse centre lies far outside the part.
test("both projected cone joints stay within the 1000 mm finite trim", () => {
  const k = 6.001e-9, h = 1000, minor = Math.sqrt(27 ** 2 - 12 ** 2) / 2;
  const w = (z: number) => (-7 + 2 * k * z) / 12;
  for (const sign of [-1, 1]) {
    const e: Entity = {
      ...base, pts: [{ x: 7 / (2 * k), y: 0 }], rx: 6 / k, ry: minor,
      startAngle: sign * Math.acos(w(0)), endAngle: sign * Math.acos(w(h)), cw: sign > 0,
    };
    const points = sampleSketchEllipse(e);
    expect(points).toEqual(sampleEntity(e));
    expect(Math.abs(points[0]!.x)).toBeLessThan(1e-6);
    expect(Math.abs(points.at(-1)!.x - h)).toBeLessThan(1e-6);
    for (const [i, p] of points.entries()) {
      if (i) expect(p.x).toBeGreaterThan(points[i - 1]!.x);
      const cosine = w(p.x);
      expect(p.y).toBeCloseTo(sign * minor * Math.sqrt(1 - cosine ** 2), 10);
    }
    expect(shadedTriangles(e)).toBe(0);
  }
});

test("fit to sketch uses the displayed span instead of its distant ellipse centre", () => {
  const k = 6.001e-9, h = 1000;
  const edge: Entity = {
    ...base, pts: [{ x: 7 / (2 * k), y: 0 }], rx: 6 / k, ry: Math.sqrt(27 ** 2 - 12 ** 2) / 2,
    startAngle: Math.acos(-7 / 12), endAngle: Math.acos((-7 + 2 * k * h) / 12), cw: true,
  };
  const source = { ...sketch(edge), plane: {
    origin: { x: 9, y: -13, z: 11 }, xdir: { x: 0, y: 0, z: 1 }, ydir: { x: 0, y: 1, z: 0 },
  } };
  const view = Object.assign(Object.create(Viewport.prototype), {
    snap: { sketch: source }, visibility: { dimensions: false },
    camera: new OrthographicCamera(), cameraAspect: () => 1, target: new Vector3(), quat: new Quaternion(),
    isAssemblyMode: () => false, pendingBounds: { bounds: new Box3() }, bodyCache: [], invalidate() {},
  });
  for (const scope of ["sketch", "all"]) {
    view.fit(scope, false);
    expect(Math.abs(view.target.z - 511)).toBeLessThan(1e-6);
    expect(view.target.x).toBe(9);
  }
  source.entities = [{ ...quarter, kind: "partial_ellipse" }];
  view.fit("sketch", false);
  expect(view.target.z).toBeCloseTo(16, 8);
  expect(view.target.y).toBeCloseTo(-11, 8);
  source.entities = [{ ...quarter, kind: "centerpoint_arc_slot", radius: 12, width: 4 }];
  view.fit("sketch", false);
  expect(view.target.z).toBeCloseTo(17, 8);
  expect(view.target.y).toBeCloseTo(-7, 8);
  source.entities = [{ ...base, rx: 20, ry: 250 }];
  view.fit("sketch", false);
  expect(view.target.z).toBeCloseTo(11, 8);
  expect(view.distance).toBeGreaterThan(250);
});

test("advanced curves honor zero end angles, legacy endpoints and degenerate slots", () => {
  const partial: Entity = { ...quarter, kind: "partial_ellipse" };
  expect(samplePartialEllipse2D(partial)).toEqual(samplePartialEllipse2D({ ...partial, endAngle: 0 }));
  expect(gap(sampleEntity(partial).at(-1)!, { x: 10, y: 0 })).toBeLessThan(1e-12);
  const legacy: Entity = { ...base, kind: "partial_ellipse", pts: [{ x: 0, y: 0 }, { x: 0, y: 4 }, { x: -10, y: 0 }] };
  const restored = sampleEntity(legacy);
  expect(gap(restored[0]!, legacy.pts[1]!)).toBeLessThan(1e-12);
  expect(gap(restored.at(-1)!, legacy.pts[2]!)).toBeLessThan(1e-12);
  const slot: Entity = { id: "slot", kind: "centerpoint_arc_slot", pts: base.pts, radius: 12, width: 4, startAngle: Math.PI / 2, cw: true };
  const loop = sampleCenterpointArcSlot2D(slot);
  expect(loop).toEqual(sampleEntity({ ...slot, endAngle: 0 }));
  expect(loop[0]).toEqual(loop.at(-1));
  expect(loop.some(p => gap(p, { x: 14, y: 0 }) < 1e-12)).toBe(true);
  for (const endAngle of [undefined, 5e-6, 2 * Math.PI - 5e-5, Infinity]) {
    expect(sampleEntity({ ...slot, startAngle: 0, endAngle, cw: false })).toEqual([]);
  }
  expect(Number.isFinite(directedSketchSpan(1e30, 0))).toBe(true);
  expect(directedSketchSpan(0, 0, true)).toBe(-2 * Math.PI);
  expect(directedSketchSpan(0, 0)).toBe(2 * Math.PI);
});
