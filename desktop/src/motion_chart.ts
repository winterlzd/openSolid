import type { AssemblyView, MotionResult, MotionSeries } from "./mygo";
import { readMotorKeys, type MotorSettings } from "./motor_keys";

export type MotionMetric = "position" | "speed" | "acceleration";
export const motorProfiles = [
  {id:"constant", label:"恒速"},
  {id:"smooth", label:"平滑启停"},
  {id:"oscillate", label:"往复一周期"},
  {id:"keyframes", label:"分段速度"},
];

export function motorChoices(assembly: AssemblyView) {
  const members = new Map([...assembly.components, ...assembly.leaves ?? []].map(c => [c.id,c]));
  return [...assembly.mates, ...assembly.joints ?? []].flatMap(m => {
    if (!m.drive) return [];
    const linear = m.kind === "rack" || m.kind === "cam";
    const parts = "refA" in m ? [m.refA.componentId, m.refB.componentId] : m.members;
    const options = (linear ? ["A"] : ["A","B"]).flatMap((id,i) => {
      const c = members.get(parts?.[i] ?? "");
      // Flexible leaf constraints can lock an occurrence independently.
      if (c?.fixed && !c.movableMember) return [];
      return [{id,label:c ? `${id}　${c.name}` : id}];
    });
    return options.length ? [{id:m.id,label:m.name,options}] : [];
  });
}

export function initialMotor(assembly: AssemblyView, selected?: string): MotorSettings {
  const choices = motorChoices(assembly);
  const saved = assembly.study;
  const choice = choices.find(c => c.id === (selected || saved?.mateId)) ?? choices[0];
  if (!choice) throw new Error("请先建立有效的机械配合，并解除输入端固定");
  const driver = saved?.mateId === choice.id && choice.options.some(o => o.id === saved.driver)
    ? saved.driver : choice.options[0]!.id;
  const { keys, ...fields } = saved ?? {};
  const spec: MotorSettings = { rpm:30, duration:2, fps:30, profile:"constant", ...fields, mateId:choice.id, driver };
  if (keys) spec.keys = readMotorKeys(keys);
  return spec;
}

export function seriesLabel(s: MotionSeries) {
  if (s.quantity === "motor") return "马达 · 输入转角";
  return s.name + " · " + (s.quantity === "travel" ? "行程" : s.quantity === "angleA" ? "A 转角" : "B 转角");
}

export const motionNumber = (n:number) => String(Math.abs(n) < 1e-7 ? 0 : Number(n.toPrecision(5)));

export function defaultSeries(r: MotionResult) {
  for (let i=r.series.length-1; i>=0; i--) {
    const c=r.series[i]!;
    if (c.quantity === "travel" && Math.max(...c.position)-Math.min(...c.position)>1e-7) return i;
  }
  const output = r.series.findIndex(c => c.mateId === r.study.mateId &&
    c.quantity === (r.study.driver === "A" ? "angleB" : "angleA"));
  return Math.max(0,output);
}

// Labels and ticks share the exact same range as the path and playhead.
// Use an explicit band around a constant signal instead of amplifying
// numerical differentiation noise in a steady-speed mechanism.
export function curveData(s: MotionSeries, metric: MotionMetric) {
  const values = s[metric];
  const min = Math.min(...values), max = Math.max(...values);
  const unit = (s.quantity === "travel" ? "mm" : "°") +
    (metric === "position" ? "" : metric === "speed" ? "/s" : "/s²");
  const constant = max-min < 1e-7*Math.max(1,Math.abs(min),Math.abs(max));
  const span = constant ? Math.max(1,Math.abs(max)*.1) : max-min;
  const base = 10 ** Math.floor(Math.log10(span/2));
  const step = [1,2,2.5,5,10].map(n=>n*base).find(n=>n >= span/2 - 1e-10*span) ?? base*10;
  const center = constant ? Math.round(max/step)*step : 0;
  const lowTick = constant ? center-step : Math.floor(min/step+1e-7)*step;
  const highTick = constant ? center+step : Math.ceil(max/step-1e-7)*step;
  const low = lowTick-span*.065, high = highTick+span*.065;
  const ticks=Array.from({length:Math.round((highTick-lowTick)/step)+1},(_,i)=>lowTick+i*step);
  const x = (i:number) => i / (values.length-1);
  const y = (n:number) => (high-n)/(high-low);
  const path = values.map((n,i) => `${i ? "L" : "M"}${(x(i)*1000).toFixed(2)} ${(y(n)*100).toFixed(3)}`).join("");
  return {values,min,max,low,high,unit,x,y,path,ticks};
}

// Elapsed time, not frame count, controls the motor. A slow machine drops
// display frames only. Each sample in the result and CSV stays intact.
export function playbackFrame(elapsedSeconds:number, duration:number, last:number, repeat:boolean) {
  if (!repeat && elapsedSeconds >= duration) return {index:last,done:true};
  const local = Math.max(0,elapsedSeconds) % duration;
  return {index:Math.min(last-1,Math.floor(local*last/duration+1e-8)),done:false};
}
