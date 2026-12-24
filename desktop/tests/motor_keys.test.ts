import { expect, test } from "bun:test";
import type { AssemblyView } from "../src/mygo";
import { initialMotor } from "../src/motion_chart";
import { insertMotorKey, maxKeys, motorKeyError, motorPattern, motorTurns, moveMotorKey, readMotorKeys, rescaleKeys } from "../src/motor_keys";

test("a keyframe schedule can be edited without retaining the snapshot", () => {
  const keys=motorPattern(2);
  const a={components:[{id:"a"},{id:"b"}],mates:[{id:"drive",kind:"gear",drive:{},
    refA:{componentId:"a"},refB:{componentId:"b"}}],study:{mateId:"drive",driver:"A",profile:"keyframes",rpm:30,duration:2,fps:8,keys}} as unknown as AssemblyView;
  const draft=initialMotor(a);
  draft.keys![1]!.percent=-100;
  expect(keys[1]!.percent).toBe(100);
  expect(()=>readMotorKeys([{time:0,percent:null}])).toThrow();
});

test("inserting a midpoint preserves travel under linear speed interpolation", () => {
  for(const duration of [.05,1.1,2,2.19,8,600]) {
    for(const name of ["ramp","reverse","dwell"] as const) {
      const keys=motorPattern(duration,name);
      expect(motorKeyError(keys,duration)).toBe("");
      for(let i=0;i<keys.length-1;i++){
        const subdivided=insertMotorKey(keys,i);
        expect(subdivided.length).toBe(keys.length+1);
        expect(motorTurns(subdivided,-37)).toBeCloseTo(motorTurns(keys,-37),8);
      }
    }
  }
  expect(motorTurns(motorPattern(2),30)).toBe(.75);
  expect(motorTurns(motorPattern(2,"dwell"),30)).toBeCloseTo(0,12);
  expect(motorTurns(motorPattern(2,"reverse"),-30)).toBe(-.25);
});

test("rescale follows a valid duration without losing the curve on an empty input", () => {
  const original=motorPattern(2,"reverse");
  expect(rescaleKeys(original,NaN)).toBe(original);
  expect(rescaleKeys(original,0)).toBe(original);
  expect(rescaleKeys(original,750)).toBe(original);
  expect(rescaleKeys(original,3)).toEqual(motorPattern(3,"reverse"));
  expect(rescaleKeys(original,.055).at(-1)!.time).toBe(.055);
  expect(original.at(-1)!.time).toBe(2);
});

test("endpoint locks, saturation, ordering and limits match the solver", () => {
  const keys=motorPattern(2);
  expect(moveMotorKey(keys,0,1,110)).toEqual({time:0,percent:100});
  expect(moveMotorKey(keys,3,-1,-110)).toEqual({time:2,percent:-100});
  expect(moveMotorKey(keys,1,3,50).time).toBeCloseTo(1.4999,10);
  expect(moveMotorKey(keys,1,-.5,50).time).toBe(.0001);
  expect(insertMotorKey(keys,1,{time:1.5,percent:50})).toBe(keys);
  const crowded=Array.from({length:maxKeys},(_,i)=>({time:i,percent:1}));
  expect(insertMotorKey(crowded,3)).toBe(crowded);
  const invalid = [
    [...crowded,{time:maxKeys,percent:1}],
    keys.map(k=>({...k,percent:0})),
    [{time:0,percent:-1},{time:.00009,percent:5},{time:2,percent:101}],
    [{time:0,percent:5},{time:2,percent:NaN}],
    [{time:0,percent:60},{time:NaN,percent:-60}],
    [{time:0,percent:60},{time:2,percent:100.001}],
    [{time:0,percent:60},{time:1,percent:99}],
  ];
  for(const bad of invalid)expect(motorKeyError(bad,2)).not.toBe("");
});
