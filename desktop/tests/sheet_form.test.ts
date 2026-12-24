import { expect, test } from "bun:test";
import { initialSheetForm, pickedSheetEdge, sheetLengthHandle } from "../src/ui_sheet_forms";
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
