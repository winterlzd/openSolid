import { expect, test } from "bun:test";
import { Group, Points, Vector3 } from "three";
import { LineSegments2 } from "three/examples/jsm/lines/LineSegments2.js";
import { computeConstraintDimGeometry, dimensionText, SketchController, toRelationInputs, type InferredConstraintSpec, type SketchHost } from "../src/sketch";
import { defaultStandardPlanesVisible } from "../src/doc";
import { Viewport, type CanvasEvent } from "../src/viewport";
import { coincidenceForSelection } from "../src/sketch_relations";
import { dimensionInputValue, dimensionLabel, fromUserUnit, isSketchDimension, toUserUnit } from "../src/ui";
import type { Constraint, Entity, RelationInput, SketchView, Snapshot, Vec2 } from "../src/mygo";

const dimension = (kind: string, value: number) => ({ id:"d", kind, value, driving:true }) as Constraint;

test("small nonzero radius survives sketch labels and unit field round trips", () => {
  const radius = dimension("radius", 0.000095);
  expect(dimensionText(radius)).toBe("R0.000095");
  expect(dimensionLabel(radius)).toBe("R0.000095 mm");
  for (const unit of ["MMGS", "CGS", "MKS", "IPS"] as const) {
    const shown = toUserUnit(-0.000095, unit);
    expect(shown).toBeLessThan(0);
    expect(fromUserUnit(shown,unit)).toBeCloseTo(-0.000095, 9);
    const initial = Number(dimensionInputValue(-shown));
    const half = Number(dimensionInputValue(initial / 2));
    expect(fromUserUnit(half, unit)).toBeCloseTo(0.0000475, 9);
    expect(Number(dimensionInputValue(half * 2))).toBe(-shown);
  }
  expect(dimensionText(dimension("diameter",10))).toBe("⌀10");
  expect(dimensionLabel(dimension("angle", 0.0003))).toBe("0.0003°");
});

test("arc lengths participate in the repair list, geometric relations have no mode toggle", () => {
  for (const kind of ["distance","angle","radius","diameter","arcLength"])
    expect(isSketchDimension(dimension(kind,2))).toBeTrue();
  for (const kind of ["tangent","equalRadius","coincident","fixed"])
    expect(isSketchDimension(dimension(kind,0))).toBeFalse();
});

const origin = { x: 0, y: 0 };
const arc: Entity = { id: "a1", kind: "arc", pts: [origin, { x: 100, y: 0 }, { x: 0, y: 100 }] };
const sketchView = (entities: Entity[]) => ({ id: "sk1", entities, constraints: [] }) as unknown as SketchView;

test("arc dimension witnesses follow the real sweep even when the label is inside or outside it", () => {
  const c = { ...dimension("radius", 100), refs: [arc.id], pos: { x: 15, y: 20 } };
  const sk = sketchView([arc]);
  const radius = computeConstraintDimGeometry(sk, c)!;
  expect(radius).toHaveLength(1);
  expect(radius[0]!.a).toEqual(origin);
  // atan2 followed by sin/cos can differ by one ULP across platforms.
  expect(radius[0]!.b.x).toBeCloseTo(60, 10);
  expect(radius[0]!.b.y).toBeCloseTo(80, 10);
  c.pos = { x: 40, y: -30 };
  expect(computeConstraintDimGeometry(sk, c)).toEqual([
    { a: origin, b: arc.pts[1] },
    { a: arc.pts[1], b: c.pos },
  ]);
  const clockwise = sketchView([{ ...arc, cw: true }]);
  const dia = computeConstraintDimGeometry(clockwise, { ...c, kind: "diameter" })![0]!;
  expect(dia.b.x).toBeCloseTo(80);
  expect(dia.b.y).toBeCloseTo(-60);
  expect(Math.hypot(dia.b.x - dia.a.x, dia.b.y - dia.a.y)).toBeCloseTo(200);
  const length = computeConstraintDimGeometry(clockwise, { ...c, kind: "arcLength", pos: { x: -120, y: 0 } })!;
  expect(length[0]!.a).toEqual(arc.pts[1]);
  expect(length[1]!.a.x).toBeCloseTo(0);
  expect(length[1]!.a.y).toBeCloseTo(100);
  expect(length.some(({ b }) => b.y < -119)).toBeTrue();
});

