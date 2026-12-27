import * as THREE from "three";
import { expandViewportTriangles } from "./cad_transport";
import { hiddenIsolation } from "./isolation";
import type { BodyView, ComponentView, Snapshot, ViewportPolicy, ViewportRequest } from "./mygo";

interface Slot {
  list: BodyView[];
  index: number;
  stub: BodyView;
  request: ViewportRequest;
  used: number;
  visible: boolean;
  wanted: boolean;
}

// A nested leaf is toggled through its editable top-level owner.
// Suppressed parts and generated copies are not independent hide/show targets.
export function revealable(c: ComponentView, owner?: ComponentView) {
  return c.hidden && !c.suppressed && !!owner?.hidden && !owner.suppressed && !owner.patternId;
}

function instances(s: Snapshot) {
  return s.assembly ? [...s.assembly.components, ...s.assembly.leaves ?? []] : [];
}

// Keep a single source per shared component. The cache owns only view data,
// scoped to the same document and body revision, never a CAD document.
export class ViewportPages {
  private slots: Slot[] = [];
  private current?: Snapshot;
  private frame = 0;
  private clock = 0;
  private epoch = 0;
  private flight?: AbortController;
  private paused = false;
  private lightweight = false;
  private policy?: ViewportPolicy;
  private memory = 0;
  private gpu = 0;
  private maxMemory = 0;
  private maxGPU = 0;
  private owners = new Map<string, Set<string>>();

  constructor(private fetchPage: (doc:string, rev:number, requests:ViewportRequest[], signal:AbortSignal)=>Promise<BodyView[]>,
              private changed: (s:Snapshot)=>void, private status:(message:string,action?:string)=>void,
              private error:(e:unknown)=>void) {}

  // Drag and mate previews contain only transforms. They borrow exactly the
  // same revision's lists without becoming the owner of a pending request.
  inherit(s: Snapshot) {
    const old = this.current;
    if (!s.bodiesOmitted || !old || old.docId!==s.docId || old.bodyRev!==s.bodyRev) return false;
    if (this.slots.length) {
      const previous = new Map(instances(old).map(c=>[c.id,c]));
      for (const c of instances(s)) {
        const source=previous.get(c.id);
        if (source) { c.bodies=source.bodies; c.geometryOf=source.geometryOf; }
      }
      if (!s.assembly) s.bodies=old.bodies;
    }
    return true;
  }

  private stop() {
    this.epoch++;
    this.flight?.abort();
    this.flight=undefined;
    cancelAnimationFrame(this.frame);
    this.frame=0;
  }

  // A refresh can send a full manifest even when the tessellations didn't
  // change. Rebind the existing slots so an in-flight fetch writes to the
  // current lists. Verify the complete mapping before transferring anything.
  private reuseManifest(s: Snapshot, comps: ComponentView[], policy: ViewportPolicy) {
    if (!this.slots.length || this.current?.docId!==s.docId ||
        (this.current.bodyRev!==s.bodyRev && this.current.bodyRev!==s.geometryFromRev) ||
        this.policy?.lightweight!==policy.lightweight || this.policy.memoryMiB!==policy.memoryMiB ||
        this.policy.gpuMiB!==policy.gpuMiB) return false;
    const lists=new Map<string, BodyView[]>([["",s.bodies??[]]]);
    for (const c of comps) if (!c.geometryOf) lists.set(c.id,c.bodies??[]);
    let count=0;
    for (const list of lists.values()) count+=list.length;
    if (count!==this.slots.length) return false;
    for (const q of this.slots) {
      const b=lists.get(q.request.component)?.[q.index];
      if (!b?.deferred || b.id!==q.stub.id || b.deferred.index!==q.request.index ||
          b.deferred.memoryBytes!==q.stub.deferred!.memoryBytes || b.deferred.gpuBytes!==q.stub.deferred!.gpuBytes ||
          b.color!==q.stub.color || b.opacity!==q.stub.opacity || JSON.stringify(b.finish)!==JSON.stringify(q.stub.finish)) return false;
    }
    // A visibility edit changes the manifest revision even though completed
    // pages are reusable. Never accept late data tagged with the old revision.
    if (this.current.bodyRev !== s.bodyRev) this.stop();
    for (const q of this.slots) {
      const list=lists.get(q.request.component)!;
      const stub=list[q.index]!;
      const loaded=q.list[q.index]!;
      if (loaded!==q.stub) {
        list[q.index]=loaded.hidden===stub.hidden && loaded.name===stub.name ? loaded : {...loaded,hidden:stub.hidden,name:stub.name};
      }
      q.list=list;
      q.stub=stub;
    }
    return true;
  }

