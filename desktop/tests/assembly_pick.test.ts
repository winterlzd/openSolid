import { test, expect } from "bun:test";
import * as THREE from "three";
import { OtherFaces } from "../src/other_faces";
import { defaultStandardPlanesVisible } from "../src/doc";
import { AssemblyViewportLayer, type AssemblyPickResult } from "../src/viewport_assembly";
import { ASSEMBLY_SHADED_EDGE_LAYER, AssemblyBatches } from "../src/assembly_batches";
import { AssemblyProjection, projectedSize } from "../src/assembly_projection";
import { pickFrame, type PickFrame } from "../src/screen_pick";
import { expandDragFrame } from "../src/cad_transport";
import type { AssemblyView, BodyView, ComponentView, Snapshot } from "../src/mygo";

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

function model(components: ComponentView[], batches?: AssemblyBatches) {
  const w = 1000, h = 500;
  const camera = new THREE.OrthographicCamera(-20, 20, 10, -10, 0.01, 200);
  camera.position.z = 100;
  camera.updateMatrixWorld();
  const layer = new AssemblyViewportLayer(new THREE.Vector2(w,h),undefined,batches);
  const toNDC = (x: number, y: number) => new THREE.Vector2(x/w*2-1, 1-y/h*2);
  const ray = new THREE.Raycaster(), scratch = new THREE.Vector3();
  let frame: PickFrame | undefined;
  const pick = (x: number, y: number, filter: Parameters<typeof layer.pickComponent>[2] = "all", others?: AssemblyPickResult[]) => {
    frame = pickFrame(frame, camera, w, h, scratch);
    return layer.pickComponent(500+x*25, 250-y*25, filter, frame, 100, toNDC, ray, false, others);
  };
  const update = (components: ComponentView[], delta = false) =>
    layer.update({components} as AssemblyView, delta, "shadedEdges", "#fff", null);
  const group = (id: string) => layer.root.getObjectByName("comp:"+id)!;
  const mesh = (id: string) => group(id).children[0] as THREE.Mesh<THREE.BufferGeometry, THREE.MeshStandardMaterial>;
  layer.setVisible(true);
  update(components);
  return { layer, group, mesh, update, pick, camera };
}

test("standard planes do not tint populated assemblies or reappear on pose-only updates", () => {
  const planes = (components: ComponentView[], leaves: ComponentView[] = [], bodiesOmitted = false) =>
    defaultStandardPlanesVisible({ docType: "assembly", assembly: { components, leaves }, bodiesOmitted } as Snapshot);
  expect(planes([])).toBeTrue();
  expect(planes([part("c2", 0, [box()])])).toBeFalse();
  expect(planes([part("c2", 5, [])], [], true)).toBeFalse();
  expect(planes([], [part("c2/c3", 0, [])], true)).toBeFalse();
});

test("orthographic projections only group equal poses up to translation, excluding selected or clipped parts", () => {
  const original = box(20);
  const copies = Array.from({length:64}, (_,i)=>part("p"+i,i*4,i?[]:[original],i?"p0":undefined));
  const {layer,update} = model(copies,new AssemblyBatches(128,100_000,true));
  const groups=()=>Array.from(layer.projectionSources()?.values() ?? []);
  expect(groups().map(g=>g.count)).toEqual([64]);
  const group=groups()[0]!;
  expect(group.draws.length).toBeGreaterThan(1);
  expect(projectedSize(group,.02)).toBeGreaterThan(0);
  expect(projectedSize(group,.001)).toBe(0);
  layer.highlightComponents(["p5"]);
  expect(groups()[0]!.count).toBe(63);
  layer.highlightComponents([]);
  update(copies.map((c,i)=>i===0?{...c,pose:{...c.pose,rot:{x:0,y:0,z:1,w:0}}}:c));
  expect(groups()[0]!.count).toBe(48);
  layer.setStyle("shadedEdges","#fff",[new THREE.Plane(new THREE.Vector3(1,0,0),2)]);
  expect(groups()).toBeEmpty();
  layer.dispose();
  const normal=model(copies);
  expect(normal.layer.projectionSources()!.size).toBe(0);
  normal.layer.dispose();
});

