import type { LabelObstacle } from "./sketch_labels";
import type { StageBend } from "./mygo";

export type BendAction = "all" | "fold" | "next" | "previous" | number;

// Keep the click order. A backward step refolds the most recently opened
// bend, including a manually selected row from the middle of the table.
export function changeBends(ids:readonly number[], count:number, action:BendAction):number[] {
  if (action === "previous") return ids.slice(0,-1);
  if (action === "fold") return [];
  if (typeof action === "number") {
    if (!Number.isInteger(action) || action<1 || action>count) return [...ids];
    return ids.includes(action) ? ids.filter(i=>i!==action) : [...ids,action];
  }
  const taken=new Set(ids), next=[...ids];
  for(let i=1;i<=count;i++) if(!taken.has(i)) {
    next.push(i);
    if(action==="next") break;
  }
  return next;
}

const forms:Record<string,string>={miter:"斜接法兰",hem:"卷边",curl:"圆卷边",jog:"转折",flange:"边线法兰"};
export const degrees=(angle:number)=>Number(angle.toFixed(2))+"°";
export function stageBendName(b:StageBend):string {
  const side=b.edge==="near"?"近侧":b.edge==="far"?"远侧":"";
  return `B${b.index} ${side}${forms[b.kind??""]??"折弯"} · ${degrees(b.original)} → ${degrees(b.angle)} · 展开长度 ${+b.allowance.toFixed(3)} mm`;
}

type Spot={x:number;y:number;behind:boolean};
export type MarkerPoint={x:number;y:number};

// Hide overlapping badges instead of moving them to the wrong bend.
// Every bend remains available from the dock, including edge-on views.
export function stageMarkerSpots(points:Spot[],w:number,h:number,blocked:readonly LabelObstacle[]=[]):(MarkerPoint|null)[] {
  const accepted:MarkerPoint[]=[];
  return points.map(({x,y,behind})=>{
    if(behind || !Number.isFinite(x+y) || x<20 || x>w-20 || y<14 || y>h-14 ||
        blocked.some(r=>x+20>r.left && x-20<r.right && y+14>r.top && y-14<r.bottom) ||
        accepted.length>=32 || accepted.some(p=>Math.abs(x-p.x)<39 && Math.abs(y-p.y)<29)) return null;
    const p={x:Math.round(x),y:Math.round(y)};
    accepted.push(p);
    return p;
  });
}
