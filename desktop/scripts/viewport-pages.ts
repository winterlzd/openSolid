// Browser regression for the real request scheduler. Only the bridge and
// estimated sizes are simulated, so an eviction doesn't require a large CAD file.
import { DeferredBounds, ViewportPages } from "../src/viewport_pages";
import type { BodyView, ComponentView, Snapshot, ViewportPolicy, ViewportRequest } from "../src/mygo";

const frame = () => new Promise(requestAnimationFrame);
const MiB = 1048576;
const policy: ViewportPolicy = { lightweight:true, memoryMiB:64, gpuMiB:32 };
const check = (ok:unknown, message:string) => { if (!ok) throw Error(message); };
function stub(id:string,index:number,memory=40,gpu=10): BodyView {
  return {id,index,positions:[],normals:[],edges:[],area:6,volume:1,triangles:1,
    deferred:{index,memoryBytes:memory*MiB,gpuBytes:gpu*MiB,min:{x:0,y:0,z:0},max:{x:1,y:1,z:1}}} as BodyView;
}
function assembly(docId:string) {
  const component = (id:string, x:number, hidden:boolean, geometryOf?:string) => ({
    id,hidden,geometryOf,worldMat4:[1,0,0,0, 0,1,0,0, 0,0,1,0, x,0,0,1],
    bodies:geometryOf ? [] : [stub(id,0)],
  } as ComponentView);
  return {docId,bodyRev:2,bodies:[],assembly:{components:[component("a",0,true),component("copy",10,false,"a"),
    component("b",20,false),component("hidden",30,true)]}} as Snapshot;
}
function pose(s:Snapshot,x:number) {
  const p=structuredClone(s);
  p.bodiesOmitted=true;
  for (const c of p.assembly!.components) { c.bodies=[]; delete c.geometryOf; }
  p.assembly!.components[1]!.worldMat4[12]=x;
  return p;
}
async function verify() {
  const log:string[]=[], errors:unknown[]=[], changes:Snapshot[]=[];
  let text="", signal:AbortSignal|undefined, release:(()=>void)|undefined;
  let gate:Promise<void>|undefined;
  const hold=()=>{ gate=new Promise<void>(resolve=>{release=resolve;}); };
  const pages=new ViewportPages(async (doc,_rev,requests:ViewportRequest[],abort)=>{
    log.push(`${doc}/${requests.map(q=>q.component||q.bodyId).join(",")}`);
    signal=abort;
    const wait=gate;
    gate=undefined;
    if (wait) await wait; // Allow a stale reply even after abort.
    return requests.map(q=>({id:q.bodyId,positions:[1],normals:[],edges:[],volume:1,area:6,triangles:1}));
  }, s=>changes.push(s), s=>{text=s;}, e=>errors.push(e));
  const first=assembly("asm");
  const boxes=new DeferredBounds();
  pages.bind(first,policy);
  boxes.update(first);
  check(boxes.bounds.min.x===10 && boxes.bounds.max.x===21,"hidden source or hidden instance affected fit");
  pages.select(["hidden"]);
  await frame();
  check(!log.length && text.includes("0/2"),"hidden geometry fetched");
  hold();
  pages.select(["copy"]);
  await frame();
  const full=assembly("asm");
  pages.bind(full,policy);
  const preview=pose(full,40);
  check(pages.inherit(preview),"pose lost its source lists");
  boxes.update(preview);
  check(boxes.bounds.max.x===41,"placeholder lost preview pose");
  release!();
  await frame();
  const resident=full.assembly!.components[0]!.bodies[0]!;
  check(!resident.deferred && !signal?.aborted && changes.at(-1)===full && log.join()==="asm/a","refresh restarted the in-flight page");
  check(resident===preview.assembly!.components[0]!.bodies[0],"preview did not receive loaded source");
  const fresh=assembly("asm");
  pages.bind(fresh,policy);
  const moved=pose(fresh,50);
  pages.bind(moved,policy);
  pages.select(["copy"]);
  await frame();
  check(log.length===1 && moved.assembly!.components[0]!.bodies[0]===resident,"full or incremental snapshot discarded shared geometry");
  pages.select(["b"]);
  await frame();
  check(moved.assembly!.components[0]!.bodies[0]!.deferred && !moved.assembly!.components[2]!.bodies[0]!.deferred,"memory eviction failed");
  hold();
  pages.select(["copy"]);
  await frame();
  const oldSignal=signal;
  const other=assembly("other");
  pages.bind(other,policy);
  const count=changes.length;
  release!();
  await frame();
  check(oldSignal?.aborted && changes.length===count && !pages.inherit(preview),"old response escaped the document boundary");
  check(log.join()==="asm/a,asm/b,asm/a" && !errors.length,"unexpected duplicate or failed requests");
  const part={docId:"p",bodyRev:1,bodies:[stub("x",0,5,18),stub("y",1,5,18),stub("z",2,5,33)],hiddenIds:["body:y"]} as Snapshot;
  pages.bind(part,policy);
  await frame();
  await frame();
  check(log.at(-1)==="p/x" && text.includes("超出预算"),"oversized part was not diagnosed");
  const visible={...part,bodies:[],bodiesOmitted:true,hiddenIds:[]} as Snapshot;
  pages.bind(visible,policy);
  pages.select(["y"]);
  await frame();
  await frame();
  check(log.at(-1)==="p/y" && visible.bodies[0]!.deferred && !visible.bodies[1]!.deferred,"GPU eviction failed");
  pages.select(["z"]);
  await frame();
  check(errors.length===1 && log.at(-1)==="p/y" && !visible.bodies[1]!.deferred,"oversized request evicted useful data");
  const swap={...visible,bodies:[],hiddenIds:["body:y","body:z"]} as Snapshot;
  pages.bind(swap,policy);
  await frame();
  check(log.at(-1)==="p/x" && !swap.bodies[0]!.deferred && swap.bodies[1]!.deferred,"hidden body blocked visible geometry");
  const pinned={docId:"selection",bodyRev:1,bodies:[stub("fixed",0,30),stub("keep",1,24),stub("large",2,40)]} as Snapshot;
  pages.bind(pinned,policy);
  for(let i=0;i<3;i++) await frame();
  const prior=log.length;
  pages.select(["fixed","large"]);
  await frame();
  check(log.length===prior && !pinned.bodies[1]!.deferred && pinned.bodies[2]!.deferred,"impossible selection evicted useful data");
  // Two new sources each fit alone. A group exceeding either budget must
  // not evict the resident component just to load the first source.
  for (const [doc,memory,gpu] of [["cpu",40,8],["gpu",8,20]] as const) {
    const group=assembly(doc);
    const [src,,a,b]=group.assembly!.components;
    for (const c of [src!,a!,b!]) {
      c.hidden=false;
      c.bodies=[stub(c.id,0,memory,gpu)];
    }
    pages.bind(group,policy);
    pages.select(["copy"]);
    await frame();
    const original=src!.bodies[0], calls=log.length;
    pages.select([a!.id,b!.id]);
    await frame();
    await frame();
    check(log.length===calls && src!.bodies[0]===original && !original!.deferred && text.includes("所选几何超出预算"),`${doc} group displaced the resident source`);
    pages.select([b!.id]);
    await frame();
    check(src!.bodies[0]!.deferred && !b!.bodies[0]!.deferred && !text.includes("所选几何超出预算"),`${doc} group did not recover after deselection`);
  }
  const many={docId:"large",bodyRev:1,bodies:Array.from({length:35},(_,i)=>stub(String(i),i,1,.5))} as Snapshot;
  pages.bind(many,policy);
  for(let i=0;i<3;i++) await frame();
  check(log.slice(-3).map(s=>s.split(",").length).join()==="16,16,3" && !text,"automatic batches did not finish");
  boxes.clear();
  check(boxes.bounds.isEmpty() && !boxes.lines.visible && !boxes.lines.geometry.hasAttribute("position"),"placeholder buffers retained");
  boxes.lines.material.dispose();
  boxes.lines.geometry.dispose();
}
Object.assign(globalThis,{verifyViewportPages:verify});
