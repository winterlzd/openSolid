import { SelectionFilters, sketchKinds } from "../src/selection_filters";
import { expect, test } from "bun:test";
import { Group, Vector3 } from "three";
import { SketchController, toRelationInputs, type SketchHost, type Tool } from "../src/sketch";
import type { Entity, SketchView, Vec2 } from "../src/mygo";
import type { Viewport } from "../src/viewport";

function fixture(tool: Tool, entities: Entity[] = [], override: Partial<SketchHost> = {}) {
  const sk = { id: "s1", entities, constraints: [] } as unknown as SketchView;
  const vp = {
    sketchFilters: new SelectionFilters(sketchKinds), scene: new Group(), onSnapshot() {}, setCursorBadge() {}, invalidate() {},
    setHighlightSketchEntities() {}, setSelection() {}, setSketchCenterHint() {},
    setRelationGlyphs() {}, beginBoxSelection() {},
    toWorld: (_: SketchView, p: Vec2) => new Vector3(p.x,p.y,0),
    project: (p: Vector3) => ({ x:p.x, y:p.y, behind:false }),
  } as unknown as Viewport;
  const edits: Parameters<NonNullable<SketchHost["addEntityWithRelations"]>>[] = [];
  const errors: unknown[] = [];
  const ctrl = new SketchController(vp, {
    async addEntityWithRelations(...args) { edits.push(args); return "e" + edits.length; },
    async previewDrag() { return sk; },
    showDragPreview() {},
    async commitDrag() {},
    reportError(e) { errors.push(e); },
    ...override,
  } as SketchHost);
  ctrl.setTool(tool);
  const ptr = (x: number,y: number,mods: {ctrl?: boolean; shift?: boolean} = {}) => ({
    x,y,sketch:{x,y},shift:false,ctrl:false,...mods,
  });
  const down = (...args: Parameters<typeof ptr>) => ctrl.onDown(ptr(...args),sk);
  const move = (...args: Parameters<typeof ptr>) => ctrl.onMove(ptr(...args),sk);
  const up = (...args: Parameters<typeof ptr>) => ctrl.onUp(ptr(...args));
  const click = (...args: Parameters<typeof ptr>) => { down(...args); return up(...args); };
  return { ctrl, sk, vp, edits, errors, down, move, up, click };
}

test("ordinary departure from a new endpoint stays a line, even with several close pointer moves", async () => {
  const f = fixture("line");
  await f.click(0,0); await f.click(100,0);
  f.move(100,3); f.move(100,7); f.move(100,26);
  await f.click(100,80);
  expect(f.edits.map(([k])=>k)).toEqual(["line","line"]);
  expect(f.edits[1]![3]).toContainEqual({ kind:"coincident", selfPoint:0, targetEntity:"e1", targetPoint:1 });
  expect(f.edits[1]![3].map(r=>r.kind)).toContain("vertical");
});

test("depart, return, depart makes a tangent arc and the next line starts on the arc end", async () => {
  const f = fixture("line");
  await f.click(0,0); await f.click(100,0);
  f.move(130,0); f.move(102,2); f.move(140,40);
  await f.click(140,40);
  f.move(140,43); f.move(140,80);
  await f.click(140,100);
  expect(f.edits.map(([k])=>k)).toEqual(["line","arc","line"]);
  expect(f.edits[1]![3]).toContainEqual({kind:"tangent", targetEntity:"e1"});
  expect(f.edits[2]![3]).toContainEqual({kind:"coincident", selfPoint:0, targetEntity:"e2", targetPoint:2});
});

test("short drag with no delivered move uses the release point, then starts a separate stroke", async () => {
  const f = fixture("line");
  f.down(10,30); await f.up(90,30);
  await f.click(60,70);
  expect(f.edits).toHaveLength(1);
  expect(f.edits[0]![1]).toEqual([{x:10,y:30},{x:90,y:30}]);
});

test("the first drag of an ellipse supplies the major axis and retains the minor-axis step", async () => {
  const f = fixture("ellipse");
  f.down(0,0); f.move(80,0); await f.up(80,0);
  await f.click(80,50);
  expect(f.edits[0]?.[2]).toMatchObject({rx:80,ry:50});
});

