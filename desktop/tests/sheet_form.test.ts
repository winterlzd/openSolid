import { expect, test } from "bun:test";
import { initialSheetForm, sheetLengthHandle } from "../src/ui_sheet_forms";
import { availableSheetEdges,changeSheetTarget,pickedSheetEdge,setFormEdge,sheetTargets,
  sheetOperationBatch,toggleSheetTarget } from "../src/sheet_selection";
import type { FaceGroupView, SheetSpec } from "../src/mygo";

test("a terminal sheet handle follows the solved free plane, not the datum origin",()=>{
  const f={planar:true,topoId:"f1:start",normal:{x:0,y:-1,z:0},
    center:{x:9,y:-30,z:0},triStart:1,triCount:2} as FaceGroupView;
  const body={faceGroups:[f],positions:[
    -400,-200,200, -200,900,20, -20,-20,20,
    9,-30,7, 11,-30,7, 11,-30,49, 9,-30,7, 11,-30,49, 9,-30,49,
  ]};
  const length=sheetLengthHandle({kind:"miter",edge:"start",length:24},[body]);
  expect(length?.origin).toEqual({x:10,y:-6,z:28});
  expect(length?.dir).toEqual(f.normal);
  const rip=sheetLengthHandle({kind:"rip",edge:"start",length:8,at:23},[body]);
  expect(rip?.origin).toEqual({x:10,y:-30,z:23});
  expect(rip?.dir.y).toBe(1);
  expect(sheetLengthHandle({kind:"flange",edge:"end",length:24},[body])).toBeNull();
  expect(sheetLengthHandle({kind:"bend",at:12},[body])).toBeNull();
});

test("sheet defaults use a picked free end or the untrimmed opposite end",()=>{
  const sheet={width:60,thickness:2,insideRadius:1,lengths:[80,4],angles:[270],
    bendDetails:[{kind:"curl",radius:5}]} as SheetSpec;
  expect(initialSheetForm("flange",sheet).edge).toBe("start");
  expect(initialSheetForm("curl",sheet,"start")).toMatchObject({edge:"start",angle:270,radius:4,length:2});
  expect(pickedSheetEdge("e:f1:bot:0|f1:end")).toBe("end");
  expect(pickedSheetEdge("f1:start#2")).toBe("start");
  expect(pickedSheetEdge("f1:panel:2:trim:1")).toBeUndefined();
});

test("side picks follow the stable support key and never turn a hem into a side flange",()=>{
  const sheet:SheetSpec={width:60,thickness:2,insideRadius:3,kFactor:.42,lengths:[12,80,15],angles:[90,90],
    fixedPanel:2,panelKeys:[2,1,3]};
  const edge="edge:f1:bot:1|f1:cap_bot#0";
  expect(pickedSheetEdge(edge)).toBe("near");
  expect(pickedSheetEdge("edge:f1:cap_top|f1:top:0#1")).toBe("far");
  expect(pickedSheetEdge("edge:f1:cap_top|f1:start#0")).toBe("start");
  expect(pickedSheetEdge("edge:f1:cap_top|f1:top_arc:2#0")).toBeUndefined();
  const form=initialSheetForm("flange",sheet,pickedSheetEdge(edge),edge);
  expect(form).toMatchObject({kind:"flange",edge:"near",segment:1});
  expect(initialSheetForm("miter",sheet,"far")).toMatchObject({edge:"far",segment:2});
  expect(initialSheetForm("hem",sheet,"far").edge).toBe("end");
  const next=setFormEdge(sheet,form,"end");
  expect(next.segment).toBeUndefined();
  expect(form.segment).toBe(1);
  expect(setFormEdge(sheet,next,"far","edge:f1:cap_top|f1:top:2#0").segment).toBe(3);
});

test("a side flange handle uses the new terminal face, never the wider original cap",()=>{
  const f={planar:true,topoId:"f1:near",normal:{x:0,y:1,z:0},triStart:0,triCount:2} as FaceGroupView;
  const result=sheetLengthHandle({kind:"flange",edge:"near",angle:90,length:12},[{
    positions:[0,16,-5, 80,16,-5, 80,16,-3, 0,16,-5, 80,16,-3, 0,16,-3],
    faceGroups:[{...f,topoId:"f1:cap_bot",normal:{x:0,y:0,z:-1}},f],
  }]);
  expect(result?.origin).toEqual({x:40,y:4,z:-4});
  expect(result?.dir).toEqual(f.normal);
});


test("a multi-edge operation resolves both side panels before inserting a new first leg",()=>{
  const s:SheetSpec={width:64,thickness:2,insideRadius:3,kFactor:.4,lengths:[12,70],angles:[90],fixedPanel:2,panelKeys:[2,1]};
  const ids=["edge:f1:start|f1:top:1#0","edge:f1:bot:0|f1:cap_bot#0",
    "edge:f1:cap_bot|f1:top:0#0","edge:f1:cap_top|f1:top:1#0"];
  const picks=sheetTargets(s,ids);
  expect(picks).toEqual([{edge:"start"},{edge:"near",segment:2},{edge:"far",segment:1}]);
  const form=initialSheetForm("flange",s,"far",ids[3]);
  const batch=sheetOperationBatch(form,picks.slice(0,2));
  expect(batch.map(o=>[o.edge,o.segment])).toEqual([["near",2],["far",1],["start",undefined]]);
  expect(batch.every(o=>o.angle===form.angle&&o.length===form.length)).toBeTrue();
  expect(picks[0]?.edge).toBe("start");
  const swap=changeSheetTarget(s,form,picks.slice(0,2),"near");
  expect(swap.sheetForm.segment).toBe(2);
  expect(swap.sheetPeers).toMatchObject([{edge:"start"},{edge:"far",segment:1}]);
  expect(toggleSheetTarget(s,swap.sheetPeers,"far",false)).toEqual([{edge:"start"}]);
  expect(toggleSheetTarget(s,[],"near",true)).toEqual([{edge:"near",segment:2}]);
  expect(availableSheetEdges({...s,sideFlanges:[{edge:"far",panelKey:2,length:8,angle:45}]},"start")).toEqual(["end","near"]);
});
