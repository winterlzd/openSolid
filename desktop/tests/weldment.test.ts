import { expect, test } from "bun:test";
import type { Snapshot } from "../src/mygo";
import { defaultWeldmentDraft } from "../src/ui_weldment";
import { weldmentFields, weldmentInput } from "../src/mechanical_input";

test("switching weld size modes sends just the active dimensions and keeps both seam offsets",()=>{
  const snap={ bodies:[], sketches:[] } as unknown as Snapshot;
  const d=defaultWeldmentDraft("weldBead",snap,[]);
  d.original={weldLeg:4,weldLeg2:6,material:"steel"};
  d.weldLeg=3;
  d.weldLeg2=4;
  d.weldThroat=2.4;
  d.weldOffset=2;
  d.weldEndOffset=5;
  d.reverse=true;
  const check=(mode: typeof d.weldMode,leg:number,other:number,throat:number)=>{
    d.weldMode=mode;
    const input=weldmentInput(d);
    expect(input.reverse).toBe(true);
    expect(input.weldment).toMatchObject({weldLeg:leg,weldLeg2:other,weldThroat:throat,
      material:"steel",weldOffset:2,weldEndOffset:5});
    const {fields,choices}=weldmentFields(d,snap,[]);
    expect(choices.weldMode!.map(c=>c.id)).toEqual(["equal","unequal","throat"]);
    expect("weldLeg" in fields).toBe(leg>0);
    expect("weldLeg2" in fields).toBe(other>0);
    expect("weldThroat" in fields).toBe(throat>0);
    expect(fields.weldEndOffset).toBe(5);
  };
  check("equal",3,0,0);
  check("unequal",3,4,0);
  check("throat",0,0,2.4);
  expect(d.original.weldLeg2).toBe(6);
});
