import type { SheetForm, SheetSpec } from "./mygo";

export type SheetTarget = {edge:string;segment?:number};
export const sheetEdgeNames:Record<string,string>={start:"起边",end:"末边",near:"近边",far:"远边"};
export const supportsSideFlange=(kind:string)=>kind==="flange" || kind==="miter";
export const transverse=(edge?:string)=>edge==="near"||edge==="far";

// A short corner edge can bound two end faces. Prefer the end to its
// shared cap, and never treat a cylindrical bend as a straight edge.
export function pickedSheetEdge(topoId?:string) {
  const end=topoId?.match(/:(start|end|near|far)(?:[|#]|$)/)?.[1];
  if (end || /:(?:bot_arc|top_arc):/.test(topoId??"")) return end;
  const cap=topoId?.match(/:cap_(bot|top)(?:[|#]|$)/)?.[1];
  return cap ? cap==="bot"?"near":"far" : undefined;
}

// Straight panel topology uses the persistent key minus one. The form
// API expects the current 1-based ordinal, including any prepended legs.
export function setFormEdge(sheet:SheetSpec,form:SheetForm,edge:string,topoId?:string):SheetForm {
  if (transverse(edge) && !supportsSideFlange(form.kind)) return form;
  const next={...form,edge};
  if (transverse(edge)) {
    const key=topoId?.match(/:(?:bot|top):(\d+)(?:[|#]|$)/)?.[1];
    const segment=key===undefined ? 0 : sheet.panelKeys?.length
      ? sheet.panelKeys.indexOf(Number(key)+1)+1 : Number(key)+1;
    next.segment=(segment>0 && segment<=sheet.lengths.length ? segment : 0) || form.segment || sheet.fixedPanel || 1;
  } else delete next.segment;
  return next;
}

// Use one target for both sides of an edge (the top and bottom rims).
// The last distinct pick becomes the active edge for the drag handle.
export function sheetTargets(sheet:SheetSpec,ids:string[]):SheetTarget[] {
  const edges=new Map<string,SheetTarget>();
  for(const id of ids){
    const edge=pickedSheetEdge(id);
    if(!edge) continue;
    const {segment}=setFormEdge(sheet,{kind:"flange"},edge,id);
    edges.delete(edge);
    edges.set(edge,segment?{edge,segment}:{edge});
  }
  return [...edges.values()];
}

export function isOccupied(sheet:SheetSpec,edge:string):boolean {
  return !!(sheet.sideFlanges?.some(s=>s.edge===edge) ||
    sheet.endCuts?.some(c=>c.edge===edge) ||
    sheet.bendDetails?.some(b=>b.kind==="curl" && (b.atStart?"start":"end")===edge));
}

export function availableSheetEdges(sheet:SheetSpec,active:string) {
  const extras=Object.keys(sheetEdgeNames).filter(e=>e!==active&&!isOccupied(sheet,e));
  return extras;
}

export function toggleSheetTarget(sheet:SheetSpec,others:SheetTarget[],edge:string,enabled:boolean) {
  const next=others.filter(target=>target.edge!==edge);
  if (enabled) next.push(transverse(edge)?{edge,segment:sheet.fixedPanel||1}:{edge});
  return next;
}

// Side picks refer to the panel ordinals BEFORE a primary flange is
// inserted. Resolve them first, then let Go maintain persistent keys and
// rule order through prepends. The whole list is one preview / undo unit.
export function sheetOperationBatch(form:SheetForm,others:SheetTarget[]=[]):SheetForm[] {
  if(!form.edge||!supportsSideFlange(form.kind)||!others.length) return [form];
  const targets=[...others.filter(s=>s.edge!==form.edge),{edge:form.edge,segment:form.segment}];
  targets.sort((a,b)=>Number(transverse(b.edge))-Number(transverse(a.edge)));
  return targets.map(({edge,segment})=>{
    const op={...form,edge};
    if (transverse(edge)) op.segment=segment;
    else delete op.segment;
    return op;
  });
}

export function changeSheetTarget(sheet:SheetSpec,form:SheetForm,others:SheetTarget[],edge:string) {
  const selected=others.find(t=>t.edge===edge);
  const sheetForm=setFormEdge(sheet,form,edge);
  if(selected?.segment) sheetForm.segment=selected.segment;
  const sheetPeers=selected && form.edge
    ? others.map(t=>t===selected ? {edge:form.edge!,segment:form.segment} : t) : others;
  return {sheetForm,sheetPeers};
}