test("Ctrl suppresses automatic relations on placement and release without losing the start", async () => {
  const f = fixture("line");
  f.down(0,0); f.move(85,2,{ctrl:true}); await f.up(85,2,{ctrl:true});
  expect(f.edits[0]?.[1][1]).toEqual({x:85,y:2});
  expect(f.edits[0]?.[3]).toEqual([{ kind:"coincident", targetEntity:"", selfPoint:0 }]);
  await f.click(5,3,{ctrl:true}); await f.click(60,5,{ctrl:true});
  expect(f.edits[1]?.[1]).toEqual([{x:5,y:3},{x:60,y:5}]);
  expect(f.edits[1]?.[3]).toEqual([]);
});

test("the first point in an empty sketch snaps to the origin with a coincidence", async () => {
  const f = fixture("point");
  await f.click(2, 3);
  expect(f.edits[0]![1]).toEqual([{x:0,y:0}]);
  expect(toRelationInputs(f.edits[0]![3])).toEqual([{
    kind:"coincident", refs:[], a:{entity:"__new__",point:0}, b:{entity:"",point:0},
  }]);
  await f.click(2, 3, {ctrl: true});
  expect(f.edits[1]![1]).toEqual([{x:2,y:3}]);
  expect(f.edits[1]![3]).toEqual([]);
});

test("an origin alignment on either rectangle click requests an edge contact", async () => {
  const horizontal = fixture("rect");
  horizontal.move(-40, 2);
  expect(horizontal.ctrl.snapLabel()).toBe("水平对齐");
  await horizontal.click(-40, 2);
  await horizontal.click(48, -25);
  expect(horizontal.edits[0]![1]).toEqual([{x:-40,y:0},{x:48,y:-25}]);
  expect(horizontal.edits[0]![2].anchors).toEqual([{point:0,kind:"pointOnLine"}]);

  const vertical = fixture("rect");
  await vertical.click(-40, -25);
  await vertical.click(2, 45);
  expect(vertical.edits[0]![1]).toEqual([{x:-40,y:-25},{x:0,y:45}]);
  expect(vertical.edits[0]![2].anchors).toEqual([{point:1,kind:"pointOnLine"}]);

  const unsnapped = fixture("rect");
  await unsnapped.click(-40, 0, {ctrl:true});
  await unsnapped.click(48, -25);
  expect(unsnapped.edits[0]![2].anchors).toEqual([]);
});

test("Esc releases the line tool in one step, double-click ends only the chain", async () => {
  const f = fixture("line");
  await f.click(20,30); await f.click(120,30); await f.click(120,30);
  await f.click(40,60);
  expect(f.edits).toHaveLength(1);
  expect(f.ctrl.tool).toBe("line");
  expect(f.ctrl.handleEscape()).toBeTrue();
  expect(f.ctrl.tool).toBe("select");
});

test("a chain ending on an existing segment endpoint does not start a stray segment", async () => {
  const f = fixture("line",[{id:"old",kind:"line",pts:[{x:80,y:50},{x:90,y:100}]}]);
  await f.click(10,50); await f.click(81,52); await f.click(10,110);
  expect(f.edits).toHaveLength(1);
  expect(f.edits[0]![3].some(r=>r.kind==="coincident"&&r.targetEntity==="old")).toBeTrue();
});

test("the end of a clockwise centerpoint arc stays on its preview circle", async () => {
  const f = fixture("arc");
  await f.click(0,0); await f.click(60,0);
  f.move(40,-38); await f.click(0,-85);
  expect(f.edits[0]?.[1][2]?.x).toBeCloseTo(0,8);
  expect(f.edits[0]?.[1][2]?.y).toBeCloseTo(-60,8);
  expect(f.edits[0]?.[2].cw).toBeTrue();
});

