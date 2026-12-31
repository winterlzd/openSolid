import { expect, test } from "bun:test";
import { nativePlaneFields, nativePlanePatch } from "../src/native_ref_plane";
import { newPlaneDraft, planeInput, type PlaneDraft } from "../src/ref_plane";
import type { Snapshot } from "../src/mygo";

const snap = {
  docId:"p", revision:7,
  refPlanes:[{id:"rp2",name:"A"},{id:"rp3",name:"A"},{id:"bad",name:"B",error:"lost"}],
  refAxes:[{id:"ra1",name:"A",hidden:true},{id:"ra2",name:"B",error:"lost"}],
  datums:[{kind:"refPoint",id:"p1",name:"A"},{kind:"refFrame",id:"cs1",name:"Frame"}],
} as unknown as Snapshot;
const patch = (d:PlaneDraft,key:string,v:unknown) => ({...d,...nativePlanePatch(d,key,v,"IPS")});
const ui = (d:PlaneDraft) => nativePlaneFields(d,snap,"IPS");

test("native plane options keep model references stable and exclude protected fields", () => {
  const base = newPlaneDraft(snap,[]);
  const doc = ui(base);
  expect(doc.fields).toEqual({name:"",planeMethod:"offset",planeBase:"Front",planeOffset:20/25.4,planeCount:1,flip:false});
  expect(doc.choices.planeMethod).toHaveLength(7);
  expect(doc.choices.planeBase?.slice(-2).map(it=>it.id)).toEqual(["rp2","rp3"]);
  const moved = patch(patch(patch(base,"planeMethod","parallel"),"planePoint1","p1"),"planeOffset",.5);
  expect(planeInput(moved)).toMatchObject({pointIds:["p1"],kind:"offset",offset:12.7});
  const saved = ui({...moved,id:"rp2",pointIds:["deleted"]});
  expect(saved.fields.planeCount).toBeUndefined();
  expect(saved.choices.planePoint1?.map(it=>it.id)).toEqual(["deleted","p1"]);
  expect(saved.choices.planeBase?.some(it=>it.id==="rp2")).toBe(false);
  expect(nativePlanePatch(moved,"revision",12,"MMGS")).toEqual({});
  expect(nativePlanePatch(moved,"id","wrong","MMGS")).toEqual({});
});

test("native plane methods never export hidden remnants of a prior construction", () => {
  const base = newPlaneDraft(snap,[{kind:"refPoint",id:"p1"}]);
  const rotated = patch(patch(patch(base,"planeMethod","angle"),"planeAxis","ra1"),"planeAngle",-45);
  expect(ui(rotated).choices.planeAxis?.map(it=>it.id)).toEqual(["","ra1"]);
  expect(planeInput(rotated)).toMatchObject({kind:"angle",secondId:"ra1",angle:-45});
  expect(planeInput(rotated).pointIds).toBeUndefined();
  const mid = patch(patch(rotated,"planeMethod","midplane"),"planeSecond","rp3");
  expect(planeInput(mid)).toMatchObject({secondId:"rp3",flip:false});
  expect(ui(mid).fields.flip).toBeUndefined();
  const fixed = patch(patch(mid,"planeMethod","fixedThree"),"planeCz",.5);
  expect(planeInput(fixed).points?.[2]?.z).toBe(12.7);
  expect(planeInput(fixed).secondId).toBeUndefined();
  const normal = patch(patch(patch(fixed,"planeMethod","normal"),"axisOx",1),"planeNy",-1);
  expect(planeInput(normal)).toMatchObject({origin:{x:25.4,y:0,z:0},normal:{x:0,y:-1,z:1}});
  expect(ui(normal).fields).toMatchObject({axisOx:1,planeNy:-1});
});
