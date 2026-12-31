import { expect, test } from "bun:test";
import {
  axisFieldPatch, axisFields, axisHint, axisInput, axisPick, axisPreviewSpan, newAxisDraft, patternAxes, patternAxisPatch,
} from "../src/ref_axis";
import type { DatumView, RefAxisView, RefPlaneView } from "../src/mygo";
import type { SelectionItem } from "../src/viewport";

const zero = {x:0, y:0, z:0};
const z = {...zero, z:1};
const point = (id: string): SelectionItem => ({kind:"refPoint", id});
const plane = (id: string): SelectionItem => ({kind:"plane", id, planeKey:id});
const snap = { docId:"A", revision:14,
  datums: [
    {kind:"refFrame", id:"cs"}, {kind:"refPoint", id:"lost", error:"dangling"},
    {kind:"refPoint", id:"p1", name:"P1"}, {kind:"refPoint", id:"p2", name:"P2", hidden:true},
  ] as DatumView[],
  refPlanes: [{id:"rp1", name:"Base"}, {id:"rp2", name:"Invalid", error:"lost"}] as RefPlaneView[],
};

test("axis methods respect explicit point order, selections and saved references", () => {
  expect(newAxisDraft({docId:"A",revision:14},[]).method).toBe("twoPlane");
  expect(axisInput(newAxisDraft(snap,[])).pointIds).toEqual(["p1","p2"]);
  expect(axisInput(newAxisDraft(snap,[point("p2"),point("p1")])).pointIds).toEqual(["p2","p1"]);
  const normal = newAxisDraft(snap,[point("p2"),plane("rp1")]);
  expect(axisInput(normal)).toMatchObject({pointIds:["p2"],plane1:"rp1",kind:"pointNormal"});
  const planes = newAxisDraft(snap,[plane("Top")]);
  expect(axisInput({...planes,...axisPick(planes,plane("Left"))})).toMatchObject({plane1:"Top",plane2:"Left"});
  const saved: RefAxisView = { id:"ra1", name:"A", origin:{...zero,x:2}, dir:z,
    input:{ kind:"pointNormal", name:"A", origin:zero, dir:zero, pointIds:["p3"], plane1:"Right", flip:true }};
  const d = newAxisDraft(snap,[plane("Front")],saved);
  expect(axisInput(d)).toEqual({...saved.input,id:"ra1"});
  const fields = axisFields(d,snap,"MMGS");
  expect(fields.find(f=>f.key==="axisPoint1")?.choices?.map(c=>c.id)).toEqual(["p3","p1","p2"]);
  const ids = fields.find(f=>f.key==="axisPlane1")?.choices?.map(c=>c.id);
  expect(ids).toContain("Right");
  expect(ids).toContain("rp1");
  expect(ids).not.toContain("rp2");
});

test("axis picks and method changes clear all inactive sources", () => {
  const d = newAxisDraft(snap,[]);
  const first = {...d,...axisPick(d,point("p2"))};
  const pair = {...first,...axisPick(first,point("p1")),flip:true};
  expect(axisInput(pair).pointIds).toEqual(["p2","p1"]);
  expect(axisPick(pair,plane("Front"))).toBeUndefined();
  const line = {...pair,...axisFieldPatch(pair,"axisMethod","edge")};
  const edge = {...line,...axisPick(line,{kind:"edge",topoId:"E:1",id:"other"})};
  const input = axisInput(edge);
  expect(input.edgeId).toBe("E:1");
  expect(input.pointIds).toBeUndefined();
  expect(input.flip).toBeUndefined();
  const planes = {...edge,...axisFieldPatch(edge,"axisMethod","twoPlane")};
  expect(axisInput(planes).edgeId).toBeUndefined();
  expect(axisInput(planes)).toMatchObject({plane1:"Front",plane2:"Top",origin:zero,dir:zero});
  expect(axisFieldPatch(planes,"axisMethod","toString")).toEqual({});
  expect(axisFieldPatch(planes,"id","another-axis")).toEqual({});
});

