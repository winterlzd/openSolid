import { expect, test } from "bun:test";
import type { FeatureInput, Snapshot } from "../src/mygo";
import { defaultDraft, type FeatureDraft } from "../src/ui";
import { applyPartAdvDraftToInput, resizeRadiusStations } from "../src/ui_part_adv";
import { activeFeatureCommand, knitSources, replacedSheets, surfaceDraft, surfaceInput, surfaceUnavailable } from "../src/ui_surface";

const snap = {
  docType:"part", sketches:["a","b","c","d"].map(id=>({id})),
  bodies:[], features:[{id:"x"},{id:"y"},{id:"z"}],
  surfaces:[{featureId:"x"},{featureId:"y"},{featureId:"z"}],
} as Snapshot;

function sheet(command: string, selected: string[] = []) {
  const patch = surfaceDraft(snap,command,selected);
  const d = {...defaultDraft(patch.kind!,null,snap),...patch};
  expect(activeFeatureCommand(d.kind,d.op)).toBe(command);
  return surfaceInput(d,d as FeatureInput);
}

test("advanced sheets use ordered profiles, single loop or sheet IDs exclusively", () => {
  const boundary = sheet("surface:boundary", ["sketch:b","sketch:d","sketch:a","sketch:c"]);
  expect(boundary.profileSketchIds).toEqual(["b","d","a","c"]);
  expect([boundary.sketchId,boundary.secondSketchId]).toEqual(["b","d"]);
  const blend = sheet("surface:blend",["sketch:c","sketch:b"]);
  expect(blend.profileSketchIds).toEqual(["c","b"]);
  expect(blend.continuity).toBe("G2");
  const fill = sheet("surface:fill",["sketch:d"]);
  expect(fill.sketchId).toBe("d");
  expect(fill.profileSketchIds).toEqual([]);
  const knit = sheet("surface:knit",["surface:x","feature:z"]);
  expect(knit.surfaceIds).toEqual(["x","z"]);
  expect(knit.sketchId).toBe("");
  for (const input of [boundary,blend,fill,knit]) {
    expect(input.op).toBe("surface");
    expect(input.merge).toBe(false);
    const edited = {...defaultDraft(input.kind,null,snap),...input} as FeatureDraft;
    expect(surfaceInput(edited,input)).toEqual(input);
  }
});

test("sheet commands reject too few inputs before opening a tool", () => {
  const empty = {...snap, sketches:[], surfaces:[]};
  for (const command of ["surface:boundary","surface:fill","surface:blend","surface:knit"]) {
    expect(surfaceUnavailable(empty,command)).toBeTruthy();
    expect(surfaceUnavailable(snap,command)).toBe("");
  }
  expect(surfaceUnavailable({...snap,sketches:snap.sketches.slice(1)},"surface:boundary")).toBeTruthy();
  expect(surfaceUnavailable({...snap,sketches:[]},"surface:knit")).toBe("");
  const tooMany = Array.from({length:17},(_,i)=>({featureId:String(i)}));
  expect(()=>surfaceDraft({...snap,surfaces:tooMany} as Snapshot,"surface:knit",tooMany.map(s=>"surface:"+s.featureId))).toThrow();
});

test("knit previews follow consumed inputs through later trim; editing excludes descendants", () => {
  const input = sheet("surface:knit",["surface:x","surface:y"]);
  const d = {...defaultDraft(input.kind,null,snap),...input} as FeatureDraft;
  expect(replacedSheets(snap,d)).toEqual(["x","y"]);
  const after = {...snap, surfaces:[{featureId:"z"},{featureId:"t"}],
    features:[...snap.features,{id:"k"},{id:"t"}],
    featureDetails:[{id:"z",params:{kind:"surfaceFill"}},{id:"k",params:input},{id:"t",params:{kind:"surfaceTrim",sourceFeature:"k"}}],
  } as Snapshot;
  expect([...knitSources(after,{...d,editingFeatureId:"k"}).keys()]).toEqual(["x","y","z"]);
  const upstream = {...defaultDraft("surfaceFill",null,after),editingFeatureId:"x"};
  expect(replacedSheets(after,upstream)).toEqual(["t"]);
});

test("fillet editor retains end radii, separates legacy data and disables tangent propagation", () => {
  const radii = resizeRadiusStations([1,3,2],5);
  expect(radii).toEqual([1,2,3,2.5,2]);
  expect(resizeRadiusStations(radii,2)).toEqual([1,2]);
  const legacy = {...defaultDraft("fillet",null,snap),filletType:"variable",radiusStart:3,radiusEnd:5};
  expect(applyPartAdvDraftToInput(legacy,legacy as FeatureInput).radiusEnd).toBe(5);
  const d = {...legacy,radiusStations:radii};
  const input = applyPartAdvDraftToInput(d,{...d,tangentProp:true} as FeatureInput);
  expect(input.radiusStart).toBeUndefined();
  expect(input.radiusStations).toEqual(radii);
  expect(input.tangentProp).toBe(false);
  expect(applyPartAdvDraftToInput({...d,filletType:"constant"},input).radiusStations).toBeUndefined();
});

test("shell, sweep and smooth loft send only applicable advanced fields", () => {
  const extra = {faceThickness:{"f2:side:1":3},endScale:1.5,loftContinuity:"normal"};
  const input = (kind:string,patch: Partial<FeatureDraft> = {}) => {
    const d = {...defaultDraft(kind,null,snap),...extra,...patch};
    return applyPartAdvDraftToInput(d,d as FeatureInput);
  };
  expect(input("shell").faceThickness).toEqual(extra.faceThickness);
  expect(input("sweep").faceThickness).toBeUndefined();
  expect(input("sweep").endScale).toBe(1.5);
  expect(input("sweep",{endScale:1}).endScale).toBeUndefined();
  expect(input("loft").loftContinuity).toBe("normal");
  expect(input("loft",{ruled:true}).loftContinuity).toBeUndefined();
  expect(input("loft",{guideSketchIds:["g"]}).loftContinuity).toBeUndefined();
  expect(input("loft",{profileSketchIds:["a","b","c"]}).loftContinuity).toBeUndefined();
});