  bind(s: Snapshot, policy: ViewportPolicy) {
    if (this.current === s) return;
    const comps = instances(s);
    const retain = this.inherit(s) || (!s.bodiesOmitted && this.reuseManifest(s,comps,policy));
    this.current = s;
    if (!retain) {
      this.stop();
      this.policy=policy;
      this.paused=false;
      this.slots=[];
      this.memory=this.gpu=0;
      this.lightweight=!!s.assembly && policy.lightweight;
      this.maxMemory=policy.memoryMiB*1048576;
      this.maxGPU=policy.gpuMiB*1048576;
      const add = (list: BodyView[],component:string) => list.forEach((stub,index)=>{
        if (!stub.deferred) return;
        this.slots.push({list,index,stub,visible:false,wanted:false,used:0,
          request:{component,index:stub.deferred.index,bodyId:stub.id}});
      });
      add(s.bodies ?? [], "");
      for (const c of comps) if (!c.geometryOf) add(c.bodies ?? [],c.id);
    }
    this.owners.clear();
    if (!this.slots.length) { this.status(""); return; }
    const focus = hiddenIsolation(s);
    for (const c of comps) {
      if (c.hidden || c.suppressed || (focus && !focus.has(c.ownerId || c.id))) continue;
      const id=c.geometryOf || c.id;
      const owners=this.owners.get(id) ?? new Set<string>();
      owners.add(c.id);
      if (c.ownerId) owners.add(c.ownerId);
      this.owners.set(id,owners);
    }
    const hidden=new Set(s.hiddenIds);
    for (const slot of this.slots) {
      slot.visible=s.assembly ? this.owners.has(slot.request.component) : (!focus || focus.has(slot.stub.id)) && !slot.stub.hidden && !hidden.has("body:"+slot.stub.id) && !hidden.has(slot.stub.id);
      if (!slot.visible) slot.wanted=false;
    }
    this.schedule();
  }

  select(ids: string[]) {
    if (!this.slots.length) return;
    const chosen=new Set(ids);
    const sources=new Set<string>();
    for (const [source,owners] of this.owners) {
      for (const id of owners) if (chosen.has(id)) { sources.add(source); break; }
    }
    for (const slot of this.slots) {
      slot.wanted=slot.visible && (slot.request.component ? sources.has(slot.request.component) : chosen.has(slot.stub.id));
      if (slot.wanted) slot.used=++this.clock;
    }
    this.schedule();
  }

  // Include pending sources, even those that won't fit in the first page.
  // Copies of a shared source still occupy only one slot per body.
  private selectionOverBudget() {
    let memory=0,gpu=0;
    for (const q of this.slots) if (q.wanted) {
      memory+=q.stub.deferred!.memoryBytes;
      gpu+=q.stub.deferred!.gpuBytes;
      if (memory>this.maxMemory || gpu>this.maxGPU) return true;
    }
    return false;
  }

  pause() {
    if (!this.flight && !this.frame) return false;
    this.stop();
    this.paused=true;
    for (const slot of this.slots) slot.wanted=false;
    this.report();
    return true;
  }

  resume() {
    this.paused=false;
    this.lightweight=false;
    this.schedule();
  }

  private report() {
    const visible=this.slots.filter(q=>q.visible);
    const ready=visible.filter(q=>q.list[q.index]!==q.stub).length;
    if (ready===visible.length) { this.status(""); return; }
    const loading=this.flight||this.frame;
    const oversized=visible.some(q=>q.stub.deferred!.memoryBytes>this.maxMemory || q.stub.deferred!.gpuBytes>this.maxGPU);
    let label=this.lightweight?"轻量化":"预算受限";
    if (loading) label="分批加载";
    else if (this.paused) label="已暂停";
    else if (oversized) label="单个实体超出预算，请在性能设置中提高预算";
    else if (this.selectionOverBudget()) label="所选几何超出预算，请减少选择或提高预算";
    const action=loading?"暂停":this.paused?"继续加载":this.lightweight?"加载可见项":undefined;
    this.status(`${label} · 几何 ${ready}/${visible.length} · 在树中选择加载`,action);
  }

  private schedule() {
    const needed=this.slots.some(q=>q.visible && q.list[q.index]===q.stub && (q.wanted || (!this.lightweight && !this.paused)));
    if (needed && !this.frame && !this.flight) this.frame=requestAnimationFrame(()=>{
      this.frame=0;
      void this.load();
    });
    this.report();
  }

