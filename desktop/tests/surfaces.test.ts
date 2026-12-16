import { expect, test } from "bun:test";
import type { FeatureInput, Snapshot } from "../src/mygo";
import { defaultDraft } from "../src/ui";
import { activeFeatureCommand, canThicken, replacedSheet, surfaceDraft, surfaceInput, surfaceUnavailable } from "../src/ui_surface";

const snap = {
  docType:"part", sketches:[{id:"a"},{id:"b"},{id:"c"}], bodies:[],
  features:[{id:"x"},{id:"y"},{id:"z"},{id:"k",suppressed:true}],
  featureDetails:[
    {id:"x",params:{kind:"surfaceLoft"}},
    {id:"y",params:{kind:"surfaceTrim",sourceFeature:"x"}},
    {id:"z",params:{kind:"surfaceTrim",sourceFeature:"y"}},
    {id:"k",params:{kind:"surfaceTrim",sourceFeature:"z"}},
  ],
  surfaces:[{featureId:"z"},{featureId:"import"}],
} as Snapshot;

function draft(command: string, selected: string[] = []) {
  const patch = surfaceDraft(snap,command,selected);
  return { ...defaultDraft(patch.kind!,null,snap),...patch };
}

test("section order follows selection, sheet creation drops solid defaults", () => {
  const d = draft("surface:loft",["sketch:c","sketch:a","sketch:b"]);
  const input = surfaceInput(d, d as FeatureInput);
  expect(input.profileSketchIds).toEqual(["c","a","b"]);
  expect([input.sketchId,input.secondSketchId]).toEqual(["c","a"]);
  expect(input.op).toBe("surface");
  expect(input.merge).toBe(false);
  expect(input.endCondition).toBeUndefined();
  expect(input.depth2).toBeUndefined();
  expect(input.depth).toBe(0);
  expect(surfaceInput({...d,both:true,depth:10,reverse:true},input).reverse).toBe(false);
});

test("trim selection can come from the viewport, a history node or an imported sheet", () => {
  for (const key of ["surface:z","feature:z"]) {
    const d = draft("surface:trim",[key,"refPlane:p"]);
    expect(d.sourceFeature).toBe("z");
    expect(d.trimPlane).toBe("p");
    expect(replacedSheet(snap,d)).toBe("z");
  }
  const imported = draft("surface:trim",["surface:import","plane:Front"]);
  expect(imported.trimPlane).toBe("Front");
  expect(replacedSheet(snap,imported)).toBe("import");
  expect(replacedSheet(snap,{...draft("surface:loft"),editingFeatureId:"x"})).toBe("z");
});

test("surface commands require suitable documents and keep independent direction depths", () => {
  const empty = {...snap,surfaces:[],sketches:[]};
  for (const cmd of ["surface:extrude","surface:loft","surface:trim"]) {
    expect(surfaceUnavailable(empty,cmd)).toBeTruthy();
    expect(surfaceUnavailable(snap,cmd)).toBe("");
    expect(surfaceUnavailable({...snap,docType:"assembly"},cmd)).toBeTruthy();
  }
  const d = draft("surface:extrude",["sketch:b"]);
  expect(d.sketchId).toBe("b");
  const input=surfaceInput({...d,both:true,depth2:37}, d as FeatureInput);
  expect(input.depth2).toBe(37);
  const sym=surfaceInput({...d,midplane:true},input);
  expect(sym.depth2).toBeUndefined();
  expect(sym.endCondition).toBe("midplane");
  expect(sym.both).toBe(false);
});

test("a wall consumes only an analytic sheet, never an imported or approximate one",()=>{
  expect(canThicken(snap,"z")).toBe(true);
  expect(canThicken(snap,"x")).toBe(false);
  expect(canThicken(snap,"import")).toBe(false);
  expect(surfaceUnavailable({...snap,surfaces:snap.surfaces!.slice(1)},"surface:thicken")).toBeTruthy();
  const approximate = {...snap, surfaces:[{...snap.surfaces![0]!,surface:{approxInput:true,boundaryLoops:1,boundaryLength:50}}]};
  expect(canThicken(approximate,"z")).toBe(false);
  const d=draft("surface:thicken",["surface:z"]);
  expect(d.thickness).toBe(2);
  const input=surfaceInput({...d,reverse:true,midplane:true},d as FeatureInput);
  expect(input.op).toBe("boss");
  expect(input.sourceFeature).toBe("z");
  expect(input.reverse).toBe(false);
  expect(input.midplane).toBe(true);
  expect(input.merge).toBe(false);
  expect(input.depth2).toBeUndefined();
  expect(input.endCondition).toBeUndefined();
});

test("highlight follows the actual solid and sheet commands",()=>{
  expect(activeFeatureCommand("surfaceLoft","boss")).toBe("surface:loft");
  expect(activeFeatureCommand("thicken","boss")).toBe("surface:thicken");
  expect(activeFeatureCommand("loft","cut")).toBe("loftCut");
  expect(activeFeatureCommand("loft","boss")).toBe("loft");
  expect(activeFeatureCommand("revolve","cut")).toBe("revolveCut");
  expect(activeFeatureCommand("hole","cut")).toBe("hole");
});

test("facing end sections are suggested in either selection order and explicit sketch picks take precedence", () => {
  const plane = (z:number, normal=1)=>({origin:{x:0,y:0,z},xdir:{x:1,y:0,z:0},ydir:{x:0,y:normal,z:0}});
  const a = {id:"a",plane:plane(0)}, b={id:"b",plane:plane(8)}, c={id:"c",plane:plane(32)};
  const scene = {
    docType:"part", sketches:[a,b,c],
    features:[{id:"front"},{id:"rear"}],
    featureDetails:[
      {id:"front",params:{kind:"surfaceLoft",loftContinuity:"natural",profileSketchIds:["a","b"]}},
      {id:"rear",params:{kind:"surfaceExtrude",sketchId:"c",depth:8,reverse:true}},
    ],
    surfaces:["front","rear"].map(featureId=>({featureId,surface:{boundaryLoops:2}})),
  } as unknown as Snapshot;
  const forward = surfaceDraft(scene,"surface:blend",["surface:front","surface:rear"]);
  expect(forward.surfaceIds).toEqual(["front","rear"]);
  expect(forward.blendEnds?.map(e=>e.side)).toEqual(["v1","v0"]);
  const back=surfaceDraft(scene,"surface:blend",["feature:rear","feature:front"]);
  expect(back.surfaceIds).toEqual(["rear","front"]);
  expect(back.blendEnds?.map(e=>e.side)).toEqual(["v0","v1"]);
  const profiles=surfaceDraft(scene,"surface:blend",["sketch:c","sketch:b"]);
  expect(profiles.profileSketchIds).toEqual(["c","b"]);
  expect(profiles.surfaceIds).toBeUndefined();
  c.plane=plane(24,-1);
  const flip=surfaceDraft(scene,"surface:blend",[]);
  expect(flip.blendEnds?.[1]).toMatchObject({side:"v1",reverse:true,continuity:"G2"});
  scene.surfaces![0]!.surface!.approxInput=true;
  expect(surfaceDraft(scene,"surface:blend",[]).surfaceIds).toBeUndefined();
});
