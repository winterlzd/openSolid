import { test, expect } from "bun:test";
import * as THREE from "three";
import { OtherFaces } from "../src/other_faces";
import { AssemblyViewportLayer, type AssemblyPickResult } from "../src/viewport_assembly";
import { pickFrame, type PickFrame } from "../src/screen_pick";
import type { AssemblyView, BodyView, ComponentView } from "../src/mygo";

function box(n = 1, width = 2): BodyView {
  const g = new THREE.BoxGeometry(width, 2, 2, n, n, n).toNonIndexed();
  return {
    id: "body", positions: Array.from(g.getAttribute("position").array),
    normals: Array.from(g.getAttribute("normal").array), edges: [],
    area: 8 + 8*width, volume: width*4, triangles: g.getAttribute("position").count / 3,
  };
}

function part(id: string, x: number, bodies: BodyView[], geometryOf?: string) {
  const pose = { pos:{x, y:0, z:0}, rot:{x:0, y:0, z:0, w:1} };
  return { id, name: id, pose, bodies, geometryOf, color: geometryOf ? "#00ff00" : "#0000ff" } as ComponentView;
}

function model(components: ComponentView[]) {
  const w = 1000, h = 500;
  const camera = new THREE.OrthographicCamera(-20, 20, 10, -10, 0.01, 200);
  camera.position.z = 100;
  camera.updateMatrixWorld();
  const layer = new AssemblyViewportLayer(new THREE.Vector2(w,h));
  const toNDC = (x: number, y: number) => new THREE.Vector2(x/w*2-1, 1-y/h*2);
  const ray = new THREE.Raycaster(), scratch = new THREE.Vector3();
  let frame: PickFrame | undefined;
  const pick = (x: number, y: number, filter: Parameters<typeof layer.pickComponent>[2] = "all", others?: AssemblyPickResult[]) => {
    frame = pickFrame(frame, camera, w, h, scratch);
    return layer.pickComponent(500+x*25, 250-y*25, filter, frame, 100, toNDC, ray, false, others);
  };
  const update = (components: ComponentView[], delta = false) =>
    layer.update({components} as AssemblyView, delta, "shadedEdges", "#fff", null);
  const mesh = (id: string) => layer.root.getObjectByName("comp:"+id)!.children[0] as THREE.Mesh<THREE.BufferGeometry, THREE.MeshStandardMaterial>;
  layer.setVisible(true);
  update(components);
  return { layer, mesh, update, pick, camera };
}

test("assembly instances share geometry but only batch matching opaque finishes", () => {
  const steel={id:"brushed_steel",family:"metal",metalness:0.92,roughness:0.36,color:"#aeb6bf",opacity:1} as NonNullable<BodyView["finish"]>;
  const plastic={...steel,id:"polycarbonate",family:"plastic",metalness:0,clearcoat:0.5,color:"#285fa8"};
  const glass={...plastic,id:"clear_glass",family:"glass",transmission:0.92,ior:1.52,opacity:0.36,clearcoat:0};
  const src={...box(),finish:steel};
  const comps=Array.from({length:9},(_,i)=>({ ...part(`${i}`,3*i-12,i?[]:[src],i?"0":undefined),defaultColor:true,
    finish:i===8?glass:i>=4?plastic:undefined }));
  const {layer,mesh,update,pick}=model(comps);
  const batches=()=>layer.root.getObjectsByProperty("name","assembly-instances") as THREE.InstancedMesh<THREE.BufferGeometry,THREE.MeshStandardMaterial>[];
  expect(mesh("0").geometry).toBe(mesh("8").geometry);
  expect(batches().map(m=>[m.material.name,m.count])).toEqual([[steel.id,4],[plastic.id,4]]);
  expect(mesh("4").material.color.getHexString()).toBe("285fa8");
  expect(mesh("8").material.transparent).toBe(true);
  expect(pick(12,0)?.componentId).toBe("8");
  layer.setStyle("hidden","#fff",null);
  expect(batches()).toHaveLength(0);
  expect((mesh("8").material as THREE.MeshPhysicalMaterial).transmission).toBe(0);
  expect(mesh("8").material.depthWrite).toBe(true);
  update(comps.map(c=>({...c,bodies:[],finish:undefined})),true);
  expect(batches().map(m=>[m.material.name,m.count])).toEqual([[steel.id,9]]);
  expect(mesh("8").material.metalness).toBeCloseTo(0.92);
  expect(mesh("8").material).not.toBeInstanceOf(THREE.MeshPhysicalMaterial);
  layer.dispose();
});