test("detail views only submit visible copies and restore batch ownership even on an interrupted paint",()=>{
  const original=box(20);
  const copies=Array.from({length:64},(_,i)=>part("p"+i,i*4,i?[]:[original],i?"p0":undefined));
  const {layer,camera,mesh}=model(copies,new AssemblyBatches(128,100_000,true));
  const scene=new THREE.Scene();
  scene.add(layer.root);
  camera.position.x=12;
  camera.zoom=100;
  camera.updateProjectionMatrix();
  camera.updateMatrixWorld();
  const source=Array.from(layer.projectionSources()!.values())[0]!;
  const renderer={domElement:{width:1000,height:500}} as THREE.WebGLRenderer;
  const projection=new AssemblyProjection();
  const draw=(paint:()=>void)=>projection.draw(renderer,scene,camera,layer.projectionSources()!,paint);
  const originalGroups=()=>source.groups.filter(g=>g.visible);
  expect(originalGroups()).toHaveLength(0);
  expect(draw(()=>{
    expect(originalGroups()).toHaveLength(1);
    expect(mesh("p3").parent!.visible).toBeTrue();
    expect(source.draws.every(d=>!d.solid.visible)).toBeTrue();
  })).toBe(0);
  expect(projection.culled).toBe(63);
  expect(()=>draw(()=>{throw Error("interrupted");})).toThrow("interrupted");
  expect(originalGroups()).toHaveLength(0);
  expect(source.draws.every(d=>d.solid.visible)).toBeTrue();
  projection.dispose();
  layer.dispose();
});

test("dense batches cull spatial neighbours together without affecting component picks", () => {
  const original = box(14);
  const copies = Array.from({length:128}, (_,i) => part("p"+i, (i*17%128)*4, i ? [] : [original], i ? "p0" : undefined));
  const {layer,camera,pick,mesh} = model(copies);
  expect(layer.instancedCopies()).toBe(128);
  camera.zoom = 20;
  camera.updateProjectionMatrix();
  expect(layer.prepareFrame(camera, true)).toEqual({ deferredAssemblyEdges: true, culledAssemblyCopies: 96 });
  expect(camera.layers.isEnabled(ASSEMBLY_SHADED_EDGE_LAYER)).toBeFalse();
  expect(pick(0,0,"face")?.componentId).toBe("p0");
  const perspective = new THREE.PerspectiveCamera(40, 2, .1, 200);
  perspective.position.z = 8;
  perspective.updateMatrixWorld();
  expect(layer.prepareFrame(perspective).culledAssemblyCopies).toBe(96);
  layer.highlightComponents(["p0"]);
  expect(mesh("p0").parent!.children[1]!.layers.isEnabled(ASSEMBLY_SHADED_EDGE_LAYER)).toBeFalse();
  layer.highlightComponents([]);
  expect(mesh("p0").parent!.children[1]!.layers.isEnabled(ASSEMBLY_SHADED_EDGE_LAYER)).toBeTrue();
  camera.left = -30;
  camera.right = 540;
  camera.zoom = 1;
  camera.updateProjectionMatrix();
  expect(layer.prepareFrame(camera)).toEqual({ deferredAssemblyEdges: false, culledAssemblyCopies: 0 });
  expect(camera.layers.isEnabled(ASSEMBLY_SHADED_EDGE_LAYER)).toBeTrue();
  layer.setStyle("wire", "#fff", null);
  expect(mesh("p0").parent!.children[1]!.layers.isEnabled(ASSEMBLY_SHADED_EDGE_LAYER)).toBeFalse();
  layer.dispose();
});

