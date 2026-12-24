import * as THREE from "three";
import type { FaceGroupView, SheetStagePreview } from "./mygo";
import { stageBendName, stageMarkerSpots } from "./sheet_stage";
import type { LabelObstacle } from "./sketch_labels";
import type { StagePick } from "./ui_sheet_stage";

type Marker={button:HTMLButtonElement, point:THREE.Vector3};
type Target={group:FaceGroupView;kind:"panel"|"bend";index:number};
type Project=(p:THREE.Vector3)=>{x:number;y:number;behind:boolean};

// Only the one transient sheet participates in this raycast. Never return
// one of these triangle ranges as a persistent reference to the document.
export class BendOverlay {
  private readonly labels=document.createElement("div");
  private markers:Marker[]=[];
  private targets:Target[]=[];
  private mesh?:THREE.Mesh;

  constructor(parent:HTMLElement,private readonly pick:StagePick){
    this.labels.className="bend-labels";
    parent.append(this.labels);
  }

  dispose(){
    this.labels.remove();
    this.mesh=undefined;
    this.markers=[];
    this.targets=[];
  }

  select(ray:THREE.Raycaster){
    if(!this.mesh) return;
    const hit=ray.intersectObject(this.mesh,false)[0];
    if(hit?.faceIndex==null) return;
    if(this.mesh.material instanceof THREE.Material &&
        this.mesh.material.clippingPlanes?.some(p=>p.distanceToPoint(hit.point)<0)) return;
    const tri=hit.faceIndex;
    const target=this.targets.find(({group:f})=>f.triStart<=tri && tri<f.triStart+f.triCount);
    if(target) this.pick(target.kind,target.index);
  }

  decorate(preview:SheetStagePreview,group:THREE.Group){
    const s=preview.stage,body=preview.bodies[0];
    const mesh=this.mesh=group.children.find((c):c is THREE.Mesh=>c instanceof THREE.Mesh);
    if(!mesh||!s||!body) return;
    this.targets=[];
    const colors=mesh.geometry.getAttribute("color");
    const mint=new THREE.Color("#88d7c0"), blue=new THREE.Color("#71b8fa");
    for(const f of body.faceGroups??[]) {
      const id=f.topoId;
      if(!id) continue;
      const panel=s.panelFaces[id],bend=s.bendFaces[id];
      if(!panel&&!bend) continue;
      this.targets.push({group:f,kind:panel?"panel":"bend",index:(panel||bend)!});
      const tint=panel===s.fixedPanel?mint:bend&&s.bends[bend-1]?.selected?blue:null;
      if(tint&&colors) {
        const end=(f.triStart+f.triCount)*3;
        for(let i=f.triStart*3;i<end;i++) colors.setXYZ(i,tint.r,tint.g,tint.b);
      }
    }

    // Keep DOM focus on the clicked badge during mesh replacement.
    const segments=[[],[],[]] as [number[],number[],number[]];
    for(const b of s.bends){
      const lines=b.selected?segments[0]:b.original>0?segments[1]:segments[2];
      for(const p of [b.from,b.to,b.backFrom,b.backTo]) lines.push(p.x,p.y,p.z);
      let m=this.markers[b.index-1];
      if(!m){
        const button=document.createElement("button");
        button.type="button";
        button.hidden=true;
        button.textContent="B"+b.index;
        button.dataset.bend=String(b.index);
        button.onclick=()=>this.pick("bend",b.index);
        this.labels.append(button);
        m={button,point:new THREE.Vector3()};
        this.markers.push(m);
      }
      m.point.set((b.from.x+b.to.x)*.5,(b.from.y+b.to.y)*.5,(b.from.z+b.to.z)*.5);
      m.button.title=stageBendName(b);
      m.button.setAttribute("aria-label",m.button.title);
      m.button.setAttribute("aria-pressed",String(b.selected));
      m.button.className=b.original>0?"sheet-up":"sheet-down";
    }
    const palette=[0x075fb6,0x24587f,0xb55117];
    for(const [i,points] of segments.entries()){
      if(!points.length) continue;
      const geometry=new THREE.BufferGeometry();
      geometry.setAttribute("position",new THREE.Float32BufferAttribute(points,3));
      const line=new THREE.LineSegments(geometry,new THREE.LineBasicMaterial({
        color:palette[i]!,clippingPlanes:mesh.material instanceof THREE.Material?mesh.material.clippingPlanes:null,
      }));
      line.renderOrder=9;
      group.add(line);
    }
  }

  position(project:Project,width:number,height:number,blocked:readonly LabelObstacle[]) {
    const points=stageMarkerSpots(this.markers.map(m=>project(m.point)),width,height,blocked);
    this.markers.forEach(({button},i)=>{
      const p=points[i];
      if(button.hidden!==!p) button.hidden=!p;
      if(p) {
        const transform=`translate(${p.x}px, ${p.y}px) translate(-50%, -50%)`;
        if(button.style.transform!==transform) button.style.transform=transform;
      }
    });
  }
}