test("off-axis ortho picks keep distinct component and mate coordinates after a pose-only update", () => {
  const a = part("a",0,[box()]), b = part("b",15,[],"a");
  // A reference may precede its owner, e.g. a rigid leaf.
  const { layer, mesh, pick, update, camera } = model([b,a]);
  expect(mesh("a").geometry).toBe(mesh("b").geometry);
  expect(mesh("a").material).not.toBe(mesh("b").material);
  expect(mesh("a").material.color.getHex()).not.toEqual(mesh("b").material.color.getHex());
  expect(pick(0, 0)?.componentId).toBe("a");
  expect(pick(15, 0)?.componentId).toBe("b");
  expect(pick(16, 1, "vertex")?.localPoint).toEqual({x:1, y:1, z:1});
  expect(pick(16, 0, "edge")?.point.x).toBeCloseTo(16);
  const original = mesh("b");
  const rotate = { pos: {x:-15,y:0,z:0}, rot:{x:0,y:0,z:Math.SQRT1_2,w:Math.SQRT1_2} };
  update([{...a, bodies:[], hidden:true}, {...b, displayPose:rotate}], true);
  expect(mesh("b")).toBe(original);
  expect(pick(0, 0)).toBeNull();
  expect(pick(16, 1, "vertex")).toBeNull();
  expect(pick(-16, 1, "vertex")?.localPoint).toEqual({x:1,y:1,z:1});
  expect(pick(-16, 0, "edge")?.componentId).toBe("b");
  expect(pick(-15, 0, "body")?.componentId).toBe("b");
  camera.zoom = 0.5;
  camera.updateProjectionMatrix();
  expect(pick(-16, 1, "vertex")).toBeNull();
  expect(pick(-8, 0.5, "vertex")?.componentId).toBe("b");
  layer.dispose();
});

test("clip planes remove the front face, vertex and edge from selection and occlusion", () => {
  const { layer, pick } = model([part("box",0,[box()])]);
  for (const style of ["shadedEdges", "wire"] as const) {
    layer.setStyle(style, "#fff", [new THREE.Plane(new THREE.Vector3(0,0,-1),0)]);
    expect(pick(1, 1, "vertex")?.point.z).toBeCloseTo(-1);
    expect(pick(1, 0, "edge")?.point.z).toBeCloseTo(-1);
    if (style !== "wire") expect(pick(0, 0, "face")?.point.z).toBeCloseTo(-1);
  }
  layer.setStyle("shadedEdges", "#fff", null);
  expect(pick(0, 0, "face")?.point.z).toBeCloseTo(1);
  layer.dispose();
});

test("shared buffers keep the BVH until the last instance leaves and rebuild on a new full snapshot", () => {
  const a = part("a",0,[box(14)]), b = part("b",6,[],"a");
  const { layer, mesh, update, pick } = model([a,b]);
  const geometry = mesh("a").geometry;
  const bvh = geometry.boundsTree;
  expect(bvh).toBeDefined();
  expect(mesh("b").geometry.boundsTree).toBe(bvh);
  let releases = 0;
  geometry.addEventListener("dispose", () => releases++);
  update([a,b]);
  expect(mesh("a").geometry).toBe(geometry);
  update([part("b",6,[])], true);
  expect(releases).toBe(0);
  expect(mesh("b").geometry.boundsTree).toBe(bvh);
  expect(pick(6, 0, "face")?.componentId).toBe("b");
  update([part("b",6,[box(1,6)])]);
  expect(releases).toBe(1);
  expect(geometry.boundsTree).toBeUndefined();
  expect(pick(9, 1, "vertex")?.localPoint.x).toBe(3);
  layer.dispose();
  expect(releases).toBe(1);
});

test("full replacements resolve the referenced owner before reusing instance geometry", () => {
  const a = part("a",0,[box()]), b = part("b",10,[],"a");
  const { layer, mesh, update, pick } = model([a,b]);
  const old = mesh("b").geometry;
  const bounds = new THREE.Box3();
  expect(layer.computeWorldBounds(bounds)).toBe(true);
  expect(bounds.max.x).toBe(11);
  update([b,part("a",0,[box(1,6)])]);
  expect(mesh("b").geometry).not.toBe(old);
  expect(mesh("b").geometry).toBe(mesh("a").geometry);
  expect(pick(13,1,"vertex")?.localPoint.x).toBe(3);
  layer.computeWorldBounds(bounds.makeEmpty());
  expect(bounds.max.x).toBe(13);
  update([b]);
  expect(layer.computeWorldBounds(bounds.makeEmpty())).toBe(false);
  expect(pick(10,0,"face")).toBeNull();
  layer.dispose();
});