test("dragging an entity never snaps to itself and consumes the true release delta", async () => {
  const deltas: Vec2[] = [];
  const f = fixture("select", [{id:"edge",kind:"line",pts:[{x:20,y:50},{x:140,y:50}]}], {
    async commitDrag({ delta }) { deltas.push(delta); },
  });
  f.down(80,50); f.move(84,54); await f.up(86,56);
  expect(deltas.reduce((sum,p)=>sum+p.y,0)).toBe(6);
  expect(deltas.reduce((sum,p)=>sum+p.x,0)).toBe(6);
});

test("a fast closed chain resolves real IDs in order even when the first request is slow", async () => {
  const first = Promise.withResolvers<string>();
  const submitted: Parameters<NonNullable<SketchHost["addEntityWithRelations"]>>[] = [];
  const f = fixture("line", [], {
    async addEntityWithRelations(...args) {
      submitted.push(args);
      if (submitted.length === 1) return first.promise;
      return "edge" + submitted.length;
    },
  });
  for (const [x,y] of [[20,20],[90,20],[90,90],[20,90],[21,22]] as const) void f.click(x,y);
  expect(submitted).toHaveLength(1);
  first.resolve("first");
  await f.ctrl.flushEdits();
  expect(submitted).toHaveLength(4);
  expect(submitted[3]![3]).toContainEqual({kind:"coincident", selfPoint:0, targetEntity:"edge3", targetPoint:1});
  expect(submitted[3]![3]).toContainEqual({kind:"coincident", selfPoint:1, targetEntity:"first", targetPoint:0});
  expect(f.ctrl.hasChain).toBeFalse();
});

test("aborted or stale submissions never append dependent segments to the next sketch", async () => {
  for (const fail of [false,true]) {
    const first = Promise.withResolvers<string>();
    let calls = 0;
    const f = fixture("line", [], {
      async addEntityWithRelations() { calls++; return first.promise; },
    });
    void f.click(0,0); void f.click(100,0); void f.click(100,50);
    if (fail) first.reject(new Error("solve refused"));
    else {
      f.ctrl.setSketch({...f.sk,id:"another"});
      first.resolve("stale");
    }
    await f.ctrl.flushEdits();
    expect(calls).toBe(1);
    expect(f.errors).toHaveLength(fail ? 1 : 0);
    expect(f.ctrl.hasChain).toBeFalse();
  }
});

test("lost capture discards a late preview and only the next release commits", async () => {
  const block = Promise.withResolvers<void>();
  const events: (string | number | boolean)[] = [];
  const f = fixture("select", [{id:"edge",kind:"line",pts:[{x:20,y:50},{x:140,y:50}]}], {
    async previewDrag({ delta }) { events.push(delta.y); await block.promise; return f.sk; },
    showDragPreview(view) { events.push(view ? "preview" : "reset"); },
    async commitDrag({ delta }) { events.push("commit", delta.y); },
  });
  f.down(80,50); f.move(80,55);
  await Promise.resolve();
  const cancelled = f.ctrl.cancelPointer();
  f.down(80,50); f.move(80,58);
  const done = f.up(80,61);
  block.resolve();
  await Promise.all([cancelled,done]);
  expect(events).toEqual([5,"reset","commit",11]);
});

test("point drags preserve the specific endpoint and midpoint picked on drop", async () => {
  const contacts: unknown[] = [];
  const f = fixture("select", [
    {id:"edge",kind:"line",pts:[{x:20,y:50},{x:80,y:50}]},
    {id:"target",kind:"line",pts:[{x:160,y:20},{x:160,y:140}]},
  ], {
    async commitDrag(input) { contacts.push(input.contacts?.[0]); },
  });
  f.down(80,50); await f.up(160,137);
  f.down(80,50); await f.up(161,85);
  expect(contacts[0]).toMatchObject({kind:"coincident",b:{entity:"target",point:1},requireTouch:true});
  expect(contacts[1]).toMatchObject({kind:"midpoint",refs:["target"],requireTouch:true});
});