function controllerViewport(sk: SketchView, markers = new Points(), hoverMarkers = new Points()): Viewport {
  return Object.assign(Object.create(Viewport.prototype) as Viewport, {
    scene: new Group(), snap: { sketch: sk }, sketchSelectPts: markers, sketchHoverPts: hoverMarkers,
    selectedSketchIds: [], selectedItems: [],
    sketchSelectedLines: new LineSegments2(), sketchHoverLines: new LineSegments2(), selectedVertices: {}, selectedFaceMesh: {},
    setLineOverlay() {}, syncPlaneAndAxisVisibility() {}, setCursorBadge() {}, onSnapshot() {}, invalidate() {},
    updateSketchModelHover() {},
    isAssemblyMode: () => false,
    toWorld: (_sk: SketchView, p: { x: number; y: number }) => new Vector3(p.x, p.y, 0),
    project: (p: Vector3) => ({ x: p.x, y: p.y, behind: false }),
    sketchPoint: (x: number, y: number) => ({ x, y }),
  });
}

test("Smart Dimension cycles radius, diameter and arc length before placement", async () => {
  const sk = sketchView([arc]);
  let onPlace: (dimension: { kind: string; value: number }) => void;
  const host = {
    askDimensionValue: async ({ initial }: { initial: number }) => ({ value: initial }),
    addDimension: async (kind: string, _refs: unknown, _a: unknown, _b: unknown, value: number) => { onPlace({ kind, value }); },
    reportError: (error: unknown) => { throw error; },
  } as SketchHost;
  const controller = new SketchController(controllerViewport(sk), host);
  controller.setTool("dimension");
  const click = (x: number, y: number) =>
    controller.onDown({ x, y, sketch: { x, y }, shift: false, ctrl: false }, sk);
  for (const [index, kind] of ["radius", "diameter", "arcLength"].entries()) {
    click(Math.SQRT1_2 * 100, Math.SQRT1_2 * 100);
    for (let i = 0; i < index; i++) expect(controller.cycleDimensionMode(sk)).toBeTrue();
    const placed = new Promise<{ kind: string; value: number }>((resolve) => { onPlace = resolve; });
    click(130, 60);
    const submitted = await placed;
    expect(submitted.kind).toBe(kind);
    expect(submitted.value).toBeCloseTo([100, 200, 50 * Math.PI][index]!);
  }
});

test("point preselection highlights just the endpoint and survives selection and center redraws", () => {
  const sk = sketchView([{id:"line",kind:"line",pts:[{x:20,y:30},{x:100,y:30}]}]);
  for (const tool of ["select","dimension"] as const) {
    const hover = new Points();
    const vp = controllerViewport(sk,new Points(),hover);
    const lines = (vp as unknown as {sketchHoverLines: LineSegments2}).sketchHoverLines;
    const controller = new SketchController(vp,{} as SketchHost);
    controller.setTool(tool);
    const move = (x:number,y:number) => controller.onMove({x,y,sketch:{x,y}},sk);
    move(60,tool === "dimension" ? 38 : 30);
    expect(lines.visible).toBeTrue();
    move(99,32);
    expect(hover.visible).toBeTrue();
    expect(lines.visible).toBeFalse();
    vp.setSelection([]);
    vp.setSketchCenterHint(null);
    expect(hover.visible).toBeTrue();
    expect(Array.from(hover.geometry.getAttribute("position").array)).toEqual([100,30,0]);
    expect(lines.visible).toBeFalse();
    move(60,30);
    expect(hover.visible).toBeFalse();
    expect(lines.visible).toBeTrue();
    move(60,80);
    expect(lines.visible).toBeFalse();
  }
});

test("Smart Dimension places axis-aligned lengths beyond either end without snapping the label", async () => {
  for (const vertical of [false,true]) {
    const p = (x:number,y:number) => vertical ? {x:y,y:x} : {x,y};
    const sk = sketchView([{id:"line",kind:"line",pts:[p(20,30),p(100,30)]}]);
    for (const pair of [false,true]) {
      const vp = controllerViewport(sk);
      let readout = "";
      vp.setCursorBadge = badge => { readout = badge?.readout ?? ""; };
      let resolve: (args: unknown[]) => void;
      const promise = new Promise<unknown[]>(r => { resolve = r; });
      let preview: Vec2 | null = null;
      const controller = new SketchController(vp,{
        askDimensionValue: async ({initial}) => ({value:initial}),
        addDimension: async (...args) => resolve(args),
        onCursorInfo: info => { preview = info.pos; },
      } as SketchHost);
      controller.setTool("dimension");
      const event = (x:number,y:number) => ({...p(x,y),sketch:p(x,y),ctrl:false,shift:false});
      controller.onDown(event(pair ? 20 : 60,30),sk);
      if (pair) controller.onDown(event(100,30),sk);
      const at = event(pair ? -17 : 137,3);
      controller.onMove(at,sk);
      expect(preview).toEqual(at.sketch);
      expect(readout).toContain("80");
      controller.onDown(at,sk);
      expect((await promise).slice(4,7)).toEqual([80,vertical ? "vertical" : "horizontal",at.sketch]);
    }
  }
});

