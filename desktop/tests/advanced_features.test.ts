import { expect, test } from "bun:test";
import { blendSources, blendDraft } from "../src/ui_blend";
import type { FeatureInput, Snapshot } from "../src/mygo";
import { defaultDraft, type FeatureDraft } from "../src/ui";
import { applyPartAdvDraftToInput, editFeatureDatums, resizeRadiusStations, scaleMode } from "../src/ui_part_adv";
import { activeFeatureCommand, canThicken, knitSources, replacedSheets, surfaceDraft, surfaceInput, surfaceUnavailable } from "../src/ui_surface";

const snap = {
  docType:"part", sketches:["a","b","c","d"].map(id=>({id})),
  bodies:[], features:[{id:"x"},{id:"y"},{id:"z"}],
  surfaces:[{featureId:"x"},{featureId:"y"},{featureId:"z"}],
} as Snapshot;

test("solid trim chains keep ordered edges and their support faces",()=>{
  const edges=["edge:a|b#0","edge:b|c#0","edge:d|e#0","edge:e|f#0"];
  const draft=surfaceDraft(snap,"surface:blend",[],edges);
  expect(draft.kind).toBe("surfaceNurbs");
  expect(draft.net?.trimChains?.map(c=>c.edges.map(e=>e.faceTopoId))).toEqual([["a","b"],["d","e"]]);
  expect(()=>surfaceDraft(snap,"surface:blend",[],[edges[0]!,"edge:b|c#1"])).toThrow();
  for (const suffix of ["p", "j"]) {
    const branch="edge:a|b#0@0123456789abcdef01234567@"+suffix;
    const pair=surfaceDraft(snap,"surface:blend",[],[branch+"+",branch+"-"]);
    expect(pair.net?.trimChains?.map(c=>c.edges[0])).toEqual(["+","-"].map(sign=>({edgeTopoId:branch+sign,faceTopoId:"a"})));
    expect(()=>surfaceDraft(snap,"surface:blend",[],[branch+"+~1",branch+"-"])).toThrow();
  }
  expect(surfaceDraft(snap,"surface:blend",[],Array.from({length:160},(_,i)=>`edge:a${i}|b#0`)).net?.trimChains?.[0]?.edges.length).toBe(80);
});

test("Coons boundary blend excludes trimmed legacy sheets and respects consumption order", () => {
  const model = {...snap, featureDetails:[
    {id:"x",params:{kind:"surfaceBoundary",profileSketchIds:["a","b","c","d"]}},
    {id:"y",params:{kind:"surfaceNurbs"}},
    {id:"z",params:{kind:"surfaceBoundary"}},
  ],surfaces:[{featureId:"x"},{featureId:"y"},{featureId:"z",surface:{planarArcTrim:true}}]} as Snapshot;
  expect([...blendSources(model).keys()]).toEqual(["x","y"]);
  const draft = blendDraft(model,["surface:x","surface:y"],[]);
  expect(draft.surfaceIds).toEqual(["x","y"]);
  expect(draft.blendEnds?.map(e=>e.side)).toEqual(["u1","u0"]);
  model.featureDetails!.push({id:"sew",params:{kind:"surfaceKnit",surfaceIds:["x","y"]}} as NonNullable<Snapshot["featureDetails"]>[number]);
  expect(blendSources(model).size).toBe(0);
  expect(blendSources(model,"sew").size).toBe(2);
});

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
  expect(input("loft",{profileSketchIds:["a","b","c"],loftContinuity:"natural"}).loftContinuity).toBe("natural");
});

test("natural loft sheets keep multiple sections and exclude unsupported offsets even after a trim", () => {
  const d = {...defaultDraft("surfaceLoft",null,snap),profileSketchIds:["a","b","c"],loftContinuity:"natural"};
  const input = surfaceInput(d,d as FeatureInput);
  expect(input.loftContinuity).toBe("natural");
  expect(input.profileSketchIds).toEqual(["a","b","c"]);
  expect(surfaceInput({...d,loftContinuity:"normal"},input).loftContinuity).toBeUndefined();
  const doc = {...snap,featureDetails:[
    {id:"x",params:input}, {id:"y",params:{kind:"surfaceTrim",sourceFeature:"x"}},
    {id:"z",params:{kind:"surfaceLoft"}},
  ]} as Snapshot;
  expect(canThicken(doc,"x")).toBeFalse();
  expect(canThicken(doc,"y")).toBeFalse();
  expect(canThicken(doc,"z")).toBeTrue();
});