test("rigid drag frames preserve page ownership, move picks and reject stale or unknown placements", () => {
  const source = part("src", -10, [box()]);
  const root = part("root", 0, []);
  const leaf = { ...part("root/a", 0, [], "src"), ownerId: root.id };
  const base = { docId: "asm", revision: 5, bodyRev: 3, assembly: { components: [root, source], leaves: [leaf] } } as Snapshot;
  const pose = part("a", 5, []).pose;
  const displayPose = part("a", 8, []).pose;
  const frame = { docId: "asm", bodyRev: 3, revision: 5, placements: [root, leaf].map(c => ({
    id: c.id, pose, displayPose, worldMat4: new THREE.Matrix4().makeTranslation(8,0,0).toArray(),
  })) };
  const next = expandDragFrame(base, frame)!;
  expect(next.bodiesOmitted).toBeTrue();
  expect(next.assembly!.components[1]).toBe(source);
  expect(next.assembly!.leaves![0]!.geometryOf).toBe("src");
  expect(next.assembly!.leaves![0]!.pose.pos.x).toBe(5);
  expect(leaf.pose.pos.x).toBe(0);
  const { layer, pick } = model([root, source, leaf]);
  layer.update(next.assembly!, true, "shadedEdges", "#fff", null);
  expect(pick(0,0)).toBeNull();
  expect(pick(8,0)?.componentId).toBe(leaf.id);
  layer.update(base.assembly!, false, "shadedEdges", "#fff", null);
  expect(pick(0,0)?.componentId).toBe(leaf.id);
  layer.dispose();
  for (const update of [{docId:"old"}, {bodyRev:2}, {revision:4}, {revision:6}, {snapshot:{...next, docId:"old"}}, {placements:[{...frame.placements[0]!, id:"gone"}]}]) {
    expect(expandDragFrame(base, {...frame, ...update})).toBeUndefined();
  }
  expect(expandDragFrame(base, {...frame, snapshot:next, placements:undefined})).toBe(next);
});

test("selected rigid child moves without rewriting stationary instance buffers", () => {
  const parts = Array.from({length: 70}, (_, i) => part(`p${i}`, i ? 10 + i * 3 : 0, i ? [] : [box()], i ? "p0" : undefined));
  const root = part("root", 0, []);
  parts[0]!.ownerId = root.id;
  const { layer, group, pick, update } = model([root, ...parts]);
  const pose = part("a", 6, []).pose;
  const placements = [root, parts[0]!].map(c => ({id:c.id, pose, displayPose:pose, worldMat4:new THREE.Matrix4().makeTranslation(6,0,0).toArray()}));
  const bounds = new THREE.Sphere();
  expect(layer.previewPlacements(placements, bounds)).toBeFalse();
  expect(group(root.id).position.x).toBe(0);
  layer.highlightComponents([root.id]);
  const batch = layer.root.getObjectByName("assembly-instances") as THREE.InstancedMesh;
  const version = batch.instanceMatrix.version;
  expect(pick(0,0)?.componentId).toBe("p0");
  expect(layer.previewPlacements(placements, bounds)).toBeTrue();
  expect(group(root.id).position.x).toBe(6);
  expect(bounds.distanceToPoint(new THREE.Vector3(7,1,1))).toBeLessThan(1e-9);
  expect(batch.instanceMatrix.version).toBe(version);
  expect(pick(0,0)).toBeNull();
  expect(pick(6,0)?.componentId).toBe("p0");
  expect(parts[0]!.pose.pos.x).toBe(0);
  update([root, ...parts]);
  expect(group(root.id).position.x).toBe(0);
  expect(pick(0,0)?.componentId).toBe("p0");
  layer.dispose();
});

test("visible leaves follow shared geometry loading and eviction within one revision", () => {
  const source = part("a", -4, []);
  const leaf = {...part("b/c", 0, [], "a"), ownerId:"b"};
  const { layer, update } = model([source, leaf]);
  expect(layer.visibleLeafCount()).toBe(0);
  source.bodies = [box()];
  update([source, leaf]);
  expect(layer.visibleLeafCount()).toBe(1);
  update([source, {...leaf, hidden:true}], true);
  expect(layer.visibleLeafCount()).toBe(0);
  update([source, leaf], true);
  expect(layer.visibleLeafCount()).toBe(1);
  source.bodies = [];
  update([source, leaf]);
  expect(layer.visibleLeafCount()).toBe(0);
  layer.dispose();
});