test("Smart Dimension refreshes the direction at a stationary pointer after zoom", () => {
  const sk = sketchView([{id:"l",kind:"line",pts:[{x:20,y:30},{x:100,y:90}]}]);
  const vp = controllerViewport(sk);
  let scale = 1, readout = "";
  vp.project = p => ({x:p.x*scale,y:p.y*scale,behind:false,ndcZ:0});
  vp.sketchPoint = (x,y) => ({x:x/scale,y:y/scale});
  vp.setCursorBadge = badge => { readout = badge?.readout ?? ""; };
  const controller = new SketchController(vp,{} as SketchHost);
  controller.setTool("dimension");
  controller.onDown({x:60,y:60,sketch:{x:60,y:60},shift:false,ctrl:false},sk);
  controller.onMove({x:80,y:120,sketch:{x:80,y:120}},sk);
  expect(readout).toBe("水平 80");
  scale = 2;
  controller.refreshOverlayScale();
  expect(readout).toBe("对齐 100");
  controller.updateModifiers(true,false);
  expect(readout).toBe("对齐 100");
});

test("Modify pins the aligned preview and ignores late confirmation after changing tools", async () => {
  const sk = sketchView([{id:"l", kind:"line", pts:[{x:20,y:30},{x:100,y:30}]}]);
  const vp = controllerViewport(sk);
  let readout = "";
  vp.setCursorBadge = badge => { readout = badge?.readout ?? ""; };
  const opened = Promise.withResolvers<void>();
  const value = Promise.withResolvers<{value:number}>();
  let submitted = false;
  const controller = new SketchController(vp,{
    askDimensionValue: () => { opened.resolve(); return value.promise; },
    addDimension: async () => { submitted = true; },
  } as SketchHost);
  const pointer = (x:number,y:number) => ({x,y,sketch:{x,y},ctrl:false,shift:false});
  controller.setTool("dimension");
  controller.onDown(pointer(60,30),sk);
  controller.onMove(pointer(120,65),sk);
  controller.cycleDimensionMode(sk);
  expect(readout).toContain("水平");
  controller.cycleDimensionMode(sk);
  expect(readout).toContain("对齐"); // Skip a vertical span of zero.
  controller.onDown(pointer(120,65),sk);
  await opened.promise;
  controller.onMove(pointer(100,30),sk);
  controller.cycleDimensionMode(sk);
  controller.refreshOverlayScale();
  expect(readout).toBe("");
  expect(vp.scene.children.some(child => child.visible && child.children.some(line => line.visible))).toBeTrue();
  controller.setTool("select");
  value.resolve({value:42});
  await new Promise(resolve => setTimeout(resolve, 0));
  expect(submitted).toBeFalse();
});

test("dimension arrows keep a constant pixel size and point inwards on short spans", () => {
  const line = {id:"l",kind:"line",pts:[{x:10,y:10},{x:90,y:10}]};
  const sk = sketchView([line]);
  const c = {...dimension("distance",80),a:{entity:"l",point:0},b:{entity:"l",point:1},dir:"horizontal",pos:{x:50,y:30}};
  for (const pixel of [0.25,1,5]) {
    const geom = computeConstraintDimGeometry(sk,c,undefined,pixel)!;
    expect(geom).toHaveLength(7);
    const [left,right] = [geom[3]!,geom[5]!];
    expect(left.a).toEqual({x:10,y:30});
    expect(right.a).toEqual({x:90,y:30});
    expect((left.b.x-left.a.x)/pixel).toBe(pixel===5 ? -8 : 8);
    expect((right.b.x-right.a.x)/pixel).toBe(pixel===5 ? 8 : -8);
    expect(Math.abs(left.b.y-left.a.y)/pixel).toBe(2.5);
  }
});