test("Select Other masks one occurrence and preserves depth order, face IDs and shared BVH", () => {
  for (const n of [1,14]) {
    const a = part("a",0,[box(n)]), b = part("b",0,[],"a");
    b.pose.pos.z = 5;
    const { layer, mesh, pick } = model([a,b]);
    const original = mesh("a").geometry, tree = original.boundsTree;
    const mask = new OtherFaces();
    const stack = () => {
      const hits: AssemblyPickResult[] = [];
      pick(0.124,-0.313,"face",hits);
      return hits.map(h => [h.componentId,h.faceId,h.point.z] as const);
    };
    const all = stack();
    expect(all.map(x => x[2])).toEqual([6,4,1,-1]);
    expect(all[1]![1]).not.toBe(all[0]![1]);
    const target = layer.faceTarget("b","body")!;
    expect(mask.hide(target, -100)).toBe(false);
    expect(mask.hide(target, all[0]![1]!)).toBe(true);
    expect(mask.hide(target, all[0]![1]!)).toBe(false);
    const temp = mesh("b").geometry;
    expect(temp).not.toBe(original);
    expect(mesh("a").geometry).toBe(original);
    expect(stack()).toEqual(all.slice(1));
    expect(mask.hide(target, all[1]![1]!)).toBe(true);
    expect(mesh("b").geometry).toBe(temp);
    expect(stack()).toEqual(all.slice(2));
    let disposals = 0;
    temp.addEventListener("dispose", () => disposals++);
    mask.restore();
    mask.restore();
    expect(disposals).toBe(1);
    expect(mesh("b").geometry).toBe(original);
    expect(original.boundsTree).toBe(tree);
    expect(stack()).toEqual(all);
    layer.dispose();
  }
});

test("batched instances remain independently selectable through masking, pose changes and owner deletion", () => {
  const a = part("a",-10,[box(14)]);
  const copies = [a,...Array.from({length:5},(_,i) => part("b"+i,i*4-6,[],"a"))];
  copies[5]!.ownerId = "branch";
  const {layer,mesh,update,pick} = model(copies);
  const batch = () => layer.root.getObjectByName("assembly-instances") as THREE.InstancedMesh|undefined;
  const original = batch()!;
  const solid = mesh("a").geometry;
  expect(original.count).toBe(6);
  expect(layer.instancedCopies()).toBe(6);
  expect(layer.visibleLeafCount()).toBe(1);
  const m = new THREE.Matrix4();
  const color = new THREE.Color();
  for (const [i,source] of copies.entries()) {
    original.getMatrixAt(i,m);
    original.getColorAt(i,color);
    expect(m.elements[12]).toBe(source.pose.pos.x);
    expect(color.getHex()).toBe(mesh(source.id).material.color.getHex());
    expect(pick(source.pose.pos.x,0,"face")?.componentId).toBe(source.id);
    expect(pick(source.pose.pos.x+1,0,"edge")?.componentId).toBe(source.id);
    expect(pick(source.pose.pos.x+1,1,"vertex")?.componentId).toBe(source.id);
  }

  layer.highlightComponents(["branch"]);
  expect(batch()).toBe(original);
  expect(original.count).toBe(5);
  expect(mesh("b4").parent?.visible).toBe(true);
  const hiddenFace = pick(-10,0,"face")!;
  const masks = new OtherFaces();
  expect(masks.hide(layer.faceTarget("a","body")!,hiddenFace.faceId!)).toBe(true);
  layer.refreshBatches();
  expect(layer.instancedCopies()).toBe(4);
  expect(mesh("a").parent?.visible).toBe(true);
  expect(pick(-10,0,"face")?.point.z).toBeCloseTo(-1);
  expect(pick(-6,0,"face")?.point.z).toBeCloseTo(1);
  masks.restore();
  layer.refreshBatches();
  expect(layer.instancedCopies()).toBe(5);
  layer.highlightComponents([]);
  expect(layer.instancedCopies()).toBe(6);

  const withoutOwner = copies.slice(1);
  withoutOwner[0] = {...withoutOwner[0]!, displayPose: {...a.pose,pos:{x:-15,y:1,z:1}}};
  update(withoutOwner,true);
  expect(batch()).toBe(original);
  expect(original.count).toBe(5);
  original.getMatrixAt(0,m);
  expect(m.elements.slice(12,15)).toEqual([-15,1,1]);
  expect(pick(-15,1,"face")?.componentId).toBe("b0");
  expect(pick(-6,0,"face")).toBeNull();
  expect(solid.boundsTree).toBeDefined();
  let disposed = 0;
  original.addEventListener("dispose", () => disposed++);
  layer.setStyle("hidden","#ffaa00",null);
  expect(batch()).toBeUndefined();
  expect(disposed).toBe(1);
  expect(solid.boundsTree).toBeDefined();
  layer.setStyle("shaded","#ffaa00",null);
  expect(batch()?.count).toBe(5);
  update(withoutOwner.slice(0,3),true);
  expect(batch()).toBeUndefined();
  expect(layer.instancedCopies()).toBe(0);
  expect(pick(-15,1,"face")?.componentId).toBe("b0");
  layer.dispose();
  expect(solid.boundsTree).toBeUndefined();
});
