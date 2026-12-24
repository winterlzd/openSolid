import type { FaceRef, FeatureInput, Snapshot, Vec3 } from "./mygo";
import type { WeldmentDraft } from "./ui_weldment";

// Do not replace a feature being edited with a second PropertyManager.
// Both ribbon buttons and direct command/keyboard dispatch use this guard.
export function mechanicalConflict(panel:string,id:string):boolean {
  if (!panel) return false;
  if (/^(plastic:|weld:|sheet:(form:|edit|unfold)|feature:sheet$)/.test(id)) return true;
  return /^(plastic:|weld:|sheet:form:|sheet$)/.test(panel) &&
    /^(feature:|sketch:|surface:|curve:|evaluate:|ref:|dimxpert:|edit:delete$)/.test(id);
}

// Typed zero values for sketchless feature commands. Preview and commit
// send the same payload. Dimension defaults belong to each command.
export function featureCommand(kind:string, editId?:string):FeatureInput {
  return {
    kind, editId, sketchId:"", op:"detail", depth:0, reverse:false, midplane:false, both:false, through:false,
    angle:0, axis:"", diameter:0, counterbore:0, counterboreDepth:0, countersink:0, countersinkAngle:0,
    sourceFeature:"", count:0, spacing:{x:0,y:0,z:0}, distance:0, radius:0, edges:[], draft:0,
    thickness:0, faces:[], pathSketchId:"", secondSketchId:"", mirrorPlane:"", merge:false, scaleFactor:0,
  };
}

export function weldmentInput(d:WeldmentDraft):FeatureInput {
  const input=featureCommand(d.kind,d.editId);
  const w=input.weldment={...d.original};
  switch(d.kind) {
    case "structuralMember":
      input.sketchId=d.sketchId;
      Object.assign(w,{standard:d.standard,profileType:d.profileType,profileSize:d.profileSize,
        cornerTreatment:d.cornerTreatment,weldGap:d.weldGap,rotationDeg:d.rotationDeg,
        mirrorProfile:d.mirrorProfile,mirrorAxis:d.mirrorAxis,locateOffset:{x:d.locateOffsetX,y:d.locateOffsetY}});
      break;
    case "weldmentTrim":
      input.faces=d.toolKind==="face"?d.toolFaces:[];
      Object.assign(w,{trimType:d.trimType,targetBodyIds:d.targetBodyIds,targetBodyIdxs:undefined,
        toolBodyIds:d.toolKind==="body"?d.toolBodyIds:undefined,toolBodyIdxs:undefined,
        toolFaces:input.faces,toolPlane:d.toolKind==="plane"?d.toolPlane:undefined,
        allowExtension:d.allowExtension,weldGap:d.weldGap});
      break;
    case "endCap":
      input.faces=d.capFaces;
      input.thickness=d.capThickness;
      Object.assign(w,{capFaces:d.capFaces,capBodyIdx:d.capBodyIdx,capEnd:d.capEnd,capDirection:d.capDirection,
        capThickness:d.capThickness,useThicknessRatio:d.useThicknessRatio,thicknessRatio:d.thicknessRatio,
        insetOffset:d.insetOffset,cornerTreatmentCap:d.cornerTreatmentCap,cornerSize:d.cornerSize});
      break;
    case "gusset":
      input.faces=d.gussetFaces;
      input.thickness=d.gussetThickness;
      Object.assign(w,{gussetFaces:d.gussetFaces,gussetProfile:d.gussetProfile,d1:d.d1,d2:d.d2,d3:d.d3,d4:d.d4,
        gussetThickness:d.gussetThickness,thicknessSide:d.thicknessSide,location:d.location,locationOffset:d.locationOffset});
      break;
    case "weldBead":
      input.faces=d.gussetFaces;
      input.reverse=d.reverse;
      // Explicit zeroes clear inactive dimensions when changing a saved bead.
      Object.assign(w,{weldLeg:d.weldMode==="throat"?0:d.weldLeg,weldLeg2:d.weldMode==="unequal"?d.weldLeg2:0,
        weldThroat:d.weldMode==="throat"?d.weldThroat:0,weldLength:d.weldLength,weldPitch:d.weldPitch,
        weldOffset:d.weldOffset,weldEndOffset:d.weldEndOffset});
      break;
    case "cutList": throw new Error("切割清单仅供查看");
  }
  return input;
}

function axisLabel(normal:Vec3) {
  for (const k of ["x","y","z"] as const) {
    if (Math.abs(normal[k])>.99999) return (normal[k]>0?"+":"−")+k.toUpperCase();
  }
  return "斜面";
}

// Use the persistent topology, not triangle numbers or text, as input.
// A small menu complements picking on occluded and closely spaced planes.
export function planarOptions(snap:Snapshot, include:FaceRef[] = []) {
  const faces=new Map<string,{ref:FaceRef;label:string}>();
  for(const body of snap.bodies){
    if (body.hidden||body.surface) continue;
    for(const f of body.faceGroups??[]){
      if (!f.topoId||!f.planar||faces.has(f.topoId)) continue;
      // A bore may split a support into an island and its exterior.
      const id=f.topoId;
      if (faces.size>=256 && !include.some(r=>r.topoId===id)) continue;
      faces.set(id,{ref:{topoId:id,point:f.origin,normal:f.normal},label:`${body.name||body.id} · ${axisLabel(f.normal)} · 面 ${f.faceId}`});
    }
  }
  for(const ref of include) if (ref.topoId&&!faces.has(ref.topoId)) faces.set(ref.topoId,{ref,label:"已选面 · "+ref.topoId});
  return faces;
}

