import { test, expect } from "bun:test";
import { camBands, camPlot, nearestCamPoint, setCamLaw } from "../src/cam_chart";
import { transmissionFields } from "../src/ui_transmission";
import type { AssemblyView, CamDiagram, TransmissionSpec } from "../src/mygo";
import type { MateDraft } from "../src/ui_assembly";

const cycle:CamDiagram={
  degrees:180,period:1,peakAcceleration:12,peakSpeed:3,law:"harmonic",accelerationJump:true,
  points:[0,1,2,80,90,180].map((angle,i)=>({
    angle,time:angle/180,phase:["rise","rise","dwell","return","rest","rise"][i]!,
    acceleration:[12,0,0,-9,0,12][i]!,speed:[0,3,0,0,0,0][i]!,
    incomingAcceleration:i===2?-12:undefined,travel:[0,-2,-4,-4,0,0][i]!,
  }))
};

test("cam cursor and phase bands use true shaft angles, even across short ramps",()=>{
  const nearest=(a:number)=>nearestCamPoint(cycle.points,a);
  expect([-.01,.2,.9,2,10,41,60,79.8,179,200].map(nearest)).toEqual([0,0,1,2,2,3,3,3,5,5]);
  expect(camBands(cycle)).toEqual([
    {phase:"rise",start:0,end:2},{phase:"dwell",start:2,end:80},
    {phase:"return",start:80,end:90},{phase:"rest",start:90,end:180}
  ]);
  const a=camPlot("acceleration",cycle);
  expect(a.path).toContain("L11.1111 95.0000V50.0000");
  expect(a.y(0)).toBe(50);
  const b=camPlot("acceleration",cycle,{...cycle,peakAcceleration:24});
  expect(b.y(12)).toBe(27.5);
  expect(b.reference).toBeDefined();
  const t=camPlot("travel",cycle);
  expect(t.high).toBe(0);
  expect(t.low).toBe(-4);
  expect(t.path).not.toContain("V");
});

test("transmission fields isolate the cam law from dimensions, preserve defaults and do not mutate snapshots",()=>{
  const a={components:[]} as unknown as AssemblyView;
  const spec:TransmissionSpec={lift:8,diameterA:0,lobes:0,riseDeg:0,returnDeg:0,camLaw:"poly4567"};
  const draft={refs:[],kind:"cam",transmission:spec,flip:true} as unknown as MateDraft;
  const {fields,actions,choices}=transmissionFields(a,draft,"IPS");
  expect(fields.camLaw).toBe("poly4567");
  expect(fields.transmission).toEqual({lift:8,lobes:1,riseDeg:180,dwellDeg:0,returnDeg:180,phaseDeg:0});
  expect(actions.some(a=>a.id==="camCurve")).toBeTrue();
  expect(choices.camLaw?.length).toBe(4);
  const classic=setCamLaw(spec,"harmonic");
  expect("camLaw" in classic).toBeFalse();
  expect(spec.camLaw).toBe("poly4567");
  const belt=transmissionFields(a,{...draft,kind:"belt",transmission:{diameterA:10,diameterB:20}},"MMGS");
  expect(belt.choices.camLaw).toBeUndefined();
  expect(belt.actions.some(a=>a.id==="camCurve")).toBeFalse();
});
