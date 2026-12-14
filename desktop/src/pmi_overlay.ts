import * as THREE from "three";
import type { BodyView, ModelMeasurement, Snapshot, Vec2, Vec3 } from "./mygo";
import { type Leader, autoLabel, delta, leaderSegments, dimensionLines, direction, labelAt, labelOffset, midpoint } from "./pmi_layout";
import type { LabelObstacle } from "./sketch_labels";

export interface PMIEvents {
  onPMIEdit?(id: string): void;
  onPMIMenu?(id: string, x: number, y: number): void;
  onPMIMove?(id: string, offset: Vec2, docId: string, revision: number): void;
}

type Placement = { pos:Vec2; base:Vec2; factor:number; docId:string; revision:number };
const vec=(p:Vec3)=>new THREE.Vector3(p.x,p.y,p.z);
const svgNS="http://www.w3.org/2000/svg";

type Endpoints = [THREE.Vector3, THREE.Vector3];

function edgeOnFace(edge:string|undefined,face:string) {
  return edge?.replace(/#\d+$/,"").replace(/^edge:/,"").split("|").includes(face);
}

// A bounded sample of the silhouette guides label placement only. Keep the
// measured value and the exact extension-line anchors independent of the mesh.
function contourSamples(body:BodyView) {
  const out:THREE.Vector3[]=[];
  const edges=body.edgeGroups??[];
  if(edges.length>0){
    const stride=Math.max(1,Math.ceil(edges.length/100));
    for(let i=0;i<edges.length;i+=stride){
      const e=edges[i]!;
      out.push(vec(e.a),vec(e.b));
      if(e.pts && e.curveKind!=="line"){
        const step=Math.max(1,Math.ceil(e.pts.length/12));
        for(let k=0;k<e.pts.length;k+=step)out.push(vec(e.pts[k]!));
      }
    }
  }else{
    const step=3*Math.max(1,Math.ceil(body.positions.length/900));
    for(let i=0;i+2<body.positions.length;i+=step)out.push(new THREE.Vector3().fromArray(body.positions,i));
  }
  return out;
}

// Cached witnesses are a drawing aid only. The dimension value and identity
// always come from the kernel's two measured planes or analytic cylinder.
function edgeWitnesses(m:ModelMeasurement,body:BodyView):Endpoints[] {
  const out:Endpoints[]=[];
  const a=vec(m.a),b=vec(m.b),dir=b.clone().sub(a).normalize();
  const face=m.spec.classes[0]==="cylinder";
  if(m.spec.kind==="width"){
    // A true spanning edge removes the need to draw extension lines across
    // the middle of the part. On curved stock keep the kernel's witnesses.
    for(const e of body.edgeGroups??[]){
      if(e.curveKind!=="line")continue;
      const p=vec(e.a),q=vec(e.b);
      const v=q.clone().sub(p);
      if (Math.abs(v.length()-m.value)>1e-5 || v.clone().cross(dir).length()>1e-5)continue;
      const start=v.dot(dir)>0?p:q,end=start===p?q:p;
      if(Math.abs(start.clone().sub(a).dot(dir))>1e-5)continue;
      out.push([start,end]);
    }
  }else if(m.spec.kind==="location" && m.spec.classes.includes("cylinder")){
    const cylinder=m.spec.refs[m.spec.classes.indexOf("cylinder")]!, axis=vec(m.axis);
    for(const e of body.edgeGroups??[]){
      if(!e.center || e.curveKind!=="circle" || !edgeOnFace(e.topoId,cylinder))continue;
      const v=vec(e.center).sub(b);
      if(v.clone().cross(axis).length()>1e-5)continue;
      out.push([a.clone().add(v),vec(e.center)]);
    }
  }else if(face && (m.spec.kind==="diameter"||m.spec.kind==="radius")){
    const axis=vec(m.axis);
    for (const e of body.edgeGroups??[]) {
      if (!e.center || e.curveKind!=="circle" || Math.abs((e.radius??0)-a.distanceTo(b))>1e-5)continue;
      const v=vec(e.center).sub(a);
      if(v.clone().cross(axis).length()>1e-5 || !edgeOnFace(e.topoId,m.spec.refs[0]!))continue;
      out.push([vec(e.center),b.clone().add(v)]);
    }
  }
  return out;
}

export class PMIOverlay {
  private readonly samples=new WeakMap<BodyView,THREE.Vector3[]>();
  private readonly candidates=new WeakMap<ModelMeasurement,Endpoints[]>();
  private readonly labels = new Map<string,{el: HTMLButtonElement; path: SVGPathElement}>();
  private readonly labelSizes = new Map<string,{w:number; h:number; sig:string}>();
  private readonly positions = new Map<string,Placement>();
  private lines?: SVGSVGElement;
  private pending?: { id:string; point:Vec2; initial:Placement; start:Vec2; moved:boolean };
  trial: ModelMeasurement[] = [];

  invalidateSizes() {
    this.labelSizes.clear();
  }

  private makeLabel(id:string,host:HTMLElement,events:PMIEvents,refresh:()=>void) {
    if (!this.lines) {
      this.lines=document.createElementNS(svgNS,"svg");
      this.lines.classList.add("pmi-lines");
      host.append(this.lines);
    }
    const path=document.createElementNS(svgNS,"path");
    this.lines.append(path);
    const el=document.createElement("button");
    el.type="button";
    el.style.left="0px";
    el.style.top="0px";
    el.style.willChange="transform";
    el.dataset.pmi=id;
    el.title="双击编辑尺寸 · 拖动调整位置 · 右键更多选项";
    const cancel=()=>{if(this.pending?.id===id){this.pending=undefined;refresh();}};
    el.onpointerdown=e=>{
      if (e.button!==0) return;
      e.stopPropagation();
      const initial=this.positions.get(id);
      if (!initial) return;
      el.setPointerCapture(e.pointerId);
      this.pending={id, initial, point:initial.pos, start:{x:e.clientX,y:e.clientY},moved:false};
    };
    el.onpointermove=e=>{
      const d=this.pending;
      if (!d || d.id!==id) return;
      const x=e.clientX-d.start.x,y=e.clientY-d.start.y;
      if (!d.moved && Math.hypot(x,y)<3) return;
      d.moved=true;
      d.point={x:d.initial.pos.x+x,y:d.initial.pos.y+y};
      refresh();
    };
    el.onpointerup=e=>{
      const d=this.pending;
      if (!d || d.id!==id) return;
      this.pending=undefined;
      if (d.moved) {
        const {base,factor,docId,revision}=d.initial;
        events.onPMIMove?.(id,labelOffset(d.point,base,factor),docId,revision);
      }
      if (el.hasPointerCapture(e.pointerId)) el.releasePointerCapture(e.pointerId);
    };
    el.onpointercancel=cancel;
    el.onlostpointercapture=cancel;
    el.onkeydown=e=>{
      if(e.key==="Escape" && this.pending){e.preventDefault();e.stopPropagation();cancel();}
      if(e.key==="Enter"){e.preventDefault();events.onPMIEdit?.(id);}
    };
    el.onmouseenter=()=>path.classList.add("hover");
    el.onmouseleave=()=>path.classList.remove("hover");
    el.ondblclick=e=>{e.preventDefault();e.stopPropagation();events.onPMIEdit?.(id);};
    el.oncontextmenu=e=>{e.stopPropagation();e.preventDefault();events.onPMIMenu?.(id,e.clientX,e.clientY);};
    host.append(el);
    const entry={el,path};
    this.labels.set(id,entry);
    return entry;
  }

  update(host:HTMLElement,snap:Snapshot|null,camera:THREE.Camera,width:number,height:number,
    show:boolean,hidden:Set<string>,blocked:LabelObstacle[],events:PMIEvents,refresh:()=>void) {
    const active=new Set<string>();
    this.positions.clear();
    const trials=new Set(this.trial.map(m=>m.spec.id));
    const models=snap?.modelDimensions??[];
    const valid=snap?.docType==="part" && !snap.sketch && width>0 && height>0;
    const rows=valid ? [...(show ? models.filter(m=>!m.spec.hidden&&!trials.has(m.spec.id)) : []),...this.trial] : [];
    if(rows.length===0 && this.labels.size===0) return;
    const projectScratch=new THREE.Vector3();
    const project=(p:THREE.Vector3)=>{
      const v=projectScratch.copy(p).project(camera);
      return {x:(1+v.x)*width/2,y:(1-v.y)*height/2,z:v.z};
    };
    const placements:{m:ModelMeasurement;id:string;a:Vec2;b:Vec2;base:Vec2;factor:number;radial:boolean;outer:boolean;origin:THREE.Vector3}[]=[];
    for(const m of rows){
      const id=m.spec.id,body=snap?.bodies[m.bodyIndex];
      if(m.error || !body || body.hidden || hidden.has(body.id)) continue;
      const radial=m.spec.kind==="diameter"||m.spec.kind==="radius";
      const wa=vec(m.a), wb=vec(m.b);
      let a=project(wa), b=project(wb),origin=wa;
      const base=radial?a:midpoint(a,b);
      let best=-Infinity;
      if(!this.candidates.has(m)) this.candidates.set(m,edgeWitnesses(m,body));
      for(const [p,q] of this.candidates.get(m)!){
        const first=project(p),last=project(q);
        if(Math.abs(first.z)>1 || Math.abs(last.z)>1)continue;
        const u=direction(delta(first,last)),v=delta(midpoint(first,last),base);
        const dist=Math.abs(v.x*u.y-v.y*u.x);
        const score=radial ? -first.z : m.spec.kind==="location" ? -last.z : dist - Math.abs(u.x*v.x+u.y*v.y)*.04;
        if(score>best){a=first;b=last;origin=p;best=score;}
      }
      const outer=m.spec.kind==="width" && Number.isFinite(best);
      if(Math.abs(a.z)>1 || Math.abs(b.z)>1 || base.x<0 || base.y<0 || base.x>width || base.y>height) continue;
      const depth=camera instanceof THREE.OrthographicCamera ? 1 : -(radial?wa:wa.lerp(wb,.5)).applyMatrix4(camera.matrixWorldInverse).z;
      const factor=2*depth/(height*camera.projectionMatrix.elements[5]!);
      if (!(factor>0 && Number.isFinite(factor))) continue;
      const {el,path}=this.labels.get(id)??this.makeLabel(id,host,events,refresh);
      active.add(id);
      const trial=trials.has(id);
      const nextCls="pmi-label"+(trial?" trial":"");
      if(el.className!==nextCls) el.className=nextCls;
      if(path.classList.contains("trial")!==trial) path.classList.toggle("trial",trial);
      if(el.textContent!==m.label) el.textContent=m.label;
      placements.push({m,id,a,b,base,factor,radial,outer,origin});
    }
    for(const [id,p] of this.labels){
      if(active.has(id))continue;
      if(this.pending?.id===id) this.pending=undefined;
      p.path.remove();p.el.remove();this.labels.delete(id);this.labelSizes.delete(id);
    }
    // Measure only uncached/changed labels once before moving any DOM nodes.
    const sizes=placements.map(({id,m})=>{
      const el=this.labels.get(id)!.el;
      const sig=`${m.label}|${el.className}`;
      let sz=this.labelSizes.get(id);
      if(!sz || sz.sig!==sig || sz.w===0){
        sz={w:el.offsetWidth,h:el.offsetHeight,sig};
        this.labelSizes.set(id,sz);
      }
      return sz;
    });
    const outlines=new Map<number,Vec2[]>();
    const leaders:Leader[]=[];
    const checkLines=placements.length<=40;
    placements.forEach(({m,id,a,b,base,factor,radial,outer,origin},i)=>{
      if(!outlines.has(m.bodyIndex)){
        const body=snap!.bodies[m.bodyIndex]!;
        if(!this.samples.has(body))this.samples.set(body,contourSamples(body));
        outlines.set(m.bodyIndex,this.samples.get(body)!.map(project).filter(p=>Math.abs(p.z)<=1));
      }
      const {el,path}=this.labels.get(id)!;
      const {w,h}=sizes[i]!;
      const pos=this.pending?.id===id?this.pending.point:m.spec.offset
        ? labelAt(base,m.spec.offset,factor):autoLabel(a,b,radial,w,h,width,height,blocked,outer,outlines.get(m.bodyIndex),leaders);
      if(blocked.length<128)blocked.push({left:pos.x-w/2,right:pos.x+w/2,top:pos.y-h/2,bottom:pos.y+h/2});
      this.positions.set(id,{pos,base,factor,docId:snap!.docId,revision:snap!.revision});
      el.style.transform=`translate3d(${pos.x.toFixed(1)}px,${pos.y.toFixed(1)}px,0) translate(-50%,-50%)`;
      if(radial && m.spec.classes[0]!=="arc"){
        // Intersect the desired radial direction with the actual circle plane.
        const axis=vec(m.axis);
        const dir=new THREE.Vector3(pos.x-a.x,a.y-pos.y,0).applyQuaternion(camera.quaternion);
        const ray=camera instanceof THREE.OrthographicCamera
          ? camera.getWorldDirection(new THREE.Vector3()) : origin.clone().sub(camera.position).normalize();
        const cos=ray.dot(axis);
        if(Math.abs(cos)>.08)dir.addScaledVector(ray,-dir.dot(axis)/cos);
        else dir.addScaledVector(axis,-dir.dot(axis));
        if(dir.lengthSq()>1e-10) b=project(origin.clone().addScaledVector(dir.normalize(),vec(m.b).distanceTo(vec(m.a))));
      }
      if(checkLines)leaders.push(...leaderSegments(a,b,pos,radial));
      const nextD=dimensionLines(a,b,pos,radial);
      if(path.getAttribute("d")!==nextD) path.setAttribute("d",nextD);
    });
  }
}
