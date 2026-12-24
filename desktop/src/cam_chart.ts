import type { CamDiagram, CamPoint, TransmissionSpec } from "./mygo";

export const camLaws = [
  {id:"harmonic", label:"简谐"},
  {id:"cycloidal", label:"摆线"},
  {id:"poly345", label:"五次多项式 3-4-5"},
  {id:"poly4567", label:"七次多项式 4-5-6-7"},
];
export const camPhases:Record<string,string> = {
  rise:"推程", dwell:"远休止", return:"回程", rest:"近休止",
};

export function setCamLaw(spec:TransmissionSpec, law:string):TransmissionSpec {
  const result={...spec};
  // A default cam remains readable by v11 installations.
  if(law==="harmonic")delete result.camLaw;
  else result.camLaw=law;
  return result;
}

// All three plots use the same physical shaft angle. Samples are denser
// on ramps, so a normalized point index would stretch short events.
export function nearestCamPoint(points:CamPoint[], angle:number) {
  let lo=0, hi=points.length-1;
  while(lo<hi) {
    const mid=(lo+hi)>>>1;
    if(points[mid]!.angle<angle)lo=mid+1;
    else hi=mid;
  }
  return lo>0 && angle-points[lo-1]!.angle < points[lo]!.angle-angle ? lo-1 : lo;
}

export function camBands(d:CamDiagram) {
  const bands:{phase:string;start:number;end:number}[]=[];
  for(let i=0;i<d.points.length-1;i++){
    const p=d.points[i]!, next=d.points[i+1]!;
    const previous=bands.at(-1);
    if(previous && previous.phase===p.phase)previous.end=next.angle;
    else bands.push({phase:p.phase,start:p.angle,end:next.angle});
  }
  return bands;
}

export const camChannels=[
  {key:"travel", label:"行程", suffix:""},
  {key:"speed", label:"速度", suffix:"/s"},
  {key:"acceleration", label:"加速度", suffix:"/s²"},
] as const;
type Channel=typeof camChannels[number]["key"];

export function camPlot(key:Channel,d:CamDiagram,base?:CamDiagram){
  // A brief segment's largest acceleration may only be its left limit.
  const peak=key==="speed"?Math.max(d.peakSpeed,base?.peakSpeed??0):
    Math.max(d.peakAcceleration,base?.peakAcceleration??0);
  const travel=key==="travel"?d.points.map(p=>p.travel):[];
  const high=key==="travel"?Math.max(...travel):peak;
  const low=key==="travel"?Math.min(...travel):-peak;
  const y=(v:number)=>5+90*(high-v)/(high-low||1);
  const path=(chart:CamDiagram)=>chart.points.map((p,i)=>{
    const x=(1000*p.angle/chart.degrees).toFixed(4);
    const join=key==="acceleration"&&p.incomingAcceleration!=null;
    return (i?"L":"M")+x+" "+(join?y(p.incomingAcceleration!).toFixed(4)+"V":"")+y(p[key]).toFixed(4);
  }).join("");
  return {high,low,y,path:path(d),reference:base?path(base):undefined};
}
