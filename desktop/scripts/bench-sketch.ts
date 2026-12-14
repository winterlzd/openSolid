// CPU time for input handling on a front-facing sketch. Excludes browser paint, RPC and solving.
// Run with "bun scripts/bench-sketch.ts" or pass entity counts as arguments.
import { Group, Vector3 } from "three";
import { SketchController, type SketchHost } from "../src/sketch";
import type { SketchView, Vec2 } from "../src/mygo";
import type { Viewport } from "../src/viewport";

const vp = {
  scene: new Group(), onSnapshot() {}, setCursorBadge() {}, invalidate() {}, setSketchCenterHint() {},
  setHighlightSketchEntities() {}, setSelection() {}, setRelationGlyphs() {},
  toWorld: (_: SketchView, p: Vec2) => new Vector3(p.x,p.y,0),
  project: (p: Vector3) => ({ x:p.x, y:p.y, behind:false }),
  sketchPoint: (x:number,y:number) => ({ x,y }),
} as unknown as Viewport;

const sizes = process.argv.length > 2 ? process.argv.slice(2).map(Number) : [100,1000,4000];
for (const n of sizes) {
  if (!Number.isInteger(n) || n < 1) throw Error("Expected positive entity count");
  const entities = Array.from({ length: n }, (_,i) => {
    const x = 50*(i % 25), y = 50*Math.floor(i/25), id = "e"+i;
    return i%8 === 2 ? { id, kind:"circle", pts:[{ x,y }], radius:14 } :
      { id, kind:"line", pts:[{ x,y },{ x:x+22,y:y+12 }] };
  });
  const sk = { id:"s1", entities, constraints:[] } as unknown as SketchView;
  const ctrl = new SketchController(vp, {} as SketchHost);
  for (const tool of ["line","select"] as const) {
    ctrl.setTool(tool);
    const times: number[] = [];
    for (let i=-10; i<60; i++) {
      const x=35+(i+20)*67%1100, y=30+(i+20)*19%680;
      const t=performance.now();
      ctrl.onMove({ x,y, sketch:{x,y}, ctrl:false, shift:false },sk);
      if (i>=0) times.push(performance.now()-t);
    }
    times.sort((a,b)=>a-b);
    console.log({ tool, n, medianMs: +times[30]!.toFixed(4), p95Ms: +times[56]!.toFixed(4) });
  }
}
