import { expect, test } from "bun:test";
import { newPlaneDraft, planeInput, planePick, switchPlaneMethod, validPlaneNumbers } from "../src/ref_plane";
import type { RefPlaneInput } from "../src/mygo";
import type { SelectionItem } from "../src/viewport";

const snap = { docId: "part", revision: 6 };
const point = (id: string): SelectionItem => ({kind:"refPoint",id});
const plane = (planeKey: string): SelectionItem => ({kind:"plane",id:planeKey,planeKey});
const zero = {x:0,y:0,z:0};
const face = {point:zero, normal:{...zero,z:1}};
const saved: RefPlaneInput = { id:"rp", name:"A", kind:"offset", base:"Left", offset:-2, angle:0, origin:zero, normal:zero };

test("plane preselection preserves constructive order and handles missing slots", () => {
  const parallel = newPlaneDraft(snap,[point("q"),plane("Top")]);
  expect(parallel.method).toBe("parallel");
  expect(planeInput(parallel)).toMatchObject({kind:"offset",base:"Top",pointIds:["q"],offset:0,count:1});
  const d = newPlaneDraft(snap,[point("c"),point("a")]);
  expect(planeInput(d).pointIds).toEqual(["c","a",""]);
  const complete = { ...d, ...planePick(d,point("b")) };
  expect(planeInput(complete)).toMatchObject({kind:"threePoint",base:"",pointIds:["c","a","b"]});
  expect(planePick(complete,plane("Top"))).toBeUndefined();
  const picked = newPlaneDraft(snap,[{ kind:"face", id:"f", topoId:"A:cap", faceRef:face },point("p")]);
  expect(planeInput(picked)).toMatchObject({base:"",baseFace:{...face,topoId:"A:cap"},pointIds:["p"]});
});

test("method changes discard inactive links, zero and negative offsets are valid", () => {
  const d = newPlaneDraft(snap,[plane("Front"),plane("rp2")]);
  expect(planeInput(d)).toMatchObject({kind:"midplane",base:"Front",secondId:"rp2"});
  const angle = {...d,...switchPlaneMethod(d,"angle")};
  const edge = {a:zero,b:{...zero,x:5},topoId:"e:1"};
  const tilted = {...angle,...planePick(angle,{kind:"edge",id:"e",edgeRef:edge})};
  expect(planeInput(tilted).axisRef).toEqual(edge);
  expect(planeInput(tilted).secondId).toBeUndefined();
  const anchor = {...tilted,...switchPlaneMethod(tilted,"parallel"), pointIds:["a"]};
  expect(planeInput(anchor)).toMatchObject({kind:"offset",offset:0,pointIds:["a"]});
  expect(planeInput(anchor).axisRef).toBeUndefined();
  const plain = {...anchor,...switchPlaneMethod(anchor,"offset"),offset:-2,count:4};
  expect(planeInput(plain).pointIds).toBeUndefined();
  expect(validPlaneNumbers(plain)).toBe(true);
  for (const count of [0,1.2,11,NaN]) expect(validPlaneNumbers({...plain,count})).toBe(false);
  expect(validPlaneNumbers({...plain,offset:NaN})).toBe(false);
});

test("editing a plane restores saved support, never a previous selection", () => {
  const d = newPlaneDraft(snap,[point("other"),plane("Top")],{...saved,pointIds:["old"],flip:true});
  expect(d.method).toBe("parallel");
  expect(planePick(d,plane("rp"))).toBeUndefined();
  expect(planeInput({...d,count:3})).toMatchObject({...saved,pointIds:["old"],flip:true,count:1});
  const pts = [zero,{...zero,x:1},{...zero,y:1}];
  const fixed = newPlaneDraft(snap,[],{...saved,kind:"threePoint",base:"",points:pts,offset:0});
  expect(fixed.method).toBe("fixedThree");
  expect(planeInput(fixed).points).toEqual(pts);
  fixed.points[0]!.x = 3;
  expect(pts[0]!.x).toBe(0);
  const normal = newPlaneDraft(snap,[],{...saved,kind:"normal",base:"",points:pts.slice(1),offset:0});
  expect(planeInput(normal)).toMatchObject({kind:"normal",origin:pts[1],normal:pts[2]});
  expect(planeInput(normal).points).toBeUndefined();
});
