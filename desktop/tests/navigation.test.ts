import { expect, test } from "bun:test";
import { mergeNavigation, viewKey, WheelNavigation } from "../src/navigation";

const keys = {key:"ArrowLeft",ctrlKey:false,metaKey:false,altKey:false,shiftKey:false};
const wheel = {deltaMode:0, deltaX:0, deltaY:80, shiftKey:false, ctrlKey:false};

test("arrows rotate relative to the screen, modifiers pan, roll or turn a quarter", () => {
  const nav = (opt:Partial<typeof keys>) => viewKey({...keys,...opt},30,1200,800);
  expect(nav({})).toEqual({kind:"rotate",x:-0,y:Math.PI/6,z:0});
  expect(nav({key:"ArrowDown",shiftKey:true})).toEqual({kind:"rotate",x:-Math.PI/2,y:-0,z:0});
  expect(nav({ctrlKey:true})).toEqual({kind:"pan",dx:-60,dy:0});
  expect(nav({key:"ArrowDown",metaKey:true})).toEqual({kind:"pan",dx:0,dy:40});
  expect(nav({altKey:true})).toEqual({kind:"rotate",x:0,y:0,z:-Math.PI/6});
  expect(nav({key:"ArrowUp",altKey:true})).toBeNull();
  expect(nav({key:"z",ctrlKey:true})).toBeNull();
  expect(nav({key:"Z",shiftKey:true})).toEqual({kind:"zoom",x:600,y:400,logDistance:-Math.log(1.25)});
});

test("wheel notches, accelerated shift-wheel, two-finger pan and native pinch are distinct", () => {
  const nav = new WheelNavigation();
  const event = (opts:Partial<typeof wheel>,now=0,reverse=false) => nav.wheel({...wheel,...opts},now,20,40,reverse);
  const zoom = (v:number) => ({kind:"zoom",x:20,y:40,logDistance:v});
  expect(event({})).toEqual(zoom(80*.0014));
  expect(event({deltaY:5,deltaMode:1},1,true)).toEqual(zoom(-90*.0014));
  expect(event({deltaX:20})).toEqual({kind:"pan",dx:-20,dy:-80});
  expect(event({deltaX:0},90)?.kind).toBe("pan");
  expect(event({deltaX:0},160)?.kind).toBe("zoom");
  expect(event({deltaX:80,deltaY:0,shiftKey:true})).toEqual(zoom(80*.0014*3));
  expect(event({shiftKey:true})).toEqual(zoom(80*.0014*3));
  expect(event({ctrlKey:true},161,true)).toEqual(zoom(80*.0085));
  nav.beginPinch(1);
  expect(nav.pinch(0,20,40)).toBeNull();
  expect(nav.pinch(1.25,20,40)).toEqual(zoom(Math.log(.8)));
  expect(event({ctrlKey:true})).toBeNull();
  expect(nav.pinch(2,20,40)).toEqual(zoom(Math.log(.625)));
  nav.reset();
  expect(nav.pinch(3,20,40)).toBeNull();
  expect(event({})).toEqual(zoom(80*.0014));
});

test("events on the same anchor cost one raycast per frame", () => {
  const a = {kind:"zoom" as const,x:5,y:20,logDistance:-.25};
  const p = {kind:"pan" as const,dx:30,dy:-6};
  expect(mergeNavigation(a,a)).toEqual({...a,logDistance:-.5});
  expect(mergeNavigation(p,p)).toEqual({kind:"pan",dx:60,dy:-12});
  expect(mergeNavigation(a,p)).toBeNull();
  expect(mergeNavigation(a,{...a,y:22})).toBeNull();
  expect(mergeNavigation(a,{...a,logDistance:.5})).toBeNull();
});
