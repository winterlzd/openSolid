import { expect, test } from "bun:test";
import { Plane, Vector3 } from "three";
import type { FeatureInput, Snapshot } from "../src/mygo";
import { defaultDraft } from "../src/ui";
import { starterNet, setPoleValue, starterGrid, resizeGrid } from "../src/ui_nurbs";
import { pickControl } from "../src/surface_controls";
import { activeFeatureCommand, surfaceDraft, surfaceInput, surfaceUnavailable } from "../src/ui_surface";

const empty = {docType:"part",sketches:[],features:[],surfaces:[],bodies:[]} as unknown as Snapshot;

test("NURBS uses a world-space control net without inherited support or profile",()=>{
  expect(surfaceUnavailable(empty,"surface:nurbs")).toBe("");
  expect(surfaceUnavailable({...empty,docType:"assembly"},"surface:nurbs")).toBeTruthy();
  const params=surfaceDraft(empty,"surface:nurbs",["plane:Front","sketch:last"]);
  const d={...defaultDraft(params.kind!,null,empty),...params};
  const input=surfaceInput(d,d as FeatureInput);
  expect(activeFeatureCommand(input.kind,input.op!)).toBe("surface:nurbs");
  expect(input.net?.points.length).toBe(4);
  expect(input.op).toBe("surface");
  expect(input.sketchId).toBe("");
  expect(input.profileSketchIds).toEqual([]);
  expect(input.merge).toBeFalse();
  expect(surfaceInput({...d,kind:"surfaceFill",sketchId:"s"},input).net).toBeUndefined();
});

test("pole edits isolate coordinates and preserve untouched rational weights",()=>{
  const net=starterNet("circle");
  const changed=setPoleValue(net,1,1,2,39.123456789);
  const adjusted=setPoleValue(changed,1,1,3,.52);
  expect(net.points[1]![1]).toEqual([36,36,48,Math.SQRT1_2]);
  expect(changed.points[1]![1]).toEqual([36,36,39.123456789,Math.SQRT1_2]);
  expect(adjusted.points[1]![1]).toEqual([36,36,39.123456789,.52]);
  expect(adjusted.points[0]).toBe(net.points[0]);
});

test("projected pole picks preserve camera depth, clipping and precision",()=>{
  const net={points:[[[1,1,2.456789],[21,1,3]],[[1,1,-2],[21,21,0]]],u:0,v:0,axis:2};
  const project=(p:Vector3)=>({x:p.x,y:p.y,behind:false,ndcZ:p.z/10});
  const a=pickControl(net,2,1,project);
  expect([a?.u,a?.v]).toEqual([0,1]);
  expect(a?.spec.origin).toEqual(new Vector3(1,1,0));
  const b=pickControl(net,2,1,project,new Plane(new Vector3(0,0,1),0));
  expect([b?.u,b?.v,b?.startVal]).toEqual([0,0,2.456789]);
  expect(b?.spec.dir).toEqual(new Vector3(0,0,1));
  expect(pickControl(net,11,11,project)).toBeNull();
  expect(pickControl(net,1,1,p=>({...project(p),behind:true}))).toBeNull();
});

test("network input uses either a free point grid or ordered sketch families",()=>{
  expect(surfaceUnavailable(empty,"surface:network")).toBe("");
  const ids=["P","A","X","T","C","H"];
  const doc={...empty,sketches:ids.map(id=>({id}))} as Snapshot;
  const grid=surfaceDraft(doc,"surface:network",["sketch:T","plane:Front"]);
  const draft={...defaultDraft(grid.kind!,null,doc),...grid};
  const points=surfaceInput({...draft,profileSketchIds:ids},draft as FeatureInput);
  expect(points.network?.points).toEqual(starterGrid().points);
  expect(points.sketchId).toBe("");
  expect(points.profileSketchIds).toEqual([]);
  expect(points.net).toBeUndefined();
  const selection=[...ids].reverse();
  const curves=surfaceDraft(doc,"surface:network",selection.map(id=>"sketch:"+id));
  const input=surfaceInput({...draft,...curves},draft as FeatureInput);
  expect(input.profileSketchIds).toEqual(selection);
  expect(input.network).toEqual({uCount:3});
  expect(input.kind).toBe("surfaceBoundary");
  expect(surfaceInput({...draft,kind:"surfaceFill",sketchId:"X"},points).network).toBeUndefined();
});

test("grid editing inserts coordinate midpoints on both axes and preserves snapshots",()=>{
  const src=starterGrid().points;
  const row=resizeGrid(src,"V",2,true);
  const col=resizeGrid(row,"U",0,true);
  expect(src).toEqual(starterGrid().points);
  expect(col[2]![1]).toEqual([-20,15,5.5]);
  expect(resizeGrid(resizeGrid(col,"V",2,false),"U",1,false)).toEqual(src);
  const two=resizeGrid(src,"U",1,false);
  expect(resizeGrid(two,"U",1,false)).toBe(two);
  let max=src;
  for(let i=3;i<8;i++) max=resizeGrid(max,"V",0,true);
  expect(resizeGrid(max,"V",0,true)).toBe(max);
});
