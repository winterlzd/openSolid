import { test, expect } from "bun:test";
import { autoLabel, dimensionLines, labelAt, labelOffset } from "../src/pmi_layout";

test("annotation displacements use paper up and scale with zoom",()=>{
  const p={x:30,y:28}, q={x:70,y:8};
  const mm=labelOffset(q,p,.5);
  expect(mm).toEqual({x:20,y:10});
  expect(labelAt(p,mm,.5)).toEqual(q);
  expect(labelAt(p,mm,.25)).toEqual({x:110,y:-12});
});

test("linear, round and end-on dimensions stay finite and clear of occupied labels",()=>{
  const a={x:150,y:180}, b={x:220,y:180};
  for (const radial of [true,false]) {
    const pos=autoLabel(a,b,radial,76,20,640,420,[]);
    const p=autoLabel(a,b,radial,76,20,640,420,[{left:pos.x-38,right:pos.x+38,top:pos.y-10,bottom:pos.y+10}]);
    expect(Math.abs(pos.x-p.x)>=76 || Math.abs(pos.y-p.y)>=20).toBe(true);
    expect(dimensionLines(a,b,p,radial)).not.toMatch(/NaN|Infinity/);
    expect(dimensionLines(a,a,p,radial)).not.toMatch(/NaN|Infinity/);
  }
});

test("hole dimensions use the projected silhouette and fall back when zoomed in",()=>{
  const a={x:300,y:200}, b={x:380,y:200};
  const stock=[{x:170,y:115},{x:470,y:115},{x:470,y:315},{x:170,y:315}];
  for(const radial of [true,false]){
    const p=autoLabel(a,b,radial,74,20,640,440,[],false,stock);
    expect(p.x+37<170||p.x-37>470||p.y+10<115||p.y-10>315).toBe(true);
    const q=autoLabel(a,b,radial,74,20,640,440,[],false,[{x:-800,y:-800},{x:1700,y:1700},{x:-800,y:1700},{x:1700,y:-800}]);
    expect(q.x>=37&&q.x<=603&&q.y>=10&&q.y<=430).toBe(true);
  }
});

test("a previous extension line cannot pass through the new label",()=>{
  const a={x:200,y:200}, b={x:400,y:200};
  const p=autoLabel(a,b,false,80,20,600,400,[]);
  const q=autoLabel(a,b,false,80,20,600,400,[],false,[],[[{x:250,y:p.y},{x:420,y:p.y}]]);
  expect(Math.abs(q.y-p.y)).toBeGreaterThan(10);
});