test("Shift locks a square and includes its origin contact in one shape call", async () => {
  const f = fixture("rect");
  f.down(0,0); await f.up(44,-20,{shift:true});
  expect(f.edits[0]![1][1]).toEqual({x:44,y:-44});
  expect(f.edits[0]![2]).toMatchObject({square:true,anchors:[{point:0,kind:"coincident",targetEntity:""}]});
  f.ctrl.setTool("threePtCenterRect");
  await f.click(0,0); await f.click(30,40);
  await f.click(25,110,{shift:true});
  expect(f.edits[1]?.[1][2]).toEqual({x:-10,y:70});
});

test("A switches the next segment without a sweep-back and can switch back", async () => {
  const f = fixture("line");
  await f.click(0,0); await f.click(100,0);
  expect(f.ctrl.toggleTangentArc()).toBeTrue();
  expect(f.ctrl.toggleTangentArc()).toBeTrue();
  await f.click(130,30);
  f.ctrl.toggleTangentArc();
  await f.click(130,90);
  expect(f.edits.map(([k])=>k)).toEqual(["line","line","arc"]);
});

test("midpoint line retains the midpoint snap and inferred direction as one operation", async () => {
  const f = fixture("midpointLine");
  await f.click(0,0);
  await f.click(80,1);
  expect(f.edits[0]?.[0]).toBe("midpointline");
  expect(f.edits[0]?.[1]).toEqual([{x:0,y:0},{x:80,y:0}]);
  expect(f.edits[0]?.[2]).toMatchObject({mode:"horizontal",anchors:[{point:0,kind:"coincident",targetEntity:""}]});
});

test("centerpoint arc slot waits for width, retains a major clockwise sweep and projects the end", async () => {
  const f = fixture("centerpointArcSlot");
  await f.click(0,0); await f.click(70,0);
  f.move(0,-70); f.move(-70,0); f.move(0,60);
  await f.click(0,60);
  expect(f.edits).toHaveLength(0);
  f.move(0,80);
  await f.click(0,80);
  expect(f.edits[0]?.[0]).toBe("slot");
  expect(f.edits[0]?.[1][2]!.y).toBeCloseTo(70);
  expect(f.edits[0]?.[2]).toMatchObject({mode:"arc",cw:true,width:20,anchors:[{point:0,kind:"coincident",targetEntity:""}]});
});

test("three point arc slot can retry a collinear third point or zero width", async () => {
  const f = fixture("arcSlot");
  await f.click(-80,0); await f.click(80,0); await f.click(0,0);
  expect(f.errors).toHaveLength(1);
  await f.click(0,80); await f.click(0,80);
  expect(f.edits).toHaveLength(0);
  expect(f.errors).toHaveLength(2);
  await f.click(0,65);
  expect(f.edits[0]?.[1]).toEqual([{x:0,y:0},{x:-80,y:0},{x:80,y:0}]);
  expect(f.edits[0]?.[2]).toMatchObject({mode:"arc",cw:true,width:30});
});

test("explicit slot width skips the final click in each slot mode", async () => {
  for (const [tool,mode] of [["slot","straight"],["centerSlot","centerStraight"],["arcSlot","arc"],["centerpointArcSlot","arc"]] as const) {
    const f = fixture(tool);
    f.ctrl.slotFixedWidth = true;
    f.ctrl.slotWidth = 13;
    await f.click(0,0); f.move(80,0); await f.click(80,0);
    if (mode === "arc") { f.move(0,80); await f.click(0,80); }
    expect(f.edits[0]?.[2]).toMatchObject({width:13,mode});
    expect(f.errors).toHaveLength(0);
  }
});

test("hit testing selects the nearer curve, including two nearly concentric rings", async () => {
  const commits: string[] = [];
  const f = fixture("select", [
    { id:"first",kind:"circle",pts:[{x:100,y:100}],radius:50 },
    { id:"second",kind:"circle",pts:[{x:100,y:100}],radius:55 },
    { id:"segment",kind:"line",pts:[{x:157,y:70},{x:157,y:200}] },
  ],{ async commitDrag(input) { commits.push(input.entityId+"/"+input.mode); } });
  f.down(155,100); await f.up(162,100);
  f.down(157,100); await f.up(170,100);
  expect(commits).toEqual(["second/circleRadius","segment/entity"]);
});

