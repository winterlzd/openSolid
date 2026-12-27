import { expect, test } from "bun:test";
import type { AssemblyView, Snapshot } from "../src/mygo";
import { hiddenIsolation, isolationAssembly, isolationTargets } from "../src/isolation";

function assembly(): AssemblyView {
  return {
    components: [
      {id:"a", hidden:true}, {id:"b", suppressed:true}, {id:"c", displayStyle:"wire"},
      {id:"d"}, {id:"e", transparent:true},
    ],
    leaves:[{id:"a/1", ownerId:"a", hidden:true}, {id:"c/1", ownerId:"c", geometryOf:"a/1"},
      {id:"c/2", ownerId:"c", hidden:true}, {id:"d/1", ownerId:"d"}],
  } as AssemblyView;
}

test("isolating a subassembly keeps its leaves and shared geometry available without mutating the model",()=>{
  const source=assembly(), initial=structuredClone(source);
  expect(isolationAssembly(source)).toBe(source);
  for (const mode of ["hidden","wire","transparent"]) {
    const result=isolationAssembly(source,{mode,ids:["c"]});
    expect(result.components.slice(0,3)).toEqual(initial.components.slice(0,3));
    expect(result.leaves!.slice(0,3)).toEqual(initial.leaves!.slice(0,3));
    const props=mode==="hidden"?{hidden:true}:mode==="wire"?{displayStyle:"wire"}:{displayStyle:"shaded",transparent:true};
    expect(result.components[3]).toMatchObject(props);
    expect(result.leaves![3]).toMatchObject(props);
    expect(result.leaves![1]).toBe(source.leaves![1]!);
    expect(source).toEqual(initial);
  }
});

test("context isolation respects multi-selection, excludes hidden items and rejects the full set",()=>{
  const s={assembly:assembly()} as Snapshot;
  expect(isolationTargets(s,"a",["c"])).toEqual([]);
  expect(isolationTargets(s,"c",["b","a","e","c","e"])).toEqual(["c","e"]);
  expect(isolationTargets(s,"d",["c","e"])).toEqual(["d"]);
  expect(isolationTargets(s,"d",["c","d","e"])).toEqual([]);
  const part={bodies:[{id:"body1"},{id:"body2",hidden:true},{id:"body3"},{id:"body4"}],
    isolation:{ids:["body1","body3"],mode:"hidden"}} as Snapshot;
  expect(isolationTargets(part,"body1",["body1","body2","body3"])).toEqual(["body1","body3"]);
  expect(isolationTargets(part,"body2",[])).toEqual([]);
  expect(hiddenIsolation(part)).toEqual(new Set(["body1","body3"]));
  part.isolation!.mode="transparent";
  expect(hiddenIsolation(part)).toBeUndefined();
});