test("Command-click adds and removes individual endpoint highlights in the viewport", async () => {
  const sk = sketchView([{ id: "line", kind: "line", pts: [{ x: 10, y: 30 }, { x: 70, y: 40 }] }]);
  const markers = new Points();
  const viewport = controllerViewport(sk, markers);
  const events = viewport as unknown as { canvasEvent(e: Partial<PointerEvent>, x: number, y: number): CanvasEvent };
  const controller = new SketchController(viewport, {} as SketchHost);
  const click = async (x: number, y: number, metaKey = false) => {
    const ev = events.canvasEvent({ button: 0, metaKey, ctrlKey: false, shiftKey: false }, x, y);
    controller.onDown(ev, sk);
    await controller.onUp(ev);
  };
  await click(10, 30);
  await click(70, 40, true);
  expect(markers.visible).toBeTrue();
  expect(Array.from(markers.geometry.getAttribute("position").array)).toEqual([10, 30, 0, 70, 40, 0]);
  await click(10, 30, true);
  expect(Array.from(markers.geometry.getAttribute("position").array)).toEqual([70, 40, 0]);
  expect(controller.handleEscape()).toBeTrue();
  expect(markers.visible).toBeFalse();
});

test("the projected sketch origin can be hovered and selected as a fixed reference point", async () => {
  const endpoint = { x: 40, y: 30 };
  const sk = sketchView([{ id: "line", kind: "line", pts: [endpoint, { x: 70, y: 40 }] }]);
  const markers = new Points();
  const hoverMarkers = new Points();
  const vp = controllerViewport(sk, markers, hoverMarkers);
  vp.toWorld = (_sk, p) => new Vector3(p.x + 100, p.y + 60, 25);
  let dragCalls = 0;
  const controller = new SketchController(vp, {
    previewDrag: async () => { dragCalls++; return sk; },
    commitDrag: async () => { dragCalls++; },
  } as SketchHost);
  const pointer = (x: number, y: number, ctrl = false) => ({
    x: x + 100, y: y + 60, sketch: { x, y }, shift: false, ctrl,
  });
  const originRef = { entity: "", point: 0 };

  controller.onMove(pointer(0, 0), sk);
  expect(hoverMarkers.visible).toBeTrue();
  expect(Array.from(hoverMarkers.geometry.getAttribute("position").array)).toEqual([100, 60, 25]);
  controller.onDown(pointer(0, 0), sk);
  controller.onMove(pointer(20, 20), sk);
  await controller.onUp(pointer(20, 20));
  expect(hoverMarkers.visible).toBeFalse();
  expect(dragCalls).toBe(0);
  expect(controller.selectedPoints).toEqual([originRef]);
  expect(markers.visible).toBeTrue();
  expect(Array.from(markers.geometry.getAttribute("position").array)).toEqual([100, 60, 25]);

  controller.onDown(pointer(endpoint.x, endpoint.y, true), sk);
  const endRef = { entity: "line", point: 0 };
  expect(coincidenceForSelection(sk, controller.selection, controller.selectedPoints)).toEqual({
    kind: "coincident", refs: [], a: originRef, b: endRef,
  });
  controller.onDown(pointer(0, 0, true), sk);
  expect(controller.selectedPoints).toEqual([endRef]);

  const overlapping = sketchView([{ id: "line", kind: "line", pts: [origin, endpoint] }]);
  controller.onMove(pointer(0, 0), overlapping);
  expect(controller.pickPoint(overlapping, 100, 60)).toEqual(endRef);
  const originPick = controller.pickOthers(overlapping, 100, 60).find(pick => pick.entity === null)!;
  controller.selectOther(originPick);
  expect(controller.selectedPoints).toEqual([originRef]);
  expect(controller.handleEscape()).toBeTrue();
  expect(markers.visible).toBeFalse();
});