test("a remote segment cannot rotate a free stroke or align it to an off-screen vertex", async () => {
  const f = fixture("line", [
    {id:"outside",kind:"line",pts:[{x:1500,y:194},{x:1599,y:282}]},
  ]);
  await f.click(100,100);
  await f.click(200,191);
  expect(f.edits[0]?.[1][1]).toEqual({x:200,y:191});
  expect(f.edits[0]?.[3]).toHaveLength(0);
});

test("pick window follows a tilted sketch and the next snapshot replaces the old index", () => {
  const entities: Entity[] = Array.from({length:100},(_,i)=>({id:"e"+i,kind:"point",pts:[{x:i*10,y:i*100}]}));
  const f = fixture("select",entities);
  const screen = (p: Vec2) => ({ x:p.x+p.y/4, y:0.1*p.y, behind:false });
  Object.assign(f.vp,{project:screen, sketchPoint:(x:number,y:number)=>({x:x-2.5*y,y:10*y})});
  const p = screen(entities[19]!.pts[0]!);
  expect(f.ctrl.pickPoint(f.sk,p.x,p.y-6)?.entity).toBe("e19");
  const replacement = {...f.sk,entities:entities.filter(e=>e.id!=="e19")};
  expect(f.ctrl.pickPoint(replacement,p.x,p.y-6)).toBeNull();
  Object.assign(f.vp,{sketchPoint:()=>null});
  expect(f.ctrl.pickPoint(f.sk,p.x,p.y-6)?.entity).toBe("e19");
});

test("quick snaps filter both clicks of one operation and can be locked for the next", async () => {
  const f = fixture("line",[
    {id:"low",kind:"line",pts:[{x:20,y:80},{x:100,y:80}]},
    {id:"high",kind:"line",pts:[{x:20,y:180},{x:100,y:180}]},
    {id:"other",kind:"point",pts:[{x:61,y:83}]},
  ]);
  f.ctrl.setQuickSnap("midpoint");
  await f.click(61,83);
  expect(f.ctrl.quickSnap).toBe("midpoint");
  await f.click(62,181);
  expect(f.edits[0]?.[1]).toEqual([{x:60,y:80},{x:60,y:180}]);
  expect(f.edits[0]?.[3].map(h=>h.kind)).toEqual(["midpoint","midpoint"]);
  expect(f.ctrl.quickSnap).toBeNull();
  f.ctrl.setQuickSnap("off",true);
  await f.click(102,180);
  expect(f.edits[1]?.[1][1]).toEqual({x:102,y:180});
  expect(f.ctrl.quickSnapLocked).toBeTrue();
  f.ctrl.setTool("select");
  expect(f.ctrl.quickSnap).toBeNull();
});

test("center quick snap works without hovering the circle rim", async () => {
  const f = fixture("point",[{id:"c",kind:"circle",pts:[{x:45,y:72}],radius:50}]);
  f.ctrl.setQuickSnap("center");
  await f.click(44,76);
  expect(f.edits[0]?.[1][0]).toEqual({x:45,y:72});
  expect(f.edits[0]?.[3]).toContainEqual({kind:"coincident",targetEntity:"c",targetPoint:0});
});

test("intersection sends two analytic curve contacts on placement and drag", async () => {
  const entities: Entity[] = [
    {id:"line",kind:"line",pts:[{x:20,y:130},{x:230,y:130}]},
    {id:"circle",kind:"circle",pts:[{x:100,y:100}],radius:50},
    {id:"point",kind:"point",pts:[{x:260,y:185}]},
  ];
  const f = fixture("point",entities);
  f.ctrl.setQuickSnap("intersection");
  await f.click(139,132);
  expect(f.edits[0]?.[1][0]).toEqual({x:140,y:130});
  expect(f.edits[0]?.[3]).toEqual([{kind:"pointOnLine",targetEntity:"line"},{kind:"pointOnCircle",targetEntity:"circle"}]);
  const contacts: string[] = [];
  const drag = fixture("select",entities,{async commitDrag(input) { for (const c of input.contacts ?? []) contacts.push(c.kind); }});
  drag.down(260,185); await drag.up(139,132);
  expect(contacts).toEqual(["pointOnLine","pointOnCircle"]);
});