test("only fixed axis origin uses the length unit and edits preserve the other coordinates", () => {
  const d = {...newAxisDraft(snap,[]),method:"dir" as const};
  const inches = {...d,...axisFieldPatch(d,"axisOx",1,"IPS")};
  const meters = {...inches,...axisFieldPatch(inches,"axisOy",0.5,"MKS")};
  const dir = {...meters,...axisFieldPatch(meters,"axisDy",-0.5,"MKS")};
  expect(axisInput(dir)).toMatchObject({origin:{x:25.4,y:500,z:0},dir:{x:0,y:-0.5,z:1}});
  expect(axisFields(dir,snap,"IPS").find(f=>f.key==="axisOx")?.value).toBe(1);
  const linked = {...dir,...axisFieldPatch(dir,"axisMethod","pointNormal")};
  expect(axisInput(linked)).toMatchObject({origin:zero,dir:zero,pointIds:["p1"],plane1:"Front"});
});

test("the axis preview reaches the second point on the correct side when reversed", () => {
  const draft = newAxisDraft(snap,[point("p2"),point("p1")]);
  expect(axisHint({...draft,flip:true})).toContain("背离");
  expect(axisHint({...draft,method:"pointNormal",flip:true})).toContain("相反");
  const input = axisInput(draft);
  const origin = {x:1e7,y:4,z:5};
  const datums = [
    {kind:"refPoint",id:"p2",pos:origin},
    {kind:"refPoint",id:"p1",pos:{x:1e7+3,y:8,z:17},hidden:true},
  ] as DatumView[];
  const row = {id:"A",name:"Test",origin,dir:{x:3/13,y:4/13,z:12/13},input};
  expect(axisPreviewSpan(row,datums)).toBe(13);
  expect(axisPreviewSpan({...row,input:{...input,flip:true}},datums)).toBe(-13);
  expect(axisPreviewSpan({...row,input:{...input,kind:"pointNormal"}},datums)).toBe(0);
  expect(axisPreviewSpan(row,[datums[0]!])).toBe(0);
  expect(axisPreviewSpan(row,[{...datums[1]!,error:"lost"}])).toBe(0);
});

test("the circular pattern picker includes hidden but valid axes and retains unavailable IDs", () => {
  const row = { id:"ra1", name:"Main", origin:zero, dir:z, hidden:true };
  const part = { refAxes:[row,{...row,id:"broken",error:"lost"}] };
  expect(patternAxes(part)).toEqual([{id:"ra1",label:"Main"}]);
  expect(patternAxes(part,"gone")[0]?.id).toBe("gone");
  expect(patternAxisPatch("ra1")).toEqual({refAxisId:"ra1",axisRef:undefined,axisEntityId:""});
  expect(patternAxisPatch("y")).toEqual({axis:"y",refAxisId:undefined,axisRef:undefined,axisEntityId:""});
});

test("vertex axes keep endpoint order and clear transient picks when switching methods", () => {
  const edge = {topoId:"edge:1",a:{...zero,z:12},b:zero};
  const first: SelectionItem = {kind:"vertex",id:"v1",point:edge.a,edgeRef:{...edge,endpoint:"start"}};
  const second: SelectionItem = {kind:"vertex",id:"v2",point:edge.b,edgeRef:{...edge,endpoint:"end"}};
  const single = newAxisDraft(snap,[first]);
  expect(single.method).toBe("vertexPair");
  expect(single.activeSlot).toBe(1);
  expect(axisInput(single).vertexPicks).toBeUndefined();
  expect(axisPick(single,{...second,edgeRef:edge})).toBeUndefined();
  const filled = {...single,...axisPick(single,second)};
  const input = axisInput(filled);
  expect(input.vertexPicks).toEqual([first.edgeRef,second.edgeRef]);
  expect(input.pointIds).toBeUndefined();
  expect(axisPreviewSpan({id:"",name:"",origin:edge.a,dir:{...zero,z:-1},input})).toBe(12);
  expect(axisFields(filled,snap,"MMGS").map(r=>r.key)).toEqual(["name","axisMethod","axisVertex","flip"]);
  const opposite = newAxisDraft(snap,[second,first]);
  expect(axisInput(opposite).vertexPicks).toEqual([second.edgeRef,first.edgeRef]);
  expect(axisInput({...opposite,method:"dir"})).toMatchObject({origin:zero,dir:{...zero,z:12}});
  expect(axisInput({...opposite,method:"pointPair"}).vertexPicks).toBeUndefined();
  expect(axisInput(newAxisDraft(snap,[first,{...second,edgeRef:undefined}])).vertexPicks).toBeUndefined();
  expect(axisFieldPatch(filled,"axisVertex","1")).toEqual({activeSlot:1});
  expect(axisFieldPatch(filled,"axisVertex","2")).toEqual({});
});