test("a coupled point draws one tangent, follows zoom and is hidden outside selection", () => {
  const sk = sketchView([
    {id:"a",kind:"point",pts:[origin]},
    {id:"b",kind:"point",pts:[{x:70,y:20}]},
  ]);
  sk.solved = true;
  sk.mobility = [
    {entity:"a",point:0,axes:"xy",direction:{x:0.6,y:0.8}},
    {entity:"b",point:0,axes:"xy"},
  ];
  const vp = controllerViewport(sk);
  let scale = 1;
  vp.project = p => ({x:p.x*scale,y:p.y*scale,behind:false,ndcZ:0});
  const controller = new SketchController(vp, {} as SketchHost);
  const click = {x:0,y:0,sketch:origin,shift:false,ctrl:true};
  controller.onDown(click,sk);
  const active = () => vp.scene.children.flatMap(group=>group.children).filter(line=>line.visible) as LineSegments2[];
  const checkTangent = () => {
    expect(active()).toHaveLength(1);
    const geometry = active()[0]!.geometry;
    expect(geometry.instanceCount).toBe(6);
    const tip = geometry.getAttribute("instanceEnd");
    expect(tip.getX(0)*scale).toBeCloseTo(-13*0.6,4);
    expect(tip.getY(0)*scale).toBeCloseTo(-13*0.8,4);
  };
  checkTangent();
  scale = 5;
  controller.refreshOverlayScale();
  checkTangent();
  controller.setTool("line");
  expect(active()).toHaveLength(0);
  controller.setTool("select");
  checkTangent();
  controller.setSelection([]);
  expect(active()[0]!.geometry.instanceCount).toBe(18);
});

test("endpoint preview and drop use the same inferred alignment, Ctrl bypasses it", async () => {
  const sk = sketchView([{id:"l",kind:"line",pts:[{x:10,y:30},{x:90,y:60}]}]);
  const moves: unknown[] = [];
  const controller = new SketchController(controllerViewport(sk), {
    previewDrag: async ({target,contacts}) => { moves.push({target,contacts}); return sk; },
    showDragPreview() {},
    commitDrag: async ({target,contacts}) => { moves.push({target,contacts}); },
  } as SketchHost);
  const pointer=(x:number,y:number,ctrl=false)=>({x,y,sketch:{x,y},shift:false,ctrl});
  for (const ctrl of [false,true]) {
    moves.length=0;
    controller.onDown(pointer(90,60),sk);
    const end=pointer(100,32,ctrl);
    controller.onMove(end,sk);
    await controller.onUp(end);
    expect(moves).toHaveLength(2);
    expect(moves[0]).toEqual(moves[1]);
    expect(moves[0]).toEqual(ctrl ? {target:{x:100,y:32},contacts:undefined} : {
      target:{x:100,y:30},contacts:[{kind:"horizontal",refs:[],a:{entity:"l",point:1},b:{entity:"",point:0},requireTouch:true,snapTolerance:8}],
    });
  }
  moves.length=0;
  controller.onDown(pointer(90,60),sk);
  controller.onMove(pointer(12,120),sk);
  await controller.flushEdits();
  await controller.finishDrag(true);
  expect(moves).toHaveLength(2);
  expect(moves[1]).toEqual(moves[0]);
  expect(moves[1]).toMatchObject({target:{x:10,y:120},contacts:[{kind:"vertical"}]});

  moves.length = 0;
  controller.onDown(pointer(90,60),sk);
  controller.onMove(pointer(100,32),sk);
  await controller.flushEdits();
  controller.updateModifiers(true,false);
  await controller.flushEdits();
  expect(moves[1]).toEqual({target:{x:100,y:32},contacts:undefined});
  controller.updateModifiers(false,false);
  await controller.flushEdits();
  await controller.finishDrag(true);
  expect(moves).toHaveLength(4);
  expect(moves[2]).toEqual(moves[0]);
  expect(moves[3]).toEqual(moves[0]);
});

test("dragging an endpoint snaps to another segment instead of its own endpoint and attaches only on release", async () => {
  const sk = sketchView([
    { id: "source", kind: "line", pts: [{ x: 10, y: 20 }, { x: 30, y: 20 }] },
    { id: "target", kind: "line", pts: [{ x: 38, y: -20 }, { x: 38, y: 120 }] },
  ]);
  const events: unknown[] = [];
  const controller = new SketchController(controllerViewport(sk), {
    previewDrag: async ({ target }) => { events.push(target); return sk; },
    showDragPreview() {},
    commitDrag: async ({ target, contacts }) => {
      events.push(target);
      if (contacts) events.push(...contacts);
      events.push(true);
    },
  } as SketchHost);
  const pointer = (x: number, y: number) => ({ x, y, sketch: { x, y }, shift: false, ctrl: false });
  controller.onDown(pointer(30, 20), sk);
  controller.onMove(pointer(36, 24), sk);
  expect(events).toEqual([{ x: 38, y: 24 }]);
  await controller.onUp(pointer(37, 29));
  expect(events).toEqual([
    { x: 38, y: 24 }, { x: 38, y: 29 },
    { kind: "pointOnLine", refs: ["target"], a: { entity: "source", point: 1 }, b: { entity: "", point: 0 }, requireTouch: true, snapTolerance: 8 },
    true,
  ]);

  events.length = 0;
  controller.onDown(pointer(30, 20), sk);
  controller.onMove(pointer(36, 24), sk);
  await controller.onUp(pointer(55, 29));
  expect(events).toEqual([{ x: 38, y: 24 }, { x: 55, y: 29 }, true]);
});