test("assembly instances share geometry but only batch matching opaque finishes", () => {
  const steel={id:"brushed_steel",family:"metal",metalness:0.92,roughness:0.36,color:"#aeb6bf",opacity:1} as NonNullable<BodyView["finish"]>;
  const plastic={...steel,id:"polycarbonate",family:"plastic",metalness:0,clearcoat:0.5,ior:0,color:"#285fa8"};
  const glass={...plastic,id:"clear_glass",family:"glass",transmission:0.92,ior:1.52,opacity:0.36,clearcoat:0};
  const src={...box(),finish:steel};
  const comps=Array.from({length:9},(_,i)=>({ ...part(`${i}`,3*i-12,i?[]:[src],i?"0":undefined),defaultColor:true,
    finish:i===8?glass:i>=4?plastic:undefined }));
  const {layer,mesh,update,pick}=model(comps);
  const batches=()=>layer.root.getObjectsByProperty("name","assembly-instances") as THREE.InstancedMesh<THREE.BufferGeometry,THREE.MeshStandardMaterial>[];
  expect(mesh("0").geometry).toBe(mesh("8").geometry);
  expect(batches().map(m=>[m.material.name,m.count])).toEqual([[steel.id,4],[plastic.id,4]]);
  expect(mesh("4").material.color.getHexString()).toBe("285fa8");
  expect((mesh("4").material as THREE.MeshPhysicalMaterial).ior).toBe(1.5);
  expect((mesh("8").material as THREE.MeshPhysicalMaterial).ior).toBe(1.52);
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

test("travel playback moves one occurrence without rewriting other instance buffers or poses", () => {
  const parts = Array.from({length:6}, (_,i) => part(`p${i}`, i*4-10, i ? [] : [box()], i ? "p0" : undefined));
  const {layer, mesh, pick, update} = model(parts);
  const bounds = new THREE.Sphere(new THREE.Vector3(), 12);
  const batch = layer.root.getObjectByName("assembly-instances") as THREE.InstancedMesh;
  layer.previewTranslation("p0", {x:13,y:3,z:2}, bounds);
  expect(batch.count).toBe(5);
  expect(pick(-10,0)).toBeNull();
  const version = batch.instanceMatrix.version;
  for (let i=0; i<60; i++) layer.previewTranslation("p0", {x:13+i/20,y:3,z:2}, bounds);
  expect(batch.instanceMatrix.version).toBe(version);
  expect(pick(16,3,"body")?.componentId).toBe("p0");
  expect(bounds.containsPoint(new THREE.Vector3(16.95,4,3))).toBe(true);
  expect(parts[0]!.pose.pos.x).toBe(-10);
  layer.highlightComponents(["p1"]);
  expect(batch.count).toBe(4);
  expect(mesh("p0").parent!.visible).toBe(true);
  expect(layer.endTranslation()).toBe(true);
  expect(batch.count).toBe(5);
  expect(pick(-10,0)?.componentId).toBe("p0");
  expect(pick(16,3)).toBeNull();
  layer.previewTranslation("p0", {x:-15,y:0,z:0}, bounds);
  update([part("p0", -12, []), ...parts.slice(1)], true);
  expect(layer.endTranslation()).toBe(false);
  expect(pick(-12,0)?.componentId).toBe("p0");
  expect(pick(-15,0)).toBeNull();
  layer.dispose();
});

test("travel preview hides interference and restores the selected pair and original display pose", () => {
  const parts = [part("a",0,[box()]), part("b",1,[],"a"), part("c",5,[],"a")];
  parts[0]!.displayPose = {...parts[0]!.pose, pos:{x:-1,y:0,z:0}};
  const {layer, group, mesh} = model(parts);
  const pairs = [{compA:"a",compB:"b",volume:1,body:box()}];
  layer.update({components:parts,interference:{pairs}} as AssemblyView, true, "shadedEdges", "#fff", null);
  layer.highlightInterferencePair(0);
  const overlay = layer.root.children.find(g => g.children.some(ch => ch.renderOrder === 5))!;
  const highlight = (overlay.children[0] as THREE.Mesh<THREE.BufferGeometry,THREE.MeshStandardMaterial>).material;
  expect(highlight.opacity).toBe(0.96);
  expect(mesh("c").material.opacity).toBe(0.2);
  layer.previewTranslation("a", {x:10,y:0,z:0}, new THREE.Sphere());
  expect(group("a").position.x).toBe(10);
  expect(overlay.visible).toBe(false);
  expect(mesh("c").material.opacity).toBe(1);
  layer.endTranslation();
  expect(group("a").position.x).toBe(-1);
  expect(overlay.visible).toBe(true);
  expect(highlight.opacity).toBe(0.96);
  expect(mesh("c").material.opacity).toBe(0.2);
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

test("large assembly picks preserve snap margins, occlusion, ties and changing placements", () => {
  const source = part("source", 0, [box()]);
  const behind = part("behind", 0, [], "source");
  behind.pose.pos.z = -5;
  const twin = part("twin", 0, [], "source");
  const near = [source, behind, twin];
  const far = Array.from({length: 1021}, (_, i) => part(`far${i}`, (i%2 ? -1 : 1)*(100+i), [], "source"));
  const direct = model(near);
  const indexed = model([...near, ...far]);
  function compare() {
    for (const filter of ["all", "vertex", "edge", "face", "body"] as const) {
      for (const [x,y] of [[1.39,1],[1.4,0],[0.1,-0.33],[1,1],[0,0],[5,0],[-8,0]] as const) {
        expect(indexed.pick(x,y,filter)).toEqual(direct.pick(x,y,filter));
        const a: AssemblyPickResult[] = [], b: AssemblyPickResult[] = [];
        indexed.pick(x,y,filter,a);
        direct.pick(x,y,filter,b);
        expect(a).toEqual(b);
      }
    }
  }
  // Each test uses its own layer so this also checks shared batched geometry.
  compare();
  expect(indexed.pick(1.39,1,"vertex")?.componentId).toBe("source");
  expect(indexed.pick(1.4,0,"edge")?.componentId).toBe("source");
  let farTests = 0;
  for (const comp of far) indexed.mesh(comp.id).raycast = () => { farTests++; };
  indexed.pick(0,0,"face");
  expect(farTests).toBeLessThan(20);
  for (const view of [direct, indexed]) {
    view.layer.previewTranslation("source", {x:5,y:0,z:1}, new THREE.Sphere());
  }
  compare();
  expect(indexed.pick(5,0,"face")?.componentId).toBe("source");
  for (const view of [direct, indexed]) view.layer.endTranslation();
  compare();
  const exploded = {...twin, displayPose: {...twin.pose, pos:{x:-8,y:0,z:1}}};
  const moved = [{...source, hidden:true}, {...behind, suppressed:true}, exploded];
  direct.update(moved,true);
  indexed.update([...moved,...far],true);
  compare();
  expect(indexed.pick(-8,0,"body")?.componentId).toBe("twin");
  for (const view of [direct, indexed]) {
    view.camera.zoom = 0.625;
    view.camera.updateProjectionMatrix();
    view.layer.setStyle("shadedEdges", "#fff", [new THREE.Plane(new THREE.Vector3(0,0,-1),1)]);
  }
  compare();
  expect(indexed.pick(-5,0,"face")?.point.z).toBeCloseTo(0);
  const replaced = [part("source",-2,[box(1,8)]), {...behind, suppressed:true}, {...exploded, hidden:true}];
  direct.update(replaced);
  indexed.update([...replaced,...far]);
  expect(indexed.pick(1.2,0,"face")?.componentId).toBe("source");
  compare();
  direct.layer.dispose();
  indexed.layer.dispose();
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

test("timeline stages the last pose once per frame and discards pending motion on cancel", () => {
  const components=[part("out",0,[box()]),part("base",-8,[box()])];
  const {layer,mesh,pick}=model(components);
  const poses=[0,60,10,5].map(x=>part("out",x,[]).pose);
  const preview={tracks:[{id:"out",poses}],result:{times:[0,.1,.2,.3],series:[]}} as import("../src/mygo").MotionPreview;
  const bounds=new THREE.Sphere();
  const group=mesh("out").parent!;
  let updates=0;
  const update=group.updateMatrixWorld.bind(group);
  group.updateMatrixWorld=(force?:boolean)=>{updates++;update(force)};
  layer.stageStudy(preview,0);
  updates=0;
  for(let i=0;i<24;i++)layer.stageStudy(preview,1+i%3);
  expect(group.position.x).toBe(0);
  expect(updates).toBe(0);
  layer.flushStudy(bounds);
  expect(group.position.x).toBe(5);
  expect(updates).toBe(1);
  expect(bounds.radius).toBeLessThan(3);
  layer.flushStudy(bounds);
  expect(updates).toBe(1);
  expect(pick(5,0)?.componentId).toBe("out");
  expect(()=>layer.stageStudy(preview,4)).toThrow();
  layer.stageStudy(preview,1);
  layer.endStudy({components,mates:[]} as unknown as AssemblyView);
  layer.flushStudy(bounds);
  expect(group.position.x).toBe(0);
  expect(bounds.radius).toBeLessThan(3);
  expect(pick(0,0)?.componentId).toBe("out");
  layer.dispose();
});
