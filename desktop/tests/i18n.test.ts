import { expect, test } from "bun:test";
import { displayTitle, translate } from "../src/i18n";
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
