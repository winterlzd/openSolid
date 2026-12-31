import { expect, test } from "bun:test";
import { displaySupport, displayTitle, translate } from "../src/i18n";
import { defaultSettings, normalizeSettings, settingsPages } from "../src/settings";
import { COMMAND_GROUPS, TAB_LABELS } from "../src/ui";
import messages from "../src/translations.json";

test("language migration, invalid preferences and reset preserve unrelated settings", () => {
  const old = normalizeSettings({backup:false});
  expect(old.language).toBe("zh-CN");
  const next = normalizeSettings(old, {language:"ja"});
  expect(next).toEqual({...old, language:"ja"});
  expect(normalizeSettings(next, {language:"invalid"})).toEqual(old);
  const row = settingsPages(next)[0]!.rows.find(r => r.key === "language")!;
  expect(row.labels).toEqual(["简体中文","English","日本語"]);
  expect(row.value).toBe("ja");
  expect(normalizeSettings(next, {language:row.reset})).toEqual(old);
  expect(displayTitle("我的零件.osd")).toBe("我的零件.osd");
  expect(translate("未收录的消息", "en")).toBe("未收录的消息");
});

test("all settings pages and command captions have both translations", () => {
  const labels = new Set(Object.values(TAB_LABELS));
  for (const groups of Object.values(COMMAND_GROUPS)) for (const group of groups) {
    labels.add(group.label);
    for (const item of group.items) for (const command of "stack" in item ? item.stack : [item]) {
      labels.add(command.label);
      for (const child of command.flyout ?? []) labels.add(child.label);
    }
  }
  const defaults = defaultSettings();
  for (const page of settingsPages(defaults)) {
    labels.add(page.title);
    labels.add(page.note);
    for (const row of page.rows) {
      labels.add(row.label);
      if (row.key !== "language") for (const caption of row.labels) labels.add(caption);
    }
  }
  expect([...labels].filter(label => /\p{Script=Han}/u.test(label) && !Object.hasOwn(messages, label))).toEqual([]);
  for (const [source, pair] of Object.entries(messages)) {
    expect(pair.length).toBe(2);
    for (const text of pair) {
      expect(text.trim().length).toBeGreaterThan(0);
      expect(text.match(/%(?:\.\d+)?[sdf%]/g)).toEqual(source.match(/%(?:\.\d+)?[sdf%]/g));
    }
  }
});

test("extrusion contours and vertex stops include localized labels and a count", () => {
  for (const [language, title, stop, region] of [
    ["en", "Selected contours (12)", "End vertex", "Inner region"],
    ["ja", "選択した輪郭（12）", "終端の頂点", "内側の領域"],
  ] as const) {
    expect(translate("所选轮廓（%d）", language).replace("%d", "12")).toBe(title);
    expect(translate("终止顶点", language)).toBe(stop);
    expect(translate("内部区域", language)).toBe(region);
    for (const source of ["区域", "外部区域", "按草图自动填充", "单击草图区域选择，按住 Control 或 ⌘ 可多选。也可勾选同平面草图。",
      "有 %d 个历史轮廓不在当前列表中，请核对草图或重新选择。"]) {
      expect(translate(source, language)).not.toBe(source);
    }
  }
});

test("sketch support names preserve offsets and user labels", () => {
  expect(displaySupport({ support: "前视基准面 -7.00mm" }, "en")).toBe("Front Plane -7.00mm");
  expect(displaySupport({ support: "左视基准面" }, "en")).toBe("Left Plane");
  expect(displaySupport({ support: "上视基准面 +12.50mm" }, "ja")).toBe("上面基準面 +12.50mm");
  expect(displaySupport({ support: "右视基准面", supportRef: { kind: "standard" } }, "en")).toBe("Right Plane");
  expect(displaySupport({ support: "实体平面", supportRef: { kind: "face" } }, "ja")).toBe("平面フェイス");
  expect(displaySupport({ support: "前视基准面", supportRef: { kind: "refPlane" } }, "en")).toBe("前视基准面");
  expect(displaySupport({ support: "实体平面 · XY", supportRef: { kind: "refFrame" } }, "ja")).toBe("实体平面 · XY");
  expect(displaySupport({ support: "前视基准面 -7.00mm A" }, "en")).toBe("前视基准面 -7.00mm A");
});

test("configuration commands and disk dimensions keep their interpolation fields", () => {
  for (const lang of ["en", "ja"]) {
    for (const source of ["配置管理器", "编辑配置与方程", "圆 A 半径", "圆 B 半径", "圆心距",
      "压缩 {count}", "切换到 {name}", "从「{name}」复制当前参数，确定后激活新配置。",
      "删除「{name}」并切换到首个剩余配置？此操作可以撤销。"]) {
      const display = translate(source, lang);
      expect(display).not.toBe(source);
      expect(display.match(/\{\w+\}/g)).toEqual(source.match(/\{\w+\}/g));
    }
  }
});