  private async load() {
    const s=this.current;
    if (!s || !this.slots.length) return;
    const epoch=this.epoch;
    const pending=this.slots.filter(q=>q.visible && q.list[q.index]===q.stub && (q.wanted || (!this.lightweight && !this.paused)));
    pending.sort((a,b)=>Number(b.wanted)-Number(a.wanted));
    const batch:Slot[]=[];
    let memory=0,gpu=0,evicted=false;
    // Only a selection that fits as a whole can displace visible geometry.
    // Other loads can still use free space and replace hidden sources.
    const canReplaceVisible=!this.selectionOverBudget();
    const victims:Slot[]=[];
    let visibleMemory=0, visibleGPU=0;
    for (const q of this.slots) {
      if (q.list[q.index]===q.stub) continue;
      const info=q.stub.deferred!;
      if (!q.wanted) victims.push(q);
      if (q.visible) { visibleMemory+=info.memoryBytes; visibleGPU+=info.gpuBytes; }
    }
    victims.sort((a,b)=>Number(a.visible)-Number(b.visible)||a.used-b.used);
    let victim=0;
    for (const q of pending) {
      const info=q.stub.deferred!;
      if (batch.length && (batch.length>=16 || memory+info.memoryBytes>16*1048576)) break;
      if (info.memoryBytes>this.maxMemory || info.gpuBytes>this.maxGPU) {
        if (q.wanted) this.error("单个实体超过视口几何预算，请在性能选项中提高预算");
        continue;
      }
      const fits=(cpu:number,vram:number)=>cpu+memory+info.memoryBytes<=this.maxMemory && vram+gpu+info.gpuBytes<=this.maxGPU;
      if ((!q.wanted || !canReplaceVisible) && !fits(visibleMemory,visibleGPU)) continue;
      while (!fits(this.memory,this.gpu) && victim<victims.length) {
        const old=victims[victim++]!;
        old.list[old.index]=old.stub;
        this.memory-=old.stub.deferred!.memoryBytes; this.gpu-=old.stub.deferred!.gpuBytes;
        if (old.visible) { visibleMemory-=old.stub.deferred!.memoryBytes; visibleGPU-=old.stub.deferred!.gpuBytes; }
        evicted=true;
      }
      batch.push(q); memory+=info.memoryBytes; gpu+=info.gpuBytes;
    }
    if (evicted) this.changed(s);
    if (!batch.length) { this.report(); return; }
    const flight=this.flight=new AbortController();
    try {
      const bodies=await this.fetchPage(s.docId,s.bodyRev,batch.map(q=>q.request),flight.signal);
      if (epoch!==this.epoch) return;
      if (bodies.length!==batch.length || bodies.some((b,i)=>b.id!==batch[i]!.stub.id)) throw Error("加载的实体与视口版本不一致");
      expandViewportTriangles(bodies);
      for (const [i,q] of batch.entries()) {
        const {deferred,...metadata}=q.stub;
        const body=bodies[i]!;
        q.list[q.index]={...body,name:metadata.name,finish:metadata.finish,hidden:metadata.hidden,opacity:metadata.opacity,color:metadata.color??body.color};
        q.used=++this.clock;
      }
      this.memory+=memory; this.gpu+=gpu;
      this.changed(this.current!);
    } catch (e) {
      if (epoch===this.epoch) {
        this.paused=true;
        for (const slot of this.slots) slot.wanted=false;
        this.error(e);
      }
    } finally {
      if (flight===this.flight) {
        this.flight=undefined;
        this.schedule();
      }
    }
  }
}

// A single line buffer represents unresolved geometry. It is never included
// in face/edge picking, mass queries or the topology index.
export class DeferredBounds {
  readonly lines=new THREE.LineSegments(new THREE.BufferGeometry(),new THREE.LineBasicMaterial({color:0x7292b0,transparent:true,opacity:.65,depthWrite:false}));
  readonly bounds=new THREE.Box3();
  clear() {
    this.bounds.makeEmpty();
    this.lines.visible=false;
    if (this.lines.geometry.hasAttribute("position")) {
      this.lines.geometry.dispose();
      this.lines.geometry=new THREE.BufferGeometry();
    }
  }
  update(s:Snapshot, hiddenOnly = false) {
    const focus = hiddenIsolation(s);
    const positions:number[]=[];
    this.bounds.makeEmpty();
    const add=(b:BodyView,c?:ComponentView)=>{
      if (!b.deferred) return;
      const {min,max}=b.deferred,points:THREE.Vector3[]=[];
      const m=c?new THREE.Matrix4().fromArray(c.worldMat4):null;
      for (let i=0;i<8;i++) {
        const p=new THREE.Vector3((i&1?max:min).x,(i&2?max:min).y,(i&4?max:min).z);
        if (m) p.applyMatrix4(m);
        this.bounds.expandByPoint(p);
        points.push(p);
        for (const mask of [1,2,4]) if (i&mask) {
          const a=points[i^mask]!;
          positions.push(a.x,a.y,a.z,p.x,p.y,p.z);
        }
      }
    };
    if (s.assembly) {
      const comps=instances(s),byId=new Map(comps.map(c=>[c.id,c]));
      for (const c of comps) if (hiddenOnly
        ? revealable(c, byId.get(c.ownerId || c.id))
        : !c.hidden && !c.suppressed && (!focus || focus.has(c.ownerId || c.id))) {
        for (const b of byId.get(c.geometryOf||c.id)?.bodies??[]) add(b,c);
      }
    } else {
      const hidden=new Set(s.hiddenIds);
      for (const b of s.bodies ?? []) {
        const concealed = !!b.hidden || hidden.has("body:" + b.id) || hidden.has(b.id);
        if (hiddenOnly === concealed && (!focus || focus.has(b.id))) add(b);
      }
    }
    this.lines.visible=!!positions.length;
    if (!positions.length && !this.lines.geometry.hasAttribute("position")) return;
    this.lines.geometry.dispose();
    this.lines.geometry=new THREE.BufferGeometry();
    if (positions.length) this.lines.geometry.setAttribute("position",new THREE.Float32BufferAttribute(positions,3));
  }
}
