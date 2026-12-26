import { expect, test } from "bun:test";
import { defaultSettings, normalizeSettings, settingsPages } from "../src/settings";

test("experimental SOLIDWORKS saves require explicit opt-in and survive persisted settings", () => {
  expect(defaultSettings().defaultSolidWorks).toBe(false);
  expect(normalizeSettings({}).defaultSolidWorks).toBe(false);
  expect(normalizeSettings(JSON.parse('{"defaultSolidWorks":"true"}')).defaultSolidWorks).toBe(false);
  const on = normalizeSettings({}, {defaultSolidWorks:"true"});
  expect(normalizeSettings(JSON.parse(JSON.stringify(on))).defaultSolidWorks).toBe(true);
  const row = settingsPages(on).flatMap(p=>p.rows).find(r=>r.key==="defaultSolidWorks");
  expect(row?.label).toContain("实验性");
  expect(row?.reset).toBe("false");
});

test("exact export verification is opt-in for new and existing profiles", () => {
  expect(defaultSettings().verifyExactExport).toBe(false);
  expect(normalizeSettings({ defaultSolidWorks: true }).verifyExactExport).toBe(false);
  expect(normalizeSettings(JSON.parse('{"verifyExactExport":"true"}')).verifyExactExport).toBe(false);
  const on = normalizeSettings({}, { verifyExactExport: "true" });
  expect(normalizeSettings(JSON.parse(JSON.stringify(on))).verifyExactExport).toBe(true);
  const row = settingsPages(on).find(p => p.title === "保存")?.rows.find(r => r.key === "verifyExactExport");
  expect(row?.label).toContain("STEP");
  expect(row?.reset).toBe("false");
});

test("each system setting has one control with a valid reset value", () => {
  const defaults = defaultSettings();
  const keys = Object.entries(defaults).flatMap(([k, v]) => typeof v === "object" ? Object.keys(v).map(f => `${k}.${f}`) : [k]);
  const pages = settingsPages(defaults);
  expect(pages.flatMap(p => p.rows.map(r => r.key)).sort()).toEqual(keys.sort());
  for (const {rows} of pages) for (const row of rows) {
    expect(row.reset).toBe(row.value);
    expect(row.labels.length).toBe(row.ids.length);
    if (row.kind === "select") expect(row.ids).toContain(row.reset);
    if (row.requires) expect(rows.some(r => r.key === row.requires)).toBe(true);
  }
});

test("older preferences preserve explicit false and gain defaults, invalid individual fields are ignored", () => {
  const old = JSON.parse('{"gbViews":true,"controls":{"motionBlur":false,"arrowDegrees":33},"sketch":{"snapping":false},"recoveryMinutes":0}');
  const result = normalizeSettings(old);
  expect(result).toMatchObject({gbViews:true, windowBlur:true, recoveryMinutes:1,
    controls:{motionBlur:false,arrowDegrees:15,rotationSpeed:100}, sketch:{snapping:false, midpoint:true}});
  expect(normalizeSettings({ ...old, controls:false }).controls).toEqual(defaultSettings().controls);
});

test("native dialog edits are typed, independent of motion blur and restricted to known options", () => {
  const edits = { windowBlur:"false", "controls.rotationSpeed":"150", "controls.animate":"false", "sketch.gridStep":"0.5",
    "viewportFont.customFamily":" A;B\n", "controls.pickRadius":"-2", "backup":"no", unknown:"42" };
  const result = normalizeSettings(defaultSettings(), edits);
  expect(result).toMatchObject({ windowBlur:false, backup:true, controls:{ motionBlur:true, rotationSpeed:150, animate:false, pickRadius:100 },
    sketch:{ gridStep:0.5 }, viewportFont:{ customFamily:"AB" } });
  expect(result).not.toHaveProperty("unknown");
  const reset = Object.fromEntries(settingsPages(result).flatMap(p => p.rows.map(row => [row.key,row.reset])));
  expect(normalizeSettings(result,reset)).toEqual(defaultSettings());
});

test("software sampling is a Linux and Windows restart setting with a conservative fallback",()=>{
  const keys=(platform:string)=>settingsPages(defaultSettings(),platform).flatMap(p=>p.rows).map(r=>r.key);
  expect(keys("linux")).toContain("softwareSampling");
  expect(keys("win32")).toContain("softwareSampling");
  expect(keys("darwin")).not.toContain("softwareSampling");
  for(const item of ["speed","auto","quality"]){
    expect(normalizeSettings({},{softwareSampling:item}).softwareSampling).toBe(item);
  }
  expect(normalizeSettings({},{softwareSampling:"garbage"}).softwareSampling).toBe("auto");
});