test("line to a circular tangent reports contact and tangency; clockwise arc midpoint follows the major sweep", async () => {
  const f = fixture("line",[{id:"rim",kind:"circle",pts:[{x:100,y:100}],radius:60}]);
  f.ctrl.setQuickSnap("tangent");
  await f.click(200,100); await f.click(137,149);
  expect(f.edits[0]?.[1][1]!.x).toBeCloseTo(136);
  expect(f.edits[0]?.[1][1]!.y).toBeCloseTo(148);
  expect(f.edits[0]?.[3].map(h=>h.kind)).toEqual(["pointOnCircle","tangent"]);
  const g = fixture("point",[{id:"arc",kind:"arc",cw:true,pts:[{x:0,y:0},{x:100,y:0},{x:0,y:100}]}]);
  g.ctrl.setQuickSnap("midpoint");
  await g.click(-70,-71);
  expect(g.edits[0]?.[1][0]!.x).toBeCloseTo(-Math.sqrt(5000));
  expect(g.edits[0]?.[3][0]?.kind).toBe("midpoint");
});

import { getAppSettings, applyAppSettings } from "../src/settings";

test("fixed snap pitch, midpoint suppression and explicit quick snap", async () => {
  const saved = getAppSettings();
  try {
    const settings = getAppSettings();
    settings.sketch.gridSnap = true;
    settings.sketch.gridStep = 5;
    settings.sketch.midpoint = false;
    applyAppSettings(settings);
    const f = fixture("point", [{id:"l",kind:"line",pts:[{x:30,y:50},{x:130,y:50}]}]);
    await f.click(42,83);
    expect(f.edits[0]![1][0]).toEqual({x:40,y:85});
    await f.click(83,51);
    expect(f.edits[1]![3].some(r => r.kind === "midpoint")).toBeFalse();
    f.ctrl.setQuickSnap("midpoint");
    await f.click(83,51);
    expect(f.edits[2]![1][0]).toEqual({x:80,y:50});
    expect(f.edits[2]![3].some(r => r.kind === "midpoint")).toBeTrue();
  } finally { applyAppSettings(saved); }
});

test("collinear third point and zero radii retain valid earlier points", async () => {
  const f = fixture("perimeterCircle");
  await f.click(10,40); await f.click(10,40); await f.click(70,40);
  await f.click(40,40);
  expect(f.errors).toHaveLength(2);
  expect(f.edits).toHaveLength(0);
  await f.click(40,70);
  expect(f.edits[0]![1]).toEqual([{x:40,y:40}]);
  expect(f.edits[0]![2].radius).toBe(30);

  f.ctrl.setTool("circle");
  await f.click(0,0); await f.click(0,0); await f.click(35,0);
  expect(f.edits[1]![2].radius).toBe(35);

  f.ctrl.setTool("ellipse");
  await f.click(0,0); await f.click(0,0); await f.click(40,0);
  await f.click(35,0); await f.click(35,20);
  expect(f.edits[2]![2]).toMatchObject({rx:40,ry:20});

  f.ctrl.setTool("partialEllipse");
  await f.click(0,0); await f.click(20,0);
  await f.click(0,.1,{ctrl:true}); await f.click(20,0);
  expect(f.edits[3]![2]).toMatchObject({rx:20,ry:.1});
});

test("a fast four-pixel segment is distinct from a double click", async () => {
  const f = fixture("line");
  await f.click(100,200); await f.click(104,200);
  expect(f.edits).toHaveLength(1);
  await f.click(104,200);
  expect(f.ctrl.hasChain).toBeFalse();
});

