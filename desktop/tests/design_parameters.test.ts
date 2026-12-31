import { describe, expect, test } from "bun:test";
import { dimensionLabel, parameterFilter } from "../src/design_parameters";
import type { DesignParameter } from "../src/mygo";

const offset: DesignParameter = {
  key: "rp6.offset", label: "Plate · 限位 · 基准面偏移", value: 7, expression: "t/2", unit: "mm", driven: true,
};

describe("configuration parameter list", () => {
  test("translates the dimension only", () => {
    expect(dimensionLabel(offset.label, s => s === "基准面偏移" ? "Offset" : "?")).toBe("Plate · 限位 · Offset");
    expect(dimensionLabel("用户名称", () => "wrong")).toBe("用户名称");
  });
  test("matches every search term across names, keys and unsaved expressions", () => {
    expect(parameterFilter("   RP6  限位 t/3 ", true)(offset, "T/3")).toBe(true);
    expect(parameterFilter("t/2", false)(offset, "t/3")).toBe(false);
    expect(parameterFilter("OFFSET [", false)(offset, "[test]")).toBe(true);
    expect(parameterFilter("rp7", false)(offset, "t/2")).toBe(false);
  });
  test("driven-only uses the active equation and leaves hidden edits intact", () => {
    const literal = { ...offset, driven: false, expression: "7" };
    expect(parameterFilter("", true)(literal, "t/3")).toBe(false);
    expect(parameterFilter("", false)(literal, "t/3")).toBe(true);
    expect(parameterFilter("", true)(offset, "")).toBe(true);
    expect(literal.expression).toBe("7");
  });
});