test("a selected endpoint and arc body create point-on-arc contact for both coincidence and drag", async () => {
  const sk = sketchView([
    { id: "source", kind: "line", pts: [{ x: 65, y: 45 }, { x: 81, y: 45 }] },
    arc,
  ]);
  const point = { entity: "source", point: 1 };
  const relation = { kind: "pointOnCircle", refs: [arc.id], a: point, b: { entity: "", point: 0 } };
  expect(coincidenceForSelection(sk, [arc.id], [point])).toEqual(relation);
  expect(coincidenceForSelection(sk, ["source"], [point])).toBeNull();
  expect(coincidenceForSelection(sk, [], [point, { entity: arc.id, point: 1 }])?.kind).toBe("coincident");

  const captured: RelationInput[] = [];
  const controller = new SketchController(controllerViewport(sk), {
    previewDrag: async () => sk,
    showDragPreview() {},
    commitDrag: async ({ contacts }) => { if (contacts) captured.push(...contacts); },
  } as SketchHost);
  const pointer = (x: number, y: number) => ({ x, y, sketch: { x, y }, shift: false, ctrl: false });
  controller.onDown(pointer(81, 45), sk);
  controller.onMove(pointer(86, 47), sk);
  await controller.onUp(pointer(86, 47));
  expect(captured).toEqual([{ ...relation, requireTouch: true, snapTolerance: 8 }]);
});

test("Trim supports clicking the arc and uses the final pointer position for a short stroke", async () => {
  const sk = sketchView([arc]);
  const click = { x: Math.SQRT1_2 * 100, y: Math.SQRT1_2 * 100 };
  const events: unknown[] = [];
  const controller = new SketchController(controllerViewport(sk), {
    trimEntity: async (entityId, point) => { events.push([entityId, point]); },
    trimSketch: async (trail) => { events.push(trail); },
  } as SketchHost);
  const pointer = (p: { x: number; y: number }) => ({ ...p, sketch: p, shift: false, ctrl: false });
  controller.setTool("trim");
  controller.onDown(pointer(click), sk);
  await controller.onUp(pointer(click));
  const start = { x: 65, y: 65 }, end = { x: 76, y: 76 };
  controller.onDown(pointer(start), sk);
  await controller.onUp(pointer(end));
  expect(events).toEqual([[arc.id, click], [start, end]]);
});

test("standard planes default to visible in an empty document and hidden while or after sketching", () => {
  const empty = { docType: "part", sketches: [], features: [], bodies: [] } as unknown as Snapshot;
  const sk = sketchView([]);
  expect(defaultStandardPlanesVisible(empty)).toBeTrue();
  expect(defaultStandardPlanesVisible({ ...empty, sketch: sk })).toBeFalse();
  expect(defaultStandardPlanesVisible({ ...empty, sketches: [sk] })).toBeFalse();
});

test("projected edges outrank alignment and a circle through a projected vertex saves the contact", async () => {
  const sk = sketchView([
    { id: "edge", kind: "line", pts: [{ x: 20, y: 40 }, { x: 140, y: 40 }], projection: { edgeTopoId: "f:e1", curveKind: "line" } },
    { id: "vertex", kind: "point", pts: [{ x: 110, y: 85 }], projection: { edgeTopoId: "f:e2", curveKind: "line", endpoint: "start" } },
  ]);
  const objects: { pts: Vec2[]; relations: RelationInput[] }[] = [];
  const controller = new SketchController(controllerViewport(sk), {
    addEntityWithRelations: async (_kind: string, pts: Vec2[], _extra: unknown, inferred: InferredConstraintSpec[]) => {
      objects.push({ pts, relations: toRelationInputs(inferred) });
    },
  } as SketchHost);
  const click = (x: number, y: number) => controller.onDown({ x, y, sketch: { x, y }, shift: false, ctrl: false }, sk);
  controller.setTool("line");
  click(58, 20);
  click(58, 37);
  // With grid snapping off by default, keep the exact x of the first
  // click, intersecting that vertical with the projected edge.
  expect(objects[0]?.pts[0]).toEqual({ x: 58, y: 20 });
  expect(objects[0]?.pts[1]).toEqual({ x: 58, y: 40 });
  expect(objects[0]?.relations.some(r => r.kind === "vertical")).toBeTrue();
  expect(objects[0]?.relations.some((r) => r.kind === "pointOnLine" && r.refs[0] === "edge")).toBeTrue();
  controller.setTool("circle");
  click(110, 110);
  click(110, 85);
  await controller.flushEdits();
  expect(objects[1]?.relations).toEqual([{
    kind: "pointOnCircle", refs: ["__new__"], a: { entity: "vertex", point: 0 }, b: { entity: "", point: 0 },
  }]);
});

