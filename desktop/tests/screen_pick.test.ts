import { test, expect } from "bun:test";
import * as THREE from "three";
import { nearbyVertices, nearbyEdges, pickFrame, segClosest2D, type PickFrame } from "../src/screen_pick";

test("the broad phase conservatively preserves ordering and hit distances across poses, near-plane cuts and resize", () => {
  const camera = new THREE.PerspectiveCamera(50, 2, 0.1, 500);
  const vertices = Array.from({length: 137}, (_, i) => new THREE.Vector3(
    Math.cos(i*1.5)*6, Math.sin(i*1.3)*4, Math.sin(i*0.3)*5,
  ));
  vertices.push(vertices[0]!.clone());
  const edgeSegments = vertices.map((a,i) => ({a, b:vertices[(i+1)%vertices.length]!}));
  // A kernel edge can project far outside the triangulated box.
  edgeSegments.push({a:new THREE.Vector3(0,15,3), b:new THREE.Vector3(2,15,3)});
  const body = {vertices, edgeSegments};
  const world = new THREE.Matrix4(), scratch = new THREE.Vector3();
  let frame: PickFrame | undefined;
  for (const z of [60, 5.05, 1, 0, -4]) {
    camera.position.z = z;
    camera.updateMatrixWorld();
    for (const w of [1400, 900]) {
      const h = w / 2;
      frame = pickFrame(frame, camera, w, h, scratch);
      for (const a of [0, 0.2, 1.3]) {
        world.makeRotationZ(a).setPosition(8*a, 0, -0.4);
        const screen = (v: THREE.Vector3) => {
          const p = v.clone().applyMatrix4(world).project(camera);
          return {x:(p.x*0.5+0.5)*w, y:(-p.y*0.5+0.5)*h, behind:p.z>1};
        };
        const projected = vertices.map(screen);
        const spans = edgeSegments.map(seg=>[screen(seg.a),screen(seg.b)] as const);
        for (const cursor of [screen(edgeSegments.at(-1)!.a), projected[0]!, projected[44]!, {x:0,y:h}, {x:w/2,y:h/2}]) {
          const {x, y} = cursor;
          const tol = 10;
          const wantV: number[] = [], wantE: [number,number][] = [];
          const gotV: number[] = [], gotE: [number,number][] = [];
          projected.forEach((q,i) => {
            if (!q.behind && Math.hypot(q.x-x,q.y-y)<tol) wantV.push(i);
          });
          spans.forEach(([p,q],i) => {
            if (p.behind && q.behind) return;
            const r = segClosest2D(cursor,p,q);
            if (r.d<tol) wantE.push([i,r.t]);
          });
          nearbyEdges(body,frame,world,x,y,tol,(i,r)=>gotE.push([i,r.t]));
          nearbyVertices(body,frame,world,x,y,tol,i=>gotV.push(i));
          expect(gotV).toEqual(wantV);
          expect(gotE).toEqual(wantE);
        }
      }
    }
  }
});

test("far-away motion projects only the eight corners of a large body", () => {
  let projections = 0;
  const scratch = new class extends THREE.Vector3 {
    override project(camera: THREE.Camera) { projections++; return super.project(camera); }
  }();
  const camera = new THREE.PerspectiveCamera(50, 2, .1, 1000);
  camera.position.z = 80;
  camera.updateMatrixWorld();
  const frame = pickFrame(undefined, camera, 1000, 500, scratch);
  const vertices = Array.from({length: 10000}, (_,i) => ({x: i%100/10, y:Math.floor(i/100)/10, z:0}));
  const body = {vertices, edgeSegments: vertices.map((a,i)=>({a,b:vertices[(i+1)%vertices.length]!}))};
  const fail = () => { throw Error("unexpected pick"); };
  nearbyVertices(body,frame,undefined,30,30,6,fail);
  nearbyEdges(body,frame,undefined,950,30,8,fail);
  expect(projections).toBe(8);
});
