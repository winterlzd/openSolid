import { expect,test } from "bun:test";
import { changeBends, degrees, stageBendName, stageMarkerSpots } from "../src/sheet_stage";
import type { StageBend } from "../src/mygo";

test("step through a bend table in process order without losing manual choices",()=>{
  const start=[4,2];
  const next=changeBends(start,4,"next");
  expect(next).toEqual([4,2,1]);
  expect(changeBends(next,4,"previous")).toEqual(start);
  expect(changeBends(start,4,2)).toEqual([4]);
  expect(changeBends(start,4,1)).toEqual(next);
  expect(changeBends(start,4,"all")).toEqual([4,2,1,3]);
  expect(changeBends([1,2,3,4],4,"next")).toEqual([1,2,3,4]);
  expect(changeBends(start,4,"fold")).toEqual([]);
  expect(changeBends([],4,"previous")).toEqual([]);
  expect(changeBends(start,4,5)).toEqual(start);
  expect(start).toEqual([4,2]);
});

test("keep the direction and row number of flattened transverse stock",()=>{
  const bend={index:3,kind:"miter",edge:"near",angle:0,original:-90,allowance:7.123456} as StageBend;
  expect(stageBendName(bend)).toBe("B3 近侧斜接法兰 · -90° → 0° · 展开长度 7.123 mm");
  expect(degrees(-0.0001)).toBe("0°");
  expect(degrees(-32.489)).toBe("-32.49°");
});

test("screen badges stay on their bend or yield to the bend list",()=>{
  const pts=[[24,20],[50,20],[77,20],[99,20],[50,1],[25,60],[84,80],[80,43],[NaN,20]];
  expect(stageMarkerSpots(pts.map(([x,y],i)=>({x:x!,y:y!,behind:i===6})),100,96)).toEqual([
    {x:24,y:20},null,{x:77,y:20},null,null,{x:25,y:60},null,null,null,
  ]);
  const overlay=[{left:40,right:160,top:0,bottom:30}];
  expect(stageMarkerSpots([{x:50,y:40,behind:false},{x:50,y:52,behind:false}],200,120,overlay)).toEqual([null,{x:50,y:52}]);
  const stock=Array.from({length:51},(_,i)=>({x:25+41*i,y:26,behind:false}));
  expect(stageMarkerSpots(stock,2500,96).filter(Boolean)).toHaveLength(32);
});
