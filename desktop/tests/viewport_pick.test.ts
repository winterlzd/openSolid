import { SelectionFilters, modelKinds, sketchKinds } from "../src/selection_filters";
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
    modelFilters: new SelectionFilters(modelKinds), selectionFilter: "all",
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

test("viewport resize updates projection and picking without regenerating silhouettes", () => {
  const { view, state, camera } = scene(20000);
  const parent = { clientWidth: 2400, clientHeight: 800 };
  let redraws = 0, overlayUpdates = 0;
  Object.assign(state, {
    canvas: { parentElement: parent }, probeBuffer: undefined, resolution: new THREE.Vector2(),
    invalidate: () => redraws++, snap: { sketch: {} },
    host: { onSketchCameraChange: () => overlayUpdates++ },
  });
  expect(view.pickAt(800, 400, "vertex")?.id).toBe("part:v10100");
  state.silhouetteDirty = false;
  overlayUpdates = 0;
  const eye = camera.position.clone();
  state.resize();
  expect(camera.aspect).toBe(3);
  expect(camera.position.equals(eye)).toBeTrue();
  expect(view.pickAt(1200, 400, "vertex")?.id).toBe("part:v10100");
  expect(state.silhouetteDirty).toBeFalse();

  state.resize();
  expect(redraws).toBe(1);
  expect(overlayUpdates).toBe(1);

  parent.clientWidth = 1800;
  parent.clientHeight = 600;
  state.resize();
  expect(camera.aspect).toBe(3);
  expect(overlayUpdates).toBe(2);
  expect(view.pickAt(900, 300, "vertex")?.id).toBe("part:v10100");
  expect(state.silhouetteDirty).toBeFalse();
  state.target.x += 1;
  state.updateCamera();
  expect(state.silhouetteDirty).toBeTrue();
});

test("parallel zoom holds the pointer anchor through rotations, resize and deep close-ups", () => {
  const { state, view } = scene(0);
  state.camera = new THREE.OrthographicCamera();
  state.depthBounds = new THREE.Sphere(new THREE.Vector3(50, 100, -100), 2000);
  state.invalidate = () => {};
  // No raycaster or mesh is needed to anchor an orthographic zoom.
  for (const width of [1600,900]) {
    state.cssW = width;
    state.distance = 200;
    state.target.set(5, -10, 9);
    state.quat.setFromEuler(new THREE.Euler(0.1,0.3,0.4));
    const at = (depth:number) => new THREE.Vector3(12,13,depth).applyQuaternion(state.quat).add(state.target);
    const a = at(-1600), b = at(1600);
    const before = view.project(a);
    for (const factor of [0.01, 2, 35, 0.75]) {
      state.zoomToCursor(before.x,before.y,factor);
      for (const point of [a,b]) {
        const p = view.project(point);
        expect(p.x).toBeCloseTo(before.x,6);
        expect(p.y).toBeCloseTo(before.y,6);
        expect(Math.abs(p.ndcZ)).toBeLessThan(1);
      }
    }
    view.panByPixels(16, -20);
    expect(view.project(a).x).toBeCloseTo(before.x+16,6);
    expect(view.project(a).y).toBeCloseTo(before.y-20,6);
  }
});

test("Select Other orders logical faces by depth and drops only hidden/clipped geometry", () => {
  const {view,state} = scene(0);
  state.raycaster = new THREE.Raycaster();
  state.camera = new THREE.OrthographicCamera();
  state.depthBounds = new THREE.Sphere(new THREE.Vector3(), 10);
  state.style = "shadedEdges";
  state.bodyCache = [0,10].map((z,i) => {
    const mesh = new THREE.Mesh(new THREE.BoxGeometry(10,10,6).toNonIndexed(),new THREE.MeshBasicMaterial({side: THREE.DoubleSide}));
    mesh.position.z = z;
    mesh.updateMatrixWorld();
    return { id:"body"+i, mesh, triToFace: Int32Array.from({length:12}, (_,i)=> Math.floor(i/2)),
      faceGroups:Array.from({length:6}, (_,i)=>({faceId:i,topoId:"face"+i,normal:new THREE.Vector3(0,0,1)})), edgeSegments:[], vertices:[] };
  });
  const results = () => view.pickOthers(800,400,"face").map(hit=>[hit.bodyId, Math.round(hit.point.z)]);
  expect(results()).toEqual([["body1",13],["body1",7],["body0",3],["body0",-3]]);
  state.sectionCfg = {enabled:true};
  state.sectionClipPlane = new THREE.Plane(new THREE.Vector3(0,0,-1), 8);
  expect(results()).toEqual([["body1",7],["body0",3],["body0",-3]]);
  state.visibility.hiddenIds.add("body0");
  expect(results()).toEqual([["body1",7]]);
});

