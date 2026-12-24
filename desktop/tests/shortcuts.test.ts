import { expect, test } from "bun:test";
import { ICON_SVG, shortcutLayout, type Tab, type UIOptions } from "../src/ui";

function layout(tab:Tab,docType="part",extra:Record<string,unknown>={},propertyPanel=""){
  return shortcutLayout({tab,propertyPanel,
    snapshot:{docType,sketches:[],features:[],bodies:[],...extra}} as unknown as UIOptions);
}

test("S uses complete four-column palettes and registered artwork in each document",()=>{
  for (const [mode,count] of [
    [layout("features"),12],[layout("sheetMetal"),12],[layout("weldments"),8],[layout("plastics"),8],
    [layout("assembly","assembly"),12],[layout("transmission","assembly"),12],[layout("annotation","drawing"),12],
    [layout("features","part",{sketch:{}}),12],[layout("sketch","part",{sketch3d:{}}),8],
  ] as const) {
    expect(mode.items).toHaveLength(count);
    expect(new Set(mode.items.map(i=>i.id)).size).toBe(count);
    for(const item of mode.items) {
      expect(ICON_SVG[item.icon]).toBeTruthy();
      expect(item.label.length).toBeLessThanOrEqual(5);
    }
  }
});

test("S prioritises an active sketch, honours suppressed stock and keeps unavailable commands disabled",()=>{
  const stock={features:[{kind:"sheet",suppressed:true}]};
  const sheet=layout("features","part",stock);
  expect(sheet.title).toBe("钣金快捷栏");
  expect(sheet.items.find(i=>i.id==="sheet:form:miter")?.reason).toBe("请先恢复钣金基体");
  expect(layout("sheetMetal","part",{...stock,sketch:{}}).title).toBe("草图快捷栏");
  expect(layout("weldments","part",{sketch3d:{}}).items[0]?.id).toBe("3d_line");
  expect(layout("plastics","part",{},"weld:endCap").items.find(i=>i.id==="plastic:boss")?.disabled).toBe(true);
  expect(layout("features","assembly").items.some(i=>i.id.startsWith("feature:"))).toBe(false);
  expect(layout("drawingLayout","drawing").items.every(i=>i.id.startsWith("drw:"))).toBe(true);
});

test("power transmission tools have distinct icons and require a usable pair of components",()=>{
  const tr=layout("transmission","assembly").items.filter(i=>i.id.startsWith("asm:transmission:"));
  expect(tr).toHaveLength(6);
  expect(new Set(tr.map(i=>ICON_SVG[i.icon])).size).toBe(6);
  expect(tr.every(i=>i.disabled)).toBe(true);
});