export type FieldChoices = Record<string, {id:string;label:string}[]>;
export function supportChoices(snap:Snapshot, refs:FaceRef[]) {
  return [{id:"",label:"选择平面…"}, ...Array.from(planarOptions(snap,refs), ([id,v])=>({id,label:v.label}))];
}

export function weldmentFields(d:WeldmentDraft, snap:Snapshot, catalog: import("./mygo").StructuralProfileSpec[]) {
  const fields:Record<string,unknown>={};
  const choices:FieldChoices={};
  const add=(...keys:(keyof WeldmentDraft)[])=>{for (const key of keys) fields[key]=d[key]};
  const options=(k:string,values:Record<string,string>)=>{
    choices[k]=Object.entries(values).map(([id,label])=>({id,label}));
  };
  let preview="";
  if (d.kind==="cutList") {
    const cl=snap.weldment?.cutList;
    preview=[`型材 ${cl?.totalLengthMm??0} mm · 焊长 ${cl?.weldLengthMm??0} mm · ${cl?.totalMassKg??0} kg`,
      ...(cl?.items??[]).map(i=>`${i.itemNo}. ${i.description}  ×${i.quantity}  ${i.lengthMm} mm`)].join("\n");
    return {fields,choices,preview};
  }
  add("previewVisible");
  const structure=(snap.weldment?.members??[]).filter(m=>m.kind==="structural_member");
  const memberLabels=Object.fromEntries(structure.map(m=>[m.id,`${m.bodyId} · ${m.description}`]));
  const corners={end_miter:"端面斜接",end_butt1:"端面对接 1",end_butt2:"端面对接 2"};
  switch(d.kind) {
    case "weldBead":
    case "gusset": {
      const faces=supportChoices(snap,d.gussetFaces);
      for(const i of [0,1]) {
        if (i>d.gussetFaces.length) break;
        const key="support"+(i+1);
        fields[key]=d.gussetFaces[i]?.topoId??"";
        choices[key]=faces.filter(f=>f.id!==d.gussetFaces[1-i]?.topoId);
      }
      preview=`依次选择两个支撑面 (${d.gussetFaces.length}/2)`;
      if (d.kind==="weldBead") {
        add("weldMode");
        options("weldMode",{equal:"等焊脚",unequal:"不等焊脚",throat:"等脚喉厚"});
        if(d.weldMode==="throat")add("weldThroat");
        else add("weldLeg");
        if(d.weldMode==="unequal")add("weldLeg2");
        add("weldLength","weldOffset","weldEndOffset","weldPitch","reverse");
        preview+="\n长度 0 焊至末端偏移处，节距 0 只焊一段";
      } else {
        add("gussetProfile","d1","d2","gussetThickness","thicknessSide","location","locationOffset");
        if(d.gussetProfile==="polygonal")add("d3","d4");
        options("gussetProfile",{triangular:"三角形",polygonal:"多边形"});
        options("thicknessSide",{inner:"内侧",outer:"外侧",both:"两侧对称"});
        options("location",{start:"起点",mid:"中点",end:"终点"});
      }
      break;
    }
    case "structuralMember": {
      add("standard","profileType","profileSize","cornerTreatment","weldGap","sketchId","rotationDeg","locateOffsetX","locateOffsetY","mirrorProfile");
      if(d.mirrorProfile)add("mirrorAxis");
      const standard=catalog.filter(p=>p.standard===d.standard);
      options("standard",Object.fromEntries(catalog.map(p=>[p.standard,p.standard])));
      options("profileType",Object.fromEntries(standard.map(p=>[p.type,p.typeZh||p.type])));
      options("profileSize",Object.fromEntries(standard.filter(p=>p.type===d.profileType).map(p=>[p.size,p.size])));
      options("sketchId",Object.fromEntries([...(snap.sketches3d??[]),...snap.sketches].map(sk=>[sk.id,sk.name])));
      options("mirrorAxis",{horizontal:"水平",vertical:"竖直"});
      options("cornerTreatment",{...corners,none:"无"});
      break;
    }
    case "weldmentTrim":
      add("trimType","weldGap","targetBodyIds","allowExtension","toolKind");
      options("trimType",{end_trim:"端点剪裁",...corners});
      options("toolKind",{body:"实体",face:"平面",plane:"基准面"});
      if (d.toolKind==="body") add("toolBodyIds");
      if (d.toolKind==="face") preview=`在视口选择剪裁平面 (${d.toolFaces.length})`;
      if (d.toolKind==="plane") {
        add("toolPlane");
        options("toolPlane",{Front:"前视基准面",Top:"上视基准面",Right:"右视基准面",Left:"左视基准面",
          ...Object.fromEntries((snap.refPlanes??[]).map(p=>[p.id,p.name]))});
      }
      for (const k of ["targetBodyIds","toolBodyIds"] as const) {
        if (fields[k]) d[k].forEach((_,i)=>options(k+"."+i,memberLabels));
      }
      break;
    case "endCap":
      add("capThickness","capDirection","useThicknessRatio","cornerTreatmentCap",d.useThicknessRatio?"thicknessRatio":"insetOffset");
      if (!d.capFaces.length && structure.length) {
        fields.capBodyIdx=String(d.capBodyIdx);
        options("capBodyIdx",Object.fromEntries(structure.map(m=>[m.bodyIndex,memberLabels[m.id]!])));
        add("capEnd");
      } else preview=`在视口选择管端平面 (${d.capFaces.length})`;
      if (d.cornerTreatmentCap!=="none") add("cornerSize");
      options("capEnd",{start:"起点端面",end:"终点端面",both:"两端"});
      options("capDirection",{outward:"向外",inward:"向内",internal:"内部"});
      options("cornerTreatmentCap",{none:"无",chamfer:"倒角",fillet:"圆角"});
  }
  return {fields,choices,preview};
}
