import { expect, test } from "bun:test";
import type { FeatureInput, Snapshot } from "../src/mygo";
import { defaultDraft } from "../src/ui";
import { replacedSheet, surfaceDraft, surfaceInput, surfaceUnavailable } from "../src/ui_surface";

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