test("numeric input follows document units, quadrant and Tab, and only explicit fields become dimensions", async () => {
  const app = getAppSettings();
  const saved = getAppSettings();
  app.sketch.numericInput = true;
  applyAppSettings(app);
  try {
    const f = fixture("centerRect",[],{lengthUnit:()=>({label:"in",mm:25.4})});
    const type = (...keys:string[]) => {
      for (const k of keys) expect(f.ctrl.handleSizeKey(k)).toBeTrue();
    };
    await f.click(0,0); f.move(-40,30);
    type("2","Tab");
    f.move(-80,-70);
    type("1",".","5","Enter");
    await f.ctrl.flushEdits();
    expect(f.edits[0]![2].dimensions).toEqual(["width","height"]);
    expect(f.edits[0]![1][1]!.x).toBeCloseTo(-25.4,8);
    expect(f.edits[0]![1][1]!.y).toBeCloseTo(-19.05,8);
    f.ctrl.setTool("circle");
    await f.click(0,0); f.move(60,10);
    type("0","Enter");
    expect(f.errors).toHaveLength(1);
    type("Backspace","4","Tab");
    await f.click(200,30);
    expect(f.edits[1]![2].dimensions).toEqual(["diameter"]);
    expect(f.edits[1]![2].radius).toBeCloseTo(50.8,8);
    f.ctrl.setTool("arc");
    await f.click(0,0); f.move(40,0);
    type("1","Enter");
    await f.click(0,40);
    expect(f.edits[2]![2].dimensions).toEqual(["radius"]);
    expect(f.edits[2]![1][1]!.x).toBeCloseTo(25.4);
    f.ctrl.setTool("rect");
    await f.click(0,0); f.move(40,70);
    type("2","Tab","Escape");
    await f.click(60,30);
    expect(f.edits[3]![2].dimensions).toBeUndefined();
    expect(f.edits[3]![1][1]).toEqual({x:60,y:30});
    f.ctrl.setTool("line");
    await f.click(20,25); f.move(80,25);
    type(".","0","1","Enter");
    await f.ctrl.flushEdits();
    expect(f.edits[4]![2].dimensions).toEqual(["length"]);
    expect(f.edits[4]![1][1]!.x).toBeCloseTo(20.254);
    expect(f.ctrl.hasChain).toBeTrue();
    expect(f.ctrl.handleSizeKey("Enter")).toBeFalse();
  } finally {
    applyAppSettings(saved);
  }
});

test("line PropertyManager uses the sketch X axis, full lengths and signed directions", async () => {
  const f = fixture("line");
  f.ctrl.setLineSettings({lineOrientation:"angle",lineAngle:30,lineDimensions:true,lineLength:20});
  await f.click(0,0); await f.click(86,53);
  expect(f.edits[0]![1][1]!.x).toBeCloseTo(10*Math.sqrt(3));
  expect(f.edits[0]![1][1]!.y).toBeCloseTo(10);
  expect(f.edits[0]![2].dimensions).toEqual(["length","angle"]);
  expect(f.edits[0]![3]).toEqual([{ kind:"coincident", targetEntity:"", selfPoint:0 }]);
  const m = fixture("midpointLine");
  m.ctrl.setLineSettings({lineOrientation:"vertical",lineLength:80});
  await m.click(0,0); await m.click(150,-2);
  expect(m.edits[0]![1][1]).toEqual({x:0,y:-40});
  expect(m.edits[0]![2].mode).toBe("vertical");
  expect(m.edits[0]![2].dimensions).toBeUndefined();
});

test("typed angles override inferencing and never shift a free start towards a rejected snap", async () => {
  const app=getAppSettings(), saved=getAppSettings();
  app.sketch.numericInput=true;
  applyAppSettings(app);
  try {
    const f=fixture("line",[{id:"edge",kind:"line",pts:[{x:120,y:51},{x:120,y:140}]}]);
    await f.click(20,50,{ctrl:true}); f.move(120,51);
    for (const k of ["3","0","Tab","-","4","5","Enter"]) expect(f.ctrl.handleSizeKey(k)).toBeTrue();
    await f.ctrl.flushEdits();
    const [,points,extra,rels]=f.edits[0]!;
    expect(points[0]).toEqual({x:20,y:50});
    expect(points[1]!.x).toBeCloseTo(20+15*Math.sqrt(2));
    expect(points[1]!.y).toBeCloseTo(50-15*Math.sqrt(2));
    expect(extra.dimensions).toEqual(["length","angle"]);
    expect(rels).toHaveLength(0);

    const v=fixture("line");
    v.ctrl.setLineSettings({lineOrientation:"vertical"});
    await v.click(0,0);
    for (const k of ["1","6","Enter"]) expect(v.ctrl.handleSizeKey(k)).toBeTrue();
    await v.ctrl.flushEdits();
    expect(v.edits[0]![1][1]!.x).toBeCloseTo(0,8);
    expect(v.edits[0]![1][1]!.y).toBeCloseTo(16,8);
    expect(v.edits[0]![3].map(r=>r.kind)).toContain("vertical");
  } finally {
    applyAppSettings(saved);
  }
});

