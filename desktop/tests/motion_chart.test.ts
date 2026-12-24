import { expect, test } from "bun:test";
import type { AssemblyView, MotionSeries } from "../src/mygo";
import { curveData, initialMotor, motionNumber, motorChoices, playbackFrame } from "../src/motion_chart";

test("playback follows real time and does not stop early when samples are skipped", () => {
  expect(playbackFrame(0,2,60,false)).toEqual({index:0,done:false});
  expect(playbackFrame(1,2,60,false)).toEqual({index:30,done:false});
  expect(playbackFrame(1.999,2,60,false)).toEqual({index:59,done:false});
  expect(playbackFrame(2.44,2,60,false)).toEqual({index:60,done:true});
  expect(playbackFrame(4.5,2,60,true)).toEqual({index:15,done:false});
});

test("position plots use engineering ticks, a stable constant range and exact playhead positions",()=>{
  for(const values of [[0,5,10],[-197.38,0,88.017],[-.00000002,0,.00000002],[180,180,180]]){
    const c=curveData({quantity:"travel",position:values} as MotionSeries,"position");
    expect(c.low).toBeLessThan(c.min);
    expect(c.high).toBeGreaterThan(c.max);
    expect(c.path).not.toContain("NaN");
    expect(c.unit).toBe("mm");
    expect(c.x(1)).toBe(.5);
    expect(c.ticks.length).toBeLessThanOrEqual(5);
    if(values[0]===0)expect(c.ticks).toEqual([0,5,10]);
    if(values[1]===0)expect(c.ticks.map(motionNumber)).toContain("0");
    if(values[0]===180)expect(c.y(180)).toBeCloseTo(.5);
  }
});

test("the input selector excludes fixed members, inactive joints and linear followers",()=>{
  const pair={id:"one",kind:"belt",drive:{},refA:{componentId:"a"},refB:{componentId:"b"}};
  const asm={components:[{id:"a",fixed:true},{id:"b"}],mates:[pair,{...pair,id:"two",kind:"cam"},
    {...pair,id:"bad",drive:undefined}],joints:[]} as unknown as AssemblyView;
  expect(motorChoices(asm).map(m=>m.id)).toEqual(["one"]);
  expect(initialMotor(asm).driver).toBe("B");
  asm.components[0]!.fixed=false;
  expect(initialMotor(asm,"two").driver).toBe("A");
  asm.study={...initialMotor(asm),rpm:-19.5,fps:20};
  expect(initialMotor(asm)).toEqual(asm.study);
});