test("surface-to-surface blend picks opposite traversals and excludes later or consumed sources", () => {
  const a = {kind:"surfaceNurbs",net:{degreeU:1,degreeV:1,
    points:[[[-8,0,0],[0,0,0]],[[-8,5,0],[0,5,0]]]}};
  const b = {kind:"surfaceBoundary",network:{
    points:[[[5,5,1],[5,0,1]],[[10,5,2],[10,0,2]]]}};
  const bare = {...snap,sketches:[],featureDetails:[{id:"x",params:a},{id:"y",params:b}]} as Snapshot;
  const patch = surfaceDraft(bare,"surface:blend",[]);
  const d = {...defaultDraft("surfaceBlend",null,bare),...patch};
  expect(surfaceUnavailable(bare,"surface:blend")).toBe("");
  expect(patch.surfaceIds).toEqual(["x","y"]);
  expect(patch.blendEnds).toEqual([{side:"u1",continuity:"G2"},{side:"v0",continuity:"G2",reverse:true}]);
  expect(surfaceDraft(bare,"surface:blend",["feature:y","surface:x"]).surfaceIds).toEqual(["y","x"]);
  const input = surfaceInput({...d,sketchId:"residue",profileSketchIds:["a","b"]},d as FeatureInput);
  expect(input.profileSketchIds).toEqual([]);
  expect(input.sketchId).toBe("");
  expect(input.continuity).toBeUndefined();
  expect(input.blendEnds).toEqual(patch.blendEnds);
  const after = {...bare,featureDetails:[...bare.featureDetails!,{id:"k",params:{kind:"surfaceKnit",surfaceIds:["x","y"]}},{id:"later",params:a}]} as Snapshot;
  expect(surfaceUnavailable(after,"surface:blend")).toBeTruthy();
  const mixed = {...bare,sketches:snap.sketches};
  expect(surfaceDraft(mixed,"surface:blend",["sketch:a","sketch:b"]).surfaceIds).toBeUndefined();
  expect(surfaceDraft(mixed,"surface:blend",["surface:y"]).surfaceIds).toEqual(["y","x"]);
});

test("strict mode enables a direct NURBS wall and excludes trimmed or approximate sheets", () => {
  const raw = {...snap,surfaces:[{featureId:"x"},{featureId:"y"},{featureId:"z",surface:{approxInput:true}}],
    featureDetails:[{id:"x",params:{kind:"surfaceNurbs"}},{id:"y",params:{kind:"surfaceTrim",sourceFeature:"x"}},
      {id:"z",params:{kind:"surfaceNurbs"}}]} as Snapshot;
  expect(surfaceUnavailable(raw,"surface:thicken")).toContain("仅允许精确重建");
  expect(canThicken(raw,"x")).toBeFalse();
  const strict = {...raw,kernel:{required:true}} as Snapshot;
  expect(surfaceUnavailable(strict,"surface:thicken")).toBe("");
  expect(canThicken(strict,"x")).toBeTrue();
  expect(canThicken(strict,"y")).toBeFalse();
  expect(canThicken(strict,"z")).toBeFalse();
  const patch = surfaceDraft(strict,"surface:thicken",["surface:x"]);
  expect(patch.sourceFeature).toBe("x");
  const d = {...defaultDraft("thicken",null,strict),...patch,midplane:true,reverse:true};
  const input = surfaceInput(d,d as FeatureInput);
  expect(input.midplane).toBeTrue();
  expect(input.reverse).toBeFalse();
  expect(input.sourceFeature).toBe("x");
});

test("point pattern anchors survive preview and editing without leaking to other features", () => {
  const d = defaultDraft("sketchPattern", null, snap);
  const automatic = applyPartAdvDraftToInput(d, d as FeatureInput);
  expect(automatic.patternOrigin).toBeUndefined();
  const origin = {x:0, y:-3.125, z:6.75};
  const preview = applyPartAdvDraftToInput({...d, patternOrigin:origin}, automatic);
  expect(preview.patternOrigin).toEqual(origin);
  expect(preview.patternOrigin).not.toBe(origin);
  const edited = {...d, ...preview, editingFeatureId:"pattern"} as FeatureDraft;
  expect(applyPartAdvDraftToInput(edited, preview).patternOrigin).toEqual(origin);
  expect(applyPartAdvDraftToInput({...edited, patternOrigin:undefined}, preview).patternOrigin).toBeUndefined();
  expect(applyPartAdvDraftToInput({...edited, kind:"curvePattern"}, preview).patternOrigin).toBeUndefined();
  expect(()=>applyPartAdvDraftToInput({...edited, patternOrigin:{...origin,x:NaN}},preview)).toThrow("定位点");
});

test("reopening a scale preserves XYZ overrides without the transient UI flag", () => {
  const d = {...defaultDraft("scale",null,snap), scaleFactor:2, scaleX:1.5, scaleY:.8, scaleZ:1.25};
  const input = applyPartAdvDraftToInput(d,d as FeatureInput);
  expect([input.scaleFactor,input.scaleX,input.scaleY,input.scaleZ]).toEqual([2,1.5,.8,1.25]);
  const uniform = {...d,...scaleMode({...d,scaleFactor:0},true)};
  const edited = applyPartAdvDraftToInput(uniform,uniform as FeatureInput);
  expect([edited.scaleFactor,edited.scaleX,edited.scaleY,edited.scaleZ]).toEqual([1.5,undefined,undefined,undefined]);
});

test("reopening a named datum preserves the exact mirror plane and circular axis", () => {
  for (const [kind,axis,mirrorPlane] of [
    ["mirror","","plane-12"],["circularPattern","ax-6",""],["mirror","","Left"],["circularPattern","x",""],
  ] as const) {
    const d = {...defaultDraft(kind,null,snap),...editFeatureDatums({kind,axis,mirrorPlane})};
    const input = applyPartAdvDraftToInput(d,d as FeatureInput);
    if (kind==="mirror") expect(input.mirrorPlane).toBe(mirrorPlane);
    else expect(input.axis).toBe(axis);
  }
});