test("tangent arc locks any of four initial directions, then sweeps to either side", async () => {
  const line:Entity={id:"line",kind:"line",pts:[{x:-100,y:0},{x:0,y:0}]};
  for (const [tx,ty] of [[1,0],[-1,0],[0,1],[0,-1]] as const) {
    for (const side of [-1,1]) {
      const f=fixture("tangentArc",[line]);
      f.down(0,0);
      f.move(4,1);
      f.move(20*tx,20*ty);
      // Cross the sector boundary before release. The initial direction wins.
      const x=10*tx-40*side*ty,y=10*ty+40*side*tx;
      f.move(x,y,{ctrl:true});
      await f.up(x,y,{ctrl:true});
      expect(f.errors).toHaveLength(0);
      const [kind,pts,extra,rels]=f.edits[0]!;
      expect(kind).toBe("arc");
      expect(pts[0]!.x).toBeCloseTo(-ty*side*21.25);
      expect(pts[0]!.y).toBeCloseTo(tx*side*21.25);
      expect(pts[1]).toEqual({x:0,y:0});
      expect(extra.cw).toBe(side<0);
      expect(rels.map(r=>r.kind)).toEqual(["coincident",ty===0?"tangent":"perpendicular"]);
    }
  }
});

test("returning to a spline endpoint changes the departure from normal back to tangent", async () => {
  const spline:Entity={id:"s",kind:"spline",pts:[{x:-80,y:-60},{x:0,y:-50},{x:0,y:0}]};
  const f=fixture("tangentArc",[spline]);
  await f.click(0,0);
  f.move(22,0); f.move(2,0); f.move(0,30);
  await f.click(-25,25);
  expect(f.edits[0]![1][0]).toEqual({x:-25,y:0});
  expect(f.edits[0]![3].map(r=>[r.kind,r.targetPoint])).toEqual([["coincident",2],["tangent",2]]);
  const g=fixture("tangentArc",[{...spline,closed:true}]);
  await g.click(0,0);
  expect(g.errors).toHaveLength(1);
  expect(g.edits).toHaveLength(0);
});

test("segment, point and annotation filters also apply to Select Other without changing drawing tools", () => {
  const { ctrl, sk, vp } = fixture("select", [
    {kind:"line", id:"line", pts:[{x:5,y:0},{x:90,y:0}]},
    {kind:"point", id:"free", pts:[{x:5,y:0}]},
    {kind:"circle", id:"ring", pts:[{x:120,y:90}],radius:50},
  ] as Entity[]);
  const filters = vp.sketchFilters;
  filters.toggle("sketchEntity");
  expect(ctrl.pickOthers(sk,5,0).map(p => [p.entity?.id,p.point])).toEqual([["line",undefined]]);
  expect(ctrl.pickPoint(sk,5,0)).toBeNull();
  filters.clear();
  filters.toggle("sketchPoint");
  expect(ctrl.pickEntity(sk,55,0)).toBeNull();
  expect(ctrl.pickPoint(sk,120,90)).toEqual({entity:"ring",point:0});
  expect(ctrl.pickOthers(sk,5,0).map(p => p.entity?.id ?? "")).toEqual(["line","free",""]);
  filters.clear();
  filters.toggle("dimension");
  expect(ctrl.pickOthers(sk,5,0)).toEqual([]);
  ctrl.setTool("dimension");
  expect(ctrl.pickEntity(sk,55,0)).toBe("line");
  expect(ctrl.pickPoint(sk,5,0)?.entity).toBe("line");
});