test("circle and arc centers are pickable after hovering the rim, and stay visible when selected", async () => {
  const sk = sketchView([arc, { id: "circle", kind: "circle", pts: [{ x: 180, y: 0 }], radius: 50 }]);
  const controller = new SketchController(controllerViewport(sk), {} as SketchHost);
  expect(controller.pickPoint(sk, 0, 0)).toEqual({ entity: "", point: 0 });
  const hover = (x: number, y: number) => controller.onMove({ x, y, sketch: { x, y } }, sk);
  hover(Math.SQRT1_2 * 100, Math.SQRT1_2 * 100);
  expect(controller.pickPoint(sk, 0, 0)).toEqual({ entity: arc.id, point: 0 });
  hover(230, 0);
  expect(controller.pickPoint(sk, 0, 0)).toEqual({ entity: "", point: 0 });
  expect(controller.pickPoint(sk, 180, 0)).toEqual({ entity: "circle", point: 0 });
  const ev = { x: 180, y: 0, sketch: { x: 180, y: 0 }, shift: false, ctrl: false };
  controller.onDown(ev, sk);
  await controller.onUp(ev);
  await Bun.sleep(1850);
  expect(controller.pickPoint(sk, 180, 0)).toEqual({ entity: "circle", point: 0 });
  expect(controller.handleEscape()).toBeTrue();
  expect(controller.pickPoint(sk, 180, 0)).toBeNull();
});

function drawSnaps(entities: Entity[]) {
  const sk = sketchView(entities);
  const lines: {pts: Vec2[]; relations: RelationInput[]}[] = [];
  const controller = new SketchController(controllerViewport(sk), {
    addEntityWithRelations: async (_kind,pts,_extra,inferred) => { lines.push({pts,relations:toRelationInputs(inferred)}); },
  } as SketchHost);
  controller.setTool("line");
  const pointer = (x:number,y:number) => ({x,y,sketch:{x,y},shift:false,ctrl:false});
  return {
    lines,
    flush: () => controller.flushEdits(),
    click: (x:number,y:number) => controller.onDown(pointer(x,y),sk),
    dragTo: async (x:number,y:number) => {
      controller.onMove(pointer(x,y),sk);
      await controller.onUp(pointer(x,y));
    },
  };
}

test("dragging a horizontal line ends at the exact intersection with a sloped segment", async () => {
  const d = drawSnaps([{id:"edge",kind:"line",pts:[{x:60,y:-20},{x:160,y:80}]}]);
  d.click(20,10);
  await d.dragTo(92,13);
  expect(d.lines[0]!.pts).toEqual([{x:20,y:10},{x:90,y:10}]);
  expect(d.lines[0]!.relations.map(r => r.kind).sort()).toEqual(["horizontal","pointOnLine"]);
});

test("a chain carries the shared point but never the preceding direction", async () => {
  const d = drawSnaps([{id:"pt",kind:"point",pts:[{x:100,y:20}]}]);
  d.click(20,20);
  d.click(102,22);
  d.click(102,92);
  await d.flush();
  expect(d.lines[0]!.relations.map(r=>r.kind).sort()).toEqual(["coincident","horizontal"]);
  expect(d.lines[1]!.relations.map(r=>r.kind).sort()).toEqual(["coincident","vertical"]);
  expect(d.lines[1]!.relations.find(r=>r.kind==="coincident")?.a.point).toBe(0);
});