test("parallel projection keeps the visible rim in front of a coincident sketch reference on resize", () => {
  const {view,state,body} = scene(0);
  const mesh = new THREE.Mesh(new THREE.BoxGeometry(80,60,18),new THREE.MeshBasicMaterial({side:THREE.DoubleSide}));
  mesh.position.z = 9;
  mesh.updateMatrixWorld();
  state.bodies = new THREE.Group();
  state.bodies.add(mesh);
  state.raycaster = new THREE.Raycaster();
  state.camera = new THREE.OrthographicCamera();
  state.depthBounds = new THREE.Sphere(new THREE.Vector3(0,0,9),52);
  state.target.z = 9;
  state.distance = 38.4 / Math.tan(Math.PI / 10);
  state.style = "shadedEdges";
  state.sketchPlane = new THREE.Plane(new THREE.Vector3(0,0,1),-18);
  state.sketchFilters = new SelectionFilters(sketchKinds);
  const rim = (z:number) => ({a:{x:-40,y:-30,z}, b:{x:-40,y:30,z},topoId:`rim${z}`});
  body.edgeSegments = [rim(18),rim(0)];
  body.vertices = body.edgeSegments.map(edge => edge.a);
  Object.assign(body,{mesh,projectionEdges:body.edgeSegments});
  state.cssW = 1108;
  for (const height of [730,760,788,804]) {
    state.cssH = height;
    state.quat.identity();
    const front = view.project(new THREE.Vector3(-40,-8,18));
    expect(view.pickSketchModel(front.x,front.y,false)?.id).toBe("rim18");
    state.quat.set(0,1,0,0);
    for (const y of [-8,-30]) {
      const p = view.project(new THREE.Vector3(-40,y,0));
      expect(view.pickSketchModel(p.x,p.y,false)).toBeNull();
      expect(view.pickProjectionSource(p.x,p.y)?.edgeRef?.topoId).toBe("rim0");
    }
  }
});

test("filters apply in priority order, pause without clearing and yield to explicit command picks", () => {
  const { view, state } = scene(20000);
  const filters = view.modelFilters;
  expect(filters.active).toBeFalse();
  filters.toggle("sketchPoint");
  expect(filters.active).toBeFalse();
  filters.toggle("edge");
  expect(view.pickAt(800,400)?.kind).toBe("edge");
  expect(view.pickAt(800,400,"vertex")?.kind).toBe("vertex");
  filters.toggle("vertex");
  expect(filters.chosen).toEqual(["vertex","edge"]);
  expect(view.pickAt(800,400)?.kind).toBe("vertex");
  filters.toggleEnabled();
  expect(filters.active).toBeFalse();
  expect(filters.allows("face")).toBeTrue();
  filters.toggleEnabled();
  expect(filters.has("vertex")).toBeTrue();
  filters.toggle("edge");
  state.selectionFilter = "edge";
  expect(view.pickAt(800,400)?.kind).toBe("edge");
  filters.clear();
  expect(filters.size).toBe(0);
  filters.selectAll();
  expect(filters.chosen).toEqual([...modelKinds]);
  const sketch = new SelectionFilters(sketchKinds);
  expect(sketch.active).toBeFalse();
});

test("sketch picking checks entire model edges and exposes only coplanar arc centers", () => {
  const {view,state,body} = scene(0);
  state.sketchPlane = new THREE.Plane(new THREE.Vector3(0,0,1),0);
  state.sketchFilters = new SelectionFilters(sketchKinds);
  const point = (x: number, y: number, z = 0) => ({ x,y,z });
  const arc = {
    topoId:"rim", curveKind:"arc", a:point(45,0), b:point(35,10),
    pts:[point(45,0),point(42,7),point(35,10)], center:point(35,0), normal:point(0,0,-1), radius:10,
  };
  const crossing = { topoId:"crossing", a:point(-20,0,-5), b:point(-10,0,5) };
  const offset = { topoId:"offset", a:point(5,15,5), b:point(20,15,5) };
  const bent = { topoId:"bent", a:point(55,0), b:point(75,0), pts:[point(55,0),point(65,0),point(70,0,2),point(75,0)] };
  Object.assign(body, {
    projectionEdges: [arc,crossing,offset,bent],
    vertices:[arc.a,arc.b,crossing.a,crossing.b,offset.a,offset.b,bent.a,bent.b],
    edgeSegments: [arc,crossing,offset,bent].flatMap(edge => {
      const points = "pts" in edge ? edge.pts : [edge.a,edge.b];
      return points.slice(1).map((b,i) => ({a:points[i]!,b,topoId:edge.topoId,edgeGroup:edge}));
    }),
  });
  const at = (p: ReturnType<typeof point>) => {
    const {x,y} = view.project(new THREE.Vector3().copy(p));
    return [x,y] as const;
  };
  for (const p of [point(-15,0),offset.a,point(60,0)]) {
    expect(view.pickSketchModel(...at(p),false)).toBeNull();
    expect(view.pickProjectionSource(...at(p))).not.toBeNull();
  }
  expect(view.pickSketchModel(...at(arc.a),false)).toMatchObject({kind:"vertex",edgeRef:{topoId:"rim",endpoint:"start"}});
  expect(view.pickSketchModel(...at(arc.center),false)).toBeNull();
  const rim = at(arc.pts[1]!);
  expect(view.pickSketchModel(...rim,false)).toMatchObject({kind:"edge",id:"rim",curveCenter:arc.center});

  state.activePointer = null;
  state.sketchModelCenterMarker = new THREE.Points(new THREE.BufferGeometry());
  state.invalidate = () => {};
  state.showHover = () => {};
  view.updateSketchModelHover(...rim);
  expect(state.sketchModelCenterMarker.visible).toBeTrue();
  expect(view.pickSketchModel(...at(arc.center),false)).toMatchObject({kind:"vertex",id:"rim:center",point:arc.center});
  state.clearSketchModelCenter();
  expect(view.pickSketchModel(...at(arc.center),false)).toBeNull();
  state.sketchFilters.toggle("sketchPoint");
  expect(view.pickSketchModel(...rim,false)).toBeNull();
  expect(view.pickSketchModel(...rim,false,"reference")?.id).toBe("rim");
  expect(view.pickProjectionSource(...rim)?.id).toBe("rim");
});
