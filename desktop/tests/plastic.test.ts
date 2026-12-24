import { expect, test } from "bun:test";
import type { Snapshot } from "../src/mygo";
import type { FeatureDraft } from "../src/ui";
import {initialPlastic,plasticFields,ruleSummary,setBossRibs} from "../src/ui_plastic";

test("radial supports use the latest wall and stay local to the screw boss",()=>{
  const boss={...initialPlastic("boss"),rotation:37,nominalWall:3,x:-15};
  const next=setBossRibs(boss,true);
  expect(boss.ribCount).toBeUndefined();
  expect([next.ribCount,next.ribThickness,next.ribLength]).toEqual([4,1.5,6]);
  expect(setBossRibs({...next,ribCount:3},true).ribCount).toBe(3);
  expect(setBossRibs(next,false)).toEqual(boss);
  const narrow=setBossRibs({...boss,bore:.2,thickness:.1},true);
  expect(narrow.ribThickness).toBe(.2);
  const plain=initialPlastic("rib");
  expect(setBossRibs(plain,true)).toBe(plain);
});

test("native boss commands publish just active parameters and the same dimensionless ratios",()=>{
  const snapshot={bodies:[]} as unknown as Snapshot;
  const read=(kind:string,on:boolean)=>plasticFields({plastic:setBossRibs(initialPlastic(kind),on),faces:[],op:"boss"} as unknown as FeatureDraft,snapshot).fields;
  const regular=read("boss",false);
  expect(regular.bossRibs).toBe(false);
  expect(regular.plastic).not.toHaveProperty("ribLength");
  const ribbed=read("boss",true);
  expect(ribbed.bossRibs).toBe(true);
  expect(ribbed.plastic).toMatchObject({ribCount:4,ribThickness:1.25,ribLength:5,bore:3,height:9});
  expect(read("lip",true)).not.toHaveProperty("bossRibs");
  const report=ruleSummary({outerDiameter:12.7,ribRatio:.45,ribReach:25.4,hints:[]},"IPS");
  expect(report).toContain("外径 0.5 in");
  expect(report).toContain("轴心至筋端 1 in");
  expect(report).toContain("45.0%");
});