test("a vertical stroke hits a circle at the nearer root and a line intersection keeps both contacts", () => {
  const d = drawSnaps([{id:"rim",kind:"circle",pts:[{x:100,y:100}],radius:50}]);
  d.click(70,10);
  d.click(73,58);
  expect(d.lines[0]!.pts[1]).toEqual({x:70,y:60});
  expect(d.lines[0]!.relations.map(r=>r.kind).sort()).toEqual(["pointOnCircle","vertical"]);
  const pair = drawSnaps([
    {id:"a",kind:"line",pts:[{x:50,y:0},{x:150,y:100}]},
    {id:"b",kind:"line",pts:[{x:50,y:60},{x:150,y:-40}]},
  ]);
  pair.click(20,30);
  pair.click(81,32);
  expect(pair.lines[0]!.relations.map(r=>r.kind).sort()).toEqual(["horizontal","pointOnLine","pointOnLine"]);
});

test("a nearby endpoint can align a free first click but never moves the origin", () => {
  const target: Entity = {id:"pt",kind:"point",pts:[{x:100,y:22}]};
  const d = drawSnaps([target]);
  d.click(20,20);
  d.click(100,20);
  expect(d.lines[0]!.pts).toEqual([{x:20,y:22},{x:100,y:22}]);
  expect(d.lines[0]!.relations.map(r=>r.kind).sort()).toEqual(["coincident","horizontal"]);
  const anchored = drawSnaps([{...target,pts:[{x:100,y:2}]}]);
  anchored.click(0,0);
  anchored.click(100,0);
  expect(anchored.lines[0]!.pts).toEqual([{x:0,y:0},{x:100,y:2}]);
  expect(anchored.lines[0]!.relations).toHaveLength(2);
  expect(anchored.lines[0]!.relations.map(r=>[r.kind,r.b.entity])).toContainEqual(["coincident",""]);
});

test("angular witnesses use the actual line intersection and the opposite sector closest to the label", () => {
  const a: Entity = { id: "a", kind: "line", pts: [{x: 5,y: 2},{x: 9,y: 2}] };
  const b: Entity = { id: "b", kind: "line", pts: [{x: 4,y: 3},{x: 7,y: 6}] };
  const sk = sketchView([a,b]);
  const c = { ...dimension("angle", 45), refs: ["a","b"], pos: { x: -5, y: -4 } };
  const witnesses = computeConstraintDimGeometry(sk,c)!;
  expect(witnesses[0]!.a).toEqual(a.pts[0]!);
  expect(witnesses[0]!.b.x).toBeCloseTo(-7, 10);
  expect(witnesses[0]!.b.y).toBeCloseTo(2, 10);
  expect(witnesses[1]!.a).toEqual(b.pts[0]!);
  for (const seg of witnesses.slice(2)) {
    for (const p of [seg.a,seg.b]) {
      expect(Math.hypot(p.x-3,p.y-2)).toBeCloseTo(10,9);
      expect(p.x).toBeLessThan(3);
      expect(p.y).toBeLessThanOrEqual(2+1e-10);
    }
  }
  const last=witnesses.at(-1)!.b;
  expect(last.x-3).toBeCloseTo(-Math.sqrt(50),8);
  expect(last.y-2).toBeCloseTo(-Math.sqrt(50),8);
  const reverse = computeConstraintDimGeometry(sk,{...c,refs:["b","a"]})!;
  expect(reverse[2]!.a.x).toBeCloseTo(last.x,9);
  const outside = {x:3,y:18};
  expect(computeConstraintDimGeometry(sk,{...c,pos:outside})!.at(-1)!.b).toEqual(outside);
  expect(computeConstraintDimGeometry(sk,{...c,refs:["a","a"]})).toBeNull();
});

test("explicit origin is a valid text anchor and outlying distances have a continuous leader", () => {
  const a: Entity={id:"edge",kind:"line",pts:[{x:3,y:5},{x:13,y:5}]};
  const sk=sketchView([a]);
  const c={...dimension("distance",10),a:{entity:a.id,point:0},b:{entity:a.id,point:1},pos:origin,dir:"horizontal",labelPlaced:true};
  const lines=computeConstraintDimGeometry(sk,c)!;
  expect(lines[0]!.b).toEqual({x:3,y:0});
  expect(lines.at(-1)).toEqual({a:lines[0]!.b,b:origin});
  expect(computeConstraintDimGeometry(sk,{...c,labelPlaced:false})![0]!.b.y).toBe(13);
  expect(computeConstraintDimGeometry(sk,{...c,pos:{x:8,y:1}})).toHaveLength(3);
});
